import XCTest
@testable import SkeinApp

final class SkeinFoundationSmokeTests: XCTestCase {
    func testPeerXmlParsingAndQueuedPreview() {
        let xml = """
        <skein_peer_message id="msg_1" from="sess_a" from_harness="codex" from_branch="feat/auth" kind="handoff" hop_depth="1">
        Auth refactor is ready for review.
        <artifacts>internal/auth.go, pkg/protocol/auth.go</artifacts>
        <reply_hint>Reply via peer.send</reply_hint>
        </skein_peer_message>
        """
        XCTAssertTrue(isLikelyPeerTurnPrompt(xml))
        let parsed = parsePeerTurnPrompt(xml, steered: false)
        XCTAssertNotNil(parsed)
        XCTAssertEqual(parsed?.messageId, "msg_1")
        XCTAssertEqual(parsed?.fromHarness, "codex")
        XCTAssertEqual(parsed?.fromBranch, "feat/auth")
        XCTAssertEqual(parsed?.kind, ProtocolConstants.peerMsgHandoff)
        XCTAssertEqual(parsed?.artifacts, ["internal/auth.go", "pkg/protocol/auth.go"])
        XCTAssertEqual(parsed?.body, "Auth refactor is ready for review.")

        let preview = formatQueuedTurnPreview(xml)
        XCTAssertFalse(preview.contains("<skein_"))
        XCTAssertEqual(preview, "[Codex · feat/auth] Auth refactor is ready for review.")

        let overlap = "[skein peer overlap] Touched shared file."
        XCTAssertEqual(formatQueuedTurnPreview(overlap), "[overlap] Touched shared file.")

        XCTAssertNil(parsePeerTurnPrompt("Fix the scroll bounce in timeline"))
    }

    func testSubagentCompletedAndWatchTriggeredParsing() {
        let subXml = """
        <skein_subagent_completed child_session_id="sess_child" role="reviewer" harness="omp" status="completed">
        <title>Code Review</title>
        <final_reply>Looks good to merge.</final_reply>
        </skein_subagent_completed>
        """
        let sub = parsePeerTurnPrompt(subXml)
        XCTAssertNotNil(sub)
        XCTAssertEqual(sub?.fromSessionId, "sess_child")
        XCTAssertEqual(sub?.fromHarness, "omp")
        XCTAssertEqual(sub?.kind, ProtocolConstants.peerMsgHandoff)
        XCTAssertFalse(formatQueuedTurnPreview(subXml).contains("<skein_"))

        let watchXml = """
        <skein_peer_watch_triggered watch_id="w1" target="sess_b" reason="reply">
        <reply from="sess_b" id="r1">Streaming fix complete.</reply>
        </skein_peer_watch_triggered>
        """
        let watch = parsePeerTurnPrompt(watchXml)
        XCTAssertNotNil(watch)
        XCTAssertEqual(watch?.kind, ProtocolConstants.peerMsgAnswer)
        XCTAssertEqual(formatQueuedTurnPreview(watchXml), "[sess_b] Streaming fix complete.")
    }

    func testSyncProgressPercent() {
        XCTAssertNil(calculateSyncProgressPercent(localSeq: 10, targetSeq: 0))
        XCTAssertEqual(calculateSyncProgressPercent(localSeq: 0, targetSeq: 100), 0)
        XCTAssertEqual(calculateSyncProgressPercent(localSeq: 50, targetSeq: 100), 50)
        XCTAssertEqual(calculateSyncProgressPercent(localSeq: 999, targetSeq: 1000), 99)
        XCTAssertEqual(calculateSyncProgressPercent(localSeq: 100, targetSeq: 100), 100)
        XCTAssertEqual(calculateSyncProgressPercent(localSeq: 150, targetSeq: 100), 100)
    }

    func testWcagContrastRatio() throws {
        let bw = SkeinWcag.contrastRatio(hexA: "#000000", hexB: "#FFFFFF")
        XCTAssertEqual(bw, 21.0, accuracy: 0.01)

        let same = SkeinWcag.contrastRatio(hexA: "#161618", hexB: "#161618")
        XCTAssertEqual(same, 1.0, accuracy: 0.001)

        // Skein Dark text on background from the actual palette tokens must pass WCAG AA (>= 4.5).
        let darkText = try XCTUnwrap(SkeinWidgetPalette.skeinDark.hexByRole["text"])
        let darkBg = try XCTUnwrap(SkeinWidgetPalette.skeinDark.hexByRole["background"])
        let darkRatio = SkeinWcag.contrastRatio(hexA: darkText, hexB: darkBg)
        XCTAssertGreaterThanOrEqual(darkRatio, 4.5)
    }
}
