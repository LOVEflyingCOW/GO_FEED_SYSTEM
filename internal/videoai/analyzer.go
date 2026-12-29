package videoai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"feedsystem_video_go/internal/ai"
	"feedsystem_video_go/internal/moderation"
	"feedsystem_video_go/internal/pkg/logger"
	"feedsystem_video_go/internal/video"
	"feedsystem_video_go/internal/videoai/vectorindex"
)

const (
	defaultMaxImageBytes = 4 << 20 // 4MB，超过则不带图，避免请求体爆炸
	maxTags              = 8
	maxTagRunes          = 20
	maxSummaryRunes      = 300
	maxReasonRunes       = 100
)

const analyzeSystemPrompt = `你是视频平台的内容理解助手。请根据视频标题、简介、标签和随消息附带的画面（封面与视频关键帧），输出严格的 JSON 对象，不要输出任何解释文字或 Markdown 代码块。
多张图片来自同一视频的不同时间点，请综合它们的共同与差异信息提炼标签和摘要。
JSON 字段：
- tags: 3 到 8 个中文短标签，每个不超过 10 个字
- summary: 一句话摘要，不超过 100 字，只描述可见信息
- quality_score: 0 到 100 的整数，评估内容完整度与信息量，不是评估喜好
- quality_reason: 不超过 50 字，说明打分依据
如果信息不足，不要编造地点、人物、价格或步骤。`

// VideoReader 是分析器需要的最小视频读取能力。
type VideoReader interface {
	FindByID(ctx context.Context, id uint) (*video.Video, error)
}

// TagSyncer 把 AI 标签同步到视频主表与搜索索引；失败不影响分析结果落库。
type TagSyncer interface {
	SyncTags(ctx context.Context, videoID uint, tags []string) error
}

// DimensionSink 把分析结果映射到维度内容池；失败只影响池召回，不回滚分析结果。
type DimensionSink interface {
	IndexVideo(ctx context.Context, videoID uint, tags []string, summary string, qualityScore int, hotScore float64, createdAt time.Time) error
}

type Analyzer struct {
	provider      ai.Provider
	videos        VideoReader
	repo          Repo
	auditor       moderation.Auditor
	syncer        TagSyncer
	dimension     DimensionSink
	vectorIndex   vectorindex.Index
	frames        FrameExtractor
	uploadDir     string
	model         string
	embedModel    string
	maxImageBytes int64
}

func NewAnalyzer(provider ai.Provider, videos VideoReader, repo Repo, uploadDir, model string) *Analyzer {
	return &Analyzer{
		provider:      provider,
		videos:        videos,
		repo:          repo,
		uploadDir:     uploadDir,
		model:         model,
		maxImageBytes: defaultMaxImageBytes,
	}
}

// SetAuditor 注入机器审核器：AI 生成文本同样要进入审核，不能成为绕过审核的通道。
func (a *Analyzer) SetAuditor(auditor moderation.Auditor) {
	a.auditor = auditor
}

// SetTagSyncer 注入标签同步器：把 AI 标签回写到视频主表与 ES。
func (a *Analyzer) SetTagSyncer(syncer TagSyncer) {
	a.syncer = syncer
}

// SetDimensionSink 注入维度池写入器：分析成功后增量入池，供维度召回使用。
func (a *Analyzer) SetDimensionSink(sink DimensionSink) {
	a.dimension = sink
}

// SetFrameExtractor 注入关键帧抽取器：覆盖理解从单张封面扩展为封面 + 多帧，
// 抽取失败时自动退化为只带封面，不影响分析结果落库。
func (a *Analyzer) SetFrameExtractor(extractor FrameExtractor) {
	a.frames = extractor
}

// SetVectorIndex 注入向量索引：分析成功后的摘要向量写入索引，供相似视频与混合检索使用。
func (a *Analyzer) SetVectorIndex(index vectorindex.Index) {
	a.vectorIndex = index
}

// SetEmbedModel 记录生成向量所用的 embedding 模型，落库后用于版本隔离与回填判断。
func (a *Analyzer) SetEmbedModel(model string) {
	a.embedModel = model
}

