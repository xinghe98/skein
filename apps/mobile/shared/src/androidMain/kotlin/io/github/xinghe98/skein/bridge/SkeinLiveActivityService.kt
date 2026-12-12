package io.github.xinghe98.skein.bridge

import android.app.Notification
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.wifi.WifiManager
import android.os.Build
import android.os.IBinder
import android.os.PowerManager
import androidx.core.app.NotificationManagerCompat
import androidx.core.app.ServiceCompat
import androidx.core.content.ContextCompat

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
 * Lean Android Foreground Service (`remoteMessaging`) that hosts the active Live Updates /
 * ColorOS Fluid Cloud notification itself (same [AndroidFluidCloudNotifier.NOTIFICATION_ID],
 * zero duplicate notifications).
 *
 * While an agent run is ongoing, keeping this service in foreground prevents Android 14-16
 * Cached App Freezer and ColorOS Hans/Athena from freezing the process and dropping the Go
 * WSS/Relay socket in the background, ensuring Live Activity stays accurate in real time.
 *
 * The moment the run finishes (terminal card) or is dismissed, the service detaches/stops
 * and releases its Wi-Fi + partial wake locks so idle battery impact is zero.
 */
class SkeinLiveActivityService : Service() {

    private var wifiLock: WifiManager.WifiLock? = null
    private var wakeLock: PowerManager.WakeLock? = null
    private var isInForeground: Boolean = false

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_STOP_REMOVE -> {
                stopForegroundAndRelease(removeNotification = true)
                stopSelf()
                return START_NOT_STICKY
            }
            ACTION_STOP_DETACH -> {
                stopForegroundAndRelease(removeNotification = false)
                stopSelf()
                return START_NOT_STICKY
            }
        }

        val notification = latestOngoingNotification
        if (notification == null) {
            stopForegroundAndRelease(removeNotification = true)
            stopSelf()
            return START_NOT_STICKY
        }

        val promoted = promoteNotification(notification)
        if (!promoted) {
            stopSelf()
            return START_NOT_STICKY
        }

        activeService = this
        acquireKeepAliveLocks()
        return START_NOT_STICKY
    }

    override fun onDestroy() {
        if (activeService === this) {
            activeService = null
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
        latestOngoingNotification = null
        stopForegroundAndRelease(removeNotification = false)
        notifyDirect(this, terminalNotification)
        stopSelf()
    }

    internal fun removeAndStop() {
        latestOngoingNotification = null
        stopForegroundAndRelease(removeNotification = true)
        stopSelf()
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
        if (wifiLock == null) {
            try {
                val wifiMgr = applicationContext.getSystemService(Context.WIFI_SERVICE) as? WifiManager
                if (wifiMgr != null) {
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
                }
            } catch (_: Throwable) {
                // WifiLock is best-effort; FGS still keeps the process unfrozen.
            }
        }
        if (wakeLock == null) {
            try {
                val powerMgr = applicationContext.getSystemService(Context.POWER_SERVICE) as? PowerManager
                if (powerMgr != null) {
                    wakeLock = powerMgr.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, WAKE_LOCK_TAG).apply {
                        setReferenceCounted(false)
                        acquire(WAKE_LOCK_TIMEOUT_MS)
                    }
                }
            } catch (_: Throwable) {
                // Partial wake lock is best-effort if OEM restricts WAKE_LOCK.
            }
        } else {
            refreshWakeLockTimeout()
        }
    }

    private fun refreshWakeLockTimeout() {
        try {
            wakeLock?.acquire(WAKE_LOCK_TIMEOUT_MS)
        } catch (_: Throwable) {
            // Ignore lock refresh errors.
        }
    }

    private fun releaseKeepAliveLocks() {
        try {
            if (wifiLock?.isHeld == true) {
                wifiLock?.release()
            }
        } catch (_: Throwable) {
            // Ignore double release.
        } finally {
            wifiLock = null
        }
        try {
            if (wakeLock?.isHeld == true) {
                wakeLock?.release()
            }
        } catch (_: Throwable) {
            // Ignore double release.
        } finally {
            wakeLock = null
        }
    }

    companion object {
        private const val ACTION_START_OR_UPDATE = "io.github.xinghe98.skein.action.LIVE_FGS_START"
        private const val ACTION_STOP_DETACH = "io.github.xinghe98.skein.action.LIVE_FGS_DETACH"
        private const val ACTION_STOP_REMOVE = "io.github.xinghe98.skein.action.LIVE_FGS_REMOVE"
        private const val WIFI_LOCK_TAG = "skein:live-activity-wifi"
        private const val WAKE_LOCK_TAG = "skein:live-activity-cpu"
        // Bounded 30-minute safety cap refreshed on every live event, released immediately when idle.
        private const val WAKE_LOCK_TIMEOUT_MS = 30L * 60L * 1000L

        @Volatile
        private var activeService: SkeinLiveActivityService? = null

        @Volatile
        private var latestOngoingNotification: Notification? = null

        fun createHost(context: Context): AndroidForegroundHost {
            val appContext = context.applicationContext
            return object : AndroidForegroundHost {
                override fun ensureForeground(notification: Notification): Boolean {
                    latestOngoingNotification = notification
                    val running = activeService
                    if (running != null) {
                        running.updateOngoingNotification(notification)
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
                        false
                    }
                }

                override fun detachForeground(notification: Notification) {
                    latestOngoingNotification = null
                    val running = activeService
                    if (running != null) {
                        running.detachAndStop(notification)
                    } else {
                        notifyDirect(appContext, notification)
                    }
                }

                override fun stopAndRemove() {
                    latestOngoingNotification = null
                    val running = activeService
                    if (running != null) {
                        running.removeAndStop()
                    } else {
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
            } catch (_: SecurityException) {
                // Permission may be revoked between check and notify.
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
