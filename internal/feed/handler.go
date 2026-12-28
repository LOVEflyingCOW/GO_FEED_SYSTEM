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

// parseCursor 解析翻页游标：它表示已经翻过的条数，负数或非法输入都从 0 开始。
func parseCursor(raw string) int64 {
	cursor, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || cursor < 0 {
		return 0
	}
	return cursor
}

type FeedHandler struct {
	feedService *FeedService
}

func NewFeedHandler(feedService *FeedService) *FeedHandler {
	return &FeedHandler{feedService: feedService}
}

func (h *FeedHandler) GetFeed(c *gin.Context) {
	cursor := parseCursor(c.DefaultQuery("cursor", "0"))
	limitStr := c.DefaultQuery("limit", "20")
	feedType := c.DefaultQuery("type", "latest")
	tag := c.Query("tag")

	limit, _ := strconv.Atoi(limitStr)

	accountID, _ := middleware.GetAccountID(c)

	req := FeedRequest{
		AccountID:       accountID,
		Cursor:          cursor,
		Limit:           limit,
		Type:            feedType,
		Tag:             tag,
		FilterAuthorID:  parseUint(c.Query("author_id")),
		FilterTags:      splitTags(c.Query("tags")),
		PublishedAfter:  parseTime(c.Query("published_after")),
		PublishedBefore: parseTime(c.Query("published_before")),
	}

	resp, err := h.feedService.GetFeed(c.Request.Context(), req)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

func (h *FeedHandler) GetHotFeed(c *gin.Context) {
	limitStr := c.DefaultQuery("limit", "20")
	limit, _ := strconv.Atoi(limitStr)

	accountID, _ := middleware.GetAccountID(c)

	req := FeedRequest{
		AccountID: accountID,
		Limit:     limit,
		Type:      "hot",
	}

	resp, err := h.feedService.GetFeed(c.Request.Context(), req)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

func (h *FeedHandler) GetFollowingFeed(c *gin.Context) {
	cursor := parseCursor(c.DefaultQuery("cursor", "0"))
	limitStr := c.DefaultQuery("limit", "20")

	limit, _ := strconv.Atoi(limitStr)

	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	req := FeedRequest{
		AccountID: accountID,
		Cursor:    cursor,
		Limit:     limit,
		Type:      "following",
	}

	resp, err := h.feedService.GetFeed(c.Request.Context(), req)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

func (h *FeedHandler) GetTagFeed(c *gin.Context) {
	tag := c.Param("tag")
	if tag == "" {
		apierror.AbortWithError(c, apierror.ErrValidation)
		return
	}

	cursor := parseCursor(c.DefaultQuery("cursor", "0"))
	limitStr := c.DefaultQuery("limit", "20")

	limit, _ := strconv.Atoi(limitStr)

	accountID, _ := middleware.GetAccountID(c)

	req := FeedRequest{
		AccountID: accountID,
		Cursor:    cursor,
		Limit:     limit,
		Type:      "tag",
		Tag:       tag,
	}

	resp, err := h.feedService.GetFeed(c.Request.Context(), req)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

func (h *FeedHandler) SearchFeed(c *gin.Context) {
	keyword := c.Query("keyword")
	if keyword == "" {
		apierror.AbortWithError(c, apierror.ErrValidation)
		return
	}

	cursor := parseCursor(c.DefaultQuery("cursor", "0"))
	limitStr := c.DefaultQuery("limit", "20")

	limit, _ := strconv.Atoi(limitStr)

	accountID, _ := middleware.GetAccountID(c)

	req := FeedRequest{
		AccountID: accountID,
		Cursor:    cursor,
		Limit:     limit,
		Type:      "search",
		Tag:       keyword,
	}

	resp, err := h.feedService.GetFeed(c.Request.Context(), req)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}
