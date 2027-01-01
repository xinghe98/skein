package io.github.xinghe98.skein

import android.app.Application
import android.app.KeyguardManager
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.os.Build
import android.os.PowerManager
import android.os.SystemClock
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicInteger
import java.util.concurrent.atomic.AtomicLong
import androidx.appcompat.app.AppCompatDelegate
import androidx.core.content.ContextCompat
import androidx.core.os.LocaleListCompat
import io.github.xinghe98.skein.audio.SkeinSoundPlayer
import io.github.xinghe98.skein.bridge.AndroidConnectionKeepAliveBridge
import io.github.xinghe98.skein.bridge.AndroidFluidCloudNotifier
import io.github.xinghe98.skein.bridge.AndroidLiveActivityBridge
import io.github.xinghe98.skein.bridge.AndroidNotificationBridge
import io.github.xinghe98.skein.bridge.AndroidPushTokenStore
import io.github.xinghe98.skein.bridge.MutablePushTokenSource
import io.github.xinghe98.skein.bridge.SkeinPushReceiver
import io.github.xinghe98.skein.bridge.shouldApplyModerateMemoryTrim
import io.github.xinghe98.skein.bridge.shouldSeverelyTrimOnLevel
import io.github.xinghe98.skein.bridge.shouldWakeNetworkForPush
import io.github.xinghe98.skein.platform.ProjectIconBitmapCache
import io.github.xinghe98.skein.platform.WorkspaceImageBitmapCache
import io.github.xinghe98.skein.security.KeystoreTokenStore
import io.github.xinghe98.skein.security.TokenStore
import io.github.xinghe98.skein.state.AppLanguage
import io.github.xinghe98.skein.state.AppPreferences
import io.github.xinghe98.skein.state.SharedPreferencesAppPreferences
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.ui.clearAllMobileUiCaches

class SkeinApplication : Application() {
    lateinit var tokenStore: TokenStore
        private set

    lateinit var appPreferences: AppPreferences
        private set

    lateinit var liveActivityBridge: AndroidLiveActivityBridge
        private set

    lateinit var connectionKeepAliveBridge: AndroidConnectionKeepAliveBridge
        private set

    lateinit var notificationBridge: AndroidNotificationBridge
        private set

    lateinit var pushTokenSource: MutablePushTokenSource
        private set

    lateinit var appViewModel: SkeinAppViewModel
        private set

    private var networkCallback: ConnectivityManager.NetworkCallback? = null
    private var vpnNetworkCallback: ConnectivityManager.NetworkCallback? = null
    private var powerScreenReceiver: BroadcastReceiver? = null
    private val lastNetworkResumeElapsedMs = AtomicLong(0L)
    private val lastForegroundResumeElapsedMs = AtomicLong(0L)
    private val startedActivityCount = AtomicInteger(0)

    @Volatile
    private var wasInBackground: Boolean = false

    @Volatile
    private var deferredUnlockResumePending: Boolean = false

