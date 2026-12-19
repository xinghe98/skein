# Skein LAN Release / OTA static HTML renderer (dot-sourced by scripts/publish-web-ota.ps1)

function Escape-SkeinOtaHtml {
    param([AllowNull()][string]$Text)
    if ($null -eq $Text) { return "" }
    return [System.Net.WebUtility]::HtmlEncode($Text)
}

function Get-SkeinOtaProp {
    param(
        $Object,
        [Parameter(Mandatory = $true)][string]$Name,
        $Default = $null
    )
    if ($null -eq $Object) { return $Default }
    if ($Object -is [System.Collections.IDictionary]) {
        if ($Object.Contains($Name)) {
            $val = $Object[$Name]
            if ($null -ne $val) { return $val }
        }
        return $Default
    }
    $prop = $Object.PSObject.Properties[$Name]
    if ($null -ne $prop -and $null -ne $prop.Value) {
        return $prop.Value
    }
    return $Default
}

function Format-SkeinOtaBytes {
    param([long]$Bytes)
    if ($Bytes -le 0L) { return "-" }
    if ($Bytes -ge 1GB) { return ("{0:N2} GiB" -f ($Bytes / 1GB)) }
    if ($Bytes -ge 1MB) { return ("{0:N2} MiB" -f ($Bytes / 1MB)) }
    if ($Bytes -ge 1KB) { return ("{0:N1} KiB" -f ($Bytes / 1KB)) }
    return "$Bytes B"
}

function Format-SkeinOtaLocalTime {
    param([AllowNull()][string]$IsoText)
    if ([string]::IsNullOrWhiteSpace($IsoText)) { return "-" }
    $dto = [DateTimeOffset]::MinValue
    if ([DateTimeOffset]::TryParse($IsoText, [ref]$dto)) {
        return $dto.ToLocalTime().ToString("yyyy-MM-dd HH:mm:ss zzz")
    }
    return $IsoText.Trim()
}

