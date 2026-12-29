package router

import (
	"context"
	"time"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/aichat"
	"feedsystem_video_go/internal/aicreate"
	"feedsystem_video_go/internal/aimetrics"
	"feedsystem_video_go/internal/aiprofile"
	"feedsystem_video_go/internal/apierror"
	"feedsystem_video_go/internal/comment"
	"feedsystem_video_go/internal/feed"
	"feedsystem_video_go/internal/game"
	"feedsystem_video_go/internal/like"
	"feedsystem_video_go/internal/mall"
	"feedsystem_video_go/internal/message"
	"feedsystem_video_go/internal/middleware"
	"feedsystem_video_go/internal/moderation"
	"feedsystem_video_go/internal/search"
	"feedsystem_video_go/internal/social"
	"feedsystem_video_go/internal/sse"
	"feedsystem_video_go/internal/video"
	"feedsystem_video_go/internal/videoai"
	"feedsystem_video_go/internal/videoai/vectorindex"

	"github.com/gin-gonic/gin"
)

type Router struct {
	tokenStore        middleware.TokenStore
	accountHandler    *account.AccountHandler
	videoHandler      *video.VideoHandler
	likeHandler       *like.LikeHandler
	commentHandler    *comment.CommentHandler
	feedHandler       *feed.FeedHandler
	socialHandler     *social.SocialHandler
	messageHandler    *message.MessageHandler
	searchHandler     *search.SearchHandler
	mallHandler       *mall.Handler
	sseHub            *sse.Hub
	gameHandler       *game.Handler
	moderationHandler *moderation.Handler
	aiHandler         *videoai.Handler
	chatHandler       *aichat.Handler
	createHandler     *aicreate.Handler
	profileHandler    *aiprofile.Handler
	metricsHandler    *aimetrics.Handler
	analyzeMQ         analyzeAdminMQ  // 可选：AI 分析死信重放
	embeddingAdmin    embeddingsAdmin // 可选：embedding 版本管理
	rerankAdmin       rerankAdmin     // 可选：重排运行期开关
	experimentAdmin   experimentAdmin // 可选：在线实验查询
	dimensionAdmin    dimensionAdmin  // 可选：维度池运维
}

// rerankAdmin 是重排开关在 admin 接口中用到的最小能力集合；由 feed.FeedService 实现。
type rerankAdmin interface {
	SetRerankEnabled(enabled bool)
	RerankEnabled() bool
}

// SetRerankAdmin 注入重排运行期开关；未注入时不注册回滚路由。
func (r *Router) SetRerankAdmin(admin rerankAdmin) {
	r.rerankAdmin = admin
}

// experimentAdmin 是实验配置查询在 admin 接口中用到的最小能力集合；由 feed.FeedService 实现。
type experimentAdmin interface {
	ExperimentName() string
	ExperimentPercent() int
	ExperimentVariant(accountID uint) string
}

// SetExperimentAdmin 注入实验查询能力；未注入时不注册实验查询路由。
func (r *Router) SetExperimentAdmin(admin experimentAdmin) {
	r.experimentAdmin = admin
}

// dimensionAdmin 是维度池运维在 admin 接口中用到的能力集合；由 dimensionpool.Admin 实现。
type dimensionAdmin interface {
	Stats(ctx context.Context) (map[string]int, error)
	Rebuild(ctx context.Context, limit int) (int, error)
	Trim(ctx context.Context, keep int) error
}

// SetDimensionAdmin 注入维度池运维能力；未注入时不注册维度池路由。
func (r *Router) SetDimensionAdmin(admin dimensionAdmin) {
	r.dimensionAdmin = admin
}

// embeddingsAdmin 是 embedding 版本管理在 admin 接口中用到的最小能力集合。
// 由 videoai.EmbeddingMaintainer 实现；未注入时相关路由自动跳过。
type embeddingsAdmin interface {
	Stats(ctx context.Context) (videoai.EmbeddingStats, error)
	Rebuild(ctx context.Context, limit int) (videoai.ReembedResult, error)
	Reload(ctx context.Context) (int, error)
	Health(ctx context.Context) (vectorindex.Health, error)
}

