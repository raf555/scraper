// Package redistest gives tests a Redis client backed by miniredis, an in-process server, so tests need no Docker.
package redistest

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"
)

// New starts a miniredis server and connects a client to it. Both close when tb ends. Use the returned server to
// read TTLs or move its clock with FastForward.
func New(tb testing.TB) (goredis.UniversalClient, *miniredis.Miniredis) {
	tb.Helper()

	server := miniredis.RunT(tb)
	client := goredis.NewClient(&goredis.Options{
		Addr: server.Addr(),
	})
	tb.Cleanup(func() {
		_ = client.Close() // nothing to do about it at test end
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := client.Ping(ctx).Err(); err != nil {
		tb.Fatalf("client.Ping: %v", err)
	}

	return client, server
}
