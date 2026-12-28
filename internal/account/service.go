package account

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/auth"
	"feedsystem_video_go/internal/middleware/redis"
	"feedsystem_video_go/internal/pkg/logger"

	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type AccountService struct {
	accountRepository AccountRepo
	cache             *redis.Client
	baseURL           string
}

func NewAccountService(accountRepository AccountRepo, cache *redis.Client, baseURL string) *AccountService {
	return &AccountService{
		accountRepository: accountRepository,
		cache:             cache,
		baseURL:           baseURL,
	}
}

// CreateAccount 创建账户
func (as *AccountService) CreateAccount(ctx context.Context, account *Account) error {
	if len(account.Password) < 8 {
		return errors.New("password must be at least 8 characters")
	}

	if account.Role == "" {
		account.Role = "user"
	}

	passwordHash, err := bcrypt.GenerateFromPassword([]byte(account.Password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	account.Password = string(passwordHash)

	if err := as.accountRepository.CreateAccount(ctx, account); err != nil {
		var mysqlErr *mysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
			return apierror.ErrUsernameTaken
		}
		return err
	}
	return nil
}

// Rename 修改用户名
func (as *AccountService) Rename(ctx context.Context, accountID uint, newUsername string) (string, error) {
	if newUsername == "" {
		return "", errors.New("new_username is required")
	}

	acc, err := as.accountRepository.FindByID(ctx, accountID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", errors.New("account not found")
		}
		return "", err
	}

	token, err := auth.GenerateTokenWithRole(accountID, newUsername, acc.Role)
	if err != nil {
		return "", err
	}

	if err := as.accountRepository.RenameWithToken(ctx, accountID, newUsername, token); err != nil {
		var mysqlErr *mysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
			return "", apierror.ErrUsernameTaken
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", errors.New("account not found")
		}
		return "", err
	}

	if as.cache != nil {
		cacheCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		defer cancel()
		if err := as.cache.SetBytes(cacheCtx, as.cache.Key("account:%d", accountID), []byte(token), 24*time.Hour); err != nil {
			logger.Warn("AccountService", "failed to set cache: %v", err)
		}
	}
	return token, nil
}

// ChangePassword 修改密码
func (as *AccountService) ChangePassword(ctx context.Context, accountID uint, oldPassword, newPassword string) error {
	if len(newPassword) < 8 {
		return errors.New("new password must be at least 8 characters")
	}

	acc, err := as.FindByID(ctx, accountID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apierror.ErrInvalidPassword
		}
		return err
	}

	if err := bcrypt.CompareHashAndPassword([]byte(acc.Password), []byte(oldPassword)); err != nil {
		return apierror.ErrInvalidPassword
	}

	passwordHash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	if err := as.accountRepository.ChangePassword(ctx, acc.ID, string(passwordHash)); err != nil {
		return err
	}

	return as.Logout(ctx, acc.ID)
}

// UpdateProfile 更新用户资料
func (as *AccountService) UpdateProfile(ctx context.Context, accountID uint, username, bio string) error {
	updates := make(map[string]interface{})

	if username != "" {
		updates["username"] = username
	}
	if bio != "" {
		updates["bio"] = bio
	}

	if len(updates) == 0 {
		return errors.New("no fields to update")
	}

	return as.accountRepository.UpdateFields(ctx, accountID, updates)
}

// FindByID 根据ID查询用户
func (as *AccountService) FindByID(ctx context.Context, id uint) (*Account, error) {
	return as.accountRepository.FindByID(ctx, id)
}

// FindByUsername 根据用户名查询用户
func (as *AccountService) FindByUsername(ctx context.Context, username string) (*Account, error) {
	return as.accountRepository.FindByUsername(ctx, username)
}

// Login 登录
func (as *AccountService) Login(ctx context.Context, username, password string) (string, string, *Account, error) {
	acc, err := as.FindByUsername(ctx, username)
	if err != nil {
		return "", "", nil, err
	}

	if err := bcrypt.CompareHashAndPassword([]byte(acc.Password), []byte(password)); err != nil {
		return "", "", nil, apierror.ErrInvalidPassword
	}

	accessToken, err := auth.GenerateTokenWithRole(acc.ID, acc.Username, acc.Role)
	if err != nil {
		return "", "", nil, err
	}

	refreshToken, err := auth.GenerateRefreshToken(acc.ID)
	if err != nil {
		return "", "", nil, err
	}

	if err := as.accountRepository.Login(ctx, acc.ID, accessToken, refreshToken); err != nil {
		return "", "", nil, err
	}

	if as.cache != nil {
		cacheCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		defer cancel()
		if err := as.cache.SetBytes(cacheCtx, as.cache.Key("account:%d", acc.ID), []byte(accessToken), 24*time.Hour); err != nil {
			logger.Warn("AccountService", "failed to set cache: %v", err)
		}
		if err := as.cache.SetBytes(cacheCtx, as.cache.Key("account:%d:refresh", acc.ID), []byte(refreshToken), 7*24*time.Hour); err != nil {
			logger.Warn("AccountService", "failed to set refresh cache: %v", err)
		}
		if err := as.cache.SetBytes(cacheCtx, as.cache.Key("refresh:%s", refreshToken), []byte(strconv.FormatUint(uint64(acc.ID), 10)), 7*24*time.Hour); err != nil {
			logger.Warn("AccountService", "failed to set refresh lookup: %v", err)
		}
	}

	return accessToken, refreshToken, acc, nil
}

