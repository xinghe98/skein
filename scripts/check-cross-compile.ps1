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
$headlessPkgs = @("./cmd/skeind", "./pkg/...", "./internal/...", "./plugins/...")
$deps = go list -deps @headlessPkgs
if ($LASTEXITCODE -ne 0) {
    throw "go list -deps failed"
}
$forbidden = $deps | Where-Object { $_ -match "github\.com/egoist/mygo" }
if ($forbidden) {
    throw "Architecture violation: non-desktop package depends on mygo: $($forbidden -join ', ')"
}
Write-Host "  [OK] skeind, pkg/*, internal/*, and plugins/* have zero mygo dependencies." -ForegroundColor Green

Write-Host "==> Auditing mobile physical isolation (pkg/mobile and apps/mobile must never reference desktop vim/plugin/plugins/mygo/WebView)..." -ForegroundColor Cyan
$mobileDeps = go list -deps ./pkg/mobile/...
if ($LASTEXITCODE -ne 0) {
    throw "go list -deps ./pkg/mobile/... failed"
}
$forbiddenMobileDeps = $mobileDeps | Where-Object { $_ -match "(^|/)internal/(vim|plugin)(/|$)|github\.com/xinghe98/skein/plugins(/|$)" }
if ($forbiddenMobileDeps) {
    throw "Architecture violation: mobile layer must never depend on desktop-only vim/plugin/plugins packages ($($forbiddenMobileDeps -join ', '))"
}

$repoRoot = Split-Path -Parent $PSScriptRoot
foreach ($mobileRel in @("apps\mobile")) {
    $mobileDir = Join-Path $repoRoot $mobileRel
    if (Test-Path $mobileDir) {
        foreach ($iosSrcRel in @("shared\src\iosMain", "shared\src\iosTest")) {
            $iosSrcDir = Join-Path $mobileDir $iosSrcRel
            if (Test-Path -LiteralPath $iosSrcDir) {
                throw "Architecture violation: KMP iOS source set directory must not exist: $iosSrcDir"
            }
        }
        $sourceFiles = Get-ChildItem -Path $mobileDir -Recurse -File |
            Where-Object {
                $_.FullName -notmatch "[\\/](build|\.gradle|\.idea|DerivedData|Pods|androidUnitTest|commonTest|SkeinTests)[\\/]" -and
                $_.Name -notmatch "Tests?\.(kt|swift)$" -and
                $_.Name -ne "README.md" -and
                $_.Extension -in @(".kt", ".kts", ".java", ".swift", ".m", ".mm", ".h", ".c", ".go", ".gradle", ".plist", ".pbxproj", ".xml", ".json", ".toml", ".yaml", ".yml")
            }
        if ($sourceFiles) {
            $vimMatches = Select-String -Path $sourceFiles.FullName -Pattern 'internal/(vim|plugin)|github\.com/xinghe98/skein/plugins(/|["''\s]|$)'
            if ($vimMatches) {
                $hits = ($vimMatches | ForEach-Object { "$($_.Path):$($_.LineNumber)" }) -join ", "
                throw "Architecture violation: mobile source in $mobileRel references desktop-only internal/vim, internal/plugin, or plugins ($hits)"
            }
            $webViewMatches = Select-String -Path $sourceFiles.FullName -Pattern "android\.webkit\.WebView|import\s+WebKit|\bWKWebView\b|\bUIWebView\b"
            if ($webViewMatches) {
                $hits = ($webViewMatches | ForEach-Object { "$($_.Path):$($_.LineNumber)" }) -join ", "
                throw "Architecture violation: mobile source in $mobileRel references forbidden WebView ($hits)"
            }
            $kmpIosMatches = Select-String -Path $sourceFiles.FullName -Pattern '\bSkeinShared\b|\biosMain\b|\biosTest\b|iosArm64\s*\(|iosSimulatorArm64\s*\(|named\s*\(\s*"ios|findByName\s*\(\s*"ios'
            if ($kmpIosMatches) {
                $hits = ($kmpIosMatches | ForEach-Object { "$($_.Path):$($_.LineNumber)" }) -join ", "
                throw "Architecture violation: iOS and Android UI layers must remain physically separated native stacks; forbidden KMP iOS coupling found ($hits)"
            }
        }
    }
}
Write-Host "  [OK] pkg/mobile and apps/mobile have zero desktop vim/plugin/plugins/WebView dependencies and zero KMP iOS UI coupling." -ForegroundColor Green

foreach ($t in $targets) {
    $goos = $t.GOOS
    $goarch = $t.GOARCH
    $ext = $t.Ext

    $env:CGO_ENABLED = "0"
    $env:GOOS = $goos
    $env:GOARCH = $goarch

    $daemonOut = Join-Path $outDir "skeind-$goos-$goarch$ext"
    $guiOut    = Join-Path $outDir "skein-$goos-$goarch$ext"

    Write-Host "==> Building CGO_ENABLED=0 $goos/$goarch (skeind + apps/desktop)..." -ForegroundColor Cyan
    go build -trimpath -ldflags="-s -w" -o $daemonOut ./cmd/skeind
    if ($LASTEXITCODE -ne 0) {
        throw "Failed building cmd/skeind for $goos/$goarch"
    }

    go build -trimpath -o $guiOut ./apps/desktop
    if ($LASTEXITCODE -ne 0) {
        throw "Failed building apps/desktop for $goos/$goarch"
    }

    $daemonMB = [math]::Round((Get-Item $daemonOut).Length / 1MB, 2)
    $guiMB    = [math]::Round((Get-Item $guiOut).Length / 1MB, 2)
    Write-Host "  [OK] $goos/$goarch -> skeind: ${daemonMB} MB, desktop: ${guiMB} MB" -ForegroundColor Green
}

Remove-Item Env:\GOOS -ErrorAction SilentlyContinue
Remove-Item Env:\GOARCH -ErrorAction SilentlyContinue
Remove-Item Env:\CGO_ENABLED -ErrorAction SilentlyContinue
Write-Host "==> All cross-platform CGO_ENABLED=0 builds succeeded." -ForegroundColor Green
