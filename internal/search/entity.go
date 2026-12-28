package search

import "time"

type HotSearch struct {
	ID        uint      `gorm:"primaryKey"`
	Keyword   string    `gorm:"unique;not null" json:"keyword"`
	Count     int64     `json:"count"`
	UpdatedAt time.Time `json:"updated_at"`
}
