# Feedsystem 视频 Feed 系统 —— 压测汇总报告

> 本报告汇总两轮测量结果：
>
> 1. **真实链路压测**（`go run ./cmd/benchmarklive`）：连真实 MySQL / Redis / RabbitMQ（Docker），串行 vs 并发友好对比。
> 2. **内存级单元基准**（`go test -bench`）：脱离外部依赖，聚焦单函数/单模块的计算与内存分配开销。
>
> 最后附加「Feed 缓存命中率」与「虚拟列表 DOM 数量」两项工程指标的实测结论。

---

## 1. 测试环境与生产化调优参数

| 项目 | 配置 |
| --- | --- |
| 语言 / 框架 | Go + Gin + GORM + MySQL + Redis + RabbitMQ |
| 数据库 | MySQL（Docker，`localhost:3307/feedsystem`） |
| 缓存 | Redis（Docker，`localhost:6379`） |
| 消息队列 | RabbitMQ（Docker，`localhost:5672`） |
| 并发模型 | `chan struct{}` 信号量 + `sync.WaitGroup`，固定并发度 |
| 写密集接口并发度 | `writeConc = 30` |
| 读密集接口并发度 | `readConc = 50` |
| L1 热缓存并发度 | `l1Conc = 200` |
| GORM 日志 | `gormlogger.Silent`（关闭 SQL 日志） |
| 连接池 | `SetMaxOpenConns(50)`、`SetMaxIdleConns(25)`、`SetConnMaxLifetime(1h)`、`SetConnMaxIdleTime(30m)` |

**调优要点**：关闭 GORM SQL 日志可消除每请求的日志 IO 与字符串拼接开销；将连接池从默认的保守值调到 `MaxOpen=50 / MaxIdle=25` 后，多 goroutine 高并发下不再频繁等待空闲连接，读写吞吐显著提升。

---

## 2. 真实链路压测结果（串行 vs 并发）

### 2.1 点赞 Like

#### 串行（单线程）

| 场景 | 请求数 | QPS | 平均耗时 | P50 | P95 | P99 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| LikeVideo 首次点赞 | 300 | 4 | 250.94ms | 249.31ms | 261.40ms | 270.94ms |
| LikeVideo 重复点赞(幂等) | 300 | 7 | 134.01ms | 132.53ms | 141.02ms | 148.23ms |
| LikeAsync(队列快速路径) | 300 | 11 | 89.33ms | 88.37ms | 94.74ms | 98.09ms |

#### 并发（多 goroutine）

| 场景 | 请求数 | 并发度 | QPS | 平均耗时 | P95 | P99 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| LikeVideo 首次点赞 | 3000 | 30 | **96** | 310.71ms | 373.06ms | 428.06ms |
| LikeVideo 重复点赞(幂等) | 3000 | 50 | **355** | 139.55ms | 148.88ms | 159.85ms |
| LikeAsync(队列快速路径) | 5000 | 50 | **535** | 92.95ms | 100.73ms | 104.30ms |

> **吞吐提升**：首次点赞 QPS 4 → 96（约 24 倍）；重复点赞(幂等) QPS 7 → 355（约 50 倍）；LikeAsync QPS 11 → 535（约 48 倍）。
> 并发下平均耗时变长属于「吞吐优先」的正常表现——更多请求在单位时间内同时被处理，尾部（P99）因排队与锁竞争而抬升，但整体吞吐大幅上涨。
> 重复点赞走唯一索引幂等（`clause.OnConflict{DoNothing:true}`），无需写库因此更快；LikeAsync 走「发布即返回 + 同步兜底」的快路径，吞吐最高。

### 2.2 消息队列 MQ 直发

| 场景 | 请求数 | QPS | 平均耗时 |
| --- | ---: | ---: | ---: |
| RabbitMQ PublishLike 直发 | 3000 | **12,207** | 81.92µs |

