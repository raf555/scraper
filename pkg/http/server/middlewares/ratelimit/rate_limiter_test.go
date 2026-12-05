package ratelimit

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis_rate/v10"
	"github.com/redis/go-redis/v9"
)

func TestMultiRateLimiter(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	limiter := redis_rate.NewLimiter(rdb)

	r := gin.New()
	r.GET("/", MultiRateLimiter(limiter,
		NamedLimit{
			Name:    "per_ip",
			Enabled: func() bool { return true },
			Limit:   func() redis_rate.Limit { return redis_rate.PerMinute(2) },
			KeyFn:   LimitByIP("test"),
		},
		NamedLimit{
			Name:    "disabled",
			Enabled: func() bool { return false },
			Limit:   func() redis_rate.Limit { return redis_rate.PerMinute(1) },
			KeyFn:   LimitGlobally("test"),
		},
	), func(c *gin.Context) { c.Status(http.StatusOK) })

	want := []int{http.StatusOK, http.StatusOK, http.StatusTooManyRequests}
	for i, code := range want {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil))

		if w.Code != code {
			t.Fatalf("request %d: status = %d, want %d", i+1, w.Code, code)
		}
		if got := w.Header().Get("X-RateLimit-Limit"); got != "2" {
			t.Errorf("request %d: X-RateLimit-Limit = %q, want %q", i+1, got, "2")
		}
	}
}

func TestMultiRateLimiterRedisDown(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr(), MaxRetries: -1})
	t.Cleanup(func() { _ = rdb.Close() })
	mr.Close()

	r := gin.New()
	r.GET("/", MultiRateLimiter(redis_rate.NewLimiter(rdb), NamedLimit{
		Name:    "per_ip",
		Enabled: func() bool { return true },
		Limit:   func() redis_rate.Limit { return redis_rate.PerMinute(2) },
		KeyFn:   LimitByIP("test"),
	}), func(c *gin.Context) { c.Status(http.StatusOK) })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil))

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusServiceUnavailable)
	}
}
