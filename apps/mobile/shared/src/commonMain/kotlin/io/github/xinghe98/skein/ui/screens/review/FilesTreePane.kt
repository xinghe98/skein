package io.github.xinghe98.skein.ui.screens.review

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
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
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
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
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.DiffFileStat
import io.github.xinghe98.skein.protocol.OrderedDiffFile
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.state.DiffOrderMode
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.DiffStatsText
import io.github.xinghe98.skein.ui.components.SkeinCompactSurface
import io.github.xinghe98.skein.ui.components.SkeinEmptyState
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinSectionHeader
import io.github.xinghe98.skein.ui.components.SkeinSegmentedRow
import io.github.xinghe98.skein.ui.components.SkeinSlidingPillBar
import io.github.xinghe98.skein.ui.components.SkeinTonalCircleButton
import io.github.xinghe98.skein.ui.components.formatFileSizeBytes
import io.github.xinghe98.skein.ui.components.isOfficeDeliverableExtension
import io.github.xinghe98.skein.ui.components.skeinSegmentShape
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTokens
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

@Composable
fun FilesTreePane(
    sessionId: String,
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    onOpenFileInDiff: (String) -> Unit,
    modifier: Modifier = Modifier,
    onOpenBinaryArtifact: ((DiffFileStat) -> Unit)? = null,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()

    val session = remember(uiState.sessions, uiState.archivedSessions, sessionId) {
        uiState.findSession(sessionId)
    }
    val project = remember(uiState.projects, session?.projectId) {
        uiState.projects.firstOrNull { it.id == session?.projectId }
    }
    val isGitProject = project?.isGit != false
    if (!isGitProject) {
        Box(
            modifier = modifier
                .fillMaxSize()
                .background(colors.background),
        )
        return
    }
    val workspaceKind = project?.effectiveWorkspaceKind ?: ProtocolConstants.WORKSPACE_KIND_GIT
    val hostId = uiState.resolveHostId(session?.hostId.orEmpty())
    val projectId = session?.projectId.orEmpty()
    val diff = uiState.diffForSession(sessionId)
    val worktreeId = diff?.worktreeId?.ifBlank { session?.worktreeId.orEmpty() }
        ?: session?.worktreeId.orEmpty()
    val canRefresh = hostId.isNotBlank() && worktreeId.isNotBlank()

    var searchQuery by rememberSaveable(sessionId) { mutableStateOf("") }
    var previewArtifactPath by rememberSaveable(sessionId) { mutableStateOf<String?>(null) }

    val handleFileTap: (DiffFileStat) -> Unit = { stat ->
        if (stat.binary || isOfficeDeliverableExtension(stat.path)) {
            if (onOpenBinaryArtifact != null) {
                onOpenBinaryArtifact(stat)
            } else {
                previewArtifactPath = stat.path
            }
        } else {
            onOpenFileInDiff(stat.path)
        }
    }

    val currentParsePatch by rememberUpdatedState(actions.parseUnifiedPatch)
    val fileStats by produceState(
        initialValue = diff?.files.orEmpty(),
        diff?.files,
        diff?.patch,
    ) {
        val explicit = diff?.files.orEmpty()
        if (explicit.isNotEmpty()) {
            value = explicit
            return@produceState
        }
        val patch = diff?.patch.orEmpty()
        if (patch.isBlank()) {
            value = emptyList()
            return@produceState
        }
        value = withContext(Dispatchers.Default) {
            runCatching {
                currentParsePatch(patch).map { pf ->
                    DiffFileStat(
                        path = pf.path,
                        oldPath = pf.oldPath,
                        status = pf.status,
                        additions = pf.additions,
                        deletions = pf.deletions,
                    )
                }
            }.getOrDefault(emptyList())
        }
    }

    val orderedFiles = remember(fileStats, uiState.diffOrder, workspaceKind) {
        if (fileStats.isEmpty()) {
            emptyList()
        } else {
            val fromBridge = actions.onOrderDiffFilesForWorkspace(fileStats, uiState.diffOrder, workspaceKind)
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
        // Compact iOS search bar + inline refresh & Smart | A-Z sliding switcher
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp, vertical = 4.dp),
            verticalArrangement = Arrangement.spacedBy(5.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Surface(
                    shape = RoundedCornerShape(8.dp),
                    color = colors.surfaceHover,
                    border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                    modifier = Modifier
                        .weight(1f)
                        .height(30.dp),
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxSize()
                            .padding(start = 8.dp, end = 4.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(5.dp),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.Search,
                            contentDescription = null,
                            tint = colors.textMuted,
                            modifier = Modifier.size(14.dp),
                        )
                        Box(
                            modifier = Modifier.weight(1f),
                            contentAlignment = Alignment.CenterStart,
                        ) {
                            if (searchQuery.isEmpty()) {
                                Text(
                                    text = skeinString(SkeinStr.common_search),
                                    style = MaterialTheme.typography.bodySmall.copy(
                                        fontSize = 12.5.sp,
                                        lineHeight = 16.sp,
                                    ),
                                    color = colors.textMuted,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                            BasicTextField(
                                value = searchQuery,
                                onValueChange = { searchQuery = it },
                                singleLine = true,
                                textStyle = MaterialTheme.typography.bodySmall.copy(
                                    fontSize = 12.5.sp,
                                    lineHeight = 16.sp,
                                    color = colors.text,
                                ),
                                cursorBrush = SolidColor(colors.activeControlTint),
                                modifier = Modifier.fillMaxWidth(),
                            )
                        }
                        if (searchQuery.isNotEmpty()) {
                            SkeinTonalCircleButton(
                                icon = Icons.Outlined.Close,
                                contentDescription = skeinString(SkeinStr.common_clear),
                                onClick = { searchQuery = "" },
                                size = 22.dp,
                                iconSize = 13.dp,
                                containerColor = Color.Transparent,
                                contentColor = colors.textMuted,
                            )
                        }
                    }
                }

                if (canRefresh) {
                    SkeinTonalCircleButton(
                        icon = Icons.Outlined.Refresh,
                        contentDescription = skeinString(SkeinStr.common_refresh),
                        onClick = { actions.onRefreshDiff(hostId, worktreeId) },
                        size = 28.dp,
                        iconSize = 14.dp,
                    )
                }
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                val modes = listOf(DiffOrderMode.SMART, DiffOrderMode.ALPHA)
                SkeinSlidingPillBar(
                    labels = listOf(
                        skeinString(SkeinStr.diff_order_smart),
                        skeinString(SkeinStr.diff_order_alpha),
                    ),
                    selectedIndex = modes.indexOf(uiState.diffOrder).coerceAtLeast(0),
                    onSelect = { idx -> actions.onSetDiffOrder(modes[idx]) },
                    height = 26.dp,
                    modifier = Modifier.width(156.dp),
                )

                Text(
                    text = filteredFiles.size.toString(),
                    color = colors.textMuted,
                    style = SkeinTypographyTokens.monoSmall.copy(
                        fontSize = 11.sp,
                        lineHeight = 14.sp,
                    ),
                    maxLines = 1,
                    softWrap = false,
                )
            }
        }

        if (filteredFiles.isEmpty()) {
            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
                contentAlignment = Alignment.Center,
            ) {
                SkeinEmptyState(
                    icon = Icons.Outlined.FolderOpen,
                    title = skeinString(SkeinStr.thread_tab_files),
                    body = skeinString(SkeinStr.files_empty_hint),
                    action = if (canRefresh && searchQuery.isBlank()) {
                        {
                            SkeinCompactSurface(
                                onClick = { actions.onRefreshDiff(hostId, worktreeId) },
                                shape = RoundedCornerShape(8.dp),
                                color = tokens.secondaryBtnBg,
                                contentColor = colors.text,
                                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                            ) {
                                Row(
                                    modifier = Modifier
                                        .defaultMinSize(minHeight = 28.dp)
                                        .padding(horizontal = 10.dp, vertical = 4.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                                ) {
                                    Icon(
                                        imageVector = Icons.Outlined.Refresh,
                                        contentDescription = null,
                                        modifier = Modifier.size(13.dp),
                                    )
                                    Text(
                                        text = skeinString(SkeinStr.common_refresh),
                                        style = MaterialTheme.typography.labelMedium.copy(
                                            fontSize = 12.sp,
                                            lineHeight = 15.sp,
                                        ),
                                        fontWeight = FontWeight.Medium,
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
                        SkeinSectionHeader(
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
                            FilesInsetGroup(
                                count = entries.size,
                                horizontalPadding = 12.dp,
                                outerRadius = 10.dp,
                            ) { idx, shape ->
                                val entry = entries[idx]
                                DiffFileSegmentedRow(
                                    entry = entry,
                                    shape = shape,
                                    showImportanceTag = false,
                                    mutedStyle = isMutedTier,
                                    annotationCount = notesCountByFile[entry.stat.path] ?: 0,
                                    hasOverlap = entry.stat.path in overlapPaths,
                                    showBottomDivider = idx < entries.lastIndex,
                                    onClick = { handleFileTap(entry.stat) },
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
                contentPadding = PaddingValues(vertical = 6.dp),
            ) {
                item(key = "alpha-files-group") {
                    FilesInsetGroup(
                        count = filteredFiles.size,
                        horizontalPadding = 12.dp,
                        outerRadius = 10.dp,
                    ) { idx, shape ->
                        val entry = filteredFiles[idx]
                        DiffFileSegmentedRow(
                            entry = entry,
                            shape = shape,
                            showImportanceTag = true,
                            mutedStyle = entry.importance == ProtocolConstants.DIFF_IMPORTANCE_MUTED,
                            annotationCount = notesCountByFile[entry.stat.path] ?: 0,
                            hasOverlap = entry.stat.path in overlapPaths,
                            showBottomDivider = idx < filteredFiles.lastIndex,
                            onClick = { handleFileTap(entry.stat) },
                        )
                    }
                }
            }
        }
    }

    val activePreviewPath = previewArtifactPath
    if (activePreviewPath != null && hostId.isNotBlank()) {
        WorkspaceArtifactPreviewModal(
            hostId = hostId,
            projectId = projectId,
            worktreeId = worktreeId,
            filePath = activePreviewPath,
            uiState = uiState,
            actions = actions,
            onDismiss = {
                previewArtifactPath = null
                actions.onClearTablePreview()
            },
        )
    }
}

@Composable
private fun FilesInsetGroup(
    count: Int,
    horizontalPadding: Dp = 12.dp,
    outerRadius: Dp = 10.dp,
    item: @Composable (index: Int, shape: Shape) -> Unit,
) {
    if (count <= 0) return
    val tokens = SkeinTheme.tokens
    val groupShape = RoundedCornerShape(outerRadius)
    Surface(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = horizontalPadding)
            .clip(groupShape),
        shape = groupShape,
        color = SkeinTheme.cardBg,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            for (i in 0 until count) {
                item(i, skeinSegmentShape(i, count, outer = outerRadius, inner = 0.dp))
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
    showBottomDivider: Boolean,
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

    SkeinSegmentedRow(
        shape = shape,
        containerColor = if (hasOverlap) {
            lerp(SkeinTheme.cardBg, colors.badgeWarning, 0.08f)
        } else {
            SkeinTheme.cardBg
        },
        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
        showBottomDivider = showBottomDivider,
        dividerStartIndent = 38.dp,
        onClick = onClick,
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Box(
                modifier = Modifier.size(24.dp),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    imageVector = Icons.Outlined.Description,
                    contentDescription = null,
                    tint = secondaryTextColor,
                    modifier = Modifier.size(15.dp),
                )
                Box(
                    modifier = Modifier
                        .align(Alignment.BottomEnd)
                        .size(6.dp)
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
                        style = MaterialTheme.typography.titleSmall.copy(
                            fontSize = 13.sp,
                            lineHeight = 17.sp,
                        ),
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
                            modifier = Modifier.size(13.dp),
                        )
                    }
                }
                if (dirPath.isNotEmpty()) {
                    Text(
                        text = truncatePathMiddle(dirPath, maxChars = 44),
                        color = secondaryTextColor,
                        style = SkeinTypographyTokens.monoSmall.copy(
                            fontSize = 11.sp,
                            lineHeight = 14.sp,
                        ),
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
                    color = tokens.secondaryBtnBg,
                    border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                ) {
                    Row(
                        modifier = Modifier.padding(horizontal = 5.dp, vertical = 2.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(3.dp),
                    ) {
                        Icon(
                            imageVector = Icons.AutoMirrored.Outlined.Comment,
                            contentDescription = null,
                            tint = colors.textMuted,
                            modifier = Modifier.size(10.dp),
                        )
                        Text(
                            text = annotationCount.toString(),
                            color = colors.text,
                            style = SkeinTypographyTokens.monoSmall.copy(fontSize = 10.5.sp),
                        )
                    }
                }
            }

            val isBinaryOrOffice = entry.stat.binary || isOfficeDeliverableExtension(entry.stat.path)
            if (isBinaryOrOffice) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    val catBadge = if (entry.stat.category.isNotBlank()) {
                        artifactCategoryLabel(entry.stat.category)
                    } else {
                        skeinString(SkeinStr.artifacts_binary_badge)
                    }
                    SkeinPill(
                        label = catBadge,
                        accentColor = colors.activeControlTint,
                    )
                    if (entry.stat.sizeBytes > 0L) {
                        Text(
                            text = formatFileSizeBytes(entry.stat.sizeBytes),
                            color = colors.textMuted,
                            style = SkeinTypographyTokens.monoSmall.copy(fontSize = 10.5.sp),
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }
            } else {
                DiffStatsText(
                    additions = entry.stat.additions,
                    deletions = entry.stat.deletions,
                )
            }
        }
    }
}
