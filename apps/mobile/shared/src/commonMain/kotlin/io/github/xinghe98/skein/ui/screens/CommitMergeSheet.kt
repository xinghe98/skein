package io.github.xinghe98.skein.ui.screens

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.ui.components.ZeronSegmentedGroup
import io.github.xinghe98.skein.ui.components.ZeronSegmentedRow
import io.github.xinghe98.skein.ui.components.ZeronSlidingPillBar
import io.github.xinghe98.skein.ui.components.ZeronTonalCircleButton
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.SpaceTight
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.zeronPressScale

internal const val MERGE_STRATEGY_SQUASH = "squash"
internal const val MERGE_STRATEGY_REBASE_FF = "rebase_ff"

internal enum class CommitValidationError {
    NONE,
    EMPTY,
    BARE_MERGE_TITLE,
}

internal fun validateLinearMergeMessage(
    strategy: String,
    commitMessage: String,
): CommitValidationError {
    if (!strategy.equals(MERGE_STRATEGY_SQUASH, ignoreCase = true)) {
        return CommitValidationError.NONE
    }
    val trimmed = commitMessage.trim()
    if (trimmed.isEmpty()) return CommitValidationError.EMPTY
    if (trimmed.startsWith("merge branch", ignoreCase = true)) {
        return CommitValidationError.BARE_MERGE_TITLE
    }
    return CommitValidationError.NONE
}

