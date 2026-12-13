package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.AndroidLiveActivityBridge
import io.github.xinghe98.skein.bridge.AndroidLiveActivityCardModel
import io.github.xinghe98.skein.bridge.AndroidLiveActivityPhase
import io.github.xinghe98.skein.bridge.AndroidLiveActivityRenderer
import io.github.xinghe98.skein.bridge.AndroidLiveActivityRow
import io.github.xinghe98.skein.bridge.buildAndroidLiveActivityCardModel
import io.github.xinghe98.skein.bridge.dispatchLiveActivityToHost
import io.github.xinghe98.skein.protocol.LiveActivityRowDto
import io.github.xinghe98.skein.protocol.LiveActivitySnapshotDto
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.state.SkeinThemeId
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AndroidLiveActivityPresentationTest {

    private class RecordingRenderer : AndroidLiveActivityRenderer {
        val renderedModels = mutableListOf<AndroidLiveActivityCardModel>()
        var cancelCount: Int = 0

        override fun render(model: AndroidLiveActivityCardModel) {
            renderedModels += model
        }

        override fun cancel() {
            cancelCount++
        }
    }

    // -------------------------------------------------------------------------
    // 1. Single working thread (EN & ZH)
    // -------------------------------------------------------------------------

    @Test
    fun `single working thread formats EN and ZH card models with thread title summary and neutral styling`() {
        val row = AndroidLiveActivityRow(
            sessionId = "sess-build-1",
            phase = AndroidLiveActivityPhase.RUNNING,
            title = "Implement Fluid Cloud card",
            project = "skein",
            hostName = "devbox",
        )

        val en = buildAndroidLiveActivityCardModel(
            inputRows = listOf(row),
            active = true,
            locale = "en-US",
            isApi36OrHigher = true,
        )
        assertTrue(en.active)
        assertTrue(en.ongoing)
        assertEquals(AndroidLiveActivityPhase.RUNNING, en.phase)
        assertEquals("Implement Fluid Cloud card", en.summary)
        assertFalse(en.tintSummary)
        assertNull(en.subText)
        assertEquals("Working", en.chip)
        assertEquals("Working skein", en.plainBodyText())
        assertEquals("Working skein", en.plainFirstLineText())
        assertEquals("Open", en.primaryActionLabel)
        assertEquals("Dismiss", en.dismissActionLabel)
        assertEquals("skein://session/sess-build-1", en.deepLinkUri)
        assertEquals(0L, en.timeoutMs)

        val zh = buildAndroidLiveActivityCardModel(
            inputRows = listOf(row),
            active = true,
            locale = "zh-CN",
            isApi36OrHigher = true,
        )
        assertTrue(zh.active)
        assertTrue(zh.ongoing)
        assertEquals(AndroidLiveActivityPhase.RUNNING, zh.phase)
        assertEquals("Implement Fluid Cloud card", zh.summary)
        assertFalse(zh.tintSummary)
        assertNull(zh.subText)
        assertEquals("运行中", zh.chip)
        assertEquals("运行中 skein", zh.plainBodyText())
        assertEquals("打开", zh.primaryActionLabel)
        assertEquals("关闭", zh.dismissActionLabel)
        assertEquals("skein://session/sess-build-1", zh.deepLinkUri)
    }

    @Test
    fun `single working thread with blank title falls back safely for EN and ZH promotion`() {
        val blankRow = AndroidLiveActivityRow(
            sessionId = "sess-blank/id 1",
            phase = AndroidLiveActivityPhase.RUNNING,
            title = "   ",
            project = "skein",
            hostName = "devbox",
        )

        val en = buildAndroidLiveActivityCardModel(
            inputRows = listOf(blankRow),
            active = true,
            locale = "en-US",
            isApi36OrHigher = true,
        )
        assertEquals("Agent activity", en.summary)
        assertFalse(en.tintSummary)
        assertEquals("Working", en.chip)
        assertEquals("Working skein", en.plainBodyText())
        assertEquals("skein://session/sess-blank%2Fid%201", en.deepLinkUri)

        val zh = buildAndroidLiveActivityCardModel(
            inputRows = listOf(blankRow),
            active = true,
            locale = "zh-CN",
            isApi36OrHigher = true,
        )
        assertEquals("智能体动态", zh.summary)
        assertFalse(zh.tintSummary)
        assertEquals("运行中", zh.chip)
        assertEquals("运行中 skein", zh.plainBodyText())
    }

    // -------------------------------------------------------------------------
    // 2. Multi-thread working (EN & ZH)
    // -------------------------------------------------------------------------

    @Test
    fun `two working threads in same project use neutral summary and omit redundant trailing project`() {
        val rows = listOf(
            AndroidLiveActivityRow(
                sessionId = "s-1",
                phase = AndroidLiveActivityPhase.RUNNING,
                title = "First",
                project = "skein",
            ),
            AndroidLiveActivityRow(
                sessionId = "s-2",
                phase = AndroidLiveActivityPhase.RUNNING,
                title = "Second",
                project = "skein",
            ),
        )

        val en = buildAndroidLiveActivityCardModel(
            inputRows = rows,
            active = true,
            locale = "en-US",
            isApi36OrHigher = true,
        )
        assertEquals("2 live", en.chip)
        assertEquals("2 working", en.summary)
        assertFalse("Multi-row working summary must remain neutral", en.tintSummary)
        assertEquals("skein · 2 active", en.subText)
        assertEquals("Working First\nWorking Second", en.plainBodyText())
        assertTrue(en.lines.all { it.trailingProject.isEmpty() })
        assertEquals("Open", en.primaryActionLabel)
        assertEquals("Dismiss", en.dismissActionLabel)

        val zh = buildAndroidLiveActivityCardModel(
            inputRows = rows,
            active = true,
            locale = "zh-CN",
            isApi36OrHigher = true,
        )
        assertEquals("2 运行", zh.chip)
        assertEquals("2 个运行中", zh.summary)
        assertFalse("Multi-row working summary must remain neutral in ZH", zh.tintSummary)
        assertEquals("skein · 2 运行中", zh.subText)
        assertEquals("运行中 First\n运行中 Second", zh.plainBodyText())
        assertTrue(zh.lines.all { it.trailingProject.isEmpty() })
    }

    @Test
    fun `twelve active threads clamp chip badge to 9+ and cap display lines at 5`() {
        val twelveRows = (1..12).map { idx ->
            AndroidLiveActivityRow(
                sessionId = "s-$idx",
                phase = AndroidLiveActivityPhase.RUNNING,
                title = "Task $idx",
                project = "skein",
            )
        }

        val en = buildAndroidLiveActivityCardModel(
            inputRows = twelveRows,
            active = true,
            locale = "en-US",
            isApi36OrHigher = true,
        )
        assertEquals("9+ live", en.chip)
        assertEquals("12 working", en.summary)
        assertFalse(en.tintSummary)
        assertEquals("skein · 12 active", en.subText)
        assertEquals(5, en.lines.size)
        assertEquals("Task 1", en.lines.first().primaryText)
        assertEquals("Task 5", en.lines.last().primaryText)

        val zh = buildAndroidLiveActivityCardModel(
            inputRows = twelveRows,
            active = true,
            locale = "zh-CN",
            isApi36OrHigher = true,
        )
        assertEquals("9+ 运行", zh.chip)
        assertEquals("12 个运行中", zh.summary)
        assertEquals("skein · 12 运行中", zh.subText)
        assertEquals(5, zh.lines.size)
    }

    @Test
    fun `multi-project working rows omit project from subText and append trailing project per line`() {
        val rows = listOf(
            AndroidLiveActivityRow(
                sessionId = "s-1",
                phase = AndroidLiveActivityPhase.RUNNING,
                title = "Build daemon",
                project = "skein",
            ),
            AndroidLiveActivityRow(
                sessionId = "s-2",
                phase = AndroidLiveActivityPhase.RUNNING,
                title = "Sync relay",
                project = "alma-relay",
            ),
        )

        val en = buildAndroidLiveActivityCardModel(
            inputRows = rows,
            active = true,
            locale = "en-US",
            isApi36OrHigher = true,
        )
        assertEquals("2 live", en.chip)
        assertEquals("2 working", en.summary)
        assertFalse(en.tintSummary)
        assertEquals("2 active", en.subText)
        assertEquals("skein", en.lines[0].trailingProject)
        assertEquals("alma-relay", en.lines[1].trailingProject)
        assertEquals(
            "Working Build daemon · skein\nWorking Sync relay · alma-relay",
            en.plainBodyText(),
        )
    }

    // -------------------------------------------------------------------------
    // 3. Approval & Input priority rules
    // -------------------------------------------------------------------------

    @Test
    fun `approval plus working across two projects prioritizes approval with tinted summary and approvals deep link`() {
        val rows = listOf(
            AndroidLiveActivityRow(
                sessionId = "s-run",
                phase = AndroidLiveActivityPhase.RUNNING,
                title = "Run gradle tests",
                project = "skein",
            ),
            AndroidLiveActivityRow(
                sessionId = "s-appr",
                phase = AndroidLiveActivityPhase.APPROVAL,
                title = "Push release tag",
                project = "infra",
            ),
        )

        val en = buildAndroidLiveActivityCardModel(
            inputRows = rows,
            active = true,
            locale = "en-US",
            isApi36OrHigher = true,
        )
        assertEquals(AndroidLiveActivityPhase.APPROVAL, en.phase)
        assertEquals("1 needs you", en.summary)
        assertTrue(en.tintSummary)
        assertEquals("Approve", en.chip)
        assertEquals("Approve", en.primaryActionLabel)
        assertEquals("Dismiss", en.dismissActionLabel)
        assertEquals("skein://approvals", en.deepLinkUri)
        assertEquals("2 active", en.subText)
        assertEquals(AndroidLiveActivityPhase.APPROVAL, en.lines[0].statusPhase)
        assertEquals(AndroidLiveActivityPhase.RUNNING, en.lines[1].statusPhase)
        assertEquals(
            "Approval Push release tag · infra\nWorking Run gradle tests · skein",
            en.plainBodyText(),
        )

        val zh = buildAndroidLiveActivityCardModel(
            inputRows = rows,
            active = true,
            locale = "zh-CN",
            isApi36OrHigher = true,
        )
        assertEquals(AndroidLiveActivityPhase.APPROVAL, zh.phase)
        assertEquals("1 个需要你", zh.summary)
        assertTrue(zh.tintSummary)
        assertEquals("待审批", zh.chip)
        assertEquals("审批", zh.primaryActionLabel)
        assertEquals("关闭", zh.dismissActionLabel)
        assertEquals("skein://approvals", zh.deepLinkUri)
        assertEquals("2 运行中", zh.subText)
    }

    @Test
    fun `two attention rows order approval before input and pluralize need you`() {
        val rows = listOf(
            AndroidLiveActivityRow(
                sessionId = "s-input",
                phase = AndroidLiveActivityPhase.INPUT,
                title = "Pick migration strategy",
                project = "skein",
            ),
            AndroidLiveActivityRow(
                sessionId = "s-appr",
                phase = AndroidLiveActivityPhase.APPROVAL,
                title = "Approve force push",
                project = "skein",
            ),
        )

        val en = buildAndroidLiveActivityCardModel(
            inputRows = rows,
            active = true,
            locale = "en-US",
            isApi36OrHigher = true,
        )
        assertEquals(AndroidLiveActivityPhase.APPROVAL, en.phase)
        assertEquals("2 need you", en.summary)
        assertTrue(en.tintSummary)
        assertEquals("Approve", en.chip)
        assertEquals("Approve", en.primaryActionLabel)
        assertEquals("skein://approvals", en.deepLinkUri)
        assertEquals(AndroidLiveActivityPhase.APPROVAL, en.lines[0].statusPhase)
        assertEquals("Approve force push", en.lines[0].primaryText)
        assertEquals(AndroidLiveActivityPhase.INPUT, en.lines[1].statusPhase)
        assertEquals("Pick migration strategy", en.lines[1].primaryText)
    }

    @Test
    fun `input-only thread uses Answer chip action and session deep link in EN and ZH`() {
        val row = AndroidLiveActivityRow(
            sessionId = "sess-question-42",
            phase = AndroidLiveActivityPhase.INPUT,
            title = "Clarify target branch",
            project = "skein",
        )

        val en = buildAndroidLiveActivityCardModel(
            inputRows = listOf(row),
            active = true,
            locale = "en-US",
            isApi36OrHigher = true,
        )
        assertEquals(AndroidLiveActivityPhase.INPUT, en.phase)
        assertEquals("Clarify target branch", en.summary)
        assertFalse(en.tintSummary)
        assertEquals("Answer", en.chip)
        assertEquals("Answer", en.primaryActionLabel)
        assertEquals("Dismiss", en.dismissActionLabel)
        assertEquals("skein://session/sess-question-42", en.deepLinkUri)
        assertEquals("Input skein", en.plainBodyText())

        val zh = buildAndroidLiveActivityCardModel(
            inputRows = listOf(row),
            active = true,
            locale = "zh-CN",
            isApi36OrHigher = true,
        )
        assertEquals(AndroidLiveActivityPhase.INPUT, zh.phase)
        assertEquals("待回复", zh.chip)
        assertEquals("回复", zh.primaryActionLabel)
        assertEquals("关闭", zh.dismissActionLabel)
        assertEquals("skein://session/sess-question-42", zh.deepLinkUri)
        assertEquals("待回复 skein", zh.plainBodyText())
    }

    // -------------------------------------------------------------------------
    // 4. Terminal cards on API 36+ vs API < 36
    // -------------------------------------------------------------------------

    @Test
    fun `completed terminal card on API 36+ stays promoted ongoing with Done chip Dismiss action and tinted summary`() {
        val rows = listOf(
            AndroidLiveActivityRow(
                sessionId = "s-1",
                phase = AndroidLiveActivityPhase.COMPLETED,
                title = "Build mobile AAR",
                project = "skein",
            ),
            AndroidLiveActivityRow(
                sessionId = "s-2",
                phase = AndroidLiveActivityPhase.COMPLETED,
                title = "Run parity gate",
                project = "skein",
            ),
        )

        val en = buildAndroidLiveActivityCardModel(
            inputRows = rows,
            active = false,
            locale = "en-US",
            isApi36OrHigher = true,
        )
        assertFalse(en.active)
        assertTrue(en.ongoing)
        assertEquals(AndroidLiveActivityPhase.COMPLETED, en.phase)
        assertEquals("Done", en.chip)
        assertEquals("Dismiss", en.dismissActionLabel)
        assertNull(en.primaryActionLabel)
        assertEquals("All finished", en.summary)
        assertTrue(en.tintSummary)
        assertEquals("skein · 2 threads", en.subText)
        assertEquals(15L * 60L * 1000L, en.timeoutMs)

        val zh = buildAndroidLiveActivityCardModel(
            inputRows = rows,
            active = false,
            locale = "zh-CN",
            isApi36OrHigher = true,
        )
        assertFalse(zh.active)
        assertTrue(zh.ongoing)
        assertEquals(AndroidLiveActivityPhase.COMPLETED, zh.phase)
        assertEquals("已完成", zh.chip)
        assertEquals("关闭", zh.dismissActionLabel)
        assertNull(zh.primaryActionLabel)
        assertEquals("全部完成", zh.summary)
        assertTrue(zh.tintSummary)
        assertEquals("skein · 2 个会话", zh.subText)
    }

    @Test
    fun `partial failure terminal card on API 36+ surfaces Failed chip and failure count in EN and ZH`() {
        val rows = listOf(
            AndroidLiveActivityRow(
                sessionId = "s-ok",
                phase = AndroidLiveActivityPhase.COMPLETED,
                title = "Compile daemon",
                project = "skein",
            ),
            AndroidLiveActivityRow(
                sessionId = "s-fail",
                phase = AndroidLiveActivityPhase.FAILED,
                title = "Run UI lint",
                project = "skein",
            ),
        )

        val en = buildAndroidLiveActivityCardModel(
            inputRows = rows,
            active = false,
            locale = "en-US",
            isApi36OrHigher = true,
        )
        assertFalse(en.active)
        assertTrue(en.ongoing)
        assertEquals(AndroidLiveActivityPhase.FAILED, en.phase)
        assertEquals("Finished, 1 failed", en.summary)
        assertEquals("Failed", en.chip)
        assertTrue(en.tintSummary)
        assertNull(en.primaryActionLabel)
        assertEquals("Dismiss", en.dismissActionLabel)
        assertEquals(AndroidLiveActivityPhase.FAILED, en.lines[0].statusPhase)
        assertEquals(AndroidLiveActivityPhase.COMPLETED, en.lines[1].statusPhase)

        val zh = buildAndroidLiveActivityCardModel(
            inputRows = rows,
            active = false,
            locale = "zh-CN",
            isApi36OrHigher = true,
        )
        assertEquals(AndroidLiveActivityPhase.FAILED, zh.phase)
        assertEquals("已完成，1 个失败", zh.summary)
        assertEquals("失败", zh.chip)
        assertTrue(zh.tintSummary)
        assertNull(zh.primaryActionLabel)
        assertEquals("关闭", zh.dismissActionLabel)
    }

    @Test
    fun `completed terminal card on API below 36 is swipeable non-ongoing with no chip or actions`() {
        val rows = listOf(
            AndroidLiveActivityRow(
                sessionId = "s-1",
                phase = AndroidLiveActivityPhase.COMPLETED,
                title = "Build mobile AAR",
                project = "skein",
            ),
            AndroidLiveActivityRow(
                sessionId = "s-2",
                phase = AndroidLiveActivityPhase.COMPLETED,
                title = "Run parity gate",
                project = "skein",
            ),
        )

        val model = buildAndroidLiveActivityCardModel(
            inputRows = rows,
            active = false,
            locale = "en-US",
            isApi36OrHigher = false,
        )
        assertFalse(model.active)
        assertFalse(model.ongoing)
        assertNull(model.chip)
        assertNull(model.dismissActionLabel)
        assertNull(model.primaryActionLabel)
        assertEquals("All finished", model.summary)
        assertTrue(model.tintSummary)
    }

    // -------------------------------------------------------------------------
    // 5. AndroidLiveActivityBridge state machine
    // -------------------------------------------------------------------------

    @Test
    fun `zero-arg AndroidLiveActivityBridge tracks currentPayload and currentCardModel without crashing`() {
        val bridge = AndroidLiveActivityBridge()
        assertNull(bridge.currentPayload.value)
        assertNull(bridge.currentCardModel.value)

        val snap = activeSnapshot(
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-1",
                    hostName = "devbox",
                    projectName = "skein",
                    title = "Build bridge",
                    phase = ProtocolConstants.LIVE_PHASE_RUNNING,
                ),
            ),
        )
        bridge.sync(snap, SkeinThemeId.DUSK_DARK.id, "en-US")

        assertNotNull(bridge.currentPayload.value)
        assertEquals("s-1", bridge.currentPayload.value?.snapshot?.sessionId)
        assertEquals(SkeinThemeId.DUSK_DARK.id, bridge.currentPayload.value?.themeId)
        assertNotNull(bridge.currentCardModel.value)
        assertEquals("Build bridge", bridge.currentCardModel.value?.summary)
        assertEquals("Working skein", bridge.currentCardModel.value?.plainBodyText())

        bridge.end()
        assertNull(bridge.currentPayload.value)
        assertNull(bridge.currentCardModel.value)
    }

    @Test
    fun `bridge run-cycle tracking keeps finished thread visible as Done beneath remaining Working thread`() {
        val renderer = RecordingRenderer()
        val bridge = AndroidLiveActivityBridge(
            renderer = renderer,
            isApi36OrHigher = { true },
        )

        // Step 1: 2 working threads in the same project
        val twoWorking = activeSnapshot(
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-feature",
                    projectName = "skein",
                    title = "Build feature",
                    phase = ProtocolConstants.LIVE_PHASE_RUNNING,
                ),
                LiveActivityRowDto(
                    sessionId = "s-tests",
                    projectName = "skein",
                    title = "Write tests",
                    phase = ProtocolConstants.LIVE_PHASE_RUNNING,
                ),
            ),
        )
        bridge.sync(twoWorking, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(1, renderer.renderedModels.size)
        assertEquals("Working Build feature\nWorking Write tests", renderer.renderedModels.last().plainBodyText())

        // Step 2: s-tests finishes while s-feature is still running
        val oneWorking = activeSnapshot(
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-feature",
                    projectName = "skein",
                    title = "Build feature",
                    phase = ProtocolConstants.LIVE_PHASE_RUNNING,
                ),
            ),
        )
        bridge.sync(oneWorking, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(2, renderer.renderedModels.size)
        val updated = renderer.renderedModels.last()
        assertEquals("1 working", updated.summary)
        assertEquals("Working", updated.chip)
        assertEquals("skein · 1 active", updated.subText)
        assertEquals("Working Build feature\nDone Write tests", updated.plainBodyText())
        assertEquals(AndroidLiveActivityPhase.RUNNING, updated.lines[0].statusPhase)
        assertEquals(AndroidLiveActivityPhase.COMPLETED, updated.lines[1].statusPhase)
    }

    @Test
    fun `bridge deduplicates identical visual card models across repeated sync calls`() {
        val renderer = RecordingRenderer()
        val bridge = AndroidLiveActivityBridge(
            renderer = renderer,
            isApi36OrHigher = { true },
        )

        val snap1 = activeSnapshot(
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-1",
                    projectName = "skein",
                    title = "Compile project",
                    phase = ProtocolConstants.LIVE_PHASE_RUNNING,
                    updatedAtUnixMs = 1000L,
                ),
            ),
        ).copy(updatedAtUnixMs = 1000L)

        val snap2SameVisual = snap1.copy(
            activeTool = "gradle",
            updatedAtUnixMs = 2000L,
        )

        bridge.sync(snap1, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        bridge.sync(snap1, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        bridge.sync(snap2SameVisual, SkeinThemeId.DUSK_LIGHT.id, "en-US")

        assertEquals(1, renderer.renderedModels.size)
        assertEquals(0, renderer.cancelCount)
    }

    @Test
    fun `bridge handleDismiss cancels and suppresses remainder of run until next run re-arms`() {
        val renderer = RecordingRenderer()
        val bridge = AndroidLiveActivityBridge(
            renderer = renderer,
            isApi36OrHigher = { true },
        )
        bridge.setAppInForeground(false)

        val snapRun1 = activeSnapshot(
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-1",
                    projectName = "skein",
                    title = "Initial run",
                    phase = ProtocolConstants.LIVE_PHASE_RUNNING,
                ),
            ),
        )
        bridge.sync(snapRun1, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(1, renderer.renderedModels.size)

        // User dismisses current run
        bridge.handleDismiss()
        assertEquals(1, renderer.cancelCount)
        assertNull(bridge.currentCardModel.value)

        // Subsequent non-escalating RUNNING updates within the same run stay suppressed
        val snapRun1StillWorking = activeSnapshot(
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-1",
                    projectName = "skein",
                    title = "Initial run (step 2)",
                    phase = ProtocolConstants.LIVE_PHASE_RUNNING,
                ),
            ),
        )
        bridge.sync(snapRun1StillWorking, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(1, renderer.renderedModels.size)
        assertNull(bridge.currentCardModel.value)

        // Ending the dismissed run cleanly (even in background) does not show Done terminal card
        bridge.end(idleTerminalSnapshot(), SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(1, renderer.renderedModels.size)
        assertEquals(2, renderer.cancelCount)

        // New run automatically re-arms notifications
        val snapRun2 = activeSnapshot(
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-2",
                    projectName = "skein",
                    title = "Fresh run",
                    phase = ProtocolConstants.LIVE_PHASE_RUNNING,
                ),
            ),
        )
        bridge.sync(snapRun2, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(2, renderer.renderedModels.size)
        assertEquals("Fresh run", renderer.renderedModels.last().summary)
    }

    @Test
    fun `bridge dismiss during RUNNING escalates and re-shows when APPROVAL or INPUT arrives`() {
        val renderer = RecordingRenderer()
        val bridge = AndroidLiveActivityBridge(
            renderer = renderer,
            isApi36OrHigher = { true },
        )

        val runningSnap = activeSnapshot(
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-1",
                    projectName = "skein",
                    title = "Deploy service",
                    phase = ProtocolConstants.LIVE_PHASE_RUNNING,
                ),
            ),
        )
        bridge.sync(runningSnap, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(1, renderer.renderedModels.size)

        // Dismiss while running
        bridge.handleDismiss()
        assertEquals(1, renderer.cancelCount)
        assertNull(bridge.currentCardModel.value)

        // Escalates to APPROVAL -> clears dismiss and re-shows immediately!
        val approvalSnap = activeSnapshot(
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-1",
                    projectName = "skein",
                    title = "Deploy service",
                    phase = ProtocolConstants.LIVE_PHASE_WAITING_APPROVAL,
                ),
            ),
        )
        bridge.sync(approvalSnap, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(2, renderer.renderedModels.size)
        assertEquals(AndroidLiveActivityPhase.APPROVAL, renderer.renderedModels.last().phase)
        assertEquals("Approve", renderer.renderedModels.last().chip)

        // Now return to RUNNING, dismiss again, then escalate to INPUT -> re-shows!
        bridge.sync(runningSnap, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        bridge.handleDismiss()
        assertNull(bridge.currentCardModel.value)

        val inputSnap = activeSnapshot(
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-1",
                    projectName = "skein",
                    title = "Deploy service",
                    phase = ProtocolConstants.LIVE_PHASE_WAITING_INPUT,
                ),
            ),
        )
        bridge.sync(inputSnap, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(AndroidLiveActivityPhase.INPUT, renderer.renderedModels.last().phase)
        assertEquals("Answer", renderer.renderedModels.last().chip)
    }

    @Test
    fun `bridge dismiss during APPROVAL stays dismissed for same approval but re-shows when a NEW approval session arrives`() {
        val renderer = RecordingRenderer()
        val bridge = AndroidLiveActivityBridge(
            renderer = renderer,
            isApi36OrHigher = { true },
        )

        val approval1 = activeSnapshot(
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-appr-1",
                    projectName = "skein",
                    title = "Push release tag",
                    phase = ProtocolConstants.LIVE_PHASE_WAITING_APPROVAL,
                ),
            ),
        )
        bridge.sync(approval1, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(1, renderer.renderedModels.size)

        // User explicitly dismisses s-appr-1 approval
        bridge.handleDismiss()
        assertEquals(1, renderer.cancelCount)
        assertNull(bridge.currentCardModel.value)

        // Same approval + another RUNNING session stays dismissed
        val sameApprovalPlusRunning = activeSnapshot(
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-appr-1",
                    projectName = "skein",
                    title = "Push release tag",
                    phase = ProtocolConstants.LIVE_PHASE_WAITING_APPROVAL,
                ),
                LiveActivityRowDto(
                    sessionId = "s-run-2",
                    projectName = "skein",
                    title = "Compile tests",
                    phase = ProtocolConstants.LIVE_PHASE_RUNNING,
                ),
            ),
        )
        bridge.sync(sameApprovalPlusRunning, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(1, renderer.renderedModels.size)
        assertNull(bridge.currentCardModel.value)

        // A NEW approval session arrives -> re-shows!
        val newApproval = activeSnapshot(
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-appr-1",
                    projectName = "skein",
                    title = "Push release tag",
                    phase = ProtocolConstants.LIVE_PHASE_WAITING_APPROVAL,
                ),
                LiveActivityRowDto(
                    sessionId = "s-appr-2",
                    projectName = "infra",
                    title = "Rotate cluster secret",
                    phase = ProtocolConstants.LIVE_PHASE_WAITING_APPROVAL,
                ),
            ),
        )
        bridge.sync(newApproval, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(2, renderer.renderedModels.size)
        assertEquals(AndroidLiveActivityPhase.APPROVAL, renderer.renderedModels.last().phase)
        assertEquals("2 need you", renderer.renderedModels.last().summary)
    }

    @Test
    fun `bridge dismiss during RUNNING still surfaces background FAILED terminal card without surfacing unrelated historical errors`() {
        val renderer = RecordingRenderer()
        val bridge = AndroidLiveActivityBridge(
            renderer = renderer,
            isApi36OrHigher = { true },
        )
        bridge.setAppInForeground(false)

        val runningSnap = activeSnapshot(
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-build",
                    projectName = "skein",
                    title = "Build release binary",
                    phase = ProtocolConstants.LIVE_PHASE_RUNNING,
                ),
            ),
        )
        bridge.sync(runningSnap, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        bridge.handleDismiss()
        assertEquals(1, renderer.renderedModels.size)
        assertNull(bridge.currentCardModel.value)

        // Run actually fails in background -> MUST surface FAILED terminal card even though dismissed!
        val failedTerminal = LiveActivitySnapshotDto(
            active = false,
            sessionId = "s-build",
            projectName = "skein",
            title = "Build release binary",
            status = ProtocolConstants.LIVE_STATUS_ERROR,
            primaryPhase = ProtocolConstants.LIVE_PHASE_FAILED,
            failedCount = 1,
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-build",
                    projectName = "skein",
                    title = "Build release binary",
                    phase = ProtocolConstants.LIVE_PHASE_FAILED,
                ),
            ),
        )
        bridge.end(failedTerminal, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(2, renderer.renderedModels.size)
        val terminalCard = renderer.renderedModels.last()
        assertFalse(terminalCard.active)
        assertEquals(AndroidLiveActivityPhase.FAILED, terminalCard.phase)
        assertEquals("Failed", terminalCard.chip)
        assertEquals("Build release binary", terminalCard.summary)
    }

    @Test
    fun `bridge onNotificationTapped clears retained terminal card while keeping active card intact`() {
        val renderer = RecordingRenderer()
        val bridge = AndroidLiveActivityBridge(
            renderer = renderer,
            isApi36OrHigher = { true },
        )

        val activeSnap = activeSnapshot(
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-live",
                    projectName = "skein",
                    title = "Active job",
                    phase = ProtocolConstants.LIVE_PHASE_RUNNING,
                ),
            ),
        )
        bridge.sync(activeSnap, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(1, renderer.renderedModels.size)

        // Tapping while active MUST keep active card intact
        bridge.onNotificationTapped()
        assertEquals(0, renderer.cancelCount)
        assertNotNull(bridge.currentCardModel.value)

        // End in background to retain an Android 16 promoted terminal card
        bridge.setAppInForeground(false)
        bridge.end(idleTerminalSnapshot(), SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(2, renderer.renderedModels.size)
        assertFalse(bridge.currentCardModel.value!!.active)

        // Tapping the retained terminal card (even in split-screen / singleTop) immediately clears it
        bridge.onNotificationTapped()
        assertEquals(1, renderer.cancelCount)
        assertNull(bridge.currentCardModel.value)
    }

    @Test
    fun `bridge onForegroundServiceTimeout allows next resyncIfActive and identical sync to re-render`() {
        val renderer = RecordingRenderer()
        val bridge = AndroidLiveActivityBridge(
            renderer = renderer,
            isApi36OrHigher = { true },
        )

        val activeSnap = activeSnapshot(
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-long",
                    projectName = "skein",
                    title = "Long running eval",
                    phase = ProtocolConstants.LIVE_PHASE_RUNNING,
                ),
            ),
        )
        bridge.sync(activeSnap, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(1, renderer.renderedModels.size)

        // Identical sync is normally deduplicated
        bridge.sync(activeSnap, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(1, renderer.renderedModels.size)

        // Android 15+ FGS timeout clears lastRenderedModel
        bridge.onForegroundServiceTimeout()

        // Next identical sync re-renders cleanly
        bridge.sync(activeSnap, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(2, renderer.renderedModels.size)

        // Another FGS timeout followed by foreground return resyncIfActive re-renders cleanly
        bridge.onForegroundServiceTimeout()
        bridge.resyncIfActive()
        assertEquals(3, renderer.renderedModels.size)
    }

    @Test
    fun `bridge retains background Done card without false failure from historical error sessions and cancels on foreground`() {
        val renderer = RecordingRenderer()
        val bridge = AndroidLiveActivityBridge(
            renderer = renderer,
            isApi36OrHigher = { true },
        )

        val activeSnap = activeSnapshot(
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-current-ok",
                    projectName = "skein",
                    title = "Ship feature",
                    phase = ProtocolConstants.LIVE_PHASE_RUNNING,
                ),
            ),
        )
        bridge.sync(activeSnap, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(1, renderer.renderedModels.size)

        bridge.setAppInForeground(false)

        // Unrelated historical error session exists in terminalSnapshot with failedCount = 1
        val terminalWithUnrelatedError = LiveActivitySnapshotDto(
            active = false,
            sessionId = "s-historical-err",
            projectName = "other-repo",
            title = "Old failed build",
            status = ProtocolConstants.LIVE_STATUS_ERROR,
            primaryPhase = ProtocolConstants.LIVE_PHASE_FAILED,
            failedCount = 1,
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-historical-err",
                    projectName = "other-repo",
                    title = "Old failed build",
                    phase = ProtocolConstants.LIVE_PHASE_FAILED,
                ),
            ),
        )
        bridge.end(terminalWithUnrelatedError, SkeinThemeId.DUSK_LIGHT.id, "en-US")

        assertEquals(2, renderer.renderedModels.size)
        val retained = renderer.renderedModels.last()
        assertFalse(retained.active)
        assertTrue(retained.ongoing)
        assertEquals(AndroidLiveActivityPhase.COMPLETED, retained.phase)
        assertEquals("Done", retained.chip)
        assertEquals("Ship feature", retained.summary)
        assertEquals("Done skein", retained.plainBodyText())
        assertEquals(retained, bridge.currentCardModel.value)
        assertEquals(0, renderer.cancelCount)

        // Returning to foreground immediately cancels the retained terminal card
        bridge.setAppInForeground(true)
        assertEquals(1, renderer.cancelCount)
        assertNull(bridge.currentCardModel.value)
    }

    @Test
    fun `bridge retains background Failed card when an active run session actually fails and cancels on foreground`() {
        val renderer = RecordingRenderer()
        val bridge = AndroidLiveActivityBridge(
            renderer = renderer,
            isApi36OrHigher = { true },
        )

        val activeSnap = activeSnapshot(
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-1",
                    projectName = "skein",
                    title = "Build app",
                    phase = ProtocolConstants.LIVE_PHASE_RUNNING,
                ),
                LiveActivityRowDto(
                    sessionId = "s-2",
                    projectName = "skein",
                    title = "Run lint",
                    phase = ProtocolConstants.LIVE_PHASE_RUNNING,
                ),
            ),
        )
        bridge.sync(activeSnap, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        bridge.setAppInForeground(false)

        val terminalWithRunFailure = LiveActivitySnapshotDto(
            active = false,
            sessionId = "s-2",
            projectName = "skein",
            title = "Run lint",
            status = ProtocolConstants.LIVE_STATUS_ERROR,
            primaryPhase = ProtocolConstants.LIVE_PHASE_FAILED,
            failedCount = 1,
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-2",
                    projectName = "skein",
                    title = "Run lint",
                    phase = ProtocolConstants.LIVE_PHASE_FAILED,
                ),
            ),
        )
        bridge.end(terminalWithRunFailure, SkeinThemeId.DUSK_LIGHT.id, "en-US")

        assertEquals(2, renderer.renderedModels.size)
        val retained = renderer.renderedModels.last()
        assertFalse(retained.active)
        assertEquals(AndroidLiveActivityPhase.FAILED, retained.phase)
        assertEquals("Failed", retained.chip)
        assertEquals("Finished, 1 failed", retained.summary)
        assertEquals("Failed Run lint\nDone Build app", retained.plainBodyText())

        bridge.setAppInForeground(true)
        assertEquals(1, renderer.cancelCount)
        assertNull(bridge.currentCardModel.value)
    }

    @Test
    fun `bridge cancels immediately without lingering Done card when run ends in foreground`() {
        val renderer = RecordingRenderer()
        val bridge = AndroidLiveActivityBridge(
            renderer = renderer,
            isApi36OrHigher = { true },
        )
        bridge.setAppInForeground(true)

        val activeSnap = activeSnapshot(
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-fg",
                    projectName = "skein",
                    title = "Foreground task",
                    phase = ProtocolConstants.LIVE_PHASE_RUNNING,
                ),
            ),
        )
        bridge.sync(activeSnap, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(1, renderer.renderedModels.size)

        bridge.end(idleTerminalSnapshot(), SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(1, renderer.renderedModels.size)
        assertEquals(1, renderer.cancelCount)
        assertNull(bridge.currentCardModel.value)
    }

    @Test
    fun `bridge setEnabled false cancels active and retained cards ignores syncs and setEnabled true re-renders active run`() {
        val renderer = RecordingRenderer()
        val bridge = AndroidLiveActivityBridge(
            renderer = renderer,
            isApi36OrHigher = { true },
        )

        val activeSnap1 = activeSnapshot(
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-1",
                    projectName = "skein",
                    title = "Step one",
                    phase = ProtocolConstants.LIVE_PHASE_RUNNING,
                ),
            ),
        )
        bridge.sync(activeSnap1, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(1, renderer.renderedModels.size)

        // Dismiss then disable while active
        bridge.handleDismiss()
        assertEquals(1, renderer.cancelCount)

        bridge.setEnabled(false)
        assertEquals(2, renderer.cancelCount)
        assertNull(bridge.currentCardModel.value)

        // Further syncs while disabled do not render
        val activeSnap2 = activeSnapshot(
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-1",
                    projectName = "skein",
                    title = "Step two",
                    phase = ProtocolConstants.LIVE_PHASE_WAITING_APPROVAL,
                ),
            ),
        )
        bridge.sync(activeSnap2, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(1, renderer.renderedModels.size)

        // Re-enabling resets dismissal and immediately re-renders active run
        bridge.setEnabled(true)
        assertEquals(2, renderer.renderedModels.size)
        assertEquals(AndroidLiveActivityPhase.APPROVAL, renderer.renderedModels.last().phase)
        assertEquals("Step two", renderer.renderedModels.last().summary)

        // Also verify disabling cancels a retained background terminal card and does not resurrect it
        bridge.setAppInForeground(false)
        bridge.end(idleTerminalSnapshot(), SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(3, renderer.renderedModels.size)
        assertEquals("Done", renderer.renderedModels.last().chip)

        bridge.setEnabled(false)
        assertEquals(3, renderer.cancelCount)
        assertNull(bridge.currentCardModel.value)

        bridge.setEnabled(true)
        assertEquals(3, renderer.renderedModels.size)
        assertNull(bridge.currentCardModel.value)
    }

    @Test
    fun `bridge resyncIfActive forces re-render after permission grant and is no-op when inactive or dismissed`() {
        val renderer = RecordingRenderer()
        val bridge = AndroidLiveActivityBridge(
            renderer = renderer,
            isApi36OrHigher = { true },
        )

        // Inactive: no-op
        bridge.resyncIfActive()
        assertEquals(0, renderer.renderedModels.size)

        val activeSnap = activeSnapshot(
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-perm",
                    projectName = "skein",
                    title = "Waiting for permission",
                    phase = ProtocolConstants.LIVE_PHASE_RUNNING,
                ),
            ),
        )
        bridge.sync(activeSnap, SkeinThemeId.DUSK_LIGHT.id, "en-US")
        assertEquals(1, renderer.renderedModels.size)

        // Forced re-render even though card model did not change
        bridge.resyncIfActive()
        assertEquals(2, renderer.renderedModels.size)
        assertEquals(renderer.renderedModels[0], renderer.renderedModels[1])

        // Dismissed: resyncIfActive respects dismissal
        bridge.handleDismiss()
        bridge.resyncIfActive()
        assertEquals(2, renderer.renderedModels.size)
    }

    @Test
    fun `foreground host routing promotes ongoing runs falls back when OS blocks and detaches on completion`() {
        var fgsStarts = 0
        var fallbackPosts = 0
        var detachCalls = 0
        var allowFgsStart = true

        // 1. Ongoing run while FGS start is allowed promotes directly without fallback notify.
        dispatchLiveActivityToHost(
            ongoing = true,
            ensureForeground = {
                fgsStarts++
                allowFgsStart
            },
            fallbackNotify = { fallbackPosts++ },
            detachForeground = { detachCalls++ },
        )
        assertEquals(1, fgsStarts)
        assertEquals(0, fallbackPosts)
        assertEquals(0, detachCalls)

        // 2. Ongoing run when Android 12+ blocks background FGS start falls back to direct notify.
        allowFgsStart = false
        dispatchLiveActivityToHost(
            ongoing = true,
            ensureForeground = {
                fgsStarts++
                allowFgsStart
            },
            fallbackNotify = { fallbackPosts++ },
            detachForeground = { detachCalls++ },
        )
        assertEquals(2, fgsStarts)
        assertEquals(1, fallbackPosts)
        assertEquals(0, detachCalls)

        // 3. Terminal non-ongoing completion card detaches FGS to release locks and stop service.
        dispatchLiveActivityToHost(
            ongoing = false,
            ensureForeground = {
                fgsStarts++
                true
            },
            fallbackNotify = { fallbackPosts++ },
            detachForeground = { detachCalls++ },
        )
        assertEquals(2, fgsStarts)
        assertEquals(1, fallbackPosts)
        assertEquals(1, detachCalls)
    }

    // -------------------------------------------------------------------------
    // Test helpers
    // -------------------------------------------------------------------------

    private fun activeSnapshot(rows: List<LiveActivityRowDto>): LiveActivitySnapshotDto {
        val primary = rows.first()
        val attentionCount = rows.count {
            it.phase == ProtocolConstants.LIVE_PHASE_WAITING_APPROVAL ||
                it.phase == ProtocolConstants.LIVE_PHASE_WAITING_INPUT
        }
        val runningCount = rows.count { it.phase == ProtocolConstants.LIVE_PHASE_RUNNING }
        val status = if (attentionCount > 0) {
            ProtocolConstants.LIVE_STATUS_WAITING_APPROVAL
        } else {
            ProtocolConstants.LIVE_STATUS_RUNNING
        }
        return LiveActivitySnapshotDto(
            active = true,
            sessionId = primary.sessionId,
            hostName = primary.hostName,
            projectName = primary.projectName,
            title = primary.title,
            harness = primary.harness,
            status = status,
            pendingApprovalCount = attentionCount,
            runningSessionCount = runningCount,
            rows = rows,
            activeCount = rows.size,
            attentionCount = attentionCount,
            failedCount = 0,
            primaryPhase = primary.phase,
        )
    }

    private fun idleTerminalSnapshot(): LiveActivitySnapshotDto =
        LiveActivitySnapshotDto(
            active = false,
            status = ProtocolConstants.LIVE_STATUS_IDLE,
            primaryPhase = ProtocolConstants.LIVE_PHASE_COMPLETED,
        )
}
