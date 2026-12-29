package config

import (
	"errors"
	"io/fs"
	"strings"

	"github.com/spf13/viper"
	"github.com/subosito/gotenv"
)

type Config struct {
	Server        ServerConfig        `mapstructure:"server"`
	Database      DatabaseConfig      `mapstructure:"database"`
	Redis         RedisConfig         `mapstructure:"redis"`
	RabbitMQ      RabbitMQConfig      `mapstructure:"rabbitmq"`
	Storage       StorageConfig       `mapstructure:"storage"`
	JWT           JWTConfig           `mapstructure:"jwt"`
	CORS          CORSConfig          `mapstructure:"cors"`
	Elasticsearch ElasticsearchConfig `mapstructure:"elasticsearch"`
	Media         MediaConfig         `mapstructure:"media"`
	Moderation    ModerationConfig    `mapstructure:"moderation"`
	AI            AIConfig            `mapstructure:"ai"`
}

// AIConfig 控制 AI 能力开关与模型来源。
// 默认关闭；开启后默认使用 mock，切换 ollama 只需改配置。
type AIConfig struct {
	Enabled                bool   `mapstructure:"enabled"`
	Provider               string `mapstructure:"provider"`
	BaseURL                string `mapstructure:"base_url"`
	APIKey                 string `mapstructure:"api_key"`
	ChatModel              string `mapstructure:"chat_model"`
	VLModel                string `mapstructure:"vl_model"`
	EmbedModel             string `mapstructure:"embed_model"`
	TimeoutSeconds         int    `mapstructure:"timeout_seconds"`
	StreamTimeoutSeconds   int    `mapstructure:"stream_timeout_seconds"`
	AnalysisTimeoutSeconds int    `mapstructure:"analysis_timeout_seconds"`
	// 可靠性参数：重试、退避、并发与熔断。
	MaxRetries              int `mapstructure:"max_retries"`
	RetryBackoffMS          int `mapstructure:"retry_backoff_ms"`
	MaxConcurrent           int `mapstructure:"max_concurrent"`
	CircuitFailureThreshold int `mapstructure:"circuit_failure_threshold"`
	CircuitCooldownSeconds  int `mapstructure:"circuit_cooldown_seconds"`
	// RerankEnabled 控制首页重排；默认关闭，可随时回滚到基线顺序。
	RerankEnabled bool `mapstructure:"rerank_enabled"`
	// RerankTopN 是单次重排窗口（2-100），RerankTimeoutMS 是重排延迟预算。
	RerankTopN      int `mapstructure:"rerank_top_n"`
	RerankTimeoutMS int `mapstructure:"rerank_timeout_ms"`
	// RerankDiversityWindow 限制同作者连续出现条数（0 关闭）；
	// RerankExplorePosition 是候选块内的探索位（1 基，0 关闭）。
	RerankDiversityWindow int `mapstructure:"rerank_diversity_window"`
	RerankExplorePosition int `mapstructure:"rerank_explore_position"`
	// RerankExperimentPercent 是重排实验组比例（0-100）；100 表示全量。
	RerankExperimentPercent int `mapstructure:"rerank_experiment_percent"`
	// 混合检索参数：RRF k 与两路权重，均可配置以做离线调优。
	RetrievalRRFK          int     `mapstructure:"retrieval_rrf_k"`
	RetrievalKeywordWeight float64 `mapstructure:"retrieval_keyword_weight"`
	RetrievalVectorWeight  float64 `mapstructure:"retrieval_vector_weight"`
	// RetrievalCacheSeconds 是混合检索结果缓存时长（含空结果）；0 表示关闭。
	RetrievalCacheSeconds int `mapstructure:"retrieval_cache_seconds"`
	// RetrievalSynonyms 是同义词配置，格式 "原词:同义词1,同义词2"。
	RetrievalSynonyms []string `mapstructure:"retrieval_synonyms"`
	// TaxonomyFile 指定维度定义文件（.yaml/.json）；留空使用内置 50+ 维度。
	// 文件格式见 internal/dimension/taxonomy.go FromFile。
	TaxonomyFile string `mapstructure:"taxonomy_file"`
	// VectorBackend 选择向量索引后端：local（进程内，默认）或 elasticsearch（kNN）。
	// ES 不可用时自动回退 local，不影响检索主链路。
	VectorBackend string `mapstructure:"vector_backend"`
	// VectorIndex 是 ES 向量索引名，留空时使用 <elasticsearch.index>_vectors。
	VectorIndex string `mapstructure:"vector_index"`
	// KeyframeCount 是内容分析时抽取的关键帧数量（0 关闭，仅用封面）。
	// 关键帧与封面一起送入 VL 模型，提升多场景视频的标签与摘要质量。
	KeyframeCount int `mapstructure:"keyframe_count"`
	// ProfileActionWeights 覆盖画像行为权重，键为 impression/play/complete/like/comment/dislike；
	// 未列出的动作沿用内置默认值。
	ProfileActionWeights map[string]float64 `mapstructure:"profile_action_weights"`
	// 成本核算：按模型配置每千 token 单价，未命中时使用默认单价。
	// 预算只产生告警，不阻断请求；0 表示不限制。
	CostCurrency                string                      `mapstructure:"cost_currency"`
	ModelPrices                 map[string]ModelPriceConfig `mapstructure:"model_prices"`
	DefaultPromptPricePer1K     float64                     `mapstructure:"default_prompt_price_per_1k"`
	DefaultCompletionPricePer1K float64                     `mapstructure:"default_completion_price_per_1k"`
	DailyBudget                 float64                     `mapstructure:"daily_budget"`
	BudgetWarnPercent           float64                     `mapstructure:"budget_warn_percent"`
}

