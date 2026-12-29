package feed

import (
	"context"
	"sync"
	"testing"
	"time"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/like"
	"feedsystem_video_go/internal/social"
	"feedsystem_video_go/internal/video"

	"github.com/stretchr/testify/assert"
)

// mockVideoRepo
type mockVideoRepo struct {
	mu     sync.RWMutex
	videos map[uint]*video.Video
	nextID uint
}

func newMockVideoRepoForFeed() *mockVideoRepo {
	return &mockVideoRepo{
		videos: make(map[uint]*video.Video),
		nextID: 1,
	}
}

func (m *mockVideoRepo) CreateVideo(ctx context.Context, v *video.Video) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v.ID == 0 {
		v.ID = m.nextID
		m.nextID++
	}
	cp := *v
	m.videos[cp.ID] = &cp
	return nil
}

func (m *mockVideoRepo) FindByID(ctx context.Context, id uint) (*video.Video, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if v, ok := m.videos[id]; ok {
		cp := *v
		return &cp, nil
	}
	return nil, nil
}

func (m *mockVideoRepo) FindByAccountID(ctx context.Context, accountID uint, page, limit int) ([]*video.Video, int64, error) {
	return nil, 0, nil
}

func (m *mockVideoRepo) DeleteVideo(ctx context.Context, id uint) error {
	return nil
}

func (m *mockVideoRepo) UpdateVideo(ctx context.Context, id uint, updates map[string]interface{}) error {
	return nil
}

func (m *mockVideoRepo) IncreaseViewCount(ctx context.Context, videoID uint) error {
	return nil
}
func (m *mockVideoRepo) IncreaseLikeCount(ctx context.Context, videoID uint) error {
	return nil
}
func (m *mockVideoRepo) DecreaseLikeCount(ctx context.Context, videoID uint) error {
	return nil
}
func (m *mockVideoRepo) IncreaseCommentCount(ctx context.Context, videoID uint) error {
	return nil
}
func (m *mockVideoRepo) DecreaseCommentCount(ctx context.Context, videoID uint) error {
	return nil
}

func (m *mockVideoRepo) FindLatest(ctx context.Context, limit, offset int) ([]*video.Video, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var list []*video.Video
	for _, v := range m.videos {
		cp := *v
		list = append(list, &cp)
	}
	return list, nil
}

func (m *mockVideoRepo) FindByAccountIDs(ctx context.Context, accountIDs []uint, limit, offset int) ([]*video.Video, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	idSet := make(map[uint]bool)
	for _, id := range accountIDs {
		idSet[id] = true
	}
	var list []*video.Video
	for _, v := range m.videos {
		if idSet[v.AccountID] {
			cp := *v
			list = append(list, &cp)
		}
	}
	return list, nil
}

func (m *mockVideoRepo) FindByTag(ctx context.Context, tag string, limit, offset int) ([]*video.Video, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var list []*video.Video
	for _, v := range m.videos {
		if containsTag(v.Tags, tag) {
			cp := *v
			list = append(list, &cp)
		}
	}
	return list, nil
}

func (m *mockVideoRepo) Search(ctx context.Context, keyword string, limit, offset int) ([]*video.Video, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var list []*video.Video
	for _, v := range m.videos {
		cp := *v
		list = append(list, &cp)
	}
	return list, nil
}

func (m *mockVideoRepo) FindByIDs(ctx context.Context, ids []uint) ([]*video.Video, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	idSet := make(map[uint]bool)
	for _, id := range ids {
		idSet[id] = true
	}
	var list []*video.Video
	for _, v := range m.videos {
		if idSet[v.ID] {
			cp := *v
			list = append(list, &cp)
		}
	}
	return list, nil
}

// mockAccountRepo
type mockAccountRepo struct {
	mu       sync.RWMutex
	accounts map[uint]*account.Account
	nextID   uint
}

func newMockAccountRepoForFeed() *mockAccountRepo {
	return &mockAccountRepo{
		accounts: make(map[uint]*account.Account),
		nextID:   1,
	}
}

func (m *mockAccountRepo) CreateAccount(ctx context.Context, acc *account.Account) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if acc.ID == 0 {
		acc.ID = m.nextID
		m.nextID++
	}
	cp := *acc
	m.accounts[cp.ID] = &cp
	return nil
}

