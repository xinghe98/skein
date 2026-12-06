package io.github.xinghe98.skein.ui.screens

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.automirrored.outlined.PlaylistAdd
import androidx.compose.material.icons.automirrored.outlined.Send
import androidx.compose.material.icons.outlined.AlternateEmail
import androidx.compose.material.icons.outlined.Archive
import androidx.compose.material.icons.outlined.ArrowUpward
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.Groups
import androidx.compose.material.icons.outlined.KeyboardArrowDown
import androidx.compose.material.icons.outlined.KeyboardArrowUp
import androidx.compose.material.icons.outlined.Memory
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.outlined.StopCircle
import androidx.compose.material.icons.outlined.SwapHoriz
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material.icons.outlined.Unarchive
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.IsoTimeParser
import io.github.xinghe98.skein.platform.rememberPlatformClipboard
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.ContextAttachment
import io.github.xinghe98.skein.protocol.DiffUpdatedPayload
import io.github.xinghe98.skein.protocol.OptimisticMessage
import io.github.xinghe98.skein.protocol.PeerMessage
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionErrorPayload
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.protocol.WorkLogPayload
import io.github.xinghe98.skein.state.DraftSessionState
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.AccessAndPlanSheet
import io.github.xinghe98.skein.ui.components.AutocompleteKind
import io.github.xinghe98.skein.ui.components.ComposerAutocompleteTray
import io.github.xinghe98.skein.ui.components.DiffStatsText
import io.github.xinghe98.skein.ui.components.MarkdownText
import io.github.xinghe98.skein.ui.components.ModelEffortHarnessSheet
import io.github.xinghe98.skein.ui.components.PeerCard
import io.github.xinghe98.skein.ui.components.ProjectIdentityBadge
import io.github.xinghe98.skein.ui.components.SessionErrorTrayCard
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinTopBar
import io.github.xinghe98.skein.ui.components.TelescopingTraysStack
import io.github.xinghe98.skein.ui.components.WhereWorktreeSheet
import io.github.xinghe98.skein.ui.components.buildSearchHighlightedText
import io.github.xinghe98.skein.ui.components.detectAutocompleteTrigger
import io.github.xinghe98.skein.ui.components.extractSearchSnippet
import io.github.xinghe98.skein.ui.components.harnessGlyph
import io.github.xinghe98.skein.ui.components.harnessShortName
import io.github.xinghe98.skein.ui.components.localizedEffortLabel
import io.github.xinghe98.skein.ui.components.skeinOutlinedButtonColors
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.screens.review.DiffReviewPane
import io.github.xinghe98.skein.ui.screens.review.EditablePlanPane
import io.github.xinghe98.skein.ui.screens.review.FilesTreePane
import io.github.xinghe98.skein.ui.theme.BraidedThinkingIndicator
import io.github.xinghe98.skein.ui.theme.ContentMs
import io.github.xinghe98.skein.ui.theme.MicroMs
import io.github.xinghe98.skein.ui.theme.RadiusCard
import io.github.xinghe98.skein.ui.theme.RadiusComposer
import io.github.xinghe98.skein.ui.theme.RadiusLG
import io.github.xinghe98.skein.ui.theme.RadiusMD
import io.github.xinghe98.skein.ui.theme.RadiusPill
import io.github.xinghe98.skein.ui.theme.RadiusSM
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.Space4
import io.github.xinghe98.skein.ui.theme.SpaceHair
import io.github.xinghe98.skein.ui.theme.SpaceTight
import io.github.xinghe98.skein.ui.theme.borderEmphasisWidth
import io.github.xinghe98.skein.ui.theme.effectiveDuration
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import kotlinx.coroutines.delay
import org.jetbrains.compose.ui.tooling.preview.Preview

// -----------------------------------------------------------------------------
// Pure Interleaved Timeline Model & Builder (Desktop 4-Invariant Parity)
// -----------------------------------------------------------------------------

internal sealed class TimelineDisplayItem {
    abstract val key: String

    data class UserTurnItem(
        override val key: String,
        val message: TimelineMessage,
    ) : TimelineDisplayItem()

    data class AssistantTurnBlock(
        override val key: String,
        val turnId: String,
        val harness: String,
        val message: TimelineMessage?,
        val thoughts: List<ThoughtBlock>,
        val toolCalls: List<ToolCallState>,
        val pinnedSubagents: List<WorkLogPayload>,
        val regularWorkLogs: List<WorkLogPayload>,
        val isStreaming: Boolean,
        val isSyntheticPlaceholder: Boolean,
        val showDiffSummary: Boolean,
        val diffFilesCount: Int,
        val diffAdditions: Int,
        val diffDeletions: Int,
    ) : TimelineDisplayItem() {
        val activeToolCalls: List<ToolCallState>
            get() = toolCalls.filter { isToolCallActive(it.status) }

        val completedToolCalls: List<ToolCallState>
            get() = toolCalls.filterNot { isToolCallActive(it.status) }
    }

    data class SystemMessageItem(
        override val key: String,
        val message: TimelineMessage,
    ) : TimelineDisplayItem()

    data class PeerMessageItem(
        override val key: String,
        val peerMessage: PeerMessage,
    ) : TimelineDisplayItem()

    data class OptimisticTurnItem(
        override val key: String,
        val optimistic: OptimisticMessage,
    ) : TimelineDisplayItem()

    data class SessionErrorItem(
        override val key: String,
        val payload: SessionErrorPayload,
    ) : TimelineDisplayItem()
}

internal fun isToolCallActive(status: String): Boolean =
    when (status.trim().lowercase()) {
        "", "running", "pending", "in_progress" -> true
        else -> false
    }

private data class IndexedTimelineEntry(
    val item: TimelineDisplayItem,
    val seq: Long,
    val tsMs: Long,
)

private fun parseTimelineTimestampMs(raw: String): Long {
    if (raw.isBlank()) return 0L
    return IsoTimeParser.parseEpochMillis(raw) ?: 0L
}

private fun peerBeforeNormal(pSeq: Long, pTsMs: Long, nSeq: Long, nTsMs: Long): Boolean {
    if (pTsMs > 0L && nTsMs > 0L && pTsMs != nTsMs) {
        return pTsMs < nTsMs
    }
    if (pSeq > 0L && nSeq > 0L && pSeq != nSeq) {
        return pSeq < nSeq
    }
    return false
}

/**
 * Pure, deterministic multi-turn interleaved timeline projection enforcing all 4 desktop invariants:
 * 1. Multi-turn interleaving by `turnId` & `seq` (`User` -> `AssistantTurnBlock` per turn).
 * 2. Turn 2+ synthetic streaming placeholder when thoughts/toolCalls/workLog arrive after a user turn
 *    before the assistant's first `message.delta`, never attaching back onto a prior turn.
 * 3. Subagent (`kind == "subagent"`) worklogs and active tool calls stay surfaced even when tools fold.
 * 4. `PeerMessage` entries interleave chronologically / by `deliveredSeq` via two-pointer merge.
 */
internal fun buildInterleavedTimelineItems(
    timeline: SessionTimeline,
    sessionHarness: String,
    diff: DiffUpdatedPayload? = null,
    isSessionRunning: Boolean = false,
): List<TimelineDisplayItem> {
    val orderedMessages = if (timeline.messages.isNotEmpty() && timeline.messages.all { it.seq > 0L }) {
        timeline.messages.withIndex()
            .sortedWith(compareBy<IndexedValue<TimelineMessage>> { it.value.seq }.thenBy { it.index })
            .map { it.value }
    } else {
        timeline.messages
    }

    val orderedThoughts = if (timeline.thoughts.isNotEmpty() && timeline.thoughts.all { it.seq > 0L }) {
        timeline.thoughts.withIndex()
            .sortedWith(compareBy<IndexedValue<ThoughtBlock>> { it.value.seq }.thenBy { it.index })
            .map { it.value }
    } else {
        timeline.thoughts
    }

    val orderedTools = if (timeline.toolCalls.isNotEmpty() && timeline.toolCalls.all { it.seq > 0L }) {
        timeline.toolCalls.withIndex()
            .sortedWith(compareBy<IndexedValue<ToolCallState>> { it.value.seq }.thenBy { it.index })
            .map { it.value }
    } else {
        timeline.toolCalls
    }

    val thoughtsByTurn = LinkedHashMap<String, MutableList<ThoughtBlock>>()
    val unkeyedThoughts = mutableListOf<ThoughtBlock>()
    orderedThoughts.forEach { tb ->
        if (tb.turnId.isNotBlank()) {
            thoughtsByTurn.getOrPut(tb.turnId) { mutableListOf() }.add(tb)
        } else {
            unkeyedThoughts.add(tb)
        }
    }

    val toolsByTurn = LinkedHashMap<String, MutableList<ToolCallState>>()
    val unkeyedTools = mutableListOf<ToolCallState>()
    orderedTools.forEach { tc ->
        if (tc.turnId.isNotBlank()) {
            toolsByTurn.getOrPut(tc.turnId) { mutableListOf() }.add(tc)
        } else {
            unkeyedTools.add(tc)
        }
    }

    val harnessByTurn = mutableMapOf<String, String>()
    orderedMessages.forEach { msg ->
        if (msg.turnId.isNotBlank() && msg.harness.isNotBlank()) {
            harnessByTurn[msg.turnId] = msg.harness
        }
    }

    val usedThoughtTurns = mutableSetOf<String>()
    val usedToolTurns = mutableSetOf<String>()
    val normalEntries = mutableListOf<IndexedTimelineEntry>()
    var lastAssistantIdx = -1
    var lastUserIdx = -1
    var lastUserTurnId = ""
    var lastUserHarness = ""
    var pendingUserTurnId = ""

    fun emitSyntheticAssistantForTurn(turnId: String) {
        val turnThoughts = if (turnId !in usedThoughtTurns) {
            thoughtsByTurn[turnId].orEmpty().also { if (it.isNotEmpty()) usedThoughtTurns += turnId }
        } else {
            emptyList()
        }
        val turnTools = if (turnId !in usedToolTurns) {
            toolsByTurn[turnId].orEmpty().also { if (it.isNotEmpty()) usedToolTurns += turnId }
        } else {
            emptyList()
        }
        if (turnThoughts.isEmpty() && turnTools.isEmpty()) return

        val resolvedHarness = harnessByTurn[turnId].orEmpty().ifBlank { sessionHarness }
        val streaming = turnThoughts.any { !it.completed } ||
            turnTools.any { isToolCallActive(it.status) } ||
            isSessionRunning
        val seq = listOfNotNull(
            turnThoughts.firstOrNull()?.seq?.takeIf { it > 0L },
            turnTools.firstOrNull()?.seq?.takeIf { it > 0L },
        ).minOrNull() ?: 0L
        val tsMs = listOfNotNull(
            turnThoughts.firstOrNull()?.timestamp?.let(::parseTimelineTimestampMs)?.takeIf { it > 0L },
            turnTools.firstOrNull()?.timestamp?.let(::parseTimelineTimestampMs)?.takeIf { it > 0L },
        ).minOrNull() ?: 0L

        val block = TimelineDisplayItem.AssistantTurnBlock(
            key = "asst-pending-${timeline.sessionId}-$turnId",
            turnId = turnId,
            harness = resolvedHarness,
            message = null,
            thoughts = turnThoughts,
            toolCalls = turnTools,
            pinnedSubagents = emptyList(),
            regularWorkLogs = emptyList(),
            isStreaming = streaming,
            isSyntheticPlaceholder = true,
            showDiffSummary = false,
            diffFilesCount = 0,
            diffAdditions = 0,
            diffDeletions = 0,
        )
        lastAssistantIdx = normalEntries.size
        normalEntries.add(IndexedTimelineEntry(block, seq, tsMs))
    }

    orderedMessages.forEachIndexed { idx, msg ->
        val stableMsgKey = msg.id.ifBlank { "${timeline.sessionId}-${msg.seq}-$idx" }
        val msgTsMs = parseTimelineTimestampMs(msg.timestamp)
        when (msg.role) {
            ProtocolConstants.ROLE_USER -> {
                // If the previous user turn had pending thoughts/tools without an assistant reply,
                // flush its synthetic placeholder right before this new turn so turns never cross-wire.
                if (pendingUserTurnId.isNotBlank() && pendingUserTurnId != msg.turnId) {
                    emitSyntheticAssistantForTurn(pendingUserTurnId)
                }
                if (!msg.steered) {
                    pendingUserTurnId = msg.turnId
                    lastUserTurnId = msg.turnId
                    lastUserHarness = msg.harness
                }
                lastUserIdx = normalEntries.size
                normalEntries.add(
                    IndexedTimelineEntry(
                        item = TimelineDisplayItem.UserTurnItem(
                            key = "u-$stableMsgKey-${msg.seq}",
                            message = msg,
                        ),
                        seq = msg.seq,
                        tsMs = msgTsMs,
                    ),
                )
            }

            ProtocolConstants.ROLE_SYSTEM -> {
                normalEntries.add(
                    IndexedTimelineEntry(
                        item = TimelineDisplayItem.SystemMessageItem(
                            key = "sys-$stableMsgKey-${msg.seq}",
                            message = msg,
                        ),
                        seq = msg.seq,
                        tsMs = msgTsMs,
                    ),
                )
            }

            else -> {
                val turnId = msg.turnId
                val turnThoughts = if (turnId.isNotBlank() && turnId !in usedThoughtTurns) {
                    usedThoughtTurns += turnId
                    thoughtsByTurn[turnId].orEmpty()
                } else {
                    emptyList()
                }
                val turnTools = if (turnId.isNotBlank() && turnId !in usedToolTurns) {
                    usedToolTurns += turnId
                    toolsByTurn[turnId].orEmpty()
                } else {
                    emptyList()
                }
                if (turnId.isNotBlank() && turnId == pendingUserTurnId) {
                    pendingUserTurnId = ""
                }
                val resolvedHarness = msg.harness.ifBlank {
                    harnessByTurn[turnId].orEmpty()
                }.ifBlank { sessionHarness }
                val streaming = msg.streaming ||
                    turnThoughts.any { !it.completed } ||
                    turnTools.any { isToolCallActive(it.status) }

                val block = TimelineDisplayItem.AssistantTurnBlock(
                    key = "a-$stableMsgKey-${msg.seq}",
                    turnId = turnId,
                    harness = resolvedHarness,
                    message = msg,
                    thoughts = turnThoughts,
                    toolCalls = turnTools,
                    pinnedSubagents = emptyList(),
                    regularWorkLogs = emptyList(),
                    isStreaming = streaming,
                    isSyntheticPlaceholder = false,
                    showDiffSummary = false,
                    diffFilesCount = 0,
                    diffAdditions = 0,
                    diffDeletions = 0,
                )
                lastAssistantIdx = normalEntries.size
                normalEntries.add(IndexedTimelineEntry(block, msg.seq, msgTsMs))
            }
        }
    }

    // Flush any remaining unattached thoughts/tools by turnId into synthetic AssistantTurnBlocks
    // (critical for Turn 2+ before assistant message.delta arrives!)
    val unattachedTurns = LinkedHashSet<String>()
    thoughtsByTurn.keys.filter { it !in usedThoughtTurns }.forEach { unattachedTurns += it }
    toolsByTurn.keys.filter { it !in usedToolTurns }.forEach { unattachedTurns += it }
    unattachedTurns.forEach { turnId ->
        emitSyntheticAssistantForTurn(turnId)
    }

    // Unkeyed thoughts / tool calls also project into their own synthetic AssistantTurnBlock
    if (unkeyedThoughts.isNotEmpty() || unkeyedTools.isNotEmpty()) {
        val keySeed = unkeyedThoughts.firstOrNull()?.thoughtId?.takeIf { it.isNotBlank() }?.let { "thought-$it" }
            ?: unkeyedTools.firstOrNull()?.toolCallId?.takeIf { it.isNotBlank() }?.let { "tool-$it" }
            ?: "unkeyed-${normalEntries.size}"
        val streaming = unkeyedThoughts.any { !it.completed } ||
            unkeyedTools.any { isToolCallActive(it.status) } ||
            isSessionRunning
        val seq = listOfNotNull(
            unkeyedThoughts.firstOrNull()?.seq?.takeIf { it > 0L },
            unkeyedTools.firstOrNull()?.seq?.takeIf { it > 0L },
        ).minOrNull() ?: 0L
        val tsMs = listOfNotNull(
            unkeyedThoughts.firstOrNull()?.timestamp?.let(::parseTimelineTimestampMs)?.takeIf { it > 0L },
            unkeyedTools.firstOrNull()?.timestamp?.let(::parseTimelineTimestampMs)?.takeIf { it > 0L },
        ).minOrNull() ?: 0L
        val block = TimelineDisplayItem.AssistantTurnBlock(
            key = "asst-pending-${timeline.sessionId}-$keySeed",
            turnId = lastUserTurnId,
            harness = lastUserHarness.ifBlank { sessionHarness },
            message = null,
            thoughts = unkeyedThoughts,
            toolCalls = unkeyedTools,
            pinnedSubagents = emptyList(),
            regularWorkLogs = emptyList(),
            isStreaming = streaming,
            isSyntheticPlaceholder = true,
            showDiffSummary = false,
            diffFilesCount = 0,
            diffAdditions = 0,
            diffDeletions = 0,
        )
        lastAssistantIdx = normalEntries.size
        normalEntries.add(IndexedTimelineEntry(block, seq, tsMs))
    }

    // Attach WorkLog entries (separating pinned subagents from regular worklogs).
    // If a trailing user turn has arrived with worklog activity and no assistant block after it yet,
    // synthesize a streaming AssistantTurnBlock so worklogs never attach back onto a previous turn.
    val subagents = timeline.workLog.filter { it.kind.equals("subagent", ignoreCase = true) }
    val regularLogs = timeline.workLog.filterNot { it.kind.equals("subagent", ignoreCase = true) }
    if (timeline.workLog.isNotEmpty() && (lastAssistantIdx < 0 || lastUserIdx > lastAssistantIdx)) {
        val turnKey = lastUserTurnId.ifBlank { "wl-${timeline.workLog.size}" }
        val synthBlock = TimelineDisplayItem.AssistantTurnBlock(
            key = "asst-worklog-${timeline.sessionId}-$turnKey",
            turnId = lastUserTurnId,
            harness = lastUserHarness.ifBlank { sessionHarness },
            message = null,
            thoughts = emptyList(),
            toolCalls = emptyList(),
            pinnedSubagents = subagents,
            regularWorkLogs = regularLogs,
            isStreaming = isSessionRunning || timeline.workLog.any { isToolCallActive(it.status) },
            isSyntheticPlaceholder = true,
            showDiffSummary = false,
            diffFilesCount = 0,
            diffAdditions = 0,
            diffDeletions = 0,
        )
        lastAssistantIdx = normalEntries.size
        normalEntries.add(IndexedTimelineEntry(synthBlock, 0L, 0L))
    } else if (lastAssistantIdx >= 0 && timeline.workLog.isNotEmpty()) {
        val existingEntry = normalEntries[lastAssistantIdx]
        val existingBlock = existingEntry.item as TimelineDisplayItem.AssistantTurnBlock
        normalEntries[lastAssistantIdx] = existingEntry.copy(
            item = existingBlock.copy(
                pinnedSubagents = subagents,
                regularWorkLogs = regularLogs,
            ),
        )
    }

    // Attach inline diff summary chip to the latest assistant turn block
    if (lastAssistantIdx >= 0 && diff != null && diff.files.isNotEmpty()) {
        val existingEntry = normalEntries[lastAssistantIdx]
        val existingBlock = existingEntry.item as TimelineDisplayItem.AssistantTurnBlock
        val addTotal = diff.files.sumOf { it.additions.coerceAtLeast(0) }
            .takeIf { it > 0 } ?: diff.totalAdditions
        val delTotal = diff.files.sumOf { it.deletions.coerceAtLeast(0) }
            .takeIf { it > 0 } ?: diff.totalDeletions
        normalEntries[lastAssistantIdx] = existingEntry.copy(
            item = existingBlock.copy(
                showDiffSummary = true,
                diffFilesCount = diff.files.size,
                diffAdditions = addTotal,
                diffDeletions = delTotal,
            ),
        )
    }

    // Interleave PeerMessage cards chronologically / by deliveredSeq
    val orderedPeers = when {
        timeline.peerMessages.isNotEmpty() && timeline.peerMessages.all { it.deliveredSeq > 0L } -> {
            timeline.peerMessages.withIndex()
                .sortedWith(compareBy<IndexedValue<PeerMessage>> { it.value.deliveredSeq }.thenBy { it.index })
                .map { it.value }
        }
        timeline.peerMessages.isNotEmpty() && timeline.peerMessages.all { parseTimelineTimestampMs(it.createdAt) > 0L } -> {
            timeline.peerMessages.withIndex()
                .sortedWith(compareBy<IndexedValue<PeerMessage>> { parseTimelineTimestampMs(it.value.createdAt) }.thenBy { it.index })
                .map { it.value }
        }
        else -> timeline.peerMessages
    }

    val peerEntries = orderedPeers.mapIndexed { idx, pm ->
        val peerKey = "peer-${pm.id.ifBlank { "${timeline.sessionId}-${pm.deliveredSeq}-$idx" }}"
        IndexedTimelineEntry(
            item = TimelineDisplayItem.PeerMessageItem(key = peerKey, peerMessage = pm),
            seq = pm.deliveredSeq,
            tsMs = parseTimelineTimestampMs(pm.createdAt),
        )
    }

    val merged = ArrayList<TimelineDisplayItem>(
        normalEntries.size + peerEntries.size + timeline.optimistic.size + 1,
    )
    var ni = 0
    var pi = 0
    while (ni < normalEntries.size && pi < peerEntries.size) {
        val p = peerEntries[pi]
        val n = normalEntries[ni]
        if (peerBeforeNormal(p.seq, p.tsMs, n.seq, n.tsMs)) {
            merged.add(p.item)
            pi++
        } else {
            merged.add(n.item)
            ni++
        }
    }
    while (ni < normalEntries.size) {
        merged.add(normalEntries[ni++].item)
    }
    while (pi < peerEntries.size) {
        merged.add(peerEntries[pi++].item)
    }

    // Append optimistic bubbles and structured lastError at tail
    timeline.optimistic.forEachIndexed { idx, opt ->
        val key = "opt-${opt.clientMsgId.ifBlank { idx.toString() }}"
        merged.add(TimelineDisplayItem.OptimisticTurnItem(key = key, optimistic = opt))
    }
    timeline.lastError?.let { err ->
        merged.add(TimelineDisplayItem.SessionErrorItem(key = "session-error-${timeline.sessionId}", payload = err))
    }

    return merged
}

