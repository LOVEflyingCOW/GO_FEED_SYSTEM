package feed

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/middleware"

	"github.com/gin-gonic/gin"
)

// parseUint 解析非负整数，非法输入返回 0（等价于不过滤）。
func parseUint(raw string) uint {
	value, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return 0
	}
	return uint(value)
}

// splitTags 解析逗号分隔的标签列表，空项自动忽略。
func splitTags(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	tags := make([]string, 0, len(parts))
	for _, part := range parts {
		if tag := strings.TrimSpace(part); tag != "" {
			tags = append(tags, tag)
		}
	}
	return tags
}

// parseTime 支持 RFC3339 与 Unix 秒两种时间格式，非法输入返回 nil。
func parseTime(raw string) *time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return &t
	}
	if seconds, err := strconv.ParseInt(raw, 10, 64); err == nil {
		t := time.Unix(seconds, 0)
		return &t
	}
	return nil
}

// parseCursor 解析旧的偏移量游标：它表示已经翻过的条数，负数或非法输入都从 0 开始。
func parseCursor(raw string) int64 {
	cursor, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || cursor < 0 {
		return 0
	}
	return cursor
}

// applyCursor 解析 cursor 参数并写进 req。带 v1_ 前缀的是键集游标（推荐），纯数字是旧的偏移量（兼容老客户端）。
// 只有“最新”和“关注”两个流支持键集翻页；其他流收到键集游标、或游标本身损坏时，以 400 结束请求并返回 false。
func applyCursor(c *gin.Context, req *FeedRequest) bool {
	raw := strings.TrimSpace(c.Query("cursor"))
	if !strings.HasPrefix(raw, cursorPrefix) {
		req.Cursor = parseCursor(raw)
		return true
	}

	point, ok := decodeCursor(raw)
	if !ok {
		apierror.AbortWithError(c, apierror.Validation("cursor is invalid"))
		return false
	}
	if req.Type != "latest" && req.Type != "following" {
		apierror.AbortWithError(c, apierror.Validation("cursor must be a numeric offset for this feed type"))
		return false
	}
	req.Keyset = true
	req.Before = point
	return true
}

type FeedHandler struct {
	feedService *FeedService
}

func NewFeedHandler(feedService *FeedService) *FeedHandler {
	return &FeedHandler{feedService: feedService}
}

func (h *FeedHandler) GetFeed(c *gin.Context) {
	req := FeedRequest{
		Limit:           middleware.IntQuery(c, "limit", 20),
		Type:            c.DefaultQuery("type", "latest"),
		Tag:             c.Query("tag"),
		FilterAuthorID:  parseUint(c.Query("author_id")),
		FilterTags:      splitTags(c.Query("tags")),
		PublishedAfter:  parseTime(c.Query("published_after")),
		PublishedBefore: parseTime(c.Query("published_before")),
	}
	req.AccountID, _ = middleware.GetAccountID(c)
	if !applyCursor(c, &req) {
		return
	}

	resp, err := h.feedService.GetFeed(c.Request.Context(), req)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

func (h *FeedHandler) GetHotFeed(c *gin.Context) {
	accountID, _ := middleware.GetAccountID(c)

	resp, err := h.feedService.GetFeed(c.Request.Context(), FeedRequest{
		AccountID: accountID,
		Limit:     middleware.IntQuery(c, "limit", 20),
		Type:      "hot",
	})
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

func (h *FeedHandler) GetFollowingFeed(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	req := FeedRequest{
		AccountID: accountID,
		Limit:     middleware.IntQuery(c, "limit", 20),
		Type:      "following",
	}
	if !applyCursor(c, &req) {
		return
	}

	resp, err := h.feedService.GetFeed(c.Request.Context(), req)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

func (h *FeedHandler) GetTagFeed(c *gin.Context) {
	tag := strings.TrimSpace(c.Param("tag"))
	if tag == "" {
		apierror.AbortWithError(c, apierror.Validation("tag is required"))
		return
	}

	req := FeedRequest{
		Limit: middleware.IntQuery(c, "limit", 20),
		Type:  "tag",
		Tag:   tag,
	}
	req.AccountID, _ = middleware.GetAccountID(c)
	if !applyCursor(c, &req) {
		return
	}

	resp, err := h.feedService.GetFeed(c.Request.Context(), req)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

func (h *FeedHandler) SearchFeed(c *gin.Context) {
	keyword := strings.TrimSpace(c.Query("keyword"))
	if keyword == "" {
		apierror.AbortWithError(c, apierror.Validation("keyword is required"))
		return
	}

	req := FeedRequest{
		Limit: middleware.IntQuery(c, "limit", 20),
		Type:  "search",
		Tag:   keyword,
	}
	req.AccountID, _ = middleware.GetAccountID(c)
	if !applyCursor(c, &req) {
		return
	}

	resp, err := h.feedService.GetFeed(c.Request.Context(), req)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}
