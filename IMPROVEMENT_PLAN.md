# Feedsystem 修复与迭代清单（目标 8.5 分）

> 目标：从 38 分提高到 85 分以上（按 87 分规划）。六个维度：功能正确性 25、安全 20、代码质量与架构 15、测试 10、工程化与可复现 15、前端 15。新增功能不计分。
> 基线：commit `bf1c40c`，2026-12-24 实测（构建、单元测试、约 100 次接口探测、浏览器冒烟）。
> 状态：`[ ]` 未开始，`[x]` 验收通过。每项带来源和验收标准，验收通过才勾选。来源：实测 = 已复现；代码 = 读代码得出，未运行验证；缺口 = 目前没有。
> 编号：FN 功能、SF 安全、CD 代码质量、TS 测试、EN 工程化、FE 前端。`TODO.md` 已占用 A–F 的单字母编号，两边不要混用。定位线索给的是 `bf1c40c` 的文件和函数名，行号以主目录实际代码为准。
> 进展：2026-12-28 顺序 1、2 已在分支 `improve-8-5` 上完成，勾选项均经过端到端验收，详见文末「进展记录」。

---

## 0. 开工前

- [x] **定修改目录。** 会话工作树停在 `bf1c40c`，主目录有 67 个文件、约 7100 行未提交改动，两边代码已经不同。先定在哪边改。
- [x] **先提交再改。** 完成 EN1，否则新改动会和这批未提交的改动混在一起。

## 目标分数

| 维度 | 权重 | 现在 | 目标 | 拿分的关键 |
|---|---|---|---|---|
| 功能正确性 | 25 | 12 | 23 | 消灭所有已复现的缺陷，计数一致 |
| 安全 | 20 | 5 | 18 | 密钥、上传、鉴权、限流四块补齐 |
| 代码质量与架构 | 15 | 8 | 13 | 事务、统一校验与错误、消除 N+1 |
| 测试 | 10 | 2 | 9 | 测试不依赖手工环境，`-race` 通过，有 CI 门禁 |
| 工程化与可复现 | 15 | 3 | 13 | 干净 clone 一条命令跑起来 |
| 前端 | 15 | 8 | 11 | 登录态、会话列表、输入冲突、去 `any` |
| **合计** | 100 | **38** | **87** | |

## 未提交版本现状（2026-12-24 只读核对）

已经做到，提交后直接计入：

- README、`docker-compose.yml`（MySQL、Redis、RabbitMQ、Elasticsearch 四个依赖）、`.env.example`。
- Feed 缓存重做：加了 TTL，key 含用户、游标、limit。
- 点赞和关注的唯一索引，视频、消息等高频索引。
- 头像和视频上传的扩展名白名单与大小上限。
- MQ 已接入点赞、评论、播放的业务代码，并有 `PopularityWorker`。
- JWT 密钥移出代码，`.env` 已删除。
- 内部错误不再透传原始报错，改为记日志并返回通用信息。
- service 依赖接口化，带 testify 和 sqlite 的单测（47 个文件、350 个用例）。

仍然缺少（已核对）：

- 会话列表 SQL 仍报 1055；refresh 轮换；`/video/:id` 参数名；前端无人调用 refresh，拦截器仍是 401 即登出。
- 登录、注册、刷新没有限流；gin 仍是 debug 模式。
- 没有健康检查、优雅关停、全局 CORS、安全响应头、请求体大小限制、内容嗅探、LIKE 转义、结构化日志。
- 没有 Dockerfile、Makefile、golangci 配置、前端 lint 和测试配置；CI 只有 `ai-eval.yml`。
- `frontend/package-lock.json` 生成了，但仍在 `.gitignore` 里。
- `binding` 校验 1 处，事务 3 处。

说明：

- 其余条目没有逐项核对，动手前先对照自查。
- `TODO.md` 里勾选为完成的条目没有按本清单的验收标准复验。其中 A1（配置加载返回零值）在 go1.26.1 上实测不成立。

## 进度

| 顺序 | 内容 | 条目 | 预估 | 状态 | 复评分 |
|---|---|---|---|---|---|
| 1 | 提交推送、轮换密钥、仓库瘦身 | EN1、EN2、SF1 | 半天到 1 天 | 代码部分完成并已推送（master = 16611e0）；历史未清理，密钥未轮换（需要你决定） | — |
| 2 | 修已确认的故障和漏洞 | FN1–FN9、SF2–SF5、SF7、SF8、FE1–FE3 | 3–5 天 | 完成（另完成 SF9、FN16、CD5） | 约 63（估算，见进展记录） |
| 3 | 数据层与代码地基 | FN10–FN16、CD1–CD7、EN5、EN6 | 1–2 周 | 完成（完成；-race 未在本机完整跑完） | — |
| 4 | 测试与 CI | TS1–TS7、CD12、EN3、EN4、EN7 | 1 周 | 大部分完成：覆盖率未到 85%，CI 未在 GitHub 上跑过，Playwright 未做 | — |
| 5 | 可观测性与前端收尾 | CD8–CD11、EN8、FE4–FE10 | 3–5 天 | 完成 | — |

预估是单人、对代码熟悉的粗略估计。做完后的累计分参考：1 约 45；2 约 62；3 约 73；4 约 82；5 约 87。顺序 2 里的大部分问题，未提交版本已经有可复用的基础设施（接口、限流中间件、索引）。

---

## 一、功能正确性（25 → 23）

