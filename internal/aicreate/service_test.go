package aicreate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"feedsystem_video_go/internal/ai"
	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/comment"
	"feedsystem_video_go/internal/video"

	"gorm.io/gorm"
)

type stubProvider struct {
	draftText string
	replyText string
	draftErr  error
	replyErr  error
	calls     int
}

func (p *stubProvider) Name() string { return "stub" }

func (p *stubProvider) Chat(_ context.Context, req ai.ChatRequest) (ai.ChatResponse, error) {
	p.calls++
	switch req.Task {
	case "creator.draft":
		if p.draftErr != nil {
			return ai.ChatResponse{}, p.draftErr
		}
		return ai.ChatResponse{Text: p.draftText, Provider: "stub", Model: "stub-v1"}, nil
	case "comment.reply":
		if p.replyErr != nil {
			return ai.ChatResponse{}, p.replyErr
		}
		return ai.ChatResponse{Text: p.replyText, Provider: "stub", Model: "stub-v1"}, nil
	default:
		return ai.ChatResponse{}, fmt.Errorf("unexpected task %q", req.Task)
	}
}

func (p *stubProvider) ChatStream(context.Context, ai.ChatRequest, func(string) error) error {
	return errors.New("not used")
}

func (p *stubProvider) Embed(context.Context, []string) ([][]float32, error) {
	return nil, errors.New("not used")
}

type stubVideos struct {
	items map[uint]*video.Video
}

