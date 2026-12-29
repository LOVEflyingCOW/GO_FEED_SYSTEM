package worker

import (
	"context"
	"fmt"
	"time"

	"feedsystem_video_go/internal/aimetrics"
	mqai "feedsystem_video_go/internal/mq/ai"
	"feedsystem_video_go/internal/pkg/logger"
)

// MaxAnalyzeAttempts 控制单条消息的最大尝试次数（含首次）。
// 达到上限后不再重投，状态已由 Analyzer 落成 failed，并投递到死信队列。
const MaxAnalyzeAttempts = 3

const defaultAnalyzeTimeout = 120 * time.Second

// AnalyzeRunner 是 Worker 需要的最小分析能力，便于单测替换。
type AnalyzeRunner interface {
	Analyze(ctx context.Context, videoID uint) error
}

// AnalyzeQueue 是 Worker 需要的最小队列能力。
type AnalyzeQueue interface {
	Consume(ctx context.Context, handler func(mqai.AnalyzeMessage) error) error
	PublishAnalyze(videoID uint, attempt int) error
	PublishDeadLetter(message mqai.AnalyzeMessage, reason string) error
}

type AIAnalyzeWorker struct {
	analyzer   AnalyzeRunner
	mq         AnalyzeQueue
	timeout    time.Duration
	metrics    aimetrics.Recorder
	retryDelay func(attempt int) time.Duration
}

func NewAIAnalyzeWorker(analyzer AnalyzeRunner, mq AnalyzeQueue, timeout time.Duration) *AIAnalyzeWorker {
	if timeout <= 0 {
		timeout = defaultAnalyzeTimeout
	}
	return &AIAnalyzeWorker{
		analyzer: analyzer,
		mq:       mq,
		timeout:  timeout,
		retryDelay: func(attempt int) time.Duration {
			// 2s、4s，避免失败消息在队列里热循环。
			return time.Duration(2<<attempt) * time.Second
		},
	}
}

func (w *AIAnalyzeWorker) SetMetrics(metrics aimetrics.Recorder) {
	w.metrics = metrics
}

func (w *AIAnalyzeWorker) Run(ctx context.Context) {
	logger.Println("[AIAnalyzeWorker] starting...")

	if err := w.mq.Consume(ctx, func(message mqai.AnalyzeMessage) error {
		return w.handle(ctx, message)
	}); err != nil {
		logger.Printf("[AIAnalyzeWorker] error starting consumer: %v", err)
		return
	}

	<-ctx.Done()
	logger.Println("[AIAnalyzeWorker] stopped")
}

// handle 统一处理成功、失败、重试与 panic；正常情况下返回 nil 让消息被 ack。
func (w *AIAnalyzeWorker) handle(ctx context.Context, message mqai.AnalyzeMessage) (err error) {
	w.incr(aimetrics.MetricAIAnalyzeTotal, 1)
	start := time.Now()
	defer func() {
		w.observe(aimetrics.MetricAIAnalyzeLatency, time.Since(start))
		if recovered := recover(); recovered != nil {
			w.incr(aimetrics.MetricAIAnalyzePanic, 1)
			err = fmt.Errorf("panic: %v", recovered)
			logger.Printf("[AIAnalyzeWorker] video=%d panic recovered: %v", message.VideoID, err)
			w.fail(ctx, message, err)
			err = nil
		}
	}()

	msgCtx, cancel := context.WithTimeout(ctx, w.timeout)
	defer cancel()

	if err := w.analyzer.Analyze(msgCtx, message.VideoID); err != nil {
		// 服务关闭导致的取消交还给 MQ requeue，不消耗重试次数。
		if ctx.Err() != nil {
			return err
		}
		logger.Printf("[AIAnalyzeWorker] video=%d attempt=%d failed: %v", message.VideoID, message.Attempt, err)
		w.fail(ctx, message, err)
		return nil
	}

	w.incr(aimetrics.MetricAIAnalyzeSuccess, 1)
	return nil
}

// fail 安排下一次重试；超过上限后写入死信队列。
func (w *AIAnalyzeWorker) fail(ctx context.Context, message mqai.AnalyzeMessage, cause error) {
	w.incr(aimetrics.MetricAIAnalyzeFailed, 1)

	reason := cause.Error()
	if message.Attempt+1 >= MaxAnalyzeAttempts {
		w.deadLetter(ctx, message, reason)
		return
	}

	if !wait(ctx, w.retryDelay(message.Attempt)) {
		return
	}
	next := message.Attempt + 1
	if err := w.mq.PublishAnalyze(message.VideoID, next); err != nil {
		logger.Printf("[AIAnalyzeWorker] failed to schedule retry for video %d: %v", message.VideoID, err)
		w.deadLetter(ctx, message, fmt.Sprintf("retry publish failed: %v", err))
	}
}

func (w *AIAnalyzeWorker) deadLetter(ctx context.Context, message mqai.AnalyzeMessage, reason string) {
	w.incr(aimetrics.MetricAIAnalyzeDLQ, 1)
	if err := w.mq.PublishDeadLetter(message, reason); err != nil {
		logger.Printf("[AIAnalyzeWorker] failed to publish dead letter for video %d: %v", message.VideoID, err)
	}
}

func (w *AIAnalyzeWorker) incr(name string, delta int64) {
	if w.metrics == nil {
		return
	}
	w.metrics.Incr(name, delta)
}

func (w *AIAnalyzeWorker) observe(name string, duration time.Duration) {
	if w.metrics == nil {
		return
	}
	w.metrics.Observe(name, duration)
}

func wait(ctx context.Context, delay time.Duration) bool {
	if delay <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
