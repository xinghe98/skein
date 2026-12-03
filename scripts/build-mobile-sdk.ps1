param(
    [string]$OutAAR = (Join-Path $PSScriptRoot "..\apps\android\libs\skein-mobile.aar"),
    [int]$AndroidAPI = 26
)

$ErrorActionPreference = "Stop"

if ($AndroidAPI -le 0) {
    throw "Invalid -AndroidAPI '$AndroidAPI'. Provide a positive Android API level (default: 26)."
}
if ([string]::IsNullOrWhiteSpace($OutAAR)) {
    $OutAAR = Join-Path $PSScriptRoot "..\apps\android\libs\skein-mobile.aar"
}
if (-not [System.IO.Path]::IsPathRooted($OutAAR)) {
    $OutAAR = Join-Path (Get-Location).Path $OutAAR
}
$OutAAR = [System.IO.Path]::GetFullPath($OutAAR)

$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path

function Resolve-GoTool {
    param([Parameter(Mandatory = $true)][string]$ToolName)

    $inPath = Get-Command $ToolName -ErrorAction SilentlyContinue
    if ($inPath) {
        return $inPath.Source
    }

    $candidates = New-Object System.Collections.Generic.List[string]
    $gobin = (& go env GOBIN 2>$null)
    if (-not [string]::IsNullOrWhiteSpace($gobin)) {
        $candidates.Add($gobin.Trim())
    }
    $gopathRaw = (& go env GOPATH 2>$null)
    if (-not [string]::IsNullOrWhiteSpace($gopathRaw)) {
        foreach ($entry in ($gopathRaw -split [System.IO.Path]::PathSeparator)) {
            if (-not [string]::IsNullOrWhiteSpace($entry)) {
                $candidates.Add((Join-Path $entry.Trim() "bin"))
            }
        }
    }

    foreach ($dir in $candidates) {
        foreach ($ext in @(".exe", "")) {
            $candidate = Join-Path $dir "$ToolName$ext"
            if (Test-Path -LiteralPath $candidate -PathType Leaf) {
                return $candidate
            }
        }
    }
    return $null
}

$origPath = $env:PATH
$origToolchain = $env:GOTOOLCHAIN
$origCgo = $env:CGO_ENABLED
$origAndroidHome = $env:ANDROID_HOME

