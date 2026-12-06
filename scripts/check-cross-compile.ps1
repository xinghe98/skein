$ErrorActionPreference = "Stop"

$targets = @(
    @{ GOOS = "windows"; GOARCH = "amd64"; Ext = ".exe" },
    @{ GOOS = "darwin";  GOARCH = "arm64"; Ext = ""     },
    @{ GOOS = "darwin";  GOARCH = "amd64"; Ext = ""     },
    @{ GOOS = "linux";   GOARCH = "amd64"; Ext = ""     }
)

$outDir = Join-Path $PSScriptRoot "..\build\cross-check"
New-Item -ItemType Directory -Force -Path $outDir | Out-Null

Write-Host "==> Auditing headless & mobile dependency graph (must have 0 mygo dependencies outside apps/desktop)..." -ForegroundColor Cyan
$env:GOTOOLCHAIN = "auto"
$headlessPkgs = @("./cmd/skeind", "./cmd/skein-relay", "./pkg/...", "./internal/...")
$deps = go list -deps @headlessPkgs
if ($LASTEXITCODE -ne 0) {
    throw "go list -deps failed"
}
$forbidden = $deps | Where-Object { $_ -match "github\.com/egoist/mygo" }
if ($forbidden) {
    throw "Architecture violation: non-desktop package depends on mygo: $($forbidden -join ', ')"
}
Write-Host "  [OK] skeind, skein-relay, pkg/*, and internal/* have zero mygo dependencies." -ForegroundColor Green

Write-Host "==> Auditing mobile physical isolation (pkg/mobile and apps/mobile must never reference desktop vim/plugin/mygo/WebView)..." -ForegroundColor Cyan
$mobileDeps = go list -deps ./pkg/mobile/...
if ($LASTEXITCODE -ne 0) {
    throw "go list -deps ./pkg/mobile/... failed"
}
$forbiddenMobileDeps = $mobileDeps | Where-Object { $_ -match "(^|/)internal/(vim|plugin)(/|$)" }
if ($forbiddenMobileDeps) {
    throw "Architecture violation: mobile layer must never depend on desktop-only vim/plugin packages ($($forbiddenMobileDeps -join ', '))"
}

$repoRoot = Split-Path -Parent $PSScriptRoot
foreach ($mobileRel in @("apps\mobile")) {
    $mobileDir = Join-Path $repoRoot $mobileRel
    if (Test-Path $mobileDir) {
        $sourceFiles = Get-ChildItem -Path $mobileDir -Recurse -File |
            Where-Object {
                $_.FullName -notmatch "[\\/](build|\.gradle|\.idea|DerivedData|Pods|androidUnitTest|commonTest)[\\/]" -and
                $_.Name -notmatch "Test\.kt$" -and
                $_.Extension -in @(".kt", ".kts", ".java", ".swift", ".m", ".mm", ".h", ".c", ".go", ".gradle", ".plist", ".pbxproj", ".xml", ".json", ".toml", ".yaml", ".yml")
            }
        if ($sourceFiles) {
            $vimMatches = Select-String -Path $sourceFiles.FullName -Pattern "internal/(vim|plugin)"
            if ($vimMatches) {
                $hits = ($vimMatches | ForEach-Object { "$($_.Path):$($_.LineNumber)" }) -join ", "
                throw "Architecture violation: mobile source in $mobileRel references desktop-only internal/vim or internal/plugin ($hits)"
            }
            $webViewMatches = Select-String -Path $sourceFiles.FullName -Pattern "android\.webkit\.WebView|import\s+WebKit|\bWKWebView\b"
            if ($webViewMatches) {
                $hits = ($webViewMatches | ForEach-Object { "$($_.Path):$($_.LineNumber)" }) -join ", "
                throw "Architecture violation: mobile source in $mobileRel references forbidden WebView ($hits)"
            }
        }
    }
}
Write-Host "  [OK] pkg/mobile and apps/mobile have zero desktop vim/plugin/WebView dependencies." -ForegroundColor Green

foreach ($t in $targets) {
    $goos = $t.GOOS
    $goarch = $t.GOARCH
    $ext = $t.Ext

    $env:CGO_ENABLED = "0"
    $env:GOOS = $goos
    $env:GOARCH = $goarch

    $daemonOut = Join-Path $outDir "skeind-$goos-$goarch$ext"
    $relayOut  = Join-Path $outDir "skein-relay-$goos-$goarch$ext"
    $guiOut    = Join-Path $outDir "skein-$goos-$goarch$ext"

    Write-Host "==> Building CGO_ENABLED=0 $goos/$goarch (skeind + skein-relay + apps/desktop)..." -ForegroundColor Cyan
    go build -trimpath -ldflags="-s -w" -o $daemonOut ./cmd/skeind
    if ($LASTEXITCODE -ne 0) {
        throw "Failed building cmd/skeind for $goos/$goarch"
    }

    go build -trimpath -ldflags="-s -w" -o $relayOut ./cmd/skein-relay
    if ($LASTEXITCODE -ne 0) {
        throw "Failed building cmd/skein-relay for $goos/$goarch"
    }

    go build -trimpath -o $guiOut ./apps/desktop
    if ($LASTEXITCODE -ne 0) {
        throw "Failed building apps/desktop for $goos/$goarch"
    }

    $daemonMB = [math]::Round((Get-Item $daemonOut).Length / 1MB, 2)
    $relayMB  = [math]::Round((Get-Item $relayOut).Length / 1MB, 2)
    $guiMB    = [math]::Round((Get-Item $guiOut).Length / 1MB, 2)
    Write-Host "  [OK] $goos/$goarch -> skeind: ${daemonMB} MB, skein-relay: ${relayMB} MB, desktop: ${guiMB} MB" -ForegroundColor Green
}

Remove-Item Env:\GOOS -ErrorAction SilentlyContinue
Remove-Item Env:\GOARCH -ErrorAction SilentlyContinue
Remove-Item Env:\CGO_ENABLED -ErrorAction SilentlyContinue
Write-Host "==> All cross-platform CGO_ENABLED=0 builds succeeded." -ForegroundColor Green