// ModelPriceConfig 是单个模型的每千 token 价格。
type ModelPriceConfig struct {
	PromptPer1K     float64 `mapstructure:"prompt_per_1k"`
	CompletionPer1K float64 `mapstructure:"completion_per_1k"`
}

type ServerConfig struct {
	Port int `mapstructure:"port"`
	// MetricsPort 是指标与探针的独立端口（默认 9090），不对外暴露，只给采集器和编排系统用。
	MetricsPort int `mapstructure:"metrics_port"`
	// ShutdownTimeout 是收到退出信号后等待在途请求的时间（秒）。
	ShutdownTimeout int `mapstructure:"shutdown_timeout"`
}

type DatabaseConfig struct {
	Host     string `mapstructure:"host"`
	Port     int    `mapstructure:"port"`
	User     string `mapstructure:"user"`
	Password string `mapstructure:"password"`
	DBName   string `mapstructure:"dbname"`
	// AutoMigrate 为 true 时服务启动前执行数据库迁移。生产环境建议关掉，改为部署时单独跑
	// `go run ./cmd/migrate up`，避免多实例同时启动时抢迁移。
	AutoMigrate bool `mapstructure:"auto_migrate"`
}

type RedisConfig struct {
	Host     string `mapstructure:"host"`
	Port     int    `mapstructure:"port"`
	Password string `mapstructure:"password"`
	DB       int    `mapstructure:"db"`
}

type RabbitMQConfig struct {
	Host     string `mapstructure:"host"`
	Port     int    `mapstructure:"port"`
	Username string `mapstructure:"username"`
	Password string `mapstructure:"password"`
}

type StorageConfig struct {
	UploadDir string `mapstructure:"upload_dir"`
	BaseURL   string `mapstructure:"base_url"`
}

type JWTConfig struct {
	Secret string `mapstructure:"secret"`
}

// CORSConfig 配置允许访问 API 的前端来源白名单。
type CORSConfig struct {
	// AllowOrigins 是完整的来源（scheme + host + port），例如 https://video.example.com
	AllowOrigins []string `mapstructure:"allow_origins"`
}

type ElasticsearchConfig struct {
	Addresses []string `mapstructure:"addresses"`
	Username  string   `mapstructure:"username"`
	Password  string   `mapstructure:"password"`
	Index     string   `mapstructure:"index"`
}

type MediaConfig struct {
	Enabled       bool     `mapstructure:"enabled"`
	FFmpegPath    string   `mapstructure:"ffmpeg_path"`
	OutputDir     string   `mapstructure:"output_dir"`
	EnableHLS     bool     `mapstructure:"enable_hls"`
	EnableDash    bool     `mapstructure:"enable_dash"`
	SegmentTime   int      `mapstructure:"segment_time"`
	Renditions    []string `mapstructure:"renditions"`
	WatermarkText string   `mapstructure:"watermark_text"`
	WatermarkFont string   `mapstructure:"watermark_font"`
	MaxConcurrent int      `mapstructure:"max_concurrent"`
}

