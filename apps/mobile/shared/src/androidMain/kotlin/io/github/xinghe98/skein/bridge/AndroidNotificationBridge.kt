package io.github.xinghe98.skein.bridge

import android.Manifest
import android.annotation.SuppressLint
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import androidx.annotation.ColorRes
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import io.github.xinghe98.skein.shared.R
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors

data class AndroidAlertNotificationSpec(
    val notificationId: Int,
    val channelId: String,
    val groupKey: String,
    val kind: MobileNotificationKind,
    val title: String,
    val body: String,
    val subText: String?,
    @get:ColorRes val accentColorRes: Int,
    val deepLinkUri: String,
    val actionLabel: String,
    val vibrate: Boolean,
    val badgeCount: Int,
    val sessionId: String,
    val locale: String,
)

data class AndroidAlertSummarySpec(
    val notificationId: Int,
    val channelId: String,
    val groupKey: String,
    val title: String,
    val lines: List<String>,
    val activeCount: Int,
    val deepLinkUri: String,
    val badgeCount: Int,
    val locale: String,
)

/**
 * Injectable poster abstraction over Android's NotificationManager so [AndroidNotificationBridge]
 * channel routing, grouping, badge updates, and cancellation logic can be unit-tested on JVM.
 */
interface AndroidAlertNotificationPoster {
    fun post(spec: AndroidAlertNotificationSpec)
    fun postSummary(summary: AndroidAlertSummarySpec)
    fun cancel(notificationId: Int)
    fun updateBadgeCount(count: Int) = Unit
}