function Build-SkeinOtaIndexHtml {
    param(
        [Parameter(Mandatory = $true)]$ManifestObj,
        [Parameter(Mandatory = $true)][string]$BaseUrl
    )

    $updatedAtText = Format-SkeinOtaLocalTime ([string](Get-SkeinOtaProp $ManifestObj "updated_at" ""))
    $headlineVer = [string](Get-SkeinOtaProp $ManifestObj "latest_version" "")
    $headlineCommit = [string](Get-SkeinOtaProp $ManifestObj "latest_commit" "")
    $headlineNotes = [string](Get-SkeinOtaProp $ManifestObj "latest_notes" "")
    if ([string]::IsNullOrWhiteSpace($headlineVer)) { $headlineVer = "-" }
    if ([string]::IsNullOrWhiteSpace($headlineNotes)) { $headlineNotes = "常规构建更新" }

    $platforms = Get-SkeinOtaProp $ManifestObj "platforms"
    $android = Get-SkeinOtaProp $platforms "android"
    $winSetup = Get-SkeinOtaProp $platforms "windows-setup-amd64"
    $winZip = Get-SkeinOtaProp $platforms "desktop-windows-amd64"
    $macDmgArm = Get-SkeinOtaProp $platforms "macos-dmg-arm64"
    $macDmgX64 = Get-SkeinOtaProp $platforms "macos-dmg-amd64"
    $macArm = Get-SkeinOtaProp $platforms "desktop-darwin-arm64"
    $macX64 = Get-SkeinOtaProp $platforms "desktop-darwin-amd64"
    $linuxX64 = Get-SkeinOtaProp $platforms "desktop-linux-amd64"
    $ios = Get-SkeinOtaProp $platforms "ios"

    # Build lightweight JSON map for client-side OS auto-detection recommendation banner.
    $recommendMap = [ordered]@{}
    if ($null -ne $android) {
        $recommendMap["android"] = [ordered]@{
            title    = "Android 客户端"
            subtitle = ("v{0} · APK 正式签名包 · {1}" -f (Get-SkeinOtaProp $android "version_name" ""), (Format-SkeinOtaBytes ([long](Get-SkeinOtaProp $android "size_bytes" 0L))))
            label    = "下载并安装 Android APK"
            href     = [string](Get-SkeinOtaProp $android "rel_path" "")
            download = [string](Get-SkeinOtaProp $android "file_name" "")
            external = $false
        }
    }
    if ($null -ne $winSetup) {
        $recommendMap["windows"] = [ordered]@{
            title    = "Windows (x64) 客户端"
            subtitle = ("v{0} · NSIS 安装程序（含 skein + skeind） · {1}" -f (Get-SkeinOtaProp $winSetup "version_name" ""), (Format-SkeinOtaBytes ([long](Get-SkeinOtaProp $winSetup "size_bytes" 0L))))
            label    = "下载 Windows 安装程序 (.exe)"
            href     = [string](Get-SkeinOtaProp $winSetup "rel_path" "")
            download = [string](Get-SkeinOtaProp $winSetup "file_name" "")
            external = $false
        }
    } elseif ($null -ne $winZip) {
        $recommendMap["windows"] = [ordered]@{
            title    = "Windows (x64) 客户端"
            subtitle = ("v{0} · 便携压缩包 (.zip) · {1}" -f (Get-SkeinOtaProp $winZip "version_name" ""), (Format-SkeinOtaBytes ([long](Get-SkeinOtaProp $winZip "size_bytes" 0L))))
            label    = "下载 Windows 便携包 (.zip)"
            href     = [string](Get-SkeinOtaProp $winZip "rel_path" "")
            download = [string](Get-SkeinOtaProp $winZip "file_name" "")
            external = $false
        }
    }
    if ($null -ne $macDmgArm) {
        $recommendMap["macos"] = [ordered]@{
            title    = "macOS 客户端"
            subtitle = ("v{0} · Apple Silicon (arm64) 拖放安装镜像 · {1}" -f (Get-SkeinOtaProp $macDmgArm "version_name" ""), (Format-SkeinOtaBytes ([long](Get-SkeinOtaProp $macDmgArm "size_bytes" 0L))))
            label    = "下载 macOS 安装镜像 (.dmg)"
            href     = [string](Get-SkeinOtaProp $macDmgArm "rel_path" "")
            download = [string](Get-SkeinOtaProp $macDmgArm "file_name" "")
            external = $false
        }
    } elseif ($null -ne $macDmgX64) {
        $recommendMap["macos"] = [ordered]@{
            title    = "macOS 客户端"
            subtitle = ("v{0} · Intel (amd64) 拖放安装镜像 · {1}" -f (Get-SkeinOtaProp $macDmgX64 "version_name" ""), (Format-SkeinOtaBytes ([long](Get-SkeinOtaProp $macDmgX64 "size_bytes" 0L))))
            label    = "下载 macOS Intel 镜像 (.dmg)"
            href     = [string](Get-SkeinOtaProp $macDmgX64 "rel_path" "")
            download = [string](Get-SkeinOtaProp $macDmgX64 "file_name" "")
            external = $false
        }
    } elseif ($null -ne $macArm) {
        $recommendMap["macos"] = [ordered]@{
            title    = "macOS 客户端"
            subtitle = ("v{0} · Apple Silicon (arm64) · {1}" -f (Get-SkeinOtaProp $macArm "version_name" ""), (Format-SkeinOtaBytes ([long](Get-SkeinOtaProp $macArm "size_bytes" 0L))))
            label    = "下载 macOS Apple Silicon (.tar.gz)"
            href     = [string](Get-SkeinOtaProp $macArm "rel_path" "")
            download = [string](Get-SkeinOtaProp $macArm "file_name" "")
            external = $false
        }
    } elseif ($null -ne $macX64) {
        $recommendMap["macos"] = [ordered]@{
            title    = "macOS 客户端"
            subtitle = ("v{0} · Intel (amd64) · {1}" -f (Get-SkeinOtaProp $macX64 "version_name" ""), (Format-SkeinOtaBytes ([long](Get-SkeinOtaProp $macX64 "size_bytes" 0L))))
            label    = "下载 macOS Intel (.tar.gz)"
            href     = [string](Get-SkeinOtaProp $macX64 "rel_path" "")
            download = [string](Get-SkeinOtaProp $macX64 "file_name" "")
            external = $false
        }
    }
    if ($null -ne $ios) {
        $iosExt = [string](Get-SkeinOtaProp $ios "external_url" "")
        $iosRel = [string](Get-SkeinOtaProp $ios "rel_path" "")
        $iosHref = if (-not [string]::IsNullOrWhiteSpace($iosExt)) { $iosExt } else { $iosRel }
        if (-not [string]::IsNullOrWhiteSpace($iosHref)) {
            $recommendMap["ios"] = [ordered]@{
                title    = "iOS 客户端"
                subtitle = ("v{0} · iOS 分发包" -f (Get-SkeinOtaProp $ios "version_name" ""))
                label    = if (-not [string]::IsNullOrWhiteSpace($iosExt)) { "前往安装 iOS 版" } else { "下载 iOS 安装包 (.ipa)" }
                href     = $iosHref
                download = [string](Get-SkeinOtaProp $ios "file_name" "")
                external = (-not [string]::IsNullOrWhiteSpace($iosExt))
            }
        }
    }
    if ($null -ne $linuxX64) {
        $recommendMap["linux"] = [ordered]@{
            title    = "Linux (x64) 客户端"
            subtitle = ("v{0} · 静态二进制包 (.tar.gz) · {1}" -f (Get-SkeinOtaProp $linuxX64 "version_name" ""), (Format-SkeinOtaBytes ([long](Get-SkeinOtaProp $linuxX64 "size_bytes" 0L))))
            label    = "下载 Linux x64 (.tar.gz)"
            href     = [string](Get-SkeinOtaProp $linuxX64 "rel_path" "")
            download = [string](Get-SkeinOtaProp $linuxX64 "file_name" "")
            external = $false
        }
    }
    $recommendJson = ($recommendMap | ConvertTo-Json -Depth 5 -Compress) -replace '</', '<\/'

    # Helper to render a SHA-256 copy row
    function Render-ShaBlock([string]$Sha, [string]$Label = "SHA-256") {
        if ([string]::IsNullOrWhiteSpace($Sha)) { return "" }
        $escSha = Escape-SkeinOtaHtml $Sha
        $shortSha = if ($Sha.Length -gt 20) { $Sha.Substring(0, 12) + "…" + $Sha.Substring($Sha.Length - 8) } else { $Sha }
        $escShort = Escape-SkeinOtaHtml $shortSha
        return @"
        <div class="meta-row">
          <span class="meta-k">$(Escape-SkeinOtaHtml $Label)</span>
          <button type="button" class="sha-chip" data-copy="$escSha" title="$escSha" onclick="copyData(this)">
            <code>$escShort</code>
            <span class="copy-hint">复制</span>
          </button>
        </div>
"@
    }

    # --- Platform Card 1: Android ---
    if ($null -ne $android) {
        $aVer = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $android "version_name" ""))
        $aCode = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $android "version_code" ""))
        $aSize = Escape-SkeinOtaHtml (Format-SkeinOtaBytes ([long](Get-SkeinOtaProp $android "size_bytes" 0L)))
        $aRel = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $android "rel_path" ""))
        $aFile = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $android "file_name" ""))
        $aSha = [string](Get-SkeinOtaProp $android "sha256" "")
        $aCert = [string](Get-SkeinOtaProp $android "signing_cert_sha256" "")
        $aMinSdk = [int](Get-SkeinOtaProp $android "min_android_sdk" 26)
        $aTime = Escape-SkeinOtaHtml (Format-SkeinOtaLocalTime ([string](Get-SkeinOtaProp $android "built_at" "")))
        $aCertHtml = if (-not [string]::IsNullOrWhiteSpace($aCert)) { Render-ShaBlock $aCert "签名指纹" } else { "" }
        $androidCardBody = @"
        <div class="plat-ver">v$aVer <span class="pill-sub">#$aCode · $aSize</span></div>
        <div class="plat-desc">Android 8.0+ (API $aMinSdk) · 正式签名 APK，可直接覆盖安装。</div>
        <div class="btn-row">
          <a class="btn-primary" href="$aRel" download="$aFile">下载 APK</a>
          <a class="btn-secondary" href="latest.apk" download="skein-latest.apk">固定直链</a>
        </div>
        <div class="meta-list">
          <div class="meta-row"><span class="meta-k">构建时间</span><span class="meta-v">$aTime</span></div>
