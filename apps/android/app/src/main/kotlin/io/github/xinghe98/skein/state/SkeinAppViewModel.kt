package io.github.xinghe98.skein.state

import io.github.xinghe98.skein.R
import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.GomobileBridgeClient
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.i18n.SkeinErrorLocalizer
import io.github.xinghe98.skein.i18n.UiMessageSpec
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.security.TokenStore
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import java.time.Instant
import java.util.Locale

enum class MainTab {
    HOSTS,
    SESSIONS,
    APPROVALS,
    SETTINGS,
}

sealed class DetailRoute {
    data class ThreadTimeline(val sessionId: String) : DetailRoute()
    data object QrPairing : DetailRoute()
}

enum class SessionFilter {
    ALL,
    NEEDS_APPROVAL,
    RUNNING,
    IDLE,
}

enum class SkeinThemeId(val id: String) {
    T3_DARK("t3_dark"),
    T3_LIGHT("t3_light"),
    EVERFOREST("everforest"),
    GRUVBOX("gruvbox");

    companion object {
        fun fromId(raw: String?): SkeinThemeId =
            entries.firstOrNull { it.id == raw } ?: T3_DARK
    }
}

enum class AppLanguage(val tag: String) {
    AUTO("auto"),
    EN_US("en-US"),
    ZH_CN("zh-CN");

    companion object {
        fun fromTag(raw: String?): AppLanguage =
            entries.firstOrNull { it.tag.equals(raw, ignoreCase = true) } ?: AUTO
    }
}

data class SecurityBlockingAlert(
    val hostId: String,
    val hostName: String,
    val errorCode: String,
    val expectedFingerprint: String,
    val actualFingerprint: String,
) {
    val isRelayAuthFailure: Boolean
        get() = errorCode == ProtocolConstants.ERR_RELAY_E2EE_AUTH_FAILED
}

data class PairingDraftState(
    val rawInput: String = "",
    val previewBundle: PairingBundle? = null,
    val isShortCodeHint: Boolean = false,
    val parseError: UiMessageSpec? = null,
    val expiresAtEpochMs: Long = 0L,
    val remainingSeconds: Long = 0L,
    val isExpired: Boolean = false,
    val isPairingInFlight: Boolean = false,
)

data class SkeinUiState(
    val currentTab: MainTab = MainTab.HOSTS,
    val detailRoute: DetailRoute? = null,
    val hosts: List<HostState> = emptyList(),
    val projects: List<Project> = emptyList(),
    val sessions: List<Session> = emptyList(),
    val timelines: Map<String, SessionTimeline> = emptyMap(),
    val digests: Map<String, SessionDigest> = emptyMap(),
    val approvals: List<ApprovalRequest> = emptyList(),
    val sessionFilter: SessionFilter = SessionFilter.ALL,
    val securityAlert: SecurityBlockingAlert? = null,
    val pairingDraft: PairingDraftState = PairingDraftState(),
    val theme: SkeinThemeId = SkeinThemeId.T3_DARK,
    val language: AppLanguage = AppLanguage.AUTO,
    val demoMode: Boolean = false,
    val schemaVersion: String = ProtocolConstants.SCHEMA_VERSION,
    val bannerMessage: UiMessageSpec? = null,
) {
    val syncingHosts: List<HostState>
        get() = hosts.filter { it.isSyncing }

    val isAnyHostSyncing: Boolean
        get() = syncingHosts.isNotEmpty()

    val syncProgressLabelArg: String
        get() {
            val host = syncingHosts.firstOrNull() ?: return ""
            return if (host.syncTargetSeq > 0) {
                "${host.host.name} ${host.syncLocalSeq}/${host.syncTargetSeq}"
            } else {
                host.host.name
            }
        }

    val filteredSessions: List<Session>
        get() = sessions.filter { s ->
            when (sessionFilter) {
                SessionFilter.ALL -> true
                SessionFilter.NEEDS_APPROVAL ->
                    s.status == ProtocolConstants.SESSION_WAITING_APPROVAL || s.unreadApprovals > 0
                SessionFilter.RUNNING -> s.status == ProtocolConstants.SESSION_RUNNING
                SessionFilter.IDLE -> s.status == ProtocolConstants.SESSION_IDLE
            }
        }

    fun isHostSyncingForSession(sessionId: String): Boolean {
        if (!isAnyHostSyncing) return false
        val sessionHostId = sessions.firstOrNull { it.id == sessionId }?.hostId.orEmpty()
        return if (sessionHostId.isBlank()) {
            true
        } else {
            syncingHosts.any { it.host.id == sessionHostId } || isAnyHostSyncing
        }
    }
}

