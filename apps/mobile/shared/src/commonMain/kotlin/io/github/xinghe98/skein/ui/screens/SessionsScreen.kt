package io.github.xinghe98.skein.ui.screens

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AccountTree
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Archive
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.CreateNewFolder
import androidx.compose.material.icons.outlined.DeleteOutline
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.FolderOpen
import androidx.compose.material.icons.outlined.Forum
import androidx.compose.material.icons.outlined.KeyboardArrowDown
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.SwapVert
import androidx.compose.material.icons.outlined.Unarchive
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExtendedFloatingActionButton
import androidx.compose.material3.FloatingActionButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.SwipeToDismissBox
import androidx.compose.material3.SwipeToDismissBoxValue
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberSwipeToDismissBoxState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.IsoTimeParser
import io.github.xinghe98.skein.platform.currentEpochMillis
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import io.github.xinghe98.skein.protocol.SidebarGroup
import io.github.xinghe98.skein.protocol.SidebarGroupingFallback
import io.github.xinghe98.skein.state.MainTab
import io.github.xinghe98.skein.state.SessionFilter
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.BrandLogo
import io.github.xinghe98.skein.ui.components.DiffStatsText
import io.github.xinghe98.skein.ui.components.RiskBoundaryBadge
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.ZeronEmptyState
import io.github.xinghe98.skein.ui.components.ZeronFloatingChromeBottomPadding
import io.github.xinghe98.skein.ui.components.ZeronHarnessTile
import io.github.xinghe98.skein.ui.components.ZeronPill
import io.github.xinghe98.skein.ui.components.ZeronProjectTile
import io.github.xinghe98.skein.ui.components.ZeronSearchPillBar
import io.github.xinghe98.skein.ui.components.ZeronSectionHeader
import io.github.xinghe98.skein.ui.components.ZeronSegmentedGap
import io.github.xinghe98.skein.ui.components.ZeronSegmentedRow
import io.github.xinghe98.skein.ui.components.ZeronStatusBarScrim
import io.github.xinghe98.skein.ui.components.ZeronTonalCircleButton
import io.github.xinghe98.skein.ui.components.harnessShortName
import io.github.xinghe98.skein.ui.components.resolveHarnessBrand
import io.github.xinghe98.skein.ui.components.skeinOutlinedButtonColors
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.components.stripMarkdownForPreview
import io.github.xinghe98.skein.ui.components.zeronSegmentShape
import io.github.xinghe98.skein.ui.theme.BraidedThinkingIndicator
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.zeronPressScale
import org.jetbrains.compose.ui.tooling.preview.Preview

private val SearchPillTotalHeight = 70.dp

