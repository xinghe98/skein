import Foundation
import XCTest
@testable import SkeinApp

final class ProtocolModelTests: XCTestCase {
    private struct IntProbe: Decodable {
        let a: Int
        let b: Int64
        private enum Keys: String, CodingKey { case a, b }
        init(from decoder: Decoder) throws {
            let c = try decoder.container(keyedBy: Keys.self)
            a = c.decodeInt(.a)
            b = c.decodeInt64(.b)
        }
    }

    // MARK: - decodeInt / decodeInt64 overflow safety (must never trap)

    func testDecodeIntOverflowDoesNotTrapAndReturnsDefault() throws {
        let payloads = [
            "{\"a\":10000000000000000000,\"b\":10000000000000000000}", // 1e19 > Int64.max
            "{\"a\":1e300,\"b\":-1e300}",                            // huge finite doubles
            "{\"a\":-10000000000000000000,\"b\":-10000000000000000000}" // < Int64.min
        ]
        for json in payloads {
            let decoded = try JSONDecoder().decode(IntProbe.self, from: Data(json.utf8))
            XCTAssertEqual(decoded.a, 0, "Out-of-range Int must fall back to default 0, got \(decoded.a)")
            XCTAssertEqual(decoded.b, 0, "Out-of-range Int64 must fall back to default 0, got \(decoded.b)")
        }

        let normal = try JSONDecoder().decode(IntProbe.self, from: Data("{\"a\":42,\"b\":9007199254740993}".utf8))
        XCTAssertEqual(normal.a, 42)
        XCTAssertEqual(normal.b, 9_007_199_254_740_993)
    }

    // MARK: - JSONValue precision round-trip

    func testJSONValuePreservesLargeInt64IDs() throws {
        let input = "{\"task_id\":9007199254740993,\"ratio\":0.25}"
        let v = try JSONDecoder().decode(JSONValue.self, from: Data(input.utf8))
        let roundTripped = v.toJSONString()
        XCTAssertTrue(roundTripped.contains("9007199254740993"), "Large 64-bit integer lost precision: \(roundTripped)")
        XCTAssertFalse(roundTripped.contains("9007199254740992"))
    }

    // MARK: - Approval chronological sort (RFC3339 fractional seconds)

    func testAllApprovalsSortsByRealTimeNotStringOrder() {
        let earlier = ApprovalRequest(approvalId: "earlier", sessionId: "s1", createdAt: "2026-12-31T12:00:00Z")
        let laterHalfSec = ApprovalRequest(approvalId: "later-half", sessionId: "s1", createdAt: "2026-12-31T12:00:00.5Z")
        let tzLater = ApprovalRequest(approvalId: "tz-later", sessionId: "s2", createdAt: "2026-12-31T20:00:01+08:00") // 12:00:01Z
        var snap = StateSnapshot()
        snap.approvals = ["s1": [laterHalfSec, earlier], "s2": [tzLater]]
        let orderedIds = snap.allApprovals().map(\.approvalId)
        XCTAssertEqual(orderedIds, ["earlier", "later-half", "tz-later"], "Approvals must be sorted by real time ascending")
    }

    // MARK: - Unified diff parsing (hunk line budget)

    func testParseUnifiedPatchDoesNotSwallowNextBareFileHeader() {
        let patch = """
        --- a/one.swift
        +++ b/one.swift
        @@ -1 +1 @@
        -oldOne
        +newOne
        --- a/two.swift
        +++ b/two.swift
        @@ -1 +1 @@
        -oldTwo
        +newTwo
        """
        let files = parseUnifiedPatch(patch)
        XCTAssertEqual(files.count, 2, "Bare two-file patch must produce 2 files, got \(files.map(\.path))")
        XCTAssertEqual(files.first?.path, "one.swift")
        XCTAssertEqual(files.last?.path, "two.swift")
        for f in files {
            XCTAssertEqual(f.additions, 1)
            XCTAssertEqual(f.deletions, 1)
            for h in f.hunks {
                XCTAssertFalse(h.lines.contains(where: { $0.text.contains("a/two.swift") || $0.text.contains("b/two.swift") }),
                               "File header leaked into hunk lines: \(h.lines.map(\.text))")
            }
        }
    }

    func testParseUnifiedPatchIgnoresTrailerMetadataAfterHunkBudget() {
        let patch = """
        diff --git a/sub b/sub
        @@ -1,2 +1,2 @@
         context
        -old
        +new
        Submodule abc123..def456 updated
        """
        let files = parseUnifiedPatch(patch)
        XCTAssertEqual(files.count, 1)
        let lines = files[0].hunks.flatMap(\.lines)
        XCTAssertFalse(lines.contains(where: { $0.text.contains("Submodule abc") }),
                       "Trailer metadata after hunk budget must not become context lines")
        XCTAssertEqual(files[0].additions, 1)
        XCTAssertEqual(files[0].deletions, 1)
    }

    // MARK: - Diff ordering & classification parity with Layer 1

