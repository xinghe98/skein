import Foundation
#if canImport(SkeinMobile)
import SkeinMobile
#endif

#if canImport(SkeinMobile)
private final class GomobileListenerProxy: NSObject,
    MobileEventListenerProtocol,
    MobilePhaseEventListenerProtocol,
    MobileTokenListenerProtocol,
    MobileSyncProgressListenerProtocol,
    @unchecked Sendable
{
    private let continuation: AsyncStream<SkeinBridgeEvent>.Continuation
    private let decoder = SkeinJSONDecoder.make()

    init(continuation: AsyncStream<SkeinBridgeEvent>.Continuation) {
        self.continuation = continuation
        super.init()
    }

    func onEventJSON(_ hostID: String?, seq: Int64, eventJSON: String?) {
        guard let hostID, !hostID.isEmpty,
              let eventJSON,
              let data = eventJSON.data(using: .utf8),
              let envelope = try? decoder.decode(EventEnvelope.self, from: data) else {
            return
        }
        let safeSeq = seq >= 0 ? UInt64(seq) : envelope.seq
        continuation.yield(.event(hostID: hostID, seq: safeSeq, envelope: envelope))
    }

    func onConnectionState(_ hostID: String?, mode: String?, connected: Bool, errCode: String?) {
        guard let hostID, !hostID.isEmpty else { return }
        let transport = mode.flatMap(TransportMode.init(rawValue:)) ?? .wss
        let code = errCode.flatMap { $0.isEmpty ? nil : SkeinErrorCode(rawValue: $0) }
        continuation.yield(.connectionState(hostID: hostID, mode: transport, connected: connected, errorCode: code))
    }

    func onConnectionPhase(
        _ hostID: String?,
        mode: String?,
        phase: String?,
        connected: Bool,
        errCode: String?,
        errArgsJSON: String?
    ) {
        guard let hostID, !hostID.isEmpty else { return }
        let transport = mode.flatMap(TransportMode.init(rawValue:)) ?? .wss
        let connPhase = phase.flatMap(ConnectionPhase.init(rawValue:)) ?? .disconnected
        let code = errCode.flatMap { $0.isEmpty ? nil : SkeinErrorCode(rawValue: $0) }
        var args: [String: JSONValue] = [:]
        if let errArgsJSON, !errArgsJSON.isEmpty,
           let data = errArgsJSON.data(using: .utf8),
           let decoded = try? decoder.decode([String: JSONValue].self, from: data) {
            args = decoded
        }
        continuation.yield(
            .connectionPhase(
                hostID: hostID,
                mode: transport,
                phase: connPhase,
                connected: connected,
                errorCode: code,
                errorArgs: args
            )
        )
    }

    func onTokenIssued(_ hostID: String?, accessToken: String?) {
        guard let hostID, !hostID.isEmpty,
              let accessToken, !accessToken.isEmpty else {
            return
        }
        continuation.yield(.tokenIssued(hostID: hostID, accessToken: accessToken))
    }

    func onSyncProgress(_ hostID: String?, localSeq: Int64, targetSeq: Int64) {
        guard let hostID, !hostID.isEmpty else { return }
        let local = localSeq >= 0 ? UInt64(localSeq) : 0
        let target = targetSeq >= 0 ? UInt64(targetSeq) : 0
        continuation.yield(.syncProgress(hostID: hostID, localSeq: local, targetSeq: target))
    }
}

private final class UncheckedBridgeBox: @unchecked Sendable {
    let raw: MobileBridge
    init(_ raw: MobileBridge) {
        self.raw = raw
    }
}
#endif

public final class GomobileBridgeAdapter: SkeinBridgeClient, @unchecked Sendable {
    public let events: AsyncStream<SkeinBridgeEvent>
    private let continuation: AsyncStream<SkeinBridgeEvent>.Continuation
    private let decoder = SkeinJSONDecoder.make()
    private let encoder = SkeinJSONEncoder.make()

    #if canImport(SkeinMobile)
    private let bridgeBox: UncheckedBridgeBox?
    private let listenerProxy: GomobileListenerProxy?
    #endif

    public init() {
        var capturedContinuation: AsyncStream<SkeinBridgeEvent>.Continuation!
        self.events = AsyncStream { continuation in
            capturedContinuation = continuation
        }
        self.continuation = capturedContinuation

        #if canImport(SkeinMobile)
        let proxy = GomobileListenerProxy(continuation: capturedContinuation)
        self.listenerProxy = proxy
        if let created = MobileNewBridge(proxy) {
            created.setPhaseListener(proxy)
            created.setTokenListener(proxy)
            created.setSyncProgressListener(proxy)
            self.bridgeBox = UncheckedBridgeBox(created)
        } else {
            self.bridgeBox = nil
        }
        #endif
    }

