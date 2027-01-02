import Foundation
#if canImport(CoreFoundation)
import CoreFoundation
#endif
#if canImport(SkeinShared)
import SkeinShared
#endif
#if canImport(Mobile)
import Mobile
#elseif canImport(SkeinCore)
import SkeinCore
#endif

#if canImport(Mobile) || canImport(SkeinCore)
private struct UncheckedBridgeBox: @unchecked Sendable {
    let bridge: MobileBridge
}
#endif

// MARK: - Bridge Dispatch Errors & Auth Classification

private enum BridgeDispatchError: Error, LocalizedError {
    case invalidArgsJSON
    case missingArg(index: Int)
    case invalidArgType(index: Int, expected: String)

    var errorDescription: String? {
        switch self {
        case .invalidArgsJSON:
            return "ERR_INVALID_PARAMS: argsJson must be a JSON array"
        case .missingArg(let index):
            return "ERR_INVALID_PARAMS: missing argument at index \(index)"
        case .invalidArgType(let index, let expected):
            return "ERR_INVALID_PARAMS: expected \(expected) at index \(index)"
        }
    }
}

private func isTokenExpirationErrorCode(_ errCode: String) -> Bool {
    switch errCode {
    case "ERR_UNAUTHORIZED", "ERR_PAIRING_EXPIRED":
        return true
    default:
        return false
    }
}

// MARK: - 6 Callback Interface Listener Adapters
// Mirrors all 6 Go callback interfaces in protocol/mobile_contract_gen.json:
//   1. EventListener
//   2. PhaseEventListener
//   3. TokenListener
//   4. SyncProgressListener
//   5. SnapshotListener
//   6. PTYListener

/// Adapter for Go `EventListener` (`OnConnectionState`, `OnEventJSON`).
final class SkeinEventListenerAdapter: NSObject, @unchecked Sendable {
    private let sinkProvider: @Sendable () -> IosNativeEventSink?

    init(sinkProvider: @escaping @Sendable () -> IosNativeEventSink?) {
        self.sinkProvider = sinkProvider
        super.init()
    }

    @objc func onEventJSON(_ hostID: String?, seq: Int64, eventJSON: String?) {
        guard let sink = sinkProvider() else { return }
        sink.onEventJSON(
            hostId: hostID ?? "",
            seq: seq,
            eventJson: eventJSON ?? ""
        )
    }

    @objc func onConnectionState(_ hostID: String?, mode: String?, connected: Bool, errCode: String?) {
        guard let sink = sinkProvider() else { return }
        let resolvedHost = hostID ?? ""
        let resolvedCode = errCode ?? ""
        sink.onConnectionState(
            hostId: resolvedHost,
            mode: mode ?? "",
            connected: connected,
            errCode: resolvedCode
        )
        if !resolvedHost.isEmpty, isTokenExpirationErrorCode(resolvedCode) {
            sink.onTokenExpired(hostId: resolvedHost, reason: resolvedCode)
        }
    }
}

/// Adapter for Go `PhaseEventListener` (`OnConnectionPhase`).
final class SkeinPhaseEventListenerAdapter: NSObject, @unchecked Sendable {
    private let sinkProvider: @Sendable () -> IosNativeEventSink?

    init(sinkProvider: @escaping @Sendable () -> IosNativeEventSink?) {
        self.sinkProvider = sinkProvider
        super.init()
    }

    @objc func onConnectionPhase(
        _ hostID: String?,
        mode: String?,
        phase: String?,
        connected: Bool,
        errCode: String?,
        errArgsJSON: String?
    ) {
        guard let sink = sinkProvider() else { return }
        let resolvedHost = hostID ?? ""
        let resolvedMode = mode ?? ""
        let resolvedPhase = phase ?? ""
        let resolvedCode = errCode ?? ""
        let resolvedErrArgs = errArgsJSON ?? ""

        let payloadObject: [String: Any] = [
            "host_id": resolvedHost,
            "mode": resolvedMode,
            "phase": resolvedPhase,
            "connected": connected,
            "err_code": resolvedCode,
            "err_args_json": resolvedErrArgs
        ]
        let payloadJson: String
        if let data = try? JSONSerialization.data(withJSONObject: payloadObject, options: []),
           let serialized = String(data: data, encoding: .utf8) {
            payloadJson = serialized
        } else {
            payloadJson = "{}"
        }

        sink.onPhaseEventJSON(
            hostId: resolvedHost,
            phase: resolvedPhase,
            payloadJson: payloadJson
        )
        if !resolvedHost.isEmpty, isTokenExpirationErrorCode(resolvedCode) {
            sink.onTokenExpired(hostId: resolvedHost, reason: resolvedCode)
        }
    }
}

/// Adapter for Go `TokenListener` (`OnTokenIssued`).
final class SkeinTokenListenerAdapter: NSObject, @unchecked Sendable {
    private let sinkProvider: @Sendable () -> IosNativeEventSink?

    init(sinkProvider: @escaping @Sendable () -> IosNativeEventSink?) {
        self.sinkProvider = sinkProvider
        super.init()
    }

    @objc func onTokenIssued(_ hostID: String?, accessToken: String?) {
        guard let sink = sinkProvider(),
              let host = hostID, !host.isEmpty,
              let token = accessToken, !token.isEmpty else {
            return
        }
        sink.onTokenRotated(hostId: host, newToken: token)
    }
}

/// Adapter for Go `SyncProgressListener` (`OnSyncProgress`).
final class SkeinSyncProgressListenerAdapter: NSObject, @unchecked Sendable {
    private let sinkProvider: @Sendable () -> IosNativeEventSink?

    init(sinkProvider: @escaping @Sendable () -> IosNativeEventSink?) {
        self.sinkProvider = sinkProvider
        super.init()
    }

    @objc func onSyncProgress(_ hostID: String?, localSeq: Int64, targetSeq: Int64) {
        guard let sink = sinkProvider() else { return }
        let done = targetSeq <= 0 || localSeq >= targetSeq
        sink.onSyncProgress(
            hostId: hostID ?? "",
            replayed: localSeq,
            target: targetSeq,
            done: done
        )
    }
}

/// Adapter for Go `SnapshotListener` (`OnSnapshotUpdated`).
final class SkeinSnapshotListenerAdapter: NSObject, @unchecked Sendable {
    private let sinkProvider: @Sendable () -> IosNativeEventSink?

    init(sinkProvider: @escaping @Sendable () -> IosNativeEventSink?) {
        self.sinkProvider = sinkProvider
        super.init()
    }

