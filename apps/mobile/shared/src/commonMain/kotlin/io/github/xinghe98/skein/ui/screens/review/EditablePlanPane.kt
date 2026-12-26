package io.github.xinghe98.skein.ui.screens.review

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateFloatAsState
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
import androidx.compose.foundation.text.BasicTextField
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
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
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
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.randomUuidString
import io.github.xinghe98.skein.protocol.PlanStep
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.SkeinCompactSurface
import io.github.xinghe98.skein.ui.components.SkeinEmptyState
import io.github.xinghe98.skein.ui.components.SkeinIconTile
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinSegmentedGroup
import io.github.xinghe98.skein.ui.components.SkeinSegmentedRow
import io.github.xinghe98.skein.ui.components.SkeinTonalCircleButton
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion

internal data class EditablePlanStepRow(
    val uid: Long,
    val step: PlanStep,
)

internal data class EditablePlanRowsState(
    val rows: List<EditablePlanStepRow> = emptyList(),
    val nextUid: Long = 1L,
) {
    val steps: List<PlanStep>
        get() = rows.map { it.step }

    fun resetFrom(snapshotSteps: List<PlanStep>): EditablePlanRowsState {
        var uidCounter = nextUid
        val mapped = snapshotSteps.map { step ->
            EditablePlanStepRow(uid = uidCounter++, step = step)
        }
        return EditablePlanRowsState(rows = mapped, nextUid = uidCounter)
    }

    fun cycleStatus(uid: Long): EditablePlanRowsState {
        val curIdx = rows.indexOfFirst { it.uid == uid }
        if (curIdx < 0) return this
        val current = rows[curIdx]
        val updated = current.copy(step = current.step.copy(status = nextPlanStatus(current.step.status)))
        val next = rows.toMutableList().apply { this[curIdx] = updated }
        return copy(rows = next)
    }

    fun updateTitle(uid: Long, updatedTitle: String): EditablePlanRowsState {
        val curIdx = rows.indexOfFirst { it.uid == uid }
        if (curIdx < 0) return this
        val current = rows[curIdx]
        if (current.step.title == updatedTitle) return this
        val updated = current.copy(step = current.step.copy(title = updatedTitle))
        val next = rows.toMutableList().apply { this[curIdx] = updated }
        return copy(rows = next)
    }

    fun moveUp(uid: Long): EditablePlanRowsState {
        val curIdx = rows.indexOfFirst { it.uid == uid }
        if (curIdx <= 0) return this
        val next = rows.toMutableList().apply {
            val tmp = this[curIdx - 1]
            this[curIdx - 1] = this[curIdx]
            this[curIdx] = tmp
        }
        return copy(rows = next)
    }

    fun moveDown(uid: Long): EditablePlanRowsState {
        val curIdx = rows.indexOfFirst { it.uid == uid }
        if (curIdx < 0 || curIdx >= rows.lastIndex) return this
        val next = rows.toMutableList().apply {
            val tmp = this[curIdx + 1]
            this[curIdx + 1] = this[curIdx]
            this[curIdx] = tmp
        }
        return copy(rows = next)
    }

    fun delete(uid: Long): EditablePlanRowsState {
        val curIdx = rows.indexOfFirst { it.uid == uid }
        if (curIdx < 0) return this
        val next = rows.toMutableList().apply { removeAt(curIdx) }
        return copy(rows = next)
    }

    fun addStep(
        title: String,
        stepId: String = "step-${randomUuidString().take(8)}",
    ): EditablePlanRowsState {
        val newStep = PlanStep(
            id = stepId,
            title = title.trim(),
            status = ProtocolConstants.PLAN_PENDING,
        )
        val newRow = EditablePlanStepRow(uid = nextUid, step = newStep)
        return EditablePlanRowsState(
            rows = rows + newRow,
            nextUid = nextUid + 1L,
        )
    }
}

