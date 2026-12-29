package search

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"feedsystem_video_go/internal/config"

	"github.com/elastic/go-elasticsearch/v8"
	"github.com/mozillazg/go-pinyin"
)

const DefaultIndex = "feedsystem_videos"

// VideoDoc 是写入 ES 的视频文档结构，仅承载搜索所需字段
type VideoDoc struct {
	ID           uint      `json:"id"`
	AccountID    uint      `json:"account_id"`
	Username     string    `json:"username"`
	Title        string    `json:"title"`
	TitlePinyin  string    `json:"title_pinyin"`
	Description  string    `json:"description"`
	Tags         string    `json:"tags"`
	TagsPinyin   string    `json:"tags_pinyin"`
	ViewCount    int64     `json:"view_count"`
	LikeCount    int64     `json:"like_count"`
	CommentCount int64     `json:"comment_count"`
	Visibility   string    `json:"visibility"`
	CreatedAt    time.Time `json:"created_at"`
	Suggest      []string  `json:"suggest,omitempty"`
}

// VideoSearcher 视频搜索能力，供 feed 搜索与联想使用
type VideoSearcher interface {
	Available() bool
	SearchVideos(ctx context.Context, keyword string, limit, offset int) ([]uint, error)
	Suggest(ctx context.Context, keyword string, limit int) ([]string, error)
}

// SearchFilter 是检索过滤条件，零值表示不过滤。
type SearchFilter struct {
	AuthorID        uint
	Tags            []string
	PublishedAfter  *time.Time
	PublishedBefore *time.Time
}

// HasAny 判断是否设置了任何过滤条件。
func (f SearchFilter) HasAny() bool {
	return f.AuthorID > 0 || len(f.Tags) > 0 || f.PublishedAfter != nil || f.PublishedBefore != nil
}

// Key 返回稳定的过滤条件标识，供检索缓存分桶，避免不同过滤条件互相污染。
func (f SearchFilter) Key() string {
	parts := make([]string, 0, 5)
	if f.AuthorID > 0 {
		parts = append(parts, "author="+strconv.FormatUint(uint64(f.AuthorID), 10))
	}
	if len(f.Tags) > 0 {
		parts = append(parts, "tags="+strings.Join(f.Tags, ","))
	}
	if f.PublishedAfter != nil {
		parts = append(parts, "after="+strconv.FormatInt(f.PublishedAfter.Unix(), 10))
	}
	if f.PublishedBefore != nil {
		parts = append(parts, "before="+strconv.FormatInt(f.PublishedBefore.Unix(), 10))
	}
	return strings.Join(parts, "&")
}

// FilteredVideoSearcher 是 VideoSearcher 的可选扩展：支持结构化过滤条件。
type FilteredVideoSearcher interface {
	SearchVideosWithFilter(ctx context.Context, keyword string, limit, offset int, filter SearchFilter) ([]uint, error)
}

// VideoIndexer 视频索引能力，供视频上下线时同步文档
type VideoIndexer interface {
	Available() bool
	IndexVideo(ctx context.Context, doc VideoDoc) error
	DeleteVideo(ctx context.Context, videoID uint) error
}

type ESClient struct {
	client  *elasticsearch.Client
	index   string
	enabled bool
}

// ErrESDisabled 表示没有配置 Elasticsearch。读操作返回它让调用方退化为 MySQL 搜索；
// 写操作（索引、删除）在未启用时是空操作，返回 nil，避免每次上传都记一条错误日志。
var ErrESDisabled = errors.New("elasticsearch disabled")

func NewESClient(cfg config.ElasticsearchConfig) (*ESClient, error) {
	if len(cfg.Addresses) == 0 {
		return &ESClient{enabled: false}, nil
	}

	esc := elasticsearch.Config{
		Addresses: cfg.Addresses,
	}
	if cfg.Username != "" {
		esc.Username = cfg.Username
		esc.Password = cfg.Password
	}

	client, err := elasticsearch.NewClient(esc)
	if err != nil {
		return nil, err
	}

	index := cfg.Index
	if index == "" {
		index = DefaultIndex
	}

	return &ESClient{client: client, index: index, enabled: true}, nil
}

func (e *ESClient) Available() bool {
	return e != nil && e.enabled && e.client != nil
}

func (e *ESClient) Ping(ctx context.Context) error {
	if !e.Available() {
		return ErrESDisabled
	}
	res, err := e.client.Ping(e.client.Ping.WithContext(ctx))
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.IsError() {
		return fmt.Errorf("elasticsearch ping failed: %s", res.String())
	}
	return nil
}

func (e *ESClient) EnsureIndex(ctx context.Context) error {
	if !e.Available() {
		return nil
	}

	res, err := e.client.Indices.Exists(
		[]string{e.index},
		e.client.Indices.Exists.WithContext(ctx),
	)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	if res.StatusCode == 200 {
		return nil
	}

	createRes, err := e.client.Indices.Create(
		e.index,
		e.client.Indices.Create.WithContext(ctx),
		e.client.Indices.Create.WithBody(strings.NewReader(indexBody)),
	)
	if err != nil {
		return err
	}
	defer func() { _ = createRes.Body.Close() }()
	if createRes.IsError() {
		return fmt.Errorf("failed to create index: %s", createRes.String())
	}
	return nil
}

