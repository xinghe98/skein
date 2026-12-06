package io.github.xinghe98.skein.ui.components

import androidx.compose.animation.animateContentSize
import androidx.compose.animation.core.tween
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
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
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Star
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.GppGood
import androidx.compose.material.icons.outlined.GppMaybe
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.outlined.StarBorder
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.protocol.BranchRef
import io.github.xinghe98.skein.protocol.HarnessInfo
import io.github.xinghe98.skein.protocol.ModelInfo
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SlashCommand
import io.github.xinghe98.skein.protocol.WorktreeInfo
import io.github.xinghe98.skein.ui.theme.RadiusCard
import io.github.xinghe98.skein.ui.theme.RadiusComposer
import io.github.xinghe98.skein.ui.theme.RadiusLG
import io.github.xinghe98.skein.ui.theme.RadiusMD
import io.github.xinghe98.skein.ui.theme.RadiusPill
import io.github.xinghe98.skein.ui.theme.RadiusSM
import io.github.xinghe98.skein.ui.theme.RadiusXL
import io.github.xinghe98.skein.ui.theme.SkeinSurfaceTokens
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.Space4
import io.github.xinghe98.skein.ui.theme.SpaceHair
import io.github.xinghe98.skein.ui.theme.SpaceTight
import io.github.xinghe98.skein.ui.theme.StandardMs
import io.github.xinghe98.skein.ui.theme.effectiveDuration
import io.github.xinghe98.skein.ui.theme.nestedRadius
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion

private val STRUCTURED_HARNESSES = listOf(
    ProtocolConstants.HARNESS_CODEX,
    ProtocolConstants.HARNESS_OMP,
    ProtocolConstants.HARNESS_OPENCODE,
    ProtocolConstants.HARNESS_AGY,
)

private const val TAB_STARRED = "starred"
private val WHERE_LIST_HEIGHT = 260.dp
private val MODEL_LIST_HEIGHT = 280.dp
private val EFFORT_SECTION_HEIGHT = 74.dp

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
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val itemRadius = nestedRadius(RadiusXL, Space2)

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
                .padding(horizontal = Space4, vertical = Space2),
            verticalArrangement = Arrangement.spacedBy(Space2),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = skeinString(SkeinStr.access_sheet_title),
                    color = colors.text,
                    style = MaterialTheme.typography.titleMedium,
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

            AccessModeRadioOption(
                title = skeinString(SkeinStr.access_mode_ask),
                hint = skeinString(SkeinStr.access_mode_ask_hint),
                icon = Icons.Outlined.GppGood,
                selected = effectiveBaseMode == ProtocolConstants.ACCESS_ASK,
                radius = itemRadius,
                onClick = { onSelectBaseMode(ProtocolConstants.ACCESS_ASK) },
            )
            AccessModeRadioOption(
                title = skeinString(SkeinStr.access_mode_auto_edit),
                hint = skeinString(SkeinStr.access_mode_auto_edit_hint),
                icon = Icons.Outlined.Edit,
                selected = effectiveBaseMode == ProtocolConstants.ACCESS_AUTO_EDIT,
                radius = itemRadius,
                onClick = { onSelectBaseMode(ProtocolConstants.ACCESS_AUTO_EDIT) },
            )
            AccessModeRadioOption(
                title = skeinString(SkeinStr.access_mode_full_auto),
                hint = skeinString(SkeinStr.access_mode_full_auto_hint),
                icon = Icons.Outlined.GppMaybe,
                selected = effectiveBaseMode == ProtocolConstants.ACCESS_FULL_AUTO,
                radius = itemRadius,
                onClick = { onSelectBaseMode(ProtocolConstants.ACCESS_FULL_AUTO) },
            )

            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(vertical = Space1)
                    .height(1.dp)
                    .background(tokens.hairlineBorder),
            )

            // Orthogonal Plan Mode switch — NEVER auto-dismisses the sheet
            Surface(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(itemRadius))
                    .clickable(role = Role.Switch) { onTogglePlanMode() },
                shape = RoundedCornerShape(itemRadius),
                color = if (isPlanMode) tokens.menuSelectedBg else Color.Transparent,
                border = BorderStroke(
                    width = 1.dp,
                    color = if (isPlanMode) tokens.statusPlan.copy(alpha = 0.55f) else tokens.hairlineBorder,
                ),
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .defaultMinSize(minHeight = 56.dp)
                        .padding(horizontal = Space3, vertical = Space2),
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
                                style = MaterialTheme.typography.titleSmall,
                                fontWeight = FontWeight.SemiBold,
                            )
                            if (isPlanMode) {
                                SkeinPill(
                                    label = skeinString(SkeinStr.access_plan_short),
                                    accentColor = tokens.statusPlan,
                                )
                            }
                        }
                        Text(
                            text = skeinString(SkeinStr.access_plan_mode_hint),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodySmall,
                        )
                    }
                    Switch(
                        checked = isPlanMode,
                        onCheckedChange = { onTogglePlanMode() },
                        colors = SwitchDefaults.colors(
                            checkedThumbColor = colors.accentText,
                            checkedTrackColor = tokens.statusPlan,
                            uncheckedThumbColor = colors.textMuted,
                            uncheckedTrackColor = colors.surfaceInset,
                            uncheckedBorderColor = colors.borderControl,
                        ),
                    )
                }
            }

            Spacer(modifier = Modifier.height(Space2))
        }
    }
}

