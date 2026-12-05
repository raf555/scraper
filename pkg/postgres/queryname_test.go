package postgres_test

import (
	"testing"

	"github.com/raf555/scraper/pkg/postgres"
)

func TestQueryName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		query string
		want  string
	}{
		{
			name:  "sqlc query",
			query: "-- name: ListUsers :many\nSELECT id FROM users",
			want:  "ListUsers",
		},
		{
			name:  "leading whitespace",
			query: "\n  -- name: CreateUser :one\nINSERT INTO users DEFAULT VALUES",
			want:  "CreateUser",
		},
		{
			name:  "no sqlc comment",
			query: "SELECT 1",
			want:  "unnamed",
		},
		{
			name:  "other comment",
			query: "-- list users\nSELECT id FROM users",
			want:  "unnamed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := postgres.QueryName(tt.query); got != tt.want {
				t.Fatalf("QueryName() = %q, want %q", got, tt.want)
			}
		})
	}
}
