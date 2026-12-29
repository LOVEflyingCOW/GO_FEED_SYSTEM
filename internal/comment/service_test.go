package comment

import (
	"context"
	"sync"
	"testing"
	"time"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/video"

	"github.com/stretchr/testify/assert"
	"gorm.io/gorm"
)

// mockCommentRepo 内存实现
type mockCommentRepo struct {
	mu       sync.RWMutex
	comments map[uint]*Comment
	nextID   uint
}

func newMockCommentRepo() *mockCommentRepo {
	return &mockCommentRepo{
		comments: make(map[uint]*Comment),
		nextID:   1,
	}
}

func (m *mockCommentRepo) CreateComment(ctx context.Context, comment *Comment) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if comment.ID == 0 {
		comment.ID = m.nextID
		m.nextID++
	}
	c := *comment
	m.comments[c.ID] = &c
	return nil
}

func (m *mockCommentRepo) FindByID(ctx context.Context, id uint) (*Comment, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if c, ok := m.comments[id]; ok {
		cp := *c
		return &cp, nil
	}
	return nil, gorm.ErrRecordNotFound
}

func (m *mockCommentRepo) FindByVideoID(ctx context.Context, videoID uint, page, limit int) ([]*Comment, int64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var list []*Comment
	for _, c := range m.comments {
		if c.VideoID == videoID {
			cp := *c
			list = append(list, &cp)
		}
	}
	total := int64(len(list))
	// 排序：按 created_at DESC
	for i := 0; i < len(list); i++ {
		for j := i + 1; j < len(list); j++ {
			if list[j].CreatedAt.After(list[i].CreatedAt) {
				list[i], list[j] = list[j], list[i]
			}
		}
	}
	offset := (page - 1) * limit
	if offset < 0 {
		offset = 0
	}
	end := offset + limit
	if offset > len(list) {
		return []*Comment{}, total, nil
	}
	if end > len(list) {
		end = len(list)
	}
	return list[offset:end], total, nil
}

// 与真实仓库一致：返回实际删除的条数
func (m *mockCommentRepo) DeleteComment(ctx context.Context, id uint) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.comments[id]; !ok {
		return 0, gorm.ErrRecordNotFound
	}
	delete(m.comments, id)
	return 1, nil
}

func (m *mockCommentRepo) CountByVideoID(ctx context.Context, videoID uint) (int64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var count int64
	for _, c := range m.comments {
		if c.VideoID == videoID {
			count++
		}
	}
	return count, nil
}

func (m *mockCommentRepo) FindByAccountID(ctx context.Context, accountID uint, page, limit int) ([]*Comment, int64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var list []*Comment
	for _, c := range m.comments {
		if c.AccountID == accountID {
			cp := *c
			list = append(list, &cp)
		}
	}
	return list, int64(len(list)), nil
}

func (m *mockCommentRepo) FindByIDs(ctx context.Context, ids []uint) ([]*Comment, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make([]*Comment, 0, len(ids))
	idSet := make(map[uint]bool, len(ids))
	for _, id := range ids {
		idSet[id] = true
	}
	for _, c := range m.comments {
		if idSet[c.ID] {
			cp := *c
			result = append(result, &cp)
		}
	}
	return result, nil
}

// mockVideoRepo 内存实现
type mockVideoRepo struct {
	mu     sync.RWMutex
	videos map[uint]*video.Video
	nextID uint
}

func newMockVideoRepo() *mockVideoRepo {
	return &mockVideoRepo{
		videos: make(map[uint]*video.Video),
		nextID: 100,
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
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, ok := m.videos[videoID]; ok {
		v.ViewCount++
	}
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
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, ok := m.videos[videoID]; ok {
		v.CommentCount++
	}
	return nil
}

func (m *mockVideoRepo) DecreaseCommentCount(ctx context.Context, videoID uint) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, ok := m.videos[videoID]; ok {
		if v.CommentCount > 0 {
			v.CommentCount--
		}
	}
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
	return nil, nil
}

// mockAccountRepo 内存实现
type mockAccountRepo struct {
	mu       sync.RWMutex
	accounts map[uint]*account.Account
	nextID   uint
}

