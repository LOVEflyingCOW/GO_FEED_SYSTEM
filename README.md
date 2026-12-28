# 项目面试问答手册（Interview QA Handbook）

> 基于简历中的两个项目经验整理：
> 1. **ReAct Agent 智能知识库问答系统**（2025.11 - 2026.01）
> 2. **Feed 流视频系统**（2026.02 - 至今）

本手册按"项目 → 主题 → 问题 → 参考答案"的结构组织，每个问题都聚焦于面试官**基于简历描述大概率会追问**的细节。适合面试前 1~3 天速记。

---

## 通用高频问题（两个项目都会被问到）

### G1. 为什么两个项目都用 SSE，不用 WebSocket？

**SSE vs WebSocket 对比：**

| 维度 | SSE | WebSocket |
| --- | --- | --- |
| 连接方向 | 单向（服务端 → 客户端） | 全双工双向 |
| 协议 | 基于 HTTP/HTTPS，一条普通 HTTP 连接升级为长连接 | 独立协议（ws:// / wss://） |
| 自动重连 | `EventSource` 原生支持自动重连 + `Last-Event-ID` | 需自行实现重连逻辑 |
| 文本/二进制 | 仅文本 | 文本 + 二进制 |
| 代理/负载均衡 | 更容易穿过普通 HTTP 代理（只需配置超时） | 需要代理支持 `Upgrade: websocket` |
| 实现复杂度 | 低，后端写响应 flush 即可 | 中高，需维护连接状态、心跳、路由 |

**项目中的选择理由：**
- 知识库项目：LLM 流式输出典型的"服务端单向推送"，SSE 足够。
- Feed 流项目：私信通知、新评论提示、点赞数刷新都是推送场景，不需要双向高频交互。
- 如果未来有实时协作编辑、多人在线视频互动等需求，再考虑 WebSocket。

---

### G2. 为什么两个项目都引入 MQ 异步？同步写不行吗？

**同步写的问题：**
1. **接口响应慢**：DB 写操作 + 磁盘 I/O 会把接口 P99 拉到几百 ms。
2. **抗峰值差**：热点事件（热门视频被疯狂点赞）会瞬间打满 DB 连接池。
3. **不可控**：数据库没有"削峰填谷"能力，流量冲过来就直接倒。

**引入 MQ 的收益：**
- **削峰填谷**：MQ 当缓冲，消费者按自己的节奏消费。
- **解耦**：接口只负责发消息，不关心"谁来写 DB"。
- **可水平扩展**：消费者可以多实例部署，处理能力随流量扩容。
- **容错**：消费失败可重试 / 入死信队列，不会丢数据。

---

## 🔵 项目 1：ReAct Agent 智能知识库问答系统

**技术栈**：Python / FastAPI / Chroma / Redis / SSE + Vue3 / TS / CSS

**关键词**：RAG + ReAct、Embedding、工厂模式多模型切换、滑动窗口重叠分块、批量向量化、RabbitMQ 异步、双模式自动降级、SSE 流式输出、Redis 会话持久化

---

### R1. RAG 完整链路：用户提交问题到看到答案

**完整数据流：**

```
用户输入 question
    │
    ▼
前端 POST /chat（带 sessionId）
    │
    ▼
后端：
  1. Embedding 模型把 query 转向量（常见维度：768 / 1536）
  2. Chroma 向量库 ANN 检索 Top-K（K = 5 ~ 20），可选 metadata 过滤
  3. 组装 prompt：
     system: "你是一个基于知识库的助手。以下是检索到的相关片段：
               [doc1] ...
               [doc2] ...
               请根据片段回答，没找到则说不知道。"
     user:   question
  4. ReAct 多轮推理循环：
     LLM 产出 thought/tool_call
     └─→ 若调用工具（知识库检索/计算器/web search/函数调用）
          └─→ 执行工具，把结果塞回 messages
     └─→ 再调 LLM
     └─→ 直到输出 final answer 或达到 max_turns（通常 4~8）
  5. 用 SSE 流式输出每个 chunk
  6. 把 (user, assistant) 追加到 Redis 会话历史
    │
    ▼
前端 SSE `data:` 行增量渲染，最终显示完整回答
```

**易阻塞点 / 优化点：**
- Embedding 调用（若用远程模型会加延迟）。
- LLM 首 token 延迟（TTFT）。
- 向量库召回（文档多了耗时上升），考虑建索引 + 分 collection。
- **上传文档**必须走异步队列（否则大文档会把上传接口卡住）。

---

### R2. 工厂模式实现多模型切换

**接口定义（Go 风格示例，Python 用 Protocol/ABC）：**

