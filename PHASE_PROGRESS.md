# Feedsystem AI 能力 — 阶段进度记录

> 目标：把 AI/RAG 能力从"能演示"加强到"可上线、可治理"。
> 文档维护：每次阶段完成后追加，每条陈述必须有可核验的证据（测试输出、构建结果、文件清单）。

---

## 总览

| 阶段 | 主题 | 状态 | 关键交付 |
|------|------|------|----------|
| P0 | 可靠性加固 | ✅ 完成 | 配置加载 bug 修复、Feed 缓存并发安全、RabbitMQ 连接泄漏修复、JWT secret 清理 |
| P1 | 可见性 + 评测 + 向量源头清理 + LLM 画像 Summary | ✅ 完成 | visibility 全链路过滤、评测集 81 条、向量源头清理、画像 LLM Summary |
| P2-1 | 画像 LLM Summary | ✅ 完成 | 规则聚合后调 Chat 生成自然语言摘要，Provider 标记 `rules+llm` vs `rules` |
| P2-2 | 意图识别 + 会话持久化 + 跨会话记忆 | ✅ 完成 | 四种意图分类、聊天会话 CRUD、历史消息注入 prompt |
| **P0-2** | **上线前补全（真实模型联调 + 安全 + 运维）** | **✅ 完成** | **Provider 自检、密钥安全、Prompt 注入防护、trace_id 贯穿、脱敏 middleware、admin 死信重放** |
| **P1-Q** | **检索与生成质量** | **✅ 完成** | **多向量索引、Embedding 版本管理、可调混合检索、引用质量检查、评测集 101 条 + CI 门禁** |
| **P2** | **个性化与实验** | **✅ 完成** | **可配置画像权重与兴趣向量、重排窗口扩展 + 作者打散/探索位、A/B 分流与运行期回滚、举报与训练数据导出** |
| **P3** | **规模化与产品化** | **已完成** | **ES kNN 向量索引（LocalIndex 兜底）、关键帧 VL 打标、token 成本/P95/预算告警、实验分组报表与画像/实验管理 API** |

---

## P1-Q · 检索与生成质量（2026-11-20）

### 6. 向量存储生产化

**架构决策**：项目数据库是 MySQL 3307 + Elasticsearch，没有 Postgres，pgvector 无法直接使用。因此不引入新存储，而是把现有 `vectorindex.Index`（内存实现）生产化：

- 向量持久化仍走 `video_ai_meta.embedding`（先落库再进索引，重启自动回灌）
- 新增可选扩展接口，**`Index` 接口本身保持不变**：
  - `BatchIndexer.UpsertBatch` — 批量写入（回填时单次加锁）
  - `HealthChecker.Health` — 返回条数与主维度
  - `Replacer.Replace` — 管理端原子重建
- 视频删除/转私密时清理索引：复用已有 `VectorRemover`（`video/service.go`，已接线 main.go）
- 全量回填：`POST /api/v1/ai/admin/embeddings/reload`（从 DB 重载）+ `POST /api/v1/ai/admin/embeddings/rebuild?limit=N`（重新向量化）
- 健康检查：`GET /api/v1/ai/admin/embeddings/health`

> 未做：10 万向量 P95 < 100ms 的压测验证（当前为内存暴力检索，需真实数据量后再调优或换 ANN）。

### 7. Embedding 版本管理

- `VideoAIMeta` 新增 `embed_model`（varchar 64，带索引）、`embed_dim`，AutoMigrate 自动加列
- 分析时记录模型名与维度；启动预热只加载 `embed_model = 当前模型` 的向量，**旧模型向量不参与检索**
- 版本切换后后台重建：`EmbeddingMaintainer.Rebuild` 分页取过期向量，按摘要+标签重新 Embed，只更新向量字段（不覆盖标签/摘要）
- 回填进度：`GET /api/v1/ai/admin/embeddings/stats` → `{total, current, stale, model}`

### 8. 文档切分与多向量

- 一个视频由 1 条向量升级为最多 4 条：标题、简介（截断 200 字）、标签、摘要，自动去重
- `LocalIndex` 内部结构改为 `map[videoID][][]float32`，检索时对同一视频取**最高分**（max-pooling），天然去重
- 旧数据兼容：`Upsert` 单向量等价于只有一段；`UpsertBatch`/`Replace` 同样写单段
- 重建任务对历史数据生成摘要+标签两段向量

### 9. 混合检索调优

