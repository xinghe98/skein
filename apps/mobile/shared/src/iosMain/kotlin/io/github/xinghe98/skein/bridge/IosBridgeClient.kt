package io.github.xinghe98.skein.bridge

import io.github.xinghe98.skein.IosLiveActivityDriver
import io.github.xinghe98.skein.IosNativeBridgeDelegate
import io.github.xinghe98.skein.IosNativeEventSink
import io.github.xinghe98.skein.IosNotificationDriver
import io.github.xinghe98.skein.platform.PlatformLock
import io.github.xinghe98.skein.platform.ProjectIconBitmapCache
import io.github.xinghe98.skein.platform.PureBase64
import io.github.xinghe98.skein.platform.WorkspaceImageBitmapCache
import io.github.xinghe98.skein.protocol.ActivitySummary
import io.github.xinghe98.skein.protocol.AppUpdateCheckResult
import io.github.xinghe98.skein.protocol.AppUpdateDownloadState
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.AttentionBucketsDto
import io.github.xinghe98.skein.protocol.BranchRef
import io.github.xinghe98.skein.protocol.BrowseProjectDirsParams
import io.github.xinghe98.skein.protocol.BrowseProjectDirsResult
import io.github.xinghe98.skein.protocol.ContextAttachment
import io.github.xinghe98.skein.protocol.ContextHandoffPacket
import io.github.xinghe98.skein.protocol.DiffFileStat
import io.github.xinghe98.skein.protocol.DiffUpdatedPayload
import io.github.xinghe98.skein.protocol.HarnessInfo
import io.github.xinghe98.skein.protocol.HarnessUpgradeResult
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.InlineAnnotation
import io.github.xinghe98.skein.protocol.ListWorktreeFilesResult
import io.github.xinghe98.skein.protocol.LiveActivityPayload
import io.github.xinghe98.skein.protocol.LiveActivitySnapshotDto
import io.github.xinghe98.skein.protocol.MarkdownTableDto
import io.github.xinghe98.skein.protocol.MemoryRecord
import io.github.xinghe98.skein.protocol.MergeValidationResultDto
import io.github.xinghe98.skein.protocol.ModelRoleConfig
import io.github.xinghe98.skein.protocol.OfficeToolchainReport
import io.github.xinghe98.skein.protocol.OrderedDiffFile
import io.github.xinghe98.skein.protocol.OutlineHeadingDto
import io.github.xinghe98.skein.protocol.PairedClient
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.ParsedDiffFile
import io.github.xinghe98.skein.protocol.PeerListResult
import io.github.xinghe98.skein.protocol.PeerMessagesResult
import io.github.xinghe98.skein.protocol.PeerPolicy
import io.github.xinghe98.skein.protocol.PlanStep
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.PtyClosedEvent
import io.github.xinghe98.skein.protocol.PtyOutputEvent
import io.github.xinghe98.skein.protocol.PushDeviceRecordDto
import io.github.xinghe98.skein.protocol.PushStatusResultDto
import io.github.xinghe98.skein.protocol.QuestionAnswer
import io.github.xinghe98.skein.protocol.QueueTurnResult
import io.github.xinghe98.skein.protocol.RegisterPushDeviceParamsDto
import io.github.xinghe98.skein.protocol.ResolvedModelRole
import io.github.xinghe98.skein.protocol.RolesListResult
import io.github.xinghe98.skein.protocol.RolesSetResult
import io.github.xinghe98.skein.protocol.SendTurnResult
import io.github.xinghe98.skein.protocol.RPCError
import io.github.xinghe98.skein.protocol.RankedFileCandidateDto
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import io.github.xinghe98.skein.protocol.SidebarGroup
import io.github.xinghe98.skein.protocol.SidebarGroupingFallback
import io.github.xinghe98.skein.protocol.SlashCommand
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.TimelineRenderItemDto
import io.github.xinghe98.skein.protocol.UsageQuotasParams
import io.github.xinghe98.skein.protocol.UsageQuotasResult
import io.github.xinghe98.skein.protocol.UsageSummaryParams
import io.github.xinghe98.skein.protocol.UsageSummaryResult
import io.github.xinghe98.skein.protocol.WorkspaceArtifactsResult
import io.github.xinghe98.skein.protocol.WorkspaceBackupsResult
import io.github.xinghe98.skein.protocol.WorkspaceReadFileResult
import io.github.xinghe98.skein.protocol.WorkspaceRestoreBackupResult
import io.github.xinghe98.skein.protocol.WorkspaceStageAttachmentResult
import io.github.xinghe98.skein.protocol.WorkspaceTablePreview
import io.github.xinghe98.skein.protocol.WorktreeInfo
import io.github.xinghe98.skein.security.StoredHostRecord
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineExceptionHandler
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.IO
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking

import kotlinx.coroutines.selects.select
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withPermit
import kotlinx.coroutines.withContext
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.builtins.serializer
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.encodeToJsonElement

/**
 * iOS ActivityKit Dynamic Island bridge forwarding serialized [LiveActivityPayload] JSON
 * to Swift's [IosLiveActivityDriver], supporting foreground/background terminal summary
 * retention matching Android Fluid Cloud.
 */
class IosLiveActivityBridge(
    private val driver: IosLiveActivityDriver?,
) : LiveActivityBridge {
    private val lock = PlatformLock()
    private var enabled: Boolean = true
    private var inForeground: Boolean = true
    private var wasActive: Boolean = false
    private var lastSentPayload: LiveActivityPayload? = null

    override fun sync(snapshot: LiveActivitySnapshotDto, themeId: String, locale: String) {
        if (!snapshot.active) {
            end(snapshot, themeId, locale)
            return
        }
        val payload = LiveActivityPayload(
            snapshot = snapshot,
            themeId = themeId,
            locale = locale,
        )
        val payloadJson = lock.withLock {
            wasActive = true
            if (!enabled || payload == lastSentPayload) {
                null
            } else {
                lastSentPayload = payload
                ProtocolJson.encodeToString(payload)
            }
        }
        val activeDriver = driver
        if (activeDriver == null || payloadJson == null) return
        runCatching { activeDriver.syncLiveActivity(payloadJson) }
    }

    override fun end() {
        lock.withLock {
            wasActive = false
            lastSentPayload = null
        }
        runCatching { driver?.endLiveActivity() }
    }

    override fun end(terminalSnapshot: LiveActivitySnapshotDto, themeId: String, locale: String) {
        val terminalPayloadJson = lock.withLock {
            wasActive = false
            lastSentPayload = null
            if (!enabled || inForeground || terminalSnapshot.active) {
                null
            } else {
                ProtocolJson.encodeToString(
                    LiveActivityPayload(
                        snapshot = terminalSnapshot,
                        themeId = themeId,
                        locale = locale,
                    ),
                )
            }
        }
        val activeDriver = driver ?: return
        if (terminalPayloadJson == null) {
            runCatching { activeDriver.endLiveActivity() }
        } else {
            runCatching { activeDriver.endLiveActivityWithTerminalPayload(terminalPayloadJson) }
        }
    }

    override fun setAppInForeground(inForeground: Boolean) {
        val shouldClearTerminal = lock.withLock {
            this.inForeground = inForeground
            inForeground && !wasActive
        }
        if (shouldClearTerminal) {
            runCatching { driver?.endLiveActivity() }
        }
    }

    override fun setEnabled(enabled: Boolean) {
        val shouldEnd = lock.withLock {
            this.enabled = enabled
            !enabled
        }
        if (shouldEnd) {
            end()
        }
    }
}

/**
 * iOS local notification bridge forwarding [MobileNotificationEvent] payloads and badge updates
 * to Swift's [IosNotificationDriver] (`UNUserNotificationCenter`).
 */
class IosNotificationBridge(
    private val driver: IosNotificationDriver?,
) : NotificationBridge {
    override fun notify(event: MobileNotificationEvent) {
        val activeDriver = driver ?: return
        val payloadJson = buildJsonObject {
            put("id", JsonPrimitive(event.id))
            put("kind", JsonPrimitive(event.kind.name))
            put("title", JsonPrimitive(event.title))
            put("body", JsonPrimitive(event.body))
            put("session_id", JsonPrimitive(event.sessionId))
            put("host_id", JsonPrimitive(event.hostId))
            put("host_name", JsonPrimitive(event.hostName))
            put("project_name", JsonPrimitive(event.projectName))
            put("boundary", JsonPrimitive(event.boundary))
            put("deep_link", JsonPrimitive(event.deepLinkUri))
            put("vibrate", JsonPrimitive(event.vibrate))
            put("badge_count", JsonPrimitive(event.badgeCount))
            put("locale", JsonPrimitive(event.locale))
        }.toString()
        runCatching { activeDriver.postNotification(payloadJson) }
    }

    override fun cancelForSession(sessionId: String) {
        val trimmed = sessionId.trim()
        if (trimmed.isEmpty()) return
        runCatching { driver?.cancelForSession(trimmed) }
    }

    override fun cancelApprovals() {
        runCatching { driver?.cancelApprovals() }
    }

    override fun updateBadgeCount(count: Int) {
        runCatching { driver?.updateBadgeCount(count.coerceAtLeast(0)) }
    }

    override fun clearAll() {
        runCatching { driver?.clearAll() }
    }

    override fun updateForegroundPolicy(onlyWhenBackground: Boolean, activeSessionId: String) {
        runCatching { driver?.updateForegroundPolicy(onlyWhenBackground, activeSessionId) }
    }
}

private const val RAW_STRING_OK_PREFIX = "\u0001"
private const val SNAPSHOT_SIGNAL_COALESCED_PREFIX = "\u0002"

private sealed class PtyStreamEvent {
    class Output(val event: PtyOutputEvent) : PtyStreamEvent()
    class Closed(val event: PtyClosedEvent) : PtyStreamEvent()
}

/**
 * iOS Go XCFramework client dispatching every `pkg/mobile.Bridge` call through Swift
 * [IosNativeBridgeDelegate.invoke] and unwrapping `{"ok":true,"result":...}` / `{"ok":false,"error":...}`
 * (or the zero-escape [RAW_STRING_OK_PREFIX] fast path for large raw JSON payloads).
 */
