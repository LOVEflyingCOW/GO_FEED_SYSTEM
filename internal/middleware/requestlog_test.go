package middleware

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// 访问日志是一条 JSON，带方法、路径、状态码、耗时和 trace_id；查询串不记录。
func TestRequestLogger(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	r := gin.New()
	r.Use(TraceIDMiddleware())
	r.Use(RequestLogger())
	r.GET("/api/v1/feed", func(c *gin.Context) { c.String(http.StatusCreated, "ok") })
	r.GET("/boom", func(c *gin.Context) { c.String(http.StatusInternalServerError, "err") })

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/feed?limit=5&keyword=secret-word", nil)
	req.Header.Set("X-Trace-ID", "trace-123")
	r.ServeHTTP(w, req)

	var line map[string]interface{}
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("access log is not JSON: %v (%q)", err, buf.String())
	}
	if line["msg"] != "request" || line["method"] != "GET" || line["path"] != "/api/v1/feed" {
		t.Fatalf("unexpected record: %v", line)
	}
	if line["status"] != float64(http.StatusCreated) || line["trace_id"] != "trace-123" {
		t.Fatalf("status/trace: %v", line)
	}
	if _, ok := line["duration_ms"]; !ok {
		t.Fatalf("duration_ms missing: %v", line)
	}
	if bytes.Contains(buf.Bytes(), []byte("secret-word")) {
		t.Fatal("query string must not be logged")
	}

	buf.Reset()
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/boom", nil))
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("access log is not JSON: %v", err)
	}
	if line["level"] != "ERROR" {
		t.Fatalf("5xx should be logged at error level, got %v", line["level"])
	}
}