// Analyze 执行一次完整分析。返回错误表示本次失败，由 Worker 决定是否重试。
func (a *Analyzer) Analyze(ctx context.Context, videoID uint) error {
	if a.provider == nil {
		return a.repo.UpdateStatus(ctx, videoID, StatusSkipped, "ai provider disabled")
	}

	_ = a.repo.UpdateStatus(ctx, videoID, StatusProcessing, "")

	item, err := a.videos.FindByID(ctx, videoID)
	if err != nil {
		a.fail(ctx, videoID, fmt.Errorf("load video: %w", err))
		return err
	}

	images, framePaths := a.visualInputs(ctx, item)

	response, err := a.provider.Chat(ctx, ai.ChatRequest{
		Task:  "content.analyze",
		Model: a.model,
		Messages: []ai.ChatMessage{
			{Role: "system", Content: analyzeSystemPrompt},
			{Role: "user", Content: buildUserContent(item)},
		},
		Images:      images,
		Temperature: 0.2,
		MaxTokens:   800,
		RequireJSON: true,
		TaskData:    map[string]any{"video_id": item.ID},
	})
	if err != nil {
		a.fail(ctx, videoID, fmt.Errorf("chat: %w", err))
		return err
	}

	output, err := parseAnalyzeOutput(response.Text)
	if err != nil {
		a.fail(ctx, videoID, err)
		return err
	}

	tagsJSON, err := json.Marshal(output.Tags)
	if err != nil {
		a.fail(ctx, videoID, err)
		return err
	}

	framesJSON := ""
	if len(framePaths) > 0 {
		if encoded, err := json.Marshal(framePaths); err == nil {
			framesJSON = string(encoded)
		}
	}

	now := time.Now()
	meta := &VideoAIMeta{
		VideoID:       videoID,
		Tags:          string(tagsJSON),
		Summary:       output.Summary,
		QualityScore:  output.QualityScore,
		QualityReason: output.QualityReason,
		Frames:        framesJSON,
		Status:        StatusDone,
		Provider:      response.Provider,
		Model:         response.Model,
		PromptVersion: PromptVersion,
		AnalyzedAt:    &now,
	}
	// 标题/简介/标签/摘要分别向量化，检索时按视频聚合最高分，提升长文本召回
	texts := buildEmbeddingTexts(item, output.Summary, output.Tags)
	var embedVectors [][]float32
	if len(texts) > 0 {
		if vectors, err := a.provider.Embed(ctx, texts); err != nil {
			logger.Printf("[VideoAI] failed to embed video %d: %v", videoID, err)
		} else if len(vectors) > 0 && len(vectors[0]) > 0 {
			embedVectors = vectors
			if encoded, err := json.Marshal(vectors[0]); err == nil {
				meta.Embedding = string(encoded)
				meta.EmbedModel = a.embedModel
				meta.EmbedDim = len(vectors[0])
			}
		}
	}

	if err := a.repo.Upsert(ctx, meta); err != nil {
		return err
	}

	// 维度池是派生数据：写入失败只影响维度召回，不回滚已落库的分析结果
	if a.dimension != nil {
		dimTags := append([]string(nil), output.Tags...)
		for _, tag := range strings.Split(item.Tags, ",") {
			if tag = strings.TrimSpace(tag); tag != "" {
				dimTags = append(dimTags, tag)
			}
		}
		hotScore := float64(item.ViewCount + item.LikeCount*2 + item.CommentCount*5)
		if err := a.dimension.IndexVideo(ctx, videoID, dimTags, output.Summary, output.QualityScore, hotScore, item.CreatedAt); err != nil {
			logger.Printf("[VideoAI] failed to index dimension pool for video %d: %v", videoID, err)
		}
	}

	// 索引是派生数据：写失败只影响召回，不回滚已落库的分析结果
	if a.vectorIndex != nil && meta.Embedding != "" {
		if segmented, ok := a.vectorIndex.(vectorindex.SegmentIndex); ok && len(embedVectors) > 0 {
			if err := segmented.UpsertSegments(ctx, videoID, embedVectors); err != nil {
				logger.Printf("[VideoAI] failed to index segments for video %d: %v", videoID, err)
			}
		} else if vector, err := DecodeEmbedding(meta.Embedding); err != nil {
			logger.Printf("[VideoAI] failed to decode embedding for video %d: %v", videoID, err)
		} else if err := a.vectorIndex.Upsert(ctx, videoID, vector); err != nil {
			logger.Printf("[VideoAI] failed to index embedding for video %d: %v", videoID, err)
		}
	}

	// 同步是派生动作：失败只影响标签检索，不回滚已落库的分析结果
	if a.syncer != nil {
		if err := a.syncer.SyncTags(ctx, videoID, output.Tags); err != nil {
			logger.Printf("[VideoAI] failed to sync ai tags for video %d: %v", videoID, err)
		}
	}

	if a.auditor != nil {
		content := output.Summary + " " + strings.Join(output.Tags, " ")
		a.auditor.AuditContent(ctx, moderation.TargetVideo, videoID, content)
	}
	return nil
}