    override fun onCreate() {
        super.onCreate()
        tokenStore = KeystoreTokenStore(this)
        appPreferences = SharedPreferencesAppPreferences(this)
        liveActivityBridge = AndroidLiveActivityBridge(
            renderer = AndroidFluidCloudNotifier(this),
        )
        AndroidLiveActivityBridge.setActiveInstance(liveActivityBridge)
        liveActivityBridge.setEnabled(appPreferences.isLiveUpdatesEnabled())
        connectionKeepAliveBridge = AndroidConnectionKeepAliveBridge(this)
        AndroidConnectionKeepAliveBridge.setActiveInstance(connectionKeepAliveBridge)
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
            backgroundKeepAliveBridge = connectionKeepAliveBridge,
        )
        SkeinPushReceiver.registerActiveRuntime(
            notificationBridge = notificationBridge,
            pushTokenSource = pushTokenSource,
            onWakeNetwork = {
                // Route push wake through the same debounced network-resume gate as OS callbacks.
                wakeForPushIfNeeded()
            },
        )
        registerNetworkMonitor()
        registerPowerAndScreenMonitor()
    }

    /**
     * Tracks foreground transitions at the Application level so screen-off / screen-on recovery
     * still triggers even when Android destroys and recreates `MainActivity` while locked.
     */
    fun onMainActivityStarted() {
        val prevCount = startedActivityCount.getAndIncrement()
        appViewModel.setAppInForeground(true)
        liveActivityBridge.onNotificationTapped()
        liveActivityBridge.resyncIfActive()
        if (prevCount == 0 && wasInBackground) {
            wasInBackground = false
            if (isKeyguardCurrentlyLocked()) {
                deferredUnlockResumePending = true
            }
            triggerForegroundResumeDebounced()
        }
    }

    fun onMainActivityResumed() {
        if (deferredUnlockResumePending && !isKeyguardCurrentlyLocked()) {
            deferredUnlockResumePending = false
            triggerForegroundResumeDebounced()
        }
    }

    fun onMainActivityStopped() {
        val remaining = startedActivityCount.decrementAndGet().coerceAtLeast(0)
        if (remaining == 0) {
            startedActivityCount.set(0)
            wasInBackground = true
            appViewModel.setAppInForeground(false)
        }
    }

    private fun isKeyguardCurrentlyLocked(): Boolean = try {
        getSystemService(KeyguardManager::class.java)?.isKeyguardLocked == true
    } catch (_: Throwable) {
        false
    }

    private fun triggerForegroundResumeDebounced() {
        while (true) {
            val now = SystemClock.elapsedRealtime()
            val prev = lastForegroundResumeElapsedMs.get()
            if (prev != 0L && now - prev < FOREGROUND_RESUME_DEBOUNCE_MS) {
                return
            }
            if (lastForegroundResumeElapsedMs.compareAndSet(prev, now)) {
                ContextCompat.getMainExecutor(this@SkeinApplication).execute {
                    appViewModel.onAppForeground()
                }
                return
            }
        }
    }

    /**
     * Push data messages share the 600ms debounced network-resume gate used by OS callbacks.
     * When every configured host is already live and none is reconnecting, skip the resume so a
     * background push does not churn sockets or cancel Go's in-flight auto-reconnect. Any host
     * that is not live still wakes the gate.
     */
    private fun wakeForPushIfNeeded() {
        ContextCompat.getMainExecutor(this@SkeinApplication).execute {
            if (!::appViewModel.isInitialized) return@execute
            val hosts = appViewModel.uiState.value.hosts
            val shouldWake = shouldWakeNetworkForPush(
                hasHosts = hosts.isNotEmpty(),
                allHostsLive = hosts.isNotEmpty() && hosts.all { it.isLive },
                anyReconnecting = hosts.any { it.isConnectingOrSyncing },
            )
            if (!shouldWake) return@execute
            triggerNetworkResumeDebounced()
        }
    }

    @Suppress("DEPRECATION")
    override fun onTrimMemory(level: Int) {
        super.onTrimMemory(level)
        when {
            shouldSeverelyTrimOnLevel(level) -> {
                runCatching { clearAllMobileUiCaches() }
                if (::appViewModel.isInitialized) {
                    appViewModel.onMemoryPressure(severe = true)
                }
            }
            shouldApplyModerateMemoryTrim(level) -> {
                WorkspaceImageBitmapCache.trimToMaxBytes(16L * 1024L * 1024L)
                ProjectIconBitmapCache.trimToMaxBytes(4L * 1024L * 1024L)
                if (::appViewModel.isInitialized) {
                    appViewModel.onMemoryPressure(severe = false)
                }
            }
        }
    }

    override fun onLowMemory() {
        super.onLowMemory()
        runCatching { clearAllMobileUiCaches() }
        if (::appViewModel.isInitialized) {
            appViewModel.onMemoryPressure(severe = true)
        }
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

    private fun registerPowerAndScreenMonitor() {
        val receiver = object : BroadcastReceiver() {
            override fun onReceive(context: Context?, intent: Intent?) {
                val action = intent?.action ?: return
                when (action) {
                    Intent.ACTION_USER_PRESENT -> {
                        // Screen unlocked past keyguard: Android lifts lockscreen/UID network
                        // restrictions here, often after MainActivity.onStart() already fired.
                        deferredUnlockResumePending = false
                        if (startedActivityCount.get() > 0) {
                            triggerForegroundResumeDebounced()
                        } else {
                            triggerNetworkResumeDebounced()
                        }
                    }
                    Intent.ACTION_SCREEN_ON -> {
                        if (startedActivityCount.get() > 0 && !isKeyguardCurrentlyLocked()) {
                            triggerForegroundResumeDebounced()
                        }
                    }
                    PowerManager.ACTION_DEVICE_IDLE_MODE_CHANGED -> {
                        val pm = getSystemService(PowerManager::class.java)
                        if (pm != null && !pm.isDeviceIdleMode) {
                            // Exited Deep Doze or entered a Doze maintenance window.
                            triggerNetworkResumeDebounced()
                        }
                    }
                }
            }
        }
        val filter = IntentFilter().apply {
            addAction(Intent.ACTION_USER_PRESENT)
            addAction(Intent.ACTION_SCREEN_ON)
            addAction(PowerManager.ACTION_DEVICE_IDLE_MODE_CHANGED)
        }
        try {
            ContextCompat.registerReceiver(this, receiver, filter, ContextCompat.RECEIVER_NOT_EXPORTED)
            powerScreenReceiver = receiver
        } catch (_: Throwable) {
            // Best-effort monitor; Activity lifecycle and ConnectivityManager still recover.
        }
    }

    private fun vpnLinkSignature(linkProperties: LinkProperties): String {
        val iface = linkProperties.interfaceName.orEmpty()
        val addresses = linkProperties.linkAddresses
            .map { linkAddress ->
                val host = linkAddress.address?.hostAddress.orEmpty()
                "$host/${linkAddress.prefixLength}"
            }
            .sorted()
            .joinToString(",")
        return "$iface|$addresses"
    }

    private fun registerNetworkMonitor() {
        val cm = getSystemService(ConnectivityManager::class.java) ?: return
        val cb = object : ConnectivityManager.NetworkCallback() {
            @Volatile
            private var lastNetworkHandle: Long = -1L

            @Volatile
            private var sawNetworkLoss: Boolean = false

            @Volatile
            private var sawNetworkBlocked: Boolean = false

            @Volatile
            private var lastHasVpn: Boolean? = null

            @Volatile
            private var lastNotSuspended: Boolean? = null

            @Volatile
            private var lastValidated: Boolean? = null

            override fun onAvailable(network: Network) {
                val handle = network.networkHandle
                val prev = lastNetworkHandle
                lastNetworkHandle = handle
                if (prev == -1L && !sawNetworkLoss && !sawNetworkBlocked) {
                    // Initial default-network registration on cold launch.
                    return
                }
                if (handle != prev || sawNetworkLoss || sawNetworkBlocked) {
                    sawNetworkLoss = false
                    sawNetworkBlocked = false
                    triggerNetworkResumeDebounced()
                }
            }

            override fun onCapabilitiesChanged(network: Network, networkCapabilities: NetworkCapabilities) {
                val hasVpn = networkCapabilities.hasTransport(NetworkCapabilities.TRANSPORT_VPN)
                val prevVpn = lastHasVpn
                lastHasVpn = hasVpn
                if (prevVpn != null && prevVpn != hasVpn) {
                    sawNetworkLoss = false
                    sawNetworkBlocked = false
                    lastNetworkHandle = network.networkHandle
                    triggerNetworkResumeDebounced()
                    return
                }

                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
                    val notSuspended = networkCapabilities.hasCapability(
                        NetworkCapabilities.NET_CAPABILITY_NOT_SUSPENDED,
                    )
                    val prevNotSuspended = lastNotSuspended
                    lastNotSuspended = notSuspended
                    if (prevNotSuspended == false && notSuspended) {
                        sawNetworkLoss = false
                        sawNetworkBlocked = false
                        lastNetworkHandle = network.networkHandle
                        triggerNetworkResumeDebounced()
                        return
                    }
                }

                val validated = networkCapabilities.hasCapability(
                    NetworkCapabilities.NET_CAPABILITY_VALIDATED,
                )
                val prevValidated = lastValidated
                lastValidated = validated
                if ((sawNetworkLoss || sawNetworkBlocked || prevValidated == false) && validated) {
                    sawNetworkLoss = false
                    sawNetworkBlocked = false
                    lastNetworkHandle = network.networkHandle
                    triggerNetworkResumeDebounced()
                }
            }

            override fun onBlockedStatusChanged(network: Network, blocked: Boolean) {
                if (blocked) {
                    sawNetworkBlocked = true
                } else if (sawNetworkBlocked) {
                    sawNetworkBlocked = false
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
            private val lastVpnSignature = ConcurrentHashMap<Long, String>()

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
                val newSig = vpnLinkSignature(linkProperties)
                val prevSig = lastVpnSignature.put(handle, newSig)
                val isColdStartInitial = SystemClock.elapsedRealtime() - registeredAtMs < VPN_INITIAL_GRACE_MS
                activeVpnHandles.add(handle)
                if (isColdStartInitial) {
                    return
                }
                // DNS, MTU, and route churn keep the same address signature and must not resume.
                // The first observation only records the set; resume when interface addresses change.
                if (prevSig != null && prevSig != newSig) {
                    triggerNetworkResumeDebounced()
                }
            }

            override fun onLost(network: Network) {
                val handle = network.networkHandle
                lastVpnSignature.remove(handle)
                if (activeVpnHandles.remove(handle)) {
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
        private const val FOREGROUND_RESUME_DEBOUNCE_MS = 400L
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
