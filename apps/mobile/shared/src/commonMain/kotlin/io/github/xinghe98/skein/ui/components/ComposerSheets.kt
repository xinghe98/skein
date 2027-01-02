package io.github.xinghe98.skein.ui.components

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.animateContentSize
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowRight
import androidx.compose.material.icons.filled.Star
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.AlternateEmail
import androidx.compose.material.icons.outlined.AttachFile
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ContentPaste
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.Forum
import androidx.compose.material.icons.outlined.GppGood
import androidx.compose.material.icons.outlined.GppMaybe
import androidx.compose.material.icons.outlined.Hub
import androidx.compose.material.icons.outlined.Image
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.outlined.StarBorder
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.SheetValue
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalHapticFeedback
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.UiMessageSpec
import io.github.xinghe98.skein.i18n.resolve
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.platformInteractiveSwipeBackEnabled
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.setProgress
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.platform.IsoTimeParser
import io.github.xinghe98.skein.protocol.BranchRef
import io.github.xinghe98.skein.protocol.HarnessInfo
import io.github.xinghe98.skein.protocol.HarnessRegistry
import io.github.xinghe98.skein.protocol.ModelInfo
import io.github.xinghe98.skein.protocol.ModelRoleRules
import io.github.xinghe98.skein.protocol.PeerPresence
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ResolvedModelRole
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SlashCommand
import io.github.xinghe98.skein.protocol.WorktreeInfo
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinSurfaceTokens
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.SpaceHair
import io.github.xinghe98.skein.ui.theme.SpaceTight
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.skeinPressScale

private const val TAB_STARRED = "starred"
private val WHERE_LIST_HEIGHT = 260.dp
private val MODEL_LIST_HEIGHT = 280.dp
private val EFFORT_SECTION_HEIGHT = 86.dp

internal fun <T> buildUniqueLazyKeys(
    items: List<T>,
    reservedKeys: Set<String> = emptySet(),
    baseKeySelector: (index: Int, item: T) -> String,
): List<String> {
    if (items.isEmpty()) return emptyList()
    val used = HashSet<String>(items.size + reservedKeys.size)
    used.addAll(reservedKeys)
    val dupCounts = HashMap<String, Int>()
    return items.mapIndexed { index, item ->
        val raw = baseKeySelector(index, item).trim().ifEmpty { "lazy-item-$index" }
        if (used.add(raw)) {
            raw
        } else {
            var nextDup = (dupCounts[raw] ?: 0) + 1
            var candidate = "$raw#dup$nextDup"
            while (!used.add(candidate)) {
                nextDup++
                candidate = "$raw#dup$nextDup"
            }
            dupCounts[raw] = nextDup
            candidate
        }
    }
}

// -----------------------------------------------------------------------------
// 0. Composer "+" Attachment & Upload Sheet
// -----------------------------------------------------------------------------

private data class AttachQuickAction(
    val icon: ImageVector,
    val titleKey: String,
    val hintKey: String,
    val onClick: () -> Unit,
)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ComposerAttachSheet(
    isDraftMode: Boolean,
    onUploadImage: () -> Unit,
    onUploadFile: () -> Unit,
    onPasteClipboard: () -> Unit,
    onInsertAtMention: () -> Unit,
    onInsertSlashCommand: () -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    val quickActions = buildList {
        add(
            AttachQuickAction(
                icon = Icons.Outlined.ContentPaste,
                titleKey = SkeinStr.composer_paste_clipboard,
                hintKey = SkeinStr.composer_paste_clipboard_hint,
                onClick = {
                    onDismiss()
                    onPasteClipboard()
                },
            ),
        )
        add(
            AttachQuickAction(
                icon = Icons.Outlined.AlternateEmail,
                titleKey = SkeinStr.composer_attach_file,
                hintKey = SkeinStr.composer_attach_file_hint,
                onClick = {
                    onDismiss()
                    onInsertAtMention()
                },
            ),
        )
        if (!isDraftMode) {
            add(
                AttachQuickAction(
                    icon = Icons.Outlined.Terminal,
                    titleKey = SkeinStr.composer_slash_commands,
                    hintKey = SkeinStr.composer_slash_commands_hint,
                    onClick = {
                        onDismiss()
                        onInsertSlashCommand()
                    },
                ),
            )
        }
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 16.dp, topEnd = 16.dp),
        containerColor = SkeinTheme.sheetBg,
        contentColor = colors.text,
        scrimColor = tokens.backdropScrim,
        dragHandle = { BottomSheetDefaults.DragHandle(color = colors.borderControl.copy(alpha = 0.7f)) },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .padding(horizontal = 16.dp, vertical = 4.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            // Sleek header
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = skeinString(SkeinStr.composer_attach_sheet_title),
                    color = colors.text,
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.SemiBold,
                    modifier = Modifier.weight(1f),
                )
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.Close,
                    contentDescription = skeinString(SkeinStr.common_close),
                    onClick = onDismiss,
                    size = 28.dp,
                    iconSize = 15.dp,
                )
            }

            // Primary 2-column horizontal upload card grid
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                ComposerAttachUploadCard(
                    icon = Icons.Outlined.Image,
                    title = skeinString(SkeinStr.composer_upload_image),
                    hint = skeinString(SkeinStr.composer_upload_image_hint),
                    onClick = {
                        onDismiss()
                        onUploadImage()
                    },
                    modifier = Modifier.weight(1f),
                )
                ComposerAttachUploadCard(
                    icon = Icons.Outlined.AttachFile,
                    title = skeinString(SkeinStr.composer_upload_file),
                    hint = skeinString(SkeinStr.composer_upload_file_hint),
                    onClick = {
                        onDismiss()
                        onUploadFile()
                    },
                    modifier = Modifier.weight(1f),
                )
            }

            // Compact inset-grouped quick actions
            SkeinSegmentedGroup(
                count = quickActions.size,
                horizontalPadding = 0.dp,
                outerRadius = 12.dp,
            ) { idx, shape ->
                val action = quickActions[idx]
                SkeinSegmentedRow(
                    shape = shape,
                    contentPadding = PaddingValues(horizontal = 14.dp, vertical = 10.dp),
                    onClick = action.onClick,
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        SkeinIconTile(
                            icon = action.icon,
                            tint = colors.textMuted,
                            size = 30.dp,
                            iconSize = 16.dp,
                            cornerRadius = 8.dp,
                        )
                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(1.dp),
                        ) {
                            Text(
                                text = skeinString(action.titleKey),
                                color = colors.text,
                                style = MaterialTheme.typography.titleSmall,
                                fontWeight = FontWeight.SemiBold,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                            Text(
                                text = skeinString(action.hintKey),
                                color = colors.textMuted,
                                style = MaterialTheme.typography.bodySmall,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
            }

            Spacer(modifier = Modifier.height(6.dp))
        }
    }
}

@Composable
private fun ComposerAttachUploadCard(
    icon: ImageVector,
    title: String,
    hint: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    SkeinCompactSurface(
        onClick = onClick,
        shape = RoundedCornerShape(12.dp),
        color = SkeinTheme.cardBg,
        contentColor = colors.text,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
        pressedScale = 0.97f,
        modifier = modifier.height(84.dp),
    ) {
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(horizontal = 12.dp, vertical = 10.dp),
            verticalArrangement = Arrangement.spacedBy(4.dp, Alignment.CenterVertically),
            horizontalAlignment = Alignment.Start,
        ) {
            Icon(
                imageVector = icon,
                contentDescription = null,
                tint = colors.activeControlTint,
                modifier = Modifier.size(22.dp),
            )
            Text(
                text = title,
                color = colors.text,
                style = MaterialTheme.typography.titleSmall.copy(
                    fontSize = 13.5.sp,
                    lineHeight = 17.sp,
                ),
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                text = hint,
                color = colors.textMuted,
                style = MaterialTheme.typography.bodySmall.copy(
                    fontSize = 11.sp,
                    lineHeight = 14.sp,
                ),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

// -----------------------------------------------------------------------------
// 1. Access & Plan Mode Sheet
// -----------------------------------------------------------------------------

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AccessAndPlanSheet(
    effectiveBaseMode: String,
    isPlanMode: Boolean,
    onSelectBaseMode: (String) -> Unit,
    onTogglePlanMode: () -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    val modeOptions = listOf(
        Triple(ProtocolConstants.ACCESS_ASK, SkeinStr.access_mode_ask to SkeinStr.access_mode_ask_hint, Icons.Outlined.GppGood),
        Triple(ProtocolConstants.ACCESS_AUTO_EDIT, SkeinStr.access_mode_auto_edit to SkeinStr.access_mode_auto_edit_hint, Icons.Outlined.Edit),
        Triple(ProtocolConstants.ACCESS_FULL_AUTO, SkeinStr.access_mode_full_auto to SkeinStr.access_mode_full_auto_hint, Icons.Outlined.GppMaybe),
    )

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 16.dp, topEnd = 16.dp),
        containerColor = SkeinTheme.sheetBg,
        contentColor = colors.text,
        scrimColor = tokens.backdropScrim,
        dragHandle = { BottomSheetDefaults.DragHandle(color = colors.borderControl.copy(alpha = 0.7f)) },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .padding(horizontal = 16.dp, vertical = 4.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            // Sheet header
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = skeinString(SkeinStr.access_sheet_title),
                    color = colors.text,
                    style = MaterialTheme.typography.titleLarge,
                    modifier = Modifier.weight(1f),
                )
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.Close,
                    contentDescription = skeinString(SkeinStr.common_close),
                    onClick = onDismiss,
                    size = 28.dp,
                    iconSize = 15.dp,
                )
            }

            // iOS inset-grouped Access options
            SkeinSegmentedGroup(
                count = modeOptions.size,
                horizontalPadding = 0.dp,
            ) { idx, shape ->
                val (mode, keys, icon) = modeOptions[idx]
                AccessModeRadioOption(
                    title = skeinString(keys.first),
                    hint = skeinString(keys.second),
                    icon = icon,
                    isSelected = effectiveBaseMode == mode,
                    shape = shape,
                    onClick = { onSelectBaseMode(mode) },
                )
            }

            // Orthogonal Plan Mode switch — NEVER auto-dismisses the sheet
            val planCardBg by animateColorAsState(
                targetValue = if (isPlanMode) {
                    tokens.insetSidebarSelectedBg
                } else {
                    SkeinTheme.cardBg
                },
                animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
                label = "plan-toggle-bg",
            )
            val planInteraction = remember { MutableInteractionSource() }
            Surface(
                modifier = Modifier
                    .fillMaxWidth()
                    .skeinPressScale(planInteraction, pressedScale = 0.994f)
                    .clip(RoundedCornerShape(12.dp))
                    .clickable(
                        interactionSource = planInteraction,
                        indication = null,
                        role = Role.Switch,
                    ) { onTogglePlanMode() },
                shape = RoundedCornerShape(12.dp),
                color = planCardBg,
                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .defaultMinSize(minHeight = 54.dp)
                        .padding(horizontal = 14.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(Space3),
                ) {
                    Column(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(SpaceHair),
                    ) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                        ) {
                            Text(
                                text = skeinString(SkeinStr.access_plan_mode),
                                color = colors.text,
                                style = MaterialTheme.typography.titleMedium,
                                fontWeight = FontWeight.SemiBold,
                            )
                            if (isPlanMode) {
                                SkeinPill(
                                    label = skeinString(SkeinStr.access_plan_short),
                                    accentColor = colors.activeControlTint,
                                )
                            }
                        }
                        Text(
                            text = skeinString(SkeinStr.access_plan_mode_hint),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodySmall,
                        )
                    }
                    SkeinSwitch(
                        checked = isPlanMode,
                        onCheckedChange = { onTogglePlanMode() },
                    )
                }
            }

            Spacer(modifier = Modifier.height(8.dp))
        }
    }
}

@Composable
private fun AccessModeRadioOption(
    title: String,
    hint: String,
    icon: ImageVector,
    isSelected: Boolean,
    shape: Shape,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val interaction = remember { MutableInteractionSource() }
    val pressed by interaction.collectIsPressedAsState()
    val bg by animateColorAsState(
        targetValue = when {
            isSelected -> tokens.insetSidebarSelectedBg
            pressed -> tokens.surfacePressed
            else -> SkeinTheme.cardBg
        },
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "access-row-bg",
    )
    val checkAlpha by animateFloatAsState(
        targetValue = if (isSelected) 1f else 0f,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "access-row-check",
    )
    Surface(
        modifier = Modifier
            .fillMaxWidth()
            .skeinPressScale(interaction, pressedScale = 0.995f)
            .clip(shape)
            .clickable(
                interactionSource = interaction,
                indication = null,
                role = Role.RadioButton,
                onClick = onClick,
            )
            .semantics {
                role = Role.RadioButton
                selected = isSelected
            },
        shape = shape,
        color = bg,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 54.dp)
                .padding(horizontal = 14.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            SkeinIconTile(
                icon = icon,
                tint = if (isSelected) colors.activeControlTint else colors.textMuted,
                size = 34.dp,
                iconSize = 17.dp,
                cornerRadius = 9.dp,
            )
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = title,
                    color = colors.text,
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = if (isSelected) FontWeight.SemiBold else FontWeight.Medium,
                )
                Text(
                    text = hint,
                    color = colors.textMuted,
                    style = MaterialTheme.typography.bodySmall,
                )
            }
            Icon(
                imageVector = Icons.Outlined.Check,
                contentDescription = null,
                tint = colors.activeControlTint,
                modifier = Modifier
                    .size(19.dp)
                    .alpha(checkAlpha),
            )
        }
    }
}

// -----------------------------------------------------------------------------
// 2. Where / Worktree Sheet
// -----------------------------------------------------------------------------

internal data class WhereWorktreeRowModel(
    val worktree: WorktreeInfo,
    val displayBranch: String,
    val secondaryLabel: String,
    val isCurrent: Boolean,
    val sharedSessionCount: Int,
)

internal const val DRAFT_SYNTHETIC_WORKTREE_ID = "wt-draft-new"

/**
 * Validates a user-entered Git branch / worktree name using the exact same rules as Desktop
 * (`apps/desktop/internal/gui/composer_where_popover.go:validateWorktreeBranchName`).
 *
 * Returns `(validBranch, null)` when valid, or `("", errorStringKey)` when invalid.
 */
internal fun validateWorktreeBranchName(raw: String): Pair<String, String?> {
    val trimmed = raw.trim()
    if (trimmed.isEmpty()) {
        return "" to SkeinStr.where_create_required_err
    }
    if (trimmed == "@" ||
        trimmed.startsWith("-") ||
        trimmed.startsWith("/") ||
        trimmed.endsWith("/") ||
        trimmed.startsWith(".") ||
        trimmed.endsWith(".") ||
        trimmed.endsWith(".lock") ||
        trimmed.contains("..") ||
        trimmed.contains("@{") ||
        trimmed.contains("//") ||
        trimmed.contains("/.") ||
        trimmed.contains(".lock/")
    ) {
        return "" to SkeinStr.where_create_invalid_name_err
    }
    for (ch in trimmed) {
        if (ch.isWhitespace() || ch.code < 0x20 || ch.code == 0x7f) {
            return "" to SkeinStr.where_create_invalid_name_err
        }
        when (ch) {
            '~', '^', ':', '?', '*', '[', '\\' -> return "" to SkeinStr.where_create_invalid_name_err
        }
    }
    return trimmed to null
}

