package main

import (
	"context"
	"fmt"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/comment"
	"feedsystem_video_go/internal/config"
	"feedsystem_video_go/internal/db"
	"feedsystem_video_go/internal/feed"
	"feedsystem_video_go/internal/like"
	redisclient "feedsystem_video_go/internal/middleware/redis"
	mqlike "feedsystem_video_go/internal/mq/like"
	"feedsystem_video_go/internal/mq/rabbitmq"
	"feedsystem_video_go/internal/pkg/logger"
	"feedsystem_video_go/internal/social"
	"feedsystem_video_go/internal/video"

	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

const (
	seedAccounts = 500
	seedVideos   = 1000
	likeBase     = 1_000_000
	benchVideoID = 1

	// 并发压测参数
	writeConc = 30 // 写密集接口并发度
	readConc  = 50 // 读密集接口并发度
	l1Conc    = 200
)

type countingCache struct {
	inner     *redisclient.Client
	getHits   atomic.Int64
	getMisses atomic.Int64
	setCalls  atomic.Int64
}

func (c *countingCache) Key(format string, args ...interface{}) string {
	return c.inner.Key(format, args...)
}

func (c *countingCache) Get(ctx context.Context, key string) (string, error) {
	v, err := c.inner.Get(ctx, key)
	if err != nil || v == "" {
		c.getMisses.Add(1)
		return v, err
	}
	c.getHits.Add(1)
	return v, nil
}

func (c *countingCache) Set(ctx context.Context, key string, value interface{}, ttl time.Duration) error {
	c.setCalls.Add(1)
	return c.inner.Set(ctx, key, value, ttl)
}

func (c *countingCache) ZAdd(ctx context.Context, key string, members ...interface{}) error {
	return c.inner.ZAdd(ctx, key, members...)
}

func (c *countingCache) ZRevRange(ctx context.Context, key string, start, stop int64) ([]string, error) {
	return c.inner.ZRevRange(ctx, key, start, stop)
}

func (c *countingCache) ZRem(ctx context.Context, key string, members ...interface{}) error {
	return c.inner.ZRem(ctx, key, members...)
}

type cacheCounters struct {
	hits   int64
	misses int64
	sets   int64
}

func (c *countingCache) snapshot() cacheCounters {
	return cacheCounters{hits: c.getHits.Load(), misses: c.getMisses.Load(), sets: c.setCalls.Load()}
}

type stats struct {
	n   int
	qps float64
	avg time.Duration
	p50 time.Duration
	p95 time.Duration
	p99 time.Duration
}

func summarize(durations []time.Duration, elapsed time.Duration) stats {
	n := len(durations)
	if n == 0 {
		return stats{}
	}
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	var sum int64
	for _, d := range durations {
		sum += int64(d)
	}
	idx := func(p float64) time.Duration {
		i := int(float64(n) * p)
		if i >= n {
			i = n - 1
		}
		return durations[i]
	}
	return stats{
		n:   n,
		qps: float64(n) / elapsed.Seconds(),
		avg: time.Duration(sum / int64(n)),
		p50: idx(0.50),
		p95: idx(0.95),
		p99: idx(0.99),
	}
}

func measure(name string, n int, fn func(i int)) stats {
	durations := make([]time.Duration, 0, n)
	start := time.Now()
	for i := 0; i < n; i++ {
		t0 := time.Now()
		fn(i)
		durations = append(durations, time.Since(t0))
	}
	elapsed := time.Since(start)
	s := summarize(durations, elapsed)
	fmt.Printf("  %-34s 请求=%d QPS=%8.0f 平均=%-11s P50=%-11s P95=%-11s P99=%s\n",
		name, s.n, s.qps, s.avg, s.p50, s.p95, s.p99)
	return s
}

// measureConcurrent 以固定并发度并发执行，durations[i] 由各 goroutine 写独立下标，无竞争。
func measureConcurrent(name string, n int, concurrency int, fn func(i int)) stats {
	if concurrency <= 0 {
		concurrency = n
	}
	if concurrency > n {
		concurrency = n
	}
	durations := make([]time.Duration, n)
	start := time.Now()
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int) {
			defer wg.Done()
			defer func() { <-sem }()
			t0 := time.Now()
			fn(idx)
			durations[idx] = time.Since(t0)
		}(i)
	}
	wg.Wait()
	elapsed := time.Since(start)
	s := summarize(durations, elapsed)
	fmt.Printf("  %-34s 请求=%d 并发=%d QPS=%8.0f 平均=%-11s P50=%-11s P95=%-11s P99=%s\n",
		name, s.n, concurrency, s.qps, s.avg, s.p50, s.p95, s.p99)
	return s
}

