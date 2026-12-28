package middleware

import (
	"bytes"
	"net/http"
	"regexp"

	"github.com/gin-gonic/gin"
)

// 敏感信息正则：手机号（中国大陆 11 位）、邮箱、身份证号（15/18 位）。
//
// 手机号和身份证号用 \b 限定为“独立的数字串”：前后不能紧挨其他数字、字母或下划号。
// 否则文件名、时间戳、订单号里的一段数字也会被当成手机号，接口返回的 URL 就坏了
// （例如 1_1798448912891087900.mp4 里的 17984489128）。
var (
	phoneRegex  = regexp.MustCompile(`\b1[3-9][0-9]{9}\b`)
	emailRegex  = regexp.MustCompile(`[\w.+-]+@[\w-]+\.[\w.-]+`)
	idCardRegex = regexp.MustCompile(`\b[1-9][0-9]{5}(?:19|20)[0-9]{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12][0-9]|3[01])[0-9]{3}[0-9Xx]\b`)

	// jsonStringToken 匹配 JSON 里的字符串字面量，用来把脱敏限制在字符串值内
	jsonStringToken = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)

	// identifierLike 匹配 URL、路径、文件名这类系统生成的字符串，它们不参与脱敏：
	// 里面的数字是 ID 或时间戳，不是联系方式。
	identifierLike = regexp.MustCompile(`://|^/|^[A-Za-z0-9_./%+-]+\.[A-Za-z0-9]{2,8}$`)
)

// desensitizeMaxBody 是参与脱敏的最大响应体，超过则原样透传，避免大响应占用内存。
const desensitizeMaxBody = 1 << 20

// DesensitizeMiddleware 对 JSON 响应里的手机号/邮箱/身份证做脱敏。
// 响应体先缓冲，请求处理结束后只写回一次脱敏后的内容；非 JSON 响应（含 SSE 流式响应）
// 和超过 1MB 的响应原样透传。
func DesensitizeMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetHeader("X-Desensitize") == "false" {
			c.Next()
			return
		}

		buf := &bufferedResponseWriter{ResponseWriter: c.Writer}
		c.Writer = buf
		c.Next()

		if buf.passedThrough || buf.body.Len() == 0 {
			return
		}
		if !isJSONContentType(buf.Header().Get("Content-Type")) {
			buf.flushThrough()
			return
		}

		// 脱敏可能改变长度，交给 net/http 重新计算
		buf.Header().Del("Content-Length")
		_, _ = buf.ResponseWriter.Write(maskSensitiveJSON(buf.body.Bytes()))
	}
}

func isJSONContentType(contentType string) bool {
	return bytes.Contains([]byte(contentType), []byte("application/json"))
}

// maskSensitiveJSON 只脱敏 JSON 的字符串值：数字和键名原样保留，
// 否则像 1380013800012 这样的数字会被改成带星号的非法 JSON。
func maskSensitiveJSON(data []byte) []byte {
	locations := jsonStringToken.FindAllIndex(data, -1)
	if len(locations) == 0 {
		return data
	}

	masked := make([]byte, 0, len(data))
	last := 0
	for _, loc := range locations {
		start, end := loc[0], loc[1]
		masked = append(masked, data[last:start]...)
		token := data[start:end]
		// token 带着两端的引号，判断和替换都用去引号的值
		if !isJSONKey(data, end) && !identifierLike.Match(token[1:len(token)-1]) {
			value := token[1 : len(token)-1]
			value = phoneRegex.ReplaceAll(value, []byte("1**********"))
			value = emailRegex.ReplaceAll(value, []byte("***@***"))
			value = idCardRegex.ReplaceAll(value, []byte("******************"))
			token = append(append([]byte{'"'}, value...), '"')
		}
		masked = append(masked, token...)
		last = end
	}
	return append(masked, data[last:]...)
}

// isJSONKey 判断字符串字面量之后（跳过空白）是否紧跟冒号，是则为对象的键
func isJSONKey(data []byte, end int) bool {
	for i := end; i < len(data); i++ {
		switch data[i] {
		case ' ', '\t', '\r', '\n':
			continue
		case ':':
			return true
		default:
			return false
		}
	}
	return false
}

// bufferedResponseWriter 在确定响应是 JSON 之前先缓冲内容；
// 一旦判定需要透传，就把已缓冲的内容写出并切换为直通模式。
type bufferedResponseWriter struct {
	gin.ResponseWriter
	body          bytes.Buffer
	passedThrough bool
}

func (w *bufferedResponseWriter) Write(b []byte) (int, error) {
	if w.passedThrough {
		return w.ResponseWriter.Write(b)
	}

	// 流式响应（如 SSE）不能等到请求结束才写出，Content-Type 不是 JSON 就立即透传
	if !isJSONContentType(w.Header().Get("Content-Type")) {
		w.flushThrough()
		return w.ResponseWriter.Write(b)
	}
	if w.body.Len()+len(b) > desensitizeMaxBody {
		w.flushThrough()
		return w.ResponseWriter.Write(b)
	}

	w.body.Write(b)
	return len(b), nil
}

// Flush 由 handler 主动调用时，说明内容需要立即送达客户端，此时不能再缓冲
func (w *bufferedResponseWriter) Flush() {
	if !w.passedThrough {
		w.flushThrough()
	}
	w.ResponseWriter.Flush()
}

func (w *bufferedResponseWriter) flushThrough() {
	w.passedThrough = true
	if w.body.Len() > 0 {
		_, _ = w.ResponseWriter.Write(w.body.Bytes())
		w.body.Reset()
	}
}

var _ http.ResponseWriter = (*bufferedResponseWriter)(nil)
var _ http.Flusher = (*bufferedResponseWriter)(nil)
