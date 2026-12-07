package github

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ReilEgor/GitHubRepoNotifier/libs/githubclient"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ReilEgor/GitHubRepoNotifier/services/tracking/internal/domain/model"
)

// stubLibrary returns the scripted error from both methods, wrapped as the library wraps its errors.
type stubLibrary struct {
	err error
	tag string
}

func (s stubLibrary) CheckRepository(context.Context, string) error {
	if s.err != nil {
		return fmt.Errorf("githubclient.CheckRepository: %w", s.err)
	}
	return nil
}

func (s stubLibrary) LatestRelease(context.Context, string) (githubclient.Release, error) {
	if s.err != nil {
		return githubclient.Release{}, fmt.Errorf("githubclient.LatestRelease: %w", s.err)
	}
	return githubclient.Release{TagName: s.tag}, nil
}

func TestClient_translatesErrors(t *testing.T) {
	ctx := context.Background()
	refusal := errors.New("github answered with unexpected status 401")
	libraryErrors := []error{
		githubclient.ErrNotFound, githubclient.ErrNoRelease, githubclient.ErrRateLimited, githubclient.ErrUnavailable,
	}

	tests := []struct {
		name    string
		libErr  error
		wantErr error
	}{
		{name: "error - not found", libErr: githubclient.ErrNotFound, wantErr: model.ErrRepositoryNotFound},
		{name: "error - no release", libErr: githubclient.ErrNoRelease, wantErr: model.ErrReleaseNotFound},
		{name: "error - rate limited", libErr: githubclient.ErrRateLimited, wantErr: model.ErrRateLimitExceeded},
		{name: "error - unavailable", libErr: githubclient.ErrUnavailable, wantErr: model.ErrGitHubUnavailable},
		{
			name:    "error - deadline stays a deadline",
			libErr:  context.DeadlineExceeded,
			wantErr: context.DeadlineExceeded,
		},
		{name: "error - cancellation stays a cancellation", libErr: context.Canceled, wantErr: context.Canceled},
		{name: "error - unknown refusal is passed on", libErr: refusal, wantErr: refusal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &Client{lib: stubLibrary{err: tt.libErr}}

			checkErr := c.CheckRepository(ctx, "golang/go")
			_, releaseErr := c.LatestRelease(ctx, "golang/go")

			for _, err := range []error{checkErr, releaseErr} {
				require.ErrorIs(t, err, tt.wantErr)
				require.ErrorContains(t, err, tt.libErr.Error(), "the text of the library error stays for the logs")
				for _, libErr := range libraryErrors {
					assert.NotErrorIs(t, err, libErr, "no library error is matchable above the adapter")
				}
			}
		})
	}
}

func TestClient_everyLibraryErrorIsTranslated(t *testing.T) {
	libraryErrors := []error{
		githubclient.ErrNotFound, githubclient.ErrNoRelease, githubclient.ErrRateLimited, githubclient.ErrUnavailable,
	}
	domain := []error{
		model.ErrRepositoryNotFound, model.ErrReleaseNotFound, model.ErrRateLimitExceeded, model.ErrGitHubUnavailable,
	}

	for _, libErr := range libraryErrors {
		err := translate("op", libErr)

		matched := 0
		for _, d := range domain {
			if errors.Is(err, d) {
				matched++
			}
		}
		assert.Equal(t, 1, matched, "%v must become exactly one domain error", libErr)
	}
}

func TestClient_success(t *testing.T) {
	c := &Client{lib: stubLibrary{tag: "v1.2.3"}}

	require.NoError(t, c.CheckRepository(context.Background(), "golang/go"))
	got, err := c.LatestRelease(context.Background(), "golang/go")

	require.NoError(t, err)
	assert.Equal(t, model.ReleaseInfo{TagName: "v1.2.3"}, got)
}

func TestNewClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	lib, err := githubclient.New(
		githubclient.Config{BaseURL: srv.URL, Attempts: 1},
		githubclient.Deps{Doer: srv.Client(), Logger: slog.New(slog.DiscardHandler)},
	)
	require.NoError(t, err)

	err = NewClient(lib).CheckRepository(context.Background(), "golang/go")

	require.ErrorIs(t, err, model.ErrRepositoryNotFound)
}
