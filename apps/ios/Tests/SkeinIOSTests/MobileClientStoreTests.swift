import XCTest
@testable import SkeinIOS

private actor MockSkeinBridgeClient: SkeinBridgeClient {
    nonisolated let events: AsyncStream<SkeinBridgeEvent>
    private let continuation: AsyncStream<SkeinBridgeEvent>.Continuation

    var snapshotResult: StateSnapshot = .empty
    var registerHostResult: HostInfo?
    var connectError: Error?
    var startTurnError: Error?
    var steerTurnError: Error?
    var retryOptimisticError: Error?
    var cancelTurnError: Error?
    var respondApprovalError: Error?

    private(set) var startTurnCalls: [(hostID: String, sessionID: String, prompt: String, clientMsgID: String)] = []
    private(set) var steerTurnCalls: [(hostID: String, sessionID: String, turnID: String, instruction: String, clientMsgID: String)] = []
    private(set) var retryCalls: [String] = []
    private(set) var dismissCalls: [String] = []
    private(set) var cancelCalls: [(hostID: String, sessionID: String, turnID: String)] = []
    private(set) var respondApprovalCalls: [(hostID: String, sessionID: String, approvalID: String, decision: ApprovalDecision)] = []
    private(set) var disconnectCalls: [String] = []

    init() {
        var captured: AsyncStream<SkeinBridgeEvent>.Continuation!
        self.events = AsyncStream { continuation in
            captured = continuation
        }
        self.continuation = captured
    }

    var schemaVersion: String {
        SkeinProtocolConstants.schemaVersion
    }

    func setSnapshot(_ snap: StateSnapshot) {
        self.snapshotResult = snap
    }

    func setConnectError(_ err: Error?) {
        self.connectError = err
    }

    func setStartTurnError(_ err: Error?) {
        self.startTurnError = err
    }

    func setRetryError(_ err: Error?) {
        self.retryOptimisticError = err
    }

    func emit(_ event: SkeinBridgeEvent) {
        continuation.yield(event)
    }

    func setLocale(_ localeTag: String) async {}

    func registerPairingJSON(_ pairingBundleJSON: String) async throws -> HostInfo {
        if let registerHostResult {
            return registerHostResult
        }
        let bundle = try SkeinJSONDecoder.make().decode(PairingBundle.self, from: Data(pairingBundleJSON.utf8))
        let host = HostInfo(
            id: "host-\(bundle.hostName)",
            name: bundle.hostName,
            mode: .wss,
            address: bundle.wssURL ?? "",
            relayURL: bundle.relay?.relayURL,
            relayRouteID: bundle.relay?.routeID,
            certFingerprintSHA256: bundle.certFingerprintSHA256,
            hostPublicKeyX25519: bundle.relay?.hostPublicKeyX25519,
            connected: false,
            zeroTelemetry: true
        )
        snapshotResult.hosts.append(HostState(host: host, activeMode: host.mode, phase: .disconnected))
        return host
    }

    func addHost(_ host: HostInfo, token: String) async throws {}

    func connectHost(_ hostID: String) async throws {
        if let connectError {
            throw connectError
        }
        if let idx = snapshotResult.hosts.firstIndex(where: { $0.host.id == hostID }) {
            snapshotResult.hosts[idx].phase = .live
            snapshotResult.hosts[idx].host.connected = true
            let mode = snapshotResult.hosts[idx].activeMode
            continuation.yield(.tokenIssued(hostID: hostID, accessToken: "tok-persisted-\(hostID)"))
            continuation.yield(.connectionPhase(hostID: hostID, mode: mode, phase: .live, connected: true, errorCode: nil, errorArgs: [:]))
        }
    }

    func disconnectHost(_ hostID: String) async throws {
        disconnectCalls.append(hostID)
        if let idx = snapshotResult.hosts.firstIndex(where: { $0.host.id == hostID }) {
            snapshotResult.hosts[idx].phase = .disconnected
            snapshotResult.hosts[idx].host.connected = false
        }
    }

    func removeHost(_ hostID: String) async throws {
        snapshotResult.hosts.removeAll { $0.host.id == hostID }
    }

    func listHosts() async throws -> [HostInfo] {
        snapshotResult.hosts.map(\.host)
    }

    func listSessions(hostID: String, projectID: String) async throws -> [Session] {
        Array(snapshotResult.sessions.values)
    }

    func getSessionDigest(hostID: String, sessionID: String) async throws -> SessionDigest {
        guard let digest = snapshotResult.derivedDigests().first(where: { $0.sessionID == sessionID }) else {
            throw SkeinBridgeError.invalidPayload("missing digest")
        }
        return digest
    }

    func snapshot() async throws -> StateSnapshot {
        snapshotResult
    }

    func allApprovals() async throws -> [ApprovalRequest] {
        snapshotResult.allApprovals
    }

    func isSyncing(hostID: String) async -> Bool {
        snapshotResult.hostState(for: hostID)?.phase == .syncingSeq
    }

    func startTurn(hostID: String, sessionID: String, prompt: String, clientMsgID: String) async throws -> String {
        startTurnCalls.append((hostID, sessionID, prompt, clientMsgID))
        if let startTurnError {
            throw startTurnError
        }
        var tl = snapshotResult.timelines[sessionID] ?? SessionTimeline(sessionID: sessionID)
        tl.messages.append(
            TimelineMessage(
                id: "m-\(clientMsgID)",
                seq: 10,
                turnID: "t-1",
                role: .user,
                content: prompt,
                clientMsgID: clientMsgID
            )
        )
        snapshotResult.timelines[sessionID] = tl
        return clientMsgID
    }

    func steerTurn(hostID: String, sessionID: String, turnID: String, instruction: String, clientMsgID: String) async throws -> String {
        steerTurnCalls.append((hostID, sessionID, turnID, instruction, clientMsgID))
        if let steerTurnError {
            throw steerTurnError
        }
        return clientMsgID
    }

    func retryOptimistic(clientMsgID: String) async throws {
        retryCalls.append(clientMsgID)
        if let retryOptimisticError {
            throw retryOptimisticError
        }
    }

    func dismissOptimistic(clientMsgID: String) async -> Bool {
        dismissCalls.append(clientMsgID)
        return true
    }

    func cancelTurn(hostID: String, sessionID: String, turnID: String) async throws {
        cancelCalls.append((hostID, sessionID, turnID))
        if let cancelTurnError {
            throw cancelTurnError
        }
    }

    func respondApproval(hostID: String, sessionID: String, approvalID: String, decision: ApprovalDecision, note: String) async throws {
        respondApprovalCalls.append((hostID, sessionID, approvalID, decision))
        if let respondApprovalError {
            throw respondApprovalError
        }
        snapshotResult.approvals[sessionID]?.removeAll { $0.approvalID == approvalID }
    }

    func close() async {
        continuation.finish()
    }
}

