package io.github.xinghe98.skein.bridge

import android.Manifest
import android.annotation.SuppressLint
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import io.github.xinghe98.skein.protocol.LiveActivityPayload
import io.github.xinghe98.skein.protocol.LiveActivitySnapshotDto
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.shared.R
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

interface AndroidLiveActivityRenderer {
    fun render(model: AndroidLiveActivityCardModel)
    fun cancel()
}

internal fun dispatchLiveActivityToHost(
    ongoing: Boolean,
    ensureForeground: () -> Boolean,
    fallbackNotify: () -> Unit,
    detachForeground: () -> Unit,
) {
    if (ongoing) {
        if (!ensureForeground()) {
            fallbackNotify()
        }
    } else {
        detachForeground()
    }
}

internal fun dispatchLiveActivityModelToHost(
    model: AndroidLiveActivityCardModel,
    ensureForeground: () -> Boolean,
    fallbackNotify: () -> Unit,
    detachForeground: () -> Unit,
) {
    // Only keep the Foreground Service running while an agent run is actively executing.
    // On Android 16 (API 36+), terminal summary cards set model.ongoing = true to retain
    // promoted chip styling, but model.active is false so FGS must detach immediately.
    dispatchLiveActivityToHost(
        ongoing = model.active,
        ensureForeground = ensureForeground,
        fallbackNotify = fallbackNotify,
        detachForeground = detachForeground,
    )
}

