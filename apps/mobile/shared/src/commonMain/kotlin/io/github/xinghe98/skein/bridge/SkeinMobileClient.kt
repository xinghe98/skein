package io.github.xinghe98.skein.bridge

import io.github.xinghe98.skein.platform.IsoTimeParser
import io.github.xinghe98.skein.platform.decodeBase64Strict
import io.github.xinghe98.skein.protocol.ActivitySummary
import io.github.xinghe98.skein.protocol.ActivitySummaryFallback
import io.github.xinghe98.skein.protocol.AppUpdateCheckResult
import io.github.xinghe98.skein.protocol.AppUpdateDownloadState
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.AttentionBucketsDto
import io.github.xinghe98.skein.protocol.BranchRef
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
import io.github.xinghe98.skein.protocol.ParsedDiffHunk
import io.github.xinghe98.skein.protocol.ParsedDiffLine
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
import io.github.xinghe98.skein.protocol.SendTurnResult
import io.github.xinghe98.skein.protocol.RankedFileCandidateDto
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import io.github.xinghe98.skein.protocol.SidebarGroup
import io.github.xinghe98.skein.protocol.SidebarGroupingFallback
import io.github.xinghe98.skein.protocol.SlashCommand
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.TimelineRenderItemDto
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineMessage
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
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.emptyFlow
import kotlinx.serialization.Serializable
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.JsonObject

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
    val liveActivitySnapshot: LiveActivitySnapshotDto? = null,
    val precomputedGroupedSessions: Map<Pair<SessionGroupMode, SessionSortOrder>, List<SidebarGroup>> = emptyMap(),
    val partial: Boolean = false,
    val changedSessionIds: Set<String> = emptySet(),
)

internal data class PartialBridgeMerge(
    val snapshot: StateSnapshot,
    val needsFullTimelineBackfill: Boolean,
)

internal data class DecodedSnapshotDelta(
    val partial: Boolean,
    val revsJson: String,
    val snapshot: StateSnapshot,
    val changedSessionIds: Set<String> = emptySet(),
)

@Serializable
private data class RawSnapshotDeltaEnvelope(
    val partial: Boolean,
    val revs: JsonObject? = null,
    val snapshot: StateSnapshot,
    val changed: List<String> = emptyList(),
)

internal fun decodeSnapshotDeltaEnvelope(raw: String): DecodedSnapshotDelta {
    val env = ProtocolJson.decodeFromString<RawSnapshotDeltaEnvelope>(raw)
    return DecodedSnapshotDelta(
        partial = env.partial,
        revsJson = env.revs?.toString() ?: "{}",
        snapshot = env.snapshot,
        changedSessionIds = env.changed.toSet(),
    )
}

internal fun parsePairingPreviewBundleJson(rawJson: String): Result<PairingBundle> = runCatching {
    val bundle = ProtocolJson.decodeFromString<PairingBundle>(rawJson)
    require(bundle.schemaVersion == ProtocolConstants.SCHEMA_VERSION) {
        "Unsupported schema_version: ${bundle.schemaVersion}"
    }
    require(bundle.hostName.isNotBlank() && (bundle.hasDirectWss || bundle.hasRelayFallback)) {
        "PairingBundle requires host_name and wss_url or relay endpoint"
    }
    bundle
}

/**
 * Cross-platform abstraction over Go `pkg/mobile` Bridge
 * (Android gomobile AAR / iOS XCFramework Swift bridge / Demo preview).
 */
interface SkeinMobileClient {
    val state: StateFlow<ClientBridgeState>
    val issuedTokens: Flow<IssuedTokenEvent>
    val securityAlerts: Flow<SecurityAlertEvent>
    val ptyOutput: Flow<PtyOutputEvent> get() = emptyFlow()
    val ptyClosed: Flow<PtyClosedEvent> get() = emptyFlow()

    /**
     * Hints the active sidebar grouping/sorting tuple so native bridge clients can precompute
     * [ClientBridgeState.precomputedGroupedSessions] off the main UI thread during snapshot updates.
     */
    fun setPreferredSessionGrouping(
        groupMode: SessionGroupMode,
        sortOrder: SessionSortOrder,
    ) = Unit

    suspend fun restoreHosts(records: List<StoredHostRecord>)
    suspend fun registerAndConnectPairing(bundleJson: String): Result<HostInfo>
    suspend fun hydrateHostWorkspace(hostId: String): Result<Unit> = Result.success(Unit)
    suspend fun hydrateSessionTimeline(hostId: String, sessionId: String): Result<Unit> = Result.success(Unit)
    suspend fun addHostManually(host: HostInfo, token: String, initialSeq: Long = 0L): Result<HostInfo> =
        Result.failure(UnsupportedOperationException("addHostManually is not implemented"))
    suspend fun connectHost(hostId: String): Result<Unit>
    suspend fun disconnectHost(hostId: String): Result<Unit>
    suspend fun resumeConnections(): Result<Unit> = Result.success(Unit)
    suspend fun removeHost(hostId: String): Result<Unit>
    suspend fun refreshSnapshot(): Result<Unit>
    suspend fun fetchSessionDigest(hostId: String, sessionId: String): Result<SessionDigest>
    suspend fun sessionActivitySummary(sessionId: String): Result<ActivitySummary> =
        Result.success(
            state.value.snapshot.timelines[sessionId.trim()]?.let(ActivitySummaryFallback::resolve)
                ?: ActivitySummary(),
        )

    fun groupedSessions(
        groupMode: SessionGroupMode = SessionGroupMode.PROJECTS,
        sortOrder: SessionSortOrder = SessionSortOrder.UPDATED,
        query: String = "",
    ): List<SidebarGroup> =
        SidebarGroupingFallback.groupSessions(
            snap = state.value.snapshot,
            mode = groupMode,
            sortOrder = sortOrder,
            query = query,
        )

    suspend fun groupedSessionsJSON(
        groupMode: String,
        sortOrder: String,
        query: String = "",
    ): String =
        io.github.xinghe98.skein.protocol.ProtocolJson.encodeToString(
            groupedSessions(
                groupMode = SessionGroupMode.fromWireValue(groupMode),
                sortOrder = SessionSortOrder.fromWireValue(sortOrder),
                query = query,
            ),
        )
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

    suspend fun respondQuestion(
        hostId: String,
        sessionId: String,
        approvalId: String,
        answers: List<QuestionAnswer>,
        cancelled: Boolean = false,
    ): Result<Unit> =
        respondApproval(
            hostId = hostId,
            sessionId = sessionId,
            approvalId = approvalId,
            decision = if (cancelled) ProtocolConstants.DECISION_DENY else ProtocolConstants.DECISION_ANSWER,
            note = "",
        )

    suspend fun openProject(hostId: String, rootPath: String): Result<Project> =
        Result.failure(UnsupportedOperationException("openProject is not implemented"))

    suspend fun browseProjectDirs(
        hostId: String,
        path: String = "",
        includeHidden: Boolean = false,
        query: String = "",
        limit: Int = 300,
    ): Result<BrowseProjectDirsResult> =
        Result.failure(UnsupportedOperationException("browseProjectDirs is not implemented"))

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

    suspend fun previewSessionHandoff(
        hostId: String,
        sessionId: String,
        targetHarness: String = "",
    ): Result<ContextHandoffPacket> =
        Result.failure(UnsupportedOperationException("previewSessionHandoff is not implemented"))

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

    suspend fun sleepSession(
        hostId: String,
        sessionId: String,
    ): Result<Session> =
        Result.failure(UnsupportedOperationException("sleepSession is not implemented"))

    suspend fun setSessionState(
        hostId: String,
        sessionId: String,
        unread: Boolean? = null,
        muted: Boolean? = null,
        pinned: Boolean? = null,
    ): Result<Session> =
        Result.failure(UnsupportedOperationException("setSessionState is not implemented"))

    suspend fun deleteSession(
        hostId: String,
        sessionId: String,
    ): Result<Unit> =
        Result.failure(UnsupportedOperationException("deleteSession is not implemented"))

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

    suspend fun deleteMemory(
        hostId: String,
        projectId: String,
        scope: String,
        key: String,
    ): Result<Unit> =
        Result.failure(UnsupportedOperationException("deleteMemory is not implemented"))

    suspend fun listWorkspaceArtifacts(
        hostId: String,
        projectId: String = "",
        worktreeId: String = "",
        query: String = "",
        category: String = "",
        limit: Int = 0,
    ): Result<WorkspaceArtifactsResult> =
        Result.failure(UnsupportedOperationException("listWorkspaceArtifacts is not implemented"))

    suspend fun readWorkspaceFileChunk(
        hostId: String,
        projectId: String = "",
        worktreeId: String = "",
        filePath: String,
        offset: Long = 0L,
        maxBytes: Int = 262_144,
    ): Result<WorkspaceReadFileResult> =
        Result.failure(UnsupportedOperationException("readWorkspaceFileChunk is not implemented"))

    suspend fun readWorkspaceFileAll(
        hostId: String,
        projectId: String = "",
        worktreeId: String = "",
        filePath: String,
        maxTotalBytes: Long = 10L * 1024L * 1024L,
    ): Result<Pair<ByteArray, WorkspaceReadFileResult>> = runCatching {
        val effectiveMax = (if (maxTotalBytes <= 0L) 10L * 1024L * 1024L else maxTotalBytes)
            .coerceAtMost(Int.MAX_VALUE.toLong() - 8L)
        val chunkSize = 256 * 1024
        val chunks = mutableListOf<ByteArray>()
        var totalBytes = 0L
        var offset = 0L
        var lastMeta = WorkspaceReadFileResult(path = filePath)

        while (true) {
            val remaining = effectiveMax - totalBytes
            if (remaining <= 0L) {
                throw IllegalStateException("workspace file $filePath exceeds maxTotalBytes ($effectiveMax)")
            }
            val reqSize = minOf(chunkSize.toLong(), remaining).toInt().coerceAtLeast(1)
            val chunk = readWorkspaceFileChunk(
                hostId = hostId,
                projectId = projectId,
                worktreeId = worktreeId,
                filePath = filePath,
                offset = offset,
                maxBytes = reqSize,
            ).getOrThrow()
            lastMeta = chunk

            if (chunk.sizeBytes > effectiveMax) {
                throw IllegalStateException(
                    "workspace file $filePath size (${chunk.sizeBytes} bytes) exceeds cap ($effectiveMax bytes)",
                )
            }
            val decoded = if (chunk.dataBase64.isNotEmpty()) {
                decodeBase64Strict(chunk.dataBase64)
                    ?: throw IllegalStateException("failed to decode base64 chunk for $filePath at offset $offset")
            } else {
                ByteArray(0)
            }
            if (totalBytes + decoded.size > effectiveMax) {
                throw IllegalStateException("workspace file $filePath exceeds maxTotalBytes ($effectiveMax)")
            }
            if (decoded.isNotEmpty()) {
                chunks.add(decoded)
                totalBytes += decoded.size
            }
            val advance = maxOf(chunk.bytesRead, decoded.size)
            if (chunk.eof || advance <= 0) {
                break
            }
            offset += advance.toLong()
        }

        val merged = ByteArray(totalBytes.toInt())
        var pos = 0
        for (c in chunks) {
            c.copyInto(merged, pos)
            pos += c.size
        }
        merged to lastMeta.copy(
            offset = 0L,
            bytesRead = merged.size,
            dataBase64 = "",
            eof = true,
        )
    }

    suspend fun previewWorkspaceTable(
        hostId: String,
        projectId: String = "",
        worktreeId: String = "",
        filePath: String,
        sheet: String = "",
        offsetRow: Int = 0,
        maxRows: Int = 200,
        maxCols: Int = 50,
    ): Result<WorkspaceTablePreview> =
        Result.failure(UnsupportedOperationException("previewWorkspaceTable is not implemented"))

    suspend fun stageWorkspaceAttachment(
        hostId: String,
        projectId: String = "",
        worktreeId: String = "",
        fileName: String,
        mimeType: String = "",
        dataBase64: String,
    ): Result<WorkspaceStageAttachmentResult> =
        Result.failure(UnsupportedOperationException("stageWorkspaceAttachment is not implemented"))

    suspend fun listWorkspaceBackups(
        hostId: String,
        projectId: String = "",
        worktreeId: String = "",
        filePath: String = "",
    ): Result<WorkspaceBackupsResult> =
        Result.failure(UnsupportedOperationException("listWorkspaceBackups is not implemented"))