```
┌──────────────────────────────────────────────────────────┐
│                    LLMProvider 接口                       │
│                                                          │
│  Chat(ctx, messages, config)    -> (response, error)     │
│  ChatStream(ctx, messages, config) -> (<-chan Chunk, err)│
│  Name() -> string                                         │
└──────────────────────────────────────────────────────────┘
             ▲               ▲               ▲
             │               │               │
  ┌──────────┴───┐  ┌────────┴────┐  ┌───────┴──────────┐
  │ OpenAIProvider│  │ AnthropicProvider │ │ DeepSeekProvider │
  │  内部转 OpenAI │ │  内部转 Anthropic  │ │ 内部转 DeepSeek   │
  │  API 格式     │ │  Messages API 格式 │ │  API 格式       │
  └──────────────┘  └───────────────┘  └─────────────────┘
             ▲
             │
  ┌──────────┴─────────────┐
  │ LLMProviderFactory     │
  │ create(name) -> Provider │
  │ 内部注册机制 map        │
  └────────────────────────┘
             ▲
             │
        业务层（只依赖接口）
```

**关键设计：**

1. `ChatConfig` 只放**通用字段**：temperature、top_p、max_tokens、tools、stream；**不放厂商专有字段**。
2. 各家 provider 内部把 `ChatConfig` 翻译成自己的 request 体（OpenAI 的 system 在 messages 首位；Anthropic 的 system 是独立字段；Gemini 又不一样）。
3. 流式输出统一抽象成 `<-chan Chunk{Delta, Done, Error}`，业务层 `for range` 消费。
4. 工具调用兼容层：统一抽象成 `[]Tool{Function{Name, Description, ParametersJSON}}`，provider 内部转成各家格式。
5. 工厂用注册机制：`RegisterProvider(name, constructor)`，**新增厂商不改动工厂**（开闭原则）。

**追问准备：**
- Q：流式输出各家 API 差异很大（OpenAI 的 `data: {"delta":{...}}` / Anthropic 的事件流 / DeepSeek 的 SSE），怎么统一？
  A：每个 provider 内部封装好自己的 SSE/NDJSON 解析，对外只暴露同构的 Chunk stream。
- Q：各家 temperature 范围不同（有的 0~1，有的 0~2）怎么办？
  A：在 config 里保留一个"语义值"（0~1），provider 内部做映射。

---

### R3. 滑动窗口重叠分块

**取值（要能说出自己项目里的具体值）：**

| 参数 | 常见值 | 你项目的值（请填真实值） |
| --- | --- | --- |
| chunk size（token） | 512 / 1024 | ________ |
| overlap（token） | 50 ~ 200（10%~20%） | ________ |
| embedding 模型 | text-embedding-3-small / bge-m3 / ... | ________ |
| Top-K | 5 ~ 20 | ________ |

**为什么这样取：**
- 太小的 chunk → 跨句/跨段，语义断裂，召回精度差。
- 太大的 chunk → 冗余多、LLM 上下文占用多、召回噪声高。
- overlap 的目的是让块边界处的语义在相邻两块都出现，避免"答案刚好跨在两个 chunk 中间"。

**中文 vs 英文分块差异：**

| 维度 | 英文 | 中文 |
| --- | --- | --- |
| token 密度 | 1 token ≈ 4 字符 | 1 token ≈ 1.5~2 汉字（GPT 系列 BPE） |
| 分词边界 | 空格天然分词 | 无空格，需额外中文分词（jieba/LTK）或让 tokenizer 自己拆 |
| 分块策略 | 按 token 递归切即可 | 最好先按标题/段落识别出结构，再做 token 二次切分 |

**结构化内容的处理（表格 / 代码 / 章节标题）：**
- **表格**：保留 Markdown 表格整段或逐行 + metadata，不切在表格中间。
- **代码块**：按函数/类边界切，或整块保留并标记 `type=code`，召回时对代码块做特殊排序/过滤。
- **章节标题**：切分前识别 H1/H2 层级，每个 chunk 的 metadata 带上 `section_path`（如 `["产品手册","3. API 参考","3.2 鉴权"]`），召回时可做"同章节优先"。

---

### R4. 文档上传异步化：消息格式 + 消费者 + 重试

**完整链路：**

