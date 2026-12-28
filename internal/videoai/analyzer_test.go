package videoai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"feedsystem_video_go/internal/ai"
	"feedsystem_video_go/internal/video"
)

type fakeRepo struct {
	meta     *VideoAIMeta
	statuses []string
	errMsg   string
}

func (f *fakeRepo) Upsert(_ context.Context, meta *VideoAIMeta) error {
	f.meta = meta
	return nil
}

func (f *fakeRepo) FindByVideoID(_ context.Context, _ uint) (*VideoAIMeta, error) {
	if f.meta == nil {
		return nil, errors.New("not found")
	}
	return f.meta, nil
}

func (f *fakeRepo) FindByVideoIDs(_ context.Context, _ []uint) ([]*VideoAIMeta, error) {
	if f.meta == nil {
		return []*VideoAIMeta{}, nil
	}
	return []*VideoAIMeta{f.meta}, nil
}

func (f *fakeRepo) UpdateStatus(_ context.Context, _ uint, status, errMsg string) error {
	f.statuses = append(f.statuses, status)
	f.errMsg = errMsg
	return nil
}

type fakeVideos struct {
	item *video.Video
	err  error
}

func (f *fakeVideos) FindByID(_ context.Context, _ uint) (*video.Video, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.item, nil
}

type stubProvider struct {
	text     string
	err      error
	lastReq  ai.ChatRequest
	callTime int
}

func (s *stubProvider) Name() string { return "stub" }

func (s *stubProvider) Chat(_ context.Context, req ai.ChatRequest) (ai.ChatResponse, error) {
	s.callTime++
	s.lastReq = req
	if s.err != nil {
		return ai.ChatResponse{}, s.err
	}
	return ai.ChatResponse{Text: s.text, Provider: "stub", Model: "stub-v1"}, nil
}

func (s *stubProvider) ChatStream(_ context.Context, _ ai.ChatRequest, onDelta func(string) error) error {
	return onDelta("stub")
}

func (s *stubProvider) Embed(_ context.Context, texts []string) ([][]float32, error) {
	return make([][]float32, len(texts)), nil
}

func newTestAnalyzer(t *testing.T, provider ai.Provider, videos VideoReader, repo Repo) *Analyzer {
	t.Helper()
	return NewAnalyzer(provider, videos, repo, t.TempDir(), "")
}

func TestAnalyze_Success(t *testing.T) {
	repo := &fakeRepo{}
	videos := &fakeVideos{item: &video.Video{ID: 42, Title: "海边露营", Description: "两天一夜", Tags: "露营,旅行"}}
	provider := &stubProvider{text: "```json\n{\"tags\":[\"露营\",\"旅行\"],\"summary\":\"海边露营记录\",\"quality_score\":88,\"quality_reason\":\"信息完整\"}\n```"}

	analyzer := newTestAnalyzer(t, provider, videos, repo)
	if err := analyzer.Analyze(context.Background(), 42); err != nil {
		t.Fatalf("analyze failed: %v", err)
	}

	if repo.meta == nil || repo.meta.Status != StatusDone {
		t.Fatalf("expected done meta, got %+v", repo.meta)
	}
	if repo.meta.QualityScore != 88 {
		t.Fatalf("expected score 88, got %d", repo.meta.QualityScore)
	}
	if repo.meta.PromptVersion != PromptVersion || repo.meta.Provider != "stub" {
		t.Fatalf("meta should carry provider and prompt version: %+v", repo.meta)
	}

	var tags []string
	if err := json.Unmarshal([]byte(repo.meta.Tags), &tags); err != nil {
		t.Fatalf("tags should be valid JSON: %v", err)
	}
	if len(tags) != 2 {
		t.Fatalf("expected 2 tags, got %v", tags)
	}
	if repo.statuses[0] != StatusProcessing {
		t.Fatalf("first status should be processing, got %v", repo.statuses)
	}
}

func TestAnalyze_InvalidJSON(t *testing.T) {
	repo := &fakeRepo{}
	videos := &fakeVideos{item: &video.Video{ID: 1, Title: "t"}}
	provider := &stubProvider{text: "这不是 JSON"}

	analyzer := newTestAnalyzer(t, provider, videos, repo)
	if err := analyzer.Analyze(context.Background(), 1); err == nil {
		t.Fatal("expected error for invalid json")
	}
	if repo.meta != nil {
		t.Fatal("invalid output must not be persisted as done")
	}
	last := repo.statuses[len(repo.statuses)-1]
	if last != StatusFailed {
		t.Fatalf("expected failed status, got %s", last)
	}
}

