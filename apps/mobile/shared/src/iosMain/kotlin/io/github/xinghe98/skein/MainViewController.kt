package io.github.xinghe98.skein

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.window.ComposeUIViewController
import io.github.xinghe98.skein.audio.SkeinSoundPlayer
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.IosBridgeClient
import io.github.xinghe98.skein.bridge.IosLiveActivityBridge
import io.github.xinghe98.skein.bridge.IosNotificationBridge
import io.github.xinghe98.skein.bridge.MutablePushTokenSource
import io.github.xinghe98.skein.bridge.PlatformPushTokens
import io.github.xinghe98.skein.platform.IosNotificationDriverHolder
import io.github.xinghe98.skein.platform.IosRuntimeBridgeHolder
import io.github.xinghe98.skein.platform.PlatformLock
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.security.IosTokenStore
import io.github.xinghe98.skein.state.IosAppPreferences
import io.github.xinghe98.skein.state.MainTab
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.ui.SkeinAppRoot
import io.github.xinghe98.skein.ui.clearAllMobileUiCaches
import io.github.xinghe98.skein.ui.components.LocalNativeBottomTabBarHost
import io.github.xinghe98.skein.ui.components.NativeBottomTabBarHost
import io.github.xinghe98.skein.ui.components.NativeBottomTabBarState
import io.github.xinghe98.skein.ui.components.SkeinBottomNavBarFootprint
import io.github.xinghe98.skein.ui.components.clampNativeTabBarFootprintDp
import io.github.xinghe98.skein.ui.components.mainTabToNativeIndex
import io.github.xinghe98.skein.ui.components.nativeIndexToMainTab
import io.github.xinghe98.skein.ui.theme.skeinColorsFor
import kotlinx.cinterop.ExperimentalForeignApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import platform.Foundation.NSNotificationCenter
import platform.Foundation.NSOperationQueue
import platform.Foundation.NSThread
import platform.UIKit.UIApplicationDidReceiveMemoryWarningNotification
import platform.UIKit.UIViewController
import platform.darwin.dispatch_async
import platform.darwin.dispatch_get_main_queue

private val iosDeepLinkEvents = MutableSharedFlow<String>(extraBufferCapacity = 8)
private val iosForegroundEvents = MutableSharedFlow<Unit>(extraBufferCapacity = 4)
private val iosBackgroundEvents = MutableSharedFlow<Unit>(extraBufferCapacity = 4)
private val iosNetworkEvents = MutableSharedFlow<Unit>(extraBufferCapacity = 4)
private val coldStartDeepLinkLock = PlatformLock()
private var pendingColdStartDeepLink: String? = null

internal val iosAppForegroundFlow: SharedFlow<Unit> = iosForegroundEvents.asSharedFlow()

private val iosPushTokenSource = MutablePushTokenSource(
    initial = PlatformPushTokens(platform = ProtocolConstants.PUSH_PLATFORM_APNS),
)

fun handleSkeinDeepLink(url: String) {
    val trimmed = url.trim()
    if (trimmed.isEmpty()) return
    if (iosDeepLinkEvents.subscriptionCount.value > 0) {
        iosDeepLinkEvents.tryEmit(trimmed)
    } else {
        coldStartDeepLinkLock.withLock {
            pendingColdStartDeepLink = trimmed
        }
    }
}

fun notifySkeinAppForeground() {
    iosForegroundEvents.tryEmit(Unit)
}

fun notifySkeinAppBackground() {
    iosBackgroundEvents.tryEmit(Unit)
}

fun notifySkeinNetworkAvailable() {
    iosNetworkEvents.tryEmit(Unit)
}

fun updateSkeinApnsAlertToken(
    tokenHex: String,
    environment: String,
    topic: String,
) {
    iosPushTokenSource.updateAlertToken(
        platform = ProtocolConstants.PUSH_PLATFORM_APNS,
        token = tokenHex,
        environment = environment,
        topic = topic,
    )
}

fun updateSkeinLiveActivityToken(
    tokenHex: String,
    environment: String,
    topic: String,
) {
    if (tokenHex.isBlank()) {
        iosPushTokenSource.clearLiveActivityToken(
            platform = ProtocolConstants.PUSH_PLATFORM_APNS,
            environment = environment,
            topic = topic,
        )
    } else {
        iosPushTokenSource.updateLiveActivityToken(
            token = tokenHex,
            platform = ProtocolConstants.PUSH_PLATFORM_APNS,
            environment = environment,
            topic = topic,
        )
    }
}

