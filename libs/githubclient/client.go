// Package githubclient calls the GitHub REST API: it checks that a repository exists and reads its latest release,
// with retries, a circuit breaker and a cache of positive answers (ADR-0019).
//
// The package knows no implementation of what it needs (ADR-0020): the HTTP transport, the cache and the logger come
// in Deps as the interfaces declared here, and the service that uses the client passes its own implementations.
package githubclient

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/sony/gobreaker/v2"
)

const (
	breakerFailures = 3
	breakerOpenFor  = 30 * time.Second
	breakerProbes   = 3
)

// Doer sends one HTTP request; *http.Client satisfies it. The client bounds every attempt with a context deadline, so
// the Doer needs no timeout of its own.
type Doer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Cache stores short strings with a time to live. The client decides what to store and for how long; a failing
// Cache is logged and the call goes to GitHub, so a Cache only has to bound the time of its own calls.
type Cache interface {
	// Get returns the value and true, or false when there is no value under the key.
	Get(ctx context.Context, key string) (string, bool, error)
	// Set stores the value under the key for ttl.
	Set(ctx context.Context, key, value string, ttl time.Duration) error
}

// Deps are the resources the client uses. Doer and Logger are required; the others are optional.
type Deps struct {
	// Doer sends the requests to GitHub.
	Doer Doer
	// Cache remembers positive answers. Without it every call goes to GitHub.
	Cache Cache
	// Logger receives the warnings of the client. Calls are logged with the context of the call, so the handler of
	// the logger can add what the context carries.
	Logger *slog.Logger
	// BaseContext returns the context of log records that belong to no call, such as a change of the circuit breaker
	// state. Without it they are logged with context.Background().
	BaseContext func() context.Context
}

// Config tunes the client. A zero field takes the value of DefaultConfig.
type Config struct {
	// BaseURL is the API root.
	BaseURL string
	// Token is optional and raises the GitHub rate limit.
	Token string
	// UserAgent names the caller to GitHub.
	UserAgent string
	// Timeout bounds one attempt.
	Timeout time.Duration
	// Attempts is the number of tries of one request, the first one included.
	Attempts int
	// Backoff is the pause before the second attempt; it doubles before each further one.
	Backoff time.Duration
	// ExistsTTL is how long the cache remembers that a repository exists.
	ExistsTTL time.Duration
	// ReleaseTTL is how long the cache remembers the latest release of a repository.
	ReleaseTTL time.Duration
}

// DefaultConfig returns the production settings: 3 attempts of 3 s with pauses of 200 ms and 400 ms; an existing
// repository is remembered for a minute and its latest release for five (NFR-6).
func DefaultConfig() Config {
	return Config{
		BaseURL:    "https://api.github.com",
		UserAgent:  "githubclient",
		Timeout:    3 * time.Second,
		Attempts:   3,
		Backoff:    200 * time.Millisecond,
		ExistsTTL:  time.Minute,
		ReleaseTTL: 5 * time.Minute,
	}
}

// withDefaults fills every zero field of c from DefaultConfig.
func (c Config) withDefaults() Config {
	def := DefaultConfig()
	if c.BaseURL == "" {
		c.BaseURL = def.BaseURL
	}
	c.BaseURL = strings.TrimRight(c.BaseURL, "/")
	if c.UserAgent == "" {
		c.UserAgent = def.UserAgent
	}
	if c.Timeout <= 0 {
		c.Timeout = def.Timeout
	}
	if c.Attempts <= 0 {
		c.Attempts = def.Attempts
	}
	if c.Backoff <= 0 {
		c.Backoff = def.Backoff
	}
	if c.ExistsTTL <= 0 {
		c.ExistsTTL = def.ExistsTTL
	}
	if c.ReleaseTTL <= 0 {
		c.ReleaseTTL = def.ReleaseTTL
	}
	return c
}

// Release is the latest release of a repository.
type Release struct {
	TagName string
}

// Client reads repositories and releases from GitHub. Only safe requests (HEAD and GET) are made, and only a timeout,
// a connection error or a 5xx answer is retried. The circuit breaker wraps the whole series of attempts, so one failed
// series counts as one failure. It is safe for concurrent use.
type Client struct {
	cfg     Config
	doer    Doer
	cache   Cache
	log     *slog.Logger
	breaker *gobreaker.CircuitBreaker[response]
}

// New returns a Client. It fails when Deps lacks the Doer or the Logger, so a missing dependency stops the service
// at start and not at its first request.
func New(cfg Config, deps Deps) (*Client, error) {
	switch {
	case deps.Doer == nil:
		return nil, errors.New("githubclient.New: deps.Doer is required")
	case deps.Logger == nil:
		return nil, errors.New("githubclient.New: deps.Logger is required")
	}
	baseContext := deps.BaseContext
	if baseContext == nil {
		baseContext = context.Background
	}

	c := &Client{
		cfg:   cfg.withDefaults(),
		doer:  deps.Doer,
		cache: deps.Cache,
		log:   deps.Logger.With(slog.String("component", "githubclient")),
	}
	c.breaker = gobreaker.NewCircuitBreaker[response](gobreaker.Settings{
		Name:        "github",
		MaxRequests: breakerProbes,
		Timeout:     breakerOpenFor,
		ReadyToTrip: func(counts gobreaker.Counts) bool { return counts.ConsecutiveFailures >= breakerFailures },
		// Only an exhausted series is a failure: a 404 or a rate limit answer proves GitHub is up.
		IsSuccessful: func(err error) bool { return err == nil || !errors.Is(err, ErrUnavailable) },
		OnStateChange: func(name string, from, to gobreaker.State) {
			c.log.LogAttrs(baseContext(), slog.LevelWarn, "circuit breaker state changed",
				slog.String("breaker", name), slog.String("from", from.String()), slog.String("to", to.String()))
		},
	})
	return c, nil
}