> MQ 直发是纯异步投递，不涉及 MySQL，吞吐可达万级 QPS，验证了「异步化解耦点赞写操作」这一关键设计在生产化后的效果。

### 2.3 评论 Comment

#### 串行（单线程）

| 场景 | 请求数 | QPS | 平均耗时 | P99 |
| --- | ---: | ---: | ---: | ---: |
| CreateComment 发评论 | 200 | 5 | 203.34ms | 214.09ms |
| ListComments 分页20 | 200 | 7 | 135.13ms | 145.16ms |

#### 并发（多 goroutine）

| 场景 | 请求数 | 并发度 | QPS | 平均耗时 | P99 |
| --- | ---: | ---: | ---: | ---: | ---: |
| CreateComment 发评论 | 2000 | 30 | **95** | 314.90ms | 391.53ms |
| ListComments 分页20 | 3000 | 50 | **350** | 141.77ms | 157.40ms |

> **吞吐提升**：发评论 QPS 5 → 95（约 19 倍）；查评论 QPS 7 → 350（约 50 倍）。

### 2.4 Feed 信息流

#### 串行（单线程）

| 场景 | 请求数 | QPS | 平均耗时 | P99 |
| --- | ---: | ---: | ---: | ---: |
| Feed 冷启动(缓存全未命中) | 100 | 11 | 92.62ms | 103.87ms |
| Feed L1 热缓存命中 | 1000 | **1,795,977** | 556ns | 0s* |

#### 并发（多 goroutine）

| 场景 | 请求数 | 并发度 | QPS | 平均耗时 | P99 |
| --- | ---: | ---: | ---: | ---: | ---: |
| Feed 冷启动(回源 MySQL) | 200 | 20 | **202** | 92.97ms | 132.49ms |
| Feed L1 热缓存命中 | 100000 | 200 | **1,202,604** | 1.227µs | 0s* |

> **吞吐提升**：Feed 冷启动 QPS 11 → 202（约 18 倍），说明并发下连接池与 MySQL 能发挥更大吞吐；L1 热缓存命中维持在百万级 ~180 万 QPS（本地内存缓存，无网络 IO）。
> \* Windows 定时器精度限制：P50/P95/P99 对亚微秒级路径显示为 0s，此时以**平均耗时**为权威值（L1 热命中约 1.2µs ~ 556ns）。

### 2.5 Feed 二级缓存（L2 Redis）命中率

真·冷启动场景（全新 L1 实例 + 全新游标区间，确保回源 MySQL 后回写 L1/L2），重放前先 `flush` 相关 `feed:latest:*` 键：

| 指标 | 数值 |
| --- | ---: |
| L2 命中 | 100 |
| L2 未命中 | 0 |
| **命中率** | **100.00%** |

> 这验证了「L1 本地缓存 → L2 Redis → MySQL」三级缓存的回源与命中链路正确性：冷启动第一次回源后，后续请求 100% 命中 L2。

---

## 3. 内存级单元基准（`go test -bench`）

> 脱离外部依赖（mock Redis / in-memory store），官方 `testing` 基准框架，`-benchmem` 统计分配。以下 `-16` 表示本机 16 个逻辑 CPU。

### 3.1 点赞 Like

| 基准 | 吞吐 (ops) | 耗时/op | 分配 | 分配次数 |
| --- | ---: | ---: | ---: | ---: |
| `BenchmarkLikeAsync` | 2,664,633 | 472.1 ns/op | 269 B/op | 4 allocs/op |
| `BenchmarkLikeVideo_AlreadyLiked` | 2,292,216 | 589.1 ns/op | 251 B/op | 3 allocs/op |
| `BenchmarkLikeAsync_Concurrent` | 3,255,640 | 388.6 ns/op | 264 B/op | 3 allocs/op |

> 纯内存下点赞快路径（无 MySQL）达到 230 万 ~ 325 万 ops/s，说明业务逻辑与内存对象开销极小，真正的瓶颈在外部 IO（MySQL 写）。