@MainActor
final class MobileClientStoreTests: XCTestCase {
    private func makeDefaults() -> UserDefaults {
        let suite = "skein.tests.\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: suite)!
        defaults.removePersistentDomain(forName: suite)
        return defaults
    }

    func testPairingSavesTokenInTokenStoreAndRemoveDeletesToken() async throws {
        let mockBridge = MockSkeinBridgeClient()
        let tokenStore = InMemoryTokenStore()
        let store = MobileClientStore(
            bridge: mockBridge,
            tokenStore: tokenStore,
            defaults: makeDefaults(),
            startInDemoMode: false
        )

        let bundle = PairingBundle(
            hostName: "lab-gpu-01",
            wssURL: "wss://100.84.12.9:49280/ws",
            certFingerprintSHA256: "sha256:abc",
            oneTimeCode: "SKN-1234-5678",
            expiresAt: Date().addingTimeInterval(300)
        )
        let bundleData = try SkeinJSONEncoder.make().encode(bundle)
        let bundleJSON = try XCTUnwrap(String(data: bundleData, encoding: .utf8))

        let paired = await store.pairAndConnect(bundleJSON: bundleJSON)
        XCTAssertTrue(paired)

        // Allow event stream task to process .tokenIssued
        try await Task.sleep(for: .milliseconds(50))
        let storedToken = try tokenStore.loadToken(forHostID: "host-lab-gpu-01")
        XCTAssertEqual(storedToken, "tok-persisted-host-lab-gpu-01")

        await store.removeHost("host-lab-gpu-01")
        let deletedToken = try tokenStore.loadToken(forHostID: "host-lab-gpu-01")
        XCTAssertNil(deletedToken)
    }

