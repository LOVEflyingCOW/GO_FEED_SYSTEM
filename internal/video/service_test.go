package video

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/search"

	"github.com/stretchr/testify/assert"
	"gorm.io/gorm"
)

// mockVideoRepo 用于测试 VideoService
type mockVideoRepo struct {
	mu       sync.RWMutex
	videos   map[uint]*Video
	nextID   uint
	viewIncs map[uint]int
}

func newMockVideoRepo() *mockVideoRepo {
	return &mockVideoRepo{
		videos:   make(map[uint]*Video),
		nextID:   1,
		viewIncs: make(map[uint]int),
	}
}

func (m *mockVideoRepo) CreateVideo(ctx context.Context, v *Video) error {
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

func (m *mockVideoRepo) FindByID(ctx context.Context, id uint) (*Video, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if v, ok := m.videos[id]; ok {
		cp := *v
		return &cp, nil
	}
	return nil, gorm.ErrRecordNotFound
}

func (m *mockVideoRepo) FindByAccountID(ctx context.Context, accountID uint, page, limit int) ([]*Video, int64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var list []*Video
	for _, v := range m.videos {
		if v.AccountID == accountID {
			cp := *v
			list = append(list, &cp)
		}
	}
	return list, int64(len(list)), nil
}

func (m *mockVideoRepo) DeleteVideo(ctx context.Context, id uint) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.videos[id]; !ok {
		return gorm.ErrRecordNotFound
	}
	delete(m.videos, id)
	return nil
}

func (m *mockVideoRepo) UpdateVideo(ctx context.Context, id uint, updates map[string]interface{}) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.videos[id]
	if !ok {
		return gorm.ErrRecordNotFound
	}
	for key, value := range updates {
		s, isString := value.(string)
		if !isString {
			continue
		}
		switch key {
		case "visibility":
			v.Visibility = s
		case "content_tags":
			v.ContentTags = s
		}
	}
	return nil
}

func (m *mockVideoRepo) IncreaseViewCount(ctx context.Context, videoID uint) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.viewIncs[videoID]++
	return nil
}

func (m *mockVideoRepo) IncreaseLikeCount(ctx context.Context, videoID uint) error    { return nil }
func (m *mockVideoRepo) DecreaseLikeCount(ctx context.Context, videoID uint) error    { return nil }
func (m *mockVideoRepo) IncreaseCommentCount(ctx context.Context, videoID uint) error { return nil }
func (m *mockVideoRepo) DecreaseCommentCount(ctx context.Context, videoID uint) error { return nil }
func (m *mockVideoRepo) FindLatest(ctx context.Context, limit, offset int) ([]*Video, error) {
	return nil, nil
}
func (m *mockVideoRepo) FindByAccountIDs(ctx context.Context, accountIDs []uint, limit, offset int) ([]*Video, error) {
	return nil, nil
}
func (m *mockVideoRepo) FindByTag(ctx context.Context, tag string, limit, offset int) ([]*Video, error) {
	return nil, nil
}
func (m *mockVideoRepo) Search(ctx context.Context, keyword string, limit, offset int) ([]*Video, error) {
	return nil, nil
}
func (m *mockVideoRepo) FindByIDs(ctx context.Context, ids []uint) ([]*Video, error) { return nil, nil }

// mockAccountRepo 模拟账户仓库
type mockAccountRepo struct {
	mu       sync.RWMutex
	accounts map[uint]*account.Account
}

func newMockAccountRepoForVideo() *mockAccountRepo {
	return &mockAccountRepo{accounts: make(map[uint]*account.Account)}
}

