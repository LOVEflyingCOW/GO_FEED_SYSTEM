package social

import (
	"net/http"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/middleware"

	"github.com/gin-gonic/gin"
)

type SocialHandler struct {
	socialService *SocialService
}

func NewSocialHandler(socialService *SocialService) *SocialHandler {
	return &SocialHandler{socialService: socialService}
}

func (h *SocialHandler) Follow(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	targetID, ok := middleware.IDParam(c, "target_id")
	if !ok {
		return
	}

	resp, err := h.socialService.Follow(c.Request.Context(), accountID, uint(targetID))
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

func (h *SocialHandler) Unfollow(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	targetID, ok := middleware.IDParam(c, "target_id")
	if !ok {
		return
	}

	resp, err := h.socialService.Unfollow(c.Request.Context(), accountID, uint(targetID))
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, resp)
}

func (h *SocialHandler) GetFollowers(c *gin.Context) {
	targetID, ok := middleware.IDParam(c, "target_id")
	if !ok {
		return
	}

	page, limit := middleware.PageParams(c, 20, 100)

	followers, total, err := h.socialService.GetFollowers(c.Request.Context(), uint(targetID), page, limit)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"followers": followers,
		"total":     total,
	})
}

func (h *SocialHandler) GetFollowing(c *gin.Context) {
	accountID, ok := middleware.IDParam(c, "account_id")
	if !ok {
		return
	}

	page, limit := middleware.PageParams(c, 20, 100)

	following, total, err := h.socialService.GetFollowing(c.Request.Context(), uint(accountID), page, limit)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"following": following,
		"total":     total,
	})
}

func (h *SocialHandler) GetProfile(c *gin.Context) {
	accountID, ok := middleware.IDParam(c, "account_id")
	if !ok {
		return
	}

	requestAccountID, _ := middleware.GetAccountID(c)

	profile, err := h.socialService.GetProfile(c.Request.Context(), uint(accountID), requestAccountID)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	c.JSON(http.StatusOK, profile)
}

func (h *SocialHandler) SearchFriends(c *gin.Context) {
	accountID, err := middleware.GetAccountID(c)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	keyword := c.Query("keyword")
	limit := middleware.IntQuery(c, "limit", 10)

	accounts, err := h.socialService.SearchFriends(c.Request.Context(), accountID, keyword, limit)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	type FriendItem struct {
		ID        uint   `json:"id"`
		Username  string `json:"username"`
		AvatarURL string `json:"avatar_url"`
	}

	result := make([]FriendItem, 0, len(accounts))
	for _, acc := range accounts {
		result = append(result, FriendItem{
			ID:        acc.ID,
			Username:  acc.Username,
			AvatarURL: acc.AvatarURL,
		})
	}

	c.JSON(http.StatusOK, result)
}
