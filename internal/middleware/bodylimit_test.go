package middleware

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// readBody 模拟 handler 读取请求体，返回读到的字节数和错误
func readBody(c *gin.Context) (int, error) {
	data, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return len(data), err
	}
	c.String(http.StatusOK, "ok")
	return len(data), nil
}

func bodyRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	// 与 main.go 一致：全局默认 1KB（测试里调小），上传路由放宽到 64KB
	r.Use(LimitBody(1 << 10))
	r.POST("/plain", func(c *gin.Context) {
		if _, err := readBody(c); err != nil {
			c.Status(http.StatusBadRequest)
			c.Abort()
		}
	})
	r.POST("/upload", LimitBody(64<<10), func(c *gin.Context) {
		if _, err := readBody(c); err != nil {
			c.Status(http.StatusBadRequest)
			c.Abort()
		}
	})
	return r
}

func post(r *gin.Engine, path string, size int) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, bytes.NewReader(bytes.Repeat([]byte("a"), size))))
	return w
}

func TestLimitBody_GlobalDefaultApplies(t *testing.T) {
	r := bodyRouter(t)
	if w := post(r, "/plain", 512); w.Code != http.StatusOK {
		t.Fatalf("512 bytes: status = %d, want 200", w.Code)
	}
	if w := post(r, "/plain", 2048); w.Code != http.StatusBadRequest {
		t.Fatalf("2KB: status = %d, want 400", w.Code)
	}
}

// 路由上的上限必须覆盖全局默认值，而不是叠加：上传路由能收到超过默认上限的请求体。
func TestLimitBody_RouteLimitOverridesGlobal(t *testing.T) {
	r := bodyRouter(t)
	if w := post(r, "/upload", 32<<10); w.Code != http.StatusOK {
		t.Fatalf("32KB upload: status = %d, want 200", w.Code)
	}
	if w := post(r, "/upload", 128<<10); w.Code != http.StatusBadRequest {
		t.Fatalf("128KB upload: status = %d, want 400", w.Code)
	}
}

// 超限时的错误要能被 IsBodyTooLarge 识别，handler 才能返回“文件过大”而不是笼统的参数错误。
func TestIsBodyTooLarge(t *testing.T) {
	r := gin.New()
	var readErr error
	r.POST("/x", LimitBody(8), func(c *gin.Context) {
		_, readErr = readBody(c)
		c.Status(http.StatusOK)
	})
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/x", strings.NewReader("this is longer than eight bytes")))
	if readErr == nil {
		t.Fatal("expected a read error for an oversized body")
	}
	if !IsBodyTooLarge(readErr) {
		t.Fatalf("IsBodyTooLarge(%v) = false, want true", readErr)
	}
	if IsBodyTooLarge(errors.New("some other error")) {
		t.Fatal("IsBodyTooLarge() = true for an unrelated error")
	}
}
