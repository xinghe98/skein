package io.github.xinghe98.skein.ui.screens.review

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Send
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.ArrowDownward
import androidx.compose.material.icons.outlined.ArrowUpward
import androidx.compose.material.icons.outlined.Autorenew
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.ErrorOutline
import androidx.compose.material.icons.outlined.RadioButtonUnchecked
import androidx.compose.material.icons.outlined.RemoveCircleOutline
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.randomUuidString
import io.github.xinghe98.skein.protocol.PlanStep
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.skeinOutlinedButtonColors
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTokens
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens

@Composable
fun EditablePlanPane(
    sessionId: String,
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val haptics = LocalHapticFeedback.current

    val snapshotSteps = uiState.plans[sessionId].orEmpty()
    var isEditing by rememberSaveable(sessionId) { mutableStateOf(false) }
    var editedSteps by remember(sessionId) { mutableStateOf(snapshotSteps) }
    var newStepTitle by rememberSaveable(sessionId) { mutableStateOf("") }

    LaunchedEffect(snapshotSteps, isEditing) {
        if (!isEditing) {
            editedSteps = snapshotSteps
        }
    }

    val displayedSteps = if (isEditing) editedSteps else snapshotSteps
    val totalCount = displayedSteps.size
    val doneCount = displayedSteps.count { it.status == ProtocolConstants.PLAN_DONE }
    val progress = if (totalCount > 0) doneCount.toFloat() / totalCount.toFloat() else 0f
    val isDirty = isEditing && (editedSteps != snapshotSteps || newStepTitle.isNotBlank())

    fun buildSanitizedSteps(): List<PlanStep> {
        val base = editedSteps.mapNotNull { step ->
            val trimmed = step.title.trim()
            if (trimmed.isEmpty()) null else step.copy(title = trimmed)
        }
        val extra = newStepTitle.trim()
        return if (extra.isNotEmpty()) {
            base + PlanStep(
                id = "step-${randomUuidString().take(8)}",
                title = extra,
                status = ProtocolConstants.PLAN_PENDING,
            )
        } else {
            base
        }
    }

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(colors.background),
    ) {
        // Progress header & Edit / Cancel toggle
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .background(colors.surface)
                .padding(horizontal = SkeinTokens.Space3, vertical = SkeinTokens.Space2),
            verticalArrangement = Arrangement.spacedBy(SkeinTokens.Space2),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(SkeinTokens.Space2),
            ) {
                val summaryText = if (totalCount > 0 && doneCount == totalCount) {
                    skeinString(SkeinStr.plan_tray_all_done, totalCount)
                } else {
                    skeinString(SkeinStr.plan_tray_summary, doneCount, totalCount)
                }
                Text(
                    text = summaryText,
                    color = colors.text,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )

                if (isDirty) {
                    SkeinPill(
                        label = skeinString(SkeinStr.plan_unsent_badge),
                        accentColor = colors.badgeWarning,
                    )
                }

                OutlinedButton(
                    onClick = {
                        if (isEditing) {
                            editedSteps = snapshotSteps
                            newStepTitle = ""
                            isEditing = false
                        } else {
                            editedSteps = snapshotSteps
                            isEditing = true
                        }
                    },
                    modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                    shape = RoundedCornerShape(SkeinTokens.RadiusLG),
                    border = BorderStroke(1.dp, if (isEditing) colors.borderControl else colors.accent),
                    contentPadding = PaddingValues(horizontal = SkeinTokens.Space3, vertical = SkeinTokens.Space2),
                    colors = skeinOutlinedButtonColors(
                        contentColor = if (isEditing) colors.text else colors.accent,
                    ),
                ) {
                    if (!isEditing) {
                        Icon(
                            imageVector = Icons.Outlined.Edit,
                            contentDescription = null,
                            modifier = Modifier.size(15.dp),
                        )
                        Spacer(modifier = Modifier.width(SkeinTokens.Space1))
                    }
                    Text(
                        text = skeinString(if (isEditing) SkeinStr.common_cancel else SkeinStr.plan_edit_btn),
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
            }

            LinearProgressIndicator(
                progress = { progress },
                modifier = Modifier
                    .fillMaxWidth()
                    .height(6.dp)
                    .clip(CircleShape),
                color = if (totalCount > 0 && doneCount == totalCount) tokens.statusDone else colors.accent,
                trackColor = tokens.sliderTrackBg,
            )
        }

        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(1.dp)
                .background(tokens.hairlineBorder),
        )

        if (!isEditing && snapshotSteps.isEmpty()) {
            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .padding(SkeinTokens.Space4),
                contentAlignment = Alignment.Center,
            ) {
                SkeinOutlinedCard(
                    modifier = Modifier.fillMaxWidth(),
                    containerColor = tokens.cardBg,
                    borderColor = tokens.hairlineBorder,
                ) {
                    Text(
                        text = skeinString(SkeinStr.plan_empty_hint),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodyMedium,
                    )
                    OutlinedButton(
                        onClick = {
                            editedSteps = snapshotSteps
                            isEditing = true
                        },
                        modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                        shape = RoundedCornerShape(SkeinTokens.RadiusLG),
                        border = BorderStroke(1.dp, colors.accent),
                        colors = skeinOutlinedButtonColors(contentColor = colors.accent),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.Add,
                            contentDescription = null,
                            modifier = Modifier.size(16.dp),
                        )
                        Spacer(modifier = Modifier.width(SkeinTokens.SpaceTight))
                        Text(
                            text = skeinString(SkeinStr.plan_add_step_btn),
                            style = MaterialTheme.typography.labelMedium,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }
            }
        } else {
            LazyColumn(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
                contentPadding = PaddingValues(SkeinTokens.Space3),
                verticalArrangement = Arrangement.spacedBy(SkeinTokens.Space2),
            ) {
                if (!isEditing) {
                    itemsIndexed(
                        items = snapshotSteps,
                        key = { idx, step -> step.id.ifBlank { "read-step-$idx" } },
                    ) { idx, step ->
                        PlanStepReadCard(index = idx, step = step)
                    }
                } else {
                    itemsIndexed(
                        items = editedSteps,
                        key = { idx, step -> step.id.ifBlank { "edit-step-$idx" } },
                    ) { idx, step ->
                        PlanStepEditCard(
                            index = idx,
                            total = editedSteps.size,
                            step = step,
                            onCycleStatus = {
                                haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                val nextStatus = nextPlanStatus(step.status)
                                editedSteps = editedSteps.toMutableList().apply {
                                    this[idx] = step.copy(status = nextStatus)
                                }
                            },
                            onTitleChanged = { updatedTitle ->
                                editedSteps = editedSteps.toMutableList().apply {
                                    this[idx] = step.copy(title = updatedTitle)
                                }
                            },
                            onMoveUp = {
                                if (idx > 0) {
                                    haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                    editedSteps = editedSteps.toMutableList().apply {
                                        val tmp = this[idx - 1]
                                        this[idx - 1] = this[idx]
                                        this[idx] = tmp
                                    }
                                }
                            },
                            onMoveDown = {
                                if (idx < editedSteps.lastIndex) {
                                    haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                    editedSteps = editedSteps.toMutableList().apply {
                                        val tmp = this[idx + 1]
                                        this[idx + 1] = this[idx]
                                        this[idx] = tmp
                                    }
                                }
                            },
                            onDelete = {
                                haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                                editedSteps = editedSteps.toMutableList().apply {
                                    removeAt(idx)
                                }
                            },
                        )
                    }

                    item(key = "add-plan-step") {
                        SkeinOutlinedCard(
                            modifier = Modifier.fillMaxWidth(),
                            containerColor = tokens.cardBg,
                            borderColor = tokens.hairlineBorder,
                        ) {
                            OutlinedTextField(
                                value = newStepTitle,
                                onValueChange = { newStepTitle = it },
                                modifier = Modifier.fillMaxWidth(),
                                singleLine = true,
                                placeholder = {
                                    Text(
                                        text = skeinString(SkeinStr.plan_add_step_placeholder),
                                        color = colors.textMuted,
                                        style = MaterialTheme.typography.bodySmall,
                                    )
                                },
                                textStyle = MaterialTheme.typography.bodyMedium.copy(color = colors.text),
                                shape = RoundedCornerShape(SkeinTokens.RadiusMD),
                                colors = OutlinedTextFieldDefaults.colors(
                                    focusedBorderColor = colors.accent,
                                    unfocusedBorderColor = colors.borderControl,
                                    focusedContainerColor = colors.surfaceInset,
                                    unfocusedContainerColor = colors.surfaceInset,
                                ),
                            )
                            OutlinedButton(
                                onClick = {
                                    val newStep = PlanStep(
                                        id = "step-${randomUuidString().take(8)}",
                                        title = newStepTitle.trim(),
                                        status = ProtocolConstants.PLAN_PENDING,
                                    )
                                    editedSteps = editedSteps + newStep
                                    newStepTitle = ""
                                },
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .defaultMinSize(minHeight = 44.dp),
                                shape = RoundedCornerShape(SkeinTokens.RadiusLG),
                                border = BorderStroke(1.dp, colors.accent),
                                colors = skeinOutlinedButtonColors(contentColor = colors.accent),
                            ) {
                                Icon(
                                    imageVector = Icons.Outlined.Add,
                                    contentDescription = null,
                                    modifier = Modifier.size(16.dp),
                                )
                                Spacer(modifier = Modifier.width(SkeinTokens.SpaceTight))
                                Text(
                                    text = skeinString(SkeinStr.plan_add_step_btn),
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
        }

        if (isEditing) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(tokens.popoverBg)
                    .navigationBarsPadding()
                    .imePadding(),
            ) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(1.dp)
                        .background(tokens.hairlineBorder),
                )
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = SkeinTokens.Space3, vertical = SkeinTokens.Space2),
                    horizontalArrangement = Arrangement.spacedBy(SkeinTokens.Space2),
                ) {
                    OutlinedButton(
                        onClick = {
                            val steps = buildSanitizedSteps()
                            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                            actions.onUpdatePlan(sessionId, steps, false, "")
                            newStepTitle = ""
                            isEditing = false
                        },
                        modifier = Modifier
                            .weight(1f)
                            .defaultMinSize(minHeight = 48.dp),
                        shape = RoundedCornerShape(SkeinTokens.RadiusLG),
                        border = BorderStroke(1.dp, colors.borderControl),
                        colors = skeinOutlinedButtonColors(contentColor = colors.text),
                    ) {
                        Text(
                            text = skeinString(SkeinStr.common_save),
                            style = MaterialTheme.typography.labelMedium,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            softWrap = false,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    Button(
                        onClick = {
                            val steps = buildSanitizedSteps()
                            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                            actions.onUpdatePlan(sessionId, steps, true, "")
                            newStepTitle = ""
                            isEditing = false
                        },
                        modifier = Modifier
                            .weight(1.4f)
                            .defaultMinSize(minHeight = 48.dp),
                        shape = RoundedCornerShape(SkeinTokens.RadiusLG),
                        colors = skeinPrimaryButtonColors(),
                    ) {
                        Icon(
                            imageVector = Icons.AutoMirrored.Outlined.Send,
                            contentDescription = null,
                            modifier = Modifier.size(16.dp),
                        )
                        Spacer(modifier = Modifier.width(SkeinTokens.SpaceTight))
                        Text(
                            text = skeinString(SkeinStr.plan_send_revised_btn),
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

@Composable
private fun PlanStepReadCard(
    index: Int,
    step: PlanStep,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val meta = planStatusVisuals(step.status)
    val isDeemphasized = step.status == ProtocolConstants.PLAN_SKIPPED || step.status == ProtocolConstants.PLAN_DONE

    SkeinOutlinedCard(
        modifier = Modifier.fillMaxWidth(),
        containerColor = tokens.cardBg,
        borderColor = if (step.status == ProtocolConstants.PLAN_IN_PROGRESS) {
            tokens.statusWorking.copy(alpha = 0.65f)
        } else {
            tokens.hairlineBorder
        },
        contentPadding = PaddingValues(horizontal = SkeinTokens.Space3, vertical = SkeinTokens.SpaceSnug),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.Top,
            horizontalArrangement = Arrangement.spacedBy(SkeinTokens.Space2),
        ) {
            Icon(
                imageVector = meta.icon,
                contentDescription = meta.label,
                tint = meta.tint,
                modifier = Modifier
                    .padding(top = 2.dp)
                    .size(18.dp),
            )
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(SkeinTokens.Space1),
            ) {
                Text(
                    text = "${index + 1}. ${step.title}",
                    color = if (step.status == ProtocolConstants.PLAN_SKIPPED) colors.textMuted else colors.text,
                    style = MaterialTheme.typography.bodyMedium.copy(
                        textDecoration = if (isDeemphasized) TextDecoration.LineThrough else TextDecoration.None,
                    ),
                )
                SkeinPill(
                    label = meta.label,
                    accentColor = meta.tint,
                )
            }
        }
    }
}

@Composable
private fun PlanStepEditCard(
    index: Int,
    total: Int,
    step: PlanStep,
    onCycleStatus: () -> Unit,
    onTitleChanged: (String) -> Unit,
    onMoveUp: () -> Unit,
    onMoveDown: () -> Unit,
    onDelete: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val meta = planStatusVisuals(step.status)

    SkeinOutlinedCard(
        modifier = Modifier.fillMaxWidth(),
        containerColor = tokens.cardBg,
        borderColor = tokens.hairlineBorder,
        contentSpacing = SkeinTokens.Space2,
        contentPadding = PaddingValues(SkeinTokens.SpaceSnug),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(SkeinTokens.Space1),
        ) {
            Text(
                text = "#${index + 1}",
                color = colors.textMuted,
                style = SkeinTypographyTokens.monoSmall,
                fontWeight = FontWeight.SemiBold,
            )

            // Status cycle chip (pending -> in_progress -> done -> skipped -> pending)
            Surface(
                onClick = onCycleStatus,
                modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                shape = RoundedCornerShape(SkeinTokens.RadiusPill),
                color = lerp(colors.surfaceInset, meta.tint, 0.14f),
                border = BorderStroke(1.dp, meta.tint.copy(alpha = 0.55f)),
            ) {
                Row(
                    modifier = Modifier.padding(horizontal = SkeinTokens.SpaceSnug, vertical = SkeinTokens.SpaceTight),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(SkeinTokens.SpaceTight),
                ) {
                    Icon(
                        imageVector = meta.icon,
                        contentDescription = null,
                        tint = meta.tint,
                        modifier = Modifier.size(15.dp),
                    )
                    Text(
                        text = meta.label,
                        color = meta.tint,
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
            }

            Spacer(modifier = Modifier.weight(1f))

            IconButton(
                onClick = onMoveUp,
                enabled = index > 0,
                modifier = Modifier.defaultMinSize(minWidth = 44.dp, minHeight = 44.dp),
            ) {
                Icon(
                    imageVector = Icons.Outlined.ArrowUpward,
                    contentDescription = skeinString(SkeinStr.pty_key_up),
                    tint = if (index > 0) colors.text else colors.textMuted.copy(alpha = 0.45f),
                    modifier = Modifier.size(18.dp),
                )
            }

            IconButton(
                onClick = onMoveDown,
                enabled = index < total - 1,
                modifier = Modifier.defaultMinSize(minWidth = 44.dp, minHeight = 44.dp),
            ) {
                Icon(
                    imageVector = Icons.Outlined.ArrowDownward,
                    contentDescription = skeinString(SkeinStr.pty_key_down),
                    tint = if (index < total - 1) colors.text else colors.textMuted.copy(alpha = 0.45f),
                    modifier = Modifier.size(18.dp),
                )
            }

            IconButton(
                onClick = onDelete,
                modifier = Modifier.defaultMinSize(minWidth = 44.dp, minHeight = 44.dp),
            ) {
                Icon(
                    imageVector = Icons.Outlined.Delete,
                    contentDescription = skeinString(SkeinStr.plan_delete_step_cd),
                    tint = colors.badgeDeletion,
                    modifier = Modifier.size(18.dp),
                )
            }
        }

        OutlinedTextField(
            value = step.title,
            onValueChange = onTitleChanged,
            modifier = Modifier.fillMaxWidth(),
            minLines = 1,
            maxLines = 3,
            placeholder = {
                Text(
                    text = skeinString(SkeinStr.plan_add_step_placeholder),
                    color = colors.textMuted,
                    style = MaterialTheme.typography.bodySmall,
                )
            },
            textStyle = MaterialTheme.typography.bodyMedium.copy(color = colors.text),
            shape = RoundedCornerShape(SkeinTokens.RadiusMD),
            colors = OutlinedTextFieldDefaults.colors(
                focusedBorderColor = colors.accent,
                unfocusedBorderColor = colors.borderControl,
                focusedContainerColor = colors.surfaceInset,
                unfocusedContainerColor = colors.surfaceInset,
            ),
        )
    }
}

private data class PlanStatusVisuals(
    val label: String,
    val icon: ImageVector,
    val tint: Color,
)

@Composable
private fun planStatusVisuals(status: String): PlanStatusVisuals {
    val tokens = SkeinTheme.tokens
    return when (status) {
        ProtocolConstants.PLAN_IN_PROGRESS -> PlanStatusVisuals(
            label = skeinString(SkeinStr.plan_status_in_progress),
            icon = Icons.Outlined.Autorenew,
            tint = tokens.statusWorking,
        )
        ProtocolConstants.PLAN_DONE -> PlanStatusVisuals(
            label = skeinString(SkeinStr.plan_status_done),
            icon = Icons.Outlined.CheckCircle,
            tint = tokens.statusDone,
        )
        ProtocolConstants.PLAN_SKIPPED -> PlanStatusVisuals(
            label = skeinString(SkeinStr.plan_status_skipped),
            icon = Icons.Outlined.RemoveCircleOutline,
            tint = tokens.statusMuted,
        )
        ProtocolConstants.PLAN_FAILED -> PlanStatusVisuals(
            label = skeinString(SkeinStr.plan_status_failed),
            icon = Icons.Outlined.ErrorOutline,
            tint = tokens.statusFailed,
        )
        else -> PlanStatusVisuals(
            label = skeinString(SkeinStr.plan_status_pending),
            icon = Icons.Outlined.RadioButtonUnchecked,
            tint = tokens.statusMuted,
        )
    }
}

private fun nextPlanStatus(current: String): String =
    when (current) {
        ProtocolConstants.PLAN_PENDING -> ProtocolConstants.PLAN_IN_PROGRESS
        ProtocolConstants.PLAN_IN_PROGRESS -> ProtocolConstants.PLAN_DONE
        ProtocolConstants.PLAN_DONE -> ProtocolConstants.PLAN_SKIPPED
        else -> ProtocolConstants.PLAN_PENDING
    }