@Composable
fun SessionsScreen(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    modifier: Modifier = Modifier,
    selectedSessionId: String? = null,
    compactPane: Boolean = false,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    var workingExpanded by rememberSaveable { mutableStateOf(true) }
    var readyExpanded by rememberSaveable { mutableStateOf(true) }
    var renamingSession by remember { mutableStateOf<Session?>(null) }

    val hostNames = remember(uiState.hosts) {
        uiState.hosts.associate { it.host.id to it.host.name.ifBlank { it.host.id } }
    }
    val projectMap = remember(uiState.projects) {
        uiState.projects.associateBy { it.id }
    }
    val sessionById = remember(uiState.sessions) {
        uiState.sessions.associateBy { it.id }
    }
    val approvalsBySession = remember(uiState.approvals) {
        uiState.approvals.groupBy { it.sessionId }
    }

    val liveHostCount = remember(uiState.hosts) {
        uiState.hosts.count { it.isLive || it.host.connected }
    }
    val totalHostCount = uiState.hosts.size
    val avatarInitial = remember(uiState.hosts) {
        val primary = uiState.hosts.firstOrNull { it.isLive || it.host.connected } ?: uiState.hosts.firstOrNull()
        primary?.host?.name?.trim()?.take(1)?.uppercase()?.ifEmpty { "S" } ?: "S"
    }

    // Unfiltered live counts for filter chip badges (Zeron liveCounts parity)
    val allUnarchived = remember(uiState.sessions) {
        uiState.sessions.filterNot { it.archived }
    }
    val needsApprovalBadgeCount = remember(allUnarchived) {
        allUnarchived.count { s ->
            s.status == ProtocolConstants.SESSION_WAITING_APPROVAL ||
                s.unreadApprovals > 0 ||
                s.status == ProtocolConstants.SESSION_ERROR
        }
    }
    val runningBadgeCount = remember(allUnarchived) {
        allUnarchived.count { s -> s.status == ProtocolConstants.SESSION_RUNNING }
    }

    fun matchesFilter(session: Session): Boolean = when (uiState.sessionFilter) {
        SessionFilter.ALL -> true
        SessionFilter.NEEDS_APPROVAL ->
            session.status == ProtocolConstants.SESSION_WAITING_APPROVAL ||
                session.unreadApprovals > 0 ||
                session.status == ProtocolConstants.SESSION_ERROR
        SessionFilter.RUNNING -> session.status == ProtocolConstants.SESSION_RUNNING
        SessionFilter.IDLE -> session.status == ProtocolConstants.SESSION_IDLE
    }

    val rawGroups = remember(
        uiState.sessions,
        uiState.projects,
        uiState.hosts,
        uiState.approvals,
        uiState.groupMode,
        uiState.sortOrder,
        uiState.groupedSessions,
        actions.groupedSessions,
    ) {
        when {
            actions.groupedSessions != null ->
                actions.groupedSessions.invoke(uiState.groupMode, uiState.sortOrder, "")
            uiState.groupedSessions.isNotEmpty() ->
                uiState.groupedSessions
            else ->
                SidebarGroupingFallback.groupSessions(
                    snap = uiState.toGroupingSnapshot(),
                    mode = uiState.groupMode,
                    sortOrder = uiState.sortOrder,
                    query = "",
                )
        }
    }

    fun resolveGroupSessions(
        group: SidebarGroup,
        includeArchived: Boolean = uiState.showArchivedSessions,
    ): List<Session> =
        group.sessionIds.mapNotNull { sid ->
            val sess = sessionById[sid] ?: return@mapNotNull null
            if (!includeArchived && sess.archived) return@mapNotNull null
            if (!matchesFilter(sess)) return@mapNotNull null
            sess
        }

    val archivedSessions = remember(rawGroups, uiState.sessions, uiState.sortOrder) {
        val fromGroups = rawGroups.flatMap { group ->
            group.sessionIds.mapNotNull { sid -> sessionById[sid]?.takeIf { it.archived } }
        }
        if (fromGroups.isNotEmpty()) {
            fromGroups.distinctBy { it.id }
        } else {
            val allArchived = uiState.sessions.filter { it.archived }.toMutableList()
            SidebarGroupingFallback.sortSessionsForSidebar(allArchived, uiState.sortOrder)
            allArchived
        }
    }

    val containerBg = if (compactPane && uiState.insetCards) tokens.cardBg else colors.background
    val horizontalPad = if (compactPane) 12.dp else 16.dp

    val listState = rememberLazyListState()
    val density = LocalDensity.current
    val statusBarTop = WindowInsets.statusBars.asPaddingValues().calculateTopPadding()
    val navBarBottom = WindowInsets.navigationBars.asPaddingValues().calculateBottomPadding()
    val barSpace = with(density) { (statusBarTop + SearchPillTotalHeight + 8.dp).toPx() }
    var barHidden by remember { mutableFloatStateOf(0f) }
    var fabExpanded by rememberSaveable { mutableStateOf(true) }

    val scrollConnection = remember(barSpace) {
        object : NestedScrollConnection {
            override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
                barHidden = (barHidden - available.y).coerceIn(0f, barSpace)
                if (available.y < -4f) {
                    fabExpanded = false
                } else if (available.y > 4f) {
                    fabExpanded = true
                }
                return Offset.Zero
            }
        }
    }

    val atTop by remember(listState) {
        derivedStateOf { listState.firstVisibleItemIndex == 0 && listState.firstVisibleItemScrollOffset < 8 }
    }
    val scrolled by remember(listState) {
        derivedStateOf { listState.firstVisibleItemIndex > 0 || listState.firstVisibleItemScrollOffset > 0 }
    }
    LaunchedEffect(atTop) {
        if (atTop) {
            barHidden = 0f
            fabExpanded = true
        }
    }

    val onNewThreadClick: () -> Unit = {
        if (uiState.projects.isNotEmpty()) {
            val activeProjId = uiState.sessions.firstOrNull { it.id == selectedSessionId }?.projectId
            val targetProj = uiState.projects.firstOrNull { it.id == activeProjId }
                ?: uiState.projects.first()
            actions.onStartDraftSession(targetProj.hostId, targetProj.id, "")
        } else {
            actions.onOpenProjectModal()
        }
    }

    val topContentPadding = statusBarTop + SearchPillTotalHeight + 4.dp
    val bottomContentPadding = if (compactPane) {
        84.dp
    } else {
        ZeronFloatingChromeBottomPadding + 56.dp + navBarBottom
    }

    Box(
        modifier = modifier
            .fillMaxSize()
            .background(containerBg)
            .nestedScroll(scrollConnection),
    ) {
        LazyColumn(
            state = listState,
            modifier = Modifier.fillMaxSize(),
            contentPadding = PaddingValues(
                top = topContentPadding,
                bottom = bottomContentPadding,
            ),
        ) {
            // Subtle syncing indicator when any host is catching up
            if (uiState.isAnyHostSyncing) {
                item(key = "sync-status") {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clickable { actions.onSelectTab(MainTab.HOSTS) }
                            .padding(horizontal = horizontalPad + 8.dp, vertical = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        BraidedThinkingIndicator(
                            color = tokens.statusApproval,
                            modifier = Modifier.size(width = 18.dp, height = 12.dp),
                        )
                        val syncText = buildString {
                            append(skeinString(SkeinStr.phase_syncing_seq))
                            if (uiState.syncProgressLabelArg.isNotBlank()) {
                                append(" · ")
                                append(uiState.syncProgressLabelArg)
                            }
                        }
                        Text(
                            text = syncText,
                            style = MaterialTheme.typography.labelLarge,
                            color = tokens.statusApproval,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
            }

            // Touch-ergonomic 6-mode Group By + 2-mode Sort By Zeron pill trigger (>= 48.dp)
            item(key = "group-sort-trigger") {
                ZeronGroupSortTrigger(
                    activeMode = uiState.groupMode,
                    activeSort = uiState.sortOrder,
                    onSelectMode = actions.onSetGroupMode,
                    onSelectSort = actions.onSetSortOrder,
                    modifier = Modifier.padding(horizontal = horizontalPad, vertical = 4.dp),
                )
            }

            // Scrollable ZeronPill status filter strip
            item(key = "filters") {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState())
                        .padding(horizontal = horizontalPad, vertical = 8.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    ZeronPill(
                        label = skeinString(SkeinStr.sessions_filter_all),
                        selected = uiState.sessionFilter == SessionFilter.ALL,
                        onClick = { actions.onSelectSessionFilter(SessionFilter.ALL) },
                    )
                    ZeronPill(
                        label = skeinString(SkeinStr.sessions_filter_needs_approval),
                        selected = uiState.sessionFilter == SessionFilter.NEEDS_APPROVAL,
                        onClick = { actions.onSelectSessionFilter(SessionFilter.NEEDS_APPROVAL) },
                        count = needsApprovalBadgeCount,
                    )
                    ZeronPill(
                        label = skeinString(SkeinStr.sessions_filter_running),
                        selected = uiState.sessionFilter == SessionFilter.RUNNING,
                        onClick = { actions.onSelectSessionFilter(SessionFilter.RUNNING) },
                        count = runningBadgeCount,
                    )
                    ZeronPill(
                        label = skeinString(SkeinStr.sessions_filter_idle),
                        selected = uiState.sessionFilter == SessionFilter.IDLE,
                        onClick = { actions.onSelectSessionFilter(SessionFilter.IDLE) },
                    )
                }
            }

            when (uiState.groupMode) {
                SessionGroupMode.ATTENTION -> {
                    val orderedUnarchived = rawGroups.flatMap { resolveGroupSessions(it, includeArchived = false) }
                    val needsYouList = orderedUnarchived.filter { s ->
                        val hasAppr = approvalsBySession[s.id].orEmpty().isNotEmpty() || s.unreadApprovals > 0
                        SidebarGroupingFallback.sessionStatusBucket(s.status, hasAppr) == ProtocolConstants.SIDEBAR_STATUS_NEEDS_YOU
                    }
                    val workingList = orderedUnarchived.filter { s ->
                        val hasAppr = approvalsBySession[s.id].orEmpty().isNotEmpty() || s.unreadApprovals > 0
                        SidebarGroupingFallback.sessionStatusBucket(s.status, hasAppr) == ProtocolConstants.SIDEBAR_STATUS_WORKING
                    }
                    val readyList = orderedUnarchived.filter { s ->
                        val hasAppr = approvalsBySession[s.id].orEmpty().isNotEmpty() || s.unreadApprovals > 0
                        SidebarGroupingFallback.sessionStatusBucket(s.status, hasAppr) == ProtocolConstants.SIDEBAR_STATUS_SETTLED
                    }

                    if (uiState.projects.isEmpty() && uiState.sessions.isEmpty() && !uiState.projectModalDismissedEmpty) {
                        item(key = "empty-onboarding") {
                            Box(modifier = Modifier.padding(horizontal = horizontalPad, vertical = Space2)) {
                                EmptyProjectOnboardingCard(
                                    onOpenProject = actions.onOpenProjectModal,
                                    onDismiss = { actions.onCloseProjectModal(true) },
                                )
                            }
                        }
                    } else {
                        // Bucket 1: Needs You
                        if (needsYouList.isNotEmpty()) {
                            item(key = "header-needs-you") {
                                val hasError = needsYouList.any { it.status == ProtocolConstants.SESSION_ERROR }
                                ZeronSectionHeader(
                                    title = stripParenCount(
                                        skeinString(SkeinStr.sidebar_bucket_needs_you, needsYouList.size),
                                    ),
                                    count = needsYouList.size,
                                    accentColor = if (hasError) tokens.statusFailed else tokens.statusApproval,
                                    modifier = Modifier.animateItem(),
                                    trailing = {
                                        TextButton(
                                            onClick = {
                                                val curIdx = needsYouList.indexOfFirst { it.id == selectedSessionId }
                                                val nextIdx = if (curIdx >= 0) (curIdx + 1) % needsYouList.size else 0
                                                actions.onOpenThread(needsYouList[nextIdx].id)
                                            },
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 2.dp),
                                            modifier = Modifier.defaultMinSize(minHeight = 32.dp),
                                        ) {
                                            Text(
                                                text = skeinString(SkeinStr.sidebar_jump_needs_you),
                                                color = colors.accent,
                                                style = MaterialTheme.typography.labelLarge,
                                                fontWeight = FontWeight.SemiBold,
                                            )
                                        }
                                    },
                                )
                            }
                            zeronSessionBucketItems(
                                keyPrefix = "ny",
                                sessions = needsYouList,
                                uiState = uiState,
                                actions = actions,
                                projectMap = projectMap,
                                hostNames = hostNames,
                                approvalsBySession = approvalsBySession,
                                selectedSessionId = selectedSessionId,
                                compactPane = compactPane,
                                horizontalPad = horizontalPad,
                                showProjectBadge = true,
                                enableSwipeArchive = true,
                                onRequestRename = { renamingSession = it },
                            )
                        }

                        // Bucket 2: Working (collapsible)
                        if (workingList.isNotEmpty()) {
                            item(key = "header-working") {
                                ZeronSectionHeader(
                                    title = stripParenCount(
                                        skeinString(SkeinStr.sidebar_bucket_working, workingList.size),
                                    ),
                                    count = workingList.size,
                                    accentColor = tokens.statusWorking,
                                    collapsed = !workingExpanded,
                                    onToggle = { workingExpanded = !workingExpanded },
                                    modifier = Modifier.animateItem(),
                                )
                            }
                            if (workingExpanded) {
                                zeronSessionBucketItems(
                                    keyPrefix = "wk",
                                    sessions = workingList,
                                    uiState = uiState,
                                    actions = actions,
                                    projectMap = projectMap,
                                    hostNames = hostNames,
                                    approvalsBySession = approvalsBySession,
                                    selectedSessionId = selectedSessionId,
                                    compactPane = compactPane,
                                    horizontalPad = horizontalPad,
                                    showProjectBadge = true,
                                    enableSwipeArchive = true,
                                    onRequestRename = { renamingSession = it },
                                )
                            }
                        }

                        // Bucket 3: Ready (collapsible)
                        if (readyList.isNotEmpty()) {
                            item(key = "header-ready") {
                                ZeronSectionHeader(
                                    title = stripParenCount(
                                        skeinString(SkeinStr.sidebar_bucket_ready, readyList.size),
                                    ),
                                    count = readyList.size,
                                    accentColor = colors.accent,
                                    collapsed = !readyExpanded,
                                    onToggle = { readyExpanded = !readyExpanded },
                                    modifier = Modifier.animateItem(),
                                )
                            }
                            if (readyExpanded) {
                                zeronSessionBucketItems(
                                    keyPrefix = "rd",
                                    sessions = readyList,
                                    uiState = uiState,
                                    actions = actions,
                                    projectMap = projectMap,
                                    hostNames = hostNames,
                                    approvalsBySession = approvalsBySession,
                                    selectedSessionId = selectedSessionId,
                                    compactPane = compactPane,
                                    horizontalPad = horizontalPad,
                                    showProjectBadge = true,
                                    enableSwipeArchive = true,
                                    onRequestRename = { renamingSession = it },
                                )
                            }
                        }

                        if (needsYouList.isEmpty() && workingList.isEmpty() && readyList.isEmpty()) {
                            item(key = "all-clear") {
                                ZeronEmptyState(
                                    icon = Icons.Outlined.Forum,
                                    title = skeinString(SkeinStr.sidebar_all_clear),
                                    body = skeinString(SkeinStr.sessions_empty),
                                )
                            }
                        }

                        // Bucket 4: Collapsible Archived Drawer
                        if (archivedSessions.isNotEmpty() || uiState.showArchivedSessions) {
                            item(key = "header-archived") {
                                ZeronSectionHeader(
                                    title = skeinString(SkeinStr.sidebar_archived_badge),
                                    count = archivedSessions.size,
                                    accentColor = tokens.statusMuted,
                                    collapsed = !uiState.showArchivedSessions,
                                    onToggle = { actions.onSetShowArchivedSessions(!uiState.showArchivedSessions) },
                                    modifier = Modifier.animateItem(),
                                )
                            }
                            if (uiState.showArchivedSessions) {
                                zeronSessionBucketItems(
                                    keyPrefix = "ar",
                                    sessions = archivedSessions,
                                    uiState = uiState,
                                    actions = actions,
                                    projectMap = projectMap,
                                    hostNames = hostNames,
                                    approvalsBySession = approvalsBySession,
                                    selectedSessionId = selectedSessionId,
                                    compactPane = compactPane,
                                    horizontalPad = horizontalPad,
                                    showProjectBadge = true,
                                    enableSwipeArchive = false,
                                    onRequestRename = { renamingSession = it },
                                )
                            }
                        }
                    }
                }

                SessionGroupMode.PROJECTS -> {
                    val projectDisplayGroups = rawGroups.mapNotNull { group ->
                        val sessionsInGroup = resolveGroupSessions(group)
                        val isRegisteredProject = projectMap.containsKey(group.projectId)
                        val retainEmptyProject = isRegisteredProject && uiState.sessionFilter == SessionFilter.ALL
                        if (sessionsInGroup.isNotEmpty() || retainEmptyProject) {
                            group to sessionsInGroup
                        } else {
                            null
                        }
                    }

                    if (uiState.projects.isEmpty() && uiState.sessions.isEmpty() && !uiState.projectModalDismissedEmpty) {
                        item(key = "projects-empty") {
                            Box(modifier = Modifier.padding(horizontal = horizontalPad, vertical = Space2)) {
                                EmptyProjectOnboardingCard(
                                    onOpenProject = actions.onOpenProjectModal,
                                    onDismiss = { actions.onCloseProjectModal(true) },
                                )
                            }
                        }
                    } else if (projectDisplayGroups.isEmpty()) {
                        item(key = "all-clear-proj") {
                            ZeronEmptyState(
                                icon = Icons.Outlined.Forum,
                                title = skeinString(SkeinStr.sidebar_all_clear),
                                body = skeinString(SkeinStr.sessions_empty),
                            )
                        }
                    } else {
                        projectDisplayGroups.forEach { (group, groupSessions) ->
                            val isCollapsed = group.key in uiState.collapsedGroupKeys
                            val registeredProject = projectMap[group.projectId]

                            if (registeredProject != null) {
                                val wtCount = uiState.worktrees[registeredProject.id]?.size ?: 0
                                val hostLabel = group.subtitle.ifBlank {
                                    hostNames[registeredProject.hostId] ?: registeredProject.hostId
                                }
                                item(key = "proj-hdr:${group.key}") {
                                    ProjectSectionHeader(
                                        project = registeredProject,
                                        hostLabel = hostLabel,
                                        worktreeCount = wtCount,
                                        sessionCount = groupSessions.size,
                                        collapsed = isCollapsed,
                                        onToggle = { actions.onToggleGroupCollapsed(group.key) },
                                        onNewDraft = {
                                            actions.onStartDraftSession(registeredProject.hostId, registeredProject.id, "")
                                        },
                                        onRefreshWorktrees = {
                                            actions.onRefreshWorktrees(registeredProject.hostId, registeredProject.id)
                                            actions.onRefreshBranches(registeredProject.hostId, registeredProject.id)
                                        },
                                        onRemoveProject = {
                                            actions.onRemoveProject(registeredProject.hostId, registeredProject.id)
                                        },
                                        modifier = Modifier.animateItem(),
                                    )
                                }
                            } else {
                                item(key = "proj-orphan-hdr:${group.key}") {
                                    val orphanTitle = if (group.projectId.isBlank() || group.projectId == "unassigned") {
                                        skeinString(SkeinStr.sidebar_no_project)
                                    } else {
                                        group.label.ifBlank { group.projectId }
                                    }
                                    ZeronSectionHeader(
                                        title = orphanTitle,
                                        count = groupSessions.size,
                                        accentColor = colors.textMuted,
                                        collapsed = isCollapsed,
                                        onToggle = { actions.onToggleGroupCollapsed(group.key) },
                                        modifier = Modifier.animateItem(),
                                    )
                                }
                            }

                            if (!isCollapsed) {
                                if (groupSessions.isEmpty() && registeredProject != null) {
                                    item(key = "proj-empty:${group.key}") {
                                        Box(
                                            modifier = Modifier
                                                .animateItem()
                                                .padding(horizontal = horizontalPad, vertical = 2.dp),
                                        ) {
                                            ZeronSegmentedRow(
                                                shape = zeronSegmentShape(0, 1),
                                                onClick = {
                                                    actions.onStartDraftSession(registeredProject.hostId, registeredProject.id, "")
                                                },
                                            ) {
                                                Row(
                                                    modifier = Modifier.fillMaxWidth(),
                                                    verticalAlignment = Alignment.CenterVertically,
                                                    horizontalArrangement = Arrangement.SpaceBetween,
                                                ) {
                                                    Text(
                                                        text = skeinString(SkeinStr.sidebar_project_empty_threads),
                                                        color = colors.textMuted,
                                                        style = MaterialTheme.typography.bodyMedium,
                                                    )
                                                    Icon(
                                                        imageVector = Icons.Outlined.Add,
                                                        contentDescription = skeinString(SkeinStr.sidebar_new_thread),
                                                        tint = colors.accent,
                                                        modifier = Modifier.size(18.dp),
                                                    )
                                                }
                                            }
                                        }
                                    }
                                } else {
                                    zeronSessionBucketItems(
                                        keyPrefix = "pj:${group.key}",
                                        sessions = groupSessions,
                                        uiState = uiState,
                                        actions = actions,
                                        projectMap = projectMap,
                                        hostNames = hostNames,
                                        approvalsBySession = approvalsBySession,
                                        selectedSessionId = selectedSessionId,
                                        compactPane = compactPane,
                                        horizontalPad = horizontalPad,
                                        showProjectBadge = registeredProject == null,
                                        enableSwipeArchive = true,
                                        onRequestRename = { renamingSession = it },
                                    )
                                }
                            }
                        }
                    }
                }

                SessionGroupMode.STATUS,
                SessionGroupMode.HOST,
                SessionGroupMode.HARNESS,
                -> {
                    val displayGroups = rawGroups.mapNotNull { group ->
                        val sessionsInGroup = resolveGroupSessions(group)
                        if (sessionsInGroup.isNotEmpty()) group to sessionsInGroup else null
                    }

                    if (uiState.projects.isEmpty() && uiState.sessions.isEmpty() && !uiState.projectModalDismissedEmpty) {
                        item(key = "grouped-empty-onboarding") {
                            Box(modifier = Modifier.padding(horizontal = horizontalPad, vertical = Space2)) {
                                EmptyProjectOnboardingCard(
                                    onOpenProject = actions.onOpenProjectModal,
                                    onDismiss = { actions.onCloseProjectModal(true) },
                                )
                            }
                        }
                    } else if (displayGroups.isEmpty()) {
                        item(key = "all-clear-grouped") {
                            ZeronEmptyState(
                                icon = Icons.Outlined.Forum,
                                title = skeinString(SkeinStr.sidebar_all_clear),
                                body = skeinString(SkeinStr.sessions_empty),
                            )
                        }
                    } else {
                        displayGroups.forEach { (group, groupSessions) ->
                            val isCollapsed = group.key in uiState.collapsedGroupKeys
                            item(key = "sec-hdr:${group.key}") {
                                when (uiState.groupMode) {
                                    SessionGroupMode.STATUS -> {
                                        val dotColor = when (group.label) {
                                            ProtocolConstants.SIDEBAR_STATUS_NEEDS_YOU ->
                                                if (groupSessions.any { it.status == ProtocolConstants.SESSION_ERROR }) {
                                                    tokens.statusFailed
                                                } else {
                                                    tokens.statusApproval
                                                }
                                            ProtocolConstants.SIDEBAR_STATUS_WORKING -> tokens.statusWorking
                                            else -> tokens.statusDone
                                        }
                                        ZeronClassifiedGroupHeader(
                                            title = localizedStatusBucketLabel(group.label),
                                            count = groupSessions.size,
                                            collapsed = isCollapsed,
                                            onToggle = { actions.onToggleGroupCollapsed(group.key) },
                                            accentColor = dotColor,
                                            statusDotColor = dotColor,
                                            modifier = Modifier.animateItem(),
                                        )
                                    }

                                    SessionGroupMode.HOST -> {
                                        val isLocal = group.hostId == "host-local" ||
                                            group.hostId == "local" ||
                                            group.subtitle.equals(ProtocolConstants.TRANSPORT_LOCAL, ignoreCase = true)
                                        val hostTitle = if (
                                            isLocal && (
                                                group.label.equals("local", ignoreCase = true) ||
                                                    group.label.equals("localhost", ignoreCase = true) ||
                                                    group.label == "host-local"
                                                )
                                        ) {
                                            skeinString(SkeinStr.sidebar_host_local)
                                        } else {
                                            group.label.ifBlank { group.hostId }
                                        }
                                        ZeronClassifiedGroupHeader(
                                            title = hostTitle,
                                            subtitlePill = localizedTransportLabel(group.subtitle),
                                            count = groupSessions.size,
                                            collapsed = isCollapsed,
                                            onToggle = { actions.onToggleGroupCollapsed(group.key) },
                                            modifier = Modifier.animateItem(),
                                        )
                                    }

                                    else -> {
                                        val harnessKey = group.harness.ifBlank { group.label }
                                        ZeronClassifiedGroupHeader(
                                            title = localizedHarnessGroupLabel(harnessKey),
                                            count = groupSessions.size,
                                            collapsed = isCollapsed,
                                            onToggle = { actions.onToggleGroupCollapsed(group.key) },
                                            leadingIcon = {
                                                BrandLogo(
                                                    brand = resolveHarnessBrand(harnessKey),
                                                    size = 16.dp,
                                                )
                                            },
                                            modifier = Modifier.animateItem(),
                                        )
                                    }
                                }
                            }

                            if (!isCollapsed) {
                                zeronSessionBucketItems(
                                    keyPrefix = "grp:${group.key}",
                                    sessions = groupSessions,
                                    uiState = uiState,
                                    actions = actions,
                                    projectMap = projectMap,
                                    hostNames = hostNames,
                                    approvalsBySession = approvalsBySession,
                                    selectedSessionId = selectedSessionId,
                                    compactPane = compactPane,
                                    horizontalPad = horizontalPad,
                                    showProjectBadge = true,
                                    enableSwipeArchive = true,
                                    onRequestRename = { renamingSession = it },
                                )
                            }
                        }
                    }
                }

                SessionGroupMode.RECENT -> {
                    val recentSessions = rawGroups.flatMap { resolveGroupSessions(it) }
                    if (uiState.projects.isEmpty() && uiState.sessions.isEmpty() && !uiState.projectModalDismissedEmpty) {
                        item(key = "recent-empty-onboarding") {
                            Box(modifier = Modifier.padding(horizontal = horizontalPad, vertical = Space2)) {
                                EmptyProjectOnboardingCard(
                                    onOpenProject = actions.onOpenProjectModal,
                                    onDismiss = { actions.onCloseProjectModal(true) },
                                )
                            }
                        }
                    } else if (recentSessions.isEmpty()) {
                        item(key = "all-clear-recent") {
                            ZeronEmptyState(
                                icon = Icons.Outlined.Forum,
                                title = skeinString(SkeinStr.sidebar_all_clear),
                                body = skeinString(SkeinStr.sessions_empty),
                            )
                        }
                    } else {
                        item(key = "recent-spacer") {
                            Spacer(Modifier.height(6.dp))
                        }
                        zeronSessionBucketItems(
                            keyPrefix = "recent",
                            sessions = recentSessions,
                            uiState = uiState,
                            actions = actions,
                            projectMap = projectMap,
                            hostNames = hostNames,
                            approvalsBySession = approvalsBySession,
                            selectedSessionId = selectedSessionId,
                            compactPane = compactPane,
                            horizontalPad = horizontalPad,
                            showProjectBadge = true,
                            enableSwipeArchive = true,
                            onRequestRename = { renamingSession = it },
                        )
                    }
                }
            }
        }

        // Status bar fade scrim as list scrolls behind top bar
        ZeronStatusBarScrim(scrolled = scrolled, color = containerBg)

        // Floating Zeron Search Pill Bar (hides on scroll down, glides back on scroll up / at top)
        ZeronSearchPillBar(
            placeholder = skeinString(SkeinStr.sidebar_search_placeholder),
            onClick = actions.onOpenQuickPicker,
            modifier = Modifier
                .align(Alignment.TopCenter)
                .graphicsLayer { translationY = -barHidden },
            leading = {
                HostStatusTrigger(
                    liveCount = liveHostCount,
                    totalCount = totalHostCount,
                    isSyncing = uiState.isAnyHostSyncing,
                    compact = compactPane,
                    onClick = { actions.onSelectTab(MainTab.HOSTS) },
                )
            },
            trailing = {
                ZeronTonalCircleButton(
                    icon = Icons.Outlined.CreateNewFolder,
                    contentDescription = skeinString(SkeinStr.sidebar_open_project),
                    onClick = actions.onOpenProjectModal,
                    size = 38.dp,
                    iconSize = 20.dp,
                    containerColor = Color.Transparent,
                    contentColor = colors.accent,
                )
                if (!compactPane) {
                    Spacer(Modifier.width(2.dp))
                    Surface(
                        onClick = { actions.onSelectTab(MainTab.SETTINGS) },
                        shape = CircleShape,
                        color = colors.accent,
                        contentColor = colors.accentText,
                        modifier = Modifier
                            .padding(end = 4.dp)
                            .size(34.dp),
                    ) {
                        Box(contentAlignment = Alignment.Center) {
                            Text(
                                text = avatarInitial,
                                style = MaterialTheme.typography.titleSmall,
                                fontWeight = FontWeight.SemiBold,
                                maxLines = 1,
                                softWrap = false,
                            )
                        }
                    }
                }
            },
        )

        // Scroll-Reactive Bottom-Right FAB: + New Thread
        if (compactPane) {
            FloatingActionButton(
                onClick = onNewThreadClick,
                containerColor = colors.accent,
                contentColor = colors.accentText,
                shape = RoundedCornerShape(18.dp),
                modifier = Modifier
                    .align(Alignment.BottomEnd)
                    .padding(end = 16.dp, bottom = 16.dp),
            ) {
                Icon(
                    imageVector = Icons.Outlined.Add,
                    contentDescription = skeinString(SkeinStr.sidebar_new_thread),
                )
            }
        } else {
            ExtendedFloatingActionButton(
                onClick = onNewThreadClick,
                expanded = fabExpanded,
                containerColor = colors.accent,
                contentColor = colors.accentText,
                shape = RoundedCornerShape(20.dp),
                modifier = Modifier
                    .align(Alignment.BottomEnd)
                    .navigationBarsPadding()
                    .padding(end = 16.dp, bottom = 104.dp),
                icon = {
                    Icon(
                        imageVector = Icons.Outlined.Add,
                        contentDescription = skeinString(SkeinStr.sidebar_new_thread),
                    )
                },
                text = {
                    Text(
                        text = skeinString(SkeinStr.sidebar_new_thread),
                        style = MaterialTheme.typography.titleSmall,
                        fontWeight = FontWeight.SemiBold,
                    )
                },
            )
        }
    }

    // Rename Thread Dialog (triggered from long-press context menu)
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
}

