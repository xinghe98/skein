import Foundation

// MARK: - Client Update & Event Payloads

public struct SecurityAlertEvent: Sendable, Equatable, Identifiable {
    public var id: String { "\(hostId):\(errorCode):\(actual)" }
    public let hostId: String
    public let hostName: String
    public let errorCode: String
    public let expected: String
    public let actual: String

    public init(hostId: String, hostName: String, errorCode: String, expected: String, actual: String) {
        self.hostId = hostId
        self.hostName = hostName
        self.errorCode = errorCode
        self.expected = expected
        self.actual = actual
    }
}

public struct ClientSnapshotUpdate: Sendable {
    public let snapshot: StateSnapshot
    public let digests: [String: SessionDigest]
    public let groupedSessions: [SidebarGroup]
    public let attentionBuckets: AttentionBucketsDto
    public let liveActivitySnapshot: LiveActivitySnapshotDto?
    public let activeTimelineItems: [TimelineRenderItemDto]?
    public let activeActivitySummary: ActivitySummary?
    public let activeSessionId: String?
    public let partial: Bool
    public let changedSessionIds: Set<String>
    public let revision: Int64
}

public enum IosSkeinClientEvent: Sendable {
    case snapshotUpdated(ClientSnapshotUpdate)
    case tokenRotated(hostId: String, newToken: String)
    case tokenExpired(hostId: String, reason: String)
    case securityAlert(SecurityAlertEvent)
    case syncProgress(hostId: String, replayed: Int64, target: Int64, done: Bool)
    case ptyOutput(ptyId: String, data: Data)
    case ptyClosed(ptyId: String, errorMessage: String)
    case connectionEvent(hostId: String, mode: String, connected: Bool, errCode: String)
    case hostSeqAdvanced(hostId: String, seq: Int64)
}

public enum IosSkeinBridgeError: Error, LocalizedError, Sendable {
    case unlinked
    case remote(message: String)
    case rpc(code: String, message: String, args: [String: String] = [:])
    case decoding(method: String, underlying: String)

    public var errorDescription: String? {
        switch self {
        case .unlinked: return "ERR_BRIDGE_UNLINKED"
        case .remote(let msg): return msg
        case .rpc(let code, let message, _): return message.isEmpty ? code : message
        case .decoding(let method, let detail): return "\(method): \(detail)"
        }
    }
}

// MARK: - Thread-Safe Background Bridge Client

public final class IosSkeinClient: @unchecked Sendable {
    private static let rawStringOkPrefix = "\u{0001}"
    private static let coalescedRevisionPrefix = "\u{0002}"

    private let bridge: IosNativeBridgeDelegate
    private let workQueue = DispatchQueue(label: "io.github.xinghe98.skein.bridge.work", qos: .userInitiated)
    private let snapshotQueue = DispatchQueue(label: "io.github.xinghe98.skein.bridge.snapshot", qos: .userInitiated)
    private let lock = NSLock()
    private let encoder = JSONEncoder()
    private let decoder = JSONDecoder()

    private var sinkAdapter: ClientEventSinkAdapter?
    private var eventHandler: (@Sendable (IosSkeinClientEvent) -> Void)?

    private var currentSnapshot = StateSnapshot()
    private var storedRevsJSON: String = ""
    private var lastRevision: Int64 = 0
    // Monotonic UI publish sequence; mutated only on snapshotQueue (all publish paths run there).
    private var publishSeq: Int64 = 0
    private var snapshotRefreshScheduled = false
    private var snapshotImmediatePending = false
    private var hydratingHosts: Set<String> = []
    private var hydratedHosts: Set<String> = []
    private var preferredGroupMode: SessionGroupMode = .projects
    private var preferredSortOrder: SessionSortOrder = .updated
    private var preferredQuery: String = ""
    private var activeThreadSessionId: String?

    public var isLinked: Bool { bridge.isLinked }

    public init(bridge: IosNativeBridgeDelegate) {
        self.bridge = bridge
    }

    public func start(onEvent: @escaping @Sendable (IosSkeinClientEvent) -> Void) {
        lock.lock()
        eventHandler = onEvent
        let adapter = ClientEventSinkAdapter(client: self)
        sinkAdapter = adapter
        lock.unlock()
        bridge.registerListeners(sink: adapter)
    }

    public func stop() {
        bridge.registerListeners(sink: nil)
        lock.lock()
        eventHandler = nil
        sinkAdapter = nil
        lock.unlock()
    }

    public func setPreferredGrouping(mode: SessionGroupMode, sortOrder: SessionSortOrder, query: String) {
        lock.lock()
        preferredGroupMode = mode
        preferredSortOrder = sortOrder
        preferredQuery = query
        lock.unlock()
    }

    public func setActiveThreadSessionId(_ sessionId: String?) {
        lock.lock()
        activeThreadSessionId = sessionId?.trimmingCharacters(in: .whitespacesAndNewlines)
        lock.unlock()
    }

    // MARK: - Envelope Invocation Helpers

    private func serializeArgs(_ args: [Any]) throws -> String {
        if args.isEmpty { return "[]" }
        let data = try JSONSerialization.data(withJSONObject: args, options: [])
        return String(data: data, encoding: .utf8) ?? "[]"
    }

    private func invokeRawString(_ method: String, argsJson: String) throws -> String {
        let response = bridge.invoke(method: method, argsJson: argsJson)
        if response.hasPrefix(Self.rawStringOkPrefix) {
            return String(response.dropFirst(Self.rawStringOkPrefix.count))
        }
        guard let data = response.data(using: .utf8),
              let obj = try? JSONSerialization.jsonObject(with: data, options: []) as? [String: Any] else {
            throw IosSkeinBridgeError.remote(message: response.isEmpty ? "ERR_INTERNAL" : response)
        }
        if let ok = obj["ok"] as? Bool, !ok {
            throw Self.decodeEnvelopeError(obj)
        }
        if let errMsg = obj["error"] as? String, !errMsg.isEmpty, (obj["ok"] as? Bool) != true {
            throw IosSkeinBridgeError.remote(message: errMsg)
        }
        if let str = obj["result"] as? String {
            return str
        }
        if obj["result"] is NSNull || obj["result"] == nil {
            return ""
        }
        if let resultObj = obj["result"],
           let resultData = try? JSONSerialization.data(withJSONObject: resultObj, options: []),
           let serialized = String(data: resultData, encoding: .utf8) {
            return serialized
        }
        return ""
    }

    private func invokeRawString(_ method: String, args: [Any] = []) throws -> String {
        try invokeRawString(method, argsJson: try serializeArgs(args))
    }

    private func invokeBool(_ method: String, args: [Any] = []) throws -> Bool {
        let argsJson = try serializeArgs(args)
        let response = bridge.invoke(method: method, argsJson: argsJson)
        guard let data = response.data(using: .utf8),
              let obj = try? JSONSerialization.jsonObject(with: data, options: []) as? [String: Any] else {
            return false
        }
        if let ok = obj["ok"] as? Bool, !ok {
            throw Self.decodeEnvelopeError(obj)
        }
        return (obj["result"] as? Bool) ?? false
    }

    private func invokeVoid(_ method: String, args: [Any] = []) async throws {
        let argsJson = try serializeArgs(args)
        try await runOnWorkQueue {
            _ = try self.invokeRawString(method, argsJson: argsJson)
        }
    }