```
前端 POST /upload（multipart/form-data，含 file）
    │
    ▼
后端（轻量处理，不做重活）：
  1. 文件落盘 / 写入对象存储（S3 / MinIO）→ 返回 file_id
  2. 发消息到 RabbitMQ / Redis Stream：
     {
       "task_id":   "uuid",
       "file_id":   "file_xxx",
       "file_type": "pdf|docx|md|txt",
       "user_id":   "u_xxx",
       "priority":  0,
       "created_at":"ISO8601"
     }
  3. 立即返回 {task_id, file_id, status: "processing"}
    │
    ▼
MQ 消费者（worker，可多实例水平扩展）：
  1. 解析文件：
     - PDF  → PyMuPDF (fitz) / pdfplumber
     - DOCX → python-docx
     - MD   → 直接按 Markdown 结构化
     - TXT  → 直接读
  2. 章节/段落切分（识别标题层级、表格、代码块）
  3. 滑动窗口重叠分块（chunk size、overlap 见 R3）
  4. 批量 Embedding（每次 16~256 个 chunk 一批，降低 RTT）
  5. 批量 upsert 到 Chroma（每个 chunk 带 metadata：file_id, section, page, line_range）
  6. Redis 写 task:{taskId}:status = done | progress | error，含 {stage, current, total, percent}
    │
    ▼
前端：轮询 GET /task/:id/progress（或 SSE 推送进度），展示上传/解析/入库进度条
```

**失败重试策略：**
- 消息头设 `x-retry-count`，消费失败 nack 并递增。
- 达到阈值（如 3 次）入 **DLQ（死信队列）**，另起补偿任务扫描 DLQ + 告警。
- 幂等：`file_id + chunk_hash` 作为 upsert 唯一键，重复消费不会产生重复向量。

---

### R5. ReAct 多轮推理闭环

**ReAct vs 普通 RAG：**

| 维度 | 普通 RAG | ReAct |
| --- | --- | --- |
| 流程 | 检索一次 → 回答一次 | Thought（思考）→ Action（tool_call）→ Observation（结果）→ 循环，直到产出答案 |
| 能解决的问题 | 单步、答案在某个片段内 | 多步推理、需要补充信息、需要工具计算/查询 |
| token 消耗 | 低 | 高（多轮 + tool result 拼回去） |
| 延迟 | 低 | 高（多轮网络来回） |

**项目中典型 tools：**
- `search_knowledge(query, top_k)` → 向量库检索
- `search_web(query)` → 联网搜索（可选）
- `calculator(expr)` → 数学计算
- `execute_function(name, args)` → 自定义工具调用

**防止无限循环 / 跑飞：**
1. `max_turns` 硬上限（例如 4~8 轮）。
2. 重复 action 检测：相同 tool + 相同参数 >2 次，强制切换 tool 或直接产出答案。
3. LLM 每次把完整 history 带上，模型自己"看到"走过的路。
4. 超时保护：单次调用 timeout（如 60s），总任务 timeout（如 5min）。

---

### R6. SSE 流式输出

**协议格式：**
- 响应头：`Content-Type: text/event-stream`、`Cache-Control: no-cache`、`Connection: keep-alive`
- body：每个事件以 `\n\n` 分隔，每一行以 `field: value` 形式
- 支持字段：`data:`（必填）、`event:`（可选自定义事件名）、`id:`（重连时回传 `Last-Event-ID`）、`retry:`（客户端重连间隔 ms）

**后端简化示例（Python FastAPI）：**

```python
async def chat_stream(request):
    async def gen():
        async for chunk in llm.stream_chat(messages, cfg):
            yield f"data: {json.dumps({'delta': chunk.text})}\n\n"
        yield "data: [DONE]\n\n"
    return StreamingResponse(gen(), media_type="text/event-stream")
```

**Go/Gin 版本：**

```go
func chatStream(c *gin.Context) {
    c.Writer.Header().Set("Content-Type", "text/event-stream")
    c.Writer.Header().Set("Cache-Control", "no-cache")
    c.Writer.Header().Set("Connection", "keep-alive")
    flusher, _ := c.Writer.(http.Flusher)

    for chunk := range stream {
        fmt.Fprintf(c.Writer, "data: %s\n\n", chunkJSON)
        flusher.Flush()
    }
}
```

**前端解析（fetch + ReadableStream 手动实现，你们当前实现方式）：**

```js
const resp = await fetch('/chat', { method, headers, body });
const reader = resp.body.getReader();
const decoder = new TextDecoder();
let buffer = '';
while (true) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    const lines = buffer.split('\n');
    buffer = lines.pop();  // 最后一行可能不完整
    for (const line of lines) {
        if (line.startsWith('data:')) {
            const data = line.slice(5).trim();
            // 渲染 data（可能是 JSON）
        }
    }
}
```

**连接断开 + 半回答处理：**
- 服务端**无论流是否完成，最后一定要把累计起来的完整 assistant 消息落库**（`session:{sessionId}:messages`）。
- 前端刷新会话时从后端拉完整历史重新渲染，不会出现"一半的回答"永远停在页面上。
- 重连：`EventSource` 自动重连；手动 fetch 实现需要自己写重连 + 指数退避。
- `id:` 字段 + `Last-Event-ID` 可以做到"从上次收到的位置续推"，更顺滑。

