package game

import (
	"net/http"
	"strconv"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/middleware"

	"github.com/gin-gonic/gin"
)

type Handler struct {
	service *GameService
}

func NewHandler(service *GameService) *Handler {
	return &Handler{service: service}
}

// UploadGame 上传小游戏
func (h *Handler) UploadGame(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	title := c.PostForm("title")
	description := c.PostForm("description")

	gameFile, err := c.FormFile("game")
	if err != nil {
		apierror.AbortWithError(c, apierror.ErrGameFileRequired)
		return
	}

	iconFile, _ := c.FormFile("icon")

	resp, err := h.service.UploadGame(c.Request.Context(), accountID, title, description, gameFile, iconFile)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

// GetGame 获取小游戏详情
func (h *Handler) GetGame(c *gin.Context) {
	gameID, err := parseGameID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	resp, err := h.service.GetGame(c.Request.Context(), gameID)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

// ListGames 获取游戏列表
func (h *Handler) ListGames(c *gin.Context) {
	page, limit := parsePage(c)
	keyword := c.Query("keyword")

	resp, err := h.service.ListGames(c.Request.Context(), page, limit, keyword)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

// ListMyGames 获取当前用户上传的游戏
func (h *Handler) ListMyGames(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	page, limit := parsePage(c)
	resp, err := h.service.ListMyGames(c.Request.Context(), accountID, page, limit)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

// ReportPlay 上报游玩次数
func (h *Handler) ReportPlay(c *gin.Context) {
	gameID, err := parseGameID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	if err := h.service.ReportPlay(c.Request.Context(), gameID); err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "play reported"})
}

// DeleteGame 删除游戏
func (h *Handler) DeleteGame(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	gameID, err := parseGameID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	if err := h.service.DeleteGame(c.Request.Context(), gameID, accountID); err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "game deleted"})
}

// SubmitScore 上报游戏分数
func (h *Handler) SubmitScore(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	gameID, err := parseGameID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	var req SubmitScoreRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierror.AbortWithError(c, apierror.ErrValidation)
		return
	}

	resp, err := h.service.SubmitScore(c.Request.Context(), gameID, accountID, req.Score)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

// GetLeaderboard 获取排行榜
func (h *Handler) GetLeaderboard(c *gin.Context) {
	gameID, err := parseGameID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	limitStr := c.DefaultQuery("limit", "20")
	limit, _ := strconv.Atoi(limitStr)

	entries, err := h.service.GetLeaderboard(c.Request.Context(), gameID, limit)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"leaderboard": entries})
}

func parseGameID(c *gin.Context) (uint, error) {
	v, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		return 0, apierror.ErrInvalidID
	}
	return uint(v), nil
}

func parsePage(c *gin.Context) (int, int) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	return page, limit
}