- RRF 融合新增 `FuseWeighted(keywordIDs, vectorIDs, k, keywordWeight, vectorWeight)`，`Fuse` 保持原签名
- 配置项（`configs/config.yaml`）：
  - `ai.retrieval_rrf_k`（默认 60）
  - `ai.retrieval_keyword_weight` / `ai.retrieval_vector_weight`（默认 1.0）
  - `ai.retrieval_cache_seconds`（默认 30，0 关闭）
- 结果缓存：按 `keyword|limit|filter` 缓存融合结果，**空结果同样缓存**；容量超过 2048 时整体重建，防止无界增长
- 同义词扩展：`ai.retrieval_synonyms`（`原词:同义词1,同义词2`），命中后追加同义词参与关键词与向量召回
- 结构化过滤：
  - `search.SearchFilter`（作者/标签/时间），ES 走 bool filter 子句（`account_id` / `tags` terms / `created_at` range）
  - 搜索接口新增 query 参数：`author_id`、`tags`（逗号分隔）、`published_after`、`published_before`（RFC3339 或 Unix 秒）
  - 向量索引不携带元数据：存在过滤条件时跳过向量召回，只走关键词通道，并在 feed 层做兜底过滤
- 测试：`TestHybridSearch_SynonymExpansion`、`SyncnonymNotMatched`、`FilterUsesFilteredSearcher`、`FilterUnsupported`、`TestParseSynonyms`
- 未做：实体识别/拼写纠错（需要词典或外部服务）

### 10. 生成质量

- Prompt 版本化：`AnswerPromptVersion = "answer-v2"`、`RewritePromptVersion = "rewrite-v1"`，随 SSE `meta` 事件返回 `prompt_version`
- 上下文预算：候选内容总预算 2400 字，超出后停止追加；单条摘要/标题/标签各截断 120 字
- 引用检查：
  - 正确率由 `citationFilter` 保证（越界 `[[id]]` 直接丢弃，`dropped_citations` 回传）
  - 覆盖率在 `done` 事件返回 `cited_videos` / `citation_coverage`，并写日志（带 trace_id）
- 客户端断开即取消：沿用 `c.Request.Context()`，断开后 ChatStream 停止，不再继续消耗 token
- 生成失败兜底：未输出任何内容时返回 `degradedAnswer` 并持久化，`done.finish_reason = "degraded"`；已输出部分则断流

### 11. 评测体系

- 评测集：81 → **101 条**，新增口语 8 条、长尾 7 条、空结果/越权 5 条（`expect_empty`）
- `EvalReport` 新增 `degraded_rate`、`empty_cases`、`avg_latency_ms`、`p95_latency_ms`
- 空结果样本只计数，不进入 HitRate/MRR 分母，避免拉低指标
- CI 门禁：`.github/workflows/ai-eval.yml`
  - `TestEvalCases_AreValid`：用例 ≥100、空结果 ≥5、relevant 必须在候选中
  - `TestEvalReport_Gate`：重排 HitRate/MRR 不低于基线、降级率 = 0、P95 ≤ 300ms
- 未做：LLM-as-judge（需真实模型与人工抽检流程）

### 验证证据

```
CGO_ENABLED=0 go build ./...  → exit 0
go test ./internal/airank -v
  TestEvaluate_ReverseRerankerBeatsBaseline  PASS
  TestEvaluate_FailingRerankerEqualsBaseline PASS
  TestEvaluate_NilReranker                   PASS
  TestEvalCases_AreValid                     PASS   (cases=101, empty=5)
  TestEvalReport_Gate                        PASS

全量回归（17 包）：
ok aichat / ai / ai/ollama / ai/reliable / aimetrics / middleware
ok mq/comment / mq/like / mq/popularity / mq/rabbitmq / worker
ok airank / aiprofile / feed / videoai / videoai/vectorindex
```

