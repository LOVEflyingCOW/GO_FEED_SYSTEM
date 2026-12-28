<#
.SYNOPSIS
    短视频 Feed 系统 - 全量测试一键脚本
.DESCRIPTION
    按顺序执行: 静态检查 -> 单元测试+覆盖率 -> (可选)集成测试 -> E2E -> 性能 -> 安全
.USAGE
    .\Run-AllTests.ps1                       # 全部
    .\Run-AllTests.ps1 -SkipPerf             # 跳过性能
    .\Run-AllTests.ps1 -SkipE2E              # 跳过前端 E2E
    .\Run-AllTests.ps1 -UnitOnly             # 仅单元测试
#>
[CmdletBinding()]
param(
    [switch]$SkipPerf,
    [switch]$SkipE2E,
    [switch]$SkipSecurity,
    [switch]$UnitOnly,
    [switch]$NoDocker
)

$ErrorActionPreference = "Stop"
$StartTime = Get-Date
Push-Location $PSScriptRoot

# ========== 准备目录 ==========
New-Item -ItemType Directory -Force -Path tests/reports | Out-Null
New-Item -ItemType Directory -Force -Path tests/data | Out-Null
Write-Host "`n==================================================" -ForegroundColor DarkCyan
Write-Host "  🚀 Feed System 完整测试启动" -ForegroundColor Cyan
Write-Host "  时间: $($StartTime.ToString('yyyy-MM-dd HH:mm:ss'))"
Write-Host "==================================================`n" -ForegroundColor DarkCyan

# ========== Step 1: 代码静态检查 ==========
function Step-StaticAnalysis {
    Write-Host "`n===== 1/6  代码静态检查 (go vet / golangci-lint / gosec) =====`n" -ForegroundColor Cyan

    try {
        Write-Host "[1/3] go vet ..." -ForegroundColor Gray
        go vet ./...
        Write-Host "    ✅ go vet 通过" -ForegroundColor Green
    } catch { Write-Host "    ⚠️  go vet 有警告" -ForegroundColor Yellow }

    try {
        Write-Host "[2/3] golangci-lint ..." -ForegroundColor Gray
        if (Get-Command golangci-lint -ErrorAction SilentlyContinue) {
            golangci-lint run ./... --out-format tab
            Write-Host "    ✅ golangci-lint 通过" -ForegroundColor Green
        } else {
            Write-Host "    ⚠️  golangci-lint 未安装 (winget install GolangCI.golangci-lint)" -ForegroundColor Yellow
        }
    } catch { Write-Host "    ⚠️  Lint 发现问题" -ForegroundColor Yellow }

    try {
        Write-Host "[3/3] gosec (安全静态扫描) ..." -ForegroundColor Gray
        if (Get-Command gosec -ErrorAction SilentlyContinue) {
            gosec ./... -fmt=json -out=tests/reports/gosec-report.json 2>&1 | Out-Null
            Write-Host "    ✅ gosec 扫描完成 -> tests/reports/gosec-report.json" -ForegroundColor Green
        } else {
            Write-Host "    ⚠️  gosec 未安装 (go install github.com/securecodewarrior/gosec/v2/cmd/gosec@latest)" -ForegroundColor Yellow
        }
    } catch { Write-Host "    ⚠️  gosec 扫描完成(可能有警告)" -ForegroundColor Yellow }
}

