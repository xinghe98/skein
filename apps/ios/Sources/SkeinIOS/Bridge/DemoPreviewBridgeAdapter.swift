import Foundation

public actor DemoPreviewBridgeAdapter: BridgeSimulationCapable {
    public nonisolated let events: AsyncStream<SkeinBridgeEvent>
    private let continuation: AsyncStream<SkeinBridgeEvent>.Continuation

    private var state: StateSnapshot
    private var localeTag: String = "en-US"
    private var nextSeq: UInt64 = 200
    private var pendingCodes: [String: String] = [:]
    private var archivedSessionIDs: Set<String> = []
    private var memories: [MemoryRecord] = []
    private var syncTask: Task<Void, Never>?

    public init() {
        var captured: AsyncStream<SkeinBridgeEvent>.Continuation!
        self.events = AsyncStream { continuation in
            captured = continuation
        }
        self.continuation = captured
        self.state = Self.buildRichDemoSnapshot()
    }

    public var schemaVersion: String {
        SkeinProtocolConstants.schemaVersion
    }

    public func setLocale(_ localeTag: String) async {
        self.localeTag = localeTag
    }

    public func registerPairingJSON(_ pairingBundleJSON: String) async throws -> HostInfo {
        guard let data = pairingBundleJSON.data(using: .utf8) else {
            throw SkeinBridgeError.invalidPayload("Invalid UTF-8 pairing payload")
        }
        let bundle: PairingBundle
        do {
            bundle = try SkeinJSONDecoder.make().decode(PairingBundle.self, from: data)
        } catch {
            throw SkeinBridgeError.invalidPayload(error.localizedDescription)
        }
        guard bundle.schemaVersion == SkeinProtocolConstants.schemaVersion else {
            throw SkeinBridgeError.invalidPayload("Unsupported pairing schema_version")
        }
        if bundle.expiresAt <= Date() {
            throw SkeinBridgeError.rpc(
                RPCError(
                    code: -32002,
                    errorCode: .pairingExpired,
                    message: "pairing code expired"
                )
            )
        }

        let hostID = "host-\(bundle.hostName.trimmingCharacters(in: .whitespacesAndNewlines))"
        let mode: TransportMode = (bundle.wssURL?.isEmpty == false) ? .wss : .relay
        let addr = (bundle.wssURL?.isEmpty == false) ? (bundle.wssURL ?? "") : (bundle.relay?.relayURL ?? "")
        let host = HostInfo(
            id: hostID,
            name: bundle.hostName,
            mode: mode,
            address: addr,
            relayURL: bundle.relay?.relayURL,
            relayRouteID: bundle.relay?.routeID,
            certFingerprintSHA256: bundle.certFingerprintSHA256,
            hostPublicKeyX25519: bundle.relay?.hostPublicKeyX25519,
            connected: false,
            daemonVersion: "0.1.0",
            zeroTelemetry: true
        )

        pendingCodes[hostID] = bundle.oneTimeCode
        if let idx = state.hosts.firstIndex(where: { $0.host.id == hostID }) {
            state.hosts[idx] = HostState(
                host: host,
                activeMode: mode,
                phase: .disconnected,
                syncLocalSeq: state.hosts[idx].syncLocalSeq,
                syncTargetSeq: state.hosts[idx].syncTargetSeq,
                lastError: nil,
                harnesses: state.hosts[idx].harnesses
            )
        } else {
            state.hosts.append(
                HostState(
                    host: host,
                    activeMode: mode,
                    phase: .disconnected,
                    syncLocalSeq: 0,
                    syncTargetSeq: 0,
                    lastError: nil,
                    harnesses: Self.defaultHarnesses
                )
            )
        }
        continuation.yield(.connectionPhase(hostID: hostID, mode: mode, phase: .disconnected, connected: false, errorCode: nil, errorArgs: [:]))
        return host
    }

    public func addHost(_ host: HostInfo, token: String) async throws {
        if let idx = state.hosts.firstIndex(where: { $0.host.id == host.id }) {
            state.hosts[idx].host = host
        } else {
            state.hosts.append(
                HostState(
                    host: host,
                    activeMode: host.mode,
                    phase: host.connected ? .live : .disconnected,
                    harnesses: Self.defaultHarnesses
                )
            )
        }
    }

    public func connectHost(_ hostID: String) async throws {
        guard let idx = state.hosts.firstIndex(where: { $0.host.id == hostID }) else {
            throw SkeinBridgeError.rpc(RPCError(code: -32004, errorCode: .invalidParams, message: "unknown host"))
        }

        let initialMode = state.hosts[idx].host.mode
        let connectingPhase: ConnectionPhase = switch initialMode {
        case .local: .connectingLocal
        case .ssh: .connectingSSH
        case .wss: .connectingWSS
        case .relay: .fallbackRelay
        }

        state.hosts[idx].phase = connectingPhase
        state.hosts[idx].lastError = nil
        continuation.yield(
            .connectionPhase(
                hostID: hostID,
                mode: initialMode,
                phase: connectingPhase,
                connected: false,
                errorCode: nil,
                errorArgs: [:]
            )
        )

        if let oneTime = pendingCodes.removeValue(forKey: hostID), !oneTime.isEmpty {
            let token = "demo-tok-\(UUID().uuidString.replacingOccurrences(of: "-", with: "").lowercased())"
            continuation.yield(.tokenIssued(hostID: hostID, accessToken: token))
        }

        // Demonstrate smooth syncing_seq catch-up then live state.
        let targetSeq = max(state.hosts[idx].syncTargetSeq, state.hosts[idx].syncLocalSeq + 12)
        let localStart = max(0, targetSeq > 12 ? targetSeq - 12 : 0)
        state.hosts[idx].phase = .syncingSeq
        state.hosts[idx].syncLocalSeq = localStart
        state.hosts[idx].syncTargetSeq = targetSeq
        continuation.yield(
            .connectionPhase(
                hostID: hostID,
                mode: initialMode,
                phase: .syncingSeq,
                connected: false,
                errorCode: nil,
                errorArgs: [:]
            )
        )
        continuation.yield(.syncProgress(hostID: hostID, localSeq: localStart, targetSeq: targetSeq))

        try? await Task.sleep(for: .milliseconds(160))

        guard let liveIdx = state.hosts.firstIndex(where: { $0.host.id == hostID }) else { return }
        state.hosts[liveIdx].phase = .live
        state.hosts[liveIdx].activeMode = initialMode
        state.hosts[liveIdx].host.connected = true
        state.hosts[liveIdx].syncLocalSeq = targetSeq
        state.hosts[liveIdx].syncTargetSeq = targetSeq
        continuation.yield(.syncProgress(hostID: hostID, localSeq: targetSeq, targetSeq: targetSeq))
        continuation.yield(
            .connectionPhase(
                hostID: hostID,
                mode: initialMode,
                phase: .live,
                connected: true,
                errorCode: nil,
                errorArgs: [:]
            )
        )
        continuation.yield(.connectionState(hostID: hostID, mode: initialMode, connected: true, errorCode: nil))
    }

    public func disconnectHost(_ hostID: String) async throws {
        guard let idx = state.hosts.firstIndex(where: { $0.host.id == hostID }) else { return }
        let mode = state.hosts[idx].activeMode
        state.hosts[idx].phase = .disconnected
        state.hosts[idx].host.connected = false
        continuation.yield(
            .connectionPhase(
                hostID: hostID,
                mode: mode,
                phase: .disconnected,
                connected: false,
                errorCode: nil,
                errorArgs: [:]
            )
        )
        continuation.yield(.connectionState(hostID: hostID, mode: mode, connected: false, errorCode: nil))
    }

    public func removeHost(_ hostID: String) async throws {
        state.hosts.removeAll { $0.host.id == hostID }
        let removedSessionIDs = state.sessions.values.filter { $0.hostID == hostID }.map(\.id)
        for sid in removedSessionIDs {
            state.sessions.removeValue(forKey: sid)
            state.timelines.removeValue(forKey: sid)
            state.approvals.removeValue(forKey: sid)
        }
    }

    public func listHosts() async throws -> [HostInfo] {
        state.hosts.map(\.host)
    }

    public func listSessions(hostID: String, projectID: String) async throws -> [Session] {
        state.sessions.values.filter { session in
            (hostID.isEmpty || session.hostID == hostID) &&
            (projectID.isEmpty || session.projectID == projectID)
        }
    }

    public func getSessionDigest(hostID: String, sessionID: String) async throws -> SessionDigest {
        guard let digest = state.derivedDigests().first(where: { $0.sessionID == sessionID }) else {
            throw SkeinBridgeError.rpc(
                RPCError(
                    code: -32004,
                    errorCode: .sessionNotFound,
                    message: "session not found",
                    args: ["session_id": .string(sessionID)]
                )
            )
        }
        return digest
    }

    public func snapshot() async throws -> StateSnapshot {
        state
    }

    public func allApprovals() async throws -> [ApprovalRequest] {
        state.allApprovals
    }

    public func isSyncing(hostID: String) async -> Bool {
        state.hostState(for: hostID)?.phase == .syncingSeq
    }

    public func startTurn(hostID: String, sessionID: String, prompt: String, clientMsgID: String) async throws -> String {
        let resolvedID = clientMsgID.isEmpty ? "cmsg-\(UUID().uuidString.lowercased())" : clientMsgID
        guard let sess = state.sessions[sessionID] else {
            throw SkeinBridgeError.rpc(
                RPCError(code: -32004, errorCode: .sessionNotFound, message: "session not found", args: ["session_id": .string(sessionID)])
            )
        }
        if state.hostState(for: sess.hostID)?.phase != .live {
            var tl = state.timelines[sessionID] ?? SessionTimeline(sessionID: sessionID)
            tl.optimistic.append(
                OptimisticMessage(
                    clientMsgID: resolvedID,
                    sessionID: sessionID,
                    kind: OptimisticMessage.kindTurnStart,
                    text: prompt,
                    createdAt: Date(),
                    deliveryFailed: true
                )
            )
            state.timelines[sessionID] = tl
            throw SkeinBridgeError.transportFailure("Host is not connected")
        }

        nextSeq += 1
        let turnID = "turn-\(nextSeq)"
        let env = EventEnvelope(
            seq: nextSeq,
            sessionSeq: nextSeq,
            sessionID: sessionID,
            turnID: turnID,
            timestamp: Date(),
            type: .turnStarted,
            payload: .object([
                "turn_id": .string(turnID),
                "prompt": .string(prompt),
                "client_msg_id": .string(resolvedID)
            ])
        )
        state.apply(envelope: env, hostID: sess.hostID)
        continuation.yield(.event(hostID: sess.hostID, seq: nextSeq, envelope: env))

        // Emit simulated assistant response cleanly.
        nextSeq += 1
        let sanitizedPrompt = prompt.replacingOccurrences(of: "\"", with: "'")
        let replyEnv = EventEnvelope(
            seq: nextSeq,
            sessionSeq: nextSeq,
            sessionID: sessionID,
            turnID: turnID,
            timestamp: Date(),
            type: .messageCompleted,
            payload: .object([
                "message_id": .string("msg-\(nextSeq)"),
                "role": .string("assistant"),
                "content": .string("Acknowledged on `\(sess.hostID)`:\n\n```swift\n// Demo turn completed cleanly\nprint(\"Processed: \(sanitizedPrompt)\")\n```")
            ])
        )
        state.apply(envelope: replyEnv, hostID: sess.hostID)
        continuation.yield(.event(hostID: sess.hostID, seq: nextSeq, envelope: replyEnv))

        nextSeq += 1
        let doneEnv = EventEnvelope(
            seq: nextSeq,
            sessionSeq: nextSeq,
            sessionID: sessionID,
            turnID: turnID,
            timestamp: Date(),
            type: .turnCompleted,
            payload: .object([
                "turn_id": .string(turnID),
                "stop_reason": .string("end_turn"),
                "duration_ms": .int(640)
            ])
        )
        state.apply(envelope: doneEnv, hostID: sess.hostID)
        continuation.yield(.event(hostID: sess.hostID, seq: nextSeq, envelope: doneEnv))

        return resolvedID
    }

    public func steerTurn(
        hostID: String,
        sessionID: String,
        turnID: String,
        instruction: String,
        clientMsgID: String
    ) async throws -> String {
        let resolvedID = clientMsgID.isEmpty ? "cmsg-\(UUID().uuidString.lowercased())" : clientMsgID
        guard let sess = state.sessions[sessionID] else {
            throw SkeinBridgeError.rpc(RPCError(code: -32004, errorCode: .sessionNotFound, message: "session not found"))
        }
        guard sess.capabilities.canSteer else {
            throw SkeinBridgeError.rpc(
                RPCError(
                    code: -32007,
                    errorCode: .capabilityUnsupported,
                    message: "harness does not support mid-turn steer",
                    args: ["capability": .string("can_steer")]
                )
            )
        }
        nextSeq += 1
        let env = EventEnvelope(
            seq: nextSeq,
            sessionSeq: nextSeq,
            sessionID: sessionID,
            turnID: turnID,
            timestamp: Date(),
            type: .turnSteered,
            payload: .object([
                "turn_id": .string(turnID),
                "instruction": .string(instruction),
                "client_msg_id": .string(resolvedID)
            ])
        )
        state.apply(envelope: env, hostID: sess.hostID)
        continuation.yield(.event(hostID: sess.hostID, seq: nextSeq, envelope: env))
        return resolvedID
    }

    public func retryOptimistic(clientMsgID: String) async throws {
        for (sid, var tl) in state.timelines {
            if let idx = tl.optimistic.firstIndex(where: { $0.clientMsgID == clientMsgID }) {
                let msg = tl.optimistic[idx]
                tl.optimistic.remove(at: idx)
                state.timelines[sid] = tl
                let hostID = state.sessions[sid]?.hostID ?? "host-lab-gpu-01"
                if state.hostState(for: hostID)?.phase != .live {
                    tl.optimistic.append(
                        OptimisticMessage(
                            clientMsgID: clientMsgID,
                            sessionID: sid,
                            kind: msg.kind,
                            text: msg.text,
                            createdAt: msg.createdAt,
                            deliveryFailed: true
                        )
                    )
                    state.timelines[sid] = tl
                    throw SkeinBridgeError.transportFailure("Host still disconnected")
                }
                _ = try await startTurn(hostID: hostID, sessionID: sid, prompt: msg.text, clientMsgID: clientMsgID)
                return
            }
        }
    }

    public func dismissOptimistic(clientMsgID: String) async -> Bool {
        for (sid, var tl) in state.timelines {
            let before = tl.optimistic.count
            tl.optimistic.removeAll { $0.clientMsgID == clientMsgID }
            if tl.optimistic.count != before {
                state.timelines[sid] = tl
                return true
            }
        }
        return false
    }

    public func cancelTurn(hostID: String, sessionID: String, turnID: String) async throws {
        guard let sess = state.sessions[sessionID] else { return }
        guard sess.capabilities.supportsCancel else {
            throw SkeinBridgeError.rpc(
                RPCError(
                    code: -32007,
                    errorCode: .capabilityUnsupported,
                    message: "harness does not support cancel",
                    args: ["capability": .string("supports_cancel")]
                )
            )
        }
        nextSeq += 1
        let env = EventEnvelope(
            seq: nextSeq,
            sessionSeq: nextSeq,
            sessionID: sessionID,
            turnID: turnID,
            timestamp: Date(),
            type: .turnCompleted,
            payload: .object([
                "turn_id": .string(turnID),
                "stop_reason": .string("cancelled")
            ])
        )
        state.apply(envelope: env, hostID: sess.hostID)
        continuation.yield(.event(hostID: sess.hostID, seq: nextSeq, envelope: env))
    }

    public func respondApproval(
        hostID: String,
        sessionID: String,
        approvalID: String,
        decision: ApprovalDecision,
        note: String
    ) async throws {
        let resolvedHostID = hostID.isEmpty ? (state.sessions[sessionID]?.hostID ?? "") : hostID
        if state.hostState(for: resolvedHostID)?.phase == .syncingSeq {
            throw SkeinBridgeError.rpc(
                RPCError(code: -32005, errorCode: .sessionBusy, message: "host is syncing missed events", args: ["session_id": .string(sessionID)])
            )
        }

        nextSeq += 1
        let env = EventEnvelope(
            seq: nextSeq,
            sessionSeq: nextSeq,
            sessionID: sessionID,
            timestamp: Date(),
            type: .approvalResolved,
            payload: .object([
                "approval_id": .string(approvalID),
                "session_id": .string(sessionID),
                "decision": .string(decision.rawValue),
                "note": .string(note),
                "resolved_at": .string(SkeinDateParser.format(Date()))
            ])
        )
        state.apply(envelope: env, hostID: resolvedHostID)
        continuation.yield(.event(hostID: resolvedHostID, seq: nextSeq, envelope: env))
    }

    public func openProject(hostID: String, rootPath: String) async throws -> Project {
        let trimmed = rootPath.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else {
            throw SkeinBridgeError.invalidPayload("rootPath is required")
        }
        if let existing = state.projects.first(where: { $0.hostID == hostID && $0.rootPath == trimmed }) {
            return existing
        }
        let name = URL(fileURLWithPath: trimmed).lastPathComponent
        let project = Project(
            id: "proj-demo-\(UUID().uuidString.prefix(8).lowercased())",
            hostID: hostID,
            name: name.isEmpty ? "project" : name,
            rootPath: trimmed,
            defaultBranch: "main"
        )
        state.projects.append(project)
        return project
    }

    public func listWorktrees(hostID: String, projectID: String) async throws -> [WorktreeInfo] {
        if projectID.isEmpty {
            return state.worktrees.values.flatMap { $0 }
        }
        return state.worktrees[projectID] ?? []
    }

    public func createWorktree(
        hostID: String,
        projectID: String,
        branch: String,
        baseBranch: String
    ) async throws -> WorktreeInfo {
        let suffix = UUID().uuidString.prefix(6).lowercased()
        let trimmedBranch = branch.trimmingCharacters(in: .whitespacesAndNewlines)
        let resolvedBranch = trimmedBranch.isEmpty ? "skein/\(suffix)" : trimmedBranch
        let trimmedBase = baseBranch.trimmingCharacters(in: .whitespacesAndNewlines)
        let wt = WorktreeInfo(
            id: "wt-demo-\(suffix)",
            projectID: projectID,
            name: resolvedBranch,
            path: "/srv/worktrees/\(resolvedBranch)",
            branch: resolvedBranch,
            baseBranch: trimmedBase.isEmpty ? "main" : trimmedBase,
            updatedAt: Date()
        )
        var list = state.worktrees[projectID] ?? []
        list.append(wt)
        state.worktrees[projectID] = list
        return wt
    }

    public func diffWorktree(hostID: String, worktreeID: String) async throws -> DiffUpdatedPayload {
        state.diffs[worktreeID] ?? DiffUpdatedPayload(worktreeID: worktreeID)
    }

    public func mergeWorktreeJSON(
        hostID: String,
        projectID: String,
        worktreeID: String,
        sourceBranch: String,
        targetBranch: String,
        strategy: String,
        commitMessage: String
    ) async throws -> String {
        let resolvedStrategy = strategy.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? "squash" : strategy
        var payload: [String: JSONValue] = [
            "merged": .bool(true),
            "project_id": .string(projectID),
            "worktree_id": .string(worktreeID),
            "source_branch": .string(sourceBranch),
            "target_branch": .string(targetBranch),
            "strategy": .string(resolvedStrategy)
        ]
        if !commitMessage.isEmpty {
            payload["commit_message"] = .string(commitMessage)
        }
        let data = try SkeinJSONEncoder.make().encode(JSONValue.object(payload))
        guard let raw = String(data: data, encoding: .utf8) else {
            throw SkeinBridgeError.invalidPayload("UTF-8 encoding failed for mergeWorktreeJSON")
        }
        return raw
    }

    public func removeWorktree(hostID: String, projectID: String, worktreeID: String, force: Bool) async throws {
        if projectID.isEmpty {
            for (pid, var list) in state.worktrees {
                list.removeAll { $0.id == worktreeID }
                state.worktrees[pid] = list
            }
        } else if var list = state.worktrees[projectID] {
            list.removeAll { $0.id == worktreeID }
            state.worktrees[projectID] = list
        }
    }

    public func createSession(
        hostID: String,
        projectID: String,
        worktreeID: String,
        title: String,
        harness: HarnessKind,
        model: String,
        accessMode: AccessMode?,
        createWorktree: Bool
    ) async throws -> Session {
        let resolvedWorktreeID: String
        if !worktreeID.isEmpty {
            resolvedWorktreeID = worktreeID
        } else if createWorktree {
            resolvedWorktreeID = try await self.createWorktree(
                hostID: hostID,
                projectID: projectID,
                branch: "",
                baseBranch: "main"
            ).id
        } else {
            resolvedWorktreeID = ""
        }

        let now = Date()
        let caps = Self.defaultHarnesses.first(where: { $0.kind == harness })?.capabilities ?? .allEnabled
        let sess = Session(
            id: "sess-demo-\(UUID().uuidString.prefix(8).lowercased())",
            projectID: projectID,
            worktreeID: resolvedWorktreeID,
            hostID: hostID,
            parentSessionID: nil,
            title: title.isEmpty ? "New Session" : title,
            harness: harness,
            model: model.isEmpty ? nil : model,
            accessMode: accessMode ?? .ask,
            status: .idle,
            capabilities: caps,
            lastSeq: 0,
            unreadApprovals: 0,
            additions: 0,
            deletions: 0,
            createdAt: now,
            updatedAt: now
        )
        state.sessions[sess.id] = sess
        state.timelines[sess.id] = SessionTimeline(sessionID: sess.id)
        return sess
    }

    public func forkSession(
        hostID: String,
        sessionID: String,
        title: String,
        worktreeID: String,
        targetHarness: HarnessKind?,
        targetModel: String,
        createWorktree: Bool
    ) async throws -> Session {
        guard let parent = state.sessions[sessionID] else {
            throw SkeinBridgeError.rpc(
                RPCError(
                    code: -32004,
                    errorCode: .sessionNotFound,
                    message: "session not found",
                    args: ["session_id": .string(sessionID)]
                )
            )
        }

        let resolvedHostID = hostID.isEmpty ? parent.hostID : hostID
        let resolvedWorktreeID: String
        if !worktreeID.isEmpty {
            resolvedWorktreeID = worktreeID
        } else if createWorktree {
            resolvedWorktreeID = try await self.createWorktree(
                hostID: resolvedHostID,
                projectID: parent.projectID,
                branch: "",
                baseBranch: "main"
            ).id
        } else {
            resolvedWorktreeID = parent.worktreeID
        }

        let resolvedHarness = targetHarness ?? parent.harness
        let caps = Self.defaultHarnesses.first(where: { $0.kind == resolvedHarness })?.capabilities ?? parent.capabilities
        let now = Date()
        let child = Session(
            id: "sess-fork-\(UUID().uuidString.prefix(8).lowercased())",
            projectID: parent.projectID,
            worktreeID: resolvedWorktreeID,
            hostID: resolvedHostID,
            parentSessionID: parent.id,
            title: title.isEmpty ? "\(parent.title) (fork)" : title,
            harness: resolvedHarness,
            model: targetModel.isEmpty ? parent.model : targetModel,
            accessMode: parent.accessMode,
            status: .idle,
            capabilities: caps,
            lastSeq: 0,
            unreadApprovals: 0,
            additions: 0,
            deletions: 0,
            createdAt: now,
            updatedAt: now
        )
        state.sessions[child.id] = child
        state.timelines[child.id] = SessionTimeline(sessionID: child.id)
        return child
    }

    public func setSessionHarness(
        hostID: String,
        sessionID: String,
        harness: HarnessKind,
        model: String
    ) async throws -> Session {
        guard var sess = state.sessions[sessionID] else {
            throw SkeinBridgeError.rpc(
                RPCError(code: -32004, errorCode: .sessionNotFound, message: "session not found", args: ["session_id": .string(sessionID)])
            )
        }
        sess.harness = harness
        if !model.isEmpty {
            sess.model = model
        }
        if let harnessInfo = Self.defaultHarnesses.first(where: { $0.kind == harness }) {
            sess.capabilities = harnessInfo.capabilities
        }
        sess.updatedAt = Date()
        state.sessions[sessionID] = sess
        return sess
    }

    public func moveSessionWorktree(
        hostID: String,
        sessionID: String,
        worktreeID: String,
        branch: String,
        baseBranch: String,
        createWorktree: Bool
    ) async throws -> Session {
        guard var sess = state.sessions[sessionID] else {
            throw SkeinBridgeError.rpc(
                RPCError(code: -32004, errorCode: .sessionNotFound, message: "session not found", args: ["session_id": .string(sessionID)])
            )
        }
        if !worktreeID.isEmpty {
            sess.worktreeID = worktreeID
        } else if createWorktree {
            let created = try await self.createWorktree(
                hostID: hostID.isEmpty ? sess.hostID : hostID,
                projectID: sess.projectID,
                branch: branch,
                baseBranch: baseBranch
            )
            sess.worktreeID = created.id
        }
        sess.updatedAt = Date()
        state.sessions[sessionID] = sess
        return sess
    }

    public func mergeBackSession(
        hostID: String,
        childSessionID: String,
        note: String,
        startTurn: Bool
    ) async throws -> MergeBackSessionResult {
        guard let child = state.sessions[childSessionID] else {
            throw SkeinBridgeError.rpc(
                RPCError(code: -32004, errorCode: .sessionNotFound, message: "session not found", args: ["session_id": .string(childSessionID)])
            )
        }
        guard let parentID = child.parentSessionID, !parentID.isEmpty else {
            throw SkeinBridgeError.rpc(
                RPCError(code: -32602, errorCode: .invalidParams, message: "session has no parent")
            )
        }
        let parentHarness = state.sessions[parentID]?.harness ?? child.harness
        let handoff = ContextHandoffPacket(
            sourceSessionID: child.id,
            sourceHarness: child.harness,
            targetHarness: parentHarness,
            mode: "merge_back",
            fromSeq: 0,
            toSeq: child.lastSeq,
            tokenCap: 4000,
            estimatedTokens: 128,
            includedItems: 1,
            omittedItems: 0,
            promptText: note.isEmpty ? "Merged findings from \(child.title)" : note,
            generatedAt: Date()
        )
        return MergeBackSessionResult(
            parentSessionID: parentID,
            childSessionID: child.id,
            handoff: handoff,
            turnID: startTurn ? "turn-mb-\(UUID().uuidString.prefix(8).lowercased())" : nil,
            queuedForNextTurn: !startTurn
        )
    }

    public func previewSessionHandoff(
        hostID: String,
        sessionID: String,
        targetHarness: HarnessKind?
    ) async throws -> ContextHandoffPacket {
        guard let sess = state.sessions[sessionID] else {
            throw SkeinBridgeError.rpc(
                RPCError(code: -32004, errorCode: .sessionNotFound, message: "session not found", args: ["session_id": .string(sessionID)])
            )
        }
        let resolvedTarget = targetHarness ?? sess.harness
        let msgCount = state.timelines[sessionID]?.messages.count ?? 0
        return ContextHandoffPacket(
            sourceSessionID: sess.id,
            sourceHarness: sess.harness,
            targetHarness: resolvedTarget,
            mode: "full",
            fromSeq: 0,
            toSeq: sess.lastSeq,
            tokenCap: 4000,
            estimatedTokens: 256,
            includedItems: msgCount,
            omittedItems: 0,
            promptText: "Portable handoff preview from \(sess.title) to \(resolvedTarget.rawValue)",
            generatedAt: Date()
        )
    }

    public func listChildSessions(
        hostID: String,
        parentSessionID: String,
        includeArchived: Bool
    ) async throws -> [Session] {
        state.sessions.values.filter { sess in
            sess.parentSessionID == parentSessionID &&
            (hostID.isEmpty || sess.hostID == hostID) &&
            (includeArchived || !archivedSessionIDs.contains(sess.id))
        }
    }

    public func renameSession(hostID: String, sessionID: String, title: String) async throws -> Session {
        guard var sess = state.sessions[sessionID] else {
            throw SkeinBridgeError.rpc(
                RPCError(code: -32004, errorCode: .sessionNotFound, message: "session not found", args: ["session_id": .string(sessionID)])
            )
        }
        sess.title = title
        sess.updatedAt = Date()
        state.sessions[sessionID] = sess
        return sess
    }

    public func archiveSession(hostID: String, sessionID: String, archived: Bool) async throws {
        guard state.sessions[sessionID] != nil else {
            throw SkeinBridgeError.rpc(
                RPCError(code: -32004, errorCode: .sessionNotFound, message: "session not found", args: ["session_id": .string(sessionID)])
            )
        }
        if archived {
            archivedSessionIDs.insert(sessionID)
        } else {
            archivedSessionIDs.remove(sessionID)
        }
    }

    public func setSessionModel(hostID: String, sessionID: String, model: String) async throws {
        guard var sess = state.sessions[sessionID] else {
            throw SkeinBridgeError.rpc(
                RPCError(code: -32004, errorCode: .sessionNotFound, message: "session not found", args: ["session_id": .string(sessionID)])
            )
        }
        sess.model = model
        sess.updatedAt = Date()
        state.sessions[sessionID] = sess
    }

    public func setSessionAccessMode(hostID: String, sessionID: String, mode: AccessMode) async throws {
        guard var sess = state.sessions[sessionID] else {
            throw SkeinBridgeError.rpc(
                RPCError(code: -32004, errorCode: .sessionNotFound, message: "session not found", args: ["session_id": .string(sessionID)])
            )
        }
        sess.accessMode = mode
        sess.updatedAt = Date()
        state.sessions[sessionID] = sess
    }

    public func submitAnnotationsJSON(hostID: String, paramsJSON: String) async throws {
        guard let data = paramsJSON.data(using: .utf8) else {
            throw SkeinBridgeError.invalidPayload("Invalid UTF-8 annotations payload")
        }
        do {
            _ = try SkeinJSONDecoder.make().decode([String: JSONValue].self, from: data)
        } catch {
            throw SkeinBridgeError.invalidPayload(error.localizedDescription)
        }
    }

    public func listMemories(
        hostID: String,
        projectID: String,
        sessionID: String,
        scope: String
    ) async throws -> [MemoryRecord] {
        memories.filter { rec in
            (projectID.isEmpty || rec.projectID == projectID) &&
            (sessionID.isEmpty || rec.sessionID == sessionID) &&
            (scope.isEmpty || rec.scope == scope)
        }
    }

    private struct MemoryUpsertPayload: Decodable, Sendable {
        let projectID: String?
        let sessionID: String?
        let scope: String?
        let key: String?
        let content: String?
        let tags: [String]?

        enum CodingKeys: String, CodingKey {
            case projectID = "project_id"
            case sessionID = "session_id"
            case scope
            case key
            case content
            case tags
        }
    }

    public func upsertMemoryJSON(hostID: String, paramsJSON: String) async throws {
        guard let data = paramsJSON.data(using: .utf8) else {
            throw SkeinBridgeError.invalidPayload("Invalid UTF-8 memory payload")
        }
        let payload: MemoryUpsertPayload
        do {
            payload = try SkeinJSONDecoder.make().decode(MemoryUpsertPayload.self, from: data)
        } catch {
            throw SkeinBridgeError.invalidPayload(error.localizedDescription)
        }

        let projectID = payload.projectID ?? ""
        let sessionID = payload.sessionID
        let scope = (payload.scope?.isEmpty == false) ? (payload.scope ?? "project") : "project"
        let key = payload.key ?? ""
        let content = payload.content ?? ""
        let tags = payload.tags ?? []

        if let idx = memories.firstIndex(where: {
            $0.projectID == projectID && $0.sessionID == sessionID && $0.scope == scope && $0.key == key
        }) {
            memories[idx] = MemoryRecord(
                id: memories[idx].id,
                projectID: projectID,
                sessionID: sessionID,
                scope: scope,
                key: key,
                content: content,
                tags: tags,
                updatedAt: Date()
            )
        } else {
            memories.append(
                MemoryRecord(
                    id: "mem-demo-\(UUID().uuidString.prefix(8).lowercased())",
                    projectID: projectID,
                    sessionID: sessionID,
                    scope: scope,
                    key: key,
                    content: content,
                    tags: tags,
                    updatedAt: Date()
                )
            )
        }
    }

    public func close() async {
        syncTask?.cancel()
        continuation.finish()
    }

    // MARK: - Simulation Triggers

    public func simulateSecurityMismatch(errorCode: SkeinErrorCode) async {
        let hostID = "host-lab-gpu-01"
        let mode: TransportMode = (errorCode == .relayE2EEAuthFailed) ? .relay : .wss
        let expected = (errorCode == .relayE2EEAuthFailed)
            ? "x25519:MC4CAQAwBQYDK2VuBCIEIJ8v4s1n7qZ0x2k9m3p5r7t9v1x3z5a7"
            : "sha256:8f434346648f6b96df89dda901c5176b10a6d83961dd3c1ac88b59b2dc327aa4"
        let actual = (errorCode == .relayE2EEAuthFailed)
            ? "x25519:UNTRUSTED999999999999999999999999999999999999999"
            : "sha256:0000000000000000000000000000000000000000000000000000000000000000"

        let args: [String: JSONValue] = [
            "host": .string("lab-gpu-01"),
            "expected": .string(expected),
            "actual": .string(actual)
        ]

        if let idx = state.hosts.firstIndex(where: { $0.host.id == hostID }) {
            state.hosts[idx].phase = .disconnected
            state.hosts[idx].host.connected = false
            state.hosts[idx].lastError = RPCError(
                code: -32003,
                errorCode: errorCode,
                message: "peer verification failed",
                args: args
            )
        }

        continuation.yield(
            .connectionPhase(
                hostID: hostID,
                mode: mode,
                phase: .disconnected,
                connected: false,
                errorCode: errorCode,
                errorArgs: args
            )
        )
    }

    public func simulateSyncLockout(durationSeconds: TimeInterval = 4.0) async {
        syncTask?.cancel()
        let hostID = "host-lab-gpu-01"
        guard let idx = state.hosts.firstIndex(where: { $0.host.id == hostID }) else { return }

        state.hosts[idx].phase = .syncingSeq
        state.hosts[idx].syncLocalSeq = 130
        state.hosts[idx].syncTargetSeq = 142
        let mode = state.hosts[idx].activeMode

        continuation.yield(.connectionPhase(hostID: hostID, mode: mode, phase: .syncingSeq, connected: false, errorCode: nil, errorArgs: [:]))
        continuation.yield(.syncProgress(hostID: hostID, localSeq: 130, targetSeq: 142))

        syncTask = Task {
            let steps: [UInt64] = [134, 138, 142]
            let stepNs = max(0.2, durationSeconds / Double(steps.count))
            for seq in steps {
                try? await Task.sleep(for: .seconds(stepNs))
                if Task.isCancelled { return }
                await advanceSimulatedSync(hostID: hostID, localSeq: seq, targetSeq: 142)
            }
        }
    }

    private func advanceSimulatedSync(hostID: String, localSeq: UInt64, targetSeq: UInt64) {
        guard let idx = state.hosts.firstIndex(where: { $0.host.id == hostID }) else { return }
        state.hosts[idx].syncLocalSeq = localSeq
        state.hosts[idx].syncTargetSeq = targetSeq
        let mode = state.hosts[idx].activeMode
        continuation.yield(.syncProgress(hostID: hostID, localSeq: localSeq, targetSeq: targetSeq))
        if localSeq >= targetSeq {
            state.hosts[idx].phase = .live
            state.hosts[idx].host.connected = true
            continuation.yield(.connectionPhase(hostID: hostID, mode: mode, phase: .live, connected: true, errorCode: nil, errorArgs: [:]))
        }
    }

    public func simulateOptimisticFailure(sessionID: String, text: String) async {
        let targetSID = sessionID.isEmpty ? "sess-ssh-pinning" : sessionID
        var tl = state.timelines[targetSID] ?? SessionTimeline(sessionID: targetSID)
        let msg = OptimisticMessage(
            clientMsgID: "cmsg-sim-\(UUID().uuidString.prefix(8).lowercased())",
            sessionID: targetSID,
            kind: OptimisticMessage.kindTurnStart,
            text: text,
            createdAt: Date(),
            deliveryFailed: true
        )
        tl.optimistic.append(msg)
        state.timelines[targetSID] = tl
    }

    public func resetDemoState() async {
        syncTask?.cancel()
        archivedSessionIDs.removeAll()
        memories.removeAll()
        state = Self.buildRichDemoSnapshot()
        for hostState in state.hosts {
            continuation.yield(
                .connectionPhase(
                    hostID: hostState.host.id,
                    mode: hostState.activeMode,
                    phase: hostState.phase,
                    connected: hostState.host.connected,
                    errorCode: nil,
                    errorArgs: [:]
                )
            )
            if hostState.phase == .syncingSeq {
                continuation.yield(
                    .syncProgress(
                        hostID: hostState.host.id,
                        localSeq: hostState.syncLocalSeq,
                        targetSeq: hostState.syncTargetSeq
                    )
                )
            }
        }
    }

    // MARK: - Rich Demo Showcase Fixture

    private static let defaultHarnesses: [HarnessInfo] = [
        HarnessInfo(
            kind: .codex,
            displayName: "Codex CLI",
            available: true,
            version: "0.24.0",
            capabilities: .allEnabled
        ),
        HarnessInfo(
            kind: .agy,
            displayName: "Antigravity",
            available: true,
            version: "2.0.0",
            capabilities: Capabilities(
                canSteer: true,
                canFork: false,
                canResume: true,
                supportsThinking: true,
                supportsApprovals: true,
                supportsModelSwitch: true,
                supportsCancel: true
            )
        ),
        HarnessInfo(
            kind: .opencode,
            displayName: "OpenCode",
            available: true,
            version: "0.3.12",
            capabilities: Capabilities(
                canSteer: false,
                canFork: true,
                canResume: true,
                supportsThinking: true,
                supportsApprovals: true,
                supportsModelSwitch: true,
                supportsCancel: true
            )
        ),
        HarnessInfo(
            kind: .omp,
            displayName: "Oh-My-Pi",
            available: true,
            version: "19.2.0",
            capabilities: Capabilities(
                canSteer: true,
                canFork: true,
                canResume: true,
                supportsThinking: true,
                supportsApprovals: true,
                supportsModelSwitch: true,
                supportsCancel: false
            )
        )
    ]

    public static func buildRichDemoSnapshot() -> StateSnapshot {
        let now = Date()

        let hostLab = HostState(
            host: HostInfo(
                id: "host-lab-gpu-01",
                name: "lab-gpu-01",
                mode: .wss,
                address: "wss://100.84.12.9:49280/ws",
                relayURL: "wss://relay.skein.example.net/v1/route",
                relayRouteID: "rt_9f82b1c4d5e6a708",
                certFingerprintSHA256: "sha256:8f434346648f6b96df89dda901c5176b10a6d83961dd3c1ac88b59b2dc327aa4",
                hostPublicKeyX25519: "MC4CAQAwBQYDK2VuBCIEIJ8v4s1n7qZ0x2k9m3p5r7t9v1x3z5a7",
                connected: true,
                daemonVersion: "0.1.0",
                zeroTelemetry: true
            ),
            activeMode: .wss,
            phase: .live,
            syncLocalSeq: 142,
            syncTargetSeq: 142,
            harnesses: defaultHarnesses
        )

        let hostMac = HostState(
            host: HostInfo(
                id: "host-mac-studio",
                name: "mac-studio",
                mode: .relay,
                address: "wss://relay.skein.example.net/v1/route",
                relayURL: "wss://relay.skein.example.net/v1/route",
                relayRouteID: "rt_55c0e19a8411f204",
                certFingerprintSHA256: "sha256:3d920f1a81e7b902267d3420a18bc517e64aa8c88321b40a9c00319874ea11f2",
                hostPublicKeyX25519: "MC4CAQAwBQYDK2VuBCIEIA9w1y3b5d7f9h1j3k5m7n9p1r3t5v7x",
                connected: true,
                daemonVersion: "0.1.0",
                zeroTelemetry: true
            ),
            activeMode: .relay,
            phase: .live,
            syncLocalSeq: 89,
            syncTargetSeq: 89,
            harnesses: defaultHarnesses
        )

        let hostEdge = HostState(
            host: HostInfo(
                id: "host-edge-build-02",
                name: "edge-build-02",
                mode: .relay,
                address: "wss://relay.skein.example.net/v1/route",
                relayURL: "wss://relay.skein.example.net/v1/route",
                relayRouteID: "rt_21aa80c3991e4b10",
                hostPublicKeyX25519: "MC4CAQAwBQYDK2VuBCIEIH7e9g1i3k5m7o9q1s3u5w7y9a1c3e5g",
                connected: false,
                daemonVersion: "0.1.0",
                zeroTelemetry: true
            ),
            activeMode: .relay,
            phase: .syncingSeq,
            syncLocalSeq: 118,
            syncTargetSeq: 140,
            harnesses: defaultHarnesses
        )

        let sessPinning = Session(
            id: "sess-ssh-pinning",
            projectID: "proj-skein",
            worktreeID: "wt-auth",
            hostID: hostLab.host.id,
            title: "Ed25519 TLS Pinning & Keepalive",
            harness: .codex,
            model: "gpt-5-codex",
            accessMode: .ask,
            status: .waitingApproval,
            capabilities: defaultHarnesses[0].capabilities,
            lastSeq: 104,
            unreadApprovals: 1,
            additions: 138,
            deletions: 7,
            createdAt: now.addingTimeInterval(-900),
            updatedAt: now.addingTimeInterval(-12)
        )

        let sessRelay = Session(
            id: "sess-relay-aead",
            projectID: "proj-skein",
            worktreeID: "wt-relay",
            hostID: hostMac.host.id,
            title: "X25519-ChaCha20Poly1305 Relay Framing",
            harness: .agy,
            model: "gemini-2.5-pro",
            accessMode: .autoEdit,
            status: .running,
            capabilities: defaultHarnesses[1].capabilities,
            lastSeq: 89,
            unreadApprovals: 1,
            additions: 84,
            deletions: 12,
            createdAt: now.addingTimeInterval(-600),
            updatedAt: now.addingTimeInterval(-25)
        )

        let sessOpenCode = Session(
            id: "sess-opencode-audit",
            projectID: "proj-skein",
            worktreeID: "wt-cap",
            hostID: hostLab.host.id,
            title: "OpenCode Capability Gating Audit",
            harness: .opencode,
            model: "claude-sonnet-4",
            accessMode: .ask,
            status: .running,
            capabilities: defaultHarnesses[2].capabilities,
            lastSeq: 54,
            unreadApprovals: 0,
            additions: 19,
            deletions: 3,
            createdAt: now.addingTimeInterval(-420),
            updatedAt: now.addingTimeInterval(-40)
        )

        let sessEdge = Session(
            id: "sess-edge-replay",
            projectID: "proj-arm64",
            worktreeID: "wt-release",
            hostID: hostEdge.host.id,
            title: "Cross-Compile ARM64 Release",
            harness: .omp,
            model: "omp-default",
            accessMode: .ask,
            status: .waitingApproval,
            capabilities: defaultHarnesses[3].capabilities,
            lastSeq: 118,
            unreadApprovals: 1,
            additions: 22,
            deletions: 5,
            createdAt: now.addingTimeInterval(-1800),
            updatedAt: now.addingTimeInterval(-80)
        )

        let apprPinning = ApprovalRequest(
            approvalID: "appr-demo-01",
            sessionID: sessPinning.id,
            turnID: "turn-01",
            toolCallID: "tc-test-01",
            kind: .command,
            command: "go test -race ./internal/transport/...",
            cwd: "/srv/worktrees/wt-auth",
            reasonCode: "EXEC_OUTSIDE_SANDBOX",
            options: [.approveOnce, .approveSession, .deny],
            createdAt: now.addingTimeInterval(-95)
        )

        let apprRelay = ApprovalRequest(
            approvalID: "appr-demo-02",
            sessionID: sessRelay.id,
            turnID: "turn-07",
            toolCallID: "tc-edit-07",
            kind: .fileEdit,
            cwd: "/Users/builder/skein",
            filePath: "internal/relay/frame.go",
            patch: """
            @@ -42,6 +42,10 @@ func SealEnvelope(key [32]byte, seq uint64, plain []byte) (RelayEnvelope, error) {
            +    if seq == 0 {
            +        return RelayEnvelope{}, ErrZeroReplaySeq
            +    }
                 nonce := deriveNonce(seq)
                 ciphertext := aead.Seal(nil, nonce[:], plain, aad)
            """,
            reasonCode: "WRITE_PROTECTED_PACKAGE",
            options: [.approveOnce, .approveSession, .deny],
            createdAt: now.addingTimeInterval(-60)
        )

        let apprEdge = ApprovalRequest(
            approvalID: "appr-demo-03",
            sessionID: sessEdge.id,
            turnID: "turn-12",
            toolCallID: "tc-build-12",
            kind: .command,
            command: "GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build ./cmd/skeind",
            cwd: "/var/builds/arm64",
            reasonCode: "CGO_RELEASE_BUILD",
            options: [.approveOnce, .deny],
            createdAt: now.addingTimeInterval(-30)
        )

        let tlPinning = SessionTimeline(
            sessionID: sessPinning.id,
            messages: [
                TimelineMessage(
                    id: "turn-01-101",
                    seq: 101,
                    turnID: "turn-01",
                    role: .user,
                    content: "Add Ed25519 SHA-256 fingerprint pinning and fail closed without Relay fallback on mismatch.",
                    attachments: [
                        ContextAttachment(kind: "file", path: "internal/transport/tls.go", startLine: 42, endLine: 68),
                        ContextAttachment(kind: "file", path: "internal/transport/ssh.go")
                    ],
                    timestamp: now.addingTimeInterval(-220)
                ),
                TimelineMessage(
                    id: "msg-102",
                    seq: 103,
                    turnID: "turn-01",
                    role: .assistant,
                    content: """
                    Updated `VerifyConnection` to enforce constant-time SHA-256 SPKI/leaf fingerprint comparison before WebSocket upgrade.

                    Key security invariants enforced:
                    - Rejects mismatched TLS fingerprints with `ERR_CERT_FINGERPRINT_MISMATCH` and structured `{host, expected, actual}` args.
                    - Blocks automatic E2EE Relay fallback whenever peer verification fails.

                    ```go
                    func verifyPinnedCert(expected string, rawCerts [][]byte) error {
                        sum := sha256.Sum256(rawCerts[0])
                        actual := "sha256:" + hex.EncodeToString(sum[:])
                        if subtle.ConstantTimeCompare([]byte(actual), []byte(expected)) != 1 {
                            return protocol.NewRPCError(protocol.CodeFingerprintInvalid, protocol.ErrCertFingerprintMismatch, "mismatch", nil)
                        }
                        return nil
                    }
                    ```
                    """,
                    streaming: false,
                    timestamp: now.addingTimeInterval(-110)
                )
            ],
            thoughts: [
                ThoughtBlock(
                    thoughtID: "th-01",
                    seq: 102,
                    turnID: "turn-01",
                    content: "Inspecting TLS handshake VerifyConnection hook and ensuring DialWithSecurityGate treats fingerprint mismatch as a non-fallback terminal security failure.",
                    durationMs: 1400,
                    completed: true,
                    timestamp: now.addingTimeInterval(-190)
                )
            ],
            workLog: [
                WorkLogEntry(
                    entryID: "wl-01",
                    kind: "edit",
                    title: "Edited ssh.go & tls.go",
                    summary: "Added constant-time SHA-256 pin verification and SSH keepalive loop",
                    filePaths: ["internal/transport/tls.go", "internal/transport/ssh.go"],
                    additions: 138,
                    deletions: 7,
                    status: "done"
                )
            ],
            toolCalls: [
                ToolCallState(
                    toolCallID: "tc-edit-01",
                    seq: 102,
                    turnID: "turn-01",
                    name: "edit_file",
                    kind: "edit",
                    output: "Applied 2 hunks cleanly.",
                    locations: [
                        FileLocation(path: "internal/transport/tls.go", startLine: 42, endLine: 68),
                        FileLocation(path: "internal/transport/ssh.go", startLine: 19, endLine: 34)
                    ],
                    additions: 138,
                    deletions: 7,
                    status: "done",
                    timestamp: now.addingTimeInterval(-150)
                ),
                ToolCallState(
                    toolCallID: "tc-test-01",
                    seq: 104,
                    turnID: "turn-01",
                    name: "run_command",
                    kind: "execute",
                    locations: [FileLocation(path: "internal/transport/tls_test.go", startLine: 12)],
                    status: "pending",
                    timestamp: now.addingTimeInterval(-95)
                )
            ],
            optimistic: [
                OptimisticMessage(
                    clientMsgID: "cmsg-demo-failed",
                    sessionID: sessPinning.id,
                    kind: OptimisticMessage.kindTurnStart,
                    text: "Also add a unit test confirming Relay X25519 mismatch never downgrades.",
                    createdAt: now.addingTimeInterval(-20),
                    deliveryFailed: true
                )
            ]
        )

        let tlRelay = SessionTimeline(
            sessionID: sessRelay.id,
            messages: [
                TimelineMessage(
                    id: "turn-07-80",
                    seq: 80,
                    turnID: "turn-07",
                    role: .user,
                    content: "Harden E2EE relay anti-replay monotonic sequence enforcement.",
                    timestamp: now.addingTimeInterval(-180)
                ),
                TimelineMessage(
                    id: "msg-88",
                    seq: 88,
                    turnID: "turn-07",
                    role: .assistant,
                    content: "Adding non-zero sequence guard in `SealEnvelope` and sliding-window verification on decrypt...",
                    streaming: true,
                    timestamp: now.addingTimeInterval(-35)
                )
            ],
            thoughts: [
                ThoughtBlock(
                    thoughtID: "th-07",
                    seq: 82,
                    turnID: "turn-07",
                    content: "Verifying X25519 ephemeral key exchange binds route_id and seq into AEAD associated data.",
                    durationMs: 920,
                    completed: false,
                    timestamp: now.addingTimeInterval(-90)
                )
            ],
            workLog: [
                WorkLogEntry(
                    entryID: "wl-07",
                    kind: "read",
                    title: "Inspected relay frame cipher",
                    filePaths: ["internal/relay/frame.go"],
                    status: "done"
                )
            ],
            toolCalls: [
                ToolCallState(
                    toolCallID: "tc-edit-07",
                    seq: 87,
                    turnID: "turn-07",
                    name: "apply_patch",
                    kind: "edit",
                    locations: [FileLocation(path: "internal/relay/frame.go", startLine: 42)],
                    additions: 4,
                    deletions: 0,
                    status: "running",
                    timestamp: now.addingTimeInterval(-45)
                )
            ]
        )

        let tlOpenCode = SessionTimeline(
            sessionID: sessOpenCode.id,
            messages: [
                TimelineMessage(
                    id: "turn-03-50",
                    seq: 50,
                    turnID: "turn-03",
                    role: .user,
                    content: "Audit Capabilities struct propagation across harnesses.",
                    timestamp: now.addingTimeInterval(-150)
                ),
                TimelineMessage(
                    id: "msg-54",
                    seq: 54,
                    turnID: "turn-03",
                    role: .assistant,
                    content: "Scanning `OpenCode` capability flags (`can_steer: false`, `supports_cancel: true`)...",
                    streaming: true,
                    timestamp: now.addingTimeInterval(-40)
                )
            ],
            toolCalls: [
                ToolCallState(
                    toolCallID: "tc-search-51",
                    seq: 52,
                    turnID: "turn-03",
                    name: "search_code",
                    kind: "search",
                    locations: [FileLocation(path: "pkg/protocol/capabilities.go", startLine: 27)],
                    status: "running",
                    timestamp: now.addingTimeInterval(-55)
                )
            ]
        )

        let tlEdge = SessionTimeline(
            sessionID: sessEdge.id,
            messages: [
                TimelineMessage(
                    id: "turn-12-110",
                    seq: 110,
                    turnID: "turn-12",
                    role: .user,
                    content: "Prepare static ARM64 skeind artifact with CGO_ENABLED=0.",
                    timestamp: now.addingTimeInterval(-300)
                )
            ],
            toolCalls: [
                ToolCallState(
                    toolCallID: "tc-build-12",
                    seq: 118,
                    turnID: "turn-12",
                    name: "run_command",
                    kind: "execute",
                    locations: [FileLocation(path: "cmd/skeind/main.go", startLine: 1)],
                    status: "pending",
                    timestamp: now.addingTimeInterval(-30)
                )
            ],
            lastError: SessionErrorPayload(
                error: RPCError(
                    code: -32010,
                    errorCode: .relayUnreachable,
                    message: "transient relay timeout",
                    args: ["relay_url": .string("wss://relay.skein.example.net/v1/route")]
                ),
                recoverable: true
            )
        )

        return StateSnapshot(
            hosts: [hostLab, hostMac, hostEdge],
            projects: [
                Project(id: "proj-skein", hostID: hostLab.host.id, name: "skein", rootPath: "/srv/repos/skein"),
                Project(id: "proj-arm64", hostID: hostEdge.host.id, name: "skein-release", rootPath: "/var/builds/arm64")
            ],
            worktrees: [:],
            sessions: [
                sessPinning.id: sessPinning,
                sessRelay.id: sessRelay,
                sessOpenCode.id: sessOpenCode,
                sessEdge.id: sessEdge
            ],
            timelines: [
                sessPinning.id: tlPinning,
                sessRelay.id: tlRelay,
                sessOpenCode.id: tlOpenCode,
                sessEdge.id: tlEdge
            ],
            diffs: [:],
            plans: [:],
            approvals: [
                sessPinning.id: [apprPinning],
                sessRelay.id: [apprRelay],
                sessEdge.id: [apprEdge]
            ]
        )
    }
}
