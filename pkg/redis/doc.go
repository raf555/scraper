// Package redis connects to Redis and wraps the client in [Client], which records every call's duration and whose API
// can't drop a TTL or mistake a miss for an error.
package redis