func (m *mockAccountRepo) CreateAccount(ctx context.Context, acc *account.Account) error {
	m.mu.Lock()
	defer m.mu.Unlock()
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
	return nil, gorm.ErrRecordNotFound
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
func (m *mockAccountRepo) Logout(ctx context.Context, id uint) error { return nil }
func (m *mockAccountRepo) UpdateAvatar(ctx context.Context, accountID uint, avatarURL string) error {
	return nil
}
func (m *mockAccountRepo) UpdateFields(ctx context.Context, id uint, updates map[string]interface{}) error {
	return nil
}
func (m *mockAccountRepo) SearchByUsername(ctx context.Context, keyword string, limit int) ([]*account.Account, error) {
	return nil, nil
}

// mockTimeline 模拟时间线服务
type mockTimeline struct {
	mu      sync.Mutex
	called  bool
	lastID  uint
	failErr error
}

func (mt *mockTimeline) AddToTimeline(ctx context.Context, videoID uint) error {
	mt.mu.Lock()
	defer mt.mu.Unlock()
	mt.called = true
	mt.lastID = videoID
	return mt.failErr
}

// ========== UploadVideo 参数校验测试 ==========

func TestUploadVideo_TitleRequired(t *testing.T) {
	videoRepo := newMockVideoRepo()
	accountRepo := newMockAccountRepoForVideo()
	service := NewVideoService(videoRepo, accountRepo, nil, "http://test", nil)

	_, err := service.UploadVideo(context.Background(), 1, "", "desc", "tag", VisibilityPublic, nil, nil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "title is required")
}

func TestUploadVideo_AccountNotFound(t *testing.T) {
	videoRepo := newMockVideoRepo()
	accountRepo := newMockAccountRepoForVideo()
	service := NewVideoService(videoRepo, accountRepo, nil, "http://test", nil)

	_, err := service.UploadVideo(context.Background(), 1, "My Video", "", "", VisibilityPublic, nil, nil)
	assert.Error(t, err)
}

// ========== GetVideo 测试 ==========

func TestGetVideo_Success(t *testing.T) {
	videoRepo := newMockVideoRepo()
	accountRepo := newMockAccountRepoForVideo()
	accountRepo.CreateAccount(context.Background(), &account.Account{
		ID:        1,
		Username:  "testuser",
		AvatarURL: "http://test/avatar.png",
	})
	videoRepo.CreateVideo(context.Background(), &Video{
		ID:        100,
		AccountID: 1,
		Title:     "Test Video",
		VideoPath: "videos/1.mp4",
		CoverPath: "covers/1.jpg",
		ViewCount: 10,
		LikeCount: 5,
		Duration:  60,
		CreatedAt: time.Now(),
	})
	service := NewVideoService(videoRepo, accountRepo, nil, "http://test.com", nil)

	resp, err := service.GetVideo(context.Background(), 100, 0)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.Equal(t, uint(100), resp.ID)
	assert.Equal(t, "testuser", resp.Username)
	assert.Equal(t, "http://test.com/videos/1.mp4", resp.VideoURL)
	assert.Equal(t, "http://test.com/covers/1.jpg", resp.CoverURL)
	assert.Equal(t, int64(10), resp.ViewCount, "reading a video no longer counts as a view")
	assert.Equal(t, int64(5), resp.LikeCount)
	assert.Equal(t, 60, resp.Duration)
}

func TestGetVideo_NotFound(t *testing.T) {
	videoRepo := newMockVideoRepo()
	accountRepo := newMockAccountRepoForVideo()
	service := NewVideoService(videoRepo, accountRepo, nil, "http://test.com", nil)

	resp, err := service.GetVideo(context.Background(), 999, 0)
	assert.Error(t, err)
	assert.Nil(t, resp)
}

// ========== ListVideos 分页测试 ==========

func TestListVideos_EmptyList(t *testing.T) {
	videoRepo := newMockVideoRepo()
	accountRepo := newMockAccountRepoForVideo()
	service := NewVideoService(videoRepo, accountRepo, nil, "http://test.com", nil)

	resp, err := service.ListVideos(context.Background(), 1, 1, 20)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.Equal(t, 0, len(resp.Videos))
	assert.Equal(t, int64(0), resp.Total)
}

func TestListVideos_WithVideos(t *testing.T) {
	videoRepo := newMockVideoRepo()
	accountRepo := newMockAccountRepoForVideo()
	accountRepo.CreateAccount(context.Background(), &account.Account{
		ID:        1,
		Username:  "user1",
		AvatarURL: "http://test/a.png",
	})
	for i := 0; i < 3; i++ {
		videoRepo.CreateVideo(context.Background(), &Video{
			ID:        uint(i + 1),
			AccountID: 1,
			Title:     "video",
			VideoPath: "v.mp4",
			CoverPath: "c.jpg",
			ViewCount: int64(i * 10),
			CreatedAt: time.Now(),
		})
	}
	service := NewVideoService(videoRepo, accountRepo, nil, "http://test.com", nil)

	resp, err := service.ListVideos(context.Background(), 1, 1, 20)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.Equal(t, 3, len(resp.Videos))
	assert.Equal(t, "user1", resp.Videos[0].Username)
}

func TestListVideos_PageNormalization(t *testing.T) {
	videoRepo := newMockVideoRepo()
	accountRepo := newMockAccountRepoForVideo()
	accountRepo.CreateAccount(context.Background(), &account.Account{
		ID:        1,
		Username:  "user1",
		AvatarURL: "a.png",
	})
	videoRepo.CreateVideo(context.Background(), &Video{
		ID:        1,
		AccountID: 1,
		Title:     "video1",
		VideoPath: "v.mp4",
		CoverPath: "c.jpg",
	})
	service := NewVideoService(videoRepo, accountRepo, nil, "http://test.com", nil)

	// page=0, limit=0 应该被规范化
	resp, err := service.ListVideos(context.Background(), 1, 0, 0)
	assert.NoError(t, err)
	assert.NotNil(t, resp)

	// limit > 100 应该被规范化为 20
	resp, err = service.ListVideos(context.Background(), 1, 1, 500)
	assert.NoError(t, err)
	assert.NotNil(t, resp)

	// page=-1 应该被规范化为 1
	resp, err = service.ListVideos(context.Background(), 1, -1, 10)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
}

// ========== DeleteVideo 测试 ==========

func TestDeleteVideo_Success(t *testing.T) {
	videoRepo := newMockVideoRepo()
	accountRepo := newMockAccountRepoForVideo()
	videoRepo.CreateVideo(context.Background(), &Video{
		ID:        100,
		AccountID: 1,
		Title:     "test",
		VideoPath: "",
		CoverPath: "",
	})
	service := NewVideoService(videoRepo, accountRepo, &UploadService{}, "http://test.com", nil)

	err := service.DeleteVideo(context.Background(), 100, 1)
	assert.NoError(t, err)

	// 再删一次应该返回 NotFound
	err = service.DeleteVideo(context.Background(), 100, 1)
	assert.Error(t, err)
}

func TestDeleteVideo_WrongUser(t *testing.T) {
	videoRepo := newMockVideoRepo()
	accountRepo := newMockAccountRepoForVideo()
	videoRepo.CreateVideo(context.Background(), &Video{
		ID:        200,
		AccountID: 1,
		Title:     "test",
		VideoPath: "",
		CoverPath: "",
	})
	service := NewVideoService(videoRepo, accountRepo, &UploadService{}, "http://test.com", nil)

	err := service.DeleteVideo(context.Background(), 200, 999)
	assert.Error(t, err)
}

func TestDeleteVideo_NotFound(t *testing.T) {
	videoRepo := newMockVideoRepo()
	accountRepo := newMockAccountRepoForVideo()
	service := NewVideoService(videoRepo, accountRepo, &UploadService{}, "http://test.com", nil)

	err := service.DeleteVideo(context.Background(), 999, 1)
	assert.Error(t, err)
}

// ========== ReportView 测试 ==========

// 同一观众在去重窗口内的重复播放只计一次；换一个观众会再计一次。
func TestReportView_DedupesPerViewer(t *testing.T) {
	videoRepo := newMockVideoRepo()
	accountRepo := newMockAccountRepoForVideo()
	service := NewVideoService(videoRepo, accountRepo, nil, "http://test.com", nil)
	videoRepo.CreateVideo(context.Background(), &Video{ID: 42, AccountID: 1, Title: "clip"})

	counted, err := service.ReportView(context.Background(), 42, 7, "10.0.0.1")
	assert.NoError(t, err)
	assert.True(t, counted)
	assert.Equal(t, 1, videoRepo.viewIncs[42])

	// 同一个登录用户再次上报：不计数
	counted, err = service.ReportView(context.Background(), 42, 7, "10.0.0.9")
	assert.NoError(t, err)
	assert.False(t, counted)
	assert.Equal(t, 1, videoRepo.viewIncs[42])

	// 换一个观众：计数
	counted, err = service.ReportView(context.Background(), 42, 8, "10.0.0.1")
	assert.NoError(t, err)
	assert.True(t, counted)
	assert.Equal(t, 2, videoRepo.viewIncs[42])

	// 匿名观众按来源 IP 区分
	counted, _ = service.ReportView(context.Background(), 42, 0, "10.0.0.1")
	assert.True(t, counted)
	counted, _ = service.ReportView(context.Background(), 42, 0, "10.0.0.1")
	assert.False(t, counted)
	assert.Equal(t, 3, videoRepo.viewIncs[42])
}

func TestReportView_UnknownVideo(t *testing.T) {
	service := NewVideoService(newMockVideoRepo(), newMockAccountRepoForVideo(), nil, "http://test.com", nil)

	counted, err := service.ReportView(context.Background(), 999, 7, "10.0.0.1")
	assert.ErrorIs(t, err, apierror.ErrVideoNotFound)
	assert.False(t, counted)
}

// 读取详情不改变播放数。
func TestGetVideo_DoesNotInflateViewCount(t *testing.T) {
	videoRepo := newMockVideoRepo()
	accountRepo := newMockAccountRepoForVideo()
	service := NewVideoService(videoRepo, accountRepo, nil, "http://test.com", nil)
	accountRepo.CreateAccount(context.Background(), &account.Account{ID: 1, Username: "owner"})
	videoRepo.CreateVideo(context.Background(), &Video{ID: 42, AccountID: 1, Title: "clip", ViewCount: 5})

	for i := 0; i < 3; i++ {
		resp, err := service.GetVideo(context.Background(), 42, 0)
		assert.NoError(t, err)
		assert.Equal(t, int64(5), resp.ViewCount)
	}
	assert.Equal(t, 0, videoRepo.viewIncs[42])
}

// 窗口过期后同一个观众会再次计数；条目数有上限，不会无限增长。
func TestMemoryViewDeduper(t *testing.T) {
	now := time.Now()
	d := newMemoryViewDeduper()
	d.now = func() time.Time { return now }
	d.maxSize = 3

	first, _ := d.FirstSeen(context.Background(), "k", time.Minute)
	again, _ := d.FirstSeen(context.Background(), "k", time.Minute)
	assert.True(t, first)
	assert.False(t, again)

	now = now.Add(2 * time.Minute)
	afterWindow, _ := d.FirstSeen(context.Background(), "k", time.Minute)
	assert.True(t, afterWindow)

	for _, key := range []string{"a", "b", "c", "d", "e"} {
		_, _ = d.FirstSeen(context.Background(), key, time.Minute)
	}
	assert.LessOrEqual(t, len(d.expire), 3)
}

// ========== 响应结构构造测试 ==========

func TestUploadVideoResponse_Construction(t *testing.T) {
	resp := &UploadVideoResponse{
		VideoID:     123,
		VideoURL:    "http://test/v.mp4",
		CoverURL:    "http://test/c.jpg",
		Title:       "Test Video",
		Description: "desc",
		Tags:        "fun,tech",
	}
	assert.Equal(t, uint(123), resp.VideoID)
	assert.Equal(t, "Test Video", resp.Title)
	assert.Equal(t, "fun,tech", resp.Tags)
}

func TestGetVideoResponse_ZeroValue(t *testing.T) {
	var r GetVideoResponse
	assert.Equal(t, uint(0), r.ID)
	assert.Equal(t, int64(0), r.ViewCount)
	assert.Equal(t, int64(0), r.LikeCount)
}

func TestListVideoResponse_Empty(t *testing.T) {
	resp := &ListVideoResponse{
		Videos: []GetVideoResponse{},
		Total:  0,
	}
	assert.Equal(t, 0, len(resp.Videos))
	assert.Equal(t, int64(0), resp.Total)
}

// ========== NewVideoService 构造测试 ==========

func TestNewVideoService_AllFields(t *testing.T) {
	videoRepo := newMockVideoRepo()
	accountRepo := newMockAccountRepoForVideo()
	uploadService := NewUploadService(nil, "/tmp", "http://test.com")
	timeline := &mockTimeline{}
	service := NewVideoService(videoRepo, accountRepo, uploadService, "http://test.com", timeline)
	assert.NotNil(t, service)
}

func TestNewVideoService_NilSafe(t *testing.T) {
	// 全 nil 参数也能构造（但调用特定方法可能出错）
	service := NewVideoService(nil, nil, nil, "", nil)
	assert.NotNil(t, service)
}

// ========== 错误路径：accountRepo 返回非 gorm.ErrRecordNotFound ==========

type errAccountRepo struct {
	*mockAccountRepo
}

func (m *errAccountRepo) FindByID(ctx context.Context, id uint) (*account.Account, error) {
	return nil, errors.New("network error")
}

func TestUploadVideo_RepoError(t *testing.T) {
	videoRepo := newMockVideoRepo()
	accountRepo := &errAccountRepo{newMockAccountRepoForVideo()}
	service := NewVideoService(videoRepo, accountRepo, nil, "http://test.com", nil)

	_, err := service.UploadVideo(context.Background(), 1, "My Title", "", "", VisibilityPublic, nil, nil)
	assert.Error(t, err)
}

// ========== 视频可见性测试 ==========

func TestNormalizeVisibility(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"", VisibilityPublic, false},
		{"public", VisibilityPublic, false},
		{" PUBLIC ", VisibilityPublic, false},
		{"private", VisibilityPrivate, false},
		{"unlisted", VisibilityUnlisted, false},
		{"friends", "", true},
	}
	for _, c := range cases {
		got, err := NormalizeVisibility(c.in)
		if c.wantErr {
			assert.ErrorIs(t, err, apierror.ErrValidation)
			continue
		}
		assert.NoError(t, err)
		assert.Equal(t, c.want, got)
	}
}