    suspend fun restoreWorkspaceBackup(
        hostId: String,
        projectId: String = "",
        worktreeId: String = "",
        backupId: String,
    ): Result<WorkspaceRestoreBackupResult> =
        Result.failure(UnsupportedOperationException("restoreWorkspaceBackup is not implemented"))

    suspend fun probeOfficeToolchain(
        hostId: String,
        force: Boolean = false,
    ): Result<OfficeToolchainReport> =
        Result.failure(UnsupportedOperationException("probeOfficeToolchain is not implemented"))

    suspend fun openProjectWithName(
        hostId: String,
        rootPath: String,
        name: String = "",
    ): Result<Project> =
        if (name.isBlank()) openProject(hostId, rootPath)
        else Result.failure(UnsupportedOperationException("openProjectWithName is not implemented"))

    suspend fun removeProject(hostId: String, projectId: String): Result<Unit> =
        Result.failure(UnsupportedOperationException("removeProject is not implemented"))

    suspend fun reorderProjects(hostId: String, projectIds: List<String>): Result<List<Project>> =
        Result.failure(UnsupportedOperationException("reorderProjects is not implemented"))

    suspend fun listBranches(hostId: String, projectId: String): Result<List<BranchRef>> =
        Result.failure(UnsupportedOperationException("listBranches is not implemented"))

    suspend fun listWorktreeFiles(
        hostId: String,
        worktreeId: String,
        query: String = "",
        limit: Int = 1500,
    ): Result<ListWorktreeFilesResult> =
        Result.failure(UnsupportedOperationException("listWorktreeFiles is not implemented"))

    suspend fun applyHunk(hostId: String, worktreeId: String, patch: String): Result<Unit> =
        Result.failure(UnsupportedOperationException("applyHunk is not implemented"))

    suspend fun revertHunk(hostId: String, worktreeId: String, patch: String): Result<Unit> =
        Result.failure(UnsupportedOperationException("revertHunk is not implemented"))

    suspend fun listSessions(
        hostId: String,
        projectId: String = "",
        includeArchived: Boolean = false,
    ): Result<List<Session>> =
        Result.failure(UnsupportedOperationException("listSessions is not implemented"))

    suspend fun getSession(hostId: String, sessionId: String): Result<Session> =
        Result.failure(UnsupportedOperationException("getSession is not implemented"))

    suspend fun createSessionAdvanced(
        hostId: String,
        projectId: String,
        worktreeId: String = "",
        worktreeBranch: String = "",
        baseBranch: String = "",
        title: String = "",
        harness: String = "",
        model: String = "",
        reasoningEffort: String = "",
        accessMode: String = "",
        createWorktree: Boolean = false,
        locale: String = "",
    ): Result<Session> =
        createSession(
            hostId = hostId,
            projectId = projectId,
            worktreeId = worktreeId,
            title = title,
            harness = harness,
            model = model,
            accessMode = accessMode,
            createWorktree = createWorktree,
        )

    suspend fun setSessionHarnessWithEffort(
        hostId: String,
        sessionId: String,
        harness: String,
        model: String = "",
        reasoningEffort: String = "",
    ): Result<Session> =
        setSessionHarness(hostId, sessionId, harness, model)

    suspend fun setSessionModelWithEffort(
        hostId: String,
        sessionId: String,
        model: String,
        reasoningEffort: String = "",
    ): Result<Unit> =
        setSessionModel(hostId, sessionId, model)

    suspend fun listSessionCommands(hostId: String, sessionId: String): Result<List<SlashCommand>> =
        Result.failure(UnsupportedOperationException("listSessionCommands is not implemented"))

    suspend fun refreshHarnessModels(
        hostId: String,
        harness: String = "",
        force: Boolean = true,
    ): Result<List<HarnessInfo>> =
        Result.failure(UnsupportedOperationException("refreshHarnessModels is not implemented"))

    suspend fun getUsageSummary(
        hostId: String,
        params: UsageSummaryParams = UsageSummaryParams(),
    ): Result<UsageSummaryResult> =
        Result.failure(UnsupportedOperationException("getUsageSummary is not implemented"))

    suspend fun getUsageQuotas(
        hostId: String,
        params: UsageQuotasParams = UsageQuotasParams(),
    ): Result<UsageQuotasResult> =
        Result.failure(UnsupportedOperationException("getUsageQuotas is not implemented"))

    suspend fun startTurnWithAttachments(
        hostId: String,
        sessionId: String,
        prompt: String,
        attachments: List<ContextAttachment> = emptyList(),
        clientMsgId: String = "",
    ): Result<String> =
        startTurn(hostId, sessionId, prompt, clientMsgId)

    suspend fun steerTurnWithAnnotations(
        hostId: String,
        sessionId: String,
        turnId: String,
        instruction: String,
        annotations: List<InlineAnnotation> = emptyList(),
        clientMsgId: String = "",
    ): Result<String> =
        steerTurn(hostId, sessionId, turnId, instruction, clientMsgId)

    suspend fun queueTurn(
        hostId: String,
        sessionId: String,
        prompt: String,
        attachments: List<ContextAttachment> = emptyList(),
    ): Result<QueueTurnResult> =
        Result.failure(UnsupportedOperationException("queueTurn is not implemented"))

    suspend fun dequeueTurn(hostId: String, sessionId: String, queueId: String): Result<Unit> =
        Result.failure(UnsupportedOperationException("dequeueTurn is not implemented"))

    suspend fun sendMessage(
        hostId: String,
        sessionId: String,
        prompt: String,
        attachments: List<ContextAttachment> = emptyList(),
        annotations: List<InlineAnnotation> = emptyList(),
        delivery: String = ProtocolConstants.DELIVERY_AUTO,
        clientMsgId: String = "",
    ): Result<SendTurnResult> {
        val snap = state.value.snapshot
        val session = snap.sessions[sessionId]
        val isActive = session?.status == ProtocolConstants.SESSION_RUNNING ||
            session?.status == ProtocolConstants.SESSION_WAITING_APPROVAL
        val canSteer = session?.capabilities?.canSteer == true
        return when {
            delivery == ProtocolConstants.DELIVERY_QUEUE -> {
                queueTurn(hostId, sessionId, prompt, attachments).map { q ->
                    SendTurnResult(
                        sessionId = sessionId,
                        action = if (q.position == 0) "started" else "queued",
                        queueId = q.queueId,
                        position = q.position,
                        clientMsgId = clientMsgId,
                    )
                }
            }
            isActive && canSteer && (delivery == ProtocolConstants.DELIVERY_AUTO || delivery == ProtocolConstants.DELIVERY_STEER) -> {
                val activeTurnId = snap.timelines[sessionId]
                    ?.messages
                    ?.lastOrNull { it.turnId.isNotBlank() }
                    ?.turnId
                    .orEmpty()
                steerTurnWithAnnotations(hostId, sessionId, activeTurnId, prompt, annotations, clientMsgId).map { id ->
                    SendTurnResult(sessionId = sessionId, action = "steered", turnId = activeTurnId, clientMsgId = id)
                }
            }
            isActive -> {
                queueTurn(hostId, sessionId, prompt, attachments).map { q ->
                    SendTurnResult(
                        sessionId = sessionId,
                        action = if (delivery == ProtocolConstants.DELIVERY_INTERRUPT) "interrupt_queued" else if (q.position == 0) "started" else "queued",
                        queueId = q.queueId,
                        position = q.position,
                        clientMsgId = clientMsgId,
                    )
                }
            }
            else -> {
                startTurnWithAttachments(hostId, sessionId, prompt, attachments, clientMsgId).map { id ->
                    SendTurnResult(sessionId = sessionId, action = "started", clientMsgId = id)
                }
            }
        }
    }

    suspend fun promoteQueuedTurn(
        hostId: String,
        sessionId: String,
        queueId: String,
        interrupt: Boolean = false,
    ): Result<SendTurnResult> {
        val snap = state.value.snapshot
        val session = snap.sessions[sessionId]
        val queued = snap.timelines[sessionId]?.queuedTurns?.firstOrNull { it.queueId == queueId }
            ?: return Result.failure(IllegalStateException("queued turn not found"))
        val isActive = session?.status == ProtocolConstants.SESSION_RUNNING ||
            session?.status == ProtocolConstants.SESSION_WAITING_APPROVAL
        val delivery = if (interrupt) ProtocolConstants.DELIVERY_INTERRUPT else ProtocolConstants.DELIVERY_STEER
        return if (!isActive || session?.capabilities?.canSteer == true) {
            sendMessage(hostId, sessionId, queued.prompt, queued.attachments, delivery = delivery).onSuccess {
                dequeueTurn(hostId, sessionId, queueId)
            }
        } else {
            Result.failure(IllegalStateException(ProtocolConstants.ERR_CAPABILITY_UNSUPPORTED))
        }
    }

    suspend fun updatePlan(
        hostId: String,
        sessionId: String,
        steps: List<PlanStep>,
        sendToAgent: Boolean = true,
        note: String = "",
    ): Result<Unit> =
        Result.failure(UnsupportedOperationException("updatePlan is not implemented"))

    suspend fun getPeerPolicy(hostId: String, projectId: String = ""): Result<PeerPolicy> =
        Result.failure(UnsupportedOperationException("getPeerPolicy is not implemented"))

    suspend fun setPeerPolicy(hostId: String, projectId: String, policy: PeerPolicy): Result<Unit> =
        Result.failure(UnsupportedOperationException("setPeerPolicy is not implemented"))

    suspend fun listPeers(hostId: String, projectId: String): Result<PeerListResult> =
        Result.failure(UnsupportedOperationException("listPeers is not implemented"))

    suspend fun listPeerMessages(
        hostId: String,
        projectId: String = "",
        sessionId: String = "",
        limit: Int = 50,
    ): Result<PeerMessagesResult> =
        Result.failure(UnsupportedOperationException("listPeerMessages is not implemented"))

    suspend fun refreshHostPeers(hostId: String): Result<Unit> =
        Result.failure(UnsupportedOperationException("refreshHostPeers is not implemented"))

    suspend fun createPairInvite(hostId: String): Result<PairingBundle> =
        Result.failure(UnsupportedOperationException("createPairInvite is not implemented"))

    suspend fun listPairedClients(hostId: String): Result<List<PairedClient>> =
        Result.failure(UnsupportedOperationException("listPairedClients is not implemented"))

    suspend fun revokePairedClient(hostId: String, clientId: String): Result<Unit> =
        Result.failure(UnsupportedOperationException("revokePairedClient is not implemented"))

    suspend fun registerPushDevice(
        hostId: String,
        params: RegisterPushDeviceParamsDto,
    ): Result<PushDeviceRecordDto> =
        Result.failure(UnsupportedOperationException("Push registration unavailable"))

    suspend fun unregisterPushDevice(
        hostId: String,
        deviceId: String,
    ): Result<Unit> =
        Result.success(Unit)

    suspend fun getPushStatus(hostId: String): Result<PushStatusResultDto> =
        Result.success(PushStatusResultDto())

    fun classifyApprovalBoundary(req: ApprovalRequest, workspaceRoot: String): String =
        LocalProtocolRules.classifyApprovalBoundary(req, workspaceRoot)

    fun orderDiffFiles(files: List<DiffFileStat>, mode: String): List<OrderedDiffFile> =
        LocalProtocolRules.orderDiffFiles(files, mode)

    fun orderDiffFilesForWorkspace(
        files: List<DiffFileStat>,
        mode: String,
        workspaceKind: String,
    ): List<OrderedDiffFile> =
        LocalProtocolRules.orderDiffFilesForWorkspace(files, mode, workspaceKind)

    fun extractMarkdownTables(markdown: String): List<MarkdownTableDto> =
        LocalProtocolRules.extractMarkdownTables(markdown)

    fun formatMarkdownTableTSV(table: MarkdownTableDto): String =
        LocalProtocolRules.formatMarkdownTableTSV(table)

    fun formatMarkdownTableCSV(table: MarkdownTableDto, withBom: Boolean = true): String =
        LocalProtocolRules.formatMarkdownTableCSV(table, withBom)

    fun stripMarkdownToPlainText(markdown: String): String =
        LocalProtocolRules.stripMarkdownToPlainText(markdown)

