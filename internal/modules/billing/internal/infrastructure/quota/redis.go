package quota

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"review-api/internal/platform/ratelimit"
)

const linksPerHour = 10

// Redis limits payment links per user, whatever the way to pay.
type Redis struct {
	rdb *redis.Client
}

func NewRedis(rdb *redis.Client) *Redis {
	return &Redis{rdb: rdb}
}

func (q *Redis) Allow(ctx context.Context, userID uuid.UUID) (bool, error) {
	// ratelimit.Allow lets everything through without a client.
	if q.rdb == nil {
		return false, errors.New("redis is not configured")
	}
	return ratelimit.Allow(ctx, q.rdb, "rl:billing:"+userID.String(), linksPerHour, time.Hour)
}