private enum class ThreadPane {
    CHAT,
    DIFF,
    FILES,
    PLAN,
}

private enum class ActiveComposerSheet {
    NONE,
    ACCESS_PLAN,
    WHERE,
    MODEL_EFFORT,
}

private enum class ActiveSessionModal {
    NONE,
    COMMIT_MERGE,
    HANDOFF,
    PEERS,
    MEMORIES,
}

// -----------------------------------------------------------------------------
// Primary Thread Workspace Screen (Cross-Slice Contract with 3A & 3C)
// -----------------------------------------------------------------------------

@Composable
fun ThreadWorkspaceScreen(
    sessionId: String?,
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
    showBackButton: Boolean = true,
    showReviewTabs: Boolean = true,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val focusManager = LocalFocusManager.current
    val reducedMotion = rememberReducedMotion()

    val session = remember(sessionId, uiState.sessions) {
        if (sessionId.isNullOrBlank()) null
        else uiState.sessions.firstOrNull { it.id == sessionId }
    }
    val draft = uiState.draftSession
    val isDraftMode = session == null

    val resolvedHostId = session?.hostId ?: draft?.hostId.orEmpty()
        .ifBlank { uiState.hosts.firstOrNull { it.isLive }?.host?.id ?: uiState.hosts.firstOrNull()?.host?.id.orEmpty() }
    val resolvedHostState = uiState.hosts.firstOrNull { it.host.id == resolvedHostId }
    val hostName = resolvedHostState?.host?.name?.ifBlank { resolvedHostId }.orEmpty()

    val resolvedProjectId = session?.projectId ?: draft?.projectId.orEmpty()
        .ifBlank { uiState.projects.firstOrNull()?.id.orEmpty() }
    val resolvedProject = uiState.projects.firstOrNull { it.id == resolvedProjectId }
    val projectName = resolvedProject?.name?.ifBlank { resolvedProjectId }.orEmpty()

    val projectWorktrees = uiState.worktrees[resolvedProjectId].orEmpty()
    val projectBranches = uiState.branches[resolvedProjectId].orEmpty()
    val projectSessions = remember(uiState.sessions, resolvedProjectId) {
        if (resolvedProjectId.isBlank()) uiState.sessions
        else uiState.sessions.filter { it.projectId == resolvedProjectId }
    }

    val currentWorktreeId = session?.worktreeId ?: draft?.worktreeId.orEmpty()
    val activeWorktree = remember(session, currentWorktreeId, projectWorktrees, uiState.worktrees) {
        if (session != null) uiState.worktreeForSession(session.id)
        else projectWorktrees.firstOrNull { it.id == currentWorktreeId }
            ?: projectWorktrees.firstOrNull { it.isMain }
    }
    val liveBranch = activeWorktree?.branch?.ifBlank { activeWorktree.name }
        ?: draft?.branch.orEmpty().ifBlank { resolvedProject?.defaultBranch.orEmpty() }
    val sourceSnapshotBranch = session?.sourceContext?.branch.orEmpty()
    val targetMergeBranch = activeWorktree?.baseBranch?.ifBlank {
        resolvedProject?.defaultBranch.orEmpty().ifBlank { "main" }
    } ?: resolvedProject?.defaultBranch.orEmpty().ifBlank { "main" }

    val timeline = if (session != null) uiState.timelines[session.id] else null
    val sessionDiff = if (session != null) uiState.diffForSession(session.id) else null
    val planSteps = if (session != null) uiState.plans[session.id].orEmpty() else emptyList()
    val sessionOverlaps = if (session != null) uiState.overlapsForSession(session.id) else emptyList()
    val pendingApprovals = remember(session?.id, uiState.approvals) {
        if (session == null) emptyList()
        else uiState.approvals.filter { it.sessionId == session.id }
    }
    val pendingApproval = pendingApprovals.firstOrNull()
    val approvalBoundary = remember(pendingApproval, activeWorktree?.path, resolvedProject?.rootPath) {
        if (pendingApproval == null) ""
        else actions.classifyApprovalBoundary(
            pendingApproval,
            activeWorktree?.path?.ifBlank { resolvedProject?.rootPath.orEmpty() }.orEmpty(),
        )
    }

    val isHostSyncing = if (session != null) {
        uiState.isHostSyncingForSession(session.id)
    } else {
        uiState.isAnyHostSyncing
    }
    val syncProgress = remember(resolvedHostState) {
        val hs = resolvedHostState
        if (hs != null && hs.isSyncing && hs.syncTargetSeq > 0L) {
            (hs.syncLocalSeq.toFloat() / hs.syncTargetSeq.toFloat()).coerceIn(0f, 1f)
        } else {
            null
        }
    }

    // Pane & review navigation state
    var activePane by rememberSaveable(session?.id) { mutableStateOf(ThreadPane.CHAT) }
    var selectedDiffFile by rememberSaveable(session?.id) { mutableStateOf<String?>(null) }

    // Header search, inline rename, overflow menu & sheets/modals
    var searchOpen by rememberSaveable(session?.id) { mutableStateOf(false) }
    var searchQuery by rememberSaveable(session?.id) { mutableStateOf("") }
    var searchMatchCursor by rememberSaveable(session?.id) { mutableIntStateOf(0) }
    var renamingActive by rememberSaveable(session?.id) { mutableStateOf(false) }
    var renameDraft by rememberSaveable(session?.id) { mutableStateOf("") }
    var overflowExpanded by remember { mutableStateOf(false) }
    var activeSheet by remember { mutableStateOf(ActiveComposerSheet.NONE) }
    var activeModal by remember { mutableStateOf(ActiveSessionModal.NONE) }

    // Composer text, attachments & autocomplete dismissal
    var composerText by rememberSaveable(session?.id ?: "draft") { mutableStateOf(draft?.prompt.orEmpty()) }
    val composerAttachments = remember(session?.id ?: "draft") {
        mutableStateListOf<ContextAttachment>().apply {
            if (isDraftMode && draft != null) addAll(draft.attachments)
        }
    }
    var dismissedAutocompleteText by remember { mutableStateOf<String?>(null) }

    // Ensure Draft Project Mode initializes DraftSessionState when a project exists
    LaunchedEffect(isDraftMode, draft == null, resolvedHostId, resolvedProjectId) {
        if (isDraftMode && draft == null && resolvedProjectId.isNotBlank()) {
            actions.onStartDraftSession(resolvedHostId, resolvedProjectId, currentWorktreeId)
        }
    }

    // Hydrate commands, worktrees, branches & worktree files once per session/worktree
    LaunchedEffect(session?.id, currentWorktreeId, resolvedHostId, resolvedProjectId) {
        if (session != null && uiState.sessionCommands[session.id] == null) {
            actions.onRefreshSessionCommands(session.id)
        }
        if (resolvedHostId.isNotBlank() && resolvedProjectId.isNotBlank()) {
            if (uiState.worktrees[resolvedProjectId] == null) {
                actions.onRefreshWorktrees(resolvedHostId, resolvedProjectId)
            }
            if (uiState.branches[resolvedProjectId] == null) {
                actions.onRefreshBranches(resolvedHostId, resolvedProjectId)
            }
        }
        if (resolvedHostId.isNotBlank() && currentWorktreeId.isNotBlank() &&
            uiState.worktreeFiles[currentWorktreeId] == null
        ) {
            actions.onRefreshWorktreeFiles(resolvedHostId, currentWorktreeId, "")
        }
    }

    // Auto-surface CommitMergeSheet if linear merge conflicts appear
    LaunchedEffect(uiState.commitConflictFiles) {
        if (uiState.commitConflictFiles.isNotEmpty() && session != null && activeModal == ActiveSessionModal.NONE) {
            activeModal = ActiveSessionModal.COMMIT_MERGE
        }
    }

    val isRunning = session?.status == ProtocolConstants.SESSION_RUNNING
    val timelineItems = remember(timeline, session?.harness, sessionDiff, isRunning) {
        if (timeline == null || session == null) emptyList()
        else buildInterleavedTimelineItems(
            timeline = timeline,
            sessionHarness = session.harness,
            diff = sessionDiff,
            isSessionRunning = isRunning,
        )
    }

    // In-thread search matches (indices in timelineItems excluding SessionError shown in tray)
    val renderableTimelineItems = remember(timelineItems) {
        timelineItems.filterNot { it is TimelineDisplayItem.SessionErrorItem }
    }
    val searchMatchedIndices = remember(renderableTimelineItems, searchQuery) {
        val q = searchQuery.trim()
        if (q.isEmpty()) emptyList()
        else renderableTimelineItems.mapIndexedNotNull { idx, item ->
            if (timelineItemMatchesQuery(item, q)) idx else null
        }
    }
    val listState = rememberLazyListState()

    LaunchedEffect(searchMatchedIndices, searchMatchCursor) {
        if (searchMatchedIndices.isNotEmpty()) {
            val safeIdx = searchMatchCursor.coerceIn(0, searchMatchedIndices.lastIndex)
            if (safeIdx != searchMatchCursor) searchMatchCursor = safeIdx
            listState.animateScrollToItem(searchMatchedIndices[safeIdx])
        }
    }

    val totalAdditions = sessionDiff?.totalAdditions?.takeIf { it > 0 } ?: session?.additions ?: 0
    val totalDeletions = sessionDiff?.totalDeletions?.takeIf { it > 0 } ?: session?.deletions ?: 0
    val diffFilesCount = sessionDiff?.files?.size ?: 0
    val showCommitButton = session != null && (
        totalAdditions > 0 ||
            totalDeletions > 0 ||
            diffFilesCount > 0 ||
            uiState.commitConflictFiles.isNotEmpty() ||
            (liveBranch.isNotBlank() && liveBranch != targetMergeBranch)
        )

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(colors.background),
    ) {
        // Dual-Layer Compact Header
        ThreadDualLayerHeader(
            session = session,
            projectName = projectName,
            hostName = hostName,
            hostPhase = resolvedHostState?.phase.orEmpty(),
            liveBranch = liveBranch,
            sourceSnapshotBranch = sourceSnapshotBranch,
            overlapCount = sessionOverlaps.size,
            totalAdditions = totalAdditions,
            totalDeletions = totalDeletions,
            hasCommitConflicts = uiState.commitConflictFiles.isNotEmpty(),
            showBackButton = showBackButton,
            showCommitButton = showCommitButton,
            renamingActive = renamingActive,
            renameDraft = renameDraft,
            overflowExpanded = overflowExpanded,
            onBack = onBack,
            onStartRename = {
                if (session != null) {
                    renameDraft = session.title
                    renamingActive = true
                }
            },
            onRenameDraftChange = { renameDraft = it },
            onCommitRename = {
                val trimmed = renameDraft.trim()
                if (session != null && trimmed.isNotEmpty()) {
                    actions.onRenameSession(session.id, trimmed)
                }
                renamingActive = false
            },
            onCancelRename = { renamingActive = false },
            onOpenCommitSheet = {
                focusManager.clearFocus()
                activeModal = ActiveSessionModal.COMMIT_MERGE
            },
            onToggleSearch = {
                searchOpen = !searchOpen
                if (!searchOpen) {
                    searchQuery = ""
                    searchMatchCursor = 0
                }
            },
            onToggleOverflow = { overflowExpanded = it },
            onOpenHandoff = {
                overflowExpanded = false
                focusManager.clearFocus()
                actions.onClearHandoffPreview()
                activeModal = ActiveSessionModal.HANDOFF
            },
            onOpenPeers = {
                overflowExpanded = false
                focusManager.clearFocus()
                activeModal = ActiveSessionModal.PEERS
            },
            onOpenMemories = {
                overflowExpanded = false
                focusManager.clearFocus()
                activeModal = ActiveSessionModal.MEMORIES
            },
            onOpenPty = {
                overflowExpanded = false
                if (session != null) {
                    actions.onOpenPty(
                        session.hostId,
                        session.worktreeId,
                        activeWorktree?.path.orEmpty(),
                        80,
                        24,
                    )
                }
            },
            onToggleArchive = {
                overflowExpanded = false
                if (session != null) {
                    actions.onArchiveSession(session.id, !session.archived)
                }
            },
        )

        // Inline Timeline Search Bar
        AnimatedVisibility(
            visible = searchOpen && session != null,
            enter = expandVertically(tween(effectiveDuration(MicroMs, reducedMotion))) +
                fadeIn(tween(effectiveDuration(MicroMs, reducedMotion))),
            exit = shrinkVertically(tween(effectiveDuration(MicroMs, reducedMotion))) +
                fadeOut(tween(effectiveDuration(MicroMs, reducedMotion))),
        ) {
            ThreadSearchStrip(
                query = searchQuery,
                matchCount = searchMatchedIndices.size,
                activeMatchIndex = searchMatchCursor,
                onQueryChanged = {
                    searchQuery = it
                    searchMatchCursor = 0
                    if (activePane != ThreadPane.CHAT) activePane = ThreadPane.CHAT
                },
                onPrevMatch = {
                    if (searchMatchedIndices.isNotEmpty()) {
                        searchMatchCursor = (searchMatchCursor - 1 + searchMatchedIndices.size) % searchMatchedIndices.size
                    }
                },
                onNextMatch = {
                    if (searchMatchedIndices.isNotEmpty()) {
                        searchMatchCursor = (searchMatchCursor + 1) % searchMatchedIndices.size
                    }
                },
                onClose = {
                    searchOpen = false
                    searchQuery = ""
                    searchMatchCursor = 0
                },
            )
        }

        // 4-Segment View Bar: [Chat] [Diff (+A -D)] [Files (N)] [Plan (done/total)]
        if (showReviewTabs && session != null) {
            val planDone = planSteps.count { it.status == ProtocolConstants.PLAN_DONE }
            ThreadFourSegmentBar(
                activePane = activePane,
                additions = totalAdditions,
                deletions = totalDeletions,
                filesCount = diffFilesCount,
                planDone = planDone,
                planTotal = planSteps.size,
                onSelectPane = { activePane = it },
            )
        }

        // Main Workspace Content (Fade AnimatedContent — strictly NO outer HorizontalPager!)
        if (session != null) {
            val sid = session.id
            val fadeSpec = tween<Float>(durationMillis = effectiveDuration(MicroMs, reducedMotion))
            AnimatedContent(
                targetState = if (showReviewTabs) activePane else ThreadPane.CHAT,
                transitionSpec = { fadeIn(fadeSpec) togetherWith fadeOut(fadeSpec) },
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
                label = "thread_pane_switch",
            ) { pane ->
                when (pane) {
                    ThreadPane.CHAT -> {
                        val expandedThoughts = remember(sid) { mutableStateMapOf<String, Boolean>() }
                        val expandedTools = remember(sid) { mutableStateMapOf<String, Boolean>() }

                        Column(modifier = Modifier.fillMaxSize()) {
                            LazyColumn(
                                state = listState,
                                modifier = Modifier
                                    .weight(1f)
                                    .fillMaxWidth(),
                                contentPadding = PaddingValues(horizontal = Space4, vertical = Space3),
                                verticalArrangement = Arrangement.spacedBy(Space2),
                            ) {
                                if (renderableTimelineItems.isEmpty() && timeline?.queuedTurns.orEmpty().isEmpty()) {
                                    item(key = "empty-timeline") {
                                        SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                                            Text(
                                                text = skeinString(SkeinStr.timeline_empty),
                                                color = colors.textMuted,
                                                style = MaterialTheme.typography.bodyMedium,
                                            )
                                        }
                                    }
                                }

                                items(renderableTimelineItems, key = { it.key }) { item ->
                                    when (item) {
                                        is TimelineDisplayItem.UserTurnItem -> {
                                            UserTurnBubbleCard(
                                                message = item.message,
                                                searchQuery = searchQuery,
                                            )
                                        }

                                        is TimelineDisplayItem.AssistantTurnBlock -> {
                                            val thoughtKey = item.key
                                            val thoughtExpanded = expandedThoughts[thoughtKey] ?: false
                                            val toolsExpanded = expandedTools[thoughtKey] ?: false
                                            AssistantTurnCard(
                                                block = item,
                                                thoughtExpanded = thoughtExpanded,
                                                toolsExpanded = toolsExpanded,
                                                searchQuery = searchQuery,
                                                onToggleThought = { expandedThoughts[thoughtKey] = !thoughtExpanded },
                                                onToggleTools = { expandedTools[thoughtKey] = !toolsExpanded },
                                                onOpenDiff = { activePane = ThreadPane.DIFF },
                                            )
                                        }

                                        is TimelineDisplayItem.SystemMessageItem -> {
                                            SystemTurnCard(message = item.message)
                                        }

                                        is TimelineDisplayItem.PeerMessageItem -> {
                                            PeerCard(
                                                message = item.peerMessage,
                                                currentSessionId = sid,
                                                sessions = uiState.sessions,
                                                peerPresences = uiState.peerPresences,
                                                onJumpToSession = { targetSid -> actions.onOpenThread(targetSid) },
                                                searchQuery = searchQuery,
                                            )
                                        }

                                        is TimelineDisplayItem.OptimisticTurnItem -> {
                                            OptimisticBubbleCard(
                                                message = item.optimistic,
                                                onRetry = { actions.onRetryOptimistic(item.optimistic.clientMsgId) },
                                                onDismiss = { actions.onDismissOptimistic(item.optimistic.clientMsgId) },
                                            )
                                        }

                                        is TimelineDisplayItem.SessionErrorItem -> {
                                            SessionErrorTrayCard(payload = item.payload)
                                        }
                                    }
                                }
                            }

                            // Telescoping Trays + Floating 4-Verb Composer Dock
                            val rawTrigger = remember(composerText) { detectAutocompleteTrigger(composerText) }
                            val activeTrigger = if (dismissedAutocompleteText == composerText) {
                                rawTrigger.copy(kind = AutocompleteKind.NONE)
                            } else {
                                rawTrigger
                            }
                            val modifiedFileSet = remember(sessionDiff) {
                                sessionDiff?.files?.map { it.path }?.toSet().orEmpty()
                            }
                            val effectiveWorktreeFiles = uiState.worktreeFiles[currentWorktreeId].orEmpty()
                            val effectiveCommands = uiState.sessionCommands[sid].orEmpty()

                            val isPlanMode = session.accessMode == ProtocolConstants.ACCESS_PLAN
                            val effectiveBaseAccess = if (isPlanMode) {
                                uiState.nonPlanAccessModeBySession[sid]
                                    ?.takeIf { it.isNotBlank() && it != ProtocolConstants.ACCESS_PLAN }
                                    ?: uiState.defaultAccessMode.takeIf { it != ProtocolConstants.ACCESS_PLAN }
                                    ?: ProtocolConstants.ACCESS_ASK
                            } else {
                                session.accessMode.ifBlank { ProtocolConstants.ACCESS_ASK }
                            }

                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .navigationBarsPadding()
                                    .imePadding()
                                    .padding(top = Space1, bottom = Space2),
                                verticalArrangement = Arrangement.spacedBy(SpaceTight),
                            ) {
                                TelescopingTraysStack(
                                    planSteps = planSteps,
                                    queuedTurns = timeline?.queuedTurns.orEmpty(),
                                    lastError = timeline?.lastError,
                                    pendingApproval = pendingApproval,
                                    approvalBoundary = approvalBoundary,
                                    isHostSyncing = isHostSyncing,
                                    syncProgressLabel = uiState.syncProgressLabelArg,
                                    syncProgress = syncProgress,
                                    canSteer = session.capabilities.canSteer,
                                    isRunning = isRunning,
                                    onOpenPlanTab = { activePane = ThreadPane.PLAN },
                                    onPromoteQueuedTurn = { qid -> actions.onPromoteQueuedTurn(sid, qid) },
                                    onDequeueTurn = { qid -> actions.onDequeueTurn(sid, qid) },
                                    onApproveOnce = { req ->
                                        actions.onRespondApproval(req, ProtocolConstants.DECISION_APPROVE_ONCE)
                                    },
                                    onApproveSession = { req ->
                                        actions.onRespondApproval(req, ProtocolConstants.DECISION_APPROVE_SESSION)
                                    },
                                    onDenyApproval = { req ->
                                        actions.onRespondApproval(req, ProtocolConstants.DECISION_DENY)
                                    },
                                )

                                ComposerAutocompleteTray(
                                    trigger = activeTrigger,
                                    worktreeFiles = effectiveWorktreeFiles,
                                    modifiedFiles = modifiedFileSet,
                                    commands = effectiveCommands,
                                    onSelectFile = { filePath ->
                                        if (composerAttachments.none { it.path == filePath }) {
                                            composerAttachments.add(ContextAttachment(kind = "file", path = filePath))
                                        }
                                        val before = composerText.substring(0, activeTrigger.tokenStart)
                                        composerText = before
                                        dismissedAutocompleteText = null
                                    },
                                    onSelectCommand = { cmd ->
                                        composerText = "/${cmd.name} "
                                        dismissedAutocompleteText = null
                                    },
                                    onDismiss = { dismissedAutocompleteText = composerText },
                                )

                                ExplicitFourVerbComposer(
                                    text = composerText,
                                    attachments = composerAttachments,
                                    isRunning = isRunning,
                                    canSteer = session.capabilities.canSteer,
                                    supportsCancel = session.capabilities.supportsCancel,
                                    isSubmittingDraft = false,
                                    isDraftMode = false,
                                    baseAccessMode = effectiveBaseAccess,
                                    isPlanMode = isPlanMode,
                                    branchLabel = liveBranch.ifBlank { targetMergeBranch },
                                    isNewWorktreeDraft = false,
                                    harness = session.harness,
                                    modelLabel = session.model,
                                    effort = session.reasoningEffort,
                                    onTextChanged = {
                                        composerText = it
                                        dismissedAutocompleteText = null
                                    },
                                    onRemoveAttachment = { att -> composerAttachments.remove(att) },
                                    onInsertAtMention = {
                                        if (resolvedHostId.isNotBlank() && currentWorktreeId.isNotBlank()) {
                                            actions.onRefreshWorktreeFiles(resolvedHostId, currentWorktreeId, "")
                                        }
                                        composerText = if (composerText.isEmpty() || composerText.last().isWhitespace()) {
                                            "$composerText@"
                                        } else {
                                            "$composerText @"
                                        }
                                        dismissedAutocompleteText = null
                                    },
                                    onInsertSlashCommand = {
                                        actions.onRefreshSessionCommands(sid)
                                        if (!composerText.startsWith("/")) {
                                            composerText = "/$composerText"
                                        }
                                        dismissedAutocompleteText = null
                                    },
                                    onSendOrSteer = {
                                        val trimmed = composerText.trim()
                                        if (trimmed.isNotEmpty()) {
                                            val atts = composerAttachments.toList()
                                            if (isRunning && !session.capabilities.canSteer) {
                                                // Automatic fallback to Queue when harness cannot steer
                                                actions.onQueueTurn(sid, trimmed, atts)
                                            } else {
                                                actions.onSubmitComposerMessage(sid, trimmed, atts)
                                            }
                                            composerText = ""
                                            composerAttachments.clear()
                                        }
                                    },
                                    onQueueTurn = {
                                        val trimmed = composerText.trim()
                                        if (trimmed.isNotEmpty()) {
                                            actions.onQueueTurn(sid, trimmed, composerAttachments.toList())
                                            composerText = ""
                                            composerAttachments.clear()
                                        }
                                    },
                                    onStopTurn = { actions.onCancelTurn(sid) },
                                    onOpenAccessSheet = {
                                        focusManager.clearFocus()
                                        activeSheet = ActiveComposerSheet.ACCESS_PLAN
                                    },
                                    onOpenWhereSheet = {
                                        focusManager.clearFocus()
                                        if (resolvedHostId.isNotBlank() && resolvedProjectId.isNotBlank()) {
                                            actions.onRefreshWorktrees(resolvedHostId, resolvedProjectId)
                                            actions.onRefreshBranches(resolvedHostId, resolvedProjectId)
                                        }
                                        activeSheet = ActiveComposerSheet.WHERE
                                    },
                                    onOpenModelSheet = {
                                        focusManager.clearFocus()
                                        activeSheet = ActiveComposerSheet.MODEL_EFFORT
                                    },
                                )
                            }
                        }
                    }

                    ThreadPane.DIFF -> {
                        DiffReviewPane(
                            sessionId = sid,
                            uiState = uiState,
                            actions = actions,
                            selectedFilePath = selectedDiffFile,
                            onSelectFilePath = { selectedDiffFile = it },
                        )
                    }

                    ThreadPane.FILES -> {
                        FilesTreePane(
                            sessionId = sid,
                            uiState = uiState,
                            actions = actions,
                            onOpenFileInDiff = { path ->
                                selectedDiffFile = path
                                activePane = ThreadPane.DIFF
                            },
                        )
                    }

                    ThreadPane.PLAN -> {
                        EditablePlanPane(
                            sessionId = sid,
                            uiState = uiState,
                            actions = actions,
                        )
                    }
                }
            }
        } else {
            // Draft Project Mode (sessionId == null)
            DraftWorkspaceContent(
                draft = draft,
                projectName = projectName,
                hostName = hostName,
                branchLabel = liveBranch.ifBlank { targetMergeBranch },
                hasProjects = uiState.projects.isNotEmpty(),
                composerText = composerText,
                attachments = composerAttachments,
                worktreeFiles = uiState.worktreeFiles[currentWorktreeId].orEmpty(),
                dismissedAutocompleteText = dismissedAutocompleteText,
                onDismissAutocomplete = { dismissedAutocompleteText = composerText },
                onTextChanged = {
                    composerText = it
                    dismissedAutocompleteText = null
                    actions.onUpdateDraftSession { d -> d.copy(prompt = it) }
                },
                onAddAttachment = { filePath ->
                    if (composerAttachments.none { it.path == filePath }) {
                        val att = ContextAttachment(kind = "file", path = filePath)
                        composerAttachments.add(att)
                        actions.onUpdateDraftSession { d -> d.copy(attachments = composerAttachments.toList()) }
                    }
                },
                onRemoveAttachment = { att ->
                    composerAttachments.remove(att)
                    actions.onUpdateDraftSession { d -> d.copy(attachments = composerAttachments.toList()) }
                },
                onInsertAtMention = {
                    if (resolvedHostId.isNotBlank() && currentWorktreeId.isNotBlank()) {
                        actions.onRefreshWorktreeFiles(resolvedHostId, currentWorktreeId, "")
                    }
                    composerText = if (composerText.isEmpty() || composerText.last().isWhitespace()) {
                        "$composerText@"
                    } else {
                        "$composerText @"
                    }
                    dismissedAutocompleteText = null
                },
                onSubmitDraft = {
                    val trimmed = composerText.trim()
                    if (trimmed.isNotEmpty()) {
                        if (draft == null && resolvedProject != null) {
                            actions.onStartDraftSession(resolvedProject.hostId, resolvedProject.id, currentWorktreeId)
                        }
                        actions.onSubmitDraftSession(trimmed, composerAttachments.toList())
                        composerText = ""
                        composerAttachments.clear()
                    }
                },
                onOpenProjectModal = actions.onOpenProjectModal,
                onOpenAccessSheet = {
                    focusManager.clearFocus()
                    activeSheet = ActiveComposerSheet.ACCESS_PLAN
                },
                onOpenWhereSheet = {
                    focusManager.clearFocus()
                    if (resolvedHostId.isNotBlank() && resolvedProjectId.isNotBlank()) {
                        actions.onRefreshWorktrees(resolvedHostId, resolvedProjectId)
                        actions.onRefreshBranches(resolvedHostId, resolvedProjectId)
                    }
                    activeSheet = ActiveComposerSheet.WHERE
                },
                onOpenModelSheet = {
                    focusManager.clearFocus()
                    activeSheet = ActiveComposerSheet.MODEL_EFFORT
                },
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
            )
        }
    }

    // -------------------------------------------------------------------------
    // BottomSheets (Zero-Bounce Opaque Modals)
    // -------------------------------------------------------------------------

    when (activeSheet) {
        ActiveComposerSheet.ACCESS_PLAN -> {
            val currentMode = session?.accessMode ?: draft?.accessMode ?: uiState.defaultAccessMode
            val isPlan = currentMode == ProtocolConstants.ACCESS_PLAN
            val baseMode = if (isPlan) {
                if (session != null) {
                    uiState.nonPlanAccessModeBySession[session.id]
                        ?.takeIf { it.isNotBlank() && it != ProtocolConstants.ACCESS_PLAN }
                        ?: uiState.defaultAccessMode.takeIf { it != ProtocolConstants.ACCESS_PLAN }
                        ?: ProtocolConstants.ACCESS_ASK
                } else {
                    draft?.nonPlanAccessMode?.takeIf { it.isNotBlank() && it != ProtocolConstants.ACCESS_PLAN }
                        ?: ProtocolConstants.ACCESS_ASK
                }
            } else {
                currentMode.ifBlank { ProtocolConstants.ACCESS_ASK }
            }

            AccessAndPlanSheet(
                effectiveBaseMode = baseMode,
                isPlanMode = isPlan,
                onSelectBaseMode = { mode ->
                    if (session != null) {
                        actions.onSetSessionAccessMode(session.id, mode)
                    } else {
                        actions.onUpdateDraftSession { d ->
                            d.copy(accessMode = mode, nonPlanAccessMode = mode)
                        }
                    }
                },
                onTogglePlanMode = {
                    if (session != null) {
                        actions.onTogglePlanMode(session.id)
                    } else {
                        actions.onToggleDraftPlanMode()
                    }
                },
                onDismiss = { activeSheet = ActiveComposerSheet.NONE },
            )
        }

        ActiveComposerSheet.WHERE -> {
            WhereWorktreeSheet(
                hostName = hostName,
                projectName = projectName,
                currentWorktreeId = currentWorktreeId,
                isDraftCreateWorktree = isDraftMode && (draft?.createWorktree == true),
                worktrees = projectWorktrees,
                branches = projectBranches,
                sessionsInProject = projectSessions,
                onSelectWorktree = { wt ->
                    if (session != null) {
                        actions.onMoveSessionWorktree(session.id, wt.id, "", "", false)
                    } else {
                        actions.onUpdateDraftSession { d ->
                            d.copy(
                                worktreeId = wt.id,
                                branch = wt.branch.ifBlank { wt.name },
                                createWorktree = false,
                            )
                        }
                    }
                },
                onCreateFromBranch = { branchName ->
                    if (session != null) {
                        actions.onMoveSessionWorktree(session.id, "", branchName, branchName, true)
                    } else {
                        actions.onUpdateDraftSession { d ->
                            d.copy(
                                worktreeId = "",
                                branch = branchName,
                                baseBranch = branchName,
                                createWorktree = true,
                            )
                        }
                    }
                },
                onCreateIsolatedWorktree = { namedBranch ->
                    val base = resolvedProject?.defaultBranch.orEmpty().ifBlank { "main" }
                    if (session != null) {
                        actions.onMoveSessionWorktree(session.id, "", namedBranch, base, true)
                    } else {
                        actions.onUpdateDraftSession { d ->
                            d.copy(
                                worktreeId = "",
                                branch = namedBranch,
                                baseBranch = base,
                                createWorktree = true,
                            )
                        }
                    }
                },
                onRefresh = {
                    if (resolvedHostId.isNotBlank() && resolvedProjectId.isNotBlank()) {
                        actions.onRefreshWorktrees(resolvedHostId, resolvedProjectId)
                        actions.onRefreshBranches(resolvedHostId, resolvedProjectId)
                    }
                },
                onDismiss = { activeSheet = ActiveComposerSheet.NONE },
            )
        }

        ActiveComposerSheet.MODEL_EFFORT -> {
            val curHarness = session?.harness ?: draft?.harness ?: uiState.defaultHarness
            val curModel = session?.model ?: draft?.model.orEmpty()
            val curEffort = session?.reasoningEffort ?: draft?.reasoningEffort.orEmpty()

            ModelEffortHarnessSheet(
                harnesses = resolvedHostState?.harnesses.orEmpty(),
                currentHarness = curHarness,
                currentModelId = curModel,
                currentEffort = curEffort,
                starredModels = uiState.starredModels,
                onSelectModel = { targetHarness, modelId, effort ->
                    if (session != null) {
                        if (targetHarness.equals(session.harness, ignoreCase = true)) {
                            actions.onSetSessionModel(session.id, modelId, effort)
                        } else {
                            actions.onSetSessionHarness(session.id, targetHarness, modelId, effort)
                        }
                    } else {
                        actions.onUpdateDraftSession { d ->
                            d.copy(
                                harness = targetHarness,
                                model = modelId,
                                reasoningEffort = effort,
                            )
                        }
                    }
                },
                onSelectEffort = { effort ->
                    if (session != null) {
                        actions.onSetSessionModel(session.id, session.model, effort)
                    } else {
                        actions.onUpdateDraftSession { d -> d.copy(reasoningEffort = effort) }
                    }
                },
                onToggleStarredModel = actions.onToggleStarredModel,
                onRefreshModels = { h ->
                    if (resolvedHostId.isNotBlank()) {
                        actions.onRefreshHarnessModels(resolvedHostId, h, true)
                    }
                },
                onDismiss = { activeSheet = ActiveComposerSheet.NONE },
            )
        }

        ActiveComposerSheet.NONE -> Unit
    }

    // -------------------------------------------------------------------------
    // Session Overflow & Commit/Merge Modals
    // -------------------------------------------------------------------------

    if (session != null) {
        when (activeModal) {
            ActiveSessionModal.COMMIT_MERGE -> {
                CommitMergeSheet(
                    session = session,
                    projectName = projectName,
                    sourceBranch = liveBranch,
                    targetBranch = targetMergeBranch,
                    conflictFiles = uiState.commitConflictFiles,
                    isSyncing = isHostSyncing,
                    onMerge = { strategy, commitMsg ->
                        actions.onMergeWorktree(
                            session.hostId,
                            session.projectId,
                            session.worktreeId,
                            liveBranch,
                            targetMergeBranch,
                            strategy,
                            commitMsg,
                        )
                    },
                    onAskAgentToResolveConflicts = { conflicts ->
                        actions.onAskAgentToResolveConflicts(session.id, conflicts)
                    },
                    onClearConflicts = actions.onClearCommitConflicts,
                    onDismiss = { activeModal = ActiveSessionModal.NONE },
                )
            }

            ActiveSessionModal.HANDOFF -> {
                HandoffPreviewSheet(
                    session = session,
                    harnesses = resolvedHostState?.harnesses.orEmpty(),
                    preview = uiState.handoffPreview,
                    onRequestPreview = { target -> actions.onPreviewSessionHandoff(session.id, target) },
                    onSwitchHarness = { target, modelId, effort ->
                        actions.onSetSessionHarness(session.id, target, modelId, effort)
                    },
                    onDismiss = {
                        actions.onClearHandoffPreview()
                        activeModal = ActiveSessionModal.NONE
                    },
                )
            }

            ActiveSessionModal.PEERS -> {
                PeerPresenceSheet(
                    session = session,
                    sessions = uiState.sessions,
                    peerPresences = uiState.peerPresences,
                    peerOverlaps = sessionOverlaps,
                    peerMessages = timeline?.peerMessages.orEmpty(),
                    onRefresh = {
                        if (session.hostId.isNotBlank() && session.projectId.isNotBlank()) {
                            actions.onRefreshPeers(session.hostId, session.projectId)
                            actions.onRefreshPeerMessages(session.hostId, session.projectId, session.id, 50)
                        }
                    },
                    onJumpToSession = { targetSid -> actions.onOpenThread(targetSid) },
                    onDismiss = { activeModal = ActiveSessionModal.NONE },
                )
            }

            ActiveSessionModal.MEMORIES -> {
                MemoriesSheet(
                    session = session,
                    memories = uiState.memoriesByProject[session.projectId].orEmpty(),
                    onRefresh = { scope ->
                        if (session.hostId.isNotBlank() && session.projectId.isNotBlank()) {
                            actions.onRefreshMemories(session.hostId, session.projectId, session.id, scope)
                        }
                    },
                    onUpsertMemory = { scope, key, content, tags ->
                        if (session.hostId.isNotBlank() && session.projectId.isNotBlank()) {
                            actions.onUpsertMemory(
                                session.hostId,
                                session.projectId,
                                if (scope == "session") session.id else "",
                                scope,
                                key,
                                content,
                                tags,
                            )
                        }
                    },
                    onDismiss = { activeModal = ActiveSessionModal.NONE },
                )
            }

            ActiveSessionModal.NONE -> Unit
        }
    }
}