@Composable
private fun AccessModeRadioOption(
    title: String,
    hint: String,
    icon: ImageVector,
    selected: Boolean,
    radius: androidx.compose.ui.unit.Dp,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(radius))
            .clickable(role = Role.RadioButton, onClick = onClick),
        shape = RoundedCornerShape(radius),
        color = if (selected) tokens.menuSelectedBg else Color.Transparent,
        border = BorderStroke(
            width = 1.dp,
            color = if (selected) tokens.activeBorder else tokens.hairlineBorder,
        ),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 52.dp)
                .padding(horizontal = Space3, vertical = Space2),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(Space3),
        ) {
            Icon(
                imageVector = icon,
                contentDescription = null,
                tint = if (selected) colors.accent else colors.textMuted,
                modifier = Modifier.size(20.dp),
            )
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(SpaceHair),
            ) {
                Text(
                    text = title,
                    color = colors.text,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                )
                Text(
                    text = hint,
                    color = colors.textMuted,
                    style = MaterialTheme.typography.bodySmall,
                )
            }
            if (selected) {
                Icon(
                    imageVector = Icons.Outlined.Check,
                    contentDescription = null,
                    tint = colors.accent,
                    modifier = Modifier.size(18.dp),
                )
            }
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

internal fun orderWhereWorktrees(
    worktrees: List<WorktreeInfo>,
    currentWorktreeId: String,
    isDraftCreateWorktree: Boolean,
    sessionsInProject: List<Session>,
): List<WhereWorktreeRowModel> {
    val seen = mutableSetOf<String>()
    val deduped = worktrees.filter { it.id.isNotBlank() && seen.add(it.id) }
    val activeSessions = sessionsInProject.filterNot { it.archived }
    val mainWtId = deduped.firstOrNull { it.isMain }?.id.orEmpty()

    val resolvedCurrentId = when {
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
    return currentList + mainList + restList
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
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    var searchQuery by remember { mutableStateOf("") }
    var branchesExpanded by remember { mutableStateOf(false) }

    val orderedWorktrees = remember(worktrees, currentWorktreeId, isDraftCreateWorktree, sessionsInProject) {
        orderWhereWorktrees(worktrees, currentWorktreeId, isDraftCreateWorktree, sessionsInProject)
    }

    val checkedOutBranches = remember(orderedWorktrees) {
        orderedWorktrees.mapNotNull { it.worktree.branch.trim().takeIf { b -> b.isNotEmpty() } }.toSet()
    }
    val unCheckedOutBranches = remember(branches, checkedOutBranches) {
        branches.filter { br ->
            br.name.isNotBlank() && br.worktreeId.isBlank() && br.name.trim() !in checkedOutBranches
        }.distinctBy { it.name.trim() }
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
        if (trimmedQuery.isEmpty()) unCheckedOutBranches
        else unCheckedOutBranches.filter { it.name.contains(trimmedQuery, ignoreCase = true) }
    }
    val showBranchesList = trimmedQuery.isNotEmpty() || branchesExpanded
    val hasExactMatch = trimmedQuery.isNotEmpty() && (
        orderedWorktrees.any { it.displayBranch.equals(trimmedQuery, ignoreCase = true) } ||
            unCheckedOutBranches.any { it.name.equals(trimmedQuery, ignoreCase = true) }
        )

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
                .padding(horizontal = Space4, vertical = Space2),
            verticalArrangement = Arrangement.spacedBy(Space2),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(Space2),
            ) {
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = skeinString(SkeinStr.where_sheet_title),
                        color = colors.text,
                        style = MaterialTheme.typography.titleMedium,
                    )
                    val meta = listOf(hostName, projectName).filter { it.isNotBlank() }.joinToString(" · ")
                    if (meta.isNotEmpty()) {
                        Text(
                            text = meta,
                            color = colors.textMuted,
                            style = SkeinTypographyTokens.monoSmall,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
                IconButton(
                    onClick = onRefresh,
                    modifier = Modifier.size(40.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Refresh,
                        contentDescription = skeinString(SkeinStr.common_refresh),
                        tint = colors.textMuted,
                    )
                }
            }

            SheetSearchBar(
                query = searchQuery,
                placeholder = skeinString(SkeinStr.where_branch_search),
                onQueryChanged = { searchQuery = it },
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
                            style = MaterialTheme.typography.bodySmall,
                        )
                    }
                } else {
                    LazyColumn(
                        modifier = Modifier.fillMaxSize(),
                        verticalArrangement = Arrangement.spacedBy(Space1),
                    ) {
                        items(filteredWorktrees, key = { "wt-${it.worktree.id}" }) { row ->
                            WhereWorktreeItemRow(
                                row = row,
                                onClick = {
                                    onSelectWorktree(row.worktree)
                                    onDismiss()
                                },
                            )
                        }

                        if (unCheckedOutBranches.isNotEmpty()) {
                            item(key = "branches-header") {
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .defaultMinSize(minHeight = 40.dp)
                                        .clip(RoundedCornerShape(RadiusMD))
                                        .clickable(role = Role.Button) {
                                            if (trimmedQuery.isEmpty()) {
                                                branchesExpanded = !branchesExpanded
                                            }
                                        }
                                        .padding(horizontal = Space2, vertical = Space1),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                                ) {
                                    Text(
                                        text = skeinString(SkeinStr.where_branch_from_branch),
                                        color = colors.textMuted,
                                        style = SkeinTypographyTokens.monoSmall,
                                        fontWeight = FontWeight.SemiBold,
                                        modifier = Modifier.weight(1f),
                                    )
                                    Text(
                                        text = "${filteredBranches.size}",
                                        color = colors.textMuted,
                                        style = SkeinTypographyTokens.monoSmall,
                                    )
                                    if (trimmedQuery.isEmpty()) {
                                        Icon(
                                            imageVector = if (showBranchesList) {
                                                Icons.Outlined.ExpandLess
                                            } else {
                                                Icons.Outlined.ExpandMore
                                            },
                                            contentDescription = null,
                                            tint = colors.textMuted,
                                            modifier = Modifier.size(16.dp),
                                        )
                                    }
                                }
                            }

                            if (showBranchesList) {
                                items(filteredBranches, key = { "br-${it.name}" }) { br ->
                                    Surface(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .clip(RoundedCornerShape(RadiusMD))
                                            .clickable(role = Role.Button) {
                                                onCreateFromBranch(br.name)
                                                onDismiss()
                                            },
                                        shape = RoundedCornerShape(RadiusMD),
                                        color = Color.Transparent,
                                        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                                    ) {
                                        Row(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .defaultMinSize(minHeight = 48.dp)
                                                .padding(horizontal = Space3, vertical = Space2),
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
                                            if (br.isDefault) {
                                                SkeinPill(
                                                    label = skeinString(SkeinStr.where_branch_default),
                                                    accentColor = colors.textMuted,
                                                )
                                            }
                                            SkeinPill(
                                                label = skeinString(SkeinStr.where_branch_new_tag),
                                                accentColor = colors.accent,
                                            )
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }

            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(1.dp)
                    .background(tokens.hairlineBorder),
            )

            // Fixed bottom create actions
            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(SpaceTight),
            ) {
                if (trimmedQuery.isNotEmpty() && !hasExactMatch) {
                    OutlinedButton(
                        onClick = {
                            onCreateIsolatedWorktree(trimmedQuery)
                            onDismiss()
                        },
                        modifier = Modifier
                            .fillMaxWidth()
                            .defaultMinSize(minHeight = 48.dp),
                        shape = RoundedCornerShape(RadiusLG),
                        border = BorderStroke(1.dp, colors.accent),
                        colors = skeinOutlinedButtonColors(contentColor = colors.accent),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.Add,
                            contentDescription = null,
                            modifier = Modifier.size(16.dp),
                        )
                        Spacer(modifier = Modifier.width(Space1))
                        Text(
                            text = skeinString(SkeinStr.where_create_named_worktree, trimmedQuery),
                            style = MaterialTheme.typography.labelMedium,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }

                OutlinedButton(
                    onClick = {
                        onCreateIsolatedWorktree("")
                        onDismiss()
                    },
                    modifier = Modifier
                        .fillMaxWidth()
                        .defaultMinSize(minHeight = 48.dp),
                    shape = RoundedCornerShape(RadiusLG),
                    border = BorderStroke(1.dp, colors.borderControl),
                    colors = skeinOutlinedButtonColors(contentColor = colors.text),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Add,
                        contentDescription = null,
                        modifier = Modifier.size(16.dp),
                    )
                    Spacer(modifier = Modifier.width(Space1))
                    Text(
                        text = skeinString(SkeinStr.where_create_auto_worktree),
                        style = MaterialTheme.typography.labelMedium,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            Spacer(modifier = Modifier.height(Space1))
        }
    }
}

@Composable
private fun WhereWorktreeItemRow(
    row: WhereWorktreeRowModel,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(RadiusMD))
            .clickable(role = Role.Button, onClick = onClick),
        shape = RoundedCornerShape(RadiusMD),
        color = if (row.isCurrent) tokens.menuSelectedBg else Color.Transparent,
        border = BorderStroke(
            width = 1.dp,
            color = if (row.isCurrent) tokens.activeBorder else tokens.hairlineBorder,
        ),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 48.dp)
                .padding(horizontal = Space3, vertical = Space2),
            verticalArrangement = Arrangement.spacedBy(Space1),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
            ) {
                Text(
                    text = "⎇ ${row.displayBranch}",
                    color = colors.text,
                    style = SkeinTypographyTokens.monoMedium,
                    fontWeight = if (row.isCurrent) FontWeight.SemiBold else FontWeight.Normal,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                if (row.isCurrent) {
                    SkeinPill(
                        label = skeinString(SkeinStr.where_branch_current),
                        accentColor = colors.accent,
                    )
                } else if (row.worktree.isMain) {
                    SkeinPill(
                        label = skeinString(SkeinStr.where_branch_default),
                        accentColor = colors.textMuted,
                    )
                } else {
                    SkeinPill(
                        label = skeinString(SkeinStr.where_branch_worktree),
                        accentColor = colors.textMuted,
                    )
                }
            }

            if (row.secondaryLabel.isNotBlank() || row.sharedSessionCount > 1) {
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
                    if (row.sharedSessionCount > 1) {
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
    }
}

// -----------------------------------------------------------------------------
// 3. Model, Effort & Harness Two-Stage Zero-Bounce Sheet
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
        "low" -> skeinString(SkeinStr.effort_low)
        "medium" -> skeinString(SkeinStr.effort_medium)
        "high" -> skeinString(SkeinStr.effort_high)
        "max" -> skeinString(SkeinStr.effort_max)
        else -> level.trim().replaceFirstChar { it.uppercase() }
    }

@Composable
private fun localizedHarnessTabName(kind: String): String =
    when (kind.trim().lowercase()) {
        ProtocolConstants.HARNESS_CODEX -> skeinString(SkeinStr.harness_codex)
        ProtocolConstants.HARNESS_OMP -> skeinString(SkeinStr.harness_omp)
        ProtocolConstants.HARNESS_OPENCODE -> skeinString(SkeinStr.harness_opencode)
        ProtocolConstants.HARNESS_AGY -> skeinString(SkeinStr.harness_agy)
        else -> harnessShortName(kind)
    }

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
    onRefreshModels: (harness: String) -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    val catalog = remember(harnesses) {
        val byKind = harnesses.associateBy { it.kind.lowercase() }
        STRUCTURED_HARNESSES.map { kind ->
            byKind[kind] ?: HarnessInfo(
                kind = kind,
                displayName = harnessShortName(kind),
                available = false,
            )
        }
    }

    val normalizedHarness = currentHarness.trim().lowercase()
        .takeIf { it in STRUCTURED_HARNESSES }
        ?: ProtocolConstants.HARNESS_CODEX
    val activeHarnessInfo = catalog.firstOrNull { it.kind == normalizedHarness } ?: catalog.first()
    val activeModel = remember(activeHarnessInfo, currentModelId) {
        activeHarnessInfo.models.firstOrNull {
            it.id == currentModelId || it.displayName.equals(currentModelId, ignoreCase = true)
        } ?: activeHarnessInfo.models.firstOrNull { it.default }
            ?: activeHarnessInfo.models.firstOrNull()
            ?: ModelInfo(
                id = currentModelId.ifBlank { normalizedHarness },
                displayName = currentModelId.ifBlank { harnessShortName(normalizedHarness) },
            )
    }
    val activeEfforts = activeModel.efforts
    val resolvedActiveEffort = resolveEffectiveEffortLevel(currentEffort, activeModel)

    // Stage 1 (compact) when active model has >1 effort tier; Stage 2 (full catalog) otherwise
    var expandedCatalog by remember(normalizedHarness, activeModel.id) {
        mutableStateOf(activeEfforts.size <= 1)
    }
    var selectedTab by remember(normalizedHarness) { mutableStateOf(normalizedHarness) }
    var searchQuery by remember { mutableStateOf("") }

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
                .animateContentSize(animationSpec = tween(effectiveDuration(StandardMs, reducedMotion)))
                .padding(horizontal = Space4, vertical = Space2),
            verticalArrangement = Arrangement.spacedBy(Space2),
        ) {
            if (!expandedCatalog) {
                // Stage 1: Compact model summary header + 74dp Effort Slider
                Surface(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(RadiusLG))
                        .clickable(role = Role.Button) { expandedCatalog = true },
                    shape = RoundedCornerShape(RadiusLG),
                    color = colors.surfaceInset,
                    border = BorderStroke(1.dp, tokens.hairlineBorder),
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .defaultMinSize(minHeight = 52.dp)
                            .padding(horizontal = Space3, vertical = Space2),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(Space2),
                    ) {
                        Text(
                            text = harnessGlyph(normalizedHarness),
                            color = colors.accent,
                            style = SkeinTypographyTokens.monoLarge,
                        )
                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(SpaceHair),
                        ) {
                            Text(
                                text = activeModel.displayName.ifBlank { activeModel.id },
                                color = colors.text,
                                style = MaterialTheme.typography.titleSmall,
                                fontWeight = FontWeight.SemiBold,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                            Text(
                                text = harnessShortName(normalizedHarness),
                                color = colors.textMuted,
                                style = SkeinTypographyTokens.monoSmall,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        Text(
                            text = "${skeinString(SkeinStr.common_edit)} ▸",
                            color = colors.accent,
                            style = MaterialTheme.typography.labelMedium,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                }

                EffortSliderSection(
                    efforts = activeEfforts,
                    selectedEffort = resolvedActiveEffort,
                    onSelectEffort = onSelectEffort,
                )
            } else {
                // Stage 2: Full Catalog (Starred + 4 Harness Tabs + Search + 280dp list + 74dp Effort bar)
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    Text(
                        text = skeinString(SkeinStr.model_sheet_title),
                        color = colors.text,
                        style = MaterialTheme.typography.titleMedium,
                    )
                    IconButton(
                        onClick = {
                            val targetHarness = if (selectedTab == TAB_STARRED) "" else selectedTab
                            onRefreshModels(targetHarness)
                        },
                        modifier = Modifier.size(40.dp),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.Refresh,
                            contentDescription = skeinString(SkeinStr.model_refresh_btn),
                            tint = colors.textMuted,
                        )
                    }
                }

                // Tabs row: Starred + 4 Harnesses; 4dp in-use dot separated from active browse underline
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(Space1),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    ModelCatalogTab(
                        label = "★ ${skeinString(SkeinStr.model_tab_starred)}",
                        browsingSelected = selectedTab == TAB_STARRED,
                        isInUseHarness = false,
                        onClick = { selectedTab = TAB_STARRED },
                    )
                    catalog.forEach { hi ->
                        ModelCatalogTab(
                            label = "${harnessGlyph(hi.kind)} ${localizedHarnessTabName(hi.kind)}",
                            browsingSelected = selectedTab == hi.kind,
                            isInUseHarness = hi.kind == normalizedHarness,
                            onClick = { selectedTab = hi.kind },
                        )
                    }
                }

                SheetSearchBar(
                    query = searchQuery,
                    placeholder = skeinString(SkeinStr.model_search_placeholder),
                    onQueryChanged = { searchQuery = it },
                )

                val trimmedQ = searchQuery.trim()
                val viewingHarness = catalog.firstOrNull { it.kind == selectedTab }

                // Fixed 280dp height catalog list prevents sheet height bounce
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(MODEL_LIST_HEIGHT),
                ) {
                    if (selectedTab == TAB_STARRED) {
                        val starredEntries = remember(catalog, starredModels, trimmedQ) {
                            catalog.flatMap { hi ->
                                hi.models.filter { mod ->
                                    val compoundKey = "${hi.kind}:${mod.id}"
                                    (compoundKey in starredModels || mod.id in starredModels) &&
                                        matchesModelSearch(mod, hi.kind, trimmedQ)
                                }.map { mod -> ModelCatalogEntry(hi.kind, mod, hi.available) }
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
                                    style = MaterialTheme.typography.titleSmall,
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
                                verticalArrangement = Arrangement.spacedBy(Space1),
                            ) {
                                items(
                                    items = starredEntries,
                                    key = { "star-${it.harnessKind}-${it.model.id}" },
                                ) { entry ->
                                    val isInUse = entry.harnessKind == normalizedHarness &&
                                        entry.model.id == activeModel.id
                                    val starKey = "${entry.harnessKind}:${entry.model.id}"
                                    ModelCatalogRow(
                                        harnessKind = entry.harnessKind,
                                        model = entry.model,
                                        showHarnessBadge = true,
                                        isInUse = isInUse,
                                        isStarred = true,
                                        onToggleStar = { onToggleStarredModel(starKey) },
                                        onSelect = {
                                            val nextEffort = resolveEffectiveEffortLevel(currentEffort, entry.model)
                                            onSelectModel(entry.harnessKind, entry.model.id, nextEffort)
                                            onDismiss()
                                        },
                                    )
                                }
                            }
                        }
                    } else if (viewingHarness != null) {
                        val status = viewingHarness.catalogStatus.trim().lowercase()
                        val filteredModels = remember(viewingHarness, trimmedQ) {
                            viewingHarness.models.filter { matchesModelSearch(it, viewingHarness.kind, trimmedQ) }
                        }
                        when {
                            status == "loading" && filteredModels.isEmpty() -> {
                                Column(
                                    modifier = Modifier.fillMaxSize(),
                                    verticalArrangement = Arrangement.Center,
                                    horizontalAlignment = Alignment.CenterHorizontally,
                                ) {
                                    LinearProgressIndicator(
                                        modifier = Modifier
                                            .fillMaxWidth(0.6f)
                                            .height(4.dp),
                                        color = colors.accent,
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
                            status == "auth_required" && filteredModels.isEmpty() -> {
                                CatalogStatusPlaceholder(
                                    message = skeinString(SkeinStr.model_auth_required),
                                    detail = viewingHarness.catalogError,
                                    accentColor = tokens.statusApproval,
                                    onRefresh = { onRefreshModels(viewingHarness.kind) },
                                )
                            }
                            status == "error" && filteredModels.isEmpty() -> {
                                CatalogStatusPlaceholder(
                                    message = skeinString(SkeinStr.model_load_error),
                                    detail = viewingHarness.catalogError,
                                    accentColor = tokens.statusFailed,
                                    onRefresh = { onRefreshModels(viewingHarness.kind) },
                                )
                            }
                            !viewingHarness.available && filteredModels.isEmpty() -> {
                                CatalogStatusPlaceholder(
                                    message = skeinString(
                                        SkeinStr.model_agent_unavailable,
                                        localizedHarnessTabName(viewingHarness.kind),
                                    ),
                                    detail = viewingHarness.catalogError,
                                    accentColor = colors.textMuted,
                                    onRefresh = { onRefreshModels(viewingHarness.kind) },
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
                                        style = MaterialTheme.typography.bodySmall,
                                    )
                                }
                            }
                            else -> {
                                LazyColumn(
                                    modifier = Modifier.fillMaxSize(),
                                    verticalArrangement = Arrangement.spacedBy(Space1),
                                ) {
                                    items(
                                        items = filteredModels,
                                        key = { "${viewingHarness.kind}-${it.id}" },
                                    ) { model ->
                                        val starKey = "${viewingHarness.kind}:${model.id}"
                                        val isStarred = starKey in starredModels || model.id in starredModels
                                        val isInUse = viewingHarness.kind == normalizedHarness &&
                                            model.id == activeModel.id
                                        ModelCatalogRow(
                                            harnessKind = viewingHarness.kind,
                                            model = model,
                                            showHarnessBadge = false,
                                            isInUse = isInUse,
                                            isStarred = isStarred,
                                            onToggleStar = { onToggleStarredModel(starKey) },
                                            onSelect = {
                                                val nextEffort = resolveEffectiveEffortLevel(currentEffort, model)
                                                onSelectModel(viewingHarness.kind, model.id, nextEffort)
                                                onDismiss()
                                            },
                                        )
                                    }
                                }
                            }
                        }
                    }
                }

                // Fixed 74dp Effort slot: active slider or equal-height placeholder (zero jump across tabs!)
                val showActiveEffort = (selectedTab == normalizedHarness || selectedTab == TAB_STARRED) &&
                    activeEfforts.size > 1
                if (showActiveEffort) {
                    EffortSliderSection(
                        efforts = activeEfforts,
                        selectedEffort = resolvedActiveEffort,
                        onSelectEffort = onSelectEffort,
                    )
                } else {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(EFFORT_SECTION_HEIGHT),
                        contentAlignment = Alignment.CenterStart,
                    ) {
                        Text(
                            text = "${harnessGlyph(normalizedHarness)} ${activeModel.displayName.ifBlank { activeModel.id }}",
                            color = colors.textMuted,
                            style = SkeinTypographyTokens.monoSmall,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
            }
            Spacer(modifier = Modifier.height(Space1))
        }
    }
}

