package video

import (
	"context"

	"feedsystem_video_go/internal/message"

	"gorm.io/gorm"
)

// VideoRepo 定义视频仓库接口，用于解耦具体实现
type VideoRepo interface {
	CreateVideo(ctx context.Context, video *Video) error
	FindByID(ctx context.Context, id uint) (*Video, error)
	FindByAccountID(ctx context.Context, accountID uint, page, limit int) ([]*Video, int64, error)
	DeleteVideo(ctx context.Context, id uint) error
	UpdateVideo(ctx context.Context, id uint, updates map[string]interface{}) error
	IncreaseViewCount(ctx context.Context, videoID uint) error
	IncreaseLikeCount(ctx context.Context, videoID uint) error
	DecreaseLikeCount(ctx context.Context, videoID uint) error
	IncreaseCommentCount(ctx context.Context, videoID uint) error
	DecreaseCommentCount(ctx context.Context, videoID uint) error
	FindLatest(ctx context.Context, limit, offset int) ([]*Video, error)
	FindByAccountIDs(ctx context.Context, accountIDs []uint, limit, offset int) ([]*Video, error)
	FindByTag(ctx context.Context, tag string, limit, offset int) ([]*Video, error)
	Search(ctx context.Context, keyword string, limit, offset int) ([]*Video, error)
	FindByIDs(ctx context.Context, ids []uint) ([]*Video, error)
}

type VideoRepository struct {
	db *gorm.DB
}

var _ VideoRepo = (*VideoRepository)(nil)

func NewVideoRepository(db *gorm.DB) *VideoRepository {
	return &VideoRepository{db: db}
}

func (vr *VideoRepository) CreateVideo(ctx context.Context, video *Video) error {
	return vr.db.WithContext(ctx).Create(video).Error
}

func (vr *VideoRepository) FindByID(ctx context.Context, id uint) (*Video, error) {
	var video Video
	if err := vr.db.WithContext(ctx).First(&video, id).Error; err != nil {
		return nil, err
	}
	return &video, nil
}

func (vr *VideoRepository) FindByAccountID(ctx context.Context, accountID uint, page, limit int) ([]*Video, int64, error) {
	var videos []*Video
	var total int64

	offset := (page - 1) * limit

	err := vr.db.WithContext(ctx).Model(&Video{}).Where("author_id = ?", accountID).Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	err = vr.db.WithContext(ctx).Where("author_id = ?", accountID).
		Order("created_at DESC").
		Offset(offset).
		Limit(limit).
		Find(&videos).Error
	if err != nil {
		return nil, 0, err
	}

	return videos, total, nil
}

// DeleteVideo 删除视频及其关联数据：点赞、评论，以及 @提及这条视频下评论时产生的视频消息。
// 这些删除在同一个事务里完成，不会出现视频没了、点赞还在的中间状态。
func (vr *VideoRepository) DeleteVideo(ctx context.Context, id uint) error {
	return vr.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Delete(&Video{}, id)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		if err := tx.Exec("DELETE FROM likes WHERE video_id = ?", id).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM comments WHERE video_id = ?", id).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM messages WHERE video_id = ? AND type = ?", id, message.MessageTypeVideoMention).Error; err != nil {
			return err
		}
		return nil
	})
}

func (vr *VideoRepository) UpdateVideo(ctx context.Context, id uint, updates map[string]interface{}) error {
	return vr.db.WithContext(ctx).Model(&Video{}).Where("id = ?", id).Updates(updates).Error
}

func (vr *VideoRepository) IncreaseViewCount(ctx context.Context, videoID uint) error {
	return vr.db.WithContext(ctx).Model(&Video{}).Where("id = ?", videoID).UpdateColumn("view_count", gorm.Expr("view_count + ?", 1)).Error
}

func (vr *VideoRepository) IncreaseLikeCount(ctx context.Context, videoID uint) error {
	return vr.db.WithContext(ctx).Model(&Video{}).Where("id = ?", videoID).UpdateColumn("like_count", gorm.Expr("like_count + ?", 1)).Error
}