$(Render-ShaBlock $aSha)
$aCertHtml
        </div>
"@
    } else {
        $androidCardBody = @"
        <div class="plat-empty">暂未发布 Android 构建产物。运行 <code>publish-all-updates.ps1</code> 后自动同步至此。</div>
"@
    }

    # --- Platform Card 2: Windows ---
    if ($null -ne $winSetup -or $null -ne $winZip) {
        $wPrimary = if ($null -ne $winSetup) { $winSetup } else { $winZip }
        $wVer = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $wPrimary "version_name" ""))
        $wTime = Escape-SkeinOtaHtml (Format-SkeinOtaLocalTime ([string](Get-SkeinOtaProp $wPrimary "built_at" "")))
        $wButtons = New-Object System.Collections.Generic.List[string]
        $wMeta = New-Object System.Collections.Generic.List[string]
        $wMeta.Add("          <div class=`"meta-row`"><span class=`"meta-k`">构建时间</span><span class=`"meta-v`">$wTime</span></div>")
        if ($null -ne $winSetup) {
            $wsRel = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $winSetup "rel_path" ""))
            $wsFile = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $winSetup "file_name" ""))
            $wsSize = Escape-SkeinOtaHtml (Format-SkeinOtaBytes ([long](Get-SkeinOtaProp $winSetup "size_bytes" 0L)))
            $wsSha = [string](Get-SkeinOtaProp $winSetup "sha256" "")
            $wButtons.Add("          <a class=`"btn-primary`" href=`"$wsRel`" download=`"$wsFile`">下载安装程序 (.exe · $wsSize)</a>")
            $wMeta.Add((Render-ShaBlock $wsSha "EXE SHA"))
        }
        if ($null -ne $winZip) {
            $wzRel = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $winZip "rel_path" ""))
            $wzFile = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $winZip "file_name" ""))
            $wzSize = Escape-SkeinOtaHtml (Format-SkeinOtaBytes ([long](Get-SkeinOtaProp $winZip "size_bytes" 0L)))
            $wzSha = [string](Get-SkeinOtaProp $winZip "sha256" "")
            $btnClass = if ($null -ne $winSetup) { "btn-secondary" } else { "btn-primary" }
            $wButtons.Add("          <a class=`"$btnClass`" href=`"$wzRel`" download=`"$wzFile`">便携包 (.zip · $wzSize)</a>")
            $wMeta.Add((Render-ShaBlock $wzSha "ZIP SHA"))
        }
        $windowsCardBody = @"
        <div class="plat-ver">v$wVer <span class="pill-sub">Windows x64</span></div>
        <div class="plat-desc">首次安装推荐下载 NSIS 安装程序 (.exe)；已安装客户端也可在应用内一键自更新。</div>
        <div class="btn-row">
$($wButtons -join "`n")
        </div>
        <div class="meta-list">
$($wMeta -join "`n")
        </div>