fun updateSkeinLiveActivityStartToken(
    tokenHex: String,
    environment: String,
    topic: String,
) {
    iosPushTokenSource.updateLiveActivityStartToken(
        token = tokenHex,
        platform = ProtocolConstants.PUSH_PLATFORM_APNS,
        environment = environment,
        topic = topic,
    )
}

@OptIn(ExperimentalForeignApi::class)
private class IosNativeBottomTabBarHostAdapter(
    private val driver: IosNativeTabBarDriver,
) : NativeBottomTabBarHost {
    override val isActive: Boolean = driver.isSupported
    private var footprintState by mutableStateOf(SkeinBottomNavBarFootprint)
    private var onTabSelected: ((MainTab) -> Unit)? = null

    override val footprintAboveSafeAreaDp: Dp
        get() = footprintState

    override fun sync(state: NativeBottomTabBarState) {
        if (!isActive) return
        driver.syncState(
            visible = state.visible,
            selectedIndex = mainTabToNativeIndex(state.selectedTab),
            sessionsTitle = state.sessionsTitle,
            hostsTitle = state.hostsTitle,
            usageTitle = state.usageTitle,
            settingsTitle = state.settingsTitle,
            sessionsBadgeCount = state.sessionsBadgeCount,
            isDark = state.isDark,
            focusedInkArgb = state.focusedInkArgb,
            badgeColorArgb = state.badgeColorArgb,
            reducedMotion = state.reducedMotion,
        )
    }

    override fun bindTabSelected(onSelectTab: (MainTab) -> Unit) {
        if (!isActive) return
        onTabSelected = onSelectTab
        driver.setActionSink(
            object : IosNativeTabBarActionSink {
                override fun onSelectTab(index: Int) {
                    val target = nativeIndexToMainTab(index)
                    if (NSThread.isMainThread) {
                        onTabSelected?.invoke(target)
                    } else {
                        dispatch_async(dispatch_get_main_queue()) {
                            onTabSelected?.invoke(target)
                        }
                    }
                }

                override fun onFootprintChanged(footprintAboveSafeAreaDp: Float) {
                    val clamped = clampNativeTabBarFootprintDp(footprintAboveSafeAreaDp)
                    if (NSThread.isMainThread) {
                        footprintState = clamped
                    } else {
                        dispatch_async(dispatch_get_main_queue()) {
                            footprintState = clamped
                        }
                    }
                }
            },
        )
    }

    override fun unbind() {
        onTabSelected = null
        driver.setActionSink(null)
    }
}