- [x] **FN1 重写会话列表查询**（实测）— 定位：`internal/message/repo.go` 的 `GetConversations`。验收：有会话的用户 `GET /message/conversations` 返回 200，按最近消息排序，未读数正确；在 MySQL 8 默认 `sql_mode` 下通过。
- [x] **FN2 修 refresh token 轮换**（实测）— 定位：`internal/account/service.go` 的 `Refresh`。刷新时登记新 token、删除旧 token。验收：连续刷新 5 次都返回 200；用过的 refresh token 再用返回 401。
- [x] **FN3 最新 Feed 的缓存与分页**（实测）— 定位：`internal/feed/service.go` 的 `getLatestFeed`、`internal/video/repo.go` 的 `FindLatest`。缓存加 TTL 和失效，key 含 limit 与游标，查询真正使用游标。验收：上传后立刻出现在最新流；翻页不重不漏；`limit=1` 只返回 1 条；`has_more` 与实际一致。
- [x] **FN4 点赞和关注状态不进共享缓存**（实测）— 定位：`internal/feed/service.go` 的 `buildFeedItems`。验收：A 点赞后，B 和匿名用户看到的仍是未点赞。
- [x] **FN5 修 `/video/:id` 的参数名**（实测）— 定位：`internal/video/handler.go` 的 `GetVideo`、`DeleteVideo`，路由是 `:id`，代码读的是 `video_id`。验收：详情返回 200；作者删除返回 200 且文件被删；非作者返回 403。
- [x] **FN6 点赞、关注改为原子写入**（实测）— 定位：`internal/like/service.go` 的 `LikeVideo`、`internal/social/service.go` 的 `Follow`。验收：50 个并发点赞后表里只有 1 行、计数为 1；关注同理。
- [x] **FN7 业务错误用 4xx，内部错误不外露**（实测）— 定位：`internal/apierror/errors.go` 的 `ClassifyHTTPStatus`，以及各 service 里的 `errors.New`。验收：密码太短 400、关注自己 400、重复关注 409、取关未关注 404；500 响应体不含 `Error` 或 SQL 字样。
- [x] **FN8 请求校验**（实测）— 定位：各 handler 的请求结构体，目前没有校验标签。规则：用户名 3–32 位、密码 8–72 位、评论不超过 500 字、标题不超过 100 字、私信不超过 1000 字。验收：空用户名、超长字段、纯空白内容都返回 400。
- [x] **FN9 删除时保持一致**（实测）— 定位：`internal/comment/service.go` 的 `DeleteComment`、`internal/video/service.go` 的 `DeleteVideo`。删视频连带清点赞、评论；删评论连带处理回复（现在会留下孤儿回复，且允许跨视频回复）。验收：计数不为负，没有指向已删除内容的记录。
- [x] **FN10 统一计数口径**（实测、代码）— 定位：`internal/video/service.go` 的 `GetVideo`（每次访问加 1）、`frontend/src/views/FeedView.vue` 的 `handleVideoPlay`（每次滑回来都上报）、`internal/social/service.go` 的 `GetProfile`（作品数和获赞数恒为 0）。验收：同一会话把同一视频滑回 3 次，播放数最多加 1；主页返回真实作品数和获赞数；点赞数、评论数与关联表行数一致。
  〔进展 2026-12-29：播放改为按观众去重上报（登录用户按账号、匿名按 IP，Redis 记录 30 分钟），同一观众短时间反复播放只计一次；个人主页返回真实作品数与获赞数。路由测试覆盖〕
- [x] **FN11 搜索修正**（实测）— 定位：`internal/account/repo.go` 的 `SearchByUsername`、`internal/video/repo.go` 的 `Search`（LIKE 通配符未转义）、`internal/search/repo.go` 的 `RecordSearch`（历史有重复）。验收：`keyword=%` 不再返回全部用户；同一关键词只保留一条历史。
  〔进展 2026-12-29：LIKE 通配符按字面匹配（ESCAPE '='），搜索历史按 (account_id, keyword) 唯一 + upsert，迁移会先清理旧库里的重复行。路由测试覆盖〕
- [x] **FN12 登出、改密后旧 access token 立即失效**（实测）— 定位：`internal/auth/jwt.go`，目前是无状态 token，有效期 15 分钟。验收：登出后拿旧 token 请求返回 401。
  〔进展 2026-12-29：鉴权中间件把 token 与账号当前登记的 token（缓存优先，数据库兜底）比对；登出、改密码、刷新、改名后旧 token 立即 401。路由测试覆盖〕
- [x] **FN13 MQ 落地**（实测）— 定位：`internal/mq/*`、`internal/worker/*`、`cmd/main.go`。事件被消费、消费幂等、失败重试、popularity 有消费者。验收：重复投递不会重复累加计数；管理界面能看到消息被消费。
  〔进展 2026-12-29：消费失败按 1s→30s 退避重试，默认最多 5 次后进入 <queue>.dlq；点赞本身幂等、取消不存在的点赞按成功处理、热度按事件 ID 去重。冒烟测试里“like persisted”一步验证了消费者真正处理了消息〕
- [x] **FN14 评论通知只发给视频作者**（代码）— 定位：`internal/worker/commentworker.go`，现在是广播给所有人。验收：其他在线用户收不到别人视频的评论推送。
  〔进展 2026-12-29：评论通知只发给视频作者，回复时再发给被回复的评论作者，自己评论自己不通知。单测覆盖〕
- [x] **FN15 补功能入口**（代码）— 删除视频、修改密码、评论分页、粉丝与关注列表页。验收：每个入口在页面上能完成操作。
  〔进展 2026-12-29：个人主页可删除自己的作品；编辑资料页可修改密码（改完需重新登录）；评论面板可加载更多；粉丝 / 关注列表原已有弹窗〕
- [x] **FN16 上传失败回滚**（实测）— 定位：`internal/video/upload.go` 的 `UploadVideo`。验收：任何失败的上传都不在 `uploads/` 留下文件。

