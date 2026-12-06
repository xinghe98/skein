package io.github.xinghe98.skein.ui.screens.review

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.IntrinsicSize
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
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Comment
import androidx.compose.material.icons.automirrored.outlined.Send
import androidx.compose.material.icons.automirrored.outlined.Undo
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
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
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.protocol.InlineAnnotation
import io.github.xinghe98.skein.protocol.ParsedDiffFile
import io.github.xinghe98.skein.protocol.ParsedDiffHunk
import io.github.xinghe98.skein.protocol.ParsedDiffLine
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.DiffStatsText
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.skeinOutlinedButtonColors
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTokens
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens

private data class ActiveNoteTarget(
    val filePath: String,
    val hunkIndex: Int,
    val side: String,
    val lineNo: Int,
    val lineIdxInHunk: Int,
)

@Composable
fun DiffReviewPane(
    sessionId: String,
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    selectedFilePath: String? = null,
    onSelectFilePath: (String?) -> Unit = {},
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val haptics = LocalHapticFeedback.current

    val session = remember(uiState.sessions, sessionId) {
        uiState.sessions.firstOrNull { it.id == sessionId }
    }
    val hostId = session?.hostId.orEmpty()
    val diff = uiState.diffForSession(sessionId)
    val worktreeId = diff?.worktreeId?.ifBlank { session?.worktreeId.orEmpty() }
        ?: session?.worktreeId.orEmpty()
    val canMutateWorktree = hostId.isNotBlank() && worktreeId.isNotBlank()

    val rawParsedFiles = remember(diff?.patch) {
        actions.parseUnifiedPatch(diff?.patch.orEmpty())
    }

    val parsedFiles = remember(rawParsedFiles, diff?.files, uiState.diffOrder) {
        val baseList = if (rawParsedFiles.isNotEmpty()) {
            rawParsedFiles
        } else {
            diff?.files.orEmpty().map { st ->
                ParsedDiffFile(
                    oldPath = st.oldPath,
                    newPath = st.path,
                    path = st.path,
                    status = st.status,
                    additions = st.additions,
                    deletions = st.deletions,
                )
            }
        }
        val stats = diff?.files.orEmpty()
        if (stats.isEmpty() || baseList.size <= 1) {
            baseList
        } else {
            val orderedPaths = actions.orderDiffFiles(stats, uiState.diffOrder).map { it.stat.path }
            if (orderedPaths.isEmpty()) {
                baseList
            } else {
                val rank = orderedPaths.withIndex().associate { (i, p) -> p to i }
                baseList.sortedWith(compareBy<ParsedDiffFile> { rank[it.path] ?: Int.MAX_VALUE })
            }
        }
    }

    val pendingAnnotations = uiState.pendingAnnotationsBySession[sessionId].orEmpty()
    val annotationsByFile = remember(pendingAnnotations) {
        pendingAnnotations.groupBy { it.filePath }
    }

    var activeNoteTarget by remember(sessionId) { mutableStateOf<ActiveNoteTarget?>(null) }
    var noteDraftText by rememberSaveable(sessionId) { mutableStateOf("") }
    var batchPromptText by rememberSaveable(sessionId) { mutableStateOf("") }

    val activeSelectedPath = remember(selectedFilePath, parsedFiles) {
        selectedFilePath?.takeIf { target -> parsedFiles.any { it.path == target } }
    }
    val displayedFiles = remember(parsedFiles, activeSelectedPath) {
        if (activeSelectedPath == null) parsedFiles else parsedFiles.filter { it.path == activeSelectedPath }
    }

    val totalAdditions = diff?.totalAdditions?.takeIf { it > 0 } ?: parsedFiles.sumOf { it.additions }
    val totalDeletions = diff?.totalDeletions?.takeIf { it > 0 } ?: parsedFiles.sumOf { it.deletions }

    val chipRowState = rememberLazyListState()
    val diffListState = rememberLazyListState()

    LaunchedEffect(activeSelectedPath, parsedFiles) {
        if (activeSelectedPath != null) {
            val idx = parsedFiles.indexOfFirst { it.path == activeSelectedPath }
            if (idx >= 0) {
                chipRowState.animateScrollToItem(idx + 1)
            }
        }
        if (displayedFiles.isNotEmpty()) {
            diffListState.scrollToItem(0)
        }
    }

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(colors.background),
    ) {
        // Top summary & file switcher bar
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .background(colors.surface),
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = SkeinTokens.Space3, vertical = SkeinTokens.Space2),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(SkeinTokens.Space2),
            ) {
                if (parsedFiles.isNotEmpty()) {
                    Text(
                        text = skeinString(
                            SkeinStr.thread_files_changed_chip,
                            parsedFiles.size,
                            totalAdditions,
                            totalDeletions,
                        ),
                        color = colors.textMuted,
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    DiffStatsText(additions = totalAdditions, deletions = totalDeletions)
                } else {
                    Text(
                        text = skeinString(SkeinStr.thread_tab_diff),
                        color = colors.text,
                        style = MaterialTheme.typography.titleSmall,
                        fontWeight = FontWeight.SemiBold,
                        modifier = Modifier.weight(1f),
                    )
                }

                IconButton(
                    onClick = {
                        if (canMutateWorktree) {
                            actions.onRefreshDiff(hostId, worktreeId)
                        }
                    },
                    enabled = canMutateWorktree,
                    modifier = Modifier.defaultMinSize(minWidth = 44.dp, minHeight = 44.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Refresh,
                        contentDescription = skeinString(SkeinStr.common_refresh),
                        tint = if (canMutateWorktree) colors.text else colors.textMuted,
                        modifier = Modifier.size(18.dp),
                    )
                }
            }

            if (parsedFiles.isNotEmpty()) {
                LazyRow(
                    state = chipRowState,
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(bottom = SkeinTokens.Space2),
                    contentPadding = PaddingValues(horizontal = SkeinTokens.Space3),
                    horizontalArrangement = Arrangement.spacedBy(SkeinTokens.SpaceTight),
                ) {
                    item(key = "all-files") {
                        DiffFileFilterChip(
                            label = "${skeinString(SkeinStr.picker_tab_all)} (${parsedFiles.size})",
                            status = null,
                            annotationCount = pendingAnnotations.size,
                            selected = activeSelectedPath == null,
                            onClick = { onSelectFilePath(null) },
                        )
                    }
                    items(parsedFiles, key = { it.path }) { file ->
                        val noteCount = annotationsByFile[file.path].orEmpty().size
                        DiffFileFilterChip(
                            label = fileBasename(file.path),
                            status = file.status,
                            annotationCount = noteCount,
                            selected = activeSelectedPath == file.path,
                            onClick = { onSelectFilePath(file.path) },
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
        }

        if (parsedFiles.isEmpty()) {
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
                        text = skeinString(SkeinStr.diff_empty_hint),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodyMedium,
                    )
                    if (canMutateWorktree) {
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
        } else {
            LazyColumn(
                state = diffListState,
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
                contentPadding = PaddingValues(SkeinTokens.Space3),
                verticalArrangement = Arrangement.spacedBy(SkeinTokens.Space3),
            ) {
                items(displayedFiles, key = { it.path }) { file ->
                    DiffFileCard(
                        file = file,
                        canMutateWorktree = canMutateWorktree,
                        fileAnnotations = annotationsByFile[file.path].orEmpty(),
                        activeNoteTarget = activeNoteTarget?.takeIf { it.filePath == file.path },
                        noteDraftText = noteDraftText,
                        onNoteDraftChanged = { noteDraftText = it },
                        onOpenNoteComposer = { target ->
                            haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                            if (activeNoteTarget != target) {
                                noteDraftText = ""
                            }
                            activeNoteTarget = target
                        },
                        onCancelNoteComposer = {
                            activeNoteTarget = null
                            noteDraftText = ""
                        },
                        onSaveNote = { target, comment ->
                            val trimmed = comment.trim()
                            if (trimmed.isNotEmpty()) {
                                haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                                actions.onAddInlineAnnotation(
                                    sessionId,
                                    target.filePath,
                                    target.side,
                                    target.lineNo,
                                    target.hunkIndex,
                                    trimmed,
                                )
                                activeNoteTarget = null
                                noteDraftText = ""
                            }
                        },
                        onRemoveAnnotation = { annotationId ->
                            actions.onRemoveInlineAnnotation(sessionId, annotationId)
                        },
                        onKeepHunk = { hunkIndex ->
                            if (canMutateWorktree) {
                                haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                                actions.onApplyDiffHunk(hostId, worktreeId, file, hunkIndex)
                            }
                        },
                        onRevertHunk = { hunkIndex ->
                            if (canMutateWorktree) {
                                haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                                actions.onRevertDiffHunk(hostId, worktreeId, file, hunkIndex)
                            }
                        },
                    )
                }
            }
        }

        // Floating batch-send bar for staged inline annotations
        if (pendingAnnotations.isNotEmpty()) {
            PendingAnnotationsSendBar(
                count = pendingAnnotations.size,
                notePrompt = batchPromptText,
                onNotePromptChanged = { batchPromptText = it },
                onSendAll = {
                    haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                    actions.onSendAllAnnotations(sessionId, batchPromptText)
                    batchPromptText = ""
                },
            )
        }
    }
}

@Composable
private fun DiffFileFilterChip(
    label: String,
    status: String?,
    annotationCount: Int,
    selected: Boolean,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val fill = if (selected) lerp(colors.surface, colors.accent, 0.14f) else colors.surfaceInset
    val borderColor = if (selected) colors.accent else tokens.hairlineBorder

    Surface(
        onClick = onClick,
        modifier = Modifier.defaultMinSize(minHeight = 44.dp),
        shape = RoundedCornerShape(SkeinTokens.RadiusLG),
        color = fill,
        border = BorderStroke(1.dp, borderColor),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = SkeinTokens.SpaceSnug, vertical = SkeinTokens.Space2),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(SkeinTokens.SpaceTight),
        ) {
            if (!status.isNullOrBlank()) {
                DiffStatusBadge(status = status)
            }
            Text(
                text = label,
                color = if (selected) colors.accent else colors.text,
                style = SkeinTypographyTokens.monoSmall,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                maxLines = 1,
                softWrap = false,
                overflow = TextOverflow.Ellipsis,
            )
            if (annotationCount > 0) {
                Surface(
                    shape = CircleShape,
                    color = lerp(colors.surfaceInset, colors.accent, 0.18f),
                ) {
                    Text(
                        text = annotationCount.toString(),
                        color = colors.accent,
                        style = SkeinTypographyTokens.monoSmall,
                        modifier = Modifier.padding(horizontal = 5.dp, vertical = 1.dp),
                    )
                }
            }
        }
    }
}

