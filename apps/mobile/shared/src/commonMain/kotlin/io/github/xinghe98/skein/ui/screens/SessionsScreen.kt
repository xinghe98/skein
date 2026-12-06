package io.github.xinghe98.skein.ui.screens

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
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowRight
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.CreateNewFolder
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.KeyboardArrowDown
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.Search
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
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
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
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import org.jetbrains.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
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
import io.github.xinghe98.skein.ui.components.DiffStatsText
import io.github.xinghe98.skein.ui.components.ProjectIdentityBadge
import io.github.xinghe98.skein.ui.components.RiskBoundaryBadge
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinTopBar
import io.github.xinghe98.skein.ui.components.harnessGlyph
import io.github.xinghe98.skein.ui.components.harnessShortName
import io.github.xinghe98.skein.ui.components.skeinOutlinedButtonColors
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.components.stripMarkdownForPreview
import io.github.xinghe98.skein.ui.theme.BraidedThinkingIndicator
import io.github.xinghe98.skein.ui.theme.RadiusLG
import io.github.xinghe98.skein.ui.theme.RadiusMD
import io.github.xinghe98.skein.ui.theme.RadiusPill
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.Space4
import io.github.xinghe98.skein.ui.theme.SpaceTight
import androidx.compose.material3.Button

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
    var searchQuery by rememberSaveable { mutableStateOf("") }
    var workingExpanded by rememberSaveable { mutableStateOf(true) }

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
    val trimmedQuery = searchQuery.trim()

    fun matchesFilter(session: Session): Boolean = when (uiState.sessionFilter) {
        SessionFilter.ALL -> true
        SessionFilter.NEEDS_APPROVAL ->
            session.status == ProtocolConstants.SESSION_WAITING_APPROVAL || session.unreadApprovals > 0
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
        trimmedQuery,
        actions.groupedSessions,
    ) {
        when {
            actions.groupedSessions != null ->
                actions.groupedSessions.invoke(uiState.groupMode, uiState.sortOrder, trimmedQuery)
            trimmedQuery.isEmpty() && uiState.groupedSessions.isNotEmpty() ->
                uiState.groupedSessions
            else ->
                SidebarGroupingFallback.groupSessions(
                    snap = uiState.toGroupingSnapshot(),
                    mode = uiState.groupMode,
                    sortOrder = uiState.sortOrder,
                    query = trimmedQuery,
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

    fun isGroupCollapsed(groupKey: String): Boolean =
        trimmedQuery.isEmpty() && (groupKey in uiState.collapsedGroupKeys)

    val archivedSessions = remember(rawGroups, uiState.sessions, uiState.sortOrder, trimmedQuery) {
        val fromGroups = rawGroups.flatMap { group ->
            group.sessionIds.mapNotNull { sid -> sessionById[sid]?.takeIf { it.archived } }
        }
        if (fromGroups.isNotEmpty()) {
            fromGroups.distinctBy { it.id }
        } else {
            val allArchived = uiState.sessions.filter { it.archived }.toMutableList()
            SidebarGroupingFallback.sortSessionsForSidebar(allArchived, uiState.sortOrder)
            if (trimmedQuery.isEmpty()) {
                allArchived
            } else {
                allArchived.filter { s ->
                    val projName = projectMap[s.projectId]?.name.orEmpty()
                    val hostName = hostNames[s.hostId].orEmpty()
                    val branch = resolveSourceBranch(s, uiState)
                    listOf(s.title, projName, hostName, branch, s.harness)
                        .any { it.contains(trimmedQuery, ignoreCase = true) }
                }
            }
        }
    }

    val containerBg = if (compactPane && uiState.insetCards) tokens.cardBg else colors.background

    @Composable
    fun renderSessionCard(session: Session, showProjectBadge: Boolean) {
        val pendingApproval = approvalsBySession[session.id]?.firstOrNull()
            ?: uiState.digests[session.id]?.pendingApproval
        val workspaceRoot = resolveWorkspaceRoot(session, uiState, projectMap)
        val boundary = pendingApproval?.let {
            actions.classifyApprovalBoundary(it, workspaceRoot)
        }
        val projectLabel = projectMap[session.projectId]?.name.orEmpty()
            .ifBlank { hostNames[session.hostId] ?: session.hostId }
        ThreadRowCard(
            session = session,
            digest = uiState.digests[session.id],
            projectName = projectLabel,
            branch = resolveSourceBranch(session, uiState),
            overlapCount = maxOf(
                uiState.overlapsForSession(session.id).size,
                uiState.digests[session.id]?.overlapCount ?: 0,
            ),
            pendingApproval = pendingApproval,
            approvalBoundary = boundary,
            errorSummary = uiState.timelines[session.id]?.lastError?.error?.message.orEmpty(),
            selected = session.id == selectedSessionId,
            insetCards = uiState.insetCards,
            compactPane = compactPane,
            showProjectBadge = showProjectBadge,
            onClick = { actions.onOpenThread(session.id) },
        )
    }

    Box(
        modifier = modifier
            .fillMaxSize()
            .background(containerBg),
    ) {
        Column(modifier = Modifier.fillMaxSize()) {
            SkeinTopBar(
                title = skeinString(SkeinStr.sessions_title),
                titleBadge = {
                    ConnectionStatusPill(
                        liveCount = liveHostCount,
                        totalCount = totalHostCount,
                        isSyncing = uiState.isAnyHostSyncing,
                        onClick = { actions.onSelectTab(MainTab.HOSTS) },
                    )
                },
                actions = {
                    IconButton(onClick = actions.onOpenQuickPicker) {
                        Icon(
                            imageVector = Icons.Outlined.Search,
                            contentDescription = skeinString(SkeinStr.sidebar_picker_button),
                            tint = colors.text,
                        )
                    }
                    IconButton(onClick = actions.onOpenProjectModal) {
                        Icon(
                            imageVector = Icons.Outlined.CreateNewFolder,
                            contentDescription = skeinString(SkeinStr.sidebar_open_project),
                            tint = colors.accent,
                        )
                    }
                },
            )

            // Touch-ergonomic Group By / Sort By Menu Trigger (>= 48.dp)
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = Space3, vertical = Space2),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                SidebarGroupSortMenuTrigger(
                    activeMode = uiState.groupMode,
                    activeSort = uiState.sortOrder,
                    onSelectMode = actions.onSetGroupMode,
                    onSelectSort = actions.onSetSortOrder,
                    modifier = Modifier.fillMaxWidth(),
                )
            }

            // Inline Search Box
            OutlinedTextField(
                value = searchQuery,
                onValueChange = { searchQuery = it },
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = Space3),
                singleLine = true,
                placeholder = {
                    Text(
                        text = skeinString(SkeinStr.sidebar_search_placeholder),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodySmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                },
                leadingIcon = {
                    Icon(
                        imageVector = Icons.Outlined.Search,
                        contentDescription = null,
                        tint = colors.textMuted,
                        modifier = Modifier.size(16.dp),
                    )
                },
                trailingIcon = if (searchQuery.isNotEmpty()) {
                    {
                        IconButton(onClick = { searchQuery = "" }) {
                            Icon(
                                imageVector = Icons.Outlined.Close,
                                contentDescription = skeinString(SkeinStr.sidebar_search_clear),
                                tint = colors.textMuted,
                                modifier = Modifier.size(16.dp),
                            )
                        }
                    }
                } else {
                    null
                },
                textStyle = MaterialTheme.typography.bodySmall.copy(color = colors.text),
                shape = RoundedCornerShape(RadiusLG),
                colors = OutlinedTextFieldDefaults.colors(
                    focusedBorderColor = tokens.activeBorder,
                    unfocusedBorderColor = tokens.hairlineBorder,
                    focusedContainerColor = colors.surfaceInset,
                    unfocusedContainerColor = colors.surfaceInset,
                ),
            )

            // Quick Status Filter Strip
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState())
                    .padding(horizontal = Space3, vertical = Space2),
                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                SessionFilterChip(
                    label = skeinString(SkeinStr.sessions_filter_all),
                    selected = uiState.sessionFilter == SessionFilter.ALL,
                    onClick = { actions.onSelectSessionFilter(SessionFilter.ALL) },
                )
                SessionFilterChip(
                    label = skeinString(SkeinStr.sessions_filter_needs_approval),
                    selected = uiState.sessionFilter == SessionFilter.NEEDS_APPROVAL,
                    onClick = { actions.onSelectSessionFilter(SessionFilter.NEEDS_APPROVAL) },
                )
                SessionFilterChip(
                    label = skeinString(SkeinStr.sessions_filter_running),
                    selected = uiState.sessionFilter == SessionFilter.RUNNING,
                    onClick = { actions.onSelectSessionFilter(SessionFilter.RUNNING) },
                )
                SessionFilterChip(
                    label = skeinString(SkeinStr.sessions_filter_idle),
                    selected = uiState.sessionFilter == SessionFilter.IDLE,
                    onClick = { actions.onSelectSessionFilter(SessionFilter.IDLE) },
                )
            }

            // Main Classified Sessions Body
            LazyColumn(
                modifier = Modifier
                    .fillMaxWidth()
                    .weight(1f),
                contentPadding = PaddingValues(
                    start = Space3,
                    end = Space3,
                    top = Space1,
                    bottom = 88.dp,
                ),
                verticalArrangement = Arrangement.spacedBy(Space2),
            ) {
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

                        val noMatchesWithSearch = trimmedQuery.isNotEmpty() &&
                            needsYouList.isEmpty() &&
                            workingList.isEmpty() &&
                            readyList.isEmpty() &&
                            (!uiState.showArchivedSessions || archivedSessions.isEmpty())

                        if (noMatchesWithSearch) {
                            item(key = "search-empty") {
                                SearchEmptyResultCard(
                                    query = trimmedQuery,
                                    onClear = { searchQuery = "" },
                                )
                            }
                        } else if (uiState.projects.isEmpty() && uiState.sessions.isEmpty() && !uiState.projectModalDismissedEmpty) {
                            item(key = "empty-onboarding") {
                                EmptyProjectOnboardingCard(
                                    onOpenProject = actions.onOpenProjectModal,
                                    onDismiss = { actions.onCloseProjectModal(true) },
                                )
                            }
                        } else {
                            // Bucket 1: Needs You
                            if (needsYouList.isNotEmpty()) {
                                item(key = "header-needs-you") {
                                    val hasError = needsYouList.any { it.status == ProtocolConstants.SESSION_ERROR }
                                    Row(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .defaultMinSize(minHeight = 48.dp)
                                            .padding(top = Space1),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.SpaceBetween,
                                    ) {
                                        Text(
                                            text = skeinString(SkeinStr.sidebar_bucket_needs_you, needsYouList.size),
                                            color = if (hasError) tokens.statusFailed else tokens.statusApproval,
                                            style = MaterialTheme.typography.labelMedium,
                                            fontWeight = FontWeight.SemiBold,
                                        )
                                        TextButton(
                                            onClick = {
                                                val curIdx = needsYouList.indexOfFirst { it.id == selectedSessionId }
                                                val nextIdx = if (curIdx >= 0) (curIdx + 1) % needsYouList.size else 0
                                                actions.onOpenThread(needsYouList[nextIdx].id)
                                            },
                                            contentPadding = PaddingValues(horizontal = Space2, vertical = 2.dp),
                                            modifier = Modifier.defaultMinSize(minHeight = 48.dp),
                                        ) {
                                            Text(
                                                text = skeinString(SkeinStr.sidebar_jump_needs_you),
                                                color = colors.accent,
                                                style = MaterialTheme.typography.labelMedium,
                                                fontWeight = FontWeight.SemiBold,
                                            )
                                        }
                                    }
                                }
                                items(needsYouList, key = { "ny:${it.id}" }) { session ->
                                    renderSessionCard(session, showProjectBadge = true)
                                }
                            }

                            // Bucket 2: Working (collapsible, default expanded)
                            if (workingList.isNotEmpty()) {
                                item(key = "header-working") {
                                    CollapsibleBucketHeader(
                                        title = skeinString(SkeinStr.sidebar_bucket_working, workingList.size),
                                        accentColor = tokens.statusWorking,
                                        expanded = workingExpanded,
                                        onToggle = { workingExpanded = !workingExpanded },
                                    )
                                }
                                if (workingExpanded) {
                                    items(workingList, key = { "wk:${it.id}" }) { session ->
                                        renderSessionCard(session, showProjectBadge = true)
                                    }
                                }
                            }

                            // Bucket 3: Ready
                            if (readyList.isNotEmpty()) {
                                item(key = "header-ready") {
                                    Text(
                                        text = skeinString(SkeinStr.sidebar_bucket_ready, readyList.size),
                                        color = colors.textMuted,
                                        style = MaterialTheme.typography.labelMedium,
                                        fontWeight = FontWeight.SemiBold,
                                        modifier = Modifier.padding(top = Space2),
                                    )
                                }
                                items(readyList, key = { "rd:${it.id}" }) { session ->
                                    renderSessionCard(session, showProjectBadge = true)
                                }
                            }

                            if (needsYouList.isEmpty() && workingList.isEmpty() && readyList.isEmpty()) {
                                item(key = "all-clear") {
                                    AllClearEmptyCard()
                                }
                            }

                            // Bucket 4: Collapsible Settled / Archived Drawer
                            if (archivedSessions.isNotEmpty() || uiState.showArchivedSessions) {
                                item(key = "header-archived") {
                                    CollapsibleBucketHeader(
                                        title = if (uiState.showArchivedSessions) {
                                            skeinString(SkeinStr.sidebar_bucket_settled, archivedSessions.size)
                                        } else {
                                            "${skeinString(SkeinStr.sidebar_show_archived)} (${archivedSessions.size})"
                                        },
                                        accentColor = tokens.statusMuted,
                                        expanded = uiState.showArchivedSessions,
                                        onToggle = { actions.onSetShowArchivedSessions(!uiState.showArchivedSessions) },
                                    )
                                }
                                if (uiState.showArchivedSessions) {
                                    items(archivedSessions, key = { "ar:${it.id}" }) { session ->
                                        renderSessionCard(session, showProjectBadge = true)
                                    }
                                }
                            }
                        }
                    }

                    SessionGroupMode.PROJECTS -> {
                        val projectDisplayGroups = rawGroups.mapNotNull { group ->
                            val sessionsInGroup = resolveGroupSessions(group)
                            val isRegisteredProject = projectMap.containsKey(group.projectId)
                            val retainEmptyProject = isRegisteredProject &&
                                trimmedQuery.isEmpty() &&
                                uiState.sessionFilter == SessionFilter.ALL
                            if (sessionsInGroup.isNotEmpty() || retainEmptyProject) {
                                group to sessionsInGroup
                            } else {
                                null
                            }
                        }

                        if (uiState.projects.isEmpty() && uiState.sessions.isEmpty() && !uiState.projectModalDismissedEmpty) {
                            item(key = "projects-empty") {
                                EmptyProjectOnboardingCard(
                                    onOpenProject = actions.onOpenProjectModal,
                                    onDismiss = { actions.onCloseProjectModal(true) },
                                )
                            }
                        } else if (projectDisplayGroups.isEmpty() && trimmedQuery.isNotEmpty()) {
                            item(key = "search-empty-proj") {
                                SearchEmptyResultCard(
                                    query = trimmedQuery,
                                    onClear = { searchQuery = "" },
                                )
                            }
                        } else if (projectDisplayGroups.isEmpty()) {
                            item(key = "all-clear-proj") {
                                AllClearEmptyCard()
                            }
                        } else {
                            if (trimmedQuery.isEmpty() && uiState.projects.isNotEmpty()) {
                                item(key = "projects-count-header") {
                                    Text(
                                        text = skeinString(SkeinStr.sidebar_projects_section, uiState.projects.size),
                                        color = colors.textMuted,
                                        style = MaterialTheme.typography.labelMedium,
                                        fontWeight = FontWeight.SemiBold,
                                        modifier = Modifier.padding(top = Space1),
                                    )
                                }
                            }

                            projectDisplayGroups.forEach { (group, groupSessions) ->
                                val expanded = !isGroupCollapsed(group.key)
                                val registeredProject = projectMap[group.projectId]

                                if (registeredProject != null) {
                                    val wtCount = uiState.worktrees[registeredProject.id]?.size ?: 0
                                    val hostLabel = group.subtitle.ifBlank {
                                        hostNames[registeredProject.hostId] ?: registeredProject.hostId
                                    }
                                    item(key = "proj-hdr:${group.key}") {
                                        ProjectGroupHeader(
                                            project = registeredProject,
                                            hostLabel = hostLabel,
                                            worktreeCount = wtCount,
                                            sessionCount = groupSessions.size,
                                            expanded = expanded,
                                            onToggleExpand = { actions.onToggleGroupCollapsed(group.key) },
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
                                        )
                                    }
                                } else {
                                    item(key = "orphan-hdr:${group.key}") {
                                        val title = if (group.projectId.isBlank() || group.projectId == "unassigned") {
                                            skeinString(SkeinStr.sidebar_no_project)
                                        } else {
                                            group.label.ifBlank { group.projectId }
                                        }
                                        CollapsibleSectionGroupHeader(
                                            title = title,
                                            subtitle = group.subtitle,
                                            count = groupSessions.size,
                                            expanded = expanded,
                                            onToggle = { actions.onToggleGroupCollapsed(group.key) },
                                        )
                                    }
                                }

                                if (expanded) {
                                    if (groupSessions.isEmpty()) {
                                        item(key = "proj-empty:${group.key}") {
                                            Text(
                                                text = skeinString(SkeinStr.sidebar_project_empty_threads),
                                                color = colors.textMuted,
                                                style = MaterialTheme.typography.bodySmall,
                                                modifier = Modifier.padding(start = 36.dp, top = 2.dp, bottom = Space2),
                                            )
                                        }
                                    } else {
                                        items(groupSessions, key = { "pj:${group.key}:${it.id}" }) { session ->
                                            renderSessionCard(session, showProjectBadge = false)
                                        }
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
                                EmptyProjectOnboardingCard(
                                    onOpenProject = actions.onOpenProjectModal,
                                    onDismiss = { actions.onCloseProjectModal(true) },
                                )
                            }
                        } else if (displayGroups.isEmpty() && trimmedQuery.isNotEmpty()) {
                            item(key = "search-empty-grouped") {
                                SearchEmptyResultCard(
                                    query = trimmedQuery,
                                    onClear = { searchQuery = "" },
                                )
                            }
                        } else if (displayGroups.isEmpty()) {
                            item(key = "all-clear-grouped") {
                                AllClearEmptyCard()
                            }
                        } else {
                            displayGroups.forEach { (group, groupSessions) ->
                                val expanded = !isGroupCollapsed(group.key)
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
                                            CollapsibleSectionGroupHeader(
                                                title = localizedStatusBucketLabel(group.label),
                                                subtitle = "",
                                                count = groupSessions.size,
                                                expanded = expanded,
                                                statusDotColor = dotColor,
                                                onToggle = { actions.onToggleGroupCollapsed(group.key) },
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
                                            CollapsibleSectionGroupHeader(
                                                title = hostTitle,
                                                subtitle = localizedTransportLabel(group.subtitle),
                                                count = groupSessions.size,
                                                expanded = expanded,
                                                onToggle = { actions.onToggleGroupCollapsed(group.key) },
                                            )
                                        }

                                        else -> {
                                            val harnessKey = group.harness.ifBlank { group.label }
                                            CollapsibleSectionGroupHeader(
                                                title = localizedHarnessGroupLabel(harnessKey),
                                                subtitle = "",
                                                count = groupSessions.size,
                                                expanded = expanded,
                                                leadingGlyph = harnessGlyph(harnessKey),
                                                onToggle = { actions.onToggleGroupCollapsed(group.key) },
                                            )
                                        }
                                    }
                                }

                                if (expanded) {
                                    items(groupSessions, key = { "grp:${group.key}:${it.id}" }) { session ->
                                        renderSessionCard(session, showProjectBadge = true)
                                    }
                                }
                            }
                        }
                    }

                    SessionGroupMode.RECENT -> {
                        val recentSessions = rawGroups.flatMap { resolveGroupSessions(it) }
                        if (uiState.projects.isEmpty() && uiState.sessions.isEmpty() && !uiState.projectModalDismissedEmpty) {
                            item(key = "recent-empty-onboarding") {
                                EmptyProjectOnboardingCard(
                                    onOpenProject = actions.onOpenProjectModal,
                                    onDismiss = { actions.onCloseProjectModal(true) },
                                )
                            }
                        } else if (recentSessions.isEmpty() && trimmedQuery.isNotEmpty()) {
                            item(key = "search-empty-recent") {
                                SearchEmptyResultCard(
                                    query = trimmedQuery,
                                    onClear = { searchQuery = "" },
                                )
                            }
                        } else if (recentSessions.isEmpty()) {
                            item(key = "all-clear-recent") {
                                AllClearEmptyCard()
                            }
                        } else {
                            items(recentSessions, key = { "recent:${it.id}" }) { session ->
                                renderSessionCard(session, showProjectBadge = true)
                            }
                        }
                    }
                }
            }
        }

        // Bottom-Right FAB: + New Thread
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

        if (compactPane) {
            FloatingActionButton(
                onClick = onNewThreadClick,
                containerColor = colors.accent,
                contentColor = colors.accentText,
                shape = RoundedCornerShape(RadiusLG),
                modifier = Modifier
                    .align(Alignment.BottomEnd)
                    .padding(Space3),
            ) {
                Icon(
                    imageVector = Icons.Outlined.Add,
                    contentDescription = skeinString(SkeinStr.sidebar_new_thread),
                )
            }
        } else {
            ExtendedFloatingActionButton(
                onClick = onNewThreadClick,
                containerColor = colors.accent,
                contentColor = colors.accentText,
                shape = RoundedCornerShape(RadiusLG),
                modifier = Modifier
                    .align(Alignment.BottomEnd)
                    .padding(Space4),
                icon = {
                    Icon(
                        imageVector = Icons.Outlined.Add,
                        contentDescription = null,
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
}

@Composable
private fun ConnectionStatusPill(
    liveCount: Int,
    totalCount: Int,
    isSyncing: Boolean,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val dotColor = when {
        isSyncing -> tokens.statusApproval
        liveCount > 0 -> tokens.statusDone
        else -> tokens.statusMuted
    }
    val label = when {
        isSyncing -> skeinString(SkeinStr.phase_syncing_seq)
        totalCount > 0 -> "$liveCount/$totalCount"
        else -> skeinString(SkeinStr.phase_disconnected)
    }
    Surface(
        onClick = onClick,
        shape = CircleShape,
        color = colors.surfaceInset,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = Space2, vertical = 3.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(5.dp),
        ) {
            Box(
                modifier = Modifier
                    .size(7.dp)
                    .clip(CircleShape)
                    .background(dotColor),
            )
            Text(
                text = label,
                color = colors.text,
                style = SkeinTypographyTokens.monoSmall,
                maxLines = 1,
                softWrap = false,
            )
        }
    }
}

@Composable
private fun SidebarGroupSortMenuTrigger(
    activeMode: SessionGroupMode,
    activeSort: SessionSortOrder,
    onSelectMode: (SessionGroupMode) -> Unit,
    onSelectSort: (SessionSortOrder) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    var menuExpanded by remember { mutableStateOf(false) }

    Box(modifier = modifier) {
        Surface(
            onClick = { menuExpanded = true },
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 48.dp),
            shape = RoundedCornerShape(RadiusLG),
            color = tokens.trayBg,
            border = BorderStroke(
                width = 1.dp,
                color = if (menuExpanded) tokens.activeBorder else tokens.hairlineBorder,
            ),
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = Space3, vertical = Space2),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
            ) {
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
        ) {
            Text(
                text = skeinString(SkeinStr.sidebar_group_by_label),
                color = colors.textMuted,
                style = MaterialTheme.typography.labelSmall,
                fontWeight = FontWeight.SemiBold,
                modifier = Modifier.padding(horizontal = Space3, vertical = Space1),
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
                            color = colors.text,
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
                modifier = Modifier.padding(vertical = Space1),
            )

            Text(
                text = skeinString(SkeinStr.sidebar_sort_by_label),
                color = colors.textMuted,
                style = MaterialTheme.typography.labelSmall,
                fontWeight = FontWeight.SemiBold,
                modifier = Modifier.padding(horizontal = Space3, vertical = Space1),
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
                            color = colors.text,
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
private fun CollapsibleSectionGroupHeader(
    title: String,
    subtitle: String,
    count: Int,
    expanded: Boolean,
    onToggle: () -> Unit,
    statusDotColor: Color? = null,
    leadingGlyph: String = "",
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 48.dp)
            .clip(RoundedCornerShape(RadiusLG))
            .clickable(onClick = onToggle)
            .padding(vertical = Space1, horizontal = Space1),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(Space2),
    ) {
        Icon(
            imageVector = if (expanded) Icons.Outlined.ExpandMore else Icons.AutoMirrored.Outlined.KeyboardArrowRight,
            contentDescription = null,
            tint = colors.textMuted,
            modifier = Modifier.size(18.dp),
        )
        if (statusDotColor != null) {
            Box(
                modifier = Modifier
                    .size(8.dp)
                    .clip(CircleShape)
                    .background(statusDotColor),
            )
        }
        if (leadingGlyph.isNotEmpty()) {
            Text(
                text = leadingGlyph,
                color = colors.textMuted,
                style = SkeinTypographyTokens.monoMedium,
            )
        }
        Text(
            text = title,
            color = colors.text,
            style = MaterialTheme.typography.titleSmall,
            fontWeight = FontWeight.SemiBold,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f, fill = false),
        )
        if (subtitle.isNotBlank()) {
            SkeinPill(
                label = subtitle,
                accentColor = colors.textMuted,
                monospace = true,
            )
        }
        Spacer(modifier = Modifier.weight(1f))
        Surface(
            shape = RoundedCornerShape(RadiusPill),
            color = tokens.trayBg,
            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
        ) {
            Text(
                text = count.toString(),
                color = colors.textMuted,
                style = SkeinTypographyTokens.monoSmall,
                modifier = Modifier.padding(horizontal = Space2, vertical = 2.dp),
            )
        }
    }
}

@Composable
private fun SearchEmptyResultCard(
    query: String,
    onClear: () -> Unit,
) {
    val colors = SkeinTheme.colors
    SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
        Text(
            text = skeinString(SkeinStr.sidebar_search_empty, query),
            color = colors.textMuted,
            style = MaterialTheme.typography.bodyMedium,
        )
        OutlinedButton(
            onClick = onClear,
            modifier = Modifier.defaultMinSize(minHeight = 48.dp),
            shape = RoundedCornerShape(RadiusLG),
            border = BorderStroke(1.dp, colors.borderControl),
            colors = skeinOutlinedButtonColors(contentColor = colors.text),
        ) {
            Text(
                text = skeinString(SkeinStr.sidebar_search_clear),
                style = MaterialTheme.typography.labelMedium,
            )
        }
    }
}

