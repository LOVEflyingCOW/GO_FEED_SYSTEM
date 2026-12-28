package search

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type SearchHistory struct {
	ID        uint      `gorm:"primaryKey"`
	AccountID uint      `json:"account_id"`
	Keyword   string    `json:"keyword"`
	CreatedAt time.Time `json:"created_at"`
}

type SearchRepository struct {
	db *gorm.DB
}

func NewSearchRepository(db *gorm.DB) *SearchRepository {
	return &SearchRepository{db: db}
}

func (sr *SearchRepository) RecordSearch(ctx context.Context, accountID uint, keyword string) error {
	history := &SearchHistory{
		AccountID: accountID,
		Keyword:   keyword,
	}

	// 记录搜索历史
	if err := sr.db.WithContext(ctx).Create(history).Error; err != nil {
		return err
	}

	// 更新热门搜索统计（持久化）
	return sr.updateHotSearch(ctx, keyword)
}

// updateHotSearch 更新热门搜索统计：使用数据库原子 upsert，避免读改写竞态
func (sr *SearchRepository) updateHotSearch(ctx context.Context, keyword string) error {
	return sr.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "keyword"}},
		DoUpdates: clause.Assignments(map[string]interface{}{
			"count":      gorm.Expr("count + ?", 1),
			"updated_at": gorm.Expr("CURRENT_TIMESTAMP"),
		}),
	}).Create(&HotSearch{
		Keyword: keyword,
		Count:   1,
	}).Error
}

func (sr *SearchRepository) GetSearchHistory(ctx context.Context, accountID uint, limit int) ([]string, error) {
	var histories []SearchHistory
	err := sr.db.WithContext(ctx).
		Where("account_id = ?", accountID).
		Order("created_at DESC").
		Limit(limit).
		Find(&histories).Error

	if err != nil {
		return nil, err
	}

	// 去重，保持最新的在前
	seen := make(map[string]bool)
	keywords := make([]string, 0, len(histories))

	for _, h := range histories {
		lowerKeyword := strings.ToLower(h.Keyword)
		if !seen[lowerKeyword] {
			seen[lowerKeyword] = true
			keywords = append(keywords, h.Keyword)
		}
	}

	return keywords, nil
}

func (sr *SearchRepository) ClearSearchHistory(ctx context.Context, accountID uint) error {
	return sr.db.WithContext(ctx).
		Where("account_id = ?", accountID).
		Delete(&SearchHistory{}).Error
}

func (sr *SearchRepository) GetHotSearches(ctx context.Context, limit int) ([]HotSearchItem, error) {
	var hotSearches []HotSearch

	err := sr.db.WithContext(ctx).
		Order("count DESC").
		Limit(limit).
		Find(&hotSearches).Error

	if err != nil {
		return nil, err
	}

	result := make([]HotSearchItem, 0, len(hotSearches))
	for _, hs := range hotSearches {
		result = append(result, HotSearchItem{
			Keyword: hs.Keyword,
			Count:   hs.Count,
		})
	}

	return result, nil
}
