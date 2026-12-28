// Package aireliable 为任意 ai.Provider 增加超时、重试、熔断与并发保护。
// 它只做可靠性包装，不改变模型能力，也不感知具体厂商。
package aireliable

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"time"

	"feedsystem_video_go/internal/ai"
	"feedsystem_video_go/internal/aimetrics"
)

// ErrCircuitOpen 表示熔断器已打开，本次调用被直接拒绝。
var ErrCircuitOpen = errors.New("ai: circuit breaker open")

// Config 是可靠性包装参数；零值有安全默认值。
type Config struct {
	// MaxRetries 是首次失败后的额外重试次数。
	MaxRetries int
	// Backoff 是首次重试等待时间，之后按指数退避并叠加抖动。
	Backoff time.Duration
	// MaxConcurrent 限制同时在途的模型调用数，<=0 表示不限制。
	MaxConcurrent int
	// FailureThreshold 是连续失败多少次后打开熔断器。
	FailureThreshold int
	// Cooldown 是熔断打开后多久允许一个探测请求。
	Cooldown time.Duration
	// RequestTimeout 是普通 Chat/Embed 的单次超时。
	RequestTimeout time.Duration
	// StreamTimeout 是流式回答的超时。
	StreamTimeout time.Duration
	// TaskTimeouts 允许按任务覆盖超时，例如 content.analyze 需要更长时间。
	TaskTimeouts map[string]time.Duration
	// Metrics 为空时不做埋点。
	Metrics aimetrics.Recorder
}

type opMetrics struct {
	requests string
	failures string
	latency  string
}

var (
	chatMetrics = opMetrics{
		requests: aimetrics.MetricAIChatRequests,
		failures: aimetrics.MetricAIChatFailures,
		latency:  aimetrics.MetricAIChatLatency,
	}
	streamMetrics = opMetrics{
		requests: aimetrics.MetricAIStreamRequests,
		failures: aimetrics.MetricAIStreamFailures,
		latency:  aimetrics.MetricAIStreamLatency,
	}
	embedMetrics = opMetrics{
		requests: aimetrics.MetricAIEmbedRequests,
		failures: aimetrics.MetricAIEmbedFailures,
		latency:  aimetrics.MetricAIEmbedLatency,
	}
)

// Provider 包装底层 Provider，对外仍然满足 ai.Provider。
type Provider struct {
	next    ai.Provider
	cfg     Config
	sem     chan struct{}
	breaker *breaker
	metrics aimetrics.Recorder
	now     func() time.Time
}

var _ ai.Provider = (*Provider)(nil)

// New 创建包装器；next 为空时返回 nil，由调用方按「AI 不可用」处理。
func New(next ai.Provider, cfg Config) *Provider {
	if next == nil {
		return nil
	}
	if cfg.MaxRetries < 0 {
		cfg.MaxRetries = 0
	}
	if cfg.Backoff < 0 {
		cfg.Backoff = 0
	}
	if cfg.FailureThreshold <= 0 {
		cfg.FailureThreshold = 5
	}
	if cfg.Cooldown <= 0 {
		cfg.Cooldown = 30 * time.Second
	}

	p := &Provider{
		next:    next,
		cfg:     cfg,
		breaker: newBreaker(cfg.FailureThreshold, cfg.Cooldown),
		metrics: cfg.Metrics,
		now:     time.Now,
	}
	if cfg.MaxConcurrent > 0 {
		p.sem = make(chan struct{}, cfg.MaxConcurrent)
	}
	return p
}

func (p *Provider) Name() string { return p.next.Name() }

func (p *Provider) Chat(ctx context.Context, req ai.ChatRequest) (ai.ChatResponse, error) {
	var response ai.ChatResponse
	start := p.now()
	err := p.execute(ctx, chatMetrics, p.timeoutFor(req.Task, false), func(callCtx context.Context) error {
		result, err := p.next.Chat(callCtx, req)
		if err != nil {
			return err
		}
		response = result
		return nil
	})
	if err == nil {
		p.incr(aimetrics.MetricAIPromptTokens, int64(response.PromptTokens))
		p.incr(aimetrics.MetricAICompletionTokens, int64(response.CompletionTokens))
	}
	model := response.Model
	if model == "" {
		model = req.Model
	}
	p.recordUsage(req.Task, model, response.PromptTokens, response.CompletionTokens, p.now().Sub(start), err != nil)
	return response, err
}

