package account

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/auth"

	"github.com/go-sql-driver/mysql"
)

// 测试里签发 token 需要一个密钥；生产环境由启动流程设置。
func init() {
	_ = auth.SetJWTSecret("test-secret-for-account-service-tests-0123456789abcdef")
}

// fakeCache 是 accountCache 的内存实现，支持过期，用来验证 refresh token 轮换和登录失败计数。
type fakeCache struct {
	now     time.Time
	failing bool // 为 true 时所有操作都返回错误，模拟缓存不可用
	entries map[string]fakeEntry
}

type fakeEntry struct {
	value []byte
	exp   time.Time // 零值表示不过期
}

func newFakeCache() *fakeCache {
	return &fakeCache{now: time.Now(), entries: make(map[string]fakeEntry)}
}

func (f *fakeCache) lookup(key string) (fakeEntry, bool) {
	e, ok := f.entries[key]
	if !ok {
		return fakeEntry{}, false
	}
	if !e.exp.IsZero() && f.now.After(e.exp) {
		delete(f.entries, key)
		return fakeEntry{}, false
	}
	return e, true
}

func (f *fakeCache) Key(format string, args ...interface{}) string {
	return "feedsystem:" + fmt.Sprintf(format, args...)
}

func (f *fakeCache) Get(_ context.Context, key string) (string, error) {
	if f.failing {
		return "", errors.New("cache unavailable")
	}
	e, ok := f.lookup(key)
	if !ok {
		return "", errors.New("cache: nil")
	}
	return string(e.value), nil
}

func (f *fakeCache) SetBytes(_ context.Context, key string, value []byte, ttl time.Duration) error {
	if f.failing {
		return errors.New("cache unavailable")
	}
	var exp time.Time
	if ttl > 0 {
		exp = f.now.Add(ttl)
	}
	f.entries[key] = fakeEntry{value: append([]byte(nil), value...), exp: exp}
	return nil
}

func (f *fakeCache) GetBytes(_ context.Context, key string) ([]byte, error) {
	if f.failing {
		return nil, errors.New("cache unavailable")
	}
	e, ok := f.lookup(key)
	if !ok {
		return nil, errors.New("cache: nil")
	}
	return e.value, nil
}

func (f *fakeCache) Del(_ context.Context, keys ...string) error {
	if f.failing {
		return errors.New("cache unavailable")
	}
	for _, k := range keys {
		delete(f.entries, k)
	}
	return nil
}

func (f *fakeCache) Incr(_ context.Context, key string) error {
	if f.failing {
		return errors.New("cache unavailable")
	}
	e, ok := f.lookup(key)
	n := 0
	if ok {
		n, _ = strconv.Atoi(string(e.value))
	}
	e.value = []byte(strconv.Itoa(n + 1))
	f.entries[key] = e
	return nil
}

func (f *fakeCache) Expire(_ context.Context, key string, ttl time.Duration) error {
	if f.failing {
		return errors.New("cache unavailable")
	}
	e, ok := f.entries[key]
	if !ok {
		return nil
	}
	e.exp = f.now.Add(ttl)
	f.entries[key] = e
	return nil
}

// writeFailCache 的写入总是失败，用来验证“登记不上新 token 就不返回新 token”。
type writeFailCache struct{ inner accountCache }

func (w *writeFailCache) Key(format string, args ...interface{}) string {
	return w.inner.Key(format, args...)
}
func (w *writeFailCache) Get(ctx context.Context, key string) (string, error) {
	return w.inner.Get(ctx, key)
}
func (w *writeFailCache) SetBytes(context.Context, string, []byte, time.Duration) error {
	return errors.New("cache: read-only")
}
func (w *writeFailCache) GetBytes(ctx context.Context, key string) ([]byte, error) {
	return w.inner.GetBytes(ctx, key)
}
func (w *writeFailCache) Del(ctx context.Context, keys ...string) error {
	return w.inner.Del(ctx, keys...)
}
func (w *writeFailCache) Incr(ctx context.Context, key string) error { return w.inner.Incr(ctx, key) }
func (w *writeFailCache) Expire(ctx context.Context, key string, ttl time.Duration) error {
	return w.inner.Expire(ctx, key, ttl)
}

