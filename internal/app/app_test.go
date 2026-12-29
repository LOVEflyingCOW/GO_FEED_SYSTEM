package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"feedsystem_video_go/internal/app"
	"feedsystem_video_go/internal/auth"
	"feedsystem_video_go/internal/config"
	"feedsystem_video_go/internal/db"
	"feedsystem_video_go/internal/pkg/testhelper"
	"feedsystem_video_go/internal/video"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 整个应用跑在 sqlite 上：Redis、RabbitMQ、ES、AI 都不启用，相关能力退化为同步 / 进程内实现。
// 这里验证的是路由、中间件、Handler、Service 到仓库的整条链路，每个端点覆盖适用的状态码。
type harness struct {
	t      *testing.T
	app    *app.App
	db     *testhelper.TestDB
	server *httptest.Server
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	gin.SetMode(gin.TestMode)
	_ = auth.SetJWTSecret("app-route-tests-secret-0123456789abcdef")
	tdb := testhelper.NewTestDB()
	t.Cleanup(tdb.Cleanup)
	require.NoError(t, tdb.DB.AutoMigrate(db.Models()...))

	cfg := config.DefaultLocalConfig()
	cfg.JWT.Secret = "app-route-tests-secret-0123456789abcdef"
	cfg.Storage.UploadDir = t.TempDir()
	cfg.Storage.BaseURL = "http://localhost"
	cfg.Media.Enabled = false
	cfg.AI.Enabled = false
	cfg.CORS.AllowOrigins = []string{"http://localhost:3000"}

	application, err := app.New(cfg, app.Deps{DB: tdb.DB})
	require.NoError(t, err)
	t.Cleanup(application.Shutdown)

	server := httptest.NewServer(application.Engine)
	t.Cleanup(server.Close)
	return &harness{t: t, app: application, db: tdb, server: server}
}

type response struct {
	status int
	// body 是响应为一个 JSON 对象时的字段；顶层是数组时为空，改读 json
	body   map[string]interface{}
	json   interface{}
	raw    string
	header http.Header
}

func (h *harness) do(method, path, token string, body interface{}) response {
	h.t.Helper()
	var reader io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		reader = strings.NewReader(b)
	case []byte:
		reader = bytes.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		require.NoError(h.t, err)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, h.server.URL+path, reader)
	require.NoError(h.t, err)
	if body != nil {
		if _, ok := body.(multipart.Form); !ok {
			req.Header.Set("Content-Type", "application/json")
		}
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := h.server.Client().Do(req)
	require.NoError(h.t, err)
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	require.NoError(h.t, err)
	out := response{status: res.StatusCode, raw: string(raw), header: res.Header}
	_ = json.Unmarshal(raw, &out.json)
	if m, ok := out.json.(map[string]interface{}); ok {
		out.body = m
	}
	return out
}

func (h *harness) register(username string) (string, uint) {
	h.t.Helper()
	res := h.do("POST", "/api/v1/account/register", "", map[string]string{"username": username, "password": "password123"})
	require.Contains(h.t, []int{200, 201}, res.status, res.raw)
	token, id := h.login(username)
	return token, id
}

func (h *harness) login(username string) (string, uint) {
	h.t.Helper()
	res := h.do("POST", "/api/v1/account/login", "", map[string]string{"username": username, "password": "password123"})
	require.Equal(h.t, 200, res.status, res.raw)
	token, _ := res.body["token"].(string)
	require.NotEmpty(h.t, token)
	accountID := uint(res.body["account_id"].(float64))
	return token, accountID
}

// ffmpegAvailable：上传视频要靠 ffprobe / ffmpeg 抽封面，没有装的环境里改为直接写一条视频记录。
var ffmpegAvailable = func() bool {
	_, err := exec.LookPath("ffmpeg")
	return err == nil
}()

func (h *harness) seedVideo(token string) uint {
	h.t.Helper()
	if !ffmpegAvailable {
		return h.seedVideoRow(token)
	}
	sample, err := os.ReadFile("testdata/sample.mp4")
	require.NoError(h.t, err)

	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	require.NoError(h.t, writer.WriteField("title", "route test video"))
	file, err := writer.CreateFormFile("video", "clip.mp4")
	require.NoError(h.t, err)
	_, err = file.Write(sample)
	require.NoError(h.t, err)
	require.NoError(h.t, writer.Close())

	req, err := http.NewRequest("POST", h.server.URL+"/api/v1/video/upload", &buf)
	require.NoError(h.t, err)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := h.server.Client().Do(req)
	require.NoError(h.t, err)
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	require.NoError(h.t, err)
	require.Equal(h.t, 200, res.StatusCode, string(raw))
	var body struct {
		ID uint `json:"video_id"`
	}
	require.NoError(h.t, json.Unmarshal(raw, &body), string(raw))
	require.NotZero(h.t, body.ID)
	return body.ID
}

