package io.github.xinghe98.skein

import android.app.Application
import android.content.ComponentCallbacks2
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.os.SystemClock
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicLong
import androidx.appcompat.app.AppCompatDelegate
import androidx.core.content.ContextCompat
import androidx.core.os.LocaleListCompat
import io.github.xinghe98.skein.audio.SkeinSoundPlayer
import io.github.xinghe98.skein.bridge.AndroidFluidCloudNotifier
import io.github.xinghe98.skein.bridge.AndroidLiveActivityBridge
import io.github.xinghe98.skein.bridge.AndroidNotificationBridge
import io.github.xinghe98.skein.bridge.AndroidPushTokenStore
import io.github.xinghe98.skein.bridge.MutablePushTokenSource
import io.github.xinghe98.skein.bridge.SkeinPushReceiver
import io.github.xinghe98.skein.platform.ProjectIconBitmapCache
import io.github.xinghe98.skein.platform.WorkspaceImageBitmapCache
import io.github.xinghe98.skein.security.KeystoreTokenStore
import io.github.xinghe98.skein.security.TokenStore
import io.github.xinghe98.skein.state.AppLanguage
import io.github.xinghe98.skein.state.AppPreferences
import io.github.xinghe98.skein.state.SharedPreferencesAppPreferences
import io.github.xinghe98.skein.state.SkeinAppViewModel

class SkeinApplication : Application() {
    lateinit var tokenStore: TokenStore
        private set

    lateinit var appPreferences: AppPreferences
        private set

    lateinit var liveActivityBridge: AndroidLiveActivityBridge
        private set

    lateinit var notificationBridge: AndroidNotificationBridge
        private set

    lateinit var pushTokenSource: MutablePushTokenSource
        private set

    lateinit var appViewModel: SkeinAppViewModel
        private set

    private var networkCallback: ConnectivityManager.NetworkCallback? = null
    private var vpnNetworkCallback: ConnectivityManager.NetworkCallback? = null
    private val lastNetworkResumeElapsedMs = AtomicLong(0L)

    override fun onCreate() {
        super.onCreate()
        tokenStore = KeystoreTokenStore(this)
        appPreferences = SharedPreferencesAppPreferences(this)
        liveActivityBridge = AndroidLiveActivityBridge(
            renderer = AndroidFluidCloudNotifier(this),
        )
        AndroidLiveActivityBridge.setActiveInstance(liveActivityBridge)
        liveActivityBridge.setEnabled(appPreferences.isLiveUpdatesEnabled())
        notificationBridge = AndroidNotificationBridge(this)
        AndroidNotificationBridge.setActiveInstance(notificationBridge)
        val pushTokenStore = AndroidPushTokenStore(this)
        pushTokenSource = MutablePushTokenSource(
            initial = pushTokenStore.load(),
            onRefreshRequested = {
                val stored = pushTokenStore.load()
                if (stored.hasAnyToken) {
                    pushTokenSource.update { stored }
                }
            },
        )
        applyAppLocale(appPreferences.getLanguage())
        appViewModel = SkeinAppViewModel(
            tokenStore = tokenStore,
            preferences = appPreferences,
            onLocaleApplied = { lang -> applyAppLocale(lang) },
            soundPlayer = SkeinSoundPlayer(
                initialPrefs = appPreferences.getSoundPrefs(),
                headlessMode = false,
            ),
            liveActivityBridge = liveActivityBridge,
            notificationBridge = notificationBridge,
            pushTokenSource = pushTokenSource,
        )
        SkeinPushReceiver.registerActiveRuntime(
            notificationBridge = notificationBridge,
            pushTokenSource = pushTokenSource,
            onWakeNetwork = {
                ContextCompat.getMainExecutor(this@SkeinApplication).execute {
                    appViewModel.onNetworkAvailable()
                }
            },
        )
        registerNetworkMonitor()
    }

    @Suppress("DEPRECATION")
    override fun onTrimMemory(level: Int) {
        super.onTrimMemory(level)
        when {
            level >= ComponentCallbacks2.TRIM_MEMORY_RUNNING_LOW ||
                level >= ComponentCallbacks2.TRIM_MEMORY_UI_HIDDEN -> {
                WorkspaceImageBitmapCache.clear()
                ProjectIconBitmapCache.clear()
            }
            level >= ComponentCallbacks2.TRIM_MEMORY_RUNNING_MODERATE -> {
                WorkspaceImageBitmapCache.trimToMaxBytes(16L * 1024L * 1024L)
            }
        }
    }

    override fun onLowMemory() {
        super.onLowMemory()
        WorkspaceImageBitmapCache.clear()
        ProjectIconBitmapCache.clear()
    }

