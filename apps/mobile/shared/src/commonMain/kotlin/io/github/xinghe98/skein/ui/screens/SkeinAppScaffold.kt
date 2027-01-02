package io.github.xinghe98.skein.ui.screens

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.expandHorizontally
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkHorizontally
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ViewSidebar
import androidx.compose.material.icons.outlined.Archive
import androidx.compose.material.icons.outlined.BarChart
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.FolderOpen
import androidx.compose.material.icons.outlined.Forum
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.SystemUpdate
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationRail
import androidx.compose.material3.NavigationRailItem
import androidx.compose.material3.NavigationRailItemDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import dev.chrisbanes.haze.hazeSource
import dev.chrisbanes.haze.rememberHazeState
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.resolve
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.PlatformBackHandler
import io.github.xinghe98.skein.platform.PlatformBuildInfo
import io.github.xinghe98.skein.platform.platformInteractiveSwipeBackEnabled
import io.github.xinghe98.skein.platform.platformBackdropBlurSupported
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.state.AppUpdateUiState
import io.github.xinghe98.skein.state.DetailRoute
import io.github.xinghe98.skein.state.MainTab
import io.github.xinghe98.skein.state.SettingsCategory
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.ApprovalPeekSheet
import io.github.xinghe98.skein.ui.components.IosSwipeBackDefaults
import io.github.xinghe98.skein.ui.components.IosSwipeBackDismissBox
import io.github.xinghe98.skein.ui.components.LocalNativeBottomTabBarHost
import io.github.xinghe98.skein.ui.components.LocalSkeinBottomNavBarFootprint
import io.github.xinghe98.skein.ui.components.LocalSkeinFloatingChromeBottomPadding
import io.github.xinghe98.skein.ui.components.LocalSkeinWindowHeightDp
import io.github.xinghe98.skein.ui.components.NativeBottomTabBarState
import io.github.xinghe98.skein.ui.components.SkeinBottomNavBarFootprint
import io.github.xinghe98.skein.ui.components.SkeinCompactSurface
import io.github.xinghe98.skein.ui.components.SkeinEmptyState
import io.github.xinghe98.skein.ui.components.SkeinFloatingChromeBottomPadding
import io.github.xinghe98.skein.ui.components.SkeinFloatingNavBar
import io.github.xinghe98.skein.ui.components.SkeinFloatingNavItem
import io.github.xinghe98.skein.ui.components.SkeinMascot
import io.github.xinghe98.skein.ui.components.SkeinNavIconKind
import io.github.xinghe98.skein.ui.components.SkeinNavTabGlyph
import io.github.xinghe98.skein.ui.components.SkeinToastHost
import io.github.xinghe98.skein.ui.components.SkeinTonalCircleButton
import io.github.xinghe98.skein.ui.components.computeFloatingChromeBottomPadding
import io.github.xinghe98.skein.ui.components.computeSwipeBackProgressVelocity
import io.github.xinghe98.skein.ui.components.iosEdgeSwipeBack
import io.github.xinghe98.skein.ui.components.shouldShowNativeBottomTabBar
import io.github.xinghe98.skein.ui.components.skeinDisabledGrayscale
import io.github.xinghe98.skein.ui.components.skeinNavTabStyle
import io.github.xinghe98.skein.ui.components.shouldEnableNavBackdropBlur
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.screens.pty.RemotePtySheet
import io.github.xinghe98.skein.ui.screens.review.ReviewPanelContainer
import io.github.xinghe98.skein.ui.theme.RadiusCard
import io.github.xinghe98.skein.ui.theme.LocalSkeinAnimationsActive
import io.github.xinghe98.skein.ui.theme.LocalSkeinPaneCanvas
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.Space4
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import io.github.xinghe98.skein.protocol.PtyOutputEvent
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.emptyFlow
import kotlinx.coroutines.launch
import org.jetbrains.compose.ui.tooling.preview.Preview

private val ExpandedLayoutBreakpoint = 840.dp

internal sealed interface CompactRoute {
    data object MainTabs : CompactRoute
    data object QrPairing : CompactRoute
    data object Approvals : CompactRoute
    data object ArchivedSessions : CompactRoute
    data class SettingsDetail(val category: SettingsCategory) : CompactRoute
    data class Thread(val sessionId: String?) : CompactRoute
}

/**
 * Predicts the exact previous [CompactRoute] that [SkeinUiActions.onCloseDetail] will land on,
 * mirroring `SkeinAppViewModel.closeDetail()` so interactive iOS swipe-back always reveals the
 * real underlying page (including Level-2 routes such as `QrPairing -> SettingsDetail(HOSTS)`
 * and ephemeral subagent `Thread(childId) -> Thread(parentId)`).
 */
internal fun resolveCompactBackTargetRoute(
    currentRoute: CompactRoute,
    uiState: SkeinUiState,
): CompactRoute? = when (currentRoute) {
    CompactRoute.MainTabs -> null
    CompactRoute.QrPairing ->
        uiState.returnSettingsCategoryAfterPairing?.let { CompactRoute.SettingsDetail(it) }
            ?: CompactRoute.MainTabs
    is CompactRoute.Thread -> {
        val sid = currentRoute.sessionId
        if (sid != null) {
            val closedSession = uiState.sessions.firstOrNull { it.id == sid }
            val parentId = closedSession?.parentSessionId?.trim().orEmpty()
            if (closedSession != null &&
                closedSession.ephemeral &&
                parentId.isNotEmpty() &&
                uiState.sessions.any { it.id == parentId }
            ) {
                CompactRoute.Thread(parentId)
            } else {
                CompactRoute.MainTabs
            }
        } else {
            CompactRoute.MainTabs
        }
    }
    CompactRoute.Approvals,
    CompactRoute.ArchivedSessions,
    is CompactRoute.SettingsDetail,
    -> CompactRoute.MainTabs
}

private enum class ExpandedRoute {
    PAIRING,
    APPROVALS,
    ARCHIVED,
    SESSIONS,
    HOSTS,
    USAGE,
    SETTINGS,
}

