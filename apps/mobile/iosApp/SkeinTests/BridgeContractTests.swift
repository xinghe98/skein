import Foundation
import XCTest
@testable import SkeinApp

/// Thread-safe fake `IosNativeBridgeDelegate` that records raw JSON-RPC calls and returns
/// realistic bridge envelopes (`{"ok":true,"result":"<inner json string>"}` or `\u{0001}` raw prefix).
private final class RecordingBridgeDelegate: IosNativeBridgeDelegate, @unchecked Sendable {
    struct Call {
        let method: String
        let args: [Any]
        let rawArgsJson: String
    }

    var isLinked: Bool = true
    private let lock = NSLock()
    private var recordedCalls: [Call] = []
    private var innerResults: [String: String] = [:]
    private var rawResponseOverrides: [String: String] = [:]
    private var registeredSink: IosNativeEventSink?

    func registerListeners(sink: IosNativeEventSink?) {
        lock.lock()
        registeredSink = sink
        lock.unlock()
    }

    func setInnerResult(_ method: String, innerJSON: String) {
        lock.lock()
        innerResults[method] = innerJSON
        rawResponseOverrides.removeValue(forKey: method)
        lock.unlock()
    }

    func setRawResponse(_ method: String, rawResponse: String) {
        lock.lock()
        rawResponseOverrides[method] = rawResponse
        innerResults.removeValue(forKey: method)
        lock.unlock()
    }

    func calls(for method: String) -> [Call] {
        lock.lock()
        defer { lock.unlock() }
        return recordedCalls.filter { $0.method == method }
    }

    func invoke(method: String, argsJson: String) -> String {
        let parsedArgs = (try? JSONSerialization.jsonObject(with: Data(argsJson.utf8))) as? [Any] ?? []
        lock.lock()
        recordedCalls.append(Call(method: method, args: parsedArgs, rawArgsJson: argsJson))
        let override = rawResponseOverrides[method]
        let inner = innerResults[method] ?? "{}"
        lock.unlock()

        if let override {
            return override
        }
        let envelope: [String: Any] = ["ok": true, "result": inner]
        guard let data = try? JSONSerialization.data(withJSONObject: envelope),
              let json = String(data: data, encoding: .utf8) else {
            return "{\"ok\":false,\"error\":\"fake bridge encode failure\"}"
        }
        return json
    }
}

final class BridgeContractTests: XCTestCase {
    private var fake: RecordingBridgeDelegate!
    private var client: IosSkeinClient!

    override func setUp() {
        super.setUp()
        fake = RecordingBridgeDelegate()
        client = IosSkeinClient(bridge: fake)
    }

    override func tearDown() {
        client.stop()
        client = nil
        fake = nil
        super.tearDown()
    }

