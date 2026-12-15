package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.UiMessageSpec
import io.github.xinghe98.skein.protocol.Capabilities
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.WorktreeInfo
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.state.SkeinToastItem
import io.github.xinghe98.skein.state.SkeinToastTone
import io.github.xinghe98.skein.state.defaultToastDurationMs
import io.github.xinghe98.skein.state.dismissToastById
import io.github.xinghe98.skein.state.enqueueToast
import io.github.xinghe98.skein.state.toUiActions
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.ui.components.resolveToastCardVerticalMetrics
import io.github.xinghe98.skein.ui.components.resolveToastVisuals
import io.github.xinghe98.skein.ui.theme.SkeinGeneratedTokens
import io.github.xinghe98.skein.ui.theme.WcagAaMinContrast
import io.github.xinghe98.skein.ui.theme.WcagNonTextMinContrast
import io.github.xinghe98.skein.ui.theme.contrastRatio
import io.github.xinghe98.skein.ui.theme.skeinColorsFor
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class ToastParityTest {

    @Test
    fun `default durations match single-source Zeron toast tokens`() {
        assertEquals(4000L, SkeinGeneratedTokens.ToastDurationNeutralMs)
        assertEquals(4000L, SkeinGeneratedTokens.ToastDurationInfoMs)
        assertEquals(4000L, SkeinGeneratedTokens.ToastDurationSuccessMs)
        assertEquals(7000L, SkeinGeneratedTokens.ToastDurationWarningMs)
        assertEquals(0L, SkeinGeneratedTokens.ToastDurationDangerMs)
        assertEquals(4, SkeinGeneratedTokens.ToastMaxVisible)

        assertEquals(SkeinGeneratedTokens.ToastDurationNeutralMs, defaultToastDurationMs(SkeinToastTone.NEUTRAL))
        assertEquals(SkeinGeneratedTokens.ToastDurationInfoMs, defaultToastDurationMs(SkeinToastTone.INFO))
        assertEquals(SkeinGeneratedTokens.ToastDurationSuccessMs, defaultToastDurationMs(SkeinToastTone.SUCCESS))
        assertEquals(SkeinGeneratedTokens.ToastDurationWarningMs, defaultToastDurationMs(SkeinToastTone.WARNING))
        assertEquals(SkeinGeneratedTokens.ToastDurationDangerMs, defaultToastDurationMs(SkeinToastTone.DANGER))
    }

    @Test
    fun `enqueueToast deduplicates by key and by content tuple while capping at maxVisible`() {
        val t1 = SkeinToastItem(
            id = 1L,
            title = UiMessageSpec.PlainText("Saved"),
            tone = SkeinToastTone.SUCCESS,
            durationMs = 4000L,
            key = "save-roles",
        )
        val (list1, eff1) = enqueueToast(emptyList(), t1)
        assertEquals(1, list1.size)
        assertEquals(0L, eff1.seq)

        // Same key refreshes in-place, keeps original id, bumps seq, updates title/body/tone
        val t1Updated = SkeinToastItem(
            id = 2L,
            title = UiMessageSpec.PlainText("Saved again"),
            body = UiMessageSpec.PlainText("All roles synced"),
            tone = SkeinToastTone.INFO,
            durationMs = 4000L,
            key = "save-roles",
        )
        val (list2, eff2) = enqueueToast(list1, t1Updated)
        assertEquals(1, list2.size)
        assertEquals(1L, eff2.id)
        assertEquals(1L, eff2.seq)
        assertEquals(UiMessageSpec.PlainText("Saved again"), list2.single().title)
        assertEquals(SkeinToastTone.INFO, list2.single().tone)

        // Keyless dedupe matches identical (title, body, tone)
        val keylessA = SkeinToastItem(
            id = 3L,
            title = UiMessageSpec.PlainText("Connection lost"),
            body = UiMessageSpec.PlainText("Retrying"),
            tone = SkeinToastTone.WARNING,
            durationMs = 7000L,
        )
        val (list3, _) = enqueueToast(list2, keylessA)
        assertEquals(2, list3.size)

        val keylessADup = keylessA.copy(id = 4L)
        val (list4, eff4) = enqueueToast(list3, keylessADup)
        assertEquals(2, list4.size)
        assertEquals(3L, eff4.id)
        assertEquals(1L, eff4.seq)

        // Different tone does NOT dedupe
        val keylessDiffTone = keylessA.copy(id = 5L, tone = SkeinToastTone.DANGER, durationMs = 0L)
        val (list5, _) = enqueueToast(list4, keylessDiffTone)
        assertEquals(3, list5.size)

        // Cap at ToastMaxVisible (4): adding 2 more evicts oldest (id=1)
        val (list6, _) = enqueueToast(
            list5,
            SkeinToastItem(id = 6L, title = UiMessageSpec.PlainText("Fourth"), durationMs = 4000L),
        )
        assertEquals(4, list6.size)
        val (list7, _) = enqueueToast(
            list6,
            SkeinToastItem(id = 7L, title = UiMessageSpec.PlainText("Fifth"), durationMs = 4000L),
        )
        assertEquals(SkeinGeneratedTokens.ToastMaxVisible, list7.size)
        assertEquals(listOf(3L, 5L, 6L, 7L), list7.map { it.id })

        val afterDismiss = dismissToastById(list7, 5L)
        assertEquals(listOf(3L, 6L, 7L), afterDismiss.map { it.id })
    }

    @Test
    fun `viewModel auto-dismisses neutral info success after 4s warning after 7s and keeps danger sticky`() =
        runTest(StandardTestDispatcher()) {
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(demoMode = true),
                demoClientFactory = { DemoPreviewBridgeClient() },
                scope = this,
            )
            runCurrent()

            val neutralId = vm.showToast(UiMessageSpec.PlainText("Neutral"), SkeinToastTone.NEUTRAL)
            val infoId = vm.showToast(UiMessageSpec.PlainText("Info"), SkeinToastTone.INFO)
            val successId = vm.showToast(UiMessageSpec.PlainText("Success"), SkeinToastTone.SUCCESS)
            val warningId = vm.showToast(UiMessageSpec.PlainText("Warning"), SkeinToastTone.WARNING)
            runCurrent()
            assertEquals(listOf(neutralId, infoId, successId, warningId), vm.uiState.value.toasts.map { it.id })
            assertEquals(UiMessageSpec.PlainText("Warning"), vm.uiState.value.bannerMessage)

            // At 3999ms all 4 remain visible
            advanceTimeBy(3999L)
            runCurrent()
            assertEquals(4, vm.uiState.value.toasts.size)

            // At 4000ms neutral/info/success expire; warning stays until 7000ms
            advanceTimeBy(1L)
            runCurrent()
            assertEquals(listOf(warningId), vm.uiState.value.toasts.map { it.id })
            assertEquals(UiMessageSpec.PlainText("Warning"), vm.uiState.value.bannerMessage)

            // At 6999ms warning still visible
            advanceTimeBy(2999L)
            runCurrent()
            assertEquals(listOf(warningId), vm.uiState.value.toasts.map { it.id })

            // At 7000ms warning expires and bannerMessage clears
            advanceTimeBy(1L)
            runCurrent()
            assertTrue(vm.uiState.value.toasts.isEmpty())
            assertNull(vm.uiState.value.bannerMessage)

            // Danger toast stays sticky indefinitely until manually dismissed
            val dangerId = vm.showToast(UiMessageSpec.PlainText("Host error"), SkeinToastTone.DANGER)
            runCurrent()
            advanceTimeBy(60_000L)
            runCurrent()
            assertEquals(listOf(dangerId), vm.uiState.value.toasts.map { it.id })
            assertEquals(UiMessageSpec.PlainText("Host error"), vm.uiState.value.bannerMessage)

            vm.dismissToast(dangerId)
            assertTrue(vm.uiState.value.toasts.isEmpty())
            assertNull(vm.uiState.value.bannerMessage)

            // Deduplicating an active toast restarts its auto-dismiss timer
            val dedupId = vm.showToast(UiMessageSpec.PlainText("Syncing"), SkeinToastTone.INFO, key = "sync")
            runCurrent()
            advanceTimeBy(3000L)
            runCurrent()
            val refreshedId = vm.showToast(UiMessageSpec.PlainText("Syncing"), SkeinToastTone.INFO, key = "sync")
            assertEquals(dedupId, refreshedId)
            assertEquals(1L, vm.uiState.value.toasts.single().seq)

            // 2000ms after refresh (5000ms since initial) -> still visible
            advanceTimeBy(2000L)
            runCurrent()
            assertEquals(1, vm.uiState.value.toasts.size)

            // 2000ms more (4000ms since refresh) -> dismissed
            advanceTimeBy(2000L)
            runCurrent()
            assertTrue(vm.uiState.value.toasts.isEmpty())

            vm.close()
        }

    @Test
    fun `viewModel routes semantic tones for success warning danger and supports dismissBanner and actions`() =
        runTest(StandardTestDispatcher()) {
            val host = HostState(
                host = HostInfo(id = "host-1", name = "dev-box", connected = true),
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val project = Project(id = "proj-1", hostId = "host-1", name = "skein", rootPath = "/repo/skein")
            val wtMain = WorktreeInfo(id = "wt-main", projectId = "proj-1", name = "main", branch = "main", isMain = true)
            val wtFeat = WorktreeInfo(id = "wt-feat", projectId = "proj-1", name = "feat", branch = "feat/toast", isMain = false)
            val sess = Session(
                id = "sess-1",
                hostId = "host-1",
                projectId = "proj-1",
                worktreeId = "wt-main",
                status = ProtocolConstants.SESSION_RUNNING,
                capabilities = Capabilities(supportsCancel = false),
            )
            val delegate = DemoPreviewBridgeClient()
            val demoClient = object : SkeinMobileClient by delegate {
                private val customState = MutableStateFlow(
                    ClientBridgeState(
                        snapshot = StateSnapshot(
                            hosts = listOf(host),
                            projects = listOf(project),
                            worktrees = mapOf(project.id to listOf(wtMain, wtFeat)),
                            sessions = mapOf(sess.id to sess),
                        ),
                    ),
                )
                override val state: StateFlow<ClientBridgeState> = customState.asStateFlow()

                override suspend fun listWorktrees(hostId: String, projectId: String): Result<List<WorktreeInfo>> =
                    Result.success(listOf(wtMain, wtFeat))

                override suspend fun moveSessionWorktree(
                    hostId: String,
                    sessionId: String,
                    worktreeId: String,
                    branch: String,
                    baseBranch: String,
                    createWorktree: Boolean,
                ): Result<Session> = Result.success(sess.copy(worktreeId = worktreeId.ifBlank { "wt-feat" }))
            }

            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { demoClient },
                scope = this,
            )
            val actions = vm.toUiActions()
            runCurrent()

            // 1. Validation warning: empty project path -> WARNING (7000ms)
            vm.openProject("host-1", "   ")
            runCurrent()
            val emptyPathToast = vm.uiState.value.toasts.lastOrNull()
            assertNotNull(emptyPathToast)
            assertEquals(SkeinToastTone.WARNING, emptyPathToast!!.tone)
            assertEquals(7000L, emptyPathToast.durationMs)
            assertEquals(UiMessageSpec.StringKeySpec(SkeinStr.project_err_empty_path), vm.uiState.value.bannerMessage)

            // 2. Validation warning: empty commit message -> WARNING
            vm.mergeWorktree("host-1", "proj-1", "wt-main", "feat/toast", "main", "squash", "   ")
            runCurrent()
            val mergeWarnToast = vm.uiState.value.toasts.lastOrNull()
            assertNotNull(mergeWarnToast)
            assertEquals(SkeinToastTone.WARNING, mergeWarnToast!!.tone)
            assertEquals(UiMessageSpec.StringKeySpec(SkeinStr.commit_validation_empty), mergeWarnToast.title)

            // 3. Worktree move success -> SUCCESS (4000ms)
            vm.moveSessionWorktree("sess-1", worktreeId = "wt-feat", createWorktree = false)
            runCurrent()
            val movedToast = vm.uiState.value.toasts.lastOrNull()
            assertNotNull(movedToast)
            assertEquals(SkeinToastTone.SUCCESS, movedToast!!.tone)
            assertEquals(4000L, movedToast.durationMs)
            assertEquals(
                UiMessageSpec.StringKeySpec(SkeinStr.toast_worktree_moved, listOf("feat/toast")),
                movedToast.title,
            )

            // 4. Capability error -> DANGER (0ms sticky)
            vm.cancelActiveTurn("sess-1")
            runCurrent()
            val dangerToast = vm.uiState.value.toasts.lastOrNull()
            assertNotNull(dangerToast)
            assertEquals(SkeinToastTone.DANGER, dangerToast!!.tone)
            assertEquals(0L, dangerToast.durationMs)
            assertEquals(
                UiMessageSpec.StringKeySpec(SkeinStr.err_capability_unsupported),
                vm.uiState.value.bannerMessage,
            )

            // 5. dismissBanner clears all toasts & bannerMessage
            vm.dismissBanner()
            assertTrue(vm.uiState.value.toasts.isEmpty())
            assertNull(vm.uiState.value.bannerMessage)

            // 6. SkeinUiActions onShowToast / onDismissToast bridge cleanly
            actions.onShowToast(
                UiMessageSpec.StringKeySpec(SkeinStr.backups_restored_toast, listOf("report.xlsx")),
                SkeinToastTone.SUCCESS,
            )
            runCurrent()
            val actionToast = vm.uiState.value.toasts.single()
            assertEquals(SkeinToastTone.SUCCESS, actionToast.tone)
            actions.onDismissToast(actionToast.id)
            assertTrue(vm.uiState.value.toasts.isEmpty())
            assertNull(vm.uiState.value.bannerMessage)

            vm.close()
        }

    @Test
    fun `toast card visuals satisfy WCAG 2_1 AA contrast across all 6 themes and all 5 tones`() {
        assertEquals(6, SkeinThemeId.entries.size)
        assertEquals(5, SkeinToastTone.entries.size)

        for (themeId in SkeinThemeId.entries) {
            val colors = skeinColorsFor(themeId)
            val tokens = colors.tokens
            for (tone in SkeinToastTone.entries) {
                val visuals = resolveToastVisuals(tone, colors, tokens)
                val titleRatio = contrastRatio(colors.text, visuals.containerColor)
                val bodyRatio = contrastRatio(colors.textMuted, visuals.containerColor)
                val iconRatio = contrastRatio(visuals.iconTint, visuals.containerColor)

                assertTrue(
                    "Theme ${themeId.id} tone $tone title contrast=${"%.2f".format(titleRatio)} must be >= $WcagAaMinContrast",
                    titleRatio >= WcagAaMinContrast,
                )
                assertTrue(
                    "Theme ${themeId.id} tone $tone body contrast=${"%.2f".format(bodyRatio)} must be >= $WcagAaMinContrast",
                    bodyRatio >= WcagAaMinContrast,
                )
                assertTrue(
                    "Theme ${themeId.id} tone $tone icon contrast=${"%.2f".format(iconRatio)} must be >= $WcagNonTextMinContrast",
                    iconRatio >= WcagNonTextMinContrast,
                )
            }
        }
    }

    @Test
    fun `toast card vertical metrics align leading icon first title line and dismiss button across font scales`() {
        for (lineHeight in listOf(20.dp, 26.dp, 32.dp, 38.dp)) {
            val m = resolveToastCardVerticalMetrics(titleLineHeight = lineHeight)
            val iconCenter = m.cardVerticalPadding + m.anchorHeight / 2f
            val titleFirstLineCenter = m.cardVerticalPadding + m.textVerticalInset + lineHeight / 2f
            val dismissCenter = m.cardVerticalPadding + m.anchorHeight / 2f

            assertEquals(
                "lineHeight=$lineHeight: title center must match icon center",
                iconCenter.value,
                titleFirstLineCenter.value,
                0.01f,
            )
            assertEquals(
                "lineHeight=$lineHeight: dismiss center must match title center",
                titleFirstLineCenter.value,
                dismissCenter.value,
                0.01f,
            )
            assertTrue(
                "lineHeight=$lineHeight: anchorHeight must keep >= 32dp touch target",
                m.anchorHeight >= 32.dp,
            )
            assertTrue(
                "lineHeight=$lineHeight: text top padding must remain >= 12dp",
                m.cardVerticalPadding + m.textVerticalInset >= 12.dp,
            )
        }
    }
}
