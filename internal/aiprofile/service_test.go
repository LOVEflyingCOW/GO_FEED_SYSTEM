package aiprofile

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"

	"feedsystem_video_go/internal/ai"
	"feedsystem_video_go/internal/aimetrics"
	"feedsystem_video_go/internal/video"

	"gorm.io/gorm"
)

type fakeStore struct {
	mu       sync.Mutex
	events   map[string]BehaviorEvent
	profiles map[uint]InterestProfile
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		events:   make(map[string]BehaviorEvent),
		profiles: make(map[uint]InterestProfile),
	}
}

func (s *fakeStore) InsertEvents(_ context.Context, events []*BehaviorEvent) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var inserted int64
	for _, event := range events {
		if _, exists := s.events[event.EventID]; exists {
			continue
		}
		s.events[event.EventID] = *event
		inserted++
	}
	return inserted, nil
}

func (s *fakeStore) RecentEvents(_ context.Context, accountID uint, since time.Time, limit int) ([]BehaviorEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := make([]BehaviorEvent, 0)
	for _, event := range s.events {
		if event.AccountID == accountID && !event.CreatedAt.Before(since) {
			list = append(list, event)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt.After(list[j].CreatedAt) })
	if len(list) > limit {
		list = list[:limit]
	}
	return list, nil
}

func (s *fakeStore) CountEventsSince(_ context.Context, accountID uint, since time.Time) (int64, error) {
	list, _ := s.RecentEvents(context.Background(), accountID, since, MaxEventsForProfile)
	return int64(len(list)), nil
}

func (s *fakeStore) LatestEvent(_ context.Context, accountID uint) (*BehaviorEvent, error) {
	list, _ := s.RecentEvents(context.Background(), accountID, time.Time{}, MaxEventsForProfile)
	if len(list) == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return &list[0], nil
}

func (s *fakeStore) FindProfile(_ context.Context, accountID uint) (*InterestProfile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	profile, ok := s.profiles[accountID]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	cp := profile
	return &cp, nil
}

func (s *fakeStore) SaveProfile(_ context.Context, profile *InterestProfile) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.profiles[profile.AccountID]; ok && existing.GeneratedAt.After(profile.GeneratedAt) {
		return nil
	}
	s.profiles[profile.AccountID] = *profile
	return nil
}

func (s *fakeStore) DeleteProfile(_ context.Context, accountID uint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.profiles, accountID)
	return nil
}

func (s *fakeStore) DeleteEvents(_ context.Context, accountID uint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, event := range s.events {
		if event.AccountID == accountID {
			delete(s.events, id)
		}
	}
	return nil
}

func (s *fakeStore) ActionStatsSince(_ context.Context, since time.Time) (*ActionStats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	stats := &ActionStats{Counts: make(map[string]int64)}
	accounts := make(map[uint]bool)
	var playDuration int64
	var plays int64
	for _, event := range s.events {
		if event.CreatedAt.Before(since) {
			continue
		}
		stats.Counts[event.Action]++
		accounts[event.AccountID] = true
		if event.Action == ActionPlay {
			playDuration += int64(event.DurationMS)
			plays++
		}
	}
	stats.Accounts = int64(len(accounts))
	if plays > 0 {
		stats.AvgPlayDurationMS = float64(playDuration) / float64(plays)
	}
	return stats, nil
}

func (s *fakeStore) VariantStatsSince(_ context.Context, since time.Time) ([]VariantActionStats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	stats := make(map[string]*VariantActionStats)
	accounts := make(map[string]map[uint]bool)
	playDuration := make(map[string]int64)
	plays := make(map[string]int64)
	for _, event := range s.events {
		if event.CreatedAt.Before(since) {
			continue
		}
		variant := event.ExperimentVariant
		if _, ok := stats[variant]; !ok {
			stats[variant] = &VariantActionStats{Variant: variant, Counts: make(map[string]int64)}
			accounts[variant] = make(map[uint]bool)
		}
		stats[variant].Counts[event.Action]++
		accounts[variant][event.AccountID] = true
		if event.Action == ActionPlay {
			playDuration[variant] += int64(event.DurationMS)
			plays[variant]++
		}
	}

	out := make([]VariantActionStats, 0, len(stats))
	for variant, item := range stats {
		item.Accounts = int64(len(accounts[variant]))
		if plays[variant] > 0 {
			item.AvgPlayDurationMS = float64(playDuration[variant]) / float64(plays[variant])
		}
		out = append(out, *item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Variant < out[j].Variant })
	return out, nil
}

