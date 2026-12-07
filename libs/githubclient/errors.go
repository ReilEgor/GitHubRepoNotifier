package githubclient

import "errors"

// Errors of the client. Every other error is a refusal that retrying cannot fix, such as an unexpected 4xx answer, or
// the error of the caller's context.
var (
	// ErrNotFound means the repository does not exist or is not public.
	ErrNotFound = errors.New("github repository not found")
	// ErrNoRelease means the repository has no published release.
	ErrNoRelease = errors.New("github repository has no release")
	// ErrRateLimited means GitHub refused the request because the rate limit is spent.
	ErrRateLimited = errors.New("github rate limit exceeded")
	// ErrUnavailable means every attempt failed with a timeout, a connection error or a 5xx answer, or the circuit
	// breaker is open.
	ErrUnavailable = errors.New("github is unavailable")
)
