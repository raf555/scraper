//nolint:wrapcheck // DB passes pgx errors through unchanged, so callers compare them as usual, e.g. pgx.ErrNoRows
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"iter"
	"reflect"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/raf555/scraper/pkg/metrix"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

const meterName = "github.com/raf555/scraper/pkg/postgres"

// DB runs queries on a pool or, when ctx carries a transaction from [DB.Transact], on that transaction.
// sqlc's generated code uses the DBTX methods ([DB.Exec], [DB.Query], [DB.QueryRow]), named by its "-- name: X" comment.
// Hand-written queries use [DB.ExecNamed], [DB.Get] and [DB.Select], which take the name as an argument.
type DB struct {
	pool     *pgxpool.Pool
	duration metric.Float64Histogram
	attrs    *metrix.AttributeCache[queryAttrs]
}

// New wraps pool and records every query's duration as postgres.query.duration on mp. name tells this database apart
// in metrics, e.g. "main".
func New(pool *pgxpool.Pool, mp metric.MeterProvider, name string) (*DB, error) {
	duration, err := mp.Meter(meterName).Float64Histogram(
		"postgres.query.duration",
		metric.WithDescription("Time taken by a Postgres query, by query name."),
		metric.WithUnit("ms"),
	)
	if err != nil {
		return nil, fmt.Errorf("creating postgres query histogram: %w", err)
	}

	return &DB{
		pool:     pool,
		duration: duration,
		attrs: metrix.NewAttributeCache(func(k queryAttrs) []attribute.KeyValue {
			return []attribute.KeyValue{
				attribute.String("database", name),
				attribute.String("query", k.query),
				attribute.Bool("success", k.success),
			}
		}),
	}, nil
}

func (d *DB) Exec(ctx context.Context, query string, args ...any) (pgconn.CommandTag, error) {
	start := time.Now()
	tag, err := d.conn(ctx).Exec(ctx, query, args...)
	d.record(ctx, QueryName(query), start, err)
	return tag, err
}

// Query records the query when its rows are closed, since pgx reports errors met while reading them from
// [pgx.Rows.Err] after Close.
func (d *DB) Query(ctx context.Context, query string, args ...any) (pgx.Rows, error) {
	start := time.Now()
	name := QueryName(query)
	rows, err := d.conn(ctx).Query(ctx, query, args...)
	if err != nil {
		d.record(ctx, name, start, err)
		return rows, err
	}
	return &recordedRows{
		Rows:  rows,
		ctx:   ctx,
		db:    d,
		name:  name,
		start: start,
	}, nil
}

// QueryRow records the query when its row is scanned, since pgx reports errors there. [pgx.ErrNoRows] isn't counted as
// a failure.
func (d *DB) QueryRow(ctx context.Context, query string, args ...any) pgx.Row {
	start := time.Now()
	return &recordedRow{
		row:   d.conn(ctx).QueryRow(ctx, query, args...),
		ctx:   ctx,
		db:    d,
		name:  QueryName(query),
		start: start,
	}
}

// ExecNamed runs a hand-written statement. name labels its metric, so it must be a fixed string like "DeleteOldRooms".
func (d *DB) ExecNamed(ctx context.Context, name, query string, args ...any) (pgconn.CommandTag, error) {
	start := time.Now()
	tag, err := d.conn(ctx).Exec(ctx, query, args...)
	d.record(ctx, name, start, err)
	return tag, err
}

// CopyFrom inserts rows into table with COPY and returns how many it inserted, much faster than one INSERT per row for
// a bulk load. Use [pgx.CopyFromRows] or [pgx.CopyFromSlice] for rows. Inside [DB.Transact] it joins the transaction.
// name labels its metric, so it must be a fixed string like "ImportTrades".
func (d *DB) CopyFrom(ctx context.Context, name string, table pgx.Identifier, columns []string, rows pgx.CopyFromSource) (int64, error) {
	start := time.Now()
	n, err := d.conn(ctx).CopyFrom(ctx, table, columns, rows)
	d.record(ctx, name, start, err)
	return n, err
}

// ExecBatch sends every statement queued in batch in one round trip and returns the first error. Postgres runs the
// batch as one implicit transaction, so an error rolls back the whole batch. Inside [DB.Transact] it joins that
// transaction instead. name labels its metric, so it must be a fixed string like "UpsertRecons".
func (d *DB) ExecBatch(ctx context.Context, name string, batch *pgx.Batch) error {
	start := time.Now()
	err := d.conn(ctx).SendBatch(ctx, batch).Close()
	d.record(ctx, name, start, err)
	return err
}

// Get returns the one row of a hand-written query as a T: a struct by column name, or a single column. It returns
// [pgx.ErrNoRows] when there's none, which isn't counted as a failure. name labels its metric, so it must be a fixed
// string.
func (d *DB) Get[T any](ctx context.Context, name, query string, args ...any) (T, error) {
	return getOne(ctx, d, name, query, rowTo[T], args)
}

