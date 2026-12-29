package worker

import (
	"context"

	"feedsystem_video_go/internal/comment"
	"feedsystem_video_go/internal/video"

	"gorm.io/gorm"
)

// videoFinder / commentFinder 是查作者所需的最小仓库能力。
type videoFinder interface {
	FindByID(ctx context.Context, id uint) (*video.Video, error)
}

type commentFinder interface {
	FindByID(ctx context.Context, id uint) (*comment.Comment, error)
}

// RepoCommentTargets 用视频仓库和评论仓库回答“评论通知该发给谁”。
type RepoCommentTargets struct {
	videos   videoFinder
	comments commentFinder
}

func NewRepoCommentTargets(videos videoFinder, comments commentFinder) *RepoCommentTargets {
	return &RepoCommentTargets{videos: videos, comments: comments}
}

func (t *RepoCommentTargets) VideoAuthor(ctx context.Context, videoID uint) (uint, error) {
	v, err := t.videos.FindByID(ctx, videoID)
	if err != nil {
		return 0, err
	}
	if v == nil {
		return 0, gorm.ErrRecordNotFound
	}
	return v.AccountID, err
}

func (t *RepoCommentTargets) CommentAuthor(ctx context.Context, commentID uint) (uint, error) {
	c, err := t.comments.FindByID(ctx, commentID)
	if err != nil {
		return 0, err
	}
	if c == nil {
		return 0, gorm.ErrRecordNotFound
	}
	return c.AccountID, err
}

var _ CommentTargets = (*RepoCommentTargets)(nil)
