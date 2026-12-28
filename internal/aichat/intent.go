package aichat

import (
	"context"
	"strings"
	"unicode/utf8"

	"feedsystem_video_go/internal/ai"
)

// 规则关键词表——命中即直接给出意图，不调 LLM
var (
	followUpMarkers = []string{
		"这个", "那个", "它", "他", "她", "这部", "那部",
		"继续", "刚才", "上次", "之前", "那个视频", "这个视频",
		"再说说", "再详细", "展开讲", "具体", "然后呢", "之后呢",
		"多少钱", "在哪里", "怎么买", "哪里买", "怎么选",
		"有没有别的", "还有吗", "类似的", "同类型",
	}
	creatorMarkers = []string{
		"作者", "UP主", "博主", "UP 主",
		"谁发的", "谁做的", "谁拍的", "谁录的",
		"作者是谁", "叫什么名字", "用户名",
	}
	chatMarkers = []string{
		"你好", "嗨", "在吗", "谢谢", "再见",
		"你是谁", "你能干什么", "你会什么",
	}
)

// IntentClassifier 对用户输入做意图分类。
// 规则优先，命中即返回；不命中时 LLM 非空则升级到模型分类（低成本 prompt）。
type IntentClassifier struct {
	provider ai.Provider // 可选
	model    string
}

func NewIntentClassifier() *IntentClassifier {
	return &IntentClassifier{}
}

func (c *IntentClassifier) SetLLM(provider ai.Provider, model string) {
	c.provider = provider
	c.model = model
}

// Classify 返回四种意图标签之一：retrieval / follow_up / creator / general_chat。
// 默认回退 retrieval，短视频场景下大多数问题都是找内容。
func (c *IntentClassifier) Classify(ctx context.Context, question string) string {
	trimmed := strings.TrimSpace(question)
	if trimmed == "" {
		return IntentUnknown
	}

	if hitAny(trimmed, chatMarkers) {
		return IntentGeneralChat
	}
	if hitAny(trimmed, creatorMarkers) {
		return IntentCreator
	}
	if hitAny(trimmed, followUpMarkers) {
		return IntentFollowUp
	}

	// 规则没命中，且不是明显检索问题时才调 LLM
	if c.provider != nil && utf8.RuneCountInString(trimmed) <= 80 && !isObviousRetrieval(trimmed) {
		if intent, err := c.llmClassify(ctx, trimmed); err == nil && intent != IntentUnknown {
			return intent
		}
	}

	return IntentRetrieval
}

func (c *IntentClassifier) llmClassify(ctx context.Context, question string) (string, error) {
	prompt := "把短视频场景下的用户问题分类为四标签之一：retrieval（找视频）/ follow_up（追问上一个）/ creator（问创作者）/ general_chat（闲聊）。只输出标签本身。问题：" + question

	resp, err := c.provider.Chat(ctx, ai.ChatRequest{
		Task:        "intent.classify",
		Model:       c.model,
		Messages:    []ai.ChatMessage{{Role: "user", Content: prompt}},
		Temperature: 0.1,
		MaxTokens:   20,
	})
	if err != nil {
		return "", err
	}
	switch strings.ToLower(strings.TrimSpace(resp.Text)) {
	case IntentRetrieval, IntentFollowUp, IntentCreator, IntentGeneralChat:
		return strings.ToLower(strings.TrimSpace(resp.Text)), nil
	}
	return IntentUnknown, nil
}

func hitAny(s string, markers []string) bool {
	lower := strings.ToLower(s)
	for _, m := range markers {
		if strings.Contains(lower, strings.ToLower(m)) {
			return true
		}
	}
	return false
}

// isObviousRetrieval 命中即跳过 LLM 直接返回 retrieval
func isObviousRetrieval(s string) bool {
	markers := []string{
		"有没有", "有没有推荐", "推荐一下", "想看", "找一下", "找个",
		"介绍一下", "有什么好", "哪些", "推荐一些", "推荐几部", "推荐几个",
		"排行", "排名", "热门", "最新", "最近",
	}
	return hitAny(s, markers)
}
