package io.github.xinghe98.skein.bridge

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.SystemClock
import android.os.Build
import android.os.IBinder
import android.os.PowerManager
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.app.ServiceCompat
import androidx.core.content.ContextCompat
import io.github.xinghe98.skein.shared.R
import java.util.Locale

/**
 * Abstraction over Android Foreground Service hosting for the Live Updates / Fluid Cloud
 * notification so [AndroidFluidCloudNotifier] can be unit-tested on JVM without Robolectric.
 */
interface AndroidForegroundHost {
    /**
     * Ensures the process is elevated to Foreground Service priority displaying [notification]
     * under [AndroidFluidCloudNotifier.NOTIFICATION_ID]. Returns true if foreground hosting is
     * active or start was dispatched; returns false if the OS blocked background FGS start so the
     * caller should fall back to standard notification posting and retry when foregrounded.
     */
    fun ensureForeground(notification: Notification): Boolean

    /**
     * Detaches the Foreground Service while keeping [notification] visible as a non-ongoing
     * terminal card (e.g., completed/failed run summary) and stops the service to save battery.
     */
    fun detachForeground(notification: Notification)

    /**
     * Stops the Foreground Service and removes its notification immediately.
     */
    fun stopAndRemove()
}

/**
 * True only when a partial wake lock is still held and the last acquire is at least
 * [minIntervalMs] old. An unheld lock, or one acquired recently, must not be reset.
 */
internal fun shouldRefreshWakeLock(
    lastAcquireElapsedMs: Long,
    nowElapsedMs: Long,
    minIntervalMs: Long,
    isHeld: Boolean,
): Boolean {
    if (!isHeld) return false
    if (lastAcquireElapsedMs <= 0L) return true
    return nowElapsedMs - lastAcquireElapsedMs >= minIntervalMs
}

/**
 * Lean Android Foreground Service (`remoteMessaging`) that hosts the active Live Updates /
 * ColorOS Fluid Cloud notification itself (same [AndroidFluidCloudNotifier.NOTIFICATION_ID],
 * zero duplicate notifications).
 *
 * While an agent run is ongoing, keeping this service in foreground prevents Android 14-16
 * Cached App Freezer and ColorOS Hans/Athena from freezing the process and dropping the Go
 * WSS/Relay socket in the background, ensuring Live Activity stays accurate in real time.
 *
 * The moment the run finishes (terminal card) or is dismissed, the service detaches/stops
 * and releases its partial wake lock so idle battery impact is zero. Wi-Fi power-save stays
 * available; the connection keepalive service owns the only transient reconnect WifiLock.
 */
class SkeinLiveActivityService : Service() {

    private val keepAliveLockGuard = Any()
    private var wakeLock: PowerManager.WakeLock? = null
    private var lastWakeLockAcquireElapsedMs: Long = 0L

    @Volatile
    private var isInForeground: Boolean = false

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val ongoingNotification: Notification?
        val fallbackNotification: Notification?
        val pendingTerminal: Notification?

        synchronized(stateLock) {
            startForegroundPending = false
            ongoingNotification = latestOngoingNotification
            fallbackNotification = lastStartFallbackNotification
            pendingTerminal = if (ongoingNotification == null) {
                val term = pendingTerminalAfterStop
                pendingTerminalAfterStop = null
                term
            } else {
                null
            }
        }

        if (ongoingNotification == null) {
            if (!isInForeground) {
                // Android ActiveServices strictly requires startForeground() once
                // startForegroundService() succeeds, even when stopping immediately.
                promoteNotification(fallbackNotification ?: buildMinimalFallbackNotification())
            }
            synchronized(stateLock) {
                if (activeService === this) {
                    activeService = null
                }
            }
            if (pendingTerminal != null) {
                stopForegroundAndRelease(removeNotification = false)
                notifyDirect(this, pendingTerminal)
            } else {
                stopForegroundAndRelease(removeNotification = true)
                cancelDirectNotifications(this)
            }
            stopSelfSafely()
            return START_NOT_STICKY
        }