    private func invokeStringAsync(_ method: String, args: [Any] = []) async throws -> String {
        let argsJson = try serializeArgs(args)
        return try await runOnWorkQueue {
            try self.invokeRawString(method, argsJson: argsJson)
        }
    }

    private func invokeDecode<T: Decodable & Sendable>(_ method: String, args: [Any] = [], as type: T.Type = T.self) async throws -> T {
        let raw = try await invokeStringAsync(method, args: args)
        guard let data = raw.data(using: .utf8) else {
            throw IosSkeinBridgeError.decoding(method: method, underlying: "Invalid UTF-8")
        }
        do {
            return try decoder.decode(T.self, from: data)
        } catch {
            throw IosSkeinBridgeError.decoding(method: method, underlying: error.localizedDescription)
        }
    }

    private func encodeJSON<T: Encodable>(_ value: T) throws -> String {
        let data = try encoder.encode(value)
        return String(data: data, encoding: .utf8) ?? "{}"
    }

    private func encodeJSONObject(_ dict: [String: Any]) throws -> String {
        let data = try JSONSerialization.data(withJSONObject: dict, options: [])
        return String(data: data, encoding: .utf8) ?? "{}"
    }

    private static func decodeEnvelopeError(_ obj: [String: Any]) -> Error {
        let errMsg = (obj["error"] as? String) ?? "ERR_INTERNAL"
        let codeRaw = (obj["error_code"] as? String) ?? (obj["code"] as? String) ?? ""
        if !codeRaw.isEmpty {
            var args: [String: String] = [:]
            if let rawArgs = obj["error_args"] as? [String: Any] {
                for (k, v) in rawArgs where !(v is NSNull) {
                    if let s = v as? String {
                        args[k] = s
                    } else {
                        args[k] = String(describing: v)
                    }
                }
            }
            return IosSkeinBridgeError.rpc(code: codeRaw, message: errMsg, args: args)
        }
        if errMsg == "ERR_BRIDGE_UNLINKED" {
            return IosSkeinBridgeError.unlinked
        }
        return IosSkeinBridgeError.remote(message: errMsg)
    }

    private func jsonObject<T: Encodable>(_ value: T) throws -> Any {
        let data = try encoder.encode(value)
        return try JSONSerialization.jsonObject(with: data, options: [])
    }

    private func jsonObjectArray<T: Encodable>(_ value: [T]) throws -> [Any] {
        let obj = try jsonObject(value)
        guard let array = obj as? [Any] else {
            throw IosSkeinBridgeError.decoding(method: "JSONEncoder", underlying: "Expected JSON array")
        }
        return array
    }

    private func runOnWorkQueue<T: Sendable>(_ block: @escaping @Sendable () throws -> T) async throws -> T {
        try await withCheckedThrowingContinuation { continuation in
            workQueue.async {
                do {
                    continuation.resume(returning: try block())
                } catch {
                    continuation.resume(throwing: error)
                }
            }
        }
    }

    private func emit(_ event: IosSkeinClientEvent) {
        lock.lock()
        let handler = eventHandler
        lock.unlock()
        handler?(event)
    }

    // MARK: - Event Sink Handlers

    fileprivate func handleSnapshotSignal(_ snapshotJson: String) {
        if snapshotJson.isEmpty {
            lock.lock()
            snapshotImmediatePending = true
            lock.unlock()
            scheduleSnapshotRefresh(forceFull: true)
            return
        }
        if snapshotJson.hasPrefix(Self.coalescedRevisionPrefix) {
            let revStr = String(snapshotJson.dropFirst(Self.coalescedRevisionPrefix.count))
            let rev = Int64(revStr) ?? 0
            lock.lock()
            if rev > 0 { lastRevision = max(lastRevision, rev) }
            lock.unlock()
            scheduleSnapshotRefresh(forceFull: rev == 0)
            return
        }
        // Raw JSON snapshot payload pushed directly.
        snapshotQueue.async { [weak self] in
            guard let self, let data = snapshotJson.data(using: .utf8),
                  let snap = try? self.decoder.decode(StateSnapshot.self, from: data) else {
                return
            }
            self.applyAndPublishSnapshot(snap, partial: false, changedSessionIds: [], revision: 0)
        }
    }

    fileprivate func handleConnectionState(hostId: String, mode: String, connected: Bool, errCode: String) {
        emit(.connectionEvent(hostId: hostId, mode: mode, connected: connected, errCode: errCode))
        if connected {
            scheduleSnapshotRefresh(forceFull: false)
        }
    }

    fileprivate func handleEventJSON(hostId: String, seq: Int64, eventJson: String) {
        if !hostId.isEmpty && seq > 0 {
            emit(.hostSeqAdvanced(hostId: hostId, seq: seq))
        }
    }