"@
    } else {
        $windowsCardBody = @"
        <div class="plat-empty">暂未发布 Windows 构建产物。</div>
"@
    }

    # --- Platform Card 3: macOS ---
    $hasMacDmg = ($null -ne $macDmgArm) -or ($null -ne $macDmgX64)
    $macBadgeText = if ($hasMacDmg) { "DMG 安装镜像" } else { "TAR.GZ" }
    if ($hasMacDmg -or $null -ne $macArm -or $null -ne $macX64) {
        $mPrimary = if ($null -ne $macDmgArm) { $macDmgArm } elseif ($null -ne $macDmgX64) { $macDmgX64 } elseif ($null -ne $macArm) { $macArm } else { $macX64 }
        $mVer = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $mPrimary "version_name" ""))
        $mTime = Escape-SkeinOtaHtml (Format-SkeinOtaLocalTime ([string](Get-SkeinOtaProp $mPrimary "built_at" "")))
        $mButtons = New-Object System.Collections.Generic.List[string]
        $mMeta = New-Object System.Collections.Generic.List[string]
        $mMeta.Add("          <div class=`"meta-row`"><span class=`"meta-k`">构建时间</span><span class=`"meta-v`">$mTime</span></div>")

        if ($null -ne $macDmgArm) {
            $mdaRel = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $macDmgArm "rel_path" ""))
            $mdaFile = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $macDmgArm "file_name" ""))
            $mdaSize = Escape-SkeinOtaHtml (Format-SkeinOtaBytes ([long](Get-SkeinOtaProp $macDmgArm "size_bytes" 0L)))
            $mdaSha = [string](Get-SkeinOtaProp $macDmgArm "sha256" "")
            $mButtons.Add("          <a class=`"btn-primary`" href=`"$mdaRel`" download=`"$mdaFile`">Apple Silicon (.dmg · $mdaSize)</a>")
            $mMeta.Add((Render-ShaBlock $mdaSha "DMG SHA"))
        }
        if ($null -ne $macDmgX64) {
            $mdxRel = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $macDmgX64 "rel_path" ""))
            $mdxFile = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $macDmgX64 "file_name" ""))
            $mdxSize = Escape-SkeinOtaHtml (Format-SkeinOtaBytes ([long](Get-SkeinOtaProp $macDmgX64 "size_bytes" 0L)))
            $mdxSha = [string](Get-SkeinOtaProp $macDmgX64 "sha256" "")
            $btnClass = if ($null -ne $macDmgArm) { "btn-secondary" } else { "btn-primary" }
            $mButtons.Add("          <a class=`"$btnClass`" href=`"$mdxRel`" download=`"$mdxFile`">Intel x64 (.dmg · $mdxSize)</a>")
            $mMeta.Add((Render-ShaBlock $mdxSha "Intel DMG"))
        }
        if ($null -ne $macArm) {
            $maRel = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $macArm "rel_path" ""))
            $maFile = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $macArm "file_name" ""))
            $maSize = Escape-SkeinOtaHtml (Format-SkeinOtaBytes ([long](Get-SkeinOtaProp $macArm "size_bytes" 0L)))
            $maSha = [string](Get-SkeinOtaProp $macArm "sha256" "")
            $btnClass = if ($hasMacDmg) { "btn-secondary" } else { "btn-primary" }
            $btnText = if ($hasMacDmg) { "命令行包 (.tar.gz · $maSize)" } else { "Apple Silicon (.tar.gz · $maSize)" }
            $mButtons.Add("          <a class=`"$btnClass`" href=`"$maRel`" download=`"$maFile`">$btnText</a>")
            if (-not $hasMacDmg) { $mMeta.Add((Render-ShaBlock $maSha "ARM64 SHA")) }
        }
        if ($null -ne $macX64) {
            $mxRel = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $macX64 "rel_path" ""))
            $mxFile = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $macX64 "file_name" ""))
            $mxSize = Escape-SkeinOtaHtml (Format-SkeinOtaBytes ([long](Get-SkeinOtaProp $macX64 "size_bytes" 0L)))
            $mxSha = [string](Get-SkeinOtaProp $macX64 "sha256" "")
            $btnClass = if ($hasMacDmg -or $null -ne $macArm) { "btn-secondary" } else { "btn-primary" }
            $mButtons.Add("          <a class=`"$btnClass`" href=`"$mxRel`" download=`"$mxFile`">Intel (.tar.gz · $mxSize)</a>")
            if (-not $hasMacDmg) { $mMeta.Add((Render-ShaBlock $mxSha "AMD64 SHA")) }
        }

        $macDescHtml = if ($hasMacDmg) {
            "双击打开 <code>.dmg</code> 后，将 <code>skein.app</code> 拖入 <code>Applications</code> 即可安装（内置 <code>skeind</code> 与原生图标）。因局域网自编译包无 Apple 付费公证，若首次打开提示「已损坏，移到废纸篓」，在终端执行下方命令清除下载隔离标记即可："
        } else {
            "内含 <code>skein</code> 与 <code>skeind</code> 静态二进制压缩包。"
        }
        $macUnblockBox = if ($hasMacDmg) {
            $macXattrCmd = "xattr -cr /Applications/skein.app"
            @"
        <div class="cmd-box">
          <code>$macXattrCmd</code>
          <button type="button" class="btn-xs" data-copy="$macXattrCmd" onclick="copyData(this)">复制</button>
        </div>
"@
        } else { "" }

        $macosCardBody = @"
        <div class="plat-ver">v$mVer <span class="pill-sub">macOS 13.0+</span></div>
        <div class="plat-desc">$macDescHtml</div>
        <div class="btn-row">
$($mButtons -join "`n")
        </div>
$macUnblockBox
        <div class="meta-list">
$($mMeta -join "`n")
        </div>
"@
    } else {
        $macosCardBody = @"
        <div class="plat-empty">暂未发布 macOS 构建产物。</div>
"@
    }

    # --- Platform Card 4: iOS ---
    if ($null -ne $ios) {
        $iVer = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $ios "version_name" ""))
        $iTime = Escape-SkeinOtaHtml (Format-SkeinOtaLocalTime ([string](Get-SkeinOtaProp $ios "built_at" "")))
        $iExt = [string](Get-SkeinOtaProp $ios "external_url" "")
        $iRel = [string](Get-SkeinOtaProp $ios "rel_path" "")
        $iFile = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $ios "file_name" ""))
        $iSize = Format-SkeinOtaBytes ([long](Get-SkeinOtaProp $ios "size_bytes" 0L))
        $iSha = [string](Get-SkeinOtaProp $ios "sha256" "")
        $iNotes = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $ios "notes" ""))

        if (-not [string]::IsNullOrWhiteSpace($iExt)) {
            $iEscExt = Escape-SkeinOtaHtml $iExt
            $iBtnLabel = if ($iExt -like "itms-services://*") { "Safari 直接安装 iOS 版" } elseif ($iExt -like "*testflight*") { "打开 TestFlight 安装" } else { "打开 iOS 安装链接" }
            $iosActionHtml = "          <a class=`"btn-primary`" href=`"$iEscExt`" target=`"_blank`" rel=`"noopener`">$iBtnLabel</a>"
            $iosSub = "外链 / TestFlight / OTA"
        } else {
            $iEscRel = Escape-SkeinOtaHtml $iRel
            $iosActionHtml = "          <a class=`"btn-primary`" href=`"$iEscRel`" download=`"$iFile`">下载 iOS IPA ($iSize)</a>"
            $iosSub = "IPA 侧载包"
        }
        $iosNoteHtml = if (-not [string]::IsNullOrWhiteSpace($iNotes)) { "<div class=`"plat-desc`">$iNotes</div>" } else { "<div class=`"plat-desc`">支持 TestFlight、AltStore / SideStore 或自签 OTA 安装。</div>" }
        $iosCardBody = @"
        <div class="plat-ver">v$iVer <span class="pill-sub">$iosSub</span></div>
        $iosNoteHtml
        <div class="btn-row">
$iosActionHtml
        </div>
        <div class="meta-list">
          <div class="meta-row"><span class="meta-k">更新时间</span><span class="meta-v">$iTime</span></div>
$(Render-ShaBlock $iSha)
        </div>