Push-Location $repoRoot
try {
    $env:GOTOOLCHAIN = "auto"

    # 1. Verify Go toolchain
    if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
        throw @"
'go' was not found in PATH.
Install Go 1.24+ from https://go.dev/dl/ and ensure 'go' is available in PATH.
"@
    }

    # 2. Verify gomobile (and gobind) in PATH or GOPATH/bin
    $gomobileExe = Resolve-GoTool -ToolName "gomobile"
    if (-not $gomobileExe) {
        $gopathDisplay = (& go env GOPATH 2>$null)
        if ([string]::IsNullOrWhiteSpace($gopathDisplay)) { $gopathDisplay = "<GOPATH>" }
        throw @"
'gomobile' (golang.org/x/mobile/cmd/gomobile) was not found in PATH or GOPATH/bin.
Install and initialize gomobile with:
  go install golang.org/x/mobile/cmd/gomobile@latest
  go install golang.org/x/mobile/cmd/gobind@latest
  gomobile init
Then add '$gopathDisplay\bin' to your PATH.
"@
    }
    $gomobileDir = Split-Path -Parent $gomobileExe
    if ($env:PATH -notlike "*$gomobileDir*") {
        $env:PATH = "$gomobileDir$([System.IO.Path]::PathSeparator)$env:PATH"
    }

    $gobindExe = Resolve-GoTool -ToolName "gobind"
    if (-not $gobindExe) {
        throw @"
'gobind' (golang.org/x/mobile/cmd/gobind) was not found in PATH or GOPATH/bin.
Install it alongside gomobile with:
  go install golang.org/x/mobile/cmd/gobind@latest
  gomobile init
"@
    }

    # 3. Verify ANDROID_HOME and Android NDK
    $androidHome = $env:ANDROID_HOME
    if ([string]::IsNullOrWhiteSpace($androidHome) -and -not [string]::IsNullOrWhiteSpace($env:ANDROID_SDK_ROOT)) {
        $androidHome = $env:ANDROID_SDK_ROOT
        $env:ANDROID_HOME = $androidHome
    }
    if ([string]::IsNullOrWhiteSpace($androidHome) -or -not (Test-Path -LiteralPath $androidHome -PathType Container)) {
        throw @"
ANDROID_HOME is not set or points to a missing directory (current: '$androidHome').
Configure ANDROID_HOME to your Android SDK path, for example:
  `$env:ANDROID_HOME = "`$env:LOCALAPPDATA\Android\Sdk"
Ensure Android SDK Platform $AndroidAPI and Android NDK are installed via Android Studio SDK Manager or 'sdkmanager'.
"@
    }

    $ndkPresent = $false
    if (-not [string]::IsNullOrWhiteSpace($env:ANDROID_NDK_HOME) -and (Test-Path -LiteralPath $env:ANDROID_NDK_HOME -PathType Container)) {
        $ndkPresent = $true
    }
    if (-not $ndkPresent) {
        $ndkDir = Join-Path $androidHome "ndk"
        if (Test-Path -LiteralPath $ndkDir -PathType Container) {
            $ndkVersions = Get-ChildItem -LiteralPath $ndkDir -Directory -ErrorAction SilentlyContinue
            if ($ndkVersions -and $ndkVersions.Count -gt 0) {
                $ndkPresent = $true
            }
        }
    }
    if (-not $ndkPresent) {
        $ndkBundle = Join-Path $androidHome "ndk-bundle"
        if (Test-Path -LiteralPath $ndkBundle -PathType Container) {
            $ndkPresent = $true
        }
    }
    if (-not $ndkPresent) {
        throw @"
Android NDK was not found under '$androidHome\ndk\*' or '$androidHome\ndk-bundle', and ANDROID_NDK_HOME is unset.
Install Android NDK (Side by side) via:
  - Android Studio -> SDK Manager -> SDK Tools -> NDK (Side by side)
  - OR: sdkmanager "ndk;26.3.11579264" "platforms;android-$AndroidAPI"
Or set `$env:ANDROID_NDK_HOME to an installed NDK directory.
"@
    }

    # gomobile bind cross-compiles JNI C bridges using the NDK clang toolchain (requires CGO enabled internally).
    Remove-Item Env:\CGO_ENABLED -ErrorAction SilentlyContinue

    $outDir = Split-Path -Parent $OutAAR
    New-Item -ItemType Directory -Force -Path $outDir | Out-Null

    Write-Host "==> Building Android AAR via gomobile bind (API $AndroidAPI)..." -ForegroundColor Cyan
    # Quote -javapkg=... (and use an argument array) so Windows PowerShell 5.1 does not split at dots.
    $bindArgs = @(
        "bind"
        "-target=android"
        "-androidapi"
        "$AndroidAPI"
        "-javapkg=io.github.xinghe98.skein.core"
        "-o"
        $OutAAR
        "./pkg/mobile"
    )
    & $gomobileExe @bindArgs
    if ($LASTEXITCODE -ne 0) {
        throw "gomobile bind failed for Android target (exit code $LASTEXITCODE)"
    }
    if (-not (Test-Path -LiteralPath $OutAAR -PathType Leaf)) {
        throw "gomobile bind exited cleanly but did not produce '$OutAAR'"
    }

    $aarMB = [math]::Round((Get-Item -LiteralPath $OutAAR).Length / 1MB, 2)
    Write-Host "  [OK] $OutAAR (${aarMB} MB)" -ForegroundColor Green
}
finally {
    Pop-Location
    $env:PATH = $origPath
    if ($null -ne $origToolchain) { $env:GOTOOLCHAIN = $origToolchain } else { Remove-Item Env:\GOTOOLCHAIN -ErrorAction SilentlyContinue }
    if ($null -ne $origCgo) { $env:CGO_ENABLED = $origCgo } else { Remove-Item Env:\CGO_ENABLED -ErrorAction SilentlyContinue }
    if ($null -ne $origAndroidHome) { $env:ANDROID_HOME = $origAndroidHome } else { Remove-Item Env:\ANDROID_HOME -ErrorAction SilentlyContinue }
}