func TestAnalyze_OutOfRangeScoreRejected(t *testing.T) {
	repo := &fakeRepo{}
	videos := &fakeVideos{item: &video.Video{ID: 1, Title: "t"}}
	provider := &stubProvider{text: `{"tags":["a"],"summary":"s","quality_score":120,"quality_reason":"r"}`}

	analyzer := newTestAnalyzer(t, provider, videos, repo)
	if err := analyzer.Analyze(context.Background(), 1); err == nil {
		t.Fatal("score 120 should be rejected")
	}
	if repo.statuses[len(repo.statuses)-1] != StatusFailed {
		t.Fatal("invalid score should be marked failed")
	}
}

func TestAnalyze_VideoNotFound(t *testing.T) {
	repo := &fakeRepo{}
	videos := &fakeVideos{err: errors.New("record not found")}
	provider := &stubProvider{text: "{}"}

	analyzer := newTestAnalyzer(t, provider, videos, repo)
	if err := analyzer.Analyze(context.Background(), 9); err == nil {
		t.Fatal("expected error when video is missing")
	}
	if provider.callTime != 0 {
		t.Fatal("provider must not be called when video is missing")
	}
	if repo.statuses[len(repo.statuses)-1] != StatusFailed {
		t.Fatal("missing video should be marked failed")
	}
}

