<#
.SYNOPSIS
    Multi-platform LAN Web Release / OTA Portal publisher & Docker bootstrapper for skein.
.DESCRIPTION
    Publishes Skein release artifacts (Android APK, Windows NSIS .exe installer & portable .zip,
    macOS arm64/amd64 .tar.gz, Linux amd64 .tar.gz, and optional iOS URL/.ipa) to a standalone
    nginx:alpine static web portal (default ~/skein-ota on port 8091), completely isolated from
    ~/.skein secrets. Generates index.html (with OS auto-detection & history rollback),
    version.json, and floating latest.* links.
.EXAMPLE
    .\scripts\publish-web-ota.ps1 -RemoteTarget lcg@192.168.31.9
    .\scripts\publish-web-ota.ps1 -RemoteTarget lcg@192.168.31.9 -WebOtaPort 8091 -IosUrl "https://testflight.apple.com/join/XXXXXX"
    .\scripts\publish-web-ota.ps1 -StageDir .\build\web-ota-preview
#>
[CmdletBinding(PositionalBinding = $false)]
param(
    [string]$RemoteTarget = "",
    [int]$SshPort = 0,
    [string]$SshKey = "",
    [string]$WebOtaDir = "~/skein-ota",
    [int]$WebOtaPort = 8091,
    [string]$WebOtaUrl = "",
    [string]$UpdatesDir = "",
    [string]$DistDir = "",
    [string[]]$Targets = @(),
    [string]$IosUrl = "",
    [string]$IosIpaPath = "",
    [string]$IosVersionName = "",
    [string]$IosNotes = "",
    [int]$KeepHistory = 5,
    [switch]$SkipBootstrap,
    [string]$StageDir = ""
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$otaDeployDir = Join-Path $repoRoot "deploy\linux\ota"
$pageScriptPath = Join-Path $PSScriptRoot "lan-ota-page.ps1"
if (-not (Test-Path -LiteralPath $pageScriptPath -PathType Leaf)) {
    throw "Missing page renderer script: '$pageScriptPath'."
}
. $pageScriptPath

function Get-UserHomeDir {
    if (-not [string]::IsNullOrWhiteSpace($env:USERPROFILE)) { return $env:USERPROFILE }
    $up = [Environment]::GetFolderPath([Environment+SpecialFolder]::UserProfile)
    if (-not [string]::IsNullOrWhiteSpace($up)) { return $up }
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
    $utf8NoBom = New-Object System.Text.UTF8Encoding($false)
    [System.IO.File]::WriteAllText($Path, (ConvertTo-StrictLF -Text $Content), $utf8NoBom)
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

function Expand-RemotePosixPath {
    param(
        [Parameter(Mandatory = $true)][string]$RawPath,
        [Parameter(Mandatory = $true)][string]$RemoteHome
    )
    $p = $RawPath.Trim()
    $cleanHome = $RemoteHome.TrimEnd('/')
    if ([string]::IsNullOrEmpty($cleanHome)) { $cleanHome = "/" }
    if ($p -eq "~") { return $cleanHome }
    if ($p.StartsWith("~/")) {
        if ($cleanHome -eq "/") { return "/" + $p.Substring(2).TrimStart('/') }
        return $cleanHome + "/" + $p.Substring(2)
    }
    if ($p.Length -gt 1) { return $p.TrimEnd('/') }
    return $p
}

function Normalize-PreservedJson {
    param($Value)
    if ($null -eq $Value) { return $null }
    if ($Value -is [DateTime]) { return $Value.ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ") }
    if ($Value -is [DateTimeOffset]) { return $Value.ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ") }
    if ($Value -is [System.Collections.IDictionary]) {
        $out = [ordered]@{}
        foreach ($k in $Value.Keys) {
            $out[$k] = Normalize-PreservedJson -Value $Value[$k]
        }
        return $out
    }
    if ($Value -is [System.Management.Automation.PSCustomObject]) {
        $out = [ordered]@{}
        foreach ($p in $Value.PSObject.Properties) {
            $out[$p.Name] = Normalize-PreservedJson -Value $p.Value
        }
        return $out
    }
    if ($Value -is [System.Collections.IEnumerable] -and -not ($Value -is [string])) {
        $items = @()
        foreach ($item in $Value) {
            $items += ,(Normalize-PreservedJson -Value $item)
        }
        return $items
    }
    return $Value
}

function ConvertTo-IsoUtcString {
    param(
        $Value,
        [string]$Fallback = ""
    )
    if ($null -eq $Value) { return $Fallback }
    if ($Value -is [DateTime]) {
        $utc = if ($Value.Kind -eq [DateTimeKind]::Unspecified) {
            [DateTime]::SpecifyKind($Value, [DateTimeKind]::Utc)
        } else {
            $Value.ToUniversalTime()
        }
        return $utc.ToString("yyyy-MM-ddTHH:mm:ssZ")
    }
    if ($Value -is [DateTimeOffset]) {
        return $Value.ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
    }
    $text = ([string]$Value).Trim()
    if ([string]::IsNullOrWhiteSpace($text)) { return $Fallback }
    $dto = [DateTimeOffset]::MinValue
    if ([DateTimeOffset]::TryParse($text, [System.Globalization.CultureInfo]::InvariantCulture, [System.Globalization.DateTimeStyles]::AssumeUniversal, [ref]$dto)) {
        return $dto.ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
    }
    return $text
}

function Sanitize-Segment {
    param([Parameter(Mandatory = $true)][string]$Segment)
    $s = $Segment.Trim() -replace '[\\/:*?"<>|\s]+', '-'
    while ($s.Contains("..")) { $s = $s.Replace("..", "-") }
    $s = $s.Trim('.-')
    if ([string]::IsNullOrWhiteSpace($s)) { return "0.0.0" }
    return $s
}

function Derive-DefaultBaseUrl {
    param(
        [string]$Target,
        [int]$Port
    )
    if ([string]::IsNullOrWhiteSpace($Target)) {
        return "http://127.0.0.1:$Port"
    }
    $hostPart = $Target.Trim()
    if ($hostPart.Contains("@")) {
        $hostPart = $hostPart.Substring($hostPart.LastIndexOf("@") + 1)
    }
    if ($hostPart.Contains(":") -and -not $hostPart.StartsWith("[")) {
        $hostPart = "[$hostPart]"
    }
    if ($Port -eq 80) {
        return "http://$hostPart"
    }
    return "http://${hostPart}:$Port"
}

# -----------------------------------------------------------------------------
# 1. Validate Arguments & Resolve Local Paths
# -----------------------------------------------------------------------------
if ([string]::IsNullOrWhiteSpace($RemoteTarget) -and [string]::IsNullOrWhiteSpace($StageDir)) {
    throw "Specify either -RemoteTarget (e.g. lcg@192.168.31.9) or -StageDir for local staging."
}
if ($WebOtaPort -lt 1 -or $WebOtaPort -gt 65535) {
    throw "Invalid -WebOtaPort '$WebOtaPort' (must be 1..65535)."
}
if ($KeepHistory -lt 1 -or $KeepHistory -gt 50) {
    throw "Invalid -KeepHistory '$KeepHistory' (must be 1..50)."
}

$isLocalStage = -not [string]::IsNullOrWhiteSpace($StageDir)
$resolvedStageDir = if ($isLocalStage) { Resolve-FullPath -PathValue $StageDir } else { "" }

$userHome = Get-UserHomeDir
if (-not [string]::IsNullOrWhiteSpace($UpdatesDir)) {
    $resolvedUpdatesDir = Resolve-FullPath -PathValue $UpdatesDir
} elseif (-not [string]::IsNullOrWhiteSpace($env:SKEIN_HOME)) {
    $resolvedUpdatesDir = Join-Path (Resolve-FullPath -PathValue $env:SKEIN_HOME) "updates"
} else {
    $resolvedUpdatesDir = Join-Path $userHome ".skein\updates"
}

if (-not [string]::IsNullOrWhiteSpace($DistDir)) {
    $resolvedDistDir = Resolve-FullPath -PathValue $DistDir
} else {
    $resolvedDistDir = Join-Path $repoRoot "dist"
}

$resolvedBaseUrl = if (-not [string]::IsNullOrWhiteSpace($WebOtaUrl)) {
    $WebOtaUrl.Trim().TrimEnd('/')
} else {
    Derive-DefaultBaseUrl -Target $RemoteTarget -Port $WebOtaPort
}

# Parse optional target filter set
$targetFilter = New-Object System.Collections.Generic.HashSet[string] ([System.StringComparer]::OrdinalIgnoreCase)
foreach ($t in $Targets) {
    if ([string]::IsNullOrWhiteSpace($t)) { continue }
    foreach ($piece in ($t -split ',')) {
        $tok = $piece.Trim().ToLowerInvariant()
        if (-not [string]::IsNullOrWhiteSpace($tok)) {
            $null = $targetFilter.Add($tok)
        }
    }
}

# -----------------------------------------------------------------------------
# 2. Collect Incoming Platform Releases from Local Manifest + Dist + iOS Params
# -----------------------------------------------------------------------------
$incomingPlatforms = [ordered]@{}
$localFilesByName = @{}
$pendingRemoteDmgJobs = New-Object System.Collections.Generic.List[object]
$nowUtc = [DateTimeOffset]::UtcNow.ToString("yyyy-MM-ddTHH:mm:ssZ")

$localManifestPath = Join-Path $resolvedUpdatesDir "manifest.json"
$hasIosOverride = (-not [string]::IsNullOrWhiteSpace($IosUrl)) -or (-not [string]::IsNullOrWhiteSpace($IosIpaPath))

if (Test-Path -LiteralPath $localManifestPath -PathType Leaf) {
    $localManifest = [System.IO.File]::ReadAllText($localManifestPath, [System.Text.Encoding]::UTF8) | ConvertFrom-Json
    $localReleases = Get-SkeinOtaProp $localManifest "releases"
    if ($null -ne $localReleases) {
        foreach ($prop in $localReleases.PSObject.Properties) {
            $tk = $prop.Name.Trim().ToLowerInvariant()
            if ($targetFilter.Count -gt 0 -and -not $targetFilter.Contains($tk)) {
                continue
            }
            $rel = $prop.Value
            if ($null -eq $rel) { continue }

            $fileName = [string](Get-SkeinOtaProp $rel "file_name" "")
            $extUrl = [string](Get-SkeinOtaProp $rel "external_url" "")
            $verName = [string](Get-SkeinOtaProp $rel "version_name" "")
            $verCode = [long](Get-SkeinOtaProp $rel "version_code" 0L)
            $sha256 = ([string](Get-SkeinOtaProp $rel "sha256" "")).Trim().ToLowerInvariant()
            $sizeBytes = [long](Get-SkeinOtaProp $rel "size_bytes" 0L)
            $commit = [string](Get-SkeinOtaProp $rel "git_commit" "")
            $builtAt = ConvertTo-IsoUtcString -Value (Get-SkeinOtaProp $rel "built_at" $null) -Fallback $nowUtc
            $notes = [string](Get-SkeinOtaProp $rel "notes" "")
            $minSdk = [int](Get-SkeinOtaProp $rel "min_android_sdk" 0)
            $signingCert = [string](Get-SkeinOtaProp $rel "signing_cert_sha256" "")
            $releaseId = [string](Get-SkeinOtaProp $rel "release_id" "")

            if (-not [string]::IsNullOrWhiteSpace($fileName)) {
                $localArtifact = Join-Path $resolvedUpdatesDir $fileName
                if (-not (Test-Path -LiteralPath $localArtifact -PathType Leaf)) {
                    Write-Warning "Skipping '$tk': artifact '$localArtifact' not found."
                    continue
                }
                if ($sizeBytes -le 0L) {
                    $sizeBytes = (Get-Item -LiteralPath $localArtifact).Length
                }
                if ([string]::IsNullOrWhiteSpace($sha256)) {
                    $sha256 = (Get-FileHash -LiteralPath $localArtifact -Algorithm SHA256).Hash.ToLowerInvariant()
                }
                $localFilesByName[$fileName] = $localArtifact
            } elseif ([string]::IsNullOrWhiteSpace($extUrl)) {
                continue
            }

            $entry = [ordered]@{
                target       = $tk
                release_id   = $releaseId
                version_name = $verName
                version_code = $verCode
                file_name    = $fileName
                rel_path     = if (-not [string]::IsNullOrWhiteSpace($fileName)) { "releases/$fileName" } else { "" }
                external_url = $extUrl
                size_bytes   = $sizeBytes
                sha256       = $sha256
                git_commit   = $commit
                built_at     = $builtAt
                notes        = $notes
            }
            if ($minSdk -gt 0) { $entry["min_android_sdk"] = $minSdk }
            if (-not [string]::IsNullOrWhiteSpace($signingCert)) { $entry["signing_cert_sha256"] = $signingCert }
            $incomingPlatforms[$tk] = $entry

            # Auto-attach matching Windows NSIS installer from dist/ when desktop-windows-amd64 is included.
            if ($tk -eq "desktop-windows-amd64" -and -not [string]::IsNullOrWhiteSpace($verName)) {
                $safeVer = Sanitize-Segment -Segment $verName
                $setupFileName = "skein-setup-$safeVer-amd64.exe"
                $setupFullPath = Join-Path $resolvedDistDir $setupFileName
                if (Test-Path -LiteralPath $setupFullPath -PathType Leaf) {
                    $setupItem = Get-Item -LiteralPath $setupFullPath
                    $setupSha = (Get-FileHash -LiteralPath $setupFullPath -Algorithm SHA256).Hash.ToLowerInvariant()
                    $setupBuiltAt = $setupItem.LastWriteTimeUtc.ToString("yyyy-MM-ddTHH:mm:ssZ")
                    $localFilesByName[$setupFileName] = $setupFullPath
                    $incomingPlatforms["windows-setup-amd64"] = [ordered]@{
                        target       = "windows-setup-amd64"
                        release_id   = "windows-setup-amd64-release-$verCode-$($setupSha.Substring(0, 12))"
                        version_name = $verName
                        version_code = $verCode
                        file_name    = $setupFileName
                        rel_path     = "releases/$setupFileName"
                        external_url = ""
                        size_bytes   = [long]$setupItem.Length
                        sha256       = $setupSha
                        git_commit   = $commit
                        built_at     = $setupBuiltAt
                        notes        = $notes
                    }
                }
            }

            # Auto-attach matching macOS .dmg (or queue remote Docker HFS+ .dmg build from .app bundle tarball).
            if (($tk -eq "desktop-darwin-arm64" -or $tk -eq "desktop-darwin-amd64") -and -not [string]::IsNullOrWhiteSpace($verName)) {
                $macArch = if ($tk -eq "desktop-darwin-arm64") { "arm64" } else { "amd64" }
                $dmgTargetKey = "macos-dmg-$macArch"
                $safeVer = Sanitize-Segment -Segment $verName
                $dmgFileName = "skein-$safeVer-$macArch.dmg"
                $localDmgPath = Join-Path $resolvedDistDir $dmgFileName
                $localAppTarPath = Join-Path $resolvedDistDir "skein-macos-$macArch-app-$safeVer.tar.gz"

                if (Test-Path -LiteralPath $localDmgPath -PathType Leaf) {
                    $dmgItem = Get-Item -LiteralPath $localDmgPath
                    $dmgSha = (Get-FileHash -LiteralPath $localDmgPath -Algorithm SHA256).Hash.ToLowerInvariant()
                    $dmgBuiltAt = $dmgItem.LastWriteTimeUtc.ToString("yyyy-MM-ddTHH:mm:ssZ")
                    $localFilesByName[$dmgFileName] = $localDmgPath
                    $incomingPlatforms[$dmgTargetKey] = [ordered]@{
                        target       = $dmgTargetKey
                        release_id   = "$dmgTargetKey-release-$verCode-$($dmgSha.Substring(0, 12))"
                        version_name = $verName
                        version_code = $verCode
                        file_name    = $dmgFileName
                        rel_path     = "releases/$dmgFileName"
                        external_url = ""
                        size_bytes   = [long]$dmgItem.Length
                        sha256       = $dmgSha
                        git_commit   = $commit
                        built_at     = $dmgBuiltAt
                        notes        = $notes
                    }
                } elseif ((Test-Path -LiteralPath $localAppTarPath -PathType Leaf) -and (-not $isLocalStage)) {
                    $pendingRemoteDmgJobs.Add([pscustomobject]@{
                        Arch         = $macArch
                        TargetKey    = $dmgTargetKey
                        DmgFileName  = $dmgFileName
                        AppTarPath   = $localAppTarPath
                        VersionName  = $verName
                        VersionCode  = $verCode
                        GitCommit    = $commit
                        BuiltAt      = $builtAt
                        Notes        = $notes
                    })
                }
            }
        }
    }
} elseif (-not $hasIosOverride) {
    throw "Local updates manifest not found at '$localManifestPath'. Run publish-mobile-update.ps1 / publish-desktop-update.ps1 first or pass -UpdatesDir."
}

# Handle explicit iOS link or IPA upload
if ($hasIosOverride) {
    $fallbackVer = if (-not [string]::IsNullOrWhiteSpace($IosVersionName)) {
        $IosVersionName.Trim()
    } else {
        $firstVer = ""
        foreach ($v in $incomingPlatforms.Values) {
            $cand = [string](Get-SkeinOtaProp $v "version_name" "")
            if (-not [string]::IsNullOrWhiteSpace($cand)) { $firstVer = $cand; break }
        }
        if ($firstVer) { $firstVer } else { "0.1.0" }
    }
    $fallbackNotes = if (-not [string]::IsNullOrWhiteSpace($IosNotes)) {
        $IosNotes.Trim()
    } else {
        "iOS 客户端分发更新"
    }

    if (-not [string]::IsNullOrWhiteSpace($IosIpaPath)) {
        $resolvedIpa = Resolve-FullPath -PathValue $IosIpaPath
        if (-not (Test-Path -LiteralPath $resolvedIpa -PathType Leaf)) {
            throw "iOS IPA file not found: '$resolvedIpa'."
        }
        $ipaItem = Get-Item -LiteralPath $resolvedIpa
        $ipaSha = (Get-FileHash -LiteralPath $resolvedIpa -Algorithm SHA256).Hash.ToLowerInvariant()
        $ipaFileName = "skein-ios-$(Sanitize-Segment -Segment $fallbackVer)-$($ipaSha.Substring(0, 8)).ipa"
        $localFilesByName[$ipaFileName] = $resolvedIpa
        $incomingPlatforms["ios"] = [ordered]@{
            target       = "ios"
            release_id   = "ios-release-$($ipaSha.Substring(0, 12))"
            version_name = $fallbackVer
            version_code = 0L
            file_name    = $ipaFileName
            rel_path     = "releases/$ipaFileName"
            external_url = $IosUrl.Trim()
            size_bytes   = [long]$ipaItem.Length
            sha256       = $ipaSha
            git_commit   = ""
            built_at     = $nowUtc
            notes        = $fallbackNotes
        }
    } else {
        $incomingPlatforms["ios"] = [ordered]@{
            target       = "ios"
            release_id   = "ios-external-$(Sanitize-Segment -Segment $fallbackVer)"
            version_name = $fallbackVer
            version_code = 0L
            file_name    = ""
            rel_path     = ""
            external_url = $IosUrl.Trim()
            size_bytes   = 0L
            sha256       = ""
            git_commit   = ""
            built_at     = $nowUtc
            notes        = $fallbackNotes
        }
    }
}

if ($incomingPlatforms.Count -eq 0) {
    throw "No publishable artifacts found in '$resolvedUpdatesDir' (matching filter)."
}

# -----------------------------------------------------------------------------
# 3. Setup SSH/SCP (if remote) & Read Existing Web OTA Manifest
# -----------------------------------------------------------------------------
$sshExe = ""
$scpExe = ""
$sshOpts = New-Object System.Collections.Generic.List[string]
$scpOpts = New-Object System.Collections.Generic.List[string]
$resolvedRemoteOtaDir = ""
$resolvedRemoteWwwDir = ""
$resolvedRemoteRelDir = ""
$resolvedRemoteStageDir = ""
$existingWebManifest = $null
$remoteTargetTrimmed = $RemoteTarget.Trim()

if ($isLocalStage) {
    $existingPath = Join-Path $resolvedStageDir "version.json"
    if (Test-Path -LiteralPath $existingPath -PathType Leaf) {
        try {
            $existingWebManifest = [System.IO.File]::ReadAllText($existingPath, [System.Text.Encoding]::UTF8) | ConvertFrom-Json
        } catch {
            Write-Warning "Could not parse existing staged '$existingPath'; starting fresh."
        }
    }
} else {
    $sshCmd = Get-Command ssh -ErrorAction SilentlyContinue
    $scpCmd = Get-Command scp -ErrorAction SilentlyContinue
    if (-not $sshCmd) { throw "Required OpenSSH tool 'ssh' was not found on PATH." }
    if (-not $scpCmd) { throw "Required OpenSSH tool 'scp' was not found on PATH." }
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

    $probeRes = Invoke-NativeSeparate -FilePath $sshExe -Arguments (@($sshOpts.ToArray()) + @($remoteTargetTrimmed, 'printf "%s\n" "$HOME"'))
    if ($probeRes.ExitCode -ne 0) {
        if (-not [string]::IsNullOrWhiteSpace($probeRes.StdErr)) { Write-Host $probeRes.StdErr }
        throw "Failed probing remote host '$remoteTargetTrimmed' over SSH (exit code $($probeRes.ExitCode))."
    }
    $remoteUserHome = (($probeRes.StdOut -split "`r?`n")[-1]).Trim()
    if ([string]::IsNullOrWhiteSpace($remoteUserHome)) {
        throw "Remote SSH probe returned empty `$HOME for '$remoteTargetTrimmed'."
    }

    $resolvedRemoteOtaDir = Expand-RemotePosixPath -RawPath $WebOtaDir -RemoteHome $remoteUserHome
    $resolvedRemoteWwwDir = "$resolvedRemoteOtaDir/www"
    $resolvedRemoteRelDir = "$resolvedRemoteWwwDir/releases"
    $resolvedRemoteStageDir = "$resolvedRemoteWwwDir/.staging"

    # Read existing remote version.json if present
    $qRemoteVer = ConvertTo-ShSingleQuoted -Value "$resolvedRemoteWwwDir/version.json"
    $readRes = Invoke-NativeSeparate -FilePath $sshExe -Arguments (@($sshOpts.ToArray()) + @($remoteTargetTrimmed, "if [ -f $qRemoteVer ]; then cat -- $qRemoteVer; fi"))
    if ($readRes.ExitCode -eq 0 -and -not [string]::IsNullOrWhiteSpace($readRes.StdOut)) {
        try {
            $existingWebManifest = $readRes.StdOut | ConvertFrom-Json
        } catch {
            Write-Warning "Existing remote version.json could not be parsed; a fresh manifest will be written."
        }
    }

    # Build queued macOS drag-and-drop HFS+ .dmg images directly on the remote Linux Docker host
    if ($pendingRemoteDmgJobs.Count -gt 0) {
        $dmgBuilderDir = "$resolvedRemoteOtaDir/dmg-builder"
        $dmgWorkBase = "$resolvedRemoteOtaDir/.dmg-work"

        # Ensure skein-dmg-builder:local image exists (build automatically from deploy/linux/ota templates if missing)
        $imgCheck = Invoke-NativeSeparate -FilePath $sshExe -Arguments (@($sshOpts.ToArray()) + @($remoteTargetTrimmed, "docker image inspect skein-dmg-builder:local >/dev/null 2>&1 && echo OK || echo MISSING"))
        if ($imgCheck.ExitCode -ne 0 -or $imgCheck.StdOut.Trim() -ne "OK") {
            $dockerfileSrc = Join-Path $otaDeployDir "Dockerfile.dmg-builder"
            $packDmgSrc = Join-Path $otaDeployDir "pack-dmg.sh"
            if (-not (Test-Path -LiteralPath $dockerfileSrc -PathType Leaf) -or -not (Test-Path -LiteralPath $packDmgSrc -PathType Leaf)) {
                throw "Missing macOS DMG builder templates under '$otaDeployDir'."
            }
            Write-Host "==> Bootstrapping remote Docker image 'skein-dmg-builder:local' (one-time)..." -ForegroundColor Cyan
            $mkRes = Invoke-NativeSeparate -FilePath $sshExe -Arguments (@($sshOpts.ToArray()) + @($remoteTargetTrimmed, "mkdir -p -- $(ConvertTo-ShSingleQuoted $dmgBuilderDir)"))
            if ($mkRes.ExitCode -ne 0) { throw "Failed creating '$dmgBuilderDir' (exit code $($mkRes.ExitCode))." }

            $tmpCtx = Join-Path ([System.IO.Path]::GetTempPath()) ("skein-dmg-ctx-" + [Guid]::NewGuid().ToString("N"))
            New-Item -ItemType Directory -Force -Path $tmpCtx | Out-Null
            try {
                $dfLF = Join-Path $tmpCtx "Dockerfile.dmg-builder"
                $psLF = Join-Path $tmpCtx "pack-dmg.sh"
                Write-Utf8NoBomLF -Path $dfLF -Content ([System.IO.File]::ReadAllText($dockerfileSrc, [System.Text.Encoding]::UTF8))
                Write-Utf8NoBomLF -Path $psLF -Content ([System.IO.File]::ReadAllText($packDmgSrc, [System.Text.Encoding]::UTF8))
                $scpCtx = Invoke-NativeSeparate -FilePath $scpExe -Arguments (@("-q") + @($scpOpts.ToArray()) + @($dfLF, $psLF, "${remoteTargetTrimmed}:${dmgBuilderDir}/"))
                if ($scpCtx.ExitCode -ne 0) { throw "Failed uploading DMG builder templates (exit code $($scpCtx.ExitCode))." }
            } finally {
                Remove-Item -LiteralPath $tmpCtx -Recurse -Force -ErrorAction SilentlyContinue
            }

            $buildImgCmd = "docker build -f $(ConvertTo-ShSingleQuoted "$dmgBuilderDir/Dockerfile.dmg-builder") -t skein-dmg-builder:local $(ConvertTo-ShSingleQuoted $dmgBuilderDir)"
            $buildImgRes = Invoke-NativeSeparate -FilePath $sshExe -Arguments (@($sshOpts.ToArray()) + @($remoteTargetTrimmed, $buildImgCmd))
            if ($buildImgRes.ExitCode -ne 0) {
                if (-not [string]::IsNullOrWhiteSpace($buildImgRes.StdErr)) { Write-Host $buildImgRes.StdErr }
                throw "Failed building skein-dmg-builder:local on '$remoteTargetTrimmed' (exit code $($buildImgRes.ExitCode))."
            }
        }

        foreach ($job in $pendingRemoteDmgJobs) {
            $appTarMB = [math]::Round((Get-Item -LiteralPath $job.AppTarPath).Length / 1MB, 2)
            Write-Host "==> Building macOS drag-and-drop DMG '$($job.DmgFileName)' on '$remoteTargetTrimmed' from skein.app (${appTarMB} MB)..." -ForegroundColor Cyan

            $jobDir = "$dmgWorkBase/job-$($job.Arch)-$([Guid]::NewGuid().ToString('N').Substring(0, 8))"
            $prepJobCmd = "set -e; mkdir -p -- $(ConvertTo-ShSingleQuoted $resolvedRemoteRelDir) $(ConvertTo-ShSingleQuoted $jobDir)"
            $prepJobRes = Invoke-NativeSeparate -FilePath $sshExe -Arguments (@($sshOpts.ToArray()) + @($remoteTargetTrimmed, $prepJobCmd))
            if ($prepJobRes.ExitCode -ne 0) { throw "Failed preparing remote DMG work dir (exit code $($prepJobRes.ExitCode))." }

            $remoteAppTar = "$jobDir/app.tar.gz"
            $scpTarRes = Invoke-NativeSeparate -FilePath $scpExe -Arguments (@("-q") + @($scpOpts.ToArray()) + @($job.AppTarPath, "${remoteTargetTrimmed}:${remoteAppTar}"))
            if ($scpTarRes.ExitCode -ne 0) {
                if (-not [string]::IsNullOrWhiteSpace($scpTarRes.StdErr)) { Write-Host $scpTarRes.StdErr }
                throw "Failed uploading macOS .app archive for '$($job.DmgFileName)' (exit code $($scpTarRes.ExitCode))."
            }

            $remoteDmgFinal = "$resolvedRemoteRelDir/$($job.DmgFileName)"
            $packScript = ConvertTo-StrictLF -Text (@(
                "set -euo pipefail"
                "trap 'rm -rf -- $(ConvertTo-ShSingleQuoted $jobDir)' EXIT"
                "docker run --rm -u `"`$(id -u):`$(id -g)`" -v $(ConvertTo-ShSingleQuoted $jobDir):/work skein-dmg-builder:local /work/app.tar.gz $(ConvertTo-ShSingleQuoted "/work/$($job.DmgFileName)") 'Skein' 'skein.app' >/dev/null"
                "chmod 644 -- $(ConvertTo-ShSingleQuoted "$jobDir/$($job.DmgFileName)")"
                "mv -f -- $(ConvertTo-ShSingleQuoted "$jobDir/$($job.DmgFileName)") $(ConvertTo-ShSingleQuoted $remoteDmgFinal)"
                "sz=`$(stat -c%s -- $(ConvertTo-ShSingleQuoted $remoteDmgFinal))"
                "sha=`$(sha256sum -- $(ConvertTo-ShSingleQuoted $remoteDmgFinal) | awk '{print `$1}')"
                "printf '%s %s\n' `"`$sz`" `"`$sha`""
            ) -join "`n")
            $packRes = Invoke-NativeSeparate -FilePath $sshExe -Arguments (@($sshOpts.ToArray()) + @($remoteTargetTrimmed, ("bash -c " + (ConvertTo-ShSingleQuoted $packScript))))
            if ($packRes.ExitCode -ne 0) {
                if (-not [string]::IsNullOrWhiteSpace($packRes.StdErr)) { Write-Host $packRes.StdErr }
                throw "Failed building macOS DMG '$($job.DmgFileName)' via skein-dmg-builder:local (exit code $($packRes.ExitCode))."
            }

            $metaLine = (($packRes.StdOut -split "`r?`n")[-1]).Trim()
            $metaParts = $metaLine -split '\s+'
            if ($metaParts.Count -lt 2) {
                throw "Unexpected metadata output from remote DMG build: '$metaLine'"
            }
            [long]$dmgBytes = [long]$metaParts[0]
            $dmgSha = $metaParts[1].Trim().ToLowerInvariant()
            if ($dmgBytes -le 0L -or $dmgSha -notmatch '^[0-9a-f]{64}$') {
                throw "Invalid remote DMG metadata: bytes=$dmgBytes sha='$dmgSha'"
            }

            $dmgMB = [math]::Round($dmgBytes / 1MB, 2)
            Write-Host "  [OK] Built '$($job.DmgFileName)' (${dmgMB} MB, sha256=$($dmgSha.Substring(0, 12))...)" -ForegroundColor Green

            $incomingPlatforms[$job.TargetKey] = [ordered]@{
                target       = $job.TargetKey
                release_id   = "$($job.TargetKey)-release-$($job.VersionCode)-$($dmgSha.Substring(0, 12))"
                version_name = $job.VersionName
                version_code = $job.VersionCode
                file_name    = $job.DmgFileName
                rel_path     = "releases/$($job.DmgFileName)"
                external_url = ""
                size_bytes   = $dmgBytes
                sha256       = $dmgSha
                git_commit   = $job.GitCommit
                built_at     = $job.BuiltAt
                notes        = $job.Notes
            }
        }
    }
}

# -----------------------------------------------------------------------------
# 4. Merge Platforms & History Snapshot
# -----------------------------------------------------------------------------
$mergedPlatforms = [ordered]@{}
if ($null -ne $existingWebManifest) {
    $existingPlats = Get-SkeinOtaProp $existingWebManifest "platforms"
    if ($null -ne $existingPlats) {
        foreach ($p in $existingPlats.PSObject.Properties) {
            $normKey = $p.Name.Trim().ToLowerInvariant()
            if (-not $incomingPlatforms.Contains($normKey)) {
                $mergedPlatforms[$normKey] = Normalize-PreservedJson -Value $p.Value
            }
        }
    }
}
foreach ($tk in $incomingPlatforms.Keys) {
    $mergedPlatforms[$tk] = $incomingPlatforms[$tk]
}

# Derive headline metadata from incoming platforms (preferring android or windows)
$headlineSource = $null
foreach ($prefKey in @("android", "windows-setup-amd64", "desktop-windows-amd64", "desktop-darwin-arm64", "desktop-linux-amd64", "ios")) {
    if ($incomingPlatforms.Contains($prefKey)) {
        $headlineSource = $incomingPlatforms[$prefKey]
        break
    }
}
if ($null -eq $headlineSource) {
    foreach ($v in $incomingPlatforms.Values) { $headlineSource = $v; break }
}

$headlineVer = [string](Get-SkeinOtaProp $headlineSource "version_name" "0.1.0")
$headlineCommit = [string](Get-SkeinOtaProp $headlineSource "git_commit" "")
$headlineNotes = [string](Get-SkeinOtaProp $headlineSource "notes" "")
if ([string]::IsNullOrWhiteSpace($headlineNotes) -and $null -ne $existingWebManifest) {
    $headlineNotes = [string](Get-SkeinOtaProp $existingWebManifest "latest_notes" "")
}

# Merge history list (grouped by version_name, keeping most recent $KeepHistory snapshots)
$existingHistory = @()
if ($null -ne $existingWebManifest) {
    $rawHist = Get-SkeinOtaProp $existingWebManifest "history" @()
    if ($null -ne $rawHist) {
        $existingHistory = @($rawHist)
    }
}

$topFiles = [ordered]@{}
# If the most recent history entry is the same version_name, merge its existing files first
$skipExistingIndex = -1
for ($i = 0; $i -lt $existingHistory.Count; $i++) {
    $hVer = [string](Get-SkeinOtaProp $existingHistory[$i] "version_name" "")
    if ($hVer -ieq $headlineVer) {
        $prevFiles = Get-SkeinOtaProp $existingHistory[$i] "files"
        if ($null -ne $prevFiles) {
            foreach ($fp in $prevFiles.PSObject.Properties) {
                $topFiles[$fp.Name.Trim().ToLowerInvariant()] = Normalize-PreservedJson -Value $fp.Value
            }
        }
        $skipExistingIndex = $i
        break
    }
}
foreach ($tk in $incomingPlatforms.Keys) {
    $topFiles[$tk] = $incomingPlatforms[$tk]
}

$newHistory = New-Object System.Collections.Generic.List[object]
$newHistory.Add([ordered]@{
    version_name = $headlineVer
    published_at = $nowUtc
    git_commit   = $headlineCommit
    notes        = $headlineNotes
    files        = $topFiles
})
for ($i = 0; $i -lt $existingHistory.Count; $i++) {
    if ($i -eq $skipExistingIndex) { continue }
    if ($newHistory.Count -ge $KeepHistory) { break }
    $newHistory.Add((Normalize-PreservedJson -Value $existingHistory[$i]))
}

$webManifestObj = [ordered]@{
    schema_version = 1
    updated_at     = $nowUtc
    base_url       = $resolvedBaseUrl
    latest_version = $headlineVer
    latest_commit  = $headlineCommit
    latest_notes   = $headlineNotes
    platforms      = $mergedPlatforms
    history        = @($newHistory.ToArray())
}

# Collect all filenames still referenced by latest platforms or history (for safe pruning)
$referencedFiles = New-Object System.Collections.Generic.HashSet[string] ([System.StringComparer]::Ordinal)
foreach ($entry in $mergedPlatforms.Values) {
    $fn = [string](Get-SkeinOtaProp $entry "file_name" "")
    if (-not [string]::IsNullOrWhiteSpace($fn)) { $null = $referencedFiles.Add($fn) }
}
foreach ($h in $newHistory) {
    $hf = Get-SkeinOtaProp $h "files"
    if ($null -ne $hf) {
        if ($hf -is [System.Collections.IDictionary]) {
            foreach ($fv in $hf.Values) {
                $fn = [string](Get-SkeinOtaProp $fv "file_name" "")
                if (-not [string]::IsNullOrWhiteSpace($fn)) { $null = $referencedFiles.Add($fn) }
            }
        } else {
            foreach ($fp in $hf.PSObject.Properties) {
                $fn = [string](Get-SkeinOtaProp $fp.Value "file_name" "")
                if (-not [string]::IsNullOrWhiteSpace($fn)) { $null = $referencedFiles.Add($fn) }
            }
        }
    }
}

$versionJsonText = ($webManifestObj | ConvertTo-Json -Depth 12) + "`n"
$indexHtmlText = Build-SkeinOtaIndexHtml -ManifestObj $webManifestObj -BaseUrl $resolvedBaseUrl

# Latest symlink mapping: linkName -> platformKey
$latestLinkMap = [ordered]@{
    "latest.apk"                  = "android"
    "latest-windows-setup.exe"    = "windows-setup-amd64"
    "latest-windows.zip"          = "desktop-windows-amd64"
    "latest-macos-arm64.dmg"      = "macos-dmg-arm64"
    "latest-macos-amd64.dmg"      = "macos-dmg-amd64"
    "latest-macos-arm64.tar.gz"   = "desktop-darwin-arm64"
    "latest-macos-amd64.tar.gz"   = "desktop-darwin-amd64"
    "latest-linux-amd64.tar.gz"   = "desktop-linux-amd64"
    "latest.ipa"                  = "ios"
}

# -----------------------------------------------------------------------------
# 5A. Local Stage Mode (-StageDir)
# -----------------------------------------------------------------------------
if ($isLocalStage) {
    $stageRelDir = Join-Path $resolvedStageDir "releases"
    New-Item -ItemType Directory -Force -Path $stageRelDir | Out-Null
    foreach ($fn in $localFilesByName.Keys) {
        Copy-Item -LiteralPath $localFilesByName[$fn] -Destination (Join-Path $stageRelDir $fn) -Force
    }
    Write-Utf8NoBomLF -Path (Join-Path $resolvedStageDir "version.json") -Content $versionJsonText
    Write-Utf8NoBomLF -Path (Join-Path $resolvedStageDir "index.html") -Content $indexHtmlText

    # Prune unreferenced files in local stage releases/
    foreach ($f in (Get-ChildItem -LiteralPath $stageRelDir -File -ErrorAction SilentlyContinue)) {
        if (-not $referencedFiles.Contains($f.Name)) {
            Remove-Item -LiteralPath $f.FullName -Force -ErrorAction SilentlyContinue
        }
    }

    Write-Host "[OK] Staged Skein Web OTA locally at '$resolvedStageDir' (v$headlineVer, $($incomingPlatforms.Count) targets)" -ForegroundColor Green
    return
}

# -----------------------------------------------------------------------------
# 5B. Remote Linux Publish & Container Bootstrap
# -----------------------------------------------------------------------------
$tmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("skein-web-ota-" + [Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $tmpDir | Out-Null
try {
    $localVerFile = Join-Path $tmpDir "version.json"
    $localIdxFile = Join-Path $tmpDir "index.html"
    Write-Utf8NoBomLF -Path $localVerFile -Content $versionJsonText
    Write-Utf8NoBomLF -Path $localIdxFile -Content $indexHtmlText

    Write-Host "==> Publishing Skein LAN Web OTA v$headlineVer to '${remoteTargetTrimmed}:${resolvedRemoteWwwDir}'..." -ForegroundColor Cyan

    # Ensure remote directory structure exists with nginx-readable 0755 permissions
    $prepScript = ConvertTo-StrictLF -Text (@(
        "set -e"
        "mkdir -p -- " + (ConvertTo-ShSingleQuoted $resolvedRemoteRelDir) + " " + (ConvertTo-ShSingleQuoted $resolvedRemoteStageDir)
        "chmod 755 -- " + (ConvertTo-ShSingleQuoted $resolvedRemoteOtaDir) + " " + (ConvertTo-ShSingleQuoted $resolvedRemoteWwwDir) + " " + (ConvertTo-ShSingleQuoted $resolvedRemoteRelDir)
    ) -join "`n")
    $prepRes = Invoke-NativeSeparate -FilePath $sshExe -Arguments (@($sshOpts.ToArray()) + @($remoteTargetTrimmed, $prepScript))
    if ($prepRes.ExitCode -ne 0) {
        if (-not [string]::IsNullOrWhiteSpace($prepRes.StdErr)) { Write-Host $prepRes.StdErr }
        throw "Failed preparing remote Web OTA directories (exit code $($prepRes.ExitCode))."
    }

    # Upload each artifact (skip re-upload if remote file already matches exact SHA-256)
    foreach ($fn in $localFilesByName.Keys) {
        $localPath = $localFilesByName[$fn]
        $expectedSha = ""
        foreach ($p in $incomingPlatforms.Values) {
            if ([string](Get-SkeinOtaProp $p "file_name" "") -eq $fn) {
                $expectedSha = [string](Get-SkeinOtaProp $p "sha256" "")
                break
            }
        }
        $remoteFinal = "$resolvedRemoteRelDir/$fn"
        $remoteTmp = "$remoteFinal.tmp"

        $alreadyPresent = $false
        if (-not [string]::IsNullOrWhiteSpace($expectedSha)) {
            $qFinal = ConvertTo-ShSingleQuoted $remoteFinal
            $checkCmd = "if [ -f $qFinal ]; then sha256sum -- $qFinal | awk '{print `$1}'; fi"
            $chkRes = Invoke-NativeSeparate -FilePath $sshExe -Arguments (@($sshOpts.ToArray()) + @($remoteTargetTrimmed, $checkCmd))
            if ($chkRes.ExitCode -eq 0 -and $chkRes.StdOut.Trim().ToLowerInvariant() -eq $expectedSha) {
                $alreadyPresent = $true
            }
        }

        $sizeMB = [math]::Round((Get-Item -LiteralPath $localPath).Length / 1MB, 2)
        if ($alreadyPresent) {
            Write-Host "  [SKIP] '$fn' (${sizeMB} MB, already synced with matching SHA-256)" -ForegroundColor DarkGray
            continue
        }

        Write-Host "  [UPLOAD] '$fn' (${sizeMB} MB)..." -ForegroundColor Cyan
        $scpArgs = @("-q") + @($scpOpts.ToArray()) + @($localPath, "${remoteTargetTrimmed}:${remoteTmp}")
        $scpRes = Invoke-NativeSeparate -FilePath $scpExe -Arguments $scpArgs
        if ($scpRes.ExitCode -ne 0) {
            if (-not [string]::IsNullOrWhiteSpace($scpRes.StdErr)) { Write-Host $scpRes.StdErr }
            throw "scp failed uploading '$fn' to Web OTA host (exit code $($scpRes.ExitCode))."
        }

        $mvCmd = "set -e; chmod 644 -- $(ConvertTo-ShSingleQuoted $remoteTmp); mv -f -- $(ConvertTo-ShSingleQuoted $remoteTmp) $(ConvertTo-ShSingleQuoted $remoteFinal)"
        $mvRes = Invoke-NativeSeparate -FilePath $sshExe -Arguments (@($sshOpts.ToArray()) + @($remoteTargetTrimmed, $mvCmd))
        if ($mvRes.ExitCode -ne 0) {
            if (-not [string]::IsNullOrWhiteSpace($mvRes.StdErr)) { Write-Host $mvRes.StdErr }
            throw "Failed activating remote artifact '$fn' (exit code $($mvRes.ExitCode))."
        }
    }

    # Upload metadata & rendered HTML page to .staging/
    $scpMetaArgs = @("-q") + @($scpOpts.ToArray()) + @($localVerFile, $localIdxFile, "${remoteTargetTrimmed}:${resolvedRemoteStageDir}/")
    $scpMetaRes = Invoke-NativeSeparate -FilePath $scpExe -Arguments $scpMetaArgs
    if ($scpMetaRes.ExitCode -ne 0) {
        if (-not [string]::IsNullOrWhiteSpace($scpMetaRes.StdErr)) { Write-Host $scpMetaRes.StdErr }
        throw "scp failed uploading Web OTA HTML/JSON files (exit code $($scpMetaRes.ExitCode))."
    }

    # Build atomic activation + latest.* symlinks + safe pruning script
    $switchLines = New-Object System.Collections.Generic.List[string]
    $switchLines.Add("set -euo pipefail")
    $switchLines.Add("chmod 755 -- $(ConvertTo-ShSingleQuoted $resolvedRemoteOtaDir) $(ConvertTo-ShSingleQuoted $resolvedRemoteWwwDir) $(ConvertTo-ShSingleQuoted $resolvedRemoteRelDir)")
    $switchLines.Add("chmod 644 -- $(ConvertTo-ShSingleQuoted "$resolvedRemoteStageDir/version.json") $(ConvertTo-ShSingleQuoted "$resolvedRemoteStageDir/index.html")")
    $switchLines.Add("mv -f -- $(ConvertTo-ShSingleQuoted "$resolvedRemoteStageDir/version.json") $(ConvertTo-ShSingleQuoted "$resolvedRemoteWwwDir/version.json")")
    $switchLines.Add("mv -f -- $(ConvertTo-ShSingleQuoted "$resolvedRemoteStageDir/index.html") $(ConvertTo-ShSingleQuoted "$resolvedRemoteWwwDir/index.html")")
    $switchLines.Add("rm -f -- $(ConvertTo-ShSingleQuoted "$resolvedRemoteWwwDir/obtainium.html")")

    foreach ($linkName in $latestLinkMap.Keys) {
        $platKey = $latestLinkMap[$linkName]
        $entry = Get-SkeinOtaProp $mergedPlatforms $platKey
        $fn = if ($null -ne $entry) { [string](Get-SkeinOtaProp $entry "file_name" "") } else { "" }
        if (-not [string]::IsNullOrWhiteSpace($fn)) {
            $relTarget = "releases/$fn"
            $linkPath = "$resolvedRemoteWwwDir/$linkName"
            $linkTmp = "$linkPath.tmp"
            $switchLines.Add("ln -sfn -- $(ConvertTo-ShSingleQuoted $relTarget) $(ConvertTo-ShSingleQuoted $linkTmp) && mv -f -- $(ConvertTo-ShSingleQuoted $linkTmp) $(ConvertTo-ShSingleQuoted $linkPath)")
        }
    }

    if ($referencedFiles.Count -gt 0) {
        $keepChecks = ($referencedFiles | ForEach-Object { "[ `"`$name`" = $(ConvertTo-ShSingleQuoted $_) ]" }) -join " || "
        $switchLines.Add("for f in $(ConvertTo-ShSingleQuoted $resolvedRemoteRelDir)/*; do [ -f `"`$f`" ] || continue; name=`$(basename -- `"`$f`"); if ! ($keepChecks); then rm -f -- `"`$f`"; fi; done")
    }

    $remoteSwitchCmd = "bash -c " + (ConvertTo-ShSingleQuoted (ConvertTo-StrictLF -Text ($switchLines -join "`n")))
    $switchRes = Invoke-NativeSeparate -FilePath $sshExe -Arguments (@($sshOpts.ToArray()) + @($remoteTargetTrimmed, $remoteSwitchCmd))
    if ($switchRes.ExitCode -ne 0) {
        if (-not [string]::IsNullOrWhiteSpace($switchRes.StdErr)) { Write-Host $switchRes.StdErr }
        throw "Failed atomically activating Web OTA site (exit code $($switchRes.ExitCode))."
    }

    # Bootstrap / ensure nginx:alpine container is running unless -SkipBootstrap
    $containerStatus = "skipped (-SkipBootstrap)"
    if (-not $SkipBootstrap) {
        $composeSrc = Join-Path $otaDeployDir "docker-compose.yml"
        $nginxSrc = Join-Path $otaDeployDir "nginx.conf"
        if (-not (Test-Path -LiteralPath $composeSrc -PathType Leaf) -or -not (Test-Path -LiteralPath $nginxSrc -PathType Leaf)) {
            throw "Missing Web OTA container templates under '$otaDeployDir'."
        }

        $localCompose = Join-Path $tmpDir "docker-compose.yml"
        $localNginx = Join-Path $tmpDir "nginx.conf"
        $localEnv = Join-Path $tmpDir ".env"
        Write-Utf8NoBomLF -Path $localCompose -Content ([System.IO.File]::ReadAllText($composeSrc, [System.Text.Encoding]::UTF8))
        Write-Utf8NoBomLF -Path $localNginx -Content ([System.IO.File]::ReadAllText($nginxSrc, [System.Text.Encoding]::UTF8))
        Write-Utf8NoBomLF -Path $localEnv -Content "SKEIN_OTA_PORT=$WebOtaPort`n"

        $scpCfgArgs = @("-q") + @($scpOpts.ToArray()) + @($localCompose, $localNginx, $localEnv, "${remoteTargetTrimmed}:${resolvedRemoteOtaDir}/")
        $scpCfgRes = Invoke-NativeSeparate -FilePath $scpExe -Arguments $scpCfgArgs
        if ($scpCfgRes.ExitCode -ne 0) {
            if (-not [string]::IsNullOrWhiteSpace($scpCfgRes.StdErr)) { Write-Host $scpCfgRes.StdErr }
            throw "Failed uploading docker-compose.yml / nginx.conf to '$resolvedRemoteOtaDir' (exit code $($scpCfgRes.ExitCode))."
        }

        $upScript = ConvertTo-StrictLF -Text (@(
            "set -euo pipefail"
            "cd -- $(ConvertTo-ShSingleQuoted $resolvedRemoteOtaDir)"
            "chmod 644 docker-compose.yml nginx.conf .env"
            "docker compose up -d"
            "docker exec skein-ota nginx -s reload >/dev/null 2>&1 || true"
        ) -join "`n")
        $upCmd = "bash -c " + (ConvertTo-ShSingleQuoted $upScript)
        $upRes = Invoke-NativeSeparate -FilePath $sshExe -Arguments (@($sshOpts.ToArray()) + @($remoteTargetTrimmed, $upCmd))
        if ($upRes.ExitCode -ne 0) {
            if (-not [string]::IsNullOrWhiteSpace($upRes.StdErr)) { Write-Host $upRes.StdErr }
            throw "Failed starting skein-ota Docker container on '$remoteTargetTrimmed' (exit code $($upRes.ExitCode))."
        }
        $containerStatus = "running (port $WebOtaPort)"
    }

    Write-Host ""
    Write-Host "[OK] Skein LAN Web OTA published | v$headlineVer" -ForegroundColor Green
    Write-Host "  Download Page   : $resolvedBaseUrl/" -ForegroundColor White
    Write-Host "  JSON Manifest   : $resolvedBaseUrl/version.json" -ForegroundColor DarkGray
    Write-Host "  Container       : $containerStatus" -ForegroundColor DarkGray
} finally {
    if (Test-Path -LiteralPath $tmpDir) {
        Remove-Item -LiteralPath $tmpDir -Recurse -Force -ErrorAction SilentlyContinue
    }
}
