package aiprofile

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Store 是画像模块对持久层的最小依赖，便于用内存实现做单测。
type Store interface {
	InsertEvents(ctx context.Context, events []*BehaviorEvent) (int64, error)
	RecentEvents(ctx context.Context, accountID uint, since time.Time, limit int) ([]BehaviorEvent, error)
	CountEventsSince(ctx context.Context, accountID uint, since time.Time) (int64, error)
	LatestEvent(ctx context.Context, accountID uint) (*BehaviorEvent, error)
	FindProfile(ctx context.Context, accountID uint) (*InterestProfile, error)
	SaveProfile(ctx context.Context, profile *InterestProfile) error
	DeleteProfile(ctx context.Context, accountID uint) error
	DeleteEvents(ctx context.Context, accountID uint) error
	ActionStatsSince(ctx context.Context, since time.Time) (*ActionStats, error)
	VariantStatsSince(ctx context.Context, since time.Time) ([]VariantActionStats, error)
	CountProfiles(ctx context.Context) (int64, error)
	ExportEvents(ctx context.Context, since time.Time, limit int) ([]BehaviorEvent, error)
}

type Repository struct {
	db *gorm.DB
}

var _ Store = (*Repository)(nil)

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

// InsertEvents 依靠 EventID 主键去重：重复上报不会产生新行，也不会报错。
func (r *Repository) InsertEvents(ctx context.Context, events []*BehaviorEvent) (int64, error) {
	if len(events) == 0 {
		return 0, nil
	}
	result := r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&events)
	return result.RowsAffected, result.Error
}

func (r *Repository) RecentEvents(ctx context.Context, accountID uint, since time.Time, limit int) ([]BehaviorEvent, error) {
	events := make([]BehaviorEvent, 0)
	err := r.db.WithContext(ctx).
		Where("account_id = ? AND created_at >= ?", accountID, since).
		Order("created_at DESC").
		Limit(limit).
		Find(&events).Error
	return events, err
}

func (r *Repository) CountEventsSince(ctx context.Context, accountID uint, since time.Time) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&BehaviorEvent{}).
		Where("account_id = ? AND created_at >= ?", accountID, since).
		Count(&count).Error
	return count, err
}

func (r *Repository) LatestEvent(ctx context.Context, accountID uint) (*BehaviorEvent, error) {
	var event BehaviorEvent
	err := r.db.WithContext(ctx).
		Where("account_id = ?", accountID).
		Order("created_at DESC").
		First(&event).Error
	if err != nil {
		return nil, err
	}
	return &event, nil
}

func (r *Repository) FindProfile(ctx context.Context, accountID uint) (*InterestProfile, error) {
	var profile InterestProfile
	if err := r.db.WithContext(ctx).Where("account_id = ?", accountID).First(&profile).Error; err != nil {
		return nil, err
	}
	return &profile, nil
}

// SaveProfile 以 generated_at 做新旧判断：并发重建时旧快照不会覆盖新快照。
func (r *Repository) SaveProfile(ctx context.Context, profile *InterestProfile) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing InterestProfile
		err := tx.Where("account_id = ?", profile.AccountID).First(&existing).Error
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			return tx.Create(profile).Error
		case err != nil:
			return err
		}

		if existing.GeneratedAt.After(profile.GeneratedAt) {
			return nil
		}

		updatedAt := profile.GeneratedAt
		return tx.Model(&InterestProfile{}).
			Where("account_id = ?", profile.AccountID).
			Updates(map[string]interface{}{
				"long_term_json":  profile.LongTermJSON,
				"embedding_json":  profile.EmbeddingJSON,
				"source_event_id": profile.SourceEventID,
				"provider":        profile.Provider,
				"model":           profile.Model,
				"prompt_version":  profile.PromptVersion,
				"generated_at":    profile.GeneratedAt,
				"updated_at":      updatedAt,
			}).Error
	})
}

func (r *Repository) DeleteProfile(ctx context.Context, accountID uint) error {
	return r.db.WithContext(ctx).Where("account_id = ?", accountID).Delete(&InterestProfile{}).Error
}

func (r *Repository) DeleteEvents(ctx context.Context, accountID uint) error {
	return r.db.WithContext(ctx).Where("account_id = ?", accountID).Delete(&BehaviorEvent{}).Error
}