// -----------------------------------------------------------------------------
// Header, Search Strip & 4-Segment Bar
// -----------------------------------------------------------------------------

@Composable
private fun ThreadDualLayerHeader(
    session: Session?,
    projectName: String,
    hostName: String,
    hostPhase: String,
    liveBranch: String,
    sourceSnapshotBranch: String,
    overlapCount: Int,
    totalAdditions: Int,
    totalDeletions: Int,
    hasCommitConflicts: Boolean,
    showBackButton: Boolean,
    showCommitButton: Boolean,
    renamingActive: Boolean,
    renameDraft: String,
    overflowExpanded: Boolean,
    onBack: () -> Unit,
    onStartRename: () -> Unit,
    onRenameDraftChange: (String) -> Unit,
    onCommitRename: () -> Unit,
    onCancelRename: () -> Unit,
    onOpenCommitSheet: () -> Unit,
    onToggleSearch: () -> Unit,
    onToggleOverflow: (Boolean) -> Unit,
    onOpenHandoff: () -> Unit,
    onOpenPeers: () -> Unit,
    onOpenMemories: () -> Unit,
    onOpenPty: () -> Unit,
    onToggleArchive: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .background(colors.headerBg),
    ) {
        // Row 1: Navigation + Inline Rename Title + Commit + Search + Overflow
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .statusBarsPadding()
                .heightIn(min = 52.dp)
                .padding(
                    start = if (showBackButton) Space1 else Space4,
                    end = Space2,
                    top = Space1,
                    bottom = SpaceHair,
                ),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(Space1),
        ) {
            if (showBackButton) {
                IconButton(
                    onClick = onBack,
                    modifier = Modifier.size(44.dp),
                ) {
                    Icon(
                        imageVector = Icons.AutoMirrored.Outlined.ArrowBack,
                        contentDescription = skeinString(SkeinStr.nav_back),
                        tint = colors.text,
                    )
                }
            }

            if (session != null && renamingActive) {
                Surface(
                    modifier = Modifier.weight(1f),
                    shape = RoundedCornerShape(RadiusMD),
                    color = colors.surfaceInset,
                    border = BorderStroke(1.dp, tokens.activeBorder),
                ) {
                    BasicTextField(
                        value = renameDraft,
                        onValueChange = onRenameDraftChange,
                        singleLine = true,
                        textStyle = MaterialTheme.typography.titleSmall.copy(color = colors.text),
                        cursorBrush = SolidColor(colors.accent),
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = Space2, vertical = Space2),
                    )
                }
                IconButton(
                    onClick = onCommitRename,
                    modifier = Modifier.size(40.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Check,
                        contentDescription = skeinString(SkeinStr.thread_rename_save),
                        tint = tokens.statusDone,
                    )
                }
                IconButton(
                    onClick = onCancelRename,
                    modifier = Modifier.size(40.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Close,
                        contentDescription = skeinString(SkeinStr.common_cancel),
                        tint = colors.textMuted,
                    )
                }
            } else {
                val titleText = session?.title?.ifBlank { session.id }
                    ?: skeinString(SkeinStr.draft_thread_title)
                Text(
                    text = titleText,
                    color = colors.text,
                    style = MaterialTheme.typography.titleMedium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier
                        .weight(1f)
                        .clip(RoundedCornerShape(RadiusSM))
                        .then(
                            if (session != null) {
                                Modifier.clickable(role = Role.Button, onClick = onStartRename)
                            } else {
                                Modifier
                            },
                        )
                        .padding(horizontal = Space1, vertical = Space1),
                )

                if (showCommitButton) {
                    Surface(
                        onClick = onOpenCommitSheet,
                        shape = RoundedCornerShape(RadiusPill),
                        color = if (hasCommitConflicts) {
                            lerp(colors.surfaceInset, tokens.statusFailed, 0.16f)
                        } else {
                            colors.surfaceInset
                        },
                        border = BorderStroke(
                            1.dp,
                            if (hasCommitConflicts) tokens.statusFailed else tokens.hairlineBorder,
                        ),
                    ) {
                        Row(
                            modifier = Modifier
                                .defaultMinSize(minHeight = 36.dp)
                                .padding(horizontal = Space2, vertical = Space1),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                        ) {
                            Text(
                                text = skeinString(SkeinStr.thread_action_commit),
                                color = if (hasCommitConflicts) tokens.statusFailed else colors.text,
                                style = MaterialTheme.typography.labelMedium,
                                fontWeight = FontWeight.Medium,
                                maxLines = 1,
                                softWrap = false,
                            )
                            if (totalAdditions > 0 || totalDeletions > 0) {
                                DiffStatsText(additions = totalAdditions, deletions = totalDeletions)
                            }
                        }
                    }
                }

                if (session != null) {
                    IconButton(
                        onClick = onToggleSearch,
                        modifier = Modifier.size(40.dp),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.Search,
                            contentDescription = skeinString(SkeinStr.thread_action_search),
                            tint = colors.textMuted,
                            modifier = Modifier.size(20.dp),
                        )
                    }

                    Box {
                        IconButton(
                            onClick = { onToggleOverflow(true) },
                            modifier = Modifier.size(40.dp),
                        ) {
                            Icon(
                                imageVector = Icons.Outlined.MoreVert,
                                contentDescription = skeinString(SkeinStr.thread_action_more),
                                tint = colors.textMuted,
                                modifier = Modifier.size(20.dp),
                            )
                        }
                        DropdownMenu(
                            expanded = overflowExpanded,
                            onDismissRequest = { onToggleOverflow(false) },
                            containerColor = tokens.popoverBg,
                        ) {
                            DropdownMenuItem(
                                text = {
                                    Text(
                                        text = skeinString(SkeinStr.thread_action_rename),
                                        color = colors.text,
                                    )
                                },
                                leadingIcon = {
                                    Icon(Icons.Outlined.Edit, contentDescription = null, tint = colors.textMuted)
                                },
                                onClick = {
                                    onToggleOverflow(false)
                                    onStartRename()
                                },
                            )
                            DropdownMenuItem(
                                text = {
                                    Text(
                                        text = skeinString(SkeinStr.thread_action_handoff),
                                        color = colors.text,
                                    )
                                },
                                leadingIcon = {
                                    Icon(Icons.Outlined.SwapHoriz, contentDescription = null, tint = colors.textMuted)
                                },
                                onClick = onOpenHandoff,
                            )
                            DropdownMenuItem(
                                text = {
                                    Text(
                                        text = skeinString(SkeinStr.settings_peer_section),
                                        color = colors.text,
                                    )
                                },
                                leadingIcon = {
                                    Icon(Icons.Outlined.Groups, contentDescription = null, tint = colors.textMuted)
                                },
                                onClick = onOpenPeers,
                            )
                            DropdownMenuItem(
                                text = {
                                    Text(
                                        text = skeinString(SkeinStr.thread_action_memories),
                                        color = colors.text,
                                    )
                                },
                                leadingIcon = {
                                    Icon(Icons.Outlined.Memory, contentDescription = null, tint = colors.textMuted)
                                },
                                onClick = onOpenMemories,
                            )
                            DropdownMenuItem(
                                text = {
                                    Text(
                                        text = skeinString(SkeinStr.thread_action_terminal),
                                        color = colors.text,
                                    )
                                },
                                leadingIcon = {
                                    Icon(Icons.Outlined.Terminal, contentDescription = null, tint = colors.textMuted)
                                },
                                onClick = onOpenPty,
                            )
                            DropdownMenuItem(
                                text = {
                                    Text(
                                        text = skeinString(
                                            if (session.archived) {
                                                SkeinStr.thread_action_unarchive
                                            } else {
                                                SkeinStr.thread_action_archive
                                            },
                                        ),
                                        color = colors.text,
                                    )
                                },
                                leadingIcon = {
                                    Icon(
                                        imageVector = if (session.archived) {
                                            Icons.Outlined.Unarchive
                                        } else {
                                            Icons.Outlined.Archive
                                        },
                                        contentDescription = null,
                                        tint = colors.textMuted,
                                    )
                                },
                                onClick = onToggleArchive,
                            )
                        }
                    }
                }
            }
        }

        // Row 2: Compact Horizontal Capsule Strip (Project, HostCapsule, Branch/Drift, PeerOverlap)
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .horizontalScroll(rememberScrollState())
                .padding(horizontal = Space4, vertical = SpaceTight),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(SpaceTight),
        ) {
            if (projectName.isNotBlank()) {
                ProjectIdentityBadge(name = projectName)
            }
            if (hostName.isNotBlank()) {
                val hostTint = when (hostPhase) {
                    ProtocolConstants.PHASE_LIVE -> tokens.statusDone
                    ProtocolConstants.PHASE_SYNCING_SEQ -> tokens.statusApproval
                    ProtocolConstants.PHASE_DISCONNECTED -> colors.textMuted
                    else -> colors.accent
                }
                SkeinPill(
                    label = hostName,
                    accentColor = hostTint,
                    monospace = true,
                )
            }

            // Branch capsule with drift alert when live branch != sourceContext.branch
            val hasBranchDrift = sourceSnapshotBranch.isNotBlank() &&
                liveBranch.isNotBlank() &&
                sourceSnapshotBranch != liveBranch
            if (hasBranchDrift) {
                SkeinPill(
                    label = "⎇ $sourceSnapshotBranch → $liveBranch",
                    accentColor = tokens.statusApproval,
                    monospace = true,
                )
            } else if (liveBranch.isNotBlank()) {
                SkeinPill(
                    label = "⎇ $liveBranch",
                    accentColor = colors.textMuted,
                    monospace = true,
                )
            }

            if (overlapCount > 0) {
                SkeinPill(
                    label = skeinString(SkeinStr.sidebar_overlap_badge, overlapCount),
                    accentColor = tokens.statusApproval,
                    modifier = Modifier
                        .clip(RoundedCornerShape(RadiusPill))
                        .clickable(role = Role.Button, onClick = onOpenPeers),
                )
            }
        }

        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(1.dp)
                .background(tokens.hairlineBorder),
        )
    }
}

