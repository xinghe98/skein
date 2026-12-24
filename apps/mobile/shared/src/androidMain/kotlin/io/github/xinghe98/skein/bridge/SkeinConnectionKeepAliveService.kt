package io.github.xinghe98.skein.bridge

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.Uri
import android.net.wifi.WifiManager
import android.os.Build
import android.os.IBinder
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.app.ServiceCompat
import androidx.core.content.ContextCompat
import io.github.xinghe98.skein.shared.R
import java.util.Locale

/**
 * Injectable host abstraction over [SkeinConnectionKeepAliveService] so
 * [AndroidConnectionKeepAliveBridge] can be unit-tested cleanly on JVM without Robolectric.
 */
interface AndroidKeepAliveHost {
    /**
     * Ensures the silent `remoteMessaging` Foreground Service is running and displaying the
     * minimized keepalive notification for [state]. Returns false if Android 12+ rejected
     * background FGS start so the bridge retries automatically upon returning to foreground.
     */
    fun ensureForeground(state: BackgroundKeepAliveState): Boolean

    /**
     * Notifies the host whether the UI is currently foregrounded so background-only Wi-Fi locks
     * are acquired only while the screen is off / app is backgrounded.
     */
    fun setAppInForeground(inForeground: Boolean)

    /**
     * Stops the keepalive Foreground Service and cancels its silent notification immediately.
     */
    fun stopAndRemove()
}

/**
 * Silent, low-overhead Android `remoteMessaging` Foreground Service that keeps Skein's Go
 * WSS/Relay socket unfrozen during screen-off even between active agent turns so notifications
 * (approvals, input prompts, task completions, errors, peer alerts) continue to arrive reliably.
 *
 * Design invariants:
 * - Uses its own [CHANNEL_ID] (`IMPORTANCE_MIN`, silent, no status-bar icon, `VISIBILITY_SECRET`)
 *   and [NOTIFICATION_ID] (74002), completely separate from [AndroidFluidCloudNotifier] (74001)
 *   so promoted Live Updates / ColorOS Fluid Cloud cards remain untouched.
 * - Never holds a continuous CPU `PARTIAL_WAKE_LOCK` while idle (active-run wake locks stay
 *   scoped exclusively to [SkeinLiveActivityService]); holds a lightweight `WifiLock` only
 *   while backgrounded so Wi-Fi keeps the persistent tunnel responsive across screen-off.
 * - Starts while foregrounded once a non-demo host is configured and notifications or live
 *   updates are enabled, avoiding Android 12+ `ForegroundServiceStartNotAllowedException`.
 */
class SkeinConnectionKeepAliveService : Service() {

    private val wifiLockGuard = Any()
    private var wifiLock: WifiManager.WifiLock? = null

    @Volatile
    private var isInForeground: Boolean = false

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val stateSnapshot: BackgroundKeepAliveState?
        val fallbackState: BackgroundKeepAliveState?
        val appForeground: Boolean

        synchronized(stateLock) {
            startForegroundPending = false
            stateSnapshot = latestDesiredState
            fallbackState = lastStartFallbackState
            appForeground = appInForegroundFlag
        }

        if (stateSnapshot == null || !stateSnapshot.enabled) {
            if (!isInForeground) {
                // ActiveServices requires startForeground() after startForegroundService(),
                // even if stop() raced in before onStartCommand ran.
                promoteNotification(
                    buildNotification(
                        this,
                        fallbackState ?: BackgroundKeepAliveState(
                            enabled = true,
                            locale = Locale.getDefault().toLanguageTag(),
                        ),
                    ),
                )
            }
            synchronized(stateLock) {
                if (activeService === this) {
                    activeService = null
                }
            }
            stopForegroundAndRelease()
            cancelDirectNotification(this)
            stopSelfSafely()
            return START_NOT_STICKY
        }

        val promoted = promoteNotification(buildNotification(this, stateSnapshot))
        if (!promoted) {
            synchronized(stateLock) {
                if (activeService === this) {
                    activeService = null
                }
            }
            stopSelfSafely()
            return START_NOT_STICKY
        }

        var postPromotionStop = false
        var newerState: BackgroundKeepAliveState? = null
        var latestAppForeground = appForeground
        synchronized(stateLock) {
            val latest = latestDesiredState
            latestAppForeground = appInForegroundFlag
            if (latest == null || !latest.enabled) {
                postPromotionStop = true
                if (activeService === this) {
                    activeService = null
                }
            } else {
                activeService = this
                if (latest != stateSnapshot) {
                    newerState = latest
                }
            }
        }