func newServiceWithCache(repo AccountRepo, cache accountCache) *AccountService {
	return NewAccountServiceWithCache(repo, cache, "http://localhost")
}

func mustCreateAccount(t *testing.T, as *AccountService, username, password string) *Account {
	t.Helper()
	acc := &Account{Username: username, Password: password}
	if err := as.CreateAccount(context.Background(), acc); err != nil {
		t.Fatalf("CreateAccount() err = %v", err)
	}
	return acc
}

func mustLogin(t *testing.T, as *AccountService, username, password string) (string, *Account) {
	t.Helper()
	_, refreshToken, acc, err := as.Login(context.Background(), username, password)
	if err != nil {
		t.Fatalf("Login() err = %v", err)
	}
	return refreshToken, acc
}

// 刷新必须可以连续进行：每次返回新的 refresh token，旧的那一个立刻作废。
func TestRefresh_RotatesToken(t *testing.T) {
	repo := newMockAccountRepo()
	as := newServiceWithCache(repo, newFakeCache())
	mustCreateAccount(t, as, "alice", "password123")
	refreshToken, acc := mustLogin(t, as, "alice", "password123")

	for i := 1; i <= 5; i++ {
		_, next, gotAcc, err := as.Refresh(context.Background(), refreshToken)
		if err != nil {
			t.Fatalf("Refresh() #%d err = %v", i, err)
		}
		if next == "" || next == refreshToken {
			t.Fatalf("Refresh() #%d did not return a new refresh token", i)
		}
		if gotAcc.ID != acc.ID {
			t.Fatalf("Refresh() #%d account = %d, want %d", i, gotAcc.ID, acc.ID)
		}
		if _, _, _, err := as.Refresh(context.Background(), refreshToken); !errors.Is(err, apierror.ErrInvalidToken) {
			t.Fatalf("replaying the rotated refresh token #%d err = %v, want ErrInvalidToken", i, err)
		}
		refreshToken = next
	}

	stored, _ := repo.FindByID(context.Background(), acc.ID)
	if stored.RefreshToken != refreshToken {
		t.Fatal("account should keep the latest refresh token")
	}
}

// 登出之后，旧的 refresh token 不能再换新 token。
func TestLogout_RevokesRefreshToken(t *testing.T) {
	repo := newMockAccountRepo()
	as := newServiceWithCache(repo, newFakeCache())
	mustCreateAccount(t, as, "alice", "password123")
	refreshToken, acc := mustLogin(t, as, "alice", "password123")

	if err := as.Logout(context.Background(), acc.ID); err != nil {
		t.Fatalf("Logout() err = %v", err)
	}
	if _, _, _, err := as.Refresh(context.Background(), refreshToken); !errors.Is(err, apierror.ErrInvalidToken) {
		t.Fatalf("Refresh() after Logout err = %v, want ErrInvalidToken", err)
	}
}

// 登记新 token 失败时不能把新 token 交给客户端，否则它下一次刷新必然失败。
func TestRefresh_RegistrationFailureIsAnError(t *testing.T) {
	repo := newMockAccountRepo()
	cache := newFakeCache()
	as := newServiceWithCache(repo, cache)
	mustCreateAccount(t, as, "alice", "password123")
	refreshToken, _ := mustLogin(t, as, "alice", "password123")

	// 登录后缓存变成只读
	as.cache = &writeFailCache{inner: cache}
	if _, _, _, err := as.Refresh(context.Background(), refreshToken); err == nil {
		t.Fatal("Refresh() should fail when the new refresh token cannot be registered")
	}
}

// 账号不存在和密码错误必须返回同一个错误，映射到同一个状态码。
func TestLogin_UniformFailure(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")
	mustCreateAccount(t, as, "alice", "password123")

	_, _, _, unknownErr := as.Login(context.Background(), "nobody_here", "password123")
	_, _, _, wrongErr := as.Login(context.Background(), "alice", "wrongpassword")
	if unknownErr != wrongErr {
		t.Fatalf("unknown user err = %v, wrong password err = %v, want the same error", unknownErr, wrongErr)
	}
	if got := apierror.ClassifyHTTPStatus(unknownErr); got != http.StatusUnauthorized {
		t.Fatalf("login failure maps to %d, want 401", got)
	}
}