func (s *fakeStore) ExportEvents(_ context.Context, since time.Time, limit int) ([]BehaviorEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	events := make([]BehaviorEvent, 0)
	for _, event := range s.events {
		if !event.CreatedAt.Before(since) {
			events = append(events, event)
		}
	}
	sort.Slice(events, func(i, j int) bool { return events[i].CreatedAt.After(events[j].CreatedAt) })
	if limit > 0 && len(events) > limit {
		events = events[:limit]
	}
	return events, nil
}

func (s *fakeStore) CountProfiles(_ context.Context) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return int64(len(s.profiles)), nil
}

type fakeCache struct {
	mu     sync.Mutex
	values map[string]string
}

func newFakeCache() *fakeCache {
	return &fakeCache{values: make(map[string]string)}
}

func (c *fakeCache) Incr(_ context.Context, key string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	value, _ := strconv.Atoi(c.values[key])
	c.values[key] = strconv.Itoa(value + 1)
	return nil
}

func (c *fakeCache) Expire(context.Context, string, time.Duration) error { return nil }

func (c *fakeCache) Get(_ context.Context, key string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	value, ok := c.values[key]
	if !ok {
		return "", gorm.ErrRecordNotFound
	}
	return value, nil
}

func (c *fakeCache) Del(_ context.Context, keys ...string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, key := range keys {
		delete(c.values, key)
	}
	return nil
}

func (c *fakeCache) set(key, value string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.values[key] = value
}

type fakeVideos struct {
	items map[uint]*video.Video
}

func (v *fakeVideos) FindByIDs(_ context.Context, ids []uint) ([]*video.Video, error) {
	result := make([]*video.Video, 0, len(ids))
	for _, id := range ids {
		if item, ok := v.items[id]; ok {
			result = append(result, item)
		}
	}
	return result, nil
}

func newTestService(t *testing.T) (*Service, *fakeStore, *fakeVideos) {
	t.Helper()
	store := newFakeStore()
	videos := &fakeVideos{items: map[uint]*video.Video{
		1: {ID: 1, Title: "海边露营", Tags: "露营,户外", ContentTags: "帐篷"},
		2: {ID: 2, Title: "恐怖短片", Tags: "恐怖,惊悚"},
	}}
	return NewService(store, videos, newFakeCache()), store, videos
}

func TestRecord_IsIdempotent(t *testing.T) {
	service, _, _ := newTestService(t)
	ctx := context.Background()
	event := EventInput{EventID: "e1", VideoID: 1, Action: ActionLike}

	first, err := service.Record(ctx, 7, []EventInput{event})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if first.Inserted != 1 || first.Duplicates != 0 {
		t.Fatalf("first record = %+v, want inserted 1", first)
	}

	second, err := service.Record(ctx, 7, []EventInput{event})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if second.Inserted != 0 || second.Duplicates != 1 {
		t.Fatalf("second record = %+v, want duplicate 1", second)
	}
}

