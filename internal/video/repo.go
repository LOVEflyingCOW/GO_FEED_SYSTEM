package video

import (
	"context"
	"time"

	"feedsystem_video_go/internal/pkg/dbutil"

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
	FindLatestBefore(ctx context.Context, limit int, beforeCreatedAt time.Time, beforeID uint) ([]*Video, error)
	FindByAccountIDs(ctx context.Context, accountIDs []uint, limit, offset int) ([]*Video, error)
	FindByAccountIDsBefore(ctx context.Context, accountIDs []uint, limit int, beforeCreatedAt time.Time, beforeID uint) ([]*Video, error)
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
		Order("created_at DESC, id DESC").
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

// FindLatestBefore 是 FindLatest 的键集翻页：只取严格早于 (beforeCreatedAt, beforeID) 的视频。
func (vr *VideoRepository) FindLatestBefore(ctx context.Context, limit int, beforeCreatedAt time.Time, beforeID uint) ([]*Video, error) {
	var videos []*Video
	err := vr.db.WithContext(ctx).
		Where("(visibility = ? OR visibility IS NULL OR visibility = '')", VisibilityPublic).
		Where("(created_at < ? OR (created_at = ? AND id < ?))", beforeCreatedAt, beforeCreatedAt, beforeID).
		Order("created_at DESC, id DESC").
		Limit(limit).
		Find(&videos).Error
	return videos, err
}

// FindByAccountIDsBefore 是 FindByAccountIDs 的键集翻页。
func (vr *VideoRepository) FindByAccountIDsBefore(ctx context.Context, accountIDs []uint, limit int, beforeCreatedAt time.Time, beforeID uint) ([]*Video, error) {
	var videos []*Video
	if len(accountIDs) == 0 {
		return videos, nil
	}
	err := vr.db.WithContext(ctx).
		Where("author_id IN ?", accountIDs).
		Where("(visibility = ? OR visibility IS NULL OR visibility = '')", VisibilityPublic).
		Where("(created_at < ? OR (created_at = ? AND id < ?))", beforeCreatedAt, beforeCreatedAt, beforeID).
		Order("created_at DESC, id DESC").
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
		Order("created_at DESC, id DESC").
		Offset(offset).
		Limit(limit).
		Find(&videos).Error
	return videos, err
}

// FindByTag 按标签查询视频（精确匹配完整标签）
func (vr *VideoRepository) FindByTag(ctx context.Context, tag string, limit, offset int) ([]*Video, error) {
	var videos []*Video
	err := vr.db.WithContext(ctx).
		Where("tags = ? OR "+dbutil.LikeExpr("tags")+" OR "+dbutil.LikeExpr("tags")+" OR "+dbutil.LikeExpr("tags"),
			tag,                              // 标签本身
			dbutil.EscapeLike(tag)+",%",      // 标签在开头
			"%,"+dbutil.EscapeLike(tag)+",%", // 标签在中间
			"%,"+dbutil.EscapeLike(tag)).     // 标签在结尾
		Where("(visibility = ? OR visibility IS NULL OR visibility = '')", VisibilityPublic).
		Order("created_at DESC, id DESC").
		Offset(offset).
		Limit(limit).
		Find(&videos).Error
	return videos, err
}

// Search 搜索视频（按标题、描述、标签模糊匹配）
func (vr *VideoRepository) Search(ctx context.Context, keyword string, limit, offset int) ([]*Video, error) {
	var videos []*Video
	err := vr.db.WithContext(ctx).
		Where("("+dbutil.LikeExpr("title")+" OR "+dbutil.LikeExpr("description")+" OR "+dbutil.LikeExpr("tags")+")",
			dbutil.ContainsPattern(keyword),
			dbutil.ContainsPattern(keyword),
			dbutil.ContainsPattern(keyword)).
		Where("(visibility = ? OR visibility IS NULL OR visibility = '')", VisibilityPublic).
		Order("created_at DESC, id DESC").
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

// CountByAuthor 统计用户的视频数量；publicOnly 为 true 时只数公开视频（访客视角），
// 为 false 时连私有、仅自己可见的也算上（本人视角）。
func (vr *VideoRepository) CountByAuthor(ctx context.Context, authorID uint, publicOnly bool) (int64, error) {
	query := vr.db.WithContext(ctx).Model(&Video{}).Where("author_id = ?", authorID)
	if publicOnly {
		query = query.Where("(visibility = ? OR visibility IS NULL OR visibility = '')", VisibilityPublic)
	}
	var count int64
	err := query.Count(&count).Error
	return count, err
}

// CountLikesReceived 统计用户的视频一共收到的点赞数。
func (vr *VideoRepository) CountLikesReceived(ctx context.Context, authorID uint) (int64, error) {
	var count int64
	err := vr.db.WithContext(ctx).Table("likes").
		Joins("JOIN videos ON videos.id = likes.video_id").
		Where("videos.author_id = ?", authorID).
		Count(&count).Error
	return count, err
}
