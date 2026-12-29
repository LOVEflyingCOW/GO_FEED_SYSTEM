package feed

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/like"
	"feedsystem_video_go/internal/social"
	"feedsystem_video_go/internal/video"
)

// ==============================================
// Mock Redis 缓存层
// ==============================================

type mockRedisClient struct {
	mu    sync.RWMutex
	store map[string]string
	exp   map[string]time.Time
}

func newMockRedis() *mockRedisClient {
	return &mockRedisClient{
		store: make(map[string]string),
		exp:   make(map[string]time.Time),
	}
}

func (m *mockRedisClient) Key(format string, args ...interface{}) string {
	return fmt.Sprintf(format, args...)
}

func (m *mockRedisClient) Get(ctx context.Context, key string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if exp, ok := m.exp[key]; ok && time.Now().After(exp) {
		return "", fmt.Errorf("expired")
	}
	if v, ok := m.store[key]; ok {
		return v, nil
	}
	return "", fmt.Errorf("not found")
}

func (m *mockRedisClient) Set(ctx context.Context, key string, value interface{}, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.store[key] = value.(string)
	m.exp[key] = time.Now().Add(ttl)
	return nil
}

func (m *mockRedisClient) ZAdd(ctx context.Context, key string, members ...interface{}) error {
	return nil
}

func (m *mockRedisClient) ZRevRange(ctx context.Context, key string, start, stop int64) ([]string, error) {
	return nil, nil
}

func (m *mockRedisClient) ZRem(ctx context.Context, key string, members ...interface{}) error {
	return nil
}

// ==============================================
// Mock Repository
// ==============================================

type benchmarkVideoRepo struct {
	mu     sync.RWMutex
	videos []*video.Video
	byID   map[uint]*video.Video
}

func newBenchmarkVideoRepo(numVideos int) *benchmarkVideoRepo {
	r := &benchmarkVideoRepo{
		videos: make([]*video.Video, 0, numVideos),
		byID:   make(map[uint]*video.Video),
	}
	for i := 0; i < numVideos; i++ {
		v := &video.Video{
			ID:           uint(i + 1),
			AccountID:    uint((i % 100) + 1),
			Title:        "video-title-" + fmt.Sprintf("%05d", i),
			VideoPath:    "upload/videos/" + fmt.Sprintf("%d.mp4", i),
			CoverPath:    "upload/covers/" + fmt.Sprintf("%d.jpg", i),
			Tags:         "tech,fun,life",
			ViewCount:    int64(numVideos - i),
			LikeCount:    int64((numVideos - i) / 10),
			CommentCount: int64((numVideos - i) / 50),
			Duration:     120,
			CreatedAt:    time.Now().Add(-time.Duration(i) * time.Minute),
		}
		r.videos = append(r.videos, v)
		r.byID[v.ID] = v
	}
	return r
}

func (r *benchmarkVideoRepo) FindLatest(ctx context.Context, limit, offset int) ([]*video.Video, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	n := min(limit, len(r.videos))
	return r.videos[:n], nil
}

func (r *benchmarkVideoRepo) FindByID(ctx context.Context, id uint) (*video.Video, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if v, ok := r.byID[id]; ok {
		return v, nil
	}
	return nil, fmt.Errorf("not found")
}

func (r *benchmarkVideoRepo) FindByAccountIDs(ctx context.Context, accountIDs []uint, limit, offset int) ([]*video.Video, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	set := make(map[uint]bool)
	for _, id := range accountIDs {
		set[id] = true
	}
	var result []*video.Video
	for _, v := range r.videos {
		if set[v.AccountID] {
			result = append(result, v)
			if len(result) >= limit+offset {
				break
			}
		}
	}
	if offset >= len(result) {
		return nil, nil
	}
	end := min(offset+limit, len(result))
	return result[offset:end], nil
}

func (r *benchmarkVideoRepo) FindByTag(ctx context.Context, tag string, limit, offset int) ([]*video.Video, error) {
	return r.FindLatest(ctx, limit, offset)
}

func (r *benchmarkVideoRepo) Search(ctx context.Context, keyword string, limit, offset int) ([]*video.Video, error) {
	return r.FindLatest(ctx, limit, offset)
}

