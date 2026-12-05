package redis

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/raf555/scraper/pkg/metrix"
	"github.com/redis/go-redis/v9"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

const meterName = "github.com/raf555/scraper/pkg/redis"

// ErrNoTTL is returned by Set for a TTL that isn't positive.
var ErrNoTTL = errors.New("redis: ttl must be positive")

// Client runs commands on a single node or a cluster and records each one.
// Every method takes an operation name for its metric, a fixed string naming the feature, like "session_get".
type Client struct {
	client   redis.UniversalClient
	duration metric.Float64Histogram
	attrs    *metrix.AttributeCache[commandAttrs]
}

// New wraps client and records every command's duration as redis.command.duration on mp. name tells this Redis apart
// in metrics, e.g. "main".
func New(client redis.UniversalClient, mp metric.MeterProvider, name string) (*Client, error) {
	duration, err := mp.Meter(meterName).Float64Histogram(
		"redis.command.duration",
		metric.WithDescription("Time taken by a Redis command or pipeline, by operation and command."),
		metric.WithUnit("ms"),
	)
	if err != nil {
		return nil, fmt.Errorf("creating redis command histogram: %w", err)
	}

	return &Client{
		client:   client,
		duration: duration,
		attrs: metrix.NewAttributeCache(func(k commandAttrs) []attribute.KeyValue {
			return []attribute.KeyValue{
				attribute.String("redis", name),
				attribute.String("operation", k.operation),
				attribute.String("command", k.command),
				attribute.Bool("success", k.success),
			}
		}),
	}, nil
}

// Get returns the value of key. ok is false when the key doesn't exist.
func (c *Client) Get(ctx context.Context, operation, key string) (value []byte, ok bool, err error) {
	done := c.track(ctx, operation, "get")
	value, err = c.client.Get(ctx, key).Bytes()
	done(err)

	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("redis get: %w", err)
	}

	return value, true, nil
}

// Set stores value under key. ttl must be positive, so no key stays forever by accident.
func (c *Client) Set(ctx context.Context, operation, key string, value []byte, ttl time.Duration) error {
	if ttl <= 0 {
		return fmt.Errorf("%w, got %s", ErrNoTTL, ttl)
	}

	done := c.track(ctx, operation, "set")
	err := c.client.Set(ctx, key, value, ttl).Err()
	done(err)
	if err != nil {
		return fmt.Errorf("redis set: %w", err)
	}

	return nil
}

// Del deletes keys and returns how many existed. On a cluster, keys must share a hash tag. No keys returns 0.
func (c *Client) Del(ctx context.Context, operation string, keys ...string) (int64, error) {
	if len(keys) == 0 {
		return 0, nil
	}

	done := c.track(ctx, operation, "del")
	n, err := c.client.Del(ctx, keys...).Result()
	done(err)
	if err != nil {
		return 0, fmt.Errorf("redis del: %w", err)
	}

	return n, nil
}

// TxPipelined runs the commands fn queues in one MULTI/EXEC, e.g. a write and its expiry together.
// Check each returned command's Err, the returned error is only the first failure. A miss isn't a failure.
func (c *Client) TxPipelined(ctx context.Context, operation string, fn func(redis.Pipeliner) error) ([]redis.Cmder, error) {
	done := c.track(ctx, operation, "txpipeline")
	cmds, err := c.client.TxPipelined(ctx, fn)
	if errors.Is(err, redis.Nil) {
		// go-redis returns the first command error, so a miss can come before a real failure.
		err = nil
		for _, cmd := range cmds {
			if cmdErr := cmd.Err(); cmdErr != nil && !errors.Is(cmdErr, redis.Nil) {
				err = cmdErr
				break
			}
		}
	}
	done(err)
	if err != nil {
		return cmds, fmt.Errorf("redis txpipelined: %w", err)
	}

	return cmds, nil
}

// Ping checks the connection.
func (c *Client) Ping(ctx context.Context) error {
	done := c.track(ctx, "ping", "ping")
	err := c.client.Ping(ctx).Err()
	done(err)
	if err != nil {
		return fmt.Errorf("redis ping: %w", err)
	}

	return nil
}

// track starts timing a command. Call the returned func with the command's error to record it.
func (c *Client) track(ctx context.Context, operation, command string) func(err error) {
	start := time.Now()

	return func(err error) {
		c.duration.Record(ctx, metrix.Milliseconds(time.Since(start)), c.attrs.Option(commandAttrs{
			operation: operation,
			command:   command,
			// A miss is a normal answer, not a failed command.
			success: err == nil || errors.Is(err, redis.Nil),
		}))
	}
}

// ZRangeByScore returns the members of a sorted set with a score from min to max, e.g. "-inf" or "1700000000".
func (c *Client) ZRangeByScore(ctx context.Context, operation, key, minScore, maxScore string) ([]string, error) {
	done := c.track(ctx, operation, "zrangebyscore")
	members, err := c.client.ZRangeByScore(ctx, key, &redis.ZRangeBy{
		Min: minScore,
		Max: maxScore,
	}).Result()
	done(err)
	if err != nil {
		return nil, fmt.Errorf("redis zrangebyscore: %w", err)
	}

	return members, nil
}

// HGetAll returns every field of a hash. A missing key gives an empty map.
func (c *Client) HGetAll(ctx context.Context, operation, key string) (map[string]string, error) {
	done := c.track(ctx, operation, "hgetall")
	fields, err := c.client.HGetAll(ctx, key).Result()
	done(err)
	if err != nil {
		return nil, fmt.Errorf("redis hgetall: %w", err)
	}

	return fields, nil
}

