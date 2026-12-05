//nolint:wrapcheck // DB passes driver errors through unchanged, so callers check them with the driver's helpers as usual
package mongodb

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"time"

	"github.com/raf555/scraper/pkg/metrix"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

const meterName = "github.com/raf555/scraper/pkg/mongodb"

// DB is a database whose collections record every operation's duration, and which passes transactions through ctx.
type DB struct {
	db       *mongo.Database
	duration metric.Float64Histogram
	attrs    *metrix.AttributeCache[operationAttrs]
}

// New wraps db and records every operation's duration as mongodb.operation.duration on mp. name tells this database
// apart in metrics, e.g. "main".
func New(db *mongo.Database, mp metric.MeterProvider, name string) (*DB, error) {
	duration, err := mp.Meter(meterName).Float64Histogram(
		"mongodb.operation.duration",
		metric.WithDescription("Time taken by a MongoDB operation, by collection, operation and command."),
		metric.WithUnit("ms"),
	)
	if err != nil {
		return nil, fmt.Errorf("creating mongodb operation histogram: %w", err)
	}

	return &DB{
		db:       db,
		duration: duration,
		attrs: metrix.NewAttributeCache(func(k operationAttrs) []attribute.KeyValue {
			return []attribute.KeyValue{
				attribute.String("database", name),
				attribute.String("collection", k.collection),
				attribute.String("operation", k.operation),
				attribute.String("command", k.command),
				attribute.Bool("success", k.success),
			}
		}),
	}, nil
}

// Collection returns the collection called name. Every method takes an operation name for its metric, a fixed string
// naming the feature, like "user_get_by_email".
func (d *DB) Collection(name string) *Collection {
	return &Collection{
		coll: d.db.Collection(name),
		db:   d,
	}
}

// Raw returns the driver's database, for what [DB] doesn't cover. Its operations aren't recorded.
func (d *DB) Raw() *mongo.Database {
	return d.db
}

// Collection runs operations on one collection and records each one. Inside [DB.Transact] they join the transaction.
type Collection struct {
	coll *mongo.Collection
	db   *DB
}

// Raw returns the driver's collection, for what [Collection] doesn't cover. Its operations aren't recorded.
func (c *Collection) Raw() *mongo.Collection {
	return c.coll
}

// FindOne returns the first document filter matches, decoded into a T. ok is false when there's none, which isn't
// counted as a failure.
func (c *Collection) FindOne[T any](ctx context.Context, operation string, filter any, opts ...options.Lister[options.FindOneOptions]) (value T, ok bool, err error) {
	done := c.track(ctx, operation, "find_one")
	err = c.coll.FindOne(ctx, filter, opts...).Decode(&value)
	done(noDocumentsIsSuccess(err))
	return decoded(value, err)
}

// FindOneAndUpdate applies update to the first document filter matches and returns it, decoded into a T, as it was
// before the update unless opts ask for the new one. ok is false when nothing matched, which isn't counted as a failure.
func (c *Collection) FindOneAndUpdate[T any](ctx context.Context, operation string, filter, update any, opts ...options.Lister[options.FindOneAndUpdateOptions]) (value T, ok bool, err error) {
	done := c.track(ctx, operation, "find_one_and_update")
	err = c.coll.FindOneAndUpdate(ctx, filter, update, opts...).Decode(&value)
	done(noDocumentsIsSuccess(err))
	return decoded(value, err)
}

// Find returns every document filter matches, decoded into a []T.
func (c *Collection) Find[T any](ctx context.Context, operation string, filter any, opts ...options.Lister[options.FindOptions]) ([]T, error) {
	done := c.track(ctx, operation, "find")
	cursor, err := c.coll.Find(ctx, filter, opts...)
	values, err := collect[T](ctx, cursor, err)
	done(err)
	return values, err
}

// Aggregate runs pipeline and returns every result, decoded into a []T.
func (c *Collection) Aggregate[T any](ctx context.Context, operation string, pipeline any, opts ...options.Lister[options.AggregateOptions]) ([]T, error) {
	done := c.track(ctx, operation, "aggregate")
	cursor, err := c.coll.Aggregate(ctx, pipeline, opts...)
	values, err := collect[T](ctx, cursor, err)
	done(err)
	return values, err
}

