// Package app 负责把配置和已连好的外部依赖组装成可运行的 HTTP 应用：
// 各模块的仓库、服务、Handler、后台 Worker、路由与中间件都在这里接线。
// cmd/main.go 只管加载配置、连接依赖和进程生命周期；测试直接用 New 搭一个完整应用。
package app

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/ai"
	"feedsystem_video_go/internal/aichat"
	"feedsystem_video_go/internal/aicreate"
	"feedsystem_video_go/internal/aimetrics"
	"feedsystem_video_go/internal/aiprofile"
	"feedsystem_video_go/internal/airank"
	"feedsystem_video_go/internal/comment"
	"feedsystem_video_go/internal/config"
	"feedsystem_video_go/internal/dimension"
	"feedsystem_video_go/internal/dimensionpool"
	"feedsystem_video_go/internal/experiment"
	"feedsystem_video_go/internal/feed"
	"feedsystem_video_go/internal/game"
	"feedsystem_video_go/internal/health"
	"feedsystem_video_go/internal/like"
	"feedsystem_video_go/internal/mall"
	"feedsystem_video_go/internal/media"
	"feedsystem_video_go/internal/message"
	"feedsystem_video_go/internal/metrics"
	"feedsystem_video_go/internal/middleware"
	"feedsystem_video_go/internal/middleware/redis"
	"feedsystem_video_go/internal/moderation"
	mqai "feedsystem_video_go/internal/mq/ai"
	mqcomment "feedsystem_video_go/internal/mq/comment"
	mqlike "feedsystem_video_go/internal/mq/like"
	mqpopularity "feedsystem_video_go/internal/mq/popularity"
	"feedsystem_video_go/internal/mq/rabbitmq"
	"feedsystem_video_go/internal/pkg/logger"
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
	"gorm.io/gorm"
)

// defaultBodyLimit 是 JSON 接口的请求体上限；头像、视频、小游戏上传路由上会单独放宽。
const defaultBodyLimit = 1 << 20

// Deps 是已经连好的外部依赖。nil 或零值表示对应能力未启用，应用会退化到同步 / 进程内实现。
type Deps struct {
	DB        *gorm.DB            // 必填
	Redis     *redis.Client       // 可为 nil：缓存、锁、去重都退化为进程内或跳过
	MQ        *rabbitmq.Client    // 可为 nil：点赞、评论、热度走同步路径
	ES        *search.ESClient    // 可为 nil：搜索退化为 MySQL LIKE
	AI        ai.Provider         // 可为 nil：AI 相关路由不挂载
	AIMetrics *aimetrics.Registry // AI 指标注册表；为 nil 时新建一个
}

// App 是组装完成的应用。
type App struct {
	// Engine 是业务端口的 HTTP 处理器（含 /healthz、/readyz、/uploads）
	Engine *gin.Engine
	// Health 供指标端口复用探针
	Health *health.Handler
	// Metrics 是 /metrics 的处理器，由调用方挂到独立端口
	Metrics gin.HandlerFunc

	sseHub *sse.Hub
	ctx    context.Context
	cancel context.CancelFunc
}

