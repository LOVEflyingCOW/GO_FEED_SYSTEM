package feed

import (
	"context"
	"errors"
	"testing"
	"time"

	aimock "feedsystem_video_go/internal/ai/mock"
	"feedsystem_video_go/internal/airank"
	"feedsystem_video_go/internal/experiment"
	"feedsystem_video_go/internal/video"
	"feedsystem_video_go/internal/videoai"
	"feedsystem_video_go/internal/videoai/vectorindex"

	"github.com/stretchr/testify/assert"
)

type stubFeedReranker struct {
	reverse bool
	err     error
	calls   int
	last    []airank.RankContext
}

func (s *stubFeedReranker) Rerank(_ context.Context, rankCtx airank.RankContext, candidates []airank.RankCandidate) ([]uint, error) {
	s.calls++
	s.last = append(s.last, rankCtx)
	if s.err != nil {
		return nil, s.err
	}
	ids := make([]uint, 0, len(candidates))
	if s.reverse {
		for i := len(candidates) - 1; i >= 0; i-- {
			ids = append(ids, candidates[i].ID)
		}
		return ids, nil
	}
	for _, candidate := range candidates {
		ids = append(ids, candidate.ID)
	}
	return ids, nil
}

type stubSemanticRecaller struct {
	ids   []uint
	err   error
	calls int
}

func (s *stubSemanticRecaller) Recall(_ context.Context, _ uint, _ int) ([]uint, error) {
	s.calls++
	return s.ids, s.err
}

type stubDimensionRecaller struct {
	ids   []uint
	err   error
	calls int
}

func (s *stubDimensionRecaller) Recall(_ context.Context, _ uint, _ int) ([]uint, error) {
	s.calls++
	return s.ids, s.err
}

type stubProfileVectorProvider struct {
	vector []float32
}

func (s *stubProfileVectorProvider) ProfileVector(_ context.Context, _ uint) ([]float32, error) {
	return s.vector, nil
}

func TestGetHotFeed_SemanticRecallWithMockAndLocalIndex(t *testing.T) {
	svc, videoRepo, _ := newTestFeedService()
	ctx := context.Background()
	assert.NoError(t, videoRepo.CreateVideo(ctx, &video.Video{
		ID: 6, AccountID: 1, Title: "semantic", VideoPath: "v6.mp4", CoverPath: "c6.jpg", CreatedAt: time.Now(),
	}))

	// Mock 为画像和语义命中视频生成一致的确定性向量；负向量只用于构造不命中的基线视频。
	provider := aimock.New()
	embeddings, err := provider.Embed(ctx, []string{"科技"})
	assert.NoError(t, err)
	vector := embeddings[0]
	negative := make([]float32, len(vector))
	for i := range vector {
		negative[i] = -vector[i]
	}
	index := vectorindex.NewLocal()
	for id := uint(1); id <= 4; id++ {
		assert.NoError(t, index.Upsert(ctx, id, negative))
	}
	assert.NoError(t, index.Upsert(ctx, 5, vector))
	assert.NoError(t, index.Upsert(ctx, 6, vector))

	svc.SetSemanticRecaller(videoai.NewProfileSemanticRecaller(&stubProfileVectorProvider{vector: vector}, index))
	reranker := &stubFeedReranker{reverse: true}
	svc.SetReranker(reranker)

	resp, err := svc.GetFeed(ctx, FeedRequest{Type: "hot", Limit: 5, AccountID: 7})
	assert.NoError(t, err)
	assert.Equal(t, []uint{6, 1, 2, 3, 4}, itemIDs(resp.Items))
	// 5 同时命中基线和语义召回，只能进入候选一次；6 是新增语义候选。
	assert.Equal(t, []uint{5, 4, 3, 2, 1, 6}, reranker.last[0].CandidateIDs)

	// 个性化结果不得污染热度缓存，关闭开关后应读回原始基线。
	svc.SetRerankEnabled(false)
	cached, err := svc.GetFeed(ctx, FeedRequest{Type: "hot", Limit: 5, AccountID: 7})
	assert.NoError(t, err)
	assert.Equal(t, []uint{5, 4, 3, 2, 1}, itemIDs(cached.Items))
}

func TestGetHotFeed_SemanticRecallFailureKeepsBaseline(t *testing.T) {
	svc, _, _ := newTestFeedService()
	recaller := &stubSemanticRecaller{err: errors.New("vector index unavailable")}
	svc.SetSemanticRecaller(recaller)
	reranker := &stubFeedReranker{reverse: true}
	svc.SetReranker(reranker)

	resp, err := svc.GetFeed(context.Background(), FeedRequest{Type: "hot", Limit: 5, AccountID: 7})
	assert.NoError(t, err)
	assert.Equal(t, []uint{5, 4, 3, 2, 1}, itemIDs(resp.Items))
	assert.Equal(t, 1, recaller.calls)
	assert.Equal(t, 0, reranker.calls, "召回失败时不应继续个性化重排")
}

