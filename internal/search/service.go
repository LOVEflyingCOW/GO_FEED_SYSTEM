package search

import (
	"context"
)

type HotSearchItem struct {
	Keyword string `json:"keyword"`
	Count   int64  `json:"count"`
}

type SearchService struct {
	searchRepository *SearchRepository
	searcher         VideoSearcher
}

func NewSearchService(searchRepository *SearchRepository, searcher VideoSearcher) *SearchService {
	return &SearchService{searchRepository: searchRepository, searcher: searcher}
}

func (ss *SearchService) RecordSearch(ctx context.Context, accountID uint, keyword string) error {
	return ss.searchRepository.RecordSearch(ctx, accountID, keyword)
}

func (ss *SearchService) GetSearchHistory(ctx context.Context, accountID uint) ([]string, error) {
	return ss.searchRepository.GetSearchHistory(ctx, accountID, 10)
}

func (ss *SearchService) ClearSearchHistory(ctx context.Context, accountID uint) error {
	return ss.searchRepository.ClearSearchHistory(ctx, accountID)
}

func (ss *SearchService) GetHotSearches(ctx context.Context) ([]HotSearchItem, error) {
	return ss.searchRepository.GetHotSearches(ctx, 10)
}

// Suggest 提供搜索联想词；ES 不可用或未配置时回退为热门搜索词
func (ss *SearchService) Suggest(ctx context.Context, keyword string) ([]string, error) {
	if ss.searcher != nil && ss.searcher.Available() {
		suggestions, err := ss.searcher.Suggest(ctx, keyword, 10)
		if err == nil && len(suggestions) > 0 {
			return suggestions, nil
		}
	}

	hot, err := ss.searchRepository.GetHotSearches(ctx, 10)
	if err != nil {
		return nil, err
	}

	results := make([]string, 0, len(hot))
	for _, hs := range hot {
		results = append(results, hs.Keyword)
	}
	return results, nil
}