class AndroidSystemAlertNotificationPoster(
    context: Context,
) : AndroidAlertNotificationPoster {
    private val appContext: Context = context.applicationContext
    private val binderExecutor: ExecutorService by lazy {
        Executors.newSingleThreadExecutor { runnable ->
            Thread(runnable, "skein-notif-binder").apply { isDaemon = true }
        }
    }

    @Volatile
    private var lastChannelLanguageKey: String? = null

    @SuppressLint("MissingPermission")
    override fun post(spec: AndroidAlertNotificationSpec) {
        binderExecutor.execute {
            postInternal(spec)
        }
    }

    @SuppressLint("MissingPermission")
    private fun postInternal(spec: AndroidAlertNotificationSpec) {
        try {
            if (!canPostNotifications()) {
                return
            }
            ensureNotificationChannels(spec.locale)

            val accentColor = ContextCompat.getColor(appContext, spec.accentColorRes)
            val openPendingIntent = buildOpenPendingIntent(
                deepLinkUri = spec.deepLinkUri,
                requestCode = spec.notificationId,
            )

            val priority = if (spec.channelId == AndroidNotificationBridge.CHANNEL_ALERTS) {
                NotificationCompat.PRIORITY_HIGH
            } else {
                NotificationCompat.PRIORITY_DEFAULT
            }
            val category = when (spec.kind) {
                MobileNotificationKind.ERROR,
                MobileNotificationKind.SECURITY_ALERT,
                -> NotificationCompat.CATEGORY_ERROR
                MobileNotificationKind.DONE -> NotificationCompat.CATEGORY_STATUS
                MobileNotificationKind.APPROVAL,
                MobileNotificationKind.INPUT,
                MobileNotificationKind.PEER_ALERT,
                -> NotificationCompat.CATEGORY_MESSAGE
            }

            val builder = NotificationCompat.Builder(appContext, spec.channelId)
                .setSmallIcon(R.drawable.ic_stat_skein)
                .setColor(accentColor)
                .setContentTitle(spec.title)
                .setSubText(spec.subText)
                .setAutoCancel(true)
                .setGroup(spec.groupKey)
                .setPriority(priority)
                .setCategory(category)
                .setVisibility(NotificationCompat.VISIBILITY_PUBLIC)
                .setSilent(false)
                .setOnlyAlertOnce(true)

            if (spec.vibrate) {
                builder.setDefaults(NotificationCompat.DEFAULT_ALL)
            } else {
                // No sound when vibration is off. A zero pattern blocks OEM default vibration.
                builder.setDefaults(NotificationCompat.DEFAULT_LIGHTS)
                builder.setVibrate(longArrayOf(0L))
            }

            if (spec.badgeCount > 0) {
                builder.setNumber(spec.badgeCount)
            }

            if (spec.body.isNotBlank()) {
                builder.setContentText(spec.body)
                builder.setStyle(NotificationCompat.BigTextStyle().bigText(spec.body))
            }

            if (openPendingIntent != null) {
                builder.setContentIntent(openPendingIntent)
                if (spec.actionLabel.isNotBlank()) {
                    builder.addAction(0, spec.actionLabel, openPendingIntent)
                }
            }

            NotificationManagerCompat.from(appContext).notify(spec.notificationId, builder.build())
        } catch (_: Throwable) {
            // Never let OEM Binder / NotificationManager failures crash the client process.
        }
    }

    @SuppressLint("MissingPermission")
    override fun postSummary(summary: AndroidAlertSummarySpec) {
        binderExecutor.execute {
            postSummaryInternal(summary)
        }
    }

    @SuppressLint("MissingPermission")
    private fun postSummaryInternal(summary: AndroidAlertSummarySpec) {
        try {
            if (!canPostNotifications()) {
                return
            }
            ensureNotificationChannels(summary.locale)

            val accentColor = ContextCompat.getColor(
                appContext,
                if (summary.channelId == AndroidNotificationBridge.CHANNEL_ALERTS) {
                    R.color.live_activity_attention
                } else {
                    R.color.live_activity_done
                },
            )
            val openPendingIntent = buildOpenPendingIntent(
                deepLinkUri = summary.deepLinkUri,
                requestCode = summary.notificationId,
            )

            val inboxStyle = NotificationCompat.InboxStyle()
                .setBigContentTitle(summary.title)
                .setSummaryText(summary.title)
            summary.lines.forEach { line -> inboxStyle.addLine(line) }

            val builder = NotificationCompat.Builder(appContext, summary.channelId)
                .setSmallIcon(R.drawable.ic_stat_skein)
                .setColor(accentColor)
                .setContentTitle(summary.title)
                .setContentText(summary.lines.firstOrNull().orEmpty())
                .setStyle(inboxStyle)
                .setGroup(summary.groupKey)
                .setGroupSummary(true)
                .setGroupAlertBehavior(NotificationCompat.GROUP_ALERT_CHILDREN)
                .setSilent(true)
                .setAutoCancel(true)
                .setVisibility(NotificationCompat.VISIBILITY_PUBLIC)
                .setNumber(maxOf(summary.activeCount, summary.badgeCount))

            if (openPendingIntent != null) {
                builder.setContentIntent(openPendingIntent)
            }

            NotificationManagerCompat.from(appContext).notify(summary.notificationId, builder.build())
        } catch (_: Throwable) {
            // Never let OEM Binder / NotificationManager failures crash the client process.
        }
    }

    override fun cancel(notificationId: Int) {
        binderExecutor.execute {
            try {
                NotificationManagerCompat.from(appContext).cancel(notificationId)
            } catch (_: Throwable) {
                // Ignore cancellation errors on shutdown or OEM quirks.
            }
        }
    }

    private fun canPostNotifications(): Boolean {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            val granted = ContextCompat.checkSelfPermission(
                appContext,
                Manifest.permission.POST_NOTIFICATIONS,
            ) == PackageManager.PERMISSION_GRANTED
            if (!granted) {
                return false
            }
        }
        return try {
            NotificationManagerCompat.from(appContext).areNotificationsEnabled()
        } catch (_: Throwable) {
            false
        }
    }

    private fun ensureNotificationChannels(locale: String) {
        val isZh = isChineseLiveLocale(locale)
        val langKey = if (isZh) "zh" else "en"
        if (lastChannelLanguageKey == langKey) {
            return
        }
        val manager = appContext.getSystemService(NotificationManager::class.java) ?: return

        val alertsChannel = NotificationChannel(
            AndroidNotificationBridge.CHANNEL_ALERTS,
            if (isZh) "智能体重要提醒" else "Agent alerts",
            NotificationManager.IMPORTANCE_HIGH,
        ).apply {
            description = if (isZh) {
                "用于展示待审批、待回复、运行异常、协同告警与安全警告等高优先级提醒。"
            } else {
                "High-priority alerts for approvals, input prompts, errors, peer alerts, and security warnings."
            }
            enableVibration(true)
            setShowBadge(true)
            lockscreenVisibility = Notification.VISIBILITY_PUBLIC
        }

        val completionChannel = NotificationChannel(
            AndroidNotificationBridge.CHANNEL_COMPLETION,
            if (isZh) "智能体任务完成" else "Agent completions",
            NotificationManager.IMPORTANCE_DEFAULT,
        ).apply {
            description = if (isZh) {
                "用于展示智能体会话完成任务时的通知提醒。"
            } else {
                "Notifications when an agent session finishes its task."
            }
            setShowBadge(true)
            lockscreenVisibility = Notification.VISIBILITY_PUBLIC
        }

        manager.createNotificationChannel(alertsChannel)
        manager.createNotificationChannel(completionChannel)
        lastChannelLanguageKey = langKey
    }

    private fun buildOpenPendingIntent(deepLinkUri: String, requestCode: Int): PendingIntent? {
        val packageManager = appContext.packageManager ?: return null
        val launchComponent = packageManager
            .getLaunchIntentForPackage(appContext.packageName)
            ?.component
        val openIntent = Intent(Intent.ACTION_VIEW, Uri.parse(deepLinkUri)).apply {
            setPackage(appContext.packageName)
            if (launchComponent != null) {
                component = launchComponent
            }
            addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP)
        }
        if (launchComponent == null && openIntent.resolveActivity(packageManager) == null) {
            return null
        }
        return PendingIntent.getActivity(
            appContext,
            requestCode,
            openIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
    }
}

