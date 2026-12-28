@echo off
cd /d c:\Users\LEgion\Desktop\backend\feedsystem_video_go
echo Running benchmarks in %cd%
echo.
go test -bench=. -benchmem -run=^$ -benchtime=1s ./internal/feed/
echo.
echo Done