"@
    } else {
        $iosCardBody = @"
        <div class="plat-ver">待配置 <span class="pill-sub">TestFlight / IPA / OTA</span></div>
        <div class="plat-desc">iOS 需在 macOS / Xcode 签名构建。可在发布时通过 <code>-IosUrl</code> 挂载 TestFlight、<code>itms-services://</code> 或 IPA 链接，或直接传入 <code>-IosIpaPath</code> 托管。</div>
        <div class="cmd-box">
          <code>.\scripts\publish-web-ota.ps1 -RemoteTarget lcg@192.168.31.9 -IosUrl &lt;link&gt;</code>
        </div>
"@
    }

    # --- Platform Card 5: Linux ---
    if ($null -ne $linuxX64) {
        $lVer = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $linuxX64 "version_name" ""))
        $lSize = Escape-SkeinOtaHtml (Format-SkeinOtaBytes ([long](Get-SkeinOtaProp $linuxX64 "size_bytes" 0L)))
        $lRel = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $linuxX64 "rel_path" ""))
        $lFile = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $linuxX64 "file_name" ""))
        $lSha = [string](Get-SkeinOtaProp $linuxX64 "sha256" "")
        $lTime = Escape-SkeinOtaHtml (Format-SkeinOtaLocalTime ([string](Get-SkeinOtaProp $linuxX64 "built_at" "")))
        $linuxCardBody = @"
        <div class="plat-ver">v$lVer <span class="pill-sub">Linux x64 · $lSize</span></div>
        <div class="plat-desc">静态零 CGO 二进制压缩包，内含 <code>skein</code> 桌面端与 <code>skeind</code> 守护进程。</div>
        <div class="btn-row">
          <a class="btn-primary" href="$lRel" download="$lFile">下载 Linux x64 (.tar.gz)</a>
          <a class="btn-secondary" href="latest-linux-amd64.tar.gz" download="skein-linux-amd64-latest.tar.gz">固定直链</a>
        </div>
        <div class="meta-list">
          <div class="meta-row"><span class="meta-k">构建时间</span><span class="meta-v">$lTime</span></div>
$(Render-ShaBlock $lSha)
        </div>