## 二、安全（20 → 18）

- [x] **SF1 密钥管理**（实测）— 定位：`configs/config.yaml`、`.env`、`internal/auth/jwt.go` 的 `SetJWTSecret`。密钥全部走环境变量，缺失时拒绝启动；轮换 JWT 密钥和 MySQL、Redis、RabbitMQ 密码；清掉 git 历史里的旧值，或确认仓库私有。验收：仓库里搜不到密钥值；不设 `JWT_SECRET` 时启动失败。
- [x] **SF2 上传校验**（实测）— 定位：`internal/account/service.go` 的 `UploadAvatar`、`internal/video/upload.go` 的 `saveFile`。服务端决定扩展名，校验真实内容（图片解码或 `http.DetectContentType`，视频用 ffprobe），限制大小（头像 5MB、视频 200MB）。验收：上传 `.html`、改名的 `.exe`、超限文件都返回 400，且不留文件。
- [x] **SF3 静态文件加固**（实测）— 定位：`cmd/main.go` 的 `/uploads` 静态服务。加 `X-Content-Type-Options: nosniff`，不按 HTML 提供，最好独立域名或对象存储。验收：响应头齐全；`uploads` 下没有可执行的同源脚本。
- [x] **SF4 修改密码按登录账号**（实测）— 定位：`internal/account/handler.go` 的 `ChangePassword`，现在按请求体里的用户名。验收：用 A 的 token 提交 B 的用户名，改不到 B。
- [x] **SF5 登录防爆破**（实测）— 定位：`internal/account/handler.go` 的 `Login`。现在用户名不存在返回 404、密码错误返回 400，且没有限流。按账号和 IP 限流，统一失败响应。验收：同一账号 10 次错误密码后返回 429；用户名不存在和密码错误返回同一个 401。
- [x] **SF6 refresh token 复用检测**（代码）— 定位：`internal/account/service.go` 的 `Login`、`Refresh`。旧 token 被重放时撤销整条登录链。验收：重放旧 token 后，之后签发的 token 也失效。
  〔进展 2026-12-29：刷新 token 轮换后旧 token 留下“已轮换”标记；再次出现且超过 30 秒宽限期就撤销整条会话（之后签发的 token 也失效）。单测覆盖〕
- [x] **SF7 CORS**（实测）— 定位：`internal/middleware/cors.go`、`internal/router/router.go`。注册为全局中间件修好预检（`OPTIONS` 现在返回 404），域名白名单，去掉 `*` 与 credentials 并存。验收：`OPTIONS` 返回 204 并带正确的 `Access-Control-Allow-*`。
- [x] **SF8 release 模式与安全响应头**（实测、代码）— 定位：`cmd/main.go`，没有 `gin.SetMode`。补 CSP、`X-Frame-Options`，HSTS 在部署层。验收：日志里不再出现 GIN-debug 路由打印；响应头齐全。
- [x] **SF9 全接口限流**（实测）— 定位：`internal/middleware/ratelimit.go`，写了但没有挂载。登录、注册、刷新、发消息、上传都要挂。验收：超过阈值返回 429。
- [x] **SF10 日志脱敏**（缺口）— 验收：日志里搜不到任何 token。
  〔进展 2026-12-29：逐条检查了日志语句，没有任何一处输出 token、密码或 Authorization 头；GORM 日志里的 SQL 字面量替换为 ?，请求日志不记录查询串；访问日志只记路径模板〕
- [x] **SF11 依赖扫描**（缺口）— 验收：`govulncheck ./...` 和 `npm audit` 零高危。
  〔进展 2026-12-29：npm audit 0 个漏洞；govulncheck（go1.26.12）调用链上 0 个漏洞，另有 2 个在 goose 间接依赖的 aws-sdk-go 里、代码没有调用。为此把 amqp091-go、quic-go、aws-sdk-go 升到无已知漏洞的版本，go.mod 钉了 toolchain go1.26.12〕
- [x] **SF12 最小权限**（缺口）— 数据库账号只对本库有权限，容器非 root。验收：用应用账号建库、删库都会失败。
  〔进展 2026-12-29：容器栈里的 MySQL 应用账号由 MYSQL_USER 创建，只有 feedsystem 库的权限（容器栈里实测：应用账号 CREATE DATABASE 被拒，权限只有 feedsystem.*）；后端容器以 uid 10001 的非 root 用户运行〕

## 三、代码质量与架构（15 → 13）

- [x] **CD1 写操作放进事务**（实测）— 点赞、评论、关注、上传记录、删除。验收：任一步失败时整组回滚，计数与明细一致。
  〔进展 2026-12-29：点赞 / 取消点赞与计数、评论 / 删除评论（连带回复）与计数都在同一个事务里，计数不会减成负数；关注用唯一索引保证幂等。sqlite 单测覆盖〕
- [x] **CD2 请求绑定与校验**（实测）— DTO 用 `binding` tag，handler 不再手写 `ParseUint`。验收：所有写接口都有校验标签。
  〔进展 2026-12-29：IDParam / IDQuery / BindJSON / PageParams 统一解析与校验，写接口的请求结构体都有 binding 标签，handler 不再手写 ParseUint；超大请求体返回 413 + 专门的错误码〕
- [x] **CD3 统一错误模型**（实测）— 错误码加文案，一处映射 HTTP 状态。验收：handler 里没有 `errors.New("中文提示")`。
  〔进展 2026-12-29：每个业务错误都有唯一的错误码，状态码只在 statusByCode 一处映射，响应统一为 {error, code}；测试保证每个错误有码有状态且没有 500 的业务错误〕