internal fun orderWhereWorktrees(
    worktrees: List<WorktreeInfo>,
    currentWorktreeId: String,
    isDraftCreateWorktree: Boolean,
    sessionsInProject: List<Session>,
    draftWorktreeBranch: String = "",
): List<WhereWorktreeRowModel> {
    val seen = mutableSetOf<String>()
    val deduped = worktrees.filter { it.id.isNotBlank() && seen.add(it.id) }
    val activeSessions = sessionsInProject.filterNot { it.archived || it.ephemeral }
    val mainWtId = deduped.firstOrNull { it.isMain }?.id.orEmpty()
    val trimmedDraftBranch = draftWorktreeBranch.trim()
    val hasSyntheticDraft = isDraftCreateWorktree && trimmedDraftBranch.isNotEmpty()

    val resolvedCurrentId = when {
        hasSyntheticDraft -> ""
        currentWorktreeId.isNotBlank() -> currentWorktreeId
        !isDraftCreateWorktree && mainWtId.isNotBlank() -> mainWtId
        else -> ""
    }

    val rows = deduped.map { wt ->
        val displayBranch = wt.branch.trim().ifEmpty { wt.name.trim() }.ifEmpty { wt.id }
        val secondary = wt.name.trim().takeIf { it.isNotEmpty() && it != displayBranch } ?: wt.path
        val sharedCount = activeSessions.count { sess ->
            sess.worktreeId == wt.id || (wt.isMain && sess.worktreeId.isBlank())
        }
        WhereWorktreeRowModel(
            worktree = wt,
            displayBranch = displayBranch,
            secondaryLabel = secondary,
            isCurrent = resolvedCurrentId.isNotBlank() && wt.id == resolvedCurrentId,
            sharedSessionCount = sharedCount,
        )
    }

    val currentList = rows.filter { it.isCurrent }
    val mainList = rows.filter { !it.isCurrent && it.worktree.isMain }
    val restList = rows.filter { !it.isCurrent && !it.worktree.isMain }
    val ordered = currentList + mainList + restList
    return if (hasSyntheticDraft) {
        listOf(
            WhereWorktreeRowModel(
                worktree = WorktreeInfo(
                    id = DRAFT_SYNTHETIC_WORKTREE_ID,
                    name = trimmedDraftBranch,
                    branch = trimmedDraftBranch,
                    isMain = false,
                ),
                displayBranch = trimmedDraftBranch,
                secondaryLabel = "",
                isCurrent = true,
                sharedSessionCount = 0,
            ),
        ) + ordered
    } else {
        ordered
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun WhereWorktreeSheet(
    hostName: String,
    projectName: String,
    currentWorktreeId: String,
    isDraftCreateWorktree: Boolean,
    worktrees: List<WorktreeInfo>,
    branches: List<BranchRef>,
    sessionsInProject: List<Session>,
    onSelectWorktree: (WorktreeInfo) -> Unit,
    onCreateFromBranch: (branchName: String) -> Unit,
    onCreateIsolatedWorktree: (namedBranch: String) -> Unit,
    onRefresh: () -> Unit,
    onDismiss: () -> Unit,
    isGitProject: Boolean = true,
    draftWorktreeBranch: String = "",
    baseBranch: String = "main",
    isDraftMode: Boolean = false,
    isMovingWorktree: Boolean = false,
    isCreatingWorktree: Boolean = false,
    movingTargetBranch: String = "",
    moveError: UiMessageSpec? = null,
    moveCompletedSeq: Long = 0L,
    onDismissMoveError: () -> Unit = {},
) {
    if (!isGitProject) {
        LaunchedEffect(Unit) { onDismiss() }
        return
    }
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val currentMoving by rememberUpdatedState(isMovingWorktree)
    val sheetState = rememberModalBottomSheetState(
        skipPartiallyExpanded = true,
        confirmValueChange = { target -> !currentMoving || target != SheetValue.Hidden },
    )
    var searchQuery by remember { mutableStateOf("") }
    var branchesExpanded by remember { mutableStateOf(false) }
    var inCreateSubmenu by remember { mutableStateOf(false) }
    var createBranchDraft by remember { mutableStateOf("") }
    var localValidationErrKey by remember { mutableStateOf<String?>(null) }
    var pendingActionKey by remember { mutableStateOf("") }
    var lastHandledMoveSeq by remember { mutableStateOf(moveCompletedSeq) }

    LaunchedEffect(isMovingWorktree) {
        if (!isMovingWorktree) {
            pendingActionKey = ""
        }
    }

    LaunchedEffect(moveCompletedSeq, isMovingWorktree, moveError) {
        if (moveCompletedSeq > lastHandledMoveSeq) {
            lastHandledMoveSeq = moveCompletedSeq
            if (!isMovingWorktree && moveError == null) {
                onDismiss()
            }
        }
    }

    val orderedWorktrees = remember(
        worktrees,
        currentWorktreeId,
        isDraftCreateWorktree,
        sessionsInProject,
        draftWorktreeBranch,
    ) {
        orderWhereWorktrees(
            worktrees = worktrees,
            currentWorktreeId = currentWorktreeId,
            isDraftCreateWorktree = isDraftCreateWorktree,
            sessionsInProject = sessionsInProject,
            draftWorktreeBranch = draftWorktreeBranch,
        )
    }

    val checkedOutBranches = remember(orderedWorktrees) {
        orderedWorktrees.mapNotNull { it.worktree.branch.trim().takeIf { b -> b.isNotEmpty() } }.toSet()
    }
    val unCheckedOutBranches = remember(branches, checkedOutBranches, isGitProject) {
        if (!isGitProject) {
            emptyList()
        } else {
            branches.filter { br ->
                br.name.isNotBlank() && br.worktreeId.isBlank() && br.name.trim() !in checkedOutBranches
            }.distinctBy { it.name.trim() }
        }
    }

    val trimmedQuery = searchQuery.trim()
    val filteredWorktrees = remember(orderedWorktrees, trimmedQuery) {
        if (trimmedQuery.isEmpty()) orderedWorktrees
        else orderedWorktrees.filter { row ->
            row.displayBranch.contains(trimmedQuery, ignoreCase = true) ||
                row.secondaryLabel.contains(trimmedQuery, ignoreCase = true)
        }
    }
    val filteredBranches = remember(unCheckedOutBranches, trimmedQuery) {
        val base = if (trimmedQuery.isEmpty()) unCheckedOutBranches
        else unCheckedOutBranches.filter { it.name.contains(trimmedQuery, ignoreCase = true) }
        base.distinctBy { it.name }
    }
    val filteredWorktreeKeys = remember(filteredWorktrees) {
        buildUniqueLazyKeys(filteredWorktrees, reservedKeys = setOf("branches-header")) { idx, it ->
            "wt-${it.worktree.id.ifBlank { "idx-$idx" }}"
        }
    }
    val filteredBranchKeys = remember(filteredBranches, filteredWorktreeKeys) {
        buildUniqueLazyKeys(
            items = filteredBranches,
            reservedKeys = filteredWorktreeKeys.toSet() + "branches-header",
        ) { idx, it ->
            "br-${it.name.ifBlank { "idx-$idx" }}"
        }
    }
    val showBranchesList = trimmedQuery.isNotEmpty() || branchesExpanded
    val hasExactMatch = trimmedQuery.isNotEmpty() && (
        orderedWorktrees.any { it.displayBranch.equals(trimmedQuery, ignoreCase = true) } ||
            unCheckedOutBranches.any { it.name.equals(trimmedQuery, ignoreCase = true) }
        )

    val branchChevronRotation by animateFloatAsState(
        targetValue = if (showBranchesList) 180f else 0f,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "where-branch-chevron",
    )

    val submitCustomCreate: () -> Unit = {
        if (!isMovingWorktree) {
            val (valid, errKey) = validateWorktreeBranchName(createBranchDraft)
            if (errKey != null) {
                localValidationErrKey = errKey
            } else {
                localValidationErrKey = null
                onDismissMoveError()
                pendingActionKey = "create-custom"
                onCreateIsolatedWorktree(valid)
                if (isDraftMode) {
                    onDismiss()
                }
            }
        }
    }

    ModalBottomSheet(
        onDismissRequest = { if (!isMovingWorktree) onDismiss() },
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 16.dp, topEnd = 16.dp),
        containerColor = SkeinTheme.sheetBg,
        contentColor = colors.text,
        scrimColor = tokens.backdropScrim,
        dragHandle = { BottomSheetDefaults.DragHandle(color = colors.borderControl.copy(alpha = 0.7f)) },
    ) {
        AnimatedContent(
            targetState = inCreateSubmenu,
            transitionSpec = {
                SkeinMotion.tabSwitchTransition(
                    direction = if (targetState) 1 else -1,
                    reducedMotion = reducedMotion,
                )
            },
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .animateContentSize(animationSpec = SkeinMotion.intSizeSpatialSpec(reducedMotion)),
            label = "where-worktree-submenu",
        ) { showingCreateForm ->
            if (!showingCreateForm) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 16.dp, vertical = 4.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(start = 4.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Column(modifier = Modifier.weight(1f)) {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Text(
                                    text = skeinString(SkeinStr.where_sheet_title),
                                    color = colors.text,
                                    style = MaterialTheme.typography.titleLarge,
                                )
                                if (!isGitProject) {
                                    SkeinPill(
                                        label = skeinString(SkeinStr.workspace_kind_folder_badge),
                                        accentColor = colors.textMuted,
                                    )
                                }
                            }
                            val meta = listOf(hostName, projectName).filter { it.isNotBlank() }.joinToString(" · ")
                            if (meta.isNotEmpty()) {
                                Spacer(Modifier.height(2.dp))
                                Text(
                                    text = meta,
                                    color = colors.textMuted,
                                    style = MaterialTheme.typography.bodySmall,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }
                        SkeinTonalCircleButton(
                            icon = Icons.Outlined.Refresh,
                            contentDescription = skeinString(SkeinStr.common_refresh),
                            onClick = onRefresh,
                            enabled = !isMovingWorktree,
                            size = 28.dp,
                            iconSize = 15.dp,
                        )
                        SkeinTonalCircleButton(
                            icon = Icons.Outlined.Close,
                            contentDescription = skeinString(SkeinStr.common_close),
                            onClick = onDismiss,
                            enabled = !isMovingWorktree,
                            size = 28.dp,
                            iconSize = 15.dp,
                        )
                    }

                    WhereWorktreeInFlightBanner(
                        visible = isMovingWorktree,
                        isCreating = isCreatingWorktree,
                        targetBranch = movingTargetBranch,
                    )

                    WhereWorktreeInlineErrorBanner(
                        errorText = moveError?.resolve(),
                        onDismiss = onDismissMoveError,
                    )

                    SheetSearchBar(
                        query = searchQuery,
                        placeholder = skeinString(SkeinStr.where_branch_search),
                        onQueryChanged = { searchQuery = it },
                        enabled = !isMovingWorktree,
                    )

                    // Fixed-height 260dp list prevents sheet height bounce during search filtering
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(WHERE_LIST_HEIGHT),
                    ) {
                        if (filteredWorktrees.isEmpty() && (!showBranchesList || filteredBranches.isEmpty()) && unCheckedOutBranches.isEmpty()) {
                            Box(
                                modifier = Modifier.fillMaxSize(),
                                contentAlignment = Alignment.Center,
                            ) {
                                Text(
                                    text = skeinString(SkeinStr.where_branch_none),
                                    color = colors.textMuted,
                                    style = MaterialTheme.typography.bodyMedium,
                                )
                            }
                        } else {
                            LazyColumn(
                                modifier = Modifier.fillMaxSize(),
                                verticalArrangement = Arrangement.spacedBy(SkeinSegmentedGap),
                            ) {
                                itemsIndexed(filteredWorktrees, key = { idx, _ -> filteredWorktreeKeys[idx] }) { idx, row ->
                                    val rowKey = filteredWorktreeKeys[idx]
                                    WhereWorktreeItemRow(
                                        row = row,
                                        index = idx,
                                        count = filteredWorktrees.size,
                                        shape = skeinSegmentShape(
                                            index = idx,
                                            count = filteredWorktrees.size,
                                            outer = 12.dp,
                                            inner = 0.dp,
                                        ),
                                        enabled = !isMovingWorktree,
                                        isLoading = isMovingWorktree && pendingActionKey == rowKey,
                                        isGitProject = isGitProject,
                                        onClick = {
                                            if (!isMovingWorktree) {
                                                if (row.worktree.id == DRAFT_SYNTHETIC_WORKTREE_ID) {
                                                    onDismiss()
                                                } else {
                                                    onDismissMoveError()
                                                    pendingActionKey = rowKey
                                                    onSelectWorktree(row.worktree)
                                                    if (isDraftMode) {
                                                        onDismiss()
                                                    }
                                                }
                                            }
                                        },
                                    )
                                }

                                if (unCheckedOutBranches.isNotEmpty()) {
                                    item(key = "branches-header") {
                                        Row(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .padding(top = 10.dp, bottom = 4.dp)
                                                .defaultMinSize(minHeight = 36.dp)
                                                .clip(RoundedCornerShape(8.dp))
                                                .clickable(enabled = !isMovingWorktree, role = Role.Button) {
                                                    if (trimmedQuery.isEmpty()) {
                                                        branchesExpanded = !branchesExpanded
                                                    }
                                                }
                                                .padding(horizontal = 8.dp, vertical = Space1),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                                        ) {
                                            Text(
                                                text = skeinString(SkeinStr.where_branch_from_branch),
                                                color = colors.textMuted,
                                                style = MaterialTheme.typography.labelMedium,
                                                fontWeight = FontWeight.SemiBold,
                                                modifier = Modifier.weight(1f),
                                            )
                                            Text(
                                                text = "${filteredBranches.size}",
                                                color = colors.textMuted,
                                                style = MaterialTheme.typography.labelMedium,
                                            )
                                            if (trimmedQuery.isEmpty()) {
                                                Icon(
                                                    imageVector = Icons.Outlined.ExpandMore,
                                                    contentDescription = null,
                                                    tint = colors.textMuted,
                                                    modifier = Modifier
                                                        .size(17.dp)
                                                        .rotate(branchChevronRotation),
                                                )
                                            }
                                        }
                                    }

                                    if (showBranchesList) {
                                        itemsIndexed(filteredBranches, key = { idx, _ -> filteredBranchKeys[idx] }) { idx, br ->
                                            val brKey = filteredBranchKeys[idx]
                                            val isBranchLoading = isMovingWorktree && pendingActionKey == brKey
                                            val shape = skeinSegmentShape(
                                                index = idx,
                                                count = filteredBranches.size,
                                                outer = 12.dp,
                                                inner = 0.dp,
                                            )
                                            Box(
                                                modifier = Modifier
                                                    .alpha(if (isMovingWorktree && !isBranchLoading) 0.55f else 1f)
                                                    .skeinInsetGroupBorder(
                                                        index = idx,
                                                        count = filteredBranches.size,
                                                        outerRadius = 12.dp,
                                                        borderColor = tokens.hairlineBorder,
                                                    ),
                                            ) {
                                                SkeinSegmentedRow(
                                                    shape = shape,
                                                    contentPadding = PaddingValues(horizontal = 14.dp, vertical = 10.dp),
                                                    showBottomDivider = idx < filteredBranches.lastIndex,
                                                    onClick = if (isMovingWorktree) null else {
                                                        {
                                                            onDismissMoveError()
                                                            pendingActionKey = brKey
                                                            onCreateFromBranch(br.name)
                                                            if (isDraftMode) {
                                                                onDismiss()
                                                            }
                                                        }
                                                    },
                                                ) {
                                                    Row(
                                                        modifier = Modifier.fillMaxWidth(),
                                                        verticalAlignment = Alignment.CenterVertically,
                                                        horizontalArrangement = Arrangement.spacedBy(Space2),
                                                    ) {
                                                        Text(
                                                            text = "⎇ ${br.name}",
                                                            color = colors.text,
                                                            style = SkeinTypographyTokens.monoMedium,
                                                            maxLines = 1,
                                                            overflow = TextOverflow.Ellipsis,
                                                            modifier = Modifier.weight(1f),
                                                        )
                                                        if (isBranchLoading) {
                                                            CircularProgressIndicator(
                                                                modifier = Modifier.size(16.dp),
                                                                strokeWidth = 2.dp,
                                                                color = colors.activeControlTint,
                                                            )
                                                        } else {
                                                            if (br.isDefault) {
                                                                SkeinPill(
                                                                    label = skeinString(SkeinStr.where_branch_default),
                                                                    accentColor = colors.textMuted,
                                                                )
                                                            }
                                                            SkeinPill(
                                                                label = skeinString(SkeinStr.where_branch_new_tag),
                                                                accentColor = colors.activeControlTint,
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

                    // Fixed bottom create actions (Git workspaces only)
                    if (isGitProject) {
                        Column(
                            modifier = Modifier.fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            if (trimmedQuery.isNotEmpty() && !hasExactMatch) {
                                val namedInteraction = remember { MutableInteractionSource() }
                                val isNamedCreating = isMovingWorktree && pendingActionKey == "create-named"
                                Surface(
                                    onClick = {
                                        if (!isMovingWorktree) {
                                            val (valid, errKey) = validateWorktreeBranchName(trimmedQuery)
                                            if (errKey != null) {
                                                onDismissMoveError()
                                                createBranchDraft = trimmedQuery
                                                localValidationErrKey = errKey
                                                inCreateSubmenu = true
                                            } else {
                                                onDismissMoveError()
                                                pendingActionKey = "create-named"
                                                onCreateIsolatedWorktree(valid)
                                                if (isDraftMode) {
                                                    onDismiss()
                                                }
                                            }
                                        }
                                    },
                                    enabled = !isMovingWorktree,
                                    interactionSource = namedInteraction,
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .defaultMinSize(minHeight = 44.dp)
                                        .alpha(if (isMovingWorktree && !isNamedCreating) 0.55f else 1f)
                                        .skeinPressScale(namedInteraction, pressedScale = 0.985f),
                                    shape = RoundedCornerShape(10.dp),
                                    color = tokens.primaryBtnBg,
                                    contentColor = tokens.primaryBtnText,
                                ) {
                                    Row(
                                        modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.Center,
                                    ) {
                                        if (isNamedCreating) {
                                            CircularProgressIndicator(
                                                modifier = Modifier.size(14.dp),
                                                strokeWidth = 2.dp,
                                                color = tokens.primaryBtnText,
                                            )
                                            Spacer(modifier = Modifier.width(8.dp))
                                            Text(
                                                text = skeinString(SkeinStr.worktree_creating_btn),
                                                style = MaterialTheme.typography.labelLarge,
                                                fontWeight = FontWeight.SemiBold,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                        } else {
                                            Icon(
                                                imageVector = Icons.Outlined.Add,
                                                contentDescription = null,
                                                modifier = Modifier.size(16.dp),
                                            )
                                            Spacer(modifier = Modifier.width(6.dp))
                                            Text(
                                                text = skeinString(SkeinStr.where_create_named_worktree, trimmedQuery),
                                                style = MaterialTheme.typography.labelLarge,
                                                fontWeight = FontWeight.SemiBold,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                        }
                                    }
                                }
                            }

                            val autoInteraction = remember { MutableInteractionSource() }
                            Surface(
                                onClick = {
                                    if (!isMovingWorktree) {
                                        onDismissMoveError()
                                        createBranchDraft = ""
                                        localValidationErrKey = null
                                        inCreateSubmenu = true
                                    }
                                },
                                enabled = !isMovingWorktree,
                                interactionSource = autoInteraction,
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .defaultMinSize(minHeight = 44.dp)
                                    .alpha(if (isMovingWorktree) 0.55f else 1f)
                                    .skeinPressScale(autoInteraction, pressedScale = 0.985f),
                                shape = RoundedCornerShape(10.dp),
                                color = tokens.secondaryBtnBg,
                                contentColor = colors.text,
                            ) {
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .padding(horizontal = 14.dp, vertical = 10.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    Icon(
                                        imageVector = Icons.Outlined.Add,
                                        contentDescription = null,
                                        modifier = Modifier.size(16.dp),
                                    )
                                    Text(
                                        text = skeinString(SkeinStr.where_create_auto_worktree),
                                        style = MaterialTheme.typography.labelLarge,
                                        fontWeight = FontWeight.Medium,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                        modifier = Modifier.weight(1f),
                                    )
                                    Icon(
                                        imageVector = Icons.AutoMirrored.Outlined.KeyboardArrowRight,
                                        contentDescription = null,
                                        tint = colors.textMuted,
                                        modifier = Modifier.size(18.dp),
                                    )
                                }
                            }
                        }
                    }
                    Spacer(modifier = Modifier.height(6.dp))
                }
            } else {
                // Step 2: Custom Worktree Naming Form
                val focusRequester = remember { FocusRequester() }
                LaunchedEffect(Unit) {
                    runCatching { focusRequester.requestFocus() }
                }
                val resolvedErrorText = localValidationErrKey?.let { skeinString(it) } ?: moveError?.resolve()

                IosSwipeBackDismissBox(
                    enabled = platformInteractiveSwipeBackEnabled && !isMovingWorktree,
                    gestureKey = inCreateSubmenu,
                    showBackdropScrim = false,
                    modifier = Modifier.fillMaxWidth(),
                    onBack = {
                        if (!isMovingWorktree) {
                            inCreateSubmenu = false
                            localValidationErrKey = null
                            onDismissMoveError()
                        }
                    },
                ) {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 16.dp, vertical = 4.dp),
                        verticalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        val backInteraction = remember { MutableInteractionSource() }
                        Row(
                            modifier = Modifier
                                .defaultMinSize(minHeight = 36.dp)
                                .clip(RoundedCornerShape(8.dp))
                                .alpha(if (isMovingWorktree) 0.45f else 1f)
                                .clickable(
                                    enabled = !isMovingWorktree,
                                    interactionSource = backInteraction,
                                    indication = null,
                                    role = Role.Button,
                                ) {
                                    inCreateSubmenu = false
                                    localValidationErrKey = null
                                    onDismissMoveError()
                                }
                                .padding(horizontal = 4.dp, vertical = 6.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            Icon(
                                imageVector = Icons.AutoMirrored.Outlined.ArrowBack,
                                contentDescription = skeinString(SkeinStr.where_back),
                                tint = colors.activeControlTint,
                                modifier = Modifier.size(17.dp),
                            )
                            Text(
                                text = skeinString(SkeinStr.where_back),
                                color = colors.activeControlTint,
                                style = MaterialTheme.typography.labelLarge,
                                fontWeight = FontWeight.Medium,
                            )
                        }
                        Column(modifier = Modifier.weight(1f)) {
                            Text(
                                text = skeinString(SkeinStr.where_create_title),
                                color = colors.text,
                                style = MaterialTheme.typography.titleMedium,
                                fontWeight = FontWeight.SemiBold,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                            Text(
                                text = skeinString(SkeinStr.where_create_base_hint, baseBranch.ifBlank { "main" }),
                                color = colors.textMuted,
                                style = MaterialTheme.typography.bodySmall,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        SkeinTonalCircleButton(
                            icon = Icons.Outlined.Close,
                            contentDescription = skeinString(SkeinStr.common_close),
                            onClick = onDismiss,
                            enabled = !isMovingWorktree,
                            size = 28.dp,
                            iconSize = 15.dp,
                        )
                    }

                    // Single-line custom branch / worktree name field
                    Surface(
                        modifier = Modifier.fillMaxWidth(),
                        shape = RoundedCornerShape(10.dp),
                        color = tokens.sliderTrackBg,
                        border = BorderStroke(
                            width = 1.dp,
                            color = if (!resolvedErrorText.isNullOrBlank()) {
                                tokens.statusFailed.copy(alpha = 0.6f)
                            } else {
                                colors.borderControl
                            },
                        ),
                    ) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .defaultMinSize(minHeight = 46.dp)
                                .padding(start = 12.dp, end = 6.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Text(
                                text = "⎇",
                                color = colors.activeControlTint,
                                style = SkeinTypographyTokens.monoMedium,
                                fontWeight = FontWeight.SemiBold,
                            )
                            Box(
                                modifier = Modifier.weight(1f),
                                contentAlignment = Alignment.CenterStart,
                            ) {
                                if (createBranchDraft.isEmpty()) {
                                    Text(
                                        text = skeinString(SkeinStr.worktree_new_branch_placeholder),
                                        color = colors.textMuted,
                                        style = SkeinTypographyTokens.monoMedium,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                                BasicTextField(
                                    value = createBranchDraft,
                                    onValueChange = {
                                        createBranchDraft = it
                                        localValidationErrKey = null
                                        onDismissMoveError()
                                    },
                                    enabled = !isMovingWorktree,
                                    singleLine = true,
                                    textStyle = SkeinTypographyTokens.monoMedium.copy(color = colors.text),
                                    cursorBrush = SolidColor(colors.activeControlTint),
                                    keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
                                    keyboardActions = KeyboardActions(onDone = { submitCustomCreate() }),
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .focusRequester(focusRequester),
                                )
                            }
                            if (createBranchDraft.isNotEmpty() && !isMovingWorktree) {
                                IconButton(
                                    onClick = {
                                        createBranchDraft = ""
                                        localValidationErrKey = null
                                        onDismissMoveError()
                                    },
                                    modifier = Modifier.size(32.dp),
                                ) {
                                    Icon(
                                        imageVector = Icons.Outlined.Close,
                                        contentDescription = skeinString(SkeinStr.common_clear),
                                        tint = colors.textMuted,
                                        modifier = Modifier.size(15.dp),
                                    )
                                }
                            }
                        }
                    }

                    WhereWorktreeInFlightBanner(
                        visible = isMovingWorktree,
                        isCreating = isCreatingWorktree,
                        targetBranch = movingTargetBranch.ifBlank { createBranchDraft.trim() },
                    )

                    WhereWorktreeInlineErrorBanner(
                        errorText = resolvedErrorText,
                        onDismiss = {
                            localValidationErrKey = null
                            onDismissMoveError()
                        },
                    )

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        val cancelInteraction = remember { MutableInteractionSource() }
                        Surface(
                            onClick = {
                                if (!isMovingWorktree) {
                                    inCreateSubmenu = false
                                    localValidationErrKey = null
                                    onDismissMoveError()
                                }
                            },
                            enabled = !isMovingWorktree,
                            interactionSource = cancelInteraction,
                            modifier = Modifier
                                .weight(1f)
                                .defaultMinSize(minHeight = 44.dp)
                                .alpha(if (isMovingWorktree) 0.55f else 1f)
                                .skeinPressScale(cancelInteraction, pressedScale = 0.985f),
                            shape = RoundedCornerShape(10.dp),
                            color = tokens.secondaryBtnBg,
                            contentColor = colors.text,
                        ) {
                            Box(
                                modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                                contentAlignment = Alignment.Center,
                            ) {
                                Text(
                                    text = skeinString(SkeinStr.where_back),
                                    style = MaterialTheme.typography.labelLarge,
                                    fontWeight = FontWeight.Medium,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }

                        val submitInteraction = remember { MutableInteractionSource() }
                        Surface(
                            onClick = submitCustomCreate,
                            enabled = !isMovingWorktree,
                            interactionSource = submitInteraction,
                            modifier = Modifier
                                .weight(1.6f)
                                .defaultMinSize(minHeight = 44.dp)
                                .skeinPressScale(submitInteraction, pressedScale = 0.985f),
                            shape = RoundedCornerShape(10.dp),
                            color = tokens.primaryBtnBg,
                            contentColor = tokens.primaryBtnText,
                        ) {
                            Row(
                                modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.Center,
                            ) {
                                if (isMovingWorktree) {
                                    CircularProgressIndicator(
                                        modifier = Modifier.size(14.dp),
                                        strokeWidth = 2.dp,
                                        color = tokens.primaryBtnText,
                                    )
                                    Spacer(modifier = Modifier.width(8.dp))
                                    Text(
                                        text = skeinString(SkeinStr.worktree_creating_btn),
                                        style = MaterialTheme.typography.labelLarge,
                                        fontWeight = FontWeight.SemiBold,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                } else {
                                    Icon(
                                        imageVector = Icons.Outlined.Add,
                                        contentDescription = null,
                                        modifier = Modifier.size(16.dp),
                                    )
                                    Spacer(modifier = Modifier.width(6.dp))
                                    Text(
                                        text = skeinString(SkeinStr.worktree_new_create_btn),
                                        style = MaterialTheme.typography.labelLarge,
                                        fontWeight = FontWeight.SemiBold,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                            }
                        }
                    }

                    Spacer(modifier = Modifier.height(6.dp))
                    }
                }
            }
        }
    }
}

@Composable
private fun WhereWorktreeInFlightBanner(
    visible: Boolean,
    isCreating: Boolean,
    targetBranch: String,
) {
    val colors = SkeinTheme.colors
    val reducedMotion = rememberReducedMotion()
    val statusText = when {
        isCreating && targetBranch.isNotBlank() ->
            skeinString(SkeinStr.worktree_creating_named_status, targetBranch)
        isCreating ->
            skeinString(SkeinStr.worktree_creating_status)
        targetBranch.isNotBlank() ->
            skeinString(SkeinStr.worktree_moving_named_status, targetBranch)
        else ->
            skeinString(SkeinStr.worktree_moving_status)
    }

    AnimatedVisibility(
        visible = visible,
        enter = SkeinMotion.expandEnter(reducedMotion),
        exit = SkeinMotion.collapseExit(reducedMotion),
    ) {
        Surface(
            shape = RoundedCornerShape(12.dp),
            color = colors.activeControlTint.copy(alpha = 0.14f),
            border = BorderStroke(1.dp, colors.activeControlTint.copy(alpha = 0.28f)),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 12.dp, vertical = 9.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(14.dp),
                        strokeWidth = 2.dp,
                        color = colors.activeControlTint,
                    )
                    Text(
                        text = statusText,
                        color = colors.activeControlTint,
                        style = MaterialTheme.typography.bodySmall,
                        fontWeight = FontWeight.Medium,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                }
                LinearProgressIndicator(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(2.5.dp)
                        .clip(CircleShape),
                    color = colors.activeControlTint,
                    trackColor = colors.activeControlTint.copy(alpha = 0.18f),
                )
            }
        }
    }
}

@Composable
private fun WhereWorktreeInlineErrorBanner(
    errorText: String?,
    onDismiss: () -> Unit,
) {
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    AnimatedVisibility(
        visible = !errorText.isNullOrBlank(),
        enter = SkeinMotion.expandEnter(reducedMotion),
        exit = SkeinMotion.collapseExit(reducedMotion),
    ) {
        val text = errorText.orEmpty()
        if (text.isNotBlank()) {
            Surface(
                shape = RoundedCornerShape(12.dp),
                color = tokens.statusFailed.copy(alpha = 0.14f),
                border = BorderStroke(1.dp, tokens.statusFailed.copy(alpha = 0.35f)),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 12.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Text(
                        text = text,
                        color = tokens.statusFailed,
                        style = MaterialTheme.typography.bodySmall,
                        maxLines = 3,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    SkeinTonalCircleButton(
                        icon = Icons.Outlined.Close,
                        contentDescription = skeinString(SkeinStr.common_close),
                        onClick = onDismiss,
                        size = 26.dp,
                        iconSize = 14.dp,
                        containerColor = tokens.statusFailed.copy(alpha = 0.16f),
                        contentColor = tokens.statusFailed,
                    )
                }
            }
        }
    }
}

@Composable
private fun WhereWorktreeItemRow(
    row: WhereWorktreeRowModel,
    index: Int,
    count: Int,
    shape: Shape,
    onClick: () -> Unit,
    enabled: Boolean = true,
    isLoading: Boolean = false,
    isGitProject: Boolean = true,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val interaction = remember { MutableInteractionSource() }
    val pressed by interaction.collectIsPressedAsState()
    val bg by animateColorAsState(
        targetValue = when {
            row.isCurrent -> tokens.insetSidebarSelectedBg
            pressed && enabled -> tokens.surfacePressed
            else -> SkeinTheme.cardBg
        },
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "where-row-bg",
    )
    Surface(
        modifier = Modifier
            .fillMaxWidth()
            .alpha(if (!enabled && !isLoading) 0.55f else 1f)
            .skeinInsetGroupBorder(
                index = index,
                count = count,
                outerRadius = 12.dp,
                borderColor = tokens.hairlineBorder,
            )
            .skeinPressScale(interaction, pressedScale = 0.995f)
            .clip(shape)
            .clickable(
                enabled = enabled,
                interactionSource = interaction,
                indication = null,
                role = Role.Button,
                onClick = onClick,
            ),
        shape = shape,
        color = bg,
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = 48.dp)
                    .padding(horizontal = 14.dp, vertical = 10.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                ) {
                    Text(
                        text = if (isGitProject) "⎇ ${row.displayBranch}" else row.worktree.name.ifBlank { row.secondaryLabel },
                        color = colors.text,
                        style = SkeinTypographyTokens.monoMedium,
                        fontWeight = if (row.isCurrent) FontWeight.SemiBold else FontWeight.Medium,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    if (isLoading) {
                        CircularProgressIndicator(
                            modifier = Modifier.size(16.dp),
                            strokeWidth = 2.dp,
                            color = colors.activeControlTint,
                        )
                    } else if (row.isCurrent) {
                        SkeinPill(
                            label = skeinString(SkeinStr.where_branch_current),
                            accentColor = colors.activeControlTint,
                        )
                    } else if (isGitProject && row.worktree.isMain) {
                        SkeinPill(
                            label = skeinString(SkeinStr.where_branch_default),
                            accentColor = colors.textMuted,
                        )
                    } else if (isGitProject) {
                        SkeinPill(
                            label = skeinString(SkeinStr.where_branch_worktree),
                            accentColor = colors.textMuted,
                        )
                    }
                }

                if (row.secondaryLabel.isNotBlank() || (isGitProject && row.sharedSessionCount > 1)) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(Space2),
                    ) {
                        if (row.secondaryLabel.isNotBlank()) {
                            Text(
                                text = row.secondaryLabel,
                                color = colors.textMuted,
                                style = SkeinTypographyTokens.monoSmall,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f),
                            )
                        } else {
                            Spacer(modifier = Modifier.weight(1f))
                        }
                        if (isGitProject && row.sharedSessionCount > 1) {
                            Text(
                                text = "⚠ ${skeinString(SkeinStr.where_shared_worktree_warning, row.sharedSessionCount)}",
                                color = tokens.statusApproval,
                                style = SkeinTypographyTokens.monoSmall,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
            }
            if (index < count - 1) {
                HorizontalDivider(
                    thickness = 0.5.dp,
                    color = tokens.hairlineBorder,
                    modifier = Modifier.padding(start = 14.dp),
                )
            }
        }
    }
}

// -----------------------------------------------------------------------------
// 3. Unified Single-Stage Model, Effort & Harness Zero-Bounce Sheet
// -----------------------------------------------------------------------------

internal fun resolveEffectiveEffortLevel(
    requestedEffort: String,
    model: ModelInfo,
): String {
    if (model.efforts.isEmpty()) return ""
    val candidates = listOf(requestedEffort.trim(), model.reasoningEffort.trim()).filter { it.isNotEmpty() }
    for (cand in candidates) {
        model.efforts.firstOrNull { it.equals(cand, ignoreCase = true) }?.let { return it }
    }
    return model.efforts[model.efforts.size / 2]
}

internal enum class ModelSelectionOutcome {
    KEEP_OPEN,
    DISMISS_SHEET,
}

internal fun resolveModelSelectionOutcome(effortsCount: Int): ModelSelectionOutcome =
    if (effortsCount > 1) {
        ModelSelectionOutcome.KEEP_OPEN
    } else {
        ModelSelectionOutcome.DISMISS_SHEET
    }

internal fun effortLevelColor(level: String, tokens: SkeinSurfaceTokens): Color =
    when (level.trim().lowercase()) {
        "none", "off", "minimal", "low" -> tokens.effortLow
        "medium" -> tokens.effortMedium
        "high" -> tokens.effortHigh
        "xhigh", "max", "ultra" -> tokens.effortMax
        else -> tokens.effortMedium
    }

@Composable
internal fun localizedEffortLabel(level: String): String =
    when (level.trim().lowercase()) {
        "none" -> skeinString(SkeinStr.effort_none)
        "off" -> skeinString(SkeinStr.effort_off)
        "minimal" -> skeinString(SkeinStr.effort_minimal)
        "low" -> skeinString(SkeinStr.effort_low)
        "medium" -> skeinString(SkeinStr.effort_medium)
        "high" -> skeinString(SkeinStr.effort_high)
        "xhigh" -> skeinString(SkeinStr.effort_xhigh)
        "max" -> skeinString(SkeinStr.effort_max)
        "ultra" -> skeinString(SkeinStr.effort_ultra)
        else -> level.trim().replaceFirstChar { it.uppercase() }
    }

internal fun resolveEffortStopIndex(
    efforts: List<String>,
    selectedEffort: String,
): Int {
    if (efforts.isEmpty()) return 0
    val idx = efforts.indexOfFirst { it.equals(selectedEffort.trim(), ignoreCase = true) }
    return if (idx >= 0) idx else 0
}

internal fun resolveEffortSliderFraction(
    index: Int,
    stopCount: Int,
): Float {
    if (stopCount <= 1) return 0f
    return index.coerceIn(0, stopCount - 1).toFloat() / (stopCount - 1).toFloat()
}

internal fun resolveEffortSliderPointerFraction(
    pointerX: Float,
    totalWidth: Float,
    stopCount: Int,
): Float {
    if (stopCount <= 1 || totalWidth <= 0f) return 0f
    val halfCell = totalWidth / (stopCount * 2f)
    val trackWidth = (totalWidth - 2f * halfCell).coerceAtLeast(1f)
    return ((pointerX - halfCell) / trackWidth).coerceIn(0f, 1f)
}

internal fun resolveEffortSliderIndexForFraction(
    fraction: Float,
    stopCount: Int,
): Int {
    if (stopCount <= 1) return 0
    return kotlin.math.round(fraction.coerceIn(0f, 1f) * (stopCount - 1)).toInt().coerceIn(0, stopCount - 1)
}

internal fun resolveEffortSliderIndexForPointer(
    pointerX: Float,
    totalWidth: Float,
    stopCount: Int,
): Int = resolveEffortSliderIndexForFraction(
    fraction = resolveEffortSliderPointerFraction(pointerX, totalWidth, stopCount),
    stopCount = stopCount,
)

private data class ModelCatalogEntry(
    val harnessKind: String,
    val model: ModelInfo,
    val available: Boolean,
)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ModelEffortHarnessSheet(
    harnesses: List<HarnessInfo>,
    currentHarness: String,
    currentModelId: String,
    currentEffort: String,
    starredModels: Set<String>,
    onSelectModel: (harness: String, modelId: String, effort: String) -> Unit,
    onSelectEffort: (effort: String) -> Unit,
    onToggleStarredModel: (modelKey: String) -> Unit,
    onRefreshModels: (harness: String, force: Boolean) -> Unit,
    onDismiss: () -> Unit,
    hostId: String = "",
    hostName: String = "",
    isHostConnected: Boolean = true,
    isDraftMode: Boolean = false,
    isSwitchingModel: Boolean = false,
    switchError: UiMessageSpec? = null,
    switchCompletedSeq: Long = 0L,
    switchLastEffortsCount: Int = 0,
    onDismissSwitchError: () -> Unit = {},
    isRefreshingForHarness: (harness: String) -> Boolean = { false },
    refreshError: UiMessageSpec? = null,
    onDismissRefreshError: () -> Unit = {},
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    val catalog = remember(harnesses) {
        HarnessRegistry.effectiveStructuredHarnesses(harnesses)
    }

    val normalizedCurrent = HarnessRegistry.normalizeKind(currentHarness)
    val normalizedHarness = normalizedCurrent
        .takeIf { kind -> catalog.any { it.kind == kind } }
        ?: catalog.firstOrNull()?.kind
        ?: ProtocolConstants.HARNESS_CODEX
    val activeHarnessInfo = catalog.firstOrNull { it.kind == normalizedHarness } ?: catalog.first()
    val activeModel = remember(activeHarnessInfo, currentModelId) {
        activeHarnessInfo.models.firstOrNull {
            it.id == currentModelId || it.displayName.equals(currentModelId, ignoreCase = true)
        } ?: activeHarnessInfo.models.firstOrNull { it.default }
            ?: activeHarnessInfo.models.firstOrNull()
            ?: ModelInfo(
                id = currentModelId.ifBlank { normalizedHarness },
                displayName = currentModelId.ifBlank { harnessShortName(normalizedHarness, activeHarnessInfo) },
            )
    }
    val activeEfforts = activeModel.efforts
    val resolvedActiveEffort = resolveEffectiveEffortLevel(currentEffort, activeModel)

    var selectedTab by remember { mutableStateOf(normalizedHarness) }
    var lastHarnessTab by remember { mutableStateOf(normalizedHarness) }
    var searchQuery by remember { mutableStateOf("") }
    var lastHandledSwitchSeq by remember { mutableStateOf(switchCompletedSeq) }
    var pendingModelSelection by remember { mutableStateOf(false) }
    val autoRefreshedKeys = remember(hostId) { mutableSetOf<String>() }

    val focusSelectedHarnessTab: (String) -> Unit = { targetHarness ->
        selectedTab = targetHarness
        lastHarnessTab = targetHarness
        searchQuery = ""
    }

    val handleSelectModel: (targetHarness: String, model: ModelInfo, available: Boolean) -> Unit =
        { targetHarness, model, available ->
            val isAlreadyActive = targetHarness == normalizedHarness &&
                (model.id == currentModelId || (currentModelId.isBlank() && model.id == activeModel.id))
            if (!isSwitchingModel && (isAlreadyActive || available)) {
                onDismissSwitchError()
                when {
                    isDraftMode -> {
                        val nextEffort = resolveEffectiveEffortLevel(currentEffort, model)
                        onSelectModel(targetHarness, model.id, nextEffort)
                        when (resolveModelSelectionOutcome(model.efforts.size)) {
                            ModelSelectionOutcome.KEEP_OPEN -> focusSelectedHarnessTab(targetHarness)
                            ModelSelectionOutcome.DISMISS_SHEET -> onDismiss()
                        }
                    }
                    isAlreadyActive -> {
                        when (resolveModelSelectionOutcome(model.efforts.size)) {
                            ModelSelectionOutcome.KEEP_OPEN -> focusSelectedHarnessTab(targetHarness)
                            ModelSelectionOutcome.DISMISS_SHEET -> onDismiss()
                        }
                    }
                    else -> {
                        val nextEffort = resolveEffectiveEffortLevel(currentEffort, model)
                        pendingModelSelection = true
                        onSelectModel(targetHarness, model.id, nextEffort)
                    }
                }
            }
        }

    LaunchedEffect(switchCompletedSeq, isSwitchingModel, switchError) {
        if (switchCompletedSeq > lastHandledSwitchSeq) {
            lastHandledSwitchSeq = switchCompletedSeq
            if (pendingModelSelection) {
                pendingModelSelection = false
                when (resolveModelSelectionOutcome(switchLastEffortsCount)) {
                    ModelSelectionOutcome.KEEP_OPEN -> focusSelectedHarnessTab(normalizedHarness)
                    ModelSelectionOutcome.DISMISS_SHEET -> onDismiss()
                }
            }
        } else if (!isSwitchingModel && switchError != null) {
            pendingModelSelection = false
        }
    }

    val activeTargetHarness = if (selectedTab == TAB_STARRED) "" else selectedTab
    val isHeaderRefreshing = isRefreshingForHarness(activeTargetHarness) ||
        (activeTargetHarness.isNotEmpty() && catalog.firstOrNull { it.kind == activeTargetHarness }?.catalogStatus.equals("loading", ignoreCase = true))

    // Desktop parity (composer_model_picker.go:1157-1180): auto-fetch once per host+harness
    // when opening an available harness whose catalog has not been populated yet, or when host
    // harnesses are still empty after connecting.
    LaunchedEffect(hostId, isHostConnected, selectedTab, harnesses) {
        if (!isHostConnected || hostId.isBlank()) return@LaunchedEffect
        if (harnesses.isEmpty()) {
            val allKey = "$hostId:*"
            if (autoRefreshedKeys.add(allKey) && !isRefreshingForHarness("")) {
                onRefreshModels("", false)
            }
            return@LaunchedEffect
        }
        if (selectedTab != TAB_STARRED) {
            val tabInfo = catalog.firstOrNull { it.kind == selectedTab } ?: return@LaunchedEffect
            val tabStatus = tabInfo.catalogStatus.trim().lowercase()
            if (tabInfo.available && tabInfo.models.isEmpty() && tabStatus.isEmpty()) {
                val tabKey = "$hostId:${tabInfo.kind}"
                if (autoRefreshedKeys.add(tabKey) && !isRefreshingForHarness(tabInfo.kind)) {
                    onRefreshModels(tabInfo.kind, false)
                }
            }
        }
    }

    val subtitleText = remember(normalizedHarness, activeHarnessInfo, hostName) {
        listOf(
            harnessShortName(normalizedHarness, activeHarnessInfo),
            hostName.takeIf { it.isNotBlank() },
        ).filterNotNull().joinToString(" · ")
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 16.dp, topEnd = 16.dp),
        containerColor = SkeinTheme.sheetBg,
        contentColor = colors.text,
        scrimColor = tokens.backdropScrim,
        dragHandle = { BottomSheetDefaults.DragHandle(color = colors.borderControl.copy(alpha = 0.7f)) },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .animateContentSize(animationSpec = SkeinMotion.intSizeSpatialSpec(reducedMotion))
                .padding(horizontal = 16.dp, vertical = 4.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            // Sheet header
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = skeinString(SkeinStr.model_sheet_title),
                        color = colors.text,
                        style = MaterialTheme.typography.titleLarge,
                    )
                    Spacer(Modifier.height(2.dp))
                    Text(
                        text = subtitleText,
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodySmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                if (isHeaderRefreshing) {
                    Surface(
                        modifier = Modifier.size(28.dp),
                        shape = CircleShape,
                        color = tokens.secondaryBtnBg,
                    ) {
                        Box(contentAlignment = Alignment.Center) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(14.dp),
                                strokeWidth = 2.dp,
                                color = colors.activeControlTint,
                            )
                        }
                    }
                } else {
                    SkeinTonalCircleButton(
                        icon = Icons.Outlined.Refresh,
                        contentDescription = skeinString(SkeinStr.model_refresh_btn),
                        onClick = {
                            if (!isSwitchingModel) {
                                val targetHarness = if (selectedTab == TAB_STARRED) "" else selectedTab
                                autoRefreshedKeys.remove("$hostId:$targetHarness")
                                onRefreshModels(targetHarness, true)
                            }
                        },
                        enabled = !isSwitchingModel,
                        size = 28.dp,
                        iconSize = 15.dp,
                    )
                }
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.Close,
                    contentDescription = skeinString(SkeinStr.common_close),
                    onClick = onDismiss,
                    size = 28.dp,
                    iconSize = 15.dp,
                )
            }

            // Inline switching status indicator rendered INSIDE the ModalBottomSheet window.
            AnimatedVisibility(visible = isSwitchingModel) {
                Surface(
                    shape = RoundedCornerShape(12.dp),
                    color = colors.activeControlTint.copy(alpha = 0.14f),
                    border = BorderStroke(1.dp, colors.activeControlTint.copy(alpha = 0.28f)),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 12.dp, vertical = 8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        CircularProgressIndicator(
                            modifier = Modifier.size(14.dp),
                            strokeWidth = 2.dp,
                            color = colors.activeControlTint,
                        )
                        Text(
                            text = skeinString(SkeinStr.model_switching_status),
                            color = colors.activeControlTint,
                            style = MaterialTheme.typography.bodySmall,
                            fontWeight = FontWeight.Medium,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f),
                        )
                    }
                }
            }

            // Inline error banners rendered INSIDE the ModalBottomSheet window so RPC/network
            // failures are immediately visible instead of hidden behind the sheet scrim.
            ModelSheetInlineErrorBanner(
                error = switchError,
                onDismiss = onDismissSwitchError,
            )
            ModelSheetInlineErrorBanner(
                error = if (switchError == null) refreshError else null,
                onDismiss = onDismissRefreshError,
            )

            // Full Catalog with Icon-Only Brand SkeinSlidingPillBar Provider Switcher
            val harnessLabels = catalog.map { localizedHarnessShortLabel(it.kind, it) }
            val inUseHarnessIdx = catalog.indexOfFirst { it.kind == normalizedHarness }
            val currentHarnessIdx = catalog.indexOfFirst {
                it.kind == (if (selectedTab == TAB_STARRED) lastHarnessTab else selectedTab)
            }.coerceAtLeast(0)

            SkeinSlidingPillBar(
                labels = harnessLabels,
                selectedIndex = currentHarnessIdx,
                onSelect = { idx ->
                    if (!isSwitchingModel) {
                        val picked = catalog[idx].kind
                        lastHarnessTab = picked
                        selectedTab = picked
                    }
                },
                leadingIcons = catalog.map { hi ->
                    val isTabSelected = selectedTab == hi.kind
                    val isInUse = hi.kind == normalizedHarness
                    {
                        BrandLogo(
                            harnessKind = hi.kind,
                            harnessInfo = hi,
                            size = 15.dp,
                            alpha = if (isTabSelected || isInUse) 1f else 0.72f,
                        )
                    }
                },
                iconOnly = true,
                inUseIndex = inUseHarnessIdx,
                height = 28.dp,
                modifier = Modifier.alpha(
                    if (isSwitchingModel || selectedTab == TAB_STARRED) 0.55f else 1f,
                ),
            )

            // Search Bar + Starred toggle pill
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                SheetSearchBar(
                    query = searchQuery,
                    placeholder = skeinString(SkeinStr.model_search_placeholder),
                    onQueryChanged = { searchQuery = it },
                    modifier = Modifier.weight(1f),
                )
                SkeinActionPill(
                    label = skeinString(SkeinStr.model_tab_starred),
                    selected = selectedTab == TAB_STARRED,
                    enabled = !isSwitchingModel,
                    icon = if (selectedTab == TAB_STARRED) Icons.Filled.Star else Icons.Outlined.StarBorder,
                    onClick = {
                        if (!isSwitchingModel) {
                            selectedTab = if (selectedTab == TAB_STARRED) lastHarnessTab else TAB_STARRED
                        }
                    },
                )
            }

            val trimmedQ = searchQuery.trim()
            val tabOrder = remember(catalog) { listOf(TAB_STARRED) + catalog.map { it.kind } }

            // Fixed deterministic 280dp height catalog list prevents sheet height bounce
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(MODEL_LIST_HEIGHT),
            ) {
                AnimatedContent(
                    targetState = selectedTab,
                    transitionSpec = {
                        val fromIdx = tabOrder.indexOf(initialState)
                        val toIdx = tabOrder.indexOf(targetState)
                        SkeinMotion.tabSwitchTransition(
                            direction = toIdx - fromIdx,
                            reducedMotion = reducedMotion,
                        )
                    },
                    label = "model-catalog-tab",
                ) { activeTab ->
                    if (activeTab == TAB_STARRED) {
                        val starredEntries = remember(catalog, starredModels, trimmedQ) {
                            val seenKeys = HashSet<String>()
                            catalog.flatMap { hi ->
                                hi.models.filter { mod ->
                                    val compoundKey = "${hi.kind}:${mod.id}"
                                    (compoundKey in starredModels || mod.id in starredModels) &&
                                        matchesModelSearch(mod, hi.kind, trimmedQ) &&
                                        (mod.id.isBlank() || seenKeys.add(compoundKey))
                                }.map { mod -> ModelCatalogEntry(hi.kind, mod, hi.available) }
                            }
                        }
                        val starredEntryKeys = remember(starredEntries) {
                            buildUniqueLazyKeys(starredEntries) { idx, it ->
                                "star-${it.harnessKind}-${it.model.id.ifBlank { "idx-$idx" }}"
                            }
                        }
                        if (starredEntries.isEmpty()) {
                            Column(
                                modifier = Modifier.fillMaxSize(),
                                verticalArrangement = Arrangement.Center,
                                horizontalAlignment = Alignment.CenterHorizontally,
                            ) {
                                Text(
                                    text = skeinString(SkeinStr.model_no_starred),
                                    color = colors.text,
                                    style = MaterialTheme.typography.titleMedium,
                                )
                                Spacer(modifier = Modifier.height(Space1))
                                Text(
                                    text = skeinString(SkeinStr.model_no_starred_hint),
                                    color = colors.textMuted,
                                    style = MaterialTheme.typography.bodySmall,
                                )
                            }
                        } else {
                            LazyColumn(
                                modifier = Modifier.fillMaxSize(),
                                verticalArrangement = Arrangement.spacedBy(2.dp),
                            ) {
                                itemsIndexed(
                                    items = starredEntries,
                                    key = { idx, _ -> starredEntryKeys[idx] },
                                ) { _, entry ->
                                    val isInUse = entry.harnessKind == normalizedHarness &&
                                        (entry.model.id == currentModelId || (currentModelId.isBlank() && entry.model.id == activeModel.id))
                                    val rowEnabled = !isSwitchingModel && (isInUse || entry.available)
                                    val starKey = "${entry.harnessKind}:${entry.model.id}"
                                    ModelCatalogRow(
                                        harnessKind = entry.harnessKind,
                                        model = entry.model,
                                        showHarnessBadge = true,
                                        isInUse = isInUse,
                                        isStarred = true,
                                        enabled = rowEnabled,
                                        starEnabled = !isSwitchingModel,
                                        onToggleStar = { onToggleStarredModel(starKey) },
                                        onSelect = {
                                            handleSelectModel(entry.harnessKind, entry.model, entry.available)
                                        },
                                    )
                                }
                            }
                        }
                    } else {
                        val viewingHarness = catalog.firstOrNull { it.kind == activeTab }
                        if (viewingHarness != null) {
                            val status = viewingHarness.catalogStatus.trim().lowercase()
                            val isTabRefreshing = isRefreshingForHarness(viewingHarness.kind)
                            val filteredModels = remember(viewingHarness, trimmedQ) {
                                val seenIds = HashSet<String>()
                                viewingHarness.models.filter { mod ->
                                    matchesModelSearch(mod, viewingHarness.kind, trimmedQ) &&
                                        (mod.id.isBlank() || seenIds.add(mod.id))
                                }
                            }
                            val filteredModelKeys = remember(viewingHarness.kind, filteredModels) {
                                buildUniqueLazyKeys(filteredModels) { idx, it ->
                                    "${viewingHarness.kind}-${it.id.ifBlank { "idx-$idx" }}"
                                }
                            }
                            val hasStaleWarning = status == "error" &&
                                viewingHarness.catalogError.isNotBlank() &&
                                filteredModels.isNotEmpty()
                            when {
                                (isTabRefreshing || status == "loading") && filteredModels.isEmpty() && trimmedQ.isEmpty() -> {
                                    Column(
                                        modifier = Modifier.fillMaxSize(),
                                        verticalArrangement = Arrangement.Center,
                                        horizontalAlignment = Alignment.CenterHorizontally,
                                    ) {
                                        LinearProgressIndicator(
                                            modifier = Modifier
                                                .fillMaxWidth(0.55f)
                                                .height(4.dp)
                                                .clip(CircleShape),
                                            color = colors.activeControlTint,
                                            trackColor = tokens.hairlineBorder,
                                        )
                                        Spacer(modifier = Modifier.height(Space2))
                                        Text(
                                            text = skeinString(SkeinStr.common_loading),
                                            color = colors.textMuted,
                                            style = MaterialTheme.typography.bodySmall,
                                        )
                                    }
                                }
                                status == "auth_required" && filteredModels.isEmpty() && trimmedQ.isEmpty() -> {
                                    CatalogStatusPlaceholder(
                                        message = skeinString(SkeinStr.model_auth_required),
                                        detail = viewingHarness.catalogError,
                                        accentColor = tokens.statusApproval,
                                        enabled = !isSwitchingModel,
                                        onRefresh = { onRefreshModels(viewingHarness.kind, true) },
                                    )
                                }
                                status == "error" && filteredModels.isEmpty() && trimmedQ.isEmpty() -> {
                                    CatalogStatusPlaceholder(
                                        message = skeinString(SkeinStr.model_load_error),
                                        detail = viewingHarness.catalogError,
                                        accentColor = tokens.statusFailed,
                                        enabled = !isSwitchingModel,
                                        onRefresh = { onRefreshModels(viewingHarness.kind, true) },
                                    )
                                }
                                !viewingHarness.available && filteredModels.isEmpty() && trimmedQ.isEmpty() -> {
                                    CatalogStatusPlaceholder(
                                        message = skeinString(
                                            SkeinStr.model_agent_unavailable,
                                            localizedHarnessShortLabel(viewingHarness.kind, viewingHarness),
                                        ),
                                        detail = viewingHarness.catalogError,
                                        accentColor = colors.textMuted,
                                        enabled = !isSwitchingModel,
                                        onRefresh = { onRefreshModels(viewingHarness.kind, true) },
                                    )
                                }
                                filteredModels.isEmpty() && trimmedQ.isEmpty() -> {
                                    CatalogStatusPlaceholder(
                                        message = skeinString(SkeinStr.model_no_models),
                                        detail = viewingHarness.catalogError,
                                        accentColor = colors.textMuted,
                                        enabled = !isSwitchingModel,
                                        onRefresh = { onRefreshModels(viewingHarness.kind, true) },
                                    )
                                }
                                filteredModels.isEmpty() -> {
                                    Box(
                                        modifier = Modifier.fillMaxSize(),
                                        contentAlignment = Alignment.Center,
                                    ) {
                                        Text(
                                            text = skeinString(SkeinStr.model_no_models),
                                            color = colors.textMuted,
                                            style = MaterialTheme.typography.bodyMedium,
                                        )
                                    }
                                }
                                else -> {
                                    Column(
                                        modifier = Modifier.fillMaxSize(),
                                        verticalArrangement = Arrangement.spacedBy(6.dp),
                                    ) {
                                        if (isTabRefreshing || status == "loading") {
                                            LinearProgressIndicator(
                                                modifier = Modifier
                                                    .fillMaxWidth()
                                                    .height(3.dp)
                                                    .clip(CircleShape),
                                                color = colors.activeControlTint,
                                                trackColor = tokens.hairlineBorder,
                                            )
                                        }
                                        if (hasStaleWarning) {
                                            Surface(
                                                shape = RoundedCornerShape(10.dp),
                                                color = tokens.statusApproval.copy(alpha = 0.12f),
                                                modifier = Modifier.fillMaxWidth(),
                                            ) {
                                                Text(
                                                    text = "⚠ ${viewingHarness.catalogError}",
                                                    color = tokens.statusApproval,
                                                    style = MaterialTheme.typography.labelSmall,
                                                    maxLines = 2,
                                                    overflow = TextOverflow.Ellipsis,
                                                    modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
                                                )
                                            }
                                        }
                                        LazyColumn(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .weight(1f),
                                            verticalArrangement = Arrangement.spacedBy(2.dp),
                                        ) {
                                            itemsIndexed(
                                                items = filteredModels,
                                                key = { idx, _ -> filteredModelKeys[idx] },
                                            ) { _, model ->
                                                val starKey = "${viewingHarness.kind}:${model.id}"
                                                val isStarred = starKey in starredModels || model.id in starredModels
                                                val isInUse = viewingHarness.kind == normalizedHarness &&
                                                    (model.id == currentModelId || (currentModelId.isBlank() && model.id == activeModel.id))
                                                val rowEnabled = !isSwitchingModel && (isInUse || viewingHarness.available)
                                                ModelCatalogRow(
                                                    harnessKind = viewingHarness.kind,
                                                    model = model,
                                                    showHarnessBadge = false,
                                                    isInUse = isInUse,
                                                    isStarred = isStarred,
                                                    enabled = rowEnabled,
                                                    starEnabled = !isSwitchingModel,
                                                    onToggleStar = { onToggleStarredModel(starKey) },
                                                    onSelect = {
                                                        handleSelectModel(viewingHarness.kind, model, viewingHarness.available)
                                                    },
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

            // Fixed 86dp Effort slot: active slider or equal-height placeholder (zero jump across tabs!)
            val showActiveEffort = (selectedTab == normalizedHarness || selectedTab == TAB_STARRED) &&
                activeEfforts.size > 1
            if (showActiveEffort) {
                EffortSliderSection(
                    efforts = activeEfforts,
                    selectedEffort = resolvedActiveEffort,
                    enabled = !isSwitchingModel,
                    onSelectEffort = { effort ->
                        pendingModelSelection = false
                        onSelectEffort(effort)
                    },
                )
            } else {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(EFFORT_SECTION_HEIGHT),
                    contentAlignment = Alignment.CenterStart,
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                    ) {
                        BrandLogo(
                            brand = resolveModelBrand(
                                modelId = activeModel.id,
                                displayName = activeModel.displayName,
                                provider = activeModel.provider,
                                harness = normalizedHarness,
                            ),
                            size = 14.dp,
                        )
                        Text(
                            text = activeModel.displayName.ifBlank { activeModel.id },
                            color = colors.textMuted,
                            style = SkeinTypographyTokens.monoSmall,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
            }
            Spacer(modifier = Modifier.height(6.dp))
        }
    }
}

@Composable
private fun ModelSheetInlineErrorBanner(
    error: UiMessageSpec?,
    onDismiss: () -> Unit,
) {
    val tokens = SkeinTheme.tokens
    AnimatedVisibility(visible = error != null) {
        val errText = error?.resolve().orEmpty()
        if (errText.isNotBlank()) {
            Surface(
                shape = RoundedCornerShape(14.dp),
                color = tokens.statusFailed.copy(alpha = 0.14f),
                border = BorderStroke(1.dp, tokens.statusFailed.copy(alpha = 0.35f)),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 12.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Text(
                        text = errText,
                        color = tokens.statusFailed,
                        style = MaterialTheme.typography.bodySmall,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    SkeinTonalCircleButton(
                        icon = Icons.Outlined.Close,
                        contentDescription = skeinString(SkeinStr.common_close),
                        onClick = onDismiss,
                        size = 26.dp,
                        iconSize = 14.dp,
                        containerColor = tokens.statusFailed.copy(alpha = 0.16f),
                        contentColor = tokens.statusFailed,
                    )
                }
            }
        }
    }
}

/**
 * iOS catalog ModelRow (`RoundedCornerShape(10.dp)`, subtle selection plate,
 * `skeinPressScale(0.994f)`, and animated check alpha).
 */
@Composable
private fun ModelCatalogRow(
    harnessKind: String,
    model: ModelInfo,
    showHarnessBadge: Boolean,
    isInUse: Boolean,
    isStarred: Boolean,
    enabled: Boolean = true,
    starEnabled: Boolean = true,
    onToggleStar: () -> Unit,
    onSelect: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val interaction = remember { MutableInteractionSource() }
    val pressed by interaction.collectIsPressedAsState()
    val plate by animateColorAsState(
        targetValue = when {
            isInUse -> tokens.insetSidebarSelectedBg
            pressed && enabled -> tokens.surfacePressed
            else -> Color.Transparent
        },
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "model-row-plate",
    )
    val checkAlpha by animateFloatAsState(
        targetValue = if (isInUse) 1f else 0f,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "model-row-check",
    )

    Surface(
        onClick = onSelect,
        enabled = enabled,
        interactionSource = interaction,
        shape = RoundedCornerShape(10.dp),
        color = plate,
        modifier = Modifier
            .fillMaxWidth()
            .skeinPressScale(interaction, pressedScale = 0.994f)
            .semantics {
                role = Role.RadioButton
                selected = isInUse
            },
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 54.dp)
                .padding(start = 4.dp, end = 14.dp, top = 8.dp, bottom = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            IconButton(
                onClick = onToggleStar,
                enabled = starEnabled,
                modifier = Modifier.size(40.dp),
            ) {
                Icon(
                    imageVector = if (isStarred) Icons.Filled.Star else Icons.Outlined.StarBorder,
                    contentDescription = skeinString(
                        if (isStarred) SkeinStr.model_unstar_cd else SkeinStr.model_star_cd,
                    ),
                    tint = if (isStarred) colors.badgeWarning else colors.textMuted,
                    modifier = Modifier.size(18.dp),
                )
            }
            BrandLogo(
                brand = resolveModelBrand(
                    modelId = model.id,
                    displayName = model.displayName,
                    provider = model.provider,
                    harness = harnessKind,
                ),
                size = 16.dp,
                alpha = if (enabled) 1f else 0.45f,
            )
            Spacer(modifier = Modifier.width(Space1))
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = model.displayName.ifBlank { model.id },
                    color = if (enabled) colors.text else colors.textMuted,
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = if (isInUse) FontWeight.SemiBold else FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                val sub = listOfNotNull(
                    harnessShortName(harnessKind).takeIf { showHarnessBadge },
                    model.provider.takeIf { it.isNotBlank() },
                    model.id.takeIf { it.isNotBlank() && it != model.displayName },
                ).joinToString(" · ")
                if (sub.isNotEmpty()) {
                    Text(
                        text = sub,
                        color = colors.textMuted,
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            Spacer(modifier = Modifier.width(6.dp))
            Icon(
                imageVector = Icons.Outlined.Check,
                contentDescription = null,
                tint = colors.activeControlTint,
                modifier = Modifier
                    .size(19.dp)
                    .alpha(checkAlpha),
            )
        }
    }
}

@Composable
private fun CatalogStatusPlaceholder(
    message: String,
    detail: String,
    accentColor: Color,
    enabled: Boolean = true,
    onRefresh: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val refreshInteraction = remember { MutableInteractionSource() }
    Column(
        modifier = Modifier
            .fillMaxSize()
            .padding(Space3),
        verticalArrangement = Arrangement.Center,
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Text(
            text = message,
            color = accentColor,
            style = MaterialTheme.typography.titleMedium,
        )
        if (detail.isNotBlank()) {
            Spacer(modifier = Modifier.height(Space1))
            Text(
                text = detail,
                color = colors.textMuted,
                style = MaterialTheme.typography.bodySmall,
                maxLines = 3,
                overflow = TextOverflow.Ellipsis,
            )
        }
        Spacer(modifier = Modifier.height(Space2))
        Surface(
            onClick = onRefresh,
            enabled = enabled,
            interactionSource = refreshInteraction,
            modifier = Modifier
                .defaultMinSize(minHeight = 38.dp)
                .alpha(if (enabled) 1f else 0.55f)
                .skeinPressScale(refreshInteraction, pressedScale = 0.97f),
            shape = RoundedCornerShape(9.dp),
            color = SkeinTheme.tokens.secondaryBtnBg,
            contentColor = colors.text,
        ) {
            Box(
                modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
                contentAlignment = Alignment.Center,
            ) {
                Text(
                    text = skeinString(SkeinStr.model_refresh_btn),
                    style = MaterialTheme.typography.labelLarge,
                )
            }
        }
    }
}

@Composable
private fun EffortSliderSection(
    efforts: List<String>,
    selectedEffort: String,
    onSelectEffort: (String) -> Unit,
    enabled: Boolean = true,
) {
    if (efforts.size <= 1) {
        Spacer(modifier = Modifier.height(EFFORT_SECTION_HEIGHT))
        return
    }

    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val sheetBg = SkeinTheme.sheetBg
    val reducedMotion = rememberReducedMotion()
    val haptics = LocalHapticFeedback.current

    val selectedIndex = resolveEffortStopIndex(efforts, selectedEffort)
    val selectedFraction = resolveEffortSliderFraction(selectedIndex, efforts.size)

    var isDragging by remember(efforts) { mutableStateOf(false) }
    var dragFraction by remember(efforts) { mutableStateOf(selectedFraction) }
    var lastHapticIndex by remember(efforts) { mutableStateOf(selectedIndex) }

    LaunchedEffect(enabled) {
        if (!enabled) {
            isDragging = false
        }
    }

    val currentEfforts by rememberUpdatedState(efforts)
    val currentSelectedEffort by rememberUpdatedState(selectedEffort)
    val currentEnabled by rememberUpdatedState(enabled)
    val currentOnSelectEffort by rememberUpdatedState(onSelectEffort)

    val activeIndex = if (isDragging) {
        resolveEffortSliderIndexForFraction(dragFraction, efforts.size)
    } else {
        selectedIndex
    }
    val displayedEffort = efforts[activeIndex]
    val reasoningLabel = skeinString(SkeinStr.model_reasoning_label)
    val displayedLabel = localizedEffortLabel(displayedEffort)

    val activeColor by animateColorAsState(
        targetValue = effortLevelColor(displayedEffort, tokens),
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "effort-slider-color",
    )
    val animatedFraction by animateFloatAsState(
        targetValue = if (isDragging) dragFraction else selectedFraction,
        animationSpec = SkeinMotion.fastSpatialSpring(reducedMotion),
        label = "effort-slider-fraction",
    )
    val visualFraction = if (isDragging) dragFraction else animatedFraction
    val thumbRadiusDp by animateFloatAsState(
        targetValue = if (isDragging) 10.5f else 9f,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "effort-slider-thumb-radius",
    )
    val haloAlpha by animateFloatAsState(
        targetValue = if (isDragging) 0.20f else 0f,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "effort-slider-halo-alpha",
    )

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .height(EFFORT_SECTION_HEIGHT)
            .alpha(if (enabled) 1f else 0.55f),
        verticalArrangement = Arrangement.SpaceBetween,
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Text(
                text = reasoningLabel,
                color = colors.textMuted,
                style = MaterialTheme.typography.labelLarge,
            )
            SkeinPill(
                label = displayedLabel,
                accentColor = activeColor,
                monospace = true,
            )
        }

        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(36.dp)
                .semantics(mergeDescendants = true) {
                    contentDescription = reasoningLabel
                    stateDescription = displayedLabel
                    progressBarRangeInfo = ProgressBarRangeInfo(
                        current = activeIndex.toFloat(),
                        range = 0f..(efforts.size - 1).toFloat(),
                        steps = (efforts.size - 2).coerceAtLeast(0),
                    )
                    if (enabled) {
                        setProgress { target ->
                            val nextIdx = kotlin.math.round(target).toInt().coerceIn(0, efforts.lastIndex)
                            val nextEffort = efforts[nextIdx]
                            if (!nextEffort.equals(selectedEffort, ignoreCase = true)) {
                                haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                onSelectEffort(nextEffort)
                            }
                            true
                        }
                    }
                }
                .pointerInput(efforts.size, enabled) {
                    if (!enabled) return@pointerInput
                    detectTapGestures { offset ->
                        val nextIdx = resolveEffortSliderIndexForPointer(
                            pointerX = offset.x,
                            totalWidth = size.width.toFloat(),
                            stopCount = currentEfforts.size,
                        )
                        val nextEffort = currentEfforts.getOrNull(nextIdx) ?: return@detectTapGestures
                        if (!nextEffort.equals(currentSelectedEffort, ignoreCase = true)) {
                            haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                            currentOnSelectEffort(nextEffort)
                        }
                    }
                }
                .pointerInput(efforts.size, enabled) {
                    if (!enabled) return@pointerInput
                    detectHorizontalDragGestures(
                        onDragStart = { startOffset ->
                            if (!currentEnabled) return@detectHorizontalDragGestures
                            val baseIdx = resolveEffortStopIndex(currentEfforts, currentSelectedEffort)
                            isDragging = true
                            val frac = resolveEffortSliderPointerFraction(
                                pointerX = startOffset.x,
                                totalWidth = size.width.toFloat(),
                                stopCount = currentEfforts.size,
                            )
                            dragFraction = frac
                            val idx = resolveEffortSliderIndexForFraction(frac, currentEfforts.size)
                            lastHapticIndex = idx
                            if (idx != baseIdx) {
                                haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                            }
                        },
                        onHorizontalDrag = { change, _ ->
                            if (!currentEnabled) return@detectHorizontalDragGestures
                            change.consume()
                            val frac = resolveEffortSliderPointerFraction(
                                pointerX = change.position.x,
                                totalWidth = size.width.toFloat(),
                                stopCount = currentEfforts.size,
                            )
                            dragFraction = frac
                            val idx = resolveEffortSliderIndexForFraction(frac, currentEfforts.size)
                            if (idx != lastHapticIndex) {
                                lastHapticIndex = idx
                                haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                            }
                        },
                        onDragEnd = {
                            val snappedIdx = resolveEffortSliderIndexForFraction(dragFraction, currentEfforts.size)
                            isDragging = false
                            val nextEffort = currentEfforts.getOrNull(snappedIdx) ?: return@detectHorizontalDragGestures
                            if (!nextEffort.equals(currentSelectedEffort, ignoreCase = true)) {
                                currentOnSelectEffort(nextEffort)
                            }
                        },
                        onDragCancel = {
                            isDragging = false
                        },
                    )
                },
        ) {
            Canvas(modifier = Modifier.fillMaxSize()) {
                if (size.width <= 0f || size.height <= 0f) return@Canvas
                val stopCount = efforts.size
                val halfCell = size.width / (stopCount * 2f)
                val trackStart = halfCell
                val trackWidth = (size.width - 2f * halfCell).coerceAtLeast(1f)
                val centerY = size.height / 2f
                val trackHeight = 5.dp.toPx()
                val trackTop = centerY - trackHeight / 2f
                val trackRadius = CornerRadius(trackHeight / 2f, trackHeight / 2f)

                drawRoundRect(
                    color = tokens.sliderTrackBg,
                    topLeft = Offset(trackStart, trackTop),
                    size = Size(trackWidth, trackHeight),
                    cornerRadius = trackRadius,
                )

                val thumbX = trackStart + trackWidth * visualFraction.coerceIn(0f, 1f)
                val activeFillWidth = (thumbX - trackStart).coerceAtLeast(0f)
                if (activeFillWidth > 0f) {
                    drawRoundRect(
                        color = activeColor,
                        topLeft = Offset(trackStart, trackTop),
                        size = Size(activeFillWidth, trackHeight),
                        cornerRadius = trackRadius,
                    )
                }

                val notchRadius = 2.dp.toPx()
                val passedNotchColor = sheetBg.copy(alpha = 0.85f)
                val upcomingNotchColor = colors.textMuted.copy(alpha = 0.40f)
                for (i in 0 until stopCount) {
                    val nx = trackStart + trackWidth * resolveEffortSliderFraction(i, stopCount)
                    drawCircle(
                        color = if (nx <= thumbX) passedNotchColor else upcomingNotchColor,
                        radius = notchRadius,
                        center = Offset(nx, centerY),
                    )
                }

                val thumbCenter = Offset(thumbX, centerY)
                if (haloAlpha > 0.005f) {
                    drawCircle(
                        color = activeColor.copy(alpha = haloAlpha),
                        radius = (thumbRadiusDp + 5f).dp.toPx(),
                        center = thumbCenter,
                    )
                }
                drawCircle(
                    color = activeColor,
                    radius = thumbRadiusDp.dp.toPx(),
                    center = thumbCenter,
                )
                drawCircle(
                    color = sheetBg,
                    radius = 3.5.dp.toPx(),
                    center = thumbCenter,
                )
            }
        }

        Row(
            modifier = Modifier
                .fillMaxWidth()
                .height(24.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            efforts.forEachIndexed { idx, level ->
                val isSelected = idx == activeIndex
                val labelColor by animateColorAsState(
                    targetValue = if (isSelected) activeColor else colors.textMuted,
                    animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
                    label = "effort-stop-label",
                )
                val stopInteraction = remember(level) { MutableInteractionSource() }
                Box(
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxHeight()
                        .clip(RoundedCornerShape(6.dp))
                        .clickable(
                            enabled = enabled,
                            interactionSource = stopInteraction,
                            indication = null,
                            role = Role.Button,
                        ) {
                            if (!level.equals(selectedEffort, ignoreCase = true)) {
                                haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                onSelectEffort(level)
                            }
                        },
                    contentAlignment = Alignment.Center,
                ) {
                    Text(
                        text = localizedEffortLabel(level),
                        color = labelColor,
                        style = SkeinTypographyTokens.monoSmall,
                        fontWeight = if (isSelected) FontWeight.SemiBold else FontWeight.Medium,
                        maxLines = 1,
                        softWrap = false,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }
    }
}

private fun matchesModelSearch(model: ModelInfo, harnessKind: String, query: String): Boolean {
    if (query.isEmpty()) return true
    return model.displayName.contains(query, ignoreCase = true) ||
        model.id.contains(query, ignoreCase = true) ||
        model.provider.contains(query, ignoreCase = true) ||
        harnessKind.contains(query, ignoreCase = true)
}

@Composable
internal fun SheetSearchBar(
    query: String,
    placeholder: String,
    onQueryChanged: (String) -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        modifier = modifier
            .fillMaxWidth()
            .alpha(if (enabled) 1f else 0.6f),
        shape = RoundedCornerShape(10.dp),
        color = tokens.sliderTrackBg,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 34.dp)
                .padding(start = 12.dp, end = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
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
                        text = placeholder,
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodyMedium,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                BasicTextField(
                    value = query,
                    onValueChange = onQueryChanged,
                    enabled = enabled,
                    singleLine = true,
                    textStyle = MaterialTheme.typography.bodyMedium.copy(color = colors.text),
                    cursorBrush = SolidColor(colors.activeControlTint),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            if (query.isNotEmpty() && enabled) {
                IconButton(
                    onClick = { onQueryChanged("") },
                    modifier = Modifier.size(30.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Close,
                        contentDescription = skeinString(SkeinStr.common_clear),
                        tint = colors.textMuted,
                        modifier = Modifier.size(15.dp),
                    )
                }
            }
        }
    }
}

// -----------------------------------------------------------------------------
// 4. Composer @file & /cmd Autocomplete Tray
// -----------------------------------------------------------------------------

enum class AutocompleteKind {
    NONE,
    FILES,
    COMMANDS,
}

data class AutocompleteTrigger(
    val kind: AutocompleteKind,
    val query: String,
    val tokenStart: Int,
    val tokenEnd: Int,
)

private fun isAtMentionTriggerChar(ch: Char): Boolean = ch == '@' || ch == '＠'

/**
 * Reports whether [ch] at [index] is a transparent IME syllable separator that should not
 * terminate an in-progress `@` autocomplete query (for example iOS Simplified Chinese Pinyin's
 * U+2006 six-per-em space inside marked text such as `@de\u2006si\u2006gn`, zero-width join/space
 * markers, or third-party Pinyin apostrophes inside an active IME [composition] range).
 */
private fun isImeSyllableSeparator(ch: Char, index: Int, composition: TextRange?): Boolean =
    when (ch) {
        '\u2006', '\u200B', '\uFEFF' -> true
        '\'', '\u2009', '\u202F' ->
            composition != null &&
                !composition.collapsed &&
                index in composition.min until composition.max
        else -> false
    }

/**
 * Resolves the effective autocomplete caret offset from a [TextFieldValue]: uses the caret
 * position for collapsed selections, and also honors IME marked-text selections where
 * [TextFieldValue.selection] spans the active [TextFieldValue.composition] range.
 */
internal fun resolveAutocompleteCursor(value: TextFieldValue): Int = when {
    value.selection.collapsed -> value.selection.end
    value.composition != null &&
        !value.composition!!.collapsed &&
        value.selection.min == value.composition!!.min &&
        value.selection.max == value.composition!!.max -> value.selection.max
    else -> 0
}

fun detectAutocompleteTrigger(
    text: String,
    cursor: Int = text.length,
    composition: TextRange? = null,
): AutocompleteTrigger {
    if (text.isEmpty()) return AutocompleteTrigger(AutocompleteKind.NONE, "", 0, 0)
    val safeCursor = cursor.coerceIn(0, text.length)
    if (safeCursor == 0) return AutocompleteTrigger(AutocompleteKind.NONE, "", 0, 0)
    if (safeCursor < text.length && !isRoleMentionSuffixBoundary(text[safeCursor])) {
        return AutocompleteTrigger(AutocompleteKind.NONE, "", 0, 0)
    }
    val beforeCursor = text.substring(0, safeCursor)
    // Line-start slash command: `/query` with no whitespace before caret
    if (beforeCursor.startsWith("/") && !beforeCursor.any { it.isWhitespace() }) {
        return AutocompleteTrigger(
            kind = AutocompleteKind.COMMANDS,
            query = beforeCursor.drop(1),
            tokenStart = 0,
            tokenEnd = safeCursor,
        )
    }
    // Restrict unquoted/quoted token scans to the current line before the caret.
    val lineBreak = maxOf(beforeCursor.lastIndexOf('\n'), beforeCursor.lastIndexOf('\r'))
    val lineStart = lineBreak + 1

    // Quoted `@"file with spaces` mention trigger (unclosed quote on current line before caret)
    val linePrefix = beforeCursor.substring(lineStart)
    val quotedRel = maxOf(linePrefix.lastIndexOf("@\""), linePrefix.lastIndexOf("＠\""))
    if (quotedRel >= 0) {
        val quotedStart = lineStart + quotedRel
        val boundaryOk = quotedStart == 0 || isBracketMentionPrefixBoundary(beforeCursor[quotedStart - 1])
        val afterOpenQuote = beforeCursor.substring(quotedStart + 2)
        if (boundaryOk && !afterOpenQuote.contains('"') && !afterOpenQuote.contains('\n') && !afterOpenQuote.contains('\r')) {
            return AutocompleteTrigger(
                kind = AutocompleteKind.FILES,
                query = afterOpenQuote,
                tokenStart = quotedStart,
                tokenEnd = safeCursor,
            )
        }
    }

    // Trailing unquoted `@query` (or fullwidth `＠query`) before caret: CJK characters and
    // iOS/CJK IME syllable separators (e.g. U+2006 in Apple Pinyin) belong to the active query
    // and are stripped from `query` while preserving raw `[tokenStart, tokenEnd)` bounds.
    var idx = safeCursor - 1
    while (idx >= lineStart) {
        val ch = beforeCursor[idx]
        if (isImeSyllableSeparator(ch, idx, composition)) {
            idx--
            continue
        }
        if (isFileMentionStopChar(ch)) break
        if (isAtMentionTriggerChar(ch)) {
            val boundaryOk = idx == 0 || isMentionPrefixBoundary(beforeCursor[idx - 1])
            if (boundaryOk) {
                val queryBuilder = StringBuilder(safeCursor - idx - 1)
                for (pos in (idx + 1) until safeCursor) {
                    val qCh = beforeCursor[pos]
                    if (!isImeSyllableSeparator(qCh, pos, composition)) {
                        queryBuilder.append(qCh)
                    }
                }
                return AutocompleteTrigger(
                    kind = AutocompleteKind.FILES,
                    query = queryBuilder.toString(),
                    tokenStart = idx,
                    tokenEnd = safeCursor,
                )
            }
            break
        }
        idx--
    }
    return AutocompleteTrigger(AutocompleteKind.NONE, "", 0, 0)
}

/**
 * Formats a workspace file path as an `@` mention token, automatically wrapping paths
 * containing whitespace in `@"..."` quotes for office document names like `Q3 Budget 2026.xlsx`.
 */
fun formatFileMentionToken(path: String): String {
    val trimmed = path.trim()
    if (trimmed.isEmpty()) return ""
    return if (trimmed.any { it.isWhitespace() }) {
        "@\"${trimmed.replace("\"", "")}\""
    } else {
        "@$trimmed"
    }
}

/**
 * Extracts all `@path` and `@"path with spaces.xlsx"` file mentions from composer text,
 * honoring CJK prefixes and punctuation boundaries while skipping `@[...]` session mentions.
 */
fun extractFileMentions(text: String): List<String> {
    if (text.isEmpty() || !text.contains('@')) return emptyList()
    val results = LinkedHashSet<String>()
    var pos = 0
    while (pos < text.length) {
        val atIdx = text.indexOf('@', startIndex = pos)
        if (atIdx < 0 || atIdx + 1 >= text.length) break
        val next = text[atIdx + 1]
        if (next == '[') {
            val closeIdx = text.indexOf(']', startIndex = atIdx + 2)
            if (closeIdx >= 0 && !text.substring(atIdx + 2, closeIdx).any { it == '\r' || it == '\n' }) {
                pos = closeIdx + 1
                continue
            }
            pos = atIdx + 2
            continue
        }
        if (next == '"') {
            if (atIdx > 0 && !isBracketMentionPrefixBoundary(text[atIdx - 1])) {
                pos = atIdx + 2
                continue
            }
            val closeIdx = text.indexOf('"', startIndex = atIdx + 2)
            if (closeIdx < 0) break
            val inner = text.substring(atIdx + 2, closeIdx)
            if (!inner.any { it == '\r' || it == '\n' }) {
                val cleaned = inner.trim()
                if (cleaned.isNotEmpty()) {
                    results += cleaned
                }
            }
            pos = closeIdx + 1
            continue
        }
        if (atIdx > 0 && !isMentionPrefixBoundary(text[atIdx - 1])) {
            pos = atIdx + 1
            continue
        }
        var tokEnd = atIdx + 1
        while (tokEnd < text.length && !isFileMentionStopChar(text[tokEnd])) {
            tokEnd++
        }
        val cleaned = trimMentionTrailingAsciiPunctuation(text.substring(atIdx + 1, tokEnd)).trim()
        if (cleaned.isNotEmpty()) {
            results += cleaned
        }
        pos = maxOf(atIdx + 1, tokEnd)
    }
    return results.toList()
}

internal data class FileAutocompleteCandidate(
    val path: String,
    val modified: Boolean,
    val isDir: Boolean = false,
)

internal fun rankFileAutocompleteCandidates(
    worktreeFiles: List<String>,
    modifiedFiles: Set<String>,
    query: String,
    limit: Int = 30,
    preExtractedDirs: List<String>? = null,
): List<FileAutocompleteCandidate> {
    val normModified = LinkedHashSet<String>()
    modifiedFiles.forEach {
        val clean = normalizeMentionFilePath(it)
        if (clean.isNotEmpty()) normModified += clean
    }
    val filePaths = LinkedHashSet<String>()
    modifiedFiles.forEach {
        val clean = normalizeMentionFilePath(it)
        if (clean.isNotEmpty()) filePaths += clean
    }
    worktreeFiles.forEach {
        val clean = normalizeMentionFilePath(it)
        if (clean.isNotEmpty()) filePaths += clean
    }
    val dirPaths = preExtractedDirs ?: extractWorkspaceDirectories(filePaths)
    val q = query.trim().replace('\\', '/').removePrefix("./").lowercase()

    data class ScoredEntry(
        val candidate: FileAutocompleteCandidate,
        val score: Int,
        val depth: Int,
    )

    val filtered = ArrayList<ScoredEntry>(filePaths.size + dirPaths.size)
    fun addEntry(p: String, isDir: Boolean) {
        val score = fuzzyMatchScore(p, q) ?: return
        val isMod = !isDir && (p in normModified || p in modifiedFiles)
        val trimmed = p.trimEnd('/')
        val depth = trimmed.count { it == '/' }
        filtered += ScoredEntry(
            candidate = FileAutocompleteCandidate(path = p, modified = isMod, isDir = isDir),
            score = score,
            depth = depth,
        )
    }
    filePaths.forEach { addEntry(it, isDir = it.endsWith("/")) }
    dirPaths.forEach { if (it !in filePaths) addEntry(it, isDir = true) }

    val comparator = if (q.isEmpty()) {
        compareByDescending<ScoredEntry> { it.candidate.modified }
            .thenBy { it.depth }
            .thenBy { it.candidate.path.length }
            .thenBy { it.candidate.path }
    } else {
        compareByDescending<ScoredEntry> { it.score }
            .thenByDescending { it.candidate.modified }
            .thenBy { it.candidate.path.length }
            .thenBy { it.candidate.path }
    }
    return filtered
        .sortedWith(comparator)
        .take(limit)
        .map { it.candidate }
}

private fun fuzzyMatchScore(path: String, queryLower: String): Int? {
    if (queryLower.isEmpty()) return 10
    val lower = path.lowercase()
    val isDir = lower.endsWith("/")
    val trimmed = lower.trimEnd('/')
    val base = trimmed.substringAfterLast('/')
    if (queryLower.endsWith("/")) {
        if (lower == queryLower) return 100
        if (isDir && "$base/" == queryLower) return 95
        if (lower.startsWith(queryLower)) {
            val rest = lower.removePrefix(queryLower).trimEnd('/')
            return if (rest.isNotEmpty() && !rest.contains('/')) 85 else 65
        }
        if (lower.contains(queryLower)) return 40
        var qi = 0
        for (ch in lower) {
            if (ch == queryLower[qi]) {
                qi++
                if (qi == queryLower.length) return 20
            }
        }
        return null
    }
    if (base == queryLower) return 100
    if (trimmed == queryLower) return 95
    if (base.startsWith(queryLower)) return 80
    if (base.contains(queryLower)) return 60
    if (lower.contains(queryLower)) return 40
    // Subsequence match
    var qi = 0
    for (ch in lower) {
        if (ch == queryLower[qi]) {
            qi++
            if (qi == queryLower.length) return 20
        }
    }
    return null
}

internal data class SessionAutocompleteCandidate(
    val session: Session,
    val displayTitle: String,
    val harness: String,
    val status: String,
    val branch: String,
    val activeTool: String,
    val touchedFileCount: Int,
)

private data class RankedSessionAutocompleteCandidate(
    val candidate: SessionAutocompleteCandidate,
    val score: Int,
    val activePriority: Int,
    val updatedAtMs: Long,
)

internal fun rankSessionAutocompleteCandidates(
    sessions: List<Session>,
    peerPresences: Map<String, PeerPresence> = emptyMap(),
    worktrees: List<WorktreeInfo> = emptyList(),
    currentSessionId: String? = null,
    projectId: String? = null,
    query: String = "",
    limit: Int = 12,
    isGitProject: Boolean = true,
): List<SessionAutocompleteCandidate> {
    if (limit <= 0) return emptyList()
    val normalizedProjectId = projectId?.trim().orEmpty()
    val normalizedCurrentId = currentSessionId?.trim().orEmpty()
    val q = query.trim().lowercase()
    val seen = LinkedHashSet<String>()
    val ranked = ArrayList<RankedSessionAutocompleteCandidate>()

    for (session in sessions) {
        val sid = session.id.trim()
        if (sid.isEmpty() || !seen.add(sid)) continue
        if (session.archived) continue
        if (normalizedProjectId.isNotEmpty() && session.projectId != normalizedProjectId) continue
        if (normalizedCurrentId.isNotEmpty() && session.id == normalizedCurrentId) continue

        val presence = peerPresences[session.id]
        val wt = if (isGitProject) {
            session.worktreeId.takeIf { it.isNotBlank() }?.let { wid ->
                worktrees.firstOrNull { it.id == wid }
            }
        } else {
            null
        }

        val displayTitle = session.title.trim()
            .ifEmpty { presence?.title?.trim().orEmpty() }
            .ifEmpty { session.id }
        val harness = session.harness.trim().ifEmpty { presence?.harness?.trim().orEmpty() }
        val status = presence?.status?.trim()?.ifEmpty { null }
            ?: session.status.trim().ifEmpty { ProtocolConstants.SESSION_IDLE }
        val branch = if (isGitProject) {
            presence?.branch?.trim()?.ifEmpty { null }
                ?: wt?.branch?.trim()?.ifEmpty { null }
                ?: wt?.name?.trim()?.ifEmpty { null }
                ?: session.sourceContext?.branch?.trim().orEmpty()
        } else {
            ""
        }
        val activeTool = presence?.activeTool?.trim().orEmpty()
        val currentIntent = presence?.currentIntent?.trim().orEmpty()
        val touchedFileCount = presence?.touchedFiles?.size ?: 0
        val updatedAtMs = IsoTimeParser.parseEpochMillis(
            presence?.updatedAt?.ifBlank { session.updatedAt } ?: session.updatedAt,
        ) ?: 0L

        val score = sessionAutocompleteMatchScore(
            title = displayTitle,
            branch = branch,
            sessionId = session.id,
            harness = harness,
            currentIntent = currentIntent,
            activeTool = activeTool,
            queryLower = q,
        ) ?: continue

        ranked += RankedSessionAutocompleteCandidate(
            candidate = SessionAutocompleteCandidate(
                session = session,
                displayTitle = displayTitle,
                harness = harness,
                status = status,
                branch = branch,
                activeTool = activeTool,
                touchedFileCount = touchedFileCount,
            ),
            score = score,
            activePriority = sessionActivePriority(status),
            updatedAtMs = updatedAtMs,
        )
    }

    val comparator = if (q.isNotEmpty()) {
        compareByDescending<RankedSessionAutocompleteCandidate> { it.score }
            .thenByDescending { it.activePriority }
            .thenByDescending { it.updatedAtMs }
            .thenBy { it.candidate.displayTitle.lowercase() }
            .thenBy { it.candidate.session.id }
    } else {
        compareByDescending<RankedSessionAutocompleteCandidate> { it.activePriority }
            .thenByDescending { it.updatedAtMs }
            .thenBy { it.candidate.displayTitle.lowercase() }
            .thenBy { it.candidate.session.id }
    }

    return ranked
        .sortedWith(comparator)
        .take(limit)
        .map { it.candidate }
}

private fun sessionActivePriority(status: String): Int =
    when (status.trim().lowercase()) {
        ProtocolConstants.SESSION_WAITING_APPROVAL,
        ProtocolConstants.SESSION_RUNNING,
        -> 2
        ProtocolConstants.SESSION_ERROR -> 1
        else -> 0
    }

private fun sessionAutocompleteMatchScore(
    title: String,
    branch: String,
    sessionId: String,
    harness: String,
    currentIntent: String,
    activeTool: String,
    queryLower: String,
): Int? {
    if (queryLower.isEmpty()) return 10
    val titleLower = title.lowercase()
    val branchLower = branch.lowercase()
    val idLower = sessionId.lowercase()
    val harnessLower = harness.lowercase()
    val harnessShortLower = if (harness.isNotBlank()) harnessShortName(harness).lowercase() else ""
    val intentLower = currentIntent.lowercase()
    val activeToolLower = activeTool.lowercase()

    var best = 0
    if (titleLower == queryLower) {
        best = maxOf(best, 100)
    } else if (titleLower.startsWith(queryLower)) {
        best = maxOf(best, 85)
    } else if (matchesWordStart(titleLower, queryLower)) {
        best = maxOf(best, 75)
    } else if (titleLower.contains(queryLower)) {
        best = maxOf(best, 65)
    }

    if (branchLower.isNotEmpty()) {
        if (branchLower.startsWith(queryLower)) {
            best = maxOf(best, 55)
        } else if (branchLower.contains(queryLower)) {
            best = maxOf(best, 45)
        }
    }

    if (idLower.startsWith(queryLower)) {
        best = maxOf(best, 50)
    } else if (idLower.contains(queryLower)) {
        best = maxOf(best, 40)
    }

    if ((harnessLower.isNotEmpty() && harnessLower.contains(queryLower)) ||
        (harnessShortLower.isNotEmpty() && harnessShortLower.contains(queryLower))
    ) {
        best = maxOf(best, 35)
    }

    if ((intentLower.isNotEmpty() && intentLower.contains(queryLower)) ||
        (activeToolLower.isNotEmpty() && activeToolLower.contains(queryLower))
    ) {
        best = maxOf(best, 30)
    }

    if (best == 0 && isOrderedSubsequence(titleLower, queryLower)) {
        best = 20
    }

    return best.takeIf { it > 0 }
}

private fun matchesWordStart(textLower: String, queryLower: String): Boolean {
    var searchFrom = 1
    while (searchFrom < textLower.length) {
        val idx = textLower.indexOf(queryLower, startIndex = searchFrom)
        if (idx < 0) return false
        val prev = textLower[idx - 1]
        if (prev.isWhitespace() || prev == '/' || prev == '-' || prev == '_' || prev == '.') {
            return true
        }
        searchFrom = idx + 1
    }
    return false
}

private fun isOrderedSubsequence(textLower: String, queryLower: String): Boolean {
    if (queryLower.isEmpty()) return true
    var qi = 0
    for (ch in textLower) {
        if (ch == queryLower[qi]) {
            qi++
            if (qi == queryLower.length) return true
        }
    }
    return false
}

internal data class RoleAutocompleteCandidate(
    val role: ResolvedModelRole,
    val name: String,
    val targetSummary: String,
    val whenHint: String,
    val accessMode: String,
)

private data class RankedRoleAutocompleteCandidate(
    val candidate: RoleAutocompleteCandidate,
    val score: Int,
    val originalIndex: Int,
)

internal fun rankRoleAutocompleteCandidates(
    roles: List<ResolvedModelRole>,
    query: String = "",
    limit: Int = Int.MAX_VALUE,
): List<RoleAutocompleteCandidate> {
    if (limit <= 0) return emptyList()
    val delegatable = ModelRoleRules.delegatableRoles(roles)
    if (delegatable.isEmpty()) return emptyList()

    val q = query.trim().lowercase()
    if (q.isEmpty()) {
        return delegatable.take(limit).map { role ->
            RoleAutocompleteCandidate(
                role = role,
                name = role.name,
                targetSummary = ModelRoleRules.formatRoleTargetSummary(role.effectiveTarget),
                whenHint = role.whenHint.trim(),
                accessMode = role.accessMode.trim().lowercase(),
            )
        }
    }

    val ranked = ArrayList<RankedRoleAutocompleteCandidate>(delegatable.size)
    delegatable.forEachIndexed { idx, role ->
        val whenHint = role.whenHint.trim()
        val score = roleAutocompleteMatchScore(
            name = role.name,
            whenHint = whenHint,
            harness = role.effectiveTarget.harness,
            model = role.effectiveTarget.model,
            queryLower = q,
        ) ?: return@forEachIndexed
        ranked += RankedRoleAutocompleteCandidate(
            candidate = RoleAutocompleteCandidate(
                role = role,
                name = role.name,
                targetSummary = ModelRoleRules.formatRoleTargetSummary(role.effectiveTarget),
                whenHint = whenHint,
                accessMode = role.accessMode.trim().lowercase(),
            ),
            score = score,
            originalIndex = idx,
        )
    }

    return ranked
        .sortedWith(
            compareByDescending<RankedRoleAutocompleteCandidate> { it.score }
                .thenBy { it.originalIndex },
        )
        .take(limit)
        .map { it.candidate }
}

private fun roleAutocompleteMatchScore(
    name: String,
    whenHint: String,
    harness: String,
    model: String,
    queryLower: String,
): Int? {
    if (queryLower.isEmpty()) return 10
    val nameLower = name.lowercase()
    val whenLower = whenHint.lowercase()
    val harnessLower = harness.lowercase()
    val harnessShortLower = if (harness.isNotBlank()) harnessShortName(harness).lowercase() else ""
    val modelLower = model.lowercase()

    var best = 0
    when {
        nameLower == queryLower -> best = maxOf(best, 100)
        harnessLower == queryLower || harnessShortLower == queryLower || modelLower == queryLower ->
            best = maxOf(best, 90)
    }
    when {
        nameLower.startsWith(queryLower) -> best = maxOf(best, 85)
        harnessLower.startsWith(queryLower) ||
            harnessShortLower.startsWith(queryLower) ||
            modelLower.startsWith(queryLower) -> best = maxOf(best, 75)
    }
    when {
        matchesWordStart(nameLower, queryLower) -> best = maxOf(best, 70)
        nameLower.contains(queryLower) -> best = maxOf(best, 65)
        modelLower.contains(queryLower) ||
            harnessLower.contains(queryLower) ||
            harnessShortLower.contains(queryLower) -> best = maxOf(best, 55)
        whenLower.contains(queryLower) -> best = maxOf(best, 45)
    }
    if (best == 0) {
        when {
            isOrderedSubsequence(nameLower, queryLower) -> best = 30
            modelLower.isNotEmpty() && isOrderedSubsequence(modelLower, queryLower) -> best = 20
            whenLower.isNotEmpty() && isOrderedSubsequence(whenLower, queryLower) -> best = 15
        }
    }
    return best.takeIf { it > 0 }
}

internal enum class MentionAutocompleteSectionKind {
    SESSIONS,
    ROLES,
    FILES,
}

internal data class MentionAutocompletePlan(
    val sessions: List<SessionAutocompleteCandidate>,
    val roles: List<RoleAutocompleteCandidate>,
    val files: List<FileAutocompleteCandidate>,
) {
    /**
     * Strict display order for `@` mention autocomplete:
     * same-project Sessions -> delegatable Model Roles -> workspace Files.
     */
    val sectionOrder: List<MentionAutocompleteSectionKind>
        get() = buildList {
            if (sessions.isNotEmpty()) add(MentionAutocompleteSectionKind.SESSIONS)
            if (roles.isNotEmpty()) add(MentionAutocompleteSectionKind.ROLES)
            if (files.isNotEmpty()) add(MentionAutocompleteSectionKind.FILES)
        }

    val isEmpty: Boolean
        get() = sessions.isEmpty() && roles.isEmpty() && files.isEmpty()
}

internal fun buildMentionAutocompletePlan(
    sessions: List<Session>,
    peerPresences: Map<String, PeerPresence> = emptyMap(),
    worktrees: List<WorktreeInfo> = emptyList(),
    currentSessionId: String? = null,
    projectId: String? = null,
    roles: List<ResolvedModelRole> = emptyList(),
    worktreeFiles: List<String> = emptyList(),
    modifiedFiles: Set<String> = emptySet(),
    query: String = "",
    preExtractedDirs: List<String>? = null,
    isGitProject: Boolean = true,
): MentionAutocompletePlan = MentionAutocompletePlan(
    sessions = rankSessionAutocompleteCandidates(
        sessions = sessions,
        peerPresences = peerPresences,
        worktrees = worktrees,
        currentSessionId = currentSessionId,
        projectId = projectId,
        query = query,
        isGitProject = isGitProject,
    ),
    roles = rankRoleAutocompleteCandidates(
        roles = roles,
        query = query,
    ),
    files = rankFileAutocompleteCandidates(
        worktreeFiles = worktreeFiles,
        modifiedFiles = if (isGitProject) modifiedFiles else emptySet(),
        query = query,
        preExtractedDirs = preExtractedDirs,
    ),
)

@Composable
fun ComposerAutocompleteTray(
    trigger: AutocompleteTrigger,
    worktreeFiles: List<String>,
    modifiedFiles: Set<String>,
    commands: List<SlashCommand>,
    onSelectFile: (String) -> Unit,
    onSelectCommand: (SlashCommand) -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
    projectSessions: List<Session> = emptyList(),
    currentSessionId: String? = null,
    projectId: String? = null,
    peerPresences: Map<String, PeerPresence> = emptyMap(),
    worktrees: List<WorktreeInfo> = emptyList(),
    onSelectSession: (Session) -> Unit = {},
    roles: List<ResolvedModelRole> = emptyList(),
    onSelectRole: (ResolvedModelRole) -> Unit = {},
    isGitProject: Boolean = true,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    var lastActiveTrigger by remember { mutableStateOf(trigger) }
    if (trigger.kind != AutocompleteKind.NONE) {
        lastActiveTrigger = trigger
    }
    val shownTrigger = if (trigger.kind != AutocompleteKind.NONE) trigger else lastActiveTrigger
    val isTrayActive = trigger.kind != AutocompleteKind.NONE
    val hasSiblingSessions = remember(projectSessions, currentSessionId, projectId) {
        val normProj = projectId?.trim().orEmpty()
        val normCurr = currentSessionId?.trim().orEmpty()
        projectSessions.any { sess ->
            sess.id.isNotBlank() &&
                !sess.archived &&
                (normProj.isEmpty() || sess.projectId == normProj) &&
                (normCurr.isEmpty() || sess.id != normCurr)
        }
    }
    val hasDelegatableRoles = remember(roles) {
        ModelRoleRules.delegatableRoles(roles).isNotEmpty()
    }
    val hasNonFileMentions = hasSiblingSessions || hasDelegatableRoles

    AnimatedVisibility(
        visible = trigger.kind != AutocompleteKind.NONE,
        enter = SkeinMotion.expandEnter(reducedMotion),
        exit = SkeinMotion.collapseExit(reducedMotion),
        modifier = modifier,
    ) {
        Surface(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp, vertical = 4.dp),
            shape = RoundedCornerShape(12.dp),
            color = SkeinTheme.composerBg,
            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 8.dp, vertical = 6.dp),
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(start = 8.dp, end = 4.dp, top = 2.dp, bottom = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    val headerTitleKey = when {
                        shownTrigger.kind == AutocompleteKind.COMMANDS -> SkeinStr.autocomplete_commands_title
                        hasNonFileMentions -> SkeinStr.autocomplete_mentions_title
                        else -> SkeinStr.autocomplete_files_title
                    }
                    Text(
                        text = skeinString(headerTitleKey),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = FontWeight.SemiBold,
                    )
                    IconButton(
                        onClick = onDismiss,
                        modifier = Modifier.size(30.dp),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.Close,
                            contentDescription = skeinString(SkeinStr.common_close),
                            tint = colors.textMuted,
                            modifier = Modifier.size(16.dp),
                        )
                    }
                }

                when (shownTrigger.kind) {
                    AutocompleteKind.FILES -> {
                        val effectiveModifiedFiles = if (isGitProject) modifiedFiles else emptySet()
                        val preExtractedDirs = remember(worktreeFiles, effectiveModifiedFiles) {
                            if (worktreeFiles.isEmpty() && effectiveModifiedFiles.isEmpty()) {
                                emptyList()
                            } else {
                                val all = ArrayList<String>(worktreeFiles.size + effectiveModifiedFiles.size)
                                all.addAll(worktreeFiles)
                                all.addAll(effectiveModifiedFiles)
                                extractWorkspaceDirectories(all)
                            }
                        }
                        val mentionPlan = remember(
                            projectSessions,
                            peerPresences,
                            worktrees,
                            currentSessionId,
                            projectId,
                            roles,
                            worktreeFiles,
                            effectiveModifiedFiles,
                            preExtractedDirs,
                            shownTrigger.query,
                            isGitProject,
                        ) {
                            buildMentionAutocompletePlan(
                                sessions = projectSessions,
                                peerPresences = peerPresences,
                                worktrees = worktrees,
                                currentSessionId = currentSessionId,
                                projectId = projectId,
                                roles = roles,
                                worktreeFiles = worktreeFiles,
                                modifiedFiles = effectiveModifiedFiles,
                                query = shownTrigger.query,
                                preExtractedDirs = preExtractedDirs,
                                isGitProject = isGitProject,
                            )
                        }
                        val sessionMatches = mentionPlan.sessions
                        val roleMatches = mentionPlan.roles
                        val fileMatches = mentionPlan.files
                        val acReservedKeys = remember {
                            setOf(
                                "ac-sec-sessions",
                                "ac-sec-roles",
                                "ac-sec-files",
                                "ac-section-divider-1",
                                "ac-section-divider-2",
                            )
                        }
                        val sessionMatchKeys = remember(sessionMatches) {
                            buildUniqueLazyKeys(sessionMatches, reservedKeys = acReservedKeys) { idx, it ->
                                "ac-sess-${it.session.id.ifBlank { "idx-$idx" }}"
                            }
                        }
                        val roleMatchKeys = remember(roleMatches, sessionMatchKeys) {
                            buildUniqueLazyKeys(
                                items = roleMatches,
                                reservedKeys = acReservedKeys + sessionMatchKeys,
                            ) { idx, it ->
                                "ac-role-${it.name.ifBlank { "idx-$idx" }}"
                            }
                        }
                        val fileMatchKeys = remember(fileMatches, sessionMatchKeys, roleMatchKeys) {
                            buildUniqueLazyKeys(
                                items = fileMatches,
                                reservedKeys = acReservedKeys + sessionMatchKeys + roleMatchKeys,
                            ) { idx, it ->
                                "ac-file-${it.path.ifBlank { "idx-$idx" }}"
                            }
                        }
                        if (mentionPlan.isEmpty) {
                            Text(
                                text = skeinString(
                                    if (hasNonFileMentions) {
                                        SkeinStr.autocomplete_no_mentions
                                    } else {
                                        SkeinStr.autocomplete_no_files
                                    },
                                ),
                                color = colors.textMuted,
                                style = MaterialTheme.typography.bodySmall,
                                modifier = Modifier.padding(horizontal = 10.dp, vertical = Space2),
                            )
                        } else {
                            LazyColumn(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .heightIn(max = if (hasNonFileMentions) 264.dp else 196.dp),
                                contentPadding = PaddingValues(bottom = 4.dp),
                                verticalArrangement = Arrangement.spacedBy(SkeinSegmentedGap),
                            ) {
                                mentionPlan.sectionOrder.forEachIndexed { sectionIdx, sectionKind ->
                                    if (sectionIdx > 0) {
                                        item(key = "ac-section-divider-$sectionIdx") {
                                            Box(
                                                modifier = Modifier
                                                    .fillMaxWidth()
                                                    .padding(vertical = 8.dp),
                                            ) {
                                                HorizontalDivider(
                                                    thickness = 1.5.dp,
                                                    color = colors.borderControl.copy(
                                                        alpha = if (colors.isDark) 0.65f else 0.50f,
                                                    ),
                                                )
                                            }
                                        }
                                    }

                                    when (sectionKind) {
                                        MentionAutocompleteSectionKind.SESSIONS -> {
                                            item(key = "ac-sec-sessions") {
                                                Row(
                                                    modifier = Modifier
                                                        .fillMaxWidth()
                                                        .padding(horizontal = 8.dp, vertical = 4.dp),
                                                    verticalAlignment = Alignment.CenterVertically,
                                                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                                                ) {
                                                    Icon(
                                                        imageVector = Icons.Outlined.Forum,
                                                        contentDescription = null,
                                                        tint = colors.activeControlTint,
                                                        modifier = Modifier.size(13.dp),
                                                    )
                                                    Text(
                                                        text = skeinString(SkeinStr.autocomplete_sessions_section),
                                                        color = colors.textMuted,
                                                        style = MaterialTheme.typography.labelSmall,
                                                        fontWeight = FontWeight.SemiBold,
                                                    )
                                                    Text(
                                                        text = "${sessionMatches.size}",
                                                        color = colors.textMuted,
                                                        style = SkeinTypographyTokens.monoSmall,
                                                    )
                                                }
                                            }

                                            itemsIndexed(
                                                items = sessionMatches,
                                                key = { idx, _ -> sessionMatchKeys[idx] },
                                            ) { idx, item ->
                                                val (statusLabelKey, statusAccent) = when (item.status.trim().lowercase()) {
                                                    ProtocolConstants.SESSION_RUNNING ->
                                                        SkeinStr.status_running to tokens.statusWorking
                                                    ProtocolConstants.SESSION_WAITING_APPROVAL ->
                                                        SkeinStr.status_waiting_approval to tokens.statusApproval
                                                    ProtocolConstants.SESSION_ERROR ->
                                                        SkeinStr.status_error to tokens.statusFailed
                                                    ProtocolConstants.SESSION_STOPPED ->
                                                        SkeinStr.status_stopped to colors.textMuted
                                                    else ->
                                                        SkeinStr.status_idle to colors.textMuted
                                                }
                                                val metaText = listOfNotNull(
                                                    item.harness.takeIf { it.isNotBlank() }?.let { harnessShortName(it) },
                                                    item.branch.takeIf { isGitProject && it.isNotBlank() },
                                                    item.touchedFileCount.takeIf { it > 0 }?.let {
                                                        skeinString(SkeinStr.autocomplete_session_files_count, it)
                                                    },
                                                ).joinToString(" · ")

                                                SkeinSegmentedRow(
                                                    shape = skeinSegmentShape(idx, sessionMatches.size, outer = 10.dp, inner = 0.dp),
                                                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                                                    showBottomDivider = idx < sessionMatches.lastIndex,
                                                    dividerStartIndent = 34.dp,
                                                    onClick = { if (isTrayActive) onSelectSession(item.session) },
                                                ) {
                                                    Row(
                                                        modifier = Modifier.fillMaxWidth(),
                                                        verticalAlignment = Alignment.CenterVertically,
                                                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                                                    ) {
                                                        Box(
                                                            modifier = Modifier.size(20.dp),
                                                            contentAlignment = Alignment.Center,
                                                        ) {
                                                            if (item.harness.isNotBlank()) {
                                                                BrandLogo(
                                                                    brand = resolveHarnessBrand(item.harness),
                                                                    size = 16.dp,
                                                                )
                                                            } else {
                                                                Icon(
                                                                    imageVector = Icons.Outlined.Forum,
                                                                    contentDescription = null,
                                                                    tint = colors.activeControlTint,
                                                                    modifier = Modifier.size(16.dp),
                                                                )
                                                            }
                                                            Box(
                                                                modifier = Modifier
                                                                    .align(Alignment.BottomEnd)
                                                                    .size(6.dp)
                                                                    .clip(CircleShape)
                                                                    .background(statusAccent),
                                                            )
                                                        }
                                                        Column(modifier = Modifier.weight(1f)) {
                                                            Text(
                                                                text = item.displayTitle,
                                                                color = colors.text,
                                                                style = MaterialTheme.typography.bodyMedium,
                                                                fontWeight = FontWeight.Medium,
                                                                maxLines = 1,
                                                                overflow = TextOverflow.Ellipsis,
                                                            )
                                                            if (metaText.isNotEmpty()) {
                                                                Text(
                                                                    text = metaText,
                                                                    color = colors.textMuted,
                                                                    style = SkeinTypographyTokens.monoSmall,
                                                                    maxLines = 1,
                                                                    overflow = TextOverflow.Ellipsis,
                                                                )
                                                            }
                                                        }
                                                        SkeinPill(
                                                            label = skeinString(statusLabelKey),
                                                            accentColor = statusAccent,
                                                        )
                                                    }
                                                }
                                            }
                                        }

                                        MentionAutocompleteSectionKind.ROLES -> {
                                            item(key = "ac-sec-roles") {
                                                Row(
                                                    modifier = Modifier
                                                        .fillMaxWidth()
                                                        .padding(horizontal = 8.dp, vertical = 4.dp),
                                                    verticalAlignment = Alignment.CenterVertically,
                                                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                                                ) {
                                                    Icon(
                                                        imageVector = Icons.Outlined.Hub,
                                                        contentDescription = null,
                                                        tint = colors.activeControlTint,
                                                        modifier = Modifier.size(13.dp),
                                                    )
                                                    Text(
                                                        text = skeinString(SkeinStr.composer_autocomplete_section_roles),
                                                        color = colors.textMuted,
                                                        style = MaterialTheme.typography.labelSmall,
                                                        fontWeight = FontWeight.SemiBold,
                                                    )
                                                    Text(
                                                        text = "${roleMatches.size}",
                                                        color = colors.textMuted,
                                                        style = SkeinTypographyTokens.monoSmall,
                                                    )
                                                }
                                            }

                                            itemsIndexed(
                                                items = roleMatches,
                                                key = { idx, _ -> roleMatchKeys[idx] },
                                            ) { idx, item ->
                                                val subText = listOfNotNull(
                                                    item.targetSummary.takeIf { it.isNotBlank() },
                                                    item.whenHint.takeIf { it.isNotBlank() },
                                                ).joinToString(" · ")
                                                val isPlanRole = item.accessMode.equals(
                                                    ProtocolConstants.ACCESS_PLAN,
                                                    ignoreCase = true,
                                                )
                                                val badgeLabel = if (isPlanRole) {
                                                    ProtocolConstants.ACCESS_PLAN
                                                } else {
                                                    skeinString(SkeinStr.composer_autocomplete_badge_role)
                                                }
                                                val badgeAccent = if (isPlanRole) {
                                                    tokens.statusPlan
                                                } else {
                                                    colors.activeControlTint
                                                }

                                                SkeinSegmentedRow(
                                                    shape = skeinSegmentShape(idx, roleMatches.size, outer = 10.dp, inner = 0.dp),
                                                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                                                    showBottomDivider = idx < roleMatches.lastIndex,
                                                    dividerStartIndent = 34.dp,
                                                    onClick = { if (isTrayActive) onSelectRole(item.role) },
                                                ) {
                                                    Row(
                                                        modifier = Modifier
                                                            .fillMaxWidth()
                                                            .defaultMinSize(minHeight = 32.dp),
                                                        verticalAlignment = Alignment.CenterVertically,
                                                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                                                    ) {
                                                        Box(
                                                            modifier = Modifier.size(20.dp),
                                                            contentAlignment = Alignment.Center,
                                                        ) {
                                                            BrandLogo(
                                                                brand = resolveModelBrand(
                                                                    modelId = item.role.effectiveTarget.model,
                                                                    displayName = "",
                                                                    provider = "",
                                                                    harness = item.role.effectiveTarget.harness,
                                                                ),
                                                                size = 16.dp,
                                                            )
                                                        }
                                                        Column(modifier = Modifier.weight(1f)) {
                                                            Text(
                                                                text = "@${item.name}",
                                                                color = colors.text,
                                                                style = SkeinTypographyTokens.monoMedium,
                                                                fontWeight = FontWeight.SemiBold,
                                                                maxLines = 1,
                                                                overflow = TextOverflow.Ellipsis,
                                                            )
                                                            if (subText.isNotEmpty()) {
                                                                Text(
                                                                    text = subText,
                                                                    color = colors.textMuted,
                                                                    style = SkeinTypographyTokens.monoSmall,
                                                                    maxLines = 1,
                                                                    overflow = TextOverflow.Ellipsis,
                                                                )
                                                            }
                                                        }
                                                        SkeinPill(
                                                            label = badgeLabel,
                                                            accentColor = badgeAccent,
                                                            monospace = true,
                                                        )
                                                    }
                                                }
                                            }
                                        }

                                        MentionAutocompleteSectionKind.FILES -> {
                                            if (hasNonFileMentions) {
                                                item(key = "ac-sec-files") {
                                                    Row(
                                                        modifier = Modifier
                                                            .fillMaxWidth()
                                                            .padding(horizontal = 8.dp, vertical = 4.dp),
                                                        verticalAlignment = Alignment.CenterVertically,
                                                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                                                    ) {
                                                        Icon(
                                                            imageVector = Icons.Outlined.Description,
                                                            contentDescription = null,
                                                            tint = colors.textMuted,
                                                            modifier = Modifier.size(13.dp),
                                                        )
                                                        Text(
                                                            text = skeinString(SkeinStr.autocomplete_files_section),
                                                            color = colors.textMuted,
                                                            style = MaterialTheme.typography.labelSmall,
                                                            fontWeight = FontWeight.SemiBold,
                                                        )
                                                        Text(
                                                            text = "${fileMatches.size}",
                                                            color = colors.textMuted,
                                                            style = SkeinTypographyTokens.monoSmall,
                                                        )
                                                    }
                                                }
                                            }

                                            itemsIndexed(fileMatches, key = { idx, _ -> fileMatchKeys[idx] }) { idx, item ->
                                                val isDir = item.isDir || isMentionDirPath(item.path)
                                                val trimmed = item.path.trimEnd('/')
                                                val base = if (isDir) {
                                                    "${trimmed.substringAfterLast('/')}/"
                                                } else {
                                                    trimmed.substringAfterLast('/')
                                                }
                                                val dir = trimmed.substringBeforeLast('/', "")
                                                SkeinSegmentedRow(
                                                    shape = skeinSegmentShape(idx, fileMatches.size, outer = 10.dp, inner = 0.dp),
                                                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                                                    showBottomDivider = idx < fileMatches.lastIndex,
                                                    dividerStartIndent = 34.dp,
                                                    onClick = { if (isTrayActive) onSelectFile(item.path) },
                                                ) {
                                                    Row(
                                                        modifier = Modifier.fillMaxWidth(),
                                                        verticalAlignment = Alignment.CenterVertically,
                                                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                                                    ) {
                                                        Icon(
                                                            imageVector = if (isDir) Icons.Outlined.Folder else Icons.Outlined.Description,
                                                            contentDescription = null,
                                                            tint = if (isDir) tokens.colleague2 else colors.textMuted,
                                                            modifier = Modifier.size(17.dp),
                                                        )
                                                        Column(modifier = Modifier.weight(1f)) {
                                                            Text(
                                                                text = base,
                                                                color = colors.text,
                                                                style = MaterialTheme.typography.bodyMedium,
                                                                fontWeight = FontWeight.Medium,
                                                                maxLines = 1,
                                                                overflow = TextOverflow.Ellipsis,
                                                            )
                                                            if (dir.isNotEmpty()) {
                                                                Text(
                                                                    text = dir,
                                                                    color = colors.textMuted,
                                                                    style = SkeinTypographyTokens.monoSmall,
                                                                    maxLines = 1,
                                                                    overflow = TextOverflow.Ellipsis,
                                                                )
                                                            }
                                                        }
                                                        if (isGitProject && item.modified) {
                                                            SkeinPill(
                                                                label = skeinString(SkeinStr.autocomplete_badge_modified),
                                                                accentColor = tokens.statusApproval,
                                                                monospace = true,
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

                    AutocompleteKind.COMMANDS -> {
                        val q = shownTrigger.query.trim()
                        val matches = remember(commands, q) {
                            if (q.isEmpty()) commands
                            else commands.filter { cmd ->
                                cmd.name.contains(q, ignoreCase = true) ||
                                    cmd.description.contains(q, ignoreCase = true)
                            }
                        }
                        val commandMatchKeys = remember(matches) {
                            buildUniqueLazyKeys(matches) { idx, it ->
                                "ac-cmd-${it.name.ifBlank { "idx-$idx" }}-${it.source}"
                            }
                        }
                        if (matches.isEmpty()) {
                            Text(
                                text = skeinString(SkeinStr.autocomplete_no_commands),
                                color = colors.textMuted,
                                style = MaterialTheme.typography.bodySmall,
                                modifier = Modifier.padding(horizontal = 10.dp, vertical = Space2),
                            )
                        } else {
                            LazyColumn(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .heightIn(max = 196.dp),
                                contentPadding = PaddingValues(bottom = 4.dp),
                                verticalArrangement = Arrangement.spacedBy(SkeinSegmentedGap),
                            ) {
                                itemsIndexed(matches, key = { idx, _ -> commandMatchKeys[idx] }) { idx, cmd ->
                                    SkeinSegmentedRow(
                                        shape = skeinSegmentShape(idx, matches.size, outer = 10.dp, inner = 0.dp),
                                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                                        showBottomDivider = idx < matches.lastIndex,
                                        dividerStartIndent = 34.dp,
                                        onClick = { if (isTrayActive) onSelectCommand(cmd) },
                                    ) {
                                        Row(
                                            modifier = Modifier.fillMaxWidth(),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                                        ) {
                                            Icon(
                                                imageVector = Icons.Outlined.Terminal,
                                                contentDescription = null,
                                                tint = colors.activeControlTint,
                                                modifier = Modifier.size(16.dp),
                                            )
                                            Column(modifier = Modifier.weight(1f)) {
                                                Text(
                                                    text = buildString {
                                                        append('/')
                                                        append(cmd.name)
                                                        if (cmd.inputHint.isNotBlank()) {
                                                            append(' ')
                                                            append(cmd.inputHint)
                                                        }
                                                    },
                                                    color = colors.text,
                                                    style = SkeinTypographyTokens.monoMedium,
                                                    fontWeight = FontWeight.SemiBold,
                                                    maxLines = 1,
                                                    overflow = TextOverflow.Ellipsis,
                                                )
                                                if (cmd.description.isNotBlank()) {
                                                    Text(
                                                        text = cmd.description,
                                                        color = colors.textMuted,
                                                        style = MaterialTheme.typography.bodySmall,
                                                        maxLines = 1,
                                                        overflow = TextOverflow.Ellipsis,
                                                    )
                                                }
                                            }
                                            val badgeRes = if (cmd.source.equals("skill", ignoreCase = true)) {
                                                SkeinStr.autocomplete_badge_skill
                                            } else {
                                                SkeinStr.autocomplete_badge_agent
                                            }
                                            SkeinPill(
                                                label = skeinString(badgeRes),
                                                accentColor = if (cmd.source.equals("skill", ignoreCase = true)) {
                                                    tokens.statusPlan
                                                } else {
                                                    colors.textMuted
                                                },
                                                monospace = true,
                                            )
                                        }
                                    }
                                }
                            }
                        }
                    }

                    AutocompleteKind.NONE -> Unit
                }
            }
        }
    }
}
