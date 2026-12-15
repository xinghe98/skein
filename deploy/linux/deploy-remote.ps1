<#
.SYNOPSIS
    Cross-compile and deploy skeind to a remote Linux server over SSH from Windows.
.DESCRIPTION
    Native PowerShell equivalent of deploy-remote.sh. Uses OpenSSH (ssh/scp) built into
    Windows 10/11 to detect remote Linux architecture (amd64/arm64), cross-compile a static
    CGO_ENABLED=0 skeind binary, upload the installer and payload, execute remote setup,
    and clean up all local and remote temporary files.
.EXAMPLE
    .\deploy\linux\deploy-remote.ps1 -Target user@server -Mode wss -Pair
.EXAMPLE
    .\deploy\linux\deploy-remote.ps1 -Target user@server -Mode relay -RelayUrl https://relay.example.net -RelayKey $env:MY_KEY -Pair
.EXAMPLE
    .\deploy\linux\deploy-remote.ps1 -Target user@server -Upgrade
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true, Position = 0)]
    [ValidateNotNullOrEmpty()]
    [string]$Target,

    [int]$SshPort = 0,
    [string]$SshKey = "",
    [string]$Binary = "",

    [ValidateSet("ssh", "wss", "relay", "hybrid")]
    [string]$Mode = "ssh",

    [string]$Listen = "",
    [string]$WssListen = "",
    [string]$WssPublicUrl = "",
    [string]$RelayUrl = "",
    [string]$RelayKey = "",

    [ValidateSet("auto", "user", "system")]
    [string]$Scope = "auto",

    [string]$ServiceUser = "",
    [string]$HomeDir = "",
    [string]$BinDir = "",
    [string]$UpdatesDir = "",

    [switch]$DisableOnlinePricing,
    [switch]$NoSystemd,
    [switch]$KeepConfig,
    [switch]$Pair,
    [switch]$Upgrade,
    [switch]$Uninstall,
    [switch]$Purge,
    [switch]$Status
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

function Write-DeployInfo {
    param([string]$Message)
    Write-Host "[deploy-remote] $Message"
}

function ConvertTo-ShSingleQuoted {
    param([string]$Value)
    return "'" + ($Value -replace "'", "'\''") + "'"
}

function Find-RepoRoot {
    param([string]$ScriptDir)
    $cwdCandidate = (Get-Location).Path
    if (Test-Path (Join-Path $cwdCandidate "cmd\skeind\main.go")) {
        return $cwdCandidate
    }
    $relCandidate = [System.IO.Path]::GetFullPath((Join-Path $ScriptDir "..\.."))
    if (Test-Path (Join-Path $relCandidate "cmd\skeind\main.go")) {
        return $relCandidate
    }
    throw "Cannot locate skein repository root (missing cmd\skeind\main.go). Run inside the repo or pass -Binary <path>."
}

function Write-Utf8NoBomLF {
    param(
        [string]$Path,
        [string]$Content
    )
    $normalized = $Content -replace "`r`n", "`n" -replace "`r", "`n"
    $utf8NoBom = New-Object System.Text.UTF8Encoding($false)
    [System.IO.File]::WriteAllText($Path, $normalized, $utf8NoBom)
}

foreach ($cmd in @("ssh", "scp")) {
    if (-not (Get-Command $cmd -ErrorAction SilentlyContinue)) {
        throw "Required OpenSSH tool '$cmd' was not found on PATH."
    }
}

$scriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$installerSource = Join-Path $scriptDir "install-skeind.sh"
if (-not (Test-Path $installerSource)) {
    throw "Missing installer script: $installerSource"
}

$sshOpts = New-Object System.Collections.Generic.List[string]
$scpOpts = New-Object System.Collections.Generic.List[string]
if ($SshPort -gt 0) {
    $sshOpts.Add("-p"); $sshOpts.Add([string]$SshPort)
    $scpOpts.Add("-P"); $scpOpts.Add([string]$SshPort)
}
if (-not [string]::IsNullOrWhiteSpace($SshKey)) {
    if (-not (Test-Path $SshKey)) {
        throw "SSH identity key not found: $SshKey"
    }
    $sshOpts.Add("-i"); $sshOpts.Add($SshKey)
    $scpOpts.Add("-i"); $scpOpts.Add($SshKey)
}

$needsBinary = (-not $Status.IsPresent) -and (-not $Uninstall.IsPresent)

