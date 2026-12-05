package postgres

import (
	"context"
	"errors"
	"io"
	"net"

	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// IsErrorNoRows reports whether err is [pgx.ErrNoRows], from a QueryRow scan or Get that found nothing.
func IsErrorNoRows(err error) bool {
	return errors.Is(err, pgx.ErrNoRows)
}

// IsErrorDuplicate reports whether err is a unique violation, e.g. an insert of a key that already exists.
// [ErrorConstraint] tells which unique constraint it was.
func IsErrorDuplicate(err error) bool {
	return hasCode(err, pgerrcode.UniqueViolation)
}

// IsErrorForeignKey reports whether err is a foreign key violation, e.g. a row pointing at a missing parent.
func IsErrorForeignKey(err error) bool {
	return hasCode(err, pgerrcode.ForeignKeyViolation)
}

// IsErrorNotNull reports whether err is a not-null violation.
func IsErrorNotNull(err error) bool {
	return hasCode(err, pgerrcode.NotNullViolation)
}

// IsErrorCheck reports whether err is a check constraint violation.
func IsErrorCheck(err error) bool {
	return hasCode(err, pgerrcode.CheckViolation)
}

// ErrorConstraint returns the constraint a violation names, e.g. "users_email_key". It returns "" for any other
// error.
func ErrorConstraint(err error) string {
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		return pgErr.ConstraintName
	}
	return ""
}

// IsErrorRetryable reports whether running the same work again may succeed: the query never reached the server
// ([pgconn.SafeToRetry]), the transaction lost a serialization or deadlock race, the connection dropped, or the server
// was busy or restarting.
// A connection dropped during a write or its COMMIT may have committed it anyway, so only retry idempotent work.
// Cancellations ([context.Canceled]), timeouts ([context.DeadlineExceeded] or a network timeout) and every other error
// are not retryable.
func IsErrorRetryable(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if pgconn.SafeToRetry(err) || isConnectionLost(err) {
		return true
	}

	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	if !ok {
		return false
	}
	switch pgErr.Code {
	case pgerrcode.TooManyConnections, pgerrcode.LockNotAvailable,
		pgerrcode.AdminShutdown, pgerrcode.CrashShutdown, pgerrcode.CannotConnectNow:
		return true
	}
	// Class 40 covers serialization failures and deadlocks, class 08 a lost connection.
	return pgerrcode.IsTransactionRollback(pgErr.Code) || pgerrcode.IsConnectionException(pgErr.Code)
}

// isConnectionLost reports whether the connection dropped or failed to open. pgx returns the network error as is, and
// [pgconn.ErrConnClosed] for a later call on that connection.
func isConnectionLost(err error) bool {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) ||
		errors.Is(err, pgconn.ErrConnClosed) {
		return true
	}
	if opErr, ok := errors.AsType[*net.OpError](err); ok {
		return !opErr.Timeout()
	}
	return false
}

func hasCode(err error, code string) bool {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	return ok && pgErr.Code == code
}
