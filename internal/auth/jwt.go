package auth

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var (
	jwtSecretMu    sync.RWMutex
	jwtSecretBytes []byte
	jwtSecretOnce  sync.Once
)

// MinimumSecretLen 是 HS256 签名密钥的最小长度，启动时校验；测试里可以用任意非空字符串。
const MinimumSecretLen = 32

var (
	// ErrSecretEmpty 表示进程在没有签名密钥的情况下尝试签发或校验 token。
	ErrSecretEmpty = errors.New("jwt secret is not configured")
	// ErrSecretTooShort 表示密钥长度不足 MinimumSecretLen。
	ErrSecretTooShort = fmt.Errorf("jwt secret must be at least %d characters", MinimumSecretLen)
)

// ValidateSecret 检查密钥强度：不能为空，且长度不小于 MinimumSecretLen。
func ValidateSecret(secret string) error {
	if strings.TrimSpace(secret) == "" {
		return ErrSecretEmpty
	}
	if len(secret) < MinimumSecretLen {
		return ErrSecretTooShort
	}
	return nil
}

// SetJWTSecret 设置签名密钥，只在第一次调用时生效。
// 密钥为空时返回错误且不做任何设置：宁可启动失败，也不用一个重启后就会变的临时密钥签发 token。
func SetJWTSecret(secret string) error {
	if strings.TrimSpace(secret) == "" {
		return ErrSecretEmpty
	}
	jwtSecretOnce.Do(func() {
		jwtSecretMu.Lock()
		jwtSecretBytes = []byte(secret)
		jwtSecretMu.Unlock()
	})
	return nil
}

func jwtSecret() ([]byte, error) {
	jwtSecretMu.RLock()
	defer jwtSecretMu.RUnlock()
	if len(jwtSecretBytes) == 0 {
		return nil, ErrSecretEmpty
	}
	return jwtSecretBytes, nil
}

type Claims struct {
	AccountID uint   `json:"account_id"`
	Username  string `json:"username"`
	Role      string `json:"role"`
	jwt.RegisteredClaims
}

func GenerateToken(accountID uint, username string) (string, error) {
	return GenerateTokenWithRole(accountID, username, "user")
}

func GenerateTokenWithRole(accountID uint, username, role string) (string, error) {
	if role == "" {
		role = "user"
	}
	now := time.Now()

	claims := Claims{
		AccountID: accountID,
		Username:  username,
		Role:      role,
		RegisteredClaims: jwt.RegisteredClaims{
			// 每次签发都带一个随机 ID：同一秒内签发的两个 token 也不会相同，刷新后新旧 token 可以区分
			ID:        newTokenID(),
			ExpiresAt: jwt.NewNumericDate(now.Add(15 * time.Minute)),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	key, err := jwtSecret()
	if err != nil {
		return "", err
	}
	return token.SignedString(key)
}

// newTokenID 生成 token 的唯一标识（JWT ID）。生成失败时返回空串，不影响签发。
func newTokenID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return hex.EncodeToString(b)
}

func GenerateRefreshToken(accountID uint) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func ParseToken(tokenString string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(
		tokenString,
		&Claims{},
		func(token *jwt.Token) (interface{}, error) {
			if token.Method == nil || token.Method.Alg() != jwt.SigningMethodHS256.Alg() {
				return nil, errors.New("unexpected signing method")
			}
			return jwtSecret()
		},
	)
	if err != nil {
		return nil, err
	}

	claims, ok := token.Claims.(*Claims) //转换成我的Claims类型
	if !ok || !token.Valid {
		return nil, jwt.ErrTokenInvalidClaims
	}

	return claims, nil
}