    public var schemaVersion: String {
        get async {
            #if canImport(SkeinMobile)
            return bridgeBox?.raw.schemaVersion() ?? SkeinProtocolConstants.schemaVersion
            #else
            return SkeinProtocolConstants.schemaVersion
            #endif
        }
    }

    public func setLocale(_ localeTag: String) async {
        #if canImport(SkeinMobile)
        bridgeBox?.raw.setLocale(localeTag)
        #endif
    }

    public func registerPairingJSON(_ pairingBundleJSON: String) async throws -> HostInfo {
        #if canImport(SkeinMobile)
        let raw = try await runBridge { bridge in
            try bridge.registerPairingJSON(pairingBundleJSON)
        }
        return try decodeJSON(HostInfo.self, from: raw)
        #else
        throw SkeinBridgeError.xcframeworkNotLinked
        #endif
    }

    public func addHost(_ host: HostInfo, token: String) async throws {
        #if canImport(SkeinMobile)
        let data = try encoder.encode(host)
        guard let hostJSON = String(data: data, encoding: .utf8) else {
            throw SkeinBridgeError.invalidPayload("HostInfo UTF-8 encoding failed")
        }
        try await runBridge { bridge in
            try bridge.addLocalOrSSHHostJSON(hostJSON, token: token)
        }
        #else
        throw SkeinBridgeError.xcframeworkNotLinked
        #endif
    }

    public func connectHost(_ hostID: String) async throws {
        #if canImport(SkeinMobile)
        try await runBridge { bridge in
            try bridge.connectHost(hostID)
        }
        #else
        throw SkeinBridgeError.xcframeworkNotLinked
        #endif
    }

    public func disconnectHost(_ hostID: String) async throws {
        #if canImport(SkeinMobile)
        try await runBridge { bridge in
            try bridge.disconnectHost(hostID)
        }
        #else
        throw SkeinBridgeError.xcframeworkNotLinked
        #endif
    }

    public func removeHost(_ hostID: String) async throws {
        try await disconnectHost(hostID)
    }

    public func listHosts() async throws -> [HostInfo] {
        #if canImport(SkeinMobile)
        let raw = try await runBridge { bridge in
            try bridge.listHostsJSON()
        }
        return try decodeJSON([HostInfo].self, from: raw)
        #else
        throw SkeinBridgeError.xcframeworkNotLinked
        #endif
    }

    public func listSessions(hostID: String, projectID: String) async throws -> [Session] {
        #if canImport(SkeinMobile)
        let raw = try await runBridge { bridge in
            try bridge.listSessionsJSON(hostID, projectID: projectID)
        }
        return try decodeJSON([Session].self, from: raw)
        #else
        throw SkeinBridgeError.xcframeworkNotLinked
        #endif
    }

    public func getSessionDigest(hostID: String, sessionID: String) async throws -> SessionDigest {
        #if canImport(SkeinMobile)
        let raw = try await runBridge { bridge in
            try bridge.getSessionDigestJSON(hostID, sessionID: sessionID)
        }
        return try decodeJSON(SessionDigest.self, from: raw)
        #else
        throw SkeinBridgeError.xcframeworkNotLinked
        #endif
    }

    public func snapshot() async throws -> StateSnapshot {
        #if canImport(SkeinMobile)
        let raw = try await runBridge { bridge in
            try bridge.snapshotJSON()
        }
        return try decodeJSON(StateSnapshot.self, from: raw)
        #else
        throw SkeinBridgeError.xcframeworkNotLinked
        #endif
    }

    public func allApprovals() async throws -> [ApprovalRequest] {
        #if canImport(SkeinMobile)
        let raw = try await runBridge { bridge in
            try bridge.allApprovalsJSON()
        }
        return try decodeJSON([ApprovalRequest].self, from: raw)
        #else
        throw SkeinBridgeError.xcframeworkNotLinked
        #endif
    }

    public func isSyncing(hostID: String) async -> Bool {
        #if canImport(SkeinMobile)
        guard let box = bridgeBox else { return false }
        return box.raw.isSyncing(hostID)
        #else
        return false
        #endif
    }

