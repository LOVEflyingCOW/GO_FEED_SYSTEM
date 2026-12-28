package like

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// LikeRepo 定义点赞仓库接口，用于解耦具体实现
type LikeRepo interface {
	CreateLike(ctx context.Context, like *Like) (bool, error)
	DeleteLike(ctx context.Context, accountID, videoID uint) error
	FindLike(ctx context.Context, accountID, videoID uint) (*Like, error)
	ExistsLike(ctx context.Context, accountID, videoID uint) (bool, error)
	FindLikedVideoIDs(ctx context.Context, accountID uint, videoIDs []uint) (map[uint]bool, error)
	CountByVideoID(ctx context.Context, videoID uint) (int64, error)
	FindByAccountID(ctx context.Context, accountID uint, cursor, limit int) ([]*Like, int64, error)
}

type LikeRepository struct {
	db *gorm.DB
}

var _ LikeRepo = (*LikeRepository)(nil)

func NewLikeRepository(db *gorm.DB) *LikeRepository {
	return &LikeRepository{db: db}
}

// CreateLike 插入点赞记录，返回是否真的插入。
// (account_id, video_id) 上有唯一索引，重复点赞不会落库并返回 false，调用方据此决定是否累加计数。
func (lr *LikeRepository) CreateLike(ctx context.Context, like *Like) (bool, error) {
	result := lr.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(like)
	return result.RowsAffected > 0, result.Error
}

// 删除点赞
func (lr *LikeRepository) DeleteLike(ctx context.Context, accountID, videoID uint) error {
	result := lr.db.WithContext(ctx).Where("account_id = ? AND video_id = ?", accountID, videoID).Delete(&Like{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// 查询点赞
func (lr *LikeRepository) FindLike(ctx context.Context, accountID, videoID uint) (*Like, error) {
	var like Like
	err := lr.db.WithContext(ctx).Where("account_id = ? AND video_id = ?", accountID, videoID).First(&like).Error
	if err != nil {
		return nil, err
	}
	return &like, nil
}

// 查询点赞是否存在
func (lr *LikeRepository) ExistsLike(ctx context.Context, accountID, videoID uint) (bool, error) {
	var count int64
	err := lr.db.WithContext(ctx).Model(&Like{}).Where("account_id = ? AND video_id = ?", accountID, videoID).Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// 批量查询用户对一批视频的点赞状态，返回已点赞的视频 ID 集合
func (lr *LikeRepository) FindLikedVideoIDs(ctx context.Context, accountID uint, videoIDs []uint) (map[uint]bool, error) {
	liked := make(map[uint]bool)
	if len(videoIDs) == 0 {
		return liked, nil
	}

	var rows []Like
	err := lr.db.WithContext(ctx).
		Select("video_id").
		Where("account_id = ? AND video_id IN ?", accountID, videoIDs).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}

	for _, row := range rows {
		liked[row.VideoID] = true
	}
	return liked, nil
}

// 查询视频点赞数
func (lr *LikeRepository) CountByVideoID(ctx context.Context, videoID uint) (int64, error) {
	var count int64
	err := lr.db.WithContext(ctx).Model(&Like{}).Where("video_id = ?", videoID).Count(&count).Error
	return count, err
}

// 查询用户点赞列表
func (lr *LikeRepository) FindByAccountID(ctx context.Context, accountID uint, cursor, limit int) ([]*Like, int64, error) {
	var likes []*Like
	var total int64

	err := lr.db.WithContext(ctx).Model(&Like{}).Where("account_id = ?", accountID).Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	query := lr.db.WithContext(ctx).Where("account_id = ?", accountID).
		Order("created_at DESC").
		Limit(limit)

	if cursor > 0 {
		query = query.Offset(cursor)
	}

	err = query.Find(&likes).Error
	if err != nil {
		return nil, 0, err
	}

	return likes, total, nil
}