// SetEmbeddingsAdmin 注入 embedding 维护器；Router 不直接依赖其具体实现。
func (r *Router) SetEmbeddingsAdmin(admin embeddingsAdmin) {
	r.embeddingAdmin = admin
}

// analyzeAdminMQ 是 AI 分析 MQ 在 admin 接口中用到的最小能力集合。
// 由 mqai.AIAnalyzeMQ 实现；注入失败时所有 admin 路由自动跳过。
type analyzeAdminMQ interface {
	DeadLetterDepth() int
	ReplayDeadLetter(count int) (int, error)
}

// SetAnalyzeMQ 在 Router 构造后注入 AI 分析 MQ；Router 不直接依赖 mqai 包。
func (r *Router) SetAnalyzeMQ(mq analyzeAdminMQ) {
	r.analyzeMQ = mq
}

func NewRouter(
	accountHandler *account.AccountHandler,
	videoHandler *video.VideoHandler,
	likeHandler *like.LikeHandler,
	commentHandler *comment.CommentHandler,
	feedHandler *feed.FeedHandler,
	socialHandler *social.SocialHandler,
	messageHandler *message.MessageHandler,
	searchHandler *search.SearchHandler,
	mallHandler *mall.Handler,
	sseHub *sse.Hub,
	gameHandler *game.Handler,
	moderationHandler *moderation.Handler,
	aiHandler *videoai.Handler,
	chatHandler *aichat.Handler,
	createHandler *aicreate.Handler,
	profileHandler *aiprofile.Handler,
	metricsHandler *aimetrics.Handler,
) *Router {
	return &Router{
		accountHandler:    accountHandler,
		videoHandler:      videoHandler,
		likeHandler:       likeHandler,
		commentHandler:    commentHandler,
		feedHandler:       feedHandler,
		socialHandler:     socialHandler,
		messageHandler:    messageHandler,
		searchHandler:     searchHandler,
		mallHandler:       mallHandler,
		sseHub:            sseHub,
		gameHandler:       gameHandler,
		moderationHandler: moderationHandler,
		aiHandler:         aiHandler,
		chatHandler:       chatHandler,
		createHandler:     createHandler,
		profileHandler:    profileHandler,
		metricsHandler:    metricsHandler,
	}
}

// SetTokenStore 注入“当前有效 access token”的来源；注入后登出、改密码、刷新过的旧 token 立刻失效。
func (r *Router) SetTokenStore(store middleware.TokenStore) {
	r.tokenStore = store
}

// 每个路由的限流与请求体上限。计数在进程内存里，按实例独立。
const (
	authRequestLimit    = 20 // 登录、注册：每个 IP 每分钟
	refreshRequestLimit = 60 // 刷新 token：每个 IP 每分钟
	writeRequestLimit   = 60 // 评论、私信：每个账号每分钟
	likeRequestLimit    = 120
	uploadRequestLimit  = 30 // 视频上传：每个账号每小时
	gameUploadLimit     = 20 // 小游戏上传：每个账号每小时

	avatarBodyLimit = 6 << 20   // 头像 5MB 加上表单开销
	videoBodyLimit  = 212 << 20 // 视频 200MB 加封面 10MB 和表单开销
	gameBodyLimit   = 26 << 20  // 游戏包 20MB 加图标 5MB 和表单开销
)