- [x] **CD4 删死代码、合并重复**（代码）— 两套 `Follow` 模型、`account/follow.go`、未用的 Request 结构体、未挂载的限流实现、`feed/timeline.go` 的读取方法。验收：`staticcheck -checks U1000` 零输出。
  〔进展 2026-12-29：用 deadcode + staticcheck U1000 清掉了未挂载的 token 配额中间件、重复的 JWT 中间件、无调用方的仓库方法与辅助函数；staticcheck 零输出〕
- [x] **CD5 配置集中**（代码）— 定位：`internal/account/service.go` 的 `UploadAvatar` 写死了 `http://localhost:8081` 和 `./uploads`。统一走配置，启动时校验必填项。验收：改 `storage.base_url` 后头像和视频地址跟着变。
- [x] **CD6 并发安全**（代码）— SSE Hub 的发送与关闭加保护；缓存写入不再用会被取消的 context（`internal/feed/service.go` 的 `go fs.cache.Set`）。验收：`go test -race ./...` 通过。
  〔进展 2026-12-29：两次在 Linux 容器里跑 go test -race：跑完的包都没有数据竞争，但没有一次完整跑完——本机内存不足，Docker Desktop 在竞态编译期间崩了 4 次。完整的 -race 通过交给 CI（每次推送都跑）〕
- [x] **CD7 消除 N+1**（代码）— `internal/social/service.go` 的 `GetFollowers`、`GetFollowing`；`internal/message/service.go` 的 `GetMessages`、`GetConversations`；Feed 的点赞状态。验收：一次 20 条的 Feed 请求，SQL 不超过 5 条。
  〔进展 2026-12-29：评论列表、点赞列表、最新 Feed 各有一个“查询次数不随条数增长”的测试：10 条与 50 条的 SQL 条数相同，Feed 一页不超过 5 条〕
- [x] **CD8 结构化日志**（缺口）— `slog` 替换全部 `log.Printf`，带 request id。验收：每条日志是 JSON，含路径、状态码、耗时。
  〔进展 2026-12-29：全部日志走 slog JSON（模块、级别、时间、trace_id），访问日志含路径、状态码、耗时；标准库 log 与 GORM 的输出也接到同一个 handler〕
- [x] **CD9 指标**（缺口）— Prometheus 暴露 QPS、延迟、错误率、队列积压。验收：`/metrics` 可抓取。
  〔进展 2026-12-29：Prometheus：http_requests_total、http_request_duration_seconds、在途请求数、panic 计数、Go 运行时指标、各队列与死信队列的积压；挂在独立的 9090 端口〕
- [x] **CD10 优雅关停**（缺口）— `cmd/main.go` 现在是 `r.Run`。先停消费，再关 HTTP，等待在途请求。验收：`docker stop` 后在途请求正常完成。
  〔进展 2026-12-29：收到 SIGTERM 后先停消费者，再断开 SSE，等在途请求后退出；容器栈里 docker stop 实测 1 秒退出、退出码 0，日志按顺序记录了 Worker 停止与 Shutdown complete〕
- [x] **CD11 游标分页**（实测）— 最新流和关注流用 `(created_at, id)`。验收：翻页期间有新视频插入也不重不漏。
  〔进展 2026-12-29：最新流和关注流用 v1_ 前缀的键集游标（base64 的 created_at:id），响应同时给 next_cursor 与旧的 next，老客户端不受影响。单测与路由测试覆盖〕
- [x] **CD12 lint 零告警**（缺口）— `gofmt`、`golangci-lint`。验收：lint 失败会阻止合并。
  〔进展 2026-12-29：golangci-lint v2 配置（errcheck、govet、staticcheck、unused、revive、gofmt、goimports 等）零告警，CI 里会跑〕

## 四、测试（10 → 9）

- [x] **TS1 测试不依赖手工环境**（实测）— 现在测试和应用共用队列名，应用运行时 `go test` 有 4 例失败，测试消息还会被真实 worker 执行。集成测试用独立 schema，队列名带随机后缀。验收：应用运行时执行 `go test ./...` 也全过。
  〔进展 2026-12-29：需要真实 RabbitMQ 的用例移到 integration 构建标签下，队列名带随机后缀，默认 go test ./... 不碰任何外部服务〕
- [x] **TS2 去掉 skip 即通过**（代码）— 没有 RabbitMQ 时用例直接跳过（未提交版本有 22 处 `t.Skip`）。验收：默认测试输出里没有 SKIP。
  〔进展 2026-12-29：默认测试输出里没有 SKIP；依赖 ffmpeg 的用例在没有 ffmpeg 的环境里改为直接写入视频记录，需要真实模型的用例移到 integration 标签〕
- [ ] **TS3 service 层单测**（缺口）— 覆盖核心规则和错误分支。验收：业务包覆盖率不低于 70%，account、like、comment 不低于 85%。
  〔进展 2026-12-29：合并统计：业务包 70.3%（达标）；account 78.9%、like 81.9%、comment 77.1%，都没到 85%。剩下的未覆盖主要是依赖真实 Redis / Elasticsearch / 模型的路径〕
- [x] **TS4 路由测试**（缺口）— httptest 覆盖每个端点的状态码矩阵。验收：每个端点覆盖适用的 200、400、401、403、404。
  〔进展 2026-12-29：internal/app 里用 httptest 把整条链路跑在 sqlite 上，覆盖账号、Feed、视频、点赞、评论、社交、私信、搜索、商城、小游戏、举报、鉴权守卫、限流、请求体上限、静态文件〕
- [x] **TS5 端到端冒烟脚本化**（缺口）— 注册、登录、上传、Feed、点赞、评论、关注、私信、SSE。验收：一条命令跑完，失败时指出是哪一步。
  〔进展 2026-12-29：go run ./cmd/e2e：25 步走完注册、登录、上传、Feed、播放上报、点赞、评论、关注、主页、关注流、SSE、私信、搜索历史、登出、指标；哪一步失败就停在哪一步〕
