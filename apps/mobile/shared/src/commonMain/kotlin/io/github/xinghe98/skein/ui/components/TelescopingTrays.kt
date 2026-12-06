package io.github.xinghe98.skein.ui.components

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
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
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.PlaylistAdd
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.resolve
import io.github.xinghe98.skein.i18n.skeinString
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.i18n.SkeinErrorLocalizer
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.PlanStep
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.QueuedTurn
import io.github.xinghe98.skein.protocol.SessionErrorPayload
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.SpaceTight
import io.github.xinghe98.skein.ui.theme.controlTrayWidth
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.zeronPressScale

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
)

internal fun resolveQueueTrayPresentation(
    isRunning: Boolean,
    canSteer: Boolean,
    isHostSyncing: Boolean = false,
): QueueTrayPresentation {
    val canPromote = !isRunning || canSteer
    return QueueTrayPresentation(
        canPromote = canPromote,
        showSteerNowAction = canPromote,
        showAutoSteerHint = !canPromote,
        steerNowEnabled = canPromote && !isHostSyncing,
        removeEnabled = !isHostSyncing,
    )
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
    syncProgress: Float?,
    canSteer: Boolean,
    isRunning: Boolean,
    onOpenPlanTab: () -> Unit,
    onPromoteQueuedTurn: (String) -> Unit,
    onDequeueTurn: (String) -> Unit,
    onApproveOnce: (ApprovalRequest) -> Unit,
    onApproveSession: (ApprovalRequest) -> Unit,
    onDenyApproval: (ApprovalRequest) -> Unit,
    modifier: Modifier = Modifier,
) {
    val reducedMotion = rememberReducedMotion()
    var lastPlanSteps by remember { mutableStateOf(planSteps) }
    if (planSteps.isNotEmpty()) lastPlanSteps = planSteps
    var lastQueuedTurns by remember { mutableStateOf(queuedTurns) }
    if (queuedTurns.isNotEmpty()) lastQueuedTurns = queuedTurns
    var lastErrorSnapshot by remember { mutableStateOf(lastError) }
    if (lastError != null) lastErrorSnapshot = lastError
    var lastApprovalSnapshot by remember { mutableStateOf(pendingApproval) }
    if (pendingApproval != null) lastApprovalSnapshot = pendingApproval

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
                visible = queuedTurns.isNotEmpty(),
                enter = SkeinMotion.expandEnter(reducedMotion),
                exit = SkeinMotion.collapseExit(reducedMotion),
            ) {
                val queuePresentation = resolveQueueTrayPresentation(
                    isRunning = isRunning,
                    canSteer = canSteer,
                    isHostSyncing = isHostSyncing,
                )
                QueueTelescopingTray(
                    queuedTurns = if (queuedTurns.isNotEmpty()) queuedTurns else lastQueuedTurns,
                    presentation = queuePresentation,
                    isHostSyncing = isHostSyncing,
                    onPromote = onPromoteQueuedTurn,
                    onRemove = onDequeueTurn,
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
                    ApprovalTelescopingBanner(
                        approval = activeApproval,
                        boundary = approvalBoundary,
                        isSyncing = isHostSyncing,
                        syncProgressLabel = syncProgressLabel,
                        syncProgress = syncProgress,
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
    val chevronRotation by animateFloatAsState(
        targetValue = if (expanded) 180f else 0f,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "plan-tray-chevron",
    )

    val doneCount = steps.count { it.status == ProtocolConstants.PLAN_DONE }
    val allDone = doneCount == steps.size && steps.isNotEmpty()
    val current = activePlanStep(steps)
    val visibleSteps = windowedPlanSteps(steps)

    val summaryHeader = if (allDone) {
        skeinString(SkeinStr.plan_tray_all_done, steps.size)
    } else {
        val base = skeinString(SkeinStr.plan_tray_summary, doneCount, steps.size)
        val curTitle = current?.title?.trim().orEmpty()
        if (curTitle.isNotEmpty()) "$base · $curTitle" else base
    }
    val editInteraction = remember { MutableInteractionSource() }

    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(22.dp),
        color = SkeinTheme.zeronComposerBg,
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
                Surface(
                    onClick = onEditPlan,
                    interactionSource = editInteraction,
                    shape = CircleShape,
                    color = SkeinTheme.zeronChipBg,
                    contentColor = colors.accent,
                    modifier = Modifier
                        .defaultMinSize(minHeight = 32.dp)
                        .zeronPressScale(editInteraction, pressedScale = 0.95f),
                ) {
                    Box(
                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 6.dp),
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
private fun QueueTelescopingTray(
    queuedTurns: List<QueuedTurn>,
    presentation: QueueTrayPresentation,
    isHostSyncing: Boolean,
    onPromote: (String) -> Unit,
    onRemove: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors

    // Zeron QueuePanel aesthetic: compact eyebrow + segmented 20.dp/6.dp cards separated by 2.dp gaps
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
            verticalArrangement = Arrangement.spacedBy(ZeronSegmentedGap),
        ) {
            queuedTurns.forEachIndexed { idx, turn ->
                val singleLinePreview = turn.prompt
                    .replace("\r\n", " ")
                    .replace('\n', ' ')
                    .trim()
                val shape = zeronSegmentShape(
                    index = idx,
                    count = queuedTurns.size,
                    outer = 20.dp,
                    inner = 6.dp,
                )
                Surface(
                    modifier = Modifier.fillMaxWidth(),
                    shape = shape,
                    color = SkeinTheme.zeronComposerBg,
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
                        if (presentation.showSteerNowAction) {
                            val steerEnabled = presentation.steerNowEnabled && !isHostSyncing
                            val steerInteraction = remember { MutableInteractionSource() }
                            Surface(
                                onClick = { onPromote(turn.queueId) },
                                enabled = steerEnabled,
                                interactionSource = steerInteraction,
                                shape = CircleShape,
                                color = if (steerEnabled) {
                                    lerp(SkeinTheme.zeronChipBg, colors.statusSteer, 0.16f)
                                } else {
                                    SkeinTheme.zeronChipBg.copy(alpha = 0.5f)
                                },
                                contentColor = if (steerEnabled) colors.statusSteer else colors.textMuted,
                                modifier = Modifier
                                    .defaultMinSize(minWidth = 48.dp, minHeight = 36.dp)
                                    .zeronPressScale(steerInteraction, pressedScale = 0.95f),
                            ) {
                                Box(
                                    modifier = Modifier.padding(horizontal = 12.dp, vertical = 7.dp),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Text(
                                        text = skeinString(SkeinStr.queue_tray_steer_now),
                                        style = MaterialTheme.typography.labelMedium,
                                        maxLines = 1,
                                        softWrap = false,
                                    )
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
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens

    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(20.dp),
        color = lerp(SkeinTheme.zeronComposerBg, tokens.statusFailed, 0.13f),
        border = BorderStroke(1.dp, tokens.statusFailed.copy(alpha = 0.55f)),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 14.dp, vertical = 10.dp),
            verticalArrangement = Arrangement.spacedBy(Space1),
        ) {
            Row(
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
                    text = skeinString(SkeinStr.timeline_session_error_title),
                    color = tokens.statusFailed,
                    style = MaterialTheme.typography.labelLarge,
                    fontWeight = FontWeight.SemiBold,
                )
            }
            Text(
                text = SkeinErrorLocalizer.fromRpcError(payload.error).resolve(),
                color = colors.text,
                style = MaterialTheme.typography.bodySmall,
            )
        }
    }
}

@Composable
private fun ApprovalTelescopingBanner(
    approval: ApprovalRequest,
    boundary: String,
    isSyncing: Boolean,
    syncProgressLabel: String,
    syncProgress: Float?,
    onApproveOnce: () -> Unit,
    onApproveSession: () -> Unit,
    onDeny: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val haptics = LocalHapticFeedback.current
    val targetLabel = approval.command.ifBlank { approval.filePath }.ifBlank { approval.kind }

    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(22.dp),
        color = SkeinTheme.zeronComposerBg,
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

            if (approval.filePath.isNotBlank() && approval.command.isNotBlank()) {
                Text(
                    text = skeinString(SkeinStr.approvals_file_label, approval.filePath),
                    color = colors.textMuted,
                    style = SkeinTypographyTokens.monoSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            } else if (approval.cwd.isNotBlank()) {
                Text(
                    text = skeinString(SkeinStr.approvals_cwd_label, approval.cwd),
                    color = colors.textMuted,
                    style = SkeinTypographyTokens.monoSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }

            if (isSyncing) {
                Column(verticalArrangement = Arrangement.spacedBy(Space1)) {
                    Text(
                        text = skeinString(SkeinStr.approvals_syncing_lockout, syncProgressLabel),
                        color = tokens.statusApproval,
                        style = MaterialTheme.typography.bodySmall,
                    )
                    if (syncProgress != null) {
                        LinearProgressIndicator(
                            progress = { syncProgress },
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(4.dp)
                                .clip(CircleShape),
                            color = tokens.statusApproval,
                            trackColor = tokens.hairlineBorder,
                        )
                    } else {
                        LinearProgressIndicator(
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(4.dp)
                                .clip(CircleShape),
                            color = tokens.statusApproval,
                            trackColor = tokens.hairlineBorder,
                        )
                    }
                }
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(Space2),
            ) {
                val approveOnceInteraction = remember { MutableInteractionSource() }
                Button(
                    onClick = {
                        haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                        onApproveOnce()
                    },
                    enabled = !isSyncing,
                    interactionSource = approveOnceInteraction,
                    modifier = Modifier
                        .weight(1f)
                        .defaultMinSize(minHeight = 44.dp)
                        .zeronPressScale(approveOnceInteraction, pressedScale = 0.96f),
                    shape = CircleShape,
                    contentPadding = PaddingValues(horizontal = Space2, vertical = Space2),
                    colors = skeinPrimaryButtonColors(
                        containerColor = tokens.statusDone,
                        contentColor = colors.accentText,
                    ),
                ) {
                    Text(
                        text = skeinString(SkeinStr.approvals_approve_once),
                        style = MaterialTheme.typography.labelLarge,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        softWrap = false,
                        overflow = TextOverflow.Ellipsis,
                    )
                }

                val approveSessionInteraction = remember { MutableInteractionSource() }
                Surface(
                    onClick = {
                        haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                        onApproveSession()
                    },
                    enabled = !isSyncing,
                    interactionSource = approveSessionInteraction,
                    modifier = Modifier
                        .weight(1f)
                        .defaultMinSize(minHeight = 44.dp)
                        .zeronPressScale(approveSessionInteraction, pressedScale = 0.96f),
                    shape = CircleShape,
                    color = SkeinTheme.zeronChipBg,
                    contentColor = if (isSyncing) colors.textMuted else colors.text,
                ) {
                    Box(
                        modifier = Modifier.padding(horizontal = Space2, vertical = Space2),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = skeinString(SkeinStr.approvals_approve_session),
                            style = MaterialTheme.typography.labelLarge,
                            maxLines = 1,
                            softWrap = false,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }

                val denyInteraction = remember { MutableInteractionSource() }
                Surface(
                    onClick = {
                        haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                        onDeny()
                    },
                    enabled = !isSyncing,
                    interactionSource = denyInteraction,
                    modifier = Modifier
                        .weight(1f)
                        .defaultMinSize(minHeight = 44.dp)
                        .zeronPressScale(denyInteraction, pressedScale = 0.96f),
                    shape = CircleShape,
                    color = if (isSyncing) {
                        SkeinTheme.zeronChipBg.copy(alpha = 0.5f)
                    } else {
                        lerp(SkeinTheme.zeronChipBg, tokens.statusFailed, 0.14f)
                    },
                    contentColor = if (isSyncing) colors.textMuted else tokens.statusFailed,
                ) {
                    Box(
                        modifier = Modifier.padding(horizontal = Space2, vertical = Space2),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = skeinString(SkeinStr.approvals_deny),
                            style = MaterialTheme.typography.labelLarge,
                            fontWeight = FontWeight.Medium,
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