@Composable
private fun DiffFileCard(
    file: ParsedDiffFile,
    canMutateWorktree: Boolean,
    fileAnnotations: List<InlineAnnotation>,
    activeNoteTarget: ActiveNoteTarget?,
    noteDraftText: String,
    onNoteDraftChanged: (String) -> Unit,
    onOpenNoteComposer: (ActiveNoteTarget) -> Unit,
    onCancelNoteComposer: () -> Unit,
    onSaveNote: (ActiveNoteTarget, String) -> Unit,
    onRemoveAnnotation: (String) -> Unit,
    onKeepHunk: (Int) -> Unit,
    onRevertHunk: (Int) -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val baseName = remember(file.path) { fileBasename(file.path) }
    val dirPath = remember(file.path) { fileDirectory(file.path) }

    val matchedAnnotationIds = remember(file, fileAnnotations) {
        val ids = mutableSetOf<String>()
        file.hunks.forEach { hunk ->
            hunk.lines.forEach { line ->
                fileAnnotations.forEach { ann ->
                    if (annotationMatchesLine(ann, hunk.index, line)) {
                        ids += ann.id
                    }
                }
            }
        }
        ids
    }
    val unmatchedAnnotations = remember(fileAnnotations, matchedAnnotationIds) {
        fileAnnotations.filterNot { it.id in matchedAnnotationIds }
    }

    SkeinOutlinedCard(
        modifier = Modifier.fillMaxWidth(),
        containerColor = tokens.cardBg,
        borderColor = tokens.hairlineBorder,
        contentSpacing = SkeinTokens.Space2,
        contentPadding = PaddingValues(0.dp),
    ) {
        // File header: status badge + basename bold + middle-truncated directory + diff stats
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(colors.surface)
                .padding(horizontal = SkeinTokens.Space3, vertical = SkeinTokens.SpaceSnug),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(SkeinTokens.Space2),
        ) {
            DiffStatusBadge(status = file.status)
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(SkeinTokens.SpaceHair),
            ) {
                Text(
                    text = baseName,
                    color = colors.text,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                if (dirPath.isNotEmpty()) {
                    Text(
                        text = truncatePathMiddle(dirPath, maxChars = 42),
                        color = colors.textMuted,
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            DiffStatsText(additions = file.additions, deletions = file.deletions)
        }

        if (file.hunks.isEmpty()) {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(1.dp)
                    .background(tokens.hairlineBorder),
            )
            Text(
                text = file.path,
                color = colors.textMuted,
                style = SkeinTypographyTokens.monoSmall,
                modifier = Modifier.padding(horizontal = SkeinTokens.Space3, vertical = SkeinTokens.Space2),
            )
        } else {
            file.hunks.forEach { hunk ->
                DiffHunkSection(
                    filePath = file.path,
                    hunk = hunk,
                    totalHunks = file.hunks.size,
                    canMutateWorktree = canMutateWorktree,
                    fileAnnotations = fileAnnotations,
                    activeNoteTarget = activeNoteTarget?.takeIf { it.hunkIndex == hunk.index },
                    noteDraftText = noteDraftText,
                    onNoteDraftChanged = onNoteDraftChanged,
                    onOpenNoteComposer = onOpenNoteComposer,
                    onCancelNoteComposer = onCancelNoteComposer,
                    onSaveNote = onSaveNote,
                    onRemoveAnnotation = onRemoveAnnotation,
                    onKeepHunk = { onKeepHunk(hunk.index) },
                    onRevertHunk = { onRevertHunk(hunk.index) },
                )
            }
        }

        if (unmatchedAnnotations.isNotEmpty()) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = SkeinTokens.Space3, vertical = SkeinTokens.Space2),
                verticalArrangement = Arrangement.spacedBy(SkeinTokens.SpaceTight),
            ) {
                unmatchedAnnotations.forEach { ann ->
                    StagedAnnotationCard(
                        annotation = ann,
                        onRemove = { onRemoveAnnotation(ann.id) },
                    )
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun DiffHunkSection(
    filePath: String,
    hunk: ParsedDiffHunk,
    totalHunks: Int,
    canMutateWorktree: Boolean,
    fileAnnotations: List<InlineAnnotation>,
    activeNoteTarget: ActiveNoteTarget?,
    noteDraftText: String,
    onNoteDraftChanged: (String) -> Unit,
    onOpenNoteComposer: (ActiveNoteTarget) -> Unit,
    onCancelNoteComposer: () -> Unit,
    onSaveNote: (ActiveNoteTarget, String) -> Unit,
    onRemoveAnnotation: (String) -> Unit,
    onKeepHunk: () -> Unit,
    onRevertHunk: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens

    val defaultNoteTarget = remember(filePath, hunk) {
        val preferredIdx = hunk.lines.indexOfFirst {
            it.kind == ProtocolConstants.DIFF_LINE_ADD || it.kind == ProtocolConstants.DIFF_LINE_DEL
        }.takeIf { it >= 0 } ?: hunk.lines.indexOfFirst {
            it.kind != ProtocolConstants.DIFF_LINE_NO_NEWLINE
        }
        val line = hunk.lines.getOrNull(preferredIdx)
        val side = if (line?.kind == ProtocolConstants.DIFF_LINE_DEL) "old" else "new"
        val lineNo = when {
            line == null -> hunk.newStart.coerceAtLeast(1)
            side == "old" -> line.oldLine.coerceAtLeast(1)
            else -> line.newLine.takeIf { it > 0 } ?: line.oldLine.coerceAtLeast(1)
        }
        ActiveNoteTarget(
            filePath = filePath,
            hunkIndex = hunk.index,
            side = side,
            lineNo = lineNo,
            lineIdxInHunk = preferredIdx.coerceAtLeast(0),
        )
    }

    Column(modifier = Modifier.fillMaxWidth()) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(1.dp)
                .background(tokens.hairlineBorder),
        )

        // Hunk header bar with Keep / Revert / + Add Note controls
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .background(tokens.trayBg)
                .padding(horizontal = SkeinTokens.Space3, vertical = SkeinTokens.Space2),
            verticalArrangement = Arrangement.spacedBy(SkeinTokens.SpaceTight),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(SkeinTokens.Space2),
            ) {
                SkeinPill(
                    label = skeinString(SkeinStr.diff_hunk_position, hunk.index + 1, totalHunks),
                    accentColor = colors.accent,
                    monospace = true,
                )
                Text(
                    text = hunk.header.ifBlank { "@@ -${hunk.oldStart},${hunk.oldLines} +${hunk.newStart},${hunk.newLines} @@" },
                    color = colors.textMuted,
                    style = SkeinTypographyTokens.monoSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
            }

            FlowRow(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(SkeinTokens.SpaceTight),
                verticalArrangement = Arrangement.spacedBy(SkeinTokens.SpaceTight),
            ) {
                OutlinedButton(
                    onClick = onKeepHunk,
                    enabled = canMutateWorktree,
                    modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                    shape = RoundedCornerShape(SkeinTokens.RadiusLG),
                    border = BorderStroke(
                        1.dp,
                        if (canMutateWorktree) colors.badgeAddition.copy(alpha = 0.65f) else tokens.hairlineBorder,
                    ),
                    contentPadding = PaddingValues(horizontal = SkeinTokens.SpaceSnug, vertical = SkeinTokens.Space2),
                    colors = skeinOutlinedButtonColors(contentColor = colors.badgeAddition),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Check,
                        contentDescription = null,
                        modifier = Modifier.size(15.dp),
                    )
                    Spacer(modifier = Modifier.width(SkeinTokens.Space1))
                    Text(
                        text = skeinString(SkeinStr.diff_hunk_keep),
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        softWrap = false,
                    )
                }

                OutlinedButton(
                    onClick = onRevertHunk,
                    enabled = canMutateWorktree,
                    modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                    shape = RoundedCornerShape(SkeinTokens.RadiusLG),
                    border = BorderStroke(
                        1.dp,
                        if (canMutateWorktree) colors.badgeDeletion.copy(alpha = 0.65f) else tokens.hairlineBorder,
                    ),
                    contentPadding = PaddingValues(horizontal = SkeinTokens.SpaceSnug, vertical = SkeinTokens.Space2),
                    colors = skeinOutlinedButtonColors(contentColor = colors.badgeDeletion),
                ) {
                    Icon(
                        imageVector = Icons.AutoMirrored.Outlined.Undo,
                        contentDescription = null,
                        modifier = Modifier.size(15.dp),
                    )
                    Spacer(modifier = Modifier.width(SkeinTokens.Space1))
                    Text(
                        text = skeinString(SkeinStr.diff_hunk_revert),
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        softWrap = false,
                    )
                }

                OutlinedButton(
                    onClick = { onOpenNoteComposer(defaultNoteTarget) },
                    modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                    shape = RoundedCornerShape(SkeinTokens.RadiusLG),
                    border = BorderStroke(1.dp, colors.borderControl),
                    contentPadding = PaddingValues(horizontal = SkeinTokens.SpaceSnug, vertical = SkeinTokens.Space2),
                    colors = skeinOutlinedButtonColors(contentColor = colors.accent),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Add,
                        contentDescription = null,
                        modifier = Modifier.size(15.dp),
                    )
                    Spacer(modifier = Modifier.width(SkeinTokens.Space1))
                    Text(
                        text = skeinString(SkeinStr.diff_add_annotation),
                        style = MaterialTheme.typography.labelMedium,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
            }
        }

        // Partition hunk lines into horizontally scrollable code blocks interrupted cleanly
        // by full-width anchored annotations and the active inline note composer.
        val lineAnnotationsMap = remember(hunk, fileAnnotations) {
            buildMap<Int, List<InlineAnnotation>> {
                hunk.lines.forEachIndexed { idx, line ->
                    val matching = fileAnnotations.filter { annotationMatchesLine(it, hunk.index, line) }
                    if (matching.isNotEmpty()) {
                        put(idx, matching)
                    }
                }
            }
        }

        val segments = remember(hunk.lines, lineAnnotationsMap, activeNoteTarget) {
            val out = mutableListOf<IntRange>()
            var start = 0
            hunk.lines.forEachIndexed { idx, _ ->
                val hasAnchor = lineAnnotationsMap.containsKey(idx) || activeNoteTarget?.lineIdxInHunk == idx
                if (hasAnchor) {
                    out += start..idx
                    start = idx + 1
                }
            }
            if (start < hunk.lines.size) {
                out += start..hunk.lines.lastIndex
            }
            out
        }

        Column(
            modifier = Modifier
                .fillMaxWidth()
                .background(colors.surfaceInset),
        ) {
            segments.forEach { range ->
                val hScroll = rememberScrollState()
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(hScroll),
                ) {
                    Column(
                        modifier = Modifier.width(IntrinsicSize.Max),
                    ) {
                        for (idx in range) {
                            val line = hunk.lines[idx]
                            val hasNotes = lineAnnotationsMap.containsKey(idx)
                            val isSelectedLine = activeNoteTarget?.lineIdxInHunk == idx
                            DiffCodeLineRow(
                                line = line,
                                hasNotes = hasNotes,
                                isSelected = isSelectedLine,
                                onClick = {
                                    if (line.kind != ProtocolConstants.DIFF_LINE_NO_NEWLINE) {
                                        val side = if (line.kind == ProtocolConstants.DIFF_LINE_DEL) "old" else "new"
                                        val lineNo = if (side == "old") {
                                            line.oldLine.coerceAtLeast(1)
                                        } else {
                                            line.newLine.takeIf { it > 0 } ?: line.oldLine.coerceAtLeast(1)
                                        }
                                        onOpenNoteComposer(
                                            ActiveNoteTarget(
                                                filePath = filePath,
                                                hunkIndex = hunk.index,
                                                side = side,
                                                lineNo = lineNo,
                                                lineIdxInHunk = idx,
                                            ),
                                        )
                                    }
                                },
                            )
                        }
                    }
                }

                val lastIdx = range.last
                val anchored = lineAnnotationsMap[lastIdx].orEmpty()
                val showComposerHere = activeNoteTarget != null && activeNoteTarget.lineIdxInHunk == lastIdx

                if (anchored.isNotEmpty() || showComposerHere) {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .background(colors.surface)
                            .padding(horizontal = SkeinTokens.Space3, vertical = SkeinTokens.Space2),
                        verticalArrangement = Arrangement.spacedBy(SkeinTokens.Space2),
                    ) {
                        anchored.forEach { ann ->
                            StagedAnnotationCard(
                                annotation = ann,
                                onRemove = { onRemoveAnnotation(ann.id) },
                            )
                        }
                        if (activeNoteTarget != null && activeNoteTarget.lineIdxInHunk == lastIdx) {
                            InlineAnnotationComposerCard(
                                target = activeNoteTarget,
                                draft = noteDraftText,
                                onDraftChanged = onNoteDraftChanged,
                                onCancel = onCancelNoteComposer,
                                onSave = { onSaveNote(activeNoteTarget, noteDraftText) },
                            )
                        }
                    }
                }
            }

            // Fallback when hunk has 0 lines but composer was opened via + Add Note
            if (hunk.lines.isEmpty() && activeNoteTarget != null) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .background(colors.surface)
                        .padding(horizontal = SkeinTokens.Space3, vertical = SkeinTokens.Space2),
                ) {
                    InlineAnnotationComposerCard(
                        target = activeNoteTarget,
                        draft = noteDraftText,
                        onDraftChanged = onNoteDraftChanged,
                        onCancel = onCancelNoteComposer,
                        onSave = { onSaveNote(activeNoteTarget, noteDraftText) },
                    )
                }
            }
        }
    }
}

