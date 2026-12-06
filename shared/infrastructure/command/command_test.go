package command

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errStep = errors.New("step failed")

// recorder builds a Service whose steps append their name to calls and fail when named in failing.
func recorder(calls *[]string, failing string, withDB bool) Service {
	step := func(name string) func(ctx context.Context) error {
		return func(context.Context) error {
			*calls = append(*calls, name)
			if name == failing {
				return errStep
			}
			return nil
		}
	}
	s := Service{
		Serve:    step("serve"),
		ReadyURL: "http://127.0.0.1:1/readyz",
		Ready: func(_ context.Context, url string) error {
			*calls = append(*calls, "ready "+url)
			if failing == "ready" {
				return errStep
			}
			return nil
		},
	}
	if withDB {
		s.Migrate = step("migrate")
		s.MigrateBackground = step("migrate background")
	}
	return s
}

func TestRun(t *testing.T) {
	tests := []struct {
		name      string
		args      []string
		withDB    bool
		failing   string
		wantCalls []string
		wantErr   error
	}{
		{
			name:      "success - no arguments migrate, then serve",
			withDB:    true,
			wantCalls: []string{"migrate", "serve"},
		},
		{
			name:      "success - run migrates, then serves",
			args:      []string{"run"},
			withDB:    true,
			wantCalls: []string{"migrate", "serve"},
		},
		{
			name:      "success - run without a database only serves",
			args:      []string{"run"},
			wantCalls: []string{"serve"},
		},
		{
			name:      "success - migrate does not serve",
			args:      []string{"migrate"},
			withDB:    true,
			wantCalls: []string{"migrate"},
		},
		{
			name:      "success - migrate --background applies only the background migrations",
			args:      []string{"migrate", "--background"},
			withDB:    true,
			wantCalls: []string{"migrate background"},
		},
		{
			name:      "error - failed background migration is reported",
			args:      []string{"migrate", "--background"},
			withDB:    true,
			failing:   "migrate background",
			wantCalls: []string{"migrate background"},
			wantErr:   errStep,
		},
		{
			name:    "error - background flag on another command",
			args:    []string{"serve", "--background"},
			withDB:  true,
			wantErr: ErrUsage,
		},
		{
			name:    "error - migrate --background without a database",
			args:    []string{"migrate", "--background"},
			wantErr: ErrUsage,
		},
		{
			name:      "success - serve does not migrate",
			args:      []string{"serve"},
			withDB:    true,
			wantCalls: []string{"serve"},
		},
		{
			name:      "success - healthcheck asks the ready url",
			args:      []string{"healthcheck"},
			withDB:    true,
			wantCalls: []string{"ready http://127.0.0.1:1/readyz"},
		},
		{
			name:      "error - failed migration stops run before the server starts",
			args:      []string{"run"},
			withDB:    true,
			failing:   "migrate",
			wantCalls: []string{"migrate"},
			wantErr:   errStep,
		},
		{
			name:      "error - healthcheck fails when the service is not ready",
			args:      []string{"healthcheck"},
			failing:   "ready",
			wantCalls: []string{"ready http://127.0.0.1:1/readyz"},
			wantErr:   errStep,
		},
		{
			name:    "error - migrate without a database",
			args:    []string{"migrate"},
			wantErr: ErrUsage,
		},
		{
			name:    "error - unknown command",
			args:    []string{"deploy"},
			withDB:  true,
			wantErr: ErrUsage,
		},
		{
			name:    "error - extra argument",
			args:    []string{"serve", "now"},
			withDB:  true,
			wantErr: ErrUsage,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls []string

			err := Run(t.Context(), tt.args, recorder(&calls, tt.failing, tt.withDB))

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, strings.Join(tt.wantCalls, ","), strings.Join(calls, ","))
		})
	}
}
