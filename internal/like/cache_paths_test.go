package like

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"testing"
	"time"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/video"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeLikeCache 是 LikeCache 的内存实现：带锁语义的 SET NX、计数器和过期时间，并记录调用次数。
type fakeLikeCache struct {
	mu       sync.Mutex
	values   map[string]string
	counts   map[string]int64
	locks    map[string]string
	calls    map[string]int
	lockFail bool // 为 true 时 Lock / TryLock 总是失败
	err      bool // 为 true 时所有操作都报错，模拟缓存不可用
}

func newFakeLikeCache() *fakeLikeCache {
	return &fakeLikeCache{values: map[string]string{}, counts: map[string]int64{}, locks: map[string]string{}, calls: map[string]int{}}
}

func (f *fakeLikeCache) hit(op string) { f.calls[op]++ }

func (f *fakeLikeCache) Key(format string, args ...interface{}) string {
	return fmt.Sprintf(format, args...)
}

func (f *fakeLikeCache) Lock(_ context.Context, key, value string, _ time.Duration, _ int) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hit("Lock")
	if f.err {
		return false, errors.New("cache down")
	}
	if f.lockFail {
		return false, nil
	}
	if _, taken := f.locks[key]; taken {
		return false, nil
	}
	f.locks[key] = value
	return true, nil
}

// TryLock 对应 SET NX：键不存在时写入 value 并返回 true，不像 Lock 那样占用锁表。
func (f *fakeLikeCache) TryLock(_ context.Context, key, value string, _ time.Duration) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hit("TryLock")
	if f.err {
		return false, errors.New("cache down")
	}
	if _, exists := f.values[key]; exists {
		return false, nil
	}
	f.values[key] = value
	return true, nil
}

func (f *fakeLikeCache) Unlock(_ context.Context, key, value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hit("Unlock")
	if f.err {
		return errors.New("cache down")
	}
	if f.locks[key] == value {
		delete(f.locks, key)
	}
	return nil
}

func (f *fakeLikeCache) Get(_ context.Context, key string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hit("Get")
	if f.err {
		return "", errors.New("cache down")
	}
	v, ok := f.values[key]
	if !ok {
		return "", errors.New("cache: nil")
	}
	return v, nil
}

func (f *fakeLikeCache) Incr(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hit("Incr")
	f.counts[key]++
	f.values[key] = strconv.FormatInt(f.counts[key], 10)
	return nil
}

func (f *fakeLikeCache) Decr(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hit("Decr")
	f.counts[key]--
	f.values[key] = strconv.FormatInt(f.counts[key], 10)
	return nil
}

func (f *fakeLikeCache) Expire(_ context.Context, key string, _ time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hit("Expire")
	return nil
}

// fakePublisher 记录投递的消息，并按测试需要失败。
type fakePublisher struct {
	mu      sync.Mutex
	likes   []uint
	unlikes []uint
	err     bool
}

func (p *fakePublisher) PublishLike(accountID, videoID uint) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err {
		return errors.New("mq down")
	}
	p.likes = append(p.likes, videoID)
	return nil
}

func (p *fakePublisher) PublishUnlike(accountID, videoID uint) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err {
		return errors.New("mq down")
	}
	p.unlikes = append(p.unlikes, videoID)
	return nil
}

func newServiceWithCache(t *testing.T) (*LikeService, *mockLikeRepo, *mockVideoRepo, *fakeLikeCache) {
	t.Helper()
	likeRepo := newMockLikeRepo()
	videoRepo := newMockVideoRepoForLike()
	videoRepo.CreateVideo(context.Background(), &video.Video{ID: 1, AccountID: 9, Title: "v", VideoPath: "v.mp4", CoverPath: "c.jpg"})
	videoRepo.CreateVideo(context.Background(), &video.Video{ID: 2, AccountID: 9, Title: "v2", VideoPath: "v.mp4", CoverPath: "c.jpg"})
	cache := newFakeLikeCache()
	svc := NewLikeServiceWithCache(likeRepo, videoRepo, cache)
	return svc, likeRepo, videoRepo, cache
}

// 有缓存时点赞会加锁、把缓存计数 +1 并续期；取消点赞则 -1。
func TestLikeVideo_UpdatesCacheCounters(t *testing.T) {
	svc, _, _, cache := newServiceWithCache(t)
	ctx := context.Background()

	_, err := svc.LikeVideo(ctx, 7, 1)
	require.NoError(t, err)
	assert.Equal(t, 1, cache.calls["Lock"], "like takes the per-user lock")
	assert.Equal(t, 1, cache.calls["Unlock"], "and releases it")
	assert.Equal(t, 1, cache.calls["TryLock"], "the count cache is backfilled with SET NX")
	assert.Equal(t, 1, cache.calls["Incr"])
	assert.Equal(t, 1, cache.calls["Expire"])

	_, err = svc.UnlikeVideo(ctx, 7, 1)
	require.NoError(t, err)
	assert.Equal(t, 1, cache.calls["Decr"])
	assert.Equal(t, 2, cache.calls["Unlock"], "unlike takes and releases the same lock")
	assert.Empty(t, cache.locks, "no lock is left behind")
}