func main() {
	fmt.Println("====================================================================")
	fmt.Println("  Feed System LIVE Benchmark (MySQL + Redis + RabbitMQ)")
	fmt.Println("  模式：单协程串行基线 + 多 goroutine 并发吞吐（GORM 静默 + 连接池调优）")
	fmt.Println("====================================================================")

	configPath := os.Getenv("CONFIG_PATH")
	if configPath == "" {
		configPath = "configs/config.yaml"
	}
	cfg, usedDefault, err := config.LoadLocalDev(configPath)
	if err != nil {
		logger.Fatalf("failed to load config: %v", err)
	}
	if usedDefault {
		fmt.Printf("  使用默认配置（%s 未找到）\n", configPath)
	} else {
		fmt.Printf("  配置来源: %s\n", configPath)
	}
	fmt.Printf("  MySQL   %s:%d/%s     Redis %s:%d     RabbitMQ %s:%d\n",
		cfg.Database.Host, cfg.Database.Port, cfg.Database.DBName,
		cfg.Redis.Host, cfg.Redis.Port, cfg.RabbitMQ.Host, cfg.RabbitMQ.Port)
	fmt.Println()

	ctx := context.Background()

	// 1. 连接 MySQL，关闭 GORM SQL 日志并调大连接池
	sqlDB, err := db.NewDB(cfg.Database)
	if err != nil {
		logger.Fatalf("connect mysql failed: %v", err)
	}
	defer func() { _ = db.CloseDB(sqlDB) }()
	sqlDB.Logger = gormlogger.Default.LogMode(gormlogger.Silent)
	if underlying, derr := sqlDB.DB(); derr == nil {
		underlying.SetMaxOpenConns(50)
		underlying.SetMaxIdleConns(25)
		underlying.SetConnMaxLifetime(time.Hour)
		underlying.SetConnMaxIdleTime(30 * time.Minute)
	}
	if err := db.AutoMigrate(sqlDB); err != nil {
		logger.Fatalf("migrate failed: %v", err)
	}
	fmt.Println("  [OK] MySQL 已连接并完成迁移（MaxOpen=50 MaxIdle=25 日志=Silent）")

	// 2. 连接 Redis
	redisClient := redisclient.NewClient(cfg.Redis)
	if err := redisClient.Ping(ctx); err != nil {
		logger.Fatalf("connect redis failed: %v", err)
	}
	defer func() { _ = redisClient.Close() }()
	fmt.Println("  [OK] Redis 已连接")

	// 3. 连接 RabbitMQ（可选，失败则跳过异步/MQ压测）
	var rabbitMQClient *rabbitmq.Client
	rabbitMQClient, err = rabbitmq.NewClient(cfg.RabbitMQ)
	if err != nil {
		fmt.Printf("  [WARN] RabbitMQ 连接失败，跳过异步/MQ压测: %v\n", err)
		rabbitMQClient = nil
	} else {
		defer func() { _ = rabbitMQClient.Close() }()
		fmt.Println("  [OK] RabbitMQ 已连接")
	}

	// 4. 组装真实仓储与服务
	accountRepo := account.NewAccountRepository(sqlDB)
	videoRepo := video.NewVideoRepository(sqlDB)
	likeRepo := like.NewLikeRepository(sqlDB)
	commentRepo := comment.NewCommentRepository(sqlDB)
	socialRepo := social.NewSocialRepository(sqlDB)

	likeServiceSync := like.NewLikeService(likeRepo, videoRepo, redisClient)
	commentService := comment.NewCommentService(commentRepo, accountRepo, videoRepo)

	// 5. 准备测试数据
	fmt.Println()
	fmt.Println("  正在准备测试数据...")
	seedAccountRows(sqlDB)
	seedVideoRows(sqlDB)
	fmt.Printf("  [OK] 测试数据就绪（账户=%d 视频=%d）\n", seedAccounts, seedVideos)

	// 预热评论列表数据（视频1 预置 100 条评论）
	seedCommentRows(commentRepo, ctx)

	var mq *mqlike.LikeMQ
	var likeServiceAsync *like.LikeService
	if rabbitMQClient != nil {
		if mq, err = mqlike.NewLikeMQ(rabbitMQClient); err == nil {
			likeServiceAsync = like.NewLikeService(likeRepo, videoRepo, redisClient)
			likeServiceAsync.SetPublisher(mq)
		}
	}

	// 6. 点赞接口压测
	fmt.Println()
	fmt.Println("【1】点赞接口（真实 MySQL + Redis 分布式锁 + 唯一索引幂等）")
	fmt.Println("----------------------------------------------------------------")

	// --- 串行基线 ---
	fmt.Println("  --- 单协程串行基线 ---")
	measure("LikeVideo(首次点赞落库)", 300, func(i int) {
		_, _ = likeServiceSync.LikeVideo(ctx, uint(likeBase+i+1), benchVideoID)
	})

	repeatAccount := uint(likeBase + 999999)
	_, _ = likeServiceSync.LikeVideo(ctx, repeatAccount, benchVideoID)
	measure("LikeVideo(重复点赞·幂等命中)", 300, func(i int) {
		_, _ = likeServiceSync.LikeVideo(ctx, repeatAccount, benchVideoID)
	})

	if likeServiceAsync != nil {
		measure("LikeAsync(消息队列快速路径)", 300, func(i int) {
			_, _ = likeServiceAsync.LikeAsync(ctx, uint(likeBase+50000+i+1), benchVideoID)
		})
	}

	// --- 并发吞吐 ---
	fmt.Println("  --- 多 goroutine 并发吞吐 ---")

	const firstConcBase = likeBase + 100000
	const firstConcN = 3000
	measureConcurrent("LikeVideo(首次点赞·并发)", firstConcN, writeConc, func(i int) {
		_, _ = likeServiceSync.LikeVideo(ctx, uint(firstConcBase+i+1), benchVideoID)
	})

	measureConcurrent("LikeVideo(重复点赞·并发幂等)", firstConcN, readConc, func(i int) {
		_, _ = likeServiceSync.LikeVideo(ctx, uint(firstConcBase+i+1), benchVideoID)
	})

	if likeServiceAsync != nil {
		const asyncConcBase = likeBase + 300000
		measureConcurrent("LikeAsync(队列快速路径·并发)", 5000, readConc, func(i int) {
			_, _ = likeServiceAsync.LikeAsync(ctx, uint(asyncConcBase+i+1), benchVideoID)
		})
	}

	if mq != nil {
		fmt.Println("  --- MQ 原始发布吞吐 ---")
		const mqN = 3000
		mqStart := time.Now()
		for i := 0; i < mqN; i++ {
			_ = mq.PublishLike(uint(likeBase+600000+i), benchVideoID+1)
		}
		mqElapsed := time.Since(mqStart)
		fmt.Printf("  %-34s 请求=%d QPS=%8.0f 平均=%s\n",
			"RabbitMQ PublishLike(直连)", mqN, float64(mqN)/mqElapsed.Seconds(), mqElapsed/time.Duration(mqN))
	}

	// 7. 评论接口压测
	fmt.Println()
	fmt.Println("【2】评论接口（真实 MySQL）")
	fmt.Println("----------------------------------------------------------------")

	fmt.Println("  --- 单协程串行基线 ---")
	measure("CreateComment(发评论)", 200, func(i int) {
		_, _ = commentService.CreateComment(ctx, 1, benchVideoID, "livebench create comment", 0)
	})
	measure("ListComments(分页20)", 200, func(i int) {
		_, _ = commentService.ListComments(ctx, benchVideoID, 1, 20)
	})

	fmt.Println("  --- 多 goroutine 并发吞吐 ---")
	measureConcurrent("CreateComment(发评论·并发)", 2000, writeConc, func(i int) {
		_, _ = commentService.CreateComment(ctx, 1, benchVideoID, "livebench concurrent comment", 0)
	})
	measureConcurrent("ListComments(分页20·并发)", 3000, readConc, func(i int) {
		_, _ = commentService.ListComments(ctx, benchVideoID, 1, 20)
	})

	// 8. Feed 多级缓存压测
	fmt.Println()
	fmt.Println("【3】Feed 多级缓存（L1 本地 + L2 Redis + MySQL）")
	fmt.Println("----------------------------------------------------------------")

	cc := &countingCache{inner: redisClient}
	feedService := feed.NewFeedService(videoRepo, accountRepo, likeRepo, socialRepo, cc, cfg.Storage.BaseURL)

	const feedKeys = 100
	const coldConcBase = int64(2000)
	const coldConcN = 200

	// 清空 Feed L2 冷启动与并发冷启动涉及的 key，确保真正回源 MySQL
	flushFeedLatest(ctx, redisClient, 0, feedKeys)
	flushFeedLatest(ctx, redisClient, coldConcBase, coldConcN)

	fmt.Println("  --- 单协程串行基线 ---")
	measure("Feed冷启动(缓存全未命中)", feedKeys, func(i int) {
		_, _ = feedService.GetFeed(ctx, feed.FeedRequest{Type: "latest", Limit: 20, Cursor: int64(i)})
	})

	// 等异步 Redis 回写完成
	time.Sleep(500 * time.Millisecond)

	// 全新实例（L1 为空）重放 -> 命中 L2 Redis
	cc2 := &countingCache{inner: redisClient}
	feedService2 := feed.NewFeedService(videoRepo, accountRepo, likeRepo, socialRepo, cc2, cfg.Storage.BaseURL)
	before := cc2.snapshot()
	for i := 0; i < feedKeys; i++ {
		_, _ = feedService2.GetFeed(ctx, feed.FeedRequest{Type: "latest", Limit: 20, Cursor: int64(i)})
	}
	after := cc2.snapshot()
	l2Hits := after.hits - before.hits
	l2Misses := after.misses - before.misses

	// 同一实例重放 -> 命中 L1
	measure("Feed热缓存(L1命中)", 1000, func(i int) {
		_, _ = feedService2.GetFeed(ctx, feed.FeedRequest{Type: "latest", Limit: 20, Cursor: int64(i % feedKeys)})
	})

	fmt.Println("  --- 多 goroutine 并发吞吐 ---")

	// 全新 L1 实例 + 全新游标区间，确保真正回源 MySQL（冷启动并发）
	cc3 := &countingCache{inner: redisClient}
	feedService3 := feed.NewFeedService(videoRepo, accountRepo, likeRepo, socialRepo, cc3, cfg.Storage.BaseURL)
	measureConcurrent("Feed冷启动(并发·回源MySQL)", coldConcN, 20, func(i int) {
		_, _ = feedService3.GetFeed(ctx, feed.FeedRequest{Type: "latest", Limit: 20, Cursor: coldConcBase + int64(i)})
	})
	measureConcurrent("Feed热缓存(L1命中·并发)", 100000, l1Conc, func(i int) {
		_, _ = feedService2.GetFeed(ctx, feed.FeedRequest{Type: "latest", Limit: 20, Cursor: int64(i % feedKeys)})
	})

	total := l2Hits + l2Misses
	fmt.Printf("  %-34s L2命中=%d  L2未命中=%d  命中率=%.2f%%\n",
		"Feed L2 Redis 缓存命中率", l2Hits, l2Misses, float64(l2Hits)/float64(total)*100)

	// 清理本次压测产生的点赞/评论数据
	fmt.Println()
	fmt.Println("  正在清理本次压测数据...")
	cleanup(ctx, sqlDB)

	fmt.Println()
	fmt.Println("====================================================================")
	fmt.Println("  LIVE Benchmark Complete")
	fmt.Println("====================================================================")
}

