package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/ai"
	aifactory "feedsystem_video_go/internal/ai/factory"
	aireliable "feedsystem_video_go/internal/ai/reliable"
	"feedsystem_video_go/internal/aichat"
	"feedsystem_video_go/internal/aicreate"
	"feedsystem_video_go/internal/aimetrics"
	"feedsystem_video_go/internal/aiprofile"
	"feedsystem_video_go/internal/airank"
	"feedsystem_video_go/internal/auth"
	"feedsystem_video_go/internal/comment"
	"feedsystem_video_go/internal/config"
	"feedsystem_video_go/internal/db"
	"feedsystem_video_go/internal/dimension"
	"feedsystem_video_go/internal/dimensionpool"
	"feedsystem_video_go/internal/experiment"
	"feedsystem_video_go/internal/feed"
	"feedsystem_video_go/internal/game"
	"feedsystem_video_go/internal/like"
	"feedsystem_video_go/internal/mall"
	"feedsystem_video_go/internal/media"
	"feedsystem_video_go/internal/message"
	"feedsystem_video_go/internal/middleware"
	"feedsystem_video_go/internal/middleware/redis"
	"feedsystem_video_go/internal/moderation"
	mqai "feedsystem_video_go/internal/mq/ai"
	mqcomment "feedsystem_video_go/internal/mq/comment"
	mqlike "feedsystem_video_go/internal/mq/like"
	mqpopularity "feedsystem_video_go/internal/mq/popularity"
	"feedsystem_video_go/internal/mq/rabbitmq"
	"feedsystem_video_go/internal/router"
	"feedsystem_video_go/internal/search"
	"feedsystem_video_go/internal/social"
	"feedsystem_video_go/internal/sse"
	"feedsystem_video_go/internal/staticfiles"
	"feedsystem_video_go/internal/video"
	"feedsystem_video_go/internal/videoai"
	"feedsystem_video_go/internal/videoai/vectorindex"
	"feedsystem_video_go/internal/worker"

	"github.com/gin-gonic/gin"
)

// defaultBodyLimit 是 JSON 接口的请求体上限；头像、视频、小游戏上传路由上会单独放宽。
const defaultBodyLimit = 1 << 20

