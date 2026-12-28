package account

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/auth"
	"feedsystem_video_go/internal/middleware/redis"
	"feedsystem_video_go/internal/pkg/logger"

	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

const (
	accessTokenTTL  = 24 * time.Hour
	refreshTokenTTL = 7 * 24 * time.Hour

	maxBioLength = 255 // 与 accounts.bio 的 varchar(255) 对齐
)

// accountCache 是账号服务用到的缓存能力；*redis.Client 实现了它，测试里用内存实现替换。
type accountCache interface {
	Key(format string, args ...interface{}) string
	Get(ctx context.Context, key string) (string, error)
	SetBytes(ctx context.Context, key string, value []byte, ttl time.Duration) error
	GetBytes(ctx context.Context, key string) ([]byte, error)
	Del(ctx context.Context, keys ...string) error
	Incr(ctx context.Context, key string) error
	Expire(ctx context.Context, key string, ttl time.Duration) error
}

// usernamePattern 限定用户名为 3-32 个字母、数字、汉字、下划线或连字符。
// 空格和 @ 会让评论里的 @提及 解析出错，所以不允许出现。
var usernamePattern = regexp.MustCompile(`^[\p{L}\p{N}_-]{3,32}$`)

// ValidateUsername 校验用户名格式与长度
func ValidateUsername(username string) error {
	if strings.TrimSpace(username) == "" {
		return apierror.ErrUsernameRequired
	}
	if !usernamePattern.MatchString(username) {
		return apierror.ErrUsernameInvalid
	}
	return nil
}

// ValidatePassword 校验密码长度。bcrypt 只使用前 72 字节，超出的部分会被静默丢弃，所以同时设上限。
func ValidatePassword(password string) error {
	if len(password) < 8 || strings.TrimSpace(password) == "" {
		return apierror.ErrPasswordTooShort
	}
	if len(password) > 72 {
		return apierror.ErrPasswordTooLong
	}
	return nil
}

// isDuplicateKey 判断数据库错误是否为唯一索引冲突（MySQL 1062）
func isDuplicateKey(err error) bool {
	var mysqlErr *mysql.MySQLError
	return errors.As(err, &mysqlErr) && mysqlErr.Number == 1062
}

type AccountService struct {
	accountRepository AccountRepo
	cache             accountCache
	baseURL           string
	uploadDir         string
}

func NewAccountService(accountRepository AccountRepo, cache *redis.Client, baseURL string) *AccountService {
	var c accountCache
	if cache != nil {
		c = cache
	}
	return newAccountService(accountRepository, c, baseURL)
}

// NewAccountServiceWithCache 用任意缓存实现构建服务，供测试或替换存储时使用
func NewAccountServiceWithCache(accountRepository AccountRepo, cache accountCache, baseURL string) *AccountService {
	return newAccountService(accountRepository, cache, baseURL)
}

func newAccountService(accountRepository AccountRepo, cache accountCache, baseURL string) *AccountService {
	return &AccountService{
		accountRepository: accountRepository,
		cache:             cache,
		baseURL:           baseURL,
		uploadDir:         defaultUploadDir,
	}
}

// SetUploadDir 指定头像保存目录；未指定时使用 ./uploads
func (as *AccountService) SetUploadDir(dir string) {
	if dir != "" {
		as.uploadDir = dir
	}
}

// CreateAccount 创建账户
func (as *AccountService) CreateAccount(ctx context.Context, account *Account) error {
	if err := ValidateUsername(account.Username); err != nil {
		return err
	}
	if err := ValidatePassword(account.Password); err != nil {
		return err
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
		if isDuplicateKey(err) {
			return apierror.ErrUsernameTaken
		}
		return err
	}
	return nil
}

// Rename 修改用户名
func (as *AccountService) Rename(ctx context.Context, accountID uint, newUsername string) (string, error) {
	if err := ValidateUsername(newUsername); err != nil {
		return "", err
	}

	acc, err := as.accountRepository.FindByID(ctx, accountID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", apierror.ErrAccountNotFound
		}
		return "", err
	}

	token, err := auth.GenerateTokenWithRole(accountID, newUsername, acc.Role)
	if err != nil {
		return "", err
	}

	if err := as.accountRepository.RenameWithToken(ctx, accountID, newUsername, token); err != nil {
		if isDuplicateKey(err) {
			return "", apierror.ErrUsernameTaken
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", apierror.ErrAccountNotFound
		}
		return "", err
	}

	if as.cache != nil {
		cacheCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		defer cancel()
		if err := as.cache.SetBytes(cacheCtx, as.cache.Key("account:%d", accountID), []byte(token), accessTokenTTL); err != nil {
			logger.Warn("AccountService", "failed to set cache: %v", err)
		}
	}
	return token, nil
}

