package dimensionpool

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"time"

	"feedsystem_video_go/internal/dimension"
	"feedsystem_video_go/internal/video"
	"feedsystem_video_go/internal/videoai"
)

// Builder 把视频分析结果映射到固定一级维度并写入内容池。
// 它实现 videoai.DimensionSink，分析成功后增量入池，不依赖每日批处理。
type Builder struct {
	pool     Pool
	taxonomy *dimension.Taxonomy
	now      func() time.Time
}

var _ videoai.DimensionSink = (*Builder)(nil)

func NewBuilder(pool Pool, taxonomy *dimension.Taxonomy) *Builder {
	if taxonomy == nil {
		taxonomy = dimension.Default()
	}
	return &Builder{pool: pool, taxonomy: taxonomy, now: time.Now}
}

// IndexVideo 将一条视频按标签与摘要映射到一个或多个维度池。
// 没有任何维度命中时放入“其他”，保证所有内容都有兜底召回路径。
func (b *Builder) IndexVideo(ctx context.Context, videoID uint, tags []string, summary string, qualityScore int, hotScore float64, createdAt time.Time) error {
	if b == nil || b.pool == nil || videoID == 0 {
		return nil
	}

	texts := make([]string, 0, len(tags)+1)
	texts = append(texts, tags...)
	if strings.TrimSpace(summary) != "" {
		texts = append(texts, summary)
	}

	dimensions := b.taxonomy.MapTexts(texts...)
	if len(dimensions) == 0 {
		dimensions = []string{dimension.OtherKey}
	}

	score := PoolScore(qualityScore, hotScore, createdAt, b.now())
	entries := make([]Entry, 0, len(dimensions))
	for _, key := range dimensions {
		entries = append(entries, Entry{Dimension: key, VideoID: videoID, Score: score})
	}
	return b.pool.AddBatch(ctx, entries)
}

// PoolScore 是维度池的排序分：质量分为主，热度做对数平滑，越新的视频略有加成。
func PoolScore(qualityScore int, hotScore float64, createdAt, now time.Time) float64 {
	quality := float64(qualityScore)
	if quality <= 0 {
		quality = 50
	}
	if quality > 100 {
		quality = 100
	}
	hot := math.Log1p(math.Max(hotScore, 0)) * 5

	ageDays := now.Sub(createdAt).Hours() / 24
	if ageDays < 0 {
		ageDays = 0
	}
	freshness := 24 / (1 + ageDays)
	return quality + hot + freshness
}

// VideoLister 是重建维度池所需的视频读取能力。
type VideoLister interface {
	FindLatest(ctx context.Context, limit, offset int) ([]*video.Video, error)
}

// MetaFinder 是重建维度池所需的 AI 元数据读取能力。
type MetaFinder interface {
	FindByVideoIDs(ctx context.Context, ids []uint) ([]*videoai.VideoAIMeta, error)
}

// Rebuilder 从最近视频与 AI 元数据全量重建维度池，用于冷启动或每日刷新。
type Rebuilder struct {
	builder *Builder
	videos  VideoLister
	metas   MetaFinder
}

func NewRebuilder(builder *Builder, videos VideoLister, metas MetaFinder) *Rebuilder {
	return &Rebuilder{builder: builder, videos: videos, metas: metas}
}

// Rebuild 读取最近 limit 条公开视频并重新入池，返回成功写入的视频数。
func (r *Rebuilder) Rebuild(ctx context.Context, limit int) (int, error) {
	if r == nil || r.builder == nil || r.videos == nil {
		return 0, nil
	}
	if limit <= 0 {
		limit = 500
	}

	videos, err := r.videos.FindLatest(ctx, limit, 0)
	if err != nil {
		return 0, err
	}
	if len(videos) == 0 {
		return 0, nil
	}

	metaByID := make(map[uint]*videoai.VideoAIMeta)
	if r.metas != nil {
		ids := make([]uint, 0, len(videos))
		for _, item := range videos {
			ids = append(ids, item.ID)
		}
		metas, err := r.metas.FindByVideoIDs(ctx, ids)
		if err != nil {
			return 0, err
		}
		for _, meta := range metas {
			metaByID[meta.VideoID] = meta
		}
	}

	indexed := 0
	for _, item := range videos {
		tags := splitTags(item.Tags, item.ContentTags)
		summary := ""
		quality := 0
		if meta, ok := metaByID[item.ID]; ok {
			tags = append(tags, decodeMetaTags(meta.Tags)...)
			summary = meta.Summary
			quality = meta.QualityScore
		}
		hotScore := float64(item.ViewCount + item.LikeCount*2 + item.CommentCount*5)
		if err := r.builder.IndexVideo(ctx, item.ID, tags, summary, quality, hotScore, item.CreatedAt); err != nil {
			return indexed, err
		}
		indexed++
	}
	return indexed, nil
}

func splitTags(groups ...string) []string {
	seen := make(map[string]bool)
	result := make([]string, 0)
	for _, group := range groups {
		if strings.TrimSpace(group) == "" {
			continue
		}
		items := strings.FieldsFunc(group, func(r rune) bool {
			return r == ',' || r == '，' || r == '、' || r == '|'
		})
		for _, item := range items {
			tag := strings.TrimSpace(strings.TrimPrefix(item, "#"))
			if tag == "" || seen[tag] {
				continue
			}
			seen[tag] = true
			result = append(result, tag)
		}
	}
	return result
}

func decodeMetaTags(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var tags []string
	if err := json.Unmarshal([]byte(raw), &tags); err != nil {
		return nil
	}
	return tags
}