    func testSyncingSeqLocksApprovalsUntilLive() async throws {
        let mockBridge = MockSkeinBridgeClient()
        let host = HostInfo(id: "host-sync", name: "sync-box", mode: .relay, address: "wss://relay/v1/route", connected: false)
        let session = Session(id: "sess-sync", hostID: host.id, title: "Sync Session", status: .waitingApproval, capabilities: .allEnabled)
        let approval = ApprovalRequest(approvalID: "appr-lock", sessionID: session.id, kind: .command, command: "rm -rf /tmp/test")

        await mockBridge.setSnapshot(
            StateSnapshot(
                hosts: [HostState(host: host, activeMode: .relay, phase: .syncingSeq, syncLocalSeq: 10, syncTargetSeq: 20)],
                sessions: [session.id: session],
                approvals: [session.id: [approval]]
            )
        )

        let store = MobileClientStore(
            bridge: mockBridge,
            tokenStore: InMemoryTokenStore(),
            defaults: makeDefaults(),
            startInDemoMode: false
        )
        await store.refreshSnapshot()

        XCTAssertTrue(store.isSessionSyncing(session.id))
        XCTAssertFalse(store.canDecideApproval(approval))

        await store.respondApproval(approval, decision: .approveOnce)
        let callsWhileSyncing = await mockBridge.respondApprovalCalls
        XCTAssertTrue(callsWhileSyncing.isEmpty, "Approvals must not be dispatched while host is syncing_seq")
        XCTAssertNotNil(store.bannerErrorMessage)

        // Transition host to live and retry approval
        await mockBridge.emit(.connectionPhase(hostID: host.id, mode: .relay, phase: .live, connected: true, errorCode: nil, errorArgs: [:]))
        try await Task.sleep(for: .milliseconds(50))

        XCTAssertFalse(store.isSessionSyncing(session.id))
        XCTAssertTrue(store.canDecideApproval(approval))

        await store.respondApproval(approval, decision: .approveOnce)
        let callsAfterLive = await mockBridge.respondApprovalCalls
        XCTAssertEqual(callsAfterLive.count, 1)
        XCTAssertEqual(callsAfterLive.first?.approvalID, "appr-lock")
    }