func main() {
	// 加载配置
	configPath := os.Getenv("CONFIG_PATH")
	if configPath == "" {
		configPath = "configs/config.yaml"
	}
	log.Printf("Loading config from %s", configPath)
	cfg, usedDefault, err := config.LoadLocalDev(configPath)
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}
	if usedDefault {
		log.Printf("Config File %s not found, using default local config", configPath)
	} else {
		log.Printf("Config loaded from file: %s", configPath)
	}

	// 设置JWT密钥：缺失或过短直接拒绝启动，不回退到临时密钥
	if err := auth.SetJWTSecret(cfg.JWT.Secret); err != nil {
		log.Fatalf("Refuse to start: %v (set JWT_SECRET in the environment or .env)", err)
	}
	if err := auth.ValidateSecret(cfg.JWT.Secret); err != nil {
		log.Fatalf("Refuse to start: %v", err)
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
			log.Printf("Warning: AI provider unavailable, AI features disabled: %v", aiErr)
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
		log.Printf("AI provider initialized: %s (chat model: %s, retries=%d, max_concurrent=%d)",
			aiProvider.Name(), cfg.AI.ChatModel, cfg.AI.MaxRetries, cfg.AI.MaxConcurrent)
	}

	// 连接数据库
	sqlDB, err := db.NewDB(cfg.Database)
	if err != nil {
		log.Fatalf("Failed to connect database: %v", err)
	}
	defer db.CloseDB(sqlDB)
	log.Printf("Database connected")

	// 自动迁移
	if err := db.AutoMigrate(sqlDB); err != nil {
		log.Fatalf("Failed to migrate database: %v", err)
	}
	log.Printf("Database migrated")

	// 连接Redis
	redisClient := redis.NewClient(cfg.Redis)
	if err := redisClient.Ping(context.Background()); err != nil {
		log.Fatalf("Failed to connect Redis: %v", err)
	}
	defer redisClient.Close()
	log.Printf("Redis connected")

	// 初始化 Elasticsearch 客户端（未配置地址时自动禁用，搜索降级 MySQL）
	esClient, err := search.NewESClient(cfg.Elasticsearch)
	if err != nil {
		log.Printf("Warning: Failed to initialize Elasticsearch: %v", err)
		esClient, _ = search.NewESClient(config.ElasticsearchConfig{})
	} else if esClient.Available() {
		if err := esClient.Ping(context.Background()); err != nil {
			log.Printf("Warning: Elasticsearch ping failed, search will fallback to MySQL: %v", err)
		} else if err := esClient.EnsureIndex(context.Background()); err != nil {
			log.Printf("Warning: Failed to ensure Elasticsearch index: %v", err)
		} else {
			log.Printf("Elasticsearch connected, index ready")
		}
	}

	// 连接RabbitMQ
	rabbitMQClient, err := rabbitmq.NewClient(cfg.RabbitMQ)
	if err != nil {
		log.Printf("Warning: Failed to connect RabbitMQ: %v", err)
		rabbitMQClient = nil
	} else {
		defer rabbitMQClient.Close()
		log.Printf("RabbitMQ connected")
	}

	//初始化账户模块
	accountRepo := account.NewAccountRepository(sqlDB)
	accountService := account.NewAccountService(accountRepo, redisClient, cfg.Storage.BaseURL)
	accountService.SetUploadDir(cfg.Storage.UploadDir)
	accountHandler := account.NewAccountHandler(accountService)
	log.Printf("Account module initialized")

	//初始化社交模块（关注功能）
	socialRepo := social.NewSocialRepository(sqlDB)

	//初始化视频模块
	videoRepo := video.NewVideoRepository(sqlDB)
	uploadService := video.NewUploadService(videoRepo, cfg.Storage.UploadDir, cfg.Storage.BaseURL)

	//初始化点赞模块（用于feed）
	likeRepo := like.NewLikeRepository(sqlDB)

	//初始化Feed模块（用于时间线）
	feedService := feed.NewFeedService(videoRepo, accountRepo, likeRepo, socialRepo, redisClient, cfg.Storage.BaseURL)

	//初始化视频服务（传入时间线服务）
	videoService := video.NewVideoService(videoRepo, accountRepo, uploadService, cfg.Storage.BaseURL, feedService)
	// 播放计数按观众去重，多实例之间共用 Redis 里的记录
	videoService.SetViewDeduper(video.NewRedisViewDeduper(redisClient))
	videoHandler := video.NewVideoHandler(videoService)
	log.Printf("Video module initialized")

	//初始化私信仓库（供评论模块生成视频消息）
	messageRepo := message.NewMessageRepository(sqlDB)

	//初始化评论模块
	commentRepo := comment.NewCommentRepository(sqlDB)
	commentService := comment.NewCommentService(commentRepo, accountRepo, videoRepo)
	commentService.SetMessageRepository(messageRepo)
	commentHandler := comment.NewCommentHandler(commentService)
	log.Printf("Comment module initialized")

	//初始化点赞模块（完整）
	likeService := like.NewLikeService(likeRepo, videoRepo, redisClient)
	likeHandler := like.NewLikeHandler(likeService)
	log.Printf("Like module initialized")

	//初始化社交模块（关注功能）
	socialService := social.NewSocialService(socialRepo, accountRepo, redisClient)
	socialService.SetProfileStats(videoRepo)
	socialHandler := social.NewSocialHandler(socialService)
	log.Printf("Social module initialized")

	//初始化SSE Hub（实时通知）
	sseHub := sse.NewHub()
	go sseHub.Run()
	commentService.SetHub(sseHub)
	log.Printf("SSE Hub initialized")

	//初始化消息模块
	messageService := message.NewMessageService(messageRepo, accountRepo, sseHub)
	messageHandler := message.NewMessageHandler(messageService)
	log.Printf("Message module initialized")

	//初始化搜索模块
	searchRepo := search.NewSearchRepository(sqlDB)
	searchService := search.NewSearchService(searchRepo, esClient)
	searchHandler := search.NewSearchHandler(searchService)
	log.Printf("Search module initialized")

	//初始化内容审核模块（机器审核 + 人工处置 + 举报风控闭环）
	moderationRepo := moderation.NewRepository(sqlDB)
	moderationService := moderation.NewService(moderationRepo, cfg.Moderation.Enabled, cfg.Moderation.SensitiveWords)
	moderationHandler := moderation.NewHandler(moderationService)
	videoService.SetModerationAuditor(moderationService)
	commentService.SetModerationAuditor(moderationService)
	log.Printf("Moderation module initialized")

	// AI 治理：指标注册表在 Provider 包装层创建，这里只暴露只读接口
	var metricsHandler *aimetrics.Handler

	//初始化 AI 内容分析模块（可选）：AI 关闭时不创建任何组件，也不注册路由
	var aiSubmitter *videoai.Submitter
	var aiAnalyzer *videoai.Analyzer
	var aiHandler *videoai.Handler
	var aiMetaRepo *videoai.Repository
	var vectorIndex vectorindex.Index
	var hybridSearcher *videoai.HybridSearcher
	var chatHandler *aichat.Handler
	var createHandler *aicreate.Handler
	var profileHandler *aiprofile.Handler
	var dimensionAdmin *dimensionpool.Admin
	var embeddingMaintainer *videoai.EmbeddingMaintainer
	rerankTopN := airank.DefaultMaxCandidates
	rerankTimeout := airank.DefaultTimeout
	if aiProvider != nil {
		aiMetaRepo = videoai.NewRepository(sqlDB)

		// 向量索引：默认进程内实现；配置 elasticsearch 时切换为 dense_vector kNN，
		// 连接失败自动回退本地索引，避免检索不可用。
		vectorIndex = vectorindex.NewLocal()
		backend := "local"
		switch strings.ToLower(strings.TrimSpace(cfg.AI.VectorBackend)) {
		case "elasticsearch", "es":
			esIndex, err := vectorindex.NewESIndex(cfg.Elasticsearch, cfg.AI.VectorIndex)
			if err != nil {
				log.Printf("Warning: elasticsearch vector index unavailable, falling back to local: %v", err)
			} else {
				vectorIndex = esIndex
				backend = "elasticsearch:" + esIndex.IndexName()
			}
		}
		// 启动预热：只加载当前 embedding 模型的向量，旧模型向量不参与检索
		if embeddings, err := aiMetaRepo.LoadEmbeddingsForModel(context.Background(), cfg.AI.EmbedModel); err != nil {
			log.Printf("Warning: failed to load video embeddings: %v", err)
		} else {
			if batch, ok := vectorIndex.(vectorindex.BatchIndexer); ok {
				if err := batch.UpsertBatch(context.Background(), embeddings); err != nil {
					log.Printf("Warning: failed to warm vector index: %v", err)
				}
			} else {
				for videoID, vector := range embeddings {
					_ = vectorIndex.Upsert(context.Background(), videoID, vector)
				}
			}
			log.Printf("Loaded %d video embeddings into vector index (model=%s, backend=%s)", len(embeddings), cfg.AI.EmbedModel, backend)
		}

		aiAnalyzer = videoai.NewAnalyzer(aiProvider, videoRepo, aiMetaRepo, cfg.Storage.UploadDir, cfg.AI.VLModel)
		aiAnalyzer.SetAuditor(moderationService)
		aiAnalyzer.SetVectorIndex(vectorIndex)
		aiAnalyzer.SetEmbedModel(cfg.AI.EmbedModel)
		// 关键帧增强：抽帧失败自动退化为只用封面，不阻断分析
		if cfg.AI.KeyframeCount > 0 {
			aiAnalyzer.SetFrameExtractor(videoai.NewFFmpegFrameExtractor(
				cfg.Storage.UploadDir, cfg.Media.FFmpegPath, cfg.AI.KeyframeCount))
		}
		aiSubmitter = videoai.NewSubmitter(nil, aiMetaRepo)
		aiHandler = videoai.NewHandler(aiSubmitter, aiMetaRepo)
		aiHandler.SetVectorIndex(vectorIndex)
		aiHandler.SetPublicVideoLookup(videoRepo)
		videoService.SetContentAnalyzer(aiSubmitter)
		videoService.SetVectorRemover(vectorIndex)

		// 混合检索同时服务 feed 搜索与对话式检索，只创建一份
		hybridSearcher = videoai.NewHybridSearcher(aiProvider, esClient, vectorIndex)
		hybridSearcher.SetTuning(cfg.AI.RetrievalRRFK, cfg.AI.RetrievalKeywordWeight, cfg.AI.RetrievalVectorWeight)
		hybridSearcher.SetCacheTTL(time.Duration(cfg.AI.RetrievalCacheSeconds) * time.Second)
		hybridSearcher.SetSynonyms(config.ParseSynonyms(cfg.AI.RetrievalSynonyms))
		// embedding 版本维护：后台回填旧向量、管理端查看进度
		embeddingMaintainer = videoai.NewEmbeddingMaintainer(aiProvider, aiMetaRepo, vectorIndex, cfg.AI.EmbedModel)
		chatService := aichat.NewService(aiProvider, hybridSearcher, videoRepo, aiMetaRepo, cfg.AI.ChatModel)
		chatService.SetConversationRepo(aichat.NewConversationRepository(sqlDB))
		chatService.SetIntentLLM(aiProvider, cfg.AI.ChatModel)
		chatHandler = aichat.NewHandler(chatService)
		createHandler = aicreate.NewHandler(aicreate.NewService(aiProvider, videoRepo, commentRepo, aiMetaRepo, cfg.AI.ChatModel))

		// 兴趣画像：事件采集与清空接口；重排默认关闭，只有显式配置才注入 feed
		profileService := aiprofile.NewService(aiprofile.NewRepository(sqlDB), videoRepo, redisClient)
		profileService.SetMetrics(aiMetrics)
		profileService.SetActionWeights(cfg.AI.ProfileActionWeights)
		if aiProvider != nil {
			profileService.SetSummaryGenerator(aiProvider, cfg.AI.ChatModel)
			profileService.SetEmbedder(aiProvider)
		}
		// 事件未显式上报分组时，按 feed 实验分桶自动补齐，保证分组报表可用
		profileService.SetVariantResolver(feedService.ExperimentVariant)
		profileHandler = aiprofile.NewHandler(profileService)

		// 维度推荐：固定一级维度 + 内容池。视频分析完成即增量入池，
		// 首页按用户维度权重从对应池子取候选；Redis 不可用时退化为进程内池。
		// 维度体系优先从 ai.taxonomy_file 加载 YAML/JSON，加载失败回退内置 50+ 维度。
		dimTaxonomy := dimension.FromConfig(cfg.AI.TaxonomyFile, nil)
		if cfg.AI.TaxonomyFile != "" {
			log.Printf("Dimension taxonomy loaded from %s (%d dimensions)", cfg.AI.TaxonomyFile, len(dimTaxonomy.All()))
		} else {
			log.Printf("Dimension taxonomy: built-in %d dimensions", len(dimTaxonomy.All()))
		}
		var dimPool dimensionpool.Pool
		if redisClient != nil {
			dimPool = dimensionpool.NewRedisPool(redisClient)
		} else {
			dimPool = dimensionpool.NewMemoryPool()
		}
		dimBuilder := dimensionpool.NewBuilder(dimPool, dimTaxonomy)
		if aiAnalyzer != nil {
			aiAnalyzer.SetDimensionSink(dimBuilder)
		}
		profileService.SetTaxonomy(dimTaxonomy)
		dimRecaller := dimensionpool.NewRecaller(dimPool, profileService, dimTaxonomy)
		dimRebuilder := dimensionpool.NewRebuilder(dimBuilder, videoRepo, aiMetaRepo)
		dimensionAdmin = dimensionpool.NewAdmin(dimPool, dimRebuilder, dimTaxonomy)
		go func() {
			count, err := dimRebuilder.Rebuild(context.Background(), 500)
			if err != nil {
				log.Printf("Warning: dimension pool rebuild failed: %v", err)
				return
			}
			log.Printf("Dimension pool ready: rebuilt %d videos", count)
		}()
		if cfg.AI.RerankEnabled {
			topN := cfg.AI.RerankTopN
			if topN <= 0 {
				topN = airank.DefaultMaxCandidates
			}
			timeout := time.Duration(cfg.AI.RerankTimeoutMS) * time.Millisecond
			if timeout <= 0 {
				timeout = airank.DefaultTimeout
			}
			rerankTopN = topN
			rerankTimeout = timeout
			rankService := airank.NewService(aiProvider, profileService, cfg.AI.ChatModel, timeout)
			rankService.SetMaxCandidates(topN)
			rankService.SetMetrics(aiMetrics)
			feedService.SetReranker(rankService)
			feedService.SetSemanticRecaller(videoai.NewProfileSemanticRecaller(profileService, vectorIndex))
			feedService.SetDimensionRecaller(dimRecaller)
			feedService.SetRerankTuning(topN, cfg.AI.RerankDiversityWindow, cfg.AI.RerankExplorePosition)
			percent := cfg.AI.RerankExperimentPercent
			if percent <= 0 {
				percent = 100
			}
			feedService.SetExperiment(experiment.NewPercentSplit("rerank", percent))
			log.Printf("AI rerank enabled: feed top %d, timeout %s, diversity %d, explore %d, experiment %d%%",
				topN, timeout, cfg.AI.RerankDiversityWindow, cfg.AI.RerankExplorePosition, percent)
		} else {
			log.Printf("AI rerank disabled by config")
		}

		log.Printf("AI content analysis module initialized, waiting for message queue")
		log.Printf("AI chat module initialized")
		log.Printf("AI creator module initialized")
	}

	// 治理信息固化在进程内，便于管理端直接核对线上开关与硬约束
	metricsHandler = aimetrics.NewHandler(aiMetrics, aimetrics.Governance{
		Provider:                cfg.AI.Provider,
		ChatModel:               cfg.AI.ChatModel,
		MaxRetries:              cfg.AI.MaxRetries,
		MaxConcurrent:           cfg.AI.MaxConcurrent,
		ChatTimeoutMS:           cfg.AI.TimeoutSeconds * 1000,
		StreamTimeoutMS:         cfg.AI.StreamTimeoutSeconds * 1000,
		AnalysisTimeoutMS:       analysisTimeoutSeconds * 1000,
		CircuitFailureThreshold: cfg.AI.CircuitFailureThreshold,
		CircuitCooldown:         (time.Duration(cfg.AI.CircuitCooldownSeconds) * time.Second).String(),
		MaxAnalyzeAttempts:      worker.MaxAnalyzeAttempts,
		DeadLetterQueue:         mqai.DeadLetterQueue,
		RerankEnabled:           cfg.AI.RerankEnabled,
		RerankTimeoutMS:         int(rerankTimeout / time.Millisecond),
		MinCandidates:           airank.MinCandidates,
		MaxCandidates:           rerankTopN,
		ProfileRefreshThreshold: aiprofile.RefreshThreshold,
		ProfileRefreshInterval:  aiprofile.RefreshInterval.String(),
		ProfileLongTermWindow:   aiprofile.LongTermWindow.String(),
		PromptVersion:           airank.PromptVersion,
		ProfilePromptVersion:    aiprofile.PromptVersion,
		KeyframeCount:           cfg.AI.KeyframeCount,
		CostCurrency:            cfg.AI.CostCurrency,
		DailyBudget:             cfg.AI.DailyBudget,
		BudgetWarnPercent:       cfg.AI.BudgetWarnPercent,
	})

	//注入搜索引擎（feed 搜索）与索引同步（视频上下线）
	feedService.SetSearchEngine(esClient)
	videoService.SetSearchIndexer(esClient)
	// 公开视频增减后让 feed 缓存立即失效
	videoService.SetFeedInvalidator(feedService)

	// AI 结果回流：标签回写视频主表与 ES、质量分作为 feed 降权因子
	// 两者都只在 AI 模块启用时接线；ES 未启用时 IndexVideo 内部直接返回 nil
	if aiAnalyzer != nil {
		aiAnalyzer.SetTagSyncer(video.NewAITagSyncer(videoRepo, esClient))
	}
	if aiMetaRepo != nil {
		feedService.SetQualityProvider(aiMetaRepo)
	}

	// 混合检索：关键词召回 + 向量召回，RRF 融合；只在 AI 模块启用时接线
	if hybridSearcher != nil {
		feedService.SetHybridSearcher(hybridSearcher)
	}

	//初始化媒体处理管线（转码多码率、HLS/DASH、水印、竖屏适配、内容理解）
	if cfg.Media.Enabled {
		mediaProcessor := media.NewProcessor(cfg.Media, cfg.Storage.UploadDir, cfg.Storage.BaseURL, videoRepo)
		videoService.SetMediaProcessor(mediaProcessor)
		log.Printf("Media processor initialized")
	} else {
		log.Printf("Media processor disabled by config")
	}

	//初始化商城模块
	mallRepo := mall.NewRepository(sqlDB)
	mallService := mall.NewService(mallRepo, redisClient)
	mallHandler := mall.NewHandler(mallService)
	log.Printf("Mall module initialized")

	//初始化小游戏模块
	gameRepo := game.NewGameRepository(sqlDB)
	gameUploadService := game.NewUploadService(gameRepo, cfg.Storage.UploadDir, cfg.Storage.BaseURL)
	gameService := game.NewGameService(gameRepo, accountRepo, redisClient, gameUploadService, cfg.Storage.BaseURL)
	gameHandler := game.NewHandler(gameService)
	if err := gameService.EnsureBuiltinSnake(context.Background()); err != nil {
		log.Printf("Warning: failed to seed builtin snake game: %v", err)
	}
	log.Printf("Game module initialized")

	//超时关单后台补偿：每分钟扫描超时未支付订单并回补库存
	go func() {
		ticker := time.NewTicker(1 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			before := time.Now().Add(-15 * time.Minute)
			closed, err := mallService.CloseTimeoutOrders(context.Background(), before, 200)
			if err != nil {
				log.Printf("Mall timeout close error: %v", err)
			} else if closed > 0 {
				log.Printf("Mall timeout close: %d orders closed", closed)
			}
		}
	}()

	//初始化MQ模块
	var likeMQ *mqlike.LikeMQ
	var commentMQ *mqcomment.CommentMQ
	var popularityMQ *mqpopularity.PopularityMQ
	var aiAnalyzeMQ *mqai.AIAnalyzeMQ
	if rabbitMQClient != nil {
		likeMQ, err = mqlike.NewLikeMQ(rabbitMQClient)
		if err != nil {
			log.Printf("Warning: Failed to initialize LikeMQ: %v", err)
		}

		commentMQ, err = mqcomment.NewCommentMQ(rabbitMQClient)
		if err != nil {
			log.Printf("Warning: Failed to initialize CommentMQ: %v", err)
		}

		popularityMQ, err = mqpopularity.NewPopularityMQ(rabbitMQClient)
		if err != nil {
			log.Printf("Warning: Failed to initialize PopularityMQ: %v", err)
		}

		if aiSubmitter != nil {
			aiAnalyzeMQ, err = mqai.NewAIAnalyzeMQ(rabbitMQClient)
			if err != nil {
				log.Printf("Warning: Failed to initialize AIAnalyzeMQ: %v", err)
			}
		}

		log.Printf("Message queues initialized")

		// 点赞 Handler 注入 MQ 发布器，写操作异步解耦；MQ 不可用时自动回退同步
		if likeMQ != nil {
			likeService.SetPublisher(likeMQ)
		}

		// 评论 Handler 注入 MQ 发布器，评论写入异步通知
		if commentMQ != nil {
			commentService.SetPublisher(commentMQ)
		}

		// 启动Worker
		ctx := context.Background()

		// Like Worker
		if likeMQ != nil {
			likeWorker := worker.NewLikeWorker(likeService, likeMQ)
			go likeWorker.Run(ctx)
			log.Printf("LikeWorker started")
		}

		// Comment Worker
		if commentMQ != nil {
			commentWorker := worker.NewCommentWorker(sseHub, commentMQ, worker.NewRepoCommentTargets(videoRepo, commentRepo))
			go commentWorker.Run(ctx)
			log.Printf("CommentWorker started")
		}

		// Popularity Worker
		if popularityMQ != nil {
			videoService.SetPopularityPublisher(popularityMQ)
			popularityWorker := worker.NewPopularityWorker(redisClient, popularityMQ)
			go popularityWorker.Run(ctx)
			log.Printf("PopularityWorker started")
		}

		// AI 内容分析：MQ 可用时才把 Submitter 切换到真正投递，并启动 Worker
		if aiAnalyzeMQ != nil {
			if aiSubmitter != nil {
				aiSubmitter.SetPublisher(aiAnalyzeMQ)
			}
			if aiAnalyzer != nil {
				aiWorker := worker.NewAIAnalyzeWorker(
					aiAnalyzer,
					aiAnalyzeMQ,
					time.Duration(analysisTimeoutSeconds)*time.Second,
				)
				aiWorker.SetMetrics(aiMetrics)
				go aiWorker.Run(ctx)
				log.Printf("AIAnalyzeWorker started (timeout=%ds, max_attempts=%d)",
					analysisTimeoutSeconds, worker.MaxAnalyzeAttempts)
			}
		}
	}

	// 初始化Feed Handler
	feedHandler := feed.NewFeedHandler(feedService)
	log.Printf("Feed module initialized")

	// 创建路由器。默认 release 模式：debug 模式会打印全部路由，panic 时还会把堆栈写进响应。
	// 本地调试需要看路由表时设置 GIN_MODE=debug。
	if os.Getenv("GIN_MODE") == "" {
		gin.SetMode(gin.ReleaseMode)
	}
	r := gin.Default()

	// 全局中间件，按执行顺序排列：
	// 安全响应头；跨域（必须全局注册，预检请求不对应任何路由）；请求体默认上限 1MB，上传路由单独放宽；
	// trace_id 贯穿；响应里的敏感信息脱敏
	r.Use(middleware.SecureHeaders())
	r.Use(middleware.CORS(cfg.CORS.AllowOrigins))
	r.Use(middleware.LimitBody(defaultBodyLimit))
	r.Use(middleware.TraceIDMiddleware())
	r.Use(middleware.DesensitizeMiddleware())

	// 注册路由（使用router模块）
	rtr := router.NewRouter(
		accountHandler,
		videoHandler,
		likeHandler,
		commentHandler,
		feedHandler,
		socialHandler,
		messageHandler,
		searchHandler,
		mallHandler,
		sseHub,
		gameHandler,
		moderationHandler,
		aiHandler,
		chatHandler,
		createHandler,
		profileHandler,
		metricsHandler,
	)
	rtr.SetTokenStore(accountService)
	// 可选能力必须在注册路由前注入，否则 admin 路由不会挂载
	if aiAnalyzeMQ != nil {
		rtr.SetAnalyzeMQ(aiAnalyzeMQ)
	}
	if embeddingMaintainer != nil {
		rtr.SetEmbeddingsAdmin(embeddingMaintainer)
	}
	if cfg.AI.RerankEnabled {
		rtr.SetRerankAdmin(feedService)
		rtr.SetExperimentAdmin(feedService)
	}
	if dimensionAdmin != nil {
		rtr.SetDimensionAdmin(dimensionAdmin)
	}
	rtr.RegisterRoutes(r)

	// 上传目录只提供媒体文件：不按浏览器嗅探的类型响应，混进去的网页和脚本一律 404。
	// 小游戏页面在 CSP 沙箱中运行，只有前端来源白名单能把它嵌进 iframe。
	uploads := http.StripPrefix("/uploads/", staticfiles.Handler(staticfiles.Options{
		Dir:            cfg.Storage.UploadDir,
		FrameAncestors: cfg.CORS.AllowOrigins,
	}))
	r.GET("/uploads/*path", gin.WrapH(uploads))
	r.HEAD("/uploads/*path", gin.WrapH(uploads))

	//启动服务
	log.Printf("Server is running on port %d", cfg.Server.Port)
	if err := r.Run(fmt.Sprintf(":%d", cfg.Server.Port)); err != nil {
		log.Fatalf("Failed to start server: %v", err)
	}
}
