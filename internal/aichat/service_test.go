package aichat

import (
	"context"
	"errors"
	"strings"
	"testing"

	"feedsystem_video_go/internal/ai"
	"feedsystem_video_go/internal/video"
	"feedsystem_video_go/internal/videoai"
)

type stubProvider struct {
	rewriteText string
	rewriteErr  error
	chunks      []string
	streamErr   error
	streamCalls int
	answerReq   ai.ChatRequest
	embedCalls  int
}

func (p *stubProvider) Name() string { return "stub" }

func (p *stubProvider) Chat(_ context.Context, _ ai.ChatRequest) (ai.ChatResponse, error) {
	if p.rewriteErr != nil {
		return ai.ChatResponse{}, p.rewriteErr
	}
	return ai.ChatResponse{Text: p.rewriteText, Provider: "stub", Model: "stub-v1"}, nil
}

func (p *stubProvider) ChatStream(ctx context.Context, req ai.ChatRequest, onDelta func(string) error) error {
	p.streamCalls++
	p.answerReq = req
	if p.streamErr != nil {
		return p.streamErr
	}
	for _, chunk := range p.chunks {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := onDelta(chunk); err != nil {
			return err
		}
	}
	return nil
}

func (p *stubProvider) Embed(_ context.Context, texts []string) ([][]float32, error) {
	p.embedCalls++
	return make([][]float32, len(texts)), nil
}

type stubSearcher struct {
	results map[string][]uint
	calls   []string
	err     error
}

func (s *stubSearcher) Search(_ context.Context, keyword string, _ int) ([]uint, error) {
	s.calls = append(s.calls, keyword)
	if s.err != nil {
		return nil, s.err
	}
	return s.results[keyword], nil
}

type stubVideoRepo struct {
	videos map[uint]*video.Video
}

func (s *stubVideoRepo) FindByIDs(_ context.Context, ids []uint) ([]*video.Video, error) {
	result := make([]*video.Video, 0, len(ids))
	for _, id := range ids {
		if item, ok := s.videos[id]; ok {
			result = append(result, item)
		}
	}
	return result, nil
}

type stubMetaRepo struct {
	metas map[uint]*videoai.VideoAIMeta
}

func (s *stubMetaRepo) FindByVideoIDs(_ context.Context, ids []uint) ([]*videoai.VideoAIMeta, error) {
	result := make([]*videoai.VideoAIMeta, 0, len(ids))
	for _, id := range ids {
		if meta, ok := s.metas[id]; ok {
			result = append(result, meta)
		}
	}
	return result, nil
}

type capturedEvent struct {
	name string
	data any
}

func newTestService(provider ai.Provider, searcher Searcher) (*Service, *stubVideoRepo) {
	videos := &stubVideoRepo{videos: map[uint]*video.Video{
		1: {ID: 1, Title: "海边露营", Username: "小明", CoverURL: "cover1.jpg", Duration: 60},
		2: {ID: 2, Title: "露营装备清单", Username: "小红", CoverURL: "cover2.jpg", Duration: 90},
	}}
	metas := &stubMetaRepo{metas: map[uint]*videoai.VideoAIMeta{
		1: {VideoID: 1, Summary: "海边露营的完整记录。", Tags: `["露营","户外"]`},
	}}
	return NewService(provider, searcher, videos, metas, "stub-model"), videos
}

