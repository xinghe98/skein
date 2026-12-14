package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.protocol.ContextAttachment
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.AppLanguage
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.state.deriveInitialSessionTitle
import io.github.xinghe98.skein.ui.screens.SessionSwipeActionButtonWidth
import io.github.xinghe98.skein.ui.screens.SessionSwipeDualRevealWidth
import io.github.xinghe98.skein.ui.screens.SessionSwipeOutcome
import io.github.xinghe98.skein.ui.screens.SessionSwipeOverscrollPadding
import io.github.xinghe98.skein.ui.screens.SessionSwipeSingleRevealWidth
import io.github.xinghe98.skein.ui.screens.clampSessionSwipeOffset
import io.github.xinghe98.skein.ui.screens.resolveSessionSwipeRelease
import io.github.xinghe98.skein.ui.theme.SkeinTokens
import io.github.xinghe98.skein.ui.theme.contrastRatio
import io.github.xinghe98.skein.ui.theme.skeinColorsFor
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class SessionAutoTitleAndSwipeTest {

    private data class RecordedCreateSession(
        val hostId: String,
        val projectId: String,
        val title: String,
        val locale: String,
    )

    private class RecordingSessionClient(
        initialState: ClientBridgeState,
    ) : SkeinMobileClient {
        private val _state = MutableStateFlow(initialState)
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()

        private val _issuedTokens = MutableSharedFlow<IssuedTokenEvent>(extraBufferCapacity = 8)
        override val issuedTokens: Flow<IssuedTokenEvent> = _issuedTokens.asSharedFlow()

        private val _securityAlerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 8)
        override val securityAlerts: Flow<SecurityAlertEvent> = _securityAlerts.asSharedFlow()

        val recordedCreates = mutableListOf<RecordedCreateSession>()
        val recordedLocales = mutableListOf<String>()

        override suspend fun restoreHosts(records: List<StoredHostRecord>) = Unit
        override suspend fun registerAndConnectPairing(bundleJson: String): Result<HostInfo> =
            Result.failure(UnsupportedOperationException())
        override suspend fun connectHost(hostId: String): Result<Unit> = Result.success(Unit)
        override suspend fun disconnectHost(hostId: String): Result<Unit> = Result.success(Unit)
        override suspend fun removeHost(hostId: String): Result<Unit> = Result.success(Unit)
        override suspend fun refreshSnapshot(): Result<Unit> = Result.success(Unit)
        override suspend fun fetchSessionDigest(hostId: String, sessionId: String): Result<SessionDigest> =
            Result.success(SessionDigest(sessionId = sessionId))
        override suspend fun startTurn(hostId: String, sessionId: String, prompt: String, clientMsgId: String): Result<String> =
            Result.success(clientMsgId.ifBlank { "cmsg-1" })
        override suspend fun steerTurn(hostId: String, sessionId: String, turnId: String, instruction: String, clientMsgId: String): Result<String> =
            Result.success(clientMsgId.ifBlank { "cmsg-1" })
        override suspend fun retryOptimistic(clientMsgId: String): Result<Unit> = Result.success(Unit)
        override suspend fun dismissOptimistic(clientMsgId: String): Boolean = false
        override suspend fun cancelTurn(hostId: String, sessionId: String, turnId: String): Result<Unit> = Result.success(Unit)
        override suspend fun respondApproval(hostId: String, sessionId: String, approvalId: String, decision: String, note: String): Result<Unit> =
            Result.success(Unit)

        override suspend fun createSessionAdvanced(
            hostId: String,
            projectId: String,
            worktreeId: String,
            worktreeBranch: String,
            baseBranch: String,
            title: String,
            harness: String,
            model: String,
            reasoningEffort: String,
            accessMode: String,
            createWorktree: Boolean,
            locale: String,
        ): Result<Session> {
            recordedCreates += RecordedCreateSession(
                hostId = hostId,
                projectId = projectId,
                title = title,
                locale = locale,
            )
            val created = Session(
                id = "sess-rec-${recordedCreates.size}",
                projectId = projectId,
                worktreeId = worktreeId,
                hostId = hostId,
                title = title,
                harness = harness.ifBlank { ProtocolConstants.HARNESS_CODEX },
                model = model,
                reasoningEffort = reasoningEffort,
                accessMode = accessMode.ifBlank { ProtocolConstants.ACCESS_FULL_AUTO },
            )
            _state.update { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        sessions = cur.snapshot.sessions + (created.id to created),
                    ),
                )
            }
            return Result.success(created)
        }

        override fun setLocale(localeTag: String) {
            recordedLocales += localeTag
        }

        override fun parsePairingPreview(rawJson: String): Result<PairingBundle> =
            Result.failure(UnsupportedOperationException())

        override fun close() = Unit
    }

    // --- deriveInitialSessionTitle tests ---

    @Test
    fun `deriveInitialSessionTitle cleans Chinese and English prompts identically to Layer 1`() {
        assertEquals(
            "渲染再优化一下，像文件链接应该是超链接形式",
            deriveInitialSessionTitle("渲染再优化一下，像文件链接应该是超链接形式", emptyList(), "zh-CN"),
        )
        assertEquals(
            "Fix SSH keepalive timeout on mobile reconnect",
            deriveInitialSessionTitle("Fix SSH keepalive timeout on mobile reconnect", emptyList(), "en-US"),
        )
        assertEquals(
            "排查 卡片 手势冲突问题",
            deriveInitialSessionTitle(
                """
                ```kotlin
                val ignored = 123
                ```
                ## > - **排查** `卡片` ~~手势~~冲突问题。顺便检查一下动画曲线
                """.trimIndent(),
                emptyList(),
                "zh-CN",
            ),
        )
        assertEquals(
            "Optimize session card swipe gesture",
            deriveInitialSessionTitle(
                "> - **Optimize** `session card` ~~swipe~~ gesture. Also check the archived bucket behavior.",
                emptyList(),
                "en-US",
            ),
        )
    }

    @Test
    fun `deriveInitialSessionTitle strips XML context tags and Markdown links cleanly`() {
        val xmlPrompt = "<context_attachment kind=\"peer_awareness\">ignored</context_attachment>" +
            "<skein_workspace_peers>peer list</skein_workspace_peers>" +
            "<skein_mentioned_session id=\"s1\">summary</skein_mentioned_session>" +
            "这个地方ui没有对齐，请重新设计"
        assertEquals(
            "这个地方ui没有对齐，请重新设计",
            deriveInitialSessionTitle(xmlPrompt, emptyList(), "zh-CN"),
        )

        val mdLinkPrompt = "优化 [ThreadTimelineScreen.kt](file:///C:/Users/demo/ThreadTimelineScreen.kt#L1618) 的渲染效果"
        assertEquals(
            "优化 ThreadTimelineScreen.…",
            deriveInitialSessionTitle(mdLinkPrompt, emptyList(), "zh-CN"),
        )

        val enMdLink = "Update [SessionsScreen.kt](file:///repo/SessionsScreen.kt(v2)) swipe row"
        assertEquals(
            "Update SessionsScreen.kt swipe row",
            deriveInitialSessionTitle(enMdLink, emptyList(), "en-US"),
        )
    }

    @Test
    fun `deriveInitialSessionTitle truncates CJK at 24 runes and Latin at 48 chars on word boundary`() {
        val longZh = "一二三四五六七八九十甲乙丙丁戊己庚辛壬癸子丑寅卯辰巳午未"
        val gotZh = deriveInitialSessionTitle(longZh, emptyList(), "zh-CN")
        assertTrue("Expected ellipsis on truncated CJK title, got: $gotZh", gotZh.endsWith("…"))
        assertEquals("一二三四五六七八九十甲乙丙丁戊己庚辛壬癸子丑寅卯…", gotZh)

        val longEn = "Implement bidirectional swipe actions across active and archived session cards cleanly"
        val gotEn = deriveInitialSessionTitle(longEn, emptyList(), "en-US")
        assertTrue("Expected ellipsis on truncated Latin title, got: $gotEn", gotEn.endsWith("…"))
        assertTrue("Expected Latin truncation <= 49 chars (48 + ellipsis), got ${gotEn.length}: $gotEn", gotEn.length <= 49)
        assertEquals("Implement bidirectional swipe actions across…", gotEn)

        val exactShortEn = "Short title without truncation"
        assertEquals(exactShortEn, deriveInitialSessionTitle(exactShortEn, emptyList(), "en-US"))
        assertFalse(deriveInitialSessionTitle(exactShortEn, emptyList(), "en-US").endsWith("…"))
    }

    @Test
    fun `deriveInitialSessionTitle handles attachment-only and empty fallbacks per locale`() {
        val fileAtt = listOf(ContextAttachment(kind = ProtocolConstants.ATTACHMENT_FILE, path = "apps/mobile/SessionsScreen.kt"))
        assertEquals("查看 SessionsScreen.kt", deriveInitialSessionTitle("", fileAtt, "zh-CN"))
        assertEquals("Inspect SessionsScreen.kt", deriveInitialSessionTitle("", fileAtt, "en-US"))

        val winFileAtt = listOf(ContextAttachment(kind = ProtocolConstants.ATTACHMENT_FILE, path = "C:\\repo\\pkg\\bridge.go"))
        assertEquals("查看 bridge.go", deriveInitialSessionTitle("   ", winFileAtt, "zh_CN.UTF-8"))
        assertEquals("Inspect bridge.go", deriveInitialSessionTitle("   ", winFileAtt, "en_US"))

        val sessionAtt = listOf(ContextAttachment(kind = ProtocolConstants.ATTACHMENT_SESSION, path = "sess-1"))
        assertEquals("协同会话", deriveInitialSessionTitle("", sessionAtt, "zh-CN"))
        assertEquals("Peer Session", deriveInitialSessionTitle("", sessionAtt, "en-US"))

        val otherAtt = listOf(ContextAttachment(kind = "image", path = ""))
        assertEquals("附件分析", deriveInitialSessionTitle("", otherAtt, "zh-CN"))
        assertEquals("Attachment Analysis", deriveInitialSessionTitle("", otherAtt, "en-US"))

        assertEquals("新建会话", deriveInitialSessionTitle("", emptyList(), "zh-CN"))
        assertEquals("New Thread", deriveInitialSessionTitle("", emptyList(), "en-US"))
    }

    // --- SkeinAppViewModel.submitDraftSession locale + clean title forwarding tests ---

    @Test
    fun `submitDraftSession forwards resolved locale and clean derived title for zh-CN and en-US`() =
        runTest(UnconfinedTestDispatcher()) {
            val baseSnapshot = StateSnapshot(
                hosts = listOf(
                    HostState(
                        host = HostInfo(id = "host-1", name = "devbox", connected = true),
                        phase = ProtocolConstants.PHASE_LIVE,
                    ),
                ),
                projects = listOf(
                    Project(id = "proj-1", hostId = "host-1", name = "skein", defaultBranch = "main"),
                ),
            )
            val client = RecordingSessionClient(ClientBridgeState(snapshot = baseSnapshot))
            val prefs = InMemoryAppPreferences()
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = prefs,
                liveClientFactory = { client },
                scope = this,
            )

            // 1. zh-CN language -> forwards "zh-CN" and clean derived title
            vm.setLanguage(AppLanguage.ZH_CN)
            vm.startDraftSession(hostId = "host-1", projectId = "proj-1")
            vm.submitDraftSession(
                promptOverride = "<context_attachment>meta</context_attachment>## 修复 [SessionsScreen.kt](file:///SessionsScreen.kt) 卡片右滑重命名",
            )

            assertEquals(1, client.recordedCreates.size)
            assertEquals("zh-CN", client.recordedCreates[0].locale)
            assertEquals("修复 SessionsScreen.kt 卡片右…", client.recordedCreates[0].title)

            // 2. en-US language -> forwards "en-US" and clean derived title
            vm.setLanguage(AppLanguage.EN_US)
            vm.startDraftSession(hostId = "host-1", projectId = "proj-1")
            vm.submitDraftSession(
                promptOverride = "> - **Refactor** [bridge.go](file:///pkg/mobile/bridge.go) locale forwarding",
            )

            assertEquals(2, client.recordedCreates.size)
            assertEquals("en-US", client.recordedCreates[1].locale)
            assertEquals("Refactor bridge.go locale forwarding", client.recordedCreates[1].title)

            vm.close()
        }

    // --- DemoPreviewBridgeClient localized default title tests ---

    @Test
    fun `DemoPreviewBridgeClient uses localized default title for zh-CN and en-US`() =
        runTest(UnconfinedTestDispatcher()) {
            val demo = DemoPreviewBridgeClient()

            // Explicit locale override on createSessionAdvanced
            val zhSess = demo.createSessionAdvanced(
                hostId = "host-devbox",
                projectId = "proj-skein",
                title = "",
                locale = "zh-CN",
            ).getOrThrow()
            assertEquals("新建会话", zhSess.title)

            val enSess = demo.createSessionAdvanced(
                hostId = "host-devbox",
                projectId = "proj-skein",
                title = "",
                locale = "en-US",
            ).getOrThrow()
            assertEquals("New Thread", enSess.title)

            // Fallback to activeLocale tracked via setLocale
            demo.setLocale("zh-CN")
            val zhViaActive = demo.createSessionAdvanced(
                hostId = "host-devbox",
                projectId = "proj-skein",
                title = "   ",
            ).getOrThrow()
            assertEquals("新建会话", zhViaActive.title)

            val zhViaBasic = demo.createSession(
                hostId = "host-devbox",
                projectId = "proj-skein",
                title = "",
            ).getOrThrow()
            assertEquals("新建会话", zhViaBasic.title)

            demo.setLocale("en-US")
            val enViaActive = demo.createSessionAdvanced(
                hostId = "host-devbox",
                projectId = "proj-skein",
                title = "",
            ).getOrThrow()
            assertEquals("New Thread", enViaActive.title)
        }

    // --- Session card swipe gesture math tests ---

    @Test
    fun `clampSessionSwipeOffset handles linear right reveal, overscroll damping, and left archive bounds`() {
        val reveal = 88f
        val maxRight = 112f
        val maxLeft = 148f

        // Linear pass-through within rename reveal width
        assertEquals(0f, clampSessionSwipeOffset(0f, reveal, maxRight, maxLeft, enableSwipeArchive = true), 0.001f)
        assertEquals(44f, clampSessionSwipeOffset(44f, reveal, maxRight, maxLeft, enableSwipeArchive = true), 0.001f)
        assertEquals(88f, clampSessionSwipeOffset(88f, reveal, maxRight, maxLeft, enableSwipeArchive = true), 0.001f)

        // Overscroll past reveal width is gently damped and capped at maxRight
        val damped = clampSessionSwipeOffset(108f, reveal, maxRight, maxLeft, enableSwipeArchive = true)
        assertTrue("Expected damped overscroll between reveal ($reveal) and raw (108), got $damped", damped > reveal && damped < 108f)
        assertEquals(reveal + 20f * 0.35f, damped, 0.001f)

        val cappedRight = clampSessionSwipeOffset(400f, reveal, maxRight, maxLeft, enableSwipeArchive = true)
        assertEquals(maxRight, cappedRight, 0.001f)

        // Left drag allowed when archive enabled, capped at -maxLeft
        assertEquals(-60f, clampSessionSwipeOffset(-60f, reveal, maxRight, maxLeft, enableSwipeArchive = true), 0.001f)
        assertEquals(-maxLeft, clampSessionSwipeOffset(-250f, reveal, maxRight, maxLeft, enableSwipeArchive = true), 0.001f)

        // Archived card (enableSwipeArchive = false): left drag strictly clamps to 0f, right drag still works!
        assertEquals(0f, clampSessionSwipeOffset(-80f, reveal, maxRight, maxLeft, enableSwipeArchive = false), 0.001f)
        assertEquals(72f, clampSessionSwipeOffset(72f, reveal, maxRight, maxLeft, enableSwipeArchive = false), 0.001f)
    }

    @Test
    fun `resolveSessionSwipeRelease resolves rename reveal, archive trigger, fling velocity, and archived guard`() {
        val reveal = 88f
        val archiveTrigger = 104f

        // Right swipe: past 42% threshold -> REVEAL_RENAME
        assertEquals(
            SessionSwipeOutcome.REVEAL_RENAME,
            resolveSessionSwipeRelease(
                offsetPx = reveal * 0.45f,
                velocityPxPerSec = 0f,
                renameRevealWidthPx = reveal,
                archiveTriggerWidthPx = archiveTrigger,
                enableSwipeArchive = true,
            ),
        )

        // Right swipe: below 42% with low velocity -> SETTLED
        assertEquals(
            SessionSwipeOutcome.SETTLED,
            resolveSessionSwipeRelease(
                offsetPx = reveal * 0.30f,
                velocityPxPerSec = 100f,
                renameRevealWidthPx = reveal,
                archiveTriggerWidthPx = archiveTrigger,
                enableSwipeArchive = true,
            ),
        )

        // Rightward fling past 16% with velocity > 420 -> REVEAL_RENAME
        assertEquals(
            SessionSwipeOutcome.REVEAL_RENAME,
            resolveSessionSwipeRelease(
                offsetPx = reveal * 0.20f,
                velocityPxPerSec = 520f,
                renameRevealWidthPx = reveal,
                archiveTriggerWidthPx = archiveTrigger,
                enableSwipeArchive = true,
            ),
        )

        // Leftward fling while rename is partially open -> SETTLED (closes smoothly)
        assertEquals(
            SessionSwipeOutcome.SETTLED,
            resolveSessionSwipeRelease(
                offsetPx = reveal * 0.65f,
                velocityPxPerSec = -550f,
                renameRevealWidthPx = reveal,
                archiveTriggerWidthPx = archiveTrigger,
                enableSwipeArchive = true,
            ),
        )

        // Left swipe (archive enabled): past trigger -> TRIGGER_ARCHIVE
        assertEquals(
            SessionSwipeOutcome.TRIGGER_ARCHIVE,
            resolveSessionSwipeRelease(
                offsetPx = -archiveTrigger,
                velocityPxPerSec = 0f,
                renameRevealWidthPx = reveal,
                archiveTriggerWidthPx = archiveTrigger,
                enableSwipeArchive = true,
            ),
        )

        // Leftward fling past 55% of trigger with velocity < -650 -> TRIGGER_ARCHIVE
        assertEquals(
            SessionSwipeOutcome.TRIGGER_ARCHIVE,
            resolveSessionSwipeRelease(
                offsetPx = -(archiveTrigger * 0.60f),
                velocityPxPerSec = -720f,
                renameRevealWidthPx = reveal,
                archiveTriggerWidthPx = archiveTrigger,
                enableSwipeArchive = true,
            ),
        )

        // Left swipe below trigger with slow velocity -> SETTLED
        assertEquals(
            SessionSwipeOutcome.SETTLED,
            resolveSessionSwipeRelease(
                offsetPx = -(archiveTrigger * 0.50f),
                velocityPxPerSec = -200f,
                renameRevealWidthPx = reveal,
                archiveTriggerWidthPx = archiveTrigger,
                enableSwipeArchive = true,
            ),
        )

        // Archived card (enableSwipeArchive = false):
        // Right swipe STILL resolves to REVEAL_RENAME!
        assertEquals(
            SessionSwipeOutcome.REVEAL_RENAME,
            resolveSessionSwipeRelease(
                offsetPx = reveal * 0.50f,
                velocityPxPerSec = 0f,
                renameRevealWidthPx = reveal,
                archiveTriggerWidthPx = archiveTrigger,
                enableSwipeArchive = false,
            ),
        )
        // Left swipe on archived card ALWAYS settles (never triggers archive)!
        assertEquals(
            SessionSwipeOutcome.SETTLED,
            resolveSessionSwipeRelease(
                offsetPx = -archiveTrigger * 1.2f,
                velocityPxPerSec = -900f,
                renameRevealWidthPx = reveal,
                archiveTriggerWidthPx = archiveTrigger,
                enableSwipeArchive = false,
            ),
        )
    }

    @Test
    fun `active dual-button swipe reveal uses 152dp reveal with 176dp overscroll while archived keeps 88dp and 112dp`() {
        assertEquals(76f, SessionSwipeActionButtonWidth.value, 0.001f)
        assertEquals(152f, SessionSwipeDualRevealWidth.value, 0.001f)
        assertEquals(88f, SessionSwipeSingleRevealWidth.value, 0.001f)
        assertEquals(24f, SessionSwipeOverscrollPadding.value, 0.001f)

        // Active card: 2 buttons [Pin/Unpin] [Rename] -> 152px reveal, 176px max right overscroll
        val activeReveal = SessionSwipeDualRevealWidth.value
        val activeMaxRight = (SessionSwipeDualRevealWidth + SessionSwipeOverscrollPadding).value
        val archiveTrigger = 104f
        val maxLeft = 148f

        assertEquals(152f, activeReveal, 0.001f)
        assertEquals(176f, activeMaxRight, 0.001f)

        // Linear tracking across both buttons up to 152f
        assertEquals(76f, clampSessionSwipeOffset(76f, activeReveal, activeMaxRight, maxLeft, enableSwipeArchive = true), 0.001f)
        assertEquals(152f, clampSessionSwipeOffset(152f, activeReveal, activeMaxRight, maxLeft, enableSwipeArchive = true), 0.001f)

        // Overscroll past 152f is damped at 0.35x and caps cleanly at 176f
        val activeDamped = clampSessionSwipeOffset(172f, activeReveal, activeMaxRight, maxLeft, enableSwipeArchive = true)
        assertEquals(152f + 20f * 0.35f, activeDamped, 0.001f)
        assertEquals(176f, clampSessionSwipeOffset(420f, activeReveal, activeMaxRight, maxLeft, enableSwipeArchive = true), 0.001f)

        // Release threshold (42% of 152 = 63.84f), rightward fling (> 16% = 24.32f), and leftward cancel fling
        assertEquals(
            SessionSwipeOutcome.REVEAL_RENAME,
            resolveSessionSwipeRelease(
                offsetPx = 66f,
                velocityPxPerSec = 0f,
                renameRevealWidthPx = activeReveal,
                archiveTriggerWidthPx = archiveTrigger,
                enableSwipeArchive = true,
            ),
        )
        assertEquals(
            SessionSwipeOutcome.SETTLED,
            resolveSessionSwipeRelease(
                offsetPx = 50f,
                velocityPxPerSec = 100f,
                renameRevealWidthPx = activeReveal,
                archiveTriggerWidthPx = archiveTrigger,
                enableSwipeArchive = true,
            ),
        )
        assertEquals(
            SessionSwipeOutcome.REVEAL_RENAME,
            resolveSessionSwipeRelease(
                offsetPx = 30f,
                velocityPxPerSec = 500f,
                renameRevealWidthPx = activeReveal,
                archiveTriggerWidthPx = archiveTrigger,
                enableSwipeArchive = true,
            ),
        )
        assertEquals(
            SessionSwipeOutcome.SETTLED,
            resolveSessionSwipeRelease(
                offsetPx = 120f,
                velocityPxPerSec = -500f,
                renameRevealWidthPx = activeReveal,
                archiveTriggerWidthPx = archiveTrigger,
                enableSwipeArchive = true,
            ),
        )

        // Archived card: single Reactivate button -> 88px reveal, 112px max right overscroll, left blocked
        val archivedReveal = SessionSwipeSingleRevealWidth.value
        val archivedMaxRight = (SessionSwipeSingleRevealWidth + SessionSwipeOverscrollPadding).value
        assertEquals(88f, archivedReveal, 0.001f)
        assertEquals(112f, archivedMaxRight, 0.001f)
        assertEquals(88f, clampSessionSwipeOffset(88f, archivedReveal, archivedMaxRight, maxLeft, enableSwipeArchive = false), 0.001f)
        assertEquals(112f, clampSessionSwipeOffset(300f, archivedReveal, archivedMaxRight, maxLeft, enableSwipeArchive = false), 0.001f)
        assertEquals(0f, clampSessionSwipeOffset(-120f, archivedReveal, archivedMaxRight, maxLeft, enableSwipeArchive = false), 0.001f)
    }

    @Test
    fun `swipe-right Pin, Rename, and archived Reactivate buttons pass WCAG AA contrast across all 6 themes`() {
        assertEquals(6, SkeinThemeId.entries.size)
        SkeinThemeId.entries.forEach { themeId ->
            val colors = skeinColorsFor(themeId)
            val pinRatio = contrastRatio(colors.accentText, colors.accent)
            assertTrue(
                "${themeId.name} Pin button (accentText on accent) ratio $pinRatio < 4.5",
                pinRatio >= 4.5,
            )
            val renameRatio = contrastRatio(colors.text, colors.surfaceHover)
            assertTrue(
                "${themeId.name} Rename button (text on surfaceHover) ratio $renameRatio < 4.5",
                renameRatio >= 4.5,
            )
            val reactivateBg = colors.tokens.statusDone
            val reactivateFg = SkeinTokens.contrastInk(reactivateBg)
            val reactivateRatio = contrastRatio(reactivateFg, reactivateBg)
            assertTrue(
                "${themeId.name} Reactivate button (contrastInk on statusDone) ratio $reactivateRatio < 4.5",
                reactivateRatio >= 4.5,
            )
        }
    }
}
