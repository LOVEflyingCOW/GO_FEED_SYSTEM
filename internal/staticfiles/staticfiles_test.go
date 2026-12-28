package staticfiles

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// newHandler 搭好一个上传目录和挂载方式与 main.go 一致的 handler：
// 外层是 StripPrefix("/uploads/")，再往外的中间件会预先设上安全响应头。
func newHandler(t *testing.T) http.Handler {
	t.Helper()
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "1_1700000000000000000_1.mp4"), "0123456789abcdef")
	writeFile(t, filepath.Join(root, "1_1700000000000000000_cover.jpg"), "jpegdata")
	writeFile(t, filepath.Join(root, "evil.html"), "<script>alert(1)</script>")
	writeFile(t, filepath.Join(root, "evil.js"), "alert(1)")
	writeFile(t, filepath.Join(root, "tool.exe"), "MZ")
	writeFile(t, filepath.Join(root, "hls", "index.m3u8"), "#EXTM3U")
	writeFile(t, filepath.Join(root, "games", "g1", "index.html"), "<html><script src='main.js'></script></html>")
	writeFile(t, filepath.Join(root, "games", "g1", "main.js"), "console.log('hi')")
	writeFile(t, filepath.Join(root, "games", "g1", "data.json"), "{}")
	writeFile(t, filepath.Join(root, "games", "g1", "payload.exe"), "MZ")
	// 上传目录之外的文件，任何路径都不能读到
	writeFile(t, filepath.Join(filepath.Dir(root), "outside-secret.txt"), "secret")

	inner := http.StripPrefix("/uploads/", Handler(Options{
		Dir:            root,
		FrameAncestors: []string{"http://localhost:3000", " http://127.0.0.1:3000 "},
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 与全局安全头中间件一致
		w.Header().Set("X-Frame-Options", "DENY")
		inner.ServeHTTP(w, r)
	})
}

type request struct {
	method string
	target string
	header map[string]string
}

func do(h http.Handler, req request) *httptest.ResponseRecorder {
	r := httptest.NewRequest(req.method, req.target, nil)
	for k, v := range req.header {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestHandler_MediaOnlyOutsideGames(t *testing.T) {
	h := newHandler(t)

	cases := []struct {
		target        string
		wantStatus    int
		wantType      string
		wantCache     string
	}{
		{"/uploads/1_1700000000000000000_1.mp4", http.StatusOK, "video/mp4", "public, max-age=31536000, immutable"},
		{"/uploads/1_1700000000000000000_cover.jpg", http.StatusOK, "image/jpeg", "public, max-age=31536000, immutable"},
		// 播放列表会被转码流程改写，不能长缓存
		{"/uploads/hls/index.m3u8", http.StatusOK, "application/vnd.apple.mpegurl", "no-cache"},
		// 上传目录里混进的网页、脚本、可执行文件一律 404，且不回显文件内容
		{"/uploads/evil.html", http.StatusNotFound, "text/plain; charset=utf-8", ""},
		{"/uploads/evil.js", http.StatusNotFound, "text/plain; charset=utf-8", ""},
		{"/uploads/tool.exe", http.StatusNotFound, "text/plain; charset=utf-8", ""},
		{"/uploads/missing.mp4", http.StatusNotFound, "text/plain; charset=utf-8", ""},
		{"/uploads/", http.StatusNotFound, "text/plain; charset=utf-8", ""},
	}
	for _, tc := range cases {
		w := do(h, request{http.MethodGet, tc.target, nil})
		if w.Code != tc.wantStatus {
			t.Fatalf("%s: status = %d, want %d", tc.target, w.Code, tc.wantStatus)
		}
		if got := w.Header().Get("Content-Type"); got != tc.wantType {
			t.Fatalf("%s: Content-Type = %q, want %q", tc.target, got, tc.wantType)
		}
		if got := w.Header().Get("Cache-Control"); got != tc.wantCache {
			t.Fatalf("%s: Cache-Control = %q, want %q", tc.target, got, tc.wantCache)
		}
		if tc.wantStatus == http.StatusOK {
			if w.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Fatalf("%s: missing nosniff", tc.target)
			}
			if w.Header().Get("X-Frame-Options") != "DENY" {
				t.Fatalf("%s: media must keep the global anti-framing header", tc.target)
			}
			if w.Header().Get("Access-Control-Allow-Origin") != "" {
				t.Fatalf("%s: media outside games must not be CORS-readable", tc.target)
			}
		}
		if tc.wantStatus == http.StatusNotFound && strings.Contains(w.Body.String(), "alert(1)") {
			t.Fatalf("%s: rejected file content leaked", tc.target)
		}
	}
}

func TestHandler_TraversalAndMethods(t *testing.T) {
	h := newHandler(t)

	// 目录穿越：规范后仍在根目录内，目录外的文件读不到
	for _, target := range []string{
		"/uploads/../outside-secret.txt",
		"/uploads/../../outside-secret.txt",
		"/uploads/games/../../outside-secret.txt",
		"/uploads/%2e%2e/outside-secret.txt",
	} {
		w := do(h, request{http.MethodGet, target, nil})
		if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "secret") {
			t.Fatalf("%s: status = %d body = %q, want 404 without content", target, w.Code, w.Body.String())
		}
	}

	w := do(h, request{http.MethodGet, "/uploads/1_1700000000000000000_1.mp4", map[string]string{"Range": "bytes=0-3"}})
	if w.Code != http.StatusPartialContent || w.Body.String() != "0123" {
		t.Fatalf("range request: status = %d body = %q, want 206 and 0123", w.Code, w.Body.String())
	}

	w = do(h, request{http.MethodHead, "/uploads/1_1700000000000000000_1.mp4", nil})
	if w.Code != http.StatusOK || w.Body.Len() != 0 {
		t.Fatalf("HEAD: status = %d body = %q, want 200 with empty body", w.Code, w.Body.String())
	}

	w = do(h, request{http.MethodPost, "/uploads/1_1700000000000000000_1.mp4", nil})
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST: status = %d, want 405", w.Code)
	}

	w = do(h, request{http.MethodGet, "/uploads/hls/", nil})
	if w.Code != http.StatusNotFound {
		t.Fatalf("directory: status = %d, want 404", w.Code)
	}
}

