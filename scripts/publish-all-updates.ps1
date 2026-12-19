<#
.SYNOPSIS
    One-click multi-platform update builder and optional remote Linux distributor for skein.
.DESCRIPTION
    Orchestrates Android Release publishing (scripts/publish-mobile-update.ps1) and cross-platform
    Desktop publishing (scripts/publish-desktop-update.ps1) against a shared local updates directory
    (or temporary staging directory when -SkipLocalPublish is set), then optionally upgrades a
    remote Linux skeind daemon via deploy/linux/deploy-remote.ps1 -Upgrade, atomically uploads ONLY
    the newly built artifacts and merged manifest.json (preserving all untouched remote targets),
    prunes stale archives per target on the remote host, and refreshes remote skeind.
.EXAMPLE
    .\scripts\publish-all-updates.ps1
    .\scripts\publish-all-updates.ps1 -RemoteTarget lcg@192.168.31.9 -InstallLocal
    .\scripts\publish-all-updates.ps1 -RemoteTarget lcg@192.168.31.9 -SkipMobile -DesktopTargets "windows/amd64,linux/amd64"
    .\scripts\publish-all-updates.ps1 -RemoteTarget lcg@192.168.31.9 -SkipLocalPublish -SkipGoCore
#>
[CmdletBinding(PositionalBinding = $false)]
param(
    [string]$RemoteTarget = "",
    [int]$SshPort = 0,
    [string]$SshKey = "",
    [string]$RemoteHomeDir = "~/.skein",
    [string]$RemoteUpdatesDir = "",
    [string]$RemoteSkeindBin = "~/.local/bin/skeind",
    [switch]$SkipRemoteDaemon,
    [switch]$SkipMobile,
    [switch]$SkipDesktop,
    [switch]$SkipGoCore,
    [switch]$SkipLocalPublish,
    [switch]$SkipNotify,
    [switch]$SkipInstaller,
    [string]$DistDir = "",
    [string[]]$DesktopTargets = @("windows/amd64", "darwin/arm64", "linux/amd64"),
    [string]$HomeDir = "",
    [switch]$DevHome,
    [string]$UpdatesDir = "",
    [string]$VersionName = "",
    [int]$VersionCode = 0,
    [string]$Notes = "",
    [switch]$InstallLocal,
    [string]$LocalInstallDir = "",
    [switch]$SkipWebOta,
    [string]$WebOtaDir = "~/skein-ota",
    [int]$WebOtaPort = 8091,
    [string]$WebOtaUrl = "",
    [int]$WebOtaKeepHistory = 5,
    [string]$IosUrl = "",
    [string]$IosIpaPath = ""
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$desktopMyGoJsonPath = Join-Path $repoRoot "apps\desktop\mygo.json"
$mobilePublishScript = Join-Path $PSScriptRoot "publish-mobile-update.ps1"
$desktopPublishScript = Join-Path $PSScriptRoot "publish-desktop-update.ps1"
$webOtaPublishScript = Join-Path $PSScriptRoot "publish-web-ota.ps1"
$deployRemoteScript = Join-Path $repoRoot "deploy\linux\deploy-remote.ps1"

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

function ConvertTo-ShSingleQuoted {
    param([Parameter(Mandatory = $true)][string]$Value)
    return "'" + ($Value -replace "'", "'\''") + "'"
}

function ConvertTo-StrictLF {
    param([Parameter(Mandatory = $true)][string]$Text)
    return ($Text -replace "`r`n", "`n" -replace "`r", "`n")
}

function Write-Utf8NoBomLF {
    param(
        [Parameter(Mandatory = $true)][string]$Path,
        [Parameter(Mandatory = $true)][string]$Content
    )
    $parent = Split-Path -Parent $Path
    if (-not [string]::IsNullOrWhiteSpace($parent)) {
        New-Item -ItemType Directory -Force -Path $parent | Out-Null
    }
    $normalized = ConvertTo-StrictLF -Text $Content
    $utf8NoBom = New-Object System.Text.UTF8Encoding($false)
    [System.IO.File]::WriteAllText($Path, $normalized, $utf8NoBom)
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
            StdOut   = ($stdoutLines -join "`n").Trim()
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
    $res = Invoke-NativeSeparate -FilePath $gitCmd.Source -Arguments $GitArgs
    if ($res.ExitCode -ne 0) {
        return ""
    }
    return $res.StdOut.Trim()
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

function Read-DefaultDesktopVersion {
    param([Parameter(Mandatory = $true)][string]$MyGoJsonPath)
    if (-not (Test-Path -LiteralPath $MyGoJsonPath -PathType Leaf)) {
        throw "Cannot auto-detect version: missing '$MyGoJsonPath'. Pass -VersionName explicitly."
    }
    $raw = [System.IO.File]::ReadAllText($MyGoJsonPath, [System.Text.Encoding]::UTF8)
    $parsed = $raw | ConvertFrom-Json
    $ver = [string](Get-OptionalPropertyValue -Object $parsed -Name "version")
    $ver = $ver.Trim()
    if ([string]::IsNullOrWhiteSpace($ver)) {
        throw "Version field in '$MyGoJsonPath' is empty. Pass -VersionName explicitly."
    }
    return $ver
}

function Resolve-DesktopTargetKeys {
    param([string[]]$RawTargets)
    $map = @{
        "windows/amd64"         = "desktop-windows-amd64"
        "desktop-windows-amd64" = "desktop-windows-amd64"
        "darwin/arm64"          = "desktop-darwin-arm64"
        "desktop-darwin-arm64"  = "desktop-darwin-arm64"
        "darwin/amd64"          = "desktop-darwin-amd64"
        "desktop-darwin-amd64"  = "desktop-darwin-amd64"
        "linux/amd64"           = "desktop-linux-amd64"
        "desktop-linux-amd64"   = "desktop-linux-amd64"
    }

    $keys = New-Object System.Collections.Generic.List[string]
    $seen = New-Object System.Collections.Generic.HashSet[string] ([System.StringComparer]::OrdinalIgnoreCase)

    foreach ($item in $RawTargets) {
        if ($null -eq $item) { continue }
        foreach ($piece in ($item -split ',')) {
            $token = $piece.Trim().ToLowerInvariant()
            if ([string]::IsNullOrWhiteSpace($token)) { continue }
            if (-not $map.ContainsKey($token)) {
                throw "Unsupported desktop target '$piece'. Supported targets: windows/amd64, darwin/arm64, darwin/amd64, linux/amd64."
            }
            $canonical = $map[$token]
            if ($seen.Add($canonical)) {
                $keys.Add($canonical)
            }
        }
    }

    if ($keys.Count -eq 0) {
        throw "No desktop targets specified in -DesktopTargets."
    }
    return @($keys.ToArray())
}

function Expand-RemotePosixPath {
    param(
        [Parameter(Mandatory = $true)][string]$RawPath,
        [Parameter(Mandatory = $true)][string]$RemoteHome
    )
    $p = $RawPath.Trim()
    $cleanHome = $RemoteHome.TrimEnd('/')
    if ([string]::IsNullOrEmpty($cleanHome)) {
        $cleanHome = "/"
    }
    if ($p -eq "~") {
        return $cleanHome
    }
    if ($p.StartsWith("~/")) {
        if ($cleanHome -eq "/") {
            return "/" + $p.Substring(2).TrimStart('/')
        }
        return $cleanHome + "/" + $p.Substring(2)
    }
    if ($p.Length -gt 1) {
        return $p.TrimEnd('/')
    }
    return $p
}

function Get-MaxManifestVersionCode {
    param([Parameter(Mandatory = $true)][string]$ManifestFilePath)
    [long]$maxCode = 0L
    if (-not (Test-Path -LiteralPath $ManifestFilePath -PathType Leaf)) {
        return $maxCode
    }
    try {
        $raw = [System.IO.File]::ReadAllText($ManifestFilePath, [System.Text.Encoding]::UTF8)
        if ([string]::IsNullOrWhiteSpace($raw)) {
            return $maxCode
        }
        $parsed = $raw | ConvertFrom-Json
        $releases = Get-OptionalPropertyValue -Object $parsed -Name "releases"
        if ($null -ne $releases) {
            foreach ($prop in $releases.PSObject.Properties) {
                if ($null -eq $prop.Value) { continue }
                $vcRaw = Get-OptionalPropertyValue -Object $prop.Value -Name "version_code"
                $vc = 0L
                if ($null -ne $vcRaw -and [long]::TryParse([string]$vcRaw, [ref]$vc) -and $vc -gt $maxCode) {
                    $maxCode = $vc
                }
            }
        }
    } catch {
        # Ignore malformed local manifest here; child publisher handles warning.
    }
    return $maxCode
}

# -----------------------------------------------------------------------------
# Validate Arguments & Preconditions
# -----------------------------------------------------------------------------
if ($DevHome -and -not [string]::IsNullOrWhiteSpace($HomeDir)) {
    throw "Cannot specify both -DevHome and -HomeDir."
}

$hasRemote = -not [string]::IsNullOrWhiteSpace($RemoteTarget)
$remoteTargetTrimmed = $RemoteTarget.Trim()

if ($SkipMobile -and $SkipDesktop -and (-not $hasRemote -or $SkipRemoteDaemon)) {
    throw "Nothing to do: both -SkipMobile and -SkipDesktop were specified without a remote daemon upgrade."
}

if ($SkipLocalPublish -and -not $hasRemote -and -not $InstallLocal) {
    throw "-SkipLocalPublish requires -RemoteTarget (or -InstallLocal); otherwise built artifacts would be discarded."
}

$sshExe = ""
$scpExe = ""
$sshOpts = New-Object System.Collections.Generic.List[string]
$scpOpts = New-Object System.Collections.Generic.List[string]

if ($hasRemote) {
    $sshCmd = Get-Command ssh -ErrorAction SilentlyContinue
    $scpCmd = Get-Command scp -ErrorAction SilentlyContinue
    if (-not $sshCmd) {
        throw "Required OpenSSH tool 'ssh' was not found on PATH."
    }
    if (-not $scpCmd) {
        throw "Required OpenSSH tool 'scp' was not found on PATH."
    }
    $sshExe = $sshCmd.Source
    $scpExe = $scpCmd.Source

    if ($SshPort -gt 0) {
        $sshOpts.Add("-p"); $sshOpts.Add([string]$SshPort)
        $scpOpts.Add("-P"); $scpOpts.Add([string]$SshPort)
    }
    if (-not [string]::IsNullOrWhiteSpace($SshKey)) {
        if (-not (Test-Path -LiteralPath $SshKey -PathType Leaf)) {
            throw "SSH identity key not found: '$SshKey'."
        }
        $sshOpts.Add("-i"); $sshOpts.Add($SshKey)
        $scpOpts.Add("-i"); $scpOpts.Add($SshKey)
    }
}

$plannedDesktopKeys = @()
if (-not $SkipDesktop) {
    $plannedDesktopKeys = @(Resolve-DesktopTargetKeys -RawTargets $DesktopTargets)
}

$builtTargetKeys = New-Object System.Collections.Generic.List[string]
if (-not $SkipMobile) {
    $builtTargetKeys.Add("android")
}
foreach ($dk in $plannedDesktopKeys) {
    $builtTargetKeys.Add($dk)
}

# -----------------------------------------------------------------------------
# 1. Resolve Shared VersionName, Notes, and Local Working Updates Directory
# -----------------------------------------------------------------------------
if ([string]::IsNullOrWhiteSpace($VersionName)) {
    $resolvedVersionName = Read-DefaultDesktopVersion -MyGoJsonPath $desktopMyGoJsonPath
} else {
    $resolvedVersionName = $VersionName.Trim()
}
if ([string]::IsNullOrWhiteSpace($resolvedVersionName)) {
    throw "Invalid -VersionName: must not be empty."
}

$tempDirsToClean = New-Object System.Collections.Generic.List[string]

Push-Location $repoRoot
try {
    $resolvedNotes = $Notes.Trim()
    if ([string]::IsNullOrWhiteSpace($resolvedNotes)) {
        $resolvedNotes = Get-GitOutputOrEmpty -GitArgs @("log", "-1", "--pretty=%s")
    }

    $userHome = Get-UserHomeDir
    if ($DevHome) {
        $resolvedLocalHome = Join-Path $repoRoot ".skein-dev"
    } elseif (-not [string]::IsNullOrWhiteSpace($HomeDir)) {
        $resolvedLocalHome = Resolve-FullPath -PathValue $HomeDir
    } elseif (-not [string]::IsNullOrWhiteSpace($env:SKEIN_HOME)) {
        $resolvedLocalHome = Resolve-FullPath -PathValue $env:SKEIN_HOME
    } else {
        $resolvedLocalHome = Join-Path $userHome ".skein"
    }

    if ($SkipLocalPublish) {
        $workingUpdatesDir = Join-Path ([System.IO.Path]::GetTempPath()) ("skein-all-updates-stage-" + [System.Guid]::NewGuid().ToString("N"))
        New-Item -ItemType Directory -Force -Path $workingUpdatesDir | Out-Null
        $tempDirsToClean.Add($workingUpdatesDir)
    } elseif (-not [string]::IsNullOrWhiteSpace($UpdatesDir)) {
        $workingUpdatesDir = Resolve-FullPath -PathValue $UpdatesDir
    } else {
        $workingUpdatesDir = Join-Path $resolvedLocalHome "updates"
    }

    # Compute a unified monotonic VersionCode so Mobile & Desktop share the same build code.
    if ($VersionCode -gt 0) {
        $resolvedVersionCode = $VersionCode
    } else {
        [long]$maxLocalCode = 0L
        if (-not $SkipLocalPublish) {
            $maxLocalCode = Get-MaxManifestVersionCode -ManifestFilePath (Join-Path $workingUpdatesDir "manifest.json")
        }
        [long]$epochBase = 1700000000L
        [long]$timeCode = [DateTimeOffset]::UtcNow.ToUnixTimeSeconds() - $epochBase
        if ($timeCode -lt 1L) { $timeCode = 1L }
        [long]$candidateCode = $timeCode
        if ($maxLocalCode -ge $candidateCode) {
            $candidateCode = $maxLocalCode + 1L
        }
        [long]$maxInt32 = [long][int]::MaxValue
        if ($candidateCode -gt $maxInt32) {
            $candidateCode = $maxInt32
        }
        $resolvedVersionCode = [int]$candidateCode
    }

    Write-Host "==> Publishing Skein updates v$resolvedVersionName (versionCode=$resolvedVersionCode)" -ForegroundColor Cyan
    if ($SkipLocalPublish) {
        Write-Host "    Mode          : remote-only staging ($workingUpdatesDir)" -ForegroundColor Yellow
    } else {
        Write-Host "    Local Updates : $workingUpdatesDir"
    }
    if ($hasRemote) {
        Write-Host "    Remote Target : $remoteTargetTrimmed"
    }

    # -------------------------------------------------------------------------
    # 2. Build & Publish Mobile (Android) unless -SkipMobile
    # -------------------------------------------------------------------------
    if (-not $SkipMobile) {
        Write-Host ""
        Write-Host "==> [1/3] Running Android mobile publisher..." -ForegroundColor Cyan
        $mobileParams = @{
            UpdatesDir  = $workingUpdatesDir
            VersionName = $resolvedVersionName
            VersionCode = $resolvedVersionCode
            Notes       = $resolvedNotes
        }
        if (-not $SkipLocalPublish) {
            if ($DevHome) {
                $mobileParams["DevHome"] = $true
            } elseif (-not [string]::IsNullOrWhiteSpace($HomeDir)) {
                $mobileParams["HomeDir"] = $resolvedLocalHome
            }
        }
        if ($SkipGoCore) {
            $mobileParams["SkipGoCore"] = $true
        }
        # Notify local skeind only once at the end of local builds (defer to Desktop if Desktop will also run).
        if ($SkipLocalPublish -or $SkipNotify -or (-not $SkipDesktop)) {
            $mobileParams["SkipNotify"] = $true
        }

        $global:LASTEXITCODE = 0
        & $mobilePublishScript @mobileParams
    }

    # -------------------------------------------------------------------------
    # 3. Build & Publish Desktop unless -SkipDesktop
    # -------------------------------------------------------------------------
    if (-not $SkipDesktop) {
        Write-Host ""
        Write-Host "==> [2/3] Running cross-platform Desktop publisher..." -ForegroundColor Cyan
        $desktopParams = @{
            UpdatesDir  = $workingUpdatesDir
            Targets     = $DesktopTargets
            VersionName = $resolvedVersionName
            VersionCode = $resolvedVersionCode
            Notes       = $resolvedNotes
        }
        if (-not $SkipLocalPublish) {
            if ($DevHome) {
                $desktopParams["DevHome"] = $true
            } elseif (-not [string]::IsNullOrWhiteSpace($HomeDir)) {
                $desktopParams["HomeDir"] = $resolvedLocalHome
            }
        }
        if ($InstallLocal) {
            $desktopParams["InstallLocal"] = $true
        }
        if (-not [string]::IsNullOrWhiteSpace($LocalInstallDir)) {
            $desktopParams["LocalInstallDir"] = $LocalInstallDir
        }
        if ($SkipLocalPublish -or $SkipNotify) {
            $desktopParams["SkipNotify"] = $true
        }
        if ($SkipInstaller) {
            $desktopParams["SkipInstaller"] = $true
        }
        if (-not [string]::IsNullOrWhiteSpace($DistDir)) {
            $desktopParams["DistDir"] = $DistDir
        }

        $global:LASTEXITCODE = 0
        & $desktopPublishScript @desktopParams
    }

    # -------------------------------------------------------------------------
    # Read Newly Built Release Entries (filtered strictly to targets built in this run)
    # -------------------------------------------------------------------------
    $builtReleases = [ordered]@{}
    if ($builtTargetKeys.Count -gt 0) {
        $workingManifestPath = Join-Path $workingUpdatesDir "manifest.json"
        if (-not (Test-Path -LiteralPath $workingManifestPath -PathType Leaf)) {
            throw "Expected manifest at '$workingManifestPath' after local build, but it was not found."
        }
        $localManifestObj = [System.IO.File]::ReadAllText($workingManifestPath, [System.Text.Encoding]::UTF8) | ConvertFrom-Json
        $localReleasesObj = Get-OptionalPropertyValue -Object $localManifestObj -Name "releases"
        if ($null -eq $localReleasesObj) {
            throw "Local manifest '$workingManifestPath' contains no releases map."
        }

        $localReleasesByLower = @{}
        foreach ($prop in $localReleasesObj.PSObject.Properties) {
            $localReleasesByLower[$prop.Name.Trim().ToLowerInvariant()] = $prop.Value
        }

        foreach ($targetKey in $builtTargetKeys) {
            $lk = $targetKey.ToLowerInvariant()
            if (-not $localReleasesByLower.ContainsKey($lk) -or $null -eq $localReleasesByLower[$lk]) {
                throw "Newly built release entry '$targetKey' was not found in '$workingManifestPath'."
            }
            $relObj = $localReleasesByLower[$lk]
            $fileName = [string](Get-OptionalPropertyValue -Object $relObj -Name "file_name")
            if ([string]::IsNullOrWhiteSpace($fileName)) {
                throw "Release '$targetKey' is missing file_name in '$workingManifestPath'."
            }
            $localArtifactPath = Join-Path $workingUpdatesDir $fileName
            if (-not (Test-Path -LiteralPath $localArtifactPath -PathType Leaf)) {
                throw "Built artifact for '$targetKey' was not found at '$localArtifactPath'."
            }
            $builtReleases[$targetKey] = Normalize-PreservedJsonObject -Value $relObj
        }
    }

    # -------------------------------------------------------------------------
    # 4. Optional Remote Linux Distribution (-RemoteTarget)
    # -------------------------------------------------------------------------
    $remoteDaemonStatus = "skipped (local-only)"
    $remoteNotifyStatus = "skipped (local-only)"
    $webOtaStatus = "skipped (local-only)"
    $resolvedRemoteHomeDir = ""
    $resolvedRemoteUpdatesDir = ""
    $resolvedRemoteSkeindBin = ""
    $remotePushStatusByTarget = @{}

    foreach ($targetKey in $builtTargetKeys) {
        $remotePushStatusByTarget[$targetKey] = "local-only"
    }

    if ($hasRemote) {
        Write-Host ""
        Write-Host "==> [3/3] Distributing updates to remote Linux host '$remoteTargetTrimmed'..." -ForegroundColor Cyan

        # Probe remote $HOME once so leading '~' paths expand deterministically for both ssh and scp.
        $probeHomeCmd = ConvertTo-StrictLF -Text 'printf "%s\n" "$HOME"'
        $probeHomeArgs = @($sshOpts.ToArray()) + @($remoteTargetTrimmed, $probeHomeCmd)
        $probeRes = Invoke-NativeSeparate -FilePath $sshExe -Arguments $probeHomeArgs
        if ($probeRes.ExitCode -ne 0) {
            if (-not [string]::IsNullOrWhiteSpace($probeRes.StdErr)) {
                Write-Host $probeRes.StdErr
            }
            throw "Failed probing remote host '$remoteTargetTrimmed' over SSH (exit code $($probeRes.ExitCode))."
        }
        $remoteUserHome = (($probeRes.StdOut -split "`r?`n")[-1]).Trim()
        if ([string]::IsNullOrWhiteSpace($remoteUserHome)) {
            throw "Remote SSH probe returned an empty `$HOME path for '$remoteTargetTrimmed'."
        }

        $effectiveRemoteHomeArg = if ([string]::IsNullOrWhiteSpace($RemoteHomeDir)) { "~/.skein" } else { $RemoteHomeDir }
        $resolvedRemoteHomeDir = Expand-RemotePosixPath -RawPath $effectiveRemoteHomeArg -RemoteHome $remoteUserHome

        if ([string]::IsNullOrWhiteSpace($RemoteUpdatesDir)) {
            $resolvedRemoteUpdatesDir = "$resolvedRemoteHomeDir/updates"
        } else {
            $resolvedRemoteUpdatesDir = Expand-RemotePosixPath -RawPath $RemoteUpdatesDir -RemoteHome $remoteUserHome
        }

        $effectiveRemoteBinArg = if ([string]::IsNullOrWhiteSpace($RemoteSkeindBin)) { "~/.local/bin/skeind" } else { $RemoteSkeindBin }
        $resolvedRemoteSkeindBin = Expand-RemotePosixPath -RawPath $effectiveRemoteBinArg -RemoteHome $remoteUserHome

        # 4a. Upgrade remote Linux skeind unless -SkipRemoteDaemon
        if ($SkipRemoteDaemon) {
            $remoteDaemonStatus = "skipped (-SkipRemoteDaemon)"
        } else {
            Write-Host "==> Upgrading remote Linux skeind on '$remoteTargetTrimmed' via deploy-remote.ps1 -Upgrade..." -ForegroundColor Cyan
            $deployParams = @{
                Target  = $remoteTargetTrimmed
                Upgrade = $true
            }
            if ($SshPort -gt 0) {
                $deployParams["SshPort"] = $SshPort
            }
            if (-not [string]::IsNullOrWhiteSpace($SshKey)) {
                $deployParams["SshKey"] = $SshKey
            }
            if ($PSBoundParameters.ContainsKey("RemoteHomeDir") -and -not [string]::IsNullOrWhiteSpace($RemoteHomeDir)) {
                $deployParams["HomeDir"] = $resolvedRemoteHomeDir
            }
            if ($PSBoundParameters.ContainsKey("RemoteUpdatesDir") -and -not [string]::IsNullOrWhiteSpace($RemoteUpdatesDir)) {
                $deployParams["UpdatesDir"] = $resolvedRemoteUpdatesDir
            }

            $global:LASTEXITCODE = 0
            & $deployRemoteScript @deployParams
            $remoteDaemonStatus = "upgraded"
        }

        # 4b. Upload built artifacts, merge remote manifest, prune stale remote archives, notify remote skeind
        if ($builtReleases.Count -gt 0) {
            $remoteManifestPath = "$resolvedRemoteUpdatesDir/manifest.json"

            # Ensure remote updates directory exists.
            $mkdirCmd = ConvertTo-StrictLF -Text ("mkdir -p -- " + (ConvertTo-ShSingleQuoted -Value $resolvedRemoteUpdatesDir))
            $mkdirRes = Invoke-NativeSeparate -FilePath $sshExe -Arguments (@($sshOpts.ToArray()) + @($remoteTargetTrimmed, $mkdirCmd))
            if ($mkdirRes.ExitCode -ne 0) {
                if (-not [string]::IsNullOrWhiteSpace($mkdirRes.StdErr)) { Write-Host $mkdirRes.StdErr }
                throw "Failed creating remote updates directory '$resolvedRemoteUpdatesDir' (exit code $($mkdirRes.ExitCode))."
            }

            # Fetch existing remote manifest.json (if present) so unbuilt targets are never wiped.
            $qRemoteManifest = ConvertTo-ShSingleQuoted -Value $remoteManifestPath
            $readManifestCmd = ConvertTo-StrictLF -Text "if [ -f $qRemoteManifest ]; then cat -- $qRemoteManifest; fi"
            $readManifestRes = Invoke-NativeSeparate -FilePath $sshExe -Arguments (@($sshOpts.ToArray()) + @($remoteTargetTrimmed, $readManifestCmd))
            if ($readManifestRes.ExitCode -ne 0) {
                if (-not [string]::IsNullOrWhiteSpace($readManifestRes.StdErr)) { Write-Host $readManifestRes.StdErr }
                throw "Failed reading remote manifest '$remoteManifestPath' (exit code $($readManifestRes.ExitCode))."
            }

            $existingRemoteManifest = $null
            if (-not [string]::IsNullOrWhiteSpace($readManifestRes.StdOut)) {
                try {
                    $existingRemoteManifest = $readManifestRes.StdOut | ConvertFrom-Json
                } catch {
                    Write-Warning "Remote manifest '$remoteManifestPath' could not be parsed ($($_.Exception.Message)); a fresh remote manifest will be written."
                    $existingRemoteManifest = $null
                }
            }

            # Upload each newly built artifact atomically (<file>.tmp -> mv -f -> <file>).
            foreach ($targetKey in $builtReleases.Keys) {
                $rel = $builtReleases[$targetKey]
                $fileName = [string]$rel["file_name"]
                $localArtifactPath = Join-Path $workingUpdatesDir $fileName
                $remoteArtifactFinal = "$resolvedRemoteUpdatesDir/$fileName"
                $remoteArtifactTmp = "$remoteArtifactFinal.tmp"

                $sizeMB = [math]::Round(([long]$rel["size_bytes"]) / 1MB, 2)
                Write-Host "==> Uploading [$targetKey] '$fileName' (${sizeMB} MB) to '${remoteTargetTrimmed}:${resolvedRemoteUpdatesDir}'..." -ForegroundColor Cyan

                $scpArgs = @("-q") + @($scpOpts.ToArray()) + @($localArtifactPath, "${remoteTargetTrimmed}:${remoteArtifactTmp}")
                $scpRes = Invoke-NativeSeparate -FilePath $scpExe -Arguments $scpArgs
                if ($scpRes.ExitCode -ne 0) {
                    if (-not [string]::IsNullOrWhiteSpace($scpRes.StdErr)) { Write-Host $scpRes.StdErr }
                    throw "scp failed uploading '$fileName' to '$remoteTargetTrimmed' (exit code $($scpRes.ExitCode))."
                }

                $mvArtifactCmd = ConvertTo-StrictLF -Text (
                    "mv -f -- " + (ConvertTo-ShSingleQuoted -Value $remoteArtifactTmp) + " " + (ConvertTo-ShSingleQuoted -Value $remoteArtifactFinal)
                )
                $mvRes = Invoke-NativeSeparate -FilePath $sshExe -Arguments (@($sshOpts.ToArray()) + @($remoteTargetTrimmed, $mvArtifactCmd))
                if ($mvRes.ExitCode -ne 0) {
                    if (-not [string]::IsNullOrWhiteSpace($mvRes.StdErr)) { Write-Host $mvRes.StdErr }
                    throw "Failed atomically moving remote artifact '$remoteArtifactTmp' -> '$remoteArtifactFinal' (exit code $($mvRes.ExitCode))."
                }

                $remotePushStatusByTarget[$targetKey] = "pushed"
            }

            # Merge remote manifest preserving untouched remote targets and updating built targets + updated_at.
            $builtKeySet = New-Object System.Collections.Generic.HashSet[string] ([System.StringComparer]::OrdinalIgnoreCase)
            foreach ($k in $builtReleases.Keys) { $null = $builtKeySet.Add($k) }

            $mergedRemoteReleases = [ordered]@{}
            if ($null -ne $existingRemoteManifest) {
                $existingRemoteRelObj = Get-OptionalPropertyValue -Object $existingRemoteManifest -Name "releases"
                if ($null -ne $existingRemoteRelObj) {
                    foreach ($prop in $existingRemoteRelObj.PSObject.Properties) {
                        $normName = $prop.Name.Trim().ToLowerInvariant()
                        if (-not $builtKeySet.Contains($normName)) {
                            $mergedRemoteReleases[$prop.Name] = Normalize-PreservedJsonObject -Value $prop.Value
                        }
                    }
                }
            }
            foreach ($targetKey in $builtReleases.Keys) {
                $mergedRemoteReleases[$targetKey] = $builtReleases[$targetKey]
            }

            $remoteMergedManifestObj = [ordered]@{
                schema_version = 1
                updated_at     = [DateTimeOffset]::UtcNow.ToString("yyyy-MM-ddTHH:mm:ssZ")
                releases       = $mergedRemoteReleases
            }
            $remoteMergedJson = ($remoteMergedManifestObj | ConvertTo-Json -Depth 10) + "`n"

            $remoteTmpStageDir = Join-Path ([System.IO.Path]::GetTempPath()) ("skein-remote-manifest-" + [System.Guid]::NewGuid().ToString("N"))
            New-Item -ItemType Directory -Force -Path $remoteTmpStageDir | Out-Null
            $tempDirsToClean.Add($remoteTmpStageDir)

            $localMergedManifestFile = Join-Path $remoteTmpStageDir "manifest.json"
            Write-Utf8NoBomLF -Path $localMergedManifestFile -Content $remoteMergedJson

            $remoteManifestTmp = "$remoteManifestPath.tmp"
            Write-Host "==> Uploading merged remote manifest.json to '${remoteTargetTrimmed}:${remoteManifestPath}'..." -ForegroundColor Cyan
            $scpManifestArgs = @("-q") + @($scpOpts.ToArray()) + @($localMergedManifestFile, "${remoteTargetTrimmed}:${remoteManifestTmp}")
            $scpManifestRes = Invoke-NativeSeparate -FilePath $scpExe -Arguments $scpManifestArgs
            if ($scpManifestRes.ExitCode -ne 0) {
                if (-not [string]::IsNullOrWhiteSpace($scpManifestRes.StdErr)) { Write-Host $scpManifestRes.StdErr }
                throw "scp failed uploading merged manifest.json to '$remoteTargetTrimmed' (exit code $($scpManifestRes.ExitCode))."
            }

            $mvManifestCmd = ConvertTo-StrictLF -Text (
                "mv -f -- " + (ConvertTo-ShSingleQuoted -Value $remoteManifestTmp) + " " + (ConvertTo-ShSingleQuoted -Value $remoteManifestPath)
            )
            $mvManifestRes = Invoke-NativeSeparate -FilePath $sshExe -Arguments (@($sshOpts.ToArray()) + @($remoteTargetTrimmed, $mvManifestCmd))
            if ($mvManifestRes.ExitCode -ne 0) {
                if (-not [string]::IsNullOrWhiteSpace($mvManifestRes.StdErr)) { Write-Host $mvManifestRes.StdErr }
                throw "Failed atomically moving remote manifest '$remoteManifestTmp' -> '$remoteManifestPath' (exit code $($mvManifestRes.ExitCode))."
            }

            # Prune stale archives per published target on remote (keep 2 most recent, never deleting newly published file).
            foreach ($targetKey in $builtReleases.Keys) {
                $keepFileName = [string]$builtReleases[$targetKey]["file_name"]
                if ($targetKey -eq "android") {
                    $globExpr = "skein-android-release-*.apk"
                } else {
                    $globExpr = "skein-$targetKey-*.zip skein-$targetKey-*.tar.gz"
                }

                $pruneScript = ConvertTo-StrictLF -Text (@(
                    "set -euo pipefail"
                    "shopt -s nullglob"
                    "cd -- " + (ConvertTo-ShSingleQuoted -Value $resolvedRemoteUpdatesDir)
                    "keep=" + (ConvertTo-ShSingleQuoted -Value $keepFileName)
                    "matches=( $globExpr )"
                    '[ "${#matches[@]}" -gt 2 ] || exit 0'
                    'ls -1t -- "${matches[@]}" | {'
                    '  kept_others=0'
                    '  while IFS= read -r f; do'
                    '    [ -n "$f" ] || continue'
                    '    [ -f "$f" ] || continue'
                    '    [ "$f" = "$keep" ] && continue'
                    '    kept_others=$((kept_others + 1))'
                    '    if [ "$kept_others" -gt 1 ]; then'
                    '      rm -f -- "$f"'
                    '    fi'
                    '  done'
                    '}'
                ) -join "`n")

                $remotePruneCmd = "bash -c " + (ConvertTo-ShSingleQuoted -Value $pruneScript)
                $pruneRes = Invoke-NativeSeparate -FilePath $sshExe -Arguments (@($sshOpts.ToArray()) + @($remoteTargetTrimmed, $remotePruneCmd))
                if ($pruneRes.ExitCode -ne 0) {
                    Write-Warning "Remote archive pruning for '$targetKey' returned exit code $($pruneRes.ExitCode): $($pruneRes.StdErr)"
                }
            }

            # Trigger immediate remote skeind updates refresh (non-fatal; daemon watcher catches up in 3s).
            if ($SkipNotify) {
                $remoteNotifyStatus = "skipped (-SkipNotify; remote daemon watcher picks up within 3s)"
            } else {
                Write-Host "==> Refreshing remote skeind updates catalog on '$remoteTargetTrimmed'..." -ForegroundColor Cyan
                $refreshScript = ConvertTo-StrictLF -Text (@(
                    "bin=" + (ConvertTo-ShSingleQuoted -Value $resolvedRemoteSkeindBin)
                    "home_dir=" + (ConvertTo-ShSingleQuoted -Value $resolvedRemoteHomeDir)
                    'if [ -x "$bin" ]; then'
                    '  "$bin" updates refresh -home "$home_dir"'
                    'elif command -v skeind >/dev/null 2>&1; then'
                    '  skeind updates refresh -home "$home_dir"'
                    'else'
                    '  echo "skeind binary not found at $bin or in PATH" >&2'
                    '  exit 127'
                    'fi'
                ) -join "`n")

                $remoteRefreshCmd = "bash -c " + (ConvertTo-ShSingleQuoted -Value $refreshScript)
                $refreshRes = Invoke-NativeSeparate -FilePath $sshExe -Arguments (@($sshOpts.ToArray()) + @($remoteTargetTrimmed, $remoteRefreshCmd))
                if ($refreshRes.ExitCode -eq 0) {
                    $remoteNotifyStatus = "refreshed immediately"
                } else {
                    $detail = if (-not [string]::IsNullOrWhiteSpace($refreshRes.StdErr)) { $refreshRes.StdErr } else { "exit code $($refreshRes.ExitCode)" }
                    $remoteNotifyStatus = "warning ($detail; remote daemon watcher picks up within 3s)"
                    Write-Warning "Remote skeind updates refresh did not complete ($detail). The remote daemon's 3s watcher will pick up manifest.json automatically."
                }
            }
        } else {
            $remoteNotifyStatus = "n/a (no artifacts built)"
        }

        # 4c. Sync LAN Web OTA Portal (nginx:alpine on :8091) unless -SkipWebOta
        $hasIosAttach = (-not [string]::IsNullOrWhiteSpace($IosUrl)) -or (-not [string]::IsNullOrWhiteSpace($IosIpaPath))
        if ($SkipWebOta) {
            $webOtaStatus = "skipped (-SkipWebOta)"
        } elseif ($builtReleases.Count -eq 0 -and -not $hasIosAttach) {
            $webOtaStatus = "n/a (no artifacts built)"
        } elseif (-not (Test-Path -LiteralPath $webOtaPublishScript -PathType Leaf)) {
            $webOtaStatus = "warning (missing scripts/publish-web-ota.ps1)"
            Write-Warning "Web OTA publisher not found at '$webOtaPublishScript'; skipping Web OTA sync."
        } else {
            Write-Host ""
            Write-Host "==> Syncing LAN Web OTA Portal on '$remoteTargetTrimmed' (port $WebOtaPort)..." -ForegroundColor Cyan
            $webOtaParams = @{
                RemoteTarget = $remoteTargetTrimmed
                WebOtaDir    = $WebOtaDir
                WebOtaPort   = $WebOtaPort
                UpdatesDir   = $workingUpdatesDir
                KeepHistory  = $WebOtaKeepHistory
            }
            if ($SshPort -gt 0) { $webOtaParams["SshPort"] = $SshPort }
            if (-not [string]::IsNullOrWhiteSpace($SshKey)) { $webOtaParams["SshKey"] = $SshKey }
            if (-not [string]::IsNullOrWhiteSpace($WebOtaUrl)) { $webOtaParams["WebOtaUrl"] = $WebOtaUrl }
            if (-not [string]::IsNullOrWhiteSpace($DistDir)) {
                $webOtaParams["DistDir"] = $DistDir
            } else {
                $webOtaParams["DistDir"] = (Join-Path $repoRoot "dist")
            }
            if ($builtReleases.Count -gt 0) {
                $webOtaParams["Targets"] = @($builtReleases.Keys)
            }
            if (-not [string]::IsNullOrWhiteSpace($IosUrl)) {
                $webOtaParams["IosUrl"] = $IosUrl
                $webOtaParams["IosVersionName"] = $resolvedVersionName
                $webOtaParams["IosNotes"] = $resolvedNotes
            }
            if (-not [string]::IsNullOrWhiteSpace($IosIpaPath)) {
                $webOtaParams["IosIpaPath"] = $IosIpaPath
                $webOtaParams["IosVersionName"] = $resolvedVersionName
                $webOtaParams["IosNotes"] = $resolvedNotes
            }

            $global:LASTEXITCODE = 0
            & $webOtaPublishScript @webOtaParams
            $effectiveWebUrl = if (-not [string]::IsNullOrWhiteSpace($WebOtaUrl)) {
                $WebOtaUrl.Trim().TrimEnd('/')
            } else {
                $hPart = if ($remoteTargetTrimmed.Contains("@")) {
                    $remoteTargetTrimmed.Substring($remoteTargetTrimmed.LastIndexOf("@") + 1)
                } else {
                    $remoteTargetTrimmed
                }
                if ($WebOtaPort -eq 80) { "http://$hPart" } else { "http://${hPart}:$WebOtaPort" }
            }
            $webOtaStatus = "$effectiveWebUrl/"
        }
    }

    # -------------------------------------------------------------------------
    # 5. Consolidated Summary Table
    # -------------------------------------------------------------------------
    Write-Host ""
    Write-Host "====================================================================================================================" -ForegroundColor Green
    Write-Host " Skein Multi-Platform Update Summary (v$resolvedVersionName, code=$resolvedVersionCode)" -ForegroundColor Green
    Write-Host "====================================================================================================================" -ForegroundColor Green

    if ($builtReleases.Count -gt 0) {
        $rowFmt = "  {0,-22} {1,-10} {2,9}  {3,-14} {4,-11} {5}"
        Write-Host ($rowFmt -f "Target", "Version", "Size", "SHA-256", "Remote", "Local Path") -ForegroundColor Cyan
        Write-Host ("  " + ("-" * 112)) -ForegroundColor DarkGray
        foreach ($targetKey in $builtReleases.Keys) {
            $rel = $builtReleases[$targetKey]
            $ver = [string]$rel["version_name"]
            $sizeMB = [math]::Round(([long]$rel["size_bytes"]) / 1MB, 2)
            $sizeText = "{0:N2} MB" -f $sizeMB
            $shaHex = [string]$rel["sha256"]
            $shaPrefix = if ($shaHex.Length -ge 12) { $shaHex.Substring(0, 12) + ".." } else { $shaHex }
            $remStatus = $remotePushStatusByTarget[$targetKey]
            $localPathText = if ($SkipLocalPublish) {
                "(temp staged; cleaned)"
            } else {
                Join-Path $workingUpdatesDir ([string]$rel["file_name"])
            }
            Write-Host ($rowFmt -f $targetKey, $ver, $sizeText, $shaPrefix, $remStatus, $localPathText)
        }
        Write-Host ""
    }

    if (-not $SkipLocalPublish) {
        Write-Host "  Local Manifest  : $(Join-Path $workingUpdatesDir 'manifest.json')"
    } else {
        Write-Host "  Local Publish   : skipped (-SkipLocalPublish)"
    }
    if (-not $SkipDesktop -and -not $SkipInstaller) {
        $resolvedSummaryDistDir = if (-not [string]::IsNullOrWhiteSpace($DistDir)) {
            Resolve-FullPath -PathValue $DistDir
        } else {
            Join-Path $repoRoot "dist"
        }
        $safeVerSeg = $resolvedVersionName.Trim() -replace '[\\/:*?"<>|\s]+', '-'
        $summarySetupPath = Join-Path $resolvedSummaryDistDir "skein-setup-$safeVerSeg-amd64.exe"
        if (Test-Path -LiteralPath $summarySetupPath -PathType Leaf) {
            $setupMB = [math]::Round((Get-Item -LiteralPath $summarySetupPath).Length / 1MB, 2)
            Write-Host "  Win Installer   : $summarySetupPath (${setupMB} MB)"
        }
    }
    if ($hasRemote) {
        Write-Host "  Remote Target   : $remoteTargetTrimmed"
        Write-Host "  Remote Updates  : $resolvedRemoteUpdatesDir"
        Write-Host "  Remote Daemon   : $remoteDaemonStatus"
        Write-Host "  Remote Refresh  : $remoteNotifyStatus"
        Write-Host "  Web OTA Portal  : $webOtaStatus"
    }
    Write-Host "====================================================================================================================" -ForegroundColor Green
} finally {
    Pop-Location
    foreach ($tmpDir in $tempDirsToClean) {
        if (-not [string]::IsNullOrWhiteSpace($tmpDir) -and (Test-Path -LiteralPath $tmpDir)) {
            Remove-Item -LiteralPath $tmpDir -Recurse -Force -ErrorAction SilentlyContinue
        }
    }
}