func seedAccountRows(gormDB *gormDB) {
	var cnt int64
	gormDB.Model(&account.Account{}).Count(&cnt)
	if cnt >= seedAccounts {
		return
	}
	rows := make([]*account.Account, 0, seedAccounts-int(cnt))
	for i := int(cnt) + 1; i <= seedAccounts; i++ {
		rows = append(rows, &account.Account{
			Username:  fmt.Sprintf("livebench_user_%06d", i),
			Password:  "livebench",
			AvatarURL: "",
		})
	}
	if err := gormDB.Create(&rows).Error; err != nil {
		logger.Printf("seed accounts failed: %v", err)
	}
}

func seedVideoRows(gormDB *gormDB) {
	var cnt int64
	gormDB.Model(&video.Video{}).Count(&cnt)
	if cnt >= seedVideos {
		return
	}
	now := time.Now()
	rows := make([]*video.Video, 0, seedVideos-int(cnt))
	for i := int(cnt) + 1; i <= seedVideos; i++ {
		rows = append(rows, &video.Video{
			AccountID:    uint((i-1)%seedAccounts + 1),
			Username:     fmt.Sprintf("livebench_user_%06d", (i-1)%seedAccounts+1),
			Title:        fmt.Sprintf("livebench video %06d", i),
			VideoPath:    fmt.Sprintf("upload/videos/%d.mp4", i),
			CoverPath:    fmt.Sprintf("upload/covers/%d.jpg", i),
			Duration:     15,
			Description:  "livebench seed video",
			Tags:         "tech,life,fun",
			ViewCount:    int64(seedVideos - i),
			LikeCount:    int64((seedVideos - i) / 10),
			CommentCount: int64((seedVideos - i) / 50),
			CreatedAt:    now.Add(-time.Duration(i) * time.Minute),
			UpdatedAt:    now,
		})
	}
	if err := gormDB.Create(&rows).Error; err != nil {
		logger.Printf("seed videos failed: %v", err)
	}
}

