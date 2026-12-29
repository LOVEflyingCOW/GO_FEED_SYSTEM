package game

import "time"

const (
	builtinSnakeTitle  = "贪吃蛇"
	builtinSnakeMarker = "builtin:snake"
)

// Game 小游戏实体，对应数据库 games 表
type Game struct {
	ID          uint      `gorm:"primaryKey" json:"id"`                                     // 游戏ID，主键
	AccountID   uint      `gorm:"column:author_id;index:idx_game_author" json:"account_id"` // 上传者账户ID
	Username    string    `gorm:"type:varchar(255)" json:"username"`                        // 上传者用户名
	Title       string    `gorm:"type:varchar(255)" json:"title"`                           // 游戏标题
	Description string    `gorm:"type:text" json:"description,omitempty"`                   // 游戏简介
	IconPath    string    `gorm:"type:varchar(512)" json:"icon_path"`                       // 图标文件路径
	IconURL     string    `gorm:"type:varchar(512)" json:"icon_url"`                        // 图标访问URL
	PlayPath    string    `gorm:"type:varchar(512)" json:"play_path"`                       // 入口文件路径
	PlayURL     string    `gorm:"type:varchar(512)" json:"play_url"`                        // 游玩访问URL
	PlayCount   int64     `json:"play_count"`                                               // 游玩次数
	CreatedAt   time.Time `gorm:"index:idx_game_created_at" json:"created_at"`              // 创建时间
	UpdatedAt   time.Time `json:"updated_at"`                                               // 更新时间
}

// UploadGameResponse 上传游戏响应结构体
type UploadGameResponse struct {
	GameID  uint   `json:"game_id"`
	Title   string `json:"title"`
	PlayURL string `json:"play_url"`
	IconURL string `json:"icon_url,omitempty"`
}

// GetGameResponse 获取游戏详情响应结构体
type GetGameResponse struct {
	ID          uint      `json:"id"`
	AccountID   uint      `json:"account_id"`
	Username    string    `json:"username"`
	AvatarURL   string    `json:"avatar_url,omitempty"`
	Title       string    `json:"title"`
	Description string    `json:"description,omitempty"`
	IconURL     string    `json:"icon_url,omitempty"`
	PlayURL     string    `json:"play_url"`
	PlayCount   int64     `json:"play_count"`
	CreatedAt   time.Time `json:"created_at"`
}

// ListGamesResponse 游戏列表响应结构体
type ListGamesResponse struct {
	Games []GetGameResponse `json:"games"`
	Total int64             `json:"total"`
}

// SubmitScoreRequest 分数上报请求
type SubmitScoreRequest struct {
	Score int64 `json:"score" binding:"gte=0"`
}

// SubmitScoreResponse 分数上报响应
type SubmitScoreResponse struct {
	Score int64 `json:"score"`
	Rank  int64 `json:"rank"`
}

// LeaderboardEntry 排行榜条目
type LeaderboardEntry struct {
	Rank      int64   `json:"rank"`
	AccountID uint    `json:"account_id"`
	Username  string  `json:"username"`
	AvatarURL string  `json:"avatar_url,omitempty"`
	Score     float64 `json:"score"`
}