    fun extractMarkdownOutline(markdown: String): List<OutlineHeadingDto> =
        LocalProtocolRules.extractMarkdownOutline(markdown)

    fun parseUnifiedPatch(patch: String): List<ParsedDiffFile> =
        LocalProtocolRules.parseUnifiedPatch(patch)

    fun formatSingleHunkPatch(file: ParsedDiffFile, hunkIndex: Int): Result<String> =
        LocalProtocolRules.formatSingleHunkPatch(file, hunkIndex)

    // Layer 1 Shared Go Presenter APIs (internal/client/presenter.go)
    fun buildInterleavedTimeline(sessionId: String): List<TimelineRenderItemDto> =
        LocalPresenterRules.buildInterleavedTimeline(state.value.snapshot, sessionId)

    fun buildAttentionBuckets(): AttentionBucketsDto =
        LocalPresenterRules.buildAttentionBuckets(state.value.snapshot)

    fun validateLinearMerge(
        strategy: String,
        commitMessage: String,
        projectName: String = "",
        sessionTitle: String = "",
    ): MergeValidationResultDto =
        LocalPresenterRules.validateLinearMerge(strategy, commitMessage, projectName, sessionTitle)

    fun rankWorktreeFiles(
        files: List<String>,
        modified: List<String>,
        query: String,
        limit: Int = LocalPresenterRules.DEFAULT_RANKED_FILES_LIMIT,
    ): List<RankedFileCandidateDto> =
        LocalPresenterRules.rankWorktreeFiles(files, modified, query, limit)

    fun windowPlanSteps(
        steps: List<PlanStep>,
        maxUnwindowed: Int = LocalPresenterRules.DEFAULT_PLAN_MAX_UNWINDOWED,
        windowSize: Int = LocalPresenterRules.DEFAULT_PLAN_WINDOW_SIZE,
    ): List<PlanStep> =
        LocalPresenterRules.windowPlanSteps(steps, maxUnwindowed, windowSize)

    fun computeLiveActivityState(): LiveActivitySnapshotDto =
        LocalPresenterRules.computeLiveActivityState(state.value.snapshot)

    suspend fun openPty(
        hostId: String,
        worktreeId: String = "",
        cwd: String = "",
        cols: Int = 80,
        rows: Int = 24,
    ): Result<String> =
        Result.failure(UnsupportedOperationException("openPty is not implemented"))

    suspend fun writePty(ptyId: String, data: ByteArray): Result<Unit> =
        Result.failure(UnsupportedOperationException("writePty is not implemented"))

    suspend fun resizePty(ptyId: String, cols: Int, rows: Int): Result<Unit> =
        Result.failure(UnsupportedOperationException("resizePty is not implemented"))

    suspend fun closePty(ptyId: String): Result<Unit> =
        Result.failure(UnsupportedOperationException("closePty is not implemented"))

    // App Self-Update APIs (pkg/mobile/update_bridge.go)
    suspend fun checkAppUpdate(
        hostId: String,
        target: String = "",
        currentVersionCode: Long = 0L,
        currentVersionName: String = "",
    ): Result<AppUpdateCheckResult> =
        Result.success(
            AppUpdateCheckResult(
                hostId = hostId,
                source = ProtocolConstants.UPDATE_SOURCE_DAEMON,
                available = false,
            ),
        )

    suspend fun refreshAppUpdates(hostId: String): Result<AppUpdateCheckResult> =
        Result.success(
            AppUpdateCheckResult(
                hostId = hostId,
                source = ProtocolConstants.UPDATE_SOURCE_DAEMON,
                available = false,
            ),
        )

    suspend fun startAppUpdateDownload(
        hostId: String,
        target: String,
        releaseId: String = "",
        destDirOrPath: String,
    ): Result<AppUpdateDownloadState> =
        Result.failure(UnsupportedOperationException("startAppUpdateDownload is not implemented"))

    suspend fun appUpdateDownloadState(): Result<AppUpdateDownloadState> =
        Result.success(AppUpdateDownloadState(phase = ProtocolConstants.UPDATE_PHASE_IDLE))

    suspend fun cancelAppUpdateDownload(): Result<Unit> = Result.success(Unit)

    // Model Role Routing APIs (pkg/mobile/bridge.go)
    suspend fun listRoles(
        hostId: String,
        refresh: Boolean = false,
    ): Result<List<ResolvedModelRole>> =
        Result.failure(UnsupportedOperationException("listRoles is not implemented"))

    suspend fun setRoles(
        hostId: String,
        roles: Map<String, ModelRoleConfig>,
    ): Result<List<ResolvedModelRole>> =
        Result.failure(UnsupportedOperationException("setRoles is not implemented"))

    // Harness Upgrade & Update Check APIs (pkg/mobile/harness_upgrade_bridge.go)
    suspend fun getHarnessUpgradeStatus(
        hostId: String,
        harness: String = "",
    ): Result<HarnessUpgradeResult> =
        Result.failure(UnsupportedOperationException("getHarnessUpgradeStatus is not implemented"))

    suspend fun checkHarnessUpdates(
        hostId: String,
        harness: String = "",
        force: Boolean = false,
    ): Result<HarnessUpgradeResult> =
        Result.failure(UnsupportedOperationException("checkHarnessUpdates is not implemented"))

    suspend fun upgradeHarness(
        hostId: String,
        harness: String = "",
        force: Boolean = false,
    ): Result<HarnessUpgradeResult> =
        Result.failure(UnsupportedOperationException("upgradeHarness is not implemented"))

    suspend fun cancelHarnessUpgrade(
        hostId: String,
        harness: String = "",
    ): Result<HarnessUpgradeResult> =
        Result.failure(UnsupportedOperationException("cancelHarnessUpgrade is not implemented"))

    fun setLocale(localeTag: String)
    fun parsePairingPreview(rawJson: String): Result<PairingBundle>
    fun trimMemory() = Unit
    fun trimMemory(keepSessionId: String?) {
        trimMemory()
    }
    fun close()
}

private fun resolveDigestDiffCounts(
    sid: String,
    sess: Session,
    snap: StateSnapshot,
): Pair<Int, Int> {
    if (snap.projects.firstOrNull { it.id == sess.projectId }?.isGit == false) {
        return 0 to 0
    }
    val liveDiff = snap.diffs[sid] ?: snap.diffForWorktree(sess.worktreeId)
    return if (liveDiff != null) {
        val fileAdd = liveDiff.files.sumOf { it.additions.coerceAtLeast(0) }
        val fileDel = liveDiff.files.sumOf { it.deletions.coerceAtLeast(0) }
        val add = if (fileAdd > 0) fileAdd else liveDiff.totalAdditions.coerceAtLeast(0)
        val del = if (fileDel > 0) fileDel else liveDiff.totalDeletions.coerceAtLeast(0)
        add to del
    } else {
        sess.additions to sess.deletions
    }
}

internal fun buildDigestForSession(
    sid: String,
    sess: Session,
    snap: StateSnapshot,
): SessionDigest {
    val tl = snap.timelines[sid]
    val lastMsg = tl?.messages?.lastOrNull()?.content.orEmpty()
        .lineSequence()
        .firstOrNull { it.isNotBlank() }
        ?.take(96)
        .orEmpty()
    val activeTool = tl?.toolCalls?.lastOrNull { it.status == "running" }?.name.orEmpty()
    val pendingAppr = snap.approvals[sid]?.firstOrNull()
    val overlaps = snap.overlapsForSession(sid).size
    val unreadPeers = tl?.peerMessages?.count { it.readAt == null } ?: 0
    val (additions, deletions) = resolveDigestDiffCounts(sid, sess, snap)
    return SessionDigest(
        sessionId = sid,
        lastSeq = sess.lastSeq,
        status = sess.status,
        title = sess.title,
        summary = lastMsg,
        activeTool = activeTool,
        pendingApproval = pendingAppr,
        additions = additions,
        deletions = deletions,
        updatedAt = sess.updatedAt,
        overlapCount = overlaps,
        unreadPeerCount = unreadPeers,
        role = sess.role,
        ephemeral = sess.ephemeral,
        lastTurnHarness = sess.lastTurnHarness,
        usedHarnesses = sess.usedHarnesses,
        lastCompletedAt = sess.lastCompletedAt,
    )
}

internal fun buildDigestsFromSnapshot(snap: StateSnapshot): Map<String, SessionDigest> =
    snap.sessions.mapValues { (sid, sess) -> buildDigestForSession(sid, sess, snap) }

internal fun buildDigestsForPresentTimelines(snap: StateSnapshot): Map<String, SessionDigest> {
    if (snap.timelines.isEmpty() || snap.sessions.isEmpty()) return emptyMap()
    val out = LinkedHashMap<String, SessionDigest>(snap.timelines.size)
    for (sid in snap.timelines.keys) {
        val sess = snap.sessions[sid] ?: continue
        out[sid] = buildDigestForSession(sid, sess, snap)
    }
    return out
}

internal fun mergePartialDigests(
    previousDigests: Map<String, SessionDigest>,
    incomingDigests: Map<String, SessionDigest>,
    snap: StateSnapshot,
    rebuildSessionIds: Set<String>? = null,
): Map<String, SessionDigest> {
    if (snap.sessions.isEmpty()) return emptyMap()
    val out = LinkedHashMap<String, SessionDigest>(snap.sessions.size)
    for ((sid, sess) in snap.sessions) {
        val rebuild = if (rebuildSessionIds != null) sid in rebuildSessionIds else sid in snap.timelines
        if (rebuild) {
            out[sid] = incomingDigests[sid] ?: buildDigestForSession(sid, sess, snap)
            continue
        }
        val prev = previousDigests[sid]
        if (prev == null) {
            out[sid] = incomingDigests[sid] ?: buildDigestForSession(sid, sess, snap)
            continue
        }
        val pendingAppr = snap.approvals[sid]?.firstOrNull()
        val overlaps = snap.overlapsForSession(sid).size
        val (additions, deletions) = resolveDigestDiffCounts(sid, sess, snap)
        val unchanged = prev.lastSeq == sess.lastSeq &&
            prev.status == sess.status &&
            prev.title == sess.title &&
            prev.pendingApproval == pendingAppr &&
            prev.additions == additions &&
            prev.deletions == deletions &&
            prev.updatedAt == sess.updatedAt &&
            prev.overlapCount == overlaps &&
            prev.role == sess.role &&
            prev.ephemeral == sess.ephemeral &&
            prev.lastTurnHarness == sess.lastTurnHarness &&
            prev.usedHarnesses == sess.usedHarnesses &&
            prev.lastCompletedAt == sess.lastCompletedAt
        out[sid] = if (unchanged) {
            prev
        } else {
            prev.copy(
                lastSeq = sess.lastSeq,
                status = sess.status,
                title = sess.title,
                pendingApproval = pendingAppr,
                additions = additions,
                deletions = deletions,
                updatedAt = sess.updatedAt,
                overlapCount = overlaps,
                role = sess.role,
                ephemeral = sess.ephemeral,
                lastTurnHarness = sess.lastTurnHarness,
                usedHarnesses = sess.usedHarnesses,
                lastCompletedAt = sess.lastCompletedAt,
            )
        }
    }
    return out
}

internal data class TrimmedBridgeSnapshot(
    val snapshot: StateSnapshot,
    val trimmedSessionIds: Set<String>,
)

/**
 * Evicts heavy timeline transcripts, non-kept diff patch bodies, and non-kept worktree file lists
 * from bridge-layer snapshot state while preserving the active session (`keepSessionId`), running /
 * waiting-approval sessions, optimistic messages, and queued turns.
 */