---

### R7. Redis 会话与历史消息持久化

**Redis Key 设计：**

| Key | 类型 | 内容 | TTL |
| --- | --- | --- | --- |
| `session:{userId}:list` | ZSET / LIST | sessionId 列表，按时间倒序 | 30d |
| `session:{sessionId}:meta` | HASH | title、created_at、model、provider | 30d |
| `session:{sessionId}:messages` | LIST | 每个 item 是 `{role, content, ts}` JSON | 30d |

**消息大了撑爆内存的处理：**
1. **TTL + LRU 淘汰**：Redis 配 `maxmemory-policy volatile-ttl`，过期自动淘汰。
2. **冷热分层**：近期活跃会话在 Redis，历史会话**落 MySQL / 对象存储**（JSON 或结构化表），用户打开"历史会话"时按需回填缓存。
3. **单会话上限**：只保留最近 N 轮（如 20 轮）或最近 M tokens，老对话要么截断要么让 LLM 生成摘要压缩。

---

### R8. 双模式自动降级策略

**降级信号（什么时候降级）：**
- 主 LLM 连续 N 次 5xx / 超时 / 429（rate limit）。
- 向量库查询失败。
- 熔断器状态变为 Open（`go-breaker` / `pybreaker`）。

**降级策略（降级到什么）：**

```
正常模式（RAG）：知识库检索 + 主 LLM
    │ fail
    ▼
备用模型 RAG：知识库检索 + 备用 LLM（更便宜更稳）
    │ fail
    ▼
纯对话模式：不检索，直接用 LLM 通用回答
    │ fail
    ▼
模板模式：关键词匹配 + 预设模板，最兜底
```

**用户体验不崩：**
- 后端响应带 `mode: "rag" | "chat_only" | "fallback"`，前端显示不同提示语（如"当前知识库不可用，以下为通用回答"）。
- 降级事件打到监控/日志系统，做 SLI/SLO 观测 + 告警。

---

### R9. 向量库 / Embedding 工程细节

**Chroma 关键概念：**
- 底层 ANN 算法默认 **HNSW**（Hierarchical Navigable Small World），支持增量插入。
- 持久化默认：DuckDB / SQLite（单机）；生产可部署 Chroma Server 集群模式。
- **collection 的维度必须和 embedding 维度一致**（如 1536 维的 embedding 必须建 1536 维的 collection）。

**批量导入最佳实践：**
- 分批 upsert：每批 100 ~ 1000 个 chunk。
- 嵌入批量：同一批调用一次 embedding API（降低 RTT）。
- 建完后做一次全量查询，强制持久化落盘。
- 失败断点：用 Redis `task:{taskId}:cursor` 记录导入进度，支持断点续传。

**检索质量评估：**
- 离线：准备 question-ground truth 数据集，计算 Recall@K / MRR。
- 线上：用户点踩/点赞信号 + A/B 测试，持续调参（chunk size、overlap、top-k、重排策略）。

---

### R10. LLM Provider 工程稳定性

**除了工厂模式，还要有这些手段：**

1. **重试 + 指数退避 + jitter**：
   - 对 5xx / 超时 / 429 重试。
   - 429 用响应头 `Retry-After`。
2. **熔断**：连续失败超过阈值，熔断器打开，一段时间内直接走降级，不请求。
3. **并发控制**：每个 provider 一个 semaphore/worker 池，防止被限流打到。
4. **多路复用（高可用场景）**：一个请求同时发给 2~3 个 provider，选最先返回的。
5. **成本控制**：按 token 计费（`prompt_tokens + completion_tokens`）打日志，做预算告警。

---

## 🟢 项目 2：Feed 流视频系统

**技术栈**：Go / Gin / GORM / MySQL / Redis / RabbitMQ / SSE / JWT / Vue3 / TS / Pinia / VueRouter / Vite / Axios

**关键词**：Handler-Service-Repository、时间衰减热度排序、RabbitMQ 异步解耦、Redis 多级缓存、Axios 统一封装、虚拟列表懒加载、实时消息流

---

### F1. 首页加载完整链路

```
用户打开首页 /feed
    │
    ▼
前端路由守卫校验 token（已登录才能看个性化）
    │
    ▼
前端 GET /feed/list?page=1&size=10  或  /feed/stream?cursor=xxx
    │
    ▼
后端：
  1. 先查 Redis：
     - feed:hot:{cursor|page}  （热门 feed 列表）
     - feed:user:{userId}      （个性化 feed）
     - video:{videoId}:meta    （视频元信息缓存）
  2. 命中 → 直接返回
  3. 未命中 → MySQL 查 videos（+ 用户画像/兴趣标签）→ 按热度算法排序
                    └─→ 写入 Redis（带 TTL）
  4. 返回视频元信息（不含视频文件本体）：
     {id, title, cover_url, duration, authorId, authorName,
      likes, comments, shares, video_url_cdn, ...}
    │
    ▼
前端：
  1. 虚拟列表渲染（只渲染可视区 8~12 个 item）
  2. 非可视视频 <video preload="none">
  3. 进入视口才设置 src，开始请求 CDN 视频
  4. 离开视口的 video 调 .pause()
```