func TestGetVideo_PrivateOnlyVisibleToAuthor(t *testing.T) {
	videoRepo := newMockVideoRepo()
	accountRepo := newMockAccountRepoForVideo()
	accountRepo.CreateAccount(context.Background(), &account.Account{ID: 1, Username: "owner"})
	videoRepo.CreateVideo(context.Background(), &Video{
		ID:         100,
		AccountID:  1,
		Title:      "secret",
		Visibility: VisibilityPrivate,
		CreatedAt:  time.Now(),
	})
	service := NewVideoService(videoRepo, accountRepo, nil, "http://test.com", nil)

	// 非作者访问私密视频：统一按不存在处理
	_, err := service.GetVideo(context.Background(), 100, 2)
	assert.ErrorIs(t, err, apierror.ErrVideoNotFound)

	// 作者本人可以访问
	resp, err := service.GetVideo(context.Background(), 100, 1)
	assert.NoError(t, err)
	assert.Equal(t, uint(100), resp.ID)
}

// mockVisibilityTimeline 同时实现 TimelineService 与 TimelineRemover
type mockVisibilityTimeline struct {
	added   []uint
	removed []uint
}

func (m *mockVisibilityTimeline) AddToTimeline(ctx context.Context, videoID uint) error {
	m.added = append(m.added, videoID)
	return nil
}