@Composable
private fun ThreadSearchStrip(
    query: String,
    matchCount: Int,
    activeMatchIndex: Int,
    onQueryChanged: (String) -> Unit,
    onPrevMatch: () -> Unit,
    onNextMatch: () -> Unit,
    onClose: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        modifier = Modifier.fillMaxWidth(),
        color = tokens.trayBg,
    ) {
        Column {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = Space3, vertical = SpaceTight),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(Space1),
            ) {
                Icon(
                    imageVector = Icons.Outlined.Search,
                    contentDescription = null,
                    tint = colors.textMuted,
                    modifier = Modifier.size(16.dp),
                )
                Box(
                    modifier = Modifier.weight(1f),
                    contentAlignment = Alignment.CenterStart,
                ) {
                    if (query.isEmpty()) {
                        Text(
                            text = skeinString(SkeinStr.thread_search_placeholder),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodySmall,
                        )
                    }
                    BasicTextField(
                        value = query,
                        onValueChange = onQueryChanged,
                        singleLine = true,
                        textStyle = MaterialTheme.typography.bodySmall.copy(color = colors.text),
                        cursorBrush = SolidColor(colors.accent),
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
                if (query.isNotBlank()) {
                    if (matchCount > 0) {
                        SkeinPill(
                            label = skeinString(
                                SkeinStr.thread_search_matches,
                                (activeMatchIndex + 1).coerceIn(1, matchCount),
                                matchCount,
                            ),
                            accentColor = colors.accent,
                            monospace = true,
                        )
                    } else {
                        Text(
                            text = skeinString(SkeinStr.thread_search_no_match),
                            color = tokens.statusFailed,
                            style = SkeinTypographyTokens.monoSmall,
                        )
                    }
                }
                IconButton(
                    onClick = onPrevMatch,
                    enabled = matchCount > 0,
                    modifier = Modifier.size(36.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.KeyboardArrowUp,
                        contentDescription = skeinString(SkeinStr.thread_search_prev),
                        tint = if (matchCount > 0) colors.text else colors.textMuted,
                        modifier = Modifier.size(18.dp),
                    )
                }
                IconButton(
                    onClick = onNextMatch,
                    enabled = matchCount > 0,
                    modifier = Modifier.size(36.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.KeyboardArrowDown,
                        contentDescription = skeinString(SkeinStr.thread_search_next),
                        tint = if (matchCount > 0) colors.text else colors.textMuted,
                        modifier = Modifier.size(18.dp),
                    )
                }
                IconButton(
                    onClick = onClose,
                    modifier = Modifier.size(36.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Close,
                        contentDescription = skeinString(SkeinStr.common_close),
                        tint = colors.textMuted,
                        modifier = Modifier.size(16.dp),
                    )
                }
            }
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(1.dp)
                    .background(tokens.hairlineBorder),
            )
        }
    }
}

