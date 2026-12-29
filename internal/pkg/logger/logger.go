// Package logger 是全服务统一的日志入口：JSON 格式的 slog，每条记录带级别、时间、模块名和位置。
//
// 业务代码用带模块名的 Warn / Error / Info / Debug；从标准 log 包迁过来的调用用 Printf / Println / Fatal，
// 它们经过同一个 slog，输出同样是结构化的。Init 之后，标准库 log.Printf 的输出也会被转到这里，
// 所以第三方库（GORM、go-redis 等）打印的内容同样是 JSON。
package logger

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
)

// Format 是日志输出格式：json（默认，给采集器）或 text（本地开发可读）。
const (
	FormatJSON = "json"
	FormatText = "text"
)

// Init 初始化全局日志。format 为空时按 LOG_FORMAT 环境变量取，仍为空则为 json；
// level 为空时按 LOG_LEVEL 取（debug/info/warn/error），仍为空则为 info。
func Init(format, level string) *slog.Logger {
	if format == "" {
		format = strings.ToLower(os.Getenv("LOG_FORMAT"))
	}
	if format == "" {
		format = FormatJSON
	}

	root := slog.New(newHandler(format, parseLevel(level)))
	// SetDefault 顺带把标准库 log 包的输出接到这个 handler 上
	slog.SetDefault(root)
	return root
}

// newHandler 按格式和级别构造输出到 stdout 的 handler；级别统一写成小写。
func newHandler(format string, level slog.Level) slog.Handler {
	opts := &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if a.Key == slog.LevelKey && len(groups) == 0 {
				if l, ok := a.Value.Any().(slog.Level); ok {
					a.Value = slog.StringValue(strings.ToLower(l.String()))
				}
			}
			return a
		},
	}
	if format == FormatText {
		return slog.NewTextHandler(os.Stdout, opts)
	}
	return slog.NewJSONHandler(os.Stdout, opts)
}

func parseLevel(level string) slog.Level {
	if level == "" {
		level = os.Getenv("LOG_LEVEL")
	}
	switch strings.ToLower(level) {
	case "", "info":
		return slog.LevelInfo
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func emit(level slog.Level, module, message string, args ...interface{}) {
	if !slog.Default().Enabled(context.Background(), level) {
		return
	}
	if len(args) > 0 {
		message = fmt.Sprintf(message, args...)
	}
	if module == "" {
		slog.Log(context.Background(), level, message)
		return
	}
	slog.Log(context.Background(), level, message, "module", module)
}

// Warn 记录警告级别日志；message 按 fmt 格式化。
func Warn(module, message string, args ...interface{}) {
	emit(slog.LevelWarn, module, message, args...)
}

// Error 记录错误级别日志。
func Error(module, message string, args ...interface{}) {
	emit(slog.LevelError, module, message, args...)
}

// Info 记录信息级别日志。
func Info(module, message string, args ...interface{}) {
	emit(slog.LevelInfo, module, message, args...)
}

// Debug 记录调试级别日志。
func Debug(module, message string, args ...interface{}) {
	emit(slog.LevelDebug, module, message, args...)
}

// Printf / Println / Fatal 与标准库 log 包同名同义，只是输出走 slog；没有模块名的调用用它们。
func Printf(format string, args ...interface{}) { emit(slog.LevelInfo, "", format, args...) }
func Println(args ...interface{})               { emit(slog.LevelInfo, "", fmt.Sprint(args...)) }
func Fatal(args ...interface{}) {
	emit(slog.LevelError, "", fmt.Sprint(args...))
	os.Exit(1)
}
func Fatalf(format string, args ...interface{}) {
	emit(slog.LevelError, "", format, args...)
	os.Exit(1)
}