func TestAnalyze_CoverIsEncoded(t *testing.T) {
	dir := t.TempDir()
	coverName := "cover.jpg"
	if err := os.WriteFile(filepath.Join(dir, coverName), []byte("fake-image-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}

	repo := &fakeRepo{}
	videos := &fakeVideos{item: &video.Video{ID: 3, Title: "t", CoverPath: coverName}}
	provider := &stubProvider{text: `{"tags":["a"],"summary":"s","quality_score":50,"quality_reason":"r"}`}

	analyzer := NewAnalyzer(provider, videos, repo, dir, "qwen2.5vl:7b")
	if err := analyzer.Analyze(context.Background(), 3); err != nil {
		t.Fatalf("analyze failed: %v", err)
	}
	if len(provider.lastReq.Images) != 1 || provider.lastReq.Images[0].MIMEType != "image/jpeg" {
		t.Fatalf("expected one jpeg image, got %+v", provider.lastReq.Images)
	}
	if provider.lastReq.Images[0].Base64 == "" {
		t.Fatal("image base64 should not be empty")
	}
	if provider.lastReq.Model != "qwen2.5vl:7b" {
		t.Fatalf("model should be passed through, got %s", provider.lastReq.Model)
	}
}

type fakeExtractor struct {
	frames      []Frame
	err         error
	calls       int
	gotDuration int
}

func (f *fakeExtractor) Extract(_ context.Context, _ uint, _ string, duration int) ([]Frame, error) {
	f.calls++
	f.gotDuration = duration
	if f.err != nil {
		return nil, f.err
	}
	return f.frames, nil
}

func TestAnalyze_KeyframesAttached(t *testing.T) {
	dir := t.TempDir()
	frameDir := filepath.Join(dir, "frames", "3")
	if err := os.MkdirAll(frameDir, 0o755); err != nil {
		t.Fatal(err)
	}

	var frames []Frame
	for i := 0; i < 2; i++ {
		path := filepath.Join(frameDir, fmt.Sprintf("frame_%02d.jpg", i))
		if err := os.WriteFile(path, []byte("frame-bytes"), 0o600); err != nil {
			t.Fatal(err)
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			t.Fatal(err)
		}
		frames = append(frames, Frame{Path: path, RelPath: filepath.ToSlash(rel), MIMEType: "image/jpeg"})
	}

	repo := &fakeRepo{}
	videos := &fakeVideos{item: &video.Video{ID: 3, Title: "t", VideoPath: "v.mp4", Duration: 30}}
	provider := &stubProvider{text: `{"tags":["a"],"summary":"s","quality_score":60,"quality_reason":"r"}`}
	extractor := &fakeExtractor{frames: frames}

	analyzer := NewAnalyzer(provider, videos, repo, dir, "")
	analyzer.SetFrameExtractor(extractor)
	if err := analyzer.Analyze(context.Background(), 3); err != nil {
		t.Fatalf("analyze failed: %v", err)
	}

	if extractor.calls != 1 || extractor.gotDuration != 30 {
		t.Fatalf("extractor should receive duration: %+v", extractor)
	}
	if len(provider.lastReq.Images) != 2 {
		t.Fatalf("expected 2 keyframe images, got %d", len(provider.lastReq.Images))
	}
	if provider.lastReq.Images[0].Base64 == "" {
		t.Fatal("keyframe base64 should not be empty")
	}

	var paths []string
	if err := json.Unmarshal([]byte(repo.meta.Frames), &paths); err != nil {
		t.Fatalf("frames should be valid JSON: %v", err)
	}
	if len(paths) != 2 || paths[0] != frames[0].RelPath {
		t.Fatalf("unexpected frames: %v", paths)
	}
}

func TestAnalyze_KeyframeFailureDegrades(t *testing.T) {
	repo := &fakeRepo{}
	videos := &fakeVideos{item: &video.Video{ID: 4, Title: "t", VideoPath: "v.mp4", Duration: 20}}
	provider := &stubProvider{text: `{"tags":["a"],"summary":"s","quality_score":60,"quality_reason":"r"}`}
	extractor := &fakeExtractor{err: errors.New("ffmpeg missing")}

	analyzer := NewAnalyzer(provider, videos, repo, t.TempDir(), "")
	analyzer.SetFrameExtractor(extractor)
	if err := analyzer.Analyze(context.Background(), 4); err != nil {
		t.Fatalf("frame failure must not fail analysis: %v", err)
	}
	if len(provider.lastReq.Images) != 0 {
		t.Fatalf("expected no images on extraction failure, got %d", len(provider.lastReq.Images))
	}
	if repo.meta == nil || repo.meta.Status != StatusDone {
		t.Fatalf("analysis should still be done: %+v", repo.meta)
	}
	if repo.meta.Frames != "" {
		t.Fatalf("frames should be empty, got %s", repo.meta.Frames)
	}
}

func TestSubmitter_SkipsWhenNoPublisher(t *testing.T) {
	repo := &fakeRepo{}
	submitter := NewSubmitter(nil, repo)

	if err := submitter.Submit(context.Background(), 11); err != nil {
		t.Fatalf("submit should not fail: %v", err)
	}
	if len(repo.statuses) != 1 || repo.statuses[0] != StatusSkipped {
		t.Fatalf("expected skipped status, got %v", repo.statuses)
	}
	if !strings.Contains(repo.errMsg, "message queue") {
		t.Fatalf("unexpected reason: %s", repo.errMsg)
	}
}

func TestSubmitter_PublishesWhenAvailable(t *testing.T) {
	repo := &fakeRepo{}
	publisher := &fakePublisher{}
	submitter := NewSubmitter(publisher, repo)

	if err := submitter.Submit(context.Background(), 12); err != nil {
		t.Fatal(err)
	}
	if publisher.videoID != 12 || publisher.attempt != 0 {
		t.Fatalf("unexpected publish: %+v", publisher)
	}
	if len(repo.statuses) != 0 {
		t.Fatal("successful publish should not write skipped")
	}
}

type fakePublisher struct {
	videoID uint
	attempt int
	err     error
}

func (f *fakePublisher) PublishAnalyze(videoID uint, attempt int) error {
	f.videoID = videoID
	f.attempt = attempt
	return f.err
}

func TestParseAnalyzeOutput(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		wantErr bool
	}{
		{"valid", `{"tags":["a","b"],"summary":"s","quality_score":60,"quality_reason":"r"}`, false},
		{"fenced", "```json\n{\"tags\":[\"a\"],\"summary\":\"s\",\"quality_score\":60,\"quality_reason\":\"r\"}\n```", false},
		{"empty tags", `{"tags":[],"summary":"s","quality_score":60,"quality_reason":"r"}`, true},
		{"too many tags", `{"tags":["1","2","3","4","5","6","7","8","9"],"summary":"s","quality_score":60,"quality_reason":"r"}`, true},
		{"empty summary", `{"tags":["a"],"summary":"","quality_score":60,"quality_reason":"r"}`, true},
		{"negative score", `{"tags":["a"],"summary":"s","quality_score":-1,"quality_reason":"r"}`, true},
		{"blank tag dropped", `{"tags":["  ","a"],"summary":"s","quality_score":60,"quality_reason":"r"}`, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			output, err := parseAnalyzeOutput(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(output.Tags) == 0 {
				t.Fatal("tags should be normalized")
			}
		})
	}
}
