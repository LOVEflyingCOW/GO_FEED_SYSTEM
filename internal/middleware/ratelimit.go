package middleware

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const rateLimitMaxKeys = 10000

type rateLimiter struct {
	mu       sync.Mutex
	requests map[string][]time.Time
	limit    int
	window   time.Duration
	maxKeys  int
}

func newRateLimiter(limit int, window time.Duration) *rateLimiter {
	return &rateLimiter{
		requests: make(map[string][]time.Time),
		limit:    limit,
		window:   window,
		maxKeys:  rateLimitMaxKeys,
	}
}

func (rl *rateLimiter) allow(key string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	windowStart := now.Add(-rl.window)

	requests := rl.requests[key]
	if requests == nil {
		if len(rl.requests) >= rl.maxKeys {
			rl.sweepLocked(windowStart)
		}
		requests = []time.Time{}
	}

	filtered := requests[:0]
	for _, t := range requests {
		if t.After(windowStart) {
			filtered = append(filtered, t)
		}
	}

	filtered = append(filtered, now)
	rl.requests[key] = filtered

	return len(filtered) <= rl.limit
}

func (rl *rateLimiter) sweepLocked(windowStart time.Time) {
	for k, v := range rl.requests {
		if len(v) == 0 || v[len(v)-1].Before(windowStart) {
			delete(rl.requests, k)
		}
	}
}

// rejectTooMany 统一返回 429，并告诉客户端多久之后可以重试
func rejectTooMany(c *gin.Context, window time.Duration) {
	c.Header("Retry-After", strconv.Itoa(int(window.Seconds())))
	c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many requests"})
	c.Abort()
}

func RateLimitMiddleware(limit int, window time.Duration) gin.HandlerFunc {
	rl := newRateLimiter(limit, window)
	return func(c *gin.Context) {
		ip := c.ClientIP()
		if !rl.allow(ip) {
			rejectTooMany(c, window)
			return
		}
		c.Next()
	}
}

// AccountRateLimitMiddleware 按登录账号限流，避免单个用户耗尽模型配额。
// 未登录请求退回按 IP 限流；调用方通常已经先挂了 RequireAuth。
func AccountRateLimitMiddleware(limit int, window time.Duration) gin.HandlerFunc {
	rl := newRateLimiter(limit, window)
	return func(c *gin.Context) {
		key := c.ClientIP()
		if accountID, err := GetAccountID(c); err == nil {
			key = "account:" + strconv.FormatUint(uint64(accountID), 10)
		}
		if !rl.allow(key) {
			rejectTooMany(c, window)
			return
		}
		c.Next()
	}
}