@Composable
fun EditablePlanPane(
    sessionId: String,
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val haptics = LocalHapticFeedback.current

    val snapshotSteps = uiState.plans[sessionId].orEmpty()
    var isEditing by rememberSaveable(sessionId) { mutableStateOf(false) }
    var editState by remember(sessionId) { mutableStateOf(EditablePlanRowsState().resetFrom(snapshotSteps)) }
    var newStepTitle by rememberSaveable(sessionId) { mutableStateOf("") }

    LaunchedEffect(snapshotSteps, isEditing) {
        if (!isEditing) {
            editState = editState.resetFrom(snapshotSteps)
        }
    }

    val editedRows = editState.rows
    val editedSteps = remember(editedRows) { editState.steps }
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
        val base = editedRows.mapNotNull { row ->
            val trimmed = row.step.title.trim()
            if (trimmed.isEmpty()) null else row.step.copy(title = trimmed)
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
        // Compact progress header card
        Surface(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp, vertical = 4.dp),
            shape = RoundedCornerShape(10.dp),
            color = SkeinTheme.cardBg,
            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 12.dp, vertical = 8.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    val summaryText = if (totalCount > 0 && doneCount == totalCount) {
                        skeinString(SkeinStr.plan_tray_all_done, totalCount)
                    } else {
                        skeinString(SkeinStr.plan_tray_summary, doneCount, totalCount)
                    }
                    Text(
                        text = summaryText,
                        color = colors.text,
                        style = MaterialTheme.typography.titleSmall.copy(
                            fontSize = 13.sp,
                            lineHeight = 17.sp,
                        ),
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

                    SkeinCompactSurface(
                        onClick = {
                            if (isEditing) {
                                editState = editState.resetFrom(snapshotSteps)
                                newStepTitle = ""
                                isEditing = false
                            } else {
                                editState = editState.resetFrom(snapshotSteps)
                                isEditing = true
                            }
                        },
                        shape = RoundedCornerShape(7.dp),
                        color = tokens.secondaryBtnBg,
                        contentColor = colors.text,
                        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                        pressedScale = 0.95f,
                    ) {
                        Row(
                            modifier = Modifier
                                .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                                .padding(horizontal = 10.dp, vertical = 6.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            if (!isEditing) {
                                Icon(
                                    imageVector = Icons.Outlined.Edit,
                                    contentDescription = null,
                                    modifier = Modifier.size(13.dp),
                                )
                            }
                            Text(
                                text = skeinString(if (isEditing) SkeinStr.common_cancel else SkeinStr.plan_edit_btn),
                                style = MaterialTheme.typography.labelSmall.copy(
                                    fontSize = 11.5.sp,
                                    lineHeight = 14.sp,
                                ),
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
                        .height(4.dp)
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
                SkeinEmptyState(
                    icon = Icons.Outlined.CheckCircle,
                    title = skeinString(SkeinStr.thread_tab_plan),
                    body = skeinString(SkeinStr.plan_empty_hint),
                    action = {
                        SkeinCompactSurface(
                            onClick = {
                                editState = editState.resetFrom(snapshotSteps)
                                isEditing = true
                            },
                            shape = RoundedCornerShape(8.dp),
                            color = tokens.primaryBtnBg,
                            contentColor = tokens.primaryBtnText,
                        ) {
                            Row(
                                modifier = Modifier
                                    .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                                    .padding(horizontal = 12.dp, vertical = 6.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(5.dp),
                            ) {
                                Icon(
                                    imageVector = Icons.Outlined.Add,
                                    contentDescription = null,
                                    modifier = Modifier.size(14.dp),
                                )
                                Text(
                                    text = skeinString(SkeinStr.plan_add_step_btn),
                                    style = MaterialTheme.typography.labelMedium.copy(
                                        fontSize = 12.sp,
                                        lineHeight = 15.sp,
                                    ),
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
                contentPadding = PaddingValues(top = 4.dp, bottom = 14.dp),
                verticalArrangement = if (isEditing) Arrangement.spacedBy(6.dp) else Arrangement.Top,
            ) {
                if (!isEditing) {
                    item(key = "plan-steps-read-group") {
                        SkeinSegmentedGroup(
                            count = snapshotSteps.size,
                            horizontalPadding = 12.dp,
                            outerRadius = 10.dp,
                            innerRadius = 0.dp,
                        ) { idx, shape ->
                            val step = snapshotSteps[idx]
                            PlanStepReadRow(
                                index = idx,
                                step = step,
                                shape = shape,
                                onToggleStatus = {
                                    if (idx !in snapshotSteps.indices) return@PlanStepReadRow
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
                        items = editedRows,
                        key = { _, row -> row.uid },
                    ) { idx, row ->
                        val rowUid = row.uid
                        Box(
                            modifier = Modifier
                                .animateItem()
                                .padding(horizontal = 12.dp),
                        ) {
                            PlanStepEditRow(
                                index = idx,
                                total = editedRows.size,
                                step = row.step,
                                onCycleStatus = {
                                    val next = editState.cycleStatus(rowUid)
                                    if (next !== editState) {
                                        haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                        editState = next
                                    }
                                },
                                onTitleChanged = { updatedTitle ->
                                    editState = editState.updateTitle(rowUid, updatedTitle)
                                },
                                onMoveUp = {
                                    val next = editState.moveUp(rowUid)
                                    if (next !== editState) {
                                        haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                        editState = next
                                    }
                                },
                                onMoveDown = {
                                    val next = editState.moveDown(rowUid)
                                    if (next !== editState) {
                                        haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                        editState = next
                                    }
                                },
                                onDelete = {
                                    val next = editState.delete(rowUid)
                                    if (next !== editState) {
                                        haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                                        editState = next
                                    }
                                },
                            )
                        }
                    }

                    // Clean inline add-step input row
                    item(key = "add-plan-step") {
                        Surface(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 12.dp, vertical = 2.dp),
                            shape = RoundedCornerShape(10.dp),
                            color = SkeinTheme.cardBg,
                            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                        ) {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = 8.dp, vertical = 6.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Surface(
                                    modifier = Modifier
                                        .weight(1f)
                                        .height(30.dp),
                                    shape = RoundedCornerShape(8.dp),
                                    color = colors.surfaceHover,
                                    border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                                ) {
                                    Box(
                                        modifier = Modifier
                                            .fillMaxSize()
                                            .padding(horizontal = 10.dp),
                                        contentAlignment = Alignment.CenterStart,
                                    ) {
                                        if (newStepTitle.isEmpty()) {
                                            Text(
                                                text = skeinString(SkeinStr.plan_add_step_placeholder),
                                                color = colors.textMuted,
                                                style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.5.sp),
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                        }
                                        BasicTextField(
                                            value = newStepTitle,
                                            onValueChange = { newStepTitle = it },
                                            singleLine = true,
                                            textStyle = MaterialTheme.typography.bodySmall.copy(
                                                fontSize = 12.5.sp,
                                                color = colors.text,
                                            ),
                                            cursorBrush = SolidColor(colors.activeControlTint),
                                            modifier = Modifier.fillMaxWidth(),
                                        )
                                    }
                                }
                                SkeinTonalCircleButton(
                                    icon = Icons.Outlined.Add,
                                    contentDescription = skeinString(SkeinStr.plan_add_step_btn),
                                    onClick = {
                                        editState = editState.addStep(newStepTitle)
                                        newStepTitle = ""
                                    },
                                    size = 28.dp,
                                    iconSize = 15.dp,
                                    containerColor = tokens.primaryBtnBg,
                                    contentColor = tokens.primaryBtnText,
                                )
                            }
                        }
                    }
                }
            }
        }

        if (isEditing) {
            Surface(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(topStart = 12.dp, topEnd = 12.dp),
                color = SkeinTheme.sheetBg,
                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .navigationBarsPadding()
                        .imePadding()
                        .padding(horizontal = 12.dp, vertical = 8.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    SkeinCompactSurface(
                        onClick = {
                            val steps = buildSanitizedSteps()
                            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                            actions.onUpdatePlan(sessionId, steps, false, "")
                            newStepTitle = ""
                            isEditing = false
                        },
                        shape = RoundedCornerShape(8.dp),
                        color = tokens.secondaryBtnBg,
                        contentColor = colors.text,
                        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                        pressedScale = 0.96f,
                        modifier = Modifier.weight(1f),
                    ) {
                        Box(
                            modifier = Modifier
                                .fillMaxWidth()
                                .defaultMinSize(minHeight = 44.dp)
                                .padding(horizontal = 12.dp, vertical = 6.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                text = skeinString(SkeinStr.common_save),
                                style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.sp),
                                fontWeight = FontWeight.SemiBold,
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                    SkeinCompactSurface(
                        onClick = {
                            val steps = buildSanitizedSteps()
                            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                            actions.onUpdatePlan(sessionId, steps, true, "")
                            newStepTitle = ""
                            isEditing = false
                        },
                        shape = RoundedCornerShape(8.dp),
                        color = tokens.primaryBtnBg,
                        contentColor = tokens.primaryBtnText,
                        pressedScale = 0.96f,
                        modifier = Modifier.weight(1.4f),
                    ) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .defaultMinSize(minHeight = 44.dp)
                                .padding(horizontal = 12.dp, vertical = 6.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.Center,
                        ) {
                            Icon(
                                imageVector = Icons.AutoMirrored.Outlined.Send,
                                contentDescription = null,
                                modifier = Modifier.size(14.dp),
                            )
                            Spacer(modifier = Modifier.width(5.dp))
                            Text(
                                text = skeinString(SkeinStr.plan_send_revised_btn),
                                style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.sp),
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

    SkeinSegmentedRow(
        shape = shape,
        onClick = onToggleStatus,
        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.Top,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            SkeinIconTile(
                icon = meta.icon,
                tint = animatedTint,
                size = 24.dp,
                iconSize = 14.dp,
                cornerRadius = 6.dp,
            )
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(3.dp),
            ) {
                Text(
                    text = "${index + 1}. ${step.title}",
                    color = if (step.status == ProtocolConstants.PLAN_SKIPPED) colors.textMuted else colors.text,
                    style = MaterialTheme.typography.bodyMedium.copy(
                        fontSize = 13.sp,
                        lineHeight = 18.sp,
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
    onCycleStatus: () -> Unit,
    onTitleChanged: (String) -> Unit,
    onMoveUp: () -> Unit,
    onMoveDown: () -> Unit,
    onDelete: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val meta = planStatusVisuals(step.status)
    val animatedTint by animateColorAsState(
        targetValue = meta.tint,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "plan-edit-tint",
    )

    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(10.dp),
        color = SkeinTheme.cardBg,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 10.dp, vertical = 8.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(5.dp),
            ) {
                Text(
                    text = "#${index + 1}",
                    color = colors.textMuted,
                    style = SkeinTypographyTokens.monoSmall.copy(fontSize = 11.sp),
                    fontWeight = FontWeight.SemiBold,
                )

                // Status cycle pill (pending -> in_progress -> done -> skipped -> pending)
                SkeinCompactSurface(
                    onClick = onCycleStatus,
                    shape = RoundedCornerShape(7.dp),
                    color = lerp(colors.surfaceInset, animatedTint, 0.14f),
                    contentColor = animatedTint,
                    pressedScale = 0.95f,
                ) {
                    Row(
                        modifier = Modifier
                            .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                            .padding(horizontal = 10.dp, vertical = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        Icon(
                            imageVector = meta.icon,
                            contentDescription = null,
                            modifier = Modifier.size(13.dp),
                        )
                        Text(
                            text = meta.label,
                            style = MaterialTheme.typography.labelSmall.copy(
                                fontSize = 11.5.sp,
                                lineHeight = 14.sp,
                            ),
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }

                Spacer(modifier = Modifier.weight(1f))

                SkeinTonalCircleButton(
                    icon = Icons.Outlined.ArrowUpward,
                    contentDescription = skeinString(SkeinStr.pty_key_up),
                    onClick = onMoveUp,
                    enabled = index > 0,
                    size = 26.dp,
                    iconSize = 13.dp,
                )
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.ArrowDownward,
                    contentDescription = skeinString(SkeinStr.pty_key_down),
                    onClick = onMoveDown,
                    enabled = index < total - 1,
                    size = 26.dp,
                    iconSize = 13.dp,
                )
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.Delete,
                    contentDescription = skeinString(SkeinStr.plan_delete_step_cd),
                    onClick = onDelete,
                    size = 26.dp,
                    iconSize = 13.dp,
                    containerColor = lerp(colors.surfaceInset, colors.badgeDeletion, 0.14f),
                    contentColor = colors.badgeDeletion,
                )
            }

            Surface(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(8.dp),
                color = colors.surfaceInset,
                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
            ) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 10.dp, vertical = 7.dp),
                ) {
                    if (step.title.isEmpty()) {
                        Text(
                            text = skeinString(SkeinStr.plan_add_step_placeholder),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.5.sp),
                        )
                    }
                    BasicTextField(
                        value = step.title,
                        onValueChange = onTitleChanged,
                        modifier = Modifier.fillMaxWidth(),
                        minLines = 1,
                        maxLines = 3,
                        textStyle = MaterialTheme.typography.bodyMedium.copy(
                            fontSize = 13.sp,
                            lineHeight = 18.sp,
                            color = colors.text,
                        ),
                        cursorBrush = SolidColor(colors.activeControlTint),
                    )
                }
            }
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