@Composable
private fun ModelCatalogTab(
    label: String,
    browsingSelected: Boolean,
    isInUseHarness: Boolean,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    Column(
        modifier = Modifier
            .defaultMinSize(minHeight = 40.dp)
            .clip(RoundedCornerShape(topStart = RadiusMD, topEnd = RadiusMD))
            .clickable(role = Role.Tab, onClick = onClick)
            .padding(horizontal = Space2),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        Row(
            modifier = Modifier.padding(vertical = Space2),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(Space1),
        ) {
            Text(
                text = label,
                color = if (browsingSelected) colors.text else colors.textMuted,
                style = MaterialTheme.typography.labelMedium,
                fontWeight = if (browsingSelected) FontWeight.SemiBold else FontWeight.Normal,
                maxLines = 1,
                softWrap = false,
            )
            if (isInUseHarness) {
                Box(
                    modifier = Modifier
                        .size(4.dp)
                        .clip(CircleShape)
                        .background(colors.accent),
                )
            }
        }
        Box(
            modifier = Modifier
                .width(36.dp)
                .height(2.dp)
                .background(if (browsingSelected) colors.accent else Color.Transparent),
        )
    }
}

@Composable
private fun ModelCatalogRow(
    harnessKind: String,
    model: ModelInfo,
    showHarnessBadge: Boolean,
    isInUse: Boolean,
    isStarred: Boolean,
    onToggleStar: () -> Unit,
    onSelect: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(RadiusMD))
            .clickable(role = Role.Button, onClick = onSelect),
        shape = RoundedCornerShape(RadiusMD),
        color = if (isInUse) tokens.menuSelectedBg else Color.Transparent,
        border = BorderStroke(
            width = 1.dp,
            color = if (isInUse) tokens.activeBorder else tokens.hairlineBorder,
        ),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 48.dp)
                .padding(start = Space1, end = Space3, top = Space1, bottom = Space1),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(Space1),
        ) {
            IconButton(
                onClick = onToggleStar,
                modifier = Modifier.size(44.dp),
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
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(SpaceHair),
            ) {
                Text(
                    text = model.displayName.ifBlank { model.id },
                    color = colors.text,
                    style = MaterialTheme.typography.bodyMedium,
                    fontWeight = if (isInUse) FontWeight.SemiBold else FontWeight.Normal,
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
            if (isInUse) {
                SkeinPill(
                    label = skeinString(SkeinStr.model_in_use_badge),
                    accentColor = colors.accent,
                )
            }
        }
    }
}

