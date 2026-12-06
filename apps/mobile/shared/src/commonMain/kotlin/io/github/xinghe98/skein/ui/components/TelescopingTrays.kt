package io.github.xinghe98.skein.ui.components

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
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
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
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
import io.github.xinghe98.skein.ui.theme.ContentMs
import io.github.xinghe98.skein.ui.theme.RadiusCard
import io.github.xinghe98.skein.ui.theme.RadiusLG
import io.github.xinghe98.skein.ui.theme.RadiusMD
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.SpaceTight
import io.github.xinghe98.skein.ui.theme.controlTrayWidth
import io.github.xinghe98.skein.ui.theme.effectiveDuration
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion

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
    val hasAny = planSteps.isNotEmpty() ||
        queuedTurns.isNotEmpty() ||
        lastError != null ||
        pendingApproval != null
    if (!hasAny) return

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
            verticalArrangement = Arrangement.spacedBy(SpaceTight),
        ) {
            if (planSteps.isNotEmpty()) {
                PlanTelescopingTray(
                    steps = planSteps,
                    onEditPlan = onOpenPlanTab,
                    modifier = Modifier.width(step2W),
                )
            }

            if (queuedTurns.isNotEmpty()) {
                val queuePresentation = resolveQueueTrayPresentation(
                    isRunning = isRunning,
                    canSteer = canSteer,
                    isHostSyncing = isHostSyncing,
                )
                QueueTelescopingTray(
                    queuedTurns = queuedTurns,
                    presentation = queuePresentation,
                    isHostSyncing = isHostSyncing,
                    onPromote = onPromoteQueuedTurn,
                    onRemove = onDequeueTurn,
                    modifier = Modifier.width(step1W),
                )
            }

            if (lastError != null) {
                SessionErrorTrayCard(
                    payload = lastError,
                    modifier = Modifier.width(step1W),
                )
            }

            if (pendingApproval != null) {
                ApprovalTelescopingBanner(
                    approval = pendingApproval,
                    boundary = approvalBoundary,
                    isSyncing = isHostSyncing,
                    syncProgressLabel = syncProgressLabel,
                    syncProgress = syncProgress,
                    onApproveOnce = { onApproveOnce(pendingApproval) },
                    onApproveSession = { onApproveSession(pendingApproval) },
                    onDeny = { onDenyApproval(pendingApproval) },
                    modifier = Modifier.width(step1W),
                )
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

    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(topStart = RadiusCard, topEnd = RadiusCard, bottomStart = RadiusLG, bottomEnd = RadiusLG),
        color = tokens.trayBg,
        border = BorderStroke(1.dp, tokens.hairlineBorder),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = 44.dp)
                    .clickable(role = Role.Button) { expanded = !expanded }
                    .padding(start = Space3, end = Space1, top = Space1, bottom = Space1),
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
                OutlinedButton(
                    onClick = onEditPlan,
                    modifier = Modifier.defaultMinSize(minHeight = 36.dp),
                    shape = RoundedCornerShape(RadiusMD),
                    border = BorderStroke(1.dp, tokens.hairlineBorder),
                    contentPadding = PaddingValues(horizontal = Space2, vertical = Space1),
                    colors = skeinOutlinedButtonColors(contentColor = colors.accent),
                ) {
                    Text(
                        text = skeinString(SkeinStr.plan_tray_edit),
                        style = MaterialTheme.typography.labelSmall,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
                Icon(
                    imageVector = if (expanded) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore,
                    contentDescription = null,
                    tint = colors.textMuted,
                    modifier = Modifier
                        .padding(end = Space1)
                        .size(18.dp),
                )
            }

            AnimatedVisibility(
                visible = expanded,
                enter = expandVertically(tween(effectiveDuration(ContentMs, reducedMotion))) +
                    fadeIn(tween(effectiveDuration(ContentMs, reducedMotion))),
                exit = shrinkVertically(tween(effectiveDuration(ContentMs, reducedMotion))) +
                    fadeOut(tween(effectiveDuration(ContentMs, reducedMotion))),
            ) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(start = Space3, end = Space3, bottom = Space2),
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
    val tokens = SkeinTheme.tokens

    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(RadiusCard),
        color = tokens.trayBg,
        border = BorderStroke(1.dp, tokens.hairlineBorder),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = Space3, vertical = Space2),
            verticalArrangement = Arrangement.spacedBy(SpaceTight),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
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
                    .heightIn(max = 180.dp)
                    .verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(SpaceTight),
            ) {
                queuedTurns.forEachIndexed { idx, turn ->
                    val singleLinePreview = turn.prompt
                        .replace("\r\n", " ")
                        .replace('\n', ' ')
                        .trim()
                    Surface(
                        modifier = Modifier.fillMaxWidth(),
                        shape = RoundedCornerShape(RadiusMD),
                        color = colors.surfaceInset,
                        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                    ) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(start = Space2, end = Space1, top = Space1, bottom = Space1),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                        ) {
                            Text(
                                text = "#${idx + 1}",
                                color = colors.textMuted,
                                style = SkeinTypographyTokens.monoSmall,
                            )
                            Text(
                                text = singleLinePreview,
                                color = colors.text,
                                style = MaterialTheme.typography.bodySmall,
                                maxLines = 2,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f),
                            )
                            if (presentation.showSteerNowAction) {
                                val steerEnabled = presentation.steerNowEnabled && !isHostSyncing
                                OutlinedButton(
                                    onClick = { onPromote(turn.queueId) },
                                    enabled = steerEnabled,
                                    modifier = Modifier.defaultMinSize(minWidth = 48.dp, minHeight = 48.dp),
                                    shape = RoundedCornerShape(RadiusMD),
                                    border = BorderStroke(
                                        1.dp,
                                        if (steerEnabled) {
                                            colors.statusSteer.copy(alpha = 0.7f)
                                        } else {
                                            tokens.hairlineBorder
                                        },
                                    ),
                                    contentPadding = PaddingValues(horizontal = Space2, vertical = Space2),
                                    colors = skeinOutlinedButtonColors(contentColor = colors.statusSteer),
                                ) {
                                    Text(
                                        text = skeinString(SkeinStr.queue_tray_steer_now),
                                        style = MaterialTheme.typography.labelSmall,
                                        maxLines = 1,
                                        softWrap = false,
                                    )
                                }
                            }
                            val removeEnabled = presentation.removeEnabled && !isHostSyncing
                            IconButton(
                                onClick = { onRemove(turn.queueId) },
                                enabled = removeEnabled,
                                modifier = Modifier.size(48.dp),
                            ) {
                                Icon(
                                    imageVector = Icons.Outlined.Close,
                                    contentDescription = skeinString(SkeinStr.queue_tray_remove),
                                    tint = if (removeEnabled) {
                                        colors.textMuted
                                    } else {
                                        colors.textMuted.copy(alpha = 0.4f)
                                    },
                                    modifier = Modifier.size(16.dp),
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
internal fun SessionErrorTrayCard(
    payload: SessionErrorPayload,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens

    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(RadiusCard),
        color = lerp(tokens.trayBg, tokens.statusFailed, 0.12f),
        border = BorderStroke(1.dp, tokens.statusFailed),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = Space3, vertical = Space2),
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
                    style = MaterialTheme.typography.labelMedium,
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
        shape = RoundedCornerShape(RadiusCard),
        color = tokens.cardBg,
        border = BorderStroke(
            width = 1.dp,
            color = if (isSyncing) tokens.hairlineBorder else tokens.statusApproval,
        ),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = Space3, vertical = Space2),
            verticalArrangement = Arrangement.spacedBy(SpaceTight),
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
                                .height(4.dp),
                            color = tokens.statusApproval,
                            trackColor = tokens.hairlineBorder,
                        )
                    } else {
                        LinearProgressIndicator(
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(4.dp),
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
                Button(
                    onClick = {
                        haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                        onApproveOnce()
                    },
                    enabled = !isSyncing,
                    modifier = Modifier
                        .weight(1f)
                        .defaultMinSize(minHeight = 44.dp),
                    shape = RoundedCornerShape(RadiusLG),
                    contentPadding = PaddingValues(horizontal = Space2, vertical = Space2),
                    colors = skeinPrimaryButtonColors(
                        containerColor = tokens.statusDone,
                        contentColor = colors.accentText,
                    ),
                ) {
                    Text(
                        text = skeinString(SkeinStr.approvals_approve_once),
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        softWrap = false,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                OutlinedButton(
                    onClick = {
                        haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                        onApproveSession()
                    },
                    enabled = !isSyncing,
                    modifier = Modifier
                        .weight(1f)
                        .defaultMinSize(minHeight = 44.dp),
                    shape = RoundedCornerShape(RadiusLG),
                    border = BorderStroke(
                        1.dp,
                        if (isSyncing) tokens.hairlineBorder else colors.borderControl,
                    ),
                    contentPadding = PaddingValues(horizontal = Space2, vertical = Space2),
                    colors = skeinOutlinedButtonColors(contentColor = colors.text),
                ) {
                    Text(
                        text = skeinString(SkeinStr.approvals_approve_session),
                        style = MaterialTheme.typography.labelMedium,
                        maxLines = 1,
                        softWrap = false,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                OutlinedButton(
                    onClick = {
                        haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                        onDeny()
                    },
                    enabled = !isSyncing,
                    modifier = Modifier
                        .weight(1f)
                        .defaultMinSize(minHeight = 44.dp),
                    shape = RoundedCornerShape(RadiusLG),
                    border = BorderStroke(
                        1.dp,
                        if (isSyncing) tokens.hairlineBorder else tokens.statusFailed.copy(alpha = 0.75f),
                    ),
                    contentPadding = PaddingValues(horizontal = Space2, vertical = Space2),
                    colors = skeinOutlinedButtonColors(contentColor = tokens.statusFailed),
                ) {
                    Text(
                        text = skeinString(SkeinStr.approvals_deny),
                        style = MaterialTheme.typography.labelMedium,
                        maxLines = 1,
                        softWrap = false,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }
    }
}
