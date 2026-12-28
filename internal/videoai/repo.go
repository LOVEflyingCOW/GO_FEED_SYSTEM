package videoai

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Repo 是 AI 元数据的存储抽象，便于测试替换为内存实现。
type Repo interface {
	Upsert(ctx context.Context, meta *VideoAIMeta) error
	FindByVideoID(ctx context.Context, videoID uint) (*VideoAIMeta, error)
	FindByVideoIDs(ctx context.Context, ids []uint) ([]*VideoAIMeta, error)
	UpdateStatus(ctx context.Context, videoID uint, status, errMsg string) error
}

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) Upsert(ctx context.Context, meta *VideoAIMeta) error {
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "video_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"tags", "summary", "quality_score", "quality_reason", "frames",
			"status", "provider", "model", "prompt_version",
			"error_message", "embedding", "embed_model", "embed_dim", "analyzed_at", "updated_at",
		}),
	}).Create(meta).Error
}

func (r *Repository) FindByVideoID(ctx context.Context, videoID uint) (*VideoAIMeta, error) {
	var meta VideoAIMeta
	if err := r.db.WithContext(ctx).Where("video_id = ?", videoID).First(&meta).Error; err != nil {
		return nil, err
	}
	return &meta, nil
}

// FindByVideoIDs 批量查询元数据，用于相似视频补全标签与质量分。
func (r *Repository) FindByVideoIDs(ctx context.Context, ids []uint) ([]*VideoAIMeta, error) {
	if len(ids) == 0 {
		return []*VideoAIMeta{}, nil
	}
	var metas []*VideoAIMeta
	if err := r.db.WithContext(ctx).Where("video_id IN ?", ids).Find(&metas).Error; err != nil {
		return nil, err
	}
	return metas, nil
}

// EmbeddingStats 描述当前 embedding 版本覆盖情况。
type EmbeddingStats struct {
	Total   int64  `json:"total"`   // 已落库的向量总数
	Current int64  `json:"current"` // 与当前模型一致的向量数
	Stale   int64  `json:"stale"`   // 需要重新向量化的数量（旧模型或未记录模型）
	Model   string `json:"model"`
}

// LoadEmbeddingsForModel 加载与当前 embedding 模型一致的向量，用于启动时预热索引。
// 旧模型或无模型标记的历史向量不加载，避免混维/混模型检索；它们由重建任务补齐。
func (r *Repository) LoadEmbeddingsForModel(ctx context.Context, model string) (map[uint][]float32, error) {
	var metas []VideoAIMeta
	if err := r.db.WithContext(ctx).
		Select("video_id", "embedding").
		Where("status = ? AND embedding <> '' AND embed_model = ?", StatusDone, model).
		Find(&metas).Error; err != nil {
		return nil, err
	}

	vectors := make(map[uint][]float32, len(metas))
	for _, meta := range metas {
		vector, err := DecodeEmbedding(meta.Embedding)
		if err != nil || len(vector) == 0 {
			continue
		}
		vectors[meta.VideoID] = vector
	}
	return vectors, nil
}

// EmbeddingStats 统计向量版本分布，供管理端展示回填进度。
func (r *Repository) EmbeddingStats(ctx context.Context, model string) (EmbeddingStats, error) {
	base := r.db.WithContext(ctx).Model(&VideoAIMeta{}).
		Where("status = ? AND embedding <> ''", StatusDone)

	var total int64
	if err := base.Count(&total).Error; err != nil {
		return EmbeddingStats{}, err
	}
	var current int64
	if err := base.Where("embed_model = ?", model).Count(&current).Error; err != nil {
		return EmbeddingStats{}, err
	}
	return EmbeddingStats{
		Total:   total,
		Current: current,
		Stale:   total - current,
		Model:   model,
	}, nil
}

// FindStaleEmbeddings 取出一批向量过期（模型不一致或未记录模型）的元数据，用于重新向量化。
func (r *Repository) FindStaleEmbeddings(ctx context.Context, model string, limit int) ([]*VideoAIMeta, error) {
	if limit <= 0 {
		limit = 100
	}
	var metas []*VideoAIMeta
	if err := r.db.WithContext(ctx).
		Where("status = ? AND embedding <> '' AND (embed_model IS NULL OR embed_model <> ?)", StatusDone, model).
		Order("video_id ASC").
		Limit(limit).
		Find(&metas).Error; err != nil {
		return nil, err
	}
	return metas, nil
}

// UpdateEmbedding 只更新向量相关字段，避免重算向量时覆盖标签/摘要等其他分析结果。
func (r *Repository) UpdateEmbedding(ctx context.Context, videoID uint, embedding string, model string, dim int) error {
	return r.db.WithContext(ctx).Model(&VideoAIMeta{}).
		Where("video_id = ?", videoID).
		Updates(map[string]any{
			"embedding":   embedding,
			"embed_model": model,
			"embed_dim":   dim,
			"updated_at":  time.Now(),
		}).Error
}

// UpdateStatus 采用 upsert：记录不存在时直接插入，避免“先查再写”的竞态。
func (r *Repository) UpdateStatus(ctx context.Context, videoID uint, status, errMsg string) error {
	now := time.Now()
	meta := &VideoAIMeta{
		VideoID:      videoID,
		Status:       status,
		ErrorMessage: errMsg,
		UpdatedAt:    now,
	}
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "video_id"}},
		DoUpdates: clause.Assignments(map[string]any{
			"status":        status,
			"error_message": errMsg,
			"updated_at":    now,
		}),
	}).Create(meta).Error
}