func TestRecord_DeduplicatesWithinBatch(t *testing.T) {
	service, _, _ := newTestService(t)
	result, err := service.Record(context.Background(), 7, []EventInput{
		{EventID: "e1", VideoID: 1, Action: ActionPlay},
		{EventID: "e1", VideoID: 1, Action: ActionComplete},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Accepted != 1 || result.Inserted != 1 {
		t.Fatalf("result = %+v, want one accepted event", result)
	}
}

func TestRecord_RejectsInvalidAction(t *testing.T) {
	service, _, _ := newTestService(t)
	_, err := service.Record(context.Background(), 7, []EventInput{
		{EventID: "e1", VideoID: 1, Action: "unknown"},
	})
	if err == nil {
		t.Fatal("expected validation error")
	}
}

func TestBuildProfile_AggregatesTagsAndAvoid(t *testing.T) {
	service, store, _ := newTestService(t)
	fixed := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return fixed }

	sameTime := fixed.Add(-time.Hour)
	if _, err := service.Record(context.Background(), 7, []EventInput{
		{EventID: "e1", VideoID: 1, Action: ActionLike, CreatedAt: &sameTime},
		{EventID: "e2", VideoID: 1, Action: ActionComplete, CreatedAt: &sameTime},
		{EventID: "e3", VideoID: 1, Action: ActionPlay, CreatedAt: &sameTime},
		{EventID: "e4", VideoID: 2, Action: ActionDislike, CreatedAt: &sameTime},
	}); err != nil {
		t.Fatalf("record failed: %v", err)
	}

	profile, err := service.BuildProfile(context.Background(), 7)
	if err != nil {
		t.Fatalf("build profile failed: %v", err)
	}
	if profile.Version != 1 {
		t.Fatalf("version = %d, want 1", profile.Version)
	}
	names := interestNames(profile.LongTerm)
	for _, want := range []string{"露营", "户外", "帐篷"} {
		if !names[want] {
			t.Fatalf("missing interest %q in %v", want, names)
		}
	}
	avoidNames := interestNames(profile.Avoid)
	if !avoidNames["恐怖"] || !avoidNames["惊悚"] {
		t.Fatalf("avoid = %+v, want 恐怖/惊悚", profile.Avoid)
	}
	if profile.LongTerm[0].Confidence <= 0 || profile.LongTerm[0].Confidence > 1 {
		t.Fatalf("confidence out of range: %+v", profile.LongTerm[0])
	}
	if len(profile.LongTerm[0].Evidence) == 0 {
		t.Fatalf("expected evidence for top interest: %+v", profile.LongTerm[0])
	}
	if profile.Summary == "" {
		t.Fatal("summary should not be empty")
	}

	// 第二次重建版本递增，且持久层只保留最新快照
	second, err := service.BuildProfile(context.Background(), 7)
	if err != nil {
		t.Fatalf("second build failed: %v", err)
	}
	if second.Version != 2 {
		t.Fatalf("second version = %d, want 2", second.Version)
	}
	snapshot, err := store.FindProfile(context.Background(), 7)
	if err != nil {
		t.Fatalf("find profile failed: %v", err)
	}
	var stored Profile
	if err := json.Unmarshal([]byte(snapshot.LongTermJSON), &stored); err != nil {
		t.Fatalf("unmarshal snapshot failed: %v", err)
	}
	if stored.Version != 2 {
		t.Fatalf("stored version = %d, want 2", stored.Version)
	}
	if snapshot.SourceEventID == "" {
		t.Fatal("source event id should not be empty")
	}
}

func TestSaveProfile_RejectsOlderSnapshot(t *testing.T) {
	store := newFakeStore()
	now := time.Now()
	newer := &InterestProfile{AccountID: 7, LongTermJSON: `{"version":2}`, GeneratedAt: now}
	if err := store.SaveProfile(context.Background(), newer); err != nil {
		t.Fatalf("save newer failed: %v", err)
	}

	older := &InterestProfile{AccountID: 7, LongTermJSON: `{"version":1}`, GeneratedAt: now.Add(-time.Minute)}
	if err := store.SaveProfile(context.Background(), older); err != nil {
		t.Fatalf("save older failed: %v", err)
	}

	snapshot, err := store.FindProfile(context.Background(), 7)
	if err != nil {
		t.Fatalf("find failed: %v", err)
	}
	if snapshot.LongTermJSON != newer.LongTermJSON {
		t.Fatalf("older snapshot overwrote newer: %s", snapshot.LongTermJSON)
	}
}

func TestClear_RemovesEventsAndProfile(t *testing.T) {
	service, store, _ := newTestService(t)
	ctx := context.Background()
	if _, err := service.Record(ctx, 7, []EventInput{{EventID: "e1", VideoID: 1, Action: ActionLike}}); err != nil {
		t.Fatalf("record failed: %v", err)
	}
	if _, err := service.BuildProfile(ctx, 7); err != nil {
		t.Fatalf("build failed: %v", err)
	}

	if err := service.Clear(ctx, 7); err != nil {
		t.Fatalf("clear failed: %v", err)
	}
	if _, err := store.FindProfile(ctx, 7); err == nil {
		t.Fatal("profile should be deleted")
	}
	if count, _ := store.CountEventsSince(ctx, 7, time.Time{}); count != 0 {
		t.Fatalf("events should be deleted, got %d", count)
	}
}

func TestShouldRefresh_UsesShortTermCounter(t *testing.T) {
	service, _, _ := newTestService(t)
	cache := newFakeCache()
	cache.set(counterKey(7), "20")
	service.cache = cache

	if !service.shouldRefresh(context.Background(), 7, counterKey(7)) {
		t.Fatal("reaching threshold should trigger refresh")
	}
}

func TestProfileText_EmptyWhenNoProfile(t *testing.T) {
	service, _, _ := newTestService(t)
	if text := service.ProfileText(context.Background(), 7); text != "" {
		t.Fatalf("empty profile text = %q, want empty", text)
	}
}

func interestNames(items []Interest) map[string]bool {
	names := make(map[string]bool, len(items))
	for _, item := range items {
		names[item.Name] = true
	}
	return names
}

type failingRecentStore struct {
	*fakeStore
}

func (s *failingRecentStore) RecentEvents(context.Context, uint, time.Time, int) ([]BehaviorEvent, error) {
	return nil, errors.New("db down")
}

func TestRecord_ExperimentVariantTagging(t *testing.T) {
	service, store, _ := newTestService(t)
	service.SetVariantResolver(func(accountID uint) string {
		if accountID == 7 {
			return VariantTreatment
		}
		return ""
	})

	_, err := service.Record(context.Background(), 7, []EventInput{
		{EventID: "e1", VideoID: 1, Action: ActionPlay},
		{EventID: "e2", VideoID: 1, Action: ActionLike, ExperimentVariant: VariantControl},
		{EventID: "e3", VideoID: 1, Action: ActionImpression, ExperimentVariant: "bogus"},
	})
	if err != nil {
		t.Fatalf("record failed: %v", err)
	}

	store.mu.Lock()
	defer store.mu.Unlock()
	want := map[string]string{
		"e1": VariantTreatment, // 服务端按账号补齐
		"e2": VariantControl,   // 客户端显式上报优先
		"e3": VariantTreatment, // 非法值回退到服务端解析
	}
	for eventID, variant := range want {
		if got := store.events[eventID].ExperimentVariant; got != variant {
			t.Fatalf("event %s variant = %q, want %q", eventID, got, variant)
		}
	}
}

func TestVariantStats_GroupsAndRates(t *testing.T) {
	service, _, _ := newTestService(t)
	ctx := context.Background()

	_, err := service.Record(ctx, 7, []EventInput{
		{EventID: "c1", VideoID: 1, Action: ActionImpression, ExperimentVariant: VariantControl},
		{EventID: "c2", VideoID: 1, Action: ActionPlay, DurationMS: 1000, ExperimentVariant: VariantControl},
		{EventID: "c3", VideoID: 1, Action: ActionPlay, DurationMS: 3000, ExperimentVariant: VariantControl},
		{EventID: "c4", VideoID: 1, Action: ActionComplete, ExperimentVariant: VariantControl},
		{EventID: "c5", VideoID: 1, Action: ActionLike, ExperimentVariant: VariantControl},
		{EventID: "t1", VideoID: 2, Action: ActionImpression, ExperimentVariant: VariantTreatment},
		{EventID: "t2", VideoID: 2, Action: ActionPlay, DurationMS: 2000, ExperimentVariant: VariantTreatment},
		{EventID: "t3", VideoID: 2, Action: ActionComplete, ExperimentVariant: VariantTreatment},
	})
	if err != nil {
		t.Fatalf("record failed: %v", err)
	}

	reports, err := service.VariantStats(ctx, 7)
	if err != nil {
		t.Fatalf("variant stats failed: %v", err)
	}
	if len(reports) != 2 {
		t.Fatalf("reports = %d, want 2: %+v", len(reports), reports)
	}
	if reports[0].Variant != VariantControl || reports[1].Variant != VariantTreatment {
		t.Fatalf("unexpected order: %+v", reports)
	}

	control := reports[0]
	if control.Accounts != 1 || control.Actions[ActionPlay] != 2 {
		t.Fatalf("control actions = %+v", control)
	}
	if control.PlayPerImpression != 2 || control.CompletePerPlay != 0.5 || control.LikePerPlay != 0.5 {
		t.Fatalf("control ratios = %+v", control)
	}
	if control.AvgPlayDurationMS != 2000 {
		t.Fatalf("control avg duration = %v, want 2000", control.AvgPlayDurationMS)
	}

	treatment := reports[1]
	if treatment.PlayPerImpression != 1 || treatment.CompletePerPlay != 1 {
		t.Fatalf("treatment ratios = %+v", treatment)
	}
}

func TestAdminProfile_EmptyAndSnapshot(t *testing.T) {
	service, _, _ := newTestService(t)
	ctx := context.Background()

	detail, err := service.AdminProfile(ctx, 7)
	if err != nil {
		t.Fatalf("admin profile failed: %v", err)
	}
	if detail.AccountID != 7 || len(detail.LongTerm) != 0 || detail.HasVector {
		t.Fatalf("unexpected empty detail: %+v", detail)
	}

	if _, err := service.BuildProfile(ctx, 7); err != nil {
		t.Fatalf("build profile failed: %v", err)
	}
	detail, err = service.AdminProfile(ctx, 7)
	if err != nil {
		t.Fatalf("admin profile failed: %v", err)
	}
	if detail.GeneratedAt == nil || detail.PromptVersion != PromptVersion {
		t.Fatalf("unexpected detail meta: %+v", detail)
	}
}

func TestRecord_Metrics(t *testing.T) {
	service, _, _ := newTestService(t)
	registry := aimetrics.NewRegistry()
	service.SetMetrics(registry)

	event := EventInput{EventID: "e1", VideoID: 1, Action: ActionPlay}
	if _, err := service.Record(context.Background(), 7, []EventInput{event}); err != nil {
		t.Fatalf("record failed: %v", err)
	}
	if _, err := service.Record(context.Background(), 7, []EventInput{event}); err != nil {
		t.Fatalf("duplicate record failed: %v", err)
	}

	snapshot := registry.Snapshot()
	if got := snapshot.Counters[aimetrics.MetricProfileInsert]; got != 1 {
		t.Fatalf("inserted = %d, want 1", got)
	}
	if got := snapshot.Counters[aimetrics.MetricProfileDup]; got != 1 {
		t.Fatalf("duplicates = %d, want 1", got)
	}
}

func TestBuildProfile_Metrics(t *testing.T) {
	service, _, _ := newTestService(t)
	registry := aimetrics.NewRegistry()
	service.SetMetrics(registry)

	if _, err := service.Record(context.Background(), 7, []EventInput{
		{EventID: "e1", VideoID: 1, Action: ActionLike},
	}); err != nil {
		t.Fatalf("record failed: %v", err)
	}
	if _, err := service.BuildProfile(context.Background(), 7); err != nil {
		t.Fatalf("build failed: %v", err)
	}

	snapshot := registry.Snapshot()
	if got := snapshot.Counters[aimetrics.MetricProfileRebuild]; got != 1 {
		t.Fatalf("rebuild = %d, want 1", got)
	}
	if got := snapshot.Histograms[aimetrics.MetricProfileLatency].Count; got != 1 {
		t.Fatalf("latency count = %d, want 1", got)
	}
}

func TestBuildProfile_MetricsFailure(t *testing.T) {
	store := &failingRecentStore{fakeStore: newFakeStore()}
	service := NewService(store, nil, nil)
	registry := aimetrics.NewRegistry()
	service.SetMetrics(registry)

	if _, err := service.BuildProfile(context.Background(), 7); err == nil {
		t.Fatal("expected build error")
	}

	snapshot := registry.Snapshot()
	if got := snapshot.Counters[aimetrics.MetricProfileFailed]; got != 1 {
		t.Fatalf("failed = %d, want 1", got)
	}
	if _, ok := snapshot.Counters[aimetrics.MetricProfileRebuild]; ok {
		t.Fatal("failed build should not increment rebuild")
	}
}

type fakeSummaryProvider struct {
	response string
	err      error
	called   bool
}

func (m *fakeSummaryProvider) Name() string { return "fake-summary" }
func (m *fakeSummaryProvider) Chat(context.Context, ai.ChatRequest) (ai.ChatResponse, error) {
	m.called = true
	if m.err != nil {
		return ai.ChatResponse{}, m.err
	}
	return ai.ChatResponse{Text: m.response}, nil
}
func (m *fakeSummaryProvider) ChatStream(context.Context, ai.ChatRequest, func(string) error) error {
	return nil
}
func (m *fakeSummaryProvider) Embed(context.Context, []string) ([][]float32, error) {
	return nil, nil
}

func TestBuildProfile_LLMSummary(t *testing.T) {
	service, store, _ := newTestService(t)
	fixed := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return fixed }

	mockLLM := &fakeSummaryProvider{response: "该用户偏好户外露营与帐篷装备类短视频"}
	service.SetSummaryGenerator(mockLLM, "test-model")

	sameTime := fixed.Add(-time.Hour)
	if _, err := service.Record(context.Background(), 7, []EventInput{
		{EventID: "e1", VideoID: 1, Action: ActionLike, CreatedAt: &sameTime},
		{EventID: "e2", VideoID: 1, Action: ActionComplete, CreatedAt: &sameTime},
	}); err != nil {
		t.Fatalf("record failed: %v", err)
	}

	profile, err := service.BuildProfile(context.Background(), 7)
	if err != nil {
		t.Fatalf("build profile failed: %v", err)
	}
	if !mockLLM.called {
		t.Fatal("expected LLM summary to be called")
	}
	if profile.Summary != "该用户偏好户外露营与帐篷装备类短视频" {
		t.Fatalf("summary = %q, want LLM output", profile.Summary)
	}

	snapshot, err := store.FindProfile(context.Background(), 7)
	if err != nil {
		t.Fatalf("find profile failed: %v", err)
	}
	if snapshot.Provider != "rules+llm" {
		t.Fatalf("provider = %q, want rules+llm", snapshot.Provider)
	}
}