    private func firstJSONDict(_ call: RecordingBridgeDelegate.Call, index: Int) throws -> [String: Any] {
        guard index < call.args.count, let str = call.args[index] as? String,
              let data = str.data(using: .utf8),
              let dict = try JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            XCTFail("Expected JSON string dictionary at args[\(index)] for \(call.method), got \(call.args)")
            return [:]
        }
        return dict
    }

    // MARK: - restoreHosts (regression for P0 nested host/token mismatch)

    func testRestoreHostsSendsNestedHostSpecAndContinuesAfterFailure() async throws {
        fake.setInnerResult("RegisterHostJSON", innerJSON: "{\"id\":\"h1\"}")
        fake.setRawResponse(
            "RegisterHostJSON_bad_check",
            rawResponse: "{\"ok\":false,\"error\":\"bad\"}"
        )
        let hostA = HostInfo(id: "h1", name: "Studio Mac", mode: "wss", address: "wss://10.0.0.2:7700")
        let hostB = HostInfo(id: "h2", name: "Linux Box", mode: "wss", address: "wss://10.0.0.3:7700")
        let records = [
            StoredHostRecord(host: hostA, token: "tok-A", lastSeq: 42),
            StoredHostRecord(host: hostB, token: "tok-B", lastSeq: 0)
        ]
        await client.restoreHosts(records)

        let calls = fake.calls(for: "RegisterHostJSON")
        XCTAssertEqual(calls.count, 2, "restoreHosts must call RegisterHostJSON once per saved host")
        let spec0 = try firstJSONDict(calls[0], index: 0)
        guard let nestedHost0 = spec0["host"] as? [String: Any] else {
            XCTFail("restoreHosts spec must contain nested `host` object (Go registerHostSpec)")
            return
        }
        XCTAssertEqual(nestedHost0["id"] as? String, "h1")
        XCTAssertNil(spec0["host_id"], "Flat host_id was the broken contract")
        XCTAssertEqual(spec0["token"] as? String, "tok-A")
        XCTAssertEqual(spec0["initial_seq"] as? Int, 42)

        let spec1 = try firstJSONDict(calls[1], index: 0)
        XCTAssertNotNil(spec1["host"] as? [String: Any])
        XCTAssertEqual(spec1["token"] as? String, "tok-B")
        XCTAssertNil(spec1["initial_seq"], "Zero lastSeq should be omitted")
    }

    // MARK: - openPTY (regression for treating {"pty_id":...} as bare ID)

    func testOpenPTYExtractsBarePtyIdFromJSONEnvelope() async throws {
        fake.setInnerResult("OpenPTYJSON", innerJSON: "{\"pty_id\":\"pty-abc-123\"}")
        let ptyId = try await client.openPTY(hostId: "h1", worktreeId: "wt1", cols: 100, rows: 30)
        XCTAssertEqual(ptyId, "pty-abc-123")
        XCTAssertFalse(ptyId.contains("{"))

        let calls = fake.calls(for: "OpenPTYJSON")
        XCTAssertEqual(calls.count, 1)
        XCTAssertEqual(calls[0].args.count, 2)
        let params = try firstJSONDict(calls[0], index: 1)
        XCTAssertEqual(params["worktree_id"] as? String, "wt1")
        XCTAssertEqual(params["cols"] as? Int, 100)
        XCTAssertEqual(params["rows"] as? Int, 30)
    }

    func testOpenPTYThrowsOnEmptyOrMissingPtyIdInsteadOfReturningGarbage() async {
        fake.setInnerResult("OpenPTYJSON", innerJSON: "{\"pty_id\":\"\"}")
        do {
            _ = try await client.openPTY(hostId: "h1", worktreeId: "wt1")
            XCTFail("Expected openPTY to throw when daemon returns empty pty_id")
        } catch {
            // Expected: decoding / remote error, not a bogus ptyId.
        }
    }

    // MARK: - Pairing preview & invite (regression for PairInviteResult & flat preview mismatches)

    func testParsePairingPreviewDecodesFlatGoPreviewDto() async throws {
        fake.setInnerResult(
            "ParsePairingPreviewJSON",
            innerJSON: """
            {"host_name":"Linux Host","wss_url":"wss://host:7700","cert_fingerprint_sha256":"ABCD",
             "has_direct_wss":true,"has_relay_fallback":true,"relay_url":"wss://relay.example/ws",
             "relay_route_id":"route-9","one_time_code":"SKN-1234","expires_at_unix_ms":1893456000000,"expired":true}
            """
        )
        let preview = try await client.parsePairingPreview("{\"raw\":\"bundle\"}")
        XCTAssertEqual(preview.hostName, "Linux Host")
        XCTAssertEqual(preview.wssUrl, "wss://host:7700")
        XCTAssertTrue(preview.hasDirectWSS)
        XCTAssertTrue(preview.hasRelayFallback)
        XCTAssertEqual(preview.relayUrl, "wss://relay.example/ws")
        XCTAssertEqual(preview.relayRouteId, "route-9")
        XCTAssertEqual(preview.oneTimeCode, "SKN-1234")
        XCTAssertEqual(preview.expiresAtUnixMs, 1_893_456_000_000)
        XCTAssertTrue(preview.expired, "Expired flag from backend preview must be preserved")
    }

    func testCreatePairInviteDecodesBundleAndSupportsRawPrefixFastPath() async throws {
        let inner = """
        {"schema_version":"1","host_name":"Host","wss_url":"wss://10.1.1.5:7700/ws",
         "one_time_code":"SKN-8899","expires_at":"2027-01-01T00:00:00Z"}
        """
        // Raw-string zero-escape fast path used by GomobileSwiftBridge.encodeRawStringResult.
        fake.setRawResponse("CreatePairInviteJSON", rawResponse: "\u{0001}" + inner)

        let bundle = try await client.createPairInvite(hostId: "h1")
        XCTAssertEqual(bundle.oneTimeCode, "SKN-8899")
        XCTAssertEqual(bundle.wssUrl, "wss://10.1.1.5:7700/ws")
        XCTAssertEqual(bundle.expiresAt, "2027-01-01T00:00:00Z")

        // Re-encoded JSON must itself contain wss_url / one_time_code so a peer scanning the QR
        // can pass it straight to ParsePairingPreviewJSON / RegisterPairingJSON.
        let encoded = try JSONEncoder().encode(bundle)
        let obj = try JSONSerialization.jsonObject(with: encoded) as? [String: Any]
        XCTAssertEqual(obj?["wss_url"] as? String, "wss://10.1.1.5:7700/ws")
        XCTAssertEqual(obj?["one_time_code"] as? String, "SKN-8899")
    }

    // MARK: - Params-based RPCs (ListSessions includeArchived, OpenProject name, CreateSession effort, Harness effort)

    func testListSessionsUsesParamsMethodWhenIncludingArchived() async throws {
        fake.setInnerResult("ListSessionsParamsJSON", innerJSON: "[{\"id\":\"s-arch\",\"archived\":true}]")
        fake.setInnerResult("ListSessionsJSON", innerJSON: "[]")

        let archived = try await client.listSessions(hostId: "h1", projectId: "", includeArchived: true)
        XCTAssertEqual(archived.count, 1)
        XCTAssertTrue(archived[0].archived)
        let calls = fake.calls(for: "ListSessionsParamsJSON")
        XCTAssertEqual(calls.count, 1)
        let params = try firstJSONDict(calls[0], index: 1)
        XCTAssertEqual(params["include_archived"] as? Bool, true)

        _ = try await client.listSessions(hostId: "h1", projectId: "p1")
        XCTAssertEqual(fake.calls(for: "ListSessionsJSON").count, 1)
    }

    func testOpenProjectForwardsCustomDisplayName() async throws {
        fake.setInnerResult("OpenProjectParamsJSON", innerJSON: "{\"id\":\"p1\",\"name\":\"Custom Display\"}")
        let p = try await client.openProject(hostId: "h1", rootPath: "/work/demo", name: "Custom Display")
        XCTAssertEqual(p.name, "Custom Display")
        let calls = fake.calls(for: "OpenProjectParamsJSON")
        XCTAssertEqual(calls.count, 1)
        let params = try firstJSONDict(calls[0], index: 1)
        XCTAssertEqual(params["root_path"] as? String, "/work/demo")
        XCTAssertEqual(params["name"] as? String, "Custom Display")
    }

    func testCreateSessionForwardsReasoningEffortViaParamsJSON() async throws {
        fake.setInnerResult("CreateSessionParamsJSON", innerJSON: "{\"id\":\"s1\",\"project_id\":\"p1\"}")
        _ = try await client.createSession(
            hostId: "h1", projectId: "p1", worktreeId: "wt-main", title: "",
            harness: "codex", model: "gpt-5.2", accessMode: "auto", createWorktree: false,
            reasoningEffort: "max"
        )
        let calls = fake.calls(for: "CreateSessionParamsJSON")
        XCTAssertEqual(calls.count, 1)
        let params = try firstJSONDict(calls[0], index: 1)
        XCTAssertEqual(params["reasoning_effort"] as? String, "max")
        XCTAssertEqual(params["project_id"] as? String, "p1")
        XCTAssertEqual(params["worktree_id"] as? String, "wt-main")
        XCTAssertEqual(params["create_worktree"] as? Bool, false)
    }

    func testSetSessionHarnessForwardsEffort() async throws {
        fake.setInnerResult("SetSessionHarnessParamsJSON", innerJSON: "{\"id\":\"s1\"}")
        try await client.setSessionHarness(hostId: "h1", sessionId: "s1", harness: "omp", model: "model-x", effort: "high")
        let calls = fake.calls(for: "SetSessionHarnessParamsJSON")
        XCTAssertEqual(calls.count, 1)
        let params = try firstJSONDict(calls[0], index: 1)
        XCTAssertEqual(params["session_id"] as? String, "s1")
        XCTAssertEqual(params["harness"] as? String, "omp")
        XCTAssertEqual(params["model"] as? String, "model-x")
        XCTAssertEqual(params["reasoning_effort"] as? String, "high")
    }

    // MARK: - Turn delivery, steer attachments & updatePlan send_to_agent

    func testUpdatePlanForwardsSendToAgentAndSteps() async throws {
        let steps = [
            PlanStep(id: "st1", title: "First step", status: "in_progress"),
            PlanStep(id: "st2", title: "Second step", status: "pending")
        ]
        try await client.updatePlan(hostId: "h1", sessionId: "s1", steps: steps, sendToAgent: true)
        let calls = fake.calls(for: "UpdatePlanJSON")
        XCTAssertEqual(calls.count, 1)
        let params = try firstJSONDict(calls[0], index: 1)
        XCTAssertEqual(params["send_to_agent"] as? Bool, true)
        let encodedSteps = params["steps"] as? [[String: Any]]
        XCTAssertEqual(encodedSteps?.count, 2, "Steps must be encoded as objects, never silently emptied")
    }

    func testSendTurnWithDeliveryUsesAtomicSendMessageWithAttachments() async throws {
        fake.setInnerResult("SendMessageJSON", innerJSON: "{\"client_msg_id\":\"cm-1\"}")
        let attachments = [ContextAttachment(kind: "file", path: "a.png", content: "data:image/png;base64,AAAA")]
        _ = try await client.sendTurnWithDelivery(
            hostId: "h1", sessionId: "s1", prompt: "look at this",
            attachments: attachments, delivery: ProtocolConstants.deliverySteer
        )
        let calls = fake.calls(for: "SendMessageJSON")
        XCTAssertEqual(calls.count, 1)
        let params = try firstJSONDict(calls[0], index: 1)
        XCTAssertEqual(params["delivery"] as? String, "steer")
        XCTAssertEqual(params["prompt"] as? String, "look at this")
        XCTAssertNotNil(params["client_msg_id"] as? String)
        let atts = params["attachments"] as? [[String: Any]]
        XCTAssertEqual(atts?.count, 1)
        XCTAssertEqual(atts?.first?["path"] as? String, "a.png")
    }

    func testSteerTurnForwardsAttachments() async throws {
        fake.setInnerResult("SteerTurnParamsJSON", innerJSON: "{}")
        let attachments = [ContextAttachment(kind: "file", path: "notes.txt", content: "data:text/plain;base64,aGk=")]
        _ = try await client.steerTurn(
            hostId: "h1", sessionId: "s1", turnId: "t9", instruction: "adjust plan",
            attachments: attachments
        )
        let calls = fake.calls(for: "SteerTurnParamsJSON")
        XCTAssertEqual(calls.count, 1)
        let params = try firstJSONDict(calls[0], index: 1)
        XCTAssertEqual(params["turn_id"] as? String, "t9")
        XCTAssertEqual(params["instruction"] as? String, "adjust plan")
        XCTAssertEqual((params["attachments"] as? [Any])?.count, 1)
    }

    // MARK: - Structured error envelope & localizer (no more generic code-only or raw placeholders)

    func testStructuredRpcErrorEnvelopePreservesCodeAndArgsInLocalizer() async {
        fake.setRawResponse(
            "MergeWorktreeJSON",
            rawResponse: "{\"ok\":false,\"error\":\"merge conflict\",\"error_code\":\"ERR_WORKTREE_CONFLICT\",\"error_args\":{\"branch\":\"feat/conflict-branch\"}}"
        )
        do {
            _ = try await client.mergeWorktree(
                hostId: "h1", projectId: "p1", worktreeId: "wt1",
                sourceBranch: "feat/conflict-branch", targetBranch: "main", strategy: "squash"
            )
            XCTFail("Expected mergeWorktree to throw on ok:false envelope")
        } catch {
            let spec = SkeinErrorLocalizer.fromError(error)
            if case .key(let key, _) = spec {
                XCTAssertEqual(key, SkeinStr.err_worktree_conflict, "Should map to dedicated worktree conflict key, not err_generic")
            } else {
                XCTFail("Expected localized .key UiMessageSpec for RPC error, got \(spec)")
            }
            let resolved = spec.resolve(localeTag: "en-US")
            XCTAssertTrue(resolved.contains("feat/conflict-branch"), "Branch arg must be interpolated, got: \(resolved)")
            XCTAssertFalse(resolved.contains("%1$s"))
        }
    }

    func testBridgeStyleErrorCodePrefixStillMapsToLocalizedKey() {
        struct SampleErr: Error, LocalizedError {
            var errorDescription: String? { "[ERR_WORKTREE_CONFLICT:-32005] squash merge failed with conflicts" }
        }
        let spec = SkeinErrorLocalizer.fromError(SampleErr())
        if case .key(let key, _) = spec {
            XCTAssertEqual(key, SkeinStr.err_worktree_conflict)
        } else {
            XCTFail("Expected .key for bracketed RPCError string")
        }
        XCTAssertFalse(spec.resolve(localeTag: "zh-CN").contains("%"))
    }
}
