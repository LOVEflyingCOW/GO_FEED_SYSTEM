package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"feedsystem_video_go/internal/ai"
	aifactory "feedsystem_video_go/internal/ai/factory"
	aireliable "feedsystem_video_go/internal/ai/reliable"
	"feedsystem_video_go/internal/aimetrics"
	"feedsystem_video_go/internal/app"
	"feedsystem_video_go/internal/auth"
	"feedsystem_video_go/internal/config"
	"feedsystem_video_go/internal/db"
	"feedsystem_video_go/internal/middleware/redis"
	"feedsystem_video_go/internal/mq/rabbitmq"
	"feedsystem_video_go/internal/pkg/logger"
	"feedsystem_video_go/internal/search"

	"github.com/gin-gonic/gin"
)

// defaultBodyLimit 是 JSON 接口的请求体上限；头像、视频、小游戏上传路由上会单独放宽。
const defaultBodyLimit = 1 << 20

func main() {
	// 日志最先初始化：之后的每一条输出（包括标准库 log 和第三方库）都是结构化的 JSON
	logger.Init("", "")

	// 收到 SIGINT / SIGTERM 时 ctx 被取消：先停消费，再关 HTTP，最后断开依赖
	appCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// 加载配置
	configPath := os.Getenv("CONFIG_PATH")
	if configPath == "" {
		configPath = "configs/config.yaml"
	}
	logger.Printf("Loading config from %s", configPath)
	cfg, usedDefault, err := config.LoadLocalDev(configPath)
	if err != nil {
		logger.Fatalf("Failed to load config: %v", err)
	}
	if usedDefault {
		logger.Printf("Config File %s not found, using default local config", configPath)
	} else {
		logger.Printf("Config loaded from file: %s", configPath)
	}

	// 设置JWT密钥：缺失或过短直接拒绝启动，不回退到临时密钥
	if err := auth.SetJWTSecret(cfg.JWT.Secret); err != nil {
		logger.Fatalf("Refuse to start: %v (set JWT_SECRET in the environment or .env)", err)
	}
	if err := auth.ValidateSecret(cfg.JWT.Secret); err != nil {
		logger.Fatalf("Refuse to start: %v", err)
	}

	// AI 指标先创建：Provider 可靠性包装层与后续画像/重排共用同一份注册表
	aiMetrics := aimetrics.NewRegistry()
	// 成本核算：按模型单价累计 token 花费，超预算只在 /metrics 告警
	modelPrices := make(map[string]aimetrics.Price, len(cfg.AI.ModelPrices))
	for model, price := range cfg.AI.ModelPrices {
		modelPrices[model] = aimetrics.Price{
			PromptPer1K:     price.PromptPer1K,
			CompletionPer1K: price.CompletionPer1K,
		}
	}
	aiMetrics.SetPricing(aimetrics.Pricing{
		Currency: cfg.AI.CostCurrency,
		Default: aimetrics.Price{
			PromptPer1K:     cfg.AI.DefaultPromptPricePer1K,
			CompletionPer1K: cfg.AI.DefaultCompletionPricePer1K,
		},
		Models:      modelPrices,
		DailyBudget: cfg.AI.DailyBudget,
		WarnPercent: cfg.AI.BudgetWarnPercent,
	})
	analysisTimeoutSeconds := cfg.AI.AnalysisTimeoutSeconds
	if analysisTimeoutSeconds <= 0 {
		analysisTimeoutSeconds = 90
	}

	// 初始化 AI Provider（可选能力）：失败只记录警告，不影响主服务启动
	baseProvider, aiErr := aifactory.Build(ai.Config{
		Enabled:       cfg.AI.Enabled,
		Provider:      cfg.AI.Provider,
		BaseURL:       cfg.AI.BaseURL,
		APIKey:        cfg.AI.APIKey,
		ChatModel:     cfg.AI.ChatModel,
		VLModel:       cfg.AI.VLModel,
		EmbedModel:    cfg.AI.EmbedModel,
		Timeout:       time.Duration(cfg.AI.TimeoutSeconds) * time.Second,
		StreamTimeout: time.Duration(cfg.AI.StreamTimeoutSeconds) * time.Second,
	})
	var aiProvider ai.Provider
	if aiErr != nil {
		if !errors.Is(aiErr, ai.ErrDisabled) {
			logger.Printf("Warning: AI provider unavailable, AI features disabled: %v", aiErr)
		}
	} else {
		aiProvider = aireliable.New(baseProvider, aireliable.Config{
			MaxRetries:       cfg.AI.MaxRetries,
			Backoff:          time.Duration(cfg.AI.RetryBackoffMS) * time.Millisecond,
			MaxConcurrent:    cfg.AI.MaxConcurrent,
			FailureThreshold: cfg.AI.CircuitFailureThreshold,
			Cooldown:         time.Duration(cfg.AI.CircuitCooldownSeconds) * time.Second,
			RequestTimeout:   time.Duration(cfg.AI.TimeoutSeconds) * time.Second,
			StreamTimeout:    time.Duration(cfg.AI.StreamTimeoutSeconds) * time.Second,
			TaskTimeouts: map[string]time.Duration{
				"content.analyze": time.Duration(analysisTimeoutSeconds) * time.Second,
				"feed.rerank":     300 * time.Millisecond,
			},
			Metrics: aiMetrics,
		})
		logger.Printf("AI provider initialized: %s (chat model: %s, retries=%d, max_concurrent=%d)",
			aiProvider.Name(), cfg.AI.ChatModel, cfg.AI.MaxRetries, cfg.AI.MaxConcurrent)
	}

	// 连接数据库
	sqlDB, err := db.NewDB(cfg.Database)
	if err != nil {
		logger.Fatalf("Failed to connect database: %v", err)
	}
	defer db.CloseDB(sqlDB)
	logger.Printf("Database connected")

	// 表结构由 goose 迁移管理（internal/db/migrations）。本地开发默认启动时自动升级；
	// 生产环境关闭 auto_migrate，在部署步骤里单独执行 go run ./cmd/migrate up。
	migrateSQL, _ := sqlDB.DB()
	if cfg.Database.AutoMigrate {
		n, err := db.Migrate(migrateSQL)
		if err != nil {
			logger.Fatalf("Failed to migrate database: %v", err)
		}
		logger.Info("main", "database migrated: %d migration(s) applied", n)
	} else {
		pending, err := db.PendingMigrations(migrateSQL)
		if err != nil {
			logger.Fatalf("Failed to read migration status: %v", err)
		}
		if len(pending) > 0 {
			// 表结构落后于代码却继续启动，只会在第一个用到新字段的请求上报错；宁可起不来
			logger.Fatalf("Database is behind the code: pending migrations %v (run: go run ./cmd/migrate up)", pending)
		}
		logger.Printf("Database schema is up to date")
	}

	// 连接Redis
	redisClient := redis.NewClient(cfg.Redis)
	if err := redisClient.Ping(context.Background()); err != nil {
		logger.Fatalf("Failed to connect Redis: %v", err)
	}
	defer redisClient.Close()
	logger.Printf("Redis connected")

	// 初始化 Elasticsearch 客户端（未配置地址时自动禁用，搜索降级 MySQL）
	esClient, err := search.NewESClient(cfg.Elasticsearch)
	if err != nil {
		logger.Printf("Warning: Failed to initialize Elasticsearch: %v", err)
		esClient, _ = search.NewESClient(config.ElasticsearchConfig{})
	} else if esClient.Available() {
		if err := esClient.Ping(context.Background()); err != nil {
			logger.Printf("Warning: Elasticsearch ping failed, search will fallback to MySQL: %v", err)
		} else if err := esClient.EnsureIndex(context.Background()); err != nil {
			logger.Printf("Warning: Failed to ensure Elasticsearch index: %v", err)
		} else {
			logger.Printf("Elasticsearch connected, index ready")
		}
	}

	// 连接RabbitMQ
	rabbitMQClient, err := rabbitmq.NewClient(cfg.RabbitMQ)
	if err != nil {
		logger.Printf("Warning: Failed to connect RabbitMQ: %v", err)
		rabbitMQClient = nil
	} else {
		defer rabbitMQClient.Close()
		logger.Printf("RabbitMQ connected")
	}

	// 创建路由器。默认 release 模式：debug 模式会打印全部路由，panic 时还会把堆栈写进响应。
	// 本地调试需要看路由表时设置 GIN_MODE=debug。
	if os.Getenv("GIN_MODE") == "" {
		gin.SetMode(gin.ReleaseMode)
	}

	// 组装应用：模块接线、后台 Worker、路由与中间件都在 internal/app 里
	application, err := app.New(cfg, app.Deps{
		DB:        sqlDB,
		Redis:     redisClient,
		MQ:        rabbitMQClient,
		ES:        esClient,
		AI:        aiProvider,
		AIMetrics: aiMetrics,
	})
	if err != nil {
		logger.Fatalf("Failed to build application: %v", err)
	}

	// 指标与探针单独一个端口：业务端口不暴露 /metrics，采集器和编排系统只连这个端口
	metricsEngine := gin.New()
	metricsEngine.GET("/metrics", application.Metrics)
	application.Health.Register(metricsEngine)
	metricsServer := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Server.MetricsPort),
		Handler:           metricsEngine,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		if err := metricsServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("main", "metrics server stopped: %v", err)
		}
	}()

	server := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Server.Port),
		Handler:           application.Engine,
		ReadHeaderTimeout: 10 * time.Second,
	}
	serverErrors := make(chan error, 1)
	go func() {
		logger.Printf("Server listening on :%d (metrics on :%d)", cfg.Server.Port, cfg.Server.MetricsPort)
		serverErrors <- server.ListenAndServe()
	}()

	// 等待退出信号或监听失败
	var serveErr error
	select {
	case err := <-serverErrors:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr = err
		}
	case <-appCtx.Done():
	}

	if serveErr != nil {
		logger.Fatalf("Failed to start server: %v", serveErr)
	}

	// 优雅关停，顺序：停消费 → 断开 SSE → 等在途请求 → 关指标端口 → 断开依赖
	logger.Printf("Shutting down: waiting for in-flight requests")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), time.Duration(cfg.Server.ShutdownTimeout)*time.Second)
	defer cancel()
	application.Shutdown() // 停消费者、断开 SSE、停定时任务
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Warn("main", "http shutdown: %v", err)
	}
	if err := metricsServer.Shutdown(shutdownCtx); err != nil {
		logger.Warn("main", "metrics server shutdown: %v", err)
	}
	logger.Printf("Shutdown complete")
}
