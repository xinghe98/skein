$ErrorActionPreference = "Stop"

$targets = @(
    @{ GOOS = "windows"; GOARCH = "amd64"; Ext = ".exe" },
    @{ GOOS = "darwin";  GOARCH = "arm64"; Ext = ""     },
    @{ GOOS = "darwin";  GOARCH = "amd64"; Ext = ""     },
    @{ GOOS = "linux";   GOARCH = "amd64"; Ext = ""     }
)

$outDir = Join-Path $PSScriptRoot "..\build\cross-check"
New-Item -ItemType Directory -Force -Path $outDir | Out-Null

Write-Host "==> Auditing skeind dependency graph (must have 0 mygo dependencies)..." -ForegroundColor Cyan
$env:GOTOOLCHAIN = "auto"
$skeindDeps = go list -deps ./cmd/skeind
if ($LASTEXITCODE -ne 0) {
    throw "go list -deps ./cmd/skeind failed"
}
$forbidden = $skeindDeps | Where-Object { $_ -match "github\.com/egoist/mygo" }
if ($forbidden) {
    throw "Architecture violation: cmd/skeind depends on mygo: $($forbidden -join ', ')"
}
Write-Host "  [OK] cmd/skeind has zero mygo dependencies." -ForegroundColor Green

foreach ($t in $targets) {
    $goos = $t.GOOS
    $goarch = $t.GOARCH
    $ext = $t.Ext

    $env:CGO_ENABLED = "0"
    $env:GOOS = $goos
    $env:GOARCH = $goarch

    $daemonOut = Join-Path $outDir "skeind-$goos-$goarch$ext"
    $guiOut    = Join-Path $outDir "skein-$goos-$goarch$ext"

    Write-Host "==> Building CGO_ENABLED=0 $goos/$goarch (skeind + skein)..." -ForegroundColor Cyan
    go build -trimpath -ldflags="-s -w" -o $daemonOut ./cmd/skeind
    if ($LASTEXITCODE -ne 0) {
        throw "Failed building cmd/skeind for $goos/$goarch"
    }

    go build -trimpath -o $guiOut ./cmd/skein
    if ($LASTEXITCODE -ne 0) {
        throw "Failed building cmd/skein for $goos/$goarch"
    }

    $daemonMB = [math]::Round((Get-Item $daemonOut).Length / 1MB, 2)
    $guiMB    = [math]::Round((Get-Item $guiOut).Length / 1MB, 2)
    Write-Host "  [OK] $goos/$goarch -> skeind: ${daemonMB} MB, skein: ${guiMB} MB" -ForegroundColor Green
}

Remove-Item Env:\GOOS -ErrorAction SilentlyContinue
Remove-Item Env:\GOARCH -ErrorAction SilentlyContinue
Remove-Item Env:\CGO_ENABLED -ErrorAction SilentlyContinue
Write-Host "==> All cross-platform CGO_ENABLED=0 builds succeeded." -ForegroundColor Green
