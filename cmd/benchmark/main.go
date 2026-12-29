package main

import (
	"context"
	"fmt"
	"sync"
	"time"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/feed"
	"feedsystem_video_go/internal/like"
	"feedsystem_video_go/internal/social"
	"feedsystem_video_go/internal/video"
)

// Mock Redis 缓存
type mockRedis struct {
	mu    sync.RWMutex
	store map[string]string
	exp   map[string]time.Time
}

func newMockRedis() *mockRedis {
	return &mockRedis{store: make(map[string]string), exp: make(map[string]time.Time)}
}

func (m *mockRedis) Key(format string, args ...interface{}) string {
	return fmt.Sprintf(format, args...)
}

func (m *mockRedis) Get(ctx context.Context, key string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if v, ok := m.store[key]; ok {
		return v, nil
	}
	return "", fmt.Errorf("not found")
}

func (m *mockRedis) Set(ctx context.Context, key string, value interface{}, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.store[key] = value.(string)
	m.exp[key] = time.Now().Add(ttl)
	return nil
}

func (m *mockRedis) ZAdd(ctx context.Context, key string, members ...interface{}) error {
	return nil
}

func (m *mockRedis) ZRevRange(ctx context.Context, key string, start, stop int64) ([]string, error) {
	return nil, nil
}

func (m *mockRedis) ZRem(ctx context.Context, key string, members ...interface{}) error {
	return nil
}

// Mock Repo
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

func (r *benchmarkVideoRepo) FindLatestBefore(ctx context.Context, limit int, beforeCreatedAt time.Time, beforeID uint) ([]*video.Video, error) {
	return r.FindLatest(ctx, limit, 0)
}

func (r *benchmarkVideoRepo) FindByAccountIDsBefore(ctx context.Context, accountIDs []uint, limit int, beforeCreatedAt time.Time, beforeID uint) ([]*video.Video, error) {
	return r.FindByAccountIDs(ctx, accountIDs, limit, 0)
}