**缓存一致性（视频被点赞/评论时）：**
- **先写 DB，再 delete 缓存**（比"更新缓存"更简单可靠，避免并发写冲突）。
- 不做强一致，点赞数可接受短暂不一致（用户刷新后看到新值即可）。
- 热点 feed 列表：定时刷新 + 写操作触发刷新组合。

---

### F2. 时间衰减热度排序算法

**公式（HN/Reddit 风格）：**

```
hot = (likes * 2) + (comments * 5) + (shares * 10) - (reports * 20)
score = hot / ( (now - published_at) / 3600 + 2 ) ^ 1.8
```

**含义：**
- `hot` 基础热度：不同互动类型权重不同（分享 > 评论 > 点赞）。
- 分母：发布时间越久，分母越大，分数越低。
- `+2` 防止刚发布就爆炸（避免 0 小时时分母过小分数异常高）。
- `^1.8`：衰减指数，越大衰减越快。

**"刚被点赞后分数回升"怎么实现？**
- 每次点赞/评论，hot 值变大 → 分数立刻回升 → feed 里重新获得曝光。
- 但时间衰减持续起作用，最终还是会被新内容挤下去。

**工程实现两种方案：**

| 方案 | 做法 | 适用场景 |
| --- | --- | --- |
| A. 读时计算 | SELECT ... ORDER BY hot/(time_diff+2)^1.8 DESC | 视频量 < 10w，简单可靠 |
| B. 预计算写入 | 定时任务/异步消费者把 score 算好存 Redis ZSET：`ZADD hot_feed score videoId`，读时 `ZRANGE hot_feed 0 10` O(logN) | 视频量大，读性能要求高 |

**你们项目大概率用哪种？** → 面试时讲清楚：**初期 A，随着量上升演进到 B**。

---

### F3. 点赞全链路（异步 MQ）

```
用户点击点赞按钮
    │
    ▼
前端：
  1. 按钮立即翻转为"已点赞"（乐观 UI 更新）
  2. POST /video/:id/like
  3. 请求成功不做额外处理；失败则回滚 UI + toast 提示
    │
    ▼
后端 handler 只做：
  1. JWT 校验 → 拿 userId
  2. 投递 MQ 消息（不等待处理结果）：
     {user_id, video_id, action: "like"|"unlike", ts}
  3. 立即返回 {ok: true}
    │
    ▼
MQ 消费者（异步）：
  1. 幂等去重：Redis SETNX key=`like:{userId}:{videoId}`，10 分钟内重复直接丢弃
  2. 写 MySQL：
     - INSERT INTO likes (user_id, video_id) ...
       （unlike 时 DELETE 或软删）
     - UPDATE videos SET likes = likes + 1 WHERE id = ?
  3. 失效缓存：
     - DEL feed:video:{videoId}
     - DEL feed:hot:page1
     - DEL video:{videoId}:meta
    │
    ▼
用户下次刷新 feed / 进入视频详情 → 拉到最新点赞数
（也可用 SSE 主动推送刷新，实时性更好）
```

**关键设计要点：**
- **投递 MQ 不保证一定成功** → 前端必须能容忍偶尔失败后重发，接口要**幂等**。
- 乐观 UI 能极大提升体验，但失败时必须回滚状态，否则用户"以为点上了其实没点"。

---

### F4. Redis 多级缓存

**三级缓存模型：**

| 层级 | 位置 | 存放内容 | TTL | 命中目标 |
| --- | --- | --- | --- | --- |
| L1 进程内缓存 | Go 应用内部（`sync.Map` / `ristretto` / `bigcache`） | 热点视频元信息（title/cover/author） | 5~30s | 抗瞬时热点读 |
| L2 Redis | 独立 Redis 实例/集群 | 热门 feed 列表、个性化 feed、视频统计计数 | 1~10min | 主力读缓存 |
| L3 MySQL | 数据库 | 全量数据、强一致数据（权限、账户余额等） | - | 兜底 + 写操作 |

**三大缓存问题及解法：**