// ActionStatsSince 按动作聚合事件数，并统计窗口内去重账号数。
func (r *Repository) ActionStatsSince(ctx context.Context, since time.Time) (*ActionStats, error) {
	rows := make([]struct {
		Action string
		Total  int64
	}, 0)
	if err := r.db.WithContext(ctx).Model(&BehaviorEvent{}).
		Select("action, COUNT(*) AS total").
		Where("created_at >= ?", since).
		Group("action").
		Scan(&rows).Error; err != nil {
		return nil, err
	}

	stats := &ActionStats{Counts: make(map[string]int64, len(rows))}
	for _, row := range rows {
		stats.Counts[row.Action] = row.Total
	}

	var accounts int64
	if err := r.db.WithContext(ctx).Model(&BehaviorEvent{}).
		Where("created_at >= ?", since).
		Distinct("account_id").
		Count(&accounts).Error; err != nil {
		return nil, err
	}
	stats.Accounts = accounts

	var playAvg struct {
		Value float64
	}
	if err := r.db.WithContext(ctx).Model(&BehaviorEvent{}).
		Select("COALESCE(AVG(duration_ms), 0) AS value").
		Where("action = ? AND created_at >= ?", ActionPlay, since).
		Scan(&playAvg).Error; err != nil {
		return nil, err
	}
	stats.AvgPlayDurationMS = playAvg.Value
	return stats, nil
}

// VariantStatsSince 按实验分组聚合行为：动作计数、去重账号数与平均播放时长。
func (r *Repository) VariantStatsSince(ctx context.Context, since time.Time) ([]VariantActionStats, error) {
	rows := make([]struct {
		Variant string
		Action  string
		Total   int64
	}, 0)
	if err := r.db.WithContext(ctx).Model(&BehaviorEvent{}).
		Select("experiment_variant AS variant, action, COUNT(*) AS total").
		Where("created_at >= ?", since).
		Group("experiment_variant, action").
		Scan(&rows).Error; err != nil {
		return nil, err
	}

	stats := make(map[string]*VariantActionStats)
	order := make([]string, 0)
	get := func(variant string) *VariantActionStats {
		item, ok := stats[variant]
		if !ok {
			item = &VariantActionStats{Variant: variant, Counts: make(map[string]int64)}
			stats[variant] = item
			order = append(order, variant)
		}
		return item
	}
	for _, row := range rows {
		item := get(row.Variant)
		item.Counts[row.Action] = row.Total
	}

	accounts := make([]struct {
		Variant string
		Total   int64
	}, 0)
	if err := r.db.WithContext(ctx).Model(&BehaviorEvent{}).
		Select("experiment_variant AS variant, COUNT(DISTINCT account_id) AS total").
		Where("created_at >= ?", since).
		Group("experiment_variant").
		Scan(&accounts).Error; err != nil {
		return nil, err
	}
	for _, row := range accounts {
		get(row.Variant).Accounts = row.Total
	}

	playAvg := make([]struct {
		Variant string
		Value   float64
	}, 0)
	if err := r.db.WithContext(ctx).Model(&BehaviorEvent{}).
		Select("experiment_variant AS variant, COALESCE(AVG(duration_ms), 0) AS value").
		Where("action = ? AND created_at >= ?", ActionPlay, since).
		Group("experiment_variant").
		Scan(&playAvg).Error; err != nil {
		return nil, err
	}
	for _, row := range playAvg {
		get(row.Variant).AvgPlayDurationMS = row.Value
	}

	out := make([]VariantActionStats, 0, len(order))
	for _, variant := range order {
		out = append(out, *stats[variant])
	}
	return out, nil
}

// ExportEvents 按时间窗口导出原始行为事件，供离线训练与反馈分析使用。
func (r *Repository) ExportEvents(ctx context.Context, since time.Time, limit int) ([]BehaviorEvent, error) {
	if limit <= 0 {
		limit = 10000
	}
	events := make([]BehaviorEvent, 0)
	err := r.db.WithContext(ctx).
		Where("created_at >= ?", since).
		Order("created_at DESC").
		Limit(limit).
		Find(&events).Error
	return events, err
}

func (r *Repository) CountProfiles(ctx context.Context) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&InterestProfile{}).Count(&count).Error
	return count, err
}