type ModerationConfig struct {
	Enabled        bool     `mapstructure:"enabled"`
	SensitiveWords []string `mapstructure:"sensitive_words"`
}

// func Load(filename string) (Config, error) {
// 	v := viper.New()
// 	v.SetConfigFile(filename)
// 	v.SetConfigType("yaml")
// 	v.AutomaticEnv()
// 	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))

// 	if err := v.ReadInConfig(); err != nil {
// 		return Config{}, err
// 	}

// 	var cfg Config
// 	return cfg, v.Unmarshal(&cfg)
// }

func LoadLocalDev(filename string) (Config, bool, error) {
	_ = gotenv.Load(".env")

	v := viper.New()
	v.SetConfigFile(filename)
	v.SetConfigType("yaml")
	v.AutomaticEnv()
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))

	defaults := DefaultLocalConfig()
	v.SetDefault("server.port", defaults.Server.Port)
	v.SetDefault("database.host", defaults.Database.Host)
	v.SetDefault("database.port", defaults.Database.Port)
	v.SetDefault("database.user", defaults.Database.User)
	v.SetDefault("database.password", defaults.Database.Password)
	v.SetDefault("database.dbname", defaults.Database.DBName)
	v.SetDefault("database.auto_migrate", defaults.Database.AutoMigrate)
	v.SetDefault("server.metrics_port", defaults.Server.MetricsPort)
	v.SetDefault("server.shutdown_timeout", defaults.Server.ShutdownTimeout)
	v.SetDefault("redis.host", defaults.Redis.Host)
	v.SetDefault("redis.port", defaults.Redis.Port)
	v.SetDefault("redis.password", defaults.Redis.Password)
	v.SetDefault("redis.db", defaults.Redis.DB)
	v.SetDefault("rabbitmq.host", defaults.RabbitMQ.Host)
	v.SetDefault("rabbitmq.port", defaults.RabbitMQ.Port)
	v.SetDefault("rabbitmq.username", defaults.RabbitMQ.Username)
	v.SetDefault("rabbitmq.password", defaults.RabbitMQ.Password)
	v.SetDefault("storage.upload_dir", defaults.Storage.UploadDir)
	v.SetDefault("storage.base_url", defaults.Storage.BaseURL)
	v.SetDefault("cors.allow_origins", defaults.CORS.AllowOrigins)
	// .env 里沿用的短键名（UPLOAD_DIR / BASE_URL）不在 "." -> "_" 的映射规则内，显式绑定后才会生效
	_ = v.BindEnv("storage.upload_dir", "STORAGE_UPLOAD_DIR", "UPLOAD_DIR")
	_ = v.BindEnv("storage.base_url", "STORAGE_BASE_URL", "BASE_URL")
	v.SetDefault("elasticsearch.addresses", defaults.Elasticsearch.Addresses)
	v.SetDefault("elasticsearch.username", defaults.Elasticsearch.Username)
	v.SetDefault("elasticsearch.password", defaults.Elasticsearch.Password)
	v.SetDefault("elasticsearch.index", defaults.Elasticsearch.Index)
	v.SetDefault("media.enabled", defaults.Media.Enabled)
	v.SetDefault("media.ffmpeg_path", defaults.Media.FFmpegPath)
	v.SetDefault("media.output_dir", defaults.Media.OutputDir)
	v.SetDefault("media.enable_hls", defaults.Media.EnableHLS)
	v.SetDefault("media.enable_dash", defaults.Media.EnableDash)
	v.SetDefault("media.segment_time", defaults.Media.SegmentTime)
	v.SetDefault("media.renditions", defaults.Media.Renditions)
	v.SetDefault("media.watermark_text", defaults.Media.WatermarkText)
	v.SetDefault("media.watermark_font", defaults.Media.WatermarkFont)
	v.SetDefault("media.max_concurrent", defaults.Media.MaxConcurrent)
	v.SetDefault("moderation.enabled", defaults.Moderation.Enabled)
	v.SetDefault("moderation.sensitive_words", defaults.Moderation.SensitiveWords)
	v.SetDefault("ai.enabled", defaults.AI.Enabled)
	v.SetDefault("ai.provider", defaults.AI.Provider)
	v.SetDefault("ai.base_url", defaults.AI.BaseURL)
	v.SetDefault("ai.api_key", defaults.AI.APIKey)
	v.SetDefault("ai.chat_model", defaults.AI.ChatModel)
	v.SetDefault("ai.vl_model", defaults.AI.VLModel)
	v.SetDefault("ai.embed_model", defaults.AI.EmbedModel)
	v.SetDefault("ai.timeout_seconds", defaults.AI.TimeoutSeconds)
	v.SetDefault("ai.stream_timeout_seconds", defaults.AI.StreamTimeoutSeconds)
	v.SetDefault("ai.rerank_enabled", defaults.AI.RerankEnabled)
	v.SetDefault("ai.taxonomy_file", defaults.AI.TaxonomyFile)
	v.SetDefault("ai.vector_backend", defaults.AI.VectorBackend)
	v.SetDefault("ai.vector_index", defaults.AI.VectorIndex)
	v.SetDefault("ai.keyframe_count", defaults.AI.KeyframeCount)
	v.SetDefault("ai.cost_currency", defaults.AI.CostCurrency)
	v.SetDefault("ai.model_prices", defaults.AI.ModelPrices)
	v.SetDefault("ai.default_prompt_price_per_1k", defaults.AI.DefaultPromptPricePer1K)
	v.SetDefault("ai.default_completion_price_per_1k", defaults.AI.DefaultCompletionPricePer1K)
	v.SetDefault("ai.daily_budget", defaults.AI.DailyBudget)
	v.SetDefault("ai.budget_warn_percent", defaults.AI.BudgetWarnPercent)

	usedDefault := false
	if err := v.ReadInConfig(); err != nil {
		// SetConfigFile 指定了确切路径时，文件不存在返回的是 *fs.PathError 而不是
		// viper.ConfigFileNotFoundError，两种都要认，否则“缺文件用默认值”永远走不到。
		if isConfigNotFound(err) {
			usedDefault = true
		} else {
			return Config{}, usedDefault, err
		}
	}

	var cfg Config
	err := v.Unmarshal(&cfg)
	return cfg, usedDefault, err
}