func TestBuildProfile_LLMSummaryFailureFallsBack(t *testing.T) {
	service, store, _ := newTestService(t)
	fixed := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return fixed }

	mockLLM := &fakeSummaryProvider{err: errors.New("model down")}
	service.SetSummaryGenerator(mockLLM, "test-model")

	sameTime := fixed.Add(-time.Hour)
	if _, err := service.Record(context.Background(), 7, []EventInput{
		{EventID: "e1", VideoID: 1, Action: ActionLike, CreatedAt: &sameTime},
	}); err != nil {
		t.Fatalf("record failed: %v", err)
	}

	profile, err := service.BuildProfile(context.Background(), 7)
	if err != nil {
		t.Fatalf("build profile should not fail on LLM error: %v", err)
	}
	if !mockLLM.called {
		t.Fatal("expected LLM summary to be attempted")
	}
	// 失败后保留规则拼接的 summary
	if profile.Summary == "" {
		t.Fatal("summary should fall back to rule summary on LLM failure")
	}

	snapshot, err := store.FindProfile(context.Background(), 7)
	if err != nil {
		t.Fatalf("find profile failed: %v", err)
	}
	if snapshot.Provider != "rules" {
		t.Fatalf("provider = %q, want rules on LLM failure", snapshot.Provider)
	}
}