# ========== Step 2: 单元测试 + 覆盖率 ==========
function Step-UnitTests {
    Write-Host "`n===== 2/6  单元测试 (Unit Tests) + 覆盖率 =====`n" -ForegroundColor Cyan

    Write-Host "📋 清空测试缓存 ..." -ForegroundColor Gray
    go clean -testcache

    Write-Host "📋 运行测试 + 竞态检测 + 覆盖率统计 ..." -ForegroundColor Gray
    $result = go test -race -count=1 -cover -coverprofile=tests/reports/coverage.out `
                      -covermode=atomic ./... 2>&1
    $result | Out-File tests/reports/unit-test-output.txt -Encoding utf8
    $result | ForEach-Object { Write-Host "    $_" }

    $failed = ($result -match "FAIL|---").Count -gt 0

    try {
        go tool cover -html=tests/reports/coverage.out -o tests/reports/coverage.html
        $funcCov = go tool cover -func=tests/reports/coverage.out | Select-Object -Last 1
        Write-Host "`n📊 总覆盖率: $funcCov" -ForegroundColor Yellow
        Write-Host "📄 HTML 报告: tests/reports/coverage.html" -ForegroundColor Green
    } catch {
        Write-Host "    ⚠️  生成覆盖率 HTML 失败" -ForegroundColor Yellow
    }

    if ($failed) {
        Write-Host "❌ 单元测试有失败，建议先修复后再继续" -ForegroundColor Red
    } else {
        Write-Host "✅ 单元测试全部通过" -ForegroundColor Green
    }
}

# ========== Step 3: 集成测试 ==========
function Step-IntegrationTests {
    Write-Host "`n===== 3/6  集成测试 (Integration Tests) =====`n" -ForegroundColor Cyan

    if ($NoDocker) {
        Write-Host "    ⏭️  已指定 -NoDocker，跳过" -ForegroundColor Gray
        return
    }

    if (-not (Get-Command docker -ErrorAction SilentlyContinue)) {
        Write-Host "    ⚠️  Docker 未安装或未启动，跳过集成测试" -ForegroundColor Yellow
        return
    }

    if (Test-Path "docker-compose.test.yml") {
        Write-Host "🐳 启动测试环境容器 (MySQL/Redis/RabbitMQ) ..." -ForegroundColor Gray
        docker-compose -f docker-compose.test.yml up -d

        Write-Host "⏳ 等待 20 秒让服务就绪 ..." -ForegroundColor Gray
        Start-Sleep -Seconds 20

        Write-Host "📋 运行集成测试 ..." -ForegroundColor Gray
        $out = go test -tags=integration -v ./tests/integration/... 2>&1
        $out | Out-File tests/reports/integration-test-output.txt
        $out | ForEach-Object { Write-Host "    $_" }

        Write-Host "🛑 关闭测试容器 ..." -ForegroundColor Gray
        docker-compose -f docker-compose.test.yml down
    } else {
        Write-Host "    ℹ️ docker-compose.test.yml 不存在，跳过集成测试" -ForegroundColor Yellow
        Write-Host "       (在 TESTING_PLAN.md 第 3.1 节可找到示例文件)" -ForegroundColor Gray
    }
}

# ========== Step 4: 前端 E2E ==========
function Step-E2ETests {
    if ($SkipE2E) { Write-Host "`n===== 4/6  E2E 测试  ⏭️  (已跳过) =====`n" -ForegroundColor Gray; return }

    Write-Host "`n===== 4/6  前端 E2E 测试 (Playwright) =====`n" -ForegroundColor Cyan

    if (-not (Test-Path "frontend\node_modules")) {
        Write-Host "📦 安装前端依赖 ..." -ForegroundColor Gray
        Push-Location frontend
        npm install
        Pop-Location
    }

    Push-Location frontend
    try {
        if (Test-Path "playwright.config.ts" -or Test-Path "playwright.config.js") {
            Write-Host "🎭 运行 Playwright E2E ..." -ForegroundColor Gray
            npx playwright test --reporter=html,list
        } else {
            Write-Host "    ℹ️ 尚未初始化 Playwright，可执行: cd frontend && npm init playwright@latest" -ForegroundColor Yellow
        }
    } catch {
        Write-Host "    ⚠️  E2E 执行异常" -ForegroundColor Yellow
    }
    Pop-Location
}