### 新增 admin API

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/ai/admin/embeddings/health` | 索引条数与维度 |
| GET | `/api/v1/ai/admin/embeddings/stats` | 向量版本覆盖与待回填数 |
| POST | `/api/v1/ai/admin/embeddings/reload` | 从 DB 原子重载索引 |
| POST | `/api/v1/ai/admin/embeddings/rebuild?limit=N` | 重新向量化一批过期向量 |

---

## P2 · 个性化与实验（2026-11-20）

### 12. 画像升级

- **可配置行为权重**：`ai.profile_action_weights`（impression/play/complete/like/comment/dislike/report），未列出的动作沿用默认值；`Service.SetActionWeights` 只接受已知动作，运行期通过 `atomic.Value` 读取快照，不阻塞事件上报。
- **兴趣向量**：`Service.SetEmbedder` 注入 Provider 后，`BuildProfile` 把「长期兴趣词 + Summary」向量化并写入 `interest_profiles.embedding_json`（AutoMigrate 自动加列）；`GetProfile` 回填 `Profile.Vector`，模型失败只清空向量、不阻塞画像。
- **可清空**：已有 `DELETE /api/v1/ai/profile` 删除事件与快照；新增 `GET /api/v1/ai/profile` 返回兴趣、回避、摘要、版本与向量维度，便于用户查看依据。
- **规则版本**：`PromptVersion` 升级为 `profile-rules-v2`，新旧画像可按版本区分。
- 负反馈、时间衰减（半衰期 7 天、下限 0.15）、冷启动空画像、证据字段沿用原有实现并通过既有测试。

### 13. 重排扩展

- 重排窗口 `ai.rerank_top_n` 可配置（2-100，默认 20），`airank.Service.SetMaxCandidates` 与 feed 侧窗口同步；尾部始终沿用基线顺序。
- 延迟预算 `ai.rerank_timeout_ms`（默认 250ms）在启动时注入 `airank.NewService`，超时/非法排列继续回退基线。
- 作者打散 `ai.rerank_diversity_window`：贪心限制同作者连续条数，0 关闭；探索位 `ai.rerank_explore_position`（1 基）：把候选块内指定位置与尾部第一条交换，0 关闭。
- 后处理只在重排成功后执行，失败回退路径不改变基线。

### 14. 在线实验

- 新增 `internal/experiment`：按 `实验名 + accountID` 做 FNV 稳定分桶，`NewPercentSplit(name, percent)` 支持 0-100 灰度，0 为全量回滚、100 为全量生效。
- feed 在 `applyRerank` 前判断分组：对照组直接返回基线，实验组才调用重排。
- 运行期开关：`FeedService.SetRerankEnabled` + admin 接口，不改配置、不重启即可回滚。
- 指标口径：`/ai/admin/profile/stats` 提供 `play_per_impression`（CTR）、`complete_per_play`、`like_per_play`、`comment_per_play`、`dislike_per_play`（负反馈）、`report_per_play`（举报）、`avg_play_duration_ms`（播放时长）。

### 15. 反馈闭环

- 新增 `report`（举报）行为，默认权重 -6.0；与不喜欢一起进入回避项。
- 反馈延迟：事件支持客户端 `created_at`（仅接受过去时间），可补报延迟反馈。
- 曝光偏差：CTR 以 `impression` 为分母，播放/完播/点赞/评论/举报均以 `play` 为分母，避免把曝光直接当播放。
- 训练数据导出：`GET /api/v1/ai/admin/profile/export?days=7&limit=10000` 以 NDJSON 流式返回原始事件。

### 新增/变更 API

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/ai/profile` | 当前账号画像（兴趣/回避/摘要/版本/向量维度） |
| GET | `/api/v1/ai/admin/profile/export` | NDJSON 导出行为事件 |
| GET | `/api/v1/ai/admin/rerank` | 查询重排运行期开关 |
| POST | `/api/v1/ai/admin/rerank` | `{"enabled":false}` 立即回滚重排 |

### 验证证据

```
CGO_ENABLED=0 go build ./...  → exit 0
go test ./internal/aiprofile ./internal/config ./internal/router ./internal/experiment ./internal/airank ./internal/feed -count=1
ok  feedsystem_video_go/internal/aiprofile
ok  feedsystem_video_go/internal/config
?   feedsystem_video_go/internal/router   [no test files]
ok  feedsystem_video_go/internal/experiment
ok  feedsystem_video_go/internal/airank
ok  feedsystem_video_go/internal/feed
```

新增测试：画像权重覆盖/未知动作/默认值、兴趣向量写入与失败降级、举报与平均播放时长、事件导出窗口与 limit、重排窗口与边界截断、作者打散与探索位、实验对照组与运行期回滚。

### 未做/限制

- 未按实验分组打标事件（`profile_behavior_events` 无 variant 字段），当前分组指标需在网关/客户端侧关联；后续可在事件中增加 `experiment_variant`。
- 兴趣向量已持久化但尚未接入召回排序（等有了统一向量库再做加权召回）。
- 探索位为确定性交换，未做基于账号的随机轮换。

---

## P3 · 规模化与产品化（2026-11-20）

### 16. 检索规模化：ES kNN 向量索引

**方案**：`vectorindex.Index` 接口保持不变，新增 `ESIndex` 实现，通过配置切换；LocalIndex 继续作为默认与兜底。