func TestBuildProfile_NoLLMWhenEmptyProfile(t *testing.T) {
	service, _, _ := newTestService(t)
	mockLLM := &fakeSummaryProvider{response: "should not be called"}
	service.SetSummaryGenerator(mockLLM, "test-model")

	_, err := service.BuildProfile(context.Background(), 7)
	if err != nil {
		t.Fatalf("build profile failed: %v", err)
	}
	if mockLLM.called {
		t.Fatal("LLM should not be called when profile has no long-term interests")
	}
}

func TestSetActionWeights_OverrideAffectsAggregation(t *testing.T) {
	service, _, _ := newTestService(t)
	fixed := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return fixed }

	sameTime := fixed.Add(-time.Hour)
	if _, err := service.Record(context.Background(), 7, []EventInput{
		{EventID: "e1", VideoID: 1, Action: ActionLike, CreatedAt: &sameTime},
		{EventID: "e2", VideoID: 2, Action: ActionDislike, CreatedAt: &sameTime},
	}); err != nil {
		t.Fatalf("record failed: %v", err)
	}

	// 把不喜欢权重调为 0 后，回避标签不再产生；未覆盖的点赞仍按默认权重生效
	service.SetActionWeights(map[string]float64{ActionDislike: 0})

	profile, err := service.BuildProfile(context.Background(), 7)
	if err != nil {
		t.Fatalf("build profile failed: %v", err)
	}
	if len(profile.Avoid) != 0 {
		t.Fatalf("avoid should be empty after disabling dislike weight, got %+v", profile.Avoid)
	}
	if len(profile.LongTerm) == 0 {
		t.Fatal("unoverridden like weight should still produce interests")
	}
}