"@
    } else {
        $linuxCardBody = @"
        <div class="plat-empty">暂未发布 Linux 构建产物。</div>
"@
    }

    # --- History List ---
    $historyItems = @(Get-SkeinOtaProp $ManifestObj "history" @())
    $histRows = New-Object System.Collections.Generic.List[string]
    $targetDisplayNames = @{
        "android"               = "Android APK"
        "windows-setup-amd64"   = "Win 安装包"
        "desktop-windows-amd64" = "Win 便携包"
        "macos-dmg-arm64"       = "macOS ARM64 DMG"
        "macos-dmg-amd64"       = "macOS Intel DMG"
        "desktop-darwin-arm64"  = "macOS ARM64 压缩包"
        "desktop-darwin-amd64"  = "macOS Intel 压缩包"
        "desktop-linux-amd64"   = "Linux x64"
        "ios"                   = "iOS"
    }
    $targetOrder = @("android", "windows-setup-amd64", "desktop-windows-amd64", "macos-dmg-arm64", "macos-dmg-amd64", "desktop-darwin-arm64", "desktop-darwin-amd64", "ios", "desktop-linux-amd64")

    foreach ($h in $historyItems) {
        if ($null -eq $h) { continue }
        $hVer = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $h "version_name" ""))
        $hCommit = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $h "git_commit" ""))
        $hTime = Escape-SkeinOtaHtml (Format-SkeinOtaLocalTime ([string](Get-SkeinOtaProp $h "published_at" "")))
        $hNotes = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $h "notes" ""))
        $hFiles = Get-SkeinOtaProp $h "files"

        $linkChips = New-Object System.Collections.Generic.List[string]
        if ($null -ne $hFiles) {
            foreach ($tk in $targetOrder) {
                $entry = Get-SkeinOtaProp $hFiles $tk
                if ($null -eq $entry) { continue }
                $label = if ($targetDisplayNames.ContainsKey($tk)) { $targetDisplayNames[$tk] } else { $tk }
                $extUrl = [string](Get-SkeinOtaProp $entry "external_url" "")
                $relPath = [string](Get-SkeinOtaProp $entry "rel_path" "")
                $fileName = Escape-SkeinOtaHtml ([string](Get-SkeinOtaProp $entry "file_name" ""))
                $sizeText = Format-SkeinOtaBytes ([long](Get-SkeinOtaProp $entry "size_bytes" 0L))
                if (-not [string]::IsNullOrWhiteSpace($extUrl)) {
                    $escHref = Escape-SkeinOtaHtml $extUrl
                    $linkChips.Add("            <a class=`"hist-chip`" href=`"$escHref`" target=`"_blank`" rel=`"noopener`">$label</a>")
                } elseif (-not [string]::IsNullOrWhiteSpace($relPath)) {
                    $escHref = Escape-SkeinOtaHtml $relPath
                    $linkChips.Add("            <a class=`"hist-chip`" href=`"$escHref`" download=`"$fileName`">$label <span class=`"chip-sz`">$sizeText</span></a>")
                }
            }
        }
        $commitTag = if (-not [string]::IsNullOrWhiteSpace($hCommit)) { " · <code>$hCommit</code>" } else { "" }
        $noteHtmlRow = if (-not [string]::IsNullOrWhiteSpace($hNotes)) { "          <div class=`"hist-note`">$hNotes</div>" } else { "" }

        $histRows.Add(@"
        <li class="hist-item">
          <div class="hist-head">
            <div class="hist-title"><strong>v$hVer</strong> <span class="muted">$hTime$commitTag</span></div>
          </div>
$noteHtmlRow
          <div class="hist-chips">
$($linkChips -join "`n")
          </div>
        </li>
"@)
    }

    $histSectionHtml = if ($histRows.Count -gt 0) {
        @"
      <ul class="hist-list">
$($histRows -join "`n")
      </ul>
"@
    } else {
        "      <div class=`"plat-empty`">暂无历史版本记录。</div>"
    }

    $commitBadge = if (-not [string]::IsNullOrWhiteSpace($headlineCommit)) {
        "<span class=`"tag tag-mono`">$(Escape-SkeinOtaHtml $headlineCommit)</span>"
    } else { "" }

    return @"
<!DOCTYPE html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width,initial-scale=1">
  <meta http-equiv="Cache-Control" content="no-cache, no-store, must-revalidate">
  <title>Skein · 内网全端发布站</title>
  <style>
    :root {
      --bg: #f7f8fa;
      --surface: #ffffff;
      --surface-inset: #eef0f3;
      --surface-hover: #f3f4f6;
      --border: #e5e7eb;
      --border-strong: #d1d5db;
      --ink: #18181b;
      --muted: #62626a;
      --accent: #4338ca;
      --accent-soft: rgba(67, 56, 202, 0.10);
      --primary-bg: #18181b;
      --primary-hover: #27272a;
      --primary-text: #ffffff;
      --ok: #166534;
      --ok-soft: rgba(22, 101, 52, 0.10);
      --shadow: 0 1px 2px rgba(0, 0, 0, 0.04), 0 8px 24px rgba(0, 0, 0, 0.04);
      --radius-card: 14px;
      --radius-btn: 10px;
      --mono: ui-monospace, SFMono-Regular, "Cascadia Mono", Consolas, Menlo, monospace;
      --sans: -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Microsoft YaHei", Roboto, sans-serif;
    }
    @media (prefers-color-scheme: dark) {
      :root:not([data-theme="light"]) {
        --bg: #111113;
        --surface: #1c1c1f;
        --surface-inset: #161618;
        --surface-hover: #27272a;
        --border: #27272a;
        --border-strong: #3f3f46;
        --ink: #e8e8ea;
        --muted: #a9a9ae;
        --accent: #939dff;
        --accent-soft: rgba(147, 157, 255, 0.14);
        --primary-bg: #e8e8ea;
        --primary-hover: #ffffff;
        --primary-text: #09090b;
        --ok: #4ade80;
        --ok-soft: rgba(74, 222, 128, 0.12);
        --shadow: 0 1px 2px rgba(0, 0, 0, 0.25), 0 12px 28px rgba(0, 0, 0, 0.28);
      }
    }
    :root[data-theme="dark"] {
      --bg: #111113;
      --surface: #1c1c1f;
      --surface-inset: #161618;
      --surface-hover: #27272a;
      --border: #27272a;
      --border-strong: #3f3f46;
      --ink: #e8e8ea;
      --muted: #a9a9ae;
      --accent: #939dff;
      --accent-soft: rgba(147, 157, 255, 0.14);
      --primary-bg: #e8e8ea;
      --primary-hover: #ffffff;
      --primary-text: #09090b;
      --ok: #4ade80;
      --ok-soft: rgba(74, 222, 128, 0.12);
      --shadow: 0 1px 2px rgba(0, 0, 0, 0.25), 0 12px 28px rgba(0, 0, 0, 0.28);
    }
    * { box-sizing: border-box; }
    body {
      margin: 0;
      padding: 24px 16px 56px;
      font-family: var(--sans);
      background: var(--bg);
      color: var(--ink);
      line-height: 1.5;
      -webkit-font-smoothing: antialiased;
    }
    .wrap { max-width: 960px; margin: 0 auto; }
    .topbar {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 12px;
      margin-bottom: 18px;
    }
    .brand { display: flex; align-items: center; gap: 11px; }
    .brand-mark {
      width: 34px; height: 34px; border-radius: 9px;
      background: var(--primary-bg); color: var(--primary-text);
      display: grid; place-items: center; flex: none;
    }
    .brand h1 { margin: 0; font-size: 20px; font-weight: 700; letter-spacing: -0.02em; }
    .brand-sub { font-size: 12px; color: var(--muted); }
    .theme-btn {
      padding: 7px 12px; border-radius: 999px; border: 1px solid var(--border);
      background: var(--surface); color: var(--ink); font-size: 12px; font-weight: 500;
      cursor: pointer; transition: background 0.14s ease, border-color 0.14s ease;
    }
    .theme-btn:hover { background: var(--surface-hover); border-color: var(--border-strong); }

    .card {
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-card);
      padding: 20px;
      box-shadow: var(--shadow);
    }
    .hero { margin-bottom: 16px; }
    .hero-top { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin-bottom: 10px; }
    .tag {
      display: inline-flex; align-items: center; gap: 6px;
      padding: 3px 10px; border-radius: 999px; font-size: 12px; font-weight: 600;
      background: var(--accent-soft); color: var(--accent);
    }
    .tag-ok { background: var(--ok-soft); color: var(--ok); }
    .tag-mono { font-family: var(--mono); background: var(--surface-inset); color: var(--muted); font-weight: 500; }
    .hero-title { margin: 0 0 6px; font-size: 26px; font-weight: 700; letter-spacing: -0.025em; }
    .muted { color: var(--muted); font-size: 13px; }
    .note-box {
      margin-top: 12px; padding: 12px 14px; border-radius: 10px;
      background: var(--surface-inset); font-size: 13.5px; line-height: 1.55;
      white-space: pre-wrap; word-break: break-word;
    }
    .rec-banner {
      display: none;
      margin-top: 16px;
      padding: 14px 16px;
      border-radius: 12px;
      border: 1px solid var(--accent);
      background: var(--accent-soft);
      align-items: center;
      justify-content: space-between;
      gap: 14px;
      flex-wrap: wrap;
    }
    .rec-banner.show { display: flex; }
    .rec-kicker { font-size: 11px; font-weight: 700; letter-spacing: 0.04em; text-transform: uppercase; color: var(--accent); }
    .rec-title { font-size: 16px; font-weight: 700; margin: 2px 0; }
    .rec-sub { font-size: 12.5px; color: var(--muted); }

    .section-title {
      margin: 22px 0 12px;
      font-size: 14px;
      font-weight: 600;
      color: var(--muted);
      letter-spacing: 0.01em;
    }
    .grid {
      display: grid;
      grid-template-columns: repeat(2, minmax(0, 1fr));
      gap: 14px;
    }
    @media (max-width: 720px) {
      .grid { grid-template-columns: 1fr; }
    }
    .plat-card { display: flex; flex-direction: column; gap: 10px; }
    .plat-card.is-current { border-color: var(--accent); }
    .plat-head { display: flex; align-items: center; justify-content: space-between; gap: 10px; }
    .plat-name { display: flex; align-items: center; gap: 9px; font-size: 16px; font-weight: 700; }
    .plat-icon {
      width: 30px; height: 30px; border-radius: 8px;
      background: var(--surface-inset); color: var(--ink);
      display: grid; place-items: center; flex: none;
    }
    .plat-ver { font-size: 18px; font-weight: 700; letter-spacing: -0.015em; }
    .pill-sub { font-size: 12px; font-weight: 500; color: var(--muted); margin-left: 4px; }
    .plat-desc { font-size: 13px; color: var(--muted); }
    .plat-desc code { font-family: var(--mono); font-size: 12px; padding: 1px 5px; border-radius: 5px; background: var(--surface-inset); color: var(--ink); }
    .plat-empty { font-size: 13px; color: var(--muted); padding: 12px; border-radius: 10px; background: var(--surface-inset); }
    .btn-row { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 2px; }
    .btn-primary, .btn-secondary {
      display: inline-flex; align-items: center; justify-content: center; gap: 6px;
      padding: 10px 14px; border-radius: var(--radius-btn); text-decoration: none;
      font-size: 13.5px; font-weight: 600; cursor: pointer;
      transition: background 0.14s ease, border-color 0.14s ease, opacity 0.14s ease;
    }
    .btn-primary { background: var(--primary-bg); color: var(--primary-text); border: 1px solid transparent; }
    .btn-primary:hover { background: var(--primary-hover); }
    .btn-secondary { background: var(--surface-inset); color: var(--ink); border: 1px solid var(--border); }
    .btn-secondary:hover { background: var(--surface-hover); border-color: var(--border-strong); }

    .meta-list {
      margin-top: auto;
      padding-top: 10px;
      border-top: 1px solid var(--border);
      display: flex; flex-direction: column; gap: 6px;
    }
    .meta-row { display: flex; align-items: center; justify-content: space-between; gap: 8px; font-size: 12px; }
    .meta-k { color: var(--muted); flex: none; }
    .meta-v { color: var(--ink); font-family: var(--mono); font-size: 11.5px; text-align: right; }
    .sha-chip {
      display: inline-flex; align-items: center; gap: 6px;
      padding: 3px 8px; border-radius: 7px; border: 1px solid var(--border);
      background: var(--surface-inset); color: var(--ink); cursor: pointer;
      font-family: var(--mono); font-size: 11.5px;
    }
    .sha-chip:hover { border-color: var(--border-strong); background: var(--surface-hover); }
    .copy-hint { font-family: var(--sans); font-size: 11px; color: var(--accent); font-weight: 600; }

    .cmd-box {
      display: flex; align-items: center; justify-content: space-between; gap: 8px;
      padding: 8px 10px; border-radius: 9px; background: var(--surface-inset);
      border: 1px solid var(--border); overflow-x: auto;
    }
    .cmd-box code { font-family: var(--mono); font-size: 11.5px; white-space: nowrap; color: var(--ink); }
    .btn-xs {
      padding: 4px 9px; border-radius: 6px; border: 1px solid var(--border-strong);
      background: var(--surface); color: var(--ink); font-size: 11.5px; font-weight: 600;
      cursor: pointer; flex: none;
    }
    .btn-xs:hover { background: var(--surface-hover); }

    .two-col-bottom {
      display: grid;
      grid-template-columns: 1fr;
      gap: 14px;
      margin-top: 16px;
    }
    .hist-list { list-style: none; margin: 0; padding: 0; }
    .hist-item { padding: 12px 0; border-top: 1px solid var(--border); }
    .hist-item:first-child { border-top: none; padding-top: 2px; }
    .hist-title { font-size: 14px; }
    .hist-title code { font-family: var(--mono); font-size: 12px; }
    .hist-note { font-size: 12.5px; color: var(--muted); margin-top: 4px; }
    .hist-chips { display: flex; flex-wrap: wrap; gap: 7px; margin-top: 9px; }
    .hist-chip {
      display: inline-flex; align-items: center; gap: 5px;
      padding: 5px 10px; border-radius: 8px; border: 1px solid var(--border);
      background: var(--surface-inset); color: var(--ink); text-decoration: none;
      font-size: 12px; font-weight: 600;
    }
    .hist-chip:hover { border-color: var(--accent); color: var(--accent); }
    .chip-sz { font-weight: 400; color: var(--muted); font-size: 11px; }
    footer {
      margin-top: 24px; text-align: center; font-size: 12px; color: var(--muted);
    }
    footer a { color: var(--accent); text-decoration: none; }
    footer a:hover { text-decoration: underline; }
  </style>