func collect(t *testing.T, service *Service, question string) ([]capturedEvent, string, []Card, map[string]any) {
	t.Helper()
	var events []capturedEvent
	var deltas strings.Builder
	var cards []Card
	var done map[string]any

	err := service.Stream(context.Background(), Request{Question: question}, func(event string, payload any) error {
		events = append(events, capturedEvent{name: event, data: payload})
		switch event {
		case "delta":
			deltas.WriteString(payload.(map[string]string)["text"])
		case "cards":
			cards = payload.(map[string]any)["items"].([]Card)
		case "done":
			done = payload.(map[string]any)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	return events, deltas.String(), cards, done
}

func TestStream_RewriteFailureFallsBackToQuestion(t *testing.T) {
	question := "有没有海边露营的视频"
	provider := &stubProvider{rewriteErr: errors.New("model down"), chunks: []string{"推荐 ", "[[1]]"}}
	searcher := &stubSearcher{results: map[string][]uint{question: {1}}}
	service, _ := newTestService(provider, searcher)

	events, deltas, cards, done := collect(t, service, question)

	if len(searcher.calls) != 1 || searcher.calls[0] != question {
		t.Fatalf("rewrite failure should search original question, calls=%v", searcher.calls)
	}
	if len(cards) != 1 || cards[0].VideoID != 1 || cards[0].Title != "海边露营" {
		t.Fatalf("unexpected cards: %+v", cards)
	}
	if cards[0].Tags != "露营、户外" || cards[0].Summary != "海边露营的完整记录。" {
		t.Fatalf("card meta not filled: %+v", cards[0])
	}
	if !strings.Contains(deltas, "[[1]]") {
		t.Fatalf("expected allowed citation kept, got %q", deltas)
	}
	if done["dropped_citations"].(int) != 0 {
		t.Fatalf("expected no dropped citations, got %v", done["dropped_citations"])
	}
	// meta → intent → cards → delta → done 的顺序是前端渲染的前提
	if len(events) < 5 || events[0].name != "meta" || events[1].name != "intent" || events[2].name != "cards" || events[len(events)-1].name != "done" {
		t.Fatalf("unexpected event order: %+v", events)
	}
}

func TestStream_FiltersOutOfSetCitations(t *testing.T) {
	provider := &stubProvider{
		rewriteText: "露营",
		chunks:      []string{"看 ", "[[1", "]]", " 和 [[99]] 都不错"},
	}
	searcher := &stubSearcher{results: map[string][]uint{"露营": {1}}}
	service, _ := newTestService(provider, searcher)

	_, deltas, _, done := collect(t, service, "露营相关视频")

	if !strings.Contains(deltas, "[[1]]") {
		t.Fatalf("allowed citation should be kept, got %q", deltas)
	}
	if strings.Contains(deltas, "99") {
		t.Fatalf("out-of-set citation should be removed, got %q", deltas)
	}
	if done["dropped_citations"].(int) != 1 {
		t.Fatalf("expected 1 dropped citation, got %v", done["dropped_citations"])
	}
}

func TestStream_EmptyRecallSkipsModel(t *testing.T) {
	provider := &stubProvider{rewriteText: "露营"}
	searcher := &stubSearcher{results: map[string][]uint{}}
	service, _ := newTestService(provider, searcher)

	_, deltas, cards, done := collect(t, service, "有没有海边露营的视频")

	if len(searcher.calls) != 2 {
		t.Fatalf("empty recall should retry original question, calls=%v", searcher.calls)
	}
	if provider.streamCalls != 0 {
		t.Fatalf("empty recall should not call model, calls=%d", provider.streamCalls)
	}
	if len(cards) != 0 {
		t.Fatalf("expected no cards, got %+v", cards)
	}
	if deltas != emptyAnswer {
		t.Fatalf("expected canned answer, got %q", deltas)
	}
	if done["dropped_citations"].(int) != 0 {
		t.Fatalf("expected 0 dropped, got %v", done["dropped_citations"])
	}
}

func TestStream_SanitizesRewrittenKeywords(t *testing.T) {
	provider := &stubProvider{
		rewriteText: "关键词：露营 装备\n解释文字不应进入检索",
		chunks:      []string{"ok"},
	}
	searcher := &stubSearcher{results: map[string][]uint{"露营 装备": {1}}}
	service, _ := newTestService(provider, searcher)

	_, _, cards, _ := collect(t, service, "我想看看露营要带什么东西")

	if len(searcher.calls) != 1 || searcher.calls[0] != "露营 装备" {
		t.Fatalf("keywords not sanitized, calls=%v", searcher.calls)
	}
	if len(cards) != 1 {
		t.Fatalf("expected card for sanitized keyword, got %+v", cards)
	}
}

func TestStream_EmptyQuestionRejected(t *testing.T) {
	provider := &stubProvider{}
	service, _ := newTestService(provider, &stubSearcher{})

	err := service.Stream(context.Background(), Request{Question: "   "}, func(string, any) error { return nil })
	if !errors.Is(err, ErrInvalidQuestion) {
		t.Fatalf("expected ErrInvalidQuestion, got %v", err)
	}
}

func TestCitationFilter_PartialMarkerAcrossChunks(t *testing.T) {
	filter := newCitationFilter([]Card{{VideoID: 12}})

	if got := filter.Write("参考 "); got != "参考 " {
		t.Fatalf("unexpected first write: %q", got)
	}
	if got := filter.Write("[["); got != "" {
		t.Fatalf("partial marker should be buffered, got %q", got)
	}
	if got := filter.Write("12"); got != "" {
		t.Fatalf("partial marker should be buffered, got %q", got)
	}
	if got := filter.Write("]] 这段"); got != "[[12]] 这段" {
		t.Fatalf("unexpected final write: %q", got)
	}
	if tail := filter.Flush(); tail != "" {
		t.Fatalf("expected empty tail, got %q", tail)
	}
	if filter.Dropped() != 0 {
		t.Fatalf("expected 0 dropped, got %d", filter.Dropped())
	}
}

func TestCitationFilter_KeepsNonNumericBrackets(t *testing.T) {
	filter := newCitationFilter([]Card{{VideoID: 1}})
	text := filter.Write("说明 [[步骤一]] 再继续")
	if !strings.Contains(text, "[[步骤一]]") {
		t.Fatalf("non-numeric marker should be kept, got %q", text)
	}
	if filter.Dropped() != 0 {
		t.Fatalf("expected 0 dropped, got %d", filter.Dropped())
	}
}
