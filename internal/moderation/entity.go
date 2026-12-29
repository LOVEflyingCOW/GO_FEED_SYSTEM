package moderation

import "time"

// 对象类型
const (
	TargetVideo   = "video"
	TargetComment = "comment"
	TargetUser    = "user"
)

// 举报来源
const (
	SourceUser    = "user"
	SourceMachine = "machine"
)

// 举报状态
const (
	StatusPending    = "pending"
	StatusProcessing = "processing"
	StatusResolved   = "resolved"
	StatusRejected   = "rejected"
)

// 机器审核动作
const (
	ActionPass   = "pass"
	ActionReview = "review"
	ActionBlock  = "block"
)

// 风险等级
const (
	RiskLow    = "low"
	RiskMedium = "medium"
	RiskHigh   = "high"
)

// Report 举报实体，用于用户举报与机器审核产生的人工审核工单
type Report struct {
	ID         uint      `gorm:"primaryKey" json:"id"`                                        // 举报ID
	ReporterID uint      `gorm:"index:idx_report_reporter" json:"reporter_id"`                // 举报人ID，0表示机器审核
	TargetType string    `gorm:"type:varchar(16);index:idx_report_target" json:"target_type"` // 举报对象类型：video/comment/user
	TargetID   uint      `gorm:"index:idx_report_target" json:"target_id"`                    // 举报对象ID
	Reason     string    `gorm:"type:varchar(512)" json:"reason"`                             // 举报原因或机器命中说明
	Status     string    `gorm:"type:varchar(16);index:idx_report_status" json:"status"`      // 处理状态
	Source     string    `gorm:"type:varchar(16)" json:"source"`                              // 来源：user / machine
	Result     string    `gorm:"type:text" json:"result,omitempty"`                           // 处理结果说明
	HandlerID  uint      `json:"handler_id,omitempty"`                                        // 处理管理员ID
	CreatedAt  time.Time `json:"created_at"`                                                  // 创建时间
	UpdatedAt  time.Time `json:"updated_at"`                                                  // 更新时间
}

// ModerationRecord 机器审核/风控记录，保存每次内容扫描的结果
type ModerationRecord struct {
	ID         uint      `gorm:"primaryKey" json:"id"`                                        // 记录ID
	TargetType string    `gorm:"type:varchar(16);index:idx_record_target" json:"target_type"` // 对象类型
	TargetID   uint      `gorm:"index:idx_record_target" json:"target_id"`                    // 对象ID
	Content    string    `gorm:"type:text" json:"content"`                                    // 被审核的文本快照
	RiskScore  int       `json:"risk_score"`                                                  // 风险分（0-100）
	RiskLevel  string    `gorm:"type:varchar(16)" json:"risk_level"`                          // 风险等级：low/medium/high
	HitWords   string    `gorm:"type:text" json:"hit_words,omitempty"`                        // 命中的敏感词，逗号分隔
	Action     string    `gorm:"type:varchar(16)" json:"action"`                              // 机器判定动作：pass/review/block
	CreatedAt  time.Time `json:"created_at"`                                                  // 创建时间
}

// CreateReportRequest 用户举报请求
type CreateReportRequest struct {
	TargetType string `json:"target_type" binding:"required,oneof=video comment user"` // 对象类型：video/comment/user
	TargetID   uint   `json:"target_id" binding:"required,gt=0"`                       // 对象ID
	Reason     string `json:"reason" binding:"required,max=500"`                       // 举报原因
}

// ReviewReportRequest 管理员处理举报请求
type ReviewReportRequest struct {
	Action string `json:"action" binding:"required,oneof=resolved rejected"` // 处理动作：resolved / rejected
	Result string `json:"result" binding:"max=1000"`                         // 处理结果说明
}

// ReportListResponse 举报列表响应
type ReportListResponse struct {
	Reports []Report `json:"reports"` // 举报列表
	Total   int64    `json:"total"`   // 总数
}

// ModerationRecordListResponse 机器审核记录列表响应
type ModerationRecordListResponse struct {
	Records []ModerationRecord `json:"records"` // 审核记录列表
	Total   int64              `json:"total"`   // 总数
}

// StatsResponse 审核概览统计
type StatsResponse struct {
	PendingReports int64 `json:"pending_reports"` // 待处理举报数
	MachineRecords int64 `json:"machine_records"` // 机器审核记录总数
	BlockedRecords int64 `json:"blocked_records"` // 被判为block的记录数
	ReviewRecords  int64 `json:"review_records"`  // 被判为review的记录数
}
