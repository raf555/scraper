package redis_test

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"
	"uuid"

	goredis "github.com/redis/go-redis/v9"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/raf555/scraper/pkg/redis"
	"github.com/raf555/scraper/pkg/redis/redistest"
)

type user struct {
	Name string `json:"name"`
}

func TestClient(t *testing.T) {
	client, reader := newClient(t)
	ctx := t.Context()
	key := "test:" + t.Name() + ":" + uuid.New().String()

	_, ok, err := client.GetJSON[user](ctx, "test_get_user", key)
	if err != nil || ok {
		t.Fatalf("GetJSON() on a missing key = ok %v, err %v, want a miss", ok, err)
	}

	if err = client.SetJSON(ctx, "test_set_user", key, user{
		Name: "andi",
	}, time.Minute); err != nil {
		t.Fatalf("SetJSON() error = %v", err)
	}

	got, ok, err := client.GetJSON[user](ctx, "test_get_user", key)
	if err != nil || !ok || got.Name != "andi" {
		t.Fatalf("GetJSON() = %+v, ok %v, err %v, want andi", got, ok, err)
	}

	if err := client.Set(ctx, "test_set_raw", key, []byte("x"), 0); err == nil {
		t.Fatal("Set() with no TTL should fail")
	}

	// The miss above counts as a successful get.
	assertRecorded(t, reader, attribute.String("operation", "test_get_user"), attribute.String("command", "get"), attribute.Bool("success", true))
	assertRecorded(t, reader, attribute.String("operation", "test_set_user"), attribute.String("command", "set"), attribute.Bool("success", true))
}

// newClient connects to a fresh miniredis.
func newClient(t *testing.T) (*redis.Client, *sdkmetric.ManualReader) {
	t.Helper()

	raw, _ := redistest.New(t)

	reader := sdkmetric.NewManualReader()

	client, err := redis.New(raw, sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)), "test")
	if err != nil {
		t.Fatalf("redis.New: %v", err)
	}

	return client, reader
}

func assertRecorded(t *testing.T, reader *sdkmetric.ManualReader, want ...attribute.KeyValue) {
	t.Helper()

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(t.Context(), &rm); err != nil {
		t.Fatalf("reader.Collect: %v", err)
	}

	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			hist, ok := m.Data.(metricdata.Histogram[float64])
			if !ok {
				continue
			}
			for _, dp := range hist.DataPoints {
				if hasAll(dp.Attributes, want) {
					return
				}
			}
		}
	}
	t.Fatalf("no duration recorded with %v", want)
}

func hasAll(set attribute.Set, want []attribute.KeyValue) bool {
	for _, kv := range want {
		got, ok := set.Value(kv.Key)
		if !ok || got != kv.Value {
			return false
		}
	}
	return true
}

func TestClientScript(t *testing.T) {
	client, reader := newClient(t)
	ctx := t.Context()
	key := "test:" + t.Name() + ":" + uuid.New().String()

	script := redis.NewScript(`
local n = redis.call('INCRBY', KEYS[1], ARGV[1])
redis.call('PEXPIRE', KEYS[1], 60000)
return n
`)
	if err := client.LoadScript(ctx, "test_load", script); err != nil {
		t.Fatalf("LoadScript() error = %v", err)
	}
	got, err := client.RunScript(ctx, "test_run", script, []string{key}, 2)
	if err != nil || got != int64(2) {
		t.Fatalf("RunScript() = %v, err %v, want 2", got, err)
	}

	broken := redis.NewScript("not lua")
	if err := client.LoadScript(ctx, "test_load_broken", broken); err == nil {
		t.Error("LoadScript() of a broken script should fail")
	}
	if _, err := client.RunScript(ctx, "test_run_broken", broken, []string{key}); err == nil {
		t.Error("RunScript() of a broken script should fail")
	}

	assertRecorded(t, reader, attribute.String("operation", "test_load"), attribute.String("command", "script_load"), attribute.Bool("success", true))
	assertRecorded(t, reader, attribute.String("operation", "test_run"), attribute.String("command", "evalsha"), attribute.Bool("success", true))
	assertRecorded(t, reader, attribute.String("operation", "test_load_broken"), attribute.String("command", "script_load"), attribute.Bool("success", false))
}