func (m *mockVisibilityTimeline) RemoveFromTimeline(ctx context.Context, videoID uint) error {
	m.removed = append(m.removed, videoID)
	return nil
}

type mockVisibilityIndexer struct {
	indexed []search.VideoDoc
	deleted []uint
}

func (m *mockVisibilityIndexer) IndexVideo(ctx context.Context, doc search.VideoDoc) error {
	m.indexed = append(m.indexed, doc)
	return nil
}

func (m *mockVisibilityIndexer) DeleteVideo(ctx context.Context, videoID uint) error {
	m.deleted = append(m.deleted, videoID)
	return nil
}

type mockVectorRemover struct {
	deleted []uint
}

func (m *mockVectorRemover) Delete(ctx context.Context, videoID uint) error {
	m.deleted = append(m.deleted, videoID)
	return nil
}

func newVisibilityService() (*VideoService, *mockVideoRepo, *mockVisibilityTimeline, *mockVisibilityIndexer, *mockVectorRemover) {
	videoRepo := newMockVideoRepo()
	accountRepo := newMockAccountRepoForVideo()
	videoRepo.CreateVideo(context.Background(), &Video{
		ID:         100,
		AccountID:  1,
		Title:      "video",
		Visibility: VisibilityPublic,
		CreatedAt:  time.Now(),
	})
	timeline := &mockVisibilityTimeline{}
	indexer := &mockVisibilityIndexer{}
	remover := &mockVectorRemover{}
	service := NewVideoService(videoRepo, accountRepo, nil, "http://test.com", timeline)
	service.SetSearchIndexer(indexer)
	service.SetVectorRemover(remover)
	return service, videoRepo, timeline, indexer, remover
}