// All returns the documents filter matches one at a time, decoded into a T, and a func that returns the error that
// ended the loop early. Check it after the loop. The operation is recorded once, when the loop ends.
func (c *Collection) All[T any](ctx context.Context, operation string, filter any, opts ...options.Lister[options.FindOptions]) (iter.Seq[T], func() error) {
	var loopErr error
	seq := func(yield func(T) bool) {
		loopErr = nil
		done := c.track(ctx, operation, "find")
		defer func() {
			done(loopErr)
		}()

		cursor, err := c.coll.Find(ctx, filter, opts...)
		if err != nil {
			loopErr = err
			return
		}
		defer cursor.Close(context.WithoutCancel(ctx)) //nolint:errcheck // killing the cursor is best effort, the server times it out anyway
		for cursor.Next(ctx) {
			var value T
			if err := cursor.Decode(&value); err != nil {
				loopErr = err
				return
			}
			if !yield(value) {
				return
			}
		}
		loopErr = cursor.Err()
	}
	return seq, func() error {
		return loopErr
	}
}

// CountDocuments returns how many documents filter matches.
func (c *Collection) CountDocuments(ctx context.Context, operation string, filter any, opts ...options.Lister[options.CountOptions]) (int64, error) {
	done := c.track(ctx, operation, "count_documents")
	n, err := c.coll.CountDocuments(ctx, filter, opts...)
	done(err)
	return n, err
}

func (c *Collection) InsertOne(ctx context.Context, operation string, document any, opts ...options.Lister[options.InsertOneOptions]) (*mongo.InsertOneResult, error) {
	done := c.track(ctx, operation, "insert_one")
	result, err := c.coll.InsertOne(ctx, document, opts...)
	done(err)
	return result, err
}

func (c *Collection) InsertMany(ctx context.Context, operation string, documents any, opts ...options.Lister[options.InsertManyOptions]) (*mongo.InsertManyResult, error) {
	done := c.track(ctx, operation, "insert_many")
	result, err := c.coll.InsertMany(ctx, documents, opts...)
	done(err)
	return result, err
}

func (c *Collection) UpdateOne(ctx context.Context, operation string, filter, update any, opts ...options.Lister[options.UpdateOneOptions]) (*mongo.UpdateResult, error) {
	done := c.track(ctx, operation, "update_one")
	result, err := c.coll.UpdateOne(ctx, filter, update, opts...)
	done(err)
	return result, err
}

func (c *Collection) UpdateMany(ctx context.Context, operation string, filter, update any, opts ...options.Lister[options.UpdateManyOptions]) (*mongo.UpdateResult, error) {
	done := c.track(ctx, operation, "update_many")
	result, err := c.coll.UpdateMany(ctx, filter, update, opts...)
	done(err)
	return result, err
}

func (c *Collection) ReplaceOne(ctx context.Context, operation string, filter, replacement any, opts ...options.Lister[options.ReplaceOptions]) (*mongo.UpdateResult, error) {
	done := c.track(ctx, operation, "replace_one")
	result, err := c.coll.ReplaceOne(ctx, filter, replacement, opts...)
	done(err)
	return result, err
}

func (c *Collection) DeleteOne(ctx context.Context, operation string, filter any, opts ...options.Lister[options.DeleteOneOptions]) (*mongo.DeleteResult, error) {
	done := c.track(ctx, operation, "delete_one")
	result, err := c.coll.DeleteOne(ctx, filter, opts...)
	done(err)
	return result, err
}

func (c *Collection) DeleteMany(ctx context.Context, operation string, filter any, opts ...options.Lister[options.DeleteManyOptions]) (*mongo.DeleteResult, error) {
	done := c.track(ctx, operation, "delete_many")
	result, err := c.coll.DeleteMany(ctx, filter, opts...)
	done(err)
	return result, err
}