internal fun trimBridgeSnapshotMemory(
    snapshot: StateSnapshot,
    keepSessionId: String?,
): TrimmedBridgeSnapshot {
    val keptSid = keepSessionId?.trim()?.takeIf { it.isNotEmpty() }
    val protectedSessionIds = HashSet<String>()
    val keptWorktreeIds = HashSet<String>()
    if (keptSid != null) {
        protectedSessionIds.add(keptSid)
        snapshot.sessions[keptSid]?.worktreeId?.trim()?.takeIf { it.isNotEmpty() }?.let {
            keptWorktreeIds.add(it)
        }
    }
    for ((sid, sess) in snapshot.sessions) {
        val isActive = sess.status == ProtocolConstants.SESSION_RUNNING ||
            sess.status == ProtocolConstants.SESSION_WAITING_APPROVAL
        if (isActive) {
            protectedSessionIds.add(sid)
            sess.worktreeId.trim().takeIf { it.isNotEmpty() }?.let {
                keptWorktreeIds.add(it)
            }
        }
    }

    val trimmedSessionIds = LinkedHashSet<String>()
    var timelinesChanged = false
    val nextTimelines = if (snapshot.timelines.isEmpty()) {
        snapshot.timelines
    } else {
        val out = LinkedHashMap<String, SessionTimeline>(snapshot.timelines.size)
        for ((sid, tl) in snapshot.timelines) {
            if (sid in protectedSessionIds) {
                out[sid] = tl
                continue
            }
            val hasHeavyData = tl.messages.isNotEmpty() ||
                tl.thoughts.isNotEmpty() ||
                tl.toolCalls.isNotEmpty() ||
                tl.workLog.isNotEmpty() ||
                tl.activitySummary != null ||
                tl.turns.isNotEmpty()
            if (hasHeavyData || !tl.timelineIncomplete) {
                timelinesChanged = true
                trimmedSessionIds.add(sid)
                out[sid] = tl.copy(
                    messages = emptyList(),
                    thoughts = emptyList(),
                    toolCalls = emptyList(),
                    workLog = emptyList(),
                    activitySummary = null,
                    turns = emptyMap(),
                    timelineIncomplete = true,
                    messagesDeltaOnly = false,
                    thoughtsDeltaOnly = false,
                    contentAppends = emptyMap(),
                )
            } else {
                out[sid] = tl
            }
        }
        if (timelinesChanged) out else snapshot.timelines
    }

    var diffsChanged = false
    val nextDiffs = if (snapshot.diffs.isEmpty()) {
        snapshot.diffs
    } else {
        val out = LinkedHashMap<String, DiffUpdatedPayload>(snapshot.diffs.size)
        for ((key, diff) in snapshot.diffs) {
            val wt = diff.worktreeId.trim().ifEmpty { key }
            val keepDiff = key in protectedSessionIds || key in keptWorktreeIds || wt in keptWorktreeIds
            if (!keepDiff && diff.patch.isNotEmpty()) {
                diffsChanged = true
                out[key] = diff.copy(patch = "")
            } else {
                out[key] = diff
            }
        }
        if (diffsChanged) out else snapshot.diffs
    }

    var filesChanged = false
    val nextWorktreeFiles = if (snapshot.worktreeFiles.isEmpty()) {
        snapshot.worktreeFiles
    } else {
        val out = LinkedHashMap<String, List<String>>()
        for ((wt, files) in snapshot.worktreeFiles) {
            if (wt in keptWorktreeIds) {
                out[wt] = files
            } else {
                filesChanged = true
            }
        }
        if (filesChanged) out else snapshot.worktreeFiles
    }

    val nextSnapshot = if (!timelinesChanged && !diffsChanged && !filesChanged) {
        snapshot
    } else {
        snapshot.copy(
            timelines = nextTimelines,
            diffs = nextDiffs,
            worktreeFiles = nextWorktreeFiles,
        )
    }
    return TrimmedBridgeSnapshot(
        snapshot = nextSnapshot,
        trimmedSessionIds = trimmedSessionIds,
    )
}

internal fun removeSessionIdsFromRevsJson(
    revsJson: String,
    removeIds: Set<String>,
): String {
    if (revsJson.isBlank() || revsJson == "{}" || removeIds.isEmpty()) return revsJson
    val parsed = runCatching { ProtocolJson.parseToJsonElement(revsJson) as? JsonObject }.getOrNull()
        ?: return ""
    var changed = false
    val filtered = LinkedHashMap<String, kotlinx.serialization.json.JsonElement>(parsed.size)
    for ((k, v) in parsed) {
        if (k in removeIds) {
            changed = true
        } else {
            filtered[k] = v
        }
    }
    if (!changed) return revsJson
    return if (filtered.isEmpty()) "" else JsonObject(filtered).toString()
}

/**
 * A delta snapshot lists every session but only the timelines and diffs that
 * actually changed. Publishing it raw lets MutableStateFlow conflate the omitted
 * entries away, so a later reader (hydration, digest counts) sees a session with
 * no timeline. Fold the previous maps back in first. An empty [changedSessionIds]
 * keeps every previous timeline; a changed id whose timeline was omitted is a real
 * clear and is dropped.
 */
internal fun mergePartialBridgeSnapshot(
    previous: StateSnapshot,
    incoming: StateSnapshot,
    changedSessionIds: Set<String>,
): PartialBridgeMerge {
    val knownSessionIds = incoming.sessions.keys
    val knownWorktreeIds = HashSet<String>()
    val sessionWorktreeById = HashMap<String, String>(incoming.sessions.size)
    for ((sid, sess) in incoming.sessions) {
        val wt = sess.worktreeId.trim()
        if (wt.isNotEmpty()) {
            sessionWorktreeById[sid] = wt
            knownWorktreeIds.add(wt)
        }
    }
    val changedWorktrees = HashSet<String>()
    for (sid in changedSessionIds) {
        val wt = sessionWorktreeById[sid]
        if (!wt.isNullOrEmpty()) changedWorktrees.add(wt)
    }

    val timelines = LinkedHashMap(previous.timelines)
    if (incoming.sessions.isNotEmpty()) {
        val droppedTimelines = ArrayList<String>()
        for (sid in timelines.keys) {
            val cleared = sid in changedSessionIds && sid !in incoming.timelines
            if (sid !in knownSessionIds || cleared) droppedTimelines.add(sid)
        }
        for (sid in droppedTimelines) timelines.remove(sid)
    }
    var needsFullTimelineBackfill = false
    for ((sid, incomingTl) in incoming.timelines) {
        val delta = incomingTl.messagesDeltaOnly ||
            incomingTl.thoughtsDeltaOnly ||
            incomingTl.contentAppends.isNotEmpty()
        if (!delta) {
            timelines[sid] = incomingTl
            continue
        }
        val base = timelines[sid]
        if (base == null) {
            needsFullTimelineBackfill = true
            timelines[sid] = clearTimelineDeltaFlags(incomingTl)
        } else {
            timelines[sid] = mergeDeltaTimeline(base, incomingTl)
        }
    }

    val diffs = LinkedHashMap<String, DiffUpdatedPayload>(previous.diffs.size + incoming.diffs.size)
    for ((key, diff) in previous.diffs) {
        if (key in incoming.diffs) continue
        if (key in changedSessionIds || key in changedWorktrees) continue
        val wtId = diff.worktreeId.trim()
        val sessionKeyed = key in knownSessionIds
        val worktreeKeyed = (wtId.isNotEmpty() && wtId in knownWorktreeIds) || key in knownWorktreeIds
        if (!sessionKeyed && !worktreeKeyed) continue
        diffs[key] = diff
    }
    diffs.putAll(incoming.diffs)

    return PartialBridgeMerge(
        snapshot = incoming.copy(
            timelines = timelines,
            diffs = diffs,
            sessionCommands = if (incoming.sessionCommands.isEmpty()) previous.sessionCommands else incoming.sessionCommands,
            worktreeFiles = if (incoming.worktreeFiles.isEmpty()) previous.worktreeFiles else incoming.worktreeFiles,
        ),
        needsFullTimelineBackfill = needsFullTimelineBackfill,
    )
}

private fun clearTimelineDeltaFlags(timeline: SessionTimeline): SessionTimeline {
    if (!timeline.messagesDeltaOnly && !timeline.thoughtsDeltaOnly && timeline.contentAppends.isEmpty()) {
        return timeline
    }
    return timeline.copy(
        messagesDeltaOnly = false,
        thoughtsDeltaOnly = false,
        contentAppends = emptyMap(),
    )
}

private fun mergeDeltaTimeline(previous: SessionTimeline, incoming: SessionTimeline): SessionTimeline {
    val appended = applyContentAppends(previous.messages, incoming.contentAppends)
    val messages = when {
        incoming.messagesDeltaOnly -> mergeMessagesById(appended, incoming.messages)
        incoming.messages.isNotEmpty() -> incoming.messages
        else -> appended
    }
    val thoughts = when {
        incoming.thoughtsDeltaOnly -> mergeThoughtsById(previous.thoughts, incoming.thoughts)
        incoming.thoughts.isNotEmpty() -> incoming.thoughts
        else -> previous.thoughts
    }
    return incoming.copy(
        messages = messages,
        thoughts = thoughts,
        messagesDeltaOnly = false,
        thoughtsDeltaOnly = false,
        contentAppends = emptyMap(),
    )
}

private fun applyContentAppends(
    messages: List<TimelineMessage>,
    appends: Map<String, String>,
): List<TimelineMessage> {
    if (appends.isEmpty() || messages.isEmpty()) return messages
    var changed = false
    val out = ArrayList<TimelineMessage>(messages.size)
    for (msg in messages) {
        if (msg.id.isNotEmpty() && appends.containsKey(msg.id)) {
            changed = true
            out.add(msg.copy(content = msg.content + appends.getValue(msg.id), streaming = true))
        } else {
            out.add(msg)
        }
    }
    return if (changed) out else messages
}

private fun mergeMessagesById(
    base: List<TimelineMessage>,
    delta: List<TimelineMessage>,
): List<TimelineMessage> {
    if (delta.isEmpty()) return base
    val result = base.toMutableList()
    val indexById = HashMap<String, Int>(result.size * 2)
    reindexMessages(result, indexById)
    for (msg in delta) {
        val existing = if (msg.id.isNotEmpty()) indexById[msg.id] else null
        if (existing != null) {
            result[existing] = msg
            continue
        }
        result.add(messageInsertionIndex(result, msg), msg)
        reindexMessages(result, indexById)
    }
    return result
}

private fun reindexMessages(messages: List<TimelineMessage>, indexById: MutableMap<String, Int>) {
    indexById.clear()
    for (i in messages.indices) {
        val id = messages[i].id
        if (id.isNotEmpty()) indexById[id] = i
    }
}

private fun messageInsertionIndex(existing: List<TimelineMessage>, msg: TimelineMessage): Int {
    if (msg.streaming || msg.seq <= 0L) return existing.size
    var barrier = existing.size
    for (i in existing.indices) {
        if (existing[i].streaming) {
            barrier = i
            break
        }
    }
    var insertAt = barrier
    for (i in 0 until barrier) {
        val seq = existing[i].seq
        if (seq > 0L && seq > msg.seq) {
            insertAt = i
            break
        }
    }
    return insertAt
}

private fun mergeThoughtsById(
    base: List<ThoughtBlock>,
    delta: List<ThoughtBlock>,
): List<ThoughtBlock> {
    if (delta.isEmpty()) return base
    val result = base.toMutableList()
    val indexById = HashMap<String, Int>(result.size * 2)
    reindexThoughts(result, indexById)
    for (thought in delta) {
        val existing = if (thought.thoughtId.isNotEmpty()) indexById[thought.thoughtId] else null
        if (existing != null) {
            result[existing] = thought
            continue
        }
        result.add(thoughtInsertionIndex(result, thought), thought)
        reindexThoughts(result, indexById)
    }
    return result
}

private fun reindexThoughts(thoughts: List<ThoughtBlock>, indexById: MutableMap<String, Int>) {
    indexById.clear()
    for (i in thoughts.indices) {
        val id = thoughts[i].thoughtId
        if (id.isNotEmpty()) indexById[id] = i
    }
}

private fun thoughtInsertionIndex(existing: List<ThoughtBlock>, thought: ThoughtBlock): Int {
    if (!thought.completed || thought.seq <= 0L) return existing.size
    var barrier = existing.size
    for (i in existing.indices) {
        if (!existing[i].completed) {
            barrier = i
            break
        }
    }
    var insertAt = barrier
    for (i in 0 until barrier) {
        val seq = existing[i].seq
        if (seq > 0L && seq > thought.seq) {
            insertAt = i
            break
        }
    }
    return insertAt
}

/**
 * Pure Kotlin fallback implementation of shared Go protocol rules (`pkg/protocol/boundary.go`,
 * `diff_order.go`, `patch.go`) used by DemoPreviewBridgeClient and test doubles.
 * Production GomobileBridgeClient / IosBridgeClient delegate directly to the Go Bridge.
 */
