package io.github.xinghe98.skein.ui.screens

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Forum
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.NavigationBarItemDefaults
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.R
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.state.AppLanguage
import io.github.xinghe98.skein.state.DetailRoute
import io.github.xinghe98.skein.state.MainTab
import io.github.xinghe98.skein.state.SessionFilter
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider

@Composable
fun SkeinAppScaffold(
    uiState: SkeinUiState,
    onSelectTab: (MainTab) -> Unit,
    onOpenThread: (String) -> Unit,
    onOpenPairing: () -> Unit,
    onCloseDetail: () -> Unit,
    onConnectHost: (String) -> Unit,
    onDisconnectHost: (String) -> Unit,
    onRemoveHost: (String) -> Unit,
    onPairingInputChanged: (String) -> Unit,
    onQrScanned: (String) -> Unit,
    onClearPairing: () -> Unit,
    onSubmitPairing: () -> Unit,
    onSelectSessionFilter: (SessionFilter) -> Unit,
    onSendOrSteer: (String, String) -> Unit,
    onCancelTurn: (String) -> Unit,
    onRetryOptimistic: (String) -> Unit,
    onDismissOptimistic: (String) -> Unit,
    onRespondApproval: (io.github.xinghe98.skein.protocol.ApprovalRequest, String) -> Unit,
    onSelectLanguage: (AppLanguage) -> Unit,
    onSelectTheme: (SkeinThemeId) -> Unit,
    onToggleDemoMode: (Boolean) -> Unit,
    onTriggerDemoSecurityAlert: () -> Unit,
    onToggleDemoSyncLockout: (Boolean) -> Unit,
    onSecurityRepin: () -> Unit,
    onSecurityDisconnect: () -> Unit,
    onDismissBanner: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val context = LocalContext.current
    val hostNames = uiState.hosts.associate { it.host.id to it.host.name }

    BackHandler(enabled = uiState.detailRoute != null && uiState.securityAlert == null) {
        onCloseDetail()
    }

    val syncingHost = uiState.syncingHosts.firstOrNull()
    val syncProgress: Float? = syncingHost?.takeIf { it.syncTargetSeq > 0L }?.let {
        (it.syncLocalSeq.toFloat() / it.syncTargetSeq.toFloat()).coerceIn(0f, 1f)
    }

    Scaffold(
        modifier = modifier.fillMaxSize(),
        containerColor = colors.background,
        contentWindowInsets = WindowInsets(0, 0, 0, 0),
        bottomBar = {
            if (uiState.detailRoute == null) {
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
                            onClick = { onSelectTab(MainTab.HOSTS) },
                            icon = { Icon(Icons.Outlined.Dns, contentDescription = null) },
                            label = {
                                Text(
                                    text = stringResource(R.string.nav_hosts),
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
                            onClick = { onSelectTab(MainTab.SESSIONS) },
                            icon = { Icon(Icons.Outlined.Forum, contentDescription = null) },
                            label = {
                                Text(
                                    text = stringResource(R.string.nav_sessions),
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
                            onClick = { onSelectTab(MainTab.APPROVALS) },
                            icon = {
                                BadgedBox(
                                    badge = {
                                        if (uiState.approvals.isNotEmpty()) {
                                            Badge(
                                                containerColor = colors.badgeWarning,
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
                                    text = stringResource(R.string.nav_approvals),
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
                            onClick = { onSelectTab(MainTab.SETTINGS) },
                            icon = { Icon(Icons.Outlined.Settings, contentDescription = null) },
                            label = {
                                Text(
                                    text = stringResource(R.string.nav_settings),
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
                        onBack = onCloseDetail,
                        onInputChanged = onPairingInputChanged,
                        onQrScanned = onQrScanned,
                        onClear = onClearPairing,
                        onSubmitPair = onSubmitPairing,
                    )
                }

                is DetailRoute.ThreadTimeline -> {
                    val session = uiState.sessions.firstOrNull { it.id == detail.sessionId }
                    val timeline = uiState.timelines[detail.sessionId]
                    val pending = uiState.approvals.filter { it.sessionId == detail.sessionId }
                    ThreadTimelineScreen(
                        session = session,
                        timeline = timeline,
                        pendingApprovals = pending,
                        isHostSyncing = uiState.isHostSyncingForSession(detail.sessionId),
                        syncProgressLabel = uiState.syncProgressLabelArg,
                        syncProgress = syncProgress,
                        hostLabel = session?.let { hostNames[it.hostId] ?: it.hostId }.orEmpty(),
                        onBack = onCloseDetail,
                        onSendOrSteer = { text -> onSendOrSteer(detail.sessionId, text) },
                        onCancelTurn = { onCancelTurn(detail.sessionId) },
                        onRetryOptimistic = onRetryOptimistic,
                        onDismissOptimistic = onDismissOptimistic,
                        onRespondApproval = onRespondApproval,
                    )
                }

                null -> {
                    when (uiState.currentTab) {
                        MainTab.HOSTS -> HostsScreen(
                            hosts = uiState.hosts,
                            onOpenPairing = onOpenPairing,
                            onConnectHost = onConnectHost,
                            onDisconnectHost = onDisconnectHost,
                            onRemoveHost = onRemoveHost,
                            onEnableDemoPreview = { onToggleDemoMode(true) },
                        )

                        MainTab.SESSIONS -> SessionsScreen(
                            sessions = uiState.filteredSessions,
                            digests = uiState.digests,
                            hosts = uiState.hosts,
                            activeFilter = uiState.sessionFilter,
                            onSelectFilter = onSelectSessionFilter,
                            onOpenSession = onOpenThread,
                        )

                        MainTab.APPROVALS -> ApprovalsScreen(
                            approvals = uiState.approvals,
                            sessions = uiState.sessions,
                            isAnyHostSyncing = uiState.isAnyHostSyncing,
                            syncProgressLabel = uiState.syncProgressLabelArg,
                            syncProgress = syncProgress,
                            onRespond = onRespondApproval,
                        )

                        MainTab.SETTINGS -> SettingsScreen(
                            language = uiState.language,
                            theme = uiState.theme,
                            demoMode = uiState.demoMode,
                            isAnyHostSyncing = uiState.isAnyHostSyncing,
                            schemaVersion = uiState.schemaVersion,
                            onSelectLanguage = onSelectLanguage,
                            onSelectTheme = onSelectTheme,
                            onToggleDemoMode = onToggleDemoMode,
                            onTriggerDemoSecurityAlert = onTriggerDemoSecurityAlert,
                            onToggleDemoSyncLockout = onToggleDemoSyncLockout,
                        )
                    }
                }
            }

            uiState.bannerMessage?.let { msgSpec ->
                Surface(
                    modifier = Modifier
                        .align(Alignment.TopCenter)
                        .fillMaxWidth()
                        .statusBarsPadding()
                        .padding(top = 64.dp, start = 12.dp, end = 12.dp),
                    shape = RoundedCornerShape(10.dp),
                    color = lerp(colors.surface, colors.badgeDeletion, 0.14f),
                    border = BorderStroke(1.dp, colors.badgeDeletion),
                    shadowElevation = 4.dp,
                ) {
                    Row(
                        modifier = Modifier.padding(start = 12.dp, end = 4.dp, top = 6.dp, bottom = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            text = msgSpec.resolve(context),
                            color = colors.text,
                            style = MaterialTheme.typography.bodySmall,
                            modifier = Modifier.weight(1f),
                        )
                        IconButton(onClick = onDismissBanner) {
                            Icon(
                                imageVector = Icons.Outlined.Close,
                                contentDescription = stringResource(R.string.common_dismiss),
                                tint = colors.textMuted,
                            )
                        }
                    }
                }
            }
        }
    }

    uiState.securityAlert?.let { alert ->
        SecurityBlockingDialog(
            alert = alert,
            onRepinPairing = onSecurityRepin,
            onDisconnectClose = onSecurityDisconnect,
        )
    }
}

@Preview(showBackground = true)
@Composable
private fun SkeinAppScaffoldPreview() {
    val state = androidx.compose.runtime.remember { DemoPreviewBridgeClient().state }.collectAsState().value
    val snap = state.snapshot
    SkeinThemeProvider(themeId = SkeinThemeId.T3_DARK) {
        SkeinAppScaffold(
            uiState = SkeinUiState(
                currentTab = MainTab.HOSTS,
                hosts = snap.hosts,
                projects = snap.projects,
                sessions = snap.sessions.values.toList(),
                timelines = snap.timelines,
                digests = state.digests,
                approvals = snap.allApprovals(),
                demoMode = true,
            ),
            onSelectTab = {},
            onOpenThread = {},
            onOpenPairing = {},
            onCloseDetail = {},
            onConnectHost = {},
            onDisconnectHost = {},
            onRemoveHost = {},
            onPairingInputChanged = {},
            onQrScanned = {},
            onClearPairing = {},
            onSubmitPairing = {},
            onSelectSessionFilter = {},
            onSendOrSteer = { _, _ -> },
            onCancelTurn = {},
            onRetryOptimistic = {},
            onDismissOptimistic = {},
            onRespondApproval = { _, _ -> },
            onSelectLanguage = {},
            onSelectTheme = {},
            onToggleDemoMode = {},
            onTriggerDemoSecurityAlert = {},
            onToggleDemoSyncLockout = {},
            onSecurityRepin = {},
            onSecurityDisconnect = {},
            onDismissBanner = {},
        )
    }
}