func (r *benchmarkVideoRepo) FindByIDs(ctx context.Context, ids []uint) ([]*video.Video, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var result []*video.Video
	for _, id := range ids {
		if v, ok := r.byID[id]; ok {
			result = append(result, v)
		}
	}
	return result, nil
}

func (r *benchmarkVideoRepo) CreateVideo(ctx context.Context, v *video.Video) error { return nil }
func (r *benchmarkVideoRepo) FindByAccountID(ctx context.Context, id uint, page, limit int) ([]*video.Video, int64, error) {
	return nil, 0, nil
}
func (r *benchmarkVideoRepo) DeleteVideo(ctx context.Context, id uint) error { return nil }
func (r *benchmarkVideoRepo) UpdateVideo(ctx context.Context, id uint, updates map[string]interface{}) error {
	return nil
}
func (r *benchmarkVideoRepo) IncreaseViewCount(ctx context.Context, videoID uint) error { return nil }
func (r *benchmarkVideoRepo) IncreaseLikeCount(ctx context.Context, videoID uint) error { return nil }
func (r *benchmarkVideoRepo) DecreaseLikeCount(ctx context.Context, videoID uint) error { return nil }
func (r *benchmarkVideoRepo) IncreaseCommentCount(ctx context.Context, videoID uint) error {
	return nil
}
func (r *benchmarkVideoRepo) DecreaseCommentCount(ctx context.Context, videoID uint) error {
	return nil
}

type benchmarkAccountRepo struct {
	mu       sync.RWMutex
	accounts map[uint]*account.Account
}

func newBenchmarkAccountRepo() *benchmarkAccountRepo {
	r := &benchmarkAccountRepo{accounts: make(map[uint]*account.Account)}
	for i := 1; i <= 500; i++ {
		r.accounts[uint(i)] = &account.Account{
			ID:        uint(i),
			Username:  "user_" + fmt.Sprintf("%05d", i),
			AvatarURL: "http://test.com/avatars/" + fmt.Sprintf("%d.jpg", i),
		}
	}
	return r
}

func (r *benchmarkAccountRepo) FindByIDs(ctx context.Context, ids []uint) ([]*account.Account, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var result []*account.Account
	for _, id := range ids {
		if a, ok := r.accounts[id]; ok {
			result = append(result, a)
		}
	}
	return result, nil
}

func (r *benchmarkAccountRepo) FindByID(ctx context.Context, id uint) (*account.Account, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if a, ok := r.accounts[id]; ok {
		return a, nil
	}
	return nil, fmt.Errorf("not found")
}

func (r *benchmarkAccountRepo) FindByUsername(ctx context.Context, username string) (*account.Account, error) {
	return nil, fmt.Errorf("not found")
}
func (r *benchmarkAccountRepo) FindByUsernames(ctx context.Context, usernames []string) ([]*account.Account, error) {
	return nil, nil
}
func (r *benchmarkAccountRepo) SearchByIDs(ctx context.Context, ids []uint, keyword string, limit int) ([]*account.Account, error) {
	return nil, nil
}
func (r *benchmarkAccountRepo) SearchByUsername(ctx context.Context, keyword string, limit int) ([]*account.Account, error) {
	return nil, nil
}
func (r *benchmarkAccountRepo) RenameWithToken(ctx context.Context, id uint, name, token string) error {
	return nil
}
func (r *benchmarkAccountRepo) ChangePassword(ctx context.Context, id uint, pwd string) error {
	return nil
}
func (r *benchmarkAccountRepo) Login(ctx context.Context, id uint, token, refreshToken string) error {
	return nil
}
func (r *benchmarkAccountRepo) Logout(ctx context.Context, id uint) error { return nil }
func (r *benchmarkAccountRepo) UpdateAvatar(ctx context.Context, id uint, url string) error {
	return nil
}
func (r *benchmarkAccountRepo) UpdateFields(ctx context.Context, id uint, updates map[string]interface{}) error {
	return nil
}
func (r *benchmarkAccountRepo) CreateAccount(ctx context.Context, a *account.Account) error {
	return nil
}

type benchmarkLikeRepo struct{}

