package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// 请求经过中间件后 /metrics 里能看到按路由模板和状态码统计的计数。
func TestMiddlewareAndHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Middleware())
	r.Use(Recovery())
	r.GET("/api/v1/video/:id", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	r.GET("/panic", func(c *gin.Context) { panic("boom") })
	r.GET("/metrics", Handler())

	for i := 0; i < 3; i++ {
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/video/7", nil))
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Type"), "text/plain") {
		t.Fatalf("metrics endpoint: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	if !strings.Contains(body, `http_requests_total{method="GET",route="/api/v1/video/:id",status="200"} 3`) {
		t.Fatalf("counter line missing:\n%s", body)
	}
	if !strings.Contains(body, "go_goroutines") {
		t.Fatal("go runtime metrics missing")
	}
}

// panic 被接住：返回 500 JSON，不泄露堆栈，panic 计数加一。
func TestRecovery(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Recovery())
	r.GET("/panic", func(c *gin.Context) { panic("sensitive detail") })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/panic", nil))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", w.Code)
	}
	if strings.Contains(w.Body.String(), "sensitive detail") || !strings.Contains(w.Body.String(), "INTERNAL_SERVER_ERROR") {
		t.Fatalf("body = %s", w.Body.String())
	}
}

func TestQueueDepth(t *testing.T) {
	QueueDepth("test_queue_zc", func() int { return 42 })
	r := gin.New()
	r.GET("/metrics", Handler())
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if !strings.Contains(w.Body.String(), `mq_queue_depth{queue="test_queue_zc"} 42`) {
		t.Fatalf("queue depth missing:\n%s", w.Body.String())
	}
}
