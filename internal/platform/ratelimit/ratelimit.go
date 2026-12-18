package ratelimit

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/redis/go-redis/v9"

	"review-api/internal/http/httperr"
)

// Exempt reports whether an IP over the limit may still pass, e.g. a verified search
// engine robot. It is asked only after the limit is exceeded, so an expensive check
// (DNS) never runs for ordinary visitors.
type Exempt func(ctx context.Context, ip string) bool

// Middleware limits requests per IP within window. exempt may be nil.
func Middleware(rdb *redis.Client, limit int, window time.Duration, exempt Exempt) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if rdb == nil || limit <= 0 {
				return next(c)
			}

			ip := c.RealIP()
			n, err := hit(c.Request().Context(), rdb, "rl:"+ip, window)
			if err != nil {
				return next(c)
			}
			if n > int64(limit) && (exempt == nil || !exempt(c.Request().Context(), ip)) {
				return httperr.New(http.StatusTooManyRequests, "RATE_LIMITED", "too many requests")
			}
			return next(c)
		}
	}
}

// GuestViewsPerHour — общий бюджет гостевых просмотров (обзоры и топы) на IP в час.
// С запасом на CGNAT мобильных операторов, где за одним IP много людей.
const GuestViewsPerHour = 300

// GuestViews ограничивает гостевые просмотры по IP. Запросы с Authorization проходят без
// лимита: их дедуп идёт по user_id. В отличие от Middleware при ошибке Redis запрос
// отклоняется: X-Visitor-Id подделывается, и без лимита счётчики можно накрутить.
func GuestViews(rdb *redis.Client) echo.MiddlewareFunc {
	return Guests(rdb, "views", GuestViewsPerHour, time.Hour)
}

// Guests ограничивает запросы без Authorization по IP в рамках scope.
func Guests(rdb *redis.Client, scope string, limit int, window time.Duration) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if c.Request().Header.Get(echo.HeaderAuthorization) != "" {
				return next(c)
			}
			ok, err := Allow(c.Request().Context(), rdb, fmt.Sprintf("rl:guest:%s:%s", scope, c.RealIP()), limit, window)
			if err != nil {
				return httperr.New(http.StatusServiceUnavailable, "UNAVAILABLE", "try again later")
			}
			if !ok {
				return httperr.New(http.StatusTooManyRequests, "RATE_LIMITED", "too many requests")
			}
			return next(c)
		}
	}
}

// Allow засчитывает попытку по ключу и сообщает, укладывается ли она в limit за window.
// Ошибку Redis вызывающий код обрабатывает сам.
func Allow(ctx context.Context, rdb *redis.Client, key string, limit int, window time.Duration) (bool, error) {
	if rdb == nil || limit <= 0 {
		return true, nil
	}
	n, err := hit(ctx, rdb, key, window)
	if err != nil {
		return false, err
	}
	return n <= int64(limit), nil
}

// hit увеличивает счётчик окна. INCR и EXPIRE NX выполняются одной транзакцией
// и не отменяются вместе с запросом: иначе обрыв соединения между ними оставлял
// ключ без TTL, и IP блокировался навсегда. EXPIRE NX заодно восстанавливает
// TTL у уже застрявших ключей.
func hit(ctx context.Context, rdb *redis.Client, key string, window time.Duration) (int64, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	var incr *redis.IntCmd
	_, err := rdb.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
		incr = pipe.Incr(ctx, key)
		pipe.ExpireNX(ctx, key, window)
		return nil
	})
	if err != nil {
		return 0, err
	}
	return incr.Val(), nil
}