func newBenchmarkLikeRepo() *benchmarkLikeRepo { return &benchmarkLikeRepo{} }

func (r *benchmarkLikeRepo) CreateLike(ctx context.Context, l *like.Like) (bool, error) {
	return true, nil
}
func (r *benchmarkLikeRepo) DeleteLike(ctx context.Context, accountID, videoID uint) error {
	return nil
}
func (r *benchmarkLikeRepo) FindLike(ctx context.Context, accountID, videoID uint) (*like.Like, error) {
	return nil, fmt.Errorf("not found")
}
func (r *benchmarkLikeRepo) ExistsLike(ctx context.Context, accountID, videoID uint) (bool, error) {
	return false, nil
}
func (r *benchmarkLikeRepo) FindLikedVideoIDs(ctx context.Context, accountID uint, videoIDs []uint) (map[uint]bool, error) {
	return map[uint]bool{}, nil
}
func (r *benchmarkLikeRepo) CountByVideoID(ctx context.Context, videoID uint) (int64, error) {
	return 100, nil
}
func (r *benchmarkLikeRepo) FindByAccountID(ctx context.Context, accountID uint, cursor, limit int) ([]*like.Like, int64, error) {
	return nil, 0, nil
}

type benchmarkSocialRepo struct {
	mu        sync.RWMutex
	following map[uint][]uint
}

func newBenchmarkSocialRepo() *benchmarkSocialRepo {
	r := &benchmarkSocialRepo{following: make(map[uint][]uint)}
	for i := 1; i <= 100; i++ {
		r.following[1] = append(r.following[1], uint(i))
	}
	return r
}

func (r *benchmarkSocialRepo) Follow(ctx context.Context, accountID, targetID uint) error { return nil }
func (r *benchmarkSocialRepo) Unfollow(ctx context.Context, accountID, targetID uint) error {
	return nil
}
func (r *benchmarkSocialRepo) IsFollowing(ctx context.Context, accountID, targetID uint) (bool, error) {
	return false, nil
}
func (r *benchmarkSocialRepo) GetFollowers(ctx context.Context, targetID uint, page, limit int) ([]*social.Follow, int64, error) {
	return nil, 0, nil
}
func (r *benchmarkSocialRepo) GetFollowing(ctx context.Context, accountID uint, page, limit int) ([]*social.Follow, int64, error) {
	return nil, 0, nil
}
func (r *benchmarkSocialRepo) CountFollowers(ctx context.Context, targetID uint) (int64, error) {
	return 100, nil
}
func (r *benchmarkSocialRepo) CountFollowing(ctx context.Context, accountID uint) (int64, error) {
	return 100, nil
}
func (r *benchmarkSocialRepo) GetFollowingIDs(ctx context.Context, accountID uint) ([]uint, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.following[accountID], nil
}

// ==============================================
// 【基准测试 1】Feed 接口：有缓存 vs 无缓存
// ==============================================

func BenchmarkFeedLatest_NoCache(b *testing.B) {
	benchmarks := []struct {
		name      string
		numVideos int
		limit     int
	}{
		{"100videos_20items", 100, 20},
		{"1000videos_20items", 1000, 20},
		{"10000videos_20items", 10000, 20},
	}
	for _, bm := range benchmarks {
		b.Run(bm.name, func(b *testing.B) {
			videoRepo := newBenchmarkVideoRepo(bm.numVideos)
			accountRepo := newBenchmarkAccountRepo()
			likeRepo := newBenchmarkLikeRepo()
			socialRepo := newBenchmarkSocialRepo()
			svc := NewFeedService(videoRepo, accountRepo, likeRepo, socialRepo, nil, "http://test.com")
			ctx := context.Background()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_, _ = svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: bm.limit})
			}
		})
	}
}

