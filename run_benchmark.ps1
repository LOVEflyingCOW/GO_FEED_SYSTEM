Set-Location "c:\Users\LEgion\Desktop\backend\feedsystem_video_go"
Write-Host "=== Running Feed Benchmarks ==="
Write-Host "Current dir: $(Get-Location)"
Write-Host ""

go test -bench=. -benchmem -run=^$ -benchtime=1s ./internal/feed/

Write-Host ""
Write-Host "=== Done ==="