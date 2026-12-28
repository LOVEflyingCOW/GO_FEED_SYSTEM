package video

import (
	"context"
	"strings"

	"feedsystem_video_go/internal/search"
)

// AITagSyncer 把 AI 生成的标签合并进视频主表与搜索索引。
// 只写 content_tags，不覆盖作者手写的 tags，避免 AI 结果污染原始创作信息。
type AITagSyncer struct {
	repo    *VideoRepository
	indexer SearchIndexer
}

func NewAITagSyncer(repo *VideoRepository, indexer SearchIndexer) *AITagSyncer {
	return &AITagSyncer{repo: repo, indexer: indexer}
}

func (s *AITagSyncer) SyncTags(ctx context.Context, videoID uint, tags []string) error {
	if videoID == 0 || len(tags) == 0 {
		return nil
	}

	item, err := s.repo.FindByID(ctx, videoID)
	if err != nil {
		return err
	}

	merged := mergeContentTags(item.ContentTags, tags)
	if merged == item.ContentTags || merged == "" {
		return nil
	}

	if err := s.repo.UpdateVideo(ctx, videoID, map[string]interface{}{"content_tags": merged}); err != nil {
		return err
	}

	if s.indexer == nil || !IsPublic(item.Visibility) {
		return nil
	}
	return s.indexer.IndexVideo(ctx, search.VideoDoc{
		ID:           item.ID,
		AccountID:    item.AccountID,
		Username:     item.Username,
		Title:        item.Title,
		TitlePinyin:  search.ToPinyin(item.Title),
		Description:  item.Description,
		Tags:         merged,
		TagsPinyin:   search.ToPinyin(merged),
		ViewCount:    item.ViewCount,
		LikeCount:    item.LikeCount,
		CommentCount: item.CommentCount,
		Visibility:   item.Visibility,
		CreatedAt:    item.CreatedAt,
	})
}

const maxContentTagsRunes = 512

// mergeContentTags 保留已有标签顺序，追加不重复的 AI 标签，并按长度上限截断。
func mergeContentTags(existing string, tags []string) string {
	seen := make(map[string]bool)
	result := make([]string, 0, len(tags)+4)

	appendTag := func(tag string) {
		tag = strings.TrimSpace(tag)
		if tag == "" || seen[tag] {
			return
		}
		seen[tag] = true
		result = append(result, tag)
	}

	for _, tag := range strings.Split(existing, ",") {
		appendTag(tag)
	}
	for _, tag := range tags {
		appendTag(tag)
	}

	merged := strings.Join(result, ",")
	if len([]rune(merged)) <= maxContentTagsRunes {
		return merged
	}
	// 超长时按标签粒度回退，避免把某个标签截成半个词
	trimmed := make([]string, 0, len(result))
	total := 0
	for _, tag := range result {
		length := len([]rune(tag))
		if total+length+1 > maxContentTagsRunes {
			break
		}
		if len(trimmed) > 0 {
			total++
		}
		total += length
		trimmed = append(trimmed, tag)
	}
	return strings.Join(trimmed, ",")
}