func BenchmarkFeedLatest_WithCache(b *testing.B) {
	benchmarks := []struct {
		name      string
		numVideos int
		limit     int
	}{
		{"100videos_20items", 100, 20},
		{"1000videos_20items", 1000, 20},
		{"10000videos_20items", 10000, 20},
	}
	for _, bm := range benchmarks {
		b.Run(bm.name, func(b *testing.B) {
			videoRepo := newBenchmarkVideoRepo(bm.numVideos)
			accountRepo := newBenchmarkAccountRepo()
			likeRepo := newBenchmarkLikeRepo()
			socialRepo := newBenchmarkSocialRepo()
			cache := newMockRedis()
			svc := NewFeedService(videoRepo, accountRepo, likeRepo, socialRepo, cache, "http://test.com")
			ctx := context.Background()
			// 预热缓存
			_, _ = svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: bm.limit})
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_, _ = svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: bm.limit})
			}
		})
	}
}

func BenchmarkFeedHot_NoCache(b *testing.B) {
	videoRepo := newBenchmarkVideoRepo(1000)
	accountRepo := newBenchmarkAccountRepo()
	likeRepo := newBenchmarkLikeRepo()
	socialRepo := newBenchmarkSocialRepo()
	svc := NewFeedService(videoRepo, accountRepo, likeRepo, socialRepo, nil, "http://test.com")
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = svc.GetFeed(ctx, FeedRequest{Type: "hot", Limit: 20})
	}
}

func BenchmarkFeedHot_WithCache(b *testing.B) {
	videoRepo := newBenchmarkVideoRepo(1000)
	accountRepo := newBenchmarkAccountRepo()
	likeRepo := newBenchmarkLikeRepo()
	socialRepo := newBenchmarkSocialRepo()
	cache := newMockRedis()
	svc := NewFeedService(videoRepo, accountRepo, likeRepo, socialRepo, cache, "http://test.com")
	ctx := context.Background()
	_, _ = svc.GetFeed(ctx, FeedRequest{Type: "hot", Limit: 20})
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = svc.GetFeed(ctx, FeedRequest{Type: "hot", Limit: 20})
	}
}

// ==============================================
// 【基准测试 2】并发压测 Feed 接口
// ==============================================

func BenchmarkFeed_Concurrent(b *testing.B) {
	benchmarks := []struct {
		name       string
		concurrent int
		withCache  bool
	}{
		{"10goroutines_nocache", 10, false},
		{"100goroutines_nocache", 100, false},
		{"10goroutines_cache", 10, true},
		{"100goroutines_cache", 100, true},
		{"1000goroutines_cache", 1000, true},
	}
	for _, bm := range benchmarks {
		b.Run(bm.name, func(b *testing.B) {
			videoRepo := newBenchmarkVideoRepo(1000)
			accountRepo := newBenchmarkAccountRepo()
			likeRepo := newBenchmarkLikeRepo()
			socialRepo := newBenchmarkSocialRepo()
			var cache CacheClient
			if bm.withCache {
				cache = newMockRedis()
			}
			svc := NewFeedService(videoRepo, accountRepo, likeRepo, socialRepo, cache, "http://test.com")
			ctx := context.Background()
			if bm.withCache {
				_, _ = svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 20})
			}
			var wg sync.WaitGroup
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				wg.Add(bm.concurrent)
				for c := 0; c < bm.concurrent; c++ {
					go func() {
						defer wg.Done()
						_, _ = svc.GetFeed(ctx, FeedRequest{Type: "latest", Limit: 20})
					}()
				}
				wg.Wait()
			}
		})
	}
}

// ==============================================
// 【基准测试 3】热度算法性能
// ==============================================

func BenchmarkCalculateHotScore(b *testing.B) {
	svc := NewFeedService(nil, nil, nil, nil, nil, "http://test.com")
	items := []FeedItem{
		{LikeCount: 100, CommentCount: 50, ViewCount: 5000, CreatedAt: time.Now().Add(-1 * time.Hour)},
		{LikeCount: 500, CommentCount: 200, ViewCount: 20000, CreatedAt: time.Now().Add(-2 * time.Hour)},
		{LikeCount: 1000, CommentCount: 500, ViewCount: 100000, CreatedAt: time.Now().Add(-6 * time.Hour)},
		{LikeCount: 5000, CommentCount: 2000, ViewCount: 500000, CreatedAt: time.Now().Add(-24 * time.Hour)},
		{LikeCount: 10000, CommentCount: 5000, ViewCount: 1000000, CreatedAt: time.Now().Add(-48 * time.Hour)},
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, item := range items {
			_ = svc.calculateHotScore(item)
		}
	}
}