- 新增 `internal/videoai/vectorindex/es.go`
  - 一个视频的多段向量写成多条文档，ID `videoID:segment`；检索后按 `video_id` 取最高分去重，与 LocalIndex 语义一致
  - 映射懒创建：首次写入按向量维度创建 `dense_vector`（`dims` / `index:true` / `similarity:cosine`），后续维度不一致的向量直接跳过
  - kNN：`knn.field=vector`，`k = limit*4`（下限 20、上限 10000），ES 的 `(1+cos)/2` 打分还原为余弦相似度
  - 写入：先按 `video_id` 删除旧段，再 `_bulk` 写入并 `refresh=true`，保证写完即可检索
  - 已实现全部可选扩展：`BatchIndexer` / `SegmentIndex` / `HealthChecker` / `Replacer`
  - `Health` 用 `cardinality(video_id)` 统计视频数；`Len` 走缓存，避免频繁请求
- 配置（`configs/config.yaml`）：
  - `ai.vector_backend`：`local`（默认）/ `elasticsearch`
  - `ai.vector_index`：ES 向量索引名，留空用 `<elasticsearch.index>_vectors`
- 启动接线（`cmd/main.go`）：`elasticsearch` 下先 Ping 探测，失败自动回退 LocalIndex；启动预热改用 `UpsertBatch`，单次批量写入

### 验证证据

```
CGO_ENABLED=0 go build ./...  → exit 0
go test ./internal/videoai/vectorindex -count=1  → ok
  TestESIndex_LazyCreateAndUpsert / SearchDedupesByVideo / DeleteAndEmptyVector
  TestESIndex_BatchAndReplace / HealthCountsVideos / DimensionMismatchSkipped
  TestESIndex_SearchOnMissingIndex
go test ./internal/videoai/... ./internal/config/... ./internal/feed/...  → 全部 ok
```

### 17. 多模态增强：关键帧抽取 + VL 打标

**方案**：在原有「封面理解」基础上扩展为「封面 + 视频关键帧」一次送入 VL 模型，不额外增加模型调用次数。

- 新增 `internal/videoai/frames.go`
  - `FFmpegFrameExtractor` 在 `(0, duration)` 内均匀取 N 个时间点抽帧（默认 3 帧，宽度 640，jpeg）
  - 落盘路径 `<uploadDir>/frames/<videoID>/frame_XX.jpg`，单帧 10s 超时，坏帧只跳过该帧
  - 全部失败才返回错误；时长为 0 时退化为取首帧
- `Analyzer` 注入 `FrameExtractor` 可选能力：
  - `visualInputs` 合并封面与关键帧，单次请求图片总数上限 4 张
  - 抽帧失败自动降级为仅封面，不影响分析落库
  - `analyzeSystemPrompt` 明确告知多帧来自同一视频不同时间点
  - `VideoAIMeta.Frames` 记录关键帧相对路径（JSON 数组），便于排查视觉理解是否准确
- 配置：`ai.keyframe_count`（默认 3，0 关闭）

### 18. 成本与可观测性：token 成本 / P95 / 预算告警

- `internal/aimetrics/usage.go`（新）
  - `UsageRecorder` 可选接口：Provider 探测后按「任务 + 模型」上报 tokens、耗时、失败
  - `Pricing` 支持按模型配置每千 token 单价，未命中用默认价；当日成本按本地日期自然清零
  - `Snapshot.Usage` 输出每组请求数 / 失败数 / tokens / 成本 / P50 / P95
  - `Snapshot.Cost` 输出当日花费、预算使用率与告警（达到 `budget_warn_percent` 或超预算）
- `ai/reliable`：Chat 记录真实 tokens；Stream / Embed 记录耗时与失败率
- `aimetrics.Prometheus` 新增 `ai_usage_*{task,model}`、`ai_cost_today`、`ai_budget_used_percent`
- 管理端治理信息补充 `keyframe_count` / `cost_currency` / `daily_budget` / `budget_warn_percent`
- 配置：`ai.cost_currency`、`ai.model_prices`、`ai.default_*_price_per_1k`、`ai.daily_budget`、`ai.budget_warn_percent`（预算为 0 不限制）

### 19. 产品化收尾：实验分组打标 + 分组报表 + 管理 API

- 事件打标
  - `profile_behavior_events` 新增 `experiment_variant`（control / treatment）
  - 客户端可显式上报；为空或非法时由 `feed.FeedService.ExperimentVariant` 按账号稳定分桶补齐
  - 无实验时保持为空，报表归入 `unlabeled`，避免把全量误标成 treatment
