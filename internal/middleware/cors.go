package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// CORS 处理跨域请求。allowOrigins 是允许访问 API 的前端来源白名单；
// 不在白名单里的来源拿不到 Access-Control-Allow-Origin，浏览器会拒绝读取响应。
//
// 必须注册为全局中间件：预检请求（OPTIONS）不对应任何已注册的路由，挂在路由组上时根本不会执行到这里。
func CORS(allowOrigins []string) gin.HandlerFunc {
	allowed := make(map[string]bool, len(allowOrigins))
	for _, origin := range allowOrigins {
		origin = normalizeOrigin(origin)
		if origin != "" {
			allowed[origin] = true
		}
	}

	return func(c *gin.Context) {
		origin := normalizeOrigin(c.GetHeader("Origin"))
		if origin == "" {
			c.Next()
			return
		}
		// 同一个 URL 对不同来源的响应不同，中间缓存必须按 Origin 区分
		c.Writer.Header().Set("Vary", "Origin")

		if allowed[origin] {
			// 回显具体来源而不是 *：请求会带 Authorization 头，* 不能与凭据同时使用
			c.Writer.Header().Set("Access-Control-Allow-Origin", origin)
			c.Writer.Header().Set("Access-Control-Allow-Credentials", "true")
			if c.Request.Method == http.MethodOptions {
				c.Writer.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
				c.Writer.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Trace-ID, X-Desensitize")
				c.Writer.Header().Set("Access-Control-Max-Age", "600")
				c.AbortWithStatus(http.StatusNoContent)
				return
			}
		} else if c.Request.Method == http.MethodOptions && c.Request.Header.Get("Access-Control-Request-Method") != "" {
			// 来自未知来源的预检：不返回任何允许头，浏览器会直接拒绝
			c.AbortWithStatus(http.StatusNoContent)
			return
		}

		c.Next()
	}
}

// normalizeOrigin 去掉首尾空白和末尾的斜杠，来源按 scheme + host + port 比较
func normalizeOrigin(origin string) string {
	return strings.TrimRight(strings.TrimSpace(origin), "/")
}