// TestClientCollections checks the hash, set and sorted set commands against a real Redis.
func TestClientCollections(t *testing.T) {
	client, _ := newClient(t)
	ctx := t.Context()
	prefix := "test:" + t.Name() + ":" + uuid.New().String() + ":"

	if _, err := client.TxPipelined(ctx, "test_seed", func(pipe goredis.Pipeliner) error {
		pipe.HSet(ctx, prefix+"hash", "a", "1", "b", "2")
		pipe.SAdd(ctx, prefix+"set", "x", "y")
		pipe.Expire(ctx, prefix+"hash", time.Minute)
		pipe.Expire(ctx, prefix+"set", time.Minute)
		return nil
	}); err != nil {
		t.Fatalf("TxPipelined() error = %v", err)
	}

	if err := client.HDel(ctx, "test_hdel", prefix+"hash", "a"); err != nil {
		t.Fatalf("HDel() error = %v", err)
	}
	fields, err := client.HGetAll(ctx, "test_hgetall", prefix+"hash")
	if err != nil || !maps.Equal(fields, map[string]string{"b": "2"}) {
		t.Errorf("HGetAll() = %v, err %v, want map[b:2]", fields, err)
	}

	if err = client.SRem(ctx, "test_srem", prefix+"set", "x"); err != nil {
		t.Fatalf("SRem() error = %v", err)
	}
	members, err := client.SMembers(ctx, "test_smembers", prefix+"set")
	if err != nil || !slices.Equal(members, []string{"y"}) {
		t.Errorf("SMembers() = %v, err %v, want [y]", members, err)
	}

	// The lower score is ignored, so a replayed older write can't move a member back.
	for _, score := range []float64{10, 5} {
		if err = client.ZAddGT(ctx, "test_zadd", prefix+"zset", map[string]float64{"m": score}); err != nil {
			t.Fatalf("ZAddGT(%v) error = %v", score, err)
		}
	}
	scores, err := client.ZMScore(ctx, "test_zmscore", prefix+"zset", "m")
	if err != nil || !slices.Equal(scores, []float64{10}) {
		t.Errorf("ZMScore() = %v, err %v, want [10]", scores, err)
	}
	inRange, err := client.ZRangeByScore(ctx, "test_zrange", prefix+"zset", "-inf", "10")
	if err != nil || !slices.Equal(inRange, []string{"m"}) {
		t.Errorf("ZRangeByScore() = %v, err %v, want [m]", inRange, err)
	}

	deleted, err := client.Del(ctx, "test_del", prefix+"hash", prefix+"set", prefix+"zset")
	if err != nil || deleted != 3 {
		t.Errorf("Del() = %d, err %v, want 3", deleted, err)
	}
}

// TestClientSetNXAndMGet checks that SetNX only stores a new key, and that MGet returns only the keys that exist.
func TestClientSetNXAndMGet(t *testing.T) {
	client, _ := newClient(t)
	ctx := t.Context()
	// The shared hash tag keeps both keys in one slot, which MGet needs on a cluster.
	prefix := "{test:" + t.Name() + ":" + uuid.New().String() + "}:"

	stored, err := client.SetNX(ctx, "test_setnx", prefix+"once", []byte("1"), time.Minute)
	if err != nil || !stored {
		t.Fatalf("SetNX() on a new key = %v, err %v, want stored", stored, err)
	}
	if stored, err = client.SetNX(ctx, "test_setnx", prefix+"once", []byte("2"), time.Minute); err != nil || stored {
		t.Errorf("SetNX() on an existing key = %v, err %v, want not stored", stored, err)
	}
	if _, err = client.SetNX(ctx, "test_setnx", prefix+"once", []byte("3"), 0); !errors.Is(err, redis.ErrNoTTL) {
		t.Errorf("SetNX() with no TTL error = %v, want ErrNoTTL", err)
	}

	values, err := client.MGet(ctx, "test_mget", prefix+"once", prefix+"missing")
	if err != nil || !maps.Equal(values, map[string]string{prefix + "once": "1"}) {
		t.Errorf("MGet() = %v, err %v, want only the stored key", values, err)
	}
}