@Composable
fun SkeinAppScaffold(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    modifier: Modifier = Modifier,
    ptyOutputEvents: Flow<PtyOutputEvent> = emptyFlow(),
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    var reviewPanelOpen by rememberSaveable { mutableStateOf(true) }

    val lifecycleOwner = LocalLifecycleOwner.current
    var isAppLifecycleStarted by remember(lifecycleOwner) {
        mutableStateOf(lifecycleOwner.lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED))
    }
    DisposableEffect(lifecycleOwner) {
        val lifecycle = lifecycleOwner.lifecycle
        isAppLifecycleStarted = lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)
        val observer = LifecycleEventObserver { _, _ ->
            isAppLifecycleStarted = lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)
        }
        lifecycle.addObserver(observer)
        onDispose {
            lifecycle.removeObserver(observer)
        }
    }

    val onCloseWorkspace: () -> Unit = {
        actions.onCloseDetail()
    }

    val showUpdateBanner = uiState.appUpdate.shouldShowBanner &&
        uiState.securityAlert == null
    val lastUpdateRef = remember { arrayOf(uiState.appUpdate) }
    if (showUpdateBanner) {
        lastUpdateRef[0] = uiState.appUpdate
    }
    val bannerUpdateState = lastUpdateRef[0]

    val activeNativeTabBarHost = LocalNativeBottomTabBarHost.current?.takeIf { it.isActive }
    val useNativeBottomTabBar = activeNativeTabBarHost != null
    val effectiveBottomNavFootprint = activeNativeTabBarHost?.footprintAboveSafeAreaDp
        ?: SkeinBottomNavBarFootprint
    val effectiveFloatingChromeBottomPadding = if (useNativeBottomTabBar) {
        computeFloatingChromeBottomPadding(effectiveBottomNavFootprint)
    } else {
        SkeinFloatingChromeBottomPadding
    }
    var compactNativeTabSettled by remember {
        mutableStateOf(uiState.detailRoute == null && uiState.draftSession == null)
    }

    CompositionLocalProvider(LocalSkeinAnimationsActive provides isAppLifecycleStarted) {
    // Root canvas is always the pure page background; only ExpandedSkeinShell paints the grey
    // inset frame behind its white pane cards (desktop sidebar/canvas hierarchy).
    BoxWithConstraints(
        modifier = modifier
            .fillMaxSize()
            .background(colors.background),
    ) {
        val isExpandedLayout = maxWidth >= ExpandedLayoutBreakpoint

        if (activeNativeTabBarHost != null) {
            LaunchedEffect(isExpandedLayout) {
                if (isExpandedLayout) {
                    compactNativeTabSettled = uiState.detailRoute == null && uiState.draftSession == null
                }
            }
            val latestOnSelectTab by rememberUpdatedState(actions.onSelectTab)
            DisposableEffect(activeNativeTabBarHost) {
                activeNativeTabBarHost.bindTabSelected { tab ->
                    latestOnSelectTab(tab)
                }
                onDispose {
                    activeNativeTabBarHost.unbind()
                }
            }
            val navStyle = remember(colors) { skeinNavTabStyle(colors) }
            val nativeTabVisible = shouldShowNativeBottomTabBar(
                isExpandedLayout = isExpandedLayout,
                inDetail = uiState.detailRoute != null || uiState.draftSession != null,
                hasMountedDetailRoute = !compactNativeTabSettled,
                detailTransitionActive = false,
                interactivePopDragging = false,
                quickPickerOpen = uiState.quickPickerOpen,
                hasSecurityAlert = uiState.securityAlert != null,
            )
            val nativeTabBarState = NativeBottomTabBarState(
                visible = nativeTabVisible,
                selectedTab = uiState.currentTab,
                sessionsTitle = skeinString(SkeinStr.nav_sessions),
                hostsTitle = skeinString(SkeinStr.nav_hosts),
                usageTitle = skeinString(SkeinStr.nav_usage),
                settingsTitle = skeinString(SkeinStr.nav_settings),
                sessionsBadgeCount = uiState.approvals.size,
                isDark = colors.isDark,
                focusedInkArgb = navStyle.focusedInk.toArgb().toLong() and 0xFFFFFFFFL,
                badgeColorArgb = tokens.statusApproval.toArgb().toLong() and 0xFFFFFFFFL,
                reducedMotion = reducedMotion,
            )
            LaunchedEffect(activeNativeTabBarHost, nativeTabBarState) {
                activeNativeTabBarHost.sync(nativeTabBarState)
            }
        }

        val hasBackTarget = uiState.securityAlert == null && (
            uiState.activePty != null ||
                uiState.peekSheetOpen ||
                uiState.newSessionProjectPickerOpen ||
                uiState.quickPickerOpen ||
                uiState.activePairInvite != null ||
                (uiState.detailRoute != null && !(isExpandedLayout && uiState.detailRoute is DetailRoute.SettingsCategoryDetail)) ||
                uiState.draftSession != null
            )

        PlatformBackHandler(enabled = hasBackTarget) {
            when {
                uiState.activePty != null -> actions.onClosePty()
                uiState.peekSheetOpen -> actions.onCloseApprovalPeek()
                uiState.newSessionProjectPickerOpen -> actions.onCloseNewSessionProjectPicker()
                uiState.quickPickerOpen -> actions.onCloseQuickPicker()
                uiState.activePairInvite != null -> actions.onDismissPairInvite()
                else -> onCloseWorkspace()
            }
        }

        CompositionLocalProvider(
            LocalSkeinWindowHeightDp provides maxHeight.value,
            LocalSkeinBottomNavBarFootprint provides effectiveBottomNavFootprint,
            LocalSkeinFloatingChromeBottomPadding provides effectiveFloatingChromeBottomPadding,
        ) {
            if (isExpandedLayout) {
                ExpandedSkeinShell(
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
                    useNativeBottomTabBar = useNativeBottomTabBar,
                    onNativeTabSettledChanged = { compactNativeTabSettled = it },
                )
            }

            // Real-Time App Self-Update Banner (top-center, yields z-order to security dialog)
            AnimatedVisibility(
                visible = showUpdateBanner,
                modifier = Modifier
                    .align(Alignment.TopCenter)
                    .widthIn(max = 460.dp)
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
                AppUpdateFloatingBanner(
                    updateState = bannerUpdateState,
                    actions = actions,
                )
            }

            // Global Zeron-aligned Toast Stack (bottom-end on tablet, bottom-center above chrome on phone)
            val toastBottomInset = when {
                isExpandedLayout -> Space4
                uiState.detailRoute == null && uiState.draftSession == null -> effectiveBottomNavFootprint + 18.dp
                uiState.detailRoute is DetailRoute.ThreadTimeline || uiState.draftSession != null -> 92.dp
                else -> Space4
            }
            if (uiState.securityAlert == null) {
                SkeinToastHost(
                    toasts = uiState.toasts,
                    isExpandedLayout = isExpandedLayout,
                    bottomInset = toastBottomInset,
                    onDismiss = actions.onDismissToast,
                    modifier = Modifier.align(
                        if (isExpandedLayout) Alignment.BottomEnd else Alignment.BottomCenter,
                    ),
                )
            }

            // Global Quick Picker Search Overlay (smooth scale + fade transition; iOS edge swipe-back)
            var quickPickerDismissedBySwipe by remember { mutableStateOf(false) }
            LaunchedEffect(uiState.quickPickerOpen) {
                if (uiState.quickPickerOpen) {
                    quickPickerDismissedBySwipe = false
                }
            }
            AnimatedVisibility(
                visible = uiState.quickPickerOpen,
                modifier = Modifier.fillMaxSize(),
                enter = SkeinMotion.modalOverlayEnter(reducedMotion),
                exit = if (quickPickerDismissedBySwipe) {
                    ExitTransition.None
                } else {
                    SkeinMotion.modalOverlayExit(reducedMotion)
                },
            ) {
                IosSwipeBackDismissBox(
                    enabled = platformInteractiveSwipeBackEnabled && uiState.securityAlert == null,
                    gestureKey = uiState.quickPickerOpen,
                    modifier = Modifier.fillMaxSize(),
                    onInteractiveDismissStart = { quickPickerDismissedBySwipe = true },
                    onBack = actions.onCloseQuickPicker,
                ) {
                    QuickPickerModal(
                        uiState = uiState,
                        actions = actions,
                    )
                }
            }
        }
    }

    if (uiState.newSessionProjectPickerOpen) {
        val activeProjectId = remember(
            uiState.detailRoute,
            uiState.sessions,
            uiState.archivedSessions,
            uiState.draftSession,
        ) {
            val activeThreadId = (uiState.detailRoute as? DetailRoute.ThreadTimeline)?.sessionId
            val threadProjectId = activeThreadId?.let { uiState.findSession(it)?.projectId }
            threadProjectId?.ifBlank { null } ?: uiState.draftSession?.projectId?.ifBlank { null }
        }
        NewSessionProjectSheet(
            uiState = uiState,
            actions = actions,
            activeProjectId = activeProjectId,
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
            ptyOutputEvents = ptyOutputEvents,
        )
    }

    if (uiState.peekSheetOpen && uiState.peekApprovalQueue.isNotEmpty() && uiState.securityAlert == null) {
        ApprovalPeekSheet(
            uiState = uiState,
            actions = actions,
            onDismiss = actions.onCloseApprovalPeek,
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
}

@Composable
private fun CompactDetailRouteContent(
    route: CompactRoute,
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    onBack: () -> Unit,
) {
    when (route) {
        CompactRoute.QrPairing -> {
            PairingScreen(
                draft = uiState.pairingDraft,
                onBack = onBack,
                onInputChanged = actions.onPairingInputChanged,
                onQrScanned = actions.onQrScanned,
                onClear = actions.onClearPairing,
                onSubmitPair = actions.onSubmitPairing,
            )
        }

        CompactRoute.Approvals -> {
            ApprovalsScreen(
                uiState = uiState,
                actions = actions,
                onBack = onBack,
            )
        }

        CompactRoute.ArchivedSessions -> {
            ArchivedSessionsScreen(
                uiState = uiState,
                actions = actions,
                onBack = onBack,
            )
        }

        is CompactRoute.SettingsDetail -> {
            SettingsCategoryScreen(
                category = route.category,
                uiState = uiState,
                actions = actions,
                onBack = onBack,
            )
        }

        is CompactRoute.Thread -> {
            ThreadWorkspaceScreen(
                sessionId = route.sessionId,
                uiState = uiState,
                actions = actions,
                onBack = onBack,
                showBackButton = true,
                showReviewTabs = true,
            )
        }

        CompactRoute.MainTabs -> Unit
    }
}

@Composable
private fun CompactPhoneShell(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    onCloseWorkspace: () -> Unit,
    useNativeBottomTabBar: Boolean = false,
    onNativeTabSettledChanged: (Boolean) -> Unit = {},
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val layoutDirection = LocalLayoutDirection.current
    val dirSign = if (layoutDirection == LayoutDirection.Rtl) -1f else 1f
    val coroutineScope = rememberCoroutineScope()

    val currentRoute: CompactRoute = when (val detail = uiState.detailRoute) {
        is DetailRoute.QrPairing -> CompactRoute.QrPairing
        is DetailRoute.Approvals -> CompactRoute.Approvals
        is DetailRoute.ArchivedSessions -> CompactRoute.ArchivedSessions
        is DetailRoute.SettingsCategoryDetail -> CompactRoute.SettingsDetail(detail.category)
        is DetailRoute.ThreadTimeline -> CompactRoute.Thread(detail.sessionId)
        null -> if (uiState.draftSession != null) CompactRoute.Thread(null) else CompactRoute.MainTabs
    }
    val inDetail = currentRoute !is CompactRoute.MainTabs

    val latestUiState by rememberUpdatedState(uiState)
    val latestCurrentRoute by rememberUpdatedState(currentRoute)
    val latestInDetail by rememberUpdatedState(inDetail)
    val latestReducedMotion by rememberUpdatedState(reducedMotion)
    val latestOnCloseWorkspace by rememberUpdatedState(onCloseWorkspace)

    // Single source of truth for Layer 0 (MainTabs / Level-1 underlay) <-> Layer 1 (Detail) progress:
    // 0f = settled on previous layer, 1f = detail screen fully pushed.
    val detailProgress = remember { Animatable(if (inDetail) 1f else 0f) }
    var isInteractivePopDragging by remember { mutableStateOf(false) }
    var isInteractivePopCommitting by remember { mutableStateOf(false) }
    var interactiveUnderlayRoute by remember { mutableStateOf<CompactRoute?>(null) }
    var suppressDetailTransitionTarget by remember { mutableStateOf<CompactRoute?>(null) }
    var interactivePopSettleJob by remember { mutableStateOf<Job?>(null) }
    var shellWidthPx by remember { mutableFloatStateOf(0f) }

    var activeDetailRoute by remember { mutableStateOf<CompactRoute?>(if (inDetail) currentRoute else null) }
    if (inDetail && activeDetailRoute != currentRoute && !isInteractivePopCommitting) {
        activeDetailRoute = currentRoute
    }
    if (suppressDetailTransitionTarget != null && currentRoute != suppressDetailTransitionTarget) {
        suppressDetailTransitionTarget = null
    }

    // Abort an active interactive drag cleanly if the route changes externally (e.g. remote session
    // deletion or deep link navigation) so detailProgress never wedges.
    LaunchedEffect(currentRoute) {
        if (isInteractivePopDragging && !isInteractivePopCommitting) {
            interactivePopSettleJob?.cancel()
            interactivePopSettleJob = null
            interactiveUnderlayRoute = null
            isInteractivePopDragging = false
        }
    }

    DisposableEffect(Unit) {
        onDispose {
            interactivePopSettleJob?.cancel()
            interactivePopSettleJob = null
        }
    }

    LaunchedEffect(inDetail, reducedMotion, isInteractivePopDragging) {
        if (isInteractivePopDragging) return@LaunchedEffect
        if (inDetail) {
            if (reducedMotion) {
                detailProgress.snapTo(1f)
            } else {
                if (detailProgress.value <= 0.001f) {
                    // Warm Layer 1 offscreen for one clean frame so cold composition + Skia glyph
                    // rasterization never eat into frame 1 of the spring push glide.
                    withFrameNanos {}
                }
                detailProgress.animateTo(
                    targetValue = 1f,
                    animationSpec = SkeinMotion.navStackPushFloatSpring(false),
                )
            }
        } else {
            if (reducedMotion) {
                detailProgress.snapTo(0f)
                activeDetailRoute = null
            } else {
                if (detailProgress.value > 0.001f) {
                    detailProgress.animateTo(
                        targetValue = 0f,
                        animationSpec = SkeinMotion.navStackPopFloatSpring(false),
                    )
                } else {
                    detailProgress.snapTo(0f)
                }
                activeDetailRoute = null
            }
        }
    }

    // Discrete milestone states derived outside composition hot paths so 120fps GPU layer
    // translation never triggers per-frame recomposition of CompactPhoneShell or either page.
    val isDetailTransitionActive by remember {
        derivedStateOf {
            val p = detailProgress.value
            p > 0.001f && p < 0.999f
        }
    }
    val isDetailFullyOpen by remember {
        derivedStateOf { detailProgress.value >= 0.999f }
    }
    val navBlurGate = remember { NavBlurGate() }
    val onScrollInProgressForTab: (MainTab, Boolean) -> Unit = remember(navBlurGate) {
        { tab, scrolling ->
            val current = navBlurGate.scrollingTabs
            if (scrolling && tab !in current) {
                navBlurGate.scrollingTabs = current + tab
            } else if (!scrolling && tab in current) {
                navBlurGate.scrollingTabs = current - tab
            }
        }
    }
    val onHostsScrollChanged = remember { { scrolling: Boolean -> onScrollInProgressForTab(MainTab.HOSTS, scrolling) } }
    val onSessionsScrollChanged = remember { { scrolling: Boolean -> onScrollInProgressForTab(MainTab.SESSIONS, scrolling) } }
    val onUsageScrollChanged = remember { { scrolling: Boolean -> onScrollInProgressForTab(MainTab.USAGE, scrolling) } }
    val onSettingsScrollChanged = remember { { scrolling: Boolean -> onScrollInProgressForTab(MainTab.SETTINGS, scrolling) } }
    val compactSettledForNativeTab = !inDetail &&
        activeDetailRoute == null &&
        !isDetailTransitionActive &&
        !isInteractivePopDragging
    val latestOnNativeTabSettledChanged by rememberUpdatedState(onNativeTabSettledChanged)
    LaunchedEffect(useNativeBottomTabBar, compactSettledForNativeTab) {
        if (useNativeBottomTabBar) {
            latestOnNativeTabSettledChanged(compactSettledForNativeTab)
        }
    }

    val structuralBlurBlocked = useNativeBottomTabBar ||
        inDetail ||
        isDetailTransitionActive ||
        isInteractivePopDragging ||
        !platformBackdropBlurSupported
    LaunchedEffect(structuralBlurBlocked) {
        if (structuralBlurBlocked) {
            navBlurGate.blurEnabled = false
            return@LaunchedEffect
        }
        snapshotFlow { navBlurGate.scrollingTabs.isNotEmpty() }
            .collectLatest { scrolling ->
                if (scrolling) {
                    navBlurGate.blurEnabled = false
                } else {
                    delay(200)
                    navBlurGate.blurEnabled = true
                }
            }
    }
    val navBackdropState = rememberHazeState()

    // Keep Layer 0 (MainTabs) mounted and warm across push/pop so popping back never triggers
    // cold recomposition of SessionsScreen/LazyColumn, while freezing non-structural updates
    // during transition and full occlusion so background streaming never recomposes hidden tabs.
    // Stored in a plain ref holder (not mutableStateOf) to avoid backwards snapshot writes
    // during composition.
    val frozenMainTabsRef = remember { arrayOf(uiState) }
    val freezeMainTabs = inDetail || isDetailTransitionActive || isInteractivePopDragging
    if (!freezeMainTabs ||
        uiState.currentTab != frozenMainTabsRef[0].currentTab ||
        uiState.theme != frozenMainTabsRef[0].theme ||
        uiState.language != frozenMainTabsRef[0].language
    ) {
        frozenMainTabsRef[0] = uiState
    }
    val mainTabsUiState = if (freezeMainTabs) frozenMainTabsRef[0] else uiState
    val dropScrimColor = tokens.dropScrim

    val canInteractiveSwipeBack = platformInteractiveSwipeBackEnabled &&
        inDetail &&
        !isInteractivePopCommitting &&
        uiState.securityAlert == null &&
        !uiState.quickPickerOpen &&
        uiState.activePty == null &&
        !uiState.peekSheetOpen &&
        !uiState.newSessionProjectPickerOpen &&
        !uiState.projectOpenModalVisible

    val swipeBackModifier = Modifier.iosEdgeSwipeBack(
        enabled = canInteractiveSwipeBack,
        gestureKey = currentRoute,
        onDragStart = {
            interactivePopSettleJob?.cancel()
            interactivePopSettleJob = null
            focusManager.clearFocus(force = true)
            keyboardController?.hide()
            val predictedBack = resolveCompactBackTargetRoute(
                currentRoute = latestCurrentRoute,
                uiState = latestUiState,
            )
            interactiveUnderlayRoute = predictedBack?.takeUnless { it is CompactRoute.MainTabs }
            isInteractivePopDragging = true
        },
        onDragFraction = { fraction ->
            val target = (1f - fraction).coerceIn(0f, 1f)
            coroutineScope.launch(start = CoroutineStart.UNDISPATCHED) {
                detailProgress.snapTo(target)
            }
        },
        onDragEnd = { commit, directedVel, containerWidthPx ->
            val draggedRoute = latestCurrentRoute
            val underlay = interactiveUnderlayRoute
            val widthPx = if (containerWidthPx > 0f) containerWidthPx else shellWidthPx
            val progressVel = computeSwipeBackProgressVelocity(directedVel, widthPx)
            interactivePopSettleJob?.cancel()
            interactivePopSettleJob = coroutineScope.launch {
                if (commit) {
                    isInteractivePopCommitting = true
                    try {
                        detailProgress.animateTo(
                            targetValue = 0f,
                            animationSpec = SkeinMotion.navStackPopFloatSpring(latestReducedMotion),
                            initialVelocity = progressVel,
                        )
                        if (latestCurrentRoute == draggedRoute) {
                            if (underlay != null) {
                                // Level-2 -> Level-1 interactive pop: underlay is already resting
                                // at 0px with full brightness, so promote it directly into Layer 1
                                // without replaying a redundant push/pop animation.
                                suppressDetailTransitionTarget = underlay
                                activeDetailRoute = underlay
                                detailProgress.snapTo(1f)
                                interactiveUnderlayRoute = null
                                latestOnCloseWorkspace()
                            } else {
                                activeDetailRoute = null
                                latestOnCloseWorkspace()
                            }
                        }
                    } finally {
                        isInteractivePopCommitting = false
                        interactiveUnderlayRoute = null
                        isInteractivePopDragging = false
                    }
                } else {
                    try {
                        detailProgress.animateTo(
                            targetValue = 1f,
                            animationSpec = SkeinMotion.navStackPushFloatSpring(latestReducedMotion),
                            initialVelocity = progressVel,
                        )
                    } finally {
                        interactiveUnderlayRoute = null
                        isInteractivePopDragging = false
                    }
                }
            }
        },
        onDragCancel = {
            if (!isInteractivePopCommitting) {
                interactivePopSettleJob?.cancel()
                interactivePopSettleJob = coroutineScope.launch {
                    try {
                        val target = if (latestInDetail) 1f else 0f
                        detailProgress.animateTo(
                            targetValue = target,
                            animationSpec = SkeinMotion.navStackPushFloatSpring(latestReducedMotion),
                        )
                    } finally {
                        interactiveUnderlayRoute = null
                        isInteractivePopDragging = false
                    }
                }
            }
        },
    )

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(colors.background)
            .onSizeChanged { shellWidthPx = it.width.toFloat() }
            .then(swipeBackModifier),
    ) {
        val hasDetailUnderlay = interactiveUnderlayRoute != null
        val isParentAnimationsActive = LocalSkeinAnimationsActive.current
        val detailAnimationsActive = isParentAnimationsActive &&
            uiState.activePty == null &&
            !uiState.peekSheetOpen
        val isLayer0AnimationsActive = isParentAnimationsActive && !(inDetail && isDetailFullyOpen)

        // Layer 0 (Base Stack): Always-warm MainTabs + floating frosted nav pill.
        // Moves as one GPU-translated parallax layer underneath Layer 1 during push/pop,
        // skips drawing completely once fully occluded or superseded by a Level-1 detail underlay,
        // and scopes hazeSource strictly to MainTabs.
        Box(
            modifier = Modifier
                .fillMaxSize()
                .graphicsLayer {
                    val p = detailProgress.value
                    translationX = if (!hasDetailUnderlay && p > 0.001f) {
                        -size.width * IosSwipeBackDefaults.UnderlayParallaxFraction * p * dirSign
                    } else {
                        0f
                    }
                }
                .drawWithContent {
                    val p = detailProgress.value
                    if (!hasDetailUnderlay && p < 0.999f) {
                        drawContent()
                        if (p > 0.001f) {
                            drawRect(color = dropScrimColor.copy(alpha = (0.24f * p).coerceIn(0f, 0.24f)))
                        }
                    }
                }
                .pointerInput(inDetail, isInteractivePopDragging) {
                    if (!inDetail && !isInteractivePopDragging) return@pointerInput
                    awaitPointerEventScope {
                        while (true) {
                            val event = awaitPointerEvent(PointerEventPass.Initial)
                            event.changes.forEach { it.consume() }
                        }
                    }
                }
                .then(
                    if ((inDetail && isDetailFullyOpen) || hasDetailUnderlay) {
                        Modifier.clearAndSetSemantics {}
                    } else {
                        Modifier
                    },
                ),
        ) {
            CompositionLocalProvider(LocalSkeinAnimationsActive provides isLayer0AnimationsActive) {
            // Top-Level Tab Switcher (hazeSource strictly scoped here, NEVER wrapping Detail routes)
            AnimatedContent(
                targetState = mainTabsUiState.currentTab,
                modifier = Modifier
                    .fillMaxSize()
                    .then(
                        if (!structuralBlurBlocked) {
                            Modifier.hazeSource(state = navBackdropState)
                        } else {
                            Modifier
                        },
                    )
                    .background(colors.background),
                transitionSpec = {
                    SkeinMotion.tabSwitchTransition(
                        direction = targetState.ordinal - initialState.ordinal,
                        reducedMotion = reducedMotion,
                    )
                },
                label = "compact-tab",
            ) { tab ->
                when (tab) {
                    MainTab.HOSTS -> HostsScreen(
                        uiState = mainTabsUiState,
                        actions = actions,
                        onScrollInProgressChanged = onHostsScrollChanged,
                    )
                    MainTab.SESSIONS -> SessionsScreen(
                        uiState = mainTabsUiState,
                        actions = actions,
                        onScrollInProgressChanged = onSessionsScrollChanged,
                    )
                    MainTab.USAGE -> UsageScreen(
                        uiState = mainTabsUiState,
                        actions = actions,
                        onScrollInProgressChanged = onUsageScrollChanged,
                    )
                    MainTab.SETTINGS -> SettingsScreen(
                        uiState = mainTabsUiState,
                        actions = actions,
                        onScrollInProgressChanged = onSettingsScrollChanged,
                    )
                }
            }

            // Floating frosted-glass bottom tab pill (lives inside Layer 0 so push/pop glides
            // smoothly over it without real-time full-screen blur churn). Omitted on iOS 26+
            // when the native Liquid Glass UITabBarController overlay owns the bottom tab bar.
            if (!useNativeBottomTabBar) {
                SkeinFloatingNavBar(
                    hazeState = navBackdropState,
                    blurEnabledState = navBlurGate.blurEnabledState,
                    modifier = Modifier
                        .align(Alignment.BottomCenter)
                        .fillMaxWidth(),
                    items = listOf(
                        SkeinFloatingNavItem(
                            label = skeinString(SkeinStr.nav_sessions),
                            icon = Icons.Outlined.Forum,
                            selected = mainTabsUiState.currentTab == MainTab.SESSIONS,
                            badgeCount = mainTabsUiState.approvals.size,
                            onClick = { actions.onSelectTab(MainTab.SESSIONS) },
                            iconKind = SkeinNavIconKind.SESSIONS,
                        ),
                        SkeinFloatingNavItem(
                            label = skeinString(SkeinStr.nav_hosts),
                            icon = Icons.Outlined.Dns,
                            selected = mainTabsUiState.currentTab == MainTab.HOSTS,
                            onClick = { actions.onSelectTab(MainTab.HOSTS) },
                            iconKind = SkeinNavIconKind.HOSTS,
                        ),
                        SkeinFloatingNavItem(
                            label = skeinString(SkeinStr.nav_usage),
                            icon = Icons.Outlined.BarChart,
                            selected = mainTabsUiState.currentTab == MainTab.USAGE,
                            onClick = { actions.onSelectTab(MainTab.USAGE) },
                            iconKind = SkeinNavIconKind.USAGE,
                        ),
                        SkeinFloatingNavItem(
                            label = skeinString(SkeinStr.nav_settings),
                            icon = Icons.Outlined.Settings,
                            selected = mainTabsUiState.currentTab == MainTab.SETTINGS,
                            onClick = { actions.onSelectTab(MainTab.SETTINGS) },
                            iconKind = SkeinNavIconKind.SETTINGS,
                        ),
                    ),
                )
            }
            }
        }

        // Layer 0.5 (Transient Level-1 Underlay): Mounted only while interactively dragging back
        // from a Level-2 detail screen (e.g. QrPairing -> Settings Hosts, or ephemeral child -> parent)
        // so the real previous detail screen glides in with -22% parallax and fading scrim.
        val mountedUnderlay = interactiveUnderlayRoute
        if (mountedUnderlay != null) {
            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .graphicsLayer {
                        val p = detailProgress.value
                        translationX = if (p > 0.001f) {
                            -size.width * IosSwipeBackDefaults.UnderlayParallaxFraction * p * dirSign
                        } else {
                            0f
                        }
                    }
                    .drawWithContent {
                        drawContent()
                        val p = detailProgress.value
                        if (p > 0.001f) {
                            drawRect(color = dropScrimColor.copy(alpha = (0.24f * p).coerceIn(0f, 0.24f)))
                        }
                    }
                    .background(colors.background)
                    .pointerInput(Unit) {
                        awaitPointerEventScope {
                            while (true) {
                                awaitPointerEvent(PointerEventPass.Initial)
                                    .changes
                                    .forEach { it.consume() }
                            }
                        }
                    },
            ) {
                CompactDetailRouteContent(
                    route = mountedUnderlay,
                    uiState = uiState,
                    actions = actions,
                    onBack = onCloseWorkspace,
                )
            }
        }

        // Layer 1 (Detail Overlay Stack): Full-screen opaque GPU slide with zero offscreen alpha
        // saveLayer, subtle leading-edge drop shadow during transition/drag, and clean disposal after pop.
        val mountedDetailRoute = activeDetailRoute
        if (mountedDetailRoute != null) {
            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .graphicsLayer {
                        val p = detailProgress.value
                        translationX = if (p < 0.999f) size.width * (1f - p) * dirSign else 0f
                    }
                    .drawWithContent {
                        drawContent()
                        val p = detailProgress.value
                        if (p > 0.001f && p < 0.999f) {
                            val edgeShadowW = 14.dp.toPx()
                            val shadowAlpha = (0.22f * p).coerceIn(0f, 0.22f)
                            if (layoutDirection == LayoutDirection.Rtl) {
                                drawRect(
                                    brush = Brush.horizontalGradient(
                                        colors = listOf(
                                            dropScrimColor.copy(alpha = shadowAlpha),
                                            Color.Transparent,
                                        ),
                                        startX = size.width,
                                        endX = size.width + edgeShadowW,
                                    ),
                                    topLeft = Offset(size.width, 0f),
                                    size = Size(edgeShadowW, size.height),
                                )
                            } else {
                                drawRect(
                                    brush = Brush.horizontalGradient(
                                        colors = listOf(
                                            Color.Transparent,
                                            dropScrimColor.copy(alpha = shadowAlpha),
                                        ),
                                        startX = -edgeShadowW,
                                        endX = 0f,
                                    ),
                                    topLeft = Offset(-edgeShadowW, 0f),
                                    size = Size(edgeShadowW, size.height),
                                )
                            }
                        }
                    }
                    .background(colors.background),
            ) {
                CompositionLocalProvider(LocalSkeinAnimationsActive provides detailAnimationsActive) {
                AnimatedContent(
                    targetState = mountedDetailRoute,
                    modifier = Modifier.fillMaxSize(),
                    transitionSpec = {
                        val from = initialState
                        val to = targetState
                        when {
                            to == suppressDetailTransitionTarget ->
                                EnterTransition.None togetherWith ExitTransition.None
                            from is CompactRoute.Thread &&
                                to is CompactRoute.Thread &&
                                from.sessionId == null &&
                                to.sessionId != null ->
                                SkeinMotion.tabSwitchTransition(
                                    direction = 0,
                                    reducedMotion = reducedMotion,
                                )
                            from is CompactRoute.Thread &&
                                to is CompactRoute.Thread &&
                                from.sessionId != null &&
                                to.sessionId != null ->
                                EnterTransition.None togetherWith ExitTransition.None
                            else ->
                                SkeinMotion.screenPushTransition(
                                    forward = true,
                                    reducedMotion = reducedMotion,
                                )
                        }
                    },
                    label = "compact-detail-route",
                ) { route ->
                    CompactDetailRouteContent(
                        route = route,
                        uiState = uiState,
                        actions = actions,
                        onBack = onCloseWorkspace,
                    )
                }
                }

                if (isInteractivePopCommitting) {
                    Box(
                        modifier = Modifier
                            .fillMaxSize()
                            .pointerInput(Unit) {
                                awaitPointerEventScope {
                                    while (true) {
                                        awaitPointerEvent(PointerEventPass.Initial)
                                            .changes
                                            .forEach { it.consume() }
                                    }
                                }
                            },
                    )
                }
            }
        }
    }
}

