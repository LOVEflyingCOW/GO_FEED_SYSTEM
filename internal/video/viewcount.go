package video

import (
	"context"
	"fmt"
	"sync"
	"time"

	"feedsystem_video_go/internal/middleware/redis"
)

// ViewCountWindow 是播放去重窗口：同一观众对同一视频在这段时间内只计一次播放。
const ViewCountWindow = 30 * time.Minute

// ViewDeduper 判断一次播放是否应计入。
type ViewDeduper interface {
	// FirstSeen 对 key 返回 true 表示窗口内第一次出现，应该计数；返回 false 表示已经计过。
	FirstSeen(ctx context.Context, key string, window time.Duration) (bool, error)
}

// viewKey 标识“某个观众看某个视频”。登录用户按账号，匿名用户按来源 IP。
func viewKey(videoID, accountID uint, clientIP string) string {
	if accountID > 0 {
		return fmt.Sprintf("%d:u%d", videoID, accountID)
	}
	return fmt.Sprintf("%d:ip%s", videoID, clientIP)
}

// redisViewDeduper 用 SET NX 实现跨实例去重。Redis 出错时放行：宁可多计一次，也不丢播放。
type redisViewDeduper struct {
	cache *redis.Client
}

// NewRedisViewDeduper 用 Redis 做播放去重；cache 为 nil 时退化为不去重。
func NewRedisViewDeduper(cache *redis.Client) ViewDeduper {
	if cache == nil {
		return noopViewDeduper{}
	}
	return &redisViewDeduper{cache: cache}
}

func (d *redisViewDeduper) FirstSeen(ctx context.Context, key string, window time.Duration) (bool, error) {
	cacheCtx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	first, err := d.cache.TryLock(cacheCtx, d.cache.Key("view:%s", key), "1", window)
	if err != nil {
		return true, err
	}
	return first, nil
}

// noopViewDeducer 不去重，每次播放都计数。
type noopViewDeduper struct{}

func (noopViewDeduper) FirstSeen(context.Context, string, time.Duration) (bool, error) {
	return true, nil
}

const memoryViewDeduperMaxEntries = 100000

// memoryViewDeduper 进程内去重，条目数有上限，满了先清过期的。
type memoryViewDeduper struct {
	mu      sync.Mutex
	expire  map[string]time.Time
	maxSize int
	now     func() time.Time
}

func newMemoryViewDeduper() *memoryViewDeduper {
	return &memoryViewDeduper{expire: make(map[string]time.Time), maxSize: memoryViewDeduperMaxEntries, now: time.Now}
}

func (m *memoryViewDeduper) FirstSeen(_ context.Context, key string, window time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.now()
	if deadline, ok := m.expire[key]; ok && now.Before(deadline) {
		return false, nil
	}
	if len(m.expire) >= m.maxSize {
		for k, deadline := range m.expire {
			if !now.Before(deadline) {
				delete(m.expire, k)
			}
		}
		// 全都没过期时整表清空：宁可多计几次，也不让内存无限增长
		if len(m.expire) >= m.maxSize {
			m.expire = make(map[string]time.Time)
		}
	}
	m.expire[key] = now.Add(window)
	return true, nil
}
