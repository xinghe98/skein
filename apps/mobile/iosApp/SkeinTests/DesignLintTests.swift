import Foundation
import XCTest
@testable import SkeinApp

final class DesignLintTests: XCTestCase {
    private let forbiddenArchitectureTokens: [String] = [
        "SkeinShared",
        "MainViewControllerKt",
        "WKWebView",
        "UIWebView",
        "import WebKit",
        "internal/vim",
        "internal/plugin",
        "github.com/egoist/mygo"
    ]

    private let forbiddenRawColorTokens: [String] = [
        "Color.white",
        "Color.black",
        "Color.red",
        "Color.green",
        "Color.blue",
        "Color.gray",
        "Color.orange",
        "Color.yellow",
        "Color.purple",
        "Color.pink",
        "UIColor.",
        "Color(red:",
        "Color(hex:",
        "Color(hue:",
        "Color(.sRGB,",
        ".foregroundStyle(.white",
        ".foregroundStyle(.black",
        ".foregroundColor(.white",
        ".foregroundColor(.black"
    ]

    private let forbiddenTelemetryTerms: [String] = [
        "zero telemetry",
        "zero-telemetry",
        "0 telemetry",
        "no telemetry",
        "零遥测",
        "无遥测"
    ]

    private let forbiddenCoreLibraryTerms: [String] = [
        "MyGo",
        "Direct3D",
        "D3D11",
        "Ghostty",
        "Lualine",
        "folke/",
        "alma-relay",
        "KMP",
        "Go Mobile",
        "XCFramework",
        "gomobile",
        "ZXing",
        "AVFoundation"
    ]

    private func locateSkeinAppDirectory() throws -> URL {
        // apps/mobile/iosApp/SkeinTests/DesignLintTests.swift -> apps/mobile/iosApp/SkeinApp
        let testsDir = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        let iosAppDir = testsDir.deletingLastPathComponent()
        let skeinAppDir = iosAppDir.appendingPathComponent("SkeinApp", isDirectory: true)
        guard FileManager.default.fileExists(atPath: skeinAppDir.path) else {
            throw NSError(
                domain: "DesignLintTests",
                code: 1,
                userInfo: [NSLocalizedDescriptionKey: "Could not locate SkeinApp at \(skeinAppDir.path)"]
            )
        }
        return skeinAppDir
    }

    private func collectSwiftFiles(under root: URL) -> [URL] {
        guard let enumerator = FileManager.default.enumerator(
            at: root,
            includingPropertiesForKeys: [.isRegularFileKey],
            options: [.skipsHiddenFiles]
        ) else {
            return []
        }

        var files: [URL] = []
        for case let url as URL in enumerator {
            let path = url.path
            if url.pathExtension != "swift" { continue }
            if path.contains("/Generated/") { continue }
            if url.lastPathComponent == "SkeinWidgetColorsGen.swift" { continue }
            files.append(url)
        }
        return files.sorted { $0.path < $1.path }
    }

    private func stripInlineComment(_ line: String) -> String {
        guard let range = line.range(of: "//") else { return line }
        return String(line[..<range.lowerBound])
    }

    private func auditSwiftSource(
        relPath: String,
        content: String,
        exemptRawColor: Bool
    ) -> [String] {
        var violations: [String] = []
        let lines = content.components(separatedBy: .newlines)
        var inBlockComment = false

        for (idx, rawLine) in lines.enumerated() {
            let lineNo = idx + 1
            let trimmed = rawLine.trimmingCharacters(in: .whitespaces)

            if inBlockComment {
                if trimmed.contains("*/") { inBlockComment = false }
                continue
            }
            if trimmed.hasPrefix("/*") {
                if !trimmed.contains("*/") { inBlockComment = true }
                continue
            }
            if trimmed.isEmpty || trimmed.hasPrefix("//") || trimmed.hasPrefix("*") {
                continue
            }

            let code = stripInlineComment(rawLine)
            if code.trimmingCharacters(in: .whitespaces).isEmpty { continue }

            for token in forbiddenArchitectureTokens where code.contains(token) {
                violations.append("\(relPath):\(lineNo): forbidden architecture token '\(token)'")
            }

            if !exemptRawColor && !rawLine.contains("design-lint:allow") {
                for colorToken in forbiddenRawColorTokens where code.contains(colorToken) {
                    violations.append("\(relPath):\(lineNo): forbidden raw color token '\(colorToken)'")
                }
            }
        }
        return violations
    }