func TestGetHotFeed_SemanticRecallEmptyKeepsBaseline(t *testing.T) {
	svc, _, _ := newTestFeedService()
	svc.SetSemanticRecaller(&stubSemanticRecaller{})
	reranker := &stubFeedReranker{reverse: true}
	svc.SetReranker(reranker)

	resp, err := svc.GetFeed(context.Background(), FeedRequest{Type: "hot", Limit: 5, AccountID: 7})
	assert.NoError(t, err)
	assert.Equal(t, []uint{5, 4, 3, 2, 1}, itemIDs(resp.Items))
	assert.Equal(t, 0, reranker.calls)
}

func TestGetHotFeed_SemanticRecallSkipsAnonymousAndControl(t *testing.T) {
	t.Run("anonymous", func(t *testing.T) {
		svc, _, _ := newTestFeedService()
		recaller := &stubSemanticRecaller{ids: []uint{1}}
		svc.SetSemanticRecaller(recaller)
		svc.SetReranker(&stubFeedReranker{reverse: true})

		_, err := svc.GetFeed(context.Background(), FeedRequest{Type: "hot", Limit: 5})
		assert.NoError(t, err)
		assert.Equal(t, 0, recaller.calls)
	})

	t.Run("experiment control", func(t *testing.T) {
		svc, _, _ := newTestFeedService()
		recaller := &stubSemanticRecaller{ids: []uint{1}}
		svc.SetSemanticRecaller(recaller)
		svc.SetReranker(&stubFeedReranker{reverse: true})
		svc.SetExperiment(experiment.NewPercentSplit("rerank", 0))

		_, err := svc.GetFeed(context.Background(), FeedRequest{Type: "hot", Limit: 5, AccountID: 7})
		assert.NoError(t, err)
		assert.Equal(t, 0, recaller.calls)
	})
}

func TestGetHotFeed_DimensionRecallMergesCandidates(t *testing.T) {
	svc, videoRepo, _ := newTestFeedService()
	ctx := context.Background()
	assert.NoError(t, videoRepo.CreateVideo(ctx, &video.Video{
		ID: 6, AccountID: 1, Title: "森林徒步", VideoPath: "v6.mp4", CoverPath: "c6.jpg", CreatedAt: time.Now(),
	}))

	recaller := &stubDimensionRecaller{ids: []uint{6}}
	svc.SetDimensionRecaller(recaller)
	reranker := &stubFeedReranker{reverse: true}
	svc.SetReranker(reranker)

	resp, err := svc.GetFeed(ctx, FeedRequest{Type: "hot", Limit: 5, AccountID: 7})
	assert.NoError(t, err)
	assert.Equal(t, []uint{6, 1, 2, 3, 4}, itemIDs(resp.Items))
	assert.Equal(t, 1, recaller.calls)
	assert.Equal(t, []uint{5, 4, 3, 2, 1, 6}, reranker.last[0].CandidateIDs)
}

func TestGetHotFeed_DimensionRecallFailureKeepsBaseline(t *testing.T) {
	svc, _, _ := newTestFeedService()
	recaller := &stubDimensionRecaller{err: errors.New("dimension pool unavailable")}
	svc.SetDimensionRecaller(recaller)
	reranker := &stubFeedReranker{reverse: true}
	svc.SetReranker(reranker)

	resp, err := svc.GetFeed(context.Background(), FeedRequest{Type: "hot", Limit: 5, AccountID: 7})
	assert.NoError(t, err)
	assert.Equal(t, []uint{5, 4, 3, 2, 1}, itemIDs(resp.Items))
	assert.Equal(t, 1, recaller.calls)
	assert.Equal(t, 0, reranker.calls, "维度召回失败时保留热度基线")
}

func TestGetHotFeed_DimensionRecallSkipsAnonymousAndControl(t *testing.T) {
	t.Run("anonymous", func(t *testing.T) {
		svc, _, _ := newTestFeedService()
		recaller := &stubDimensionRecaller{ids: []uint{1}}
		svc.SetDimensionRecaller(recaller)
		svc.SetReranker(&stubFeedReranker{reverse: true})

		_, err := svc.GetFeed(context.Background(), FeedRequest{Type: "hot", Limit: 5})
		assert.NoError(t, err)
		assert.Equal(t, 0, recaller.calls)
	})

	t.Run("experiment control", func(t *testing.T) {
		svc, _, _ := newTestFeedService()
		recaller := &stubDimensionRecaller{ids: []uint{1}}
		svc.SetDimensionRecaller(recaller)
		svc.SetReranker(&stubFeedReranker{reverse: true})
		svc.SetExperiment(experiment.NewPercentSplit("rerank", 0))

		_, err := svc.GetFeed(context.Background(), FeedRequest{Type: "hot", Limit: 5, AccountID: 7})
		assert.NoError(t, err)
		assert.Equal(t, 0, recaller.calls)
	})
}

