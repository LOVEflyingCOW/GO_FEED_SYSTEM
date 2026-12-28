param(
    [switch]$SkipDeps,
    [switch]$NoPull,
    [switch]$SkipInstall
)

$ErrorActionPreference = 'Stop'

$root = $PSScriptRoot
$frontend = Join-Path $root 'frontend'
$backendPort = 8081
$webPort = 3000

function Test-Port {
    param([int]$Port)
    $tcp = New-Object System.Net.Sockets.TcpClient
    try {
        $iar = $tcp.BeginConnect('127.0.0.1', $Port, $null, $null)
        $ok = $iar.AsyncWaitHandle.WaitOne(800)
        if ($ok) {
            $tcp.EndConnect($iar)
            return $true
        }
        return $false
    }
    catch {
        return $false
    }
    finally {
        try { $tcp.Close() } catch { }
    }
}

function Wait-Port {
    param(
        [int]$Port,
        [string]$Name,
        [int]$TimeoutSec = 180
    )
    Write-Host "Waiting for $Name (localhost:$Port) ..." -ForegroundColor Cyan
    $deadline = (Get-Date).AddSeconds($TimeoutSec)
    while ((Get-Date) -lt $deadline) {
        if (Test-Port $Port) {
            Write-Host "[OK] $Name is ready" -ForegroundColor Green
            return $true
        }
        Start-Sleep -Seconds 2
    }
    Write-Host "[FAIL] $Name not ready within ${TimeoutSec}s" -ForegroundColor Red
    return $false
}

Write-Host ""
Write-Host "==============================================" -ForegroundColor Cyan
Write-Host "  feedsystem_video_go launcher" -ForegroundColor Cyan
Write-Host "==============================================" -ForegroundColor Cyan
Write-Host ""

if ($SkipDeps) {
    Write-Host "SkipDeps: dependencies will NOT be started. Assume they are already running." -ForegroundColor Yellow
}
if ($NoPull) {
    Write-Host "NoPull: docker images will NOT be pulled." -ForegroundColor Yellow
}

foreach ($cmd in @('go', 'node', 'npm')) {
    if (-not (Get-Command $cmd -ErrorAction SilentlyContinue)) {
        Write-Host "[FAIL] command not found: $cmd. Please install it and add to PATH." -ForegroundColor Red
        exit 1
    }
}

if (-not $SkipDeps) {
    if (-not (Get-Command docker -ErrorAction SilentlyContinue)) {
        Write-Host "[FAIL] command not found: docker. Use -SkipDeps if dependencies are already running." -ForegroundColor Red
        exit 1
    }

    if ($NoPull) {
        Write-Host "==> Starting dependency containers (docker compose up -d --pull never) ..." -ForegroundColor Cyan
        docker compose up -d --pull never
    }
    else {
        Write-Host "==> Starting dependency containers (docker compose up -d) ..." -ForegroundColor Cyan
        docker compose up -d
    }
    if ($LASTEXITCODE -ne 0) {
        Write-Host "[FAIL] docker compose failed. Make sure Docker is running." -ForegroundColor Red
        exit 1
    }

    $deps = @(
        @{ Port = 3307; Name = 'MySQL' },
        @{ Port = 6379; Name = 'Redis' },
        @{ Port = 5672; Name = 'RabbitMQ' },
        @{ Port = 9200; Name = 'Elasticsearch' }
    )
    foreach ($d in $deps) {
        if (-not (Wait-Port $d.Port $d.Name)) {
            exit 1
        }
    }
}

if (-not $SkipInstall -and -not (Test-Path (Join-Path $frontend 'node_modules'))) {
    Write-Host "==> First run: installing frontend dependencies (npm install) ..." -ForegroundColor Cyan
    Push-Location $frontend
    npm install
    $installCode = $LASTEXITCODE
    Pop-Location
    if ($installCode -ne 0) {
        Write-Host "[FAIL] npm install failed" -ForegroundColor Red
        exit 1
    }
}

Write-Host "==> Starting backend (go run ./cmd) ..." -ForegroundColor Cyan
Start-Process powershell -ArgumentList @('-NoExit', '-Command', 'go run ./cmd') -WorkingDirectory $root

Write-Host "==> Starting frontend (npm run dev) ..." -ForegroundColor Cyan
Start-Process powershell -ArgumentList @('-NoExit', '-Command', 'npm run dev') -WorkingDirectory $frontend

if (-not (Wait-Port $backendPort 'backend API')) {
    exit 1
}
if (-not (Wait-Port $webPort 'frontend web')) {
    exit 1
}

Write-Host "==> Opening browser http://localhost:$webPort" -ForegroundColor Cyan
Start-Process "http://localhost:$webPort"

Write-Host ""
Write-Host "All started. Web: http://localhost:$webPort" -ForegroundColor Green
Write-Host "Backend API: http://localhost:$backendPort" -ForegroundColor Green
Write-Host "To stop: close the console windows and run docker compose down" -ForegroundColor DarkGray