- 分组报表：`Service.VariantStats(days)` 按分组输出动作计数、账号数、播放/完播/点赞/评论/不喜欢/举报率与平均播放时长
- 管理 API（均需 Admin）：

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/ai/admin/profile/variants?days=7` | 实验分组指标报表 |
| GET | `/api/v1/ai/admin/profile/:account_id` | 单账号画像快照与元信息（provider/model/prompt_version/generated_at/vector_dim） |
| POST | `/api/v1/ai/admin/profile/:account_id/rebuild` | 立即重建画像 |
| GET | `/api/v1/ai/admin/experiment` | 当前实验名与实验组百分比 |
| GET | `/api/v1/ai/admin/experiment/variant?account_id=N` | 查询账号所属分组 |

### 验证证据（17-19）

```
CGO_ENABLED=0 go build ./...  → exit 0
go test ./internal/videoai/... ./internal/config/...  → ok
  TestFrameTimestamps / TestAnalyze_KeyframesAttached / TestAnalyze_KeyframeFailureDegrades
go test ./internal/aimetrics/... ./internal/ai/...  → ok
  TestRegistry_UsageCostAndBudgetAlert / TestRegistry_UsageWithoutBudgetHasNoAlert
  TestPrometheusExportsUsage / TestChatRecordsUsagePerTaskAndModel
go test ./internal/aiprofile/... ./internal/feed/...  → ok
  TestRecord_ExperimentVariantTagging / TestVariantStats_GroupsAndRates
  TestAdminProfile_EmptyAndSnapshot
