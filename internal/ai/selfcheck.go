package ai

import (
	"context"
	"fmt"
	"time"
)

// Probeable 是可选接口——实现了它的 Provider 可以在启动时做连通性探测。
// 返回非 nil 错误会让 factory 把 Provider 降级为 nil（不进入服务）。
type Probeable interface {
	Probe(ctx context.Context) error
}

// SelfCheck 在启动阶段对 Provider 做一次连通性探测。
// 返回的 probe 错误中携带 provider 名字，便于日志区分。
func SelfCheck(p Provider, timeout time.Duration) error {
	if p == nil {
		return nil
	}
	probe, ok := p.(Probeable)
	if !ok {
		return nil // 不支持探测的 Provider（如 mock）直接放行
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if err := probe.Probe(ctx); err != nil {
		return fmt.Errorf("%s: probe failed: %w", p.Name(), err)
	}
	return nil
}
