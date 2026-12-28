package middleware

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// DailyTokenQuotaMiddleware 按 account 维度限制每日 AI token 消耗。
// quota 为每日 token 上限；当 tokenStore 无法确定当前请求的 token 消耗时，
// 本中间件会跳过（不影响请求放行）。
// tokenStore 由 service 层在每次 AI 调用后调用 RecordUsage 写入。
type DailyTokenQuotaMiddleware struct {
	mu      sync.Mutex
	store   map[uint]dailyUsage
	quota   int64 // 每日 token 上限
	maxKeys int
}

type dailyUsage struct {
	day   time.Time // 当天零点
	total int64
}

func NewDailyTokenQuotaMiddleware(dailyQuota int64) *DailyTokenQuotaMiddleware {
	return &DailyTokenQuotaMiddleware{
		store:   make(map[uint]dailyUsage),
		quota:   dailyQuota,
		maxKeys: 10000,
	}
}

// Allow 检查当前账号是否还有配额；返回 true 表示放行。
// 每天零点重置计数；同一个 day 内累加。
func (m *DailyTokenQuotaMiddleware) Allow(accountID uint) bool {
	if m.quota <= 0 {
		return true // 0 表示不限制
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	today := dayStart(time.Now())
	usage, ok := m.store[accountID]
	if !ok || !usage.day.Equal(today) {
		usage = dailyUsage{day: today, total: 0}
		m.store[accountID] = usage
	}
	return usage.total < m.quota
}

// RecordUsage 在 AI 调用完成后累加 token 消耗。
func (m *DailyTokenQuotaMiddleware) RecordUsage(accountID uint, tokens int64) {
	if tokens <= 0 || m.quota <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	today := dayStart(time.Now())
	usage, ok := m.store[accountID]
	if !ok || !usage.day.Equal(today) {
		usage = dailyUsage{day: today, total: 0}
	}
	usage.total += tokens
	m.store[accountID] = usage

	// 定期清扫过期 key，避免无界增长
	if len(m.store) > m.maxKeys {
		for k, v := range m.store {
			if !v.day.Equal(today) {
				delete(m.store, k)
			}
		}
	}
}

func dayStart(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// Handler 返回 gin.HandlerFunc；未登录或 quota<=0 时直接放行。
func (m *DailyTokenQuotaMiddleware) Handler() gin.HandlerFunc {
	return func(c *gin.Context) {
		if m.quota <= 0 {
			c.Next()
			return
		}
		accountID, err := GetAccountID(c)
		if err != nil {
			c.Next() // 未登录，让后面的 RequireAuth 拦截
			return
		}
		if !m.Allow(accountID) {
			c.JSON(http.StatusTooManyRequests, gin.H{
				"error":      "daily AI token quota exceeded",
				"quota":      m.quota,
				"account_id": strconv.FormatUint(uint64(accountID), 10),
			})
			c.Abort()
			return
		}
		c.Set("token_quota", m) // 让 handler/service 层可以拿到并 RecordUsage
		c.Next()
	}
}

// GetTokenQuota 从 context 取出 quota 实例（供 service 层 RecordUsage）。
func GetTokenQuota(c *gin.Context) *DailyTokenQuotaMiddleware {
	v, _ := c.Get("token_quota")
	q, _ := v.(*DailyTokenQuotaMiddleware)
	return q
}
