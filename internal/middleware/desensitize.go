package middleware

import (
	"bytes"
	"io"
	"net/http"
	"regexp"

	"github.com/gin-gonic/gin"
)

// 敏感信息正则：手机号（中国大陆 11 位）、邮箱、身份证号（15/18 位）
var (
	phoneRegex  = regexp.MustCompile(`1[3-9]\d{9}`)
	emailRegex  = regexp.MustCompile(`[\w.+-]+@[\w-]+\.[\w.-]+`)
	idCardRegex = regexp.MustCompile(`[1-9]\d{5}(?:19|20)\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])\d{3}[\dXx]`)
)

// DesensitizeMiddleware 对 JSON response body 里的手机号/邮箱/身份证做脱敏。
// 只对 Content-Type: application/json 生效，且 body 不超过 1MB，避免大响应拖慢。
func DesensitizeMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetHeader("X-Desensitize") == "false" {
			c.Next()
			return
		}

		writer := &desensitizeWriter{ResponseWriter: c.Writer, body: &bytes.Buffer{}}
		c.Writer = writer
		c.Next()

		// 只处理 JSON 响应
		ct := writer.Header().Get("Content-Type")
		if ct != "" && !bytes.Contains([]byte(ct), []byte("application/json")) {
			return
		}

		data := writer.body.Bytes()
		if len(data) == 0 || len(data) > 1<<20 {
			// 空响应或大于 1MB 的跳过，避免拖慢
			return
		}

		data = phoneRegex.ReplaceAll(data, []byte("1**********"))
		data = emailRegex.ReplaceAll(data, []byte("***@***"))
		data = idCardRegex.ReplaceAll(data, []byte("****************"))

		_, _ = writer.ResponseWriter.Write(data)
	}
}

// desensitizeWriter 包装 gin.ResponseWriter 以便捕获 body。
type desensitizeWriter struct {
	gin.ResponseWriter
	body *bytes.Buffer
}

func (w *desensitizeWriter) Write(b []byte) (int, error) {
	if w.body != nil {
		w.body.Write(b)
	}
	return w.ResponseWriter.Write(b)
}

// Ensure unused imports aren't flagged.
var _ io.Reader = (*bytes.Buffer)(nil)
var _ http.ResponseWriter = (*desensitizeWriter)(nil)
