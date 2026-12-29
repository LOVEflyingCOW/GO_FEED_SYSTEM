package social

import (
	"context"
	"sync"
	"testing"

	"feedsystem_video_go/internal/account"

	"github.com/stretchr/testify/assert"
	"gorm.io/gorm"
)

// mockSocialRepo 内存实现
type mockSocialRepo struct {
	mu      sync.RWMutex
	follows map[string]*Follow
	nextID  uint
}

func newMockSocialRepo() *mockSocialRepo {
	return &mockSocialRepo{
		follows: make(map[string]*Follow),
	}
}

func (m *mockSocialRepo) key(a, t uint) string {
	return string(rune(a)) + "-" + string(rune(t))
}

func (m *mockSocialRepo) Follow(ctx context.Context, accountID, targetID uint) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextID++
	f := &Follow{ID: m.nextID, AccountID: accountID, TargetID: targetID}
	m.follows[m.key(accountID, targetID)] = f
	return nil
}

func (m *mockSocialRepo) Unfollow(ctx context.Context, accountID, targetID uint) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := m.key(accountID, targetID)
	if _, ok := m.follows[k]; !ok {
		return gorm.ErrRecordNotFound
	}
	delete(m.follows, k)
	return nil
}

func (m *mockSocialRepo) IsFollowing(ctx context.Context, accountID, targetID uint) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.follows[m.key(accountID, targetID)]
	return ok, nil
}

func (m *mockSocialRepo) GetFollowers(ctx context.Context, targetID uint, page, limit int) ([]*Follow, int64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var list []*Follow
	var total int64
	for _, f := range m.follows {
		if f.TargetID == targetID {
			fc := *f
			list = append(list, &fc)
			total++
		}
	}
	return list, total, nil
}

func (m *mockSocialRepo) GetFollowing(ctx context.Context, accountID uint, page, limit int) ([]*Follow, int64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var list []*Follow
	var total int64
	for _, f := range m.follows {
		if f.AccountID == accountID {
			fc := *f
			list = append(list, &fc)
			total++
		}
	}
	return list, total, nil
}

func (m *mockSocialRepo) CountFollowers(ctx context.Context, targetID uint) (int64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var count int64
	for _, f := range m.follows {
		if f.TargetID == targetID {
			count++
		}
	}
	return count, nil
}

func (m *mockSocialRepo) CountFollowing(ctx context.Context, accountID uint) (int64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var count int64
	for _, f := range m.follows {
		if f.AccountID == accountID {
			count++
		}
	}
	return count, nil
}

func (m *mockSocialRepo) GetFollowingIDs(ctx context.Context, accountID uint) ([]uint, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var ids []uint
	for _, f := range m.follows {
		if f.AccountID == accountID {
			ids = append(ids, f.TargetID)
		}
	}
	return ids, nil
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
		nextID:   1,
	}
}

func (m *mockAccountRepo) CreateAccount(ctx context.Context, acc *account.Account) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if acc.ID == 0 {
		m.nextID++
		acc.ID = m.nextID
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
	return nil, nil
}

