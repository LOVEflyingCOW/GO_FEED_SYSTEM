package like

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"testing"
	"time"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/video"

	"github.com/stretchr/testify/assert"
	"gorm.io/gorm"
)

// mockLikeRepo 内存实现
type mockLikeRepo struct {
	mu    sync.RWMutex
	likes map[string]*Like
}

func newMockLikeRepo() *mockLikeRepo {
	return &mockLikeRepo{likes: make(map[string]*Like)}
}

func (m *mockLikeRepo) key(accountID, videoID uint) string {
	return fmt.Sprintf("%d-%d", accountID, videoID)
}

func strconvKey(a, v uint) string {
	return strconv.FormatUint(uint64(a), 10) + "-" + strconv.FormatUint(uint64(v), 10)
}

func (m *mockLikeRepo) CreateLike(ctx context.Context, like *Like) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// 与真实仓库一致：唯一索引冲突时不插入，返回 false
	if _, exists := m.likes[m.key(like.AccountID, like.VideoID)]; exists {
		return false, nil
	}
	m.likes[m.key(like.AccountID, like.VideoID)] = like
	return true, nil
}

func (m *mockLikeRepo) DeleteLike(ctx context.Context, accountID, videoID uint) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.likes[m.key(accountID, videoID)]; !ok {
		return gorm.ErrRecordNotFound
	}
	delete(m.likes, m.key(accountID, videoID))
	return nil
}

func (m *mockLikeRepo) FindLike(ctx context.Context, accountID, videoID uint) (*Like, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if l, ok := m.likes[m.key(accountID, videoID)]; ok {
		lp := *l
		return &lp, nil
	}
	return nil, gorm.ErrRecordNotFound
}

func (m *mockLikeRepo) ExistsLike(ctx context.Context, accountID, videoID uint) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.likes[m.key(accountID, videoID)]
	return ok, nil
}

func (m *mockLikeRepo) FindLikedVideoIDs(ctx context.Context, accountID uint, videoIDs []uint) (map[uint]bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	liked := make(map[uint]bool)
	for _, v := range videoIDs {
		if _, ok := m.likes[m.key(accountID, v)]; ok {
			liked[v] = true
		}
	}
	return liked, nil
}

func (m *mockLikeRepo) CountByVideoID(ctx context.Context, videoID uint) (int64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var count int64
	for _, l := range m.likes {
		if l.VideoID == videoID {
			count++
		}
	}
	return count, nil
}

func (m *mockLikeRepo) FindByAccountID(ctx context.Context, accountID uint, cursor, limit int) ([]*Like, int64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var list []*Like
	for _, l := range m.likes {
		if l.AccountID == accountID {
			lp := *l
			list = append(list, &lp)
		}
	}
	return list, int64(len(list)), nil
}

// mockVideoRepo 内存实现
type mockVideoRepo struct {
	mu     sync.RWMutex
	videos map[uint]*video.Video
	nextID uint
}

func newMockVideoRepoForLike() *mockVideoRepo {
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
	return nil, gorm.ErrRecordNotFound
}

func (m *mockVideoRepo) FindByAccountID(ctx context.Context, accountID uint, page, limit int) ([]*video.Video, int64, error) {
	return nil, 0, nil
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
	return nil
}

func (m *mockVideoRepo) IncreaseViewCount(ctx context.Context, videoID uint) error {
	return nil
}

func (m *mockVideoRepo) IncreaseLikeCount(ctx context.Context, videoID uint) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, ok := m.videos[videoID]; ok {
		v.LikeCount++
	}
	return nil
}

func (m *mockVideoRepo) DecreaseLikeCount(ctx context.Context, videoID uint) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, ok := m.videos[videoID]; ok {
		if v.LikeCount > 0 {
			v.LikeCount--
		}
	}
	return nil
}

func (m *mockVideoRepo) IncreaseCommentCount(ctx context.Context, videoID uint) error {
	return nil
}

func (m *mockVideoRepo) DecreaseCommentCount(ctx context.Context, videoID uint) error {
	return nil
}

func (m *mockVideoRepo) FindLatest(ctx context.Context, limit, offset int) ([]*video.Video, error) {
	return nil, nil
}

func (m *mockVideoRepo) FindByAccountIDs(ctx context.Context, accountIDs []uint, limit, offset int) ([]*video.Video, error) {
	return nil, nil
}

func (m *mockVideoRepo) FindByTag(ctx context.Context, tag string, limit, offset int) ([]*video.Video, error) {
	return nil, nil
}

func (m *mockVideoRepo) Search(ctx context.Context, keyword string, limit, offset int) ([]*video.Video, error) {
	return nil, nil
}