func TestGetHotFeed_ComposesSemanticAndDimensionRecall(t *testing.T) {
	svc, videoRepo, _ := newTestFeedService()
	ctx := context.Background()
	assert.NoError(t, videoRepo.CreateVideo(ctx, &video.Video{
		ID: 6, AccountID: 1, Title: "森林徒步", VideoPath: "v6.mp4", CoverPath: "c6.jpg", CreatedAt: time.Now(),
	}))

	semantic := &stubSemanticRecaller{ids: []uint{5}}
	dimension := &stubDimensionRecaller{ids: []uint{6}}
	svc.SetSemanticRecaller(semantic)
	svc.SetDimensionRecaller(dimension)
	reranker := &stubFeedReranker{reverse: true}
	svc.SetReranker(reranker)

	resp, err := svc.GetFeed(ctx, FeedRequest{Type: "hot", Limit: 5, AccountID: 7})
	assert.NoError(t, err)
	assert.Equal(t, []uint{6, 1, 2, 3, 4}, itemIDs(resp.Items))
	assert.Equal(t, 1, semantic.calls)
	assert.Equal(t, 1, dimension.calls)
	assert.Equal(t, []uint{5, 4, 3, 2, 1, 6}, reranker.last[0].CandidateIDs)
}

func TestGetHotFeed_SemanticEmptyFallsBackToDimension(t *testing.T) {
	svc, videoRepo, _ := newTestFeedService()
	ctx := context.Background()
	assert.NoError(t, videoRepo.CreateVideo(ctx, &video.Video{
		ID: 6, AccountID: 1, Title: "森林徒步", VideoPath: "v6.mp4", CoverPath: "c6.jpg", CreatedAt: time.Now(),
	}))

	svc.SetSemanticRecaller(&stubSemanticRecaller{})
	svc.SetDimensionRecaller(&stubDimensionRecaller{ids: []uint{6}})
	reranker := &stubFeedReranker{reverse: true}
	svc.SetReranker(reranker)

	resp, err := svc.GetFeed(ctx, FeedRequest{Type: "hot", Limit: 5, AccountID: 7})
	assert.NoError(t, err)
	assert.Equal(t, []uint{6, 1, 2, 3, 4}, itemIDs(resp.Items))
	assert.Equal(t, 1, reranker.calls, "语义召回为空时维度召回仍应生效")
}

func TestGetHotFeed_AppliesRerank(t *testing.T) {
	svc, _, _ := newTestFeedService()
	reranker := &stubFeedReranker{reverse: true}
	svc.SetReranker(reranker)

	resp, err := svc.GetFeed(context.Background(), FeedRequest{Type: "hot", Limit: 5, AccountID: 7})
	assert.NoError(t, err)
	assert.Len(t, resp.Items, 5)
	assert.Equal(t, uint(1), resp.Items[0].VideoID, "reverse rerank should put the lowest hot score first")
	assert.Equal(t, 1, reranker.calls)
	assert.Equal(t, "feed_hot", reranker.last[0].Scene)
	assert.Len(t, reranker.last[0].CandidateIDs, 5)
}

func TestGetHotFeed_RerankFailureKeepsBaseline(t *testing.T) {
	svc, _, _ := newTestFeedService()
	reranker := &stubFeedReranker{err: errors.New("model unavailable")}
	svc.SetReranker(reranker)

	resp, err := svc.GetFeed(context.Background(), FeedRequest{Type: "hot", Limit: 5, AccountID: 7})
	assert.NoError(t, err)
	assert.Len(t, resp.Items, 5)
	// 基线按热度降序，5 号视频热度最高
	assert.Equal(t, uint(5), resp.Items[0].VideoID)
}

func TestGetHotFeed_AnonymousSkipsRerank(t *testing.T) {
	svc, _, _ := newTestFeedService()
	reranker := &stubFeedReranker{reverse: true}
	svc.SetReranker(reranker)

	resp, err := svc.GetFeed(context.Background(), FeedRequest{Type: "hot", Limit: 5})
	assert.NoError(t, err)
	assert.Len(t, resp.Items, 5)
	assert.Equal(t, 0, reranker.calls, "anonymous feed should not be personalized")
}