func BenchmarkSortByHotScore_1000items(b *testing.B) {
	svc := NewFeedService(nil, nil, nil, nil, nil, "http://test.com")
	items := make([]FeedItem, 0, 1000)
	for i := 0; i < 1000; i++ {
		items = append(items, FeedItem{
			LikeCount:    int64(1000 - i),
			CommentCount: int64((1000 - i) / 5),
			ViewCount:    int64((1000 - i) * 10),
			CreatedAt:    time.Now().Add(-time.Duration(i) * time.Minute),
		})
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sorted := svc.sortByHotScore(items)
		_ = sorted
	}
}

// ==============================================
// 【基准测试 4】buildFeedItems：批量查询 vs 单次查询
// ==============================================

// buildFeedItems_Naive 模拟优化前：每个视频单独查询用户
func (fs *FeedService) buildFeedItems_Naive(ctx context.Context, videos []*video.Video, accountID uint) ([]FeedItem, error) {
	if len(videos) == 0 {
		return []FeedItem{}, nil
	}
	items := make([]FeedItem, 0, len(videos))
	for _, v := range videos {
		acc, err := fs.accountRepo.FindByID(ctx, v.AccountID)
		if err != nil {
			continue
		}
		items = append(items, FeedItem{
			VideoID:      v.ID,
			AccountID:    v.AccountID,
			Username:     acc.Username,
			AvatarURL:    acc.AvatarURL,
			Title:        v.Title,
			VideoURL:     fs.baseURL + "/" + v.VideoPath,
			CoverURL:     fs.baseURL + "/" + v.CoverPath,
			Duration:     v.Duration,
			Description:  v.Description,
			Tags:         v.Tags,
			ViewCount:    v.ViewCount,
			LikeCount:    v.LikeCount,
			CommentCount: v.CommentCount,
			CreatedAt:    v.CreatedAt,
			IsLiked:      false,
		})
	}
	return items, nil
}

func BenchmarkBuildFeedItems_Naive(b *testing.B) {
	benchmarks := []struct {
		name  string
		limit int
	}{
		{"20items", 20},
		{"50items", 50},
		{"100items", 100},
	}
	for _, bm := range benchmarks {
		b.Run(bm.name, func(b *testing.B) {
			videoRepo := newBenchmarkVideoRepo(1000)
			accountRepo := newBenchmarkAccountRepo()
			svc := NewFeedService(videoRepo, accountRepo, nil, nil, nil, "http://test.com")
			ctx := context.Background()
			videos, _ := videoRepo.FindLatest(ctx, bm.limit, 0)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_, _ = svc.buildFeedItems_Naive(ctx, videos, 0)
			}
		})
	}
}

func BenchmarkBuildFeedItems_Optimized(b *testing.B) {
	benchmarks := []struct {
		name  string
		limit int
	}{
		{"20items", 20},
		{"50items", 50},
		{"100items", 100},
	}
	for _, bm := range benchmarks {
		b.Run(bm.name, func(b *testing.B) {
			videoRepo := newBenchmarkVideoRepo(1000)
			accountRepo := newBenchmarkAccountRepo()
			svc := NewFeedService(videoRepo, accountRepo, nil, nil, nil, "http://test.com")
			ctx := context.Background()
			videos, _ := videoRepo.FindLatest(ctx, bm.limit, 0)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_, _ = svc.buildFeedItems(ctx, videos, 0)
			}
		})
	}
}

func (r *benchmarkVideoRepo) FindLatestBefore(ctx context.Context, limit int, beforeCreatedAt time.Time, beforeID uint) ([]*video.Video, error) {
	return r.FindLatest(ctx, limit, 0)
}

func (r *benchmarkVideoRepo) FindByAccountIDsBefore(ctx context.Context, accountIDs []uint, limit int, beforeCreatedAt time.Time, beforeID uint) ([]*video.Video, error) {
	return r.FindByAccountIDs(ctx, accountIDs, limit, 0)
}

func (r *benchmarkSocialRepo) FilterFollowing(ctx context.Context, accountID uint, targetIDs []uint) (map[uint]bool, error) {
	return map[uint]bool{}, nil
}
