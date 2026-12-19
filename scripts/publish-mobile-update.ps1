<#
.SYNOPSIS
    One-click Android Release build & self-update publisher for skein.
.DESCRIPTION
    Bootstraps a persistent local Release signing keystore (shared across worktrees under
    ~/.skein/signing/), builds the Go mobile core AAR (unless -SkipGoCore and already built),
    assembles a signed Release APK via Gradle, atomically publishes the APK and updates/manifest.json
    matching pkg/protocol/update.go, prunes older APKs (keeping the 2 most recent), and immediately
    notifies a running skeind instance when present.
.EXAMPLE
    .\scripts\publish-mobile-update.ps1
    .\scripts\publish-mobile-update.ps1 -DevHome -SkipGoCore
    .\scripts\publish-mobile-update.ps1 -VersionName 0.2.0 -Notes "Fix reconnect banner"
#>
[CmdletBinding()]
param(
    [string]$HomeDir = "",
    [switch]$DevHome,
    [string]$UpdatesDir = "",
    [string]$VersionName = "0.1.17",
    [int]$VersionCode = 0,
    [string]$Notes = "",
    [string]$KeystorePath = "",
    [string]$KeystorePassword = "",
    [string]$KeyAlias = "skein-release",
    [string]$KeyPassword = "",
    [switch]$SkipGoCore,
    [switch]$SkipNotify
)

$ErrorActionPreference = "Stop"

$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$mobileDir = Join-Path $repoRoot "apps\mobile"
$aarPath = Join-Path $mobileDir "libs\skein-mobile.aar"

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

function Protect-SecretFileAcl {
    param([Parameter(Mandatory = $true)][string]$FilePath)
    try {
        $icacls = Get-Command icacls.exe -ErrorAction SilentlyContinue
        if (-not $icacls) {
            return
        }
        $currentUser = [System.Security.Principal.WindowsIdentity]::GetCurrent().Name
        if ([string]::IsNullOrWhiteSpace($currentUser)) {
            return
        }
        $prevEap = $ErrorActionPreference
        $ErrorActionPreference = "Continue"
        try {
            $null = & $icacls.Source $FilePath /inheritance:r /grant:r "${currentUser}:(R,W)" 2>&1
        } finally {
            $ErrorActionPreference = $prevEap
        }
    } catch {
        # Best-effort ACL tightening only.
    }
}

