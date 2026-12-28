package middleware

import (
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
)

// bodyLimitSourceKey 保存未经限流的原始请求体，使更靠近路由的 LimitBody 可以放宽或收紧限制
const bodyLimitSourceKey = "bodyLimitSource"

// LimitBody 限制请求体大小，超过上限后读取会报错，由各 handler 转成 4xx。
// 同一个请求可以多次调用：后一次总是基于原始请求体重新包装，所以路由上的限制会覆盖全局默认值。
func LimitBody(maxBytes int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		source, ok := c.Get(bodyLimitSourceKey)
		if !ok {
			source = c.Request.Body
			c.Set(bodyLimitSourceKey, source)
		}
		if reader, ok := source.(io.ReadCloser); ok {
			c.Request.Body = http.MaxBytesReader(c.Writer, reader, maxBytes)
		}
		c.Next()
	}
}

// IsBodyTooLarge 判断错误是否为请求体超过 LimitBody 设置的上限
func IsBodyTooLarge(err error) bool {
	var maxErr *http.MaxBytesError
	return errors.As(err, &maxErr)
}
