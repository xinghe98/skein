package io.github.xinghe98.skein.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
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
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.ui.components.skeinOutlinedButtonColors
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.theme.RadiusCard
import io.github.xinghe98.skein.ui.theme.RadiusComposer
import io.github.xinghe98.skein.ui.theme.RadiusLG
import io.github.xinghe98.skein.ui.theme.RadiusMD
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.Space4
import io.github.xinghe98.skein.ui.theme.SpaceTight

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
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    val resolvedSource = sourceBranch.ifBlank { "HEAD" }
    val resolvedTarget = targetBranch.ifBlank { "main" }

    var strategy by rememberSaveable(session.id) { mutableStateOf(MERGE_STRATEGY_SQUASH) }
    var commitMessage by rememberSaveable(session.id, projectName, session.title) {
        mutableStateOf(defaultSquashCommitMessage(projectName, session.title))
    }

    val validationError = validateLinearMergeMessage(strategy, commitMessage)
    val canConfirm = !isSyncing && validationError == CommitValidationError.NONE

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = RadiusComposer, topEnd = RadiusComposer),
        containerColor = tokens.popoverBg,
        contentColor = colors.text,
        scrimColor = tokens.backdropScrim,
        dragHandle = { BottomSheetDefaults.DragHandle(color = colors.borderControl) },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = Space4, vertical = Space2),
            verticalArrangement = Arrangement.spacedBy(Space3),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = skeinString(SkeinStr.commit_title, resolvedSource, resolvedTarget),
                    color = colors.text,
                    style = MaterialTheme.typography.titleMedium,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                IconButton(
                    onClick = onDismiss,
                    modifier = Modifier.size(40.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Close,
                        contentDescription = skeinString(SkeinStr.common_close),
                        tint = colors.textMuted,
                    )
                }
            }

            // Strategy segmented selector
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(Space2),
            ) {
                MergeStrategyRadioChip(
                    label = skeinString(SkeinStr.commit_strategy_squash),
                    selected = strategy == MERGE_STRATEGY_SQUASH,
                    onClick = { strategy = MERGE_STRATEGY_SQUASH },
                    modifier = Modifier.weight(1f),
                )
                MergeStrategyRadioChip(
                    label = skeinString(SkeinStr.commit_strategy_rebase_ff),
                    selected = strategy == MERGE_STRATEGY_REBASE_FF,
                    onClick = { strategy = MERGE_STRATEGY_REBASE_FF },
                    modifier = Modifier.weight(1f),
                )
            }

            if (strategy == MERGE_STRATEGY_SQUASH) {
                Column(verticalArrangement = Arrangement.spacedBy(SpaceTight)) {
                    Surface(
                        modifier = Modifier.fillMaxWidth(),
                        shape = RoundedCornerShape(RadiusLG),
                        color = colors.surfaceInset,
                        border = BorderStroke(
                            width = 1.dp,
                            color = if (validationError != CommitValidationError.NONE) {
                                tokens.statusFailed
                            } else {
                                colors.borderControl
                            },
                        ),
                    ) {
                        Box(
                            modifier = Modifier
                                .fillMaxWidth()
                                .heightIn(min = 48.dp)
                                .padding(horizontal = Space3, vertical = Space2),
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
                            )
                        }
                        CommitValidationError.BARE_MERGE_TITLE -> {
                            Text(
                                text = skeinString(SkeinStr.commit_validation_bare_merge),
                                color = tokens.statusFailed,
                                style = MaterialTheme.typography.bodySmall,
                            )
                        }
                        CommitValidationError.NONE -> Unit
                    }
                }
            }

            if (conflictFiles.isNotEmpty()) {
                Surface(
                    modifier = Modifier.fillMaxWidth(),
                    shape = RoundedCornerShape(RadiusCard),
                    color = lerp(tokens.cardBg, tokens.statusFailed, 0.10f),
                    border = BorderStroke(1.dp, tokens.statusFailed),
                ) {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(Space3),
                        verticalArrangement = Arrangement.spacedBy(Space2),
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

                        Column(verticalArrangement = Arrangement.spacedBy(Space1)) {
                            conflictFiles.forEach { filePath ->
                                Text(
                                    text = "• $filePath",
                                    color = colors.text,
                                    style = SkeinTypographyTokens.monoSmall,
                                )
                            }
                        }

                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(Space2),
                        ) {
                            Button(
                                onClick = {
                                    onAskAgentToResolveConflicts(conflictFiles)
                                    onDismiss()
                                },
                                modifier = Modifier
                                    .weight(1f)
                                    .defaultMinSize(minHeight = 44.dp),
                                shape = RoundedCornerShape(RadiusLG),
                                colors = skeinPrimaryButtonColors(
                                    containerColor = colors.accent,
                                    contentColor = colors.accentText,
                                ),
                            ) {
                                Text(
                                    text = skeinString(SkeinStr.merge_conflict_ask_agent),
                                    style = MaterialTheme.typography.labelMedium,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                            OutlinedButton(
                                onClick = onClearConflicts,
                                modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                                shape = RoundedCornerShape(RadiusLG),
                                border = BorderStroke(1.dp, colors.borderControl),
                                colors = skeinOutlinedButtonColors(contentColor = colors.text),
                            ) {
                                Text(
                                    text = skeinString(SkeinStr.merge_conflict_dismiss),
                                    style = MaterialTheme.typography.labelMedium,
                                    maxLines = 1,
                                    softWrap = false,
                                )
                            }
                        }
                    }
                }
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(Space2),
            ) {
                OutlinedButton(
                    onClick = onDismiss,
                    modifier = Modifier
                        .weight(1f)
                        .defaultMinSize(minHeight = 48.dp),
                    shape = RoundedCornerShape(RadiusLG),
                    border = BorderStroke(1.dp, colors.borderControl),
                    colors = skeinOutlinedButtonColors(contentColor = colors.text),
                ) {
                    Text(
                        text = skeinString(SkeinStr.common_cancel),
                        style = MaterialTheme.typography.labelMedium,
                    )
                }
                Button(
                    onClick = { onMerge(strategy, commitMessage.trim()) },
                    enabled = canConfirm,
                    modifier = Modifier
                        .weight(1f)
                        .defaultMinSize(minHeight = 48.dp),
                    shape = RoundedCornerShape(RadiusLG),
                    contentPadding = PaddingValues(horizontal = Space3, vertical = Space2),
                    colors = skeinPrimaryButtonColors(
                        containerColor = colors.accent,
                        contentColor = colors.accentText,
                    ),
                ) {
                    Text(
                        text = skeinString(SkeinStr.commit_action_confirm),
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        softWrap = false,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }

            Spacer(modifier = Modifier.height(Space1))
        }
    }
}

@Composable
private fun MergeStrategyRadioChip(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        modifier = modifier
            .defaultMinSize(minHeight = 44.dp)
            .clip(RoundedCornerShape(RadiusMD))
            .clickable(role = Role.RadioButton, onClick = onClick),
        shape = RoundedCornerShape(RadiusMD),
        color = if (selected) tokens.menuSelectedBg else Color.Transparent,
        border = BorderStroke(
            width = 1.dp,
            color = if (selected) tokens.activeBorder else tokens.hairlineBorder,
        ),
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = Space2, vertical = Space2),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = label,
                color = if (selected) colors.accent else colors.text,
                style = MaterialTheme.typography.labelMedium,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}