// TestClientCommandErrors checks that every command returns the Redis error instead of a value.
func TestClientCommandErrors(t *testing.T) {
	raw, _ := redistest.New(t)
	client, err := redis.New(raw, sdkmetric.NewMeterProvider(), "test")
	if err != nil {
		t.Fatalf("redis.New: %v", err)
	}
	_ = raw.Close() // every call after this fails with redis.ErrClosed
	ctx := t.Context()
	key := "test:" + t.Name()

	calls := map[string]func() error{
		"Get": func() error {
			_, _, err := client.Get(ctx, "test", key)
			return err
		},
		"Set": func() error {
			return client.Set(ctx, "test", key, []byte("1"), time.Minute)
		},
		"Del": func() error {
			_, err := client.Del(ctx, "test", key)
			return err
		},
		"TxPipelined": func() error {
			_, err := client.TxPipelined(ctx, "test", func(pipe goredis.Pipeliner) error {
				pipe.Get(ctx, key)
				return nil
			})
			return err
		},
		"Ping": func() error {
			return client.Ping(ctx)
		},
		"ZRangeByScore": func() error {
			_, err := client.ZRangeByScore(ctx, "test", key, "-inf", "+inf")
			return err
		},
		"HGetAll": func() error {
			_, err := client.HGetAll(ctx, "test", key)
			return err
		},
		"HDel": func() error {
			return client.HDel(ctx, "test", key, "a")
		},
		"ZAddGT": func() error {
			return client.ZAddGT(ctx, "test", key, map[string]float64{"m": 1})
		},
		"ZMScore": func() error {
			_, err := client.ZMScore(ctx, "test", key, "m")
			return err
		},
		"SMembers": func() error {
			_, err := client.SMembers(ctx, "test", key)
			return err
		},
		"SRem": func() error {
			return client.SRem(ctx, "test", key, "x")
		},
		"MGet": func() error {
			_, err := client.MGet(ctx, "test", key)
			return err
		},
		"SetNX": func() error {
			_, err := client.SetNX(ctx, "test", key, []byte("1"), time.Minute)
			return err
		},
		"GetJSON": func() error {
			_, _, err := client.GetJSON[user](ctx, "test", key)
			return err
		},
		"SetJSON": func() error {
			return client.SetJSON(ctx, "test", key, user{}, time.Minute)
		},
	}
	for name, call := range calls {
		if err := call(); !errors.Is(err, goredis.ErrClosed) {
			t.Errorf("%s() error = %v, want redis.ErrClosed", name, err)
		}
	}
}

// TestClientTxPipelinedMissBeforeFailure checks that a miss doesn't hide a later command's failure.
func TestClientTxPipelinedMissBeforeFailure(t *testing.T) {
	client, reader := newClient(t)
	ctx := t.Context()
	prefix := "test:" + t.Name() + ":" + uuid.New().String() + ":"

	if err := client.Set(ctx, "test_seed", prefix+"text", []byte("not a number"), time.Minute); err != nil {
		t.Fatalf("Set() error = %v", err)
	}

	_, err := client.TxPipelined(ctx, "test_miss_then_fail", func(pipe goredis.Pipeliner) error {
		pipe.Get(ctx, prefix+"missing")
		pipe.Incr(ctx, prefix+"text")
		return nil
	})
	if err == nil || errors.Is(err, goredis.Nil) {
		t.Errorf("TxPipelined() error = %v, want the INCR failure", err)
	}

	_, err = client.TxPipelined(ctx, "test_miss_only", func(pipe goredis.Pipeliner) error {
		pipe.Get(ctx, prefix+"missing")
		return nil
	})
	if err != nil {
		t.Errorf("TxPipelined() with only a miss error = %v, want nil", err)
	}

	assertRecorded(t, reader, attribute.String("operation", "test_miss_then_fail"), attribute.String("command", "txpipeline"), attribute.Bool("success", false))
	assertRecorded(t, reader, attribute.String("operation", "test_miss_only"), attribute.String("command", "txpipeline"), attribute.Bool("success", true))
}

// TestClientEmptyInput checks that helpers given nothing to do skip Redis, which would reject the command.
func TestClientEmptyInput(t *testing.T) {
	client, _ := newClient(t)
	ctx := t.Context()
	key := "test:" + t.Name() + ":" + uuid.New().String()

	calls := map[string]func() error{
		"Del": func() error {
			n, err := client.Del(ctx, "test")
			if err == nil && n != 0 {
				return fmt.Errorf("deleted %d, want 0", n)
			}
			return err
		},
		"HDel": func() error {
			return client.HDel(ctx, "test", key)
		},
		"ZAddGT": func() error {
			return client.ZAddGT(ctx, "test", key, nil)
		},
		"ZMScore": func() error {
			scores, err := client.ZMScore(ctx, "test", key)
			if err == nil && len(scores) != 0 {
				return fmt.Errorf("scores %v, want none", scores)
			}
			return err
		},
		"SRem": func() error {
			return client.SRem(ctx, "test", key)
		},
		"MGet": func() error {
			values, err := client.MGet(ctx, "test")
			if err == nil && (values == nil || len(values) != 0) {
				return fmt.Errorf("values %v, want an empty map", values)
			}
			return err
		},
	}
	for name, call := range calls {
		if err := call(); err != nil {
			t.Errorf("%s() with no input error = %v, want nil", name, err)
		}
	}
}
