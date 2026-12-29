package search

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type SearchHistory struct {
	ID uint `gorm:"primaryKey"`
	// 同一个用户搜索同一个词只有一条记录，再次搜索时刷新 created_at；
	// 历史列表因此不会出现重复，也不必先取 limit 条再去重。
	AccountID uint      `gorm:"uniqueIndex:uk_search_history_account_keyword" json:"account_id"`
	Keyword   string    `gorm:"uniqueIndex:uk_search_history_account_keyword;type:varchar(255)" json:"keyword"`
	CreatedAt time.Time `json:"created_at"`
}

type SearchRepository struct {
	db *gorm.DB
}

func NewSearchRepository(db *gorm.DB) *SearchRepository {
	return &SearchRepository{db: db}
}

// RecordSearch 记录一次搜索：登录用户的历史按 (account_id, keyword) upsert，匿名用户只计入热门搜索。
func (sr *SearchRepository) RecordSearch(ctx context.Context, accountID uint, keyword string) error {
	return sr.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if accountID > 0 {
			history := &SearchHistory{AccountID: accountID, Keyword: keyword}
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "account_id"}, {Name: "keyword"}},
				DoUpdates: clause.Assignments(map[string]interface{}{"created_at": time.Now()}),
			}).Create(history).Error; err != nil {
				return err
			}
		}
		return updateHotSearch(tx, keyword)
	})
}

// updateHotSearch 更新热门搜索统计：使用数据库原子 upsert，避免读改写竞态
func updateHotSearch(db *gorm.DB, keyword string) error {
	return db.Clauses(clause.OnConflict{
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