// ChatStream 只在尚未向调用方输出任何内容时重试。
// 一旦已经产生 delta，重试会造成重复文本，因此直接返回错误。
func (p *Provider) ChatStream(ctx context.Context, req ai.ChatRequest, onDelta func(string) error) (err error) {
	if p.next == nil {
		return ai.ErrDisabled
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !p.breaker.allow(p.now()) {
		p.incr(aimetrics.MetricAICircuitOpen, 1)
		return ErrCircuitOpen
	}
	if err := p.acquire(ctx); err != nil {
		return err
	}
	defer p.release()

	p.incr(streamMetrics.requests, 1)
	start := p.now()
	// 流式响应不返回 token 用量，只能按任务/模型统计耗时与失败率
	defer func() {
		p.recordUsage(req.Task, req.Model, 0, 0, p.now().Sub(start), err != nil)
	}()
	timeout := p.timeoutFor(req.Task, true)

	var lastErr error
	for attempt := 0; attempt <= p.cfg.MaxRetries; attempt++ {
		if err := ctx.Err(); err != nil {
			p.incr(streamMetrics.failures, 1)
			return err
		}

		emitted := false
		callCtx, cancel := p.withTimeout(ctx, timeout)
		err := p.next.ChatStream(callCtx, req, func(delta string) error {
			emitted = true
			return onDelta(delta)
		})
		cancel()

		if err == nil {
			p.breaker.success()
			p.observe(streamMetrics.latency, p.now().Sub(start))
			return nil
		}
		lastErr = err

		// 客户端断开或已经输出过内容：不重试，也不把责任算到模型熔断器上。
		if ctx.Err() != nil || emitted {
			p.incr(streamMetrics.failures, 1)
			p.observe(streamMetrics.latency, p.now().Sub(start))
			return err
		}
		if !retryable(err) || attempt == p.cfg.MaxRetries {
			break
		}
		p.incr(aimetrics.MetricAIRetries, 1)
		if !p.wait(ctx, attempt) {
			p.incr(streamMetrics.failures, 1)
			return ctx.Err()
		}
	}

	if retryable(lastErr) {
		p.breaker.failure(p.now())
	}
	p.incr(streamMetrics.failures, 1)
	p.observe(streamMetrics.latency, p.now().Sub(start))
	return lastErr
}

func (p *Provider) Embed(ctx context.Context, texts []string) (vectors [][]float32, err error) {
	start := p.now()
	defer func() {
		p.recordUsage("embed", "", 0, 0, p.now().Sub(start), err != nil)
	}()
	err = p.execute(ctx, embedMetrics, p.cfg.RequestTimeout, func(callCtx context.Context) error {
		result, embedErr := p.next.Embed(callCtx, texts)
		if embedErr != nil {
			return embedErr
		}
		vectors = result
		return nil
	})
	return vectors, err
}

// recordUsage 把调用用量上报给支持成本核算的 Registry；普通 Recorder 实现自动跳过。
func (p *Provider) recordUsage(task, model string, promptTokens, completionTokens int, latency time.Duration, failed bool) {
	recorder, ok := p.metrics.(aimetrics.UsageRecorder)
	if !ok {
		return
	}
	recorder.RecordUsage(aimetrics.Usage{
		Task:             task,
		Model:            model,
		PromptTokens:     promptTokens,
		CompletionTokens: completionTokens,
		Latency:          latency,
		Failed:           failed,
	})
}

// execute 统一处理熔断、并发、超时、重试与耗时埋点。
func (p *Provider) execute(ctx context.Context, op opMetrics, timeout time.Duration, fn func(context.Context) error) error {
	if p.next == nil {
		return ai.ErrDisabled
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !p.breaker.allow(p.now()) {
		p.incr(aimetrics.MetricAICircuitOpen, 1)
		return ErrCircuitOpen
	}
	if err := p.acquire(ctx); err != nil {
		return err
	}
	defer p.release()

	p.incr(op.requests, 1)
	start := p.now()

	var lastErr error
	for attempt := 0; attempt <= p.cfg.MaxRetries; attempt++ {
		if err := ctx.Err(); err != nil {
			p.incr(op.failures, 1)
			return err
		}

		callCtx, cancel := p.withTimeout(ctx, timeout)
		err := fn(callCtx)
		cancel()

		if err == nil {
			p.breaker.success()
			p.observe(op.latency, p.now().Sub(start))
			return nil
		}
		lastErr = err

		if ctx.Err() != nil {
			p.incr(op.failures, 1)
			p.observe(op.latency, p.now().Sub(start))
			return err
		}
		if !retryable(err) || attempt == p.cfg.MaxRetries {
			break
		}
		p.incr(aimetrics.MetricAIRetries, 1)
		if !p.wait(ctx, attempt) {
			p.incr(op.failures, 1)
			p.observe(op.latency, p.now().Sub(start))
			return ctx.Err()
		}
	}

	if retryable(lastErr) {
		p.breaker.failure(p.now())
	}
	p.incr(op.failures, 1)
	p.observe(op.latency, p.now().Sub(start))
	return lastErr
}

func (p *Provider) timeoutFor(task string, stream bool) time.Duration {
	if timeout := p.cfg.TaskTimeouts[task]; timeout > 0 {
		return timeout
	}
	if stream {
		return p.cfg.StreamTimeout
	}
	return p.cfg.RequestTimeout
}

func (p *Provider) withTimeout(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, timeout)
}

func (p *Provider) acquire(ctx context.Context) error {
	if p.sem == nil {
		return nil
	}
	select {
	case p.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *Provider) release() {
	if p.sem == nil {
		return
	}
	<-p.sem
}

// wait 执行指数退避并叠加少量抖动；返回 false 表示 ctx 已取消。
func (p *Provider) wait(ctx context.Context, attempt int) bool {
	delay := p.cfg.Backoff
	if delay <= 0 {
		return ctx.Err() == nil
	}
	for i := 0; i < attempt; i++ {
		if delay >= 5*time.Second/2 {
			delay = 5 * time.Second
			break
		}
		delay *= 2
	}
	if delay > 5*time.Second {
		delay = 5 * time.Second
	}
	if half := int64(delay / 2); half > 0 {
		delay += time.Duration(rand.Int64N(half))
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

func (p *Provider) incr(name string, delta int64) {
	if p.metrics == nil || delta == 0 {
		return
	}
	p.metrics.Incr(name, delta)
}

func (p *Provider) observe(name string, duration time.Duration) {
	if p.metrics == nil {
		return
	}
	p.metrics.Observe(name, duration)
}

// retryable 只把瞬时错误视为可重试；参数错误、鉴权失败等直接返回。
func retryable(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ai.ErrDisabled) || errors.Is(err, ErrCircuitOpen) {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return false
	}

	var status *ai.StatusError
	if errors.As(err, &status) {
		switch status.StatusCode {
		case 408, 409, 425, 429:
			return true
		}
		return status.StatusCode >= 500
	}
	return true
}

type breaker struct {
	mu        sync.Mutex
	failures  int
	threshold int
	cooldown  time.Duration
	openUntil time.Time
	probing   bool
}

func newBreaker(threshold int, cooldown time.Duration) *breaker {
	return &breaker{threshold: threshold, cooldown: cooldown}
}

// allow 在关闭状态直接放行；冷却结束后只放行一个探测请求。
func (b *breaker) allow(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.openUntil.IsZero() {
		return true
	}
	if now.Before(b.openUntil) {
		return false
	}
	if b.probing {
		return false
	}
	b.probing = true
	return true
}

func (b *breaker) success() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failures = 0
	b.openUntil = time.Time{}
	b.probing = false
}

func (b *breaker) failure(now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.probing {
		b.probing = false
		b.openUntil = now.Add(b.cooldown)
		return
	}
	b.failures++
	if b.failures >= b.threshold {
		b.failures = 0
		b.openUntil = now.Add(b.cooldown)
	}
}