func TestSetActionWeights_IgnoresUnknownActions(t *testing.T) {
	service, _, _ := newTestService(t)
	service.SetActionWeights(map[string]float64{
		"unknown":  99,
		ActionPlay: 2.0,
	})

	if _, ok := service.weightOf("unknown"); ok {
		t.Fatal("unknown action should not be registered")
	}
	if weight, ok := service.weightOf(ActionPlay); !ok || weight != 2.0 {
		t.Fatalf("play weight = %v (ok=%v), want 2.0", weight, ok)
	}
	if weight, _ := service.weightOf(ActionLike); weight != DefaultActionWeights[ActionLike] {
		t.Fatalf("like weight = %v, want default %v", weight, DefaultActionWeights[ActionLike])
	}
}

func TestSetActionWeights_NilKeepsDefaults(t *testing.T) {
	service, _, _ := newTestService(t)
	service.SetActionWeights(nil)

	for action, want := range DefaultActionWeights {
		if weight, ok := service.weightOf(action); !ok || weight != want {
			t.Fatalf("%s weight = %v (ok=%v), want %v", action, weight, ok, want)
		}
	}
}

type fakeEmbedProvider struct {
	vector []float32
	err    error
}

func (m *fakeEmbedProvider) Name() string { return "fake-embed" }
func (m *fakeEmbedProvider) Chat(context.Context, ai.ChatRequest) (ai.ChatResponse, error) {
	return ai.ChatResponse{}, nil
}
func (m *fakeEmbedProvider) ChatStream(context.Context, ai.ChatRequest, func(string) error) error {
	return nil
}
func (m *fakeEmbedProvider) Embed(_ context.Context, texts []string) ([][]float32, error) {
	if m.err != nil {
		return nil, m.err
	}
	vectors := make([][]float32, len(texts))
	for i := range texts {
		vectors[i] = m.vector
	}
	return vectors, nil
}