@Composable
private fun DiffCodeLineRow(
    line: ParsedDiffLine,
    hasNotes: Boolean,
    isSelected: Boolean,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val rowBg = when {
        isSelected -> lerp(colors.surfaceInset, colors.accent, 0.16f)
        line.kind == ProtocolConstants.DIFF_LINE_ADD -> lerp(colors.surfaceInset, colors.badgeAddition, 0.12f)
        line.kind == ProtocolConstants.DIFF_LINE_DEL -> lerp(colors.surfaceInset, colors.badgeDeletion, 0.12f)
        else -> Color.Transparent
    }
    val signChar = when (line.kind) {
        ProtocolConstants.DIFF_LINE_ADD -> "+"
        ProtocolConstants.DIFF_LINE_DEL -> "-"
        ProtocolConstants.DIFF_LINE_NO_NEWLINE -> "\\"
        else -> " "
    }
    val codeColor = when (line.kind) {
        ProtocolConstants.DIFF_LINE_ADD -> colors.badgeAddition
        ProtocolConstants.DIFF_LINE_DEL -> colors.badgeDeletion
        ProtocolConstants.DIFF_LINE_NO_NEWLINE -> colors.textMuted
        else -> colors.text
    }
    val oldNo = if (line.oldLine > 0) line.oldLine.toString().padStart(4, ' ') else "    "
    val newNo = if (line.newLine > 0) line.newLine.toString().padStart(4, ' ') else "    "

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .background(rowBg)
            .clickable(
                enabled = line.kind != ProtocolConstants.DIFF_LINE_NO_NEWLINE,
                onClick = onClick,
            )
            .padding(horizontal = SkeinTokens.Space2, vertical = 3.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            modifier = Modifier
                .width(3.dp)
                .height(16.dp)
                .clip(CircleShape)
                .background(if (hasNotes || isSelected) colors.accent else Color.Transparent),
        )
        Spacer(modifier = Modifier.width(SkeinTokens.Space1))
        Text(
            text = "$oldNo $newNo ",
            color = colors.textMuted,
            style = SkeinTypographyTokens.monoSmall,
            softWrap = false,
            maxLines = 1,
        )
        Text(
            text = "$signChar ",
            color = codeColor,
            style = SkeinTypographyTokens.monoSmall,
            fontWeight = FontWeight.Bold,
            softWrap = false,
            maxLines = 1,
        )
        Text(
            text = line.text,
            color = codeColor,
            style = SkeinTypographyTokens.monoSmall,
            softWrap = false,
            maxLines = 1,
        )
        Spacer(modifier = Modifier.width(SkeinTokens.Space4))
    }
}