// HDel deletes fields of a hash. No fields is a no-op.
func (c *Client) HDel(ctx context.Context, operation, key string, fields ...string) error {
	if len(fields) == 0 {
		return nil
	}

	done := c.track(ctx, operation, "hdel")
	err := c.client.HDel(ctx, key, fields...).Err()
	done(err)
	if err != nil {
		return fmt.Errorf("redis hdel: %w", err)
	}

	return nil
}

// ZAddGT sets the score of each member in a sorted set in one command, only when the new score is higher or the member
// is new. Replaying an older write is then a no-op, so it's safe to repeat and to receive out of order.
// No scores is a no-op.
func (c *Client) ZAddGT(ctx context.Context, operation, key string, scores map[string]float64) error {
	if len(scores) == 0 {
		return nil
	}

	members := make([]redis.Z, 0, len(scores))
	for member, score := range scores {
		members = append(members, redis.Z{
			Score:  score,
			Member: member,
		})
	}

	done := c.track(ctx, operation, "zadd")
	err := c.client.ZAddArgs(ctx, key, redis.ZAddArgs{
		GT:      true,
		Members: members,
	}).Err()
	done(err)
	if err != nil {
		return fmt.Errorf("redis zadd: %w", err)
	}

	return nil
}

// ZMScore returns the scores of members in a sorted set, in the same order. A missing member scores 0.
// No members returns nil.
func (c *Client) ZMScore(ctx context.Context, operation, key string, members ...string) ([]float64, error) {
	if len(members) == 0 {
		return nil, nil
	}

	done := c.track(ctx, operation, "zmscore")
	scores, err := c.client.ZMScore(ctx, key, members...).Result()
	done(err)
	if err != nil {
		return nil, fmt.Errorf("redis zmscore: %w", err)
	}

	return scores, nil
}

// SMembers returns every member of a set. A missing key gives an empty slice.
func (c *Client) SMembers(ctx context.Context, operation, key string) ([]string, error) {
	done := c.track(ctx, operation, "smembers")
	members, err := c.client.SMembers(ctx, key).Result()
	done(err)
	if err != nil {
		return nil, fmt.Errorf("redis smembers: %w", err)
	}

	return members, nil
}

// SRem removes members from a set. No members is a no-op.
func (c *Client) SRem(ctx context.Context, operation, key string, members ...any) error {
	if len(members) == 0 {
		return nil
	}

	done := c.track(ctx, operation, "srem")
	err := c.client.SRem(ctx, key, members...).Err()
	done(err)
	if err != nil {
		return fmt.Errorf("redis srem: %w", err)
	}

	return nil
}

// MGet reads keys in one round trip and returns the ones that exist, by key. On a cluster every key must hash to one
// slot, so give them a shared hash tag like "{profile}". No keys returns an empty map.
func (c *Client) MGet(ctx context.Context, operation string, keys ...string) (map[string]string, error) {
	if len(keys) == 0 {
		return map[string]string{}, nil
	}

	done := c.track(ctx, operation, "mget")
	values, err := c.client.MGet(ctx, keys...).Result()
	done(err)
	if err != nil {
		return nil, fmt.Errorf("redis mget: %w", err)
	}

	found := make(map[string]string, len(keys))
	for i, value := range values {
		// A missing key comes back as nil, anything stored comes back as a string.
		if s, ok := value.(string); ok {
			found[keys[i]] = s
		}
	}
	return found, nil
}

// SetNX stores value under key only if key doesn't exist, and reports whether it stored it. ttl must be positive.
func (c *Client) SetNX(ctx context.Context, operation, key string, value []byte, ttl time.Duration) (bool, error) {
	if ttl <= 0 {
		return false, fmt.Errorf("%w, got %s", ErrNoTTL, ttl)
	}

	done := c.track(ctx, operation, "setnx")
	ok, err := c.client.SetNX(ctx, key, value, ttl).Result()
	done(err)
	if err != nil {
		return false, fmt.Errorf("redis setnx: %w", err)
	}

	return ok, nil
}

// Script is a Lua script, loaded once and run by its SHA.
type Script = redis.Script

// NewScript returns a [Script] for src.
func NewScript(src string) *Script {
	return redis.NewScript(src)
}

// LoadScript loads script into Redis's script cache, on every node of a cluster, so a broken script or a Redis that
// can't run scripts fails at startup and the first run doesn't fall back to EVAL.
func (c *Client) LoadScript(ctx context.Context, operation string, script *Script) error {
	done := c.track(ctx, operation, "script_load")
	err := script.Load(ctx, c.client).Err()
	done(err)
	if err != nil {
		return fmt.Errorf("loading redis script: %w", err)
	}
	return nil
}

// RunScript runs script on keys with args. A Redis that lost its script cache, after a restart or a failover, gets
// the script again through go-redis's EVAL fallback. On a cluster, keys must share a hash slot. A nil reply is [redis.Nil].
func (c *Client) RunScript(ctx context.Context, operation string, script *Script, keys []string, args ...any) (any, error) {
	done := c.track(ctx, operation, "evalsha")
	result, err := script.Run(ctx, c.client, keys, args...).Result()
	done(err)
	if err != nil {
		return nil, fmt.Errorf("running redis script: %w", err)
	}

	return result, nil
}

// commandAttrs are the metric labels of one command that vary per call.
type commandAttrs struct {
	operation, command string
	success            bool
}