    @objc func onSnapshotUpdated(_ revision: Int64, immediate: Bool) {
        guard let sink = sinkProvider() else { return }
        sink.onSnapshotJSON(snapshotJson: immediate ? "" : "\u{0002}\(revision)")
    }
}

/// Adapter for Go `PTYListener` (`OnPTYOutput`, `OnPTYClosed`).
final class SkeinPTYListenerAdapter: NSObject, @unchecked Sendable {
    private let sinkProvider: @Sendable () -> IosNativeEventSink?

    init(sinkProvider: @escaping @Sendable () -> IosNativeEventSink?) {
        self.sinkProvider = sinkProvider
        super.init()
    }

    @objc func onPTYOutput(_ ptyID: String?, data: Data?) {
        guard let sink = sinkProvider() else { return }
        let base64 = (data ?? Data()).base64EncodedString()
        sink.onPTYOutput(ptyId: ptyID ?? "", dataBase64: base64)
    }

    @objc func onPTYClosed(_ ptyID: String?, errMsg: String?) {
        guard let sink = sinkProvider() else { return }
        sink.onPTYClosed(ptyId: ptyID ?? "", errMsg: errMsg ?? "")
    }
}

#if canImport(Mobile) || canImport(SkeinCore)
extension SkeinEventListenerAdapter: MobileEventListenerProtocol {}
extension SkeinPhaseEventListenerAdapter: MobilePhaseEventListenerProtocol {}
extension SkeinTokenListenerAdapter: MobileTokenListenerProtocol {}
extension SkeinSyncProgressListenerAdapter: MobileSyncProgressListenerProtocol {}
extension SkeinSnapshotListenerAdapter: MobileSnapshotListenerProtocol {}
extension SkeinPTYListenerAdapter: MobilePTYListenerProtocol {}
#endif

// MARK: - GomobileSwiftBridge (142/142 Bridge Methods + 6/6 Callback Interfaces)

/// Native Swift bridge binding `pkg/mobile` (`SkeinCore.xcframework` / `Mobile`) to KMP's
/// `IosNativeBridgeDelegate` JSON RPC dispatch surface.
public final class GomobileSwiftBridge: NSObject, IosNativeBridgeDelegate, @unchecked Sendable {
    /// Complete registry of all 6 Go callback interfaces from `protocol/mobile_contract_gen.json`.
    public static let supportedCallbackInterfaces: [String] = [
        "EventListener",
        "PTYListener",
        "PhaseEventListener",
        "SnapshotListener",
        "SyncProgressListener",
        "TokenListener"
    ]

    /// Complete registry of all 142 Go `*Bridge` methods from `protocol/mobile_contract_gen.json`.
    public static let supportedBridgeMethods: Set<String> = [
        "AddLocalOrSSHHostJSON",
        "AllApprovalsJSON",
        "AppUpdateDownloadStateJSON",
        "ApplyHunk",
        "ArchiveSession",
        "BrowseProjectDirsJSON",
        "BuildAttentionBucketsJSON",
        "BuildInterleavedTimelineJSON",
        "CancelAppUpdateDownload",
        "CancelHarnessUpgradeJSON",
        "CancelTurn",
        "CheckAppUpdateJSON",
        "CheckHarnessUpdatesJSON",
        "ClassifyApprovalBoundaryJSON",
        "Close",
        "ClosePTY",
        "ComputeLiveActivityStateJSON",
        "ConnectHost",
        "CreatePairInviteJSON",
        "CreateSessionJSON",
        "CreateSessionParamsJSON",
        "CreateWorktreeJSON",
        "DeleteMemory",
        "DeleteSession",
        "DequeueTurn",
        "DiffWorktreeJSON",
        "DisconnectHost",
        "DismissOptimistic",
        "ExtractMarkdownOutlineJSON",
        "ExtractMarkdownTablesJSON",
        "FormatMarkdownTableCSV",
        "FormatMarkdownTableTSV",
        "FormatSingleHunkPatchJSON",
        "GetHarnessUpgradeStatusJSON",
        "GetPeerPolicyJSON",
        "GetSessionDigestJSON",
        "GetSessionJSON",
        "GetUsageQuotasJSON",
        "GetUsageSummaryJSON",
        "GroupedSessionsJSON",
        "HostStateJSON",
        "HydrateHostWorkspace",
        "HydrateHostWorkspaceJSON",
        "HydrateSessionTimeline",
        "HydrateSessionTimelineJSON",
        "IsSyncing",
        "ListApprovalsJSON",
        "ListBranchesJSON",
        "ListHostsJSON",
        "ListMemoriesJSON",
        "ListPairedClientsJSON",
        "ListPeerMessagesJSON",
        "ListPeerMessagesParamsJSON",
        "ListPeersJSON",
        "ListProjectsJSON",
        "ListRoles",
        "ListSessionCommandsJSON",
        "ListSessionsJSON",
        "ListSessionsParamsJSON",
        "ListWorkspaceArtifactsJSON",
        "ListWorkspaceBackupsJSON",
        "ListWorktreeFilesJSON",
        "ListWorktreesJSON",
        "Locale",
        "MergeWorktreeJSON",
        "MoveSessionWorktreeJSON",
        "OpenPTYJSON",
        "OpenProjectJSON",
        "OpenProjectParamsJSON",
        "OrderDiffFilesForWorkspaceJSON",
        "OrderDiffFilesJSON",
        "ParsePairingPreviewJSON",
        "ParseUnifiedPatchJSON",
        "PendingOneTimeCode",
        "PendingPairingExpiresAtUnixMs",
        "PreviewSessionHandoffJSON",
        "PreviewWorkspaceTableJSON",
        "ProbeOfficeToolchainJSON",
        "PromoteQueuedTurnJSON",
        "PushStatusJSON",
        "QueueTurnJSON",
        "RankWorktreeFilesJSON",
        "ReadWorkspaceFileChunkJSON",
        "RefreshAppUpdatesJSON",
        "RefreshHarnessModelsJSON",
        "RefreshHostPeers",
        "RegisterHostJSON",
        "RegisterPairingJSON",
        "RegisterPushDeviceJSON",
        "RemoveHost",
        "RemoveProject",
        "RemoveWorktree",
        "RenameSessionJSON",
        "ReorderProjectsJSON",
        "ResizePTY",
        "RespondApproval",
        "RespondQuestionJSON",
        "RestoreWorkspaceBackupJSON",
        "ResumeConnections",
        "RetryOptimistic",
        "RevertHunk",
        "RevokePairedClient",
        "SchemaVersion",
        "SendMessageJSON",
        "SessionActivitySummaryJSON",
        "SetEventListener",
        "SetEventStreamEnabled",
        "SetLocale",
        "SetPTYListener",
        "SetPeerPolicyJSON",
        "SetPhaseListener",
        "SetRoles",
        "SetSessionAccessMode",
        "SetSessionHarnessJSON",
        "SetSessionHarnessParamsJSON",
        "SetSessionModel",
        "SetSessionModelParamsJSON",
        "SetSessionStateParamsJSON",
        "SetSnapshotListener",
        "SetSyncProgressListener",
        "SetTokenListener",
        "SleepSessionJSON",
        "SnapshotDeltaJSON",
        "SnapshotJSON",
        "StageWorkspaceAttachmentJSON",
        "StartAppUpdateDownloadJSON",
        "StartTurn",
        "StartTurnParamsJSON",
        "StartTurnWithID",
        "SteerTurn",
        "SteerTurnParamsJSON",
        "SteerTurnWithID",
        "StripMarkdownToPlainText",
        "SubmitAnnotationsJSON",
        "TrimMemory",
        "UnregisterPushDevice",
        "UpdatePlanJSON",
        "UpgradeHarnessJSON",
        "UpsertMemoryJSON",
        "ValidateLinearMergeJSON",
        "WindowPlanStepsJSON",
        "WritePTY"
    ]

