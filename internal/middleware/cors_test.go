package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func newCORSTestRouter(allowOrigins []string, hits *int) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	// 与 main.go 一致：CORS 是全局中间件，路由里只注册业务方法
	r.Use(CORS(allowOrigins))
	r.POST("/api/v1/account/login", func(c *gin.Context) {
		*hits++
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	return r
}

func corsRequest(r *gin.Engine, method, path string, header map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// 白名单内的来源：预检必须成功，简单请求要带上允许头。
func TestCORS_AllowedOrigin(t *testing.T) {
	hits := 0
	r := newCORSTestRouter([]string{"http://localhost:3000/", " https://video.example.com "}, &hits)

	w := corsRequest(r, http.MethodOptions, "/api/v1/account/login", map[string]string{
		"Origin":                         "http://localhost:3000",
		"Access-Control-Request-Method":  "POST",
		"Access-Control-Request-Headers": "authorization,content-type",
	})
	if w.Code != http.StatusNoContent {
		t.Fatalf("preflight status = %d, want 204", w.Code)
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
		t.Fatalf("preflight ACAO = %q", got)
	}
	if got := w.Header().Get("Access-Control-Allow-Headers"); !containsFold(got, "Authorization") || !containsFold(got, "Content-Type") {
		t.Fatalf("preflight allow-headers = %q, want Authorization and Content-Type", got)
	}
	for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
		if got := w.Header().Get("Access-Control-Allow-Methods"); !containsFold(got, method) {
			t.Fatalf("preflight allow-methods = %q, missing %s", got, method)
		}
	}
	if hits != 0 {
		t.Fatalf("preflight must not reach the handler, hits = %d", hits)
	}

	w = corsRequest(r, http.MethodPost, "/api/v1/account/login", map[string]string{"Origin": "https://video.example.com"})
	if w.Code != http.StatusOK || hits != 1 {
		t.Fatalf("simple request status = %d hits = %d, want 200 and 1", w.Code, hits)
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "https://video.example.com" {
		t.Fatalf("ACAO = %q", got)
	}
	if w.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatal("ACAC = false, want true (requests carry the Authorization header)")
	}
	if w.Header().Get("Vary") != "Origin" {
		t.Fatalf("Vary = %q, want Origin", w.Header().Get("Vary"))
	}
}

// 白名单外的来源拿不到允许头：预检被拒绝，普通请求不回显来源。
func TestCORS_DisallowedOrigin(t *testing.T) {
	hits := 0
	r := newCORSTestRouter([]string{"http://localhost:3000"}, &hits)

	w := corsRequest(r, http.MethodOptions, "/api/v1/account/login", map[string]string{
		"Origin":                        "https://evil.example.net",
		"Access-Control-Request-Method": "POST",
	})
	if w.Code != http.StatusNoContent {
		t.Fatalf("preflight status = %d, want 204", w.Code)
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("preflight ACAO = %q, want empty", got)
	}
	if hits != 0 {
		t.Fatalf("preflight must not reach the handler, hits = %d", hits)
	}

	// 相似但不同的来源也算不在白名单
	for _, origin := range []string{"https://evil.example.net", "http://localhost:30000", "http://localhost.evil.com:3000", "null"} {
		w = corsRequest(r, http.MethodPost, "/api/v1/account/login", map[string]string{"Origin": origin})
		if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("Origin %q: ACAO = %q, want empty", origin, got)
		}
	}
}

// 不带 Origin 的同源请求不产生任何 CORS 头。
func TestCORS_NoOriginHeader(t *testing.T) {
	hits := 0
	r := newCORSTestRouter([]string{"http://localhost:3000"}, &hits)

	w := corsRequest(r, http.MethodPost, "/api/v1/account/login", nil)
	if w.Code != http.StatusOK || hits != 1 {
		t.Fatalf("status = %d hits = %d, want 200 and 1", w.Code, hits)
	}
	if w.Header().Get("Access-Control-Allow-Origin") != "" || w.Header().Get("Vary") != "" {
		t.Fatal("same-origin request without Origin must not get CORS headers")
	}
}

func TestSecureHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	newRouter := func() *gin.Engine {
		r := gin.New()
		r.Use(SecureHeaders())
		r.GET("/x", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"ok": true}) })
		return r
	}

	w := httptest.NewRecorder()
	newRouter().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
	want := map[string]string{
		"X-Content-Type-Options":  "nosniff",
		"X-Frame-Options":         "DENY",
		"Referrer-Policy":         "no-referrer",
		"Content-Security-Policy": "default-src 'none'; frame-ancestors 'none'",
	}
	for k, v := range want {
		if got := w.Header().Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	if got := w.Header().Get("Strict-Transport-Security"); got != "" {
		t.Errorf("plain HTTP must not send HSTS, got %q", got)
	}

	// 反向代理终止 TLS 时用 X-Forwarded-Proto 判断
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	w = httptest.NewRecorder()
	newRouter().ServeHTTP(w, req)
	if got := w.Header().Get("Strict-Transport-Security"); !strings.Contains(got, "max-age=") {
		t.Errorf("HSTS over proxied HTTPS = %q, want a max-age directive", got)
	}
}

// containsFold 不区分大小写地判断逗号分隔的列表里是否包含某一项
func containsFold(list, item string) bool {
	for _, part := range strings.Split(list, ",") {
		if strings.EqualFold(strings.TrimSpace(part), item) {
			return true
		}
	}
	return false
}
