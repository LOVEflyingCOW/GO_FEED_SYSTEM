# feedsystem_video_go

短视频 Feed 系统：Go + Gin + GORM 后端，Vue 3 + Vite 前端，MySQL / Redis / RabbitMQ / Elasticsearch 支撑，包含推荐流、点赞评论、关注私信、SSE 实时推送、搜索、商城、小游戏与可选的 AI 能力。

- 后端：Go 1.26 · Gin · GORM · goose 迁移 · JWT（access + refresh token）· SSE · RabbitMQ 消费者 · Prometheus 指标 · slog 结构化日志
- 前端：Vue 3 · TypeScript · Pinia · Vue Router · Vitest · ESLint · Prettier
- 基础设施：MySQL 8 · Redis 7 · RabbitMQ 3 · Elasticsearch 8（可选）· Docker Compose

## 目录

- [架构](#架构)
- [本地开发](#本地开发)
- [一键启动（Docker）](#一键启动docker)
- [接口与端口](#接口与端口)
- [配置与环境变量](#配置与环境变量)
- [数据库迁移](#数据库迁移)
- [测试](#测试)
- [工程规范](#工程规范)
- [部署与运维](#部署与运维)
- [目录结构](#目录结构)
- [相关文档](#相关文档)

## 架构

```
浏览器 ──► nginx (前端静态文件 + /api 反向代理)
              │
              ▼
        Go HTTP 服务 :8081 ────────► Prometheus /metrics :9090（独立端口）
        │  middleware：trace_id、访问日志、指标、panic 恢复、安全头、CORS、请求体上限、脱敏
        │
        ├─ Handler ──► Service ──► Repository（三层，业务错误统一走 apierror）
        │
        ├──► MySQL 8      数据 + 事务 + 唯一索引保证的幂等
        ├──► Redis 7      Feed 缓存、点赞计数、分布式锁、播放去重、会话 token
        ├──► RabbitMQ 3   点赞 / 评论 / 热度 / AI 分析（重试 + 死信队列，消费者幂等）
        └──► SSE Hub      私信、@提及、评论通知按账号推送

可选：Elasticsearch（搜索与向量召回，未配置时退化为 MySQL）、AI Provider（内容分析、对话、重排，默认关闭）
```

几个关键设计：

- **Feed**：最新 / 关注流用 `(created_at, id)` 键集游标翻页，翻页期间有新视频插入不重不漏；缓存按用户隔离，点赞与关注状态随页面一起返回，前端不再逐个作者查询。
- **登录态**：HS256 access token（15 分钟）+ 刷新 token 轮换；登出、改密码、改名后旧 access token 立即失效；刷新 token 被重放时撤销整条会话。
- **消息队列**：消费失败按退避重试，超限进入 `<queue>.dlq`；点赞与热度按事件去重，重复投递不会重复累加。
- **可观测**：每条日志都是 JSON（含 trace_id、路径、状态码、耗时），`/metrics` 暴露请求量、延迟、队列积压。

## 本地开发

依赖：Go 1.26、Node 22+、Docker（跑 MySQL / Redis / RabbitMQ）、ffmpeg（上传视频抽封面）。

```bash
# 1. 启动依赖（MySQL :3307、Redis :6379、RabbitMQ :5672、Elasticsearch :9200）
docker compose up -d

# 2. 配置密钥（至少 32 个字符）。复制一份再填 JWT_SECRET，.env 不会提交
cp .env.example .env

# 3. 后端：启动时自动执行数据库迁移
go run ./cmd

# 4. 前端：http://localhost:3000，/api 代理到 :8081
cd frontend && npm install && npm run dev
```

打开 http://localhost:3000 注册登录即可。Windows 下也可以直接运行 `./start.ps1`（拉依赖、迁移、起前后端）。

## 一键启动（Docker）

完整的容器化栈，和上面的开发依赖互不影响（自己的卷、自己的端口）：

```bash
cp .env.example .env      # 填好 JWT_SECRET，并取消注释、填上容器栈用的各项密码
docker compose --env-file .env -f deploy/compose.yaml up -d --build
```

- 页面：http://localhost:8088
- 指标与探针：http://localhost:9090/metrics、/healthz、/readyz
- 冒烟：栈起来后 `smoke` 服务会自动跑一遍核心链路（`docker compose -f deploy/compose.yaml logs smoke`）
- 停止：`docker compose --env-file .env -f deploy/compose.yaml down`（加 `-v` 连数据一起清）

国内网络构建慢时，在 `.env` 里加 `GOPROXY=https://goproxy.cn,direct`、`NPM_REGISTRY=https://registry.npmmirror.com`、`APK_MIRROR=http://mirrors.tuna.tsinghua.edu.cn`。

## 接口与端口

| 端口 | 服务 | 说明 |
| --- | --- | --- |
| 8081 | 后端 API | `/api/v1/*`、`/uploads/*`、`/healthz`、`/readyz` |
| 9090 | 指标 | `/metrics`、`/healthz`、`/readyz`（独立端口，不对外暴露） |
| 3000 | 前端开发服务器 | Vite，`/api` 代理到 8081 |
| 8088 | 前端（容器） | nginx 托管静态文件并代理 `/api` |
| 3307 / 6379 / 5672 / 15672 / 9200 | 开发依赖 | MySQL / Redis / RabbitMQ / 管理界面 / Elasticsearch |

主要接口（都在 `/api/v1` 下）：

| 模块 | 接口 |
| --- | --- |
| 账号 | `POST /account/register` `login` `refresh` `logout`，`PUT /account/password` `rename` `profile`，`POST /account/avatar`，`GET /account/:id`，`GET /account/search` |
| Feed | `GET /feed`（type=latest，支持 `cursor` 键集游标）、`/feed/hot`、`/feed/following`、`/feed/tag/:tag`、`/feed/search` |
| 视频 | `POST /video/upload`，`GET /video/:id`，`GET /video/user/:account_id`，`POST /video/:id/view`，`PATCH /video/:id/visibility`，`DELETE /video/:id` |
| 互动 | `POST/DELETE/GET /like/:video_id`，`GET /like/list`；`POST /comment/:video_id`，`GET /comment/:video_id/list`，`DELETE /comment/:id` |
| 社交 | `POST /social/follow/:id`，`DELETE /social/unfollow/:id`，`GET /social/profile/:id`，`/social/followers/:id`，`/social/following/:id` |
| 私信 | `POST /message/send`，`GET /message/conversations`，`GET /message/:other_id`，`GET /message/video`，`PUT /message/video/:id/read`，`GET /sse` |
| 搜索 | `POST /search/record`，`GET /search/history`，`DELETE /search/history`，`GET /search/hot`，`GET /search/suggest` |
| 其它 | `/mall/*`、`/game/*`、`/moderation/*`、AI（开启后）`/ai/*`、管理端 `/moderation/admin/*` |

错误响应统一为 `{"error": "文案", "code": "ERROR_CODE"}`，HTTP 状态码由错误码决定（见 `internal/apierror`）。

## 配置与环境变量

配置文件 `configs/config.yaml`（路径可用 `CONFIG_PATH` 指定），同名环境变量优先级更高：`database.host` ↔ `DATABASE_HOST`，以此类推。

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `JWT_SECRET` | 无 | **必填**，至少 32 个字符；缺失时拒绝启动 |
| `DATABASE_HOST` / `DATABASE_PORT` / `DATABASE_USER` / `DATABASE_PASSWORD` / `DATABASE_DBNAME` | localhost:3306 root | MySQL 连接；容器里用只有本库权限的账号 |
| `DATABASE_AUTO_MIGRATE` | true | 启动时执行迁移；生产改为 false 并单独运行 `go run ./cmd/migrate up` |
| `REDIS_HOST` / `REDIS_PORT` / `REDIS_PASSWORD` / `REDIS_DB` | localhost:6379 | Redis |
| `RABBITMQ_HOST` / `RABBITMQ_PORT` / `RABBITMQ_USERNAME` / `RABBITMQ_PASSWORD` | localhost:5672 admin | RabbitMQ；连不上时点赞、评论退化为同步写入 |
| `SERVER_PORT` / `SERVER_METRICS_PORT` / `SERVER_SHUTDOWN_TIMEOUT` | 8081 / 9090 / 15 | 业务端口、指标端口、关停等待秒数 |
| `STORAGE_UPLOAD_DIR` / `STORAGE_BASE_URL` | ./uploads / http://localhost:8081/uploads | 上传目录与对外访问地址 |
| `CORS_ALLOW_ORIGINS` | 本地 3000 | 允许的前端来源，逗号分隔 |
| `ELASTICSEARCH_ADDRESSES` 等 | 空 | 不配置则搜索退化为 MySQL |
| `AI_ENABLED` `AI_PROVIDER` `AI_BASE_URL` `AI_API_KEY` `AI_CHAT_MODEL` 等 | 关闭 | AI 能力，详见 `configs/config.yaml` 的 `ai:` 段 |
| `MEDIA_ENABLED` `MEDIA_FFMPEG_PATH` | 开启 / PATH | 转码、HLS/DASH、抽帧 |
| `LOG_FORMAT` / `LOG_LEVEL` | json / info | 本地开发可设 `text` / `debug` |
| `GIN_MODE` | release | 本地看路由表可设 debug |

## 数据库迁移

表结构由 goose 管理（`internal/db/migrations`），不再依赖 GORM AutoMigrate：

```bash
go run ./cmd/migrate up        # 升级到最新（全新库和旧库都可以）
go run ./cmd/migrate status    # 看有没有待执行的迁移
go run ./cmd/migrate down      # 回滚一步（仅本地调试）
go run ./cmd/migrate baseline  # 从空库按模型生成建表 SQL，用于重建基线
```

新增字段：复制一份 `00002_*.sql` 的格式写 `-- +goose Up` / `-- +goose Down`，不要改历史文件。基线全部是 `CREATE TABLE IF NOT EXISTS`，用 AutoMigrate 建过表的老库执行 `up` 不会有破坏性改动。

## 测试

```bash
# 后端：单元测试 + 路由测试（整条链路跑在 sqlite 上，不依赖外部服务）
go test -p 2 ./...

# 竞态检测（需要 cgo；Windows 下要装 mingw-w64 并设置 CC）
go test -race -p 2 ./...

# 需要真实 RabbitMQ 的集成测试（队列名随机，不会碰线上队列）
go test -tags=integration ./internal/mq/...

# lint
golangci-lint run

# 依赖漏洞扫描
govulncheck ./...

# 前端
cd frontend && npm run lint && npm run format:check && npm test && npm run build

# 端到端冒烟：对一个正在运行的服务走完注册 → 上传 → Feed → 点赞 → 评论 → 关注 → 私信/SSE → 登出
go run ./cmd/e2e                       # 默认 http://localhost:8081
BASE_URL=http://localhost:8088 go run ./cmd/e2e
```

Windows 上 go 命令需要指定 mingw 编译器（测试里的 sqlite 依赖 cgo）：
`$env:CC="x86_64-w64-mingw32-gcc"; $env:CXX="x86_64-w64-mingw32-g++"`。

## 工程规范

- 分层：Handler 只做参数绑定与响应，业务在 Service，数据访问在 Repository；参数解析与校验用 `internal/middleware` 的 `IDParam` / `BindJSON` / `PageParams`。
- 错误：业务错误一律用 `internal/apierror` 的哨兵错误（带错误码），由 `AbortWithError` 统一输出；不要在 handler 里手写 `errors.New("中文提示")`。
- 日志：`internal/pkg/logger`（slog JSON）；请求日志、GORM 慢查询与失败查询自动记录。
- 写操作：点赞 / 评论与计数在同一个事务里；跨服务的一致性靠幂等（唯一索引、事件 ID）。
- 提交前：`golangci-lint run`、`go test ./...`、前端 `npm run lint && npm test`，CI（`.github/workflows/ci.yml`）会在 PR 上跑同样的检查外加 `go test -race`、`govulncheck` 和镜像构建。

## 部署与运维

- 镜像：根目录 `Dockerfile`（后端，多阶段，非 root，含 ffmpeg）、`frontend/Dockerfile`（nginx）。
- 编排：`deploy/compose.yaml`。`migrate` 服务先跑迁移，后端等它成功再启动；`backend` 健康后 `smoke` 跑冒烟。
- 探针：`/healthz` 存活、`/readyz` 就绪（MySQL、Redis 必须可用，RabbitMQ 可选）；依赖断开时 `/readyz` 返回 503。
- 优雅关停：`docker stop` 发 SIGTERM 后先停消费者，再断开 SSE，等待在途请求（默认 15 秒）后退出。
- 最小权限：应用用 `MYSQL_USER` 创建的账号，只有 `feedsystem.*` 的权限；容器以 uid 10001 运行。
- 数据库账号、JWT 密钥、各中间件密码全部来自 `.env`（见 `.env.example`），不要提交真实值。

## 目录结构

```
cmd/            程序入口：main（服务）、migrate（迁移）、e2e（冒烟）、benchmark*
configs/        配置文件
deploy/         容器化编排（compose）
frontend/       Vue 3 前端
internal/
  app/          应用组装：把各模块、中间件、后台任务接成一个 HTTP 应用
  router/       路由注册
  account/ video/ like/ comment/ social/ message/ search/ mall/ game/ moderation/
  feed/         Feed 流（缓存、翻页、热度、可选的 AI 重排）
  ai/ aichat/ aicreate/ aiprofile/ airank/ videoai/ aimetrics/   可选的 AI 能力
  mq/ worker/   RabbitMQ 封装与消费者
  middleware/   鉴权、限流、跨域、安全头、请求体上限、脱敏、访问日志
  db/           连接、GORM 日志；db/migrations/ 里是 goose 迁移
  apierror/     错误码与 HTTP 状态映射
  health/ metrics/   探针与 Prometheus 指标
  pkg/          日志、文件校验、SQL 工具、测试辅助
docs/           面试问答手册、改进清单等
```

## 相关文档

- [改进清单与验收记录](IMPROVEMENT_PLAN.md)
- [压测说明](BENCHMARK.md)、[测试计划](TESTING_PLAN.md)、[测试报告](TEST_REPORT.md)
- [面试问答手册](docs/INTERVIEW_QA.md)