func (s *stubVideos) FindByID(_ context.Context, id uint) (*video.Video, error) {
	item, ok := s.items[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return item, nil
}

type stubComments struct {
	items map[uint]*comment.Comment
}

func (s *stubComments) FindByID(_ context.Context, id uint) (*comment.Comment, error) {
	item, ok := s.items[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return item, nil
}

func newTestService(provider ai.Provider) *Service {
	return NewService(provider, &stubVideos{items: map[uint]*video.Video{
		1: {ID: 1, AccountID: 7, Title: "海边露营", Description: "记录一次露营", Tags: "露营,户外"},
		2: {ID: 2, AccountID: 8, Title: "别人的视频"},
	}}, &stubComments{items: map[uint]*comment.Comment{
		10: {ID: 10, VideoID: 1, AccountID: 99, Content: "请问这个帐篷在哪里买的？"},
		11: {ID: 11, VideoID: 2, AccountID: 99, Content: "拍得不错"},
	}}, nil, "stub-model")
}

func TestSuggestDraft_SanitizesModelOutput(t *testing.T) {
	longTitle := strings.Repeat("长", 40)
	provider := &stubProvider{draftText: fmt.Sprintf(
		`{"title":%q,"description":"一段简介","tags":["露营","露营","#户外","","很长很长很长很长很长很长很长的标签","帐篷","海边","多余"]}`,
		longTitle,
	)}
	service := newTestService(provider)

	result, err := service.SuggestDraft(context.Background(), 7, DraftInput{Title: "我的露营"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if got := len([]rune(result.Draft.Title)); got != maxTitleRunes {
		t.Fatalf("title should be truncated to %d runes, got %d (%q)", maxTitleRunes, got, result.Draft.Title)
	}
	if len(result.Draft.Tags) != maxTags {
		t.Fatalf("tags should be capped at %d, got %v", maxTags, result.Draft.Tags)
	}
	seen := map[string]bool{}
	for _, tag := range result.Draft.Tags {
		if seen[tag] {
			t.Fatalf("duplicate tag kept: %v", result.Draft.Tags)
		}
		seen[tag] = true
		if len([]rune(tag)) > maxTagRunes {
			t.Fatalf("tag too long: %q", tag)
		}
	}
	if result.Provider != "stub" || result.PromptVersion != DraftPromptVersion || !result.RequiresUserConfirmation {
		t.Fatalf("metadata not preserved: %+v", result)
	}
}

func TestSuggestDraft_RequiresSeed(t *testing.T) {
	service := newTestService(&stubProvider{})

	_, err := service.SuggestDraft(context.Background(), 7, DraftInput{Title: "  "})
	if !errors.Is(err, apierror.ErrValidation) {
		t.Fatalf("expected ErrValidation, got %v", err)
	}
}

func TestSuggestDraft_InvalidJSON(t *testing.T) {
	service := newTestService(&stubProvider{draftText: "这不是 JSON"})

	_, err := service.SuggestDraft(context.Background(), 7, DraftInput{Title: "露营"})
	if !errors.Is(err, ErrInvalidDraft) {
		t.Fatalf("expected ErrInvalidDraft, got %v", err)
	}
}

func TestSuggestVideoDraft_ChecksOwnership(t *testing.T) {
	service := newTestService(&stubProvider{
		draftText: `{"title":"新标题","description":"新简介","tags":["露营"]}`,
	})

	_, err := service.SuggestVideoDraft(context.Background(), 8, 1)
	if !errors.Is(err, apierror.ErrAccessDenied) {
		t.Fatalf("expected ErrAccessDenied, got %v", err)
	}

	result, err := service.SuggestVideoDraft(context.Background(), 7, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.VideoID != 1 || result.Status != "ready" || result.Draft.Title != "新标题" {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestSuggestVideoDraft_NotFound(t *testing.T) {
	service := newTestService(&stubProvider{})

	_, err := service.SuggestVideoDraft(context.Background(), 7, 999)
	if !errors.Is(err, apierror.ErrVideoNotFound) {
		t.Fatalf("expected ErrVideoNotFound, got %v", err)
	}
}

func TestSuggestCommentReply_ChecksOwnership(t *testing.T) {
	provider := &stubProvider{replyText: `{"reply":"谢谢喜欢","tone":"friendly"}`}
	service := newTestService(provider)

	_, err := service.SuggestCommentReply(context.Background(), 7, 11)
	if !errors.Is(err, apierror.ErrAccessDenied) {
		t.Fatalf("expected ErrAccessDenied, got %v", err)
	}

	result, err := service.SuggestCommentReply(context.Background(), 7, 10)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Reply != "谢谢喜欢" || result.Tone != "friendly" || !result.RequiresUserConfirmation {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestSuggestCommentReply_PlainTextFallback(t *testing.T) {
	service := newTestService(&stubProvider{replyText: "谢谢你的支持，欢迎常来！"})

	result, err := service.SuggestCommentReply(context.Background(), 7, 10)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Reply != "谢谢你的支持，欢迎常来！" || result.Tone != "neutral" {
		t.Fatalf("unexpected fallback result: %+v", result)
	}
}

func TestSuggestCommentReply_EmptyOutput(t *testing.T) {
	service := newTestService(&stubProvider{replyText: "  "})

	_, err := service.SuggestCommentReply(context.Background(), 7, 10)
	if !errors.Is(err, ErrInvalidDraft) {
		t.Fatalf("expected ErrInvalidDraft, got %v", err)
	}
}

func TestSuggestDraft_RateLimited(t *testing.T) {
	service := newTestService(&stubProvider{
		draftText: `{"title":"标题","description":"简介","tags":["露营"]}`,
	})
	ctx := context.Background()

	for i := 0; i < suggestionLimit; i++ {
		if _, err := service.SuggestDraft(ctx, 7, DraftInput{Title: "露营"}); err != nil {
			t.Fatalf("call %d should succeed: %v", i+1, err)
		}
	}
	_, err := service.SuggestDraft(ctx, 7, DraftInput{Title: "露营"})
	if !errors.Is(err, apierror.ErrSystemBusy) {
		t.Fatalf("expected rate limit ErrSystemBusy, got %v", err)
	}

	// 其他账号不受影响
	if _, err := service.SuggestDraft(ctx, 8, DraftInput{Title: "露营"}); err != nil {
		t.Fatalf("another account should not be limited: %v", err)
	}
}