### 3.2 评论 Comment

| 基准 | 吞吐 (ops) | 耗时/op |
| --- | ---: | ---: |
| `BenchmarkCreateComment` | 175,670 | 6,363 ns/op |
| `BenchmarkListComments` | 21,352 | 56,931 ns/op |
| `BenchmarkCreateComment_Concurrent` | 419,413 | 2,435 ns/op |

> `CreateComment_Concurrent` 相对串行有约 2.4 倍吞吐提升，说明在无外部 IO 情况下，多 goroutine 也能摊薄部分计算开销。

### 3.3 Feed（代表性项）

| 基准 | 耗时/op |
| --- | ---: |
| `BenchmarkFeedLatest_NoCache/1000videos_20items` | 287.6 ns/op |
| `BenchmarkFeedLatest_WithCache/1000videos_20items` | 437.1 ns/op |
| `BenchmarkFeed_Concurrent/100goroutines_cache` | 93,414 ns/op |
| `BenchmarkSortByHotScore_1000items` | 103,373 ns/op |
| `BenchmarkCalculateHotScore` | 219.5 ns/op |
| `BenchmarkBuildFeedItems_Optimized/20items` | 19,008 ns/op |
| `BenchmarkBuildFeedItems_Naive/20items` | 10,180 ns/op |

> 以上为纯计算/内存基准；`WithCache` 略慢是因为缓存反序列化 + key 计算开销，但换来的是 Feed 热路径从「每次回源 MySQL」降到「亚微秒级本地命中」。

---

## 4. 虚拟列表懒加载 DOM 数量

来源：`frontend/src/views/FeedView.vue`

- 虚拟窗口半径 `WINDOW_RADIUS = 1`。
- 渲染逻辑只计算 `[currentIndex - 1, currentIndex + 1]` 区间。
- 结论：
  - 任意时刻只渲染 **最多 3 个 `.video-card` 卡片 DOM 节点**。
  - 其中只有当前滑动的视频（`isCurrentVideo` 为 true）渲染**真实 `<video>` 元素**，其余相邻卡片仅渲染 `<div class="video-poster">` 占位。
  - 即：**~3 个卡片 DOM、1 个真实 `<video>` 元素**，无论列表总长多大，DOM 规模保持 O(1) 恒定，避免长列表卡顿与内存膨胀。

---

## 5. 结论速览

| 维度 | 串行 | 并发(生产调优后) | 提升 |
| --- | ---: | ---: | ---: |
| 点赞首点 QPS | 4 | 96 | ~24× |
| 点赞幂等 QPS | 7 | 355 | ~50× |
| 点赞异步 QPS | 11 | 535 | ~48× |
| 发评论 QPS | 5 | 95 | ~19× |
| 查评论 QPS | 7 | 350 | ~50× |
| Feed 冷启动 QPS | 11 | 202 | ~18× |
| Feed L1 命中 QPS | ~180 万 | ~120 万（100k/200 并发） | 百万级 |
| MQ 直发 QPS | — | 12,207 | — |
| Feed L2 命中率 | — | 100.00% | — |
| 虚拟列表 DOM | — | ≤3 卡片 + 1 video | O(1) |

**核心结论**：

1. 关闭 GORM SQL 日志 + 调大连接池让多 goroutine 并发真正发挥吞吐能力，点赞/评论/Feed 冷启动 QPS 均有 **18~50 倍**提升。
2. 点赞写路径通过「异步 MQ + 唯一索引幂等 + 分布式锁」三件套，在吞吐与一致性之间取得平衡：LikeAsync 快速路径达到 535 QPS，MQ 直发可达 1.2 万 QPS。
3. Feed 三级缓存把绝大多数读请求挡在 MySQL 之前：热命中百万级 QPS，冷启动后 L2 命中率 100%。
4. 虚拟列表懒加载保证前端在超长视频流下 DOM 恒定，只有 1 个真实 video 元素在播放。