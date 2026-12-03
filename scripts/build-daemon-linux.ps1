$ErrorActionPreference = "Stop"

$outDir = Join-Path $PSScriptRoot "..\build\linux"
New-Item -ItemType Directory -Force -Path $outDir | Out-Null

$env:GOTOOLCHAIN = "auto"
$env:CGO_ENABLED = "0"
$env:GOOS = "linux"

foreach ($arch in @("amd64", "arm64")) {
    $env:GOARCH = $arch
    $outFile = Join-Path $outDir "skeind-linux-$arch"
    Write-Host "==> Building static headless skeind for linux/$arch..." -ForegroundColor Cyan
    go build -trimpath -ldflags="-s -w" -o $outFile ./cmd/skeind
    if ($LASTEXITCODE -ne 0) {
        throw "Failed building skeind for linux/$arch"
    }
    $sizeMB = [math]::Round((Get-Item $outFile).Length / 1MB, 2)
    Write-Host "  [OK] $outFile (${sizeMB} MB)" -ForegroundColor Green
}

Remove-Item Env:\GOOS -ErrorAction SilentlyContinue
Remove-Item Env:\GOARCH -ErrorAction SilentlyContinue
Remove-Item Env:\CGO_ENABLED -ErrorAction SilentlyContinue