func TestUpdateVisibility_NonAuthorNotFound(t *testing.T) {
	service, _, timeline, indexer, remover := newVisibilityService()

	err := service.UpdateVisibility(context.Background(), 100, 2, VisibilityPrivate)
	assert.ErrorIs(t, err, apierror.ErrVideoNotFound)
	assert.Empty(t, timeline.removed)
	assert.Empty(t, indexer.deleted)
	assert.Empty(t, remover.deleted)
}

func TestUpdateVisibility_InvalidValue(t *testing.T) {
	service, _, _, _, _ := newVisibilityService()

	err := service.UpdateVisibility(context.Background(), 100, 1, "friends")
	assert.ErrorIs(t, err, apierror.ErrValidation)
}

func TestUpdateVisibility_SyncsTimelineAndIndex(t *testing.T) {
	service, videoRepo, timeline, indexer, remover := newVisibilityService()

	// 公开 -> 私密：移出时间线，删除搜索文档，清除向量索引
	err := service.UpdateVisibility(context.Background(), 100, 1, VisibilityPrivate)
	assert.NoError(t, err)
	assert.Equal(t, []uint{100}, timeline.removed)
	assert.Equal(t, []uint{100}, indexer.deleted)
	assert.Equal(t, []uint{100}, remover.deleted)
	assert.Empty(t, indexer.indexed)

	stored, err := videoRepo.FindByID(context.Background(), 100)
	assert.NoError(t, err)
	assert.Equal(t, VisibilityPrivate, stored.Visibility)

	// 私密 -> 公开：回到时间线，重新写入搜索文档，向量不自动重建（Analyzer 会在后续分析时写入）
	err = service.UpdateVisibility(context.Background(), 100, 1, VisibilityPublic)
	assert.NoError(t, err)
	assert.Equal(t, []uint{100}, timeline.added)
	assert.Len(t, indexer.indexed, 1)
	assert.Equal(t, VisibilityPublic, indexer.indexed[0].Visibility)
	// 转公开不触发删除（remover.deleted 保持第一次的值）
	assert.Equal(t, []uint{100}, remover.deleted)
}

// 键集翻页和作者统计在视频模块的测试里由 sqlite 集成测试覆盖，这里给出空实现以满足接口。
func (m *mockVideoRepo) FindLatestBefore(ctx context.Context, limit int, beforeCreatedAt time.Time, beforeID uint) ([]*Video, error) {
	return nil, nil
}

func (m *mockVideoRepo) FindByAccountIDsBefore(ctx context.Context, accountIDs []uint, limit int, beforeCreatedAt time.Time, beforeID uint) ([]*Video, error) {
	return nil, nil
}