    func testSecurityMismatchPresentsBlockingAlertForCertAndRelay() async throws {
        let mockBridge = MockSkeinBridgeClient()
        let host = HostInfo(id: "host-sec", name: "sec-box", mode: .wss, address: "wss://100.84.1.2:49280/ws")
        await mockBridge.setSnapshot(
            StateSnapshot(hosts: [HostState(host: host, activeMode: .wss, phase: .disconnected)])
        )

        let store = MobileClientStore(
            bridge: mockBridge,
            tokenStore: InMemoryTokenStore(),
            defaults: makeDefaults(),
            startInDemoMode: false
        )
        await store.refreshSnapshot()

        // 1. TLS cert fingerprint mismatch
        await mockBridge.emit(
            .connectionPhase(
                hostID: host.id,
                mode: .wss,
                phase: .disconnected,
                connected: false,
                errorCode: .certFingerprintMismatch,
                errorArgs: [
                    "host": .string("sec-box"),
                    "expected": .string("sha256:expected123"),
                    "actual": .string("sha256:actual999")
                ]
            )
        )
        try await Task.sleep(for: .milliseconds(50))

        XCTAssertEqual(store.activeSecurityAlert?.errorCode, .certFingerprintMismatch)
        XCTAssertEqual(store.activeSecurityAlert?.expectedFingerprint, "sha256:expected123")
        XCTAssertEqual(store.activeSecurityAlert?.actualFingerprint, "sha256:actual999")

        await store.disconnectAndDismissSecurityAlert()
        XCTAssertNil(store.activeSecurityAlert)
        let disconnects = await mockBridge.disconnectCalls
        XCTAssertEqual(disconnects, [host.id])

        // 2. Relay E2EE auth failure
        await mockBridge.emit(
            .connectionPhase(
                hostID: host.id,
                mode: .relay,
                phase: .disconnected,
                connected: false,
                errorCode: .relayE2EEAuthFailed,
                errorArgs: [
                    "host": .string("sec-box"),
                    "expected": .string("x25519:expectedKey"),
                    "actual": .string("x25519:tamperedKey")
                ]
            )
        )
        try await Task.sleep(for: .milliseconds(50))

        XCTAssertEqual(store.activeSecurityAlert?.errorCode, .relayE2EEAuthFailed)
        XCTAssertEqual(store.activeSecurityAlert?.expectedFingerprint, "x25519:expectedKey")
        XCTAssertEqual(store.activeSecurityAlert?.actualFingerprint, "x25519:tamperedKey")
    }

    func testOptimisticRetryAndDismissLifecycle() async throws {
        let mockBridge = MockSkeinBridgeClient()
        let host = HostInfo(id: "host-opt", name: "opt-box", mode: .wss, address: "wss://opt/ws", connected: true)
        let session = Session(id: "sess-opt", hostID: host.id, title: "Optimistic", status: .idle, capabilities: .allEnabled)

        await mockBridge.setSnapshot(
            StateSnapshot(
                hosts: [HostState(host: host, activeMode: .wss, phase: .live)],
                sessions: [session.id: session]
            )
        )
        await mockBridge.setStartTurnError(SkeinBridgeError.transportFailure("offline"))

        let store = MobileClientStore(
            bridge: mockBridge,
            tokenStore: InMemoryTokenStore(),
            defaults: makeDefaults(),
            startInDemoMode: false
        )
        await store.refreshSnapshot()

        await store.sendComposerText("Check TLS pinning", in: session.id)
        let failedList = store.snapshot.timelines[session.id]?.optimistic ?? []
        XCTAssertEqual(failedList.count, 1)
        XCTAssertTrue(failedList[0].deliveryFailed)
        let msgID = failedList[0].clientMsgID

        // Retry still failing keeps deliveryFailed = true
        await mockBridge.setRetryError(SkeinBridgeError.transportFailure("still offline"))
        await store.retryOptimistic(clientMsgID: msgID, in: session.id)
        let afterFailedRetry = store.snapshot.timelines[session.id]?.optimistic ?? []
        XCTAssertEqual(afterFailedRetry.first?.deliveryFailed, true)

        // Dismiss removes optimistic bubble cleanly
        await store.dismissOptimistic(clientMsgID: msgID, in: session.id)
        XCTAssertTrue((store.snapshot.timelines[session.id]?.optimistic ?? []).isEmpty)
        let dismissCalls = await mockBridge.dismissCalls
        XCTAssertEqual(dismissCalls, [msgID])
    }

