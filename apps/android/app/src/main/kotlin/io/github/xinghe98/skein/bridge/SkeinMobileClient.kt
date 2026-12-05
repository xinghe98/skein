package io.github.xinghe98.skein.bridge

import io.github.xinghe98.skein.core.mobile.Bridge
import io.github.xinghe98.skein.core.mobile.EventListener
import io.github.xinghe98.skein.core.mobile.Mobile
import io.github.xinghe98.skein.core.mobile.PhaseEventListener
import io.github.xinghe98.skein.core.mobile.SyncProgressListener
import io.github.xinghe98.skein.core.mobile.TokenListener
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.Capabilities
import io.github.xinghe98.skein.protocol.ContextHandoffPacket
import io.github.xinghe98.skein.protocol.DiffUpdatedPayload
import io.github.xinghe98.skein.protocol.EventEnvelope
import io.github.xinghe98.skein.protocol.FileLocation
import io.github.xinghe98.skein.protocol.HarnessInfo
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.MemoryRecord
import io.github.xinghe98.skein.protocol.MergeBackSessionResult
import io.github.xinghe98.skein.protocol.OptimisticMessage
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.RPCError
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.SessionErrorPayload
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.protocol.WorkLogPayload
import io.github.xinghe98.skein.protocol.WorktreeInfo
import io.github.xinghe98.skein.security.StoredHostRecord
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.withContext
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import java.time.Instant
import java.util.UUID

data class IssuedTokenEvent(
    val hostId: String,
    val accessToken: String,
)

data class SecurityAlertEvent(
    val hostId: String,
    val hostName: String,
    val errorCode: String,
    val expected: String,
    val actual: String,
)

data class ClientBridgeState(
    val snapshot: StateSnapshot = StateSnapshot(),
    val digests: Map<String, SessionDigest> = emptyMap(),
    val schemaVersion: String = ProtocolConstants.SCHEMA_VERSION,
)

/**
 * Abstraction over pkg/mobile Bridge (live gomobile AAR or interactive Demo preview).
 */
interface SkeinMobileClient {
    val state: StateFlow<ClientBridgeState>
    val issuedTokens: Flow<IssuedTokenEvent>
    val securityAlerts: Flow<SecurityAlertEvent>

    suspend fun restoreHosts(records: List<StoredHostRecord>)
    suspend fun registerAndConnectPairing(bundleJson: String): Result<HostInfo>
    suspend fun connectHost(hostId: String): Result<Unit>
    suspend fun disconnectHost(hostId: String): Result<Unit>
    suspend fun removeHost(hostId: String): Result<Unit>
    suspend fun refreshSnapshot(): Result<Unit>
    suspend fun fetchSessionDigest(hostId: String, sessionId: String): Result<SessionDigest>
    suspend fun startTurn(hostId: String, sessionId: String, prompt: String, clientMsgId: String = ""): Result<String>
    suspend fun steerTurn(
        hostId: String,
        sessionId: String,
        turnId: String,
        instruction: String,
        clientMsgId: String = "",
    ): Result<String>
    suspend fun retryOptimistic(clientMsgId: String): Result<Unit>
    suspend fun dismissOptimistic(clientMsgId: String): Boolean
    suspend fun cancelTurn(hostId: String, sessionId: String, turnId: String): Result<Unit>
    suspend fun respondApproval(
        hostId: String,
        sessionId: String,
        approvalId: String,
        decision: String,
        note: String = "",
    ): Result<Unit>

    suspend fun openProject(hostId: String, rootPath: String): Result<Project> =
        Result.failure(UnsupportedOperationException("openProject is not implemented"))

    suspend fun listWorktrees(hostId: String, projectId: String): Result<List<WorktreeInfo>> =
        Result.failure(UnsupportedOperationException("listWorktrees is not implemented"))

    suspend fun createWorktree(
        hostId: String,
        projectId: String,
        branch: String = "",
        baseBranch: String = "",
    ): Result<WorktreeInfo> =
        Result.failure(UnsupportedOperationException("createWorktree is not implemented"))

    suspend fun diffWorktree(hostId: String, worktreeId: String): Result<DiffUpdatedPayload> =
        Result.failure(UnsupportedOperationException("diffWorktree is not implemented"))

    suspend fun mergeWorktreeJSON(
        hostId: String,
        projectId: String,
        worktreeId: String,
        sourceBranch: String,
        targetBranch: String,
        strategy: String,
        commitMessage: String = "",
    ): Result<String> =
        Result.failure(UnsupportedOperationException("mergeWorktreeJSON is not implemented"))

    suspend fun removeWorktree(
        hostId: String,
        projectId: String,
        worktreeId: String,
        force: Boolean = false,
    ): Result<Unit> =
        Result.failure(UnsupportedOperationException("removeWorktree is not implemented"))

    suspend fun createSession(
        hostId: String,
        projectId: String,
        worktreeId: String = "",
        title: String = "",
        harness: String = "",
        model: String = "",
        accessMode: String = "",
        createWorktree: Boolean = false,
    ): Result<Session> =
        Result.failure(UnsupportedOperationException("createSession is not implemented"))

    suspend fun forkSession(
        hostId: String,
        sessionId: String,
        title: String = "",
        worktreeId: String = "",
        targetHarness: String = "",
        targetModel: String = "",
        createWorktree: Boolean = false,
    ): Result<Session> =
        Result.failure(UnsupportedOperationException("forkSession is not implemented"))

