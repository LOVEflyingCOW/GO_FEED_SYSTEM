# feedsystem_video_go

一个可运行、可部署、可扩展的短视频 Feed 系统：**Go + Gin + GORM** 后端，**Vue 3 + TypeScript** 前端，**MySQL / Redis / RabbitMQ / Elasticsearch** 支撑。从账号鉴权、视频上传、推荐流、点赞评论、关注私信、SSE 实时推送，到搜索、商城、小游戏和可选的 AI 能力，整条链路完整，并配有路由测试、端到端冒烟、CI、Docker 一键部署。

![CI](../../actions/workflows/ci.yml/badge.svg)
![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)
![Vue](https://img.shields.io/badge/Vue-3-4FC08D?logo=vuedotjs&logoColor=white)
![License](https://img.shields.io/badge/license-unlicensed-lightgrey)

---

## 目录

- [功能目标清单](#功能目标清单)
- [架构](#架构)
- [技术选型与理由](#技术选型与理由)
- [快速开始](#快速开始)
- [配置](#配置)
- [接口一览](#接口一览)
- [关键设计](#关键设计)
- [目录结构](#目录结构)
- [测试与质量](#测试与质量)
- [部署与运维](#部署与运维)
- [瓶颈与优化方向](#瓶颈与优化方向)
- [常见问题](#常见问题)
- [路线图](#路线图)
- [文档](#文档)

## 功能目标清单

这份清单回答“这个项目能做什么”。✅ 已实现并经过测试；⚙️ 已实现但需要配置外部服务才启用；🔲 在路线图上。

### 账号与安全

- ✅ 注册 / 登录 / 登出，用户名规则校验（3–32 位字母、数字、汉字、`_`、`-`），密码 8–72 字节
- ✅ JWT access token（15 分钟）+ refresh token（7 天）轮换；刷新时旧 refresh token 立即作废
- ✅ 登出、改密码、改名、重新登录后旧 access token **立即失效**（与账号当前登记的 token 比对）
- ✅ refresh token 重放检测：被轮换过的 token 再次出现，撤销整条会话（30 秒宽限期兼容多标签页）
- ✅ 登录防爆破：同一账号连续失败 5 次锁定 15 分钟；用户名不存在与密码错误返回同样的 401
- ✅ 接口限流：登录 / 注册按 IP，发消息、点赞、上传按账号；超限返回 429 + `Retry-After`
- ✅ 上传按**真实内容**校验（图片解码、视频 ffprobe），服务端决定扩展名，大小上限（头像 5MB、视频 200MB）
- ✅ 安全响应头（CSP、`X-Frame-Options`、`nosniff`、HSTS 由部署层加）、CORS 白名单、release 模式、请求体上限
- ✅ 响应脱敏：手机号等敏感信息在中间件里统一脱敏（不会改坏 URL）
- ✅ 日志里不出现 token、密码、SQL 参数值
- ✅ 数据库最小权限账号、容器以非 root 运行、依赖漏洞扫描（govulncheck / npm audit）

### 视频

- ✅ 视频上传（多部分表单：视频 + 封面 + 标题 / 简介 / 标签 / 可见性），ffmpeg 自动抽封面
- ✅ 上传失败回滚：任何一步失败都不在磁盘留文件；文件名纳秒级时间戳，不会互相覆盖
- ✅ 作品可见性（public / private / unlisted），作者修改与删除（连带清理点赞、评论、消息）
- ✅ 按作者列出作品；播放计数按观众去重（登录按账号、匿名按 IP，30 分钟内只计一次）
- ⚙️ 转码、HLS / DASH 分片、水印（`media.enabled`，需要 ffmpeg）
- ⚙️ AI 内容分析：封面 / 关键帧理解、标签回写、质量分（`ai.enabled`）

### Feed 流

- ✅ 最新流、关注流用 `(created_at, id)` **键集游标**翻页：翻页期间有新视频插入也不重不漏；老的偏移量翻页仍兼容
- ✅ 热门流：点赞 / 浏览 / 评论热度 + 时间衰减
- ✅ Redis 多级缓存：按用户隔离，点赞 / 关注状态随页面一起返回，不再逐个作者查询
- ✅ 缓存失效：公开视频集合变化（上传、删除、改可见性）后立即失效，多实例通过版本号同步；singleflight 防缓存击穿
- ✅ `is_liked`、`is_following` 批量返回，一页 Feed 不超过 5 条 SQL
- ⚙️ 语义 / 向量召回、维度推荐、LLM 重排、AB 实验（`ai.rerank_enabled`）

### 互动与社交

- ✅ 点赞 / 取消点赞：唯一索引 + 事务保证计数准确；走消息队列异步落库，重复投递不重复累加
- ✅ 评论（≤500 字）、回复、删除（连带回复）、@提及生成视频消息；评论列表按页加载
- ✅ 评论通知只推给视频作者（回复时再推给被回复的评论作者），不再全员广播
- ✅ 关注 / 取关（不能关注自己、原子写入）、个人主页显示真实作品数 / 获赞数 / 粉丝 / 关注
- ✅ 粉丝列表、关注列表（分页）
- ✅ 私信、会话列表（按最近消息排序、未读数）、未读标记
- ✅ SSE 实时推送（私信、@提及、评论通知），按账号定向投递

### 搜索

- ✅ 用户 / 视频搜索（标题、描述、标签），LIKE 通配符按字面匹配
- ✅ 搜索历史（同一关键词只保留一条）、热门搜索、联想词
- ⚙️ Elasticsearch 全文检索 + 拼音 + 向量召回（未配置时自动退化为 MySQL）

### 其它模块

- ✅ 商城：商品上下架、订单（幂等键防重复下单）、库存扣减 / 回补、支付 / 取消 / 超时关单
- ✅ 小游戏：上传 zip 包、CSP 沙箱运行、游玩计数、排行榜（Redis 有序集合）、删除
- ✅ 内容审核：用户举报、管理员处置、机器审核记录、统计；管理接口仅管理员可用

### 工程能力

- ✅ 三层架构（Handler → Service → Repository），统一参数绑定、校验与错误码（`{"error", "code"}` + HTTP 状态一处映射）
- ✅ goose 数据库迁移（基线幂等，旧库和新库都能升级）；启动时默认自动迁移，生产可关闭
- ✅ 结构化 JSON 日志（slog，带 trace_id、路径、状态码、耗时），GORM 慢查询 / 失败查询自动记录
- ✅ Prometheus 指标（请求量、延迟、在途请求、panic、队列积压）独立 9090 端口
- ✅ 健康探针 `/healthz`、`/readyz`（依赖断开返回 503）；优雅关停（停消费 → 断 SSE → 等在途请求）
- ✅ RabbitMQ 消费：退避重试、死信队列、幂等消费者、`x-retry` 头记录次数
- ✅ 测试：单元测试、跑在 sqlite 上的全链路路由测试、查询次数断言、`cmd/e2e` 端到端冒烟（25 步）、`-tags=integration` 集成测试
- ✅ golangci-lint 零告警、ESLint + Prettier、Vitest、GitHub Actions CI
- ✅ 多阶段 Dockerfile（非 root、含 ffmpeg、CGO 关闭）、nginx 托管前端并代理 `/api`、`/uploads`、SSE
- ✅ Windows 一键启动 `start.bat`

## 架构

```
浏览器 ──► nginx（前端静态文件 + /api、/uploads 反向代理，SSE 不缓冲）
              │
              ▼
        Go HTTP 服务 :8081 ────────► Prometheus /metrics :9090（独立端口）
        │  中间件：trace_id、访问日志、指标、panic 恢复、安全头、CORS、请求体上限、脱敏
        │
        ├─ Handler ──► Service ──► Repository（三层；业务错误统一走 apierror）
        │
        ├──► MySQL 8       数据 + 事务 + 唯一索引保证的幂等（goose 管理表结构）
        ├──► Redis 7       Feed 缓存、点赞计数、分布式锁、播放去重、会话 token
        ├──► RabbitMQ 3    点赞 / 评论 / 热度 / AI 分析（重试 + 死信，消费者幂等）
        └──► SSE Hub       私信、@提及、评论通知按账号推送

可选：Elasticsearch（搜索与向量召回，未配置时退化为 MySQL）
      AI Provider（内容分析、对话式检索、重排，默认关闭）
```

一次“刷 Feed”请求的链路：

```
GET /api/v1/feed?limit=10&cursor=v1_...
  → 中间件解析 Bearer token，与账号当前 token 比对
  → FeedHandler：解析 limit / cursor（键集游标或偏移量）
  → FeedService：先查 Redis 缓存（按用户隔离）；未命中则 singleflight 回源
      → VideoRepository.FindLatestBefore(created_at, id)
      → 批量查作者、点赞状态、关注状态（3 条 SQL）
      → 回写缓存；响应 {items, has_more, next_cursor, next}
  → 访问日志（JSON，含 trace_id、状态码、耗时）
```

## 技术选型与理由

| 领域 | 选择 | 为什么 | 没选什么 |
| --- | --- | --- | --- |
| 语言 / 框架 | Go + Gin | 编译型、并发模型简单、部署是一个二进制；Gin 生态成熟、性能足够 | Node（CPU 密集弱）、Java（启动重） |
| ORM | GORM | 开发效率高、迁移与钩子齐全；复杂查询用原生 SQL | database/sql（样板代码多）、sqlx |
| 迁移 | goose | 纯 SQL 迁移、可嵌入二进制、支持 `StatementBegin` 等过程语句 | golang-migrate（CLI 为主）、AutoMigrate（不可审计） |
| 缓存 | Redis | 计数器、有序集合、分布式锁、发布订阅一站式 | 本地缓存（多实例不一致） |
| 消息队列 | RabbitMQ | 路由灵活、死信 / TTL 原生支持、运维简单，规模匹配 | Kafka（重、适合日志流）、NATS（无持久化保证） |
| 实时推送 | SSE | 单向、基于 HTTP、自动重连、穿透代理；私信 / 通知是服务端单向推 | WebSocket（需要双向时再上） |
| 鉴权 | JWT + refresh token 轮换 | 无状态校验 + 可撤销；与账号当前 token 比对实现“立即失效” | 纯 session（多实例要共享存储）、纯 JWT（无法撤销） |
| 搜索 | MySQL LIKE → Elasticsearch | 先把链路跑通，ES 作为可选增强，未配置时自动降级 | 一开始就上 ES（复杂度高） |
| 日志 / 指标 | slog + Prometheus | 标准库、JSON 结构化、无额外依赖；Prometheus 是事实标准 | zap（更快但多一个依赖）、日志只在文件里 |
| 测试 | sqlite 内存库 + httptest + 真实依赖冒烟 | 单测毫秒级、无需外部服务；端到端用真实 MySQL / Redis / MQ 兜底 | 只手工测（不可回归） |
| 前端 | Vue 3 + TS + Pinia | 组合式 API 清晰、类型安全、生态完整 | React（团队熟悉度）、状态库自研 |

## 快速开始

### 方式一：Windows 一键启动

双击 `start.bat`（或命令行 `start.bat`）。它会：检查 Docker / Go / Node → 没有 `.env` 就从模板生成并填入随机 `JWT_SECRET` → `docker compose up -d` 拉起 MySQL / Redis / RabbitMQ / ES → 等依赖就绪 → 新窗口运行后端（自动迁移）→ 新窗口运行前端 → 打开浏览器 http://localhost:3000。

```text
start.bat            开发模式（上面的流程）
start.bat docker     整个应用栈容器化跑起来，打开 http://localhost:8088
start.bat check      只检查环境，不启动任何东西
start.bat stop       关闭后端 / 前端窗口并停掉依赖容器（数据保留）
```

### 方式二：Docker 一键

```bash
cp .env.example .env     # 填 JWT_SECRET，并取消注释填上容器栈用的密码
docker compose --env-file .env -f deploy/compose.yaml up -d --build
# 页面 http://localhost:8088   指标 http://localhost:9090/metrics
```

栈启动后 `smoke` 服务会自动跑一遍 25 步端到端冒烟（`docker compose -f deploy/compose.yaml logs smoke`）。

### 方式三：手动

```bash
docker compose up -d              # MySQL :3307  Redis :6379  RabbitMQ :5672  ES :9200
cp .env.example .env              # 填 JWT_SECRET（≥32 字符）
go run ./cmd                      # 后端 :8081，启动时自动迁移
cd frontend && npm install && npm run dev   # 前端 :3000，/api 代理到 8081
```

依赖：Go 1.26+、Node 22+、Docker、ffmpeg（上传视频抽封面需要）。

## 配置

配置文件 `configs/config.yaml`，同名环境变量优先：`database.host` ↔ `DATABASE_HOST`。

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `JWT_SECRET` | 无 | **必填**，至少 32 个字符；缺失时拒绝启动 |
| `DATABASE_HOST/PORT/USER/PASSWORD/DBNAME` | localhost:3306 root | MySQL 连接 |
| `DATABASE_AUTO_MIGRATE` | true | 启动时迁移；生产改 false 并单独 `go run ./cmd/migrate up`（落后于代码时拒绝启动） |
| `REDIS_HOST/PORT/PASSWORD/DB` | localhost:6379 | Redis |
| `RABBITMQ_HOST/PORT/USERNAME/PASSWORD` | localhost:5672 admin | RabbitMQ；连不上时点赞、评论退化为同步 |
| `SERVER_PORT` / `SERVER_METRICS_PORT` / `SERVER_SHUTDOWN_TIMEOUT` | 8081 / 9090 / 15 | 业务端口、指标端口、关停等待秒数 |
| `STORAGE_UPLOAD_DIR` / `STORAGE_BASE_URL` | ./uploads / http://localhost:8081/uploads | 上传目录与访问地址 |
| `CORS_ALLOW_ORIGINS` | 本地 3000 | 允许的前端来源，逗号分隔 |
| `ELASTICSEARCH_ADDRESSES` 等 | 空 | 不配置则搜索退化为 MySQL |
| `AI_ENABLED` `AI_PROVIDER` `AI_BASE_URL` `AI_API_KEY` `AI_CHAT_MODEL` 等 | 关闭 | AI 能力，见 `configs/config.yaml` 的 `ai:` 段 |
| `MEDIA_ENABLED` `MEDIA_FFMPEG_PATH` | 开启 / PATH | 转码、分片、抽帧 |
| `LOG_FORMAT` / `LOG_LEVEL` | json / info | 本地开发可设 `text` / `debug` |
| `GIN_MODE` | release | 看路由表可设 debug |

## 接口一览

全部在 `/api/v1` 下，错误响应统一为 `{"error": "文案", "code": "ERROR_CODE"}`。

| 模块 | 接口 |
| --- | --- |
| 账号 | `POST /account/register` `login` `refresh` `logout` · `PUT /account/password` `rename` `profile` · `POST /account/avatar` · `GET /account/:id` · `GET /account/search` |
| Feed | `GET /feed`（type=latest，支持 `cursor`）· `/feed/hot` · `/feed/following` · `/feed/tag/:tag` · `/feed/search` |
| 视频 | `POST /video/upload` · `GET /video/:id` · `GET /video/user/:account_id` · `POST /video/:id/view` · `PATCH /video/:id/visibility` · `DELETE /video/:id` |
| 互动 | `POST/DELETE/GET /like/:video_id` · `GET /like/list` · `POST /comment/:video_id` · `GET /comment/:video_id/list` · `DELETE /comment/:id` |
| 社交 | `POST /social/follow/:id` · `DELETE /social/unfollow/:id` · `GET /social/profile/:id` · `/social/followers/:id` · `/social/following/:id` |
| 私信 | `POST /message/send` · `GET /message/conversations` · `GET /message/:other_id` · `GET /message/video` · `PUT /message/video/:id/read` · `GET /sse` |
| 搜索 | `POST /search/record` · `GET /search/history` · `DELETE /search/history` · `GET /search/hot` · `GET /search/suggest` |
| 其它 | `/mall/*` · `/game/*` · `/moderation/*` · `/moderation/admin/*`（管理员） · AI 开启后 `/ai/*` |
| 运维 | `GET /healthz` · `GET /readyz` · `GET :9090/metrics` |

## 关键设计

**登录态“立即失效”**（`internal/middleware/auth.go`、`internal/account/service.go`）：JWT 只证明“签发过”，鉴权中间件再把 token 与账号当前登记的 token（缓存优先、数据库兜底）比对，登出 / 改密码 / 刷新后旧 token 立刻 401。刷新 token 轮换后留下“已轮换”标记，被重放的 token 再次出现就撤销整条会话。

**键集游标**（`internal/feed/cursor.go`）：`v1_` + base64(`created_at 纳秒:id`)。下一页用 `(created_at < ? OR (created_at = ? AND id < ?))` 定位，与偏移量翻页不同，翻页期间新插入的行不会把后面的页“推走”。响应同时给 `next_cursor` 和老的 `next`。

**消息队列可靠性**（`internal/mq/rabbitmq/consume.go`）：handler 失败按 1s→30s 退避重投，次数记在 `x-retry` 头里随消息走；超过上限进入 `<queue>.dlq` 留档。消费者幂等：点赞靠唯一索引，取消不存在的点赞按成功处理，热度按事件 ID 去重。

**缓存一致性**（`internal/feed/service.go`）：缓存 key 含用户 ID 与“公开视频集合版本号”；上传 / 删除 / 改可见性时递增版本号让旧缓存自然失效，多实例每秒对齐一次；回源用 singleflight 合并并发请求。

**错误模型**（`internal/apierror`）：每个业务错误一个唯一错误码，HTTP 状态只在 `statusByCode` 一处映射，测试保证“没有业务错误映射到 500”。

## 目录结构

```
cmd/            程序入口：main（服务）、migrate（迁移）、e2e（冒烟）、benchmark*
configs/        配置文件
deploy/         容器化编排（compose）
docs/           教学手册、面试问答手册
frontend/       Vue 3 前端（Dockerfile、nginx.conf 在这里）
internal/
  app/          应用组装：把各模块、中间件、后台任务接成一个 HTTP 应用
  router/       路由注册
  account/ video/ like/ comment/ social/ message/ search/ mall/ game/ moderation/
  feed/         Feed 流（缓存、翻页、热度、可选的 AI 重排）
  ai/ aichat/ aicreate/ aiprofile/ airank/ videoai/ aimetrics/   可选的 AI 能力
  mq/ worker/   RabbitMQ 封装与消费者
  middleware/   鉴权、限流、跨域、安全头、请求体上限、脱敏、访问日志
  db/           连接、GORM 日志、goose 迁移（db/migrations/）
  apierror/     错误码与 HTTP 状态映射
  health/ metrics/   探针与 Prometheus 指标
  pkg/          日志、文件校验、SQL 工具、测试辅助
Dockerfile      后端镜像（多阶段，非 root，含 ffmpeg）
start.bat / start.ps1   Windows 一键启动
```

## 测试与质量

```bash
go test -p 2 ./...                              # 单元 + 路由测试，跑在 sqlite 上，不依赖外部服务
go test -race -p 2 ./...                        # 竞态检测（Linux / macOS；Windows 需要 cgo 工具链）
go test -tags=integration ./internal/mq/...     # 需要真实 RabbitMQ 的集成测试，队列名随机
golangci-lint run                               # lint，零告警
govulncheck ./...                               # 依赖漏洞扫描
go run ./cmd/e2e                                # 端到端冒烟：注册 → 上传 → Feed → 点赞 → 评论 → 关注 → 私信/SSE → 登出

cd frontend && npm run lint && npm run format:check && npm test && npm run build
```

- 业务包覆盖率 70%+（账号、点赞、评论的缓存与消息队列路径也有单测）
- 路由测试 `internal/app`：把整条链路跑在 sqlite 上，覆盖每个端点的状态码矩阵、鉴权守卫、限流、请求体上限、静态文件
- CI（`.github/workflows/ci.yml`）：golangci-lint、go vet、`go test -race`、govulncheck、前端 lint / 格式 / 测试 / 构建、两个镜像构建

Windows 上 go 命令需要指定 mingw 编译器（测试里的 sqlite 依赖 cgo）：
`$env:CC="x86_64-w64-mingw32-gcc"; $env:CXX="x86_64-w64-mingw32-g++"`。

## 部署与运维

- **镜像**：`Dockerfile`（后端）、`frontend/Dockerfile`（nginx）。构建参数 `GOPROXY` / `NPM_REGISTRY` / `APK_MIRROR` 可加速。
- **编排**：`deploy/compose.yaml`。`migrate` 先跑迁移，后端等它成功再启动，健康后 `smoke` 跑冒烟；每个服务有内存上限与健康检查。
- **数据库迁移**：`go run ./cmd/migrate up | status | down | baseline`。新增字段就新增一个 `000NN_*.sql`，不要改历史文件。
- **探针**：`/healthz` 存活、`/readyz` 就绪（MySQL、Redis 必需，RabbitMQ 可选）；依赖断开时 `/readyz` 返回 503。
- **优雅关停**：SIGTERM 后先停消费者，再断开 SSE，等待在途请求（默认 15 秒）后退出；compose 里 `stop_grace_period: 30s`。
- **最小权限**：应用账号由 `MYSQL_USER` 创建，只有 `feedsystem.*` 的权限；容器以 uid 10001 运行。
- **可观测**：日志 JSON（`trace_id` 贯穿），`/metrics` 含 `http_requests_total`、`http_request_duration_seconds`、`mq_queue_depth`（含死信队列积压，可用来告警）。

## 瓶颈与优化方向

| 环节 | 现状 | 瓶颈 | 下一步 |
| --- | --- | --- | --- |
| 热门视频点赞 | Redis 计数 + MQ 异步落库 | 单行计数更新仍是热点 | 按视频分片计数、定期合并；或读写分离 |
| Feed 分发 | 读扩散（拉） + 缓存 | 大 V 关注流回源成本高 | 写扩散（推）混合、粉丝阈值切换 |
| 翻页 | 键集游标 | 深翻页仍要扫描 | 游标里带上分数窗口；热门流用 Redis ZSET |
| 搜索 | MySQL LIKE | 无分词、无相关度 | ES 全文 + 向量召回（已预留，配置即启用） |
| 实时推送 | 单机 SSE Hub | 多实例不共享连接 | Redis 发布订阅广播，或网关层粘性会话 |
| 文件存储 | 本地磁盘 | 不能水平扩展 | 对象存储（S3 / OSS）+ CDN |

## 常见问题

**启动报 `Refuse to start: jwt secret is not configured`**：`.env` 里没有 `JWT_SECRET`，或短于 32 个字符。

**上传视频返回 400 / 500**：服务器上要有 `ffprobe` / `ffmpeg`（Docker 镜像已内置）；Windows 本地开发请把 ffmpeg 加入 PATH。

**go 命令报 `don't use the cygwin compiler`**：设置了 `CC` 指向 mingw（见上面“测试与质量”）。

**点赞后立刻取消返回 404**：点赞走消息队列异步落库，极端情况下还没写完；前端正常操作不会触发。

**登录后另一处登录被踢下线**：设计如此——同一账号同一时间只有一处会话有效。

**没有 Elasticsearch**：搜索退化为 MySQL LIKE，其余功能不受影响。

## 路线图

- 🔲 对象存储 + CDN
- 🔲 Feed 写扩散混合、评论分页游标化
- 🔲 Playwright 浏览器端到端测试
- 🔲 多实例 SSE（Redis 发布订阅）
- 🔲 分支保护：CI 不全绿不能合并

## 文档

- 从入门到精通的教学手册（编写中）：基于本项目从零搭建，含源码讲解、Go 语法、真实坑点与取舍
- [改进清单与验收记录](IMPROVEMENT_PLAN.md)
- [压测说明](BENCHMARK.md) · [测试计划](TESTING_PLAN.md) · [测试报告](TEST_REPORT.md)
- [面试问答手册](docs/INTERVIEW_QA.md)

## 许可

仓库暂未声明开源许可证；如需公开发布，请先添加 `LICENSE`。
