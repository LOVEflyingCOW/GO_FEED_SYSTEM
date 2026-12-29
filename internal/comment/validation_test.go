package comment

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/video"

	"github.com/stretchr/testify/assert"
)

func TestCreateComment_Validation(t *testing.T) {
	svc, commentRepo, accountRepo, videoRepo := newTestService()
	ctx := context.Background()
	acc, err := accountRepo.FindByUsername(ctx, "user1")
	assert.NoError(t, err)

	// 另一个视频下的评论，用来验证不能跨视频回复
	assert.NoError(t, videoRepo.CreateVideo(ctx, &video.Video{ID: 101, Title: "another video"}))
	otherRoot := &Comment{AccountID: acc.ID, VideoID: 101, Content: "on another video"}
	assert.NoError(t, commentRepo.CreateCommentAndCount(ctx, otherRoot))
	root, err := svc.CreateComment(ctx, acc.ID, 100, "root", 0)
	assert.NoError(t, err)

	cases := []struct {
		name     string
		content  string
		replyTo  uint
		wantErr  error
		wantCode int
	}{
		{"blank content", "   ", 0, apierror.ErrContentRequired, http.StatusBadRequest},
		{"too long", strings.Repeat("字", MaxContentLength+1), 0, apierror.ErrContentTooLong, http.StatusBadRequest},
		{"reply across videos", "reply", otherRoot.ID, apierror.ErrReplyVideoMismatch, http.StatusBadRequest},
		{"reply to missing comment", "reply", 99999, apierror.ErrReplyToNotFound, http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.CreateComment(ctx, acc.ID, 100, tc.content, tc.replyTo)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("CreateComment() err = %v, want %v", err, tc.wantErr)
			}
			if got := apierror.ClassifyHTTPStatus(err); got != tc.wantCode {
				t.Fatalf("status = %d, want %d", got, tc.wantCode)
			}
		})
	}

	// 同一视频内的回复，以及上限长度的内容，都可以发布
	_, err = svc.CreateComment(ctx, acc.ID, 100, "reply in the same video", root.ID)
	assert.NoError(t, err)
	_, err = svc.CreateComment(ctx, acc.ID, 100, strings.Repeat("字", MaxContentLength), 0)
	assert.NoError(t, err)
}

// 删除别人的评论是权限问题：403，而不是表示“未登录”的 401。
func TestDeleteComment_WrongUserIsForbidden(t *testing.T) {
	svc, commentRepo, accountRepo, _ := newTestService()
	ctx := context.Background()
	owner, _ := accountRepo.FindByUsername(ctx, "user1")
	other, _ := accountRepo.FindByUsername(ctx, "user2")

	c := &Comment{AccountID: owner.ID, VideoID: 100, Content: "mine"}
	assert.NoError(t, commentRepo.CreateCommentAndCount(ctx, c))

	err := svc.DeleteComment(ctx, c.ID, other.ID)
	assert.ErrorIs(t, err, apierror.ErrAccessDenied)
	assert.Equal(t, http.StatusForbidden, apierror.ClassifyHTTPStatus(err))
	// 评论仍然存在
	_, findErr := commentRepo.FindByID(ctx, c.ID)
	assert.NoError(t, findErr)
}