func (r *Router) RegisterRoutes(engine *gin.Engine) {
	// 跨域、安全响应头和请求体默认上限由 main.go 注册为全局中间件
	api := engine.Group("/api/v1")
	api.Use(middleware.AuthMiddleware(r.tokenStore))

	account := api.Group("/account")
	{
		// 登录和注册按 IP 限流；按账号的失败锁定在 AccountService 里
		account.POST("/register", middleware.RateLimitMiddleware(authRequestLimit, time.Minute), r.accountHandler.CreateAccount)
		account.POST("/login", middleware.RateLimitMiddleware(authRequestLimit, time.Minute), r.accountHandler.Login)
		account.POST("/refresh", middleware.RateLimitMiddleware(refreshRequestLimit, time.Minute), r.accountHandler.Refresh)
		account.GET("/search", r.accountHandler.SearchUsers)

		account.Use(middleware.RequireAuth())
		{
			account.GET("/:id", r.accountHandler.FindByID)
			account.PUT("/rename", r.accountHandler.Rename)
			account.PUT("/password", r.accountHandler.ChangePassword)
			account.PUT("/profile", r.accountHandler.UpdateProfile)
			account.POST("/logout", r.accountHandler.Logout)
			account.POST("/avatar", middleware.LimitBody(avatarBodyLimit), r.accountHandler.UploadAvatar)
		}
	}

	video := api.Group("/video")
	{
		video.GET("/:id", r.videoHandler.GetVideo)
		video.GET("/user/:account_id", r.videoHandler.ListVideos)
		video.POST("/:id/view", r.videoHandler.ReportView)
		// AI 关闭时不注册相似视频，避免暴露无数据支撑的接口
		if r.aiHandler != nil {
			video.GET("/:id/similar", r.aiHandler.SimilarVideos)
		}

		video.Use(middleware.RequireAuth())
		{
			video.POST("/upload", middleware.LimitBody(videoBodyLimit), middleware.AccountRateLimitMiddleware(uploadRequestLimit, time.Hour), r.videoHandler.UploadVideo)
			video.PATCH("/:id/visibility", r.videoHandler.UpdateVisibility)
			video.DELETE("/:id", r.videoHandler.DeleteVideo)
		}
	}

	like := api.Group("/like")
	like.Use(middleware.RequireAuth(), middleware.AccountRateLimitMiddleware(likeRequestLimit, time.Minute))
	{
		like.POST("/:video_id", r.likeHandler.LikeVideo)
		like.DELETE("/:video_id", r.likeHandler.UnlikeVideo)
		like.GET("/:video_id", r.likeHandler.GetLikeStatus)
		like.GET("/list", r.likeHandler.ListLikes)
	}

	comment := api.Group("/comment")
	{
		comment.GET("/:video_id/list", r.commentHandler.ListComments)

		comment.Use(middleware.RequireAuth())
		{
			comment.POST("/:video_id", middleware.AccountRateLimitMiddleware(writeRequestLimit, time.Minute), r.commentHandler.CreateComment)
		}
	}
	commentDelete := api.Group("/comment")
	commentDelete.Use(middleware.RequireAuth())
	{
		commentDelete.DELETE("/:comment_id", r.commentHandler.DeleteComment)
	}

	// 前端请求的是 /feed（不带斜杠）：gin 对 /feed 只注册 "/" 会返回 301 跳转，两个路径都直接注册
	api.GET("/feed", r.feedHandler.GetFeed)
	api.GET("/feed/", r.feedHandler.GetFeed)
	feed := api.Group("/feed")
	{
		feed.GET("/hot", r.feedHandler.GetHotFeed)
		feed.GET("/tag/:tag", r.feedHandler.GetTagFeed)
		feed.GET("/search", r.feedHandler.SearchFeed)

		feed.Use(middleware.RequireAuth())
		{
			feed.GET("/following", r.feedHandler.GetFollowingFeed)
		}
	}

	social := api.Group("/social")
	{
		social.GET("/profile/:account_id", r.socialHandler.GetProfile)
		social.GET("/followers/:target_id", r.socialHandler.GetFollowers)
		social.GET("/following/:account_id", r.socialHandler.GetFollowing)

		social.Use(middleware.RequireAuth())
		{
			social.POST("/follow/:target_id", r.socialHandler.Follow)
			social.DELETE("/unfollow/:target_id", r.socialHandler.Unfollow)
			social.GET("/friends/search", r.socialHandler.SearchFriends)
		}
	}

	message := api.Group("/message")
	message.Use(middleware.RequireAuth())
	{
		message.POST("/send", middleware.AccountRateLimitMiddleware(writeRequestLimit, time.Minute), r.messageHandler.SendMessage)
		message.GET("/conversations", r.messageHandler.GetConversations)
		message.GET("/video", r.messageHandler.GetVideoMessages)
		message.PUT("/video/:id/read", r.messageHandler.MarkVideoMessageAsRead)
		message.GET("/:other_id", r.messageHandler.GetMessages)
	}

	search := api.Group("/search")
	{
		search.GET("/hot", r.searchHandler.GetHotSearches)
		search.GET("/suggest", r.searchHandler.Suggest)

		search.Use(middleware.RequireAuth())
		{
			search.POST("/record", r.searchHandler.RecordSearch)
			search.GET("/history", r.searchHandler.GetSearchHistory)
			search.DELETE("/history", r.searchHandler.ClearSearchHistory)
		}
	}

	mallGroup := api.Group("/mall")
	{
		mallGroup.GET("/products", r.mallHandler.ListOnSale)
		mallGroup.GET("/products/:product_id", r.mallHandler.GetProduct)

		mallGroup.Use(middleware.RequireAuth())
		{
			mallGroup.POST("/products", r.mallHandler.CreateProduct)
			mallGroup.PUT("/products/:product_id", r.mallHandler.UpdateProduct)
			mallGroup.GET("/my/products", r.mallHandler.ListMyProducts)

			mallGroup.POST("/orders", r.mallHandler.CreateOrder)
			mallGroup.GET("/my/orders", r.mallHandler.ListBuyerOrders)
			mallGroup.GET("/sales/orders", r.mallHandler.ListSellerOrders)
			mallGroup.GET("/orders/:order_id", r.mallHandler.GetOrder)
			mallGroup.POST("/orders/:order_id/pay", r.mallHandler.PayOrder)
			mallGroup.POST("/orders/:order_id/cancel", r.mallHandler.CancelOrder)
			// 手动触发超时关单会改订单状态和库存，只允许管理员；平时由后台任务每分钟自动执行
			mallGroup.POST("/close-timeout-orders", middleware.RequireAdmin(), r.mallHandler.TimeoutClose)
		}
	}

	gameGroup := api.Group("/game")
	{
		gameGroup.GET("/list", r.gameHandler.ListGames)
		gameGroup.GET("/:id", r.gameHandler.GetGame)
		gameGroup.GET("/:id/leaderboard", r.gameHandler.GetLeaderboard)

		gameGroup.Use(middleware.RequireAuth())
		{
			gameGroup.POST("/upload", middleware.LimitBody(gameBodyLimit), middleware.AccountRateLimitMiddleware(gameUploadLimit, time.Hour), r.gameHandler.UploadGame)
			gameGroup.GET("/my/list", r.gameHandler.ListMyGames)
			gameGroup.POST("/:id/play", r.gameHandler.ReportPlay)
			gameGroup.POST("/:id/score", r.gameHandler.SubmitScore)
			gameGroup.DELETE("/:id", r.gameHandler.DeleteGame)
		}
	}

	moderation := api.Group("/moderation")
	moderation.Use(middleware.RequireAuth())
	{
		moderation.POST("/reports", r.moderationHandler.SubmitReport)
	}

	moderationAdmin := api.Group("/moderation/admin")
	moderationAdmin.Use(middleware.RequireAuth())
	moderationAdmin.Use(middleware.RequireAdmin())
	{
		moderationAdmin.GET("/reports", r.moderationHandler.ListReports)
		moderationAdmin.PUT("/reports/:id/review", r.moderationHandler.ReviewReport)
		moderationAdmin.GET("/records", r.moderationHandler.ListRecords)
		moderationAdmin.GET("/stats", r.moderationHandler.Stats)
	}

	api.GET("/sse", r.sseHub.ServeSSE)

	// AI 内容分析运维接口：AI 关闭时不注册任何路由
	if r.aiHandler != nil {
		aiAdmin := api.Group("/ai/admin")
		aiAdmin.Use(middleware.RequireAuth())
		aiAdmin.Use(middleware.RequireAdmin())
		{
			aiAdmin.POST("/analyze/:video_id", r.aiHandler.AnalyzeVideo)
			aiAdmin.GET("/videos/:video_id", r.aiHandler.GetVideoMeta)
			if r.metricsHandler != nil {
				aiAdmin.GET("/metrics", r.metricsHandler.Metrics)
				aiAdmin.GET("/metrics/prometheus", r.metricsHandler.Prometheus)
			}
			if r.profileHandler != nil {
				aiAdmin.GET("/profile/stats", r.profileHandler.Stats)
				aiAdmin.GET("/profile/export", r.profileHandler.Export)
				aiAdmin.GET("/profile/variants", r.profileHandler.VariantStats)
				aiAdmin.GET("/profile/:account_id", r.profileHandler.AdminProfile)
				aiAdmin.POST("/profile/:account_id/rebuild", r.profileHandler.RebuildProfile)
			}
			if r.experimentAdmin != nil {
				aiAdmin.GET("/experiment", func(c *gin.Context) {
					c.JSON(200, gin.H{
						"name":    r.experimentAdmin.ExperimentName(),
						"percent": r.experimentAdmin.ExperimentPercent(),
					})
				})
				aiAdmin.GET("/experiment/variant", func(c *gin.Context) {
					accountID, ok := middleware.IDQuery(c, "account_id")
					if !ok {
						return
					}
					variant := r.experimentAdmin.ExperimentVariant(accountID)
					c.JSON(200, gin.H{"account_id": accountID, "variant": variant})
				})
			}
			if r.rerankAdmin != nil {
				aiAdmin.GET("/rerank", func(c *gin.Context) {
					c.JSON(200, gin.H{"enabled": r.rerankAdmin.RerankEnabled()})
				})
				aiAdmin.POST("/rerank", func(c *gin.Context) {
					var req struct {
						Enabled *bool `json:"enabled" binding:"required"`
					}
					if !middleware.BindJSON(c, &req) {
						return
					}
					r.rerankAdmin.SetRerankEnabled(*req.Enabled)
					c.JSON(200, gin.H{"enabled": r.rerankAdmin.RerankEnabled()})
				})
			}
			if r.dimensionAdmin != nil {
				aiAdmin.GET("/dimensions", func(c *gin.Context) {
					stats, err := r.dimensionAdmin.Stats(c.Request.Context())
					if err != nil {
						apierror.AbortWithError(c, err)
						return
					}
					c.JSON(200, gin.H{"sizes": stats})
				})
				aiAdmin.POST("/dimensions/rebuild", func(c *gin.Context) {
					var req struct {
						Limit int `json:"limit" binding:"gte=0"`
					}
					if !middleware.BindJSON(c, &req) {
						return
					}
					count, err := r.dimensionAdmin.Rebuild(c.Request.Context(), req.Limit)
					if err != nil {
						apierror.AbortWithError(c, err)
						return
					}
					c.JSON(200, gin.H{"indexed": count})
				})
				aiAdmin.POST("/dimensions/trim", func(c *gin.Context) {
					var req struct {
						Keep int `json:"keep" binding:"gte=0"`
					}
					if !middleware.BindJSON(c, &req) {
						return
					}
					if req.Keep <= 0 {
						req.Keep = 500
					}
					if err := r.dimensionAdmin.Trim(c.Request.Context(), req.Keep); err != nil {
						apierror.AbortWithError(c, err)
						return
					}
					c.JSON(200, gin.H{"keep": req.Keep})
				})
			}
			if r.embeddingAdmin != nil {
				aiAdmin.GET("/embeddings/health", func(c *gin.Context) {
					health, err := r.embeddingAdmin.Health(c.Request.Context())
					if err != nil {
						apierror.AbortWithError(c, err)
						return
					}
					c.JSON(200, health)
				})
				aiAdmin.GET("/embeddings/stats", func(c *gin.Context) {
					stats, err := r.embeddingAdmin.Stats(c.Request.Context())
					if err != nil {
						apierror.AbortWithError(c, err)
						return
					}
					c.JSON(200, stats)
				})
				aiAdmin.POST("/embeddings/reload", func(c *gin.Context) {
					count, err := r.embeddingAdmin.Reload(c.Request.Context())
					if err != nil {
						apierror.AbortWithError(c, err)
						return
					}
					c.JSON(200, gin.H{"loaded": count})
				})
				aiAdmin.POST("/embeddings/rebuild", func(c *gin.Context) {
					limit := middleware.IntQuery(c, "limit", 100)
					result, err := r.embeddingAdmin.Rebuild(c.Request.Context(), limit)
					if err != nil {
						apierror.AbortWithError(c, err)
						return
					}
					c.JSON(200, result)
				})
			}
			if r.analyzeMQ != nil {
				aiAdmin.GET("/analyze/dlq", func(c *gin.Context) {
					depth := r.analyzeMQ.DeadLetterDepth()
					c.JSON(200, gin.H{"queue": "ai_analyze_dlq", "depth": depth})
				})
				aiAdmin.POST("/analyze/dlq/replay", func(c *gin.Context) {
					count := middleware.IntQuery(c, "count", 1)
					replayed, err := r.analyzeMQ.ReplayDeadLetter(count)
					if err != nil {
						apierror.AbortWithError(c, err)
						return
					}
					c.JSON(200, gin.H{"replayed": replayed, "count_param": count})
				})
			}
		}
	}

	// 对话式检索：AI 关闭时不注册接口，前端会收到 404 并降级到普通搜索
	if r.chatHandler != nil {
		aiChat := api.Group("/ai/chat")
		aiChat.Use(middleware.RequireAuth())
		{
			aiChat.POST("/stream", middleware.AccountRateLimitMiddleware(30, time.Minute), r.chatHandler.Stream)
			aiChat.GET("/conversations", r.chatHandler.ListConversations)
			aiChat.GET("/conversations/:id/messages", r.chatHandler.ListMessages)
			aiChat.DELETE("/conversations/:id", r.chatHandler.DeleteConversation)
		}
	}

	// AI 创作辅助：只返回草稿，发布仍走上传与评论原接口
	if r.createHandler != nil {
		aiWrite := api.Group("/ai")
		aiWrite.Use(middleware.RequireAuth())
		{
			aiWrite.POST("/draft", middleware.AccountRateLimitMiddleware(30, time.Minute), r.createHandler.SuggestDraft)
			aiWrite.POST("/videos/:id/draft", middleware.AccountRateLimitMiddleware(30, time.Minute), r.createHandler.VideoDraft)
			aiWrite.POST("/comments/:comment_id/reply", middleware.AccountRateLimitMiddleware(30, time.Minute), r.createHandler.CommentReply)
		}
	}

	// 兴趣画像：AI 关闭时不注册，避免前端上报无落点的行为事件
	if r.profileHandler != nil {
		aiProfile := api.Group("/ai/profile")
		aiProfile.Use(middleware.RequireAuth())
		{
			aiProfile.POST("/events", middleware.AccountRateLimitMiddleware(120, time.Minute), r.profileHandler.RecordEvents)
			aiProfile.GET("", r.profileHandler.Get)
			aiProfile.DELETE("", r.profileHandler.Clear)
		}
	}
}
