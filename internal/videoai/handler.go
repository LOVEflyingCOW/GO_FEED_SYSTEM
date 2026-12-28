package videoai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/video"
	"feedsystem_video_go/internal/videoai/vectorindex"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// PublicVideoLookup 只暴露批量查询能力，由 video.VideoRepository 实现。
// 公共相似视频接口用它过滤非公开视频，避免把私密内容带到公开响应里。
type PublicVideoLookup interface {
	FindByIDs(ctx context.Context, ids []uint) ([]*video.Video, error)
}

// Handler 只暴露受保护的运维接口：重跑分析与查询分析结果。
type Handler struct {
	submitter *Submitter
	repo      Repo
	vectors   vectorindex.Index
	visible   PublicVideoLookup
}

func NewHandler(submitter *Submitter, repo Repo) *Handler {
	return &Handler{submitter: submitter, repo: repo}
}

// SetVectorIndex 注入向量索引，供相似视频接口使用。
func (h *Handler) SetVectorIndex(index vectorindex.Index) {
	h.vectors = index
}

// SetPublicVideoLookup 注入公开视频查询，用于过滤相似视频结果。
func (h *Handler) SetPublicVideoLookup(lookup PublicVideoLookup) {
	h.visible = lookup
}

// AnalyzeVideo 手动重跑单个视频的 AI 分析。
func (h *Handler) AnalyzeVideo(c *gin.Context) {
	videoID, err := strconv.ParseUint(c.Param("video_id"), 10, 64)
	if err != nil || videoID == 0 {
		apierror.AbortWithError(c, apierror.ErrInvalidID)
		return
	}
	if h.submitter == nil {
		apierror.AbortWithError(c, apierror.ErrSystemBusy)
		return
	}

	if err := h.submitter.Submit(c.Request.Context(), uint(videoID)); err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{
		"video_id": uint(videoID),
		"status":   "submitted",
	})
}

// GetVideoMeta 查询某个视频的 AI 分析结果。
func (h *Handler) GetVideoMeta(c *gin.Context) {
	videoID, err := strconv.ParseUint(c.Param("video_id"), 10, 64)
	if err != nil || videoID == 0 {
		apierror.AbortWithError(c, apierror.ErrInvalidID)
		return
	}

	meta, err := h.repo.FindByVideoID(c.Request.Context(), uint(videoID))
	if err != nil {
		// 没有分析结果等价于该视频暂无 AI 元数据，按 404 语义返回
		if errors.Is(err, gorm.ErrRecordNotFound) {
			apierror.AbortWithError(c, apierror.ErrVideoNotFound)
			return
		}
		apierror.AbortWithError(c, err)
		return
	}
	c.JSON(http.StatusOK, meta)
}

// SimilarVideos 返回与指定视频语义相近的视频。
// 索引未启用、视频没有向量或检索失败时都返回空列表，避免影响主流程。
func (h *Handler) SimilarVideos(c *gin.Context) {
	videoID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || videoID == 0 {
		apierror.AbortWithError(c, apierror.ErrInvalidID)
		return
	}

	ctx := c.Request.Context()
	meta, err := h.repo.FindByVideoID(ctx, uint(videoID))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			apierror.AbortWithError(c, apierror.ErrVideoNotFound)
			return
		}
		apierror.AbortWithError(c, err)
		return
	}

	empty := gin.H{"video_id": uint(videoID), "items": []gin.H{}}
	if h.vectors == nil || meta.Embedding == "" {
		c.JSON(http.StatusOK, empty)
		return
	}

	vector, err := DecodeEmbedding(meta.Embedding)
	if err != nil || len(vector) == 0 {
		c.JSON(http.StatusOK, empty)
		return
	}

	// 多取一条用于过滤自身，最终最多返回 10 条
	matches, err := h.vectors.Search(ctx, vector, 11)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}

	ids := make([]uint, 0, len(matches))
	scores := make(map[uint]float64, len(matches))
	for _, match := range matches {
		if match.VideoID == uint(videoID) {
			continue
		}
		ids = append(ids, match.VideoID)
		scores[match.VideoID] = match.Score
		if len(ids) == 10 {
			break
		}
	}
	ids = h.filterPublic(ctx, ids)
	if len(ids) == 0 {
		c.JSON(http.StatusOK, empty)
		return
	}

	metas, err := h.repo.FindByVideoIDs(ctx, ids)
	if err != nil {
		apierror.AbortWithError(c, err)
		return
	}
	byID := make(map[uint]*VideoAIMeta, len(metas))
	for _, item := range metas {
		byID[item.VideoID] = item
	}

	// 按相似度顺序输出，并补上标签、摘要与质量分
	items := make([]gin.H, 0, len(ids))
	for _, id := range ids {
		item, ok := byID[id]
		if !ok {
			continue
		}
		var tags []string
		_ = json.Unmarshal([]byte(item.Tags), &tags)
		items = append(items, gin.H{
			"video_id":      id,
			"score":         scores[id],
			"tags":          tags,
			"summary":       item.Summary,
			"quality_score": item.QualityScore,
		})
	}

	c.JSON(http.StatusOK, gin.H{"video_id": uint(videoID), "items": items})
}

// filterPublic 只保留仍对公众可见的视频；查询失败时返回空，避免泄露私密内容。
func (h *Handler) filterPublic(ctx context.Context, ids []uint) []uint {
	if len(ids) == 0 || h.visible == nil {
		return ids
	}
	videos, err := h.visible.FindByIDs(ctx, ids)
	if err != nil {
		return nil
	}
	allowed := make(map[uint]bool, len(videos))
	for _, item := range videos {
		allowed[item.ID] = true
	}
	filtered := make([]uint, 0, len(ids))
	for _, id := range ids {
		if allowed[id] {
			filtered = append(filtered, id)
		}
	}
	return filtered
}
