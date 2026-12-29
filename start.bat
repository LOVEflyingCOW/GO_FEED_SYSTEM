@echo off
REM 一键启动 feedsystem_video_go（Windows）。编码提示：本文件含中文注释，cmd 只看 REM 之外的命令。
REM
REM   start.bat            开发模式：Docker 拉起 MySQL/Redis/RabbitMQ/ES，本机运行后端 (go run) 与前端 (vite)，完成后打开浏览器
REM   start.bat docker     容器模式：整个应用栈（依赖 + 迁移 + 后端 + 前端 nginx）都用 deploy/compose.yaml 跑起来，浏览器打开 http://localhost:8088
REM   start.bat check      只检查环境（Docker、Go、Node、.env），不启动任何东西
REM   start.bat stop       停止开发模式启动的后端/前端窗口，并停掉依赖容器（数据保留）
REM   start.bat help       打印全部参数
REM
REM 可选参数（跟在模式后面）：-SkipDeps  -SkipInstall  -NoBrowser  -NoPull
chcp 65001 >nul
setlocal
set "MODE=%~1"
if "%MODE%"=="" set "MODE=dev"
if /i "%MODE%"=="help" goto :help
shift
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0start.ps1" -Mode %MODE% %1 %2 %3 %4 %5
set "CODE=%ERRORLEVEL%"
if not "%CODE%"=="0" echo.
if not "%CODE%"=="0" echo [exit code %CODE%] fix the problem above and run start.bat again.
if /i not "%MODE%"=="check" pause
exit /b %CODE%

:help
echo Usage:
echo   start.bat            dev mode: docker deps + go run backend + vite frontend, opens http://localhost:3000
echo   start.bat docker     full container stack via deploy/compose.yaml, opens http://localhost:8088
echo   start.bat check      check the environment only
echo   start.bat stop       stop dev backend/frontend windows and the dependency containers (data is kept)
echo Options: -SkipDeps (deps already running)  -SkipInstall (skip npm install)  -NoBrowser  -NoPull
exit /b 0
