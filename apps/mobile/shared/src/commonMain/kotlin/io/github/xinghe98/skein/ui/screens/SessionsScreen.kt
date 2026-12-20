package io.github.xinghe98.skein.ui.screens

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.awaitLongPressOrCancellation
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.scrollBy
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowRight
import androidx.compose.material.icons.filled.PushPin
import androidx.compose.material.icons.outlined.AccountTree
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Archive
import androidx.compose.material.icons.outlined.ArrowDownward
import androidx.compose.material.icons.outlined.ArrowUpward
import androidx.compose.material.icons.outlined.Bedtime
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.CreateNewFolder
import androidx.compose.material.icons.outlined.DeleteOutline
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.FolderOpen
import androidx.compose.material.icons.outlined.Forum
import androidx.compose.material.icons.outlined.KeyboardArrowDown
import androidx.compose.material.icons.outlined.MoreHoriz
import androidx.compose.material.icons.outlined.NotificationsNone
import androidx.compose.material.icons.outlined.NotificationsOff
import androidx.compose.material.icons.outlined.PushPin
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.outlined.SwapVert
import androidx.compose.material.icons.outlined.Unarchive
import androidx.compose.material.icons.outlined.VerticalAlignTop
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameMillis
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.RectangleShape
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.compositeOver
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.util.VelocityTracker
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.i18n.LocalSkeinLocale
import io.github.xinghe98.skein.i18n.SkeinErrorLocalizer
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.i18n.resolve
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.IsoTimeParser
import io.github.xinghe98.skein.platform.currentEpochMillis
import io.github.xinghe98.skein.protocol.ActiveSubagentItem
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.ComposerDraft
import io.github.xinghe98.skein.protocol.EscalationTier
import io.github.xinghe98.skein.protocol.HarnessRegistry
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.RelativeAgeUnit
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionCardStatusDot
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import io.github.xinghe98.skein.protocol.SidebarGroup
import io.github.xinghe98.skein.protocol.SidebarGroupingFallback
import io.github.xinghe98.skein.protocol.SidebarHostScopeEntry
import io.github.xinghe98.skein.protocol.SidebarTrailingKind
import io.github.xinghe98.skein.protocol.SidebarTreeNode
import io.github.xinghe98.skein.protocol.SidebarTreeRowMeta
import io.github.xinghe98.skein.protocol.buildActiveSubagentsByParent
import io.github.xinghe98.skein.protocol.buildSidebarTreeRows
import io.github.xinghe98.skein.protocol.canonicalHarnessKind
import io.github.xinghe98.skein.protocol.computeRelativeAgeBucket
import io.github.xinghe98.skein.protocol.draftProjectStorageKey
import io.github.xinghe98.skein.protocol.effectiveLastTurnHarness
import io.github.xinghe98.skein.protocol.effectiveSessionCompletedAtEpochMillis
import io.github.xinghe98.skein.protocol.effectiveSessionCompletedAtIso
import io.github.xinghe98.skein.protocol.effectiveSessionWaitingSinceEpochMillis
import io.github.xinghe98.skein.protocol.effectiveSessionWorkingSinceEpochMillis
import io.github.xinghe98.skein.protocol.evaluateEscalationTier
import io.github.xinghe98.skein.protocol.formatComposerDraftSnippet
import io.github.xinghe98.skein.protocol.formatElapsedCompact
import io.github.xinghe98.skein.protocol.hasComposerDraftContent
import io.github.xinghe98.skein.protocol.isSessionEffectivelyRunning
import io.github.xinghe98.skein.protocol.resolveSessionCardStatusDot
import io.github.xinghe98.skein.protocol.resolveSessionTrailingKind
import io.github.xinghe98.skein.protocol.rollupParentActiveSubagents
import io.github.xinghe98.skein.protocol.sessionDisplayHarnesses
import io.github.xinghe98.skein.state.DraftSessionState
import io.github.xinghe98.skein.state.MainTab
import io.github.xinghe98.skein.state.SessionFilter
import io.github.xinghe98.skein.state.SessionsScrollPosition
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.state.matchesSessionFilter
import io.github.xinghe98.skein.ui.components.BrandLogo
import io.github.xinghe98.skein.ui.components.DiffStatsText
import io.github.xinghe98.skein.ui.components.LocalSkeinWindowHeightDp
import io.github.xinghe98.skein.ui.components.SidebarMascotWithHarnessOverlap
import io.github.xinghe98.skein.ui.components.SidebarUnreadCornerBadge
import io.github.xinghe98.skein.ui.components.sidebarMascotCompositeWidth
import io.github.xinghe98.skein.ui.components.SkeinActionPill
import io.github.xinghe98.skein.ui.components.SkeinApprovalQuestionCircle
import io.github.xinghe98.skein.ui.components.SkeinCompactSurface
import io.github.xinghe98.skein.ui.components.SkeinDoneCheckCircle
import io.github.xinghe98.skein.ui.components.SkeinEmptyState
import io.github.xinghe98.skein.ui.components.SkeinBottomNavBarFootprint
import io.github.xinghe98.skein.ui.components.SkeinFloatingChromeBottomPadding
import io.github.xinghe98.skein.ui.components.SkeinMascot
import io.github.xinghe98.skein.ui.components.SkeinMascotImage
import io.github.xinghe98.skein.ui.components.SkeinNestedTreeConnector
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinProjectTile
import io.github.xinghe98.skein.ui.components.SkeinSectionHeader
import io.github.xinghe98.skein.ui.components.SkeinSegmentedRow
import io.github.xinghe98.skein.ui.components.SkeinStatusBarScrim
import io.github.xinghe98.skein.ui.components.SkeinTonalCircleButton
import io.github.xinghe98.skein.ui.components.SkeinTreeConnector
import io.github.xinghe98.skein.ui.components.buildUniqueLazyKeys
import io.github.xinghe98.skein.ui.components.harnessShortName
import io.github.xinghe98.skein.ui.components.localizedHarnessShortLabel
import io.github.xinghe98.skein.ui.components.resolveHarnessBrand
import io.github.xinghe98.skein.ui.components.shouldShowMascot
import io.github.xinghe98.skein.ui.components.skeinDisabledGrayscale
import io.github.xinghe98.skein.ui.components.skeinInsetGroupBorder
import io.github.xinghe98.skein.ui.components.skeinOutlinedButtonColors
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.components.skeinSegmentShape
import io.github.xinghe98.skein.ui.theme.BraidedThinkingIndicator
import io.github.xinghe98.skein.ui.theme.RadiusMD
import io.github.xinghe98.skein.ui.theme.RadiusSM
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.SkeinTokens
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.Space4
import io.github.xinghe98.skein.ui.theme.SpaceHair
import io.github.xinghe98.skein.ui.theme.SpaceSnug
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.skeinPressScale
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.launch
import org.jetbrains.compose.ui.tooling.preview.Preview
import kotlin.math.abs
import kotlin.math.roundToInt

internal class SessionAgeClockState(initialMs: Long = currentEpochMillis()) {
    var nowEpochMs by mutableStateOf(initialMs)
}

internal val LocalSessionAgeClock = compositionLocalOf { SessionAgeClockState() }

private val SearchActionBarHeight = 44.dp

/** Extra space between the floating search/action row and the floating bottom tab pill. */
private val SearchActionBarNavGap = 8.dp
internal val SessionSwipeSingleRevealWidth = 88.dp
internal val SessionSwipeActionButtonWidth = 76.dp
internal val SessionSwipeDualRevealWidth = SessionSwipeActionButtonWidth * 2
internal val SessionSwipeOverscrollPadding = 24.dp
private val SessionSwipeArchiveTriggerWidth = 104.dp
private val SessionSwipeMaxLeftDrag = 148.dp

internal enum class SessionSwipeOutcome {
    SETTLED,
    REVEAL_RENAME,
    TRIGGER_ARCHIVE,
}

internal fun clampSessionSwipeOffset(
    rawOffsetPx: Float,
    renameRevealWidthPx: Float,
    maxRightOverscrollPx: Float,
    maxLeftDragPx: Float,
    enableSwipeArchive: Boolean,
): Float {
    if (rawOffsetPx > 0f) {
        val reveal = renameRevealWidthPx.coerceAtLeast(0f)
        val maxRight = maxRightOverscrollPx.coerceAtLeast(reveal)
        if (rawOffsetPx <= reveal) return rawOffsetPx
        val extra = rawOffsetPx - reveal
        val overscrollRoom = (maxRight - reveal).coerceAtLeast(0f)
        val damped = if (overscrollRoom <= 0f) {
            0f
        } else {
            (extra * 0.35f).coerceAtMost(overscrollRoom)
        }
        return reveal + damped
    }
    if (rawOffsetPx < 0f) {
        if (!enableSwipeArchive) return 0f
        val maxLeft = maxLeftDragPx.coerceAtLeast(0f)
        return rawOffsetPx.coerceAtLeast(-maxLeft)
    }
    return 0f
}

internal fun resolveSessionSwipeRelease(
    offsetPx: Float,
    velocityPxPerSec: Float,
    renameRevealWidthPx: Float,
    archiveTriggerWidthPx: Float,
    enableSwipeArchive: Boolean,
): SessionSwipeOutcome {
    if (offsetPx > 0f) {
        if (velocityPxPerSec < -420f) {
            return SessionSwipeOutcome.SETTLED
        }
        val reveal = renameRevealWidthPx.coerceAtLeast(1f)
        val shouldReveal = offsetPx >= reveal * 0.42f ||
            (offsetPx > reveal * 0.16f && velocityPxPerSec > 420f)
        return if (shouldReveal) SessionSwipeOutcome.REVEAL_RENAME else SessionSwipeOutcome.SETTLED
    }
    if (offsetPx < 0f && enableSwipeArchive) {
        val trigger = archiveTriggerWidthPx.coerceAtLeast(1f)
        val absOffset = -offsetPx
        val shouldArchive = absOffset >= trigger ||
            (absOffset >= trigger * 0.55f && velocityPxPerSec < -650f)
        return if (shouldArchive) SessionSwipeOutcome.TRIGGER_ARCHIVE else SessionSwipeOutcome.SETTLED
    }
    return SessionSwipeOutcome.SETTLED
}

internal class DeleteSessionConfirmState {
    var pendingSession by mutableStateOf<Session?>(null)
        private set

    fun request(session: Session) {
        pendingSession = session
    }

    fun cancel() {
        pendingSession = null
    }

    fun confirm(onDelete: (String) -> Unit): Boolean {
        val target = pendingSession ?: return false
        pendingSession = null
        onDelete(target.id)
        return true
    }
}

private data class ProjectReorderPartition(
    val hostId: String,
    val keyNamespace: String,
    val visibleOrder: List<String>,
    val sessionCountByProjectId: Map<String, Int>,
    val groupKeyByProjectId: Map<String, String>,
)

internal fun expectedSidebarGroupKind(mode: SessionGroupMode): String = when (mode) {
    SessionGroupMode.PROJECTS,
    SessionGroupMode.HOST,
    -> "project"
    SessionGroupMode.ATTENTION -> "attention"
    SessionGroupMode.STATUS -> "status"
    SessionGroupMode.HARNESS -> "harness"
    SessionGroupMode.RECENT -> "recent"
}

internal fun hasPrecomputedSidebarGroupsForMode(uiState: SkeinUiState): Boolean {
    if (uiState.groupedSessions.isEmpty()) return false
    val effectiveMode = SidebarGroupingFallback.normalizeGroupMode(uiState.groupMode)
    val expected = expectedSidebarGroupKind(effectiveMode)
    val firstNonPinned = uiState.groupedSessions.firstOrNull {
        it.kind != ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED
    }
    if (firstNonPinned != null) {
        return firstNonPinned.kind == expected
    }
    return effectiveMode != SessionGroupMode.ATTENTION &&
        effectiveMode != SessionGroupMode.RECENT
}

internal fun resolvePrecomputedOrFallbackGroups(
    uiState: SkeinUiState,
    groupedSessionsProvider: ((SessionGroupMode, SessionSortOrder, String) -> List<SidebarGroup>)?,
): List<SidebarGroup> {
    if (hasPrecomputedSidebarGroupsForMode(uiState)) {
        return uiState.groupedSessions
    }
    if (groupedSessionsProvider != null) {
        return groupedSessionsProvider.invoke(uiState.groupMode, uiState.sortOrder, "")
    }
    return SidebarGroupingFallback.groupSessions(
        snap = uiState.toGroupingSnapshot(),
        mode = uiState.groupMode,
        sortOrder = uiState.sortOrder,
        query = "",
    )
}