// 同一个账号连续失败达到上限后，即使密码正确也暂时拒绝；计数会过期；登录成功会清零。
func TestLogin_LockoutAfterFailures(t *testing.T) {
	repo := newMockAccountRepo()
	cache := newFakeCache()
	as := newServiceWithCache(repo, cache)
	mustCreateAccount(t, as, "alice", "password123")

	for i := 0; i < LoginFailLimit; i++ {
		if _, _, _, err := as.Login(context.Background(), "alice", "wrongpassword"); err != apierror.ErrInvalidCredentials {
			t.Fatalf("Login() failure #%d err = %v", i, err)
		}
	}
	// 大小写变体也算同一个账号
	_, _, _, err := as.Login(context.Background(), "ALICE", "password123")
	if err != apierror.ErrTooManyAttempts {
		t.Fatalf("Login() after %d failures err = %v, want ErrTooManyAttempts", LoginFailLimit, err)
	}
	if got := apierror.ClassifyHTTPStatus(err); got != http.StatusTooManyRequests {
		t.Fatalf("lockout maps to %d, want 429", got)
	}

	// 过期后恢复
	cache.now = cache.now.Add(LoginLockoutWindow + time.Second)
	if _, _, _, err := as.Login(context.Background(), "alice", "password123"); err != nil {
		t.Fatalf("Login() after the lockout expired err = %v", err)
	}

	// 成功登录清零计数：失败 4 次、成功 1 次、再失败 4 次，不应被锁
	for i := 0; i < LoginFailLimit-1; i++ {
		_, _, _, _ = as.Login(context.Background(), "alice", "wrongpassword")
	}
	mustLogin(t, as, "alice", "password123")
	for i := 0; i < LoginFailLimit-1; i++ {
		if _, _, _, err := as.Login(context.Background(), "alice", "wrongpassword"); err != apierror.ErrInvalidCredentials {
			t.Fatalf("Login() failure after reset #%d err = %v, i", i, err)
		}
	}
}

// 缓存不可用时不做锁定，登录照常进行。
func TestLogin_CacheUnavailableDoesNotLock(t *testing.T) {
	repo := newMockAccountRepo()
	cache := newFakeCache()
	cache.failing = true
	as := newServiceWithCache(repo, cache)
	mustCreateAccount(t, as, "alice", "password123")

	for i := 0; i < LoginFailLimit+3; i++ {
		_, _, _, _ = as.Login(context.Background(), "alice", "wrongpassword")
	}
	if _, _, _, err := as.Login(context.Background(), "alice", "password123"); err != nil {
		t.Fatalf("Login() with correct password err = %v, want nil", err)
	}
}

func TestValidateUsername(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		wantErr error
	}{
		{"empty", "", apierror.ErrUsernameRequired},
		{"spaces", "   ", apierror.ErrUsernameRequired},
		{"too short", "ab", apierror.ErrUsernameInvalid},
		{"too long", strings.Repeat("a", 33), apierror.ErrUsernameInvalid},
		{"contains space", "alice smith", apierror.ErrUsernameInvalid},
		{"contains @", "alice@example.com", apierror.ErrUsernameInvalid},
		{"letters", "alice", nil},
		{"digits and underscore", "user_01", nil},
		{"chinese", "张三丰", nil},
		{"hyphen", "a-b", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateUsername(tc.input); !errors.Is(err, tc.wantErr) {
				t.Fatalf("ValidateUsername(%q) err = %v, want %v", tc.input, err, tc.wantErr)
			}
		})
	}
}