func (a *Analyzer) fail(ctx context.Context, videoID uint, err error) {
	message := err.Error()
	if utf8.RuneCountInString(message) > 500 {
		message = string([]rune(message)[:500])
	}
	_ = a.repo.UpdateStatus(ctx, videoID, StatusFailed, message)
}

// maxEmbeddingTextRunes 限制单段文本长度，避免超长简介拖慢 embedding 与放大噪声。
const maxEmbeddingTextRunes = 200

// buildEmbeddingTexts 生成多段向量文本：标题、简介、标签、摘要。
// 去重并截断，空视频信息返回 nil，由调用方跳过 embedding。
func buildEmbeddingTexts(item *video.Video, summary string, tags []string) []string {
	texts := make([]string, 0, 4)
	seen := make(map[string]bool, 4)

	add := func(raw string) {
		s := strings.TrimSpace(raw)
		if s == "" {
			return
		}
		if runes := []rune(s); len(runes) > maxEmbeddingTextRunes {
			s = string(runes[:maxEmbeddingTextRunes])
		}
		if seen[s] {
			return
		}
		seen[s] = true
		texts = append(texts, s)
	}

	if item != nil {
		add(item.Title)
		add(item.Description)
	}
	add(strings.Join(tags, " "))
	add(summary)
	return texts
}

func buildUserContent(item *video.Video) string {
	var builder strings.Builder
	builder.WriteString("标题：")
	builder.WriteString(item.Title)
	if item.Description != "" {
		builder.WriteString("\n简介：")
		builder.WriteString(item.Description)
	}
	if item.Tags != "" {
		builder.WriteString("\n作者标签：")
		builder.WriteString(item.Tags)
	}
	if item.Duration > 0 {
		builder.WriteString(fmt.Sprintf("\n时长：%d 秒", item.Duration))
	}
	return builder.String()
}

// coverImages 读取本地封面文件并转 base64。
// 任何一步失败都只是“本次不带图”，不能让整个分析失败。
func (a *Analyzer) coverImages(item *video.Video) []ai.ImageInput {
	if item.CoverPath == "" {
		return nil
	}
	path := item.CoverPath
	if !filepath.IsAbs(path) {
		path = filepath.Join(a.uploadDir, path)
	}

	info, err := os.Stat(path)
	if err != nil || info.Size() == 0 || info.Size() > a.maxImageBytes {
		if err != nil {
			logger.Printf("[VideoAI] cover not readable for video %d: %v", item.ID, err)
		}
		return nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		logger.Printf("[VideoAI] failed to read cover for video %d: %v", item.ID, err)
		return nil
	}

	return []ai.ImageInput{{
		MIMEType: mimeTypeByExt(path),
		Base64:   base64.StdEncoding.EncodeToString(data),
	}}
}

// maxVisualImages 是单次分析携带的图片总数上限（封面 + 关键帧），控制请求体大小。
const maxVisualImages = 4

// visualInputs 汇总封面与关键帧。任何一路读取失败都只是少带图，不影响分析主链路。
func (a *Analyzer) visualInputs(ctx context.Context, item *video.Video) ([]ai.ImageInput, []string) {
	images := a.coverImages(item)
	remaining := maxVisualImages - len(images)
	if remaining <= 0 {
		return images, nil
	}
	frames, paths := a.keyframeImages(ctx, item, remaining)
	return append(images, frames...), paths
}