@Composable
fun SessionsScreen(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    modifier: Modifier = Modifier,
    selectedSessionId: String? = null,
    compactPane: Boolean = false,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    var hostDetailsExpanded by rememberSaveable { mutableStateOf(false) }
    val pinnedExpanded = "attention:pinned" !in uiState.collapsedGroupKeys
    val workingExpanded = "attention:working" !in uiState.collapsedGroupKeys
    val readyExpanded = "attention:ready" !in uiState.collapsedGroupKeys
    var renamingSession by remember { mutableStateOf<Session?>(null) }
    var openSwipeSessionId by remember { mutableStateOf<String?>(null) }
    var activeProjectDrag by remember { mutableStateOf<ActiveProjectDragState?>(null) }
    val deleteConfirmState = remember { DeleteSessionConfirmState() }

    val hostNames = remember(uiState.hosts) {
        uiState.hosts.associate { it.host.id to it.host.name.ifBlank { it.host.id } }
    }
    val hostStateById = remember(uiState.hosts) {
        uiState.hosts.associateBy { it.host.id.trim().ifEmpty { "host-local" } }
    }
    val projectMap = remember(uiState.projects) {
        uiState.projects.associateBy { it.id }
    }
    val sessionById = remember(uiState.sessions) {
        uiState.sessions.associateBy { it.id }
    }
    val hostScopeEntries = remember(uiState.hosts, uiState.projects, uiState.sessions) {
        SidebarGroupingFallback.buildSidebarHostScopeEntries(
            hosts = uiState.hosts,
            projects = uiState.projects,
            sessions = uiState.sessions,
        )
    }
    val canExpandHosts = uiState.hosts.isNotEmpty()
    LaunchedEffect(canExpandHosts) {
        if (!canExpandHosts) {
            hostDetailsExpanded = false
        }
    }
    val effectiveHostFilter = SidebarGroupingFallback.normalizeSidebarHostFilter(
        hostId = uiState.selectedHostFilterId,
        entries = hostScopeEntries,
    )
    val isMultiHost = hostScopeEntries.size >= 2
    val activeFilterHostEntry = if (isMultiHost && effectiveHostFilter.isNotEmpty()) {
        hostScopeEntries.firstOrNull { it.hostId == effectiveHostFilter }
    } else {
        null
    }
    val activeFilterHostLabel = when {
        activeFilterHostEntry != null -> localizedHostScopeName(activeFilterHostEntry)
        isMultiHost && effectiveHostFilter.isNotEmpty() -> hostNames[effectiveHostFilter] ?: effectiveHostFilter
        else -> null
    }
    fun matchesHostScope(rawHostId: String): Boolean {
        if (effectiveHostFilter.isEmpty()) return true
        return rawHostId.trim().ifEmpty { "host-local" } == effectiveHostFilter
    }
    val effectiveGroupMode = SidebarGroupingFallback.normalizeGroupMode(uiState.groupMode)
    val visibleNewSessionDrafts = remember(
        uiState.newSessionDrafts,
        uiState.sessionFilter,
        projectMap,
        effectiveHostFilter,
    ) {
        if (uiState.sessionFilter != SessionFilter.ALL) {
            emptyList()
        } else {
            uiState.newSessionDrafts.entries
                .filter { (_, draft) ->
                    hasComposerDraftContent(draft.prompt, draft.attachments) &&
                        matchesHostScope(draft.hostId.ifBlank { projectMap[draft.projectId]?.hostId.orEmpty() })
                }
                .sortedBy { it.key }
        }
    }
    val activeDraftProjectKey = uiState.draftSession?.let { draftProjectStorageKey(it.projectId) }

    LaunchedEffect(
        uiState.sessionFilter,
        uiState.groupMode,
        uiState.sortOrder,
        uiState.showArchivedSessions,
        effectiveHostFilter,
    ) {
        openSwipeSessionId = null
    }
    LaunchedEffect(sessionById, uiState.archivedSessions, openSwipeSessionId) {
        val currentOpenId = openSwipeSessionId
        if (currentOpenId != null &&
            currentOpenId !in sessionById &&
            uiState.archivedSessions.none { it.id == currentOpenId }
        ) {
            openSwipeSessionId = null
        }
    }
    val approvalsBySession = remember(uiState.approvals) {
        uiState.approvals.groupBy { it.sessionId }
    }
    val activeSubagentsByParent = remember(
        uiState.sessions,
        uiState.timelines,
        uiState.approvals,
        uiState.peerPresences,
    ) {
        buildActiveSubagentsByParent(
            sessions = uiState.sessions,
            timelines = uiState.timelines,
            approvals = uiState.approvals,
            peerPresences = uiState.peerPresences,
        )
    }

    val liveHostCount = remember(uiState.hosts) {
        uiState.hosts.count { it.isLive || it.host.connected }
    }
    val totalHostCount = uiState.hosts.size

    // Host-scoped live counts for filter chip badges
    val allUnarchived = remember(uiState.sessions, effectiveHostFilter) {
        uiState.sessions.filter { !it.archived && !it.ephemeral && matchesHostScope(it.hostId) }
    }
    val needsApprovalBadgeCount = remember(allUnarchived, activeSubagentsByParent) {
        allUnarchived.count { s ->
            val rollup = rollupParentActiveSubagents(activeSubagentsByParent, s.id)
            s.status == ProtocolConstants.SESSION_WAITING_APPROVAL ||
                s.unreadApprovals > 0 ||
                s.status == ProtocolConstants.SESSION_ERROR ||
                rollup.waitingApproval
        }
    }
    val runningBadgeCount = remember(allUnarchived, uiState.timelines, activeSubagentsByParent) {
        allUnarchived.count { s ->
            val rollup = rollupParentActiveSubagents(activeSubagentsByParent, s.id)
            val ownNeedsApproval = s.status == ProtocolConstants.SESSION_WAITING_APPROVAL ||
                s.unreadApprovals > 0 ||
                s.status == ProtocolConstants.SESSION_ERROR
            !ownNeedsApproval &&
                !rollup.waitingApproval &&
                s.status != ProtocolConstants.SESSION_STOPPED &&
                (isSessionEffectivelyRunning(s, uiState.timelines[s.id]) || rollup.count > 0)
        }
    }

    fun matchesFilter(session: Session): Boolean =
        matchesSessionFilter(
            session = session,
            filter = uiState.sessionFilter,
            timeline = uiState.timelines[session.id],
            activeSubagentRollup = rollupParentActiveSubagents(activeSubagentsByParent, session.id),
        )

    val hasPrecomputedGroups = hasPrecomputedSidebarGroupsForMode(uiState)
    val rawGroups = if (hasPrecomputedGroups) {
        uiState.groupedSessions
    } else {
        remember(
            uiState.sessions,
            uiState.projects,
            uiState.hosts,
            uiState.approvals,
            uiState.groupMode,
            uiState.sortOrder,
            uiState.groupedSessions,
            actions.groupedSessions,
        ) {
            resolvePrecomputedOrFallbackGroups(uiState, actions.groupedSessions)
        }
    }

    fun resolveGroupSessions(
        group: SidebarGroup,
        includeArchived: Boolean = uiState.showArchivedSessions,
    ): List<Session> =
        group.sessionIds.mapNotNull { sid ->
            val sess = sessionById[sid] ?: return@mapNotNull null
            if (!matchesHostScope(sess.hostId)) return@mapNotNull null
            if (!includeArchived && sess.archived) return@mapNotNull null
            if (!matchesFilter(sess)) return@mapNotNull null
            sess
        }.distinctBy { it.id }

    val archivedSessions = remember(rawGroups, uiState.sessions, uiState.archivedSessions, uiState.sortOrder, effectiveHostFilter) {
        val merged = LinkedHashMap<String, Session>()
        uiState.archivedSessions.forEach { s ->
            if (matchesHostScope(s.hostId)) {
                merged[s.id] = if (s.archived) s else s.copy(archived = true)
            }
        }
        rawGroups.forEach { group ->
            group.sessionIds.forEach { sid ->
                sessionById[sid]?.takeIf { it.archived && matchesHostScope(it.hostId) }?.let { s ->
                    if (s.id !in merged) merged[s.id] = s
                }
            }
        }
        uiState.sessions.forEach { s ->
            if (s.archived && matchesHostScope(s.hostId) && s.id !in merged) {
                merged[s.id] = s
            }
        }
        val allArchived = merged.values.toMutableList()
        SidebarGroupingFallback.sortSessionsForSidebar(allArchived, uiState.sortOrder)
        allArchived
    }

    // Zeron canvas rule: a full-screen phone page sits on the pure canvas (colors.background);
    // only the flat tablet pane keeps the grey sidebar tone, and the inset tablet pane is a white card.
    val containerBg = when {
        !compactPane -> colors.background
        uiState.insetCards -> tokens.cardBg
        else -> colors.surfaceInset
    }
    val horizontalPad = if (compactPane) 12.dp else 16.dp

    val listState = rememberLazyListState(
        initialFirstVisibleItemIndex = uiState.sessionsScrollPosition.firstVisibleItemIndex.coerceAtLeast(0),
        initialFirstVisibleItemScrollOffset = uiState.sessionsScrollPosition.firstVisibleItemScrollOffset.coerceAtLeast(0),
    )
    val latestOnSaveScrollPosition by rememberUpdatedState(actions.onSaveSessionsScrollPosition)
    val captureScrollPosition: () -> Unit = {
        latestOnSaveScrollPosition(
            SessionsScrollPosition(
                firstVisibleItemIndex = listState.firstVisibleItemIndex,
                firstVisibleItemScrollOffset = listState.firstVisibleItemScrollOffset,
            ),
        )
    }
    val latestCaptureScrollPosition by rememberUpdatedState(captureScrollPosition)
    val scrollSavingActions = remember(actions, listState) {
        actions.copy(
            onOpenThread = { sessionId ->
                latestCaptureScrollPosition()
                actions.onOpenThread(sessionId)
            },
            onResumeNewSessionDraft = { projectKey ->
                latestCaptureScrollPosition()
                actions.onResumeNewSessionDraft(projectKey)
            },
            onStartDraftSession = { hostId, projectId, worktreeId ->
                latestCaptureScrollPosition()
                actions.onStartDraftSession(hostId, projectId, worktreeId)
            },
            onOpenArchivedSessions = {
                latestCaptureScrollPosition()
                actions.onOpenArchivedSessions()
            },
            onOpenApprovals = {
                latestCaptureScrollPosition()
                actions.onOpenApprovals()
            },
            onOpenPairing = {
                latestCaptureScrollPosition()
                actions.onOpenPairing()
            },
            onOpenNewSessionProjectPicker = {
                latestCaptureScrollPosition()
                actions.onOpenNewSessionProjectPicker()
            },
        )
    }

    LaunchedEffect(listState) {
        snapshotFlow { listState.isScrollInProgress }
            .distinctUntilChanged()
            .drop(1)
            .filter { !it }
            .collect {
                latestCaptureScrollPosition()
            }
    }
    DisposableEffect(listState) {
        onDispose {
            if (listState.layoutInfo.totalItemsCount > 0) {
                latestCaptureScrollPosition()
            }
        }
    }
    var lastScrollScope by remember {
        mutableStateOf(Triple(effectiveGroupMode, uiState.sessionFilter, effectiveHostFilter))
    }
    LaunchedEffect(effectiveGroupMode, uiState.sessionFilter, effectiveHostFilter) {
        val currentScope = Triple(effectiveGroupMode, uiState.sessionFilter, effectiveHostFilter)
        if (lastScrollScope != currentScope) {
            lastScrollScope = currentScope
            listState.scrollToItem(0)
        }
    }

    val statusBarTop = WindowInsets.statusBars.asPaddingValues().calculateTopPadding()
    val navBarBottom = WindowInsets.navigationBars.asPaddingValues().calculateBottomPadding()

    val scrolled by remember(listState) {
        derivedStateOf { listState.firstVisibleItemIndex > 0 || listState.firstVisibleItemScrollOffset > 0 }
    }

    val onNewThreadClick: () -> Unit = {
        openSwipeSessionId = null
        scrollSavingActions.onOpenNewSessionProjectPicker()
    }

    val isAppLocked = uiState.isAppConnectionLocked
    val topContentPadding = statusBarTop + 6.dp
    val bottomContentPadding = if (compactPane) {
        60.dp
    } else {
        SkeinFloatingChromeBottomPadding + 50.dp + navBarBottom
    }

    LaunchedEffect(effectiveGroupMode, isAppLocked, uiState.sessionFilter, effectiveHostFilter) {
        if (activeProjectDrag != null) {
            activeProjectDrag = null
        }
    }

    val projectDisplayGroups = if (effectiveGroupMode == SessionGroupMode.PROJECTS) {
        rawGroups.mapNotNull { group ->
            val sessionsInGroup = resolveGroupSessions(group)
            val isPinnedGroup = group.kind == ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED
            val registeredProject = if (isPinnedGroup) null else projectMap[group.projectId]
            if (!isPinnedGroup) {
                val groupHostId = registeredProject?.hostId?.ifBlank { group.hostId }
                    ?: group.hostId.ifBlank { sessionsInGroup.firstOrNull()?.hostId.orEmpty() }
                if (!matchesHostScope(groupHostId)) {
                    return@mapNotNull null
                }
            }
            val retainEmptyProject = registeredProject != null && uiState.sessionFilter == SessionFilter.ALL
            if (sessionsInGroup.isNotEmpty() || retainEmptyProject) {
                group to sessionsInGroup
            } else {
                null
            }
        }.distinctBy { it.first.key }
    } else {
        emptyList()
    }
    val isPartitionedAllHosts = effectiveGroupMode == SessionGroupMode.PROJECTS &&
        isMultiHost &&
        effectiveHostFilter.isEmpty()
    val pinnedProjectGroup = if (isPartitionedAllHosts) {
        projectDisplayGroups.firstOrNull {
            it.first.kind == ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED
        }
    } else {
        null
    }
    val visibleHostPartitions = if (isPartitionedAllHosts) {
        val nonPinnedGroups = projectDisplayGroups.filterNot {
            it.first.kind == ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED
        }
        hostScopeEntries.mapNotNull { entry ->
            val groupsForHost = nonPinnedGroups.mapNotNull { (group, groupSessions) ->
                val regProj = projectMap[group.projectId]
                if (regProj != null) {
                    val projHost = regProj.hostId.trim().ifEmpty { "host-local" }
                    if (projHost == entry.hostId) group to groupSessions else null
                } else if (group.hostId.isNotBlank()) {
                    if (group.hostId.trim() == entry.hostId) group to groupSessions else null
                } else {
                    val matchingSessions = groupSessions.filter {
                        it.hostId.trim().ifEmpty { "host-local" } == entry.hostId
                    }
                    if (matchingSessions.isNotEmpty()) group to matchingSessions else null
                }
            }
            if (uiState.sessionFilter == SessionFilter.ALL || groupsForHost.isNotEmpty()) {
                entry to groupsForHost
            } else {
                null
            }
        }
    } else {
        emptyList()
    }
    val reorderablePartitions = buildMap<Pair<String, String>, ProjectReorderPartition> {
        fun registerGroups(keyNamespace: String, groups: List<Pair<SidebarGroup, List<Session>>>) {
            val byHost = LinkedHashMap<String, MutableList<Pair<SidebarGroup, List<Session>>>>()
            for (pair in groups) {
                val g = pair.first
                if (g.kind == ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED) continue
                val proj = projectMap[g.projectId] ?: continue
                val normHostId = proj.hostId.trim().ifEmpty { "host-local" }
                byHost.getOrPut(normHostId) { mutableListOf() }.add(pair)
            }
            byHost.forEach { (normHostId, hostGroups) ->
                val order = hostGroups.map { it.first.projectId }
                if (order.size >= 2) {
                    val countMap = HashMap<String, Int>(hostGroups.size)
                    val groupKeyMap = HashMap<String, String>(hostGroups.size)
                    hostGroups.forEach { (g, sessList) ->
                        val draftKey = draftProjectStorageKey(g.projectId)
                        val hasDraft = uiState.sessionFilter == SessionFilter.ALL &&
                            uiState.newSessionDrafts[draftKey]?.let {
                                hasComposerDraftContent(it.prompt, it.attachments)
                            } == true
                        countMap[g.projectId] = sessList.size + if (hasDraft) 1 else 0
                        groupKeyMap[g.projectId] = g.key
                    }
                    val partition = ProjectReorderPartition(
                        hostId = normHostId,
                        keyNamespace = keyNamespace,
                        visibleOrder = order,
                        sessionCountByProjectId = countMap,
                        groupKeyByProjectId = groupKeyMap,
                    )
                    order.forEach { pid ->
                        put(keyNamespace to pid, partition)
                    }
                }
            }
        }
        if (effectiveGroupMode == SessionGroupMode.PROJECTS) {
            if (isPartitionedAllHosts) {
                visibleHostPartitions.forEach { (entry, groupsForHost) ->
                    registerGroups("hp:${entry.hostId}", groupsForHost)
                }
            } else {
                registerGroups("pj", projectDisplayGroups)
            }
        }
    }

    val haptics = LocalHapticFeedback.current
    val density = LocalDensity.current
    val trailingButtonsWidthPx = with(density) { (88.dp + horizontalPad).toPx() }
    val edgeZonePx = with(density) { 64.dp.toPx() }
    val maxAutoScrollStepPx = with(density) { 14.dp.toPx() }

    val latestReorderPartitions by rememberUpdatedState(reorderablePartitions)
    val latestProjectMap by rememberUpdatedState(projectMap)
    val latestProjects by rememberUpdatedState(uiState.projects)
    val latestCollapsedKeys by rememberUpdatedState(uiState.collapsedGroupKeys)
    val latestOnReorderProjects by rememberUpdatedState(actions.onReorderProjects)
    val latestTrailingButtonsWidthPx by rememberUpdatedState(trailingButtonsWidthPx)

    fun trySwapDraggedProject(drag: ActiveProjectDragState): ActiveProjectDragState {
        val layoutInfo = listState.layoutInfo
        val viewportStart = layoutInfo.viewportStartOffset
        val visibleHeaders = HashMap<String, ProjectHeaderGeometry>()
        for (info in layoutInfo.visibleItemsInfo) {
            val parsed = parseProjectHeaderKey(info.key) ?: continue
            if (parsed.first == drag.keyNamespace) {
                visibleHeaders[parsed.second] = ProjectHeaderGeometry(
                    projectId = parsed.second,
                    topPx = (info.offset - viewportStart).toFloat(),
                    heightPx = info.size.toFloat(),
                )
            }
        }
        val draggedTop = drag.pointerY - drag.grabOffsetY
        val draggedCenterY = draggedTop + drag.cardHeightPx * 0.5f
        val targetIdx = resolveProjectDragSwapTargetIndex(
            orderedIds = drag.currentVisibleOrder,
            draggedId = drag.projectId,
            draggedCenterY = draggedCenterY,
            visibleHeaders = visibleHeaders,
        ) ?: return drag
        val curIdx = drag.currentVisibleOrder.indexOf(drag.projectId)
        if (curIdx < 0 || targetIdx !in drag.currentVisibleOrder.indices || curIdx == targetIdx) {
            return drag
        }
        val swapped = SidebarGroupingFallback.reorderProjectIds(
            currentIds = drag.currentVisibleOrder,
            fromIndex = curIdx,
            toIndex = targetIdx,
        ) ?: return drag
        haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
        return drag.copy(currentVisibleOrder = swapped)
    }

    val isDraggingProject = activeProjectDrag != null
    LaunchedEffect(isDraggingProject) {
        if (!isDraggingProject) return@LaunchedEffect
        var lastFrameMs = withFrameMillis { it }
        while (true) {
            val frameMs = withFrameMillis { it }
            val dtScale = ((frameMs - lastFrameMs).coerceIn(1L, 48L) / 16f)
            lastFrameMs = frameMs
            val curDrag = activeProjectDrag ?: break
            val viewportHeight = listState.layoutInfo.viewportSize.height.toFloat()
            val delta = computeEdgeAutoScrollDeltaPx(
                pointerY = curDrag.pointerY,
                viewportHeight = viewportHeight,
                edgeZonePx = edgeZonePx,
                maxStepPx = maxAutoScrollStepPx * dtScale,
            )
            if (abs(delta) > 0.5f) {
                val consumed = listState.scrollBy(delta)
                if (abs(consumed) > 0.1f) {
                    val refreshed = activeProjectDrag ?: break
                    val updated = trySwapDraggedProject(refreshed)
                    if (updated !== refreshed) {
                        activeProjectDrag = updated
                    }
                }
            }
        }
    }

    val sessionAgeClock = remember { SessionAgeClockState(currentEpochMillis()) }
    LaunchedEffect(allUnarchived, uiState.digests, approvalsBySession, uiState.timelines, activeSubagentsByParent) {
        sessionAgeClock.nowEpochMs = currentEpochMillis()
        while (true) {
            val now = currentEpochMillis()
            var needsFastTick = false
            var hasAnyActive = false
            for (s in allUnarchived) {
                val digest = uiState.digests[s.id]
                val pending = approvalsBySession[s.id].orEmpty()
                val childSubs = activeSubagentsByParent[s.id].orEmpty()
                val isWaiting = s.status == ProtocolConstants.SESSION_WAITING_APPROVAL ||
                    pending.isNotEmpty() ||
                    s.unreadApprovals > 0 ||
                    childSubs.any { it.waitingApproval }
                if (isWaiting) {
                    hasAnyActive = true
                    val waitMs = effectiveSessionWaitingSinceEpochMillis(s, pending, childSubs)
                    if (waitMs != null && (now - waitMs) < 120_000L) {
                        needsFastTick = true
                        break
                    }
                } else if (isSessionEffectivelyRunning(s, uiState.timelines[s.id]) || childSubs.isNotEmpty()) {
                    hasAnyActive = true
                    val workMs = effectiveSessionWorkingSinceEpochMillis(s, uiState.timelines[s.id], childSubs)
                    if (workMs != null && (now - workMs) < 60_000L) {
                        needsFastTick = true
                        break
                    }
                } else if (!s.unread && s.status == ProtocolConstants.SESSION_IDLE) {
                    val tsMs = effectiveSessionCompletedAtEpochMillis(s, digest)
                    if (tsMs != null && (now - tsMs) < 60_000L) {
                        needsFastTick = true
                        break
                    }
                }
            }
            val nextDelayMs = when {
                needsFastTick -> 1_000L
                hasAnyActive -> 15_000L
                else -> 30_000L
            }
            delay(nextDelayMs)
            sessionAgeClock.nowEpochMs = currentEpochMillis()
        }
    }

    CompositionLocalProvider(LocalSessionAgeClock provides sessionAgeClock) {
    Box(
        modifier = modifier
            .fillMaxSize()
            .background(containerBg),
    ) {
        Column(modifier = Modifier.fillMaxSize()) {
            // Host Connection Status Card + Approvals Queue shortcut
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(
                        start = horizontalPad,
                        end = horizontalPad,
                        top = topContentPadding + 4.dp,
                        bottom = 4.dp,
                    ),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                SessionsHostStatusRow(
                    hosts = uiState.hosts,
                    liveHostCount = liveHostCount,
                    totalHostCount = totalHostCount,
                    expanded = hostDetailsExpanded && canExpandHosts,
                    canExpand = canExpandHosts,
                    activeFilterLabel = activeFilterHostLabel,
                    onClick = {
                        if (!canExpandHosts) {
                            scrollSavingActions.onOpenPairing()
                        } else {
                            hostDetailsExpanded = !hostDetailsExpanded
                        }
                    },
                    onReconnect = { hostId -> actions.onConnectHost(hostId) },
                    modifier = Modifier.weight(1f),
                )
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.Archive,
                    contentDescription = skeinString(SkeinStr.archived_sessions_open_cd),
                    onClick = scrollSavingActions.onOpenArchivedSessions,
                    size = 32.dp,
                    iconSize = 16.dp,
                )
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.CheckCircle,
                    contentDescription = skeinString(SkeinStr.approvals_action_open_cd),
                    onClick = scrollSavingActions.onOpenApprovals,
                    badgeCount = uiState.approvals.size,
                    size = 32.dp,
                    iconSize = 16.dp,
                )
            }

            AnimatedVisibility(
                visible = hostDetailsExpanded && canExpandHosts,
                enter = SkeinMotion.expandEnter(reducedMotion),
                exit = SkeinMotion.collapseExit(reducedMotion),
            ) {
                SessionsHostDetailsPanel(
                    hostScopeEntries = hostScopeEntries,
                    hostStateById = hostStateById,
                    effectiveHostFilter = effectiveHostFilter,
                    isMultiHost = isMultiHost,
                    horizontalPad = horizontalPad,
                    onSelectHostFilter = { hostId ->
                        actions.onSelectHostFilter(hostId)
                        hostDetailsExpanded = false
                    },
                    onReconnectHost = { hostId -> actions.onConnectHost(hostId) },
                    onManageHosts = {
                        hostDetailsExpanded = false
                        latestCaptureScrollPosition()
                        actions.onSelectTab(MainTab.HOSTS)
                    },
                )
            }

            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .pointerInput(effectiveGroupMode, isAppLocked) {
                        if (effectiveGroupMode != SessionGroupMode.PROJECTS || isAppLocked) return@pointerInput
                        awaitEachGesture {
                            val down = awaitFirstDown(requireUnconsumed = false)
                            val viewportWidth = size.width.toFloat()
                            if (down.position.x >= viewportWidth - latestTrailingButtonsWidthPx) {
                                return@awaitEachGesture
                            }
                            val layoutInfo = listState.layoutInfo
                            val viewportStart = layoutInfo.viewportStartOffset
                            val hitItem = layoutInfo.visibleItemsInfo.firstOrNull { info ->
                                val top = (info.offset - viewportStart).toFloat()
                                val bottom = top + info.size.toFloat()
                                down.position.y in top..bottom
                            } ?: return@awaitEachGesture
                            val parsedKey = parseProjectHeaderKey(hitItem.key) ?: return@awaitEachGesture
                            val partition = latestReorderPartitions[parsedKey] ?: return@awaitEachGesture
                            if (partition.visibleOrder.size < 2) return@awaitEachGesture
                            val project = latestProjectMap[parsedKey.second] ?: return@awaitEachGesture

                            val longPress = awaitLongPressOrCancellation(down.id) ?: return@awaitEachGesture
                            if ((longPress.position - down.position).getDistance() > viewConfiguration.touchSlop * 2f) {
                                return@awaitEachGesture
                            }
                            val latestLayout = listState.layoutInfo
                            val latestViewportStart = latestLayout.viewportStartOffset
                            val refreshedHit = latestLayout.visibleItemsInfo.firstOrNull { it.key == hitItem.key } ?: hitItem
                            val hitTop = (refreshedHit.offset - latestViewportStart).toFloat()
                            val hitHeight = refreshedHit.size.toFloat().coerceAtLeast(1f)
                            val grabOffsetY = (longPress.position.y - hitTop).coerceIn(0f, hitHeight)

                            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                            openSwipeSessionId = null

                            val groupKey = partition.groupKeyByProjectId[project.id] ?: "project:${project.id}"
                            activeProjectDrag = ActiveProjectDragState(
                                hostId = partition.hostId,
                                keyNamespace = partition.keyNamespace,
                                projectId = project.id,
                                project = project,
                                sessionCount = partition.sessionCountByProjectId[project.id] ?: 0,
                                collapsed = groupKey in latestCollapsedKeys,
                                initialVisibleOrder = partition.visibleOrder,
                                currentVisibleOrder = partition.visibleOrder,
                                pointerY = longPress.position.y,
                                grabOffsetY = grabOffsetY,
                                cardHeightPx = hitHeight,
                            )

                            var cancelled = false
                            try {
                                while (true) {
                                    val event = awaitPointerEvent(PointerEventPass.Initial)
                                    val change = event.changes.firstOrNull { it.id == down.id }
                                    if (change == null) {
                                        cancelled = true
                                        break
                                    }
                                    val wasCancelled = !change.pressed &&
                                        (change.isConsumed || event.type != PointerEventType.Release)
                                    change.consume()
                                    if (wasCancelled) {
                                        cancelled = true
                                        break
                                    }
                                    if (!change.pressed) {
                                        break
                                    }
                                    val curDrag = activeProjectDrag ?: break
                                    val movedDrag = curDrag.copy(pointerY = change.position.y)
                                    activeProjectDrag = trySwapDraggedProject(movedDrag)
                                }
                            } catch (ce: CancellationException) {
                                cancelled = true
                                throw ce
                            } finally {
                                val finalDrag = activeProjectDrag
                                activeProjectDrag = null
                                if (!cancelled &&
                                    finalDrag != null &&
                                    finalDrag.currentVisibleOrder != finalDrag.initialVisibleOrder
                                ) {
                                    val allHostIds = SidebarGroupingFallback
                                        .sortProjectsByManualOrderStable(latestProjects)
                                        .filter { it.hostId.trim().ifEmpty { "host-local" } == finalDrag.hostId }
                                        .map { it.id }
                                    val nextFullOrder = resolveFinalHostProjectOrderAfterDrag(
                                        allHostIds = allHostIds,
                                        initialVisibleOrder = finalDrag.initialVisibleOrder,
                                        currentVisibleOrder = finalDrag.currentVisibleOrder,
                                        draggedId = finalDrag.projectId,
                                    )
                                    if (nextFullOrder != null) {
                                        latestOnReorderProjects(
                                            finalDrag.project.hostId.ifBlank { finalDrag.hostId },
                                            nextFullOrder,
                                        )
                                    }
                                }
                            }
                        }
                    },
            ) {
                LazyColumn(
                    state = listState,
                    userScrollEnabled = !isAppLocked && activeProjectDrag == null,
                    modifier = Modifier
                        .fillMaxSize()
                        .skeinDisabledGrayscale(disabled = isAppLocked),
                    contentPadding = PaddingValues(
                        top = 0.dp,
                        bottom = bottomContentPadding,
                    ),
                ) {
                // Compact single-row toolbar: Group/Sort dropdown + flat RadiusMD status filter chips (48dp touch targets)
                item(key = "toolbar-filters") {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState())
                        .padding(horizontal = horizontalPad),
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    SkeinGroupSortTrigger(
                        activeMode = effectiveGroupMode,
                        activeSort = uiState.sortOrder,
                        onSelectMode = actions.onSetGroupMode,
                        onSelectSort = actions.onSetSortOrder,
                    )
                    SessionsFlatFilterChip(
                        label = skeinString(SkeinStr.sessions_filter_all),
                        selected = uiState.sessionFilter == SessionFilter.ALL,
                        onClick = { actions.onSelectSessionFilter(SessionFilter.ALL) },
                    )
                    SessionsFlatFilterChip(
                        label = skeinString(SkeinStr.sessions_filter_needs_approval),
                        selected = uiState.sessionFilter == SessionFilter.NEEDS_APPROVAL,
                        onClick = { actions.onSelectSessionFilter(SessionFilter.NEEDS_APPROVAL) },
                        count = needsApprovalBadgeCount,
                    )
                    SessionsFlatFilterChip(
                        label = skeinString(SkeinStr.sessions_filter_running),
                        selected = uiState.sessionFilter == SessionFilter.RUNNING,
                        onClick = { actions.onSelectSessionFilter(SessionFilter.RUNNING) },
                        count = runningBadgeCount,
                    )
                    SessionsFlatFilterChip(
                        label = skeinString(SkeinStr.sessions_filter_idle),
                        selected = uiState.sessionFilter == SessionFilter.IDLE,
                        onClick = { actions.onSelectSessionFilter(SessionFilter.IDLE) },
                    )
                }
            }

            when (effectiveGroupMode) {
                SessionGroupMode.ATTENTION -> {
                    val orderedUnarchived = rawGroups
                        .flatMap { resolveGroupSessions(it, includeArchived = false) }
                        .distinctBy { it.id }
                    val pinnedList = orderedUnarchived.filter { it.pinned }
                    val unpinnedList = orderedUnarchived.filterNot { it.pinned }
                    val needsYouList = unpinnedList.filter { s ->
                        val subRollup = rollupParentActiveSubagents(activeSubagentsByParent, s.id)
                        val hasAppr = approvalsBySession[s.id].orEmpty().isNotEmpty() ||
                            s.unreadApprovals > 0 ||
                            subRollup.waitingApproval
                        val effStatus = SidebarGroupingFallback.effectiveStatusForBucket(
                            s,
                            uiState.timelines[s.id],
                            subRollup.count > 0,
                        )
                        SidebarGroupingFallback.sessionStatusBucket(effStatus, hasAppr) == ProtocolConstants.SIDEBAR_STATUS_NEEDS_YOU
                    }
                    val workingList = unpinnedList.filter { s ->
                        val subRollup = rollupParentActiveSubagents(activeSubagentsByParent, s.id)
                        val hasAppr = approvalsBySession[s.id].orEmpty().isNotEmpty() ||
                            s.unreadApprovals > 0 ||
                            subRollup.waitingApproval
                        val effStatus = SidebarGroupingFallback.effectiveStatusForBucket(
                            s,
                            uiState.timelines[s.id],
                            subRollup.count > 0,
                        )
                        SidebarGroupingFallback.sessionStatusBucket(effStatus, hasAppr) == ProtocolConstants.SIDEBAR_STATUS_WORKING
                    }
                    val readyList = unpinnedList.filter { s ->
                        val subRollup = rollupParentActiveSubagents(activeSubagentsByParent, s.id)
                        val hasAppr = approvalsBySession[s.id].orEmpty().isNotEmpty() ||
                            s.unreadApprovals > 0 ||
                            subRollup.waitingApproval
                        val effStatus = SidebarGroupingFallback.effectiveStatusForBucket(
                            s,
                            uiState.timelines[s.id],
                            subRollup.count > 0,
                        )
                        SidebarGroupingFallback.sessionStatusBucket(effStatus, hasAppr) == ProtocolConstants.SIDEBAR_STATUS_SETTLED
                    }

                    if (uiState.projects.isEmpty() && uiState.sessions.isEmpty() && visibleNewSessionDrafts.isEmpty() && !uiState.projectModalDismissedEmpty) {
                        item(key = "empty-onboarding") {
                            Box(modifier = Modifier.padding(horizontal = horizontalPad, vertical = Space2)) {
                                EmptyProjectOnboardingCard(
                                    onOpenProject = actions.onOpenProjectModal,
                                    onDismiss = { actions.onCloseProjectModal(true) },
                                    compactPane = compactPane,
                                )
                            }
                        }
                    } else {
                        if (visibleNewSessionDrafts.isNotEmpty()) {
                            skeinNewSessionDraftSectionItems(
                                keyPrefix = "att-draft",
                                drafts = visibleNewSessionDrafts,
                                activeDraftProjectKey = activeDraftProjectKey,
                                selectedSessionId = selectedSessionId,
                                actions = scrollSavingActions,
                                projectMap = projectMap,
                                hostNames = hostNames,
                                horizontalPad = horizontalPad,
                                containerBg = containerBg,
                                onBeforeOpenMenu = { openSwipeSessionId = null },
                            )
                        }

                        // Bucket 0: Pinned (collapsible)
                        if (pinnedList.isNotEmpty()) {
                            item(key = "header-pinned") {
                                SkeinSectionHeader(
                                    title = skeinString(SkeinStr.sidebar_section_pinned),
                                    count = pinnedList.size,
                                    accentColor = colors.activeControlTint,
                                    collapsed = !pinnedExpanded,
                                    onToggle = { actions.onToggleGroupCollapsed("attention:pinned") },
                                    leadingIcon = {
                                        Icon(
                                            imageVector = Icons.Filled.PushPin,
                                            contentDescription = null,
                                            tint = colors.activeControlTint,
                                            modifier = Modifier.size(13.dp),
                                        )
                                    },
                                    modifier = Modifier.animateItem(),
                                )
                            }
                            if (pinnedExpanded) {
                                skeinSessionBucketItems(
                                    keyPrefix = "pin",
                                    sessions = pinnedList,
                                    uiState = uiState,
                                    actions = scrollSavingActions,
                                    projectMap = projectMap,
                                    hostNames = hostNames,
                                    approvalsBySession = approvalsBySession,
                                    activeSubagentsByParent = activeSubagentsByParent,
                                    selectedSessionId = selectedSessionId,
                                    compactPane = compactPane,
                                    horizontalPad = horizontalPad,
                                    showProjectBadge = true,
                                    enableSwipeArchive = true,
                                    openSwipeSessionId = openSwipeSessionId,
                                    onOpenSwipeSessionChange = { openSwipeSessionId = it },
                                    onRequestRename = {
                                        openSwipeSessionId = null
                                        renamingSession = it
                                    },
                                    onRequestDelete = {
                                        openSwipeSessionId = null
                                        deleteConfirmState.request(it)
                                    },
                                )
                            }
                        }

                        // Bucket 1: Needs You
                        if (needsYouList.isNotEmpty()) {
                            item(key = "header-needs-you") {
                                val hasError = needsYouList.any { it.status == ProtocolConstants.SESSION_ERROR }
                                SkeinSectionHeader(
                                    title = stripParenCount(
                                        skeinString(SkeinStr.sidebar_bucket_needs_you, needsYouList.size),
                                    ),
                                    count = needsYouList.size,
                                    accentColor = if (hasError) tokens.statusFailed else tokens.statusApproval,
                                    modifier = Modifier.animateItem(),
                                    trailing = {
                                        TextButton(
                                            onClick = {
                                                openSwipeSessionId = null
                                                val curIdx = needsYouList.indexOfFirst { it.id == selectedSessionId }
                                                val nextIdx = if (curIdx >= 0) (curIdx + 1) % needsYouList.size else 0
                                                scrollSavingActions.onOpenThread(needsYouList[nextIdx].id)
                                            },
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 2.dp),
                                            modifier = Modifier.defaultMinSize(minHeight = 32.dp),
                                        ) {
                                            Text(
                                                text = skeinString(SkeinStr.sidebar_jump_needs_you),
                                                color = colors.activeControlTint,
                                                style = MaterialTheme.typography.labelMedium,
                                                fontWeight = FontWeight.SemiBold,
                                            )
                                        }
                                    },
                                )
                            }
                            skeinSessionBucketItems(
                                keyPrefix = "ny",
                                sessions = needsYouList,
                                uiState = uiState,
                                actions = scrollSavingActions,
                                projectMap = projectMap,
                                hostNames = hostNames,
                                approvalsBySession = approvalsBySession,
                                activeSubagentsByParent = activeSubagentsByParent,
                                selectedSessionId = selectedSessionId,
                                compactPane = compactPane,
                                horizontalPad = horizontalPad,
                                showProjectBadge = true,
                                enableSwipeArchive = true,
                                openSwipeSessionId = openSwipeSessionId,
                                onOpenSwipeSessionChange = { openSwipeSessionId = it },
                                onRequestRename = {
                                    openSwipeSessionId = null
                                    renamingSession = it
                                },
                                onRequestDelete = {
                                    openSwipeSessionId = null
                                    deleteConfirmState.request(it)
                                },
                            )
                        }

                        // Bucket 2: Working (collapsible)
                        if (workingList.isNotEmpty()) {
                            item(key = "header-working") {
                                SkeinSectionHeader(
                                    title = stripParenCount(
                                        skeinString(SkeinStr.sidebar_bucket_working, workingList.size),
                                    ),
                                    count = workingList.size,
                                    accentColor = tokens.statusWorking,
                                    collapsed = !workingExpanded,
                                    onToggle = { actions.onToggleGroupCollapsed("attention:working") },
                                    modifier = Modifier.animateItem(),
                                )
                            }
                            if (workingExpanded) {
                                skeinSessionBucketItems(
                                    keyPrefix = "wk",
                                    sessions = workingList,
                                    uiState = uiState,
                                    actions = scrollSavingActions,
                                    projectMap = projectMap,
                                    hostNames = hostNames,
                                    approvalsBySession = approvalsBySession,
                                    activeSubagentsByParent = activeSubagentsByParent,
                                    selectedSessionId = selectedSessionId,
                                    compactPane = compactPane,
                                    horizontalPad = horizontalPad,
                                    showProjectBadge = true,
                                    enableSwipeArchive = true,
                                    openSwipeSessionId = openSwipeSessionId,
                                    onOpenSwipeSessionChange = { openSwipeSessionId = it },
                                    onRequestRename = {
                                        openSwipeSessionId = null
                                        renamingSession = it
                                    },
                                    onRequestDelete = {
                                        openSwipeSessionId = null
                                        deleteConfirmState.request(it)
                                    },
                                )
                            }
                        }

                        // Bucket 3: Ready (collapsible)
                        if (readyList.isNotEmpty()) {
                            item(key = "header-ready") {
                                SkeinSectionHeader(
                                    title = stripParenCount(
                                        skeinString(SkeinStr.sidebar_bucket_ready, readyList.size),
                                    ),
                                    count = readyList.size,
                                    accentColor = colors.textMuted,
                                    collapsed = !readyExpanded,
                                    onToggle = { actions.onToggleGroupCollapsed("attention:ready") },
                                    modifier = Modifier.animateItem(),
                                )
                            }
                            if (readyExpanded) {
                                skeinSessionBucketItems(
                                    keyPrefix = "rd",
                                    sessions = readyList,
                                    uiState = uiState,
                                    actions = scrollSavingActions,
                                    projectMap = projectMap,
                                    hostNames = hostNames,
                                    approvalsBySession = approvalsBySession,
                                    activeSubagentsByParent = activeSubagentsByParent,
                                    selectedSessionId = selectedSessionId,
                                    compactPane = compactPane,
                                    horizontalPad = horizontalPad,
                                    showProjectBadge = true,
                                    enableSwipeArchive = true,
                                    openSwipeSessionId = openSwipeSessionId,
                                    onOpenSwipeSessionChange = { openSwipeSessionId = it },
                                    onRequestRename = {
                                        openSwipeSessionId = null
                                        renamingSession = it
                                    },
                                    onRequestDelete = {
                                        openSwipeSessionId = null
                                        deleteConfirmState.request(it)
                                    },
                                )
                            }
                        }

                        if (visibleNewSessionDrafts.isEmpty() && pinnedList.isEmpty() && needsYouList.isEmpty() && workingList.isEmpty() && readyList.isEmpty()) {
                            item(key = "all-clear") {
                                SkeinEmptyState(
                                    icon = Icons.Outlined.Forum,
                                    title = skeinString(SkeinStr.sidebar_all_clear),
                                    body = skeinString(SkeinStr.sessions_empty),
                                    mascot = if (compactPane && selectedSessionId == null) null else SkeinMascot.Empty,
                                )
                            }
                        }

                        // Bucket 4: Collapsible Archived Drawer
                        if (archivedSessions.isNotEmpty() || uiState.showArchivedSessions) {
                            item(key = "header-archived") {
                                SkeinSectionHeader(
                                    title = skeinString(SkeinStr.sidebar_archived_badge),
                                    accentColor = tokens.statusMuted,
                                    collapsed = !uiState.showArchivedSessions,
                                    onToggle = { actions.onSetShowArchivedSessions(!uiState.showArchivedSessions) },
                                    modifier = Modifier.animateItem(),
                                )
                            }
                            if (uiState.showArchivedSessions) {
                                skeinSessionBucketItems(
                                    keyPrefix = "ar",
                                    sessions = archivedSessions,
                                    uiState = uiState,
                                    actions = scrollSavingActions,
                                    projectMap = projectMap,
                                    hostNames = hostNames,
                                    approvalsBySession = approvalsBySession,
                                    activeSubagentsByParent = activeSubagentsByParent,
                                    selectedSessionId = selectedSessionId,
                                    compactPane = compactPane,
                                    horizontalPad = horizontalPad,
                                    showProjectBadge = true,
                                    enableSwipeArchive = false,
                                    openSwipeSessionId = openSwipeSessionId,
                                    onOpenSwipeSessionChange = { openSwipeSessionId = it },
                                    onRequestRename = {
                                        openSwipeSessionId = null
                                        renamingSession = it
                                    },
                                    onRequestDelete = {
                                        openSwipeSessionId = null
                                        deleteConfirmState.request(it)
                                    },
                                )
                            }
                        }
                    }
                }

                SessionGroupMode.PROJECTS,
                SessionGroupMode.HOST,
                -> {
                    val pinnedGroup = pinnedProjectGroup
                    val renderedProjectDraftKeys = projectDisplayGroups.mapNotNull { (group, _) ->
                        if (group.kind != ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED && group.projectId in projectMap) {
                            draftProjectStorageKey(group.projectId)
                        } else {
                            null
                        }
                    }.toHashSet()
                    val orphanProjectDrafts = visibleNewSessionDrafts.filterNot { it.key in renderedProjectDraftKeys }
                    val isProjectsViewEmpty = if (isPartitionedAllHosts) {
                        pinnedGroup == null && visibleHostPartitions.isEmpty() && orphanProjectDrafts.isEmpty()
                    } else {
                        projectDisplayGroups.isEmpty() && orphanProjectDrafts.isEmpty()
                    }

                    if (uiState.projects.isEmpty() && uiState.sessions.isEmpty() && visibleNewSessionDrafts.isEmpty() && !uiState.projectModalDismissedEmpty && !isMultiHost) {
                        item(key = "projects-empty") {
                            Box(modifier = Modifier.padding(horizontal = horizontalPad, vertical = Space2)) {
                                EmptyProjectOnboardingCard(
                                    onOpenProject = actions.onOpenProjectModal,
                                    onDismiss = { actions.onCloseProjectModal(true) },
                                    compactPane = compactPane,
                                )
                            }
                        }
                    } else if (isProjectsViewEmpty) {
                        val showSelectedHostEmpty = !isPartitionedAllHosts &&
                            effectiveHostFilter.isNotEmpty() &&
                            uiState.sessionFilter == SessionFilter.ALL
                        val selectedHostEntry = if (showSelectedHostEmpty) {
                            hostScopeEntries.firstOrNull { it.hostId == effectiveHostFilter }
                        } else {
                            null
                        }
                        item(key = if (showSelectedHostEmpty) "host-scope-empty:$effectiveHostFilter" else "all-clear-proj") {
                            val selectedHostTitle = selectedHostEntry?.let { localizedHostScopeName(it) }
                                ?: (hostNames[effectiveHostFilter] ?: effectiveHostFilter)
                            SkeinEmptyState(
                                icon = if (showSelectedHostEmpty) Icons.Outlined.FolderOpen else Icons.Outlined.Forum,
                                title = skeinString(
                                    if (showSelectedHostEmpty) SkeinStr.sidebar_host_empty_projects else SkeinStr.sidebar_all_clear,
                                ),
                                body = if (showSelectedHostEmpty) selectedHostTitle else skeinString(SkeinStr.sessions_empty),
                                mascot = if (compactPane && selectedSessionId == null) null else SkeinMascot.Empty,
                                action = if (showSelectedHostEmpty) {
                                    {
                                        Button(
                                            onClick = { actions.onOpenProjectModalForHost(effectiveHostFilter) },
                                            shape = RoundedCornerShape(10.dp),
                                            colors = skeinPrimaryButtonColors(),
                                            contentPadding = PaddingValues(horizontal = 16.dp, vertical = 10.dp),
                                            modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                                        ) {
                                            Icon(
                                                imageVector = Icons.Outlined.Add,
                                                contentDescription = null,
                                                modifier = Modifier.size(16.dp),
                                            )
                                            Spacer(Modifier.width(6.dp))
                                            Text(
                                                text = skeinString(SkeinStr.sidebar_host_open_project, selectedHostTitle),
                                                style = MaterialTheme.typography.labelLarge,
                                                fontWeight = FontWeight.SemiBold,
                                                maxLines = 1,
                                                softWrap = false,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                        }
                                    }
                                } else {
                                    null
                                },
                            )
                        }
                    } else if (isPartitionedAllHosts) {
                        if (orphanProjectDrafts.isNotEmpty()) {
                            skeinNewSessionDraftSectionItems(
                                keyPrefix = "proj-part-draft",
                                drafts = orphanProjectDrafts,
                                activeDraftProjectKey = activeDraftProjectKey,
                                selectedSessionId = selectedSessionId,
                                actions = scrollSavingActions,
                                projectMap = projectMap,
                                hostNames = hostNames,
                                horizontalPad = horizontalPad,
                                containerBg = containerBg,
                                onBeforeOpenMenu = { openSwipeSessionId = null },
                            )
                        }
                        // All Hosts + PROJECTS mode: Pinned first, then collapsible Host Partition Headers
                        if (pinnedGroup != null) {
                            skeinProjectGroupItems(
                                groups = listOf(pinnedGroup),
                                keyNamespace = "pj",
                                uiState = uiState,
                                actions = scrollSavingActions,
                                projectMap = projectMap,
                                hostNames = hostNames,
                                approvalsBySession = approvalsBySession,
                                activeSubagentsByParent = activeSubagentsByParent,
                                selectedSessionId = selectedSessionId,
                                compactPane = compactPane,
                                horizontalPad = horizontalPad,
                                containerBg = containerBg,
                                openSwipeSessionId = openSwipeSessionId,
                                onOpenSwipeSessionChange = { openSwipeSessionId = it },
                                onRequestRename = {
                                    openSwipeSessionId = null
                                    renamingSession = it
                                },
                                onRequestDelete = {
                                    openSwipeSessionId = null
                                    deleteConfirmState.request(it)
                                },
                                activeProjectDrag = activeProjectDrag,
                                reorderablePartitions = reorderablePartitions,
                            )
                        }

                        visibleHostPartitions.forEachIndexed { partIdx, (entry, groupsForHost) ->
                            val hostCollapseKey = "host:${entry.hostId}"
                            val isHostCollapsed = hostCollapseKey in uiState.collapsedGroupKeys
                            item(key = "host-part-hdr:${entry.hostId}") {
                                HostPartitionSectionHeader(
                                    entry = entry,
                                    collapsed = isHostCollapsed,
                                    horizontalPad = horizontalPad,
                                    showTopDivider = partIdx > 0 || pinnedGroup != null,
                                    onToggle = { actions.onToggleGroupCollapsed(hostCollapseKey) },
                                    onOpenProject = { actions.onOpenProjectModalForHost(entry.hostId) },
                                    modifier = Modifier.animateItem(),
                                )
                            }

                            if (!isHostCollapsed) {
                                if (groupsForHost.isEmpty()) {
                                    item(key = "host-part-empty:${entry.hostId}") {
                                        val hostTitle = localizedHostScopeName(entry)
                                        Box(
                                            modifier = Modifier
                                                .animateItem()
                                                .fillMaxWidth()
                                                .padding(horizontal = horizontalPad, vertical = 2.dp),
                                        ) {
                                            SkeinSegmentedRow(
                                                shape = RoundedCornerShape(10.dp),
                                                containerColor = Color.Transparent,
                                                selectedContainerColor = tokens.insetSidebarSelectedBg,
                                                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 10.dp),
                                                modifier = Modifier.defaultMinSize(minHeight = 48.dp),
                                                onClick = { actions.onOpenProjectModalForHost(entry.hostId) },
                                            ) {
                                                Row(
                                                    modifier = Modifier.fillMaxWidth(),
                                                    verticalAlignment = Alignment.CenterVertically,
                                                    horizontalArrangement = Arrangement.SpaceBetween,
                                                ) {
                                                    Text(
                                                        text = skeinString(SkeinStr.sidebar_host_empty_projects),
                                                        color = colors.textMuted,
                                                        style = MaterialTheme.typography.bodySmall,
                                                    )
                                                    Icon(
                                                        imageVector = Icons.Outlined.Add,
                                                        contentDescription = skeinString(SkeinStr.sidebar_host_open_project, hostTitle),
                                                        tint = colors.activeControlTint,
                                                        modifier = Modifier.size(16.dp),
                                                    )
                                                }
                                            }
                                        }
                                    }
                                } else {
                                    skeinProjectGroupItems(
                                        groups = groupsForHost,
                                        keyNamespace = "hp:${entry.hostId}",
                                        uiState = uiState,
                                        actions = scrollSavingActions,
                                        projectMap = projectMap,
                                        hostNames = hostNames,
                                        approvalsBySession = approvalsBySession,
                                        activeSubagentsByParent = activeSubagentsByParent,
                                        selectedSessionId = selectedSessionId,
                                        compactPane = compactPane,
                                        horizontalPad = horizontalPad,
                                        containerBg = containerBg,
                                        openSwipeSessionId = openSwipeSessionId,
                                        onOpenSwipeSessionChange = { openSwipeSessionId = it },
                                        onRequestRename = {
                                            openSwipeSessionId = null
                                            renamingSession = it
                                        },
                                        onRequestDelete = {
                                            openSwipeSessionId = null
                                            deleteConfirmState.request(it)
                                        },
                                        activeProjectDrag = activeProjectDrag,
                                        reorderablePartitions = reorderablePartitions,
                                    )
                                }
                            }
                        }
                    } else {
                        if (orphanProjectDrafts.isNotEmpty()) {
                            skeinNewSessionDraftSectionItems(
                                keyPrefix = "proj-orphan-draft",
                                drafts = orphanProjectDrafts,
                                activeDraftProjectKey = activeDraftProjectKey,
                                selectedSessionId = selectedSessionId,
                                actions = scrollSavingActions,
                                projectMap = projectMap,
                                hostNames = hostNames,
                                horizontalPad = horizontalPad,
                                containerBg = containerBg,
                                onBeforeOpenMenu = { openSwipeSessionId = null },
                            )
                        }
                        skeinProjectGroupItems(
                            groups = projectDisplayGroups,
                            keyNamespace = "pj",
                            uiState = uiState,
                            actions = scrollSavingActions,
                            projectMap = projectMap,
                            hostNames = hostNames,
                            approvalsBySession = approvalsBySession,
                            activeSubagentsByParent = activeSubagentsByParent,
                            selectedSessionId = selectedSessionId,
                            compactPane = compactPane,
                            horizontalPad = horizontalPad,
                            containerBg = containerBg,
                            openSwipeSessionId = openSwipeSessionId,
                            onOpenSwipeSessionChange = { openSwipeSessionId = it },
                            onRequestRename = {
                                openSwipeSessionId = null
                                renamingSession = it
                            },
                            onRequestDelete = {
                                openSwipeSessionId = null
                                deleteConfirmState.request(it)
                            },
                            activeProjectDrag = activeProjectDrag,
                            reorderablePartitions = reorderablePartitions,
                        )
                    }
                }

                SessionGroupMode.STATUS,
                SessionGroupMode.HARNESS,
                -> {
                    val displayGroups = rawGroups.mapNotNull { group ->
                        val sessionsInGroup = resolveGroupSessions(group)
                        if (sessionsInGroup.isNotEmpty()) group to sessionsInGroup else null
                    }.distinctBy { it.first.key }

                    if (uiState.projects.isEmpty() && uiState.sessions.isEmpty() && visibleNewSessionDrafts.isEmpty() && !uiState.projectModalDismissedEmpty) {
                        item(key = "grouped-empty-onboarding") {
                            Box(modifier = Modifier.padding(horizontal = horizontalPad, vertical = Space2)) {
                                EmptyProjectOnboardingCard(
                                    onOpenProject = actions.onOpenProjectModal,
                                    onDismiss = { actions.onCloseProjectModal(true) },
                                    compactPane = compactPane,
                                )
                            }
                        }
                    } else if (displayGroups.isEmpty() && visibleNewSessionDrafts.isEmpty()) {
                        item(key = "all-clear-grouped") {
                            SkeinEmptyState(
                                icon = Icons.Outlined.Forum,
                                title = skeinString(SkeinStr.sidebar_all_clear),
                                body = skeinString(SkeinStr.sessions_empty),
                                mascot = if (compactPane && selectedSessionId == null) null else SkeinMascot.Empty,
                            )
                        }
                    } else {
                        if (visibleNewSessionDrafts.isNotEmpty()) {
                            skeinNewSessionDraftSectionItems(
                                keyPrefix = "grp-draft",
                                drafts = visibleNewSessionDrafts,
                                activeDraftProjectKey = activeDraftProjectKey,
                                selectedSessionId = selectedSessionId,
                                actions = scrollSavingActions,
                                projectMap = projectMap,
                                hostNames = hostNames,
                                horizontalPad = horizontalPad,
                                containerBg = containerBg,
                                onBeforeOpenMenu = { openSwipeSessionId = null },
                            )
                        }
                        displayGroups.forEachIndexed { groupIdx, (group, groupSessions) ->
                            val groupKey = group.key.ifBlank { "idx-$groupIdx" }
                            val isCollapsed = group.key in uiState.collapsedGroupKeys
                            item(key = "sec-hdr:$groupKey") {
                                if (group.kind == ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED) {
                                    SkeinClassifiedGroupHeader(
                                        title = skeinString(SkeinStr.sidebar_section_pinned),
                                        count = groupSessions.size,
                                        collapsed = isCollapsed,
                                        horizontalPad = horizontalPad,
                                        onToggle = { actions.onToggleGroupCollapsed(group.key) },
                                        accentColor = colors.activeControlTint,
                                        leadingIcon = {
                                            Icon(
                                                imageVector = Icons.Filled.PushPin,
                                                contentDescription = null,
                                                tint = colors.activeControlTint,
                                                modifier = Modifier.size(13.dp),
                                            )
                                        },
                                        modifier = Modifier.animateItem(),
                                    )
                                } else {
                                    when (effectiveGroupMode) {
                                        SessionGroupMode.STATUS -> {
                                            val dotColor = when (group.label) {
                                                ProtocolConstants.SIDEBAR_STATUS_NEEDS_YOU ->
                                                    if (groupSessions.any { it.status == ProtocolConstants.SESSION_ERROR }) {
                                                        tokens.statusFailed
                                                    } else {
                                                        tokens.statusApproval
                                                    }
                                                ProtocolConstants.SIDEBAR_STATUS_WORKING -> tokens.statusWorking
                                                else -> tokens.statusDone
                                            }
                                            SkeinClassifiedGroupHeader(
                                                title = localizedStatusBucketLabel(group.label),
                                                count = groupSessions.size,
                                                collapsed = isCollapsed,
                                                horizontalPad = horizontalPad,
                                                onToggle = { actions.onToggleGroupCollapsed(group.key) },
                                                accentColor = dotColor,
                                                statusDotColor = dotColor,
                                                modifier = Modifier.animateItem(),
                                            )
                                        }

                                        else -> {
                                            val harnessKey = group.harness.ifBlank { group.label }
                                            SkeinClassifiedGroupHeader(
                                                title = localizedHarnessGroupLabel(harnessKey),
                                                count = groupSessions.size,
                                                collapsed = isCollapsed,
                                                horizontalPad = horizontalPad,
                                                onToggle = { actions.onToggleGroupCollapsed(group.key) },
                                                leadingIcon = {
                                                    CompositionLocalProvider(LocalContentColor provides colors.textMuted) {
                                                        BrandLogo(
                                                            brand = resolveHarnessBrand(harnessKey),
                                                            size = 14.dp,
                                                        )
                                                    }
                                                },
                                                modifier = Modifier.animateItem(),
                                            )
                                        }
                                    }
                                }
                            }

                            if (!isCollapsed) {
                                skeinSessionBucketItems(
                                    keyPrefix = "grp:$groupKey",
                                    sessions = groupSessions,
                                    uiState = uiState,
                                    actions = scrollSavingActions,
                                    projectMap = projectMap,
                                    hostNames = hostNames,
                                    approvalsBySession = approvalsBySession,
                                    activeSubagentsByParent = activeSubagentsByParent,
                                    selectedSessionId = selectedSessionId,
                                    compactPane = compactPane,
                                    horizontalPad = horizontalPad,
                                    showProjectBadge = true,
                                    enableSwipeArchive = true,
                                    openSwipeSessionId = openSwipeSessionId,
                                    onOpenSwipeSessionChange = { openSwipeSessionId = it },
                                    onRequestRename = {
                                        openSwipeSessionId = null
                                        renamingSession = it
                                    },
                                    onRequestDelete = {
                                        openSwipeSessionId = null
                                        deleteConfirmState.request(it)
                                    },
                                    treeConnected = true,
                                    containerBg = containerBg,
                                )
                            }
                        }
                    }
                }

                SessionGroupMode.RECENT -> {
                    val recentSessions = rawGroups.flatMap { resolveGroupSessions(it) }.distinctBy { it.id }
                    if (uiState.projects.isEmpty() && uiState.sessions.isEmpty() && visibleNewSessionDrafts.isEmpty() && !uiState.projectModalDismissedEmpty) {
                        item(key = "recent-empty-onboarding") {
                            Box(modifier = Modifier.padding(horizontal = horizontalPad, vertical = Space2)) {
                                EmptyProjectOnboardingCard(
                                    onOpenProject = actions.onOpenProjectModal,
                                    onDismiss = { actions.onCloseProjectModal(true) },
                                    compactPane = compactPane,
                                )
                            }
                        }
                    } else if (recentSessions.isEmpty() && visibleNewSessionDrafts.isEmpty()) {
                        item(key = "all-clear-recent") {
                            SkeinEmptyState(
                                icon = Icons.Outlined.Forum,
                                title = skeinString(SkeinStr.sidebar_all_clear),
                                body = skeinString(SkeinStr.sessions_empty),
                                mascot = if (compactPane && selectedSessionId == null) null else SkeinMascot.Empty,
                            )
                        }
                    } else {
                        if (visibleNewSessionDrafts.isNotEmpty()) {
                            skeinNewSessionDraftSectionItems(
                                keyPrefix = "recent-draft",
                                drafts = visibleNewSessionDrafts,
                                activeDraftProjectKey = activeDraftProjectKey,
                                selectedSessionId = selectedSessionId,
                                actions = scrollSavingActions,
                                projectMap = projectMap,
                                hostNames = hostNames,
                                horizontalPad = horizontalPad,
                                containerBg = containerBg,
                                onBeforeOpenMenu = { openSwipeSessionId = null },
                            )
                        }
                        if (recentSessions.isNotEmpty()) {
                            item(key = "recent-spacer") {
                                Spacer(Modifier.height(6.dp))
                            }
                            skeinSessionBucketItems(
                                keyPrefix = "recent",
                                sessions = recentSessions,
                                uiState = uiState,
                                actions = scrollSavingActions,
                                projectMap = projectMap,
                                hostNames = hostNames,
                                approvalsBySession = approvalsBySession,
                                activeSubagentsByParent = activeSubagentsByParent,
                                selectedSessionId = selectedSessionId,
                                compactPane = compactPane,
                                horizontalPad = horizontalPad,
                                showProjectBadge = true,
                                enableSwipeArchive = true,
                                openSwipeSessionId = openSwipeSessionId,
                                onOpenSwipeSessionChange = { openSwipeSessionId = it },
                                onRequestRename = {
                                    openSwipeSessionId = null
                                    renamingSession = it
                                },
                                onRequestDelete = {
                                    openSwipeSessionId = null
                                    deleteConfirmState.request(it)
                                },
                            )
                        }
                    }
                }
            }
                }

                activeProjectDrag?.let { drag ->
                    val viewportHeightPx = listState.layoutInfo.viewportSize.height.toFloat()
                    val maxTopPx = (viewportHeightPx - drag.cardHeightPx).coerceAtLeast(0f)
                    val cardTopPx = (drag.pointerY - drag.grabOffsetY).coerceIn(0f, maxTopPx)
                    FloatingDraggedProjectCard(
                        dragState = drag,
                        horizontalPad = horizontalPad,
                        modifier = Modifier
                            .align(Alignment.TopStart)
                            .offset { IntOffset(0, cardTopPx.roundToInt()) },
                    )
                }
            }
        }

        // Status bar fade scrim as list scrolls cleanly under status bar
        SkeinStatusBarScrim(scrolled = scrolled, color = containerBg)

        // Search + action row: [ Search Box ... ] [ Open Project ] [ New Session (rightmost) ]
        // Docked on a hairline-topped slab in the tablet pane; on phones it floats with no slab
        // above the floating bottom tab pill, so its controls are made opaque against the list.
        val searchFieldBg = tokens.sliderTrackBg.compositeOver(containerBg)
        val openProjectBg = tokens.secondaryBtnBg.compositeOver(containerBg)
        Column(
            modifier = Modifier
                .align(Alignment.BottomCenter)
                .fillMaxWidth()
                .then(
                    if (compactPane) {
                        Modifier.background(colors.headerBg.copy(alpha = 0.96f))
                    } else {
                        Modifier
                            .navigationBarsPadding()
                            .padding(bottom = SkeinBottomNavBarFootprint + SearchActionBarNavGap)
                    },
                )
                .skeinDisabledGrayscale(disabled = isAppLocked),
        ) {
            if (compactPane) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(0.5.dp)
                        .background(tokens.hairlineBorder),
                )
            }
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .then(if (compactPane) Modifier.padding(bottom = 4.dp) else Modifier)
                    .height(SearchActionBarHeight)
                    .padding(horizontal = horizontalPad, vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(7.dp),
            ) {
                SkeinCompactSurface(
                    onClick = {
                        openSwipeSessionId = null
                        actions.onOpenQuickPicker()
                    },
                    shape = RoundedCornerShape(9.dp),
                    color = searchFieldBg,
                    contentColor = colors.textMuted,
                    pressedScale = 0.99f,
                    modifier = Modifier
                        .weight(1f)
                        .height(32.dp),
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxSize()
                            .padding(horizontal = 10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.Search,
                            contentDescription = null,
                            tint = colors.textMuted,
                            modifier = Modifier.size(15.dp),
                        )
                        Text(
                            text = skeinString(SkeinStr.sidebar_search_placeholder),
                            style = MaterialTheme.typography.bodyMedium.copy(fontSize = 13.sp),
                            color = colors.textMuted,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f),
                        )
                    }
                }

                SkeinCompactSurface(
                    onClick = actions.onOpenProjectModal,
                    shape = RoundedCornerShape(9.dp),
                    color = openProjectBg,
                    contentColor = colors.text,
                    modifier = Modifier.size(32.dp),
                ) {
                    Box(
                        modifier = Modifier.fillMaxSize(),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.CreateNewFolder,
                            contentDescription = skeinString(SkeinStr.sidebar_open_project),
                            tint = colors.text,
                            modifier = Modifier.size(15.dp),
                        )
                    }
                }

                SkeinCompactSurface(
                    onClick = onNewThreadClick,
                    shape = RoundedCornerShape(9.dp),
                    color = tokens.primaryBtnBg,
                    contentColor = tokens.primaryBtnText,
                    modifier = Modifier.size(32.dp),
                ) {
                    Box(
                        modifier = Modifier.fillMaxSize(),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.Edit,
                            contentDescription = skeinString(SkeinStr.new_thread_picker_action_desc),
                            tint = tokens.primaryBtnText,
                            modifier = Modifier.size(15.dp),
                        )
                    }
                }
            }
        }
    }
    }

    // Rename Thread Dialog (triggered from long-press context menu)
    renamingSession?.let { target ->
        RenameSessionDialog(
            currentTitle = target.title,
            onDismiss = { renamingSession = null },
            onSave = { newTitle ->
                actions.onRenameSession(target.id, newTitle)
                renamingSession = null
            },
        )
    }

    // Delete Session Confirmation Dialog (triggered from long-press context menu)
    deleteConfirmState.pendingSession?.let { target ->
        DeleteSessionConfirmDialog(
            sessionTitle = target.title.ifBlank { target.id },
            onDismiss = { deleteConfirmState.cancel() },
            onConfirm = { deleteConfirmState.confirm(actions.onDeleteSession) },
        )
    }
}

