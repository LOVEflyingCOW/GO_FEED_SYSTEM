package video

import (
	"net/http"
	"strconv"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/middleware"

	"github.com/gin-gonic/gin"
)

type VideoHandler struct {
	videoService *VideoService
}

func NewVideoHandler(videoService *VideoService) *VideoHandler {
	return &VideoHandler{videoService: videoService}
}

// UploadVideo 上传视频
func (h *VideoHandler) UploadVideo(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	title := c.PostForm("title")
	if title == "" {
		apierror.AbortWithError(c, apierror.ErrTitleRequired)
		return
	}
	description := c.PostForm("description")
	tags := c.PostForm("tags")
	visibility := c.PostForm("visibility")

	videoFile, err := c.FormFile("video")
	if err != nil {
		if middleware.IsBodyTooLarge(err) {
			apierror.AbortWithError(c, apierror.ErrFileTooLarge)
			return
		}
		apierror.AbortWithError(c, apierror.ErrVideoFileRequired)
		return
	}

	coverFile, _ := c.FormFile("cover")

	resp, err := h.videoService.UploadVideo(c.Request.Context(), accountID, title, description, tags, visibility, videoFile, coverFile)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

type updateVisibilityRequest struct {
	Visibility string `json:"visibility" binding:"required"`
}

// UpdateVisibility 修改视频可见性，仅作者本人可操作。
func (h *VideoHandler) UpdateVisibility(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	// 路由声明的是 /:id，这里必须读同名的参数，否则恒返回 400
	videoID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		apierror.AbortWithError(c, apierror.ErrInvalidID)
		return
	}

	var req updateVisibilityRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierror.AbortWithError(c, apierror.ErrValidation)
		return
	}
	if err := h.videoService.UpdateVisibility(c.Request.Context(), uint(videoID), accountID, req.Visibility); err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"video_id": videoID, "visibility": req.Visibility})
}

// GetVideo 获取视频详情
func (h *VideoHandler) GetVideo(c *gin.Context) {
	videoIDStr := c.Param("id")
	videoID, err := strconv.ParseUint(videoIDStr, 10, 64)
	if err != nil {
		apierror.AbortWithError(c, apierror.ErrInvalidID)
		return
	}

	requestAccountID, _ := middleware.GetAccountID(c)

	resp, err := h.videoService.GetVideo(c.Request.Context(), uint(videoID), requestAccountID)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

// ListVideos 获取用户视频列表
func (h *VideoHandler) ListVideos(c *gin.Context) {
	accountIDStr := c.Param("account_id")
	accountID, err := strconv.ParseUint(accountIDStr, 10, 64)
	if err != nil {
		apierror.AbortWithError(c, apierror.ErrInvalidID)
		return
	}

	pageStr := c.DefaultQuery("page", "1")
	limitStr := c.DefaultQuery("limit", "20")

	page, err := strconv.Atoi(pageStr)
	if err != nil {
		page = 1
	}
	limit, err := strconv.Atoi(limitStr)
	if err != nil {
		limit = 20
	}

	resp, err := h.videoService.ListVideos(c.Request.Context(), uint(accountID), page, limit)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

// ReportView 上报视频播放
func (h *VideoHandler) ReportView(c *gin.Context) {
	videoIDStr := c.Param("id")
	videoID, err := strconv.ParseUint(videoIDStr, 10, 64)
	if err != nil {
		apierror.AbortWithError(c, apierror.ErrInvalidID)
		return
	}

	err = h.videoService.ReportView(c.Request.Context(), uint(videoID))
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "view reported"})
}

// DeleteVideo 删除视频
func (h *VideoHandler) DeleteVideo(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	videoIDStr := c.Param("id")
	videoID, err := strconv.ParseUint(videoIDStr, 10, 64)
	if err != nil {
		apierror.AbortWithError(c, apierror.ErrInvalidID)
		return
	}

	err = h.videoService.DeleteVideo(c.Request.Context(), uint(videoID), accountID)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "video deleted"})
}