    public func startTurn(hostID: String, sessionID: String, prompt: String, clientMsgID: String) async throws -> String {
        #if canImport(SkeinMobile)
        let resolvedID = clientMsgID.isEmpty ? "cmsg-\(UUID().uuidString.lowercased())" : clientMsgID
        try await runBridge { bridge in
            try bridge.startTurn(hostID, sessionID: sessionID, prompt: prompt, clientMsgID: resolvedID)
        }
        return resolvedID
        #else
        throw SkeinBridgeError.xcframeworkNotLinked
        #endif
    }

    public func steerTurn(
        hostID: String,
        sessionID: String,
        turnID: String,
        instruction: String,
        clientMsgID: String
    ) async throws -> String {
        #if canImport(SkeinMobile)
        let resolvedID = clientMsgID.isEmpty ? "cmsg-\(UUID().uuidString.lowercased())" : clientMsgID
        try await runBridge { bridge in
            try bridge.steerTurn(
                hostID,
                sessionID: sessionID,
                turnID: turnID,
                instruction: instruction,
                clientMsgID: resolvedID
            )
        }
        return resolvedID
        #else
        throw SkeinBridgeError.xcframeworkNotLinked
        #endif
    }

    public func retryOptimistic(clientMsgID: String) async throws {
        #if canImport(SkeinMobile)
        try await runBridge { bridge in
            try bridge.retryOptimistic(clientMsgID)
        }
        #else
        throw SkeinBridgeError.xcframeworkNotLinked
        #endif
    }

    public func dismissOptimistic(clientMsgID: String) async -> Bool {
        #if canImport(SkeinMobile)
        guard let box = bridgeBox else { return false }
        return box.raw.dismissOptimistic(clientMsgID)
        #else
        return false
        #endif
    }

    public func cancelTurn(hostID: String, sessionID: String, turnID: String) async throws {
        #if canImport(SkeinMobile)
        try await runBridge { bridge in
            try bridge.cancelTurn(hostID, sessionID: sessionID, turnID: turnID)
        }
        #else
        throw SkeinBridgeError.xcframeworkNotLinked
        #endif
    }

    public func respondApproval(
        hostID: String,
        sessionID: String,
        approvalID: String,
        decision: ApprovalDecision,
        note: String
    ) async throws {
        #if canImport(SkeinMobile)
        try await runBridge { bridge in
            try bridge.respondApproval(
                hostID,
                sessionID: sessionID,
                approvalID: approvalID,
                decision: decision.rawValue,
                note: note
            )
        }
        #else
        throw SkeinBridgeError.xcframeworkNotLinked
        #endif
    }

    public func close() async {
        #if canImport(SkeinMobile)
        if let box = bridgeBox {
            try? box.raw.close()
        }
        #endif
        continuation.finish()
    }

    #if canImport(SkeinMobile)
    private func decodeJSON<T: Decodable>(_ type: T.Type, from raw: String) throws -> T {
        guard let data = raw.data(using: .utf8) else {
            throw SkeinBridgeError.invalidPayload("Non-UTF8 JSON returned from mobile bridge")
        }
        do {
            return try decoder.decode(type, from: data)
        } catch {
            throw SkeinBridgeError.invalidPayload(error.localizedDescription)
        }
    }

    private func runBridge<T: Sendable>(_ work: @escaping @Sendable (MobileBridge) throws -> T) async throws -> T {
        guard let box = bridgeBox else {
            throw SkeinBridgeError.bridgeInitializationFailed
        }
        return try await Task.detached(priority: .userInitiated) {
            do {
                return try work(box.raw)
            } catch {
                throw Self.normalizeBridgeError(error)
            }
        }.value
    }

    private static func normalizeBridgeError(_ error: Error) -> Error {
        let message = error.localizedDescription
        if let parsed = parseBracketedRPCError(from: message) {
            return SkeinBridgeError.rpc(parsed)
        }
        return SkeinBridgeError.transportFailure(message)
    }
    #endif

    static func parseBracketedRPCError(from message: String) -> RPCError? {
        guard message.hasPrefix("["),
              let closeIdx = message.firstIndex(of: "]") else {
            return nil
        }
        let header = String(message[message.index(after: message.startIndex)..<closeIdx])
        let body = String(message[message.index(after: closeIdx)...]).trimmingCharacters(in: .whitespaces)
        let parts = header.split(separator: ":", maxSplits: 1).map(String.init)
        guard parts.count == 2,
              parts[0].hasPrefix("ERR_"),
              let code = Int(parts[1]) else {
            return nil
        }
        return RPCError(
            code: code,
            errorCode: SkeinErrorCode(rawValue: parts[0]),
            message: body
        )
    }
}