@OptIn(ExperimentalComposeUiApi::class)
fun SkeinRootViewController(
    bridgeDelegate: IosNativeBridgeDelegate? = null,
    tokenStoreDriver: IosTokenStoreDriver? = null,
    liveActivityDriver: IosLiveActivityDriver? = null,
    notificationDriver: IosNotificationDriver? = null,
    initialDeepLink: String? = null,
    appearanceCallback: IosAppearanceCallback? = null,
    nativeTabBarDriver: IosNativeTabBarDriver? = null,
): UIViewController = ComposeUIViewController(
    configure = {
        // Disable experimental multi-threaded Metal rendering to prevent Skiko render
        // race crashes during navigation transitions and Liquid Glass compositing.
        parallelRendering = false
    },
) {
    var viewModel by remember { mutableStateOf<SkeinAppViewModel?>(null) }
    DisposableEffect(bridgeDelegate, tokenStoreDriver, liveActivityDriver, notificationDriver) {
        IosRuntimeBridgeHolder.delegate = bridgeDelegate
        IosNotificationDriverHolder.driver = notificationDriver
        liveActivityDriver?.setPushTokenSink(
            object : IosPushTokenSink {
                override fun onAlertToken(tokenHex: String, environment: String, topic: String) {
                    updateSkeinApnsAlertToken(tokenHex, environment, topic)
                }

                override fun onLiveActivityToken(tokenHex: String, environment: String, topic: String) {
                    updateSkeinLiveActivityToken(tokenHex, environment, topic)
                }

                override fun onLiveActivityStartToken(tokenHex: String, environment: String, topic: String) {
                    updateSkeinLiveActivityStartToken(tokenHex, environment, topic)
                }
            },
        )
        val preferences = IosAppPreferences()
        val tokenStore = IosTokenStore(tokenStoreDriver)
        val liveActivityBridge = IosLiveActivityBridge(liveActivityDriver)
        val notificationBridge = IosNotificationBridge(notificationDriver)
        val vm = SkeinAppViewModel(
            tokenStore = tokenStore,
            preferences = preferences,
            liveClientFactory = {
                if (bridgeDelegate != null && bridgeDelegate.isLinked) {
                    IosBridgeClient(bridgeDelegate)
                } else {
                    DemoPreviewBridgeClient()
                }
            },
            soundPlayer = SkeinSoundPlayer(
                initialPrefs = preferences.getSoundPrefs(),
                headlessMode = false,
            ),
            liveActivityBridge = liveActivityBridge,
            notificationBridge = notificationBridge,
            pushTokenSource = iosPushTokenSource,
        )
        viewModel = vm
        onDispose {
            liveActivityDriver?.setPushTokenSink(null)
            vm.close()
        }
    }

    val activeVm = viewModel
    if (activeVm == null) {
        Box(Modifier.fillMaxSize())
    } else {
        var notificationPrompted by remember(activeVm) { mutableStateOf(false) }
        var lastDispatchedInitialDeepLink by remember(activeVm) { mutableStateOf<String?>(null) }

        LaunchedEffect(activeVm, appearanceCallback) {
            val cb = appearanceCallback ?: return@LaunchedEffect
            activeVm.uiState
                .map { skeinColorsFor(it.theme).isDark }
                .distinctUntilChanged()
                .collect { isDark ->
                    cb.onThemeDarkChanged(isDark)
                }
        }

        LaunchedEffect(activeVm, notificationDriver) {
            val driver = notificationDriver ?: return@LaunchedEffect
            activeVm.uiState
                .map { it.liveUpdatesEnabled || it.notificationPrefs.enabled }
                .distinctUntilChanged()
                .collect { shouldPrompt ->
                    if (!notificationPrompted && shouldPrompt) {
                        notificationPrompted = true
                        runCatching {
                            driver.requestAuthorizationIfNotDetermined(
                                object : IosNotificationAuthCallback {
                                    override fun onResult(granted: Boolean) {
                                        if (granted) {
                                            runCatching { activeVm.refreshPushStatus() }
                                        }
                                    }
                                },
                            )
                        }.onFailure {
                            notificationPrompted = false
                        }
                    }
                }
        }

        DisposableEffect(activeVm) {
            val observer = NSNotificationCenter.defaultCenter.addObserverForName(
                UIApplicationDidReceiveMemoryWarningNotification,
                `object` = null,
                queue = NSOperationQueue.mainQueue,
            ) { _ ->
                runCatching { clearAllMobileUiCaches() }
                activeVm.onMemoryPressure(severe = true)
            }
            onDispose {
                NSNotificationCenter.defaultCenter.removeObserver(observer)
            }
        }

        LaunchedEffect(activeVm, initialDeepLink) {
            val normalized = initialDeepLink?.trim().orEmpty()
            if (normalized.isNotEmpty() && normalized != lastDispatchedInitialDeepLink) {
                lastDispatchedInitialDeepLink = normalized
                coldStartDeepLinkLock.withLock {
                    if (pendingColdStartDeepLink == normalized) {
                        pendingColdStartDeepLink = null
                    }
                }
                activeVm.handleDeepLink(normalized)
            }
        }

        LaunchedEffect(activeVm) {
            val pending = coldStartDeepLinkLock.withLock {
                val value = pendingColdStartDeepLink
                pendingColdStartDeepLink = null
                value
            }
            if (!pending.isNullOrBlank() && pending != lastDispatchedInitialDeepLink) {
                lastDispatchedInitialDeepLink = pending
                activeVm.handleDeepLink(pending)
            }
            iosDeepLinkEvents.collect { url ->
                activeVm.handleDeepLink(url)
            }
        }

        LaunchedEffect(activeVm) {
            iosBackgroundEvents.collect {
                activeVm.setAppInForeground(false)
            }
        }

        LaunchedEffect(activeVm) {
            iosForegroundEvents.collect {
                activeVm.setAppInForeground(true)
                activeVm.onAppForeground()
            }
        }

        LaunchedEffect(activeVm) {
            iosNetworkEvents.collect {
                activeVm.onNetworkAvailable()
            }
        }

        val nativeTabBarHost = remember(nativeTabBarDriver) {
            nativeTabBarDriver?.takeIf { it.isSupported }?.let(::IosNativeBottomTabBarHostAdapter)
        }

        CompositionLocalProvider(LocalNativeBottomTabBarHost provides nativeTabBarHost) {
            SkeinAppRoot(viewModel = activeVm)
        }
    }
}
