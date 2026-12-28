package video

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/apierror"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

// 路由声明的是 /:id，详情、可见性、删除三个接口都必须能读到这个参数（原先读的是 video_id，恒返回 400）。
func newVideoHandlerRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)

	videoRepo := newMockVideoRepo()
	accountRepo := newMockAccountRepoForVideo()
	accountRepo.CreateAccount(context.Background(), &account.Account{ID: 1, Username: "owner"})
	accountRepo.CreateAccount(context.Background(), &account.Account{ID: 2, Username: "other"})
	videoRepo.CreateVideo(context.Background(), &Video{
		ID: 7, AccountID: 1, Title: "clip", VideoPath: "v.mp4", CoverPath: "c.jpg", Visibility: VisibilityPublic,
	})

	// 上传服务指向临时目录，删除视频时会去清理文件
	uploadService := &UploadService{uploadDir: t.TempDir(), baseURL: "http://test"}
	h := NewVideoHandler(NewVideoService(videoRepo, accountRepo, uploadService, "http://test", nil))

	r := gin.New()
	// 用请求头模拟已登录的用户；真实环境里由 AuthMiddleware 设置
	r.Use(func(c *gin.Context) {
		if raw := c.GetHeader("X-Account"); raw != "" {
			if id, err := strconv.ParseUint(raw, 10, 64); err == nil {
				c.Set("accountID", uint(id))
			}
		}
		c.Next()
	})
	api := r.Group("/api/v1/video")
	api.GET("/:id", h.GetVideo)
	api.PATCH("/:id/visibility", h.UpdateVisibility)
	api.DELETE("/:id", h.DeleteVideo)
	return r
}

func do(r *gin.Engine, method, path, account, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if account != "" {
		req.Header.Set("X-Account", account)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestVideoHandler_RoutesReadTheIDParam(t *testing.T) {
	r := newVideoHandlerRouter(t)

	w := do(r, http.MethodGet, "/api/v1/video/7", "", "")
	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var detail GetVideoResponse
	assert.NoError(t, json.Unmarshal(w.Body.Bytes(), &detail))
	assert.Equal(t, uint(7), detail.ID)

	w = do(r, http.MethodPatch, "/api/v1/video/7/visibility", "1", `{"visibility":"private"}`)
	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())

	w = do(r, http.MethodDelete, "/api/v1/video/7", "1", "")
	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
}

// 删除别人的视频是权限问题：403。
func TestVideoHandler_DeleteByNonOwnerIsForbidden(t *testing.T) {
	r := newVideoHandlerRouter(t)

	w := do(r, http.MethodDelete, "/api/v1/video/7", "2", "")
	assert.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), apierror.ErrAccessDenied.Error())
}

func TestValidateUploadParams(t *testing.T) {
	cases := []struct {
		name    string
		title   string
		desc    string
		tags    string
		wantErr error
	}{
		{"valid", "a clip", "some words", "travel,food", nil},
		{"blank title", "   ", "", "", apierror.ErrTitleRequired},
		{"title too long", strings.Repeat("字", maxTitleLength+1), "", "", apierror.ErrContentTooLong},
		{"description too long", "a clip", strings.Repeat("字", maxDescriptionLength+1), "", apierror.ErrContentTooLong},
		{"tags too long", "a clip", "", strings.Repeat("a", maxTagsLength+1), apierror.ErrContentTooLong},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateUploadParams(tc.title, tc.desc, tc.tags)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("validateUploadParams() err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}