| 问题 | 现象 | 解法 |
| --- | --- | --- |
| **缓存击穿** | 某个热点 key 过期瞬时大量请求穿透到 DB | 互斥锁 `SETNX` 只让一个线程回源；或"永不过期 + 后台异步刷新" |
| **缓存穿透** | 请求大量不存在的 id（恶意扫描），每个都穿透 DB | 布隆过滤器（视频 id 集合预加载）+ 空值缓存 1 分钟 + 接口强校验 |
| **缓存雪崩** | 大量 key 同时过期，DB 瞬时被打爆 | TTL 加随机抖动 `TTL = base + rand(0..60)`；热点 key 预刷新；多层缓存分级 |

**缓存更新策略：**
- 读：Cache-Aside（先读 cache，miss 再 DB → 写回 cache）。
- 写：**写 DB + delete cache**（推荐，比写 DB + 写 cache 更简单可靠，避免并发写冲突）。

---

### F5. 虚拟列表 / 视频懒加载

**核心原理：**
- 维护 `scrollTop`、`visibleStartIndex`、`visibleEndIndex`。
- 只渲染可视区 ~10 个 item，每个 item 有固定/预估高度。
- 滚动动态计算该渲染哪段，超出范围的 item DOM 销毁/复用。

**视频真实请求时机：**
- `<video preload="none">`，item 进入可视区才设置 `src`。
- 可用 `IntersectionObserver` 或根据虚拟列表的索引自己算。

**离开视口处理（你们前端 `FeedView.vue` 中 `pauseAllVideos()`）：**
- 对离开视口的 video 调用 `.pause()`，释放 CPU/网络。
- Feed 切换 / 用户退出页面时统一暂停所有视频。

**内存/性能控制：**
- DOM 复用池（item 销毁时归还池）。
- 图片走 CDN + 响应式尺寸（WebP/AVIF）。
- 视频用 CDN HLS/DASH 分片，不整文件下载。

---

### F6. 关注按钮 / 未登录态

**两个机制不矛盾，是"分层保护"：**

| 层级 | 做什么 | 目的 |
| --- | --- | --- |
| 1. 渲染时 | 未登录直接 `v-if` 不渲染按钮 | 减少误操作入口，UI 更干净 |
| 2. 点击时 / 401 兜底 | 按钮在但点击强制跳登录；或接口返回 401 拦截器跳登录 | 防止用户通过 console/改 DOM 绕过；也是刷新后 token 过期的兜底 |

**前端登录态判断：**
- Pinia store：`isLoggedIn = !!token`
- 路由守卫：判断路径（你们现在是硬编码 `authRequiredPaths` 数组，更好做法是路由 `meta.requiresAuth`）
- **真正可靠的是后端 JWT 校验**——前端所有判断都只是体验优化。

---

### F7. JWT / 登录安全

**登录流程：**

```
POST /auth/login
Body: {username, password}
  │
  ▼
后端：
  1. 查 user 表，校验密码（bcrypt / argon2 hash 比对）
  2. 生成 access_token（JWT）：
     payload: {sub: userId, role, iat, exp}  — 不要放敏感信息
     header:  {alg: HS256/RS256, typ: JWT}
  3. 可选生成 refresh_token（更长 TTL，存 Redis/DB）
  4. 返回 {access_token, refresh_token, expires_in, user}
  │
  ▼
前端：
  1. localStorage.setItem('token', access_token)
  2. Pinia store 更新 user + isLoggedIn
  3. 路由跳转首页
```

**token 过期处理：**
- 短 access token（5~30 分钟）+ 长 refresh token（7~30 天）。
- Axios 响应拦截器收到 401 → 尝试用 refresh token 换出新 access token → 把原请求 retry 一次。
- refresh 也失败 → 清本地凭证 + 跳登录。
- refresh token 支持吊销（服务端存黑名单/有效状态），用户主动登出时立即失效。

**密码传输安全：**
- **必须 HTTPS**，传输层加密。
- 密码放 POST body（JSON 或 form-urlencoded），**不要放 URL query**。
- 数据库存 **bcrypt/argon2 hash**，不存明文。
- 前端可以额外做 RSA 公钥加密（非必须，有 HTTPS 后主要解决"中间人看 POST body"的问题，通常 HTTPS 已足够）。

---

### F8. 限流与防抖

**前端：**

| 场景 | 做法 | 参数（常见值） |
| --- | --- | --- |
| 搜索输入 | debounce | 200~500ms |
| 点赞按钮 | 点击后 disabled + 乐观 UI | 锁定 500ms 或接口返回前锁定 |
| 滑动视频 | 节流（throttle）滚动事件 | 16ms（一帧） |

**后端：**

