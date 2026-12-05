package redis

import "context"

// Track exposes track to the benchmarks.
func Track(ctx context.Context, c *Client, operation, command string) func(err error) {
	return c.track(ctx, operation, command)
}
