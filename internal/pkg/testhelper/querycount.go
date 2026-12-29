package testhelper

import (
	"context"
	"sync/atomic"
	"time"

	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// QueryCounter 统计经过某个 *gorm.DB 的 SQL 条数，用来发现 N+1 查询：
// 列表接口无论返回 1 条还是 50 条，查询次数都应该是一样的。
//
//	counted := testhelper.NewQueryCounter()
//	db := counted.Session(db.DB) // 之后用 db 构造仓库
//	... 调用被测方法 ...
//	counted.Count()
type QueryCounter struct {
	queries atomic.Int32
}

func NewQueryCounter() *QueryCounter {
	return &QueryCounter{}
}

// Session 返回一个共用连接、但把每条 SQL 都记到计数器上的 *gorm.DB。
func (c *QueryCounter) Session(db *gorm.DB) *gorm.DB {
	return db.Session(&gorm.Session{Logger: c})
}

// Count 返回统计到的 SQL 条数。
func (c *QueryCounter) Count() int {
	return int(c.queries.Load())
}

// Reset 清零，便于在同一条链路里分段统计。
func (c *QueryCounter) Reset() {
	c.queries.Store(0)
}

// LogMode / Info / Warn / Error / Trace 实现 gorm logger.Interface；只关心 Trace，其它都是空操作。
func (c *QueryCounter) LogMode(gormlogger.LogLevel) gormlogger.Interface { return c }
func (c *QueryCounter) Info(context.Context, string, ...interface{})     {}
func (c *QueryCounter) Warn(context.Context, string, ...interface{})     {}
func (c *QueryCounter) Error(context.Context, string, ...interface{})    {}
func (c *QueryCounter) Trace(ctx context.Context, begin time.Time, fc func() (string, int64), err error) {
	c.queries.Add(1)
}