    fileprivate func handlePhaseEventJSON(hostId: String, phase: String, payloadJson: String) {
        if let data = payloadJson.data(using: .utf8),
           let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] {
            let errCode = (obj["err_code"] as? String) ?? ""
            if errCode == ProtocolConstants.errCertFingerprintMismatch || errCode == ProtocolConstants.errRelayE2eeAuthFailed {
                let errArgsRaw = (obj["err_args_json"] as? String) ?? ""
                var args: [String: String] = [:]
                if let argData = errArgsRaw.data(using: .utf8),
                   let parsed = try? JSONSerialization.jsonObject(with: argData) as? [String: Any] {
                    for (k, v) in parsed { args[k] = String(describing: v) }
                }
                lock.lock()
                let hostName = currentSnapshot.hosts.first(where: { $0.host.id == hostId })?.host.name ?? hostId
                lock.unlock()
                emit(.securityAlert(SecurityAlertEvent(
                    hostId: hostId,
                    hostName: hostName,
                    errorCode: errCode,
                    expected: args["expected"] ?? "",
                    actual: args["actual"] ?? ""
                )))
            }
        }
        if phase == ProtocolConstants.phaseLive && !hostId.isEmpty {
            triggerAutoHydrateOnce(hostId: hostId)
        }
        scheduleSnapshotRefresh(forceFull: false)
    }

    fileprivate func handleTokenExpired(hostId: String, reason: String) {
        emit(.tokenExpired(hostId: hostId, reason: reason))
    }

    fileprivate func handleTokenRotated(hostId: String, newToken: String) {
        emit(.tokenRotated(hostId: hostId, newToken: newToken))
    }

    fileprivate func handleSyncProgress(hostId: String, replayed: Int64, target: Int64, done: Bool) {
        emit(.syncProgress(hostId: hostId, replayed: replayed, target: target, done: done))
    }

    fileprivate func handlePTYOutput(ptyId: String, dataBase64: String) {
        let data = Data(base64Encoded: dataBase64) ?? Data()
        emit(.ptyOutput(ptyId: ptyId, data: data))
    }

    fileprivate func handlePTYClosed(ptyId: String, errMsg: String) {
        emit(.ptyClosed(ptyId: ptyId, errorMessage: errMsg))
    }

    // MARK: - Snapshot Sync & Off-Main-Thread Precomputation

    public func refreshSnapshot(forceFull: Bool = false) async {
        await withCheckedContinuation { continuation in
            snapshotQueue.async {
                self.performSnapshotRefresh(forceFull: forceFull)
                continuation.resume()
            }
        }
    }

    private func scheduleSnapshotRefresh(forceFull: Bool) {
        lock.lock()
        if forceFull { snapshotImmediatePending = true }
        if snapshotRefreshScheduled {
            lock.unlock()
            return
        }
        snapshotRefreshScheduled = true
        lock.unlock()

        snapshotQueue.asyncAfter(deadline: .now() + 0.016) { [weak self] in
            guard let self else { return }
            self.lock.lock()
            let force = self.snapshotImmediatePending
            self.snapshotImmediatePending = false
            self.snapshotRefreshScheduled = false
            self.lock.unlock()
            self.performSnapshotRefresh(forceFull: force)
        }
    }

    private func performSnapshotRefresh(forceFull: Bool) {
        guard bridge.isLinked else { return }
        lock.lock()
        let prevRevs = storedRevsJSON
        let rev = lastRevision
        lock.unlock()

        let wantsFull = forceFull || prevRevs.isEmpty
        if !wantsFull {
            if let deltaRaw = try? invokeRawString("SnapshotDeltaJSON", args: [prevRevs]),
               !deltaRaw.isEmpty,
               let deltaData = deltaRaw.data(using: .utf8),
               let env = try? decoder.decode(SnapshotDeltaEnvelope.self, from: deltaData) {
                let nextRevs = env.revs.isEmpty ? "" : env.revsJSONString()
                lock.lock()
                storedRevsJSON = nextRevs
                if env.revision > 0 { lastRevision = max(lastRevision, env.revision) }
                let baseSnap = currentSnapshot
                lock.unlock()

                if let snap = env.snapshot {
                    let isPartial = env.partial && !env.full
                    let merged = isPartial ? mergePartialSnapshot(previous: baseSnap, incoming: snap, changedIds: Set(env.changed)) : snap
                    applyAndPublishSnapshot(merged, partial: isPartial, changedSessionIds: Set(env.changed), revision: max(rev, env.revision))
                    return
                } else {
                    let merged = mergeFieldDelta(previous: baseSnap, env: env)
                    applyAndPublishSnapshot(merged, partial: !env.full, changedSessionIds: Set(env.changed), revision: max(rev, env.revision))
                    return
                }
            }
        }

        // Fallback to full SnapshotDeltaJSON("{}") or SnapshotJSON().
        if let fullDeltaRaw = try? invokeRawString("SnapshotDeltaJSON", args: ["{}"]),
           !fullDeltaRaw.isEmpty,
           let data = fullDeltaRaw.data(using: .utf8),
           let env = try? decoder.decode(SnapshotDeltaEnvelope.self, from: data),
           let snap = env.snapshot {
            let nextRevs = env.revs.isEmpty ? "" : env.revsJSONString()
            lock.lock()
            storedRevsJSON = nextRevs
            if env.revision > 0 { lastRevision = max(lastRevision, env.revision) }
            lock.unlock()
            applyAndPublishSnapshot(snap, partial: false, changedSessionIds: [], revision: max(rev, env.revision))
            return
        }

        guard let raw = try? invokeRawString("SnapshotJSON"),
              !raw.isEmpty,
              let data = raw.data(using: .utf8),
              let snap = try? decoder.decode(StateSnapshot.self, from: data) else {
            return
        }
        lock.lock()
        storedRevsJSON = ""
        lock.unlock()
        applyAndPublishSnapshot(snap, partial: false, changedSessionIds: [], revision: rev)
    }

    private func mergePartialSnapshot(previous: StateSnapshot, incoming: StateSnapshot, changedIds: Set<String>) -> StateSnapshot {
        var out = incoming
        let knownSessionIds = Set(incoming.sessions.keys)
        var timelines = previous.timelines
        if !incoming.sessions.isEmpty {
            for sid in Array(timelines.keys) {
                let cleared = changedIds.contains(sid) && incoming.timelines[sid] == nil
                if !knownSessionIds.contains(sid) || cleared {
                    timelines.removeValue(forKey: sid)
                }
            }
        }
        for (sid, tl) in incoming.timelines { timelines[sid] = tl }
        out.timelines = timelines

        var diffs = previous.diffs
        for (k, v) in incoming.diffs { diffs[k] = v }
        out.diffs = diffs
        if incoming.sessionCommands.isEmpty { out.sessionCommands = previous.sessionCommands }
        if incoming.worktreeFiles.isEmpty { out.worktreeFiles = previous.worktreeFiles }
        return out
    }

    private func mergeFieldDelta(previous: StateSnapshot, env: SnapshotDeltaEnvelope) -> StateSnapshot {
        var out = previous
        if let hosts = env.hosts { out.hosts = hosts }
        if let projects = env.projects { out.projects = projects }
        if let worktrees = env.worktrees {
            for (k, v) in worktrees { out.worktrees[k] = v }
        }
        if let branches = env.branches {
            for (k, v) in branches { out.branches[k] = v }
        }
        if let sessions = env.sessions {
            for (k, v) in sessions { out.sessions[k] = v }
        }
        for sid in env.removedSessionIds { out.sessions.removeValue(forKey: sid) }
        if let timelines = env.timelines {
            for (k, v) in timelines { out.timelines[k] = v }
        }
        for tid in env.removedTimelineIds { out.timelines.removeValue(forKey: tid) }
        if let approvals = env.pendingApprovals { out.approvals = approvals }
        if let policies = env.peerPolicies {
            for (k, v) in policies { out.peerPolicies[k] = v }
        }
        if let presences = env.peerPresence {
            for (k, v) in presences { out.peerPresences[k] = v }
        }
        if let overlaps = env.peerOverlaps {
            for (k, v) in overlaps { out.peerOverlaps[k] = v }
        }
        if let peerMessages = env.peerMessages {
            for (sid, msgs) in peerMessages {
                if var tl = out.timelines[sid] {
                    tl.peerMessages = msgs
                    out.timelines[sid] = tl
                }
            }
        }
        if let optimistic = env.optimistic {
            for (sid, list) in optimistic {
                if var tl = out.timelines[sid] {
                    tl.optimistic = list
                    out.timelines[sid] = tl
                }
            }
        }
        return out
    }

    private func applyAndPublishSnapshot(
        _ rawSnap: StateSnapshot,
        partial: Bool,
        changedSessionIds: Set<String>,
        revision: Int64
    ) {
        lock.lock()
        let activeHydrating = hydratingHosts
        let groupMode = preferredGroupMode
        let sortOrder = preferredSortOrder
        let query = preferredQuery
        let activeSid = activeThreadSessionId
        var snap = rawSnap
        if !activeHydrating.isEmpty {
            snap.hosts = snap.hosts.map { hs in
                var copy = hs
                if !copy.hydrating && activeHydrating.contains(copy.host.id) {
                    copy.hydrating = true
                }
                return copy
            }
        }
        currentSnapshot = snap
        lock.unlock()
        publishSeq += 1
        let emittedRevision = publishSeq

        // Precompute sidebar groups off main thread.
        let grouped: [SidebarGroup] = {
            if let raw = try? invokeRawString("GroupedSessionsJSON", args: [groupMode.wireValue, sortOrder.wireValue, query]),
               let data = raw.data(using: .utf8),
               let parsed = try? decoder.decode([SidebarGroup].self, from: data) {
                return parsed
            }
            return fallbackGroupSessions(snap: snap, mode: groupMode, sortOrder: sortOrder, query: query)
        }()

        // Precompute attention buckets off main thread.
        let attention: AttentionBucketsDto = {
            if let raw = try? invokeRawString("BuildAttentionBucketsJSON"),
               let data = raw.data(using: .utf8),
               let parsed = try? decoder.decode(AttentionBucketsDto.self, from: data) {
                return parsed
            }
            return AttentionBucketsDto()
        }()

        // Precompute live activity snapshot off main thread.
        let liveActivity: LiveActivitySnapshotDto? = {
            if let raw = try? invokeRawString("ComputeLiveActivityStateJSON"),
               let data = raw.data(using: .utf8),
               let parsed = try? decoder.decode(LiveActivitySnapshotDto.self, from: data) {
                return parsed
            }
            return nil
        }()

        // Precompute active thread render items + activity summary off main thread.
        var activeItems: [TimelineRenderItemDto]?
        var activeSummary: ActivitySummary?
        if let sid = activeSid, !sid.isEmpty {
            if let rawItems = try? invokeRawString("BuildInterleavedTimelineJSON", args: [sid]),
               let data = rawItems.data(using: .utf8),
               let parsed = try? decoder.decode([TimelineRenderItemDto].self, from: data) {
                activeItems = parsed
            }
            if let rawSum = try? invokeRawString("SessionActivitySummaryJSON", args: [sid]),
               let data = rawSum.data(using: .utf8),
               let parsed = try? decoder.decode(ActivitySummary.self, from: data) {
                activeSummary = parsed
            }
        }

        // Build lightweight digests dictionary.
        var digests: [String: SessionDigest] = [:]
        digests.reserveCapacity(snap.sessions.count)
        for (sid, sess) in snap.sessions {
            let tl = snap.timelines[sid]
            let lastContent = tl?.messages.last(where: { !$0.content.isEmpty })?.content ?? ""
            digests[sid] = SessionDigest(
                sessionId: sid,
                lastSeq: sess.lastSeq,
                status: sess.status,
                title: sess.title,
                summary: summarizePeerBody(lastContent, maxChars: 120),
                activeTool: snap.peerPresences[sid]?.activeTool ?? "",
                pendingApproval: snap.approvals[sid]?.first,
                additions: sess.additions,
                deletions: sess.deletions,
                updatedAt: sess.updatedAt,
                overlapCount: snap.overlapsForSession(sid).count,
                role: sess.role,
                ephemeral: sess.ephemeral,
                lastTurnHarness: sess.lastTurnHarness,
                usedHarnesses: sess.usedHarnesses,
                lastCompletedAt: sess.lastCompletedAt
            )
        }

        emit(.snapshotUpdated(ClientSnapshotUpdate(
            snapshot: snap,
            digests: digests,
            groupedSessions: grouped,
            attentionBuckets: attention,
            liveActivitySnapshot: liveActivity,
            activeTimelineItems: activeItems,
            activeActivitySummary: activeSummary,
            activeSessionId: activeSid,
            partial: partial,
            changedSessionIds: changedSessionIds,
            revision: emittedRevision
        )))
    }

    private func fallbackGroupSessions(
        snap: StateSnapshot,
        mode: SessionGroupMode,
        sortOrder: SessionSortOrder,
        query: String
    ) -> [SidebarGroup] {
        let q = query.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let filtered = snap.sessions.values.filter { s in
            guard !s.archived else { return false }
            if q.isEmpty { return true }
            return s.title.lowercased().contains(q) || s.harness.lowercased().contains(q)
        }.sorted { a, b in
            if sortOrder == .created {
                return a.createdAt > b.createdAt
            }
            return a.updatedAt > b.updatedAt
        }

        var pinned: [String] = []
        var grouped: [String: (label: String, projectId: String, hostId: String, harness: String, ids: [String])] = [:]
        for s in filtered {
            if s.pinned {
                pinned.append(s.id)
                continue
            }
            switch mode {
            case .projects, .host:
                let pid = s.projectId.isEmpty ? "__default__" : s.projectId
                let pname = snap.projects.first(where: { $0.id == s.projectId })?.name ?? (pid == "__default__" ? "Workspace" : pid)
                var bucket = grouped[pid] ?? (pname, s.projectId, s.hostId, "", [])
                bucket.ids.append(s.id)
                grouped[pid] = bucket
            case .harness:
                let h = HarnessRegistry.normalizeKind(s.harness)
                let key = h.isEmpty ? "other" : h
                var bucket = grouped[key] ?? (HarnessRegistry.displayName(key), "", "", key, [])
                bucket.ids.append(s.id)
                grouped[key] = bucket
            case .attention, .status:
                let bucketKey: String
                if s.status == ProtocolConstants.sessionWaitingApproval || s.unreadApprovals > 0 || s.status == ProtocolConstants.sessionError {
                    bucketKey = ProtocolConstants.sidebarStatusNeedsYou
                } else if isSessionEffectivelyRunning(session: s, timeline: snap.timelines[s.id]) {
                    bucketKey = ProtocolConstants.sidebarStatusWorking
                } else {
                    bucketKey = ProtocolConstants.sidebarStatusSettled
                }
                var bucket = grouped[bucketKey] ?? (bucketKey, "", "", "", [])
                bucket.ids.append(s.id)
                grouped[bucketKey] = bucket
            case .recent:
                var bucket = grouped["recent"] ?? ("Recent", "", "", "", [])
                bucket.ids.append(s.id)
                grouped["recent"] = bucket
            }
        }

        var out: [SidebarGroup] = []
        if !pinned.isEmpty {
            out.append(SidebarGroup(key: "pinned", kind: ProtocolConstants.sidebarGroupKindPinned, label: "Pinned", sessionIds: pinned, totalCount: pinned.count))
        }
        for (key, val) in grouped.sorted(by: { $0.key < $1.key }) {
            out.append(SidebarGroup(
                key: key,
                kind: mode.wireValue,
                label: val.label,
                projectId: val.projectId,
                hostId: val.hostId,
                harness: val.harness,
                sessionIds: val.ids,
                totalCount: val.ids.count
            ))
        }
        return out
    }

    private func triggerAutoHydrateOnce(hostId: String) {
        lock.lock()
        let shouldStart = !hydratedHosts.contains(hostId) && !hydratingHosts.contains(hostId)
        if shouldStart { hydratingHosts.insert(hostId) }
        lock.unlock()
        guard shouldStart else { return }

        workQueue.async { [weak self] in
            guard let self else { return }
            do {
                _ = try self.invokeRawString("HydrateHostWorkspace", args: [hostId])
                self.lock.lock()
                self.hydratingHosts.remove(hostId)
                self.hydratedHosts.insert(hostId)
                self.lock.unlock()
            } catch {
                self.lock.lock()
                self.hydratingHosts.remove(hostId)
                self.lock.unlock()
            }
            self.scheduleSnapshotRefresh(forceFull: false)
        }
    }

    // MARK: - Precomputation Helpers

    public func fetchInterleavedTimeline(sessionId: String) async throws -> [TimelineRenderItemDto] {
        try await invokeDecode("BuildInterleavedTimelineJSON", args: [sessionId])
    }

    public func fetchSessionActivitySummary(sessionId: String) async throws -> ActivitySummary {
        try await invokeDecode("SessionActivitySummaryJSON", args: [sessionId])
    }

    public func fetchGroupedSessions(mode: SessionGroupMode, sortOrder: SessionSortOrder, query: String) async throws -> [SidebarGroup] {
        try await invokeDecode("GroupedSessionsJSON", args: [mode.wireValue, sortOrder.wireValue, query])
    }

    public func fetchAttentionBuckets() async throws -> AttentionBucketsDto {
        try await invokeDecode("BuildAttentionBucketsJSON")
    }

    public func fetchLiveActivityState() async throws -> LiveActivitySnapshotDto {
        try await invokeDecode("ComputeLiveActivityStateJSON")
    }

    // MARK: - Hosts & Pairing

    public func restoreHosts(_ records: [StoredHostRecord]) async {
        for rec in records {
            do {
                var hostDict = try jsonObject(rec.host) as? [String: Any] ?? [:]
                hostDict["id"] = rec.host.id
                var spec: [String: Any] = ["host": hostDict]
                if !rec.token.isEmpty { spec["token"] = rec.token }
                if rec.lastSeq > 0 { spec["initial_seq"] = rec.lastSeq }
                let payload = try encodeJSONObject(spec)
                _ = try await invokeStringAsync("RegisterHostJSON", args: [payload])
            } catch {
                NSLog("Skein restoreHosts: RegisterHostJSON failed for %@: %@", rec.host.id, String(describing: error))
            }
        }
        await refreshSnapshot(forceFull: true)
    }

    public func connectHost(hostId: String) async throws {
        try await invokeVoid("ConnectHost", args: [hostId])
        await refreshSnapshot(forceFull: false)
    }

    public func disconnectHost(hostId: String) async throws {
        try await invokeVoid("DisconnectHost", args: [hostId])
        await refreshSnapshot(forceFull: false)
    }

    public func removeHost(hostId: String) async throws {
        try await invokeVoid("RemoveHost", args: [hostId])
        await refreshSnapshot(forceFull: true)
    }

    public func addHostManually(host: HostInfo, token: String) async throws {
        let hostJson = try encodeJSON(host)
        try await invokeVoid("AddLocalOrSSHHostJSON", args: [hostJson, token])
        await refreshSnapshot(forceFull: true)
    }

    public func resumeConnections() async throws {
        try await invokeVoid("ResumeConnections")
    }

    public func hydrateHostWorkspace(hostId: String) async throws {
        try await invokeVoid("HydrateHostWorkspace", args: [hostId])
        await refreshSnapshot(forceFull: false)
    }

    public func parsePairingPreview(_ raw: String) async throws -> PairingPreviewDto {
        try await invokeDecode("ParsePairingPreviewJSON", args: [raw])
    }

    public func registerPairing(bundleJson: String) async throws -> HostInfo {
        let host: HostInfo = try await invokeDecode("RegisterPairingJSON", args: [bundleJson])
        await refreshSnapshot(forceFull: true)
        return host
    }

    public func createPairInvite(hostId: String) async throws -> PairingBundle {
        try await invokeDecode("CreatePairInviteJSON", args: [hostId])
    }

    public func listPairedClients(hostId: String) async throws -> [PairedClient] {
        try await invokeDecode("ListPairedClientsJSON", args: [hostId])
    }

    public func revokePairedClient(hostId: String, clientId: String) async throws {
        try await invokeVoid("RevokePairedClient", args: [hostId, clientId])
    }

    // MARK: - Projects, Worktrees, Branches & Files

    public func openProject(hostId: String, rootPath: String, name: String = "") async throws -> Project {
        let params = try encodeJSONObject(["root_path": rootPath, "name": name])
        let p: Project = try await invokeDecode("OpenProjectParamsJSON", args: [hostId, params])
        await refreshSnapshot(forceFull: false)
        return p
    }

    public func removeProject(hostId: String, projectId: String) async throws {
        try await invokeVoid("RemoveProject", args: [hostId, projectId])
        await refreshSnapshot(forceFull: false)
    }

    public func reorderProjects(hostId: String, projectIds: [String]) async throws {
        let idsJson = try encodeJSON(projectIds)
        _ = try await invokeStringAsync("ReorderProjectsJSON", args: [hostId, idsJson])
        await refreshSnapshot(forceFull: false)
    }

    public func browseProjectDirs(hostId: String, path: String = "", includeHidden: Bool = false, query: String = "", limit: Int = 300) async throws -> BrowseProjectDirsResult {
        let params = try encodeJSONObject([
            "path": path,
            "include_hidden": includeHidden,
            "query": query,
            "limit": limit
        ])
        return try await invokeDecode("BrowseProjectDirsJSON", args: [hostId, params])
    }

    public func listWorktrees(hostId: String, projectId: String) async throws -> [WorktreeInfo] {
        try await invokeDecode("ListWorktreesJSON", args: [hostId, projectId])
    }

    public func createWorktree(hostId: String, projectId: String, branch: String = "", baseBranch: String = "") async throws -> WorktreeInfo {
        let wt: WorktreeInfo = try await invokeDecode("CreateWorktreeJSON", args: [hostId, projectId, branch, baseBranch])
        await refreshSnapshot(forceFull: false)
        return wt
    }

    public func removeWorktree(hostId: String, projectId: String, worktreeId: String, force: Bool = false) async throws {
        try await invokeVoid("RemoveWorktree", args: [hostId, projectId, worktreeId, force])
        await refreshSnapshot(forceFull: false)
    }

    public func listBranches(hostId: String, projectId: String) async throws -> [BranchRef] {
        try await invokeDecode("ListBranchesJSON", args: [hostId, projectId])
    }

    public func listWorktreeFiles(hostId: String, worktreeId: String, query: String = "", limit: Int = 200) async throws -> [String] {
        struct Wrapper: Decodable, Sendable {
            let files: [String]
            private enum CodingKeys: String, CodingKey { case files }
            init(from decoder: Decoder) throws {
                let c = try decoder.container(keyedBy: CodingKeys.self)
                files = c.decodeArray(.files)
            }
        }
        let w: Wrapper = try await invokeDecode("ListWorktreeFilesJSON", args: [hostId, worktreeId, query, limit])
        return w.files
    }

    public func rankWorktreeFiles(files: [String], modified: [String], query: String, limit: Int = 50) async throws -> [RankedFileCandidateDto] {
        let filesJson = try encodeJSON(files)
        let modJson = try encodeJSON(modified)
        return try await invokeDecode("RankWorktreeFilesJSON", args: [filesJson, modJson, query, limit])
    }

    public func readWorkspaceFileChunk(hostId: String, projectId: String, worktreeId: String, filePath: String, offset: Int64 = 0, maxBytes: Int = 65_536) async throws -> WorkspaceReadFileResult {
        try await invokeDecode("ReadWorkspaceFileChunkJSON", args: [hostId, projectId, worktreeId, filePath, offset, maxBytes])
    }

    public func stageWorkspaceAttachment(hostId: String, projectId: String, worktreeId: String, fileName: String, mimeType: String, dataBase64: String) async throws -> WorkspaceStageAttachmentResult {
        try await invokeDecode("StageWorkspaceAttachmentJSON", args: [hostId, projectId, worktreeId, fileName, mimeType, dataBase64])
    }

    // MARK: - Diff & Linear Merge

    public func diffWorktree(hostId: String, worktreeId: String) async throws -> DiffUpdatedPayload {
        try await invokeDecode("DiffWorktreeJSON", args: [hostId, worktreeId])
    }

    public func applyHunk(hostId: String, worktreeId: String, patch: String) async throws {
        try await invokeVoid("ApplyHunk", args: [hostId, worktreeId, patch])
    }

    public func revertHunk(hostId: String, worktreeId: String, patch: String) async throws {
        try await invokeVoid("RevertHunk", args: [hostId, worktreeId, patch])
    }

    public func validateLinearMerge(strategy: String, commitMessage: String, projectName: String, sessionTitle: String) async throws -> MergeValidationResultDto {
        try await invokeDecode("ValidateLinearMergeJSON", args: [strategy, commitMessage, projectName, sessionTitle])
    }

    public func mergeWorktree(hostId: String, projectId: String, worktreeId: String, sourceBranch: String, targetBranch: String, strategy: String, commitMessage: String = "") async throws -> String {
        try await invokeStringAsync("MergeWorktreeJSON", args: [hostId, projectId, worktreeId, sourceBranch, targetBranch, strategy, commitMessage])
    }

    // MARK: - Sessions

    public func createSession(
        hostId: String,
        projectId: String,
        worktreeId: String,
        title: String,
        harness: String,
        model: String,
        accessMode: String,
        createWorktree: Bool,
        reasoningEffort: String = ""
    ) async throws -> Session {
        var params: [String: Any] = [
            "project_id": projectId,
            "worktree_id": worktreeId,
            "title": title,
            "harness": harness,
            "model": model,
            "access_mode": accessMode,
            "create_worktree": createWorktree
        ]
        if !reasoningEffort.isEmpty { params["reasoning_effort"] = reasoningEffort }
        let paramsJson = try encodeJSONObject(params)
        let s: Session = try await invokeDecode("CreateSessionParamsJSON", args: [hostId, paramsJson])
        await refreshSnapshot(forceFull: false)
        return s
    }

    /// Note: passing `projectId == ""` returns sessions across all projects on the host
    /// (daemon `Store.ListSessions` omits the `project_id` filter when empty).
    public func listSessions(hostId: String, projectId: String, includeArchived: Bool = false) async throws -> [Session] {
        if includeArchived {
            let params = try encodeJSONObject(["project_id": projectId, "include_archived": true])
            return try await invokeDecode("ListSessionsParamsJSON", args: [hostId, params])
        }
        return try await invokeDecode("ListSessionsJSON", args: [hostId, projectId])
    }

    public func getSessionDigest(hostId: String, sessionId: String) async throws -> SessionDigest {
        try await invokeDecode("GetSessionDigestJSON", args: [hostId, sessionId])
    }

    public func hydrateSessionTimeline(hostId: String, sessionId: String) async throws {
        try await invokeVoid("HydrateSessionTimeline", args: [hostId, sessionId])
        await refreshSnapshot(forceFull: false)
    }

    public func renameSession(hostId: String, sessionId: String, title: String) async throws {
        _ = try await invokeStringAsync("RenameSessionJSON", args: [hostId, sessionId, title])
        await refreshSnapshot(forceFull: false)
    }

    public func archiveSession(hostId: String, sessionId: String, archived: Bool) async throws {
        try await invokeVoid("ArchiveSession", args: [hostId, sessionId, archived])
        await refreshSnapshot(forceFull: false)
    }

    public func sleepSession(hostId: String, sessionId: String) async throws {
        _ = try await invokeStringAsync("SleepSessionJSON", args: [hostId, sessionId])
        await refreshSnapshot(forceFull: false)
    }

    public func deleteSession(hostId: String, sessionId: String) async throws {
        try await invokeVoid("DeleteSession", args: [hostId, sessionId])
        await refreshSnapshot(forceFull: false)
    }

    public func setSessionState(hostId: String, sessionId: String, unread: Bool? = nil, pinned: Bool? = nil, muted: Bool? = nil) async throws {
        var params: [String: Any] = ["session_id": sessionId]
        if let unread { params["unread"] = unread }
        if let pinned { params["pinned"] = pinned }
        if let muted { params["muted"] = muted }
        let json = try encodeJSONObject(params)
        _ = try await invokeStringAsync("SetSessionStateParamsJSON", args: [hostId, json])
        await refreshSnapshot(forceFull: false)
    }

    public func setSessionHarness(hostId: String, sessionId: String, harness: String, model: String = "", effort: String = "") async throws {
        let params = try encodeJSONObject([
            "session_id": sessionId,
            "harness": harness,
            "model": model,
            "reasoning_effort": effort
        ])
        _ = try await invokeStringAsync("SetSessionHarnessParamsJSON", args: [hostId, params])
        await refreshSnapshot(forceFull: false)
    }

    public func setSessionModel(hostId: String, sessionId: String, model: String, effort: String = "") async throws {
        if effort.isEmpty {
            try await invokeVoid("SetSessionModel", args: [hostId, sessionId, model])
        } else {
            let params = try encodeJSONObject([
                "session_id": sessionId,
                "model": model,
                "reasoning_effort": effort
            ])
            try await invokeVoid("SetSessionModelParamsJSON", args: [hostId, params])
        }
        await refreshSnapshot(forceFull: false)
    }

    public func setSessionAccessMode(hostId: String, sessionId: String, mode: String) async throws {
        try await invokeVoid("SetSessionAccessMode", args: [hostId, sessionId, mode])
        await refreshSnapshot(forceFull: false)
    }

    public func moveSessionWorktree(hostId: String, sessionId: String, worktreeId: String, branch: String = "", baseBranch: String = "", createWorktree: Bool = false) async throws {
        _ = try await invokeStringAsync("MoveSessionWorktreeJSON", args: [hostId, sessionId, worktreeId, branch, baseBranch, createWorktree])
        await refreshSnapshot(forceFull: false)
    }

    public func previewSessionHandoff(hostId: String, sessionId: String, targetHarness: String) async throws -> ContextHandoffPacket {
        try await invokeDecode("PreviewSessionHandoffJSON", args: [hostId, sessionId, targetHarness])
    }

    public func listSessionCommands(hostId: String, sessionId: String) async throws -> [SlashCommand] {
        try await invokeDecode("ListSessionCommandsJSON", args: [hostId, sessionId])
    }

    public func refreshHarnessModels(hostId: String, harness: String, force: Bool = true) async throws -> String {
        let res = try await invokeStringAsync("RefreshHarnessModelsJSON", args: [hostId, harness, force])
        await refreshSnapshot(forceFull: false)
        return res
    }

    // MARK: - Turns & Approvals

    public func sendTurn(hostId: String, paramsJSON: String) async throws -> String {
        let res = try await invokeStringAsync("SendMessageJSON", args: [hostId, paramsJSON])
        await refreshSnapshot(forceFull: false)
        return res
    }

    public func startTurn(hostId: String, sessionId: String, prompt: String, clientMsgId: String = UUID().uuidString) async throws -> String {
        let res = try await invokeStringAsync("StartTurnWithID", args: [hostId, sessionId, prompt, clientMsgId])
        await refreshSnapshot(forceFull: false)
        return res
    }

    public func steerTurn(hostId: String, sessionId: String, turnId: String, instruction: String, clientMsgId: String = UUID().uuidString, attachments: [ContextAttachment] = []) async throws -> String {
        var dict: [String: Any] = [
            "session_id": sessionId,
            "turn_id": turnId,
            "instruction": instruction,
            "client_msg_id": clientMsgId
        ]
        if !attachments.isEmpty {
            dict["attachments"] = try jsonObjectArray(attachments)
        }
        let params = try encodeJSONObject(dict)
        let res = try await invokeStringAsync("SteerTurnParamsJSON", args: [hostId, params])
        await refreshSnapshot(forceFull: false)
        return res
    }

    /// Atomically delivers a user message via `turn.send` using the given delivery mode
    /// (`ProtocolConstants.deliveryAuto` / `.deliverySteer` / `.deliveryQueue` / `.deliveryInterrupt`).
    public func sendTurnWithDelivery(hostId: String, sessionId: String, prompt: String, attachments: [ContextAttachment] = [], delivery: String, clientMsgId: String = UUID().uuidString) async throws -> String {
        var dict: [String: Any] = [
            "session_id": sessionId,
            "prompt": prompt,
            "delivery": delivery,
            "client_msg_id": clientMsgId
        ]
        if !attachments.isEmpty {
            dict["attachments"] = try jsonObjectArray(attachments)
        }
        let params = try encodeJSONObject(dict)
        let res = try await invokeStringAsync("SendMessageJSON", args: [hostId, params])
        await refreshSnapshot(forceFull: false)
        return res
    }

    public func queueTurn(hostId: String, sessionId: String, prompt: String, attachments: [ContextAttachment] = [], interrupt: Bool = false) async throws -> String {
        let params = try encodeJSONObject([
            "session_id": sessionId,
            "prompt": prompt,
            "attachments": try jsonObjectArray(attachments),
            "interrupt": interrupt
        ])
        let res = try await invokeStringAsync("QueueTurnJSON", args: [hostId, params])
        await refreshSnapshot(forceFull: false)
        return res
    }

    public func dequeueTurn(hostId: String, sessionId: String, queueId: String) async throws {
        try await invokeVoid("DequeueTurn", args: [hostId, sessionId, queueId])
        await refreshSnapshot(forceFull: false)
    }

    public func promoteQueuedTurn(hostId: String, sessionId: String, queueId: String, interrupt: Bool = false) async throws -> String {
        let res = try await invokeStringAsync("PromoteQueuedTurnJSON", args: [hostId, sessionId, queueId, interrupt])
        await refreshSnapshot(forceFull: false)
        return res
    }

    public func cancelTurn(hostId: String, sessionId: String, turnId: String) async throws {
        try await invokeVoid("CancelTurn", args: [hostId, sessionId, turnId])
        await refreshSnapshot(forceFull: false)
    }

    public func retryOptimistic(clientMsgId: String) async throws {
        try await invokeVoid("RetryOptimistic", args: [clientMsgId])
        await refreshSnapshot(forceFull: false)
    }

    public func dismissOptimistic(clientMsgId: String) async throws -> Bool {
        let ok = try await runOnWorkQueue { try self.invokeBool("DismissOptimistic", args: [clientMsgId]) }
        await refreshSnapshot(forceFull: false)
        return ok
    }

    public func respondApproval(hostId: String, sessionId: String, approvalId: String, decision: String, note: String = "") async throws {
        try await invokeVoid("RespondApproval", args: [hostId, sessionId, approvalId, decision, note])
        await refreshSnapshot(forceFull: false)
    }

    public func respondQuestion(hostId: String, sessionId: String, approvalId: String, answers: [QuestionAnswer], cancelled: Bool = false) async throws {
        let answersJson = try encodeJSON(answers)
        try await invokeVoid("RespondQuestionJSON", args: [hostId, sessionId, approvalId, answersJson, cancelled])
        await refreshSnapshot(forceFull: false)
    }

    // MARK: - Plan, Memories & Office Artifacts

    public func updatePlan(hostId: String, sessionId: String, steps: [PlanStep], sendToAgent: Bool = false) async throws {
        let params = try encodeJSONObject([
            "session_id": sessionId,
            "steps": try jsonObjectArray(steps),
            "send_to_agent": sendToAgent
        ])
        try await invokeVoid("UpdatePlanJSON", args: [hostId, params])
        await refreshSnapshot(forceFull: false)
    }

    public func windowPlanSteps(steps: [PlanStep], maxUnwindowed: Int = 8, windowSize: Int = 5) async throws -> [PlanStep] {
        let stepsJson = try encodeJSON(steps)
        return try await invokeDecode("WindowPlanStepsJSON", args: [stepsJson, maxUnwindowed, windowSize])
    }

    public func listMemories(hostId: String, projectId: String = "", sessionId: String = "", scope: String = "") async throws -> [MemoryRecord] {
        try await invokeDecode("ListMemoriesJSON", args: [hostId, projectId, sessionId, scope])
    }

    public func upsertMemory(hostId: String, paramsJSON: String) async throws {
        try await invokeVoid("UpsertMemoryJSON", args: [hostId, paramsJSON])
    }

    public func deleteMemory(hostId: String, projectId: String, scope: String, key: String) async throws {
        try await invokeVoid("DeleteMemory", args: [hostId, projectId, scope, key])
    }

    public func listWorkspaceArtifacts(hostId: String, projectId: String, worktreeId: String, query: String = "", category: String = "", limit: Int = 200) async throws -> WorkspaceArtifactsResult {
        try await invokeDecode("ListWorkspaceArtifactsJSON", args: [hostId, projectId, worktreeId, query, category, limit])
    }

    public func previewWorkspaceTable(hostId: String, projectId: String, worktreeId: String, filePath: String, sheet: String = "", offsetRow: Int = 0, maxRows: Int = 100, maxCols: Int = 24) async throws -> WorkspaceTablePreview {
        try await invokeDecode("PreviewWorkspaceTableJSON", args: [hostId, projectId, worktreeId, filePath, sheet, offsetRow, maxRows, maxCols])
    }

    public func listWorkspaceBackups(hostId: String, projectId: String, worktreeId: String, filePath: String) async throws -> [WorkspaceBackupEntry] {
        struct Wrapper: Decodable, Sendable {
            let backups: [WorkspaceBackupEntry]
            private enum CodingKeys: String, CodingKey { case backups }
            init(from decoder: Decoder) throws {
                let c = try decoder.container(keyedBy: CodingKeys.self)
                backups = c.decodeArray(.backups)
            }
        }
        let w: Wrapper = try await invokeDecode("ListWorkspaceBackupsJSON", args: [hostId, projectId, worktreeId, filePath])
        return w.backups
    }

    public func restoreWorkspaceBackup(hostId: String, projectId: String, worktreeId: String, backupId: String) async throws -> String {
        try await invokeStringAsync("RestoreWorkspaceBackupJSON", args: [hostId, projectId, worktreeId, backupId])
    }

    public func probeOfficeToolchain(hostId: String, force: Bool = false) async throws -> OfficeToolchainReport {
        try await invokeDecode("ProbeOfficeToolchainJSON", args: [hostId, force])
    }

    // MARK: - Peers, Model Roles, Harness Upgrades, Usage & Push

    public func listPeers(hostId: String, projectId: String) async throws -> String {
        try await invokeStringAsync("ListPeersJSON", args: [hostId, projectId])
    }

    public func refreshHostPeers(hostId: String) async throws {
        try await invokeVoid("RefreshHostPeers", args: [hostId])
    }

    public func listPeerMessages(hostId: String, sessionId: String, limit: Int = 100) async throws -> [PeerMessage] {
        struct Wrapper: Decodable, Sendable {
            let messages: [PeerMessage]
            private enum CodingKeys: String, CodingKey { case messages }
            init(from decoder: Decoder) throws {
                let c = try decoder.container(keyedBy: CodingKeys.self)
                messages = c.decodeArray(.messages)
            }
        }
        let w: Wrapper = try await invokeDecode("ListPeerMessagesJSON", args: [hostId, sessionId, limit])
        return w.messages
    }

    public func setPeerPolicy(hostId: String, projectId: String, policy: PeerPolicy) async throws {
        let params = try encodeJSONObject([
            "project_id": projectId,
            "policy": policy.policy,
            "ambient": policy.ambient,
            "steer_on_conflict": policy.steerOnConflict,
            "max_hop_depth": policy.maxHopDepth,
            "token_cap": policy.tokenCap,
            "wake_cooldown_sec": policy.wakeCooldownSec
        ])
        try await invokeVoid("SetPeerPolicyJSON", args: [hostId, params])
        await refreshSnapshot(forceFull: false)
    }

    public func listRoles(hostId: String, refresh: Bool = false) async throws -> [ResolvedModelRole] {
        struct Wrapper: Decodable, Sendable {
            let roles: [ResolvedModelRole]
            private enum CodingKeys: String, CodingKey { case roles }
            init(from decoder: Decoder) throws {
                let c = try decoder.container(keyedBy: CodingKeys.self)
                roles = c.decodeArray(.roles)
            }
        }
        let w: Wrapper = try await invokeDecode("ListRoles", args: [hostId, refresh])
        return w.roles
    }

    public func setRoles(hostId: String, configs: [String: ModelRoleConfig]) async throws -> [ResolvedModelRole] {
        struct Wrapper: Decodable, Sendable {
            let roles: [ResolvedModelRole]
            private enum CodingKeys: String, CodingKey { case roles }
            init(from decoder: Decoder) throws {
                let c = try decoder.container(keyedBy: CodingKeys.self)
                roles = c.decodeArray(.roles)
            }
        }
        let json = try encodeJSON(configs)
        let w: Wrapper = try await invokeDecode("SetRoles", args: [hostId, json])
        await refreshSnapshot(forceFull: false)
        return w.roles
    }

    public func getHarnessUpgradeStatus(hostId: String, harness: String = "") async throws -> HarnessUpgradeResult {
        try await invokeDecode("GetHarnessUpgradeStatusJSON", args: [hostId, harness])
    }

    public func checkHarnessUpdates(hostId: String, harness: String = "", force: Bool = true) async throws -> HarnessUpgradeResult {
        try await invokeDecode("CheckHarnessUpdatesJSON", args: [hostId, harness, force])
    }

    public func upgradeHarness(hostId: String, harness: String, force: Bool = false) async throws -> HarnessUpgradeResult {
        try await invokeDecode("UpgradeHarnessJSON", args: [hostId, harness, force])
    }

    public func cancelHarnessUpgrade(hostId: String, harness: String) async throws -> HarnessUpgradeResult {
        try await invokeDecode("CancelHarnessUpgradeJSON", args: [hostId, harness])
    }

    public func getUsageSummary(hostId: String, range: String = ProtocolConstants.usageRange30d, harness: String = "", projectId: String = "", refreshPricing: Bool = false) async throws -> UsageSummaryResult {
        let tzMinutes = TimeZone.current.secondsFromGMT() / 60
        let params = try encodeJSONObject([
            "range": range,
            "harness": harness,
            "project_id": projectId,
            "tz_offset_minutes": tzMinutes,
            "refresh_pricing": refreshPricing
        ])
        return try await invokeDecode("GetUsageSummaryJSON", args: [hostId, params])
    }

    public func getUsageQuotas(hostId: String, harness: String = "", forceRefresh: Bool = false) async throws -> UsageQuotasResult {
        let params = try encodeJSONObject([
            "harness": harness,
            "force_refresh": forceRefresh
        ])
        return try await invokeDecode("GetUsageQuotasJSON", args: [hostId, params])
    }

    public func checkAppUpdate(hostId: String, currentVersionName: String, currentVersionCode: Int64 = 1) async throws -> AppUpdateCheckResult {
        try await invokeDecode("CheckAppUpdateJSON", args: [hostId, ProtocolConstants.updateTargetIos, currentVersionCode, currentVersionName])
    }

    public func registerPushDevice(hostId: String, params: RegisterPushDeviceParamsDto) async throws -> String {
        let json = try encodeJSON(params)
        return try await invokeStringAsync("RegisterPushDeviceJSON", args: [hostId, json])
    }

    public func unregisterPushDevice(hostId: String, deviceId: String) async throws {
        try await invokeVoid("UnregisterPushDevice", args: [hostId, deviceId])
    }

    public func fetchPushStatus(hostId: String) async throws -> PushStatusResultDto {
        try await invokeDecode("PushStatusJSON", args: [hostId])
    }

    // MARK: - PTY & Misc

    public func openPTY(hostId: String, worktreeId: String, cols: Int = 80, rows: Int = 24) async throws -> String {
        let params = try encodeJSONObject([
            "worktree_id": worktreeId,
            "cols": cols,
            "rows": rows
        ])
        let result: [String: String] = try await invokeDecode("OpenPTYJSON", args: [hostId, params])
        guard let ptyId = result["pty_id"]?.trimmingCharacters(in: .whitespacesAndNewlines), !ptyId.isEmpty else {
            throw IosSkeinBridgeError.decoding(method: "OpenPTYJSON", underlying: "missing or empty pty_id")
        }
        return ptyId
    }

    public func writePTY(ptyId: String, data: Data) async throws {
        try await invokeVoid("WritePTY", args: [ptyId, data.base64EncodedString()])
    }

    public func resizePTY(ptyId: String, cols: Int, rows: Int) async throws {
        try await invokeVoid("ResizePTY", args: [ptyId, cols, rows])
    }

    public func closePTY(ptyId: String) async throws {
        try await invokeVoid("ClosePTY", args: [ptyId])
    }

    public func setLocale(_ localeTag: String) async {
        _ = try? await invokeVoid("SetLocale", args: [localeTag])
    }

    public func trimMemory() {
        workQueue.async {
            _ = try? self.invokeRawString("TrimMemory")
        }
    }

    public func submitAnnotations(hostId: String, paramsJSON: String) async throws {
        try await invokeVoid("SubmitAnnotationsJSON", args: [hostId, paramsJSON])
    }
}