| 场景 | 算法 | 粒度 | 阈值举例 |
| --- | --- | --- | --- |
| 点赞接口 | Redis `INCR + EXPIRE` 固定窗口 / 令牌桶 | 按 userId | 1 次 / 秒 |
| 搜索接口 | 滑动窗口 | 按 userId / ip | 5 次 / 秒 |
| 登录接口 | 限流 + 失败次数锁定 | 按 ip + 账号 | 5 次失败锁 5 分钟 |
| 全局限流 | 网关层令牌桶（Nginx/APISIX） | 按 ip | 100 QPS / ip |

**被限流后的响应：**
- HTTP 429 `Too Many Requests`。
- Header 带 `Retry-After`。
- 前端友好 toast 提示，不要静默失败。

---

### F9. 实时消息 / SSE 私信推送

**架构：**

```
┌────────────┐   ┌───────────────┐   ┌──────────────────────────┐
│ 后端 MQ/DB │──▶│  消息服务      │──▶│  userId -> [conn1, conn2]│
└────────────┘   └───────────────┘   └──────────────────────────┘
                                              │   │   │
                                    ┌─────────┘   │   └──────────┐
                                    ▼             ▼              ▼
                              Tab1 (SSE)    Tab2 (SSE)    App 客户端
```

**新私信到达时的处理：**
1. 发送方 POST `/message/send` → 写 DB + 发 MQ。
2. MQ 消费者拿到消息 → 查接收方 userId → 在"连接管理器"里广播给该 userId 的所有连接。
3. 每个连接把消息转成 SSE `data:` 行 flush 给前端。
4. 前端接收到消息 → `scrollToBottom()` 自动滚到最新一条 → 把会话置顶（`sessions.unshift` 或排序优先级）。

**消息丢失 / 断网：**
- SSE 客户端重连（`EventSource` 自动 / 自己实现要写重连 + 指数退避）。
- 服务端消息持久化：`messages` 表带 `read_flag`、`session_id`、`created_at`。
- 重连后前端拉"自上次收到 `max_message_id` 之后的增量"合并渲染。
- `id:` 字段天然做"上次收到位置"。

**多 tab 同步：**
- 每个 tab 一条独立 SSE 连接，后端按 userId 广播。
- 某个 tab 已读后，用 SSE 推 `event: read` 通知其他 tab 更新 UI。

---

### F10. Feed 分发模型演进（拔高题）

**三种模型对比：**

| 模型 | 做法 | 优点 | 缺点 | 适用场景 |
| --- | --- | --- | --- | --- |
| **拉取计算（Pull）** | 用户打开 feed 时实时查 DB + 算分排序 | 实现简单、实时性高、存储省 | 冷启动高、大 V 读放大 | 初期/小规模 |
| **写扩散（Push）** | 作者发布视频时，把 videoId 推到粉丝 inbox（Redis ZSET），粉丝读时直接读 inbox | 读极快、体验顺滑 | 大 V 千万粉丝写扩散成本极高；冷用户占存储 | 微博/朋友圈场景 |
| **推拉混合** | 活跃用户/小 V 走写扩散；大 V/低活用户走拉取合并 | 兼顾性能和成本 | 实现复杂 | 大规模平台 |

**你们项目阶段适合什么？**
- 初期：**拉取计算 + Redis 缓存热点 list** 足够。
- 演进方向：引入写扩散（对活跃用户） + 热点视频池 + 人工运营池 + 用户画像个性化，三者加权融合。

---

### F11. Handler-Service-Repository 三层架构

**目录结构（你们项目风格）：**

```
internal/
├── handler/        # 与 Gin 强相关：路由处理、参数绑定、响应封装
│   ├── auth.go
│   ├── video.go
│   ├── feed.go
│   ├── like.go
│   └── message.go
├── service/        # 业务逻辑：不关心数据从哪来、框架是谁
│   ├── auth_service.go
│   ├── video_service.go
│   ├── feed_service.go
│   ├── like_service.go
│   └── message_service.go
├── repository/     # 数据访问：GORM 操作 MySQL / Redis 操作
│   ├── user_repo.go
│   ├── video_repo.go
│   ├── feed_repo.go
│   ├── like_repo.go
│   └── message_repo.go
├── model/          # DB 模型 + DTO
├── router/         # 路由注册 + 中间件（鉴权、CORS、日志、限流）
└── config/         # 配置读取
```

**一次点赞请求的调用关系：**

```
router.go 注册 POST /video/:id/like
    │
    ▼
handler/like.go:LikeVideo(c *gin.Context)
    ├─ 鉴权（JWT 中间件已在 router 层处理）
    ├─ 绑定参数（videoId from path）
    └─ 调 service.Like(userId, videoId, action)
           │
           ▼
         service/like_service.go:Like(...)
             ├─ 投递 MQ（立即返回，不走 DB）
             │  └─→ 异步消费者 → service.PersistLike(...)
             │                              ├─ repo/like_repo.go:Create/Delete
             │                              └─ repo/video_repo.go:IncrLikes
             │
             └─ 返回 handler（handler 写 200 OK）
```

