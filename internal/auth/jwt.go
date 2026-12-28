package auth

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"feedsystem_video_go/internal/apierror"
	"log"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

var (
	jwtSecretBytes []byte
	jwtSecretOnce  sync.Once
)

func SetJWTSecret(secret string) {
	jwtSecretOnce.Do(func() {
		if secret == "" {
			b := make([]byte, 32)
			if _, err := rand.Read(b); err != nil {
				log.Fatalf("FATAL: cannot generate JWT secret: %v", err)
			}
			secret = hex.EncodeToString(b)
			log.Printf("WARNING: JWT_SECRET not set, generated random key")
		}
		jwtSecretBytes = []byte(secret)
	})
}

func jwtSecret() []byte {
	if jwtSecretBytes == nil {
		SetJWTSecret("")
	}
	return jwtSecretBytes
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
			ExpiresAt: jwt.NewNumericDate(now.Add(15 * time.Minute)),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(jwtSecret())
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
			return jwtSecret(), nil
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

func JWTMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			apierror.AbortWithError(c, apierror.ErrAuthorizationHeaderMissing)
			return
		}

		if len(authHeader) < 7 || authHeader[:7] != "Bearer " {
			apierror.AbortWithError(c, apierror.ErrInvalidAuthorizationFormat)
			return
		}

		tokenString := authHeader[7:]
		claims, err := ParseToken(tokenString)
		if err != nil {
			apierror.AbortWithError(c, apierror.ErrInvalidToken)
			return
		}

		c.Set("accountID", claims.AccountID)
		c.Set("username", claims.Username)
		c.Set("role", claims.Role)
		c.Next()
	}
}
