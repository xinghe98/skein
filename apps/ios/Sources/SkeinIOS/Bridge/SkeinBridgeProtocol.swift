import Foundation

public enum SkeinBridgeEvent: Sendable {
    case event(hostID: String, seq: UInt64, envelope: EventEnvelope)
    case connectionState(hostID: String, mode: TransportMode, connected: Bool, errorCode: SkeinErrorCode?)
    case connectionPhase(
        hostID: String,
        mode: TransportMode,
        phase: ConnectionPhase,
        connected: Bool,
        errorCode: SkeinErrorCode?,
        errorArgs: [String: JSONValue]
    )
    case tokenIssued(hostID: String, accessToken: String)
    case syncProgress(hostID: String, localSeq: UInt64, targetSeq: UInt64)
}

public enum SkeinBridgeError: Error, Equatable, Sendable {
    case xcframeworkNotLinked
    case bridgeInitializationFailed
    case invalidPayload(String)
    case rpc(RPCError)
    case transportFailure(String)
}

public protocol SkeinBridgeClient: Sendable {
    var events: AsyncStream<SkeinBridgeEvent> { get }
    var schemaVersion: String { get async }

    func setLocale(_ localeTag: String) async
    func registerPairingJSON(_ pairingBundleJSON: String) async throws -> HostInfo
    func addHost(_ host: HostInfo, token: String) async throws
    func connectHost(_ hostID: String) async throws
    func disconnectHost(_ hostID: String) async throws
    func removeHost(_ hostID: String) async throws

    func listHosts() async throws -> [HostInfo]
    func listSessions(hostID: String, projectID: String) async throws -> [Session]
    func getSessionDigest(hostID: String, sessionID: String) async throws -> SessionDigest
    func snapshot() async throws -> StateSnapshot
    func allApprovals() async throws -> [ApprovalRequest]
    func isSyncing(hostID: String) async -> Bool

    func startTurn(hostID: String, sessionID: String, prompt: String, clientMsgID: String) async throws -> String
    func steerTurn(hostID: String, sessionID: String, turnID: String, instruction: String, clientMsgID: String) async throws -> String
    func retryOptimistic(clientMsgID: String) async throws
    func dismissOptimistic(clientMsgID: String) async -> Bool
    func cancelTurn(hostID: String, sessionID: String, turnID: String) async throws
    func respondApproval(
        hostID: String,
        sessionID: String,
        approvalID: String,
        decision: ApprovalDecision,
        note: String
    ) async throws

    func openProject(hostID: String, rootPath: String) async throws -> Project
    func listWorktrees(hostID: String, projectID: String) async throws -> [WorktreeInfo]
    func createWorktree(hostID: String, projectID: String, branch: String, baseBranch: String) async throws -> WorktreeInfo
    func diffWorktree(hostID: String, worktreeID: String) async throws -> DiffUpdatedPayload
    func mergeWorktreeJSON(
        hostID: String,
        projectID: String,
        worktreeID: String,
        sourceBranch: String,
        targetBranch: String,
        strategy: String,
        commitMessage: String
    ) async throws -> String
    func removeWorktree(hostID: String, projectID: String, worktreeID: String, force: Bool) async throws

    func createSession(
        hostID: String,
        projectID: String,
        worktreeID: String,
        title: String,
        harness: HarnessKind,
        model: String,
        accessMode: AccessMode?,
        createWorktree: Bool
    ) async throws -> Session
    func forkSession(
        hostID: String,
        sessionID: String,
        title: String,
        worktreeID: String,
        targetHarness: HarnessKind?,
        targetModel: String,
        createWorktree: Bool
    ) async throws -> Session
    func setSessionHarness(hostID: String, sessionID: String, harness: HarnessKind, model: String) async throws -> Session
    func moveSessionWorktree(
        hostID: String,
        sessionID: String,
        worktreeID: String,
        branch: String,
        baseBranch: String,
        createWorktree: Bool
    ) async throws -> Session
    func mergeBackSession(hostID: String, childSessionID: String, note: String, startTurn: Bool) async throws -> MergeBackSessionResult
    func previewSessionHandoff(hostID: String, sessionID: String, targetHarness: HarnessKind?) async throws -> ContextHandoffPacket
    func listChildSessions(hostID: String, parentSessionID: String, includeArchived: Bool) async throws -> [Session]
    func renameSession(hostID: String, sessionID: String, title: String) async throws -> Session
    func archiveSession(hostID: String, sessionID: String, archived: Bool) async throws
    func setSessionModel(hostID: String, sessionID: String, model: String) async throws
    func setSessionAccessMode(hostID: String, sessionID: String, mode: AccessMode) async throws

    func submitAnnotationsJSON(hostID: String, paramsJSON: String) async throws
    func listMemories(hostID: String, projectID: String, sessionID: String, scope: String) async throws -> [MemoryRecord]
    func upsertMemoryJSON(hostID: String, paramsJSON: String) async throws

    func close() async
}

public extension SkeinBridgeClient {
    func openProject(hostID: String, rootPath: String) async throws -> Project {
        throw SkeinBridgeError.rpc(RPCError(code: -32601, errorCode: .methodNotFound, message: "openProject is not implemented"))
    }

    func listWorktrees(hostID: String, projectID: String) async throws -> [WorktreeInfo] {
        throw SkeinBridgeError.rpc(RPCError(code: -32601, errorCode: .methodNotFound, message: "listWorktrees is not implemented"))
    }

