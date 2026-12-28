package videoai

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// 分析状态机：
// pending -> processing -> done
//
//	\-> failed
//
// 投递失败或 AI 关闭 -> skipped
const (
	StatusPending    = "pending"
	StatusProcessing = "processing"
	StatusDone       = "done"
	StatusFailed     = "failed"
	StatusSkipped    = "skipped"
)

// PromptVersion 标识生成当前结果所用的提示词版本。
// 换 prompt 或换模型后必须能区分新旧数据，因此它与 provider/model 一起落库。
const PromptVersion = "video-analyze-v1"

// VideoAIMeta 是 AI 对视频的派生理解结果。
// 独立成表而不是往 videos 加列：整表可丢弃重建，也不会让主表持续变宽。
type VideoAIMeta struct {
	VideoID       uint   `gorm:"column:video_id;primaryKey;autoIncrement:false" json:"video_id"`
	Tags          string `gorm:"column:tags;type:varchar(512)" json:"tags"` // JSON 数组字符串
	Summary       string `gorm:"column:summary;type:text" json:"summary"`
	QualityScore  int    `gorm:"column:quality_score" json:"quality_score"`
	QualityReason string `gorm:"column:quality_reason;type:varchar(255)" json:"quality_reason"`
	// Frames 是本次分析使用的关键帧相对路径（JSON 数组），落盘后可复查视觉理解是否准确
	Frames        string `gorm:"column:frames;type:varchar(512)" json:"frames,omitempty"`
	Status        string `gorm:"column:status;type:varchar(16);index:idx_ai_meta_status" json:"status"`
	Provider      string `gorm:"column:provider;type:varchar(32)" json:"provider"`
	Model         string `gorm:"column:model;type:varchar(64)" json:"model"`
	PromptVersion string `gorm:"column:prompt_version;type:varchar(32)" json:"prompt_version"`
	ErrorMessage  string `gorm:"column:error_message;type:varchar(512)" json:"error_message,omitempty"`
	// Embedding 是摘要与标签的向量表示（JSON 数组），只供内部检索，不对外暴露
	Embedding string `gorm:"column:embedding;type:text" json:"-"`
	// EmbedModel 记录生成向量所用的 embedding 模型；换模型后旧向量不参与检索
	EmbedModel string `gorm:"column:embed_model;type:varchar(64);index:idx_ai_meta_embed_model" json:"embed_model,omitempty"`
	// EmbedDim 记录向量维度，用于快速判断是否需要重新向量化
	EmbedDim   int        `gorm:"column:embed_dim" json:"embed_dim,omitempty"`
	AnalyzedAt *time.Time `gorm:"column:analyzed_at" json:"analyzed_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

func (VideoAIMeta) TableName() string { return "video_ai_meta" }

// DecodeEmbedding 解析落库的向量 JSON 数组；空值或坏数据返回错误，由调用方降级。
func DecodeEmbedding(raw string) ([]float32, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("empty embedding")
	}
	var vector []float32
	if err := json.Unmarshal([]byte(raw), &vector); err != nil {
		return nil, err
	}
	return vector, nil
}