func TestBuildProfile_StoresInterestVector(t *testing.T) {
	service, store, _ := newTestService(t)
	service.SetEmbedder(&fakeEmbedProvider{vector: []float32{0.1, 0.2, 0.3}})

	if _, err := service.Record(context.Background(), 7, []EventInput{
		{EventID: "e1", VideoID: 1, Action: ActionLike},
	}); err != nil {
		t.Fatalf("record failed: %v", err)
	}
	if _, err := service.BuildProfile(context.Background(), 7); err != nil {
		t.Fatalf("build profile failed: %v", err)
	}

	snapshot, err := store.FindProfile(context.Background(), 7)
	if err != nil {
		t.Fatalf("find profile failed: %v", err)
	}
	if snapshot.EmbeddingJSON == "" {
		t.Fatal("embedding should be persisted")
	}

	profile, err := service.GetProfile(context.Background(), 7)
	if err != nil {
		t.Fatalf("get profile failed: %v", err)
	}
	if len(profile.Vector) != 3 || profile.Vector[0] != 0.1 {
		t.Fatalf("vector = %v, want [0.1 0.2 0.3]", profile.Vector)
	}
	vector, err := service.ProfileVector(context.Background(), 7)
	if err != nil || len(vector) != 3 {
		t.Fatalf("profile vector = %v, err = %v", vector, err)
	}
}

func TestBuildProfile_EmbedFailureKeepsProfile(t *testing.T) {
	service, store, _ := newTestService(t)
	service.SetEmbedder(&fakeEmbedProvider{err: errors.New("embed down")})

	if _, err := service.Record(context.Background(), 7, []EventInput{
		{EventID: "e1", VideoID: 1, Action: ActionLike},
	}); err != nil {
		t.Fatalf("record failed: %v", err)
	}
	profile, err := service.BuildProfile(context.Background(), 7)
	if err != nil {
		t.Fatalf("embed failure should not block profile build: %v", err)
	}
	if len(profile.LongTerm) == 0 {
		t.Fatal("profile interests should still be produced")
	}

	snapshot, err := store.FindProfile(context.Background(), 7)
	if err != nil {
		t.Fatalf("find profile failed: %v", err)
	}
	if snapshot.EmbeddingJSON != "" {
		t.Fatalf("embedding should stay empty on failure, got %q", snapshot.EmbeddingJSON)
	}
}

func TestBuildProfile_DimensionWeightsUseWatchRatio(t *testing.T) {
	service, _, videos := newTestService(t)
	fixed := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return fixed }

	videos.items[3] = &video.Video{ID: 3, Title: "森林徒步", Tags: "森林,徒步", Duration: 20}
	videos.items[4] = &video.Video{ID: 4, Title: "海边冲浪", Tags: "海边,冲浪", Duration: 20}
	sameTime := fixed.Add(-time.Hour)
	if _, err := service.Record(context.Background(), 7, []EventInput{
		{EventID: "w1", VideoID: 3, Action: ActionPlay, DurationMS: 18000, CreatedAt: &sameTime},
		{EventID: "w2", VideoID: 4, Action: ActionPlay, DurationMS: 1000, CreatedAt: &sameTime},
	}); err != nil {
		t.Fatalf("record failed: %v", err)
	}

	profile, err := service.BuildProfile(context.Background(), 7)
	if err != nil {
		t.Fatalf("build profile failed: %v", err)
	}
	weights := make(map[string]float64, len(profile.Dimensions))
	for _, item := range profile.Dimensions {
		weights[item.Key] = item.Weight
	}
	if weights["forest"] <= weights["seaside"] {
		t.Fatalf("dimensions = %+v, want forest stronger than seaside", profile.Dimensions)
	}
	if weights["forest"] <= 0 || weights["seaside"] <= 0 {
		t.Fatalf("dimensions = %+v, want both positive", profile.Dimensions)
	}

	viaService, err := service.DimensionWeights(context.Background(), 7)
	if err != nil {
		t.Fatalf("dimension weights failed: %v", err)
	}
	if viaService["forest"] <= viaService["seaside"] {
		t.Fatalf("dimension weights = %+v, want forest stronger than seaside", viaService)
	}
}

