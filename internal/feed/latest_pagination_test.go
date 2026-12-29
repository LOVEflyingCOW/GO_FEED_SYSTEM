package feed

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/video"

	"github.com/stretchr/testify/assert"
)

// pagedVideoRepo 按 offset / limit 返回视频（ID 倒序，模拟 created_at DESC, id DESC），用来验证翻页。
type pagedVideoRepo struct{ *mockVideoRepo }

func (p *pagedVideoRepo) FindLatest(ctx context.Context, limit, offset int) ([]*video.Video, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	ids := make([]int, 0, len(p.videos))
	for id := range p.videos {
		ids = append(ids, int(id))
	}
	sort.Sort(sort.Reverse(sort.IntSlice(ids)))

	start := offset
	if start > len(ids) {
		start = len(ids)
	}
	end := start + limit
	if end > len(ids) {
		end = len(ids)
	}
	list := make([]*video.Video, 0, end-start)
	for _, id := range ids[start:end] {
		cp := *p.videos[uint(id)]
		list = append(list, &cp)
	}
	return list, nil
}

func newPagedFeedService() (*FeedService, *pagedVideoRepo) {
	videoRepo := &pagedVideoRepo{newMockVideoRepoForFeed()}
	accountRepo := newMockAccountRepoForFeed()
	accountRepo.CreateAccount(context.Background(), &account.Account{ID: 1, Username: "author"})

	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for i := 1; i <= 5; i++ {
		_ = videoRepo.CreateVideo(context.Background(), &video.Video{
			ID:        uint(i),
			AccountID: 1,
			Title:     "video" + strconv.Itoa(i),
			VideoPath: "v.mp4",
			CoverPath: "c.jpg",
			CreatedAt: base.Add(time.Duration(i) * time.Minute),
		})
	}

	svc := NewFeedService(videoRepo, accountRepo, newMockLikeRepoForFeed(), newMockSocialRepoForFeed(), nil, "http://localhost")
	return svc, videoRepo
}

func latestItemIDs(resp *FeedResponse) []uint {
	ids := make([]uint, 0, len(resp.Items))
	for _, it := range resp.Items {
		ids = append(ids, it.VideoID)
	}
	return ids
}

// “最新”流必须按 cursor 翻页：不同页不重复，末页 has_more 为 false，limit 被尊重。
func TestGetFeed_LatestPaginates(t *testing.T) {
	svc, _ := newPagedFeedService()
	ctx := context.Background()

	page1, err := svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 2, Cursor: 0})
	assert.NoError(t, err)
	assert.Equal(t, []uint{5, 4}, latestItemIDs(page1))
	assert.True(t, page1.HasMore)
	assert.Equal(t, int64(2), page1.Next)

	page2, err := svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 2, Cursor: page1.Next})
	assert.NoError(t, err)
	assert.Equal(t, []uint{3, 2}, latestItemIDs(page2))
	assert.True(t, page2.HasMore)

	page3, err := svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 2, Cursor: page2.Next})
	assert.NoError(t, err)
	assert.Equal(t, []uint{1}, latestItemIDs(page3))
	assert.False(t, page3.HasMore)

	// 超出范围
	page4, err := svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 2, Cursor: 100})
	assert.NoError(t, err)
	assert.Empty(t, latestItemIDs(page4))
	assert.False(t, page4.HasMore)

	// limit=1 只返回 1 条，不同 limit 之间缓存互不污染
	one, err := svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 1, Cursor: 0})
	assert.NoError(t, err)
	assert.Equal(t, []uint{5}, latestItemIDs(one))

	// 负数 cursor 当作 0
	neg, err := svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 2, Cursor: -5})
	assert.NoError(t, err)
	assert.Equal(t, []uint{5, 4}, latestItemIDs(neg))
}