// ---- 探针与中间件 ----

func TestHealthEndpoints(t *testing.T) {
	h := newHarness(t)
	live := h.do("GET", "/healthz", "", nil)
	assert.Equal(t, 200, live.status)
	assert.Equal(t, "ok", live.body["status"])

	ready := h.do("GET", "/readyz", "", nil)
	assert.Equal(t, 200, ready.status, ready.raw)
	checks := ready.body["checks"].(map[string]interface{})
	assert.Equal(t, "ok", checks["mysql"].(map[string]interface{})["status"])
}

func TestSecurityHeadersAndPreflight(t *testing.T) {
	h := newHarness(t)
	res := h.do("GET", "/api/v1/feed", "", nil)
	assert.Equal(t, 200, res.status)
	assert.Equal(t, "nosniff", res.header.Get("X-Content-Type-Options"))
	assert.Equal(t, "DENY", res.header.Get("X-Frame-Options"))
	assert.NotEmpty(t, res.header.Get("X-Trace-ID"))

	// 白名单来源的预检请求得到 CORS 允许头
	req, _ := http.NewRequest("OPTIONS", h.server.URL+"/api/v1/feed", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	req.Header.Set("Access-Control-Request-Method", "GET")
	res2, err := h.server.Client().Do(req)
	require.NoError(t, err)
	res2.Body.Close()
	assert.Equal(t, 204, res2.StatusCode)
	assert.Equal(t, "http://localhost:3000", res2.Header.Get("Access-Control-Allow-Origin"))
}

// ---- 账号 ----

func TestAccountRoutes(t *testing.T) {
	h := newHarness(t)

	invalid := h.do("POST", "/api/v1/account/register", "", map[string]string{"username": "ab", "password": "password123"})
	assert.Equal(t, 400, invalid.status, invalid.raw)
	assert.Equal(t, "USERNAME_INVALID", invalid.body["code"])

	wrong := h.do("POST", "/api/v1/account/login", "", map[string]string{"username": "nobody", "password": "password123"})
	assert.Equal(t, 401, wrong.status)
	assert.Contains(t, wrong.raw, "INVALID_CREDENTIALS")

	token, id := h.register("alice")
	bobToken, _ := h.register("bob")
	dup := h.do("POST", "/api/v1/account/register", "", map[string]string{"username": "alice", "password": "password123"})
	assert.Equal(t, 409, dup.status, dup.raw)
	assert.Equal(t, "USERNAME_TAKEN", dup.body["code"])

	assert.Equal(t, 401, h.do("GET", fmt.Sprintf("/api/v1/account/%d", id), "", nil).status)
	me := h.do("GET", fmt.Sprintf("/api/v1/account/%d", id), token, nil)
	assert.Equal(t, 200, me.status, me.raw)
	assert.Equal(t, "alice", me.body["username"])
	assert.Equal(t, 404, h.do("GET", "/api/v1/account/9999", token, nil).status)
	assert.Equal(t, 400, h.do("GET", "/api/v1/account/abc", token, nil).status)

	assert.Equal(t, 401, h.do("PUT", "/api/v1/account/rename", "", map[string]string{"new_username": "alice2"}).status)
	renamed := h.do("PUT", "/api/v1/account/rename", token, map[string]string{"new_username": "alice2"})
	assert.Equal(t, 200, renamed.status, renamed.raw)
	// 用户名写进了 JWT，改名后服务端换发新 token，旧 token 随即失效
	newToken, _ := renamed.body["token"].(string)
	require.NotEmpty(h.t, newToken)
	assert.Equal(h.t, 401, h.do("GET", fmt.Sprintf("/api/v1/account/%d", id), token, nil).status)
	// 重新登录会换发整套 token：单账号同一时间只有一处登录有效
	token, _ = h.login("alice2")
	assert.Equal(h.t, 401, h.do("GET", fmt.Sprintf("/api/v1/account/%d", id), newToken, nil).status, "token from before the re-login is superseded")

	// 修改密码必须带旧密码；改完之后所有旧 token 立刻失效，需要重新登录
	badOld := h.do("PUT", "/api/v1/account/password", bobToken, map[string]string{"old_password": "wrong", "new_password": "newpassword1"})
	assert.Equal(t, 400, badOld.status, badOld.raw)
	changed := h.do("PUT", "/api/v1/account/password", bobToken, map[string]string{"old_password": "password123", "new_password": "newpassword1"})
	assert.Equal(t, 200, changed.status, changed.raw)
	assert.Equal(t, 401, h.do("GET", fmt.Sprintf("/api/v1/account/%d", id), bobToken, nil).status, "old access token must stop working")
	assert.Equal(t, 401, h.do("POST", "/api/v1/account/login", "", map[string]string{"username": "bob", "password": "password123"}).status)
	h.login2("bob", "newpassword1")

	// 登出后旧 token 失效
	loggedOut := h.do("POST", "/api/v1/account/logout", token, nil)
	assert.Equal(t, 200, loggedOut.status)
	assert.Equal(t, 401, h.do("GET", fmt.Sprintf("/api/v1/account/%d", id), token, nil).status)

	// 刷新 token：乱写的 refresh token 拒绝
	assert.Equal(t, 401, h.do("POST", "/api/v1/account/refresh", "", map[string]string{"refresh_token": "garbage"}).status)
}

func (h *harness) login2(username, password string) string {
	h.t.Helper()
	res := h.do("POST", "/api/v1/account/login", "", map[string]string{"username": username, "password": password})
	require.Equal(h.t, 200, res.status, res.raw)
	token, _ := res.body["token"].(string)
	return token
}

// ---- Feed ----

func TestFeedRoutes(t *testing.T) {
	h := newHarness(t)
	token, _ := h.register("author")
	videoID := h.seedVideo(token)

	for _, path := range []string{"/api/v1/feed?limit=5", "/api/v1/feed/?limit=5", "/api/v1/feed/hot", "/api/v1/feed/tag/x", "/api/v1/feed/search?keyword=route"} {
		res := h.do("GET", path, "", nil)
		assert.Equal(t, 200, res.status, path+" "+res.raw)
		assert.Contains(t, res.raw, "\"items\"", path)
	}
	latest := h.do("GET", "/api/v1/feed?limit=5", token, nil)
	assert.Equal(t, 200, latest.status)
	items := latest.body["items"].([]interface{})
	require.Len(t, items, 1)
	item := items[0].(map[string]interface{})
	assert.Equal(t, float64(videoID), item["video_id"])
	assert.Contains(t, res2json(t, item), "\"is_following\":false", "logged-in viewer gets follow state")

	assert.Equal(t, 401, h.do("GET", "/api/v1/feed/following", "", nil).status)
	assert.Equal(t, 200, h.do("GET", "/api/v1/feed/following", token, nil).status)
	assert.Equal(t, 400, h.do("GET", "/api/v1/feed/search", "", nil).status, "keyword is required")
	assert.Equal(t, 400, h.do("GET", "/api/v1/feed?cursor=v1_badcursor", "", nil).status, "corrupt cursor")
	assert.Equal(t, 400, h.do("GET", "/api/v1/feed/search?keyword=a&cursor=v1_badcursor", "", nil).status, "keyset cursor on search")
}

func res2json(t *testing.T, v interface{}) string {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return string(raw)
}

// ---- 视频 ----

func TestVideoRoutes(t *testing.T) {
	h := newHarness(t)
	token, _ := h.register("author")
	other, _ := h.register("other")

	assert.Equal(t, 400, h.do("GET", "/api/v1/video/abc", "", nil).status)
	assert.Equal(t, 404, h.do("GET", "/api/v1/video/9999", "", nil).status)
	assert.Equal(t, 401, h.do("POST", "/api/v1/video/upload", "", map[string]string{"title": "x"}).status)
	assert.Equal(t, 400, h.do("POST", "/api/v1/video/upload", token, map[string]string{"title": "no file"}).status)

	videoID := h.seedVideo(token)
	detail := h.do("GET", fmt.Sprintf("/api/v1/video/%d", videoID), "", nil)
	assert.Equal(t, 200, detail.status, detail.raw)

	view := h.do("POST", fmt.Sprintf("/api/v1/video/%d/view", videoID), "", nil)
	assert.Equal(t, 200, view.status)
	assert.Equal(t, true, view.body["counted"])
	again := h.do("POST", fmt.Sprintf("/api/v1/video/%d/view", videoID), "", nil)
	assert.Equal(t, false, again.body["counted"], "same viewer within the window is not counted twice")
	assert.Equal(t, 404, h.do("POST", "/api/v1/video/9999/view", "", nil).status)

	// 非作者不能删；作者能删；删完 404
	assert.Equal(t, 403, h.do("DELETE", fmt.Sprintf("/api/v1/video/%d", videoID), other, nil).status)
	assert.Equal(t, 401, h.do("DELETE", fmt.Sprintf("/api/v1/video/%d", videoID), "", nil).status)
	assert.Equal(t, 200, h.do("DELETE", fmt.Sprintf("/api/v1/video/%d", videoID), token, nil).status)
	assert.Equal(t, 404, h.do("GET", fmt.Sprintf("/api/v1/video/%d", videoID), "", nil).status)
	assert.Equal(t, 404, h.do("DELETE", "/api/v1/video/9999", token, nil).status)

	// 修改可见性：非法值 400
	videoID2 := h.seedVideo(token)
	assert.Equal(t, 400, h.do("PATCH", fmt.Sprintf("/api/v1/video/%d/visibility", videoID2), token, map[string]string{"visibility": "secret"}).status)
}

// ---- 点赞 ----

func TestLikeRoutes(t *testing.T) {
	h := newHarness(t)
	token, _ := h.register("author")
	videoID := h.seedVideo(token)
	other, _ := h.register("fan")

	assert.Equal(t, 401, h.do("POST", fmt.Sprintf("/api/v1/like/%d", videoID), "", nil).status)
	assert.Equal(t, 404, h.do("POST", "/api/v1/like/9999", other, nil).status)
	assert.Equal(t, 400, h.do("POST", "/api/v1/like/abc", other, nil).status)

	liked := h.do("POST", fmt.Sprintf("/api/v1/like/%d", videoID), other, nil)
	assert.Equal(t, 200, liked.status, liked.raw)
	assert.Equal(t, true, liked.body["is_liked"])

	status := h.do("GET", fmt.Sprintf("/api/v1/like/%d", videoID), other, nil)
	assert.Equal(t, 200, status.status, status.raw)
	assert.Equal(t, true, status.body["is_liked"])

	unliked := h.do("DELETE", fmt.Sprintf("/api/v1/like/%d", videoID), other, nil)
	assert.Equal(t, 200, unliked.status, unliked.raw)
	assert.Equal(t, false, unliked.body["is_liked"])
	assert.Equal(t, 404, h.do("DELETE", fmt.Sprintf("/api/v1/like/%d", videoID), other, nil).status, "unliking something not liked")
	list := h.do("GET", "/api/v1/like/list", other, nil)
	assert.Equal(t, 200, list.status)
	assert.Equal(t, 401, h.do("GET", "/api/v1/like/list", "", nil).status)
}

// ---- 评论 ----

func TestCommentRoutes(t *testing.T) {
	h := newHarness(t)
	token, _ := h.register("author")
	other, _ := h.register("other")
	videoID := h.seedVideo(token)

	assert.Equal(t, 401, h.do("POST", fmt.Sprintf("/api/v1/comment/%d", videoID), "", map[string]string{"content": "hi"}).status)
	assert.Equal(t, 400, h.do("POST", fmt.Sprintf("/api/v1/comment/%d", videoID), token, map[string]string{"content": "   "}).status)
	assert.Equal(t, 404, h.do("POST", "/api/v1/comment/9999", token, map[string]string{"content": "hi"}).status)

	created := h.do("POST", fmt.Sprintf("/api/v1/comment/%d", videoID), other, map[string]string{"content": "nice video"})
	assert.Equal(t, 200, created.status, created.raw)
	commentID := uint(created.body["id"].(float64))

	reply := h.do("POST", fmt.Sprintf("/api/v1/comment/%d", videoID), token, map[string]interface{}{"content": "thanks", "reply_to": commentID})
	assert.Equal(t, 200, reply.status, reply.raw)
	badReply := h.do("POST", fmt.Sprintf("/api/v1/comment/%d", videoID), token, map[string]interface{}{"content": "x", "reply_to": 9999})
	assert.Equal(t, 404, badReply.status)

	list := h.do("GET", fmt.Sprintf("/api/v1/comment/%d/list?page=1&limit=10", videoID), "", nil)
	assert.Equal(t, 200, list.status)
	assert.Equal(t, float64(2), list.body["total"])

	assert.Equal(t, 403, h.do("DELETE", fmt.Sprintf("/api/v1/comment/%d", commentID), token, nil).status, "only the author can delete")
	assert.Equal(t, 401, h.do("DELETE", fmt.Sprintf("/api/v1/comment/%d", commentID), "", nil).status)
	assert.Equal(t, 200, h.do("DELETE", fmt.Sprintf("/api/v1/comment/%d", commentID), other, nil).status)
	assert.Equal(t, 404, h.do("DELETE", fmt.Sprintf("/api/v1/comment/%d", commentID), other, nil).status)

	// 删掉根评论后回复也一并消失，计数归零
	after := h.do("GET", fmt.Sprintf("/api/v1/comment/%d/list", videoID), "", nil)
	assert.Equal(t, float64(0), after.body["total"])
	detail := h.do("GET", fmt.Sprintf("/api/v1/video/%d", videoID), "", nil)
	assert.Equal(t, float64(0), detail.body["comment_count"])
}

// ---- 社交 ----

func TestSocialRoutes(t *testing.T) {
	h := newHarness(t)
	alice, aliceID := h.register("alice")
	bob, bobID := h.register("bob")
	videoID := h.seedVideo(alice)
	_ = h.do("POST", fmt.Sprintf("/api/v1/like/%d", videoID), bob, nil)

	assert.Equal(t, 401, h.do("POST", fmt.Sprintf("/api/v1/social/follow/%d", aliceID), "", nil).status)
	assert.Equal(t, 400, h.do("POST", fmt.Sprintf("/api/v1/social/follow/%d", aliceID), alice, nil).status, "cannot follow yourself")
	assert.Equal(t, 404, h.do("POST", "/api/v1/social/follow/9999", bob, nil).status)
	assert.Equal(t, 200, h.do("POST", fmt.Sprintf("/api/v1/social/follow/%d", aliceID), bob, nil).status)

	profile := h.do("GET", fmt.Sprintf("/api/v1/social/profile/%d", aliceID), bob, nil)
	assert.Equal(t, 200, profile.status, profile.raw)
	assert.Equal(t, true, profile.body["is_followed"])
	assert.Equal(t, float64(1), profile.body["video_count"], "profile shows real video count")
	assert.Equal(t, float64(1), profile.body["like_count"], "profile shows real like count")
	assert.Equal(t, float64(1), profile.body["follower_count"])
	anonProfile := h.do("GET", fmt.Sprintf("/api/v1/social/profile/%d", aliceID), "", nil)
	assert.Equal(t, false, anonProfile.body["is_followed"])
	assert.Equal(t, 404, h.do("GET", "/api/v1/social/profile/9999", "", nil).status)

	followers := h.do("GET", fmt.Sprintf("/api/v1/social/followers/%d", aliceID), "", nil)
	assert.Equal(t, 200, followers.status)
	assert.Len(t, followers.body["followers"], 1)
	following := h.do("GET", fmt.Sprintf("/api/v1/social/following/%d", bobID), "", nil)
	assert.Len(t, following.body["following"], 1)

	// 关注流能看到被关注者的视频，is_following 为 true
	feed := h.do("GET", "/api/v1/feed/following", bob, nil)
	assert.Equal(t, 200, feed.status)
	assert.Len(t, feed.body["items"], 1)
	assert.Equal(t, true, feed.body["items"].([]interface{})[0].(map[string]interface{})["is_following"])

	assert.Equal(t, 404, h.do("DELETE", fmt.Sprintf("/api/v1/social/unfollow/%d", aliceID), alice, nil).status, "not following")
	assert.Equal(t, 200, h.do("DELETE", fmt.Sprintf("/api/v1/social/unfollow/%d", aliceID), bob, nil).status)
	assert.Equal(t, float64(0), h.do("GET", fmt.Sprintf("/api/v1/social/profile/%d", aliceID), "", nil).body["follower_count"])
}

// ---- 私信 ----

func TestMessageRoutes(t *testing.T) {
	h := newHarness(t)
	alice, aliceID := h.register("alice")
	bob, bobID := h.register("bob")

	assert.Equal(t, 401, h.do("POST", "/api/v1/message/send", "", map[string]interface{}{"receiver_id": bobID, "content": "hi"}).status)
	assert.Equal(t, 400, h.do("POST", "/api/v1/message/send", alice, map[string]interface{}{"receiver_id": aliceID, "content": "hi"}).status, "cannot message yourself")
	assert.Equal(t, 404, h.do("POST", "/api/v1/message/send", alice, map[string]interface{}{"receiver_id": 9999, "content": "hi"}).status)
	assert.Equal(t, 400, h.do("POST", "/api/v1/message/send", alice, map[string]interface{}{"receiver_id": bobID, "content": ""}).status)

	assert.Equal(t, 200, h.do("POST", "/api/v1/message/send", alice, map[string]interface{}{"receiver_id": bobID, "content": "hello bob"}).status)
	conversations := h.do("GET", "/api/v1/message/conversations", bob, nil)
	assert.Equal(t, 200, conversations.status)
	convs, ok := conversations.json.([]interface{})
	require.True(t, ok, conversations.raw)
	assert.Len(t, convs, 1)
	assert.Equal(t, float64(1), convs[0].(map[string]interface{})["unread_count"])

	messages := h.do("GET", fmt.Sprintf("/api/v1/message/%d", aliceID), bob, nil)
	assert.Equal(t, 200, messages.status)
	assert.Len(t, messages.body["messages"], 1)
	assert.Equal(t, 401, h.do("GET", "/api/v1/message/conversations", "", nil).status)
}

// ---- 搜索 ----

func TestSearchRoutes(t *testing.T) {
	h := newHarness(t)
	token, _ := h.register("alice")

	assert.Equal(t, 200, h.do("POST", "/api/v1/search/record", token, map[string]string{"keyword": "golang"}).status)
	assert.Equal(t, 200, h.do("POST", "/api/v1/search/record", token, map[string]string{"keyword": "golang"}).status)
	assert.Equal(t, 200, h.do("POST", "/api/v1/search/record", token, map[string]string{"keyword": "vue"}).status)
	history := h.do("GET", "/api/v1/search/history", token, nil)
	assert.Equal(t, 200, history.status)
	assert.Equal(t, []interface{}{"vue", "golang"}, history.body["history"], "one entry per keyword, most recent first")

	assert.Equal(t, 200, h.do("GET", "/api/v1/search/hot", "", nil).status)
	assert.Equal(t, 200, h.do("GET", "/api/v1/search/suggest?keyword=go", "", nil).status)
	assert.Equal(t, 200, h.do("DELETE", "/api/v1/search/history", token, nil).status)
	assert.Empty(t, h.do("GET", "/api/v1/search/history", token, nil).body["history"])

	// 用户名搜索里的通配符按字面匹配
	h.register("wild_card")
	users, ok := h.do("GET", "/api/v1/account/search?keyword=%25", "", nil).json.([]interface{})
	require.True(t, ok)
	assert.Len(t, users, 0, "percent sign is literal")
	users, ok = h.do("GET", "/api/v1/account/search?keyword=wild_card", "", nil).json.([]interface{})
	require.True(t, ok)
	assert.Len(t, users, 1)
	users, ok = h.do("GET", "/api/v1/account/search?keyword=wildXcard", "", nil).json.([]interface{})
	require.True(t, ok)
	assert.Len(t, users, 0, "underscore is literal")
}

// ---- 需要登录与管理员权限的路由 ----

func TestAuthGuards(t *testing.T) {
	h := newHarness(t)
	protected := []struct{ method, path string }{
		{"POST", "/api/v1/video/upload"},
		{"GET", "/api/v1/message/conversations"},
		{"GET", "/api/v1/like/list"},
		{"POST", "/api/v1/social/follow/1"},
		{"POST", "/api/v1/message/send"},
		{"GET", "/api/v1/mall/my/orders"},
	}
	for _, r := range protected {
		res := h.do(r.method, r.path, "", nil)
		assert.Equal(t, 401, res.status, r.method+" "+r.path)
		assert.Equal(t, "UNAUTHORIZED", res.body["code"], r.path)
	}

	// 伪造 token
	res := h.do("GET", "/api/v1/message/conversations", "not.a.jwt", nil)
	assert.Equal(t, 401, res.status)
	assert.Equal(t, "INVALID_TOKEN", res.body["code"])

	// 普通用户访问管理接口
	token, _ := h.register("alice")
	admin := h.do("GET", "/api/v1/moderation/admin/reports", token, nil)
	assert.Equal(t, 403, admin.status)
}

// 请求体超过上限（默认 1MB）被拒绝，不会把整个请求读进内存。
func TestBodyLimit(t *testing.T) {
	h := newHarness(t)
	big := strings.Repeat("a", 2<<20)
	res := h.do("POST", "/api/v1/account/register", "", map[string]string{"username": "alice", "password": big})
	assert.Equal(t, 413, res.status)
}

// 静态文件只提供上传目录里的媒体文件，目录穿越和网页文件都拿不到。
func TestUploadsStaticRoutes(t *testing.T) {
	h := newHarness(t)
	res := h.do("GET", "/uploads/../go.mod", "", nil)
	assert.Contains(t, []int{400, 404}, res.status)
	assert.Equal(t, 404, h.do("GET", "/uploads/does-not-exist.mp4", "", nil).status)
}

// 登录接口按 IP 限流：超过阈值返回 429 并带 Retry-After。
func TestLoginRateLimit(t *testing.T) {
	h := newHarness(t)
	for i := 0; i < 25; i++ {
		res := h.do("POST", "/api/v1/account/login", "", map[string]string{"username": "alice", "password": "password123"})
		if res.status == 429 {
			assert.NotEmpty(t, res.header.Get("Retry-After"))
			return
		}
	}
	t.Fatal("expected the login endpoint to be rate limited")
}

// 资料修改与头像上传：头像按真实内容校验，改过的资料能立刻读回来。
func TestAccountProfileRoutes(t *testing.T) {
	h := newHarness(t)
	token, id := h.register("alice")

	assert.Equal(t, 400, h.do("PUT", "/api/v1/account/profile", token, map[string]string{"username": "ab"}).status)
	assert.Equal(t, 400, h.do("PUT", "/api/v1/account/profile", token, map[string]string{}).status, "nothing to update")
	updated := h.do("PUT", "/api/v1/account/profile", token, map[string]string{"bio": "hello there"})
	require.Equal(t, 200, updated.status, updated.raw)

	// 一张 2x2 的合法 PNG
	var pngBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	require.NoError(t, png.Encode(&pngBuf, img))

	avatar := func(content []byte, name string) response {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		part, err := w.CreateFormFile("avatar", name)
		require.NoError(t, err)
		_, err = part.Write(content)
		require.NoError(t, err)
		require.NoError(t, w.Close())
		req, err := http.NewRequest("POST", h.server.URL+"/api/v1/account/avatar", &body)
		require.NoError(t, err)
		req.Header.Set("Content-Type", w.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := h.server.Client().Do(req)
		require.NoError(t, err)
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		out := response{status: res.StatusCode, raw: string(raw)}
		_ = json.Unmarshal(raw, &out.json)
		if m, ok := out.json.(map[string]interface{}); ok {
			out.body = m
		}
		return out
	}

	assert.Equal(t, 401, h.do("POST", "/api/v1/account/avatar", "", map[string]string{}).status)
	bad := avatar([]byte("<html>not an image</html>"), "x.png")
	assert.Equal(t, 400, bad.status, bad.raw)
	good := avatar(pngBuf.Bytes(), "avatar.png")
	require.Equal(t, 200, good.status, good.raw)
	assert.Contains(t, good.body["avatar_url"], "http://localhost/")

	me := h.do("GET", fmt.Sprintf("/api/v1/account/%d", id), token, nil)
	assert.Equal(t, "hello there", me.body["bio"])
	assert.Contains(t, me.body["avatar_url"], ".png")

	users := h.do("GET", "/api/v1/account/search?keyword=ali", "", nil)
	assert.Equal(t, 200, users.status)
	assert.Len(t, users.json, 1)
}

// 按作者列出视频、视频消息列表与已读、以及用 next_cursor 做键集翻页。
func TestVideoListMessagesAndCursorPagination(t *testing.T) {
	h := newHarness(t)
	author, authorID := h.register("author")
	other, otherID := h.register("other")

	videoID := h.seedVideo(author)
	// @someone 会给对方生成一条视频消息
	commented := h.do("POST", fmt.Sprintf("/api/v1/comment/%d", videoID), author, map[string]interface{}{"content": "look @other"})
	require.Equal(t, 200, commented.status, commented.raw)

	// 作者的视频列表与 Feed 返回的是同一条视频
	mine := h.do("GET", fmt.Sprintf("/api/v1/video/user/%d?page=1&limit=10", authorID), "", nil)
	require.Equal(t, 200, mine.status, mine.raw)
	assert.Equal(t, float64(1), mine.body["total"])
	assert.Equal(t, 400, h.do("GET", "/api/v1/video/user/abc", "", nil).status)

	inbox := h.do("GET", "/api/v1/message/video?page=1&limit=10", other, nil)
	require.Equal(t, 200, inbox.status, inbox.raw)
	messages := inbox.body["messages"].([]interface{})
	require.Len(t, messages, 1)
	assert.Equal(t, float64(1), inbox.body["unread_count"])
	messageID := uint(messages[0].(map[string]interface{})["id"].(float64))
	assert.Equal(t, 401, h.do("PUT", fmt.Sprintf("/api/v1/message/video/%d/read", messageID), "", nil).status)
	assert.Equal(t, 200, h.do("PUT", fmt.Sprintf("/api/v1/message/video/%d/read", messageID), other, nil).status)
	assert.Equal(t, float64(0), h.do("GET", "/api/v1/message/video", other, nil).body["unread_count"])

	// 键集翻页：第一页带 next_cursor，翻页期间新插入的视频不会让第二页重复
	for i := 0; i < 3; i++ {
		h.seedVideo(author)
	}
	first := h.do("GET", "/api/v1/feed?limit=2", "", nil)
	require.Equal(t, 200, first.status, first.raw)
	cursor, _ := first.body["next_cursor"].(string)
	require.NotEmpty(t, cursor)
	firstIDs := map[float64]bool{}
	for _, it := range first.body["items"].([]interface{}) {
		firstIDs[it.(map[string]interface{})["video_id"].(float64)] = true
	}

	h.seedVideo(author) // 新视频插在最前面

	second := h.do("GET", "/api/v1/feed?limit=2&cursor="+cursor, "", nil)
	require.Equal(t, 200, second.status, second.raw)
	assert.Equal(t, []float64{2, 1}, keys(second.body["items"].([]interface{})), "the new video does not shift the next page")
	assert.Len(t, second.body["items"], 2)
	for _, it := range second.body["items"].([]interface{}) {
		id := it.(map[string]interface{})["video_id"].(float64)
		assert.False(t, firstIDs[id], "video %v must not appear on both pages", id)
	}
	assert.NotEmpty(t, second.body["next_cursor"])
	// 第二页恰好填满 limit 时 has_more 仍为 true，再翻一页为空并停止
	third := h.do("GET", "/api/v1/feed?limit=2&cursor="+second.body["next_cursor"].(string), "", nil)
	assert.Len(t, third.body["items"], 0)
	assert.Equal(t, false, third.body["has_more"])
	_, hasCursor := third.body["next_cursor"]
	assert.False(t, hasCursor)
	_ = otherID
}

func keys(items []interface{}) []float64 {
	out := make([]float64, 0, len(items))
	for _, it := range items {
		out = append(out, it.(map[string]interface{})["video_id"].(float64))
	}
	return out
}

// seedVideoRow 不经过上传接口，直接写入视频记录：只在没有 ffmpeg 的环境里使用，
// 让依赖“有一条视频”的路由测试与 ffmpeg 解耦。上传接口自身的校验（401 / 400）仍然会测。
func (h *harness) seedVideoRow(token string) uint {
	h.t.Helper()
	claims, err := auth.ParseToken(strings.TrimPrefix(token, "Bearer "))
	require.NoError(h.t, err)
	row := &video.Video{
		AccountID:  claims.AccountID,
		Username:   claims.Username,
		Title:      "route test video",
		VideoPath:  "videos/route-test.mp4",
		CoverPath:  "covers/route-test.jpg",
		Tags:       "test",
		Duration:   1,
		Visibility: video.VisibilityPublic,
	}
	require.NoError(h.t, h.db.Video.CreateVideo(context.Background(), row))
	return row.ID
}