    suspend fun setSessionHarness(
        hostId: String,
        sessionId: String,
        harness: String,
        model: String = "",
    ): Result<Session> =
        Result.failure(UnsupportedOperationException("setSessionHarness is not implemented"))

    suspend fun moveSessionWorktree(
        hostId: String,
        sessionId: String,
        worktreeId: String = "",
        branch: String = "",
        baseBranch: String = "",
        createWorktree: Boolean = false,
    ): Result<Session> =
        Result.failure(UnsupportedOperationException("moveSessionWorktree is not implemented"))

    suspend fun mergeBackSession(
        hostId: String,
        childSessionId: String,
        note: String = "",
        startTurn: Boolean = false,
    ): Result<MergeBackSessionResult> =
        Result.failure(UnsupportedOperationException("mergeBackSession is not implemented"))

    suspend fun previewSessionHandoff(
        hostId: String,
        sessionId: String,
        targetHarness: String = "",
    ): Result<ContextHandoffPacket> =
        Result.failure(UnsupportedOperationException("previewSessionHandoff is not implemented"))

    suspend fun listChildSessions(
        hostId: String,
        parentSessionId: String,
        includeArchived: Boolean = false,
    ): Result<List<Session>> =
        Result.failure(UnsupportedOperationException("listChildSessions is not implemented"))

    suspend fun renameSession(
        hostId: String,
        sessionId: String,
        title: String,
    ): Result<Session> =
        Result.failure(UnsupportedOperationException("renameSession is not implemented"))

    suspend fun archiveSession(
        hostId: String,
        sessionId: String,
        archived: Boolean = true,
    ): Result<Unit> =
        Result.failure(UnsupportedOperationException("archiveSession is not implemented"))

    suspend fun setSessionModel(
        hostId: String,
        sessionId: String,
        model: String,
    ): Result<Unit> =
        Result.failure(UnsupportedOperationException("setSessionModel is not implemented"))

    suspend fun setSessionAccessMode(
        hostId: String,
        sessionId: String,
        mode: String,
    ): Result<Unit> =
        Result.failure(UnsupportedOperationException("setSessionAccessMode is not implemented"))

    suspend fun submitAnnotationsJSON(
        hostId: String,
        paramsJson: String,
    ): Result<Unit> =
        Result.failure(UnsupportedOperationException("submitAnnotationsJSON is not implemented"))

    suspend fun listMemories(
        hostId: String,
        projectId: String,
        sessionId: String = "",
        scope: String = "",
    ): Result<List<MemoryRecord>> =
        Result.failure(UnsupportedOperationException("listMemories is not implemented"))

    suspend fun upsertMemoryJSON(
        hostId: String,
        paramsJson: String,
    ): Result<Unit> =
        Result.failure(UnsupportedOperationException("upsertMemoryJSON is not implemented"))

    fun setLocale(localeTag: String)
    fun parsePairingPreview(rawJson: String): Result<PairingBundle>
    fun close()
}

/**
 * Production implementation delegating blocking Go RPC calls onto Dispatchers.IO
 * and projecting callbacks into immutable StateFlows.
 */