function ConvertTo-JavaPropertiesValue {
    param([Parameter(Mandatory = $true)][string]$Value)
    return $Value.Replace('\', '\\')
}

function Unescape-JavaPropertiesText {
    param([Parameter(Mandatory = $true)][string]$Raw)
    $sb = New-Object System.Text.StringBuilder($Raw.Length)
    $i = 0
    while ($i -lt $Raw.Length) {
        $ch = $Raw[$i]
        if ($ch -eq '\' -and ($i + 1) -lt $Raw.Length) {
            $next = $Raw[$i + 1]
            if ($next -ceq 'n') {
                $null = $sb.Append("`n")
                $i += 2
            } elseif ($next -ceq 'r') {
                $null = $sb.Append("`r")
                $i += 2
            } elseif ($next -ceq 't') {
                $null = $sb.Append("`t")
                $i += 2
            } elseif ($next -ceq 'f') {
                $null = $sb.Append([char]0x0C)
                $i += 2
            } elseif ($next -ceq 'u' -and ($i + 5) -lt $Raw.Length) {
                $hex = $Raw.Substring($i + 2, 4)
                $codePoint = 0
                if ([int]::TryParse($hex, [System.Globalization.NumberStyles]::HexNumber, [System.Globalization.CultureInfo]::InvariantCulture, [ref]$codePoint)) {
                    $null = $sb.Append([char]$codePoint)
                    $i += 6
                } else {
                    $null = $sb.Append($next)
                    $i += 2
                }
            } else {
                $null = $sb.Append($next)
                $i += 2
            }
        } else {
            $null = $sb.Append($ch)
            $i++
        }
    }
    return $sb.ToString()
}

function Read-JavaPropertiesFile {
    param([Parameter(Mandatory = $true)][string]$Path)
    $result = @{}
    if (-not (Test-Path -LiteralPath $Path -PathType Leaf)) {
        return $result
    }
    $lines = [System.IO.File]::ReadAllLines($Path, [System.Text.Encoding]::UTF8)
    foreach ($line in $lines) {
        $trimmed = $line.Trim()
        if ([string]::IsNullOrWhiteSpace($trimmed)) { continue }
        if ($trimmed.StartsWith("#") -or $trimmed.StartsWith("!")) { continue }

        $sepIndex = -1
        for ($i = 0; $i -lt $trimmed.Length; $i++) {
            if ($trimmed[$i] -eq '\') {
                $i++
                continue
            }
            if ($trimmed[$i] -eq '=' -or $trimmed[$i] -eq ':') {
                $sepIndex = $i
                break
            }
        }
        if ($sepIndex -le 0) { continue }

        $rawKey = $trimmed.Substring(0, $sepIndex).Trim()
        $rawVal = $trimmed.Substring($sepIndex + 1).TrimStart()
        $key = Unescape-JavaPropertiesText -Raw $rawKey
        $val = Unescape-JavaPropertiesText -Raw $rawVal
        if (-not [string]::IsNullOrWhiteSpace($key)) {
            $result[$key] = $val
        }
    }
    return $result
}

function New-RandomAlphanumericPassword {
    param([int]$Length = 24)
    $alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
    $maxUnbiased = [int]([math]::Floor(256 / $alphabet.Length) * $alphabet.Length)
    $rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
    try {
        $sb = New-Object System.Text.StringBuilder($Length)
        $buf = New-Object byte[] 32
        while ($sb.Length -lt $Length) {
            $rng.GetBytes($buf)
            foreach ($b in $buf) {
                if ($b -lt $maxUnbiased) {
                    $null = $sb.Append($alphabet[$b % $alphabet.Length])
                    if ($sb.Length -ge $Length) {
                        break
                    }
                }
            }
        }
        return $sb.ToString()
    } finally {
        $rng.Dispose()
    }
}

function Resolve-KeytoolPath {
    $inPath = Get-Command keytool -ErrorAction SilentlyContinue
    if ($inPath) {
        return $inPath.Source
    }

    $candidates = New-Object System.Collections.Generic.List[string]
    if (-not [string]::IsNullOrWhiteSpace($env:JAVA_HOME)) {
        $candidates.Add((Join-Path $env:JAVA_HOME "bin\keytool.exe"))
        $candidates.Add((Join-Path $env:JAVA_HOME "bin\keytool"))
    }
    if (-not [string]::IsNullOrWhiteSpace($env:ProgramFiles)) {
        $candidates.Add((Join-Path $env:ProgramFiles "Android\Android Studio\jbr\bin\keytool.exe"))
    }
    if (-not [string]::IsNullOrWhiteSpace($env:LOCALAPPDATA)) {
        $candidates.Add((Join-Path $env:LOCALAPPDATA "Programs\Android Studio\jbr\bin\keytool.exe"))
    }

    foreach ($candidate in $candidates) {
        if (Test-Path -LiteralPath $candidate -PathType Leaf) {
            return $candidate
        }
    }
    return $null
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
        return "0.1.17"
    }
    return $sanitized
}

# Validate arguments and resolve target paths.
if ($DevHome -and -not [string]::IsNullOrWhiteSpace($HomeDir)) {
    throw "Cannot specify both -DevHome and -HomeDir."
}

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

$resolvedVersionName = $VersionName.Trim()
if ([string]::IsNullOrWhiteSpace($resolvedVersionName)) {
    throw "Invalid -VersionName: must not be empty."
}

$origJavaHome = $env:JAVA_HOME
$origGoToolchain = $env:GOTOOLCHAIN
$origCgo = $env:CGO_ENABLED