// 新视频发布后调用失效，最新流必须立刻反映出来；未失效前读到的仍是缓存。
func TestGetFeed_LatestInvalidatedOnNewVideo(t *testing.T) {
	svc, videoRepo, _ := newTestFeedService()
	ctx := context.Background()

	before, err := svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 10})
	assert.NoError(t, err)

	_ = videoRepo.CreateVideo(ctx, &video.Video{ID: 99, AccountID: 1, Title: "new", VideoPath: "v.mp4", CoverPath: "c.jpg", CreatedAt: time.Now()})

	cached, err := svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 10})
	assert.NoError(t, err)
	assert.Len(t, cached.Items, len(before.Items), "without invalidation the cached page is served")

	svc.InvalidateLatest(ctx)

	after, err := svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 10})
	assert.NoError(t, err)
	assert.Len(t, after.Items, len(before.Items)+1)
	assert.Contains(t, latestItemIDs(after), uint(99))
}

// memoryCache 是 CacheClient 的内存实现，用来验证多个实例之间通过版本号同步失效。
// 服务的缓存写入在后台协程里进行，所以这里要加锁。
type memoryCache struct {
	mu     sync.Mutex
	values map[string]string
}

func (m *memoryCache) Key(format string, args ...interface{}) string {
	return "feedsystem:" + fmt.Sprintf(format, args...)
}

func (m *memoryCache) Get(_ context.Context, key string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.values[key]
	if !ok {
		return "", errors.New("cache: nil")
	}
	return v, nil
}

func (m *memoryCache) Set(_ context.Context, key string, value interface{}, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch v := value.(type) {
	case string:
		m.values[key] = v
	case []byte:
		m.values[key] = string(v)
	}
	return nil
}

func (m *memoryCache) ZAdd(context.Context, string, ...interface{}) error         { return nil }
func (m *memoryCache) ZRevRange(context.Context, string, int64, int64) ([]string, error) {
	return nil, nil
}
func (m *memoryCache) ZRem(context.Context, string, ...interface{}) error { return nil }

// 一个实例发布新视频后，另一个实例在同步间隔之后也能看到。
func TestInvalidateLatest_SyncsAcrossInstances(t *testing.T) {
	cache := &memoryCache{values: make(map[string]string)}
	ctx := context.Background()

	videoRepoA := newMockVideoRepoForFeed()
	videoRepoB := newMockVideoRepoForFeed()
	accountRepo := newMockAccountRepoForFeed()
	accountRepo.CreateAccount(ctx, &account.Account{ID: 1, Username: "author"})
	videoRepoA.CreateVideo(ctx, &video.Video{ID: 1, AccountID: 1, Title: "v1", VideoPath: "v.mp4", CoverPath: "c.jpg", CreatedAt: time.Now()})
	videoRepoB.CreateVideo(ctx, &video.Video{ID: 1, AccountID: 1, Title: "v1", VideoPath: "v.mp4", CoverPath: "c.jpg", CreatedAt: time.Now()})

	instanceA := NewFeedService(videoRepoA, accountRepo, newMockLikeRepoForFeed(), newMockSocialRepoForFeed(), cache, "http://localhost")
	instanceB := NewFeedService(videoRepoB, accountRepo, newMockLikeRepoForFeed(), newMockSocialRepoForFeed(), cache, "http://localhost")

	first, err := instanceB.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 10})
	assert.NoError(t, err)
	assert.Len(t, first.Items, 1)

	// A 发布新视频并失效缓存
	videoRepoA.CreateVideo(ctx, &video.Video{ID: 2, AccountID: 1, Title: "v2", VideoPath: "v.mp4", CoverPath: "c.jpg", CreatedAt: time.Now().Add(time.Second)})
	instanceA.InvalidateLatest(ctx)

	// 把 B 的上次同步时间拨到间隔之前，下一次请求会与共享缓存对齐版本号
	instanceB.latestSyncAt.Store(time.Now().Add(-2 * latestSyncEvery).UnixNano())
	videoRepoB.CreateVideo(ctx, &video.Video{ID: 2, AccountID: 1, Title: "v2", VideoPath: "v.mp4", CoverPath: "c.jpg", CreatedAt: time.Now().Add(time.Second)})

	after, err := instanceB.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 10})
	assert.NoError(t, err)
	assert.Len(t, after.Items, 2, "instance B should pick up the new generation from the shared cache")
}