internal fun defaultSquashCommitMessage(
    projectName: String,
    sessionTitle: String,
): String {
    val scope = projectName
        .trim()
        .lowercase()
        .replace(Regex("[^a-z0-9._-]+"), "-")
        .trim('-')
        .ifEmpty { "workspace" }
    val summary = sessionTitle
        .trim()
        .lineSequence()
        .firstOrNull { it.isNotBlank() }
        ?.take(72)
        .orEmpty()
        .ifEmpty { "update changes" }
    return "feat($scope): $summary"
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun CommitMergeSheet(
    session: Session,
    projectName: String,
    sourceBranch: String,
    targetBranch: String,
    conflictFiles: List<String>,
    isSyncing: Boolean,
    onMerge: (strategy: String, commitMessage: String) -> Unit,
    onAskAgentToResolveConflicts: (List<String>) -> Unit,
    onClearConflicts: () -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    val resolvedSource = sourceBranch.ifBlank { "HEAD" }
    val resolvedTarget = targetBranch.ifBlank { "main" }

    var strategy by rememberSaveable(session.id) { mutableStateOf(MERGE_STRATEGY_SQUASH) }
    var commitMessage by rememberSaveable(session.id, projectName, session.title) {
        mutableStateOf(defaultSquashCommitMessage(projectName, session.title))
    }

    val validationError = validateLinearMergeMessage(strategy, commitMessage)
    val canConfirm = !isSyncing && validationError == CommitValidationError.NONE
    val strategyIndex = if (strategy == MERGE_STRATEGY_SQUASH) 0 else 1

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp),
        containerColor = SkeinTheme.zeronSheetBg,
        contentColor = colors.text,
        scrimColor = tokens.backdropScrim,
        dragHandle = { BottomSheetDefaults.DragHandle(color = colors.borderControl.copy(alpha = 0.7f)) },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 20.dp, vertical = 4.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            // Expressive Zeron header
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = skeinString(SkeinStr.commit_title, resolvedSource, resolvedTarget),
                        color = colors.text,
                        style = MaterialTheme.typography.headlineSmall,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Spacer(Modifier.height(2.dp))
                    Text(
                        text = "⎇ $resolvedSource → $resolvedTarget",
                        color = colors.textMuted,
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                ZeronTonalCircleButton(
                    icon = Icons.Outlined.Close,
                    contentDescription = skeinString(SkeinStr.common_close),
                    onClick = onDismiss,
                    size = 40.dp,
                    iconSize = 20.dp,
                    containerColor = MaterialTheme.colorScheme.surfaceContainerHighest,
                    contentColor = colors.text,
                )
            }

            // Zeron gliding spring pill switcher for Squash / Rebase-FF
            ZeronSlidingPillBar(
                labels = listOf(
                    skeinString(SkeinStr.commit_strategy_squash),
                    skeinString(SkeinStr.commit_strategy_rebase_ff),
                ),
                selectedIndex = strategyIndex,
                onSelect = { idx ->
                    strategy = if (idx == 0) MERGE_STRATEGY_SQUASH else MERGE_STRATEGY_REBASE_FF
                },
                height = 44.dp,
            )

            AnimatedVisibility(
                visible = strategy == MERGE_STRATEGY_SQUASH,
                enter = SkeinMotion.expandEnter(reducedMotion),
                exit = SkeinMotion.collapseExit(reducedMotion),
            ) {
                Column(verticalArrangement = Arrangement.spacedBy(SpaceTight)) {
                    Surface(
                        modifier = Modifier.fillMaxWidth(),
                        shape = RoundedCornerShape(20.dp),
                        color = MaterialTheme.colorScheme.surfaceContainerHighest,
                        border = if (validationError != CommitValidationError.NONE) {
                            BorderStroke(1.dp, tokens.statusFailed)
                        } else {
                            null
                        },
                    ) {
                        Box(
                            modifier = Modifier
                                .fillMaxWidth()
                                .heightIn(min = 54.dp)
                                .padding(horizontal = 16.dp, vertical = 12.dp),
                            contentAlignment = Alignment.CenterStart,
                        ) {
                            if (commitMessage.isEmpty()) {
                                Text(
                                    text = skeinString(SkeinStr.commit_message_placeholder),
                                    color = colors.textMuted,
                                    style = MaterialTheme.typography.bodyMedium,
                                )
                            }
                            BasicTextField(
                                value = commitMessage,
                                onValueChange = { commitMessage = it },
                                modifier = Modifier.fillMaxWidth(),
                                maxLines = 3,
                                textStyle = SkeinTypographyTokens.monoMedium.copy(color = colors.text),
                                cursorBrush = SolidColor(colors.accent),
                            )
                        }
                    }

                    when (validationError) {
                        CommitValidationError.EMPTY -> {
                            Text(
                                text = skeinString(SkeinStr.commit_validation_empty),
                                color = tokens.statusFailed,
                                style = MaterialTheme.typography.bodySmall,
                                modifier = Modifier.padding(horizontal = 4.dp),
                            )
                        }
                        CommitValidationError.BARE_MERGE_TITLE -> {
                            Text(
                                text = skeinString(SkeinStr.commit_validation_bare_merge),
                                color = tokens.statusFailed,
                                style = MaterialTheme.typography.bodySmall,
                                modifier = Modifier.padding(horizontal = 4.dp),
                            )
                        }
                        CommitValidationError.NONE -> Unit
                    }
                }
            }

            AnimatedVisibility(
                visible = conflictFiles.isNotEmpty(),
                enter = SkeinMotion.expandEnter(reducedMotion),
                exit = SkeinMotion.collapseExit(reducedMotion),
            ) {
                Surface(
                    modifier = Modifier.fillMaxWidth(),
                    shape = RoundedCornerShape(22.dp),
                    color = lerp(SkeinTheme.zeronCardBg, tokens.statusFailed, 0.12f),
                    border = BorderStroke(1.dp, tokens.statusFailed.copy(alpha = 0.55f)),
                ) {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(14.dp),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                        ) {
                            Icon(
                                imageVector = Icons.Outlined.WarningAmber,
                                contentDescription = null,
                                tint = tokens.statusFailed,
                                modifier = Modifier.size(18.dp),
                            )
                            Text(
                                text = skeinString(SkeinStr.merge_conflict_title, resolvedSource),
                                color = tokens.statusFailed,
                                style = MaterialTheme.typography.titleSmall,
                                fontWeight = FontWeight.SemiBold,
                            )
                        }

                        Text(
                            text = skeinString(SkeinStr.merge_conflict_files_label),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodySmall,
                        )

                        ZeronSegmentedGroup(
                            count = conflictFiles.size,
                            horizontalPadding = 0.dp,
                            outerRadius = 16.dp,
                            innerRadius = 6.dp,
                        ) { idx, shape ->
                            ZeronSegmentedRow(
                                shape = shape,
                                containerColor = MaterialTheme.colorScheme.surfaceContainerLowest,
                                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 9.dp),
                            ) {
                                Text(
                                    text = conflictFiles[idx],
                                    color = colors.text,
                                    style = SkeinTypographyTokens.monoSmall,
                                    maxLines = 2,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }

                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(Space2),
                        ) {
                            val askInteraction = remember { MutableInteractionSource() }
                            Button(
                                onClick = {
                                    onAskAgentToResolveConflicts(conflictFiles)
                                    onDismiss()
                                },
                                interactionSource = askInteraction,
                                modifier = Modifier
                                    .weight(1f)
                                    .defaultMinSize(minHeight = 44.dp)
                                    .zeronPressScale(askInteraction, pressedScale = 0.97f),
                                shape = CircleShape,
                                colors = skeinPrimaryButtonColors(
                                    containerColor = colors.accent,
                                    contentColor = colors.accentText,
                                ),
                            ) {
                                Text(
                                    text = skeinString(SkeinStr.merge_conflict_ask_agent),
                                    style = MaterialTheme.typography.labelLarge,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                            val dismissInteraction = remember { MutableInteractionSource() }
                            Surface(
                                onClick = onClearConflicts,
                                interactionSource = dismissInteraction,
                                modifier = Modifier
                                    .defaultMinSize(minHeight = 44.dp)
                                    .zeronPressScale(dismissInteraction, pressedScale = 0.96f),
                                shape = CircleShape,
                                color = MaterialTheme.colorScheme.surfaceContainerHighest,
                                contentColor = colors.text,
                            ) {
                                Box(
                                    modifier = Modifier.padding(horizontal = 16.dp, vertical = 10.dp),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Text(
                                        text = skeinString(SkeinStr.merge_conflict_dismiss),
                                        style = MaterialTheme.typography.labelLarge,
                                        maxLines = 1,
                                        softWrap = false,
                                    )
                                }
                            }
                        }
                    }
                }
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                val cancelInteraction = remember { MutableInteractionSource() }
                Surface(
                    onClick = onDismiss,
                    interactionSource = cancelInteraction,
                    modifier = Modifier
                        .weight(1f)
                        .defaultMinSize(minHeight = 48.dp)
                        .zeronPressScale(cancelInteraction, pressedScale = 0.97f),
                    shape = CircleShape,
                    color = MaterialTheme.colorScheme.surfaceContainerHighest,
                    contentColor = colors.text,
                ) {
                    Box(
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 12.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = skeinString(SkeinStr.common_cancel),
                            style = MaterialTheme.typography.labelLarge,
                        )
                    }
                }
                val confirmInteraction = remember { MutableInteractionSource() }
                Button(
                    onClick = { onMerge(strategy, commitMessage.trim()) },
                    enabled = canConfirm,
                    interactionSource = confirmInteraction,
                    modifier = Modifier
                        .weight(1f)
                        .defaultMinSize(minHeight = 48.dp)
                        .zeronPressScale(confirmInteraction, pressedScale = 0.97f),
                    shape = CircleShape,
                    contentPadding = PaddingValues(horizontal = Space3, vertical = Space2),
                    colors = skeinPrimaryButtonColors(
                        containerColor = colors.accent,
                        contentColor = colors.accentText,
                    ),
                ) {
                    Text(
                        text = skeinString(SkeinStr.commit_action_confirm),
                        style = MaterialTheme.typography.labelLarge,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        softWrap = false,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }

            Spacer(modifier = Modifier.height(6.dp))
        }
    }
}
