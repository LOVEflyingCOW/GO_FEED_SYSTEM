package videoai

import (
	"context"
)

// QualityFactor 把 0–100 的质量分映射到 0.5–1.0 的降权系数。
// 设计取舍：只降权、不放大，避免“高分即爆款”的误导，也避免低样本高估。
func QualityFactor(score int) float64 {
	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}
	return 0.5 + float64(score)/200.0
}

// QualityFactors 批量查询质量因子，供 Feed 排序使用。
// 只返回 status=done 的记录：分析中、失败、跳过的视频一律不参与排序调整。
// 单条 SQL 完成，禁止在调用方按 ID 逐条查询。
func (r *Repository) QualityFactors(ctx context.Context, videoIDs []uint) (map[uint]float64, error) {
	factors := make(map[uint]float64, len(videoIDs))
	if len(videoIDs) == 0 {
		return factors, nil
	}

	type row struct {
		VideoID      uint
		QualityScore int
	}
	var rows []row
	err := r.db.WithContext(ctx).
		Model(&VideoAIMeta{}).
		Select("video_id, quality_score").
		Where("video_id IN ? AND status = ?", videoIDs, StatusDone).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}

	for _, item := range rows {
		factors[item.VideoID] = QualityFactor(item.QualityScore)
	}
	return factors, nil
}