func (m *mockVideoRepo) FindByIDs(ctx context.Context, ids []uint) ([]*video.Video, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make([]*video.Video, 0, len(ids))
	idSet := make(map[uint]bool, len(ids))
	for _, id := range ids {
		idSet[id] = true
	}
	for _, v := range m.videos {
		if idSet[v.ID] {
			cp := *v
			result = append(result, &cp)
		}
	}
	return result, nil
}

func newTestLikeService() (*LikeService, *mockLikeRepo, *mockVideoRepo) {
	likeRepo := newMockLikeRepo()
	videoRepo := newMockVideoRepoForLike()

	v1 := &video.Video{Title: "Test Video 1"}
	videoRepo.CreateVideo(context.Background(), v1)

	svc := NewLikeService(likeRepo, videoRepo, nil)
	return svc, likeRepo, videoRepo
}

func TestLikeVideo_Success(t *testing.T) {
	svc, _, videoRepo := newTestLikeService()
	videos, _ := videoRepo.FindByIDs(context.Background(), nil)
	// 获取第一个视频
	var firstVideoID uint
	v, _ := videoRepo.FindByID(context.Background(), 1)
	if v != nil {
		firstVideoID = v.ID
	}

	resp, err := svc.LikeVideo(context.Background(), 1, firstVideoID)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.True(t, resp.IsLiked)
	_ = videos
}

func TestLikeVideo_VideoNotFound(t *testing.T) {
	svc, _, _ := newTestLikeService()
	resp, err := svc.LikeVideo(context.Background(), 1, 99999)
	assert.Nil(t, resp)
	assert.Equal(t, apierror.ErrVideoNotFound, err)
}

func TestLikeVideo_AlreadyLiked(t *testing.T) {
	svc, _, _ := newTestLikeService()
	_, err := svc.LikeVideo(context.Background(), 1, 1)
	assert.NoError(t, err)

	// 再次点赞
	resp, err := svc.LikeVideo(context.Background(), 1, 1)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.True(t, resp.IsLiked)
}

func TestUnlikeVideo_Success(t *testing.T) {
	svc, _, _ := newTestLikeService()
	_, err := svc.LikeVideo(context.Background(), 1, 1)
	assert.NoError(t, err)

	resp, err := svc.UnlikeVideo(context.Background(), 1, 1)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.False(t, resp.IsLiked)
}

func TestUnlikeVideo_NotFound(t *testing.T) {
	svc, _, _ := newTestLikeService()
	resp, err := svc.UnlikeVideo(context.Background(), 1, 1)
	assert.Nil(t, resp)
	assert.Equal(t, apierror.ErrLikeNotFound, err)
}

func TestGetLikeStatus_NotLiked(t *testing.T) {
	svc, _, _ := newTestLikeService()
	resp, err := svc.GetLikeStatus(context.Background(), 1, 1)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.False(t, resp.IsLiked)
}

func TestGetLikeStatus_Liked(t *testing.T) {
	svc, _, _ := newTestLikeService()
	_, err := svc.LikeVideo(context.Background(), 1, 1)
	assert.NoError(t, err)

	resp, err := svc.GetLikeStatus(context.Background(), 1, 1)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.True(t, resp.IsLiked)
}

func TestListLikes_Empty(t *testing.T) {
	svc, _, _ := newTestLikeService()
	resp, err := svc.ListLikes(context.Background(), 1, 0, 10)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.Equal(t, int64(0), resp.Total)
}

func TestListLikes_WithLikes(t *testing.T) {
	svc, _, videoRepo := newTestLikeService()
	v, _ := videoRepo.FindByID(context.Background(), 1)

	_, err := svc.LikeVideo(context.Background(), 1, v.ID)
	assert.NoError(t, err)

	resp, err := svc.ListLikes(context.Background(), 1, 0, 10)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.GreaterOrEqual(t, int64(len(resp.Videos)), int64(1))
}

func TestListLikes_Pagination(t *testing.T) {
	svc, _, videoRepo := newTestLikeService()

	// 创建更多视频
	for i := 0; i < 5; i++ {
		videoRepo.CreateVideo(context.Background(), &video.Video{Title: "video"})
	}

	v, _ := videoRepo.FindByID(context.Background(), 1)
	_, err := svc.LikeVideo(context.Background(), 1, v.ID)
	assert.NoError(t, err)

	resp, err := svc.ListLikes(context.Background(), 1, 0, 2)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
}

// 键集翻页方法在点赞模块的测试里用不到，给出空实现以满足接口。
func (m *mockVideoRepo) FindLatestBefore(ctx context.Context, limit int, beforeCreatedAt time.Time, beforeID uint) ([]*video.Video, error) {
	return nil, nil
}

func (m *mockVideoRepo) FindByAccountIDsBefore(ctx context.Context, accountIDs []uint, limit int, beforeCreatedAt time.Time, beforeID uint) ([]*video.Video, error) {
	return nil, nil
}