class AndroidFluidCloudNotifier(
    context: Context,
    private val foregroundHost: AndroidForegroundHost = SkeinLiveActivityService.createHost(context),
) : AndroidLiveActivityRenderer {
    private val appContext: Context = context.applicationContext

    @Volatile
    private var lastChannelLanguageKey: String? = null

    @SuppressLint("MissingPermission")
    override fun render(model: AndroidLiveActivityCardModel) {
        try {
            if (!canPostNotifications()) {
                return
            }
            ensureNotificationChannel(model.locale)

            val openPendingIntent = buildOpenPendingIntent(model.deepLinkUri)
            val dismissPendingIntent = buildDismissPendingIntent()

            val builder = NotificationCompat.Builder(appContext, CHANNEL_ID)
                .setSmallIcon(R.drawable.ic_stat_skein)
                .setPriority(NotificationCompat.PRIORITY_DEFAULT)
                .setDefaults(0)
                .setOngoing(model.ongoing)
                .setOnlyAlertOnce(true)
                .setSilent(true)
                .setColorized(false)
                .setRequestPromotedOngoing(model.ongoing)
                .setShortCriticalText(if (model.ongoing) model.chip else null)
                .setVisibility(NotificationCompat.VISIBILITY_PUBLIC)
                .setTimeoutAfter(model.timeoutMs)
                .setDeleteIntent(dismissPendingIntent)
                .setAutoCancel(!model.ongoing)

            if (openPendingIntent != null) {
                builder.setContentIntent(openPendingIntent)
            }

            applyModelToNotificationBuilder(builder, model, appContext)

            if (!model.primaryActionLabel.isNullOrBlank() && openPendingIntent != null) {
                builder.addAction(0, model.primaryActionLabel, openPendingIntent)
            }
            if (!model.dismissActionLabel.isNullOrBlank()) {
                builder.addAction(0, model.dismissActionLabel, dismissPendingIntent)
            }

            val notification = builder.build()
            dispatchLiveActivityModelToHost(
                model = model,
                ensureForeground = { foregroundHost.ensureForeground(notification) },
                fallbackNotify = {
                    try {
                        NotificationManagerCompat.from(appContext)
                            .notify(NOTIFICATION_ID, notification)
                    } catch (_: Throwable) {
                        // Permission revocation or OEM NotificationManager failure is non-fatal.
                    }
                },
                detachForeground = { foregroundHost.detachForeground(notification) },
            )
        } catch (_: Throwable) {
            // Never let OEM Binder / NotificationManager failures crash the client process.
        }
    }

    override fun cancel() {
        try {
            foregroundHost.stopAndRemove()
        } catch (_: Throwable) {
            // Ignore OEM Binder / service shutdown failures.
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

    private fun ensureNotificationChannel(locale: String) {
        val isZh = isChineseLiveLocale(locale)
        val langKey = if (isZh) "zh" else "en"
        if (lastChannelLanguageKey == langKey) {
            return
        }
        val manager = appContext.getSystemService(NotificationManager::class.java) ?: return
        val channelName = if (isZh) "智能体实时活动" else "Agent live updates"
        val channelDescription = if (isZh) {
            "展示正在运行或等待处理的智能体实时状态卡片。"
        } else {
            "Shows live progress and attention cards for active agent runs."
        }
        val channel = NotificationChannel(
            CHANNEL_ID,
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
        lastChannelLanguageKey = langKey
    }

    private fun buildOpenPendingIntent(deepLinkUri: String): PendingIntent? {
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
            REQUEST_CODE_OPEN,
            openIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
    }

    private fun buildDismissPendingIntent(): PendingIntent {
        val dismissIntent = Intent(appContext, SkeinLiveActivityDismissReceiver::class.java).apply {
            action = ACTION_DISMISS_LIVE_ACTIVITY
        }
        return PendingIntent.getBroadcast(
            appContext,
            REQUEST_CODE_DISMISS,
            dismissIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
    }

    companion object {
        const val CHANNEL_ID = "skein-live-agent-activity"
        const val NOTIFICATION_TAG = "skein-live-agent-activity"
        const val NOTIFICATION_ID = 74001
        private const val REQUEST_CODE_OPEN = 74001
        private const val REQUEST_CODE_DISMISS = 74002
        internal const val ACTION_DISMISS_LIVE_ACTIVITY =
            "io.github.xinghe98.skein.action.DISMISS_LIVE_ACTIVITY"

        internal fun cancelDirect(context: Context) {
            SkeinLiveActivityService.cancelDirectNotifications(context)
        }
    }
}

class SkeinLiveActivityDismissReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent?) {
        try {
            AndroidLiveActivityBridge.dispatchDismissFromReceiver(context)
        } catch (_: Throwable) {
            // Never crash BroadcastReceiver delivery on OEM system failures.
        }
    }
}

/**
 * Android Live Updates / ColorOS Fluid Cloud bridge.
 * Tracks per-run thread rows, user dismissal, foreground/background terminal retention,
 * and deduplicates renders before delegating to [AndroidLiveActivityRenderer].
 */
class AndroidLiveActivityBridge(
    private val renderer: AndroidLiveActivityRenderer? = null,
    private val isApi36OrHigher: () -> Boolean = { Build.VERSION.SDK_INT >= 36 },
) : LiveActivityBridge {

    private val lock = Any()

    private val _currentPayload = MutableStateFlow<LiveActivityPayload?>(null)
    val currentPayload: StateFlow<LiveActivityPayload?> = _currentPayload.asStateFlow()

    private val _currentCardModel = MutableStateFlow<AndroidLiveActivityCardModel?>(null)
    val currentCardModel: StateFlow<AndroidLiveActivityCardModel?> = _currentCardModel.asStateFlow()

    private var enabled: Boolean = true
    private var inForeground: Boolean = true
    private var dismissedForCurrentRun: Boolean = false
    private val dismissedAttentionKeys = LinkedHashSet<String>()
    private var dismissedAttentionSignature: String = ""
    private var wasActive: Boolean = false
    private var lastRenderedModel: AndroidLiveActivityCardModel? = null
    private var lastActivePayload: LiveActivityPayload? = null
    private val runRowsBySessionId = LinkedHashMap<String, AndroidLiveActivityRow>()

    override fun sync(snapshot: LiveActivitySnapshotDto, themeId: String, locale: String) {
        if (!snapshot.active) {
            end(snapshot, themeId, locale)
            return
        }
        synchronized(lock) {
            val payload = LiveActivityPayload(
                snapshot = snapshot,
                themeId = themeId,
                locale = locale,
            )
            _currentPayload.value = payload
            lastActivePayload = payload

            if (!wasActive) {
                clearDismissLocked()
                runRowsBySessionId.clear()
            }
            wasActive = true

            val incomingRows = extractSnapshotRows(snapshot)
            mergeActiveRunRowsLocked(incomingRows)

            if (enabled && dismissedForCurrentRun) {
                val incomingAttentionKeys = extractAttentionKeys(incomingRows)
                val hasNewAttention = incomingAttentionKeys.any { it !in dismissedAttentionKeys }
                if (hasNewAttention) {
                    clearDismissLocked()
                } else {
                    dismissedAttentionKeys.retainAll(incomingAttentionKeys)
                    dismissedAttentionSignature = dismissedAttentionKeys.sorted().joinToString("|")
                }
            }

            if (!enabled || dismissedForCurrentRun) {
                if (lastRenderedModel != null) {
                    lastRenderedModel = null
                    _currentCardModel.value = null
                    renderer?.cancel()
                }
                return
            }

            renderActivePayloadLocked(payload, incomingRows, force = false)
        }
    }

    override fun end() {
        synchronized(lock) {
            _currentPayload.value = null
            lastActivePayload = null
            wasActive = false
            clearDismissLocked()
            runRowsBySessionId.clear()
            lastRenderedModel = null
            _currentCardModel.value = null
            renderer?.cancel()
        }
    }

    override fun end(terminalSnapshot: LiveActivitySnapshotDto, themeId: String, locale: String) {
        synchronized(lock) {
            _currentPayload.value = null
            lastActivePayload = null
            val hadActiveRun = wasActive
            val wasDismissed = dismissedForCurrentRun
            wasActive = false
            clearDismissLocked()

            if (!enabled || !hadActiveRun || inForeground) {
                runRowsBySessionId.clear()
                lastRenderedModel = null
                _currentCardModel.value = null
                renderer?.cancel()
                return
            }

            finalizeRunRowsForTerminalLocked(terminalSnapshot)
            val terminalRows = runRowsBySessionId.values.toList()
            val hasRunFailure = terminalRows.any { it.phase == AndroidLiveActivityPhase.FAILED }
            if (wasDismissed && !hasRunFailure) {
                runRowsBySessionId.clear()
                lastRenderedModel = null
                _currentCardModel.value = null
                renderer?.cancel()
                return
            }

            val terminalModel = buildAndroidLiveActivityCardModel(
                inputRows = terminalRows,
                active = false,
                locale = locale,
                isApi36OrHigher = isApi36OrHigher(),
            )
            if (terminalModel != lastRenderedModel) {
                lastRenderedModel = terminalModel
                _currentCardModel.value = terminalModel
                renderer?.render(terminalModel)
            }
        }
    }

    override fun setAppInForeground(inForeground: Boolean) {
        synchronized(lock) {
            this.inForeground = inForeground
            if (inForeground && !wasActive && lastRenderedModel != null) {
                runRowsBySessionId.clear()
                lastRenderedModel = null
                _currentCardModel.value = null
                renderer?.cancel()
            }
        }
    }

    override fun setEnabled(enabled: Boolean) {
        synchronized(lock) {
            this.enabled = enabled
            if (!enabled) {
                if (!wasActive) {
                    runRowsBySessionId.clear()
                }
                lastRenderedModel = null
                _currentCardModel.value = null
                renderer?.cancel()
            } else {
                clearDismissLocked()
                val payload = lastActivePayload
                if (wasActive && payload != null) {
                    val incomingRows = extractSnapshotRows(payload.snapshot)
                    renderActivePayloadLocked(payload, incomingRows, force = true)
                }
            }
        }
    }

    fun handleDismiss() {
        synchronized(lock) {
            dismissedForCurrentRun = true
            dismissedAttentionKeys.clear()
            dismissedAttentionKeys.addAll(extractAttentionKeys(runRowsBySessionId.values))
            dismissedAttentionSignature = dismissedAttentionKeys.sorted().joinToString("|")
            lastRenderedModel = null
            _currentCardModel.value = null
            if (!wasActive) {
                runRowsBySessionId.clear()
            }
            renderer?.cancel()
        }
    }

    fun onNotificationTapped() {
        synchronized(lock) {
            if (!wasActive && lastRenderedModel != null) {
                runRowsBySessionId.clear()
                lastRenderedModel = null
                _currentCardModel.value = null
                renderer?.cancel()
            }
        }
    }

    fun onForegroundServiceTimeout() {
        synchronized(lock) {
            // FGS detached due to Android 15+ timeout; clear cached render state so the next
            // foreground return or event sync re-elevates and re-renders cleanly.
            lastRenderedModel = null
        }
    }

    fun resyncIfActive() {
        synchronized(lock) {
            val payload = lastActivePayload
            if (enabled && wasActive && !dismissedForCurrentRun && payload != null) {
                val incomingRows = extractSnapshotRows(payload.snapshot)
                renderActivePayloadLocked(payload, incomingRows, force = true)
            }
        }
    }

    private fun clearDismissLocked() {
        dismissedForCurrentRun = false
        dismissedAttentionKeys.clear()
        dismissedAttentionSignature = ""
    }

    private fun extractAttentionKeys(rows: Collection<AndroidLiveActivityRow>): Set<String> =
        rows.asSequence()
            .filter { it.phase.needsUser }
            .map { "${it.sessionId}:${it.phase.name}" }
            .toSet()

    private fun renderActivePayloadLocked(
        payload: LiveActivityPayload,
        incomingRows: List<AndroidLiveActivityRow>,
        force: Boolean,
    ) {
        val snapshot = payload.snapshot
        val orderedRows = orderedRunRowsLocked(incomingRows)
        val activeCountOverride = snapshot.activeCount.takeIf { it > 0 }
            ?: if (snapshot.rows.isEmpty()) snapshot.runningSessionCount.takeIf { it > 0 } else null
        val attentionCountOverride = snapshot.attentionCount.takeIf { it > 0 }
            ?: if (snapshot.rows.isEmpty()) snapshot.pendingApprovalCount.takeIf { it > 0 } else null
        val model = buildAndroidLiveActivityCardModel(
            inputRows = orderedRows,
            active = true,
            locale = payload.locale,
            isApi36OrHigher = isApi36OrHigher(),
            activeCountOverride = activeCountOverride,
            attentionCountOverride = attentionCountOverride,
            failedCountOverride = snapshot.failedCount.takeIf { it > 0 },
        )
        if (force || model != lastRenderedModel) {
            lastRenderedModel = model
            _currentCardModel.value = model
            renderer?.render(model)
        }
    }

    private fun mergeActiveRunRowsLocked(incomingRows: List<AndroidLiveActivityRow>) {
        val incomingById = LinkedHashMap<String, AndroidLiveActivityRow>(incomingRows.size)
        for (row in incomingRows) {
            incomingById[row.sessionId] = row
        }

        val updated = LinkedHashMap<String, AndroidLiveActivityRow>()
        for ((sid, row) in incomingById) {
            updated[sid] = row
        }
        for ((sid, prevRow) in runRowsBySessionId) {
            if (sid !in incomingById) {
                val settledRow = if (prevRow.phase.finished) {
                    prevRow
                } else {
                    prevRow.copy(phase = AndroidLiveActivityPhase.COMPLETED)
                }
                updated[sid] = settledRow
            }
        }

        runRowsBySessionId.clear()
        var kept = 0
        for ((sid, row) in updated) {
            if (kept >= MAX_TRACKED_RUN_ROWS) break
            runRowsBySessionId[sid] = row
            kept++
        }
    }

    private fun orderedRunRowsLocked(
        incomingRows: List<AndroidLiveActivityRow>,
    ): List<AndroidLiveActivityRow> {
        if (runRowsBySessionId.isEmpty()) {
            return incomingRows
        }
        val incomingIds = HashSet<String>(incomingRows.size)
        val result = ArrayList<AndroidLiveActivityRow>(runRowsBySessionId.size)
        for (row in incomingRows) {
            if (incomingIds.add(row.sessionId)) {
                result.add(row)
            }
        }
        for ((sid, row) in runRowsBySessionId) {
            if (sid !in incomingIds) {
                result.add(row)
            }
        }
        return result
    }

    private fun finalizeRunRowsForTerminalLocked(terminalSnapshot: LiveActivitySnapshotDto) {
        val terminalPhaseById = HashMap<String, AndroidLiveActivityPhase>()
        for (row in terminalSnapshot.rows) {
            val sid = row.sessionId.trim()
            if (sid.isEmpty()) continue
            val parsed = AndroidLiveActivityPhase.fromWirePhase(row.phase, "")
            if (parsed == AndroidLiveActivityPhase.FAILED) {
                terminalPhaseById[sid] = AndroidLiveActivityPhase.FAILED
            } else if (parsed == AndroidLiveActivityPhase.COMPLETED) {
                terminalPhaseById[sid] = AndroidLiveActivityPhase.COMPLETED
            }
        }

        val snapshotIsError = terminalSnapshot.status.equals(
            ProtocolConstants.LIVE_STATUS_ERROR,
            ignoreCase = true,
        ) || terminalSnapshot.primaryPhase.equals(
            ProtocolConstants.LIVE_PHASE_FAILED,
            ignoreCase = true,
        )
        val primarySid = terminalSnapshot.sessionId.trim()
        if (snapshotIsError && primarySid.isNotEmpty()) {
            terminalPhaseById[primarySid] = AndroidLiveActivityPhase.FAILED
        }

        if (runRowsBySessionId.isEmpty()) {
            for (row in extractSnapshotRows(terminalSnapshot)) {
                val finalPhase = when {
                    row.phase == AndroidLiveActivityPhase.FAILED || snapshotIsError ->
                        AndroidLiveActivityPhase.FAILED
                    else -> AndroidLiveActivityPhase.COMPLETED
                }
                runRowsBySessionId[row.sessionId] = row.copy(phase = finalPhase)
            }
            return
        }

        val singleRowFallbackError = snapshotIsError &&
            runRowsBySessionId.size == 1 &&
            terminalPhaseById.isEmpty()

        val finalized = LinkedHashMap<String, AndroidLiveActivityRow>(runRowsBySessionId.size)
        for ((sid, row) in runRowsBySessionId) {
            val finalPhase = when {
                terminalPhaseById[sid] == AndroidLiveActivityPhase.FAILED ->
                    AndroidLiveActivityPhase.FAILED
                row.phase == AndroidLiveActivityPhase.FAILED ->
                    AndroidLiveActivityPhase.FAILED
                singleRowFallbackError ->
                    AndroidLiveActivityPhase.FAILED
                else -> AndroidLiveActivityPhase.COMPLETED
            }
            finalized[sid] = row.copy(phase = finalPhase)
        }
        runRowsBySessionId.clear()
        runRowsBySessionId.putAll(finalized)
    }

    private fun extractSnapshotRows(snapshot: LiveActivitySnapshotDto): List<AndroidLiveActivityRow> {
        if (snapshot.rows.isNotEmpty()) {
            val primarySid = snapshot.sessionId.trim()
            return snapshot.rows.mapIndexed { idx, row ->
                val sid = row.sessionId.trim().ifBlank { "row-$idx" }
                val fallbackStatus = if (sid == primarySid) snapshot.status else ""
                val phase = AndroidLiveActivityPhase.fromWirePhase(row.phase, fallbackStatus)
                AndroidLiveActivityRow(
                    sessionId = sid,
                    phase = phase,
                    title = row.title.trim(),
                    project = row.projectName.trim(),
                    hostName = row.hostName.trim(),
                )
            }
        }

        val hasPrimaryIdentity = snapshot.sessionId.isNotBlank() ||
            snapshot.title.isNotBlank() ||
            snapshot.projectName.isNotBlank() ||
            snapshot.hostName.isNotBlank()
        if (!hasPrimaryIdentity) {
            return emptyList()
        }

        val phase = when {
            snapshot.primaryPhase.isNotBlank() ->
                AndroidLiveActivityPhase.fromWirePhase(snapshot.primaryPhase, snapshot.status)
            snapshot.status.equals(ProtocolConstants.LIVE_STATUS_WAITING_APPROVAL, ignoreCase = true) &&
                snapshot.topApprovalBoundary.equals(ProtocolConstants.BOUNDARY_QUESTION, ignoreCase = true) ->
                AndroidLiveActivityPhase.INPUT
            else ->
                AndroidLiveActivityPhase.fromWirePhase("", snapshot.status)
        }

        return listOf(
            AndroidLiveActivityRow(
                sessionId = snapshot.sessionId.trim().ifBlank { "primary" },
                phase = phase,
                title = snapshot.title.trim(),
                project = snapshot.projectName.trim(),
                hostName = snapshot.hostName.trim(),
            ),
        )
    }

    companion object {
        private const val MAX_TRACKED_RUN_ROWS = 20

        @Volatile
        private var activeInstance: AndroidLiveActivityBridge? = null

        fun setActiveInstance(instance: AndroidLiveActivityBridge?) {
            activeInstance = instance
        }

        fun dispatchDismissFromReceiver(context: Context) {
            val instance = activeInstance
            if (instance != null) {
                instance.handleDismiss()
            } else {
                AndroidFluidCloudNotifier.cancelDirect(context)
            }
        }

        fun dispatchForegroundTimeout() {
            activeInstance?.onForegroundServiceTimeout()
        }
    }
}
