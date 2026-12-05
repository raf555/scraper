package ratelimit

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis_rate/v10"
	"github.com/raf555/scraper/pkg/http/server/handler"
	"github.com/raf555/scraper/pkg/http/server/response"
	"github.com/raf555/salome/melt/log"
	"github.com/raf555/salome/melt/trace"
	"golang.org/x/sync/errgroup"
)

func LimitByIP(prefix string) func(*gin.Context) string {
	return func(c *gin.Context) string {
		ip := c.ClientIP()
		if ip == "" {
			ip = "default"
		}
		return fmt.Sprintf("%s:ip:%s", prefix, ip)
	}
}

func LimitGlobally(prefix string) func(*gin.Context) string {
	return func(c *gin.Context) string {
		return fmt.Sprintf("%s:global", prefix)
	}
}

type NamedLimit struct {
	Name    string
	Enabled func() bool
	Limit   func() redis_rate.Limit
	KeyFn   func(*gin.Context) string
}

func MultiRateLimiter(limiter *redis_rate.Limiter, limits ...NamedLimit) gin.HandlerFunc {
	return handler.ComposeHandlers(
		MultiRateLimiterLax(limiter, limits...),
		func(ctx *gin.Context) {
			// Read the request context directly: gin.Context only falls back
			// to it when the engine sets ContextWithFallback.
			rl, ok := RateLimitFromContext(ctx.Request.Context())
			if !ok {
				return
			}

			if err := rl.Err(); err != nil {
				ctx.AbortWithStatusJSON(http.StatusServiceUnavailable, response.ResponseErrorOf("Service unavailable"))
				return
			}

			rl.WriteHeaders()

			if _, limited := rl.IsRateLimited(); limited {
				ctx.AbortWithStatusJSON(http.StatusTooManyRequests, response.ResponseErrorOf("You are being rate limited, try again later."))
				return
			}
		},
	)
}

// MultiRateLimiterLax checks rate limits and pass its info to next handler via context.
// Handling is next handler's responsibility.
func MultiRateLimiterLax(limiter *redis_rate.Limiter, limits ...NamedLimit) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		spanCtx, span := trace.FromContext(ctx).Start(ctx, "middlewares/MultiRateLimiterLax")
		defer span.End()

		if len(limits) == 0 {
			return
		}

		results := make([]*redis_rate.Result, len(limits))

		eg, egCtx := errgroup.WithContext(spanCtx)
		for i, l := range limits {
			if !l.Enabled() {
				continue
			}
			eg.Go(func() error {
				innerSpanCtx, innerSpan := trace.FromContext(egCtx).Start(egCtx, "middlewares/MultiRateLimiterLax_"+l.Name)
				defer innerSpan.End()

				res, err := limiter.Allow(innerSpanCtx, l.KeyFn(ctx), l.Limit())
				if err != nil {
					log.FromContext(ctx).ErrorContext(ctx, "rate limiter failure", slog.String("limiter", l.Name), log.Error(err))
					return fmt.Errorf("limiter %s: %w", l.Name, err)
				}
				results[i] = res
				return nil
			})
		}

		if err := eg.Wait(); err != nil {
			ctx.Request = ctx.Request.WithContext(withRateLimitContext(ctx.Request.Context(), &RateLimit{
				ctx: ctx,
				err: err,
			}))
			return
		}

		var (
			tightest      *redis_rate.Result
			blockedBy     string
			blockedResult *redis_rate.Result
			checkedAt     = time.Now()
		)

		for i, l := range limits {
			res := results[i]
			if res == nil {
				continue
			}

			if tightest == nil || res.Remaining < tightest.Remaining {
				tightest = res
			}

			if res.Allowed == 0 {
				if blockedResult == nil || res.RetryAfter > blockedResult.RetryAfter {
					blockedBy = l.Name
					blockedResult = res
				}
			}
		}

		if blockedResult != nil {
			log.FromContext(ctx).WarnContext(ctx, "request rate limited", slog.Any("rate", loggableRedisRateResult(*blockedResult)), slog.String("blockedBy", blockedBy))
		}

		ctx.Request = ctx.Request.WithContext(withRateLimitContext(ctx.Request.Context(), &RateLimit{
			ctx:           ctx,
			tightest:      tightest,
			blockedResult: blockedResult,
			blockedBy:     blockedBy,
			checkedAt:     checkedAt,
		}))
	}
}

type RateLimit struct {
	ctx           *gin.Context
	tightest      *redis_rate.Result
	blockedResult *redis_rate.Result
	blockedBy     string
	checkedAt     time.Time

	err error
}

type rateLimitCtx struct{}

func withRateLimitContext(ctx context.Context, r *RateLimit) context.Context {
	return context.WithValue(ctx, rateLimitCtx{}, r)
}

func RateLimitFromContext(ctx context.Context) (*RateLimit, bool) {
	r, ok := ctx.Value(rateLimitCtx{}).(*RateLimit)
	return r, ok
}

func (r *RateLimit) Err() error {
	return r.err
}

func (r *RateLimit) WriteHeaders() {
	if r.err != nil {
		return
	}

	ctx := r.ctx
	tightest := r.tightest
	blockedResult := r.blockedResult

	if tightest != nil {
		ctx.Header("X-RateLimit-Limit", strconv.Itoa(tightest.Limit.Rate))
		ctx.Header("X-RateLimit-Remaining", strconv.Itoa(tightest.Remaining))
		ctx.Header("X-RateLimit-Reset", strconv.FormatInt(r.checkedAt.Add(tightest.ResetAfter).Unix(), 10))
	}

	if blockedResult != nil {
		seconds := max(int(blockedResult.RetryAfter.Seconds()), 1)
		ctx.Header("Retry-After", strconv.Itoa(seconds))
	}
}

func (r *RateLimit) IsRateLimited() (string, bool) {
	if r.err != nil {
		return "", false
	}

	return r.blockedBy, r.blockedBy != ""
}

type loggableRedisRateResult redis_rate.Result

func (l loggableRedisRateResult) LogValue() slog.Value {
	return slog.GroupValue(
		slog.GroupAttrs("limit",
			slog.Int("rate", l.Limit.Rate),
			slog.Int("burst", l.Limit.Burst),
			slog.Any("period", l.Limit.Period),
		),
		slog.Int("allowed", l.Allowed),
		slog.Int("remaining", l.Remaining),
		slog.Any("retry_after", l.RetryAfter),
		slog.Any("reset_after", l.ResetAfter),
	)
}