@Composable
private fun ThreadFourSegmentBar(
    activePane: ThreadPane,
    additions: Int,
    deletions: Int,
    filesCount: Int,
    planDone: Int,
    planTotal: Int,
    onSelectPane: (ThreadPane) -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .background(colors.headerBg),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = Space3, vertical = SpaceTight),
            horizontalArrangement = Arrangement.spacedBy(Space1),
        ) {
            SegmentTabButton(
                label = skeinString(SkeinStr.thread_tab_chat),
                badge = null,
                selected = activePane == ThreadPane.CHAT,
                onClick = { onSelectPane(ThreadPane.CHAT) },
                modifier = Modifier.weight(1f),
            )
            SegmentTabButton(
                label = skeinString(SkeinStr.thread_tab_diff),
                badge = if (additions > 0 || deletions > 0) "+$additions/-$deletions" else null,
                selected = activePane == ThreadPane.DIFF,
                onClick = { onSelectPane(ThreadPane.DIFF) },
                modifier = Modifier.weight(1f),
            )
            SegmentTabButton(
                label = skeinString(SkeinStr.thread_tab_files),
                badge = if (filesCount > 0) "$filesCount" else null,
                selected = activePane == ThreadPane.FILES,
                onClick = { onSelectPane(ThreadPane.FILES) },
                modifier = Modifier.weight(1f),
            )
            SegmentTabButton(
                label = skeinString(SkeinStr.thread_tab_plan),
                badge = if (planTotal > 0) "$planDone/$planTotal" else null,
                selected = activePane == ThreadPane.PLAN,
                onClick = { onSelectPane(ThreadPane.PLAN) },
                modifier = Modifier.weight(1f),
            )
        }
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(1.dp)
                .background(tokens.hairlineBorder),
        )
    }
}

@Composable
private fun SegmentTabButton(
    label: String,
    badge: String?,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        modifier = modifier
            .defaultMinSize(minHeight = 40.dp)
            .clip(RoundedCornerShape(RadiusMD))
            .clickable(role = Role.Tab, onClick = onClick),
        shape = RoundedCornerShape(RadiusMD),
        color = if (selected) tokens.menuSelectedBg else Color.Transparent,
        border = BorderStroke(
            width = 1.dp,
            color = if (selected) tokens.activeBorder else tokens.hairlineBorder,
        ),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = Space1, vertical = Space1),
            horizontalArrangement = Arrangement.Center,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = label,
                color = if (selected) colors.text else colors.textMuted,
                style = MaterialTheme.typography.labelMedium,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                maxLines = 1,
                softWrap = false,
                overflow = TextOverflow.Ellipsis,
            )
            if (!badge.isNullOrBlank()) {
                Spacer(modifier = Modifier.width(SpaceHair))
                Text(
                    text = badge,
                    color = if (selected) colors.accent else colors.textMuted,
                    style = SkeinTypographyTokens.monoSmall,
                    maxLines = 1,
                    softWrap = false,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

// -----------------------------------------------------------------------------
// Timeline Item Cards
// -----------------------------------------------------------------------------

@Composable
private fun UserTurnBubbleCard(
    message: TimelineMessage,
    searchQuery: String,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val highlightBg = lerp(colors.composerBg, colors.accent, 0.28f)

    SkeinOutlinedCard(
        modifier = Modifier.fillMaxWidth(),
        containerColor = colors.composerBg,
        borderColor = colors.accent.copy(alpha = 0.45f),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(SpaceTight),
        ) {
            Text(
                text = skeinString(SkeinStr.timeline_role_user),
                color = colors.accent,
                style = SkeinTypographyTokens.monoSmall,
                fontWeight = FontWeight.SemiBold,
            )
            if (message.steered) {
                SkeinPill(
                    label = skeinString(SkeinStr.timeline_steered_badge),
                    accentColor = colors.statusSteer,
                )
            }
        }

        if (message.attachments.isNotEmpty() || message.annotations.isNotEmpty()) {
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                verticalArrangement = Arrangement.spacedBy(Space1),
            ) {
                message.attachments.forEach { att ->
                    val base = att.path.substringAfterLast('/').ifBlank { att.path }
                    val label = if (att.startLine > 0) "@$base:L${att.startLine}" else "@$base"
                    SkeinPill(label = label, accentColor = colors.accent, monospace = true)
                }
                message.annotations.forEach { ann ->
                    val base = ann.filePath.substringAfterLast('/').ifBlank { ann.filePath }
                    SkeinPill(label = "@$base:L${ann.line}", accentColor = tokens.statusPlan, monospace = true)
                }
            }
        }

        SelectionContainer {
            Text(
                text = if (searchQuery.isNotBlank()) {
                    buildSearchHighlightedText(
                        text = message.content,
                        query = searchQuery,
                        highlightBg = highlightBg,
                        highlightFg = colors.text,
                    )
                } else {
                    AnnotatedString(message.content)
                },
                color = colors.text,
                style = MaterialTheme.typography.bodyMedium,
            )
        }
    }
}

