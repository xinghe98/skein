package io.github.xinghe98.skein.bridge

import io.github.xinghe98.skein.platform.IsoTimeParser
import io.github.xinghe98.skein.platform.PlatformLock
import io.github.xinghe98.skein.platform.currentEpochMillis
import io.github.xinghe98.skein.platform.currentIsoTimestamp
import io.github.xinghe98.skein.platform.decodeBase64Strict
import io.github.xinghe98.skein.platform.randomUuidString
import io.github.xinghe98.skein.protocol.ActivitySummary
import io.github.xinghe98.skein.protocol.ActivitySummaryFallback
import io.github.xinghe98.skein.protocol.AppUpdateCheckResult
import io.github.xinghe98.skein.protocol.AppUpdateDownloadState
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.ArtifactInfo
import io.github.xinghe98.skein.protocol.BranchRef
import io.github.xinghe98.skein.protocol.BrowseProjectDirsResult
import io.github.xinghe98.skein.protocol.Capabilities
import io.github.xinghe98.skein.protocol.ContextAttachment
import io.github.xinghe98.skein.protocol.ContextHandoffPacket
import io.github.xinghe98.skein.protocol.ContextWindowFallback
import io.github.xinghe98.skein.protocol.DiffFileStat
import io.github.xinghe98.skein.protocol.DiffUpdatedPayload
import io.github.xinghe98.skein.protocol.FileLocation
import io.github.xinghe98.skein.protocol.FileOverlap
import io.github.xinghe98.skein.protocol.GitUrlSupport
import io.github.xinghe98.skein.protocol.HarnessInfo
import io.github.xinghe98.skein.protocol.HarnessUpgradeResult
import io.github.xinghe98.skein.protocol.HarnessUpgradeState
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.InlineAnnotation
import io.github.xinghe98.skein.protocol.ListWorktreeFilesResult
import io.github.xinghe98.skein.protocol.MemoryRecord
import io.github.xinghe98.skein.protocol.ModelInfo
import io.github.xinghe98.skein.protocol.ModelRoleConfig
import io.github.xinghe98.skein.protocol.ModelRoleRules
import io.github.xinghe98.skein.protocol.ModelRoleTarget
import io.github.xinghe98.skein.protocol.OfficeToolStatus
import io.github.xinghe98.skein.protocol.OfficeToolchainReport
import io.github.xinghe98.skein.protocol.OptimisticMessage
import io.github.xinghe98.skein.protocol.PairedClient
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.PeerListResult
import io.github.xinghe98.skein.protocol.PeerMessage
import io.github.xinghe98.skein.protocol.PeerMessagesResult
import io.github.xinghe98.skein.protocol.PeerPolicy
import io.github.xinghe98.skein.protocol.PeerPresence
import io.github.xinghe98.skein.protocol.PlanStep
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProjectBrowseRoot
import io.github.xinghe98.skein.protocol.ProjectDirEntry
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.PtyClosedEvent
import io.github.xinghe98.skein.protocol.PtyOutputEvent
import io.github.xinghe98.skein.protocol.PushDeviceRecordDto
import io.github.xinghe98.skein.protocol.PushPreferencesDto
import io.github.xinghe98.skein.protocol.PushStatusResultDto
import io.github.xinghe98.skein.protocol.QuestionAnswer
import io.github.xinghe98.skein.protocol.QueueTurnResult
import io.github.xinghe98.skein.protocol.RegisterPushDeviceParamsDto
import io.github.xinghe98.skein.protocol.ResolvedModelRole
import io.github.xinghe98.skein.protocol.SendTurnResult
import io.github.xinghe98.skein.protocol.QueuedTurn
import io.github.xinghe98.skein.protocol.RPCError
import io.github.xinghe98.skein.protocol.RelayEndpoint
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.SessionErrorPayload
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.SidebarGroup
import io.github.xinghe98.skein.protocol.SidebarGroupingFallback
import io.github.xinghe98.skein.protocol.SlashCommand
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.SubagentRunMeta
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.TokenUsage
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.protocol.TurnSummary
import io.github.xinghe98.skein.protocol.UsageDailyPoint
import io.github.xinghe98.skein.protocol.UsageHarnessBreakdown
import io.github.xinghe98.skein.protocol.UsageModelBreakdown
import io.github.xinghe98.skein.protocol.UsageProjectBreakdown
import io.github.xinghe98.skein.protocol.UsageQuotaEntry
import io.github.xinghe98.skein.protocol.UsageQuotaWindow
import io.github.xinghe98.skein.protocol.UsageQuotasParams
import io.github.xinghe98.skein.protocol.UsageQuotasResult
import io.github.xinghe98.skein.protocol.UsageRecentSession
import io.github.xinghe98.skein.protocol.UsageSummaryParams
import io.github.xinghe98.skein.protocol.UsageSummaryResult
import io.github.xinghe98.skein.protocol.UsageTotals
import io.github.xinghe98.skein.protocol.mergeUsageQuotas
import io.github.xinghe98.skein.protocol.WorkLogPayload
import io.github.xinghe98.skein.protocol.WorkspaceArtifactsResult
import io.github.xinghe98.skein.protocol.WorkspaceBackupEntry
import io.github.xinghe98.skein.protocol.WorkspaceBackupsResult
import io.github.xinghe98.skein.protocol.WorkspaceReadFileResult
import io.github.xinghe98.skein.protocol.WorkspaceRestoreBackupResult
import io.github.xinghe98.skein.protocol.WorkspaceStageAttachmentResult
import io.github.xinghe98.skein.protocol.WorkspaceTablePreview
import io.github.xinghe98.skein.protocol.WorktreeInfo
import io.github.xinghe98.skein.security.StoredHostRecord
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull

/**
 * Interactive offline showcase client demonstrating all protocol capabilities,
 * E2EE Relay fallback, streaming Markdown + Thought + WorkLog + ToolCalls,
 * Global Approval Queue, syncing_seq lockout, and security blocking alerts.
 */
class DemoPreviewBridgeClient : SkeinMobileClient {
    private val _state = MutableStateFlow(initialDemoState())
    override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()

    private val _issuedTokens = MutableSharedFlow<IssuedTokenEvent>(extraBufferCapacity = 8)
    override val issuedTokens: Flow<IssuedTokenEvent> = _issuedTokens.asSharedFlow()

