package middleware

import (
	"context"
	"strings"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/auth"

	"github.com/gin-gonic/gin"
)

// TokenStore 回答“这个 access token 现在还有效吗”。签名只能证明 token 曾经签发过，
// 登出、改密码、刷新之后旧的 token 必须立刻失效，所以还要对照账号当前登记的那一个。
type TokenStore interface {
	IsCurrentAccessToken(ctx context.Context, accountID uint, token string) (bool, error)
}

// AuthMiddleware 解析 Bearer token 并把账号信息写进请求上下文；没有 Authorization 头时直接放行，
// 由各路由自己决定是否要求登录。store 为 nil 时只校验签名和有效期（测试用）。
func AuthMiddleware(store TokenStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.Next()
			return
		}

		if !strings.HasPrefix(authHeader, "Bearer ") {
			apierror.AbortWithError(c, apierror.ErrInvalidAuthorizationFormat)
			return
		}

		tokenString := authHeader[7:]
		claims, err := auth.ParseToken(tokenString)
		if err != nil {
			// 统一用固定的错误文案：JWT 库的错误信息会透露“已过期”还是“签名不对”等细节
			apierror.AbortWithError(c, apierror.ErrInvalidToken)
			return
		}

		if store != nil {
			current, err := store.IsCurrentAccessToken(c.Request.Context(), claims.AccountID, tokenString)
			if err != nil {
				// 查不到当前 token 时不能放行也不能当成登录失效：返回可重试的错误，客户端不会因此退出登录
				apierror.AbortWithError(c, apierror.ErrServiceUnavailable)
				return
			}
			if !current {
				apierror.AbortWithError(c, apierror.ErrInvalidToken)
				return
			}
		}

		c.Set("accountID", claims.AccountID)
		c.Set("username", claims.Username)
		c.Set("role", claims.Role)
		c.Next()
	}
}

func RequireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		_, exists := c.Get("accountID")
		if !exists {
			c.JSON(apierror.ClassifyHTTPStatus(apierror.ErrUnauthorized), gin.H{"error": apierror.ErrUnauthorized.Error()})
			c.Abort()
			return
		}
		c.Next()
	}
}

func RequireAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		_, exists := c.Get("accountID")
		if !exists {
			c.JSON(apierror.ClassifyHTTPStatus(apierror.ErrUnauthorized), gin.H{"error": apierror.ErrUnauthorized.Error()})
			c.Abort()
			return
		}
		role, _ := c.Get("role")
		if role != "admin" {
			c.JSON(apierror.ClassifyHTTPStatus(apierror.ErrAdminRequired), gin.H{"error": apierror.ErrAdminRequired.Error()})
			c.Abort()
			return
		}
		c.Next()
	}
}