class IosBridgeClient(
    private val delegate: IosNativeBridgeDelegate,
    private val ioDispatcher: CoroutineDispatcher = Dispatchers.IO,
) : SkeinMobileClient {
    private val _state = MutableStateFlow(ClientBridgeState())
    override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()

    private val _issuedTokens = MutableSharedFlow<IssuedTokenEvent>(
        extraBufferCapacity = 64,
        onBufferOverflow = BufferOverflow.SUSPEND,
    )
    override val issuedTokens: Flow<IssuedTokenEvent> = _issuedTokens.asSharedFlow()

    private val _securityAlerts = MutableSharedFlow<SecurityAlertEvent>(
        extraBufferCapacity = 64,
        onBufferOverflow = BufferOverflow.SUSPEND,
    )
    override val securityAlerts: Flow<SecurityAlertEvent> = _securityAlerts.asSharedFlow()

    private val _ptyOutput = MutableSharedFlow<PtyOutputEvent>(
        extraBufferCapacity = 256,
        onBufferOverflow = BufferOverflow.SUSPEND,
    )
    override val ptyOutput: Flow<PtyOutputEvent> = _ptyOutput.asSharedFlow()

    private val _ptyClosed = MutableSharedFlow<PtyClosedEvent>(
        extraBufferCapacity = 64,
        onBufferOverflow = BufferOverflow.SUSPEND,
    )
    override val ptyClosed: Flow<PtyClosedEvent> = _ptyClosed.asSharedFlow()

    private val issuedTokenChannel = Channel<IssuedTokenEvent>(Channel.UNLIMITED)
    private val securityAlertChannel = Channel<SecurityAlertEvent>(Channel.UNLIMITED)
    private val ptyChannel = Channel<PtyStreamEvent>(512)
    private val closeSignal = CompletableDeferred<Unit>()
    private val phaseLock = PlatformLock()
    private val phaseEpochByHost = HashMap<String, Long>()
    private val snapshotSignals = Channel<Long>(Channel.CONFLATED)
    private val revsLock = PlatformLock()
    private var storedRevsJson: String = ""
    private var lastKeptSessionId: String? = null
    // Bound concurrent heavy-payload FFI JSON transfers/decodes without gating interactive RPCs.
    private val heavyFfiSemaphore = Semaphore(permits = 2)
    private val scopeExceptionHandler = CoroutineExceptionHandler { _, _ -> }
    private val clientScope = CoroutineScope(
        SupervisorJob() + ioDispatcher + scopeExceptionHandler,
    )
    private val snapshotExecutor = SingleFlightSnapshotExecutor(
        onMemoryPressure = {
            WorkspaceImageBitmapCache.clear()
            ProjectIconBitmapCache.clear()
            setStoredRevsJson("")
            trimMemory(getLastKeptSessionId())
        },
    )
    private val closeLock = PlatformLock()
    private var closed: Boolean = false
    private val hydrateLock = PlatformLock()
    private val hydratingHosts = HashSet<String>()
    private val hydratedHosts = HashSet<String>()
    private val groupingPrefLock = PlatformLock()
    private var preferredGroupMode: SessionGroupMode = SessionGroupMode.PROJECTS
    private var preferredSortOrder: SessionSortOrder = SessionSortOrder.UPDATED

    override fun setPreferredSessionGrouping(
        groupMode: SessionGroupMode,
        sortOrder: SessionSortOrder,
    ) {
        val normalized = SidebarGroupingFallback.normalizeGroupMode(groupMode)
        groupingPrefLock.withLock {
            preferredGroupMode = normalized
            preferredSortOrder = sortOrder
        }
    }

    private fun currentPreferredGrouping(): Pair<SessionGroupMode, SessionSortOrder> =
        groupingPrefLock.withLock { preferredGroupMode to preferredSortOrder }

    private fun isClosed(): Boolean = closeLock.withLock { closed }

    private val eventSink = object : IosNativeEventSink {
        override fun onConnectionState(hostId: String, mode: String, connected: Boolean, errCode: String) {
            if (isClosed()) return
            bumpPhaseEpoch(hostId)
            _state.update { cur ->
                val hosts = cur.snapshot.hosts.map { hs ->
                    if (hs.host.id == hostId) {
                        hs.copy(
                            activeMode = mode.ifBlank { hs.activeMode },
                            host = hs.host.copy(connected = connected),
                            phase = if (connected && hs.phase == ProtocolConstants.PHASE_DISCONNECTED) {
                                ProtocolConstants.PHASE_LIVE
                            } else if (!connected) {
                                ProtocolConstants.PHASE_DISCONNECTED
                            } else {
                                hs.phase
                            },
                            lastError = if (connected) null else hs.lastError,
                        )
                    } else {
                        hs
                    }
                }
                cur.copy(snapshot = cur.snapshot.copy(hosts = hosts))
            }
        }

        override fun onEventJSON(hostId: String, seq: Long, eventJson: String) = Unit

        override fun onPhaseEventJSON(hostId: String, phase: String, payloadJson: String) {
            if (isClosed()) return
            bumpPhaseEpoch(hostId)
            val payload = runCatching { ProtocolJson.parseToJsonElement(payloadJson) as? JsonObject }.getOrNull()
            val mode = (payload?.get("mode") as? JsonPrimitive)?.contentOrNull.orEmpty()
            val connected = (payload?.get("connected") as? JsonPrimitive)?.booleanOrNull ?: (phase == ProtocolConstants.PHASE_LIVE)
            val errCode = (payload?.get("err_code") as? JsonPrimitive)?.contentOrNull.orEmpty()
            val errArgsJson = (payload?.get("err_args_json") as? JsonPrimitive)?.contentOrNull.orEmpty()
            val argsMap = parseErrArgs(errArgsJson)
            val expected = argsMap["expected"].orEmpty()
                .ifBlank { (payload?.get("expected") as? JsonPrimitive)?.contentOrNull.orEmpty() }
            val actual = argsMap["actual"].orEmpty()
                .ifBlank { (payload?.get("actual") as? JsonPrimitive)?.contentOrNull.orEmpty() }

            _state.update { cur ->
                val updatedHosts = cur.snapshot.hosts.map { hs ->
                    if (hs.host.id == hostId) {
                        hs.copy(
                            activeMode = mode.ifBlank { hs.activeMode },
                            phase = phase,
                            host = hs.host.copy(connected = connected),
                            lastError = if (errCode.isNotBlank()) {
                                RPCError(errorCode = errCode, message = errCode)
                            } else if (connected || phase != ProtocolConstants.PHASE_DISCONNECTED) {
                                null
                            } else {
                                hs.lastError
                            },
                        )
                    } else {
                        hs
                    }
                }
                cur.copy(snapshot = cur.snapshot.copy(hosts = updatedHosts))
            }

            if (errCode == ProtocolConstants.ERR_CERT_FINGERPRINT_MISMATCH ||
                errCode == ProtocolConstants.ERR_RELAY_E2EE_AUTH_FAILED
            ) {
                val hostName = argsMap["host"]?.takeIf { it.isNotBlank() }
                    ?: _state.value.snapshot.hosts.firstOrNull { it.host.id == hostId }?.host?.name
                    ?: hostId
                securityAlertChannel.trySend(
                    SecurityAlertEvent(
                        hostId = hostId,
                        hostName = hostName,
                        errorCode = errCode,
                        expected = expected,
                        actual = actual,
                    ),
                )
            }

            if (phase == ProtocolConstants.PHASE_DISCONNECTED) {
                hydrateLock.withLock { hydratedHosts.remove(hostId) }
            } else if (phase == ProtocolConstants.PHASE_LIVE) {
                triggerAutoHydrateOnce(hostId)
                snapshotSignals.trySend(-1L)
            }
        }

        override fun onTokenExpired(hostId: String, reason: String) = Unit

        override fun onTokenRotated(hostId: String, newToken: String) {
            if (isClosed()) return
            if (hostId.isNotBlank() && newToken.isNotBlank()) {
                issuedTokenChannel.trySend(IssuedTokenEvent(hostId, newToken))
            }
        }

        override fun onSyncProgress(hostId: String, replayed: Long, target: Long, done: Boolean) {
            if (isClosed()) return
            val current = _state.value.snapshot.hosts.firstOrNull { it.host.id == hostId }
            if (current != null && current.syncLocalSeq == replayed && current.syncTargetSeq == target) {
                return
            }
            _state.update { cur ->
                var changed = false
                val updatedHosts = cur.snapshot.hosts.map { hs ->
                    if (hs.host.id == hostId &&
                        (hs.syncLocalSeq != replayed || hs.syncTargetSeq != target)
                    ) {
                        changed = true
                        hs.copy(
                            syncLocalSeq = replayed,
                            syncTargetSeq = target,
                        )
                    } else {
                        hs
                    }
                }
                if (!changed) cur else cur.copy(snapshot = cur.snapshot.copy(hosts = updatedHosts))
            }
        }

        override fun onSnapshotJSON(snapshotJson: String) {
            if (isClosed()) return
            when {
                snapshotJson.startsWith(SNAPSHOT_SIGNAL_COALESCED_PREFIX) -> {
                    val rev = snapshotJson.substring(SNAPSHOT_SIGNAL_COALESCED_PREFIX.length).toLongOrNull() ?: -1L
                    snapshotSignals.trySend(rev)
                }
                else -> {
                    snapshotSignals.trySend(-1L)
                }
            }
        }

        override fun onPTYOutput(ptyId: String, dataBase64: String) {
            if (ptyId.isBlank() || dataBase64.isBlank()) return
            val bytes = PureBase64.decode(dataBase64)
            if (bytes.isNotEmpty()) {
                offerPty(PtyStreamEvent.Output(PtyOutputEvent(ptyId = ptyId, data = bytes)))
            }
        }

        override fun onPTYClosed(ptyId: String, errMsg: String) {
            if (ptyId.isNotBlank()) {
                offerPty(PtyStreamEvent.Closed(PtyClosedEvent(ptyId = ptyId, errorMessage = errMsg)))
            }
        }
    }

    init {
        startEventPumps()
        delegate.registerListeners(eventSink)
        runCatching { invokeUnit("SetEventStreamEnabled", arg(false)) }
        val ver = runCatching { invokeString("SchemaVersion") }.getOrDefault(ProtocolConstants.SCHEMA_VERSION)
        _state.update { it.copy(schemaVersion = ver.ifBlank { ProtocolConstants.SCHEMA_VERSION }) }
        clientScope.launch {
            for (@Suppress("UNUSED_VARIABLE") signal in snapshotSignals) {
                if (isClosed()) break
                try {
                    refreshSnapshotInternal(forceFull = false)
                } catch (ce: CancellationException) {
                    throw ce
                } catch (err: Error) {
                    if (isOutOfMemoryError(err)) {
                        runCatching {
                            WorkspaceImageBitmapCache.clear()
                            ProjectIconBitmapCache.clear()
                            setStoredRevsJson("")
                            trimMemory(getLastKeptSessionId())
                        }
                    } else {
                        throw err
                    }
                } catch (_: Exception) {
                    // Keep the snapshot loop alive across transient bridge/decode errors.
                }
            }
        }
    }

    private fun parseEnvelopeResult(method: String, response: String): JsonElement? {
        val envelope = ProtocolJson.parseToJsonElement(response) as? JsonObject
            ?: throw IllegalStateException("Invalid iOS bridge envelope in $method")
        val ok = (envelope["ok"] as? JsonPrimitive)?.booleanOrNull == true
        if (!ok) {
            val errMsg = (envelope["error"] as? JsonPrimitive)?.contentOrNull.orEmpty()
                .ifBlank { "iOS bridge error in $method" }
            throw IllegalStateException(errMsg)
        }
        return envelope["result"]
    }

    private fun ensureOpen() {
        if (isClosed()) throw IllegalStateException("ERR_BRIDGE_UNLINKED")
    }

    // Do NOT wrap delegate.invoke(...) in a bridge-wide mutex: blocking network RPCs
    // (ConnectHost, HydrateHostWorkspace, HydrateSessionTimeline, OpenProject, etc.) can run
    // for tens of seconds and would starve SnapshotDeltaJSON pulls and freeze main-thread
    // presenter calls (Watchdog 0x8badf00d). GomobileSwiftBridge and Go pkg/mobile.Bridge are
    // fully thread-safe, and large snapshot pulls remain single-flight via snapshotExecutor.
    private fun invokeRaw(method: String, vararg args: JsonElement): JsonElement? {
        ensureOpen()
        val argsJson = JsonArray(args.toList()).toString()
        val response = delegate.invoke(method, argsJson)
        return parseEnvelopeResult(method, response)
    }

    private fun invokeString(method: String, vararg args: JsonElement): String {
        ensureOpen()
        val argsJson = JsonArray(args.toList()).toString()
        val response = delegate.invoke(method, argsJson)
        if (response.startsWith(RAW_STRING_OK_PREFIX)) {
            return response.substring(RAW_STRING_OK_PREFIX.length)
        }
        val res = parseEnvelopeResult(method, response) ?: return ""
        return if (res is JsonPrimitive && res.isString) res.content else res.toString()
    }

    private fun invokeBool(method: String, vararg args: JsonElement): Boolean {
        val res = invokeRaw(method, *args) ?: return false
        return (res as? JsonPrimitive)?.booleanOrNull ?: false
    }

    private fun invokeUnit(method: String, vararg args: JsonElement) {
        invokeRaw(method, *args)
    }

    private fun arg(value: String): JsonElement = JsonPrimitive(value)
    private fun arg(value: Boolean): JsonElement = JsonPrimitive(value)
    private fun arg(value: Long): JsonElement = JsonPrimitive(value)

    private fun applySnapshot(
        decoded: StateSnapshot,
        partial: Boolean,
        changedSessionIds: Set<String> = emptySet(),
        epochAtStart: Map<String, Long> = emptyMap(),
    ): Boolean {
        val activeHydrating = hydrateLock.withLock { hydratingHosts.toSet() }
        val snap = if (activeHydrating.isEmpty()) {
            decoded
        } else {
            decoded.copy(
                hosts = decoded.hosts.map { hs ->
                    if (!hs.hydrating && hs.host.id in activeHydrating) {
                        hs.copy(hydrating = true)
                    } else {
                        hs
                    }
                },
            )
        }
        if (partial) {
            var needsBackfill = false
            val rebuildIds = changedSessionIds + snap.timelines.keys
            _state.update { cur ->
                val adjusted = copyWithFreshConnectionFields(snap, cur.snapshot.hosts, epochAtStart)
                val merged = mergePartialBridgeSnapshot(cur.snapshot, adjusted, changedSessionIds)
                needsBackfill = merged.needsFullTimelineBackfill
                val presentDigests = buildDigestsForPresentTimelines(adjusted)
                cur.copy(
                    snapshot = merged.snapshot,
                    digests = mergePartialDigests(cur.digests, presentDigests, merged.snapshot, rebuildIds),
                    liveActivitySnapshot = null,
                    precomputedGroupedSessions = emptyMap(),
                    partial = true,
                    changedSessionIds = rebuildIds,
                )
            }
            return needsBackfill
        }
        val published = clearPublishedTimelineFlags(snap)
        val (prefMode, prefSort) = currentPreferredGrouping()
        val liveActivity = runCatching {
            ProtocolJson.decodeFromString<LiveActivitySnapshotDto>(invokeString("ComputeLiveActivityStateJSON"))
        }.getOrElse { LocalPresenterRules.computeLiveActivityState(published) }
        val grouped = SidebarGroupingFallback.sanitizeGroups(
            runCatching {
                val groupedRaw = invokeString(
                    "GroupedSessionsJSON",
                    arg(prefMode.wireValue),
                    arg(prefSort.wireValue),
                    arg(""),
                )
                ProtocolJson.decodeFromString<List<SidebarGroup>>(groupedRaw)
            }.getOrElse {
                SidebarGroupingFallback.groupSessions(published, prefMode, prefSort, "")
            },
        )
        _state.update { cur ->
            val adjusted = copyWithFreshConnectionFields(published, cur.snapshot.hosts, epochAtStart)
            cur.copy(
                snapshot = adjusted,
                digests = buildDigestsFromSnapshot(adjusted),
                liveActivitySnapshot = liveActivity,
                precomputedGroupedSessions = mapOf((prefMode to prefSort) to grouped),
                partial = false,
                changedSessionIds = emptySet(),
            )
        }
        return false
    }

    private suspend fun refreshSnapshotInternal(forceFull: Boolean = false) {
        if (isClosed()) return
        snapshotExecutor.runExclusive {
            if (isClosed()) return@runExclusive
            val currentRevs = getStoredRevsJson()
            val wantsFull = forceFull || currentRevs.isEmpty()
            if (!wantsFull) {
                val epochAtStart = copyPhaseEpochs()
                val decoded = heavyFfiSemaphore.withPermit {
                    val deltaRaw = runCatching {
                        invokeString("SnapshotDeltaJSON", arg(currentRevs))
                    }.getOrNull()
                    if (deltaRaw.isNullOrBlank()) null
                    else runCatching { decodeSnapshotDeltaEnvelope(deltaRaw) }.getOrNull()
                }
                if (decoded != null) {
                    setStoredRevsJson(if (decoded.revsJson == "{}") "" else decoded.revsJson)
                    val needsBackfill = applySnapshot(
                        decoded.snapshot,
                        partial = decoded.partial,
                        changedSessionIds = decoded.changedSessionIds,
                        epochAtStart = epochAtStart,
                    )
                    if (needsBackfill && !isClosed()) {
                        setStoredRevsJson("")
                        pullFullSnapshotLocked()
                    }
                    return@runExclusive
                }
                if (isClosed()) return@runExclusive
                setStoredRevsJson("")
                pullFullSnapshotLocked()
                return@runExclusive
            }
            pullFullSnapshotLocked()
        }
    }

    private suspend fun pullFullSnapshotLocked() {
        if (isClosed()) return
        val epochAtStart = copyPhaseEpochs()
        val fullEnvelope = heavyFfiSemaphore.withPermit {
            runCatching {
                val raw = invokeString("SnapshotDeltaJSON", arg("{}"))
                if (raw.isBlank()) null else decodeSnapshotDeltaEnvelope(raw)
            }.getOrNull()
        }
        if (fullEnvelope != null) {
            setStoredRevsJson(if (fullEnvelope.revsJson == "{}") "" else fullEnvelope.revsJson)
            applySnapshot(fullEnvelope.snapshot, partial = false, epochAtStart = epochAtStart)
        } else {
            setStoredRevsJson("")
            val decoded = heavyFfiSemaphore.withPermit {
                ProtocolJson.decodeFromString<StateSnapshot>(invokeString("SnapshotJSON"))
            }
            applySnapshot(
                decoded,
                partial = false,
                epochAtStart = epochAtStart,
            )
        }
    }

    private fun copyWithFreshConnectionFields(
        snap: StateSnapshot,
        currentHosts: List<HostState>,
        epochAtStart: Map<String, Long>,
    ): StateSnapshot {
        val hosts = overlayFreshConnectionFields(snap.hosts, currentHosts, epochAtStart)
        return if (hosts === snap.hosts) snap else snap.copy(hosts = hosts)
    }

    private fun overlayFreshConnectionFields(
        decodedHosts: List<HostState>,
        currentHosts: List<HostState>,
        epochAtStart: Map<String, Long>,
    ): List<HostState> {
        val currentEpochs = phaseLock.withLock { HashMap(phaseEpochByHost) }
        if (currentEpochs.isEmpty()) return decodedHosts
        val currentById = HashMap<String, HostState>(currentHosts.size)
        for (hs in currentHosts) currentById[hs.host.id] = hs
        var changed = false
        val out = ArrayList<HostState>(decodedHosts.size)
        for (hs in decodedHosts) {
            val now = currentEpochs[hs.host.id] ?: 0L
            val start = epochAtStart[hs.host.id] ?: 0L
            val fresh = if (now > start) currentById[hs.host.id] else null
            if (fresh != null) {
                changed = true
                out.add(
                    hs.copy(
                        phase = fresh.phase,
                        activeMode = fresh.activeMode,
                        host = hs.host.copy(connected = fresh.host.connected),
                        lastError = fresh.lastError,
                    ),
                )
            } else {
                out.add(hs)
            }
        }
        return if (changed) out else decodedHosts
    }

    private fun clearPublishedTimelineFlags(snap: StateSnapshot): StateSnapshot {
        var changed = false
        val cleaned = LinkedHashMap<String, SessionTimeline>(snap.timelines.size)
        for ((sid, timeline) in snap.timelines) {
            if (timeline.messagesDeltaOnly || timeline.thoughtsDeltaOnly || timeline.contentAppends.isNotEmpty()) {
                changed = true
                cleaned[sid] = timeline.copy(
                    messagesDeltaOnly = false,
                    thoughtsDeltaOnly = false,
                    contentAppends = emptyMap(),
                )
            } else {
                cleaned[sid] = timeline
            }
        }
        return if (changed) snap.copy(timelines = cleaned) else snap
    }

    private fun startEventPumps() {
        clientScope.launch {
            for (event in issuedTokenChannel) {
                _issuedTokens.emit(event)
            }
        }
        clientScope.launch {
            for (event in securityAlertChannel) {
                _securityAlerts.emit(event)
            }
        }
        clientScope.launch {
            for (event in ptyChannel) {
                when (event) {
                    is PtyStreamEvent.Output -> _ptyOutput.emit(event.event)
                    is PtyStreamEvent.Closed -> _ptyClosed.emit(event.event)
                }
            }
        }
    }

    private fun offerPty(event: PtyStreamEvent) {
        if (ptyChannel.trySend(event).isSuccess) return
        if (closeSignal.isCompleted || isClosed()) return
        runCatching {
            runBlocking {
                select<Unit> {
                    ptyChannel.onSend(event) {}
                    closeSignal.onAwait { }
                }
            }
        }
    }

    private fun bumpPhaseEpoch(hostId: String) {
        if (hostId.isBlank()) return
        phaseLock.withLock {
            phaseEpochByHost[hostId] = (phaseEpochByHost[hostId] ?: 0L) + 1L
        }
    }

    private fun copyPhaseEpochs(): Map<String, Long> =
        phaseLock.withLock { HashMap(phaseEpochByHost) }

    private fun parseErrArgs(errArgsJSON: String): Map<String, String> {
        if (errArgsJSON.isBlank()) return emptyMap()
        return runCatching {
            ProtocolJson.decodeFromString<Map<String, String>>(errArgsJSON)
        }.getOrDefault(emptyMap())
    }

    private fun hasIncompleteTimelinesForHost(hostId: String): Boolean {
        val trimmed = hostId.trim()
        val snap = _state.value.snapshot
        return snap.sessions.values.any { sess ->
            !sess.archived &&
                sess.hostId.trim() == trimmed &&
                (sess.status == ProtocolConstants.SESSION_RUNNING ||
                    sess.status == ProtocolConstants.SESSION_WAITING_APPROVAL) &&
                snap.timelines[sess.id]?.timelineIncomplete == true
        }
    }

    private fun triggerAutoHydrateOnce(hostId: String) {
        if (hostId.isBlank()) return
        val shouldStart = hydrateLock.withLock {
            if (hostId in hydratedHosts || hostId in hydratingHosts) {
                false
            } else {
                hydratingHosts.add(hostId)
                true
            }
        }
        if (!shouldStart) return
        _state.update { cur ->
            val updated = cur.snapshot.hosts.map { hs ->
                if (hs.host.id == hostId) hs.copy(hydrating = true) else hs
            }
            cur.copy(snapshot = cur.snapshot.copy(hosts = updated))
        }
        clientScope.launch {
            try {
                val res = hydrateHostWorkspace(hostId)
                if (res.isSuccess && !hasIncompleteTimelinesForHost(hostId)) {
                    hydrateLock.withLock { hydratedHosts.add(hostId) }
                }
            } finally {
                hydrateLock.withLock { hydratingHosts.remove(hostId) }
                runCatching { refreshSnapshotInternal() }
            }
        }
    }

    override suspend fun restoreHosts(records: List<StoredHostRecord>) {
        withContext(ioDispatcher) {
            records.forEach { rec ->
                runCatching {
                    // Pass persisted initial_seq for fast host-level ConnectHost delta catch-up;
                    // PHASE_LIVE auto-hydration (Pool.HydrateHostWorkspace Phase 3) backfills
                    // full per-session conversation timelines idempotently via events.replay(session_id).
                    val specJson = buildJsonObject {
                        put("host", ProtocolJson.encodeToJsonElement(rec.host))
                        if (rec.token.isNotBlank()) put("token", JsonPrimitive(rec.token))
                        if (rec.lastSeq > 0L) put("initial_seq", JsonPrimitive(rec.lastSeq))
                    }.toString()
                    invokeString("RegisterHostJSON", arg(specJson))
                }
            }
            runCatching { refreshSnapshotInternal() }
        }
    }

    override suspend fun hydrateHostWorkspace(hostId: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                if (isClosed()) return@runCatching
                // Perform network hydration OUTSIDE snapshotExecutor so live snapshot refreshes
                // are never starved while 5G/relay replay runs, and zero SnapshotJSON string
                // is allocated during the network call.
                invokeUnit("HydrateHostWorkspace", arg(hostId))
                refreshSnapshotInternal()
            }
        }

    override suspend fun hydrateSessionTimeline(hostId: String, sessionId: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                if (isClosed()) return@runCatching
                sessionId.trim().takeIf { it.isNotEmpty() }?.let { sid ->
                    revsLock.withLock { lastKeptSessionId = sid }
                }
                invokeUnit("HydrateSessionTimeline", arg(hostId), arg(sessionId))
                refreshSnapshotInternal(forceFull = false)
            }
        }

    override suspend fun addHostManually(host: HostInfo, token: String, initialSeq: Long): Result<HostInfo> =
        withContext(ioDispatcher) {
            runCatching {
                val specJson = buildJsonObject {
                    put("host", ProtocolJson.encodeToJsonElement(host))
                    if (token.isNotBlank()) put("token", JsonPrimitive(token))
                    if (initialSeq > 0L) put("initial_seq", JsonPrimitive(initialSeq))
                }.toString()
                val raw = invokeString("RegisterHostJSON", arg(specJson))
                val registered = ProtocolJson.decodeFromString<HostInfo>(raw)
                refreshSnapshotInternal()
                registered
            }
        }

    override suspend fun registerAndConnectPairing(bundleJson: String): Result<HostInfo> =
        withContext(ioDispatcher) {
            runCatching {
                val hostJson = invokeString("RegisterPairingJSON", arg(bundleJson))
                val host = ProtocolJson.decodeFromString<HostInfo>(hostJson)
                refreshSnapshotInternal()
                invokeUnit("ConnectHost", arg(host.id))
                refreshSnapshotInternal()
                _state.value.snapshot.hosts.firstOrNull { it.host.id == host.id }?.host ?: host
            }
        }

    override suspend fun connectHost(hostId: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                invokeUnit("ConnectHost", arg(hostId))
                refreshSnapshotInternal()
            }
        }

    override suspend fun disconnectHost(hostId: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                hydrateLock.withLock { hydratedHosts.remove(hostId) }
                invokeUnit("DisconnectHost", arg(hostId))
                refreshSnapshotInternal()
            }
        }

    override suspend fun resumeConnections(): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                invokeUnit("ResumeConnections")
                refreshSnapshotInternal()
            }
        }

    override suspend fun removeHost(hostId: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                hydrateLock.withLock {
                    hydratedHosts.remove(hostId)
                    hydratingHosts.remove(hostId)
                }
                runCatching { invokeUnit("DisconnectHost", arg(hostId)) }
                invokeUnit("RemoveHost", arg(hostId))
                refreshSnapshotInternal()
                _state.update { cur ->
                    cur.copy(
                        snapshot = cur.snapshot.copy(
                            hosts = cur.snapshot.hosts.filterNot { it.host.id == hostId },
                        ),
                        liveActivitySnapshot = null,
                        precomputedGroupedSessions = emptyMap(),
                    )
                }
            }
        }

    override suspend fun refreshSnapshot(): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching { refreshSnapshotInternal(forceFull = true) }
        }

    override suspend fun fetchSessionDigest(hostId: String, sessionId: String): Result<SessionDigest> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = invokeString("GetSessionDigestJSON", arg(hostId), arg(sessionId))
                val digest = ProtocolJson.decodeFromString<SessionDigest>(raw)
                _state.update { cur -> cur.copy(digests = cur.digests + (sessionId to digest)) }
                digest
            }
        }

    override suspend fun sessionActivitySummary(sessionId: String): Result<ActivitySummary> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = invokeString("SessionActivitySummaryJSON", arg(sessionId))
                ProtocolJson.decodeFromString<ActivitySummary>(raw)
            }
        }

    override fun groupedSessions(
        groupMode: SessionGroupMode,
        sortOrder: SessionSortOrder,
        query: String,
    ): List<SidebarGroup> =
        SidebarGroupingFallback.sanitizeGroups(
            runCatching {
                val raw = invokeString(
                    "GroupedSessionsJSON",
                    arg(groupMode.wireValue),
                    arg(sortOrder.wireValue),
                    arg(query),
                )
                ProtocolJson.decodeFromString<List<SidebarGroup>>(raw)
            }.getOrElse {
                SidebarGroupingFallback.groupSessions(state.value.snapshot, groupMode, sortOrder, query)
            },
        )

    override suspend fun groupedSessionsJSON(
        groupMode: String,
        sortOrder: String,
        query: String,
    ): String =
        withContext(ioDispatcher) {
            runCatching {
                invokeString("GroupedSessionsJSON", arg(groupMode), arg(sortOrder), arg(query))
            }.getOrElse {
                ProtocolJson.encodeToString(
                    SidebarGroupingFallback.groupSessions(
                        snap = state.value.snapshot,
                        mode = groupMode,
                        sortOrder = sortOrder,
                        query = query,
                    ),
                )
            }
        }

    override suspend fun startTurn(hostId: String, sessionId: String, prompt: String, clientMsgId: String): Result<String> =
        withContext(ioDispatcher) {
            runCatching {
                val id = invokeString("StartTurnWithID", arg(hostId), arg(sessionId), arg(prompt), arg(clientMsgId))
                refreshSnapshotInternal()
                id
            }
        }

    override suspend fun steerTurn(
        hostId: String,
        sessionId: String,
        turnId: String,
        instruction: String,
        clientMsgId: String,
    ): Result<String> =
        withContext(ioDispatcher) {
            runCatching {
                val id = invokeString("SteerTurnWithID", arg(hostId), arg(sessionId), arg(turnId), arg(instruction), arg(clientMsgId))
                refreshSnapshotInternal()
                id
            }
        }

    override suspend fun retryOptimistic(clientMsgId: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                invokeUnit("RetryOptimistic", arg(clientMsgId))
                refreshSnapshotInternal()
            }
        }

    override suspend fun dismissOptimistic(clientMsgId: String): Boolean =
        withContext(ioDispatcher) {
            val removed = runCatching { invokeBool("DismissOptimistic", arg(clientMsgId)) }.getOrDefault(false)
            if (removed) refreshSnapshotInternal()
            removed
        }

    override suspend fun cancelTurn(hostId: String, sessionId: String, turnId: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                invokeUnit("CancelTurn", arg(hostId), arg(sessionId), arg(turnId))
                refreshSnapshotInternal()
            }
        }

    override suspend fun respondApproval(
        hostId: String,
        sessionId: String,
        approvalId: String,
        decision: String,
        note: String,
    ): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                invokeUnit("RespondApproval", arg(hostId), arg(sessionId), arg(approvalId), arg(decision), arg(note))
                refreshSnapshotInternal()
            }
        }

    override suspend fun respondQuestion(
        hostId: String,
        sessionId: String,
        approvalId: String,
        answers: List<QuestionAnswer>,
        cancelled: Boolean,
    ): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                val answersJson = if (cancelled) "[]" else ProtocolJson.encodeToString(answers)
                invokeUnit(
                    "RespondQuestionJSON",
                    arg(hostId),
                    arg(sessionId),
                    arg(approvalId),
                    arg(answersJson),
                    arg(cancelled),
                )
                refreshSnapshotInternal()
            }
        }

    override suspend fun openProject(hostId: String, rootPath: String): Result<Project> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = invokeString("OpenProjectJSON", arg(hostId), arg(rootPath))
                val proj = ProtocolJson.decodeFromString<Project>(raw)
                refreshSnapshotInternal()
                proj
            }
        }

    override suspend fun browseProjectDirs(
        hostId: String,
        path: String,
        includeHidden: Boolean,
        query: String,
        limit: Int,
    ): Result<BrowseProjectDirsResult> =
        withContext(ioDispatcher) {
            runCatching {
                val params = ProtocolJson.encodeToString(
                    BrowseProjectDirsParams(
                        path = path,
                        includeHidden = includeHidden,
                        query = query,
                        limit = limit,
                    ),
                )
                val raw = invokeString("BrowseProjectDirsJSON", arg(hostId), arg(params))
                ProtocolJson.decodeFromString<BrowseProjectDirsResult>(raw)
            }
        }

    override suspend fun openProjectWithName(hostId: String, rootPath: String, name: String): Result<Project> =
        withContext(ioDispatcher) {
            runCatching {
                val params = buildJsonObject {
                    put("root_path", JsonPrimitive(rootPath))
                    if (name.isNotBlank()) put("name", JsonPrimitive(name))
                }.toString()
                val raw = invokeString("OpenProjectParamsJSON", arg(hostId), arg(params))
                val proj = ProtocolJson.decodeFromString<Project>(raw)
                refreshSnapshotInternal()
                proj
            }
        }

    override suspend fun removeProject(hostId: String, projectId: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                invokeUnit("RemoveProject", arg(hostId), arg(projectId))
                refreshSnapshotInternal()
            }
        }

    override suspend fun reorderProjects(
        hostId: String,
        projectIds: List<String>,
    ): Result<List<Project>> =
        withContext(ioDispatcher) {
            runCatching {
                val encoded = ProtocolJson.encodeToString(ListSerializer(String.serializer()), projectIds)
                val raw = invokeString("ReorderProjectsJSON", arg(hostId), arg(encoded))
                val ordered = ProtocolJson.decodeFromString<List<Project>>(raw)
                refreshSnapshotInternal()
                ordered
            }
        }

    override suspend fun listWorktrees(hostId: String, projectId: String): Result<List<WorktreeInfo>> =
        withContext(ioDispatcher) {
            runCatching { ProtocolJson.decodeFromString(invokeString("ListWorktreesJSON", arg(hostId), arg(projectId))) }
        }

    override suspend fun createWorktree(hostId: String, projectId: String, branch: String, baseBranch: String): Result<WorktreeInfo> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = invokeString("CreateWorktreeJSON", arg(hostId), arg(projectId), arg(branch), arg(baseBranch))
                val wt = ProtocolJson.decodeFromString<WorktreeInfo>(raw)
                refreshSnapshotInternal()
                wt
            }
        }

    override suspend fun diffWorktree(hostId: String, worktreeId: String): Result<DiffUpdatedPayload> =
        withContext(ioDispatcher) {
            runCatching {
                heavyFfiSemaphore.withPermit {
                    ProtocolJson.decodeFromString(invokeString("DiffWorktreeJSON", arg(hostId), arg(worktreeId)))
                }
            }
        }

    override suspend fun mergeWorktreeJSON(
        hostId: String,
        projectId: String,
        worktreeId: String,
        sourceBranch: String,
        targetBranch: String,
        strategy: String,
        commitMessage: String,
    ): Result<String> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = invokeString(
                    "MergeWorktreeJSON",
                    arg(hostId),
                    arg(projectId),
                    arg(worktreeId),
                    arg(sourceBranch),
                    arg(targetBranch),
                    arg(strategy),
                    arg(commitMessage),
                )
                refreshSnapshotInternal()
                raw
            }
        }

    override suspend fun removeWorktree(hostId: String, projectId: String, worktreeId: String, force: Boolean): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                invokeUnit("RemoveWorktree", arg(hostId), arg(projectId), arg(worktreeId), arg(force))
                refreshSnapshotInternal()
            }
        }

    override suspend fun listBranches(hostId: String, projectId: String): Result<List<BranchRef>> =
        withContext(ioDispatcher) {
            runCatching {
                val list = ProtocolJson.decodeFromString<List<BranchRef>>(invokeString("ListBranchesJSON", arg(hostId), arg(projectId)))
                _state.update { cur -> cur.copy(snapshot = cur.snapshot.copy(branches = cur.snapshot.branches + (projectId to list))) }
                list
            }
        }

    override suspend fun listWorktreeFiles(hostId: String, worktreeId: String, query: String, limit: Int): Result<ListWorktreeFilesResult> =
        withContext(ioDispatcher) {
            runCatching {
                val res = heavyFfiSemaphore.withPermit {
                    ProtocolJson.decodeFromString<ListWorktreeFilesResult>(
                        invokeString("ListWorktreeFilesJSON", arg(hostId), arg(worktreeId), arg(query), arg(limit.toLong())),
                    )
                }
                if (query.isBlank() && worktreeId.isNotBlank()) {
                    _state.update { cur ->
                        cur.copy(snapshot = cur.snapshot.copy(worktreeFiles = cur.snapshot.worktreeFiles + (worktreeId to res.files)))
                    }
                }
                res
            }
        }

    override suspend fun applyHunk(hostId: String, worktreeId: String, patch: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                invokeUnit("ApplyHunk", arg(hostId), arg(worktreeId), arg(patch))
                refreshSnapshotInternal()
            }
        }

    override suspend fun revertHunk(hostId: String, worktreeId: String, patch: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                invokeUnit("RevertHunk", arg(hostId), arg(worktreeId), arg(patch))
                refreshSnapshotInternal()
            }
        }

    override suspend fun createSession(
        hostId: String,
        projectId: String,
        worktreeId: String,
        title: String,
        harness: String,
        model: String,
        accessMode: String,
        createWorktree: Boolean,
    ): Result<Session> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = invokeString(
                    "CreateSessionJSON",
                    arg(hostId),
                    arg(projectId),
                    arg(worktreeId),
                    arg(title),
                    arg(harness),
                    arg(model),
                    arg(accessMode),
                    arg(createWorktree),
                )
                val sess = ProtocolJson.decodeFromString<Session>(raw)
                refreshSnapshotInternal()
                sess
            }
        }

    override suspend fun createSessionAdvanced(
        hostId: String,
        projectId: String,
        worktreeId: String,
        worktreeBranch: String,
        baseBranch: String,
        title: String,
        harness: String,
        model: String,
        reasoningEffort: String,
        accessMode: String,
        createWorktree: Boolean,
        locale: String,
    ): Result<Session> =
        withContext(ioDispatcher) {
            runCatching {
                val params = buildJsonObject {
                    put("project_id", JsonPrimitive(projectId))
                    if (worktreeId.isNotBlank()) put("worktree_id", JsonPrimitive(worktreeId))
                    if (createWorktree) put("create_worktree", JsonPrimitive(true))
                    if (worktreeBranch.isNotBlank()) put("worktree_branch", JsonPrimitive(worktreeBranch))
                    if (baseBranch.isNotBlank()) put("base_branch", JsonPrimitive(baseBranch))
                    if (title.isNotBlank()) put("title", JsonPrimitive(title))
                    if (harness.isNotBlank()) put("harness", JsonPrimitive(harness))
                    if (model.isNotBlank()) put("model", JsonPrimitive(model))
                    if (reasoningEffort.isNotBlank()) put("reasoning_effort", JsonPrimitive(reasoningEffort))
                    if (accessMode.isNotBlank()) put("access_mode", JsonPrimitive(accessMode))
                    if (locale.isNotBlank()) put("locale", JsonPrimitive(locale))
                }.toString()
                val raw = invokeString("CreateSessionParamsJSON", arg(hostId), arg(params))
                val sess = ProtocolJson.decodeFromString<Session>(raw)
                refreshSnapshotInternal()
                sess
            }
        }

    override suspend fun listSessions(hostId: String, projectId: String, includeArchived: Boolean): Result<List<Session>> =
        withContext(ioDispatcher) {
            runCatching {
                val params = buildJsonObject {
                    if (projectId.isNotBlank()) put("project_id", JsonPrimitive(projectId))
                    if (includeArchived) put("include_archived", JsonPrimitive(true))
                }.toString()
                ProtocolJson.decodeFromString(invokeString("ListSessionsParamsJSON", arg(hostId), arg(params)))
            }
        }

    override suspend fun getSession(hostId: String, sessionId: String): Result<Session> =
        withContext(ioDispatcher) {
            runCatching { ProtocolJson.decodeFromString(invokeString("GetSessionJSON", arg(hostId), arg(sessionId))) }
        }

    override suspend fun setSessionHarness(hostId: String, sessionId: String, harness: String, model: String): Result<Session> =
        withContext(ioDispatcher) {
            runCatching {
                val sess = ProtocolJson.decodeFromString<Session>(
                    invokeString("SetSessionHarnessJSON", arg(hostId), arg(sessionId), arg(harness), arg(model)),
                )
                refreshSnapshotInternal()
                sess
            }
        }

    override suspend fun setSessionHarnessWithEffort(
        hostId: String,
        sessionId: String,
        harness: String,
        model: String,
        reasoningEffort: String,
    ): Result<Session> =
        withContext(ioDispatcher) {
            runCatching {
                val params = buildJsonObject {
                    put("session_id", JsonPrimitive(sessionId))
                    put("harness", JsonPrimitive(harness))
                    if (model.isNotBlank()) put("model", JsonPrimitive(model))
                    if (reasoningEffort.isNotBlank()) put("reasoning_effort", JsonPrimitive(reasoningEffort))
                }.toString()
                val sess = ProtocolJson.decodeFromString<Session>(invokeString("SetSessionHarnessParamsJSON", arg(hostId), arg(params)))
                refreshSnapshotInternal()
                sess
            }
        }

    override suspend fun moveSessionWorktree(
        hostId: String,
        sessionId: String,
        worktreeId: String,
        branch: String,
        baseBranch: String,
        createWorktree: Boolean,
    ): Result<Session> =
        withContext(ioDispatcher) {
            runCatching {
                val sess = ProtocolJson.decodeFromString<Session>(
                    invokeString(
                        "MoveSessionWorktreeJSON",
                        arg(hostId),
                        arg(sessionId),
                        arg(worktreeId),
                        arg(branch),
                        arg(baseBranch),
                        arg(createWorktree),
                    ),
                )
                refreshSnapshotInternal()
                sess
            }
        }

    override suspend fun previewSessionHandoff(hostId: String, sessionId: String, targetHarness: String): Result<ContextHandoffPacket> =
        withContext(ioDispatcher) {
            runCatching {
                ProtocolJson.decodeFromString(
                    invokeString("PreviewSessionHandoffJSON", arg(hostId), arg(sessionId), arg(targetHarness)),
                )
            }
        }

    override suspend fun renameSession(hostId: String, sessionId: String, title: String): Result<Session> =
        withContext(ioDispatcher) {
            runCatching {
                val sess = ProtocolJson.decodeFromString<Session>(invokeString("RenameSessionJSON", arg(hostId), arg(sessionId), arg(title)))
                refreshSnapshotInternal()
                sess
            }
        }

    override suspend fun archiveSession(hostId: String, sessionId: String, archived: Boolean): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                invokeUnit("ArchiveSession", arg(hostId), arg(sessionId), arg(archived))
                refreshSnapshotInternal()
            }
        }

    override suspend fun sleepSession(hostId: String, sessionId: String): Result<Session> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = invokeString("SleepSessionJSON", arg(hostId), arg(sessionId))
                val sess = ProtocolJson.decodeFromString<Session>(raw)
                refreshSnapshotInternal()
                sess
            }
        }

    override suspend fun setSessionState(
        hostId: String,
        sessionId: String,
        unread: Boolean?,
        muted: Boolean?,
        pinned: Boolean?,
    ): Result<Session> =
        withContext(ioDispatcher) {
            runCatching {
                val paramsJson = buildJsonObject {
                    put("session_id", JsonPrimitive(sessionId))
                    if (unread != null) put("unread", JsonPrimitive(unread))
                    if (muted != null) put("muted", JsonPrimitive(muted))
                    if (pinned != null) put("pinned", JsonPrimitive(pinned))
                }.toString()
                val raw = invokeString("SetSessionStateParamsJSON", arg(hostId), arg(paramsJson))
                val sess = ProtocolJson.decodeFromString<Session>(raw)
                val resolvedId = sess.id.ifBlank { sessionId }
                if (resolvedId.isNotBlank()) {
                    _state.update { cur ->
                        val nextSessions = applyPatchedSessionStateToSessions(
                            currentSessions = cur.snapshot.sessions,
                            resolvedId = resolvedId,
                            decodedSession = sess,
                            unread = unread,
                            muted = muted,
                            pinned = pinned,
                        )
                        if (nextSessions === cur.snapshot.sessions) {
                            cur
                        } else {
                            cur.copy(
                                snapshot = cur.snapshot.copy(
                                    sessions = nextSessions,
                                ),
                            )
                        }
                    }
                }
                // Signal delta refresh; mergePartialBridgeSnapshot preserves untouched timelines
                // and backfills automatically on missing delta base.
                snapshotSignals.trySend(-1L)
                sess
            }
        }

    override suspend fun deleteSession(hostId: String, sessionId: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                invokeUnit("DeleteSession", arg(hostId), arg(sessionId))
                refreshSnapshotInternal()
            }
        }

    override suspend fun setSessionModel(hostId: String, sessionId: String, model: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                invokeUnit("SetSessionModel", arg(hostId), arg(sessionId), arg(model))
                refreshSnapshotInternal()
            }
        }

    override suspend fun setSessionModelWithEffort(hostId: String, sessionId: String, model: String, reasoningEffort: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                val params = buildJsonObject {
                    put("session_id", JsonPrimitive(sessionId))
                    if (model.isNotBlank()) put("model", JsonPrimitive(model))
                    if (reasoningEffort.isNotBlank()) put("reasoning_effort", JsonPrimitive(reasoningEffort))
                }.toString()
                invokeUnit("SetSessionModelParamsJSON", arg(hostId), arg(params))
                refreshSnapshotInternal()
            }
        }

    override suspend fun setSessionAccessMode(hostId: String, sessionId: String, mode: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                invokeUnit("SetSessionAccessMode", arg(hostId), arg(sessionId), arg(mode))
                refreshSnapshotInternal()
            }
        }

    override suspend fun listSessionCommands(hostId: String, sessionId: String): Result<List<SlashCommand>> =
        withContext(ioDispatcher) {
            runCatching {
                val cmds = ProtocolJson.decodeFromString<List<SlashCommand>>(
                    invokeString("ListSessionCommandsJSON", arg(hostId), arg(sessionId)),
                )
                _state.update { cur -> cur.copy(snapshot = cur.snapshot.copy(sessionCommands = cur.snapshot.sessionCommands + (sessionId to cmds))) }
                cmds
            }
        }

    override suspend fun refreshHarnessModels(hostId: String, harness: String, force: Boolean): Result<List<HarnessInfo>> =
        withContext(ioDispatcher) {
            runCatching {
                val list = ProtocolJson.decodeFromString<List<HarnessInfo>>(
                    invokeString("RefreshHarnessModelsJSON", arg(hostId), arg(harness), arg(force)),
                )
                refreshSnapshotInternal()
                list
            }
        }

    override suspend fun startTurnWithAttachments(
        hostId: String,
        sessionId: String,
        prompt: String,
        attachments: List<ContextAttachment>,
        clientMsgId: String,
    ): Result<String> =
        withContext(ioDispatcher) {
            runCatching {
                val params = buildJsonObject {
                    put("session_id", JsonPrimitive(sessionId))
                    put("prompt", JsonPrimitive(prompt))
                    if (attachments.isNotEmpty()) put("attachments", ProtocolJson.encodeToJsonElement(attachments))
                    if (clientMsgId.isNotBlank()) put("client_msg_id", JsonPrimitive(clientMsgId))
                }.toString()
                val id = invokeString("StartTurnParamsJSON", arg(hostId), arg(params))
                refreshSnapshotInternal()
                id
            }
        }

    override suspend fun steerTurnWithAnnotations(
        hostId: String,
        sessionId: String,
        turnId: String,
        instruction: String,
        annotations: List<InlineAnnotation>,
        clientMsgId: String,
    ): Result<String> =
        withContext(ioDispatcher) {
            runCatching {
                val params = buildJsonObject {
                    put("session_id", JsonPrimitive(sessionId))
                    if (turnId.isNotBlank()) put("turn_id", JsonPrimitive(turnId))
                    put("instruction", JsonPrimitive(instruction))
                    if (annotations.isNotEmpty()) put("annotations", ProtocolJson.encodeToJsonElement(annotations))
                    if (clientMsgId.isNotBlank()) put("client_msg_id", JsonPrimitive(clientMsgId))
                }.toString()
                val id = invokeString("SteerTurnParamsJSON", arg(hostId), arg(params))
                refreshSnapshotInternal()
                id
            }
        }

    override suspend fun queueTurn(
        hostId: String,
        sessionId: String,
        prompt: String,
        attachments: List<ContextAttachment>,
    ): Result<QueueTurnResult> =
        withContext(ioDispatcher) {
            runCatching {
                val params = buildJsonObject {
                    put("session_id", JsonPrimitive(sessionId))
                    put("prompt", JsonPrimitive(prompt))
                    if (attachments.isNotEmpty()) put("attachments", ProtocolJson.encodeToJsonElement(attachments))
                }.toString()
                val res = ProtocolJson.decodeFromString<QueueTurnResult>(invokeString("QueueTurnJSON", arg(hostId), arg(params)))
                refreshSnapshotInternal()
                res
            }
        }

    override suspend fun dequeueTurn(hostId: String, sessionId: String, queueId: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                invokeUnit("DequeueTurn", arg(hostId), arg(sessionId), arg(queueId))
                refreshSnapshotInternal()
            }
        }

    override suspend fun sendMessage(
        hostId: String,
        sessionId: String,
        prompt: String,
        attachments: List<ContextAttachment>,
        annotations: List<InlineAnnotation>,
        delivery: String,
        clientMsgId: String,
    ): Result<SendTurnResult> =
        withContext(ioDispatcher) {
            runCatching {
                val params = buildJsonObject {
                    put("session_id", JsonPrimitive(sessionId))
                    put("prompt", JsonPrimitive(prompt))
                    if (attachments.isNotEmpty()) put("attachments", ProtocolJson.encodeToJsonElement(attachments))
                    if (annotations.isNotEmpty()) put("annotations", ProtocolJson.encodeToJsonElement(annotations))
                    if (delivery.isNotBlank()) put("delivery", JsonPrimitive(delivery))
                    if (clientMsgId.isNotBlank()) put("client_msg_id", JsonPrimitive(clientMsgId))
                }.toString()
                val res = ProtocolJson.decodeFromString<SendTurnResult>(
                    invokeString("SendMessageJSON", arg(hostId), arg(params)),
                )
                refreshSnapshotInternal()
                res
            }
        }

    override suspend fun promoteQueuedTurn(
        hostId: String,
        sessionId: String,
        queueId: String,
        interrupt: Boolean,
    ): Result<SendTurnResult> =
        withContext(ioDispatcher) {
            runCatching {
                val res = ProtocolJson.decodeFromString<SendTurnResult>(
                    invokeString("PromoteQueuedTurnJSON", arg(hostId), arg(sessionId), arg(queueId), arg(interrupt)),
                )
                refreshSnapshotInternal()
                res
            }
        }

    override suspend fun updatePlan(hostId: String, sessionId: String, steps: List<PlanStep>, sendToAgent: Boolean, note: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                val params = buildJsonObject {
                    put("session_id", JsonPrimitive(sessionId))
                    put("steps", ProtocolJson.encodeToJsonElement(steps))
                    put("send_to_agent", JsonPrimitive(sendToAgent))
                    if (note.isNotBlank()) put("note", JsonPrimitive(note))
                }.toString()
                invokeUnit("UpdatePlanJSON", arg(hostId), arg(params))
                refreshSnapshotInternal()
            }
        }

    override suspend fun submitAnnotationsJSON(hostId: String, paramsJson: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                invokeUnit("SubmitAnnotationsJSON", arg(hostId), arg(paramsJson))
                refreshSnapshotInternal()
            }
        }

    override suspend fun listMemories(hostId: String, projectId: String, sessionId: String, scope: String): Result<List<MemoryRecord>> =
        withContext(ioDispatcher) {
            runCatching {
                ProtocolJson.decodeFromString(invokeString("ListMemoriesJSON", arg(hostId), arg(projectId), arg(sessionId), arg(scope)))
            }
        }

    override suspend fun upsertMemoryJSON(hostId: String, paramsJson: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching { invokeUnit("UpsertMemoryJSON", arg(hostId), arg(paramsJson)) }
        }

    override suspend fun deleteMemory(
        hostId: String,
        projectId: String,
        scope: String,
        key: String,
    ): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                invokeUnit("DeleteMemory", arg(hostId), arg(projectId), arg(scope), arg(key))
            }
        }

    override suspend fun listWorkspaceArtifacts(
        hostId: String,
        projectId: String,
        worktreeId: String,
        query: String,
        category: String,
        limit: Int,
    ): Result<WorkspaceArtifactsResult> =
        withContext(ioDispatcher) {
            runCatching {
                heavyFfiSemaphore.withPermit {
                    val raw = invokeString(
                        "ListWorkspaceArtifactsJSON",
                        arg(hostId),
                        arg(projectId),
                        arg(worktreeId),
                        arg(query),
                        arg(category),
                        arg(limit.toLong()),
                    )
                    ProtocolJson.decodeFromString<WorkspaceArtifactsResult>(raw)
                }
            }
        }

    override suspend fun readWorkspaceFileChunk(
        hostId: String,
        projectId: String,
        worktreeId: String,
        filePath: String,
        offset: Long,
        maxBytes: Int,
    ): Result<WorkspaceReadFileResult> =
        withContext(ioDispatcher) {
            runCatching {
                heavyFfiSemaphore.withPermit {
                    val raw = invokeString(
                        "ReadWorkspaceFileChunkJSON",
                        arg(hostId),
                        arg(projectId),
                        arg(worktreeId),
                        arg(filePath),
                        arg(offset),
                        arg(maxBytes.toLong()),
                    )
                    ProtocolJson.decodeFromString<WorkspaceReadFileResult>(raw)
                }
            }
        }

    override suspend fun previewWorkspaceTable(
        hostId: String,
        projectId: String,
        worktreeId: String,
        filePath: String,
        sheet: String,
        offsetRow: Int,
        maxRows: Int,
        maxCols: Int,
    ): Result<WorkspaceTablePreview> =
        withContext(ioDispatcher) {
            runCatching {
                heavyFfiSemaphore.withPermit {
                    val raw = invokeString(
                        "PreviewWorkspaceTableJSON",
                        arg(hostId),
                        arg(projectId),
                        arg(worktreeId),
                        arg(filePath),
                        arg(sheet),
                        arg(offsetRow.toLong()),
                        arg(maxRows.toLong()),
                        arg(maxCols.toLong()),
                    )
                    ProtocolJson.decodeFromString<WorkspaceTablePreview>(raw)
                }
            }
        }

    override suspend fun stageWorkspaceAttachment(
        hostId: String,
        projectId: String,
        worktreeId: String,
        fileName: String,
        mimeType: String,
        dataBase64: String,
    ): Result<WorkspaceStageAttachmentResult> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = invokeString(
                    "StageWorkspaceAttachmentJSON",
                    arg(hostId),
                    arg(projectId),
                    arg(worktreeId),
                    arg(fileName),
                    arg(mimeType),
                    arg(dataBase64),
                )
                ProtocolJson.decodeFromString<WorkspaceStageAttachmentResult>(raw)
            }
        }

    override suspend fun listWorkspaceBackups(
        hostId: String,
        projectId: String,
        worktreeId: String,
        filePath: String,
    ): Result<WorkspaceBackupsResult> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = invokeString(
                    "ListWorkspaceBackupsJSON",
                    arg(hostId),
                    arg(projectId),
                    arg(worktreeId),
                    arg(filePath),
                )
                ProtocolJson.decodeFromString<WorkspaceBackupsResult>(raw)
            }
        }

    override suspend fun restoreWorkspaceBackup(
        hostId: String,
        projectId: String,
        worktreeId: String,
        backupId: String,
    ): Result<WorkspaceRestoreBackupResult> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = invokeString(
                    "RestoreWorkspaceBackupJSON",
                    arg(hostId),
                    arg(projectId),
                    arg(worktreeId),
                    arg(backupId),
                )
                ProtocolJson.decodeFromString<WorkspaceRestoreBackupResult>(raw)
            }
        }

    override suspend fun probeOfficeToolchain(
        hostId: String,
        force: Boolean,
    ): Result<OfficeToolchainReport> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = invokeString("ProbeOfficeToolchainJSON", arg(hostId), arg(force))
                ProtocolJson.decodeFromString<OfficeToolchainReport>(raw)
            }
        }

    override suspend fun getPeerPolicy(hostId: String, projectId: String): Result<PeerPolicy> =
        withContext(ioDispatcher) {
            runCatching { ProtocolJson.decodeFromString(invokeString("GetPeerPolicyJSON", arg(hostId), arg(projectId))) }
        }

    override suspend fun setPeerPolicy(hostId: String, projectId: String, policy: PeerPolicy): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                val params = buildJsonObject {
                    if (projectId.isNotBlank()) put("project_id", JsonPrimitive(projectId))
                    put("policy", JsonPrimitive(policy.policy))
                    put("ambient", JsonPrimitive(policy.ambient))
                    put("steer_on_conflict", JsonPrimitive(policy.steerOnConflict))
                    put("max_hop_depth", JsonPrimitive(policy.maxHopDepth))
                    put("token_cap", JsonPrimitive(policy.tokenCap))
                    put("wake_cooldown_sec", JsonPrimitive(policy.wakeCooldownSec))
                }.toString()
                invokeUnit("SetPeerPolicyJSON", arg(hostId), arg(params))
                refreshSnapshotInternal()
            }
        }

    override suspend fun listPeers(hostId: String, projectId: String): Result<PeerListResult> =
        withContext(ioDispatcher) {
            runCatching { ProtocolJson.decodeFromString(invokeString("ListPeersJSON", arg(hostId), arg(projectId))) }
        }

    override suspend fun listPeerMessages(hostId: String, projectId: String, sessionId: String, limit: Int): Result<PeerMessagesResult> =
        withContext(ioDispatcher) {
            runCatching {
                val params = buildJsonObject {
                    if (projectId.isNotBlank()) put("project_id", JsonPrimitive(projectId))
                    if (sessionId.isNotBlank()) {
                        put("session_id", JsonPrimitive(sessionId))
                        put("include_sent", JsonPrimitive(true))
                    }
                    if (limit > 0) put("limit", JsonPrimitive(limit))
                }.toString()
                ProtocolJson.decodeFromString(invokeString("ListPeerMessagesParamsJSON", arg(hostId), arg(params)))
            }
        }

    override suspend fun refreshHostPeers(hostId: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                invokeUnit("RefreshHostPeers", arg(hostId))
                refreshSnapshotInternal()
            }
        }

    override suspend fun createPairInvite(hostId: String): Result<PairingBundle> =
        withContext(ioDispatcher) {
            runCatching { ProtocolJson.decodeFromString(invokeString("CreatePairInviteJSON", arg(hostId))) }
        }

    override suspend fun listPairedClients(hostId: String): Result<List<PairedClient>> =
        withContext(ioDispatcher) {
            runCatching { ProtocolJson.decodeFromString(invokeString("ListPairedClientsJSON", arg(hostId))) }
        }

    override suspend fun revokePairedClient(hostId: String, clientId: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching { invokeUnit("RevokePairedClient", arg(hostId), arg(clientId)) }
        }

    override suspend fun registerPushDevice(
        hostId: String,
        params: RegisterPushDeviceParamsDto,
    ): Result<PushDeviceRecordDto> =
        withContext(ioDispatcher) {
            runCatching {
                val paramsJson = ProtocolJson.encodeToString(params)
                val raw = invokeString("RegisterPushDeviceJSON", arg(hostId), arg(paramsJson))
                ProtocolJson.decodeFromString<PushDeviceRecordDto>(raw)
            }
        }

    override suspend fun unregisterPushDevice(
        hostId: String,
        deviceId: String,
    ): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching { invokeUnit("UnregisterPushDevice", arg(hostId), arg(deviceId)) }
        }

    override suspend fun getPushStatus(hostId: String): Result<PushStatusResultDto> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = invokeString("PushStatusJSON", arg(hostId))
                ProtocolJson.decodeFromString<PushStatusResultDto>(raw)
            }
        }

    override suspend fun getUsageSummary(
        hostId: String,
        params: UsageSummaryParams,
    ): Result<UsageSummaryResult> =
        withContext(ioDispatcher) {
            runCatching {
                val paramsJson = ProtocolJson.encodeToString(params)
                val raw = invokeString("GetUsageSummaryJSON", arg(hostId), arg(paramsJson))
                ProtocolJson.decodeFromString<UsageSummaryResult>(raw)
            }
        }

    override suspend fun getUsageQuotas(
        hostId: String,
        params: UsageQuotasParams,
    ): Result<UsageQuotasResult> =
        withContext(ioDispatcher) {
            runCatching {
                val paramsJson = ProtocolJson.encodeToString(params)
                val raw = invokeString("GetUsageQuotasJSON", arg(hostId), arg(paramsJson))
                ProtocolJson.decodeFromString<UsageQuotasResult>(raw)
            }
        }

    override fun classifyApprovalBoundary(req: ApprovalRequest, workspaceRoot: String): String =
        runCatching {
            val raw = invokeString("ClassifyApprovalBoundaryJSON", arg(ProtocolJson.encodeToString(req)), arg(workspaceRoot))
            val obj = ProtocolJson.parseToJsonElement(raw) as? JsonObject
            (obj?.get("boundary") as? JsonPrimitive)?.contentOrNull.orEmpty()
        }.getOrElse { LocalProtocolRules.classifyApprovalBoundary(req, workspaceRoot) }
            .ifBlank { ProtocolConstants.BOUNDARY_COMMAND }

    override fun orderDiffFiles(files: List<DiffFileStat>, mode: String): List<OrderedDiffFile> =
        runCatching {
            ProtocolJson.decodeFromString<List<OrderedDiffFile>>(
                invokeString("OrderDiffFilesJSON", arg(ProtocolJson.encodeToString(files)), arg(mode)),
            )
        }.getOrElse { LocalProtocolRules.orderDiffFiles(files, mode) }

    override fun orderDiffFilesForWorkspace(
        files: List<DiffFileStat>,
        mode: String,
        workspaceKind: String,
    ): List<OrderedDiffFile> =
        runCatching {
            ProtocolJson.decodeFromString<List<OrderedDiffFile>>(
                invokeString(
                    "OrderDiffFilesForWorkspaceJSON",
                    arg(ProtocolJson.encodeToString(files)),
                    arg(mode),
                    arg(workspaceKind),
                ),
            )
        }.getOrElse { LocalProtocolRules.orderDiffFilesForWorkspace(files, mode, workspaceKind) }

    override fun extractMarkdownTables(markdown: String): List<MarkdownTableDto> =
        runCatching {
            ProtocolJson.decodeFromString<List<MarkdownTableDto>>(
                invokeString("ExtractMarkdownTablesJSON", arg(markdown)),
            )
        }.getOrElse { LocalProtocolRules.extractMarkdownTables(markdown) }

    override fun formatMarkdownTableTSV(table: MarkdownTableDto): String =
        runCatching {
            invokeString("FormatMarkdownTableTSV", arg(ProtocolJson.encodeToString(table)))
        }.getOrElse { LocalProtocolRules.formatMarkdownTableTSV(table) }

    override fun formatMarkdownTableCSV(table: MarkdownTableDto, withBom: Boolean): String =
        runCatching {
            invokeString(
                "FormatMarkdownTableCSV",
                arg(ProtocolJson.encodeToString(table)),
                arg(withBom),
            )
        }.getOrElse { LocalProtocolRules.formatMarkdownTableCSV(table, withBom) }

    override fun stripMarkdownToPlainText(markdown: String): String =
        runCatching {
            invokeString("StripMarkdownToPlainText", arg(markdown))
        }.getOrElse { LocalProtocolRules.stripMarkdownToPlainText(markdown) }

    override fun extractMarkdownOutline(markdown: String): List<OutlineHeadingDto> =
        if (!heavyFfiSemaphore.tryAcquire()) {
            LocalProtocolRules.extractMarkdownOutline(markdown)
        } else {
            try {
                runCatching {
                    ProtocolJson.decodeFromString<List<OutlineHeadingDto>>(
                        invokeString("ExtractMarkdownOutlineJSON", arg(markdown)),
                    )
                }.getOrElse { LocalProtocolRules.extractMarkdownOutline(markdown) }
            } finally {
                heavyFfiSemaphore.release()
            }
        }

    override fun parseUnifiedPatch(patch: String): List<ParsedDiffFile> =
        if (!heavyFfiSemaphore.tryAcquire()) {
            LocalProtocolRules.parseUnifiedPatch(patch)
        } else {
            try {
                runCatching {
                    ProtocolJson.decodeFromString<List<ParsedDiffFile>>(invokeString("ParseUnifiedPatchJSON", arg(patch)))
                }.getOrElse { LocalProtocolRules.parseUnifiedPatch(patch) }
            } finally {
                heavyFfiSemaphore.release()
            }
        }

    override fun formatSingleHunkPatch(file: ParsedDiffFile, hunkIndex: Int): Result<String> =
        runCatching {
            invokeString("FormatSingleHunkPatchJSON", arg(ProtocolJson.encodeToString(file)), arg(hunkIndex.toLong()))
        }

    // Layer 1 Shared Go Presenter APIs
    override fun buildInterleavedTimeline(sessionId: String): List<TimelineRenderItemDto> =
        LocalPresenterRules.ensureUniqueTimelineRenderKeys(
            if (!heavyFfiSemaphore.tryAcquire()) {
                LocalPresenterRules.buildInterleavedTimeline(state.value.snapshot, sessionId)
            } else {
                try {
                    runCatching {
                        ProtocolJson.decodeFromString<List<TimelineRenderItemDto>>(invokeString("BuildInterleavedTimelineJSON", arg(sessionId)))
                    }.getOrElse { LocalPresenterRules.buildInterleavedTimeline(state.value.snapshot, sessionId) }
                } finally {
                    heavyFfiSemaphore.release()
                }
            },
        )

    override fun buildAttentionBuckets(): AttentionBucketsDto =
        runCatching {
            ProtocolJson.decodeFromString<AttentionBucketsDto>(invokeString("BuildAttentionBucketsJSON"))
        }.getOrElse { LocalPresenterRules.buildAttentionBuckets(state.value.snapshot) }

    override fun validateLinearMerge(
        strategy: String,
        commitMessage: String,
        projectName: String,
        sessionTitle: String,
    ): MergeValidationResultDto =
        runCatching {
            ProtocolJson.decodeFromString<MergeValidationResultDto>(
                invokeString("ValidateLinearMergeJSON", arg(strategy), arg(commitMessage), arg(projectName), arg(sessionTitle)),
            )
        }.getOrElse { LocalPresenterRules.validateLinearMerge(strategy, commitMessage, projectName, sessionTitle) }

    override fun rankWorktreeFiles(
        files: List<String>,
        modified: List<String>,
        query: String,
        limit: Int,
    ): List<RankedFileCandidateDto> =
        runCatching {
            ProtocolJson.decodeFromString<List<RankedFileCandidateDto>>(
                invokeString(
                    "RankWorktreeFilesJSON",
                    arg(ProtocolJson.encodeToString(files)),
                    arg(ProtocolJson.encodeToString(modified)),
                    arg(query),
                    arg(limit.toLong()),
                ),
            )
        }.getOrElse { LocalPresenterRules.rankWorktreeFiles(files, modified, query, limit) }

    override fun windowPlanSteps(steps: List<PlanStep>, maxUnwindowed: Int, windowSize: Int): List<PlanStep> =
        runCatching {
            ProtocolJson.decodeFromString<List<PlanStep>>(
                invokeString(
                    "WindowPlanStepsJSON",
                    arg(ProtocolJson.encodeToString(steps)),
                    arg(maxUnwindowed.toLong()),
                    arg(windowSize.toLong()),
                ),
            )
        }.getOrElse { LocalPresenterRules.windowPlanSteps(steps, maxUnwindowed, windowSize) }

    override fun computeLiveActivityState(): LiveActivitySnapshotDto =
        runCatching {
            ProtocolJson.decodeFromString<LiveActivitySnapshotDto>(invokeString("ComputeLiveActivityStateJSON"))
        }.getOrElse { LocalPresenterRules.computeLiveActivityState(state.value.snapshot) }

    override suspend fun openPty(hostId: String, worktreeId: String, cwd: String, cols: Int, rows: Int): Result<String> =
        withContext(ioDispatcher) {
            runCatching {
                val params = buildJsonObject {
                    if (worktreeId.isNotBlank()) put("worktree_id", JsonPrimitive(worktreeId))
                    if (cwd.isNotBlank()) put("cwd", JsonPrimitive(cwd))
                    put("cols", JsonPrimitive(cols))
                    put("rows", JsonPrimitive(rows))
                }.toString()
                val raw = invokeString("OpenPTYJSON", arg(hostId), arg(params))
                val obj = ProtocolJson.parseToJsonElement(raw) as? JsonObject
                (obj?.get("pty_id") as? JsonPrimitive)?.contentOrNull
                    ?.takeIf { it.isNotBlank() }
                    ?: error("mobile: opened pty returned empty pty_id")
            }
        }

    override suspend fun writePty(ptyId: String, data: ByteArray): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching { invokeUnit("WritePTY", arg(ptyId), arg(PureBase64.encode(data))) }
        }

    override suspend fun resizePty(ptyId: String, cols: Int, rows: Int): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching { invokeUnit("ResizePTY", arg(ptyId), arg(cols.toLong()), arg(rows.toLong())) }
        }

    override suspend fun closePty(ptyId: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching { invokeUnit("ClosePTY", arg(ptyId)) }
        }

    override suspend fun checkAppUpdate(
        hostId: String,
        target: String,
        currentVersionCode: Long,
        currentVersionName: String,
    ): Result<AppUpdateCheckResult> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = invokeString(
                    "CheckAppUpdateJSON",
                    arg(hostId),
                    arg(target),
                    arg(currentVersionCode),
                    arg(currentVersionName),
                )
                val res = ProtocolJson.decodeFromString<AppUpdateCheckResult>(raw)
                runCatching { refreshSnapshotInternal() }
                res
            }
        }

    override suspend fun refreshAppUpdates(hostId: String): Result<AppUpdateCheckResult> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = invokeString("RefreshAppUpdatesJSON", arg(hostId))
                val res = ProtocolJson.decodeFromString<AppUpdateCheckResult>(raw)
                runCatching { refreshSnapshotInternal() }
                res
            }
        }

    override suspend fun startAppUpdateDownload(
        hostId: String,
        target: String,
        releaseId: String,
        destDirOrPath: String,
    ): Result<AppUpdateDownloadState> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = invokeString(
                    "StartAppUpdateDownloadJSON",
                    arg(hostId),
                    arg(target),
                    arg(releaseId),
                    arg(destDirOrPath),
                )
                ProtocolJson.decodeFromString<AppUpdateDownloadState>(raw)
            }
        }

    override suspend fun appUpdateDownloadState(): Result<AppUpdateDownloadState> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = invokeString("AppUpdateDownloadStateJSON")
                ProtocolJson.decodeFromString<AppUpdateDownloadState>(raw)
            }
        }

    override suspend fun cancelAppUpdateDownload(): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching { invokeUnit("CancelAppUpdateDownload") }
        }

    override suspend fun listRoles(
        hostId: String,
        refresh: Boolean,
    ): Result<List<ResolvedModelRole>> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = invokeString("ListRoles", arg(hostId), arg(refresh))
                val res = ProtocolJson.decodeFromString<RolesListResult>(raw)
                runCatching { refreshSnapshotInternal() }
                res.roles
            }
        }

    override suspend fun setRoles(
        hostId: String,
        roles: Map<String, ModelRoleConfig>,
    ): Result<List<ResolvedModelRole>> =
        withContext(ioDispatcher) {
            runCatching {
                val payload = ProtocolJson.encodeToString(roles)
                val raw = invokeString("SetRoles", arg(hostId), arg(payload))
                val res = ProtocolJson.decodeFromString<RolesSetResult>(raw)
                runCatching { refreshSnapshotInternal() }
                res.roles
            }
        }

    override suspend fun getHarnessUpgradeStatus(
        hostId: String,
        harness: String,
    ): Result<HarnessUpgradeResult> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = invokeString("GetHarnessUpgradeStatusJSON", arg(hostId), arg(harness))
                val res = ProtocolJson.decodeFromString<HarnessUpgradeResult>(raw)
                runCatching { refreshSnapshotInternal() }
                res
            }
        }

    override suspend fun checkHarnessUpdates(
        hostId: String,
        harness: String,
        force: Boolean,
    ): Result<HarnessUpgradeResult> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = invokeString("CheckHarnessUpdatesJSON", arg(hostId), arg(harness), arg(force))
                val res = ProtocolJson.decodeFromString<HarnessUpgradeResult>(raw)
                runCatching { refreshSnapshotInternal() }
                res
            }
        }

    override suspend fun upgradeHarness(
        hostId: String,
        harness: String,
        force: Boolean,
    ): Result<HarnessUpgradeResult> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = invokeString("UpgradeHarnessJSON", arg(hostId), arg(harness), arg(force))
                val res = ProtocolJson.decodeFromString<HarnessUpgradeResult>(raw)
                runCatching { refreshSnapshotInternal() }
                res
            }
        }

    override suspend fun cancelHarnessUpgrade(
        hostId: String,
        harness: String,
    ): Result<HarnessUpgradeResult> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = invokeString("CancelHarnessUpgradeJSON", arg(hostId), arg(harness))
                val res = ProtocolJson.decodeFromString<HarnessUpgradeResult>(raw)
                runCatching { refreshSnapshotInternal() }
                res
            }
        }

    override fun setLocale(localeTag: String) {
        if (isClosed()) return
        clientScope.launch {
            runCatching { invokeUnit("SetLocale", arg(localeTag)) }
        }
    }

    override fun parsePairingPreview(rawJson: String): Result<PairingBundle> =
        parsePairingPreviewBundleJson(rawJson)

    override fun trimMemory() = trimMemory(null)

    override fun trimMemory(keepSessionId: String?) {
        if (isClosed()) return
        val normalizedKeep = keepSessionId?.trim()?.takeIf { it.isNotEmpty() }
        revsLock.withLock { lastKeptSessionId = normalizedKeep }
        var trimmedIds: Set<String> = emptySet()
        _state.update { cur ->
            val result = trimBridgeSnapshotMemory(cur.snapshot, keepSessionId)
            trimmedIds = result.trimmedSessionIds
            if (result.snapshot === cur.snapshot) cur else cur.copy(snapshot = result.snapshot)
        }
        if (trimmedIds.isNotEmpty()) {
            revsLock.withLock {
                storedRevsJson = removeSessionIdsFromRevsJson(storedRevsJson, trimmedIds)
            }
        }
        clientScope.launch {
            if (isClosed()) return@launch
            runCatching { invokeUnit("TrimMemory") }
        }
    }

    private fun getStoredRevsJson(): String = revsLock.withLock { storedRevsJson }

    private fun setStoredRevsJson(value: String) {
        revsLock.withLock { storedRevsJson = value }
    }

    private fun getLastKeptSessionId(): String? = revsLock.withLock { lastKeptSessionId }

    override fun close() {
        val shouldClose = closeLock.withLock {
            if (closed) {
                false
            } else {
                closed = true
                true
            }
        }
        if (!shouldClose) return
        closeSignal.complete(Unit)
        runCatching { delegate.registerListeners(null) }
        snapshotSignals.close()
        clientScope.cancel()
    }
}