private fun LazyListScope.zeronSessionBucketItems(
    keyPrefix: String,
    sessions: List<Session>,
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    projectMap: Map<String, Project>,
    hostNames: Map<String, String>,
    approvalsBySession: Map<String, List<ApprovalRequest>>,
    selectedSessionId: String?,
    compactPane: Boolean,
    horizontalPad: Dp,
    showProjectBadge: Boolean,
    enableSwipeArchive: Boolean,
    onRequestRename: (Session) -> Unit,
) {
    itemsIndexed(sessions, key = { _, s -> "$keyPrefix:${s.id}" }) { index, session ->
        val shape = zeronSegmentShape(index, sessions.size, outer = 24.dp, inner = 6.dp)
        val pendingApprovals = approvalsBySession[session.id].orEmpty()
        val pendingApproval = pendingApprovals.firstOrNull()
            ?: uiState.digests[session.id]?.pendingApproval
        val workspaceRoot = resolveWorkspaceRoot(session, uiState, projectMap)
        val boundary = pendingApproval?.let { actions.classifyApprovalBoundary(it, workspaceRoot) }
        val projectName = projectMap[session.projectId]?.name.orEmpty()
            .ifBlank { hostNames[session.hostId] ?: session.hostId }
        val branch = resolveSourceBranch(session, uiState)
        val overlapCount = maxOf(
            uiState.overlapsForSession(session.id).size,
            uiState.digests[session.id]?.overlapCount ?: 0,
        )
        val errorSummary = uiState.timelines[session.id]?.lastError?.error?.message.orEmpty()

        Box(
            modifier = Modifier
                .animateItem()
                .padding(horizontal = horizontalPad)
                .padding(bottom = ZeronSegmentedGap),
        ) {
            if (enableSwipeArchive && !session.archived) {
                SwipeableZeronSessionRow(
                    shape = shape,
                    onArchive = { actions.onArchiveSession(session.id, true) },
                ) {
                    ZeronSessionRow(
                        session = session,
                        digest = uiState.digests[session.id],
                        projectName = projectName,
                        branch = branch,
                        overlapCount = overlapCount,
                        pendingApproval = pendingApproval,
                        pendingApprovalCount = maxOf(pendingApprovals.size, session.unreadApprovals),
                        approvalBoundary = boundary,
                        errorSummary = errorSummary,
                        shape = shape,
                        selected = session.id == selectedSessionId,
                        compactPane = compactPane,
                        showProjectBadge = showProjectBadge,
                        onClick = { actions.onOpenThread(session.id) },
                        onRename = { onRequestRename(session) },
                        onToggleArchive = { actions.onArchiveSession(session.id, !session.archived) },
                    )
                }
            } else {
                ZeronSessionRow(
                    session = session,
                    digest = uiState.digests[session.id],
                    projectName = projectName,
                    branch = branch,
                    overlapCount = overlapCount,
                    pendingApproval = pendingApproval,
                    pendingApprovalCount = maxOf(pendingApprovals.size, session.unreadApprovals),
                    approvalBoundary = boundary,
                    errorSummary = errorSummary,
                    shape = shape,
                    selected = session.id == selectedSessionId,
                    compactPane = compactPane,
                    showProjectBadge = showProjectBadge,
                    onClick = { actions.onOpenThread(session.id) },
                    onRename = { onRequestRename(session) },
                    onToggleArchive = { actions.onArchiveSession(session.id, !session.archived) },
                )
            }
        }
    }
}