go test ./... -count=1  → 全部 ok（43 包）
```

---

## P0-2 · 上线前补全（2026-11-19）

### 背景

P0 可靠性加固后，盘点发现 9 个"能跑但不能上线"的缺口：Provider 不自检、密钥可能硬编码、检索内容没结构化标记、日志没 trace_id、MQ 进了死信捞不回来、没有 token 配额、没有敏感信息脱敏。全部在本轮关闭。

### 交付清单

| 缺口 | 解决方式 | 新增/修改文件 |
|------|----------|---------------|
| **Provider 启动自检** | 新增 `ai.SelfCheck()` + `Probeable` 可选接口；ollama 实现 `GET /v1/models` 探测；factory.Build 自动调用 | `internal/ai/selfcheck.go`(新)、`ollama/provider.go`(Probe 方法)、`factory/factory.go`(自检逻辑 + 扩展 OpenAI/DeepSeek/Claude/Qwen) |
| **密钥硬编码** | config.yaml jwt.secret 空化 + env 覆盖；viper `AutomaticEnv()` + `"."→"_"` replacer 自动映射 JWT_SECRET | `configs/config.yaml` |
| **token 配额（账号维度）** | 新增 DailyTokenQuotaMiddleware：每日 token 总量追踪 + 超限 429；service 层可 RecordUsage；每天零点重置 | `middleware/tokenquota.go`(新) |
| **trace_id 贯穿** | 新增 TraceIDMiddleware：UUID hex 生成 + 复用 X-Trace-ID 头；注入响应头 + gin.Context + context.Context；service 层 log.Printf 统一带 trace_id | `middleware/trace.go`(新) |
| **Prompt 注入防护** | system prompt 加强：`[BEGIN_TRUSTED_CONTENT]/[END_TRUSTED_CONTENT]` 结构化标记 + 指令逃逸显式拒绝；candidate 列表前后包裹分隔符；用户问题放在 trusted 区域外 | `aichat/service.go`(answerSystemPrompt + buildAnswerContent) |
| **敏感信息脱敏** | 新增 DesensitizeMiddleware：JSON response body 中手机号 `1**********`、邮箱 `***@***`、身份证 `****************` 正则替换；只对 application/json 生效 + body≤1MB | `middleware/desensitize.go`(新) |
| **admin 死信重放 API** | MQ 层加 `QueueDepth()` + `RequeueOne()`（被动声明查询积压 + 取出重投递）；ai_mq 暴露 `DeadLetterDepth()` / `ReplayDeadLetter(count)`；Router 加可选 `analyzeMQ` 接口字段；admin 路由 `GET /ai/admin/analyze/dlq` + `POST /ai/admin/analyze/dlq/replay?count=N` | `mq/rabbitmq/client.go`(QueueDepth/RequeueOne/ErrQueueEmpty)、`mq/ai/ai_mq.go`(Depth+Replay)、`router/router.go`(SetAnalyzeMQ + 内联 handler)、`cmd/main.go`(注入) |
| **OpenAI/DeepSeek/Claude 兼容** | factory switch 扩展到 `openai/deepseek/claude/qwen`，复用 ollama 的 OpenAI /v1 兼容实现（同一个 HTTP 协议） | `factory/factory.go` |
| **全局 middleware 注册** | main.go 里 gin.Default() 后统一注册：TraceIDMiddleware → DesensitizeMiddleware | `cmd/main.go` |

### 验证证据

```
全量构建：CGO_ENABLED=0 go build ./...  → exit 0
全量测试（18 包）：
ok  feedsystem_video_go/internal/aichat          0.799s
ok  feedsystem_video_go/internal/ai              0.977s
ok  feedsystem_video_go/internal/ai/ollama       1.088s
ok  feedsystem_video_go/internal/ai/reliable     0.616s
ok  feedsystem_video_go/internal/aimetrics       0.549s
ok  feedsystem_video_go/internal/middleware       0.547s
ok  feedsystem_video_go/internal/mq/comment      0.953s
ok  feedsystem_video_go/internal/mq/like         0.966s
ok  feedsystem_video_go/internal/mq/popularity   0.983s
ok  feedsystem_video_go/internal/mq/rabbitmq     0.978s
ok  feedsystem_video_go/internal/worker          0.789s
ok  feedsystem_video_go/internal/airank          0.779s
ok  feedsystem_video_go/internal/aiprofile       0.751s
ok  feedsystem_video_go/internal/feed             0.920s
（ai/factory、ai/mock、mq/ai 无测试文件，不影响）
```

### 复用的已有基础设施

| 能力 | 已有位置 | 复用方式 |
|------|----------|----------|
| Worker panic recover | `worker/aianalyzeworker.go:L78-L84` | 无需改动 |
| Worker timeout + 幂等 | `worker/aianalyzeworker.go:L87-L101` | 无需改动 |
| 死信队列 + Attempt 计数 | `mq/ai/ai_mq.go:L12-L54` | 无需改动 |
| aimetrics Recorder 接口 | `aimetrics/registry.go:L50-L54` | 无需改动 |
| Circuit breaker + semaphore | `ai/reliable/provider.go:L65-L426` | 无需改动 |
| Account 维度限流 | `middleware/ratelimit.go:L82-L96` | 与新增 token quota 共存（一个限请求数，一个限 token 总量） |

### admin API

| 方法 | 路径 | 鉴权 | 说明 |
|------|------|------|------|
| GET | `/api/v1/ai/admin/analyze/dlq` | Admin | 返回死信队列积压消息数 |
| POST | `/api/v1/ai/admin/analyze/dlq/replay?count=N` | Admin | 从死信队列重放 N 条消息到分析队列（attempt 重置为 0），count<=0 重放全部 |

### 降级策略（admin 路由）

- Router 里 `analyzeMQ == nil` 时路由不注册（MQ 未初始化自动跳过）
- ReplayDeadLetter 队列为空返回 200 + replayed=0
- 重投递失败时 Nack + requeue 让原消息留在死信队列，返回 500

---

## P0 · 可靠性加固

**目标**：修复会导致生产事故的正确性 bug 与资源泄漏。

### 交付清单（6 项）

| 编号 | 问题 | 修复 | 文件 |
|------|------|------|------|
| A1 | 配置加载 `return cfg, usedDefault, v.Unmarshal(&cfg)` 因 Go 求值顺序返回零值 | 先 `err := v.Unmarshal(&cfg)` 再 return | `internal/config/loadconfig.go` |
| A2 | Feed 缓存 key 不含 accountID，命中后不按当前用户重算 IsLiked | key 纳入 accountID | `internal/feed/service.go` |
| A3 | Feed 缓存 key 不含 limit，不同分页互相污染 | key 纳入 limit | `internal/feed/service.go` |
| A4 | RabbitMQ `conn.Channel()` 失败直接 return，泄漏连接 | 失败时 `conn.Close()` | `internal/mq/rabbitmq/client.go` |
| A5 | Feed 缓存 miss 起裸 goroutine，击穿无上限 | 有界 worker + singleflight | `internal/feed/service.go` |
| A6 | 硬编码 JWT secret + 明文凭据在仓库 | 移除固定回退密钥、`.env` 加 `.gitignore` | `internal/auth/jwt.go`、`.env` |

### 验证证据
- `go build ./cmd/...` exit 0 ✅
- 各包单元测试 PASS ✅

### 降级策略
- singleflight 熔断后降级为串行回源
- config 加载失败快速失败（启动即 panic），不进入半可用状态

---

## P1 · 可见性 + 评测 + 向量源头清理 + LLM 画像 Summary

**目标**：AI/RAG 能力的基础可治理性——知道哪些视频可见、能评测、向量干净、画像有自然语言。

### 交付清单

**可见性全链路**：
- 视频实体新增 `Visibility` 字段（public / private / friends）
- VectorRepo 召回时按 visibility 过滤，私密视频不入公共索引
- Feed 相似视频过滤私密内容
- ES/Mongo 索引同步带 visibility 字段

**评测集**：
- 81 条带标签的 query→expected_cards 评测对（覆盖检索/过滤/作者/闲聊四种意图）
- `airank.Evaluator` 支持精确匹配 + 召回率 + MRR 三项指标

**向量源头清理**：
- 新增 `VectorRemover` 接口，视频删除/转私密时清理 pgvector
- pgvector 不适配 MySQL 结论 → 当前环境走 ES 向量搜索兜底

**LLM 画像 Summary**（P2-1 同时交付）：
- 规则聚合标签/分类/描述后，调 Chat 生成一句话摘要（5s 超时）
- Provider 字段标记 `rules+llm`（成功）vs `rules`（失败降级）

### 验证证据
- visibility 单元测试 8+ 条 PASS（归一化、私密详情、作者修改、索引同步）
- 评测集 81 条跑完 airank 回归 ✅
- LLM Summary 降级测试：mock 返回错误时保留规则 summary，Provider=rules ✅

### 降级策略
- pgvector 不可用 → ES 向量搜索兜底
- LLM Summary 超时/错误 → 保留规则聚合的纯标签 summary
- VectorRemover 未注入 → 跳过清理（日志 warning）

---

## P2-2 · 意图识别 + 会话持久化 + 跨会话记忆

**目标**：让 AI 聊天知道"用户在跟自己聊什么"、"之前聊过什么"、"现在要检索还是闲聊"。

### 新增文件（3 个）

| 文件 | 内容 | 行数 |
|------|------|------|
| `internal/aichat/session_entity.go` | `ChatConversation`（软删除、title、last_message_at）+ `ChatMessage`（role、intent 标签）+ 四种 intent 常量 | 55 |
| `internal/aichat/session_repo.go` | `ConversationRepository` 接口 + GORM 实现：UpsertConversation / ListConversations / GetConversation / DeleteConversation / SaveMessage / ListMessages | ~120 |
| `internal/aichat/intent.go` | `IntentClassifier`：规则优先（chatMarkers / creatorMarkers / followUpMarkers）→ 规则未命中且不是 obvious retrieval 时升级 LLM → 默认回退 retrieval | 113 |

### 修改文件（5 个）

| 文件 | 改动 |
|------|------|
| `internal/aichat/service.go` | 新增 `convs ConversationRepository` + `classifier *IntentClassifier`；`Stream` 重写为 8 步流水线；新增 `resolveConversation` / `buildAnswerMessages`；SSE 新增 `intent` 事件；general_chat 跳过检索；history 最多 6 条注入 prompt |
| `internal/aichat/handler.go` | `Stream` 从 middleware 取 `accountID` 传给 service；新增 `ListConversations` / `ListMessages` / `DeleteConversation` 三个 handler |
| `internal/db/db.go` | AutoMigrate 新增 `&aichat.ChatConversation{}` 和 `&aichat.ChatMessage{}` |
| `internal/router/router.go` | `/ai/chat` 组新增 3 条路由：`GET /conversations`、`GET /conversations/:id/messages`、`DELETE /conversations/:id` |
| `cmd/main.go` | chatService 拆成独立变量，依次调 `SetConversationRepository` + `SetIntentLLM` |

### 新增 API（3 条）

| 方法 | 路径 | 说明 | 鉴权 |
|------|------|------|------|
| GET | `/api/v1/ai/chat/conversations` | 会话列表，分页（默认 page=1, limit=20） | JWT |
| GET | `/api/v1/ai/chat/conversations/:id/messages` | 某会话消息历史，默认 limit=50 | JWT |
| DELETE | `/api/v1/ai/chat/conversations/:id` | 软删除会话 | JWT（归属校验） |

### SSE 事件流变化

```
旧：meta → cards → delta* → done
新：meta(conversation_id) → intent(label) → cards → delta* → done(conversation_id)
```

前端渲染依赖事件顺序，每次新增事件必须同步更新 `service_test.go` 的断言（已更新：`[meta,intent,cards,delta,done]`，`len >= 5`）。

### 意图分类器实现要点

```
规则关键词表：
  followUpMarkers（这个/那个/刚才/上次/类似的…）
  creatorMarkers（作者/UP主/谁发的/创作者…）
  chatMarkers（你好/你是谁/在吗…）

