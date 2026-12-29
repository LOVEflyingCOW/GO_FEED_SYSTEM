package like

import (
	"net/http"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/middleware"

	"github.com/gin-gonic/gin"
)

type LikeHandler struct {
	likeService *LikeService
}

func NewLikeHandler(likeService *LikeService) *LikeHandler {
	return &LikeHandler{likeService: likeService}
}

// LikeVideo 点赞视频
func (h *LikeHandler) LikeVideo(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	videoID, ok := middleware.IDParam(c, "video_id")
	if !ok {
		return
	}

	resp, err := h.likeService.LikeAsync(c.Request.Context(), accountID, videoID)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

// UnlikeVideo 取消点赞
func (h *LikeHandler) UnlikeVideo(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	videoID, ok := middleware.IDParam(c, "video_id")
	if !ok {
		return
	}

	resp, err := h.likeService.UnlikeAsync(c.Request.Context(), accountID, videoID)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

// GetLikeStatus 获取点赞状态
func (h *LikeHandler) GetLikeStatus(c *gin.Context) {
	videoID, ok := middleware.IDParam(c, "video_id")
	if !ok {
		return
	}

	accountID, _ := middleware.GetAccountID(c)

	resp, err := h.likeService.GetLikeStatus(c.Request.Context(), accountID, videoID)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

// ListLikes 获取当前用户点赞列表
func (h *LikeHandler) ListLikes(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	cursor := middleware.Int64Query(c, "cursor", 0)
	limit := middleware.IntQuery(c, "limit", 20)

	resp, err := h.likeService.ListLikes(c.Request.Context(), accountID, int(cursor), limit)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}