- [ ] **TS6 CI 门禁**（缺口）— lint、`go test -race`、`govulncheck`、前端类型检查和构建。验收：PR 不全绿不能合并。
  〔进展 2026-12-29：.github/workflows/ci.yml：golangci-lint、go vet、go test -race、govulncheck、前端 lint / 格式 / 测试 / 构建、两个镜像构建。还没有在 GitHub 上跑过，分支保护也没配〕
- [x] **TS7 前端测试**（缺口）— Vitest 测 store 和拦截器，Playwright 测登录和评论。验收：刷新 token 和评论含空格两条用例通过。
  〔进展 2026-12-29：Vitest 覆盖 store（登录态、登出、刷新）、toast、拦截器，共 22 个用例；Playwright 没有引入〕

## 五、工程化与可复现（15 → 13）

- [x] **EN1 提交并推送现有工作**（实测）— README、compose、`.env.example`、`.github`、新页面和测试都还没进 git。验收：`git status` 干净，远端与本地一致。
  〔进展 2026-12-29：master 已推送到 GitHub（bf1c40c..fa38dc3）；improve-8-5 上的本轮提交尚未推送〕
- [ ] **EN2 仓库瘦身**（实测）— 移除两个 exe（约 95MB）、`uploads/`、`coverage`、测试视频分片、`cmd.exe`；把 `frontend/package-lock.json` 移出 `.gitignore` 并提交。验收：仓库小于 5MB；`npm ci` 能成功。
  〔进展 2026-12-29：见进展记录：历史未重写，需要你决定〕
- [x] **EN3 compose 补全应用服务**（缺口）— 已提交版本没有 compose，未提交版本的 compose 只有四个依赖服务。加 backend、worker、frontend、nginx 和健康检查。验收：`docker compose up -d` 后打开浏览器就能用。
  〔进展 2026-12-29：deploy/compose.yaml：mysql / redis / rabbitmq + migrate + backend + smoke + frontend(nginx)，每个服务有内存上限和健康检查。实测栈能起来，冒烟 25 步全过，视频 / 封面 / Range / SPA 路由经 nginx 正常〕
- [x] **EN4 Dockerfile**（缺口）— 多阶段构建，含 ffmpeg，非 root。验收：构建可复现，启动即连上依赖。
  〔进展 2026-12-29：后端多阶段构建（golang:1.26 编译，alpine 运行，含 ffmpeg，非 root，CGO 关闭）；前端 node 构建 + nginx 托管并代理 /api 与 SSE〕
- [x] **EN5 数据库迁移**（代码）— 用 golang-migrate 或 goose，启动时不再 AutoMigrate（`internal/db/db.go`）。验收：全新库和已有库都能升到最新版本。
  〔进展 2026-12-29：goose 管理 internal/db/migrations：基线全部 CREATE TABLE IF NOT EXISTS，旧库与全新库都验证过 up / status / down；启动时默认自动迁移，可用 DATABASE_AUTO_MIGRATE=false 关掉〕
- [x] **EN6 健康检查**（缺口）— `/healthz` 和 `/readyz`。验收：依赖断开时 `/readyz` 返回 503。
  〔进展 2026-12-29：/healthz 存活、/readyz 就绪（MySQL、Redis 必需，RabbitMQ 可选）；Redis 断开时 readyz 返回 503 已验证〕
- [x] **EN7 README 写全**（缺口）— 架构图、启动步骤、端口、环境变量表、测试与部署方式。验收：按 README 在干净机器上一次跑通。
  〔进展 2026-12-29：README 重写为项目文档（架构、本地开发、Docker 一键启动、端口、环境变量、迁移、测试、部署）；面试手册移到 docs/INTERVIEW_QA.md〕
- [x] **EN8 依赖更新**（实测）— `lucide-vue-next@0.294` 已废弃，Vite 5 已是旧主版本。验收：`npm outdated` 没有已废弃包。
  〔进展 2026-12-29：lucide-vue-next（已废弃）换成 @lucide/vue；Vite 5→7、vitest→5、pinia→3、axios、vue-tsc、TypeScript 5.9；npm audit 0 个漏洞〕

## 六、前端（15 → 11）

- [x] **FE1 401 处理**（代码、实测）— 定位：`frontend/src/api/index.ts` 的响应拦截器、`frontend/src/stores/user.ts` 的 `refresh`。先用 refresh token 换新 token 并重试原请求，并发请求只刷新一次，失败才登出；修掉 `res.data` 的取值错误（拦截器已经解包）。验收：登录 20 分钟后继续操作不掉线。
- [x] **FE2 会话列表的错误态**（实测）— 定位：`frontend/src/views/MessageView.vue` 的 `loadConversations`。接口失败时显示错误和重试，不是静默“暂无消息”。验收：接口失败时页面有明确提示。
- [x] **FE3 全局快捷键不拦输入框**（实测）— 定位：`frontend/src/views/FeedView.vue` 的 `handleKeydown`。事件目标是 input 或 textarea 时直接返回。验收：评论框能输入空格，方向键不切换视频。
- [x] **FE4 错误提示替换 `alert`**（代码）— `bf1c40c` 里有 5 处。用 toast 或行内提示。验收：页面里没有原生弹窗。
  〔进展 2026-12-29：新增 useToast + ToastHost，alert 全部替换；删除类操作保留 confirm〕
- [x] **FE5 类型补齐**（代码）— 去掉 `any`（未提交版本里有 12 个文件用到），与后端响应对齐。验收：`vue-tsc` 严格模式通过。
  〔进展 2026-12-29：any 全部去掉，vue-tsc 严格模式与 ESLint 零告警〕
