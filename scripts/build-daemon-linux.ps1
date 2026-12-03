$ErrorActionPreference = "Stop"

$repoRoot = Resolve-Path (Join-Path $PSScriptRoot "..")
$outDir = Join-Path $repoRoot "build\linux"
New-Item -ItemType Directory -Force -Path $outDir | Out-Null

$env:GOTOOLCHAIN = "auto"
$env:CGO_ENABLED = "0"
$env:GOOS = "linux"

Push-Location $repoRoot
try {

foreach ($arch in @("amd64", "arm64")) {
    $env:GOARCH = $arch

    $daemonFile = Join-Path $outDir "skeind-linux-$arch"
    Write-Host "==> Building static headless skeind for linux/$arch..." -ForegroundColor Cyan
    go build -trimpath -ldflags="-s -w" -o $daemonFile ./cmd/skeind
    if ($LASTEXITCODE -ne 0) {
        throw "Failed building skeind for linux/$arch"
    }
    $daemonMB = [math]::Round((Get-Item $daemonFile).Length / 1MB, 2)
    Write-Host "  [OK] $daemonFile (${daemonMB} MB)" -ForegroundColor Green

    $relayFile = Join-Path $outDir "skein-relay-linux-$arch"
    Write-Host "==> Building static zero-telemetry skein-relay for linux/$arch..." -ForegroundColor Cyan
    go build -trimpath -ldflags="-s -w" -o $relayFile ./cmd/skein-relay
    if ($LASTEXITCODE -ne 0) {
        throw "Failed building skein-relay for linux/$arch"
    }
    $relayMB = [math]::Round((Get-Item $relayFile).Length / 1MB, 2)
    Write-Host "  [OK] $relayFile (${relayMB} MB)" -ForegroundColor Green
}

}
finally {
    Pop-Location
    Remove-Item Env:\GOOS -ErrorAction SilentlyContinue
    Remove-Item Env:\GOARCH -ErrorAction SilentlyContinue
    Remove-Item Env:\CGO_ENABLED -ErrorAction SilentlyContinue
}