interface AppPreferences {
    fun getThemeId(): SkeinThemeId
    fun setThemeId(theme: SkeinThemeId)
    fun getLanguage(): AppLanguage
    fun setLanguage(language: AppLanguage)
    fun isDemoMode(): Boolean
    fun setDemoMode(enabled: Boolean)
}

class InMemoryAppPreferences(
    private var theme: SkeinThemeId = SkeinThemeId.T3_DARK,
    private var language: AppLanguage = AppLanguage.AUTO,
    private var demoMode: Boolean = false,
) : AppPreferences {
    override fun getThemeId(): SkeinThemeId = theme
    override fun setThemeId(theme: SkeinThemeId) {
        this.theme = theme
    }

    override fun getLanguage(): AppLanguage = language
    override fun setLanguage(language: AppLanguage) {
        this.language = language
    }

    override fun isDemoMode(): Boolean = demoMode
    override fun setDemoMode(enabled: Boolean) {
        this.demoMode = enabled
    }
}

/**
 * Unidirectional state controller for the Android companion app.
 */
class SkeinAppViewModel(
    private val tokenStore: TokenStore,
    private val preferences: AppPreferences = InMemoryAppPreferences(),
    private val liveClientFactory: () -> SkeinMobileClient = { GomobileBridgeClient() },
    private val demoClientFactory: () -> SkeinMobileClient = { DemoPreviewBridgeClient() },
    private val nowMsProvider: () -> Long = { System.currentTimeMillis() },
    private val scope: CoroutineScope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate),
    private val onLocaleApplied: (AppLanguage) -> Unit = {},
) {
    private val _uiState = MutableStateFlow(
        SkeinUiState(
            theme = preferences.getThemeId(),
            language = preferences.getLanguage(),
            demoMode = preferences.isDemoMode(),
        ),
    )
    val uiState: StateFlow<SkeinUiState> = _uiState.asStateFlow()

    private val vmJob = SupervisorJob(scope.coroutineContext[kotlinx.coroutines.Job])
    private val vmScope = CoroutineScope(scope.coroutineContext + vmJob)

    private var activeClient: SkeinMobileClient? = null
    private var collectorJobs: List<Job> = emptyList()
    private var countdownJob: Job? = null

    init {
        attachClient(demoMode = preferences.isDemoMode(), restorePersisted = true)
    }

    fun selectTab(tab: MainTab) {
        _uiState.update { it.copy(currentTab = tab, detailRoute = null) }
    }

    fun openThread(sessionId: String) {
        _uiState.update { it.copy(detailRoute = DetailRoute.ThreadTimeline(sessionId)) }
    }

    fun openPairing() {
        _uiState.update { it.copy(detailRoute = DetailRoute.QrPairing) }
    }

    fun closeDetail() {
        _uiState.update { it.copy(detailRoute = null) }
    }

    fun setSessionFilter(filter: SessionFilter) {
        _uiState.update { it.copy(sessionFilter = filter) }
    }

    fun setTheme(theme: SkeinThemeId) {
        preferences.setThemeId(theme)
        _uiState.update { it.copy(theme = theme) }
    }

    fun setLanguage(language: AppLanguage) {
        preferences.setLanguage(language)
        val effectiveLocale = when (language) {
            AppLanguage.AUTO -> Locale.getDefault().toLanguageTag()
            AppLanguage.EN_US -> AppLanguage.EN_US.tag
            AppLanguage.ZH_CN -> AppLanguage.ZH_CN.tag
        }
        activeClient?.setLocale(effectiveLocale)
        _uiState.update { it.copy(language = language) }
        onLocaleApplied(language)
    }

    fun setDemoMode(enabled: Boolean) {
        if (_uiState.value.demoMode == enabled) return
        preferences.setDemoMode(enabled)
        _uiState.update {
            it.copy(
                demoMode = enabled,
                securityAlert = null,
                bannerMessage = null,
                detailRoute = null,
            )
        }
        attachClient(demoMode = enabled, restorePersisted = !enabled)
    }

    fun dismissBanner() {
        _uiState.update { it.copy(bannerMessage = null) }
    }

    fun onPairingInputChanged(raw: String) {
        val trimmed = raw.trim()
        if (trimmed.isEmpty()) {
            countdownJob?.cancel()
            _uiState.update {
                it.copy(pairingDraft = PairingDraftState())
            }
            return
        }
        if (SkeinErrorLocalizer.isPairingShortCode(trimmed)) {
            countdownJob?.cancel()
            _uiState.update {
                it.copy(
                    pairingDraft = PairingDraftState(
                        rawInput = raw,
                        isShortCodeHint = true,
                        parseError = UiMessageSpec.StringResSpec(R.string.pairing_short_code_hint),
                    ),
                )
            }
            return
        }
        val parsed = activeClient?.parsePairingPreview(trimmed)
        if (parsed != null && parsed.isSuccess) {
            val bundle = parsed.getOrThrow()
            val expMs = parseIsoEpochMs(bundle.expiresAt)
            val nowMs = nowMsProvider()
            val remSec = computeRemainingSeconds(expMs, nowMs)
            val expired = expMs > 0L && remSec <= 0L
            _uiState.update {
                it.copy(
                    pairingDraft = PairingDraftState(
                        rawInput = raw,
                        previewBundle = bundle,
                        expiresAtEpochMs = expMs,
                        remainingSeconds = remSec,
                        isExpired = expired,
                    ),
                )
            }
            if (expMs > 0L && !expired) {
                startCountdownTicker()
            } else {
                countdownJob?.cancel()
            }
        } else {
            countdownJob?.cancel()
            val errMsg = parsed?.exceptionOrNull()?.message.orEmpty()
            _uiState.update {
                it.copy(
                    pairingDraft = PairingDraftState(
                        rawInput = raw,
                        parseError = UiMessageSpec.StringResSpec(R.string.pairing_parse_error, listOf(errMsg)),
                    ),
                )
            }
        }
    }

    fun onQrPayloadScanned(rawPayload: String) {
        if (_uiState.value.pairingDraft.rawInput == rawPayload) return
        onPairingInputChanged(rawPayload)
    }

    fun clearPairingDraft() {
        countdownJob?.cancel()
        _uiState.update { it.copy(pairingDraft = PairingDraftState()) }
    }

    fun submitPairingAndConnect() {
        val draft = _uiState.value.pairingDraft
        val bundle = draft.previewBundle ?: return
        if (draft.isPairingInFlight) return
        val client = activeClient ?: return

        _uiState.update {
            it.copy(pairingDraft = it.pairingDraft.copy(isPairingInFlight = true), bannerMessage = null)
        }
        vmScope.launch {
            val result = client.registerAndConnectPairing(draft.rawInput.trim())
            result.onSuccess { host ->
                if (!_uiState.value.demoMode) {
                    tokenStore.saveHost(host)
                }
                countdownJob?.cancel()
                _uiState.update {
                    it.copy(
                        pairingDraft = PairingDraftState(),
                        detailRoute = null,
                        currentTab = MainTab.HOSTS,
                    )
                }
            }.onFailure { err ->
                _uiState.update {
                    it.copy(
                        pairingDraft = it.pairingDraft.copy(isPairingInFlight = false),
                        bannerMessage = SkeinErrorLocalizer.fromThrowable(err),
                    )
                }
                if (bundle.hostName.isNotBlank()) {
                    // Keep draft visible so user can inspect or retry.
                }
            }
        }
    }

    fun connectHost(hostId: String) {
        val client = activeClient ?: return
        vmScope.launch {
            client.connectHost(hostId).onFailure { err ->
                _uiState.update { it.copy(bannerMessage = SkeinErrorLocalizer.fromThrowable(err)) }
            }
        }
    }

    fun disconnectHost(hostId: String) {
        val client = activeClient ?: return
        vmScope.launch {
            client.disconnectHost(hostId).onFailure { err ->
                _uiState.update { it.copy(bannerMessage = SkeinErrorLocalizer.fromThrowable(err)) }
            }
        }
    }

    fun removeHost(hostId: String) {
        val client = activeClient ?: return
        vmScope.launch {
            client.removeHost(hostId)
            if (!_uiState.value.demoMode) {
                tokenStore.removeHost(hostId)
            }
        }
    }

    fun sendOrSteerMessage(sessionId: String, text: String) {
        val trimmed = text.trim()
        if (trimmed.isEmpty()) return
        val session = _uiState.value.sessions.firstOrNull { it.id == sessionId } ?: return
        val client = activeClient ?: return

        vmScope.launch {
            val isRunning = session.status == ProtocolConstants.SESSION_RUNNING
            val result = if (isRunning) {
                if (!session.capabilities.canSteer) {
                    Result.failure(IllegalStateException(ProtocolConstants.ERR_CAPABILITY_UNSUPPORTED))
                } else {
                    val activeTurnId = _uiState.value.timelines[sessionId]
                        ?.messages
                        ?.lastOrNull { it.turnId.isNotBlank() }
                        ?.turnId
                        .orEmpty()
                    client.steerTurn(session.hostId, sessionId, activeTurnId, trimmed)
                }
            } else {
                client.startTurn(session.hostId, sessionId, trimmed)
            }
            result.onFailure { err ->
                _uiState.update { it.copy(bannerMessage = SkeinErrorLocalizer.fromThrowable(err)) }
            }
        }
    }

    fun cancelActiveTurn(sessionId: String) {
        val session = _uiState.value.sessions.firstOrNull { it.id == sessionId } ?: return
        if (!session.capabilities.supportsCancel) {
            _uiState.update {
                it.copy(bannerMessage = SkeinErrorLocalizer.fromErrorCode(ProtocolConstants.ERR_CAPABILITY_UNSUPPORTED))
            }
            return
        }
        val activeTurnId = _uiState.value.timelines[sessionId]
            ?.messages
            ?.lastOrNull { it.turnId.isNotBlank() }
            ?.turnId
            .orEmpty()
        val client = activeClient ?: return
        vmScope.launch {
            client.cancelTurn(session.hostId, sessionId, activeTurnId).onFailure { err ->
                _uiState.update { it.copy(bannerMessage = SkeinErrorLocalizer.fromThrowable(err)) }
            }
        }
    }

    fun retryOptimisticMessage(clientMsgId: String) {
        val client = activeClient ?: return
        vmScope.launch {
            client.retryOptimistic(clientMsgId).onFailure { err ->
                _uiState.update { it.copy(bannerMessage = SkeinErrorLocalizer.fromThrowable(err)) }
            }
        }
    }

    fun dismissOptimisticMessage(clientMsgId: String) {
        val client = activeClient ?: return
        vmScope.launch {
            client.dismissOptimistic(clientMsgId)
        }
    }

    fun respondToApproval(approval: ApprovalRequest, decision: String) {
        val state = _uiState.value
        if (state.isHostSyncingForSession(approval.sessionId)) {
            return
        }
        val sessionHostId = state.sessions.firstOrNull { it.id == approval.sessionId }?.hostId
            ?: state.hosts.firstOrNull()?.host?.id
            ?: ""
        val client = activeClient ?: return
        vmScope.launch {
            client.respondApproval(
                hostId = sessionHostId,
                sessionId = approval.sessionId,
                approvalId = approval.approvalId,
                decision = decision,
            ).onFailure { err ->
                _uiState.update { it.copy(bannerMessage = SkeinErrorLocalizer.fromThrowable(err)) }
            }
        }
    }

    fun securityAlertRepinAndOpenPairing() {
        val alert = _uiState.value.securityAlert ?: return
        val client = activeClient
        vmScope.launch {
            client?.disconnectHost(alert.hostId)
        }
        _uiState.update {
            it.copy(
                securityAlert = null,
                detailRoute = DetailRoute.QrPairing,
            )
        }
    }

    fun securityAlertDisconnectAndClose() {
        val alert = _uiState.value.securityAlert ?: return
        val client = activeClient
        vmScope.launch {
            client?.disconnectHost(alert.hostId)
        }
        _uiState.update { it.copy(securityAlert = null) }
    }

    fun triggerDemoSecurityAlert() {
        (activeClient as? DemoPreviewBridgeClient)?.triggerSecurityAlertDemo()
    }

    fun toggleDemoSyncLockout(syncing: Boolean) {
        (activeClient as? DemoPreviewBridgeClient)?.setSyncLockoutDemo(syncing)
    }

    fun close() {
        countdownJob?.cancel()
        collectorJobs.forEach { it.cancel() }
        activeClient?.close()
        vmJob.cancel()
    }

    private fun attachClient(demoMode: Boolean, restorePersisted: Boolean) {
        collectorJobs.forEach { it.cancel() }
        activeClient?.close()

        val client = if (demoMode) demoClientFactory() else liveClientFactory()
        activeClient = client

        val effLocale = when (_uiState.value.language) {
            AppLanguage.AUTO -> Locale.getDefault().toLanguageTag()
            AppLanguage.EN_US -> AppLanguage.EN_US.tag
            AppLanguage.ZH_CN -> AppLanguage.ZH_CN.tag
        }
        client.setLocale(effLocale)

        val stateJob = vmScope.launch {
            client.state.collect { bridgeState ->
                applyBridgeState(bridgeState)
            }
        }
        val tokenJob = vmScope.launch {
            client.issuedTokens.collect { ev ->
                if (!_uiState.value.demoMode) {
                    tokenStore.saveToken(ev.hostId, ev.accessToken)
                }
            }
        }
        val securityJob = vmScope.launch {
            client.securityAlerts.collect { alert ->
                _uiState.update {
                    it.copy(
                        securityAlert = SecurityBlockingAlert(
                            hostId = alert.hostId,
                            hostName = alert.hostName,
                            errorCode = alert.errorCode,
                            expectedFingerprint = alert.expected,
                            actualFingerprint = alert.actual,
                        ),
                    )
                }
            }
        }
        collectorJobs = listOf(stateJob, tokenJob, securityJob)

        if (restorePersisted && !demoMode) {
            val savedRecords = tokenStore.getAllHosts()
            if (savedRecords.isNotEmpty()) {
                vmScope.launch {
                    client.restoreHosts(savedRecords)
                }
            }
        }
    }

    private fun applyBridgeState(bridgeState: ClientBridgeState) {
        val snap = bridgeState.snapshot
        val orderedSessions = snap.sessions.values
            .sortedWith(
                compareByDescending<Session> { it.unreadApprovals > 0 }
                    .thenByDescending { it.status == ProtocolConstants.SESSION_RUNNING }
                    .thenByDescending { it.updatedAt },
            )
        _uiState.update { cur ->
            cur.copy(
                hosts = snap.hosts,
                projects = snap.projects,
                sessions = orderedSessions,
                timelines = snap.timelines,
                digests = bridgeState.digests,
                approvals = snap.allApprovals(),
                schemaVersion = bridgeState.schemaVersion,
            )
        }
    }

    private fun startCountdownTicker() {
        countdownJob?.cancel()
        countdownJob = vmScope.launch {
            while (isActive) {
                delay(1000L)
                val draft = _uiState.value.pairingDraft
                if (draft.previewBundle == null || draft.expiresAtEpochMs <= 0L) {
                    break
                }
                val rem = computeRemainingSeconds(draft.expiresAtEpochMs, nowMsProvider())
                val expired = rem <= 0L
                _uiState.update {
                    it.copy(
                        pairingDraft = it.pairingDraft.copy(
                            remainingSeconds = rem,
                            isExpired = expired,
                        ),
                    )
                }
                if (expired) {
                    break
                }
            }
        }
    }

    companion object {
        internal fun parseIsoEpochMs(iso: String): Long {
            if (iso.isBlank()) return 0L
            return runCatching { Instant.parse(iso).toEpochMilli() }.getOrDefault(0L)
        }

        internal fun computeRemainingSeconds(expiresAtEpochMs: Long, nowMs: Long): Long {
            if (expiresAtEpochMs <= 0L) return 0L
            return ((expiresAtEpochMs - nowMs) / 1000L).coerceAtLeast(0L)
        }
    }
}