// BulkWrite sends models in one round trip, see [mongo.Collection.BulkWrite]. No models is a no-op.
func (c *Collection) BulkWrite(ctx context.Context, operation string, models []mongo.WriteModel, opts ...options.Lister[options.BulkWriteOptions]) (*mongo.BulkWriteResult, error) {
	if len(models) == 0 {
		return &mongo.BulkWriteResult{}, nil
	}

	done := c.track(ctx, operation, "bulk_write")
	result, err := c.coll.BulkWrite(ctx, models, opts...)
	done(err)
	return result, err
}

// track starts timing an operation. Call the returned func with the operation's error to record it.
func (c *Collection) track(ctx context.Context, operation, command string) func(err error) {
	start := time.Now()
	return func(err error) {
		c.db.duration.Record(ctx, metrix.Milliseconds(time.Since(start)), c.db.attrs.Option(operationAttrs{
			collection: c.coll.Name(),
			operation:  operation,
			command:    command,
			success:    err == nil,
		}))
	}
}

// collect decodes every document of cursor, which is nil when err isn't.
func collect[T any](ctx context.Context, cursor *mongo.Cursor, err error) ([]T, error) {
	if err != nil {
		return nil, err
	}
	var values []T
	if err := cursor.All(ctx, &values); err != nil {
		return nil, err
	}
	return values, nil
}

// decoded turns a single-document result into FindOne's (value, ok, err).
func decoded[T any](value T, err error) (T, bool, error) {
	var zero T
	if errors.Is(err, mongo.ErrNoDocuments) {
		return zero, false, nil
	}
	if err != nil {
		return zero, false, err
	}
	return value, true, nil
}

func noDocumentsIsSuccess(err error) error {
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil
	}
	return err
}

// ErrNestedTxOptions is returned by [DB.TransactWith] called inside another transaction with options, since a nested
// call joins the outer transaction and can't change its read or write concern.
var ErrNestedTxOptions = errors.New("mongodb: a nested transaction can't set its own options")

// Transact runs fn in one transaction and commits when fn returns nil. Operations in fn must use the ctx it gets.
// A Transact inside another one on the same client joins the outer transaction, so only the outermost commits.
//
// The driver runs fn again when the transaction hits a transient error, like a write conflict, so fn must be safe to
// repeat and must return every error it gets. Transactions need a replica set or a sharded cluster.
func (d *DB) Transact(ctx context.Context, fn func(ctx context.Context) error) error {
	return d.TransactWith(ctx, nil, fn)
}

// TransactWith is [DB.Transact] with opts for the transaction, e.g. a majority read concern. Inside another
// transaction it returns [ErrNestedTxOptions] unless opts is nil.
func (d *DB) TransactWith(ctx context.Context, opts *options.TransactionOptionsBuilder, fn func(ctx context.Context) error) error {
	client := d.db.Client()
	if inTx(ctx, client) {
		if opts != nil {
			return ErrNestedTxOptions
		}
		return fn(ctx)
	}

	session, err := client.StartSession()
	if err != nil {
		return fmt.Errorf("starting session: %w", err)
	}
	// Ending the session aborts a transaction fn left open by panicking. It must run even when ctx is canceled.
	defer session.EndSession(context.WithoutCancel(ctx))

	var txOpts []options.Lister[options.TransactionOptions]
	if opts != nil {
		txOpts = append(txOpts, opts)
	}
	_, err = session.WithTransaction(ctx, func(ctx context.Context) (any, error) {
		return nil, fn(contextWithTx(ctx, client))
	}, txOpts...)
	return err
}

// txKey is keyed by client, which owns the session, so a transaction is only joined by operations that can use it.
type txKey struct {
	client *mongo.Client
}

func contextWithTx(ctx context.Context, client *mongo.Client) context.Context {
	return context.WithValue(ctx, txKey{
		client: client,
	}, true)
}

func inTx(ctx context.Context, client *mongo.Client) bool {
	_, ok := ctx.Value(txKey{
		client: client,
	}).(bool)
	return ok
}

// operationAttrs are the metric labels of one operation that vary per call.
type operationAttrs struct {
	collection, operation, command string
	success                        bool
}