</head>
<body>
  <div class="wrap">
    <div class="topbar">
      <div class="brand">
        <div class="brand-mark" aria-hidden="true">
          <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
            <path d="M4 7c4-3 12-3 16 0"/><path d="M4 12c4 3 12-3 16 0"/><path d="M4 17c4 3 12 3 16 0"/>
          </svg>
        </div>
        <div>
          <h1>Skein · 内网全端发布站</h1>
          <div class="brand-sub">零遥测局域网直连下载 · Android / Windows / macOS / iOS / Linux</div>
        </div>
      </div>
      <button type="button" class="theme-btn" id="themeToggle" onclick="toggleTheme()">切换主题</button>
    </div>

    <div class="card hero">
      <div class="hero-top">
        <span class="tag tag-ok">Release 正式通道</span>
        <span class="tag">最新 v$(Escape-SkeinOtaHtml $headlineVer)</span>
        $commitBadge
      </div>
      <h2 class="hero-title">Skein v$(Escape-SkeinOtaHtml $headlineVer)</h2>
      <div class="muted">发布时间：$(Escape-SkeinOtaHtml $updatedAtText)</div>
      <div class="note-box">$(Escape-SkeinOtaHtml $headlineNotes)</div>

      <div class="rec-banner" id="recBanner">
        <div>
          <div class="rec-kicker">为你当前设备推荐</div>
          <div class="rec-title" id="recTitle"></div>
          <div class="rec-sub" id="recSub"></div>
        </div>
        <a class="btn-primary" id="recLink" href="#">立即下载</a>
      </div>
    </div>

    <div class="section-title">全平台安装包下载</div>
    <div class="grid">
      <div class="card plat-card" data-platform="android">
        <div class="plat-head">
          <div class="plat-name">
            <span class="plat-icon" aria-hidden="true">
              <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">
                <rect x="6" y="3" width="12" height="18" rx="2.5"/><line x1="12" y1="17.5" x2="12.01" y2="17.5"/>
              </svg>
            </span>
            Android
          </div>
          <span class="tag">APK</span>
        </div>
