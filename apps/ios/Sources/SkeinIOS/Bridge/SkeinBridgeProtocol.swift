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

    func close() async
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