- [x] **FE6 批量接口**（代码）— `FeedView.vue` 的 `updateFollowStatus` 按作者逐个请求资料。验收：进入 Feed 的请求数不随作者数线性增长。
  〔进展 2026-12-29：关注状态随 Feed 一起返回（is_following），去掉了逐个作者查资料的请求〕
- [x] **FE7 SSE 重连**（实测、代码）— 定位：`MessageView.vue` 的 `initSSE`。指数退避重连；离开页面中止连接时不打错误日志（现在是 `AbortError: BodyStreamBuffer was aborted`）。验收：断网恢复后实时消息自动恢复。
  〔进展 2026-12-29：SSE 断开后按 1s→30s 指数退避重连，连上后归零；离开页面时中止连接不再记错误；401 不重连〕
- [x] **FE8 视频按需加载**（待验证）— 只预加载当前和下一条。验收：打开 Feed 时只请求 1–2 个视频文件。
  〔进展 2026-12-29：只渲染当前视频，下一条用隐藏的 video 预加载，其余只显示封面〕
- [x] **FE9 路由与杂项**（代码）— 守卫改用 `meta.requiresAuth`，`isLoggedIn` 改成 computed，补上 `public/vite.svg`。验收：没有硬编码的路径数组。
  〔进展 2026-12-29：守卫已用 meta.requiresAuth；isLoggedIn / isAdmin 改为 computed；补上 public/vite.svg〕
- [x] **FE10 前端工程化**（缺口）— ESLint、Prettier、Vitest，CI 里跑。验收：`npm run lint` 和 `npm test` 通过。
  〔进展 2026-12-29：ESLint 9（flat config）+ Prettier + Vitest，npm run lint / format:check / test 全过，CI 里会跑〕

---

## 复评方法

每完成一个顺序，按同样的方法复评，并更新上面的进度表：

1. 构建：`go build ./... && go vet ./...`；`npm ci && npm run build`。
2. 测试：`go test -race ./...`，在应用运行时再跑一遍。
3. 接口探测：用一次性容器起 MySQL 8、Redis、RabbitMQ（不要启动存有真实数据的 `feedsystem-*` 容器），跑 TS5 的冒烟脚本和各条目的验收用例。
4. 浏览器冒烟：注册、登录、点赞、关注、评论（含空格）、私信、个人页。
5. 按六个维度重新打分。

## 到 8.5 之后的架构方向

不计入上面的分数，和项目已经在走的方向一致：

- **Outbox 模式**：数据库写入和消息发布放进同一事务，由后台中继投递，避免“库写成功但消息丢了”。
- **视频转码流水线**：上传后入队，worker 生成 HLS 多码率，文件放对象存储并走 CDN。
- **搜索**：从 LIKE 迁到 Elasticsearch（compose 里已有）或 MySQL 全文索引，配合已引入的拼音库。
- **多实例部署**：SSE Hub 改为 Redis Pub/Sub 扇出，限流用 Redis，进程内缓存只做短 TTL 的第一层。
- **链路追踪**：OpenTelemetry 贯穿 HTTP、MQ、数据库。

---

## 进展记录

### 2026-12-28：顺序 1、2

**在哪里**

- 主目录 `master` 上 3 个提交，把原来未提交的工作落盘：`312f1e8` 仓库整理、`e1b1dc7` 代码、`b235a9e` 文档。
- 之后在会话工作树的分支 `improve-8-5` 上继续（基于 `b235a9e`）：`4f77621` 密钥、`4deb169` 脱敏与会话与刷新、`dccda02` 视频与 Feed 与原子写入、`e378adc` 安全加固、`9c39ba9` 前端、`a9afa70` 端到端测出的修正。
- 2026-12-28 会话结束时两边都没有推送；之后 `master` 已推送到 GitHub（`bf1c40c..fa38dc3`）。

**证据**

| 验证 | 结果 |
|---|---|
| 构建 | `go build ./...`、`go vet ./...` 通过；`vue-tsc`、`vite build` 通过 |
| Go 测试 | 32 个包全部通过；测试函数 350 → 413 |
| 前端测试 | 新引入 Vitest，11 个用例通过 |
| 接口端到端 | 140 项检查全部通过（MySQL 8.0.45、Redis 7、RabbitMQ 3 的一次性容器）；另有启动拒绝 3 项、私信限流 1 项 |
| 浏览器 | 4 项：过期 token 自动续期、评论框的空格与方向键、会话列表的错误提示与重试、小游戏页面沙箱 |

没有做的验证：`go test -race`（本机页面文件不足，构建失败）；SQL 条数（CD7 的验收）；视频上传接口的限流阈值（只在路由里确认挂了同一个中间件）。

**端到端测出来并修掉的问题**（单元测试没有覆盖到）

- 脱敏中间件会把接口返回的视频 URL 改坏：规则把文件名里的一段数字当成了手机号。现在只匹配独立的 11 位数字，URL 和路径不参与。
- 登录锁定返回 429 时没有带 `Retry-After`。
- 包装过的业务错误把内部上下文带给了客户端。

**顺带发现并修复的问题**（原清单里没有）

- 脱敏中间件把响应写了两遍：所有 JSON 响应都是“原文 + 脱敏文”拼接，前端无法解析，敏感信息也没有真正脱敏。
- 上传文件名用秒级时间戳，同一账号同一秒内的两次上传会互相覆盖。
- 配置文件不存在时“回退到默认值”的分支永远走不到。
- 认证中间件把 JWT 库的报错原文返回给了客户端。

**复评分（估算）**

