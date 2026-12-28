package middleware

import (
	"strings"

	"github.com/gin-gonic/gin"
)

// SecureHeaders 给所有响应加上安全响应头。
// API 只返回 JSON 和媒体文件，所以可以用最严格的内容策略。
func SecureHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		// 不让浏览器猜测类型：上传目录里的文件一律按声明的 Content-Type 处理
		h.Set("X-Content-Type-Options", "nosniff")
		// API 响应不允许被任何页面嵌入；小游戏页面由静态文件 handler 自己放开
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")

		// HSTS 只对 HTTPS 有意义。经由反向代理对外提供服务时，以 X-Forwarded-Proto 为准。
		if c.Request.TLS != nil || strings.EqualFold(c.Request.Header.Get("X-Forwarded-Proto"), "https") {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}

		c.Next()
	}
}
