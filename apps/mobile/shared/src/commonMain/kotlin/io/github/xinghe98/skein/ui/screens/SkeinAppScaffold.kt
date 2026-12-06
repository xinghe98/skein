package io.github.xinghe98.skein.ui.screens

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.expandHorizontally
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkHorizontally
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ViewSidebar
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.FolderOpen
import androidx.compose.material.icons.outlined.Forum
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationRail
import androidx.compose.material3.NavigationRailItem
import androidx.compose.material3.NavigationRailItemDefaults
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
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.text.font.FontWeight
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
import io.github.xinghe98.skein.ui.components.ZeronBottomGradientScrim
import io.github.xinghe98.skein.ui.components.ZeronEmptyState
import io.github.xinghe98.skein.ui.components.ZeronFloatingNavBar
import io.github.xinghe98.skein.ui.components.ZeronFloatingNavItem
import io.github.xinghe98.skein.ui.components.ZeronTonalCircleButton
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.screens.pty.RemotePtySheet
import io.github.xinghe98.skein.ui.screens.review.ReviewPanelContainer
import io.github.xinghe98.skein.ui.theme.RadiusCard
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.Space4
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import org.jetbrains.compose.ui.tooling.preview.Preview

private val ExpandedLayoutBreakpoint = 840.dp

private sealed interface CompactRoute {
    data object MainTabs : CompactRoute
    data object QrPairing : CompactRoute
    data class Thread(val sessionId: String?) : CompactRoute
}

private enum class ExpandedRoute {
    PAIRING,
    HOSTS,
    SESSIONS,
    APPROVALS,
    SETTINGS,
}