// isConfigNotFound 判断读取配置失败的原因是否为文件不存在
func isConfigNotFound(err error) bool {
	if _, ok := err.(viper.ConfigFileNotFoundError); ok {
		return true
	}
	return errors.Is(err, fs.ErrNotExist)
}

func DefaultLocalConfig() Config {
	return Config{
		Server: ServerConfig{
			Port:            8081,
			MetricsPort:     9090,
			ShutdownTimeout: 15,
		},
		Database: DatabaseConfig{
			Host:        "localhost",
			Port:        3306,
			User:        "root",
			Password:    "",
			DBName:      "feedsystem",
			AutoMigrate: true,
		},
		Redis: RedisConfig{
			Host: "localhost",
			Port: 6379,
			DB:   0,
		},
		RabbitMQ: RabbitMQConfig{
			Host:     "localhost",
			Port:     5672,
			Username: "admin",
			Password: "",
		},
		Storage: StorageConfig{
			UploadDir: "./uploads",
			BaseURL:   "http://localhost:8081/uploads",
		},
		// 本地开发时 vite 在 3000 端口提供前端页面
		CORS: CORSConfig{
			AllowOrigins: []string{"http://localhost:3000", "http://127.0.0.1:3000"},
		},
		Elasticsearch: ElasticsearchConfig{
			Addresses: []string{"http://localhost:9200"},
			Index:     "feedsystem_videos",
		},
		Media: MediaConfig{
			Enabled:       true,
			FFmpegPath:    "",
			OutputDir:     "./uploads/hls",
			EnableHLS:     true,
			EnableDash:    true,
			SegmentTime:   4,
			Renditions:    []string{"360", "720", "1080"},
			WatermarkText: "",
			WatermarkFont: "",
			MaxConcurrent: 2,
		},
		Moderation: ModerationConfig{
			Enabled: true,
			SensitiveWords: []string{
				"赌博", "博彩", "色情", "毒品", "诈骗", "违禁", "暴力", "枪支",
			},
		},
		AI: AIConfig{
			Enabled:              false,
			Provider:             "mock",
			BaseURL:              "http://127.0.0.1:11434/v1",
			ChatModel:            "qwen2.5:7b",
			VLModel:              "qwen2.5vl:7b",
			EmbedModel:           "nomic-embed-text",
			TimeoutSeconds:       8,
			StreamTimeoutSeconds: 60,
			RerankEnabled:        false,
			VectorBackend:        "local",
			KeyframeCount:        3,
			CostCurrency:         "USD",
			BudgetWarnPercent:    80,
		},
	}
}