@Composable
private fun AssistantTurnCard(
    block: TimelineDisplayItem.AssistantTurnBlock,
    thoughtExpanded: Boolean,
    toolsExpanded: Boolean,
    searchQuery: String,
    onToggleThought: () -> Unit,
    onToggleTools: () -> Unit,
    onOpenDiff: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val clipboard = rememberPlatformClipboard()
    var copiedMsg by remember(block.key) { mutableStateOf(false) }

    LaunchedEffect(copiedMsg) {
        if (copiedMsg) {
            delay(1500L)
            copiedMsg = false
        }
    }

    val anyThoughtStreaming = block.thoughts.any { !it.completed }
    val showBraidedLoader = anyThoughtStreaming ||
        (block.isSyntheticPlaceholder && block.isStreaming && block.message == null)

    val totalThoughtMs = block.thoughts.sumOf { it.durationMs.coerceAtLeast(0L) }
    val thoughtLabel = when {
        anyThoughtStreaming -> skeinString(SkeinStr.timeline_thought_running)
        block.thoughts.isNotEmpty() -> {
            val sec = "${IsoTimeParser.formatOneDecimal((totalThoughtMs / 1000.0).coerceAtLeast(0.1))}s"
            skeinString(SkeinStr.timeline_thought_title, sec)
        }
        else -> ""
    }

    val totalToolCount = block.toolCalls.size + block.pinnedSubagents.size + block.regularWorkLogs.size

    SkeinOutlinedCard(
        modifier = Modifier.fillMaxWidth(),
        containerColor = tokens.cardBg,
        borderColor = tokens.hairlineBorder,
    ) {
        // 1. Per-turn Harness Provenance + 3-Bead Braided Thinking Meta Row
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 28.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(SpaceTight),
        ) {
            Box(
                modifier = Modifier.size(width = 18.dp, height = 14.dp),
                contentAlignment = Alignment.Center,
            ) {
                if (showBraidedLoader) {
                    BraidedThinkingIndicator(
                        color = colors.accent,
                        modifier = Modifier.size(width = 18.dp, height = 14.dp),
                    )
                } else {
                    Text(
                        text = harnessGlyph(block.harness),
                        color = colors.textMuted,
                        style = SkeinTypographyTokens.monoSmall,
                    )
                }
            }

            Text(
                text = harnessShortName(block.harness),
                color = colors.textMuted,
                style = SkeinTypographyTokens.monoSmall,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                softWrap = false,
            )

            if (thoughtLabel.isNotEmpty()) {
                Row(
                    modifier = Modifier
                        .clip(RoundedCornerShape(RadiusSM))
                        .clickable(role = Role.Button, onClick = onToggleThought)
                        .padding(horizontal = Space1, vertical = SpaceHair),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(Space1),
                ) {
                    Text(
                        text = "· $thoughtLabel ${if (thoughtExpanded) "⌄" else "›"}",
                        color = colors.textMuted,
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }

            Spacer(modifier = Modifier.weight(1f))

            if (block.isStreaming) {
                SkeinPill(
                    label = skeinString(SkeinStr.timeline_streaming_badge),
                    accentColor = tokens.statusWorking,
                )
            } else if (block.message != null && block.message.content.isNotBlank()) {
                IconButton(
                    onClick = {
                        val content = block.message.content
                        clipboard.copyText("message", content)
                        copiedMsg = true
                    },
                    modifier = Modifier.size(32.dp),
                ) {
                    Icon(
                        imageVector = if (copiedMsg) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                        contentDescription = skeinString(
                            if (copiedMsg) SkeinStr.common_copied else SkeinStr.common_copy,
                        ),
                        tint = if (copiedMsg) tokens.statusDone else colors.textMuted,
                        modifier = Modifier.size(14.dp),
                    )
                }
            }
        }

        // Expanded verbatim thoughts
        AnimatedVisibility(
            visible = thoughtExpanded && block.thoughts.any { it.content.isNotBlank() },
            enter = expandVertically(tween(effectiveDuration(ContentMs, reducedMotion))) +
                fadeIn(tween(effectiveDuration(ContentMs, reducedMotion))),
            exit = shrinkVertically(tween(effectiveDuration(ContentMs, reducedMotion))) +
                fadeOut(tween(effectiveDuration(ContentMs, reducedMotion))),
        ) {
            Surface(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(RadiusMD),
                color = colors.surfaceInset,
                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
            ) {
                SelectionContainer {
                    Text(
                        text = block.thoughts.mapNotNull { it.content.takeIf { c -> c.isNotBlank() } }
                            .joinToString("\n\n"),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodySmall,
                        modifier = Modifier.padding(Space2),
                    )
                }
            }
        }

        // 2. Tools & WorkLog Section (Subagents + Active Tools ALWAYS visible even when collapsed!)
        if (totalToolCount > 0) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = 36.dp)
                    .clip(RoundedCornerShape(RadiusMD))
                    .clickable(role = Role.Button, onClick = onToggleTools)
                    .padding(horizontal = Space1, vertical = Space1),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
            ) {
                Text(
                    text = skeinString(SkeinStr.thread_work_summary, totalToolCount),
                    color = colors.textMuted,
                    style = SkeinTypographyTokens.monoSmall,
                    fontWeight = FontWeight.Medium,
                    modifier = Modifier.weight(1f),
                )
                Icon(
                    imageVector = if (toolsExpanded) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore,
                    contentDescription = null,
                    tint = colors.textMuted,
                    modifier = Modifier.size(16.dp),
                )
            }

            // Pinned Subagent chips remain visible even when regular tool group is folded
            if (block.pinnedSubagents.isNotEmpty()) {
                FlowRow(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                    verticalArrangement = Arrangement.spacedBy(Space1),
                ) {
                    block.pinnedSubagents.forEach { sa ->
                        Surface(
                            shape = RoundedCornerShape(RadiusPill),
                            color = lerp(colors.surfaceInset, tokens.statusPlan, 0.14f),
                            border = BorderStroke(0.5.dp, tokens.statusPlan.copy(alpha = 0.45f)),
                        ) {
                            Text(
                                text = "${skeinString(SkeinStr.thread_subagent_badge)} · ${sa.title}",
                                color = tokens.statusPlan,
                                style = SkeinTypographyTokens.monoSmall,
                                fontWeight = FontWeight.Medium,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.padding(horizontal = Space2, vertical = Space1),
                            )
                        }
                    }
                }
            }

            // Active running/pending tool calls remain visible live when folded
            if (!toolsExpanded && block.activeToolCalls.isNotEmpty()) {
                Column(verticalArrangement = Arrangement.spacedBy(Space1)) {
                    block.activeToolCalls.forEach { tc ->
                        ToolCallItemRow(toolCall = tc)
                    }
                }
            }

            // Expanded full WorkLog + ToolCalls details
            AnimatedVisibility(
                visible = toolsExpanded,
                enter = expandVertically(tween(effectiveDuration(ContentMs, reducedMotion))) +
                    fadeIn(tween(effectiveDuration(ContentMs, reducedMotion))),
                exit = shrinkVertically(tween(effectiveDuration(ContentMs, reducedMotion))) +
                    fadeOut(tween(effectiveDuration(ContentMs, reducedMotion))),
            ) {
                Column(
                    modifier = Modifier.fillMaxWidth(),
                    verticalArrangement = Arrangement.spacedBy(Space1),
                ) {
                    block.regularWorkLogs.forEach { wl ->
                        Surface(
                            modifier = Modifier.fillMaxWidth(),
                            shape = RoundedCornerShape(RadiusSM),
                            color = colors.surfaceInset,
                            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                        ) {
                            Column(
                                modifier = Modifier.padding(Space2),
                                verticalArrangement = Arrangement.spacedBy(SpaceHair),
                            ) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(Space2),
                                ) {
                                    Text(
                                        text = wl.title,
                                        color = colors.text,
                                        style = MaterialTheme.typography.bodySmall,
                                        fontWeight = FontWeight.Medium,
                                        maxLines = 2,
                                        overflow = TextOverflow.Ellipsis,
                                        modifier = Modifier.weight(1f),
                                    )
                                    if (wl.additions > 0 || wl.deletions > 0) {
                                        DiffStatsText(additions = wl.additions, deletions = wl.deletions)
                                    }
                                }
                                if (wl.filePaths.isNotEmpty()) {
                                    Text(
                                        text = wl.filePaths.joinToString(" · "),
                                        color = colors.textMuted,
                                        style = SkeinTypographyTokens.monoSmall,
                                        maxLines = 2,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                            }
                        }
                    }
                    block.toolCalls.forEach { tc ->
                        ToolCallItemRow(toolCall = tc)
                    }
                }
            }
        }

        // 3. Assistant Markdown Body (+ search match snippet pill if active)
        val content = block.message?.content.orEmpty()
        if (content.isNotBlank()) {
            val snippet = if (searchQuery.isNotBlank()) extractSearchSnippet(content, searchQuery) else null
            if (snippet != null) {
                Surface(
                    modifier = Modifier.fillMaxWidth(),
                    shape = RoundedCornerShape(RadiusSM),
                    color = colors.surfaceInset,
                    border = BorderStroke(0.5.dp, colors.accent.copy(alpha = 0.5f)),
                ) {
                    Text(
                        text = buildSearchHighlightedText(
                            text = snippet,
                            query = searchQuery,
                            highlightBg = lerp(colors.surfaceInset, colors.accent, 0.25f),
                            highlightFg = colors.text,
                        ),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodySmall,
                        modifier = Modifier.padding(horizontal = Space2, vertical = Space1),
                    )
                }
            }
            MarkdownText(
                markdown = content,
                modifier = Modifier.fillMaxWidth(),
            )
        }

        // 4. Turn Diff Summary Chip
        if (block.showDiffSummary) {
            Surface(
                onClick = onOpenDiff,
                shape = RoundedCornerShape(RadiusMD),
                color = tokens.trayBg,
                border = BorderStroke(1.dp, tokens.hairlineBorder),
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .defaultMinSize(minHeight = 40.dp)
                        .padding(horizontal = Space3, vertical = Space2),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    Text(
                        text = skeinString(
                            SkeinStr.thread_files_changed_chip,
                            block.diffFilesCount,
                            block.diffAdditions,
                            block.diffDeletions,
                        ),
                        color = colors.text,
                        style = SkeinTypographyTokens.monoSmall,
                        fontWeight = FontWeight.Medium,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    Text(
                        text = skeinString(SkeinStr.thread_tab_diff) + " ›",
                        color = colors.accent,
                        style = MaterialTheme.typography.labelSmall,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }
        }
    }
}