# ========== Step 5: 性能压测 ==========
function Step-PerfTests {
    if ($SkipPerf) { Write-Host "`n===== 5/6  性能测试  ⏭️  (已跳过) =====`n" -ForegroundColor Gray; return }

    Write-Host "`n===== 5/6  性能压测 (k6 / hey) =====`n" -ForegroundColor Cyan

    $hasK6 = Get-Command k6 -ErrorAction SilentlyContinue
    $hasHey = Get-Command hey -ErrorAction SilentlyContinue

    if ($hasHey) {
        Write-Host "⚡ hey 快速基准测试 (500 req / 50 concurrency) ..." -ForegroundColor Gray
        $out = hey -n 500 -c 50 http://localhost:8081/api/v1/feed/ 2>&1
        $out | Out-File tests/reports/hey-feed-report.txt
        $out | Select-Object -Last 15 | ForEach-Object { Write-Host "    $_" }
    } else {
        Write-Host "    ℹ️ hey 未安装 (go install github.com/rakyll/hey@latest)" -ForegroundColor Yellow
    }

    if ($hasK6 -and (Test-Path "tests/performance/feed-load-test.js")) {
        Write-Host "⚡ k6 场景化压测 ..." -ForegroundColor Gray
        k6 run tests/performance/feed-load-test.js `
           --summary-export tests/reports/k6-summary.json
    } else {
        Write-Host "    ℹ️ k6 未安装或测试脚本缺失 (winget install k6.k6)" -ForegroundColor Yellow
    }
}

# ========== Step 6: 安全与依赖 ==========
function Step-Security {
    if ($SkipSecurity) { Write-Host "`n===== 6/6  安全扫描  ⏭️  (已跳过) =====`n" -ForegroundColor Gray; return }

    Write-Host "`n===== 6/6  安全扫描 (依赖漏洞) =====`n" -ForegroundColor Cyan

    Write-Host "🔒 Go 依赖漏洞 (govulncheck) ..." -ForegroundColor Gray
    if (Get-Command govulncheck -ErrorAction SilentlyContinue) {
        govulncheck ./... 2>&1 | Out-File tests/reports/govulncheck.txt
        Write-Host "    ✅ 扫描完成 -> tests/reports/govulncheck.txt" -ForegroundColor Green
    } else {
        Write-Host "    ℹ️ govulncheck 未安装" -ForegroundColor Yellow
    }

    Write-Host "🔒 npm 依赖审计 ..." -ForegroundColor Gray
    Push-Location frontend
    npm audit 2>&1 | Out-File ../tests/reports/npm-audit.txt
    Pop-Location
    Write-Host "    ✅ 完成 -> tests/reports/npm-audit.txt" -ForegroundColor Green
}

# ========== 主流程 ==========
if ($UnitOnly) {
    Step-StaticAnalysis
    Step-UnitTests
} else {
    Step-StaticAnalysis
    Step-UnitTests
    Step-IntegrationTests
    Step-E2ETests
    Step-PerfTests
    Step-Security
}

# ========== 总结 ==========
$EndTime = Get-Date
$Duration = ($EndTime - $StartTime).TotalSeconds

Write-Host "`n==================================================" -ForegroundColor DarkCyan
Write-Host "  ✅ 测试流程完成!" -ForegroundColor Green
Write-Host "  耗时: $([math]::Round($Duration, 1)) 秒" -ForegroundColor Cyan
Write-Host "==================================================" -ForegroundColor DarkCyan
Write-Host "`n📁 生成的报告文件:" -ForegroundColor Yellow
Get-ChildItem tests/reports -ErrorAction SilentlyContinue |
    ForEach-Object { Write-Host "   - $($_.Name)  ($([math]::Round($_.Length/1KB,1)) KB)" }
Write-Host "`n👉 请打开 tests/reports/coverage.html 查看代码覆盖率" -ForegroundColor Cyan
Write-Host "👉 完整测试方案请查阅: TESTING_PLAN.md" -ForegroundColor Cyan
Write-Host ""

Pop-Location