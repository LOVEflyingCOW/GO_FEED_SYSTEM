package like

import (
	"context"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// LikeRepo 定义点赞仓库接口，用于解耦具体实现
type LikeRepo interface {
	// CreateLikeAndCount 插入点赞并在同一个事务里给视频点赞数加一；重复点赞不插入也不计数，返回 false。
	CreateLikeAndCount(ctx context.Context, like *Like) (bool, error)
	// DeleteLikeAndCount 删除点赞并在同一个事务里给视频点赞数减一；没有这条点赞时返回 false。
	DeleteLikeAndCount(ctx context.Context, accountID, videoID uint) (bool, error)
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

// CreateLikeAndCount 插入点赞并累加计数。
// (account_id, video_id) 上有唯一索引，重复点赞不会落库并返回 false；计数只在真正插入时加一，
// 且和插入在同一个事务里：不会出现点赞记录写进去了、计数没加上（或反过来）的中间状态。
func (lr *LikeRepository) CreateLikeAndCount(ctx context.Context, like *Like) (bool, error) {
	inserted := false
	err := lr.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(like)
		if result.Error != nil {
			return result.Error
		}
		inserted = result.RowsAffected > 0
		if !inserted {
			return nil
		}
		return tx.Exec("UPDATE videos SET like_count = like_count + 1 WHERE id = ?", like.VideoID).Error
	})
	return inserted, err
}

// DeleteLikeAndCount 删除点赞并递减计数（计数不会减到负数），同样在一个事务里。
func (lr *LikeRepository) DeleteLikeAndCount(ctx context.Context, accountID, videoID uint) (bool, error) {
	deleted := false
	err := lr.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Where("account_id = ? AND video_id = ?", accountID, videoID).Delete(&Like{})
		if result.Error != nil {
			return result.Error
		}
		deleted = result.RowsAffected > 0
		if !deleted {
			return nil
		}
		return tx.Exec("UPDATE videos SET like_count = CASE WHEN like_count > 0 THEN like_count - 1 ELSE 0 END WHERE id = ?", videoID).Error
	})
	return deleted, err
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