@Composable
private fun InlineAnnotationComposerCard(
    target: ActiveNoteTarget,
    draft: String,
    onDraftChanged: (String) -> Unit,
    onCancel: () -> Unit,
    onSave: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(SkeinTokens.RadiusLG),
        color = tokens.popoverBg,
        border = BorderStroke(1.dp, tokens.activeBorder),
    ) {
        Column(
            modifier = Modifier.padding(SkeinTokens.SpaceSnug),
            verticalArrangement = Arrangement.spacedBy(SkeinTokens.Space2),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(SkeinTokens.Space2),
            ) {
                Icon(
                    imageVector = Icons.AutoMirrored.Outlined.Comment,
                    contentDescription = null,
                    tint = colors.accent,
                    modifier = Modifier.size(16.dp),
                )
                Text(
                    text = skeinString(SkeinStr.diff_annotation_title, target.lineNo),
                    color = colors.accent,
                    style = MaterialTheme.typography.labelMedium,
                    fontWeight = FontWeight.SemiBold,
                    modifier = Modifier.weight(1f),
                )
                SkeinPill(
                    label = target.side,
                    accentColor = colors.textMuted,
                    monospace = true,
                )
                IconButton(
                    onClick = onCancel,
                    modifier = Modifier.defaultMinSize(minWidth = 44.dp, minHeight = 44.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Close,
                        contentDescription = skeinString(SkeinStr.common_cancel),
                        tint = colors.textMuted,
                        modifier = Modifier.size(16.dp),
                    )
                }
            }

            OutlinedTextField(
                value = draft,
                onValueChange = onDraftChanged,
                modifier = Modifier.fillMaxWidth(),
                minLines = 2,
                maxLines = 5,
                placeholder = {
                    Text(
                        text = skeinString(SkeinStr.diff_annotation_placeholder),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodySmall,
                    )
                },
                textStyle = MaterialTheme.typography.bodySmall.copy(color = colors.text),
                shape = RoundedCornerShape(SkeinTokens.RadiusMD),
                colors = OutlinedTextFieldDefaults.colors(
                    focusedBorderColor = colors.accent,
                    unfocusedBorderColor = colors.borderControl,
                    focusedContainerColor = colors.surfaceInset,
                    unfocusedContainerColor = colors.surfaceInset,
                ),
            )

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(SkeinTokens.Space2, Alignment.End),
            ) {
                OutlinedButton(
                    onClick = onCancel,
                    modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                    shape = RoundedCornerShape(SkeinTokens.RadiusLG),
                    border = BorderStroke(1.dp, colors.borderControl),
                    colors = skeinOutlinedButtonColors(contentColor = colors.text),
                ) {
                    Text(
                        text = skeinString(SkeinStr.common_cancel),
                        style = MaterialTheme.typography.labelMedium,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
                Button(
                    onClick = onSave,
                    enabled = draft.isNotBlank(),
                    modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                    shape = RoundedCornerShape(SkeinTokens.RadiusLG),
                    colors = skeinPrimaryButtonColors(),
                ) {
                    Text(
                        text = skeinString(SkeinStr.common_save),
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

@Composable
private fun StagedAnnotationCard(
    annotation: InlineAnnotation,
    onRemove: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(SkeinTokens.RadiusLG),
        color = lerp(tokens.cardBg, colors.accent, 0.08f),
        border = BorderStroke(1.dp, colors.accent.copy(alpha = 0.45f)),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = SkeinTokens.SpaceSnug, top = SkeinTokens.SpaceTight, bottom = SkeinTokens.SpaceTight, end = SkeinTokens.Space1),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(SkeinTokens.Space2),
        ) {
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(SkeinTokens.SpaceHair),
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(SkeinTokens.SpaceTight),
                ) {
                    Text(
                        text = skeinString(SkeinStr.diff_annotation_title, annotation.line),
                        color = colors.accent,
                        style = SkeinTypographyTokens.monoSmall,
                        fontWeight = FontWeight.SemiBold,
                    )
                    SkeinPill(
                        label = annotation.side.ifBlank { "new" },
                        accentColor = colors.textMuted,
                        monospace = true,
                    )
                }
                Text(
                    text = annotation.comment,
                    color = colors.text,
                    style = MaterialTheme.typography.bodySmall,
                )
            }
            IconButton(
                onClick = onRemove,
                modifier = Modifier.defaultMinSize(minWidth = 44.dp, minHeight = 44.dp),
            ) {
                Icon(
                    imageVector = Icons.Outlined.Delete,
                    contentDescription = skeinString(SkeinStr.common_remove),
                    tint = colors.badgeDeletion,
                    modifier = Modifier.size(18.dp),
                )
            }
        }
    }
}