// New 按配置把所有模块接线并返回应用。后台任务跟随返回值的生命周期，退出时调用 Shutdown。
func New(cfg config.Config, deps Deps) (*App, error) {
	if deps.DB == nil {
		return nil, errors.New("app: database is required")
	}
	if deps.AIMetrics == nil {
		deps.AIMetrics = aimetrics.NewRegistry()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a := &App{ctx: ctx, cancel: cancel, Metrics: metrics.Handler()}

	analysisTimeout := cfg.AI.AnalysisTimeoutSeconds
	if analysisTimeout <= 0 {
		analysisTimeout = 90
	}

	accountRepo := account.NewAccountRepository(deps.DB)
	accountService := account.NewAccountService(accountRepo, deps.Redis, cfg.Storage.BaseURL)
	accountService.SetUploadDir(cfg.Storage.UploadDir)
	accountHandler := account.NewAccountHandler(accountService)
	logger.Printf("Account module initialized")

	//初始化社交模块（关注功能）
	socialRepo := social.NewSocialRepository(deps.DB)

	//初始化视频模块
	videoRepo := video.NewVideoRepository(deps.DB)
	uploadService := video.NewUploadService(videoRepo, cfg.Storage.UploadDir, cfg.Storage.BaseURL)

	//初始化点赞模块（用于feed）
	likeRepo := like.NewLikeRepository(deps.DB)

	//初始化Feed模块（用于时间线）
	// Redis 未启用时必须传 nil 接口：传一个 nil 的 *redis.Client 会变成“非 nil 接口包着 nil 指针”，
	// 服务里的 cache == nil 判断会失效
	var feedCache feed.CacheClient
	if deps.Redis != nil {
		feedCache = deps.Redis
	}
	feedService := feed.NewFeedService(videoRepo, accountRepo, likeRepo, socialRepo, feedCache, cfg.Storage.BaseURL)

	//初始化视频服务（传入时间线服务）
	videoService := video.NewVideoService(videoRepo, accountRepo, uploadService, cfg.Storage.BaseURL, feedService)
	// 播放计数按观众去重，多实例之间共用 Redis 里的记录
	videoService.SetViewDeduper(video.NewRedisViewDeduper(deps.Redis))
	videoHandler := video.NewVideoHandler(videoService)
	logger.Printf("Video module initialized")

	//初始化私信仓库（供评论模块生成视频消息）
	messageRepo := message.NewMessageRepository(deps.DB)

	//初始化评论模块
	commentRepo := comment.NewCommentRepository(deps.DB)
	commentService := comment.NewCommentService(commentRepo, accountRepo, videoRepo)
	commentService.SetMessageRepository(messageRepo)
	commentHandler := comment.NewCommentHandler(commentService)
	logger.Printf("Comment module initialized")

	//初始化点赞模块（完整）
	likeService := like.NewLikeService(likeRepo, videoRepo, deps.Redis)
	likeHandler := like.NewLikeHandler(likeService)
	logger.Printf("Like module initialized")

	//初始化社交模块（关注功能）
	socialService := social.NewSocialService(socialRepo, accountRepo, deps.Redis)
	socialService.SetProfileStats(videoRepo)
	socialHandler := social.NewSocialHandler(socialService)
	logger.Printf("Social module initialized")

	//初始化SSE Hub（实时通知）
	sseHub := sse.NewHub()
	a.sseHub = sseHub
	go sseHub.Run()
	commentService.SetHub(sseHub)
	logger.Printf("SSE Hub initialized")

	//初始化消息模块
	messageService := message.NewMessageService(messageRepo, accountRepo, sseHub)
	messageHandler := message.NewMessageHandler(messageService)
	logger.Printf("Message module initialized")

	//初始化搜索模块
	searchRepo := search.NewSearchRepository(deps.DB)
	searchService := search.NewSearchService(searchRepo, deps.ES)
	searchHandler := search.NewSearchHandler(searchService)
	logger.Printf("Search module initialized")

	//初始化内容审核模块（机器审核 + 人工处置 + 举报风控闭环）
	moderationRepo := moderation.NewRepository(deps.DB)
	moderationService := moderation.NewService(moderationRepo, cfg.Moderation.Enabled, cfg.Moderation.SensitiveWords)
	moderationHandler := moderation.NewHandler(moderationService)
	videoService.SetModerationAuditor(moderationService)
	commentService.SetModerationAuditor(moderationService)
	logger.Printf("Moderation module initialized")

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
	if deps.AI != nil {
		aiMetaRepo = videoai.NewRepository(deps.DB)

		// 向量索引：默认进程内实现；配置 elasticsearch 时切换为 dense_vector kNN，
		// 连接失败自动回退本地索引，避免检索不可用。
		vectorIndex = vectorindex.NewLocal()
		backend := "local"
		switch strings.ToLower(strings.TrimSpace(cfg.AI.VectorBackend)) {
		case "elasticsearch", "es":
			esIndex, err := vectorindex.NewESIndex(cfg.Elasticsearch, cfg.AI.VectorIndex)
			if err != nil {
				logger.Printf("Warning: elasticsearch vector index unavailable, falling back to local: %v", err)
			} else {
				vectorIndex = esIndex
				backend = "elasticsearch:" + esIndex.IndexName()
			}
		}
		// 启动预热：只加载当前 embedding 模型的向量，旧模型向量不参与检索
		if embeddings, err := aiMetaRepo.LoadEmbeddingsForModel(a.ctx, cfg.AI.EmbedModel); err != nil {
			logger.Printf("Warning: failed to load video embeddings: %v", err)
		} else {
			if batch, ok := vectorIndex.(vectorindex.BatchIndexer); ok {
				if err := batch.UpsertBatch(a.ctx, embeddings); err != nil {
					logger.Printf("Warning: failed to warm vector index: %v", err)
				}
			} else {
				for videoID, vector := range embeddings {
					_ = vectorIndex.Upsert(a.ctx, videoID, vector)
				}
			}
			logger.Printf("Loaded %d video embeddings into vector index (model=%s, backend=%s)", len(embeddings), cfg.AI.EmbedModel, backend)
		}

		aiAnalyzer = videoai.NewAnalyzer(deps.AI, videoRepo, aiMetaRepo, cfg.Storage.UploadDir, cfg.AI.VLModel)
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
		hybridSearcher = videoai.NewHybridSearcher(deps.AI, deps.ES, vectorIndex)
		hybridSearcher.SetTuning(cfg.AI.RetrievalRRFK, cfg.AI.RetrievalKeywordWeight, cfg.AI.RetrievalVectorWeight)
		hybridSearcher.SetCacheTTL(time.Duration(cfg.AI.RetrievalCacheSeconds) * time.Second)
		hybridSearcher.SetSynonyms(config.ParseSynonyms(cfg.AI.RetrievalSynonyms))
		// embedding 版本维护：后台回填旧向量、管理端查看进度
		embeddingMaintainer = videoai.NewEmbeddingMaintainer(deps.AI, aiMetaRepo, vectorIndex, cfg.AI.EmbedModel)
		chatService := aichat.NewService(deps.AI, hybridSearcher, videoRepo, aiMetaRepo, cfg.AI.ChatModel)
		chatService.SetConversationRepo(aichat.NewConversationRepository(deps.DB))
		chatService.SetIntentLLM(deps.AI, cfg.AI.ChatModel)
		chatHandler = aichat.NewHandler(chatService)
		createHandler = aicreate.NewHandler(aicreate.NewService(deps.AI, videoRepo, commentRepo, aiMetaRepo, cfg.AI.ChatModel))

		// 兴趣画像：事件采集与清空接口；重排默认关闭，只有显式配置才注入 feed
		profileService := aiprofile.NewService(aiprofile.NewRepository(deps.DB), videoRepo, deps.Redis)
		profileService.SetMetrics(deps.AIMetrics)
		profileService.SetActionWeights(cfg.AI.ProfileActionWeights)
		if deps.AI != nil {
			profileService.SetSummaryGenerator(deps.AI, cfg.AI.ChatModel)
			profileService.SetEmbedder(deps.AI)
		}
		// 事件未显式上报分组时，按 feed 实验分桶自动补齐，保证分组报表可用
		profileService.SetVariantResolver(feedService.ExperimentVariant)
		profileHandler = aiprofile.NewHandler(profileService)

		// 维度推荐：固定一级维度 + 内容池。视频分析完成即增量入池，
		// 首页按用户维度权重从对应池子取候选；Redis 不可用时退化为进程内池。
		// 维度体系优先从 ai.taxonomy_file 加载 YAML/JSON，加载失败回退内置 50+ 维度。
		dimTaxonomy := dimension.FromConfig(cfg.AI.TaxonomyFile, nil)
		if cfg.AI.TaxonomyFile != "" {
			logger.Printf("Dimension taxonomy loaded from %s (%d dimensions)", cfg.AI.TaxonomyFile, len(dimTaxonomy.All()))
		} else {
			logger.Printf("Dimension taxonomy: built-in %d dimensions", len(dimTaxonomy.All()))
		}
		var dimPool dimensionpool.Pool
		if deps.Redis != nil {
			dimPool = dimensionpool.NewRedisPool(deps.Redis)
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
			count, err := dimRebuilder.Rebuild(a.ctx, 500)
			if err != nil {
				logger.Printf("Warning: dimension pool rebuild failed: %v", err)
				return
			}
			logger.Printf("Dimension pool ready: rebuilt %d videos", count)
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
			rankService := airank.NewService(deps.AI, profileService, cfg.AI.ChatModel, timeout)
			rankService.SetMaxCandidates(topN)
			rankService.SetMetrics(deps.AIMetrics)
			feedService.SetReranker(rankService)
			feedService.SetSemanticRecaller(videoai.NewProfileSemanticRecaller(profileService, vectorIndex))
			feedService.SetDimensionRecaller(dimRecaller)
			feedService.SetRerankTuning(topN, cfg.AI.RerankDiversityWindow, cfg.AI.RerankExplorePosition)
			percent := cfg.AI.RerankExperimentPercent
			if percent <= 0 {
				percent = 100
			}
			feedService.SetExperiment(experiment.NewPercentSplit("rerank", percent))
			logger.Printf("AI rerank enabled: feed top %d, timeout %s, diversity %d, explore %d, experiment %d%%",
				topN, timeout, cfg.AI.RerankDiversityWindow, cfg.AI.RerankExplorePosition, percent)
		} else {
			logger.Printf("AI rerank disabled by config")
		}

		logger.Printf("AI content analysis module initialized, waiting for message queue")
		logger.Printf("AI chat module initialized")
		logger.Printf("AI creator module initialized")
	}

	// 治理信息固化在进程内，便于管理端直接核对线上开关与硬约束
	metricsHandler = aimetrics.NewHandler(deps.AIMetrics, aimetrics.Governance{
		Provider:                cfg.AI.Provider,
		ChatModel:               cfg.AI.ChatModel,
		MaxRetries:              cfg.AI.MaxRetries,
		MaxConcurrent:           cfg.AI.MaxConcurrent,
		ChatTimeoutMS:           cfg.AI.TimeoutSeconds * 1000,
		StreamTimeoutMS:         cfg.AI.StreamTimeoutSeconds * 1000,
		AnalysisTimeoutMS:       analysisTimeout * 1000,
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
	feedService.SetSearchEngine(deps.ES)
	videoService.SetSearchIndexer(deps.ES)
	// 公开视频增减后让 feed 缓存立即失效
	videoService.SetFeedInvalidator(feedService)

	// AI 结果回流：标签回写视频主表与 ES、质量分作为 feed 降权因子
	// 两者都只在 AI 模块启用时接线；ES 未启用时 IndexVideo 内部直接返回 nil
	if aiAnalyzer != nil {
		aiAnalyzer.SetTagSyncer(video.NewAITagSyncer(videoRepo, deps.ES))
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
		logger.Printf("Media processor initialized")
	} else {
		logger.Printf("Media processor disabled by config")
	}

	//初始化商城模块
	mallRepo := mall.NewRepository(deps.DB)
	mallService := mall.NewService(mallRepo, deps.Redis)
	mallHandler := mall.NewHandler(mallService)
	logger.Printf("Mall module initialized")

	//初始化小游戏模块
	gameRepo := game.NewGameRepository(deps.DB)
	gameUploadService := game.NewUploadService(gameRepo, cfg.Storage.UploadDir, cfg.Storage.BaseURL)
	gameService := game.NewGameService(gameRepo, accountRepo, deps.Redis, gameUploadService, cfg.Storage.BaseURL)
	gameHandler := game.NewHandler(gameService)
	if err := gameService.EnsureBuiltinSnake(a.ctx); err != nil {
		logger.Printf("Warning: failed to seed builtin snake game: %v", err)
	}
	logger.Printf("Game module initialized")

	//超时关单后台补偿：每分钟扫描超时未支付订单并回补库存
	go func() {
		ticker := time.NewTicker(1 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-a.ctx.Done():
				return
			case <-ticker.C:
			}
			before := time.Now().Add(-15 * time.Minute)
			closed, err := mallService.CloseTimeoutOrders(a.ctx, before, 200)
			if err != nil {
				logger.Printf("Mall timeout close error: %v", err)
			} else if closed > 0 {
				logger.Printf("Mall timeout close: %d orders closed", closed)
			}
		}
	}()

	//初始化MQ模块
	var likeMQ *mqlike.LikeMQ
	var commentMQ *mqcomment.CommentMQ
	var popularityMQ *mqpopularity.PopularityMQ
	var aiAnalyzeMQ *mqai.AIAnalyzeMQ
	var err error
	if deps.MQ != nil {
		// 队列积压进入 /metrics：采集时实时查询，包括死信队列，便于告警
		for _, queue := range []string{
			mqlike.LikeQueue, mqcomment.CommentQueue, mqpopularity.PopularityQueue,
			mqai.AnalyzeQueue, mqai.DeadLetterQueue,
			rabbitmq.DeadLetterQueue(mqlike.LikeQueue), rabbitmq.DeadLetterQueue(mqcomment.CommentQueue), rabbitmq.DeadLetterQueue(mqpopularity.PopularityQueue),
		} {
			metrics.QueueDepth(queue, func() int {
				depth, err := deps.MQ.QueueDepth(queue)
				if err != nil {
					return 0
				}
				return depth
			})
		}
		likeMQ, err = mqlike.NewLikeMQ(deps.MQ)
		if err != nil {
			logger.Printf("Warning: Failed to initialize LikeMQ: %v", err)
		}

		commentMQ, err = mqcomment.NewCommentMQ(deps.MQ)
		if err != nil {
			logger.Printf("Warning: Failed to initialize CommentMQ: %v", err)
		}

		popularityMQ, err = mqpopularity.NewPopularityMQ(deps.MQ)
		if err != nil {
			logger.Printf("Warning: Failed to initialize PopularityMQ: %v", err)
		}

		if aiSubmitter != nil {
			aiAnalyzeMQ, err = mqai.NewAIAnalyzeMQ(deps.MQ)
			if err != nil {
				logger.Printf("Warning: Failed to initialize AIAnalyzeMQ: %v", err)
			}
		}

		logger.Printf("Message queues initialized")

		// 点赞 Handler 注入 MQ 发布器，写操作异步解耦；MQ 不可用时自动回退同步
		if likeMQ != nil {
			likeService.SetPublisher(likeMQ)
		}

		// 评论 Handler 注入 MQ 发布器，评论写入异步通知
		if commentMQ != nil {
			commentService.SetPublisher(commentMQ)
		}

		// 启动 Worker。它们跟随 appCtx 退出：收到信号后消费者停止拉取新消息
		ctx := a.ctx

		// Like Worker
		if likeMQ != nil {
			likeWorker := worker.NewLikeWorker(likeService, likeMQ)
			go likeWorker.Run(ctx)
			logger.Printf("LikeWorker started")
		}

		// Comment Worker
		if commentMQ != nil {
			commentWorker := worker.NewCommentWorker(sseHub, commentMQ, worker.NewRepoCommentTargets(videoRepo, commentRepo))
			go commentWorker.Run(ctx)
			logger.Printf("CommentWorker started")
		}

		// Popularity Worker
		if popularityMQ != nil {
			videoService.SetPopularityPublisher(popularityMQ)
			popularityWorker := worker.NewPopularityWorker(deps.Redis, popularityMQ)
			go popularityWorker.Run(ctx)
			logger.Printf("PopularityWorker started")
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
					time.Duration(analysisTimeout)*time.Second,
				)
				aiWorker.SetMetrics(deps.AIMetrics)
				go aiWorker.Run(ctx)
				logger.Printf("AIAnalyzeWorker started (timeout=%ds, max_attempts=%d)",
					analysisTimeout, worker.MaxAnalyzeAttempts)
			}
		}
	}

	// 初始化Feed Handler
	feedHandler := feed.NewFeedHandler(feedService)
	logger.Printf("Feed module initialized")

	// 不用 gin.Default()：它自带文本格式的访问日志和 panic 恢复，这里换成结构化日志、指标和恢复。
	// release / debug 模式由调用方（cmd/main.go）决定，测试里用 gin.TestMode。
	r := gin.New()
	// 全局中间件，按执行顺序排列：
	// trace_id 贯穿（后面的访问日志要带它）；访问日志与指标；panic 恢复；
	// 安全响应头；跨域（必须全局注册，预检请求不对应任何路由）；请求体默认上限 1MB，上传路由单独放宽；
	// 响应里的敏感信息脱敏
	r.Use(middleware.TraceIDMiddleware())
	r.Use(middleware.RequestLogger())
	r.Use(metrics.Middleware())
	r.Use(metrics.Recovery())
	r.Use(middleware.SecureHeaders())
	r.Use(middleware.CORS(cfg.CORS.AllowOrigins))
	r.Use(middleware.LimitBody(defaultBodyLimit))
	r.Use(middleware.DesensitizeMiddleware())

	// 探针不经过业务路由，也不鉴权：编排系统直接探测。没配置的依赖按“正常”处理
	a.Health = health.NewHandler(
		health.CheckerFunc{CheckerName: "mysql", Fn: func(ctx context.Context) error { return deps.DB.WithContext(ctx).Raw("SELECT 1").Scan(new(int)).Error }},
		health.CheckerFunc{CheckerName: "redis", Fn: func(ctx context.Context) error {
			if deps.Redis == nil {
				return nil
			}
			return deps.Redis.Ping(ctx)
		}},
		health.CheckerFunc{CheckerName: "rabbitmq", OptionalDep: true, Fn: func(ctx context.Context) error {
			if deps.MQ == nil {
				return nil
			}
			return deps.MQ.Ping()
		}},
	)
	a.Health.Register(r)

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

	a.Engine = r
	return a, nil
}

// Shutdown 停止所有后台任务：消息消费者、SSE 推送、定时补偿。可重复调用。
func (a *App) Shutdown() {
	a.cancel()
	if a.sseHub != nil {
		a.sseHub.Stop()
	}
}