// ChangePassword 修改密码
func (as *AccountService) ChangePassword(ctx context.Context, accountID uint, oldPassword, newPassword string) error {
	if err := ValidatePassword(newPassword); err != nil {
		return err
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
		if err := ValidateUsername(username); err != nil {
			return err
		}
		updates["username"] = username
	}
	if bio != "" {
		if utf8.RuneCountInString(bio) > maxBioLength {
			return apierror.ErrContentTooLong
		}
		updates["bio"] = bio
	}

	if len(updates) == 0 {
		return apierror.ErrNoFieldsToUpdate
	}

	if err := as.accountRepository.UpdateFields(ctx, accountID, updates); err != nil {
		if isDuplicateKey(err) {
			return apierror.ErrUsernameTaken
		}
		return err
	}
	return nil
}

// FindByID 根据ID查询用户
func (as *AccountService) FindByID(ctx context.Context, id uint) (*Account, error) {
	return as.accountRepository.FindByID(ctx, id)
}

// FindByUsername 根据用户名查询用户
func (as *AccountService) FindByUsername(ctx context.Context, username string) (*Account, error) {
	return as.accountRepository.FindByUsername(ctx, username)
}

// dummyHash 用于账号不存在时做一次等价的 bcrypt 比较，让两种登录失败的耗时接近
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("dummy-password-for-timing"), bcrypt.DefaultCost)

// Login 登录。账号不存在和密码错误返回同一个错误，避免被用来枚举用户名。
func (as *AccountService) Login(ctx context.Context, username, password string) (string, string, *Account, error) {
	if len(username) > maxUsernameLength {
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return "", "", nil, apierror.ErrInvalidCredentials
	}

	if blocked, err := as.loginBlocked(ctx, username); err == nil && blocked {
		return "", "", nil, apierror.ErrTooManyAttempts
	}

	acc, err := as.FindByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
			as.recordLoginFailure(ctx, username)
			return "", "", nil, apierror.ErrInvalidCredentials
		}
		return "", "", nil, err
	}

	if err := bcrypt.CompareHashAndPassword([]byte(acc.Password), []byte(password)); err != nil {
		as.recordLoginFailure(ctx, username)
		return "", "", nil, apierror.ErrInvalidCredentials
	}
	as.clearLoginFailures(ctx, username)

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

	as.storeTokens(ctx, acc.ID, accessToken, refreshToken)

	return accessToken, refreshToken, acc, nil
}

// storeTokens 把 access token 与 refresh token 写入缓存：refresh:<token> 用于刷新时反查账号
func (as *AccountService) storeTokens(ctx context.Context, accountID uint, accessToken, refreshToken string) {
	if as.cache == nil {
		return
	}

	cacheCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	accountIDStr := []byte(strconv.FormatUint(uint64(accountID), 10))

	if err := as.cache.SetBytes(cacheCtx, as.cache.Key("account:%d", accountID), []byte(accessToken), accessTokenTTL); err != nil {
		logger.Warn("AccountService", "failed to set cache: %v", err)
	}
	if err := as.cache.SetBytes(cacheCtx, as.cache.Key("account:%d:refresh", accountID), []byte(refreshToken), refreshTokenTTL); err != nil {
		logger.Warn("AccountService", "failed to set refresh cache: %v", err)
	}
	if err := as.cache.SetBytes(cacheCtx, as.cache.Key("refresh:%s", refreshToken), accountIDStr, refreshTokenTTL); err != nil {
		logger.Warn("AccountService", "failed to set refresh lookup: %v", err)
	}
}

// Logout 登出：清空库里的 token，并作废当前 refresh token 的反查记录
func (as *AccountService) Logout(ctx context.Context, accountID uint) error {
	var currentRefreshToken string
	if acc, err := as.FindByID(ctx, accountID); err == nil {
		currentRefreshToken = acc.RefreshToken
	}

	if err := as.accountRepository.Logout(ctx, accountID); err != nil {
		return err
	}

	if as.cache != nil {
		cacheCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		defer cancel()
		_ = as.cache.Del(cacheCtx, as.cache.Key("account:%d", accountID))
		_ = as.cache.Del(cacheCtx, as.cache.Key("account:%d:refresh", accountID))
		if currentRefreshToken != "" {
			_ = as.cache.Del(cacheCtx, as.cache.Key("refresh:%s", currentRefreshToken))
		}
	}
	return nil
}