@Composable
private fun PendingAnnotationsSendBar(
    count: Int,
    notePrompt: String,
    onNotePromptChanged: (String) -> Unit,
    onSendAll: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens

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
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = SkeinTokens.Space3, vertical = SkeinTokens.Space2),
            verticalArrangement = Arrangement.spacedBy(SkeinTokens.Space2),
        ) {
            OutlinedTextField(
                value = notePrompt,
                onValueChange = onNotePromptChanged,
                modifier = Modifier.fillMaxWidth(),
                singleLine = true,
                placeholder = {
                    Text(
                        text = skeinString(SkeinStr.timeline_composer_placeholder),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodySmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                },
                textStyle = MaterialTheme.typography.bodySmall.copy(color = colors.text),
                shape = RoundedCornerShape(SkeinTokens.RadiusLG),
                colors = OutlinedTextFieldDefaults.colors(
                    focusedBorderColor = colors.accent,
                    unfocusedBorderColor = colors.borderControl,
                    focusedContainerColor = colors.surfaceInset,
                    unfocusedContainerColor = colors.surfaceInset,
                ),
            )
            Button(
                onClick = onSendAll,
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = 48.dp),
                shape = RoundedCornerShape(SkeinTokens.RadiusLG),
                colors = skeinPrimaryButtonColors(),
            ) {
                Icon(
                    imageVector = Icons.AutoMirrored.Outlined.Send,
                    contentDescription = null,
                    modifier = Modifier.size(16.dp),
                )
                Spacer(modifier = Modifier.width(SkeinTokens.Space2))
                Text(
                    text = skeinString(SkeinStr.diff_send_all_notes, count),
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    softWrap = false,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

@Composable
internal fun DiffStatusBadge(
    status: String,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val normalized = status.trim().uppercase().ifEmpty { "M" }
    val tint = when (normalized) {
        "A" -> colors.badgeAddition
        "D" -> colors.badgeDeletion
        "R" -> colors.statusInfo
        else -> colors.accent
    }
    SkeinPill(
        label = normalized,
        accentColor = tint,
        monospace = true,
        modifier = modifier,
    )
}

internal fun fileBasename(path: String): String {
    val norm = path.replace('\\', '/').trimEnd('/')
    val slash = norm.lastIndexOf('/')
    return if (slash >= 0) norm.substring(slash + 1) else norm
}

internal fun fileDirectory(path: String): String {
    val norm = path.replace('\\', '/').trimEnd('/')
    val slash = norm.lastIndexOf('/')
    return if (slash > 0) norm.substring(0, slash) else ""
}

internal fun truncatePathMiddle(path: String, maxChars: Int): String {
    if (path.length <= maxChars || maxChars < 8) return path
    val keep = (maxChars - 1) / 2
    return "${path.take(keep)}…${path.takeLast(maxChars - 1 - keep)}"
}

private fun annotationMatchesLine(
    annotation: InlineAnnotation,
    hunkIndex: Int,
    line: ParsedDiffLine,
): Boolean {
    if (line.kind == ProtocolConstants.DIFF_LINE_NO_NEWLINE) return false
    if (annotation.hunkIndex >= 0 && annotation.hunkIndex != hunkIndex) return false
    val side = annotation.side.trim().lowercase().ifEmpty { "new" }
    return if (side == "old") {
        line.kind == ProtocolConstants.DIFF_LINE_DEL && line.oldLine == annotation.line
    } else {
        line.kind != ProtocolConstants.DIFF_LINE_DEL && line.newLine == annotation.line
    }
}