// Logout 登出
func (as *AccountService) Logout(ctx context.Context, accountID uint) error {
	if err := as.accountRepository.Logout(ctx, accountID); err != nil {
		return err
	}

	if as.cache != nil {
		cacheCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		defer cancel()
		_ = as.cache.Del(cacheCtx, as.cache.Key("account:%d", accountID))
		_ = as.cache.Del(cacheCtx, as.cache.Key("account:%d:refresh", accountID))
	}
	return nil
}

// SearchUsers 搜索用户
func (as *AccountService) SearchUsers(ctx context.Context, keyword string, limit int) ([]*Account, error) {
	return as.accountRepository.SearchByUsername(ctx, keyword, limit)
}

// Refresh 刷新Token
func (as *AccountService) Refresh(ctx context.Context, refreshToken string) (string, string, error) {
	if as.cache == nil {
		return "", "", apierror.ErrInvalidToken
	}

	cacheCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()

	b, err := as.cache.GetBytes(cacheCtx, as.cache.Key("refresh:%s", refreshToken))
	if err != nil {
		return "", "", apierror.ErrInvalidToken
	}

	accountID, err := strconv.ParseUint(string(b), 10, 64)
	if err != nil || accountID == 0 {
		return "", "", apierror.ErrInvalidToken
	}

	acc, err := as.FindByID(ctx, uint(accountID))
	if err != nil {
		return "", "", err
	}

	if acc.RefreshToken != refreshToken {
		return "", "", apierror.ErrInvalidToken
	}

	newToken, err := auth.GenerateTokenWithRole(acc.ID, acc.Username, acc.Role)
	if err != nil {
		return "", "", err
	}

	newRefreshToken, err := auth.GenerateRefreshToken(acc.ID)
	if err != nil {
		return "", "", err
	}

	if err := as.accountRepository.Login(ctx, acc.ID, newToken, newRefreshToken); err != nil {
		return "", "", err
	}

	if err := as.cache.SetBytes(cacheCtx, as.cache.Key("account:%d", acc.ID), []byte(newToken), 24*time.Hour); err != nil {
		logger.Warn("AccountService", "failed to set cache: %v", err)
	}

	return newToken, newRefreshToken, nil
}

// UploadAvatar 上传头像
func (as *AccountService) UploadAvatar(ctx context.Context, accountID uint, file *multipart.FileHeader) (string, error) {
	// 检查账号是否存在
	_, err := as.accountRepository.FindByID(ctx, accountID)
	if err != nil {
		return "", errors.New("account not found")
	}

	// 校验上传文件：扩展名白名单、大小限制、MIME 类型
	ext := strings.ToLower(filepath.Ext(file.Filename))
	allowedExts := map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".gif": true}
	if !allowedExts[ext] {
		return "", apierror.ErrInvalidFileType
	}
	const maxAvatarSize = 5 << 20
	if file.Size > maxAvatarSize {
		return "", apierror.ErrFileTooLarge
	}
	contentType := file.Header.Get("Content-Type")
	if contentType != "" && contentType != "application/octet-stream" && !strings.HasPrefix(contentType, "image/") {
		return "", apierror.ErrInvalidFileType
	}

	// 生成唯一文件名
	timestamp := time.Now().Unix()
	filename := fmt.Sprintf("avatar_%d_%d%s", accountID, timestamp, ext)

	// 保存文件到上传目录
	uploadDir := "./uploads"
	if err := os.MkdirAll(uploadDir, 0755); err != nil {
		return "", err
	}

	filePath := filepath.Join(uploadDir, filename)

	src, err := file.Open()
	if err != nil {
		return "", err
	}
	defer src.Close()

	dst, err := os.Create(filePath)
	if err != nil {
		return "", err
	}
	defer dst.Close()

	if _, err := io.Copy(dst, src); err != nil {
		return "", err
	}

	// 构建头像URL
	avatarURL := fmt.Sprintf("%s/%s", as.baseURL, filename)

	// 更新数据库中的头像URL
	if err := as.accountRepository.UpdateAvatar(ctx, accountID, avatarURL); err != nil {
		// 如果更新失败，删除已上传的文件
		os.Remove(filePath)
		return "", err
	}

	return avatarURL, nil
}