private fun LazyListScope.skeinNewSessionDraftSectionItems(
    keyPrefix: String,
    drafts: List<Map.Entry<String, DraftSessionState>>,
    activeDraftProjectKey: String?,
    selectedSessionId: String?,
    actions: SkeinUiActions,
    projectMap: Map<String, Project>,
    hostNames: Map<String, String>,
    horizontalPad: Dp,
    containerBg: Color,
    onBeforeOpenMenu: () -> Unit,
) {
    if (drafts.isEmpty()) return
    item(key = "$keyPrefix-header") {
        SkeinSectionHeader(
            title = skeinString(SkeinStr.sidebar_draft_section),
            count = drafts.size,
            accentColor = SkeinTheme.tokens.statusFailed,
            modifier = Modifier.animateItem(),
        )
    }
    itemsIndexed(drafts, key = { idx, entry -> "$keyPrefix:${entry.key.ifBlank { "idx-$idx" }}" }) { index, (projectKey, draft) ->
        val project = projectMap[draft.projectId]
        val projectName = project?.name.orEmpty()
            .ifBlank { hostNames[draft.hostId] ?: draft.hostId }
        val shape = skeinSegmentShape(index, drafts.size, outer = 12.dp, inner = 0.dp)
        val showDivider = index < drafts.lastIndex
        val isSelectedDraft = selectedSessionId == null && activeDraftProjectKey == projectKey
        Box(
            modifier = Modifier
                .animateItem()
                .padding(horizontal = horizontalPad)
                .skeinInsetGroupBorder(
                    index = index,
                    count = drafts.size,
                    outerRadius = 12.dp,
                    borderColor = SkeinTheme.tokens.hairlineBorder,
                ),
        ) {
            SkeinNewSessionDraftRow(
                draft = draft,
                projectName = projectName,
                projectIconPngBase64 = project?.iconPngBase64.orEmpty(),
                projectIconHash = project?.iconHash.orEmpty(),
                shape = shape,
                showBottomDivider = showDivider,
                selected = isSelectedDraft,
                showProjectBadge = true,
                containerColor = SkeinTheme.cardBg,
                selectedContainerColor = SkeinTheme.tokens.insetSidebarSelectedBg,
                surfaceBackdropColor = if (containerBg.alpha > 0f) containerBg else SkeinTheme.colors.surfaceInset,
                onClick = {
                    onBeforeOpenMenu()
                    actions.onResumeNewSessionDraft(projectKey)
                },
                onBeforeOpenMenu = onBeforeOpenMenu,
                onDiscard = { actions.onDiscardNewSessionDraft(projectKey) },
            )
        }
    }
}