    private fun triggerNetworkResumeDebounced() {
        while (true) {
            val now = SystemClock.elapsedRealtime()
            val prev = lastNetworkResumeElapsedMs.get()
            if (prev != 0L && now - prev < NETWORK_RESUME_DEBOUNCE_MS) {
                return
            }
            if (lastNetworkResumeElapsedMs.compareAndSet(prev, now)) {
                ContextCompat.getMainExecutor(this@SkeinApplication).execute {
                    appViewModel.onNetworkAvailable()
                }
                return
            }
        }
    }

    private fun registerNetworkMonitor() {
        val cm = getSystemService(ConnectivityManager::class.java) ?: return
        val cb = object : ConnectivityManager.NetworkCallback() {
            @Volatile
            private var lastNetworkHandle: Long = -1L

            @Volatile
            private var sawNetworkLoss: Boolean = false

            @Volatile
            private var lastHasVpn: Boolean? = null

            override fun onAvailable(network: Network) {
                val handle = network.networkHandle
                val prev = lastNetworkHandle
                lastNetworkHandle = handle
                if (prev == -1L && !sawNetworkLoss) {
                    // Initial default-network registration on cold launch.
                    return
                }
                if (handle != prev || sawNetworkLoss) {
                    sawNetworkLoss = false
                    triggerNetworkResumeDebounced()
                }
            }

            override fun onCapabilitiesChanged(network: Network, networkCapabilities: NetworkCapabilities) {
                val hasVpn = networkCapabilities.hasTransport(NetworkCapabilities.TRANSPORT_VPN)
                val prevVpn = lastHasVpn
                lastHasVpn = hasVpn
                if (prevVpn != null && prevVpn != hasVpn) {
                    sawNetworkLoss = false
                    lastNetworkHandle = network.networkHandle
                    triggerNetworkResumeDebounced()
                    return
                }
                if (sawNetworkLoss && networkCapabilities.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED)) {
                    sawNetworkLoss = false
                    lastNetworkHandle = network.networkHandle
                    triggerNetworkResumeDebounced()
                }
            }

            override fun onLost(network: Network) {
                if (network.networkHandle == lastNetworkHandle) {
                    sawNetworkLoss = true
                }
            }
        }
        try {
            cm.registerDefaultNetworkCallback(cb)
            networkCallback = cb
        } catch (_: Throwable) {
            // Best-effort network monitor; foreground resume still triggers recovery.
        }

        // Dedicated VPN monitor so split-tunnel intranet VPNs (which do NOT change Android's
        // default network) immediately wake up reconnect/candidate racing on connect/disconnect.
        val vpnRequest = NetworkRequest.Builder()
            .addTransportType(NetworkCapabilities.TRANSPORT_VPN)
            .removeCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)
            .build()
        val registeredAtMs = SystemClock.elapsedRealtime()
        val vpnCb = object : ConnectivityManager.NetworkCallback() {
            private val activeVpnHandles = ConcurrentHashMap.newKeySet<Long>()

            override fun onAvailable(network: Network) {
                val handle = network.networkHandle
                val isColdStartInitial = SystemClock.elapsedRealtime() - registeredAtMs < VPN_INITIAL_GRACE_MS &&
                    activeVpnHandles.isEmpty()
                val added = activeVpnHandles.add(handle)
                if (isColdStartInitial) {
                    return
                }
                if (added) {
                    triggerNetworkResumeDebounced()
                }
            }

            override fun onLinkPropertiesChanged(network: Network, linkProperties: LinkProperties) {
                val handle = network.networkHandle
                val isColdStartInitial = SystemClock.elapsedRealtime() - registeredAtMs < VPN_INITIAL_GRACE_MS
                activeVpnHandles.add(handle)
                if (isColdStartInitial) {
                    return
                }
                triggerNetworkResumeDebounced()
            }

            override fun onLost(network: Network) {
                if (activeVpnHandles.remove(network.networkHandle)) {
                    triggerNetworkResumeDebounced()
                }
            }
        }
        try {
            cm.registerNetworkCallback(vpnRequest, vpnCb)
            vpnNetworkCallback = vpnCb
        } catch (_: Throwable) {
            // Best-effort VPN monitor; default callback and foreground resume still trigger recovery.
        }
    }

    companion object {
        private const val NETWORK_RESUME_DEBOUNCE_MS = 600L
        private const val VPN_INITIAL_GRACE_MS = 500L

        fun applyAppLocale(language: AppLanguage) {
            val locales = when (language) {
                AppLanguage.AUTO -> LocaleListCompat.getEmptyLocaleList()
                AppLanguage.EN_US -> LocaleListCompat.forLanguageTags("en-US")
                AppLanguage.ZH_CN -> LocaleListCompat.forLanguageTags("zh-CN")
            }
            runCatching { AppCompatDelegate.setApplicationLocales(locales) }
        }
    }
}
