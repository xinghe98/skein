import XCTest
@testable import SkeinApp

final class StringsCatalogTests: XCTestCase {
    func testEnUsAndZhCnHaveIdenticalKeySetsAndNonEmptyValues() {
        let en = SkeinStringCatalog.enUs
        let zh = SkeinStringCatalog.zhCn

        let enKeys = Set(en.keys)
        let zhKeys = Set(zh.keys)
        let missingInZh = enKeys.subtracting(zhKeys).sorted()
        let missingInEn = zhKeys.subtracting(enKeys).sorted()

        XCTAssertTrue(missingInZh.isEmpty, "Keys missing in zh-CN: \(missingInZh)")
        XCTAssertTrue(missingInEn.isEmpty, "Keys missing in en-US: \(missingInEn)")
        XCTAssertEqual(enKeys, zhKeys)
        XCTAssertFalse(en.isEmpty)

        let emptyEn = en.filter { $0.value.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }.map(\.key).sorted()
        let emptyZh = zh.filter { $0.value.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }.map(\.key).sorted()
        XCTAssertTrue(emptyEn.isEmpty, "Empty en-US values: \(emptyEn)")
        XCTAssertTrue(emptyZh.isEmpty, "Empty zh-CN values: \(emptyZh)")
    }

    func testFormatTemplateSupportsPositionalSequentialBracesAndPercentEscape() {
        XCTAssertEqual(
            SkeinStringCatalog.formatTemplate("Step %1$d of %2$s", [2, "5"]),
            "Step 2 of 5"
        )
        XCTAssertEqual(
            SkeinStringCatalog.formatTemplate("Reordered %2$s -> %1$d", [7, "alpha"]),
            "Reordered alpha -> 7"
        )
        XCTAssertEqual(
            SkeinStringCatalog.formatTemplate("Hello %s (%d)", ["Skein", 3]),
            "Hello Skein (3)"
        )
        XCTAssertEqual(
            SkeinStringCatalog.formatTemplate("Token {0} ready ({1})", ["SKN-1234", "5m"]),
            "Token SKN-1234 ready (5m)"
        )
        XCTAssertEqual(
            SkeinStringCatalog.formatTemplate("Remaining %1$s%%", ["42"]),
            "Remaining 42%"
        )
        XCTAssertEqual(
            SkeinStringCatalog.formatTemplate("100%% complete", []),
            "100% complete"
        )
    }

    func testSkeinTrWithArgsFormatsPercentAndZeroArgUnescapes() {
        XCTAssertEqual(skeinTr("en-US", SkeinStr.usage_kpi_cache_rate, 50), "Cache 50%")
        XCTAssertEqual(skeinTr("zh-CN", SkeinStr.usage_kpi_cache_rate, 50), "缓存命中 50%")
        XCTAssertEqual(SkeinStringCatalog.formatTemplate("100%% complete", []), "100% complete")
    }

    func testKnownProtocolErrorCodesResolveToLocalizedKeysWithoutLeftoverPlaceholders() {
        let codes: [String] = [
            ProtocolConstants.ERR_UNAUTHORIZED,
            ProtocolConstants.ERR_PAIRING_EXPIRED,
            ProtocolConstants.ERR_PAIRING_INVALID_CODE,
            ProtocolConstants.ERR_CERT_FINGERPRINT_MISMATCH,
            ProtocolConstants.ERR_RELAY_UNREACHABLE,
            ProtocolConstants.ERR_RELAY_ROUTE_NOT_FOUND,
            ProtocolConstants.ERR_RELAY_E2EE_AUTH_FAILED,
            ProtocolConstants.ERR_PROJECT_NOT_FOUND,
            ProtocolConstants.ERR_WORKTREE_NOT_FOUND,
            ProtocolConstants.ERR_WORKTREE_CONFLICT,
            ProtocolConstants.ERR_WORKTREE_DIRTY,
            ProtocolConstants.ERR_SESSION_NOT_FOUND,
            ProtocolConstants.ERR_SESSION_BUSY,
            ProtocolConstants.ERR_HARNESS_UNAVAILABLE,
            ProtocolConstants.ERR_CAPABILITY_UNSUPPORTED,
            ProtocolConstants.ERR_APPROVAL_EXPIRED,
            ProtocolConstants.ERR_APPROVAL_NOT_FOUND,
            ProtocolConstants.ERR_ANTIGRAVITY_PRINT_BLOCKED,
            ProtocolConstants.ERR_PEER_DISABLED,
            ProtocolConstants.ERR_PEER_HOP_LIMIT_EXCEEDED,
            ProtocolConstants.ERR_PEER_RATE_LIMITED,
            ProtocolConstants.ERR_PEER_SCOPE_DENIED,
            ProtocolConstants.ERR_PEER_TARGET_NOT_WORKING,
            ProtocolConstants.ERR_QUOTA_EXHAUSTED,
            ProtocolConstants.ERR_UPDATE_NOT_AVAILABLE,
            ProtocolConstants.ERR_UPDATE_CHECKSUM_MISMATCH,
            ProtocolConstants.ERR_UPDATE_INVALID_MANIFEST,
            ProtocolConstants.ERR_HARNESS_UPGRADE_IN_PROGRESS,
            ProtocolConstants.ERR_HARNESS_UPGRADE_BUSY_SESSIONS,
            ProtocolConstants.ERR_HARNESS_UPGRADE_UNSUPPORTED,
            ProtocolConstants.ERR_HARNESS_UPGRADE_FAILED,
            ProtocolConstants.ERR_METHOD_NOT_FOUND
        ]

        for code in codes {
            let spec = SkeinErrorLocalizer.fromErrorCode(code, fallbackMessage: code)
            switch spec {
            case .key(let key, _):
                XCTAssertNotEqual(key, SkeinStr.err_generic, "Code \(code) fell through to err_generic")
                XCTAssertNotNil(SkeinStringCatalog.enUs[key], "Missing en-US translation for \(key)")
                XCTAssertNotNil(SkeinStringCatalog.zhCn[key], "Missing zh-CN translation for \(key)")
                let enResolved = spec.resolve(localeTag: "en-US")
                let zhResolved = spec.resolve(localeTag: "zh-CN")
                XCTAssertFalse(enResolved.isEmpty, "Empty en-US text for \(code)")
                XCTAssertFalse(zhResolved.isEmpty, "Empty zh-CN text for \(code)")
                XCTAssertFalse(enResolved.contains("%1$"), "Leftover placeholder in en-US for \(code): \(enResolved)")
                XCTAssertFalse(zhResolved.contains("%1$"), "Leftover placeholder in zh-CN for \(code): \(zhResolved)")
            case .plain(let msg):
                XCTFail("Code \(code) returned plain fallback '\(msg)' instead of localized key")
            }
        }
    }
}