    func testCapabilityGatedSteerAndCancel() async throws {
        let mockBridge = MockSkeinBridgeClient()
        let host = HostInfo(id: "host-cap", name: "cap-box", mode: .wss, address: "wss://cap/ws", connected: true)

        let unsupportedSession = Session(
            id: "sess-no-cap",
            hostID: host.id,
            title: "OpenCode Running",
            harness: .opencode,
            status: .running,
            capabilities: Capabilities(canSteer: false, supportsCancel: false)
        )
        let supportedSession = Session(
            id: "sess-with-cap",
            hostID: host.id,
            title: "Codex Running",
            harness: .codex,
            status: .running,
            capabilities: Capabilities(canSteer: true, supportsCancel: true)
        )

        await mockBridge.setSnapshot(
            StateSnapshot(
                hosts: [HostState(host: host, activeMode: .wss, phase: .live)],
                sessions: [
                    unsupportedSession.id: unsupportedSession,
                    supportedSession.id: supportedSession
                ]
            )
        )

        let store = MobileClientStore(
            bridge: mockBridge,
            tokenStore: InMemoryTokenStore(),
            defaults: makeDefaults(),
            startInDemoMode: false
        )
        await store.refreshSnapshot()

        // Unsupported steer & cancel
        XCTAssertEqual(store.composerActionMode(for: unsupportedSession), .steerUnsupported)
        XCTAssertFalse(store.canCancelTurn(for: unsupportedSession))

        await store.sendComposerText("Try steering anyway", in: unsupportedSession.id)
        await store.cancelActiveTurn(in: unsupportedSession.id)

        var steerCalls = await mockBridge.steerTurnCalls
        var cancelCalls = await mockBridge.cancelCalls
        XCTAssertTrue(steerCalls.isEmpty)
        XCTAssertTrue(cancelCalls.isEmpty)
        XCTAssertNotNil(store.bannerErrorMessage)

        // Supported steer & cancel
        XCTAssertEqual(store.composerActionMode(for: supportedSession), .steerEnabled)
        XCTAssertTrue(store.canCancelTurn(for: supportedSession))

        await store.sendComposerText("Focus on tls.go", in: supportedSession.id)
        await store.cancelActiveTurn(in: supportedSession.id)

        steerCalls = await mockBridge.steerTurnCalls
        cancelCalls = await mockBridge.cancelCalls
        XCTAssertEqual(steerCalls.count, 1)
        XCTAssertEqual(steerCalls.first?.instruction, "Focus on tls.go")
        XCTAssertEqual(cancelCalls.count, 1)
        XCTAssertEqual(cancelCalls.first?.sessionID, supportedSession.id)
    }