@Composable
private fun ZeronGroupSortTrigger(
    activeMode: SessionGroupMode,
    activeSort: SessionSortOrder,
    onSelectMode: (SessionGroupMode) -> Unit,
    onSelectSort: (SessionSortOrder) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    var menuExpanded by remember { mutableStateOf(false) }
    val interactionSource = remember { MutableInteractionSource() }

    Box(modifier = modifier.fillMaxWidth()) {
        Surface(
            onClick = { menuExpanded = true },
            interactionSource = interactionSource,
            shape = CircleShape,
            color = MaterialTheme.colorScheme.surfaceContainerHigh,
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 48.dp)
                .zeronPressScale(interactionSource, pressedScale = 0.985f),
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp, vertical = 12.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Icon(
                    imageVector = Icons.Outlined.SwapVert,
                    contentDescription = null,
                    tint = colors.accent,
                    modifier = Modifier.size(18.dp),
                )
                Text(
                    text = localizedGroupModeLabel(activeMode),
                    color = colors.text,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    softWrap = false,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    text = "·",
                    color = colors.textMuted,
                    style = MaterialTheme.typography.bodySmall,
                )
                Text(
                    text = localizedSortOrderLabel(activeSort),
                    color = colors.textMuted,
                    style = MaterialTheme.typography.bodySmall,
                    maxLines = 1,
                    softWrap = false,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                Icon(
                    imageVector = if (menuExpanded) Icons.Outlined.ExpandLess else Icons.Outlined.KeyboardArrowDown,
                    contentDescription = skeinString(SkeinStr.sidebar_group_menu_label),
                    tint = colors.textMuted,
                    modifier = Modifier.size(18.dp),
                )
            }
        }

        DropdownMenu(
            expanded = menuExpanded,
            onDismissRequest = { menuExpanded = false },
            containerColor = tokens.popoverBg,
            shape = RoundedCornerShape(20.dp),
        ) {
            Text(
                text = skeinString(SkeinStr.sidebar_group_by_label),
                color = colors.textMuted,
                style = MaterialTheme.typography.labelSmall,
                fontWeight = FontWeight.SemiBold,
                modifier = Modifier.padding(horizontal = 16.dp, vertical = 6.dp),
            )
            SessionGroupMode.entries.forEach { mode ->
                val selected = activeMode == mode
                DropdownMenuItem(
                    modifier = Modifier
                        .defaultMinSize(minHeight = 48.dp)
                        .background(if (selected) tokens.menuSelectedBg else Color.Transparent),
                    text = {
                        Text(
                            text = localizedGroupModeLabel(mode),
                            color = if (selected) colors.accent else colors.text,
                            style = MaterialTheme.typography.bodyMedium,
                            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                        )
                    },
                    trailingIcon = if (selected) {
                        {
                            Icon(
                                imageVector = Icons.Outlined.Check,
                                contentDescription = null,
                                tint = colors.accent,
                                modifier = Modifier.size(18.dp),
                            )
                        }
                    } else {
                        null
                    },
                    onClick = {
                        menuExpanded = false
                        onSelectMode(mode)
                    },
                )
            }

            HorizontalDivider(
                color = tokens.hairlineBorder,
                modifier = Modifier.padding(vertical = 4.dp),
            )

            Text(
                text = skeinString(SkeinStr.sidebar_sort_by_label),
                color = colors.textMuted,
                style = MaterialTheme.typography.labelSmall,
                fontWeight = FontWeight.SemiBold,
                modifier = Modifier.padding(horizontal = 16.dp, vertical = 6.dp),
            )
            SessionSortOrder.entries.forEach { order ->
                val selected = activeSort == order
                DropdownMenuItem(
                    modifier = Modifier
                        .defaultMinSize(minHeight = 48.dp)
                        .background(if (selected) tokens.menuSelectedBg else Color.Transparent),
                    text = {
                        Text(
                            text = localizedSortOrderLabel(order),
                            color = if (selected) colors.accent else colors.text,
                            style = MaterialTheme.typography.bodyMedium,
                            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                        )
                    },
                    trailingIcon = if (selected) {
                        {
                            Icon(
                                imageVector = Icons.Outlined.Check,
                                contentDescription = null,
                                tint = colors.accent,
                                modifier = Modifier.size(18.dp),
                            )
                        }
                    } else {
                        null
                    },
                    onClick = {
                        menuExpanded = false
                        onSelectSort(order)
                    },
                )
            }
        }
    }
}