func (e *ESClient) IndexVideo(ctx context.Context, doc VideoDoc) error {
	if !e.Available() {
		return nil
	}
	if doc.Suggest == nil {
		doc.Suggest = buildSuggestInputs(doc)
	}

	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(doc); err != nil {
		return err
	}

	id := strconv.FormatUint(uint64(doc.ID), 10)
	res, err := e.client.Index(
		e.index,
		&buf,
		e.client.Index.WithContext(ctx),
		e.client.Index.WithDocumentID(id),
	)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.IsError() {
		return fmt.Errorf("failed to index video: %s", res.String())
	}
	return nil
}

func (e *ESClient) DeleteVideo(ctx context.Context, videoID uint) error {
	if !e.Available() {
		return nil
	}

	id := strconv.FormatUint(uint64(videoID), 10)
	res, err := e.client.Delete(
		e.index,
		id,
		e.client.Delete.WithContext(ctx),
	)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.IsError() && res.StatusCode != 404 {
		return fmt.Errorf("failed to delete video: %s", res.String())
	}
	return nil
}

func (e *ESClient) SearchVideos(ctx context.Context, keyword string, limit, offset int) ([]uint, error) {
	return e.SearchVideosWithFilter(ctx, keyword, limit, offset, SearchFilter{})
}

