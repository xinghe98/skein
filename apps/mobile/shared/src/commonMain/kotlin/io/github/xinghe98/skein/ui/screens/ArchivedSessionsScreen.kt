package io.github.xinghe98.skein.ui.screens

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
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Archive
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.outlined.Unarchive
import androidx.compose.material3.Icon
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
import androidx.compose.ui.graphics.RectangleShape
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.SkeinBackButton
import io.github.xinghe98.skein.ui.components.SkeinEmptyState
import io.github.xinghe98.skein.ui.components.SkeinTonalCircleButton
import io.github.xinghe98.skein.ui.components.SkeinTopBar
import io.github.xinghe98.skein.ui.components.buildUniqueLazyKeys
import io.github.xinghe98.skein.ui.components.skeinDisabledGrayscale
import io.github.xinghe98.skein.ui.components.skeinInsetGroupBorder
import io.github.xinghe98.skein.ui.components.skeinSegmentShape
import io.github.xinghe98.skein.ui.theme.BraidedThinkingIndicator
import io.github.xinghe98.skein.ui.theme.SkeinTheme

@Composable
fun ArchivedSessionsScreen(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    onBack: (() -> Unit)? = null,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val listState = rememberLazyListState()
    val isAppLocked = uiState.isAppConnectionLocked

    var searchQuery by rememberSaveable { mutableStateOf("") }
    var openSwipeSessionId by remember { mutableStateOf<String?>(null) }
    var renamingSession by remember { mutableStateOf<Session?>(null) }
    val deleteConfirmState = remember { DeleteSessionConfirmState() }

    val hostNames = remember(uiState.hosts) {
        uiState.hosts.associate { it.host.id to it.host.name.ifBlank { it.host.id } }
    }
    val projectMap = remember(uiState.projects) {
        uiState.projects.associateBy { it.id }
    }
    val approvalsBySession = remember(uiState.approvals) {
        uiState.approvals.groupBy { it.sessionId }
    }
    val allKnownSessions = remember(uiState.sessions, uiState.archivedSessions) {
        uiState.sessions + uiState.archivedSessions
    }

    val allArchived = remember(uiState.archivedSessions, uiState.sessions) {
        val merged = LinkedHashMap<String, Session>()
        val blankIdSessions = mutableListOf<Session>()
        uiState.archivedSessions.forEach { s ->
            if (s.ephemeral) return@forEach
            val normalized = if (s.archived) s else s.copy(archived = true)
            if (s.id.isBlank()) {
                blankIdSessions += normalized
            } else {
                merged[s.id] = normalized
            }
        }
        uiState.sessions.forEach { s ->
            if (s.archived && !s.ephemeral) {
                if (s.id.isBlank()) {
                    blankIdSessions += s
                } else if (s.id !in merged) {
                    merged[s.id] = s
                }
            }
        }
        (merged.values + blankIdSessions).sortedByDescending { it.updatedAt }
    }

    val filteredArchived = remember(allArchived, searchQuery, projectMap, hostNames) {
        val q = searchQuery.trim().lowercase()
        val base = if (q.isEmpty()) {
            allArchived
        } else {
            allArchived.filter { s ->
                val proj = projectMap[s.projectId]
                val projName = proj?.name.orEmpty()
                val hostName = hostNames[s.hostId].orEmpty()
                val branch = if (proj?.isGit != false) s.sourceContext?.branch.orEmpty() else ""
                s.title.lowercase().contains(q) ||
                    s.id.lowercase().contains(q) ||
                    projName.lowercase().contains(q) ||
                    hostName.lowercase().contains(q) ||
                    branch.lowercase().contains(q) ||
                    s.harness.lowercase().contains(q)
            }
        }
        val seenIds = HashSet<String>()
        base.filter { s -> s.id.isBlank() || seenIds.add(s.id) }
    }
    val filteredArchivedKeys = remember(filteredArchived) {
        buildUniqueLazyKeys(
            items = filteredArchived,
            reservedKeys = setOf("archived-loading", "archived-empty", "archived-swipe-hint"),
        ) { idx, s ->
            "archived:${s.id.ifBlank { "idx-$idx" }}"
        }
    }

    LaunchedEffect(searchQuery) {
        openSwipeSessionId = null
    }
    LaunchedEffect(allArchived, openSwipeSessionId) {
        val currentOpenId = openSwipeSessionId
        if (currentOpenId != null && allArchived.none { it.id == currentOpenId }) {
            openSwipeSessionId = null
        }
    }

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(SkeinTheme.paneCanvas)
            .navigationBarsPadding(),
    ) {
        SkeinTopBar(
            title = skeinString(SkeinStr.archived_sessions_title),
            navigationIcon = onBack?.let { backHandler ->
                {
                    SkeinBackButton(
                        onClick = backHandler,
                        contentDescription = skeinString(SkeinStr.nav_back),
                    )
                }
            },
            actions = {
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.Refresh,
                    contentDescription = skeinString(SkeinStr.common_refresh),
                    onClick = {
                        openSwipeSessionId = null
                        actions.onRefreshArchivedSessions()
                    },
                    enabled = !uiState.archivedSessionsLoading && !isAppLocked,
                    size = 32.dp,
                    iconSize = 16.dp,
                )
            },
        )

        if (allArchived.isNotEmpty()) {
            Surface(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp, vertical = 8.dp),
                shape = RoundedCornerShape(10.dp),
                color = SkeinTheme.cardBg,
                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(38.dp)
                        .padding(horizontal = 10.dp),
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
                        if (searchQuery.isEmpty()) {
                            Text(
                                text = skeinString(SkeinStr.archived_sessions_search_placeholder),
                                color = colors.textMuted,
                                style = MaterialTheme.typography.bodyMedium.copy(fontSize = 13.5.sp),
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        BasicTextField(
                            value = searchQuery,
                            onValueChange = { searchQuery = it },
                            singleLine = true,
                            textStyle = MaterialTheme.typography.bodyMedium.copy(
                                fontSize = 13.5.sp,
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
                            size = 26.dp,
                            iconSize = 14.dp,
                            containerColor = tokens.secondaryBtnBg,
                            contentColor = colors.textMuted,
                        )
                    }
                }
            }
        }

        LazyColumn(
            state = listState,
            userScrollEnabled = !isAppLocked,
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth()
                .skeinDisabledGrayscale(disabled = isAppLocked),
            contentPadding = PaddingValues(
                top = 4.dp,
                bottom = 32.dp,
            ),
        ) {
            if (uiState.archivedSessionsLoading && allArchived.isEmpty()) {
                item(key = "archived-loading") {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 24.dp, vertical = 48.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        BraidedThinkingIndicator(
                            color = colors.activeControlTint,
                            modifier = Modifier.size(width = 24.dp, height = 14.dp),
                        )
                        Text(
                            text = skeinString(SkeinStr.archived_sessions_loading),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodyMedium,
                        )
                    }
                }
            } else if (filteredArchived.isEmpty()) {
                item(key = "archived-empty") {
                    SkeinEmptyState(
                        icon = Icons.Outlined.Archive,
                        title = skeinString(SkeinStr.archived_sessions_empty_title),
                        body = skeinString(SkeinStr.archived_sessions_empty_body),
                    )
                }
            } else {
                item(key = "archived-swipe-hint") {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .defaultMinSize(minHeight = 28.dp)
                            .padding(horizontal = 18.dp, vertical = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.Unarchive,
                            contentDescription = null,
                            tint = colors.textMuted,
                            modifier = Modifier.size(14.dp),
                        )
                        Text(
                            text = skeinString(SkeinStr.archived_sessions_swipe_hint),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodySmall,
                        )
                    }
                }

                itemsIndexed(
                    items = filteredArchived,
                    key = { idx, _ -> filteredArchivedKeys[idx] },
                ) { index, session ->
                    val shape = skeinSegmentShape(index, filteredArchived.size, outer = 12.dp, inner = 0.dp)
                    val showDivider = index < filteredArchived.lastIndex
                    val pendingApprovals = approvalsBySession[session.id].orEmpty()
                    val pendingApproval = pendingApprovals.firstOrNull()
                        ?: uiState.digests[session.id]?.pendingApproval
                    val project = projectMap[session.projectId]
                    val isGitProject = project?.isGit != false
                    val projectName = project?.name.orEmpty()
                        .ifBlank { hostNames[session.hostId] ?: session.hostId }
                    val branch = if (isGitProject) resolveSourceBranch(session, uiState) else ""
                    val overlapCount = maxOf(
                        uiState.overlapsForSession(session.id).size,
                        uiState.digests[session.id]?.overlapCount ?: 0,
                    )
                    val parentDisplayTitle = if (session.parentSessionId.isNotBlank()) {
                        resolveParentLineage(session = session, sessions = allKnownSessions)?.displayTitle.orEmpty()
                    } else {
                        ""
                    }
                    val isSwipeRevealed = openSwipeSessionId == session.id

                    Box(
                        modifier = Modifier
                            .animateItem()
                            .padding(horizontal = 16.dp)
                            .skeinInsetGroupBorder(
                                index = index,
                                count = filteredArchived.size,
                                outerRadius = 12.dp,
                                borderColor = tokens.hairlineBorder,
                            ),
                    ) {
                        SwipeableSkeinSessionRow(
                            sessionId = session.id,
                            shape = shape,
                            enableSwipeArchive = false,
                            isRenameRevealed = isSwipeRevealed,
                            onRenameRevealedChange = { revealed ->
                                if (revealed) {
                                    openSwipeSessionId = session.id
                                } else if (openSwipeSessionId == session.id) {
                                    openSwipeSessionId = null
                                }
                            },
                            onRename = {
                                openSwipeSessionId = null
                                renamingSession = session
                            },
                            onArchive = {},
                            isArchived = true,
                            onReactivate = {
                                openSwipeSessionId = null
                                actions.onArchiveSession(session.id, false)
                            },
                        ) { isSwipeRevealedOrOffset, isSwipeOffset, onDismissSwipe ->
                            SkeinSessionRow(
                                session = session,
                                digest = uiState.digests[session.id],
                                projectName = projectName,
                                projectIconPngBase64 = project?.iconPngBase64.orEmpty(),
                                projectIconHash = project?.iconHash.orEmpty(),
                                branch = branch,
                                isGitProject = isGitProject,
                                overlapCount = overlapCount,
                                pendingApproval = pendingApproval,
                                pendingApprovalCount = maxOf(pendingApprovals.size, session.unreadApprovals),
                                shape = if (isSwipeOffset) RectangleShape else shape,
                                showBottomDivider = showDivider,
                                selected = false,
                                showProjectBadge = true,
                                lineageDepth = 0,
                                parentDisplayTitle = parentDisplayTitle,
                                onClick = {
                                    if (isSwipeRevealedOrOffset) {
                                        onDismissSwipe()
                                    } else {
                                        if (openSwipeSessionId != null) {
                                            openSwipeSessionId = null
                                        }
                                        actions.onOpenThread(session.id)
                                    }
                                },
                                onBeforeOpenMenu = {
                                    if (openSwipeSessionId != null) {
                                        openSwipeSessionId = null
                                    }
                                },
                                onRename = { renamingSession = session },
                                onToggleArchive = { actions.onArchiveSession(session.id, false) },
                                onSleep = { actions.onSleepSession(session.id) },
                                onToggleUnread = { actions.onSetSessionUnread(session.id, !session.unread) },
                                onToggleMute = { actions.onSetSessionMuted(session.id, !session.muted) },
                                onDelete = { deleteConfirmState.request(session) },
                            )
                        }
                    }
                }
            }
        }
    }

    renamingSession?.let { target ->
        RenameSessionDialog(
            currentTitle = target.title,
            onDismiss = { renamingSession = null },
            onSave = { newTitle ->
                actions.onRenameSession(target.id, newTitle)
                renamingSession = null
            },
        )
    }

    deleteConfirmState.pendingSession?.let { target ->
        DeleteSessionConfirmDialog(
            sessionTitle = target.title.ifBlank { target.id },
            onDismiss = { deleteConfirmState.cancel() },
            onConfirm = { deleteConfirmState.confirm(actions.onDeleteSession) },
        )
    }
}