// SearchUsers 搜索用户
func (as *AccountService) SearchUsers(ctx context.Context, keyword string, limit int) ([]*Account, error) {
	return as.accountRepository.SearchByUsername(ctx, keyword, limit)
}

// Refresh 用 refresh token 换一对新 token。
// 每次刷新都会轮换 refresh token：新 token 登记进缓存，旧 token 立即作废，重放旧 token 会被拒绝。
func (as *AccountService) Refresh(ctx context.Context, refreshToken string) (string, string, *Account, error) {
	if as.cache == nil {
		return "", "", nil, apierror.ErrInvalidToken
	}

	cacheCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()

	b, err := as.cache.GetBytes(cacheCtx, as.cache.Key("refresh:%s", refreshToken))
	if err != nil {
		return "", "", nil, apierror.ErrInvalidToken
	}

	accountID, err := strconv.ParseUint(string(b), 10, 64)
	if err != nil || accountID == 0 {
		return "", "", nil, apierror.ErrInvalidToken
	}

	acc, err := as.FindByID(ctx, uint(accountID))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", "", nil, apierror.ErrInvalidToken
		}
		return "", "", nil, err
	}

	if acc.RefreshToken != refreshToken {
		return "", "", nil, apierror.ErrInvalidToken
	}

	newToken, err := auth.GenerateTokenWithRole(acc.ID, acc.Username, acc.Role)
	if err != nil {
		return "", "", nil, err
	}

	newRefreshToken, err := auth.GenerateRefreshToken(acc.ID)
	if err != nil {
		return "", "", nil, err
	}

	// 先登记新 token 再作废旧的。登记失败就整体失败，否则客户端会拿到一个下一次刷不动的 token。
	newKey := as.cache.Key("refresh:%s", newRefreshToken)
	if err := as.cache.SetBytes(cacheCtx, newKey, []byte(strconv.FormatUint(uint64(acc.ID), 10)), refreshTokenTTL); err != nil {
		return "", "", nil, err
	}

	if err := as.accountRepository.Login(ctx, acc.ID, newToken, newRefreshToken); err != nil {
		_ = as.cache.Del(cacheCtx, newKey)
		return "", "", nil, err
	}

	if err := as.cache.SetBytes(cacheCtx, as.cache.Key("account:%d", acc.ID), []byte(newToken), accessTokenTTL); err != nil {
		logger.Warn("AccountService", "failed to set cache: %v", err)
	}
	if err := as.cache.SetBytes(cacheCtx, as.cache.Key("account:%d:refresh", acc.ID), []byte(newRefreshToken), refreshTokenTTL); err != nil {
		logger.Warn("AccountService", "failed to set refresh cache: %v", err)
	}
	_ = as.cache.Del(cacheCtx, as.cache.Key("refresh:%s", refreshToken))

	return newToken, newRefreshToken, acc, nil
}

// UploadAvatar 上传头像
func (as *AccountService) UploadAvatar(ctx context.Context, accountID uint, file *multipart.FileHeader) (string, error) {
	// 检查账号是否存在
	_, err := as.accountRepository.FindByID(ctx, accountID)
	if err != nil {
		return "", apierror.ErrAccountNotFound
	}

	if err := validateAvatar(file); err != nil {
		return "", err
	}

	// 生成唯一文件名
	ext := strings.ToLower(filepath.Ext(file.Filename))
	timestamp := time.Now().Unix()
	filename := fmt.Sprintf("avatar_%d_%d%s", accountID, timestamp, ext)

	// 保存文件到上传目录
	if err := os.MkdirAll(as.uploadDir, 0755); err != nil {
		return "", err
	}

	filePath := filepath.Join(as.uploadDir, filename)

	src, err := file.Open()
	if err != nil {
		return "", err
	}
	defer src.Close()

	// 读文件头做内容嗅探，再把读写位置拨回开头
	head := make([]byte, sniffLen)
	n, err := io.ReadFull(src, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return "", err
	}
	if err := validateImageContent(ext, head[:n], src); err != nil {
		return "", err
	}

	dst, err := os.Create(filePath)
	if err != nil {
		return "", err
	}
	defer dst.Close()

	if _, err := io.Copy(dst, src); err != nil {
		os.Remove(filePath)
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
