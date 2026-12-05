package postgres

import (
	"context"
	"time"
)

// Record exposes record to the benchmarks.
func Record(ctx context.Context, d *DB, queryName string, start time.Time, err error) {
	d.record(ctx, queryName, start, err)
}