// 缓存命中时直接返回缓存值，不再查库；未命中时查库回填。
func TestEnsureLikeCount_CacheHitAndBackfill(t *testing.T) {
	svc, likeRepo, _, cache := newServiceWithCache(t)
	ctx := context.Background()
	_, err := svc.LikeVideo(ctx, 7, 1)
	require.NoError(t, err)

	key := cache.Key("video:%d:likes", uint(1))
	// 点赞后缓存里是 1
	assert.Equal(t, int64(1), svc.ensureLikeCount(ctx, 1))

	// 把缓存改成 99：之后读到的就是 99，而不是库里的 1
	cache.mu.Lock()
	cache.values[key] = "99"
	cache.mu.Unlock()
	assert.Equal(t, int64(99), svc.ensureLikeCount(ctx, 1))

	// 删掉缓存：回源数据库并重新写回
	cache.mu.Lock()
	delete(cache.values, key)
	cache.mu.Unlock()
	assert.Equal(t, int64(1), svc.ensureLikeCount(ctx, 1))
	cache.mu.Lock()
	cached := cache.values[key]
	cache.mu.Unlock()
	assert.Equal(t, "1", cached)
	assert.Equal(t, 1, len(likeRepo.likes))
}

// 缓存里的值损坏（不是数字）时当作未命中处理。
func TestEnsureLikeCount_CorruptValue(t *testing.T) {
	svc, _, _, cache := newServiceWithCache(t)
	ctx := context.Background()
	key := cache.Key("video:%d:likes", uint(1))
	cache.mu.Lock()
	cache.values[key] = "not-a-number"
	cache.mu.Unlock()
	assert.Equal(t, int64(0), svc.ensureLikeCount(ctx, 1))
}

// 缓存不可用：点赞照常落库，只是不维护计数缓存。
func TestLikeVideo_CacheDown(t *testing.T) {
	svc, likeRepo, _, cache := newServiceWithCache(t)
	cache.err = true
	// 锁失败返回错误时点赞必须失败：不能在没有锁的情况下写
	_, err := svc.LikeVideo(context.Background(), 7, 1)
	assert.Error(t, err)
	assert.Empty(t, likeRepo.likes)
}

// 拿不到锁（并发点赞正在进行）时返回 ErrSystemBusy，不写入。
func TestLikeVideo_LockBusy(t *testing.T) {
	svc, likeRepo, _, cache := newServiceWithCache(t)
	cache.lockFail = true
	_, err := svc.LikeVideo(context.Background(), 7, 1)
	assert.ErrorIs(t, err, apierror.ErrSystemBusy)
	assert.Empty(t, likeRepo.likes)
}

// 注入消息发布器后走异步路径：只投递消息，不落库；返回值按“已加一”预估。
func TestLikeAsync_PublishesAndFallsBack(t *testing.T) {
	svc, likeRepo, _, _ := newServiceWithCache(t)
	pub := &fakePublisher{}
	svc.SetPublisher(pub)
	ctx := context.Background()

	resp, err := svc.LikeAsync(ctx, 7, 1)
	require.NoError(t, err)
	assert.True(t, resp.IsLiked)
	assert.Equal(t, int64(1), resp.LikeCount, "count is optimistic before the worker persists")
	assert.Empty(t, likeRepo.likes, "nothing is written synchronously")
	assert.Equal(t, []uint{1}, pub.likes)

	// 视频不存在直接拒绝，不投递
	_, err = svc.LikeAsync(ctx, 7, 999)
	assert.ErrorIs(t, err, apierror.ErrVideoNotFound)
	assert.Len(t, pub.likes, 1)

	// 取消一个不存在的点赞
	_, err = svc.UnlikeAsync(ctx, 7, 2)
	assert.ErrorIs(t, err, apierror.ErrLikeNotFound)

	// 发布失败回退到同步写入
	pub.err = true
	_, err = svc.LikeAsync(ctx, 8, 2)
	assert.NoError(t, err)
	assert.NotNil(t, likeRepo.likes[likeRepo.key(8, 2)], "fallback persisted the like")

	_, err = svc.UnlikeAsync(ctx, 8, 2)
	assert.NoError(t, err)
	assert.Nil(t, likeRepo.likes[likeRepo.key(8, 2)], "fallback removed the like")
}
