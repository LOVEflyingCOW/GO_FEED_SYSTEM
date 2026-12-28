package account

import (
	"context"
	"sync"
	"testing"

	"feedsystem_video_go/internal/apierror"

	"github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
)

// mockAccountRepo 提供内存实现的 AccountRepository
type mockAccountRepo struct {
	mu       sync.RWMutex
	accounts map[uint]*Account
	nextID   uint
}

func newMockAccountRepo() *mockAccountRepo {
	return &mockAccountRepo{
		accounts: make(map[uint]*Account),
		nextID:   1,
	}
}

func (m *mockAccountRepo) CreateAccount(ctx context.Context, account *Account) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	// 检查重复用户名
	for _, acc := range m.accounts {
		if acc.Username == account.Username {
			// 模拟 MySQL 1062 错误
			return &mysql.MySQLError{Number: 1062, Message: "Duplicate entry"}
		}
	}
	if account.ID == 0 {
		account.ID = m.nextID
		m.nextID++
	}
	// 复制一份以避免外部修改影响
	acc := *account
	m.accounts[acc.ID] = &acc
	return nil
}

func (m *mockAccountRepo) RenameWithToken(ctx context.Context, id uint, newUsername string, token string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, acc := range m.accounts {
		if acc.Username == newUsername {
			return &mysql.MySQLError{Number: 1062, Message: "Duplicate entry"}
		}
	}
	acc, ok := m.accounts[id]
	if !ok {
		return gorm.ErrRecordNotFound
	}
	acc.Username = newUsername
	acc.Token = token
	return nil
}

func (m *mockAccountRepo) ChangePassword(ctx context.Context, id uint, newPassword string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	acc, ok := m.accounts[id]
	if !ok {
		return gorm.ErrRecordNotFound
	}
	acc.Password = newPassword
	return nil
}

