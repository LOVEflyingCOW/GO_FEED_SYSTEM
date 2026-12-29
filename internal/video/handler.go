package video

import (
	"net/http"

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
	Visibility string `json:"visibility" binding:"required,oneof=public private unlisted"`
}

// UpdateVisibility 修改视频可见性，仅作者本人可操作。
func (h *VideoHandler) UpdateVisibility(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	videoID, ok := middleware.IDParam(c, "id")
	if !ok {
		return
	}

	var req updateVisibilityRequest
	if !middleware.BindJSON(c, &req) {
		return
	}
	if err := h.videoService.UpdateVisibility(c.Request.Context(), videoID, accountID, req.Visibility); err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"video_id": videoID, "visibility": req.Visibility})
}

// GetVideo 获取视频详情。读取详情本身不改变播放数，播放由 ReportView 上报。
func (h *VideoHandler) GetVideo(c *gin.Context) {
	videoID, ok := middleware.IDParam(c, "id")
	if !ok {
		return
	}

	requestAccountID, _ := middleware.GetAccountID(c)

	resp, err := h.videoService.GetVideo(c.Request.Context(), videoID, requestAccountID)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

// ListVideos 获取用户视频列表
func (h *VideoHandler) ListVideos(c *gin.Context) {
	accountID, ok := middleware.IDParam(c, "account_id")
	if !ok {
		return
	}
	page, limit := middleware.PageParams(c, 20, 100)

	resp, err := h.videoService.ListVideos(c.Request.Context(), accountID, page, limit)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

// ReportView 上报视频播放。同一个观众在一段时间内重复观看同一个视频只计一次，
// counted 告诉调用方这次有没有被计入。
func (h *VideoHandler) ReportView(c *gin.Context) {
	videoID, ok := middleware.IDParam(c, "id")
	if !ok {
		return
	}
	accountID, _ := middleware.GetAccountID(c)

	counted, err := h.videoService.ReportView(c.Request.Context(), videoID, accountID, c.ClientIP())
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "view reported", "counted": counted})
}

// DeleteVideo 删除视频
func (h *VideoHandler) DeleteVideo(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	videoID, ok := middleware.IDParam(c, "id")
	if !ok {
		return
	}

	if err := h.videoService.DeleteVideo(c.Request.Context(), videoID, accountID); err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "video deleted"})
}