// GetLax is [DB.Get] for a struct with fields the query doesn't select, which keep their zero value. Prefer [DB.Get],
// which fails on a column the query forgot instead of returning a zero.
func (d *DB) GetLax[T any](ctx context.Context, name, query string, args ...any) (T, error) {
	return getOne(ctx, d, name, query, rowToLax[T], args)
}

// Select returns every row of a hand-written query as a []T, see [DB.Get]. name labels its metric, so it must be a
// fixed string.
func (d *DB) Select[T any](ctx context.Context, name, query string, args ...any) ([]T, error) {
	return selectAll(ctx, d, name, query, rowTo[T], args)
}

// SelectLax is [DB.Select] for a struct with fields the query doesn't select, see [DB.GetLax].
func (d *DB) SelectLax[T any](ctx context.Context, name, query string, args ...any) ([]T, error) {
	return selectAll(ctx, d, name, query, rowToLax[T], args)
}

// All returns the rows of a hand-written query one at a time, scanned like [DB.Select], and a func that returns the
// error that ended the loop early. Check it after the loop. The query is recorded once, when the loop ends. name
// labels its metric, so it must be a fixed string. Inside [DB.Transact] the loop holds the transaction's connection,
// so the loop body can't query with that ctx. An early break still reads the rest of the result before returning.
func (d *DB) All[T any](ctx context.Context, name, query string, args ...any) (iter.Seq[T], func() error) {
	return allRows(ctx, d, name, query, rowTo[T], args)
}

// AllLax is [DB.All] for a struct with fields the query doesn't select, see [DB.GetLax].
func (d *DB) AllLax[T any](ctx context.Context, name, query string, args ...any) (iter.Seq[T], func() error) {
	return allRows(ctx, d, name, query, rowToLax[T], args)
}

func getOne[T any](ctx context.Context, d *DB, name, query string, scan pgx.RowToFunc[T], args []any) (T, error) {
	start := time.Now()
	var value T
	rows, err := d.conn(ctx).Query(ctx, query, args...)
	if err == nil {
		value, err = pgx.CollectExactlyOneRow(rows, scan)
	}
	d.record(ctx, name, start, noRowsIsSuccess(err))
	return value, err
}

func selectAll[T any](ctx context.Context, d *DB, name, query string, scan pgx.RowToFunc[T], args []any) ([]T, error) {
	start := time.Now()
	var values []T
	rows, err := d.conn(ctx).Query(ctx, query, args...)
	if err == nil {
		values, err = pgx.CollectRows(rows, scan)
	}
	d.record(ctx, name, start, err)
	return values, err
}

func allRows[T any](ctx context.Context, d *DB, name, query string, scan pgx.RowToFunc[T], args []any) (iter.Seq[T], func() error) {
	var loopErr error
	seq := func(yield func(T) bool) {
		loopErr = nil
		start := time.Now()
		defer func() {
			d.record(ctx, name, start, loopErr)
		}()

		rows, err := d.conn(ctx).Query(ctx, query, args...)
		if err != nil {
			loopErr = err
			return
		}
		defer rows.Close()
		for rows.Next() {
			value, scanErr := scan(rows)
			if scanErr != nil {
				loopErr = scanErr
				return
			}
			if !yield(value) {
				return
			}
		}
		// pgx reports some errors only after the last row, so close first and read them.
		rows.Close()
		loopErr = rows.Err()
	}
	return seq, func() error {
		return loopErr
	}
}

// rowTo scans a struct by column name and anything else, like a count, as a single column.
func rowTo[T any](row pgx.CollectableRow) (T, error) {
	if isStruct[T]() {
		return pgx.RowToStructByName[T](row)
	}
	return pgx.RowTo[T](row)
}

// rowToLax is [rowTo] that leaves struct fields without a column at their zero value.
func rowToLax[T any](row pgx.CollectableRow) (T, error) {
	if isStruct[T]() {
		return pgx.RowToStructByNameLax[T](row)
	}
	return pgx.RowTo[T](row)
}

// isStruct reports whether T is scanned by column name. A struct that scans itself, like pgtype.Text, is a single
// column.
func isStruct[T any]() bool {
	typ := reflect.TypeFor[T]()
	return typ.Kind() == reflect.Struct &&
		typ != reflect.TypeFor[time.Time]() &&
		!reflect.PointerTo(typ).Implements(reflect.TypeFor[sql.Scanner]())
}

func noRowsIsSuccess(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}

// recordedRows records its query once, on the first Close, with the error of reading the rows.
type recordedRows struct {
	pgx.Rows
	ctx      context.Context //nolint:containedctx // the query's ctx, kept only to record its metric at Close
	db       *DB
	name     string
	start    time.Time
	recorded bool
}