    private val _securityAlerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 8)
    override val securityAlerts: Flow<SecurityAlertEvent> = _securityAlerts.asSharedFlow()

    private val _ptyOutput = MutableSharedFlow<PtyOutputEvent>(extraBufferCapacity = 64)
    override val ptyOutput: Flow<PtyOutputEvent> = _ptyOutput.asSharedFlow()

    private val _ptyClosed = MutableSharedFlow<PtyClosedEvent>(extraBufferCapacity = 16)
    override val ptyClosed: Flow<PtyClosedEvent> = _ptyClosed.asSharedFlow()

    private val stateLock = PlatformLock()
    private var activeLocale: String = "en-US"
    private val archivedSessionIds = mutableSetOf<String>()
    private val archivedSessionsById = LinkedHashMap<String, Session>()

    private fun resolveDemoSession(curSnap: StateSnapshot, sessionId: String): Session? =
        curSnap.sessions[sessionId] ?: stateLock.withLock { archivedSessionsById[sessionId] }

    private fun reactivateArchivedDemoSessionLocked(
        sessionId: String,
        nowIso: String = currentIsoTimestamp(),
    ): Session? {
        archivedSessionIds -= sessionId
        return archivedSessionsById.remove(sessionId)?.copy(
            archived = false,
            pinned = false,
            updatedAt = nowIso,
        )
    }

    private fun mergeReactivatedDemoSession(
        sessions: Map<String, Session>,
        sessionId: String,
        reactivated: Session?,
        nowIso: String,
    ): Pair<Map<String, Session>, Session?> {
        val activeExisting = sessions[sessionId]
        if (activeExisting != null) {
            return if (activeExisting.archived) {
                val unarchived = activeExisting.copy(archived = false, pinned = false, updatedAt = nowIso)
                (sessions + (sessionId to unarchived)) to unarchived
            } else {
                sessions to activeExisting
            }
        }
        return if (reactivated != null) {
            (sessions + (sessionId to reactivated)) to reactivated
        } else {
            sessions to null
        }
    }
    private val demoMemories = mutableListOf<MemoryRecord>()
    private val demoRolesByHost = LinkedHashMap<String, Map<String, ModelRoleConfig>>().apply {
        put("host-lab-gpu-01", defaultDemoRoleConfigs())
        put("host-devbox", defaultDemoRoleConfigs())
    }
    private val demoHarnessUpgradesByHost = LinkedHashMap<String, MutableMap<String, HarnessUpgradeState>>().apply {
        put("host-lab-gpu-01", defaultDemoHarnessUpgrades().associateByTo(LinkedHashMap()) { it.kind })
        put("host-devbox", defaultDemoHarnessUpgrades().associateByTo(LinkedHashMap()) { it.kind })
    }
    private val demoPairedClients = LinkedHashMap<String, MutableList<PairedClient>>().apply {
        this["host-devbox"] = mutableListOf(
            PairedClient(
                id = "client-pixel-9",
                clientName = "Pixel 9 Pro",
                clientPlatform = "android",
                issuedAt = "2026-12-01T08:15:00Z",
                lastSeenAt = "2026-12-03T03:45:00Z",
            ),
            PairedClient(
                id = "client-macbook",
                clientName = "MacBook Pro",
                clientPlatform = "macos",
                issuedAt = "2026-11-28T11:30:00Z",
                lastSeenAt = "2026-12-03T03:40:00Z",
            ),
        )
        this["host-lab-gpu-01"] = mutableListOf(
            PairedClient(
                id = "client-tablet",
                clientName = "Pixel Tablet",
                clientPlatform = "android",
                issuedAt = "2026-12-02T14:20:00Z",
                lastSeenAt = "2026-12-03T03:42:00Z",
            ),
        )
    }
    private val demoPtys = LinkedHashMap<String, String>()
    private val demoStagedFiles = LinkedHashMap<String, Pair<ArtifactInfo, ByteArray>>()
    private val demoPushDevicesByHost = LinkedHashMap<String, LinkedHashMap<String, PushDeviceRecordDto>>()
    private val demoBackups = mutableListOf(
        WorkspaceBackupEntry(
            id = "bak-demo-xlsx-01",
            originalPath = "reports/Q4-Revenue-Model.xlsx",
            backupPath = ".skein/backups/20261203T031500Z_Q4-Revenue-Model.xlsx",
            sizeBytes = 42_180L,
            createdAt = "2026-12-03T03:15:00Z",
            reason = "pre_agent_edit",
        ),
        WorkspaceBackupEntry(
            id = "bak-demo-docx-01",
            originalPath = "docs/Executive-Brief.docx",
            backupPath = ".skein/backups/20261203T024000Z_Executive-Brief.docx",
            sizeBytes = 28_640L,
            createdAt = "2026-12-03T02:40:00Z",
            reason = "pre_agent_edit",
        ),
    )

    override suspend fun restoreHosts(records: List<StoredHostRecord>) = Unit

    override suspend fun hydrateHostWorkspace(hostId: String): Result<Unit> = Result.success(Unit)

    override suspend fun hydrateSessionTimeline(hostId: String, sessionId: String): Result<Unit> = Result.success(Unit)

    override suspend fun addHostManually(
        host: HostInfo,
        token: String,
        initialSeq: Long,
    ): Result<HostInfo> = runCatching {
        val resolvedId = host.id.ifBlank { "host-manual-${randomUuidString().take(8)}" }
        val resolvedMode = host.mode.ifBlank {
            if (host.address.trim().lowercase().startsWith("ssh://")) {
                ProtocolConstants.TRANSPORT_SSH
            } else {
                ProtocolConstants.TRANSPORT_LOCAL
            }
        }
        val registered = host.copy(
            id = resolvedId,
            name = host.name.ifBlank { resolvedId },
            mode = resolvedMode,
            connected = true,
            daemonVersion = "0.1.0",
        )
        val hs = HostState(
            host = registered,
            activeMode = resolvedMode,
            phase = ProtocolConstants.PHASE_LIVE,
            syncLocalSeq = initialSeq,
            syncTargetSeq = initialSeq,
            harnesses = defaultDemoHarnesses(),
            harnessUpgrades = defaultDemoHarnessUpgrades(),
        )
        _state.update { cur ->
            val filtered = cur.snapshot.hosts.filterNot { it.host.id == resolvedId }
            cur.copy(snapshot = cur.snapshot.copy(hosts = filtered + hs))
        }
        registered
    }

    override suspend fun registerAndConnectPairing(bundleJson: String): Result<HostInfo> = runCatching {
        val bundle = parsePairingPreview(bundleJson).getOrThrow()
        val hostId = "host-${bundle.hostName.lowercase().replace(Regex("[^a-z0-9-]"), "-")}"
        val mode = if (bundle.hasDirectWss) ProtocolConstants.TRANSPORT_WSS else ProtocolConstants.TRANSPORT_RELAY
        val host = HostInfo(
            id = hostId,
            name = bundle.hostName,
            mode = mode,
            address = bundle.wssUrl.ifBlank { bundle.relay?.relayUrl.orEmpty() },
            relayUrl = bundle.relay?.relayUrl.orEmpty(),
            relayRouteId = bundle.relay?.routeId.orEmpty(),
            certFingerprintSha256 = bundle.certFingerprintSha256,
            hostPublicKeyX25519 = bundle.relay?.hostPublicKeyX25519.orEmpty(),
            connected = true,
            daemonVersion = "0.1.0",
            zeroTelemetry = true,
        )
        val hs = HostState(
            host = host,
            activeMode = mode,
            phase = ProtocolConstants.PHASE_LIVE,
        )
        _state.update { cur ->
            val filtered = cur.snapshot.hosts.filterNot { it.host.id == hostId }
            val nextSnap = cur.snapshot.copy(hosts = filtered + hs)
            cur.copy(snapshot = nextSnap)
        }
        _issuedTokens.tryEmit(IssuedTokenEvent(hostId, "skn_demo_tok_${randomUuidString().take(12)}"))
        host
    }

    override suspend fun connectHost(hostId: String): Result<Unit> = runCatching {
        _state.update { cur ->
            val hosts = cur.snapshot.hosts.map { hs ->
                if (hs.host.id == hostId) {
                    hs.copy(
                        host = hs.host.copy(connected = true),
                        phase = ProtocolConstants.PHASE_LIVE,
                        lastError = null,
                    )
                } else {
                    hs
                }
            }
            cur.copy(snapshot = cur.snapshot.copy(hosts = hosts))
        }
    }

    override suspend fun disconnectHost(hostId: String): Result<Unit> = runCatching {
        _state.update { cur ->
            val hosts = cur.snapshot.hosts.map { hs ->
                if (hs.host.id == hostId) {
                    hs.copy(
                        host = hs.host.copy(connected = false),
                        phase = ProtocolConstants.PHASE_DISCONNECTED,
                    )
                } else {
                    hs
                }
            }
            cur.copy(snapshot = cur.snapshot.copy(hosts = hosts))
        }
    }

    override suspend fun removeHost(hostId: String): Result<Unit> = runCatching {
        stateLock.withLock { demoPushDevicesByHost.remove(hostId) }
        _state.update { cur ->
            cur.copy(
                snapshot = cur.snapshot.copy(
                    hosts = cur.snapshot.hosts.filterNot { it.host.id == hostId },
                ),
            )
        }
    }

    override suspend fun refreshSnapshot(): Result<Unit> = Result.success(Unit)

    override suspend fun fetchSessionDigest(hostId: String, sessionId: String): Result<SessionDigest> =
        runCatching {
            _state.value.digests[sessionId] ?: error("Unknown demo session $sessionId")
        }

    override suspend fun sessionActivitySummary(sessionId: String): Result<ActivitySummary> =
        runCatching {
            val tl = _state.value.snapshot.timelines[sessionId.trim()]
            if (tl != null) ActivitySummaryFallback.resolve(tl) else ActivitySummary()
        }

    override fun groupedSessions(
        groupMode: SessionGroupMode,
        sortOrder: SessionSortOrder,
        query: String,
    ): List<SidebarGroup> =
        SidebarGroupingFallback.groupSessions(
            snap = _state.value.snapshot,
            mode = groupMode,
            sortOrder = sortOrder,
            query = query,
        )

    override suspend fun groupedSessionsJSON(
        groupMode: String,
        sortOrder: String,
        query: String,
    ): String =
        ProtocolJson.encodeToString(
            SidebarGroupingFallback.groupSessions(
                snap = _state.value.snapshot,
                mode = groupMode,
                sortOrder = sortOrder,
                query = query,
            ),
        )

    override suspend fun startTurn(
        hostId: String,
        sessionId: String,
        prompt: String,
        clientMsgId: String,
    ): Result<String> = runCatching {
        val msgId = clientMsgId.ifBlank { "cmsg-${randomUuidString().take(8)}" }
        val nowMs = currentEpochMillis()
        val now = IsoTimeParser.formatEpochMillis(nowMs)
        val reactivated = stateLock.withLock { reactivateArchivedDemoSessionLocked(sessionId, now) }
        _state.update { cur ->
            val (nextSessions, session) = mergeReactivatedDemoSession(
                sessions = cur.snapshot.sessions,
                sessionId = sessionId,
                reactivated = reactivated,
                nowIso = now,
            )
            val tl = cur.snapshot.timelines[sessionId] ?: SessionTimeline(sessionId = sessionId)
            val newMsg = TimelineMessage(
                id = "msg-$msgId",
                seq = (tl.messages.maxOfOrNull { it.seq } ?: 100L) + 1L,
                turnId = "turn-$msgId",
                role = ProtocolConstants.ROLE_USER,
                content = prompt,
                clientMsgId = msgId,
                timestamp = now,
            )
            val replyMsg = TimelineMessage(
                id = "msg-reply-$msgId",
                seq = newMsg.seq + 1L,
                turnId = newMsg.turnId,
                role = ProtocolConstants.ROLE_ASSISTANT,
                content = "Acknowledged on **$hostId**. Running verification over `$sessionId`:\n\n```diff\n+ verified pinned Ed25519 digest\n+ relay fallback standby confirmed\n```",
                streaming = false,
                timestamp = now,
            )
            val hostHarnesses = cur.snapshot.hosts.firstOrNull { it.host.id == hostId }?.harnesses.orEmpty()
            val prevContextUsed = ContextWindowFallback.computeSessionContextUsage(
                harness = session?.harness.orEmpty(),
                modelId = session?.model.orEmpty(),
                harnesses = hostHarnesses,
                timeline = tl,
                isRunning = false,
            )?.usedTokens ?: 0L
            val resolvedWindow = ContextWindowFallback.resolveModelContextWindow(
                harness = session?.harness.orEmpty(),
                activeModelId = session?.model.orEmpty(),
                harnesses = hostHarnesses,
            ).takeIf { it > 0L } ?: 200_000L
            val nextContextUsed = (prevContextUsed + 4_396L).coerceAtMost(resolvedWindow)
            val demoTurn = TurnSummary(
                turnId = newMsg.turnId,
                stopReason = "end_turn",
                durationMs = 3_100L,
                activeStreamMs = 2_400L,
                startedAt = IsoTimeParser.formatEpochMillis(nowMs - 3_100L),
                firstTokenAt = IsoTimeParser.formatEpochMillis(nowMs - 2_680L),
                lastTokenAt = now,
                usage = TokenUsage(
                    inputTokens = 4_200L,
                    outputTokens = 196L,
                    cachedTokens = 1_800L,
                    contextTokens = nextContextUsed,
                    contextWindow = resolvedWindow,
                ),
                completed = true,
                model = session?.model.orEmpty(),
                completedSeq = replyMsg.seq,
            )
            val nextTl = tl.copy(
                messages = tl.messages + newMsg + replyMsg,
                turns = tl.turns + (newMsg.turnId to demoTurn),
            )
            val nextSnap = cur.snapshot.copy(
                sessions = nextSessions,
                timelines = cur.snapshot.timelines + (sessionId to nextTl),
            )
            cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
        }
        msgId
    }

    override suspend fun steerTurn(
        hostId: String,
        sessionId: String,
        turnId: String,
        instruction: String,
        clientMsgId: String,
    ): Result<String> = runCatching {
        val msgId = clientMsgId.ifBlank { "cmsg-${randomUuidString().take(8)}" }
        val now = currentIsoTimestamp()
        val reactivated = stateLock.withLock { reactivateArchivedDemoSessionLocked(sessionId, now) }
        _state.update { cur ->
            val (nextSessions, _) = mergeReactivatedDemoSession(
                sessions = cur.snapshot.sessions,
                sessionId = sessionId,
                reactivated = reactivated,
                nowIso = now,
            )
            val tl = cur.snapshot.timelines[sessionId] ?: SessionTimeline(sessionId = sessionId)
            val steerMsg = TimelineMessage(
                id = "steer-$msgId",
                seq = (tl.messages.maxOfOrNull { it.seq } ?: 100L) + 1L,
                turnId = turnId.ifBlank { "turn-active" },
                role = ProtocolConstants.ROLE_USER,
                content = instruction,
                steered = true,
                clientMsgId = msgId,
                timestamp = now,
            )
            val nextTl = tl.copy(messages = tl.messages + steerMsg)
            val nextSnap = cur.snapshot.copy(
                sessions = nextSessions,
                timelines = cur.snapshot.timelines + (sessionId to nextTl),
            )
            cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
        }
        msgId
    }

    override suspend fun retryOptimistic(clientMsgId: String): Result<Unit> = runCatching {
        val now = currentIsoTimestamp()
        _state.update { cur ->
            val updatedTimelines = cur.snapshot.timelines.mapValues { (_, tl) ->
                val target = tl.optimistic.firstOrNull { it.clientMsgId == clientMsgId }
                if (target == null) {
                    tl
                } else {
                    val confirmed = TimelineMessage(
                        id = "msg-confirmed-$clientMsgId",
                        seq = (tl.messages.maxOfOrNull { it.seq } ?: 100L) + 1L,
                        turnId = "turn-retry",
                        role = ProtocolConstants.ROLE_USER,
                        content = target.text,
                        steered = target.kind == ProtocolConstants.OPTIMISTIC_TURN_STEER,
                        clientMsgId = clientMsgId,
                        timestamp = now,
                    )
                    tl.copy(
                        optimistic = tl.optimistic.filterNot { it.clientMsgId == clientMsgId },
                        messages = tl.messages + confirmed,
                    )
                }
            }
            val nextSnap = cur.snapshot.copy(timelines = updatedTimelines)
            cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
        }
    }

    override suspend fun dismissOptimistic(clientMsgId: String): Boolean {
        var found = false
        _state.update { cur ->
            val updatedTimelines = cur.snapshot.timelines.mapValues { (_, tl) ->
                if (tl.optimistic.any { it.clientMsgId == clientMsgId }) {
                    found = true
                    tl.copy(optimistic = tl.optimistic.filterNot { it.clientMsgId == clientMsgId })
                } else {
                    tl
                }
            }
            cur.copy(snapshot = cur.snapshot.copy(timelines = updatedTimelines))
        }
        return found
    }

    override suspend fun cancelTurn(hostId: String, sessionId: String, turnId: String): Result<Unit> =
        runCatching {
            _state.update { cur ->
                val sess = cur.snapshot.sessions[sessionId]
                val nextSessions = if (sess != null) {
                    cur.snapshot.sessions + (sessionId to sess.copy(status = ProtocolConstants.SESSION_IDLE))
                } else {
                    cur.snapshot.sessions
                }
                val tl = cur.snapshot.timelines[sessionId]
                val nextTimelines = if (tl != null) {
                    cur.snapshot.timelines + (
                        sessionId to tl.copy(
                            messages = tl.messages.map { it.copy(streaming = false) },
                        )
                    )
                } else {
                    cur.snapshot.timelines
                }
                val nextSnap = cur.snapshot.copy(sessions = nextSessions, timelines = nextTimelines)
                cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
            }
        }

    override suspend fun respondApproval(
        hostId: String,
        sessionId: String,
        approvalId: String,
        decision: String,
        note: String,
    ): Result<Unit> = runCatching {
        _state.update { cur ->
            val remaining = (cur.snapshot.approvals[sessionId] ?: emptyList())
                .filterNot { it.approvalId == approvalId }
            val nextApprovals = if (remaining.isEmpty()) {
                cur.snapshot.approvals - sessionId
            } else {
                cur.snapshot.approvals + (sessionId to remaining)
            }
            val sess = cur.snapshot.sessions[sessionId]
            val nextSessions = if (sess != null) {
                val nextStatus = if (remaining.isEmpty() && sess.status == ProtocolConstants.SESSION_WAITING_APPROVAL) {
                    if (decision == ProtocolConstants.DECISION_DENY) ProtocolConstants.SESSION_IDLE else ProtocolConstants.SESSION_RUNNING
                } else {
                    sess.status
                }
                cur.snapshot.sessions + (
                    sessionId to sess.copy(
                        unreadApprovals = remaining.size,
                        status = nextStatus,
                    )
                )
            } else {
                cur.snapshot.sessions
            }
            val nextSnap = cur.snapshot.copy(
                approvals = nextApprovals,
                sessions = nextSessions,
            )
            cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
        }
    }

    override suspend fun respondQuestion(
        hostId: String,
        sessionId: String,
        approvalId: String,
        answers: List<QuestionAnswer>,
        cancelled: Boolean,
    ): Result<Unit> =
        respondApproval(
            hostId = hostId,
            sessionId = sessionId,
            approvalId = approvalId,
            decision = if (cancelled) ProtocolConstants.DECISION_DENY else ProtocolConstants.DECISION_ANSWER,
            note = "",
        )

    override suspend fun openProject(hostId: String, rootPath: String): Result<Project> = runCatching {
        val trimmed = rootPath.trim()
        require(trimmed.isNotEmpty()) { "rootPath is required" }
        val parsedGit = GitUrlSupport.parseGitCloneUrl(trimmed)
        val resolvedRoot = if (parsedGit != null) "/Users/demo/.skein/repos/${parsedGit.repoName}" else trimmed
        val normalizedPath = resolvedRoot.let { raw ->
            when {
                raw == "~" -> "/Users/demo"
                raw.startsWith("~/") || raw.startsWith("~\\") -> "/Users/demo/${raw.drop(2)}"
                else -> raw
            }
        }.replace('\\', '/').trimEnd('/').ifEmpty { "/" }
        val existing = _state.value.snapshot.projects.firstOrNull {
            it.hostId == hostId && it.rootPath == resolvedRoot
        }
        if (existing != null) return@runCatching existing
        val now = currentIsoTimestamp()
        val name = parsedGit?.repoName ?: trimmed.trimEnd('/', '\\').substringAfterLast('/').substringAfterLast('\\').ifBlank { "project" }
        val isGit = parsedGit != null || normalizedPath in DEMO_GIT_DIRS
        val project = Project(
            id = "proj-demo-${randomUuidString().take(8)}",
            hostId = hostId,
            name = name,
            rootPath = resolvedRoot,
            defaultBranch = if (isGit) "main" else "",
            workspaceKind = if (isGit) ProtocolConstants.WORKSPACE_KIND_GIT else ProtocolConstants.WORKSPACE_KIND_FOLDER,
            sortOrder = 1,
            createdAt = now,
            updatedAt = now,
        )
        _state.update { cur ->
            val merged = SidebarGroupingFallback.mergeOpenedProjectForDisplay(
                existing = cur.snapshot.projects,
                opened = project,
            )
            cur.copy(snapshot = cur.snapshot.copy(projects = merged))
        }
        project
    }

    override suspend fun browseProjectDirs(
        hostId: String,
        path: String,
        includeHidden: Boolean,
        query: String,
        limit: Int,
    ): Result<BrowseProjectDirsResult> = runCatching {
        val homePath = "/Users/demo"
        val rawPath = path.trim()
        val resolvedPath = when {
            rawPath.isEmpty() || rawPath == "~" -> homePath
            rawPath.startsWith("~/") || rawPath.startsWith("~\\") -> "$homePath/${rawPath.drop(2)}"
            else -> rawPath
        }.replace('\\', '/').trimEnd('/').ifEmpty { "/" }

        val children = DEMO_DIR_TREE[resolvedPath]
            ?: throw IllegalArgumentException("ERR_PROJECT_NOT_FOUND: directory not found: $resolvedPath")

        val normalizedQuery = query.trim().lowercase()
        val filtered = children.mapNotNull { name ->
            val hidden = name.startsWith('.')
            if (hidden && !includeHidden) return@mapNotNull null
            if (normalizedQuery.isNotEmpty() && !name.lowercase().contains(normalizedQuery)) {
                return@mapNotNull null
            }
            val childPath = if (resolvedPath == "/") "/$name" else "$resolvedPath/$name"
            ProjectDirEntry(
                name = name,
                path = childPath,
                isGit = childPath in DEMO_GIT_DIRS,
                isHidden = hidden,
            )
        }.sortedWith(
            compareBy<ProjectDirEntry> { it.isHidden }
                .thenBy { it.name.lowercase() }
                .thenBy { it.name },
        )

        val effectiveLimit = when {
            limit <= 0 -> 300
            limit > 1000 -> 1000
            else -> limit
        }
        val truncated = filtered.size > effectiveLimit
        val entries = filtered.take(effectiveLimit)
        val parentPath = if (resolvedPath == "/") "" else resolvedPath.substringBeforeLast('/').ifEmpty { "/" }

        BrowseProjectDirsResult(
            path = resolvedPath,
            parentPath = parentPath,
            pathSep = "/",
            homePath = homePath,
            roots = DEMO_BROWSE_ROOTS,
            entries = entries,
            truncated = truncated,
        )
    }

    override suspend fun listWorktrees(hostId: String, projectId: String): Result<List<WorktreeInfo>> = runCatching {
        _state.value.snapshot.worktrees[projectId].orEmpty()
    }

    override suspend fun createWorktree(
        hostId: String,
        projectId: String,
        branch: String,
        baseBranch: String,
    ): Result<WorktreeInfo> = runCatching {
        val suffix = randomUuidString().take(6)
        val resolvedBranch = branch.trim().ifEmpty { "skein/$suffix" }
        val wt = WorktreeInfo(
            id = "wt-demo-$suffix",
            projectId = projectId,
            name = resolvedBranch,
            path = "/srv/worktrees/$resolvedBranch",
            branch = resolvedBranch,
            baseBranch = baseBranch.trim().ifEmpty { "main" },
            updatedAt = currentIsoTimestamp(),
        )
        _state.update { cur ->
            val updated = cur.snapshot.worktrees[projectId].orEmpty() + wt
            cur.copy(snapshot = cur.snapshot.copy(worktrees = cur.snapshot.worktrees + (projectId to updated)))
        }
        wt
    }

    override suspend fun diffWorktree(hostId: String, worktreeId: String): Result<DiffUpdatedPayload> = runCatching {
        _state.value.snapshot.diffs[worktreeId] ?: DiffUpdatedPayload(worktreeId = worktreeId)
    }

    override suspend fun mergeWorktreeJSON(
        hostId: String,
        projectId: String,
        worktreeId: String,
        sourceBranch: String,
        targetBranch: String,
        strategy: String,
        commitMessage: String,
    ): Result<String> = runCatching {
        val resolvedStrategy = strategy.trim().ifEmpty { "squash" }
        """{"merged":true,"project_id":${ProtocolJson.encodeToString(projectId)},"worktree_id":${ProtocolJson.encodeToString(worktreeId)},"source_branch":${ProtocolJson.encodeToString(sourceBranch)},"target_branch":${ProtocolJson.encodeToString(targetBranch)},"strategy":${ProtocolJson.encodeToString(resolvedStrategy)}}"""
    }

    override suspend fun removeWorktree(
        hostId: String,
        projectId: String,
        worktreeId: String,
        force: Boolean,
    ): Result<Unit> = runCatching {
        _state.update { cur ->
            val nextWorktrees = cur.snapshot.worktrees.mapValues { (pid, list) ->
                if (projectId.isBlank() || pid == projectId) {
                    list.filterNot { it.id == worktreeId }
                } else {
                    list
                }
            }
            cur.copy(snapshot = cur.snapshot.copy(worktrees = nextWorktrees))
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
    ): Result<Session> = runCatching {
        val suffix = randomUuidString().take(8)
        val resolvedWtId = when {
            worktreeId.isNotBlank() -> worktreeId
            createWorktree -> createWorktree(hostId, projectId).getOrThrow().id
            else -> ""
        }
        val now = currentIsoTimestamp()
        val session = Session(
            id = "sess-demo-$suffix",
            projectId = projectId,
            worktreeId = resolvedWtId,
            hostId = hostId,
            title = title.ifBlank { defaultNewThreadTitle() },
            harness = harness.trim().ifEmpty { "codex" },
            model = model,
            accessMode = accessMode.trim().ifEmpty { ProtocolConstants.ACCESS_FULL_AUTO },
            status = ProtocolConstants.SESSION_IDLE,
            capabilities = Capabilities(
                canSteer = true,
                canResume = true,
                supportsThinking = true,
                supportsApprovals = true,
                supportsModelSwitch = true,
                supportsCancel = true,
            ),
            createdAt = now,
            updatedAt = now,
        )
        _state.update { cur ->
            val nextSnap = cur.snapshot.copy(
                sessions = cur.snapshot.sessions + (session.id to session),
                timelines = cur.snapshot.timelines + (session.id to SessionTimeline(sessionId = session.id)),
            )
            cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
        }
        session
    }

    override suspend fun setSessionHarness(
        hostId: String,
        sessionId: String,
        harness: String,
        model: String,
    ): Result<Session> = runCatching {
        val activeExisting = _state.value.snapshot.sessions[sessionId]
        if (activeExisting != null) {
            val updated = activeExisting.copy(
                harness = harness.trim().ifEmpty { activeExisting.harness },
                model = model.ifBlank { activeExisting.model },
                updatedAt = currentIsoTimestamp(),
            )
            _state.update { cur ->
                val nextSnap = cur.snapshot.copy(sessions = cur.snapshot.sessions + (sessionId to updated))
                cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
            }
            return@runCatching updated
        }
        val archivedUpdated = stateLock.withLock {
            val archivedExisting = archivedSessionsById[sessionId] ?: return@withLock null
            val next = archivedExisting.copy(
                harness = harness.trim().ifEmpty { archivedExisting.harness },
                model = model.ifBlank { archivedExisting.model },
                updatedAt = currentIsoTimestamp(),
            )
            archivedSessionsById[sessionId] = next
            next
        }
        archivedUpdated ?: error("Unknown demo session $sessionId")
    }

    override suspend fun moveSessionWorktree(
        hostId: String,
        sessionId: String,
        worktreeId: String,
        branch: String,
        baseBranch: String,
        createWorktree: Boolean,
    ): Result<Session> = runCatching {
        val existing = resolveDemoSession(_state.value.snapshot, sessionId)
            ?: error("Unknown demo session $sessionId")
        val resolvedWtId = when {
            worktreeId.isNotBlank() -> worktreeId
            createWorktree -> createWorktree(
                hostId.ifBlank { existing.hostId },
                existing.projectId,
                branch,
                baseBranch,
            ).getOrThrow().id
            else -> existing.worktreeId
        }
        val updated = existing.copy(worktreeId = resolvedWtId, updatedAt = currentIsoTimestamp())
        if (_state.value.snapshot.sessions.containsKey(sessionId)) {
            _state.update { cur ->
                val nextSnap = cur.snapshot.copy(sessions = cur.snapshot.sessions + (sessionId to updated))
                cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
            }
        } else {
            stateLock.withLock {
                if (archivedSessionsById.containsKey(sessionId)) {
                    archivedSessionsById[sessionId] = updated
                }
            }
        }
        updated
    }

    override suspend fun previewSessionHandoff(
        hostId: String,
        sessionId: String,
        targetHarness: String,
    ): Result<ContextHandoffPacket> = runCatching {
        val sess = resolveDemoSession(_state.value.snapshot, sessionId)
            ?: error("Unknown demo session $sessionId")
        val resolvedTarget = targetHarness.trim().ifEmpty { sess.harness }
        ContextHandoffPacket(
            sourceSessionId = sess.id,
            sourceHarness = sess.harness,
            targetHarness = resolvedTarget,
            mode = "full",
            fromSeq = 0L,
            toSeq = sess.lastSeq,
            tokenCap = 4000,
            estimatedTokens = 256,
            includedItems = _state.value.snapshot.timelines[sessionId]?.messages?.size ?: 0,
            promptText = "Portable handoff preview from ${sess.title} to $resolvedTarget",
            generatedAt = currentIsoTimestamp(),
        )
    }

    override suspend fun renameSession(
        hostId: String,
        sessionId: String,
        title: String,
    ): Result<Session> = runCatching {
        val activeExisting = _state.value.snapshot.sessions[sessionId]
        if (activeExisting != null) {
            val updated = activeExisting.copy(title = title, updatedAt = currentIsoTimestamp())
            _state.update { cur ->
                val nextSnap = cur.snapshot.copy(sessions = cur.snapshot.sessions + (sessionId to updated))
                cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
            }
            return@runCatching updated
        }
        val archivedUpdated = stateLock.withLock {
            val archivedExisting = archivedSessionsById[sessionId] ?: return@withLock null
            val next = archivedExisting.copy(title = title, updatedAt = currentIsoTimestamp())
            archivedSessionsById[sessionId] = next
            next
        }
        archivedUpdated ?: error("Unknown demo session $sessionId")
    }

    override suspend fun archiveSession(
        hostId: String,
        sessionId: String,
        archived: Boolean,
    ): Result<Unit> = runCatching {
        var restoredSession: Session? = null
        stateLock.withLock {
            if (archived) {
                archivedSessionIds += sessionId
                val existing = _state.value.snapshot.sessions[sessionId] ?: archivedSessionsById[sessionId]
                if (existing != null) {
                    archivedSessionsById[sessionId] = existing.copy(archived = true, pinned = false)
                }
            } else {
                archivedSessionIds -= sessionId
                restoredSession = archivedSessionsById.remove(sessionId)?.copy(archived = false, pinned = false)
            }
        }
        _state.update { cur ->
            val nextSessions = if (archived) {
                cur.snapshot.sessions - sessionId
            } else {
                val target = restoredSession ?: cur.snapshot.sessions[sessionId]?.copy(archived = false)
                if (target != null) {
                    cur.snapshot.sessions + (sessionId to target)
                } else {
                    cur.snapshot.sessions
                }
            }
            val nextSnap = cur.snapshot.copy(sessions = nextSessions)
            cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
        }
    }

    override suspend fun sleepSession(hostId: String, sessionId: String): Result<Session> = runCatching {
        val existing = _state.value.snapshot.sessions[sessionId] ?: error("Unknown demo session $sessionId")
        val updated = existing.copy(status = ProtocolConstants.SESSION_STOPPED, unreadApprovals = 0)
        _state.update { cur ->
            val nextSnap = cur.snapshot.copy(
                sessions = cur.snapshot.sessions + (sessionId to updated),
                approvals = cur.snapshot.approvals - sessionId,
            )
            cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
        }
        updated
    }

    override suspend fun setSessionState(
        hostId: String,
        sessionId: String,
        unread: Boolean?,
        muted: Boolean?,
        pinned: Boolean?,
    ): Result<Session> = runCatching {
        val existing = _state.value.snapshot.sessions[sessionId] ?: error("Unknown demo session $sessionId")
        val updated = existing.copy(
            unread = unread ?: existing.unread,
            muted = muted ?: existing.muted,
            pinned = if (existing.archived) false else (pinned ?: existing.pinned),
        )
        _state.update { cur ->
            val nextSnap = cur.snapshot.copy(
                sessions = cur.snapshot.sessions + (sessionId to updated),
            )
            cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
        }
        updated
    }

    override suspend fun deleteSession(hostId: String, sessionId: String): Result<Unit> = runCatching {
        stateLock.withLock {
            archivedSessionIds -= sessionId
            archivedSessionsById.remove(sessionId)
        }
        _state.update { cur ->
            val nextSnap = cur.snapshot.copy(
                sessions = cur.snapshot.sessions - sessionId,
                timelines = cur.snapshot.timelines - sessionId,
                plans = cur.snapshot.plans - sessionId,
                approvals = cur.snapshot.approvals - sessionId,
            )
            cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
        }
    }

    override suspend fun setSessionModel(
        hostId: String,
        sessionId: String,
        model: String,
    ): Result<Unit> = runCatching {
        val activeExisting = _state.value.snapshot.sessions[sessionId]
        if (activeExisting != null) {
            val updated = activeExisting.copy(model = model, updatedAt = currentIsoTimestamp())
            _state.update { cur ->
                val nextSnap = cur.snapshot.copy(sessions = cur.snapshot.sessions + (sessionId to updated))
                cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
            }
            return@runCatching
        }
        val updatedArchived = stateLock.withLock {
            val archivedExisting = archivedSessionsById[sessionId] ?: return@withLock false
            archivedSessionsById[sessionId] = archivedExisting.copy(model = model, updatedAt = currentIsoTimestamp())
            true
        }
        if (!updatedArchived) error("Unknown demo session $sessionId")
    }

    override suspend fun setSessionAccessMode(
        hostId: String,
        sessionId: String,
        mode: String,
    ): Result<Unit> = runCatching {
        val activeExisting = _state.value.snapshot.sessions[sessionId]
        if (activeExisting != null) {
            val updated = activeExisting.copy(
                accessMode = mode.trim().ifEmpty { activeExisting.accessMode },
                updatedAt = currentIsoTimestamp(),
            )
            _state.update { cur ->
                val nextSnap = cur.snapshot.copy(sessions = cur.snapshot.sessions + (sessionId to updated))
                cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
            }
            return@runCatching
        }
        val updatedArchived = stateLock.withLock {
            val archivedExisting = archivedSessionsById[sessionId] ?: return@withLock false
            archivedSessionsById[sessionId] = archivedExisting.copy(
                accessMode = mode.trim().ifEmpty { archivedExisting.accessMode },
                updatedAt = currentIsoTimestamp(),
            )
            true
        }
        if (!updatedArchived) error("Unknown demo session $sessionId")
    }

    override suspend fun listRoles(
        hostId: String,
        refresh: Boolean,
    ): Result<List<ResolvedModelRole>> = runCatching {
        val targetHost = _state.value.snapshot.hosts.firstOrNull { it.host.id == hostId }
            ?: _state.value.snapshot.hosts.firstOrNull()
            ?: error("Unknown demo host $hostId")
        val resolved = stateLock.withLock {
            val cfg = demoRolesByHost.getOrPut(targetHost.host.id) { defaultDemoRoleConfigs() }
            ModelRoleRules.resolveRoles(cfg, targetHost.harnesses)
        }
        _state.update { cur ->
            val nextHosts = cur.snapshot.hosts.map { hs ->
                if (hs.host.id == targetHost.host.id) hs.copy(roles = resolved) else hs
            }
            cur.copy(snapshot = cur.snapshot.copy(hosts = nextHosts))
        }
        resolved
    }

    override suspend fun setRoles(
        hostId: String,
        roles: Map<String, ModelRoleConfig>,
    ): Result<List<ResolvedModelRole>> = runCatching {
        val targetHost = _state.value.snapshot.hosts.firstOrNull { it.host.id == hostId }
            ?: _state.value.snapshot.hosts.firstOrNull()
            ?: error("Unknown demo host $hostId")
        val validated = LinkedHashMap<String, ModelRoleConfig>()
        roles.forEach { (rawKey, cfg) ->
            val key = ModelRoleRules.normalizeRoleName(rawKey)
            require(ModelRoleRules.isValidRoleName(key)) { "ERR_INVALID_PARAMS: invalid role name $rawKey" }
            require(cfg.harness.trim().isEmpty() || ModelRoleRules.isStructuredHarness(cfg.harness)) {
                "ERR_INVALID_PARAMS: unsupported harness ${cfg.harness}"
            }
            if (cfg.harness.trim().isNotEmpty()) {
                validated[key] = cfg
            }
        }
        val normalized = ModelRoleRules.normalizeRoleConfigMap(validated)
        val resolved = stateLock.withLock {
            demoRolesByHost[targetHost.host.id] = normalized
            ModelRoleRules.resolveRoles(normalized, targetHost.harnesses)
        }
        _state.update { cur ->
            val nextHosts = cur.snapshot.hosts.map { hs ->
                if (hs.host.id == targetHost.host.id) hs.copy(roles = resolved) else hs
            }
            cur.copy(snapshot = cur.snapshot.copy(hosts = nextHosts))
        }
        resolved
    }

    override suspend fun getHarnessUpgradeStatus(
        hostId: String,
        harness: String,
    ): Result<HarnessUpgradeResult> = runCatching {
        val targetHost = _state.value.snapshot.hosts.firstOrNull { it.host.id == hostId }
            ?: _state.value.snapshot.hosts.firstOrNull()
            ?: error("Unknown demo host $hostId")
        val now = currentIsoTimestamp()
        val normHarness = harness.trim().lowercase()
        val states = stateLock.withLock {
            val map = demoHarnessUpgradesByHost.getOrPut(targetHost.host.id) {
                defaultDemoHarnessUpgrades().associateByTo(LinkedHashMap()) { it.kind }
            }
            if (normHarness.isEmpty()) map.values.toList() else listOfNotNull(map[normHarness])
        }
        val allStates = stateLock.withLock {
            demoHarnessUpgradesByHost[targetHost.host.id]?.values?.toList().orEmpty()
        }
        _state.update { cur ->
            val nextHosts = cur.snapshot.hosts.map { hs ->
                if (hs.host.id == targetHost.host.id) hs.copy(harnessUpgrades = allStates) else hs
            }
            cur.copy(snapshot = cur.snapshot.copy(hosts = nextHosts))
        }
        HarnessUpgradeResult(hostId = targetHost.host.id, states = states, updatedAt = now)
    }

    override suspend fun checkHarnessUpdates(
        hostId: String,
        harness: String,
        force: Boolean,
    ): Result<HarnessUpgradeResult> = runCatching {
        val targetHost = _state.value.snapshot.hosts.firstOrNull { it.host.id == hostId }
            ?: _state.value.snapshot.hosts.firstOrNull()
            ?: error("Unknown demo host $hostId")
        val now = currentIsoTimestamp()
        val normHarness = harness.trim().lowercase()
        val allStates = stateLock.withLock {
            val map = demoHarnessUpgradesByHost.getOrPut(targetHost.host.id) {
                defaultDemoHarnessUpgrades().associateByTo(LinkedHashMap()) { it.kind }
            }
            val kinds = if (normHarness.isEmpty()) map.keys.toList() else listOf(normHarness)
            kinds.forEach { k ->
                val cur = map[k] ?: return@forEach
                map[k] = if (cur.supportsCheck) {
                    val hasNewer = cur.latestVersion.isNotBlank() && cur.latestVersion != cur.currentVersion
                    cur.copy(
                        phase = ProtocolConstants.HARNESS_UPGRADE_PHASE_IDLE,
                        checkStatus = if (hasNewer) {
                            ProtocolConstants.HARNESS_CHECK_UPDATE_AVAILABLE
                        } else {
                            ProtocolConstants.HARNESS_CHECK_UP_TO_DATE
                        },
                        checkedAt = now,
                        updatedAt = now,
                    )
                } else {
                    cur.copy(
                        checkStatus = ProtocolConstants.HARNESS_CHECK_UNSUPPORTED,
                        checkedAt = now,
                        updatedAt = now,
                    )
                }
            }
            map.values.toList()
        }
        _state.update { cur ->
            val nextHosts = cur.snapshot.hosts.map { hs ->
                if (hs.host.id == targetHost.host.id) hs.copy(harnessUpgrades = allStates) else hs
            }
            cur.copy(snapshot = cur.snapshot.copy(hosts = nextHosts))
        }
        val filtered = if (normHarness.isEmpty()) allStates else allStates.filter { it.kind == normHarness }
        HarnessUpgradeResult(hostId = targetHost.host.id, states = filtered, updatedAt = now)
    }

    override suspend fun upgradeHarness(
        hostId: String,
        harness: String,
        force: Boolean,
    ): Result<HarnessUpgradeResult> = runCatching {
        val targetHost = _state.value.snapshot.hosts.firstOrNull { it.host.id == hostId }
            ?: _state.value.snapshot.hosts.firstOrNull()
            ?: error("Unknown demo host $hostId")
        val now = currentIsoTimestamp()
        val normHarness = harness.trim().lowercase()
        val allStates = stateLock.withLock {
            val map = demoHarnessUpgradesByHost.getOrPut(targetHost.host.id) {
                defaultDemoHarnessUpgrades().associateByTo(LinkedHashMap()) { it.kind }
            }
            val kinds = if (normHarness.isEmpty()) map.keys.toList() else listOf(normHarness)
            for (k in kinds) {
                val cur = map[k] ?: continue
                if (normHarness.isNotEmpty() && !cur.supportsUpgrade) {
                    throw IllegalStateException(
                        "${ProtocolConstants.ERR_HARNESS_UPGRADE_UNSUPPORTED}: harness \"$k\" does not support automated upgrade",
                    )
                }
                if (cur.supportsUpgrade && cur.activeSessions > 0 && !force) {
                    throw IllegalStateException(
                        "${ProtocolConstants.ERR_HARNESS_UPGRADE_BUSY_SESSIONS}: harness \"$k\" has ${cur.activeSessions} active session(s); confirm force upgrade to continue",
                    )
                }
            }
            kinds.forEach { k ->
                val cur = map[k] ?: return@forEach
                if (!cur.supportsUpgrade) return@forEach
                val targetVersion = cur.latestVersion.ifBlank { cur.currentVersion }
                val alreadyLatest = cur.currentVersion == targetVersion
                map[k] = cur.copy(
                    phase = if (alreadyLatest) {
                        ProtocolConstants.HARNESS_UPGRADE_PHASE_UP_TO_DATE
                    } else {
                        ProtocolConstants.HARNESS_UPGRADE_PHASE_SUCCEEDED
                    },
                    checkStatus = ProtocolConstants.HARNESS_CHECK_UP_TO_DATE,
                    previousVersion = cur.currentVersion,
                    currentVersion = targetVersion,
                    latestVersion = targetVersion,
                    outputTail = "$ ${cur.commandPreview}\nResolved $k@$targetVersion\nCompleted cleanly.",
                    errorCode = "",
                    errorMessage = "",
                    startedAt = now,
                    finishedAt = now,
                    updatedAt = now,
                )
            }
            map.values.toList()
        }
        val verByKind = allStates.associate { it.kind to it.currentVersion }
        _state.update { cur ->
            val nextHosts = cur.snapshot.hosts.map { hs ->
                if (hs.host.id == targetHost.host.id) {
                    hs.copy(
                        harnesses = hs.harnesses.map { h ->
                            val nextVer = verByKind[h.kind].orEmpty()
                            if (nextVer.isNotBlank()) h.copy(version = nextVer) else h
                        },
                        harnessUpgrades = allStates,
                    )
                } else {
                    hs
                }
            }
            cur.copy(snapshot = cur.snapshot.copy(hosts = nextHosts))
        }
        val filtered = if (normHarness.isEmpty()) allStates else allStates.filter { it.kind == normHarness }
        HarnessUpgradeResult(hostId = targetHost.host.id, states = filtered, updatedAt = now)
    }

    override suspend fun cancelHarnessUpgrade(
        hostId: String,
        harness: String,
    ): Result<HarnessUpgradeResult> = runCatching {
        val targetHost = _state.value.snapshot.hosts.firstOrNull { it.host.id == hostId }
            ?: _state.value.snapshot.hosts.firstOrNull()
            ?: error("Unknown demo host $hostId")
        val now = currentIsoTimestamp()
        val normHarness = harness.trim().lowercase()
        val allStates = stateLock.withLock {
            val map = demoHarnessUpgradesByHost.getOrPut(targetHost.host.id) {
                defaultDemoHarnessUpgrades().associateByTo(LinkedHashMap()) { it.kind }
            }
            val kinds = if (normHarness.isEmpty()) map.keys.toList() else listOf(normHarness)
            kinds.forEach { k ->
                val cur = map[k] ?: return@forEach
                if (cur.isActive) {
                    map[k] = cur.copy(
                        phase = ProtocolConstants.HARNESS_UPGRADE_PHASE_CANCELLED,
                        finishedAt = now,
                        updatedAt = now,
                    )
                }
            }
            map.values.toList()
        }
        _state.update { cur ->
            val nextHosts = cur.snapshot.hosts.map { hs ->
                if (hs.host.id == targetHost.host.id) hs.copy(harnessUpgrades = allStates) else hs
            }
            cur.copy(snapshot = cur.snapshot.copy(hosts = nextHosts))
        }
        val filtered = if (normHarness.isEmpty()) allStates else allStates.filter { it.kind == normHarness }
        HarnessUpgradeResult(hostId = targetHost.host.id, states = filtered, updatedAt = now)
    }

    override suspend fun submitAnnotationsJSON(
        hostId: String,
        paramsJson: String,
    ): Result<Unit> = runCatching {
        val obj = ProtocolJson.parseToJsonElement(paramsJson) as? JsonObject
            ?: throw IllegalArgumentException("ERR_INVALID_PARAMS: JSON object expected")
        val sessionId = (obj["session_id"] as? JsonPrimitive)?.contentOrNull?.trim().orEmpty()
        if (sessionId.isNotEmpty()) {
            val now = currentIsoTimestamp()
            val reactivated = stateLock.withLock { reactivateArchivedDemoSessionLocked(sessionId, now) }
            if (reactivated != null || _state.value.snapshot.sessions[sessionId]?.archived == true) {
                _state.update { cur ->
                    val (nextSessions, _) = mergeReactivatedDemoSession(
                        sessions = cur.snapshot.sessions,
                        sessionId = sessionId,
                        reactivated = reactivated,
                        nowIso = now,
                    )
                    val nextSnap = cur.snapshot.copy(sessions = nextSessions)
                    cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
                }
            }
        }
    }

    override suspend fun listMemories(
        hostId: String,
        projectId: String,
        sessionId: String,
        scope: String,
    ): Result<List<MemoryRecord>> = runCatching {
        stateLock.withLock {
            demoMemories.filter { mem ->
                (projectId.isBlank() || mem.projectId == projectId) &&
                    (sessionId.isBlank() || mem.sessionId == sessionId) &&
                    (scope.isBlank() || mem.scope == scope)
            }
        }
    }

    override suspend fun upsertMemoryJSON(
        hostId: String,
        paramsJson: String,
    ): Result<Unit> = runCatching {
        val obj = ProtocolJson.parseToJsonElement(paramsJson) as? JsonObject
            ?: throw IllegalArgumentException("ERR_INVALID_PARAMS: JSON object expected")
        val projectId = (obj["project_id"] as? JsonPrimitive)?.contentOrNull.orEmpty()
        val sessionId = (obj["session_id"] as? JsonPrimitive)?.contentOrNull.orEmpty()
        val scope = (obj["scope"] as? JsonPrimitive)?.contentOrNull.orEmpty().ifBlank { "project" }
        val key = (obj["key"] as? JsonPrimitive)?.contentOrNull.orEmpty()
        val content = (obj["content"] as? JsonPrimitive)?.contentOrNull.orEmpty()
        val tags = (obj["tags"] as? JsonArray)?.mapNotNull { (it as? JsonPrimitive)?.contentOrNull } ?: emptyList()
        stateLock.withLock {
            val existingIdx = demoMemories.indexOfFirst {
                it.projectId == projectId && it.sessionId == sessionId && it.scope == scope && it.key == key
            }
            val record = MemoryRecord(
                id = if (existingIdx >= 0) demoMemories[existingIdx].id else "mem-demo-${randomUuidString().take(8)}",
                projectId = projectId,
                sessionId = sessionId,
                scope = scope,
                key = key,
                content = content,
                tags = tags,
                updatedAt = currentIsoTimestamp(),
            )
            if (existingIdx >= 0) demoMemories[existingIdx] = record else demoMemories += record
        }
    }

    override suspend fun deleteMemory(
        hostId: String,
        projectId: String,
        scope: String,
        key: String,
    ): Result<Unit> = runCatching {
        val trimmedScope = scope.trim().ifEmpty { "project" }
        val trimmedKey = key.trim()
        require(trimmedKey.isNotEmpty()) { "ERR_INVALID_PARAMS: key is required" }
        stateLock.withLock {
            demoMemories.removeAll { mem ->
                (projectId.isBlank() || mem.projectId == projectId) &&
                    mem.scope == trimmedScope &&
                    mem.key == trimmedKey
            }
        }
    }

    override suspend fun listWorkspaceArtifacts(
        hostId: String,
        projectId: String,
        worktreeId: String,
        query: String,
        category: String,
        limit: Int,
    ): Result<WorkspaceArtifactsResult> = runCatching {
        val project = _state.value.snapshot.projects.firstOrNull { it.id == projectId }
        val builtIn = listOf(
            ArtifactInfo(
                path = "reports/Q4-Revenue-Model.xlsx",
                name = "Q4-Revenue-Model.xlsx",
                category = ProtocolConstants.ARTIFACT_CATEGORY_SPREADSHEET,
                mimeType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
                sizeBytes = 44_920L,
                binary = true,
                modifiedAt = "2026-12-03T03:30:00Z",
                status = "M",
                hasBackup = true,
                latestBackupId = "bak-demo-xlsx-01",
                previewable = true,
            ),
            ArtifactInfo(
                path = "docs/Executive-Brief.docx",
                name = "Executive-Brief.docx",
                category = ProtocolConstants.ARTIFACT_CATEGORY_DOCUMENT,
                mimeType = "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
                sizeBytes = 31_240L,
                binary = true,
                modifiedAt = "2026-12-03T03:18:00Z",
                status = "M",
                hasBackup = true,
                latestBackupId = "bak-demo-docx-01",
                previewable = true,
            ),
            ArtifactInfo(
                path = "reports/Board-Deck-Q4.pptx",
                name = "Board-Deck-Q4.pptx",
                category = ProtocolConstants.ARTIFACT_CATEGORY_PRESENTATION,
                mimeType = "application/vnd.openxmlformats-officedocument.presentationml.presentation",
                sizeBytes = 186_400L,
                binary = true,
                modifiedAt = "2026-12-03T02:55:00Z",
                status = "A",
                previewable = false,
            ),
            ArtifactInfo(
                path = "reports/Audit-Summary.pdf",
                name = "Audit-Summary.pdf",
                category = ProtocolConstants.ARTIFACT_CATEGORY_PDF,
                mimeType = "application/pdf",
                sizeBytes = 98_120L,
                binary = true,
                modifiedAt = "2026-12-03T02:20:00Z",
                previewable = false,
            ),
            ArtifactInfo(
                path = "charts/margin-trend.png",
                name = "margin-trend.png",
                category = ProtocolConstants.ARTIFACT_CATEGORY_IMAGE,
                mimeType = "image/png",
                sizeBytes = 68L,
                binary = true,
                modifiedAt = "2026-12-03T03:22:00Z",
                status = "A",
                previewable = true,
            ),
            ArtifactInfo(
                path = "docs/Release-Notes.md",
                name = "Release-Notes.md",
                category = ProtocolConstants.ARTIFACT_CATEGORY_DOCUMENT,
                mimeType = "text/markdown; charset=utf-8",
                sizeBytes = 342L,
                binary = false,
                modifiedAt = "2026-12-03T03:10:00Z",
                status = "M",
                previewable = true,
            ),
        )
        val staged = stateLock.withLock { demoStagedFiles.values.map { it.first } }
        val q = query.trim().lowercase()
        val cat = category.trim().lowercase()
        val filtered = (staged + builtIn).filter { art ->
            (q.isEmpty() || art.path.lowercase().contains(q) || art.name.lowercase().contains(q)) &&
                (cat.isEmpty() || art.category.equals(cat, ignoreCase = true))
        }
        val sliced = if (limit > 0) filtered.take(limit) else filtered
        WorkspaceArtifactsResult(
            projectId = projectId,
            worktreeId = worktreeId,
            rootPath = project?.rootPath ?: "/srv/repos/skein",
            artifacts = sliced,
            truncated = sliced.size < filtered.size,
        )
    }

    override suspend fun readWorkspaceFileChunk(
        hostId: String,
        projectId: String,
        worktreeId: String,
        filePath: String,
        offset: Long,
        maxBytes: Int,
    ): Result<WorkspaceReadFileResult> = runCatching {
        val trimmedPath = filePath.trim()
        require(trimmedPath.isNotEmpty()) { "ERR_INVALID_PARAMS: path is required" }
        val staged = stateLock.withLock { demoStagedFiles[trimmedPath] }
        val (bytes, mimeType) = when {
            staged != null -> staged.second to staged.first.mimeType.ifBlank { "application/octet-stream" }
            trimmedPath.endsWith(".png", ignoreCase = true) -> {
                val pngBytes = decodeBase64Strict(
                    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==",
                ) ?: ByteArray(0)
                pngBytes to "image/png"
            }
            trimmedPath.endsWith(".md", ignoreCase = true) -> {
                val md = """
                    |# Q4 Release Notes
                    |
                    |## Highlights
                    |- Margin improved by **+3.4 pts** YoY.
                    |- Automated spreadsheet reconciliation ready.
                    |
                    || Region | Revenue | Margin |
                    || --- | ---: | ---: |
                    || APAC | 1,240,000 | 34.2% |
                    || EMEA | 980,000 | 31.8% |
                """.trimMargin().encodeToByteArray()
                md to "text/markdown; charset=utf-8"
            }
            else -> {
                val csv = "Region,Revenue,YoY\r\nAPAC,1240000,+14.2%\r\nEMEA,980000,+9.8%\r\nNA,1520000,+11.4%\r\n"
                    .encodeToByteArray()
                csv to "text/csv; charset=utf-8"
            }
        }
        val start = offset.coerceAtLeast(0L).coerceAtMost(bytes.size.toLong()).toInt()
        val limit = if (maxBytes > 0) maxBytes else bytes.size
        val end = (start + limit).coerceAtMost(bytes.size)
        val slice = bytes.copyOfRange(start, end)
        WorkspaceReadFileResult(
            path = trimmedPath,
            name = trimmedPath.substringAfterLast('/'),
            mimeType = mimeType,
            sizeBytes = bytes.size.toLong(),
            offset = start.toLong(),
            bytesRead = slice.size,
            dataBase64 = encodeDemoBase64(slice),
            eof = end >= bytes.size,
        )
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
    ): Result<WorkspaceTablePreview> = runCatching {
        val trimmedPath = filePath.trim()
        require(trimmedPath.isNotEmpty()) { "ERR_INVALID_PARAMS: path is required" }
        val lower = trimmedPath.lowercase()
        if (lower.endsWith(".docx") || lower.endsWith(".md") || lower.endsWith(".markdown") || lower.endsWith(".txt")) {
            val fmt = lower.substringAfterLast('.')
            return@runCatching WorkspaceTablePreview(
                path = trimmedPath,
                format = fmt,
                textPreview = "# Executive Brief — Q4 FY26\n\n## Key Takeaways\n- Consolidated revenue reached **$3.74M** (+11.8% YoY).\n- Gross margin expanded to **33.1%**.\n\n## Next Quarter Focus\n- Expand APAC enterprise renewals and automate monthly variance sheets.",
                truncated = false,
            )
        }
        val sheets = listOf("Executive Summary", "Regional Breakdown", "Assumptions")
        val activeSheet = sheet.trim().takeIf { it in sheets } ?: sheets.first()
        val (headers, allRows) = when (activeSheet) {
            "Regional Breakdown" -> listOf("Region", "Q3 Actual", "Q4 Actual", "YoY Growth", "Owner") to listOf(
                listOf("APAC", "1,120,000", "1,240,000", "+14.2%", "Lin Wei"),
                listOf("EMEA", "910,000", "980,000", "+9.8%", "Clara Novak"),
                listOf("North America", "1,410,000", "1,520,000", "+11.4%", "Devon Patel"),
            )
            "Assumptions" -> listOf("Parameter", "Base Case", "Upside", "Notes") to listOf(
                listOf("FX USD/EUR", "0.92", "0.90", "Treasury lock"),
                listOf("Net Retention", "114%", "118%", "Enterprise expansion"),
            )
            else -> listOf("Metric", "Q3 FY26", "Q4 FY26", "Delta") to listOf(
                listOf("Revenue ($)", "3,440,000", "3,740,000", "+8.7%"),
                listOf("Gross Margin", "31.9%", "33.1%", "+1.2 pts"),
                listOf("Operating Cash Flow ($)", "680,000", "790,000", "+16.2%"),
                listOf("Active Accounts", "412", "448", "+36"),
            )
        }
        val colCap = if (maxCols > 0) maxCols else headers.size
        val rowStart = offsetRow.coerceAtLeast(0).coerceAtMost(allRows.size)
        val rowCap = if (maxRows > 0) maxRows else allRows.size
        val slicedRows = allRows.drop(rowStart).take(rowCap).map { it.take(colCap) }
        val slicedHeaders = headers.take(colCap)
        WorkspaceTablePreview(
            path = trimmedPath,
            format = if (lower.endsWith(".csv")) "csv" else if (lower.endsWith(".tsv")) "tsv" else "xlsx",
            sheets = if (lower.endsWith(".csv") || lower.endsWith(".tsv")) emptyList() else sheets,
            activeSheet = if (lower.endsWith(".csv") || lower.endsWith(".tsv")) "" else activeSheet,
            totalRows = allRows.size,
            totalCols = headers.size,
            offsetRow = rowStart,
            headers = slicedHeaders,
            rows = slicedRows,
            truncated = (rowStart + slicedRows.size) < allRows.size || colCap < headers.size,
        )
    }

    override suspend fun stageWorkspaceAttachment(
        hostId: String,
        projectId: String,
        worktreeId: String,
        fileName: String,
        mimeType: String,
        dataBase64: String,
    ): Result<WorkspaceStageAttachmentResult> = runCatching {
        val cleanName = fileName.trim().substringAfterLast('/').substringAfterLast('\\')
        require(cleanName.isNotEmpty()) { "ERR_INVALID_PARAMS: file_name is required" }
        val bytes = if (dataBase64.isNotEmpty()) {
            decodeBase64Strict(dataBase64)
                ?: throw IllegalArgumentException("ERR_INVALID_PARAMS: invalid base64 payload")
        } else {
            ByteArray(0)
        }
        val relPath = ".skein/inbox/$cleanName"
        val category = LocalProtocolRules.classifyArtifactCategory(cleanName)
        val resolvedMime = mimeType.ifBlank { "application/octet-stream" }
        val info = ArtifactInfo(
            path = relPath,
            name = cleanName,
            category = category,
            mimeType = resolvedMime,
            sizeBytes = bytes.size.toLong(),
            binary = category != ProtocolConstants.ARTIFACT_CATEGORY_CODE,
            modifiedAt = currentIsoTimestamp(),
            status = "A",
            previewable = true,
        )
        stateLock.withLock { demoStagedFiles[relPath] = info to bytes }
        WorkspaceStageAttachmentResult(
            path = relPath,
            relativePath = relPath,
            sizeBytes = bytes.size.toLong(),
            mimeType = resolvedMime,
            category = category,
            summary = "Staged $cleanName (${bytes.size} bytes)",
        )
    }

    override suspend fun listWorkspaceBackups(
        hostId: String,
        projectId: String,
        worktreeId: String,
        filePath: String,
    ): Result<WorkspaceBackupsResult> = runCatching {
        val target = filePath.trim()
        val list = stateLock.withLock {
            demoBackups.filter { target.isEmpty() || it.originalPath == target }
        }
        WorkspaceBackupsResult(backups = list)
    }

    override suspend fun restoreWorkspaceBackup(
        hostId: String,
        projectId: String,
        worktreeId: String,
        backupId: String,
    ): Result<WorkspaceRestoreBackupResult> = runCatching {
        val trimmedId = backupId.trim()
        require(trimmedId.isNotEmpty()) { "ERR_INVALID_PARAMS: backup_id is required" }
        val entry = stateLock.withLock { demoBackups.firstOrNull { it.id == trimmedId } }
        WorkspaceRestoreBackupResult(
            restoredPath = entry?.originalPath ?: "reports/Q4-Revenue-Model.xlsx",
            backupId = trimmedId,
        )
    }

    override suspend fun probeOfficeToolchain(
        hostId: String,
        force: Boolean,
    ): Result<OfficeToolchainReport> = runCatching {
        OfficeToolchainReport(
            checkedAt = currentIsoTimestamp(),
            pythonAvailable = true,
            pythonBinary = "/usr/bin/python3",
            pythonVersion = "3.12.4",
            tools = listOf(
                OfficeToolStatus(
                    name = "openpyxl",
                    kind = "python_pkg",
                    available = true,
                    version = "3.1.5",
                ),
                OfficeToolStatus(
                    name = "python-docx",
                    kind = "python_pkg",
                    available = true,
                    version = "1.1.2",
                ),
                OfficeToolStatus(
                    name = "python-pptx",
                    kind = "python_pkg",
                    available = true,
                    version = "1.0.2",
                ),
                OfficeToolStatus(
                    name = "pypdf",
                    kind = "python_pkg",
                    available = true,
                    version = "5.1.0",
                ),
                OfficeToolStatus(
                    name = "pandoc",
                    kind = "cli",
                    available = true,
                    version = "3.5",
                    binaryPath = "/usr/bin/pandoc",
                ),
                OfficeToolStatus(
                    name = "libreoffice",
                    kind = "cli",
                    available = false,
                    installHint = "brew install --cask libreoffice",
                ),
            ),
        )
    }

    private fun encodeDemoBase64(bytes: ByteArray): String {
        if (bytes.isEmpty()) return ""
        val table = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
        val sb = StringBuilder(((bytes.size + 2) / 3) * 4)
        var i = 0
        while (i < bytes.size) {
            val b0 = bytes[i].toInt() and 0xFF
            val hasB1 = i + 1 < bytes.size
            val hasB2 = i + 2 < bytes.size
            val b1 = if (hasB1) bytes[i + 1].toInt() and 0xFF else 0
            val b2 = if (hasB2) bytes[i + 2].toInt() and 0xFF else 0
            val triple = (b0 shl 16) or (b1 shl 8) or b2
            sb.append(table[(triple ushr 18) and 0x3F])
            sb.append(table[(triple ushr 12) and 0x3F])
            sb.append(if (hasB1) table[(triple ushr 6) and 0x3F] else '=')
            sb.append(if (hasB2) table[triple and 0x3F] else '=')
            i += 3
        }
        return sb.toString()
    }

    override fun setLocale(localeTag: String) {
        val trimmed = localeTag.trim()
        if (trimmed.isNotEmpty()) {
            stateLock.withLock { activeLocale = trimmed }
        }
    }

    private fun defaultNewThreadTitle(localeOverride: String = ""): String {
        val effectiveLocale = localeOverride.trim().ifEmpty {
            stateLock.withLock { activeLocale }
        }
        return if (effectiveLocale.startsWith("zh", ignoreCase = true)) "新建会话" else "New Thread"
    }

    override suspend fun openProjectWithName(
        hostId: String,
        rootPath: String,
        name: String,
    ): Result<Project> = runCatching {
        val trimmed = rootPath.trim()
        require(trimmed.isNotEmpty()) { "rootPath is required" }
        val parsedGit = GitUrlSupport.parseGitCloneUrl(trimmed)
        val resolvedRoot = if (parsedGit != null) "/Users/demo/.skein/repos/${parsedGit.repoName}" else trimmed
        val normalizedPath = resolvedRoot.let { raw ->
            when {
                raw == "~" -> "/Users/demo"
                raw.startsWith("~/") || raw.startsWith("~\\") -> "/Users/demo/${raw.drop(2)}"
                else -> raw
            }
        }.replace('\\', '/').trimEnd('/').ifEmpty { "/" }
        val existing = _state.value.snapshot.projects.firstOrNull {
            it.hostId == hostId && it.rootPath == resolvedRoot
        }
        if (existing != null) return@runCatching existing
        val now = currentIsoTimestamp()
        val resolvedName = name.trim().ifEmpty {
            parsedGit?.repoName ?: trimmed.trimEnd('/', '\\').substringAfterLast('/').substringAfterLast('\\').ifBlank { "project" }
        }
        val isGit = parsedGit != null || normalizedPath in DEMO_GIT_DIRS
        val project = Project(
            id = "proj-demo-${randomUuidString().take(8)}",
            hostId = hostId,
            name = resolvedName,
            rootPath = resolvedRoot,
            defaultBranch = if (isGit) "main" else "",
            workspaceKind = if (isGit) ProtocolConstants.WORKSPACE_KIND_GIT else ProtocolConstants.WORKSPACE_KIND_FOLDER,
            sortOrder = 1,
            createdAt = now,
            updatedAt = now,
        )
        val mainWt = WorktreeInfo(
            id = "wt-main-${project.id.takeLast(6)}",
            projectId = project.id,
            name = if (isGit) "main" else resolvedName,
            path = resolvedRoot,
            branch = if (isGit) "main" else "",
            baseBranch = if (isGit) "main" else "",
            isMain = true,
            updatedAt = now,
        )
        _state.update { cur ->
            val mergedProjects = SidebarGroupingFallback.mergeOpenedProjectForDisplay(
                existing = cur.snapshot.projects,
                opened = project,
            )
            val nextBranches = if (isGit) {
                cur.snapshot.branches + (
                    project.id to listOf(
                        BranchRef(name = "main", current = true, isDefault = true, worktreeId = mainWt.id, worktreePath = trimmed),
                    )
                )
            } else {
                cur.snapshot.branches
            }
            cur.copy(
                snapshot = cur.snapshot.copy(
                    projects = mergedProjects,
                    worktrees = cur.snapshot.worktrees + (project.id to listOf(mainWt)),
                    branches = nextBranches,
                ),
            )
        }
        project
    }

    override suspend fun removeProject(hostId: String, projectId: String): Result<Unit> = runCatching {
        _state.update { cur ->
            cur.copy(
                snapshot = cur.snapshot.copy(
                    projects = cur.snapshot.projects.filterNot { it.id == projectId },
                    worktrees = cur.snapshot.worktrees - projectId,
                    branches = cur.snapshot.branches - projectId,
                ),
            )
        }
    }

    override suspend fun reorderProjects(
        hostId: String,
        projectIds: List<String>,
    ): Result<List<Project>> = runCatching {
        val normalizedHostId = hostId.trim().ifEmpty { "host-local" }
        val cleanRequested = ArrayList<String>(projectIds.size)
        val seenRequested = HashSet<String>(projectIds.size)
        for (raw in projectIds) {
            val id = raw.trim()
            if (id.isNotEmpty() && seenRequested.add(id)) {
                cleanRequested.add(id)
            }
        }
        require(cleanRequested.isNotEmpty()) { "ERR_INVALID_PARAMS: project_ids is required" }

        var orderedHostProjects: List<Project> = emptyList()
        val now = currentIsoTimestamp()
        _state.update { cur ->
            val matching = cur.snapshot.projects.filter {
                it.hostId.trim().ifEmpty { "host-local" } == normalizedHostId
            }
            val others = cur.snapshot.projects.filterNot {
                it.hostId.trim().ifEmpty { "host-local" } == normalizedHostId
            }
            val byId = matching.associateBy { it.id }
            val reordered = ArrayList<Project>(matching.size)
            val placed = HashSet<String>(matching.size)
            for (id in cleanRequested) {
                val p = byId[id] ?: continue
                if (placed.add(p.id)) {
                    reordered.add(p)
                }
            }
            for (p in matching) {
                if (placed.add(p.id)) {
                    reordered.add(p)
                }
            }
            orderedHostProjects = reordered.mapIndexed { idx, p ->
                p.copy(sortOrder = idx + 1, updatedAt = now)
            }
            val merged = SidebarGroupingFallback.sortProjectsForDisplay(others + orderedHostProjects)
            cur.copy(snapshot = cur.snapshot.copy(projects = merged))
        }
        orderedHostProjects
    }

    override suspend fun listBranches(hostId: String, projectId: String): Result<List<BranchRef>> = runCatching {
        _state.value.snapshot.branches[projectId].orEmpty()
    }

    override suspend fun listWorktreeFiles(
        hostId: String,
        worktreeId: String,
        query: String,
        limit: Int,
    ): Result<ListWorktreeFilesResult> = runCatching {
        val all = _state.value.snapshot.worktreeFiles[worktreeId].orEmpty()
        val q = query.trim().lowercase()
        val filtered = all.filter { q.isEmpty() || it.lowercase().contains(q) }
        val sliced = if (limit > 0) filtered.take(limit) else filtered
        ListWorktreeFilesResult(
            worktreeId = worktreeId,
            files = sliced,
            truncated = sliced.size < filtered.size,
        )
    }

    override suspend fun applyHunk(hostId: String, worktreeId: String, patch: String): Result<Unit> = runCatching {
        require(patch.isNotBlank()) { "patch is required" }
    }

    override suspend fun revertHunk(hostId: String, worktreeId: String, patch: String): Result<Unit> = runCatching {
        require(patch.isNotBlank()) { "patch is required" }
    }

    override suspend fun listSessions(
        hostId: String,
        projectId: String,
        includeArchived: Boolean,
    ): Result<List<Session>> = runCatching {
        val (archivedIds, archivedMap) = stateLock.withLock {
            archivedSessionIds.toSet() to archivedSessionsById.toMap()
        }
        val combined = LinkedHashMap<String, Session>()
        _state.value.snapshot.sessions.values.forEach { s ->
            val isArch = s.archived || s.id in archivedIds
            if (includeArchived || !isArch) {
                combined[s.id] = if (isArch) s.copy(archived = true) else s
            }
        }
        if (includeArchived) {
            archivedMap.values.forEach { s ->
                if (s.id !in combined) {
                    combined[s.id] = s.copy(archived = true)
                }
            }
        }
        combined.values.filter { s ->
            (hostId.isBlank() || s.hostId == hostId) &&
                (projectId.isBlank() || s.projectId == projectId) &&
                (includeArchived || (!s.archived && s.id !in archivedIds))
        }
    }

    override suspend fun getSession(hostId: String, sessionId: String): Result<Session> = runCatching {
        _state.value.snapshot.sessions[sessionId]
            ?: stateLock.withLock { archivedSessionsById[sessionId] }
            ?: error("ERR_SESSION_NOT_FOUND: $sessionId")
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
    ): Result<Session> = runCatching {
        val suffix = randomUuidString().take(8)
        val resolvedWtId = when {
            worktreeId.isNotBlank() -> worktreeId
            createWorktree -> createWorktree(hostId, projectId, worktreeBranch, baseBranch).getOrThrow().id
            else -> _state.value.snapshot.worktrees[projectId]?.firstOrNull { it.isMain }?.id.orEmpty()
        }
        val now = currentIsoTimestamp()
        val resolvedHarness = harness.trim().ifEmpty { ProtocolConstants.HARNESS_CODEX }
        val session = Session(
            id = "sess-demo-$suffix",
            projectId = projectId,
            worktreeId = resolvedWtId,
            hostId = hostId,
            title = title.ifBlank { defaultNewThreadTitle(locale) },
            harness = resolvedHarness,
            model = model,
            reasoningEffort = reasoningEffort,
            accessMode = accessMode.trim().ifEmpty { ProtocolConstants.ACCESS_FULL_AUTO },
            status = ProtocolConstants.SESSION_IDLE,
            capabilities = Capabilities(
                canSteer = resolvedHarness != ProtocolConstants.HARNESS_OPENCODE,
                canResume = true,
                supportsThinking = true,
                supportsApprovals = true,
                supportsModelSwitch = true,
                supportsCancel = true,
            ),
            createdAt = now,
            updatedAt = now,
        )
        _state.update { cur ->
            val nextSnap = cur.snapshot.copy(
                sessions = cur.snapshot.sessions + (session.id to session),
                timelines = cur.snapshot.timelines + (session.id to SessionTimeline(sessionId = session.id)),
            )
            cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
        }
        session
    }

    override suspend fun setSessionHarnessWithEffort(
        hostId: String,
        sessionId: String,
        harness: String,
        model: String,
        reasoningEffort: String,
    ): Result<Session> = runCatching {
        val activeExisting = _state.value.snapshot.sessions[sessionId]
        if (activeExisting != null) {
            val resolvedHarness = harness.trim().ifEmpty { activeExisting.harness }
            val updated = activeExisting.copy(
                harness = resolvedHarness,
                model = model.ifBlank { activeExisting.model },
                reasoningEffort = reasoningEffort.ifBlank { activeExisting.reasoningEffort },
                capabilities = activeExisting.capabilities.copy(
                    canSteer = resolvedHarness != ProtocolConstants.HARNESS_OPENCODE,
                ),
                updatedAt = currentIsoTimestamp(),
            )
            _state.update { cur ->
                val nextSnap = cur.snapshot.copy(sessions = cur.snapshot.sessions + (sessionId to updated))
                cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
            }
            return@runCatching updated
        }
        val archivedUpdated = stateLock.withLock {
            val archivedExisting = archivedSessionsById[sessionId] ?: return@withLock null
            val resolvedHarness = harness.trim().ifEmpty { archivedExisting.harness }
            val next = archivedExisting.copy(
                harness = resolvedHarness,
                model = model.ifBlank { archivedExisting.model },
                reasoningEffort = reasoningEffort.ifBlank { archivedExisting.reasoningEffort },
                capabilities = archivedExisting.capabilities.copy(
                    canSteer = resolvedHarness != ProtocolConstants.HARNESS_OPENCODE,
                ),
                updatedAt = currentIsoTimestamp(),
            )
            archivedSessionsById[sessionId] = next
            next
        }
        archivedUpdated ?: error("Unknown demo session $sessionId")
    }

    override suspend fun setSessionModelWithEffort(
        hostId: String,
        sessionId: String,
        model: String,
        reasoningEffort: String,
    ): Result<Unit> = runCatching {
        val activeExisting = _state.value.snapshot.sessions[sessionId]
        if (activeExisting != null) {
            val updated = activeExisting.copy(
                model = model.ifBlank { activeExisting.model },
                reasoningEffort = reasoningEffort.ifBlank { activeExisting.reasoningEffort },
                updatedAt = currentIsoTimestamp(),
            )
            _state.update { cur ->
                val nextSnap = cur.snapshot.copy(sessions = cur.snapshot.sessions + (sessionId to updated))
                cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
            }
            return@runCatching
        }
        val updatedArchived = stateLock.withLock {
            val archivedExisting = archivedSessionsById[sessionId] ?: return@withLock false
            archivedSessionsById[sessionId] = archivedExisting.copy(
                model = model.ifBlank { archivedExisting.model },
                reasoningEffort = reasoningEffort.ifBlank { archivedExisting.reasoningEffort },
                updatedAt = currentIsoTimestamp(),
            )
            true
        }
        if (!updatedArchived) error("Unknown demo session $sessionId")
    }

    override suspend fun listSessionCommands(hostId: String, sessionId: String): Result<List<SlashCommand>> =
        runCatching {
            _state.value.snapshot.sessionCommands[sessionId] ?: defaultDemoCommands()
        }

    override suspend fun refreshHarnessModels(
        hostId: String,
        harness: String,
        force: Boolean,
    ): Result<List<HarnessInfo>> = runCatching {
        val all = defaultDemoHarnesses()
        _state.update { cur ->
            val updatedHosts = cur.snapshot.hosts.map { hs ->
                if (hs.host.id == hostId) hs.copy(harnesses = all) else hs
            }
            cur.copy(snapshot = cur.snapshot.copy(hosts = updatedHosts))
        }
        val filter = harness.trim().lowercase()
        if (filter.isEmpty()) all else all.filter { it.kind.equals(filter, ignoreCase = true) }
    }

    override suspend fun startTurnWithAttachments(
        hostId: String,
        sessionId: String,
        prompt: String,
        attachments: List<ContextAttachment>,
        clientMsgId: String,
    ): Result<String> = runCatching {
        val msgId = clientMsgId.ifBlank { "cmsg-${randomUuidString().take(8)}" }
        val nowMs = currentEpochMillis()
        val now = IsoTimeParser.formatEpochMillis(nowMs)
        val reactivated = stateLock.withLock { reactivateArchivedDemoSessionLocked(sessionId, now) }
        _state.update { cur ->
            val (nextSessions, sess) = mergeReactivatedDemoSession(
                sessions = cur.snapshot.sessions,
                sessionId = sessionId,
                reactivated = reactivated,
                nowIso = now,
            )
            val tl = cur.snapshot.timelines[sessionId] ?: SessionTimeline(sessionId = sessionId)
            val newMsg = TimelineMessage(
                id = "msg-$msgId",
                seq = (tl.messages.maxOfOrNull { it.seq } ?: 100L) + 1L,
                turnId = "turn-$msgId",
                role = ProtocolConstants.ROLE_USER,
                content = prompt,
                attachments = attachments,
                clientMsgId = msgId,
                timestamp = now,
                harness = sess?.harness.orEmpty(),
            )
            val replyMsg = TimelineMessage(
                id = "msg-reply-$msgId",
                seq = newMsg.seq + 1L,
                turnId = newMsg.turnId,
                role = ProtocolConstants.ROLE_ASSISTANT,
                content = "Acknowledged on **$hostId** (${sess?.harness ?: "codex"}). Verified ${attachments.size} attachment(s) for `$sessionId`.",
                streaming = false,
                timestamp = now,
                harness = sess?.harness.orEmpty(),
            )
            val demoTurn = TurnSummary(
                turnId = newMsg.turnId,
                stopReason = "end_turn",
                durationMs = 2_850L,
                activeStreamMs = 2_200L,
                startedAt = IsoTimeParser.formatEpochMillis(nowMs - 2_850L),
                firstTokenAt = IsoTimeParser.formatEpochMillis(nowMs - 2_400L),
                lastTokenAt = now,
                usage = TokenUsage(
                    inputTokens = 5_100L + attachments.size * 640L,
                    outputTokens = 184L,
                    cachedTokens = 2_100L,
                ),
                completed = true,
            )
            val nextTl = tl.copy(
                messages = tl.messages + newMsg + replyMsg,
                turns = tl.turns + (newMsg.turnId to demoTurn),
            )
            val nextSnap = cur.snapshot.copy(
                sessions = nextSessions,
                timelines = cur.snapshot.timelines + (sessionId to nextTl),
            )
            cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
        }
        msgId
    }

    override suspend fun steerTurnWithAnnotations(
        hostId: String,
        sessionId: String,
        turnId: String,
        instruction: String,
        annotations: List<InlineAnnotation>,
        clientMsgId: String,
    ): Result<String> = runCatching {
        val msgId = clientMsgId.ifBlank { "cmsg-${randomUuidString().take(8)}" }
        val now = currentIsoTimestamp()
        val reactivated = stateLock.withLock { reactivateArchivedDemoSessionLocked(sessionId, now) }
        _state.update { cur ->
            val (nextSessions, _) = mergeReactivatedDemoSession(
                sessions = cur.snapshot.sessions,
                sessionId = sessionId,
                reactivated = reactivated,
                nowIso = now,
            )
            val tl = cur.snapshot.timelines[sessionId] ?: SessionTimeline(sessionId = sessionId)
            val steerMsg = TimelineMessage(
                id = "steer-$msgId",
                seq = (tl.messages.maxOfOrNull { it.seq } ?: 100L) + 1L,
                turnId = turnId.ifBlank { "turn-active" },
                role = ProtocolConstants.ROLE_USER,
                content = instruction,
                annotations = annotations,
                steered = true,
                clientMsgId = msgId,
                timestamp = now,
            )
            val nextTl = tl.copy(messages = tl.messages + steerMsg)
            val nextSnap = cur.snapshot.copy(
                sessions = nextSessions,
                timelines = cur.snapshot.timelines + (sessionId to nextTl),
            )
            cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
        }
        msgId
    }

    override suspend fun queueTurn(
        hostId: String,
        sessionId: String,
        prompt: String,
        attachments: List<ContextAttachment>,
    ): Result<QueueTurnResult> = runCatching {
        val trimmed = prompt.trim()
        require(trimmed.isNotEmpty() || attachments.isNotEmpty()) {
            "ERR_INVALID_PARAMS: prompt or attachments must not be empty"
        }
        val curSnap = _state.value.snapshot
        val session = resolveDemoSession(curSnap, sessionId)
        val existingQueue = curSnap.timelines[sessionId]?.queuedTurns.orEmpty()
        val isBusy = session?.status == ProtocolConstants.SESSION_RUNNING ||
            session?.status == ProtocolConstants.SESSION_WAITING_APPROVAL ||
            existingQueue.isNotEmpty()
        if (session != null && !isBusy) {
            startTurnWithAttachments(hostId, sessionId, trimmed, attachments).getOrThrow()
            return@runCatching QueueTurnResult(
                queueId = "",
                sessionId = sessionId,
                position = 0,
            )
        }
        val queueId = "q-demo-${randomUuidString().take(8)}"
        val now = currentIsoTimestamp()
        val reactivated = stateLock.withLock { reactivateArchivedDemoSessionLocked(sessionId, now) }
        var position = 1
        _state.update { cur ->
            val (nextSessions, _) = mergeReactivatedDemoSession(
                sessions = cur.snapshot.sessions,
                sessionId = sessionId,
                reactivated = reactivated,
                nowIso = now,
            )
            val tl = cur.snapshot.timelines[sessionId] ?: SessionTimeline(sessionId = sessionId)
            val item = QueuedTurn(
                queueId = queueId,
                sessionId = sessionId,
                prompt = trimmed,
                attachments = attachments,
                createdAt = now,
            )
            val nextQueued = tl.queuedTurns + item
            position = nextQueued.size
            val nextSnap = cur.snapshot.copy(
                sessions = nextSessions,
                timelines = cur.snapshot.timelines + (sessionId to tl.copy(queuedTurns = nextQueued)),
            )
            cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
        }
        QueueTurnResult(queueId = queueId, sessionId = sessionId, position = position)
    }

    override suspend fun dequeueTurn(hostId: String, sessionId: String, queueId: String): Result<Unit> =
        runCatching {
            val trimmedQueueId = queueId.trim()
            if (trimmedQueueId.isEmpty()) return@runCatching
            _state.update { cur ->
                val tl = cur.snapshot.timelines[sessionId] ?: return@update cur
                val nextQueued = tl.queuedTurns.filterNot { it.queueId == trimmedQueueId }
                if (nextQueued.size == tl.queuedTurns.size) return@update cur
                val nextSnap = cur.snapshot.copy(
                    timelines = cur.snapshot.timelines + (sessionId to tl.copy(queuedTurns = nextQueued)),
                )
                cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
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
    ): Result<SendTurnResult> = runCatching {
        val trimmed = prompt.trim()
        require(trimmed.isNotEmpty() || attachments.isNotEmpty() || annotations.isNotEmpty()) {
            "ERR_INVALID_PARAMS: prompt or attachments must not be empty"
        }
        val curSnap = _state.value.snapshot
        val session = resolveDemoSession(curSnap, sessionId)
        val isActive = session?.status == ProtocolConstants.SESSION_RUNNING ||
            session?.status == ProtocolConstants.SESSION_WAITING_APPROVAL
        val canSteer = session?.capabilities?.canSteer == true
        val effectiveDelivery = delivery.ifBlank { ProtocolConstants.DELIVERY_AUTO }

        when {
            !isActive -> {
                val id = startTurnWithAttachments(hostId, sessionId, trimmed, attachments, clientMsgId).getOrThrow()
                SendTurnResult(sessionId = sessionId, action = "started", clientMsgId = id)
            }
            effectiveDelivery == ProtocolConstants.DELIVERY_QUEUE -> {
                val q = queueTurn(hostId, sessionId, trimmed, attachments).getOrThrow()
                SendTurnResult(
                    sessionId = sessionId,
                    action = if (q.position == 0) "started" else "queued",
                    queueId = q.queueId,
                    position = q.position,
                    clientMsgId = clientMsgId,
                )
            }
            canSteer && (effectiveDelivery == ProtocolConstants.DELIVERY_AUTO || effectiveDelivery == ProtocolConstants.DELIVERY_STEER) -> {
                val activeTurnId = curSnap.timelines[sessionId]
                    ?.messages
                    ?.lastOrNull { it.turnId.isNotBlank() }
                    ?.turnId
                    .orEmpty()
                val id = steerTurnWithAnnotations(hostId, sessionId, activeTurnId, trimmed, annotations, clientMsgId).getOrThrow()
                SendTurnResult(sessionId = sessionId, action = "steered", turnId = activeTurnId, clientMsgId = id)
            }
            effectiveDelivery == ProtocolConstants.DELIVERY_INTERRUPT ||
                (effectiveDelivery == ProtocolConstants.DELIVERY_STEER && !canSteer) -> {
                val queueId = "q-demo-${randomUuidString().take(8)}"
                val now = currentIsoTimestamp()
                val reactivated = stateLock.withLock { reactivateArchivedDemoSessionLocked(sessionId, now) }
                _state.update { cur ->
                    val (nextSessions, _) = mergeReactivatedDemoSession(
                        sessions = cur.snapshot.sessions,
                        sessionId = sessionId,
                        reactivated = reactivated,
                        nowIso = now,
                    )
                    val tl = cur.snapshot.timelines[sessionId] ?: SessionTimeline(sessionId = sessionId)
                    val item = QueuedTurn(
                        queueId = queueId,
                        sessionId = sessionId,
                        prompt = trimmed,
                        attachments = attachments,
                        interrupt = true,
                        createdAt = now,
                    )
                    val nextSnap = cur.snapshot.copy(
                        sessions = nextSessions,
                        timelines = cur.snapshot.timelines + (sessionId to tl.copy(queuedTurns = listOf(item) + tl.queuedTurns)),
                    )
                    cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
                }
                SendTurnResult(
                    sessionId = sessionId,
                    action = "interrupt_queued",
                    queueId = queueId,
                    position = 1,
                    clientMsgId = clientMsgId,
                )
            }
            else -> {
                val q = queueTurn(hostId, sessionId, trimmed, attachments).getOrThrow()
                SendTurnResult(
                    sessionId = sessionId,
                    action = if (q.position == 0) "started" else "queued",
                    queueId = q.queueId,
                    position = q.position,
                    clientMsgId = clientMsgId,
                )
            }
        }
    }

    override suspend fun promoteQueuedTurn(
        hostId: String,
        sessionId: String,
        queueId: String,
        interrupt: Boolean,
    ): Result<SendTurnResult> = runCatching {
        val curSnap = _state.value.snapshot
        val session = resolveDemoSession(curSnap, sessionId)
        val queued = curSnap.timelines[sessionId]?.queuedTurns?.firstOrNull { it.queueId == queueId }
            ?: error("queued turn not found")
        val isActive = session?.status == ProtocolConstants.SESSION_RUNNING ||
            session?.status == ProtocolConstants.SESSION_WAITING_APPROVAL
        val canSteer = session?.capabilities?.canSteer == true

        if (!isActive) {
            dequeueTurn(hostId, sessionId, queueId).getOrThrow()
            val id = startTurnWithAttachments(hostId, sessionId, queued.prompt, queued.attachments).getOrThrow()
            return@runCatching SendTurnResult(sessionId = sessionId, action = "started", queueId = queueId, clientMsgId = id)
        }
        if (!interrupt && canSteer) {
            dequeueTurn(hostId, sessionId, queueId).getOrThrow()
            val activeTurnId = curSnap.timelines[sessionId]
                ?.messages
                ?.lastOrNull { it.turnId.isNotBlank() }
                ?.turnId
                .orEmpty()
            val id = steerTurnWithAnnotations(hostId, sessionId, activeTurnId, queued.prompt).getOrThrow()
            return@runCatching SendTurnResult(sessionId = sessionId, action = "steered", turnId = activeTurnId, queueId = queueId, clientMsgId = id)
        }
        val now = currentIsoTimestamp()
        val reactivated = stateLock.withLock { reactivateArchivedDemoSessionLocked(sessionId, now) }
        _state.update { cur ->
            val (nextSessions, _) = mergeReactivatedDemoSession(
                sessions = cur.snapshot.sessions,
                sessionId = sessionId,
                reactivated = reactivated,
                nowIso = now,
            )
            val tl = cur.snapshot.timelines[sessionId] ?: return@update cur
            val rest = tl.queuedTurns.filterNot { it.queueId == queueId }
            val nextQueued = listOf(queued.copy(interrupt = true)) + rest
            val nextSnap = cur.snapshot.copy(
                sessions = nextSessions,
                timelines = cur.snapshot.timelines + (sessionId to tl.copy(queuedTurns = nextQueued)),
            )
            cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
        }
        SendTurnResult(sessionId = sessionId, action = "interrupt_queued", queueId = queueId, position = 1)
    }

    override suspend fun updatePlan(
        hostId: String,
        sessionId: String,
        steps: List<PlanStep>,
        sendToAgent: Boolean,
        note: String,
    ): Result<Unit> = runCatching {
        val now = currentIsoTimestamp()
        val reactivated = if (sendToAgent) {
            stateLock.withLock { reactivateArchivedDemoSessionLocked(sessionId, now) }
        } else {
            null
        }
        _state.update { cur ->
            val nextSessions = if (sendToAgent) {
                mergeReactivatedDemoSession(
                    sessions = cur.snapshot.sessions,
                    sessionId = sessionId,
                    reactivated = reactivated,
                    nowIso = now,
                ).first
            } else {
                cur.snapshot.sessions
            }
            val nextSnap = cur.snapshot.copy(
                sessions = nextSessions,
                plans = cur.snapshot.plans + (sessionId to steps),
            )
            cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
        }
    }

    override suspend fun getPeerPolicy(hostId: String, projectId: String): Result<PeerPolicy> = runCatching {
        _state.value.snapshot.peerPolicyForProject(hostId, projectId) ?: PeerPolicy()
    }

    override suspend fun setPeerPolicy(
        hostId: String,
        projectId: String,
        policy: PeerPolicy,
    ): Result<Unit> = runCatching {
        val key = projectId.trim().ifEmpty { hostId }
        _state.update { cur ->
            cur.copy(
                snapshot = cur.snapshot.copy(
                    peerPolicies = cur.snapshot.peerPolicies + (key to policy),
                ),
            )
        }
    }

    override suspend fun listPeers(hostId: String, projectId: String): Result<PeerListResult> = runCatching {
        val snap = _state.value.snapshot
        PeerListResult(
            projectId = projectId,
            peers = snap.peerPresences.values.filter { projectId.isBlank() || it.projectId == projectId },
            overlaps = snap.peerOverlaps[projectId].orEmpty(),
            policy = snap.peerPolicyForProject(hostId, projectId) ?: PeerPolicy(),
        )
    }

    override suspend fun listPeerMessages(
        hostId: String,
        projectId: String,
        sessionId: String,
        limit: Int,
    ): Result<PeerMessagesResult> = runCatching {
        val snap = _state.value.snapshot
        val all = if (sessionId.isNotBlank()) {
            snap.timelines[sessionId]?.peerMessages.orEmpty()
        } else {
            snap.timelines.values.flatMap { it.peerMessages }
                .filter { projectId.isBlank() || it.projectId == projectId }
        }
        val slice = if (limit > 0) all.takeLast(limit) else all
        PeerMessagesResult(messages = slice, unreadCount = slice.count { it.readAt == null })
    }

    override suspend fun refreshHostPeers(hostId: String): Result<Unit> = Result.success(Unit)

    override suspend fun createPairInvite(hostId: String): Result<PairingBundle> = runCatching {
        val hs = _state.value.snapshot.hosts.firstOrNull { it.host.id == hostId }
            ?: _state.value.snapshot.hosts.firstOrNull()
        val host = hs?.host
        PairingBundle(
            schemaVersion = ProtocolConstants.SCHEMA_VERSION,
            hostName = host?.name ?: hostId,
            wssUrl = host?.address?.ifBlank { "wss://100.84.12.9:49280/ws" } ?: "wss://100.84.12.9:49280/ws",
            certFingerprintSha256 = host?.certFingerprintSha256.orEmpty(),
            relay = if (host != null && host.relayUrl.isNotBlank() && host.relayRouteId.isNotBlank()) {
                RelayEndpoint(
                    relayUrl = host.relayUrl,
                    routeId = host.relayRouteId,
                    hostPublicKeyX25519 = host.hostPublicKeyX25519,
                )
            } else {
                null
            },
            oneTimeCode = "SKN-${(1000..9999).random()}-${(1000..9999).random()}",
            expiresAt = IsoTimeParser.formatEpochMillis(currentEpochMillis() + 300_000L),
        )
    }

    override suspend fun listPairedClients(hostId: String): Result<List<PairedClient>> = runCatching {
        stateLock.withLock { demoPairedClients[hostId]?.toList().orEmpty() }
    }

    override suspend fun revokePairedClient(hostId: String, clientId: String): Result<Unit> = runCatching {
        stateLock.withLock {
            val list = demoPairedClients[hostId] ?: return@withLock
            val idx = list.indexOfFirst { it.id == clientId }
            if (idx >= 0) {
                list[idx] = list[idx].copy(revoked = true)
            }
        }
    }

    override suspend fun openPty(
        hostId: String,
        worktreeId: String,
        cwd: String,
        cols: Int,
        rows: Int,
    ): Result<String> = runCatching {
        val ptyId = "pty-demo-${randomUuidString().take(8)}"
        val resolvedCwd = cwd.ifBlank {
            _state.value.snapshot.worktrees.values.flatten()
                .firstOrNull { it.id == worktreeId }?.path
                ?: "/srv/repos/skein"
        }
        stateLock.withLock { demoPtys[ptyId] = resolvedCwd }
        val banner = "Connected to remote PTY on $hostId ($resolvedCwd)\r\nskein@$hostId:$resolvedCwd$ "
        _ptyOutput.tryEmit(PtyOutputEvent(ptyId, banner.encodeToByteArray()))
        ptyId
    }

    override suspend fun writePty(ptyId: String, data: ByteArray): Result<Unit> = runCatching {
        val cwd = stateLock.withLock { demoPtys[ptyId] } ?: error("Unknown demo PTY $ptyId")
        val text = data.decodeToString()
        _ptyOutput.tryEmit(PtyOutputEvent(ptyId, data.copyOf()))
        val trimmed = text.trim()
        when {
            trimmed == "exit" -> {
                stateLock.withLock { demoPtys.remove(ptyId) }
                _ptyOutput.tryEmit(PtyOutputEvent(ptyId, "\r\nlogout\r\n".encodeToByteArray()))
                _ptyClosed.tryEmit(PtyClosedEvent(ptyId, ""))
            }
            trimmed == "pwd" -> {
                _ptyOutput.tryEmit(PtyOutputEvent(ptyId, "\r\n$cwd\r\nskein:$cwd$ ".encodeToByteArray()))
            }
            trimmed == "ls" -> {
                _ptyOutput.tryEmit(
                    PtyOutputEvent(
                        ptyId,
                        "\r\nAGENTS.md  PLAN.md  apps/  cmd/  go.mod  internal/  pkg/\r\nskein:$cwd$ ".encodeToByteArray(),
                    ),
                )
            }
            trimmed == "git status" -> {
                _ptyOutput.tryEmit(
                    PtyOutputEvent(
                        ptyId,
                        "\r\nOn branch feat/ssh-pinning\r\nmodified: internal/transport/ssh.go\r\nmodified: internal/transport/tls.go\r\nskein:$cwd$ ".encodeToByteArray(),
                    ),
                )
            }
            text.endsWith("\n") || text.endsWith("\r") -> {
                _ptyOutput.tryEmit(PtyOutputEvent(ptyId, "\r\nskein:$cwd$ ".encodeToByteArray()))
            }
        }
    }

    override suspend fun resizePty(ptyId: String, cols: Int, rows: Int): Result<Unit> = runCatching {
        require(cols in 1..65535 && rows in 1..65535) { "Invalid PTY dimensions" }
        require(stateLock.withLock { demoPtys.containsKey(ptyId) }) { "Unknown demo PTY $ptyId" }
    }

    override suspend fun closePty(ptyId: String): Result<Unit> = runCatching {
        val removed = stateLock.withLock { demoPtys.remove(ptyId) != null }
        if (removed) {
            _ptyClosed.tryEmit(PtyClosedEvent(ptyId, ""))
        }
    }

    override suspend fun getUsageSummary(
        hostId: String,
        params: UsageSummaryParams,
    ): Result<UsageSummaryResult> = runCatching {
        buildDemoUsageSummary(hostId = hostId, params = params)
    }

    override suspend fun getUsageQuotas(
        hostId: String,
        params: UsageQuotasParams,
    ): Result<UsageQuotasResult> = runCatching {
        val result = buildDemoUsageQuotas(hostId = hostId, params = params)
        if (params.forceRefresh) {
            val nowMs = currentEpochMillis()
            _state.update { cur ->
                val nextHosts = cur.snapshot.hosts.map { hs ->
                    if (hostId.isBlank() || hs.host.id == hostId.trim()) {
                        hs.copy(usageQuotas = buildDemoHostQuotas(hs.host.id, hs.host.name, nowMs))
                    } else {
                        hs
                    }
                }
                cur.copy(snapshot = cur.snapshot.copy(hosts = nextHosts))
            }
        }
        result
    }

    override suspend fun checkAppUpdate(
        hostId: String,
        target: String,
        currentVersionCode: Long,
        currentVersionName: String,
    ): Result<AppUpdateCheckResult> = runCatching {
        val hostName = _state.value.snapshot.hosts.firstOrNull { it.host.id == hostId }?.host?.name.orEmpty()
        AppUpdateCheckResult(
            hostId = hostId,
            hostName = hostName,
            source = ProtocolConstants.UPDATE_SOURCE_DAEMON,
            available = false,
            releases = emptyList(),
            checkedAt = currentIsoTimestamp(),
        )
    }

    override suspend fun refreshAppUpdates(hostId: String): Result<AppUpdateCheckResult> =
        checkAppUpdate(hostId = hostId, target = "", currentVersionCode = 0L, currentVersionName = "")

    override suspend fun startAppUpdateDownload(
        hostId: String,
        target: String,
        releaseId: String,
        destDirOrPath: String,
    ): Result<AppUpdateDownloadState> =
        Result.failure(IllegalStateException(ProtocolConstants.ERR_UPDATE_NOT_AVAILABLE))

    override suspend fun appUpdateDownloadState(): Result<AppUpdateDownloadState> =
        Result.success(AppUpdateDownloadState(phase = ProtocolConstants.UPDATE_PHASE_IDLE))

    override suspend fun cancelAppUpdateDownload(): Result<Unit> = Result.success(Unit)

    override suspend fun registerPushDevice(
        hostId: String,
        params: RegisterPushDeviceParamsDto,
    ): Result<PushDeviceRecordDto> = runCatching {
        val resolvedHostId = hostId.trim().ifEmpty { "host-devbox" }
        val resolvedDeviceId = params.deviceId.trim().ifEmpty { "demo-device-1" }
        val record = PushDeviceRecordDto(
            deviceId = resolvedDeviceId,
            pairedClientId = "client-demo-mobile",
            platform = params.platform.trim().lowercase().ifEmpty { ProtocolConstants.PUSH_PLATFORM_FCM },
            environment = params.environment.trim().lowercase().ifEmpty { ProtocolConstants.PUSH_ENV_PRODUCTION },
            topic = params.topic.trim(),
            locale = params.locale.trim().ifEmpty { activeLocale },
            prefs = params.prefs ?: PushPreferencesDto(),
            hasAlertToken = params.token.isNotBlank(),
            hasLiveActivityToken = params.liveActivityToken.isNotBlank(),
            hasLiveActivityStartToken = params.liveActivityStartToken.isNotBlank(),
            updatedAt = currentIsoTimestamp(),
        )
        stateLock.withLock {
            demoPushDevicesByHost.getOrPut(resolvedHostId) { LinkedHashMap() }[resolvedDeviceId] = record
        }
        record
    }

    override suspend fun unregisterPushDevice(
        hostId: String,
        deviceId: String,
    ): Result<Unit> = runCatching {
        val resolvedHostId = hostId.trim()
        val resolvedDeviceId = deviceId.trim()
        if (resolvedHostId.isNotEmpty() && resolvedDeviceId.isNotEmpty()) {
            stateLock.withLock {
                demoPushDevicesByHost[resolvedHostId]?.remove(resolvedDeviceId)
            }
        }
    }

    override suspend fun getPushStatus(hostId: String): Result<PushStatusResultDto> = runCatching {
        val resolvedHostId = hostId.trim()
        val devices = stateLock.withLock {
            demoPushDevicesByHost[resolvedHostId]?.values?.toList().orEmpty()
        }
        PushStatusResultDto(
            relayConnected = true,
            pushSupported = true,
            registeredDevices = devices.size,
            unsupportedReason = "",
            devices = devices,
        )
    }
    override fun parsePairingPreview(rawJson: String): Result<PairingBundle> = runCatching {
        val bundle = ProtocolJson.decodeFromString<PairingBundle>(rawJson)
        require(bundle.schemaVersion == ProtocolConstants.SCHEMA_VERSION) {
            "Unsupported schema_version: ${bundle.schemaVersion}"
        }
        require(bundle.hostName.isNotBlank() && (bundle.hasDirectWss || bundle.hasRelayFallback)) {
            "PairingBundle requires host_name and wss_url or relay endpoint"
        }
        bundle
    }

    override fun close() = Unit

    fun triggerSecurityAlertDemo(
        errorCode: String = ProtocolConstants.ERR_CERT_FINGERPRINT_MISMATCH,
    ) {
        _securityAlerts.tryEmit(
            SecurityAlertEvent(
                hostId = "host-lab-gpu-01",
                hostName = "lab-gpu-01",
                errorCode = errorCode,
                expected = "sha256:8f434346648f6b96df89dda901c5176b10a6d83961dd3c1ac88b59b2dc327aa4",
                actual = "sha256:de9f2c7fd25e1b3afad3e85a0bd17d9b100db4b3c0ffee1234567890abcdef12",
            ),
        )
    }

    fun setSyncLockoutDemo(syncing: Boolean) {
        _state.update { cur ->
            val hosts = cur.snapshot.hosts.mapIndexed { idx, hs ->
                if (idx == 0) {
                    if (syncing) {
                        hs.copy(
                            phase = ProtocolConstants.PHASE_SYNCING_SEQ,
                            syncLocalSeq = 84L,
                            syncTargetSeq = 112L,
                        )
                    } else {
                        hs.copy(
                            phase = ProtocolConstants.PHASE_LIVE,
                            syncLocalSeq = 112L,
                            syncTargetSeq = 112L,
                        )
                    }
                } else {
                    hs
                }
            }
            cur.copy(snapshot = cur.snapshot.copy(hosts = hosts))
        }
    }

    companion object {
        private val DEMO_BROWSE_ROOTS: List<ProjectBrowseRoot> = listOf(
            ProjectBrowseRoot(label = "Home", path = "/Users/demo", kind = "home"),
            ProjectBrowseRoot(label = "Projects", path = "/Users/demo/Projects", kind = "shortcut"),
            ProjectBrowseRoot(label = "Documents", path = "/Users/demo/Documents", kind = "shortcut"),
            ProjectBrowseRoot(label = "/", path = "/", kind = "root"),
        )

        private val DEMO_GIT_DIRS: Set<String> = setOf(
            "/Users/demo/Projects/skein",
            "/Users/demo/Projects/relay-ops",
        )

        private val DEMO_DIR_TREE: Map<String, List<String>> = mapOf(
            "/" to listOf("Users", "srv", "opt"),
            "/Users" to listOf("demo"),
            "/Users/demo" to listOf("Desktop", "Documents", "Projects", ".cache", ".config"),
            "/Users/demo/Desktop" to listOf("notes-archive"),
            "/Users/demo/Desktop/notes-archive" to emptyList(),
            "/Users/demo/Documents" to listOf("Specs", "Quarterly-Reports"),
            "/Users/demo/Documents/Specs" to emptyList(),
            "/Users/demo/Documents/Quarterly-Reports" to emptyList(),
            "/Users/demo/Projects" to listOf("skein", "docs-q4", "relay-ops", "sandbox-notes", ".templates"),
            "/Users/demo/Projects/skein" to listOf("apps", "cmd", "internal", "pkg", ".git"),
            "/Users/demo/Projects/skein/apps" to listOf("desktop", "mobile"),
            "/Users/demo/Projects/skein/apps/desktop" to emptyList(),
            "/Users/demo/Projects/skein/apps/mobile" to emptyList(),
            "/Users/demo/Projects/skein/cmd" to emptyList(),
            "/Users/demo/Projects/skein/internal" to emptyList(),
            "/Users/demo/Projects/skein/pkg" to emptyList(),
            "/Users/demo/Projects/skein/.git" to emptyList(),
            "/Users/demo/Projects/docs-q4" to listOf("briefs", "tables"),
            "/Users/demo/Projects/docs-q4/briefs" to emptyList(),
            "/Users/demo/Projects/docs-q4/tables" to emptyList(),
            "/Users/demo/Projects/relay-ops" to listOf("deploy", "scripts"),
            "/Users/demo/Projects/relay-ops/deploy" to emptyList(),
            "/Users/demo/Projects/relay-ops/scripts" to emptyList(),
            "/Users/demo/Projects/sandbox-notes" to emptyList(),
            "/Users/demo/Projects/.templates" to emptyList(),
            "/Users/demo/.cache" to emptyList(),
            "/Users/demo/.config" to emptyList(),
            "/srv" to listOf("worktrees"),
            "/srv/worktrees" to emptyList(),
            "/opt" to emptyList(),
        )

        private data class DemoUsageEntry(
            val daysAgo: Int,
            val hostId: String,
            val projectId: String,
            val projectName: String,
            val sessionId: String,
            val sessionTitle: String,
            val harness: String,
            val model: String,
            val displayName: String,
            val provider: String,
            val brand: String,
            val turns: Long,
            val inputTokens: Long,
            val outputTokens: Long,
            val reasoningTokens: Long,
            val cachedTokens: Long,
            val cacheWriteTokens: Long,
            val costUsd: Double,
            val costSource: String,
            val unpricedTurns: Long = 0L,
        ) {
            val totalTokens: Long
                get() = if (harness == ProtocolConstants.HARNESS_CODEX) {
                    (inputTokens - cachedTokens).coerceAtLeast(0L) + cachedTokens + cacheWriteTokens + outputTokens
                } else {
                    inputTokens + cachedTokens + cacheWriteTokens + outputTokens + reasoningTokens
                }

            val cacheContextDenom: Long
                get() = if (harness == ProtocolConstants.HARNESS_CODEX) {
                    maxOf(inputTokens, cachedTokens) + cacheWriteTokens
                } else {
                    inputTokens + cachedTokens + cacheWriteTokens
                }
        }

        private fun demoUsageEntries(): List<DemoUsageEntry> = listOf(
            // Today (daysAgo = 0)
            DemoUsageEntry(
                daysAgo = 0,
                hostId = "host-devbox",
                projectId = "proj-skein",
                projectName = "skein",
                sessionId = "sess-ssh-pinning",
                sessionTitle = "SSH keepalive & Ed25519 pinning",
                harness = ProtocolConstants.HARNESS_OMP,
                model = "claude-sonnet-4-5",
                displayName = "Claude Sonnet 4.5",
                provider = "anthropic",
                brand = "anthropic",
                turns = 9L,
                inputTokens = 148_000L,
                outputTokens = 34_200L,
                reasoningTokens = 12_400L,
                cachedTokens = 312_000L,
                cacheWriteTokens = 28_000L,
                costUsd = 1.64,
                costSource = ProtocolConstants.USAGE_COST_SOURCE_REPORTED,
            ),
            DemoUsageEntry(
                daysAgo = 0,
                hostId = "host-devbox",
                projectId = "proj-skein",
                projectName = "skein",
                sessionId = "sess-ssh-pinning",
                sessionTitle = "SSH keepalive & Ed25519 pinning",
                harness = ProtocolConstants.HARNESS_CODEX,
                model = "gpt-5.3-codex",
                displayName = "GPT-5.3 Codex",
                provider = "openai",
                brand = "openai",
                turns = 6L,
                inputTokens = 290_000L,
                outputTokens = 41_500L,
                reasoningTokens = 18_000L,
                cachedTokens = 165_000L,
                cacheWriteTokens = 0L,
                costUsd = 0.92,
                costSource = ProtocolConstants.USAGE_COST_SOURCE_ESTIMATED,
            ),
            DemoUsageEntry(
                daysAgo = 0,
                hostId = "host-lab-gpu-01",
                projectId = "proj-trainer",
                projectName = "trainer",
                sessionId = "sess-eval-export",
                sessionTitle = "Export quantized checkpoint metrics",
                harness = ProtocolConstants.HARNESS_OPENCODE,
                model = "gpt-5-codex",
                displayName = "GPT-5 Codex",
                provider = "openai",
                brand = "openai",
                turns = 5L,
                inputTokens = 96_000L,
                outputTokens = 22_800L,
                reasoningTokens = 6_400L,
                cachedTokens = 144_000L,
                cacheWriteTokens = 11_000L,
                costUsd = 0.78,
                costSource = ProtocolConstants.USAGE_COST_SOURCE_REPORTED,
            ),
            // Within 7d (daysAgo = 1..6)
            DemoUsageEntry(
                daysAgo = 1,
                hostId = "host-lab-gpu-01",
                projectId = "proj-skein",
                projectName = "skein",
                sessionId = "sess-relay-bench",
                sessionTitle = "X25519 relay frame benchmark",
                harness = ProtocolConstants.HARNESS_AGY,
                model = "gemini-2.5-pro",
                displayName = "Gemini 2.5 Pro",
                provider = "google",
                brand = "google",
                turns = 8L,
                inputTokens = 182_000L,
                outputTokens = 38_400L,
                reasoningTokens = 15_200L,
                cachedTokens = 240_000L,
                cacheWriteTokens = 0L,
                costUsd = 0.84,
                costSource = ProtocolConstants.USAGE_COST_SOURCE_ESTIMATED,
            ),
            DemoUsageEntry(
                daysAgo = 2,
                hostId = "host-devbox",
                projectId = "proj-skein",
                projectName = "skein",
                sessionId = "sess-ssh-pinning",
                sessionTitle = "SSH keepalive & Ed25519 pinning",
                harness = ProtocolConstants.HARNESS_OMP,
                model = "claude-sonnet-4-5",
                displayName = "Claude Sonnet 4.5",
                provider = "anthropic",
                brand = "anthropic",
                turns = 11L,
                inputTokens = 210_000L,
                outputTokens = 48_600L,
                reasoningTokens = 16_800L,
                cachedTokens = 490_000L,
                cacheWriteTokens = 36_000L,
                costUsd = 2.38,
                costSource = ProtocolConstants.USAGE_COST_SOURCE_REPORTED,
            ),
            DemoUsageEntry(
                daysAgo = 3,
                hostId = "host-devbox",
                projectId = "proj-skein",
                projectName = "skein",
                sessionId = "sess-demo-droid-acp",
                sessionTitle = "Factory Droid autonomy & ACP parity",
                harness = ProtocolConstants.HARNESS_DROID,
                model = "claude-opus-4-6",
                displayName = "Claude Opus 4.6",
                provider = "anthropic",
                brand = "anthropic",
                turns = 6L,
                inputTokens = 124_000L,
                outputTokens = 26_400L,
                reasoningTokens = 9_200L,
                cachedTokens = 210_000L,
                cacheWriteTokens = 18_000L,
                costUsd = 1.42,
                costSource = ProtocolConstants.USAGE_COST_SOURCE_REPORTED,
            ),
            DemoUsageEntry(
                daysAgo = 4,
                hostId = "host-devbox",
                projectId = "proj-skein",
                projectName = "skein",
                sessionId = "sess-demo-design-parity",
                sessionTitle = "Design tokens & WCAG contrast gates",
                harness = ProtocolConstants.HARNESS_CODEX,
                model = "gpt-5.3-codex",
                displayName = "GPT-5.3 Codex",
                provider = "openai",
                brand = "openai",
                turns = 10L,
                inputTokens = 440_000L,
                outputTokens = 62_000L,
                reasoningTokens = 24_500L,
                cachedTokens = 260_000L,
                cacheWriteTokens = 0L,
                costUsd = 1.48,
                costSource = ProtocolConstants.USAGE_COST_SOURCE_ESTIMATED,
            ),
            DemoUsageEntry(
                daysAgo = 5,
                hostId = "host-lab-gpu-01",
                projectId = "proj-trainer",
                projectName = "trainer",
                sessionId = "sess-eval-export",
                sessionTitle = "Export quantized checkpoint metrics",
                harness = ProtocolConstants.HARNESS_OPENCODE,
                model = "gpt-5-codex",
                displayName = "GPT-5 Codex",
                provider = "openai",
                brand = "openai",
                turns = 7L,
                inputTokens = 132_000L,
                outputTokens = 29_500L,
                reasoningTokens = 9_100L,
                cachedTokens = 198_000L,
                cacheWriteTokens = 14_000L,
                costUsd = 1.06,
                costSource = ProtocolConstants.USAGE_COST_SOURCE_REPORTED,
            ),
            // Within 30d (daysAgo = 7..29)
            DemoUsageEntry(
                daysAgo = 9,
                hostId = "host-devbox",
                projectId = "proj-skein",
                projectName = "skein",
                sessionId = "sess-demo-relay-e2ee",
                sessionTitle = "E2EE ChaCha20-Poly1305 blind relay handshake",
                harness = ProtocolConstants.HARNESS_OMP,
                model = "claude-sonnet-4-5",
                displayName = "Claude Sonnet 4.5",
                provider = "anthropic",
                brand = "anthropic",
                turns = 14L,
                inputTokens = 264_000L,
                outputTokens = 58_000L,
                reasoningTokens = 21_000L,
                cachedTokens = 610_000L,
                cacheWriteTokens = 42_000L,
                costUsd = 3.12,
                costSource = ProtocolConstants.USAGE_COST_SOURCE_REPORTED,
            ),
            DemoUsageEntry(
                daysAgo = 14,
                hostId = "host-lab-gpu-01",
                projectId = "proj-skein",
                projectName = "skein",
                sessionId = "sess-relay-bench",
                sessionTitle = "X25519 relay frame benchmark",
                harness = ProtocolConstants.HARNESS_AGY,
                model = "gemini-2.5-pro",
                displayName = "Gemini 2.5 Pro",
                provider = "google",
                brand = "google",
                turns = 6L,
                inputTokens = 138_000L,
                outputTokens = 27_400L,
                reasoningTokens = 11_200L,
                cachedTokens = 172_000L,
                cacheWriteTokens = 0L,
                costUsd = 0.62,
                costSource = ProtocolConstants.USAGE_COST_SOURCE_ESTIMATED,
            ),
            DemoUsageEntry(
                daysAgo = 21,
                hostId = "host-devbox",
                projectId = "proj-skein",
                projectName = "skein",
                sessionId = "sess-demo-worktree-merge",
                sessionTitle = "Linear worktree squash & conflict guard",
                harness = ProtocolConstants.HARNESS_CODEX,
                model = "gpt-5.3-codex",
                displayName = "GPT-5.3 Codex",
                provider = "openai",
                brand = "openai",
                turns = 8L,
                inputTokens = 320_000L,
                outputTokens = 45_000L,
                reasoningTokens = 17_000L,
                cachedTokens = 190_000L,
                cacheWriteTokens = 0L,
                costUsd = 1.04,
                costSource = ProtocolConstants.USAGE_COST_SOURCE_ESTIMATED,
            ),
            // Beyond 30d (included in "all")
            DemoUsageEntry(
                daysAgo = 42,
                hostId = "host-lab-gpu-01",
                projectId = "proj-trainer",
                projectName = "trainer",
                sessionId = "sess-demo-fp8-calibration",
                sessionTitle = "FP8 calibration kernel sweep",
                harness = ProtocolConstants.HARNESS_OMP,
                model = "claude-sonnet-4-5",
                displayName = "Claude Sonnet 4.5",
                provider = "anthropic",
                brand = "anthropic",
                turns = 12L,
                inputTokens = 230_000L,
                outputTokens = 51_000L,
                reasoningTokens = 14_000L,
                cachedTokens = 480_000L,
                cacheWriteTokens = 30_000L,
                costUsd = 2.65,
                costSource = ProtocolConstants.USAGE_COST_SOURCE_REPORTED,
            ),
        )

        private data class DemoModelPricing(
            val inputPerMtok: Double,
            val outputPerMtok: Double,
            val cacheReadPerMtok: Double,
            val cacheWritePerMtok: Double,
        )

        private fun demoModelPricing(model: String): DemoModelPricing = when (model.trim().lowercase()) {
            "claude-sonnet-4-5" -> DemoModelPricing(
                inputPerMtok = 3.0,
                outputPerMtok = 15.0,
                cacheReadPerMtok = 0.30,
                cacheWritePerMtok = 3.75,
            )
            "claude-opus-4-6" -> DemoModelPricing(
                inputPerMtok = 5.0,
                outputPerMtok = 25.0,
                cacheReadPerMtok = 0.50,
                cacheWritePerMtok = 6.25,
            )
            "gpt-5.3-codex" -> DemoModelPricing(
                inputPerMtok = 1.75,
                outputPerMtok = 14.0,
                cacheReadPerMtok = 0.175,
                cacheWritePerMtok = 1.75,
            )
            "gpt-5-codex" -> DemoModelPricing(
                inputPerMtok = 1.25,
                outputPerMtok = 10.0,
                cacheReadPerMtok = 0.125,
                cacheWritePerMtok = 1.25,
            )
            "gemini-2.5-pro" -> DemoModelPricing(
                inputPerMtok = 1.25,
                outputPerMtok = 10.0,
                cacheReadPerMtok = 0.31,
                cacheWritePerMtok = 1.25,
            )
            else -> DemoModelPricing(
                inputPerMtok = 2.0,
                outputPerMtok = 10.0,
                cacheReadPerMtok = 0.20,
                cacheWritePerMtok = 2.0,
            )
        }

        private fun combineCostSources(a: String, b: String): String {
            val na = a.trim().lowercase()
            val nb = b.trim().lowercase()
            if (na.isEmpty()) return nb
            if (nb.isEmpty()) return na
            if (na == nb) return na
            if (na == ProtocolConstants.USAGE_COST_SOURCE_UNKNOWN) return nb
            if (nb == ProtocolConstants.USAGE_COST_SOURCE_UNKNOWN) return na
            return ProtocolConstants.USAGE_COST_SOURCE_MIXED
        }

        private fun computeShare(part: Double, total: Double): Double {
            if (part <= 0.0 || total <= 0.0) return 0.0
            return (part / total).coerceAtMost(1.0)
        }

        private fun buildDemoUsageSummary(
            hostId: String,
            params: UsageSummaryParams,
        ): UsageSummaryResult {
            val nowMs = currentEpochMillis()
            val tzOffsetMs = params.tzOffsetMinutes.toLong() * 60_000L
            val dayMs = 86_400_000L
            val normalizedRange = when (params.range.trim().lowercase()) {
                ProtocolConstants.USAGE_RANGE_TODAY -> ProtocolConstants.USAGE_RANGE_TODAY
                ProtocolConstants.USAGE_RANGE_7D -> ProtocolConstants.USAGE_RANGE_7D
                ProtocolConstants.USAGE_RANGE_ALL -> ProtocolConstants.USAGE_RANGE_ALL
                else -> ProtocolConstants.USAGE_RANGE_30D
            }
            val maxDaysAgo = when (normalizedRange) {
                ProtocolConstants.USAGE_RANGE_TODAY -> 0
                ProtocolConstants.USAGE_RANGE_7D -> 6
                ProtocolConstants.USAGE_RANGE_30D -> 29
                else -> Int.MAX_VALUE
            }
            val hostFilter = hostId.trim()
            val harnessFilter = params.harness.trim().lowercase()
            val projectFilter = params.projectId.trim()

            val filtered = demoUsageEntries().filter { entry ->
                entry.daysAgo <= maxDaysAgo &&
                    (hostFilter.isEmpty() || entry.hostId == hostFilter) &&
                    (harnessFilter.isEmpty() || entry.harness.equals(harnessFilter, ignoreCase = true)) &&
                    (projectFilter.isEmpty() || entry.projectId == projectFilter)
            }

            val toIso = IsoTimeParser.formatEpochMillis(nowMs)
            val fromIso = when (normalizedRange) {
                ProtocolConstants.USAGE_RANGE_TODAY -> IsoTimeParser.formatEpochMillis(nowMs - dayMs)
                ProtocolConstants.USAGE_RANGE_7D -> IsoTimeParser.formatEpochMillis(nowMs - 7L * dayMs)
                ProtocolConstants.USAGE_RANGE_30D -> IsoTimeParser.formatEpochMillis(nowMs - 30L * dayMs)
                else -> null
            }

            if (filtered.isEmpty()) {
                return UsageSummaryResult(
                    hostId = hostFilter,
                    range = normalizedRange,
                    from = fromIso,
                    to = toIso,
                    totals = UsageTotals(),
                    byModel = emptyList(),
                    byHarness = emptyList(),
                    byProject = emptyList(),
                    daily = emptyList(),
                    recentSessions = emptyList(),
                    pricingSource = ProtocolConstants.USAGE_PRICING_SOURCE_ONLINE,
                    pricingSyncedAt = toIso,
                    generatedAt = toIso,
                )
            }

            var totalTurns = 0L
            var totalInput = 0L
            var totalOutput = 0L
            var totalReasoning = 0L
            var totalCached = 0L
            var totalCacheWrite = 0L
            var totalTokens = 0L
            var totalCost = 0.0
            var reportedCost = 0.0
            var estimatedCost = 0.0
            var unpricedTurns = 0L
            var totalCacheDenom = 0L
            val allSessionIds = LinkedHashSet<String>()

            filtered.forEach { e ->
                allSessionIds += e.sessionId
                totalTurns += e.turns
                totalInput += e.inputTokens
                totalOutput += e.outputTokens
                totalReasoning += e.reasoningTokens
                totalCached += e.cachedTokens
                totalCacheWrite += e.cacheWriteTokens
                totalTokens += e.totalTokens
                totalCost += e.costUsd
                when (e.costSource) {
                    ProtocolConstants.USAGE_COST_SOURCE_REPORTED -> reportedCost += e.costUsd
                    ProtocolConstants.USAGE_COST_SOURCE_ESTIMATED -> estimatedCost += e.costUsd
                }
                unpricedTurns += e.unpricedTurns
                totalCacheDenom += e.cacheContextDenom
            }

            val totals = UsageTotals(
                turns = totalTurns,
                sessions = allSessionIds.size.toLong(),
                inputTokens = totalInput,
                outputTokens = totalOutput,
                reasoningTokens = totalReasoning,
                cachedTokens = totalCached,
                cacheWriteTokens = totalCacheWrite,
                totalTokens = totalTokens,
                costUsd = totalCost,
                reportedCostUsd = reportedCost,
                estimatedCostUsd = estimatedCost,
                unpricedTurns = unpricedTurns,
                cacheHitRate = computeShare(totalCached.toDouble(), totalCacheDenom.toDouble()),
            )

            val byModel = filtered
                .groupBy { it.model to it.harness }
                .values
                .map { group ->
                    val first = group.first()
                    val mTokens = group.sumOf { it.totalTokens }
                    val mCost = group.sumOf { it.costUsd }
                    val minDaysAgo = group.minOf { it.daysAgo }
                    val rates = demoModelPricing(first.model)
                    UsageModelBreakdown(
                        model = first.model,
                        displayName = first.displayName,
                        provider = first.provider,
                        brand = first.brand,
                        harness = first.harness,
                        turns = group.sumOf { it.turns },
                        sessions = group.map { it.sessionId }.distinct().size.toLong(),
                        inputTokens = group.sumOf { it.inputTokens },
                        outputTokens = group.sumOf { it.outputTokens },
                        reasoningTokens = group.sumOf { it.reasoningTokens },
                        cachedTokens = group.sumOf { it.cachedTokens },
                        cacheWriteTokens = group.sumOf { it.cacheWriteTokens },
                        totalTokens = mTokens,
                        costUsd = mCost,
                        costSource = group.fold("") { acc, item -> combineCostSources(acc, item.costSource) },
                        inputPricePerMtok = rates.inputPerMtok,
                        outputPricePerMtok = rates.outputPerMtok,
                        cacheReadPricePerMtok = rates.cacheReadPerMtok,
                        cacheWritePricePerMtok = rates.cacheWritePerMtok,
                        pricingSource = ProtocolConstants.USAGE_PRICING_SOURCE_ONLINE,
                        tokenShare = computeShare(mTokens.toDouble(), totalTokens.toDouble()),
                        costShare = computeShare(mCost, totalCost),
                        lastUsedAt = IsoTimeParser.formatEpochMillis(nowMs - minDaysAgo.toLong() * dayMs),
                    )
                }
                .sortedWith(
                    compareByDescending<UsageModelBreakdown> { it.costUsd }
                        .thenByDescending { it.totalTokens }
                        .thenByDescending { it.turns }
                        .thenBy { it.model }
                        .thenBy { it.harness },
                )

            val byHarness = filtered
                .groupBy { it.harness }
                .values
                .map { group ->
                    val harness = group.first().harness
                    val hTokens = group.sumOf { it.totalTokens }
                    val hCost = group.sumOf { it.costUsd }
                    UsageHarnessBreakdown(
                        harness = harness,
                        brand = harness,
                        turns = group.sumOf { it.turns },
                        sessions = group.map { it.sessionId }.distinct().size.toLong(),
                        totalTokens = hTokens,
                        costUsd = hCost,
                        tokenShare = computeShare(hTokens.toDouble(), totalTokens.toDouble()),
                        costShare = computeShare(hCost, totalCost),
                    )
                }
                .sortedWith(
                    compareByDescending<UsageHarnessBreakdown> { it.costUsd }
                        .thenByDescending { it.totalTokens }
                        .thenBy { it.harness },
                )

            val byProject = filtered
                .groupBy { it.projectId }
                .values
                .map { group ->
                    val first = group.first()
                    val pTokens = group.sumOf { it.totalTokens }
                    UsageProjectBreakdown(
                        projectId = first.projectId,
                        projectName = first.projectName,
                        turns = group.sumOf { it.turns },
                        sessions = group.map { it.sessionId }.distinct().size.toLong(),
                        totalTokens = pTokens,
                        costUsd = group.sumOf { it.costUsd },
                        tokenShare = computeShare(pTokens.toDouble(), totalTokens.toDouble()),
                    )
                }
                .sortedWith(
                    compareByDescending<UsageProjectBreakdown> { it.costUsd }
                        .thenByDescending { it.totalTokens }
                        .thenBy { it.projectName },
                )

            val dailyByDate = LinkedHashMap<String, UsageDailyPoint>()
            val bucketSpanDays = when (normalizedRange) {
                ProtocolConstants.USAGE_RANGE_TODAY -> 1
                ProtocolConstants.USAGE_RANGE_7D -> 7
                ProtocolConstants.USAGE_RANGE_30D -> 14
                else -> 14
            }
            for (d in (bucketSpanDays - 1) downTo 0) {
                val dateKey = IsoTimeParser.formatEpochMillis(nowMs + tzOffsetMs - d.toLong() * dayMs).substring(0, 10)
                dailyByDate[dateKey] = UsageDailyPoint(date = dateKey)
            }
            filtered.forEach { e ->
                val dateKey = IsoTimeParser.formatEpochMillis(nowMs + tzOffsetMs - e.daysAgo.toLong() * dayMs).substring(0, 10)
                val prev = dailyByDate[dateKey] ?: UsageDailyPoint(date = dateKey)
                dailyByDate[dateKey] = prev.copy(
                    turns = prev.turns + e.turns,
                    inputTokens = prev.inputTokens + e.inputTokens,
                    outputTokens = prev.outputTokens + e.outputTokens,
                    cachedTokens = prev.cachedTokens + e.cachedTokens,
                    totalTokens = prev.totalTokens + e.totalTokens,
                    costUsd = prev.costUsd + e.costUsd,
                )
            }
            val daily = dailyByDate.values.sortedBy { it.date }

            val recentSessions = filtered
                .groupBy { it.sessionId }
                .values
                .map { group ->
                    val newest = group.minBy { it.daysAgo }
                    UsageRecentSession(
                        sessionId = newest.sessionId,
                        hostId = newest.hostId,
                        title = newest.sessionTitle,
                        projectId = newest.projectId,
                        projectName = newest.projectName,
                        harness = newest.harness,
                        model = newest.model,
                        brand = newest.brand,
                        turns = group.sumOf { it.turns },
                        totalTokens = group.sumOf { it.totalTokens },
                        costUsd = group.sumOf { it.costUsd },
                        costSource = group.fold("") { acc, item -> combineCostSources(acc, item.costSource) },
                        lastUsedAt = IsoTimeParser.formatEpochMillis(nowMs - newest.daysAgo.toLong() * dayMs),
                    )
                }
                .sortedWith(
                    compareByDescending<UsageRecentSession> { it.lastUsedAt }
                        .thenByDescending { it.costUsd }
                        .thenByDescending { it.totalTokens }
                        .thenBy { it.sessionId },
                )

            return UsageSummaryResult(
                hostId = hostFilter,
                range = normalizedRange,
                from = fromIso,
                to = toIso,
                totals = totals,
                byModel = byModel,
                byHarness = byHarness,
                byProject = byProject,
                daily = daily,
                recentSessions = recentSessions,
                pricingSource = ProtocolConstants.USAGE_PRICING_SOURCE_ONLINE,
                pricingSyncedAt = toIso,
                generatedAt = toIso,
            )
        }

        private fun buildDemoHostQuotas(
            hostId: String,
            hostName: String,
            nowMs: Long = currentEpochMillis(),
        ): UsageQuotasResult {
            val hourMs = 3_600_000L
            val minMs = 60_000L
            val dayMs = 86_400_000L
            val fetchedIso = IsoTimeParser.formatEpochMillis(nowMs)
            val resolvedName = hostName.ifBlank { hostId }
            val entries = when (hostId) {
                "host-devbox" -> listOf(
                    UsageQuotaEntry(
                        id = "$hostId:codex",
                        hostId = hostId,
                        hostName = resolvedName,
                        harness = ProtocolConstants.HARNESS_CODEX,
                        provider = "openai",
                        displayName = "Codex",
                        brand = "codex",
                        accountLabel = "d***@example.com",
                        plan = "Plus",
                        status = ProtocolConstants.QUOTA_STATUS_READY,
                        source = ProtocolConstants.QUOTA_SOURCE_CODEX_RPC,
                        windows = listOf(
                            UsageQuotaWindow(
                                id = "5h",
                                label = "5h",
                                windowKind = ProtocolConstants.QUOTA_WINDOW_KIND_5H,
                                durationMinutes = 300L,
                                usedPercent = 36.0,
                                remainingPercent = 64.0,
                                hasPercent = true,
                                resetsAt = IsoTimeParser.formatEpochMillis(nowMs + 2L * hourMs + 18L * minMs),
                                status = ProtocolConstants.QUOTA_WINDOW_OK,
                            ),
                            UsageQuotaWindow(
                                id = "weekly",
                                label = "Weekly",
                                windowKind = ProtocolConstants.QUOTA_WINDOW_KIND_WEEKLY,
                                durationMinutes = 10_080L,
                                usedPercent = 72.0,
                                remainingPercent = 28.0,
                                hasPercent = true,
                                resetsAt = IsoTimeParser.formatEpochMillis(nowMs + 3L * dayMs + 17L * hourMs),
                                status = ProtocolConstants.QUOTA_WINDOW_OK,
                            ),
                        ),
                        creditsBalance = "$18.40",
                        fetchedAt = fetchedIso,
                    ),
                    UsageQuotaEntry(
                        id = "$hostId:agy",
                        hostId = hostId,
                        hostName = resolvedName,
                        harness = ProtocolConstants.HARNESS_AGY,
                        provider = "google",
                        displayName = "Antigravity",
                        brand = "antigravity",
                        accountLabel = "d***@gmail.com",
                        plan = "Pro",
                        status = ProtocolConstants.QUOTA_STATUS_READY,
                        source = ProtocolConstants.QUOTA_SOURCE_AGY_CLI,
                        windows = listOf(
                            UsageQuotaWindow(
                                id = "agy-gemini-pro",
                                group = "Gemini 3 Pro",
                                groupDescription = "Shared reasoning pool",
                                label = "5h",
                                windowKind = ProtocolConstants.QUOTA_WINDOW_KIND_5H,
                                durationMinutes = 300L,
                                usedPercent = 22.0,
                                remainingPercent = 78.0,
                                hasPercent = true,
                                resetsAt = IsoTimeParser.formatEpochMillis(nowMs + 3L * hourMs + 45L * minMs),
                                status = ProtocolConstants.QUOTA_WINDOW_OK,
                            ),
                            UsageQuotaWindow(
                                id = "agy-claude-oss",
                                group = "Claude / OSS",
                                label = "5h",
                                windowKind = ProtocolConstants.QUOTA_WINDOW_KIND_5H,
                                durationMinutes = 300L,
                                usedPercent = 85.0,
                                remainingPercent = 15.0,
                                hasPercent = true,
                                resetsAt = IsoTimeParser.formatEpochMillis(nowMs + 1L * hourMs + 12L * minMs),
                                status = ProtocolConstants.QUOTA_WINDOW_WARNING,
                            ),
                        ),
                        resetCreditsAvailable = 2L,
                        fetchedAt = fetchedIso,
                    ),
                    UsageQuotaEntry(
                        id = "$hostId:omp:anthropic",
                        hostId = hostId,
                        hostName = resolvedName,
                        harness = ProtocolConstants.HARNESS_OMP,
                        provider = "anthropic",
                        displayName = "Anthropic (OMP)",
                        brand = "anthropic",
                        accountLabel = "d***@example.com",
                        plan = "Max",
                        status = ProtocolConstants.QUOTA_STATUS_READY,
                        source = ProtocolConstants.QUOTA_SOURCE_OMP_CLI,
                        windows = listOf(
                            UsageQuotaWindow(
                                id = "5h",
                                label = "5h",
                                windowKind = ProtocolConstants.QUOTA_WINDOW_KIND_5H,
                                durationMinutes = 300L,
                                usedPercent = 18.0,
                                remainingPercent = 82.0,
                                hasPercent = true,
                                resetsAt = IsoTimeParser.formatEpochMillis(nowMs + 4L * hourMs + 5L * minMs),
                                status = ProtocolConstants.QUOTA_WINDOW_OK,
                            ),
                            UsageQuotaWindow(
                                id = "weekly",
                                label = "7d",
                                windowKind = ProtocolConstants.QUOTA_WINDOW_KIND_WEEKLY,
                                durationMinutes = 10_080L,
                                usedPercent = 41.0,
                                remainingPercent = 59.0,
                                hasPercent = true,
                                resetsAt = IsoTimeParser.formatEpochMillis(nowMs + 4L * dayMs + 9L * hourMs),
                                status = ProtocolConstants.QUOTA_WINDOW_OK,
                            ),
                        ),
                        fetchedAt = fetchedIso,
                    ),
                    UsageQuotaEntry(
                        id = "$hostId:droid",
                        hostId = hostId,
                        hostName = resolvedName,
                        harness = ProtocolConstants.HARNESS_DROID,
                        provider = "factory",
                        displayName = "Droid",
                        brand = "droid",
                        accountLabel = "d***@factory.local",
                        status = ProtocolConstants.QUOTA_STATUS_READY,
                        source = ProtocolConstants.QUOTA_SOURCE_DROID_LIMITS,
                        windows = listOf(
                            UsageQuotaWindow(
                                id = "standard-5h",
                                group = "Standard",
                                label = "5h",
                                windowKind = ProtocolConstants.QUOTA_WINDOW_KIND_5H,
                                durationMinutes = 300L,
                                usedPercent = 8.0,
                                remainingPercent = 92.0,
                                hasPercent = true,
                                resetsAt = IsoTimeParser.formatEpochMillis(nowMs + 3L * hourMs + 25L * minMs),
                                status = ProtocolConstants.QUOTA_WINDOW_OK,
                            ),
                            UsageQuotaWindow(
                                id = "standard-weekly",
                                group = "Standard",
                                label = "Weekly",
                                windowKind = ProtocolConstants.QUOTA_WINDOW_KIND_WEEKLY,
                                durationMinutes = 10_080L,
                                usedPercent = 16.0,
                                remainingPercent = 84.0,
                                hasPercent = true,
                                resetsAt = IsoTimeParser.formatEpochMillis(nowMs + 4L * dayMs + 8L * hourMs),
                                status = ProtocolConstants.QUOTA_WINDOW_OK,
                            ),
                            UsageQuotaWindow(
                                id = "standard-monthly",
                                group = "Standard",
                                label = "Monthly",
                                windowKind = ProtocolConstants.QUOTA_WINDOW_KIND_MONTHLY,
                                durationMinutes = 43_200L,
                                usedPercent = 5.0,
                                remainingPercent = 95.0,
                                hasPercent = true,
                                resetsAt = IsoTimeParser.formatEpochMillis(nowMs + 18L * dayMs + 4L * hourMs),
                                status = ProtocolConstants.QUOTA_WINDOW_OK,
                            ),
                            UsageQuotaWindow(
                                id = "droid-core-5h",
                                group = "Droid Core",
                                label = "5h",
                                windowKind = ProtocolConstants.QUOTA_WINDOW_KIND_5H,
                                durationMinutes = 300L,
                                usedPercent = 0.0,
                                remainingPercent = 100.0,
                                hasPercent = true,
                                resetsAt = IsoTimeParser.formatEpochMillis(nowMs + 5L * hourMs),
                                status = ProtocolConstants.QUOTA_WINDOW_OK,
                            ),
                            UsageQuotaWindow(
                                id = "droid-core-weekly",
                                group = "Droid Core",
                                label = "Weekly",
                                windowKind = ProtocolConstants.QUOTA_WINDOW_KIND_WEEKLY,
                                durationMinutes = 10_080L,
                                usedPercent = 2.0,
                                remainingPercent = 98.0,
                                hasPercent = true,
                                resetsAt = IsoTimeParser.formatEpochMillis(nowMs + 6L * dayMs + 14L * hourMs),
                                status = ProtocolConstants.QUOTA_WINDOW_OK,
                            ),
                        ),
                        fetchedAt = fetchedIso,
                    ),
                    UsageQuotaEntry(
                        id = "$hostId:opencode",
                        hostId = hostId,
                        hostName = resolvedName,
                        harness = ProtocolConstants.HARNESS_OPENCODE,
                        displayName = "OpenCode",
                        brand = "opencode",
                        status = ProtocolConstants.QUOTA_STATUS_UNSUPPORTED,
                        source = ProtocolConstants.QUOTA_SOURCE_NONE,
                        windows = emptyList(),
                        fetchedAt = fetchedIso,
                    ),
                )
                "host-lab-gpu-01" -> listOf(
                    UsageQuotaEntry(
                        id = "$hostId:codex",
                        hostId = hostId,
                        hostName = resolvedName,
                        harness = ProtocolConstants.HARNESS_CODEX,
                        provider = "openai",
                        displayName = "Codex",
                        brand = "codex",
                        accountLabel = "l***@example.net",
                        plan = "Team",
                        status = ProtocolConstants.QUOTA_STATUS_READY,
                        source = ProtocolConstants.QUOTA_SOURCE_CODEX_LIVE,
                        windows = listOf(
                            UsageQuotaWindow(
                                id = "5h",
                                label = "5h",
                                windowKind = ProtocolConstants.QUOTA_WINDOW_KIND_5H,
                                durationMinutes = 300L,
                                usedPercent = 54.0,
                                remainingPercent = 46.0,
                                hasPercent = true,
                                resetsAt = IsoTimeParser.formatEpochMillis(nowMs + 1L * hourMs + 32L * minMs),
                                status = ProtocolConstants.QUOTA_WINDOW_OK,
                            ),
                            UsageQuotaWindow(
                                id = "weekly",
                                label = "Weekly",
                                windowKind = ProtocolConstants.QUOTA_WINDOW_KIND_WEEKLY,
                                durationMinutes = 10_080L,
                                usedPercent = 88.0,
                                remainingPercent = 12.0,
                                hasPercent = true,
                                resetsAt = IsoTimeParser.formatEpochMillis(nowMs + 2L * dayMs + 6L * hourMs),
                                status = ProtocolConstants.QUOTA_WINDOW_WARNING,
                            ),
                        ),
                        fetchedAt = fetchedIso,
                    ),
                    UsageQuotaEntry(
                        id = "$hostId:opencode",
                        hostId = hostId,
                        hostName = resolvedName,
                        harness = ProtocolConstants.HARNESS_OPENCODE,
                        displayName = "OpenCode",
                        brand = "opencode",
                        status = ProtocolConstants.QUOTA_STATUS_UNSUPPORTED,
                        source = ProtocolConstants.QUOTA_SOURCE_NONE,
                        windows = emptyList(),
                        fetchedAt = fetchedIso,
                    ),
                )
                else -> emptyList()
            }
            return UsageQuotasResult(
                hostId = hostId,
                entries = entries,
                refreshing = false,
                generatedAt = fetchedIso,
            )
        }

        private fun buildDemoUsageQuotas(
            hostId: String,
            params: UsageQuotasParams,
        ): UsageQuotasResult {
            val nowMs = currentEpochMillis()
            val generatedIso = IsoTimeParser.formatEpochMillis(nowMs)
            val hostFilter = hostId.trim()
            val harnessFilter = params.harness.trim().lowercase()
            val perHost = buildList {
                if (hostFilter.isEmpty() || hostFilter == "host-devbox") {
                    add(buildDemoHostQuotas("host-devbox", "devbox", nowMs))
                }
                if (hostFilter.isEmpty() || hostFilter == "host-lab-gpu-01") {
                    add(buildDemoHostQuotas("host-lab-gpu-01", "lab-gpu-01", nowMs))
                }
            }
            val merged = mergeUsageQuotas(perHost, generatedAt = generatedIso)
            val filteredEntries = if (harnessFilter.isEmpty()) {
                merged.entries
            } else {
                merged.entries.filter { it.harness.equals(harnessFilter, ignoreCase = true) }
            }
            return merged.copy(
                hostId = hostFilter,
                entries = filteredEntries,
                generatedAt = generatedIso,
            )
        }

        private fun defaultDemoHarnesses(): List<HarnessInfo> {
            val stdEfforts = listOf("low", "medium", "high", "max")
            return listOf(
                HarnessInfo(
                    kind = ProtocolConstants.HARNESS_CODEX,
                    displayName = "Codex",
                    available = true,
                    version = "0.24.0",
                    capabilities = Capabilities(
                        canSteer = true,
                        canResume = true,
                        supportsThinking = true,
                        supportsApprovals = true,
                        supportsModelSwitch = true,
                        supportsCancel = true,
                    ),
                    models = listOf(
                        ModelInfo("gpt-5-codex", "GPT-5 Codex", "high", default = true, provider = "openai", efforts = stdEfforts, contextWindow = 400_000L),
                        ModelInfo("gpt-5.3-codex", "GPT-5.3 Codex", "high", default = false, provider = "openai", efforts = stdEfforts, contextWindow = 400_000L),
                        ModelInfo("o4-mini", "o4-mini", "medium", default = false, provider = "openai", efforts = stdEfforts, contextWindow = 200_000L),
                    ),
                    catalogStatus = "ready",
                ),
                HarnessInfo(
                    kind = ProtocolConstants.HARNESS_OMP,
                    displayName = "Oh-My-Pi",
                    available = true,
                    version = "19.2.0",
                    capabilities = Capabilities(
                        canSteer = true,
                        canResume = true,
                        supportsThinking = true,
                        supportsApprovals = true,
                        supportsModelSwitch = true,
                        supportsCancel = true,
                    ),
                    models = listOf(
                        ModelInfo("claude-sonnet-4", "Claude Sonnet 4", "high", default = true, provider = "anthropic", efforts = stdEfforts, contextWindow = 200_000L),
                        ModelInfo("claude-opus-4-6", "Claude Opus 4.6", "max", default = false, provider = "anthropic", efforts = stdEfforts, contextWindow = 200_000L),
                        ModelInfo("claude-opus-4", "Claude Opus 4", "max", default = false, provider = "anthropic", efforts = stdEfforts, contextWindow = 200_000L),
                    ),
                    catalogStatus = "ready",
                ),
                HarnessInfo(
                    kind = ProtocolConstants.HARNESS_OPENCODE,
                    displayName = "OpenCode",
                    available = true,
                    version = "0.3.12",
                    capabilities = Capabilities(
                        canSteer = false,
                        canResume = true,
                        supportsThinking = true,
                        supportsApprovals = true,
                        supportsModelSwitch = true,
                        supportsCancel = true,
                    ),
                    models = listOf(
                        ModelInfo("gpt-5-codex", "GPT-5 Codex", "medium", default = true, provider = "openai", efforts = stdEfforts, contextWindow = 400_000L),
                        ModelInfo("claude-sonnet-4", "Claude Sonnet 4", "high", default = false, provider = "anthropic", efforts = stdEfforts, contextWindow = 200_000L),
                    ),
                    catalogStatus = "ready",
                ),
                HarnessInfo(
                    kind = ProtocolConstants.HARNESS_AGY,
                    displayName = "Antigravity",
                    available = true,
                    version = "2.1.0",
                    capabilities = Capabilities(
                        canSteer = true,
                        canResume = true,
                        supportsThinking = true,
                        supportsApprovals = true,
                        supportsModelSwitch = true,
                        supportsCancel = true,
                    ),
                    models = listOf(
                        ModelInfo("gemini-2.5-pro", "Gemini 2.5 Pro", "high", default = true, provider = "google", efforts = stdEfforts, contextWindow = 1_048_576L),
                        ModelInfo("gemini-4-neon", "Gemini 4 Neon", "high", default = false, provider = "google", efforts = stdEfforts, contextWindow = 1_000_000L),
                        ModelInfo("gemini-2.5-flash", "Gemini 2.5 Flash", "low", default = false, provider = "google", efforts = stdEfforts, contextWindow = 1_048_576L),
                    ),
                    catalogStatus = "ready",
                ),
                HarnessInfo(
                    kind = ProtocolConstants.HARNESS_DROID,
                    displayName = "Droid",
                    available = true,
                    version = "1.17.2",
                    capabilities = Capabilities(
                        canSteer = true,
                        canResume = true,
                        supportsThinking = true,
                        supportsApprovals = true,
                        supportsModelSwitch = true,
                        supportsCancel = true,
                    ),
                    models = listOf(
                        ModelInfo("claude-opus-5-5", "Opus 5.5", "high", default = true, provider = "anthropic", efforts = stdEfforts, contextWindow = 1_000_000L),
                        ModelInfo("auto", "Auto Model", "medium", default = false, provider = "factory", efforts = stdEfforts, contextWindow = 200_000L),
                    ),
                    catalogStatus = "ready",
                ),
            )
        }

        private fun defaultDemoHarnessUpgrades(): List<HarnessUpgradeState> = listOf(
            HarnessUpgradeState(
                kind = ProtocolConstants.HARNESS_OPENCODE,
                phase = ProtocolConstants.HARNESS_UPGRADE_PHASE_IDLE,
                checkStatus = ProtocolConstants.HARNESS_CHECK_UPDATE_AVAILABLE,
                supportsCheck = true,
                supportsUpgrade = true,
                method = "builtin",
                commandPreview = "opencode upgrade",
                currentVersion = "0.3.12",
                latestVersion = "0.3.15",
                activeSessions = 1,
                checkedAt = "2026-12-03T03:40:00Z",
                updatedAt = "2026-12-03T03:40:00Z",
            ),
            HarnessUpgradeState(
                kind = ProtocolConstants.HARNESS_AGY,
                phase = ProtocolConstants.HARNESS_UPGRADE_PHASE_UNSUPPORTED,
                checkStatus = ProtocolConstants.HARNESS_CHECK_UNSUPPORTED,
                supportsCheck = false,
                supportsUpgrade = false,
                method = "external",
                currentVersion = "2.1.0",
                updatedAt = "2026-12-03T03:40:00Z",
            ),
            HarnessUpgradeState(
                kind = ProtocolConstants.HARNESS_DROID,
                phase = ProtocolConstants.HARNESS_UPGRADE_PHASE_IDLE,
                checkStatus = ProtocolConstants.HARNESS_CHECK_UP_TO_DATE,
                supportsCheck = true,
                supportsUpgrade = true,
                method = "npm",
                commandPreview = "npm install -g @factory/cli@latest",
                currentVersion = "1.17.2",
                latestVersion = "1.17.2",
                checkedAt = "2026-12-03T03:40:00Z",
                updatedAt = "2026-12-03T03:40:00Z",
            ),
            HarnessUpgradeState(
                kind = ProtocolConstants.HARNESS_CODEX,
                phase = ProtocolConstants.HARNESS_UPGRADE_PHASE_IDLE,
                checkStatus = ProtocolConstants.HARNESS_CHECK_UPDATE_AVAILABLE,
                supportsCheck = true,
                supportsUpgrade = true,
                method = "npm",
                commandPreview = "npm install -g @openai/codex@latest",
                currentVersion = "0.24.0",
                latestVersion = "0.25.0",
                checkedAt = "2026-12-03T03:40:00Z",
                updatedAt = "2026-12-03T03:40:00Z",
            ),
            HarnessUpgradeState(
                kind = ProtocolConstants.HARNESS_OMP,
                phase = ProtocolConstants.HARNESS_UPGRADE_PHASE_IDLE,
                checkStatus = ProtocolConstants.HARNESS_CHECK_UP_TO_DATE,
                supportsCheck = true,
                supportsUpgrade = true,
                method = "bun",
                commandPreview = "bun install -g @oh-my-pi/pi-coding-agent@latest",
                currentVersion = "19.2.0",
                latestVersion = "19.2.0",
                checkedAt = "2026-12-03T03:40:00Z",
                updatedAt = "2026-12-03T03:40:00Z",
            ),
        )

        private fun defaultDemoCommands(): List<SlashCommand> = listOf(
            SlashCommand("plan", "Draft a structured plan before editing files", "[goal]", "builtin"),
            SlashCommand("review", "Review changed hunks and flag risk boundaries", "[path]", "skill"),
            SlashCommand("test", "Run Go and Mobile unit test suites", "[pkg]", "agent"),
            SlashCommand("compact", "Summarize older turns to conserve context budget", "", "builtin"),
            SlashCommand("diff", "Inspect staged and unstaged worktree patches", "", "agent"),
        )

        private fun defaultDemoRoleConfigs(): Map<String, ModelRoleConfig> = linkedMapOf(
            ProtocolConstants.ROLE_BUILTIN_DEFAULT to ModelRoleConfig(
                harness = ProtocolConstants.HARNESS_OMP,
                model = "claude-sonnet-4",
                effort = "high",
                whenHint = "Primary coding and architecture sessions",
                ephemeral = false,
                fallback = listOf(
                    ModelRoleTarget(
                        harness = ProtocolConstants.HARNESS_CODEX,
                        model = "gpt-5.3-codex",
                        effort = "high",
                    ),
                ),
            ),
            ProtocolConstants.ROLE_BUILTIN_TASK to ModelRoleConfig(
                harness = ProtocolConstants.HARNESS_AGY,
                model = "gemini-2.5-flash",
                effort = "low",
                whenHint = "Delegated routine code edits, tests, searches, and summaries",
                ephemeral = true,
            ),
            ProtocolConstants.ROLE_BUILTIN_REVIEW to ModelRoleConfig(
                harness = ProtocolConstants.HARNESS_CODEX,
                model = "gpt-5.3-codex",
                effort = "high",
                accessMode = ProtocolConstants.ACCESS_PLAN,
                whenHint = "Read-only security and patch verification",
                ephemeral = true,
            ),
            ProtocolConstants.ROLE_BUILTIN_PLAN to ModelRoleConfig(
                harness = ProtocolConstants.HARNESS_OMP,
                model = "claude-opus-4-6",
                effort = "high",
                accessMode = ProtocolConstants.ACCESS_PLAN,
                whenHint = "Multi-wave architecture design before edits",
                ephemeral = false,
            ),
            "security" to ModelRoleConfig(
                harness = ProtocolConstants.HARNESS_CODEX,
                model = "gpt-5.3-codex",
                effort = "xhigh",
                accessMode = ProtocolConstants.ACCESS_PLAN,
                whenHint = "Audit cryptographic pinning, auth boundaries, and secret leaks",
                ephemeral = true,
            ),
        )

        private fun initialDemoState(): ClientBridgeState {
            val labHost = HostInfo(
                id = "host-lab-gpu-01",
                name = "lab-gpu-01",
                mode = ProtocolConstants.TRANSPORT_WSS,
                address = "wss://100.84.12.9:49280/ws",
                relayUrl = "https://relay.example.net",
                relayRouteId = "rt_9f82b1c4d5e6a708192a3b4c",
                certFingerprintSha256 = "sha256:8f434346648f6b96df89dda901c5176b10a6d83961dd3c1ac88b59b2dc327aa4",
                hostPublicKeyX25519 = "MC4CAQAwBQYDK2VuBCIEIJ8v4s1n7qZ0x2k9m3p5r7t9v1x3z5a7",
                connected = true,
                daemonVersion = "0.1.0",
                zeroTelemetry = true,
            )
            val devboxHost = HostInfo(
                id = "host-devbox",
                name = "devbox",
                mode = ProtocolConstants.TRANSPORT_RELAY,
                address = "https://relay.example.net",
                relayUrl = "https://relay.example.net",
                relayRouteId = "rt_3a7c9e2b1d4f6082",
                hostPublicKeyX25519 = "MC4CAQAwBQYDK2VuBCIEIAbCdEfGhIjKlMnOpQrStUvWxYz01234",
                connected = true,
                daemonVersion = "0.1.0",
                zeroTelemetry = true,
            )

            val demoHarnesses = defaultDemoHarnesses()
            val demoHarnessUpgrades = defaultDemoHarnessUpgrades()
            val demoRoles = ModelRoleRules.resolveRoles(defaultDemoRoleConfigs(), demoHarnesses)
            val initialQuotaNowMs = currentEpochMillis()
            val hostStates = listOf(
                HostState(
                    host = labHost,
                    activeMode = ProtocolConstants.TRANSPORT_WSS,
                    phase = ProtocolConstants.PHASE_LIVE,
                    syncLocalSeq = 148L,
                    syncTargetSeq = 148L,
                    harnesses = demoHarnesses,
                    harnessUpgrades = demoHarnessUpgrades,
                    roles = demoRoles,
                    usageQuotas = buildDemoHostQuotas(labHost.id, labHost.name, initialQuotaNowMs),
                ),
                HostState(
                    host = devboxHost,
                    activeMode = ProtocolConstants.TRANSPORT_RELAY,
                    phase = ProtocolConstants.PHASE_LIVE,
                    syncLocalSeq = 104L,
                    syncTargetSeq = 104L,
                    harnesses = demoHarnesses,
                    harnessUpgrades = demoHarnessUpgrades,
                    roles = demoRoles,
                    usageQuotas = buildDemoHostQuotas(devboxHost.id, devboxHost.name, initialQuotaNowMs),
                ),
            )

            val projects = listOf(
                Project(
                    id = "proj-skein",
                    hostId = "host-devbox",
                    name = "skein",
                    rootPath = "/srv/repos/skein",
                    defaultBranch = "main",
                ),
                Project(
                    id = "proj-trainer",
                    hostId = "host-lab-gpu-01",
                    name = "trainer",
                    rootPath = "/data/ml/trainer",
                    defaultBranch = "main",
                ),
            )

            val wtMainSkein = WorktreeInfo(
                id = "wt-main-skein",
                projectId = "proj-skein",
                name = "main",
                path = "/srv/repos/skein",
                branch = "main",
                baseBranch = "main",
                isMain = true,
                updatedAt = "2026-12-03T03:00:00Z",
            )
            val wtAuth = WorktreeInfo(
                id = "wt-auth",
                projectId = "proj-skein",
                name = "feat/ssh-pinning",
                path = "/srv/worktrees/wt-auth",
                branch = "feat/ssh-pinning",
                baseBranch = "main",
                additions = 138,
                deletions = 7,
                changedFiles = 5,
                dirty = true,
                updatedAt = "2026-12-03T03:45:04Z",
            )
            val wtRelay = WorktreeInfo(
                id = "wt-relay",
                projectId = "proj-skein",
                name = "feat/relay-bench",
                path = "/srv/worktrees/wt-relay",
                branch = "feat/relay-bench",
                baseBranch = "main",
                additions = 42,
                deletions = 9,
                changedFiles = 2,
                dirty = true,
                updatedAt = "2026-12-03T03:10:00Z",
            )
            val wtEval = WorktreeInfo(
                id = "wt-eval",
                projectId = "proj-trainer",
                name = "exp/fp8-eval",
                path = "/data/ml/worktrees/wt-eval",
                branch = "exp/fp8-eval",
                baseBranch = "main",
                additions = 54,
                deletions = 12,
                changedFiles = 2,
                dirty = true,
                updatedAt = "2026-12-03T03:44:20Z",
            )

            val worktrees = mapOf(
                "proj-skein" to listOf(wtMainSkein, wtAuth, wtRelay),
                "proj-trainer" to listOf(wtEval),
            )

            val branches = mapOf(
                "proj-skein" to listOf(
                    BranchRef("main", current = true, isDefault = true, worktreeId = wtMainSkein.id, worktreePath = wtMainSkein.path),
                    BranchRef("feat/ssh-pinning", current = false, worktreeId = wtAuth.id, worktreePath = wtAuth.path),
                    BranchRef("feat/relay-bench", current = false, worktreeId = wtRelay.id, worktreePath = wtRelay.path),
                    BranchRef("release/v1", current = false),
                ),
                "proj-trainer" to listOf(
                    BranchRef("main", current = true, isDefault = true),
                    BranchRef("exp/fp8-eval", current = false, worktreeId = wtEval.id, worktreePath = wtEval.path),
                ),
            )

            val worktreeFiles = mapOf(
                wtAuth.id to listOf(
                    "internal/transport/ssh.go",
                    "internal/transport/tls.go",
                    "internal/transport/ssh_test.go",
                    "docs/security.md",
                    "go.sum",
                    "pkg/protocol/entities.go",
                ),
                wtRelay.id to listOf(
                    "internal/transport/relay/protocol.go",
                    "internal/transport/tls.go",
                    "internal/transport/relay/relay_test.go",
                ),
                wtEval.id to listOf(
                    "eval/export.py",
                    "eval/schema.py",
                    "eval/test_export.py",
                ),
            )

            val sessPinning = Session(
                id = "sess-ssh-pinning",
                projectId = "proj-skein",
                worktreeId = "wt-auth",
                hostId = "host-devbox",
                title = "SSH keepalive & Ed25519 pinning",
                harness = "omp",
                model = "claude-sonnet-4",
                accessMode = ProtocolConstants.ACCESS_ASK,
                status = ProtocolConstants.SESSION_WAITING_APPROVAL,
                capabilities = Capabilities(
                    canSteer = true,
                    canResume = true,
                    supportsThinking = true,
                    supportsApprovals = true,
                    supportsModelSwitch = true,
                    supportsCancel = true,
                ),
                lastSeq = 104L,
                unreadApprovals = 3,
                additions = 138,
                deletions = 7,
                createdAt = "2026-12-03T01:00:00Z",
                updatedAt = "2026-12-03T03:45:04Z",
                reasoningEffort = "high",
                lastTurnHarness = ProtocolConstants.HARNESS_CODEX,
            )
            val sessTrain = Session(
                id = "sess-eval-export",
                projectId = "proj-trainer",
                worktreeId = "wt-eval",
                hostId = "host-lab-gpu-01",
                title = "Export quantized checkpoint metrics",
                harness = "opencode",
                model = "gpt-5-codex",
                accessMode = ProtocolConstants.ACCESS_AUTO_EDIT,
                status = ProtocolConstants.SESSION_RUNNING,
                capabilities = Capabilities(
                    canSteer = false,
                    canResume = true,
                    supportsThinking = true,
                    supportsApprovals = true,
                    supportsModelSwitch = true,
                    supportsCancel = true,
                ),
                lastSeq = 148L,
                unreadApprovals = 0,
                additions = 54,
                deletions = 12,
                createdAt = "2026-12-03T02:00:00Z",
                updatedAt = "2026-12-03T03:44:20Z",
                reasoningEffort = "medium",
            )
            val sessIdle = Session(
                id = "sess-relay-bench",
                projectId = "proj-skein",
                worktreeId = "wt-relay",
                hostId = "host-lab-gpu-01",
                title = "X25519 relay frame benchmark",
                harness = "agy",
                model = "gemini-2.5-pro",
                accessMode = ProtocolConstants.ACCESS_FULL_AUTO,
                status = ProtocolConstants.SESSION_IDLE,
                capabilities = Capabilities(
                    canSteer = true,
                    canResume = true,
                    supportsThinking = true,
                    supportsApprovals = true,
                    supportsModelSwitch = true,
                    supportsCancel = true,
                ),
                lastSeq = 88L,
                unreadApprovals = 0,
                additions = 42,
                deletions = 9,
                createdAt = "2026-12-03T03:05:00Z",
                updatedAt = "2026-12-03T03:10:00Z",
                reasoningEffort = "high",
            )

            val appr1 = ApprovalRequest(
                approvalId = "appr-01",
                sessionId = "sess-ssh-pinning",
                turnId = "turn-01",
                toolCallId = "tc-test-01",
                kind = ProtocolConstants.APPROVAL_COMMAND,
                command = "go test -race ./internal/transport/...",
                cwd = "/srv/worktrees/wt-auth",
                reasonCode = "EXEC_OUTSIDE_SANDBOX",
                options = listOf(
                    ProtocolConstants.DECISION_APPROVE_ONCE,
                    ProtocolConstants.DECISION_APPROVE_SESSION,
                    ProtocolConstants.DECISION_DENY,
                ),
                createdAt = "2026-12-03T03:45:04Z",
                boundary = ProtocolConstants.BOUNDARY_COMMAND,
            )
            val apprSecrets = ApprovalRequest(
                approvalId = "appr-02",
                sessionId = "sess-ssh-pinning",
                turnId = "turn-01",
                kind = ProtocolConstants.APPROVAL_FILE_EDIT,
                filePath = "/srv/worktrees/wt-auth/.env.production",
                filePaths = listOf("/srv/worktrees/wt-auth/.env.production"),
                reasonCode = "SENSITIVE_FILE_ACCESS",
                options = listOf(
                    ProtocolConstants.DECISION_APPROVE_ONCE,
                    ProtocolConstants.DECISION_DENY,
                ),
                createdAt = "2026-12-03T03:45:05Z",
                boundary = ProtocolConstants.BOUNDARY_SECRETS,
            )
            val apprPeerWake = ApprovalRequest(
                approvalId = "appr-03",
                sessionId = "sess-ssh-pinning",
                turnId = "turn-01",
                kind = ProtocolConstants.APPROVAL_COMMAND,
                command = "peer.wake sess-relay-bench: confirm tls.go interface",
                cwd = "/srv/worktrees/wt-auth",
                reasonCode = "PEER_WAKE_APPROVAL",
                options = listOf(
                    ProtocolConstants.DECISION_APPROVE_ONCE,
                    ProtocolConstants.DECISION_DENY,
                ),
                createdAt = "2026-12-03T03:45:06Z",
                boundary = ProtocolConstants.BOUNDARY_PEER_WAKE,
            )

            val demoPeerMsg = PeerMessage(
                id = "pmsg-01",
                projectId = "proj-skein",
                fromSessionId = "sess-relay-bench",
                fromTitle = "X25519 relay frame benchmark",
                fromHarness = "agy",
                fromBranch = "feat/relay-bench",
                toSessionId = "sess-ssh-pinning",
                toTitle = "SSH keepalive & Ed25519 pinning",
                kind = ProtocolConstants.PEER_MSG_QUESTION,
                body = "I noticed both of us are touching `internal/transport/tls.go`. Should I keep `VerifyPeerPin` signature untouched?",
                artifacts = listOf("internal/transport/tls.go"),
                hopDepth = 1,
                createdAt = "2026-12-03T03:44:50Z",
            )

            val tlPinning = SessionTimeline(
                sessionId = "sess-ssh-pinning",
                messages = listOf(
                    TimelineMessage(
                        id = "turn-00-095",
                        seq = 95L,
                        turnId = "turn-00",
                        role = ProtocolConstants.ROLE_USER,
                        content = "Audit current TLS pinning paths before we add SSH keepalive.",
                        timestamp = "2026-12-03T03:40:00Z",
                        harness = "codex",
                    ),
                    TimelineMessage(
                        id = "msg-098",
                        seq = 98L,
                        turnId = "turn-00",
                        role = ProtocolConstants.ROLE_ASSISTANT,
                        content = "Mapped `internal/transport/tls.go` and `ssh.go`. Handing off cleanly to `omp` for patch application.",
                        streaming = false,
                        timestamp = "2026-12-03T03:41:12Z",
                        harness = "codex",
                    ),
                    TimelineMessage(
                        id = "turn-01-101",
                        seq = 101L,
                        turnId = "turn-01",
                        role = ProtocolConstants.ROLE_USER,
                        content = "Add Ed25519 SHA-256 fingerprint pinning and SSH keepalive loop.",
                        timestamp = "2026-12-03T03:45:00Z",
                        harness = "omp",
                    ),
                    TimelineMessage(
                        id = "msg-104",
                        seq = 104L,
                        turnId = "turn-01",
                        role = ProtocolConstants.ROLE_ASSISTANT,
                        content = """
                            ### Transport Pinning Complete

                            Implemented strict TLS verification and keepalive probes:
                            - Verified `VerifyConnection` rejects mismatched Ed25519 SHA-256 digests before opening RPC
                            - Added **15s** SSH keepalive heartbeat with automatic `after_seq` catch-up on reconnect

                            ```diff
                            --- a/internal/transport/ssh.go
                            +++ b/internal/transport/ssh.go
                            - conn, err := ssh.Dial("tcp", addr, cfg)
                            + conn, err := dialWithTimeout("tcp", addr, cfg, 4*time.Second)
                            + go keepAliveLoop(ctx, conn, 15*time.Second)
                            ```

                            ```go
                            func verifyPeerPin(expected, actual string) error {
                                if !subtle.ConstantTimeCompare(expected, actual) {
                                    return protocol.ErrCertFingerprintMismatch
                                }
                                return nil
                            }
                            ```
                        """.trimIndent(),
                        streaming = true,
                        timestamp = "2026-12-03T03:45:03Z",
                        harness = "omp",
                    ),
                ),
                thoughts = listOf(
                    ThoughtBlock(
                        thoughtId = "th-01",
                        seq = 102L,
                        turnId = "turn-01",
                        content = "Inspecting TLS handshake VerifyConnection hook and ensuring certificate mismatches never silently fall back to the E2EE Relay route.",
                        durationMs = 1400L,
                        completed = true,
                        timestamp = "2026-12-03T03:45:01Z",
                    ),
                ),
                workLog = listOf(
                    WorkLogPayload(
                        entryId = "tc-edit-01",
                        turnId = "turn-01",
                        kind = "edit",
                        title = "Updated SSH keepalive & TLS pinning",
                        summary = "internal/transport",
                        filePaths = listOf("internal/transport/ssh.go", "internal/transport/tls.go"),
                        additions = 138,
                        deletions = 7,
                        status = "done",
                    ),
                    WorkLogPayload(
                        entryId = "tc-vet-01",
                        turnId = "turn-01",
                        kind = "command",
                        title = "go vet ./internal/transport/...",
                        summary = "/srv/worktrees/wt-auth",
                        status = "done",
                    ),
                    WorkLogPayload(
                        entryId = "wl-02",
                        turnId = "turn-01",
                        kind = "subagent",
                        title = "Security reviewer verified constant-time digest compare",
                        summary = "Checked subtle.ConstantTimeCompare across wss & relay handshake",
                        filePaths = listOf("internal/transport/tls.go"),
                        status = "done",
                        subagent = SubagentRunMeta(
                            childSessionId = "sess-sub-sec-01",
                            role = ProtocolConstants.ROLE_BUILTIN_REVIEW,
                            harness = ProtocolConstants.HARNESS_CODEX,
                            model = "gpt-5.3-codex",
                            reasoningEffort = "high",
                            ephemeral = true,
                            prompt = "Verify constant-time Ed25519 SHA-256 fingerprint pinning in internal/transport/tls.go and confirm no silent fallback to relay occurs on cert mismatch.",
                            finalReply = "Confirmed `subtle.ConstantTimeCompare` guards both direct WSS and E2EE relay handshake paths; mismatched certificate fingerprints abort immediately with `ERR_CERT_FINGERPRINT_MISMATCH`.",
                            durationMs = 4_200L,
                            activeStreamMs = 3_680L,
                            ttftMs = 380L,
                            tokensPerSec = 84.2,
                            usage = TokenUsage(
                                inputTokens = 4_200L,
                                outputTokens = 310L,
                                reasoningTokens = 90L,
                                cachedTokens = 1_200L,
                                costUsd = 0.0042,
                                costSource = ProtocolConstants.USAGE_COST_SOURCE_REPORTED,
                            ),
                        ),
                    ),
                ),
                toolCalls = listOf(
                    ToolCallState(
                        toolCallId = "tc-read-01",
                        seq = 102L,
                        turnId = "turn-01",
                        name = "read_file",
                        kind = "read",
                        input = buildJsonObject {
                            put("path", JsonPrimitive("internal/transport/tls.go"))
                            put("start_line", JsonPrimitive(1))
                            put("end_line", JsonPrimitive(96))
                        },
                        output = "Loaded 96 lines from internal/transport/tls.go (VerifyConnection hook at L42).",
                        locations = listOf(FileLocation("internal/transport/tls.go", startLine = 1, endLine = 96)),
                        status = "done",
                        timestamp = "2026-12-03T03:45:01Z",
                        updatedAt = "2026-12-03T03:45:01.180Z",
                    ),
                    ToolCallState(
                        toolCallId = "tc-edit-01",
                        seq = 103L,
                        turnId = "turn-01",
                        name = "apply_patch",
                        kind = "edit",
                        input = buildJsonObject {
                            put("file", JsonPrimitive("internal/transport/ssh.go"))
                            put("summary", JsonPrimitive("Add 15s keepAliveLoop and strict VerifyConnection pin check"))
                        },
                        output = "Patched internal/transport/ssh.go (+94 -5) and internal/transport/tls.go (+44 -2)",
                        locations = listOf(
                            FileLocation("internal/transport/ssh.go", startLine = 42, endLine = 96),
                            FileLocation("internal/transport/tls.go", startLine = 18, endLine = 64),
                        ),
                        additions = 138,
                        deletions = 7,
                        status = "done",
                        timestamp = "2026-12-03T03:45:02Z",
                        updatedAt = "2026-12-03T03:45:02.420Z",
                    ),
                    ToolCallState(
                        toolCallId = "tc-vet-01",
                        seq = 104L,
                        turnId = "turn-01",
                        name = "bash",
                        kind = "execute",
                        input = buildJsonObject {
                            put("command", JsonPrimitive("go vet ./internal/transport/..."))
                        },
                        output = "go vet: 0 issues reported",
                        status = "done",
                        timestamp = "2026-12-03T03:45:03Z",
                        updatedAt = "2026-12-03T03:45:03.650Z",
                    ),
                    ToolCallState(
                        toolCallId = "tc-test-01",
                        seq = 105L,
                        turnId = "turn-01",
                        name = "run_tests",
                        kind = "execute",
                        input = buildJsonObject {
                            put("command", JsonPrimitive("go test -race ./internal/transport/..."))
                            put("cwd", JsonPrimitive("/srv/worktrees/wt-auth"))
                        },
                        output = "=== RUN   TestWSSPairingFingerprintPinning\n--- PASS: TestWSSPairingFingerprintPinning (0.14s)\n=== RUN   TestSSHKeepaliveReconnect",
                        locations = listOf(FileLocation("internal/transport/wss_pairing_test.go", startLine = 18)),
                        status = "running",
                        timestamp = "2026-12-03T03:45:04Z",
                    ),
                ),
                optimistic = listOf(
                    OptimisticMessage(
                        clientMsgId = "cmsg-demo-retry",
                        sessionId = "sess-ssh-pinning",
                        kind = ProtocolConstants.OPTIMISTIC_TURN_STEER,
                        text = "Also run cross-compile check after race tests pass",
                        createdAt = "2026-12-03T03:45:05Z",
                        deliveryFailed = true,
                    ),
                ),
                peerMessages = listOf(demoPeerMsg),
                turns = mapOf(
                    "turn-00" to TurnSummary(
                        turnId = "turn-00",
                        stopReason = "end_turn",
                        durationMs = 8_400L,
                        activeStreamMs = 6_400L,
                        startedAt = "2026-12-03T03:40:00Z",
                        firstTokenAt = "2026-12-03T03:40:00.680Z",
                        lastTokenAt = "2026-12-03T03:40:08.400Z",
                        usage = TokenUsage(
                            inputTokens = 14_800L,
                            outputTokens = 620L,
                            reasoningTokens = 180L,
                            cachedTokens = 6_200L,
                            contextTokens = 48_200L,
                            contextWindow = 200_000L,
                        ),
                        completed = true,
                        model = "claude-sonnet-4",
                        completedSeq = 98L,
                    ),
                    "turn-01" to TurnSummary(
                        turnId = "turn-01",
                        completed = false,
                        startedAt = "2026-12-03T03:45:00Z",
                        firstTokenAt = "2026-12-03T03:45:00.520Z",
                        lastTokenAt = "2026-12-03T03:45:03.720Z",
                        activeStreamMs = 3_200L,
                        streamedTokenUnits = 24_800L,
                        estimatedOutputTokens = 248L,
                        liveTokensPerSec = 78.4,
                    ),
                ),
                queuedTurns = listOf(
                    QueuedTurn(
                        queueId = "q-demo-1",
                        sessionId = "sess-ssh-pinning",
                        prompt = "Update docs/security.md with keepalive probe interval once tests pass.",
                        createdAt = "2026-12-03T03:45:06Z",
                    ),
                ),
            ).let { it.copy(activitySummary = it.resolvedActivitySummary()) }

            val tlEval = SessionTimeline(
                sessionId = "sess-eval-export",
                messages = listOf(
                    TimelineMessage(
                        id = "turn-eval-1",
                        seq = 145L,
                        turnId = "turn-eval",
                        role = ProtocolConstants.ROLE_USER,
                        content = "Export FP8 calibration summary and verify Parquet schema.",
                        timestamp = "2026-12-03T03:44:00Z",
                        harness = "opencode",
                    ),
                    TimelineMessage(
                        id = "msg-eval-2",
                        seq = 148L,
                        turnId = "turn-eval",
                        role = ProtocolConstants.ROLE_ASSISTANT,
                        content = "Streaming calibration shards to `/data/ml/trainer/out/fp8.parquet`...",
                        streaming = true,
                        timestamp = "2026-12-03T03:44:20Z",
                        harness = "opencode",
                    ),
                ),
                toolCalls = listOf(
                    ToolCallState(
                        toolCallId = "tc-eval-1",
                        seq = 147L,
                        turnId = "turn-eval",
                        name = "export_parquet",
                        kind = "execute",
                        input = buildJsonObject {
                            put("command", JsonPrimitive("python eval/export.py --precision fp8 --out /data/ml/trainer/out/fp8.parquet"))
                        },
                        output = "Exporting shard 3/8 (128 MB written)...",
                        locations = listOf(FileLocation("eval/export.py", startLine = 84)),
                        status = "running",
                        timestamp = "2026-12-03T03:44:15Z",
                    ),
                ),
                turns = mapOf(
                    "turn-eval-00" to TurnSummary(
                        turnId = "turn-eval-00",
                        stopReason = "end_turn",
                        durationMs = 11_600L,
                        activeStreamMs = 8_200L,
                        startedAt = "2026-12-03T03:41:00Z",
                        firstTokenAt = "2026-12-03T03:41:00.750Z",
                        lastTokenAt = "2026-12-03T03:41:11.600Z",
                        usage = TokenUsage(
                            inputTokens = 24_000L,
                            outputTokens = 1_400L,
                            cachedTokens = 12_000L,
                            contextTokens = 296_000L,
                            contextWindow = 400_000L,
                        ),
                        completed = true,
                        model = "gpt-5-codex",
                        completedSeq = 140L,
                    ),
                    "turn-eval" to TurnSummary(
                        turnId = "turn-eval",
                        completed = false,
                        startedAt = "2026-12-03T03:44:00Z",
                        firstTokenAt = "2026-12-03T03:44:01.100Z",
                        lastTokenAt = "2026-12-03T03:44:20.000Z",
                        activeStreamMs = 4_800L,
                        streamedTokenUnits = 19_200L,
                        estimatedOutputTokens = 192L,
                        liveTokensPerSec = 42.6,
                    ),
                ),
            ).let { it.copy(activitySummary = it.resolvedActivitySummary()) }

            val tlIdle = SessionTimeline(
                sessionId = "sess-relay-bench",
                messages = listOf(
                    TimelineMessage(
                        id = "msg-idle-1",
                        seq = 88L,
                        turnId = "turn-bench",
                        role = ProtocolConstants.ROLE_ASSISTANT,
                        content = "ChaCha20-Poly1305 AEAD throughput measured at **1.84 GB/s** on ARM64.",
                        streaming = false,
                        timestamp = "2026-12-03T03:10:00Z",
                        harness = "agy",
                    ),
                ),
                turns = mapOf(
                    "turn-bench" to TurnSummary(
                        turnId = "turn-bench",
                        stopReason = "end_turn",
                        durationMs = 14_200L,
                        activeStreamMs = 11_400L,
                        startedAt = "2026-12-03T03:09:45Z",
                        firstTokenAt = "2026-12-03T03:09:45.420Z",
                        lastTokenAt = "2026-12-03T03:09:59.200Z",
                        usage = TokenUsage(
                            inputTokens = 18_400L,
                            outputTokens = 1_180L,
                            reasoningTokens = 320L,
                            cachedTokens = 9_600L,
                            cacheWriteTokens = 1_200L,
                            contextTokens = 142_000L,
                            contextWindow = 1_048_576L,
                        ),
                        completed = true,
                        model = "gemini-2.5-pro",
                        completedSeq = 88L,
                    ),
                ),
                lastError = SessionErrorPayload(
                    error = RPCError(
                        code = -32010,
                        errorCode = ProtocolConstants.ERR_RELAY_UNREACHABLE,
                        message = "secondary mirror unreachable",
                    ),
                    recoverable = true,
                ),
            )

            val demoPatchAuth = """
                diff --git a/internal/transport/ssh.go b/internal/transport/ssh.go
                --- a/internal/transport/ssh.go
                +++ b/internal/transport/ssh.go
                @@ -38,6 +38,8 @@ func DialSSH(ctx context.Context, addr string, cfg *ssh.ClientConfig) (*ssh.Clie
                 	if cfg == nil {
                 		return nil, errors.New("nil ssh config")
                 	}
                -	conn, err := ssh.Dial("tcp", addr, cfg)
                +	conn, err := dialWithTimeout(ctx, "tcp", addr, cfg, 4*time.Second)
                +	go keepAliveLoop(ctx, conn, 15*time.Second)
                 	return conn, err
                 }
                @@ -92,4 +94,7 @@ func keepAliveLoop(ctx context.Context, conn *ssh.Client, interval time.Duration
                 	ticker := time.NewTicker(interval)
                 	defer ticker.Stop()
                +	for {
                +		select { case <-ctx.Done(): return; case <-ticker.C: _, _, _ = conn.SendRequest("keepalive@openssh.com", true, nil) }
                +	}
                 }
                diff --git a/internal/transport/tls.go b/internal/transport/tls.go
                --- a/internal/transport/tls.go
                +++ b/internal/transport/tls.go
                @@ -12,4 +12,6 @@ func VerifyPeerPin(expected, actual string) error {
                -	if expected != actual {
                +	if subtle.ConstantTimeCompare([]byte(expected), []byte(actual)) != 1 {
                 		return protocol.NewRPCError(protocol.CodeFingerprintInvalid, protocol.ErrCertFingerprintMismatch, "pin mismatch", nil)
                 	}
                +	return nil
                 }
                diff --git a/docs/security.md b/docs/security.md
                --- a/docs/security.md
                +++ b/docs/security.md
                @@ -1,3 +1,5 @@
                 # Transport Security
                 
                 All remote connections verify pinned Ed25519 SHA-256 digests.
                +SSH tunnels emit 15-second keepalive probes and replay missed events via after_seq.
                diff --git a/internal/transport/ssh_test.go b/internal/transport/ssh_test.go
                --- a/internal/transport/ssh_test.go
                +++ b/internal/transport/ssh_test.go
                @@ -10,3 +10,5 @@ func TestSSHKeepalive(t *testing.T) {
                 	ctx, cancel := context.WithCancel(context.Background())
                 	defer cancel()
                +	if ctx.Err() != nil { t.Fatal(ctx.Err()) }
                 }
            """.trimIndent() + "\n"

            val diffs = mapOf(
                wtAuth.id to DiffUpdatedPayload(
                    worktreeId = wtAuth.id,
                    patch = demoPatchAuth,
                    files = listOf(
                        DiffFileStat("internal/transport/ssh.go", status = "M", additions = 5, deletions = 1),
                        DiffFileStat("internal/transport/tls.go", status = "M", additions = 2, deletions = 1),
                        DiffFileStat("docs/security.md", status = "M", additions = 1, deletions = 0),
                        DiffFileStat("internal/transport/ssh_test.go", status = "M", additions = 1, deletions = 0),
                        DiffFileStat("go.sum", status = "M", additions = 4, deletions = 2),
                    ),
                    totalAdditions = 13,
                    totalDeletions = 4,
                ),
            )

            val plans = mapOf(
                sessPinning.id to listOf(
                    PlanStep("p1", "Enforce constant-time SHA-256 TLS pin verification", ProtocolConstants.PLAN_DONE),
                    PlanStep("p2", "Add 15s SSH keepalive heartbeat & race tests", ProtocolConstants.PLAN_IN_PROGRESS),
                    PlanStep("p3", "Document E2EE Relay fallback guarantees", ProtocolConstants.PLAN_PENDING),
                ),
                sessTrain.id to listOf(
                    PlanStep("e1", "Calibrate FP8 activation scales", ProtocolConstants.PLAN_DONE),
                    PlanStep("e2", "Export Parquet shard metrics", ProtocolConstants.PLAN_IN_PROGRESS),
                    PlanStep("e3", "Verify schema against eval harness", ProtocolConstants.PLAN_PENDING),
                ),
            )

            val peerOverlaps = mapOf(
                "proj-skein" to listOf(
                    FileOverlap(
                        projectId = "proj-skein",
                        filePath = "internal/transport/tls.go",
                        sessionIds = listOf(sessPinning.id, sessIdle.id),
                        sessionTitles = listOf(sessPinning.title, sessIdle.title),
                        branches = listOf("feat/ssh-pinning", "feat/relay-bench"),
                        sameWorktree = false,
                        detectedAt = "2026-12-03T03:44:45Z",
                    ),
                ),
            )

            val peerPresences = mapOf(
                sessPinning.id to PeerPresence(
                    sessionId = sessPinning.id,
                    projectId = "proj-skein",
                    title = sessPinning.title,
                    harness = sessPinning.harness,
                    model = sessPinning.model,
                    worktreeId = wtAuth.id,
                    branch = wtAuth.branch,
                    worktreePath = wtAuth.path,
                    status = sessPinning.status,
                    activeTool = "run_tests",
                    currentIntent = "Pin TLS digests & verify SSH keepalive",
                    touchedFiles = listOf("internal/transport/ssh.go", "internal/transport/tls.go"),
                    lastSeq = 104L,
                    updatedAt = "2026-12-03T03:45:04Z",
                ),
                sessIdle.id to PeerPresence(
                    sessionId = sessIdle.id,
                    projectId = "proj-skein",
                    title = sessIdle.title,
                    harness = sessIdle.harness,
                    model = sessIdle.model,
                    worktreeId = wtRelay.id,
                    branch = wtRelay.branch,
                    worktreePath = wtRelay.path,
                    status = sessIdle.status,
                    currentIntent = "Benchmark ChaCha20-Poly1305 AEAD relay frame throughput",
                    touchedFiles = listOf("internal/transport/tls.go", "internal/transport/relay/protocol.go"),
                    lastSeq = 88L,
                    updatedAt = "2026-12-03T03:10:00Z",
                ),
            )

            val peerPolicies = mapOf(
                "host-devbox" to PeerPolicy(
                    policy = ProtocolConstants.PEER_POLICY_AUTO_COLLABORATE,
                    ambient = ProtocolConstants.PEER_AMBIENT_DELTA,
                ),
                "host-lab-gpu-01" to PeerPolicy(
                    policy = ProtocolConstants.PEER_POLICY_AUTO_COLLABORATE,
                    ambient = ProtocolConstants.PEER_AMBIENT_DELTA,
                ),
            )

            val snap = StateSnapshot(
                hosts = hostStates,
                projects = projects,
                worktrees = worktrees,
                branches = branches,
                worktreeFiles = worktreeFiles,
                sessions = mapOf(
                    sessPinning.id to sessPinning,
                    sessTrain.id to sessTrain,
                    sessIdle.id to sessIdle,
                ),
                sessionCommands = mapOf(
                    sessPinning.id to defaultDemoCommands(),
                    sessTrain.id to defaultDemoCommands(),
                    sessIdle.id to defaultDemoCommands(),
                ),
                timelines = mapOf(
                    tlPinning.sessionId to tlPinning,
                    tlEval.sessionId to tlEval,
                    tlIdle.sessionId to tlIdle,
                ),
                diffs = diffs,
                plans = plans,
                approvals = mapOf(
                    sessPinning.id to listOf(appr1, apprSecrets, apprPeerWake),
                ),
                peerOverlaps = peerOverlaps,
                peerPresences = peerPresences,
                peerPolicies = peerPolicies,
            )
            return ClientBridgeState(
                snapshot = snap,
                digests = buildDigestsFromSnapshot(snap),
                schemaVersion = ProtocolConstants.SCHEMA_VERSION,
            )
        }
    }
}
