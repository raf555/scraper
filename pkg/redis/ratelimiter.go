package redis

import (
	"github.com/go-redis/redis_rate/v10"
	"github.com/redis/go-redis/v9"
)

func NewRateLimiter(rds redis.UniversalClient) *redis_rate.Limiter {
	return redis_rate.NewLimiter(rds)
}