@Composable
private fun ZeronClassifiedGroupHeader(
    title: String,
    count: Int,
    collapsed: Boolean,
    onToggle: () -> Unit,
    modifier: Modifier = Modifier,
    subtitlePill: String = "",
    accentColor: Color = SkeinTheme.colors.accent,
    statusDotColor: Color? = null,
    leadingIcon: (@Composable () -> Unit)? = null,
) {
    val colors = SkeinTheme.colors
    val reducedMotion = rememberReducedMotion()
    val chevronRotation by animateFloatAsState(
        targetValue = if (collapsed) -90f else 0f,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "classified-group-chevron",
    )

    Row(
        modifier = modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 48.dp)
            .clickable(onClick = onToggle)
            .padding(start = 24.dp, end = 16.dp, top = 14.dp, bottom = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        if (statusDotColor != null) {
            Box(
                modifier = Modifier
                    .size(8.dp)
                    .clip(CircleShape)
                    .background(statusDotColor),
            )
        }
        if (leadingIcon != null) {
            leadingIcon()
        }
        Text(
            text = title,
            style = MaterialTheme.typography.titleSmall,
            color = accentColor,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f, fill = false),
        )
        if (subtitlePill.isNotBlank()) {
            SkeinPill(
                label = subtitlePill,
                accentColor = colors.textMuted,
                monospace = true,
            )
        }
        Text(
            text = "$count",
            style = MaterialTheme.typography.labelLarge,
            color = colors.textMuted,
            maxLines = 1,
            softWrap = false,
        )
        Spacer(modifier = Modifier.weight(1f))
        Icon(
            imageVector = Icons.Outlined.ExpandMore,
            contentDescription = null,
            tint = colors.textMuted,
            modifier = Modifier
                .size(20.dp)
                .rotate(chevronRotation),
        )
    }
}