func (r *benchmarkVideoRepo) FindByID(ctx context.Context, id uint) (*video.Video, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.byID[id], nil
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
	return r.accounts[id], nil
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

func (r *benchmarkSocialRepo) FilterFollowing(ctx context.Context, accountID uint, targetIDs []uint) (map[uint]bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make(map[uint]bool)
	for _, id := range r.following[accountID] {
		result[id] = true
	}
	return result, nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// Naive buildFeedItems - 每个视频单独查询用户
func buildFeedItemsNaive(ctx context.Context, svc *feed.FeedService, videos []*video.Video, accountID uint, accountRepo account.AccountRepo) ([]feed.FeedItem, error) {
	if len(videos) == 0 {
		return []feed.FeedItem{}, nil
	}
	items := make([]feed.FeedItem, 0, len(videos))
	for _, v := range videos {
		acc, err := accountRepo.FindByID(ctx, v.AccountID)
		if err != nil {
			continue
		}
		items = append(items, feed.FeedItem{
			VideoID:      v.ID,
			AccountID:    v.AccountID,
			Username:     acc.Username,
			AvatarURL:    acc.AvatarURL,
			Title:        v.Title,
			VideoURL:     "http://test.com/" + v.VideoPath,
			CoverURL:     "http://test.com/" + v.CoverPath,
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

func runBench(name string, n int, fn func() error) float64 {
	var total time.Duration
	for i := 0; i < n; i++ {
		start := time.Now()
		_ = fn()
		total += time.Since(start)
	}
	avg := total / time.Duration(n)
	fmt.Printf("  %-40s  %d iterations, avg=%s/op\n", name, n, avg)
	return float64(avg.Microseconds()) // 返回微秒单位
}

func main() {
	fmt.Println("================================================================")
	fmt.Println("  Feed System Performance Benchmark")
	fmt.Println("================================================================")
	fmt.Println()

	ctx := context.Background()

	// ============================================
	// Test 1: Feed Latest - 缓存 vs 无缓存
	// ============================================
	fmt.Println("【1】Feed Latest - 缓存 vs 无缓存")
	fmt.Println("----------------------------------------------------------------")

	for _, numVideos := range []int{100, 1000, 10000} {
		videoRepo := newBenchmarkVideoRepo(numVideos)
		accountRepo := newBenchmarkAccountRepo()
		likeRepo := newBenchmarkLikeRepo()
		socialRepo := newBenchmarkSocialRepo()

		// No cache
		svcNoCache := feed.NewFeedService(videoRepo, accountRepo, likeRepo, socialRepo, nil, "http://test.com")
		var noCacheAvg float64
		n := 0
		if numVideos <= 1000 {
			n = 1000
		} else {
			n = 500
		}
		var total time.Duration
		for i := 0; i < n; i++ {
			start := time.Now()
			_, _ = svcNoCache.GetFeed(ctx, feed.FeedRequest{Type: "latest", Limit: 20})
			total += time.Since(start)
		}
		noCacheAvg = float64(total.Microseconds()) / float64(n)

		// With cache
		cache := newMockRedis()
		svcCache := feed.NewFeedService(videoRepo, accountRepo, likeRepo, socialRepo, cache, "http://test.com")
		_, _ = svcCache.GetFeed(ctx, feed.FeedRequest{Type: "latest", Limit: 20}) // Warm up

		total = 0
		for i := 0; i < n; i++ {
			start := time.Now()
			_, _ = svcCache.GetFeed(ctx, feed.FeedRequest{Type: "latest", Limit: 20})
			total += time.Since(start)
		}
		cacheAvg := float64(total.Microseconds()) / float64(n)

		speedup := noCacheAvg / cacheAvg
		fmt.Printf("  Data set: %5d videos, %d iterations\n", numVideos, n)
		fmt.Printf("    No cache:   %8.2f us/op\n", noCacheAvg)
		fmt.Printf("    With cache: %8.2f us/op\n", cacheAvg)
		fmt.Printf("    Speedup:    %8.2fx\n", speedup)
		fmt.Println()
	}

	// ============================================
	// Test 2: Feed Hot - 缓存 vs 无缓存
	// ============================================
	fmt.Println("【2】Feed Hot - 缓存 vs 无缓存")
	fmt.Println("----------------------------------------------------------------")

	videoRepo := newBenchmarkVideoRepo(1000)
	accountRepo := newBenchmarkAccountRepo()
	likeRepo := newBenchmarkLikeRepo()
	socialRepo := newBenchmarkSocialRepo()

	n := 500
	var total time.Duration

	// No cache
	svcNoCache := feed.NewFeedService(videoRepo, accountRepo, likeRepo, socialRepo, nil, "http://test.com")
	total = 0
	for i := 0; i < n; i++ {
		start := time.Now()
		_, _ = svcNoCache.GetFeed(ctx, feed.FeedRequest{Type: "hot", Limit: 20})
		total += time.Since(start)
	}
	noCacheAvg := float64(total.Microseconds()) / float64(n)

	// With cache
	cache := newMockRedis()
	svcCache := feed.NewFeedService(videoRepo, accountRepo, likeRepo, socialRepo, cache, "http://test.com")
	_, _ = svcCache.GetFeed(ctx, feed.FeedRequest{Type: "hot", Limit: 20})
	total = 0
	for i := 0; i < n; i++ {
		start := time.Now()
		_, _ = svcCache.GetFeed(ctx, feed.FeedRequest{Type: "hot", Limit: 20})
		total += time.Since(start)
	}
	cacheAvg := float64(total.Microseconds()) / float64(n)

	fmt.Printf("  Data set: %5d videos, %d iterations\n", 1000, n)
	fmt.Printf("    No cache:   %8.2f us/op\n", noCacheAvg)
	fmt.Printf("    With cache: %8.2f us/op\n", cacheAvg)
	fmt.Printf("    Speedup:    %8.2fx\n", noCacheAvg/cacheAvg)
	fmt.Println()

	// ============================================
	// Test 3: buildFeedItems - 批量查询 vs 单次查询
	// ============================================
	fmt.Println("【3】buildFeedItems - 批量查询 vs 单次查询")
	fmt.Println("----------------------------------------------------------------")

	for _, limit := range []int{20, 50, 100} {
		vRepo := newBenchmarkVideoRepo(1000)
		aRepo := newBenchmarkAccountRepo()
		lRepo := newBenchmarkLikeRepo()
		sRepo := newBenchmarkSocialRepo()

		svc := feed.NewFeedService(vRepo, aRepo, lRepo, sRepo, nil, "http://test.com")
		videos, _ := vRepo.FindLatest(ctx, limit, 0)

		n := 1000

		// Naive - 单次查询
		total = 0
		for i := 0; i < n; i++ {
			start := time.Now()
			_, _ = buildFeedItemsNaive(ctx, svc, videos, 0, aRepo)
			total += time.Since(start)
		}
		naiveAvg := float64(total.Microseconds()) / float64(n)

		// Optimized - 批量查询
		total = 0
		for i := 0; i < n; i++ {
			start := time.Now()
			_, _ = svc.BuildFeedItems(ctx, videos, 0)
			total += time.Since(start)
		}
		optimizedAvg := float64(total.Microseconds()) / float64(n)

		fmt.Printf("  %d items, %d iterations\n", limit, n)
		fmt.Printf("    Naive (N queries):   %8.2f us/op\n", naiveAvg)
		fmt.Printf("    Optimized (1 batch):%8.2f us/op\n", optimizedAvg)
		fmt.Printf("    Speedup:             %8.2fx\n", naiveAvg/optimizedAvg)
		fmt.Println()
	}

	// ============================================
	// Test 4: Hot Score Algorithm
	// ============================================
	fmt.Println("【4】热度算法 & 排序性能")
	fmt.Println("----------------------------------------------------------------")

	svc := feed.NewFeedService(nil, nil, nil, nil, nil, "http://test.com")
	items := make([]feed.FeedItem, 0, 1000)
	for i := 0; i < 1000; i++ {
		items = append(items, feed.FeedItem{
			LikeCount:    int64(1000 - i),
			CommentCount: int64((1000 - i) / 5),
			ViewCount:    int64((1000 - i) * 10),
			CreatedAt:    time.Now().Add(-time.Duration(i) * time.Minute),
		})
	}

	n = 10000
	total = 0
	for i := 0; i < n; i++ {
		start := time.Now()
		_ = svc.SortByHotScore(items)
		total += time.Since(start)
	}
	avg := float64(total.Microseconds()) / float64(n)
	fmt.Printf("  Sort 1000 items by hot score, %d iterations\n", n)
	fmt.Printf("    Avg: %8.2f us/op\n", avg)
	fmt.Println()

	// ============================================
	// Test 5: Concurrent Feed Request
	// ============================================
	fmt.Println("【5】并发 Feed 请求压测")
	fmt.Println("----------------------------------------------------------------")

	for _, concurrent := range []int{10, 100, 1000} {
		vRepo := newBenchmarkVideoRepo(1000)
		aRepo := newBenchmarkAccountRepo()
		lRepo := newBenchmarkLikeRepo()
		sRepo := newBenchmarkSocialRepo()
		cache := newMockRedis()
		svc := feed.NewFeedService(vRepo, aRepo, lRepo, sRepo, cache, "http://test.com")
		_, _ = svc.GetFeed(ctx, feed.FeedRequest{Type: "latest", Limit: 20}) // Warm up

		n := 10
		total = 0
		for i := 0; i < n; i++ {
			var wg sync.WaitGroup
			wg.Add(concurrent)
			start := time.Now()
			for c := 0; c < concurrent; c++ {
				go func() {
					defer wg.Done()
					_, _ = svc.GetFeed(ctx, feed.FeedRequest{Type: "latest", Limit: 20})
				}()
			}
			wg.Wait()
			total += time.Since(start)
		}
		avg := float64(total.Milliseconds()) / float64(n)
		throughput := float64(concurrent) / avg * 1000
		fmt.Printf("  %4d concurrent goroutines, %d iterations\n", concurrent, n)
		fmt.Printf("    Batch avg: %8.2f ms/batch\n", avg)
		fmt.Printf("    Throughput: %8.2f req/s\n", throughput)
		fmt.Println()
	}

	fmt.Println("================================================================")
	fmt.Println("  Benchmark Complete")
	fmt.Println("================================================================")
}