func newMockAccountRepo() *mockAccountRepo {
	return &mockAccountRepo{
		accounts: make(map[uint]*account.Account),
		nextID:   200,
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
	return nil, gorm.ErrRecordNotFound
}

func (m *mockAccountRepo) FindByUsername(ctx context.Context, username string) (*account.Account, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, a := range m.accounts {
		if a.Username == username {
			cp := *a
			return &cp, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (m *mockAccountRepo) FindByUsernames(ctx context.Context, usernames []string) ([]*account.Account, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	nameSet := make(map[string]bool, len(usernames))
	for _, name := range usernames {
		nameSet[name] = true
	}
	var result []*account.Account
	for _, a := range m.accounts {
		if nameSet[a.Username] {
			cp := *a
			result = append(result, &cp)
		}
	}
	return result, nil
}

func (m *mockAccountRepo) FindByIDs(ctx context.Context, ids []uint) ([]*account.Account, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make([]*account.Account, 0, len(ids))
	idSet := make(map[uint]bool, len(ids))
	for _, id := range ids {
		idSet[id] = true
	}
	for _, a := range m.accounts {
		if idSet[a.ID] {
			cp := *a
			result = append(result, &cp)
		}
	}
	return result, nil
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

func (m *mockAccountRepo) SearchByIDs(ctx context.Context, ids []uint, keyword string, limit int) ([]*account.Account, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	idSet := make(map[uint]bool)
	for _, id := range ids {
		idSet[id] = true
	}
	var result []*account.Account
	for _, a := range m.accounts {
		if idSet[a.ID] && (keyword == "" || containsComment(a.Username, keyword)) {
			ac := *a
			result = append(result, &ac)
			if len(result) >= limit {
				break
			}
		}
	}
	return result, nil
}

func containsComment(s, sub string) bool {
	if len(sub) == 0 {
		return true
	}
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func newTestService() (*CommentService, *mockCommentRepo, *mockAccountRepo, *mockVideoRepo) {
	commentRepo := newMockCommentRepo()
	accountRepo := newMockAccountRepo()
	videoRepo := newMockVideoRepo()

	svc := NewCommentService(commentRepo, accountRepo, videoRepo)

	// 创建测试用户
	acc1 := &account.Account{Username: "user1", AvatarURL: "http://example.com/avatar1.png"}
	acc2 := &account.Account{Username: "user2", AvatarURL: "http://example.com/avatar2.png"}
	accountRepo.CreateAccount(context.Background(), acc1)
	accountRepo.CreateAccount(context.Background(), acc2)

	// 创建测试视频
	v1 := &video.Video{ID: 100, Title: "测试视频1"}
	videoRepo.CreateVideo(context.Background(), v1)

	return svc, commentRepo, accountRepo, videoRepo
}

func TestCreateComment_Success(t *testing.T) {
	svc, _, accountRepo, _ := newTestService()

	// 获取测试用户ID
	acc, err := accountRepo.FindByUsername(context.Background(), "user1")
	assert.NoError(t, err)

	resp, err := svc.CreateComment(context.Background(), acc.ID, 100, "test comment", 0)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.Equal(t, "test comment", resp.Content)
	assert.Equal(t, acc.ID, resp.AccountID)
	assert.Equal(t, "user1", resp.Username)
}

func TestCreateComment_EmptyContent(t *testing.T) {
	svc, _, accountRepo, _ := newTestService()
	acc, err := accountRepo.FindByUsername(context.Background(), "user1")
	assert.NoError(t, err)

	resp, err := svc.CreateComment(context.Background(), acc.ID, 100, "", 0)
	assert.Nil(t, resp)
	assert.Equal(t, apierror.ErrContentRequired, err)
}

func TestCreateComment_VideoNotFound(t *testing.T) {
	svc, _, accountRepo, _ := newTestService()
	acc, err := accountRepo.FindByUsername(context.Background(), "user1")
	assert.NoError(t, err)

	resp, err := svc.CreateComment(context.Background(), acc.ID, 9999, "test", 0)
	assert.Nil(t, resp)
	assert.Equal(t, apierror.ErrVideoNotFound, err)
}

func TestCreateComment_WithReplyTo(t *testing.T) {
	svc, commentRepo, accountRepo, _ := newTestService()

	acc1, err := accountRepo.FindByUsername(context.Background(), "user1")
	assert.NoError(t, err)
	acc2, err := accountRepo.FindByUsername(context.Background(), "user2")
	assert.NoError(t, err)

	// 创建评论1
	c1 := &Comment{AccountID: acc1.ID, VideoID: 100, Content: "first comment", CreatedAt: time.Now()}
	commentRepo.CreateComment(context.Background(), c1)

	// 回复评论1
	resp, err := svc.CreateComment(context.Background(), acc2.ID, 100, "reply to user1", c1.ID)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
}

func TestCreateComment_ReplyToNotFound(t *testing.T) {
	svc, _, accountRepo, _ := newTestService()
	acc, err := accountRepo.FindByUsername(context.Background(), "user1")
	assert.NoError(t, err)

	resp, err := svc.CreateComment(context.Background(), acc.ID, 100, "reply", 99999)
	assert.Nil(t, resp)
	assert.Equal(t, apierror.ErrReplyToNotFound, err)
}

func TestCreateComment_WithMentions(t *testing.T) {
	svc, _, accountRepo, _ := newTestService()
	acc, err := accountRepo.FindByUsername(context.Background(), "user1")
	assert.NoError(t, err)

	resp, err := svc.CreateComment(context.Background(), acc.ID, 100, "@user2 nice video!", 0)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
}

func TestDeleteComment_Success(t *testing.T) {
	svc, commentRepo, accountRepo, _ := newTestService()
	acc, err := accountRepo.FindByUsername(context.Background(), "user1")
	assert.NoError(t, err)

	c := &Comment{AccountID: acc.ID, VideoID: 100, Content: "test"}
	err = commentRepo.CreateComment(context.Background(), c)
	assert.NoError(t, err)

	err = svc.DeleteComment(context.Background(), c.ID, acc.ID)
	assert.NoError(t, err)

	_, err = commentRepo.FindByID(context.Background(), c.ID)
	assert.Equal(t, gorm.ErrRecordNotFound, err)
}

func TestDeleteComment_NotFound(t *testing.T) {
	svc, _, accountRepo, _ := newTestService()
	acc, err := accountRepo.FindByUsername(context.Background(), "user1")
	assert.NoError(t, err)

	err = svc.DeleteComment(context.Background(), 99999, acc.ID)
	assert.Equal(t, apierror.ErrCommentNotFound, err)
}

func TestDeleteComment_WrongUser(t *testing.T) {
	svc, commentRepo, accountRepo, _ := newTestService()
	acc1, err := accountRepo.FindByUsername(context.Background(), "user1")
	assert.NoError(t, err)
	acc2, err := accountRepo.FindByUsername(context.Background(), "user2")
	assert.NoError(t, err)

	c := &Comment{AccountID: acc1.ID, VideoID: 100, Content: "test"}
	err = commentRepo.CreateComment(context.Background(), c)
	assert.NoError(t, err)

	err = svc.DeleteComment(context.Background(), c.ID, acc2.ID)
	// 已登录但不是作者，是权限问题（403），不是未认证（401）
	assert.Equal(t, apierror.ErrAccessDenied, err)
}

func TestListComments_Success(t *testing.T) {
	svc, commentRepo, accountRepo, _ := newTestService()
	acc1, err := accountRepo.FindByUsername(context.Background(), "user1")
	assert.NoError(t, err)
	acc2, err := accountRepo.FindByUsername(context.Background(), "user2")
	assert.NoError(t, err)

	// 添加多条评论
	commentRepo.CreateComment(context.Background(), &Comment{AccountID: acc1.ID, VideoID: 100, Content: "comment1", CreatedAt: time.Now().Add(-2 * time.Minute)})
	commentRepo.CreateComment(context.Background(), &Comment{AccountID: acc2.ID, VideoID: 100, Content: "comment2", CreatedAt: time.Now().Add(-1 * time.Minute)})

	resp, err := svc.ListComments(context.Background(), 100, 1, 10)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.Equal(t, int64(2), resp.Total)
	assert.Len(t, resp.Comments, 2)
}

func TestListComments_Empty(t *testing.T) {
	svc, _, _, _ := newTestService()

	resp, err := svc.ListComments(context.Background(), 9999, 1, 10)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.Equal(t, int64(0), resp.Total)
	assert.Len(t, resp.Comments, 0)
}

func TestListComments_Pagination(t *testing.T) {
	svc, commentRepo, accountRepo, _ := newTestService()
	acc1, err := accountRepo.FindByUsername(context.Background(), "user1")
	assert.NoError(t, err)

	for i := 0; i < 5; i++ {
		commentRepo.CreateComment(context.Background(), &Comment{AccountID: acc1.ID, VideoID: 100, Content: "comment", CreatedAt: time.Now().Add(time.Duration(i) * time.Minute)})
	}

	resp, err := svc.ListComments(context.Background(), 100, 1, 2)
	assert.NoError(t, err)
	assert.Equal(t, int64(5), resp.Total)
	assert.Len(t, resp.Comments, 2)
}

func TestExtractMentions(t *testing.T) {
	result := extractMentions("@张三 @李四 这个视频好看")
	assert.Contains(t, result, "张三")
	assert.Contains(t, result, "李四")

	result = extractMentions("plain text")
	assert.Equal(t, "", result)
}

// 键集翻页方法在评论模块的测试里用不到，给出空实现以满足接口。
func (m *mockVideoRepo) FindLatestBefore(ctx context.Context, limit int, beforeCreatedAt time.Time, beforeID uint) ([]*video.Video, error) {
	return nil, nil
}

func (m *mockVideoRepo) FindByAccountIDsBefore(ctx context.Context, accountIDs []uint, limit int, beforeCreatedAt time.Time, beforeID uint) ([]*video.Video, error) {
	return nil, nil
}
