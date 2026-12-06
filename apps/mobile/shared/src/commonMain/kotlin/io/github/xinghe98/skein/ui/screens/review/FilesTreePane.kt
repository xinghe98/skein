package io.github.xinghe98.skein.ui.screens.review

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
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
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Comment
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.protocol.DiffFileStat
import io.github.xinghe98.skein.protocol.OrderedDiffFile
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.state.DiffOrderMode
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.DiffStatsText
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.skeinOutlinedButtonColors
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTokens
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens

@Composable
fun FilesTreePane(
    sessionId: String,
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    onOpenFileInDiff: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens

    val session = remember(uiState.sessions, sessionId) {
        uiState.sessions.firstOrNull { it.id == sessionId }
    }
    val hostId = session?.hostId.orEmpty()
    val diff = uiState.diffForSession(sessionId)
    val worktreeId = diff?.worktreeId?.ifBlank { session?.worktreeId.orEmpty() }
        ?: session?.worktreeId.orEmpty()
    val canRefresh = hostId.isNotBlank() && worktreeId.isNotBlank()

    val fileStats = remember(diff?.files, diff?.patch) {
        val explicit = diff?.files.orEmpty()
        if (explicit.isNotEmpty()) {
            explicit
        } else {
            actions.parseUnifiedPatch(diff?.patch.orEmpty()).map { pf ->
                DiffFileStat(
                    path = pf.path,
                    oldPath = pf.oldPath,
                    status = pf.status,
                    additions = pf.additions,
                    deletions = pf.deletions,
                )
            }
        }
    }

    val orderedFiles = remember(fileStats, uiState.diffOrder) {
        if (fileStats.isEmpty()) {
            emptyList()
        } else {
            val fromBridge = actions.orderDiffFiles(fileStats, uiState.diffOrder)
            if (fromBridge.isNotEmpty()) {
                fromBridge
            } else {
                val sorted = if (uiState.diffOrder == DiffOrderMode.ALPHA) {
                    fileStats.sortedBy { it.path }
                } else {
                    fileStats
                }
                sorted.mapIndexed { idx, stat ->
                    OrderedDiffFile(
                        originalIdx = idx,
                        stat = stat,
                        importance = ProtocolConstants.DIFF_IMPORTANCE_SUPPORTING,
                    )
                }
            }
        }
    }

    val notesCountByFile = remember(uiState.pendingAnnotationsBySession, sessionId) {
        uiState.pendingAnnotationsBySession[sessionId].orEmpty().groupingBy { it.filePath }.eachCount()
    }
    val overlapPaths = remember(uiState.peerOverlaps, uiState.sessions, sessionId) {
        uiState.overlapsForSession(sessionId).map { it.filePath }.toSet()
    }

    val collapsedTiers = remember(sessionId) {
        mutableStateMapOf<String, Boolean>()
    }

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(colors.background),
    ) {
        // Top sorting capsule [Smart | A–Z] + total file badge + refresh
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(colors.surface)
                .padding(horizontal = SkeinTokens.Space3, vertical = SkeinTokens.Space2),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(SkeinTokens.Space2),
        ) {
            DiffOrderToggleCapsule(
                selectedMode = uiState.diffOrder,
                onSelectMode = actions.onSetDiffOrder,
            )

            SkeinPill(
                label = orderedFiles.size.toString(),
                accentColor = colors.accent,
                monospace = true,
            )

            Spacer(modifier = Modifier.weight(1f))

            if (canRefresh) {
                IconButton(
                    onClick = { actions.onRefreshDiff(hostId, worktreeId) },
                    modifier = Modifier.defaultMinSize(minWidth = 44.dp, minHeight = 44.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Refresh,
                        contentDescription = skeinString(SkeinStr.common_refresh),
                        tint = colors.text,
                        modifier = Modifier.size(18.dp),
                    )
                }
            }
        }

        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(1.dp)
                .background(tokens.hairlineBorder),
        )

        if (orderedFiles.isEmpty()) {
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
                        text = skeinString(SkeinStr.files_empty_hint),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodyMedium,
                    )
                    if (canRefresh) {
                        OutlinedButton(
                            onClick = { actions.onRefreshDiff(hostId, worktreeId) },
                            modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                            shape = RoundedCornerShape(SkeinTokens.RadiusLG),
                            border = BorderStroke(1.dp, colors.borderControl),
                            colors = skeinOutlinedButtonColors(contentColor = colors.text),
                        ) {
                            Icon(
                                imageVector = Icons.Outlined.Refresh,
                                contentDescription = null,
                                modifier = Modifier.size(16.dp),
                            )
                            Spacer(modifier = Modifier.width(SkeinTokens.SpaceTight))
                            Text(
                                text = skeinString(SkeinStr.common_refresh),
                                style = MaterialTheme.typography.labelMedium,
                                maxLines = 1,
                                softWrap = false,
                            )
                        }
                    }
                }
            }
        } else if (uiState.diffOrder == DiffOrderMode.SMART) {
            val coreFiles = remember(orderedFiles) {
                orderedFiles.filter { it.importance == ProtocolConstants.DIFF_IMPORTANCE_CORE }
            }
            val supportingFiles = remember(orderedFiles) {
                orderedFiles.filter {
                    it.importance != ProtocolConstants.DIFF_IMPORTANCE_CORE &&
                        it.importance != ProtocolConstants.DIFF_IMPORTANCE_MUTED
                }
            }
            val mutedFiles = remember(orderedFiles) {
                orderedFiles.filter { it.importance == ProtocolConstants.DIFF_IMPORTANCE_MUTED }
            }

            val tiers = listOf(
                Triple(
                    ProtocolConstants.DIFF_IMPORTANCE_CORE,
                    skeinString(SkeinStr.diff_tier_core),
                    coreFiles,
                ),
                Triple(
                    ProtocolConstants.DIFF_IMPORTANCE_SUPPORTING,
                    skeinString(SkeinStr.diff_tier_supporting),
                    supportingFiles,
                ),
                Triple(
                    ProtocolConstants.DIFF_IMPORTANCE_MUTED,
                    skeinString(SkeinStr.diff_tier_muted),
                    mutedFiles,
                ),
            ).filter { it.third.isNotEmpty() }

            LazyColumn(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
                contentPadding = PaddingValues(SkeinTokens.Space3),
                verticalArrangement = Arrangement.spacedBy(SkeinTokens.Space2),
            ) {
                tiers.forEach { (tierKey, tierLabel, entries) ->
                    val isExpanded = collapsedTiers[tierKey] != true
                    val isMutedTier = tierKey == ProtocolConstants.DIFF_IMPORTANCE_MUTED
                    val tierAccent = when (tierKey) {
                        ProtocolConstants.DIFF_IMPORTANCE_CORE -> colors.accent
                        ProtocolConstants.DIFF_IMPORTANCE_MUTED -> tokens.mutedFileText
                        else -> colors.statusInfo
                    }

                    item(key = "tier-header-$tierKey") {
                        FileTierHeader(
                            title = tierLabel,
                            count = entries.size,
                            accent = tierAccent,
                            expanded = isExpanded,
                            onToggle = { collapsedTiers[tierKey] = isExpanded },
                        )
                    }

                    if (isExpanded) {
                        items(entries, key = { "smart-${tierKey}-${it.stat.path}" }) { entry ->
                            DiffFileListItemCard(
                                entry = entry,
                                showImportanceTag = false,
                                mutedStyle = isMutedTier,
                                annotationCount = notesCountByFile[entry.stat.path] ?: 0,
                                hasOverlap = entry.stat.path in overlapPaths,
                                onClick = { onOpenFileInDiff(entry.stat.path) },
                            )
                        }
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
                items(orderedFiles, key = { "alpha-${it.stat.path}" }) { entry ->
                    DiffFileListItemCard(
                        entry = entry,
                        showImportanceTag = true,
                        mutedStyle = entry.importance == ProtocolConstants.DIFF_IMPORTANCE_MUTED,
                        annotationCount = notesCountByFile[entry.stat.path] ?: 0,
                        hasOverlap = entry.stat.path in overlapPaths,
                        onClick = { onOpenFileInDiff(entry.stat.path) },
                    )
                }
            }
        }
    }
}

