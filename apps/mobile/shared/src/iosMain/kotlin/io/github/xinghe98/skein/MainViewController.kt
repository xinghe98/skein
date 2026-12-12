package io.github.xinghe98.skein

import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.window.ComposeUIViewController
import io.github.xinghe98.skein.audio.SkeinSoundPlayer
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.IosBridgeClient
import io.github.xinghe98.skein.bridge.IosLiveActivityBridge
import io.github.xinghe98.skein.platform.IosRuntimeBridgeHolder
import io.github.xinghe98.skein.security.IosTokenStore
import io.github.xinghe98.skein.state.IosAppPreferences
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.ui.SkeinAppRoot
import kotlinx.coroutines.flow.MutableSharedFlow
import platform.UIKit.UIViewController

private val iosDeepLinkEvents = MutableSharedFlow<String>(extraBufferCapacity = 8)
private val iosForegroundEvents = MutableSharedFlow<Unit>(extraBufferCapacity = 4)

fun handleSkeinDeepLink(url: String) {
    iosDeepLinkEvents.tryEmit(url)
}

fun notifySkeinAppForeground() {
    iosForegroundEvents.tryEmit(Unit)
}

fun SkeinRootViewController(
    bridgeDelegate: IosNativeBridgeDelegate? = null,
    tokenStoreDriver: IosTokenStoreDriver? = null,
    liveActivityDriver: IosLiveActivityDriver? = null,
    initialDeepLink: String? = null,
): UIViewController = ComposeUIViewController {
    val viewModel = remember(bridgeDelegate, tokenStoreDriver, liveActivityDriver) {
        IosRuntimeBridgeHolder.delegate = bridgeDelegate
        val preferences = IosAppPreferences()
        val tokenStore = IosTokenStore(tokenStoreDriver)
        val liveActivityBridge = IosLiveActivityBridge(liveActivityDriver)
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
        )
    }

    DisposableEffect(viewModel) {
        onDispose {
            viewModel.close()
        }
    }

    LaunchedEffect(viewModel, initialDeepLink) {
        if (!initialDeepLink.isNullOrBlank()) {
            viewModel.handleDeepLink(initialDeepLink)
        }
    }

    LaunchedEffect(viewModel) {
        iosDeepLinkEvents.collect { url ->
            viewModel.handleDeepLink(url)
        }
    }

    LaunchedEffect(viewModel) {
        iosForegroundEvents.collect {
            viewModel.onAppForeground()
        }
    }

    SkeinAppRoot(viewModel = viewModel)
}
