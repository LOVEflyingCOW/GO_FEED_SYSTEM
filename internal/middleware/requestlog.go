package middleware

import (
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"
)

// RequestLogger 为每个请求写一条结构化访问日志：方法、路径模板、状态码、耗时、trace_id、客户端 IP。
// 查询串不记录，里面可能有搜索词等用户输入。
func RequestLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()

		level := slog.LevelInfo
		if status := c.Writer.Status(); status >= 500 {
			level = slog.LevelError
		}
		route := c.FullPath()
		if route == "" {
			route = c.Request.URL.Path
		}
		slog.LogAttrs(c.Request.Context(), level, "request",
			slog.String("method", c.Request.Method),
			slog.String("path", route),
			slog.Int("status", c.Writer.Status()),
			slog.Int64("duration_ms", time.Since(start).Milliseconds()),
			slog.String("trace_id", GetTraceID(c)),
			slog.String("client_ip", c.ClientIP()),
			slog.Int64("bytes", int64(c.Writer.Size())),
		)
	}
}