@Composable
private fun CatalogStatusPlaceholder(
    message: String,
    detail: String,
    accentColor: Color,
    onRefresh: () -> Unit,
) {
    val colors = SkeinTheme.colors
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
            style = MaterialTheme.typography.titleSmall,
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
        OutlinedButton(
            onClick = onRefresh,
            modifier = Modifier.defaultMinSize(minHeight = 44.dp),
            shape = RoundedCornerShape(RadiusMD),
            border = BorderStroke(1.dp, colors.borderControl),
            colors = skeinOutlinedButtonColors(contentColor = colors.text),
        ) {
            Text(
                text = skeinString(SkeinStr.model_refresh_btn),
                style = MaterialTheme.typography.labelMedium,
            )
        }
    }
}

@Composable
private fun EffortSliderSection(
    efforts: List<String>,
    selectedEffort: String,
    onSelectEffort: (String) -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val haptics = LocalHapticFeedback.current
    val activeColor = effortLevelColor(selectedEffort, tokens)

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .height(EFFORT_SECTION_HEIGHT),
        verticalArrangement = Arrangement.SpaceBetween,
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Text(
                text = skeinString(SkeinStr.model_reasoning_label),
                color = colors.textMuted,
                style = MaterialTheme.typography.labelMedium,
            )
            if (selectedEffort.isNotBlank()) {
                SkeinPill(
                    label = localizedEffortLabel(selectedEffort),
                    accentColor = activeColor,
                    monospace = true,
                )
            }
        }

        // Opaque sliderTrackBg track with crisp tactile effort segments
        Surface(
            modifier = Modifier
                .fillMaxWidth()
                .height(42.dp),
            shape = RoundedCornerShape(RadiusLG),
            color = tokens.sliderTrackBg,
            border = BorderStroke(1.dp, tokens.hairlineBorder),
        ) {
            Row(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(Space1),
                horizontalArrangement = Arrangement.spacedBy(Space1),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                efforts.forEach { level ->
                    val isSelected = level.equals(selectedEffort, ignoreCase = true)
                    val levelTint = effortLevelColor(level, tokens)
                    val segmentBg = if (isSelected) {
                        lerp(tokens.sliderTrackBg, levelTint, 0.22f)
                    } else {
                        Color.Transparent
                    }
                    Surface(
                        modifier = Modifier
                            .weight(1f)
                            .fillMaxHeight()
                            .clip(RoundedCornerShape(RadiusMD))
                            .clickable(role = Role.RadioButton) {
                                haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                onSelectEffort(level)
                            },
                        shape = RoundedCornerShape(RadiusMD),
                        color = segmentBg,
                        border = if (isSelected) BorderStroke(1.dp, levelTint) else null,
                    ) {
                        Box(
                            modifier = Modifier.fillMaxSize(),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                text = localizedEffortLabel(level),
                                color = if (isSelected) levelTint else colors.textMuted,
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
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = RoundedCornerShape(RadiusLG),
        color = colors.surfaceInset,
        border = BorderStroke(1.dp, tokens.hairlineBorder),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 42.dp)
                .padding(horizontal = Space2),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(SpaceTight),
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
                        style = MaterialTheme.typography.bodySmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                BasicTextField(
                    value = query,
                    onValueChange = onQueryChanged,
                    singleLine = true,
                    textStyle = MaterialTheme.typography.bodySmall.copy(color = colors.text),
                    cursorBrush = SolidColor(colors.accent),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            if (query.isNotEmpty()) {
                IconButton(
                    onClick = { onQueryChanged("") },
                    modifier = Modifier.size(32.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Close,
                        contentDescription = skeinString(SkeinStr.common_clear),
                        tint = colors.textMuted,
                        modifier = Modifier.size(14.dp),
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

fun detectAutocompleteTrigger(text: String): AutocompleteTrigger {
    if (text.isEmpty()) return AutocompleteTrigger(AutocompleteKind.NONE, "", 0, 0)
    // Line-start slash command: `/query` with no whitespace after it
    if (text.startsWith("/") && !text.any { it.isWhitespace() }) {
        return AutocompleteTrigger(
            kind = AutocompleteKind.COMMANDS,
            query = text.drop(1),
            tokenStart = 0,
            tokenEnd = text.length,
        )
    }
    // Trailing @file mention token
    val lastSpace = text.indexOfLast { it.isWhitespace() }
    val tokenStart = lastSpace + 1
    val token = text.substring(tokenStart)
    if (token.startsWith("@")) {
        return AutocompleteTrigger(
            kind = AutocompleteKind.FILES,
            query = token.drop(1),
            tokenStart = tokenStart,
            tokenEnd = text.length,
        )
    }
    return AutocompleteTrigger(AutocompleteKind.NONE, "", 0, 0)
}

internal data class FileAutocompleteCandidate(
    val path: String,
    val modified: Boolean,
)

internal fun rankFileAutocompleteCandidates(
    worktreeFiles: List<String>,
    modifiedFiles: Set<String>,
    query: String,
    limit: Int = 30,
): List<FileAutocompleteCandidate> {
    val allPaths = LinkedHashSet<String>()
    modifiedFiles.forEach { if (it.isNotBlank()) allPaths += it }
    worktreeFiles.forEach { if (it.isNotBlank()) allPaths += it }
    val q = query.trim().lowercase()
    val filtered = allPaths.mapNotNull { p ->
        val norm = p.replace('\\', '/')
        val score = fuzzyMatchScore(norm, q) ?: return@mapNotNull null
        val isMod = p in modifiedFiles || norm in modifiedFiles
        Triple(FileAutocompleteCandidate(p, isMod), isMod, score)
    }
    return filtered
        .sortedWith(
            compareByDescending<Triple<FileAutocompleteCandidate, Boolean, Int>> { it.second }
                .thenByDescending { it.third }
                .thenBy { it.first.path },
        )
        .take(limit)
        .map { it.first }
}

private fun fuzzyMatchScore(path: String, queryLower: String): Int? {
    if (queryLower.isEmpty()) return 10
    val lower = path.lowercase()
    val base = lower.substringAfterLast('/')
    if (base == queryLower) return 100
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
) {
    if (trigger.kind == AutocompleteKind.NONE) return
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens

    Surface(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = Space3),
        shape = RoundedCornerShape(RadiusCard),
        color = tokens.popoverBg,
        border = BorderStroke(1.dp, tokens.hairlineBorder),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(vertical = Space1),
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = Space3, vertical = Space1),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = skeinString(
                        if (trigger.kind == AutocompleteKind.FILES) {
                            SkeinStr.autocomplete_files_title
                        } else {
                            SkeinStr.autocomplete_commands_title
                        },
                    ),
                    color = colors.textMuted,
                    style = SkeinTypographyTokens.monoSmall,
                    fontWeight = FontWeight.SemiBold,
                )
                IconButton(
                    onClick = onDismiss,
                    modifier = Modifier.size(28.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Close,
                        contentDescription = skeinString(SkeinStr.common_close),
                        tint = colors.textMuted,
                        modifier = Modifier.size(14.dp),
                    )
                }
            }

            when (trigger.kind) {
                AutocompleteKind.FILES -> {
                    val matches = remember(worktreeFiles, modifiedFiles, trigger.query) {
                        rankFileAutocompleteCandidates(worktreeFiles, modifiedFiles, trigger.query)
                    }
                    if (matches.isEmpty()) {
                        Text(
                            text = skeinString(SkeinStr.autocomplete_no_files),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodySmall,
                            modifier = Modifier.padding(horizontal = Space3, vertical = Space2),
                        )
                    } else {
                        LazyColumn(
                            modifier = Modifier
                                .fillMaxWidth()
                                .heightIn(max = 180.dp),
                            contentPadding = PaddingValues(horizontal = Space2, vertical = Space1),
                            verticalArrangement = Arrangement.spacedBy(SpaceHair),
                        ) {
                            items(matches, key = { "ac-file-${it.path}" }) { item ->
                                val base = item.path.substringAfterLast('/')
                                val dir = item.path.substringBeforeLast('/', "")
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .defaultMinSize(minHeight = 44.dp)
                                        .clip(RoundedCornerShape(RadiusSM))
                                        .clickable(role = Role.Button) { onSelectFile(item.path) }
                                        .padding(horizontal = Space2, vertical = Space1),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(Space2),
                                ) {
                                    Column(modifier = Modifier.weight(1f)) {
                                        Text(
                                            text = base,
                                            color = colors.text,
                                            style = SkeinTypographyTokens.monoMedium,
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
                                    if (item.modified) {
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

                AutocompleteKind.COMMANDS -> {
                    val q = trigger.query.trim()
                    val matches = remember(commands, q) {
                        if (q.isEmpty()) commands
                        else commands.filter { cmd ->
                            cmd.name.contains(q, ignoreCase = true) ||
                                cmd.description.contains(q, ignoreCase = true)
                        }
                    }
                    if (matches.isEmpty()) {
                        Text(
                            text = skeinString(SkeinStr.autocomplete_no_commands),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodySmall,
                            modifier = Modifier.padding(horizontal = Space3, vertical = Space2),
                        )
                    } else {
                        LazyColumn(
                            modifier = Modifier
                                .fillMaxWidth()
                                .heightIn(max = 180.dp),
                            contentPadding = PaddingValues(horizontal = Space2, vertical = Space1),
                            verticalArrangement = Arrangement.spacedBy(SpaceHair),
                        ) {
                            items(matches, key = { "ac-cmd-${it.name}-${it.source}" }) { cmd ->
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .defaultMinSize(minHeight = 44.dp)
                                        .clip(RoundedCornerShape(RadiusSM))
                                        .clickable(role = Role.Button) { onSelectCommand(cmd) }
                                        .padding(horizontal = Space2, vertical = Space1),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(Space2),
                                ) {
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
                                            color = colors.accent,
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

                AutocompleteKind.NONE -> Unit
            }
        }
    }
}
