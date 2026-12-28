package io.github.xinghe98.skein

import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.ExperimentalComposeUiApi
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
import io.github.xinghe98.skein.platform.ProjectIconBitmapCache
import io.github.xinghe98.skein.platform.WorkspaceImageBitmapCache
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.security.IosTokenStore
import io.github.xinghe98.skein.state.IosAppPreferences
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.ui.SkeinAppRoot
import io.github.xinghe98.skein.ui.theme.skeinColorsFor
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import platform.Foundation.NSNotificationCenter
import platform.Foundation.NSOperationQueue
import platform.UIKit.UIApplicationDidReceiveMemoryWarningNotification
import platform.UIKit.UIViewController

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

@OptIn(ExperimentalComposeUiApi::class)
fun SkeinRootViewController(
    bridgeDelegate: IosNativeBridgeDelegate? = null,
    tokenStoreDriver: IosTokenStoreDriver? = null,
    liveActivityDriver: IosLiveActivityDriver? = null,
    notificationDriver: IosNotificationDriver? = null,
    initialDeepLink: String? = null,
    appearanceCallback: IosAppearanceCallback? = null,
): UIViewController = ComposeUIViewController(
    configure = {
        parallelRendering = true
    },
) {
    val viewModel = remember(bridgeDelegate, tokenStoreDriver, liveActivityDriver, notificationDriver) {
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
        SkeinAppViewModel(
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
    }

    var notificationPrompted by remember(viewModel) { mutableStateOf(false) }
    var lastDispatchedInitialDeepLink by remember(viewModel) { mutableStateOf<String?>(null) }

    LaunchedEffect(viewModel, appearanceCallback) {
        val cb = appearanceCallback ?: return@LaunchedEffect
        viewModel.uiState
            .map { skeinColorsFor(it.theme).isDark }
            .distinctUntilChanged()
            .collect { isDark ->
                cb.onThemeDarkChanged(isDark)
            }
    }

    LaunchedEffect(viewModel, notificationDriver) {
        val driver = notificationDriver ?: return@LaunchedEffect
        viewModel.uiState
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
                                        runCatching { viewModel.refreshPushStatus() }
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

    DisposableEffect(Unit) {
        val observer = NSNotificationCenter.defaultCenter.addObserverForName(
            UIApplicationDidReceiveMemoryWarningNotification,
            `object` = null,
            queue = NSOperationQueue.mainQueue,
        ) { _ ->
            WorkspaceImageBitmapCache.clear()
            ProjectIconBitmapCache.clear()
        }
        onDispose {
            NSNotificationCenter.defaultCenter.removeObserver(observer)
        }
    }

    DisposableEffect(viewModel, liveActivityDriver) {
        onDispose {
            liveActivityDriver?.setPushTokenSink(null)
            viewModel.close()
        }
    }

    LaunchedEffect(viewModel, initialDeepLink) {
        val normalized = initialDeepLink?.trim().orEmpty()
        if (normalized.isNotEmpty() && normalized != lastDispatchedInitialDeepLink) {
            lastDispatchedInitialDeepLink = normalized
            coldStartDeepLinkLock.withLock {
                if (pendingColdStartDeepLink == normalized) {
                    pendingColdStartDeepLink = null
                }
            }
            viewModel.handleDeepLink(normalized)
        }
    }

    LaunchedEffect(viewModel) {
        val pending = coldStartDeepLinkLock.withLock {
            val value = pendingColdStartDeepLink
            pendingColdStartDeepLink = null
            value
        }
        if (!pending.isNullOrBlank() && pending != lastDispatchedInitialDeepLink) {
            lastDispatchedInitialDeepLink = pending
            viewModel.handleDeepLink(pending)
        }
        iosDeepLinkEvents.collect { url ->
            viewModel.handleDeepLink(url)
        }
    }

    LaunchedEffect(viewModel) {
        iosBackgroundEvents.collect {
            viewModel.setAppInForeground(false)
        }
    }

    LaunchedEffect(viewModel) {
        iosForegroundEvents.collect {
            viewModel.setAppInForeground(true)
            viewModel.onAppForeground()
        }
    }

    LaunchedEffect(viewModel) {
        iosNetworkEvents.collect {
            viewModel.onNetworkAvailable()
        }
    }

    SkeinAppRoot(viewModel = viewModel)
}
