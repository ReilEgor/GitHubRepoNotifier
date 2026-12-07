// Package github adapts the libs/githubclient library to the GitHubClient contract of tracking (ADR-0020): it calls
// the library and translates its errors into the domain errors, so the use case and the transport never see a type
// of the library.
package github

import (
	"context"
	"errors"
	"fmt"

	"github.com/ReilEgor/GitHubRepoNotifier/libs/githubclient"

	"github.com/ReilEgor/GitHubRepoNotifier/services/tracking/internal/domain/model"
)

// library is the part of *githubclient.Client the adapter uses.
type library interface {
	CheckRepository(ctx context.Context, fullName string) error
	LatestRelease(ctx context.Context, fullName string) (githubclient.Release, error)
}

// domainErrors maps every error of the library to the domain error it means. A library error missing here reaches
// the transport untranslated and becomes Internal instead of NotFound or Unavailable, so the adapter test checks
// every one.
var domainErrors = []struct{ library, domain error }{
	{githubclient.ErrNotFound, model.ErrRepositoryNotFound},
	{githubclient.ErrNoRelease, model.ErrReleaseNotFound},
	{githubclient.ErrRateLimited, model.ErrRateLimitExceeded},
	{githubclient.ErrUnavailable, model.ErrGitHubUnavailable},
}

// Client is the GitHubClient of tracking on top of the library.
type Client struct {
	lib library
}

// NewClient returns a Client that calls lib.
func NewClient(lib *githubclient.Client) *Client {
	return &Client{lib: lib}
}

// CheckRepository returns model.ErrRepositoryNotFound when the repository does not exist.
func (c *Client) CheckRepository(ctx context.Context, fullName string) error {
	const op = "Client.CheckRepository"

	if err := c.lib.CheckRepository(ctx, fullName); err != nil {
		return translate(op, err)
	}
	return nil
}

// LatestRelease returns model.ErrReleaseNotFound when the repository has no release.
func (c *Client) LatestRelease(ctx context.Context, fullName string) (model.ReleaseInfo, error) {
	const op = "Client.LatestRelease"

	release, err := c.lib.LatestRelease(ctx, fullName)
	if err != nil {
		return model.ReleaseInfo{}, translate(op, err)
	}
	return model.ReleaseInfo{TagName: release.TagName}, nil
}

// translate returns the domain error for a library error. The text of the library error stays for the logs, but only
// the domain error can be matched, so nothing above the adapter depends on the library. Any other error, such as the
// caller's context error, is wrapped as is.
func translate(op string, err error) error {
	for _, e := range domainErrors {
		if errors.Is(err, e.library) {
			return fmt.Errorf("%s: %w: %v", op, e.domain, err)
		}
	}
	return fmt.Errorf("%s: %w", op, err)
}
