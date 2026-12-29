package logger

import (
	"bytes"
	"encoding/json"
	"log"
	"log/slog"
	"strings"
	"testing"
)

func capture(t *testing.T, level slog.Level, fn func()) string {
	t.Helper()
	previous := slog.Default()
	var buf bytes.Buffer
	opts := &slog.HandlerOptions{Level: level, ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
		if a.Key == slog.LevelKey && len(groups) == 0 {
			if l, ok := a.Value.Any().(slog.Level); ok {
				a.Value = slog.StringValue(strings.ToLower(l.String()))
			}
		}
		return a
	}}
	root := slog.New(slog.NewJSONHandler(&buf, opts))
	slog.SetDefault(root)
	fn()
	t.Cleanup(func() { slog.SetDefault(previous) })
	return buf.String()
}

// 默认 JSON 格式：每条记录可解析，带小写级别、时间和模块名。
func TestJSONOutput(t *testing.T) {
	out := capture(t, slog.LevelDebug, func() {
		Warn("FeedService", "failed to find accounts: %v", "db down")
		Error("X", "boom")
		Info("X", "started")
		Debug("X", "detail")
	})
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		var rec map[string]interface{}
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("not JSON: %q (%v)", line, err)
		}
		if _, ok := rec["time"]; !ok {
			t.Fatalf("time missing: %v", rec)
		}
	}
	if !strings.Contains(out, `"level":"warn"`) || !strings.Contains(out, `"msg":"failed to find accounts: db down"`) {
		t.Fatalf("unexpected output: %s", out)
	}
	if !strings.Contains(out, `"module":"FeedService"`) {
		t.Fatalf("module missing: %s", out)
	}
}

// 标准库 log 包的输出也经过同一个 handler，第三方库的日志同样是 JSON。
func TestStdLogIsBridged(t *testing.T) {
	out := capture(t, slog.LevelInfo, func() {
		log.Printf("from stdlib: %d", 1)
	})
	if !strings.Contains(out, `"msg":"from stdlib: 1"`) {
		t.Fatalf("stdlib log not bridged: %s", out)
	}
}

// 低于设定级别的日志不输出。
func TestLevel(t *testing.T) {
	out := capture(t, slog.LevelWarn, func() {
		Info("X", "should be dropped")
		Debug("X", "should be dropped")
		Warn("X", "kept")
	})
	if strings.Contains(out, "dropped") || !strings.Contains(out, "kept") {
		t.Fatalf("level filtering failed: %s", out)
	}
}

func TestParseLevel(t *testing.T) {
	cases := map[string]slog.Level{"": slog.LevelInfo, "info": slog.LevelInfo, "Debug": slog.LevelDebug, "warn": slog.LevelWarn, "warning": slog.LevelWarn, "error": slog.LevelError}
	for in, want := range cases {
		if got := parseLevel(in); got != want {
			t.Errorf("parseLevel(%q) = %v, want %v", in, got, want)
		}
	}
}