@Composable
private fun DiffOrderToggleCapsule(
    selectedMode: DiffOrderMode,
    onSelectMode: (DiffOrderMode) -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        shape = RoundedCornerShape(SkeinTokens.RadiusPill),
        color = colors.surfaceInset,
        border = BorderStroke(1.dp, tokens.hairlineBorder),
    ) {
        Row(
            modifier = Modifier.padding(3.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            OrderSegmentButton(
                label = skeinString(SkeinStr.diff_order_smart),
                selected = selectedMode == DiffOrderMode.SMART,
                onClick = { onSelectMode(DiffOrderMode.SMART) },
            )
            OrderSegmentButton(
                label = skeinString(SkeinStr.diff_order_alpha),
                selected = selectedMode == DiffOrderMode.ALPHA,
                onClick = { onSelectMode(DiffOrderMode.ALPHA) },
            )
        }
    }
}

@Composable
private fun OrderSegmentButton(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    Surface(
        onClick = onClick,
        modifier = Modifier.defaultMinSize(minHeight = 38.dp),
        shape = RoundedCornerShape(SkeinTokens.RadiusPill),
        color = if (selected) lerp(colors.surface, colors.accent, 0.16f) else Color.Transparent,
        border = if (selected) BorderStroke(1.dp, colors.accent.copy(alpha = 0.65f)) else null,
    ) {
        Box(
            modifier = Modifier.padding(horizontal = SkeinTokens.Space3, vertical = SkeinTokens.SpaceTight),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = label,
                color = if (selected) colors.accent else colors.textMuted,
                style = MaterialTheme.typography.labelMedium,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                maxLines = 1,
                softWrap = false,
            )
        }
    }
}

