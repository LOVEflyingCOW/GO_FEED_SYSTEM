package middleware

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"feedsystem_video_go/internal/apierror"

	"github.com/gin-gonic/gin"
)

type bindTarget struct {
	Username string `json:"username" binding:"required,min=3,max=32"`
	Password string `json:"password" binding:"required,min=8"`
	Role     string `json:"role" binding:"omitempty,oneof=user admin"`
	Email    string `json:"email" binding:"omitempty,email"`
}

func paramsRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(LimitBody(1 << 10))
	r.GET("/items/:id", func(c *gin.Context) {
		id, ok := IDParam(c, "id")
		if !ok {
			return
		}
		c.JSON(http.StatusOK, gin.H{"id": id})
	})
	r.GET("/page", func(c *gin.Context) {
		page, limit := PageParams(c, 20, 100)
		c.JSON(http.StatusOK, gin.H{"page": page, "limit": limit, "cursor": Int64Query(c, "cursor", 7)})
	})
	r.POST("/bind", func(c *gin.Context) {
		var req bindTarget
		if !BindJSON(c, &req) {
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	return r
}

func do(r *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestIDParam(t *testing.T) {
	r := paramsRouter()

	if w := do(r, http.MethodGet, "/items/42", ""); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"id":42`) {
		t.Fatalf("valid id: status = %d body = %s", w.Code, w.Body.String())
	}
	for _, path := range []string{"/items/0", "/items/abc", "/items/-1", "/items/1.5", "/items/99999999999999999999"} {
		w := do(r, http.MethodGet, path, "")
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), apierror.CodeInvalidID) {
			t.Fatalf("%s: status = %d body = %s, want 400 with code %s", path, w.Code, w.Body.String(), apierror.CodeInvalidID)
		}
	}
}

func TestPageParams(t *testing.T) {
	r := paramsRouter()

	cases := []struct {
		query string
		page  int
		limit int
	}{
		{"", 1, 20},
		{"?page=3&limit=50", 3, 50},
		{"?page=0&limit=0", 1, 20},    // 越界回落到默认值
		{"?page=-2&limit=500", 1, 20}, // 负数和超限回落
		{"?page=x&limit=y", 1, 20},    // 非数字回落
		{"?cursor=abc", 1, 20},        // 游标非法时用默认值 7
	}
	for _, tc := range cases {
		w := do(r, http.MethodGet, "/page"+tc.query, "")
		body := w.Body.String()
		if w.Code != http.StatusOK || !strings.Contains(body, `"page":`+itoa(tc.page)) || !strings.Contains(body, `"limit":`+itoa(tc.limit)) {
			t.Fatalf("%s: status = %d body = %s", tc.query, w.Code, body)
		}
	}
	if w := do(r, http.MethodGet, "/page?cursor=abc", ""); !strings.Contains(w.Body.String(), `"cursor":7`) {
		t.Fatalf("invalid cursor should fall back to the default: %s", w.Body.String())
	}
	if w := do(r, http.MethodGet, "/page?cursor=123", ""); !strings.Contains(w.Body.String(), `"cursor":123`) {
		t.Fatalf("valid cursor: %s", w.Body.String())
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestBindJSON(t *testing.T) {
	r := paramsRouter()

	if w := do(r, http.MethodPost, "/bind", `{"username":"alice","password":"password123"}`); w.Code != http.StatusOK {
		t.Fatalf("valid body: status = %d body = %s", w.Code, w.Body.String())
	}

	cases := []struct {
		name string
		body string
		want string
	}{
		{"missing required", `{"password":"password123"}`, "username is required"},
		{"too short", `{"username":"ab","password":"password123"}`, "username must be at least 3"},
		{"too long", `{"username":"` + strings.Repeat("a", 33) + `","password":"password123"}`, "username must be at most 32"},
		{"not in allowed set", `{"username":"alice","password":"password123","role":"root"}`, "role must be one of user admin"},
		{"bad email", `{"username":"alice","password":"password123","email":"nope"}`, "email must be an email address"},
		{"not json", `not json at all`, "invalid request body"},
		{"truncated json", `{"username":`, "request body is required"},
		{"empty body", ``, "request body is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := do(r, http.MethodPost, "/bind", tc.body)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d body = %s, want 400", w.Code, w.Body.String())
			}
			if !strings.Contains(w.Body.String(), tc.want) || !strings.Contains(w.Body.String(), apierror.CodeValidation) {
				t.Fatalf("body = %s, want message containing %q and code %s", w.Body.String(), tc.want, apierror.CodeValidation)
			}
		})
	}

	// 超过请求体上限时返回 413 和专门的错误码，而不是笼统的 400 格式错误
	big := `{"username":"` + strings.Repeat("a", 3000) + `","password":"password123"}`
	w := do(r, http.MethodPost, "/bind", big)
	if w.Code != http.StatusRequestEntityTooLarge || !strings.Contains(w.Body.String(), "REQUEST_BODY_TOO_LARGE") {
		t.Fatalf("oversized body: status = %d body = %s", w.Code, w.Body.String())
	}
}