    func testDemoBridgeProjectWorktreeSessionHandoffAndMemoryFlow() async throws {
        let store = MobileClientStore(
            bridge: DemoPreviewBridgeAdapter(),
            tokenStore: InMemoryTokenStore(),
            defaults: makeDefaults(),
            startInDemoMode: true
        )
        let hostID = "host-lab-gpu-01"

        let openedProject = await store.openProject(hostID: hostID, rootPath: "/srv/repos/mobile-sync")
        let project = try XCTUnwrap(openedProject)
        XCTAssertEqual(project.name, "mobile-sync")
        XCTAssertEqual(project.rootPath, "/srv/repos/mobile-sync")

        let createdWT = await store.createWorktree(hostID: hostID, projectID: project.id, branch: "", baseBranch: "main")
        let wt = try XCTUnwrap(createdWT)
        XCTAssertTrue(wt.branch.hasPrefix("skein/"))
        let listedWTs = await store.listWorktrees(hostID: hostID, projectID: project.id)
        XCTAssertTrue(listedWTs.contains(where: { $0.id == wt.id }))

        let diffResult = await store.diffWorktree(hostID: hostID, worktreeID: wt.id)
        let diff = try XCTUnwrap(diffResult)
        XCTAssertEqual(diff.worktreeID, wt.id)

        let mergeResult = await store.mergeWorktreeJSON(
            hostID: hostID,
            projectID: project.id,
            worktreeID: wt.id,
            sourceBranch: wt.branch,
            targetBranch: "main",
            strategy: "squash",
            commitMessage: "feat: ios bridge merge"
        )
        let mergeJSON = try XCTUnwrap(mergeResult)
        let mergeObj = try SkeinJSONDecoder.make().decode([String: JSONValue].self, from: Data(mergeJSON.utf8))
        XCTAssertEqual(mergeObj["merged"], .bool(true))
        XCTAssertEqual(mergeObj["strategy"], .string("squash"))

        let createdParent = await store.createSession(
            hostID: hostID,
            projectID: project.id,
            title: "iOS Root Session",
            harness: .agy,
            model: "gemini-2.5-pro",
            accessMode: .autoEdit,
            createWorktree: true
        )
        let parent = try XCTUnwrap(createdParent)
        XCTAssertEqual(parent.harness, .agy)
        XCTAssertFalse(parent.worktreeID.isEmpty)

        let forkedChild = await store.forkSession(
            hostID: hostID,
            sessionID: parent.id,
            title: "Codex Child",
            targetHarness: .codex,
            targetModel: "gpt-5-codex",
            createWorktree: true
        )
        let child = try XCTUnwrap(forkedChild)
        XCTAssertEqual(child.parentSessionID, parent.id)
        XCTAssertEqual(child.harness, .codex)
        XCTAssertEqual(child.model, "gpt-5-codex")
        XCTAssertNotEqual(child.worktreeID, parent.worktreeID)

        let switchedSession = await store.setSessionHarness(
            hostID: hostID,
            sessionID: parent.id,
            harness: .opencode,
            model: "claude-sonnet-4"
        )
        let switched = try XCTUnwrap(switchedSession)
        XCTAssertEqual(switched.harness, .opencode)
        XCTAssertEqual(switched.model, "claude-sonnet-4")

        let movedSession = await store.moveSessionWorktree(
            hostID: hostID,
            sessionID: parent.id,
            branch: "feat/ios-move",
            baseBranch: "main",
            createWorktree: true
        )
        let moved = try XCTUnwrap(movedSession)
        XCTAssertFalse(moved.worktreeID.isEmpty)
        XCTAssertNotEqual(moved.worktreeID, parent.worktreeID)

        let previewHandoff = await store.previewSessionHandoff(hostID: hostID, sessionID: parent.id, targetHarness: .codex)
        let handoff = try XCTUnwrap(previewHandoff)
        XCTAssertEqual(handoff.sourceSessionID, parent.id)
        XCTAssertEqual(handoff.targetHarness, .codex)

        let mergeBackResult = await store.mergeBackSession(
            hostID: hostID,
            childSessionID: child.id,
            note: "Verified on iOS",
            startTurn: true
        )
        let mergeBack = try XCTUnwrap(mergeBackResult)
        XCTAssertEqual(mergeBack.parentSessionID, parent.id)
        XCTAssertEqual(mergeBack.childSessionID, child.id)
        XCTAssertNotNil(mergeBack.turnID)
        XCTAssertFalse(mergeBack.queuedForNextTurn)

        let childrenBeforeArchive = await store.listChildSessions(hostID: hostID, parentSessionID: parent.id, includeArchived: false)
        XCTAssertEqual(childrenBeforeArchive.map(\.id), [child.id])

        let renamedSession = await store.renameSession(hostID: hostID, sessionID: parent.id, title: "Renamed Root")
        let renamed = try XCTUnwrap(renamedSession)
        XCTAssertEqual(renamed.title, "Renamed Root")

        let modelUpdated = await store.setSessionModel(hostID: hostID, sessionID: parent.id, model: "o4-mini")
        let modeUpdated = await store.setSessionAccessMode(hostID: hostID, sessionID: parent.id, mode: .fullAuto)
        XCTAssertTrue(modelUpdated)
        XCTAssertTrue(modeUpdated)
        XCTAssertEqual(store.snapshot.sessions[parent.id]?.model, "o4-mini")
        XCTAssertEqual(store.snapshot.sessions[parent.id]?.accessMode, .fullAuto)

        let archivedOK = await store.archiveSession(hostID: hostID, sessionID: child.id, archived: true)
        XCTAssertTrue(archivedOK)
        let visibleChildren = await store.listChildSessions(hostID: hostID, parentSessionID: parent.id, includeArchived: false)
        XCTAssertTrue(visibleChildren.isEmpty)
        let allChildren = await store.listChildSessions(hostID: hostID, parentSessionID: parent.id, includeArchived: true)
        XCTAssertEqual(allChildren.count, 1)

        let annOK = await store.submitAnnotationsJSON(
            hostID: hostID,
            paramsJSON: #"{"session_id":"\#(parent.id)","prompt":"Check lint","annotations":[]}"#
        )
        XCTAssertTrue(annOK)
        let annBad = await store.submitAnnotationsJSON(hostID: hostID, paramsJSON: "{bad-json")
        XCTAssertFalse(annBad)

        let memOK = await store.upsertMemoryJSON(
            hostID: hostID,
            paramsJSON: #"{"project_id":"\#(project.id)","session_id":"\#(parent.id)","scope":"project","key":"k1","content":"v1","tags":["ios"]}"#
        )
        XCTAssertTrue(memOK)
        let memories = await store.listMemories(hostID: hostID, projectID: project.id, scope: "project")
        XCTAssertEqual(memories.count, 1)
        XCTAssertEqual(memories.first?.key, "k1")

        let removedWT = await store.removeWorktree(hostID: hostID, projectID: project.id, worktreeID: wt.id, force: true)
        XCTAssertTrue(removedWT)
        let remainingWTs = await store.listWorktrees(hostID: hostID, projectID: project.id)
        XCTAssertFalse(remainingWTs.contains(where: { $0.id == wt.id }))
    }