func (m *mockAccountRepo) FindByID(ctx context.Context, id uint) (*account.Account, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if a, ok := m.accounts[id]; ok {
		cp := *a
		return &cp, nil
	}
	return nil, nil
}
func (m *mockAccountRepo) FindByUsername(ctx context.Context, username string) (*account.Account, error) {
	return nil, nil
}
func (m *mockAccountRepo) FindByUsernames(ctx context.Context, usernames []string) ([]*account.Account, error) {
	return nil, nil
}
func (m *mockAccountRepo) FindByIDs(ctx context.Context, ids []uint) ([]*account.Account, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	idSet := make(map[uint]bool)
	for _, id := range ids {
		idSet[id] = true
	}
	var list []*account.Account
	for _, a := range m.accounts {
		if idSet[a.ID] {
			cp := *a
			list = append(list, &cp)
		}
	}
	return list, nil
}
func (m *mockAccountRepo) SearchByIDs(ctx context.Context, ids []uint, keyword string, limit int) ([]*account.Account, error) {
	return nil, nil
}
func (m *mockAccountRepo) RenameWithToken(ctx context.Context, id uint, newUsername string, token string) error {
	return nil
}
func (m *mockAccountRepo) ChangePassword(ctx context.Context, id uint, newPassword string) error {
	return nil
}
func (m *mockAccountRepo) Login(ctx context.Context, id uint, token, refreshToken string) error {
	return nil
}
func (m *mockAccountRepo) Logout(ctx context.Context, id uint) error {
	return nil
}
func (m *mockAccountRepo) UpdateAvatar(ctx context.Context, accountID uint, avatarURL string) error {
	return nil
}
func (m *mockAccountRepo) UpdateFields(ctx context.Context, id uint, updates map[string]interface{}) error {
	return nil
}
func (m *mockAccountRepo) SearchByUsername(ctx context.Context, keyword string, limit int) ([]*account.Account, error) {
	return nil, nil
}

// mockLikeRepo
type mockLikeRepo struct {
	mu    sync.RWMutex
	likes map[string]bool
}

func newMockLikeRepoForFeed() *mockLikeRepo {
	return &mockLikeRepo{likes: make(map[string]bool)}
}

func likeKey(a, v uint) string {
	return string(rune(a)) + "-" + string(rune(v))
}

func (m *mockLikeRepo) CreateLike(ctx context.Context, l *like.Like) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// 与真实仓库一致：唯一索引冲突时不插入，返回 false
	if m.likes[likeKey(l.AccountID, l.VideoID)] {
		return false, nil
	}
	m.likes[likeKey(l.AccountID, l.VideoID)] = true
	return true, nil
}
func (m *mockLikeRepo) DeleteLike(ctx context.Context, accountID, videoID uint) error { return nil }
func (m *mockLikeRepo) FindLike(ctx context.Context, accountID, videoID uint) (*like.Like, error) {
	return nil, nil
}
func (m *mockLikeRepo) ExistsLike(ctx context.Context, accountID, videoID uint) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.likes[likeKey(accountID, videoID)]
	return ok, nil
}
func (m *mockLikeRepo) FindLikedVideoIDs(ctx context.Context, accountID uint, videoIDs []uint) (map[uint]bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	liked := make(map[uint]bool)
	for _, v := range videoIDs {
		if _, ok := m.likes[likeKey(accountID, v)]; ok {
			liked[v] = true
		}
	}
	return liked, nil
}
func (m *mockLikeRepo) CountByVideoID(ctx context.Context, videoID uint) (int64, error) {
	return 0, nil
}
func (m *mockLikeRepo) FindByAccountID(ctx context.Context, accountID uint, cursor, limit int) ([]*like.Like, int64, error) {
	return nil, 0, nil
}

// mockSocialRepo
type mockSocialRepo struct {
	mu          sync.RWMutex
	follows     map[string]bool
	following   map[uint][]uint
	filterCalls int
}

func newMockSocialRepoForFeed() *mockSocialRepo {
	return &mockSocialRepo{
		follows:   make(map[string]bool),
		following: make(map[uint][]uint),
	}
}

func socialKey(a, t uint) string {
	return string(rune(a)) + "-" + string(rune(t))
}

