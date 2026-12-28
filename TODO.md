# Feedsystem 代办清单（Backlog）

> 本清单 = 代码审查发现的「优化/修复点」+ 三个新增业务需求，按优先级合并排序。
> 状态说明：`[ ]` 未开始，`[x]` 已完成。每项都标注了定位线索（文件/行号）与建议方向。

---

## A. 修复与优化（P0 · 必修）

- [x] **A1 修复配置加载 return 顺序 bug** — [loadconfig.go:L102-L103](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/config/loadconfig.go#L102-L103)
  现在 `return cfg, usedDefault, v.Unmarshal(&cfg)` 因 Go 求值顺序返回零值 Config。改为先 `err := v.Unmarshal(&cfg)` 再 return。
- [x] **A2 Feed 缓存 key 引入 accountID，修复 IsLiked 跨用户串号** — [service.go:L168-L196](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/feed/service.go#L168-L196)、[L345-L348](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/feed/service.go#L345-L348)
  `feed:latest:%d` / `feed:hot` 不含 accountID，命中后不会按当前用户重算 IsLiked。把 accountID 纳入 key，或命中后对 IsLiked 做批量补算。
- [x] **A3 Feed 缓存 key 引入 limit，修复分页语义** — [service.go:L169-L172](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/feed/service.go#L169-L172)
  缓存只按 cursor，不同 limit 互相污染、HasMore 恒 true、Next 跳页。key 需含 limit。
- [x] **A4 RabbitMQ Channel 创建失败时关闭 conn** — [client.go:L27-L30](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/mq/rabbitmq/client.go#L27-L30)
  `conn.Channel()` 失败直接 return，泄漏已建立的连接。补 `conn.Close()`。
- [x] **A5 Feed 缓存回写改有界 worker / singleflight** — [service.go:L140-L146](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/feed/service.go#L140-L146)
  每次 miss 都起裸 goroutine，击穿下无上限、无 recover、割断 ctx。改用有界池 + singleflight 防穿透。
- [x] **A6 移除硬编码 JWT secret / 中间件明文凭据，梳理 .gitignore** — [jwt.go:L21-L35](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/auth/jwt.go#L21-L35)、[config.yaml](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/configs/config.yaml)、[.env](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/.env)
  去掉随机失败时的固定回退密钥；真实口令移出仓库；`.env` 加入 `.gitignore`。

## B. 修复与优化（P1 · 中危，建议尽快）

- [x] **B1 Unlike/Unfollow 补分布式锁，与 Like/Follow 对称** — [like/service.go:L143-L169](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/like/service.go#L143-L169)、[social/service.go:L108-L121](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/social/service.go#L108-L121)
- [x] **B2 锁获取失败不要静默降级为无锁执行** — [like/service.go:L58-L62](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/like/service.go#L58-L62)、[social/service.go:L36-L61](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/social/service.go#L36-L61)
  `return nil, nil` 改为快速失败返回错误。
- [x] **B3 热搜计数改原子更新** — [search/repo.go:L42-L61](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/search/repo.go#L42-L61)
  `count=count+1` 或 `ON DUPLICATE KEY UPDATE`，消除「先查后写」并发丢失。
- [x] **B4 消除 buildFeedItems 的 N+1（ExistsLike）** — [service.go:L338-L348](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/feed/service.go#L338-L348)
  收集 videoIDs 后 `WHERE account_id=? AND video_id IN (?)` 一次查出。
- [x] **B5 关注/粉丝列表批量查用户，去循环查库** — [social/service.go:L136-L147](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/social/service.go#L136-L147)、[L165-L176](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/social/service.go#L165-L176)
- [x] **B6 补高频查询索引**（视频 author/created_at、评论 video_id/account_id、消息 from/to/is_read、关注 target_id）
- [x] **B7 MQ 消费失败不 Ack / 序列化失败走 Nack 或死信** — [like_mq.go:L71-L80](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/mq/like/like_mq.go#L71-L80)（comment/popularity 同款）
- [x] **B8 打通 commentMQ 生产者、启动 popularityMQ 消费或移除** — [main.go:L149-L157](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/cmd/main.go#L149-L157)
- [x] **B9 改密接口绑定 token 身份，而非 body 的 username** — [account/handler.go:L77-L89](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/account/handler.go#L77-L89)
- [x] **B10 错误响应不再透传 err.Error()** — [errors.go:L72-L88](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/apierror/errors.go#L72-L88)
  对内打日志，对外统一「internal error」。
- [x] **B11 上传增加扩展名白名单 / 大小 / MIME 校验，收敛静态托管** — [main.go:L204-L205](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/cmd/main.go#L204-L205)、[upload.go](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/video/upload.go)
- [x] **B12 限流 map 与 Feed L1 本地缓存加上限 + 过期清理** — [ratelimit.go:L26-L49](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/middleware/ratelimit.go#L26-L49)、[service.go:L61-L91](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/feed/service.go#L61-L91)

## C. 修复与优化（P2 · 低危 / 打磨）

- [x] **C1 SSE Hub 加优雅退出、recover 记录日志** — [ssehub.go:L38-L42](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/sse/ssehub.go#L38-L42)
- [x] **C2 MQ worker Run(ctx) 监听 ctx.Done + 断线重连** — [likeworker.go:L23-L46](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/worker/likeworker.go#L23-L46)
- [x] **C3 上传失败清理孤儿文件**（封面/io.Copy 失败路径）— [upload.go:L45-L63](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/video/upload.go#L45-L63)、[L131-L140](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/video/upload.go#L131-L140)
- [x] **C4 点赞 Redis 计数与 DB 计数对齐口径**（初始化/过期回填）— [like/service.go:L122-L135](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/like/service.go#L122-L135)
- [x] **C5 extractMentions 正则提升为包级 var** — [comment/service.go:L264-L278](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/comment/service.go#L264-L278)
- [x] **C6 登录链路合并重复 FindByUsername**
- [x] **C7 锁重试循环复用 time.Timer** — [redis/client.go:L149-L153](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/middleware/redis/client.go#L149-L153)

---

## D. 新功能 1：私信「视频消息」模块（@相关）

> 目标：某用户在其他用户视频下 @了我，能在私信的「视频消息」分组里看到该视频消息与 @内容；点击跳转该视频，并可定位到那条 @评论。

- [x] **D1 扩展 Message 数据模型**
  在 [message/entity.go](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/message/entity.go) 增加 `Type`(text/video_mention)、`VideoID`、`CommentID`、`Title`/`CoverURL` 冗余字段 + 迁移。
- [x] **D2 增强 @解析：username → accountID 映射**
  现有 [extractMentions](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/comment/service.go#L264-L278) 只产出 username 字符串，需新增按 username 批量解析到 accountID。
- [x] **D3 评论创建后生成「视频消息」记录**
  [CreateComment](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/comment/service.go#L35) 成功后，为每个被 @用户落一条 message（type=video_mention，含 video_id/comment_id/content）。
- [x] **D4 私信列表新增「视频消息」分组查询**
  message repo/service 增加按 `type=video_mention` + 接收者的查询与未读统计。
- [x] **D5 前端私信页加视频消息列表**
  展示视频封面、用户、@内容；点击进入视频。
- [x] **D6 跳转视频 + 定位到 @评论处**
  视频详情页接收 `comment_id` 参数，滚动/高亮定位到该评论锚点。
- [x] **D7 已读/未读状态闭环**
  复用 MarkAsRead，视频消息标记已读。

## E. 新功能 2：评论 @ 在线实时弹窗提示

> 目标：用户在线时，顶部弹出「某人@了你：消息内容」；点击跳转该视频并定位到该 @评论。

- [x] **E1 评论 @后触发 SSE 定向推送**
  在 E/D2 解析出被 @者 accountID 后，复用 [SendTo](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/internal/sse/ssehub.go#L167) 推送 `Notification{type:"mention", ...}`（含 video_id、comment_id、content）。
- [x] **E2 前端订阅 SSE 并弹顶部提示**
  收到 `mention` 事件弹「某人@了你："内容"」气泡；点击关闭/跳转。
- [x] **E3 点击跳转视频 + 定位 @评论**
  复用 D6 的 video_id + comment_id 定位能力。
- [x] **E4 离线补偿**
  离线/推送失败时依赖 D3 落库的视频消息，上线后从私信视频消息模块拉取未读。

## F. 新功能 3：商城系统（优先级最低，最后做）

> 目标：用户可上架商品、设置价格/数量等；按高并发（百万级）一致性要求设计。

- [x] **F1 领域建模**
  商品表（seller_id/标题/描述/价格/库存/状态）、订单表、订单明细表，含迁移文件。
- [x] **F2 上架/编辑/下架接口**
  卖家归属校验（IDOR 防护），商品状态机。
- [x] **F3 下单扣库存的高并发一致性**
  方案选型：乐观锁（version）、悲观锁、Redis 预扣 + MQ 异步落库、`库存>0` 条件更新防超卖、唯一约束防重复下单。
- [x] **F4 订单幂等与状态机**
  防重复提交（幂等键），订单状态流转（待支付/已支付/取消/超时关单）。
- [x] **F5 高并发架构**
  商品/库存缓存、下单请求限流 + MQ 削峰、数据库连接池调优、可选分库分表预案。
- [ ] **F6 压测与数据一致性验证**
  并发超卖测试、库存归零测试、延迟/回滚补偿，接入既有压测脚本体系。

---

## 建议执行顺序

1. **先清 P0（A1~A6）**：正确性与资源泄漏硬伤，改动小、风险低。
2. **再做 P1（B 组）**：并发正确性、N+1/索引、MQ 可靠性。
3. **接着做新功能 1+2（D、E）**：二者共享「@解析 / 视频消息 / 定位跳转」底层能力，应一起设计一起做。
4. **P2（C 组）** 与 **商城（F 组）** 最后穿插推进，商城定为长期攻坚项。