func (m *mockAccountRepo) FindByIDs(ctx context.Context, ids []uint) ([]*account.Account, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	idSet := make(map[uint]bool)
	for _, id := range ids {
		idSet[id] = true
	}
	var result []*account.Account
	for _, a := range m.accounts {
		if idSet[a.ID] {
			cp := *a
			result = append(result, &cp)
		}
	}
	return result, nil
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
		if idSet[a.ID] {
			cp := *a
			result = append(result, &cp)
			if len(result) >= limit && limit > 0 {
				break
			}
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

func newTestSocialService() (*SocialService, *mockSocialRepo, *mockAccountRepo) {
	socialRepo := newMockSocialRepo()
	accountRepo := newMockAccountRepo()

	// 创建测试用户
	accountRepo.CreateAccount(context.Background(), &account.Account{Username: "user1", AvatarURL: "http://ex.com/a.png"})
	accountRepo.CreateAccount(context.Background(), &account.Account{Username: "user2", AvatarURL: "http://ex.com/b.png"})
	accountRepo.CreateAccount(context.Background(), &account.Account{Username: "user3", AvatarURL: "http://ex.com/c.png"})

	svc := NewSocialService(socialRepo, accountRepo, nil)
	return svc, socialRepo, accountRepo
}

func TestFollow_Success(t *testing.T) {
	svc, _, accountRepo := newTestSocialService()
	u1, _ := accountRepo.FindByUsername(context.Background(), "user1")
	u2, _ := accountRepo.FindByUsername(context.Background(), "user2")

	resp, err := svc.Follow(context.Background(), u1.ID, u2.ID)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
}

func TestFollow_Self(t *testing.T) {
	svc, _, accountRepo := newTestSocialService()
	u1, _ := accountRepo.FindByUsername(context.Background(), "user1")

	resp, err := svc.Follow(context.Background(), u1.ID, u1.ID)
	assert.Error(t, err)
	assert.Nil(t, resp)
}

func TestUnfollow_Success(t *testing.T) {
	svc, _, accountRepo := newTestSocialService()
	u1, _ := accountRepo.FindByUsername(context.Background(), "user1")
	u2, _ := accountRepo.FindByUsername(context.Background(), "user2")

	_, err := svc.Follow(context.Background(), u1.ID, u2.ID)
	assert.NoError(t, err)

	resp, err := svc.Unfollow(context.Background(), u1.ID, u2.ID)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
}

func TestUnfollow_NotFound(t *testing.T) {
	svc, _, accountRepo := newTestSocialService()
	u1, _ := accountRepo.FindByUsername(context.Background(), "user1")
	u2, _ := accountRepo.FindByUsername(context.Background(), "user2")

	resp, err := svc.Unfollow(context.Background(), u1.ID, u2.ID)
	assert.Error(t, err)
	assert.Nil(t, resp)
}

func TestGetFollowers(t *testing.T) {
	svc, _, accountRepo := newTestSocialService()
	u1, _ := accountRepo.FindByUsername(context.Background(), "user1")
	u2, _ := accountRepo.FindByUsername(context.Background(), "user2")

	_, _ = svc.Follow(context.Background(), u2.ID, u1.ID)

	resp, total, err := svc.GetFollowers(context.Background(), u1.ID, 1, 10)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.GreaterOrEqual(t, total, int64(0))
}

func TestGetFollowing(t *testing.T) {
	svc, _, accountRepo := newTestSocialService()
	u1, _ := accountRepo.FindByUsername(context.Background(), "user1")
	u2, _ := accountRepo.FindByUsername(context.Background(), "user2")

	_, _ = svc.Follow(context.Background(), u1.ID, u2.ID)

	resp, total, err := svc.GetFollowing(context.Background(), u1.ID, 1, 10)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.GreaterOrEqual(t, total, int64(0))
}

func TestGetProfile(t *testing.T) {
	svc, _, accountRepo := newTestSocialService()
	u1, _ := accountRepo.FindByUsername(context.Background(), "user1")
	u2, _ := accountRepo.FindByUsername(context.Background(), "user2")

	_, _ = svc.Follow(context.Background(), u1.ID, u2.ID)

	resp, err := svc.GetProfile(context.Background(), u2.ID, u1.ID)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
}

func TestSearchFriends(t *testing.T) {
	svc, _, accountRepo := newTestSocialService()
	u1, _ := accountRepo.FindByUsername(context.Background(), "user1")
	u2, _ := accountRepo.FindByUsername(context.Background(), "user2")

	_, _ = svc.Follow(context.Background(), u1.ID, u2.ID)

	resp, err := svc.SearchFriends(context.Background(), u1.ID, "user", 10)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
}

func TestSearchFriends_EmptyFollowing(t *testing.T) {
	svc, _, accountRepo := newTestSocialService()
	u1, _ := accountRepo.FindByUsername(context.Background(), "user1")

	resp, err := svc.SearchFriends(context.Background(), u1.ID, "user", 10)
	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.Len(t, resp, 0)
}

// 批量关注状态在 social 包的测试里用不到，给出空实现以满足接口。
func (m *mockSocialRepo) FilterFollowing(ctx context.Context, accountID uint, targetIDs []uint) (map[uint]bool, error) {
	return map[uint]bool{}, nil
}

// mockProfileStats 记录作品数统计用的视角参数。
type mockProfileStats struct {
	videoCount int64
	likeCount  int64
	publicOnly []bool
}

func (m *mockProfileStats) CountByAuthor(ctx context.Context, authorID uint, publicOnly bool) (int64, error) {
	m.publicOnly = append(m.publicOnly, publicOnly)
	return m.videoCount, nil
}

func (m *mockProfileStats) CountLikesReceived(ctx context.Context, authorID uint) (int64, error) {
	return m.likeCount, nil
}

// 个人主页的作品数与获赞数来自统计来源：访客只数公开视频，本人连非公开的也算上。
func TestGetProfile_Stats(t *testing.T) {
	svc, _, accountRepo := newTestSocialService()
	u1, _ := accountRepo.FindByUsername(context.Background(), "user1")
	u2, _ := accountRepo.FindByUsername(context.Background(), "user2")
	stats := &mockProfileStats{videoCount: 7, likeCount: 42}
	svc.SetProfileStats(stats)

	visitor, err := svc.GetProfile(context.Background(), u2.ID, u1.ID)
	assert.NoError(t, err)
	assert.Equal(t, int64(7), visitor.VideoCount)
	assert.Equal(t, int64(42), visitor.LikeCount)

	self, err := svc.GetProfile(context.Background(), u2.ID, u2.ID)
	assert.NoError(t, err)
	assert.Equal(t, int64(7), self.VideoCount)
	assert.Equal(t, []bool{true, false}, stats.publicOnly)

	// 没有注入统计来源时两项为 0，接口照常可用
	svc.SetProfileStats(nil)
	bare, err := svc.GetProfile(context.Background(), u2.ID, 0)
	assert.NoError(t, err)
	assert.Equal(t, int64(0), bare.VideoCount)
	assert.Equal(t, int64(0), bare.LikeCount)
}