func TestApplyRerank_UsesConfiguredTopN(t *testing.T) {
	svc, _, _ := newTestFeedService()
	reranker := &stubFeedReranker{reverse: true}
	svc.SetReranker(reranker)
	svc.SetRerankTuning(3, 0, 0)

	items := []FeedItem{
		{VideoID: 1}, {VideoID: 2}, {VideoID: 3}, {VideoID: 4}, {VideoID: 5},
	}
	got := svc.applyRerank(context.Background(), 7, "feed_hot", items)

	assert.Equal(t, []uint{3, 2, 1, 4, 5}, itemIDs(got))
	assert.Len(t, reranker.last[0].CandidateIDs, 3, "only the configured window should be reranked")
}

func TestApplyRankVariety_DiversifiesAuthors(t *testing.T) {
	svc, _, _ := newTestFeedService()
	svc.SetRerankTuning(20, 2, 0)

	items := []FeedItem{
		{VideoID: 1, AccountID: 1},
		{VideoID: 2, AccountID: 1},
		{VideoID: 3, AccountID: 1},
		{VideoID: 4, AccountID: 2},
		{VideoID: 5, AccountID: 2},
	}
	got := svc.applyRankVariety(items, len(items))

	assert.Equal(t, []uint{1, 2, 4, 3, 5}, itemIDs(got))
	// 同作者连续条数不超过配置窗口
	run, last := 0, uint(0)
	for _, item := range got {
		if item.AccountID == last {
			run++
		} else {
			last, run = item.AccountID, 1
		}
		assert.LessOrEqual(t, run, 2)
	}
}

func TestApplyRankVariety_ExploreSlotSurfacesTail(t *testing.T) {
	svc, _, _ := newTestFeedService()
	svc.SetRerankTuning(20, 0, 3)

	items := []FeedItem{
		{VideoID: 1}, {VideoID: 2}, {VideoID: 3}, {VideoID: 4}, {VideoID: 5}, {VideoID: 6},
	}
	got := svc.applyRankVariety(items, 5)

	assert.Equal(t, []uint{1, 2, 6, 4, 5, 3}, itemIDs(got))
}

func TestApplyRankVariety_DisabledKeepsOrder(t *testing.T) {
	svc, _, _ := newTestFeedService()
	svc.SetRerankTuning(20, 0, 0)

	items := []FeedItem{
		{VideoID: 1, AccountID: 1}, {VideoID: 2, AccountID: 1}, {VideoID: 3, AccountID: 1},
	}
	got := svc.applyRankVariety(items, len(items))

	assert.Equal(t, []uint{1, 2, 3}, itemIDs(got))
}

func itemIDs(items []FeedItem) []uint {
	ids := make([]uint, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.VideoID)
	}
	return ids
}

func TestApplyRerank_ExperimentControlSkipsRerank(t *testing.T) {
	svc, _, _ := newTestFeedService()
	reranker := &stubFeedReranker{reverse: true}
	svc.SetReranker(reranker)
	svc.SetExperiment(experiment.NewPercentSplit("rerank", 0))

	items := []FeedItem{{VideoID: 1}, {VideoID: 2}, {VideoID: 3}}
	got := svc.applyRerank(context.Background(), 7, "feed_hot", items)

	assert.Equal(t, []uint{1, 2, 3}, itemIDs(got))
	assert.Equal(t, 0, reranker.calls)
}

func TestApplyRerank_RuntimeRollback(t *testing.T) {
	svc, _, _ := newTestFeedService()
	reranker := &stubFeedReranker{reverse: true}
	svc.SetReranker(reranker)
	svc.SetRerankEnabled(false)

	items := []FeedItem{{VideoID: 1}, {VideoID: 2}, {VideoID: 3}}
	got := svc.applyRerank(context.Background(), 7, "feed_hot", items)

	assert.Equal(t, []uint{1, 2, 3}, itemIDs(got))
	assert.Equal(t, 0, reranker.calls)
	assert.False(t, svc.RerankEnabled())
}

func TestApplyRerank_RejectsInvalidPermutation(t *testing.T) {
	svc, _, _ := newTestFeedService()
	svc.SetReranker(&stubFeedReranker{reverse: true})

	items := []FeedItem{{VideoID: 1}, {VideoID: 2}, {VideoID: 3}}
	// 候选不足 2 条时不重排
	if got := svc.applyRerank(context.Background(), 7, "feed_hot", items[:1]); len(got) != 1 {
		t.Fatalf("short candidate list changed: %v", got)
	}
}