func TestStats_ReportAndPlayDuration(t *testing.T) {
	service, _, _ := newTestService(t)
	fixed := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return fixed }

	if _, err := service.Record(context.Background(), 7, []EventInput{
		{EventID: "p1", VideoID: 1, Action: ActionPlay, DurationMS: 1000},
		{EventID: "p2", VideoID: 1, Action: ActionPlay, DurationMS: 3000},
		{EventID: "r1", VideoID: 2, Action: ActionReport},
	}); err != nil {
		t.Fatalf("record failed: %v", err)
	}

	report, err := service.Stats(context.Background(), 7)
	if err != nil {
		t.Fatalf("stats failed: %v", err)
	}
	if report.ReportPerPlay != 0.5 {
		t.Fatalf("report_per_play = %v, want 0.5", report.ReportPerPlay)
	}
	if report.AvgPlayDurationMS != 2000 {
		t.Fatalf("avg_play_duration_ms = %v, want 2000", report.AvgPlayDurationMS)
	}
	if report.Actions[ActionReport] != 1 {
		t.Fatalf("report count = %d, want 1", report.Actions[ActionReport])
	}
}

func TestExportEvents_WindowAndLimit(t *testing.T) {
	service, _, _ := newTestService(t)
	fixed := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return fixed }

	old := fixed.Add(-10 * 24 * time.Hour)
	recent := fixed.Add(-time.Hour)
	if _, err := service.Record(context.Background(), 7, []EventInput{
		{EventID: "old", VideoID: 1, Action: ActionLike, CreatedAt: &old},
		{EventID: "new1", VideoID: 1, Action: ActionPlay, CreatedAt: &recent},
		{EventID: "new2", VideoID: 2, Action: ActionLike, CreatedAt: &recent},
	}); err != nil {
		t.Fatalf("record failed: %v", err)
	}

	events, err := service.ExportEvents(context.Background(), 7, 1)
	if err != nil {
		t.Fatalf("export failed: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("len(events) = %d, want 1", len(events))
	}
	if events[0].EventID == "old" {
		t.Fatal("events outside the window should be filtered")
	}
}

func TestStats_ComputesRates(t *testing.T) {
	service, _, _ := newTestService(t)
	fixed := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return fixed }
	ctx := context.Background()

	if _, err := service.Record(ctx, 7, []EventInput{
		{EventID: "e7-1", VideoID: 1, Action: ActionImpression},
		{EventID: "e7-2", VideoID: 1, Action: ActionPlay},
		{EventID: "e7-3", VideoID: 1, Action: ActionComplete},
		{EventID: "e7-4", VideoID: 1, Action: ActionLike},
		{EventID: "e7-5", VideoID: 1, Action: ActionComment},
	}); err != nil {
		t.Fatalf("record account 7 failed: %v", err)
	}
	if _, err := service.Record(ctx, 8, []EventInput{
		{EventID: "e8-1", VideoID: 2, Action: ActionPlay},
	}); err != nil {
		t.Fatalf("record account 8 failed: %v", err)
	}
	if _, err := service.BuildProfile(ctx, 7); err != nil {
		t.Fatalf("build failed: %v", err)
	}

	report, err := service.Stats(ctx, 7)
	if err != nil {
		t.Fatalf("stats failed: %v", err)
	}
	if report.WindowDays != 7 {
		t.Fatalf("window = %d, want 7", report.WindowDays)
	}
	if report.Accounts != 2 || report.Profiles != 1 {
		t.Fatalf("accounts = %d profiles = %d, want 2/1", report.Accounts, report.Profiles)
	}
	expected := map[string]int64{
		ActionImpression: 1,
		ActionPlay:       2,
		ActionComplete:   1,
		ActionLike:       1,
		ActionComment:    1,
	}
	for action, want := range expected {
		if got := report.Actions[action]; got != want {
			t.Fatalf("%s = %d, want %d", action, got, want)
		}
	}
	if report.PlayPerImpression != 2 || report.CompletePerPlay != 0.5 ||
		report.LikePerPlay != 0.5 || report.CommentPerPlay != 0.5 {
		t.Fatalf("unexpected rates: %+v", report)
	}
}