    func createWorktree(hostID: String, projectID: String, branch: String, baseBranch: String) async throws -> WorktreeInfo {
        throw SkeinBridgeError.rpc(RPCError(code: -32601, errorCode: .methodNotFound, message: "createWorktree is not implemented"))
    }

    func diffWorktree(hostID: String, worktreeID: String) async throws -> DiffUpdatedPayload {
        throw SkeinBridgeError.rpc(RPCError(code: -32601, errorCode: .methodNotFound, message: "diffWorktree is not implemented"))
    }

    func mergeWorktreeJSON(
        hostID: String,
        projectID: String,
        worktreeID: String,
        sourceBranch: String,
        targetBranch: String,
        strategy: String,
        commitMessage: String
    ) async throws -> String {
        throw SkeinBridgeError.rpc(RPCError(code: -32601, errorCode: .methodNotFound, message: "mergeWorktreeJSON is not implemented"))
    }

    func removeWorktree(hostID: String, projectID: String, worktreeID: String, force: Bool) async throws {
        throw SkeinBridgeError.rpc(RPCError(code: -32601, errorCode: .methodNotFound, message: "removeWorktree is not implemented"))
    }

    func createSession(
        hostID: String,
        projectID: String,
        worktreeID: String,
        title: String,
        harness: HarnessKind,
        model: String,
        accessMode: AccessMode?,
        createWorktree: Bool
    ) async throws -> Session {
        throw SkeinBridgeError.rpc(RPCError(code: -32601, errorCode: .methodNotFound, message: "createSession is not implemented"))
    }

    func forkSession(
        hostID: String,
        sessionID: String,
        title: String,
        worktreeID: String,
        targetHarness: HarnessKind?,
        targetModel: String,
        createWorktree: Bool
    ) async throws -> Session {
        throw SkeinBridgeError.rpc(RPCError(code: -32601, errorCode: .methodNotFound, message: "forkSession is not implemented"))
    }

    func setSessionHarness(hostID: String, sessionID: String, harness: HarnessKind, model: String) async throws -> Session {
        throw SkeinBridgeError.rpc(RPCError(code: -32601, errorCode: .methodNotFound, message: "setSessionHarness is not implemented"))
    }

    func moveSessionWorktree(
        hostID: String,
        sessionID: String,
        worktreeID: String,
        branch: String,
        baseBranch: String,
        createWorktree: Bool
    ) async throws -> Session {
        throw SkeinBridgeError.rpc(RPCError(code: -32601, errorCode: .methodNotFound, message: "moveSessionWorktree is not implemented"))
    }

    func mergeBackSession(hostID: String, childSessionID: String, note: String, startTurn: Bool) async throws -> MergeBackSessionResult {
        throw SkeinBridgeError.rpc(RPCError(code: -32601, errorCode: .methodNotFound, message: "mergeBackSession is not implemented"))
    }

    func previewSessionHandoff(hostID: String, sessionID: String, targetHarness: HarnessKind?) async throws -> ContextHandoffPacket {
        throw SkeinBridgeError.rpc(RPCError(code: -32601, errorCode: .methodNotFound, message: "previewSessionHandoff is not implemented"))
    }

    func listChildSessions(hostID: String, parentSessionID: String, includeArchived: Bool) async throws -> [Session] {
        throw SkeinBridgeError.rpc(RPCError(code: -32601, errorCode: .methodNotFound, message: "listChildSessions is not implemented"))
    }

    func renameSession(hostID: String, sessionID: String, title: String) async throws -> Session {
        throw SkeinBridgeError.rpc(RPCError(code: -32601, errorCode: .methodNotFound, message: "renameSession is not implemented"))
    }

    func archiveSession(hostID: String, sessionID: String, archived: Bool) async throws {
        throw SkeinBridgeError.rpc(RPCError(code: -32601, errorCode: .methodNotFound, message: "archiveSession is not implemented"))
    }

    func setSessionModel(hostID: String, sessionID: String, model: String) async throws {
        throw SkeinBridgeError.rpc(RPCError(code: -32601, errorCode: .methodNotFound, message: "setSessionModel is not implemented"))
    }

    func setSessionAccessMode(hostID: String, sessionID: String, mode: AccessMode) async throws {
        throw SkeinBridgeError.rpc(RPCError(code: -32601, errorCode: .methodNotFound, message: "setSessionAccessMode is not implemented"))
    }

    func submitAnnotationsJSON(hostID: String, paramsJSON: String) async throws {
        throw SkeinBridgeError.rpc(RPCError(code: -32601, errorCode: .methodNotFound, message: "submitAnnotationsJSON is not implemented"))
    }

    func listMemories(hostID: String, projectID: String, sessionID: String, scope: String) async throws -> [MemoryRecord] {
        throw SkeinBridgeError.rpc(RPCError(code: -32601, errorCode: .methodNotFound, message: "listMemories is not implemented"))
    }

    func upsertMemoryJSON(hostID: String, paramsJSON: String) async throws {
        throw SkeinBridgeError.rpc(RPCError(code: -32601, errorCode: .methodNotFound, message: "upsertMemoryJSON is not implemented"))
    }
}

public protocol BridgeSimulationCapable: SkeinBridgeClient {
    func simulateSecurityMismatch(errorCode: SkeinErrorCode) async
    func simulateSyncLockout(durationSeconds: TimeInterval) async
    func simulateOptimisticFailure(sessionID: String, text: String) async
    func resetDemoState() async
}

public enum SkeinBridgeRuntime {
    public static var isXCFrameworkLinked: Bool {
        #if canImport(SkeinMobile)
        return true
        #else
        return false
        #endif
    }
}
