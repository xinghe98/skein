package io.github.xinghe98.skein.ui.screens.review

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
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
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Comment
import androidx.compose.material.icons.automirrored.outlined.Send
import androidx.compose.material.icons.automirrored.outlined.Undo
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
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
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.bridge.LocalProtocolRules
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.InlineAnnotation
import io.github.xinghe98.skein.protocol.ParsedDiffFile
import io.github.xinghe98.skein.protocol.ParsedDiffHunk
import io.github.xinghe98.skein.protocol.ParsedDiffLine
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.state.DiffOrderMode
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.DiffStatsText
import io.github.xinghe98.skein.ui.components.SkeinCompactSurface
import io.github.xinghe98.skein.ui.components.SkeinEmptyState
import io.github.xinghe98.skein.ui.components.SkeinExpandedCollapseFooter
import io.github.xinghe98.skein.ui.components.clampCodeLineForDisplay
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinSlidingPillBar
import io.github.xinghe98.skein.ui.components.SkeinTonalCircleButton
import io.github.xinghe98.skein.ui.components.buildUniqueLazyKeys
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

internal fun shouldDefaultCollapseDiffFile(file: ParsedDiffFile, totalFiles: Int): Boolean {
    var lineCount = 0
    for (hunk in file.hunks) {
        lineCount += hunk.lines.size
        if (lineCount > 300) return true
    }
    return totalFiles > 12 && lineCount > 80
}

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
    collapsedFiles: MutableMap<String, Boolean>? = null,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val haptics = LocalHapticFeedback.current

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
    val hostId = session?.hostId.orEmpty()
    val diff = uiState.diffForSession(sessionId)
    val worktreeId = diff?.worktreeId?.ifBlank { session?.worktreeId.orEmpty() }
        ?: session?.worktreeId.orEmpty()
    val canMutateWorktree = hostId.isNotBlank() && worktreeId.isNotBlank()

    // Large unified patches (> 64 KiB) are omitted from routine mobile SnapshotJSON payloads
    // to prevent session-completion memory spikes; hydrate on demand when the Diff pane opens.
    val needsOnDemandPatch = canMutateWorktree &&
        diff != null &&
        diff.patch.isEmpty() &&
        (diff.files.any { !it.binary } || diff.totalAdditions > 0 || diff.totalDeletions > 0)
    LaunchedEffect(
        needsOnDemandPatch,
        hostId,
        worktreeId,
        diff?.totalAdditions,
        diff?.totalDeletions,
        diff?.files?.size,
    ) {
        if (needsOnDemandPatch) {
            actions.onRefreshDiff(hostId, worktreeId)
        }
    }

    val currentParsePatch by rememberUpdatedState(actions.parseUnifiedPatch)
    val rawParsedFiles by produceState(
        initialValue = emptyList<ParsedDiffFile>(),
        diff?.patch,
    ) {
        val patch = diff?.patch.orEmpty()
        if (patch.isBlank()) {
            value = emptyList()
            return@produceState
        }
        value = withContext(Dispatchers.Default) {
            runCatching { currentParsePatch(patch) }.getOrDefault(emptyList())
        }
    }

    val parsedFiles = remember(rawParsedFiles, diff?.files, uiState.diffOrder, workspaceKind) {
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
            val orderedPaths = LocalProtocolRules.orderDiffFilesForWorkspace(stats, uiState.diffOrder.id, workspaceKind)
                .map { it.stat.path }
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
    val localCollapsedFiles = remember(sessionId) { mutableStateMapOf<String, Boolean>() }
    val resolvedCollapsedFiles = collapsedFiles ?: localCollapsedFiles

    val activeSelectedPath = remember(selectedFilePath, parsedFiles) {
        selectedFilePath?.takeIf { target -> parsedFiles.any { it.path == target } }
    }
    val displayedFiles = remember(parsedFiles, activeSelectedPath) {
        if (activeSelectedPath == null) parsedFiles else parsedFiles.filter { it.path == activeSelectedPath }
    }
    val parsedFileKeys = remember(parsedFiles) {
        buildUniqueLazyKeys(parsedFiles, reservedKeys = setOf("all-files")) { idx, file ->
            file.path.ifBlank { file.newPath.ifBlank { file.oldPath.ifBlank { "diff-file-$idx" } } }
        }
    }
    val displayedFileKeys = remember(displayedFiles) {
        buildUniqueLazyKeys(displayedFiles) { idx, file ->
            file.path.ifBlank { file.newPath.ifBlank { file.oldPath.ifBlank { "diff-file-$idx" } } }
        }
    }

    val totalAdditions = diff?.totalAdditions?.takeIf { it > 0 } ?: parsedFiles.sumOf { it.additions }
    val totalDeletions = diff?.totalDeletions?.takeIf { it > 0 } ?: parsedFiles.sumOf { it.deletions }

    val chipRowState = rememberLazyListState()
    val diffListState = rememberLazyListState()

    LaunchedEffect(displayedFileKeys, displayedFiles) {
        val total = displayedFiles.size
        displayedFiles.forEachIndexed { index, file ->
            val key = displayedFileKeys.getOrNull(index) ?: return@forEachIndexed
            if (!resolvedCollapsedFiles.containsKey(key) && shouldDefaultCollapseDiffFile(file, total)) {
                resolvedCollapsedFiles[key] = true
            }
        }
    }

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
        // Single sleek top header row + compact horizontal file switcher
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(top = 4.dp, bottom = 4.dp),
            verticalArrangement = Arrangement.spacedBy(5.dp),
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 12.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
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
                        style = SkeinTypographyTokens.monoSmall.copy(
                            fontSize = 11.sp,
                            lineHeight = 14.sp,
                        ),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    val orderModes = listOf(DiffOrderMode.SMART, DiffOrderMode.ALPHA)
                    SkeinSlidingPillBar(
                        labels = listOf(
                            skeinString(SkeinStr.diff_order_smart),
                            skeinString(SkeinStr.diff_order_alpha),
                        ),
                        selectedIndex = orderModes.indexOf(uiState.diffOrder).coerceAtLeast(0),
                        onSelect = { idx -> actions.onSetDiffOrder(orderModes[idx]) },
                        height = 26.dp,
                        modifier = Modifier.width(126.dp),
                    )
                } else {
                    Text(
                        text = skeinString(SkeinStr.thread_tab_diff),
                        color = colors.text,
                        style = MaterialTheme.typography.titleSmall.copy(
                            fontSize = 13.sp,
                            lineHeight = 17.sp,
                        ),
                        fontWeight = FontWeight.SemiBold,
                        modifier = Modifier.weight(1f),
                    )
                }

                SkeinTonalCircleButton(
                    icon = Icons.Outlined.Refresh,
                    contentDescription = skeinString(SkeinStr.common_refresh),
                    onClick = {
                        if (canMutateWorktree) {
                            actions.onRefreshDiff(hostId, worktreeId)
                        }
                    },
                    enabled = canMutateWorktree,
                    size = 26.dp,
                    iconSize = 14.dp,
                )
            }

            if (parsedFiles.isNotEmpty()) {
                LazyRow(
                    state = chipRowState,
                    modifier = Modifier.fillMaxWidth(),
                    contentPadding = PaddingValues(horizontal = 12.dp),
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    item(key = "all-files") {
                        DiffFileFilterPill(
                            label = skeinString(SkeinStr.picker_tab_all),
                            selected = activeSelectedPath == null,
                            count = parsedFiles.size,
                            onClick = { onSelectFilePath(null) },
                        )
                    }
                    itemsIndexed(parsedFiles, key = { idx, _ -> parsedFileKeys[idx] }) { _, file ->
                        val noteCount = annotationsByFile[file.path].orEmpty().size
                        DiffFileFilterPill(
                            label = fileBasename(file.path),
                            selected = activeSelectedPath == file.path,
                            count = if (noteCount > 0) noteCount else null,
                            onClick = { onSelectFilePath(file.path) },
                        )
                    }
                }
            }
        }

        if (parsedFiles.isEmpty()) {
            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
                contentAlignment = Alignment.Center,
            ) {
                SkeinEmptyState(
                    icon = Icons.Outlined.Description,
                    title = skeinString(SkeinStr.thread_tab_diff),
                    body = skeinString(SkeinStr.diff_empty_hint),
                    action = if (canMutateWorktree) {
                        {
                            DiffPillChipButton(
                                label = skeinString(SkeinStr.common_refresh),
                                icon = Icons.Outlined.Refresh,
                                containerColor = tokens.secondaryBtnBg,
                                contentColor = colors.text,
                                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                                onClick = { actions.onRefreshDiff(hostId, worktreeId) },
                            )
                        }
                    } else {
                        null
                    },
                )
            }
        } else {
            LazyColumn(
                state = diffListState,
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                displayedFiles.forEachIndexed { idx, file ->
                    val fileKey = displayedFileKeys[idx]
                    val expanded = resolvedCollapsedFiles[fileKey] != true
                    item(key = "$fileKey#head") {
                        DiffFileCard(
                            file = file,
                            expanded = expanded,
                            includeBody = false,
                            onToggleExpanded = { resolvedCollapsedFiles[fileKey] = expanded },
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
                            modifier = Modifier.animateItem(),
                        )
                    }
                    if (expanded) {
                        if (file.hunks.isEmpty()) {
                            item(key = "$fileKey#empty") {
                                Text(
                                    text = skeinString(SkeinStr.diff_empty_hint),
                                    color = colors.textMuted,
                                    style = SkeinTypographyTokens.monoSmall,
                                    modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                                )
                            }
                        }
                        file.hunks.forEach { hunk ->
                            item(key = "$fileKey#hunk#${hunk.index}") {
                                DiffHunkSection(
                                    filePath = file.path,
                                    hunk = hunk,
                                    totalHunks = file.hunks.size,
                                    canMutateWorktree = canMutateWorktree,
                                    fileAnnotations = annotationsByFile[file.path].orEmpty(),
                                    activeNoteTarget = activeNoteTarget?.takeIf { it.filePath == file.path && it.hunkIndex == hunk.index },
                                    noteDraftText = noteDraftText,
                                    onNoteDraftChanged = { noteDraftText = it },
                                    onOpenNoteComposer = { target ->
                                        if (activeNoteTarget != target) noteDraftText = ""
                                        activeNoteTarget = target
                                    },
                                    onCancelNoteComposer = {
                                        activeNoteTarget = null
                                        noteDraftText = ""
                                    },
                                    onSaveNote = { target, comment ->
                                        val trimmed = comment.trim()
                                        if (trimmed.isNotEmpty()) {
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
                                    onKeepHunk = {
                                        if (canMutateWorktree) {
                                            actions.onApplyDiffHunk(hostId, worktreeId, file, hunk.index)
                                        }
                                    },
                                    onRevertHunk = {
                                        if (canMutateWorktree) {
                                            actions.onRevertDiffHunk(hostId, worktreeId, file, hunk.index)
                                        }
                                    },
                                    headerOnly = true,
                                )
                            }
                            hunk.lines.forEachIndexed { lineIdx, line ->
                                item(key = "$fileKey#hunk#${hunk.index}#line#$lineIdx") {
                                    val notes = annotationsByFile[file.path].orEmpty().filter {
                                        annotationMatchesLine(it, hunk.index, line)
                                    }
                                    val selected = activeNoteTarget?.filePath == file.path &&
                                        activeNoteTarget?.hunkIndex == hunk.index &&
                                        activeNoteTarget?.lineIdxInHunk == lineIdx
                                    val hScroll = rememberScrollState()
                                    Column(modifier = Modifier.fillMaxWidth()) {
                                        Box(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .horizontalScroll(hScroll)
                                                .padding(horizontal = 8.dp),
                                        ) {
                                            DiffCodeLineRow(
                                                line = line,
                                                hasNotes = notes.isNotEmpty(),
                                                isSelected = selected,
                                                onClick = {
                                                    if (line.kind != ProtocolConstants.DIFF_LINE_NO_NEWLINE) {
                                                        val side = if (line.kind == ProtocolConstants.DIFF_LINE_DEL) "old" else "new"
                                                        val lineNo = if (side == "old") {
                                                            line.oldLine.coerceAtLeast(1)
                                                        } else {
                                                            line.newLine.takeIf { it > 0 } ?: line.oldLine.coerceAtLeast(1)
                                                        }
                                                        if (activeNoteTarget?.lineIdxInHunk != lineIdx) {
                                                            noteDraftText = ""
                                                        }
                                                        activeNoteTarget = ActiveNoteTarget(
                                                            filePath = file.path,
                                                            hunkIndex = hunk.index,
                                                            side = side,
                                                            lineNo = lineNo,
                                                            lineIdxInHunk = lineIdx,
                                                        )
                                                    }
                                                },
                                            )
                                        }
                                        if (notes.isNotEmpty() || (selected && activeNoteTarget != null)) {
                                            Column(
                                                modifier = Modifier
                                                    .fillMaxWidth()
                                                    .padding(horizontal = 8.dp, vertical = 6.dp),
                                                verticalArrangement = Arrangement.spacedBy(8.dp),
                                            ) {
                                                notes.forEach { ann ->
                                                    StagedAnnotationCard(
                                                        annotation = ann,
                                                        onRemove = { actions.onRemoveInlineAnnotation(sessionId, ann.id) },
                                                    )
                                                }
                                                if (selected && activeNoteTarget != null) {
                                                    InlineAnnotationComposerCard(
                                                        target = activeNoteTarget!!,
                                                        draft = noteDraftText,
                                                        onDraftChanged = { noteDraftText = it },
                                                        onCancel = {
                                                            activeNoteTarget = null
                                                            noteDraftText = ""
                                                        },
                                                        onSave = {
                                                            val trimmed = noteDraftText.trim()
                                                            val target = activeNoteTarget
                                                            if (trimmed.isNotEmpty() && target != null) {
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
                                                    )
                                                }
                                            }
                                        }
                                    }
                                }
                            }
                        }
                        item(key = "$fileKey#foot") {
                            SkeinExpandedCollapseFooter(
                                onCollapse = { resolvedCollapsedFiles[fileKey] = true },
                            )
                        }
                    }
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
private fun DiffFileCard(
    file: ParsedDiffFile,
    expanded: Boolean,
    includeBody: Boolean = true,
    onToggleExpanded: () -> Unit,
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
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val baseName = remember(file.path) { fileBasename(file.path) }
    val dirPath = remember(file.path) { fileDirectory(file.path) }

    val chevronRotation by animateFloatAsState(
        targetValue = if (expanded) 0f else -90f,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "diff-file-chevron",
    )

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

    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = RoundedCornerShape(10.dp),
        color = SkeinTheme.cardBg,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            // Collapsible file header
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = 44.dp)
                    .clickable(onClick = onToggleExpanded)
                    .padding(horizontal = 10.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                DiffStatusBadge(status = file.status)
                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(1.dp),
                ) {
                    Text(
                        text = baseName,
                        color = colors.text,
                        style = MaterialTheme.typography.titleSmall.copy(
                            fontSize = 13.sp,
                            lineHeight = 17.sp,
                        ),
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    if (dirPath.isNotEmpty()) {
                        Text(
                            text = truncatePathMiddle(dirPath, maxChars = 42),
                            color = colors.textMuted,
                            style = SkeinTypographyTokens.monoSmall.copy(
                                fontSize = 11.sp,
                                lineHeight = 14.sp,
                            ),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
                DiffStatsText(additions = file.additions, deletions = file.deletions)
                Icon(
                    imageVector = Icons.Outlined.ExpandMore,
                    contentDescription = null,
                    tint = colors.textMuted,
                    modifier = Modifier
                        .size(17.dp)
                        .rotate(chevronRotation),
                )
            }

            AnimatedVisibility(
                visible = expanded && includeBody,
                enter = SkeinMotion.expandEnter(reducedMotion),
                exit = SkeinMotion.collapseExit(reducedMotion),
            ) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(start = 8.dp, end = 8.dp, bottom = 8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    if (file.hunks.isEmpty()) {
                        Box(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(8.dp))
                                .background(colors.surfaceInset)
                                .padding(horizontal = 10.dp, vertical = 8.dp),
                        ) {
                            Text(
                                text = file.path,
                                color = colors.textMuted,
                                style = SkeinTypographyTokens.monoSmall,
                            )
                        }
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
                            modifier = Modifier.fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            unmatchedAnnotations.forEach { ann ->
                                StagedAnnotationCard(
                                    annotation = ann,
                                    onRemove = { onRemoveAnnotation(ann.id) },
                                )
                            }
                        }
                    }

                    SkeinExpandedCollapseFooter(onCollapse = onToggleExpanded)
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
    headerOnly: Boolean = false,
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

    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        // Hunk metadata & compact Keep / Revert / Annotate actions
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 8.dp, vertical = 5.dp),
            verticalArrangement = Arrangement.spacedBy(5.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                SkeinPill(
                    label = skeinString(SkeinStr.diff_hunk_position, hunk.index + 1, totalHunks),
                    accentColor = colors.accent,
                    monospace = true,
                )
                Text(
                    text = hunk.header.ifBlank { "@@ -${hunk.oldStart},${hunk.oldLines} +${hunk.newStart},${hunk.newLines} @@" },
                    color = colors.textMuted,
                    style = SkeinTypographyTokens.monoSmall.copy(fontSize = 11.sp),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
            }

            FlowRow(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                DiffPillChipButton(
                    label = skeinString(SkeinStr.diff_hunk_keep),
                    icon = Icons.Outlined.Check,
                    enabled = canMutateWorktree,
                    containerColor = lerp(colors.surfaceInset, colors.badgeAddition, 0.14f),
                    contentColor = colors.badgeAddition,
                    onClick = onKeepHunk,
                )
                DiffPillChipButton(
                    label = skeinString(SkeinStr.diff_hunk_revert),
                    icon = Icons.AutoMirrored.Outlined.Undo,
                    enabled = canMutateWorktree,
                    containerColor = lerp(colors.surfaceInset, colors.badgeDeletion, 0.14f),
                    contentColor = colors.badgeDeletion,
                    onClick = onRevertHunk,
                )
                DiffPillChipButton(
                    label = skeinString(SkeinStr.diff_add_annotation),
                    icon = Icons.Outlined.Add,
                    containerColor = tokens.secondaryBtnBg,
                    contentColor = colors.text,
                    border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                    onClick = { onOpenNoteComposer(defaultNoteTarget) },
                )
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

        if (!headerOnly) Column(
            modifier = Modifier
                .fillMaxWidth()
                .clip(RoundedCornerShape(8.dp))
                .background(colors.surfaceInset)
                .padding(vertical = 4.dp),
        ) {
            segments.forEach { range ->
                val hScroll = rememberScrollState()
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(hScroll),
                ) {
                    Column(
                        modifier = Modifier.fillMaxWidth(),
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
                            .padding(horizontal = 8.dp, vertical = 6.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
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
                        .padding(horizontal = 8.dp, vertical = 6.dp),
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
private fun DiffFileFilterPill(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    count: Int? = null,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val container by animateColorAsState(
        targetValue = if (selected) tokens.primaryBtnBg else SkeinTheme.cardBg,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "diff-file-pill-bg",
    )
    val fg by animateColorAsState(
        targetValue = if (selected) tokens.primaryBtnText else colors.text,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "diff-file-pill-fg",
    )
    Box(
        modifier = Modifier
            .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
            .clip(CircleShape)
            .clickable(onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Surface(
            shape = CircleShape,
            color = container,
            contentColor = fg,
            border = if (selected) null else BorderStroke(0.5.dp, tokens.hairlineBorder),
        ) {
            Row(
                modifier = Modifier
                    .height(26.dp)
                    .padding(horizontal = 9.dp, vertical = 2.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Text(
                    text = label,
                    style = MaterialTheme.typography.labelSmall.copy(
                        fontSize = 11.5.sp,
                        lineHeight = 14.sp,
                    ),
                    fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                    maxLines = 1,
                    softWrap = false,
                )
                if (count != null && count > 0) {
                    Text(
                        text = "$count",
                        style = SkeinTypographyTokens.monoSmall.copy(
                            fontSize = 10.sp,
                            lineHeight = 12.sp,
                        ),
                        color = if (selected) fg.copy(alpha = 0.8f) else colors.textMuted,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
            }
        }
    }
}

@Composable
private fun DiffPillChipButton(
    label: String,
    icon: ImageVector,
    containerColor: Color,
    contentColor: Color,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    border: BorderStroke? = null,
) {
    Box(
        modifier = modifier
            .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
            .clip(RoundedCornerShape(8.dp))
            .clickable(enabled = enabled, onClick = onClick)
            .alpha(if (enabled) 1f else 0.45f),
        contentAlignment = Alignment.Center,
    ) {
        Surface(
            shape = RoundedCornerShape(7.dp),
            color = containerColor,
            contentColor = contentColor,
            border = border,
        ) {
            Row(
                modifier = Modifier
                    .defaultMinSize(minHeight = 28.dp)
                    .padding(horizontal = 9.dp, vertical = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Icon(
                    imageVector = icon,
                    contentDescription = null,
                    modifier = Modifier.size(12.dp),
                )
                Text(
                    text = label,
                    style = MaterialTheme.typography.labelSmall.copy(
                        fontSize = 11.sp,
                        lineHeight = 14.sp,
                    ),
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    softWrap = false,
                )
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
    val tokens = SkeinTheme.tokens
    val rowBg = when {
        isSelected -> tokens.menuSelectedBg
        line.kind == ProtocolConstants.DIFF_LINE_ADD -> colors.badgeAddition.copy(alpha = 0.08f)
        line.kind == ProtocolConstants.DIFF_LINE_DEL -> colors.badgeDeletion.copy(alpha = 0.08f)
        else -> Color.Transparent
    }
    val gutterColor = when {
        hasNotes || isSelected -> colors.accent
        line.kind == ProtocolConstants.DIFF_LINE_ADD -> colors.badgeAddition.copy(alpha = 0.65f)
        line.kind == ProtocolConstants.DIFF_LINE_DEL -> colors.badgeDeletion.copy(alpha = 0.65f)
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
            .padding(end = 16.dp, top = 3.dp, bottom = 3.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        // 2.dp crisp leading indicator strip
        Box(
            modifier = Modifier
                .width(2.dp)
                .height(16.dp)
                .background(gutterColor),
        )
        Spacer(modifier = Modifier.width(6.dp))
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
            text = clampCodeLineForDisplay(line.text, softWrap = false),
            color = codeColor,
            style = SkeinTypographyTokens.monoSmall,
            softWrap = false,
            maxLines = 1,
        )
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
    val canSave = draft.isNotBlank()

    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(10.dp),
        color = SkeinTheme.cardBg,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Column(
            modifier = Modifier.padding(10.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Icon(
                    imageVector = Icons.AutoMirrored.Outlined.Comment,
                    contentDescription = null,
                    tint = colors.activeControlTint,
                    modifier = Modifier.size(14.dp),
                )
                Text(
                    text = skeinString(SkeinStr.diff_annotation_title, target.lineNo),
                    color = colors.text,
                    style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.sp),
                    fontWeight = FontWeight.SemiBold,
                    modifier = Modifier.weight(1f),
                )
                SkeinPill(
                    label = target.side,
                    accentColor = colors.textMuted,
                    monospace = true,
                )
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.Close,
                    contentDescription = skeinString(SkeinStr.common_cancel),
                    onClick = onCancel,
                    size = 24.dp,
                    iconSize = 13.dp,
                    containerColor = Color.Transparent,
                    contentColor = colors.textMuted,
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
                        .padding(horizontal = 10.dp, vertical = 8.dp),
                ) {
                    if (draft.isEmpty()) {
                        Text(
                            text = skeinString(SkeinStr.diff_annotation_placeholder),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.sp),
                        )
                    }
                    BasicTextField(
                        value = draft,
                        onValueChange = onDraftChanged,
                        modifier = Modifier.fillMaxWidth(),
                        minLines = 2,
                        maxLines = 5,
                        textStyle = MaterialTheme.typography.bodySmall.copy(
                            fontSize = 12.sp,
                            color = colors.text,
                        ),
                        cursorBrush = SolidColor(colors.activeControlTint),
                    )
                }
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.End),
            ) {
                SkeinCompactSurface(
                    onClick = onCancel,
                    shape = RoundedCornerShape(7.dp),
                    color = tokens.secondaryBtnBg,
                    contentColor = colors.text,
                    border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                ) {
                    Box(
                        modifier = Modifier
                            .defaultMinSize(minHeight = 28.dp)
                            .padding(horizontal = 10.dp, vertical = 4.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = skeinString(SkeinStr.common_cancel),
                            style = MaterialTheme.typography.labelSmall.copy(fontSize = 11.5.sp),
                            fontWeight = FontWeight.Medium,
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }
                SkeinCompactSurface(
                    onClick = onSave,
                    enabled = canSave,
                    shape = RoundedCornerShape(7.dp),
                    color = if (canSave) tokens.primaryBtnBg else tokens.secondaryBtnBg,
                    contentColor = if (canSave) tokens.primaryBtnText else colors.textMuted,
                    modifier = Modifier.alpha(if (canSave) 1f else 0.55f),
                ) {
                    Box(
                        modifier = Modifier
                            .defaultMinSize(minHeight = 28.dp)
                            .padding(horizontal = 10.dp, vertical = 4.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = skeinString(SkeinStr.common_save),
                            style = MaterialTheme.typography.labelSmall.copy(fontSize = 11.5.sp),
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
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
        shape = RoundedCornerShape(8.dp),
        color = SkeinTheme.cardBg,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = 10.dp, top = 7.dp, bottom = 7.dp, end = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    Text(
                        text = skeinString(SkeinStr.diff_annotation_title, annotation.line),
                        color = colors.activeControlTint,
                        style = SkeinTypographyTokens.monoSmall.copy(fontSize = 11.sp),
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
                    style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.sp),
                )
            }
            SkeinTonalCircleButton(
                icon = Icons.Outlined.Delete,
                contentDescription = skeinString(SkeinStr.common_remove),
                onClick = onRemove,
                size = 26.dp,
                iconSize = 14.dp,
                containerColor = lerp(colors.surfaceInset, colors.badgeDeletion, 0.14f),
                contentColor = colors.badgeDeletion,
            )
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

    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(topStart = 12.dp, topEnd = 12.dp),
        color = SkeinTheme.sheetBg,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .imePadding()
                .padding(horizontal = 12.dp, vertical = 8.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Surface(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(32.dp),
                shape = RoundedCornerShape(8.dp),
                color = colors.surfaceInset,
                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
            ) {
                Box(
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(horizontal = 10.dp),
                    contentAlignment = Alignment.CenterStart,
                ) {
                    if (notePrompt.isEmpty()) {
                        Text(
                            text = skeinString(SkeinStr.timeline_composer_placeholder),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.sp),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    BasicTextField(
                        value = notePrompt,
                        onValueChange = onNotePromptChanged,
                        singleLine = true,
                        textStyle = MaterialTheme.typography.bodySmall.copy(
                            fontSize = 12.sp,
                            color = colors.text,
                        ),
                        cursorBrush = SolidColor(colors.activeControlTint),
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            }
            SkeinCompactSurface(
                onClick = onSendAll,
                shape = RoundedCornerShape(8.dp),
                color = tokens.primaryBtnBg,
                contentColor = tokens.primaryBtnText,
                pressedScale = 0.97f,
                modifier = Modifier.fillMaxWidth(),
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .defaultMinSize(minHeight = 34.dp)
                        .padding(horizontal = 12.dp, vertical = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.Center,
                ) {
                    Icon(
                        imageVector = Icons.AutoMirrored.Outlined.Send,
                        contentDescription = null,
                        modifier = Modifier.size(13.dp),
                    )
                    Spacer(modifier = Modifier.width(6.dp))
                    Text(
                        text = skeinString(SkeinStr.diff_send_all_notes, count),
                        style = MaterialTheme.typography.labelMedium.copy(fontSize = 11.5.sp),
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