private fun LazyListScope.skeinProjectGroupItems(
    groups: List<Pair<SidebarGroup, List<Session>>>,
    keyNamespace: String,
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    projectMap: Map<String, Project>,
    hostNames: Map<String, String>,
    approvalsBySession: Map<String, List<ApprovalRequest>>,
    activeSubagentsByParent: Map<String, List<ActiveSubagentItem>> = emptyMap(),
    selectedSessionId: String?,
    compactPane: Boolean,
    horizontalPad: Dp,
    containerBg: Color,
    openSwipeSessionId: String?,
    onOpenSwipeSessionChange: (String?) -> Unit,
    onRequestRename: (Session) -> Unit,
    onRequestDelete: (Session) -> Unit,
    activeProjectDrag: ActiveProjectDragState? = null,
    reorderablePartitions: Map<Pair<String, String>, ProjectReorderPartition> = emptyMap(),
) {
    val effectiveGroups = if (activeProjectDrag != null && activeProjectDrag.keyNamespace == keyNamespace) {
        applyVisibleProjectOrderToGroups(groups, activeProjectDrag.currentVisibleOrder)
    } else {
        groups
    }
    val allHostProjectIdsCache = HashMap<String, List<String>>()
    fun fullHostProjectIds(normHostId: String): List<String> =
        allHostProjectIdsCache.getOrPut(normHostId) {
            SidebarGroupingFallback.sortProjectsByManualOrderStable(uiState.projects)
                .filter { it.hostId.trim().ifEmpty { "host-local" } == normHostId }
                .map { it.id }
        }

    effectiveGroups.forEachIndexed { groupIdx, (group, groupSessions) ->
        val groupKey = group.key.ifBlank { "idx-$groupIdx" }
        val namespacedKey = "$keyNamespace:$groupKey"
        val isCollapsed = group.key in uiState.collapsedGroupKeys
        val isPinnedGroup = group.kind == ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED
        val registeredProject = if (isPinnedGroup) null else projectMap[group.projectId]
        val isBeingDragged = registeredProject != null &&
            activeProjectDrag != null &&
            activeProjectDrag.keyNamespace == keyNamespace &&
            activeProjectDrag.projectId == registeredProject.id
        val projectDraftKey = registeredProject?.let { draftProjectStorageKey(it.id) }
        val projectDraft = if (registeredProject != null && projectDraftKey != null && uiState.sessionFilter == SessionFilter.ALL) {
            uiState.newSessionDrafts[projectDraftKey]?.takeIf { hasComposerDraftContent(it.prompt, it.attachments) }
        } else {
            null
        }
        val activeDraftKey = uiState.draftSession?.let { draftProjectStorageKey(it.projectId) }

        if (isPinnedGroup) {
            item(key = "proj-pinned-hdr:$namespacedKey") {
                val colors = SkeinTheme.colors
                SkeinClassifiedGroupHeader(
                    title = skeinString(SkeinStr.sidebar_section_pinned),
                    count = groupSessions.size,
                    collapsed = isCollapsed,
                    horizontalPad = horizontalPad,
                    onToggle = { actions.onToggleGroupCollapsed(group.key) },
                    accentColor = colors.activeControlTint,
                    leadingIcon = {
                        Icon(
                            imageVector = Icons.Filled.PushPin,
                            contentDescription = null,
                            tint = colors.activeControlTint,
                            modifier = Modifier.size(13.dp),
                        )
                    },
                    modifier = Modifier.animateItem(),
                )
            }
        } else if (registeredProject != null) {
            val partition = reorderablePartitions[keyNamespace to registeredProject.id]
            val visibleOrder = partition?.visibleOrder.orEmpty()
            val visibleIdx = if (visibleOrder.size >= 2) visibleOrder.indexOf(registeredProject.id) else -1
            val canMoveUp = visibleIdx > 0
            val canMoveDown = visibleIdx in 0 until (visibleOrder.size - 1)
            val normHostId = partition?.hostId ?: registeredProject.hostId.trim().ifEmpty { "host-local" }
            val targetHostId = registeredProject.hostId.ifBlank { normHostId }
            item(key = "proj-hdr:$namespacedKey") {
                ProjectSectionHeader(
                    project = registeredProject,
                    sessionCount = groupSessions.size + if (projectDraft != null) 1 else 0,
                    collapsed = isCollapsed,
                    horizontalPad = horizontalPad,
                    onToggle = { actions.onToggleGroupCollapsed(group.key) },
                    onNewDraft = {
                        actions.onStartDraftSession(registeredProject.hostId, registeredProject.id, "")
                    },
                    onRefreshWorktrees = {
                        actions.onRefreshWorktrees(registeredProject.hostId, registeredProject.id)
                        if (registeredProject.isGit) {
                            actions.onRefreshBranches(registeredProject.hostId, registeredProject.id)
                        } else {
                            actions.onLoadWorkspaceArtifacts(
                                registeredProject.hostId,
                                registeredProject.id,
                                "",
                                "",
                                "",
                            )
                        }
                    },
                    onRemoveProject = {
                        actions.onRemoveProject(registeredProject.hostId, registeredProject.id)
                    },
                    isBeingDragged = isBeingDragged,
                    canMoveUp = canMoveUp,
                    canMoveDown = canMoveDown,
                    onMoveUp = if (canMoveUp) {
                        {
                            resolveProjectMenuMoveOrder(
                                allHostIds = fullHostProjectIds(normHostId),
                                visibleOrder = visibleOrder,
                                projectId = registeredProject.id,
                                targetVisibleIndex = visibleIdx - 1,
                            )?.let { nextOrder ->
                                actions.onReorderProjects(targetHostId, nextOrder)
                            }
                        }
                    } else {
                        null
                    },
                    onMoveDown = if (canMoveDown) {
                        {
                            resolveProjectMenuMoveOrder(
                                allHostIds = fullHostProjectIds(normHostId),
                                visibleOrder = visibleOrder,
                                projectId = registeredProject.id,
                                targetVisibleIndex = visibleIdx + 1,
                            )?.let { nextOrder ->
                                actions.onReorderProjects(targetHostId, nextOrder)
                            }
                        }
                    } else {
                        null
                    },
                    onMoveToTop = if (canMoveUp) {
                        {
                            resolveProjectMenuMoveOrder(
                                allHostIds = fullHostProjectIds(normHostId),
                                visibleOrder = visibleOrder,
                                projectId = registeredProject.id,
                                targetVisibleIndex = 0,
                            )?.let { nextOrder ->
                                actions.onReorderProjects(targetHostId, nextOrder)
                            }
                        }
                    } else {
                        null
                    },
                    modifier = Modifier.animateItem(),
                )
            }
        } else {
            item(key = "proj-orphan-hdr:$namespacedKey") {
                val colors = SkeinTheme.colors
                val orphanTitle = if (group.projectId.isBlank() || group.projectId == "unassigned") {
                    skeinString(SkeinStr.sidebar_no_project)
                } else {
                    group.label.ifBlank { group.projectId }
                }
                SkeinSectionHeader(
                    title = orphanTitle,
                    count = groupSessions.size,
                    accentColor = colors.textMuted,
                    collapsed = isCollapsed,
                    onToggle = { actions.onToggleGroupCollapsed(group.key) },
                    modifier = Modifier.animateItem(),
                )
            }
        }

        if (!isCollapsed && !isBeingDragged) {
            if (registeredProject != null && projectDraftKey != null && projectDraft != null) {
                item(key = "proj-draft:$namespacedKey:$projectDraftKey") {
                    val isSelectedDraft = selectedSessionId == null && activeDraftKey == projectDraftKey
                    Row(
                        modifier = Modifier
                            .animateItem()
                            .fillMaxWidth()
                            .padding(horizontal = horizontalPad)
                            .height(IntrinsicSize.Min),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        SkeinTreeConnector(
                            isLast = groupSessions.isEmpty(),
                            elbowOffsetY = 18.dp,
                            modifier = Modifier
                                .width(24.dp)
                                .fillMaxHeight(),
                        )
                        Box(
                            modifier = Modifier
                                .weight(1f)
                                .padding(vertical = 1.dp),
                        ) {
                            SkeinNewSessionDraftRow(
                                draft = projectDraft,
                                projectName = registeredProject.name,
                                projectIconPngBase64 = registeredProject.iconPngBase64,
                                projectIconHash = registeredProject.iconHash,
                                shape = RoundedCornerShape(8.dp),
                                showBottomDivider = false,
                                selected = isSelectedDraft,
                                showProjectBadge = false,
                                containerColor = Color.Transparent,
                                selectedContainerColor = if (compactPane) {
                                    SkeinTheme.tokens.sidebarSelectedBg
                                } else {
                                    SkeinTheme.tokens.insetSidebarSelectedBg
                                },
                                surfaceBackdropColor = if (containerBg.alpha > 0f) containerBg else SkeinTheme.colors.surfaceInset,
                                onClick = {
                                    if (openSwipeSessionId != null) {
                                        onOpenSwipeSessionChange(null)
                                    }
                                    actions.onResumeNewSessionDraft(projectDraftKey)
                                },
                                onBeforeOpenMenu = {
                                    if (openSwipeSessionId != null) {
                                        onOpenSwipeSessionChange(null)
                                    }
                                },
                                onDiscard = { actions.onDiscardNewSessionDraft(projectDraftKey) },
                            )
                        }
                    }
                }
            }
            if (groupSessions.isEmpty() && projectDraft == null && registeredProject != null) {
                item(key = "proj-empty:$namespacedKey") {
                    val colors = SkeinTheme.colors
                    val tokens = SkeinTheme.tokens
                    Row(
                        modifier = Modifier
                            .animateItem()
                            .fillMaxWidth()
                            .padding(horizontal = horizontalPad)
                            .height(IntrinsicSize.Min),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        SkeinTreeConnector(
                            isLast = true,
                            elbowOffsetY = 20.dp,
                            modifier = Modifier
                                .width(24.dp)
                                .fillMaxHeight(),
                        )
                        Box(
                            modifier = Modifier
                                .weight(1f)
                                .padding(vertical = 2.dp),
                        ) {
                            SkeinSegmentedRow(
                                shape = RoundedCornerShape(8.dp),
                                containerColor = Color.Transparent,
                                selectedContainerColor = tokens.insetSidebarSelectedBg,
                                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 10.dp),
                                onClick = {
                                    actions.onStartDraftSession(registeredProject.hostId, registeredProject.id, "")
                                },
                            ) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.SpaceBetween,
                                ) {
                                    Text(
                                        text = skeinString(SkeinStr.sidebar_project_empty_threads),
                                        color = colors.textMuted,
                                        style = MaterialTheme.typography.bodySmall,
                                    )
                                    Icon(
                                        imageVector = Icons.Outlined.Add,
                                        contentDescription = skeinString(SkeinStr.sidebar_new_thread),
                                        tint = colors.activeControlTint,
                                        modifier = Modifier.size(16.dp),
                                    )
                                }
                            }
                        }
                    }
                }
            } else {
                skeinSessionBucketItems(
                    keyPrefix = namespacedKey,
                    sessions = groupSessions,
                    uiState = uiState,
                    actions = actions,
                    projectMap = projectMap,
                    hostNames = hostNames,
                    approvalsBySession = approvalsBySession,
                    activeSubagentsByParent = activeSubagentsByParent,
                    selectedSessionId = selectedSessionId,
                    compactPane = compactPane,
                    horizontalPad = horizontalPad,
                    showProjectBadge = isPinnedGroup || registeredProject == null,
                    enableSwipeArchive = true,
                    openSwipeSessionId = openSwipeSessionId,
                    onOpenSwipeSessionChange = onOpenSwipeSessionChange,
                    onRequestRename = onRequestRename,
                    onRequestDelete = onRequestDelete,
                    treeConnected = true,
                    containerBg = containerBg,
                )
            }
        }
    }
}

private fun LazyListScope.skeinSessionBucketItems(
    keyPrefix: String,
    sessions: List<Session>,
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    projectMap: Map<String, Project>,
    hostNames: Map<String, String>,
    approvalsBySession: Map<String, List<ApprovalRequest>>,
    activeSubagentsByParent: Map<String, List<ActiveSubagentItem>> = emptyMap(),
    selectedSessionId: String?,
    compactPane: Boolean,
    horizontalPad: Dp,
    showProjectBadge: Boolean,
    enableSwipeArchive: Boolean,
    openSwipeSessionId: String?,
    onOpenSwipeSessionChange: (String?) -> Unit,
    onRequestRename: (Session) -> Unit,
    onRequestDelete: (Session) -> Unit,
    treeConnected: Boolean = false,
    containerBg: Color = Color.Transparent,
) {
    val bucketKeys = buildUniqueLazyKeys(sessions) { idx, s ->
        "$keyPrefix:${s.id.ifBlank { "idx-$idx" }}"
    }
    val treeRows = buildSidebarTreeRows(
        sessions.map { SidebarTreeNode(id = it.id, parentSessionId = it.parentSessionId) },
    )
    val allKnownSessions = uiState.sessions + uiState.archivedSessions
    val childHarnessesByParent = buildMap<String, MutableList<String>> {
        uiState.sessions
            .filter { it.parentSessionId.isNotBlank() && it.parentSessionId != it.id }
            .sortedWith(compareBy<Session>({ it.createdAt }, { it.id }))
            .forEach { child ->
                val h = canonicalHarnessKind(effectiveLastTurnHarness(child))
                if (h.isNotEmpty()) {
                    val list = getOrPut(child.parentSessionId.trim()) { mutableListOf() }
                    if (h !in list) list.add(h)
                }
            }
    }
    itemsIndexed(sessions, key = { idx, _ -> bucketKeys[idx] }) { index, session ->
        val treeMeta = treeRows.getOrElse(index) {
            SidebarTreeRowMeta(
                depth = 0,
                nestedUnderParent = false,
                hasNestedChildren = false,
                outerStemContinues = index < sessions.lastIndex,
                isLastBranch = index == sessions.lastIndex,
            )
        }
        val parentDisplayTitle = if (session.parentSessionId.isNotBlank()) {
            resolveParentLineage(session = session, sessions = allKnownSessions)?.displayTitle.orEmpty()
        } else {
            ""
        }
        val shape = if (treeConnected) {
            RoundedCornerShape(8.dp)
        } else {
            skeinSegmentShape(index, sessions.size, outer = 12.dp, inner = 0.dp)
        }
        val showDivider = !treeConnected && index < sessions.lastIndex
        val pendingApprovals = approvalsBySession[session.id].orEmpty()
        val pendingApproval = pendingApprovals.firstOrNull()
            ?: uiState.digests[session.id]?.pendingApproval
        val subRollup = rollupParentActiveSubagents(activeSubagentsByParent, session.id)
        val activeSubHarnesses = activeSubagentsByParent[session.id].orEmpty()
            .mapNotNull { canonicalHarnessKind(it.harness).takeIf { h -> h.isNotEmpty() } }
        val rowExtraHarnesses = if (activeSubHarnesses.isEmpty()) {
            childHarnessesByParent[session.id].orEmpty()
        } else {
            (childHarnessesByParent[session.id].orEmpty() + activeSubHarnesses).distinct()
        }
        val project = projectMap[session.projectId]
        val projectName = project?.name.orEmpty()
            .ifBlank { hostNames[session.hostId] ?: session.hostId }
        val branch = resolveSourceBranch(session, uiState)
        val overlapCount = maxOf(
            uiState.overlapsForSession(session.id).size,
            uiState.digests[session.id]?.overlapCount ?: 0,
        )
        val canSwipeArchive = enableSwipeArchive && !session.archived
        val isRenameRevealed = openSwipeSessionId == session.id
        val isSelected = session.id == selectedSessionId
        val resolvedSwipeBg = if (treeConnected) {
            if (isSelected) {
                // Mirror the row's selectedContainerColor so the tone never jumps mid-swipe.
                if (compactPane) SkeinTheme.tokens.sidebarSelectedBg else SkeinTheme.tokens.insetSidebarSelectedBg
            } else if (containerBg.alpha > 0f) {
                containerBg
            } else {
                SkeinTheme.colors.surfaceInset
            }
        } else {
            SkeinTheme.cardBg
        }

        val rowChildSubagents = activeSubagentsByParent[session.id].orEmpty()
        val rowWaitingSinceMs = effectiveSessionWaitingSinceEpochMillis(
            session = session,
            approvals = pendingApprovals,
            childSubagents = rowChildSubagents,
        )
        val rowWorkingSinceMs = effectiveSessionWorkingSinceEpochMillis(
            session = session,
            timeline = uiState.timelines[session.id],
            childSubagents = rowChildSubagents,
        )
        val rowContent: @Composable () -> Unit = {
            SwipeableSkeinSessionRow(
                sessionId = session.id,
                shape = shape,
                enableSwipeArchive = canSwipeArchive,
                isRenameRevealed = isRenameRevealed,
                onRenameRevealedChange = { revealed ->
                    if (revealed) {
                        onOpenSwipeSessionChange(session.id)
                    } else if (openSwipeSessionId == session.id) {
                        onOpenSwipeSessionChange(null)
                    }
                },
                onRename = {
                    onOpenSwipeSessionChange(null)
                    onRequestRename(session)
                },
                onArchive = {
                    onOpenSwipeSessionChange(null)
                    actions.onArchiveSession(session.id, true)
                },
                isArchived = session.archived,
                onReactivate = {
                    onOpenSwipeSessionChange(null)
                    actions.onArchiveSession(session.id, false)
                },
                isPinned = session.pinned && !session.archived,
                onTogglePin = {
                    onOpenSwipeSessionChange(null)
                    actions.onSetSessionPinned(session.id, !session.pinned)
                },
                swipeForegroundBg = resolvedSwipeBg,
            ) { isSwipeRevealedOrOffset, isSwipeOffset, onDismissSwipe ->
                SkeinSessionRow(
                    session = session,
                    digest = uiState.digests[session.id],
                    extraHarnesses = rowExtraHarnesses,
                    projectName = projectName,
                    projectIconPngBase64 = project?.iconPngBase64.orEmpty(),
                    projectIconHash = project?.iconHash.orEmpty(),
                    branch = branch,
                    overlapCount = overlapCount,
                    pendingApproval = pendingApproval,
                    pendingApprovalCount = maxOf(pendingApprovals.size, session.unreadApprovals),
                    activeSubagentCount = subRollup.count,
                    subagentNeedsApproval = subRollup.waitingApproval,
                    subagentApprovalCount = subRollup.approvalCount,
                    waitingSinceEpochMs = rowWaitingSinceMs,
                    workingSinceEpochMs = rowWorkingSinceMs,
                    waitingEscalationEnabled = uiState.waitingEscalationEnabled,
                    shape = if (isSwipeOffset) RectangleShape else shape,
                    showBottomDivider = showDivider,
                    selected = isSelected,
                    showProjectBadge = showProjectBadge,
                    lineageDepth = treeMeta.depth,
                    parentDisplayTitle = parentDisplayTitle,
                    showInlineNestedConnector = !treeConnected && treeMeta.nestedUnderParent,
                    isLastInlineNestedBranch = treeMeta.isLastBranch,
                    hasInlineNestedChildren = !treeConnected && treeMeta.hasNestedChildren,
                    isEffectivelyRunning = isSessionEffectivelyRunning(session, uiState.timelines[session.id]),
                    containerColor = if (treeConnected) Color.Transparent else SkeinTheme.cardBg,
                    selectedContainerColor = if (treeConnected) {
                        if (compactPane) SkeinTheme.tokens.sidebarSelectedBg else SkeinTheme.tokens.insetSidebarSelectedBg
                    } else {
                        SkeinTheme.tokens.insetSidebarSelectedBg
                    },
                    surfaceBackdropColor = if (containerBg.alpha > 0f) containerBg else SkeinTheme.colors.surfaceInset,
                    onClick = {
                        if (isSwipeRevealedOrOffset) {
                            onDismissSwipe()
                        } else {
                            if (openSwipeSessionId != null) {
                                onOpenSwipeSessionChange(null)
                            }
                            actions.onOpenThread(session.id)
                        }
                    },
                    onBeforeOpenMenu = {
                        if (openSwipeSessionId != null) {
                            onOpenSwipeSessionChange(null)
                        }
                    },
                    onRename = { onRequestRename(session) },
                    onTogglePin = { actions.onSetSessionPinned(session.id, !session.pinned) },
                    onToggleArchive = { actions.onArchiveSession(session.id, !session.archived) },
                    onSleep = { actions.onSleepSession(session.id) },
                    onToggleUnread = { actions.onSetSessionUnread(session.id, !session.unread) },
                    onToggleMute = { actions.onSetSessionMuted(session.id, !session.muted) },
                    onDelete = { onRequestDelete(session) },
                    savedDraft = uiState.sessionDrafts[session.id],
                    onDiscardDraft = if (session.id in uiState.sessionDrafts) {
                        { actions.onDiscardSessionDraft(session.id) }
                    } else {
                        null
                    },
                )
            }
        }

        if (treeConnected) {
            val parentStubColor = SkeinTheme.tokens.statusPlan.copy(alpha = 0.55f)
            Row(
                modifier = Modifier
                    .animateItem()
                    .fillMaxWidth()
                    .padding(horizontal = horizontalPad)
                    .height(IntrinsicSize.Min)
                    .then(
                        if (!treeMeta.nestedUnderParent && treeMeta.hasNestedChildren) {
                            Modifier.drawWithContent {
                                drawContent()
                                val strokePx = 1.dp.toPx()
                                val stubX = 24.dp.toPx() + 9.dp.toPx()
                                val startY = 32.dp.toPx().coerceIn(0f, size.height)
                                if (startY < size.height) {
                                    drawLine(
                                        color = parentStubColor,
                                        start = Offset(stubX, startY),
                                        end = Offset(stubX, size.height),
                                        strokeWidth = strokePx,
                                        cap = StrokeCap.Butt,
                                    )
                                }
                            }
                        } else {
                            Modifier
                        },
                    ),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (treeMeta.nestedUnderParent) {
                    SkeinNestedTreeConnector(
                        showOuterRail = true,
                        outerStemContinues = treeMeta.outerStemContinues,
                        isLastSubChild = treeMeta.isLastBranch,
                        elbowOffsetY = 16.dp,
                        modifier = Modifier
                            .width(42.dp)
                            .fillMaxHeight(),
                    )
                } else {
                    SkeinTreeConnector(
                        isLast = treeMeta.isLastBranch,
                        elbowOffsetY = 18.dp,
                        modifier = Modifier
                            .width(24.dp)
                            .fillMaxHeight(),
                    )
                }
                Box(
                    modifier = Modifier
                        .weight(1f)
                        .padding(vertical = 1.dp),
                ) {
                    rowContent()
                }
            }
        } else {
            Box(
                modifier = Modifier
                    .animateItem()
                    .padding(horizontal = horizontalPad)
                    .skeinInsetGroupBorder(
                        index = index,
                        count = sessions.size,
                        outerRadius = 12.dp,
                        borderColor = SkeinTheme.tokens.hairlineBorder,
                    ),
            ) {
                rowContent()
            }
        }
    }
}