func (m *mockSocialRepo) Follow(ctx context.Context, accountID, targetID uint) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.follows[socialKey(accountID, targetID)] = true
	m.following[accountID] = append(m.following[accountID], targetID)
	return nil
}
func (m *mockSocialRepo) Unfollow(ctx context.Context, accountID, targetID uint) error { return nil }
func (m *mockSocialRepo) IsFollowing(ctx context.Context, accountID, targetID uint) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.follows[socialKey(accountID, targetID)]
	return ok, nil
}
func (m *mockSocialRepo) GetFollowers(ctx context.Context, targetID uint, page, limit int) ([]*social.Follow, int64, error) {
	return nil, 0, nil
}
func (m *mockSocialRepo) GetFollowing(ctx context.Context, accountID uint, page, limit int) ([]*social.Follow, int64, error) {
	return nil, 0, nil
}
func (m *mockSocialRepo) CountFollowers(ctx context.Context, targetID uint) (int64, error) {
	return 0, nil
}
func (m *mockSocialRepo) CountFollowing(ctx context.Context, accountID uint) (int64, error) {
	return 0, nil
}
func (m *mockSocialRepo) GetFollowingIDs(ctx context.Context, accountID uint) ([]uint, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.following[accountID], nil
}

func newTestFeedService() (*FeedService, *mockVideoRepo, *mockAccountRepo) {
	videoRepo := newMockVideoRepoForFeed()
	accountRepo := newMockAccountRepoForFeed()
	likeRepo := newMockLikeRepoForFeed()
	socialRepo := newMockSocialRepoForFeed()

	acc := &account.Account{ID: 1, Username: "author", AvatarURL: "http://ex.com/a.png"}
	accountRepo.CreateAccount(context.Background(), acc)

	for i := 1; i <= 5; i++ {
		videoRepo.CreateVideo(context.Background(), &video.Video{
			ID:           uint(i),
			AccountID:    1,
			Title:        "video" + string(rune('0'+i)),
			VideoPath:    "v.mp4",
			CoverPath:    "c.jpg",
			Tags:         "fun,tech",
			ViewCount:    int64(i * 10),
			LikeCount:    int64(i * 5),
			CommentCount: int64(i),
			CreatedAt:    time.Now(),
		})
	}

	svc := NewFeedService(videoRepo, accountRepo, likeRepo, socialRepo, nil, "http://localhost")
	return svc, videoRepo, accountRepo
}

func TestGetFeed_Latest(t *testing.T) {
	svc, _, _ := newTestFeedService()
	resp, err := svc.GetFeed(context.Background(), FeedRequest{Type: "latest", Limit: 10})
	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.GreaterOrEqual(t, len(resp.Items), 1)
}

func TestGetFeed_Hot(t *testing.T) {
	svc, _, _ := newTestFeedService()
	resp, err := svc.GetFeed(context.Background(), FeedRequest{Type: "hot", Limit: 10})
	assert.NoError(t, err)
	assert.NotNil(t, resp)
}

func TestGetFeed_Following_Empty(t *testing.T) {
	svc, _, _ := newTestFeedService()
	resp, err := svc.GetFeed(context.Background(), FeedRequest{Type: "following", Limit: 10, AccountID: 1})
	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.Equal(t, 0, len(resp.Items))
}

func TestGetFeed_Following_WithFollowedUser(t *testing.T) {
	videoRepo := newMockVideoRepoForFeed()
	accountRepo := newMockAccountRepoForFeed()
	likeRepo := newMockLikeRepoForFeed()
	socialRepo := newMockSocialRepoForFeed()

	// 创建2个用户
	accountRepo.CreateAccount(context.Background(), &account.Account{ID: 1, Username: "u1", AvatarURL: "a.png"})
	accountRepo.CreateAccount(context.Background(), &account.Account{ID: 2, Username: "u2", AvatarURL: "b.png"})

	// 用户2创建视频
	videoRepo.CreateVideo(context.Background(), &video.Video{
		ID:        100,
		AccountID: 2,
		Title:     "video",
		VideoPath: "v.mp4",
		CoverPath: "c.jpg",
		CreatedAt: time.Now(),
	})

	// 用户1关注用户2
	socialRepo.Follow(context.Background(), 1, 2)

	svc := NewFeedService(videoRepo, accountRepo, likeRepo, socialRepo, nil, "http://localhost")
	resp, err := svc.GetFeed(context.Background(), FeedRequest{Type: "following", Limit: 10, AccountID: 1})
	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.GreaterOrEqual(t, len(resp.Items), 1)
}