@Composable
fun SkeinAppScaffold(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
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

    var lastBanner by remember { mutableStateOf(uiState.bannerMessage) }
    if (uiState.bannerMessage != null) {
        lastBanner = uiState.bannerMessage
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

        // Global Error / Status Banner (Zeron pill surface with smooth top slide + fade)
        AnimatedVisibility(
            visible = uiState.bannerMessage != null,
            modifier = Modifier
                .align(Alignment.TopCenter)
                .widthIn(max = 640.dp)
                .fillMaxWidth()
                .statusBarsPadding()
                .padding(top = 64.dp, start = Space3, end = Space3),
            enter = slideInVertically(
                animationSpec = SkeinMotion.intOffsetSpatialSpec(reducedMotion),
                initialOffsetY = { -it },
            ) + fadeIn(SkeinMotion.fastEffectsSpec(reducedMotion)),
            exit = slideOutVertically(
                animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
                targetOffsetY = { -it },
            ) + fadeOut(SkeinMotion.fastEffectsSpec(reducedMotion)),
        ) {
            lastBanner?.let { msgSpec ->
                Surface(
                    modifier = Modifier.fillMaxWidth(),
                    shape = RoundedCornerShape(24.dp),
                    color = lerp(MaterialTheme.colorScheme.surfaceContainerHigh, tokens.statusFailed, 0.16f),
                    shadowElevation = 2.dp,
                ) {
                    Row(
                        modifier = Modifier.padding(start = 18.dp, end = 6.dp, top = 8.dp, bottom = 8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(Space2),
                    ) {
                        Text(
                            text = msgSpec.resolve(),
                            color = colors.text,
                            style = MaterialTheme.typography.bodySmall,
                            modifier = Modifier.weight(1f),
                        )
                        ZeronTonalCircleButton(
                            icon = Icons.Outlined.Close,
                            contentDescription = skeinString(SkeinStr.common_dismiss),
                            onClick = actions.onDismissBanner,
                            size = 36.dp,
                            iconSize = 18.dp,
                            containerColor = Color.Transparent,
                            contentColor = colors.textMuted,
                        )
                    }
                }
            }
        }

        // Global Quick Picker Search Overlay (smooth Zeron scale + fade transition)
        AnimatedVisibility(
            visible = uiState.quickPickerOpen,
            modifier = Modifier.fillMaxSize(),
            enter = SkeinMotion.modalOverlayEnter(reducedMotion),
            exit = SkeinMotion.modalOverlayExit(reducedMotion),
        ) {
            QuickPickerModal(
                uiState = uiState,
                actions = actions,
            )
        }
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
    val reducedMotion = rememberReducedMotion()

    val currentRoute: CompactRoute = when (val detail = uiState.detailRoute) {
        is DetailRoute.QrPairing -> CompactRoute.QrPairing
        is DetailRoute.ThreadTimeline -> CompactRoute.Thread(detail.sessionId)
        null -> if (uiState.draftSession != null) CompactRoute.Thread(null) else CompactRoute.MainTabs
    }
    val inDetail = currentRoute !is CompactRoute.MainTabs

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(colors.background),
    ) {
        // Layer 1: Outer Navigation (MainTabs <-> Thread / QrPairing)
        AnimatedContent(
            targetState = currentRoute,
            modifier = Modifier.fillMaxSize(),
            transitionSpec = {
                val from = initialState
                val to = targetState
                val targetInDetail = to !is CompactRoute.MainTabs
                val initialInDetail = from !is CompactRoute.MainTabs
                when {
                    targetInDetail != initialInDetail ->
                        SkeinMotion.screenPushTransition(
                            forward = targetInDetail,
                            reducedMotion = reducedMotion,
                        )
                    from is CompactRoute.Thread &&
                        to is CompactRoute.Thread &&
                        from.sessionId == null &&
                        to.sessionId != null ->
                        SkeinMotion.tabSwitchTransition(
                            direction = 0,
                            reducedMotion = reducedMotion,
                        )
                    else ->
                        SkeinMotion.screenPushTransition(
                            forward = true,
                            reducedMotion = reducedMotion,
                        )
                }
            },
            label = "compact-route",
        ) { route ->
            when (route) {
                CompactRoute.QrPairing -> {
                    PairingScreen(
                        draft = uiState.pairingDraft,
                        onBack = actions.onCloseDetail,
                        onInputChanged = actions.onPairingInputChanged,
                        onQrScanned = actions.onQrScanned,
                        onClear = actions.onClearPairing,
                        onSubmitPair = actions.onSubmitPairing,
                    )
                }

                is CompactRoute.Thread -> {
                    ThreadWorkspaceScreen(
                        sessionId = route.sessionId,
                        uiState = uiState,
                        actions = actions,
                        onBack = onCloseWorkspace,
                        showBackButton = true,
                        showReviewTabs = true,
                    )
                }

                CompactRoute.MainTabs -> {
                    // Layer 2: Inner Top-Level Tab Switcher (directional horizontal glide + crossfade)
                    AnimatedContent(
                        targetState = uiState.currentTab,
                        modifier = Modifier.fillMaxSize(),
                        transitionSpec = {
                            SkeinMotion.tabSwitchTransition(
                                direction = targetState.ordinal - initialState.ordinal,
                                reducedMotion = reducedMotion,
                            )
                        },
                        label = "compact-tab",
                    ) { tab ->
                        when (tab) {
                            MainTab.HOSTS -> HostsScreen(uiState = uiState, actions = actions)
                            MainTab.SESSIONS -> SessionsScreen(uiState = uiState, actions = actions)
                            MainTab.APPROVALS -> ApprovalsScreen(uiState = uiState, actions = actions)
                            MainTab.SETTINGS -> SettingsScreen(uiState = uiState, actions = actions)
                        }
                    }
                }
            }
        }

        // Zeron Floating Capsule Bottom Navigation Bar over soft gradient scrim
        AnimatedVisibility(
            visible = !inDetail,
            modifier = Modifier
                .align(Alignment.BottomCenter)
                .fillMaxWidth(),
            enter = slideInVertically(
                animationSpec = SkeinMotion.intOffsetSpatialSpec(reducedMotion),
                initialOffsetY = { it },
            ) + fadeIn(SkeinMotion.fastEffectsSpec(reducedMotion)),
            exit = slideOutVertically(
                animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
                targetOffsetY = { it },
            ) + fadeOut(SkeinMotion.fastEffectsSpec(reducedMotion)),
        ) {
            Box(modifier = Modifier.fillMaxWidth()) {
                ZeronBottomGradientScrim(
                    height = 84.dp,
                    color = colors.background,
                )
                ZeronFloatingNavBar(
                    items = listOf(
                        ZeronFloatingNavItem(
                            label = skeinString(SkeinStr.nav_hosts),
                            icon = Icons.Outlined.Dns,
                            selected = uiState.currentTab == MainTab.HOSTS,
                            onClick = { actions.onSelectTab(MainTab.HOSTS) },
                        ),
                        ZeronFloatingNavItem(
                            label = skeinString(SkeinStr.nav_sessions),
                            icon = Icons.Outlined.Forum,
                            selected = uiState.currentTab == MainTab.SESSIONS,
                            onClick = { actions.onSelectTab(MainTab.SESSIONS) },
                        ),
                        ZeronFloatingNavItem(
                            label = skeinString(SkeinStr.nav_approvals),
                            icon = Icons.Outlined.CheckCircle,
                            selected = uiState.currentTab == MainTab.APPROVALS,
                            badgeCount = uiState.approvals.size,
                            onClick = { actions.onSelectTab(MainTab.APPROVALS) },
                        ),
                        ZeronFloatingNavItem(
                            label = skeinString(SkeinStr.nav_settings),
                            icon = Icons.Outlined.Settings,
                            selected = uiState.currentTab == MainTab.SETTINGS,
                            onClick = { actions.onSelectTab(MainTab.SETTINGS) },
                        ),
                    ),
                    modifier = Modifier
                        .align(Alignment.BottomCenter)
                        .navigationBarsPadding(),
                )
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
    val reducedMotion = rememberReducedMotion()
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

    val expandedRoute = when {
        uiState.detailRoute is DetailRoute.QrPairing -> ExpandedRoute.PAIRING
        else -> when (uiState.currentTab) {
            MainTab.HOSTS -> ExpandedRoute.HOSTS
            MainTab.SESSIONS -> ExpandedRoute.SESSIONS
            MainTab.APPROVALS -> ExpandedRoute.APPROVALS
            MainTab.SETTINGS -> ExpandedRoute.SETTINGS
        }
    }

    var lastReviewSessionId by remember { mutableStateOf(activeSessionId) }
    if (activeSessionId != null) {
        lastReviewSessionId = activeSessionId
    }

    val railColors = NavigationRailItemDefaults.colors(
        selectedIconColor = colors.accent,
        selectedTextColor = colors.accent,
        indicatorColor = MaterialTheme.colorScheme.secondaryContainer,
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

            Column(
                modifier = Modifier.padding(bottom = 12.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                ZeronTonalCircleButton(
                    icon = Icons.Outlined.Search,
                    contentDescription = skeinString(SkeinStr.sidebar_picker_button),
                    onClick = actions.onOpenQuickPicker,
                    size = 44.dp,
                )

                if (canShowReviewPane) {
                    ZeronTonalCircleButton(
                        icon = Icons.AutoMirrored.Outlined.ViewSidebar,
                        contentDescription = skeinString(SkeinStr.thread_tab_diff),
                        onClick = onToggleReviewPanel,
                        size = 44.dp,
                        containerColor = if (reviewPanelOpen) {
                            MaterialTheme.colorScheme.secondaryContainer
                        } else {
                            MaterialTheme.colorScheme.surfaceContainerHigh
                        },
                        contentColor = if (reviewPanelOpen) colors.accent else colors.textMuted,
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

        AnimatedContent(
            targetState = expandedRoute,
            modifier = Modifier
                .weight(1f)
                .fillMaxHeight()
                .padding(framePad),
            transitionSpec = {
                when {
                    targetState == ExpandedRoute.PAIRING ->
                        SkeinMotion.screenPushTransition(forward = true, reducedMotion = reducedMotion)
                    initialState == ExpandedRoute.PAIRING ->
                        SkeinMotion.screenPushTransition(forward = false, reducedMotion = reducedMotion)
                    else ->
                        SkeinMotion.tabSwitchTransition(
                            direction = targetState.ordinal - initialState.ordinal,
                            reducedMotion = reducedMotion,
                        )
                }
            },
            label = "expanded-route",
        ) { route ->
            Row(modifier = Modifier.fillMaxSize()) {
                when (route) {
                    ExpandedRoute.PAIRING -> {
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

                    ExpandedRoute.SESSIONS -> {
                        // Column 1: Threads Triage List (292.dp)
                        ZeronPaneFrame(
                            insetCards = inset,
                            modifier = Modifier
                                .width(292.dp)
                                .fillMaxHeight(),
                        ) {
                            SessionsScreen(
                                uiState = uiState,
                                actions = actions,
                                selectedSessionId = activeSessionId,
                                compactPane = true,
                            )
                        }

                        if (inset) {
                            Spacer(modifier = Modifier.width(Space2))
                        } else {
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

                        // Column 3: Smooth Collapsible Right Review Panel (360.dp)
                        AnimatedVisibility(
                            visible = reviewPanelOpen && !isDraftMode && activeSessionId != null,
                            enter = expandHorizontally(
                                animationSpec = SkeinMotion.intSizeSpatialSpec(reducedMotion),
                                expandFrom = Alignment.End,
                            ) + fadeIn(SkeinMotion.fastEffectsSpec(reducedMotion)),
                            exit = shrinkHorizontally(
                                animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
                                shrinkTowards = Alignment.End,
                            ) + fadeOut(SkeinMotion.fastEffectsSpec(reducedMotion)),
                        ) {
                            val reviewSessionId = activeSessionId ?: lastReviewSessionId
                            if (reviewSessionId != null) {
                                Row(modifier = Modifier.fillMaxHeight()) {
                                    if (inset) {
                                        Spacer(modifier = Modifier.width(Space2))
                                    } else {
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
                                            sessionId = reviewSessionId,
                                            uiState = uiState,
                                            actions = actions,
                                            modifier = Modifier.fillMaxSize(),
                                        )
                                    }
                                }
                            }
                        }
                    }

                    ExpandedRoute.HOSTS -> {
                        ZeronPaneFrame(
                            insetCards = inset,
                            modifier = Modifier
                                .weight(1f)
                                .fillMaxHeight(),
                        ) {
                            HostsScreen(uiState = uiState, actions = actions)
                        }
                    }

                    ExpandedRoute.APPROVALS -> {
                        ZeronPaneFrame(
                            insetCards = inset,
                            modifier = Modifier
                                .weight(1f)
                                .fillMaxHeight(),
                        ) {
                            ApprovalsScreen(uiState = uiState, actions = actions)
                        }
                    }

                    ExpandedRoute.SETTINGS -> {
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
    Box(
        modifier = Modifier
            .fillMaxSize()
            .padding(Space4),
        contentAlignment = Alignment.Center,
    ) {
        ZeronEmptyState(
            icon = if (hasProjects) Icons.Outlined.Forum else Icons.Outlined.FolderOpen,
            title = skeinString(
                if (hasProjects) SkeinStr.sidebar_new_thread else SkeinStr.project_empty_landing_title,
            ),
            body = skeinString(
                if (hasProjects) SkeinStr.sessions_empty else SkeinStr.project_empty_landing_body,
            ),
            modifier = Modifier.widthIn(max = 420.dp),
            action = {
                Button(
                    onClick = if (hasProjects) onStartDraft else onOpenProject,
                    modifier = Modifier.defaultMinSize(minHeight = 48.dp),
                    shape = CircleShape,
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
            },
        )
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
