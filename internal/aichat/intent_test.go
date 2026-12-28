package aichat

import (
	"context"
	"errors"
	"testing"

	"feedsystem_video_go/internal/ai"

	"github.com/stretchr/testify/assert"
)

func TestClassify_RuleHits(t *testing.T) {
	c := NewIntentClassifier()
	cases := []struct {
		question string
		want     string
	}{
		{"露营相关视频推荐一下", IntentRetrieval},
		{"有没有海边露营的视频", IntentRetrieval},
		{"再说说刚才那个", IntentFollowUp},
		{"这个怎么样", IntentFollowUp},
		{"那个视频多少钱", IntentFollowUp},
		{"作者是谁", IntentCreator},
		{"谁发的这个视频", IntentCreator},
		{"你好", IntentGeneralChat},
		{"你是谁", IntentGeneralChat},
	}
	for _, cse := range cases {
		got := c.Classify(context.Background(), cse.question)
		assert.Equal(t, cse.want, got, cse.question)
	}
}

func TestClassify_ObviousRetrievalSkippedLLM(t *testing.T) {
	mock := &countingLLM{}
	c := NewIntentClassifier()
	c.SetLLM(mock, "test")

	got := c.Classify(context.Background(), "推荐几部最新的科幻片")
	assert.Equal(t, IntentRetrieval, got)
	assert.Equal(t, 0, mock.times, "obvious retrieval should not call LLM")
}

func TestClassify_LLMEscalation(t *testing.T) {
	// 规则没命中且不是 obvious retrieval 的问题会升级到 LLM
	mock := &countingLLM{response: IntentCreator}
	c := NewIntentClassifier()
	c.SetLLM(mock, "test")

	// "生成这条内容的主体是谁" 不含 chat/creator/followUp/obvious retrieval 任何 marker
	got := c.Classify(context.Background(), "生成这条内容的主体是谁")
	assert.Equal(t, IntentCreator, got)
	assert.Greater(t, mock.times, 0, "LLM should be called for ambiguous question")
}

func TestClassify_LLMFailureFallsBack(t *testing.T) {
	mock := &countingLLM{err: errors.New("model down")}
	c := NewIntentClassifier()
	c.SetLLM(mock, "test")

	// 闲聊命中 chatMarkers，不走 LLM
	got := c.Classify(context.Background(), "你好")
	assert.Equal(t, IntentGeneralChat, got)
	assert.Equal(t, 0, mock.times)

	// 未知问题触发 LLM，失败回退 retrieval
	got = c.Classify(context.Background(), "我想知道一些好玩的事")
	assert.Equal(t, IntentRetrieval, got)
	assert.Equal(t, 1, mock.times)
}

func TestClassify_NoLLMProvider(t *testing.T) {
	c := NewIntentClassifier()
	got := c.Classify(context.Background(), "我想知道一些好玩的事")
	assert.Equal(t, IntentRetrieval, got)
}

// countingLLM 实现 ai.Provider，专门用于意图分类器测试
type countingLLM struct {
	response string
	err      error
	times    int
}

func (p *countingLLM) Name() string { return "counting" }
func (p *countingLLM) Chat(_ context.Context, _ ai.ChatRequest) (ai.ChatResponse, error) {
	p.times++
	if p.err != nil {
		return ai.ChatResponse{}, p.err
	}
	return ai.ChatResponse{Text: p.response}, nil
}
func (p *countingLLM) ChatStream(_ context.Context, _ ai.ChatRequest, _ func(string) error) error {
	return nil
}
func (p *countingLLM) Embed(_ context.Context, _ []string) ([][]float32, error) {
	return nil, nil
}