@Composable
private fun ExpandedSkeinShell(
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
        uiState.detailRoute !is DetailRoute.Approvals &&
        uiState.detailRoute !is DetailRoute.ArchivedSessions &&
        uiState.detailRoute !is DetailRoute.SettingsCategoryDetail &&
        !isDraftMode &&
        activeSessionId != null

    val expandedRoute = when {
        uiState.detailRoute is DetailRoute.QrPairing -> ExpandedRoute.PAIRING
        uiState.detailRoute is DetailRoute.Approvals -> ExpandedRoute.APPROVALS
        uiState.detailRoute is DetailRoute.ArchivedSessions -> ExpandedRoute.ARCHIVED
        uiState.detailRoute is DetailRoute.SettingsCategoryDetail -> ExpandedRoute.SETTINGS
        else -> when (uiState.currentTab) {
            MainTab.HOSTS -> ExpandedRoute.HOSTS
            MainTab.SESSIONS -> ExpandedRoute.SESSIONS
            MainTab.USAGE -> ExpandedRoute.USAGE
            MainTab.SETTINGS -> ExpandedRoute.SETTINGS
        }
    }

    var lastReviewSessionId by remember { mutableStateOf(activeSessionId) }
    if (activeSessionId != null) {
        lastReviewSessionId = activeSessionId
    }

    val navStyle = remember(colors) { skeinNavTabStyle(colors) }
    val railFocusedInk = navStyle.focusedInk
    val railUnfocusedInk = navStyle.unfocusedInk
    val railColors = NavigationRailItemDefaults.colors(
        selectedIconColor = railFocusedInk,
        selectedTextColor = railFocusedInk,
        indicatorColor = navStyle.activeCapsuleBg,
        unselectedIconColor = railUnfocusedInk,
        unselectedTextColor = railUnfocusedInk,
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
            val sessionsSelected = uiState.currentTab == MainTab.SESSIONS
            NavigationRailItem(
                selected = sessionsSelected,
                onClick = { actions.onSelectTab(MainTab.SESSIONS) },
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
                        SkeinNavTabGlyph(
                            kind = SkeinNavIconKind.SESSIONS,
                            selected = sessionsSelected,
                            tint = if (sessionsSelected) railFocusedInk else railUnfocusedInk,
                        )
                    }
                },
                label = {
                    Text(
                        text = skeinString(SkeinStr.nav_sessions),
                        fontSize = 11.sp,
                        fontWeight = if (sessionsSelected) FontWeight.SemiBold else FontWeight.Normal,
                        maxLines = 1,
                    )
                },
                colors = railColors,
            )
            val hostsSelected = uiState.currentTab == MainTab.HOSTS
            NavigationRailItem(
                selected = hostsSelected,
                onClick = { actions.onSelectTab(MainTab.HOSTS) },
                icon = {
                    SkeinNavTabGlyph(
                        kind = SkeinNavIconKind.HOSTS,
                        selected = hostsSelected,
                        tint = if (hostsSelected) railFocusedInk else railUnfocusedInk,
                    )
                },
                label = {
                    Text(
                        text = skeinString(SkeinStr.nav_hosts),
                        fontSize = 11.sp,
                        fontWeight = if (hostsSelected) FontWeight.SemiBold else FontWeight.Normal,
                        maxLines = 1,
                    )
                },
                colors = railColors,
            )
            val usageSelected = uiState.currentTab == MainTab.USAGE
            NavigationRailItem(
                selected = usageSelected,
                onClick = { actions.onSelectTab(MainTab.USAGE) },
                icon = {
                    SkeinNavTabGlyph(
                        kind = SkeinNavIconKind.USAGE,
                        selected = usageSelected,
                        tint = if (usageSelected) railFocusedInk else railUnfocusedInk,
                    )
                },
                label = {
                    Text(
                        text = skeinString(SkeinStr.nav_usage),
                        fontSize = 11.sp,
                        fontWeight = if (usageSelected) FontWeight.SemiBold else FontWeight.Normal,
                        maxLines = 1,
                    )
                },
                colors = railColors,
            )
            val settingsSelected = uiState.currentTab == MainTab.SETTINGS
            NavigationRailItem(
                selected = settingsSelected,
                onClick = { actions.onSelectTab(MainTab.SETTINGS) },
                icon = {
                    SkeinNavTabGlyph(
                        kind = SkeinNavIconKind.SETTINGS,
                        selected = settingsSelected,
                        tint = if (settingsSelected) railFocusedInk else railUnfocusedInk,
                    )
                },
                label = {
                    Text(
                        text = skeinString(SkeinStr.nav_settings),
                        fontSize = 11.sp,
                        fontWeight = if (settingsSelected) FontWeight.SemiBold else FontWeight.Normal,
                        maxLines = 1,
                    )
                },
                colors = railColors,
            )

            Spacer(modifier = Modifier.weight(1f))

            Column(
                modifier = Modifier.padding(bottom = 12.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.Search,
                    contentDescription = skeinString(SkeinStr.sidebar_picker_button),
                    onClick = actions.onOpenQuickPicker,
                    enabled = !uiState.isAppConnectionLocked,
                    modifier = Modifier.skeinDisabledGrayscale(disabled = uiState.isAppConnectionLocked),
                    size = 34.dp,
                    iconSize = 16.dp,
                )

                val archivedActive = uiState.detailRoute is DetailRoute.ArchivedSessions
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.Archive,
                    contentDescription = skeinString(SkeinStr.archived_sessions_open_cd),
                    onClick = actions.onOpenArchivedSessions,
                    size = 34.dp,
                    iconSize = 16.dp,
                    containerColor = if (archivedActive) tokens.primaryBtnBg else tokens.secondaryBtnBg,
                    contentColor = if (archivedActive) tokens.primaryBtnText else colors.textMuted,
                )

                val approvalsActive = uiState.detailRoute is DetailRoute.Approvals
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.CheckCircle,
                    contentDescription = skeinString(SkeinStr.approvals_action_open_cd),
                    onClick = actions.onOpenApprovals,
                    badgeCount = uiState.approvals.size,
                    size = 34.dp,
                    iconSize = 16.dp,
                    containerColor = if (approvalsActive) tokens.primaryBtnBg else tokens.secondaryBtnBg,
                    contentColor = if (approvalsActive) tokens.primaryBtnText else colors.textMuted,
                )

                if (canShowReviewPane) {
                    val activeIsGit = activeSessionId?.let { uiState.isGitSession(it) }
                        ?: uiState.draftSession?.let { uiState.isGitProject(it.projectId) }
                        ?: true
                    SkeinTonalCircleButton(
                        icon = Icons.AutoMirrored.Outlined.ViewSidebar,
                        contentDescription = skeinString(
                            if (activeIsGit) SkeinStr.thread_tab_diff else SkeinStr.thread_tab_artifacts,
                        ),
                        onClick = onToggleReviewPanel,
                        enabled = !uiState.isAppConnectionLocked,
                        modifier = Modifier.skeinDisabledGrayscale(disabled = uiState.isAppConnectionLocked),
                        size = 34.dp,
                        iconSize = 16.dp,
                        containerColor = if (reviewPanelOpen) {
                            tokens.primaryBtnBg
                        } else {
                            tokens.secondaryBtnBg
                        },
                        contentColor = if (reviewPanelOpen) tokens.primaryBtnText else colors.textMuted,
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
        val isExpandedPushedRoute = expandedRoute == ExpandedRoute.PAIRING ||
            expandedRoute == ExpandedRoute.APPROVALS ||
            expandedRoute == ExpandedRoute.ARCHIVED
        var expandedPoppedBySwipe by remember { mutableStateOf(false) }
        if (isExpandedPushedRoute) {
            expandedPoppedBySwipe = false
        }
        val canExpandedSwipeBack = platformInteractiveSwipeBackEnabled &&
            uiState.securityAlert == null &&
            !uiState.quickPickerOpen &&
            uiState.activePty == null &&
            !uiState.peekSheetOpen &&
            !uiState.newSessionProjectPickerOpen &&
            !uiState.projectOpenModalVisible

        AnimatedContent(
            targetState = expandedRoute,
            modifier = Modifier
                .weight(1f)
                .fillMaxHeight()
                .padding(framePad),
            transitionSpec = {
                when {
                    targetState == ExpandedRoute.PAIRING ||
                        targetState == ExpandedRoute.APPROVALS ||
                        targetState == ExpandedRoute.ARCHIVED ->
                        SkeinMotion.screenPushTransition(forward = true, reducedMotion = reducedMotion)
                    initialState == ExpandedRoute.PAIRING ||
                        initialState == ExpandedRoute.APPROVALS ||
                        initialState == ExpandedRoute.ARCHIVED ->
                        if (expandedPoppedBySwipe) {
                            fadeIn(SkeinMotion.microEffectsSpec(reducedMotion)) togetherWith ExitTransition.None
                        } else {
                            SkeinMotion.screenPushTransition(forward = false, reducedMotion = reducedMotion)
                        }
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
                        IosSwipeBackDismissBox(
                            enabled = canExpandedSwipeBack,
                            gestureKey = route,
                            modifier = Modifier
                                .weight(1f)
                                .fillMaxHeight(),
                            onInteractiveDismissStart = { expandedPoppedBySwipe = true },
                            onBack = onCloseWorkspace,
                        ) {
                            SkeinPaneFrame(
                                insetCards = inset,
                                modifier = Modifier.fillMaxSize(),
                            ) {
                                PairingScreen(
                                    draft = uiState.pairingDraft,
                                    onBack = onCloseWorkspace,
                                    onInputChanged = actions.onPairingInputChanged,
                                    onQrScanned = actions.onQrScanned,
                                    onClear = actions.onClearPairing,
                                    onSubmitPair = actions.onSubmitPairing,
                                )
                            }
                        }
                    }

                    ExpandedRoute.APPROVALS -> {
                        IosSwipeBackDismissBox(
                            enabled = canExpandedSwipeBack,
                            gestureKey = route,
                            modifier = Modifier
                                .weight(1f)
                                .fillMaxHeight(),
                            onInteractiveDismissStart = { expandedPoppedBySwipe = true },
                            onBack = onCloseWorkspace,
                        ) {
                            SkeinPaneFrame(
                                insetCards = inset,
                                modifier = Modifier.fillMaxSize(),
                            ) {
                                ApprovalsScreen(
                                    uiState = uiState,
                                    actions = actions,
                                    onBack = onCloseWorkspace,
                                )
                            }
                        }
                    }

                    ExpandedRoute.ARCHIVED -> {
                        IosSwipeBackDismissBox(
                            enabled = canExpandedSwipeBack,
                            gestureKey = route,
                            modifier = Modifier
                                .weight(1f)
                                .fillMaxHeight(),
                            onInteractiveDismissStart = { expandedPoppedBySwipe = true },
                            onBack = onCloseWorkspace,
                        ) {
                            SkeinPaneFrame(
                                insetCards = inset,
                                modifier = Modifier.fillMaxSize(),
                            ) {
                                ArchivedSessionsScreen(
                                    uiState = uiState,
                                    actions = actions,
                                    onBack = onCloseWorkspace,
                                )
                            }
                        }
                    }

                    ExpandedRoute.SESSIONS -> {
                        // Column 1: Threads Triage List (292.dp)
                        SkeinPaneFrame(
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
                        SkeinPaneFrame(
                            insetCards = inset,
                            modifier = Modifier
                                .weight(1f)
                                .fillMaxHeight()
                                .skeinDisabledGrayscale(disabled = uiState.isAppConnectionLocked),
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
                                    onStartDraft = actions.onOpenNewSessionProjectPicker,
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
                                    SkeinPaneFrame(
                                        insetCards = inset,
                                        modifier = Modifier
                                            .width(360.dp)
                                            .fillMaxHeight()
                                            .skeinDisabledGrayscale(disabled = uiState.isAppConnectionLocked),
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
                        SkeinPaneFrame(
                            insetCards = inset,
                            modifier = Modifier
                                .weight(1f)
                                .fillMaxHeight(),
                        ) {
                            HostsScreen(uiState = uiState, actions = actions)
                        }
                    }

                    ExpandedRoute.USAGE -> {
                        SkeinPaneFrame(
                            insetCards = inset,
                            modifier = Modifier
                                .weight(1f)
                                .fillMaxHeight(),
                        ) {
                            UsageScreen(uiState = uiState, actions = actions)
                        }
                    }

                    ExpandedRoute.SETTINGS -> {
                        val activeSettingsCategory = (uiState.detailRoute as? DetailRoute.SettingsCategoryDetail)?.category
                            ?: uiState.lastSettingsCategory
                        SkeinPaneFrame(
                            insetCards = inset,
                            modifier = Modifier
                                .weight(1f)
                                .fillMaxHeight(),
                        ) {
                            ExpandedSettingsSplitScreen(
                                selectedCategory = activeSettingsCategory,
                                uiState = uiState,
                                actions = actions,
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun SkeinPaneFrame(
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
            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
        ) {
            CompositionLocalProvider(LocalSkeinPaneCanvas provides tokens.cardBg) {
                content()
            }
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
        SkeinEmptyState(
            icon = if (hasProjects) Icons.Outlined.Forum else Icons.Outlined.FolderOpen,
            title = skeinString(
                if (hasProjects) SkeinStr.sidebar_new_thread else SkeinStr.project_empty_landing_title,
            ),
            body = skeinString(
                if (hasProjects) SkeinStr.sessions_empty else SkeinStr.project_empty_landing_body,
            ),
            mascot = SkeinMascot.Welcome,
            modifier = Modifier.widthIn(max = 420.dp),
            action = {
                Button(
                    onClick = if (hasProjects) onStartDraft else onOpenProject,
                    modifier = Modifier.defaultMinSize(minHeight = 38.dp),
                    shape = RoundedCornerShape(10.dp),
                    colors = skeinPrimaryButtonColors(),
                ) {
                    Text(
                        text = skeinString(
                            if (hasProjects) SkeinStr.sidebar_new_thread else SkeinStr.project_open_btn,
                        ),
                        style = MaterialTheme.typography.titleSmall.copy(fontSize = 13.sp),
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            },
        )
    }
}

@Composable
private fun AppUpdateFloatingBanner(
    updateState: AppUpdateUiState,
    actions: SkeinUiActions,
) {
    val release = updateState.availableRelease ?: return
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val isIosTarget = PlatformBuildInfo.targetPlatform == ProtocolConstants.UPDATE_TARGET_IOS ||
        (release.externalUrl.isNotBlank() && release.fileName.isBlank())

    val hasError = updateState.errorMessage != null ||
        updateState.download.phase == ProtocolConstants.UPDATE_PHASE_FAILED
    val isReady = updateState.isDownloadReady && !hasError && !updateState.isDownloadingOrVerifying

    val borderColor = when {
        hasError -> lerp(tokens.hairlineBorder, tokens.statusFailed, 0.40f)
        updateState.isDownloadingOrVerifying -> tokens.hairlineBorder
        updateState.signingCertMismatch -> lerp(tokens.hairlineBorder, tokens.statusApproval, 0.40f)
        isReady -> lerp(tokens.hairlineBorder, colors.badgeSuccess, 0.35f)
        else -> tokens.hairlineBorder
    }

    val (statusIcon, statusInk) = when {
        hasError -> Icons.Outlined.WarningAmber to tokens.statusFailed
        updateState.isDownloadingOrVerifying -> Icons.Outlined.SystemUpdate to colors.accent
        updateState.signingCertMismatch -> Icons.Outlined.WarningAmber to tokens.statusApproval
        isReady -> Icons.Outlined.CheckCircle to colors.badgeSuccess
        else -> Icons.Outlined.SystemUpdate to colors.accent
    }

    val titleText = when {
        updateState.download.phase == ProtocolConstants.UPDATE_PHASE_VERIFYING ->
            skeinString(SkeinStr.update_banner_verifying)
        updateState.download.phase == ProtocolConstants.UPDATE_PHASE_DOWNLOADING -> {
            val pct = ((updateState.downloadProgressFraction ?: 0f) * 100f).toInt().coerceIn(0, 100)
            skeinString(SkeinStr.update_banner_downloading, pct)
        }
        updateState.isDownloadReady ->
            skeinString(SkeinStr.update_banner_ready)
        else ->
            skeinString(SkeinStr.update_banner_title)
    }

    val currentVer = PlatformBuildInfo.versionName.trim().removePrefix("v").removePrefix("V")
    val nextVer = release.versionName.trim().removePrefix("v").removePrefix("V")
    val versionTransitionLabel = when {
        currentVer.isNotEmpty() && nextVer.isNotEmpty() && currentVer != nextVer ->
            "v$currentVer → v$nextVer"
        nextVer.isNotEmpty() && release.versionCode > 0L ->
            "v$nextVer (#${release.versionCode})"
        nextVer.isNotEmpty() ->
            "v$nextVer"
        release.versionCode > 0L ->
            "#${release.versionCode}"
        else -> ""
    }

    val metaParts = buildList {
        val hostLabel = updateState.availableHostName.ifBlank { updateState.availableHostId }
        if (hostLabel.isNotBlank()) add(hostLabel)
        val sizeStr = formatAppUpdateBytes(release.sizeBytes)
        if (sizeStr.isNotBlank()) add(sizeStr)
        val shortCommit = release.gitCommit.trim().take(7)
        if (shortCommit.isNotBlank()) add(shortCommit)
    }

    val hasFooterActions = updateState.isDownloadingOrVerifying ||
        updateState.needsInstallPermission ||
        updateState.isDownloadReady ||
        !isIosTarget ||
        release.externalUrl.isNotBlank()

    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(RadiusCard),
        color = SkeinTheme.cardBg,
        border = BorderStroke(1.dp, borderColor),
        shadowElevation = 6.dp,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 14.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            // Band 1: Clean uncluttered header
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Surface(
                    modifier = Modifier.size(36.dp),
                    shape = RoundedCornerShape(10.dp),
                    color = lerp(colors.surfaceInset, statusInk, 0.12f),
                    border = BorderStroke(0.5.dp, statusInk.copy(alpha = 0.24f)),
                ) {
                    Box(contentAlignment = Alignment.Center) {
                        Icon(
                            imageVector = statusIcon,
                            contentDescription = null,
                            tint = statusInk,
                            modifier = Modifier.size(18.dp),
                        )
                    }
                }

                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Text(
                        text = titleText,
                        color = colors.text,
                        style = MaterialTheme.typography.titleSmall,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )

                    if (versionTransitionLabel.isNotEmpty() || metaParts.isNotEmpty()) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            if (versionTransitionLabel.isNotEmpty()) {
                                Surface(
                                    shape = RoundedCornerShape(6.dp),
                                    color = colors.surfaceInset,
                                    border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                                ) {
                                    Text(
                                        text = versionTransitionLabel,
                                        color = colors.text,
                                        style = SkeinTypographyTokens.monoSmall,
                                        fontWeight = FontWeight.Medium,
                                        maxLines = 1,
                                        softWrap = false,
                                        overflow = TextOverflow.Ellipsis,
                                        modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp),
                                    )
                                }
                            }
                            if (metaParts.isNotEmpty()) {
                                Text(
                                    text = metaParts.joinToString(" · "),
                                    color = colors.textMuted,
                                    style = SkeinTypographyTokens.monoSmall,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f, fill = false),
                                )
                            }
                        }
                    }
                }

                if (!updateState.isDownloadingOrVerifying) {
                    SkeinTonalCircleButton(
                        icon = Icons.Outlined.Close,
                        contentDescription = skeinString(SkeinStr.common_dismiss),
                        onClick = actions.onDismissAppUpdateBanner,
                        size = 28.dp,
                        iconSize = 15.dp,
                        containerColor = Color.Transparent,
                        contentColor = colors.textMuted,
                    )
                }
            }

            // Band 2: Contextual body
            if (release.notes.isNotBlank() && !updateState.isDownloadingOrVerifying) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(10.dp))
                        .background(colors.surfaceInset)
                        .padding(horizontal = 10.dp, vertical = 8.dp),
                ) {
                    Text(
                        text = release.notes.trim(),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodySmall,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }

            if (updateState.signingCertMismatch) {
                AppUpdateCalloutBanner(
                    text = skeinString(SkeinStr.update_signing_mismatch_warning),
                    tone = tokens.statusApproval,
                )
            }

            if (updateState.isDownloadingOrVerifying) {
                val dl = updateState.download
                val fraction = updateState.downloadProgressFraction
                val isDownloading = dl.phase == ProtocolConstants.UPDATE_PHASE_DOWNLOADING
                val progressLabel = when {
                    dl.downloadedBytes > 0L || dl.totalBytes > 0L -> {
                        val dlStr = formatAppUpdateBytes(dl.downloadedBytes).ifBlank { "0 B" }
                        val totalStr = formatAppUpdateBytes(dl.totalBytes)
                        if (totalStr.isNotBlank()) "$dlStr / $totalStr" else dlStr
                    }
                    isDownloading && release.sizeBytes > 0L ->
                        "0 B / ${formatAppUpdateBytes(release.sizeBytes)}"
                    !isDownloading ->
                        skeinString(SkeinStr.update_banner_verifying)
                    else ->
                        skeinString(SkeinStr.common_loading)
                }
                val pctLabel = if (isDownloading && fraction != null) {
                    "${(fraction * 100f).toInt().coerceIn(0, 100)}%"
                } else {
                    ""
                }

                Column(
                    modifier = Modifier.fillMaxWidth(),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(
                            text = progressLabel,
                            color = colors.textMuted,
                            style = SkeinTypographyTokens.monoSmall,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f, fill = false),
                        )
                        if (pctLabel.isNotEmpty()) {
                            Spacer(Modifier.width(Space2))
                            Text(
                                text = pctLabel,
                                color = colors.text,
                                style = SkeinTypographyTokens.monoSmall,
                                fontWeight = FontWeight.SemiBold,
                                maxLines = 1,
                                softWrap = false,
                            )
                        }
                    }

                    if (isDownloading && fraction != null) {
                        LinearProgressIndicator(
                            progress = { fraction },
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(5.dp)
                                .clip(CircleShape),
                            color = colors.accent,
                            trackColor = tokens.sliderTrackBg,
                        )
                    } else {
                        LinearProgressIndicator(
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(5.dp)
                                .clip(CircleShape),
                            color = colors.accent,
                            trackColor = tokens.sliderTrackBg,
                        )
                    }
                }
            }

            if (updateState.needsInstallPermission) {
                AppUpdateCalloutBanner(
                    text = skeinString(SkeinStr.update_banner_permission_needed),
                    tone = tokens.statusApproval,
                )
            }

            val errSpec = updateState.errorMessage
            if (errSpec != null) {
                AppUpdateCalloutBanner(
                    text = skeinString(SkeinStr.update_banner_failed, errSpec.resolve()),
                    tone = tokens.statusFailed,
                )
            }

            if (isIosTarget && release.externalUrl.isBlank()) {
                Text(
                    text = skeinString(SkeinStr.update_ios_external_hint),
                    color = colors.textMuted,
                    style = MaterialTheme.typography.bodySmall,
                )
            }

            // Band 3: Compact footer actions
            if (hasFooterActions) {
                val renderUpdateAction: @Composable (label: String, primary: Boolean, onClick: () -> Unit) -> Unit =
                    { label, primary, onClick ->
                        SkeinCompactSurface(
                            onClick = onClick,
                            shape = RoundedCornerShape(8.dp),
                            color = if (primary) tokens.primaryBtnBg else tokens.secondaryBtnBg,
                            contentColor = if (primary) tokens.primaryBtnText else colors.text,
                            border = if (primary) null else BorderStroke(0.5.dp, tokens.hairlineBorder),
                        ) {
                            Box(
                                modifier = Modifier
                                    .heightIn(min = 34.dp)
                                    .padding(horizontal = 14.dp, vertical = 6.dp),
                                contentAlignment = Alignment.Center,
                            ) {
                                Text(
                                    text = label,
                                    style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.5.sp),
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    softWrap = false,
                                )
                            }
                        }
                    }
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(Space2, Alignment.End),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    when {
                        updateState.isDownloadingOrVerifying -> {
                            renderUpdateAction(
                                skeinString(SkeinStr.update_action_cancel),
                                false,
                                actions.onCancelAppUpdateDownload,
                            )
                        }

                        updateState.needsInstallPermission -> {
                            if (updateState.isDownloadReady) {
                                renderUpdateAction(
                                    skeinString(SkeinStr.update_action_install),
                                    false,
                                    actions.onInstallDownloadedAppUpdate,
                                )
                            }
                            renderUpdateAction(
                                skeinString(SkeinStr.update_action_allow_install),
                                true,
                                actions.onAllowUnknownAppInstalls,
                            )
                        }

                        updateState.isDownloadReady -> {
                            renderUpdateAction(
                                skeinString(SkeinStr.update_action_install),
                                true,
                                actions.onInstallDownloadedAppUpdate,
                            )
                        }

                        isIosTarget -> {
                            if (release.externalUrl.isNotBlank()) {
                                renderUpdateAction(
                                    skeinString(SkeinStr.update_action_open_link),
                                    true,
                                ) { actions.onOpenExternalAppUpdateUrl(release.externalUrl) }
                            }
                        }

                        else -> {
                            val actionLabel = if (hasError) {
                                skeinString(SkeinStr.update_action_retry)
                            } else {
                                skeinString(SkeinStr.update_action_download)
                            }
                            renderUpdateAction(
                                actionLabel,
                                true,
                                actions.onStartAppUpdateDownload,
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun AppUpdateCalloutBanner(
    text: String,
    tone: Color,
) {
    val colors = SkeinTheme.colors
    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(10.dp),
        color = lerp(colors.surfaceInset, tone, 0.12f),
        border = BorderStroke(0.5.dp, tone.copy(alpha = 0.35f)),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 10.dp, vertical = 8.dp),
            verticalAlignment = Alignment.Top,
            horizontalArrangement = Arrangement.spacedBy(Space2),
        ) {
            Icon(
                imageVector = Icons.Outlined.WarningAmber,
                contentDescription = null,
                tint = tone,
                modifier = Modifier
                    .padding(top = 1.dp)
                    .size(16.dp),
            )
            Text(
                text = text,
                color = colors.text,
                style = MaterialTheme.typography.bodySmall,
            )
        }
    }
}

internal fun formatAppUpdateBytes(bytes: Long): String {
    if (bytes <= 0L) return ""
    val kb = 1024.0
    val mb = kb * 1024.0
    val gb = mb * 1024.0
    return when {
        bytes >= gb -> "${formatOneDecimalPlace(bytes / gb)} GB"
        bytes >= mb -> "${formatOneDecimalPlace(bytes / mb)} MB"
        bytes >= kb -> "${formatOneDecimalPlace(bytes / kb)} KB"
        else -> "$bytes B"
    }
}

private fun formatOneDecimalPlace(value: Double): String {
    val tenths = ((value * 10.0) + 0.5).toLong().coerceAtLeast(0L)
    return "${tenths / 10}.${tenths % 10}"
}

@Preview
@Composable
private fun SkeinAppScaffoldPreview() {
    val state = remember { DemoPreviewBridgeClient().state }.collectAsState().value
    val snap = state.snapshot
    SkeinThemeProvider(themeId = SkeinThemeId.DUSK_DARK) {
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

private class NavBlurGate {
    val blurEnabledState = mutableStateOf(false)
    var scrollingTabs by mutableStateOf(emptySet<MainTab>())
    var blurEnabled: Boolean
        get() = blurEnabledState.value
        set(value) {
            blurEnabledState.value = value
        }
}
