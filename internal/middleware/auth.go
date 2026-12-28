package middleware

import (
	"net/http"
	"strings"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/auth"

	"github.com/gin-gonic/gin"
)

func AuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.Next()
			return
		}

		if !strings.HasPrefix(authHeader, "Bearer ") {
			c.JSON(http.StatusUnauthorized, gin.H{"error": apierror.ErrInvalidAuthorizationFormat.Error()})
			c.Abort()
			return
		}

		tokenString := authHeader[7:]
		claims, err := auth.ParseToken(tokenString)
		if err != nil {
			// 统一用固定的错误文案：JWT 库的错误信息会透露“已过期”还是“签名不对”等细节
			c.JSON(http.StatusUnauthorized, gin.H{"error": apierror.ErrInvalidToken.Error()})
			c.Abort()
			return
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