    func testOrderDiffFilesClassifiesTestsAndMinifiedAsMutedAndAlphaKeepsImportance() {
        let stats = [
            DiffFileStat(path: "static/app.min.js"),
            DiffFileStat(path: "Sources/foo_test.go"),
            DiffFileStat(path: "Sources/main.go"),
            DiffFileStat(path: "README.md")
        ]
        let smart = orderDiffFilesForWorkspace(stats, mode: ProtocolConstants.diffOrderSmart, workspaceKind: ProtocolConstants.workspaceKindGit)
        guard let mainIdx = smart.firstIndex(where: { $0.stat.path == "Sources/main.go" }),
              let minIdx = smart.firstIndex(where: { $0.stat.path == "static/app.min.js" }) else {
            XCTFail("Expected all input paths in ordered result")
            return
        }
        XCTAssertLessThan(mainIdx, minIdx, "Production source should rank ahead of minified asset in Smart mode")
        XCTAssertNotEqual(smart.first(where: { $0.stat.path == "Sources/foo_test.go" })?.importance, ProtocolConstants.diffImportanceCore,
                          "Test files must not be classified as Core importance")

        let alpha = orderDiffFilesForWorkspace(stats, mode: ProtocolConstants.diffOrderAlpha, workspaceKind: ProtocolConstants.workspaceKindGit)
        for item in alpha where item.stat.path == "Sources/foo_test.go" || item.stat.path == "static/app.min.js" {
            XCTAssertEqual(item.importance, smart.first(where: { $0.stat.path == item.stat.path })?.importance,
                           "Alpha sort must preserve classified importance instead of forcing Core")
        }
    }

    // MARK: - Markdown outline fence / Setext / slug

    func testExtractMarkdownOutlineHandlesMixedFencesSetextAndUnicodeSlug() {
        let md = """
        Setext Title
        ============

        ~~~text
        ```
        # inside code comment
        ~~~
        ### 한국어 제목
        """
        let outline = extractMarkdownOutline(md)
        XCTAssertTrue(outline.contains(where: { $0.title == "Setext Title" && $0.level == 1 }), "Setext H1 missing: \(outline)")
        XCTAssertFalse(outline.contains(where: { $0.title.contains("inside code comment") }),
                       "Line inside unclosed ~~~ fence must not become heading: \(outline.map(\.title))")
        let korean = outline.first(where: { $0.title.contains("한국어") })
        XCTAssertNotNil(korean)
        if let slug = korean?.slug {
            XCTAssertFalse(slug.isEmpty || slug == "-", "Non-Han script slug should preserve letters: \(slug)")
            XCTAssertTrue(slug.unicodeScalars.contains { CharacterSet.letters.contains($0) }, "Slug lost non-ASCII letters: \(slug)")
        }
    }

    func testExtractMarkdownOutlineStripsInlineMarkdownFromTitle() {
        let outline = extractMarkdownOutline("## Title `code` and **bold**")
        XCTAssertTrue(outline.contains(where: { !$0.title.contains("`") && !$0.title.contains("*") }),
                      "Title kept raw markdown delimiters: \(outline.map(\.title))")
    }

    // MARK: - Auto title parity with Go session_title.go

    func testDeriveInitialSessionTitleStripsMarkdownAndUsesCorrectPlaceholders() {
        let t = deriveInitialSessionTitle(prompt: "## Fix **crash** in `router.go`\n\nDetails: one two three", localeTag: "en-US")
        XCTAssertFalse(t.contains("##") || t.contains("**") || t.contains("`") || t.contains("Details:"), "Dirty title: \(t)")
        XCTAssertTrue(t.contains("Fix crash in router.go"), "Expected clean first line title, got: \(t)")

        let attTitle = deriveInitialSessionTitle(
            prompt: "",
            attachments: [
                ContextAttachment(kind: "role", path: "role-prompt.txt"),
                ContextAttachment(kind: "file", path: "main.swift")
            ],
            localeTag: "en-US"
        )
        XCTAssertTrue(attTitle.contains("main.swift"), "Should pick real file attachment over role attachment: \(attTitle)")
        XCTAssertFalse(attTitle.contains("role-prompt.txt"))
        XCTAssertTrue(attTitle.hasPrefix("Inspect"), "English attachment title should use Inspect prefix: \(attTitle)")

        let zhFallback = deriveInitialSessionTitle(prompt: "", attachments: [], localeTag: "zh-CN")
        XCTAssertEqual(zhFallback, "新建会话", "Fallback zh title must match Go DefaultTitleZhCN / placeholder list")
    }

    // MARK: - Relative age buckets & catalog formatting

    func testFormatRelativeAgeBucketsMatchLayerOneAndCatalog() {
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        func iso(_ secondsAgo: TimeInterval) -> String {
            let f = ISO8601DateFormatter()
            return f.string(from: now.addingTimeInterval(-secondsAgo))
        }

        XCTAssertEqual(formatRelativeAge(from: iso(10), now: now, localeTag: "en-US"), "10s ago")
        XCTAssertEqual(formatRelativeAge(from: iso(50), now: now, localeTag: "en-US"), "50s ago")
        XCTAssertEqual(formatRelativeAge(from: iso(50), now: now, localeTag: "zh-CN"), "50s前")
        XCTAssertEqual(formatRelativeAge(from: iso(600), now: now, localeTag: "en-US"), "10m ago")
        XCTAssertEqual(formatRelativeAge(from: iso(3 * 3600), now: now, localeTag: "en-US"), "3h ago")
        XCTAssertEqual(formatRelativeAge(from: iso(40 * 86_400), now: now, localeTag: "en-US"), "40d ago")
        XCTAssertEqual(formatRelativeAge(from: "0001-01-01T00:00:00Z", now: now, localeTag: "en-US"), "",
                       "Zero time should render empty rather than huge month counts")
    }

    // MARK: - Peer %q attribute unescaping

    func testParsePeerTurnPromptUnescapesQuotedBackslashAttributes() {
        let raw = #"<skein_peer_message id="m1" from="s2" from_title="He said \"hi\" at C:\\work">body</skein_peer_message>"#
        if let parsed = parsePeerTurnPrompt(raw) {
            XCTAssertEqual(parsed.fromTitle, "He said \"hi\" at C:\\work")
        } else {
            XCTFail("Expected parsePeerTurnPrompt to parse well-formed peer message tag")
        }
    }
}