$androidCardBody
      </div>

      <div class="card plat-card" data-platform="windows">
        <div class="plat-head">
          <div class="plat-name">
            <span class="plat-icon" aria-hidden="true">
              <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linejoin="round">
                <rect x="3" y="3" width="8" height="8" rx="1"/><rect x="13" y="3" width="8" height="8" rx="1"/>
                <rect x="3" y="13" width="8" height="8" rx="1"/><rect x="13" y="13" width="8" height="8" rx="1"/>
              </svg>
            </span>
            Windows
          </div>
          <span class="tag">EXE / ZIP</span>
        </div>
$windowsCardBody
      </div>

      <div class="card plat-card" data-platform="macos">
        <div class="plat-head">
          <div class="plat-name">
            <span class="plat-icon" aria-hidden="true">
              <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">
                <rect x="3" y="4" width="18" height="12" rx="2"/><path d="M2 20h20"/>
              </svg>
            </span>
            macOS
          </div>
          <span class="tag">$macBadgeText</span>
        </div>
$macosCardBody
      </div>

      <div class="card plat-card" data-platform="ios">
        <div class="plat-head">
          <div class="plat-name">
            <span class="plat-icon" aria-hidden="true">
              <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">
                <rect x="7" y="2.5" width="10" height="19" rx="2.5"/><path d="M10.5 5.5h3"/>
              </svg>
            </span>
            iOS
          </div>
          <span class="tag">iPhone / iPad</span>
        </div>
$iosCardBody
      </div>

      <div class="card plat-card" data-platform="linux">
        <div class="plat-head">
          <div class="plat-name">
            <span class="plat-icon" aria-hidden="true">
              <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">
                <polyline points="4 17 10 11 4 5"/><line x1="12" y1="19" x2="20" y2="19"/>
              </svg>
            </span>
            Linux
          </div>
          <span class="tag">x64 TAR.GZ</span>
        </div>
$linuxCardBody
      </div>
    </div>

    <div class="two-col-bottom">
      <div class="card">
        <h3 style="margin:0 0 10px;font-size:16px;">历史版本（可随时回滚）</h3>
$histSectionHtml
      </div>
    </div>

    <footer>
      Skein LAN Release Portal · 已配对客户端支持通过 skeind 应用内一键自更新 · <a href="version.json">version.json</a>
    </footer>
  </div>

  <script>
    var REC = $recommendJson;
    (function initPlatformRec() {
      var ua = navigator.userAgent || '';
      var plat = '';
      if (/Android/i.test(ua)) plat = 'android';
      else if (/iPhone|iPad|iPod/i.test(ua) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1)) plat = 'ios';
      else if (/Windows/i.test(ua)) plat = 'windows';
      else if (/Mac OS X|Macintosh/i.test(ua)) plat = 'macos';
      else if (/Linux/i.test(ua)) plat = 'linux';

      if (plat) {
        var card = document.querySelector('.plat-card[data-platform="' + plat + '"]');
        if (card) card.classList.add('is-current');
      }
      var rec = plat && REC[plat];
      if (!rec || !rec.href) return;
      document.getElementById('recTitle').textContent = rec.title;
      document.getElementById('recSub').textContent = rec.subtitle;
      var a = document.getElementById('recLink');
      a.textContent = rec.label;
      a.href = rec.href;
      if (rec.external) {
        a.target = '_blank';
        a.rel = 'noopener';
      } else if (rec.download) {
        a.setAttribute('download', rec.download);
      }
      document.getElementById('recBanner').classList.add('show');
    })();

    function copyText(text, btn, doneLabel) {
      var orig = btn.textContent;
      function mark() {
        btn.textContent = doneLabel || '已复制';
        setTimeout(function() { btn.textContent = orig; }, 1400);
      }
      if (navigator.clipboard && window.isSecureContext) {
        navigator.clipboard.writeText(text).then(mark).catch(function() { fallbackCopy(text); mark(); });
      } else {
        fallbackCopy(text);
        mark();
      }
    }
    function fallbackCopy(text) {
      var ta = document.createElement('textarea');
      ta.value = text;
      ta.style.position = 'fixed';
      ta.style.opacity = '0';
      document.body.appendChild(ta);
      ta.select();
      try { document.execCommand('copy'); } catch (e) {}
      document.body.removeChild(ta);
    }
    function copyData(btn) {
      var val = btn.getAttribute('data-copy') || '';
      var hint = btn.querySelector('.copy-hint');
      copyText(val, hint || btn, '已复制');
    }
    (function initTheme() {
      var saved = '';
      try { saved = localStorage.getItem('skein_ota_theme') || ''; } catch (e) {}
      if (saved === 'dark' || saved === 'light') {
        document.documentElement.setAttribute('data-theme', saved);
      }
    })();
    function toggleTheme() {
      var cur = document.documentElement.getAttribute('data-theme');
      var prefersDark = window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches;
      var next = cur ? (cur === 'dark' ? 'light' : 'dark') : (prefersDark ? 'light' : 'dark');
      document.documentElement.setAttribute('data-theme', next);
      try { localStorage.setItem('skein_ota_theme', next); } catch (e) {}
    }
  </script>
</body>
</html>
"@
}