$localTmp = Join-Path ([System.IO.Path]::GetTempPath()) ("skein-remote-deploy-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $localTmp -Force | Out-Null
$remoteTmp = ""

# Save Go cross-compile env vars so they are always restored in finally.
$savedEnv = @{
    CGO_ENABLED = $env:CGO_ENABLED
    GOOS        = $env:GOOS
    GOARCH      = $env:GOARCH
    GOTOOLCHAIN = $env:GOTOOLCHAIN
}

try {
    Write-DeployInfo "Probing remote host $Target..."
    $probeCmd = 'printf "%s %s %s\n" "$(uname -s)" "$(uname -m)" "$(id -u)"'
    $probeOutput = & ssh @sshOpts $Target $probeCmd
    if ($LASTEXITCODE -ne 0) {
        throw "SSH probe failed with exit code $LASTEXITCODE."
    }
    $probeLine = (($probeOutput | Out-String).Trim() -split "`r?`n")[-1].Trim()
    $parts = $probeLine -split "\s+"
    if ($parts.Count -lt 3) {
        throw "Unexpected probe output from remote host: '$probeLine'"
    }
    $remoteOs = $parts[0]
    $remoteMachine = $parts[1]
    $remoteUid = [int]$parts[2]

    if ($remoteOs -ne "Linux") {
        throw "Remote host is not Linux (detected: $remoteOs)."
    }

    switch ($remoteMachine) {
        { $_ -in @("x86_64", "amd64") } { $remoteArch = "amd64" }
        { $_ -in @("aarch64", "arm64") } { $remoteArch = "arm64" }
        default { throw "Unsupported remote Linux architecture: $remoteMachine (supported: amd64, arm64)" }
    }
    Write-DeployInfo "Remote detected: Linux/$remoteArch (uid=$remoteUid)"

    $uploadBinary = ""
    if ($needsBinary) {
        if (-not [string]::IsNullOrWhiteSpace($Binary)) {
            if (-not (Test-Path $Binary)) {
                throw "Prebuilt binary not found: $Binary"
            }
            $uploadBinary = (Resolve-Path $Binary).Path
            Write-DeployInfo "Using prebuilt binary: $uploadBinary"
        } else {
            if (-not (Get-Command "go" -ErrorAction SilentlyContinue)) {
                throw "'go' toolchain is required to cross-compile skeind (or pass -Binary <path>)."
            }
            $repoRoot = Find-RepoRoot -ScriptDir $scriptDir
            $uploadBinary = Join-Path $localTmp "skeind"
            Write-DeployInfo "Cross-compiling skeind (GOOS=linux GOARCH=$remoteArch CGO_ENABLED=0)..."

            $env:CGO_ENABLED = "0"
            $env:GOOS = "linux"
            $env:GOARCH = $remoteArch
            $env:GOTOOLCHAIN = "auto"

            Push-Location $repoRoot
            try {
                & go build -trimpath "-ldflags=-s -w" -o $uploadBinary ./cmd/skeind
                if ($LASTEXITCODE -ne 0) {
                    throw "go build failed with exit code $LASTEXITCODE."
                }
            } finally {
                Pop-Location
            }
        }
    }

    # Ensure install-skeind.sh uploaded to Linux always has strict LF line endings.
    $localInstallerLF = Join-Path $localTmp "install-skeind.sh"
    $rawInstaller = [System.IO.File]::ReadAllText($installerSource, [System.Text.Encoding]::UTF8)
    Write-Utf8NoBomLF -Path $localInstallerLF -Content $rawInstaller

    $mktempCmd = 'd="$(mktemp -d /tmp/skein-deploy.XXXXXX)" && chmod 0700 "$d" && printf "%s" "$d"'
    $remoteTmpOut = & ssh @sshOpts $Target $mktempCmd
    if ($LASTEXITCODE -ne 0) {
        throw "Failed to create temporary directory on remote host."
    }
    $remoteTmp = (($remoteTmpOut | Out-String).Trim() -split "`r?`n")[-1].Trim()
    if ([string]::IsNullOrWhiteSpace($remoteTmp)) {
        throw "Remote mktemp returned an empty path."
    }

    Write-DeployInfo "Uploading deployment payload to $Target..."
    & scp -q @scpOpts $localInstallerLF "${Target}:${remoteTmp}/install-skeind.sh"
    if ($LASTEXITCODE -ne 0) {
        throw "scp failed uploading install-skeind.sh (exit code $LASTEXITCODE)."
    }

    $remoteArgs = New-Object System.Collections.Generic.List[string]
    if ($needsBinary) {
        & scp -q @scpOpts $uploadBinary "${Target}:${remoteTmp}/skeind"
        if ($LASTEXITCODE -ne 0) {
            throw "scp failed uploading skeind binary (exit code $LASTEXITCODE)."
        }
        $remoteArgs.Add("--binary"); $remoteArgs.Add("${remoteTmp}/skeind")
    }

    if (-not [string]::IsNullOrEmpty($RelayKey)) {
        $localKeyFile = Join-Path $localTmp "relay.key"
        $cleanKey = $RelayKey -replace "[\r\n]", ""
        $utf8NoBom = New-Object System.Text.UTF8Encoding($false)
        [System.IO.File]::WriteAllText($localKeyFile, $cleanKey, $utf8NoBom)

        & scp -q @scpOpts $localKeyFile "${Target}:${remoteTmp}/relay.key"
        if ($LASTEXITCODE -ne 0) {
            throw "scp failed uploading relay key file (exit code $LASTEXITCODE)."
        }
        $chmodCmd = "chmod 0600 " + (ConvertTo-ShSingleQuoted "${remoteTmp}/relay.key")
        & ssh @sshOpts $Target $chmodCmd
        if ($LASTEXITCODE -ne 0) {
            throw "Failed setting 0600 permissions on remote relay key file."
        }
        $remoteArgs.Add("--relay-key-file"); $remoteArgs.Add("${remoteTmp}/relay.key")
    }

    if (-not $Status.IsPresent -and -not $Uninstall.IsPresent -and -not $Upgrade.IsPresent) {
        $remoteArgs.Add("--mode"); $remoteArgs.Add($Mode)
    }
    if (-not [string]::IsNullOrWhiteSpace($Listen)) {
        $remoteArgs.Add("--listen"); $remoteArgs.Add($Listen)
    }
    if (-not [string]::IsNullOrWhiteSpace($WssListen)) {
        $remoteArgs.Add("--wss-listen"); $remoteArgs.Add($WssListen)
    }
    if (-not [string]::IsNullOrWhiteSpace($WssPublicUrl)) {
        $remoteArgs.Add("--wss-public-url"); $remoteArgs.Add($WssPublicUrl)
    }
    if (-not [string]::IsNullOrWhiteSpace($RelayUrl)) {
        $remoteArgs.Add("--relay-url"); $remoteArgs.Add($RelayUrl)
    }
    if (-not [string]::IsNullOrWhiteSpace($Scope)) {
        $remoteArgs.Add("--scope"); $remoteArgs.Add($Scope)
    }
    if (-not [string]::IsNullOrWhiteSpace($ServiceUser)) {
        $remoteArgs.Add("--service-user"); $remoteArgs.Add($ServiceUser)
    }
    if (-not [string]::IsNullOrWhiteSpace($HomeDir)) {
        $remoteArgs.Add("--home"); $remoteArgs.Add($HomeDir)
    }
    if (-not [string]::IsNullOrWhiteSpace($BinDir)) {
        $remoteArgs.Add("--bin-dir"); $remoteArgs.Add($BinDir)
    }
    if (-not [string]::IsNullOrWhiteSpace($UpdatesDir)) {
        $remoteArgs.Add("--updates-dir"); $remoteArgs.Add($UpdatesDir)
    }
    if ($DisableOnlinePricing.IsPresent) { $remoteArgs.Add("--disable-online-pricing") }
    if ($NoSystemd.IsPresent)            { $remoteArgs.Add("--no-systemd") }
    if ($KeepConfig.IsPresent)           { $remoteArgs.Add("--keep-config") }
    if ($Pair.IsPresent)                 { $remoteArgs.Add("--pair") }
    if ($Upgrade.IsPresent)              { $remoteArgs.Add("--upgrade") }
    if ($Uninstall.IsPresent)            { $remoteArgs.Add("--uninstall") }
    if ($Purge.IsPresent)                { $remoteArgs.Add("--purge") }
    if ($Status.IsPresent)               { $remoteArgs.Add("--status") }

    $prefix = if ($Scope -eq "system" -and $remoteUid -ne 0) { "sudo bash " } else { "bash " }
    $cmdBuilder = New-Object System.Text.StringBuilder
    [void]$cmdBuilder.Append($prefix)
    [void]$cmdBuilder.Append((ConvertTo-ShSingleQuoted "${remoteTmp}/install-skeind.sh"))
    foreach ($arg in $remoteArgs) {
        [void]$cmdBuilder.Append(" ")
        [void]$cmdBuilder.Append((ConvertTo-ShSingleQuoted $arg))
    }

    $execSshOpts = New-Object System.Collections.Generic.List[string]
    foreach ($opt in $sshOpts) { $execSshOpts.Add($opt) }
    if (-not [Console]::IsInputRedirected -and -not [Console]::IsOutputRedirected) {
        $execSshOpts.Add("-t")
    }

    Write-DeployInfo "Executing remote installer..."
    & ssh @execSshOpts $Target $cmdBuilder.ToString()
    if ($LASTEXITCODE -ne 0) {
        throw "Remote installer exited with code $LASTEXITCODE."
    }
}
finally {
    foreach ($k in $savedEnv.Keys) {
        if ($null -eq $savedEnv[$k]) {
            Remove-Item -Path ("Env:" + $k) -ErrorAction SilentlyContinue
        } else {
            Set-Item -Path ("Env:" + $k) -Value $savedEnv[$k]
        }
    }

    if (-not [string]::IsNullOrWhiteSpace($remoteTmp)) {
        try {
            $rmCmd = "rm -rf -- " + (ConvertTo-ShSingleQuoted $remoteTmp)
            & ssh @sshOpts $Target $rmCmd 2>$null | Out-Null
        } catch {
            # Best-effort remote temp cleanup
        }
    }

    if (Test-Path $localTmp) {
        Remove-Item -Path $localTmp -Recurse -Force -ErrorAction SilentlyContinue
    }
}