        val promoted = promoteNotification(ongoingNotification)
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
        var postPromotionTerminal: Notification? = null
        var newerOngoing: Notification? = null
        synchronized(stateLock) {
            val latest = latestOngoingNotification
            if (latest == null) {
                postPromotionStop = true
                postPromotionTerminal = pendingTerminalAfterStop
                pendingTerminalAfterStop = null
                if (activeService === this) {
                    activeService = null
                }
            } else {
                activeService = this
                if (latest !== ongoingNotification) {
                    newerOngoing = latest
                }
            }
        }

        if (postPromotionStop) {
            val terminal = postPromotionTerminal
            if (terminal != null) {
                stopForegroundAndRelease(removeNotification = false)
                notifyDirect(this, terminal)
            } else {
                stopForegroundAndRelease(removeNotification = true)
                cancelDirectNotifications(this)
            }
            stopSelfSafely()
            return START_NOT_STICKY
        }

        val updatedOngoing = newerOngoing
        if (updatedOngoing != null) {
            notifyDirect(this, updatedOngoing)
        }
        acquireKeepAliveLocks()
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
        stopForegroundAndRelease(removeNotification = false)
        AndroidLiveActivityBridge.dispatchForegroundTimeout()
        try {
            stopSelf(startId)
        } catch (_: Throwable) {
            // Ignore if service was already stopping.
        }
    }

    override fun onDestroy() {
        synchronized(stateLock) {
            if (activeService === this) {
                activeService = null
            }
        }
        releaseKeepAliveLocks()
        isInForeground = false
        super.onDestroy()
    }

    internal fun updateOngoingNotification(notification: Notification) {
        if (!isInForeground) {
            promoteNotification(notification)
        } else {
            notifyDirect(this, notification)
        }
        refreshWakeLockTimeout()
    }

    internal fun detachAndStop(terminalNotification: Notification) {
        synchronized(stateLock) {
            latestOngoingNotification = null
            if (activeService === this) {
                activeService = null
            }
        }
        stopForegroundAndRelease(removeNotification = false)
        notifyDirect(this, terminalNotification)
        stopSelfSafely()
    }

    internal fun removeAndStop() {
        synchronized(stateLock) {
            latestOngoingNotification = null
            if (activeService === this) {
                activeService = null
            }
        }
        stopForegroundAndRelease(removeNotification = true)
        cancelDirectNotifications(this)
        stopSelfSafely()
    }

    private fun stopSelfSafely() {
        try {
            stopSelf()
        } catch (_: Throwable) {
            // Ignore if service was already stopped.
        }
    }

    private fun buildMinimalFallbackNotification(): Notification {
        try {
            val manager = getSystemService(NotificationManager::class.java)
            if (manager != null && manager.getNotificationChannel(AndroidFluidCloudNotifier.CHANNEL_ID) == null) {
                val isZh = isChineseLiveLocale(Locale.getDefault().toLanguageTag())
                val channelName = if (isZh) "智能体实时活动" else "Agent live updates"
                val channelDescription = if (isZh) {
                    "展示正在运行或等待处理的智能体实时状态卡片。"
                } else {
                    "Shows live progress and attention cards for active agent runs."
                }
                val channel = NotificationChannel(
                    AndroidFluidCloudNotifier.CHANNEL_ID,
                    channelName,
                    NotificationManager.IMPORTANCE_DEFAULT,
                ).apply {
                    description = channelDescription
                    setSound(null, null)
                    enableVibration(false)
                    enableLights(false)
                    setShowBadge(false)
                    lockscreenVisibility = Notification.VISIBILITY_PUBLIC
                }
                manager.createNotificationChannel(channel)
            }
        } catch (_: Throwable) {
            // Best-effort channel creation for immediate FGS start/stop handshake.
        }
        return NotificationCompat.Builder(this, AndroidFluidCloudNotifier.CHANNEL_ID)
            .setSmallIcon(R.drawable.ic_stat_skein)
            .setOngoing(false)
            .setSilent(true)
            .setPriority(NotificationCompat.PRIORITY_DEFAULT)
            .build()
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
                AndroidFluidCloudNotifier.NOTIFICATION_ID,
                notification,
                fgsType,
            )
            isInForeground = true
            // Remove any legacy tagged notification left over from pre-FGS versions.
            cancelLegacyTaggedNotification(this)
            true
        } catch (_: Throwable) {
            isInForeground = false
            false
        }
    }

    private fun stopForegroundAndRelease(removeNotification: Boolean) {
        releaseKeepAliveLocks()
        if (isInForeground) {
            isInForeground = false
            val mode = if (removeNotification) {
                ServiceCompat.STOP_FOREGROUND_REMOVE
            } else {
                ServiceCompat.STOP_FOREGROUND_DETACH
            }
            try {
                ServiceCompat.stopForeground(this, mode)
            } catch (_: Throwable) {
                // Ignore if service was already stopped.
            }
        }
    }

    private fun acquireKeepAliveLocks() {
        synchronized(keepAliveLockGuard) {
            if (wakeLock == null) {
                try {
                    val powerMgr = applicationContext.getSystemService(Context.POWER_SERVICE) as? PowerManager
                    if (powerMgr != null) {
                        wakeLock = powerMgr.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, WAKE_LOCK_TAG).apply {
                            setReferenceCounted(false)
                            acquire(WAKE_LOCK_TIMEOUT_MS)
                        }
                        lastWakeLockAcquireElapsedMs = SystemClock.elapsedRealtime()
                    }
                } catch (_: Throwable) {
                    // Partial wake lock is best-effort if OEM restricts WAKE_LOCK.
                }
            } else {
                try {
                    wakeLock?.acquire(WAKE_LOCK_TIMEOUT_MS)
                    lastWakeLockAcquireElapsedMs = SystemClock.elapsedRealtime()
                } catch (_: Throwable) {
                    // Ignore lock refresh errors on a fresh service start.
                }
            }
        }
    }

    private fun refreshWakeLockTimeout() {
        synchronized(keepAliveLockGuard) {
            val lock = wakeLock ?: return
            val held = try {
                lock.isHeld
            } catch (_: Throwable) {
                false
            }
            val now = SystemClock.elapsedRealtime()
            if (!shouldRefreshWakeLock(
                    lastAcquireElapsedMs = lastWakeLockAcquireElapsedMs,
                    nowElapsedMs = now,
                    minIntervalMs = WAKE_LOCK_REFRESH_MIN_INTERVAL_MS,
                    isHeld = held,
                )
            ) {
                return
            }
            try {
                lock.acquire(WAKE_LOCK_TIMEOUT_MS)
                lastWakeLockAcquireElapsedMs = now
            } catch (_: Throwable) {
                // Ignore lock refresh errors.
            }
        }
    }

    private fun releaseKeepAliveLocks() {
        synchronized(keepAliveLockGuard) {
            try {
                if (wakeLock?.isHeld == true) {
                    wakeLock?.release()
                }
            } catch (_: Throwable) {
                // Ignore double release.
            } finally {
                wakeLock = null
                lastWakeLockAcquireElapsedMs = 0L
            }
        }
    }

    companion object {
        private const val ACTION_START_OR_UPDATE = "io.github.xinghe98.skein.action.LIVE_FGS_START"
        private const val WAKE_LOCK_TAG = "skein:live-activity-cpu"
        // 30-minute safety cap. Notification updates may refresh it only every 10 minutes.
        private const val WAKE_LOCK_TIMEOUT_MS = 30L * 60L * 1000L
        private const val WAKE_LOCK_REFRESH_MIN_INTERVAL_MS = 10L * 60L * 1000L

        private val stateLock = Any()
        private var activeService: SkeinLiveActivityService? = null
        private var latestOngoingNotification: Notification? = null
        private var lastStartFallbackNotification: Notification? = null
        private var pendingTerminalAfterStop: Notification? = null
        private var startForegroundPending: Boolean = false

        fun createHost(context: Context): AndroidForegroundHost {
            val appContext = context.applicationContext
            return object : AndroidForegroundHost {
                override fun ensureForeground(notification: Notification): Boolean {
                    val running: SkeinLiveActivityService?
                    val alreadyPending: Boolean
                    synchronized(stateLock) {
                        lastStartFallbackNotification = notification
                        latestOngoingNotification = notification
                        pendingTerminalAfterStop = null
                        running = activeService
                        alreadyPending = startForegroundPending
                        if (running == null && !alreadyPending) {
                            startForegroundPending = true
                        }
                    }
                    if (running != null) {
                        running.updateOngoingNotification(notification)
                        return true
                    }
                    if (alreadyPending) {
                        return true
                    }
                    val intent = Intent(appContext, SkeinLiveActivityService::class.java).apply {
                        action = ACTION_START_OR_UPDATE
                    }
                    return try {
                        ContextCompat.startForegroundService(appContext, intent)
                        true
                    } catch (_: Throwable) {
                        // Android 12+ may throw ForegroundServiceStartNotAllowedException when
                        // the first active run arrives while already in the background; caller
                        // falls back to NotificationManager.notify and promotes on next foreground.
                        synchronized(stateLock) {
                            startForegroundPending = false
                        }
                        false
                    }
                }

                override fun detachForeground(notification: Notification) {
                    var running: SkeinLiveActivityService? = null
                    var shouldNotifyDirect = false
                    synchronized(stateLock) {
                        latestOngoingNotification = null
                        running = activeService
                        if (running != null) {
                            activeService = null
                            pendingTerminalAfterStop = null
                        } else if (startForegroundPending) {
                            pendingTerminalAfterStop = notification
                        } else {
                            pendingTerminalAfterStop = null
                            shouldNotifyDirect = true
                        }
                    }
                    if (running != null) {
                        running!!.detachAndStop(notification)
                    } else if (shouldNotifyDirect) {
                        notifyDirect(appContext, notification)
                    }
                }

                override fun stopAndRemove() {
                    var running: SkeinLiveActivityService? = null
                    var pendingStart = false
                    synchronized(stateLock) {
                        latestOngoingNotification = null
                        pendingTerminalAfterStop = null
                        running = activeService
                        if (running != null) {
                            activeService = null
                        }
                        pendingStart = startForegroundPending
                    }
                    if (running != null) {
                        running!!.removeAndStop()
                    } else if (!pendingStart) {
                        // CRITICAL: never call stopService while startForegroundPending is true;
                        // let onStartCommand complete startForeground -> stopForeground -> stopSelf.
                        try {
                            appContext.stopService(Intent(appContext, SkeinLiveActivityService::class.java))
                        } catch (_: Throwable) {
                            // Ignore if service was not running.
                        }
                    }
                    cancelDirectNotifications(appContext)
                }
            }
        }

        private fun notifyDirect(context: Context, notification: Notification) {
            try {
                NotificationManagerCompat.from(context.applicationContext)
                    .notify(AndroidFluidCloudNotifier.NOTIFICATION_ID, notification)
                cancelLegacyTaggedNotification(context)
            } catch (_: Throwable) {
                // Permission revocation or OEM NotificationManager failure is non-fatal.
            }
        }

        internal fun cancelDirectNotifications(context: Context) {
            val mgr = try {
                NotificationManagerCompat.from(context.applicationContext)
            } catch (_: Throwable) {
                return
            }
            try {
                mgr.cancel(AndroidFluidCloudNotifier.NOTIFICATION_ID)
            } catch (_: Throwable) {
                // Ignore during shutdown/tests.
            }
            cancelLegacyTaggedNotification(context)
        }

        private fun cancelLegacyTaggedNotification(context: Context) {
            try {
                NotificationManagerCompat.from(context.applicationContext)
                    .cancel(
                        AndroidFluidCloudNotifier.NOTIFICATION_TAG,
                        AndroidFluidCloudNotifier.NOTIFICATION_ID,
                    )
            } catch (_: Throwable) {
                // Ignore during shutdown/tests.
            }
        }
    }
}