class GomobileBridgeClient(
    private val ioDispatcher: CoroutineDispatcher = Dispatchers.IO,
    bridgeFactory: (EventListener) -> Bridge = { listener -> Mobile.newBridge(listener) },
) : SkeinMobileClient {

    private val _state = MutableStateFlow(ClientBridgeState())
    override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()

    private val _issuedTokens = MutableSharedFlow<IssuedTokenEvent>(extraBufferCapacity = 16)
    override val issuedTokens: Flow<IssuedTokenEvent> = _issuedTokens.asSharedFlow()

    private val _securityAlerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 8)
    override val securityAlerts: Flow<SecurityAlertEvent> = _securityAlerts.asSharedFlow()

    private val eventListener = object : EventListener {
        override fun onEventJSON(hostID: String, seq: Long, eventJSON: String) {
            runCatching {
                ProtocolJson.decodeFromString<EventEnvelope>(eventJSON)
            }
            refreshSnapshotSyncSafe()
        }

        override fun onConnectionState(hostID: String, mode: String, connected: Boolean, errCode: String) {
            _state.update { cur ->
                val hosts = cur.snapshot.hosts.map { hs ->
                    if (hs.host.id == hostID) {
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
                        )
                    } else {
                        hs
                    }
                }
                cur.copy(snapshot = cur.snapshot.copy(hosts = hosts))
            }
        }
    }

    private val phaseListener = object : PhaseEventListener {
        override fun onConnectionPhase(
            hostID: String,
            mode: String,
            phase: String,
            connected: Boolean,
            errCode: String,
            errArgsJSON: String,
        ) {
            val argsMap = parseErrArgs(errArgsJSON)
            _state.update { cur ->
                val existing = cur.snapshot.hosts.firstOrNull { it.host.id == hostID }
                val updatedList = if (existing != null) {
                    cur.snapshot.hosts.map { hs ->
                        if (hs.host.id == hostID) {
                            hs.copy(
                                activeMode = mode.ifBlank { hs.activeMode },
                                phase = phase,
                                host = hs.host.copy(connected = connected),
                                lastError = if (errCode.isNotBlank()) {
                                    RPCError(errorCode = errCode, message = errCode)
                                } else if (connected) {
                                    null
                                } else {
                                    hs.lastError
                                },
                            )
                        } else {
                            hs
                        }
                    }
                } else {
                    cur.snapshot.hosts
                }
                cur.copy(snapshot = cur.snapshot.copy(hosts = updatedList))
            }

            if (errCode == ProtocolConstants.ERR_CERT_FINGERPRINT_MISMATCH ||
                errCode == ProtocolConstants.ERR_RELAY_E2EE_AUTH_FAILED
            ) {
                val hostName = argsMap["host"]
                    ?: _state.value.snapshot.hosts.firstOrNull { it.host.id == hostID }?.host?.name
                    ?: hostID
                _securityAlerts.tryEmit(
                    SecurityAlertEvent(
                        hostId = hostID,
                        hostName = hostName,
                        errorCode = errCode,
                        expected = argsMap["expected"].orEmpty(),
                        actual = argsMap["actual"].orEmpty(),
                    ),
                )
            }

            if (phase == ProtocolConstants.PHASE_LIVE) {
                refreshSnapshotSyncSafe()
            }
        }
    }

    private val tokenListener = object : TokenListener {
        override fun onTokenIssued(hostID: String, accessToken: String) {
            if (hostID.isNotBlank() && accessToken.isNotBlank()) {
                _issuedTokens.tryEmit(IssuedTokenEvent(hostID, accessToken))
            }
        }
    }

    private val syncProgressListener = object : SyncProgressListener {
        override fun onSyncProgress(hostID: String, localSeq: Long, targetSeq: Long) {
            _state.update { cur ->
                val updatedHosts = cur.snapshot.hosts.map { hs ->
                    if (hs.host.id == hostID) {
                        hs.copy(syncLocalSeq = localSeq, syncTargetSeq = targetSeq)
                    } else {
                        hs
                    }
                }
                cur.copy(snapshot = cur.snapshot.copy(hosts = updatedHosts))
            }
        }
    }

    private val bridge: Bridge = bridgeFactory(eventListener).apply {
        setPhaseListener(phaseListener)
        setTokenListener(tokenListener)
        setSyncProgressListener(syncProgressListener)
        _state.update { it.copy(schemaVersion = runCatching { schemaVersion() }.getOrDefault(ProtocolConstants.SCHEMA_VERSION)) }
    }

    override suspend fun restoreHosts(records: List<StoredHostRecord>) {
        withContext(ioDispatcher) {
            records.forEach { rec ->
                runCatching {
                    val hostJson = ProtocolJson.encodeToString(rec.host)
                    bridge.addLocalOrSSHHostJSON(hostJson, rec.token)
                }
            }
            refreshSnapshotInternal()
        }
    }

    override suspend fun registerAndConnectPairing(bundleJson: String): Result<HostInfo> =
        withContext(ioDispatcher) {
            runCatching {
                val hostJson = bridge.registerPairingJSON(bundleJson)
                val host = ProtocolJson.decodeFromString<HostInfo>(hostJson)
                refreshSnapshotInternal()
                bridge.connectHost(host.id)
                refreshSnapshotInternal()
                val updated = _state.value.snapshot.hosts.firstOrNull { it.host.id == host.id }?.host ?: host
                updated
            }
        }

    override suspend fun connectHost(hostId: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                bridge.connectHost(hostId)
                refreshSnapshotInternal()
            }
        }

    override suspend fun disconnectHost(hostId: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                bridge.disconnectHost(hostId)
                refreshSnapshotInternal()
            }
        }

    override suspend fun removeHost(hostId: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                runCatching { bridge.disconnectHost(hostId) }
                bridge.removeHost(hostId)
                refreshSnapshotInternal()
                _state.update { cur ->
                    cur.copy(
                        snapshot = cur.snapshot.copy(
                            hosts = cur.snapshot.hosts.filterNot { it.host.id == hostId },
                        ),
                    )
                }
            }
        }

    override suspend fun refreshSnapshot(): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching { refreshSnapshotInternal() }
        }

    override suspend fun fetchSessionDigest(hostId: String, sessionId: String): Result<SessionDigest> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = bridge.getSessionDigestJSON(hostId, sessionId)
                val digest = ProtocolJson.decodeFromString<SessionDigest>(raw)
                _state.update { cur ->
                    cur.copy(digests = cur.digests + (sessionId to digest))
                }
                digest
            }
        }

    override suspend fun startTurn(
        hostId: String,
        sessionId: String,
        prompt: String,
        clientMsgId: String,
    ): Result<String> =
        withContext(ioDispatcher) {
            runCatching {
                val resolvedId = bridge.startTurnWithID(hostId, sessionId, prompt, clientMsgId)
                refreshSnapshotInternal()
                resolvedId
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
                val resolvedId = bridge.steerTurnWithID(hostId, sessionId, turnId, instruction, clientMsgId)
                refreshSnapshotInternal()
                resolvedId
            }
        }

    override suspend fun retryOptimistic(clientMsgId: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                bridge.retryOptimistic(clientMsgId)
                refreshSnapshotInternal()
            }
        }

    override suspend fun dismissOptimistic(clientMsgId: String): Boolean =
        withContext(ioDispatcher) {
            val removed = runCatching { bridge.dismissOptimistic(clientMsgId) }.getOrDefault(false)
            if (removed) {
                refreshSnapshotInternal()
            }
            removed
        }

    override suspend fun cancelTurn(hostId: String, sessionId: String, turnId: String): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                bridge.cancelTurn(hostId, sessionId, turnId)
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
                bridge.respondApproval(hostId, sessionId, approvalId, decision, note)
                refreshSnapshotInternal()
            }
        }

    override suspend fun openProject(hostId: String, rootPath: String): Result<Project> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = bridge.openProjectJSON(hostId, rootPath)
                val project = ProtocolJson.decodeFromString<Project>(raw)
                refreshSnapshotInternal()
                project
            }
        }

    override suspend fun listWorktrees(hostId: String, projectId: String): Result<List<WorktreeInfo>> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = bridge.listWorktreesJSON(hostId, projectId)
                ProtocolJson.decodeFromString<List<WorktreeInfo>>(raw)
            }
        }

    override suspend fun createWorktree(
        hostId: String,
        projectId: String,
        branch: String,
        baseBranch: String,
    ): Result<WorktreeInfo> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = bridge.createWorktreeJSON(hostId, projectId, branch, baseBranch)
                val worktree = ProtocolJson.decodeFromString<WorktreeInfo>(raw)
                refreshSnapshotInternal()
                worktree
            }
        }

    override suspend fun diffWorktree(hostId: String, worktreeId: String): Result<DiffUpdatedPayload> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = bridge.diffWorktreeJSON(hostId, worktreeId)
                ProtocolJson.decodeFromString<DiffUpdatedPayload>(raw)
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
                val raw = bridge.mergeWorktreeJSON(
                    hostId,
                    projectId,
                    worktreeId,
                    sourceBranch,
                    targetBranch,
                    strategy,
                    commitMessage,
                )
                refreshSnapshotInternal()
                raw
            }
        }

    override suspend fun removeWorktree(
        hostId: String,
        projectId: String,
        worktreeId: String,
        force: Boolean,
    ): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                bridge.removeWorktree(hostId, projectId, worktreeId, force)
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
                val raw = bridge.createSessionJSON(
                    hostId,
                    projectId,
                    worktreeId,
                    title,
                    harness,
                    model,
                    accessMode,
                    createWorktree,
                )
                val session = ProtocolJson.decodeFromString<Session>(raw)
                refreshSnapshotInternal()
                session
            }
        }

    override suspend fun forkSession(
        hostId: String,
        sessionId: String,
        title: String,
        worktreeId: String,
        targetHarness: String,
        targetModel: String,
        createWorktree: Boolean,
    ): Result<Session> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = bridge.forkSessionJSON(
                    hostId,
                    sessionId,
                    title,
                    worktreeId,
                    targetHarness,
                    targetModel,
                    createWorktree,
                )
                val session = ProtocolJson.decodeFromString<Session>(raw)
                refreshSnapshotInternal()
                session
            }
        }

    override suspend fun setSessionHarness(
        hostId: String,
        sessionId: String,
        harness: String,
        model: String,
    ): Result<Session> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = bridge.setSessionHarnessJSON(hostId, sessionId, harness, model)
                val session = ProtocolJson.decodeFromString<Session>(raw)
                refreshSnapshotInternal()
                session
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
                val raw = bridge.moveSessionWorktreeJSON(
                    hostId,
                    sessionId,
                    worktreeId,
                    branch,
                    baseBranch,
                    createWorktree,
                )
                val session = ProtocolJson.decodeFromString<Session>(raw)
                refreshSnapshotInternal()
                session
            }
        }

    override suspend fun mergeBackSession(
        hostId: String,
        childSessionId: String,
        note: String,
        startTurn: Boolean,
    ): Result<MergeBackSessionResult> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = bridge.mergeBackSessionJSON(hostId, childSessionId, note, startTurn)
                val result = ProtocolJson.decodeFromString<MergeBackSessionResult>(raw)
                refreshSnapshotInternal()
                result
            }
        }

    override suspend fun previewSessionHandoff(
        hostId: String,
        sessionId: String,
        targetHarness: String,
    ): Result<ContextHandoffPacket> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = bridge.previewSessionHandoffJSON(hostId, sessionId, targetHarness)
                ProtocolJson.decodeFromString<ContextHandoffPacket>(raw)
            }
        }

    override suspend fun listChildSessions(
        hostId: String,
        parentSessionId: String,
        includeArchived: Boolean,
    ): Result<List<Session>> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = bridge.listChildSessionsJSON(hostId, parentSessionId, includeArchived)
                ProtocolJson.decodeFromString<List<Session>>(raw)
            }
        }

    override suspend fun renameSession(
        hostId: String,
        sessionId: String,
        title: String,
    ): Result<Session> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = bridge.renameSessionJSON(hostId, sessionId, title)
                val session = ProtocolJson.decodeFromString<Session>(raw)
                refreshSnapshotInternal()
                session
            }
        }

    override suspend fun archiveSession(
        hostId: String,
        sessionId: String,
        archived: Boolean,
    ): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                bridge.archiveSession(hostId, sessionId, archived)
                refreshSnapshotInternal()
            }
        }

    override suspend fun setSessionModel(
        hostId: String,
        sessionId: String,
        model: String,
    ): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                bridge.setSessionModel(hostId, sessionId, model)
                refreshSnapshotInternal()
            }
        }

    override suspend fun setSessionAccessMode(
        hostId: String,
        sessionId: String,
        mode: String,
    ): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                bridge.setSessionAccessMode(hostId, sessionId, mode)
                refreshSnapshotInternal()
            }
        }

    override suspend fun submitAnnotationsJSON(
        hostId: String,
        paramsJson: String,
    ): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                bridge.submitAnnotationsJSON(hostId, paramsJson)
                refreshSnapshotInternal()
            }
        }

    override suspend fun listMemories(
        hostId: String,
        projectId: String,
        sessionId: String,
        scope: String,
    ): Result<List<MemoryRecord>> =
        withContext(ioDispatcher) {
            runCatching {
                val raw = bridge.listMemoriesJSON(hostId, projectId, sessionId, scope)
                ProtocolJson.decodeFromString<List<MemoryRecord>>(raw)
            }
        }

    override suspend fun upsertMemoryJSON(
        hostId: String,
        paramsJson: String,
    ): Result<Unit> =
        withContext(ioDispatcher) {
            runCatching {
                bridge.upsertMemoryJSON(hostId, paramsJson)
            }
        }

    override fun setLocale(localeTag: String) {
        runCatching { bridge.setLocale(localeTag) }
    }

    override fun parsePairingPreview(rawJson: String): Result<PairingBundle> =
        runCatching {
            bridge.parsePairingPreviewJSON(rawJson)
            val bundle = ProtocolJson.decodeFromString<PairingBundle>(rawJson)
            require(bundle.schemaVersion == ProtocolConstants.SCHEMA_VERSION) {
                "Unsupported schema_version: ${bundle.schemaVersion}"
            }
            require(bundle.hostName.isNotBlank() && (bundle.hasDirectWss || bundle.hasRelayFallback)) {
                "PairingBundle requires host_name and wss_url or relay endpoint"
            }
            bundle
        }

    override fun close() {
        runCatching { bridge.close() }
    }

    private fun refreshSnapshotSyncSafe() {
        runCatching { refreshSnapshotInternal() }
    }

    private fun refreshSnapshotInternal() {
        val raw = bridge.snapshotJSON()
        val snap = ProtocolJson.decodeFromString<StateSnapshot>(raw)
        val digests = buildDigestsFromSnapshot(snap)
        _state.update { cur ->
            cur.copy(
                snapshot = snap,
                digests = digests,
            )
        }
    }

    private fun parseErrArgs(errArgsJSON: String): Map<String, String> {
        if (errArgsJSON.isBlank()) return emptyMap()
        return runCatching {
            ProtocolJson.decodeFromString<Map<String, String>>(errArgsJSON)
        }.getOrDefault(emptyMap())
    }
}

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

    private val archivedSessionIds = mutableSetOf<String>()
    private val demoMemories = mutableListOf<MemoryRecord>()

    override suspend fun restoreHosts(records: List<StoredHostRecord>) = Unit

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
        _issuedTokens.tryEmit(IssuedTokenEvent(hostId, "skn_demo_tok_${UUID.randomUUID().toString().take(12)}"))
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

    override suspend fun startTurn(
        hostId: String,
        sessionId: String,
        prompt: String,
        clientMsgId: String,
    ): Result<String> = runCatching {
        val msgId = clientMsgId.ifBlank { "cmsg-${UUID.randomUUID().toString().take(8)}" }
        val now = Instant.now().toString()
        _state.update { cur ->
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
            val nextTl = tl.copy(messages = tl.messages + newMsg + replyMsg)
            val nextSnap = cur.snapshot.copy(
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
        val msgId = clientMsgId.ifBlank { "cmsg-${UUID.randomUUID().toString().take(8)}" }
        val now = Instant.now().toString()
        _state.update { cur ->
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
                timelines = cur.snapshot.timelines + (sessionId to nextTl),
            )
            cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
        }
        msgId
    }

    override suspend fun retryOptimistic(clientMsgId: String): Result<Unit> = runCatching {
        val now = Instant.now().toString()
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

    override suspend fun openProject(hostId: String, rootPath: String): Result<Project> = runCatching {
        val trimmed = rootPath.trim()
        require(trimmed.isNotEmpty()) { "rootPath is required" }
        val existing = _state.value.snapshot.projects.firstOrNull {
            it.hostId == hostId && it.rootPath == trimmed
        }
        if (existing != null) return@runCatching existing
        val now = Instant.now().toString()
        val name = trimmed.trimEnd('/', '\\').substringAfterLast('/').substringAfterLast('\\').ifBlank { "project" }
        val project = Project(
            id = "proj-demo-${UUID.randomUUID().toString().take(8)}",
            hostId = hostId,
            name = name,
            rootPath = trimmed,
            defaultBranch = "main",
            createdAt = now,
            updatedAt = now,
        )
        _state.update { cur ->
            cur.copy(snapshot = cur.snapshot.copy(projects = cur.snapshot.projects + project))
        }
        project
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
        val suffix = UUID.randomUUID().toString().take(6)
        val resolvedBranch = branch.trim().ifEmpty { "skein/$suffix" }
        val wt = WorktreeInfo(
            id = "wt-demo-$suffix",
            projectId = projectId,
            name = resolvedBranch,
            path = "/srv/worktrees/$resolvedBranch",
            branch = resolvedBranch,
            baseBranch = baseBranch.trim().ifEmpty { "main" },
            updatedAt = Instant.now().toString(),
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
        val suffix = UUID.randomUUID().toString().take(8)
        val resolvedWtId = when {
            worktreeId.isNotBlank() -> worktreeId
            createWorktree -> createWorktree(hostId, projectId).getOrThrow().id
            else -> ""
        }
        val now = Instant.now().toString()
        val session = Session(
            id = "sess-demo-$suffix",
            projectId = projectId,
            worktreeId = resolvedWtId,
            hostId = hostId,
            title = title.ifBlank { "New Session" },
            harness = harness.trim().ifEmpty { "codex" },
            model = model,
            accessMode = accessMode.trim().ifEmpty { "ask" },
            status = ProtocolConstants.SESSION_IDLE,
            capabilities = Capabilities(
                canSteer = true,
                canFork = true,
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

    override suspend fun forkSession(
        hostId: String,
        sessionId: String,
        title: String,
        worktreeId: String,
        targetHarness: String,
        targetModel: String,
        createWorktree: Boolean,
    ): Result<Session> = runCatching {
        val parent = _state.value.snapshot.sessions[sessionId] ?: error("Unknown demo session $sessionId")
        val suffix = UUID.randomUUID().toString().take(8)
        val resolvedWtId = when {
            worktreeId.isNotBlank() -> worktreeId
            createWorktree -> createWorktree(hostId.ifBlank { parent.hostId }, parent.projectId).getOrThrow().id
            else -> parent.worktreeId
        }
        val now = Instant.now().toString()
        val child = parent.copy(
            id = "sess-fork-$suffix",
            worktreeId = resolvedWtId,
            parentSessionId = parent.id,
            title = title.ifBlank { "${parent.title} (fork)" },
            harness = targetHarness.trim().ifEmpty { parent.harness },
            model = targetModel.ifBlank { parent.model },
            status = ProtocolConstants.SESSION_IDLE,
            unreadApprovals = 0,
            createdAt = now,
            updatedAt = now,
        )
        _state.update { cur ->
            val nextSnap = cur.snapshot.copy(
                sessions = cur.snapshot.sessions + (child.id to child),
                timelines = cur.snapshot.timelines + (child.id to SessionTimeline(sessionId = child.id)),
            )
            cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
        }
        child
    }

    override suspend fun setSessionHarness(
        hostId: String,
        sessionId: String,
        harness: String,
        model: String,
    ): Result<Session> = runCatching {
        val existing = _state.value.snapshot.sessions[sessionId] ?: error("Unknown demo session $sessionId")
        val updated = existing.copy(
            harness = harness.trim().ifEmpty { existing.harness },
            model = model.ifBlank { existing.model },
            updatedAt = Instant.now().toString(),
        )
        _state.update { cur ->
            val nextSnap = cur.snapshot.copy(sessions = cur.snapshot.sessions + (sessionId to updated))
            cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
        }
        updated
    }

    override suspend fun moveSessionWorktree(
        hostId: String,
        sessionId: String,
        worktreeId: String,
        branch: String,
        baseBranch: String,
        createWorktree: Boolean,
    ): Result<Session> = runCatching {
        val existing = _state.value.snapshot.sessions[sessionId] ?: error("Unknown demo session $sessionId")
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
        val updated = existing.copy(worktreeId = resolvedWtId, updatedAt = Instant.now().toString())
        _state.update { cur ->
            val nextSnap = cur.snapshot.copy(sessions = cur.snapshot.sessions + (sessionId to updated))
            cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
        }
        updated
    }

    override suspend fun mergeBackSession(
        hostId: String,
        childSessionId: String,
        note: String,
        startTurn: Boolean,
    ): Result<MergeBackSessionResult> = runCatching {
        val child = _state.value.snapshot.sessions[childSessionId] ?: error("Unknown demo session $childSessionId")
        val parentId = child.parentSessionId.ifBlank { error("Session $childSessionId has no parent") }
        val parent = _state.value.snapshot.sessions[parentId]
        val handoff = ContextHandoffPacket(
            sourceSessionId = child.id,
            sourceHarness = child.harness,
            targetHarness = parent?.harness ?: child.harness,
            mode = "merge_back",
            tokenCap = 4000,
            estimatedTokens = 128,
            includedItems = 1,
            promptText = note.ifBlank { "Merged findings from ${child.title}" },
            generatedAt = Instant.now().toString(),
        )
        MergeBackSessionResult(
            parentSessionId = parentId,
            childSessionId = child.id,
            handoff = handoff,
            turnId = if (startTurn) "turn-mb-${UUID.randomUUID().toString().take(8)}" else "",
            queuedForNextTurn = !startTurn,
        )
    }

    override suspend fun previewSessionHandoff(
        hostId: String,
        sessionId: String,
        targetHarness: String,
    ): Result<ContextHandoffPacket> = runCatching {
        val sess = _state.value.snapshot.sessions[sessionId] ?: error("Unknown demo session $sessionId")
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
            generatedAt = Instant.now().toString(),
        )
    }

    override suspend fun listChildSessions(
        hostId: String,
        parentSessionId: String,
        includeArchived: Boolean,
    ): Result<List<Session>> = runCatching {
        _state.value.snapshot.sessions.values.filter { sess ->
            sess.parentSessionId == parentSessionId &&
                (hostId.isBlank() || sess.hostId == hostId) &&
                (includeArchived || sess.id !in archivedSessionIds)
        }
    }

    override suspend fun renameSession(
        hostId: String,
        sessionId: String,
        title: String,
    ): Result<Session> = runCatching {
        val existing = _state.value.snapshot.sessions[sessionId] ?: error("Unknown demo session $sessionId")
        val updated = existing.copy(title = title, updatedAt = Instant.now().toString())
        _state.update { cur ->
            val nextSnap = cur.snapshot.copy(sessions = cur.snapshot.sessions + (sessionId to updated))
            cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
        }
        updated
    }

    override suspend fun archiveSession(
        hostId: String,
        sessionId: String,
        archived: Boolean,
    ): Result<Unit> = runCatching {
        if (archived) {
            archivedSessionIds += sessionId
        } else {
            archivedSessionIds -= sessionId
        }
    }

    override suspend fun setSessionModel(
        hostId: String,
        sessionId: String,
        model: String,
    ): Result<Unit> = runCatching {
        val existing = _state.value.snapshot.sessions[sessionId] ?: error("Unknown demo session $sessionId")
        val updated = existing.copy(model = model, updatedAt = Instant.now().toString())
        _state.update { cur ->
            val nextSnap = cur.snapshot.copy(sessions = cur.snapshot.sessions + (sessionId to updated))
            cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
        }
    }

    override suspend fun setSessionAccessMode(
        hostId: String,
        sessionId: String,
        mode: String,
    ): Result<Unit> = runCatching {
        val existing = _state.value.snapshot.sessions[sessionId] ?: error("Unknown demo session $sessionId")
        val updated = existing.copy(
            accessMode = mode.trim().ifEmpty { existing.accessMode },
            updatedAt = Instant.now().toString(),
        )
        _state.update { cur ->
            val nextSnap = cur.snapshot.copy(sessions = cur.snapshot.sessions + (sessionId to updated))
            cur.copy(snapshot = nextSnap, digests = buildDigestsFromSnapshot(nextSnap))
        }
    }

    override suspend fun submitAnnotationsJSON(
        hostId: String,
        paramsJson: String,
    ): Result<Unit> = runCatching {
        ProtocolJson.parseToJsonElement(paramsJson).jsonObject
    }

    override suspend fun listMemories(
        hostId: String,
        projectId: String,
        sessionId: String,
        scope: String,
    ): Result<List<MemoryRecord>> = runCatching {
        demoMemories.filter { mem ->
            (projectId.isBlank() || mem.projectId == projectId) &&
                (sessionId.isBlank() || mem.sessionId == sessionId) &&
                (scope.isBlank() || mem.scope == scope)
        }
    }

    override suspend fun upsertMemoryJSON(
        hostId: String,
        paramsJson: String,
    ): Result<Unit> = runCatching {
        val obj = ProtocolJson.parseToJsonElement(paramsJson).jsonObject
        val projectId = obj["project_id"]?.jsonPrimitive?.contentOrNull.orEmpty()
        val sessionId = obj["session_id"]?.jsonPrimitive?.contentOrNull.orEmpty()
        val scope = obj["scope"]?.jsonPrimitive?.contentOrNull.orEmpty().ifBlank { "project" }
        val key = obj["key"]?.jsonPrimitive?.contentOrNull.orEmpty()
        val content = obj["content"]?.jsonPrimitive?.contentOrNull.orEmpty()
        val tags = (obj["tags"] as? JsonArray)?.mapNotNull { it.jsonPrimitive.contentOrNull } ?: emptyList()
        val existingIdx = demoMemories.indexOfFirst {
            it.projectId == projectId && it.sessionId == sessionId && it.scope == scope && it.key == key
        }
        val record = MemoryRecord(
            id = if (existingIdx >= 0) demoMemories[existingIdx].id else "mem-demo-${UUID.randomUUID().toString().take(8)}",
            projectId = projectId,
            sessionId = sessionId,
            scope = scope,
            key = key,
            content = content,
            tags = tags,
            updatedAt = Instant.now().toString(),
        )
        if (existingIdx >= 0) {
            demoMemories[existingIdx] = record
        } else {
            demoMemories += record
        }
    }

    override fun setLocale(localeTag: String) = Unit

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
        private fun initialDemoState(): ClientBridgeState {
            val labHost = HostInfo(
                id = "host-lab-gpu-01",
                name = "lab-gpu-01",
                mode = ProtocolConstants.TRANSPORT_WSS,
                address = "wss://100.84.12.9:49280/ws",
                relayUrl = "wss://relay.skein.example.net/v1/route",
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
                address = "wss://relay.skein.example.net/v1/route",
                relayUrl = "wss://relay.skein.example.net/v1/route",
                relayRouteId = "rt_3a7c9e2b1d4f6082",
                hostPublicKeyX25519 = "MC4CAQAwBQYDK2VuBCIEIAbCdEfGhIjKlMnOpQrStUvWxYz01234",
                connected = true,
                daemonVersion = "0.1.0",
                zeroTelemetry = true,
            )

            val hostStates = listOf(
                HostState(
                    host = labHost,
                    activeMode = ProtocolConstants.TRANSPORT_WSS,
                    phase = ProtocolConstants.PHASE_LIVE,
                    syncLocalSeq = 148L,
                    syncTargetSeq = 148L,
                    harnesses = listOf(
                        HarnessInfo(
                            kind = "omp",
                            displayName = "Oh-My-Pi",
                            available = true,
                            version = "19.2.0",
                            capabilities = Capabilities(
                                canSteer = true,
                                canFork = true,
                                canResume = true,
                                supportsThinking = true,
                                supportsApprovals = true,
                                supportsModelSwitch = true,
                                supportsCancel = true,
                            ),
                        ),
                        HarnessInfo(
                            kind = "opencode",
                            displayName = "OpenCode",
                            available = true,
                            version = "0.3.12",
                            capabilities = Capabilities(
                                canSteer = false,
                                canFork = true,
                                canResume = true,
                                supportsThinking = true,
                                supportsApprovals = true,
                                supportsModelSwitch = true,
                                supportsCancel = true,
                            ),
                        ),
                    ),
                ),
                HostState(
                    host = devboxHost,
                    activeMode = ProtocolConstants.TRANSPORT_RELAY,
                    phase = ProtocolConstants.PHASE_LIVE,
                    syncLocalSeq = 104L,
                    syncTargetSeq = 104L,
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

            val sessPinning = Session(
                id = "sess-ssh-pinning",
                projectId = "proj-skein",
                worktreeId = "wt-auth",
                hostId = "host-devbox",
                title = "SSH keepalive & Ed25519 pinning",
                harness = "omp",
                model = "claude-sonnet-4",
                accessMode = "ask",
                status = ProtocolConstants.SESSION_WAITING_APPROVAL,
                capabilities = Capabilities(
                    canSteer = true,
                    canFork = true,
                    canResume = true,
                    supportsThinking = true,
                    supportsApprovals = true,
                    supportsModelSwitch = true,
                    supportsCancel = true,
                ),
                lastSeq = 104L,
                unreadApprovals = 1,
                additions = 138,
                deletions = 7,
                updatedAt = "2026-12-03T03:45:04Z",
            )
            val sessTrain = Session(
                id = "sess-eval-export",
                projectId = "proj-trainer",
                worktreeId = "wt-eval",
                hostId = "host-lab-gpu-01",
                title = "Export quantized checkpoint metrics",
                harness = "opencode",
                model = "gpt-5-codex",
                accessMode = "auto_edit",
                status = ProtocolConstants.SESSION_RUNNING,
                capabilities = Capabilities(
                    canSteer = false,
                    canFork = true,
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
                updatedAt = "2026-12-03T03:44:20Z",
            )
            val sessIdle = Session(
                id = "sess-relay-bench",
                projectId = "proj-skein",
                worktreeId = "wt-relay",
                hostId = "host-lab-gpu-01",
                title = "X25519 relay frame benchmark",
                harness = "agy",
                model = "gemini-2.5-pro",
                accessMode = "ask",
                status = ProtocolConstants.SESSION_IDLE,
                capabilities = Capabilities(
                    canSteer = true,
                    canFork = false,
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
                updatedAt = "2026-12-03T03:10:00Z",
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
            )

            val tlPinning = SessionTimeline(
                sessionId = "sess-ssh-pinning",
                messages = listOf(
                    TimelineMessage(
                        id = "turn-01-101",
                        seq = 101L,
                        turnId = "turn-01",
                        role = ProtocolConstants.ROLE_USER,
                        content = "Add Ed25519 SHA-256 fingerprint pinning and SSH keepalive loop.",
                        timestamp = "2026-12-03T03:45:00Z",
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
                        entryId = "wl-01",
                        kind = "edit",
                        title = "Edited ssh.go & tls.go",
                        filePaths = listOf("internal/transport/ssh.go", "internal/transport/tls.go"),
                        additions = 138,
                        deletions = 7,
                        status = "done",
                    ),
                ),
                toolCalls = listOf(
                    ToolCallState(
                        toolCallId = "tc-edit-01",
                        seq = 103L,
                        turnId = "turn-01",
                        name = "apply_patch",
                        kind = "edit",
                        locations = listOf(FileLocation("internal/transport/ssh.go", startLine = 42)),
                        additions = 138,
                        deletions = 7,
                        status = "done",
                    ),
                    ToolCallState(
                        toolCallId = "tc-test-01",
                        seq = 104L,
                        turnId = "turn-01",
                        name = "run_tests",
                        kind = "execute",
                        locations = listOf(FileLocation("internal/transport/wss_pairing_test.go", startLine = 18)),
                        status = "running",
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
            )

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
                    ),
                    TimelineMessage(
                        id = "msg-eval-2",
                        seq = 148L,
                        turnId = "turn-eval",
                        role = ProtocolConstants.ROLE_ASSISTANT,
                        content = "Streaming calibration shards to `/data/ml/trainer/out/fp8.parquet`...",
                        streaming = true,
                        timestamp = "2026-12-03T03:44:20Z",
                    ),
                ),
                toolCalls = listOf(
                    ToolCallState(
                        toolCallId = "tc-eval-1",
                        seq = 147L,
                        turnId = "turn-eval",
                        name = "export_parquet",
                        kind = "execute",
                        locations = listOf(FileLocation("eval/export.py", startLine = 84)),
                        status = "running",
                    ),
                ),
            )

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

            val snap = StateSnapshot(
                hosts = hostStates,
                projects = projects,
                sessions = mapOf(
                    sessPinning.id to sessPinning,
                    sessTrain.id to sessTrain,
                    sessIdle.id to sessIdle,
                ),
                timelines = mapOf(
                    tlPinning.sessionId to tlPinning,
                    tlEval.sessionId to tlEval,
                    tlIdle.sessionId to tlIdle,
                ),
                approvals = mapOf(
                    sessPinning.id to listOf(appr1),
                ),
            )
            return ClientBridgeState(
                snapshot = snap,
                digests = buildDigestsFromSnapshot(snap),
                schemaVersion = ProtocolConstants.SCHEMA_VERSION,
            )
        }
    }
}

internal fun buildDigestsFromSnapshot(snap: StateSnapshot): Map<String, SessionDigest> =
    snap.sessions.mapValues { (sid, sess) ->
        val tl = snap.timelines[sid]
        val lastMsg = tl?.messages?.lastOrNull()?.content.orEmpty()
            .lineSequence()
            .firstOrNull { it.isNotBlank() }
            ?.take(96)
            .orEmpty()
        val activeTool = tl?.toolCalls?.lastOrNull { it.status == "running" }?.name.orEmpty()
        val pendingAppr = snap.approvals[sid]?.firstOrNull()
        SessionDigest(
            sessionId = sid,
            lastSeq = sess.lastSeq,
            status = sess.status,
            title = sess.title,
            summary = lastMsg,
            activeTool = activeTool,
            pendingApproval = pendingAppr,
            additions = sess.additions,
            deletions = sess.deletions,
            updatedAt = sess.updatedAt,
        )
    }
