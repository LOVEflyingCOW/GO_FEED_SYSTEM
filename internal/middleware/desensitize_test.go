package middleware

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func serve(handler gin.HandlerFunc, header map[string]string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(DesensitizeMiddleware())
	r.GET("/x", handler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	r.ServeHTTP(w, req)
	return w
}

type desensitizePayload struct {
	Bio        string `json:"bio"`
	Email      string `json:"email"`
	Phone      int64  `json:"phone"`
	ContactKey string `json:"contact_13800138000"`
}

// JSON 响应必须只写一次，且敏感信息只出现在脱敏后的形式里。
func TestDesensitizeMasksJSONOnce(t *testing.T) {
	body := desensitizePayload{
		Bio:        "call 13800138000",
		Email:      "someone@example.com",
		Phone:      13800138000,
		ContactKey: "keep",
	}
	w := serve(func(c *gin.Context) { c.JSON(http.StatusOK, body) }, nil)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	got := w.Body.String()
	want := `{"bio":"call 1**********","email":"***@***","phone":13800138000,"contact_13800138000":"keep"}`
	if got != want {
		t.Fatalf("body = %s\nwant  %s", got, want)
	}
	// 必须是恰好一个合法 JSON 文档
	var decoded map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("response is not a single valid JSON document: %v\nbody = %s", err, got)
	}
}

// 错误响应同样走脱敏，且状态码保持不变。
func TestDesensitizeKeepsErrorStatus(t *testing.T) {
	w := serve(func(c *gin.Context) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "contact 13800138000"})
	}, nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
	if got := w.Body.String(); got != `{"error":"contact 1**********"}` {
		t.Fatalf("body = %s", got)
	}
}

// 非 JSON 响应原样透传，只写一次。
func TestDesensitizePassesThroughNonJSON(t *testing.T) {
	w := serve(func(c *gin.Context) { c.String(http.StatusOK, "call 13800138000") }, nil)
	if got := w.Body.String(); got != "call 13800138000" {
		t.Fatalf("body = %q, want the original text once", got)
	}
}

// SSE 这类流式响应必须边写边发，不能等到请求结束，也不能重复。
func TestDesensitizePassesThroughStreams(t *testing.T) {
	var flushed int
	w := serve(func(c *gin.Context) {
		c.Header("Content-Type", "text/event-stream")
		for _, event := range []string{"data: a\n\n", "data: 13800138000\n\n"} {
			c.SSEvent("message", strings.TrimSpace(strings.TrimPrefix(event, "data: ")))
			c.Writer.Flush()
			flushed++
		}
	}, nil)

	got := w.Body.String()
	if strings.Count(got, "data:") != 2 {
		t.Fatalf("stream body = %q, want exactly two events", got)
	}
	if strings.Contains(got, "*") {
		t.Fatalf("stream must not be masked, got %q", got)
	}
	if flushed != 2 {
		t.Fatalf("flushed %d times", flushed)
	}
}

// 超过上限的响应不在内存里缓冲，原样写出一次。
func TestDesensitizePassesThroughLargeBody(t *testing.T) {
	chunk := strings.Repeat("a", 64*1024)
	w := serve(func(c *gin.Context) {
		c.Header("Content-Type", "application/json")
		for i := 0; i < 17; i++ { // 17 * 64KB > 1MB
			_, _ = c.Writer.Write([]byte(chunk))
		}
	}, nil)
	if got := w.Body.Len(); got != 17*64*1024 {
		t.Fatalf("body length = %d, want %d", got, 17*64*1024)
	}
}

// 带上 X-Desensitize: false 时不做任何处理。
func TestDesensitizeOptOut(t *testing.T) {
	w := serve(func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"bio": "13800138000"}) }, map[string]string{"X-Desensitize": "false"})
	if got := w.Body.String(); got != `{"bio":"13800138000"}` {
		t.Fatalf("body = %s", got)
	}
}

// 转义引号里的敏感信息同样脱敏，且不能破坏转义。
func TestMaskSensitiveJSON_StringValuesOnly(t *testing.T) {
	raw := []byte(`{"a":"mail: \"x@y.z\"","b":1380013800012,"c_13800138000":"1","d":[13800138000,"13800138000"]}`)
	got := string(maskSensitiveJSON(raw))
	want := `{"a":"mail: \"***@***\"","b":1380013800012,"c_13800138000":"1","d":[13800138000,"1**********"]}`
	if got != want {
		t.Fatalf("masked = %s\nwant     %s", got, want)
	}
	if !json.Valid([]byte(got)) {
		t.Fatal("masked output is not valid JSON")
	}

	// 没有字符串时原样返回
	plain := []byte(`[1,2,3]`)
	if !bytes.Equal(maskSensitiveJSON(plain), plain) {
		t.Fatal("JSON without strings must be returned unchanged")
	}
}

// 只有独立的 11 位数字才是手机号：嵌在更长数字串里的不算。
// 端到端测试曾发现：纳秒时间戳的文件名里有一段 17984489128，导致接口返回的视频 URL 被打上星号。
func TestMaskSensitiveJSON_OnlyStandaloneNumbers(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"phone in a sentence", "call 13800138000 now", "call 1********** now"},
		{"phone attached to CJK text", "电话13800138000，速联系", "电话1**********，速联系"},
		{"two phones", "13800138000 / 13900139000", "1********** / 1**********"},
		{"phone with punctuation", "(13800138000)", "(1**********)"},
		{"digits embedded in a longer run", "ref 1798448912891087900 end", "ref 1798448912891087900 end"},
		{"12 digit number", "138001380001", "138001380001"},
		{"digits attached to letters", "user13800138000", "user13800138000"},
		{"digits attached to underscore", "a_13800138000_b", "a_13800138000_b"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(`{"text":"` + tc.in + `"}`)
			got := string(maskSensitiveJSON(raw))
			if want := `{"text":"` + tc.want + `"}`; got != want {
				t.Fatalf("masked = %s\nwant     %s", got, want)
			}
		})
	}
}

// URL、路径、文件名、ID 这类系统生成的字符串不脱敏，否则前端拿到的是坏链接。
func TestMaskSensitiveJSON_LeavesIdentifiersAlone(t *testing.T) {
	values := []string{
		"http://localhost:8081/uploads/1_1798448912891087900_445796.mp4",
		"http://localhost:8081/uploads/avatar_13800138000.png",
		"https://cdn.example.com/a/b.jpg",
		"1_1798448912891087900_cover.jpg",
		"uploads/hls/1/hls/master.m3u8",
		"/api/v1/video/13800138000",
		"builtin:snake",
	}
	for _, v := range values {
		raw := []byte(`{"url":"` + v + `"}`)
		if got := string(maskSensitiveJSON(raw)); got != string(raw) {
			t.Fatalf("%q was altered: %s", v, got)
		}
	}

	// 邮箱出现在 URL 里也不动
	raw := []byte(`{"url":"https://example.com/users/someone@example.com"}`)
	if got := string(maskSensitiveJSON(raw)); got != string(raw) {
		t.Fatalf("URL containing an email-like segment was altered: %s", got)
	}

	// 纯文本里的邮箱和身份证仍然脱敏
	raw = []byte(`{"bio":"someone@example.com / 11010119900307123X","plain":"13800138000"}`)
	got := string(maskSensitiveJSON(raw))
	want := `{"bio":"***@*** / ******************","plain":"1**********"}`
	if got != want {
		t.Fatalf("masked = %s\nwant     %s", got, want)
	}
}
