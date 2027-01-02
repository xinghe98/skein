package io.github.xinghe98.skein.ui.components

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.PlaylistAdd
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.resolve
import io.github.xinghe98.skein.i18n.skeinString
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.i18n.SkeinErrorLocalizer
import io.github.xinghe98.skein.protocol.ActiveSubagentItem
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.PlanStep
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.QuestionAnswer
import io.github.xinghe98.skein.protocol.QuestionPrompt
import io.github.xinghe98.skein.protocol.QueuedTurn
import io.github.xinghe98.skein.protocol.SessionErrorPayload
import io.github.xinghe98.skein.protocol.canonicalHarnessKind
import io.github.xinghe98.skein.protocol.isQuotaExhaustedRpcError
import io.github.xinghe98.skein.ui.theme.ActivityCategoryLoader
import io.github.xinghe98.skein.ui.theme.RadiusMD
import io.github.xinghe98.skein.ui.theme.RadiusSM
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.SpaceTight
import io.github.xinghe98.skein.ui.theme.controlTrayWidth
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.skeinPressScale

/**
 * Pure helper implementing the Plan Tray windowing invariant: when [steps] has more than
 * [maxUnwindowed] (6) steps, returns a centered window of [windowSize] (3) steps around the
 * active (`in_progress` or first `pending`) step so the tray stays compact above the composer.
 */
internal fun windowedPlanSteps(
    steps: List<PlanStep>,
    maxUnwindowed: Int = 6,
    windowSize: Int = 3,
): List<PlanStep> {
    if (steps.size <= maxUnwindowed) return steps
    val activeIdx = steps.indexOfFirst { it.status == ProtocolConstants.PLAN_IN_PROGRESS }
        .takeIf { it >= 0 }
        ?: steps.indexOfFirst { it.status == ProtocolConstants.PLAN_PENDING }.takeIf { it >= 0 }
        ?: steps.lastIndex
    val clampedWindow = windowSize.coerceIn(1, steps.size)
    val start = (activeIdx - clampedWindow / 2).coerceIn(0, steps.size - clampedWindow)
    return steps.subList(start, start + clampedWindow)
}

internal fun activePlanStep(steps: List<PlanStep>): PlanStep? =
    steps.firstOrNull { it.status == ProtocolConstants.PLAN_IN_PROGRESS }
        ?: steps.firstOrNull { it.status == ProtocolConstants.PLAN_PENDING }
        ?: steps.lastOrNull()

internal data class QueueTrayPresentation(
    val canPromote: Boolean,
    val showSteerNowAction: Boolean,
    val showAutoSteerHint: Boolean,
    val steerNowEnabled: Boolean,
    val removeEnabled: Boolean,
    val isInterruptMode: Boolean = false,
)

internal fun resolveQueueTrayPresentation(
    isRunning: Boolean,
    canSteer: Boolean,
    isHostSyncing: Boolean = false,
    supportsCancel: Boolean = true,
): QueueTrayPresentation {
    val canDirectSteerOrStart = !isRunning || canSteer
    val canInterruptPromote = isRunning && !canSteer && supportsCancel
    val canPromote = canDirectSteerOrStart || canInterruptPromote
    return QueueTrayPresentation(
        canPromote = canPromote,
        showSteerNowAction = canPromote,
        showAutoSteerHint = isRunning && !canSteer,
        steerNowEnabled = canPromote && !isHostSyncing,
        removeEnabled = !isHostSyncing,
        isInterruptMode = canInterruptPromote,
    )
}

internal fun isQuestionStepAnswered(
    question: QuestionPrompt,
    selectedIds: Set<String>,
    otherText: String,
): Boolean {
    if (question.skippable) return true
    return selectedIds.isNotEmpty() || otherText.trim().isNotEmpty()
}

internal fun buildQuestionAnswers(
    questions: List<QuestionPrompt>,
    selectedMap: Map<String, Set<String>>,
    otherMap: Map<String, String>,
): List<QuestionAnswer> =
    questions.mapIndexed { idx, q ->
        val qid = q.id.ifBlank { "q_$idx" }
        val orderedSelected = q.options
            .map { it.id }
            .filter { it in (selectedMap[qid].orEmpty()) }
        val otherText = otherMap[qid].orEmpty().trim()
        QuestionAnswer(
            questionId = qid,
            optionIds = orderedSelected,
            other = otherText,
        )
    }

@Stable
class QuestionDraftState(
    initialStepIndex: Int = 0,
    initialSelected: Map<String, Set<String>> = emptyMap(),
    initialOther: Map<String, String> = emptyMap(),
) {
    var stepIndex by mutableIntStateOf(initialStepIndex)
    val selectedByQuestion = mutableStateMapOf<String, Set<String>>().apply {
        putAll(initialSelected)
    }
    val otherByQuestion = mutableStateMapOf<String, String>().apply {
        putAll(initialOther)
    }
}

internal fun shouldShowSubagentsOrBackgroundTray(
    activeSubagents: List<ActiveSubagentItem>,
    isRunning: Boolean,
    isArchived: Boolean,
    sessionStatus: String,
    backgroundSubagents: Int,
    backgroundTools: Int,
): Boolean {
    if (activeSubagents.isNotEmpty()) return true
    if (isRunning || isArchived) return false
    val norm = sessionStatus.trim().lowercase()
    if (norm == ProtocolConstants.SESSION_STOPPED || norm == ProtocolConstants.SESSION_ERROR) {
        return false
    }
    return backgroundSubagents > 0 || backgroundTools > 0
}

