package githubclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/sony/gobreaker/v2"
)

const (
	maxBodyBytes    = 1 << 20
	rateLimitHeader = "X-RateLimit-Remaining"
)

// response is the final answer of one series of attempts.
type response struct {
	status    int
	remaining string
	body      []byte
}

// statusError classifies a final answer that is neither success nor "not found". A rate limit is 429, or 403 with no
// requests remaining; any other 4xx is a refusal that retrying cannot fix.
func statusError(r response) error {
	if r.status == http.StatusTooManyRequests || (r.status == http.StatusForbidden && r.remaining == "0") {
		return ErrRateLimited
	}
	return fmt.Errorf("github answered with unexpected status %d", r.status)
}

// request runs one series of attempts through the circuit breaker.
func (c *Client) request(ctx context.Context, method, path string) (response, error) {
	resp, err := c.breaker.Execute(func() (response, error) { return c.series(ctx, method, path) })
	if errors.Is(err, gobreaker.ErrOpenState) || errors.Is(err, gobreaker.ErrTooManyRequests) {
		// The rejected request is logged with its own context, so the handler adds what the caller put there.
		c.log.WarnContext(ctx, "circuit breaker rejected a call to github", slog.String("op", "githubclient.request"),
			slog.String("method", method), slog.String("path", path), slog.String("state", c.breaker.State().String()))
		return response{}, fmt.Errorf("circuit breaker: %w", ErrUnavailable)
	}
	if err != nil {
		return response{}, fmt.Errorf("%s %s: %w", method, path, err)
	}
	return resp, nil
}

func (c *Client) series(ctx context.Context, method, path string) (response, error) {
	var last error
	for attempt := range c.cfg.Attempts {
		if attempt > 0 {
			if err := sleep(ctx, c.cfg.Backoff<<(attempt-1)); err != nil {
				return response{}, err
			}
		}
		resp, err := c.attempt(ctx, method, path)
		switch {
		case ctx.Err() != nil:
			// The caller gave up; retrying would only waste GitHub's rate limit.
			return response{}, fmt.Errorf("request canceled: %w", ctx.Err())
		case err != nil:
			last = err
		case resp.status >= http.StatusInternalServerError:
			last = fmt.Errorf("github answered with status %d", resp.status)
		default:
			return resp, nil
		}
		c.log.WarnContext(ctx, "github attempt failed", slog.String("op", "githubclient.series"),
			slog.Int("attempt", attempt+1), slog.String("path", path), slog.String("error", last.Error()))
	}
	return response{}, fmt.Errorf("all %d attempts failed, last: %v: %w", c.cfg.Attempts, last, ErrUnavailable)
}

func (c *Client) attempt(ctx context.Context, method, path string) (response, error) {
	ctx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, method, c.cfg.BaseURL+path, nil)
	if err != nil {
		return response{}, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", c.cfg.UserAgent)
	if c.cfg.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.Token)
	}

	res, err := c.doer.Do(req)
	if err != nil {
		return response{}, fmt.Errorf("send request: %w", err)
	}
	defer func() {
		if closeErr := res.Body.Close(); closeErr != nil {
			c.log.DebugContext(ctx, "close github response body", slog.String("error", closeErr.Error()))
		}
	}()

	body, err := io.ReadAll(io.LimitReader(res.Body, maxBodyBytes))
	if err != nil {
		return response{}, fmt.Errorf("read response: %w", err)
	}
	return response{status: res.StatusCode, remaining: res.Header.Get(rateLimitHeader), body: body}, nil
}

// sleep waits for d or until ctx is done.
func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return fmt.Errorf("wait before retry: %w", ctx.Err())
	case <-t.C:
		return nil
	}
}