/**
 * Android independent multi-channel event notification bridge.
 * Uses two dedicated channels (`skein-agent-alerts` and `skein-agent-completion`) and reserves
 * IDs in `74100..74999` (plus summary `74099`) so it never collides with the silent Live Updates
 * foreground card (`74001`).
 */
class AndroidNotificationBridge(
    private val poster: AndroidAlertNotificationPoster,
) : NotificationBridge {

    constructor(context: Context) : this(AndroidSystemAlertNotificationPoster(context))

    private data class ActiveAlertEntry(
        val notificationId: Int,
        val eventKey: String,
        val sessionId: String,
        val kind: MobileNotificationKind,
        val channelId: String,
        val title: String,
        val body: String,
        val locale: String,
        val badgeCount: Int,
    )

    private val lock = Any()
    private val activeById = LinkedHashMap<Int, ActiveAlertEntry>()
    private val idByEventKey = HashMap<String, Int>()
    private var summaryPosted: Boolean = false

    @Volatile
    private var lastBadgeCount: Int = 0

    @Volatile
    var isAppInForeground: Boolean = true
        private set

    override fun notify(event: MobileNotificationEvent) {
        val spec: AndroidAlertNotificationSpec
        val summary: AndroidAlertSummarySpec?
        var evictedId: Int? = null

        synchronized(lock) {
            val eventKey = resolveEventKey(event)
            val existingId = idByEventKey[eventKey]
            val notificationId = if (existingId != null && existingId in activeById) {
                existingId
            } else {
                if (activeById.size >= MAX_TRACKED_ALERTS) {
                    val oldest = activeById.entries.firstOrNull()
                    if (oldest != null) {
                        activeById.remove(oldest.key)
                        idByEventKey.remove(oldest.value.eventKey)
                        evictedId = oldest.key
                    }
                }
                allocateNotificationIdLocked(eventKey)
            }

            val channelId = channelForKind(event.kind)
            val title = event.title.trim().ifBlank { fallbackTitleForKind(event.kind, event.locale) }
            val body = event.body.trim()
            val subText = listOf(event.projectName.trim(), event.hostName.trim())
                .filter { it.isNotEmpty() }
                .distinct()
                .joinToString(" · ")
                .ifBlank { null }
            val deepLinkUri = sanitizeDeepLink(event.deepLinkUri, event.kind, event.sessionId)
            val badge = maxOf(event.badgeCount, lastBadgeCount).coerceAtLeast(0)

            spec = AndroidAlertNotificationSpec(
                notificationId = notificationId,
                channelId = channelId,
                groupKey = GROUP_KEY_SKEIN_ALERTS,
                kind = event.kind,
                title = title,
                body = body,
                subText = subText,
                accentColorRes = accentColorResForKind(event.kind),
                deepLinkUri = deepLinkUri,
                actionLabel = actionLabelForKind(event.kind, event.locale),
                vibrate = event.vibrate,
                badgeCount = badge,
                sessionId = event.sessionId.trim(),
                locale = event.locale,
            )

            // Re-insert so LinkedHashMap keeps most-recently-updated entries at the tail.
            activeById.remove(notificationId)
            activeById[notificationId] = ActiveAlertEntry(
                notificationId = notificationId,
                eventKey = eventKey,
                sessionId = spec.sessionId,
                kind = spec.kind,
                channelId = spec.channelId,
                title = spec.title,
                body = spec.body,
                locale = spec.locale,
                badgeCount = badge,
            )
            idByEventKey[eventKey] = notificationId

            summary = if (activeById.size >= 2) {
                summaryPosted = true
                buildSummarySpecLocked(spec.locale)
            } else {
                null
            }
        }

        evictedId?.let { poster.cancel(it) }
        poster.post(spec)
        summary?.let { poster.postSummary(it) }
    }

    override fun cancelForSession(sessionId: String) {
        val trimmed = sessionId.trim()
        if (trimmed.isEmpty()) return
        cancelMatching { it.sessionId == trimmed }
    }

    override fun cancelApprovals() {
        cancelMatching { it.kind == MobileNotificationKind.APPROVAL }
    }

    override fun updateBadgeCount(count: Int) {
        val safeCount = count.coerceAtLeast(0)
        lastBadgeCount = safeCount
        poster.updateBadgeCount(safeCount)
    }

    override fun clearAll() {
        val idsToCancel: List<Int>
        val cancelSummary: Boolean
        synchronized(lock) {
            idsToCancel = activeById.keys.toList()
            activeById.clear()
            idByEventKey.clear()
            cancelSummary = summaryPosted
            summaryPosted = false
        }
        idsToCancel.forEach { poster.cancel(it) }
        if (cancelSummary) {
            poster.cancel(SUMMARY_NOTIFICATION_ID)
        }
    }

    override fun setAppInForeground(inForeground: Boolean) {
        isAppInForeground = inForeground
    }

    private fun cancelMatching(predicate: (ActiveAlertEntry) -> Boolean) {
        val idsToCancel = mutableListOf<Int>()
        var updatedSummary: AndroidAlertSummarySpec? = null
        var cancelSummary = false

        synchronized(lock) {
            val iter = activeById.entries.iterator()
            while (iter.hasNext()) {
                val entry = iter.next().value
                if (predicate(entry)) {
                    idsToCancel += entry.notificationId
                    idByEventKey.remove(entry.eventKey)
                    iter.remove()
                }
            }
            if (idsToCancel.isEmpty()) {
                return
            }
            if (activeById.size >= 2) {
                summaryPosted = true
                val latestLocale = activeById.values.lastOrNull()?.locale ?: "en-US"
                updatedSummary = buildSummarySpecLocked(latestLocale)
            } else if (summaryPosted) {
                summaryPosted = false
                cancelSummary = true
            }
        }

        idsToCancel.forEach { poster.cancel(it) }
        updatedSummary?.let { poster.postSummary(it) }
        if (cancelSummary) {
            poster.cancel(SUMMARY_NOTIFICATION_ID)
        }
    }

    private fun allocateNotificationIdLocked(eventKey: String): Int {
        val base = stableAlertNotificationId(eventKey)
        if (base !in activeById) {
            return base
        }
        for (offset in 1 until ALERT_ID_SPAN) {
            val candidate = ALERT_ID_MIN + ((base - ALERT_ID_MIN + offset) % ALERT_ID_SPAN)
            if (candidate !in activeById) {
                return candidate
            }
        }
        return base
    }

    private fun buildSummarySpecLocked(locale: String): AndroidAlertSummarySpec {
        val entries = activeById.values.toList()
        val isZh = isChineseLiveLocale(locale)
        val count = entries.size
        val hasAlertChannel = entries.any { it.channelId == CHANNEL_ALERTS }
        val hasApproval = entries.any { it.kind == MobileNotificationKind.APPROVAL }
        val summaryChannel = if (hasAlertChannel) CHANNEL_ALERTS else CHANNEL_COMPLETION
        val title = if (isZh) "Skein · $count 条提醒" else "Skein · $count alerts"
        val lines = entries.takeLast(MAX_SUMMARY_LINES).reversed().map { entry ->
            if (entry.body.isNotBlank()) "${entry.title}: ${entry.body}" else entry.title
        }
        val deepLinkUri = if (hasApproval) "skein://approvals" else "skein://sessions"
        return AndroidAlertSummarySpec(
            notificationId = SUMMARY_NOTIFICATION_ID,
            channelId = summaryChannel,
            groupKey = GROUP_KEY_SKEIN_ALERTS,
            title = title,
            lines = lines,
            activeCount = count,
            deepLinkUri = deepLinkUri,
            badgeCount = maxOf(lastBadgeCount, count),
            locale = locale,
        )
    }

    companion object {
        const val CHANNEL_ALERTS = "skein-agent-alerts"
        const val CHANNEL_COMPLETION = "skein-agent-completion"
        const val GROUP_KEY_SKEIN_ALERTS = "io.github.xinghe98.skein.ALERTS"
        const val SUMMARY_NOTIFICATION_ID = 74099
        const val ALERT_ID_MIN = 74100
        const val ALERT_ID_MAX = 74999
        private const val ALERT_ID_SPAN = ALERT_ID_MAX - ALERT_ID_MIN + 1
        private const val MAX_TRACKED_ALERTS = 64
        private const val MAX_SUMMARY_LINES = 5

        @Volatile
        private var activeInstance: AndroidNotificationBridge? = null

        fun setActiveInstance(instance: AndroidNotificationBridge?) {
            activeInstance = instance
        }

        fun getActiveInstance(): AndroidNotificationBridge? = activeInstance

        fun channelForKind(kind: MobileNotificationKind): String =
            when (kind) {
                MobileNotificationKind.DONE -> CHANNEL_COMPLETION
                MobileNotificationKind.APPROVAL,
                MobileNotificationKind.INPUT,
                MobileNotificationKind.ERROR,
                MobileNotificationKind.PEER_ALERT,
                MobileNotificationKind.SECURITY_ALERT,
                -> CHANNEL_ALERTS
            }

        @ColorRes
        fun accentColorResForKind(kind: MobileNotificationKind): Int =
            when (kind) {
                MobileNotificationKind.APPROVAL,
                MobileNotificationKind.PEER_ALERT,
                -> R.color.live_activity_attention
                MobileNotificationKind.INPUT -> R.color.live_activity_input
                MobileNotificationKind.DONE -> R.color.live_activity_done
                MobileNotificationKind.ERROR,
                MobileNotificationKind.SECURITY_ALERT,
                -> R.color.live_activity_failed
            }

        fun actionLabelForKind(kind: MobileNotificationKind, locale: String): String {
            val isZh = isChineseLiveLocale(locale)
            return when (kind) {
                MobileNotificationKind.APPROVAL -> if (isZh) "审批" else "Approve"
                MobileNotificationKind.INPUT -> if (isZh) "回复" else "Answer"
                MobileNotificationKind.DONE,
                MobileNotificationKind.ERROR,
                MobileNotificationKind.PEER_ALERT,
                MobileNotificationKind.SECURITY_ALERT,
                -> if (isZh) "打开" else "Open"
            }
        }

        fun sanitizeDeepLink(
            rawUri: String,
            kind: MobileNotificationKind,
            sessionId: String,
        ): String {
            val trimmed = rawUri.trim()
            val hasControlOrSpace = trimmed.any { it.isWhitespace() || it.code < 0x20 || it.code == 0x7F }
            if (!hasControlOrSpace && trimmed.startsWith("skein://", ignoreCase = true) && trimmed.length > "skein://".length) {
                return trimmed
            }
            val cleanSid = sessionId.trim()
            return when {
                kind == MobileNotificationKind.APPROVAL -> "skein://approvals"
                kind == MobileNotificationKind.SECURITY_ALERT -> "skein://hosts"
                cleanSid.isNotEmpty() -> "skein://session/${percentEncodeUriSegment(cleanSid)}"
                else -> "skein://sessions"
            }
        }

        fun stableAlertNotificationId(eventKey: String): Int {
            var hash = 0x811c9dc5.toInt()
            for (ch in eventKey) {
                hash = hash xor ch.code
                hash *= 0x01000193
            }
            val positive = hash and 0x7FFFFFFF
            return ALERT_ID_MIN + (positive % ALERT_ID_SPAN)
        }

        internal fun fallbackTitleForKind(kind: MobileNotificationKind, locale: String): String {
            val isZh = isChineseLiveLocale(locale)
            return when (kind) {
                MobileNotificationKind.APPROVAL -> if (isZh) "需要审批" else "Approval needed"
                MobileNotificationKind.INPUT -> if (isZh) "等待回复" else "Input needed"
                MobileNotificationKind.DONE -> if (isZh) "任务已完成" else "Task finished"
                MobileNotificationKind.ERROR -> if (isZh) "运行出现错误" else "Agent error"
                MobileNotificationKind.PEER_ALERT -> if (isZh) "协同提醒" else "Peer alert"
                MobileNotificationKind.SECURITY_ALERT -> if (isZh) "安全警告" else "Security alert"
            }
        }

        private fun resolveEventKey(event: MobileNotificationEvent): String {
            val rawId = event.id.trim()
            if (rawId.isNotEmpty()) {
                return rawId
            }
            return "${event.kind.name}:${event.sessionId.trim()}:${event.hostId.trim()}:${event.title.trim()}"
        }
    }
}
