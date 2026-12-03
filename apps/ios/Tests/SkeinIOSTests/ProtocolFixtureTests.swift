import XCTest
@testable import SkeinIOS

final class ProtocolFixtureTests: XCTestCase {
    private var fixturesDir: URL {
        // apps/ios/Tests/SkeinIOSTests/ProtocolFixtureTests.swift -> repo root
        URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .appendingPathComponent("protocol/fixtures", isDirectory: true)
    }

    private func loadFixtureData(_ name: String) throws -> Data {
        let url = fixturesDir.appendingPathComponent(name)
        XCTAssertTrue(FileManager.default.fileExists(atPath: url.path), "Missing fixture at \(url.path)")
        return try Data(contentsOf: url)
    }

    func testDecodePairingBundleFixtureAndShortCodeHint() throws {
        let data = try loadFixtureData("pairing_bundle.json")
        let bundle = try SkeinJSONDecoder.make().decode(PairingBundle.self, from: data)

        XCTAssertEqual(bundle.schemaVersion, "v1")
        XCTAssertEqual(bundle.hostName, "lab-gpu-01")
        XCTAssertEqual(bundle.wssURL, "wss://100.84.12.9:49280/ws")
        XCTAssertEqual(
            bundle.certFingerprintSHA256,
            "sha256:8f434346648f6b96df89dda901c5176b10a6d83961dd3c1ac88b59b2dc327aa4"
        )
        XCTAssertEqual(bundle.relay?.relayURL, "wss://relay.skein.example.net/v1/route")
        XCTAssertEqual(bundle.relay?.routeID, "rt_9f82b1c4d5e6a708192a3b4c")
        XCTAssertEqual(bundle.oneTimeCode, "SKN-9482-7310")

        let rawString = try XCTUnwrap(String(data: data, encoding: .utf8))
        guard case .valid(let preview) = PairingPreview.parse(rawString) else {
            return XCTFail("Expected valid PairingPreview from fixture")
        }
        XCTAssertTrue(preview.supportsDirectWSS)
        XCTAssertTrue(preview.supportsRelayFallback)

        guard case .shortCodeHint(let code) = PairingPreview.parse("SKN-9482-7310") else {
            return XCTFail("Expected shortCodeHint for SKN- prefix")
        }
        XCTAssertEqual(code, "SKN-9482-7310")
    }

    func testDecodeEventsStreamFixtureAndProjectSnapshot() throws {
        let data = try loadFixtureData("events_stream.json")
        let envelopes = try SkeinJSONDecoder.make().decode([EventEnvelope].self, from: data)

        XCTAssertEqual(envelopes.count, 4)
        XCTAssertEqual(envelopes.map(\.seq), [101, 102, 103, 104])
        XCTAssertEqual(envelopes.map(\.type), [.turnStarted, .thoughtDelta, .workLogEntry, .approvalRequested])

        let turnStarted = try envelopes[0].decodePayload(TurnStartedPayload.self)
        XCTAssertEqual(turnStarted.turnID, "turn-01")
        XCTAssertEqual(turnStarted.attachments?.count, 2)

        let thought = try envelopes[1].decodePayload(ThoughtDeltaPayload.self)
        XCTAssertEqual(thought.thoughtID, "th-01")
        XCTAssertEqual(thought.durationMs, 1400)
        XCTAssertEqual(thought.completed, true)

        let workLog = try envelopes[2].decodePayload(WorkLogEntry.self)
        XCTAssertEqual(workLog.entryID, "wl-01")
        XCTAssertEqual(workLog.additions, 138)
        XCTAssertEqual(workLog.deletions, 7)

        let approval = try envelopes[3].decodePayload(ApprovalRequest.self)
        XCTAssertEqual(approval.approvalID, "appr-01")
        XCTAssertEqual(approval.kind, .command)
        XCTAssertEqual(approval.reasonCode, "EXEC_OUTSIDE_SANDBOX")
        XCTAssertEqual(approval.options, [.approveOnce, .approveSession, .deny])

        var snapshot = StateSnapshot.empty
        for env in envelopes {
            snapshot.apply(envelope: env, hostID: "host-lab")
        }

        let timeline = try XCTUnwrap(snapshot.timelines["sess-ssh-pinning"])
        XCTAssertEqual(timeline.messages.count, 1)
        XCTAssertEqual(timeline.thoughts.count, 1)
        XCTAssertEqual(timeline.workLog.count, 1)
        XCTAssertEqual(snapshot.allApprovals.count, 1)
        XCTAssertEqual(snapshot.sessions["sess-ssh-pinning"]?.status, .waitingApproval)
        XCTAssertEqual(snapshot.sessions["sess-ssh-pinning"]?.unreadApprovals, 1)
    }

    func testDecodeErrorI18nFixtureAndLocalize() throws {
        let data = try loadFixtureData("error_i18n.json")
        let envelope = try SkeinJSONDecoder.make().decode(JSONRPCErrorEnvelope.self, from: data)

        XCTAssertEqual(envelope.jsonrpc, "2.0")
        XCTAssertEqual(envelope.id, .int(7))
        XCTAssertEqual(envelope.error.code, -32003)
        XCTAssertEqual(envelope.error.errorCode, .certFingerprintMismatch)
        XCTAssertEqual(envelope.error.argString("host_id"), "devbox-lab")

        let enFormatted = L10n.formatRPCError(envelope.error, preference: .enUS)
        XCTAssertTrue(enFormatted.contains("devbox-lab"))
        XCTAssertFalse(enFormatted.contains("{host}"))
        XCTAssertFalse(enFormatted.contains("{expected}"))
        XCTAssertFalse(enFormatted.contains("{actual}"))

        let zhFormatted = L10n.formatRPCError(envelope.error, preference: .zhCN)
        XCTAssertTrue(zhFormatted.contains("devbox-lab"))
        XCTAssertFalse(zhFormatted.contains("{host}"))
        XCTAssertFalse(zhFormatted.contains("{expected}"))
        XCTAssertFalse(zhFormatted.contains("{actual}"))
    }

