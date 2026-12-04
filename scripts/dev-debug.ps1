<#
.SYNOPSIS
    One-click Windows debug launcher for skein (builds and starts skeind + desktop UI together).
.EXAMPLE
    .\scripts\dev-debug.ps1
    .\scripts\dev-debug.ps1 -Locale zh-CN -FrameStats all
    .\scripts\dev-debug.ps1 -WithRelay -WSSListen 127.0.0.1:7390
    .\scripts\dev-debug.ps1 -Symbols -KeepDaemon
#>
[CmdletBinding()]
param(
    [string]$HomeDir = "",
    [switch]$UseDefaultHome,
    [ValidateSet("", "zh-CN", "en-US")]
    [string]$Locale = "",
    [string]$Listen = "127.0.0.1:0",
    [string]$WSSListen = "",
    [switch]$WithRelay,
    [string]$RelayListen = "127.0.0.1:7490",
    [string]$FrameStats = "8",
    [switch]$CPUOnly,
    [switch]$Automation,
    [string]$AutomationSocket = "",
    [switch]$Symbols,
    [switch]$NoBuild,
    [switch]$KeepDaemon,
    [int]$AutoCloseMs = 0
)

$ErrorActionPreference = "Stop"

$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$outDir = Join-Path $repoRoot "build\debug"

if ($UseDefaultHome) {
    $resolvedHome = Join-Path $env:USERPROFILE ".skein"
} elseif (-not [string]::IsNullOrWhiteSpace($HomeDir)) {
    if ([System.IO.Path]::IsPathRooted($HomeDir)) {
        $resolvedHome = [System.IO.Path]::GetFullPath($HomeDir)
    } else {
        $resolvedHome = [System.IO.Path]::GetFullPath((Join-Path (Get-Location).Path $HomeDir))
    }
} else {
    $resolvedHome = Join-Path $repoRoot ".skein-dev"
}

function Test-HttpHealthz {
    param([Parameter(Mandatory = $true)][string]$Url)
    try {
        $resp = Invoke-WebRequest -Uri $Url -UseBasicParsing -TimeoutSec 1 -ErrorAction Stop
        return ($resp.StatusCode -ge 200 -and $resp.StatusCode -lt 300)
    } catch {
        return $false
    }
}

function Get-DaemonHealthzUrl {
    param([Parameter(Mandatory = $true)][string]$EndpointFile)
    if (-not (Test-Path -LiteralPath $EndpointFile -PathType Leaf)) {
        return $null
    }
    try {
        $ep = Get-Content -LiteralPath $EndpointFile -Raw | ConvertFrom-Json
        $addr = ""
        if ($ep.listen_addr) {
            $addr = [string]$ep.listen_addr
        } elseif ($ep.ws_url) {
            $uri = [System.Uri]([string]$ep.ws_url)
            $addr = "$($uri.Host):$($uri.Port)"
        }
        $addr = $addr.Trim()
        if ([string]::IsNullOrWhiteSpace($addr)) {
            return $null
        }
        if ($addr -match '^[a-zA-Z]+://') {
            $uri = [System.Uri]$addr
            $scheme = if ($uri.Scheme -in @("https", "wss")) { "https" } else { "http" }
            return "${scheme}://$($uri.Host):$($uri.Port)/healthz"
        }
        return "http://${addr}/healthz"
    } catch {
        return $null
    }
}

function Stop-ManagedProcess {
    param(
        [System.Diagnostics.Process]$Process,
        [string]$Label
    )
    if ($null -eq $Process) {
        return
    }
    try {
        if (-not $Process.HasExited) {
            Write-Host "[debug] Stopping $Label (PID $($Process.Id))..." -ForegroundColor DarkGray
            Stop-Process -Id $Process.Id -Force -ErrorAction SilentlyContinue
            $null = $Process.WaitForExit(3000)
        }
    } catch {
        # Process already exited.
    }
}

$origToolchain = $env:GOTOOLCHAIN
$origCgo = $env:CGO_ENABLED
$origFrameStats = $env:MYGO_FRAME_STATS
$origGpu = $env:MYGO_GPU
$origAutomation = $env:MYGO_AUTOMATION

$relayProc = $null
$daemonProc = $null
$spawnedDaemon = $false