@Composable
private fun AllClearEmptyCard() {
    val colors = SkeinTheme.colors
    SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
        Text(
            text = skeinString(SkeinStr.sidebar_all_clear),
            color = colors.text,
            style = MaterialTheme.typography.titleSmall,
        )
        Text(
            text = skeinString(SkeinStr.sessions_empty),
            color = colors.textMuted,
            style = MaterialTheme.typography.bodySmall,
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
private fun SessionFilterChip(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        onClick = onClick,
        modifier = Modifier.defaultMinSize(minWidth = 48.dp, minHeight = 36.dp),
        shape = RoundedCornerShape(RadiusLG),
        color = if (selected) lerp(colors.surface, colors.accent, 0.14f) else colors.surface,
        border = BorderStroke(1.dp, if (selected) tokens.activeBorder else tokens.hairlineBorder),
    ) {
        Box(
            modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = label,
                color = if (selected) colors.accent else colors.textMuted,
                style = MaterialTheme.typography.labelMedium,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                maxLines = 1,
                softWrap = false,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun CollapsibleBucketHeader(
    title: String,
    accentColor: Color,
    expanded: Boolean,
    onToggle: () -> Unit,
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 48.dp)
            .clip(RoundedCornerShape(RadiusMD))
            .clickable(onClick = onToggle)
            .padding(vertical = Space1, horizontal = 2.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(Space1),
    ) {
        Icon(
            imageVector = if (expanded) Icons.Outlined.ExpandMore else Icons.AutoMirrored.Outlined.KeyboardArrowRight,
            contentDescription = null,
            tint = accentColor,
            modifier = Modifier.size(16.dp),
        )
        Text(
            text = title,
            color = accentColor,
            style = MaterialTheme.typography.labelMedium,
            fontWeight = FontWeight.SemiBold,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
    }
}

@Composable
private fun ProjectGroupHeader(
    project: Project,
    hostLabel: String,
    worktreeCount: Int,
    sessionCount: Int,
    expanded: Boolean,
    onToggleExpand: () -> Unit,
    onNewDraft: () -> Unit,
    onRefreshWorktrees: () -> Unit,
    onRemoveProject: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    var menuExpanded by remember { mutableStateOf(false) }

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 48.dp)
            .clip(RoundedCornerShape(RadiusLG))
            .clickable(onClick = onToggleExpand)
            .padding(vertical = Space1, horizontal = 2.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(Space2),
    ) {
        Icon(
            imageVector = if (expanded) Icons.Outlined.ExpandMore else Icons.AutoMirrored.Outlined.KeyboardArrowRight,
            contentDescription = null,
            tint = colors.textMuted,
            modifier = Modifier.size(18.dp),
        )
        ProjectIdentityBadge(name = project.name.ifBlank { project.id })
        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(1.dp),
        ) {
            Text(
                text = project.name.ifBlank { project.id },
                color = colors.text,
                style = MaterialTheme.typography.titleSmall,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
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
        Surface(
            shape = RoundedCornerShape(RadiusPill),
            color = tokens.trayBg,
            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
        ) {
            Text(
                text = sessionCount.toString(),
                color = colors.textMuted,
                style = SkeinTypographyTokens.monoSmall,
                modifier = Modifier.padding(horizontal = Space2, vertical = 2.dp),
            )
        }
        IconButton(onClick = onNewDraft) {
            Icon(
                imageVector = Icons.Outlined.Add,
                contentDescription = skeinString(SkeinStr.sidebar_new_thread),
                tint = colors.accent,
                modifier = Modifier.size(18.dp),
            )
        }
        Box {
            IconButton(onClick = { menuExpanded = true }) {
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
    }
}

/**
 * Zeron / T3 3-row thread card:
 * - Unbacked status glyph (no colored pill behind status dot/glyph)
 * - Selected state uses sidebarSelectedBg / insetSidebarSelectedBg with ZERO hard border
 * - Row 1: status glyph + ProjectIdentityBadge + title + monochrome harnessGlyph
 * - Row 2: source branch (prioritizing sourceContext.branch) + blocking/active/ready subtitle
 * - Row 3: DiffStatsText + optional RiskBoundaryBadge + conditional peer overlap `⚠ N`
 */
@Composable
private fun ThreadRowCard(
    session: Session,
    digest: SessionDigest?,
    projectName: String,
    branch: String,
    overlapCount: Int,
    pendingApproval: ApprovalRequest?,
    approvalBoundary: String?,
    errorSummary: String,
    selected: Boolean,
    insetCards: Boolean,
    compactPane: Boolean,
    showProjectBadge: Boolean,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens

    val selectedBg = if (insetCards) tokens.insetSidebarSelectedBg else tokens.sidebarSelectedBg
    val cardContainerColor = when {
        selected -> selectedBg
        compactPane -> Color.Transparent
        else -> tokens.cardBg
    }
    // Strictly zero hard border on selected state; subtle hairline only on unselected standalone cards.
    val cardBorder = if (selected || compactPane) {
        null
    } else {
        BorderStroke(0.5.dp, tokens.hairlineBorder)
    }

    val isNeedsApproval = session.status == ProtocolConstants.SESSION_WAITING_APPROVAL ||
        session.unreadApprovals > 0 ||
        pendingApproval != null
    val isError = session.status == ProtocolConstants.SESSION_ERROR
    val isRunning = session.status == ProtocolConstants.SESSION_RUNNING

    val rawSummary = digest?.summary.orEmpty()
    val cleanSummary = remember(rawSummary) { stripMarkdownForPreview(rawSummary) }

    val row2Subtitle = when {
        isNeedsApproval -> {
            val detail = pendingApproval?.command?.ifBlank { pendingApproval.filePath }
                ?.ifBlank { pendingApproval.kind }
                ?: skeinString(SkeinStr.sidebar_badge_approval)
            skeinString(SkeinStr.sidebar_subtitle_approval, detail)
        }
        isError -> {
            val errDetail = errorSummary.ifBlank { cleanSummary }.ifBlank { skeinString(SkeinStr.sidebar_badge_error) }
            skeinString(SkeinStr.sidebar_subtitle_error, errDetail)
        }
        isRunning -> {
            val tool = digest?.activeTool.orEmpty().ifBlank { harnessShortName(session.harness) }
            skeinString(SkeinStr.sidebar_subtitle_working, tool)
        }
        cleanSummary.isNotBlank() -> cleanSummary
        else -> skeinString(
            SkeinStr.sidebar_subtitle_ready,
            harnessShortName(session.harness),
            session.model.ifBlank { branch.ifBlank { "-" } },
        )
    }
    val row2Color = when {
        isError -> tokens.statusFailed
        isNeedsApproval -> tokens.statusApproval
        else -> colors.textMuted
    }

    val additions = digest?.additions ?: session.additions
    val deletions = digest?.deletions ?: session.deletions

    Surface(
        onClick = onClick,
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(RadiusLG),
        color = cardContainerColor,
        border = cardBorder,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = Space3, vertical = Space2),
            verticalArrangement = Arrangement.spacedBy(Space1),
        ) {
            // Row 1: Unbacked status glyph + ProjectIdentityBadge + Title + Monochrome harnessGlyph
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
            ) {
                when {
                    isRunning && !isNeedsApproval -> {
                        BraidedThinkingIndicator(
                            color = tokens.statusWorking,
                            modifier = Modifier.size(width = 18.dp, height = 12.dp),
                        )
                    }
                    isError -> {
                        Text(
                            text = "✕",
                            color = tokens.statusFailed,
                            style = SkeinTypographyTokens.monoSmall,
                            fontWeight = FontWeight.Bold,
                        )
                    }
                    isNeedsApproval -> {
                        Text(
                            text = "!",
                            color = tokens.statusApproval,
                            style = SkeinTypographyTokens.monoMedium,
                            fontWeight = FontWeight.Bold,
                        )
                    }
                    else -> {
                        Text(
                            text = "○",
                            color = tokens.statusMuted,
                            style = SkeinTypographyTokens.monoSmall,
                        )
                    }
                }

                if (showProjectBadge && projectName.isNotBlank()) {
                    ProjectIdentityBadge(name = projectName)
                }

                Text(
                    text = session.title.ifBlank { session.id },
                    color = colors.text,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = if (selected || isNeedsApproval) FontWeight.SemiBold else FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )

                Text(
                    text = harnessGlyph(session.harness),
                    color = colors.textMuted,
                    style = SkeinTypographyTokens.monoMedium,
                )
            }

            // Row 2: Source branch + blocking/active/ready subtitle
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
            ) {
                if (branch.isNotBlank()) {
                    Text(
                        text = branch,
                        color = tokens.mutedFileText,
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Text(
                        text = "·",
                        color = tokens.mutedFileText,
                        style = SkeinTypographyTokens.monoSmall,
                    )
                }
                Text(
                    text = row2Subtitle,
                    color = row2Color,
                    style = MaterialTheme.typography.bodySmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
            }

            // Row 3: DiffStats + RiskBoundaryBadge + conditional Peer Overlap `⚠ N` + Archived
            val hasRow3 = additions > 0 ||
                deletions > 0 ||
                approvalBoundary != null ||
                overlapCount > 0 ||
                session.archived
            if (hasRow3) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(Space2),
                ) {
                    if (additions > 0 || deletions > 0) {
                        DiffStatsText(additions = additions, deletions = deletions)
                    }
                    if (!approvalBoundary.isNullOrBlank()) {
                        RiskBoundaryBadge(boundary = approvalBoundary)
                    }
                    Spacer(modifier = Modifier.weight(1f))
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
    }
}

@Composable
private fun EmptyProjectOnboardingCard(
    onOpenProject: () -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = SkeinTheme.colors
    SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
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
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(Space2),
        ) {
            Button(
                onClick = onOpenProject,
                modifier = Modifier
                    .weight(1f)
                    .defaultMinSize(minHeight = 48.dp),
                shape = RoundedCornerShape(RadiusLG),
                colors = skeinPrimaryButtonColors(),
            ) {
                Text(
                    text = skeinString(SkeinStr.project_open_btn),
                    style = MaterialTheme.typography.labelMedium,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    softWrap = false,
                )
            }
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
                    text = skeinString(SkeinStr.common_dismiss),
                    style = MaterialTheme.typography.labelMedium,
                    maxLines = 1,
                    softWrap = false,
                )
            }
        }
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