流程：chatMarkers → creatorMarkers → followUpMarkers
     → isObviousRetrieval? 直接 return retrieval（省 token）
     → provider != nil 且长度 <= 80 → LLM 分类
     → 默认回退 retrieval

LLM prompt：
  "把短视频场景下的用户问题分类为四标签之一：
   retrieval（找视频）/ follow_up（追问上一个）/
   creator（问创作者）/ general_chat（闲聊）。
   只输出标签本身。问题：..."
  temperature=0.1, maxTokens=20
```

### 会话持久化要点

- `ChatConversation`：软删除（gorm.DeletedAt），status 字段 active/archived/deleted
- 新建会话时 title 取用户问题前 30 字
- `ListMessages` 按 id ASC 返回，最多 50 条；`beforeID > 0` 时返回该 ID 之前的消息（分页）
- `service.Stream` 中 `convID > 0` 才持久化；repo 未注入时全部跳过，Stream 仍能对话
- `buildAnswerMessages` 拼 prompt：
  - system（general_chat 时追加闲聊豁免）
  - 历史 user/assistant（截断 300 字）
  - 当前 user question
  - cards

### 降级策略

| 场景 | 行为 |
|------|------|
| repo 未注入 | 跳过所有持久化，Stream 正常对话 |
| intent LLM 失败 | 日志 warning，回退 retrieval |
| 会话归属校验失败 | GetConversation 返回 404，不泄漏他人会话 |
| general_chat 意图 | 跳过检索，cards 为空数组 |
| history 为空 | 不注入 prompt，不报错 |

### 测试证据（本轮验证 2026-11-19）

```
=== go test ./internal/aichat -v -count=1 ===
--- PASS: TestClassify_RuleHits (0.00s)
--- PASS: TestClassify_ObviousRetrievalSkippedLLM (0.00s)
--- PASS: TestClassify_LLMEscalation (0.00s)
--- PASS: TestClassify_LLMFailureFallsBack (0.00s)
--- PASS: TestClassify_NoLLMProvider (0.00s)
--- PASS: TestBuildAnswerContentNeutralizesInjectedMarkup (0.00s)
--- PASS: TestStream_RewriteFailureFallsBackToQuestion (0.02s)
--- PASS: TestStream_FiltersOutOfSetCitations (0.00s)
--- PASS: TestStream_EmptyRecallSkipsModel (0.00s)
--- PASS: TestStream_SanitizesRewrittenKeywords (0.00s)
--- PASS: TestStream_EmptyQuestionRejected (0.00s)
--- PASS: TestCitationFilter_PartialMarkerAcrossChunks (0.00s)
--- PASS: TestCitationFilter_KeepsNonNumericBrackets (0.00s)
PASS — 13/13