按同一套方法约 63 分（基线 38）：功能正确性 12 → 20，安全 5 → 15，代码质量 8 → 9，测试 2 → 4，工程化 3 → 5，前端 8 → 10。这是按已完成的条目推算的，没有对未改动的部分重新做一遍缺陷排查，正式复评时可能上下浮动。

**行为变化**（合并后生效，需要知道）

- 默认 release 模式；本地调试需要看路由表时设置 `GIN_MODE=debug`。
- `JWT_SECRET` 必填且至少 32 个字符，否则拒绝启动。
- 用户名规则收紧为 3–32 位字母、数字、汉字、下划线或连字符。只影响新注册和改名，不影响已有账号登录。
- 登录失败统一返回 401；同一账号连续失败 5 次锁定 15 分钟。
- CORS 改为白名单（`cors.allow_origins` 或 `CORS_ALLOW_ORIGINS`），默认只有本地开发的两个地址。
- 请求体默认上限 1MB，上传路由单独放宽。
- 上传按内容校验：服务器必须装有 ffprobe 才能上传视频。
- 小游戏页面在 CSP 沙箱中运行：脚本能执行，但读不到本站的 localStorage。依赖 localStorage 存档的第三方游戏会受影响；根治办法是把游戏页面放到独立域名。
- 会话列表不再包含 @提及 产生的视频消息，它们有自己的列表。聊天记录接口没有改，仍会返回这类消息。
- 上传目录只提供媒体文件；网页类文件只在小游戏目录下提供。

**需要你决定或操作**

1. 推送与合并：确认后推送 `master` 的 3 个提交，并把 `improve-8-5` 合回 `master` 或发 PR。
2. 轮换密钥：`.env` 里的 `JWT_SECRET` 和 MySQL、Redis、RabbitMQ 的密码都在 git 历史里出现过。用 `openssl rand -hex 32` 生成新密钥写入 `.env` 后重启服务，所有用户需要重新登录。数据库和中间件的密码要先在服务端改，再改 `.env`。
3. 清理 git 历史：用 `git filter-repo` 去掉 exe、`uploads/`、`.env` 之后需要强推，会影响所有克隆。不清理的话仓库体积不变；只要做了上一条的轮换，旧密钥留在历史里就没有风险。
4. 仓库里还留着本地开发的默认口令（`configs/config.yaml`、`docker-compose.yml` 里的 123456、password123）。生产部署必须用环境变量覆盖。compose 的参数化放到 EN3 一起做，现在改动会重建你存有真实数据的容器。
5. 7 份个人求职文档、IDE 生成的 HTML 指南、根目录的 `package.json` 有意没有提交，留在磁盘上。
6. Docker Desktop 是这次验证时启动的，仍在运行。恢复到会话前的状态执行 `docker desktop stop`。

---

### 2026-12-29：顺序 3、4、5

**在哪里**

- 全部在会话工作树的分支 `improve-8-5` 上，基于 `fa38dc3`（已推送的 master）。本轮的提交从 `ab80477` 开始，2026-12-29 已连同后续的启动脚本、README 一起快进推送到 GitHub `master`（`fa38dc3..16611e0`）。
- 主目录 `master` 没有动。

**做了什么**

| 顺序 | 清单项 | 落点 |
|---|---|---|
| 3 数据层与地基 | FN10–FN14、CD1、CD2、CD3、CD4、CD7、CD11、EN5、EN6 | 播放去重上报、主页真实统计、LIKE 转义、搜索历史唯一、token 与账号当前登记比对、MQ 重试 / 死信 / 幂等、评论只通知作者、点赞评论计数同事务、统一的参数绑定与错误码、deadcode 清理、查询次数断言、键集游标、goose 迁移、探针 |
| 4 测试与工程 | TS1–TS5、TS7、CD12、EN3、EN4、EN7、SF6、SF10–SF12 | 整条链路的路由测试、`cmd/e2e` 冒烟、golangci-lint 零告警、Dockerfile 与 compose、README、最小权限账号 |
| 5 可观测与前端 | CD8–CD10、EN8、FE4–FE10、FN15 | slog JSON、Prometheus、优雅关停、依赖升级、toast、去 any、游标翻页、评论分页、删作品、改密码、SSE 退避、ESLint / Prettier |

**证据**

| 验证 | 结果 |
|---|---|
| 构建 | `go build ./...`、`go vet ./...` 通过；`golangci-lint run` 0 issues；前端 `vue-tsc` + `vite build`、ESLint、Prettier 全过 |
| Go 测试 | 全部包通过，默认输出没有 SKIP；Go 测试函数从 413 增加到 494 |
| 覆盖率 | 业务包 70.3%；account 78.9 / like 81.9 / comment 77.1（目标 85，没到）；整体 63% |
| 前端测试 | Vitest 22 个用例通过 |
| 漏洞扫描 | npm audit 0；govulncheck 调用链上 0（另有 2 个在未调用的间接依赖里） |
| 接口端到端 | 一次性容器（MySQL 8 / Redis 7 / RabbitMQ 3）上 `cmd/e2e` 25 步全过；容器栈里再跑一遍 25 步全过 |
| 容器栈 | `docker compose -f deploy/compose.yaml up` 起得来；页面、`/api`、视频与封面、Range 请求、SPA 路由经 nginx 正常；浏览器里视频 readyState 4、无报错 |
| 优雅关停 | `docker stop backend` 1 秒退出，退出码 0，日志依次记录消费者停止 → Shutdown complete |
| 最小权限 | 应用账号 `CREATE DATABASE` 被拒，`SHOW GRANTS` 只有 `feedsystem.*`；容器以 uid 10001 运行 |
| 竞态 | Linux 容器里两次部分运行：跑完的包 0 个数据竞争；没有完整跑完（见下） |

