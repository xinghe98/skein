package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.LocalProtocolRules
import io.github.xinghe98.skein.bridge.buildDigestsFromSnapshot
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.platform.ATTACHMENT_MAX_BYTES
import io.github.xinghe98.skein.platform.AttachmentTooLargeException
import io.github.xinghe98.skein.platform.ClipboardPasteResult
import io.github.xinghe98.skein.platform.PlatformClipboard
import io.github.xinghe98.skein.platform.buildUploadedContextAttachment
import io.github.xinghe98.skein.platform.detectSupportedImageMime
import io.github.xinghe98.skein.platform.ensureCanonicalImageFileName
import io.github.xinghe98.skein.platform.mergeComposerUploadedAttachments
import io.github.xinghe98.skein.protocol.ActivityItem
import io.github.xinghe98.skein.protocol.ActivitySummary
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.ContextAttachment
import io.github.xinghe98.skein.protocol.DiffFileStat
import io.github.xinghe98.skein.protocol.DiffUpdatedPayload
import io.github.xinghe98.skein.protocol.InlineAnnotation
import io.github.xinghe98.skein.protocol.OptimisticMessage
import io.github.xinghe98.skein.protocol.PeerMessage
import io.github.xinghe98.skein.protocol.PeerPresence
import io.github.xinghe98.skein.protocol.PlanStep
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.QuestionOption
import io.github.xinghe98.skein.protocol.QuestionPrompt
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionSourceContext
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.TokenUsage
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.protocol.TurnSummary
import io.github.xinghe98.skein.protocol.WorkLogPayload
import io.github.xinghe98.skein.protocol.WorktreeInfo
import io.github.xinghe98.skein.state.DraftSessionState
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.AutocompleteKind
import io.github.xinghe98.skein.ui.components.MentionHighlightOutputTransformation
import io.github.xinghe98.skein.ui.components.MentionLookup
import io.github.xinghe98.skein.ui.components.MentionRoleRef
import io.github.xinghe98.skein.ui.components.MentionSpanKind
import io.github.xinghe98.skein.ui.components.PeerDirection
import io.github.xinghe98.skein.ui.components.mentionSpanColor
import io.github.xinghe98.skein.ui.theme.skeinColorsFor
import io.github.xinghe98.skein.ui.components.PeerTurnTrigger
import io.github.xinghe98.skein.ui.components.buildQuestionAnswers
import io.github.xinghe98.skein.ui.components.detectAutocompleteTrigger
import io.github.xinghe98.skein.ui.components.formatPeerTriggerTag
import io.github.xinghe98.skein.ui.components.formatQueuedTurnPreview
import io.github.xinghe98.skein.ui.components.isLikelyPeerTurnPrompt
import io.github.xinghe98.skein.ui.components.isQuestionStepAnswered
import io.github.xinghe98.skein.ui.components.parsePeerTurnPrompt
import io.github.xinghe98.skein.ui.components.rankFileAutocompleteCandidates
import io.github.xinghe98.skein.ui.components.rankSessionAutocompleteCandidates
import io.github.xinghe98.skein.ui.components.resolvePeerCounterpart
import io.github.xinghe98.skein.ui.components.resolvePeerDirection
import io.github.xinghe98.skein.ui.components.resolvePeerKindLabelKey
import io.github.xinghe98.skein.ui.components.resolvePeerReplyContext
import io.github.xinghe98.skein.ui.components.resolveQueueTrayPresentation
import io.github.xinghe98.skein.ui.components.resolveRiskBoundaryStringKey
import io.github.xinghe98.skein.ui.components.synthesizePeerMessageFromTrigger
import io.github.xinghe98.skein.ui.components.windowedPlanSteps
import io.github.xinghe98.skein.ui.screens.AssistantHeaderVisual
import io.github.xinghe98.skein.ui.screens.CommitValidationError
import io.github.xinghe98.skein.ui.screens.ComposerPrimaryAction
import io.github.xinghe98.skein.ui.screens.MERGE_STRATEGY_REBASE_FF
import io.github.xinghe98.skein.ui.screens.MERGE_STRATEGY_SQUASH
import io.github.xinghe98.skein.ui.screens.ParentLineageInfo
import io.github.xinghe98.skein.ui.screens.TimelineDisplayItem
import io.github.xinghe98.skein.bridge.LocalPresenterRules
import io.github.xinghe98.skein.ui.screens.buildInterleavedTimelineItems
import io.github.xinghe98.skein.ui.screens.computeTimelineAutoScrollSignature
import io.github.xinghe98.skein.ui.screens.ensureUniqueTimelineDisplayKeys
import io.github.xinghe98.skein.ui.screens.formatThinkingElapsed
import io.github.xinghe98.skein.ui.screens.defaultSquashCommitMessage
import io.github.xinghe98.skein.ui.screens.resolveApprovalReasonStringKey
import io.github.xinghe98.skein.ui.screens.resolveAssistantHeaderVisual
import io.github.xinghe98.skein.ui.screens.resolveComposerActionPresentation
import io.github.xinghe98.skein.ui.screens.resolveDraftSubmittingOptimisticMessage
import io.github.xinghe98.skein.ui.screens.resolveParentLineage
import io.github.xinghe98.skein.ui.screens.validateLinearMergeMessage
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ThreadWorkspaceParityTest {

    @Test
    fun `multi-turn timeline interleaves user and assistant turns and preserves per-turn harness`() {
        val timeline = SessionTimeline(
            sessionId = "sess-multi",
            messages = listOf(
                TimelineMessage(
                    id = "u1",
                    seq = 1,
                    turnId = "turn-1",
                    role = ProtocolConstants.ROLE_USER,
                    content = "First prompt",
                    timestamp = "2026-12-06T01:00:00Z",
                ),
                TimelineMessage(
                    id = "a1",
                    seq = 2,
                    turnId = "turn-1",
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    harness = ProtocolConstants.HARNESS_CODEX,
                    content = "First answer",
                    timestamp = "2026-12-06T01:00:05Z",
                ),
                TimelineMessage(
                    id = "u2",
                    seq = 3,
                    turnId = "turn-2",
                    role = ProtocolConstants.ROLE_USER,
                    content = "Second prompt",
                    timestamp = "2026-12-06T01:01:00Z",
                ),
                TimelineMessage(
                    id = "a2",
                    seq = 4,
                    turnId = "turn-2",
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    harness = ProtocolConstants.HARNESS_AGY,
                    content = "Second answer after harness switch",
                    timestamp = "2026-12-06T01:01:05Z",
                ),
            ),
        )

        val items = buildInterleavedTimelineItems(
            timeline = timeline,
            sessionHarness = ProtocolConstants.HARNESS_AGY,
        )

        assertEquals(4, items.size)
        assertTrue(items[0] is TimelineDisplayItem.UserTurnItem)
        assertEquals("u1", (items[0] as TimelineDisplayItem.UserTurnItem).message.id)

        val turn1 = items[1] as TimelineDisplayItem.AssistantTurnBlock
        assertEquals("turn-1", turn1.turnId)
        assertEquals(ProtocolConstants.HARNESS_CODEX, turn1.harness)
        assertEquals("First answer", turn1.message?.content)

        assertTrue(items[2] is TimelineDisplayItem.UserTurnItem)
        assertEquals("u2", (items[2] as TimelineDisplayItem.UserTurnItem).message.id)

        val turn2 = items[3] as TimelineDisplayItem.AssistantTurnBlock
        assertEquals("turn-2", turn2.turnId)
        assertEquals(ProtocolConstants.HARNESS_AGY, turn2.harness)
        assertEquals("Second answer after harness switch", turn2.message?.content)
    }

    @Test
    fun `turn 2 thought or tool before first assistant delta synthesizes streaming placeholder`() {
        val timeline = SessionTimeline(
            sessionId = "sess-placeholder",
            messages = listOf(
                TimelineMessage(id = "u1", seq = 1, turnId = "turn-1", role = ProtocolConstants.ROLE_USER, content = "Run audit"),
                TimelineMessage(
                    id = "a1",
                    seq = 2,
                    turnId = "turn-1",
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    harness = ProtocolConstants.HARNESS_CODEX,
                    content = "Audit passed.",
                ),
                TimelineMessage(id = "u2", seq = 5, turnId = "turn-2", role = ProtocolConstants.ROLE_USER, content = "Now fix lint"),
            ),
            thoughts = listOf(
                ThoughtBlock(thoughtId = "th-2", seq = 6, turnId = "turn-2", content = "Inspecting lint rules...", completed = false),
            ),
            toolCalls = listOf(
                ToolCallState(toolCallId = "tc-2", seq = 7, turnId = "turn-2", name = "grep", status = "running"),
            ),
            workLog = listOf(
                WorkLogPayload(entryId = "wl-sub", kind = "subagent", title = "Lint Scout", status = "running"),
                WorkLogPayload(entryId = "wl-read", kind = "read", title = "Read tokens.kt", status = "done"),
            ),
        )

        val items = buildInterleavedTimelineItems(
            timeline = timeline,
            sessionHarness = ProtocolConstants.HARNESS_OMP,
            isSessionRunning = true,
        )

        assertEquals(4, items.size)
        val turn1 = items[1] as TimelineDisplayItem.AssistantTurnBlock
        assertEquals("turn-1", turn1.turnId)
        assertTrue(turn1.thoughts.isEmpty())

        val turn2 = items[3] as TimelineDisplayItem.AssistantTurnBlock
        assertEquals("turn-2", turn2.turnId)
        assertTrue(turn2.isSyntheticPlaceholder)
        assertTrue(turn2.isStreaming)
        assertNull(turn2.message)
        assertEquals(1, turn2.thoughts.size)
        assertEquals(1, turn2.activeToolCalls.size)
        assertEquals(1, turn2.pinnedSubagents.size)
        assertEquals("Lint Scout", turn2.pinnedSubagents.first().title)
    }

    @Test
    fun `peer messages interleave chronologically between turns`() {
        val timeline = SessionTimeline(
            sessionId = "sess-peer",
            messages = listOf(
                TimelineMessage(
                    id = "u1",
                    seq = 1,
                    turnId = "t1",
                    role = ProtocolConstants.ROLE_USER,
                    content = "Start",
                    timestamp = "2026-12-06T01:00:00Z",
                ),
                TimelineMessage(
                    id = "a1",
                    seq = 2,
                    turnId = "t1",
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    content = "Working",
                    timestamp = "2026-12-06T01:00:10Z",
                ),
                TimelineMessage(
                    id = "u2",
                    seq = 5,
                    turnId = "t2",
                    role = ProtocolConstants.ROLE_USER,
                    content = "Continue",
                    timestamp = "2026-12-06T01:02:00Z",
                ),
            ),
            peerMessages = listOf(
                PeerMessage(
                    id = "pm-1",
                    projectId = "proj-1",
                    fromSessionId = "sess-sibling",
                    fromTitle = "Sibling",
                    kind = ProtocolConstants.PEER_MSG_ALERT,
                    body = "Touching shared tokens file",
                    deliveredSeq = 3,
                    createdAt = "2026-12-06T01:01:00Z",
                ),
            ),
        )

        val items = buildInterleavedTimelineItems(
            timeline = timeline,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
        )

        assertEquals(4, items.size)
        assertTrue(items[0] is TimelineDisplayItem.UserTurnItem)
        assertTrue(items[1] is TimelineDisplayItem.AssistantTurnBlock)
        assertTrue(items[2] is TimelineDisplayItem.PeerMessageItem)
        assertEquals("pm-1", (items[2] as TimelineDisplayItem.PeerMessageItem).peerMessage.id)
        assertTrue(items[3] is TimelineDisplayItem.UserTurnItem)
    }

    @Test
    fun `windowedPlanSteps keeps 6 or fewer steps and windows larger plans around active step`() {
        val sixSteps = (1..6).map { PlanStep(id = "s$it", title = "Step $it", status = "pending") }
        assertEquals(6, windowedPlanSteps(sixSteps).size)

        val nineSteps = (1..9).map { idx ->
            val status = when {
                idx < 5 -> ProtocolConstants.PLAN_DONE
                idx == 5 -> ProtocolConstants.PLAN_IN_PROGRESS
                else -> ProtocolConstants.PLAN_PENDING
            }
            PlanStep(id = "s$idx", title = "Step $idx", status = status)
        }
        val window = windowedPlanSteps(nineSteps)
        assertEquals(listOf("s4", "s5", "s6"), window.map { it.id })
    }

    @Test
    fun `composer autocomplete detects at-file and slash-command triggers and prioritizes modified files`() {
        val atTrigger = detectAutocompleteTrigger("Inspect @bridge")
        assertEquals(AutocompleteKind.FILES, atTrigger.kind)
        assertEquals("bridge", atTrigger.query)

        val slashTrigger = detectAutocompleteTrigger("/review")
        assertEquals(AutocompleteKind.COMMANDS, slashTrigger.kind)
        assertEquals("review", slashTrigger.query)

        val noneTrigger = detectAutocompleteTrigger("hello world")
        assertEquals(AutocompleteKind.NONE, noneTrigger.kind)

        val ranked = rankFileAutocompleteCandidates(
            worktreeFiles = listOf("pkg/mobile/bridge.go", "apps/mobile/BridgeHelper.kt", "docs/readme.md"),
            modifiedFiles = setOf("pkg/mobile/bridge.go"),
            query = "bridge",
        )
        assertEquals(2, ranked.size)
        assertEquals("pkg/mobile/bridge.go", ranked[0].path)
        assertTrue(ranked[0].modified)
        assertFalse(ranked[1].modified)
    }

    @Test
    fun `commit validation blocks empty and bare Merge branch squash titles`() {
        assertEquals(CommitValidationError.EMPTY, validateLinearMergeMessage(MERGE_STRATEGY_SQUASH, "   "))
        assertEquals(
            CommitValidationError.BARE_MERGE_TITLE,
            validateLinearMergeMessage(MERGE_STRATEGY_SQUASH, "Merge branch 'feat/x' into main"),
        )
        assertEquals(
            CommitValidationError.BARE_MERGE_TITLE,
            validateLinearMergeMessage(MERGE_STRATEGY_SQUASH, "merge branch feat/kmp"),
        )
        assertEquals(
            CommitValidationError.NONE,
            validateLinearMergeMessage(MERGE_STRATEGY_SQUASH, "feat(mobile): add kmp parity"),
        )
        assertEquals(
            CommitValidationError.NONE,
            validateLinearMergeMessage(MERGE_STRATEGY_REBASE_FF, ""),
        )
        assertEquals("feat(skein): Fix timeline", defaultSquashCommitMessage("skein", "Fix timeline"))
    }

    @Test
    fun `queue tray and composer auto-queue rules hide steer now and use queue verb on running non-steerable sessions`() {
        // Running + !canSteer + supportsCancel=true: enables Interrupt & send promote, keeps auto-steer hint & Queue verb
        val noSteerTray = resolveQueueTrayPresentation(isRunning = true, canSteer = false, supportsCancel = true)
        assertTrue(noSteerTray.canPromote)
        assertTrue(noSteerTray.showSteerNowAction)
        assertTrue(noSteerTray.isInterruptMode)
        assertTrue(noSteerTray.showAutoSteerHint)
        assertTrue(noSteerTray.steerNowEnabled)
        assertTrue(noSteerTray.removeEnabled)

        // Running + !canSteer + supportsCancel=false: hides promote button, shows auto-steer hint
        val noCancelTray = resolveQueueTrayPresentation(isRunning = true, canSteer = false, supportsCancel = false)
        assertFalse(noCancelTray.canPromote)
        assertFalse(noCancelTray.showSteerNowAction)
        assertFalse(noCancelTray.isInterruptMode)
        assertTrue(noCancelTray.showAutoSteerHint)
        assertFalse(noCancelTray.steerNowEnabled)
        assertTrue(noCancelTray.removeEnabled)

        val noSteerComposer = resolveComposerActionPresentation(isRunning = true, canSteer = false)
        assertEquals(ComposerPrimaryAction.QUEUE, noSteerComposer.mode)
        assertEquals(SkeinStr.composer_action_queue, noSteerComposer.primaryLabelKey)
        assertEquals(SkeinStr.composer_placeholder_auto_steer, noSteerComposer.placeholderKey)
        assertFalse(noSteerComposer.showSecondaryQueueAction)
        assertTrue(noSteerComposer.showAutoSteerHint)

        // Running + canSteer: show Steer now in tray, no auto-steer hint, Steer primary + Queue secondary
        val steerTray = resolveQueueTrayPresentation(isRunning = true, canSteer = true)
        assertTrue(steerTray.canPromote)
        assertTrue(steerTray.showSteerNowAction)
        assertFalse(steerTray.showAutoSteerHint)
        assertTrue(steerTray.steerNowEnabled)
        assertTrue(steerTray.removeEnabled)

        val steerComposer = resolveComposerActionPresentation(isRunning = true, canSteer = true)
        assertEquals(ComposerPrimaryAction.STEER, steerComposer.mode)
        assertEquals(SkeinStr.timeline_action_steer, steerComposer.primaryLabelKey)
        assertEquals(SkeinStr.timeline_composer_steer_placeholder, steerComposer.placeholderKey)
        assertTrue(steerComposer.showSecondaryQueueAction)
        assertFalse(steerComposer.showAutoSteerHint)

        // Idle + !canSteer: standard Send mode and promote allowed
        val idleTray = resolveQueueTrayPresentation(isRunning = false, canSteer = false)
        assertTrue(idleTray.canPromote)
        assertTrue(idleTray.showSteerNowAction)
        assertFalse(idleTray.showAutoSteerHint)
        assertTrue(idleTray.steerNowEnabled)
        assertTrue(idleTray.removeEnabled)

        val idleComposer = resolveComposerActionPresentation(isRunning = false, canSteer = false)
        assertEquals(ComposerPrimaryAction.SEND, idleComposer.mode)
        assertEquals(SkeinStr.timeline_action_send, idleComposer.primaryLabelKey)
        assertEquals(SkeinStr.timeline_composer_placeholder, idleComposer.placeholderKey)
        assertFalse(idleComposer.showSecondaryQueueAction)
        assertFalse(idleComposer.showAutoSteerHint)
    }

    @Test
    fun `queue tray sync lockout disables both steer now and remove actions`() {
        val syncingSteerTray = resolveQueueTrayPresentation(
            isRunning = true,
            canSteer = true,
            isHostSyncing = true,
        )
        assertTrue(syncingSteerTray.showSteerNowAction)
        assertFalse(syncingSteerTray.steerNowEnabled)
        assertFalse(syncingSteerTray.removeEnabled)

        val syncingNoSteerTray = resolveQueueTrayPresentation(
            isRunning = true,
            canSteer = false,
            isHostSyncing = true,
            supportsCancel = true,
        )
        assertTrue(syncingNoSteerTray.showSteerNowAction)
        assertTrue(syncingNoSteerTray.isInterruptMode)
        assertTrue(syncingNoSteerTray.showAutoSteerHint)
        assertFalse(syncingNoSteerTray.steerNowEnabled)
        assertFalse(syncingNoSteerTray.removeEnabled)

        val syncingNoCancelTray = resolveQueueTrayPresentation(
            isRunning = true,
            canSteer = false,
            isHostSyncing = true,
            supportsCancel = false,
        )
        assertFalse(syncingNoCancelTray.showSteerNowAction)
        assertTrue(syncingNoCancelTray.showAutoSteerHint)
        assertFalse(syncingNoCancelTray.steerNowEnabled)
        assertFalse(syncingNoCancelTray.removeEnabled)

        val syncingIdleTray = resolveQueueTrayPresentation(
            isRunning = false,
            canSteer = false,
            isHostSyncing = true,
        )
        assertTrue(syncingIdleTray.showSteerNowAction)
        assertFalse(syncingIdleTray.steerNowEnabled)
        assertFalse(syncingIdleTray.removeEnabled)
    }

    @Test
    fun `draft submission projects pending user prompt as normal optimistic chat bubble`() {
        val attachment = ContextAttachment(kind = "file", path = "apps/mobile/ThreadTimelineScreen.kt", startLine = 2270)
        val submittingDraft = DraftSessionState(
            hostId = "host-1",
            projectId = "proj-1",
            prompt = "Implement unified user chat bubble",
            attachments = listOf(attachment),
            isSubmitting = true,
        )

        assertNull(resolveDraftSubmittingOptimisticMessage(hasProjects = false, draft = submittingDraft))
        assertNull(resolveDraftSubmittingOptimisticMessage(hasProjects = true, draft = null))
        assertNull(resolveDraftSubmittingOptimisticMessage(hasProjects = true, draft = submittingDraft.copy(isSubmitting = false)))
        assertNull(resolveDraftSubmittingOptimisticMessage(hasProjects = true, draft = submittingDraft.copy(prompt = "   ")))

        val pendingBubble = resolveDraftSubmittingOptimisticMessage(hasProjects = true, draft = submittingDraft)
        assertEquals(
            OptimisticMessage(
                clientMsgId = "draft-pending",
                kind = ProtocolConstants.OPTIMISTIC_TURN_START,
                text = "Implement unified user chat bubble",
                attachments = listOf(attachment),
                deliveryFailed = false,
            ),
            pendingBubble,
        )

        val optimisticSteer = OptimisticMessage(
            clientMsgId = "cmsg-steer-1",
            sessionId = "sess-1",
            kind = ProtocolConstants.OPTIMISTIC_TURN_STEER,
            text = "Keep bubble opacity unchanged",
            attachments = listOf(attachment),
            annotations = listOf(InlineAnnotation(id = "ann-1", filePath = "internal/client/projection.go", line = 56)),
            deliveryFailed = false,
        )
        val items = buildInterleavedTimelineItems(
            timeline = SessionTimeline(sessionId = "sess-1", optimistic = listOf(optimisticSteer)),
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
        )
        assertEquals(1, items.size)
        val optItem = items.single() as TimelineDisplayItem.OptimisticTurnItem
        assertEquals(optimisticSteer, optItem.optimistic)
    }

    @Test
    fun `auto scroll signature advances userAndOptimisticCount on send and stays stable on server turn confirmation`() {
        val baseMessages = listOf(
            TimelineMessage(id = "u1", seq = 1, turnId = "turn-1", role = ProtocolConstants.ROLE_USER, content = "Hello"),
            TimelineMessage(id = "a1", seq = 2, turnId = "turn-1", role = ProtocolConstants.ROLE_ASSISTANT, content = "Hi there!"),
        )
        val baseItems = buildInterleavedTimelineItems(
            timeline = SessionTimeline(sessionId = "sess-scroll", messages = baseMessages),
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
        )
        val baseSig = computeTimelineAutoScrollSignature(
            sessionId = "sess-scroll",
            items = baseItems,
            queuedCount = 0,
            isRunning = false,
        )
        assertEquals(2, baseSig.itemCount)
        assertEquals(1, baseSig.userAndOptimisticCount)

        // User submits a new message -> optimistic turn appears immediately
        val optimisticItems = buildInterleavedTimelineItems(
            timeline = SessionTimeline(
                sessionId = "sess-scroll",
                messages = baseMessages,
                optimistic = listOf(
                    OptimisticMessage(
                        clientMsgId = "cmsg-2",
                        sessionId = "sess-scroll",
                        kind = ProtocolConstants.OPTIMISTIC_TURN_START,
                        text = "Scroll page upward when sent",
                    ),
                ),
            ),
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            isSessionRunning = true,
        )
        val optimisticSig = computeTimelineAutoScrollSignature(
            sessionId = "sess-scroll",
            items = optimisticItems,
            queuedCount = 0,
            isRunning = true,
        )
        assertEquals(3, optimisticSig.itemCount)
        assertEquals(2, optimisticSig.userAndOptimisticCount)
        assertTrue(optimisticSig.userAndOptimisticCount > baseSig.userAndOptimisticCount)
        assertNotEquals(baseSig, optimisticSig)

        // Server confirms turn.started -> optimistic bubble transitions 1:1 into confirmed UserTurnItem
        // and immediately appends a synthetic streaming thinking placeholder while session is running.
        val confirmedMessages = baseMessages + TimelineMessage(
            id = "u2",
            seq = 3,
            turnId = "turn-2",
            role = ProtocolConstants.ROLE_USER,
            content = "Scroll page upward when sent",
        )
        val confirmedItems = buildInterleavedTimelineItems(
            timeline = SessionTimeline(
                sessionId = "sess-scroll",
                messages = confirmedMessages,
            ),
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            isSessionRunning = true,
        )
        val confirmedSig = computeTimelineAutoScrollSignature(
            sessionId = "sess-scroll",
            items = confirmedItems,
            queuedCount = 0,
            isRunning = true,
        )
        assertEquals(4, confirmedSig.itemCount)
        assertEquals(2, confirmedSig.userAndOptimisticCount)
        val pendingThinking = confirmedItems.last() as TimelineDisplayItem.AssistantTurnBlock
        assertTrue(pendingThinking.isSyntheticPlaceholder)
        assertTrue(pendingThinking.isStreaming)
        assertEquals("asst-turn-sess-scroll-turn-2", pendingThinking.key)
    }

    @Test
    fun `auto scroll signature advances monotonically across intra-turn streaming deltas while item count stays 2`() {
        val userPrompt = TimelineMessage(
            id = "u1",
            seq = 1,
            turnId = "turn-1",
            role = ProtocolConstants.ROLE_USER,
            content = "Explain timeline streaming follow",
        )

        fun sigFor(
            assistantMsg: TimelineMessage? = null,
            thoughts: List<ThoughtBlock> = emptyList(),
            toolCalls: List<ToolCallState> = emptyList(),
            activitySummary: ActivitySummary? = null,
        ) = computeTimelineAutoScrollSignature(
            sessionId = "sess-stream",
            items = buildInterleavedTimelineItems(
                timeline = SessionTimeline(
                    sessionId = "sess-stream",
                    messages = listOfNotNull(userPrompt, assistantMsg),
                    thoughts = thoughts,
                    toolCalls = toolCalls,
                    activitySummary = activitySummary,
                ),
                sessionHarness = ProtocolConstants.HARNESS_CODEX,
                isSessionRunning = true,
            ),
            queuedCount = 0,
            isRunning = true,
        )

        // 1. Initial thought starts (2 items: User + synthetic AssistantTurnBlock)
        val s1 = sigFor(
            thoughts = listOf(ThoughtBlock(thoughtId = "th-1", seq = 2, turnId = "turn-1", content = "Reading", completed = false)),
        )
        assertEquals(2, s1.itemCount)

        // 2. thought.delta appends text
        val s2 = sigFor(
            thoughts = listOf(ThoughtBlock(thoughtId = "th-1", seq = 2, turnId = "turn-1", content = "Reading timeline code...", completed = false)),
        )
        assertEquals(2, s2.itemCount)
        assertTrue(s2.tailContentWeight > s1.tailContentWeight)

        // 3. Thought completes
        val completedThought = listOf(
            ThoughtBlock(thoughtId = "th-1", seq = 2, turnId = "turn-1", content = "Reading timeline code...", completed = true),
        )
        val s3 = sigFor(thoughts = completedThought)
        assertEquals(2, s3.itemCount)
        assertTrue(s3.tailContentWeight > s2.tailContentWeight)

        // 4. Tool call starts (running)
        val s4 = sigFor(
            thoughts = completedThought,
            toolCalls = listOf(ToolCallState(toolCallId = "tc-1", seq = 3, turnId = "turn-1", name = "rg", output = "", status = "running")),
        )
        assertEquals(2, s4.itemCount)
        assertTrue(s4.tailContentWeight > s3.tailContentWeight)

        // 5. Tool call streams output
        val s5 = sigFor(
            thoughts = completedThought,
            toolCalls = listOf(ToolCallState(toolCallId = "tc-1", seq = 3, turnId = "turn-1", name = "rg", output = "line 1086: FollowEnd()", status = "running")),
        )
        assertEquals(2, s5.itemCount)
        assertTrue(s5.tailContentWeight > s4.tailContentWeight)

        // 6. Tool call transitions from "running" -> "done" (must increase weight monotonically despite shorter status string)
        val completedTools = listOf(
            ToolCallState(toolCallId = "tc-1", seq = 3, turnId = "turn-1", name = "rg", output = "line 1086: FollowEnd()", status = "done"),
        )
        val s6 = sigFor(
            thoughts = completedThought,
            toolCalls = completedTools,
        )
        assertEquals(2, s6.itemCount)
        assertTrue(s6.tailContentWeight > s5.tailContentWeight)

        // 7. ActivitySummary updates with active command, then completes
        val activeSummary = ActivitySummary(
            commandCount = 2,
            totalCount = 2,
            activeCount = 1,
            items = listOf(
                ActivityItem(id = "act-1", turnId = "turn-1", title = "rg", output = "line 1086", status = "done", active = false),
                ActivityItem(id = "act-2", turnId = "turn-1", title = "check", command = "git status", output = "clean", status = "running", active = true),
            ),
        )
        val s7 = sigFor(
            thoughts = completedThought,
            toolCalls = completedTools,
            activitySummary = activeSummary,
        )
        assertEquals(2, s7.itemCount)
        assertTrue(s7.tailContentWeight > s6.tailContentWeight)

        val finishedSummary = activeSummary.copy(
            activeCount = 0,
            items = activeSummary.items.map { it.copy(status = "done", active = false) },
        )
        val s8 = sigFor(
            thoughts = completedThought,
            toolCalls = completedTools,
            activitySummary = finishedSummary,
        )
        assertEquals(2, s8.itemCount)
        assertTrue(s8.tailContentWeight > s7.tailContentWeight)

        // 8. Assistant message.delta arrives and streams tokens while items.size remains 2
        val s9 = sigFor(
            assistantMsg = TimelineMessage(
                id = "a1",
                seq = 4,
                turnId = "turn-1",
                role = ProtocolConstants.ROLE_ASSISTANT,
                content = "Here is how ",
                streaming = true,
            ),
            thoughts = completedThought,
            toolCalls = completedTools,
            activitySummary = finishedSummary,
        )
        assertEquals(2, s9.itemCount)
        assertTrue(s9.tailContentWeight > s8.tailContentWeight)

        val s10 = sigFor(
            assistantMsg = TimelineMessage(
                id = "a1",
                seq = 4,
                turnId = "turn-1",
                role = ProtocolConstants.ROLE_ASSISTANT,
                content = "Here is how streaming auto-scroll stays locked to the bottom anchor.",
                streaming = true,
            ),
            thoughts = completedThought,
            toolCalls = completedTools,
            activitySummary = finishedSummary,
        )
        assertEquals(2, s10.itemCount)
        assertTrue(s10.tailContentWeight > s9.tailContentWeight)
        assertNotEquals(s9, s10)
        // Structural signature must NOT change when only streaming content grows with identical keys.
        assertEquals(s9.toStructuralSignature(), s10.toStructuralSignature())
        assertEquals(s1.toStructuralSignature(), s10.toStructuralSignature())
        // Structural changes still produce a distinct structural signature.
        val queuedSig = computeTimelineAutoScrollSignature(
            sessionId = "sess-stream",
            items = buildInterleavedTimelineItems(
                timeline = SessionTimeline(
                    sessionId = "sess-stream",
                    messages = listOf(
                        userPrompt,
                        TimelineMessage(
                            id = "a1",
                            seq = 4,
                            turnId = "turn-1",
                            role = ProtocolConstants.ROLE_ASSISTANT,
                            content = "Here is how streaming auto-scroll stays locked to the bottom anchor.",
                            streaming = true,
                        ),
                    ),
                    thoughts = completedThought,
                    toolCalls = completedTools,
                    activitySummary = finishedSummary,
                ),
                sessionHarness = ProtocolConstants.HARNESS_CODEX,
                isSessionRunning = true,
            ),
            queuedCount = 1,
            isRunning = true,
        )
        assertNotEquals(s10.toStructuralSignature(), queuedSig.toStructuralSignature())
        val stoppedSig = computeTimelineAutoScrollSignature(
            sessionId = "sess-stream",
            items = buildInterleavedTimelineItems(
                timeline = SessionTimeline(
                    sessionId = "sess-stream",
                    messages = listOf(
                        userPrompt,
                        TimelineMessage(
                            id = "a1",
                            seq = 4,
                            turnId = "turn-1",
                            role = ProtocolConstants.ROLE_ASSISTANT,
                            content = "Here is how streaming auto-scroll stays locked to the bottom anchor.",
                            streaming = false,
                        ),
                    ),
                    thoughts = completedThought,
                    toolCalls = completedTools,
                    activitySummary = finishedSummary,
                ),
                sessionHarness = ProtocolConstants.HARNESS_CODEX,
                isSessionRunning = false,
            ),
            queuedCount = 0,
            isRunning = false,
        )
        assertNotEquals(s10.toStructuralSignature(), stoppedSig.toStructuralSignature())
    }

    @Test
    fun `buildUploadedContextAttachment encodes images as raw base64 with canonical extensions`() {
        val pngBytes = byteArrayOf(0x89.toByte(), 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00)
        val jpgBytes = byteArrayOf(0xFF.toByte(), 0xD8.toByte(), 0xFF.toByte(), 0xE0.toByte())
        val webpBytes = byteArrayOf(
            'R'.code.toByte(), 'I'.code.toByte(), 'F'.code.toByte(), 'F'.code.toByte(),
            0x10, 0x00, 0x00, 0x00,
            'W'.code.toByte(), 'E'.code.toByte(), 'B'.code.toByte(), 'P'.code.toByte(),
        )
        val gifBytes = "GIF89a1234".encodeToByteArray()

        assertEquals("image/png", detectSupportedImageMime(pngBytes))
        assertEquals("image/jpeg", detectSupportedImageMime(jpgBytes))
        assertEquals("image/webp", detectSupportedImageMime(webpBytes))
        assertEquals("image/gif", detectSupportedImageMime(gifBytes))
        assertEquals(null, detectSupportedImageMime("not-an-image".encodeToByteArray()))

        val pngRes = buildUploadedContextAttachment(
            fileName = "folder/screenshot.png",
            mimeType = "image/png",
            bytes = pngBytes,
            base64Encoder = { "iVBORw0KGgoA" },
        )
        assertTrue(pngRes.isSuccess)
        val pngAtt = pngRes.getOrThrow()
        assertEquals("file", pngAtt.kind)
        assertEquals("screenshot.png", pngAtt.path)
        assertEquals("iVBORw0KGgoA", pngAtt.content)

        // Extension-inferred & magic-byte-verified image MIME when platform MIME is null
        val webpRes = buildUploadedContextAttachment(
            fileName = "photo.webp",
            mimeType = null,
            bytes = webpBytes,
            base64Encoder = { "UklGRhAAAABXRUJQ" },
        )
        assertTrue(webpRes.isSuccess)
        val webpAtt = webpRes.getOrThrow()
        assertEquals("photo.webp", webpAtt.path)
        assertEquals("UklGRhAAAABXRUJQ", webpAtt.content)

        // Extensionless MediaStore name gets canonical extension matching magic bytes
        val extensionlessRes = buildUploadedContextAttachment(
            fileName = "1000012345",
            mimeType = null,
            bytes = jpgBytes,
            base64Encoder = { "/9j/4A==" },
            forceImage = true,
        )
        assertTrue(extensionlessRes.isSuccess)
        assertEquals("1000012345.jpg", extensionlessRes.getOrThrow().path)
        assertEquals("/9j/4A==", extensionlessRes.getOrThrow().content)

        // Mismatched extension (.jpg containing PNG bytes) is canonicalized to .png
        val mismatchRes = buildUploadedContextAttachment(
            fileName = "camera.jpg",
            mimeType = "image/jpeg",
            bytes = pngBytes,
            base64Encoder = { "iVBORw0KGgoA" },
        )
        assertTrue(mismatchRes.isSuccess)
        assertEquals("camera.png", mismatchRes.getOrThrow().path)

        // Transcoded HEIC filename switches cleanly to .jpg
        assertEquals("IMG_001.jpg", ensureCanonicalImageFileName("IMG_001.HEIC", "image/jpeg"))

        // Untranscoded HEIC bytes without supported magic bytes must be rejected
        val heicFake = byteArrayOf(0x00, 0x00, 0x00, 0x18, 'f'.code.toByte(), 't'.code.toByte(), 'y'.code.toByte(), 'p'.code.toByte())
        val heicRes = buildUploadedContextAttachment(
            fileName = "IMG_001.heic",
            mimeType = "image/heic",
            bytes = heicFake,
            base64Encoder = { "AAAA" },
        )
        assertTrue(heicRes.isFailure)

        // Empty attachment must be rejected
        val emptyRes = buildUploadedContextAttachment(
            fileName = "empty.png",
            mimeType = "image/png",
            bytes = ByteArray(0),
            base64Encoder = { "" },
        )
        assertTrue(emptyRes.isFailure)
    }

    @Test
    fun `buildUploadedContextAttachment decodes text and code files as UTF-8 content and falls back to base64 for binary`() {
        val codeText = "package demo\nfun hello() = \"world\""
        val ktRes = buildUploadedContextAttachment(
            fileName = "Main.kt",
            mimeType = "application/octet-stream",
            bytes = codeText.encodeToByteArray(),
            base64Encoder = { error("base64Encoder should not be called for small text files") },
        )
        assertTrue(ktRes.isSuccess)
        val ktAtt = ktRes.getOrThrow()
        assertEquals("file", ktAtt.kind)
        assertEquals("Main.kt", ktAtt.path)
        assertEquals(codeText, ktAtt.content)

        val jsonText = "{\"ok\":true}"
        val jsonRes = buildUploadedContextAttachment(
            fileName = "config.bin",
            mimeType = "application/json; charset=utf-8",
            bytes = jsonText.encodeToByteArray(),
            base64Encoder = { error("base64Encoder should not be called for application/json") },
        )
        assertTrue(jsonRes.isSuccess)
        assertEquals(jsonText, jsonRes.getOrThrow().content)

        // Binary document falls back to base64 data URL
        val pdfBytes = byteArrayOf(0x25, 0x50, 0x44, 0x46)
        val pdfRes = buildUploadedContextAttachment(
            fileName = "spec.pdf",
            mimeType = "application/pdf",
            bytes = pdfBytes,
            base64Encoder = { "JVBERg==" },
        )
        assertTrue(pdfRes.isSuccess)
        assertEquals("data:application/pdf;base64,JVBERg==", pdfRes.getOrThrow().content)
    }

    @Test
    fun `buildUploadedContextAttachment rejects files exceeding 10 MB attachment limit`() {
        val oversized = ByteArray(ATTACHMENT_MAX_BYTES + 1)
        val res = buildUploadedContextAttachment(
            fileName = "huge.png",
            mimeType = "image/png",
            bytes = oversized,
            base64Encoder = { error("base64Encoder should not run on oversized files") },
        )
        assertTrue(res.isFailure)
        val err = res.exceptionOrNull()
        assertTrue(err is AttachmentTooLargeException)
        assertEquals(10, (err as AttachmentTooLargeException).maxMb)
    }

    @Test
    fun `confirmed user turn immediately projects synthetic thinking placeholder with stable key and desktop elapsed format`() {
        val baseMessages = listOf(
            TimelineMessage(id = "u1", seq = 1, turnId = "t1", role = ProtocolConstants.ROLE_USER, content = "Hello"),
            TimelineMessage(id = "a1", seq = 2, turnId = "t1", role = ProtocolConstants.ROLE_ASSISTANT, content = "Hi"),
        )

        // 1. In-flight optimistic send shows sending bubble ONLY (no premature thinking block)
        val sendingTimeline = SessionTimeline(
            sessionId = "sess-live",
            messages = baseMessages,
            optimistic = listOf(
                OptimisticMessage(
                    clientMsgId = "cmsg-2",
                    sessionId = "sess-live",
                    kind = ProtocolConstants.OPTIMISTIC_TURN_START,
                    text = "Refactor module",
                ),
            ),
        )
        val sendingItems = buildInterleavedTimelineItems(
            timeline = sendingTimeline,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            isSessionRunning = true,
        )
        assertEquals(3, sendingItems.size)
        assertTrue(sendingItems.last() is TimelineDisplayItem.OptimisticTurnItem)

        // 2. Host confirms send (turn.started) -> immediately renders streaming thinking placeholder
        val confirmedTimeline = SessionTimeline(
            sessionId = "sess-live",
            messages = baseMessages + TimelineMessage(
                id = "u2",
                seq = 3,
                turnId = "t2",
                role = ProtocolConstants.ROLE_USER,
                harness = ProtocolConstants.HARNESS_OMP,
                content = "Refactor module",
                timestamp = "2026-12-12T09:30:00Z",
            ),
        )
        val confirmedItems = buildInterleavedTimelineItems(
            timeline = confirmedTimeline,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            isSessionRunning = true,
        )
        assertEquals(4, confirmedItems.size)
        val placeholder = confirmedItems.last() as TimelineDisplayItem.AssistantTurnBlock
        assertTrue(placeholder.isSyntheticPlaceholder)
        assertTrue(placeholder.isStreaming)
        assertNull(placeholder.message)
        assertEquals("asst-turn-sess-live-t2", placeholder.key)
        assertEquals(ProtocolConstants.HARNESS_OMP, placeholder.harness)
        assertTrue(placeholder.thinkingStartedAtMs > 0L)

        // 3. When first thought.delta arrives for t2, Compose item key stays identical (zero jump)
        val withThoughtItems = buildInterleavedTimelineItems(
            timeline = confirmedTimeline.copy(
                thoughts = listOf(
                    ThoughtBlock(
                        thoughtId = "th-2",
                        seq = 4,
                        turnId = "t2",
                        content = "Inspecting files...",
                        completed = false,
                        timestamp = "2026-12-12T09:30:02Z",
                    ),
                ),
            ),
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            isSessionRunning = true,
        )
        assertEquals(4, withThoughtItems.size)
        val thoughtBlock = withThoughtItems.last() as TimelineDisplayItem.AssistantTurnBlock
        assertEquals(placeholder.key, thoughtBlock.key)
        assertEquals(1, thoughtBlock.thoughts.size)

        // 4. LocalPresenterRules matches Go presenter 1:1
        val presenterItems = LocalPresenterRules.buildInterleavedTimeline(
            timeline = confirmedTimeline,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            diff = null,
            isSessionRunning = true,
        )
        assertEquals(4, presenterItems.size)
        assertEquals(ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN, presenterItems.last().kind)
        assertTrue(presenterItems.last().isSyntheticPlaceholder)
        assertTrue(presenterItems.last().isStreaming)

        // 5. Elapsed formatter matches desktop formatThinkingElapsed
        assertEquals("0.1s", formatThinkingElapsed(50L))
        assertEquals("2.4s", formatThinkingElapsed(2_400L))
        assertEquals("14s", formatThinkingElapsed(14_200L))
        assertEquals("1m 12s", formatThinkingElapsed(72_000L))
        assertEquals("2m", formatThinkingElapsed(120_000L))
    }

    @Test
    fun `structured question classification validation and answer assembly match Go wire contract`() {
        val rawWire = """
            {
              "approval_id": "apr-q-mob-1",
              "session_id": "sess-1",
              "kind": "question",
              "title": "Database setup",
              "questions": [
                {
                  "id": "engine",
                  "header": "Engine",
                  "question": "Pick a database",
                  "allow_other": true,
                  "options": [
                    {"id": "sqlite", "label": "SQLite", "description": "Embedded"},
                    {"id": "postgres", "label": "PostgreSQL", "description": "Server"}
                  ]
                },
                {
                  "id": "notes",
                  "header": "Notes",
                  "question": "Optional notes",
                  "skippable": true,
                  "multiline": true,
                  "initial_value": "prefill"
                }
              ]
            }
        """.trimIndent()
        val req = ProtocolJson.decodeFromString<ApprovalRequest>(rawWire)
        assertTrue(req.isQuestion)
        assertEquals(ProtocolConstants.BOUNDARY_QUESTION, LocalProtocolRules.classifyApprovalBoundary(req, "/repo"))
        assertEquals(2, req.questions.size)
        assertFalse(req.questions[0].skippable)
        assertTrue(req.questions[1].skippable)
        assertEquals("prefill", req.questions[1].initialValue)

        // Required question 0 needs selection or other text; skippable question 1 is always ready.
        assertFalse(isQuestionStepAnswered(req.questions[0], emptySet(), ""))
        assertTrue(isQuestionStepAnswered(req.questions[0], setOf("postgres"), ""))
        assertTrue(isQuestionStepAnswered(req.questions[0], emptySet(), "DuckDB"))
        assertTrue(isQuestionStepAnswered(req.questions[1], emptySet(), ""))

        val answers = buildQuestionAnswers(
            questions = req.questions,
            selectedMap = mapOf("engine" to setOf("postgres")),
            otherMap = mapOf("notes" to "  keep WAL enabled  "),
        )
        assertEquals(2, answers.size)
        assertEquals("engine", answers[0].questionId)
        assertEquals(listOf("postgres"), answers[0].optionIds)
        assertEquals("", answers[0].other)
        assertEquals("notes", answers[1].questionId)
        assertTrue(answers[1].optionIds.isEmpty())
        assertEquals("keep WAL enabled", answers[1].other)
    }

    @Test
    fun `rankSessionAutocompleteCandidates enforces same-project scoping current and archived exclusion and draft inclusion`() {
        val sessions = listOf(
            Session(
                id = "",
                projectId = "proj-a",
                title = "Blank ID",
                status = ProtocolConstants.SESSION_RUNNING,
                updatedAt = "2026-12-12T10:05:00Z",
            ),
            Session(
                id = "sess-cur",
                projectId = "proj-a",
                title = "Current thread",
                harness = ProtocolConstants.HARNESS_CODEX,
                status = ProtocolConstants.SESSION_RUNNING,
                updatedAt = "2026-12-12T10:04:00Z",
            ),
            Session(
                id = "sess-sib",
                projectId = "proj-a",
                title = "Sibling thread",
                harness = ProtocolConstants.HARNESS_OMP,
                status = ProtocolConstants.SESSION_IDLE,
                updatedAt = "2026-12-12T10:03:00Z",
            ),
            Session(
                id = "sess-sib",
                projectId = "proj-a",
                title = "Duplicate sibling",
                harness = ProtocolConstants.HARNESS_OMP,
                status = ProtocolConstants.SESSION_RUNNING,
                updatedAt = "2026-12-12T10:09:00Z",
            ),
            Session(
                id = "sess-arch",
                projectId = "proj-a",
                title = "Archived sibling",
                harness = ProtocolConstants.HARNESS_CODEX,
                archived = true,
                updatedAt = "2026-12-12T10:08:00Z",
            ),
            Session(
                id = "sess-other",
                projectId = "proj-b",
                title = "Other project thread",
                harness = ProtocolConstants.HARNESS_AGY,
                status = ProtocolConstants.SESSION_RUNNING,
                updatedAt = "2026-12-12T10:10:00Z",
            ),
        )

        // Active thread mode excludes self, archived, blank IDs, duplicates, and other projects
        val activeMode = rankSessionAutocompleteCandidates(
            sessions = sessions,
            currentSessionId = "sess-cur",
            projectId = "proj-a",
        )
        assertEquals(listOf("sess-sib"), activeMode.map { it.session.id })
        assertEquals("Sibling thread", activeMode.single().displayTitle)

        // Draft mode (currentSessionId == null) includes all active sessions in project
        val draftMode = rankSessionAutocompleteCandidates(
            sessions = sessions,
            currentSessionId = null,
            projectId = "proj-a",
        )
        assertEquals(listOf("sess-cur", "sess-sib"), draftMode.map { it.session.id })
    }

    @Test
    fun `rankSessionAutocompleteCandidates empty query prioritizes active statuses and recency`() {
        val sessions = listOf(
            Session(
                id = "sess-idle-new",
                projectId = "proj-a",
                title = "Idle newer",
                status = ProtocolConstants.SESSION_IDLE,
                updatedAt = "2026-12-12T11:00:00Z",
            ),
            Session(
                id = "sess-err",
                projectId = "proj-a",
                title = "Errored",
                status = ProtocolConstants.SESSION_ERROR,
                updatedAt = "2026-12-12T09:00:00Z",
            ),
            Session(
                id = "sess-run-old",
                projectId = "proj-a",
                title = "Running older",
                status = ProtocolConstants.SESSION_RUNNING,
                updatedAt = "2026-12-12T08:00:00Z",
            ),
            Session(
                id = "sess-approval-new",
                projectId = "proj-a",
                title = "Waiting approval newer",
                status = ProtocolConstants.SESSION_WAITING_APPROVAL,
                updatedAt = "2026-12-12T10:00:00Z",
            ),
            Session(
                id = "sess-idle-old",
                projectId = "proj-a",
                title = "Idle older",
                status = ProtocolConstants.SESSION_IDLE,
                updatedAt = "2026-12-12T07:00:00Z",
            ),
        )

        val ranked = rankSessionAutocompleteCandidates(
            sessions = sessions,
            projectId = "proj-a",
            query = "",
        )
        assertEquals(
            listOf("sess-approval-new", "sess-run-old", "sess-err", "sess-idle-new", "sess-idle-old"),
            ranked.map { it.session.id },
        )
    }

    @Test
    fun `rankSessionAutocompleteCandidates ranks query tiers from title exact down to subsequence`() {
        val baseTime = "2026-12-12T10:00:00Z"
        val sessions = listOf(
            Session(id = "s-subseq", projectId = "p", title = "A_x_u_x_t_x_h", harness = "codex", updatedAt = baseTime),
            Session(id = "s-intent", projectId = "p", title = "Billing cleanup", harness = "codex", updatedAt = baseTime),
            Session(id = "s-harness", projectId = "p", title = "Docs pass", harness = "authbot", updatedAt = baseTime),
            Session(id = "id-my-auth-9", projectId = "p", title = "Misc work", harness = "codex", updatedAt = baseTime),
            Session(id = "s-br-contains", projectId = "p", worktreeId = "wt-br-c", title = "Branch contains", harness = "codex", updatedAt = baseTime),
            Session(id = "auth-42", projectId = "p", title = "Session id prefix", harness = "codex", updatedAt = baseTime),
            Session(id = "s-br-prefix", projectId = "p", worktreeId = "wt-br-p", title = "Branch prefix", harness = "codex", updatedAt = baseTime),
            Session(id = "s-title-contains", projectId = "p", title = "OAuth token flow", harness = "codex", updatedAt = baseTime),
            Session(id = "s-title-word", projectId = "p", title = "Fix auth refresh", harness = "codex", updatedAt = baseTime),
            Session(id = "s-title-prefix", projectId = "p", title = "Auth middleware", harness = "codex", updatedAt = baseTime),
            Session(id = "s-title-exact", projectId = "p", title = "Auth", harness = "codex", updatedAt = baseTime),
            Session(id = "s-nomatch", projectId = "p", title = "Completely unrelated", harness = "codex", updatedAt = baseTime),
        )
        val worktrees = listOf(
            WorktreeInfo(id = "wt-br-p", projectId = "p", branch = "auth/v2"),
            WorktreeInfo(id = "wt-br-c", projectId = "p", branch = "feat/auth-refactor"),
        )
        val presences = mapOf(
            "s-intent" to PeerPresence(
                sessionId = "s-intent",
                projectId = "p",
                currentIntent = "Reviewing auth cookie expiry",
            ),
        )

        val ranked = rankSessionAutocompleteCandidates(
            sessions = sessions,
            peerPresences = presences,
            worktrees = worktrees,
            projectId = "p",
            query = "auth",
        )
        assertEquals(
            listOf(
                "s-title-exact",    // 100: title exact
                "s-title-prefix",   // 85: title prefix
                "s-title-word",     // 75: title word-start
                "s-title-contains", // 65: title contains
                "s-br-prefix",      // 55: branch prefix
                "auth-42",          // 50: session id prefix
                "s-br-contains",    // 45: branch contains
                "id-my-auth-9",     // 40: session id contains
                "s-harness",        // 35: harness match
                "s-intent",         // 30: presence intent match
                "s-subseq",         // 20: title ordered subsequence
            ),
            ranked.map { it.session.id },
        )

        // Also verifies harnessShortName ("Antigravity") and activeTool matching
        val extra = listOf(
            Session(id = "s-agy", projectId = "p", title = "Planner", harness = ProtocolConstants.HARNESS_AGY, updatedAt = baseTime),
            Session(id = "s-tool", projectId = "p", title = "Runner", harness = ProtocolConstants.HARNESS_CODEX, updatedAt = baseTime),
        )
        val extraPresences = mapOf(
            "s-tool" to PeerPresence(sessionId = "s-tool", projectId = "p", activeTool = "run_pytest"),
        )
        assertEquals(
            listOf("s-agy"),
            rankSessionAutocompleteCandidates(extra, extraPresences, projectId = "p", query = "antigrav").map { it.session.id },
        )
        assertEquals(
            listOf("s-tool"),
            rankSessionAutocompleteCandidates(extra, extraPresences, projectId = "p", query = "pytest").map { it.session.id },
        )
    }

    @Test
    fun `rankSessionAutocompleteCandidates merges PeerPresence live metadata and worktree branch fallbacks`() {
        val sessions = listOf(
            Session(
                id = "sess-live",
                projectId = "proj-a",
                worktreeId = "wt-1",
                title = "",
                harness = ProtocolConstants.HARNESS_OMP,
                status = ProtocolConstants.SESSION_IDLE,
                updatedAt = "2026-12-12T08:00:00Z",
                sourceContext = SessionSourceContext(branch = "fallback-source"),
            ),
            Session(
                id = "sess-wt",
                projectId = "proj-a",
                worktreeId = "wt-2",
                title = "Worktree fallback",
                harness = ProtocolConstants.HARNESS_CODEX,
                status = ProtocolConstants.SESSION_IDLE,
                updatedAt = "2026-12-12T09:00:00Z",
            ),
            Session(
                id = "sess-src",
                projectId = "proj-a",
                title = "Source context fallback",
                harness = ProtocolConstants.HARNESS_AGY,
                status = ProtocolConstants.SESSION_IDLE,
                updatedAt = "2026-12-12T08:30:00Z",
                sourceContext = SessionSourceContext(branch = "feat/snapshot"),
            ),
        )
        val worktrees = listOf(
            WorktreeInfo(id = "wt-1", projectId = "proj-a", name = "wt1-name", branch = "wt1-branch"),
            WorktreeInfo(id = "wt-2", projectId = "proj-a", name = "wt2-name", branch = "feat/wt2"),
        )
        val presences = mapOf(
            "sess-live" to PeerPresence(
                sessionId = "sess-live",
                projectId = "proj-a",
                title = "Live Presence Title",
                status = ProtocolConstants.SESSION_RUNNING,
                branch = "feat/live-presence",
                activeTool = "apply_patch",
                touchedFiles = listOf("a.kt", "b.kt", "c.kt"),
                updatedAt = "2026-12-12T10:30:00Z",
            ),
        )

        val ranked = rankSessionAutocompleteCandidates(
            sessions = sessions,
            peerPresences = presences,
            worktrees = worktrees,
            projectId = "proj-a",
            query = "",
        )
        assertEquals(listOf("sess-live", "sess-wt", "sess-src"), ranked.map { it.session.id })

        val live = ranked[0]
        assertEquals("Live Presence Title", live.displayTitle)
        assertEquals(ProtocolConstants.SESSION_RUNNING, live.status)
        assertEquals("feat/live-presence", live.branch)
        assertEquals("apply_patch", live.activeTool)
        assertEquals(3, live.touchedFileCount)

        assertEquals("feat/wt2", ranked[1].branch)
        assertEquals("feat/snapshot", ranked[2].branch)
    }

    @Test
    fun `Session JSON round-trip preserves parent_session_id when present and defaults to empty when omitted`() {
        val rawWithParent = """
            {
              "id": "sess-child-01",
              "project_id": "proj-1",
              "host_id": "host-1",
              "title": "Child Worker",
              "harness": "codex",
              "parent_session_id": "sess-parent-01"
            }
        """.trimIndent()
        val decodedWithParent = ProtocolJson.decodeFromString<Session>(rawWithParent)
        assertEquals("sess-child-01", decodedWithParent.id)
        assertEquals("sess-parent-01", decodedWithParent.parentSessionId)

        val reEncoded = ProtocolJson.encodeToString(Session.serializer(), decodedWithParent)
        val reEncodedObj = ProtocolJson.parseToJsonElement(reEncoded).jsonObject
        assertEquals("sess-parent-01", reEncodedObj["parent_session_id"]?.jsonPrimitive?.content)
        assertEquals(decodedWithParent, ProtocolJson.decodeFromString<Session>(reEncoded))

        val rawWithoutParent = """
            {
              "id": "sess-root-01",
              "project_id": "proj-1",
              "host_id": "host-1",
              "title": "Root Thread"
            }
        """.trimIndent()
        val decodedWithoutParent = ProtocolJson.decodeFromString<Session>(rawWithoutParent)
        assertEquals("sess-root-01", decodedWithoutParent.id)
        assertEquals("", decodedWithoutParent.parentSessionId)
    }

    @Test
    fun `resolveParentLineage handles root live titled blank-title and deleted parent fallbacks`() {
        val titledParent = Session(
            id = "sess-parent-titled",
            title = "  Auth Refactor  ",
        )
        val blankShortParent = Session(
            id = "par-short-1",
            title = "   ",
        )
        val blankLongParent = Session(
            id = "sess-parent-very-long-id",
            title = "",
        )
        val sessions = listOf(titledParent, blankShortParent, blankLongParent)

        // Null session & root sessions return null
        assertNull(resolveParentLineage(session = null, sessions = sessions))
        assertNull(resolveParentLineage(session = Session(id = "sess-root", parentSessionId = ""), sessions = sessions))
        assertNull(resolveParentLineage(session = Session(id = "sess-ws", parentSessionId = "   "), sessions = sessions))

        // Live parent with title -> canJump = true, trimmed title
        val liveTitled = resolveParentLineage(
            session = Session(id = "sess-c1", parentSessionId = "  sess-parent-titled  "),
            sessions = sessions,
        )
        assertEquals(
            ParentLineageInfo(
                parentSessionId = "sess-parent-titled",
                displayTitle = "Auth Refactor",
                canJump = true,
            ),
            liveTitled,
        )

        // Live parent with blank title falls back to parent ID (short kept verbatim, long truncated to 12 + ellipsis)
        val liveBlankShort = resolveParentLineage(
            session = Session(id = "sess-c2", parentSessionId = "par-short-1"),
            sessions = sessions,
        )
        assertEquals(
            ParentLineageInfo(
                parentSessionId = "par-short-1",
                displayTitle = "par-short-1",
                canJump = true,
            ),
            liveBlankShort,
        )

        val liveBlankLong = resolveParentLineage(
            session = Session(id = "sess-c3", parentSessionId = "sess-parent-very-long-id"),
            sessions = sessions,
        )
        assertEquals(
            ParentLineageInfo(
                parentSessionId = "sess-parent-very-long-id",
                displayTitle = "sess-parent-…",
                canJump = true,
            ),
            liveBlankLong,
        )

        // Deleted parent -> canJump = false with short-ID fallback
        val deletedLong = resolveParentLineage(
            session = Session(id = "sess-c4", parentSessionId = "sess-deleted-parent-999"),
            sessions = sessions,
        )
        assertEquals(
            ParentLineageInfo(
                parentSessionId = "sess-deleted-parent-999",
                displayTitle = "sess-deleted…",
                canJump = false,
            ),
            deletedLong,
        )

        val deletedShort = resolveParentLineage(
            session = Session(id = "sess-c5", parentSessionId = "gone-42"),
            sessions = sessions,
        )
        assertEquals(
            ParentLineageInfo(
                parentSessionId = "gone-42",
                displayTitle = "gone-42",
                canJump = false,
            ),
            deletedShort,
        )
    }

    @Test
    fun `peer spawn kind boundary reason codes and parent lineage badge resolve accurately in EN and ZH`() {
        // Peer kind "spawn"
        assertEquals(SkeinStr.peer_kind_spawn, resolvePeerKindLabelKey(ProtocolConstants.PEER_MSG_SPAWN))
        assertEquals(SkeinStr.peer_kind_spawn, resolvePeerKindLabelKey("  SPAWN  "))
        assertEquals("Spawned", SkeinStringCatalog.resolve("en-US", SkeinStr.peer_kind_spawn))
        assertEquals("已拉起", SkeinStringCatalog.resolve("zh-CN", SkeinStr.peer_kind_spawn))

        // Risk boundary "peer_spawn"
        assertEquals(
            SkeinStr.approval_boundary_peer_spawn,
            resolveRiskBoundaryStringKey(ProtocolConstants.BOUNDARY_PEER_SPAWN),
        )
        assertEquals(
            SkeinStr.approval_boundary_peer_spawn,
            resolveRiskBoundaryStringKey("  PEER_SPAWN  "),
        )
        assertEquals("Peer Spawn", SkeinStringCatalog.resolve("en-US", SkeinStr.approval_boundary_peer_spawn))
        assertEquals("拉起子会话", SkeinStringCatalog.resolve("zh-CN", SkeinStr.approval_boundary_peer_spawn))
        assertEquals(
            ProtocolConstants.BOUNDARY_PEER_SPAWN,
            LocalProtocolRules.classifyApprovalBoundary(
                ApprovalRequest(
                    approvalId = "apr-spawn-1",
                    sessionId = "sess-parent",
                    boundary = ProtocolConstants.BOUNDARY_PEER_SPAWN,
                    reasonCode = "peer_spawn",
                ),
                "/repo",
            ),
        )

        // Approval reason codes for peer_wake & peer_spawn (+ legacy/uppercase variants and unknown -> null)
        assertEquals(SkeinStr.approval_reason_peer_wake, resolveApprovalReasonStringKey("peer_wake"))
        assertEquals(SkeinStr.approval_reason_peer_wake, resolveApprovalReasonStringKey("PEER_WAKE_APPROVAL"))
        assertEquals(SkeinStr.approval_reason_peer_wake, resolveApprovalReasonStringKey("  peer_wake_approval  "))
        assertEquals("Sibling session wake request", SkeinStringCatalog.resolve("en-US", SkeinStr.approval_reason_peer_wake))
        assertEquals("同伴会话唤醒请求", SkeinStringCatalog.resolve("zh-CN", SkeinStr.approval_reason_peer_wake))

        assertEquals(SkeinStr.approval_reason_peer_spawn, resolveApprovalReasonStringKey("peer_spawn"))
        assertEquals(SkeinStr.approval_reason_peer_spawn, resolveApprovalReasonStringKey("PEER_SPAWN_APPROVAL"))
        assertEquals(SkeinStr.approval_reason_peer_spawn, resolveApprovalReasonStringKey("  peer_spawn_approval  "))
        assertEquals("Sibling session spawn request", SkeinStringCatalog.resolve("en-US", SkeinStr.approval_reason_peer_spawn))
        assertEquals("拉起子会话请求", SkeinStringCatalog.resolve("zh-CN", SkeinStr.approval_reason_peer_spawn))

        assertNull(resolveApprovalReasonStringKey(""))
        assertNull(resolveApprovalReasonStringKey("unknown_reason_code"))

        // Parent lineage badge placeholder formatting & accessibility content description in EN/ZH
        assertEquals("From Parent", SkeinStringCatalog.resolve("en-US", SkeinStr.thread_parent_badge, "Parent"))
        assertEquals("派生自 父会话", SkeinStringCatalog.resolve("zh-CN", SkeinStr.thread_parent_badge, "父会话"))
        assertEquals("Jump to parent thread", SkeinStringCatalog.resolve("en-US", SkeinStr.thread_parent_jump_cd))
        assertEquals("跳转到父会话", SkeinStringCatalog.resolve("zh-CN", SkeinStr.thread_parent_jump_cd))
    }

    @Test
    fun `parsePeerTurnPrompt parses peer XML envelopes overlap steers and rejects normal user prompts`() {
        val fullXml = """
            <skein_peer_message id="pmsg_1" from="sess_a" from_title="Alpha \"Router\" &amp; Co" from_harness="codex" from_branch="feat/alpha&quot;1" kind="question" reply_to="pmsg_0" hop_depth="2">
            Are you modifying router.go?

            Please keep RPC error codes stable.
            <artifacts>internal/daemon/router.go, pkg/protocol/entities.go</artifacts>
            <reply_hint>To reply: skeind peer send sess_a "<your reply>" --kind answer --reply-to pmsg_1</reply_hint>
            </skein_peer_message>
        """.trimIndent()

        val parsed = parsePeerTurnPrompt(fullXml, steered = false)
        assertTrue(parsed != null)
        assertEquals("pmsg_1", parsed!!.messageId)
        assertEquals("sess_a", parsed.fromSessionId)
        assertEquals("Alpha \"Router\" & Co", parsed.fromTitle)
        assertEquals(ProtocolConstants.HARNESS_CODEX, parsed.fromHarness)
        assertEquals("feat/alpha\"1", parsed.fromBranch)
        assertEquals(ProtocolConstants.PEER_MSG_QUESTION, parsed.kind)
        assertEquals("pmsg_0", parsed.replyToId)
        assertEquals(2, parsed.hopDepth)
        assertFalse(parsed.steered)
        assertFalse(parsed.overlapNotice)
        assertEquals(
            "Are you modifying router.go?\n\nPlease keep RPC error codes stable.",
            parsed.body,
        )
        assertEquals(
            listOf("internal/daemon/router.go", "pkg/protocol/entities.go"),
            parsed.artifacts,
        )

        // Conflict-steer overlap notice
        val overlap = "  [skein peer overlap] internal/daemon/router.go is also touched by sess_b(Beta).  "
        val parsedOverlap = parsePeerTurnPrompt(overlap, steered = true)
        assertTrue(parsedOverlap != null)
        assertTrue(parsedOverlap!!.overlapNotice)
        assertTrue(parsedOverlap.steered)
        assertEquals(ProtocolConstants.PEER_MSG_ALERT, parsedOverlap.kind)
        assertEquals("", parsedOverlap.messageId)
        assertEquals("internal/daemon/router.go is also touched by sess_b(Beta).", parsedOverlap.body)

        // Normal user prompts & malformed XML return null
        val nonPeerInputs = listOf(
            "",
            "   ",
            "Please fix the failing tests in internal/client",
            "Why does <skein_peer_message> appear in transcripts?",
            """<skein_peer_message id="unclosed" from="sess_a">missing closing tag""",
            """<skein_peer_message id="bad-quote from="sess_a">body</skein_peer_message>""",
            """<skein_peer_message_extra id="1">body</skein_peer_message>""",
            """[skein peer overlap_extra] not an overlap notice""",
        )
        nonPeerInputs.forEach { prompt ->
            assertNull("Expected null for non-peer prompt: $prompt", parsePeerTurnPrompt(prompt))
        }
    }

    @Test
    fun `peer-woken timeline suppresses raw XML user bubble marks wokeTurn and propagates peerTrigger to real and synthetic assistant turns`() {
        val wakePrompt = """
            <skein_peer_message id="pmsg_1" from="sess_a" from_title="Alpha Router" from_harness="codex" kind="question" hop_depth="1">
            Are you modifying router.go?
            <artifacts>internal/daemon/router.go</artifacts>
            <reply_hint>To reply: skeind peer send sess_a "<your reply>" --kind answer --reply-to pmsg_1</reply_hint>
            </skein_peer_message>
        """.trimIndent()

        val peerMsg = PeerMessage(
            id = "pmsg_1",
            projectId = "proj-1",
            fromSessionId = "sess_a",
            fromTitle = "Alpha Router",
            fromHarness = ProtocolConstants.HARNESS_CODEX,
            fromBranch = "feat/alpha",
            toSessionId = "sess_b",
            toTitle = "Beta Worker",
            kind = ProtocolConstants.PEER_MSG_QUESTION,
            body = "Are you modifying router.go?",
            artifacts = listOf("internal/daemon/router.go"),
            hopDepth = 1,
            deliveredSeq = 3,
            createdAt = "2026-12-12T14:00:03Z",
        )

        // 1. Completed peer-woken turn: no duplicate UserTurnItem, PeerMessageItem.wokeTurn=true,
        //    and AssistantTurnBlock carries enriched PeerTrigger (including fromBranch from PeerMessage).
        val completedTimeline = SessionTimeline(
            sessionId = "sess_b",
            messages = listOf(
                TimelineMessage(id = "u1", seq = 1, turnId = "t1", role = ProtocolConstants.ROLE_USER, content = "Human start", timestamp = "2026-12-12T14:00:00Z"),
                TimelineMessage(id = "a1", seq = 2, turnId = "t1", role = ProtocolConstants.ROLE_ASSISTANT, harness = ProtocolConstants.HARNESS_OPENCODE, content = "Human reply", timestamp = "2026-12-12T14:00:01Z"),
                TimelineMessage(id = "u2", seq = 4, turnId = "t2", role = ProtocolConstants.ROLE_USER, harness = ProtocolConstants.HARNESS_OPENCODE, content = wakePrompt, timestamp = "2026-12-12T14:00:04Z"),
                TimelineMessage(id = "a2", seq = 5, turnId = "t2", role = ProtocolConstants.ROLE_ASSISTANT, harness = ProtocolConstants.HARNESS_OPENCODE, content = "Yes, editing lines 40-80.", timestamp = "2026-12-12T14:00:05Z"),
            ),
            peerMessages = listOf(peerMsg),
        )
        val completedItems = buildInterleavedTimelineItems(
            timeline = completedTimeline,
            sessionHarness = ProtocolConstants.HARNESS_OPENCODE,
            isSessionRunning = false,
        )
        assertEquals(4, completedItems.size)
        assertTrue(completedItems[0] is TimelineDisplayItem.UserTurnItem)
        assertTrue(completedItems[1] is TimelineDisplayItem.AssistantTurnBlock)
        assertNull((completedItems[1] as TimelineDisplayItem.AssistantTurnBlock).peerTrigger)

        val peerItem = completedItems[2] as TimelineDisplayItem.PeerMessageItem
        assertEquals("peer-pmsg_1", peerItem.key)
        assertTrue(peerItem.wokeTurn)
        assertFalse(peerItem.steeredTurn)

        val wokenAsst = completedItems[3] as TimelineDisplayItem.AssistantTurnBlock
        assertEquals("t2", wokenAsst.turnId)
        assertTrue(wokenAsst.peerTrigger != null)
        assertEquals("pmsg_1", wokenAsst.peerTrigger!!.messageId)
        assertEquals("sess_a", wokenAsst.peerTrigger!!.fromSessionId)
        assertEquals(ProtocolConstants.HARNESS_CODEX, wokenAsst.peerTrigger!!.fromHarness)
        assertEquals("feat/alpha", wokenAsst.peerTrigger!!.fromBranch)

        // 2. Peer-woken turn BEFORE assistant delta arrives (thoughts/tools streaming):
        //    synthesizes streaming placeholder with peerTrigger attached.
        val streamingToolsTimeline = SessionTimeline(
            sessionId = "sess_b",
            messages = listOf(
                TimelineMessage(id = "u1", seq = 1, turnId = "t1", role = ProtocolConstants.ROLE_USER, content = "Human start", timestamp = "2026-12-12T14:00:00Z"),
                TimelineMessage(id = "a1", seq = 2, turnId = "t1", role = ProtocolConstants.ROLE_ASSISTANT, harness = ProtocolConstants.HARNESS_OPENCODE, content = "Human reply", timestamp = "2026-12-12T14:00:01Z"),
                TimelineMessage(id = "u2", seq = 4, turnId = "t2", role = ProtocolConstants.ROLE_USER, harness = ProtocolConstants.HARNESS_AGY, content = wakePrompt, timestamp = "2026-12-12T14:00:04Z"),
            ),
            thoughts = listOf(
                ThoughtBlock(thoughtId = "th-2", seq = 5, turnId = "t2", content = "Inspecting router.go...", completed = false, timestamp = "2026-12-12T14:00:05Z"),
            ),
            peerMessages = listOf(peerMsg),
        )
        val streamingToolsItems = buildInterleavedTimelineItems(
            timeline = streamingToolsTimeline,
            sessionHarness = ProtocolConstants.HARNESS_OPENCODE,
            isSessionRunning = true,
        )
        assertEquals(4, streamingToolsItems.size)
        val synthTools = streamingToolsItems[3] as TimelineDisplayItem.AssistantTurnBlock
        assertTrue(synthTools.isSyntheticPlaceholder)
        assertTrue(synthTools.isStreaming)
        assertEquals("t2", synthTools.turnId)
        assertEquals(ProtocolConstants.HARNESS_AGY, synthTools.harness)
        assertEquals("pmsg_1", synthTools.peerTrigger?.messageId)

        // 3. Peer-woken turn immediately after turn.started (running, before any thought/tool/delta):
        //    emits immediate synthetic thinking placeholder carrying peerTrigger.
        val immediateTimeline = SessionTimeline(
            sessionId = "sess_b",
            messages = listOf(
                TimelineMessage(id = "u1", seq = 1, turnId = "t1", role = ProtocolConstants.ROLE_USER, content = "Human start", timestamp = "2026-12-12T14:00:00Z"),
                TimelineMessage(id = "a1", seq = 2, turnId = "t1", role = ProtocolConstants.ROLE_ASSISTANT, content = "Human reply", timestamp = "2026-12-12T14:00:01Z"),
                TimelineMessage(id = "u2", seq = 4, turnId = "t2", role = ProtocolConstants.ROLE_USER, harness = ProtocolConstants.HARNESS_OMP, content = wakePrompt, timestamp = "2026-12-12T14:00:04Z"),
            ),
            peerMessages = listOf(peerMsg),
        )
        val immediateItems = buildInterleavedTimelineItems(
            timeline = immediateTimeline,
            sessionHarness = ProtocolConstants.HARNESS_OPENCODE,
            isSessionRunning = true,
        )
        assertEquals(4, immediateItems.size)
        val immediatePlaceholder = immediateItems[3] as TimelineDisplayItem.AssistantTurnBlock
        assertTrue(immediatePlaceholder.isSyntheticPlaceholder)
        assertTrue(immediatePlaceholder.isStreaming)
        assertEquals("t2", immediatePlaceholder.turnId)
        assertEquals(ProtocolConstants.HARNESS_OMP, immediatePlaceholder.harness)
        assertEquals("pmsg_1", immediatePlaceholder.peerTrigger?.messageId)
        assertEquals("feat/alpha", immediatePlaceholder.peerTrigger?.fromBranch)
    }

    @Test
    fun `peer overlap steer converts into alert PeerMessageItem without UserTurnItem and preserves non-overlap trigger`() {
        val steerXml = """
            <skein_peer_message id="pmsg_steer" from="sess_a" from_title="Alpha" from_harness="codex" from_branch="feat/alpha" kind="alert">
            Hold off on editing entities.go!
            </skein_peer_message>
        """.trimIndent()
        val overlapNotice = "[skein peer overlap] internal/daemon/router.go is also touched by sess_c(Gamma); coordinate before overwriting."

        val timeline = SessionTimeline(
            sessionId = "sess_b",
            messages = listOf(
                TimelineMessage(id = "u1", seq = 1, turnId = "t1", role = ProtocolConstants.ROLE_USER, content = "Refactor router", timestamp = "2026-12-12T15:00:00Z"),
                TimelineMessage(id = "st1", seq = 3, turnId = "t1", role = ProtocolConstants.ROLE_USER, steered = true, content = steerXml, timestamp = "2026-12-12T15:00:03Z"),
                TimelineMessage(id = "st2", seq = 4, turnId = "t1", role = ProtocolConstants.ROLE_USER, steered = true, content = overlapNotice, timestamp = "2026-12-12T15:00:04Z"),
                TimelineMessage(id = "a1", seq = 5, turnId = "t1", role = ProtocolConstants.ROLE_ASSISTANT, content = "Coordinated cleanly.", timestamp = "2026-12-12T15:00:05Z"),
            ),
            peerMessages = listOf(
                PeerMessage(
                    id = "pmsg_steer",
                    fromSessionId = "sess_a",
                    fromTitle = "Alpha",
                    fromHarness = ProtocolConstants.HARNESS_CODEX,
                    fromBranch = "feat/alpha",
                    toSessionId = "sess_b",
                    kind = ProtocolConstants.PEER_MSG_ALERT,
                    body = "Hold off on editing entities.go!",
                    deliveredSeq = 2,
                    createdAt = "2026-12-12T15:00:02Z",
                ),
            ),
        )

        val items = buildInterleavedTimelineItems(
            timeline = timeline,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            isSessionRunning = false,
        )
        assertEquals(4, items.size)
        assertTrue(items[0] is TimelineDisplayItem.UserTurnItem)
        val matchedSteer = items[1] as TimelineDisplayItem.PeerMessageItem
        assertEquals("peer-pmsg_steer", matchedSteer.key)
        assertTrue(matchedSteer.steeredTurn)
        assertFalse(matchedSteer.wokeTurn)

        val overlapItem = items[2] as TimelineDisplayItem.PeerMessageItem
        assertEquals("peer-overlap-st2", overlapItem.key)
        assertTrue(overlapItem.steeredTurn)
        assertFalse(overlapItem.wokeTurn)
        assertEquals(ProtocolConstants.PEER_MSG_ALERT, overlapItem.peerMessage.kind)
        assertEquals(
            "internal/daemon/router.go is also touched by sess_c(Gamma); coordinate before overwriting.",
            overlapItem.peerMessage.body,
        )

        val asst = items[3] as TimelineDisplayItem.AssistantTurnBlock
        assertEquals("pmsg_steer", asst.peerTrigger?.messageId)
        assertEquals(false, asst.peerTrigger?.overlapNotice)

        // Verify synthesizePeerMessageFromTrigger helper directly
        val synthOverlap = synthesizePeerMessageFromTrigger(
            sessionId = "sess_b",
            msg = TimelineMessage(id = "st9", seq = 9, role = ProtocolConstants.ROLE_USER, steered = true, timestamp = "2026-12-12T15:00:09Z"),
            trigger = PeerTurnTrigger(kind = ProtocolConstants.PEER_MSG_ALERT, body = "router.go overlap", steered = true, overlapNotice = true),
        )
        assertEquals("overlap-st9", synthOverlap.id)
        assertEquals("sess_b", synthOverlap.toSessionId)
        assertEquals(ProtocolConstants.PEER_MSG_ALERT, synthOverlap.kind)
        assertEquals(9L, synthOverlap.deliveredSeq)
    }

    @Test
    fun `peer direction counterpart reply context and trigger tag match desktop parity`() {
        val presences = mapOf(
            "sess_b" to PeerPresence(
                sessionId = "sess_b",
                title = "Beta Presence",
                harness = ProtocolConstants.HARNESS_OPENCODE,
                branch = "feat/beta-pres",
            ),
            "sess_c" to PeerPresence(
                sessionId = "sess_c",
                harness = ProtocolConstants.HARNESS_AGY,
            ),
        )
        val sessions = listOf(
            Session(
                id = "sess_b",
                title = "Beta Session",
                harness = ProtocolConstants.HARNESS_CODEX,
                sourceContext = SessionSourceContext(branch = "feat/beta-sess"),
            ),
            Session(
                id = "sess_c",
                title = "Gamma Session",
                harness = ProtocolConstants.HARNESS_OMP,
                sourceContext = SessionSourceContext(branch = "feat/gamma-ctx"),
            ),
        )

        // 1. Incoming
        val incoming = PeerMessage(
            id = "pm-in",
            fromSessionId = "sess_c",
            toSessionId = "sess_a",
            kind = ProtocolConstants.PEER_MSG_QUESTION,
            body = "Are you editing router.go right now?\nSecond line ignored.",
        )
        assertEquals(PeerDirection.INCOMING, resolvePeerDirection("sess_a", incoming))
        val cpIn = resolvePeerCounterpart("sess_a", incoming, presences, sessions)
        assertEquals(PeerDirection.INCOMING, cpIn.direction)
        assertEquals("sess_c", cpIn.sessionId)
        assertEquals("Gamma Session", cpIn.title)
        assertEquals(ProtocolConstants.HARNESS_AGY, cpIn.harness)
        assertEquals("feat/gamma-ctx", cpIn.branch)

        // 2. Outgoing resolves recipient and enriches from presence/session
        val outgoing = PeerMessage(
            id = "pm-out",
            fromSessionId = "sess_a",
            fromTitle = "Alpha",
            fromHarness = ProtocolConstants.HARNESS_CODEX,
            fromBranch = "feat/alpha",
            toSessionId = "sess_b",
            toTitle = "Beta Explicit",
            kind = ProtocolConstants.PEER_MSG_ANSWER,
            replyToId = "pm-in",
            body = "Finished editing router.go.",
        )
        assertEquals(PeerDirection.OUTGOING, resolvePeerDirection("sess_a", outgoing))
        val cpOut = resolvePeerCounterpart("sess_a", outgoing, presences, sessions)
        assertEquals(PeerDirection.OUTGOING, cpOut.direction)
        assertEquals("sess_b", cpOut.sessionId)
        assertEquals("Beta Explicit", cpOut.title)
        assertEquals(ProtocolConstants.HARNESS_OPENCODE, cpOut.harness)
        assertEquals("feat/beta-pres", cpOut.branch)

        // 3. Broadcast in vs broadcast out
        val broadcast = PeerMessage(
            id = "pm-bc",
            fromSessionId = "sess_a",
            fromTitle = "Alpha",
            fromHarness = ProtocolConstants.HARNESS_CODEX,
            fromBranch = "feat/alpha",
            toSessionId = "",
            kind = ProtocolConstants.PEER_MSG_INFO,
            body = "Schema frozen.",
        )
        assertEquals(PeerDirection.BROADCAST_IN, resolvePeerDirection("sess_b", broadcast))
        assertEquals(PeerDirection.BROADCAST_OUT, resolvePeerDirection("sess_a", broadcast))
        assertEquals(PeerDirection.BROADCAST_IN, resolvePeerDirection("", broadcast))

        // 4. Reply-to context resolution with presence/session enrichment & 72-char preview
        val replyCtx = resolvePeerReplyContext(
            message = outgoing,
            allPeerMessages = listOf(incoming, outgoing),
            fallbackLabel = "Peer",
            presences = presences,
            sessions = sessions,
        )
        assertTrue(replyCtx != null)
        assertEquals("pm-in", replyCtx!!.messageId)
        assertEquals("sess_c", replyCtx.senderSessionId)
        assertEquals("[Antigravity · feat/gamma-ctx]", replyCtx.senderTag)
        assertEquals("Are you editing router.go right now?", replyCtx.preview)
        assertNull(resolvePeerReplyContext(incoming, listOf(incoming, outgoing), "Peer", presences, sessions))

        // 5. Trigger tag formatting for AssistantTurnCard provenance pill
        val triggerTag = formatPeerTriggerTag(
            trigger = PeerTurnTrigger(fromSessionId = "sess_b"),
            fallbackLabel = "Peer",
            presences = presences,
            sessions = sessions,
        )
        assertEquals("[OpenCode · feat/beta-pres]", triggerTag)
    }

    @Test
    fun `clean live diff clears stale session diff counts in digests and attention buckets`() {
        val sessCleanBySession = Session(
            id = "sess-clean-direct",
            projectId = "proj-1",
            hostId = "host-1",
            worktreeId = "wt-direct",
            title = "Clean Direct",
            harness = ProtocolConstants.HARNESS_CODEX,
            status = ProtocolConstants.SESSION_IDLE,
            additions = 15726,
            deletions = 3344,
            updatedAt = "2026-12-12T10:00:00Z",
        )
        val sessCleanByWorktree = Session(
            id = "sess-clean-wt",
            projectId = "proj-1",
            hostId = "host-1",
            worktreeId = "wt-clean",
            title = "Clean Worktree",
            harness = ProtocolConstants.HARNESS_CODEX,
            status = ProtocolConstants.SESSION_IDLE,
            additions = 4200,
            deletions = 810,
            updatedAt = "2026-12-12T09:59:00Z",
        )
        val sessLiveFiles = Session(
            id = "sess-live-files",
            projectId = "proj-1",
            hostId = "host-1",
            worktreeId = "wt-live",
            title = "Live Files",
            harness = ProtocolConstants.HARNESS_CODEX,
            status = ProtocolConstants.SESSION_IDLE,
            additions = 999,
            deletions = 111,
            updatedAt = "2026-12-12T09:58:00Z",
        )
        val sessFallback = Session(
            id = "sess-no-diff",
            projectId = "proj-1",
            hostId = "host-1",
            worktreeId = "",
            title = "Fallback Only",
            harness = ProtocolConstants.HARNESS_CODEX,
            status = ProtocolConstants.SESSION_IDLE,
            additions = 42,
            deletions = 5,
            updatedAt = "2026-12-12T09:57:00Z",
        )

        val snap = StateSnapshot(
            projects = listOf(Project(id = "proj-1", hostId = "host-1", name = "skein", defaultBranch = "main")),
            sessions = linkedMapOf(
                sessCleanBySession.id to sessCleanBySession,
                sessCleanByWorktree.id to sessCleanByWorktree,
                sessLiveFiles.id to sessLiveFiles,
                sessFallback.id to sessFallback,
            ),
            diffs = mapOf(
                sessCleanBySession.id to DiffUpdatedPayload(
                    worktreeId = "wt-direct",
                    files = emptyList(),
                    totalAdditions = 0,
                    totalDeletions = 0,
                ),
                "wt-clean" to DiffUpdatedPayload(
                    worktreeId = "wt-clean",
                    files = emptyList(),
                    totalAdditions = 0,
                    totalDeletions = 0,
                ),
                "wt-live" to DiffUpdatedPayload(
                    worktreeId = "wt-live",
                    files = listOf(DiffFileStat(path = "main.go", status = "M", additions = 7, deletions = 2)),
                    totalAdditions = 0,
                    totalDeletions = 0,
                ),
            ),
        )

        val digests = buildDigestsFromSnapshot(snap)
        assertEquals(0, digests.getValue(sessCleanBySession.id).additions)
        assertEquals(0, digests.getValue(sessCleanBySession.id).deletions)
        assertEquals(0, digests.getValue(sessCleanByWorktree.id).additions)
        assertEquals(0, digests.getValue(sessCleanByWorktree.id).deletions)
        assertEquals(7, digests.getValue(sessLiveFiles.id).additions)
        assertEquals(2, digests.getValue(sessLiveFiles.id).deletions)
        assertEquals(42, digests.getValue(sessFallback.id).additions)
        assertEquals(5, digests.getValue(sessFallback.id).deletions)

        val buckets = LocalPresenterRules.buildAttentionBuckets(snap)
        val byId = buckets.ready.associateBy { it.sessionId }
        assertEquals(0, byId.getValue(sessCleanBySession.id).additions)
        assertEquals(0, byId.getValue(sessCleanBySession.id).deletions)
        assertEquals(0, byId.getValue(sessCleanByWorktree.id).additions)
        assertEquals(0, byId.getValue(sessCleanByWorktree.id).deletions)
        assertEquals(7, byId.getValue(sessLiveFiles.id).additions)
        assertEquals(2, byId.getValue(sessLiveFiles.id).deletions)
        assertEquals(42, byId.getValue(sessFallback.id).additions)
        assertEquals(5, byId.getValue(sessFallback.id).deletions)
    }

    @Test
    fun `mergeComposerUploadedAttachments batches distinct images dedups exact duplicates and disambiguates colliding names`() {
        val img1 = ContextAttachment(kind = "file", path = "photo-a.png", content = "BASE64_A")
        val img2 = ContextAttachment(kind = "file", path = "photo-b.jpg", content = "BASE64_B")
        val img3 = ContextAttachment(kind = "file", path = "photo-c.webp", content = "BASE64_C")

        // 1. Batch adding 3 distinct images in a single turn
        val batched = mergeComposerUploadedAttachments(
            existing = emptyList(),
            incoming = listOf(img1, img2, img3),
        )
        assertEquals(listOf("photo-a.png", "photo-b.jpg", "photo-c.webp"), batched.map { it.path })
        assertEquals(listOf("BASE64_A", "BASE64_B", "BASE64_C"), batched.map { it.content })

        // 2. Empty incoming is a no-op
        assertEquals(batched, mergeComposerUploadedAttachments(batched, emptyList()))

        // 3. Exact duplicates (same kind + path + content, including case-insensitive kind) are skipped
        val afterExactDup = mergeComposerUploadedAttachments(
            existing = batched,
            incoming = listOf(
                img1,
                img2.copy(kind = "FILE"),
            ),
        )
        assertEquals(3, afterExactDup.size)
        assertEquals(batched, afterExactDup)

        // 4. Distinct images sharing the same filename (e.g., pasted screenshots or camera image.png)
        //    are disambiguated cleanly with -2, -3 before the extension
        val sameNameBatch = mergeComposerUploadedAttachments(
            existing = listOf(ContextAttachment(kind = "file", path = "image.png", content = "SHOT_1")),
            incoming = listOf(
                ContextAttachment(kind = "file", path = "image.png", content = "SHOT_1"), // exact dup -> skipped
                ContextAttachment(kind = "file", path = "image.png", content = "SHOT_2"), // -> image-2.png
                ContextAttachment(kind = "file", path = "image.png", content = "SHOT_3"), // -> image-3.png
            ),
        )
        assertEquals(listOf("image.png", "image-2.png", "image-3.png"), sameNameBatch.map { it.path })
        assertEquals(listOf("SHOT_1", "SHOT_2", "SHOT_3"), sameNameBatch.map { it.content })

        // 5. Extensionless names, hidden dotfiles, and directories containing dots disambiguate cleanly
        val edgeBatch = mergeComposerUploadedAttachments(
            existing = listOf(
                ContextAttachment(kind = "file", path = "screenshot", content = "RAW_1"),
                ContextAttachment(kind = "file", path = ".env", content = "ENV_1"),
                ContextAttachment(kind = "file", path = "dir.v1/photo", content = "DIR_1"),
            ),
            incoming = listOf(
                ContextAttachment(kind = "file", path = "screenshot", content = "RAW_2"),
                ContextAttachment(kind = "file", path = "screenshot", content = "RAW_3"),
                ContextAttachment(kind = "file", path = ".env", content = "ENV_2"),
                ContextAttachment(kind = "file", path = "dir.v1/photo", content = "DIR_2"),
            ),
        )
        assertEquals(
            listOf("screenshot", ".env", "dir.v1/photo", "screenshot-2", "screenshot-3", ".env-2", "dir.v1/photo-2"),
            edgeBatch.map { it.path },
        )
    }

    @Test
    fun `clipboard paste result defaults output transformation equality and bilingual multi-image strings align`() = runTest {
        val emptyResult = ClipboardPasteResult()
        assertTrue(emptyResult.attachments.isEmpty())
        assertNull(emptyResult.text)
        assertNull(emptyResult.errorMessage)

        val minimalFake = object : PlatformClipboard {
            override fun copyText(label: String, text: String) = Unit
            override suspend fun pasteText(): String? = "plain"
        }
        assertEquals("plain", minimalFake.pasteText())
        assertEquals(ClipboardPasteResult(), minimalFake.pasteAttachments("en-US"))

        val colors = skeinColorsFor(SkeinThemeId.SKEIN_DARK)
        val tokens = colors.tokens
        val lookupA = MentionLookup(roles = mapOf("task" to MentionRoleRef(name = "task")))
        val lookupB = MentionLookup(roles = mapOf("review" to MentionRoleRef(name = "review")))
        val ot1 = MentionHighlightOutputTransformation(
            lookup = lookupA,
            sessionColor = mentionSpanColor(MentionSpanKind.SESSION, colors, tokens),
            roleColor = mentionSpanColor(MentionSpanKind.ROLE, colors, tokens),
            fileColor = mentionSpanColor(MentionSpanKind.FILE, colors, tokens),
            surfaceBg = colors.composerBg,
            imageColor = mentionSpanColor(MentionSpanKind.IMAGE, colors, tokens),
        )
        val ot2 = MentionHighlightOutputTransformation(
            lookup = lookupA,
            sessionColor = mentionSpanColor(MentionSpanKind.SESSION, colors, tokens),
            roleColor = mentionSpanColor(MentionSpanKind.ROLE, colors, tokens),
            fileColor = mentionSpanColor(MentionSpanKind.FILE, colors, tokens),
            surfaceBg = colors.composerBg,
            imageColor = mentionSpanColor(MentionSpanKind.IMAGE, colors, tokens),
        )
        val ot3 = MentionHighlightOutputTransformation(
            lookup = lookupB,
            sessionColor = mentionSpanColor(MentionSpanKind.SESSION, colors, tokens),
            roleColor = mentionSpanColor(MentionSpanKind.ROLE, colors, tokens),
            fileColor = mentionSpanColor(MentionSpanKind.FILE, colors, tokens),
            surfaceBg = colors.composerBg,
            imageColor = mentionSpanColor(MentionSpanKind.IMAGE, colors, tokens),
        )
        val ot4 = MentionHighlightOutputTransformation(
            lookup = lookupA,
            sessionColor = mentionSpanColor(MentionSpanKind.SESSION, colors, tokens),
            roleColor = mentionSpanColor(MentionSpanKind.ROLE, colors, tokens),
            fileColor = mentionSpanColor(MentionSpanKind.FILE, colors, tokens),
            surfaceBg = colors.composerBg,
            imageColor = mentionSpanColor(MentionSpanKind.FILE, colors, tokens),
        )
        assertEquals(ot1, ot2)
        assertEquals(ot1.hashCode(), ot2.hashCode())
        assertNotEquals(ot1, ot3)
        assertNotEquals(ot1, ot4)

        // Verify new and updated mobile bilingual strings resolve cleanly
        assertEquals("Choose one or more photos", SkeinStringCatalog.resolve("en-US", SkeinStr.composer_upload_image_hint))
        assertEquals("从相册选择一张或多张图片", SkeinStringCatalog.resolve("zh-CN", SkeinStr.composer_upload_image_hint))
        assertEquals("Attach one or more local files", SkeinStringCatalog.resolve("en-US", SkeinStr.composer_upload_file_hint))
        assertEquals("选择一个或多个本地文档或代码文件", SkeinStringCatalog.resolve("zh-CN", SkeinStr.composer_upload_file_hint))
        assertEquals("Paste Image from Clipboard", SkeinStringCatalog.resolve("en-US", SkeinStr.composer_paste_clipboard))
        assertEquals("粘贴剪贴板图片", SkeinStringCatalog.resolve("zh-CN", SkeinStr.composer_paste_clipboard))
        assertEquals("Attach copied images or screenshots directly", SkeinStringCatalog.resolve("en-US", SkeinStr.composer_paste_clipboard_hint))
        assertEquals("直接上传剪贴板中的图片或截图", SkeinStringCatalog.resolve("zh-CN", SkeinStr.composer_paste_clipboard_hint))
        assertEquals("No image found in clipboard.", SkeinStringCatalog.resolve("en-US", SkeinStr.composer_clipboard_no_image))
        assertEquals("剪贴板中未检测到图片。", SkeinStringCatalog.resolve("zh-CN", SkeinStr.composer_clipboard_no_image))
    }

    @Test
    fun `unkeyed completed thoughts and tools after answered turn stay unbound settled and do not steal turn metrics`() {
        val timeline = SessionTimeline(
            sessionId = "sess-unkeyed-metrics",
            messages = listOf(
                TimelineMessage(
                    id = "u1",
                    seq = 1,
                    turnId = "t1",
                    role = ProtocolConstants.ROLE_USER,
                    harness = ProtocolConstants.HARNESS_OMP,
                    content = "Summarize the status",
                    timestamp = "2026-12-18T10:00:00Z",
                ),
                TimelineMessage(
                    id = "a1",
                    seq = 2,
                    turnId = "t1",
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    harness = ProtocolConstants.HARNESS_OMP,
                    content = "Turn 1 completed cleanly.",
                    streaming = false,
                    timestamp = "2026-12-18T10:00:44Z",
                ),
            ),
            thoughts = listOf(
                ThoughtBlock(
                    thoughtId = "th-coord",
                    seq = 3,
                    turnId = "",
                    content = "Coordinating with sibling session",
                    completed = true,
                    timestamp = "2026-12-18T10:00:45Z",
                ),
            ),
            toolCalls = listOf(
                ToolCallState(
                    toolCallId = "tc-coord",
                    seq = 4,
                    turnId = "",
                    kind = "tool",
                    name = "coord_reply",
                    status = "done",
                    timestamp = "2026-12-18T10:00:46Z",
                ),
            ),
            turns = mapOf(
                "t1" to TurnSummary(
                    turnId = "t1",
                    completed = true,
                    durationMs = 44_000L,
                    activeStreamMs = 10_000L,
                    usage = TokenUsage(
                        inputTokens = 1_000L,
                        outputTokens = 1_550L,
                    ),
                ),
            ),
        )

        val items = buildInterleavedTimelineItems(
            timeline = timeline,
            sessionHarness = ProtocolConstants.HARNESS_OMP,
            isSessionRunning = false,
        )

        assertEquals(3, items.size)
        val turn1Block = items[1] as TimelineDisplayItem.AssistantTurnBlock
        assertEquals("t1", turn1Block.turnId)
        assertFalse(turn1Block.isSyntheticPlaceholder)
        assertFalse(turn1Block.isStreaming)
        assertEquals(AssistantHeaderVisual.Brand, resolveAssistantHeaderVisual(turn1Block))
        assertNotNull("Turn 1 real assistant block must retain its TurnMetrics", turn1Block.turnMetrics)
        assertEquals(44_000L, turn1Block.turnMetrics!!.durationMs)
        assertEquals(2_550L, turn1Block.turnMetrics!!.totalTokens)
        assertEquals(155.0, turn1Block.turnMetrics!!.tokensPerSec, 1e-6)
        assertFalse(turn1Block.turnMetrics!!.isEstimated)

        val unkeyedBlock = items[2] as TimelineDisplayItem.AssistantTurnBlock
        assertEquals("", unkeyedBlock.turnId)
        assertEquals("asst-pending-sess-unkeyed-metrics-thought-th-coord", unkeyedBlock.key)
        assertTrue(unkeyedBlock.isSyntheticPlaceholder)
        assertNull(unkeyedBlock.message)
        assertFalse(unkeyedBlock.isStreaming)
        assertEquals(AssistantHeaderVisual.Brand, resolveAssistantHeaderVisual(unkeyedBlock))
        assertEquals(0L, unkeyedBlock.turnMetrics?.durationMs ?: 0L)
        assertEquals(0.0, unkeyedBlock.turnMetrics?.tokensPerSec ?: 0.0, 1e-6)
        assertNotEquals(2_550L, unkeyedBlock.turnMetrics?.totalTokens ?: 0L)
    }

    @Test
    fun `running turn 2 keeps earlier completed tool-only turn and settled unkeyed block non-streaming with Brand header`() {
        val timeline = SessionTimeline(
            sessionId = "sess-settled-while-running",
            messages = listOf(
                TimelineMessage(
                    id = "u1",
                    seq = 1,
                    turnId = "t1",
                    role = ProtocolConstants.ROLE_USER,
                    harness = ProtocolConstants.HARNESS_CODEX,
                    content = "Run tool-only check",
                    timestamp = "2026-12-18T11:00:00Z",
                ),
                TimelineMessage(
                    id = "u2",
                    seq = 5,
                    turnId = "t2",
                    role = ProtocolConstants.ROLE_USER,
                    harness = ProtocolConstants.HARNESS_CODEX,
                    content = "Now apply the fix",
                    timestamp = "2026-12-18T11:01:00Z",
                ),
            ),
            thoughts = listOf(
                ThoughtBlock(
                    thoughtId = "th-t1",
                    seq = 2,
                    turnId = "t1",
                    content = "Checked files",
                    completed = true,
                    timestamp = "2026-12-18T11:00:02Z",
                ),
                ThoughtBlock(
                    thoughtId = "th-unkeyed",
                    seq = 3,
                    turnId = "",
                    content = "Historical unkeyed note",
                    completed = true,
                    timestamp = "2026-12-18T11:00:10Z",
                ),
                ThoughtBlock(
                    thoughtId = "th-t2",
                    seq = 6,
                    turnId = "t2",
                    content = "Applying patch...",
                    completed = false,
                    timestamp = "2026-12-18T11:01:02Z",
                ),
            ),
            toolCalls = listOf(
                ToolCallState(
                    toolCallId = "tc-t1",
                    seq = 2,
                    turnId = "t1",
                    kind = "read",
                    name = "read_file",
                    status = "done",
                    timestamp = "2026-12-18T11:00:03Z",
                ),
                ToolCallState(
                    toolCallId = "tc-unkeyed",
                    seq = 4,
                    turnId = "",
                    kind = "tool",
                    name = "coord_reply",
                    status = "done",
                    timestamp = "2026-12-18T11:00:11Z",
                ),
            ),
            turns = mapOf(
                "t1" to TurnSummary(
                    turnId = "t1",
                    completed = true,
                    durationMs = 5_000L,
                ),
            ),
        )

        val items = buildInterleavedTimelineItems(
            timeline = timeline,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            isSessionRunning = true,
        )

        val assistantBlocks = items.filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>()
        assertEquals(3, assistantBlocks.size)

        val turn1Block = assistantBlocks.first { it.turnId == "t1" }
        assertTrue(turn1Block.isSyntheticPlaceholder)
        assertNull(turn1Block.message)
        assertFalse("Completed keyed tool-only turn must not stream while Turn 2 runs", turn1Block.isStreaming)
        assertEquals(AssistantHeaderVisual.Brand, resolveAssistantHeaderVisual(turn1Block))

        val unkeyedBlock = assistantBlocks.first { it.turnId.isEmpty() }
        assertTrue(unkeyedBlock.isSyntheticPlaceholder)
        assertNull(unkeyedBlock.message)
        assertFalse("Settled unbound unkeyed block must not stream while Turn 2 runs", unkeyedBlock.isStreaming)
        assertEquals(AssistantHeaderVisual.Brand, resolveAssistantHeaderVisual(unkeyedBlock))

        val turn2Block = assistantBlocks.first { it.turnId == "t2" }
        assertTrue(turn2Block.isSyntheticPlaceholder)
        assertTrue(turn2Block.isStreaming)
        assertEquals(AssistantHeaderVisual.BraidedThinking, resolveAssistantHeaderVisual(turn2Block))

        // LocalPresenterRules must also keep completed keyed placeholders non-streaming while isSessionRunning=true
        val presenterItems = LocalPresenterRules.buildInterleavedTimeline(
            timeline = timeline,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            isSessionRunning = true,
        )
        val presenterTurn1 = presenterItems.first {
            it.kind == ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN && it.turnId == "t1"
        }
        assertTrue(presenterTurn1.isSyntheticPlaceholder)
        assertFalse(presenterTurn1.isStreaming)

        // Also verify orphan keyed completed turn in LocalPresenterRules (no matching user message)
        val orphanCompletedTimeline = SessionTimeline(
            sessionId = "sess-orphan-completed",
            thoughts = listOf(
                ThoughtBlock(thoughtId = "th-old", seq = 1, turnId = "t-old", content = "Old thought", completed = true),
            ),
            toolCalls = listOf(
                ToolCallState(toolCallId = "tc-old", seq = 2, turnId = "t-old", name = "coord_reply", status = "done"),
            ),
            turns = mapOf("t-old" to TurnSummary(turnId = "t-old", completed = true, durationMs = 2_000L)),
        )
        val orphanPresenterItems = LocalPresenterRules.buildInterleavedTimeline(
            timeline = orphanCompletedTimeline,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            isSessionRunning = true,
        )
        assertEquals(1, orphanPresenterItems.size)
        assertFalse(orphanPresenterItems.single().isStreaming)
    }

    @Test
    fun `unkeyed thoughts and tools bind to pending user turn without assistant reply and stream while running`() {
        val timeline = SessionTimeline(
            sessionId = "sess-unkeyed-live-bind",
            messages = listOf(
                TimelineMessage(
                    id = "u1",
                    seq = 1,
                    turnId = "t1",
                    role = ProtocolConstants.ROLE_USER,
                    harness = ProtocolConstants.HARNESS_OMP,
                    content = "First question",
                    timestamp = "2026-12-18T12:00:00Z",
                ),
                TimelineMessage(
                    id = "a1",
                    seq = 2,
                    turnId = "t1",
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    harness = ProtocolConstants.HARNESS_OMP,
                    content = "First answer",
                    streaming = false,
                    timestamp = "2026-12-18T12:00:05Z",
                ),
                TimelineMessage(
                    id = "u2",
                    seq = 3,
                    turnId = "t2",
                    role = ProtocolConstants.ROLE_USER,
                    harness = ProtocolConstants.HARNESS_AGY,
                    content = "Follow-up without assistant reply yet",
                    timestamp = "2026-12-18T12:01:00Z",
                ),
            ),
            thoughts = listOf(
                ThoughtBlock(
                    thoughtId = "th-live-unkeyed",
                    seq = 4,
                    turnId = "",
                    content = "Finished pre-tool reasoning",
                    completed = true,
                    timestamp = "2026-12-18T12:01:02Z",
                ),
            ),
            toolCalls = listOf(
                ToolCallState(
                    toolCallId = "tc-live-unkeyed",
                    seq = 5,
                    turnId = "",
                    kind = "read",
                    name = "read_file",
                    status = "done",
                    timestamp = "2026-12-18T12:01:03Z",
                ),
            ),
            turns = mapOf(
                "t1" to TurnSummary(turnId = "t1", completed = true, durationMs = 5_000L),
            ),
        )

        val runningItems = buildInterleavedTimelineItems(
            timeline = timeline,
            sessionHarness = ProtocolConstants.HARNESS_OMP,
            isSessionRunning = true,
        )

        assertEquals(4, runningItems.size)
        val liveUnkeyedBlock = runningItems[3] as TimelineDisplayItem.AssistantTurnBlock
        assertEquals("t2", liveUnkeyedBlock.turnId)
        assertEquals("asst-turn-sess-unkeyed-live-bind-t2", liveUnkeyedBlock.key)
        assertEquals(ProtocolConstants.HARNESS_AGY, liveUnkeyedBlock.harness)
        assertTrue(liveUnkeyedBlock.isSyntheticPlaceholder)
        assertTrue(liveUnkeyedBlock.isStreaming)
        assertEquals(AssistantHeaderVisual.BraidedThinking, resolveAssistantHeaderVisual(liveUnkeyedBlock))

        // Once Turn 2 completes (even if session still reports running), it settles cleanly to Brand
        val completedTurn2Items = buildInterleavedTimelineItems(
            timeline = timeline.copy(
                turns = timeline.turns + ("t2" to TurnSummary(turnId = "t2", completed = true, durationMs = 3_000L)),
            ),
            sessionHarness = ProtocolConstants.HARNESS_OMP,
            isSessionRunning = true,
        )
        val settledTurn2Block = completedTurn2Items[3] as TimelineDisplayItem.AssistantTurnBlock
        assertEquals("t2", settledTurn2Block.turnId)
        assertFalse(settledTurn2Block.isStreaming)
        assertEquals(AssistantHeaderVisual.Brand, resolveAssistantHeaderVisual(settledTurn2Block))
    }

    @Test
    fun `parsePeerTurnPrompt parses subagent_completed and peer_watch_triggered wakes while rejecting mid-sentence prose`() {
        // 1. <skein_subagent_completed> normal handoff with note, title, final_reply, and (+N more) changed_files suffix
        val subagentHandoffXml = """
            <skein_subagent_completed child_session_id="sess_child_1" role="scout" harness="codex" model="gpt-5" status="end_turn">
            <note>Inspect auth middleware</note>
            <title>Auth Scout</title>
            <final_reply>Verified <error> path and token refresh rules.</final_reply>
            <changed_files>internal/auth/middleware.go, internal/auth/token.go (+3 more)</changed_files>
            </skein_subagent_completed>
        """.trimIndent()
        assertTrue(isLikelyPeerTurnPrompt(subagentHandoffXml))
        val subHandoff = parsePeerTurnPrompt(subagentHandoffXml, steered = false)
        assertNotNull(subHandoff)
        assertEquals("sess_child_1", subHandoff!!.fromSessionId)
        assertEquals("Auth Scout", subHandoff.fromTitle)
        assertEquals(ProtocolConstants.HARNESS_CODEX, subHandoff.fromHarness)
        assertEquals(ProtocolConstants.PEER_MSG_HANDOFF, subHandoff.kind)
        assertEquals(
            "Inspect auth middleware\n\nVerified <error> path and token refresh rules.",
            subHandoff.body,
        )
        assertEquals(
            listOf("internal/auth/middleware.go", "internal/auth/token.go"),
            subHandoff.artifacts,
        )
        assertFalse(subHandoff.steered)

        // 2. <skein_subagent_completed> error/cancelled alert + role fallback + body fallback
        val subagentErrXml = """
            <skein_subagent_completed child_session_id="sess_child_2" role="task" harness="agy" status="error">
            <error>Context window exceeded</error>
            <final_reply>Partial patch written.</final_reply>
            </skein_subagent_completed>
        """.trimIndent()
        val subErr = parsePeerTurnPrompt(subagentErrXml, steered = true)
        assertNotNull(subErr)
        assertEquals("sess_child_2", subErr!!.fromSessionId)
        assertEquals("task", subErr.fromTitle)
        assertEquals(ProtocolConstants.HARNESS_AGY, subErr.fromHarness)
        assertEquals(ProtocolConstants.PEER_MSG_ALERT, subErr.kind)
        assertEquals("Context window exceeded\n\nPartial patch written.", subErr.body)
        assertTrue(subErr.steered)

        val subagentCancelledMinimal = """<skein_subagent_completed child_session_id="sess_child_3" status="cancelled"></skein_subagent_completed>"""
        val subCancelled = parsePeerTurnPrompt(subagentCancelledMinimal)
        assertNotNull(subCancelled)
        assertEquals(ProtocolConstants.PEER_MSG_ALERT, subCancelled!!.kind)
        assertEquals("cancelled", subCancelled.body)

        // 3. <skein_peer_watch_triggered> with <reply> deduplicating identical final_reply and prepending <note>
        val watchReplyXml = """
            <skein_peer_watch_triggered watch_id="pw_1" target="sess_worker" reason="reply" reply_to="pmsg_req_1">
            <note>Resume merge once worker confirms</note>
            <reply from="sess_worker_override" id="pmsg_ans_1">All parity checks green.</reply>
            <final_reply>All parity checks green.</final_reply>
            <changed_files>pkg/mobile/bridge.go (+1 more)</changed_files>
            </skein_peer_watch_triggered>
        """.trimIndent()
        assertTrue(isLikelyPeerTurnPrompt(watchReplyXml))
        val watchReply = parsePeerTurnPrompt(watchReplyXml)
        assertNotNull(watchReply)
        assertEquals("pmsg_ans_1", watchReply!!.messageId)
        assertEquals("sess_worker_override", watchReply.fromSessionId)
        assertEquals("pmsg_req_1", watchReply.replyToId)
        assertEquals(ProtocolConstants.PEER_MSG_ANSWER, watchReply.kind)
        assertEquals("Resume merge once worker confirms\n\nAll parity checks green.", watchReply.body)
        assertEquals(listOf("pkg/mobile/bridge.go"), watchReply.artifacts)

        // 4. <skein_peer_watch_triggered> lifecycle alert / handoff / info fallbacks
        val watchApprovalXml = """
            <skein_peer_watch_triggered watch_id="pw_2" target="sess_worker" reason="waiting_approval">
            </skein_peer_watch_triggered>
        """.trimIndent()
        val watchApproval = parsePeerTurnPrompt(watchApprovalXml)
        assertNotNull(watchApproval)
        assertEquals("pw_2", watchApproval!!.messageId)
        assertEquals("sess_worker", watchApproval.fromSessionId)
        assertEquals(ProtocolConstants.PEER_MSG_ALERT, watchApproval.kind)
        assertEquals("waiting_approval", watchApproval.body)

        val watchIdleHandoffXml = """
            <skein_peer_watch_triggered watch_id="pw_3" target="sess_worker" reason="idle">
            <final_reply>Completed slice 2.</final_reply>
            </skein_peer_watch_triggered>
        """.trimIndent()
        val watchHandoff = parsePeerTurnPrompt(watchIdleHandoffXml)
        assertNotNull(watchHandoff)
        assertEquals(ProtocolConstants.PEER_MSG_HANDOFF, watchHandoff!!.kind)
        assertEquals("Completed slice 2.", watchHandoff.body)

        val watchIdleInfoXml = """<skein_peer_watch_triggered watch_id="pw_4" target="sess_worker" reason="idle"></skein_peer_watch_triggered>"""
        val watchInfo = parsePeerTurnPrompt(watchIdleInfoXml)
        assertNotNull(watchInfo)
        assertEquals(ProtocolConstants.PEER_MSG_INFO, watchInfo!!.kind)
        assertEquals("idle", watchInfo.body)

        // 5. Reject normal user prompts & mid-sentence / multi-block prose mentioning <skein_subagent_completed>
        assertFalse(isLikelyPeerTurnPrompt("Fix the timeline scroll bounce"))
        assertNull(parsePeerTurnPrompt("Fix the timeline scroll bounce"))
        assertNull(
            parsePeerTurnPrompt(
                "Why did <skein_subagent_completed child_session_id=\"c1\" status=\"end_turn\"><title>A</title></skein_subagent_completed> show up?",
            ),
        )
        assertNull(
            parsePeerTurnPrompt(
                "<skein_subagent_completed child_session_id=\"c1\" status=\"end_turn\"><title>A</title></skein_subagent_completed> please summarize this",
            ),
        )
        assertNull(
            parsePeerTurnPrompt(
                "<skein_subagent_completed child_session_id=\"c1\" status=\"end_turn\"><title>A</title></skein_subagent_completed> vs <skein_subagent_completed child_session_id=\"c2\" status=\"error\"><title>B</title></skein_subagent_completed>",
            ),
        )
    }

    @Test
    fun `formatQueuedTurnPreview renders clean single-line previews for peer wakes and normal user prompts`() {
        val subagentXml = """
            <skein_subagent_completed child_session_id="sess_child_1" role="scout" harness="codex" status="end_turn">
            <title>Auth Scout</title>
            <final_reply>Found 3 token leaks in middleware.
            Second line omitted from single-line summary.</final_reply>
            </skein_subagent_completed>
        """.trimIndent()
        assertEquals(
            "[Codex] Auth Scout · Found 3 token leaks in middleware.",
            formatQueuedTurnPreview(subagentXml),
        )

        val watchXml = """
            <skein_peer_watch_triggered watch_id="pw_1" target="sess_worker" reason="reply">
            <reply from="sess_worker" id="pmsg_9">Ready to merge branch.</reply>
            </skein_peer_watch_triggered>
        """.trimIndent()
        assertEquals(
            "[sess_worker] Ready to merge branch.",
            formatQueuedTurnPreview(watchXml),
        )

        val peerMsgXml = """
            <skein_peer_message id="pmsg_2" from="sess_a" from_title="Alpha" from_harness="agy" from_branch="feat/ui" kind="handoff">
            Updated PeerCard parser.
            <artifacts>PeerCard.kt</artifacts>
            </skein_peer_message>
        """.trimIndent()
        assertEquals(
            "[Antigravity · feat/ui] Alpha · Updated PeerCard parser.",
            formatQueuedTurnPreview(peerMsgXml),
        )

        val overlapPrompt = "[skein peer overlap] PeerCard.kt is also touched by sess_b; coordinate before editing."
        assertEquals(
            "[overlap] PeerCard.kt is also touched by sess_b; coordinate before editing.",
            formatQueuedTurnPreview(overlapPrompt),
        )
        assertEquals(
            "[overlap]",
            formatQueuedTurnPreview("[skein peer overlap]"),
        )

        val normalUserPrompt = "First line of user prompt\r\nSecond line\nThird line"
        assertEquals(
            "First line of user prompt Second line Third line",
            formatQueuedTurnPreview(normalUserPrompt),
        )

        val proseWithXmlMention = "Please parse <skein_subagent_completed>\nand show a clean preview"
        assertEquals(
            "Please parse <skein_subagent_completed> and show a clean preview",
            formatQueuedTurnPreview(proseWithXmlMention),
        )

        // Verify reserved hydrating LazyColumn keys never collide with timeline display item keys
        val collidedItems = ensureUniqueTimelineDisplayKeys(
            listOf(
                TimelineDisplayItem.UserTurnItem(
                    key = "hydrating-older-history",
                    message = TimelineMessage(id = "u-collide-1", role = ProtocolConstants.ROLE_USER, content = "Hi"),
                ),
                TimelineDisplayItem.UserTurnItem(
                    key = "hydrating-timeline",
                    message = TimelineMessage(id = "u-collide-2", role = ProtocolConstants.ROLE_USER, content = "Hello"),
                ),
            ),
        )
        assertNotEquals("hydrating-older-history", collidedItems[0].key)
        assertNotEquals("hydrating-timeline", collidedItems[1].key)
    }
}
