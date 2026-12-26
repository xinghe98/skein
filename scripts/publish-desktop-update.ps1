<#
.SYNOPSIS
    Cross-platform Desktop (GUI + skeind) release builder & self-update publisher for skein.
.DESCRIPTION
    Cross-compiles static CGO_ENABLED=0 builds of ./cmd/skeind and ./apps/desktop for the
    requested desktop targets, packages deterministic archives (.zip for Windows, .tar.gz with
    0755 POSIX executable bits for macOS/Linux) via cmd/skein-pack, builds the standard Windows
    NSIS installer (dist/skein-setup-<version>-amd64.exe) when windows/amd64 is targeted and
    'mygo' CLI is available (unless -SkipInstaller), atomically publishes the archives and
    updates/manifest.json matching pkg/protocol/update.go, prunes stale archives (keeping the 2
    most recent per target), optionally installs the Windows build locally, and notifies a running
    local skeind instance when present.
.EXAMPLE
    .\scripts\publish-desktop-update.ps1
    .\scripts\publish-desktop-update.ps1 -Targets windows/amd64 -InstallLocal
    .\scripts\publish-desktop-update.ps1 -Targets "windows/amd64,darwin/arm64,linux/amd64" -Notes "Desktop self-update"
#>
[CmdletBinding(PositionalBinding = $false)]
param(
    [string]$HomeDir = "",
    [switch]$DevHome,
    [string]$UpdatesDir = "",
    [string[]]$Targets = @("windows/amd64", "darwin/arm64", "linux/amd64"),
    [string]$VersionName = "",
    [int]$VersionCode = 0,
    [string]$Notes = "",
    [switch]$SkipNotify,
    [switch]$SkipInstaller,
    [string]$DistDir = "",
    [switch]$InstallLocal,
    [string]$LocalInstallDir = ""
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$desktopMyGoJsonPath = Join-Path $repoRoot "apps\desktop\mygo.json"

function Get-UserHomeDir {
    if (-not [string]::IsNullOrWhiteSpace($env:USERPROFILE)) {
        return $env:USERPROFILE
    }
    $userProfile = [Environment]::GetFolderPath([Environment+SpecialFolder]::UserProfile)
    if (-not [string]::IsNullOrWhiteSpace($userProfile)) {
        return $userProfile
    }
    return $HOME
}

function Resolve-FullPath {
    param(
        [Parameter(Mandatory = $true)][string]$PathValue,
        [string]$BaseDir = (Get-Location).Path
    )
    $trimmed = $PathValue.Trim()
    if ([System.IO.Path]::IsPathRooted($trimmed)) {
        return [System.IO.Path]::GetFullPath($trimmed)
    }
    return [System.IO.Path]::GetFullPath((Join-Path $BaseDir $trimmed))
}

function Write-Utf8NoBomAtomic {
    param(
        [Parameter(Mandatory = $true)][string]$Path,
        [Parameter(Mandatory = $true)][string]$Content
    )
    $parent = Split-Path -Parent $Path
    if (-not [string]::IsNullOrWhiteSpace($parent)) {
        New-Item -ItemType Directory -Force -Path $parent | Out-Null
    }
    $tmpPath = "$Path.tmp"
    $utf8NoBom = New-Object System.Text.UTF8Encoding($false)
    [System.IO.File]::WriteAllText($tmpPath, $Content, $utf8NoBom)
    Move-Item -LiteralPath $tmpPath -Destination $Path -Force
}

function Invoke-NativeCaptured {
    param(
        [Parameter(Mandatory = $true)][string]$FilePath,
        [Parameter(Mandatory = $true)][string[]]$Arguments
    )
    $prevEap = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try {
        $lines = & $FilePath @Arguments 2>&1 | ForEach-Object { $_.ToString() }
        $exitCode = $LASTEXITCODE
        return [pscustomobject]@{
            ExitCode = $exitCode
            Output   = ($lines -join [Environment]::NewLine)
            Lines    = @($lines)
        }
    } finally {
        $ErrorActionPreference = $prevEap
    }
}

function Invoke-NativeSeparate {
    param(
        [Parameter(Mandatory = $true)][string]$FilePath,
        [Parameter(Mandatory = $true)][string[]]$Arguments
    )
    $tmpStderr = [System.IO.Path]::GetTempFileName()
    $prevEap = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try {
        $stdoutLines = & $FilePath @Arguments 2>$tmpStderr | ForEach-Object { $_.ToString() }
        $exitCode = $LASTEXITCODE
        $stderrText = ""
        if (Test-Path -LiteralPath $tmpStderr -PathType Leaf) {
            $stderrText = [System.IO.File]::ReadAllText($tmpStderr, [System.Text.Encoding]::UTF8).Trim()
        }
        return [pscustomobject]@{
            ExitCode = $exitCode
            StdOut   = ($stdoutLines -join [Environment]::NewLine).Trim()
            StdErr   = $stderrText
        }
    } finally {
        $ErrorActionPreference = $prevEap
        Remove-Item -LiteralPath $tmpStderr -Force -ErrorAction SilentlyContinue
    }
}

function Get-GitOutputOrEmpty {
    param([Parameter(Mandatory = $true)][string[]]$GitArgs)
    $gitCmd = Get-Command git -ErrorAction SilentlyContinue
    if (-not $gitCmd) {
        return ""
    }
    $res = Invoke-NativeCaptured -FilePath $gitCmd.Source -Arguments $GitArgs
    if ($res.ExitCode -ne 0) {
        return ""
    }
    return $res.Output.Trim()
}

function Normalize-PreservedJsonObject {
    param($Value)
    if ($null -eq $Value) {
        return $null
    }
    if ($Value -is [DateTime]) {
        return $Value.ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
    }
    if ($Value -is [DateTimeOffset]) {
        return $Value.ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
    }
    if ($Value -is [System.Collections.IDictionary]) {
        $out = [ordered]@{}
        foreach ($k in $Value.Keys) {
            $out[$k] = Normalize-PreservedJsonObject -Value $Value[$k]
        }
        return $out
    }
    if ($Value -is [System.Management.Automation.PSCustomObject]) {
        $out = [ordered]@{}
        foreach ($p in $Value.PSObject.Properties) {
            $out[$p.Name] = Normalize-PreservedJsonObject -Value $p.Value
        }
        return $out
    }
    if ($Value -is [System.Collections.IEnumerable] -and -not ($Value -is [string])) {
        $items = @()
        foreach ($item in $Value) {
            $items += ,(Normalize-PreservedJsonObject -Value $item)
        }
        return $items
    }
    return $Value
}

function Sanitize-FileNameSegment {
    param([Parameter(Mandatory = $true)][string]$Segment)
    $sanitized = $Segment.Trim() -replace '[\\/:*?"<>|\s]+', '-'
    while ($sanitized.Contains("..")) {
        $sanitized = $sanitized.Replace("..", "-")
    }
    $sanitized = $sanitized.Trim('.-')
    if ([string]::IsNullOrWhiteSpace($sanitized)) {
        return "0.1.28"
    }
    return $sanitized
}

function Get-OptionalPropertyValue {
    param(
        $Object,
        [Parameter(Mandatory = $true)][string]$Name
    )
    if ($null -eq $Object) {
        return $null
    }
    if ($Object -is [System.Collections.IDictionary]) {
        if ($Object.Contains($Name)) {
            return $Object[$Name]
        }
        return $null
    }
    $prop = $Object.PSObject.Properties[$Name]
    if ($null -ne $prop) {
        return $prop.Value
    }
    return $null
}

function Read-DefaultDesktopVersion {
    param([Parameter(Mandatory = $true)][string]$MyGoJsonPath)
    if (-not (Test-Path -LiteralPath $MyGoJsonPath -PathType Leaf)) {
        throw "Cannot auto-detect desktop version: missing '$MyGoJsonPath'. Pass -VersionName explicitly."
    }
    $raw = [System.IO.File]::ReadAllText($MyGoJsonPath, [System.Text.Encoding]::UTF8)
    $parsed = $raw | ConvertFrom-Json
    $ver = [string](Get-OptionalPropertyValue -Object $parsed -Name "version")
    $ver = $ver.Trim()
    if ([string]::IsNullOrWhiteSpace($ver)) {
        throw "Desktop version in '$MyGoJsonPath' is empty. Pass -VersionName explicitly."
    }
    return $ver
}

function Resolve-DesktopTargetSpecs {
    param([string[]]$RawTargets)
    $specByKey = @{
        "windows/amd64" = [pscustomobject]@{
            InputKey      = "windows/amd64"
            TargetKey     = "desktop-windows-amd64"
            GOOS          = "windows"
            GOARCH        = "amd64"
            Format        = "zip"
            ArchiveExt    = ".zip"
            GuiEntryName  = "skein.exe"
            DaemonEntry   = "skeind.exe"
            IsWindowsGui  = $true
        }
        "darwin/arm64" = [pscustomobject]@{
            InputKey      = "darwin/arm64"
            TargetKey     = "desktop-darwin-arm64"
            GOOS          = "darwin"
            GOARCH        = "arm64"
            Format        = "tar.gz"
            ArchiveExt    = ".tar.gz"
            GuiEntryName  = "skein"
            DaemonEntry   = "skeind"
            IsWindowsGui  = $false
        }
        "darwin/amd64" = [pscustomobject]@{
            InputKey      = "darwin/amd64"
            TargetKey     = "desktop-darwin-amd64"
            GOOS          = "darwin"
            GOARCH        = "amd64"
            Format        = "tar.gz"
            ArchiveExt    = ".tar.gz"
            GuiEntryName  = "skein"
            DaemonEntry   = "skeind"
            IsWindowsGui  = $false
        }
        "linux/amd64" = [pscustomobject]@{
            InputKey      = "linux/amd64"
            TargetKey     = "desktop-linux-amd64"
            GOOS          = "linux"
            GOARCH        = "amd64"
            Format        = "tar.gz"
            ArchiveExt    = ".tar.gz"
            GuiEntryName  = "skein"
            DaemonEntry   = "skeind"
            IsWindowsGui  = $false
        }
    }

    $aliasMap = @{
        "desktop-windows-amd64" = "windows/amd64"
        "desktop-darwin-arm64"  = "darwin/arm64"
        "desktop-darwin-amd64"  = "darwin/amd64"
        "desktop-linux-amd64"   = "linux/amd64"
    }

    $resolved = New-Object System.Collections.Generic.List[object]
    $seen = New-Object System.Collections.Generic.HashSet[string] ([System.StringComparer]::OrdinalIgnoreCase)

    foreach ($item in $RawTargets) {
        if ($null -eq $item) { continue }
        foreach ($piece in ($item -split ',')) {
            $token = $piece.Trim().ToLowerInvariant()
            if ([string]::IsNullOrWhiteSpace($token)) { continue }
            if ($aliasMap.ContainsKey($token)) {
                $token = $aliasMap[$token]
            }
            if (-not $specByKey.ContainsKey($token)) {
                throw "Unsupported desktop target '$piece'. Supported targets: windows/amd64, darwin/arm64, darwin/amd64, linux/amd64."
            }
            if ($seen.Add($token)) {
                $resolved.Add($specByKey[$token])
            }
        }
    }

    if ($resolved.Count -eq 0) {
        throw "No desktop targets specified. Provide one or more of: windows/amd64, darwin/arm64, darwin/amd64, linux/amd64."
    }
    return @($resolved.ToArray())
}

function Test-IsWindowsHost {
    if ([System.Environment]::OSVersion.Platform -eq [System.PlatformID]::Win32NT) {
        return $true
    }
    return $false
}

# Validate arguments and resolve paths.
if ($DevHome -and -not [string]::IsNullOrWhiteSpace($HomeDir)) {
    throw "Cannot specify both -DevHome and -HomeDir."
}

$goCmd = Get-Command go -ErrorAction SilentlyContinue
if (-not $goCmd) {
    throw "'go' toolchain was not found on PATH."
}
$goExe = $goCmd.Source

$targetSpecs = @(Resolve-DesktopTargetSpecs -RawTargets $Targets)

$userHome = Get-UserHomeDir
if ($DevHome) {
    $resolvedHome = Join-Path $repoRoot ".skein-dev"
} elseif (-not [string]::IsNullOrWhiteSpace($HomeDir)) {
    $resolvedHome = Resolve-FullPath -PathValue $HomeDir
} elseif (-not [string]::IsNullOrWhiteSpace($env:SKEIN_HOME)) {
    $resolvedHome = Resolve-FullPath -PathValue $env:SKEIN_HOME
} else {
    $resolvedHome = Join-Path $userHome ".skein"
}

if (-not [string]::IsNullOrWhiteSpace($UpdatesDir)) {
    $resolvedUpdatesDir = Resolve-FullPath -PathValue $UpdatesDir
} else {
    $resolvedUpdatesDir = Join-Path $resolvedHome "updates"
}

if ([string]::IsNullOrWhiteSpace($VersionName)) {
    $resolvedVersionName = Read-DefaultDesktopVersion -MyGoJsonPath $desktopMyGoJsonPath
} else {
    $resolvedVersionName = $VersionName.Trim()
}
if ([string]::IsNullOrWhiteSpace($resolvedVersionName)) {
    throw "Invalid -VersionName: must not be empty."
}

if (-not [string]::IsNullOrWhiteSpace($DistDir)) {
    $resolvedDistDir = Resolve-FullPath -PathValue $DistDir
} else {
    $resolvedDistDir = Join-Path $repoRoot "dist"
}

$savedEnv = @{
    CGO_ENABLED  = $env:CGO_ENABLED
    GOOS         = $env:GOOS
    GOARCH       = $env:GOARCH
    GOTOOLCHAIN  = $env:GOTOOLCHAIN
    MYGO_LDFLAGS = $env:MYGO_LDFLAGS
}

$stagingRoot = Join-Path ([System.IO.Path]::GetTempPath()) ("skein-desktop-publish-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $stagingRoot | Out-Null

Push-Location $repoRoot
try {
    # -------------------------------------------------------------------------
    # 1. Inspect existing manifest.json (preserve other targets & derive code)
    # -------------------------------------------------------------------------
    $manifestPath = Join-Path $resolvedUpdatesDir "manifest.json"
    $existingManifest = $null
    [long]$maxPrevVersionCode = 0L

    if (Test-Path -LiteralPath $manifestPath -PathType Leaf) {
        try {
            $rawManifest = [System.IO.File]::ReadAllText($manifestPath, [System.Text.Encoding]::UTF8)
            if (-not [string]::IsNullOrWhiteSpace($rawManifest)) {
                $existingManifest = $rawManifest | ConvertFrom-Json
                $existingReleases = Get-OptionalPropertyValue -Object $existingManifest -Name "releases"
                if ($null -ne $existingReleases) {
                    foreach ($prop in $existingReleases.PSObject.Properties) {
                        if ($null -eq $prop.Value) { continue }
                        $prevRaw = Get-OptionalPropertyValue -Object $prop.Value -Name "version_code"
                        $parsedPrev = 0L
                        if ($null -ne $prevRaw -and [long]::TryParse([string]$prevRaw, [ref]$parsedPrev) -and $parsedPrev -gt $maxPrevVersionCode) {
                            $maxPrevVersionCode = $parsedPrev
                        }
                    }
                }
            }
        } catch {
            Write-Warning "Existing manifest '$manifestPath' could not be parsed ($($_.Exception.Message)); a fresh manifest will be written."
            $existingManifest = $null
        }
    }

    if ($VersionCode -gt 0) {
        $resolvedVersionCode = $VersionCode
    } else {
        [long]$epochBase = 1700000000L
        [long]$timeBasedCode = [DateTimeOffset]::UtcNow.ToUnixTimeSeconds() - $epochBase
        if ($timeBasedCode -lt 1L) {
            $timeBasedCode = 1L
        }
        [long]$candidateCode = $timeBasedCode
        if ($maxPrevVersionCode -ge $candidateCode) {
            $candidateCode = $maxPrevVersionCode + 1L
        }
        [long]$maxInt32 = [long][int]::MaxValue
        if ($candidateCode -gt $maxInt32) {
            $candidateCode = $maxInt32
        }
        $resolvedVersionCode = [int]$candidateCode
    }

    $gitCommit = Get-GitOutputOrEmpty -GitArgs @("rev-parse", "--short", "HEAD")
    $resolvedNotes = $Notes.Trim()
    if ([string]::IsNullOrWhiteSpace($resolvedNotes)) {
        $resolvedNotes = Get-GitOutputOrEmpty -GitArgs @("log", "-1", "--pretty=%s")
    }

    $safeVersionSegment = Sanitize-FileNameSegment -Segment $resolvedVersionName
    New-Item -ItemType Directory -Force -Path $resolvedUpdatesDir | Out-Null

    # Preserve all existing release entries not being rebuilt in this run.
    $builtKeySet = New-Object System.Collections.Generic.HashSet[string] ([System.StringComparer]::OrdinalIgnoreCase)
    foreach ($spec in $targetSpecs) {
        $null = $builtKeySet.Add($spec.TargetKey)
    }

    $releasesMap = [ordered]@{}
    if ($null -ne $existingManifest) {
        $existingReleases = Get-OptionalPropertyValue -Object $existingManifest -Name "releases"
        if ($null -ne $existingReleases) {
            foreach ($prop in $existingReleases.PSObject.Properties) {
                $normName = $prop.Name.Trim().ToLowerInvariant()
                if (-not $builtKeySet.Contains($normName)) {
                    $releasesMap[$prop.Name] = Normalize-PreservedJsonObject -Value $prop.Value
                }
            }
        }
    }

    # -------------------------------------------------------------------------
    # 2. Cross-Compile, Package, Update Manifest Map, and Prune per Target
    # -------------------------------------------------------------------------
    $publishedSummaries = New-Object System.Collections.Generic.List[object]
    $windowsStagedGui = ""
    $windowsStagedDaemon = ""
    $windowsMyGoBundleDir = ""
    $windowsInstallerPath = ""
    $windowsInstallerStatus = ""
    $macBundleStatuses = New-Object System.Collections.Generic.List[string]
    $mygoCmd = Get-Command mygo -ErrorAction SilentlyContinue
    $manifestUpdatedAtUtc = [DateTimeOffset]::UtcNow.ToString("yyyy-MM-ddTHH:mm:ssZ")

    foreach ($spec in $targetSpecs) {
        $targetStageDir = Join-Path $stagingRoot $spec.TargetKey
        New-Item -ItemType Directory -Force -Path $targetStageDir | Out-Null

        $stagedDaemonPath = Join-Path $targetStageDir $spec.DaemonEntry
        $stagedGuiPath = Join-Path $targetStageDir $spec.GuiEntryName

        Write-Host "==> [$($spec.TargetKey)] Cross-compiling skeind & skein (GOOS=$($spec.GOOS) GOARCH=$($spec.GOARCH) CGO_ENABLED=0)..." -ForegroundColor Cyan

        $env:GOTOOLCHAIN = "auto"
        $env:CGO_ENABLED = "0"
        $env:GOOS = $spec.GOOS
        $env:GOARCH = $spec.GOARCH

        # Build ./cmd/skeind
        $daemonLdFlags = "-s -w"
        $daemonBuildRes = Invoke-NativeCaptured -FilePath $goExe -Arguments @(
            "build", "-trimpath", "-ldflags", $daemonLdFlags, "-o", $stagedDaemonPath, "./cmd/skeind"
        )
        if ($daemonBuildRes.ExitCode -ne 0 -or -not (Test-Path -LiteralPath $stagedDaemonPath -PathType Leaf)) {
            if (-not [string]::IsNullOrWhiteSpace($daemonBuildRes.Output)) {
                Write-Host $daemonBuildRes.Output
            }
            throw "Failed compiling ./cmd/skeind for $($spec.GOOS)/$($spec.GOARCH) (exit code $($daemonBuildRes.ExitCode))."
        }

        # Build ./apps/desktop
        $builtViaMyGo = $false
        if ($spec.TargetKey -eq "desktop-windows-amd64" -and $null -ne $mygoCmd) {
            $mygoOutDir = Join-Path $targetStageDir "mygo-out"
            $desktopDir = Join-Path $repoRoot "apps\desktop"
            $stagedResDir = Join-Path $desktopDir "resources\windows-amd64"
            $stagedResDaemon = Join-Path $stagedResDir "skeind.exe"
            $catalogGenPath = Join-Path $desktopDir "locales\catalog_gen.go"
            $hadCatalogGen = Test-Path -LiteralPath $catalogGenPath -PathType Leaf
            $savedCatalogBytes = $null
            if ($hadCatalogGen) {
                $savedCatalogBytes = [System.IO.File]::ReadAllBytes($catalogGenPath)
            }
            $hadStagedResDir = Test-Path -LiteralPath $stagedResDir

            $mygoLdParts = New-Object System.Collections.Generic.List[string]
            $mygoLdParts.Add("-X")
            $mygoLdParts.Add("github.com/xinghe98/skein/apps/desktop/internal/gui.desktopAppBuildCode=$resolvedVersionCode")
            if (-not [string]::IsNullOrWhiteSpace($gitCommit)) {
                $mygoLdParts.Add("-X")
                $mygoLdParts.Add("github.com/xinghe98/skein/apps/desktop/internal/gui.desktopAppGitCommit=$gitCommit")
            }

            $mygoArgs = New-Object System.Collections.Generic.List[string]
            $mygoArgs.Add("build")
            $mygoArgs.Add("-platform"); $mygoArgs.Add("windows/amd64")
            $mygoArgs.Add("-version"); $mygoArgs.Add($resolvedVersionName)
            $mygoArgs.Add("-o"); $mygoArgs.Add($mygoOutDir)
            if ($SkipInstaller) {
                $mygoArgs.Add("-skip-installer")
            }

            $modeLabel = if ($SkipInstaller) { "icon-embedded skein.exe (installer skipped)" } else { "icon-embedded skein.exe + NSIS setup installer" }
            Write-Host "==> [$($spec.TargetKey)] Building $modeLabel via mygo build..." -ForegroundColor Cyan

            try {
                New-Item -ItemType Directory -Force -Path $stagedResDir | Out-Null
                Copy-Item -LiteralPath $stagedDaemonPath -Destination $stagedResDaemon -Force

                Remove-Item Env:\GOOS -ErrorAction SilentlyContinue
                Remove-Item Env:\GOARCH -ErrorAction SilentlyContinue
                $env:GOTOOLCHAIN = "auto"
                $env:CGO_ENABLED = "0"
                $env:MYGO_LDFLAGS = ($mygoLdParts -join " ")

                Push-Location $desktopDir
                try {
                    $mygoRes = Invoke-NativeCaptured -FilePath $mygoCmd.Source -Arguments $mygoArgs.ToArray()
                } finally {
                    Pop-Location
                }
                if ($mygoRes.ExitCode -ne 0) {
                    if (-not [string]::IsNullOrWhiteSpace($mygoRes.Output)) {
                        Write-Host $mygoRes.Output
                    }
                    throw "mygo build failed for windows/amd64 (exit code $($mygoRes.ExitCode))."
                }
            } finally {
                if ($null -eq $savedEnv["MYGO_LDFLAGS"]) {
                    Remove-Item Env:\MYGO_LDFLAGS -ErrorAction SilentlyContinue
                } else {
                    $env:MYGO_LDFLAGS = $savedEnv["MYGO_LDFLAGS"]
                }
                if (-not $hadStagedResDir -and (Test-Path -LiteralPath $stagedResDir)) {
                    Remove-Item -LiteralPath $stagedResDir -Recurse -Force -ErrorAction SilentlyContinue
                } elseif (Test-Path -LiteralPath $stagedResDaemon -PathType Leaf) {
                    Remove-Item -LiteralPath $stagedResDaemon -Force -ErrorAction SilentlyContinue
                }
                # Preserve original catalog_gen.go bytes so an older PATH mygo CLI never dirties git status.
                if ($hadCatalogGen -and $null -ne $savedCatalogBytes) {
                    [System.IO.File]::WriteAllBytes($catalogGenPath, $savedCatalogBytes)
                }
            }

            $mygoWinDir = Join-Path $mygoOutDir "windows-amd64"
            $mygoBuiltGui = Join-Path $mygoWinDir "skein.exe"
            if (-not (Test-Path -LiteralPath $mygoBuiltGui -PathType Leaf)) {
                throw "mygo build succeeded but '$mygoBuiltGui' was not found."
            }
            Copy-Item -LiteralPath $mygoBuiltGui -Destination $stagedGuiPath -Force
            $windowsMyGoBundleDir = $mygoWinDir
            $builtViaMyGo = $true

            if ($SkipInstaller) {
                $windowsInstallerStatus = "skipped (-SkipInstaller)"
            } else {
                $installerCandidate = Join-Path $mygoWinDir "skein-setup-$resolvedVersionName-amd64.exe"
                if (-not (Test-Path -LiteralPath $installerCandidate -PathType Leaf)) {
                    $foundSetup = Get-ChildItem -LiteralPath $mygoOutDir -Filter "skein-setup-*-amd64.exe" -Recurse -File -ErrorAction SilentlyContinue | Select-Object -First 1
                    if ($null -ne $foundSetup) {
                        $installerCandidate = $foundSetup.FullName
                    }
                }
                if (Test-Path -LiteralPath $installerCandidate -PathType Leaf) {
                    New-Item -ItemType Directory -Force -Path $resolvedDistDir | Out-Null
                    $destInstallerName = "skein-setup-$safeVersionSegment-amd64.exe"
                    $destInstallerPath = Join-Path $resolvedDistDir $destInstallerName
                    $destInstallerTmp = "$destInstallerPath.tmp"
                    Copy-Item -LiteralPath $installerCandidate -Destination $destInstallerTmp -Force
                    Move-Item -LiteralPath $destInstallerTmp -Destination $destInstallerPath -Force
                    $windowsInstallerPath = $destInstallerPath
                    $installerMB = [math]::Round((Get-Item -LiteralPath $destInstallerPath).Length / 1MB, 2)
                    $windowsInstallerStatus = "$destInstallerPath (${installerMB} MB)"
                    Write-Host "  [OK] Windows NSIS installer -> $destInstallerPath (${installerMB} MB)" -ForegroundColor Green

                    # Best-effort sync of unpacked dist/windows-amd64 folder (non-fatal if currently running).
                    $distWinDir = Join-Path $resolvedDistDir "windows-amd64"
                    try {
                        New-Item -ItemType Directory -Force -Path $distWinDir | Out-Null
                        foreach ($f in (Get-ChildItem -LiteralPath $mygoWinDir -File -ErrorAction SilentlyContinue)) {
                            if ($f.Name -like "skein-setup-*.exe") { continue }
                            $dstFile = Join-Path $distWinDir $f.Name
                            Copy-Item -LiteralPath $f.FullName -Destination $dstFile -Force -ErrorAction Stop
                        }
                    } catch {
                        Write-Warning "Skipped refreshing unpacked '$distWinDir' (likely in use): $($_.Exception.Message)"
                    }
                } else {
                    $windowsInstallerStatus = "warning: mygo build did not produce skein-setup-*-amd64.exe"
                    Write-Warning $windowsInstallerStatus
                }
            }
        } elseif ($spec.GOOS -eq "darwin" -and $null -ne $mygoCmd) {
            $mygoOutDir = Join-Path $targetStageDir "mygo-out"
            $desktopDir = Join-Path $repoRoot "apps\desktop"
            $platDirName = "darwin-$($spec.GOARCH)"
            $stagedResDir = Join-Path $desktopDir "resources\$platDirName"
            $stagedResDaemon = Join-Path $stagedResDir "skeind"
            $catalogGenPath = Join-Path $desktopDir "locales\catalog_gen.go"
            $hadCatalogGen = Test-Path -LiteralPath $catalogGenPath -PathType Leaf
            $savedCatalogBytes = $null
            if ($hadCatalogGen) {
                $savedCatalogBytes = [System.IO.File]::ReadAllBytes($catalogGenPath)
            }
            $hadStagedResDir = Test-Path -LiteralPath $stagedResDir

            $mygoLdParts = New-Object System.Collections.Generic.List[string]
            $mygoLdParts.Add("-X")
            $mygoLdParts.Add("github.com/xinghe98/skein/apps/desktop/internal/gui.desktopAppBuildCode=$resolvedVersionCode")
            if (-not [string]::IsNullOrWhiteSpace($gitCommit)) {
                $mygoLdParts.Add("-X")
                $mygoLdParts.Add("github.com/xinghe98/skein/apps/desktop/internal/gui.desktopAppGitCommit=$gitCommit")
            }

            $isMacHost = [System.Runtime.InteropServices.RuntimeInformation]::IsOSPlatform([System.Runtime.InteropServices.OSPlatform]::OSX)
            $mygoArgs = New-Object System.Collections.Generic.List[string]
            $mygoArgs.Add("build")
            $mygoArgs.Add("-platform"); $mygoArgs.Add("darwin/$($spec.GOARCH)")
            $mygoArgs.Add("-version"); $mygoArgs.Add($resolvedVersionName)
            $mygoArgs.Add("-o"); $mygoArgs.Add($mygoOutDir)
            if ($SkipInstaller -or -not $isMacHost) {
                $mygoArgs.Add("-skip-dmg")
            }

            Write-Host "==> [$($spec.TargetKey)] Building macOS skein.app bundle via mygo build..." -ForegroundColor Cyan

            try {
                New-Item -ItemType Directory -Force -Path $stagedResDir | Out-Null
                Copy-Item -LiteralPath $stagedDaemonPath -Destination $stagedResDaemon -Force

                Remove-Item Env:\GOOS -ErrorAction SilentlyContinue
                Remove-Item Env:\GOARCH -ErrorAction SilentlyContinue
                $env:GOTOOLCHAIN = "auto"
                $env:CGO_ENABLED = "0"
                $env:MYGO_LDFLAGS = ($mygoLdParts -join " ")

                Push-Location $desktopDir
                try {
                    $mygoRes = Invoke-NativeCaptured -FilePath $mygoCmd.Source -Arguments $mygoArgs.ToArray()
                } finally {
                    Pop-Location
                }
                if ($mygoRes.ExitCode -ne 0) {
                    if (-not [string]::IsNullOrWhiteSpace($mygoRes.Output)) {
                        Write-Host $mygoRes.Output
                    }
                    throw "mygo build failed for darwin/$($spec.GOARCH) (exit code $($mygoRes.ExitCode))."
                }
            } finally {
                if ($null -eq $savedEnv["MYGO_LDFLAGS"]) {
                    Remove-Item Env:\MYGO_LDFLAGS -ErrorAction SilentlyContinue
                } else {
                    $env:MYGO_LDFLAGS = $savedEnv["MYGO_LDFLAGS"]
                }
                if (-not $hadStagedResDir -and (Test-Path -LiteralPath $stagedResDir)) {
                    Remove-Item -LiteralPath $stagedResDir -Recurse -Force -ErrorAction SilentlyContinue
                } elseif (Test-Path -LiteralPath $stagedResDaemon -PathType Leaf) {
                    Remove-Item -LiteralPath $stagedResDaemon -Force -ErrorAction SilentlyContinue
                }
                if ($hadCatalogGen -and $null -ne $savedCatalogBytes) {
                    [System.IO.File]::WriteAllBytes($catalogGenPath, $savedCatalogBytes)
                }
            }

            $mygoMacDir = Join-Path $mygoOutDir $platDirName
            $mygoAppBundle = Join-Path $mygoMacDir "skein.app"
            $mygoBuiltGui = Join-Path $mygoAppBundle "Contents\MacOS\skein"
            if (-not (Test-Path -LiteralPath $mygoBuiltGui -PathType Leaf)) {
                throw "mygo build succeeded for darwin/$($spec.GOARCH), but '$mygoBuiltGui' was not found."
            }
            Copy-Item -LiteralPath $mygoBuiltGui -Destination $stagedGuiPath -Force
            $builtViaMyGo = $true

            if (-not $SkipInstaller) {
                New-Item -ItemType Directory -Force -Path $resolvedDistDir | Out-Null

                # If built natively on macOS, copy the native .dmg directly to dist/.
                $nativeDmg = Get-ChildItem -LiteralPath $mygoOutDir -Filter "*.dmg" -Recurse -File -ErrorAction SilentlyContinue | Select-Object -First 1
                if ($null -ne $nativeDmg) {
                    $destDmgPath = Join-Path $resolvedDistDir "skein-$safeVersionSegment-$($spec.GOARCH).dmg"
                    $destDmgTmp = "$destDmgPath.tmp"
                    Copy-Item -LiteralPath $nativeDmg.FullName -Destination $destDmgTmp -Force
                    Move-Item -LiteralPath $destDmgTmp -Destination $destDmgPath -Force
                    $dmgMB = [math]::Round((Get-Item -LiteralPath $destDmgPath).Length / 1MB, 2)
                    $macBundleStatuses.Add("darwin/$($spec.GOARCH) DMG -> $destDmgPath (${dmgMB} MB)")
                    Write-Host "  [OK] macOS DMG -> $destDmgPath (${dmgMB} MB)" -ForegroundColor Green
                }

                # Pack skein.app bundle archive into dist/ so publish-web-ota.ps1 can build a real HFS+ .dmg on Linux Docker too.
                $tarCmd = Get-Command tar -ErrorAction SilentlyContinue
                if ($null -ne $tarCmd) {
                    $destAppTarPath = Join-Path $resolvedDistDir "skein-macos-$($spec.GOARCH)-app-$safeVersionSegment.tar.gz"
                    $destAppTarTmp = "$destAppTarPath.tmp"
                    $tarRes = Invoke-NativeCaptured -FilePath $tarCmd.Source -Arguments @("-czf", $destAppTarTmp, "-C", $mygoMacDir, "skein.app")
                    if ($tarRes.ExitCode -eq 0 -and (Test-Path -LiteralPath $destAppTarTmp -PathType Leaf)) {
                        Move-Item -LiteralPath $destAppTarTmp -Destination $destAppTarPath -Force
                        $appTarMB = [math]::Round((Get-Item -LiteralPath $destAppTarPath).Length / 1MB, 2)
                        $macBundleStatuses.Add("darwin/$($spec.GOARCH) .app bundle -> $destAppTarPath (${appTarMB} MB)")
                        Write-Host "  [OK] macOS .app bundle -> $destAppTarPath (${appTarMB} MB)" -ForegroundColor Green
                    } else {
                        Remove-Item -LiteralPath $destAppTarTmp -Force -ErrorAction SilentlyContinue
                        Write-Warning "Failed archiving skein.app for darwin/$($spec.GOARCH): $($tarRes.Output)"
                    }
                }
            }
        }

        if (-not $builtViaMyGo) {
            if ($spec.TargetKey -eq "desktop-windows-amd64") {
                $windowsInstallerStatus = if ($SkipInstaller) { "skipped (-SkipInstaller)" } else { "skipped ('mygo' CLI not found on PATH)" }
            }
            $desktopLdParts = New-Object System.Collections.Generic.List[string]
            $desktopLdParts.Add("-s")
            $desktopLdParts.Add("-w")
            if ($spec.IsWindowsGui) {
                $desktopLdParts.Add("-H=windowsgui")
            }
            $desktopLdParts.Add("-X")
            $desktopLdParts.Add("github.com/xinghe98/skein/apps/desktop/internal/gui.desktopAppBuildCode=$resolvedVersionCode")
            if (-not [string]::IsNullOrWhiteSpace($gitCommit)) {
                $desktopLdParts.Add("-X")
                $desktopLdParts.Add("github.com/xinghe98/skein/apps/desktop/internal/gui.desktopAppGitCommit=$gitCommit")
            }
            $desktopLdFlags = $desktopLdParts -join " "

            $guiBuildRes = Invoke-NativeCaptured -FilePath $goExe -Arguments @(
                "build", "-trimpath", "-ldflags", $desktopLdFlags, "-o", $stagedGuiPath, "./apps/desktop"
            )
            if ($guiBuildRes.ExitCode -ne 0 -or -not (Test-Path -LiteralPath $stagedGuiPath -PathType Leaf)) {
                if (-not [string]::IsNullOrWhiteSpace($guiBuildRes.Output)) {
                    Write-Host $guiBuildRes.Output
                }
                throw "Failed compiling ./apps/desktop for $($spec.GOOS)/$($spec.GOARCH) (exit code $($guiBuildRes.ExitCode))."
            }
        }

        if ($spec.TargetKey -eq "desktop-windows-amd64") {
            $windowsStagedGui = $stagedGuiPath
            $windowsStagedDaemon = $stagedDaemonPath
        }

        # Pack archive via cmd/skein-pack using native host GOOS/GOARCH.
        Remove-Item Env:\GOOS -ErrorAction SilentlyContinue
        Remove-Item Env:\GOARCH -ErrorAction SilentlyContinue
        $env:CGO_ENABLED = "0"
        $env:GOTOOLCHAIN = "auto"

        $archiveFileName = "skein-$($spec.TargetKey)-$safeVersionSegment-$resolvedVersionCode$($spec.ArchiveExt)"
        $archiveOutPath = Join-Path $resolvedUpdatesDir $archiveFileName

        Write-Host "==> [$($spec.TargetKey)] Packing '$archiveFileName' via cmd/skein-pack..." -ForegroundColor Cyan
        $packRes = Invoke-NativeSeparate -FilePath $goExe -Arguments @(
            "run", "./cmd/skein-pack",
            "-format", $spec.Format,
            "-out", $archiveOutPath,
            "-file", "$($spec.GuiEntryName)=$stagedGuiPath",
            "-file", "$($spec.DaemonEntry)=$stagedDaemonPath"
        )
        if ($packRes.ExitCode -ne 0) {
            if (-not [string]::IsNullOrWhiteSpace($packRes.StdErr)) {
                Write-Host $packRes.StdErr
            }
            throw "cmd/skein-pack failed for $($spec.TargetKey) (exit code $($packRes.ExitCode))."
        }

        $packJson = $null
        try {
            $packJson = $packRes.StdOut | ConvertFrom-Json
        } catch {
            throw "Failed to parse JSON output from cmd/skein-pack for $($spec.TargetKey): '$($packRes.StdOut)' ($($_.Exception.Message))"
        }

        [long]$archiveSizeBytes = [long](Get-OptionalPropertyValue -Object $packJson -Name "size_bytes")
        $archiveSha256 = ([string](Get-OptionalPropertyValue -Object $packJson -Name "sha256")).Trim().ToLowerInvariant()
        if ($archiveSizeBytes -le 0L -or $archiveSha256 -notmatch '^[0-9a-f]{64}$') {
            throw "cmd/skein-pack returned invalid metadata for $($spec.TargetKey): size_bytes=$archiveSizeBytes sha256='$archiveSha256'"
        }

        $shortSha12 = $archiveSha256.Substring(0, 12)
        $builtAtUtc = [DateTimeOffset]::UtcNow.ToString("yyyy-MM-ddTHH:mm:ssZ")
        $manifestUpdatedAtUtc = $builtAtUtc
        $releaseId = "$($spec.TargetKey)-release-$resolvedVersionCode-$shortSha12"

        $releaseEntry = [ordered]@{
            target       = $spec.TargetKey
            channel      = "release"
            release_id   = $releaseId
            version_name = $resolvedVersionName
            version_code = [long]$resolvedVersionCode
            file_name    = $archiveFileName
            size_bytes   = $archiveSizeBytes
            sha256       = $archiveSha256
            git_commit   = $gitCommit
            built_at     = $builtAtUtc
            notes        = $resolvedNotes
            source       = "daemon"
        }
        $releasesMap[$spec.TargetKey] = $releaseEntry

        # Prune stale archives matching skein-$targetKey-*.zip / *.tar.gz (keep 2 most recent, never deleting new file).
        $matchingArchives = @(
            @(Get-ChildItem -LiteralPath $resolvedUpdatesDir -Filter "skein-$($spec.TargetKey)-*.zip" -File -ErrorAction SilentlyContinue) +
            @(Get-ChildItem -LiteralPath $resolvedUpdatesDir -Filter "skein-$($spec.TargetKey)-*.tar.gz" -File -ErrorAction SilentlyContinue)
        )
        $orderedArchives = @(
            $matchingArchives | Sort-Object `
                @{ Expression = { $_.Name -ieq $archiveFileName }; Descending = $true }, `
                @{ Expression = { $_.LastWriteTimeUtc }; Descending = $true }, `
                @{ Expression = { $_.Name }; Descending = $true }
        )
        $prunedCount = 0
        if ($orderedArchives.Count -gt 2) {
            foreach ($stale in ($orderedArchives | Select-Object -Skip 2)) {
                try {
                    Remove-Item -LiteralPath $stale.FullName -Force -ErrorAction Stop
                    $prunedCount++
                } catch {
                    Write-Warning "Could not remove old archive '$($stale.FullName)': $($_.Exception.Message)"
                }
            }
        }

        $sizeMB = [math]::Round($archiveSizeBytes / 1MB, 2)
        Write-Host "  [OK] $($spec.TargetKey) -> $archiveFileName (${sizeMB} MB, sha256=$($archiveSha256.Substring(0, 12))...)" -ForegroundColor Green

        $publishedSummaries.Add([pscustomobject]@{
            Target      = $spec.TargetKey
            VersionName = $resolvedVersionName
            VersionCode = $resolvedVersionCode
            ReleaseID   = $releaseId
            FileName    = $archiveFileName
            Path        = $archiveOutPath
            SizeBytes   = $archiveSizeBytes
            SizeMB      = $sizeMB
            SHA256      = $archiveSha256
            PrunedCount = $prunedCount
        })
    }

    # -------------------------------------------------------------------------
    # 3. Atomically Write <UpdatesDir>/manifest.json (UTF-8 without BOM)
    # -------------------------------------------------------------------------
    $manifestObj = [ordered]@{
        schema_version = 1
        updated_at     = $manifestUpdatedAtUtc
        releases       = $releasesMap
    }
    $manifestJson = ($manifestObj | ConvertTo-Json -Depth 10) + "`n"
    Write-Utf8NoBomAtomic -Path $manifestPath -Content $manifestJson

    # -------------------------------------------------------------------------
    # 4. Optional Local Windows Install (-InstallLocal)
    # -------------------------------------------------------------------------
    $localInstallStatus = ""
    if ($InstallLocal) {
        if ([string]::IsNullOrWhiteSpace($windowsStagedGui) -or [string]::IsNullOrWhiteSpace($windowsStagedDaemon)) {
            $localInstallStatus = "skipped (windows/amd64 was not included in -Targets)"
            Write-Warning "-InstallLocal was specified, but 'windows/amd64' was not built in this run."
        } else {
            if (-not [string]::IsNullOrWhiteSpace($LocalInstallDir)) {
                $resolvedInstallDir = Resolve-FullPath -PathValue $LocalInstallDir
            } elseif (-not [string]::IsNullOrWhiteSpace($env:LOCALAPPDATA)) {
                $resolvedInstallDir = Join-Path $env:LOCALAPPDATA "Programs\skein"
            } else {
                $resolvedInstallDir = Join-Path $userHome "AppData\Local\Programs\skein"
            }

            Write-Host "==> Installing local Windows binaries into '$resolvedInstallDir'..." -ForegroundColor Cyan
            try {
                New-Item -ItemType Directory -Force -Path $resolvedInstallDir | Out-Null

                $destGui = Join-Path $resolvedInstallDir "skein.exe"
                $destDaemon = Join-Path $resolvedInstallDir "skeind.exe"
                $destGuiTmp = "$destGui.tmp"
                $destDaemonTmp = "$destDaemon.tmp"

                Copy-Item -LiteralPath $windowsStagedGui -Destination $destGuiTmp -Force
                Move-Item -LiteralPath $destGuiTmp -Destination $destGui -Force

                Copy-Item -LiteralPath $windowsStagedDaemon -Destination $destDaemonTmp -Force
                Move-Item -LiteralPath $destDaemonTmp -Destination $destDaemon -Force

                # Copy bundled runtime resources (e.g. ghostty-vt.dll, icon*.png) when produced by mygo build.
                if (-not [string]::IsNullOrWhiteSpace($windowsMyGoBundleDir) -and (Test-Path -LiteralPath $windowsMyGoBundleDir -PathType Container)) {
                    foreach ($resFile in (Get-ChildItem -LiteralPath $windowsMyGoBundleDir -File -ErrorAction SilentlyContinue)) {
                        if ($resFile.Name -ieq "skein.exe" -or $resFile.Name -ieq "skeind.exe" -or $resFile.Name -like "skein-setup-*.exe" -or $resFile.Name -ieq ".mygo-files") {
                            continue
                        }
                        $destRes = Join-Path $resolvedInstallDir $resFile.Name
                        try {
                            Copy-Item -LiteralPath $resFile.FullName -Destination $destRes -Force -ErrorAction Stop
                        } catch {
                            # Resource (e.g. ghostty-vt.dll) may already be present and loaded; non-fatal.
                        }
                    }
                }

                $localInstallStatus = $destGui
                Write-Host "  [OK] Installed locally: $destGui (and skeind.exe)" -ForegroundColor Green
            } catch {
                $localInstallStatus = "failed: $($_.Exception.Message)"
                Write-Warning "Local install into '$resolvedInstallDir' failed (close any running skein.exe / skeind.exe and retry): $($_.Exception.Message)"
            }
        }
    }

    # -------------------------------------------------------------------------
    # 5. Instant Notify Running Local skeind (non-fatal)
    # -------------------------------------------------------------------------
    $notifyStatus = "skipped (-SkipNotify)"
    if (-not $SkipNotify) {
        $daemonEndpointFile = Join-Path $resolvedHome "daemon.json"
        if (-not (Test-Path -LiteralPath $daemonEndpointFile -PathType Leaf)) {
            $notifyStatus = "daemon not running (no daemon.json in '$resolvedHome'; skeind will pick up manifest on start)"
        } else {
            Write-Host "==> Notifying running skeind (home='$resolvedHome')..." -ForegroundColor Cyan
            Remove-Item Env:\GOOS -ErrorAction SilentlyContinue
            Remove-Item Env:\GOARCH -ErrorAction SilentlyContinue
            $env:GOTOOLCHAIN = "auto"
            $env:CGO_ENABLED = "0"

            $notifyResult = $null
            if ((Test-IsWindowsHost) -and -not [string]::IsNullOrWhiteSpace($windowsStagedDaemon) -and (Test-Path -LiteralPath $windowsStagedDaemon -PathType Leaf)) {
                $notifyResult = Invoke-NativeCaptured -FilePath $windowsStagedDaemon -Arguments @("updates", "refresh", "-home", $resolvedHome)
            } else {
                $builtDaemonExe = Join-Path $repoRoot "build\debug\skeind.exe"
                $useBuiltDaemon = $false
                if ((Test-IsWindowsHost) -and (Test-Path -LiteralPath $builtDaemonExe -PathType Leaf)) {
                    $exeTime = (Get-Item -LiteralPath $builtDaemonExe).LastWriteTimeUtc
                    $newerSource = Get-ChildItem -LiteralPath (Join-Path $repoRoot "cmd\skeind") -Filter "*.go" -File -ErrorAction SilentlyContinue |
                        Where-Object { $_.LastWriteTimeUtc -gt $exeTime } |
                        Select-Object -First 1
                    if ($null -eq $newerSource) {
                        $useBuiltDaemon = $true
                    }
                }

                if ($useBuiltDaemon) {
                    $notifyResult = Invoke-NativeCaptured -FilePath $builtDaemonExe -Arguments @("updates", "refresh", "-home", $resolvedHome)
                } elseif (Get-Command go -ErrorAction SilentlyContinue) {
                    $notifyResult = Invoke-NativeCaptured -FilePath $goExe -Arguments @("run", "./cmd/skeind", "updates", "refresh", "-home", $resolvedHome)
                } elseif ((Test-IsWindowsHost) -and (Test-Path -LiteralPath $builtDaemonExe -PathType Leaf)) {
                    $notifyResult = Invoke-NativeCaptured -FilePath $builtDaemonExe -Arguments @("updates", "refresh", "-home", $resolvedHome)
                } else {
                    $notifyStatus = "warning: neither 'go' nor 'build\debug\skeind.exe' was found; daemon watcher will pick up manifest within 3s"
                    Write-Warning $notifyStatus
                }
            }

            if ($null -ne $notifyResult) {
                if ($notifyResult.ExitCode -eq 0) {
                    $notifyStatus = "notified running skeind immediately"
                } else {
                    $notifyStatus = "warning: skeind notify returned exit code $($notifyResult.ExitCode) (daemon may not be running; watcher picks up manifest within 3s or on start)"
                    Write-Warning $notifyStatus
                }
            }
        }
    }

    # -------------------------------------------------------------------------
    # 6. Summary Table Output
    # -------------------------------------------------------------------------
    Write-Host ""
    Write-Host "========================================================================================" -ForegroundColor Green
    Write-Host " Desktop Release Updates Published (v$resolvedVersionName, code=$resolvedVersionCode)" -ForegroundColor Green
    Write-Host "========================================================================================" -ForegroundColor Green
    $fmt = "  {0,-22} {1,-12} {2,9}  {3,-14} {4}"
    Write-Host ($fmt -f "Target", "Version", "Size", "SHA-256", "File") -ForegroundColor Cyan
    Write-Host ("  " + ("-" * 84)) -ForegroundColor DarkGray
    foreach ($item in $publishedSummaries) {
        $sizeText = ("{0:N2} MB" -f $item.SizeMB)
        $shaPrefix = $item.SHA256.Substring(0, 12) + ".."
        Write-Host ($fmt -f $item.Target, $item.VersionName, $sizeText, $shaPrefix, $item.FileName)
    }
    Write-Host ""
    Write-Host "  Updates Dir     : $resolvedUpdatesDir"
    Write-Host "  Manifest Path   : $manifestPath"
    if (-not [string]::IsNullOrWhiteSpace($gitCommit)) {
        Write-Host "  Git Commit      : $gitCommit"
    }
    $totalPruned = 0
    foreach ($item in $publishedSummaries) { $totalPruned += $item.PrunedCount }
    if ($totalPruned -gt 0) {
        Write-Host "  Pruned Archives : $totalPruned"
    }
    if (-not [string]::IsNullOrWhiteSpace($windowsInstallerStatus)) {
        Write-Host "  Win Installer   : $windowsInstallerStatus"
    }
    foreach ($macStatus in $macBundleStatuses) {
        Write-Host "  macOS Bundle    : $macStatus"
    }
    if (-not [string]::IsNullOrWhiteSpace($localInstallStatus)) {
        Write-Host "  Local Install   : $localInstallStatus"
    }
    Write-Host "  Daemon Notify   : $notifyStatus"
    Write-Host "========================================================================================" -ForegroundColor Green
} finally {
    Pop-Location
    foreach ($k in $savedEnv.Keys) {
        if ($null -eq $savedEnv[$k]) {
            Remove-Item -Path ("Env:" + $k) -ErrorAction SilentlyContinue
        } else {
            Set-Item -Path ("Env:" + $k) -Value $savedEnv[$k]
        }
    }
    if (Test-Path -LiteralPath $stagingRoot) {
        Remove-Item -LiteralPath $stagingRoot -Recurse -Force -ErrorAction SilentlyContinue
    }
}
