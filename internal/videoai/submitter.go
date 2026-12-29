package videoai

import (
	"context"
	"errors"
	"sync"

	"feedsystem_video_go/internal/pkg/logger"
)

// Publisher 由 MQ 实现；Submitter 不感知 RabbitMQ 的存在。
type Publisher interface {
	PublishAnalyze(videoID uint, attempt int) error
}

// Submitter 是视频服务看到的唯一入口：只负责把任务交出去。
// MQ 不可用时按约定降级为 skipped，而不是让上传失败或同步调用模型。
type Submitter struct {
	mu        sync.RWMutex
	publisher Publisher
	repo      Repo
}

func NewSubmitter(publisher Publisher, repo Repo) *Submitter {
	return &Submitter{publisher: publisher, repo: repo}
}

func (s *Submitter) SetPublisher(publisher Publisher) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.publisher = publisher
}

func (s *Submitter) Submit(ctx context.Context, videoID uint) error {
	if videoID == 0 {
		return errors.New("videoai: invalid video id")
	}

	s.mu.RLock()
	publisher := s.publisher
	s.mu.RUnlock()

	if publisher != nil {
		if err := publisher.PublishAnalyze(videoID, 0); err == nil {
			return nil
		} else {
			logger.Printf("[VideoAI] failed to publish analyze task for video %d: %v", videoID, err)
		}
	}

	if s.repo == nil {
		return nil
	}
	// 已确认的降级策略：MQ 不可用时标记 skipped，视频照常可用。
	return s.repo.UpdateStatus(ctx, videoID, StatusSkipped, "message queue unavailable")
}
