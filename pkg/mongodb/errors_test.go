package mongodb_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/raf555/scraper/pkg/mongodb"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func TestErrorHelpers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		err           error
		wantNoDocs    bool
		wantDuplicate bool
		wantTimeout   bool
		wantRetryable bool
	}{
		{
			name:       "no documents",
			err:        fmt.Errorf("getting user: %w", mongo.ErrNoDocuments),
			wantNoDocs: true,
		},
		{
			name: "duplicate key",
			err: fmt.Errorf("inserting user: %w", mongo.WriteException{
				WriteErrors: []mongo.WriteError{
					{
						Code:    11000,
						Message: "E11000 duplicate key error",
					},
				},
			}),
			wantDuplicate: true,
		},
		{
			name: "write conflict in a transaction",
			err: mongo.CommandError{
				Code:   112,
				Name:   "WriteConflict",
				Labels: []string{"TransientTransactionError"},
			},
			wantRetryable: true,
		},
		{
			name: "failover during a write",
			err: mongo.CommandError{
				Code:   10107,
				Name:   "NotWritablePrimary",
				Labels: []string{"RetryableWriteError"},
			},
			wantRetryable: true,
		},
		{
			name: "network error",
			err: mongo.CommandError{
				Labels: []string{"NetworkError"},
			},
			wantRetryable: true,
		},
		{
			name: "network timeout",
			err: mongo.CommandError{
				Labels: []string{"NetworkError", "NetworkTimeoutError"},
			},
			wantTimeout: true,
		},
		{
			name:        "deadline exceeded",
			err:         fmt.Errorf("finding users: %w", context.DeadlineExceeded),
			wantTimeout: true,
		},
		{
			name: "context canceled",
			err:  context.Canceled,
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
				{"IsErrorNoDocuments", mongodb.IsErrorNoDocuments(tt.err), tt.wantNoDocs},
				{"IsErrorDuplicate", mongodb.IsErrorDuplicate(tt.err), tt.wantDuplicate},
				{"IsErrorTimeout", mongodb.IsErrorTimeout(tt.err), tt.wantTimeout},
				{"IsErrorRetryable", mongodb.IsErrorRetryable(tt.err), tt.wantRetryable},
			}
			for _, c := range checks {
				if c.got != c.want {
					t.Errorf("%s() = %v, want %v", c.name, c.got, c.want)
				}
			}
		})
	}
}