Push-Location $repoRoot
try {
    $env:GOTOOLCHAIN = "auto"
    $env:CGO_ENABLED = "0"

    New-Item -ItemType Directory -Force -Path $outDir | Out-Null
    New-Item -ItemType Directory -Force -Path $resolvedHome | Out-Null

    $daemonExe = Join-Path $outDir "skeind.exe"
    $relayExe = Join-Path $outDir "skein-relay.exe"
    $desktopExe = if ($Automation) {
        Join-Path $outDir "skein-auto.exe"
    } else {
        Join-Path $outDir "skein.exe"
    }

    if (-not $NoBuild) {
        $gcArgs = @()
        if ($Symbols) {
            $gcArgs = @("-gcflags=all=-N -l")
        }

        Write-Host "[debug] Building skeind -> $daemonExe" -ForegroundColor Cyan
        & go build @gcArgs -o $daemonExe ./cmd/skeind
        if ($LASTEXITCODE -ne 0) { throw "Failed to build ./cmd/skeind" }

        if ($WithRelay) {
            Write-Host "[debug] Building skein-relay -> $relayExe" -ForegroundColor Cyan
            & go build @gcArgs -o $relayExe ./cmd/skein-relay
            if ($LASTEXITCODE -ne 0) { throw "Failed to build ./cmd/skein-relay" }
        }

        $desktopTags = @()
        if ($Automation) {
            $desktopTags = @("-tags", "automation")
        }
        Write-Host "[debug] Building desktop -> $desktopExe" -ForegroundColor Cyan
        & go build @gcArgs @desktopTags -o $desktopExe ./apps/desktop
        if ($LASTEXITCODE -ne 0) { throw "Failed to build ./apps/desktop" }
    } else {
        foreach ($req in @($daemonExe, $desktopExe)) {
            if (-not (Test-Path -LiteralPath $req -PathType Leaf)) {
                throw "Missing binary '$req'. Re-run without -NoBuild."
            }
        }
        if ($WithRelay -and -not (Test-Path -LiteralPath $relayExe -PathType Leaf)) {
            throw "Missing binary '$relayExe'. Re-run without -NoBuild."
        }
    }

    $relayUrl = ""
    if ($WithRelay) {
        Write-Host "[debug] Starting skein-relay on $RelayListen ..." -ForegroundColor Cyan
        $relayProc = Start-Process -FilePath $relayExe -ArgumentList @("-listen", $RelayListen) -NoNewWindow -PassThru
        $relayHealth = "http://${RelayListen}/healthz"
        $deadline = (Get-Date).AddSeconds(8)
        $relayReady = $false
        while ((Get-Date) -lt $deadline) {
            if ($relayProc.HasExited) {
                throw "skein-relay exited prematurely with code $($relayProc.ExitCode)"
            }
            if (Test-HttpHealthz -Url $relayHealth) {
                $relayReady = $true
                break
            }
            Start-Sleep -Milliseconds 100
        }
        if (-not $relayReady) {
            throw "Timed out waiting for skein-relay healthz at $relayHealth"
        }
        $relayUrl = "ws://${RelayListen}/v1/route"
        Write-Host "[debug] skein-relay ready ($relayUrl, PID $($relayProc.Id))" -ForegroundColor Green
    }

    $endpointFile = Join-Path $resolvedHome "daemon.json"
    $existingHealth = Get-DaemonHealthzUrl -EndpointFile $endpointFile
    if ($existingHealth -and (Test-HttpHealthz -Url $existingHealth)) {
        Write-Host "[debug] Reusing running skeind ($existingHealth, home=$resolvedHome)" -ForegroundColor Yellow
    } else {
        if (Test-Path -LiteralPath $endpointFile -PathType Leaf) {
            Remove-Item -LiteralPath $endpointFile -Force -ErrorAction SilentlyContinue
        }

        $daemonArgs = @("-home", $resolvedHome, "-listen", $Listen)
        $effectiveWss = $WSSListen
        if ($WithRelay -and [string]::IsNullOrWhiteSpace($effectiveWss)) {
            $effectiveWss = "127.0.0.1:7390"
        }
        if (-not [string]::IsNullOrWhiteSpace($effectiveWss)) {
            $daemonArgs += @("-wss-listen", $effectiveWss)
        }
        if (-not [string]::IsNullOrWhiteSpace($relayUrl)) {
            $daemonArgs += @("-relay-url", $relayUrl)
        }

        Write-Host "[debug] Starting skeind (home=$resolvedHome) ..." -ForegroundColor Cyan
        $daemonProc = Start-Process -FilePath $daemonExe -ArgumentList $daemonArgs -NoNewWindow -PassThru
        $spawnedDaemon = $true

        $deadline = (Get-Date).AddSeconds(10)
        $daemonReady = $false
        $daemonHealth = $null
        while ((Get-Date) -lt $deadline) {
            if ($daemonProc.HasExited) {
                throw "skeind exited prematurely with code $($daemonProc.ExitCode)"
            }
            $daemonHealth = Get-DaemonHealthzUrl -EndpointFile $endpointFile
            if ($daemonHealth -and (Test-HttpHealthz -Url $daemonHealth)) {
                $daemonReady = $true
                break
            }
            Start-Sleep -Milliseconds 100
        }
        if (-not $daemonReady) {
            throw "Timed out waiting for skeind to become healthy in $resolvedHome"
        }
        Write-Host "[debug] skeind ready ($daemonHealth, PID $($daemonProc.Id))" -ForegroundColor Green
    }

    if (-not [string]::IsNullOrWhiteSpace($FrameStats)) {
        $env:MYGO_FRAME_STATS = $FrameStats
    } else {
        Remove-Item Env:MYGO_FRAME_STATS -ErrorAction SilentlyContinue
    }
    if ($CPUOnly) {
        $env:MYGO_GPU = "0"
    }
    if ($Automation) {
        $sockPath = if ([string]::IsNullOrWhiteSpace($AutomationSocket)) {
            Join-Path $env:USERPROFILE ".skein-dev.sock"
        } else {
            $AutomationSocket
        }
        if (Test-Path -LiteralPath $sockPath) {
            Remove-Item -LiteralPath $sockPath -Force -ErrorAction SilentlyContinue
        }
        $env:MYGO_AUTOMATION = $sockPath
        Write-Host "[debug] mygo-automation socket: $sockPath" -ForegroundColor Cyan
    }

    $desktopArgs = @("-home", $resolvedHome)
    if (-not [string]::IsNullOrWhiteSpace($Locale)) {
        $desktopArgs += @("-locale", $Locale)
    }
    if ($AutoCloseMs -gt 0) {
        $desktopArgs += @("-autoclose-ms", "$AutoCloseMs")
    }

    Write-Host "[debug] Launching skein desktop (home=$resolvedHome, frame_stats='$FrameStats') ..." -ForegroundColor Green
    & $desktopExe @desktopArgs
    $desktopExit = $LASTEXITCODE
    if ($desktopExit -ne 0) {
        throw "skein desktop exited with code $desktopExit"
    }
} finally {
    if ($spawnedDaemon -and -not $KeepDaemon) {
        Stop-ManagedProcess -Process $daemonProc -Label "skeind"
    } elseif ($spawnedDaemon -and $KeepDaemon -and $null -ne $daemonProc) {
        Write-Host "[debug] Keeping skeind running in background (PID $($daemonProc.Id))" -ForegroundColor Yellow
    }
    if (-not $KeepDaemon) {
        Stop-ManagedProcess -Process $relayProc -Label "skein-relay"
    } elseif ($null -ne $relayProc) {
        Write-Host "[debug] Keeping skein-relay running in background (PID $($relayProc.Id))" -ForegroundColor Yellow
    }
    if ($Automation -and -not [string]::IsNullOrWhiteSpace($env:MYGO_AUTOMATION)) {
        Remove-Item -LiteralPath $env:MYGO_AUTOMATION -Force -ErrorAction SilentlyContinue
    }

    $env:GOTOOLCHAIN = $origToolchain
    $env:CGO_ENABLED = $origCgo
    if ($null -eq $origFrameStats) { Remove-Item Env:MYGO_FRAME_STATS -ErrorAction SilentlyContinue } else { $env:MYGO_FRAME_STATS = $origFrameStats }
    if ($null -eq $origGpu) { Remove-Item Env:MYGO_GPU -ErrorAction SilentlyContinue } else { $env:MYGO_GPU = $origGpu }
    if ($null -eq $origAutomation) { Remove-Item Env:MYGO_AUTOMATION -ErrorAction SilentlyContinue } else { $env:MYGO_AUTOMATION = $origAutomation }
    Pop-Location
}