func (m *mockAccountRepo) FindByID(ctx context.Context, id uint) (*Account, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	acc, ok := m.accounts[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	copyAcc := *acc
	return &copyAcc, nil
}

func (m *mockAccountRepo) FindByUsername(ctx context.Context, username string) (*Account, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, acc := range m.accounts {
		if acc.Username == username {
			copyAcc := *acc
			return &copyAcc, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (m *mockAccountRepo) FindByUsernames(ctx context.Context, usernames []string) ([]*Account, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	nameSet := make(map[string]bool, len(usernames))
	for _, name := range usernames {
		nameSet[name] = true
	}
	var result []*Account
	for _, acc := range m.accounts {
		if nameSet[acc.Username] {
			copyAcc := *acc
			result = append(result, &copyAcc)
		}
	}
	return result, nil
}

func (m *mockAccountRepo) Login(ctx context.Context, id uint, token, refreshToken string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	acc, ok := m.accounts[id]
	if !ok {
		return gorm.ErrRecordNotFound
	}
	acc.Token = token
	acc.RefreshToken = refreshToken
	return nil
}

func (m *mockAccountRepo) Logout(ctx context.Context, id uint) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	acc, ok := m.accounts[id]
	if !ok {
		return gorm.ErrRecordNotFound
	}
	acc.Token = ""
	acc.RefreshToken = ""
	return nil
}

func (m *mockAccountRepo) UpdateAvatar(ctx context.Context, accountID uint, avatarURL string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	acc, ok := m.accounts[accountID]
	if !ok {
		return gorm.ErrRecordNotFound
	}
	acc.AvatarURL = avatarURL
	return nil
}

func (m *mockAccountRepo) UpdateFields(ctx context.Context, id uint, updates map[string]interface{}) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	acc, ok := m.accounts[id]
	if !ok {
		return gorm.ErrRecordNotFound
	}
	if username, ok := updates["username"].(string); ok {
		acc.Username = username
	}
	if bio, ok := updates["bio"].(string); ok {
		acc.Bio = bio
	}
	if avatarURL, ok := updates["avatar_url"].(string); ok {
		acc.AvatarURL = avatarURL
	}
	return nil
}

func (m *mockAccountRepo) SearchByUsername(ctx context.Context, keyword string, limit int) ([]*Account, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var results []*Account
	for _, acc := range m.accounts {
		if keyword == "" || contains(acc.Username, keyword) {
			copyAcc := *acc
			results = append(results, &copyAcc)
			if len(results) >= limit {
				break
			}
		}
	}
	return results, nil
}

func contains(s, sub string) bool {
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

func (m *mockAccountRepo) FindByIDs(ctx context.Context, ids []uint) ([]*Account, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	idSet := make(map[uint]bool)
	for _, id := range ids {
		idSet[id] = true
	}
	var result []*Account
	for _, acc := range m.accounts {
		if idSet[acc.ID] {
			copyAcc := *acc
			result = append(result, &copyAcc)
		}
	}
	return result, nil
}

func (m *mockAccountRepo) SearchByIDs(ctx context.Context, ids []uint, keyword string, limit int) ([]*Account, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	idSet := make(map[uint]bool)
	for _, id := range ids {
		idSet[id] = true
	}
	var result []*Account
	for _, acc := range m.accounts {
		if idSet[acc.ID] && (keyword == "" || contains(acc.Username, keyword)) {
			copyAcc := *acc
			result = append(result, &copyAcc)
			if len(result) >= limit {
				break
			}
		}
	}
	return result, nil
}

func TestCreateAccount_Success(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	err := as.CreateAccount(context.Background(), &Account{
		Username: "alice",
		Password: "password123",
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	// 验证密码已被哈希
	acc, err := repo.FindByID(context.Background(), 1)
	if err != nil {
		t.Fatalf("expected to find account, got %v", err)
	}
	if acc.Username != "alice" {
		t.Fatalf("expected username alice, got %s", acc.Username)
	}
	if acc.Password == "password123" {
		t.Fatal("expected password to be hashed")
	}
}

func TestCreateAccount_ShortPassword(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	err := as.CreateAccount(context.Background(), &Account{
		Username: "bob",
		Password: "short",
	})
	if err == nil {
		t.Fatal("expected error for short password")
	}
}

func TestCreateAccount_EmptyPassword(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	err := as.CreateAccount(context.Background(), &Account{
		Username: "bob",
		Password: "",
	})
	if err == nil {
		t.Fatal("expected error for empty password")
	}
}

func TestCreateAccount_DuplicateUsername(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	_ = as.CreateAccount(context.Background(), &Account{
		Username: "alice",
		Password: "password123",
	})

	err := as.CreateAccount(context.Background(), &Account{
		Username: "alice",
		Password: "another456",
	})
	if err != apierror.ErrUsernameTaken {
		t.Fatalf("expected ErrUsernameTaken, got %v", err)
	}
}

func TestLogin_Success(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	_ = as.CreateAccount(context.Background(), &Account{
		Username: "alice",
		Password: "password123",
	})

	token, refreshToken, _, err := as.Login(context.Background(), "alice", "password123")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if token == "" {
		t.Fatal("expected non-empty token")
	}
	if refreshToken == "" {
		t.Fatal("expected non-empty refresh token")
	}
}

func TestLogin_UserNotFound(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	_, _, _, err := as.Login(context.Background(), "nonexistent", "password123")
	if err != apierror.ErrInvalidCredentials {
		t.Fatalf("expected ErrInvalidCredentials for non-existent user, got %v", err)
	}
}

func TestLogin_WrongPassword(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	_ = as.CreateAccount(context.Background(), &Account{
		Username: "alice",
		Password: "password123",
	})

	_, _, _, err := as.Login(context.Background(), "alice", "wrongpassword")
	if err != apierror.ErrInvalidCredentials {
		t.Fatalf("expected ErrInvalidCredentials, got %v", err)
	}
}

func TestChangePassword_Success(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	acc := &Account{
		Username: "alice",
		Password: "password123",
	}
	_ = as.CreateAccount(context.Background(), acc)

	err := as.ChangePassword(context.Background(), acc.ID, "password123", "newpassword")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	// 验证新密码可以登录
	_, _, _, err = as.Login(context.Background(), "alice", "newpassword")
	if err != nil {
		t.Fatalf("expected login with new password to succeed, got %v", err)
	}

	// 验证旧密码不再有效
	_, _, _, err = as.Login(context.Background(), "alice", "password123")
	if err == nil {
		t.Fatal("expected old password to fail")
	}
}

func TestChangePassword_ShortNewPassword(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	acc := &Account{
		Username: "alice",
		Password: "password123",
	}
	_ = as.CreateAccount(context.Background(), acc)

	err := as.ChangePassword(context.Background(), acc.ID, "password123", "short")
	if err == nil {
		t.Fatal("expected error for short new password")
	}
}

func TestChangePassword_WrongOldPassword(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	acc := &Account{
		Username: "alice",
		Password: "password123",
	}
	_ = as.CreateAccount(context.Background(), acc)

	err := as.ChangePassword(context.Background(), acc.ID, "wrongpassword", "newpassword")
	if err != apierror.ErrInvalidPassword {
		t.Fatalf("expected ErrInvalidPassword, got %v", err)
	}
}

func TestChangePassword_UserNotFound(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	err := as.ChangePassword(context.Background(), 999, "password123", "newpassword")
	if err != apierror.ErrInvalidPassword {
		t.Fatalf("expected ErrInvalidPassword, got %v", err)
	}
}

func TestRename_Success(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	_ = as.CreateAccount(context.Background(), &Account{
		Username: "alice",
		Password: "password123",
	})

	token, err := as.Rename(context.Background(), 1, "alice_new")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if token == "" {
		t.Fatal("expected non-empty token")
	}

	// 验证新用户名
	acc, _ := as.FindByID(context.Background(), 1)
	if acc.Username != "alice_new" {
		t.Fatalf("expected alice_new, got %s", acc.Username)
	}
}

func TestRename_EmptyUsername(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	_ = as.CreateAccount(context.Background(), &Account{
		Username: "alice",
		Password: "password123",
	})

	_, err := as.Rename(context.Background(), 1, "")
	if err == nil {
		t.Fatal("expected error for empty username")
	}
}

func TestRename_DuplicateUsername(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	_ = as.CreateAccount(context.Background(), &Account{
		Username: "alice",
		Password: "password123",
	})
	_ = as.CreateAccount(context.Background(), &Account{
		Username: "bob",
		Password: "password123",
	})

	_, err := as.Rename(context.Background(), 1, "bob")
	if err != apierror.ErrUsernameTaken {
		t.Fatalf("expected ErrUsernameTaken, got %v", err)
	}
}

func TestRename_AccountNotFound(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	_, err := as.Rename(context.Background(), 99999, "newusername")
	if err == nil {
		t.Fatal("expected error for non-existent account")
	}
}

func TestFindByID_Success(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	_ = as.CreateAccount(context.Background(), &Account{
		Username: "alice",
		Password: "password123",
	})

	acc, err := as.FindByID(context.Background(), 1)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if acc.Username != "alice" {
		t.Fatalf("expected alice, got %s", acc.Username)
	}
}

func TestFindByID_NotFound(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	_, err := as.FindByID(context.Background(), 99999)
	if err == nil {
		t.Fatal("expected error for non-existent account")
	}
}

func TestFindByUsername_Success(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	_ = as.CreateAccount(context.Background(), &Account{
		Username: "alice",
		Password: "password123",
	})

	acc, err := as.FindByUsername(context.Background(), "alice")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if acc.ID != 1 {
		t.Fatalf("expected id 1, got %d", acc.ID)
	}
}

func TestFindByUsername_NotFound(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	_, err := as.FindByUsername(context.Background(), "nonexistent")
	if err == nil {
		t.Fatal("expected error for non-existent username")
	}
}

func TestLogout_Success(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	_ = as.CreateAccount(context.Background(), &Account{
		Username: "alice",
		Password: "password123",
	})

	_, _, _, _ = as.Login(context.Background(), "alice", "password123")

	err := as.Logout(context.Background(), 1)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	acc, _ := repo.FindByID(context.Background(), 1)
	if acc.Token != "" {
		t.Fatalf("expected empty token, got %s", acc.Token)
	}
	if acc.RefreshToken != "" {
		t.Fatalf("expected empty refresh token, got %s", acc.RefreshToken)
	}
}

func TestUpdateProfile_Bio(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	_ = as.CreateAccount(context.Background(), &Account{
		Username: "alice",
		Password: "password123",
	})

	err := as.UpdateProfile(context.Background(), 1, "", "Hello World")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	acc, _ := repo.FindByID(context.Background(), 1)
	if acc.Bio != "Hello World" {
		t.Fatalf("expected Hello World, got %s", acc.Bio)
	}
}

func TestUpdateProfile_Username(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	_ = as.CreateAccount(context.Background(), &Account{
		Username: "alice",
		Password: "password123",
	})

	err := as.UpdateProfile(context.Background(), 1, "alicenew", "")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	acc, _ := repo.FindByID(context.Background(), 1)
	if acc.Username != "alicenew" {
		t.Fatalf("expected alicenew, got %s", acc.Username)
	}
}

func TestUpdateProfile_NoFields(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	_ = as.CreateAccount(context.Background(), &Account{
		Username: "alice",
		Password: "password123",
	})

	err := as.UpdateProfile(context.Background(), 1, "", "")
	if err == nil {
		t.Fatal("expected error when no fields to update")
	}
}

func TestSearchUsers(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	_ = as.CreateAccount(context.Background(), &Account{
		Username: "alice_smith",
		Password: "password123",
	})
	_ = as.CreateAccount(context.Background(), &Account{
		Username: "bob_jones",
		Password: "password123",
	})
	_ = as.CreateAccount(context.Background(), &Account{
		Username: "charlie_brown",
		Password: "password123",
	})

	results, err := as.SearchUsers(context.Background(), "smith", 10)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	if results[0].Username != "alice_smith" {
		t.Fatalf("expected alice_smith, got %s", results[0].Username)
	}

	// 空关键字应返回所有
	results, err = as.SearchUsers(context.Background(), "", 10)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("expected 3 results, got %d", len(results))
	}
}

func TestRefresh_NoCache(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")

	_, _, _, err := as.Refresh(context.Background(), "some_refresh_token")
	if err != apierror.ErrInvalidToken {
		t.Fatalf("expected ErrInvalidToken when no cache, got %v", err)
	}
}