    func testDecodeHandoffMergeBackAndMemoryDTOs() throws {
        let decoder = SkeinJSONDecoder.make()

        let mergeBackRaw = """
        {
          "parent_session_id": "sess-parent",
          "child_session_id": "sess-child",
          "handoff": {
            "source_session_id": "sess-child",
            "source_harness": "codex",
            "target_harness": "agy",
            "mode": "merge_back",
            "from_seq": 10,
            "to_seq": 24,
            "token_cap": 4000,
            "estimated_tokens": 310,
            "included_items": 4,
            "omitted_items": 1,
            "changed_files": null,
            "plan_steps": null,
            "prompt_text": "Summary of child findings",
            "generated_at": "2026-12-04T15:00:00Z"
          },
          "turn_id": "turn-mb-1",
          "queued_for_next_turn": false
        }
        """
        let mergeBack = try decoder.decode(MergeBackSessionResult.self, from: Data(mergeBackRaw.utf8))
        XCTAssertEqual(mergeBack.parentSessionID, "sess-parent")
        XCTAssertEqual(mergeBack.childSessionID, "sess-child")
        XCTAssertEqual(mergeBack.handoff.sourceHarness, .codex)
        XCTAssertEqual(mergeBack.handoff.targetHarness, .agy)
        XCTAssertEqual(mergeBack.handoff.changedFiles, [])
        XCTAssertEqual(mergeBack.handoff.planSteps, [])
        XCTAssertEqual(mergeBack.turnID, "turn-mb-1")
        XCTAssertFalse(mergeBack.queuedForNextTurn)

        let memoryRaw = """
        [
          {
            "id": "mem-1",
            "project_id": "proj-1",
            "session_id": "sess-parent",
            "scope": "project",
            "key": "arch.rule",
            "content": "Keep native bridge thin",
            "tags": ["mobile", "bridge"],
            "updated_at": "2026-12-04T15:00:00Z"
          }
        ]
        """
        let memories = try decoder.decode([MemoryRecord].self, from: Data(memoryRaw.utf8))
        XCTAssertEqual(memories.count, 1)
        XCTAssertEqual(memories[0].id, "mem-1")
        XCTAssertEqual(memories[0].tags, ["mobile", "bridge"])
    }
}
