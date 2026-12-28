package middleware

import (
	"context"
	"crypto/rand"
	"encoding/hex"

	"github.com/gin-gonic/gin"
)

// TraceIDKey 是 gin.Context 中 trace_id 的 key。
const TraceIDKey = "trace_id"

// TraceIDMiddleware 为每个请求生成一个唯一 trace_id（UUID 格式的 hex）。
// 如果上游已经传了 X-Trace-ID 头，就复用；否则生成新的。
// trace_id 会被注入响应头 X-Trace-ID，同时进入 gin.Context 供下游 log 使用。
func TraceIDMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		traceID := c.GetHeader("X-Trace-ID")
		if traceID == "" {
			var buf [16]byte
			_, _ = rand.Read(buf[:])
			traceID = hex.EncodeToString(buf[:])
		}
		c.Set(TraceIDKey, traceID)
		c.Header("X-Trace-ID", traceID)
		// 同时注入 request context，service 层（非 HTTP 层）也能取到
		c.Request = c.Request.WithContext(WithTraceID(c.Request.Context(), traceID))
		c.Next()
	}
}

// GetTraceID 从 gin.Context 取出 trace_id；没有则返回空字符串。
func GetTraceID(c *gin.Context) string {
	v, _ := c.Get(TraceIDKey)
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// TraceFromContext 从 context.Context 取 trace_id（给 service 层的 log 用）。
func TraceFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(traceIDCtxKey).(string); ok {
		return v
	}
	return ""
}

type traceIDCtxKeyType struct{}

var traceIDCtxKey = traceIDCtxKeyType{}

// WithTraceID 把 trace_id 注入 context.Context，给 service 层传递。
func WithTraceID(ctx context.Context, traceID string) context.Context {
	return context.WithValue(ctx, traceIDCtxKey, traceID)
}
