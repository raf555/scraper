package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"syscall"
	"testing"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/raf555/scraper/pkg/postgres"
)

// safeToRetryError is what pgx returns when a query failed before it was sent, e.g. on a ctx that's already done.
type safeToRetryError struct {
	err error
}

var _ error = (*safeToRetryError)(nil)

func (safeToRetryError) Error() string     { return "failed before sending" }
func (safeToRetryError) SafeToRetry() bool { return true }
func (e safeToRetryError) Unwrap() error   { return e.err }

func pgErr(code string) error {
	// Repos wrap errors, so the helpers must see through it.
	return fmt.Errorf("inserting user: %w", &pgconn.PgError{
		Code:           code,
		ConstraintName: "users_email_key",
	})
}

func TestErrorHelpers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		err            error
		wantNoRows     bool
		wantDuplicate  bool
		wantForeignKey bool
		wantNotNull    bool
		wantCheck      bool
		wantRetryable  bool
		wantConstraint string
	}{
		{
			name:       "no rows",
			err:        fmt.Errorf("getting user: %w", pgx.ErrNoRows),
			wantNoRows: true,
		},
		{
			name:           "unique violation",
			err:            pgErr(pgerrcode.UniqueViolation),
			wantDuplicate:  true,
			wantConstraint: "users_email_key",
		},
		{
			name:           "foreign key violation",
			err:            pgErr(pgerrcode.ForeignKeyViolation),
			wantForeignKey: true,
			wantConstraint: "users_email_key",
		},
		{
			name:           "not-null violation",
			err:            pgErr(pgerrcode.NotNullViolation),
			wantNotNull:    true,
			wantConstraint: "users_email_key",
		},
		{
			name:           "check violation",
			err:            pgErr(pgerrcode.CheckViolation),
			wantCheck:      true,
			wantConstraint: "users_email_key",
		},
		{
			name:           "serialization failure",
			err:            pgErr(pgerrcode.SerializationFailure),
			wantRetryable:  true,
			wantConstraint: "users_email_key",
		},
		{
			name:           "deadlock",
			err:            pgErr(pgerrcode.DeadlockDetected),
			wantRetryable:  true,
			wantConstraint: "users_email_key",
		},
		{
			name:           "connection failure",
			err:            pgErr(pgerrcode.ConnectionFailure),
			wantRetryable:  true,
			wantConstraint: "users_email_key",
		},
		{
			name:           "server restarting",
			err:            pgErr(pgerrcode.CannotConnectNow),
			wantRetryable:  true,
			wantConstraint: "users_email_key",
		},
		{
			name:           "statement timeout",
			err:            pgErr(pgerrcode.QueryCanceled),
			wantConstraint: "users_email_key",
		},
		{
			name:          "never sent",
			err:           fmt.Errorf("beginning transaction: %w", safeToRetryError{}),
			wantRetryable: true,
		},
		{
			name: "context canceled",
			err:  context.Canceled,
		},
		{
			name: "context canceled before sending",
			err: fmt.Errorf("beginning transaction: %w", safeToRetryError{
				err: context.Canceled,
			}),
		},
		{
			name: "deadline exceeded before sending",
			err: fmt.Errorf("beginning transaction: %w", safeToRetryError{
				err: context.DeadlineExceeded,
			}),
		},
		{
			name:          "connection closed by server",
			err:           fmt.Errorf("inserting user: %w", io.ErrUnexpectedEOF),
			wantRetryable: true,
		},
		{
			name:          "connection EOF",
			err:           fmt.Errorf("inserting user: %w", io.EOF),
			wantRetryable: true,
		},
		{
			name: "connection reset",
			err: fmt.Errorf("inserting user: %w", &net.OpError{
				Op:  "read",
				Net: "tcp",
				Err: syscall.ECONNRESET,
			}),
			wantRetryable: true,
		},
		{
			name: "network timeout",
			err: fmt.Errorf("inserting user: %w", &net.OpError{
				Op:  "read",
				Net: "tcp",
				Err: os.ErrDeadlineExceeded,
			}),
		},
		{
			name:          "connection already closed",
			err:           fmt.Errorf("inserting user: %w", pgconn.ErrConnClosed),
			wantRetryable: true,
		},
		{
			name: "other error",
			err:  errors.New("boom"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			checks := []struct {
				name string
				got  bool
				want bool
			}{
				{"IsErrorNoRows", postgres.IsErrorNoRows(tt.err), tt.wantNoRows},
				{"IsErrorDuplicate", postgres.IsErrorDuplicate(tt.err), tt.wantDuplicate},
				{"IsErrorForeignKey", postgres.IsErrorForeignKey(tt.err), tt.wantForeignKey},
				{"IsErrorNotNull", postgres.IsErrorNotNull(tt.err), tt.wantNotNull},
				{"IsErrorCheck", postgres.IsErrorCheck(tt.err), tt.wantCheck},
				{"IsErrorRetryable", postgres.IsErrorRetryable(tt.err), tt.wantRetryable},
			}
			for _, c := range checks {
				if c.got != c.want {
					t.Errorf("%s() = %v, want %v", c.name, c.got, c.want)
				}
			}
			if got := postgres.ErrorConstraint(tt.err); got != tt.wantConstraint {
				t.Errorf("ErrorConstraint() = %q, want %q", got, tt.wantConstraint)
			}
		})
	}
}