object LocalProtocolRules {
    private val secretTokens = listOf(
        ".ssh", "id_rsa", "id_ed25519", "credentials", "token", "secret", "keychain", ".aws/", ".npmrc",
    )
    private val dotEnvRegex = Regex("""(^|[/\s"'=;|&:])\.env($|[./\s"'=;|&:)]|rc)""")
    private val destructiveGitRegex = Regex(
        """\bgit\b.*\b(rebase|push\b.*(--force|-f\b|--force-with-lease)|reset\s+--hard|clean\s+-[a-z]*f[a-z]*d|clean\s+-[a-z]*d[a-z]*f)\b""",
    )
    private val destructiveRmRegex = Regex(
        """\brm\s+(-[a-z]*r[a-z]*f|-[a-z]*f[a-z]*r|--recursive\s+--force|--force\s+--recursive)\s+(/|\*|~|\.\.)""",
    )
    private val networkCmdRegex = Regex("""(^|[;&|\s])(curl|wget|ssh|scp|nc)(\.exe)?(\s|$)""")
    private val hunkHeaderRegex = Regex("""^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@""")

    private val lockFiles = setOf(
        "go.sum", "package-lock.json", "pnpm-lock.yaml", "yarn.lock", "cargo.lock",
        "bun.lock", "bun.lockb", "poetry.lock", "composer.lock", "gemfile.lock",
    )
    private val mutedDirs = mapOf(
        "fixtures" to "fixture", "testdata" to "testdata", "mocks" to "mock",
        "__mocks__" to "mock", "__snapshots__" to "snapshot",
    )
    private val supportingDirs = mapOf(
        "locales" to "locale", "docs" to "docs", "doc" to "docs", "scripts" to "script",
    )
    private val coreExts = setOf(
        ".go", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".rs", ".kt", ".kts", ".swift", ".py",
        ".sql", ".c", ".cc", ".cpp", ".cxx", ".h", ".hh", ".hpp", ".java", ".cs", ".rb", ".php",
        ".lua", ".luau", ".zig", ".css", ".scss", ".sass", ".less", ".html", ".vue", ".svelte",
        ".proto", ".graphql", ".gql",
    )

    fun classifyApprovalBoundary(req: ApprovalRequest, workspaceRoot: String): String {
        if (req.boundary.isNotBlank()) return req.boundary
        if (req.isQuestion) return ProtocolConstants.BOUNDARY_QUESTION
        val cmd = req.command.trim()
        val lowCmd = cmd.lowercase()
        if (destructiveGitRegex.containsMatchIn(lowCmd) || destructiveRmRegex.containsMatchIn(lowCmd)) {
            return ProtocolConstants.BOUNDARY_DESTRUCTIVE_GIT
        }
        val paths = (listOf(req.filePath) + req.filePaths).map { it.trim() }.filter { it.isNotEmpty() }.distinct()
        if (hasSecret(cmd) || hasSecret(req.cwd) || paths.any(::hasSecret)) {
            return ProtocolConstants.BOUNDARY_SECRETS
        }
        if (req.kind == ProtocolConstants.APPROVAL_NETWORK ||
            lowCmd.contains("http://") ||
            lowCmd.contains("https://") ||
            networkCmdRegex.containsMatchIn(lowCmd)
        ) {
            return ProtocolConstants.BOUNDARY_NETWORK
        }
        val rootNorm = workspaceRoot.trim().replace('\\', '/').trimEnd('/')
        if (req.cwd.isNotBlank() && rootNorm.isNotEmpty() && isOutside(req.cwd, "", rootNorm)) {
            return ProtocolConstants.BOUNDARY_OUTSIDE_WORKSPACE
        }
        if (paths.any { isOutside(it, req.cwd, rootNorm) }) {
            return ProtocolConstants.BOUNDARY_OUTSIDE_WORKSPACE
        }
        if (req.kind == ProtocolConstants.APPROVAL_FILE_EDIT && paths.isNotEmpty()) {
            return ProtocolConstants.BOUNDARY_WORKSPACE_WRITE
        }
        return ProtocolConstants.BOUNDARY_COMMAND
    }

    fun orderDiffFiles(files: List<DiffFileStat>, mode: String): List<OrderedDiffFile> {
        if (files.isEmpty()) return emptyList()
        val list = files.mapIndexed { idx, st ->
            val (imp, reason) = classifyDiffFile(st.path)
            OrderedDiffFile(originalIdx = idx, stat = st, importance = imp, reason = reason)
        }
        return if (mode.trim().lowercase() == ProtocolConstants.DIFF_ORDER_ALPHA) {
            list.sortedWith(compareBy<OrderedDiffFile> { it.stat.path }.thenBy { it.originalIdx })
        } else {
            list.sortedWith(
                compareBy<OrderedDiffFile> { importanceRank(it.importance) }
                    .thenByDescending { it.stat.additions + it.stat.deletions }
                    .thenBy { it.stat.path }
                    .thenBy { it.originalIdx },
            )
        }
    }

    fun parseUnifiedPatch(patch: String): List<ParsedDiffFile> {
        val normalized = patch.replace("\r\n", "\n").removeSuffix("\n")
        if (normalized.isEmpty()) return emptyList()
        val rawLines = normalized.split('\n')

        val out = mutableListOf<ParsedDiffFile>()
        var headers = mutableListOf<String>()
        var hunks = mutableListOf<ParsedDiffHunk>()
        var curHunkLines = mutableListOf<ParsedDiffLine>()
        var curHunkHeader = ""
        var curHunkIndex = 0
        var curOldStart = 0
        var curOldLines = 0
        var curNewStart = 0
        var curNewLines = 0
        var inFile = false
        var inHunk = false
        var status = ""
        var headerOld = ""
        var headerNew = ""
        var renameFrom = ""
        var renameTo = ""
        var sawMinus = false
        var additions = 0
        var deletions = 0
        var oldCur = 0
        var newCur = 0
        var oldRem = 0
        var newRem = 0

        fun flushHunk() {
            if (inFile && inHunk) {
                hunks.add(
                    ParsedDiffHunk(
                        index = curHunkIndex,
                        header = curHunkHeader,
                        oldStart = curOldStart,
                        oldLines = curOldLines,
                        newStart = curNewStart,
                        newLines = curNewLines,
                        lines = curHunkLines.toList(),
                    ),
                )
            }
            inHunk = false
            curHunkLines = mutableListOf()
            oldRem = 0
            newRem = 0
        }

        fun flushFile() {
            flushHunk()
            if (!inFile) return
            val resolvedStatus = status.ifEmpty { "M" }
            val (op, np, p) = when (resolvedStatus) {
                "A" -> Triple("", headerNew.replace('\\', '/'), headerNew.replace('\\', '/'))
                "D" -> Triple(headerOld.replace('\\', '/'), "", headerOld.replace('\\', '/'))
                "R" -> {
                    val o = renameFrom.ifBlank { headerOld }.replace('\\', '/')
                    val n = renameTo.ifBlank { headerNew }.replace('\\', '/')
                    Triple(o, n, n.ifBlank { o })
                }
                else -> {
                    val o = headerOld.ifBlank { headerNew }.replace('\\', '/')
                    val n = headerNew.ifBlank { headerOld }.replace('\\', '/')
                    Triple(o, n, n.ifBlank { o })
                }
            }
            out.add(
                ParsedDiffFile(
                    oldPath = op,
                    newPath = np,
                    path = p,
                    status = resolvedStatus,
                    headers = headers.toList(),
                    additions = additions,
                    deletions = deletions,
                    hunks = hunks.toList(),
                ),
            )
            inFile = false
            headers = mutableListOf()
            hunks = mutableListOf()
            status = ""
            headerOld = ""
            headerNew = ""
            renameFrom = ""
            renameTo = ""
            sawMinus = false
            additions = 0
            deletions = 0
        }

        fun startFile() {
            inFile = true
            headers = mutableListOf()
            hunks = mutableListOf()
            status = ""
            headerOld = ""
            headerNew = ""
            renameFrom = ""
            renameTo = ""
            sawMinus = false
            additions = 0
            deletions = 0
        }

        val headerPrefixes = listOf(
            "index ", "old mode ", "new mode ", "deleted file mode ", "new file mode ",
            "copy from ", "copy to ", "rename from ", "rename to ", "similarity index ",
            "dissimilarity index ", "Binary files ", "GIT binary patch",
        )

        for (rawLine in rawLines) {
            val line = rawLine.removeSuffix("\r")
            if (inHunk) {
                if (oldRem > 0 || newRem > 0) {
                    if (line.isEmpty()) {
                        curHunkLines.add(ParsedDiffLine(ProtocolConstants.DIFF_LINE_CONTEXT, oldCur, newCur, ""))
                        oldCur++; newCur++
                        if (oldRem > 0) oldRem--
                        if (newRem > 0) newRem--
                        continue
                    }
                    when (line[0]) {
                        ' ' -> {
                            curHunkLines.add(ParsedDiffLine(ProtocolConstants.DIFF_LINE_CONTEXT, oldCur, newCur, line.substring(1)))
                            oldCur++; newCur++
                            if (oldRem > 0) oldRem--
                            if (newRem > 0) newRem--
                            continue
                        }
                        '+' -> {
                            curHunkLines.add(ParsedDiffLine(ProtocolConstants.DIFF_LINE_ADD, 0, newCur, line.substring(1)))
                            newCur++
                            if (newRem > 0) newRem--
                            additions++
                            continue
                        }
                        '-' -> {
                            curHunkLines.add(ParsedDiffLine(ProtocolConstants.DIFF_LINE_DEL, oldCur, 0, line.substring(1)))
                            oldCur++
                            if (oldRem > 0) oldRem--
                            deletions++
                            continue
                        }
                        '\\' -> {
                            curHunkLines.add(ParsedDiffLine(ProtocolConstants.DIFF_LINE_NO_NEWLINE, 0, 0, line))
                            continue
                        }
                        else -> flushHunk()
                    }
                } else {
                    if (line.startsWith("\\")) {
                        curHunkLines.add(ParsedDiffLine(ProtocolConstants.DIFF_LINE_NO_NEWLINE, 0, 0, line))
                        continue
                    }
                    flushHunk()
                }
            }

            if (line.startsWith("diff --git ")) {
                flushFile()
                startFile()
                headers.add(line)
                val rest = line.removePrefix("diff --git ")
                val bIdx = rest.indexOf(" b/")
                if (bIdx > 0) {
                    headerOld = rest.substring(0, bIdx).trim().removeSurrounding("\"").removePrefix("a/")
                    headerNew = rest.substring(bIdx + 1).trim().removeSurrounding("\"").removePrefix("b/")
                }
                continue
            }
            if (line.startsWith("--- ")) {
                if (!inFile || sawMinus || hunks.isNotEmpty()) {
                    flushFile()
                    startFile()
                }
                sawMinus = true
                headers.add(line)
                val token = line.removePrefix("--- ").substringBefore('\t').trim().removeSurrounding("\"")
                if (token == "/dev/null") {
                    headerOld = ""
                    if (status.isEmpty()) status = "A"
                } else {
                    headerOld = token.removePrefix("a/")
                }
                continue
            }
            if (!inFile) continue
            if (line.startsWith("+++ ")) {
                headers.add(line)
                val token = line.removePrefix("+++ ").substringBefore('\t').trim().removeSurrounding("\"")
                if (token == "/dev/null") {
                    headerNew = ""
                    if (status.isEmpty()) status = "D"
                } else {
                    headerNew = token.removePrefix("b/")
                }
                continue
            }
            if (line.startsWith("@@ ")) {
                val m = hunkHeaderRegex.find(line)
                if (m != null) {
                    flushHunk()
                    curHunkIndex = hunks.size
                    curHunkHeader = line
                    curOldStart = m.groupValues[1].toIntOrNull() ?: 0
                    curOldLines = if (m.groupValues[2].isEmpty()) 1 else (m.groupValues[2].toIntOrNull() ?: 0)
                    curNewStart = m.groupValues[3].toIntOrNull() ?: 0
                    curNewLines = if (m.groupValues[4].isEmpty()) 1 else (m.groupValues[4].toIntOrNull() ?: 0)
                    curHunkLines = mutableListOf()
                    inHunk = true
                    oldCur = curOldStart; newCur = curNewStart; oldRem = curOldLines; newRem = curNewLines
                    continue
                }
            }
            if (hunks.isEmpty() && headerPrefixes.any { line.startsWith(it) }) {
                headers.add(line)
                when {
                    line.startsWith("new file mode ") -> status = "A"
                    line.startsWith("deleted file mode ") -> status = "D"
                    line.startsWith("rename from ") -> {
                        status = "R"
                        renameFrom = line.removePrefix("rename from ").trim().removeSurrounding("\"")
                    }
                    line.startsWith("rename to ") -> {
                        status = "R"
                        renameTo = line.removePrefix("rename to ").trim().removeSurrounding("\"")
                    }
                }
            }
        }
        flushFile()
        return out
    }