**各层职责边界：**
- **Handler**：只做 HTTP 相关（绑定、校验格式、响应）。不写业务逻辑。
- **Service**：承载业务规则（状态机、限流、幂等、业务校验）。不写 SQL、不操作 HTTP。
- **Repository**：只做 CRUD，屏蔽存储细节。不感知业务。

好处：**可测试（Service 层可以不依赖真实 HTTP/DB 做单测）、可替换存储、模块解耦**。

---

### F12. 热点写：热门视频点赞数更新行锁争用

**问题现象：**
- 热门视频 `UPDATE videos SET likes=likes+1 WHERE id=?` 是对同一行加写锁。
- 并发高时大量 goroutine 排队等锁，DB 写 QPS 上不去，延迟飙升。

**三种解法（由简到强）：**

| 方案 | 做法 | 优点 | 缺点 |
| --- | --- | --- | --- |
| **A. Redis 计数 + 异步落库** | 点赞先 `INCR like:{videoId}` Redis；定时任务/批量把 Redis 值汇总落 MySQL。Redis 故障时降级直写 DB。 | 写极快、实现简单 | Redis 故障有丢数风险（可做 AOF + RDB 缓解）；最终一致 |
| **B. 计数器分片** | `video_counter(video_id, shard, count)`，一个 video 拆成 N 行（如 100 shards）。写随机选 shard；读时 `SELECT SUM(count)`。定期合并。 | 无热点行、DB 原生支持 | 读取略慢；实现复杂一点 |
| **C. MQ + 批量聚合** | 同一 video 的点赞消息聚合 N 秒/ N 条后，`UPDATE likes = likes + delta` 一次写 DB。 | 写放大降低几个数量级 | 实时性最差；需严格幂等 |

**推荐阶段方案：**
- 初期：A（Redis 计数 + 定期落库），简单且性能足够。
- 量级上升：C（MQ 批量聚合）+ A 组合，把"热到爆"的视频走聚合通道。

---

## 前后端联动补充

### FE1. Axios 拦截器 + 401 处理

**请求拦截器：** 自动注入 `Authorization: Bearer ${token}`。
**响应拦截器：**
- 401 → 先尝试 refresh token；成功 → 重试原请求；失败 → 清凭证 + 跳登录。
- 429 → toast "请求过于频繁"。
- 5xx → toast "服务端异常，请稍后重试"。

### FE2. reactive vs 多个 ref（Pinia store 里的权衡）

| 维度 | 一个 reactive 对象 | 多个 ref |
| --- | --- | --- |
| 解构使用 | 需要 `storeToRefs()` 才能解构 | 天然可解构 |
| 重置（log out） | 需要深拷贝初始值/写 reset 方法 | 每个 ref 单独赋值即可 |
| 代码结构 | 集中一处，组织清晰 | 分散但语义独立 |
| 响应式精度 | 整对象一起处理 | 每个字段独立追踪 |

**你们项目的 user store 用了多个 ref**，适合场景：字段语义独立、登录/登出要精细控制每个字段刷新。

---

## 开放性 / 综合问题准备（建议准备真实数据）

| 问题 | 你准备的"真实项目数字" |
| --- | --- |
| feed 列表接口 P50/P99 延迟多少？引入缓存后降了多少？ | ________ / ________ |
| 热门视频点赞峰值 QPS 多少？MQ 消费者实例数？ | ________ |
| 知识库系统用户问一个问题平均首 token 延迟？ | ________ |
| 上传一篇 100 页 PDF 大概多久？分块数？向量 upsert 批大小？ | ________ |
| Redis 命中率多少？缓存穿透占比？ | ________ |
| SSE 平均连接时长？重连率多少？ | ________ |
| JWT token 有效期？refresh token 有效期？ | ________ |

---

## 面试技巧总结

1. **回答任何问题都尝试三层：What → How → Why**（是什么、怎么做、为什么这么做/trade-off 是什么）。
2. **先讲整体链路，再聚焦细节**。面试官打断要能立刻收住并回答具体问题。
3. **对自己不确定/没做的，直说 "这块我做的是 XXX，YYY 我没做过/没深入，但我了解做法是 ZZZ"**，不要瞎编。
4. **用数据说话**：准备 3~5 个真实数字（见上表），讲出来比"很快、很稳定"可信 10 倍。
5. **主动带方向**：被问到"缓存怎么用"，可以主动说"我们用了两级缓存，Redis 是主力，L1 进程内抗瞬时热点，也遇到过缓存击穿，我们用互斥锁来解决"。
