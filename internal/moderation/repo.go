package moderation

import (
	"context"

	"gorm.io/gorm"
)

// Repo 定义审核模块数据访问接口，用于解耦具体实现
type Repo interface {
	CreateReport(ctx context.Context, report *Report) error
	ListReports(ctx context.Context, status string, page, limit int) ([]Report, int64, error)
	GetReport(ctx context.Context, id uint) (*Report, error)
	UpdateReport(ctx context.Context, id uint, updates map[string]interface{}) error
	FindExistingReport(ctx context.Context, reporterID uint, targetType string, targetID uint, statuses []string) (*Report, error)

	CreateModerationRecord(ctx context.Context, record *ModerationRecord) error
	ListModerationRecords(ctx context.Context, page, limit int) ([]ModerationRecord, int64, error)
	CountModerationRecords(ctx context.Context, action string) (int64, error)
	CountAllModerationRecords(ctx context.Context) (int64, error)
	CountPendingReports(ctx context.Context) (int64, error)
}

type Repository struct {
	db *gorm.DB
}

var _ Repo = (*Repository)(nil)

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) CreateReport(ctx context.Context, report *Report) error {
	return r.db.WithContext(ctx).Create(report).Error
}

func (r *Repository) ListReports(ctx context.Context, status string, page, limit int) ([]Report, int64, error) {
	var reports []Report
	var total int64

	query := r.db.WithContext(ctx).Model(&Report{})
	if status != "" {
		query = query.Where("status = ?", status)
	}

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	if err := query.Order("created_at DESC").
		Offset((page - 1) * limit).
		Limit(limit).
		Find(&reports).Error; err != nil {
		return nil, 0, err
	}

	return reports, total, nil
}

func (r *Repository) GetReport(ctx context.Context, id uint) (*Report, error) {
	var report Report
	if err := r.db.WithContext(ctx).First(&report, id).Error; err != nil {
		return nil, err
	}
	return &report, nil
}

func (r *Repository) UpdateReport(ctx context.Context, id uint, updates map[string]interface{}) error {
	return r.db.WithContext(ctx).Model(&Report{}).Where("id = ?", id).Updates(updates).Error
}

func (r *Repository) FindExistingReport(ctx context.Context, reporterID uint, targetType string, targetID uint, statuses []string) (*Report, error) {
	var report Report
	err := r.db.WithContext(ctx).
		Where("reporter_id = ? AND target_type = ? AND target_id = ?", reporterID, targetType, targetID).
		Where("status IN ?", statuses).
		First(&report).Error
	if err != nil {
		return nil, err
	}
	return &report, nil
}

func (r *Repository) CreateModerationRecord(ctx context.Context, record *ModerationRecord) error {
	return r.db.WithContext(ctx).Create(record).Error
}

func (r *Repository) ListModerationRecords(ctx context.Context, page, limit int) ([]ModerationRecord, int64, error) {
	var records []ModerationRecord
	var total int64

	if err := r.db.WithContext(ctx).Model(&ModerationRecord{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	if err := r.db.WithContext(ctx).
		Order("created_at DESC").
		Offset((page - 1) * limit).
		Limit(limit).
		Find(&records).Error; err != nil {
		return nil, 0, err
	}

	return records, total, nil
}

func (r *Repository) CountModerationRecords(ctx context.Context, action string) (int64, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&ModerationRecord{}).Where("action = ?", action).Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

func (r *Repository) CountAllModerationRecords(ctx context.Context) (int64, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&ModerationRecord{}).Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

func (r *Repository) CountPendingReports(ctx context.Context) (int64, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&Report{}).Where("status IN ?", []string{StatusPending, StatusProcessing}).Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}