// 小游戏页面可以提供，但必须在沙箱里：不给同源权限，并且只有白名单里的前端来源能嵌入。
func TestHandler_GamePagesAreSandboxed(t *testing.T) {
	h := newHandler(t)

	w := do(h, request{http.MethodGet, "/uploads/games/g1/index.html", nil})
	if w.Code != http.StatusOK {
		t.Fatalf("game page: status = %d body = %q", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Fatalf("game page Content-Type = %q", got)
	}
	csp := w.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "sandbox allow-scripts") || strings.Contains(csp, "allow-same-origin") {
		t.Fatalf("game page CSP = %q, want a sandbox without same-origin access", csp)
	}
	if !strings.Contains(csp, "frame-ancestors 'self' http://localhost:3000 http://127.0.0.1:3000") {
		t.Fatalf("game page CSP frame-ancestors wrong: %q", csp)
	}
	if got := w.Header().Get("X-Frame-Options"); got != "" {
		t.Fatalf("game page must not carry X-Frame-Options, got %q (the frontend embeds it in an iframe)", got)
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("game page must not be CORS-readable, got ACAO %q", got)
	}

	for _, asset := range []string{"/uploads/games/g1/main.js", "/uploads/games/g1/data.json"} {
		w = do(h, request{http.MethodGet, asset, nil})
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status = %d", asset, w.Code)
		}
		if got := w.Header().Get("Access-Control-Allow-Origin"); got != "*" {
			t.Fatalf("%s: ACAO = %q, want * so sandboxed pages can fetch it", asset, got)
		}
		if got := w.Header().Get("Content-Security-Policy"); got != "" {
			t.Fatalf("%s: should not carry the page sandbox CSP, got %q", asset, got)
		}
	}

	w = do(h, request{http.MethodGet, "/uploads/games/g1/payload.exe", nil})
	if w.Code != http.StatusNotFound {
		t.Fatalf("exe in games dir: status = %d, want 404", w.Code)
	}
}