@Composable
private fun SessionsHostStatusRow(
    hosts: List<HostState>,
    liveHostCount: Int,
    totalHostCount: Int,
    expanded: Boolean,
    canExpand: Boolean,
    activeFilterLabel: String?,
    onClick: () -> Unit,
    onReconnect: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val activeConnectingHost = hosts.firstOrNull { it.isConnectingOrSyncing }
    val isConnectingOrSyncing = activeConnectingHost != null
    val firstOfflineHost = if (!isConnectingOrSyncing && liveHostCount == 0) hosts.firstOrNull() else null

    val statusText = when {
        activeConnectingHost != null -> {
            val hostName = activeConnectingHost.host.name.ifBlank { activeConnectingHost.host.id }
            val base = if (hostName.isNotBlank()) {
                skeinString(SkeinStr.sessions_host_connecting_named, hostName)
            } else {
                skeinString(SkeinStr.sessions_host_connecting)
            }
            if (activeConnectingHost.isSyncing && activeConnectingHost.syncTargetSeq > 0L) {
                "$base · ${activeConnectingHost.syncLocalSeq}/${activeConnectingHost.syncTargetSeq}"
            } else {
                base
            }
        }
        liveHostCount == 1 && totalHostCount == 1 -> {
            val liveHost = hosts.first()
            val liveHostName = liveHost.host.name.ifBlank { liveHost.host.id }
            skeinString(SkeinStr.sessions_host_online_named, liveHostName)
        }
        liveHostCount > 0 -> {
            skeinString(SkeinStr.sessions_host_online_count, liveHostCount, totalHostCount)
        }
        firstOfflineHost != null -> {
            val firstHostName = firstOfflineHost.host.name.ifBlank { firstOfflineHost.host.id }
            skeinString(SkeinStr.sessions_host_offline_named, firstHostName)
        }
        else -> skeinString(SkeinStr.sessions_host_none)
    }

    val statusTextColor = when {
        isConnectingOrSyncing -> tokens.statusApproval
        liveHostCount > 0 -> colors.text
        else -> colors.textMuted
    }
    val borderColor by animateColorAsState(
        targetValue = if (expanded) colors.activeControlTint.copy(alpha = 0.45f) else tokens.hairlineBorder,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "host-status-row-border",
    )

    SkeinCompactSurface(
        onClick = onClick,
        shape = RoundedCornerShape(10.dp),
        color = SkeinTheme.cardBg,
        contentColor = statusTextColor,
        border = BorderStroke(if (expanded) 1.dp else 0.5.dp, borderColor),
        pressedScale = 0.99f,
        modifier = modifier
            .fillMaxWidth()
            .height(32.dp),
    ) {
        Row(
            modifier = Modifier
                .fillMaxSize()
                .padding(horizontal = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(7.dp),
        ) {
            if (isConnectingOrSyncing) {
                BraidedThinkingIndicator(
                    color = tokens.statusApproval,
                    modifier = Modifier.size(width = 14.dp, height = 10.dp),
                )
            } else {
                Box(
                    modifier = Modifier
                        .size(6.dp)
                        .clip(CircleShape)
                        .background(if (liveHostCount > 0) tokens.statusDone else tokens.statusMuted),
                )
            }

            Text(
                text = statusText,
                style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.sp),
                fontWeight = if (liveHostCount > 0 || isConnectingOrSyncing) FontWeight.Medium else FontWeight.Normal,
                color = statusTextColor,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )

            if (!expanded && firstOfflineHost != null && firstOfflineHost.host.id.isNotBlank()) {
                SkeinCompactSurface(
                    onClick = { onReconnect(firstOfflineHost.host.id) },
                    shape = RoundedCornerShape(6.dp),
                    color = tokens.secondaryBtnBg,
                    contentColor = colors.activeControlTint,
                    pressedScale = 0.96f,
                ) {
                    Text(
                        text = skeinString(SkeinStr.hosts_reconnect),
                        style = MaterialTheme.typography.labelMedium.copy(fontSize = 11.5.sp),
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        softWrap = false,
                        modifier = Modifier.padding(horizontal = 8.dp, vertical = 3.dp),
                    )
                }
            }

            if (!activeFilterLabel.isNullOrBlank()) {
                Box(
                    modifier = Modifier
                        .clip(RoundedCornerShape(6.dp))
                        .background(tokens.menuSelectedBg)
                        .padding(horizontal = 6.dp, vertical = 2.dp),
                ) {
                    Text(
                        text = activeFilterLabel,
                        color = colors.activeControlTint,
                        style = MaterialTheme.typography.labelSmall.copy(fontSize = 11.sp),
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.widthIn(max = 96.dp),
                    )
                }
            }

            if (!canExpand) {
                Icon(
                    imageVector = Icons.AutoMirrored.Outlined.KeyboardArrowRight,
                    contentDescription = null,
                    tint = colors.textMuted,
                    modifier = Modifier.size(14.dp),
                )
            } else {
                val chevronRotation by animateFloatAsState(
                    targetValue = if (expanded) 180f else 0f,
                    animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
                    label = "host-status-chevron",
                )
                Icon(
                    imageVector = Icons.Outlined.ExpandMore,
                    contentDescription = skeinString(SkeinStr.sidebar_host_toggle_details_cd),
                    tint = if (expanded) colors.activeControlTint else colors.textMuted,
                    modifier = Modifier
                        .size(16.dp)
                        .rotate(chevronRotation),
                )
            }
        }
    }
}

@Composable
private fun SessionsHostDetailsPanel(
    hostScopeEntries: List<SidebarHostScopeEntry>,
    hostStateById: Map<String, HostState>,
    effectiveHostFilter: String,
    isMultiHost: Boolean,
    horizontalPad: Dp,
    onSelectHostFilter: (String) -> Unit,
    onReconnectHost: (String) -> Unit,
    onManageHosts: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val totalProjects = remember(hostScopeEntries) { hostScopeEntries.sumOf { it.projectCount } }
    val totalSessions = remember(hostScopeEntries) { hostScopeEntries.sumOf { it.sessionCount } }

    Surface(
        modifier = modifier
            .fillMaxWidth()
            .padding(start = horizontalPad, end = horizontalPad, top = 2.dp, bottom = 6.dp),
        shape = RoundedCornerShape(12.dp),
        color = SkeinTheme.cardBg,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(max = 320.dp)
                .verticalScroll(rememberScrollState()),
        ) {
            if (isMultiHost) {
                val allSelected = effectiveHostFilter.isEmpty()
                Text(
                    text = skeinString(SkeinStr.sidebar_host_scope_label),
                    style = MaterialTheme.typography.labelSmall,
                    color = colors.textMuted,
                    fontWeight = FontWeight.SemiBold,
                    modifier = Modifier.padding(start = 12.dp, end = 12.dp, top = 8.dp, bottom = 4.dp),
                )
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .defaultMinSize(minHeight = 48.dp)
                        .background(if (allSelected) tokens.menuSelectedBg else Color.Transparent)
                        .semantics {
                            role = Role.Button
                            selected = allSelected
                        }
                        .clickable(role = Role.Button) {
                            onSelectHostFilter("")
                        }
                        .padding(horizontal = 12.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Dns,
                        contentDescription = null,
                        tint = if (allSelected) colors.activeControlTint else colors.textMuted,
                        modifier = Modifier.size(16.dp),
                    )
                    Column(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(2.dp),
                    ) {
                        Text(
                            text = skeinString(SkeinStr.sidebar_host_scope_all),
                            style = MaterialTheme.typography.titleSmall.copy(fontSize = 13.5.sp),
                            fontWeight = if (allSelected) FontWeight.SemiBold else FontWeight.Medium,
                            color = if (allSelected) colors.activeControlTint else colors.text,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        Text(
                            text = skeinString(SkeinStr.sidebar_host_counts_summary, totalProjects, totalSessions),
                            style = MaterialTheme.typography.bodySmall.copy(fontSize = 11.5.sp),
                            color = colors.textMuted,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    if (allSelected) {
                        Icon(
                            imageVector = Icons.Outlined.Check,
                            contentDescription = null,
                            tint = colors.activeControlTint,
                            modifier = Modifier.size(16.dp),
                        )
                    }
                }
                HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)
            }

            hostScopeEntries.forEachIndexed { index, entry ->
                val hostState = hostStateById[entry.hostId]
                val isConnectingOrSyncing = hostState?.isConnectingOrSyncing == true
                val isConnected = hostState?.let {
                    it.isLive || (it.host.connected && !it.isConnectingOrSyncing)
                } ?: (entry.connected || entry.isLocal)
                val isSelected = isMultiHost && effectiveHostFilter == entry.hostId
                val hostTitle = localizedHostScopeName(entry)
                val transportLabel = localizedTransportLabel(entry.transport)

                val rpcError = hostState?.lastError
                val detailText = if (rpcError != null) {
                    SkeinErrorLocalizer.fromRpcError(rpcError).resolve()
                } else {
                    val phaseText = if (hostState != null) {
                        if (hostState.isSyncing && hostState.syncTargetSeq > 0L) {
                            skeinString(
                                SkeinStr.sync_progress_label,
                                hostState.syncLocalSeq,
                                hostState.syncTargetSeq,
                            )
                        } else {
                            when (hostState.phase) {
                                ProtocolConstants.PHASE_LIVE -> skeinString(SkeinStr.phase_live)
                                ProtocolConstants.PHASE_SYNCING_SEQ -> skeinString(SkeinStr.phase_syncing_seq)
                                ProtocolConstants.PHASE_CONNECTING_WSS -> skeinString(SkeinStr.phase_connecting_wss)
                                ProtocolConstants.PHASE_FALLBACK_RELAY -> skeinString(SkeinStr.phase_fallback_relay)
                                ProtocolConstants.PHASE_CONNECTING_SSH -> skeinString(SkeinStr.phase_connecting_ssh)
                                ProtocolConstants.PHASE_CONNECTING_LOCAL -> skeinString(SkeinStr.phase_connecting_local)
                                else -> skeinString(SkeinStr.phase_disconnected)
                            }
                        }
                    } else if (isConnected) {
                        skeinString(SkeinStr.phase_live)
                    } else {
                        skeinString(SkeinStr.phase_disconnected)
                    }

                    val endpointText = if (!entry.isLocal && hostState != null) {
                        compactHostEndpoint(hostState.host.address).ifBlank {
                            compactHostEndpoint(hostState.host.relayUrl)
                        }
                    } else {
                        ""
                    }

                    val daemonVersionText = if (hostState != null && endpointText.isBlank() && hostState.host.daemonVersion.isNotBlank()) {
                        "v" + hostState.host.daemonVersion.trim().removePrefix("v")
                    } else {
                        ""
                    }

                    val countsText = if (entry.projectCount == 0 && entry.sessionCount == 0) {
                        skeinString(SkeinStr.sidebar_host_empty_projects)
                    } else {
                        skeinString(SkeinStr.sidebar_host_counts_summary, entry.projectCount, entry.sessionCount)
                    }

                    buildList {
                        if (phaseText.isNotBlank()) add(phaseText)
                        if (endpointText.isNotBlank()) add(endpointText)
                        if (daemonVersionText.isNotBlank()) add(daemonVersionText)
                        if (countsText.isNotBlank()) add(countsText)
                    }.joinToString(" · ")
                }

                val detailColor = when {
                    rpcError != null -> tokens.statusFailed
                    isConnectingOrSyncing -> tokens.statusApproval
                    else -> colors.textMuted
                }

                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .defaultMinSize(minHeight = 52.dp)
                        .background(if (isSelected) tokens.menuSelectedBg else Color.Transparent)
                        .then(
                            if (isMultiHost) {
                                Modifier
                                    .semantics {
                                        role = Role.Button
                                        selected = isSelected
                                    }
                                    .clickable(role = Role.Button) {
                                        onSelectHostFilter(entry.hostId)
                                    }
                            } else {
                                Modifier
                            },
                        )
                        .padding(horizontal = 12.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Box(
                        modifier = Modifier.width(16.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        if (isConnectingOrSyncing) {
                            BraidedThinkingIndicator(
                                color = tokens.statusApproval,
                                modifier = Modifier.size(width = 14.dp, height = 10.dp),
                            )
                        } else {
                            Box(
                                modifier = Modifier
                                    .size(7.dp)
                                    .clip(CircleShape)
                                    .background(if (isConnected) tokens.statusDone else tokens.statusMuted),
                            )
                        }
                    }

                    Column(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(2.dp),
                    ) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            Text(
                                text = hostTitle,
                                style = MaterialTheme.typography.titleSmall.copy(fontSize = 13.5.sp),
                                fontWeight = if (isSelected || !isMultiHost) FontWeight.SemiBold else FontWeight.Medium,
                                color = if (isSelected) colors.activeControlTint else colors.text,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f, fill = false),
                            )
                            if (transportLabel.isNotBlank()) {
                                SkeinPill(
                                    label = transportLabel,
                                    accentColor = colors.textMuted,
                                    monospace = true,
                                )
                            }
                        }
                        Text(
                            text = detailText,
                            style = MaterialTheme.typography.bodySmall.copy(fontSize = 11.5.sp),
                            color = detailColor,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }

                    if (!isConnected && !isConnectingOrSyncing && hostState != null && hostState.host.id.isNotBlank()) {
                        SkeinCompactSurface(
                            onClick = { onReconnectHost(hostState.host.id) },
                            shape = RoundedCornerShape(6.dp),
                            color = tokens.secondaryBtnBg,
                            contentColor = colors.activeControlTint,
                            pressedScale = 0.96f,
                        ) {
                            Text(
                                text = skeinString(SkeinStr.hosts_reconnect),
                                style = MaterialTheme.typography.labelMedium.copy(fontSize = 11.5.sp),
                                fontWeight = FontWeight.SemiBold,
                                maxLines = 1,
                                softWrap = false,
                                modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp),
                            )
                        }
                    }

                    if (isSelected) {
                        Icon(
                            imageVector = Icons.Outlined.Check,
                            contentDescription = null,
                            tint = colors.activeControlTint,
                            modifier = Modifier.size(16.dp),
                        )
                    }
                }

                if (index < hostScopeEntries.lastIndex) {
                    HorizontalDivider(
                        thickness = 0.5.dp,
                        color = tokens.hairlineBorder,
                        modifier = Modifier.padding(start = 32.dp),
                    )
                }
            }

            if (isMultiHost || hostScopeEntries.isNotEmpty()) {
                HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)
            }

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = 44.dp)
                    .clickable(role = Role.Button, onClick = onManageHosts)
                    .padding(horizontal = 12.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Icon(
                    imageVector = Icons.Outlined.Dns,
                    contentDescription = null,
                    tint = colors.textMuted,
                    modifier = Modifier.size(15.dp),
                )
                Text(
                    text = skeinString(SkeinStr.sidebar_host_details_manage),
                    style = MaterialTheme.typography.labelMedium,
                    color = colors.textMuted,
                    fontWeight = FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                Icon(
                    imageVector = Icons.AutoMirrored.Outlined.KeyboardArrowRight,
                    contentDescription = null,
                    tint = colors.textMuted,
                    modifier = Modifier.size(15.dp),
                )
            }
        }
    }
}

@Composable
private fun HostPartitionSectionHeader(
    entry: SidebarHostScopeEntry,
    collapsed: Boolean,
    horizontalPad: Dp,
    showTopDivider: Boolean,
    onToggle: () -> Unit,
    onOpenProject: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val hostTitle = localizedHostScopeName(entry)
    val transportLabel = localizedTransportLabel(entry.transport)
    val dotColor = if (entry.connected || entry.isLocal) tokens.statusDone else tokens.statusMuted
    val toggleInteraction = remember { MutableInteractionSource() }
    val togglePressed by toggleInteraction.collectIsPressedAsState()
    val toggleBg by animateColorAsState(
        targetValue = if (togglePressed) tokens.surfacePressed else Color.Transparent,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "host-partition-toggle-bg",
    )
    val chevronRotation by animateFloatAsState(
        targetValue = if (collapsed) -90f else 0f,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "host-partition-chevron",
    )
    val addInteraction = remember { MutableInteractionSource() }
    val openProjectCd = skeinString(SkeinStr.sidebar_host_open_project, hostTitle)

    Column(modifier = modifier.fillMaxWidth()) {
        if (showTopDivider) {
            HorizontalDivider(
                thickness = 0.5.dp,
                color = tokens.hairlineBorder,
                modifier = Modifier.padding(horizontal = horizontalPad, vertical = 4.dp),
            )
        }
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(
                    start = horizontalPad,
                    end = (horizontalPad - 8.dp).coerceAtLeast(4.dp),
                    top = if (showTopDivider) 2.dp else 6.dp,
                    bottom = 0.dp,
                ),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Row(
                modifier = Modifier
                    .weight(1f)
                    .defaultMinSize(minHeight = 40.dp)
                    .clip(RoundedCornerShape(10.dp))
                    .background(toggleBg)
                    .clickable(
                        interactionSource = toggleInteraction,
                        indication = null,
                        role = Role.Button,
                        onClick = onToggle,
                    )
                    .padding(start = 2.dp, end = 6.dp, top = 6.dp, bottom = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(7.dp),
            ) {
                Icon(
                    imageVector = Icons.Outlined.ExpandMore,
                    contentDescription = null,
                    tint = colors.textMuted,
                    modifier = Modifier
                        .size(16.dp)
                        .rotate(chevronRotation),
                )
                Box(
                    modifier = Modifier
                        .size(7.dp)
                        .clip(CircleShape)
                        .background(dotColor),
                )
                Text(
                    text = hostTitle,
                    style = MaterialTheme.typography.titleSmall.copy(
                        fontSize = 13.sp,
                        lineHeight = 17.sp,
                    ),
                    fontWeight = FontWeight.SemiBold,
                    color = colors.text,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                if (transportLabel.isNotBlank()) {
                    SessionsFlatTag(
                        label = transportLabel,
                        accentColor = colors.textMuted,
                        monospace = true,
                    )
                }
                GroupCountCapsule(count = entry.projectCount)
            }

            Box(
                modifier = Modifier
                    .size(48.dp)
                    .clip(CircleShape)
                    .clickable(
                        interactionSource = addInteraction,
                        indication = null,
                        role = Role.Button,
                        onClick = onOpenProject,
                    ),
                contentAlignment = Alignment.Center,
            ) {
                Box(
                    modifier = Modifier
                        .size(32.dp)
                        .skeinPressScale(addInteraction, pressedScale = 0.92f)
                        .clip(CircleShape)
                        .background(tokens.secondaryBtnBg),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Add,
                        contentDescription = openProjectCd,
                        tint = colors.text,
                        modifier = Modifier.size(16.dp),
                    )
                }
            }
        }
    }
}

@Composable
private fun localizedHostScopeName(entry: SidebarHostScopeEntry): String {
    val isGenericLocalName = entry.name.isBlank() ||
        entry.name.equals("local", ignoreCase = true) ||
        entry.name.equals("localhost", ignoreCase = true) ||
        entry.name == "host-local"
    return if (entry.isLocal && isGenericLocalName) {
        skeinString(SkeinStr.sidebar_host_local)
    } else {
        entry.name.ifBlank { entry.hostId }
    }
}

@Composable
private fun SessionsFlatTag(
    label: String,
    accentColor: Color,
    monospace: Boolean = false,
    modifier: Modifier = Modifier,
) {
    val tokens = SkeinTheme.tokens
    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(RadiusSM),
        color = SkeinTheme.chipBg,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Text(
            text = label,
            color = accentColor,
            style = if (monospace) {
                SkeinTypographyTokens.monoSmall.copy(fontSize = 10.5.sp, lineHeight = 14.sp)
            } else {
                MaterialTheme.typography.labelSmall.copy(fontSize = 10.5.sp, lineHeight = 14.sp)
            },
            fontWeight = FontWeight.Medium,
            maxLines = 1,
            softWrap = false,
            modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp),
        )
    }
}