    fun formatSingleHunkPatch(file: ParsedDiffFile, hunkIndex: Int): Result<String> = runCatching {
        if (hunkIndex < 0 || hunkIndex >= file.hunks.size) {
            throw IllegalArgumentException("ERR_INVALID_PARAMS: invalid hunk index $hunkIndex")
        }
        val hunk = file.hunks[hunkIndex]
        val sb = StringBuilder()
        var hasMinus = false
        var hasPlus = false
        file.headers.forEach { h ->
            if (h.startsWith("--- ")) hasMinus = true
            else if (h.startsWith("+++ ")) hasPlus = true
            sb.append(h).append('\n')
        }
        val oldPath = file.oldPath.ifBlank { file.path }.replace('\\', '/')
        val newPath = file.newPath.ifBlank { file.path }.replace('\\', '/')
        if (file.headers.isEmpty() || !hasMinus || !hasPlus) {
            if (file.headers.isEmpty()) {
                val dOld = oldPath.ifBlank { newPath }
                val dNew = newPath.ifBlank { oldPath }
                if (dOld.isNotEmpty() && dNew.isNotEmpty()) {
                    sb.append("diff --git a/").append(dOld).append(" b/").append(dNew).append('\n')
                }
                if (file.status == "A") sb.append("new file mode 100644\n")
                else if (file.status == "D") sb.append("deleted file mode 100644\n")
            }
            if (!hasMinus) {
                if (file.status == "A") sb.append("--- /dev/null\n")
                else if (oldPath.isNotEmpty()) sb.append("--- a/").append(oldPath).append('\n')
            }
            if (!hasPlus) {
                if (file.status == "D") sb.append("+++ /dev/null\n")
                else if (newPath.isNotEmpty()) sb.append("+++ b/").append(newPath).append('\n')
            }
        }
        val header = hunk.header.trim().ifEmpty {
            "@@ -${hunk.oldStart},${hunk.oldLines} +${hunk.newStart},${hunk.newLines} @@"
        }
        sb.append(header).append('\n')
        hunk.lines.forEach { ln ->
            when (ln.kind) {
                ProtocolConstants.DIFF_LINE_CONTEXT -> sb.append(' ').append(ln.text).append('\n')
                ProtocolConstants.DIFF_LINE_ADD -> sb.append('+').append(ln.text).append('\n')
                ProtocolConstants.DIFF_LINE_DEL -> sb.append('-').append(ln.text).append('\n')
                ProtocolConstants.DIFF_LINE_NO_NEWLINE -> {
                    when {
                        ln.text.startsWith("\\") -> sb.append(ln.text)
                        ln.text.isEmpty() -> sb.append("\\ No newline at end of file")
                        else -> sb.append("\\ ").append(ln.text)
                    }
                    sb.append('\n')
                }
                else -> throw IllegalArgumentException("ERR_INVALID_PARAMS: unsupported diff line kind ${ln.kind}")
            }
        }
        sb.toString()
    }

    private fun hasSecret(raw: String): Boolean {
        if (raw.isBlank()) return false
        val norm = raw.replace('\\', '/').lowercase()
        if (secretTokens.any { norm.contains(it) } || norm.endsWith("/.aws") || norm == ".aws") return true
        return dotEnvRegex.containsMatchIn(norm)
    }

    private fun isRooted(p: String): Boolean =
        p.startsWith("/") || p.startsWith("\\") || (p.length >= 2 && p[0].isLetter() && p[1] == ':')

    private fun isOutside(target: String, base: String, rootNorm: String): Boolean {
        val t = target.trim().replace('\\', '/')
        if (t.isEmpty()) return false
        if (rootNorm.isEmpty()) return isRooted(t) || t == ".." || t.startsWith("../")
        val resolved = if (isRooted(t)) {
            t
        } else {
            val b = base.trim().replace('\\', '/').trimEnd('/').ifEmpty { rootNorm }
            "$b/$t"
        }
        val normParts = mutableListOf<String>()
        resolved.split('/').forEach { seg ->
            when {
                seg.isEmpty() || seg == "." -> Unit
                seg == ".." -> if (normParts.isNotEmpty()) normParts.removeAt(normParts.lastIndex) else return true
                else -> normParts.add(seg)
            }
        }
        val rootParts = rootNorm.split('/').filter { it.isNotEmpty() && it != "." }
        if (normParts.size < rootParts.size) return true
        return rootParts.indices.any { !normParts[it].equals(rootParts[it], ignoreCase = true) }
    }

    private fun classifyDiffFile(filePath: String): Pair<String, String> {
        val norm = filePath.trim().replace('\\', '/').lowercase().removePrefix("./").removePrefix("/")
        if (norm.isEmpty()) return ProtocolConstants.DIFF_IMPORTANCE_SUPPORTING to "other"
        val segments = norm.split('/')
        val base = segments.last()
        val dirs = if (segments.size > 1) segments.dropLast(1) else emptyList()

        if (base in lockFiles) return ProtocolConstants.DIFF_IMPORTANCE_MUTED to "lockfile"
        dirs.forEach { d -> mutedDirs[d]?.let { return ProtocolConstants.DIFF_IMPORTANCE_MUTED to it } }
        if (base.endsWith(".min.js") || base.endsWith(".min.css")) return ProtocolConstants.DIFF_IMPORTANCE_MUTED to "minified"
        if (base.endsWith(".snap")) return ProtocolConstants.DIFF_IMPORTANCE_MUTED to "snapshot"
        if (base.endsWith("_gen.go") || base.endsWith(".pb.go") || base.endsWith("_pb.go") ||
            base.contains(".generated.") || base.contains("_generated.")
        ) {
            return ProtocolConstants.DIFF_IMPORTANCE_MUTED to "generated"
        }
        val dotIdx = base.lastIndexOf('.')
        val ext = if (dotIdx >= 0) base.substring(dotIdx) else ""
        val stem = if (dotIdx >= 0) base.substring(0, dotIdx) else base
        if (base.endsWith("_test.go") || base.contains(".test.") || base.contains(".spec.") ||
            stem.endsWith("_test") || stem.endsWith("_spec")
        ) {
            return ProtocolConstants.DIFF_IMPORTANCE_MUTED to "test"
        }
        dirs.forEach { d -> supportingDirs[d]?.let { return ProtocolConstants.DIFF_IMPORTANCE_SUPPORTING to it } }
        if (base == "makefile" || base == "dockerfile" || base.startsWith("dockerfile.") || base.endsWith(".dockerfile")) {
            return ProtocolConstants.DIFF_IMPORTANCE_SUPPORTING to "build"
        }
        if (base in setOf("go.mod", "package.json", "tsconfig.json", "cargo.toml")) {
            return ProtocolConstants.DIFF_IMPORTANCE_SUPPORTING to "manifest"
        }
        if (base in setOf(".gitignore", ".editorconfig", "license") || base.startsWith("license.")) {
            return ProtocolConstants.DIFF_IMPORTANCE_SUPPORTING to "meta"
        }
        when (ext) {
            ".md", ".mdx", ".txt", ".rst" -> return ProtocolConstants.DIFF_IMPORTANCE_SUPPORTING to "docs"
            ".json", ".toml", ".yaml", ".yml", ".ini", ".cfg", ".env" -> return ProtocolConstants.DIFF_IMPORTANCE_SUPPORTING to "config"
            ".sh", ".ps1", ".bat", ".cmd" -> return ProtocolConstants.DIFF_IMPORTANCE_SUPPORTING to "script"
        }
        if (ext in coreExts) return ProtocolConstants.DIFF_IMPORTANCE_CORE to "source"
        return ProtocolConstants.DIFF_IMPORTANCE_SUPPORTING to "other"
    }

    private fun importanceRank(importance: String): Int = when (importance) {
        ProtocolConstants.DIFF_IMPORTANCE_CORE -> 0
        ProtocolConstants.DIFF_IMPORTANCE_SUPPORTING -> 1
        else -> 2
    }

    private val officeDeliverableExts = setOf(
        ".xlsx", ".xls", ".xlsm", ".ods", ".csv", ".tsv",
        ".docx", ".doc", ".odt", ".rtf",
        ".pptx", ".ppt", ".odp",
        ".pdf",
        ".md", ".mdx", ".markdown", ".txt",
        ".png", ".jpg", ".jpeg", ".webp", ".svg",
    )

    private val officeSpreadsheetExts = setOf(".xlsx", ".xls", ".xlsm", ".xlsb", ".ods", ".csv", ".tsv", ".numbers")
    private val officeDocumentExts = setOf(".docx", ".doc", ".docm", ".odt", ".rtf", ".md", ".mdx", ".markdown", ".txt", ".rst", ".pages", ".tex", ".wps")
    private val officePresentationExts = setOf(".pptx", ".ppt", ".pptm", ".odp", ".key", ".dps")
    private val officeImageExts = setOf(".png", ".jpg", ".jpeg", ".webp", ".gif", ".svg", ".bmp", ".tif", ".tiff", ".ico", ".heic", ".avif")
    private val officeDataExts = setOf(".json", ".jsonl", ".ndjson", ".yaml", ".yml", ".toml", ".xml", ".parquet", ".sqlite", ".sqlite3", ".db", ".ini", ".cfg", ".properties", ".env")
    private val officeCodeExts = coreExts + setOf(".sh", ".bash", ".zsh", ".ps1", ".bat", ".cmd", ".htm", ".r", ".m")

    fun classifyArtifactCategory(filePath: String): String {
        val ext = normalizedFileExt(filePath)
        return when (ext) {
            in officeSpreadsheetExts -> ProtocolConstants.ARTIFACT_CATEGORY_SPREADSHEET
            in officeDocumentExts -> ProtocolConstants.ARTIFACT_CATEGORY_DOCUMENT
            in officePresentationExts -> ProtocolConstants.ARTIFACT_CATEGORY_PRESENTATION
            ".pdf" -> ProtocolConstants.ARTIFACT_CATEGORY_PDF
            in officeImageExts -> ProtocolConstants.ARTIFACT_CATEGORY_IMAGE
            in officeDataExts -> ProtocolConstants.ARTIFACT_CATEGORY_DATA
            in officeCodeExts -> ProtocolConstants.ARTIFACT_CATEGORY_CODE
            else -> ProtocolConstants.ARTIFACT_CATEGORY_OTHER
        }
    }

    fun isOfficeDeliverableExt(filePath: String): Boolean =
        normalizedFileExt(filePath) in officeDeliverableExts

    fun orderDiffFilesForWorkspace(
        files: List<DiffFileStat>,
        mode: String,
        workspaceKind: String,
    ): List<OrderedDiffFile> {
        if (workspaceKind.trim().lowercase() != ProtocolConstants.WORKSPACE_KIND_FOLDER) {
            return orderDiffFiles(files, mode)
        }
        if (files.isEmpty()) return emptyList()
        val list = files.mapIndexed { idx, st ->
            val (imp, reason) = classifyDiffFileForOffice(st.path)
            OrderedDiffFile(originalIdx = idx, stat = st, importance = imp, reason = reason)
        }
        if (mode.trim().lowercase() == ProtocolConstants.DIFF_ORDER_ALPHA) {
            return list.sortedWith(compareBy<OrderedDiffFile> { it.stat.path }.thenBy { it.originalIdx })
        }
        data class SortableDiffFile(
            val item: OrderedDiffFile,
            val rank: Int,
            val magnitude: Int,
            val modifiedAtMs: Long?,
        )
        return list
            .map { entry ->
                SortableDiffFile(
                    item = entry,
                    rank = importanceRank(entry.importance),
                    magnitude = entry.stat.additions + entry.stat.deletions,
                    modifiedAtMs = IsoTimeParser.parseEpochMillis(entry.stat.modifiedAt),
                )
            }
            .sortedWith(
                Comparator { a, b ->
                    val rankDiff = a.rank.compareTo(b.rank)
                    if (rankDiff != 0) return@Comparator rankDiff
                    val magDiff = b.magnitude.compareTo(a.magnitude)
                    if (magDiff != 0) return@Comparator magDiff
                    val aMod = a.modifiedAtMs
                    val bMod = b.modifiedAtMs
                    if ((aMod != null) != (bMod != null)) {
                        return@Comparator if (aMod != null) -1 else 1
                    }
                    if (aMod != null && bMod != null && aMod != bMod) {
                        return@Comparator bMod.compareTo(aMod)
                    }
                    if (a.item.stat.sizeBytes != b.item.stat.sizeBytes) {
                        return@Comparator b.item.stat.sizeBytes.compareTo(a.item.stat.sizeBytes)
                    }
                    val pathDiff = a.item.stat.path.compareTo(b.item.stat.path)
                    if (pathDiff != 0) return@Comparator pathDiff
                    a.item.originalIdx.compareTo(b.item.originalIdx)
                },
            )
            .map { it.item }
    }