Push-Location $repoRoot
try {
    # -------------------------------------------------------------------------
    # 0. Inspect existing manifest.json (preserve other targets & read prev code)
    # -------------------------------------------------------------------------
    $manifestPath = Join-Path $resolvedUpdatesDir "manifest.json"
    $existingManifest = $null
    [long]$prevAndroidVersionCode = 0L

    if (Test-Path -LiteralPath $manifestPath -PathType Leaf) {
        try {
            $rawManifest = [System.IO.File]::ReadAllText($manifestPath, [System.Text.Encoding]::UTF8)
            if (-not [string]::IsNullOrWhiteSpace($rawManifest)) {
                $existingManifest = $rawManifest | ConvertFrom-Json
                if ($null -ne $existingManifest -and $null -ne $existingManifest.releases) {
                    foreach ($prop in $existingManifest.releases.PSObject.Properties) {
                        if ($prop.Name.Trim().ToLowerInvariant() -eq "android" -and $null -ne $prop.Value) {
                            $prevRaw = $prop.Value.version_code
                            $parsedPrev = 0L
                            if ($null -ne $prevRaw -and [long]::TryParse([string]$prevRaw, [ref]$parsedPrev) -and $parsedPrev -gt $prevAndroidVersionCode) {
                                $prevAndroidVersionCode = $parsedPrev
                            }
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
        if ($prevAndroidVersionCode -ge $candidateCode) {
            $candidateCode = $prevAndroidVersionCode + 1L
        }
        [long]$maxInt32 = [long][int]::MaxValue
        if ($candidateCode -gt $maxInt32) {
            $candidateCode = $maxInt32
        }
        $resolvedVersionCode = [int]$candidateCode
    }

    # -------------------------------------------------------------------------
    # 1. One-time Release Keystore Bootstrap & Signing Cert Fingerprint
    # -------------------------------------------------------------------------
    $defaultSigningDir = Join-Path $userHome ".skein\signing"
    $defaultKeystorePath = Join-Path $defaultSigningDir "android-release.jks"
    $defaultPropsPath = Join-Path $defaultSigningDir "android-release.properties"

    $storedProps = Read-JavaPropertiesFile -Path $defaultPropsPath

    $explicitKeystoreParam = $PSBoundParameters.ContainsKey("KeystorePath") -and -not [string]::IsNullOrWhiteSpace($KeystorePath)
    $explicitStorePassParam = $PSBoundParameters.ContainsKey("KeystorePassword") -and -not [string]::IsNullOrWhiteSpace($KeystorePassword)
    $explicitAliasParam = $PSBoundParameters.ContainsKey("KeyAlias") -and -not [string]::IsNullOrWhiteSpace($KeyAlias)
    $explicitKeyPassParam = $PSBoundParameters.ContainsKey("KeyPassword") -and -not [string]::IsNullOrWhiteSpace($KeyPassword)

    $storedStoreFileFull = ""
    if ($storedProps.ContainsKey("storeFile") -and -not [string]::IsNullOrWhiteSpace($storedProps["storeFile"])) {
        $storedStoreFileFull = Resolve-FullPath -PathValue $storedProps["storeFile"] -BaseDir $defaultSigningDir
    }

    $usingDefaultKeystoreLocation = $false
    if ($explicitKeystoreParam) {
        $resolvedKeystorePath = Resolve-FullPath -PathValue $KeystorePath
    } elseif (-not [string]::IsNullOrWhiteSpace($env:SKEIN_ANDROID_KEYSTORE_PATH)) {
        $resolvedKeystorePath = Resolve-FullPath -PathValue $env:SKEIN_ANDROID_KEYSTORE_PATH
    } elseif (-not [string]::IsNullOrWhiteSpace($storedStoreFileFull)) {
        $resolvedKeystorePath = $storedStoreFileFull
        if ($resolvedKeystorePath -ieq $defaultKeystorePath) {
            $usingDefaultKeystoreLocation = $true
        }
    } else {
        $resolvedKeystorePath = $defaultKeystorePath
        $usingDefaultKeystoreLocation = $true
    }

    $useStoredPropsCredentials = (-not $explicitKeystoreParam -and [string]::IsNullOrWhiteSpace($env:SKEIN_ANDROID_KEYSTORE_PATH)) -or
        (-not [string]::IsNullOrWhiteSpace($storedStoreFileFull) -and ($resolvedKeystorePath -ieq $storedStoreFileFull))

    if ($explicitAliasParam) {
        $resolvedKeyAlias = $KeyAlias.Trim()
    } elseif (-not [string]::IsNullOrWhiteSpace($env:SKEIN_ANDROID_KEY_ALIAS)) {
        $resolvedKeyAlias = $env:SKEIN_ANDROID_KEY_ALIAS.Trim()
    } elseif ($useStoredPropsCredentials -and $storedProps.ContainsKey("keyAlias") -and -not [string]::IsNullOrWhiteSpace($storedProps["keyAlias"])) {
        $resolvedKeyAlias = $storedProps["keyAlias"].Trim()
    } else {
        $resolvedKeyAlias = "skein-release"
    }

    if ($explicitStorePassParam) {
        $resolvedStorePassword = $KeystorePassword.Trim()
    } elseif (-not [string]::IsNullOrWhiteSpace($env:SKEIN_ANDROID_KEYSTORE_PASSWORD)) {
        $resolvedStorePassword = $env:SKEIN_ANDROID_KEYSTORE_PASSWORD.Trim()
    } elseif ($useStoredPropsCredentials -and $storedProps.ContainsKey("storePassword") -and -not [string]::IsNullOrWhiteSpace($storedProps["storePassword"])) {
        $resolvedStorePassword = $storedProps["storePassword"].Trim()
    } else {
        $resolvedStorePassword = ""
    }

    if ($explicitKeyPassParam) {
        $resolvedKeyPassword = $KeyPassword.Trim()
    } elseif (-not [string]::IsNullOrWhiteSpace($env:SKEIN_ANDROID_KEY_PASSWORD)) {
        $resolvedKeyPassword = $env:SKEIN_ANDROID_KEY_PASSWORD.Trim()
    } elseif ($useStoredPropsCredentials -and $storedProps.ContainsKey("keyPassword") -and -not [string]::IsNullOrWhiteSpace($storedProps["keyPassword"])) {
        $resolvedKeyPassword = $storedProps["keyPassword"].Trim()
    } else {
        $resolvedKeyPassword = ""
    }

    $keytoolExe = Resolve-KeytoolPath
    if (-not $keytoolExe) {
        throw @"
'keytool' was not found in PATH, JAVA_HOME\bin, or Android Studio JBR.
Install JDK 17+ and ensure 'keytool' is available in PATH or set JAVA_HOME.
"@
    }

    # Ensure Gradle can locate the same JDK if JAVA_HOME is not set.
    if ([string]::IsNullOrWhiteSpace($env:JAVA_HOME)) {
        $keytoolBinDir = Split-Path -Parent $keytoolExe
        $detectedJdkHome = Split-Path -Parent $keytoolBinDir
        $detectedJava = Join-Path $keytoolBinDir "java.exe"
        if (Test-Path -LiteralPath $detectedJava -PathType Leaf) {
            $env:JAVA_HOME = $detectedJdkHome
        }
    }

    if (-not (Test-Path -LiteralPath $resolvedKeystorePath -PathType Leaf)) {
        Write-Host "==> Bootstrapping local Android Release keystore at '$resolvedKeystorePath'..." -ForegroundColor Cyan
        $ksDir = Split-Path -Parent $resolvedKeystorePath
        New-Item -ItemType Directory -Force -Path $ksDir | Out-Null

        if ([string]::IsNullOrWhiteSpace($resolvedStorePassword)) {
            $resolvedStorePassword = New-RandomAlphanumericPassword -Length 24
        }
        if ([string]::IsNullOrWhiteSpace($resolvedKeyPassword)) {
            $resolvedKeyPassword = $resolvedStorePassword
        }

        $genArgs = @(
            "-J-Duser.language=en"
            "-J-Duser.country=US"
            "-genkeypair"
            "-v"
            "-keystore", $resolvedKeystorePath
            "-storetype", "PKCS12"
            "-keyalg", "RSA"
            "-keysize", "2048"
            "-validity", "10000"
            "-alias", $resolvedKeyAlias
            "-storepass", $resolvedStorePassword
            "-keypass", $resolvedKeyPassword
            "-dname", "CN=Skein Local Release, OU=Mobile, O=Skein, C=US"
        )
        $genRes = Invoke-NativeCaptured -FilePath $keytoolExe -Arguments $genArgs
        if ($genRes.ExitCode -ne 0 -or -not (Test-Path -LiteralPath $resolvedKeystorePath -PathType Leaf)) {
            throw "Failed to generate Android Release keystore with keytool (exit code $($genRes.ExitCode))."
        }

        Protect-SecretFileAcl -FilePath $resolvedKeystorePath

        if ($usingDefaultKeystoreLocation) {
            $propsLines = @(
                "# Local Android Release signing configuration (auto-generated by scripts/publish-mobile-update.ps1)"
                "storeFile=$(ConvertTo-JavaPropertiesValue -Value $resolvedKeystorePath)"
                "storePassword=$(ConvertTo-JavaPropertiesValue -Value $resolvedStorePassword)"
                "keyAlias=$(ConvertTo-JavaPropertiesValue -Value $resolvedKeyAlias)"
                "keyPassword=$(ConvertTo-JavaPropertiesValue -Value $resolvedKeyPassword)"
                ""
            )
            Write-Utf8NoBomAtomic -Path $defaultPropsPath -Content ($propsLines -join "`n")
            Protect-SecretFileAcl -FilePath $defaultPropsPath
            Write-Host "  [OK] Saved signing config to '$defaultPropsPath' (restricted ACL)" -ForegroundColor Green
        }
    } else {
        if ([string]::IsNullOrWhiteSpace($resolvedStorePassword)) {
            throw @"
Release keystore '$resolvedKeystorePath' exists, but no keystore password was provided.
Provide -KeystorePassword, set SKEIN_ANDROID_KEYSTORE_PASSWORD, or populate '$defaultPropsPath'.
"@
        }
        if ([string]::IsNullOrWhiteSpace($resolvedKeyPassword)) {
            $resolvedKeyPassword = $resolvedStorePassword
        }
    }

    Write-Host "==> Reading signing certificate SHA-256 fingerprint (alias='$resolvedKeyAlias')..." -ForegroundColor Cyan
    $listArgs = @(
        "-J-Duser.language=en"
        "-J-Duser.country=US"
        "-list"
        "-v"
        "-keystore", $resolvedKeystorePath
        "-alias", $resolvedKeyAlias
        "-storepass", $resolvedStorePassword
    )
    $listRes = Invoke-NativeCaptured -FilePath $keytoolExe -Arguments $listArgs
    if ($listRes.ExitCode -ne 0) {
        throw "Failed to inspect Release keystore '$resolvedKeystorePath' (alias '$resolvedKeyAlias', exit code $($listRes.ExitCode)). Verify keystore password and alias."
    }

    $certSha256 = ""
    foreach ($line in $listRes.Lines) {
        if ($line -match '(?i)SHA-?256\s*:\s*([0-9a-fA-F:\s-]+)') {
            $normalized = ($matches[1] -replace '[:\s-]', '').ToLowerInvariant()
            if ($normalized -match '^[0-9a-f]{64}$') {
                $certSha256 = $normalized
                break
            }
        }
    }
    if ([string]::IsNullOrWhiteSpace($certSha256)) {
        throw "Unable to extract SHA-256 certificate fingerprint from keytool output for alias '$resolvedKeyAlias'."
    }
    Write-Host "  [OK] Signing cert SHA-256: $($certSha256.Substring(0, 16))..." -ForegroundColor Green

    # -------------------------------------------------------------------------
    # 2. Go Core AAR (required for Release builds; refuse stub APK)
    # -------------------------------------------------------------------------
    if ($SkipGoCore -and (Test-Path -LiteralPath $aarPath -PathType Leaf)) {
        $existingAarMB = [math]::Round((Get-Item -LiteralPath $aarPath).Length / 1MB, 2)
        Write-Host "==> Skipping Go mobile SDK rebuild (-SkipGoCore); reusing '$aarPath' (${existingAarMB} MB)" -ForegroundColor Yellow
    } else {
        if ($SkipGoCore) {
            Write-Host "==> -SkipGoCore was specified, but '$aarPath' is missing; building Go mobile SDK..." -ForegroundColor Yellow
        }
        & (Join-Path $PSScriptRoot "build-mobile-sdk.ps1") -OutAAR $aarPath
        if ($LASTEXITCODE -ne 0) {
            throw "scripts/build-mobile-sdk.ps1 failed with exit code $LASTEXITCODE"
        }
    }
    if (-not (Test-Path -LiteralPath $aarPath -PathType Leaf)) {
        throw "Refusing to publish a Release APK without Go core AAR: '$aarPath' was not found."
    }

    # -------------------------------------------------------------------------
    # 3. Assemble Signed Release APK via Gradle
    # -------------------------------------------------------------------------
    Write-Host "==> Assembling signed Android Release APK (versionName=$resolvedVersionName, versionCode=$resolvedVersionCode)..." -ForegroundColor Cyan
    $gradleBat = Join-Path $mobileDir "gradlew.bat"
    if (-not (Test-Path -LiteralPath $gradleBat -PathType Leaf)) {
        throw "Gradle wrapper not found at '$gradleBat'."
    }

    $gradleArgs = @(
        ":androidApp:assembleRelease"
        "--no-daemon"
        "-Pskein.versionCode=$resolvedVersionCode"
        "-Pskein.versionName=$resolvedVersionName"
        "-Pskein.signing.storeFile=$resolvedKeystorePath"
        "-Pskein.signing.storePassword=$resolvedStorePassword"
        "-Pskein.signing.keyAlias=$resolvedKeyAlias"
        "-Pskein.signing.keyPassword=$resolvedKeyPassword"
    )

    Push-Location $mobileDir
    try {
        & ".\gradlew.bat" @gradleArgs
        if ($LASTEXITCODE -ne 0) {
            throw "Gradle :androidApp:assembleRelease failed with exit code $LASTEXITCODE"
        }
    } finally {
        Pop-Location
    }

    $apkReleaseDir = Join-Path $mobileDir "androidApp\build\outputs\apk\release"
    $builtApk = $null

    # Prefer AGP output-metadata.json (always updated by the latest assembleRelease run).
    $metadataPath = Join-Path $apkReleaseDir "output-metadata.json"
    if (Test-Path -LiteralPath $metadataPath -PathType Leaf) {
        try {
            $meta = Get-Content -LiteralPath $metadataPath -Raw | ConvertFrom-Json
            if ($null -ne $meta -and $null -ne $meta.elements -and $meta.elements.Count -gt 0) {
                $outputFileName = [string]$meta.elements[0].outputFile
                if (-not [string]::IsNullOrWhiteSpace($outputFileName)) {
                    $metaCandidate = Join-Path $apkReleaseDir $outputFileName
                    if (Test-Path -LiteralPath $metaCandidate -PathType Leaf) {
                        $builtApk = $metaCandidate
                    }
                }
            }
        } catch {
            # Fall back to explicit filename probing below.
        }
    }

    if (-not $builtApk) {
        foreach ($candidateName in @("app-release.apk", "androidApp-release.apk")) {
            $candidatePath = Join-Path $apkReleaseDir $candidateName
            if (Test-Path -LiteralPath $candidatePath -PathType Leaf) {
                $builtApk = $candidatePath
                break
            }
        }
    }

    if (-not $builtApk) {
        $unsignedApks = @(Get-ChildItem -LiteralPath $apkReleaseDir -Filter "*-unsigned.apk" -File -ErrorAction SilentlyContinue)
        if ($unsignedApks.Count -gt 0) {
            throw "Release build produced only an unsigned APK ('$($unsignedApks[0].FullName)'). Verify Release signing configuration."
        }
        throw "Signed Release APK was not found under '$apkReleaseDir'."
    }

    if ([System.IO.Path]::GetFileName($builtApk) -like "*-unsigned.apk") {
        throw "Refusing to publish unsigned Release APK '$builtApk'. Verify Release signing configuration."
    }

    # -------------------------------------------------------------------------
    # 4. Atomic Publish to <UpdatesDir> + Manifest + Prune Old APKs
    # -------------------------------------------------------------------------
    New-Item -ItemType Directory -Force -Path $resolvedUpdatesDir | Out-Null

    $apkItem = Get-Item -LiteralPath $builtApk
    [long]$apkSizeBytes = $apkItem.Length
    if ($apkSizeBytes -le 0L) {
        throw "Built Release APK '$builtApk' is empty."
    }
    $apkSha256 = (Get-FileHash -LiteralPath $builtApk -Algorithm SHA256).Hash.ToLowerInvariant()
    $shortSha12 = $apkSha256.Substring(0, 12)
    $gitCommit = Get-GitOutputOrEmpty -GitArgs @("rev-parse", "--short", "HEAD")

    $resolvedNotes = $Notes.Trim()
    if ([string]::IsNullOrWhiteSpace($resolvedNotes)) {
        $resolvedNotes = Get-GitOutputOrEmpty -GitArgs @("log", "-1", "--pretty=%s")
    }

    $builtAtUtc = [DateTimeOffset]::UtcNow.ToString("yyyy-MM-ddTHH:mm:ssZ")
    $safeVersionSegment = Sanitize-FileNameSegment -Segment $resolvedVersionName
    $publishedApkName = "skein-android-release-$safeVersionSegment-$resolvedVersionCode.apk"
    $publishedApkPath = Join-Path $resolvedUpdatesDir $publishedApkName
    $publishedApkTmp = "$publishedApkPath.tmp"
    $releaseId = "android-release-$resolvedVersionCode-$shortSha12"

    Write-Host "==> Publishing '$publishedApkName' atomically to '$resolvedUpdatesDir'..." -ForegroundColor Cyan
    Copy-Item -LiteralPath $builtApk -Destination $publishedApkTmp -Force
    Move-Item -LiteralPath $publishedApkTmp -Destination $publishedApkPath -Force

    # Build manifest preserving any other target entries (e.g. ios).
    $releasesMap = [ordered]@{}
    if ($null -ne $existingManifest -and $null -ne $existingManifest.releases) {
        foreach ($prop in $existingManifest.releases.PSObject.Properties) {
            if ($prop.Name.Trim().ToLowerInvariant() -ne "android") {
                $releasesMap[$prop.Name] = Normalize-PreservedJsonObject -Value $prop.Value
            }
        }
    }

    $androidRelease = [ordered]@{
        target              = "android"
        channel             = "release"
        release_id          = $releaseId
        version_name        = $resolvedVersionName
        version_code        = [long]$resolvedVersionCode
        min_android_sdk     = 26
        file_name           = $publishedApkName
        size_bytes          = $apkSizeBytes
        sha256              = $apkSha256
        signing_cert_sha256 = $certSha256
        git_commit          = $gitCommit
        built_at            = $builtAtUtc
        notes               = $resolvedNotes
        source              = "daemon"
    }
    $releasesMap["android"] = $androidRelease

    $manifestObj = [ordered]@{
        schema_version = 1
        updated_at     = $builtAtUtc
        releases       = $releasesMap
    }

    $manifestJson = ($manifestObj | ConvertTo-Json -Depth 10) + "`n"
    Write-Utf8NoBomAtomic -Path $manifestPath -Content $manifestJson

    # Prune old skein-android-release-*.apk files, keeping the 2 most recent (always retaining the newly published APK).
    $allAndroidApks = @(Get-ChildItem -LiteralPath $resolvedUpdatesDir -Filter "skein-android-release-*.apk" -File -ErrorAction SilentlyContinue)
    $orderedApks = @(
        $allAndroidApks | Sort-Object `
            @{ Expression = { $_.Name -ieq $publishedApkName }; Descending = $true }, `
            @{ Expression = { $_.LastWriteTimeUtc }; Descending = $true }, `
            @{ Expression = { $_.Name }; Descending = $true }
    )
    $prunedCount = 0
    if ($orderedApks.Count -gt 2) {
        foreach ($stale in ($orderedApks | Select-Object -Skip 2)) {
            try {
                Remove-Item -LiteralPath $stale.FullName -Force -ErrorAction Stop
                $prunedCount++
            } catch {
                Write-Warning "Could not remove old APK '$($stale.FullName)': $($_.Exception.Message)"
            }
        }
    }

    # -------------------------------------------------------------------------
    # 5. Instant Notify Running skeind (non-fatal)
    # -------------------------------------------------------------------------
    $notifyStatus = "skipped (-SkipNotify)"
    if (-not $SkipNotify) {
        $daemonEndpointFile = Join-Path $resolvedHome "daemon.json"
        if (-not (Test-Path -LiteralPath $daemonEndpointFile -PathType Leaf)) {
            $notifyStatus = "daemon not running (no daemon.json in '$resolvedHome'; skeind will pick up manifest on start)"
        } else {
            Write-Host "==> Notifying running skeind (home='$resolvedHome')..." -ForegroundColor Cyan
            $builtDaemonExe = Join-Path $repoRoot "build\debug\skeind.exe"
            $useBuiltDaemon = $false
            if (Test-Path -LiteralPath $builtDaemonExe -PathType Leaf) {
                $exeTime = (Get-Item -LiteralPath $builtDaemonExe).LastWriteTimeUtc
                $newerSource = Get-ChildItem -LiteralPath (Join-Path $repoRoot "cmd\skeind") -Filter "*.go" -File -ErrorAction SilentlyContinue |
                    Where-Object { $_.LastWriteTimeUtc -gt $exeTime } |
                    Select-Object -First 1
                if ($null -eq $newerSource) {
                    $useBuiltDaemon = $true
                }
            }

            $notifyResult = $null
            if ($useBuiltDaemon) {
                $notifyResult = Invoke-NativeCaptured -FilePath $builtDaemonExe -Arguments @("updates", "refresh", "-home", $resolvedHome)
            } elseif (Get-Command go -ErrorAction SilentlyContinue) {
                $env:GOTOOLCHAIN = "auto"
                $env:CGO_ENABLED = "0"
                $notifyResult = Invoke-NativeCaptured -FilePath (Get-Command go).Source -Arguments @("run", "./cmd/skeind", "updates", "refresh", "-home", $resolvedHome)
            } elseif (Test-Path -LiteralPath $builtDaemonExe -PathType Leaf) {
                $notifyResult = Invoke-NativeCaptured -FilePath $builtDaemonExe -Arguments @("updates", "refresh", "-home", $resolvedHome)
            } else {
                $notifyStatus = "warning: neither 'go' nor 'build\debug\skeind.exe' was found; daemon watcher will pick up manifest within 3s"
                Write-Warning $notifyStatus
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
    # 6. Summary Output
    # -------------------------------------------------------------------------
    $apkSizeMB = [math]::Round($apkSizeBytes / 1MB, 2)
    Write-Host ""
    Write-Host "============================================================" -ForegroundColor Green
    Write-Host " Android Release Update Published" -ForegroundColor Green
    Write-Host "============================================================" -ForegroundColor Green
    Write-Host "  Version         : $resolvedVersionName (versionCode=$resolvedVersionCode)"
    Write-Host "  Release ID      : $releaseId"
    Write-Host "  APK Path        : $publishedApkPath"
    Write-Host "  APK Size        : ${apkSizeMB} MB ($apkSizeBytes bytes)"
    Write-Host "  APK SHA-256     : $($apkSha256.Substring(0, 16))..."
    Write-Host "  Signing Cert    : $($certSha256.Substring(0, 16))..."
    Write-Host "  Manifest Path   : $manifestPath"
    if ($prunedCount -gt 0) {
        Write-Host "  Pruned Old APKs : $prunedCount"
    }
    Write-Host "  Daemon Notify   : $notifyStatus"
    Write-Host ""
    Write-Host "  First-time Release tip: If your Android device currently has a Debug build" -ForegroundColor Yellow
    Write-Host "  installed, uninstall it once before installing this signed Release APK" -ForegroundColor Yellow
    Write-Host "  (signing keys differ). All future Release updates install in-place." -ForegroundColor Yellow
    Write-Host "============================================================" -ForegroundColor Green
} finally {
    Pop-Location
    if ($null -ne $origJavaHome) { $env:JAVA_HOME = $origJavaHome } else { Remove-Item Env:\JAVA_HOME -ErrorAction SilentlyContinue }
    if ($null -ne $origGoToolchain) { $env:GOTOOLCHAIN = $origGoToolchain } else { Remove-Item Env:\GOTOOLCHAIN -ErrorAction SilentlyContinue }
    if ($null -ne $origCgo) { $env:CGO_ENABLED = $origCgo } else { Remove-Item Env:\CGO_ENABLED -ErrorAction SilentlyContinue }
}
