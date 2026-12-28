package aiprofile

import (
	"fmt"
	"strings"
	"time"
)

// 行为动作：曝光、播放、完播、点赞、评论、不喜欢、举报。
// 事件是事实，画像只是由事件推导出的可重建快照。
const (
	ActionImpression = "impression"
	ActionPlay       = "play"
	ActionComplete   = "complete"
	ActionLike       = "like"
	ActionComment    = "comment"
	ActionDislike    = "dislike"
	ActionReport     = "report"
)

// BehaviorEvent 一条用户行为事件。
// EventID 由客户端生成并作为主键，重复上报靠主键冲突幂等。
type BehaviorEvent struct {
	EventID    string    `gorm:"column:event_id;type:varchar(64);primaryKey" json:"event_id"`
	AccountID  uint      `gorm:"column:account_id;index:idx_profile_event_account" json:"account_id"`
	VideoID    uint      `gorm:"column:video_id;index:idx_profile_event_video" json:"video_id"`
	Action     string    `gorm:"column:action;type:varchar(16);index:idx_profile_event_action" json:"action"`
	DurationMS int       `gorm:"column:duration_ms" json:"duration_ms"`
	CreatedAt  time.Time `gorm:"column:created_at;index:idx_profile_event_created" json:"created_at"`
	// ExperimentVariant 记录事件发生时账号所属实验分组（control / treatment），
	// 为空表示当时没有进行中的实验；用于分组指标报表。
	ExperimentVariant string `gorm:"column:experiment_variant;type:varchar(32);index:idx_profile_event_variant" json:"experiment_variant,omitempty"`
}

func (BehaviorEvent) TableName() string { return "profile_behavior_events" }

// InterestProfile 是某账号的长期画像快照。
// SourceEventID 记录生成该快照时最新的事件，用于避免旧任务覆盖新画像。
type InterestProfile struct {
	AccountID     uint      `gorm:"column:account_id;primaryKey;autoIncrement:false" json:"account_id"`
	LongTermJSON  string    `gorm:"column:long_term_json;type:text" json:"-"`
	EmbeddingJSON string    `gorm:"column:embedding_json;type:mediumtext" json:"-"`
	SourceEventID string    `gorm:"column:source_event_id;type:varchar(64)" json:"source_event_id"`
	Provider      string    `gorm:"column:provider;type:varchar(32)" json:"provider"`
	Model         string    `gorm:"column:model;type:varchar(64)" json:"model"`
	PromptVersion string    `gorm:"column:prompt_version;type:varchar(32)" json:"prompt_version"`
	GeneratedAt   time.Time `gorm:"column:generated_at" json:"generated_at"`
	UpdatedAt     time.Time `gorm:"column:updated_at" json:"updated_at"`
}

func (InterestProfile) TableName() string { return "interest_profiles" }

// ActionStats 是指定时间窗口内的行为汇总：各动作次数、去重账号数与播放时长。
type ActionStats struct {
	Counts            map[string]int64 `json:"counts"`
	Accounts          int64            `json:"accounts"`
	AvgPlayDurationMS float64          `json:"avg_play_duration_ms"`
}

// VariantActionStats 是单个实验分组的行为汇总。
type VariantActionStats struct {
	Variant           string
	Counts            map[string]int64
	Accounts          int64
	AvgPlayDurationMS float64
}

// Interest 是一个带置信度的兴趣或回避项。
type Interest struct {
	Name       string   `json:"name"`
	Confidence float64  `json:"confidence"`
	Evidence   []string `json:"evidence,omitempty"`
}

// DimensionScore 是一级内容维度的偏好权重。
// 权重归一化后总和为 1，可直接作为维度池的采样比例。
type DimensionScore struct {
	Key    string  `json:"key"`
	Name   string  `json:"name"`
	Weight float64 `json:"weight"`
}

// Profile 是画像快照的 JSON 结构；Version 每次重建递增。
type Profile struct {
	LongTerm []Interest `json:"long_term"`
	Avoid    []Interest `json:"avoid"`
	// Dimensions 是把标签归一到固定一级维度后的偏好权重。
	Dimensions []DimensionScore `json:"dimensions,omitempty"`
	Summary    string           `json:"summary"`
	Version    int64            `json:"version"`
	// Vector 是兴趣向量，仅运行时使用，不写入 long_term_json。
	Vector []float32 `json:"-"`
}

// PromptText 把画像压缩成可注入重排 prompt 的一行文本；空画像返回空串。
func (p *Profile) PromptText() string {
	if p == nil || len(p.LongTerm) == 0 {
		return ""
	}

	parts := make([]string, 0, len(p.LongTerm))
	for _, item := range p.LongTerm {
		parts = append(parts, fmt.Sprintf("%s(%.2f)", item.Name, item.Confidence))
	}

	text := "用户长期兴趣：" + strings.Join(parts, "、")
	if len(p.Avoid) > 0 {
		avoid := make([]string, 0, len(p.Avoid))
		for _, item := range p.Avoid {
			avoid = append(avoid, fmt.Sprintf("%s(%.2f)", item.Name, item.Confidence))
		}
		text += "；请避免推荐：" + strings.Join(avoid, "、")
	}
	return text
}