    fun extractMarkdownTables(markdown: String): List<MarkdownTableDto> {
        val lines = splitNormalizedLines(markdown)
        val tables = mutableListOf<MarkdownTableDto>()
        var inFence = false
        var fenceChar = '\u0000'
        var fenceLen = 0

        var i = 0
        while (i < lines.size) {
            val line = lines[i]
            val fence = parseFenceLine(line)
            if (fence != null) {
                if (!inFence) {
                    inFence = true
                    fenceChar = fence.first
                    fenceLen = fence.second
                    i++
                    continue
                }
                if (fence.first == fenceChar && fence.second >= fenceLen &&
                    line.trim().trimStart(fenceChar).trim().isEmpty()
                ) {
                    inFence = false
                    fenceChar = '\u0000'
                    fenceLen = 0
                    i++
                    continue
                }
            }
            if (inFence || i + 1 >= lines.size) {
                i++
                continue
            }
            if (!hasUnescapedPipe(line) || !hasUnescapedPipe(lines[i + 1])) {
                i++
                continue
            }
            val headers = splitGFMTableRow(line)
            val aligns = parseGFMDelimiterRow(lines[i + 1])
            if (headers == null || aligns == null || headers.isEmpty() || headers.size != aligns.size) {
                i++
                continue
            }
            val rows = mutableListOf<List<String>>()
            var j = i + 2
            while (j < lines.size) {
                val bodyLine = lines[j]
                if (bodyLine.trim().isEmpty() || parseFenceLine(bodyLine) != null || !hasUnescapedPipe(bodyLine)) {
                    break
                }
                val cells = splitGFMTableRow(bodyLine) ?: break
                val row = List(headers.size) { c -> if (c < cells.size) cells[c] else "" }
                rows.add(row)
                j++
            }
            tables.add(
                MarkdownTableDto(
                    index = tables.size,
                    headers = headers,
                    alignments = aligns,
                    rows = rows,
                ),
            )
            i = j
        }
        return tables
    }

    fun formatMarkdownTableTSV(table: MarkdownTableDto): String {
        val sb = StringBuilder()
        var first = true
        fun writeRow(cells: List<String>) {
            if (!first) sb.append('\n')
            first = false
            cells.forEachIndexed { idx, raw ->
                if (idx > 0) sb.append('\t')
                val clean = cleanTableCellForExport(raw)
                if (clean.any { it == '\t' || it == '\n' || it == '\r' || it == '"' }) {
                    sb.append('"').append(clean.replace("\"", "\"\"")).append('"')
                } else {
                    sb.append(clean)
                }
            }
        }
        if (table.headers.isNotEmpty()) writeRow(table.headers)
        table.rows.forEach(::writeRow)
        return sb.toString()
    }

    fun formatMarkdownTableCSV(table: MarkdownTableDto): String =
        formatMarkdownTableCSV(table, withBom = false)

    fun formatMarkdownTableCSV(table: MarkdownTableDto, withBom: Boolean): String {
        val sb = StringBuilder()
        if (withBom) sb.append('\uFEFF')
        fun writeRow(cells: List<String>) {
            cells.forEachIndexed { idx, raw ->
                if (idx > 0) sb.append(',')
                val clean = cleanTableCellForExport(raw)
                if (clean.any { it == ',' || it == '"' || it == '\r' || it == '\n' }) {
                    sb.append('"').append(clean.replace("\"", "\"\"")).append('"')
                } else {
                    sb.append(clean)
                }
            }
            sb.append("\r\n")
        }
        if (table.headers.isNotEmpty()) writeRow(table.headers)
        table.rows.forEach(::writeRow)
        return sb.toString()
    }

    fun stripMarkdownToPlainText(markdown: String): String {
        val lines = splitNormalizedLines(markdown)
        val out = mutableListOf<String>()
        var inFence = false
        var fenceChar = '\u0000'
        var fenceLen = 0

        var i = 0
        while (i < lines.size) {
            val line = lines[i]
            val fence = parseFenceLine(line)
            if (fence != null) {
                if (!inFence) {
                    inFence = true
                    fenceChar = fence.first
                    fenceLen = fence.second
                    i++
                    continue
                }
                if (fence.first == fenceChar && fence.second >= fenceLen &&
                    line.trim().trimStart(fenceChar).trim().isEmpty()
                ) {
                    inFence = false
                    fenceChar = '\u0000'
                    fenceLen = 0
                    i++
                    continue
                }
            }
            if (inFence) {
                out.add(line)
                i++
                continue
            }

            if (i + 1 < lines.size && hasUnescapedPipe(line) && hasUnescapedPipe(lines[i + 1])) {
                val headers = splitGFMTableRow(line)
                val aligns = parseGFMDelimiterRow(lines[i + 1])
                if (headers != null && aligns != null && headers.size == aligns.size) {
                    val rows = mutableListOf<List<String>>()
                    var j = i + 2
                    while (j < lines.size) {
                        val bodyLine = lines[j]
                        if (bodyLine.trim().isEmpty() || !hasUnescapedPipe(bodyLine) || parseFenceLine(bodyLine) != null) {
                            break
                        }
                        val cells = splitGFMTableRow(bodyLine) ?: break
                        rows.add(List(headers.size) { c -> if (c < cells.size) cells[c] else "" })
                        j++
                    }
                    val tsv = formatMarkdownTableTSV(
                        MarkdownTableDto(headers = headers, alignments = aligns, rows = rows),
                    )
                    out.addAll(tsv.split('\n'))
                    i = j
                    continue
                }
            }

            val trimmed = line.trim()
            if (trimmed.isEmpty() || isHorizontalRule(trimmed)) {
                if (out.isNotEmpty() && out.last().isNotEmpty()) out.add("")
                i++
                continue
            }

            val heading = parseATXHeading(line)
            if (heading != null) {
                out.add(stripInlineMarkdown(heading.second))
                i++
                continue
            }

            var work = line
            while (true) {
                val ltrim = work.trimStart(' ', '\t')
                if (ltrim.startsWith(">")) {
                    work = ltrim.removePrefix(">").removePrefix(" ")
                } else {
                    break
                }
            }

            val rest = work.trimStart(' ', '\t')
            val indent = work.substring(0, work.length - rest.length)
            when {
                rest.startsWith("- [x] ") || rest.startsWith("- [X] ") ||
                    rest.startsWith("* [x] ") || rest.startsWith("* [X] ") ->
                    out.add("$indent[x] ${stripInlineMarkdown(rest.substring(6))}")
                rest.startsWith("- [ ] ") || rest.startsWith("* [ ] ") ->
                    out.add("$indent[ ] ${stripInlineMarkdown(rest.substring(6))}")
                rest.startsWith("- ") || rest.startsWith("* ") || rest.startsWith("+ ") ->
                    out.add("$indent• ${stripInlineMarkdown(rest.substring(2))}")
                else ->
                    out.add(stripInlineMarkdown(work))
            }
            i++
        }

        while (out.isNotEmpty() && out.last().isBlank()) out.removeAt(out.lastIndex)
        while (out.isNotEmpty() && out.first().isBlank()) out.removeAt(0)
        return out.joinToString("\n")
    }

    fun extractMarkdownOutline(markdown: String): List<OutlineHeadingDto> {
        val lines = splitNormalizedLines(markdown)
        val headings = mutableListOf<OutlineHeadingDto>()
        val slugCounts = HashMap<String, Int>()
        var inFence = false
        var fenceChar = '\u0000'
        var fenceLen = 0

        for (i in lines.indices) {
            val line = lines[i]
            val fence = parseFenceLine(line)
            if (fence != null) {
                if (!inFence) {
                    inFence = true
                    fenceChar = fence.first
                    fenceLen = fence.second
                    continue
                }
                if (fence.first == fenceChar && fence.second >= fenceLen &&
                    line.trim().trimStart(fenceChar).trim().isEmpty()
                ) {
                    inFence = false
                    fenceChar = '\u0000'
                    fenceLen = 0
                    continue
                }
            }
            if (inFence) continue

            val heading = parseATXHeading(line) ?: continue
            val title = stripInlineMarkdown(heading.second).trim()
            if (title.isEmpty()) continue
            val baseSlug = generateHeadingSlug(title)
            val count = slugCounts[baseSlug] ?: 0
            val slug = if (count > 0) "$baseSlug-$count" else baseSlug
            slugCounts[baseSlug] = count + 1
            headings.add(
                OutlineHeadingDto(
                    level = heading.first,
                    title = title,
                    slug = slug,
                    line = i + 1,
                ),
            )
        }
        return headings
    }

    private fun normalizedFileExt(filePath: String): String {
        val norm = filePath.trim().replace('\\', '/')
        if (norm.isEmpty()) return ""
        val base = norm.substringAfterLast('/')
        val dot = base.lastIndexOf('.')
        return if (dot >= 0) base.substring(dot).lowercase() else ""
    }

    private fun classifyDiffFileForOffice(filePath: String): Pair<String, String> {
        val norm = filePath.trim().replace('\\', '/').lowercase().removePrefix("./").removePrefix("/")
        if (norm.isEmpty()) return ProtocolConstants.DIFF_IMPORTANCE_SUPPORTING to "other"
        val segments = norm.split('/')
        val base = segments.last()
        val dirs = if (segments.size > 1) segments.dropLast(1) else emptyList()

        if (base.startsWith("~$") ||
            base.startsWith(".~lock.") ||
            base == ".ds_store" ||
            base == "thumbs.db" ||
            base == "desktop.ini" ||
            base.endsWith(".tmp") ||
            base.endsWith(".bak") ||
            base.endsWith(".swp")
        ) {
            return ProtocolConstants.DIFF_IMPORTANCE_MUTED to "temp"
        }
        for (seg in dirs) {
            if (seg == ".skein") return ProtocolConstants.DIFF_IMPORTANCE_MUTED to "internal"
            mutedDirs[seg]?.let { return ProtocolConstants.DIFF_IMPORTANCE_MUTED to it }
        }
        if (base == ".skein") return ProtocolConstants.DIFF_IMPORTANCE_MUTED to "internal"
        if (base in lockFiles) return ProtocolConstants.DIFF_IMPORTANCE_MUTED to "lockfile"
        if (base.endsWith(".min.js") || base.endsWith(".min.css")) return ProtocolConstants.DIFF_IMPORTANCE_MUTED to "minified"
        if (base.endsWith(".snap")) return ProtocolConstants.DIFF_IMPORTANCE_MUTED to "snapshot"

        if (isOfficeDeliverableExt(norm)) {
            return ProtocolConstants.DIFF_IMPORTANCE_CORE to classifyArtifactCategory(norm)
        }

        val dotIdx = base.lastIndexOf('.')
        val ext = if (dotIdx >= 0) base.substring(dotIdx) else ""
        when (ext) {
            ".sh", ".bash", ".zsh", ".ps1", ".bat", ".cmd" -> return ProtocolConstants.DIFF_IMPORTANCE_SUPPORTING to "script"
            ".json", ".toml", ".yaml", ".yml", ".ini", ".cfg", ".env", ".xml" -> return ProtocolConstants.DIFF_IMPORTANCE_SUPPORTING to "config"
        }
        if (ext in coreExts) return ProtocolConstants.DIFF_IMPORTANCE_SUPPORTING to "code"
        return ProtocolConstants.DIFF_IMPORTANCE_SUPPORTING to "other"
    }