func (r *recordedRows) Close() {
	r.Rows.Close()
	if r.recorded {
		return
	}
	r.recorded = true
	r.db.record(r.ctx, r.name, r.start, r.Rows.Err())
}

// recordedRow records its query's duration and outcome when it's scanned.
type recordedRow struct {
	row   pgx.Row
	ctx   context.Context //nolint:containedctx // the query's ctx, kept only to record its metric at Scan
	db    *DB
	name  string
	start time.Time
}

func (r *recordedRow) Scan(dest ...any) error {
	err := r.row.Scan(dest...)
	r.db.record(r.ctx, r.name, r.start, noRowsIsSuccess(err))
	return err
}

// conn is the part of *pgxpool.Pool and [pgx.Tx] that [DB] uses.
type conn interface {
	Exec(ctx context.Context, query string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, query string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, query string, args ...any) pgx.Row
	CopyFrom(ctx context.Context, table pgx.Identifier, columns []string, rows pgx.CopyFromSource) (int64, error)
	SendBatch(ctx context.Context, batch *pgx.Batch) pgx.BatchResults
}

func (d *DB) conn(ctx context.Context) conn {
	if tx, ok := txFromContext(ctx, d); ok {
		return tx
	}
	return d.pool
}

func (d *DB) record(ctx context.Context, queryName string, start time.Time, err error) {
	d.duration.Record(ctx, metrix.Milliseconds(time.Since(start)), d.attrs.Option(queryAttrs{
		query:   queryName,
		success: err == nil,
	}))
}

// QueryName returns the name sqlc puts on the first line of a query ("-- name: ListMessages :many").
// A query without one is labeled "unnamed". Hand-written queries pass their name to ExecNamed, Get or Select instead.
func QueryName(query string) string {
	rest, ok := strings.CutPrefix(strings.TrimSpace(query), "-- name: ")
	if !ok {
		return "unnamed"
	}

	name, _, _ := strings.Cut(rest, " ")
	return name
}

// Transact runs fn in one transaction and commits when fn returns nil. Queries in fn must use the ctx it gets.
// A Transact inside another one on the same [DB] joins the outer transaction, so only the outermost commits.
func (d *DB) Transact(ctx context.Context, fn func(ctx context.Context) error) error {
	return d.TransactWith(ctx, pgx.TxOptions{}, fn)
}

// ErrNestedTxOptions is returned by [DB.TransactWith] called inside another transaction with options, since a nested
// call joins the outer transaction and can't change its isolation or access mode.
var ErrNestedTxOptions = errors.New("postgres: a nested transaction can't set its own options")

// TransactWith is [DB.Transact] with opts for the transaction, e.g. [pgx.Serializable] isolation. Inside another
// transaction it returns [ErrNestedTxOptions] unless opts is empty.
func (d *DB) TransactWith(ctx context.Context, opts pgx.TxOptions, fn func(ctx context.Context) error) (err error) {
	if _, ok := txFromContext(ctx, d); ok {
		if opts != (pgx.TxOptions{}) {
			return ErrNestedTxOptions
		}
		return fn(ctx)
	}

	tx, err := d.pool.BeginTx(ctx, opts)
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}
	defer func() {
		// A canceled ctx would fail the rollback too, and leave the connection busy until it's discarded.
		rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rollbackTimeout)
		defer cancel()
		if p := recover(); p != nil {
			_ = tx.Rollback(rollbackCtx) // the panic is what matters, a rollback error would only hide it
			panic(p)
		}
		// Also rolls back when fn calls runtime.Goexit (t.Fatal), which neither panics nor returns an error.
		// Commit already ended the transaction, so ErrTxClosed there is expected.
		if errRollback := tx.Rollback(rollbackCtx); errRollback != nil && !errors.Is(errRollback, pgx.ErrTxClosed) {
			err = errors.Join(err, fmt.Errorf("rolling back transaction: %w", errRollback))
		}
	}()

	if err := fn(contextWithTx(ctx, d, tx)); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("committing transaction: %w", err)
	}

	return nil
}

// rollbackTimeout caps the rollback in [DB.TransactWith]. On a dead connection it would otherwise wait for TCP to
// give up.
const rollbackTimeout = 5 * time.Second

// txKey is keyed by [DB], so a transaction on one database is never used for another.
type txKey struct {
	db *DB
}

func contextWithTx(ctx context.Context, d *DB, tx pgx.Tx) context.Context {
	return context.WithValue(ctx, txKey{
		db: d,
	}, tx)
}

func txFromContext(ctx context.Context, d *DB) (pgx.Tx, bool) {
	tx, ok := ctx.Value(txKey{
		db: d,
	}).(pgx.Tx)
	return tx, ok
}

// queryAttrs are the metric labels of one query that vary per call.
type queryAttrs struct {
	query   string
	success bool
}