func (vr *VideoRepository) DecreaseLikeCount(ctx context.Context, videoID uint) error {
	return vr.db.WithContext(ctx).Model(&Video{}).Where("id = ?", videoID).UpdateColumn("like_count", gorm.Expr("like_count - ?", 1)).Error
}

func (vr *VideoRepository) IncreaseCommentCount(ctx context.Context, videoID uint) error {
	return vr.db.WithContext(ctx).Model(&Video{}).Where("id = ?", videoID).UpdateColumn("comment_count", gorm.Expr("comment_count + ?", 1)).Error
}

func (vr *VideoRepository) DecreaseCommentCount(ctx context.Context, videoID uint) error {
	return vr.db.WithContext(ctx).Model(&Video{}).Where("id = ?", videoID).UpdateColumn("comment_count", gorm.Expr("comment_count - ?", 1)).Error
}

// FindLatest 按发布时间倒序取公开视频。offset 是已经翻过的条数，供“最新”流翻页使用；
// created_at 相同的视频按 id 倒序，保证翻页顺序稳定。
func (vr *VideoRepository) FindLatest(ctx context.Context, limit, offset int) ([]*Video, error) {
	if offset < 0 {
		offset = 0
	}
	var videos []*Video
	err := vr.db.WithContext(ctx).
		Where("(visibility = ? OR visibility IS NULL OR visibility = '')", VisibilityPublic).
		Order("created_at DESC, id DESC").
		Offset(offset).
		Limit(limit).
		Find(&videos).Error
	return videos, err
}

// FindByAccountIDs 批量查询多个用户的视频
func (vr *VideoRepository) FindByAccountIDs(ctx context.Context, accountIDs []uint, limit, offset int) ([]*Video, error) {
	var videos []*Video
	err := vr.db.WithContext(ctx).
		Where("author_id IN ?", accountIDs).
		Where("(visibility = ? OR visibility IS NULL OR visibility = '')", VisibilityPublic).
		Order("created_at DESC").
		Offset(offset).
		Limit(limit).
		Find(&videos).Error
	return videos, err
}

// FindByTag 按标签查询视频（精确匹配完整标签）
func (vr *VideoRepository) FindByTag(ctx context.Context, tag string, limit, offset int) ([]*Video, error) {
	var videos []*Video
	err := vr.db.WithContext(ctx).
		Where("tags = ? OR tags LIKE ? OR tags LIKE ? OR tags LIKE ?",
			tag,           // 标签本身
			tag+",%",      // 标签在开头
			"%,"+tag+",%", // 标签在中间
			"%,"+tag).     // 标签在结尾
		Where("(visibility = ? OR visibility IS NULL OR visibility = '')", VisibilityPublic).
		Order("created_at DESC").
		Offset(offset).
		Limit(limit).
		Find(&videos).Error
	return videos, err
}

// Search 搜索视频（按标题、描述、标签模糊匹配）
func (vr *VideoRepository) Search(ctx context.Context, keyword string, limit, offset int) ([]*Video, error) {
	var videos []*Video
	err := vr.db.WithContext(ctx).
		Where("title LIKE ? OR description LIKE ? OR tags LIKE ?",
			"%"+keyword+"%",
			"%"+keyword+"%",
			"%"+keyword+"%").
		Where("(visibility = ? OR visibility IS NULL OR visibility = '')", VisibilityPublic).
		Order("created_at DESC").
		Offset(offset).
		Limit(limit).
		Find(&videos).Error
	return videos, err
}

// FindByIDs 批量查询视频
func (vr *VideoRepository) FindByIDs(ctx context.Context, ids []uint) ([]*Video, error) {
	var videos []*Video
	if len(ids) == 0 {
		return videos, nil
	}
	err := vr.db.WithContext(ctx).
		Where("id IN ?", ids).
		Where("(visibility = ? OR visibility IS NULL OR visibility = '')", VisibilityPublic).
		Find(&videos).Error
	return videos, err
}
