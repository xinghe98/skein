package io.github.xinghe98.skein.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ViewSidebar
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Forum
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.NavigationBarItemDefaults
import androidx.compose.material3.NavigationRail
import androidx.compose.material3.NavigationRailItem
import androidx.compose.material3.NavigationRailItemDefaults
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.resolve
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.PlatformBackHandler
import io.github.xinghe98.skein.state.DetailRoute
import io.github.xinghe98.skein.state.MainTab
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.screens.pty.RemotePtySheet
import io.github.xinghe98.skein.ui.screens.review.ReviewPanelContainer
import io.github.xinghe98.skein.ui.theme.RadiusCard
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.Space4
import io.github.xinghe98.skein.ui.theme.nestedRadius
import org.jetbrains.compose.ui.tooling.preview.Preview

private val ExpandedLayoutBreakpoint = 840.dp

@Composable
fun SkeinAppScaffold(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    var reviewPanelOpen by rememberSaveable { mutableStateOf(true) }

    val onCloseWorkspace: () -> Unit = {
        if (uiState.draftSession != null) {
            actions.onCancelDraftSession()
        }
        actions.onCloseDetail()
    }

    val hasBackTarget = uiState.securityAlert == null && (
        uiState.activePty != null ||
            uiState.quickPickerOpen ||
            uiState.activePairInvite != null ||
            uiState.detailRoute != null ||
            uiState.draftSession != null
        )

    PlatformBackHandler(enabled = hasBackTarget) {
        when {
            uiState.activePty != null -> actions.onClosePty()
            uiState.quickPickerOpen -> actions.onCloseQuickPicker()
            uiState.activePairInvite != null -> actions.onDismissPairInvite()
            else -> onCloseWorkspace()
        }
    }

    BoxWithConstraints(
        modifier = modifier
            .fillMaxSize()
            .background(if (uiState.insetCards) tokens.insetFrameBg else colors.background),
    ) {
        val isExpandedLayout = maxWidth >= ExpandedLayoutBreakpoint

        if (isExpandedLayout) {
            ExpandedZeronShell(
                uiState = uiState,
                actions = actions,
                reviewPanelOpen = reviewPanelOpen,
                onToggleReviewPanel = { reviewPanelOpen = !reviewPanelOpen },
                onCloseWorkspace = onCloseWorkspace,
            )
        } else {
            CompactPhoneShell(
                uiState = uiState,
                actions = actions,
                onCloseWorkspace = onCloseWorkspace,
            )
        }

        // Global Error / Status Banner
        uiState.bannerMessage?.let { msgSpec ->
            Surface(
                modifier = Modifier
                    .align(Alignment.TopCenter)
                    .widthIn(max = 640.dp)
                    .fillMaxWidth()
                    .statusBarsPadding()
                    .padding(top = 64.dp, start = Space3, end = Space3),
                shape = RoundedCornerShape(10.dp),
                color = lerp(colors.surface, tokens.statusFailed, 0.14f),
                border = BorderStroke(1.dp, tokens.statusFailed),
                shadowElevation = 4.dp,
            ) {
                Row(
                    modifier = Modifier.padding(start = Space3, end = 4.dp, top = 6.dp, bottom = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(Space2),
                ) {
                    Text(
                        text = msgSpec.resolve(),
                        color = colors.text,
                        style = MaterialTheme.typography.bodySmall,
                        modifier = Modifier.weight(1f),
                    )
                    IconButton(onClick = actions.onDismissBanner) {
                        Icon(
                            imageVector = Icons.Outlined.Close,
                            contentDescription = skeinString(SkeinStr.common_dismiss),
                            tint = colors.textMuted,
                        )
                    }
                }
            }
        }
    }

    // Global Modal Overlays
    if (uiState.quickPickerOpen) {
        QuickPickerModal(
            uiState = uiState,
            actions = actions,
        )
    }

    if (uiState.projectOpenModalVisible) {
        ProjectOpenSheet(
            uiState = uiState,
            actions = actions,
        )
    }

    uiState.activePty?.let { ptyState ->
        RemotePtySheet(
            ptyState = ptyState,
            onWriteText = actions.onWritePtyInput,
            onWriteBytes = actions.onWritePtyBytes,
            onResize = actions.onResizePty,
            onClear = actions.onClearPtyOutput,
            onClose = actions.onClosePty,
        )
    }

    // Non-dismissible security verification gate (highest z-order)
    uiState.securityAlert?.let { alert ->
        SecurityBlockingDialog(
            alert = alert,
            onRepinPairing = actions.onSecurityRepin,
            onDisconnectClose = actions.onSecurityDisconnect,
        )
    }
}

@Composable
private fun CompactPhoneShell(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    onCloseWorkspace: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val inDetail = uiState.detailRoute != null || uiState.draftSession != null

    Scaffold(
        modifier = Modifier.fillMaxSize(),
        containerColor = colors.background,
        contentWindowInsets = WindowInsets(0, 0, 0, 0),
        bottomBar = {
            if (!inDetail) {
                Column {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(1.dp)
                            .background(colors.borderSubtle),
                    )
                    NavigationBar(
                        containerColor = colors.headerBg,
                        tonalElevation = 0.dp,
                    ) {
                        val navColors = NavigationBarItemDefaults.colors(
                            selectedIconColor = colors.accent,
                            selectedTextColor = colors.accent,
                            indicatorColor = colors.accent.copy(alpha = 0.16f),
                            unselectedIconColor = colors.textMuted,
                            unselectedTextColor = colors.textMuted,
                        )
                        NavigationBarItem(
                            selected = uiState.currentTab == MainTab.HOSTS,
                            onClick = { actions.onSelectTab(MainTab.HOSTS) },
                            icon = { Icon(Icons.Outlined.Dns, contentDescription = null) },
                            label = {
                                Text(
                                    text = skeinString(SkeinStr.nav_hosts),
                                    fontSize = 11.sp,
                                    maxLines = 1,
                                    softWrap = false,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            },
                            colors = navColors,
                        )
                        NavigationBarItem(
                            selected = uiState.currentTab == MainTab.SESSIONS,
                            onClick = { actions.onSelectTab(MainTab.SESSIONS) },
                            icon = { Icon(Icons.Outlined.Forum, contentDescription = null) },
                            label = {
                                Text(
                                    text = skeinString(SkeinStr.nav_sessions),
                                    fontSize = 11.sp,
                                    maxLines = 1,
                                    softWrap = false,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            },
                            colors = navColors,
                        )
                        NavigationBarItem(
                            selected = uiState.currentTab == MainTab.APPROVALS,
                            onClick = { actions.onSelectTab(MainTab.APPROVALS) },
                            icon = {
                                BadgedBox(
                                    badge = {
                                        if (uiState.approvals.isNotEmpty()) {
                                            Badge(
                                                containerColor = tokens.statusApproval,
                                                contentColor = colors.accentText,
                                            ) {
                                                Text("${uiState.approvals.size}")
                                            }
                                        }
                                    },
                                ) {
                                    Icon(Icons.Outlined.CheckCircle, contentDescription = null)
                                }
                            },
                            label = {
                                Text(
                                    text = skeinString(SkeinStr.nav_approvals),
                                    fontSize = 11.sp,
                                    maxLines = 1,
                                    softWrap = false,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            },
                            colors = navColors,
                        )
                        NavigationBarItem(
                            selected = uiState.currentTab == MainTab.SETTINGS,
                            onClick = { actions.onSelectTab(MainTab.SETTINGS) },
                            icon = { Icon(Icons.Outlined.Settings, contentDescription = null) },
                            label = {
                                Text(
                                    text = skeinString(SkeinStr.nav_settings),
                                    fontSize = 11.sp,
                                    maxLines = 1,
                                    softWrap = false,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            },
                            colors = navColors,
                        )
                    }
                }
            }
        },
    ) { innerPadding ->
        Box(
            modifier = Modifier
                .fillMaxSize()
                .padding(innerPadding),
        ) {
            when (val detail = uiState.detailRoute) {
                is DetailRoute.QrPairing -> {
                    PairingScreen(
                        draft = uiState.pairingDraft,
                        onBack = actions.onCloseDetail,
                        onInputChanged = actions.onPairingInputChanged,
                        onQrScanned = actions.onQrScanned,
                        onClear = actions.onClearPairing,
                        onSubmitPair = actions.onSubmitPairing,
                    )
                }

                is DetailRoute.ThreadTimeline -> {
                    ThreadWorkspaceScreen(
                        sessionId = detail.sessionId,
                        uiState = uiState,
                        actions = actions,
                        onBack = onCloseWorkspace,
                        showBackButton = true,
                        showReviewTabs = true,
                    )
                }

                null -> {
                    if (uiState.draftSession != null) {
                        ThreadWorkspaceScreen(
                            sessionId = null,
                            uiState = uiState,
                            actions = actions,
                            onBack = onCloseWorkspace,
                            showBackButton = true,
                            showReviewTabs = true,
                        )
                    } else {
                        when (uiState.currentTab) {
                            MainTab.HOSTS -> HostsScreen(uiState = uiState, actions = actions)
                            MainTab.SESSIONS -> SessionsScreen(uiState = uiState, actions = actions)
                            MainTab.APPROVALS -> ApprovalsScreen(uiState = uiState, actions = actions)
                            MainTab.SETTINGS -> SettingsScreen(uiState = uiState, actions = actions)
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ExpandedZeronShell(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    reviewPanelOpen: Boolean,
    onToggleReviewPanel: () -> Unit,
    onCloseWorkspace: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val inset = uiState.insetCards

    val isDraftMode = uiState.draftSession != null
    val visibleIds = remember(uiState.visibleSessions) {
        uiState.visibleSessions.mapTo(HashSet()) { it.id }
    }
    val firstGroupedSessionId = uiState.groupedSessions
        .asSequence()
        .flatMap { it.sessionIds.asSequence() }
        .firstOrNull { it in visibleIds }
    val activeSessionId: String? = if (isDraftMode) {
        null
    } else {
        (uiState.detailRoute as? DetailRoute.ThreadTimeline)?.sessionId
            ?: firstGroupedSessionId
            ?: uiState.visibleSessions.firstOrNull()?.id
    }
    val canShowReviewPane = uiState.currentTab == MainTab.SESSIONS &&
        uiState.detailRoute !is DetailRoute.QrPairing &&
        !isDraftMode &&
        activeSessionId != null

    val railColors = NavigationRailItemDefaults.colors(
        selectedIconColor = colors.accent,
        selectedTextColor = colors.accent,
        indicatorColor = colors.accent.copy(alpha = 0.16f),
        unselectedIconColor = colors.textMuted,
        unselectedTextColor = colors.textMuted,
    )

    Row(
        modifier = Modifier
            .fillMaxSize()
            .background(if (inset) tokens.insetFrameBg else colors.background)
            .navigationBarsPadding(),
    ) {
        NavigationRail(
            containerColor = if (inset) tokens.insetFrameBg else colors.headerBg,
            modifier = Modifier
                .fillMaxHeight()
                .statusBarsPadding(),
        ) {
            NavigationRailItem(
                selected = uiState.currentTab == MainTab.HOSTS,
                onClick = { actions.onSelectTab(MainTab.HOSTS) },
                icon = { Icon(Icons.Outlined.Dns, contentDescription = null) },
                label = { Text(skeinString(SkeinStr.nav_hosts), fontSize = 11.sp, maxLines = 1) },
                colors = railColors,
            )
            NavigationRailItem(
                selected = uiState.currentTab == MainTab.SESSIONS,
                onClick = { actions.onSelectTab(MainTab.SESSIONS) },
                icon = { Icon(Icons.Outlined.Forum, contentDescription = null) },
                label = { Text(skeinString(SkeinStr.nav_sessions), fontSize = 11.sp, maxLines = 1) },
                colors = railColors,
            )
            NavigationRailItem(
                selected = uiState.currentTab == MainTab.APPROVALS,
                onClick = { actions.onSelectTab(MainTab.APPROVALS) },
                icon = {
                    BadgedBox(
                        badge = {
                            if (uiState.approvals.isNotEmpty()) {
                                Badge(
                                    containerColor = tokens.statusApproval,
                                    contentColor = colors.accentText,
                                ) {
                                    Text("${uiState.approvals.size}")
                                }
                            }
                        },
                    ) {
                        Icon(Icons.Outlined.CheckCircle, contentDescription = null)
                    }
                },
                label = { Text(skeinString(SkeinStr.nav_approvals), fontSize = 11.sp, maxLines = 1) },
                colors = railColors,
            )
            NavigationRailItem(
                selected = uiState.currentTab == MainTab.SETTINGS,
                onClick = { actions.onSelectTab(MainTab.SETTINGS) },
                icon = { Icon(Icons.Outlined.Settings, contentDescription = null) },
                label = { Text(skeinString(SkeinStr.nav_settings), fontSize = 11.sp, maxLines = 1) },
                colors = railColors,
            )

            Spacer(modifier = Modifier.weight(1f))

            IconButton(onClick = actions.onOpenQuickPicker) {
                Icon(
                    imageVector = Icons.Outlined.Search,
                    contentDescription = skeinString(SkeinStr.sidebar_picker_button),
                    tint = colors.textMuted,
                )
            }

            if (canShowReviewPane) {
                IconButton(onClick = onToggleReviewPanel) {
                    Icon(
                        imageVector = Icons.AutoMirrored.Outlined.ViewSidebar,
                        contentDescription = skeinString(SkeinStr.thread_tab_diff),
                        tint = if (reviewPanelOpen) colors.accent else colors.textMuted,
                    )
                }
            }
        }

        if (!inset) {
            Box(
                modifier = Modifier
                    .fillMaxHeight()
                    .width(1.dp)
                    .background(tokens.hairlineBorder),
            )
        }

        val framePad = if (inset) Space2 else 0.dp
        val paneGap = if (inset) Space2 else 0.dp

        Row(
            modifier = Modifier
                .weight(1f)
                .fillMaxHeight()
                .padding(framePad),
            horizontalArrangement = Arrangement.spacedBy(paneGap),
        ) {
            when {
                uiState.detailRoute is DetailRoute.QrPairing -> {
                    ZeronPaneFrame(
                        insetCards = inset,
                        modifier = Modifier
                            .weight(1f)
                            .fillMaxHeight(),
                    ) {
                        PairingScreen(
                            draft = uiState.pairingDraft,
                            onBack = actions.onCloseDetail,
                            onInputChanged = actions.onPairingInputChanged,
                            onQrScanned = actions.onQrScanned,
                            onClear = actions.onClearPairing,
                            onSubmitPair = actions.onSubmitPairing,
                        )
                    }
                }

                uiState.currentTab == MainTab.SESSIONS -> {
                    // Column 1: Threads Triage List (280.dp)
                    ZeronPaneFrame(
                        insetCards = inset,
                        modifier = Modifier
                            .width(280.dp)
                            .fillMaxHeight(),
                    ) {
                        SessionsScreen(
                            uiState = uiState,
                            actions = actions,
                            selectedSessionId = activeSessionId,
                            compactPane = true,
                        )
                    }

                    if (!inset) {
                        Box(
                            modifier = Modifier
                                .fillMaxHeight()
                                .width(1.dp)
                                .background(tokens.hairlineBorder),
                        )
                    }

                    // Column 2: Active Thread Workspace or Draft Mode (flexible weight)
                    ZeronPaneFrame(
                        insetCards = inset,
                        modifier = Modifier
                            .weight(1f)
                            .fillMaxHeight(),
                    ) {
                        if (isDraftMode || activeSessionId != null) {
                            ThreadWorkspaceScreen(
                                sessionId = activeSessionId,
                                uiState = uiState,
                                actions = actions,
                                onBack = onCloseWorkspace,
                                showBackButton = false,
                                showReviewTabs = false,
                            )
                        } else {
                            ExpandedEmptyWorkspace(
                                hasProjects = uiState.projects.isNotEmpty(),
                                onOpenProject = actions.onOpenProjectModal,
                                onStartDraft = {
                                    val first = uiState.projects.firstOrNull()
                                    if (first != null) {
                                        actions.onStartDraftSession(first.hostId, first.id, "")
                                    } else {
                                        actions.onOpenProjectModal()
                                    }
                                },
                            )
                        }
                    }

                    // Column 3: Collapsible Right Review Panel (360.dp)
                    if (reviewPanelOpen && !isDraftMode && activeSessionId != null) {
                        if (!inset) {
                            Box(
                                modifier = Modifier
                                    .fillMaxHeight()
                                    .width(1.dp)
                                    .background(tokens.hairlineBorder),
                            )
                        }
                        ZeronPaneFrame(
                            insetCards = inset,
                            modifier = Modifier
                                .width(360.dp)
                                .fillMaxHeight(),
                        ) {
                            ReviewPanelContainer(
                                sessionId = activeSessionId,
                                uiState = uiState,
                                actions = actions,
                                modifier = Modifier.fillMaxSize(),
                            )
                        }
                    }
                }

                uiState.currentTab == MainTab.HOSTS -> {
                    ZeronPaneFrame(
                        insetCards = inset,
                        modifier = Modifier
                            .weight(1f)
                            .fillMaxHeight(),
                    ) {
                        HostsScreen(uiState = uiState, actions = actions)
                    }
                }

                uiState.currentTab == MainTab.APPROVALS -> {
                    ZeronPaneFrame(
                        insetCards = inset,
                        modifier = Modifier
                            .weight(1f)
                            .fillMaxHeight(),
                    ) {
                        ApprovalsScreen(uiState = uiState, actions = actions)
                    }
                }

                uiState.currentTab == MainTab.SETTINGS -> {
                    ZeronPaneFrame(
                        insetCards = inset,
                        modifier = Modifier
                            .weight(1f)
                            .fillMaxHeight(),
                    ) {
                        SettingsScreen(uiState = uiState, actions = actions)
                    }
                }
            }
        }
    }
}

@Composable
private fun ZeronPaneFrame(
    insetCards: Boolean,
    modifier: Modifier = Modifier,
    content: @Composable () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    if (insetCards) {
        Surface(
            modifier = modifier,
            shape = RoundedCornerShape(RadiusCard),
            color = tokens.cardBg,
            border = BorderStroke(1.dp, tokens.hairlineBorder),
        ) {
            content()
        }
    } else {
        Box(
            modifier = modifier.background(colors.background),
        ) {
            content()
        }
    }
}

@Composable
private fun ExpandedEmptyWorkspace(
    hasProjects: Boolean,
    onOpenProject: () -> Unit,
    onStartDraft: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val innerRadius = nestedRadius(RadiusCard, Space2)

    Box(
        modifier = Modifier
            .fillMaxSize()
            .padding(Space4),
        contentAlignment = Alignment.Center,
    ) {
        Surface(
            modifier = Modifier.widthIn(max = 420.dp),
            shape = RoundedCornerShape(innerRadius),
            color = colors.surfaceInset,
            border = BorderStroke(1.dp, tokens.hairlineBorder),
        ) {
            Column(
                modifier = Modifier.padding(Space4),
                verticalArrangement = Arrangement.spacedBy(Space3),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Text(
                    text = skeinString(
                        if (hasProjects) SkeinStr.sidebar_new_thread else SkeinStr.project_empty_landing_title,
                    ),
                    color = colors.text,
                    style = MaterialTheme.typography.titleMedium,
                )
                Text(
                    text = skeinString(
                        if (hasProjects) SkeinStr.sessions_empty else SkeinStr.project_empty_landing_body,
                    ),
                    color = colors.textMuted,
                    style = MaterialTheme.typography.bodySmall,
                )
                Button(
                    onClick = if (hasProjects) onStartDraft else onOpenProject,
                    modifier = Modifier.defaultMinSize(minHeight = 48.dp),
                    shape = RoundedCornerShape(innerRadius),
                    colors = skeinPrimaryButtonColors(),
                ) {
                    Text(
                        text = skeinString(
                            if (hasProjects) SkeinStr.sidebar_new_thread else SkeinStr.project_open_btn,
                        ),
                        style = MaterialTheme.typography.titleSmall,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }
        }
    }
}

@Preview
@Composable
private fun SkeinAppScaffoldPreview() {
    val state = remember { DemoPreviewBridgeClient().state }.collectAsState().value
    val snap = state.snapshot
    SkeinThemeProvider(themeId = SkeinThemeId.ZERON_DARK) {
        SkeinAppScaffold(
            uiState = SkeinUiState(
                currentTab = MainTab.SESSIONS,
                hosts = snap.hosts,
                projects = snap.projects,
                worktrees = snap.worktrees,
                sessions = snap.sessions.values.toList(),
                timelines = snap.timelines,
                digests = state.digests,
                approvals = snap.allApprovals(),
                demoMode = true,
            ),
            actions = SkeinUiActions(),
        )
    }
}
