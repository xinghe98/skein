param(
    [switch]$CheckGitDiff,
    [string]$BaseRef = "HEAD"
)

$ErrorActionPreference = "Stop"

$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$failures = New-Object System.Collections.Generic.List[string]

function Add-Failure {
    param([string]$Message)
    $failures.Add($Message)
    Write-Host "  [FAIL] $Message" -ForegroundColor Red
}

function Pass-Gate {
    param([string]$Message)
    Write-Host "  [OK] $Message" -ForegroundColor Green
}

Push-Location $repoRoot
try {
    # =========================================================================
    # Gate 1: Single-source codegen drift check (cmd/skein-gen --check)
    # =========================================================================
    Write-Host "==> [Gate 1/6] Checking single-source generated artifacts (cmd/skein-gen --check)..." -ForegroundColor Cyan
    $env:GOTOOLCHAIN = "auto"
    $genOutput = & go run ./cmd/skein-gen --check 2>&1
    if ($LASTEXITCODE -ne 0) {
        Add-Failure "cmd/skein-gen --check failed. Run 'go run ./cmd/skein-gen --write'. Output: $($genOutput -join ' ')"
    } else {
        Pass-Gate ($genOutput -join " ").Trim()
    }

    # =========================================================================
    # Gate 2: Layer 1 Presenter & Pool RPC coverage vs pkg/mobile contract
    # =========================================================================
    Write-Host "==> [Gate 2/6] Checking Layer 1 Go Presenter & Pool coverage in protocol/mobile_contract_gen.json..." -ForegroundColor Cyan
    $contractPath = Join-Path $repoRoot "protocol\mobile_contract_gen.json"
    if (-not (Test-Path -LiteralPath $contractPath -PathType Leaf)) {
        Add-Failure "Missing protocol/mobile_contract_gen.json"
    } else {
        $contract = Get-Content -LiteralPath $contractPath -Raw -Encoding UTF8 | ConvertFrom-Json
        $bridgeMethodNames = @($contract.bridge_methods | ForEach-Object { $_.go_name })
        $bridgeMethodSet = New-Object 'System.Collections.Generic.HashSet[string]'
        foreach ($m in $bridgeMethodNames) { [void]$bridgeMethodSet.Add($m) }

        # Verify every exported Presenter projection function in internal/client/presenter.go
        # (except tiny predicate helpers like IsToolCallActive) is exported on pkg/mobile.Bridge.
        $requiredPresenterBridgeMethods = @(
            "BuildInterleavedTimelineJSON",
            "BuildAttentionBucketsJSON",
            "ValidateLinearMergeJSON",
            "RankWorktreeFilesJSON",
            "WindowPlanStepsJSON",
            "ComputeLiveActivityStateJSON"
        )
        $missingPresenter = @()
        foreach ($req in $requiredPresenterBridgeMethods) {
            if (-not $bridgeMethodSet.Contains($req)) {
                $missingPresenter += $req
            }
        }

        # Verify core Pool hydration / PTY / Peer / Pair management methods are exported.
        $requiredCoreBridgeMethods = @(
            "HydrateHostWorkspaceJSON",
            "OpenPTYJSON",
            "WritePTY",
            "ResizePTY",
            "ClosePTY",
            "CreatePairInviteJSON",
            "ListPairedClientsJSON",
            "RevokePairedClient",
            "ListPeerMessagesParamsJSON",
            "RefreshHostPeers",
            "ApplyHunk",
            "RevertHunk"
        )
        $missingCore = @()
        foreach ($req in $requiredCoreBridgeMethods) {
            if (-not $bridgeMethodSet.Contains($req)) {
                $missingCore += $req
            }
        }

        if ($missingPresenter.Count -gt 0) {
            Add-Failure "Missing Layer 1 Presenter Bridge exports: $($missingPresenter -join ', ')"
        }
        if ($missingCore.Count -gt 0) {
            Add-Failure "Missing core Pool Bridge exports: $($missingCore -join ', ')"
        }
        if ($missingPresenter.Count -eq 0 -and $missingCore.Count -eq 0) {
            Pass-Gate "Layer 1 Presenter (6/6) and core Pool/PTY/Peer/Pair methods are exported in pkg/mobile ($($bridgeMethodNames.Count) total Bridge methods)."
        }

        # =====================================================================
        # Gate 3: 1:1 Bridge Contract Alignment (Go <-> Android Stub <-> iOS Swift)
        # =====================================================================
        Write-Host "==> [Gate 3/6] Checking 1:1 contract parity (Go contract <-> Android MobileBindings.kt <-> iOS GomobileSwiftBridge.swift)..." -ForegroundColor Cyan
        $ktStubPath = Join-Path $repoRoot "apps\mobile\shared\src\androidGomobileStub\kotlin\io\github\xinghe98\skein\core\mobile\MobileBindings.kt"
        $swiftBridgePath = Join-Path $repoRoot "apps\mobile\iosApp\SkeinApp\GomobileSwiftBridge.swift"

        if (-not (Test-Path -LiteralPath $ktStubPath -PathType Leaf)) {
            Add-Failure "Missing KMP gomobile stub: $ktStubPath"
        }
        if (-not (Test-Path -LiteralPath $swiftBridgePath -PathType Leaf)) {
            Add-Failure "Missing iOS Swift bridge: $swiftBridgePath"
        }

        if ((Test-Path -LiteralPath $ktStubPath -PathType Leaf) -and (Test-Path -LiteralPath $swiftBridgePath -PathType Leaf)) {
            $ktText = Get-Content -LiteralPath $ktStubPath -Raw -Encoding UTF8
            $swiftText = Get-Content -LiteralPath $swiftBridgePath -Raw -Encoding UTF8
            $iosDriverProtocolsPath = Join-Path $repoRoot "apps\mobile\iosApp\SkeinApp\Core\Bridge\IosDriverProtocols.swift"
            $swiftIfaceText = $swiftText
            if (Test-Path -LiteralPath $iosDriverProtocolsPath -PathType Leaf) {
                $swiftIfaceText += "`n" + (Get-Content -LiteralPath $iosDriverProtocolsPath -Raw -Encoding UTF8)
            }

            # Verify all callback interfaces (match protocol/class/extension declarations or protocol conformance,
            # not mere mentions in comments, string literals, or case labels)
            $missingKtIfaces = @()
            $missingSwiftIfaces = @()
            foreach ($iface in $contract.interfaces) {
                $escapedIface = [regex]::Escape($iface.name)
                if ($ktText -notmatch ("interface\s+" + $escapedIface + "\b")) {
                    $missingKtIfaces += $iface.name
                }
                $swiftIfaceRegex = '(?:protocol|class|struct|extension)\s+\w*' + $escapedIface + '\w*\b|:\s*\w*' + $escapedIface + 'Protocol\b'
                if ($swiftIfaceText -notmatch $swiftIfaceRegex) {
                    $missingSwiftIfaces += $iface.name
                }
            }

            # Verify all Bridge methods in KMP Kotlin stub (fun <kotlin_name>() and iOS Swift bridge (case "<go_name>":)
            $missingKtMethods = @()
            $missingSwiftMethods = @()
            foreach ($m in $contract.bridge_methods) {
                $ktSigRegex = "(?m)^\s*(?:@Throws[^\r\n]*\r?\n\s*)?fun\s+" + [regex]::Escape($m.kotlin_name) + "\s*\("
                if ($ktText -notmatch $ktSigRegex) {
                    $missingKtMethods += "$($m.go_name) ($($m.kotlin_name))"
                }
                $swiftCaseRegex = 'case\s+"' + [regex]::Escape($m.go_name) + '"\s*:'
                if ($swiftText -notmatch $swiftCaseRegex) {
                    $missingSwiftMethods += $m.go_name
                }
            }

            # Verify Swift has no stale/extra case branches absent from Go contract
            $swiftCases = [regex]::Matches($swiftText, 'case\s+"([A-Z][A-Za-z0-9_]*)"\s*:') |
                ForEach-Object { $_.Groups[1].Value } | Sort-Object -Unique
            $extraSwiftMethods = @($swiftCases | Where-Object { -not $bridgeMethodSet.Contains($_) })

            if ($missingKtIfaces.Count -gt 0) { Add-Failure "MobileBindings.kt missing callback interfaces: $($missingKtIfaces -join ', ')" }
            if ($missingSwiftIfaces.Count -gt 0) { Add-Failure "GomobileSwiftBridge.swift missing callback interfaces: $($missingSwiftIfaces -join ', ')" }
            if ($missingKtMethods.Count -gt 0) { Add-Failure "MobileBindings.kt missing Bridge methods ($($missingKtMethods.Count)): $($missingKtMethods -join ', ')" }
            if ($missingSwiftMethods.Count -gt 0) { Add-Failure "GomobileSwiftBridge.swift missing Bridge methods ($($missingSwiftMethods.Count)): $($missingSwiftMethods -join ', ')" }
            if ($extraSwiftMethods.Count -gt 0) { Add-Failure "GomobileSwiftBridge.swift has stale Bridge cases absent from Go contract: $($extraSwiftMethods -join ', ')" }

            if ($missingKtIfaces.Count -eq 0 -and $missingSwiftIfaces.Count -eq 0 -and
                $missingKtMethods.Count -eq 0 -and $missingSwiftMethods.Count -eq 0 -and
                $extraSwiftMethods.Count -eq 0) {
                Pass-Gate "Contract 1:1 aligned across Go <-> KMP Stub <-> iOS Swift ($($contract.interfaces.Count)/$($contract.interfaces.Count) interfaces, $($contract.bridge_methods.Count)/$($contract.bridge_methods.Count) Bridge methods)."
            }
        }
    }

    # =========================================================================
    # Gate 4: Bilingual i18n Parity, Zero Telemetry & Core Stack Copy Guard
    # =========================================================================
    Write-Host "==> [Gate 4/6] Checking desktop & mobile bilingual catalogs, telemetry marketing copy ban, and core library/framework copy guard..." -ForegroundColor Cyan
    $forbiddenTerms = @("zero telemetry", "zero-telemetry", "0 telemetry", "no telemetry", "零遥测", "无遥测")
    $forbiddenCoreStackPatterns = @(
        "mygo",
        "direct3d",
        "d3d11",
        "ghostty",
        "lualine",
        "folke/",
        "alma-relay",
        "\bkmp\b",
        "go mobile",
        "xcframework",
        "gomobile",
        "zxing",
        "avfoundation"
    )
    $coreStackRegexOptions = [System.Text.RegularExpressions.RegexOptions]::IgnoreCase -bor [System.Text.RegularExpressions.RegexOptions]::ECMAScript
    $catalogPairs = @(
        @{ Name = "desktop"; En = "apps\desktop\locales\en-US.json"; Zh = "apps\desktop\locales\zh-CN.json" },
        @{ Name = "mobile";  En = "locales\mobile\en-US.json";       Zh = "locales\mobile\zh-CN.json" }
    )
    $i18nOk = $true
    foreach ($pair in $catalogPairs) {
        $enPath = Join-Path $repoRoot $pair.En
        $zhPath = Join-Path $repoRoot $pair.Zh
        if (-not (Test-Path -LiteralPath $enPath -PathType Leaf) -or -not (Test-Path -LiteralPath $zhPath -PathType Leaf)) {
            Add-Failure "$($pair.Name) locale file missing ($($pair.En) / $($pair.Zh))"
            $i18nOk = $false
            continue
        }
        $enRaw = Get-Content -LiteralPath $enPath -Raw -Encoding UTF8
        $zhRaw = Get-Content -LiteralPath $zhPath -Raw -Encoding UTF8
        $enObj = $enRaw | ConvertFrom-Json
        $zhObj = $zhRaw | ConvertFrom-Json

        $enKeys = @($enObj.PSObject.Properties.Name | Where-Object { -not $_.StartsWith("@") } | Sort-Object)
        $zhKeys = @($zhObj.PSObject.Properties.Name | Where-Object { -not $_.StartsWith("@") } | Sort-Object)
        $onlyEn = @($enKeys | Where-Object { $zhKeys -notcontains $_ })
        $onlyZh = @($zhKeys | Where-Object { $enKeys -notcontains $_ })
        if ($onlyEn.Count -gt 0) {
            Add-Failure "$($pair.Name) en-US has keys missing from zh-CN: $($onlyEn -join ', ')"
            $i18nOk = $false
        }
        if ($onlyZh.Count -gt 0) {
            Add-Failure "$($pair.Name) zh-CN has keys missing from en-US: $($onlyZh -join ', ')"
            $i18nOk = $false
        }
        foreach ($term in $forbiddenTerms) {
            if ($enRaw.ToLowerInvariant().Contains($term.ToLowerInvariant())) {
                Add-Failure "$($pair.En) contains forbidden telemetry marketing copy '$term'"
                $i18nOk = $false
            }
            if ($zhRaw.ToLowerInvariant().Contains($term.ToLowerInvariant())) {
                Add-Failure "$($pair.Zh) contains forbidden telemetry marketing copy '$term'"
                $i18nOk = $false
            }
        }
        $localeCatalogs = @(
            @{ File = $pair.En; Obj = $enObj },
            @{ File = $pair.Zh; Obj = $zhObj }
        )
        foreach ($catalog in $localeCatalogs) {
            foreach ($prop in $catalog.Obj.PSObject.Properties) {
                if ($prop.Name.StartsWith("@") -or ($prop.Value -isnot [string])) {
                    continue
                }
                foreach ($pattern in $forbiddenCoreStackPatterns) {
                    if ([regex]::IsMatch($prop.Value, $pattern, $coreStackRegexOptions)) {
                        Add-Failure "$($catalog.File) key '$($prop.Name)' contains forbidden core library/framework copy matching '$pattern'"
                        $i18nOk = $false
                    }
                }
            }
        }
    }
    if ($i18nOk) {
        Pass-Gate "Desktop and mobile en-US/zh-CN catalogs are 1:1 key-aligned with zero forbidden telemetry marketing copy and zero core framework/library copy."
    }

    # =========================================================================
    # Gate 5: spec/parity-manifest.json Integrity & File Existence
    # =========================================================================
    Write-Host "==> [Gate 5/6] Validating spec/parity-manifest.json feature matrix..." -ForegroundColor Cyan
    $manifestPath = Join-Path $repoRoot "spec\parity-manifest.json"
    if (-not (Test-Path -LiteralPath $manifestPath -PathType Leaf)) {
        Add-Failure "Missing spec/parity-manifest.json"
    } else {
        $manifest = Get-Content -LiteralPath $manifestPath -Raw -Encoding UTF8 | ConvertFrom-Json
        $missingManifestPaths = New-Object System.Collections.Generic.List[string]

        foreach ($p in @($manifest.architecture.single_sources) + @($manifest.architecture.generated_artifacts)) {
            $full = Join-Path $repoRoot ($p -replace '/', '\')
            if (-not (Test-Path -LiteralPath $full)) {
                $missingManifestPaths.Add($p)
            }
        }
        foreach ($feat in $manifest.features) {
            if (@($feat.desktop).Count -eq 0 -or @($feat.android).Count -eq 0 -or @($feat.ios).Count -eq 0) {
                Add-Failure "Feature '$($feat.id)' must map non-empty desktop, android, and ios file arrays in spec/parity-manifest.json"
            }
            foreach ($p in @($feat.shared_go) + @($feat.desktop) + @($feat.android) + @($feat.ios)) {
                $full = Join-Path $repoRoot ($p -replace '/', '\')
                if (-not (Test-Path -LiteralPath $full)) {
                    $missingManifestPaths.Add("$($feat.id):$p")
                }
            }
        }
        foreach ($ex in $manifest.desktop_only_exemptions) {
            foreach ($p in @($ex.paths)) {
                $full = Join-Path $repoRoot ($p -replace '/', '\')
                if (-not (Test-Path -LiteralPath $full)) {
                    $missingManifestPaths.Add("exemption:$($ex.id):$p")
                }
            }
        }
        foreach ($ms in $manifest.mobile_only_native_surfaces) {
            if (@($ms.android).Count -eq 0 -and @($ms.ios).Count -eq 0) {
                Add-Failure "Mobile-only native surface '$($ms.id)' must map at least one android or ios path in spec/parity-manifest.json"
            }
            foreach ($p in @($ms.shared_go) + @($ms.android) + @($ms.ios)) {
                $full = Join-Path $repoRoot ($p -replace '/', '\')
                if (-not (Test-Path -LiteralPath $full)) {
                    $missingManifestPaths.Add("mobile_native:$($ms.id):$p")
                }
            }
        }

        if ($missingManifestPaths.Count -gt 0) {
            Add-Failure "spec/parity-manifest.json references non-existent paths: $($missingManifestPaths -join ', ')"
        } else {
            Pass-Gate "spec/parity-manifest.json verified ($($manifest.features.Count) tri-native parity features across desktop/android/ios, $($manifest.desktop_only_exemptions.Count) desktop exemptions, $($manifest.mobile_only_native_surfaces.Count) mobile native surfaces; all paths exist)."
        }
    }

    # =========================================================================
    # Gate 6: Optional Git Diff Tri-Platform Pairing Guard (-CheckGitDiff)
    # =========================================================================
    if ($CheckGitDiff) {
        Write-Host "==> [Gate 6/6] Checking tri-platform diff pairing against '$BaseRef'..." -ForegroundColor Cyan

        # Compute diff from merge-base to working tree (branch commits + staged/unstaged edits)
        # and include untracked non-ignored files so new files cannot bypass pairing.
        $mergeBase = (& git merge-base $BaseRef HEAD 2>$null | Select-Object -First 1)
        if ($LASTEXITCODE -ne 0 -or [string]::IsNullOrWhiteSpace($mergeBase)) {
            $mergeBase = $BaseRef
        }
        $mergeBase = "$mergeBase".Trim()
        $trackedDiff = @(& git diff --name-only $mergeBase 2>$null)
        $untrackedFiles = @(& git ls-files --others --exclude-standard 2>$null)
        $changed = @(@($trackedDiff) + @($untrackedFiles) |
            ForEach-Object { "$_".Trim() -replace '\\', '/' } |
            Where-Object { -not [string]::IsNullOrWhiteSpace($_) } |
            Sort-Object -Unique)

        $desktopUiChanged = @($changed | Where-Object {
            $_ -match '^apps/desktop/(internal/gui|locales)/' -and
            $_ -notmatch '(vim|input_router|plugin|_test\.go$|_gen\.go$)'
        })
        $androidUiChanged = @($changed | Where-Object {
            $_ -match '^apps/mobile/(androidApp/src/main/kotlin|shared/src/commonMain/kotlin|shared/src/androidMain/kotlin)/' -and
            $_ -notmatch '(Test\.kt$|Tests\.kt$|_Gen\.kt$|DemoPreviewBridgeClient\.kt$)'
        })
        $iosUiChanged = @($changed | Where-Object {
            $_ -match '^apps/mobile/iosApp/(SkeinApp|SkeinLiveActivityWidget)/' -and
            $_ -notmatch '(Tests?\.swift$|/Generated/|/Assets\.xcassets/)'
        })

        # Explicit per-file / per-listed-directory exemptions from spec/parity-manifest.json only.
        # Touching spec/parity-manifest.json, locales, or shared Go code never grants a blanket exemption.
        $gate6ManifestPath = Join-Path $repoRoot "spec\parity-manifest.json"
        $exemptDesktopPaths = New-Object 'System.Collections.Generic.HashSet[string]'
        $exemptAndroidPaths = New-Object 'System.Collections.Generic.HashSet[string]'
        $exemptIosPaths = New-Object 'System.Collections.Generic.HashSet[string]'
        if (Test-Path -LiteralPath $gate6ManifestPath -PathType Leaf) {
            $gate6Manifest = Get-Content -LiteralPath $gate6ManifestPath -Raw -Encoding UTF8 | ConvertFrom-Json
            foreach ($ex in @($gate6Manifest.desktop_only_exemptions)) {
                foreach ($p in @($ex.paths)) {
                    if (-not [string]::IsNullOrWhiteSpace($p)) {
                        [void]$exemptDesktopPaths.Add(("$p".Trim() -replace '\\', '/'))
                    }
                }
            }
            foreach ($ms in @($gate6Manifest.mobile_only_native_surfaces)) {
                $msAndroid = @($ms.android)
                $msIos = @($ms.ios)
                $msDesktop = @()
                if ($ms.PSObject.Properties['desktop']) { $msDesktop = @($ms.desktop) }
                if ($msAndroid.Count -eq 0 -and $msIos.Count -gt 0) {
                    # iOS-only native surface: listed iOS files do not require Android pairing.
                    foreach ($p in $msIos) { if ($p) { [void]$exemptIosPaths.Add(("$p" -replace '\\', '/')) } }
                    foreach ($p in $msDesktop) { if ($p) { [void]$exemptDesktopPaths.Add(("$p" -replace '\\', '/')) } }
                } elseif ($msIos.Count -eq 0 -and $msAndroid.Count -gt 0) {
                    # Android-only native surface: listed Android files do not require iOS pairing.
                    foreach ($p in $msAndroid) { if ($p) { [void]$exemptAndroidPaths.Add(("$p" -replace '\\', '/')) } }
                    foreach ($p in $msDesktop) { if ($p) { [void]$exemptDesktopPaths.Add(("$p" -replace '\\', '/')) } }
                }
            }
        }

        $isPathExempt = {
            param([string]$FilePath, $PathSet)
            if ($PathSet.Contains($FilePath)) { return $true }
            foreach ($listed in $PathSet) {
                # Only array entries explicitly ending in '/' act as directory prefixes.
                if ($listed.EndsWith('/') -and $FilePath.StartsWith($listed)) { return $true }
            }
            return $false
        }

        $needDesktop = @($desktopUiChanged | Where-Object { -not (& $isPathExempt $_ $exemptDesktopPaths) })
        $needAndroid = @($androidUiChanged | Where-Object { -not (& $isPathExempt $_ $exemptAndroidPaths) })
        $needIos = @($iosUiChanged | Where-Object { -not (& $isPathExempt $_ $exemptIosPaths) })

        $gate6Errors = New-Object System.Collections.Generic.List[string]
        if ($needDesktop.Count -gt 0) {
            $missingEnds = @()
            if ($needAndroid.Count -eq 0) { $missingEnds += "Android" }
            if ($needIos.Count -eq 0) { $missingEnds += "iOS" }
            if ($missingEnds.Count -gt 0) {
                $gate6Errors.Add("Desktop UI/locale changes require non-exempt Android + iOS companion UI updates; missing: $($missingEnds -join ', '). Desktop files: $($needDesktop -join ', '). Implement tri-native parity or list each exact exempt file in desktop_only_exemptions.paths in spec/parity-manifest.json.")
            }
        }
        if ($needAndroid.Count -gt 0) {
            $missingEnds = @()
            if ($needDesktop.Count -eq 0) { $missingEnds += "Desktop" }
            if ($needIos.Count -eq 0) { $missingEnds += "iOS" }
            if ($missingEnds.Count -gt 0) {
                $gate6Errors.Add("Android UI changes require non-exempt Desktop + iOS companion UI updates; missing: $($missingEnds -join ', '). Android files: $($needAndroid -join ', '). Implement tri-native parity or list exact native-only paths in mobile_only_native_surfaces in spec/parity-manifest.json.")
            }
        }
        if ($needIos.Count -gt 0) {
            $missingEnds = @()
            if ($needDesktop.Count -eq 0) { $missingEnds += "Desktop" }
            if ($needAndroid.Count -eq 0) { $missingEnds += "Android" }
            if ($missingEnds.Count -gt 0) {
                $gate6Errors.Add("iOS UI changes require non-exempt Desktop + Android companion UI updates; missing: $($missingEnds -join ', '). iOS files: $($needIos -join ', '). Implement tri-native parity or list exact native-only paths in mobile_only_native_surfaces in spec/parity-manifest.json.")
            }
        }

        foreach ($err in $gate6Errors) {
            Add-Failure $err
        }
        if ($gate6Errors.Count -eq 0) {
            Pass-Gate "Tri-platform diff pairing check passed (merge-base: $mergeBase; raw desktop: $($desktopUiChanged.Count), android: $($androidUiChanged.Count), ios: $($iosUiChanged.Count); non-exempt desktop: $($needDesktop.Count), android: $($needAndroid.Count), ios: $($needIos.Count))."
        }
    } else {
        Write-Host "==> [Gate 6/6] Skipped git diff pairing guard (pass -CheckGitDiff to enable in PR/CI)." -ForegroundColor DarkGray
    }

    if ($failures.Count -gt 0) {
        Write-Host ""
        throw "Cross-platform parity check failed with $($failures.Count) violation(s)."
    }

    Write-Host ""
    Write-Host "==> All cross-platform parity gates PASSED." -ForegroundColor Green
}
finally {
    Pop-Location
}
