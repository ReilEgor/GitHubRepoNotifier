package githubclient

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"
)

// The cache keys; they are the same as before the client became a library, so a running cache stays valid.
const (
	existsKeyPrefix  = "repo_exists:"
	releaseKeyPrefix = "release:"
)

// CheckRepository returns ErrNotFound when the repository does not exist. An existing repository is remembered in
// the cache for Config.ExistsTTL; a missing one is not, so it is found as soon as it appears.
func (c *Client) CheckRepository(ctx context.Context, fullName string) error {
	const op = "githubclient.CheckRepository"

	key := existsKeyPrefix + fullName
	if _, ok := c.cacheGet(ctx, key); ok {
		return nil
	}
	resp, err := c.request(ctx, http.MethodHead, "/repos/"+fullName)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	switch resp.status {
	case http.StatusOK:
		c.cacheSet(ctx, key, "1", c.cfg.ExistsTTL)
		return nil
	case http.StatusNotFound:
		return fmt.Errorf("%s: %w", op, ErrNotFound)
	default:
		return fmt.Errorf("%s: %w", op, statusError(resp))
	}
}

// LatestRelease returns ErrNoRelease when the repository has no release. A found release is remembered in the cache
// for Config.ReleaseTTL.
func (c *Client) LatestRelease(ctx context.Context, fullName string) (Release, error) {
	const op = "githubclient.LatestRelease"

	key := releaseKeyPrefix + fullName
	if tag, ok := c.cacheGet(ctx, key); ok {
		return Release{TagName: tag}, nil
	}
	resp, err := c.request(ctx, http.MethodGet, "/repos/"+fullName+"/releases/latest")
	if err != nil {
		return Release{}, fmt.Errorf("%s: %w", op, err)
	}
	switch resp.status {
	case http.StatusOK:
		var body struct {
			TagName string `json:"tag_name"`
		}
		if err := json.Unmarshal(resp.body, &body); err != nil {
			return Release{}, fmt.Errorf("%s: decode release: %w", op, err)
		}
		if body.TagName == "" {
			return Release{}, fmt.Errorf("%s: release without a tag: %w", op, ErrNoRelease)
		}
		c.cacheSet(ctx, key, body.TagName, c.cfg.ReleaseTTL)
		return Release{TagName: body.TagName}, nil
	case http.StatusNotFound:
		return Release{}, fmt.Errorf("%s: %w", op, ErrNoRelease)
	default:
		return Release{}, fmt.Errorf("%s: %w", op, statusError(resp))
	}
}

// cacheGet reads the cache. A failure is logged and treated as a miss: the cache saves requests, it never decides the
// answer.
func (c *Client) cacheGet(ctx context.Context, key string) (string, bool) {
	if c.cache == nil {
		return "", false
	}
	value, ok, err := c.cache.Get(ctx, key)
	if err != nil {
		c.log.WarnContext(ctx, "github cache read failed, asking GitHub",
			slog.String("op", "githubclient.cacheGet"), slog.String("error", err.Error()))
		return "", false
	}
	return value, ok
}

func (c *Client) cacheSet(ctx context.Context, key, value string, ttl time.Duration) {
	if c.cache == nil {
		return
	}
	if err := c.cache.Set(ctx, key, value, ttl); err != nil {
		c.log.WarnContext(ctx, "github cache write failed",
			slog.String("op", "githubclient.cacheSet"), slog.String("error", err.Error()))
	}
}
