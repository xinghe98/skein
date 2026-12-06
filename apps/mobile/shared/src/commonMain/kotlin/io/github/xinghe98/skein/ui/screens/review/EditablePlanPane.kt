package io.github.xinghe98.skein.ui.screens.review

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.interaction.MutableInteractionSource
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
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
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
import androidx.compose.ui.graphics.Shape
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
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.ZeronEmptyState
import io.github.xinghe98.skein.ui.components.ZeronIconTile
import io.github.xinghe98.skein.ui.components.ZeronSegmentedGap
import io.github.xinghe98.skein.ui.components.ZeronSegmentedGroup
import io.github.xinghe98.skein.ui.components.ZeronSegmentedRow
import io.github.xinghe98.skein.ui.components.ZeronTonalCircleButton
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.components.zeronSegmentShape
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTokens
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.zeronPressScale

@Composable
fun EditablePlanPane(
    sessionId: String,
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val scheme = MaterialTheme.colorScheme
    val reducedMotion = rememberReducedMotion()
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
    val targetProgress = if (totalCount > 0) doneCount.toFloat() / totalCount.toFloat() else 0f
    val animatedProgress by animateFloatAsState(
        targetValue = targetProgress,
        animationSpec = SkeinMotion.defaultEffectsSpec(reducedMotion),
        label = "plan-progress",
    )
    val progressColor by animateColorAsState(
        targetValue = if (totalCount > 0 && doneCount == totalCount) tokens.statusDone else colors.accent,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "plan-progress-color",
    )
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
        // Zeron progress header card
        val editBtnInteraction = remember { MutableInteractionSource() }
        Surface(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp, vertical = 8.dp),
            shape = RoundedCornerShape(22.dp),
            color = SkeinTheme.zeronCardBg,
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 14.dp, vertical = 12.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    val summaryText = if (totalCount > 0 && doneCount == totalCount) {
                        skeinString(SkeinStr.plan_tray_all_done, totalCount)
                    } else {
                        skeinString(SkeinStr.plan_tray_summary, doneCount, totalCount)
                    }
                    Text(
                        text = summaryText,
                        color = colors.text,
                        style = MaterialTheme.typography.titleMedium,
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

                    Surface(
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
                        interactionSource = editBtnInteraction,
                        shape = CircleShape,
                        color = if (isEditing) scheme.surfaceContainerHigh else scheme.secondaryContainer,
                        contentColor = if (isEditing) colors.text else colors.accent,
                        modifier = Modifier
                            .defaultMinSize(minHeight = 38.dp)
                            .zeronPressScale(editBtnInteraction, pressedScale = 0.95f),
                    ) {
                        Row(
                            modifier = Modifier.padding(horizontal = 14.dp, vertical = 8.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(5.dp),
                        ) {
                            if (!isEditing) {
                                Icon(
                                    imageVector = Icons.Outlined.Edit,
                                    contentDescription = null,
                                    modifier = Modifier.size(15.dp),
                                )
                            }
                            Text(
                                text = skeinString(if (isEditing) SkeinStr.common_cancel else SkeinStr.plan_edit_btn),
                                style = MaterialTheme.typography.labelLarge,
                                fontWeight = FontWeight.SemiBold,
                                maxLines = 1,
                                softWrap = false,
                            )
                        }
                    }
                }

                LinearProgressIndicator(
                    progress = { animatedProgress },
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(6.dp)
                        .clip(CircleShape),
                    color = progressColor,
                    trackColor = colors.surfaceInset,
                )
            }
        }

        if (!isEditing && snapshotSteps.isEmpty()) {
            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
                contentAlignment = Alignment.Center,
            ) {
                ZeronEmptyState(
                    icon = Icons.Outlined.CheckCircle,
                    title = skeinString(SkeinStr.thread_tab_plan),
                    body = skeinString(SkeinStr.plan_empty_hint),
                    action = {
                        val addEmptyInteraction = remember { MutableInteractionSource() }
                        Surface(
                            onClick = {
                                editedSteps = snapshotSteps
                                isEditing = true
                            },
                            interactionSource = addEmptyInteraction,
                            shape = CircleShape,
                            color = scheme.secondaryContainer,
                            contentColor = colors.accent,
                            modifier = Modifier
                                .defaultMinSize(minHeight = 44.dp)
                                .zeronPressScale(addEmptyInteraction, pressedScale = 0.96f),
                        ) {
                            Row(
                                modifier = Modifier.padding(horizontal = 16.dp, vertical = 10.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(6.dp),
                            ) {
                                Icon(
                                    imageVector = Icons.Outlined.Add,
                                    contentDescription = null,
                                    modifier = Modifier.size(16.dp),
                                )
                                Text(
                                    text = skeinString(SkeinStr.plan_add_step_btn),
                                    style = MaterialTheme.typography.labelLarge,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    softWrap = false,
                                )
                            }
                        }
                    },
                )
            }
        } else {
            LazyColumn(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
                contentPadding = PaddingValues(top = 4.dp, bottom = 16.dp),
            ) {
                if (!isEditing) {
                    item(key = "plan-steps-read-group") {
                        ZeronSegmentedGroup(
                            count = snapshotSteps.size,
                            horizontalPadding = 12.dp,
                            outerRadius = 22.dp,
                            innerRadius = 6.dp,
                        ) { idx, shape ->
                            val step = snapshotSteps[idx]
                            PlanStepReadRow(
                                index = idx,
                                step = step,
                                shape = shape,
                                onToggleStatus = {
                                    haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                    val nextStatus = nextPlanStatus(step.status)
                                    val nextList = snapshotSteps.toMutableList().apply {
                                        this[idx] = step.copy(status = nextStatus)
                                    }
                                    actions.onUpdatePlan(sessionId, nextList, false, "")
                                },
                            )
                        }
                    }
                } else {
                    itemsIndexed(
                        items = editedSteps,
                        key = { idx, step -> step.id.ifBlank { "edit-step-$idx" } },
                    ) { idx, step ->
                        val shape = zeronSegmentShape(
                            index = idx,
                            count = editedSteps.size,
                            outer = 22.dp,
                            inner = 6.dp,
                        )
                        Column(
                            modifier = Modifier
                                .animateItem()
                                .padding(horizontal = 12.dp),
                        ) {
                            PlanStepEditRow(
                                index = idx,
                                total = editedSteps.size,
                                step = step,
                                shape = shape,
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
                            if (idx < editedSteps.lastIndex) {
                                Spacer(Modifier.height(ZeronSegmentedGap))
                            }
                        }
                    }

                    // Clean inline add-step pill input
                    item(key = "add-plan-step") {
                        Surface(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 12.dp, vertical = 10.dp),
                            shape = RoundedCornerShape(22.dp),
                            color = SkeinTheme.zeronCardBg,
                        ) {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(10.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                OutlinedTextField(
                                    value = newStepTitle,
                                    onValueChange = { newStepTitle = it },
                                    modifier = Modifier.weight(1f),
                                    singleLine = true,
                                    placeholder = {
                                        Text(
                                            text = skeinString(SkeinStr.plan_add_step_placeholder),
                                            color = colors.textMuted,
                                            style = MaterialTheme.typography.bodySmall,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    },
                                    textStyle = MaterialTheme.typography.bodyMedium.copy(color = colors.text),
                                    shape = CircleShape,
                                    colors = OutlinedTextFieldDefaults.colors(
                                        focusedBorderColor = colors.accent,
                                        unfocusedBorderColor = Color.Transparent,
                                        focusedContainerColor = colors.surfaceInset,
                                        unfocusedContainerColor = colors.surfaceInset,
                                    ),
                                )
                                ZeronTonalCircleButton(
                                    icon = Icons.Outlined.Add,
                                    contentDescription = skeinString(SkeinStr.plan_add_step_btn),
                                    onClick = {
                                        val newStep = PlanStep(
                                            id = "step-${randomUuidString().take(8)}",
                                            title = newStepTitle.trim(),
                                            status = ProtocolConstants.PLAN_PENDING,
                                        )
                                        editedSteps = editedSteps + newStep
                                        newStepTitle = ""
                                    },
                                    size = 44.dp,
                                    iconSize = 20.dp,
                                    containerColor = colors.accent,
                                    contentColor = colors.accentText,
                                )
                            }
                        }
                    }
                }
            }
        }

        if (isEditing) {
            val saveInteraction = remember { MutableInteractionSource() }
            val sendInteraction = remember { MutableInteractionSource() }
            Surface(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(topStart = 24.dp, topEnd = 24.dp),
                color = SkeinTheme.zeronSheetBg,
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .navigationBarsPadding()
                        .imePadding()
                        .padding(horizontal = 14.dp, vertical = 12.dp),
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Surface(
                        onClick = {
                            val steps = buildSanitizedSteps()
                            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                            actions.onUpdatePlan(sessionId, steps, false, "")
                            newStepTitle = ""
                            isEditing = false
                        },
                        interactionSource = saveInteraction,
                        shape = CircleShape,
                        color = scheme.surfaceContainerHigh,
                        contentColor = colors.text,
                        modifier = Modifier
                            .weight(1f)
                            .defaultMinSize(minHeight = 48.dp)
                            .zeronPressScale(saveInteraction, pressedScale = 0.96f),
                    ) {
                        Box(
                            modifier = Modifier.padding(horizontal = 14.dp, vertical = 12.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                text = skeinString(SkeinStr.common_save),
                                style = MaterialTheme.typography.labelLarge,
                                fontWeight = FontWeight.SemiBold,
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                    Button(
                        onClick = {
                            val steps = buildSanitizedSteps()
                            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                            actions.onUpdatePlan(sessionId, steps, true, "")
                            newStepTitle = ""
                            isEditing = false
                        },
                        interactionSource = sendInteraction,
                        modifier = Modifier
                            .weight(1.4f)
                            .defaultMinSize(minHeight = 48.dp)
                            .zeronPressScale(sendInteraction, pressedScale = 0.96f),
                        shape = CircleShape,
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
                            style = MaterialTheme.typography.labelLarge,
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
private fun PlanStepReadRow(
    index: Int,
    step: PlanStep,
    shape: Shape,
    onToggleStatus: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val reducedMotion = rememberReducedMotion()
    val meta = planStatusVisuals(step.status)
    val animatedTint by animateColorAsState(
        targetValue = meta.tint,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "plan-step-tint",
    )
    val isDeemphasized = step.status == ProtocolConstants.PLAN_SKIPPED || step.status == ProtocolConstants.PLAN_DONE

    ZeronSegmentedRow(
        shape = shape,
        onClick = onToggleStatus,
        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.Top,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            ZeronIconTile(
                icon = meta.icon,
                tint = animatedTint,
                size = 36.dp,
                iconSize = 18.dp,
                cornerRadius = 12.dp,
            )
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(6.dp),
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
                    accentColor = animatedTint,
                )
            }
        }
    }
}

@Composable
private fun PlanStepEditRow(
    index: Int,
    total: Int,
    step: PlanStep,
    shape: Shape,
    onCycleStatus: () -> Unit,
    onTitleChanged: (String) -> Unit,
    onMoveUp: () -> Unit,
    onMoveDown: () -> Unit,
    onDelete: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val reducedMotion = rememberReducedMotion()
    val meta = planStatusVisuals(step.status)
    val animatedTint by animateColorAsState(
        targetValue = meta.tint,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "plan-edit-tint",
    )
    val statusInteraction = remember { MutableInteractionSource() }

    ZeronSegmentedRow(
        shape = shape,
        contentPadding = PaddingValues(14.dp),
    ) {
        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = "#${index + 1}",
                    color = colors.textMuted,
                    style = SkeinTypographyTokens.monoSmall,
                    fontWeight = FontWeight.SemiBold,
                )

                // Status cycle pill (pending -> in_progress -> done -> skipped -> pending)
                Surface(
                    onClick = onCycleStatus,
                    interactionSource = statusInteraction,
                    modifier = Modifier
                        .defaultMinSize(minHeight = 38.dp)
                        .zeronPressScale(statusInteraction, pressedScale = 0.95f),
                    shape = CircleShape,
                    color = lerp(colors.surfaceInset, animatedTint, 0.16f),
                    contentColor = animatedTint,
                ) {
                    Row(
                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 7.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Icon(
                            imageVector = meta.icon,
                            contentDescription = null,
                            modifier = Modifier.size(15.dp),
                        )
                        Text(
                            text = meta.label,
                            style = MaterialTheme.typography.labelMedium,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }

                Spacer(modifier = Modifier.weight(1f))

                ZeronTonalCircleButton(
                    icon = Icons.Outlined.ArrowUpward,
                    contentDescription = skeinString(SkeinStr.pty_key_up),
                    onClick = onMoveUp,
                    enabled = index > 0,
                    size = 36.dp,
                    iconSize = 16.dp,
                )
                ZeronTonalCircleButton(
                    icon = Icons.Outlined.ArrowDownward,
                    contentDescription = skeinString(SkeinStr.pty_key_down),
                    onClick = onMoveDown,
                    enabled = index < total - 1,
                    size = 36.dp,
                    iconSize = 16.dp,
                )
                ZeronTonalCircleButton(
                    icon = Icons.Outlined.Delete,
                    contentDescription = skeinString(SkeinStr.plan_delete_step_cd),
                    onClick = onDelete,
                    size = 36.dp,
                    iconSize = 16.dp,
                    containerColor = lerp(colors.surfaceInset, colors.badgeDeletion, 0.14f),
                    contentColor = colors.badgeDeletion,
                )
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
                shape = RoundedCornerShape(16.dp),
                colors = OutlinedTextFieldDefaults.colors(
                    focusedBorderColor = colors.accent,
                    unfocusedBorderColor = Color.Transparent,
                    focusedContainerColor = colors.surfaceInset,
                    unfocusedContainerColor = colors.surfaceInset,
                ),
            )
        }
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
