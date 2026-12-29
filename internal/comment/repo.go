package comment

import (
	"context"

	"gorm.io/gorm"
)

// CommentRepo 定义评论仓库接口，用于解耦具体实现
type CommentRepo interface {
	// CreateCommentAndCount 插入评论并在同一个事务里给视频评论数加一。
	CreateCommentAndCount(ctx context.Context, comment *Comment) error
	FindByID(ctx context.Context, id uint) (*Comment, error)
	FindByVideoID(ctx context.Context, videoID uint, page, limit int) ([]*Comment, int64, error)
	// DeleteComment 删除评论及其全部回复，并在同一个事务里按实际删除的条数递减视频评论数。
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

// CreateCommentAndCount 插入评论并累加视频评论数，两步在同一个事务里。
func (cr *CommentRepository) CreateCommentAndCount(ctx context.Context, comment *Comment) error {
	return cr.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(comment).Error; err != nil {
			return err
		}
		return tx.Exec("UPDATE videos SET comment_count = comment_count + 1 WHERE id = ?", comment.VideoID).Error
	})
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

// DeleteComment 删除评论及其全部回复（沿 reply_to 逐层向下），并按实际删除的条数递减视频评论数，
// 全部在同一个事务里完成：不会留下孤儿回复，也不会出现评论删了、计数没减的中间状态。
// 返回实际删除的条数；记录不存在时返回 gorm.ErrRecordNotFound。
func (cr *CommentRepository) DeleteComment(ctx context.Context, id uint) (int, error) {
	deleted := 0
	err := cr.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 先看这条评论属于哪个视频，计数要记在那个视频上
		var videoIDs []uint
		if err := tx.Model(&Comment{}).Where("id = ?", id).Pluck("video_id", &videoIDs).Error; err != nil {
			return err
		}
		if len(videoIDs) == 0 {
			return gorm.ErrRecordNotFound
		}
		videoID := videoIDs[0]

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
			deleted += int(result.RowsAffected)
			level = next
		}
		if deleted == 0 {
			return gorm.ErrRecordNotFound
		}
		// 计数不会减到负数
		return tx.Exec("UPDATE videos SET comment_count = CASE WHEN comment_count >= ? THEN comment_count - ? ELSE 0 END WHERE id = ?", deleted, deleted, videoID).Error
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