// MARK: - Weak Event Sink Adapter

private final class ClientEventSinkAdapter: NSObject, IosNativeEventSink, @unchecked Sendable {
    private weak var client: IosSkeinClient?

    init(client: IosSkeinClient) {
        self.client = client
    }

    func onConnectionState(hostId: String, mode: String, connected: Bool, errCode: String) {
        client?.handleConnectionState(hostId: hostId, mode: mode, connected: connected, errCode: errCode)
    }

    func onEventJSON(hostId: String, seq: Int64, eventJson: String) {
        client?.handleEventJSON(hostId: hostId, seq: seq, eventJson: eventJson)
    }

    func onPhaseEventJSON(hostId: String, phase: String, payloadJson: String) {
        client?.handlePhaseEventJSON(hostId: hostId, phase: phase, payloadJson: payloadJson)
    }

    func onTokenExpired(hostId: String, reason: String) {
        client?.handleTokenExpired(hostId: hostId, reason: reason)
    }

    func onTokenRotated(hostId: String, newToken: String) {
        client?.handleTokenRotated(hostId: hostId, newToken: newToken)
    }

    func onSyncProgress(hostId: String, replayed: Int64, target: Int64, done: Bool) {
        client?.handleSyncProgress(hostId: hostId, replayed: replayed, target: target, done: done)
    }

    func onSnapshotJSON(snapshotJson: String) {
        client?.handleSnapshotSignal(snapshotJson)
    }

    func onPTYOutput(ptyId: String, dataBase64: String) {
        client?.handlePTYOutput(ptyId: ptyId, dataBase64: dataBase64)
    }

    func onPTYClosed(ptyId: String, errMsg: String) {
        client?.handlePTYClosed(ptyId: ptyId, errMsg: errMsg)
    }
}