    private fun splitNormalizedLines(s: String): List<String> =
        s.replace("\r\n", "\n").replace("\r", "\n").split('\n')

    private fun parseFenceLine(line: String): Pair<Char, Int>? {
        var i = 0
        while (i < line.length && i < 3 && line[i] == ' ') i++
        if (i >= line.length) return null
        val ch = line[i]
        if (ch != '`' && ch != '~') return null
        var j = i
        while (j < line.length && line[j] == ch) j++
        val n = j - i
        if (n < 3) return null
        if (ch == '`' && line.indexOf('`', j) >= 0) return null
        return ch to n
    }

    private fun parseATXHeading(line: String): Pair<Int, String>? {
        var i = 0
        while (i < line.length && i < 3 && line[i] == ' ') i++
        var j = i
        while (j < line.length && line[j] == '#') j++
        val level = j - i
        if (level !in 1..6) return null
        if (j < line.length && line[j] != ' ' && line[j] != '\t') return null
        var rest = line.substring(j).trim()
        val trimmedRight = rest.trimEnd('#')
        if (trimmedRight.length < rest.length) {
            if (trimmedRight.isEmpty() || trimmedRight.endsWith(" ") || trimmedRight.endsWith("\t")) {
                rest = trimmedRight.trim()
            }
        }
        return level to rest
    }

    private fun isHorizontalRule(trimmed: String): Boolean {
        if (trimmed.length < 3) return false
        var marker = '\u0000'
        var count = 0
        for (ch in trimmed) {
            if (ch == ' ' || ch == '\t') continue
            if (ch != '-' && ch != '*' && ch != '_') return false
            if (marker == '\u0000') marker = ch else if (ch != marker) return false
            count++
        }
        return count >= 3
    }

    private fun hasUnescapedPipe(line: String): Boolean {
        var escaped = false
        for (ch in line) {
            if (escaped) {
                escaped = false
                continue
            }
            if (ch == '\\') {
                escaped = true
                continue
            }
            if (ch == '|') return true
        }
        return false
    }

    internal fun splitGFMTableRow(line: String): List<String>? {
        val trimmed = line.trim()
        if (trimmed.isEmpty()) return null

        fun hasMatchingBackticks(str: String, fromIndex: Int, tickCount: Int): Boolean {
            var pos = fromIndex
            while (pos < str.length) {
                if (str[pos] == '`') {
                    var c = 0
                    while (pos + c < str.length && str[pos + c] == '`') c++
                    if (c == tickCount) return true
                    pos += c
                } else {
                    pos++
                }
            }
            return false
        }

        val rawCells = mutableListOf<String>()
        val cur = StringBuilder()
        var i = 0
        var inBacktickCount = 0
        var sawUnescapedPipe = false
        var lastCharWasUnescapedPipe = false

        while (i < trimmed.length) {
            val ch = trimmed[i]
            if (ch == '\\' && inBacktickCount == 0) {
                var bs = 0
                while (i + bs < trimmed.length && trimmed[i + bs] == '\\') bs++
                if (i + bs < trimmed.length && trimmed[i + bs] == '|') {
                    if (bs % 2 == 1) {
                        repeat(bs - 1) { cur.append('\\') }
                        cur.append('|')
                        i += bs + 1
                        lastCharWasUnescapedPipe = false
                        continue
                    } else {
                        repeat(bs) { cur.append('\\') }
                        i += bs
                        lastCharWasUnescapedPipe = false
                        continue
                    }
                }
                repeat(bs) { cur.append('\\') }
                i += bs
                lastCharWasUnescapedPipe = false
                continue
            }
            if (ch == '`') {
                var count = 0
                while (i + count < trimmed.length && trimmed[i + count] == '`') count++
                if (inBacktickCount == 0) {
                    if (hasMatchingBackticks(trimmed, i + count, count)) {
                        inBacktickCount = count
                    }
                } else if (inBacktickCount == count) {
                    inBacktickCount = 0
                }
                repeat(count) { cur.append('`') }
                i += count
                lastCharWasUnescapedPipe = false
                continue
            }
            if (ch == '|' && inBacktickCount == 0) {
                sawUnescapedPipe = true
                lastCharWasUnescapedPipe = (i == trimmed.lastIndex)
                rawCells.add(cur.toString())
                cur.setLength(0)
                i++
                continue
            }
            cur.append(ch)
            lastCharWasUnescapedPipe = false
            i++
        }
        if (!sawUnescapedPipe) return null
        rawCells.add(cur.toString())

        var start = 0
        var end = rawCells.size
        if (trimmed.startsWith("|") && start < end && rawCells[start].isBlank()) {
            val isOuterPipedRow = line.startsWith("|") || lastCharWasUnescapedPipe
            if (isOuterPipedRow) {
                start++
            }
        }
        if (lastCharWasUnescapedPipe && end > start && rawCells[end - 1].isBlank()) {
            end--
        }
        val result = rawCells.subList(start, end).map { it.trim() }
        return if (result.isNotEmpty()) result else null
    }

    private fun parseGFMDelimiterRow(line: String): List<String>? {
        val cells = splitGFMTableRow(line) ?: return null
        if (cells.isEmpty()) return null
        val aligns = ArrayList<String>(cells.size)
        for (raw in cells) {
            val c = raw.trim()
            if (c.isEmpty()) return null
            val left = c.startsWith(":")
            val right = c.endsWith(":")
            val inner = c.removePrefix(":").removeSuffix(":")
            if (inner.isEmpty() || inner.any { it != '-' }) return null
            aligns.add(
                when {
                    left && right -> "center"
                    left -> "left"
                    right -> "right"
                    else -> ""
                },
            )
        }
        return aligns
    }

    private fun cleanTableCellForExport(cell: String): String =
        stripInlineMarkdown(replaceHtmlBreaks(cell, "\n")).trim()

    internal fun replaceHtmlBreaks(s: String, repl: String): String {
        if (s.length < 4 || s.indexOf('<') < 0) return s
        val sb = StringBuilder(s.length)
        var i = 0
        while (i < s.length) {
            if (i + 3 < s.length &&
                s[i] == '<' &&
                (s[i + 1] == 'b' || s[i + 1] == 'B') &&
                (s[i + 2] == 'r' || s[i + 2] == 'R')
            ) {
                val end = s.indexOf('>', i + 3)
                if (end >= 0) {
                    var j = i + 3
                    while (j < end && s[j].isWhitespace()) j++
                    var k = end
                    while (k > j && s[k - 1].isWhitespace()) k--
                    val innerLen = k - j
                    if (innerLen == 0 || (innerLen == 1 && s[j] == '/')) {
                        sb.append(repl)
                        i = end + 1
                        continue
                    }
                }
            }
            sb.append(s[i])
            i++
        }
        return sb.toString()
    }

    private fun stripInlineMarkdown(s: String): String {
        if (s.isEmpty()) return ""
        val sb = StringBuilder(s.length)
        var i = 0
        while (i < s.length) {
            if (s[i] == '\\' && i + 1 < s.length && isMarkdownEscapable(s[i + 1])) {
                sb.append(s[i + 1])
                i += 2
                continue
            }
            if (s[i] == '`') {
                var ticks = 0
                while (i + ticks < s.length && s[i + ticks] == '`') ticks++
                val delim = s.substring(i, i + ticks)
                val end = s.indexOf(delim, i + ticks)
                if (end >= 0) {
                    var content = s.substring(i + ticks, end)
                    if (content.length >= 2 && content.startsWith(" ") && content.endsWith(" ") && content.trim().isNotEmpty()) {
                        content = content.substring(1, content.length - 1)
                    }
                    sb.append(content)
                    i = end + ticks
                    continue
                }
            }
            if (s[i] == '!' && i + 1 < s.length && s[i + 1] == '[') {
                val parsed = parseMarkdownLink(s, i + 1)
                if (parsed != null) {
                    sb.append(stripInlineMarkdown(parsed.first))
                    i = parsed.second
                    continue
                }
            }
            if (s[i] == '[') {
                val parsed = parseMarkdownLink(s, i)
                if (parsed != null) {
                    sb.append(stripInlineMarkdown(parsed.first))
                    i = parsed.second
                    continue
                }
            }
            if (s.startsWith("~~", i)) {
                val end = s.indexOf("~~", i + 2)
                if (end > i + 2) {
                    sb.append(stripInlineMarkdown(s.substring(i + 2, end)))
                    i = end + 2
                    continue
                }
            }
            if (s.startsWith("**", i)) {
                val end = s.indexOf("**", i + 2)
                if (end > i + 2) {
                    sb.append(stripInlineMarkdown(s.substring(i + 2, end)))
                    i = end + 2
                    continue
                }
            }
            if (s.startsWith("__", i) && isDelimiterWordBoundaryBefore(s, i)) {
                val end = s.indexOf("__", i + 2)
                if (end > i + 2 && isDelimiterWordBoundaryAfter(s, end + 2)) {
                    sb.append(stripInlineMarkdown(s.substring(i + 2, end)))
                    i = end + 2
                    continue
                }
            }
            if (s[i] == '*' && i + 1 < s.length && s[i + 1] != ' ' && s[i + 1] != '*') {
                val end = s.indexOf('*', i + 1)
                if (end > i + 1 && s[end - 1] != ' ') {
                    sb.append(stripInlineMarkdown(s.substring(i + 1, end)))
                    i = end + 1
                    continue
                }
            }
            if (s[i] == '_' && i + 1 < s.length && s[i + 1] != ' ' && s[i + 1] != '_' && isDelimiterWordBoundaryBefore(s, i)) {
                val end = s.indexOf('_', i + 1)
                if (end > i + 1 && s[end - 1] != ' ' && isDelimiterWordBoundaryAfter(s, end + 1)) {
                    sb.append(stripInlineMarkdown(s.substring(i + 1, end)))
                    i = end + 1
                    continue
                }
            }
            sb.append(s[i])
            i++
        }
        return sb.toString()
    }

    private fun isMarkdownEscapable(ch: Char): Boolean =
        ch in "\\`*_{}[]()#+-.!|~"

    private fun isDelimiterWordBoundaryBefore(s: String, idx: Int): Boolean =
        idx <= 0 || (!s[idx - 1].isLetterOrDigit())

    private fun isDelimiterWordBoundaryAfter(s: String, idx: Int): Boolean =
        idx >= s.length || (!s[idx].isLetterOrDigit())

    private fun parseMarkdownLink(s: String, openBracket: Int): Pair<String, Int>? {
        if (openBracket >= s.length || s[openBracket] != '[') return null
        var depth = 0
        var closeBracket = -1
        var i = openBracket
        while (i < s.length) {
            if (s[i] == '\\') {
                i += 2
                continue
            }
            if (s[i] == '[') depth++
            else if (s[i] == ']') {
                depth--
                if (depth == 0) {
                    closeBracket = i
                    break
                }
            }
            i++
        }
        if (closeBracket < 0 || closeBracket + 1 >= s.length || s[closeBracket + 1] != '(') return null
        var pDepth = 0
        var closeParen = -1
        var j = closeBracket + 1
        while (j < s.length) {
            if (s[j] == '\\') {
                j += 2
                continue
            }
            if (s[j] == '(') pDepth++
            else if (s[j] == ')') {
                pDepth--
                if (pDepth == 0) {
                    closeParen = j
                    break
                }
            }
            j++
        }
        if (closeParen < 0) return null
        return s.substring(openBracket + 1, closeBracket) to (closeParen + 1)
    }

    private fun generateHeadingSlug(title: String): String {
        val sb = StringBuilder()
        var prevHyphen = false
        for (ch in title.trim().lowercase()) {
            when {
                ch.isLetterOrDigit() -> {
                    sb.append(ch)
                    prevHyphen = false
                }
                ch == '-' -> {
                    sb.append('-')
                    prevHyphen = true
                }
                ch == '_' -> {
                    sb.append('_')
                    prevHyphen = false
                }
                ch.isWhitespace() -> {
                    if (sb.isNotEmpty() && !prevHyphen) {
                        sb.append('-')
                        prevHyphen = true
                    }
                }
            }
        }
        return sb.toString().trim('-').ifEmpty { "section" }
    }
}