@Composable
private fun SessionsFlatFilterChip(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    count: Int = 0,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val interactionSource = remember { MutableInteractionSource() }
    val bgColor = if (selected) tokens.primaryBtnBg else SkeinTheme.cardBg
    val fgColor = if (selected) tokens.primaryBtnText else colors.text
    val borderColor = if (selected) tokens.primaryBtnBg else tokens.hairlineBorder

    Box(
        modifier = modifier
            .heightIn(min = 48.dp)
            .clickable(
                interactionSource = interactionSource,
                indication = null,
                role = Role.Tab,
                onClick = onClick,
            )
            .semantics { this.selected = selected },
        contentAlignment = Alignment.Center,
    ) {
        Surface(
            modifier = Modifier.skeinPressScale(interactionSource, pressedScale = 0.96f),
            shape = RoundedCornerShape(RadiusMD),
            color = bgColor,
            border = BorderStroke(0.5.dp, borderColor),
        ) {
            Row(
                modifier = Modifier
                    .defaultMinSize(minHeight = 30.dp)
                    .padding(horizontal = 10.dp, vertical = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(5.dp),
            ) {
                Text(
                    text = label,
                    color = fgColor,
                    style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.sp),
                    fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                    maxLines = 1,
                    softWrap = false,
                )
                if (count > 0) {
                    Surface(
                        shape = RoundedCornerShape(RadiusSM),
                        color = if (selected) {
                            tokens.primaryBtnText.copy(alpha = 0.18f)
                        } else {
                            tokens.secondaryBtnBg
                        },
                    ) {
                        Text(
                            text = count.toString(),
                            color = fgColor,
                            style = MaterialTheme.typography.labelSmall.copy(
                                fontSize = 11.sp,
                                fontFeatureSettings = "tnum",
                            ),
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            softWrap = false,
                            modifier = Modifier.padding(horizontal = 5.dp, vertical = 1.dp),
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun SkeinGroupSortTrigger(
    activeMode: SessionGroupMode,
    activeSort: SessionSortOrder,
    onSelectMode: (SessionGroupMode) -> Unit,
    onSelectSort: (SessionSortOrder) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val displayMode = SidebarGroupingFallback.normalizeGroupMode(activeMode)
    var menuExpanded by remember { mutableStateOf(false) }
    val interactionSource = remember { MutableInteractionSource() }

    Box(modifier = modifier) {
        Box(
            modifier = Modifier
                .heightIn(min = 48.dp)
                .clickable(
                    interactionSource = interactionSource,
                    indication = null,
                    role = Role.Button,
                    onClick = { menuExpanded = true },
                ),
            contentAlignment = Alignment.Center,
        ) {
            Surface(
                modifier = Modifier.skeinPressScale(interactionSource, pressedScale = 0.97f),
                shape = RoundedCornerShape(RadiusMD),
                color = SkeinTheme.cardBg,
                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
            ) {
                Row(
                    modifier = Modifier
                        .defaultMinSize(minHeight = 30.dp)
                        .padding(horizontal = 9.dp, vertical = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.SwapVert,
                        contentDescription = null,
                        tint = colors.textMuted,
                        modifier = Modifier.size(13.dp),
                    )
                    Text(
                        text = localizedGroupModeLabel(displayMode),
                        color = colors.text,
                        style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.sp),
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        softWrap = false,
                    )
                    Icon(
                        imageVector = if (menuExpanded) Icons.Outlined.ExpandLess else Icons.Outlined.KeyboardArrowDown,
                        contentDescription = skeinString(SkeinStr.sidebar_group_menu_label),
                        tint = colors.textMuted,
                        modifier = Modifier.size(14.dp),
                    )
                }
            }
        }

        DropdownMenu(
            expanded = menuExpanded,
            onDismissRequest = { menuExpanded = false },
            containerColor = tokens.popoverBg,
            shape = RoundedCornerShape(12.dp),
        ) {
            Text(
                text = skeinString(SkeinStr.sidebar_group_by_label),
                color = colors.textMuted,
                style = MaterialTheme.typography.labelSmall,
                fontWeight = FontWeight.SemiBold,
                modifier = Modifier.padding(horizontal = 14.dp, vertical = 5.dp),
            )
            SessionGroupMode.selectableModes.forEach { mode ->
                val selected = displayMode == mode
                DropdownMenuItem(
                    modifier = Modifier
                        .defaultMinSize(minHeight = 42.dp)
                        .background(if (selected) tokens.menuSelectedBg else Color.Transparent),
                    text = {
                        Text(
                            text = localizedGroupModeLabel(mode),
                            color = colors.text,
                            style = MaterialTheme.typography.bodyMedium,
                            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                        )
                    },
                    trailingIcon = if (selected) {
                        {
                            Icon(
                                imageVector = Icons.Outlined.Check,
                                contentDescription = null,
                                tint = colors.activeControlTint,
                                modifier = Modifier.size(17.dp),
                            )
                        }
                    } else {
                        null
                    },
                    onClick = {
                        menuExpanded = false
                        onSelectMode(mode)
                    },
                )
            }

            HorizontalDivider(
                thickness = 0.5.dp,
                color = tokens.hairlineBorder,
                modifier = Modifier.padding(vertical = 4.dp),
            )

            Text(
                text = skeinString(SkeinStr.sidebar_sort_by_label),
                color = colors.textMuted,
                style = MaterialTheme.typography.labelSmall,
                fontWeight = FontWeight.SemiBold,
                modifier = Modifier.padding(horizontal = 14.dp, vertical = 5.dp),
            )
            SessionSortOrder.entries.forEach { order ->
                val selected = activeSort == order
                DropdownMenuItem(
                    modifier = Modifier
                        .defaultMinSize(minHeight = 42.dp)
                        .background(if (selected) tokens.menuSelectedBg else Color.Transparent),
                    text = {
                        Text(
                            text = localizedSortOrderLabel(order),
                            color = colors.text,
                            style = MaterialTheme.typography.bodyMedium,
                            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                        )
                    },
                    trailingIcon = if (selected) {
                        {
                            Icon(
                                imageVector = Icons.Outlined.Check,
                                contentDescription = null,
                                tint = colors.activeControlTint,
                                modifier = Modifier.size(17.dp),
                            )
                        }
                    } else {
                        null
                    },
                    onClick = {
                        menuExpanded = false
                        onSelectSort(order)
                    },
                )
            }
        }
    }
}

@Composable
private fun SkeinClassifiedGroupHeader(
    title: String,
    count: Int,
    collapsed: Boolean,
    horizontalPad: Dp,
    onToggle: () -> Unit,
    modifier: Modifier = Modifier,
    subtitlePill: String = "",
    accentColor: Color = SkeinTheme.colors.text,
    statusDotColor: Color? = null,
    leadingIcon: (@Composable () -> Unit)? = null,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val toggleInteraction = remember { MutableInteractionSource() }
    val togglePressed by toggleInteraction.collectIsPressedAsState()
    val toggleBg by animateColorAsState(
        targetValue = if (togglePressed) tokens.surfacePressed else Color.Transparent,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "classified-group-toggle-bg",
    )
    val chevronRotation by animateFloatAsState(
        targetValue = if (collapsed) -90f else 0f,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "classified-group-chevron",
    )

    Row(
        modifier = modifier
            .fillMaxWidth()
            .padding(start = horizontalPad, end = horizontalPad, top = 8.dp, bottom = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Row(
            modifier = Modifier
                .weight(1f)
                .defaultMinSize(minHeight = 36.dp)
                .clip(RoundedCornerShape(10.dp))
                .background(toggleBg)
                .clickable(
                    interactionSource = toggleInteraction,
                    indication = null,
                    role = Role.Button,
                    onClick = onToggle,
                )
                .padding(start = 2.dp, end = 6.dp, top = 6.dp, bottom = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(7.dp),
        ) {
            Icon(
                imageVector = Icons.Outlined.ExpandMore,
                contentDescription = null,
                tint = colors.textMuted,
                modifier = Modifier
                    .size(16.dp)
                    .rotate(chevronRotation),
            )
            if (statusDotColor != null) {
                Box(
                    modifier = Modifier
                        .size(7.dp)
                        .clip(CircleShape)
                        .background(statusDotColor),
                )
            }
            if (leadingIcon != null) {
                leadingIcon()
            }
            Text(
                text = title,
                style = MaterialTheme.typography.titleSmall.copy(
                    fontSize = 13.5.sp,
                    lineHeight = 18.sp,
                ),
                fontWeight = FontWeight.SemiBold,
                color = accentColor,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false),
            )
            if (subtitlePill.isNotBlank()) {
                SkeinPill(
                    label = subtitlePill,
                    accentColor = colors.textMuted,
                    monospace = true,
                )
            }
            GroupCountCapsule(count = count)
        }
    }
}

@Composable
private fun GroupCountCapsule(
    count: Int,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Box(
        modifier = modifier
            .defaultMinSize(minWidth = 20.dp)
            .clip(CircleShape)
            .background(tokens.secondaryBtnBg)
            .padding(horizontal = 6.dp, vertical = 2.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = "$count",
            color = colors.textMuted,
            style = MaterialTheme.typography.labelSmall.copy(
                fontSize = 11.sp,
                lineHeight = 13.sp,
                fontFeatureSettings = "tnum",
            ),
            fontWeight = FontWeight.Medium,
            maxLines = 1,
            softWrap = false,
        )
    }
}

@Composable
private fun localizedGroupModeLabel(mode: SessionGroupMode): String = when (mode) {
    SessionGroupMode.PROJECTS -> skeinString(SkeinStr.sidebar_view_projects)
    SessionGroupMode.ATTENTION -> skeinString(SkeinStr.sidebar_view_attention)
    SessionGroupMode.STATUS -> skeinString(SkeinStr.sidebar_view_status)
    SessionGroupMode.HOST -> skeinString(SkeinStr.sidebar_view_host)
    SessionGroupMode.HARNESS -> skeinString(SkeinStr.sidebar_view_harness)
    SessionGroupMode.RECENT -> skeinString(SkeinStr.sidebar_view_recent)
}

@Composable
private fun localizedSortOrderLabel(order: SessionSortOrder): String = when (order) {
    SessionSortOrder.UPDATED -> skeinString(SkeinStr.sidebar_sort_updated)
    SessionSortOrder.CREATED -> skeinString(SkeinStr.sidebar_sort_created)
}

@Composable
private fun localizedStatusBucketLabel(bucket: String): String = when (bucket.trim().lowercase()) {
    ProtocolConstants.SIDEBAR_STATUS_NEEDS_YOU -> skeinString(SkeinStr.sidebar_section_needs_you)
    ProtocolConstants.SIDEBAR_STATUS_WORKING -> skeinString(SkeinStr.sidebar_section_working)
    else -> skeinString(SkeinStr.sidebar_section_settled)
}

@Composable
private fun localizedTransportLabel(mode: String): String = when (mode.trim().lowercase()) {
    ProtocolConstants.TRANSPORT_LOCAL -> skeinString(SkeinStr.transport_local)
    ProtocolConstants.TRANSPORT_SSH -> skeinString(SkeinStr.transport_ssh)
    ProtocolConstants.TRANSPORT_WSS -> skeinString(SkeinStr.transport_wss)
    ProtocolConstants.TRANSPORT_RELAY -> skeinString(SkeinStr.transport_relay)
    else -> mode.trim()
}

@Composable
private fun localizedHarnessGroupLabel(raw: String): String {
    val norm = HarnessRegistry.normalizeKind(raw)
    if (norm.isEmpty() || norm == "unknown") {
        return skeinString(SkeinStr.sidebar_harness_unknown)
    }
    return localizedHarnessShortLabel(norm)
}

@Composable
internal fun SwipeableSkeinSessionRow(
    sessionId: String,
    shape: Shape,
    enableSwipeArchive: Boolean,
    isRenameRevealed: Boolean,
    onRenameRevealedChange: (Boolean) -> Unit,
    onRename: () -> Unit,
    onArchive: () -> Unit,
    isArchived: Boolean = false,
    onReactivate: () -> Unit = {},
    isPinned: Boolean = false,
    onTogglePin: () -> Unit = {},
    swipeForegroundBg: Color = SkeinTheme.cardBg,
    content: @Composable (isSwipeRevealedOrOffset: Boolean, isSwipeOffset: Boolean, onDismissSwipe: () -> Unit) -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val density = LocalDensity.current
    val haptics = LocalHapticFeedback.current
    val coroutineScope = rememberCoroutineScope()
    val effectiveEnableSwipeArchive = enableSwipeArchive && !isArchived

    val revealWidthDp = if (isArchived) SessionSwipeSingleRevealWidth else SessionSwipeDualRevealWidth
    val renameRevealWidthPx = with(density) { revealWidthDp.toPx() }
    val maxRightOverscrollPx = with(density) { (revealWidthDp + SessionSwipeOverscrollPadding).toPx() }
    val archiveTriggerWidthPx = with(density) { SessionSwipeArchiveTriggerWidth.toPx() }
    val maxLeftDragPx = with(density) { SessionSwipeMaxLeftDrag.toPx() }

    val offsetX = remember(sessionId) { Animatable(if (isRenameRevealed) renameRevealWidthPx else 0f) }
    var isDragging by remember(sessionId) { mutableStateOf(false) }

    val latestIsRenameRevealed by rememberUpdatedState(isRenameRevealed)
    val latestOnRenameRevealedChange by rememberUpdatedState(onRenameRevealedChange)
    val latestOnRename by rememberUpdatedState(onRename)
    val latestOnArchive by rememberUpdatedState(onArchive)
    val latestOnReactivate by rememberUpdatedState(onReactivate)
    val latestOnTogglePin by rememberUpdatedState(onTogglePin)
    val latestReducedMotion by rememberUpdatedState(reducedMotion)

    LaunchedEffect(isRenameRevealed, renameRevealWidthPx, reducedMotion) {
        if (!isDragging) {
            val target = if (isRenameRevealed) renameRevealWidthPx else 0f
            if (abs(offsetX.value - target) > 0.5f) {
                if (reducedMotion) {
                    offsetX.snapTo(target)
                } else {
                    offsetX.animateTo(
                        targetValue = target,
                        animationSpec = SkeinMotion.fastSpatialSpring(false),
                    )
                }
            }
        }
    }

    val dismissSwipe: () -> Unit = {
        latestOnRenameRevealedChange(false)
        coroutineScope.launch {
            if (latestReducedMotion) {
                offsetX.snapTo(0f)
            } else {
                offsetX.animateTo(
                    targetValue = 0f,
                    animationSpec = SkeinMotion.fastSpatialSpring(false),
                )
            }
        }
    }

    Box(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .pointerInput(
                sessionId,
                effectiveEnableSwipeArchive,
                renameRevealWidthPx,
                maxRightOverscrollPx,
                archiveTriggerWidthPx,
            ) {
                val velocityTracker = VelocityTracker()
                var rawDragOffset = 0f
                val overscrollRoom = (maxRightOverscrollPx - renameRevealWidthPx).coerceAtLeast(0f)
                val maxRawRight = renameRevealWidthPx + if (overscrollRoom > 0f) overscrollRoom / 0.35f else 0f
                val minRawLeft = if (effectiveEnableSwipeArchive) -maxLeftDragPx else 0f

                fun settleAfterDrag(cancelled: Boolean) {
                    isDragging = false
                    val velocityX = if (cancelled) 0f else velocityTracker.calculateVelocity().x
                    val outcome = resolveSessionSwipeRelease(
                        offsetPx = offsetX.value,
                        velocityPxPerSec = velocityX,
                        renameRevealWidthPx = renameRevealWidthPx,
                        archiveTriggerWidthPx = archiveTriggerWidthPx,
                        enableSwipeArchive = effectiveEnableSwipeArchive && !cancelled,
                    )
                    when (outcome) {
                        SessionSwipeOutcome.REVEAL_RENAME -> {
                            if (!latestIsRenameRevealed) {
                                haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                            }
                            latestOnRenameRevealedChange(true)
                            coroutineScope.launch {
                                if (latestReducedMotion) {
                                    offsetX.snapTo(renameRevealWidthPx)
                                } else {
                                    offsetX.animateTo(
                                        targetValue = renameRevealWidthPx,
                                        animationSpec = SkeinMotion.fastSpatialSpring(false),
                                    )
                                }
                            }
                        }

                        SessionSwipeOutcome.TRIGGER_ARCHIVE -> {
                            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                            latestOnRenameRevealedChange(false)
                            coroutineScope.launch {
                                if (latestReducedMotion) {
                                    offsetX.snapTo(0f)
                                } else {
                                    offsetX.animateTo(
                                        targetValue = 0f,
                                        animationSpec = SkeinMotion.fastSpatialSpring(false),
                                    )
                                }
                            }
                            latestOnArchive()
                        }

                        SessionSwipeOutcome.SETTLED -> {
                            latestOnRenameRevealedChange(false)
                            coroutineScope.launch {
                                if (latestReducedMotion) {
                                    offsetX.snapTo(0f)
                                } else {
                                    offsetX.animateTo(
                                        targetValue = 0f,
                                        animationSpec = SkeinMotion.fastSpatialSpring(false),
                                    )
                                }
                            }
                        }
                    }
                }

                detectHorizontalDragGestures(
                    onDragStart = {
                        isDragging = true
                        rawDragOffset = offsetX.value
                        velocityTracker.resetTracking()
                        coroutineScope.launch { offsetX.stop() }
                    },
                    onHorizontalDrag = { change, dragAmount ->
                        change.consume()
                        rawDragOffset = (rawDragOffset + dragAmount).coerceIn(minRawLeft, maxRawRight)
                        velocityTracker.addPosition(change.uptimeMillis, Offset(rawDragOffset, 0f))
                        val clamped = clampSessionSwipeOffset(
                            rawOffsetPx = rawDragOffset,
                            renameRevealWidthPx = renameRevealWidthPx,
                            maxRightOverscrollPx = maxRightOverscrollPx,
                            maxLeftDragPx = maxLeftDragPx,
                            enableSwipeArchive = effectiveEnableSwipeArchive,
                        )
                        coroutineScope.launch { offsetX.snapTo(clamped) }
                    },
                    onDragEnd = { settleAfterDrag(cancelled = false) },
                    onDragCancel = { settleAfterDrag(cancelled = true) },
                )
            },
    ) {
        val currentOffset = offsetX.value
        if (abs(currentOffset) > 0.5f) {
            if (currentOffset > 0.5f) {
                if (isArchived) {
                    val revealBg = tokens.statusDone
                    val revealFg = SkeinTokens.contrastInk(tokens.statusDone)
                    Box(
                        modifier = Modifier
                            .matchParentSize()
                            .background(revealBg),
                        contentAlignment = Alignment.CenterStart,
                    ) {
                        Column(
                            modifier = Modifier
                                .width(SessionSwipeSingleRevealWidth)
                                .fillMaxHeight()
                                .defaultMinSize(minWidth = SessionSwipeSingleRevealWidth, minHeight = 48.dp)
                                .clickable(role = Role.Button) {
                                    haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                                    latestOnRenameRevealedChange(false)
                                    coroutineScope.launch {
                                        if (latestReducedMotion) {
                                            offsetX.snapTo(0f)
                                        } else {
                                            offsetX.animateTo(
                                                targetValue = 0f,
                                                animationSpec = SkeinMotion.fastSpatialSpring(false),
                                            )
                                        }
                                    }
                                    latestOnReactivate()
                                }
                                .padding(horizontal = 8.dp),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(2.dp, Alignment.CenterVertically),
                        ) {
                            Icon(
                                imageVector = Icons.Outlined.Unarchive,
                                contentDescription = null,
                                tint = revealFg,
                                modifier = Modifier.size(18.dp),
                            )
                            Text(
                                text = skeinString(SkeinStr.thread_swipe_reactivate),
                                color = revealFg,
                                style = MaterialTheme.typography.labelMedium,
                                fontWeight = FontWeight.SemiBold,
                                maxLines = 1,
                                softWrap = false,
                            )
                        }
                    }
                } else {
                    val revealedRowWidthDp = with(density) {
                        currentOffset.toDp().coerceAtLeast(SessionSwipeDualRevealWidth)
                    }
                    Box(
                        modifier = Modifier
                            .matchParentSize()
                            .background(colors.surfaceHover),
                        contentAlignment = Alignment.CenterStart,
                    ) {
                        Row(
                            modifier = Modifier
                                .width(revealedRowWidthDp)
                                .fillMaxHeight(),
                        ) {
                            // Button 1: Pin / Unpin
                            Column(
                                modifier = Modifier
                                    .weight(1f)
                                    .fillMaxHeight()
                                    .defaultMinSize(minWidth = SessionSwipeActionButtonWidth, minHeight = 48.dp)
                                    .background(colors.accent)
                                    .clickable(role = Role.Button) {
                                        haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                                        latestOnRenameRevealedChange(false)
                                        coroutineScope.launch {
                                            if (latestReducedMotion) {
                                                offsetX.snapTo(0f)
                                            } else {
                                                offsetX.animateTo(
                                                    targetValue = 0f,
                                                    animationSpec = SkeinMotion.fastSpatialSpring(false),
                                                )
                                            }
                                        }
                                        latestOnTogglePin()
                                    }
                                    .padding(horizontal = 6.dp),
                                horizontalAlignment = Alignment.CenterHorizontally,
                                verticalArrangement = Arrangement.spacedBy(2.dp, Alignment.CenterVertically),
                            ) {
                                Icon(
                                    imageVector = if (isPinned) Icons.Filled.PushPin else Icons.Outlined.PushPin,
                                    contentDescription = null,
                                    tint = colors.accentText,
                                    modifier = Modifier.size(18.dp),
                                )
                                Text(
                                    text = skeinString(
                                        if (isPinned) SkeinStr.thread_action_unpin else SkeinStr.thread_action_pin,
                                    ),
                                    color = colors.accentText,
                                    style = MaterialTheme.typography.labelMedium,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    softWrap = false,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }

                            // Button 2: Rename
                            Column(
                                modifier = Modifier
                                    .weight(1f)
                                    .fillMaxHeight()
                                    .defaultMinSize(minWidth = SessionSwipeActionButtonWidth, minHeight = 48.dp)
                                    .background(colors.surfaceHover)
                                    .clickable(role = Role.Button) {
                                        haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                                        latestOnRenameRevealedChange(false)
                                        coroutineScope.launch {
                                            if (latestReducedMotion) {
                                                offsetX.snapTo(0f)
                                            } else {
                                                offsetX.animateTo(
                                                    targetValue = 0f,
                                                    animationSpec = SkeinMotion.fastSpatialSpring(false),
                                                )
                                            }
                                        }
                                        latestOnRename()
                                    }
                                    .padding(horizontal = 6.dp),
                                horizontalAlignment = Alignment.CenterHorizontally,
                                verticalArrangement = Arrangement.spacedBy(2.dp, Alignment.CenterVertically),
                            ) {
                                Icon(
                                    imageVector = Icons.Outlined.Edit,
                                    contentDescription = null,
                                    tint = colors.text,
                                    modifier = Modifier.size(18.dp),
                                )
                                Text(
                                    text = skeinString(SkeinStr.thread_action_rename),
                                    color = colors.text,
                                    style = MaterialTheme.typography.labelMedium,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    softWrap = false,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }
                    }
                }
            } else if (currentOffset < -0.5f && effectiveEnableSwipeArchive) {
                Box(
                    modifier = Modifier
                        .matchParentSize()
                        .background(colors.surfaceInset)
                        .padding(horizontal = 18.dp),
                    contentAlignment = Alignment.CenterEnd,
                ) {
                    Column(
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.spacedBy(2.dp, Alignment.CenterVertically),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.Archive,
                            contentDescription = skeinString(SkeinStr.thread_action_archive),
                            tint = colors.textMuted,
                            modifier = Modifier.size(18.dp),
                        )
                        Text(
                            text = skeinString(SkeinStr.thread_action_archive),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.labelMedium,
                            fontWeight = FontWeight.Medium,
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }
            }
        }

        Box(
            modifier = Modifier
                .fillMaxWidth()
                .offset { IntOffset(offsetX.value.roundToInt(), 0) }
                .background(if (abs(currentOffset) > 0.5f) swipeForegroundBg else Color.Transparent),
        ) {
            content(isRenameRevealed || currentOffset > 1f, abs(currentOffset) > 0.5f, dismissSwipe)
        }
    }
}

@Composable
internal fun SkeinSessionRow(
    session: Session,
    digest: SessionDigest?,
    extraHarnesses: List<String> = emptyList(),
    projectName: String,
    projectIconPngBase64: String = "",
    projectIconHash: String = "",
    branch: String,
    overlapCount: Int,
    pendingApproval: ApprovalRequest?,
    pendingApprovalCount: Int,
    activeSubagentCount: Int = 0,
    subagentNeedsApproval: Boolean = false,
    subagentApprovalCount: Int = 0,
    shape: Shape,
    showBottomDivider: Boolean,
    selected: Boolean,
    showProjectBadge: Boolean,
    lineageDepth: Int = 0,
    parentDisplayTitle: String = "",
    showInlineNestedConnector: Boolean = false,
    isLastInlineNestedBranch: Boolean = true,
    hasInlineNestedChildren: Boolean = false,
    isEffectivelyRunning: Boolean = isSessionEffectivelyRunning(session, null),
    waitingSinceEpochMs: Long? = null,
    workingSinceEpochMs: Long? = null,
    waitingEscalationEnabled: Boolean = true,
    containerColor: Color = SkeinTheme.cardBg,
    selectedContainerColor: Color = SkeinTheme.tokens.insetSidebarSelectedBg,
    surfaceBackdropColor: Color = SkeinTheme.paneCanvas,
    onClick: () -> Unit,
    onBeforeOpenMenu: () -> Unit = {},
    onRename: () -> Unit,
    onTogglePin: () -> Unit = {},
    onToggleArchive: () -> Unit,
    onSleep: () -> Unit = {},
    onToggleUnread: () -> Unit = {},
    onToggleMute: () -> Unit = {},
    onDelete: () -> Unit = {},
    savedDraft: ComposerDraft? = null,
    onDiscardDraft: (() -> Unit)? = null,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val haptics = LocalHapticFeedback.current
    var menuExpanded by remember { mutableStateOf(false) }

    val isNestedChild = lineageDepth > 0
    val rowVerticalPad = if (isNestedChild) 6.dp else 7.dp
    val dividerStartIndent = if (showInlineNestedConnector || hasInlineNestedChildren) 30.dp else 10.dp
    val inlineParentStubColor = tokens.statusPlan.copy(alpha = 0.55f)

    val isNeedsApproval = session.status == ProtocolConstants.SESSION_WAITING_APPROVAL ||
        pendingApprovalCount > 0 ||
        pendingApproval != null
    val isQuestionApproval = isNeedsApproval && (pendingApproval?.isQuestion == true)
    val isError = session.status == ProtocolConstants.SESSION_ERROR
    val isSleeping = session.status == ProtocolConstants.SESSION_STOPPED
    val isRunning = !isNeedsApproval && !isError && !isSleeping && !session.archived && isEffectivelyRunning
    val effectiveNeedsApproval = isNeedsApproval || (!session.archived && subagentNeedsApproval)
    val effectivePendingApprovalCount = pendingApprovalCount + if (!session.archived) subagentApprovalCount else 0
    val effectiveWorking = !effectiveNeedsApproval &&
        (isRunning || (!session.archived && !isError && !isSleeping && activeSubagentCount > 0))
    val visibleSubagentCount = if (!effectiveNeedsApproval && !isError && !isSleeping && !session.archived) {
        activeSubagentCount
    } else {
        0
    }
    val statusDot = resolveSessionCardStatusDot(
        status = session.status,
        isRunning = effectiveWorking,
        hasPendingApproval = effectiveNeedsApproval,
        unread = session.unread,
        archived = session.archived,
    )
    val trailingKind = resolveSessionTrailingKind(
        status = session.status,
        isRunning = isRunning,
        hasPendingApproval = isNeedsApproval,
        isQuestionApproval = isQuestionApproval,
        subagentNeedsApproval = !session.archived && subagentNeedsApproval,
        activeSubagentCount = visibleSubagentCount,
        unread = session.unread,
        archived = session.archived,
    )
    val completedAtIso = remember(
        session.lastCompletedAt,
        digest?.lastCompletedAt,
        session.updatedAt,
        digest?.updatedAt,
        session.createdAt,
    ) {
        effectiveSessionCompletedAtIso(session, digest)
    }
    val nowEpochMs = LocalSessionAgeClock.current.nowEpochMs
    val waitingElapsedMs = if (effectiveNeedsApproval && waitingSinceEpochMs != null) {
        (nowEpochMs - waitingSinceEpochMs).coerceAtLeast(0L)
    } else {
        null
    }
    val workingElapsedMs = if (effectiveWorking && workingSinceEpochMs != null) {
        (nowEpochMs - workingSinceEpochMs).coerceAtLeast(0L)
    } else {
        null
    }
    val escalationTier = if (waitingEscalationEnabled && waitingElapsedMs != null) {
        evaluateEscalationTier(waitingElapsedMs)
    } else {
        EscalationTier.NONE
    }
    val escalationBorderModifier = when (escalationTier) {
        EscalationTier.NUDGE -> Modifier.border(
            width = 1.dp,
            color = tokens.statusApproval.copy(alpha = 0.72f),
            shape = shape,
        )
        EscalationTier.RING -> Modifier.border(
            width = 0.75.dp,
            color = tokens.statusApproval.copy(alpha = 0.45f),
            shape = shape,
        )
        EscalationTier.NONE -> Modifier
    }

    val additions = digest?.additions ?: session.additions
    val deletions = digest?.deletions ?: session.deletions
    val displayProjectName = projectName.ifBlank { skeinString(SkeinStr.sidebar_no_project) }
    val displayBranch = branch.ifBlank { "main" }
    val currentLocale = LocalSkeinLocale.current
    val draftSnippet = if (!selected && savedDraft != null) {
        formatComposerDraftSnippet(
            text = savedDraft.text,
            attachments = savedDraft.attachments,
            imageLabel = skeinString(currentLocale, SkeinStr.sidebar_draft_image),
            attachmentLabel = skeinString(currentLocale, SkeinStr.sidebar_draft_attachment),
            attachmentsCountLabel = { count -> skeinString(currentLocale, SkeinStr.sidebar_draft_attachments_count, count) },
        )
    } else {
        ""
    }

    Box {
        SkeinSegmentedRow(
            shape = shape,
            modifier = Modifier
                .defaultMinSize(minHeight = 48.dp)
                .then(escalationBorderModifier)
                .then(
                    if (hasInlineNestedChildren) {
                        Modifier.drawWithContent {
                            drawContent()
                            val strokePx = 1.dp.toPx()
                            val stubX = 10.dp.toPx() + 20.dp.toPx() * 0.42f
                            val startY = 32.dp.toPx().coerceIn(0f, size.height)
                            if (startY < size.height) {
                                drawLine(
                                    color = inlineParentStubColor,
                                    start = Offset(stubX, startY),
                                    end = Offset(stubX, size.height),
                                    strokeWidth = strokePx,
                                    cap = StrokeCap.Butt,
                                )
                            }
                        }
                    } else {
                        Modifier
                    },
                ),
            selected = selected,
            containerColor = containerColor,
            selectedContainerColor = selectedContainerColor,
            contentPadding = if (showInlineNestedConnector) {
                PaddingValues(horizontal = 10.dp, vertical = 0.dp)
            } else {
                PaddingValues(horizontal = 10.dp, vertical = rowVerticalPad)
            },
            showBottomDivider = showBottomDivider,
            dividerStartIndent = dividerStartIndent,
            onClick = onClick,
            onLongClick = {
                onBeforeOpenMenu()
                haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                menuExpanded = true
            },
        ) {
            val rowInnerContent: @Composable RowScope.() -> Unit = {
                val isRecededTitle = !session.archived && !selected && !effectiveNeedsApproval && !isError && !effectiveWorking && !session.unread && isSleeping
                val titleFontWeight = when {
                    isNestedChild -> if (selected) FontWeight.Medium else FontWeight.Normal
                    isRecededTitle -> FontWeight.Normal
                    else -> FontWeight.Medium
                }
                val titleColor = when {
                    selected -> colors.text
                    isRecededTitle -> colors.text.copy(alpha = 0.72f)
                    isNestedChild -> colors.text.copy(alpha = 0.86f)
                    else -> colors.text
                }
                val titleFontSize = if (isNestedChild) 13.5.sp else 14.sp
                val titleLineHeight = if (isNestedChild) 18.sp else 19.sp

                val hasMascot = statusDot == SessionCardStatusDot.WORKING || statusDot == SessionCardStatusDot.NEEDS_INPUT
                val statusLabel = when (statusDot) {
                    SessionCardStatusDot.NEEDS_INPUT -> skeinString(SkeinStr.sidebar_status_dot_needs_input)
                    SessionCardStatusDot.WORKING -> skeinString(SkeinStr.sidebar_status_dot_working)
                    SessionCardStatusDot.COMPLETED_UNREAD -> skeinString(SkeinStr.sidebar_status_dot_completed_unread)
                    SessionCardStatusDot.NONE -> ""
                }
                val displayHarnesses = sessionDisplayHarnesses(session, extraHarnesses)
                val leadingSlotWidth = if (hasMascot) {
                    sidebarMascotCompositeWidth(displayHarnesses.size, compact = isNestedChild)
                } else {
                    sessionHarnessStackWidth(displayHarnesses.size, compact = isNestedChild)
                }
                Column(
                    modifier = Modifier
                        .weight(1f)
                        .defaultMinSize(minHeight = 34.dp),
                    verticalArrangement = Arrangement.spacedBy(2.dp, Alignment.CenterVertically),
                ) {
                    // Line 1: left Mascot+Harness overlap (WORKING/NEEDS_INPUT) or Harness icon stack (COMPLETED_UNREAD/NONE) + single-line Session Title + optional Pin/Mute + right-aligned compact status indicator
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        val showUnreadBadge = statusDot == SessionCardStatusDot.COMPLETED_UNREAD
                        val unreadBadgeContentDescription = if (showUnreadBadge) statusLabel else ""
                        val rawRowSurfaceColor = if (selected) selectedContainerColor else containerColor
                        val badgeRingColor = when {
                            rawRowSurfaceColor.alpha > 0f -> rawRowSurfaceColor
                            surfaceBackdropColor.alpha > 0f -> surfaceBackdropColor
                            else -> colors.surfaceInset
                        }
                        if (hasMascot) {
                            SidebarMascotWithHarnessOverlap(
                                statusDot = statusDot,
                                sessionId = session.id,
                                statusContentDescription = statusLabel,
                                harnesses = displayHarnesses,
                                selected = selected,
                                cutoutRingColor = badgeRingColor,
                                compact = isNestedChild,
                            )
                        } else if (displayHarnesses.isNotEmpty()) {
                            SessionHarnessIconStack(
                                harnesses = displayHarnesses,
                                selected = selected,
                                compact = isNestedChild,
                                showUnreadBadge = showUnreadBadge,
                                unreadBadgeContentDescription = unreadBadgeContentDescription,
                                badgeRingColor = badgeRingColor,
                            )
                        } else if (showUnreadBadge) {
                            SidebarUnreadCornerBadge(
                                ringColor = badgeRingColor,
                                contentDescription = unreadBadgeContentDescription,
                                compact = isNestedChild,
                            )
                        }
                        Text(
                            text = session.title.ifBlank { session.id },
                            style = MaterialTheme.typography.titleSmall.copy(
                                fontSize = titleFontSize,
                                lineHeight = titleLineHeight,
                            ),
                            fontWeight = titleFontWeight,
                            color = titleColor,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f),
                        )
                        if (session.pinned && !session.archived) {
                            Icon(
                                imageVector = Icons.Filled.PushPin,
                                contentDescription = skeinString(SkeinStr.sidebar_badge_pinned),
                                tint = colors.activeControlTint,
                                modifier = Modifier.size(12.dp),
                            )
                        }
                        if (session.muted) {
                            Icon(
                                imageVector = Icons.Outlined.NotificationsOff,
                                contentDescription = skeinString(SkeinStr.sidebar_badge_muted),
                                tint = colors.textMuted,
                                modifier = Modifier.size(13.dp),
                            )
                        }
                        SessionStatusInline(
                            trailingKind = trailingKind,
                            pendingApprovalCount = effectivePendingApprovalCount,
                            activeSubagentCount = visibleSubagentCount,
                            completedAtIso = completedAtIso,
                            waitingElapsedMs = waitingElapsedMs,
                            workingElapsedMs = workingElapsedMs,
                            escalationTier = escalationTier,
                        )
                    }

                    // Draft preview line (WeChat-style): shown only when unsent draft exists & row not currently active
                    if (draftSnippet.isNotEmpty()) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(start = if (leadingSlotWidth > 0.dp) leadingSlotWidth + 6.dp else 0.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            Text(
                                text = skeinString(SkeinStr.sidebar_draft_prefix),
                                style = MaterialTheme.typography.bodySmall.copy(
                                    fontSize = 12.sp,
                                    lineHeight = 15.sp,
                                ),
                                fontWeight = FontWeight.SemiBold,
                                color = tokens.statusFailed,
                                maxLines = 1,
                                softWrap = false,
                            )
                            Text(
                                text = draftSnippet,
                                style = MaterialTheme.typography.bodySmall.copy(
                                    fontSize = 12.sp,
                                    lineHeight = 15.sp,
                                ),
                                color = colors.textMuted,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f),
                            )
                        }
                    }

                    // Line 2: subtle quiet branch/worktree line cleanly indented under the title to match leading slot width
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(start = if (leadingSlotWidth > 0.dp) leadingSlotWidth + 6.dp else 0.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(5.dp),
                    ) {
                        if (showProjectBadge) {
                            SkeinProjectTile(
                                name = displayProjectName,
                                size = 12.dp,
                                iconPngBase64 = projectIconPngBase64,
                                iconHash = projectIconHash,
                            )
                            Text(
                                text = "$displayProjectName ·",
                                style = MaterialTheme.typography.bodySmall.copy(
                                    fontSize = 11.5.sp,
                                    lineHeight = 15.sp,
                                ),
                                color = colors.textMuted,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        if (session.parentSessionId.isNotBlank()) {
                            val resolvedParentTitle = parentDisplayTitle.trim().ifEmpty {
                                val pid = session.parentSessionId.trim()
                                if (pid.length > 12) "${pid.take(12)}…" else pid
                            }
                            val lineagePillLabel = if (lineageDepth == 1) {
                                skeinString(SkeinStr.sidebar_child_badge)
                            } else {
                                skeinString(SkeinStr.thread_parent_badge, resolvedParentTitle)
                            }
                            SkeinSubagentLineagePill(
                                label = lineagePillLabel,
                                constrainWidth = lineageDepth != 1,
                            )
                        }
                        Icon(
                            imageVector = Icons.Outlined.AccountTree,
                            contentDescription = null,
                            tint = colors.textMuted.copy(alpha = 0.78f),
                            modifier = Modifier.size(12.dp),
                        )
                        Text(
                            text = displayBranch,
                            style = MaterialTheme.typography.bodySmall.copy(
                                fontSize = 12.sp,
                                lineHeight = 15.sp,
                            ),
                            fontWeight = FontWeight.Normal,
                            color = colors.textMuted,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f),
                        )
                        if (overlapCount > 0) {
                            Text(
                                text = "⚠ $overlapCount",
                                style = SkeinTypographyTokens.monoSmall.copy(fontSize = 10.5.sp, lineHeight = 14.sp),
                                color = tokens.statusApproval,
                                maxLines = 1,
                                softWrap = false,
                            )
                        }
                        if (session.archived) {
                            Text(
                                text = skeinString(SkeinStr.sidebar_archived_badge),
                                style = MaterialTheme.typography.labelSmall.copy(
                                    fontFamily = MaterialTheme.typography.labelMedium.fontFamily,
                                    fontSize = 10.5.sp,
                                    lineHeight = 14.sp,
                                ),
                                color = tokens.statusMuted,
                                maxLines = 1,
                                softWrap = false,
                            )
                        }
                        if (additions > 0 || deletions > 0) {
                            DiffStatsText(additions = additions, deletions = deletions)
                        }
                    }
                }
            }

            if (showInlineNestedConnector) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .defaultMinSize(minHeight = 48.dp)
                        .height(IntrinsicSize.Min),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    SkeinNestedTreeConnector(
                        showOuterRail = false,
                        outerStemContinues = false,
                        isLastSubChild = isLastInlineNestedBranch,
                        elbowOffsetY = 16.dp,
                        modifier = Modifier
                            .width(20.dp)
                            .fillMaxHeight(),
                    )
                    Row(
                        modifier = Modifier
                            .weight(1f)
                            .padding(vertical = rowVerticalPad),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(7.dp),
                        content = rowInnerContent,
                    )
                }
            } else {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(7.dp),
                    content = rowInnerContent,
                )
            }
        }

        DropdownMenu(
            expanded = menuExpanded,
            onDismissRequest = { menuExpanded = false },
            containerColor = tokens.popoverBg,
            shape = RoundedCornerShape(12.dp),
        ) {
            DropdownMenuItem(
                enabled = !isSleeping,
                leadingIcon = {
                    Icon(
                        imageVector = Icons.Outlined.Bedtime,
                        contentDescription = null,
                        tint = if (isSleeping) colors.textMuted else colors.text,
                        modifier = Modifier.size(17.dp),
                    )
                },
                text = {
                    Text(
                        text = skeinString(SkeinStr.session_action_sleep),
                        color = if (isSleeping) colors.textMuted else colors.text,
                    )
                },
                onClick = {
                    menuExpanded = false
                    onSleep()
                },
            )
            DropdownMenuItem(
                leadingIcon = {
                    Icon(
                        imageVector = Icons.Outlined.NotificationsNone,
                        contentDescription = null,
                        tint = colors.text,
                        modifier = Modifier.size(17.dp),
                    )
                },
                text = {
                    Text(
                        text = skeinString(
                            if (session.unread) SkeinStr.session_action_mark_read else SkeinStr.session_action_mark_unread,
                        ),
                        color = colors.text,
                    )
                },
                onClick = {
                    menuExpanded = false
                    onToggleUnread()
                },
            )
            DropdownMenuItem(
                leadingIcon = {
                    Icon(
                        imageVector = Icons.Outlined.NotificationsOff,
                        contentDescription = null,
                        tint = colors.text,
                        modifier = Modifier.size(17.dp),
                    )
                },
                text = {
                    Text(
                        text = skeinString(
                            if (session.muted) SkeinStr.session_action_unmute else SkeinStr.session_action_mute,
                        ),
                        color = colors.text,
                    )
                },
                onClick = {
                    menuExpanded = false
                    onToggleMute()
                },
            )
            HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)
            if (!session.archived) {
                DropdownMenuItem(
                    leadingIcon = {
                        Icon(
                            imageVector = if (session.pinned) Icons.Filled.PushPin else Icons.Outlined.PushPin,
                            contentDescription = null,
                            tint = if (session.pinned) colors.activeControlTint else colors.text,
                            modifier = Modifier.size(17.dp),
                        )
                    },
                    text = {
                        Text(
                            text = skeinString(
                                if (session.pinned) SkeinStr.thread_action_unpin else SkeinStr.thread_action_pin,
                            ),
                            color = colors.text,
                        )
                    },
                    onClick = {
                        menuExpanded = false
                        onTogglePin()
                    },
                )
            }
            DropdownMenuItem(
                leadingIcon = {
                    Icon(
                        imageVector = Icons.Outlined.Edit,
                        contentDescription = null,
                        tint = colors.text,
                        modifier = Modifier.size(17.dp),
                    )
                },
                text = {
                    Text(
                        text = skeinString(SkeinStr.thread_action_rename),
                        color = colors.text,
                    )
                },
                onClick = {
                    menuExpanded = false
                    onRename()
                },
            )
            DropdownMenuItem(
                leadingIcon = {
                    Icon(
                        imageVector = if (session.archived) Icons.Outlined.Unarchive else Icons.Outlined.Archive,
                        contentDescription = null,
                        tint = colors.text,
                        modifier = Modifier.size(17.dp),
                    )
                },
                text = {
                    Text(
                        text = skeinString(
                            if (session.archived) SkeinStr.thread_action_reactivate else SkeinStr.thread_action_archive,
                        ),
                        color = colors.text,
                    )
                },
                onClick = {
                    menuExpanded = false
                    onToggleArchive()
                },
            )
            if (savedDraft != null && onDiscardDraft != null) {
                DropdownMenuItem(
                    leadingIcon = {
                        Icon(
                            imageVector = Icons.Outlined.DeleteOutline,
                            contentDescription = null,
                            tint = tokens.statusFailed,
                            modifier = Modifier.size(17.dp),
                        )
                    },
                    text = {
                        Text(
                            text = skeinString(SkeinStr.sidebar_draft_discard),
                            color = tokens.statusFailed,
                        )
                    },
                    onClick = {
                        menuExpanded = false
                        onDiscardDraft()
                    },
                )
            }
            HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)
            DropdownMenuItem(
                leadingIcon = {
                    Icon(
                        imageVector = Icons.Outlined.DeleteOutline,
                        contentDescription = null,
                        tint = tokens.statusFailed,
                        modifier = Modifier.size(17.dp),
                    )
                },
                text = {
                    Text(
                        text = skeinString(SkeinStr.session_action_delete),
                        color = tokens.statusFailed,
                    )
                },
                onClick = {
                    menuExpanded = false
                    onDelete()
                },
            )
        }
    }
}

@Composable
internal fun SkeinNewSessionDraftRow(
    draft: DraftSessionState,
    projectName: String,
    projectIconPngBase64: String = "",
    projectIconHash: String = "",
    shape: Shape,
    showBottomDivider: Boolean,
    selected: Boolean,
    showProjectBadge: Boolean,
    containerColor: Color = SkeinTheme.cardBg,
    selectedContainerColor: Color = SkeinTheme.tokens.insetSidebarSelectedBg,
    surfaceBackdropColor: Color = SkeinTheme.paneCanvas,
    onClick: () -> Unit,
    onBeforeOpenMenu: () -> Unit = {},
    onDiscard: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val haptics = LocalHapticFeedback.current
    var menuExpanded by remember { mutableStateOf(false) }

    val displayProjectName = projectName.ifBlank { skeinString(SkeinStr.sidebar_no_project) }
    val displayBranch = draft.branch.ifBlank { draft.baseBranch.ifBlank { "main" } }
    val displayHarnesses = listOf(canonicalHarnessKind(draft.harness).ifEmpty { ProtocolConstants.HARNESS_CODEX })
    val leadingSlotWidth = sessionHarnessStackWidth(displayHarnesses.size, compact = false)
    val rawRowSurfaceColor = if (selected) selectedContainerColor else containerColor
    val badgeRingColor = when {
        rawRowSurfaceColor.alpha > 0f -> rawRowSurfaceColor
        surfaceBackdropColor.alpha > 0f -> surfaceBackdropColor
        else -> colors.surfaceInset
    }
    val currentLocale = LocalSkeinLocale.current
    val draftSnippet = if (!selected) {
        formatComposerDraftSnippet(
            text = draft.prompt,
            attachments = draft.attachments,
            imageLabel = skeinString(currentLocale, SkeinStr.sidebar_draft_image),
            attachmentLabel = skeinString(currentLocale, SkeinStr.sidebar_draft_attachment),
            attachmentsCountLabel = { count -> skeinString(currentLocale, SkeinStr.sidebar_draft_attachments_count, count) },
        )
    } else {
        ""
    }

    Box {
        SkeinSegmentedRow(
            shape = shape,
            modifier = Modifier.defaultMinSize(minHeight = 48.dp),
            selected = selected,
            containerColor = containerColor,
            selectedContainerColor = selectedContainerColor,
            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 7.dp),
            showBottomDivider = showBottomDivider,
            dividerStartIndent = 10.dp,
            onClick = onClick,
            onLongClick = {
                onBeforeOpenMenu()
                haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                menuExpanded = true
            },
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = 34.dp),
                verticalArrangement = Arrangement.spacedBy(2.dp, Alignment.CenterVertically),
            ) {
                // Line 1: Harness icon + New Thread title
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    SessionHarnessIconStack(
                        harnesses = displayHarnesses,
                        selected = selected,
                        compact = false,
                        badgeRingColor = badgeRingColor,
                    )
                    Text(
                        text = skeinString(SkeinStr.sidebar_new_thread),
                        style = MaterialTheme.typography.titleSmall.copy(
                            fontSize = 14.sp,
                            lineHeight = 19.sp,
                        ),
                        fontWeight = FontWeight.Medium,
                        color = colors.text,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                }

                // Draft preview line (WeChat-style)
                if (draftSnippet.isNotEmpty()) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(start = if (leadingSlotWidth > 0.dp) leadingSlotWidth + 6.dp else 0.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        Text(
                            text = skeinString(SkeinStr.sidebar_draft_prefix),
                            style = MaterialTheme.typography.bodySmall.copy(
                                fontSize = 12.sp,
                                lineHeight = 15.sp,
                            ),
                            fontWeight = FontWeight.SemiBold,
                            color = tokens.statusFailed,
                            maxLines = 1,
                            softWrap = false,
                        )
                        Text(
                            text = draftSnippet,
                            style = MaterialTheme.typography.bodySmall.copy(
                                fontSize = 12.sp,
                                lineHeight = 15.sp,
                            ),
                            color = colors.textMuted,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f),
                        )
                    }
                }

                // Line 2: optional project badge + branch
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(start = if (leadingSlotWidth > 0.dp) leadingSlotWidth + 6.dp else 0.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    if (showProjectBadge) {
                        SkeinProjectTile(
                            name = displayProjectName,
                            size = 12.dp,
                            iconPngBase64 = projectIconPngBase64,
                            iconHash = projectIconHash,
                        )
                        Text(
                            text = "$displayProjectName ·",
                            style = MaterialTheme.typography.bodySmall.copy(
                                fontSize = 11.5.sp,
                                lineHeight = 15.sp,
                            ),
                            color = colors.textMuted,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    Icon(
                        imageVector = Icons.Outlined.AccountTree,
                        contentDescription = null,
                        tint = colors.textMuted.copy(alpha = 0.78f),
                        modifier = Modifier.size(12.dp),
                    )
                    Text(
                        text = displayBranch,
                        style = MaterialTheme.typography.bodySmall.copy(
                            fontSize = 12.sp,
                            lineHeight = 15.sp,
                        ),
                        fontWeight = FontWeight.Normal,
                        color = colors.textMuted,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                }
            }
        }

        DropdownMenu(
            expanded = menuExpanded,
            onDismissRequest = { menuExpanded = false },
            containerColor = tokens.popoverBg,
            shape = RoundedCornerShape(12.dp),
        ) {
            DropdownMenuItem(
                leadingIcon = {
                    Icon(
                        imageVector = Icons.Outlined.DeleteOutline,
                        contentDescription = null,
                        tint = tokens.statusFailed,
                        modifier = Modifier.size(17.dp),
                    )
                },
                text = {
                    Text(
                        text = skeinString(SkeinStr.sidebar_draft_discard),
                        color = tokens.statusFailed,
                    )
                },
                onClick = {
                    menuExpanded = false
                    onDiscard()
                },
            )
        }
    }
}

@Composable
private fun SkeinSubagentLineagePill(
    label: String,
    constrainWidth: Boolean,
    modifier: Modifier = Modifier,
) {
    val tokens = SkeinTheme.tokens
    val pillTint = tokens.statusPlan
    Surface(
        shape = RoundedCornerShape(4.dp),
        color = pillTint.copy(alpha = 0.12f),
        border = BorderStroke(0.5.dp, pillTint.copy(alpha = 0.30f)),
        modifier = modifier.then(
            if (constrainWidth) Modifier.widthIn(max = 148.dp) else Modifier,
        ),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 5.dp, vertical = 1.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            Text(
                text = "↳",
                style = SkeinTypographyTokens.monoSmall.copy(
                    fontSize = 10.5.sp,
                    lineHeight = 13.sp,
                ),
                fontWeight = FontWeight.SemiBold,
                color = pillTint,
                maxLines = 1,
                softWrap = false,
            )
            Text(
                text = label,
                style = MaterialTheme.typography.labelSmall.copy(
                    fontFamily = MaterialTheme.typography.labelMedium.fontFamily,
                    fontSize = 10.5.sp,
                    lineHeight = 13.sp,
                ),
                fontWeight = FontWeight.SemiBold,
                color = pillTint,
                maxLines = 1,
                softWrap = false,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

private const val SessionHarnessStackMaxVisible = 3

internal fun sessionHarnessStackWidth(count: Int, compact: Boolean = false): Dp = when {
    count <= 0 -> 0.dp
    count == 1 -> if (compact) 13.dp else 15.dp
    else -> {
        val visible = count.coerceAtMost(SessionHarnessStackMaxVisible)
        if (compact) {
            14.dp + 9.dp * (visible - 1)
        } else {
            16.dp + 10.dp * (visible - 1)
        }
    }
}

@Composable
private fun SessionHarnessIconStack(
    harnesses: List<String>,
    selected: Boolean,
    compact: Boolean = false,
    showUnreadBadge: Boolean = false,
    unreadBadgeContentDescription: String = "",
    badgeRingColor: Color = SkeinTheme.cardBg,
    modifier: Modifier = Modifier,
) {
    if (harnesses.isEmpty()) return
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val badgeOffset = if (compact) 2.5.dp else 3.dp
    if (harnesses.size == 1) {
        val primary = harnesses.first()
        val singleSize = if (compact) 13.dp else 15.dp
        val harnessCd = skeinString(
            SkeinStr.sidebar_last_turn_harness_cd,
            harnessShortName(primary),
        )
        if (showUnreadBadge) {
            Box(
                modifier = modifier.size(singleSize),
                contentAlignment = Alignment.Center,
            ) {
                CompositionLocalProvider(
                    LocalContentColor provides if (selected) colors.text else colors.textMuted,
                ) {
                    BrandLogo(
                        brand = resolveHarnessBrand(primary),
                        size = singleSize,
                        contentDescription = harnessCd,
                    )
                }
                SidebarUnreadCornerBadge(
                    ringColor = badgeRingColor,
                    contentDescription = unreadBadgeContentDescription,
                    compact = compact,
                    modifier = Modifier
                        .align(Alignment.TopEnd)
                        .offset(x = badgeOffset, y = -badgeOffset),
                )
            }
        } else {
            CompositionLocalProvider(
                LocalContentColor provides if (selected) colors.text else colors.textMuted,
            ) {
                BrandLogo(
                    brand = resolveHarnessBrand(primary),
                    size = singleSize,
                    contentDescription = harnessCd,
                    modifier = modifier,
                )
            }
        }
        return
    }

    val visible = harnesses.take(SessionHarnessStackMaxVisible)
    val mainName = harnessShortName(visible.first())
    val othersNames = harnesses.drop(1).map(::harnessShortName).filter(String::isNotBlank).joinToString(", ")
    val stackCd = skeinString(SkeinStr.sidebar_harness_stack_cd, mainName, othersNames)
    val chipSize = if (compact) 14.dp else 16.dp
    val innerLogoSize = if (compact) 9.dp else 10.dp
    val stride = if (compact) 9.dp else 10.dp
    val totalWidth = sessionHarnessStackWidth(visible.size, compact = compact)

    Box(
        modifier = modifier
            .width(totalWidth)
            .height(chipSize)
            .semantics(mergeDescendants = true) {
                contentDescription = stackCd
            },
    ) {
        // Draw back-to-front so index 0 (the main session's harness) sits
        // leftmost and unobstructed on top of overlapping secondary icons.
        for (index in visible.lastIndex downTo 0) {
            val h = visible[index]
            val chipBg = if (index == 0) tokens.cardBg else tokens.trayBg
            val logoTint = if (index == 0 || selected) colors.text else colors.textMuted
            Box(
                modifier = Modifier
                    .offset(x = stride * index)
                    .size(chipSize)
                    .clip(CircleShape)
                    .background(chipBg)
                    .border(1.dp, tokens.hairlineBorder, CircleShape),
                contentAlignment = Alignment.Center,
            ) {
                CompositionLocalProvider(LocalContentColor provides logoTint) {
                    BrandLogo(
                        brand = resolveHarnessBrand(h),
                        size = innerLogoSize,
                        contentDescription = null,
                    )
                }
            }
        }
        if (showUnreadBadge) {
            SidebarUnreadCornerBadge(
                ringColor = badgeRingColor,
                contentDescription = unreadBadgeContentDescription,
                compact = compact,
                modifier = Modifier
                    .align(Alignment.TopEnd)
                    .offset(x = badgeOffset, y = -badgeOffset),
            )
        }
    }
}

@Composable
private fun SessionStatusInline(
    trailingKind: SidebarTrailingKind,
    pendingApprovalCount: Int,
    activeSubagentCount: Int = 0,
    completedAtIso: String = "",
    waitingElapsedMs: Long? = null,
    workingElapsedMs: Long? = null,
    escalationTier: EscalationTier = EscalationTier.NONE,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val localeTag = LocalSkeinLocale.current
    when (trailingKind) {
        SidebarTrailingKind.APPROVAL_QUESTION,
        SidebarTrailingKind.APPROVAL,
        -> {
            val isQuestion = trailingKind == SidebarTrailingKind.APPROVAL_QUESTION
            val badgeColor = if (isQuestion) tokens.statusPlan else tokens.statusApproval
            val desc = skeinString(
                if (isQuestion) SkeinStr.approval_boundary_question else SkeinStr.sidebar_badge_approval,
            )
            val elapsedLabel = waitingElapsedMs?.let {
                formatElapsedCompact(it, SkeinStringCatalog, localeTag)
            }.orEmpty()
            val showEscalatedChip = escalationTier >= EscalationTier.RING && elapsedLabel.isNotBlank()
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                if (elapsedLabel.isNotBlank()) {
                    if (showEscalatedChip) {
                        Surface(
                            shape = RoundedCornerShape(RadiusSM),
                            color = badgeColor.copy(
                                alpha = if (escalationTier == EscalationTier.NUDGE) 0.18f else 0.10f,
                            ),
                            border = BorderStroke(
                                width = 0.5.dp,
                                color = badgeColor.copy(
                                    alpha = if (escalationTier == EscalationTier.NUDGE) 0.55f else 0.35f,
                                ),
                            ),
                        ) {
                            Text(
                                text = elapsedLabel,
                                color = badgeColor,
                                style = MaterialTheme.typography.labelSmall.copy(
                                    fontFamily = MaterialTheme.typography.labelMedium.fontFamily,
                                    fontSize = 10.5.sp,
                                    lineHeight = 13.sp,
                                    fontFeatureSettings = "tnum",
                                ),
                                fontWeight = FontWeight.SemiBold,
                                maxLines = 1,
                                softWrap = false,
                                modifier = Modifier.padding(horizontal = 5.dp, vertical = 1.dp),
                            )
                        }
                    } else {
                        Text(
                            text = elapsedLabel,
                            color = badgeColor,
                            style = MaterialTheme.typography.labelSmall.copy(
                                fontFamily = MaterialTheme.typography.labelMedium.fontFamily,
                                fontSize = 11.sp,
                                lineHeight = 14.sp,
                                fontFeatureSettings = "tnum",
                            ),
                            fontWeight = FontWeight.Medium,
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }
                SkeinApprovalQuestionCircle(
                    size = 16.dp,
                    color = badgeColor,
                    contentDescription = desc,
                )
                if (pendingApprovalCount > 1) {
                    Text(
                        text = pendingApprovalCount.toString(),
                        color = badgeColor,
                        style = MaterialTheme.typography.labelSmall.copy(
                            fontFamily = MaterialTheme.typography.labelMedium.fontFamily,
                            fontSize = 11.sp,
                            lineHeight = 14.sp,
                            fontFeatureSettings = "tnum",
                        ),
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
            }
        }

        SidebarTrailingKind.ERROR -> {
            Text(
                text = "✕",
                color = tokens.statusFailed,
                style = MaterialTheme.typography.labelSmall.copy(
                    fontFamily = MaterialTheme.typography.labelMedium.fontFamily,
                    fontSize = 12.sp,
                    lineHeight = 15.sp,
                ),
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                softWrap = false,
            )
        }

        SidebarTrailingKind.WORKING -> {
            val elapsedLabel = workingElapsedMs?.let {
                formatElapsedCompact(it, SkeinStringCatalog, localeTag)
            }.orEmpty()
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                if (elapsedLabel.isNotBlank()) {
                    Text(
                        text = elapsedLabel,
                        color = colors.textMuted,
                        style = MaterialTheme.typography.labelSmall.copy(
                            fontFamily = MaterialTheme.typography.labelMedium.fontFamily,
                            fontSize = 11.sp,
                            lineHeight = 14.sp,
                            fontFeatureSettings = "tnum",
                        ),
                        maxLines = 1,
                        softWrap = false,
                    )
                }
                BraidedThinkingIndicator(
                    color = tokens.statusWorking,
                    modifier = Modifier.size(width = 16.dp, height = 10.dp),
                )
            }
        }

        SidebarTrailingKind.SUBAGENT_WORKING -> {
            val elapsedLabel = workingElapsedMs?.let {
                formatElapsedCompact(it, SkeinStringCatalog, localeTag)
            }.orEmpty()
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                if (elapsedLabel.isNotBlank()) {
                    Text(
                        text = elapsedLabel,
                        color = colors.textMuted,
                        style = MaterialTheme.typography.labelSmall.copy(
                            fontFamily = MaterialTheme.typography.labelMedium.fontFamily,
                            fontSize = 11.sp,
                            lineHeight = 14.sp,
                            fontFeatureSettings = "tnum",
                        ),
                        maxLines = 1,
                        softWrap = false,
                    )
                }
                BraidedThinkingIndicator(
                    color = tokens.statusWorking,
                    modifier = Modifier.size(width = 14.dp, height = 10.dp),
                )
                Text(
                    text = if (activeSubagentCount == 1) {
                        skeinString(SkeinStr.sidebar_subagent_running_one)
                    } else {
                        skeinString(SkeinStr.sidebar_subagent_running_many, activeSubagentCount)
                    },
                    color = tokens.statusWorking,
                    style = MaterialTheme.typography.labelSmall.copy(
                        fontSize = 11.sp,
                        lineHeight = 14.sp,
                        fontFeatureSettings = "tnum",
                    ),
                    fontWeight = FontWeight.Medium,
                    maxLines = 1,
                    softWrap = false,
                )
            }
        }

        SidebarTrailingKind.UNREAD_DONE -> {
            SkeinDoneCheckCircle(
                size = 16.dp,
                color = tokens.statusDone,
                contentDescription = skeinString(SkeinStr.sidebar_badge_done),
            )
        }

        SidebarTrailingKind.COMPLETED_AGE -> {
            val nowEpochMs = LocalSessionAgeClock.current.nowEpochMs
            val localeTag = LocalSkeinLocale.current
            val ageText = formatSessionCompletedAge(
                completedAtIso = completedAtIso,
                nowEpochMs = nowEpochMs,
                localeTag = localeTag,
            )
            if (ageText.isNotBlank()) {
                Text(
                    text = ageText,
                    color = colors.textMuted,
                    style = MaterialTheme.typography.labelSmall.copy(
                        fontFamily = MaterialTheme.typography.labelMedium.fontFamily,
                        fontSize = 11.sp,
                        lineHeight = 14.sp,
                        fontFeatureSettings = "tnum",
                    ),
                    maxLines = 1,
                    softWrap = false,
                )
            }
        }

        SidebarTrailingKind.SLEEPING -> {
            Text(
                text = "☾",
                color = colors.textMuted,
                style = MaterialTheme.typography.labelSmall.copy(
                    fontFamily = MaterialTheme.typography.labelMedium.fontFamily,
                    fontSize = 11.sp,
                    lineHeight = 14.sp,
                    fontFeatureSettings = "tnum",
                ),
                maxLines = 1,
                softWrap = false,
            )
        }

        SidebarTrailingKind.NONE -> Unit
    }
}

/**
 * Formats elapsed time since a session's last completion relative to [nowEpochMs]
 * in compact bilingual format (`en-US`: `now` / `5s ago` / `5m ago` / `5h ago` / `5d ago`;
 * `zh-CN`: `刚刚` / `5s前` / `5m前` / `5h前` / `5d前`), matching Desktop 1:1.
 */
internal fun formatSessionCompletedAge(
    completedAtIso: String?,
    nowEpochMs: Long = currentEpochMillis(),
    localeTag: String = "en-US",
): String {
    val bucket = computeRelativeAgeBucket(completedAtIso, nowEpochMs)
    return when (bucket.unit) {
        RelativeAgeUnit.JUST_NOW -> skeinString(localeTag, SkeinStr.sidebar_completed_age_just_now)
        RelativeAgeUnit.SECONDS -> skeinString(localeTag, SkeinStr.sidebar_completed_age_seconds, bucket.count)
        RelativeAgeUnit.MINUTES -> skeinString(localeTag, SkeinStr.sidebar_completed_age_minutes, bucket.count)
        RelativeAgeUnit.HOURS -> skeinString(localeTag, SkeinStr.sidebar_completed_age_hours, bucket.count)
        RelativeAgeUnit.DAYS -> skeinString(localeTag, SkeinStr.sidebar_completed_age_days, bucket.count)
        RelativeAgeUnit.NONE -> ""
    }
}

@Composable
private fun ProjectSectionHeader(
    project: Project,
    sessionCount: Int,
    collapsed: Boolean,
    horizontalPad: Dp,
    onToggle: () -> Unit,
    onNewDraft: () -> Unit,
    onRefreshWorktrees: () -> Unit,
    onRemoveProject: () -> Unit,
    isBeingDragged: Boolean = false,
    canMoveUp: Boolean = false,
    canMoveDown: Boolean = false,
    onMoveUp: (() -> Unit)? = null,
    onMoveDown: (() -> Unit)? = null,
    onMoveToTop: (() -> Unit)? = null,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    if (isBeingDragged) {
        val slotFill = colors.activeControlTint.copy(alpha = 0.08f)
        val slotStroke = colors.activeControlTint.copy(alpha = 0.45f)
        val dashEffect = remember { PathEffect.dashPathEffect(floatArrayOf(12f, 8f), 0f) }
        Box(
            modifier = modifier
                .fillMaxWidth()
                .padding(
                    start = horizontalPad,
                    end = horizontalPad,
                    top = 8.dp,
                    bottom = 2.dp,
                )
                .height(44.dp)
                .clip(RoundedCornerShape(10.dp))
                .background(slotFill)
                .drawBehind {
                    val strokePx = 1.25.dp.toPx()
                    val cornerPx = 10.dp.toPx()
                    drawRoundRect(
                        color = slotStroke,
                        cornerRadius = CornerRadius(cornerPx, cornerPx),
                        style = Stroke(width = strokePx, pathEffect = dashEffect),
                    )
                },
        )
        return
    }
    val reducedMotion = rememberReducedMotion()
    var menuExpanded by remember { mutableStateOf(false) }
    val displayName = project.name.ifBlank { project.id }
    val toggleInteraction = remember { MutableInteractionSource() }
    val togglePressed by toggleInteraction.collectIsPressedAsState()
    val toggleBg by animateColorAsState(
        targetValue = if (togglePressed) tokens.surfacePressed else Color.Transparent,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "project-header-toggle-bg",
    )

    Row(
        modifier = modifier
            .fillMaxWidth()
            .padding(
                start = horizontalPad,
                end = horizontalPad,
                top = 8.dp,
                bottom = 2.dp,
            ),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        // 20.dp rounded-square project badge sits cleanly at the left edge directly above the tree stem.
        Row(
            modifier = Modifier
                .weight(1f)
                .defaultMinSize(minHeight = 40.dp)
                .clip(RoundedCornerShape(10.dp))
                .background(toggleBg)
                .clickable(
                    interactionSource = toggleInteraction,
                    indication = null,
                    role = Role.Button,
                    onClick = onToggle,
                )
                .padding(start = 2.dp, end = 6.dp, top = 6.dp, bottom = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            SkeinProjectTile(
                name = displayName,
                size = 20.dp,
                iconPngBase64 = project.iconPngBase64,
                iconHash = project.iconHash,
            )
            Text(
                text = displayName,
                color = colors.text,
                style = MaterialTheme.typography.titleSmall.copy(
                    fontSize = 14.sp,
                    lineHeight = 18.sp,
                ),
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false),
            )
            if (!project.isGit) {
                SessionsFlatTag(
                    label = skeinString(SkeinStr.workspace_kind_folder_badge),
                    accentColor = colors.textMuted,
                )
            }
            if (collapsed) {
                if (sessionCount > 0) {
                    GroupCountCapsule(count = sessionCount)
                }
                Icon(
                    imageVector = Icons.AutoMirrored.Outlined.KeyboardArrowRight,
                    contentDescription = null,
                    tint = colors.textMuted.copy(alpha = 0.72f),
                    modifier = Modifier.size(15.dp),
                )
            }
        }

        // Fixed-column trailing actions aligned with top-bar action and session card right edge.
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            SkeinTonalCircleButton(
                icon = Icons.Outlined.Add,
                contentDescription = skeinString(SkeinStr.sidebar_new_thread),
                onClick = onNewDraft,
                size = 32.dp,
                iconSize = 16.dp,
                containerColor = tokens.secondaryBtnBg,
                contentColor = colors.text,
            )
            Box {
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.MoreHoriz,
                    contentDescription = skeinString(SkeinStr.thread_action_more),
                    onClick = { menuExpanded = true },
                    size = 32.dp,
                    iconSize = 16.dp,
                    containerColor = tokens.secondaryBtnBg,
                    contentColor = colors.textMuted,
                )
                DropdownMenu(
                    expanded = menuExpanded,
                    onDismissRequest = { menuExpanded = false },
                    containerColor = tokens.popoverBg,
                    shape = RoundedCornerShape(12.dp),
                ) {
                    DropdownMenuItem(
                        leadingIcon = {
                            Icon(
                                imageVector = Icons.Outlined.Refresh,
                                contentDescription = null,
                                tint = colors.text,
                                modifier = Modifier.size(17.dp),
                            )
                        },
                        text = {
                            Text(
                                text = skeinString(SkeinStr.common_refresh),
                                color = colors.text,
                            )
                        },
                        onClick = {
                            menuExpanded = false
                            onRefreshWorktrees()
                        },
                    )
                    if (canMoveUp || canMoveDown) {
                        HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)
                        DropdownMenuItem(
                            enabled = canMoveUp && onMoveUp != null,
                            leadingIcon = {
                                Icon(
                                    imageVector = Icons.Outlined.ArrowUpward,
                                    contentDescription = null,
                                    tint = if (canMoveUp) colors.text else colors.textMuted,
                                    modifier = Modifier.size(17.dp),
                                )
                            },
                            text = {
                                Text(
                                    text = skeinString(SkeinStr.project_action_move_up),
                                    color = if (canMoveUp) colors.text else colors.textMuted,
                                )
                            },
                            onClick = {
                                menuExpanded = false
                                onMoveUp?.invoke()
                            },
                        )
                        DropdownMenuItem(
                            enabled = canMoveDown && onMoveDown != null,
                            leadingIcon = {
                                Icon(
                                    imageVector = Icons.Outlined.ArrowDownward,
                                    contentDescription = null,
                                    tint = if (canMoveDown) colors.text else colors.textMuted,
                                    modifier = Modifier.size(17.dp),
                                )
                            },
                            text = {
                                Text(
                                    text = skeinString(SkeinStr.project_action_move_down),
                                    color = if (canMoveDown) colors.text else colors.textMuted,
                                )
                            },
                            onClick = {
                                menuExpanded = false
                                onMoveDown?.invoke()
                            },
                        )
                        DropdownMenuItem(
                            enabled = canMoveUp && onMoveToTop != null,
                            leadingIcon = {
                                Icon(
                                    imageVector = Icons.Outlined.VerticalAlignTop,
                                    contentDescription = null,
                                    tint = if (canMoveUp) colors.text else colors.textMuted,
                                    modifier = Modifier.size(17.dp),
                                )
                            },
                            text = {
                                Text(
                                    text = skeinString(SkeinStr.project_action_move_top),
                                    color = if (canMoveUp) colors.text else colors.textMuted,
                                )
                            },
                            onClick = {
                                menuExpanded = false
                                onMoveToTop?.invoke()
                            },
                        )
                    }
                    HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)
                    DropdownMenuItem(
                        leadingIcon = {
                            Icon(
                                imageVector = Icons.Outlined.DeleteOutline,
                                contentDescription = null,
                                tint = tokens.statusFailed,
                                modifier = Modifier.size(17.dp),
                            )
                        },
                        text = {
                            Text(
                                text = skeinString(SkeinStr.project_remove_action),
                                color = tokens.statusFailed,
                            )
                        },
                        onClick = {
                            menuExpanded = false
                            onRemoveProject()
                        },
                    )
                }
            }
        }
    }
}

@Composable
internal fun RenameSessionDialog(
    currentTitle: String,
    onDismiss: () -> Unit,
    onSave: (String) -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    var draftTitle by remember(currentTitle) { mutableStateOf(currentTitle) }
    AlertDialog(
        onDismissRequest = onDismiss,
        containerColor = SkeinTheme.sheetBg,
        shape = RoundedCornerShape(16.dp),
        icon = {
            Icon(
                imageVector = Icons.Outlined.Edit,
                contentDescription = null,
                tint = colors.activeControlTint,
            )
        },
        title = {
            Text(
                text = skeinString(SkeinStr.thread_rename_title),
                color = colors.text,
                style = MaterialTheme.typography.titleLarge,
            )
        },
        text = {
            OutlinedTextField(
                value = draftTitle,
                onValueChange = { draftTitle = it },
                singleLine = true,
                placeholder = {
                    Text(
                        text = skeinString(SkeinStr.thread_rename_placeholder),
                        color = colors.textMuted,
                    )
                },
                shape = RoundedCornerShape(10.dp),
                colors = OutlinedTextFieldDefaults.colors(
                    focusedBorderColor = colors.activeControlTint,
                    unfocusedBorderColor = tokens.hairlineBorder,
                    focusedContainerColor = colors.surfaceInset,
                    unfocusedContainerColor = colors.surfaceInset,
                    focusedTextColor = colors.text,
                    unfocusedTextColor = colors.text,
                ),
                modifier = Modifier.fillMaxWidth(),
            )
        },
        confirmButton = {
            TextButton(
                onClick = { onSave(draftTitle.trim()) },
                enabled = draftTitle.isNotBlank(),
            ) {
                Text(
                    text = skeinString(SkeinStr.thread_rename_save),
                    color = if (draftTitle.isNotBlank()) colors.activeControlTint else colors.textMuted,
                    fontWeight = FontWeight.SemiBold,
                )
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) {
                Text(
                    text = skeinString(SkeinStr.common_cancel),
                    color = colors.textMuted,
                )
            }
        },
    )
}

@Composable
internal fun DeleteSessionConfirmDialog(
    sessionTitle: String,
    onDismiss: () -> Unit,
    onConfirm: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    AlertDialog(
        onDismissRequest = onDismiss,
        containerColor = SkeinTheme.sheetBg,
        shape = RoundedCornerShape(16.dp),
        icon = {
            Icon(
                imageVector = Icons.Outlined.DeleteOutline,
                contentDescription = null,
                tint = tokens.statusFailed,
            )
        },
        title = {
            Text(
                text = skeinString(SkeinStr.session_delete_confirm_title),
                color = colors.text,
                style = MaterialTheme.typography.titleLarge,
            )
        },
        text = {
            Text(
                text = skeinString(SkeinStr.session_delete_confirm_body, sessionTitle),
                color = colors.textMuted,
                style = MaterialTheme.typography.bodyMedium,
            )
        },
        confirmButton = {
            Button(
                onClick = onConfirm,
                shape = RoundedCornerShape(10.dp),
                colors = ButtonDefaults.buttonColors(
                    containerColor = tokens.statusFailed,
                    contentColor = SkeinTokens.contrastInk(tokens.statusFailed),
                ),
                modifier = Modifier.defaultMinSize(minWidth = 48.dp, minHeight = 48.dp),
            ) {
                Text(
                    text = skeinString(SkeinStr.session_delete_confirm_action),
                    fontWeight = FontWeight.SemiBold,
                )
            }
        },
        dismissButton = {
            TextButton(
                onClick = onDismiss,
                modifier = Modifier.defaultMinSize(minWidth = 48.dp, minHeight = 48.dp),
            ) {
                Text(
                    text = skeinString(SkeinStr.common_cancel),
                    color = colors.textMuted,
                )
            }
        },
    )
}

@Composable
private fun EmptyProjectOnboardingCard(
    onOpenProject: () -> Unit,
    onDismiss: () -> Unit,
    compactPane: Boolean = false,
) {
    val colors = SkeinTheme.colors
    val showMascot = shouldShowMascot(
        mascot = if (compactPane) null else SkeinMascot.Welcome,
        windowHeightDp = LocalSkeinWindowHeightDp.current,
    )
    SkeinOutlinedCard(
        modifier = Modifier.fillMaxWidth(),
        contentSpacing = Space3,
        contentPadding = PaddingValues(Space4),
    ) {
        if (showMascot) {
            Column(
                modifier = Modifier.fillMaxWidth(),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(SpaceSnug),
            ) {
                SkeinMascotImage(mascot = SkeinMascot.Welcome)
                Column(
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(Space1),
                ) {
                    Text(
                        text = skeinString(SkeinStr.project_empty_landing_title),
                        color = colors.text,
                        style = MaterialTheme.typography.titleMedium,
                        textAlign = TextAlign.Center,
                    )
                    Text(
                        text = skeinString(SkeinStr.project_empty_landing_body),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodySmall,
                        textAlign = TextAlign.Center,
                    )
                }
            }
        } else {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(Space3),
            ) {
                Box(
                    modifier = Modifier
                        .size(38.dp)
                        .clip(RoundedCornerShape(10.dp))
                        .background(colors.surfaceInset),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = Icons.Outlined.FolderOpen,
                        contentDescription = null,
                        tint = colors.activeControlTint,
                        modifier = Modifier.size(20.dp),
                    )
                }
                Column(verticalArrangement = Arrangement.spacedBy(SpaceHair)) {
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
                }
            }
        }
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(Space2),
        ) {
            Button(
                onClick = onOpenProject,
                modifier = Modifier
                    .weight(1f)
                    .height(36.dp),
                shape = RoundedCornerShape(9.dp),
                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                colors = skeinPrimaryButtonColors(),
            ) {
                Text(
                    text = skeinString(SkeinStr.project_open_btn),
                    style = MaterialTheme.typography.labelLarge.copy(fontSize = 12.5.sp),
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    softWrap = false,
                )
            }
            OutlinedButton(
                onClick = onDismiss,
                modifier = Modifier
                    .weight(1f)
                    .height(36.dp),
                shape = RoundedCornerShape(9.dp),
                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                border = BorderStroke(0.5.dp, colors.borderSubtle),
                colors = skeinOutlinedButtonColors(contentColor = colors.text),
            ) {
                Text(
                    text = skeinString(SkeinStr.common_dismiss),
                    style = MaterialTheme.typography.labelLarge.copy(fontSize = 12.5.sp),
                    maxLines = 1,
                    softWrap = false,
                )
            }
        }
    }
}