@Composable
private fun localizedGroupModeLabel(mode: SessionGroupMode): String = when (mode) {
    SessionGroupMode.PROJECTS -> skeinString(SkeinStr.sidebar_view_projects)
    SessionGroupMode.ATTENTION -> skeinString(SkeinStr.sidebar_view_attention)
    SessionGroupMode.STATUS -> skeinString(SkeinStr.sidebar_view_status)
    SessionGroupMode.HOST -> skeinString(SkeinStr.sidebar_view_host)
    SessionGroupMode.HARNESS -> skeinString(SkeinStr.sidebar_view_harness)
    SessionGroupMode.RECENT -> skeinString(SkeinStr.sidebar_view_recent)
}

@Composable
private fun localizedSortOrderLabel(order: SessionSortOrder): String = when (order) {
    SessionSortOrder.UPDATED -> skeinString(SkeinStr.sidebar_sort_updated)
    SessionSortOrder.CREATED -> skeinString(SkeinStr.sidebar_sort_created)
}

@Composable
private fun localizedStatusBucketLabel(bucket: String): String = when (bucket.trim().lowercase()) {
    ProtocolConstants.SIDEBAR_STATUS_NEEDS_YOU -> skeinString(SkeinStr.sidebar_section_needs_you)
    ProtocolConstants.SIDEBAR_STATUS_WORKING -> skeinString(SkeinStr.sidebar_section_working)
    else -> skeinString(SkeinStr.sidebar_section_settled)
}

@Composable
private fun localizedTransportLabel(mode: String): String = when (mode.trim().lowercase()) {
    ProtocolConstants.TRANSPORT_LOCAL -> skeinString(SkeinStr.transport_local)
    ProtocolConstants.TRANSPORT_SSH -> skeinString(SkeinStr.transport_ssh)
    ProtocolConstants.TRANSPORT_WSS -> skeinString(SkeinStr.transport_wss)
    ProtocolConstants.TRANSPORT_RELAY -> skeinString(SkeinStr.transport_relay)
    else -> mode.trim()
}

@Composable
private fun localizedHarnessGroupLabel(raw: String): String = when (raw.trim().lowercase()) {
    ProtocolConstants.HARNESS_CODEX -> skeinString(SkeinStr.harness_codex)
    ProtocolConstants.HARNESS_OMP -> skeinString(SkeinStr.harness_omp)
    ProtocolConstants.HARNESS_OPENCODE -> skeinString(SkeinStr.harness_opencode)
    ProtocolConstants.HARNESS_AGY, "antigravity" -> skeinString(SkeinStr.harness_agy)
    "", "unknown" -> skeinString(SkeinStr.sidebar_harness_unknown)
    else -> harnessShortName(raw)
}

@Composable
private fun HostStatusTrigger(
    liveCount: Int,
    totalCount: Int,
    isSyncing: Boolean,
    compact: Boolean,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val dotColor = when {
        isSyncing -> tokens.statusApproval
        liveCount > 0 -> tokens.statusDone
        else -> tokens.statusMuted
    }
    Surface(
        onClick = onClick,
        shape = CircleShape,
        color = MaterialTheme.colorScheme.surfaceContainerHighest,
        modifier = Modifier.defaultMinSize(minHeight = 36.dp),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = if (compact) 9.dp else 11.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Box(
                modifier = Modifier
                    .size(8.dp)
                    .clip(CircleShape)
                    .background(dotColor),
            )
            if (totalCount > 0) {
                Text(
                    text = "$liveCount/$totalCount",
                    color = colors.text,
                    style = SkeinTypographyTokens.monoSmall,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    softWrap = false,
                )
            }
        }
    }
}

@Composable
private fun SwipeableZeronSessionRow(
    shape: Shape,
    onArchive: () -> Unit,
    content: @Composable () -> Unit,
) {
    val dismissState = rememberSwipeToDismissBoxState()
    val haptics = LocalHapticFeedback.current
    SwipeToDismissBox(
        state = dismissState,
        enableDismissFromStartToEnd = false,
        enableDismissFromEndToStart = true,
        onDismiss = { direction ->
            if (direction == SwipeToDismissBoxValue.EndToStart) {
                haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                onArchive()
            }
        },
        backgroundContent = {
            Surface(
                modifier = Modifier.fillMaxSize(),
                shape = shape,
                color = MaterialTheme.colorScheme.tertiaryContainer,
            ) {
                Box(
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(horizontal = 24.dp),
                    contentAlignment = Alignment.CenterEnd,
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Archive,
                        contentDescription = skeinString(SkeinStr.thread_action_archive),
                        tint = MaterialTheme.colorScheme.onTertiaryContainer,
                        modifier = Modifier.size(22.dp),
                    )
                }
            }
        },
    ) {
        content()
    }
}

