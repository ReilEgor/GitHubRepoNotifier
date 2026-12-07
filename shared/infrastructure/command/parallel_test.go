package command

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// untilDone is a server that runs until its context ends.
func untilDone(ctx context.Context) error {
	<-ctx.Done()
	return nil
}

func TestParallel(t *testing.T) {
	errListen := errors.New("listen: address in use")

	t.Run("success - every server stops when the parent context ends", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- Parallel(ctx, untilDone, untilDone) }()

		cancel()
		require.NoError(t, <-done)
	})

	t.Run("error - a failed server stops the others and its error is returned", func(t *testing.T) {
		stopped := make(chan struct{})
		err := Parallel(t.Context(),
			func(context.Context) error { return errListen },
			func(ctx context.Context) error {
				<-ctx.Done()
				close(stopped)
				return nil
			},
		)

		require.ErrorIs(t, err, errListen)
		select {
		case <-stopped:
		default:
			t.Fatal("the other server is still running")
		}
	})

	t.Run("error - errors of every server are joined", func(t *testing.T) {
		errOther := errors.New("shutdown: timeout")
		err := Parallel(t.Context(),
			func(context.Context) error { return errListen },
			func(ctx context.Context) error {
				<-ctx.Done()
				return errOther
			},
		)

		require.ErrorIs(t, err, errListen)
		assert.ErrorIs(t, err, errOther)
	})
}
