# Feedsystem Video Go — 全量测试执行记录

> 执行时间：2026-11-21
> 执行范围：Go 后端全量构建 / 静态检查 / 单元测试与覆盖率 / 前端类型检查与构建 / 依赖审计
> 结论：**可执行测试全部通过**；静态扫描与依赖审计存在已知问题，不阻塞构建与测试。

---

## 1. 结果总览

| 检查项 | 命令 | 退出码 | 结果 |
|--------|------|--------|------|
| 全量构建 | `go build ./...` | 0 | 通过 |
| Go 静态检查 | `go vet ./...` | 0 | 通过 |
| 代码格式 | `gofmt -l internal cmd` | 0 | 无未格式化文件 |
| 单元测试 + 覆盖率 | `go test -count=1 -cover -coverprofile tests/reports/coverage.out ./...` | 0 | 27 个含测试包全部 ok，0 FAIL |
| 整体覆盖率 | `go tool cover -func tests/reports/coverage.out` | 0 | **30.4%** |
| 前端类型检查 + 构建 | `npm run build`（frontend） | 0 | 通过（9.20s） |
| Lint 静态扫描 | `golangci-lint run ./...` | 1 | 59 条历史问题（errcheck 50 / govet 2 / staticcheck 6 / unused 1），非测试失败 |
| 前端依赖审计 | `npm audit` | 1 | 11 个漏洞（2 moderate / 9 high），集中在构建链 postcss、source-map-js |

**环境**

| 项 | 值 |
|----|----|
| Go | go1.26.1 windows/amd64 |
| 构建约束 | `CGO_ENABLED=0`（项目在 Windows 下不可用 cgo） |
| 前端 | Vite 5 + Vue 3 + vue-tsc |
| 数据库/缓存/MQ | 本轮未启动（见「未执行项」） |

---

## 2. 单元测试逐包结果

| 包 | 状态 | 覆盖率 |
|----|------|--------|
| internal/account | ok | 19.7% |
| internal/ai | ok | 30.8% |
| internal/ai/ollama | ok | 67.9% |
| internal/ai/reliable | ok | 72.7% |
| internal/aichat | ok | 52.9% |
| internal/aicreate | ok | 61.7% |
| internal/aimetrics | ok | 90.0% |
| internal/aiprofile | ok | 54.5% |
| internal/airank | ok | 89.7% |
| internal/apierror | ok | 63.6% |
| internal/auth | ok | 44.9% |
| internal/comment | ok | 38.6% |
| internal/config | ok | 19.3% |
| internal/experiment | ok | 76.9% |
| internal/feed | ok | 50.6% |
| internal/like | ok | 26.8% |
| internal/middleware | ok | 36.1% |
| internal/mq/comment | ok | 0.0% |
| internal/mq/like | ok | 0.0% |
| internal/mq/popularity | ok | 0.0% |
| internal/mq/rabbitmq | ok | 6.4% |
| internal/social | ok | 30.0% |
| internal/sse | ok | 60.7% |
| internal/video | ok | 22.8% |
| internal/videoai | ok | 39.0% |
| internal/videoai/vectorindex | ok | 65.9% |
| internal/worker | ok | 36.4% |

> `mq/*` 三个包的测试覆盖的是消费者行为与消息处理逻辑，对包内声明语句覆盖率为 0%，但测试本身全部通过。

**无测试文件但编译通过的包（18 个）**

`cmd`、`cmd/benchmark`、`cmd/benchmarklive`、`internal/ai/factory`、`internal/ai/mock`、`internal/db`、`internal/game`、`internal/mall`、`internal/media`、`internal/message`、`internal/middleware/redis`、`internal/moderation`、`internal/mq/ai`、`internal/pkg/logger`、`internal/pkg/testhelper`、`internal/router`、`internal/search`、`node_modules/flatted/golang/pkg/flatted`（被 `./...` 扫描进模块路径，非项目代码）。

---

## 3. P3 新增能力验证

本轮 P3（规模化与产品化）相关用例全部通过：

