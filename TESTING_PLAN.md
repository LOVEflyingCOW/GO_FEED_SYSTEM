# 短视频 Feed 系统 - 完整测试方案

> 项目: `feedsystem_video_go`
> 文档版本: v1.0
> 生成日期: 2026-07-04

---

## 📋 目录

1. [项目概述](#1-项目概述)
2. [测试工具与软件](#2-测试工具与软件)
3. [测试环境准备](#3-测试环境准备)
4. [第一阶段：白盒测试（单元测试 + 集成测试）](#4-第一阶段白盒测试单元测试--集成测试)
5. [第二阶段：黑盒测试（功能测试 + API 测试 + E2E 测试）](#5-第二阶段黑盒测试功能测试--api-测试--e2e-测试)
6. [第三阶段：性能压测与稳定性测试](#6-第三阶段性能压测与稳定性测试)
7. [第四阶段：专项测试（安全 / 兼容性 / 可用性）](#7-第四阶段专项测试安全--兼容性--可用性)
8. [测试报告与持续集成](#8-测试报告与持续集成)
9. [完整测试流程图](#9-完整测试流程图)

---

## 1. 项目概述

### 1.1 技术架构

| 层级 | 技术栈 |
|------|--------|
| **后端语言** | Go 1.26 |
| **Web 框架** | Gin v1.12 |
| **ORM** | GORM v1.31 |
| **数据库** | MySQL 8.0+ |
| **缓存** | Redis 7.0+ |
| **消息队列** | RabbitMQ 3.x |
| **鉴权** | JWT (golang-jwt) |
| **视频处理** | FFmpeg + ffmpeg-go |
| **前端** | Vue 3 + TypeScript + Vite |
| **状态管理** | Pinia |
| **路由** | Vue Router 4 |

### 1.2 模块清单

| 模块 | 目录 | 主要功能 |
|------|------|----------|
| 账户 | `internal/account/` | 注册/登录/刷新/JWT/用户资料 |
| 视频 | `internal/video/` | 上传/删除/列表/转码 |
| 点赞 | `internal/like/` | 点赞/取消/点赞列表 |
| 评论 | `internal/comment/` | 发表/删除/评论列表 |
| Feed | `internal/feed/` | 推荐流/热门流/关注流/标签流 |
| 社交 | `internal/social/` | 关注/取关/粉丝/关注列表 |
| 消息 | `internal/message/` | 私信/会话/SSE 推送 |
| 搜索 | `internal/search/` | 搜索/历史/热门关键词 |
| SSE | `internal/sse/` | 实时通知推送 |
| MQ | `internal/mq/` | 点赞异步/评论异步/热度异步 |
| Worker | `internal/worker/` | 消息消费后台任务 |
| 中间件 | `internal/middleware/` | Auth / CORS / Rate Limit |

### 1.3 API 路由基础信息

- Base URL: `http://localhost:8081/api/v1`
- 认证方式: `Authorization: Bearer <JWT Token>`
- 静态资源: `http://localhost:8081/uploads/*`

---

## 2. 测试工具与软件

### 2.1 必装工具清单

| 分类 | 工具 | 用途 | 安装命令（Windows PowerShell） |
|------|------|------|-------------------------------|
| 🔧 基础 | **Go 1.26+** | 后端运行与测试 | 官网下载安装包 |
| 🔧 基础 | **Node.js 20+** | 前端构建与测试 | `winget install OpenJS.NodeJS.LTS` |
| 🔧 基础 | **Git** | 版本控制 | `winget install Git.Git` |
| 📦 后端测试 | **go test (内置)** | Go 单元/集成测试 | 随 Go 自带 |
| 📦 后端测试 | **testify** | 断言库 | `go get github.com/stretchr/testify` |
| 📦 后端测试 | **gomock** | Mock 依赖 | `go install go.uber.org/mock/mockgen@latest` |
| 📦 后端测试 | **sqlmock** | 数据库 Mock | `go get github.com/DATA-DOG/go-sqlmock` |
| 📦 后端测试 | **miniredis** | Redis Mock | `go get github.com/alicebob/miniredis/v2` |
| 📦 后端测试 | **go-coverage** | 代码覆盖率 | `go tool cover` (内置) |
| 🔌 API 测试 | **cURL** | 手动 API 请求 | Windows 10+ 自带 |
| 🔌 API 测试 | **Postman** / **Apifox** | 图形化 API 测试 | 官网下载 |
| 🔌 API 测试 | **k6** | 脚本化性能测试 | `winget install k6.k6` |
| 🔌 API 测试 | **hey / wrk** | 快速并发测试 | `go install github.com/rakyll/hey@latest` |
| 🔌 API 测试 | **JMeter** | 高级性能压测 | `winget install Apache.JMeter` |
| 🔌 API 测试 | **ab (ApacheBench)** | 简单压测 | 随 Apache 或 WSL |
| 🖥️ E2E | **Playwright** | 端到端浏览器测试 | `npm init playwright@latest` |
| 🖥️ E2E | **Cypress** | 端到端浏览器测试（备选） | `npm install cypress --save-dev` |
| 🖼️ 前端单元 | **Vitest** | Vue 单元测试 | `npm install -D vitest @vue/test-utils` |
| 🛡️ 安全 | **OWASP ZAP** | 漏洞扫描 | `winget install OWASP.ZAP` |
| 🛡️ 安全 | **sqlmap** | SQL 注入测试 | `pip install sqlmap` 或 WSL |
| 🛡️ 安全 | **gosec** | Go 静态安全扫描 | `go install github.com/securecodewarrior/gosec/v2/cmd/gosec@latest` |
| 🔍 静态分析 | **golangci-lint** | Go 代码质量 | `winget install GolangCI.golangci-lint` |
| 🔍 静态分析 | **go vet** | Go 静态检查 | 随 Go 自带 |
| 🔍 静态分析 | **ESLint** | TS 代码质量 | `npm install -D eslint` |
| 📊 监控 | **pprof (Go 内置)** | 性能剖析 | `net/http/pprof` |
| 📊 监控 | **Wireshark** | 网络抓包 | `winget install WiresharkFoundation.Wireshark` |
| 📊 监控 | **Prometheus + Grafana** | 指标监控（可选） | Docker 部署 |
| 🐳 环境 | **Docker Desktop** | 测试容器环境 | 官网下载 |

### 2.2 推荐目录结构（测试资源）

```
feedsystem_video_go/
├── tests/
│   ├── integration/          # 集成测试
│   ├── e2e/                  # E2E 测试 (Playwright)
│   ├── performance/          # k6 / JMeter 脚本
│   ├── security/             # 安全测试脚本
│   ├── data/                 # 测试数据 (fixtures)
│   └── reports/              # 测试报告输出目录
├── internal/*/*_test.go      # 单元测试（与源码同目录）
├── TESTING_PLAN.md           # 本文件
└── Makefile                  # 一键测试命令
```

---

## 3. 测试环境准备

### 3.1 启动依赖服务（推荐使用 Docker）

创建 `docker-compose.test.yml`：

```yaml
version: '3.8'
services:
  mysql-test:
    image: mysql:8.0
    environment:
      MYSQL_ROOT_PASSWORD: 123456
      MYSQL_DATABASE: feedsystem_test
    ports:
      - "3308:3306"
    command: --default-authentication-plugin=mysql_native_password
    healthcheck:
      test: ["CMD", "mysqladmin", "ping", "-h", "localhost", "-uroot", "-p123456"]
      interval: 5s
      timeout: 10s
      retries: 10

  redis-test:
    image: redis:7-alpine
    ports:
      - "6380:6379"
    command: redis-server --requirepass test123
    healthcheck:
      test: ["CMD", "redis-cli", "-a", "test123", "ping"]
      interval: 3s
      timeout: 5s
      retries: 5

  rabbitmq-test:
    image: rabbitmq:3-management-alpine
    environment:
      RABBITMQ_DEFAULT_USER: admin
      RABBITMQ_DEFAULT_PASS: password123
    ports:
      - "5673:5672"
      - "15673:15672"
    healthcheck:
      test: ["CMD", "rabbitmq-diagnostics", "-q", "ping"]
      interval: 5s
      timeout: 10s
      retries: 10
```

### 3.2 启动测试环境

```powershell
# 1. 启动测试依赖
docker-compose -f docker-compose.test.yml up -d

# 2. 等待服务就绪
# 检查 MySQL
while (-not (mysqladmin ping -h 127.0.0.1 -P 3308 -uroot -p123456 --silent 2>$null)) { Start-Sleep 2; Write-Host "Waiting for MySQL..." }

# 3. 创建测试配置 configs/config-test.yaml
# 端口指向 3308 / 6380 / 5673

# 4. 启动后端（测试模式）
$env:GIN_MODE="release"
$env:CONFIG_PATH="configs/config-test.yaml"
go run ./cmd/main.go

# 5. 启动前端（开发模式，端口 5173）
cd frontend
npm install
npm run dev
```

### 3.3 配置测试用 config.yaml

```yaml
# configs/config-test.yaml
server:
  port: 8081
jwt:
  secret: test_secret_key_for_testing_only_do_not_use_in_production
database:
  host: 127.0.0.1
  port: 3308
  user: root
  password: 123456
  dbname: feedsystem_test
redis:
  host: 127.0.0.1
  port: 6380
  password: test123
  db: 0
rabbitmq:
  host: 127.0.0.1
  port: 5673
  username: admin
  password: password123
storage:
  upload_dir: ./test_uploads
  base_url: http://localhost:8081/uploads
```

---

## 4. 第一阶段：白盒测试（单元测试 + 集成测试）

### 4.1 静态检查（代码质量）

```powershell
# ===== Go 静态检查 =====
# 4.1.1 go vet - 静态代码检查
go vet ./...

# 4.1.2 golangci-lint - 全量 Lint 检查
# 安装
winget install GolangCI.golangci-lint
# 运行
golangci-lint run ./...
# 生成报告
golangci-lint run ./... --out-format checkstyle > tests/reports/lint-report.xml

# 4.1.3 格式化检查
gofmt -l .
# 如果有输出则需运行：gofmt -w <file>

# 4.1.4 安全扫描 (gosec)
go install github.com/securecodewarrior/gosec/v2/cmd/gosec@latest
gosec ./...
# 生成 JSON 报告
gosec -fmt json -out tests/reports/gosec-report.json ./...

# ===== 前端静态检查 =====
# 4.1.5 类型检查（已在 build 中）
cd frontend
npx vue-tsc --noEmit

# 4.1.6 依赖安全审计
npm audit
npm audit --audit-level=high
```

### 4.2 Go 单元测试（白盒）

**安装测试依赖：**

```powershell
cd c:\Users\LEgion\Desktop\backend\feedsystem_video_go
go get github.com/stretchr/testify
go get github.com/DATA-DOG/go-sqlmock
go get github.com/alicebob/miniredis/v2
go get go.uber.org/mock/mockgen@latest
```

**运行现有测试 + 覆盖率统计：**

```powershell
# 4.2.1 运行所有单元测试（基础）
go test ./... -v

# 4.2.2 并行运行，带覆盖率
go test ./... -v -race -cover -coverprofile=tests/reports/coverage.out

# 4.2.3 生成 HTML 覆盖率报告
go tool cover -html=tests/reports/coverage.out -o tests/reports/coverage.html

# 4.2.4 仅运行某个模块测试
go test -v ./internal/account/...
go test -v ./internal/feed/...
go test -v ./internal/mq/...

# 4.2.5 按名称过滤测试
go test -v -run TestAccountService ./internal/account/...

# 4.2.6 生成 JSON 报告
go test ./... -json -cover -coverprofile=tests/reports/coverage.out > tests/reports/test-report.json

# 4.2.7 强制清理测试缓存
go clean -testcache

# 4.2.8 生成 Cobertura XML（CI 友好）
# 使用 gocover-cobertura
go install github.com/t-yuki/gocover-cobertura@latest
gocover-cobertura < tests/reports/coverage.out > tests/reports/coverage.xml
```

**单元测试编写建议（示例）：**

每个模块需要新建 `*_test.go` 文件（当前仅有 `sse` 和 `mq` 有测试）：

```go
// internal/account/service_test.go 示例结构
package account

import (
    "testing"
    "github.com/stretchr/testify/assert"
    "github.com/stretchr/testify/mock"
)

// 1. 测试用例覆盖：
//    - 正常流程（正例）
//    - 边界条件（空值、超长、特殊字符）
//    - 异常情况（DB 失败、用户已存在、密码错误）
//
// 2. 覆盖率目标：
//    - Service 层 >= 70%
//    - Repository 层 >= 80%
//    - Handler 层 >= 60%
```

### 4.3 集成测试（白盒 + 真实依赖）

**4.3.1 新建集成测试目录和文件：**

```
tests/integration/
├── account_test.go
├── video_test.go
├── feed_test.go
├── like_mq_test.go
└── main_test.go (TestMain 用于初始化测试 DB)
```

**4.3.2 `tests/integration/main_test.go` 示例：**

```go
package integration

import (
    "os"
    "testing"
    "feedsystem_video_go/internal/config"
    "feedsystem_video_go/internal/db"
)

func TestMain(m *testing.M) {
    // 初始化测试数据库
    cfg, _, _ := config.LoadLocalDev("../../configs/config-test.yaml")
    sqlDB, _ := db.NewDB(cfg.Database)
    db.AutoMigrate(sqlDB)
    defer db.CloseDB(sqlDB)

    // 跑所有测试
    code := m.Run()

    // 清理
    os.Exit(code)
}
```

**4.3.3 运行集成测试命令：**

```powershell
# 使用 Build Tag 隔离单元与集成测试
# 在集成测试文件顶部添加：
# //go:build integration

# 仅运行单元测试
go test -v ./...

# 运行集成测试（会连接真实 MySQL/Redis）
go test -v -tags=integration ./tests/integration/...

# 全部一起跑
go test -v -tags=integration ./... -cover
```

### 4.4 白盒测试覆盖率目标

| 模块 | 最低覆盖率 | 推荐覆盖率 |
|------|-----------|-----------|
| account | 60% | 80% |
| video | 50% | 75% |
| like | 60% | 80% |
| comment | 60% | 80% |
| feed | 50% | 70% |
| social | 60% | 75% |
| message | 60% | 75% |
| search | 60% | 75% |
| mq | 70% | 90% |
| sse | 70% | 90% |
| middleware | 70% | 90% |
| **整体** | **60%** | **75%+** |

---

## 5. 第二阶段：黑盒测试（功能测试 + API 测试 + E2E 测试）

### 5.1 后端 API 功能测试（cURL 手动回归）

**前置条件：** 服务运行于 `http://localhost:8081`

#### 5.1.1 账户模块测试

```powershell
# ===== 注册 =====
curl -X POST http://localhost:8081/api/v1/account/register `
  -H "Content-Type: application/json" `
  -d '{\"username\":\"testuser01\",\"password\":\"Test@1234\",\"email\":\"test01@example.com\"}'

# 预期: 200 OK + user_id + token

# ===== 登录 =====
$response = curl -X POST http://localhost:8081/api/v1/account/login `
  -H "Content-Type: application/json" `
  -d '{\"username\":\"testuser01\",\"password\":\"Test@1234\"}' -UseBasicParsing | Select-Object -ExpandProperty Content

# 提取 Token (PowerShell)
$token = ($response | ConvertFrom-Json).data.token
Write-Host "Token: $token"
$authHeader = @{"Authorization" = "Bearer $token"; "Content-Type" = "application/json"}

# ===== 获取用户信息 =====
curl -Uri "http://localhost:8081/api/v1/account/1" -Headers $authHeader

# ===== 修改资料 =====
curl -Uri "http://localhost:8081/api/v1/account/profile" -Method PUT `
  -Headers $authHeader -Body '{"bio":"Hello World","avatar":""}'

# ===== 错误用例：登录错误密码 =====
curl -X POST http://localhost:8081/api/v1/account/login `
  -H "Content-Type: application/json" `
  -d '{\"username\":\"testuser01\",\"password\":\"WrongPass\"}'
# 预期: 401 Unauthorized

# ===== 错误用例：无 Token 访问受保护接口 =====
curl http://localhost:8081/api/v1/account/rename
# 预期: 401 Unauthorized
```

#### 5.1.2 视频模块测试

```powershell
# 准备测试视频文件 (创建一个 10s 空白 mp4)
ffmpeg -f lavfi -i color=c=blue:s=320x240:d=10 -f lavfi -i anullsrc=channel_layout=stereo:sample_rate=44100:duration=10 `
  -c:v libx264 -c:a aac -shortest tests/data/test-video.mp4 -y

# ===== 上传视频 =====
$videoHeader = @{"Authorization" = "Bearer $token"}
curl -Uri "http://localhost:8081/api/v1/video/upload" -Method POST `
  -Headers $videoHeader `
  -F "file=@tests/data/test-video.mp4" `
  -F "title=测试视频01" `
  -F "description=这是一个测试视频" `
  -F "tags=test,golang,vue"

# ===== 获取视频列表 =====
curl "http://localhost:8081/api/v1/video/user/1"

# ===== 上报观看 =====
curl -X POST "http://localhost:8081/api/v1/video/1/view" -Headers $authHeader

# ===== 删除视频 =====
curl -Uri "http://localhost:8081/api/v1/video/1" -Method DELETE -Headers $authHeader
```

#### 5.1.3 点赞 / 评论 / Feed 模块测试

```powershell
# ===== 点赞 =====
curl -Uri "http://localhost:8081/api/v1/like/1" -Method POST -Headers $authHeader
curl -Uri "http://localhost:8081/api/v1/like/1" -Headers $authHeader   # 获取状态
curl -Uri "http://localhost:8081/api/v1/like/list" -Headers $authHeader
curl -Uri "http://localhost:8081/api/v1/like/1" -Method DELETE -Headers $authHeader

# ===== 评论 =====
curl -Uri "http://localhost:8081/api/v1/comment/1" -Method POST `
  -Headers $authHeader -Body '{"content":"很棒的视频！"}'
curl "http://localhost:8081/api/v1/comment/1/list"

# ===== Feed 流 =====
curl "http://localhost:8081/api/v1/feed/"
curl "http://localhost:8081/api/v1/feed/hot"
curl "http://localhost:8081/api/v1/feed/tag/golang"
curl "http://localhost:8081/api/v1/feed/following" -Headers $authHeader
curl "http://localhost:8081/api/v1/feed/search?q=测试"
```

#### 5.1.4 社交 / 消息 / 搜索 模块测试

```powershell
# 先注册第二个用户
curl -X POST http://localhost:8081/api/v1/account/register `
  -H "Content-Type: application/json" `
  -d '{\"username\":\"testuser02\",\"password\":\"Test@1234\",\"email\":\"test02@example.com\"}'

# ===== 关注/取关 =====
curl -Uri "http://localhost:8081/api/v1/social/follow/2" -Method POST -Headers $authHeader
curl "http://localhost:8081/api/v1/social/followers/1"
curl "http://localhost:8081/api/v1/social/following/1"
curl -Uri "http://localhost:8081/api/v1/social/unfollow/2" -Method DELETE -Headers $authHeader

# ===== 私信 (需登录后测试) =====
curl -Uri "http://localhost:8081/api/v1/message/send" -Method POST `
  -Headers $authHeader -Body '{"to_account_id":2,"content":"你好！"}'
curl "http://localhost:8081/api/v1/message/conversations" -Headers $authHeader
curl "http://localhost:8081/api/v1/message/2" -Headers $authHeader

# ===== SSE 实时推送测试 =====
# 打开两个终端：终端1监听，终端2发消息
# 终端1:
curl -N -H "Authorization: Bearer $token" "http://localhost:8081/api/v1/sse"

# ===== 搜索 =====
curl -Uri "http://localhost:8081/api/v1/search/record" -Method POST `
  -Headers $authHeader -Body '{"keyword":"测试"}'
curl "http://localhost:8081/api/v1/search/hot"
curl "http://localhost:8081/api/v1/search/history" -Headers $authHeader
```

### 5.2 Postman / Apifox 集合测试

**步骤：**

1. **创建 Collection** → 命名 `FeedSystem API v1`
2. **配置变量**
   - `baseUrl` = `http://localhost:8081/api/v1`
   - `token` = (登录后自动设置)
3. **请求设置 Auth**: `Bearer {{token}}`
4. **登录请求 Tests 脚本**（Postman）：

```javascript
const jsonData = pm.response.json();
if (jsonData.code === 0 && jsonData.data && jsonData.data.token) {
    pm.collectionVariables.set("token", jsonData.data.token);
    pm.collectionVariables.set("userId", jsonData.data.user.id);
    console.log("Token saved:", jsonData.data.token);
}
pm.test("Login successful", () => pm.response.to.have.status(200));
pm.test("Token exists", () => pm.expect(jsonData.data.token).to.exist);
```

5. **每个请求添加断言**：

```javascript
pm.test("Status code is 200", () => pm.response.to.have.status(200));
pm.test("Response has valid JSON", () => pm.response.json());
pm.test("Success code", () => pm.expect(pm.response.json().code).to.eql(0));
```

6. **导出 Collection + Environment** → 用于 Newman CLI 自动化

### 5.3 Newman（Postman CLI 自动化）

```powershell
# 安装
npm install -g newman newman-reporter-html

# 运行测试集合
newman run tests/data/FeedSystem.postman_collection.json `
  -e tests/data/test-env.postman_environment.json `
  -r cli,html,junit,json `
  --reporter-html-export tests/reports/newman-report.html `
  --reporter-junit-export tests/reports/newman-junit.xml `
  --reporter-json-export tests/reports/newman-report.json `
  --delay-request 200 `
  --iteration-count 1
```

### 5.4 Playwright E2E 测试（前端 + 后端全链路）

#### 5.4.1 初始化 Playwright

```powershell
cd frontend
npm init playwright@latest -- --lang=typescript
# 选择:
#   - tests/ 目录
#   - 不添加 GitHub Actions
#   - 安装浏览器 (Chromium, Firefox, WebKit)

# 安装浏览器
npx playwright install
npx playwright install-deps  # (WSL/Linux 才需要)
```

#### 5.4.2 创建 E2E 测试用例

文件：`frontend/tests/auth.spec.ts`

```typescript
import { test, expect } from '@playwright/test';

test.describe('用户认证流程', () => {
  test('注册新用户并登录', async ({ page }) => {
    await page.goto('http://localhost:5173/register');
    await page.fill('input[name="username"]', 'e2euser' + Date.now());
    await page.fill('input[name="password"]', 'E2E@Test123');
    await page.fill('input[name="email"]', `e2e${Date.now()}@test.com`);
    await page.click('button[type="submit"]');
    await expect(page).toHaveURL(/\/feed/);
  });

  test('登录失败提示', async ({ page }) => {
    await page.goto('http://localhost:5173/login');
    await page.fill('input[name="username"]', 'baduser');
    await page.fill('input[name="password"]', 'wrongpass');
    await page.click('button[type="submit"]');
    await expect(page.locator('text=用户名或密码错误')).toBeVisible();
  });
});
```

文件：`frontend/tests/video.spec.ts`

```typescript
import { test, expect } from '@playwright/test';

test('视频上传流程', async ({ page }) => {
  // 1. 登录（通过 API 预登录加速）
  await page.goto('http://localhost:5173/login');
  await page.fill('input[name="username"]', 'testuser01');
  await page.fill('input[name="password"]', 'Test@1234');
  await page.click('button[type="submit"]');

  // 2. 进入上传页
  await page.goto('http://localhost:5173/upload');

  // 3. 上传文件
  await page.setInputFiles('input[type="file"]', '../tests/data/test-video.mp4');
  await page.fill('input[name="title"]', 'Playwright 测试视频');
  await page.click('button:has-text("上传")');

  // 4. 验证跳转
  await expect(page.locator('text=上传成功')).toBeVisible({ timeout: 30000 });
});

test('Feed 流加载视频', async ({ page }) => {
  await page.goto('http://localhost:5173/feed');
  await expect(page.locator('video').first()).toBeVisible({ timeout: 10000 });
  await page.screenshot({ path: '../tests/reports/feed-loaded.png', fullPage: true });
});
```

#### 5.4.3 运行 E2E 测试

```powershell
cd frontend

# 无头模式运行（CI 用）
npx playwright test

# 有头模式（开发调试）
npx playwright test --headed

# 指定浏览器
npx playwright test --project=chromium
npx playwright test --project=firefox
npx playwright test --project=webkit

# 生成 HTML 报告
npx playwright test --reporter=html
# 报告默认输出: playwright-report/index.html

# 生成多种报告（JUnit + JSON + HTML）
npx playwright test --reporter=junit,json,html,list `
  --output=tests/reports/playwright
```

### 5.5 前端单元测试（Vitest）

```powershell
cd frontend
npm install -D vitest @vue/test-utils jsdom @types/jsdom
```

创建 `frontend/vitest.config.ts`：

```typescript
import { defineConfig } from 'vitest/config';
import vue from '@vitejs/plugin-vue';

export default defineConfig({
  plugins: [vue()],
  test: {
    environment: 'jsdom',
    globals: true,
    coverage: {
      provider: 'v8',
      reporter: ['text', 'html', 'json'],
      reportsDirectory: '../tests/reports/frontend-coverage'
    }
  }
});
```

在 `package.json` 中添加：

```json
{
  "scripts": {
    "test": "vitest run",
    "test:watch": "vitest",
    "test:coverage": "vitest run --coverage"
  }
}
```

运行：

```powershell
cd frontend
npm run test
npm run test:coverage
```

---

## 6. 第三阶段：性能压测与稳定性测试

### 6.1 基础压测工具（hey / ab / wrk）

#### 6.1.1 hey 快速并发测试

```powershell
# 安装
go install github.com/rakyll/hey@latest

# ===== 无认证接口压测 =====
# 1000 个请求，50 并发，访问 Feed 首页
hey -n 1000 -c 50 http://localhost:8081/api/v1/feed/

# 200 并发跑 30 秒
hey -z 30s -c 200 http://localhost:8081/api/v1/feed/hot

# ===== 认证接口压测 =====
hey -n 500 -c 50 `
  -H "Authorization: Bearer $token" `
  -m POST `
  -H "Content-Type: application/json" `
  -d '{"content":"压力测试评论"}' `
  http://localhost:8081/api/v1/comment/1

# 保存结果到文件
hey -n 2000 -c 100 http://localhost:8081/api/v1/feed/ > tests/reports/hey-feed-report.txt
```

#### 6.1.2 ApacheBench (ab)

```powershell
# 需要有 ab 工具（可用 WSL / Git Bash / 安装 Apache）
# 1000 次请求，100 并发
ab -n 1000 -c 100 http://localhost:8081/api/v1/feed/
ab -n 1000 -c 100 -H "Authorization: Bearer $token" http://localhost:8081/api/v1/like/list

# POST 请求测试
ab -n 500 -c 50 -p tests/data/comment-post.json -T application/json `
   -H "Authorization: Bearer $token" http://localhost:8081/api/v1/comment/1
```

### 6.2 k6 脚本化性能测试（推荐）

#### 6.2.1 安装与脚本

```powershell
# 安装
winget install k6.k6
# 或
choco install k6
```

创建 `tests/performance/feed-load-test.js`：

```javascript
import http from 'k6/http';
import { check, sleep, group } from 'k6';
import { Rate } from 'k6/metrics';

export const errorRate = new Rate('errors');

// 场景配置: 逐渐加压到 200 VU，持续 3 分钟，然后降温
export const options = {
  stages: [
    { duration: '30s', target: 20 },   // 热身
    { duration: '1m',  target: 100 },  // 加压
    { duration: '1m',  target: 200 },  // 高峰
    { duration: '30s', target: 50 },   // 降压
  ],
  thresholds: {
    http_req_duration: ['p(95)<500', 'p(99)<1500'],  // 95% 响应 < 500ms
    http_req_failed: ['rate<0.05'],                   // 失败率 < 5%
    errors: ['rate<0.1'],
  },
};

const BASE_URL = 'http://localhost:8081/api/v1';
const TOKEN = 'YOUR_TEST_TOKEN_HERE';

export default function () {
  group('Feed 流读取', () => {
    const res = http.get(`${BASE_URL}/feed/`, {
      headers: { Authorization: `Bearer ${TOKEN}` },
    });
    check(res, { 'feed status 200': (r) => r.status === 200 });
    errorRate.add(res.status !== 200);
    sleep(Math.random() * 2);
  });

  group('热门 Feed 读取', () => {
    const res = http.get(`${BASE_URL}/feed/hot`);
    check(res, { 'hot feed status 200': (r) => r.status === 200 });
    sleep(1);
  });
}
```

创建 `tests/performance/video-test.js`、`tests/performance/like-test.js` 等，同样的模式针对各 API 编写。

#### 6.2.2 运行 k6 压测

```powershell
# 基础运行
k6 run tests/performance/feed-load-test.js

# 生成 JSON 报告 + HTML 报告
k6 run --out json=tests/reports/k6-feed.json tests/performance/feed-load-test.js

# 生成可视化 HTML (使用 k6-reporter)
# 1. 先安装
npm install -D @grafana/k6-html-reporter

# 2. 或者用 k6 的 summary-export
k6 run --summary-export tests/reports/k6-summary.json tests/performance/feed-load-test.js

# 3. 更高并发（1000 VU 测试极限）
k6 run --vus 1000 --duration 2m tests/performance/video-test.js

# 4. 全接口混合压力测试
k6 run tests/performance/mixed-scenario.js `
   --summary-export tests/reports/k6-mixed-summary.json `
   --out json=tests/reports/k6-mixed-raw.json
```

### 6.3 Apache JMeter 高级压测（图形化）

```powershell
# 安装
winget install Apache.JMeter
# 或下载: https://jmeter.apache.org/

# 启动 GUI
jmeter

# 创建测试计划：
# 1. Test Plan -> Add -> Threads (Users) -> Thread Group
#    - Number of Threads: 200
#    - Ramp-Up: 10
#    - Loop Count: 100
#
# 2. Thread Group -> Add -> Config Element -> HTTP Request Defaults
#    - Server: localhost, Port: 8081
#
# 3. Thread Group -> Add -> Config Element -> HTTP Header Manager
#    - Authorization: Bearer ${TOKEN}
#
# 4. Thread Group -> Add -> Sampler -> HTTP Request
#    - Path: /api/v1/feed/
#    - Method: GET
#
# 5. Thread Group -> Add -> Listener -> View Results Tree / Summary Report / Aggregate Report
#
# 6. 保存为 tests/performance/feed-jmeter.jmx
```

**无 GUI 运行（推荐用于正式压测）：**

```powershell
jmeter -n -t tests/performance/feed-jmeter.jmx `
       -l tests/reports/jmeter-results.jtl `
       -e -o tests/reports/jmeter-dashboard
# 访问 tests/reports/jmeter-dashboard/index.html 查看报告
```

### 6.4 Go pprof 性能剖析

**修改 `cmd/main.go` 添加 pprof：**

```go
import _ "net/http/pprof"

// 在 main() 启动 goroutine
go func() {
    log.Println("pprof server on :6060")
    log.Println(http.ListenAndServe("localhost:6060", nil))
}()
```

**压测期间实时剖析：**

```powershell
# CPU 剖析（30 秒）
go tool pprof -http=:8082 http://localhost:6060/debug/pprof/profile?seconds=30

# 内存剖析
go tool pprof -http=:8082 http://localhost:6060/debug/pprof/heap

# Goroutine 阻塞
go tool pprof -http=:8082 http://localhost:6060/debug/pprof/goroutine

# 保存 SVG 火焰图
go tool pprof -svg -output tests/reports/cpu-profile.svg http://localhost:6060/debug/pprof/profile?seconds=30
```

### 6.5 稳定性 / 可靠性测试（Soak Test）

```powershell
# 长时间低压持续运行（8 小时以上，观察内存泄漏）
k6 run --vus 50 --duration 8h tests/performance/stability-test.js `
   --summary-export tests/reports/k6-soak-summary.json

# 观察后端进程内存
# PowerShell:
Get-Process -Name feedsystem_video_go | Select-Object Id,CPU,WorkingSet,PrivateMemorySize
# 每 5 分钟记录一次，观察是否持续增长
```

### 6.6 压力测试指标目标

| 指标 | 目标阈值 | 说明 |
|------|---------|------|
| P95 响应时间 | < 500 ms | 95% 请求完成时间 |
| P99 响应时间 | < 1500 ms | 99% 请求完成时间 |
| 错误率 | < 1% | 非 2xx 响应比例 |
| 并发用户数 | 500+ | 系统稳定支持并发 |
| QPS / TPS | 1000+ | 每秒处理请求数 |
| 内存占用 | < 1 GB | 8 小时压力后 RSS |
| CPU 占用 | < 80% | 峰值单核 CPU |
| 重启后恢复 | < 30s | 故障后自恢复 |

---

## 7. 第四阶段：专项测试（安全 / 兼容性 / 可用性）

### 7.1 安全测试

#### 7.1.1 OWASP ZAP 自动化扫描

```powershell
# 安装
winget install OWASP.ZAP

# 启动 ZAP 守护进程
zap.sh -daemon -port 8090 -host 127.0.0.1

# 使用 API 进行自动化扫描（Python 脚本示例）:
# tests/security/zap-scan.py

# 快速命令行方式（使用 zap-cli）
pip install zap-cli
zap-cli start --api-key=randomkey123
zap-cli spider http://localhost:8081/api/v1/feed/
zap-cli active-scan http://localhost:8081/api/v1/
zap-cli report -o tests/reports/zap-report.html -f html
zap-cli shutdown
```

**关键测试点：**

| 攻击类型 | 测试方法 |
|----------|---------|
| SQL 注入 | 使用 `' OR 1=1 --` 作为参数 |
| XSS | `<script>alert(1)</script>` |
| JWT 篡改 | 修改 payload 后重放 |
| 越权访问 | 用 user1 的 token 访问 user2 的数据 |
| 暴力破解 | 登录接口高频尝试 |
| 目录遍历 | `../../../../etc/passwd` |
| 文件上传攻击 | 上传 `.php`, `.exe` 文件 |

#### 7.1.2 SQLMap 注入测试

```powershell
# 安装 (WSL / Python)
pip install sqlmap

# 测试登录接口
sqlmap -u "http://localhost:8081/api/v1/account/login" `
       --data '{"username":"test","password":"test"}' `
       --headers "Content-Type: application/json" `
       --batch --level 3 --risk 2

# 测试带 Token 的接口
sqlmap -u "http://localhost:8081/api/v1/account/1" `
       --headers="Authorization: Bearer $token" `
       --batch -p id
```

#### 7.1.3 依赖安全检查

```powershell
# Go 模块漏洞
go list -m -json all | & {
    go install golang.org/x/vuln/cmd/govulncheck@latest
}
govulncheck ./...

# npm 漏洞
cd frontend
npm audit
npm audit fix
# 高危阻断
npm audit --audit-level=high
```

### 7.2 浏览器兼容性测试

```powershell
# Playwright 三引擎测试
cd frontend
npx playwright test --project=chromium    # Chrome / Edge
npx playwright test --project=firefox      # Firefox
npx playwright test --project=webkit       # Safari

# 视口尺寸测试（移动端）
# 在 playwright.config.ts 中添加:
#   viewport: { width: 375, height: 667 }   # iPhone
#   viewport: { width: 1440, height: 900 }  # 桌面
npx playwright test --project=Mobile-Chrome
```

### 7.3 可用性 / 无障碍 (A11y) 测试

```powershell
cd frontend
npm install -D axe-core @playwright/test
# 测试脚本中集成 axe 扫描

# 手动检查清单:
# 1. 图片有 alt 属性
# 2. 按钮/链接可键盘聚焦 (Tab 键)
# 3. 颜色对比度足够 (使用 Chrome DevTools Lighthouse)
# 4. Form 有完整 label
```

### 7.4 Lighthouse 前端性能 / 质量

```powershell
# 安装
npm install -g @lhci/cli lighthouse

# 构建前端
cd frontend
npm run build
npx vite preview --port 4173 &

# Lighthouse 审计
lighthouse http://localhost:4173 --view `
           --output=html --output=json `
           --output-path=../tests/reports/lighthouse-report

# CI 中使用 Lighthouse CI
lhci autorun --collect.staticDistDir=./dist
```

---

## 8. 测试报告与持续集成

### 8.1 Makefile 一键测试（Windows 可用 `make` 或 `nmake` / PowerShell 脚本）

创建 `Makefile`：

```makefile
.PHONY: test unit integration lint coverage perf e2e report all

# ===== 代码质量 =====
lint:
	golangci-lint run ./...
	cd frontend && npx vue-tsc --noEmit

# ===== 单元测试 =====
unit:
	go test -v -race -cover -coverprofile=tests/reports/coverage.out ./...
	go tool cover -html=tests/reports/coverage.out -o tests/reports/coverage.html

# ===== 集成测试 =====
integration:
	docker-compose -f docker-compose.test.yml up -d
	timeout /t 15
	go test -v -tags=integration ./tests/integration/...

# ===== 前端 E2E =====
e2e:
	cd frontend && npx playwright test

# ===== 性能测试 =====
perf:
	k6 run tests/performance/feed-load-test.js \
	   --summary-export tests/reports/k6-summary.json

# ===== 安全测试 =====
security:
	gosec ./...
	cd frontend && npm audit

# ===== 跑全部 =====
all: lint unit integration e2e perf security report
	@echo "✅ 全部测试完成"

# ===== 生成报告汇总 =====
report:
	@echo "📊 报告目录: tests/reports/"
	ls tests/reports/
```

### 8.2 PowerShell 一键脚本（Windows 友好）

创建 `Run-AllTests.ps1`：

```powershell
<#
.SYNOPSIS
    一键运行项目全量测试
.DESCRIPTION
    运行: 静态检查 -> 单元测试 -> 集成测试 -> E2E -> 性能 -> 安全
#>
param(
    [switch]$SkipPerf,
    [switch]$SkipE2E
)

$ErrorActionPreference = "Stop"
New-Item -ItemType Directory -Force -Path tests/reports | Out-Null
Push-Location $PSScriptRoot

Write-Host "`n===== 1/7 代码静态检查 =====`n" -ForegroundColor Cyan
go vet ./...
golangci-lint run ./...
gosec ./...

Write-Host "`n===== 2/7 单元测试 + 覆盖率 =====`n" -ForegroundColor Cyan
go test -race -cover -coverprofile=tests/reports/coverage.out ./...
go tool cover -html=tests/reports/coverage.out -o tests/reports/coverage.html

Write-Host "`n===== 3/7 启动测试依赖服务 =====`n" -ForegroundColor Cyan
docker-compose -f docker-compose.test.yml up -d
Start-Sleep -Seconds 20

Write-Host "`n===== 4/7 集成测试 =====`n" -ForegroundColor Cyan
go test -tags=integration ./tests/integration/... -v

if (-not $SkipE2E) {
    Write-Host "`n===== 5/7 前端 E2E 测试 =====`n" -ForegroundColor Cyan
    Push-Location frontend
    npx playwright test --reporter=html
    Pop-Location
}

if (-not $SkipPerf) {
    Write-Host "`n===== 6/7 性能压测 =====`n" -ForegroundColor Cyan
    k6 run tests/performance/feed-load-test.js `
       --summary-export tests/reports/k6-summary.json
}

Write-Host "`n===== 7/7 生成汇总报告 =====`n" -ForegroundColor Cyan
Write-Host "📁 报告输出目录: tests/reports/" -ForegroundColor Green
Get-ChildItem tests/reports/ | Format-Table Name, Length

Pop-Location
Write-Host "`n✅ 全部测试完成！" -ForegroundColor Green
```

**运行：**

```powershell
# 完整测试
.\Run-AllTests.ps1

# 跳过性能测试（节省时间）
.\Run-AllTests.ps1 -SkipPerf

# 跳过 E2E
.\Run-AllTests.ps1 -SkipE2E
```

### 8.3 CI/CD 集成（GitHub Actions 示例）

创建 `.github/workflows/ci.yml`：

```yaml
name: Full Test Pipeline

on: [push, pull_request]

jobs:
  test-backend:
    runs-on: ubuntu-latest
    services:
      mysql:
        image: mysql:8
        env:
          MYSQL_ROOT_PASSWORD: 123456
          MYSQL_DATABASE: feedsystem_test
        ports: [3306:3306]
        options: >-
          --health-cmd="mysqladmin ping"
          --health-interval=10s --health-timeout=5s --health-retries=5
      redis:
        image: redis:7
        ports: [6379:6379]
        options: >-
          --health-cmd "redis-cli ping"
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with: { go-version: '1.26' }
      - name: Unit Tests + Coverage
        run: |
          go test -race -cover -coverprofile=coverage.out ./...
          go tool cover -func=coverage.out
      - name: Upload Coverage Report
        uses: actions/upload-artifact@v4
        with:
          name: go-coverage
          path: coverage.out

  test-frontend:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-node@v4
        with: { node-version: '20' }
      - name: Install and build
        working-directory: frontend
        run: |
          npm ci
          npx vue-tsc --noEmit
      - name: E2E tests
        working-directory: frontend
        run: npx playwright test --reporter=html
      - uses: actions/upload-artifact@v4
        if: always()
        with:
          name: playwright-report
          path: frontend/playwright-report

  perf-test:
    runs-on: ubuntu-latest
    needs: test-backend
    if: github.ref == 'refs/heads/main'
    steps:
      - uses: actions/checkout@v4
      - name: Install k6
        run: |
          sudo gpg -k
          sudo gpg --no-default-keyring --keyring /usr/share/keyrings/k6-archive-keyring.gpg --keyserver hkp://keyserver.ubuntu.com:80 --recv-keys C5AD17C747E3415A3642D57D77C6C491D6AC1D69
          echo "deb [signed-by=/usr/share/keyrings/k6-archive-keyring.gpg] https://dl.k6.io/deb stable main" | sudo tee /etc/apt/sources.list.d/k6.list
          sudo apt-get update
          sudo apt-get install k6
      - name: Start app
        run: |
          CONFIG_PATH=configs/config-ci.yaml go run ./cmd/main.go &
          sleep 10
      - name: Run k6
        run: k6 run tests/performance/feed-load-test.js
```

### 8.4 测试报告汇总

测试完成后，`tests/reports/` 目录将包含以下文件：

| 文件 | 说明 |
|------|------|
| `coverage.html` | Go 代码覆盖率（HTML） |
| `coverage.out` | Go 代码覆盖率（原始） |
| `lint-report.xml` | golangci-lint 报告 |
| `gosec-report.json` | 安全扫描报告 |
| `newman-report.html` | Postman API 报告 |
| `playwright-report/index.html` | E2E 测试报告 |
| `k6-summary.json` | k6 性能摘要 |
| `k6-feed.html` | k6 详细报告 |
| `jmeter-dashboard/index.html` | JMeter 压测报告 |
| `zap-report.html` | OWASP ZAP 安全扫描 |
| `lighthouse-report.html` | 前端 Lighthouse 报告 |

**测试通过标准：**

| 检查项 | 通过标准 |
|--------|---------|
| 单元测试 | 0 failures |
| 代码覆盖率 | ≥ 60% |
| 集成测试 | 0 failures |
| E2E | 0 failures |
| P95 延迟 | < 500 ms |
| 错误率 | < 1% |
| 安全漏洞 | 无 Critical / High |
| Lighthouse 性能 | ≥ 80 分 |

---

## 9. 完整测试流程图

```
                                                             ┌─────────────┐
                                                             │  开发编码完成  │
                                                             └───────┬───────┘
                                                                     │
                        ┌────────────────────────────────────────────┴────────────────────────────────────────────┐
                        │                                               ▼                                         │
                        │                                  ┌──────────────────────┐                               │
                        │                                  │   Phase 1: 白盒测试    │                               │
                        │                                  │  Static Analysis       │                               │
                        │                                  │  ┌─────────────────┐  │                               │
                        │                                  │  │  go vet         │  │                               │
                        │                                  │  │  golangci-lint  │  │                               │
                        │                                  │  │  gosec          │  │                               │
                        │                                  │  │  vue-tsc        │  │                               │
                        │                                  │  └────────┬────────┘  │                               │
                        │                                           │             │                               │
                        │                                  ┌──────────▼──────────┐ │                               │
                        │                                  │  Unit Tests (Go)    │ │                               │
                        │                                  │  - account/social   │ │                               │
                        │                                  │  - video/feed       │ │                               │
                        │                                  │  - like/comment      │ │                               │
                        │                                  │  - mq/sse/middleware│ │                               │
                        │                                  │  目标: 60%+ 覆盖率   │ │                               │
                        │                                  └──────────┬──────────┘ │                               │
                        │                                           │             │                               │
                        │                                  ┌──────────▼──────────┐ │                               │
                        │                                  │  Integration Tests  │ │                               │
                        │                                  │  (真实 MySQL/Redis)  │ │                               │
                        │                                  └──────────┬──────────┘ │                               │
                        │                                           │             │                               │
                        │                                  └──────────┬──────────┘ │                               │
                        │                                           ▼             │                               │
                        │                                  ┌─────────────────────┐ │                               │
                        │                                  │  coverage.html       │ │                               │
                        │                                  │  lint-report.xml     │ │                               │
                        │                                  └──────────┬──────────┘ │                               │
                        └─────────────────────────────────────────────┬────────────────────────────────────────────┘
                                                                     │
                                                                     ▼
                                                             ┌──────────────┐
                                                             │ Phase 2: 黑盒 │
                                                             │  功能/API/E2E │
                                                             └───────┬──────┘
                        ┌─────────────────────────────────────────────┼─────────────────────────────────────────────┐
                        │                                             │                                             │
                        ▼                                             ▼                                             ▼
           ┌──────────────────────┐              ┌────────────────────────────┐              ┌────────────────────┐
           │ Postman / Apifox     │              │  cURL 手工回归测试           │              │  Playwright E2E    │
           │ - Collection 测试     │              │  - 注册/登录/刷新           │              │  - auth.spec.ts    │
           │ - 自动化断言          │              │  - 视频上传/播放/删除       │              │  - video.spec.ts   │
           │ - Newman CLI          │              │  - 点赞/评论/Feed/社交       │              │  - feed.spec.ts    │
           │ newman-report.html    │              │  - 私信/SSE/搜索             │              │  playwright-report │
           └───────────┬──────────┘              └───────────────┬──────────────┘              └───────────┬────────┘
                        │                                          │                                             │
                        └──────────────────────────────────────────┼─────────────────────────────────────────────┘
                                                                   │
                                                                   ▼
                                                           ┌──────────────┐
                                                           │ Phase 3: 性能  │
                                                           │  压力/稳定性   │
                                                           └───────┬──────┘
                        ┌──────────────────────────────────────────┼────────────────────────────────────────────┐
                        │                                          │                                            │
                        ▼                                          ▼                                            ▼
           ┌──────────────────────┐              ┌────────────────────────────┐              ┌────────────────────┐
           │ 快速压测: hey/ab      │              │  脚本化: k6                │              │  高级: JMeter      │
           │  hey -n 1000 -c 50    │              │  - feed-load-test.js       │              │  - jmeter.jmx      │
           │  ab -n 1000 -c 100    │              │  - mixed-scenario.js       │              │  - HTML Dashboard  │
           └───────────┬──────────┘              └───────────────┬──────────────┘              └───────────┬────────┘
                        │                                          │                                             │
                        │                    ┌────────────────────┴─────────────────────┐                       │
                        │                    │         Go pprof 性能剖析                 │                       │
                        │                    │   CPU / 内存 / Goroutine 实时可视化         │                       │
                        │                    │   (浏览器访问 http://localhost:8082)        │                       │
                        │                    └────────────────────┬─────────────────────┘                       │
                        │                                         │                                                     │
                        └─────────────────────────────────────────┼─────────────────────────────────────────────┘
                                                                  │
                        ┌─────────────────────────────────────────▼─────────────────────────────────────────────┐
                        │                                                                                       │
                        │                              8h+ Soak Test (稳定性 / 内存泄漏)                           │
                        │                          k6 --vus 50 --duration 8h stability-test.js                    │
                        │                                                                                       │
                        └─────────────────────────────────────────┬─────────────────────────────────────────────┘
                                                                   │
                                                                   ▼
                                                           ┌──────────────┐
                                                           │ Phase 4: 专项  │
                                                           │  安全/兼容/UI   │
                                                           └───────┬──────┘
                        ┌──────────────────────────────────────────┼────────────────────────────────────────────┐
                        │                                          │                                            │
                        ▼                                          ▼                                            ▼
           ┌──────────────────────┐              ┌────────────────────────────┐              ┌────────────────────┐
           │ 安全扫描: OWASP ZAP   │              │  浏览器兼容性              │              │  Lighthouse        │
           │  zap-cli active-scan  │              │  playwright chromium       │              │  性能/PWA/SEO     │
           │  zap-report.html      │              │  playwright firefox        │              │  lighthouse.html   │
           └───────────┬──────────┘              │  playwright webkit          │              └───────────┬────────┘
                        │                        └───────────────┬──────────────┘                          │
                        └────────────────────────────────────────┼────────────────────────────────────────┘
                                                                 │
                                                                 ▼
                                                     ┌─────────────────────────┐
                                                     │   生成汇总报告 / 评审     │
                                                     │  tests/reports/ 目录      │
                                                     │  CI / CD 自动阻塞        │
                                                     │  - 0 failures            │
                                                     │  - 覆盖率 ≥ 60%          │
                                                     │  - P95 < 500ms           │
                                                     │  - 无高危漏洞             │
                                                     └────────────┬────────────┘
                                                                  │
                                                                  ▼
                                                         ┌──────────────┐
                                                         │  ✅ 测试通过   │
                                                         │  允许发布上线 │
                                                         └──────────────┘
```

---

## 10. 快速命令速查表

```powershell
# ⚡ 白盒测试 - 最常用
go vet ./...                                          # 静态检查
go test -v ./...                                      # 跑全部单元测试
go test -race -cover -coverprofile=cover.out ./...    # 带覆盖率和竞态检测
go tool cover -html=cover.out                         # 打开覆盖率 HTML

# ⚡ 黑盒 API 测试
# (Postman 打开 Collection，点击 Run)
newman run my-collection.json -e env.json -r html    # Postman CLI

# ⚡ 前端 E2E
cd frontend && npx playwright test                    # 跑全部 E2E
cd frontend && npx playwright test --headed           # 有头模式调试
cd frontend && npx playwright show-report             # 查看上次报告

# ⚡ 性能压测
hey -n 1000 -c 100 http://localhost:8081/api/v1/feed/   # 快速压测
k6 run tests/performance/feed-load-test.js            # k6 压测
jmeter -n -t plan.jmx -l results.jtl -e -o dashboard  # JMeter 压测

# ⚡ 安全测试
gosec ./...                                           # Go 静态安全
zap-cli active-scan http://localhost:8081/            # 主动扫描
govulncheck ./...                                     # Go 依赖漏洞

# ⚡ 一键全部
.\Run-AllTests.ps1                                    # PowerShell 全流程
make all                                              # 或 Makefile
```

---

## 附录 A. 测试数据准备脚本

```powershell
# 批量创建测试用户（100 个）
1..100 | ForEach-Object {
  $body = @{username="loaduser$_";password="Load@1234";email="load$_@test.com"} | ConvertTo-Json
  curl -Uri "http://localhost:8081/api/v1/account/register" -Method POST `
       -ContentType "application/json" -Body $body | Out-Null
}
Write-Host "✅ 100 测试用户创建完成"
```

---

## 附录 B. 故障排查指南

| 现象 | 可能原因 | 解决方法 |
|------|---------|---------|
| `go test` 报 MySQL 连接失败 | 测试 DB 没启动或端口不匹配 | 启动 docker-compose.test.yml，或检查 config-test.yaml |
| Playwright 超时找不到元素 | 前端页面 API 请求慢 | 增加 `timeout: 30000`，或加 `--headed` 观察 |
| k6 大量超时 | 后端限流 middleware | 调整 `internal/middleware/ratelimit.go` 或测试环境关闭 |
| RabbitMQ 测试时连不上 | 启动较慢，需要等待健康检查 | `while (-not (curl http://guest:guest@localhost:15673/api/overview)) { sleep 2 }` |
| 覆盖率文件无法生成 | tests/reports/ 目录不存在 | `New-Item -ItemType Directory -Force tests/reports` |

---

*文档结束. 祝测试顺利！🚀*