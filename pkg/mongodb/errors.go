package mongodb

import (
	"context"
	"errors"

	"go.mongodb.org/mongo-driver/v2/mongo"
)

// IsErrorNoDocuments reports whether err is [mongo.ErrNoDocuments], from a driver call that found nothing.
// [Collection.FindOne] already turns that into ok == false.
func IsErrorNoDocuments(err error) bool {
	return errors.Is(err, mongo.ErrNoDocuments)
}

// IsErrorDuplicate reports whether err is a duplicate key error, e.g. an insert that breaks a unique index. For a bulk
// write, it reports whether any of its writes was one.
func IsErrorDuplicate(err error) bool {
	return mongo.IsDuplicateKeyError(err)
}

// IsErrorTimeout reports whether err comes from a timeout: a ctx deadline, maxTimeMS, or a network timeout.
func IsErrorTimeout(err error) bool {
	return mongo.IsTimeout(err)
}

// IsErrorRetryable reports whether running the same work again may succeed: the connection failed, or the server
// labeled the error retryable, like a write conflict in a transaction or a failover.
// The driver already retries one failed read or write by itself, and [DB.Transact] retries transient transaction
// errors, so this is for work above that, like a job's next attempt. Cancellations and timeouts are not retryable.
func IsErrorRetryable(err error) bool {
	if errors.Is(err, context.Canceled) || mongo.IsTimeout(err) {
		return false
	}
	if mongo.IsNetworkError(err) {
		return true
	}

	labeled, ok := errors.AsType[mongo.LabeledError](err)
	return ok && (labeled.HasErrorLabel("RetryableWriteError") || labeled.HasErrorLabel("TransientTransactionError"))
}