func TestValidatePassword(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		wantErr error
	}{
		{"empty", "", apierror.ErrPasswordTooShort},
		{"too short", "short", apierror.ErrPasswordTooShort},
		{"whitespace only", "        ", apierror.ErrPasswordTooShort},
		{"too long", strings.Repeat("a", 73), apierror.ErrPasswordTooLong},
		{"minimum", strings.Repeat("a", 8), nil},
		{"maximum", strings.Repeat("a", 72), nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidatePassword(tc.input); !errors.Is(err, tc.wantErr) {
				t.Fatalf("ValidatePassword() err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestCreateAccount_RejectsInvalidUsername(t *testing.T) {
	as := NewAccountService(newMockAccountRepo(), nil, "http://localhost")
	for _, name := range []string{"", "   ", "ab", strings.Repeat("a", 33), "a b"} {
		err := as.CreateAccount(context.Background(), &Account{Username: name, Password: "password123"})
		if got := apierror.ClassifyHTTPStatus(err); err == nil || got != http.StatusBadRequest {
			t.Fatalf("CreateAccount(username=%q) err = %v (status %d), want a 400 error", name, err, got)
		}
	}
}

func TestUpdateProfile_RejectsInvalidInput(t *testing.T) {
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://localhost")
	mustCreateAccount(t, as, "alice", "password123")

	if err := as.UpdateProfile(context.Background(), 1, "", strings.Repeat("字", 256)); err != apierror.ErrContentTooLong {
		t.Fatalf("bio too long err = %v, want ErrContentTooLong", err)
	}
	if err := as.UpdateProfile(context.Background(), 1, "", ""); err != apierror.ErrNoFieldsToUpdate {
		t.Fatalf("no fields err = %v, want ErrNoFieldsToUpdate", err)
	}
	if err := as.UpdateProfile(context.Background(), 1, "a b", ""); err != apierror.ErrUsernameInvalid {
		t.Fatalf("invalid username err = %v, want ErrUsernameInvalid", err)
	}
}

// duplicateUsernameRepo 让 UpdateFields 返回唯一索引冲突。
type duplicateUsernameRepo struct{ *mockAccountRepo }

func (d *duplicateUsernameRepo) UpdateFields(context.Context, uint, map[string]interface{}) error {
	return &mysql.MySQLError{Number: 1062, Message: "Duplicate entry for key 'accounts.uni_accounts_username'"}
}

// 改资料改成已存在的用户名时，唯一索引冲突要变成 409，而不是 500。
func TestUpdateProfile_DuplicateUsernameIsConflict(t *testing.T) {
	as := NewAccountService(&duplicateUsernameRepo{newMockAccountRepo()}, nil, "http://localhost")
	mustCreateAccount(t, as, "alice", "password123")

	err := as.UpdateProfile(context.Background(), 1, "alice_new", "")
	if err != apierror.ErrUsernameTaken {
		t.Fatalf("UpdateProfile() duplicate err = %v, want ErrUsernameTaken", err)
	}
	if got := apierror.ClassifyHTTPStatus(err); got != http.StatusConflict {
		t.Fatalf("duplicate username maps to %d, want 409", got)
	}
}

// encodeImage 生成一张真实的小图，格式由扩展名决定。
func encodeImage(t *testing.T, ext string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	var err error
	switch ext {
	case ".png":
		err = png.Encode(&buf, img)
	case ".jpg":
		err = jpeg.Encode(&buf, img, nil)
	case ".gif":
		err = gif.Encode(&buf, img, nil)
	case ".webp":
		// 最小的 RIFF/WEBP 文件头，嗅探器只看这几个字节；webp 没有标准库解码器，不做结构校验
		buf.Write([]byte("RIFF\x24\x00\x00\x00WEBPVP8 "))
	default:
		t.Fatalf("unsupported extension %q", ext)
	}
	if err != nil {
		t.Fatalf("encode %s: %v", ext, err)
	}
	return buf.Bytes()
}

// buildAvatarFile 把内容包成 multipart 表单里的 avatar 文件
func buildAvatarFile(t *testing.T, name string, body []byte) *multipart.FileHeader {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, err := w.CreateFormFile("avatar", name)
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := fw.Write(body); err != nil {
		t.Fatalf("write form file: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	form, err := multipart.NewReader(&buf, w.Boundary()).ReadForm(1 << 20)
	if err != nil {
		t.Fatalf("ReadForm: %v", err)
	}
	return form.File["avatar"][0]
}

func TestValidateAvatar(t *testing.T) {
	if err := validateAvatar(buildAvatarFile(t, "a.png", encodeImage(t, ".png"))); err != nil {
		t.Fatalf("valid png err = %v", err)
	}
	if err := validateAvatar(buildAvatarFile(t, "a.PNG", encodeImage(t, ".png"))); err != nil {
		t.Fatalf("upper-case extension err = %v", err)
	}
	if err := validateAvatar(buildAvatarFile(t, "a.html", []byte("<html>"))); !errors.Is(err, apierror.ErrInvalidFileType) {
		t.Fatalf("html err = %v, want ErrInvalidFileType", err)
	}
	if err := validateAvatar(buildAvatarFile(t, "a.exe", []byte("MZ"))); !errors.Is(err, apierror.ErrInvalidFileType) {
		t.Fatalf("exe err = %v, want ErrInvalidFileType", err)
	}
	if err := validateAvatar(nil); !errors.Is(err, apierror.ErrInvalidFileType) {
		t.Fatalf("nil err = %v, want ErrInvalidFileType", err)
	}
}

// 头像上传：合法图片落盘，伪装的网页被拒绝且不留文件。
func TestUploadAvatar_ContentValidation(t *testing.T) {
	dir := t.TempDir()
	repo := newMockAccountRepo()
	as := NewAccountService(repo, nil, "http://cdn.test/uploads")
	as.SetUploadDir(dir)
	acc := mustCreateAccount(t, as, "alice", "password123")

	url, err := as.UploadAvatar(context.Background(), acc.ID, buildAvatarFile(t, "fake.png", []byte("<html><script>alert(1)</script></html>")))
	if !errors.Is(err, apierror.ErrInvalidFileType) {
		t.Fatalf("UploadAvatar(html as png) url=%q err = %v, want ErrInvalidFileType", url, err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("rejected upload left %d file(s) on disk", len(entries))
	}

	url, err = as.UploadAvatar(context.Background(), acc.ID, buildAvatarFile(t, "avatar.png", encodeImage(t, ".png")))
	if err != nil {
		t.Fatalf("UploadAvatar(png) err = %v", err)
	}
	if !strings.HasPrefix(url, "http://cdn.test/uploads/avatar_") {
		t.Fatalf("avatar url = %q", url)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || filepath.Ext(entries[0].Name()) != ".png" {
		t.Fatalf("expected exactly one .png on disk, got %d entries", len(entries))
	}
	stored, _ := repo.FindByID(context.Background(), acc.ID)
	if stored.AvatarURL != url {
		t.Fatalf("account avatar_url = %q, want %q", stored.AvatarURL, url)
	}
}

// 新签发的 access token 立刻可用；刷新之后旧的失效；登出、改密码之后当前的也失效。
func TestIsCurrentAccessToken(t *testing.T) {
	repo := newMockAccountRepo()
	cache := newFakeCache()
	as := newServiceWithCache(repo, cache)
	mustCreateAccount(t, as, "alice", "password123")
	ctx := context.Background()

	token, refreshToken, acc, err := as.Login(ctx, "alice", "password123")
	if err != nil {
		t.Fatalf("Login() err = %v", err)
	}
	current, err := as.IsCurrentAccessToken(ctx, acc.ID, token)
	if err != nil || !current {
		t.Fatalf("fresh token: current=%v err=%v", current, err)
	}

	next, _, _, err := as.Refresh(ctx, refreshToken)
	if err != nil {
		t.Fatalf("Refresh() err = %v", err)
	}
	if current, _ := as.IsCurrentAccessToken(ctx, acc.ID, token); current {
		t.Fatal("access token issued before the refresh must stop working")
	}
	if current, _ := as.IsCurrentAccessToken(ctx, acc.ID, next); !current {
		t.Fatal("access token issued by the refresh must work")
	}

	// 缓存被清空时回退到数据库里的 token
	cache.entries = make(map[string]fakeEntry)
	if current, _ := as.IsCurrentAccessToken(ctx, acc.ID, next); !current {
		t.Fatal("without the cache the database token must be used")
	}
	if current, _ := as.IsCurrentAccessToken(ctx, acc.ID, token); current {
		t.Fatal("without the cache the superseded token must still be rejected")
	}

	// 登出之后即使签名还有效也不能再用
	if err := as.Logout(ctx, acc.ID); err != nil {
		t.Fatalf("Logout() err = %v", err)
	}
	if current, _ := as.IsCurrentAccessToken(ctx, acc.ID, next); current {
		t.Fatal("token must be rejected after logout")
	}

	// 改密码走的是同一条路：旧 access token 失效
	token2, _, _, err := as.Login(ctx, "alice", "password123")
	if err != nil {
		t.Fatalf("Login() err = %v", err)
	}
	if err := as.ChangePassword(ctx, acc.ID, "password123", "new-password-123"); err != nil {
		t.Fatalf("ChangePassword() err = %v", err)
	}
	if current, _ := as.IsCurrentAccessToken(ctx, acc.ID, token2); current {
		t.Fatal("token must be rejected after the password changed")
	}

	// 不存在的账号、空 token 都不算有效，也不报错
	if current, err := as.IsCurrentAccessToken(ctx, 9999, token2); err != nil || current {
		t.Fatalf("unknown account: current=%v err=%v", current, err)
	}
	if current, _ := as.IsCurrentAccessToken(ctx, acc.ID, ""); current {
		t.Fatal("empty token must not be current")
	}
}

// 轮换后的 refresh token 隔了一段时间再被拿来用，视为重放：整个账号的会话都被撤销，
// 连合法客户端手里最新的 refresh token 也刷不动了。
func TestRefresh_ReuseAfterGraceRevokesSession(t *testing.T) {
	repo := newMockAccountRepo()
	as := newServiceWithCache(repo, newFakeCache())
	mustCreateAccount(t, as, "alice", "password123")
	ctx := context.Background()
	clock := time.Now()
	as.now = func() time.Time { return clock }

	oldRefresh, acc := mustLogin(t, as, "alice", "password123")
	_, newRefresh, _, err := as.Refresh(ctx, oldRefresh)
	if err != nil {
		t.Fatalf("Refresh() err = %v", err)
	}

	// 合法客户端还能继续刷新
	_, _, _, err = as.Refresh(ctx, newRefresh)
	if err != nil {
		t.Fatalf("legit refresh err = %v", err)
	}
	current := repoCurrentRefresh(t, repo, acc.ID)

	clock = clock.Add(reuseGrace + time.Second)
	if _, _, _, err := as.Refresh(ctx, oldRefresh); !errors.Is(err, apierror.ErrInvalidToken) {
		t.Fatalf("replay err = %v, want ErrInvalidToken", err)
	}

	if _, _, _, err := as.Refresh(ctx, current); !errors.Is(err, apierror.ErrInvalidToken) {
		t.Fatalf("after reuse detection the live refresh token must be revoked too, err = %v", err)
	}
	stored, _ := repo.FindByID(ctx, acc.ID)
	if stored.Token != "" || stored.RefreshToken != "" {
		t.Fatal("session must be cleared in the database")
	}
}

// 轮换后立刻重放（多个标签页同时刷新）：只拒绝这一次，合法会话不受影响。
func TestRefresh_ReuseWithinGraceKeepsSession(t *testing.T) {
	repo := newMockAccountRepo()
	as := newServiceWithCache(repo, newFakeCache())
	mustCreateAccount(t, as, "alice", "password123")
	ctx := context.Background()

	oldRefresh, _ := mustLogin(t, as, "alice", "password123")
	_, newRefresh, _, err := as.Refresh(ctx, oldRefresh)
	if err != nil {
		t.Fatalf("Refresh() err = %v", err)
	}
	if _, _, _, err := as.Refresh(ctx, oldRefresh); !errors.Is(err, apierror.ErrInvalidToken) {
		t.Fatalf("immediate replay err = %v, want ErrInvalidToken", err)
	}
	if _, _, _, err := as.Refresh(ctx, newRefresh); err != nil {
		t.Fatalf("legit refresh after an immediate replay err = %v", err)
	}
}

func repoCurrentRefresh(t *testing.T, repo *mockAccountRepo, id uint) string {
	t.Helper()
	acc, err := repo.FindByID(context.Background(), id)
	if err != nil {
		t.Fatalf("FindByID() err = %v", err)
	}
	return acc.RefreshToken
}