        if (postPromotionStop) {
            stopForegroundAndRelease()
            cancelDirectNotification(this)
            stopSelfSafely()
            return START_NOT_STICKY
        }

        newerState?.let { notifyDirect(this, buildNotification(this, it)) }
        syncWifiLock(inForeground = latestAppForeground)
        return START_NOT_STICKY
    }

    override fun onTimeout(startId: Int) {
        handleForegroundTimeout(startId)
    }

    override fun onTimeout(startId: Int, fgsType: Int) {
        handleForegroundTimeout(startId)
    }

    private fun handleForegroundTimeout(startId: Int) {
        synchronized(stateLock) {
            if (activeService === this) {
                activeService = null
            }
        }
        stopForegroundAndRelease()
        AndroidConnectionKeepAliveBridge.dispatchForegroundTimeout()
        try {
            stopSelf(startId)
        } catch (_: Throwable) {
            // Ignore if service is already stopping.
        }
    }

    override fun onDestroy() {
        synchronized(stateLock) {
            if (activeService === this) {
                activeService = null
            }
        }
        releaseWifiLock()
        isInForeground = false
        super.onDestroy()
    }

    internal fun updateNotification(state: BackgroundKeepAliveState, inForeground: Boolean) {
        val notification = buildNotification(this, state)
        if (!isInForeground) {
            promoteNotification(notification)
        } else {
            notifyDirect(this, notification)
        }
        syncWifiLock(inForeground)
    }

    internal fun updateForegroundState(inForeground: Boolean) {
        if (isInForeground) {
            syncWifiLock(inForeground)
        }
    }

    internal fun removeAndStop() {
        synchronized(stateLock) {
            latestDesiredState = null
            if (activeService === this) {
                activeService = null
            }
        }
        stopForegroundAndRelease()
        cancelDirectNotification(this)
        stopSelfSafely()
    }

    private fun stopSelfSafely() {
        try {
            stopSelf()
        } catch (_: Throwable) {
            // Ignore if already stopped.
        }
    }

    private fun promoteNotification(notification: Notification): Boolean {
        val fgsType = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            ServiceInfo.FOREGROUND_SERVICE_TYPE_REMOTE_MESSAGING
        } else {
            0
        }
        return try {
            ServiceCompat.startForeground(
                this,
                NOTIFICATION_ID,
                notification,
                fgsType,
            )
            isInForeground = true
            true
        } catch (_: Throwable) {
            isInForeground = false
            false
        }
    }

    private fun stopForegroundAndRelease() {
        releaseWifiLock()
        if (isInForeground) {
            isInForeground = false
            try {
                ServiceCompat.stopForeground(this, ServiceCompat.STOP_FOREGROUND_REMOVE)
            } catch (_: Throwable) {
                // Ignore if already stopped.
            }
        }
    }

    private fun syncWifiLock(inForeground: Boolean) {
        if (inForeground) {
            releaseWifiLock()
        } else {
            acquireWifiLock()
        }
    }

    private fun acquireWifiLock() {
        synchronized(wifiLockGuard) {
            if (wifiLock?.isHeld == true) return
            try {
                val wifiMgr = applicationContext.getSystemService(Context.WIFI_SERVICE) as? WifiManager
                    ?: return
                val mode = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                    WifiManager.WIFI_MODE_FULL_LOW_LATENCY
                } else {
                    @Suppress("DEPRECATION")
                    WifiManager.WIFI_MODE_FULL_HIGH_PERF
                }
                wifiLock = wifiMgr.createWifiLock(mode, WIFI_LOCK_TAG).apply {
                    setReferenceCounted(false)
                    acquire()
                }
            } catch (_: Throwable) {
                // WifiLock is best-effort; remoteMessaging FGS already prevents process freeze.
            }
        }
    }

    private fun releaseWifiLock() {
        synchronized(wifiLockGuard) {
            try {
                if (wifiLock?.isHeld == true) {
                    wifiLock?.release()
                }
            } catch (_: Throwable) {
                // Ignore double release.
            } finally {
                wifiLock = null
            }
        }
    }

    companion object {
        const val CHANNEL_ID = "skein-background-connection"
        const val NOTIFICATION_ID = 74002
        private const val REQUEST_CODE_OPEN = 74003
        private const val ACTION_START_OR_UPDATE = "io.github.xinghe98.skein.action.KEEPALIVE_FGS_START"
        private const val WIFI_LOCK_TAG = "skein:bg-connection-wifi"

        private val stateLock = Any()
        private var activeService: SkeinConnectionKeepAliveService? = null
        private var latestDesiredState: BackgroundKeepAliveState? = null
        private var lastStartFallbackState: BackgroundKeepAliveState? = null
        private var startForegroundPending: Boolean = false
        private var appInForegroundFlag: Boolean = true

        @Volatile
        private var lastChannelLanguageKey: String? = null

        fun createHost(context: Context): AndroidKeepAliveHost {
            val appContext = context.applicationContext
            return object : AndroidKeepAliveHost {
                override fun ensureForeground(state: BackgroundKeepAliveState): Boolean {
                    val running: SkeinConnectionKeepAliveService?
                    val alreadyPending: Boolean
                    val inForeground: Boolean
                    synchronized(stateLock) {
                        lastStartFallbackState = state
                        latestDesiredState = state
                        running = activeService
                        alreadyPending = startForegroundPending
                        inForeground = appInForegroundFlag
                        if (running == null && !alreadyPending) {
                            startForegroundPending = true
                        }
                    }
                    if (running != null) {
                        running.updateNotification(state, inForeground)
                        return true
                    }
                    if (alreadyPending) {
                        return true
                    }
                    val intent = Intent(appContext, SkeinConnectionKeepAliveService::class.java).apply {
                        action = ACTION_START_OR_UPDATE
                    }
                    return try {
                        ContextCompat.startForegroundService(appContext, intent)
                        true
                    } catch (_: Throwable) {
                        synchronized(stateLock) {
                            startForegroundPending = false
                        }
                        false
                    }
                }

                override fun setAppInForeground(inForeground: Boolean) {
                    val running = synchronized(stateLock) {
                        appInForegroundFlag = inForeground
                        activeService
                    }
                    running?.updateForegroundState(inForeground)
                }

                override fun stopAndRemove() {
                    var running: SkeinConnectionKeepAliveService? = null
                    var pendingStart = false
                    synchronized(stateLock) {
                        latestDesiredState = null
                        running = activeService
                        if (running != null) {
                            activeService = null
                        }
                        pendingStart = startForegroundPending
                    }
                    if (running != null) {
                        running!!.removeAndStop()
                    } else if (!pendingStart) {
                        try {
                            appContext.stopService(
                                Intent(appContext, SkeinConnectionKeepAliveService::class.java),
                            )
                        } catch (_: Throwable) {
                            // Ignore if service was not running.
                        }
                    }
                    cancelDirectNotification(appContext)
                }
            }
        }

        internal fun formatKeepAliveCopy(state: BackgroundKeepAliveState): Pair<String, String> {
            val isZh = isChineseLiveLocale(state.locale)
            val title = when {
                state.liveHostCount > 0 ->
                    if (isZh) "Skein 后台已连接" else "Skein connected"
                state.reconnecting ->
                    if (isZh) "Skein 正在重连" else "Skein reconnecting"
                else ->
                    if (isZh) "Skein 后台通知待命" else "Skein ready for alerts"
            }
            val body = when {
                state.liveHostCount > 0 ->
                    if (isZh) {
                        "已连接 ${state.liveHostCount}/${state.totalHostCount.coerceAtLeast(state.liveHostCount)} 台主机 · 接收实时通知"
                    } else {
                        "${state.liveHostCount}/${state.totalHostCount.coerceAtLeast(state.liveHostCount)} hosts live · listening for alerts"
                    }
                state.reconnecting ->
                    if (isZh) "正在恢复与主机的加密连接…" else "Restoring encrypted host connection…"
                else ->
                    if (isZh) "保持后台连接以接收审批与完成提醒" else "Keeping connection ready for alerts and completions"
            }
            return title to body
        }

        private fun ensureKeepAliveChannel(context: Context, locale: String) {
            val isZh = isChineseLiveLocale(locale)
            val langKey = if (isZh) "zh" else "en"
            if (lastChannelLanguageKey == langKey) return
            val manager = context.applicationContext.getSystemService(NotificationManager::class.java)
                ?: return
            val channel = NotificationChannel(
                CHANNEL_ID,
                if (isZh) "后台连接保活" else "Background connection",
                NotificationManager.IMPORTANCE_MIN,
            ).apply {
                description = if (isZh) {
                    "熄屏或后台期间保持与主机的加密连接，以实时接收审批与任务通知。"
                } else {
                    "Keeps the encrypted host connection alive in the background so alerts and completions arrive promptly."
                }
                setSound(null, null)
                enableVibration(false)
                enableLights(false)
                setShowBadge(false)
                lockscreenVisibility = Notification.VISIBILITY_SECRET
            }
            manager.createNotificationChannel(channel)
            lastChannelLanguageKey = langKey
        }

        private fun buildNotification(
            context: Context,
            state: BackgroundKeepAliveState,
        ): Notification {
            val appContext = context.applicationContext
            ensureKeepAliveChannel(appContext, state.locale)
            val (title, body) = formatKeepAliveCopy(state)
            val builder = NotificationCompat.Builder(appContext, CHANNEL_ID)
                .setSmallIcon(R.drawable.ic_stat_skein)
                .setContentTitle(title)
                .setContentText(body)
                .setOngoing(true)
                .setOnlyAlertOnce(true)
                .setSilent(true)
                .setShowWhen(false)
                .setPriority(NotificationCompat.PRIORITY_MIN)
                .setCategory(NotificationCompat.CATEGORY_SERVICE)
                .setVisibility(NotificationCompat.VISIBILITY_SECRET)
                .setForegroundServiceBehavior(NotificationCompat.FOREGROUND_SERVICE_IMMEDIATE)

            buildOpenPendingIntent(appContext)?.let { builder.setContentIntent(it) }
            return builder.build()
        }

        private fun buildOpenPendingIntent(appContext: Context): PendingIntent? {
            val pm = appContext.packageManager ?: return null
            val launchComponent = pm.getLaunchIntentForPackage(appContext.packageName)?.component
            val openIntent = Intent(Intent.ACTION_VIEW, Uri.parse("skein://sessions")).apply {
                setPackage(appContext.packageName)
                if (launchComponent != null) {
                    component = launchComponent
                }
                addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP)
            }
            if (launchComponent == null && openIntent.resolveActivity(pm) == null) {
                return null
            }
            return PendingIntent.getActivity(
                appContext,
                REQUEST_CODE_OPEN,
                openIntent,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
            )
        }

        private fun notifyDirect(context: Context, notification: Notification) {
            try {
                NotificationManagerCompat.from(context.applicationContext)
                    .notify(NOTIFICATION_ID, notification)
            } catch (_: Throwable) {
                // Non-fatal if notifications are disabled or Binder fails.
            }
        }

        private fun cancelDirectNotification(context: Context) {
            try {
                NotificationManagerCompat.from(context.applicationContext)
                    .cancel(NOTIFICATION_ID)
            } catch (_: Throwable) {
                // Ignore during shutdown/tests.
            }
        }
    }
}