@Composable
private fun ToolCallItemRow(toolCall: ToolCallState) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val active = isToolCallActive(toolCall.status)
    val (statusLabel, statusTint) = when (toolCall.status.trim().lowercase()) {
        "done", "completed", "ok" -> skeinString(SkeinStr.timeline_tool_done) to tokens.statusDone
        "failed", "error" -> skeinString(SkeinStr.timeline_tool_failed) to tokens.statusFailed
        else -> skeinString(SkeinStr.timeline_tool_running) to tokens.statusWorking
    }

    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(RadiusMD),
        color = colors.surfaceInset,
        border = BorderStroke(
            width = 0.5.dp,
            color = if (active) tokens.statusWorking.copy(alpha = 0.55f) else tokens.hairlineBorder,
        ),
    ) {
        Column(
            modifier = Modifier.padding(horizontal = Space2, vertical = SpaceTight),
            verticalArrangement = Arrangement.spacedBy(SpaceHair),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
            ) {
                if (active) {
                    BraidedThinkingIndicator(
                        color = tokens.statusWorking,
                        modifier = Modifier.size(width = 16.dp, height = 12.dp),
                    )
                }
                Text(
                    text = toolCall.name.ifBlank { toolCall.kind },
                    color = colors.text,
                    style = SkeinTypographyTokens.monoMedium,
                    fontWeight = FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                if (toolCall.additions > 0 || toolCall.deletions > 0) {
                    DiffStatsText(additions = toolCall.additions, deletions = toolCall.deletions)
                }
                SkeinPill(label = statusLabel, accentColor = statusTint, monospace = true)
            }
            if (toolCall.locations.isNotEmpty()) {
                Text(
                    text = toolCall.locations.joinToString(" · ") { it.formatCompact() },
                    color = colors.accent,
                    style = SkeinTypographyTokens.monoSmall,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

@Composable
private fun SystemTurnCard(message: TimelineMessage) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    SkeinOutlinedCard(
        modifier = Modifier.fillMaxWidth(),
        containerColor = colors.surfaceInset,
        borderColor = tokens.hairlineBorder,
    ) {
        Text(
            text = skeinString(SkeinStr.timeline_role_system),
            color = colors.textMuted,
            style = SkeinTypographyTokens.monoSmall,
            fontWeight = FontWeight.SemiBold,
        )
        MarkdownText(markdown = message.content, modifier = Modifier.fillMaxWidth())
    }
}

@Composable
private fun OptimisticBubbleCard(
    message: OptimisticMessage,
    onRetry: () -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val borderColor = if (message.deliveryFailed) tokens.statusFailed else colors.accent.copy(alpha = 0.5f)
    Surface(
        modifier = Modifier
            .fillMaxWidth()
            .then(
                if (message.deliveryFailed) {
                    Modifier.clickable(role = Role.Button, onClick = onRetry)
                } else {
                    Modifier
                },
            ),
        shape = RoundedCornerShape(RadiusCard),
        color = colors.composerBg,
        border = BorderStroke(1.dp, borderColor),
    ) {
        Column(
            modifier = Modifier.padding(Space3),
            verticalArrangement = Arrangement.spacedBy(SpaceTight),
        ) {
            Text(
                text = message.text,
                color = colors.text,
                style = MaterialTheme.typography.bodyMedium,
            )
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(Space2),
            ) {
                Text(
                    text = skeinString(
                        if (message.deliveryFailed) {
                            SkeinStr.timeline_optimistic_failed
                        } else {
                            SkeinStr.timeline_optimistic_pending
                        },
                    ),
                    color = if (message.deliveryFailed) tokens.statusFailed else colors.textMuted,
                    style = MaterialTheme.typography.bodySmall,
                    fontWeight = FontWeight.Medium,
                    modifier = Modifier.weight(1f),
                )
                if (message.deliveryFailed) {
                    OutlinedButton(
                        onClick = onDismiss,
                        modifier = Modifier.defaultMinSize(minWidth = 48.dp, minHeight = 44.dp),
                        shape = RoundedCornerShape(RadiusLG),
                        border = BorderStroke(1.dp, colors.borderControl),
                        contentPadding = PaddingValues(horizontal = Space3, vertical = Space2),
                        colors = skeinOutlinedButtonColors(contentColor = colors.text),
                    ) {
                        Text(
                            text = skeinString(SkeinStr.timeline_optimistic_dismiss),
                            style = MaterialTheme.typography.labelMedium,
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }
            }
        }
    }
}

// -----------------------------------------------------------------------------
// Draft Project Mode Workspace
// -----------------------------------------------------------------------------

@Composable
private fun DraftWorkspaceContent(
    draft: DraftSessionState?,
    projectName: String,
    hostName: String,
    branchLabel: String,
    hasProjects: Boolean,
    composerText: String,
    attachments: List<ContextAttachment>,
    worktreeFiles: List<String>,
    dismissedAutocompleteText: String?,
    onDismissAutocomplete: () -> Unit,
    onTextChanged: (String) -> Unit,
    onAddAttachment: (String) -> Unit,
    onRemoveAttachment: (ContextAttachment) -> Unit,
    onInsertAtMention: () -> Unit,
    onSubmitDraft: () -> Unit,
    onOpenProjectModal: () -> Unit,
    onOpenAccessSheet: () -> Unit,
    onOpenWhereSheet: () -> Unit,
    onOpenModelSheet: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val harness = draft?.harness ?: ProtocolConstants.HARNESS_CODEX
    val accessMode = draft?.accessMode ?: ProtocolConstants.ACCESS_ASK
    val isPlan = accessMode == ProtocolConstants.ACCESS_PLAN
    val baseAccess = if (isPlan) {
        draft?.nonPlanAccessMode?.takeIf { it != ProtocolConstants.ACCESS_PLAN } ?: ProtocolConstants.ACCESS_ASK
    } else {
        accessMode
    }

    Column(modifier = modifier) {
        Box(
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth()
                .padding(Space4),
            contentAlignment = Alignment.Center,
        ) {
            if (!hasProjects) {
                SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                    Text(
                        text = skeinString(SkeinStr.project_empty_landing_title),
                        color = colors.text,
                        style = MaterialTheme.typography.titleMedium,
                    )
                    Text(
                        text = skeinString(SkeinStr.project_empty_landing_body),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodySmall,
                    )
                    Button(
                        onClick = onOpenProjectModal,
                        modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                        shape = RoundedCornerShape(RadiusLG),
                        colors = skeinPrimaryButtonColors(),
                    ) {
                        Text(text = skeinString(SkeinStr.sidebar_open_project))
                    }
                }
            } else {
                SkeinOutlinedCard(
                    modifier = Modifier.fillMaxWidth(),
                    containerColor = tokens.cardBg,
                    borderColor = tokens.hairlineBorder,
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(Space2),
                    ) {
                        if (projectName.isNotBlank()) {
                            ProjectIdentityBadge(name = projectName)
                        }
                        Text(
                            text = skeinString(SkeinStr.draft_thread_title),
                            color = colors.text,
                            style = MaterialTheme.typography.titleMedium,
                        )
                    }
                    if (draft?.isSubmitting == true) {
                        Text(
                            text = skeinString(SkeinStr.draft_starting_session, harnessShortName(harness)),
                            color = colors.accent,
                            style = MaterialTheme.typography.bodySmall,
                        )
                        LinearProgressIndicator(
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(4.dp),
                            color = colors.accent,
                            trackColor = tokens.hairlineBorder,
                        )
                    } else {
                        Text(
                            text = skeinString(
                                SkeinStr.draft_ready_hint,
                                projectName.ifBlank { skeinString(SkeinStr.sidebar_no_project) },
                                branchLabel.ifBlank { "main" },
                                harnessShortName(harness),
                            ),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodySmall,
                        )
                    }
                    if (hostName.isNotBlank()) {
                        Text(
                            text = "${skeinString(SkeinStr.where_host_label)}: $hostName",
                            color = colors.textMuted,
                            style = SkeinTypographyTokens.monoSmall,
                        )
                    }
                }
            }
        }

        val rawTrigger = remember(composerText) { detectAutocompleteTrigger(composerText) }
        val activeTrigger = if (dismissedAutocompleteText == composerText || rawTrigger.kind == AutocompleteKind.COMMANDS) {
            rawTrigger.copy(kind = AutocompleteKind.NONE)
        } else {
            rawTrigger
        }

        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .imePadding()
                .padding(bottom = Space2),
            verticalArrangement = Arrangement.spacedBy(SpaceTight),
        ) {
            ComposerAutocompleteTray(
                trigger = activeTrigger,
                worktreeFiles = worktreeFiles,
                modifiedFiles = emptySet(),
                commands = emptyList(),
                onSelectFile = { filePath ->
                    onAddAttachment(filePath)
                    onTextChanged(composerText.substring(0, activeTrigger.tokenStart))
                },
                onSelectCommand = {},
                onDismiss = onDismissAutocomplete,
            )

            ExplicitFourVerbComposer(
                text = composerText,
                attachments = attachments,
                isRunning = false,
                canSteer = false,
                supportsCancel = false,
                isSubmittingDraft = draft?.isSubmitting == true,
                isDraftMode = true,
                baseAccessMode = baseAccess,
                isPlanMode = isPlan,
                branchLabel = branchLabel.ifBlank { "main" },
                isNewWorktreeDraft = draft?.createWorktree == true,
                harness = harness,
                modelLabel = draft?.model.orEmpty(),
                effort = draft?.reasoningEffort.orEmpty(),
                onTextChanged = onTextChanged,
                onRemoveAttachment = onRemoveAttachment,
                onInsertAtMention = onInsertAtMention,
                onInsertSlashCommand = {},
                onSendOrSteer = onSubmitDraft,
                onQueueTurn = {},
                onStopTurn = {},
                onOpenAccessSheet = onOpenAccessSheet,
                onOpenWhereSheet = onOpenWhereSheet,
                onOpenModelSheet = onOpenModelSheet,
            )
        }
    }
}

// -----------------------------------------------------------------------------
// Explicit 4-Verb Floating Composer + 3 BottomSheet Trigger Chips
// -----------------------------------------------------------------------------

internal enum class ComposerPrimaryAction {
    SEND,
    STEER,
    QUEUE_AFTER_TURN,
}

internal data class ComposerActionPresentation(
    val mode: ComposerPrimaryAction,
    val primaryLabelKey: String,
    val placeholderKey: String,
    val showSecondaryQueueAction: Boolean,
    val showAutoSteerHint: Boolean,
)

internal fun resolveComposerActionPresentation(
    isRunning: Boolean,
    canSteer: Boolean,
): ComposerActionPresentation = when {
    isRunning && canSteer -> ComposerActionPresentation(
        mode = ComposerPrimaryAction.STEER,
        primaryLabelKey = SkeinStr.timeline_action_steer,
        placeholderKey = SkeinStr.timeline_composer_steer_placeholder,
        showSecondaryQueueAction = true,
        showAutoSteerHint = false,
    )
    isRunning && !canSteer -> ComposerActionPresentation(
        mode = ComposerPrimaryAction.QUEUE_AFTER_TURN,
        primaryLabelKey = SkeinStr.timeline_action_send,
        placeholderKey = SkeinStr.composer_placeholder_auto_steer,
        showSecondaryQueueAction = false,
        showAutoSteerHint = true,
    )
    else -> ComposerActionPresentation(
        mode = ComposerPrimaryAction.SEND,
        primaryLabelKey = SkeinStr.timeline_action_send,
        placeholderKey = SkeinStr.timeline_composer_placeholder,
        showSecondaryQueueAction = false,
        showAutoSteerHint = false,
    )
}

@Composable
private fun ExplicitFourVerbComposer(
    text: String,
    attachments: List<ContextAttachment>,
    isRunning: Boolean,
    canSteer: Boolean,
    supportsCancel: Boolean,
    isSubmittingDraft: Boolean,
    isDraftMode: Boolean,
    baseAccessMode: String,
    isPlanMode: Boolean,
    branchLabel: String,
    isNewWorktreeDraft: Boolean,
    harness: String,
    modelLabel: String,
    effort: String,
    onTextChanged: (String) -> Unit,
    onRemoveAttachment: (ContextAttachment) -> Unit,
    onInsertAtMention: () -> Unit,
    onInsertSlashCommand: () -> Unit,
    onSendOrSteer: () -> Unit,
    onQueueTurn: () -> Unit,
    onStopTurn: () -> Unit,
    onOpenAccessSheet: () -> Unit,
    onOpenWhereSheet: () -> Unit,
    onOpenModelSheet: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    var inputFocused by remember { mutableStateOf(false) }

    val canSubmitText = text.isNotBlank() && !isSubmittingDraft
    val presentation = resolveComposerActionPresentation(isRunning = isRunning, canSteer = canSteer)
    val placeholder = skeinString(presentation.placeholderKey)

    Surface(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = Space3),
        shape = RoundedCornerShape(RadiusComposer),
        color = colors.composerBg,
        border = BorderStroke(
            width = borderEmphasisWidth(colors.isDark, inputFocused),
            color = if (inputFocused) tokens.activeBorder else tokens.hairlineBorder,
        ),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = Space3, vertical = Space2),
            verticalArrangement = Arrangement.spacedBy(Space2),
        ) {
            if (attachments.isNotEmpty()) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    attachments.forEach { att ->
                        val base = att.path.substringAfterLast('/').ifBlank { att.path }
                        Surface(
                            shape = RoundedCornerShape(RadiusPill),
                            color = lerp(colors.surfaceInset, colors.accent, 0.14f),
                            border = BorderStroke(0.5.dp, colors.accent.copy(alpha = 0.45f)),
                        ) {
                            Row(
                                modifier = Modifier.padding(start = Space2, end = Space1, top = SpaceHair, bottom = SpaceHair),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(Space1),
                            ) {
                                Text(
                                    text = "@$base",
                                    color = colors.accent,
                                    style = SkeinTypographyTokens.monoSmall,
                                    maxLines = 1,
                                )
                                IconButton(
                                    onClick = { onRemoveAttachment(att) },
                                    modifier = Modifier.size(20.dp),
                                ) {
                                    Icon(
                                        imageVector = Icons.Outlined.Close,
                                        contentDescription = skeinString(SkeinStr.common_remove),
                                        tint = colors.accent,
                                        modifier = Modifier.size(12.dp),
                                    )
                                }
                            }
                        }
                    }
                }
            }

            if (presentation.showAutoSteerHint && text.isNotBlank()) {
                Text(
                    text = skeinString(SkeinStr.queue_tray_auto_steer_hint),
                    color = colors.textMuted,
                    style = SkeinTypographyTokens.monoSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }

            // Text Input Box
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(min = 44.dp)
                    .padding(vertical = Space1),
                contentAlignment = Alignment.CenterStart,
            ) {
                if (text.isEmpty()) {
                    Text(
                        text = placeholder,
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodyMedium,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                BasicTextField(
                    value = text,
                    onValueChange = onTextChanged,
                    enabled = !isSubmittingDraft,
                    modifier = Modifier
                        .fillMaxWidth()
                        .onFocusChanged { inputFocused = it.isFocused },
                    maxLines = 5,
                    textStyle = MaterialTheme.typography.bodyMedium.copy(color = colors.text),
                    cursorBrush = SolidColor(colors.accent),
                )
            }

            // Action Toolbar: @ / triggers + Zeron Monochrome Composer Controls
            // (Idle: circular arrow-up Send; Starting: visible status pill + circular loader;
            //  Running empty draft: circular Stop square; Running with draft: quiet secondary
            //  Stop circle + optional Queue pill + primary monochrome Steer/Queue pill).
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
            ) {
                IconButton(
                    onClick = onInsertAtMention,
                    modifier = Modifier.size(40.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.AlternateEmail,
                        contentDescription = skeinString(SkeinStr.composer_attach_file),
                        tint = colors.textMuted,
                        modifier = Modifier.size(18.dp),
                    )
                }
                if (!isDraftMode) {
                    Surface(
                        onClick = onInsertSlashCommand,
                        shape = RoundedCornerShape(RadiusMD),
                        color = Color.Transparent,
                        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                    ) {
                        Box(
                            modifier = Modifier.size(width = 36.dp, height = 36.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                text = "/",
                                color = colors.textMuted,
                                style = SkeinTypographyTokens.monoMedium,
                                fontWeight = FontWeight.SemiBold,
                            )
                        }
                    }
                }

                if (isSubmittingDraft) {
                    Surface(
                        shape = RoundedCornerShape(RadiusPill),
                        color = tokens.secondaryBtnBg,
                    ) {
                        Text(
                            text = skeinString(SkeinStr.draft_starting_session, harnessShortName(harness)),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.labelSmall,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.padding(horizontal = Space2, vertical = Space1),
                        )
                    }
                }

                Spacer(modifier = Modifier.weight(1f))

                when {
                    isSubmittingDraft -> {
                        val startingDesc = skeinString(SkeinStr.draft_starting_session, harnessShortName(harness))
                        Box(
                            modifier = Modifier
                                .defaultMinSize(minWidth = 48.dp, minHeight = 48.dp)
                                .semantics { contentDescription = startingDesc },
                            contentAlignment = Alignment.Center,
                        ) {
                            Box(
                                modifier = Modifier
                                    .size(36.dp)
                                    .alpha(0.4f)
                                    .clip(CircleShape)
                                    .background(tokens.primaryBtnBg),
                                contentAlignment = Alignment.Center,
                            ) {
                                CircularProgressIndicator(
                                    modifier = Modifier.size(16.dp),
                                    color = tokens.primaryBtnText,
                                    strokeWidth = 2.dp,
                                )
                            }
                        }
                    }

                    isRunning && text.isBlank() -> {
                        if (supportsCancel) {
                            val stopDesc = skeinString(SkeinStr.timeline_action_stop)
                            Box(
                                modifier = Modifier
                                    .defaultMinSize(minWidth = 48.dp, minHeight = 48.dp)
                                    .clip(CircleShape)
                                    .clickable(role = Role.Button, onClick = onStopTurn)
                                    .semantics { contentDescription = stopDesc },
                                contentAlignment = Alignment.Center,
                            ) {
                                Box(
                                    modifier = Modifier
                                        .size(36.dp)
                                        .clip(CircleShape)
                                        .background(tokens.primaryBtnBg),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Box(
                                        modifier = Modifier
                                            .size(12.dp)
                                            .clip(RoundedCornerShape(3.dp))
                                            .background(tokens.primaryBtnText),
                                    )
                                }
                            }
                        }
                    }

                    isRunning -> {
                        if (supportsCancel) {
                            val stopDesc = skeinString(SkeinStr.timeline_action_stop)
                            Box(
                                modifier = Modifier
                                    .defaultMinSize(minWidth = 48.dp, minHeight = 48.dp)
                                    .clip(CircleShape)
                                    .clickable(role = Role.Button, onClick = onStopTurn)
                                    .semantics { contentDescription = stopDesc },
                                contentAlignment = Alignment.Center,
                            ) {
                                Box(
                                    modifier = Modifier
                                        .size(36.dp)
                                        .clip(CircleShape)
                                        .background(tokens.secondaryBtnBg),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Box(
                                        modifier = Modifier
                                            .size(11.dp)
                                            .clip(RoundedCornerShape(3.dp))
                                            .background(colors.text),
                                    )
                                }
                            }
                        }

                        if (presentation.showSecondaryQueueAction) {
                            Box(
                                modifier = Modifier
                                    .defaultMinSize(minHeight = 48.dp)
                                    .clip(RoundedCornerShape(RadiusPill))
                                    .clickable(enabled = canSubmitText, role = Role.Button, onClick = onQueueTurn),
                                contentAlignment = Alignment.Center,
                            ) {
                                Row(
                                    modifier = Modifier
                                        .height(36.dp)
                                        .alpha(if (canSubmitText) 1f else 0.4f)
                                        .clip(RoundedCornerShape(RadiusPill))
                                        .background(tokens.secondaryBtnBg)
                                        .padding(horizontal = Space3),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(Space1),
                                ) {
                                    Icon(
                                        imageVector = Icons.AutoMirrored.Outlined.PlaylistAdd,
                                        contentDescription = null,
                                        tint = colors.text,
                                        modifier = Modifier.size(15.dp),
                                    )
                                    Text(
                                        text = skeinString(SkeinStr.composer_action_queue),
                                        color = colors.text,
                                        style = MaterialTheme.typography.labelMedium,
                                        fontWeight = FontWeight.Medium,
                                        maxLines = 1,
                                        softWrap = false,
                                    )
                                }
                            }
                        }

                        val primaryVerbLabel = skeinString(presentation.primaryLabelKey)
                        Box(
                            modifier = Modifier
                                .defaultMinSize(minHeight = 48.dp)
                                .clip(RoundedCornerShape(RadiusPill))
                                .clickable(enabled = canSubmitText, role = Role.Button, onClick = onSendOrSteer),
                            contentAlignment = Alignment.Center,
                        ) {
                            Row(
                                modifier = Modifier
                                    .height(36.dp)
                                    .alpha(if (canSubmitText) 1f else 0.4f)
                                    .clip(RoundedCornerShape(RadiusPill))
                                    .background(tokens.primaryBtnBg)
                                    .padding(horizontal = Space3),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(Space1),
                            ) {
                                Text(
                                    text = primaryVerbLabel,
                                    color = tokens.primaryBtnText,
                                    style = MaterialTheme.typography.labelMedium,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    softWrap = false,
                                )
                                Icon(
                                    imageVector = Icons.Outlined.ArrowUpward,
                                    contentDescription = null,
                                    tint = tokens.primaryBtnText,
                                    modifier = Modifier.size(16.dp),
                                )
                            }
                        }
                    }

                    else -> {
                        val sendDesc = skeinString(SkeinStr.timeline_action_send)
                        Box(
                            modifier = Modifier
                                .defaultMinSize(minWidth = 48.dp, minHeight = 48.dp)
                                .clip(CircleShape)
                                .clickable(enabled = canSubmitText, role = Role.Button, onClick = onSendOrSteer)
                                .semantics { contentDescription = sendDesc },
                            contentAlignment = Alignment.Center,
                        ) {
                            Box(
                                modifier = Modifier
                                    .size(36.dp)
                                    .alpha(if (canSubmitText) 1f else 0.4f)
                                    .clip(CircleShape)
                                    .background(tokens.primaryBtnBg),
                                contentAlignment = Alignment.Center,
                            ) {
                                Icon(
                                    imageVector = Icons.Outlined.ArrowUpward,
                                    contentDescription = null,
                                    tint = tokens.primaryBtnText,
                                    modifier = Modifier.size(18.dp),
                                )
                            }
                        }
                    }
                }
            }

            // Bottom 3 Zero-Bounce Sheet Trigger Chips: [Access·Plan▾] [Where·Branch▾] [Harness·Model·Effort▾]
            val accessTitle = when (baseAccessMode) {
                ProtocolConstants.ACCESS_AUTO_EDIT -> skeinString(SkeinStr.access_mode_auto_edit)
                ProtocolConstants.ACCESS_FULL_AUTO -> skeinString(SkeinStr.access_mode_full_auto)
                else -> skeinString(SkeinStr.access_mode_ask)
            }
            val accessChipLabel = if (isPlanMode) {
                "$accessTitle · ${skeinString(SkeinStr.access_plan_short)} ▾"
            } else {
                "$accessTitle ▾"
            }
            val whereChipLabel = buildString {
                append("⎇ ")
                append(branchLabel.ifBlank { "main" })
                if (isNewWorktreeDraft) {
                    append(" · ")
                    append(skeinString(SkeinStr.where_branch_new_tag))
                }
                append(" ▾")
            }
            val modelChipLabel = buildString {
                append(harnessGlyph(harness))
                append(' ')
                append(modelLabel.ifBlank { harnessShortName(harness) })
                if (effort.isNotBlank()) {
                    append(" · ")
                    append(localizedEffortLabel(effort))
                }
                append(" ▾")
            }

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                ComposerSheetTriggerChip(
                    label = accessChipLabel,
                    highlighted = isPlanMode,
                    onClick = onOpenAccessSheet,
                )
                ComposerSheetTriggerChip(
                    label = whereChipLabel,
                    highlighted = isNewWorktreeDraft,
                    onClick = onOpenWhereSheet,
                )
                ComposerSheetTriggerChip(
                    label = modelChipLabel,
                    highlighted = false,
                    onClick = onOpenModelSheet,
                )
            }
        }
    }
}