    func testDecodeHandshakeFixture() throws {
        struct HandshakeFixture: Decodable {
            struct RequestFrame: Decodable {
                let jsonrpc: String
                let id: JSONRPCID
                let method: String
                let params: AuthHandshakeRequest
            }
            let request: RequestFrame
            let response: JSONRPCResultEnvelope<AuthHandshakeResponse>
        }

        let data = try loadFixtureData("handshake.json")
        let fixture = try SkeinJSONDecoder.make().decode(HandshakeFixture.self, from: data)

        XCTAssertEqual(fixture.request.method, "auth.handshake")
        XCTAssertEqual(fixture.request.params.afterSeq, 42)
        XCTAssertEqual(fixture.response.result.hostID, "host-local")
        XCTAssertEqual(fixture.response.result.currentSeq, 48)
        XCTAssertTrue(fixture.response.result.zeroTelemetry)

        let harnesses = try XCTUnwrap(fixture.response.result.harnesses)
        XCTAssertEqual(harnesses.count, 4)
        let opencode = try XCTUnwrap(harnesses.first { $0.kind == .opencode })
        XCTAssertFalse(opencode.capabilities.canSteer)
        XCTAssertTrue(opencode.capabilities.supportsCancel)

        let agy = try XCTUnwrap(harnesses.first { $0.kind == .agy })
        XCTAssertTrue(agy.capabilities.canSteer)
        XCTAssertFalse(agy.capabilities.canFork)
    }

    func testISO8601DateParsingWithAndWithoutFractionalSeconds() throws {
        struct DateBox: Decodable {
            let plain: Date
            let fractional: Date
            let offset: Date
        }

        let json = """
        {
          "plain": "2026-12-03T04:00:00Z",
          "fractional": "2026-12-03T04:00:00.123456Z",
          "offset": "2026-12-03T12:00:00.500+08:00"
        }
        """
        let data = Data(json.utf8)
        let box = try SkeinJSONDecoder.make().decode(DateBox.self, from: data)

        XCTAssertEqual(Int(box.plain.timeIntervalSince1970), Int(box.fractional.timeIntervalSince1970))
        XCTAssertEqual(box.offset.timeIntervalSince1970, box.plain.timeIntervalSince1970 + 0.5, accuracy: 0.01)
    }

    func testNullGoSlicesDecodeSafelyInTimelineAndSnapshot() throws {
        let json = """
        {
          "hosts": null,
          "projects": null,
          "worktrees": null,
          "sessions": null,
          "timelines": {
            "sess-1": {
              "session_id": "sess-1",
              "messages": null,
              "thoughts": null,
              "work_log": null,
              "tool_calls": null,
              "optimistic": null
            }
          },
          "diffs": null,
          "plans": null,
          "approvals": null
        }
        """
        let snapshot = try SkeinJSONDecoder.make().decode(StateSnapshot.self, from: Data(json.utf8))
        XCTAssertTrue(snapshot.hosts.isEmpty)
        XCTAssertEqual(snapshot.timelines["sess-1"]?.messages.count, 0)
        XCTAssertEqual(snapshot.timelines["sess-1"]?.optimistic.count, 0)
    }

    func testAllErrorCodesLocalizeInEnglishAndChinese() {
        let codes: [SkeinErrorCode] = [
            .parseError, .invalidRequest, .methodNotFound, .invalidParams, .internalError,
            .unauthorized, .pairingExpired, .pairingInvalidCode, .certFingerprintMismatch,
            .relayUnreachable, .relayRouteNotFound, .relayE2EEAuthFailed,
            .projectNotFound, .worktreeNotFound, .worktreeConflict, .worktreeDirty,
            .sessionNotFound, .sessionBusy, .harnessUnavailable, .capabilityUnsupported,
            .approvalNotFound, .approvalExpired, .antigravityPrintBlocked
        ]

        for code in codes {
            let err = RPCError(
                code: -32000,
                errorCode: code,
                message: "debug",
                args: [
                    "host": .string("lab-01"),
                    "expected": .string("sha256:aaa"),
                    "actual": .string("sha256:bbb"),
                    "attemptsLeft": .int(2),
                    "branch": .string("feat/tls"),
                    "path": .string("/srv/wt"),
                    "sessionId": .string("sess-1"),
                    "relayUrl": .string("wss://relay.example"),
                    "routeId": .string("rt_1"),
                    "projectId": .string("proj-1"),
                    "worktreeId": .string("wt-1"),
                    "approvalId": .string("appr-1"),
                    "harness": .string("agy"),
                    "capability": .string("can_steer")
                ]
            )
            let en = L10n.formatRPCError(err, preference: .enUS)
            let zh = L10n.formatRPCError(err, preference: .zhCN)
            XCTAssertNotEqual(en, code.rawValue, "Missing English localization for \(code.rawValue)")
            XCTAssertNotEqual(zh, code.rawValue, "Missing Chinese localization for \(code.rawValue)")
            XCTAssertFalse(en.contains("{"), "Unresolved placeholder in en for \(code.rawValue): \(en)")
            XCTAssertFalse(zh.contains("{"), "Unresolved placeholder in zh for \(code.rawValue): \(zh)")
        }
    }
}