func seedCommentRows(repo comment.CommentRepo, ctx context.Context) {
	base := time.Now()
	for i := 0; i < 100; i++ {
		_ = repo.CreateCommentAndCount(ctx, &comment.Comment{
			AccountID: 1,
			VideoID:   benchVideoID,
			Content:   fmt.Sprintf("livebench seed comment %d", i),
			CreatedAt: base.Add(time.Duration(i) * time.Second),
		})
	}
}

func cleanup(ctx context.Context, gormDB *gormDB) {
	_ = gormDB.Exec("DELETE FROM likes WHERE account_id >= ? AND account_id < ?", likeBase, likeBase+2000000).Error
	_ = gormDB.Exec("DELETE FROM comments WHERE content LIKE ?", "livebench%").Error
	_ = ctx
}

// flushFeedLatest 删除指定游标区间的 feed:latest 缓存 key，确保冷启动真正回源 MySQL
func flushFeedLatest(ctx context.Context, rc *redisclient.Client, base int64, n int) {
	keys := make([]string, 0, n)
	for i := 0; i < n; i++ {
		keys = append(keys, rc.Key("feed:latest:%d:%d:%d", uint(0), base+int64(i), 20))
	}
	_ = rc.Del(ctx, keys...)
}

type gormDB = gorm.DB
