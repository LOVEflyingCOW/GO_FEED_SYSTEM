package db

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"time"

	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// slowQueryThreshold 超过这个时长的 SQL 以 warn 级别记录，便于发现慢查询。
const slowQueryThreshold = 200 * time.Millisecond

// slogLogger 实现 gorm logger.Interface，把慢查询和出错的 SQL 写成结构化日志。
// 正常的查询不记日志（生产环境会刷屏），需要时用 LOG_LEVEL=debug 看。
type slogLogger struct {
	level slog.Level
}

func newGormLogger() slogLogger {
	return slogLogger{level: slog.LevelWarn}
}

func (l slogLogger) LogMode(gormlogger.LogLevel) gormlogger.Interface { return l }

func (l slogLogger) Info(ctx context.Context, msg string, args ...interface{}) {
	slog.Log(ctx, slog.LevelInfo, fmt.Sprintf(msg, args...), "module", "gorm")
}

func (l slogLogger) Warn(ctx context.Context, msg string, args ...interface{}) {
	slog.WarnContext(ctx, fmt.Sprintf(msg, args...), "module", "gorm")
}

func (l slogLogger) Error(ctx context.Context, msg string, args ...interface{}) {
	slog.ErrorContext(ctx, fmt.Sprintf(msg, args...), "module", "gorm")
}

func (l slogLogger) Trace(ctx context.Context, begin time.Time, fc func() (string, int64), err error) {
	if !slog.Default().Enabled(ctx, l.level) {
		return
	}
	elapsed := time.Since(begin)
	switch {
	case err != nil && !errors.Is(err, gorm.ErrRecordNotFound):
		sql, rows := fc()
		slog.ErrorContext(ctx, "query failed", "module", "gorm", "sql", redactLiterals(sql), "rows", rows, "elapsed_ms", elapsed.Milliseconds(), "err", err.Error())
	case elapsed > slowQueryThreshold:
		sql, rows := fc()
		slog.WarnContext(ctx, "slow query", "module", "gorm", "sql", redactLiterals(sql), "rows", rows, "elapsed_ms", elapsed.Milliseconds())
	}
}

// literalPattern 匹配 SQL 里的字符串字面量（单引号或双引号包裹）。
var literalPattern = regexp.MustCompile(`'(?:[^'\\]|\\.|'')*'|"[^"]*"`)

// redactLiterals 把 SQL 里的字面量替换成 ?：日志里保留查询形状，但不出现密码哈希、token 等参数值。
func redactLiterals(sql string) string {
	return literalPattern.ReplaceAllString(sql, "?")
}