@Composable
fun TelescopingTraysStack(
    planSteps: List<PlanStep>,
    queuedTurns: List<QueuedTurn>,
    lastError: SessionErrorPayload?,
    pendingApproval: ApprovalRequest?,
    approvalBoundary: String,
    isHostSyncing: Boolean,
    syncProgressLabel: String,
    canSteer: Boolean,
    isRunning: Boolean,
    onOpenPlanTab: () -> Unit,
    onPromoteQueuedTurn: (String) -> Unit,
    onDequeueTurn: (String) -> Unit,
    onApproveOnce: (ApprovalRequest) -> Unit,
    onApproveSession: (ApprovalRequest) -> Unit,
    onDenyApproval: (ApprovalRequest) -> Unit,
    modifier: Modifier = Modifier,
    supportsCancel: Boolean = true,
    onRespondQuestion: (ApprovalRequest, List<QuestionAnswer>, Boolean) -> Unit = { req, _, cancelled ->
        if (cancelled) onDenyApproval(req) else onApproveOnce(req)
    },
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
    onLinkClick: (MarkdownLinkTarget) -> Unit = {},
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    imageCacheScopeKey: String = "",
    recentArtifactPaths: List<String> = emptyList(),
    onPreviewArtifactPath: ((String) -> Unit)? = null,
    sessionId: String = "",
    activeSubagents: List<ActiveSubagentItem> = emptyList(),
    backgroundSubagents: Int = 0,
    backgroundTools: Int = 0,
    backgroundActivities: List<io.github.xinghe98.skein.protocol.BackgroundActivity> = emptyList(),
    sessionStatus: String = "",
    isArchived: Boolean = false,
    onStopBackgroundWait: (() -> Unit)? = null,
    onInspectSubagent: (String) -> Unit = {},
    onLocateSubagent: (ActiveSubagentItem) -> Unit = {},
    onOpenModelHarnessPicker: () -> Unit = {},
    onDismissSessionError: () -> Unit = {},
    pendingApprovalCount: Int = if (pendingApproval != null) 1 else 0,
    questionDrafts: MutableMap<String, QuestionDraftState>? = null,
    subagentsTrayExpanded: Boolean? = null,
    onSubagentsTrayExpandedChange: ((Boolean) -> Unit)? = null,
    isGitProject: Boolean = true,
) {
    val reducedMotion = rememberReducedMotion()
    val showSubagentsOrBgTray = shouldShowSubagentsOrBackgroundTray(
        activeSubagents = activeSubagents,
        isRunning = isRunning,
        isArchived = isArchived,
        sessionStatus = sessionStatus,
        backgroundSubagents = backgroundSubagents,
        backgroundTools = backgroundTools,
    )
    val showStopWaiting = !isRunning && supportsCancel && onStopBackgroundWait != null &&
        (backgroundSubagents > 0 || backgroundTools > 0)
    var lastPlanSteps by remember { mutableStateOf(planSteps) }
    var lastActiveSubagents by remember(sessionId) { mutableStateOf(activeSubagents) }
    var lastHasBgOnly by remember(sessionId) { mutableStateOf(false) }
    var lastBgSubagents by remember(sessionId) { mutableIntStateOf(0) }
    var lastBgTools by remember(sessionId) { mutableIntStateOf(0) }
    var lastQueuedTurns by remember { mutableStateOf(queuedTurns) }
    var lastErrorSnapshot by remember(sessionId) { mutableStateOf(lastError) }
    var lastApprovalSnapshot by remember { mutableStateOf(pendingApproval) }
    SideEffect {
        if (planSteps.isNotEmpty()) lastPlanSteps = planSteps
        if (activeSubagents.isNotEmpty()) {
            lastActiveSubagents = activeSubagents
            lastHasBgOnly = false
        } else if (showSubagentsOrBgTray) {
            lastHasBgOnly = true
            lastBgSubagents = backgroundSubagents
            lastBgTools = backgroundTools
        }
        if (queuedTurns.isNotEmpty()) lastQueuedTurns = queuedTurns
        if (lastError != null) lastErrorSnapshot = lastError
        if (pendingApproval != null) lastApprovalSnapshot = pendingApproval
    }

    BoxWithConstraints(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = Space3),
        contentAlignment = Alignment.BottomCenter,
    ) {
        val composerMaxW = maxWidth
        val step2W = controlTrayWidth(composerMaxW, step = 2)
        val step1W = controlTrayWidth(composerMaxW, step = 1)

        Column(
            modifier = Modifier.fillMaxWidth(),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            AnimatedVisibility(
                visible = planSteps.isNotEmpty(),
                enter = SkeinMotion.expandEnter(reducedMotion),
                exit = SkeinMotion.collapseExit(reducedMotion),
            ) {
                PlanTelescopingTray(
                    steps = if (planSteps.isNotEmpty()) planSteps else lastPlanSteps,
                    onEditPlan = onOpenPlanTab,
                    modifier = Modifier
                        .width(step2W)
                        .padding(bottom = SpaceTight),
                )
            }

            AnimatedVisibility(
                visible = showSubagentsOrBgTray,
                enter = SkeinMotion.expandEnter(reducedMotion),
                exit = SkeinMotion.collapseExit(reducedMotion),
            ) {
                val showBgOnly = activeSubagents.isEmpty() && (backgroundSubagents > 0 || backgroundTools > 0 || lastHasBgOnly)
                if (showBgOnly) {
                    val displayedBgSubagents = if (backgroundSubagents > 0 || backgroundTools > 0) {
                        backgroundSubagents
                    } else {
                        lastBgSubagents
                    }
                    val displayedBgTools = if (backgroundSubagents > 0 || backgroundTools > 0) {
                        backgroundTools
                    } else {
                        lastBgTools
                    }
                    if (displayedBgSubagents > 0 || displayedBgTools > 0) {
                        BackgroundActivityTelescopingTray(
                            backgroundSubagents = displayedBgSubagents,
                            backgroundTools = displayedBgTools,
                            backgroundActivities = backgroundActivities,
                            showStopWaiting = showStopWaiting,
                            onStopBackgroundWait = onStopBackgroundWait,
                            modifier = Modifier
                                .width(step1W)
                                .padding(bottom = SpaceTight),
                        )
                    }
                } else {
                    val displayedSubagents = if (activeSubagents.isNotEmpty()) {
                        activeSubagents
                    } else {
                        lastActiveSubagents
                    }
                    if (displayedSubagents.isNotEmpty()) {
                        ActiveSubagentsTelescopingTray(
                            sessionId = sessionId,
                            items = displayedSubagents,
                            onInspectSubagent = onInspectSubagent,
                            onLocateSubagent = onLocateSubagent,
                            showStopWaiting = showStopWaiting,
                            onStopBackgroundWait = onStopBackgroundWait,
                            expanded = subagentsTrayExpanded,
                            onExpandedChange = onSubagentsTrayExpandedChange,
                            modifier = Modifier
                                .width(step1W)
                                .padding(bottom = SpaceTight),
                        )
                    }
                }
            }

            AnimatedVisibility(
                visible = queuedTurns.isNotEmpty(),
                enter = SkeinMotion.expandEnter(reducedMotion),
                exit = SkeinMotion.collapseExit(reducedMotion),
            ) {
                val queuePresentation = resolveQueueTrayPresentation(
                    isRunning = isRunning,
                    canSteer = canSteer,
                    isHostSyncing = isHostSyncing,
                    supportsCancel = supportsCancel,
                )
                QueueTelescopingTray(
                    queuedTurns = if (queuedTurns.isNotEmpty()) queuedTurns else lastQueuedTurns,
                    presentation = queuePresentation,
                    isHostSyncing = isHostSyncing,
                    onPromote = onPromoteQueuedTurn,
                    onRemove = onDequeueTurn,
                    isGitProject = isGitProject,
                    modifier = Modifier
                        .width(step1W)
                        .padding(bottom = SpaceTight),
                )
            }

            AnimatedVisibility(
                visible = lastError != null,
                enter = SkeinMotion.expandEnter(reducedMotion),
                exit = SkeinMotion.collapseExit(reducedMotion),
            ) {
                val errPayload = lastError ?: lastErrorSnapshot
                if (errPayload != null) {
                    SessionErrorTrayCard(
                        payload = errPayload,
                        onOpenModelHarnessPicker = onOpenModelHarnessPicker,
                        onDismiss = onDismissSessionError,
                        modifier = Modifier
                            .width(step1W)
                            .padding(bottom = SpaceTight),
                    )
                }
            }

            AnimatedVisibility(
                visible = pendingApproval != null,
                enter = SkeinMotion.expandEnter(reducedMotion),
                exit = SkeinMotion.collapseExit(reducedMotion),
            ) {
                val activeApproval = pendingApproval ?: lastApprovalSnapshot
                if (activeApproval != null) {
                    if (activeApproval.isQuestion) {
                        StructuredQuestionTrayCard(
                            approval = activeApproval,
                            isSyncing = isHostSyncing,
                            syncProgressLabel = syncProgressLabel,
                            onSubmit = { answers -> onRespondQuestion(activeApproval, answers, false) },
                            onCancel = { onRespondQuestion(activeApproval, emptyList(), true) },
                            modifier = Modifier
                                .width(step1W)
                                .padding(bottom = SpaceTight),
                            linkContext = linkContext,
                            onLinkClick = onLinkClick,
                            onLoadWorkspaceImage = onLoadWorkspaceImage,
                            imageCacheScopeKey = imageCacheScopeKey,
                            recentArtifactPaths = recentArtifactPaths,
                            onPreviewArtifactPath = onPreviewArtifactPath,
                            questionDrafts = questionDrafts,
                        )
                    } else {
                        ApprovalTelescopingBanner(
                            approval = activeApproval,
                            boundary = approvalBoundary,
                            pendingApprovalCount = pendingApprovalCount.coerceAtLeast(1),
                            isSyncing = isHostSyncing,
                            syncProgressLabel = syncProgressLabel,
                            onApproveOnce = { onApproveOnce(activeApproval) },
                            onApproveSession = { onApproveSession(activeApproval) },
                            onDeny = { onDenyApproval(activeApproval) },
                            modifier = Modifier
                                .width(step1W)
                                .padding(bottom = SpaceTight),
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun PlanTelescopingTray(
    steps: List<PlanStep>,
    onEditPlan: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    var expanded by rememberSaveable { mutableStateOf(false) }
    val chevronRotation = SkeinMotion.rememberChevronRotation(
        expanded = expanded,
        label = "plan-tray-chevron",
    )

    val doneCount = steps.count { it.status == ProtocolConstants.PLAN_DONE }
    val allDone = doneCount == steps.size && steps.isNotEmpty()
    val targetProgress = if (steps.isNotEmpty()) doneCount.toFloat() / steps.size.toFloat() else 0f
    val animatedProgress by animateFloatAsState(
        targetValue = targetProgress.coerceIn(0f, 1f),
        animationSpec = SkeinMotion.defaultEffectsSpec(reducedMotion),
        label = "plan-tray-step-progress",
    )
    val progressColor by animateColorAsState(
        targetValue = if (allDone) tokens.statusDone else tokens.statusPlan,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "plan-tray-progress-color",
    )
    val current = activePlanStep(steps)
    val visibleSteps = windowedPlanSteps(steps)

    val summaryHeader = if (allDone) {
        skeinString(SkeinStr.plan_tray_all_done, steps.size)
    } else {
        val base = skeinString(SkeinStr.plan_tray_summary, doneCount, steps.size)
        val curTitle = current?.title?.trim().orEmpty()
        if (curTitle.isNotEmpty()) "$base · $curTitle" else base
    }

    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(22.dp),
        color = SkeinTheme.composerBg,
        border = BorderStroke(1.dp, colors.borderSubtle.copy(alpha = 0.65f)),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = 44.dp)
                    .clickable(role = Role.Button) { expanded = !expanded }
                    .padding(start = 14.dp, end = 8.dp, top = Space1, bottom = Space1),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
            ) {
                Text(
                    text = if (allDone) "✓" else "◐",
                    color = if (allDone) tokens.statusDone else tokens.statusPlan,
                    style = SkeinTypographyTokens.monoSmall,
                    fontWeight = FontWeight.Bold,
                )
                Text(
                    text = summaryHeader,
                    color = colors.text,
                    style = MaterialTheme.typography.bodySmall,
                    fontWeight = FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                Box(
                    modifier = Modifier
                        .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                        .clip(CircleShape)
                        .clickable(role = Role.Button, onClick = onEditPlan),
                    contentAlignment = Alignment.Center,
                ) {
                    Surface(
                        shape = CircleShape,
                        color = SkeinTheme.chipBg,
                        contentColor = colors.accent,
                    ) {
                        Box(
                            modifier = Modifier.padding(horizontal = 10.dp, vertical = 5.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                text = skeinString(SkeinStr.plan_tray_edit),
                                style = MaterialTheme.typography.labelMedium,
                                maxLines = 1,
                                softWrap = false,
                            )
                        }
                    }
                }
                Icon(
                    imageVector = Icons.Outlined.ExpandMore,
                    contentDescription = null,
                    tint = colors.textMuted,
                    modifier = Modifier
                        .padding(end = Space1)
                        .size(18.dp)
                        .rotate(chevronRotation),
                )
            }

            // Crisp 2.dp step-fill weft progress thread beneath header row
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 14.dp, end = 14.dp, bottom = 7.dp)
                    .height(2.dp)
                    .clip(CircleShape)
                    .background(tokens.hairlineBorder),
            ) {
                if (animatedProgress > 0.001f) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth(animatedProgress.coerceIn(0f, 1f))
                            .height(2.dp)
                            .clip(CircleShape)
                            .background(progressColor),
                    )
                }
            }

            AnimatedVisibility(
                visible = expanded,
                enter = SkeinMotion.expandEnter(reducedMotion),
                exit = SkeinMotion.collapseExit(reducedMotion),
            ) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(start = 14.dp, end = 14.dp, bottom = 10.dp),
                    verticalArrangement = Arrangement.spacedBy(Space1),
                ) {
                    visibleSteps.forEach { step ->
                        val (glyph, tint) = when (step.status) {
                            ProtocolConstants.PLAN_DONE -> "✓" to tokens.statusDone
                            ProtocolConstants.PLAN_IN_PROGRESS -> "◐" to tokens.statusWorking
                            ProtocolConstants.PLAN_FAILED -> "✕" to tokens.statusFailed
                            ProtocolConstants.PLAN_SKIPPED -> "–" to colors.textMuted
                            else -> "○" to colors.textMuted
                        }
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                        ) {
                            Text(
                                text = glyph,
                                color = tint,
                                style = SkeinTypographyTokens.monoSmall,
                                fontWeight = FontWeight.SemiBold,
                            )
                            Text(
                                text = step.title,
                                color = if (step.status == ProtocolConstants.PLAN_IN_PROGRESS) colors.text else colors.textMuted,
                                style = MaterialTheme.typography.bodySmall,
                                fontWeight = if (step.status == ProtocolConstants.PLAN_IN_PROGRESS) {
                                    FontWeight.Medium
                                } else {
                                    FontWeight.Normal
                                },
                                maxLines = 2,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f),
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun StopBackgroundWaitingPill(
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Box(
        modifier = modifier
            .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
            .clip(CircleShape)
            .clickable(role = Role.Button, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Surface(
            shape = CircleShape,
            color = SkeinTheme.chipBg,
            contentColor = colors.textMuted,
            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
        ) {
            Box(
                modifier = Modifier.padding(horizontal = 10.dp, vertical = 5.dp),
                contentAlignment = Alignment.Center,
            ) {
                Text(
                    text = skeinString(SkeinStr.bg_tray_stop_waiting),
                    style = MaterialTheme.typography.labelMedium,
                    fontWeight = FontWeight.Medium,
                    maxLines = 1,
                    softWrap = false,
                )
            }
        }
    }
}

@Composable
private fun BackgroundActivityTelescopingTray(
    backgroundSubagents: Int,
    backgroundTools: Int,
    backgroundActivities: List<io.github.xinghe98.skein.protocol.BackgroundActivity> = emptyList(),
    showStopWaiting: Boolean,
    onStopBackgroundWait: (() -> Unit)?,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    var expanded by rememberSaveable { mutableStateOf(false) }
    val summaryText = when {
        backgroundSubagents == 1 -> skeinString(SkeinStr.sidebar_subagent_running_one)
        backgroundSubagents > 1 -> skeinString(SkeinStr.sidebar_subagent_running_many, backgroundSubagents)
        backgroundTools == 1 -> skeinString(SkeinStr.bg_tools_tray_single)
        else -> skeinString(SkeinStr.bg_tools_tray_many, backgroundTools)
    }
    val earliestStartMs = backgroundActivities
        .asSequence()
        .map { it.startedAtMs }
        .filter { it > 0L }
        .minOrNull() ?: 0L
    val animationsActive = io.github.xinghe98.skein.ui.theme.LocalSkeinAnimationsActive.current
    var nowMs by remember(earliestStartMs) { mutableLongStateOf(io.github.xinghe98.skein.platform.currentEpochMillis()) }
    LaunchedEffect(earliestStartMs, animationsActive) {
        if (earliestStartMs <= 0L || !animationsActive) return@LaunchedEffect
        while (true) {
            kotlinx.coroutines.delay(1000L)
            nowMs = io.github.xinghe98.skein.platform.currentEpochMillis()
        }
    }

    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(22.dp),
        color = SkeinTheme.composerBg,
        border = BorderStroke(1.dp, tokens.statusBackground.copy(alpha = 0.36f)),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = 48.dp)
                    .let { base ->
                        if (backgroundActivities.isNotEmpty()) {
                            base.clickable(role = Role.Button) { expanded = !expanded }
                        } else {
                            base
                        }
                    }
                    .padding(start = 14.dp, end = 8.dp, top = Space1, bottom = Space1),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
            ) {
                CalmBackgroundPresenceRing(
                    color = tokens.statusBackground,
                    size = 15.dp,
                )
                Text(
                    text = summaryText,
                    color = tokens.statusBackground,
                    style = MaterialTheme.typography.bodySmall,
                    fontWeight = FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                if (earliestStartMs > 0L && !expanded) {
                    Text(
                        text = formatLiveWaitElapsed(nowMs - earliestStartMs),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.labelSmall.copy(fontFeatureSettings = "tnum"),
                        maxLines = 1,
                        softWrap = false,
                    )
                }
                if (backgroundActivities.isNotEmpty()) {
                    val chevronDeg = SkeinMotion.rememberChevronRotation(
                        expanded = expanded,
                        label = "bg-tray-chevron",
                    )
                    Icon(
                        imageVector = Icons.Outlined.ExpandMore,
                        contentDescription = null,
                        tint = colors.textMuted,
                        modifier = Modifier
                            .size(16.dp)
                            .rotate(chevronDeg),
                    )
                }
                if (showStopWaiting && onStopBackgroundWait != null) {
                    StopBackgroundWaitingPill(onClick = onStopBackgroundWait)
                }
            }
            AnimatedVisibility(
                visible = expanded && backgroundActivities.isNotEmpty(),
                enter = SkeinMotion.expandEnter(reducedMotion),
                exit = SkeinMotion.collapseExit(reducedMotion),
            ) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 12.dp, vertical = 6.dp),
                    verticalArrangement = Arrangement.spacedBy(SpaceTight),
                ) {
                    for (item in backgroundActivities) {
                        val kindLabel = when (item.kind.trim().lowercase()) {
                            ProtocolConstants.BG_ACTIVITY_SUBAGENT -> skeinString(SkeinStr.bg_activity_kind_subagent)
                            ProtocolConstants.BG_ACTIVITY_TIMER -> skeinString(SkeinStr.bg_activity_kind_timer)
                            ProtocolConstants.BG_ACTIVITY_PEER_WATCH -> skeinString(SkeinStr.bg_activity_kind_peer_watch)
                            ProtocolConstants.BG_ACTIVITY_SWARM -> skeinString(SkeinStr.bg_activity_kind_swarm)
                            else -> skeinString(SkeinStr.bg_activity_kind_command)
                        }
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(vertical = 2.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                        ) {
                            Box(
                                modifier = Modifier
                                    .clip(RoundedCornerShape(4.dp))
                                    .background(tokens.statusBackground.copy(alpha = 0.14f))
                                    .padding(horizontal = 6.dp, vertical = 2.dp),
                            ) {
                                Text(
                                    text = kindLabel,
                                    color = tokens.statusBackground,
                                    style = MaterialTheme.typography.labelSmall,
                                    fontWeight = FontWeight.Medium,
                                    maxLines = 1,
                                    softWrap = false,
                                )
                            }
                            Text(
                                text = item.title.ifBlank { item.id },
                                color = colors.text,
                                style = MaterialTheme.typography.bodySmall,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f),
                            )
                            if (item.startedAtMs > 0L) {
                                Text(
                                    text = formatLiveWaitElapsed(nowMs - item.startedAtMs),
                                    color = colors.textMuted,
                                    style = MaterialTheme.typography.labelSmall.copy(fontFeatureSettings = "tnum"),
                                    maxLines = 1,
                                    softWrap = false,
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ActiveSubagentsTelescopingTray(
    sessionId: String,
    items: List<ActiveSubagentItem>,
    onInspectSubagent: (String) -> Unit,
    onLocateSubagent: (ActiveSubagentItem) -> Unit,
    showStopWaiting: Boolean = false,
    onStopBackgroundWait: (() -> Unit)? = null,
    expanded: Boolean? = null,
    onExpandedChange: ((Boolean) -> Unit)? = null,
    modifier: Modifier = Modifier,
) {
    if (items.isEmpty()) return
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    var localExpanded by rememberSaveable(sessionId) { mutableStateOf(false) }
    val isExpanded = expanded ?: localExpanded
    val toggleExpanded: () -> Unit = {
        val next = !isExpanded
        if (expanded == null) localExpanded = next
        onExpandedChange?.invoke(next)
    }
    val chevronRotation = SkeinMotion.rememberChevronRotation(
        expanded = isExpanded,
        label = "active-subagents-tray-chevron",
    )

    val waitingCount = items.count { it.waitingApproval }
    val hasWaitingApproval = waitingCount > 0
    val allBackgroundWaiting = !hasWaitingApproval && items.all { it.backgroundWaiting }
    val first = items.first()
    val firstTitle = first.title.trim().ifEmpty {
        first.childSessionId.ifBlank { first.id }
    }
    val distinctHarnesses = remember(items) {
        items.mapNotNull { canonicalHarnessKind(it.harness).takeIf { h -> h.isNotEmpty() } }
            .distinct()
            .take(3)
    }
    val summaryHeader = when {
        hasWaitingApproval && items.size == 1 ->
            skeinString(SkeinStr.subagent_tray_approval_single, firstTitle)
        hasWaitingApproval ->
            skeinString(SkeinStr.subagent_tray_approval_many, items.size, waitingCount)
        allBackgroundWaiting && items.size == 1 ->
            skeinString(SkeinStr.subagent_tray_background_single, firstTitle)
        allBackgroundWaiting ->
            skeinString(SkeinStr.subagent_tray_background_many, items.size, firstTitle)
        items.size == 1 ->
            skeinString(SkeinStr.subagent_tray_running_single, firstTitle)
        else ->
            skeinString(SkeinStr.subagent_tray_running_many, items.size, firstTitle)
    }
    val targetBorderColor = when {
        hasWaitingApproval -> tokens.statusApproval.copy(alpha = 0.65f)
        allBackgroundWaiting -> tokens.statusWorking.copy(alpha = 0.30f)
        else -> colors.borderSubtle.copy(alpha = 0.65f)
    }
    val borderColor by animateColorAsState(
        targetValue = targetBorderColor,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "active-subagents-border",
    )

    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(22.dp),
        color = SkeinTheme.composerBg,
        border = BorderStroke(1.dp, borderColor),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = 48.dp)
                    .clickable(role = Role.Button, onClick = toggleExpanded)
                    .padding(start = 14.dp, end = 8.dp, top = Space1, bottom = Space1),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
            ) {
                when {
                    hasWaitingApproval -> {
                        Icon(
                            imageVector = Icons.Outlined.WarningAmber,
                            contentDescription = null,
                            tint = tokens.statusApproval,
                            modifier = Modifier.size(16.dp),
                        )
                    }
                    allBackgroundWaiting -> {
                        CalmBackgroundPresenceRing(
                            color = tokens.statusWorking,
                            size = 15.dp,
                        )
                    }
                    else -> {
                        ActivityCategoryLoader(
                            category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                            color = tokens.statusWorking,
                            mutedColor = colors.textMuted,
                            modifier = Modifier.size(15.dp),
                        )
                    }
                }

                if (distinctHarnesses.isNotEmpty()) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(3.dp),
                    ) {
                        distinctHarnesses.forEach { harness ->
                            CompositionLocalProvider(LocalContentColor provides colors.text) {
                                BrandLogo(
                                    brand = resolveHarnessBrand(harness),
                                    size = 14.dp,
                                    contentDescription = harnessShortName(harness),
                                )
                            }
                        }
                    }
                }

                Text(
                    text = summaryHeader,
                    color = if (hasWaitingApproval) tokens.statusApproval else colors.text,
                    style = MaterialTheme.typography.bodySmall,
                    fontWeight = FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )

                if (showStopWaiting && onStopBackgroundWait != null) {
                    StopBackgroundWaitingPill(onClick = onStopBackgroundWait)
                }

                if (items.size == 1 && first.waitingApproval && first.childSessionId.isNotBlank()) {
                    Box(
                        modifier = Modifier
                            .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                            .clip(CircleShape)
                            .clickable(role = Role.Button) { onInspectSubagent(first.childSessionId) },
                        contentAlignment = Alignment.Center,
                    ) {
                        Surface(
                            shape = CircleShape,
                            color = lerp(SkeinTheme.chipBg, tokens.statusApproval, 0.18f),
                            contentColor = tokens.statusApproval,
                        ) {
                            Box(
                                modifier = Modifier.padding(horizontal = 10.dp, vertical = 5.dp),
                                contentAlignment = Alignment.Center,
                            ) {
                                Text(
                                    text = skeinString(SkeinStr.subagent_tray_action_review),
                                    style = MaterialTheme.typography.labelMedium,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    softWrap = false,
                                )
                            }
                        }
                    }
                }

                Icon(
                    imageVector = Icons.Outlined.ExpandMore,
                    contentDescription = null,
                    tint = colors.textMuted,
                    modifier = Modifier
                        .padding(end = Space1)
                        .size(18.dp)
                        .rotate(chevronRotation),
                )
            }

            AnimatedVisibility(
                visible = isExpanded,
                enter = SkeinMotion.expandEnter(reducedMotion),
                exit = SkeinMotion.collapseExit(reducedMotion),
            ) {
                Column(modifier = Modifier.fillMaxWidth()) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 14.dp)
                            .height(0.5.dp)
                            .background(colors.borderSubtle.copy(alpha = 0.65f)),
                    )
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .heightIn(max = 188.dp)
                            .verticalScroll(rememberScrollState())
                            .padding(vertical = Space1),
                    ) {
                        items.forEach { item ->
                            val itemTitle = item.title.trim().ifEmpty {
                                item.childSessionId.ifBlank { item.id }
                            }
                            val statusTint = when {
                                item.waitingApproval -> tokens.statusApproval
                                item.backgroundWaiting -> tokens.statusWorking.copy(alpha = 0.65f)
                                else -> tokens.statusWorking
                            }
                            val modelMeta = listOf(item.model.trim(), item.reasoningEffort.trim())
                                .filter { it.isNotEmpty() }
                                .joinToString(" · ")
                            val subtitle = listOf(modelMeta, item.activityDetail.trim())
                                .filter { it.isNotEmpty() }
                                .joinToString(" · ")
                            val hasChildSession = item.childSessionId.isNotBlank()
                            val rowAction: () -> Unit = if (hasChildSession) {
                                { onInspectSubagent(item.childSessionId) }
                            } else {
                                { onLocateSubagent(item) }
                            }
                            val actionLabel = when {
                                item.waitingApproval && hasChildSession ->
                                    skeinString(SkeinStr.subagent_tray_action_review)
                                hasChildSession ->
                                    skeinString(SkeinStr.subagent_tray_action_inspect)
                                else ->
                                    skeinString(SkeinStr.subagent_tray_action_locate)
                            }
                            val actionBg = when {
                                item.waitingApproval && hasChildSession ->
                                    lerp(SkeinTheme.chipBg, tokens.statusApproval, 0.18f)
                                else -> SkeinTheme.chipBg
                            }
                            val actionFg = when {
                                item.waitingApproval && hasChildSession -> tokens.statusApproval
                                hasChildSession -> colors.accent
                                else -> colors.text
                            }

                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .defaultMinSize(minHeight = 48.dp)
                                    .clickable(role = Role.Button, onClick = rowAction)
                                    .padding(horizontal = Space3, vertical = SpaceTight),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(Space2),
                            ) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                                ) {
                                    Box(
                                        modifier = Modifier
                                            .size(6.dp)
                                            .clip(CircleShape)
                                            .background(statusTint),
                                    )
                                    val harness = canonicalHarnessKind(item.harness)
                                    if (harness.isNotEmpty()) {
                                        CompositionLocalProvider(LocalContentColor provides colors.text) {
                                            BrandLogo(
                                                brand = resolveHarnessBrand(harness),
                                                size = 16.dp,
                                                contentDescription = harnessShortName(harness),
                                            )
                                        }
                                    }
                                }

                                Column(
                                    modifier = Modifier.weight(1f),
                                    verticalArrangement = Arrangement.spacedBy(2.dp),
                                ) {
                                    Row(
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(Space1),
                                    ) {
                                        Text(
                                            text = itemTitle,
                                            color = colors.text,
                                            style = MaterialTheme.typography.bodySmall,
                                            fontWeight = FontWeight.Medium,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                            modifier = Modifier.weight(1f, fill = false),
                                        )
                                        val cleanRole = item.role.trim()
                                        if (cleanRole.isNotEmpty()) {
                                            Surface(
                                                shape = CircleShape,
                                                color = SkeinTheme.chipBg,
                                            ) {
                                                Text(
                                                    text = cleanRole,
                                                    color = colors.textMuted,
                                                    style = MaterialTheme.typography.labelSmall,
                                                    maxLines = 1,
                                                    softWrap = false,
                                                    modifier = Modifier.padding(horizontal = 6.dp, vertical = 1.dp),
                                                )
                                            }
                                        }
                                    }
                                    if (subtitle.isNotEmpty()) {
                                        Text(
                                            text = subtitle,
                                            color = colors.textMuted,
                                            style = MaterialTheme.typography.labelSmall,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                }

                                Box(
                                    modifier = Modifier
                                        .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                                        .clip(CircleShape)
                                        .clickable(role = Role.Button, onClick = rowAction),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Surface(
                                        shape = CircleShape,
                                        color = actionBg,
                                        contentColor = actionFg,
                                    ) {
                                        Box(
                                            modifier = Modifier.padding(horizontal = 10.dp, vertical = 5.dp),
                                            contentAlignment = Alignment.Center,
                                        ) {
                                            Text(
                                                text = actionLabel,
                                                style = MaterialTheme.typography.labelMedium,
                                                fontWeight = FontWeight.Medium,
                                                maxLines = 1,
                                                softWrap = false,
                                            )
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun QueueTelescopingTray(
    queuedTurns: List<QueuedTurn>,
    presentation: QueueTrayPresentation,
    isHostSyncing: Boolean,
    onPromote: (String) -> Unit,
    onRemove: (String) -> Unit,
    modifier: Modifier = Modifier,
    isGitProject: Boolean = true,
) {
    val colors = SkeinTheme.colors

    // Queue panel aesthetic: compact eyebrow + segmented 20.dp/6.dp cards separated by 2.dp gaps
    Column(
        modifier = modifier,
        verticalArrangement = Arrangement.spacedBy(Space1),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(SpaceTight),
        ) {
            Text(
                text = skeinString(SkeinStr.queue_tray_title, queuedTurns.size),
                color = colors.textMuted,
                style = SkeinTypographyTokens.monoSmall,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                softWrap = false,
            )
            if (presentation.showAutoSteerHint) {
                Text(
                    text = "· ${skeinString(SkeinStr.queue_tray_auto_steer_hint)}",
                    color = colors.textMuted,
                    style = SkeinTypographyTokens.monoSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
            }
        }

        Column(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(max = 188.dp)
                .verticalScroll(rememberScrollState()),
            verticalArrangement = Arrangement.spacedBy(SkeinSegmentedGap),
        ) {
            queuedTurns.forEachIndexed { idx, turn ->
                val singleLinePreview = formatQueuedTurnPreview(turn.prompt, isGitProject = isGitProject)
                val shape = skeinSegmentShape(
                    index = idx,
                    count = queuedTurns.size,
                    outer = 20.dp,
                    inner = 6.dp,
                )
                Surface(
                    modifier = Modifier.fillMaxWidth(),
                    shape = shape,
                    color = SkeinTheme.composerBg,
                    border = BorderStroke(1.dp, colors.borderSubtle.copy(alpha = 0.65f)),
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(start = 14.dp, end = 4.dp, top = 5.dp, bottom = 5.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Icon(
                            imageVector = Icons.AutoMirrored.Outlined.PlaylistAdd,
                            contentDescription = null,
                            tint = colors.accent,
                            modifier = Modifier.size(18.dp),
                        )
                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(1.dp),
                        ) {
                            Text(
                                text = singleLinePreview,
                                color = colors.text,
                                style = MaterialTheme.typography.bodyMedium,
                                maxLines = 2,
                                overflow = TextOverflow.Ellipsis,
                            )
                            Text(
                                text = "#${idx + 1}",
                                color = colors.textMuted,
                                style = SkeinTypographyTokens.monoSmall,
                            )
                        }
                        if (turn.interrupt) {
                            Surface(
                                shape = CircleShape,
                                color = lerp(SkeinTheme.chipBg, colors.statusSteer, 0.16f),
                            ) {
                                Text(
                                    text = skeinString(SkeinStr.queue_tray_interrupting_badge),
                                    color = colors.statusSteer,
                                    style = MaterialTheme.typography.labelSmall,
                                    maxLines = 1,
                                    softWrap = false,
                                    modifier = Modifier.padding(horizontal = 10.dp, vertical = 5.dp),
                                )
                            }
                        } else if (presentation.showSteerNowAction) {
                            val steerEnabled = presentation.steerNowEnabled && !isHostSyncing
                            Box(
                                modifier = Modifier
                                    .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                                    .clip(CircleShape)
                                    .clickable(enabled = steerEnabled, role = Role.Button) {
                                        onPromote(turn.queueId)
                                    },
                                contentAlignment = Alignment.Center,
                            ) {
                                Surface(
                                    shape = CircleShape,
                                    color = if (steerEnabled) {
                                        lerp(SkeinTheme.chipBg, colors.statusSteer, 0.16f)
                                    } else {
                                        SkeinTheme.chipBg.copy(alpha = 0.5f)
                                    },
                                    contentColor = if (steerEnabled) colors.statusSteer else colors.textMuted,
                                ) {
                                    Box(
                                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
                                        contentAlignment = Alignment.Center,
                                    ) {
                                        Text(
                                            text = if (presentation.isInterruptMode) {
                                                skeinString(SkeinStr.queue_tray_interrupt_now)
                                            } else {
                                                skeinString(SkeinStr.queue_tray_steer_now)
                                            },
                                            style = MaterialTheme.typography.labelMedium,
                                            maxLines = 1,
                                            softWrap = false,
                                        )
                                    }
                                }
                            }
                        }
                        val removeEnabled = presentation.removeEnabled && !isHostSyncing
                        IconButton(
                            onClick = { onRemove(turn.queueId) },
                            enabled = removeEnabled,
                            modifier = Modifier.size(44.dp),
                        ) {
                            Icon(
                                imageVector = Icons.Outlined.Close,
                                contentDescription = skeinString(SkeinStr.queue_tray_remove),
                                tint = if (removeEnabled) {
                                    colors.textMuted
                                } else {
                                    colors.textMuted.copy(alpha = 0.4f)
                                },
                                modifier = Modifier.size(18.dp),
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
internal fun SessionErrorTrayCard(
    payload: SessionErrorPayload,
    modifier: Modifier = Modifier,
    onOpenModelHarnessPicker: () -> Unit = {},
    onDismiss: () -> Unit = {},
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val isQuota = isQuotaExhaustedRpcError(payload.error)
    val titleText = if (isQuota) {
        skeinString(SkeinStr.session_error_quota_title)
    } else {
        skeinString(SkeinStr.timeline_session_error_title)
    }

    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(20.dp),
        color = lerp(SkeinTheme.composerBg, tokens.statusFailed, 0.13f),
        border = BorderStroke(1.dp, tokens.statusFailed.copy(alpha = 0.55f)),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = 14.dp, end = 6.dp, top = 6.dp, bottom = 10.dp),
            verticalArrangement = Arrangement.spacedBy(Space1),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
            ) {
                Icon(
                    imageVector = Icons.Outlined.WarningAmber,
                    contentDescription = null,
                    tint = tokens.statusFailed,
                    modifier = Modifier.size(16.dp),
                )
                Text(
                    text = titleText,
                    color = tokens.statusFailed,
                    style = MaterialTheme.typography.labelLarge,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                IconButton(
                    onClick = onDismiss,
                    modifier = Modifier.size(44.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Close,
                        contentDescription = skeinString(SkeinStr.session_error_dismiss_btn),
                        tint = colors.textMuted,
                        modifier = Modifier.size(18.dp),
                    )
                }
            }
            Text(
                text = SkeinErrorLocalizer.fromRpcError(payload.error).resolve(),
                color = colors.text,
                style = MaterialTheme.typography.bodySmall,
                modifier = Modifier.padding(end = 8.dp),
            )
            if (isQuota) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(top = Space1, end = 8.dp),
                    horizontalArrangement = Arrangement.Start,
                ) {
                    SkeinCompactSurface(
                        onClick = onOpenModelHarnessPicker,
                        shape = CircleShape,
                        color = colors.surface,
                        contentColor = colors.text,
                        border = BorderStroke(1.dp, tokens.statusFailed.copy(alpha = 0.55f)),
                        pressedScale = 0.96f,
                    ) {
                        Box(
                            modifier = Modifier
                                .defaultMinSize(minHeight = 32.dp)
                                .padding(horizontal = 12.dp, vertical = 5.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                text = skeinString(SkeinStr.session_error_switch_model_btn),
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
        }
    }
}

@Composable
private fun ApprovalTelescopingBanner(
    approval: ApprovalRequest,
    boundary: String,
    pendingApprovalCount: Int = 1,
    isSyncing: Boolean,
    syncProgressLabel: String,
    onApproveOnce: () -> Unit,
    onApproveSession: () -> Unit,
    onDeny: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val haptics = LocalHapticFeedback.current
    val targetLabel = approval.command.ifBlank { approval.filePath }.ifBlank { approval.kind }
    var detailsExpanded by rememberSaveable(approval.approvalId) { mutableStateOf(false) }
    val hasExpandableDetails = approval.command.isNotBlank() ||
        approval.patch.isNotBlank() ||
        approval.cwd.isNotBlank() ||
        approval.filePath.isNotBlank() ||
        approval.reasonCode.isNotBlank()
    val detailsChevronDeg = SkeinMotion.rememberChevronRotation(
        expanded = detailsExpanded,
        label = "approval-details-chevron",
    )

    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(22.dp),
        color = SkeinTheme.composerBg,
        border = BorderStroke(
            width = 1.dp,
            color = if (isSyncing) colors.borderSubtle.copy(alpha = 0.65f) else tokens.statusApproval.copy(alpha = 0.85f),
        ),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 14.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(Space2),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
            ) {
                RiskBoundaryBadge(boundary = boundary)
                if (pendingApprovalCount > 1) {
                    Box(
                        modifier = Modifier
                            .clip(RoundedCornerShape(RadiusSM))
                            .background(lerp(colors.surfaceInset, tokens.statusApproval, 0.14f))
                            .padding(horizontal = 6.dp, vertical = 2.dp),
                    ) {
                        Text(
                            text = skeinString(SkeinStr.approval_peek_counter, 1, pendingApprovalCount),
                            color = tokens.statusApproval,
                            style = MaterialTheme.typography.labelSmall.copy(
                                fontWeight = FontWeight.SemiBold,
                                fontFeatureSettings = "tnum",
                            ),
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }
                Text(
                    text = skeinString(SkeinStr.timeline_pending_approval_title, targetLabel),
                    color = tokens.statusApproval,
                    style = SkeinTypographyTokens.monoSmall,
                    fontWeight = FontWeight.Medium,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
            }

            if (hasExpandableDetails) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .defaultMinSize(minHeight = 48.dp)
                        .clip(RoundedCornerShape(RadiusMD))
                        .clickable(role = Role.Button) { detailsExpanded = !detailsExpanded }
                        .padding(horizontal = 4.dp, vertical = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(Space1),
                ) {
                    Text(
                        text = skeinString(
                            if (detailsExpanded) SkeinStr.approval_details_hide else SkeinStr.approval_details_show,
                        ),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = FontWeight.Medium,
                        maxLines = 1,
                        softWrap = false,
                    )
                    Icon(
                        imageVector = Icons.Outlined.ExpandMore,
                        contentDescription = null,
                        tint = colors.textMuted,
                        modifier = Modifier
                            .size(16.dp)
                            .rotate(detailsChevronDeg),
                    )
                    if (!detailsExpanded) {
                        val quickMeta = when {
                            approval.filePath.isNotBlank() && approval.command.isNotBlank() ->
                                skeinString(SkeinStr.approvals_file_label, approval.filePath)
                            approval.cwd.isNotBlank() ->
                                skeinString(SkeinStr.approvals_cwd_label, approval.cwd)
                            else -> ""
                        }
                        if (quickMeta.isNotEmpty()) {
                            Text(
                                text = "· $quickMeta",
                                color = colors.textMuted,
                                style = SkeinTypographyTokens.monoSmall,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f),
                            )
                        }
                    }
                }

                AnimatedVisibility(
                    visible = detailsExpanded,
                    enter = SkeinMotion.expandEnter(reducedMotion),
                    exit = SkeinMotion.collapseExit(reducedMotion),
                ) {
                    ApprovalInlineDetailsWell(
                        approval = approval,
                        onCollapse = { detailsExpanded = false },
                    )
                }
            }

            if (isSyncing) {
                Text(
                    text = skeinString(SkeinStr.approvals_syncing_lockout, syncProgressLabel),
                    color = tokens.statusApproval,
                    style = MaterialTheme.typography.bodySmall,
                )
            }

            BoxWithConstraints(modifier = Modifier.fillMaxWidth()) {
                val stackNarrow = maxWidth < 380.dp
                val approveOnceButton: @Composable (Modifier) -> Unit = { btnMod ->
                    SkeinCompactSurface(
                        onClick = {
                            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                            onApproveOnce()
                        },
                        enabled = !isSyncing,
                        modifier = btnMod.alpha(if (isSyncing) 0.5f else 1f),
                        shape = CircleShape,
                        color = tokens.statusDone,
                        contentColor = colors.accentText,
                    ) {
                        Box(
                            modifier = Modifier
                                .fillMaxWidth()
                                .defaultMinSize(minHeight = 36.dp)
                                .padding(horizontal = 10.dp, vertical = 6.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                text = skeinString(SkeinStr.approvals_approve_once),
                                style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.5.sp),
                                fontWeight = FontWeight.SemiBold,
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
                val approveSessionButton: @Composable (Modifier) -> Unit = { btnMod ->
                    SkeinCompactSurface(
                        onClick = {
                            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                            onApproveSession()
                        },
                        enabled = !isSyncing,
                        modifier = btnMod,
                        shape = CircleShape,
                        color = SkeinTheme.chipBg,
                        contentColor = if (isSyncing) colors.textMuted else colors.text,
                    ) {
                        Box(
                            modifier = Modifier
                                .fillMaxWidth()
                                .defaultMinSize(minHeight = 36.dp)
                                .padding(horizontal = 10.dp, vertical = 6.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                text = skeinString(SkeinStr.approvals_approve_session),
                                style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.5.sp),
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
                val denyButton: @Composable (Modifier) -> Unit = { btnMod ->
                    SkeinCompactSurface(
                        onClick = {
                            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                            onDeny()
                        },
                        enabled = !isSyncing,
                        modifier = btnMod,
                        shape = CircleShape,
                        color = if (isSyncing) {
                            SkeinTheme.chipBg.copy(alpha = 0.5f)
                        } else {
                            lerp(SkeinTheme.chipBg, tokens.statusFailed, 0.14f)
                        },
                        contentColor = if (isSyncing) colors.textMuted else tokens.statusFailed,
                    ) {
                        Box(
                            modifier = Modifier
                                .fillMaxWidth()
                                .defaultMinSize(minHeight = 36.dp)
                                .padding(horizontal = 10.dp, vertical = 6.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                text = skeinString(SkeinStr.approvals_deny),
                                style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.5.sp),
                                fontWeight = FontWeight.Medium,
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
                if (stackNarrow) {
                    Column(
                        modifier = Modifier.fillMaxWidth(),
                        verticalArrangement = Arrangement.spacedBy(Space2),
                    ) {
                        approveOnceButton(Modifier.fillMaxWidth())
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(Space2),
                        ) {
                            approveSessionButton(Modifier.weight(1f))
                            denyButton(Modifier.weight(1f))
                        }
                    }
                } else {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(Space2),
                    ) {
                        approveOnceButton(Modifier.weight(1f))
                        approveSessionButton(Modifier.weight(1f))
                        denyButton(Modifier.weight(1f))
                    }
                }
            }
        }
    }
}

@Composable
fun StructuredQuestionTrayCard(
    approval: ApprovalRequest,
    isSyncing: Boolean,
    syncProgressLabel: String,
    onSubmit: (List<QuestionAnswer>) -> Unit,
    onCancel: () -> Unit,
    modifier: Modifier = Modifier,
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
    onLinkClick: (MarkdownLinkTarget) -> Unit = {},
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    imageCacheScopeKey: String = "",
    recentArtifactPaths: List<String> = emptyList(),
    onPreviewArtifactPath: ((String) -> Unit)? = null,
    questionDrafts: MutableMap<String, QuestionDraftState>? = null,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val haptics = LocalHapticFeedback.current
    val questions = approval.questions

    val draft = remember(approval.approvalId, questionDrafts) {
        val createInitial = {
            val initOther = linkedMapOf<String, String>()
            questions.forEachIndexed { idx, q ->
                val qid = q.id.ifBlank { "q_$idx" }
                if (q.options.isEmpty() && q.initialValue.isNotBlank()) {
                    initOther[qid] = q.initialValue
                }
            }
            QuestionDraftState(initialOther = initOther)
        }
        if (questionDrafts != null) {
            questionDrafts.getOrPut(approval.approvalId, createInitial)
        } else {
            createInitial()
        }
    }
    val selectedByQuestion = draft.selectedByQuestion
    val otherByQuestion = draft.otherByQuestion

    val safeStep = if (questions.isEmpty()) 0 else draft.stepIndex.coerceIn(0, questions.lastIndex)
    val currentQuestion = questions.getOrNull(safeStep)
    val currentQid = currentQuestion?.id?.ifBlank { "q_$safeStep" }.orEmpty()
    val currentSelected = selectedByQuestion[currentQid].orEmpty()
    val currentOther = otherByQuestion[currentQid].orEmpty()
    val hasNext = questions.isNotEmpty() && safeStep < questions.lastIndex
    val currentReady = currentQuestion == null || isQuestionStepAnswered(currentQuestion, currentSelected, currentOther)
    val allReady = questions.withIndex().all { (idx, q) ->
        val qid = q.id.ifBlank { "q_$idx" }
        isQuestionStepAnswered(q, selectedByQuestion[qid].orEmpty(), otherByQuestion[qid].orEmpty())
    }
    val titleText = approval.title.trim().ifBlank { skeinString(SkeinStr.question_tray_title) }

    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(22.dp),
        color = SkeinTheme.composerBg,
        border = BorderStroke(
            width = 1.dp,
            color = if (isSyncing) colors.borderSubtle.copy(alpha = 0.65f) else tokens.statusPlan.copy(alpha = 0.85f),
        ),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 14.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(Space2),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
            ) {
                RiskBoundaryBadge(boundary = ProtocolConstants.BOUNDARY_QUESTION)
                Text(
                    text = titleText,
                    color = colors.text,
                    style = MaterialTheme.typography.labelLarge,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                if (questions.size > 1) {
                    Text(
                        text = skeinString(SkeinStr.question_step_counter, safeStep + 1, questions.size),
                        color = colors.textMuted,
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
            }

            val combinedQuestionPromptText = remember(approval.message, currentQuestion) {
                buildString {
                    if (approval.message.isNotBlank()) appendLine(approval.message)
                    if (currentQuestion != null) {
                        if (currentQuestion.question.isNotBlank()) appendLine(currentQuestion.question)
                        currentQuestion.options.forEach { opt ->
                            if (opt.label.isNotBlank()) appendLine(opt.label)
                            if (opt.description.isNotBlank()) appendLine(opt.description)
                        }
                    }
                }
            }
            val matchedArtifacts = remember(combinedQuestionPromptText, recentArtifactPaths) {
                matchMentionedPreviewArtifacts(combinedQuestionPromptText, recentArtifactPaths)
            }

            if (approval.message.isNotBlank() && approval.message.trim() != currentQuestion?.question?.trim()) {
                MarkdownText(
                    markdown = approval.message.trim(),
                    linkContext = linkContext,
                    onLinkClick = onLinkClick,
                    compactMuted = true,
                    onLoadWorkspaceImage = onLoadWorkspaceImage,
                    imageCacheScopeKey = imageCacheScopeKey,
                    modifier = Modifier.fillMaxWidth(),
                )
            }

            if (currentQuestion == null && matchedArtifacts.isNotEmpty() && onPreviewArtifactPath != null) {
                QuestionMentionedArtifactsRow(
                    artifactPaths = matchedArtifacts,
                    onPreviewArtifactPath = onPreviewArtifactPath,
                )
            }

            if (questions.size > 1) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(Space1),
                ) {
                    questions.forEachIndexed { idx, q ->
                        val qid = q.id.ifBlank { "q_$idx" }
                        val isCurrent = idx == safeStep
                        val answered = (selectedByQuestion[qid].orEmpty().isNotEmpty() ||
                            otherByQuestion[qid].orEmpty().trim().isNotEmpty())
                        val pillLabel = buildString {
                            if (answered) append("✓ ")
                            append(q.header.trim().ifBlank { "${idx + 1}" })
                        }
                        Box(
                            modifier = Modifier
                                .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                                .clip(CircleShape)
                                .clickable(role = Role.Button) { draft.stepIndex = idx },
                            contentAlignment = Alignment.Center,
                        ) {
                            Surface(
                                shape = CircleShape,
                                color = if (isCurrent) {
                                    lerp(SkeinTheme.chipBg, tokens.statusPlan, 0.22f)
                                } else {
                                    SkeinTheme.chipBg
                                },
                                contentColor = if (isCurrent) tokens.statusPlan else colors.textMuted,
                            ) {
                                Box(
                                    modifier = Modifier.padding(horizontal = 10.dp, vertical = 5.dp),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Text(
                                        text = pillLabel,
                                        style = MaterialTheme.typography.labelMedium,
                                        fontWeight = if (isCurrent) FontWeight.SemiBold else FontWeight.Normal,
                                        maxLines = 1,
                                        softWrap = false,
                                    )
                                }
                            }
                        }
                    }
                }
            }

            if (currentQuestion != null) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(max = 320.dp)
                        .verticalScroll(rememberScrollState()),
                    verticalArrangement = Arrangement.spacedBy(SpaceTight),
                ) {
                    val hasHeaderBadges = currentQuestion.header.isNotBlank() ||
                        currentQuestion.multiSelect ||
                        currentQuestion.skippable
                    if (hasHeaderBadges) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(Space1),
                        ) {
                            if (currentQuestion.header.isNotBlank()) {
                                SkeinPill(
                                    label = currentQuestion.header.trim(),
                                    accentColor = tokens.statusPlan,
                                )
                            }
                            if (currentQuestion.multiSelect) {
                                Text(
                                    text = skeinString(SkeinStr.question_multi_hint),
                                    color = colors.textMuted,
                                    style = SkeinTypographyTokens.monoSmall,
                                    maxLines = 1,
                                    softWrap = false,
                                )
                            }
                            if (currentQuestion.skippable) {
                                Text(
                                    text = skeinString(SkeinStr.question_optional_badge),
                                    color = colors.textMuted,
                                    style = SkeinTypographyTokens.monoSmall,
                                    maxLines = 1,
                                    softWrap = false,
                                )
                            }
                        }
                    }

                    if (currentQuestion.question.isNotBlank()) {
                        MarkdownText(
                            markdown = currentQuestion.question.trim(),
                            linkContext = linkContext,
                            onLinkClick = onLinkClick,
                            compactMuted = false,
                            onLoadWorkspaceImage = onLoadWorkspaceImage,
                            imageCacheScopeKey = imageCacheScopeKey,
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }

                    if (matchedArtifacts.isNotEmpty() && onPreviewArtifactPath != null) {
                        QuestionMentionedArtifactsRow(
                            artifactPaths = matchedArtifacts,
                            onPreviewArtifactPath = onPreviewArtifactPath,
                        )
                    }

                    currentQuestion.options.forEach { opt ->
                        val isSelected = opt.id in currentSelected
                        val optionContainer by animateColorAsState(
                            targetValue = if (isSelected) {
                                lerp(colors.surfaceInset, tokens.statusPlan, 0.16f)
                            } else {
                                colors.surfaceInset
                            },
                            animationSpec = SkeinMotion.microEffectsSpec(reducedMotion),
                            label = "question-option-bg",
                        )
                        val optionBorder by animateColorAsState(
                            targetValue = if (isSelected) {
                                tokens.statusPlan.copy(alpha = 0.85f)
                            } else {
                                tokens.hairlineBorder
                            },
                            animationSpec = SkeinMotion.microEffectsSpec(reducedMotion),
                            label = "question-option-border",
                        )
                        Surface(
                            onClick = {
                                if (isSyncing) return@Surface
                                haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                if (currentQuestion.multiSelect) {
                                    val next = currentSelected.toMutableSet()
                                    if (!next.add(opt.id)) next.remove(opt.id)
                                    selectedByQuestion[currentQid] = next.toSet()
                                } else {
                                    selectedByQuestion[currentQid] = setOf(opt.id)
                                    otherByQuestion[currentQid] = ""
                                }
                            },
                            enabled = !isSyncing,
                            shape = RoundedCornerShape(12.dp),
                            color = optionContainer,
                            border = BorderStroke(if (isSelected) 1.dp else 0.5.dp, optionBorder),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .defaultMinSize(minHeight = 44.dp)
                                    .padding(horizontal = 12.dp, vertical = 10.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                val indicator = when {
                                    currentQuestion.multiSelect && isSelected -> "☑"
                                    currentQuestion.multiSelect -> "☐"
                                    isSelected -> "●"
                                    else -> "○"
                                }
                                Text(
                                    text = indicator,
                                    color = if (isSelected) tokens.statusPlan else colors.textMuted,
                                    style = SkeinTypographyTokens.monoMedium,
                                    fontWeight = FontWeight.Bold,
                                )
                                Column(
                                    modifier = Modifier.weight(1f),
                                    verticalArrangement = Arrangement.spacedBy(2.dp),
                                ) {
                                    Text(
                                        text = opt.label.ifBlank { opt.id },
                                        color = colors.text,
                                        style = MaterialTheme.typography.bodyMedium,
                                        fontWeight = if (isSelected) FontWeight.SemiBold else FontWeight.Normal,
                                    )
                                    if (opt.description.isNotBlank()) {
                                        Text(
                                            text = opt.description.trim(),
                                            color = colors.textMuted,
                                            style = MaterialTheme.typography.bodySmall,
                                        )
                                    }
                                }
                            }
                        }
                    }

                    val showTextInput = currentQuestion.allowOther || currentQuestion.options.isEmpty()
                    if (showTextInput) {
                        Column(
                            modifier = Modifier.fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            if (currentQuestion.options.isNotEmpty()) {
                                Text(
                                    text = skeinString(SkeinStr.question_other_label),
                                    color = colors.textMuted,
                                    style = MaterialTheme.typography.labelMedium,
                                )
                            }
                            val placeholder = currentQuestion.placeholder.trim().ifBlank {
                                if (currentQuestion.options.isNotEmpty()) {
                                    skeinString(SkeinStr.question_other_placeholder)
                                } else {
                                    skeinString(SkeinStr.question_answer_placeholder)
                                }
                            }
                            Surface(
                                shape = RoundedCornerShape(12.dp),
                                color = colors.surfaceInset,
                                border = BorderStroke(
                                    width = if (currentOther.isNotBlank()) 1.dp else 0.5.dp,
                                    color = if (currentOther.isNotBlank()) {
                                        tokens.statusPlan.copy(alpha = 0.8f)
                                    } else {
                                        tokens.hairlineBorder
                                    },
                                ),
                                modifier = Modifier.fillMaxWidth(),
                            ) {
                                Box(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .defaultMinSize(minHeight = if (currentQuestion.multiline) 84.dp else 44.dp)
                                        .padding(horizontal = 12.dp, vertical = 10.dp),
                                    contentAlignment = if (currentQuestion.multiline) Alignment.TopStart else Alignment.CenterStart,
                                ) {
                                    if (currentOther.isEmpty()) {
                                        Text(
                                            text = placeholder,
                                            color = colors.textMuted,
                                            style = MaterialTheme.typography.bodyMedium,
                                        )
                                    }
                                    BasicTextField(
                                        value = currentOther,
                                        onValueChange = { nextText ->
                                            otherByQuestion[currentQid] = nextText
                                            if (!currentQuestion.multiSelect && nextText.isNotBlank()) {
                                                selectedByQuestion[currentQid] = emptySet()
                                            }
                                        },
                                        enabled = !isSyncing,
                                        singleLine = !currentQuestion.multiline,
                                        minLines = if (currentQuestion.multiline) 3 else 1,
                                        maxLines = if (currentQuestion.multiline) 6 else 1,
                                        visualTransformation = if (currentQuestion.isSecret) {
                                            PasswordVisualTransformation()
                                        } else {
                                            VisualTransformation.None
                                        },
                                        textStyle = MaterialTheme.typography.bodyMedium.copy(color = colors.text),
                                        cursorBrush = SolidColor(tokens.statusPlan),
                                        modifier = Modifier.fillMaxWidth(),
                                    )
                                }
                            }
                        }
                    }
                }
            }

            if (isSyncing) {
                Text(
                    text = skeinString(SkeinStr.approvals_syncing_lockout, syncProgressLabel),
                    color = tokens.statusApproval,
                    style = MaterialTheme.typography.bodySmall,
                )
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(Space2),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                SkeinCompactSurface(
                    onClick = {
                        haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                        onCancel()
                    },
                    enabled = !isSyncing,
                    shape = CircleShape,
                    color = SkeinTheme.chipBg,
                    contentColor = if (isSyncing) colors.textMuted else colors.text,
                ) {
                    Box(
                        modifier = Modifier
                            .defaultMinSize(minHeight = 36.dp)
                            .padding(horizontal = 12.dp, vertical = 6.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = skeinString(SkeinStr.question_action_cancel),
                            style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.5.sp),
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }

                if (safeStep > 0) {
                    SkeinCompactSurface(
                        onClick = { draft.stepIndex = (safeStep - 1).coerceAtLeast(0) },
                        enabled = !isSyncing,
                        shape = CircleShape,
                        color = SkeinTheme.chipBg,
                        contentColor = if (isSyncing) colors.textMuted else colors.text,
                    ) {
                        Box(
                            modifier = Modifier
                                .defaultMinSize(minHeight = 36.dp)
                                .padding(horizontal = 12.dp, vertical = 6.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                text = skeinString(SkeinStr.question_action_back),
                                style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.5.sp),
                                maxLines = 1,
                                softWrap = false,
                            )
                        }
                    }
                }

                val primaryEnabled = !isSyncing && if (hasNext) currentReady else allReady
                SkeinCompactSurface(
                    onClick = {
                        haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                        if (hasNext) {
                            draft.stepIndex = (safeStep + 1).coerceAtMost(questions.lastIndex)
                        } else {
                            onSubmit(buildQuestionAnswers(questions, selectedByQuestion, otherByQuestion))
                        }
                    },
                    enabled = primaryEnabled,
                    modifier = Modifier
                        .weight(1f)
                        .alpha(if (primaryEnabled) 1f else 0.45f),
                    shape = CircleShape,
                    color = tokens.primaryBtnBg,
                    contentColor = tokens.primaryBtnText,
                ) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .defaultMinSize(minHeight = 36.dp)
                            .padding(horizontal = 12.dp, vertical = 6.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = if (hasNext) {
                                skeinString(SkeinStr.question_action_next)
                            } else {
                                skeinString(SkeinStr.question_action_submit)
                            },
                            style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.5.sp),
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            softWrap = false,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun QuestionMentionedArtifactsRow(
    artifactPaths: List<String>,
    onPreviewArtifactPath: (String) -> Unit,
) {
    val colors = SkeinTheme.colors
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .horizontalScroll(rememberScrollState()),
        horizontalArrangement = Arrangement.spacedBy(SpaceTight),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        artifactPaths.forEach { path ->
            val baseName = path.replace('\\', '/').substringAfterLast('/').ifBlank { path }
            SkeinCompactSurface(
                onClick = { onPreviewArtifactPath(path) },
                shape = RoundedCornerShape(8.dp),
                color = lerp(SkeinTheme.chipBg, colors.accent, 0.14f),
                contentColor = colors.accent,
                border = BorderStroke(0.5.dp, colors.accent.copy(alpha = 0.35f)),
            ) {
                Row(
                    modifier = Modifier
                        .defaultMinSize(minHeight = 30.dp)
                        .padding(horizontal = 9.dp, vertical = 5.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Visibility,
                        contentDescription = skeinString(SkeinStr.artifacts_action_preview),
                        tint = colors.accent,
                        modifier = Modifier.size(14.dp),
                    )
                    Text(
                        text = baseName,
                        color = colors.text,
                        style = SkeinTypographyTokens.monoSmall,
                        fontWeight = FontWeight.Medium,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Text(
                        text = skeinString(SkeinStr.artifacts_action_preview),
                        color = colors.accent,
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
            }
        }
    }
}

@Composable
internal fun ApprovalInlineDetailsWell(
    approval: ApprovalRequest,
    modifier: Modifier = Modifier,
    onCollapse: (() -> Unit)? = null,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Column(
        modifier = modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(RadiusMD))
            .background(colors.surfaceInset)
            .padding(horizontal = 12.dp, vertical = 10.dp),
        verticalArrangement = Arrangement.spacedBy(Space2),
    ) {
        if (approval.command.isNotBlank()) {
            val cmdVScroll = rememberScrollState()
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(max = 120.dp)
                    .verticalScroll(cmdVScroll, enabled = cmdVScroll.maxValue > 0)
                    .horizontalScroll(rememberScrollState()),
            ) {
                SelectionContainer {
                    Text(
                        text = approval.command,
                        color = colors.text,
                        style = SkeinTypographyTokens.monoSmall,
                    )
                }
            }
        }

        val hasMeta = approval.cwd.isNotBlank() ||
            approval.filePath.isNotBlank() ||
            approval.reasonCode.isNotBlank()
        if (hasMeta) {
            if (approval.command.isNotBlank()) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(0.5.dp)
                        .background(tokens.hairlineBorder),
                )
            }
            Column(verticalArrangement = Arrangement.spacedBy(3.dp)) {
                if (approval.cwd.isNotBlank()) {
                    Text(
                        text = skeinString(SkeinStr.approvals_cwd_label, approval.cwd),
                        color = colors.textMuted,
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                if (approval.filePath.isNotBlank()) {
                    Text(
                        text = skeinString(SkeinStr.approvals_file_label, approval.filePath),
                        color = colors.textMuted,
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                if (approval.reasonCode.isNotBlank()) {
                    Text(
                        text = skeinString(SkeinStr.approvals_reason_label, approval.reasonCode),
                        color = colors.textMuted,
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }

        if (approval.patch.isNotBlank()) {
            if (approval.command.isNotBlank() || hasMeta) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(0.5.dp)
                        .background(tokens.hairlineBorder),
                )
            }
            val patchVScroll = rememberScrollState()
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(max = 200.dp)
                    .clip(RoundedCornerShape(RadiusSM))
                    .background(colors.background.copy(alpha = if (colors.isDark) 0.45f else 0.72f))
                    .verticalScroll(patchVScroll, enabled = patchVScroll.maxValue > 0)
                    .horizontalScroll(rememberScrollState())
                    .padding(horizontal = 10.dp, vertical = 8.dp),
            ) {
                SelectionContainer {
                    Column {
                        approval.patch.lines().forEach { line ->
                            val lineColor = when {
                                line.startsWith("+") && !line.startsWith("+++") -> colors.badgeAddition
                                line.startsWith("-") && !line.startsWith("---") -> colors.badgeDeletion
                                line.startsWith("@@") -> colors.statusInfo
                                else -> colors.text
                            }
                            Text(
                                text = line.ifEmpty { " " },
                                color = lineColor,
                                style = SkeinTypographyTokens.monoSmall,
                            )
                        }
                    }
                }
            }
        }
        if (onCollapse != null) {
            SkeinExpandedCollapseFooter(onCollapse = onCollapse)
        }
    }
}