@Composable
private fun ComposerSheetTriggerChip(
    label: String,
    highlighted: Boolean,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        onClick = onClick,
        shape = RoundedCornerShape(RadiusLG),
        color = if (highlighted) tokens.menuSelectedBg else colors.surfaceInset,
        border = BorderStroke(
            width = 1.dp,
            color = if (highlighted) tokens.statusPlan.copy(alpha = 0.65f) else tokens.hairlineBorder,
        ),
    ) {
        Text(
            text = label,
            color = if (highlighted) tokens.statusPlan else colors.textMuted,
            style = SkeinTypographyTokens.monoSmall,
            fontWeight = FontWeight.Medium,
            maxLines = 1,
            softWrap = false,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier
                .defaultMinSize(minHeight = 32.dp)
                .padding(horizontal = Space2, vertical = SpaceTight),
        )
    }
}

private fun timelineItemMatchesQuery(item: TimelineDisplayItem, query: String): Boolean =
    when (item) {
        is TimelineDisplayItem.UserTurnItem -> item.message.content.contains(query, ignoreCase = true)
        is TimelineDisplayItem.SystemMessageItem -> item.message.content.contains(query, ignoreCase = true)
        is TimelineDisplayItem.AssistantTurnBlock -> {
            item.message?.content?.contains(query, ignoreCase = true) == true ||
                item.thoughts.any { it.content.contains(query, ignoreCase = true) } ||
                item.toolCalls.any { it.name.contains(query, ignoreCase = true) || it.output.contains(query, ignoreCase = true) } ||
                item.pinnedSubagents.any { it.title.contains(query, ignoreCase = true) } ||
                item.regularWorkLogs.any { it.title.contains(query, ignoreCase = true) }
        }
        is TimelineDisplayItem.PeerMessageItem -> {
            item.peerMessage.body.contains(query, ignoreCase = true) ||
                item.peerMessage.fromTitle.contains(query, ignoreCase = true) ||
                item.peerMessage.fromBranch.contains(query, ignoreCase = true) ||
                item.peerMessage.artifacts.any { it.contains(query, ignoreCase = true) }
        }
        is TimelineDisplayItem.OptimisticTurnItem -> item.optimistic.text.contains(query, ignoreCase = true)
        is TimelineDisplayItem.SessionErrorItem -> item.payload.error.message.contains(query, ignoreCase = true)
    }

// -----------------------------------------------------------------------------
// Legacy Compatible ThreadTimelineScreen (Retained for Existing Callers & Previews)
// -----------------------------------------------------------------------------

@Composable
fun ThreadTimelineScreen(
    session: Session?,
    timeline: SessionTimeline?,
    pendingApprovals: List<ApprovalRequest>,
    isHostSyncing: Boolean,
    syncProgressLabel: String,
    hostLabel: String,
    onBack: () -> Unit,
    onSendOrSteer: (String) -> Unit,
    onCancelTurn: () -> Unit,
    onRetryOptimistic: (String) -> Unit,
    onDismissOptimistic: (String) -> Unit,
    onRespondApproval: (ApprovalRequest, String) -> Unit,
    modifier: Modifier = Modifier,
    syncProgress: Float? = null,
    onQueueTurn: (String) -> Unit = onSendOrSteer,
    onPromoteQueuedTurn: (String) -> Unit = {},
    onDequeueTurn: (String) -> Unit = {},
) {
    val colors = SkeinTheme.colors
    val expandedThoughts = remember(session?.id) { mutableStateMapOf<String, Boolean>() }
    val expandedTools = remember(session?.id) { mutableStateMapOf<String, Boolean>() }
    var draftText by rememberSaveable(session?.id) { mutableStateOf("") }

    val subtitle = listOfNotNull(
        hostLabel.takeIf { it.isNotBlank() },
        session?.harness?.takeIf { it.isNotBlank() },
        session?.worktreeId?.takeIf { it.isNotBlank() },
    ).joinToString(" · ")

    val isRunning = session?.status == ProtocolConstants.SESSION_RUNNING
    val queuedTurns = timeline?.queuedTurns.orEmpty()
    val items = remember(timeline, session?.harness, isRunning) {
        if (timeline == null) emptyList()
        else buildInterleavedTimelineItems(
            timeline = timeline,
            sessionHarness = session?.harness.orEmpty(),
            isSessionRunning = isRunning,
        )
    }

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(colors.background),
    ) {
        SkeinTopBar(
            title = session?.title?.ifBlank { session.id } ?: skeinString(SkeinStr.sessions_title),
            subtitle = subtitle.takeIf { it.isNotBlank() },
            navigationIcon = {
                IconButton(onClick = onBack) {
                    Icon(
                        imageVector = Icons.AutoMirrored.Outlined.ArrowBack,
                        contentDescription = skeinString(SkeinStr.nav_back),
                        tint = colors.text,
                    )
                }
            },
            actions = if (session != null) {
                {
                    DiffStatsText(additions = session.additions, deletions = session.deletions)
                }
            } else {
                null
            },
        )

        LazyColumn(
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth(),
            contentPadding = PaddingValues(Space4),
            verticalArrangement = Arrangement.spacedBy(Space2),
        ) {
            if (items.isEmpty() && queuedTurns.isEmpty()) {
                item(key = "legacy-empty") {
                    SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                        Text(
                            text = skeinString(SkeinStr.timeline_empty),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodyMedium,
                        )
                    }
                }
            }

            items(items, key = { it.key }) { item ->
                when (item) {
                    is TimelineDisplayItem.UserTurnItem -> {
                        UserTurnBubbleCard(message = item.message, searchQuery = "")
                    }
                    is TimelineDisplayItem.AssistantTurnBlock -> {
                        val tExp = expandedThoughts[item.key] ?: false
                        val toolExp = expandedTools[item.key] ?: false
                        AssistantTurnCard(
                            block = item,
                            thoughtExpanded = tExp,
                            toolsExpanded = toolExp,
                            searchQuery = "",
                            onToggleThought = { expandedThoughts[item.key] = !tExp },
                            onToggleTools = { expandedTools[item.key] = !toolExp },
                            onOpenDiff = {},
                        )
                    }
                    is TimelineDisplayItem.SystemMessageItem -> SystemTurnCard(item.message)
                    is TimelineDisplayItem.PeerMessageItem -> {
                        PeerCard(
                            message = item.peerMessage,
                            currentSessionId = session?.id.orEmpty(),
                            sessions = listOfNotNull(session),
                            peerPresences = emptyMap(),
                            onJumpToSession = {},
                        )
                    }
                    is TimelineDisplayItem.OptimisticTurnItem -> {
                        OptimisticBubbleCard(
                            message = item.optimistic,
                            onRetry = { onRetryOptimistic(item.optimistic.clientMsgId) },
                            onDismiss = { onDismissOptimistic(item.optimistic.clientMsgId) },
                        )
                    }
                    is TimelineDisplayItem.SessionErrorItem -> {
                        SessionErrorTrayCard(payload = item.payload)
                    }
                }
            }
        }

        val pending = pendingApprovals.firstOrNull()
        if (pending != null || queuedTurns.isNotEmpty() || session != null) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(colors.headerBg)
                    .navigationBarsPadding()
                    .imePadding()
                    .padding(vertical = Space2),
                verticalArrangement = Arrangement.spacedBy(SpaceTight),
            ) {
                if (pending != null || queuedTurns.isNotEmpty()) {
                    TelescopingTraysStack(
                        planSteps = emptyList(),
                        queuedTurns = queuedTurns,
                        lastError = null,
                        pendingApproval = pending,
                        approvalBoundary = pending?.boundary?.ifBlank { ProtocolConstants.BOUNDARY_COMMAND }.orEmpty(),
                        isHostSyncing = isHostSyncing,
                        syncProgressLabel = syncProgressLabel,
                        syncProgress = syncProgress,
                        canSteer = session?.capabilities?.canSteer == true,
                        isRunning = isRunning,
                        onOpenPlanTab = {},
                        onPromoteQueuedTurn = onPromoteQueuedTurn,
                        onDequeueTurn = onDequeueTurn,
                        onApproveOnce = { onRespondApproval(it, ProtocolConstants.DECISION_APPROVE_ONCE) },
                        onApproveSession = { onRespondApproval(it, ProtocolConstants.DECISION_APPROVE_SESSION) },
                        onDenyApproval = { onRespondApproval(it, ProtocolConstants.DECISION_DENY) },
                    )
                }

                if (session != null) {
                    ExplicitFourVerbComposer(
                        text = draftText,
                        attachments = emptyList(),
                        isRunning = isRunning,
                        canSteer = session.capabilities.canSteer,
                        supportsCancel = session.capabilities.supportsCancel,
                        isSubmittingDraft = false,
                        isDraftMode = false,
                        baseAccessMode = session.accessMode.ifBlank { ProtocolConstants.ACCESS_ASK },
                        isPlanMode = session.accessMode == ProtocolConstants.ACCESS_PLAN,
                        branchLabel = session.worktreeId.ifBlank { "main" },
                        isNewWorktreeDraft = false,
                        harness = session.harness,
                        modelLabel = session.model,
                        effort = session.reasoningEffort,
                        onTextChanged = { draftText = it },
                        onRemoveAttachment = {},
                        onInsertAtMention = {},
                        onInsertSlashCommand = {},
                        onSendOrSteer = {
                            val toSend = draftText.trim()
                            if (toSend.isNotEmpty()) {
                                if (isRunning && !session.capabilities.canSteer) {
                                    onQueueTurn(toSend)
                                } else {
                                    onSendOrSteer(toSend)
                                }
                                draftText = ""
                            }
                        },
                        onQueueTurn = {
                            val toSend = draftText.trim()
                            if (toSend.isNotEmpty()) {
                                onQueueTurn(toSend)
                                draftText = ""
                            }
                        },
                        onStopTurn = onCancelTurn,
                        onOpenAccessSheet = {},
                        onOpenWhereSheet = {},
                        onOpenModelSheet = {},
                    )
                }
            }
        }
    }
}

@Preview
@Composable
private fun ThreadTimelineScreenPreview() {
    val state = remember { DemoPreviewBridgeClient().state }.collectAsState().value
    val snap = state.snapshot
    val sid = "sess-ssh-pinning"
    SkeinThemeProvider(themeId = SkeinThemeId.T3_DARK) {
        ThreadTimelineScreen(
            session = snap.sessions[sid],
            timeline = snap.timelines[sid],
            pendingApprovals = snap.approvals[sid].orEmpty(),
            isHostSyncing = false,
            syncProgressLabel = "",
            hostLabel = "devbox",
            onBack = {},
            onSendOrSteer = {},
            onCancelTurn = {},
            onRetryOptimistic = {},
            onDismissOptimistic = {},
            onRespondApproval = { _, _ -> },
        )
    }
}