@Composable
private fun FileTierHeader(
    title: String,
    count: Int,
    accent: Color,
    expanded: Boolean,
    onToggle: () -> Unit,
) {
    val tokens = SkeinTheme.tokens
    Surface(
        onClick = onToggle,
        modifier = Modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 44.dp),
        shape = RoundedCornerShape(SkeinTokens.RadiusLG),
        color = tokens.trayBg,
        border = BorderStroke(1.dp, tokens.hairlineBorder),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = SkeinTokens.Space3, vertical = SkeinTokens.Space2),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(SkeinTokens.Space2),
        ) {
            Icon(
                imageVector = if (expanded) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore,
                contentDescription = null,
                tint = accent,
                modifier = Modifier.size(18.dp),
            )
            Text(
                text = title,
                color = accent,
                style = MaterialTheme.typography.titleSmall,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            SkeinPill(
                label = count.toString(),
                accentColor = accent,
                monospace = true,
            )
        }
    }
}

@Composable
private fun DiffFileListItemCard(
    entry: OrderedDiffFile,
    showImportanceTag: Boolean,
    mutedStyle: Boolean,
    annotationCount: Int,
    hasOverlap: Boolean,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val path = entry.stat.path
    val baseName = remember(path) { fileBasename(path) }
    val dirPath = remember(path) { fileDirectory(path) }

    val primaryTextColor = if (mutedStyle) tokens.mutedFileText else colors.text
    val secondaryTextColor = if (mutedStyle) tokens.mutedFileText else colors.textMuted

    Surface(
        modifier = Modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 48.dp)
            .clickable(onClick = onClick),
        shape = RoundedCornerShape(SkeinTokens.RadiusXL),
        color = tokens.cardBg,
        border = BorderStroke(
            1.dp,
            if (hasOverlap) colors.badgeWarning.copy(alpha = 0.65f) else tokens.hairlineBorder,
        ),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = SkeinTokens.Space3, vertical = SkeinTokens.SpaceSnug),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(SkeinTokens.Space2),
        ) {
            DiffStatusBadge(status = entry.stat.status)

            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(SkeinTokens.SpaceHair),
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(SkeinTokens.SpaceTight),
                ) {
                    Text(
                        text = baseName,
                        color = primaryTextColor,
                        style = MaterialTheme.typography.titleSmall,
                        fontWeight = if (mutedStyle) FontWeight.Medium else FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                    if (hasOverlap) {
                        Icon(
                            imageVector = Icons.Outlined.WarningAmber,
                            contentDescription = null,
                            tint = colors.badgeWarning,
                            modifier = Modifier.size(14.dp),
                        )
                    }
                }
                if (dirPath.isNotEmpty()) {
                    Text(
                        text = truncatePathMiddle(dirPath, maxChars = 44),
                        color = secondaryTextColor,
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                if (showImportanceTag) {
                    val (tierLabel, tierColor) = when (entry.importance) {
                        ProtocolConstants.DIFF_IMPORTANCE_CORE ->
                            skeinString(SkeinStr.diff_tier_core) to colors.accent
                        ProtocolConstants.DIFF_IMPORTANCE_MUTED ->
                            skeinString(SkeinStr.diff_tier_muted) to tokens.mutedFileText
                        else ->
                            skeinString(SkeinStr.diff_tier_supporting) to colors.statusInfo
                    }
                    SkeinPill(
                        label = tierLabel,
                        accentColor = tierColor,
                    )
                }
            }

            if (annotationCount > 0) {
                Surface(
                    shape = CircleShape,
                    color = lerp(colors.surfaceInset, colors.accent, 0.16f),
                ) {
                    Row(
                        modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(3.dp),
                    ) {
                        Icon(
                            imageVector = Icons.AutoMirrored.Outlined.Comment,
                            contentDescription = null,
                            tint = colors.accent,
                            modifier = Modifier.size(11.dp),
                        )
                        Text(
                            text = annotationCount.toString(),
                            color = colors.accent,
                            style = SkeinTypographyTokens.monoSmall,
                        )
                    }
                }
            }

            DiffStatsText(
                additions = entry.stat.additions,
                deletions = entry.stat.deletions,
            )
        }
    }
}
