package io.github.xinghe98.skein.ui.screens.review

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.background
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Comment
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.FolderOpen
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.DiffFileStat
import io.github.xinghe98.skein.protocol.OrderedDiffFile
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.state.DiffOrderMode
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.DiffStatsText
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.ZeronEmptyState
import io.github.xinghe98.skein.ui.components.ZeronIconTile
import io.github.xinghe98.skein.ui.components.ZeronSectionHeader
import io.github.xinghe98.skein.ui.components.ZeronSegmentedGroup
import io.github.xinghe98.skein.ui.components.ZeronSegmentedRow
import io.github.xinghe98.skein.ui.components.ZeronSlidingPillBar
import io.github.xinghe98.skein.ui.components.ZeronTonalCircleButton
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTokens
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.zeronPressScale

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
    val reducedMotion = rememberReducedMotion()

    val session = remember(uiState.sessions, sessionId) {
        uiState.sessions.firstOrNull { it.id == sessionId }
    }
    val hostId = session?.hostId.orEmpty()
    val diff = uiState.diffForSession(sessionId)
    val worktreeId = diff?.worktreeId?.ifBlank { session?.worktreeId.orEmpty() }
        ?: session?.worktreeId.orEmpty()
    val canRefresh = hostId.isNotBlank() && worktreeId.isNotBlank()

    var searchQuery by rememberSaveable(sessionId) { mutableStateOf("") }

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

    val filteredFiles = remember(orderedFiles, searchQuery) {
        val q = searchQuery.trim()
        if (q.isEmpty()) {
            orderedFiles
        } else {
            orderedFiles.filter { it.stat.path.contains(q, ignoreCase = true) }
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
        // CircleShape tonal search bar + Smart | A-Z sliding switcher + Refresh
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 14.dp, vertical = 8.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Surface(
                shape = CircleShape,
                color = MaterialTheme.colorScheme.surfaceContainerHigh,
                modifier = Modifier
                    .fillMaxWidth()
                    .height(44.dp),
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(start = 14.dp, end = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Search,
                        contentDescription = null,
                        tint = colors.textMuted,
                        modifier = Modifier.size(18.dp),
                    )
                    Box(
                        modifier = Modifier.weight(1f),
                        contentAlignment = Alignment.CenterStart,
                    ) {
                        if (searchQuery.isEmpty()) {
                            Text(
                                text = skeinString(SkeinStr.common_search),
                                style = MaterialTheme.typography.bodyMedium,
                                color = colors.textMuted,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        BasicTextField(
                            value = searchQuery,
                            onValueChange = { searchQuery = it },
                            singleLine = true,
                            textStyle = MaterialTheme.typography.bodyMedium.copy(color = colors.text),
                            cursorBrush = SolidColor(colors.accent),
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                    if (searchQuery.isNotEmpty()) {
                        ZeronTonalCircleButton(
                            icon = Icons.Outlined.Close,
                            contentDescription = skeinString(SkeinStr.common_clear),
                            onClick = { searchQuery = "" },
                            size = 32.dp,
                            iconSize = 16.dp,
                            containerColor = colors.surfaceInset,
                            contentColor = colors.textMuted,
                        )
                    }
                }
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                val modes = listOf(DiffOrderMode.SMART, DiffOrderMode.ALPHA)
                ZeronSlidingPillBar(
                    labels = listOf(
                        skeinString(SkeinStr.diff_order_smart),
                        skeinString(SkeinStr.diff_order_alpha),
                    ),
                    selectedIndex = modes.indexOf(uiState.diffOrder).coerceAtLeast(0),
                    onSelect = { idx -> actions.onSetDiffOrder(modes[idx]) },
                    height = 38.dp,
                    modifier = Modifier.weight(1f),
                )

                SkeinPill(
                    label = filteredFiles.size.toString(),
                    accentColor = colors.accent,
                    monospace = true,
                )

                if (canRefresh) {
                    ZeronTonalCircleButton(
                        icon = Icons.Outlined.Refresh,
                        contentDescription = skeinString(SkeinStr.common_refresh),
                        onClick = { actions.onRefreshDiff(hostId, worktreeId) },
                        size = 38.dp,
                        iconSize = 18.dp,
                    )
                }
            }
        }

        if (filteredFiles.isEmpty()) {
            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
                contentAlignment = Alignment.Center,
            ) {
                ZeronEmptyState(
                    icon = Icons.Outlined.FolderOpen,
                    title = skeinString(SkeinStr.thread_tab_files),
                    body = skeinString(SkeinStr.files_empty_hint),
                    action = if (canRefresh && searchQuery.isBlank()) {
                        {
                            val refreshInteraction = remember { MutableInteractionSource() }
                            Surface(
                                onClick = { actions.onRefreshDiff(hostId, worktreeId) },
                                interactionSource = refreshInteraction,
                                shape = CircleShape,
                                color = MaterialTheme.colorScheme.surfaceContainerHigh,
                                contentColor = colors.text,
                                modifier = Modifier
                                    .defaultMinSize(minHeight = 42.dp)
                                    .zeronPressScale(refreshInteraction, pressedScale = 0.96f),
                            ) {
                                Row(
                                    modifier = Modifier.padding(horizontal = 16.dp, vertical = 10.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                                ) {
                                    Icon(
                                        imageVector = Icons.Outlined.Refresh,
                                        contentDescription = null,
                                        modifier = Modifier.size(16.dp),
                                    )
                                    Text(
                                        text = skeinString(SkeinStr.common_refresh),
                                        style = MaterialTheme.typography.labelLarge,
                                        maxLines = 1,
                                        softWrap = false,
                                    )
                                }
                            }
                        }
                    } else {
                        null
                    },
                )
            }
        } else if (uiState.diffOrder == DiffOrderMode.SMART) {
            val coreFiles = remember(filteredFiles) {
                filteredFiles.filter { it.importance == ProtocolConstants.DIFF_IMPORTANCE_CORE }
            }
            val supportingFiles = remember(filteredFiles) {
                filteredFiles.filter {
                    it.importance != ProtocolConstants.DIFF_IMPORTANCE_CORE &&
                        it.importance != ProtocolConstants.DIFF_IMPORTANCE_MUTED
                }
            }
            val mutedFiles = remember(filteredFiles) {
                filteredFiles.filter { it.importance == ProtocolConstants.DIFF_IMPORTANCE_MUTED }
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
                contentPadding = PaddingValues(bottom = 16.dp),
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
                        ZeronSectionHeader(
                            title = tierLabel,
                            count = entries.size,
                            accentColor = tierAccent,
                            collapsed = !isExpanded,
                            onToggle = { collapsedTiers[tierKey] = isExpanded },
                        )
                    }

                    item(key = "tier-group-$tierKey") {
                        AnimatedVisibility(
                            visible = isExpanded,
                            enter = SkeinMotion.expandEnter(reducedMotion),
                            exit = SkeinMotion.collapseExit(reducedMotion),
                        ) {
                            ZeronSegmentedGroup(
                                count = entries.size,
                                horizontalPadding = 12.dp,
                                outerRadius = 22.dp,
                                innerRadius = 6.dp,
                            ) { idx, shape ->
                                val entry = entries[idx]
                                DiffFileSegmentedRow(
                                    entry = entry,
                                    shape = shape,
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
            }
        } else {
            LazyColumn(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
                contentPadding = PaddingValues(vertical = 8.dp),
            ) {
                item(key = "alpha-files-group") {
                    ZeronSegmentedGroup(
                        count = filteredFiles.size,
                        horizontalPadding = 12.dp,
                        outerRadius = 22.dp,
                        innerRadius = 6.dp,
                    ) { idx, shape ->
                        val entry = filteredFiles[idx]
                        DiffFileSegmentedRow(
                            entry = entry,
                            shape = shape,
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
}

@Composable
private fun DiffFileSegmentedRow(
    entry: OrderedDiffFile,
    shape: Shape,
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
    val statusNormalized = entry.stat.status.trim().uppercase().ifEmpty { "M" }
    val statusTint = when (statusNormalized) {
        "A" -> colors.badgeAddition
        "D" -> colors.badgeDeletion
        "R" -> colors.statusInfo
        else -> colors.accent
    }

    ZeronSegmentedRow(
        shape = shape,
        containerColor = if (hasOverlap) {
            lerp(SkeinTheme.zeronCardBg, colors.badgeWarning, 0.08f)
        } else {
            SkeinTheme.zeronCardBg
        },
        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp),
        onClick = onClick,
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Box(contentAlignment = Alignment.BottomEnd) {
                ZeronIconTile(
                    icon = Icons.Outlined.Description,
                    tint = statusTint,
                    size = 38.dp,
                    iconSize = 18.dp,
                    cornerRadius = 12.dp,
                )
                Box(
                    modifier = Modifier
                        .size(8.dp)
                        .clip(CircleShape)
                        .background(statusTint),
                )
            }

            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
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