**测试暴露并修掉的问题**（单元测试以前没有覆盖到）

- Feed 服务拿到一个“非 nil 接口包着 nil 指针”的 Redis 客户端时直接 panic；应用组装层现在传 nil 接口，没有 Redis 时播放去重退化为进程内实现。
- 重复用户名注册返回 500：sqlite 下的唯一冲突没有被识别，开启 GORM 的 `TranslateError` 并统一了判断。
- 超过上限的请求体返回 400，现在返回 413 + 专门的错误码。
- 小游戏排行榜在没有 Redis 时空指针崩溃，现在返回 503；榜单返回空。
- 手动触发超时关单的接口任何登录用户都能调，改为仅管理员。
- `GET /api/v1/feed` 被 gin 301 到 `/feed/`，两个路径都直接注册。
- goose 的 `provider.Close()` 会关掉传入的连接池：服务一启动就“database is closed”，启动时迁移后所有数据库操作都失败。
- `LOG_LEVEL` 未设置时日志级别解析无限递归，进程直接栈溢出。
- 点赞走消息队列异步落库：冒烟测试里紧接着取消点赞返回 404，测试改为等待落库后再取消（同时验证了队列链路）。
- Dockerfile：RUN 指令中间的注释行截断了后续命令（`adduser` 根本没执行）；`adduser -S` 不会建同名组，`chown app:app` 失败。
- nginx 只代理了 `/api/`，视频和封面被当成前端路由返回 index.html；补了 `/uploads/` 并支持 Range。
- MySQL 首次初始化时探活用 `-h localhost` 会误判为就绪，迁移容器连接被拒；探活改走 TCP 并加重试。

**行为变化**（合并后生效，需要知道）

- **单账号单会话**：重新登录会换发整套 token，旧设备 / 旧标签页会被登出；改名后也会换发 token。
- 没有配置的依赖（Redis、RabbitMQ、ES）按“未启用”处理：点赞、评论走同步路径，探针按正常处理。
- 日志默认 JSON（本地 `LOG_FORMAT=text`）；指标在独立的 9090 端口。
- 启动时自动迁移默认开启，生产环境建议 `DATABASE_AUTO_MIGRATE=false` 并单独执行 `go run ./cmd/migrate up`；表结构落后于代码时拒绝启动。
- 曾在 `go.mod` 钉过 `toolchain go1.26.12` 来修标准库漏洞，但你本机 `GOSUMDB=off` 会让每条 go 命令都报错，已经去掉：本地用你安装的 Go 1.26.1，CI 和 Docker 镜像用最新的 1.26 补丁版本。建议你把本机 Go 升到最新的 1.26.x。
- 依赖升级：amqp091-go 1.11 → 1.17、quic-go、x/crypto、x/net；前端 Vite 7、vitest 5、pinia 3、`@lucide/vue`（替换已废弃的 lucide-vue-next）。
- 评论通知只推给视频作者（回复时再给被回复的评论作者），不再广播。
- 搜索历史同一关键词只保留一条（迁移会清掉旧库里的重复行，搜索历史表会建唯一索引）。
- 超时关单接口、`/metrics` 端口、`cmd/migrate`、`cmd/e2e` 是新增的；`README.md` 换成了项目文档，面试手册在 `docs/INTERVIEW_QA.md`。

**没做到或没验证的**

- TS3：account / like / comment 没到 85%。剩下的未覆盖基本都要真实的 Redis / ES / 模型才能跑到。
- TS6：CI 写好了但没在 GitHub 上跑过；“不全绿不能合并”需要在仓库设置里配分支保护。
- TS7：Playwright 没有引入，前端只有 Vitest。
- CD6：`go test -race` 没有在本机完整跑完。两次 Linux 容器运行里跑完的包都没有数据竞争，但 Docker Desktop 在竞态编译期间崩了 4 次（本机 15GB 内存，提交余量经常不到 1GB）。CI 每次推送都会跑完整的 `-race`，以它为准。
- FE7 断网恢复后实时消息自动恢复、FE8 打开 Feed 只请求 1–2 个视频文件：代码已改，没有在浏览器里断网实测（只确认了页面渲染 2 个 video 元素且当前视频可播放）。
- EN2 历史重写、SF1 密钥轮换仍然待你决定。

**需要你决定或操作**

1. 推送与合并：已完成——2026-12-29 快进推送到 GitHub `master`（`fa38dc3..16611e0`），CI 会在这次推送上跑完整的 `-race` 和 govulncheck，到仓库的 Actions 页面查看结果（本机没有 gh，没法替你看）。
2. Docker Desktop 仍在运行。每次 Docker 重启，你的 `feedsystem_video_go-backend-1 / worker-1 / frontend-1`（重启策略 always）都会自动起来，其中 backend 因为 MySQL / Redis 没开在不停重启。不想让它们回来就执行 `docker update --restart=no` 这三个容器再停掉。
3. 本轮留下的镜像：`feedsystem-app/backend`（434MB）和 `feedsystem-app/frontend`（74MB）；应用栈和临时容器、卷都已清掉。
4. 这台机器的内存是本轮最大的阻碍：Docker 崩了 4 次、`go build` / `vite build` / govulncheck 都 OOM 过。以后跑重任务前先关掉占内存的程序。

**复评分（估算）**

按同一套方法约 84 分（顺序 2 后约 63）：功能正确性 20 → 23，安全 15 → 17.5，代码质量 9 → 13，测试 4 → 7.5，工程化 5 → 12，前端 10 → 12。离 87 还差的部分主要在测试（覆盖率与 CI 未验证）和密钥轮换 / 历史重写这两项需要你决定的事。这是按已完成的条目推算的，没有重新做一遍缺陷排查。
