package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.i18n.SkeinErrorLocalizer
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.i18n.UiMessageSpec
import io.github.xinghe98.skein.platform.PlatformInstallResult
import io.github.xinghe98.skein.protocol.AppUpdateCheckResult
import io.github.xinghe98.skein.protocol.AppUpdateDownloadState
import io.github.xinghe98.skein.protocol.AppUpdateRelease
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.isNewerAppUpdate
import io.github.xinghe98.skein.protocol.normalizeSha256Hex
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SkeinAppViewModel
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class AppUpdateParityTest {

    private class FakeUpdateMobileClient(
        initialState: ClientBridgeState = ClientBridgeState(),
    ) : SkeinMobileClient {
        private val _state = MutableStateFlow(initialState)
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()

        private val _tokens = MutableSharedFlow<IssuedTokenEvent>(extraBufferCapacity = 8)
        override val issuedTokens: Flow<IssuedTokenEvent> = _tokens.asSharedFlow()

        private val _alerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 8)
        override val securityAlerts: Flow<SecurityAlertEvent> = _alerts.asSharedFlow()

        var checkHandler: (suspend (String, String, Long, String) -> Result<AppUpdateCheckResult>)? = null
        var startDownloadHandler: (suspend (String, String, String, String) -> Result<AppUpdateDownloadState>)? = null
        var pollStateQueue: ArrayDeque<Result<AppUpdateDownloadState>> = ArrayDeque()
        var lastPollState: Result<AppUpdateDownloadState> =
            Result.success(AppUpdateDownloadState(phase = ProtocolConstants.UPDATE_PHASE_IDLE))
        var cancelDownloadCalls: Int = 0
        val checkCalls = mutableListOf<String>()

        fun updateSnapshot(block: (StateSnapshot) -> StateSnapshot) {
            _state.update { cur -> cur.copy(snapshot = block(cur.snapshot)) }
        }

        override suspend fun checkAppUpdate(
            hostId: String,
            target: String,
            currentVersionCode: Long,
            currentVersionName: String,
        ): Result<AppUpdateCheckResult> {
            checkCalls += "$hostId:$target:$currentVersionCode:$currentVersionName"
            checkHandler?.let { return it(hostId, target, currentVersionCode, currentVersionName) }
            return Result.success(
                AppUpdateCheckResult(
                    hostId = hostId,
                    source = ProtocolConstants.UPDATE_SOURCE_DAEMON,
                    available = false,
                ),
            )
        }

        override suspend fun startAppUpdateDownload(
            hostId: String,
            target: String,
            releaseId: String,
            destDirOrPath: String,
        ): Result<AppUpdateDownloadState> {
            startDownloadHandler?.let { return it(hostId, target, releaseId, destDirOrPath) }
            return Result.success(
                AppUpdateDownloadState(
                    hostId = hostId,
                    target = target,
                    releaseId = releaseId,
                    phase = ProtocolConstants.UPDATE_PHASE_DOWNLOADING,
                    downloadedBytes = 0L,
                    totalBytes = 10_000_000L,
                ),
            )
        }

        override suspend fun appUpdateDownloadState(): Result<AppUpdateDownloadState> {
            return if (pollStateQueue.isNotEmpty()) {
                pollStateQueue.removeFirst().also { lastPollState = it }
            } else {
                lastPollState
            }
        }

        override suspend fun cancelAppUpdateDownload(): Result<Unit> {
            cancelDownloadCalls += 1
            lastPollState = Result.success(
                AppUpdateDownloadState(phase = ProtocolConstants.UPDATE_PHASE_CANCELLED),
            )
            return Result.success(Unit)
        }

        override suspend fun restoreHosts(records: List<StoredHostRecord>) = Unit
        override suspend fun registerAndConnectPairing(bundleJson: String): Result<HostInfo> =
            Result.failure(UnsupportedOperationException())
        override suspend fun connectHost(hostId: String): Result<Unit> = Result.success(Unit)
        override suspend fun disconnectHost(hostId: String): Result<Unit> = Result.success(Unit)
        override suspend fun removeHost(hostId: String): Result<Unit> = Result.success(Unit)
        override suspend fun refreshSnapshot(): Result<Unit> = Result.success(Unit)
        override suspend fun fetchSessionDigest(hostId: String, sessionId: String): Result<SessionDigest> =
            Result.failure(UnsupportedOperationException())
        override suspend fun startTurn(hostId: String, sessionId: String, prompt: String, clientMsgId: String): Result<String> =
            Result.success("msg-1")
        override suspend fun steerTurn(hostId: String, sessionId: String, turnId: String, instruction: String, clientMsgId: String): Result<String> =
            Result.success("msg-2")
        override suspend fun retryOptimistic(clientMsgId: String): Result<Unit> = Result.success(Unit)
        override suspend fun dismissOptimistic(clientMsgId: String): Boolean = false
        override suspend fun cancelTurn(hostId: String, sessionId: String, turnId: String): Result<Unit> = Result.success(Unit)
        override suspend fun respondApproval(hostId: String, sessionId: String, approvalId: String, decision: String, note: String): Result<Unit> =
            Result.success(Unit)
        override fun setLocale(localeTag: String) = Unit
        override fun parsePairingPreview(rawJson: String): Result<PairingBundle> =
            Result.failure(UnsupportedOperationException())
        override fun close() = Unit
    }

    private fun sampleRelease(
        releaseId: String = "android-200-abc1234",
        target: String = ProtocolConstants.UPDATE_TARGET_ANDROID,
        versionCode: Long = 200L,
        versionName: String = "0.2.0",
        sizeBytes: Long = 12_500_000L,
        sha256: String = "a".repeat(64),
        signingCertSha256: String = "",
        gitCommit: String = "abc1234567",
        notes: String = "Faster sync and bug fixes",
    ) = AppUpdateRelease(
        target = target,
        channel = "release",
        releaseId = releaseId,
        versionName = versionName,
        versionCode = versionCode,
        fileName = "skein-android.apk",
        sizeBytes = sizeBytes,
        sha256 = sha256,
        signingCertSha256 = signingCertSha256,
        gitCommit = gitCommit,
        notes = notes,
        source = ProtocolConstants.UPDATE_SOURCE_DAEMON,
    )

    @Test
    fun `normalizeSha256Hex and isNewerAppUpdate match Go protocol update rules`() {
        val rawUpperColon = "SHA256:" + "AB:CD:EF:01:".repeat(8)
        assertEquals("abcdef01".repeat(8), normalizeSha256Hex(rawUpperColon))
        assertEquals("0123456789abcdef".repeat(4), normalizeSha256Hex(" 0123-4567 89ab-cdef ".repeat(4)))
        assertEquals("", normalizeSha256Hex("too-short"))
        assertEquals("", normalizeSha256Hex("g".repeat(64)))
        assertEquals("", normalizeSha256Hex(""))

        // VersionCode comparison takes precedence when both > 0
        assertTrue(isNewerAppUpdate(100L, "0.2.0", sampleRelease(versionCode = 101L, versionName = "0.1.0")))
        assertFalse(isNewerAppUpdate(100L, "0.1.0", sampleRelease(versionCode = 100L, versionName = "0.9.0")))
        assertFalse(isNewerAppUpdate(100L, "0.1.0", sampleRelease(versionCode = 99L, versionName = "1.0.0")))

        // Semver fallback when versionCode is 0
        assertTrue(isNewerAppUpdate(0L, "0.1.0", sampleRelease(versionCode = 0L, versionName = "v0.2.0-rc1")))
        assertTrue(isNewerAppUpdate(10L, "0.1.9", sampleRelease(versionCode = 0L, versionName = "V0.2.0+meta")))
        assertFalse(isNewerAppUpdate(0L, "0.2.0", sampleRelease(versionCode = 0L, versionName = "0.2.0")))
        assertFalse(isNewerAppUpdate(0L, "0.3.0", sampleRelease(versionCode = 0L, versionName = "0.2.9")))

        // Empty releaseId is never newer
        assertFalse(isNewerAppUpdate(1L, "0.1.0", sampleRelease(releaseId = "  ", versionCode = 999L)))

        // Protocol JSON deserialization for HostState with hosted_updates & updates_dir
        val hostJson = """
            {
              "host": {"id": "host-1", "name": "workstation", "connected": true},
              "active_mode": "wss",
              "phase": "live",
              "updates_dir": "/home/user/.skein/updates",
              "hosted_updates": [
                {
                  "target": "android",
                  "release_id": "rel-42",
                  "version_name": "0.3.0",
                  "version_code": 300,
                  "file_name": "skein.apk",
                  "size_bytes": 15728640,
                  "sha256": "${"f".repeat(64)}",
                  "signing_cert_sha256": "${"e".repeat(64)}",
                  "future_field": true
                }
              ]
            }
        """.trimIndent()
        val parsedHost = ProtocolJson.decodeFromString<HostState>(hostJson)
        assertEquals("/home/user/.skein/updates", parsedHost.updatesDir)
        assertEquals(1, parsedHost.hostedUpdates.size)
        assertEquals("rel-42", parsedHost.hostedUpdates.first().releaseId)
        assertEquals(300L, parsedHost.hostedUpdates.first().versionCode)
    }

    @Test
    fun `real-time hostedUpdates snapshot triggers banner, dismiss hides it, and newer release re-shows it`() =
        runTest(UnconfinedTestDispatcher()) {
            val host1 = HostState(
                host = HostInfo(id = "host-1", name = "devbox", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val host2 = HostState(
                host = HostInfo(id = "host-2", name = "gpu-lab", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val client = FakeUpdateMobileClient(
                ClientBridgeState(snapshot = StateSnapshot(hosts = listOf(host1, host2))),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
                currentVersionCode = 100L,
                currentVersionName = "0.1.0",
                targetPlatform = ProtocolConstants.UPDATE_TARGET_ANDROID,
            )

            assertFalse(vm.uiState.value.appUpdate.isUpdateAvailable)
            assertFalse(vm.uiState.value.appUpdate.shouldShowBanner)

            // Push real-time update on both hosts (plus an iOS release that should be ignored on Android)
            val relV2 = sampleRelease(releaseId = "rel-200", versionCode = 200L, versionName = "0.2.0")
            val relV2Higher = sampleRelease(releaseId = "rel-210", versionCode = 210L, versionName = "0.2.1")
            val relIos = sampleRelease(
                releaseId = "ios-999",
                target = ProtocolConstants.UPDATE_TARGET_IOS,
                versionCode = 999L,
                versionName = "9.9.9",
            )
            client.updateSnapshot { snap ->
                snap.copy(
                    hosts = listOf(
                        host1.copy(hostedUpdates = listOf(relV2, relIos), updatesDir = "/tmp/u1"),
                        host2.copy(hostedUpdates = listOf(relV2Higher), updatesDir = "/tmp/u2"),
                    ),
                )
            }

            val detected = vm.uiState.value.appUpdate
            assertTrue(detected.isUpdateAvailable)
            assertTrue(detected.shouldShowBanner)
            assertEquals("host-2", detected.availableHostId)
            assertEquals("gpu-lab", detected.availableHostName)
            assertEquals("rel-210", detected.availableRelease?.releaseId)
            assertEquals(3, detected.hostedReleasesCount)

            // Dismiss hides banner for current releaseId
            vm.dismissAppUpdateBanner()
            assertTrue(vm.uiState.value.appUpdate.isUpdateAvailable)
            assertFalse(vm.uiState.value.appUpdate.shouldShowBanner)
            assertEquals("rel-210", vm.uiState.value.appUpdate.dismissedReleaseId)

            // Receiving a brand new releaseId supersedes dismissal and re-shows banner automatically
            val relV3 = sampleRelease(releaseId = "rel-300", versionCode = 300L, versionName = "0.3.0")
            client.updateSnapshot { snap ->
                snap.copy(
                    hosts = listOf(
                        host1.copy(hostedUpdates = listOf(relV3)),
                        host2.copy(hostedUpdates = listOf(relV2Higher)),
                    ),
                )
            }
            val upgraded = vm.uiState.value.appUpdate
            assertTrue(upgraded.shouldShowBanner)
            assertEquals("host-1", upgraded.availableHostId)
            assertEquals("rel-300", upgraded.availableRelease?.releaseId)

            vm.close()
        }

    @Test
    fun `multi-platform daemon manifest selects only matching mobile target and ignores desktop releases`() =
        runTest(UnconfinedTestDispatcher()) {
            val desktopWin = sampleRelease(
                releaseId = "desktop-windows-amd64-release-999999-111111111111",
                target = "desktop-windows-amd64",
                versionCode = 999_999L,
                versionName = "9.9.9",
            ).copy(fileName = "skein-desktop-windows-amd64-9.9.9-999999.zip")
            val desktopMac = sampleRelease(
                releaseId = "desktop-darwin-arm64-release-999998-222222222222",
                target = "desktop-darwin-arm64",
                versionCode = 999_998L,
                versionName = "9.9.8",
            ).copy(fileName = "skein-desktop-darwin-arm64-9.9.8-999998.tar.gz")
            val desktopLinux = sampleRelease(
                releaseId = "desktop-linux-amd64-release-999997-333333333333",
                target = "desktop-linux-amd64",
                versionCode = 999_997L,
                versionName = "9.9.7",
            ).copy(fileName = "skein-desktop-linux-amd64-9.9.7-999997.tar.gz")
            val androidRel = sampleRelease(
                releaseId = "android-release-205-444444444444",
                target = ProtocolConstants.UPDATE_TARGET_ANDROID,
                versionCode = 205L,
                versionName = "0.2.0",
            ).copy(fileName = "skein-android-release-0.2.0-205.apk")

            val lanHost = HostState(
                host = HostInfo(id = "host-lan-linux", name = "lan-linux", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
                updatesDir = "/home/skein/.skein/updates",
                hostedUpdates = listOf(desktopWin, desktopMac, desktopLinux),
            )
            val client = FakeUpdateMobileClient(
                ClientBridgeState(snapshot = StateSnapshot(hosts = listOf(lanHost))),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
                currentVersionCode = 100L,
                currentVersionName = "0.1.0",
                targetPlatform = ProtocolConstants.UPDATE_TARGET_ANDROID,
            )

            // 1. Desktop-only manifest: hostedReleasesCount > 0, yet mobile ignores all desktop-* targets.
            val desktopOnly = vm.uiState.value.appUpdate
            assertEquals(3, desktopOnly.hostedReleasesCount)
            assertNull(desktopOnly.availableRelease)
            assertFalse(desktopOnly.isUpdateAvailable)
            assertFalse(desktopOnly.shouldShowBanner)

            // 2. Multi-platform manifest with desktop-* (much higher versionCodes) + android: picks ONLY android.
            client.updateSnapshot { snap ->
                snap.copy(
                    hosts = listOf(
                        lanHost.copy(
                            hostedUpdates = listOf(desktopWin, desktopMac, desktopLinux, androidRel),
                        ),
                    ),
                )
            }
            val mixed = vm.uiState.value.appUpdate
            assertEquals(4, mixed.hostedReleasesCount)
            assertTrue(mixed.isUpdateAvailable)
            assertTrue(mixed.shouldShowBanner)
            assertNotNull(mixed.availableRelease)
            assertEquals(ProtocolConstants.UPDATE_TARGET_ANDROID, mixed.availableRelease?.target)
            assertEquals("android-release-205-444444444444", mixed.availableRelease?.releaseId)
            assertEquals(205L, mixed.availableRelease?.versionCode)
            assertEquals("0.2.0", mixed.availableRelease?.versionName)
            assertEquals("host-lan-linux", mixed.availableHostId)

            // 3. Returning to desktop-only manifest clears availableRelease and hides the banner.
            client.updateSnapshot { snap ->
                snap.copy(
                    hosts = listOf(
                        lanHost.copy(
                            hostedUpdates = listOf(desktopWin, desktopMac, desktopLinux),
                        ),
                    ),
                )
            }
            val clearedToDesktopOnly = vm.uiState.value.appUpdate
            assertEquals(3, clearedToDesktopOnly.hostedReleasesCount)
            assertNull(clearedToDesktopOnly.availableRelease)
            assertFalse(clearedToDesktopOnly.isUpdateAvailable)
            assertFalse(clearedToDesktopOnly.shouldShowBanner)

            vm.close()
        }

    @Test
    fun `manual checkAppUpdate handles up-to-date, update-available, and structured error states`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostState(
                host = HostInfo(id = "host-1", name = "workstation", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val client = FakeUpdateMobileClient(
                ClientBridgeState(snapshot = StateSnapshot(hosts = listOf(host))),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
                currentVersionCode = 100L,
                currentVersionName = "0.1.0",
                targetPlatform = ProtocolConstants.UPDATE_TARGET_ANDROID,
            )

            // 1. Up-to-date
            client.checkHandler = { hid, _, _, _ ->
                Result.success(
                    AppUpdateCheckResult(
                        hostId = hid,
                        hostName = "workstation",
                        source = ProtocolConstants.UPDATE_SOURCE_DAEMON,
                        available = false,
                        releases = emptyList(),
                    ),
                )
            }
            vm.checkAppUpdate(manual = true)
            assertFalse(vm.uiState.value.appUpdate.checking)
            assertTrue(vm.uiState.value.appUpdate.upToDateFeedback)
            assertNull(vm.uiState.value.appUpdate.availableRelease)
            assertNull(vm.uiState.value.appUpdate.errorMessage)

            // 2. Update available
            val rel = sampleRelease(releaseId = "rel-250", versionCode = 250L, versionName = "0.2.5")
            client.checkHandler = { hid, _, _, _ ->
                Result.success(
                    AppUpdateCheckResult(
                        hostId = hid,
                        hostName = "workstation",
                        source = ProtocolConstants.UPDATE_SOURCE_DAEMON,
                        available = true,
                        release = rel,
                        releases = listOf(rel),
                        updatesDir = "/srv/updates",
                    ),
                )
            }
            vm.checkAppUpdate(manual = true)
            assertFalse(vm.uiState.value.appUpdate.checking)
            assertFalse(vm.uiState.value.appUpdate.upToDateFeedback)
            assertEquals("rel-250", vm.uiState.value.appUpdate.availableRelease?.releaseId)
            assertTrue(vm.uiState.value.appUpdate.shouldShowBanner)

            // 3. Structured error mapping
            client.checkHandler = { _, _, _, _ ->
                Result.failure(IllegalStateException(ProtocolConstants.ERR_UPDATE_INVALID_MANIFEST))
            }
            vm.checkAppUpdate(manual = true)
            assertFalse(vm.uiState.value.appUpdate.checking)
            val errSpec = vm.uiState.value.appUpdate.errorMessage as? UiMessageSpec.StringKeySpec
            assertEquals(SkeinStr.err_update_invalid_manifest, errSpec?.key)

            // Verify all 3 structured update error codes resolve cleanly in en-US and zh-CN
            listOf(
                ProtocolConstants.ERR_UPDATE_NOT_AVAILABLE to SkeinStr.err_update_not_available,
                ProtocolConstants.ERR_UPDATE_CHECKSUM_MISMATCH to SkeinStr.err_update_checksum_mismatch,
                ProtocolConstants.ERR_UPDATE_INVALID_MANIFEST to SkeinStr.err_update_invalid_manifest,
            ).forEach { (code, expectedKey) ->
                val spec = SkeinErrorLocalizer.fromErrorCode(code) as? UiMessageSpec.StringKeySpec
                assertEquals(expectedKey, spec?.key)
                assertTrue(SkeinStringCatalog.resolve("en-US", expectedKey).isNotBlank())
                assertTrue(SkeinStringCatalog.resolve("zh-CN", expectedKey).isNotBlank())
            }

            vm.close()
        }

    @Test
    fun `download lifecycle streams progress, invokes installer on ready, handles permission refresh, and cancels cleanly`() =
        runTest(StandardTestDispatcher()) {
            val rel = sampleRelease(releaseId = "rel-220", versionCode = 220L, sizeBytes = 10_000_000L)
            val host = HostState(
                host = HostInfo(id = "host-1", name = "devbox", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
                hostedUpdates = listOf(rel),
            )
            val client = FakeUpdateMobileClient(
                ClientBridgeState(snapshot = StateSnapshot(hosts = listOf(host))),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
                currentVersionCode = 100L,
                currentVersionName = "0.1.0",
                targetPlatform = ProtocolConstants.UPDATE_TARGET_ANDROID,
                updateDownloadPollIntervalMs = 150L,
            )
            runCurrent()
            assertEquals("rel-220", vm.uiState.value.appUpdate.availableRelease?.releaseId)

            // Queue progress transitions: 50% downloading -> verifying -> ready
            client.pollStateQueue.addLast(
                Result.success(
                    AppUpdateDownloadState(
                        hostId = "host-1",
                        target = ProtocolConstants.UPDATE_TARGET_ANDROID,
                        releaseId = "rel-220",
                        phase = ProtocolConstants.UPDATE_PHASE_DOWNLOADING,
                        downloadedBytes = 5_000_000L,
                        totalBytes = 10_000_000L,
                    ),
                ),
            )
            client.pollStateQueue.addLast(
                Result.success(
                    AppUpdateDownloadState(
                        hostId = "host-1",
                        target = ProtocolConstants.UPDATE_TARGET_ANDROID,
                        releaseId = "rel-220",
                        phase = ProtocolConstants.UPDATE_PHASE_VERIFYING,
                        downloadedBytes = 10_000_000L,
                        totalBytes = 10_000_000L,
                    ),
                ),
            )
            client.pollStateQueue.addLast(
                Result.success(
                    AppUpdateDownloadState(
                        hostId = "host-1",
                        target = ProtocolConstants.UPDATE_TARGET_ANDROID,
                        releaseId = "rel-220",
                        phase = ProtocolConstants.UPDATE_PHASE_READY,
                        downloadedBytes = 10_000_000L,
                        totalBytes = 10_000_000L,
                        localPath = "/cache/skein_updates/skein-android.apk",
                    ),
                ),
            )

            val installedPaths = mutableListOf<String>()
            vm.startAppUpdateDownload("/cache/skein_updates") { path ->
                installedPaths += path
                vm.onInstallOutcome(PlatformInstallResult.PermissionRequired)
            }
            runCurrent()
            assertEquals(ProtocolConstants.UPDATE_PHASE_DOWNLOADING, vm.uiState.value.appUpdate.download.phase)

            advanceTimeBy(150L)
            runCurrent()
            assertEquals(0.5f, vm.uiState.value.appUpdate.downloadProgressFraction ?: 0f, 0.01f)

            advanceTimeBy(150L)
            runCurrent()
            assertEquals(ProtocolConstants.UPDATE_PHASE_VERIFYING, vm.uiState.value.appUpdate.download.phase)

            advanceTimeBy(150L)
            runCurrent()
            assertEquals(ProtocolConstants.UPDATE_PHASE_READY, vm.uiState.value.appUpdate.download.phase)
            assertTrue(vm.uiState.value.appUpdate.isDownloadReady)
            assertEquals(listOf("/cache/skein_updates/skein-android.apk"), installedPaths)
            assertTrue(vm.uiState.value.appUpdate.needsInstallPermission)

            // Returning from Android Settings with permission granted clears needsInstallPermission
            vm.onInstallPermissionRefreshed(true)
            assertFalse(vm.uiState.value.appUpdate.needsInstallPermission)
            assertTrue(vm.uiState.value.appUpdate.isDownloadReady)

            // Install failure surfaces localized error message
            vm.onInstallOutcome(PlatformInstallResult.Failed("Activity not found"))
            val installErr = vm.uiState.value.appUpdate.errorMessage as? UiMessageSpec.StringKeySpec
            assertEquals(SkeinStr.update_install_failed, installErr?.key)

            // Starting a second download and cancelling mid-flight cancels polling & calls bridge
            client.pollStateQueue.clear()
            client.lastPollState = Result.success(
                AppUpdateDownloadState(
                    hostId = "host-1",
                    releaseId = "rel-220",
                    phase = ProtocolConstants.UPDATE_PHASE_DOWNLOADING,
                    downloadedBytes = 2_000_000L,
                    totalBytes = 10_000_000L,
                ),
            )
            vm.startAppUpdateDownload("/cache/skein_updates") {}
            runCurrent()
            assertEquals(ProtocolConstants.UPDATE_PHASE_DOWNLOADING, vm.uiState.value.appUpdate.download.phase)

            vm.cancelAppUpdateDownload()
            runCurrent()
            assertEquals(1, client.cancelDownloadCalls)
            assertEquals(ProtocolConstants.UPDATE_PHASE_CANCELLED, vm.uiState.value.appUpdate.download.phase)

            // Checksum mismatch terminal phase surfaces ERR_UPDATE_CHECKSUM_MISMATCH
            client.pollStateQueue.addLast(
                Result.success(
                    AppUpdateDownloadState(
                        hostId = "host-1",
                        releaseId = "rel-220",
                        phase = ProtocolConstants.UPDATE_PHASE_FAILED,
                        errorCode = ProtocolConstants.ERR_UPDATE_CHECKSUM_MISMATCH,
                        errorMessage = "sha256 mismatch",
                    ),
                ),
            )
            vm.startAppUpdateDownload("/cache/skein_updates") {}
            advanceTimeBy(150L)
            runCurrent()
            assertEquals(ProtocolConstants.UPDATE_PHASE_FAILED, vm.uiState.value.appUpdate.download.phase)
            assertEquals(
                SkeinStr.err_update_checksum_mismatch,
                (vm.uiState.value.appUpdate.errorMessage as? UiMessageSpec.StringKeySpec)?.key,
            )

            vm.close()
        }

    @Test
    fun `signing cert mismatch detection compares normalized SHA-256 digests accurately`() =
        runTest(UnconfinedTestDispatcher()) {
            val certA = "11".repeat(32)
            val certB = "22".repeat(32)
            val certAFormatted = "SHA256:" + "11:".repeat(31) + "11"

            val relWithCertA = sampleRelease(
                releaseId = "rel-cert-a",
                versionCode = 200L,
                signingCertSha256 = certAFormatted,
            )
            val host = HostState(
                host = HostInfo(id = "host-1", name = "devbox", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
                hostedUpdates = listOf(relWithCertA),
            )
            val client = FakeUpdateMobileClient(
                ClientBridgeState(snapshot = StateSnapshot(hosts = listOf(host))),
            )

            // Case 1: Installed cert differs -> signingCertMismatch == true
            val vmMismatch = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
                currentVersionCode = 100L,
                currentVersionName = "0.1.0",
                targetPlatform = ProtocolConstants.UPDATE_TARGET_ANDROID,
                installedSigningCertSha256Provider = { certB },
            )
            assertTrue(vmMismatch.uiState.value.appUpdate.signingCertMismatch)
            vmMismatch.close()

            // Case 2: Installed cert matches (ignoring sha256: prefix, colons & case) -> signingCertMismatch == false
            val vmMatch = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
                currentVersionCode = 100L,
                currentVersionName = "0.1.0",
                targetPlatform = ProtocolConstants.UPDATE_TARGET_ANDROID,
                installedSigningCertSha256Provider = { certA },
            )
            assertFalse(vmMatch.uiState.value.appUpdate.signingCertMismatch)
            vmMatch.close()

            // Case 3: Blank installed cert -> false; then runtime cert injection flips to true when unequal
            val vmRuntime = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
                currentVersionCode = 100L,
                currentVersionName = "0.1.0",
                targetPlatform = ProtocolConstants.UPDATE_TARGET_ANDROID,
            )
            assertFalse(vmRuntime.uiState.value.appUpdate.signingCertMismatch)
            vmRuntime.setInstalledSigningCertSha256(certB)
            assertTrue(vmRuntime.uiState.value.appUpdate.signingCertMismatch)
            vmRuntime.setInstalledSigningCertSha256(certA)
            assertFalse(vmRuntime.uiState.value.appUpdate.signingCertMismatch)

            // Case 4: Release without signing cert -> false
            client.updateSnapshot { snap ->
                snap.copy(
                    hosts = listOf(
                        host.copy(
                            hostedUpdates = listOf(sampleRelease(releaseId = "rel-no-cert", versionCode = 205L, signingCertSha256 = "")),
                        ),
                    ),
                )
            }
            vmRuntime.setInstalledSigningCertSha256(certB)
            assertFalse(vmRuntime.uiState.value.appUpdate.signingCertMismatch)
            vmRuntime.close()
        }

    @Test
    fun `all mobile self-update bilingual strings resolve cleanly in en-US and zh-CN`() {
        val keys = listOf(
            SkeinStr.err_update_not_available,
            SkeinStr.err_update_checksum_mismatch,
            SkeinStr.err_update_invalid_manifest,
            SkeinStr.update_banner_title,
            SkeinStr.update_banner_verifying,
            SkeinStr.update_banner_ready,
            SkeinStr.update_banner_permission_needed,
            SkeinStr.update_action_download,
            SkeinStr.update_action_install,
            SkeinStr.update_action_allow_install,
            SkeinStr.update_action_open_link,
            SkeinStr.update_action_cancel,
            SkeinStr.update_action_retry,
            SkeinStr.update_action_check,
            SkeinStr.update_checking,
            SkeinStr.update_up_to_date,
            SkeinStr.update_section_title,
            SkeinStr.update_current_build_label,
            SkeinStr.update_latest_build_label,
            SkeinStr.update_host_source_label,
            SkeinStr.update_ota_source_label,
            SkeinStr.update_no_package_hosted,
            SkeinStr.update_ios_external_hint,
            SkeinStr.update_signing_mismatch_warning,
        )
        keys.forEach { key ->
            val en = SkeinStringCatalog.resolve("en-US", key)
            val zh = SkeinStringCatalog.resolve("zh-CN", key)
            assertTrue("Missing en-US translation for $key", en.isNotBlank() && en != key)
            assertTrue("Missing zh-CN translation for $key", zh.isNotBlank() && zh != key)
        }

        assertTrue(SkeinStringCatalog.resolve("en-US", SkeinStr.update_banner_downloading, 42).contains("42%"))
        assertTrue(SkeinStringCatalog.resolve("zh-CN", SkeinStr.update_banner_downloading, 42).contains("42%"))
        assertTrue(SkeinStringCatalog.resolve("en-US", SkeinStr.update_banner_failed, "oops").contains("oops"))
        assertTrue(SkeinStringCatalog.resolve("zh-CN", SkeinStr.update_banner_failed, "oops").contains("oops"))
        assertTrue(SkeinStringCatalog.resolve("en-US", SkeinStr.update_available_summary, "0.2.0", "200", "devbox").contains("devbox"))
        assertTrue(SkeinStringCatalog.resolve("zh-CN", SkeinStr.update_available_summary, "0.2.0", "200", "devbox").contains("devbox"))
        assertTrue(SkeinStringCatalog.resolve("en-US", SkeinStr.update_install_failed, "err").contains("err"))
        assertTrue(SkeinStringCatalog.resolve("zh-CN", SkeinStr.update_install_failed, "err").contains("err"))
    }

    @Test
    fun `updatesUrl propagates from host snapshot and checkAppUpdate into AppUpdateUiState`() =
        runTest(UnconfinedTestDispatcher()) {
            val host = HostState(
                host = HostInfo(id = "h1", name = "mac-mini", mode = ProtocolConstants.TRANSPORT_LOCAL, connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
                updatesUrl = "http://192.168.31.9:8091",
            )
            val client = FakeUpdateMobileClient(
                ClientBridgeState(snapshot = StateSnapshot(hosts = listOf(host))),
            )
            val vm = SkeinAppViewModel(
                initialClient = client,
                tokenStore = InMemoryTokenStore(),
                prefs = InMemoryAppPreferences(),
                mainDispatcher = UnconfinedTestDispatcher(testScheduler),
            )
            runCurrent()
            assertEquals("http://192.168.31.9:8091", vm.uiState.value.appUpdate.updatesUrl)
            vm.close()
        }
}