// SearchVideosWithFilter 在关键词检索基础上叠加作者/标签/时间过滤。
func (e *ESClient) SearchVideosWithFilter(ctx context.Context, keyword string, limit, offset int, filter SearchFilter) ([]uint, error) {
	if !e.Available() {
		return nil, ErrESDisabled
	}
	if strings.TrimSpace(keyword) == "" {
		return []uint{}, nil
	}

	query := buildSearchQuery(keyword, limit, offset, filter)
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(query); err != nil {
		return nil, err
	}

	res, err := e.client.Search(
		e.client.Search.WithContext(ctx),
		e.client.Search.WithIndex(e.index),
		e.client.Search.WithBody(&buf),
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.IsError() {
		return nil, fmt.Errorf("elasticsearch search failed: %s", res.String())
	}

	var result struct {
		Hits struct {
			Hits []struct {
				ID     string          `json:"_id"`
				Source json.RawMessage `json:"_source"`
			} `json:"hits"`
		} `json:"hits"`
	}
	if err := json.NewDecoder(res.Body).Decode(&result); err != nil {
		return nil, err
	}

	ids := make([]uint, 0, len(result.Hits.Hits))
	for _, h := range result.Hits.Hits {
		id, err := strconv.ParseUint(h.ID, 10, 64)
		if err != nil {
			continue
		}
		ids = append(ids, uint(id))
	}
	return ids, nil
}

func (e *ESClient) Suggest(ctx context.Context, keyword string, limit int) ([]string, error) {
	if !e.Available() {
		return nil, ErrESDisabled
	}
	if strings.TrimSpace(keyword) == "" {
		return []string{}, nil
	}
	if limit <= 0 || limit > 20 {
		limit = 10
	}

	body := map[string]interface{}{
		"suggest": map[string]interface{}{
			"video-suggest": map[string]interface{}{
				"prefix": keyword,
				"completion": map[string]interface{}{
					"field":           "suggest",
					"size":            limit,
					"skip_duplicates": true,
					"fuzzy":           map[string]interface{}{"fuzziness": "AUTO"},
				},
			},
		},
	}

	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(body); err != nil {
		return nil, err
	}

	res, err := e.client.Search(
		e.client.Search.WithContext(ctx),
		e.client.Search.WithIndex(e.index),
		e.client.Search.WithBody(&buf),
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.IsError() {
		return nil, fmt.Errorf("elasticsearch suggest failed: %s", res.String())
	}

	var result struct {
		Suggest map[string][]struct {
			Options []struct {
				Text string `json:"text"`
			} `json:"options"`
		} `json:"suggest"`
	}
	if err := json.NewDecoder(res.Body).Decode(&result); err != nil {
		return nil, err
	}

	seen := make(map[string]bool)
	suggestions := make([]string, 0, limit)
	for _, entries := range result.Suggest {
		for _, entry := range entries {
			for _, opt := range entry.Options {
				if opt.Text == "" || seen[opt.Text] {
					continue
				}
				seen[opt.Text] = true
				suggestions = append(suggestions, opt.Text)
				if len(suggestions) >= limit {
					return suggestions, nil
				}
			}
		}
	}
	return suggestions, nil
}

func buildSearchQuery(keyword string, limit, offset int, filter SearchFilter) map[string]interface{} {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}

	multiMatch := map[string]interface{}{
		"multi_match": map[string]interface{}{
			"query":     keyword,
			"fields":    []string{"title^4", "title_pinyin^4", "tags^3", "tags_pinyin^3", "description^1", "username^1"},
			"fuzziness": "AUTO",
		},
	}

	functions := []map[string]interface{}{
		{"field_value_factor": map[string]interface{}{"field": "like_count", "factor": 1.0, "modifier": "log1p", "missing": 0}},
		{"field_value_factor": map[string]interface{}{"field": "view_count", "factor": 0.1, "modifier": "log1p", "missing": 0}},
		{"exp": map[string]interface{}{"created_at": map[string]interface{}{"origin": "now", "scale": "30d", "decay": 0.5}}},
	}

	boolQuery := map[string]interface{}{
		"should":               []interface{}{multiMatch},
		"minimum_should_match": 1,
		// 历史文档可能没有 visibility 字段；缺失时按 public 处理。
		"must_not": []interface{}{
			map[string]interface{}{
				"terms": map[string]interface{}{"visibility": []string{"private", "unlisted"}},
			},
		},
	}

	// 结构化过滤：作为 filter 子句，不参与打分
	if filters := buildFilters(filter); len(filters) > 0 {
		boolQuery["filter"] = filters
	}

	return map[string]interface{}{
		"query": map[string]interface{}{
			"function_score": map[string]interface{}{
				"query": map[string]interface{}{
					"bool": boolQuery,
				},
				"functions":  functions,
				"score_mode": "sum",
				"boost_mode": "multiply",
			},
		},
		"from":    offset,
		"size":    limit,
		"_source": false,
	}
}

// buildFilters 把 SearchFilter 转成 ES filter 子句。
func buildFilters(filter SearchFilter) []interface{} {
	filters := make([]interface{}, 0, 4)
	if filter.AuthorID > 0 {
		filters = append(filters, map[string]interface{}{
			"term": map[string]interface{}{"account_id": filter.AuthorID},
		})
	}
	if len(filter.Tags) > 0 {
		filters = append(filters, map[string]interface{}{
			"terms": map[string]interface{}{"tags": filter.Tags},
		})
	}
	rangeQuery := make(map[string]interface{}, 2)
	if filter.PublishedAfter != nil {
		rangeQuery["gte"] = filter.PublishedAfter.Format(time.RFC3339)
	}
	if filter.PublishedBefore != nil {
		rangeQuery["lte"] = filter.PublishedBefore.Format(time.RFC3339)
	}
	if len(rangeQuery) > 0 {
		filters = append(filters, map[string]interface{}{
			"range": map[string]interface{}{"created_at": rangeQuery},
		})
	}
	return filters
}

// buildSuggestInputs 汇总标题、标签及其拼音作为联想输入；去掉首尾空白和重复项。
func buildSuggestInputs(doc VideoDoc) []string {
	seen := make(map[string]bool, 8)
	inputs := make([]string, 0, 8)
	add := func(input string) {
		input = strings.TrimSpace(input)
		if input == "" || seen[input] {
			return
		}
		seen[input] = true
		inputs = append(inputs, input)
	}

	add(doc.Title)
	for _, tag := range strings.Split(doc.Tags, ",") {
		add(tag)
	}
	add(doc.TitlePinyin)
	add(strings.ReplaceAll(doc.TitlePinyin, " ", ""))
	for _, tag := range strings.Split(doc.TagsPinyin, " ") {
		add(tag)
	}
	return inputs
}

// ToPinyin 将中文文本转换为无音调拼音，非中文字符原样保留，词间以空格分隔
func ToPinyin(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	args := pinyin.NewArgs()
	args.Style = pinyin.Normal

	parts := make([]string, 0, len([]rune(text)))
	for _, r := range text {
		if ps := pinyin.SinglePinyin(r, args); len(ps) > 0 && ps[0] != "" {
			parts = append(parts, ps[0])
		} else {
			parts = append(parts, string(r))
		}
	}
	return strings.Join(parts, " ")
}

const indexBody = `{
  "settings": {
    "number_of_shards": 1,
    "number_of_replicas": 0,
    "analysis": {
      "analyzer": {
        "autocomplete": {
          "type": "custom",
          "tokenizer": "autocomplete_tokenizer",
          "filter": ["lowercase"]
        }
      },
      "tokenizer": {
        "autocomplete_tokenizer": {
          "type": "edge_ngram",
          "min_gram": 1,
          "max_gram": 20,
          "token_chars": ["letter", "digit"]
        }
      }
    }
  },
  "mappings": {
    "properties": {
      "id": {"type": "integer"},
      "account_id": {"type": "integer"},
      "username": {"type": "text"},
      "title": {
        "type": "text",
        "fields": {
          "autocomplete": {"type": "text", "analyzer": "autocomplete"}
        }
      },
      "title_pinyin": {"type": "text"},
      "description": {"type": "text"},
      "tags": {"type": "text"},
      "tags_pinyin": {"type": "text"},
      "view_count": {"type": "long"},
      "like_count": {"type": "long"},
      "comment_count": {"type": "long"},
      "created_at": {"type": "date"},
      "suggest": {"type": "completion"}
    }
  }
}`
