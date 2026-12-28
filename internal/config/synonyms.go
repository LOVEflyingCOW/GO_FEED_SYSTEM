package config

import "strings"

// ParseSynonyms 解析 "原词:同义词1,同义词2" 形式的同义词配置。
// 空项、缺少分隔符或原词为空的条目会被忽略，同义词自动去重。
func ParseSynonyms(entries []string) map[string][]string {
	synonyms := make(map[string][]string, len(entries))
	for _, entry := range entries {
		original, alternatives, ok := strings.Cut(entry, ":")
		if !ok {
			continue
		}
		original = strings.TrimSpace(original)
		if original == "" {
			continue
		}

		seen := make(map[string]bool)
		for _, alt := range strings.Split(alternatives, ",") {
			alt = strings.TrimSpace(alt)
			if alt == "" || alt == original || seen[alt] {
				continue
			}
			seen[alt] = true
			synonyms[original] = append(synonyms[original], alt)
		}
	}
	return synonyms
}