private fun stripParenCount(localized: String): String {
    val trimmed = localized.trimEnd()
    val idx = trimmed.lastIndexOf('(')
    return if (idx > 0 && trimmed.endsWith(')')) {
        trimmed.substring(0, idx).trimEnd()
    } else {
        localized
    }
}

private fun formatSessionTimestamp(iso: String): String {
    val trimmed = iso.trim()
    if (trimmed.isEmpty()) return ""
    val tsMs = IsoTimeParser.parseEpochMillis(trimmed) ?: return IsoTimeParser.formatShortTime(trimmed)
    val nowMs = currentEpochMillis()
    val diffSec = ((nowMs - tsMs) / 1000L).coerceAtLeast(0L)
    return when {
        diffSec < 86_400L -> IsoTimeParser.formatShortTime(trimmed)
        trimmed.length >= 10 -> trimmed.substring(5, 10)
        else -> IsoTimeParser.formatShortTime(trimmed)
    }
}

internal fun resolveSourceBranch(session: Session, uiState: SkeinUiState): String {
    val fromContext = session.sourceContext?.branch?.trim().orEmpty()
    if (fromContext.isNotEmpty()) return fromContext
    val fromWorktree = uiState.worktreeForSession(session.id)?.branch?.trim().orEmpty()
    if (fromWorktree.isNotEmpty()) return fromWorktree
    return session.worktreeId.trim()
}

@Preview
@Composable
private fun SessionsScreenPreview() {
    val state = remember { DemoPreviewBridgeClient().state }.collectAsState().value
    val snap = state.snapshot
    SkeinThemeProvider(themeId = SkeinThemeId.DUSK_DARK) {
        SessionsScreen(
            uiState = SkeinUiState(
                hosts = snap.hosts,
                projects = snap.projects,
                worktrees = snap.worktrees,
                sessions = snap.sessions.values.toList(),
                digests = state.digests,
                approvals = snap.allApprovals(),
                peerOverlaps = snap.peerOverlaps,
            ),
            actions = SkeinUiActions(),
        )
    }
}