func TestGetFeed_Tag(t *testing.T) {
	svc, _, _ := newTestFeedService()
	resp, err := svc.GetFeed(context.Background(), FeedRequest{Type: "tag", Limit: 10, Tag: "fun"})
	assert.NoError(t, err)
	assert.NotNil(t, resp)
}

func TestGetFeed_Search(t *testing.T) {
	svc, _, _ := newTestFeedService()
	resp, err := svc.GetFeed(context.Background(), FeedRequest{Type: "search", Limit: 10, Tag: "fun"})
	assert.NoError(t, err)
	assert.NotNil(t, resp)
}

func TestGetFeed_Default(t *testing.T) {
	svc, _, _ := newTestFeedService()
	resp, err := svc.GetFeed(context.Background(), FeedRequest{Type: "", Limit: 10})
	assert.NoError(t, err)
	assert.NotNil(t, resp)
}

func TestGetFeed_InvalidLimit(t *testing.T) {
	svc, _, _ := newTestFeedService()
	// Limit=0 应被设置为默认值20
	resp, err := svc.GetFeed(context.Background(), FeedRequest{Type: "latest", Limit: 0})
	assert.NoError(t, err)
	assert.NotNil(t, resp)
}

func TestContainsTag(t *testing.T) {
	assert.True(t, containsTag("fun,tech", "fun"))
	assert.True(t, containsTag("fun,tech", "tech"))
	assert.False(t, containsTag("fun,tech", "other"))
	assert.False(t, containsTag("", "fun"))
	assert.False(t, containsTag("fun", ""))
}

func TestCalculateHotScore(t *testing.T) {
	svc, _, _ := newTestFeedService()
	item := FeedItem{
		LikeCount:    100,
		CommentCount: 50,
		ViewCount:    1000,
		CreatedAt:    time.Now(),
	}
	score := svc.calculateHotScore(item)
	assert.Greater(t, score, int64(0))

	// 新内容得分应该更高
	oldItem := FeedItem{
		LikeCount:    100,
		CommentCount: 50,
		ViewCount:    1000,
		CreatedAt:    time.Now().Add(-7 * 24 * time.Hour),
	}
	oldScore := svc.calculateHotScore(oldItem)
	assert.Greater(t, score, oldScore)
}

func TestSortByHotScore(t *testing.T) {
	svc, _, _ := newTestFeedService()
	items := []FeedItem{
		{LikeCount: 1, CommentCount: 0, ViewCount: 0, CreatedAt: time.Now()},
		{LikeCount: 100, CommentCount: 50, ViewCount: 1000, CreatedAt: time.Now()},
		{LikeCount: 10, CommentCount: 5, ViewCount: 100, CreatedAt: time.Now()},
	}
	sorted := svc.sortByHotScore(items)
	assert.Equal(t, 3, len(sorted))
	// 第一个应该是得分最高的
	assert.GreaterOrEqual(t, sorted[0].LikeCount, sorted[1].LikeCount)
}

func TestEncodeDecodeFeedItems(t *testing.T) {
	items := []FeedItem{
		{VideoID: 1, Username: "u1", Title: "t1", CreatedAt: time.Now()},
	}
	encoded, err := encodeFeedItems(items)
	assert.NoError(t, err)
	assert.NotEmpty(t, encoded)

	var decoded []FeedItem
	err = decodeFeedItems(encoded, &decoded)
	assert.NoError(t, err)
	assert.Len(t, decoded, 1)
}

// 键集翻页由 latest_pagination_test.go 里专门的仓库实现覆盖；这个 mock 只满足接口。
func (m *mockVideoRepo) FindLatestBefore(ctx context.Context, limit int, beforeCreatedAt time.Time, beforeID uint) ([]*video.Video, error) {
	return nil, nil
}

func (m *mockVideoRepo) FindByAccountIDsBefore(ctx context.Context, accountIDs []uint, limit int, beforeCreatedAt time.Time, beforeID uint) ([]*video.Video, error) {
	return nil, nil
}

func (m *mockSocialRepo) FilterFollowing(ctx context.Context, accountID uint, targetIDs []uint) (map[uint]bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	m.filterCalls++
	result := make(map[uint]bool)
	for _, id := range m.following[accountID] {
		result[id] = true
	}
	return result, nil
}