- 多模态关键帧：`TestFrameTimestamps`、`TestAnalyze_KeyframesAttached`、`TestAnalyze_KeyframeFailureDegrades`
- 成本与可观测性：`TestRegistry_UsageCostAndBudgetAlert`、`TestRegistry_UsageWithoutBudgetHasNoAlert`、`TestPrometheusExportsUsage`、`TestChatRecordsUsagePerTaskAndModel`
- 实验分组与画像管理：`TestRecord_ExperimentVariantTagging`、`TestVariantStats_GroupsAndRates`、`TestAdminProfile_EmptyAndSnapshot`
- 向量索引：`TestESIndex_LazyCreateAndUpsert`、`TestESIndex_SearchDedupesByVideo`、`TestESIndex_BatchAndReplace`、`TestESIndex_HealthCountsVideos` 等 7 个 ES 用例

---

## 4. 静态扫描与依赖审计

### golangci-lint（59 条，历史存量）

| 类别 | 数量 | 说明 |
|------|------|------|
| errcheck | 50 | 未检查返回值，多为 `defer`/测试代码 |
| govet | 2 | 格式或结构体标签提示 |
| staticcheck | 6 | 含 Redis 弃用 API（`ZRevRange`、`SetNX`）、`QF1006`、`QF1012` |
| unused | 1 | `internal/like/service_test.go:31` 的 `strconvKey` 未使用 |

完整报告：[tests/reports/golangci-lint.txt](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/tests/reports/golangci-lint.txt)

### npm audit（11 个漏洞）

- 2 moderate / 9 high
- 集中在前端构建依赖：`postcss`、`source-map-js`
- 官方建议：`npm audit fix`（未执行，避免影响构建链版本）

完整报告：[tests/reports/npm-audit.txt](file:///c:/Users/LEgion/Desktop/backend/feedsystem_video_go/tests/reports/npm-audit.txt)

---

## 5. 未执行项及原因

| 项目 | 原因 |
|------|------|
| 集成测试 | 仓库无 `tests/integration` 与 `docker-compose.test.yml` |
| 前端 E2E | 未初始化 Playwright（无 `playwright.config.ts`） |
| 性能压测 | 需要 MySQL / Redis / RabbitMQ / 服务端在线；本轮检测 3306/3307/6379/5672/8081 均未监听 |
| 竞态检测 `-race` | Windows 下 `-race` 需要 cgo，与项目 `CGO_ENABLED=0` 约束冲突 |
| `govulncheck` | 本机未安装；如需执行：`go install golang.org/x/vuln/cmd/govulncheck@latest` |
| 前端单元测试 | `frontend/package.json` 未配置测试脚本（仅 dev/build/preview） |

---

## 6. 产物清单

| 文件 | 说明 |
|------|------|
| `TEST_REPORT.md` | 本执行记录 |
| `tests/reports/unit-test-output.txt` | 全量测试原始输出 |
| `tests/reports/coverage.out` | 覆盖率原始数据 |
| `tests/reports/coverage-func.txt` | 逐函数覆盖率 |
| `tests/reports/coverage.html` | 覆盖率可视化报告（1.0 MB） |
| `tests/reports/build-output.txt` | 构建输出 |
| `tests/reports/vet-output.txt` | go vet 输出 |
| `tests/reports/gofmt-output.txt` | 格式检查输出 |
| `tests/reports/golangci-lint.txt` | Lint 报告 |
| `tests/reports/frontend-build.txt` | 前端构建输出 |
| `tests/reports/npm-audit.txt` | 依赖审计报告 |

---

## 7. 复现命令

```powershell
$env:CGO_ENABLED='0'
New-Item -ItemType Directory -Force tests/reports | Out-Null

go build ./...
go vet ./...
gofmt -l internal cmd

go test -count=1 -cover "-coverprofile=tests/reports/coverage.out" ./...
go tool cover -func tests/reports/coverage.out
go tool cover -html tests/reports/coverage.out -o tests/reports/coverage.html

Push-Location frontend
npm run build
npm audit
Pop-Location

golangci-lint run ./...
```
