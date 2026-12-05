// Package postgres connects to Postgres and wraps the pool in [DB], which records every query's duration and passes
// transactions through ctx. [Listener] runs LISTEN/NOTIFY handlers on a connection outside the pool.
package postgres