/**
 * Android implementation of [BackgroundKeepAliveBridge] managing [SkeinConnectionKeepAliveService].
 */
class AndroidConnectionKeepAliveBridge(
    private val host: AndroidKeepAliveHost,
) : BackgroundKeepAliveBridge {

    constructor(context: Context) : this(SkeinConnectionKeepAliveService.createHost(context))

    private val lock = Any()
    private var lastDesiredState: BackgroundKeepAliveState? = null
    private var inForeground: Boolean = true
    private var serviceActive: Boolean = false
    private var pendingForegroundPromotion: Boolean = false

    override fun sync(state: BackgroundKeepAliveState) {
        synchronized(lock) {
            if (!state.enabled) {
                val shouldStop = serviceActive || pendingForegroundPromotion || lastDesiredState?.enabled == true
                lastDesiredState = state
                serviceActive = false
                pendingForegroundPromotion = false
                if (shouldStop) {
                    host.stopAndRemove()
                }
                return
            }

            if (serviceActive && !pendingForegroundPromotion && lastDesiredState == state) {
                return
            }
            lastDesiredState = state
            val started = host.ensureForeground(state)
            serviceActive = started
            pendingForegroundPromotion = !started
        }
    }

    override fun setAppInForeground(inForeground: Boolean) {
        synchronized(lock) {
            this.inForeground = inForeground
            host.setAppInForeground(inForeground)
            if (inForeground && pendingForegroundPromotion) {
                val desired = lastDesiredState
                if (desired != null && desired.enabled) {
                    val started = host.ensureForeground(desired)
                    serviceActive = started
                    pendingForegroundPromotion = !started
                } else {
                    pendingForegroundPromotion = false
                }
            }
        }
    }

    override fun stop() {
        synchronized(lock) {
            lastDesiredState = null
            serviceActive = false
            pendingForegroundPromotion = false
            host.stopAndRemove()
        }
    }

    fun onForegroundServiceTimeout() {
        synchronized(lock) {
            serviceActive = false
            if (lastDesiredState?.enabled == true) {
                pendingForegroundPromotion = true
            }
        }
    }

    companion object {
        @Volatile
        private var activeInstance: AndroidConnectionKeepAliveBridge? = null

        fun setActiveInstance(instance: AndroidConnectionKeepAliveBridge?) {
            activeInstance = instance
        }

        fun dispatchForegroundTimeout() {
            activeInstance?.onForegroundServiceTimeout()
        }
    }
}