    func testPureNativeSwiftAppHasZeroForbiddenArchitectureOrRawColorTokens() throws {
        let root = try locateSkeinAppDirectory()
        let widgetRoot = root.deletingLastPathComponent().appendingPathComponent("SkeinLiveActivityWidget", isDirectory: true)
        let appFiles = collectSwiftFiles(under: root)
        let widgetFiles = FileManager.default.fileExists(atPath: widgetRoot.path)
            ? collectSwiftFiles(under: widgetRoot)
            : []
        XCTAssertGreaterThanOrEqual(appFiles.count, 5, "Expected production Swift files in \(root.path)")

        var violations: [String] = []

        for fileURL in appFiles {
            let content = try String(contentsOf: fileURL, encoding: .utf8)
            let relName = fileURL.path.replacingOccurrences(of: root.path + "/", with: "")
            let isThemeLayer = relName.hasPrefix("Core/Theme/")
            violations.append(contentsOf: auditSwiftSource(
                relPath: relName,
                content: content,
                exemptRawColor: isThemeLayer
            ))
        }

        for fileURL in widgetFiles {
            let content = try String(contentsOf: fileURL, encoding: .utf8)
            let relName = "SkeinLiveActivityWidget/" + fileURL.path.replacingOccurrences(of: widgetRoot.path + "/", with: "")
            violations.append(contentsOf: auditSwiftSource(
                relPath: relName,
                content: content,
                exemptRawColor: false
            ))
        }

        XCTAssertTrue(
            violations.isEmpty,
            "Found design-lint violations:\n\(violations.joined(separator: "\n"))"
        )
    }

    func testStringCatalogsContainZeroBannedTelemetryWords() {
        var violations: [String] = []

        for (locale, catalog) in [("en-US", SkeinStringCatalog.enUs), ("zh-CN", SkeinStringCatalog.zhCn)] {
            for (key, value) in catalog {
                let lower = value.lowercased()
                for term in forbiddenTelemetryTerms where lower.contains(term.lowercased()) {
                    violations.append("\(locale).\(key): contains banned telemetry term '\(term)' in \"\(value)\"")
                }
                for term in forbiddenCoreLibraryTerms where lower.contains(term.lowercased()) {
                    violations.append("\(locale).\(key): contains forbidden core stack term '\(term)' in \"\(value)\"")
                }
            }
        }

        XCTAssertTrue(
            violations.isEmpty,
            "Found banned telemetry or core stack copy:\n\(violations.joined(separator: "\n"))"
        )
    }

    func testDesignLintSelfCheck() {
        let sample = """
        let ok = palette.text
        let okAllowed = Color.white // design-lint:allow
        let bad1 = Color.white
        let bad2 = Color(red: 1, green: 0, blue: 0)
        let bad3 = Color(.sRGB, red: 0.1, green: 0.2, blue: 0.3, opacity: 1)
        let bad4 = Text("x").foregroundStyle(.white)
        let badArch = WKWebView()
        """
        let uiViolations = auditSwiftSource(relPath: "UI/Sample.swift", content: sample, exemptRawColor: false)
        XCTAssertEqual(uiViolations.count, 5, "Expected 4 raw colors + 1 arch violation, got \(uiViolations)")

        let themeViolations = auditSwiftSource(relPath: "Core/Theme/SkeinTheme.swift", content: sample, exemptRawColor: true)
        XCTAssertEqual(themeViolations.count, 1, "Core/Theme should exempt raw colors but still block WKWebView, got \(themeViolations)")
    }
}