@Composable
private fun ZeronSessionRow(
    session: Session,
    digest: SessionDigest?,
    projectName: String,
    branch: String,
    overlapCount: Int,
    pendingApproval: ApprovalRequest?,
    pendingApprovalCount: Int,
    approvalBoundary: String?,
    errorSummary: String,
    shape: Shape,
    selected: Boolean,
    compactPane: Boolean,
    showProjectBadge: Boolean,
    onClick: () -> Unit,
    onRename: () -> Unit,
    onToggleArchive: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val haptics = LocalHapticFeedback.current
    var menuExpanded by remember { mutableStateOf(false) }

    val isNeedsApproval = session.status == ProtocolConstants.SESSION_WAITING_APPROVAL ||
        pendingApprovalCount > 0 ||
        pendingApproval != null
    val isError = session.status == ProtocolConstants.SESSION_ERROR
    val isRunning = session.status == ProtocolConstants.SESSION_RUNNING

    val additions = digest?.additions ?: session.additions
    val deletions = digest?.deletions ?: session.deletions
    val rawSummary = digest?.summary.orEmpty()
    val cleanSummary = remember(rawSummary) { stripMarkdownForPreview(rawSummary) }
    val timestampLabel = remember(session.updatedAt, digest?.updatedAt) {
        formatSessionTimestamp(session.updatedAt.ifBlank { digest?.updatedAt.orEmpty() })
    }

    Box {
        ZeronSegmentedRow(
            shape = shape,
            selected = selected,
            contentPadding = PaddingValues(
                horizontal = if (compactPane) 12.dp else 16.dp,
                vertical = if (compactPane) 11.dp else 13.dp,
            ),
            onClick = onClick,
            onLongClick = {
                haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                menuExpanded = true
            },
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(if (compactPane) 10.dp else 13.dp),
            ) {
                // Leading: Zeron 46.dp tinted squircle harness tile
                ZeronHarnessTile(
                    harness = session.harness,
                    projectName = projectName,
                    size = if (compactPane) 40.dp else 46.dp,
                )

                // Center: Bold 1-line title + Zeron project/branch subline + optional risk/overlap strip
                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(3.dp),
                ) {
                    Text(
                        text = session.title.ifBlank { session.id },
                        style = MaterialTheme.typography.titleMedium,
                        fontWeight = if (isNeedsApproval || isError || selected) FontWeight.Bold else FontWeight.SemiBold,
                        color = colors.text,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )

                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(5.dp),
                    ) {
                        if (showProjectBadge && projectName.isNotBlank()) {
                            ZeronProjectTile(name = projectName, size = 16.dp)
                            Text(
                                text = projectName,
                                style = MaterialTheme.typography.bodyMedium,
                                color = colors.textMuted,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f, fill = false),
                            )
                        }
                        if (branch.isNotBlank()) {
                            if (showProjectBadge && projectName.isNotBlank()) {
                                Spacer(Modifier.width(3.dp))
                            }
                            Icon(
                                imageVector = Icons.Outlined.AccountTree,
                                contentDescription = null,
                                tint = colors.textMuted.copy(alpha = 0.72f),
                                modifier = Modifier.size(13.dp),
                            )
                            Text(
                                text = branch,
                                style = MaterialTheme.typography.bodySmall,
                                color = colors.textMuted.copy(alpha = 0.78f),
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f, fill = false),
                            )
                        } else if (!showProjectBadge) {
                            val fallbackSub = when {
                                isRunning && !digest?.activeTool.isNullOrBlank() ->
                                    skeinString(SkeinStr.sidebar_subtitle_working, digest?.activeTool.orEmpty())
                                cleanSummary.isNotBlank() -> cleanSummary
                                else -> session.model.ifBlank { projectName }
                            }
                            if (fallbackSub.isNotBlank()) {
                                Text(
                                    text = fallbackSub,
                                    style = MaterialTheme.typography.bodySmall,
                                    color = colors.textMuted,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }
                    }

                    // Surface blocking/risk/overlap details cleanly without cluttering idle rows
                    val hasAlertMeta = isNeedsApproval || isError || overlapCount > 0 || session.archived
                    if (hasAlertMeta) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                            modifier = Modifier.padding(top = 2.dp),
                        ) {
                            if (!approvalBoundary.isNullOrBlank()) {
                                RiskBoundaryBadge(boundary = approvalBoundary)
                            } else if (isError) {
                                val errDetail = errorSummary.ifBlank { cleanSummary }
                                    .ifBlank { skeinString(SkeinStr.sidebar_badge_error) }
                                Text(
                                    text = skeinString(SkeinStr.sidebar_subtitle_error, errDetail),
                                    color = tokens.statusFailed,
                                    style = MaterialTheme.typography.bodySmall,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f, fill = false),
                                )
                            } else if (isNeedsApproval && pendingApproval != null) {
                                val detail = pendingApproval.command.ifBlank { pendingApproval.filePath }
                                    .ifBlank { pendingApproval.kind }
                                Text(
                                    text = skeinString(SkeinStr.sidebar_subtitle_approval, detail),
                                    color = tokens.statusApproval,
                                    style = MaterialTheme.typography.bodySmall,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f, fill = false),
                                )
                            }
                            if (overlapCount > 0) {
                                SkeinPill(
                                    label = "⚠ $overlapCount",
                                    accentColor = tokens.statusApproval,
                                    monospace = true,
                                )
                            }
                            if (session.archived) {
                                SkeinPill(
                                    label = skeinString(SkeinStr.sidebar_archived_badge),
                                    accentColor = tokens.statusMuted,
                                )
                            }
                        }
                    }
                }

                // Trailing: Zeron StatusLabel (BraidedThinkingIndicator / warning / error / timestamp) + diff stats
                Column(
                    horizontalAlignment = Alignment.End,
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    SessionStatusTrailing(
                        isNeedsApproval = isNeedsApproval,
                        pendingApprovalCount = pendingApprovalCount,
                        isError = isError,
                        isRunning = isRunning,
                        timestampLabel = timestampLabel,
                    )
                    if (additions > 0 || deletions > 0) {
                        DiffStatsText(additions = additions, deletions = deletions)
                    }
                }
            }
        }

        DropdownMenu(
            expanded = menuExpanded,
            onDismissRequest = { menuExpanded = false },
            containerColor = tokens.popoverBg,
        ) {
            DropdownMenuItem(
                leadingIcon = {
                    Icon(
                        imageVector = Icons.Outlined.Edit,
                        contentDescription = null,
                        tint = colors.text,
                        modifier = Modifier.size(18.dp),
                    )
                },
                text = {
                    Text(
                        text = skeinString(SkeinStr.thread_action_rename),
                        color = colors.text,
                    )
                },
                onClick = {
                    menuExpanded = false
                    onRename()
                },
            )
            DropdownMenuItem(
                leadingIcon = {
                    Icon(
                        imageVector = if (session.archived) Icons.Outlined.Unarchive else Icons.Outlined.Archive,
                        contentDescription = null,
                        tint = colors.text,
                        modifier = Modifier.size(18.dp),
                    )
                },
                text = {
                    Text(
                        text = skeinString(
                            if (session.archived) SkeinStr.thread_action_unarchive else SkeinStr.thread_action_archive,
                        ),
                        color = colors.text,
                    )
                },
                onClick = {
                    menuExpanded = false
                    onToggleArchive()
                },
            )
        }
    }
}

@Composable
private fun SessionStatusTrailing(
    isNeedsApproval: Boolean,
    pendingApprovalCount: Int,
    isError: Boolean,
    isRunning: Boolean,
    timestampLabel: String,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    when {
        isNeedsApproval -> {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(5.dp),
            ) {
                Box(
                    modifier = Modifier
                        .size(7.dp)
                        .clip(CircleShape)
                        .background(tokens.statusApproval),
                )
                Text(
                    text = if (pendingApprovalCount > 0) {
                        "$pendingApprovalCount"
                    } else {
                        skeinString(SkeinStr.sidebar_badge_approval)
                    },
                    color = tokens.statusApproval,
                    style = MaterialTheme.typography.labelLarge,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    softWrap = false,
                )
            }
        }

        isError -> {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(5.dp),
            ) {
                Box(
                    modifier = Modifier
                        .size(7.dp)
                        .clip(CircleShape)
                        .background(tokens.statusFailed),
                )
                Text(
                    text = skeinString(SkeinStr.sidebar_badge_error),
                    color = tokens.statusFailed,
                    style = MaterialTheme.typography.labelLarge,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    softWrap = false,
                )
            }
        }

        isRunning -> {
            BraidedThinkingIndicator(
                color = tokens.statusWorking,
                modifier = Modifier.size(width = 22.dp, height = 14.dp),
            )
        }

        timestampLabel.isNotBlank() -> {
            Text(
                text = timestampLabel,
                color = colors.textMuted,
                style = MaterialTheme.typography.labelMedium,
                maxLines = 1,
                softWrap = false,
            )
        }
    }
}

