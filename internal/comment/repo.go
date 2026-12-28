package comment

import (
	"context"

	"gorm.io/gorm"
)

// CommentRepo 定义评论仓库接口，用于解耦具体实现
type CommentRepo interface {
	CreateComment(ctx context.Context, comment *Comment) error
	FindByID(ctx context.Context, id uint) (*Comment, error)
	FindByVideoID(ctx context.Context, videoID uint, page, limit int) ([]*Comment, int64, error)
	DeleteComment(ctx context.Context, id uint) (int, error)
	CountByVideoID(ctx context.Context, videoID uint) (int64, error)
	FindByAccountID(ctx context.Context, accountID uint, page, limit int) ([]*Comment, int64, error)
	FindByIDs(ctx context.Context, ids []uint) ([]*Comment, error)
}

// CommentRepository 评论数据访问层
type CommentRepository struct {
	db *gorm.DB
}

var _ CommentRepo = (*CommentRepository)(nil)

// NewCommentRepository 创建评论Repository实例
func NewCommentRepository(db *gorm.DB) *CommentRepository {
	return &CommentRepository{db: db}
}

// CreateComment 创建评论记录
func (cr *CommentRepository) CreateComment(ctx context.Context, comment *Comment) error {
	return cr.db.WithContext(ctx).Create(comment).Error
}

// FindByID 根据ID查询评论
func (cr *CommentRepository) FindByID(ctx context.Context, id uint) (*Comment, error) {
	var comment Comment
	if err := cr.db.WithContext(ctx).First(&comment, id).Error; err != nil {
		return nil, err
	}
	return &comment, nil
}

// FindByVideoID 根据视频ID分页查询评论
// 返回评论列表、总数和错误
func (cr *CommentRepository) FindByVideoID(ctx context.Context, videoID uint, page, limit int) ([]*Comment, int64, error) {
	var comments []*Comment
	var total int64

	offset := (page - 1) * limit

	err := cr.db.WithContext(ctx).Model(&Comment{}).Where("video_id = ?", videoID).Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	err = cr.db.WithContext(ctx).Where("video_id = ?", videoID).
		Order("created_at DESC").
		Offset(offset).
		Limit(limit).
		Find(&comments).Error
	if err != nil {
		return nil, 0, err
	}

	return comments, total, nil
}

// DeleteComment 删除评论及其全部回复（沿 reply_to 逐层向下），在同一个事务里完成，
// 不会留下指向已删除评论的孤儿回复。返回实际删除的条数，调用方据此递减视频的评论数。
// 记录不存在时返回 gorm.ErrRecordNotFound。
func (cr *CommentRepository) DeleteComment(ctx context.Context, id uint) (int, error) {
	deleted := 0
	err := cr.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		level := []uint{id}
		for len(level) > 0 {
			// 先记下下一层要删的回复，再删当前层
			var next []uint
			if err := tx.Model(&Comment{}).Where("reply_to IN ?", level).Pluck("id", &next).Error; err != nil {
				return err
			}
			result := tx.Where("id IN ?", level).Delete(&Comment{})
			if result.Error != nil {
				return result.Error
			}
			if deleted == 0 && result.RowsAffected == 0 {
				return gorm.ErrRecordNotFound
			}
			deleted += int(result.RowsAffected)
			level = next
		}
		return nil
	})
	return deleted, err
}

// CountByVideoID 统计指定视频的评论数量
func (cr *CommentRepository) CountByVideoID(ctx context.Context, videoID uint) (int64, error) {
	var count int64
	err := cr.db.WithContext(ctx).Model(&Comment{}).Where("video_id = ?", videoID).Count(&count).Error
	return count, err
}

// FindByAccountID 根据用户ID分页查询评论
func (cr *CommentRepository) FindByAccountID(ctx context.Context, accountID uint, page, limit int) ([]*Comment, int64, error) {
	var comments []*Comment
	var total int64

	offset := (page - 1) * limit

	err := cr.db.WithContext(ctx).Model(&Comment{}).Where("account_id = ?", accountID).Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	err = cr.db.WithContext(ctx).Where("account_id = ?", accountID).
		Order("created_at DESC").
		Offset(offset).
		Limit(limit).
		Find(&comments).Error
	if err != nil {
		return nil, 0, err
	}

	return comments, total, nil
}

// FindByIDs 批量查询评论（避免N+1查询）
func (cr *CommentRepository) FindByIDs(ctx context.Context, ids []uint) ([]*Comment, error) {
	var comments []*Comment
	if err := cr.db.WithContext(ctx).Where("id IN ?", ids).Find(&comments).Error; err != nil {
		return nil, err
	}
	return comments, nil
}