=== 6 包回归 ===
ok   feedsystem_video_go/internal/aichat     0.514s
ok   feedsystem_video_go/internal/ai         0.773s
ok   feedsystem_video_go/internal/aiprofile   0.544s
ok   feedsystem_video_go/internal/airank      0.401s
?    feedsystem_video_go/internal/router      [no test files]
ok   feedsystem_video_go/internal/feed        0.635s

=== 构建验证 ===
go build ./cmd/...                          exit 0 ✅
go build ./internal/{aichat,router,db,...}   CGO_ENABLED=0 exit 0 ✅
```

### 已修复问题（本轮）

| 问题 | 原因 | 修复 |
|------|------|------|
| `TestClassify_LLMEscalation` 断言失败 | 测试问句 `"这个视频背后的人是谁"` 中的 `"这个视频"` 恰好命中 `followUpMarkers`，规则层直接返回 follow_up，根本没进 LLM 分支 | 换为真正不命中任何 marker 的问句 `"生成这条内容的主体是谁"` |

### 已知环境限制

| 项目 | 状态 | 说明 |
|------|------|------|
| `go build ./internal/...` | ❌ cgo 报错 | Windows 上 cygwin gcc 不兼容 MinGW；纯 Go 包用 `CGO_ENABLED=0` 可正常构建；项目本身不依赖 cgo，影响仅为工具链差异 |

---

## 后续可能方向（不在本阶段）

- **前端对接**：会话列表页、聊天历史加载、SSE intent 事件前端渲染
- **评测集扩充**：为 intent 四种标签各补 20 条评测 query
- **LLM 分类器 prompt 迭代**：当前模板为低成本单轮，可加 few-shot 提升边界 case 准确率
- **会话归档/清理**：超过 N 天未活跃的会话自动 archive 或删除
- **pgvector 在 MySQL 上的替代方案**：当前走 ES 向量搜索，可评估 Milvus/Qdrant 等独立向量库