    private let lock = NSLock()
    private var eventSink: IosNativeEventSink?

    private var eventAdapter: SkeinEventListenerAdapter!
    private var phaseAdapter: SkeinPhaseEventListenerAdapter!
    private var tokenAdapter: SkeinTokenListenerAdapter!
    private var syncAdapter: SkeinSyncProgressListenerAdapter!
    private var snapshotAdapter: SkeinSnapshotListenerAdapter!
    private var ptyAdapter: SkeinPTYListenerAdapter!

    #if canImport(Mobile) || canImport(SkeinCore)
    private var bridge: MobileBridge?
    private var nativeBridgeAvailable: Bool = false
    /// Gates RPC and `MobileNewBridge`. Stays false across init's link probe and after
    /// detach so a late `invoke` cannot resurrect a closed bridge. `nativeBridgeAvailable`
    /// remains the SDK-linkability flag consumed by `isLinked`.
    private var acceptingInvokes: Bool = false
    private let closeQueue = DispatchQueue(
        label: "io.github.xinghe98.skein.bridge.close",
        qos: .utility
    )
    #endif

    public override init() {
        super.init()

        let sinkProvider: @Sendable () -> IosNativeEventSink? = { [weak self] in
            self?.currentSink()
        }
        self.eventAdapter = SkeinEventListenerAdapter(sinkProvider: sinkProvider)
        self.phaseAdapter = SkeinPhaseEventListenerAdapter(sinkProvider: sinkProvider)
        self.tokenAdapter = SkeinTokenListenerAdapter(sinkProvider: sinkProvider)
        self.syncAdapter = SkeinSyncProgressListenerAdapter(sinkProvider: sinkProvider)
        self.ptyAdapter = SkeinPTYListenerAdapter(sinkProvider: sinkProvider)
        self.snapshotAdapter = SkeinSnapshotListenerAdapter(sinkProvider: sinkProvider)

        #if canImport(Mobile) || canImport(SkeinCore)
        lock.lock()
        // Probe SDK linkability without enabling invokes. The instance is reused when a
        // sink is registered; `acceptingInvokes` stays false so `invoke` cannot treat this
        // probe as a live client, and a later detach cannot be undone by `MobileNewBridge`.
        if let created = MobileNewBridge(eventAdapter) {
            created.setEventStreamEnabled(false)
            attachListeners(to: created)
            bridge = created
            nativeBridgeAvailable = true
        } else {
            nativeBridgeAvailable = false
        }
        lock.unlock()
        #endif
    }

    public var isLinked: Bool {
        #if canImport(Mobile) || canImport(SkeinCore)
        lock.lock()
        let available = nativeBridgeAvailable
        lock.unlock()
        return available
        #else
        return false
        #endif
    }

    public func registerListeners(sink: IosNativeEventSink?) {
        #if canImport(Mobile) || canImport(SkeinCore)
        var closingBridge: MobileBridge?
        #endif

        lock.lock()
        eventSink = sink
        #if canImport(Mobile) || canImport(SkeinCore)
        if sink != nil {
            acceptingInvokes = true
            if let activeBridge = ensureBridgeLocked() {
                attachListeners(to: activeBridge)
            }
        } else {
            closingBridge = detachBridgeLocked()
        }
        #endif
        lock.unlock()

        #if canImport(Mobile) || canImport(SkeinCore)
        if let closingBridge {
            closeDetachedBridgeAsync(closingBridge)
        }
        #endif
    }

    public func invoke(method: String, argsJson: String) -> String {
        #if canImport(Mobile) || canImport(SkeinCore)
        switch method {
        case "Close":
            lock.lock()
            eventSink = nil
            let closing = detachBridgeLocked()
            lock.unlock()
            if let closing {
                closeDetachedBridgeAsync(closing)
            }
            return encodeVoid()
        default:
            break
        }

        guard let bridge = currentOrEnsureBridge() else {
            return encodeError("ERR_BRIDGE_UNLINKED")
        }

        let args: [Any]
        do {
            args = try parseArgsArray(argsJson)
        } catch {
            return encodeError(error.localizedDescription)
        }

        do {
            switch method {
            case "AddLocalOrSSHHostJSON":
                try bridge.addLocalOrSSHHostJSON(stringArg(args, 0), token: stringArg(args, 1))
                return encodeVoid()

            case "AllApprovalsJSON":
                return encodeResult(try callGoString { bridge.allApprovalsJSON($0) })

            case "AppUpdateDownloadStateJSON":
                return encodeResult(bridge.appUpdateDownloadStateJSON())

            case "ApplyHunk":
                try bridge.applyHunk(
                    stringArg(args, 0),
                    worktreeID: stringArg(args, 1),
                    patch: stringArg(args, 2)
                )
                return encodeVoid()

            case "ArchiveSession":
                try bridge.archiveSession(
                    stringArg(args, 0),
                    sessionID: stringArg(args, 1),
                    archived: boolArg(args, 2)
                )
                return encodeVoid()

            case "BrowseProjectDirsJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.browseProjectDirsJSON(
                            stringArg(args, 0),
                            paramsJSON: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "BuildAttentionBucketsJSON":
                return encodeRawStringResult(try callGoString { bridge.buildAttentionBucketsJSON($0) })

            case "BuildInterleavedTimelineJSON":
                return encodeRawStringResult(try callGoString { try bridge.buildInterleavedTimelineJSON(stringArg(args, 0), error: $0) })

            case "CancelAppUpdateDownload":
                bridge.cancelAppUpdateDownload()
                return encodeVoid()

            case "CancelHarnessUpgradeJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.cancelHarnessUpgradeJSON(
                            stringArg(args, 0),
                            harness: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "CancelTurn":
                try bridge.cancelTurn(
                    stringArg(args, 0),
                    sessionID: stringArg(args, 1),
                    turnID: stringArg(args, 2)
                )
                return encodeVoid()

            case "CheckAppUpdateJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.checkAppUpdateJSON(
                            stringArg(args, 0),
                            target: stringArg(args, 1),
                            currentVersionCode: int64Arg(args, 2),
                            currentVersionName: stringArg(args, 3),
                            error: $0
                        )
                    }
                )

            case "CheckHarnessUpdatesJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.checkHarnessUpdatesJSON(
                            stringArg(args, 0),
                            harness: stringArg(args, 1),
                            force: boolArg(args, 2),
                            error: $0
                        )
                    }
                )

            case "ClassifyApprovalBoundaryJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.classifyApprovalBoundaryJSON(
                            stringArg(args, 0),
                            workspaceRoot: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "ClosePTY":
                try bridge.closePTY(stringArg(args, 0))
                return encodeVoid()

            case "ComputeLiveActivityStateJSON":
                return encodeRawStringResult(try callGoString { bridge.computeLiveActivityStateJSON($0) })

            case "ConnectHost":
                try bridge.connectHost(stringArg(args, 0))
                return encodeVoid()

            case "CreatePairInviteJSON":
                return encodeResult(try callGoString { try bridge.createPairInviteJSON(stringArg(args, 0), error: $0) })

            case "CreateSessionJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.createSessionJSON(
                            stringArg(args, 0),
                            projectID: stringArg(args, 1),
                            worktreeID: stringArg(args, 2),
                            title: stringArg(args, 3),
                            harness: stringArg(args, 4),
                            model: stringArg(args, 5),
                            accessMode: stringArg(args, 6),
                            createWorktree: boolArg(args, 7),
                            error: $0
                        )
                    }
                )

            case "CreateSessionParamsJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.createSessionParamsJSON(
                            stringArg(args, 0),
                            paramsJSON: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "CreateWorktreeJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.createWorktreeJSON(
                            stringArg(args, 0),
                            projectID: stringArg(args, 1),
                            branch: stringArg(args, 2),
                            baseBranch: stringArg(args, 3),
                            error: $0
                        )
                    }
                )

            case "DeleteMemory":
                try bridge.deleteMemory(
                    stringArg(args, 0),
                    projectID: stringArg(args, 1),
                    scope: stringArg(args, 2),
                    key: stringArg(args, 3)
                )
                return encodeVoid()

            case "DeleteSession":
                try bridge.deleteSession(
                    stringArg(args, 0),
                    sessionID: stringArg(args, 1)
                )
                return encodeVoid()

            case "DequeueTurn":
                try bridge.dequeueTurn(
                    stringArg(args, 0),
                    sessionID: stringArg(args, 1),
                    queueID: stringArg(args, 2)
                )
                return encodeVoid()

            case "DiffWorktreeJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.diffWorktreeJSON(
                            stringArg(args, 0),
                            worktreeID: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "DisconnectHost":
                try bridge.disconnectHost(stringArg(args, 0))
                return encodeVoid()

            case "DismissOptimistic":
                return encodeResult(try bridge.dismissOptimistic(stringArg(args, 0)))

            case "ExtractMarkdownOutlineJSON":
                return encodeRawStringResult(try callGoString { try bridge.extractMarkdownOutlineJSON(stringArg(args, 0), error: $0) })

            case "ExtractMarkdownTablesJSON":
                return encodeRawStringResult(try callGoString { try bridge.extractMarkdownTablesJSON(stringArg(args, 0), error: $0) })

            case "FormatMarkdownTableCSV":
                return encodeResult(
                    try callGoString {
                        try bridge.formatMarkdownTableCSV(
                            stringArg(args, 0),
                            withBOM: boolArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "FormatMarkdownTableTSV":
                return encodeResult(try callGoString { try bridge.formatMarkdownTableTSV(stringArg(args, 0), error: $0) })

            case "FormatSingleHunkPatchJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.formatSingleHunkPatchJSON(
                            stringArg(args, 0),
                            hunkIndex: intArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "GetHarnessUpgradeStatusJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.getHarnessUpgradeStatusJSON(
                            stringArg(args, 0),
                            harness: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "GetPeerPolicyJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.getPeerPolicyJSON(
                            stringArg(args, 0),
                            projectID: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "GetSessionDigestJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.getSessionDigestJSON(
                            stringArg(args, 0),
                            sessionID: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "GetSessionJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.getSessionJSON(
                            stringArg(args, 0),
                            sessionID: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "GetUsageQuotasJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.getUsageQuotasJSON(
                            stringArg(args, 0),
                            paramsJSON: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "GetUsageSummaryJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.getUsageSummaryJSON(
                            stringArg(args, 0),
                            paramsJSON: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "GroupedSessionsJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.groupedSessionsJSON(
                            stringArg(args, 0),
                            sortOrder: stringArg(args, 1),
                            query: stringArg(args, 2),
                            error: $0
                        )
                    }
                )

            case "HostStateJSON":
                return encodeResult(try callGoString { try bridge.hostStateJSON(stringArg(args, 0), error: $0) })

            case "HydrateHostWorkspace":
                try bridge.hydrateHostWorkspace(stringArg(args, 0))
                return encodeVoid()

            case "HydrateHostWorkspaceJSON":
                return encodeResult(try callGoString { try bridge.hydrateHostWorkspaceJSON(stringArg(args, 0), error: $0) })

            case "HydrateSessionTimeline":
                try bridge.hydrateSessionTimeline(
                    stringArg(args, 0),
                    sessionID: stringArg(args, 1)
                )
                return encodeVoid()

            case "HydrateSessionTimelineJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.hydrateSessionTimelineJSON(
                            stringArg(args, 0),
                            sessionID: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "IsSyncing":
                return encodeResult(try bridge.isSyncing(stringArg(args, 0)))

            case "ListApprovalsJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.listApprovalsJSON(
                            stringArg(args, 0),
                            sessionID: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "ListBranchesJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.listBranchesJSON(
                            stringArg(args, 0),
                            projectID: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "ListHostsJSON":
                return encodeResult(try callGoString { bridge.listHostsJSON($0) })

            case "ListMemoriesJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.listMemoriesJSON(
                            stringArg(args, 0),
                            projectID: stringArg(args, 1),
                            sessionID: stringArg(args, 2),
                            scope: stringArg(args, 3),
                            error: $0
                        )
                    }
                )

            case "ListPairedClientsJSON":
                return encodeResult(try callGoString { try bridge.listPairedClientsJSON(stringArg(args, 0), error: $0) })

            case "ListPeerMessagesJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.listPeerMessagesJSON(
                            stringArg(args, 0),
                            sessionID: stringArg(args, 1),
                            limit: intArg(args, 2),
                            error: $0
                        )
                    }
                )

            case "ListPeerMessagesParamsJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.listPeerMessagesParamsJSON(
                            stringArg(args, 0),
                            paramsJSON: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "ListPeersJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.listPeersJSON(
                            stringArg(args, 0),
                            projectID: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "ListProjectsJSON":
                return encodeRawStringResult(try callGoString { try bridge.listProjectsJSON(stringArg(args, 0), error: $0) })

            case "ListRoles":
                return encodeResult(
                    try callGoString {
                        try bridge.listRoles(
                            stringArg(args, 0),
                            refresh: boolArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "ListSessionCommandsJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.listSessionCommandsJSON(
                            stringArg(args, 0),
                            sessionID: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "ListSessionsJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.listSessionsJSON(
                            stringArg(args, 0),
                            projectID: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "ListSessionsParamsJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.listSessionsParamsJSON(
                            stringArg(args, 0),
                            paramsJSON: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "ListWorkspaceArtifactsJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.listWorkspaceArtifactsJSON(
                            stringArg(args, 0),
                            projectID: stringArg(args, 1),
                            worktreeID: stringArg(args, 2),
                            query: stringArg(args, 3),
                            category: stringArg(args, 4),
                            limit: intArg(args, 5),
                            error: $0
                        )
                    }
                )

            case "ListWorkspaceBackupsJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.listWorkspaceBackupsJSON(
                            stringArg(args, 0),
                            projectID: stringArg(args, 1),
                            worktreeID: stringArg(args, 2),
                            filePath: stringArg(args, 3),
                            error: $0
                        )
                    }
                )

            case "ListWorktreeFilesJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.listWorktreeFilesJSON(
                            stringArg(args, 0),
                            worktreeID: stringArg(args, 1),
                            query: stringArg(args, 2),
                            limit: intArg(args, 3),
                            error: $0
                        )
                    }
                )

            case "ListWorktreesJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.listWorktreesJSON(
                            stringArg(args, 0),
                            projectID: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "Locale":
                return encodeResult(bridge.locale())

            case "MergeWorktreeJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.mergeWorktreeJSON(
                            stringArg(args, 0),
                            projectID: stringArg(args, 1),
                            worktreeID: stringArg(args, 2),
                            sourceBranch: stringArg(args, 3),
                            targetBranch: stringArg(args, 4),
                            strategy: stringArg(args, 5),
                            commitMessage: stringArg(args, 6),
                            error: $0
                        )
                    }
                )

            case "MoveSessionWorktreeJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.moveSessionWorktreeJSON(
                            stringArg(args, 0),
                            sessionID: stringArg(args, 1),
                            worktreeID: stringArg(args, 2),
                            branch: stringArg(args, 3),
                            baseBranch: stringArg(args, 4),
                            createWorktree: boolArg(args, 5),
                            error: $0
                        )
                    }
                )

            case "OpenPTYJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.openPTYJSON(
                            stringArg(args, 0),
                            paramsJSON: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "OpenProjectJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.openProjectJSON(
                            stringArg(args, 0),
                            rootPath: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "OpenProjectParamsJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.openProjectParamsJSON(
                            stringArg(args, 0),
                            paramsJSON: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "OrderDiffFilesForWorkspaceJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.orderDiffFiles(
                            forWorkspaceJSON: stringArg(args, 0),
                            mode: stringArg(args, 1),
                            workspaceKind: stringArg(args, 2),
                            error: $0
                        )
                    }
                )

            case "OrderDiffFilesJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.orderDiffFilesJSON(
                            stringArg(args, 0),
                            mode: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "ParsePairingPreviewJSON":
                return encodeResult(try callGoString { try bridge.parsePairingPreviewJSON(stringArg(args, 0), error: $0) })

            case "ParseUnifiedPatchJSON":
                return encodeRawStringResult(try callGoString { try bridge.parseUnifiedPatchJSON(stringArg(args, 0), error: $0) })

            case "PendingOneTimeCode":
                return encodeResult(try bridge.pendingOneTimeCode(stringArg(args, 0)))

            case "PendingPairingExpiresAtUnixMs":
                return encodeResult(try bridge.pendingPairingExpires(atUnixMs: stringArg(args, 0)))

            case "PreviewSessionHandoffJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.previewSessionHandoffJSON(
                            stringArg(args, 0),
                            sessionID: stringArg(args, 1),
                            targetHarness: stringArg(args, 2),
                            error: $0
                        )
                    }
                )

            case "PreviewWorkspaceTableJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.previewWorkspaceTableJSON(
                            stringArg(args, 0),
                            projectID: stringArg(args, 1),
                            worktreeID: stringArg(args, 2),
                            filePath: stringArg(args, 3),
                            sheet: stringArg(args, 4),
                            offsetRow: intArg(args, 5),
                            maxRows: intArg(args, 6),
                            maxCols: intArg(args, 7),
                            error: $0
                        )
                    }
                )

            case "ProbeOfficeToolchainJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.probeOfficeToolchainJSON(
                            stringArg(args, 0),
                            force: boolArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "PromoteQueuedTurnJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.promoteQueuedTurnJSON(
                            stringArg(args, 0),
                            sessionID: stringArg(args, 1),
                            queueID: stringArg(args, 2),
                            interrupt: boolArg(args, 3),
                            error: $0
                        )
                    }
                )

            case "PushStatusJSON":
                return encodeResult(try callGoString { try bridge.pushStatusJSON(stringArg(args, 0), error: $0) })

            case "QueueTurnJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.queueTurnJSON(
                            stringArg(args, 0),
                            paramsJSON: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "RankWorktreeFilesJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.rankWorktreeFilesJSON(
                            stringArg(args, 0),
                            modifiedJSON: stringArg(args, 1),
                            query: stringArg(args, 2),
                            limit: intArg(args, 3),
                            error: $0
                        )
                    }
                )

            case "ReadWorkspaceFileChunkJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.readWorkspaceFileChunkJSON(
                            stringArg(args, 0),
                            projectID: stringArg(args, 1),
                            worktreeID: stringArg(args, 2),
                            filePath: stringArg(args, 3),
                            offset: int64Arg(args, 4),
                            maxBytes: intArg(args, 5),
                            error: $0
                        )
                    }
                )

            case "RefreshAppUpdatesJSON":
                return encodeResult(try callGoString { try bridge.refreshAppUpdatesJSON(stringArg(args, 0), error: $0) })

            case "RefreshHarnessModelsJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.refreshHarnessModelsJSON(
                            stringArg(args, 0),
                            harness: stringArg(args, 1),
                            force: boolArg(args, 2),
                            error: $0
                        )
                    }
                )

            case "RefreshHostPeers":
                try bridge.refreshHostPeers(stringArg(args, 0))
                return encodeVoid()

            case "RegisterHostJSON":
                return encodeResult(try callGoString { try bridge.registerHostJSON(stringArg(args, 0), error: $0) })

            case "RegisterPairingJSON":
                return encodeResult(try callGoString { try bridge.registerPairingJSON(stringArg(args, 0), error: $0) })

            case "RegisterPushDeviceJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.registerPushDeviceJSON(
                            stringArg(args, 0),
                            paramsJSON: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "RemoveHost":
                try bridge.removeHost(stringArg(args, 0))
                return encodeVoid()

            case "RemoveProject":
                try bridge.removeProject(
                    stringArg(args, 0),
                    projectID: stringArg(args, 1)
                )
                return encodeVoid()

            case "RemoveWorktree":
                try bridge.removeWorktree(
                    stringArg(args, 0),
                    projectID: stringArg(args, 1),
                    worktreeID: stringArg(args, 2),
                    force: boolArg(args, 3)
                )
                return encodeVoid()

            case "RenameSessionJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.renameSessionJSON(
                            stringArg(args, 0),
                            sessionID: stringArg(args, 1),
                            title: stringArg(args, 2),
                            error: $0
                        )
                    }
                )

            case "ReorderProjectsJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.reorderProjectsJSON(
                            stringArg(args, 0),
                            projectIDsJSON: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "ResizePTY":
                try bridge.resizePTY(
                    stringArg(args, 0),
                    cols: intArg(args, 1),
                    rows: intArg(args, 2)
                )
                return encodeVoid()

            case "RespondApproval":
                try bridge.respondApproval(
                    stringArg(args, 0),
                    sessionID: stringArg(args, 1),
                    approvalID: stringArg(args, 2),
                    decision: stringArg(args, 3),
                    note: stringArg(args, 4)
                )
                return encodeVoid()

            case "RespondQuestionJSON":
                try bridge.respondQuestionJSON(
                    stringArg(args, 0),
                    sessionID: stringArg(args, 1),
                    approvalID: stringArg(args, 2),
                    answersJSON: stringArg(args, 3),
                    cancelled: boolArg(args, 4)
                )
                return encodeVoid()

            case "RestoreWorkspaceBackupJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.restoreWorkspaceBackupJSON(
                            stringArg(args, 0),
                            projectID: stringArg(args, 1),
                            worktreeID: stringArg(args, 2),
                            backupID: stringArg(args, 3),
                            error: $0
                        )
                    }
                )

            case "ResumeConnections":
                bridge.resumeConnections()
                return encodeVoid()

            case "RetryOptimistic":
                try bridge.retryOptimistic(stringArg(args, 0))
                return encodeVoid()

            case "RevertHunk":
                try bridge.revertHunk(
                    stringArg(args, 0),
                    worktreeID: stringArg(args, 1),
                    patch: stringArg(args, 2)
                )
                return encodeVoid()

            case "RevokePairedClient":
                try bridge.revokePairedClient(
                    stringArg(args, 0),
                    clientID: stringArg(args, 1)
                )
                return encodeVoid()

            case "SchemaVersion":
                return encodeResult(bridge.schemaVersion())

            case "SendMessageJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.sendMessageJSON(
                            stringArg(args, 0),
                            paramsJSON: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "SessionActivitySummaryJSON":
                return encodeRawStringResult(try callGoString { try bridge.sessionActivitySummaryJSON(stringArg(args, 0), error: $0) })

            case "SetLocale":
                try bridge.setLocale(stringArg(args, 0))
                return encodeVoid()

            case "SetPTYListener":
                bridge.setPTYListener(listenerEnabledArg(args, 0) ? ptyAdapter : nil)
                return encodeVoid()

            case "SetPeerPolicyJSON":
                try bridge.setPeerPolicyJSON(
                    stringArg(args, 0),
                    paramsJSON: stringArg(args, 1)
                )
                return encodeVoid()

            case "SetPhaseListener":
                bridge.setPhaseListener(listenerEnabledArg(args, 0) ? phaseAdapter : nil)
                return encodeVoid()

            case "SetRoles":
                return encodeResult(
                    try callGoString {
                        try bridge.setRoles(
                            stringArg(args, 0),
                            rolesJSON: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "SetSessionAccessMode":
                try bridge.setSessionAccessMode(
                    stringArg(args, 0),
                    sessionID: stringArg(args, 1),
                    mode: stringArg(args, 2)
                )
                return encodeVoid()

            case "SetSessionHarnessJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.setSessionHarnessJSON(
                            stringArg(args, 0),
                            sessionID: stringArg(args, 1),
                            harness: stringArg(args, 2),
                            model: stringArg(args, 3),
                            error: $0
                        )
                    }
                )

            case "SetSessionHarnessParamsJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.setSessionHarnessParamsJSON(
                            stringArg(args, 0),
                            paramsJSON: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "SetSessionModel":
                try bridge.setSessionModel(
                    stringArg(args, 0),
                    sessionID: stringArg(args, 1),
                    model: stringArg(args, 2)
                )
                return encodeVoid()

            case "SetSessionModelParamsJSON":
                try bridge.setSessionModelParamsJSON(
                    stringArg(args, 0),
                    paramsJSON: stringArg(args, 1)
                )
                return encodeVoid()

            case "SetSessionStateParamsJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.setSessionStateParamsJSON(
                            stringArg(args, 0),
                            paramsJSON: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "SetEventListener":
                bridge.setEventListener(listenerEnabledArg(args, 0) ? eventAdapter : nil)
                return encodeVoid()

            case "SetEventStreamEnabled":
                try bridge.setEventStreamEnabled(boolArg(args, 0))
                return encodeVoid()

            case "SetSnapshotListener":
                bridge.setSnapshotListener(listenerEnabledArg(args, 0) ? snapshotAdapter : nil)
                return encodeVoid()

            case "SetSyncProgressListener":
                bridge.setSyncProgressListener(listenerEnabledArg(args, 0) ? syncAdapter : nil)
                return encodeVoid()

            case "SetTokenListener":
                bridge.setTokenListener(listenerEnabledArg(args, 0) ? tokenAdapter : nil)
                return encodeVoid()

            case "SleepSessionJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.sleepSessionJSON(
                            stringArg(args, 0),
                            sessionID: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "SnapshotDeltaJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.snapshotDeltaJSON(stringArg(args, 0), error: $0)
                    }
                )

            case "SnapshotJSON":
                return encodeRawStringResult(try callGoString { bridge.snapshotJSON($0) })

            case "StageWorkspaceAttachmentJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.stageWorkspaceAttachmentJSON(
                            stringArg(args, 0),
                            projectID: stringArg(args, 1),
                            worktreeID: stringArg(args, 2),
                            fileName: stringArg(args, 3),
                            mimeType: stringArg(args, 4),
                            dataBase64: stringArg(args, 5),
                            error: $0
                        )
                    }
                )

            case "StartAppUpdateDownloadJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.startAppUpdateDownloadJSON(
                            stringArg(args, 0),
                            target: stringArg(args, 1),
                            releaseID: stringArg(args, 2),
                            destDirOrPath: stringArg(args, 3),
                            error: $0
                        )
                    }
                )

            case "StartTurn":
                try bridge.startTurn(
                    stringArg(args, 0),
                    sessionID: stringArg(args, 1),
                    prompt: stringArg(args, 2),
                    clientMsgID: stringArg(args, 3)
                )
                return encodeVoid()

            case "StartTurnParamsJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.startTurnParamsJSON(
                            stringArg(args, 0),
                            paramsJSON: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "StartTurnWithID":
                return encodeResult(
                    try callGoString {
                        try bridge.startTurn(
                            withID: stringArg(args, 0),
                            sessionID: stringArg(args, 1),
                            prompt: stringArg(args, 2),
                            clientMsgID: stringArg(args, 3),
                            error: $0
                        )
                    }
                )

            case "SteerTurn":
                try bridge.steerTurn(
                    stringArg(args, 0),
                    sessionID: stringArg(args, 1),
                    turnID: stringArg(args, 2),
                    instruction: stringArg(args, 3),
                    clientMsgID: stringArg(args, 4)
                )
                return encodeVoid()

            case "SteerTurnParamsJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.steerTurnParamsJSON(
                            stringArg(args, 0),
                            paramsJSON: stringArg(args, 1),
                            error: $0
                        )
                    }
                )

            case "SteerTurnWithID":
                return encodeResult(
                    try callGoString {
                        try bridge.steerTurn(
                            withID: stringArg(args, 0),
                            sessionID: stringArg(args, 1),
                            turnID: stringArg(args, 2),
                            instruction: stringArg(args, 3),
                            clientMsgID: stringArg(args, 4),
                            error: $0
                        )
                    }
                )

            case "StripMarkdownToPlainText":
                return encodeResult(try bridge.stripMarkdown(toPlainText: stringArg(args, 0)))

            case "SubmitAnnotationsJSON":
                try bridge.submitAnnotationsJSON(
                    stringArg(args, 0),
                    paramsJSON: stringArg(args, 1)
                )
                return encodeVoid()

            case "TrimMemory":
                bridge.trimMemory()
                return encodeVoid()

            case "UnregisterPushDevice":
                try bridge.unregisterPushDevice(
                    stringArg(args, 0),
                    deviceID: stringArg(args, 1)
                )
                return encodeVoid()

            case "UpdatePlanJSON":
                try bridge.updatePlanJSON(
                    stringArg(args, 0),
                    paramsJSON: stringArg(args, 1)
                )
                return encodeVoid()

            case "UpgradeHarnessJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.upgradeHarnessJSON(
                            stringArg(args, 0),
                            harness: stringArg(args, 1),
                            force: boolArg(args, 2),
                            error: $0
                        )
                    }
                )

            case "UpsertMemoryJSON":
                try bridge.upsertMemoryJSON(
                    stringArg(args, 0),
                    paramsJSON: stringArg(args, 1)
                )
                return encodeVoid()

            case "ValidateLinearMergeJSON":
                return encodeResult(
                    try callGoString {
                        try bridge.validateLinearMergeJSON(
                            stringArg(args, 0),
                            commitMessage: stringArg(args, 1),
                            projectName: stringArg(args, 2),
                            sessionTitle: stringArg(args, 3),
                            error: $0
                        )
                    }
                )

            case "WindowPlanStepsJSON":
                return encodeRawStringResult(
                    try callGoString {
                        try bridge.windowPlanStepsJSON(
                            stringArg(args, 0),
                            maxUnwindowed: intArg(args, 1),
                            windowSize: intArg(args, 2),
                            error: $0
                        )
                    }
                )

            case "WritePTY":
                try bridge.writePTY(
                    stringArg(args, 0),
                    data: bytesArg(args, 1)
                )
                return encodeVoid()

            default:
                return encodeError("ERR_METHOD_NOT_FOUND: \(method)")
            }
        } catch {
            return encodeError(error.localizedDescription)
        }
        #else
        return encodeError("ERR_BRIDGE_UNLINKED")
        #endif
    }

    // MARK: - Bridge Lifecycle & Event Sink Helpers

    private func currentSink() -> IosNativeEventSink? {
        lock.lock()
        let sink = eventSink
        lock.unlock()
        return sink
    }

    #if canImport(Mobile) || canImport(SkeinCore)
    private func ensureBridgeLocked() -> MobileBridge? {
        guard acceptingInvokes else { return nil }
        if let existing = bridge {
            return existing
        }
        guard let created = MobileNewBridge(eventAdapter) else {
            return nil
        }
        created.setEventStreamEnabled(false)
        attachListeners(to: created)
        bridge = created
        nativeBridgeAvailable = true
        return created
    }

    private func attachListeners(to target: MobileBridge) {
        target.setEventListener(eventAdapter)
        target.setPhaseListener(phaseAdapter)
        target.setTokenListener(tokenAdapter)
        target.setSyncProgressListener(syncAdapter)
        target.setSnapshotListener(snapshotAdapter)
        target.setPTYListener(ptyAdapter)
    }

    private func currentOrEnsureBridge() -> MobileBridge? {
        lock.lock()
        defer { lock.unlock() }
        guard acceptingInvokes, eventSink != nil else { return nil }
        return ensureBridgeLocked()
    }

    /// Caller must hold `lock`. Drops the live instance so later invokes cannot resurrect it.
    private func detachBridgeLocked() -> MobileBridge? {
        let current = bridge
        bridge = nil
        acceptingInvokes = false
        return current
    }

    /// Cuts event/token callbacks immediately, then closes the detached instance on `closeQueue`
    /// so `Bridge.close()` (WaitGroup) never blocks the caller and closes stay strictly serial.
    private func closeDetachedBridgeAsync(_ target: MobileBridge) {
        let box = UncheckedBridgeBox(bridge: target)
        box.bridge.setEventListener(nil)
        box.bridge.setTokenListener(nil)
        closeQueue.async {
            box.bridge.setEventListener(nil)
            box.bridge.setSnapshotListener(nil)
            box.bridge.setPhaseListener(nil)
            box.bridge.setPTYListener(nil)
            box.bridge.setSyncProgressListener(nil)
            box.bridge.setTokenListener(nil)
            _ = try? box.bridge.close()
        }
    }

    private func callGoString(_ body: (NSErrorPointer) throws -> String) throws -> String {
        var nsError: NSError?
        let value = try body(&nsError)
        if let nsError {
            throw nsError
        }
        return value
    }
    #endif

    // MARK: - JSON Argument Parsing & Envelope Encoding

    private func parseArgsArray(_ argsJson: String) throws -> [Any] {
        let trimmed = argsJson.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.isEmpty {
            return []
        }
        guard let data = trimmed.data(using: .utf8),
              let parsed = try? JSONSerialization.jsonObject(with: data, options: []),
              let array = parsed as? [Any] else {
            throw BridgeDispatchError.invalidArgsJSON
        }
        return array
    }

    private func stringArg(_ args: [Any], _ index: Int) throws -> String {
        guard index < args.count else {
            throw BridgeDispatchError.missingArg(index: index)
        }
        if args[index] is NSNull {
            return ""
        }
        guard let value = args[index] as? String else {
            throw BridgeDispatchError.invalidArgType(index: index, expected: "String")
        }
        return value
    }

    private func boolArg(_ args: [Any], _ index: Int) throws -> Bool {
        guard index < args.count else {
            throw BridgeDispatchError.missingArg(index: index)
        }
        if let number = args[index] as? NSNumber,
           CFGetTypeID(number) == CFBooleanGetTypeID() {
            return number.boolValue
        }
        if let value = args[index] as? Bool {
            return value
        }
        throw BridgeDispatchError.invalidArgType(index: index, expected: "Bool")
    }

    private func intArg(_ args: [Any], _ index: Int) throws -> Int {
        guard index < args.count else {
            throw BridgeDispatchError.missingArg(index: index)
        }
        if let number = args[index] as? NSNumber,
           CFGetTypeID(number) != CFBooleanGetTypeID() {
            return number.intValue
        }
        if let value = args[index] as? Int {
            return value
        }
        if let value = args[index] as? Int64 {
            return Int(value)
        }
        throw BridgeDispatchError.invalidArgType(index: index, expected: "Int")
    }

    private func int64Arg(_ args: [Any], _ index: Int) throws -> Int64 {
        guard index < args.count else {
            throw BridgeDispatchError.missingArg(index: index)
        }
        if let number = args[index] as? NSNumber,
           CFGetTypeID(number) != CFBooleanGetTypeID() {
            return number.int64Value
        }
        if let value = args[index] as? Int64 {
            return value
        }
        if let value = args[index] as? Int {
            return Int64(value)
        }
        throw BridgeDispatchError.invalidArgType(index: index, expected: "Int64")
    }

    private func bytesArg(_ args: [Any], _ index: Int) throws -> Data {
        guard index < args.count else {
            throw BridgeDispatchError.missingArg(index: index)
        }
        if args[index] is NSNull {
            return Data()
        }
        if let rawNumbers = args[index] as? [NSNumber] {
            let bytes = rawNumbers.map { UInt8(truncatingIfNeeded: $0.intValue) }
            return Data(bytes)
        }
        if let encoded = args[index] as? String {
            if encoded.isEmpty {
                return Data()
            }
            if let decoded = Data(base64Encoded: encoded) {
                return decoded
            }
            return Data(encoded.utf8)
        }
        throw BridgeDispatchError.invalidArgType(index: index, expected: "Base64 String or ByteArray")
    }

    private func listenerEnabledArg(_ args: [Any], _ index: Int) -> Bool {
        guard index < args.count else {
            return true
        }
        if args[index] is NSNull {
            return false
        }
        if let number = args[index] as? NSNumber,
           CFGetTypeID(number) == CFBooleanGetTypeID() {
            return number.boolValue
        }
        if let flag = args[index] as? Bool {
            return flag
        }
        return true
    }

    /// Fast-path prefix for large raw JSON string payloads (such as `SnapshotJSON`) so Swift
    /// bypasses `JSONSerialization` double-escaping and Kotlin/Native bypasses intermediate
    /// `JsonObject` DOM parsing, eliminating ~5x peak memory amplification on iOS Jetsam.
    private static let rawStringOkPrefix = "\u{0001}"

    private func encodeRawStringResult(_ value: String) -> String {
        Self.rawStringOkPrefix + value
    }

    private func encodeVoid() -> String {
        encodeEnvelope(["ok": true, "result": NSNull()])
    }

    private func encodeResult(_ value: Any) -> String {
        encodeEnvelope(["ok": true, "result": value])
    }

    private func encodeError(_ message: String) -> String {
        encodeEnvelope(["ok": false, "error": message])
    }

    private func encodeEnvelope(_ payload: [String: Any]) -> String {
        guard let data = try? JSONSerialization.data(withJSONObject: payload, options: []),
              let json = String(data: data, encoding: .utf8) else {
            return "{\"ok\":false,\"error\":\"ERR_INTERNAL: failed to serialize bridge response\"}"
        }
        return json
    }
}