func (a *Analyzer) keyframeImages(ctx context.Context, item *video.Video, limit int) ([]ai.ImageInput, []string) {
	if a.frames == nil || item.VideoPath == "" || limit <= 0 {
		return nil, nil
	}

	frames, err := a.frames.Extract(ctx, item.ID, item.VideoPath, item.Duration)
	if err != nil {
		logger.Printf("[VideoAI] failed to extract keyframes for video %d: %v", item.ID, err)
	}
	if len(frames) > limit {
		frames = frames[:limit]
	}

	images := make([]ai.ImageInput, 0, len(frames))
	paths := make([]string, 0, len(frames))
	for _, frame := range frames {
		data, err := readImageFile(frame.Path, a.maxImageBytes)
		if err != nil {
			logger.Printf("[VideoAI] failed to read keyframe %s: %v", frame.Path, err)
			continue
		}
		images = append(images, ai.ImageInput{
			MIMEType: frame.MIMEType,
			Base64:   base64.StdEncoding.EncodeToString(data),
		})
		paths = append(paths, frame.RelPath)
	}
	return images, paths
}

func readImageFile(path string, maxBytes int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Size() == 0 {
		return nil, fmt.Errorf("empty image: %s", path)
	}
	if info.Size() > maxBytes {
		return nil, fmt.Errorf("image too large: %d bytes", info.Size())
	}
	return os.ReadFile(path)
}

func mimeTypeByExt(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	default:
		return "image/jpeg"
	}
}

type analyzeOutput struct {
	Tags          []string `json:"tags"`
	Summary       string   `json:"summary"`
	QualityScore  int      `json:"quality_score"`
	QualityReason string   `json:"quality_reason"`
}

// parseAnalyzeOutput 对模型输出做“先清洗、再校验”。
// 模型输出属于不可信输入，必须在写库前完成结构、长度与范围检查。
func parseAnalyzeOutput(raw string) (*analyzeOutput, error) {
	cleaned := stripCodeFence(raw)
	if cleaned == "" {
		return nil, errors.New("empty model output")
	}

	var output analyzeOutput
	if err := json.Unmarshal([]byte(cleaned), &output); err != nil {
		return nil, fmt.Errorf("invalid json: %w", err)
	}
	output.normalize()
	if err := output.validate(); err != nil {
		return nil, err
	}
	return &output, nil
}

func stripCodeFence(raw string) string {
	text := strings.TrimSpace(raw)
	if !strings.HasPrefix(text, "```") {
		return text
	}
	if index := strings.Index(text, "\n"); index >= 0 {
		text = text[index+1:]
	}
	text = strings.TrimSuffix(strings.TrimSpace(text), "```")
	return strings.TrimSpace(text)
}

func (o *analyzeOutput) normalize() {
	tags := make([]string, 0, len(o.Tags))
	for _, tag := range o.Tags {
		tag = strings.TrimSpace(tag)
		if tag != "" {
			tags = append(tags, tag)
		}
	}
	o.Tags = tags
	o.Summary = strings.TrimSpace(o.Summary)
	o.QualityReason = strings.TrimSpace(o.QualityReason)
}

func (o *analyzeOutput) validate() error {
	if len(o.Tags) == 0 || len(o.Tags) > maxTags {
		return fmt.Errorf("invalid tag count: %d", len(o.Tags))
	}
	for _, tag := range o.Tags {
		if utf8.RuneCountInString(tag) > maxTagRunes {
			return fmt.Errorf("tag too long: %s", tag)
		}
	}
	if o.Summary == "" {
		return errors.New("summary is empty")
	}
	if utf8.RuneCountInString(o.Summary) > maxSummaryRunes {
		return fmt.Errorf("summary too long: %d runes", utf8.RuneCountInString(o.Summary))
	}
	if o.QualityScore < 0 || o.QualityScore > 100 {
		return fmt.Errorf("quality score out of range: %d", o.QualityScore)
	}
	if utf8.RuneCountInString(o.QualityReason) > maxReasonRunes {
		return fmt.Errorf("quality reason too long: %d runes", utf8.RuneCountInString(o.QualityReason))
	}
	return nil
}