@Composable
private fun ProjectSectionHeader(
    project: Project,
    hostLabel: String,
    worktreeCount: Int,
    sessionCount: Int,
    collapsed: Boolean,
    onToggle: () -> Unit,
    onNewDraft: () -> Unit,
    onRefreshWorktrees: () -> Unit,
    onRemoveProject: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    var menuExpanded by remember { mutableStateOf(false) }
    val chevronRotation by animateFloatAsState(
        targetValue = if (collapsed) -90f else 0f,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "project-chevron",
    )

    Row(
        modifier = modifier
            .fillMaxWidth()
            .clickable(onClick = onToggle)
            .padding(start = 20.dp, end = 12.dp, top = 18.dp, bottom = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        ZeronProjectTile(
            name = project.name.ifBlank { project.id },
            size = 26.dp,
        )
        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(1.dp),
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(7.dp),
            ) {
                Text(
                    text = project.name.ifBlank { project.id },
                    color = colors.accent,
                    style = MaterialTheme.typography.titleSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                Text(
                    text = "$sessionCount",
                    color = colors.textMuted,
                    style = MaterialTheme.typography.labelLarge,
                    maxLines = 1,
                    softWrap = false,
                )
            }
            val subtitle = buildString {
                if (hostLabel.isNotBlank()) {
                    append(hostLabel)
                    append(" › ")
                }
                append(project.defaultBranch.ifBlank { "main" })
                if (worktreeCount > 0) {
                    append(" · ")
                    append(skeinString(SkeinStr.sidebar_project_worktrees, worktreeCount))
                }
            }
            Text(
                text = subtitle,
                color = tokens.mutedFileText,
                style = SkeinTypographyTokens.monoSmall,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        IconButton(
            onClick = onNewDraft,
            modifier = Modifier.size(34.dp),
        ) {
            Icon(
                imageVector = Icons.Outlined.Add,
                contentDescription = skeinString(SkeinStr.sidebar_new_thread),
                tint = colors.accent,
                modifier = Modifier.size(18.dp),
            )
        }
        Box {
            IconButton(
                onClick = { menuExpanded = true },
                modifier = Modifier.size(34.dp),
            ) {
                Icon(
                    imageVector = Icons.Outlined.MoreVert,
                    contentDescription = skeinString(SkeinStr.thread_action_more),
                    tint = colors.textMuted,
                    modifier = Modifier.size(18.dp),
                )
            }
            DropdownMenu(
                expanded = menuExpanded,
                onDismissRequest = { menuExpanded = false },
                containerColor = tokens.popoverBg,
            ) {
                DropdownMenuItem(
                    leadingIcon = {
                        Icon(
                            imageVector = Icons.Outlined.Refresh,
                            contentDescription = null,
                            tint = colors.text,
                            modifier = Modifier.size(18.dp),
                        )
                    },
                    text = {
                        Text(
                            text = skeinString(SkeinStr.common_refresh),
                            color = colors.text,
                        )
                    },
                    onClick = {
                        menuExpanded = false
                        onRefreshWorktrees()
                    },
                )
                DropdownMenuItem(
                    leadingIcon = {
                        Icon(
                            imageVector = Icons.Outlined.DeleteOutline,
                            contentDescription = null,
                            tint = tokens.statusFailed,
                            modifier = Modifier.size(18.dp),
                        )
                    },
                    text = {
                        Text(
                            text = skeinString(SkeinStr.project_remove_action),
                            color = tokens.statusFailed,
                        )
                    },
                    onClick = {
                        menuExpanded = false
                        onRemoveProject()
                    },
                )
            }
        }
        Icon(
            imageVector = Icons.Outlined.ExpandMore,
            contentDescription = null,
            tint = colors.textMuted,
            modifier = Modifier
                .size(20.dp)
                .rotate(chevronRotation),
        )
    }
}

@Composable
private fun RenameSessionDialog(
    currentTitle: String,
    onDismiss: () -> Unit,
    onSave: (String) -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    var draftTitle by remember(currentTitle) { mutableStateOf(currentTitle) }
    AlertDialog(
        onDismissRequest = onDismiss,
        containerColor = SkeinTheme.zeronSheetBg,
        icon = {
            Icon(
                imageVector = Icons.Outlined.Edit,
                contentDescription = null,
                tint = colors.accent,
            )
        },
        title = {
            Text(
                text = skeinString(SkeinStr.thread_rename_title),
                color = colors.text,
                style = MaterialTheme.typography.headlineSmall,
            )
        },
        text = {
            OutlinedTextField(
                value = draftTitle,
                onValueChange = { draftTitle = it },
                singleLine = true,
                placeholder = {
                    Text(
                        text = skeinString(SkeinStr.thread_rename_placeholder),
                        color = colors.textMuted,
                    )
                },
                shape = RoundedCornerShape(16.dp),
                colors = OutlinedTextFieldDefaults.colors(
                    focusedBorderColor = tokens.activeBorder,
                    unfocusedBorderColor = tokens.hairlineBorder,
                    focusedContainerColor = MaterialTheme.colorScheme.surfaceContainerHigh,
                    unfocusedContainerColor = MaterialTheme.colorScheme.surfaceContainerHigh,
                    focusedTextColor = colors.text,
                    unfocusedTextColor = colors.text,
                ),
                modifier = Modifier.fillMaxWidth(),
            )
        },
        confirmButton = {
            TextButton(
                onClick = { onSave(draftTitle.trim()) },
                enabled = draftTitle.isNotBlank(),
            ) {
                Text(
                    text = skeinString(SkeinStr.thread_rename_save),
                    color = if (draftTitle.isNotBlank()) colors.accent else colors.textMuted,
                )
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) {
                Text(
                    text = skeinString(SkeinStr.common_cancel),
                    color = colors.textMuted,
                )
            }
        },
    )
}

@Composable
private fun EmptyProjectOnboardingCard(
    onOpenProject: () -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = SkeinTheme.colors
    SkeinOutlinedCard(
        modifier = Modifier.fillMaxWidth(),
        contentSpacing = Space3,
        contentPadding = PaddingValues(20.dp),
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Box(
                modifier = Modifier
                    .size(44.dp)
                    .clip(RoundedCornerShape(14.dp))
                    .background(colors.accent.copy(alpha = 0.14f)),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    imageVector = Icons.Outlined.FolderOpen,
                    contentDescription = null,
                    tint = colors.accent,
                    modifier = Modifier.size(22.dp),
                )
            }
            Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(
                    text = skeinString(SkeinStr.project_empty_landing_title),
                    color = colors.text,
                    style = MaterialTheme.typography.titleMedium,
                )
                Text(
                    text = skeinString(SkeinStr.project_empty_landing_body),
                    color = colors.textMuted,
                    style = MaterialTheme.typography.bodySmall,
                )
            }
        }
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(Space2),
        ) {
            Button(
                onClick = onOpenProject,
                modifier = Modifier
                    .weight(1f)
                    .height(48.dp),
                shape = CircleShape,
                colors = skeinPrimaryButtonColors(),
            ) {
                Text(
                    text = skeinString(SkeinStr.project_open_btn),
                    style = MaterialTheme.typography.labelLarge,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    softWrap = false,
                )
            }
            OutlinedButton(
                onClick = onDismiss,
                modifier = Modifier
                    .weight(1f)
                    .height(48.dp),
                shape = CircleShape,
                border = BorderStroke(1.dp, colors.borderControl),
                colors = skeinOutlinedButtonColors(contentColor = colors.text),
            ) {
                Text(
                    text = skeinString(SkeinStr.common_dismiss),
                    style = MaterialTheme.typography.labelLarge,
                    maxLines = 1,
                    softWrap = false,
                )
            }
        }
    }
}

private fun stripParenCount(localized: String): String {
    val trimmed = localized.trimEnd()
    val idx = trimmed.lastIndexOf('(')
    return if (idx > 0 && trimmed.endsWith(')')) {
        trimmed.substring(0, idx).trimEnd()
    } else {
        localized
    }
}

private fun formatSessionTimestamp(iso: String): String {
    val trimmed = iso.trim()
    if (trimmed.isEmpty()) return ""
    val tsMs = IsoTimeParser.parseEpochMillis(trimmed) ?: return IsoTimeParser.formatShortTime(trimmed)
    val nowMs = currentEpochMillis()
    val diffSec = ((nowMs - tsMs) / 1000L).coerceAtLeast(0L)
    return when {
        diffSec < 86_400L -> IsoTimeParser.formatShortTime(trimmed)
        trimmed.length >= 10 -> trimmed.substring(5, 10)
        else -> IsoTimeParser.formatShortTime(trimmed)
    }
}

private fun resolveSourceBranch(session: Session, uiState: SkeinUiState): String {
    val fromContext = session.sourceContext?.branch?.trim().orEmpty()
    if (fromContext.isNotEmpty()) return fromContext
    val fromWorktree = uiState.worktreeForSession(session.id)?.branch?.trim().orEmpty()
    if (fromWorktree.isNotEmpty()) return fromWorktree
    return session.worktreeId.trim()
}

private fun resolveWorkspaceRoot(
    session: Session,
    uiState: SkeinUiState,
    projectMap: Map<String, Project>,
): String {
    val wtPath = uiState.worktreeForSession(session.id)?.path?.trim().orEmpty()
    if (wtPath.isNotEmpty()) return wtPath
    return projectMap[session.projectId]?.rootPath?.trim().orEmpty()
}

@Preview
@Composable
private fun SessionsScreenPreview() {
    val state = remember { DemoPreviewBridgeClient().state }.collectAsState().value
    val snap = state.snapshot
    SkeinThemeProvider(themeId = SkeinThemeId.ZERON_DARK) {
        SessionsScreen(
            uiState = SkeinUiState(
                hosts = snap.hosts,
                projects = snap.projects,
                worktrees = snap.worktrees,
                sessions = snap.sessions.values.toList(),
                digests = state.digests,
                approvals = snap.allApprovals(),
                peerOverlaps = snap.peerOverlaps,
            ),
            actions = SkeinUiActions(),
        )
    }
}
