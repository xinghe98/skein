import Foundation

// MARK: - Harness Registry

public struct HarnessDescriptor: Sendable, Equatable {
    public let kind: String
    public let displayName: String
    public let shortLabel: String
    public let quotaDisplayName: String
    public let brand: String
    public let aliases: [String]
    public let order: Int
    public let quotaOrder: Int
    public let foldUnsupportedQuotas: Bool

    public init(
        kind: String,
        displayName: String,
        shortLabel: String,
        quotaDisplayName: String,
        brand: String,
        aliases: [String] = [],
        order: Int,
        quotaOrder: Int,
        foldUnsupportedQuotas: Bool = false
    ) {
        self.kind = kind
        self.displayName = displayName
        self.shortLabel = shortLabel
        self.quotaDisplayName = quotaDisplayName
        self.brand = brand
        self.aliases = aliases
        self.order = order
        self.quotaOrder = quotaOrder
        self.foldUnsupportedQuotas = foldUnsupportedQuotas
    }
}

public enum HarnessRegistry: Sendable {
    public static let defaultDynamicOrder: Int = 500

    public static let builtins: [HarnessDescriptor] = [
        HarnessDescriptor(
            kind: ProtocolConstants.harnessCodex,
            displayName: "Codex",
            shortLabel: "Codex",
            quotaDisplayName: "Codex",
            brand: "codex",
            order: 10,
            quotaOrder: 10,
            foldUnsupportedQuotas: false
        ),
        HarnessDescriptor(
            kind: ProtocolConstants.harnessOmp,
            displayName: "Oh-My-Pi",
            shortLabel: "OMP",
            quotaDisplayName: "OMP",
            brand: "omp",
            order: 20,
            quotaOrder: 30,
            foldUnsupportedQuotas: false
        ),
        HarnessDescriptor(
            kind: ProtocolConstants.harnessOpencode,
            displayName: "OpenCode",
            shortLabel: "OpenCode",
            quotaDisplayName: "OpenCode",
            brand: "opencode",
            order: 30,
            quotaOrder: 50,
            foldUnsupportedQuotas: true
        ),
        HarnessDescriptor(
            kind: ProtocolConstants.harnessAgy,
            displayName: "Antigravity",
            shortLabel: "Antigravity",
            quotaDisplayName: "Antigravity",
            brand: "antigravity",
            aliases: ["antigravity"],
            order: 40,
            quotaOrder: 20,
            foldUnsupportedQuotas: false
        ),
        HarnessDescriptor(
            kind: ProtocolConstants.harnessDroid,
            displayName: "Droid",
            shortLabel: "Droid",
            quotaDisplayName: "Factory Droid",
            brand: "droid",
            aliases: ["factory"],
            order: 50,
            quotaOrder: 40,
            foldUnsupportedQuotas: true
        )
    ]

    public static let builtinStructuredKinds: [String] = builtins.map(\.kind)

    private static let byKind: [String: HarnessDescriptor] = Dictionary(
        uniqueKeysWithValues: builtins.map { ($0.kind, $0) }
    )

    private static let aliasToKind: [String: String] = {
        var map: [String: String] = [:]
        for desc in builtins {
            for alias in desc.aliases {
                let norm = alias.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
                if !norm.isEmpty {
                    map[norm] = desc.kind
                }
            }
        }
        return map
    }()

    public static func normalizeKind(_ raw: String) -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !trimmed.isEmpty else { return "" }
        return aliasToKind[trimmed] ?? trimmed
    }

    public static func isStructuredKind(_ raw: String) -> Bool {
        let norm = normalizeKind(raw)
        return !norm.isEmpty && norm != ProtocolConstants.harnessPty
    }

    public static func descriptor(for kind: String) -> HarnessDescriptor? {
        byKind[normalizeKind(kind)]
    }

    public static func displayName(_ kind: String, info: HarnessInfo? = nil) -> String {
        if let fromInfo = info?.displayName.trimmingCharacters(in: .whitespacesAndNewlines), !fromInfo.isEmpty {
            return fromInfo
        }
        let norm = normalizeKind(kind)
        if let desc = byKind[norm] { return desc.displayName }
        guard !norm.isEmpty else { return "" }
        return norm.prefix(1).uppercased() + norm.dropFirst()
    }

    public static func shortLabel(_ kind: String, info: HarnessInfo? = nil) -> String {
        if let fromShort = info?.shortLabel.trimmingCharacters(in: .whitespacesAndNewlines), !fromShort.isEmpty {
            return fromShort
        }
        if let fromDisplay = info?.displayName.trimmingCharacters(in: .whitespacesAndNewlines), !fromDisplay.isEmpty {
            return fromDisplay
        }
        let norm = normalizeKind(kind)
        if let desc = byKind[norm] { return desc.shortLabel }
        return kind.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? norm : kind.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    public static func brandId(_ kind: String, info: HarnessInfo? = nil) -> String {
        if let fromInfo = info?.brand.trimmingCharacters(in: .whitespacesAndNewlines).lowercased(), !fromInfo.isEmpty {
            return fromInfo
        }
        return byKind[normalizeKind(kind)]?.brand ?? ""
    }

    public static func order(_ kind: String, info: HarnessInfo? = nil) -> Int {
        if let o = info?.order, o != 0 { return o }
        return byKind[normalizeKind(kind)]?.order ?? defaultDynamicOrder
    }

    public static func quotaOrder(_ kind: String, info: HarnessInfo? = nil) -> Int {
        if let desc = byKind[normalizeKind(kind)] { return desc.quotaOrder }
        if let o = info?.order, o != 0 { return o }
        return defaultDynamicOrder
    }

    public static func foldsUnsupportedQuotas(_ kind: String) -> Bool {
        byKind[normalizeKind(kind)]?.foldUnsupportedQuotas ?? true
    }

    public static func effectiveStructuredHarnesses(
        harnesses: [HarnessInfo],
        upgradeStates: [HarnessUpgradeState] = []
    ) -> [HarnessInfo] {
        var map: [String: HarnessInfo] = [:]

        for raw in harnesses {
            let norm = normalizeKind(raw.kind)
            guard isStructuredKind(norm) else { continue }
            var normalized = raw
            normalized.kind = norm
            if let existing = map[norm] {
                map[norm] = mergeHarnessInfo(existing, normalized)
            } else {
                map[norm] = normalized
            }
        }

        for upgrade in upgradeStates {
            let norm = normalizeKind(upgrade.kind)
            guard isStructuredKind(norm), map[norm] == nil else { continue }
            let desc = byKind[norm]
            map[norm] = HarnessInfo(
                kind: norm,
                displayName: desc?.displayName ?? displayName(norm),
                available: false,
                version: upgrade.currentVersion,
                shortLabel: desc?.shortLabel ?? norm,
                brand: desc?.brand ?? "",
                order: desc?.order ?? defaultDynamicOrder,
                supportsUpgrade: upgrade.supportsUpgrade,
                supportsUpgradeCheck: upgrade.supportsCheck
            )
        }

        for desc in builtins where map[desc.kind] == nil {
            map[desc.kind] = HarnessInfo(
                kind: desc.kind,
                displayName: desc.displayName,
                available: false,
                shortLabel: desc.shortLabel,
                brand: desc.brand,
                order: desc.order
            )
        }

        return map.values.sorted { a, b in
            let oa = order(a.kind, info: a)
            let ob = order(b.kind, info: b)
            if oa != ob { return oa < ob }
            return a.kind < b.kind
        }
    }

    public static func effectiveStructuredHarnessesAcrossHosts(_ hosts: [HostState]) -> [HarnessInfo] {
        effectiveStructuredHarnesses(
            harnesses: hosts.flatMap(\.harnesses),
            upgradeStates: hosts.flatMap(\.harnessUpgrades)
        )
    }

    private static func mergeHarnessInfo(_ existing: HarnessInfo, _ incoming: HarnessInfo) -> HarnessInfo {
        let primaryIsIncoming: Bool
        if incoming.available != existing.available {
            primaryIsIncoming = incoming.available
        } else {
            primaryIsIncoming = incoming.models.count > existing.models.count
        }
        var p = primaryIsIncoming ? incoming : existing
        let s = primaryIsIncoming ? existing : incoming
        if p.displayName.isEmpty { p.displayName = s.displayName }
        if p.shortLabel.isEmpty { p.shortLabel = s.shortLabel }
        if p.brand.isEmpty { p.brand = s.brand }
        if p.order == 0 { p.order = s.order }
        p.available = p.available || s.available
        if p.version.isEmpty { p.version = s.version }
        if p.binaryPath.isEmpty { p.binaryPath = s.binaryPath }
        if p.models.isEmpty { p.models = s.models }
        if p.catalogStatus.isEmpty { p.catalogStatus = s.catalogStatus }
        if p.catalogError.isEmpty { p.catalogError = s.catalogError }
        if p.modelsFetchedAt.isEmpty { p.modelsFetchedAt = s.modelsFetchedAt }
        p.supportsQuotas = p.supportsQuotas || s.supportsQuotas
        p.supportsUpgrade = p.supportsUpgrade || s.supportsUpgrade
        p.supportsUpgradeCheck = p.supportsUpgradeCheck || s.supportsUpgradeCheck
        return p
    }
}

// MARK: - Model Role Rules

public enum ModelRoleRules: Sendable {
    public static let builtinRoleNames: [String] = [
        ProtocolConstants.roleBuiltinDefault,
        ProtocolConstants.roleBuiltinTask,
        ProtocolConstants.roleBuiltinReview,
        ProtocolConstants.roleBuiltinPlan
    ]

    public static let effortOptions: [String] = ["", "low", "medium", "high", "xhigh"]

    public static let accessModeOptions: [String] = [
        "",
        ProtocolConstants.accessPlan,
        ProtocolConstants.accessAsk,
        ProtocolConstants.accessAutoEdit,
        ProtocolConstants.accessFullAuto
    ]

    public static func normalizeRoleName(_ raw: String) -> String {
        raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    }

    public static func canonicalRoleName(_ raw: String) -> String {
        let name = normalizeRoleName(raw)
        return name == ProtocolConstants.roleLegacyFast ? ProtocolConstants.roleBuiltinTask : name
    }

    public static func isBuiltinRole(_ raw: String) -> Bool {
        builtinRoleNames.contains(canonicalRoleName(raw))
    }

    public static func isValidRoleName(_ raw: String) -> Bool {
        let norm = normalizeRoleName(raw)
        guard !norm.isEmpty, norm.count <= ProtocolConstants.maxRoleNameLen else { return false }
        let scalars = Array(norm.unicodeScalars)
        guard let first = scalars.first,
              (first >= "a" && first <= "z") || (first >= "0" && first <= "9") else {
            return false
        }
        return scalars.allSatisfy { s in
            (s >= "a" && s <= "z") || (s >= "0" && s <= "9") || s == "_" || s == "-"
        }
    }

    public static func defaultRoleEphemeral(_ role: String) -> Bool {
        canonicalRoleName(role) != ProtocolConstants.roleBuiltinDefault
    }

    public static func defaultRoleAccessMode(_ role: String) -> String {
        switch canonicalRoleName(role) {
        case ProtocolConstants.roleBuiltinReview, ProtocolConstants.roleBuiltinPlan:
            return ProtocolConstants.accessPlan
        default:
            return ""
        }
    }

    public static func toConfigMap(_ resolved: [ResolvedModelRole]) -> [String: ModelRoleConfig] {
        var out: [String: ModelRoleConfig] = [:]
        var legacyFast: ModelRoleConfig?
        for role in resolved {
            let key = normalizeRoleName(role.name)
            guard !key.isEmpty, role.configured else { continue }
            let target = role.target.normalized()
            guard !target.harness.isEmpty else { continue }
            let cfg = ModelRoleConfig(
                harness: target.harness,
                model: target.model,
                effort: target.effort,
                accessMode: role.accessMode.trimmingCharacters(in: .whitespacesAndNewlines).lowercased(),
                whenHint: role.whenHint.trimmingCharacters(in: .whitespacesAndNewlines),
                ephemeral: role.ephemeral,
                fallback: Array(role.fallback.map { $0.normalized() }.filter { !$0.harness.isEmpty }.prefix(ProtocolConstants.maxRoleFallbacks))
            )
            if key == ProtocolConstants.roleLegacyFast {
                legacyFast = cfg
            } else {
                out[key] = cfg
            }
        }
        if let legacyFast, out[ProtocolConstants.roleBuiltinTask] == nil {
            out[ProtocolConstants.roleBuiltinTask] = legacyFast
        }
        return out
    }
}

// MARK: - Quota & Sync Helpers

private let quotaExhaustedNeedles: [String] = [
    "model_usage_exhausted",
    "usage_exhausted",
    "quota_exhausted",
    "quota exceeded",
    "exceeded your current quota",
    "insufficient_quota",
    "insufficient quota",
    "usage limit reached",
    "usage limit exceeded",
    "out of quota",
    "resource_exhausted",
    "credit balance is too low",
    "rate_limit_exceeded",
    "too many requests"
]

public func isQuotaExhaustedMessage(_ message: String) -> Bool {
    let lower = message.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    guard !lower.isEmpty else { return false }
    return quotaExhaustedNeedles.contains(where: { lower.contains($0) })
}

public func isQuotaExhaustedRpcError(_ error: RPCError?) -> Bool {
    guard let error else { return false }
    return error.errorCode == ProtocolConstants.errQuotaExhausted || isQuotaExhaustedMessage(error.message)
}

public func calculateSyncProgressPercent(localSeq: Int64, targetSeq: Int64) -> Int? {
    guard targetSeq > 0 else { return nil }
    if localSeq <= 0 { return 0 }
    if localSeq >= targetSeq { return 100 }
    let pct: Int64
    if localSeq <= Int64.max / 100 {
        pct = (localSeq * 100) / targetSeq
    } else {
        pct = localSeq / max(1, targetSeq / 100)
    }
    return Int(min(max(pct, 0), 99))
}

// Go unicode.Han script ranges (lo, hi, stride), mirroring unicode.Is(unicode.Han, r).
private let goHanRuneRanges: [(UInt32, UInt32, UInt32)] = [
    (0x2E80, 0x2E99, 1), (0x2E9B, 0x2EF3, 1), (0x2F00, 0x2FD5, 1), (0x3005, 0x3007, 2),
    (0x3021, 0x3029, 1), (0x3038, 0x303B, 1), (0x3400, 0x4DBF, 1), (0x4E00, 0x9FFF, 1),
    (0xF900, 0xFA6D, 1), (0xFA70, 0xFAD9, 1), (0x16FE2, 0x16FE3, 1), (0x16FF0, 0x16FF6, 1),
    (0x20000, 0x2A6DF, 1), (0x2A700, 0x2B81D, 1), (0x2B820, 0x2CEAD, 1), (0x2CEB0, 0x2EBE0, 1),
    (0x2EBF0, 0x2EE5D, 1), (0x2F800, 0x2FA1D, 1), (0x30000, 0x3134A, 1), (0x31350, 0x33479, 1)
]

private func titleContainsHan(_ s: String) -> Bool {
    for scalar in s.unicodeScalars {
        let v = scalar.value
        for (lo, hi, stride) in goHanRuneRanges where v >= lo && v <= hi {
            if stride == 1 || (v - lo) % stride == 0 { return true }
        }
    }
    return false
}

private func normalizeTitleLocaleTag(_ raw: String) -> String {
    var s = raw.trimmingCharacters(in: .whitespacesAndNewlines)
    if s.isEmpty { return "" }
    if let idx = s.firstIndex(where: { $0 == "." || $0 == "@" }) {
        s = String(s[..<idx])
    }
    s = s.trimmingCharacters(in: .whitespacesAndNewlines)
        .replacingOccurrences(of: "_", with: "-")
        .lowercased()
    if s.isEmpty || s == "auto" || s == "c" || s == "posix" { return "" }
    if s == "zh" || s.hasPrefix("zh-") { return "zh-CN" }
    if s == "en" || s.hasPrefix("en-") { return "en-US" }
    return ""
}

private func defaultSessionAutoTitle(_ normLocale: String) -> String {
    normLocale == "zh-CN" ? "新建会话" : "New Thread"
}

private func trimGoSpace(_ s: String) -> String {
    s.trimmingCharacters(in: .whitespacesAndNewlines)
}

private func stripTitleXMLContextBlocks(_ raw: String) -> String {
    var s = raw
    for tag in ["context_attachment", "skein_workspace_peers", "skein_mentioned_session"] {
        let openPrefix = "<\(tag)"
        let closeTag = "</\(tag)>"
        while let openRange = s.range(of: openPrefix) {
            guard let closeRange = s.range(of: closeTag, range: openRange.lowerBound..<s.endIndex) else { break }
            s.replaceSubrange(openRange.lowerBound..<closeRange.upperBound, with: " ")
        }
    }
    return s
}

private func findMatchingLinkParenBytes(_ bytes: [UInt8], openIdx: Int) -> Int {
    var depth = 0
    var i = openIdx
    while i < bytes.count {
        if bytes[i] == UInt8(ascii: "(") {
            depth += 1
        } else if bytes[i] == UInt8(ascii: ")") {
            depth -= 1
            if depth == 0 { return i }
        }
        i += 1
    }
    return -1
}

private func stripMarkdownLinksToLabel(_ s: String) -> String {
    guard s.contains("](") else { return s }
    let bytes = Array(s.utf8)
    var out: [UInt8] = []
    out.reserveCapacity(bytes.count)
    var i = 0
    while i < bytes.count {
        if bytes[i] == UInt8(ascii: "[") {
            var j = i + 1
            var closeBr = -1
            while j < bytes.count {
                if bytes[j] == UInt8(ascii: "]") {
                    closeBr = j
                    break
                }
                j += 1
            }
            let relClose = closeBr >= 0 ? (closeBr - (i + 1)) : -1
            if closeBr >= 0, relClose > 0, closeBr + 1 < bytes.count, bytes[closeBr + 1] == UInt8(ascii: "(") {
                let closeParen = findMatchingLinkParenBytes(bytes, openIdx: closeBr + 1)
                if closeParen > closeBr + 1 {
                    out.append(contentsOf: bytes[(i + 1)..<closeBr])
                    i = closeParen + 1
                    continue
                }
            }
        }
        out.append(bytes[i])
        i += 1
    }
    return String(decoding: out, as: UTF8.self)
}

private func firstMeaningfulTitleSentence(_ s: String) -> String {
    let runes = Array(s.unicodeScalars)
    let minRunes = titleContainsHan(s) ? 8 : 16
    if runes.count >= 2 {
        for i in 0..<runes.count where i + 1 >= minRunes {
            let r = runes[i]
            switch r {
            case "。", "！", "？", "；":
                return trimGoSpace(String(String.UnicodeScalarView(runes[0..<i])))
            case ".", "!", "?":
                if i + 1 < runes.count && runes[i + 1] == " " {
                    return trimGoSpace(String(String.UnicodeScalarView(runes[0..<i])))
                }
            default:
                break
            }
        }
    }
    return s
}

private func cleanPromptForAutoTitle(_ raw: String) -> String {
    var s = raw.replacingOccurrences(of: "\r\n", with: "\n").replacingOccurrences(of: "\r", with: "\n")
    s = stripTitleXMLContextBlocks(s)

    var firstLine = ""
    var inFence = false
    for line in s.split(separator: "\n", omittingEmptySubsequences: false).map(String.init) {
        let t = trimGoSpace(line)
        if t.hasPrefix("```") || t.hasPrefix("~~~") {
            inFence.toggle()
            continue
        }
        if inFence || t.isEmpty { continue }
        firstLine = t
        break
    }
    if firstLine.isEmpty { return "" }

    firstLine = stripMarkdownLinksToLabel(firstLine)
    while true {
        let trimmed = trimGoSpace(firstLine)
        if trimmed.hasPrefix("#") {
            let rest = String(trimmed.drop(while: { $0 == "#" }))
            if rest.hasPrefix(" ") || rest.hasPrefix("\t") {
                firstLine = trimGoSpace(rest)
                continue
            }
        } else if trimmed.hasPrefix(">") {
            firstLine = trimGoSpace(String(trimmed.dropFirst()))
            continue
        } else if trimmed.hasPrefix("- ") || trimmed.hasPrefix("* ") || trimmed.hasPrefix("+ ") {
            firstLine = trimGoSpace(String(trimmed.dropFirst(2)))
            continue
        }
        firstLine = trimmed
        break
    }

    firstLine = firstLine
        .replacingOccurrences(of: "`", with: "")
        .replacingOccurrences(of: "**", with: "")
        .replacingOccurrences(of: "__", with: "")
        .replacingOccurrences(of: "~~", with: "")

    let joined = firstLine.split(whereSeparator: { $0.isWhitespace }).map(String.init).joined(separator: " ")
    if joined.isEmpty { return "" }
    let sentence = firstMeaningfulTitleSentence(joined)
    return trimGoSpace(sentence.isEmpty ? joined : sentence)
}

private func goPosixPathBase(_ path: String) -> String {
    if path.isEmpty { return "." }
    var chars = Array(path)
    while !chars.isEmpty && chars.last == "/" { chars.removeLast() }
    if chars.isEmpty { return "/" }
    if let idx = chars.lastIndex(of: "/") {
        chars = Array(chars[(idx + 1)...])
    }
    return chars.isEmpty ? "/" : String(chars)
}

private func truncateAutoTitle(_ raw: String) -> String {
    let s = trimGoSpace(raw)
    if s.isEmpty { return "" }
    let hasHan = titleContainsHan(s)
    let limit = hasHan ? 24 : 48
    let runes = Array(s.unicodeScalars)
    if runes.count <= limit { return s }

    var cut = Array(runes[0..<limit])
    if !hasHan {
        if cut.count > 1 {
            var i = cut.count - 1
            while i >= limit / 2 {
                if cut[i] == " " {
                    cut = Array(cut[0..<i])
                    break
                }
                i -= 1
            }
        }
    }
    let trimSet = CharacterSet(charactersIn: " \t,，、;；:：-—")
    var trimmed = String(String.UnicodeScalarView(cut))
    while let last = trimmed.unicodeScalars.last, trimSet.contains(last) {
        trimmed.unicodeScalars.removeLast()
    }
    if trimmed.isEmpty {
        trimmed = String(String.UnicodeScalarView(runes[0..<limit]))
    }
    return trimmed + "…"
}

public func deriveInitialSessionTitle(
    prompt: String,
    attachments: [ContextAttachment] = [],
    localeTag: String = "en-US"
) -> String {
    let normLocale = normalizeTitleLocaleTag(localeTag)
    let cleaned = cleanPromptForAutoTitle(prompt)
    if !cleaned.isEmpty {
        return truncateAutoTitle(cleaned)
    }

    var firstFile = ""
    var hasSession = false
    for att in attachments {
        let kind = att.kind.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if kind == "session" || kind == ProtocolConstants.attachmentSession {
            hasSession = true
            continue
        }
        if kind == "role" || kind == ProtocolConstants.contextAttachmentRole || kind == "peer_awareness" {
            continue
        }
        let p = att.path.trimmingCharacters(in: .whitespacesAndNewlines)
        if !p.isEmpty && firstFile.isEmpty {
            let norm = p.replacingOccurrences(of: "\\", with: "/")
            let base = trimGoSpace(goPosixPathBase(norm))
            if !base.isEmpty && base != "." && base != "/" {
                firstFile = base
            }
        }
    }

    if !firstFile.isEmpty {
        return truncateAutoTitle(normLocale == "zh-CN" ? "查看 \(firstFile)" : "Inspect \(firstFile)")
    }
    if hasSession {
        return normLocale == "zh-CN" ? "协同会话" : "Peer Session"
    }
    if !attachments.isEmpty {
        return normLocale == "zh-CN" ? "附件分析" : "Attachment Analysis"
    }
    return defaultSessionAutoTitle(normLocale)
}

// MARK: - Peer XML Envelope Parser & Queue Preview

private let peerMessageOpenPrefix = "<skein_peer_message"
private let peerMessageCloseTag = "</skein_peer_message>"
private let subagentCompletedOpenPrefix = "<skein_subagent_completed"
private let subagentCompletedCloseTag = "</skein_subagent_completed>"
private let peerWatchOpenPrefix = "<skein_peer_watch_triggered"
private let peerWatchCloseTag = "</skein_peer_watch_triggered>"
private let peerOverlapPrefix = "[skein peer overlap]"
private let queuedPeerPreviewMaxChars = 140
private let subagentInnerTags: Set<String> = ["note", "title", "final_reply", "error", "changed_files"]
private let peerWatchInnerTags: Set<String> = ["note", "reply", "final_reply", "changed_files"]

public struct ParsedPeerPrompt: Sendable, Equatable {
    public let messageId: String
    public let fromSessionId: String
    public let fromTitle: String
    public let fromHarness: String
    public let fromBranch: String
    public let kind: String
    public let replyToId: String
    public let body: String
    public let artifacts: [String]
    public let hopDepth: Int
    public let steered: Bool
    public let overlapNotice: Bool

    public init(
        messageId: String = "",
        fromSessionId: String = "",
        fromTitle: String = "",
        fromHarness: String = "",
        fromBranch: String = "",
        kind: String = ProtocolConstants.peerMsgInfo,
        replyToId: String = "",
        body: String = "",
        artifacts: [String] = [],
        hopDepth: Int = 0,
        steered: Bool = false,
        overlapNotice: Bool = false
    ) {
        self.messageId = messageId
        self.fromSessionId = fromSessionId
        self.fromTitle = fromTitle
        self.fromHarness = fromHarness
        self.fromBranch = fromBranch
        self.kind = kind
        self.replyToId = replyToId
        self.body = body
        self.artifacts = artifacts
        self.hopDepth = hopDepth
        self.steered = steered
        self.overlapNotice = overlapNotice
    }
}

private func isAsciiSpace(_ ch: Character) -> Bool {
    ch == " " || ch == "\t" || ch == "\n" || ch == "\r"
}

private func isValidPeerMessageKind(_ kind: String) -> Bool {
    switch kind {
    case ProtocolConstants.peerMsgInfo,
         ProtocolConstants.peerMsgQuestion,
         ProtocolConstants.peerMsgAnswer,
         ProtocolConstants.peerMsgAlert,
         ProtocolConstants.peerMsgHandoff,
         ProtocolConstants.peerMsgClaim:
        return true
    default:
        return false
    }
}

private func unescapeXmlEntities(_ raw: String) -> String {
    guard raw.contains("&") else { return raw }
    return raw
        .replacingOccurrences(of: "&quot;", with: "\"")
        .replacingOccurrences(of: "&apos;", with: "'")
        .replacingOccurrences(of: "&lt;", with: "<")
        .replacingOccurrences(of: "&gt;", with: ">")
        .replacingOccurrences(of: "&amp;", with: "&")
}

private func goHexValue(_ b: UInt8) -> UInt8? {
    switch b {
    case 48...57: return b - 48
    case 65...70: return b - 55
    case 97...102: return b - 87
    default: return nil
    }
}

/// Equivalent of Go strconv.Unquote for double-quoted interpreted strings.
private func goUnquoteDoubleQuoted(_ raw: String) -> String? {
    let bytes = Array(raw.utf8)
    guard bytes.count >= 2, bytes.first == UInt8(ascii: "\""), bytes.last == UInt8(ascii: "\"") else { return nil }
    var out: [UInt8] = []
    out.reserveCapacity(bytes.count - 2)
    var i = 1
    let end = bytes.count - 1
    while i < end {
        let b = bytes[i]
        if b == UInt8(ascii: "\n") || b == UInt8(ascii: "\r") { return nil }
        if b != UInt8(ascii: "\\") {
            out.append(b)
            i += 1
            continue
        }
        guard i + 1 < end else { return nil }
        let esc = bytes[i + 1]
        switch esc {
        case UInt8(ascii: "a"): out.append(7); i += 2
        case UInt8(ascii: "b"): out.append(8); i += 2
        case UInt8(ascii: "f"): out.append(12); i += 2
        case UInt8(ascii: "n"): out.append(10); i += 2
        case UInt8(ascii: "r"): out.append(13); i += 2
        case UInt8(ascii: "t"): out.append(9); i += 2
        case UInt8(ascii: "v"): out.append(11); i += 2
        case UInt8(ascii: "\\"): out.append(92); i += 2
        case UInt8(ascii: "\""): out.append(34); i += 2
        case UInt8(ascii: "x"):
            guard i + 3 < end, let h1 = goHexValue(bytes[i + 2]), let h2 = goHexValue(bytes[i + 3]) else { return nil }
            out.append(h1 << 4 | h2)
            i += 4
        case UInt8(ascii: "u"), UInt8(ascii: "U"):
            let hexCount = esc == UInt8(ascii: "u") ? 4 : 8
            guard i + 2 + hexCount <= end else { return nil }
            var cp: UInt32 = 0
            for k in 0..<hexCount {
                guard let h = goHexValue(bytes[i + 2 + k]) else { return nil }
                cp = (cp << 4) | UInt32(h)
            }
            guard cp <= 0x10FFFF, !(0xD800...0xDFFF).contains(cp), let scalar = Unicode.Scalar(cp) else { return nil }
            out.append(contentsOf: Array(String(scalar).utf8))
            i += 2 + hexCount
        case 48...55:
            guard i + 3 < end,
                  bytes[i + 1] >= 48, bytes[i + 1] <= 55,
                  bytes[i + 2] >= 48, bytes[i + 2] <= 55 else { return nil }
            let val = Int(esc - 48) * 64 + Int(bytes[i + 2] - 48) * 8 + Int(bytes[i + 3] - 48)
            guard val <= 255 else { return nil }
            out.append(UInt8(val))
            i += 4
        default:
            return nil
        }
    }
    return String(decoding: out, as: UTF8.self)
}

private func unescapeFallbackQuoted(_ inner: String, quote: Character) -> String {
    let bytes = Array(inner.utf8)
    let qByte = quote.unicodeScalars.first.map { UInt8($0.value & 0xFF) } ?? 34
    var out: [UInt8] = []
    out.reserveCapacity(bytes.count)
    var i = 0
    while i < bytes.count {
        if bytes[i] == UInt8(ascii: "\\"), i + 1 < bytes.count {
            let next = bytes[i + 1]
            if next == qByte || next == UInt8(ascii: "\\") {
                out.append(next)
                i += 2
                continue
            }
            if next == UInt8(ascii: "n") {
                out.append(10)
                i += 2
                continue
            }
            if next == UInt8(ascii: "t") {
                out.append(9)
                i += 2
                continue
            }
            if next == UInt8(ascii: "r") {
                out.append(13)
                i += 2
                continue
            }
        }
        out.append(bytes[i])
        i += 1
    }
    return String(decoding: out, as: UTF8.self)
}

private func decodeQuotedPeerAttrValue(_ inner: String, quote: Character) -> String {
    if quote == "\"", inner.contains("\\") {
        if let unquoted = goUnquoteDoubleQuoted("\"\(inner)\"") {
            return unescapeXmlEntities(unquoted)
        }
        return unescapeXmlEntities(unescapeFallbackQuoted(inner, quote: quote))
    }
    if inner.contains("\\") {
        return unescapeXmlEntities(unescapeFallbackQuoted(inner, quote: quote))
    }
    return unescapeXmlEntities(inner)
}

private func parseXmlOpenTag(_ text: String, openPrefix: String) -> (attrs: [String: String], innerStart: String.Index, selfClosing: Bool)? {
    guard text.hasPrefix(openPrefix) else { return nil }
    var idx = text.index(text.startIndex, offsetBy: openPrefix.count)
    guard idx < text.endIndex else { return nil }
    let boundary = text[idx]
    let nextIdx = text.index(after: idx)
    let startsSelfClose = boundary == "/" && nextIdx < text.endIndex && text[nextIdx] == ">"
    guard isAsciiSpace(boundary) || boundary == ">" || startsSelfClose else { return nil }

    var attrs: [String: String] = [:]
    while idx < text.endIndex {
        while idx < text.endIndex && isAsciiSpace(text[idx]) { idx = text.index(after: idx) }
        guard idx < text.endIndex else { return nil }
        if text[idx] == ">" {
            return (attrs, text.index(after: idx), false)
        }
        let peekNext = text.index(after: idx)
        if text[idx] == "/", peekNext < text.endIndex, text[peekNext] == ">" {
            return (attrs, text.index(after: peekNext), true)
        }

        let keyStart = idx
        while idx < text.endIndex && !isAsciiSpace(text[idx]) && text[idx] != "=" && text[idx] != ">" && text[idx] != "/" {
            idx = text.index(after: idx)
        }
        let key = text[keyStart..<idx].trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !key.isEmpty else { return nil }

        while idx < text.endIndex && isAsciiSpace(text[idx]) { idx = text.index(after: idx) }
        guard idx < text.endIndex, text[idx] == "=" else { return nil }
        idx = text.index(after: idx)
        while idx < text.endIndex && isAsciiSpace(text[idx]) { idx = text.index(after: idx) }
        guard idx < text.endIndex else { return nil }

        let value: String
        if text[idx] == "\"" || text[idx] == "'" {
            let quote = text[idx]
            idx = text.index(after: idx)
            let valStart = idx
            var closed = false
            while idx < text.endIndex {
                if text[idx] == "\\" {
                    let esc = text.index(after: idx)
                    if esc < text.endIndex {
                        idx = text.index(after: esc)
                        continue
                    }
                }
                if text[idx] == quote {
                    closed = true
                    break
                }
                idx = text.index(after: idx)
            }
            guard closed else { return nil }
            value = decodeQuotedPeerAttrValue(String(text[valStart..<idx]), quote: quote)
            idx = text.index(after: idx)
        } else {
            let valStart = idx
            while idx < text.endIndex && !isAsciiSpace(text[idx]) && text[idx] != ">" {
                idx = text.index(after: idx)
            }
            value = unescapeXmlEntities(String(text[valStart..<idx]))
        }
        attrs[key] = value
    }
    return nil
}

private func parseWrappedXmlBlock(_ trimmed: String, openPrefix: String, closeTag: String) -> (attrs: [String: String], inner: String)? {
    guard trimmed.hasPrefix(openPrefix),
          let open = parseXmlOpenTag(trimmed, openPrefix: openPrefix) else {
        return nil
    }
    if open.selfClosing {
        return open.innerStart == trimmed.endIndex ? (open.attrs, "") : nil
    }
    guard trimmed.hasSuffix(closeTag) else { return nil }
    let closeStart = trimmed.index(trimmed.endIndex, offsetBy: -closeTag.count)
    guard closeStart >= open.innerStart else { return nil }
    let inner = String(trimmed[open.innerStart..<closeStart])
    if inner.contains(closeTag) { return nil }
    return (open.attrs, inner)
}

private func parseInnerXmlElements(_ inner: String, knownTags: Set<String>) -> [(name: String, attrs: [String: String], content: String)] {
    var result: [(String, [String: String], String)] = []
    var idx = inner.startIndex
    while idx < inner.endIndex {
        while idx < inner.endIndex && isAsciiSpace(inner[idx]) { idx = inner.index(after: idx) }
        guard idx < inner.endIndex else { break }
        if inner[idx] != "<" {
            guard let lt = inner[idx...].firstIndex(of: "<") else { break }
            idx = lt
        }
        var nameEnd = inner.index(after: idx)
        while nameEnd < inner.endIndex {
            let ch = inner[nameEnd]
            if ch.isLetter || ch.isNumber || ch == "_" {
                nameEnd = inner.index(after: nameEnd)
            } else {
                break
            }
        }
        let rawName = String(inner[inner.index(after: idx)..<nameEnd])
        let lowerName = rawName.lowercased()
        guard knownTags.contains(lowerName) else {
            idx = inner.index(after: idx)
            continue
        }
        let slice = String(inner[idx...])
        guard let open = parseXmlOpenTag(slice, openPrefix: "<\(rawName)") else {
            idx = inner.index(after: idx)
            continue
        }
        if open.selfClosing {
            result.append((lowerName, open.attrs, ""))
            let consumed = slice.distance(from: slice.startIndex, to: open.innerStart)
            idx = inner.index(idx, offsetBy: consumed)
            continue
        }
        let consumed = slice.distance(from: slice.startIndex, to: open.innerStart)
        let contentStart = inner.index(idx, offsetBy: consumed)
        let closeMarker = "</\(lowerName)>"
        guard let closeRange = inner.range(of: closeMarker, options: .caseInsensitive, range: contentStart..<inner.endIndex) else {
            idx = contentStart
            continue
        }
        result.append((lowerName, open.attrs, String(inner[contentStart..<closeRange.lowerBound])))
        idx = closeRange.upperBound
    }
    return result
}

private func cutLastTagBlock(_ text: String, tag: String) -> (inner: String, before: String)? {
    let trimmedRight = text.replacingOccurrences(of: "\\s+$", with: "", options: .regularExpression)
    let closeTag = "</\(tag)>"
    guard trimmedRight.hasSuffix(closeTag) else { return nil }
    let closeStart = trimmedRight.index(trimmedRight.endIndex, offsetBy: -closeTag.count)
    let openTag = "<\(tag)>"
    guard let openRange = trimmedRight[..<closeStart].range(of: openTag, options: .backwards) else {
        return nil
    }
    let inner = String(trimmedRight[openRange.upperBound..<closeStart])
    var before = String(trimmedRight[..<openRange.lowerBound])
    if before.hasSuffix("\r\n") {
        before.removeLast(2)
    } else if before.hasSuffix("\n") {
        before.removeLast(1)
    }
    return (inner, before)
}

private func parseCommaList(_ raw: String, stripMoreSuffix: Bool = false) -> [String] {
    let parts = raw.split(separator: ",").map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
    var out: [String] = []
    for (idx, part) in parts.enumerated() {
        var cleaned = part
        if stripMoreSuffix && idx == parts.count - 1 {
            cleaned = cleaned.replacingOccurrences(
                of: "(?:^|\\s+)\\(\\+\\d+\\s+more\\)$",
                with: "",
                options: .regularExpression
            ).trimmingCharacters(in: .whitespacesAndNewlines)
        }
        if !cleaned.isEmpty { out.append(cleaned) }
    }
    return out
}

public func isLikelyPeerTurnPrompt(_ content: String) -> Bool {
    content.contains(peerMessageOpenPrefix) ||
        content.contains(subagentCompletedOpenPrefix) ||
        content.contains(peerWatchOpenPrefix) ||
        content.contains(peerOverlapPrefix)
}

public func parsePeerTurnPrompt(_ content: String, steered: Bool = false) -> ParsedPeerPrompt? {
    let trimmed = content.trimmingCharacters(in: .whitespacesAndNewlines)
    guard !trimmed.isEmpty else { return nil }

    if trimmed.hasPrefix(peerOverlapPrefix) {
        let rest = String(trimmed.dropFirst(peerOverlapPrefix.count))
        if rest.isEmpty || isAsciiSpace(rest.first!) {
            return ParsedPeerPrompt(
                kind: ProtocolConstants.peerMsgAlert,
                body: rest.trimmingCharacters(in: .whitespacesAndNewlines),
                steered: steered,
                overlapNotice: true
            )
        }
    }

    if trimmed.hasPrefix(subagentCompletedOpenPrefix),
       let wrapped = parseWrappedXmlBlock(trimmed, openPrefix: subagentCompletedOpenPrefix, closeTag: subagentCompletedCloseTag) {
        var note = "", title = "", finalReply = "", errText = ""
        var artifacts: [String] = []
        for (name, _, text) in parseInnerXmlElements(wrapped.inner, knownTags: subagentInnerTags) {
            let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
            switch name {
            case "note": note = t
            case "title": title = t
            case "final_reply": finalReply = t
            case "error": errText = t
            case "changed_files": artifacts = parseCommaList(text, stripMoreSuffix: true)
            default: break
            }
        }
        let status = (wrapped.attrs["status"] ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        let statusLower = status.lowercased()
        let kind = (statusLower == "error" || statusLower == "cancelled" || statusLower == "canceled" || !errText.isEmpty)
            ? ProtocolConstants.peerMsgAlert
            : ProtocolConstants.peerMsgHandoff
        let mainBody = [errText, finalReply].filter { !$0.isEmpty }.joined(separator: "\n\n")
        let combined = [note, mainBody].filter { !$0.isEmpty }.joined(separator: "\n\n")
        let body = combined.isEmpty ? (title.isEmpty ? (status.isEmpty ? "completed" : status) : title) : combined
        let role = (wrapped.attrs["role"] ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        return ParsedPeerPrompt(
            fromSessionId: (wrapped.attrs["child_session_id"] ?? "").trimmingCharacters(in: .whitespacesAndNewlines),
            fromTitle: title.isEmpty ? role : title,
            fromHarness: (wrapped.attrs["harness"] ?? "").trimmingCharacters(in: .whitespacesAndNewlines),
            kind: kind,
            body: body,
            artifacts: artifacts,
            steered: steered
        )
    }

    if trimmed.hasPrefix(peerWatchOpenPrefix),
       let wrapped = parseWrappedXmlBlock(trimmed, openPrefix: peerWatchOpenPrefix, closeTag: peerWatchCloseTag) {
        var note = "", replyFrom = "", replyId = "", replyBody = "", finalReply = ""
        var hasReplyTag = false
        var artifacts: [String] = []
        for (name, attrs, text) in parseInnerXmlElements(wrapped.inner, knownTags: peerWatchInnerTags) {
            let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
            switch name {
            case "note": note = t
            case "reply":
                hasReplyTag = true
                replyFrom = (attrs["from"] ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
                replyId = (attrs["id"] ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
                replyBody = t
            case "final_reply": finalReply = t
            case "changed_files": artifacts = parseCommaList(text, stripMoreSuffix: true)
            default: break
            }
        }
        let reason = (wrapped.attrs["reason"] ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        let reasonLower = reason.lowercased()
        let kind: String
        if hasReplyTag || reasonLower == "reply" {
            kind = ProtocolConstants.peerMsgAnswer
        } else if reasonLower == "error" || reasonLower == "waiting_approval" {
            kind = ProtocolConstants.peerMsgAlert
        } else if !finalReply.isEmpty || !artifacts.isEmpty {
            kind = ProtocolConstants.peerMsgHandoff
        } else {
            kind = ProtocolConstants.peerMsgInfo
        }
        var mainParts: [String] = []
        for part in [replyBody, finalReply] where !part.isEmpty && !mainParts.contains(part) {
            mainParts.append(part)
        }
        let combined = [note, mainParts.joined(separator: "\n\n")].filter { !$0.isEmpty }.joined(separator: "\n\n")
        return ParsedPeerPrompt(
            messageId: replyId.isEmpty ? (wrapped.attrs["watch_id"] ?? "").trimmingCharacters(in: .whitespacesAndNewlines) : replyId,
            fromSessionId: replyFrom.isEmpty ? (wrapped.attrs["target"] ?? "").trimmingCharacters(in: .whitespacesAndNewlines) : replyFrom,
            kind: kind,
            replyToId: (wrapped.attrs["reply_to"] ?? "").trimmingCharacters(in: .whitespacesAndNewlines),
            body: combined.isEmpty ? reason : combined,
            artifacts: artifacts,
            steered: steered
        )
    }

    guard let wrapped = parseWrappedXmlBlock(trimmed, openPrefix: peerMessageOpenPrefix, closeTag: peerMessageCloseTag) else {
        return nil
    }
    var body = wrapped.inner
    var artifacts: [String] = []
    var strippedHint = false
    var strippedArtifacts = false
    while true {
        if !strippedHint, let cut = cutLastTagBlock(body, tag: "reply_hint") {
            body = cut.before
            strippedHint = true
            continue
        }
        if !strippedArtifacts, let cut = cutLastTagBlock(body, tag: "artifacts") {
            body = cut.before
            artifacts = parseCommaList(cut.inner)
            strippedArtifacts = true
            continue
        }
        break
    }
    let rawKind = (wrapped.attrs["kind"] ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
    let kind = isValidPeerMessageKind(rawKind) ? rawKind : ProtocolConstants.peerMsgInfo
    let hop = max(0, Int((wrapped.attrs["hop_depth"] ?? "").trimmingCharacters(in: .whitespacesAndNewlines)) ?? 0)
    return ParsedPeerPrompt(
        messageId: (wrapped.attrs["id"] ?? "").trimmingCharacters(in: .whitespacesAndNewlines),
        fromSessionId: (wrapped.attrs["from"] ?? "").trimmingCharacters(in: .whitespacesAndNewlines),
        fromTitle: (wrapped.attrs["from_title"] ?? "").trimmingCharacters(in: .whitespacesAndNewlines),
        fromHarness: (wrapped.attrs["from_harness"] ?? "").trimmingCharacters(in: .whitespacesAndNewlines),
        fromBranch: (wrapped.attrs["from_branch"] ?? "").trimmingCharacters(in: .whitespacesAndNewlines),
        kind: kind,
        replyToId: (wrapped.attrs["reply_to"] ?? "").trimmingCharacters(in: .whitespacesAndNewlines),
        body: body.trimmingCharacters(in: .whitespacesAndNewlines),
        artifacts: artifacts,
        hopDepth: hop,
        steered: steered
    )
}

public func summarizePeerBody(_ body: String, maxChars: Int = 96) -> String {
    let limit = maxChars > 0 ? maxChars : 96
    let trimmed = body.trimmingCharacters(in: .whitespacesAndNewlines)
    guard !trimmed.isEmpty else { return "" }
    let firstLine = trimmed
        .components(separatedBy: .newlines)
        .first(where: { !$0.trimmingCharacters(in: .whitespaces).isEmpty }) ?? trimmed
    let compact = firstLine
        .components(separatedBy: .whitespacesAndNewlines)
        .filter { !$0.isEmpty }
        .joined(separator: " ")
    if compact.count <= limit { return compact }
    if limit == 1 { return "…" }
    return String(compact.prefix(limit - 1)).trimmingCharacters(in: .whitespaces) + "…"
}

public func formatQueuedTurnPreview(_ prompt: String) -> String {
    guard let trig = parsePeerTurnPrompt(prompt, steered: false) else {
        return prompt
            .replacingOccurrences(of: "\r\n", with: " ")
            .replacingOccurrences(of: "\n", with: " ")
            .trimmingCharacters(in: .whitespacesAndNewlines)
    }
    let summary = summarizePeerBody(trig.body, maxChars: queuedPeerPreviewMaxChars)
    if trig.overlapNotice {
        return summary.isEmpty ? "[overlap]" : "[overlap] \(summary)"
    }
    let cleanHarness = trig.fromHarness.trimmingCharacters(in: .whitespacesAndNewlines)
    let cleanBranch = trig.fromBranch.trimmingCharacters(in: .whitespacesAndNewlines)
    let cleanTitle = trig.fromTitle.trimmingCharacters(in: .whitespacesAndNewlines)
    let cleanSid = trig.fromSessionId.trimmingCharacters(in: .whitespacesAndNewlines)
    let harnessLabel = cleanHarness.isEmpty ? "" : HarnessRegistry.shortLabel(cleanHarness)

    let tag: String
    if !harnessLabel.isEmpty && !cleanBranch.isEmpty {
        tag = "[\(harnessLabel) · \(cleanBranch)]"
    } else if !harnessLabel.isEmpty {
        tag = "[\(harnessLabel)]"
    } else if !cleanBranch.isEmpty {
        tag = "[\(cleanBranch)]"
    } else if !cleanTitle.isEmpty {
        tag = "[\(cleanTitle)]"
    } else if !cleanSid.isEmpty {
        tag = "[\(cleanSid)]"
    } else {
        tag = ""
    }

    let titleNotInTag = !harnessLabel.isEmpty || !cleanBranch.isEmpty
    let detail: String
    if !cleanTitle.isEmpty && titleNotInTag {
        detail = (!summary.isEmpty && summary != cleanTitle) ? "\(cleanTitle) · \(summary)" : cleanTitle
    } else {
        detail = summary
    }

    if !tag.isEmpty && !detail.isEmpty { return "\(tag) \(detail)" }
    if !tag.isEmpty { return tag }
    if !detail.isEmpty { return detail }
    if !trig.messageId.isEmpty { return "[\(trig.messageId)]" }
    return "[\(trig.kind)]"
}

// MARK: - Active Subagent Rollup & Running Status

public struct ActiveSubagentItem: Codable, Sendable, Equatable, Identifiable {
    public var id: String
    public var childSessionId: String
    public var hostId: String
    public var title: String
    public var harness: String
    public var model: String
    public var reasoningEffort: String
    public var role: String
    public var ephemeral: Bool
    public var waitingApproval: Bool
    public var pendingApprovalCount: Int
    public var activityDetail: String
    public var startedAtMs: Int64
    public var updatedAtMs: Int64
    public var sourceItemId: String

    public init(
        id: String = "",
        childSessionId: String = "",
        hostId: String = "",
        title: String = "",
        harness: String = "",
        model: String = "",
        reasoningEffort: String = "",
        role: String = "",
        ephemeral: Bool = false,
        waitingApproval: Bool = false,
        pendingApprovalCount: Int = 0,
        activityDetail: String = "",
        startedAtMs: Int64 = 0,
        updatedAtMs: Int64 = 0,
        sourceItemId: String = ""
    ) {
        self.id = id
        self.childSessionId = childSessionId
        self.hostId = hostId
        self.title = title
        self.harness = harness
        self.model = model
        self.reasoningEffort = reasoningEffort
        self.role = role
        self.ephemeral = ephemeral
        self.waitingApproval = waitingApproval
        self.pendingApprovalCount = pendingApprovalCount
        self.activityDetail = activityDetail
        self.startedAtMs = startedAtMs
        self.updatedAtMs = updatedAtMs
        self.sourceItemId = sourceItemId
    }
}

public struct ParentActiveSubagentRollup: Sendable, Equatable {
    public let count: Int
    public let waitingApproval: Bool
    public let approvalCount: Int

    public init(count: Int = 0, waitingApproval: Bool = false, approvalCount: Int = 0) {
        self.count = count
        self.waitingApproval = waitingApproval
        self.approvalCount = approvalCount
    }
}

public func isSessionEffectivelyRunning(session: Session?, timeline: SessionTimeline?) -> Bool {
    guard let session, !session.archived else { return false }
    switch session.status {
    case ProtocolConstants.sessionWaitingApproval,
         ProtocolConstants.sessionError,
         ProtocolConstants.sessionStopped:
        return false
    case ProtocolConstants.sessionRunning:
        return true
    default:
        break
    }
    guard let timeline, !timeline.timelineIncomplete else { return false }
    if timeline.messages.contains(where: \.streaming) { return true }
    if timeline.thoughts.contains(where: { !$0.completed }) { return true }
    return false
}

private let isoTimestampRegex: NSRegularExpression = {
    try! NSRegularExpression(pattern: #"^(\d{4})-(\d{2})-(\d{2})[Tt](\d{2}):(\d{2}):(\d{2})(?:\.(\d+))?([Zz]|([+-])(\d{2}):?(\d{2}))$"#)
}()

public func parseIsoTimestampMs(_ iso: String) -> Int64? {
    let trimmed = iso.trimmingCharacters(in: .whitespacesAndNewlines)
    guard !trimmed.isEmpty else { return nil }
    let nsRange = NSRange(trimmed.startIndex..., in: trimmed)
    if let m = isoTimestampRegex.firstMatch(in: trimmed, range: nsRange) {
        func groupStr(_ idx: Int) -> String? {
            let r = m.range(at: idx)
            guard r.location != NSNotFound, let range = Range(r, in: trimmed) else { return nil }
            return String(trimmed[range])
        }
        func groupInt(_ idx: Int, default def: Int = 0) -> Int {
            groupStr(idx).flatMap { Int($0) } ?? def
        }
        let year = groupInt(1), month = groupInt(2), day = groupInt(3)
        let hour = groupInt(4), minute = groupInt(5), second = groupInt(6)
        var offsetSec = 0
        if let tz = groupStr(8), tz != "Z", tz != "z" {
            let oh = groupInt(10), om = groupInt(11)
            let sign = tz == "-" ? -1 : 1
            offsetSec = sign * (oh * 3600 + om * 60)
        }
        guard let tz = TimeZone(secondsFromGMT: offsetSec) else { return nil }
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = tz
        var comps = DateComponents()
        comps.calendar = cal
        comps.timeZone = tz
        comps.year = year
        comps.month = month
        comps.day = day
        comps.hour = hour
        comps.minute = minute
        comps.second = second
        if let date = cal.date(from: comps) {
            let outY = cal.component(.year, from: date)
            let outM = cal.component(.month, from: date)
            let outD = cal.component(.day, from: date)
            if outY == year && outM == month && outD == day && year >= 1 {
                let epochSec = Int64(date.timeIntervalSince1970.rounded())
                var msFrac: Int64 = 0
                if let frac = groupStr(7), !frac.isEmpty {
                    var digits = String(frac.prefix(3))
                    while digits.count < 3 { digits.append("0") }
                    msFrac = Int64(digits) ?? 0
                }
                return epochSec * 1000 + msFrac
            }
        }
        return nil
    }
    let f = ISO8601DateFormatter()
    f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
    if let d = f.date(from: trimmed) { return Int64((d.timeIntervalSince1970 * 1000).rounded()) }
    f.formatOptions = [.withInternetDateTime]
    if let d = f.date(from: trimmed) { return Int64((d.timeIntervalSince1970 * 1000).rounded()) }
    return nil
}

private func nonZeroUnixMilli(_ iso: String) -> Int64 {
    let t = iso.trimmingCharacters(in: .whitespacesAndNewlines)
    if t.isEmpty || t.hasPrefix("0001-") { return 0 }
    guard let ms = parseIsoTimestampMs(t), ms > -62_135_596_800_000 else { return 0 }
    return ms
}

private func isGoUnicodeSpace(_ v: UInt32) -> Bool {
    switch v {
    case 0x09...0x0D, 0x20, 0x85, 0xA0, 0x1680, 0x2000...0x200A, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000:
        return true
    default:
        return false
    }
}

private func normalizeComposerDraftText(_ text: String, maxRunes: Int) -> String {
    let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
    if trimmed.isEmpty { return "" }
    let limit = maxRunes > 0 ? maxRunes : 120
    var out = String.UnicodeScalarView()
    var inSpace = false
    var runesWritten = 0
    var truncated = false
    for r in trimmed.unicodeScalars {
        if isGoUnicodeSpace(r.value) {
            if !inSpace && runesWritten > 0 {
                if runesWritten >= limit {
                    truncated = true
                    break
                }
                out.append(" ")
                runesWritten += 1
                inSpace = true
            }
            continue
        }
        inSpace = false
        if runesWritten >= limit {
            truncated = true
            break
        }
        out.append(r)
        runesWritten += 1
    }
    var outStr = String(out)
    while outStr.hasSuffix(" ") { outStr.removeLast() }
    return truncated ? outStr + "…" : outStr
}

private func normalizeLiveStatusDetail(_ raw: String, maxRunes: Int) -> String {
    let fields = raw.split(whereSeparator: { $0.isWhitespace }).map(String.init)
    if fields.isEmpty { return "" }
    let s = fields.joined(separator: " ")
    let limit = maxRunes > 0 ? maxRunes : 64
    let runes = Array(s.unicodeScalars)
    if runes.count <= limit { return s }
    if limit <= 1 { return "…" }
    return String(String.UnicodeScalarView(runes[0..<(limit - 1)])) + "…"
}

private func firstNonEmptyStr(_ vals: String?...) -> String {
    for v in vals {
        if let t = v?.trimmingCharacters(in: .whitespacesAndNewlines), !t.isEmpty { return t }
    }
    return ""
}

private func effectiveLastTurnHarness(_ sess: Session) -> String {
    let h = sess.lastTurnHarness.trimmingCharacters(in: .whitespacesAndNewlines)
    return h.isEmpty ? sess.harness.trimmingCharacters(in: .whitespacesAndNewlines) : h
}

private struct LatestSubagentTurnInfo {
    var turnId: String = ""
    var minSeq: Int64 = 0
    var maxSeq: Int64 = 0
}

private func resolveLatestTimelineTurn(_ tl: SessionTimeline?) -> LatestSubagentTurnInfo {
    guard let tl else { return LatestSubagentTurnInfo() }
    var bestSeq: Int64 = 0
    var bestTurnId = ""
    var sequencedTurns = Set<String>()
    var minSeqByTurn: [String: Int64] = [:]
    var maxSeqByTurn: [String: Int64] = [:]
    var superseded = Set<String>()
    var sliceTails: [String] = []

    func recordTurnSeq(_ tid: String, _ seq: Int64) {
        if tid.isEmpty || seq <= 0 { return }
        sequencedTurns.insert(tid)
        if let prev = minSeqByTurn[tid] { minSeqByTurn[tid] = min(prev, seq) } else { minSeqByTurn[tid] = seq }
        if let prev = maxSeqByTurn[tid] { maxSeqByTurn[tid] = max(prev, seq) } else { maxSeqByTurn[tid] = seq }
    }
    func isCompleted(_ tid: String) -> Bool {
        !tid.isEmpty && tl.turns[tid]?.completed == true
    }
    func mergeSlice(_ sliceBestSeq: Int64, _ sliceBestTurn: String, _ sliceTail: String, _ sliceTurns: [String]) {
        if sliceBestSeq > 0 && !sliceBestTurn.isEmpty {
            if sliceBestSeq > bestSeq {
                bestSeq = sliceBestSeq
                bestTurnId = sliceBestTurn
            } else if sliceBestSeq == bestSeq && sliceBestTurn != bestTurnId {
                if isCompleted(bestTurnId) && !isCompleted(sliceBestTurn) {
                    bestTurnId = sliceBestTurn
                }
            }
        }
        if !sliceTail.isEmpty {
            for tid in sliceTurns where !tid.isEmpty && tid != sliceTail {
                superseded.insert(tid)
            }
            sliceTails.append(sliceTail)
        }
    }

    if !tl.messages.isEmpty {
        var sBestSeq: Int64 = 0, sBestTurn = "", sTail = ""
        var sTurns: [String] = []
        for m in tl.messages {
            let tid = m.turnId.trimmingCharacters(in: .whitespacesAndNewlines)
            if tid.isEmpty { continue }
            sTail = tid; sTurns.append(tid)
            recordTurnSeq(tid, m.seq); recordTurnSeq(tid, m.lastSeq)
            let seq = max(m.seq, m.lastSeq)
            if seq > 0 && seq >= sBestSeq { sBestSeq = seq; sBestTurn = tid }
        }
        mergeSlice(sBestSeq, sBestTurn, sTail, sTurns)
    }
    if !tl.thoughts.isEmpty {
        var sBestSeq: Int64 = 0, sBestTurn = "", sTail = ""
        var sTurns: [String] = []
        for th in tl.thoughts {
            let tid = th.turnId.trimmingCharacters(in: .whitespacesAndNewlines)
            if tid.isEmpty { continue }
            sTail = tid; sTurns.append(tid)
            recordTurnSeq(tid, th.seq); recordTurnSeq(tid, th.lastSeq)
            let seq = max(th.seq, th.lastSeq)
            if seq > 0 && seq >= sBestSeq { sBestSeq = seq; sBestTurn = tid }
        }
        mergeSlice(sBestSeq, sBestTurn, sTail, sTurns)
    }
    if !tl.toolCalls.isEmpty {
        var sBestSeq: Int64 = 0, sBestTurn = "", sTail = ""
        var sTurns: [String] = []
        for tc in tl.toolCalls {
            let tid = tc.turnId.trimmingCharacters(in: .whitespacesAndNewlines)
            if tid.isEmpty { continue }
            sTail = tid; sTurns.append(tid)
            recordTurnSeq(tid, tc.seq); recordTurnSeq(tid, tc.lastSeq)
            let seq = max(tc.seq, tc.lastSeq)
            if seq > 0 && seq >= sBestSeq { sBestSeq = seq; sBestTurn = tid }
        }
        mergeSlice(sBestSeq, sBestTurn, sTail, sTurns)
    }
    if !tl.workLog.isEmpty {
        var sBestSeq: Int64 = 0, sBestTurn = "", sTail = ""
        var sTurns: [String] = []
        for wl in tl.workLog {
            let tid = wl.turnId.trimmingCharacters(in: .whitespacesAndNewlines)
            if tid.isEmpty { continue }
            sTail = tid; sTurns.append(tid)
            if wl.seq > 0 {
                recordTurnSeq(tid, wl.seq)
                if wl.seq >= sBestSeq { sBestSeq = wl.seq; sBestTurn = tid }
            }
        }
        mergeSlice(sBestSeq, sBestTurn, sTail, sTurns)
    }
    if let items = tl.activitySummary?.items, !items.isEmpty {
        var sBestSeq: Int64 = 0, sBestTurn = "", sTail = ""
        var sTurns: [String] = []
        for it in items {
            let tid = it.turnId.trimmingCharacters(in: .whitespacesAndNewlines)
            if tid.isEmpty { continue }
            sTail = tid; sTurns.append(tid)
            if it.seq > 0 {
                recordTurnSeq(tid, it.seq)
                if it.seq >= sBestSeq { sBestSeq = it.seq; sBestTurn = tid }
            }
        }
        mergeSlice(sBestSeq, sBestTurn, sTail, sTurns)
    }

    var tailTurnId = ""
    for tail in sliceTails {
        if superseded.contains(tail) { continue }
        if !tailTurnId.isEmpty && !isCompleted(tailTurnId) && isCompleted(tail) { continue }
        tailTurnId = tail
    }
    if tailTurnId.isEmpty && !sliceTails.isEmpty {
        tailTurnId = sliceTails.last!
    }

    var resolved = bestTurnId
    if bestSeq == 0 {
        resolved = tailTurnId
    } else if !tailTurnId.isEmpty && tailTurnId != bestTurnId && !sequencedTurns.contains(tailTurnId) && !isCompleted(tailTurnId) {
        if superseded.contains(bestTurnId) || isCompleted(bestTurnId) {
            resolved = tailTurnId
        }
    }
    return LatestSubagentTurnInfo(
        turnId: resolved,
        minSeq: minSeqByTurn[resolved] ?? 0,
        maxSeq: maxSeqByTurn[resolved] ?? 0
    )
}

// MARK: Activity summarization for subagent fallback (Go activity_summary.go mirror)

private func isActivityStatusActive(_ status: String) -> Bool {
    switch status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
    case "running", "in_progress", "pending": return true
    default: return false
    }
}

private func normalizeActivityStatus(_ status: String) -> String {
    let s = status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    switch s {
    case "", "running", "in_progress": return "running"
    case "pending", "queued": return "pending"
    case "done", "completed", "ok", "succeeded", "success": return "done"
    case "failed", "error", "cancelled", "canceled", "aborted", "denied": return "failed"
    default: return s
    }
}

private func normalizeToolBaseName(_ name: String) -> String {
    let s = name.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    if let idx = s.lastIndex(where: { $0 == ":" || $0 == "/" || $0 == "\\" }), s.index(after: idx) < s.endIndex {
        return String(s[s.index(after: idx)...])
    }
    return s
}

private func isSubagentSpawnToolName(_ name: String) -> Bool {
    let base = normalizeToolBaseName(name)
    switch base {
    case "subagent", "invoke_subagent", "spawn_agent", "task", "agent", "sub_agent", "delegate", "dispatch_agent":
        return true
    default:
        if base.hasPrefix("run ") {
            let sub = String(base.dropFirst(4)).trimmingCharacters(in: .whitespacesAndNewlines)
            return ["subagent", "invoke_subagent", "spawn_agent", "sub_agent", "dispatch_agent"].contains(sub)
        }
        return false
    }
}

private func isFollowUpToolName(_ name: String) -> Bool {
    let base = normalizeToolBaseName(name)
    if base == "send_message" { return true }
    return base.hasPrefix("run ") && base.dropFirst(4).trimmingCharacters(in: .whitespacesAndNewlines) == "send_message"
}

private func isGenericCollabName(_ s: String) -> Bool {
    var base = normalizeToolBaseName(s)
    if base.hasPrefix("run ") { base = String(base.dropFirst(4)).trimmingCharacters(in: .whitespacesAndNewlines) }
    switch base {
    case "", "subagent", "invoke_subagent", "spawn_agent", "send_message", "define_subagent",
         "task", "agent", "sub_agent", "delegate", "dispatch_agent", "collab_agent", "tool":
        return true
    default:
        return false
    }
}

private func classifyActivityCategory(_ kind: String, _ name: String) -> String {
    let k = kind.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    switch k {
    case "subagent", "agent", "collab_agent": return ProtocolConstants.activityCategorySubagent
    case "command", "execute", "shell", "bash", "terminal": return ProtocolConstants.activityCategoryCommand
    case "edit", "write", "patch", "delete", "create", "file_edit", "file_change": return ProtocolConstants.activityCategoryEdit
    case "read", "search", "mcp", "web_search", "fetch", "think", "handoff": return ProtocolConstants.activityCategoryTool
    default: break
    }
    let base = normalizeToolBaseName(name)
    switch base {
    case "bash", "shell", "sh", "zsh", "pwsh", "powershell", "cmd", "exec", "execute", "run_command", "run_shell_command", "terminal", "run_tests":
        return ProtocolConstants.activityCategoryCommand
    case "edit", "edit_file", "write", "write_file", "write_to_file", "apply_patch", "patch", "str_replace", "replace_file_content", "multi_replace_file_content", "create_file", "delete_file", "remove_file":
        return ProtocolConstants.activityCategoryEdit
    case "subagent", "invoke_subagent", "spawn_agent", "task", "agent", "sub_agent", "delegate", "dispatch_agent":
        return ProtocolConstants.activityCategorySubagent
    default:
        return isSubagentSpawnToolName(name) ? ProtocolConstants.activityCategorySubagent : ProtocolConstants.activityCategoryTool
    }
}

private func normalizeActivityKind(_ rawKind: String, _ cat: String) -> String {
    let k = rawKind.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    if k.isEmpty { return cat }
    if k == "execute" { return "command" }
    return k
}

private func isGenericCommandTitle(_ title: String) -> Bool {
    ["", "bash", "shell", "sh", "zsh", "cmd", "pwsh", "powershell", "command", "execute", "run_command", "terminal"].contains(normalizeToolBaseName(title))
}

private func isGenericEditTitle(_ title: String) -> Bool {
    ["", "edit", "edit_file", "write", "write_file", "apply_patch", "patch", "file_edit", "file_change"].contains(normalizeToolBaseName(title))
}

private func cleanSingleLine(_ s: String, maxRunes: Int) -> String {
    let trimmed = s.trimmingCharacters(in: .whitespacesAndNewlines)
    if trimmed.isEmpty { return "" }
    var out = ""
    var inSpace = false
    for ch in trimmed {
        if ch == "\r" || ch == "\n" || ch == "\t" || ch == " " {
            if !inSpace { out.append(" "); inSpace = true }
            continue
        }
        inSpace = false
        out.append(ch)
    }
    out = out.trimmingCharacters(in: .whitespacesAndNewlines)
    if maxRunes > 0 {
        let runes = Array(out.unicodeScalars)
        if runes.count > maxRunes {
            let prefix = String(String.UnicodeScalarView(runes[0..<max(0, maxRunes - 1)])).trimmingCharacters(in: .whitespacesAndNewlines)
            return prefix + "…"
        }
    }
    return out
}

private func formatOutputPreview(_ raw: String, maxRunes: Int) -> String {
    var trimmed = raw
    while trimmed.hasSuffix("\r") || trimmed.hasSuffix("\n") { trimmed.removeLast() }
    if trimmed.isEmpty || maxRunes <= 0 { return trimmed }
    let runes = Array(trimmed.unicodeScalars)
    if runes.count <= maxRunes { return trimmed }
    var cut = String(String.UnicodeScalarView(runes[0..<maxRunes]))
    while let last = cut.last, last == " " || last == "\t" || last == "\r" || last == "\n" { cut.removeLast() }
    return cut + "…"
}

private func pathCleanGo(_ p: String) -> String {
    // Minimal POSIX path.Clean for relative/absolute slash-separated paths.
    var path = p.replacingOccurrences(of: "\\", with: "/")
    let rooted = path.hasPrefix("/")
    var parts: [String] = []
    for seg in path.split(separator: "/", omittingEmptySubsequences: true).map(String.init) {
        if seg == "." { continue }
        if seg == ".." {
            if let last = parts.last, last != ".." { parts.removeLast() } else if !rooted { parts.append("..") }
        } else {
            parts.append(seg)
        }
    }
    path = (rooted ? "/" : "") + parts.joined(separator: "/")
    if path.isEmpty { return "." }
    return path
}

private func normalizeActivityPathKey(_ p: String) -> String {
    let clean = p.trimmingCharacters(in: .whitespacesAndNewlines).replacingOccurrences(of: "\\", with: "/")
    if clean.isEmpty { return "" }
    var c = pathCleanGo(clean)
    if c == "." || c == "/" { return "" }
    if c.hasPrefix("./") { c = String(c.dropFirst(2)) }
    return c
}

private func mergeLocationsAndPaths(_ locs: [FileLocation], _ extraPaths: [String]) -> ([FileLocation], [String]) {
    var outLocs: [FileLocation] = []
    var outPaths: [String] = []
    var seenLoc = Set<String>()
    var seenPath = Set<String>()
    for loc in locs {
        let p = loc.path.trimmingCharacters(in: .whitespacesAndNewlines)
        if p.isEmpty { continue }
        let norm = normalizeActivityPathKey(p)
        let locKey = "\(norm):\(loc.startLine):\(loc.endLine)"
        if !seenLoc.contains(locKey) {
            seenLoc.insert(locKey)
            outLocs.append(FileLocation(path: p, startLine: loc.startLine, endLine: loc.endLine))
        }
        if !norm.isEmpty && !seenPath.contains(norm) {
            seenPath.insert(norm)
            outPaths.append(p)
        }
    }
    for rawP in extraPaths {
        let p = rawP.trimmingCharacters(in: .whitespacesAndNewlines)
        let norm = normalizeActivityPathKey(p)
        if norm.isEmpty || seenPath.contains(norm) { continue }
        seenPath.insert(norm)
        outPaths.append(p)
    }
    return (outLocs, outPaths)
}

private func formatFallbackFilesTitle(_ paths: [String], _ fallback: String) -> String {
    if paths.isEmpty { return fallback }
    var bases: [String] = []
    for p in paths {
        let clean = p.trimmingCharacters(in: .whitespacesAndNewlines).replacingOccurrences(of: "\\", with: "/")
        if clean.isEmpty { continue }
        let b = goPosixPathBase(clean)
        if !b.isEmpty { bases.append(b) }
        if bases.count == 3 { break }
    }
    if bases.isEmpty { return fallback }
    if paths.count > bases.count {
        return "\(bases.joined(separator: ", ")) +\(paths.count - bases.count)"
    }
    return bases.joined(separator: ", ")
}

private func jsonValueObject(_ v: JSONValue?) -> [String: Any]? {
    guard let v, case .object(let o) = v else { return nil }
    var out: [String: Any] = [:]
    for (k, val) in o { out[k] = jsonValueToAny(val) }
    return out
}

private func jsonValueToAny(_ v: JSONValue) -> Any {
    switch v {
    case .string(let s): return s
    case .number(let n): return n
    case .int64(let i): return i
    case .bool(let b): return b
    case .null: return NSNull()
    case .array(let a): return a.map(jsonValueToAny)
    case .object(let o):
        var d: [String: Any] = [:]
        for (k, val) in o { d[k] = jsonValueToAny(val) }
        return d
    }
}

private func extractCommandFromInput(_ input: JSONValue?) -> String {
    guard let obj = jsonValueObject(input) else { return "" }
    for key in ["command", "cmd", "CommandLine", "command_line", "script"] {
        if let s = obj[key] as? String, !s.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return s.trimmingCharacters(in: .whitespacesAndNewlines)
        }
    }
    if let argv = obj["argv"] as? [Any], !argv.isEmpty {
        var parts: [String] = []
        for a in argv {
            if let s = a as? String, !s.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                parts.append(s.trimmingCharacters(in: .whitespacesAndNewlines))
            }
        }
        if !parts.isEmpty { return parts.joined(separator: " ") }
    }
    return ""
}

private func extractSearchQuery(_ input: JSONValue?) -> String {
    guard let obj = jsonValueObject(input) else { return "" }
    for key in ["query", "Query", "pattern", "regex", "search"] {
        if let s = obj[key] as? String, !s.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return s.trimmingCharacters(in: .whitespacesAndNewlines)
        }
    }
    return ""
}

private func buildToolCallTitle(cat: String, name: String, cmd: String, input: JSONValue?, locs: [FileLocation], paths: [String]) -> String {
    let cleanName = name.trimmingCharacters(in: .whitespacesAndNewlines)
    switch cat {
    case ProtocolConstants.activityCategoryCommand:
        if !cmd.isEmpty { return cleanSingleLine(cmd, maxRunes: 160) }
    case ProtocolConstants.activityCategoryEdit:
        if !paths.isEmpty && isGenericEditTitle(cleanName) { return formatFallbackFilesTitle(paths, cleanName) }
    default:
        let q = extractSearchQuery(input)
        if !q.isEmpty && !cleanName.isEmpty { return cleanSingleLine(cleanName + " · " + q, maxRunes: 160) }
    }
    if !cleanName.isEmpty { return cleanSingleLine(cleanName, maxRunes: 160) }
    if let first = locs.first, !first.path.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
        return goPosixPathBase(first.path.trimmingCharacters(in: .whitespacesAndNewlines))
    }
    return cat
}

private func choosePreferredTitle(_ existing: ActivityItem, _ wlTitle: String) -> String {
    if wlTitle.isEmpty || wlTitle == existing.id { return existing.title }
    switch existing.category {
    case ProtocolConstants.activityCategoryCommand:
        if !existing.command.isEmpty { return cleanSingleLine(existing.command, maxRunes: 160) }
        return isGenericCommandTitle(wlTitle) ? existing.title : wlTitle
    case ProtocolConstants.activityCategoryEdit:
        return isGenericEditTitle(wlTitle) ? existing.title : wlTitle
    default:
        return wlTitle.caseInsensitiveCompare(existing.name) == .orderedSame ? existing.title : wlTitle
    }
}

private func mergeActivityStatus(_ a: String, _ b: String) -> String {
    let na = normalizeActivityStatus(a), nb = normalizeActivityStatus(b)
    if na == "failed" || nb == "failed" { return "failed" }
    if na == "done" || nb == "done" { return "done" }
    if na == "running" || nb == "running" { return "running" }
    return nb.isEmpty ? na : nb
}

private func mergeActivityItems(_ base: ActivityItem, _ incoming: ActivityItem) -> ActivityItem {
    var out = base
    if out.turnId.isEmpty { out.turnId = incoming.turnId }
    if out.seq == 0 { out.seq = incoming.seq }
    if out.name.isEmpty { out.name = incoming.name }
    if out.command.isEmpty { out.command = incoming.command }
    if out.summary.isEmpty { out.summary = incoming.summary }
    if out.inputText.isEmpty { out.inputText = incoming.inputText }
    if !incoming.output.isEmpty { out.output = incoming.output }
    if !incoming.title.isEmpty && (out.title.isEmpty || out.title == out.id) { out.title = incoming.title }
    let (locs, paths) = mergeLocationsAndPaths(out.locations + incoming.locations, out.filePaths + incoming.filePaths)
    out.locations = locs
    out.filePaths = paths
    out.additions = max(out.additions, incoming.additions)
    out.deletions = max(out.deletions, incoming.deletions)
    out.status = mergeActivityStatus(out.status, incoming.status)
    out.active = isActivityStatusActive(out.status)
    if !incoming.approvalDecision.isEmpty { out.approvalDecision = incoming.approvalDecision }
    if !incoming.accessKind.isEmpty && (out.accessKind.isEmpty || out.accessKind == "read") { out.accessKind = incoming.accessKind }
    if let tsA = nonZeroTimestampMs(out.startedAt), let tsB = nonZeroTimestampMs(incoming.startedAt), tsB < tsA {
        out.startedAt = incoming.startedAt
    } else if out.startedAt.isEmpty {
        out.startedAt = incoming.startedAt
    }
    if let uA = nonZeroTimestampMs(out.updatedAt), let uB = nonZeroTimestampMs(incoming.updatedAt), uB > uA {
        out.updatedAt = incoming.updatedAt
    } else if out.updatedAt.isEmpty {
        out.updatedAt = incoming.updatedAt
    }
    if let s = nonZeroTimestampMs(out.startedAt), let u = nonZeroTimestampMs(out.updatedAt), u > s {
        out.durationMs = u - s
    } else if incoming.durationMs > out.durationMs {
        out.durationMs = incoming.durationMs
    }
    return out
}

private func nonZeroTimestampMs(_ s: String) -> Int64? {
    let t = s.trimmingCharacters(in: .whitespacesAndNewlines)
    if t.isEmpty || t.hasPrefix("0001-") { return nil }
    return parseIsoTimestampMs(t)
}

private func computeSubagentDurationMs(start: String, end: String) -> Int64 {
    guard let s = nonZeroTimestampMs(start), let u = nonZeroTimestampMs(end), u > s else { return 0 }
    return u - s
}

// MARK: SubagentCollab construction (Go subagent_collab.go subset used by active subagent rollup)

private func lookupCollabField(_ raw: [String: Any], _ ci: [String: Any], _ keys: [String]) -> Any? {
    for k in keys where raw[k] != nil { return raw[k] }
    for k in keys where ci[k.lowercased()] != nil { return ci[k.lowercased()] }
    return nil
}

private func getCollabString(_ raw: [String: Any], _ ci: [String: Any], _ keys: [String]) -> String {
    for k in keys {
        if let s = raw[k] as? String, !s.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return s.trimmingCharacters(in: .whitespacesAndNewlines)
        }
    }
    for k in keys {
        if let s = ci[k.lowercased()] as? String, !s.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return s.trimmingCharacters(in: .whitespacesAndNewlines)
        }
    }
    return ""
}

private func parseCollabInputDict(_ input: JSONValue?, _ itemInputText: String) -> [String: Any] {
    if let obj = jsonValueObject(input), !obj.isEmpty { return obj }
    if !itemInputText.isEmpty, let data = itemInputText.data(using: .utf8),
       let obj = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any], !obj.isEmpty {
        return obj
    }
    return [:]
}

private func caseInsensitiveMap(_ raw: [String: Any]) -> [String: Any] {
    var ci: [String: Any] = [:]
    for (k, v) in raw where ci[k.lowercased()] == nil { ci[k.lowercased()] = v }
    return ci
}

private func isCollabInputTruncated(_ raw: [String: Any], _ ci: [String: Any]) -> Bool {
    (lookupCollabField(raw, ci, ["_truncated"]) as? Bool) ?? false
}

private func mapCollabTypeCode(_ raw: String) -> (String, String) {
    let t = raw.trimmingCharacters(in: .whitespacesAndNewlines)
    if t.isEmpty { return ("", "") }
    switch t.lowercased() {
    case "self", "default", "general", "generalist", "general-purpose", "general_purpose", "worker", "coding": return ("generalist", "")
    case "research", "researcher", "explore", "explorer", "scout": return ("research", "")
    case "image", "image-generator", "image_generator", "imagegen": return ("image", "")
    case "review", "reviewer", "code-reviewer", "code_reviewer", "audit", "auditor": return ("reviewer", "")
    default: return ("custom", t)
    }
}

private func mapCollabModelCode(_ raw: String) -> (String, String) {
    let t = raw.trimmingCharacters(in: .whitespacesAndNewlines)
    if t.isEmpty { return ("", "") }
    switch t.lowercased() {
    case "inherit", "same", "default": return ("same", "")
    case "pro": return ("pro", "")
    case "flash": return ("flash", "")
    case "flash_lite", "flash-lite", "flashlite": return ("flash_lite", "")
    default: return ("custom", t)
    }
}

private func cleanCollabDisplayName(_ s: String) -> String {
    let norm = s.replacingOccurrences(of: "\r\n", with: "\n").replacingOccurrences(of: "\r", with: "\n")
    var firstLine = ""
    for line in norm.split(separator: "\n", omittingEmptySubsequences: false).map(String.init) {
        let t = line.trimmingCharacters(in: .whitespacesAndNewlines)
        if !t.isEmpty { firstLine = t; break }
    }
    var out = cleanSingleLine(firstLine, maxRunes: 0)
    while out.hasSuffix(".") || out.hasSuffix("。") { out.removeLast() }
    out = out.trimmingCharacters(in: .whitespacesAndNewlines)
    let runes = Array(out.unicodeScalars)
    return runes.count > 40 ? String(String.UnicodeScalarView(runes[0..<40])) : out
}

private func formatRoleDisplayName(_ role: String) -> String {
    let t = role.trimmingCharacters(in: .whitespacesAndNewlines)
    if t.isEmpty { return "" }
    let parts = t.split(whereSeparator: { ch -> Bool in
        if ch == "-" || ch == "_" { return true }
        return ch.unicodeScalars.contains(where: { isGoUnicodeSpace($0.value) })
    }).map(String.init)
    if parts.isEmpty { return cleanCollabDisplayName(t) }
    let mapped = parts.map { p -> String in
        var scal = Array(p.unicodeScalars)
        if let first = scal.first, let up = Unicode.Scalar(String(first).uppercased()) {
            scal[0] = up
            return String(String.UnicodeScalarView(scal))
        }
        return p
    }
    return cleanCollabDisplayName(mapped.joined(separator: " "))
}

private func normalizeCollabBriefText(_ s: String) -> String {
    if s.isEmpty { return "" }
    return s.replacingOccurrences(of: "\r\n", with: "\n").replacingOccurrences(of: "\r", with: "\n")
        .trimmingCharacters(in: .whitespacesAndNewlines)
}

private let reProgressLineRegex = try! NSRegularExpression(pattern: #"^(running\s+(agent|background\s+task)\b|spawned\b|\[progress\]\s*)"#, options: [.caseInsensitive])
private let reAsyncNoticeLineRegex = try! NSRegularExpression(pattern: #"^(the\s+subagent\s+(will\s+send\s+you\s+a\s+message|is\s+running\s+in\s+the\s+background|runs\s+asynchronously)\b|do\s+not\s+poll\b|you\s+will\s+be\s+notified\b)"#, options: [.caseInsensitive])
private let reConversationIDKVRegex = try! NSRegularExpression(pattern: #""conversation_?id"\s*:\s*"([^"]+)""#, options: [.caseInsensitive])
private let reMarkdownHeadingRegex = try! NSRegularExpression(pattern: #"^#{1,4}\s+(.+?)\s*#*$"#)
private let reAllCapsLabelOnlyRegex = try! NSRegularExpression(pattern: #"^([A-Z][A-Z0-9 _/-]{2,})[:：]\s*$"#)
private let reAllCapsLabelLineRegex = try! NSRegularExpression(pattern: #"^([A-Z][A-Z0-9 _/-]{3,})[:：]\s+(.+)$"#)
private let reKnownLabelOnlyRegex = try! NSRegularExpression(pattern: #"^(deliverables?|background|context|ground truth|task|goal|objective|scope|constraints?|rules?|guidelines?|safety rules?|workspace rules?|workspace safety rules?|important|acceptance criteria|verification|return|output|重要约束|工作约定|注意事项|安全规则|红线|禁止|背景|现状|上下文|任务|目标|需求|交付|交付物|返回|验收)[:：]\s*$"#, options: [.caseInsensitive])
private let reKnownLabelLineRegex = try! NSRegularExpression(pattern: #"^(deliverables?|background|context|ground truth|task|goal|objective|scope|constraints?|rules?|guidelines?|safety rules?|workspace rules?|workspace safety rules?|important|acceptance criteria|verification|return|output|重要约束|工作约定|注意事项|安全规则|红线|禁止|背景|现状|上下文|任务|目标|需求|交付|交付物|返回|验收)[:：]\s+(.+)$"#, options: [.caseInsensitive])
private let reTaskHeadingRegex = try! NSRegularExpression(pattern: #"^(task|goal|objective|任务|目标|需求)"#, options: [.caseInsensitive])
private let reGreetingOnlyRegex = try! NSRegularExpression(pattern: #"^(hi|hello|hey|你好|您好)[\s,!！，。.]*$"#, options: [.caseInsensitive])
private let reGreetingPrefixRegex = try! NSRegularExpression(pattern: #"^(hi|hello|hey|你好|您好)[\s,!！，]+"#, options: [.caseInsensitive])
private let reRoleBoilerplateRegex = try! NSRegularExpression(pattern: #"^you are\s+"#, options: [.caseInsensitive])

private func regexMatches(_ re: NSRegularExpression, _ s: String) -> Bool {
    re.firstMatch(in: s, range: NSRange(s.startIndex..., in: s)) != nil
}

private func regexGroup1(_ re: NSRegularExpression, _ s: String) -> String? {
    guard let m = re.firstMatch(in: s, range: NSRange(s.startIndex..., in: s)), m.numberOfRanges > 1,
          let r = Range(m.range(at: 1), in: s) else { return nil }
    return String(s[r])
}

private func regexGroup2(_ re: NSRegularExpression, _ s: String) -> String? {
    guard let m = re.firstMatch(in: s, range: NSRange(s.startIndex..., in: s)), m.numberOfRanges > 2,
          let r = Range(m.range(at: 2), in: s) else { return nil }
    return String(s[r])
}

private func regexReplaceAll(_ re: NSRegularExpression, _ s: String, _ template: String) -> String {
    re.stringByReplacingMatches(in: s, range: NSRange(s.startIndex..., in: s), withTemplate: template)
}

private func countUpperASCII(_ s: String) -> Int {
    s.unicodeScalars.filter { $0.value >= 65 && $0.value <= 90 }.count
}

private func matchBriefSectionHeader(_ trimLine: String) -> (String, String)? {
    if trimLine.isEmpty { return nil }
    if let h = regexGroup1(reMarkdownHeadingRegex, trimLine) {
        var heading = h.trimmingCharacters(in: .whitespacesAndNewlines)
        while heading.hasSuffix(":") || heading.hasSuffix("：") { heading.removeLast() }
        heading = heading.trimmingCharacters(in: .whitespacesAndNewlines)
        if !heading.isEmpty { return (heading, "") }
    }
    if let m = reKnownLabelOnlyRegex.firstMatch(in: trimLine, range: NSRange(trimLine.startIndex..., in: trimLine)), let r = Range(m.range(at: 1), in: trimLine) {
        return (String(trimLine[r]).trimmingCharacters(in: .whitespacesAndNewlines), "")
    }
    if let m = reAllCapsLabelOnlyRegex.firstMatch(in: trimLine, range: NSRange(trimLine.startIndex..., in: trimLine)), let r = Range(m.range(at: 1), in: trimLine) {
        let g = String(trimLine[r])
        if countUpperASCII(g) >= 2 { return (g.trimmingCharacters(in: .whitespacesAndNewlines), "") }
    }
    if let m = reKnownLabelLineRegex.firstMatch(in: trimLine, range: NSRange(trimLine.startIndex..., in: trimLine)),
       let r1 = Range(m.range(at: 1), in: trimLine), let r2 = Range(m.range(at: 2), in: trimLine) {
        return (String(trimLine[r1]).trimmingCharacters(in: .whitespacesAndNewlines), String(trimLine[r2]).trimmingCharacters(in: .whitespacesAndNewlines))
    }
    if let m = reAllCapsLabelLineRegex.firstMatch(in: trimLine, range: NSRange(trimLine.startIndex..., in: trimLine)),
       let r1 = Range(m.range(at: 1), in: trimLine), let r2 = Range(m.range(at: 2), in: trimLine) {
        let g1 = String(trimLine[r1]).trimmingCharacters(in: .whitespacesAndNewlines)
        if countUpperASCII(g1) >= 4 && g1.contains(" ") {
            return (g1, String(trimLine[r2]).trimmingCharacters(in: .whitespacesAndNewlines))
        }
    }
    return nil
}

private func classifyBriefSectionKind(_ heading: String, _ isFirst: Bool) -> String {
    let h = heading.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    if h.isEmpty { return isFirst ? "task" : "other" }
    for tok in ["safety", "rule", "constraint", "guideline", "warning", "important", "do not", "forbidden", "must not", "never ", "boundary", "red line", "约束", "规则", "约定", "注意事项", "红线", "禁止", "严禁"] where h.contains(tok) {
        return "rules"
    }
    for tok in ["return", "deliver", "output", "report", "acceptance", "verif", "返回", "交付", "验收", "产出", "汇报"] where h.contains(tok) {
        return "deliverable"
    }
    for tok in ["background", "context", "ground truth", "current", "existing", "architecture", "现状", "背景", "上下文"] where h.contains(tok) {
        return "context"
    }
    for tok in ["task", "goal", "objective", "scope", "mission", "assignment", "requirement", "任务", "目标", "范围", "需求", "分工"] where h.contains(tok) {
        return "task"
    }
    return isFirst ? "task" : "other"
}

private func parseBriefSectionsSimple(_ brief: String) -> [(heading: String, kind: String, body: String)] {
    let trimmed = brief.trimmingCharacters(in: .whitespacesAndNewlines)
    if trimmed.isEmpty { return [] }
    var rawSecs: [(String, String)] = []
    var curHeading = ""
    var curLines: [String] = []
    var inFence = false
    func flush() {
        let body = curLines.joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
        if !body.isEmpty { rawSecs.append((curHeading, body)) }
        curHeading = ""
        curLines = []
    }
    for line in trimmed.split(separator: "\n", omittingEmptySubsequences: false).map(String.init) {
        let t = line.trimmingCharacters(in: .whitespacesAndNewlines)
        if t.hasPrefix("```") || t.hasPrefix("~~~") {
            inFence.toggle()
            curLines.append(line)
            continue
        }
        if !inFence, let (heading, inlineBody) = matchBriefSectionHeader(t) {
            flush()
            curHeading = heading
            if !inlineBody.isEmpty { curLines.append(inlineBody) }
            continue
        }
        curLines.append(line)
    }
    flush()
    return rawSecs.enumerated().map { idx, pair in (pair.0, classifyBriefSectionKind(pair.0, idx == 0), pair.1) }
}

private func splitFirstSentence(_ s: String) -> (String, String) {
    let trimmed = s.trimmingCharacters(in: .whitespacesAndNewlines)
    if trimmed.isEmpty { return ("", "") }
    let runes = Array(trimmed.unicodeScalars)
    var inBacktick = false
    for (i, r) in runes.enumerated() {
        if r == "`" { inBacktick.toggle(); continue }
        if inBacktick { continue }
        switch r {
        case "。", "！", "？":
            return (String(String.UnicodeScalarView(runes[0...i])).trimmingCharacters(in: .whitespacesAndNewlines),
                    String(String.UnicodeScalarView(runes[(i + 1)...])).trimmingCharacters(in: .whitespacesAndNewlines))
        case ".", "!", "?":
            if i == runes.count - 1 {
                return (String(String.UnicodeScalarView(runes[0...i])).trimmingCharacters(in: .whitespacesAndNewlines), "")
            }
            if isGoUnicodeSpace(runes[i + 1].value) {
                if r == "." && i > 0 && i <= 2 && (48...57).contains(runes[i - 1].value) { continue }
                return (String(String.UnicodeScalarView(runes[0...i])).trimmingCharacters(in: .whitespacesAndNewlines),
                        String(String.UnicodeScalarView(runes[(i + 1)...])).trimmingCharacters(in: .whitespacesAndNewlines))
            }
        default:
            break
        }
    }
    return (trimmed, "")
}

private func extractSubstantiveParagraphs(_ text: String) -> [String] {
    let lines = text.replacingOccurrences(of: "\r\n", with: "\n").split(separator: "\n", omittingEmptySubsequences: false).map(String.init)
    var paras: [String] = []
    var cur: [String] = []
    var inFence = false
    func flush() {
        if cur.isEmpty { return }
        let joined = cleanSingleLine(cur.joined(separator: " "), maxRunes: 0)
        cur = []
        if joined.isEmpty || regexMatches(reGreetingOnlyRegex, joined) { return }
        paras.append(joined)
    }
    for rawLine in lines {
        var line = rawLine.trimmingCharacters(in: .whitespacesAndNewlines)
        if line.hasPrefix("```") || line.hasPrefix("~~~") { inFence.toggle(); flush(); continue }
        if inFence { continue }
        if line.isEmpty || line == "---" || line == "***" || line == "___" { flush(); continue }
        if line.hasPrefix("#") { flush(); continue }
        if regexMatches(reGreetingOnlyRegex, line) { flush(); continue }
        for prefix in ["- ", "* ", "• "] where line.hasPrefix(prefix) {
            flush()
            line = String(line.dropFirst(prefix.count)).trimmingCharacters(in: .whitespacesAndNewlines)
            if line.hasPrefix("**") { line = line.replacingOccurrences(of: "**", with: "") }
            break
        }
        cur.append(line)
    }
    flush()
    return paras
}

private func firstSubstantiveSentence(_ text: String) -> String {
    let paras = extractSubstantiveParagraphs(text)
    if paras.isEmpty { return "" }
    for (i, para) in paras.enumerated() {
        let candidate = regexReplaceAll(reGreetingPrefixRegex, para, "").trimmingCharacters(in: .whitespacesAndNewlines)
        if candidate.isEmpty { continue }
        if regexMatches(reRoleBoilerplateRegex, candidate) {
            let (_, rest) = splitFirstSentence(candidate)
            let restT = rest.trimmingCharacters(in: .whitespacesAndNewlines)
            if !restT.isEmpty { return splitFirstSentence(restT).0.trimmingCharacters(in: .whitespacesAndNewlines) }
            if i + 1 < paras.count { continue }
        }
        return splitFirstSentence(candidate).0.trimmingCharacters(in: .whitespacesAndNewlines)
    }
    return ""
}

private func extractAssignmentSummarySimple(
    descVal: String,
    titleVal: String,
    displayName: String,
    subTasks: [(name: String, agent: String, task: String)],
    wlSummary: String?,
    brief: String,
    sections: [(heading: String, kind: String, body: String)]
) -> String {
    if !descVal.isEmpty && !isGenericCollabName(descVal) { return cleanSingleLine(descVal, maxRunes: 120) }
    if subTasks.count > 1 {
        var labels: [String] = []
        for st in subTasks {
            if !st.name.isEmpty { labels.append(st.name) }
            else if !st.task.isEmpty { labels.append(firstSubstantiveSentence(st.task)) }
        }
        if labels.count == 2 { return cleanSingleLine(labels[0] + ", " + labels[1], maxRunes: 120) }
        if labels.count > 2 { return cleanSingleLine("\(labels[0]), \(labels[1]) +\(labels.count - 2)", maxRunes: 120) }
    }
    if let s = wlSummary, !s.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty, !isGenericCollabName(s) {
        return cleanSingleLine(s, maxRunes: 120)
    }
    if !titleVal.isEmpty && !isGenericCollabName(titleVal) && cleanCollabDisplayName(titleVal).caseInsensitiveCompare(displayName) != .orderedSame {
        return cleanSingleLine(titleVal, maxRunes: 120)
    }
    for sec in sections where !sec.heading.isEmpty && regexMatches(reTaskHeadingRegex, sec.heading.trimmingCharacters(in: .whitespacesAndNewlines)) {
        let s = firstSubstantiveSentence(sec.body)
        if !s.isEmpty { return cleanSingleLine(s, maxRunes: 120) }
    }
    for sec in sections where sec.kind != "rules" {
        let s = firstSubstantiveSentence(sec.body)
        if !s.isEmpty { return cleanSingleLine(s, maxRunes: 120) }
    }
    if !brief.isEmpty {
        let s = firstSubstantiveSentence(brief)
        if !s.isEmpty { return cleanSingleLine(s, maxRunes: 120) }
    }
    return ""
}

private func findBalancedJSONObjectEndBytes(_ bytes: [UInt8], start: Int) -> Int {
    var depth = 0, inStr = false, escaped = false
    var i = start
    while i < bytes.count {
        let c = bytes[i]
        if inStr {
            if escaped { escaped = false; i += 1; continue }
            if c == UInt8(ascii: "\\") { escaped = true; i += 1; continue }
            if c == UInt8(ascii: "\"") { inStr = false }
            i += 1
            continue
        }
        switch c {
        case UInt8(ascii: "\""): inStr = true
        case UInt8(ascii: "{"): depth += 1
        case UInt8(ascii: "}"):
            depth -= 1
            if depth == 0 { return i + 1 }
        default: break
        }
        i += 1
    }
    return -1
}

private let collabMetaOnlyKeys: Set<String> = [
    "conversationid", "conversation_id", "role", "typename", "type_name", "status", "model", "workspace", "agent_id", "id"
]

private func isCollabMetaOnlyMap(_ m: [String: Any]) -> Bool {
    if m.isEmpty { return false }
    return m.keys.allSatisfy { collabMetaOnlyKeys.contains($0.lowercased()) }
}

private func formatCollabHandoffPreview(_ raw: String, _ maxRunes: Int) -> String {
    formatOutputPreview(raw, maxRunes: maxRunes)
}

private func extractCollabOutputState(
    rawOut: String,
    wl: WorkLogPayload?,
    updatedAtIso: String
) -> (conversationID: String, updates: [CollabUpdate], handoff: String, matchedCreated: Bool) {
    var work = rawOut.replacingOccurrences(of: "\r\n", with: "\n").replacingOccurrences(of: "\r", with: "\n")
    var conversationID = ""
    var matchedCreated = false
    let marker = "created the following subagent:"
    if let range = work.range(of: marker, options: .caseInsensitive) {
        matchedCreated = true
        let afterMarker = range.upperBound
        if let brace = work[afterMarker...].firstIndex(of: "{") {
            let objStartByte = work.utf8.distance(from: work.startIndex, to: brace)
            let bytes = Array(work.utf8)
            let objEndByte = findBalancedJSONObjectEndBytes(bytes, start: objStartByte)
            if objEndByte > objStartByte {
                let jsonChunk = String(decoding: bytes[objStartByte..<objEndByte], as: UTF8.self)
                if let data = jsonChunk.data(using: .utf8), let meta = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any] {
                    let ci = caseInsensitiveMap(meta)
                    conversationID = getCollabString(meta, ci, ["conversationId", "conversation_id", "agent_id", "id"])
                }
                let fullBytes = bytes
                work = String(decoding: fullBytes[0..<objStartByte], as: UTF8.self) + String(decoding: fullBytes[objEndByte...], as: UTF8.self)
            } else {
                let afterIdx = work.utf8.distance(from: work.startIndex, to: range.lowerBound)
                let wBytes = Array(work.utf8)
                if let nl = wBytes[afterIdx...].firstIndex(of: UInt8(ascii: "\n")) {
                    work = String(decoding: wBytes[0..<afterIdx], as: UTF8.self) + String(decoding: wBytes[(nl + 1)...], as: UTF8.self)
                } else {
                    work = String(decoding: wBytes[0..<afterIdx], as: UTF8.self)
                }
            }
        } else {
            let afterIdx = work.utf8.distance(from: work.startIndex, to: range.lowerBound)
            let wBytes = Array(work.utf8)
            if let nl = wBytes[afterIdx...].firstIndex(of: UInt8(ascii: "\n")) {
                work = String(decoding: wBytes[0..<afterIdx], as: UTF8.self) + String(decoding: wBytes[(nl + 1)...], as: UTF8.self)
            } else {
                work = String(decoding: wBytes[0..<afterIdx], as: UTF8.self)
            }
        }
    }

    if conversationID.isEmpty, let cid = regexGroup1(reConversationIDKVRegex, rawOut) {
        conversationID = cid.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    var handoffLines: [String] = []
    var updates: [CollabUpdate] = []
    var seenUpdates = Set<String>()
    for rawLine in work.split(separator: "\n", omittingEmptySubsequences: false).map(String.init) {
        let trimLine = rawLine.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimLine.isEmpty {
            if !handoffLines.isEmpty { handoffLines.append("") }
            continue
        }
        if regexMatches(reAsyncNoticeLineRegex, trimLine) { continue }
        if regexMatches(reProgressLineRegex, trimLine) {
            if !seenUpdates.contains(trimLine) {
                seenUpdates.insert(trimLine)
                updates.append(CollabUpdate(text: trimLine, at: updatedAtIso))
            }
            continue
        }
        handoffLines.append(rawLine)
    }

    if let wl, isActivityStatusActive(wl.status) {
        let note = wl.summary.trimmingCharacters(in: .whitespacesAndNewlines)
        if !note.isEmpty && regexMatches(reProgressLineRegex, note) && !seenUpdates.contains(note) {
            seenUpdates.insert(note)
            updates.append(CollabUpdate(text: note, at: updatedAtIso))
        }
    }
    if updates.count > 3 { updates = Array(updates.suffix(3)) }

    var handoff = handoffLines.joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
    if handoff.hasPrefix("{") && handoff.hasSuffix("}"),
       let data = handoff.data(using: .utf8), let env = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any], !env.isEmpty {
        let ci = caseInsensitiveMap(env)
        if conversationID.isEmpty { conversationID = getCollabString(env, ci, ["conversationId", "conversation_id"]) }
        let unwrapped = getCollabString(env, ci, ["result", "output", "handoff", "response", "summary", "text"])
        if !unwrapped.isEmpty {
            handoff = unwrapped.trimmingCharacters(in: .whitespacesAndNewlines)
        } else if isCollabMetaOnlyMap(env) {
            handoff = ""
        }
    }
    if !handoff.isEmpty { handoff = formatCollabHandoffPreview(handoff, 4000) }
    return (conversationID, updates, handoff, matchedCreated)
}

private func resolveCollabPhase(kind: String, normalizedStatus: String, tcName: String, itemName: String, handoff: String, conversationID: String, matchedCreated: Bool) -> String {
    switch normalizedStatus {
    case "pending": return "pending"
    case "failed": return "failed"
    case "running": return "working"
    case "done":
        var base = normalizeToolBaseName(tcName)
        if base.isEmpty { base = normalizeToolBaseName(itemName) }
        if base.hasPrefix("run ") { base = String(base.dropFirst(4)).trimmingCharacters(in: .whitespacesAndNewlines) }
        if kind == ProtocolConstants.collabKindAssignment && handoff.isEmpty && (base == "invoke_subagent" || matchedCreated || !conversationID.isEmpty) {
            return "dispatched"
        }
        return "reported"
    default:
        return "working"
    }
}

private func extractCollabSubTasks(_ raw: [String: Any], _ ci: [String: Any]) -> [(name: String, agent: String, task: String)] {
    guard let arr = lookupCollabField(raw, ci, ["tasks", "Tasks"]) as? [Any] else { return [] }
    var out: [(String, String, String)] = []
    for elem in arr {
        guard let m = elem as? [String: Any], !m.isEmpty else { continue }
        let cim = caseInsensitiveMap(m)
        let name = getCollabString(m, cim, ["name", "id", "title"])
        let agent = getCollabString(m, cim, ["agent", "type", "subagent_type", "agent_type", "role"])
        let task = getCollabString(m, cim, ["task", "prompt", "description", "instructions"])
        if !name.isEmpty || !agent.isEmpty || !task.isEmpty {
            out.append((name, agent, task))
        }
    }
    return out
}

private func inferSubTasksRawType(_ subTasks: [(name: String, agent: String, task: String)]) -> String {
    if subTasks.isEmpty { return "" }
    if subTasks.count == 1 { return subTasks[0].agent }
    var commonCode = "", commonRaw = ""
    for st in subTasks {
        let ag = st.agent.trimmingCharacters(in: .whitespacesAndNewlines)
        if ag.isEmpty { continue }
        let (code, _) = mapCollabTypeCode(st.agent)
        if commonCode.isEmpty { commonCode = code; commonRaw = st.agent } else if commonCode != code { return "generalist" }
    }
    return commonRaw
}

private func synthesizeSubTasksBrief(_ ctxText: String, _ subTasks: [(name: String, agent: String, task: String)]) -> String {
    var sb = ""
    let ctx = ctxText.trimmingCharacters(in: .whitespacesAndNewlines)
    if !ctx.isEmpty { sb += "## Context\n\(ctx)\n\n" }
    if subTasks.count == 1 && !subTasks[0].task.isEmpty {
        if !sb.isEmpty { sb += "## Task\n" }
        sb += subTasks[0].task
        return sb
    }
    sb += "## Task\n"
    for (i, st) in subTasks.enumerated() {
        if i > 0 { sb += "\n" }
        if !st.name.isEmpty && !st.task.isEmpty { sb += "- **\(st.name)**: \(st.task)" }
        else if !st.name.isEmpty { sb += "- \(st.name)" }
        else { sb += "- \(st.task)" }
    }
    return sb
}

private func mergeSubagentRunMetaSimple(_ base: SubagentRunMeta?, _ incoming: SubagentRunMeta?) -> SubagentRunMeta? {
    if base == nil { return incoming }
    if incoming == nil { return base }
    var out = base!
    let inc = incoming!
    if !inc.childSessionId.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { out.childSessionId = inc.childSessionId.trimmingCharacters(in: .whitespacesAndNewlines) }
    if !inc.role.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { out.role = inc.role.trimmingCharacters(in: .whitespacesAndNewlines) }
    if !inc.harness.isEmpty { out.harness = inc.harness }
    if !inc.model.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { out.model = inc.model.trimmingCharacters(in: .whitespacesAndNewlines) }
    if !inc.reasoningEffort.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { out.reasoningEffort = inc.reasoningEffort.trimmingCharacters(in: .whitespacesAndNewlines) }
    if inc.ephemeral { out.ephemeral = true }
    if !inc.prompt.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { out.prompt = inc.prompt }
    if !inc.finalReply.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { out.finalReply = inc.finalReply }
    if inc.durationMs > 0 { out.durationMs = inc.durationMs }
    if inc.activeStreamMs > 0 { out.activeStreamMs = inc.activeStreamMs }
    if inc.ttftMs > 0 { out.ttftMs = inc.ttftMs }
    if inc.tokensPerSec > 0 { out.tokensPerSec = inc.tokensPerSec }
    if let u = inc.usage { out.usage = u }
    return out
}

private func mergeWorkLogPayloadSimple(_ existing: WorkLogPayload, _ incoming: WorkLogPayload) -> WorkLogPayload {
    var out = existing
    let incE = incoming.entryId.trimmingCharacters(in: .whitespacesAndNewlines)
    if !incE.isEmpty { out.entryId = incoming.entryId }
    let incT = incoming.turnId.trimmingCharacters(in: .whitespacesAndNewlines)
    if !incT.isEmpty { out.turnId = incoming.turnId }
    if incoming.seq > 0 && (out.seq == 0 || incoming.seq < out.seq) { out.seq = incoming.seq }
    if !incoming.kind.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { out.kind = incoming.kind }
    let t = incoming.title.trimmingCharacters(in: .whitespacesAndNewlines)
    if !t.isEmpty && (out.title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || isGenericCollabName(out.title) || !isGenericCollabName(t)) {
        out.title = incoming.title
    }
    if !incoming.summary.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
        out.summary = incoming.summary
    } else if isActivityStatusActive(existing.status) && !incoming.status.isEmpty && !isActivityStatusActive(incoming.status) && regexMatches(reProgressLineRegex, existing.summary.trimmingCharacters(in: .whitespacesAndNewlines)) {
        out.summary = ""
    }
    if !incoming.filePaths.isEmpty {
        let (_, paths) = mergeLocationsAndPaths([], out.filePaths + incoming.filePaths)
        out.filePaths = paths
    }
    out.additions = max(out.additions, incoming.additions)
    out.deletions = max(out.deletions, incoming.deletions)
    if !incoming.status.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
        out.status = out.status.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? incoming.status : mergeActivityStatus(out.status, incoming.status)
    }
    out.subagent = mergeSubagentRunMetaSimple(out.subagent, incoming.subagent)
    return out
}

private func buildSubagentCollabItem(tc: ToolCallState, wl: WorkLogPayload?, normalizedStatus: String, item: ActivityItem) -> SubagentCollabItem? {
    let isFollowUp = isFollowUpToolName(tc.name) || isFollowUpToolName(item.name)
    let isAssignment = !isFollowUp && (
        item.category == ProtocolConstants.activityCategorySubagent ||
            classifyActivityCategory(tc.kind, tc.name) == ProtocolConstants.activityCategorySubagent ||
            (wl != nil && (wl!.subagent != nil || classifyActivityCategory(wl!.kind, wl!.title) == ProtocolConstants.activityCategorySubagent))
    )
    if !isFollowUp && !isAssignment { return nil }

    let rawMap = parseCollabInputDict(tc.input, item.inputText)
    let ciMap = caseInsensitiveMap(rawMap)
    var out = SubagentCollabItem()
    out.kind = isFollowUp ? ProtocolConstants.collabKindFollowup : ProtocolConstants.collabKindAssignment
    out.briefTruncated = isCollabInputTruncated(rawMap, ciMap)
    if let bytes = (lookupCollabField(rawMap, ciMap, ["_original_bytes"]) as? NSNumber)?.intValue, bytes > 0 {
        out.briefOriginalBytes = bytes
    }
    out.recipient = getCollabString(rawMap, ciMap, ["Recipient", "recipient", "to", "agent_id", "target"])

    let updatedAtIso = nonZeroTimestampMs(item.updatedAt) != nil ? item.updatedAt : tc.updatedAt

    if isFollowUp {
        var brief = normalizeCollabBriefText(getCollabString(rawMap, ciMap, ["Message", "message", "Prompt", "prompt", "text", "body", "content"]))
        if brief.isEmpty, let w = wl, !w.summary.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            brief = normalizeCollabBriefText(w.summary)
        }
        if brief.unicodeScalars.count > 6000 {
            if out.briefOriginalBytes == 0 { out.briefOriginalBytes = brief.utf8.count }
            out.briefTruncated = true
            brief = String(String.UnicodeScalarView(brief.unicodeScalars.prefix(6000)))
        }
        out.brief = brief
        for line in brief.split(separator: "\n", omittingEmptySubsequences: false).map(String.init) {
            let clean = cleanSingleLine(line, maxRunes: 120)
            if !clean.isEmpty { out.summary = clean; break }
        }
        let rawOutput = tc.output.isEmpty ? item.output : tc.output
        let state = extractCollabOutputState(rawOut: rawOutput, wl: wl, updatedAtIso: updatedAtIso)
        out.conversationId = state.conversationID
        out.updates = state.updates
        out.handoff = state.handoff
        out.phase = resolveCollabPhase(kind: out.kind, normalizedStatus: normalizedStatus, tcName: tc.name, itemName: item.name, handoff: out.handoff, conversationID: out.conversationId, matchedCreated: state.matchedCreated)
        return out
    }

    let subTasks = extractCollabSubTasks(rawMap, ciMap)
    out.subTasks = subTasks.map { CollabSubTask(name: $0.name, agent: $0.agent, task: $0.task) }
    let subMeta = wl?.subagent
    var rawType = ""
    if let sm = subMeta {
        out.childSessionId = sm.childSessionId.trimmingCharacters(in: .whitespacesAndNewlines)
        out.role = sm.role.trimmingCharacters(in: .whitespacesAndNewlines)
        out.harness = sm.harness.trimmingCharacters(in: .whitespacesAndNewlines)
        out.effort = sm.reasoningEffort.trimmingCharacters(in: .whitespacesAndNewlines)
        out.ephemeral = sm.ephemeral
    }
    rawType = getCollabString(rawMap, ciMap, ["TypeName", "type_name", "agent_type", "subagent_type", "agent"])
    if rawType.isEmpty && subMeta != nil && !out.role.isEmpty { rawType = out.role }
    if rawType.isEmpty && !subTasks.isEmpty { rawType = inferSubTasksRawType(subTasks) }
    out.typeCode = mapCollabTypeCode(rawType).0
    out.typeRaw = mapCollabTypeCode(rawType).1
    if out.typeCode.isEmpty && subMeta != nil { out.typeCode = "generalist" }

    var rawModel = getCollabString(rawMap, ciMap, ["Model", "model"])
    if let sm = subMeta, !sm.model.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
        rawModel = sm.model.trimmingCharacters(in: .whitespacesAndNewlines)
    }
    let modelPair = mapCollabModelCode(rawModel)
    out.modelCode = modelPair.0
    out.modelRaw = modelPair.1
    if let sm = subMeta, !sm.model.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
        let m = sm.model.trimmingCharacters(in: .whitespacesAndNewlines)
        if out.modelRaw.isEmpty { out.modelRaw = m }
        out.modelDisplay = m
    }

    let roleVal = getCollabString(rawMap, ciMap, ["Role", "role"])
    let agentTypeVal = getCollabString(rawMap, ciMap, ["agent_type", "subagent_type"])
    let nameVal = getCollabString(rawMap, ciMap, ["name", "Name"])
    let titleVal = getCollabString(rawMap, ciMap, ["Title", "title"])
    let descVal = getCollabString(rawMap, ciMap, ["description", "Description"])

    if subMeta != nil, let w = wl, !w.title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty, w.title != item.id, !isGenericCollabName(w.title) {
        out.displayName = cleanCollabDisplayName(w.title)
        out.nameSource = "role"
    } else if subMeta != nil && !out.role.isEmpty && !isGenericCollabName(out.role) {
        out.displayName = formatRoleDisplayName(out.role)
        out.nameSource = "role"
    } else if !roleVal.isEmpty && !isGenericCollabName(roleVal) {
        out.displayName = cleanCollabDisplayName(roleVal)
        out.nameSource = "role"
    } else if !agentTypeVal.isEmpty && !isGenericCollabName(agentTypeVal) {
        out.displayName = cleanCollabDisplayName(agentTypeVal)
        out.nameSource = "agent_type"
    } else if !nameVal.isEmpty && !isGenericCollabName(nameVal) {
        out.displayName = cleanCollabDisplayName(nameVal)
        out.nameSource = "role"
    } else if subTasks.count == 1 && !subTasks[0].name.isEmpty && !isGenericCollabName(subTasks[0].name) {
        out.displayName = cleanCollabDisplayName(subTasks[0].name)
        out.nameSource = "role"
    } else if !titleVal.isEmpty && !isGenericCollabName(titleVal) {
        out.displayName = cleanCollabDisplayName(titleVal)
        out.nameSource = "role"
    } else if let w = wl, !w.title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty, w.title != item.id, !isGenericCollabName(w.title) {
        out.displayName = cleanCollabDisplayName(w.title)
        out.nameSource = "role"
    } else if rawMap.isEmpty && wl == nil && !item.title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && item.title != item.id && !isGenericCollabName(item.title) {
        out.displayName = cleanCollabDisplayName(item.title)
        out.nameSource = "role"
    } else if !descVal.isEmpty && !isGenericCollabName(descVal) {
        out.displayName = ""
        out.nameSource = "description"
    } else if !out.typeCode.isEmpty {
        out.displayName = ""
        out.nameSource = "type"
    } else {
        out.displayName = ""
        out.nameSource = "ordinal"
    }

    var brief = getCollabString(rawMap, ciMap, ["Prompt", "prompt", "Message", "message", "instructions", "task"])
    if let sm = subMeta, !sm.prompt.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { brief = sm.prompt }
    let ctxText = getCollabString(rawMap, ciMap, ["context", "Context"])
    if brief.isEmpty && !subTasks.isEmpty { brief = synthesizeSubTasksBrief(ctxText, subTasks) }
    else if brief.isEmpty && !ctxText.isEmpty { brief = ctxText }
    else if brief.isEmpty && !descVal.isEmpty { brief = descVal }
    else if brief.isEmpty, let w = wl, !w.summary.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { brief = w.summary }

    brief = normalizeCollabBriefText(brief)
    if brief.unicodeScalars.count > 6000 {
        if out.briefOriginalBytes == 0 { out.briefOriginalBytes = brief.utf8.count }
        out.briefTruncated = true
        brief = String(String.UnicodeScalarView(brief.unicodeScalars.prefix(6000)))
    }
    out.brief = brief
    let sections = parseBriefSectionsSimple(brief)

    var summaryWL: WorkLogPayload? = wl
    if subMeta != nil, let w = wl, !isActivityStatusActive(normalizedStatus), regexMatches(reProgressLineRegex, w.summary.trimmingCharacters(in: .whitespacesAndNewlines)), !out.brief.isEmpty {
        var cp = w
        cp.summary = ""
        summaryWL = cp
    }
    out.summary = extractAssignmentSummarySimple(
        descVal: descVal,
        titleVal: titleVal,
        displayName: out.displayName,
        subTasks: subTasks,
        wlSummary: summaryWL?.summary,
        brief: out.brief,
        sections: sections
    )

    let rawOutput = tc.output.isEmpty ? item.output : tc.output
    var state = extractCollabOutputState(rawOut: rawOutput, wl: wl, updatedAtIso: updatedAtIso)
    if let sm = subMeta, !sm.finalReply.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
        state.handoff = formatOutputPreview(normalizeCollabBriefText(sm.finalReply), maxRunes: 4000)
    }
    out.conversationId = state.conversationID
    out.updates = state.updates
    out.handoff = state.handoff
    out.phase = resolveCollabPhase(kind: out.kind, normalizedStatus: normalizedStatus, tcName: tc.name, itemName: item.name, handoff: out.handoff, conversationID: out.conversationId, matchedCreated: state.matchedCreated)
    return out
}

private func finalizeSubagentCollabPostPass(items: inout [ActivityItem], rawTCByIdx: [Int: ToolCallState], rawWLsByIdx: [Int: [WorkLogPayload]]) {
    if items.isEmpty { return }
    for i in items.indices {
        let tc = rawTCByIdx[i] ?? ToolCallState()
        let wls = rawWLsByIdx[i] ?? []
        var effectiveWL: WorkLogPayload?
        if wls.count == 1 { effectiveWL = wls[0] }
        else if wls.count > 1 {
            var m = wls[0]
            for next in wls.dropFirst() { m = mergeWorkLogPayloadSimple(m, next) }
            effectiveWL = m
        }
        if items[i].category != ProtocolConstants.activityCategorySubagent &&
            !isFollowUpToolName(items[i].name) &&
            !isFollowUpToolName(tc.name) &&
            (effectiveWL == nil || effectiveWL!.subagent == nil) {
            continue
        }
        guard var collab = buildSubagentCollabItem(tc: tc, wl: effectiveWL, normalizedStatus: items[i].status, item: items[i]) else { continue }
        if let ew = effectiveWL, let sm = ew.subagent, sm.durationMs > 0 { items[i].durationMs = sm.durationMs }

        if wls.count > 1 {
            var extra: [CollabUpdate] = []
            var seen = Set<String>()
            for u in collab.updates where !u.text.isEmpty { seen.insert(u.text) }
            for wl in wls.dropLast() {
                let note = wl.summary.trimmingCharacters(in: .whitespacesAndNewlines)
                if note.isEmpty || note == collab.summary || note == collab.brief || seen.contains(note) { continue }
                if isActivityStatusActive(wl.status) || regexMatches(reProgressLineRegex, note) {
                    seen.insert(note)
                    extra.append(CollabUpdate(text: note))
                }
            }
            for u in collab.updates where !seen.contains(u.text) {
                seen.insert(u.text)
                extra.append(u)
            }
            if extra.count > 3 { extra = Array(extra.suffix(3)) }
            collab.updates = extra
        }
        items[i].collab = collab
    }

    var turnOrdinals: [String: Int] = [:]
    for i in items.indices {
        guard items[i].category == ProtocolConstants.activityCategorySubagent, let c = items[i].collab, c.kind == ProtocolConstants.collabKindAssignment else { continue }
        let turnKey = items[i].turnId.trimmingCharacters(in: .whitespacesAndNewlines)
        let ord = (turnOrdinals[turnKey] ?? 0) + 1
        turnOrdinals[turnKey] = ord
        items[i].collab?.ordinal = ord
        items[i].collab?.toneIndex = (ord - 1) % 4
        if !c.displayName.isEmpty && c.nameSource != "description" {
            items[i].title = c.displayName
        } else if !c.summary.isEmpty {
            items[i].title = c.summary
        } else if isGenericCollabName(items[i].title) {
            items[i].title = "#\(ord)"
        }
    }

    func matchByID(_ cand: ActivityItem, _ recipient: String) -> Bool {
        guard cand.category == ProtocolConstants.activityCategorySubagent, let c = cand.collab, c.kind == ProtocolConstants.collabKindAssignment else { return false }
        let cid = c.conversationId.trimmingCharacters(in: .whitespacesAndNewlines)
        if !cid.isEmpty && cid.caseInsensitiveCompare(recipient) == .orderedSame { return true }
        let child = c.childSessionId.trimmingCharacters(in: .whitespacesAndNewlines)
        return !child.isEmpty && child.caseInsensitiveCompare(recipient) == .orderedSame
    }
    func matchByNameOrRole(_ cand: ActivityItem, _ recipient: String) -> Bool {
        guard cand.category == ProtocolConstants.activityCategorySubagent, let c = cand.collab, c.kind == ProtocolConstants.collabKindAssignment else { return false }
        let dn = c.displayName.trimmingCharacters(in: .whitespacesAndNewlines)
        if !dn.isEmpty && dn.caseInsensitiveCompare(recipient) == .orderedSame { return true }
        let role = c.role.trimmingCharacters(in: .whitespacesAndNewlines)
        return !role.isEmpty && role.caseInsensitiveCompare(recipient) == .orderedSame
    }

    for i in items.indices {
        guard let c = items[i].collab, c.kind == ProtocolConstants.collabKindFollowup else { continue }
        let recipient = c.recipient.trimmingCharacters(in: .whitespacesAndNewlines)
        var targetIdx = -1
        if !recipient.isEmpty {
            let turnID = items[i].turnId.trimmingCharacters(in: .whitespacesAndNewlines)
            let preds = Array((0..<i).reversed())
            let succs = Array((i + 1)..<items.count)
            for j in preds where items[j].turnId.trimmingCharacters(in: .whitespacesAndNewlines) == turnID && matchByID(items[j], recipient) { targetIdx = j; break }
            if targetIdx < 0 { for j in succs where items[j].turnId.trimmingCharacters(in: .whitespacesAndNewlines) == turnID && matchByID(items[j], recipient) { targetIdx = j; break } }
            if targetIdx < 0 { for j in preds where items[j].turnId.trimmingCharacters(in: .whitespacesAndNewlines) == turnID && matchByNameOrRole(items[j], recipient) { targetIdx = j; break } }
            if targetIdx < 0 { for j in succs where items[j].turnId.trimmingCharacters(in: .whitespacesAndNewlines) == turnID && matchByNameOrRole(items[j], recipient) { targetIdx = j; break } }
            let fuSeq = items[i].seq
            func isPriorOrUnsequenced(_ j: Int) -> Bool { fuSeq == 0 || items[j].seq == 0 || items[j].seq <= fuSeq }
            if targetIdx < 0 { for j in preds where matchByID(items[j], recipient) { targetIdx = j; break } }
            if targetIdx < 0 { for j in succs.reversed() where isPriorOrUnsequenced(j) && matchByID(items[j], recipient) { targetIdx = j; break } }
            if targetIdx < 0 { for j in preds where matchByNameOrRole(items[j], recipient) { targetIdx = j; break } }
            if targetIdx < 0 { for j in succs.reversed() where isPriorOrUnsequenced(j) && matchByNameOrRole(items[j], recipient) { targetIdx = j; break } }
        }

        let fuItemId = items[i].id
        let fuStartedAt = items[i].startedAt
        let fuTitleGeneric = isGenericCollabName(items[i].title)
        if targetIdx >= 0 {
            let targetId = items[targetIdx].id
            items[i].collab?.linkedItemId = targetId
            var text = c.brief.trimmingCharacters(in: .whitespacesAndNewlines)
            if text.isEmpty { text = c.summary.trimmingCharacters(in: .whitespacesAndNewlines) }
            if !text.isEmpty {
                items[targetIdx].collab?.followUps.append(CollabFollowUp(itemId: fuItemId, text: text, at: fuStartedAt))
            }
            if !c.summary.isEmpty && fuTitleGeneric { items[i].title = c.summary }
        } else {
            items[i].category = ProtocolConstants.activityCategoryTool
            items[i].collab?.linkedItemId = ""
            if !c.summary.isEmpty && fuTitleGeneric { items[i].title = c.summary }
        }
    }
}

private func summarizeActivityItems(toolCalls: [ToolCallState], workLog: [WorkLogPayload]) -> [ActivityItem] {
    if toolCalls.isEmpty && workLog.isEmpty { return [] }
    var items: [ActivityItem] = []
    var indexByTurnAndID: [String: Int] = [:]
    var unkeyedByID: [String: Int] = [:]
    var latestByID: [String: Int] = [:]
    var rawTCByIdx: [Int: ToolCallState] = [:]
    var rawWLsByIdx: [Int: [WorkLogPayload]] = [:]

    func activityKey(_ turnID: String, _ id: String) -> String { turnID + "\u{0}" + id }
    func lookupActivityIdx(_ turnID: String, _ id: String) -> Int {
        if id.isEmpty { return -1 }
        if !turnID.isEmpty {
            if let idx = indexByTurnAndID[activityKey(turnID, id)] { return idx }
            if let idx = unkeyedByID[id] { return idx }
            return -1
        }
        if let idx = unkeyedByID[id] { return idx }
        if let idx = latestByID[id] { return idx }
        return -1
    }
    func recordActivityIdx(_ turnID: String, _ id: String, _ idx: Int) {
        if id.isEmpty { return }
        latestByID[id] = idx
        if !turnID.isEmpty {
            indexByTurnAndID[activityKey(turnID, id)] = idx
            if unkeyedByID[id] == idx { unkeyedByID.removeValue(forKey: id) }
        } else {
            unkeyedByID[id] = idx
        }
    }

    for (i, tc) in toolCalls.enumerated() {
        var id = tc.toolCallId.trimmingCharacters(in: .whitespacesAndNewlines)
        if id.isEmpty { id = "tc-\(tc.seq)-\(i)" }
        let turnID = tc.turnId.trimmingCharacters(in: .whitespacesAndNewlines)
        let cat = classifyActivityCategory(tc.kind, tc.name)
        let status = normalizeActivityStatus(tc.status)
        let cmd = cat == ProtocolConstants.activityCategoryCommand ? extractCommandFromInput(tc.input) : ""
        let (locs, paths) = mergeLocationsAndPaths(tc.locations, [])
        let title = buildToolCallTitle(cat: cat, name: tc.name, cmd: cmd, input: tc.input, locs: locs, paths: paths)
        var inputPreview = tc.input?.toJSONString() ?? ""
        if inputPreview == "null" || inputPreview == "{}" { inputPreview = "" }
        let durMs = computeSubagentDurationMs(start: tc.timestamp, end: tc.updatedAt)
        let item = ActivityItem(
            id: id,
            turnId: turnID,
            seq: tc.seq,
            category: cat,
            accessKind: "",
            kind: normalizeActivityKind(tc.kind, cat),
            name: tc.name.trimmingCharacters(in: .whitespacesAndNewlines),
            title: title,
            command: cmd,
            summary: "",
            inputText: inputPreview,
            output: formatOutputPreview(tc.output, maxRunes: 2400),
            locations: locs,
            filePaths: paths,
            additions: max(0, tc.additions),
            deletions: max(0, tc.deletions),
            status: status,
            approvalDecision: tc.approvalDecision.trimmingCharacters(in: .whitespacesAndNewlines),
            active: isActivityStatusActive(status),
            startedAt: tc.timestamp,
            updatedAt: tc.updatedAt,
            durationMs: durMs
        )
        let existingIdx = lookupActivityIdx(turnID, id)
        if existingIdx >= 0 {
            items[existingIdx] = mergeActivityItems(items[existingIdx], item)
            recordActivityIdx(items[existingIdx].turnId, id, existingIdx)
            var prevTC = rawTCByIdx[existingIdx] ?? ToolCallState()
            if prevTC.input == nil && tc.input != nil { prevTC.input = tc.input }
            if !tc.output.isEmpty { prevTC.output = tc.output }
            if prevTC.name.isEmpty && !tc.name.isEmpty { prevTC.name = tc.name }
            if prevTC.kind.isEmpty && !tc.kind.isEmpty { prevTC.kind = tc.kind }
            let uOld = nonZeroTimestampMs(prevTC.updatedAt) ?? 0
            if let uNew = nonZeroTimestampMs(tc.updatedAt), uNew > uOld {
                prevTC.updatedAt = tc.updatedAt
            } else if prevTC.updatedAt.isEmpty {
                prevTC.updatedAt = tc.updatedAt
            }
            rawTCByIdx[existingIdx] = prevTC
        } else {
            let idx = items.count
            recordActivityIdx(turnID, id, idx)
            items.append(item)
            rawTCByIdx[idx] = tc
        }
    }

    for (i, wl) in workLog.enumerated() {
        let rawId = wl.entryId.trimmingCharacters(in: .whitespacesAndNewlines)
        let wlTurnID = wl.turnId.trimmingCharacters(in: .whitespacesAndNewlines)
        var matchedIdx = -1
        let id: String
        if !rawId.isEmpty {
            matchedIdx = lookupActivityIdx(wlTurnID, rawId)
            id = rawId
        } else {
            id = "wl-\(i)"
        }
        var wlCat = classifyActivityCategory(wl.kind, wl.title)
        if wl.subagent != nil { wlCat = ProtocolConstants.activityCategorySubagent }
        let wlStatus = normalizeActivityStatus(wl.status)
        let wlTitle = cleanSingleLine(wl.title, maxRunes: 160)
        let wlSummary = cleanSingleLine(wl.summary, maxRunes: 160)

        if matchedIdx >= 0 {
            var existing = items[matchedIdx]
            if existing.turnId.isEmpty && !wlTurnID.isEmpty {
                existing.turnId = wlTurnID
                recordActivityIdx(existing.turnId, id, matchedIdx)
            }
            if wlCat == ProtocolConstants.activityCategorySubagent ||
                (existing.category == ProtocolConstants.activityCategoryTool && wlCat != ProtocolConstants.activityCategoryTool && !isFollowUpToolName(existing.name)) {
                existing.category = wlCat
                existing.kind = normalizeActivityKind(wl.kind, wlCat)
            }
            let (locs, paths) = mergeLocationsAndPaths(existing.locations, wl.filePaths)
            existing.locations = locs
            existing.filePaths = paths
            if wl.additions > existing.additions { existing.additions = wl.additions }
            if wl.deletions > existing.deletions { existing.deletions = wl.deletions }
            if let sm = wl.subagent, sm.durationMs > 0 { existing.durationMs = sm.durationMs }
            if !wlSummary.isEmpty && (existing.summary.isEmpty || (wl.subagent != nil && !isActivityStatusActive(wlStatus))) {
                existing.summary = wlSummary
            }
            if existing.category == ProtocolConstants.activityCategoryCommand && existing.command.isEmpty && !wlTitle.isEmpty && !isGenericCommandTitle(wlTitle) {
                existing.command = wl.title.trimmingCharacters(in: .whitespacesAndNewlines)
            }
            existing.title = choosePreferredTitle(existing, wlTitle)
            existing.status = mergeActivityStatus(existing.status, wlStatus)
            existing.active = isActivityStatusActive(existing.status)
            items[matchedIdx] = existing
            rawWLsByIdx[matchedIdx, default: []].append(wl)
            continue
        }

        let (locs, paths) = mergeLocationsAndPaths([], wl.filePaths)
        let cmd = (wlCat == ProtocolConstants.activityCategoryCommand && !wlTitle.isEmpty && !isGenericCommandTitle(wlTitle)) ? wl.title.trimmingCharacters(in: .whitespacesAndNewlines) : ""
        var title = wlTitle
        if title.isEmpty { title = formatFallbackFilesTitle(paths, wl.kind.trimmingCharacters(in: .whitespacesAndNewlines)) }
        if title.isEmpty { title = id }
        let durMs = (wl.subagent?.durationMs ?? 0) > 0 ? wl.subagent!.durationMs : 0
        let item = ActivityItem(
            id: id,
            turnId: wlTurnID,
            seq: wl.seq,
            category: wlCat,
            kind: normalizeActivityKind(wl.kind, wlCat),
            title: title,
            command: cmd,
            summary: wlSummary,
            locations: locs,
            filePaths: paths,
            additions: max(0, wl.additions),
            deletions: max(0, wl.deletions),
            status: wlStatus,
            active: isActivityStatusActive(wlStatus),
            durationMs: durMs
        )
        let idx = items.count
        if !id.isEmpty { recordActivityIdx(wlTurnID, id, idx) }
        items.append(item)
        rawWLsByIdx[idx, default: []].append(wl)
    }

    finalizeSubagentCollabPostPass(items: &items, rawTCByIdx: rawTCByIdx, rawWLsByIdx: rawWLsByIdx)
    return items
}

// MARK: Live status detail & active child resolution

private func resolveLiveStatusDetailFromSnapshot(_ sess: Session, _ tl: SessionTimeline, hasPendingApproval: Bool) -> String {
    let isRunning = isSessionEffectivelyRunning(session: sess, timeline: tl)
    let normStatus = sess.status
    if sess.archived || normStatus == ProtocolConstants.sessionError || normStatus == ProtocolConstants.sessionStopped { return "" }
    if hasPendingApproval || normStatus == ProtocolConstants.sessionWaitingApproval { return "" }
    if !isRunning || tl.timelineIncomplete { return "" }

    let latestTurn = resolveLatestTimelineTurn(tl)
    func isInCurrentTurn(_ turnID: String, _ seq: Int64) -> Bool {
        let tid = turnID.trimmingCharacters(in: .whitespacesAndNewlines)
        if !tid.isEmpty {
            if tl.turns[tid]?.completed == true { return false }
            if !latestTurn.turnId.isEmpty && tid != latestTurn.turnId { return false }
            return true
        }
        if seq > 0 {
            if latestTurn.minSeq > 0 && seq < latestTurn.minSeq { return false }
            if !latestTurn.turnId.isEmpty && tl.turns[latestTurn.turnId]?.completed == true && latestTurn.maxSeq > 0 && seq <= latestTurn.maxSeq { return false }
        }
        return true
    }

    let sumItems: [ActivityItem]
    if let actSum = tl.activitySummary, !actSum.items.isEmpty || (tl.toolCalls.isEmpty && tl.workLog.isEmpty) {
        sumItems = actSum.items
    } else if !tl.toolCalls.isEmpty || !tl.workLog.isEmpty {
        sumItems = summarizeActivityItems(toolCalls: tl.toolCalls, workLog: tl.workLog)
    } else {
        sumItems = []
    }
    var dominant: ActivityItem? = nil
    var latestSubagent: ActivityItem? = nil
    for it in sumItems.reversed() where it.active {
        if let c = it.collab, c.kind == ProtocolConstants.collabKindFollowup && !c.linkedItemId.isEmpty { continue }
        if !isInCurrentTurn(it.turnId, it.seq) { continue }
        if it.category != ProtocolConstants.activityCategorySubagent {
            if dominant == nil { dominant = it }
        } else if latestSubagent == nil {
            latestSubagent = it
        }
    }
    if let chosen = dominant ?? latestSubagent {
        let title = chosen.title.trimmingCharacters(in: .whitespacesAndNewlines)
        let name = chosen.name.trimmingCharacters(in: .whitespacesAndNewlines)
        let detail = normalizeLiveStatusDetail(title, maxRunes: 64)
        return detail.isEmpty ? normalizeLiveStatusDetail(name, maxRunes: 64) : detail
    }
    return ""
}

private func isParentTurnActiveForSubagentItem(_ parentTL: SessionTimeline?, _ parentRunning: Bool, _ latestTurn: LatestSubagentTurnInfo, _ item: ActivityItem) -> Bool {
    if !parentRunning { return false }
    let tid = item.turnId.trimmingCharacters(in: .whitespacesAndNewlines)
    if !tid.isEmpty {
        if let ts = parentTL?.turns[tid], ts.completed { return false }
        if !latestTurn.turnId.isEmpty && tid != latestTurn.turnId { return false }
        return true
    }
    if item.seq > 0 {
        if latestTurn.minSeq > 0 && item.seq < latestTurn.minSeq { return false }
        if !latestTurn.turnId.isEmpty && parentTL?.turns[latestTurn.turnId]?.completed == true && latestTurn.maxSeq > 0 && item.seq <= latestTurn.maxSeq {
            return false
        }
    }
    return true
}

private func isTimelineSubagentItemActive(_ item: ActivityItem, _ turnActive: Bool) -> Bool {
    if item.category != ProtocolConstants.activityCategorySubagent { return false }
    if let collab = item.collab {
        switch collab.phase.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
        case "reported", "failed": return false
        case "pending", "working", "dispatched": return turnActive
        default: break
        }
    }
    return turnActive && item.active && isActivityStatusActive(item.status)
}

private func buildActiveSubagentFromActivityItem(key: String, childSessionID: String, item: ActivityItem) -> ActiveSubagentItem {
    var out = ActiveSubagentItem(
        id: key,
        childSessionId: childSessionID,
        title: item.title.trimmingCharacters(in: .whitespacesAndNewlines),
        sourceItemId: item.id
    )
    if let collab = item.collab {
        out.title = firstNonEmptyStr(collab.displayName, item.title, collab.role)
        out.harness = collab.harness
        out.model = firstNonEmptyStr(collab.modelDisplay, collab.modelRaw)
        out.reasoningEffort = collab.effort.trimmingCharacters(in: .whitespacesAndNewlines)
        out.role = collab.role.trimmingCharacters(in: .whitespacesAndNewlines)
        out.ephemeral = collab.ephemeral
        out.activityDetail = normalizeComposerDraftText(firstNonEmptyStr(collab.summary, item.summary), maxRunes: 72)
    } else {
        out.activityDetail = normalizeComposerDraftText(item.summary, maxRunes: 72)
    }
    if out.title.isEmpty { out.title = childSessionID }
    return out
}

private func resolveActiveChildTitle(_ child: Session, _ linked: ActivityItem?) -> String {
    let t = child.title.trimmingCharacters(in: .whitespacesAndNewlines)
    if !t.isEmpty { return t }
    if let linked {
        if let dn = linked.collab?.displayName.trimmingCharacters(in: .whitespacesAndNewlines), !dn.isEmpty { return dn }
        let lt = linked.title.trimmingCharacters(in: .whitespacesAndNewlines)
        if !lt.isEmpty { return lt }
    }
    let r = child.role.trimmingCharacters(in: .whitespacesAndNewlines)
    if !r.isEmpty { return r }
    return child.id
}

private func resolveActiveChildDetail(_ snapshot: StateSnapshot, _ child: Session, _ linked: ActivityItem?) -> String {
    if let childTL = snapshot.timelines[child.id] {
        let hasAppr = !(snapshot.approvals[child.id] ?? []).isEmpty
        let d = resolveLiveStatusDetailFromSnapshot(child, childTL, hasPendingApproval: hasAppr)
            .trimmingCharacters(in: .whitespacesAndNewlines)
        if !d.isEmpty { return normalizeComposerDraftText(d, maxRunes: 72) }
    }
    if let presence = snapshot.peerPresences[child.id] {
        let intent = presence.currentIntent.trimmingCharacters(in: .whitespacesAndNewlines)
        if !intent.isEmpty { return normalizeComposerDraftText(intent, maxRunes: 72) }
        let tool = presence.activeTool.trimmingCharacters(in: .whitespacesAndNewlines)
        if !tool.isEmpty { return normalizeComposerDraftText(tool, maxRunes: 72) }
    }
    if let collab = linked?.collab {
        if let lastU = collab.updates.last {
            let u = lastU.text.trimmingCharacters(in: .whitespacesAndNewlines)
            if !u.isEmpty { return normalizeComposerDraftText(u, maxRunes: 72) }
        }
        let sum = collab.summary.trimmingCharacters(in: .whitespacesAndNewlines)
        if !sum.isEmpty && sum.caseInsensitiveCompare(child.title.trimmingCharacters(in: .whitespacesAndNewlines)) != .orderedSame {
            return normalizeComposerDraftText(sum, maxRunes: 72)
        }
    }
    return ""
}

private func resolveActiveSubagentsWithIndex(
    _ snapshot: StateSnapshot,
    _ allSessions: [String: Session],
    _ children: [Session],
    _ parentID: String
) -> [ActiveSubagentItem] {
    let parentTL = snapshot.timelines[parentID]
    let parentSess = allSessions[parentID]
    let parentRunning = parentSess != nil && isSessionEffectivelyRunning(session: parentSess, timeline: parentTL)
    let latestTurn = resolveLatestTimelineTurn(parentTL)

    var parentSubagentItems: [ActivityItem] = []
    var parentByChildID: [String: ActivityItem] = [:]
    if let tl = parentTL {
        var summaryItems: [ActivityItem] = []
        if let sum = tl.activitySummary, !sum.items.isEmpty {
            summaryItems = sum.items
        } else if !tl.toolCalls.isEmpty || !tl.workLog.isEmpty {
            summaryItems = summarizeActivityItems(toolCalls: tl.toolCalls, workLog: tl.workLog)
        }
        for item in summaryItems where item.category == ProtocolConstants.activityCategorySubagent {
            parentSubagentItems.append(item)
            if let collab = item.collab {
                let cid = collab.childSessionId.trimmingCharacters(in: .whitespacesAndNewlines)
                if !cid.isEmpty {
                    if let prev = parentByChildID[cid] {
                        if (item.active && !prev.active) || item.seq > prev.seq { parentByChildID[cid] = item }
                    } else {
                        parentByChildID[cid] = item
                    }
                }
            }
        }
    }

    var byKey: [String: ActiveSubagentItem] = [:]
    var settledChildIDs = Set<String>()

    for child in children {
        if child.archived {
            settledChildIDs.insert(child.id)
            continue
        }
        let approvals = snapshot.approvals[child.id] ?? []
        var apprCount = max(child.unreadApprovals, approvals.count)
        let waitingApproval = child.status == ProtocolConstants.sessionWaitingApproval || apprCount > 0
        if waitingApproval && apprCount == 0 { apprCount = 1 }
        let running = !waitingApproval && isSessionEffectivelyRunning(session: child, timeline: snapshot.timelines[child.id])
        if !waitingApproval && !running {
            settledChildIDs.insert(child.id)
            continue
        }

        let linked = parentByChildID[child.id]
        let title = resolveActiveChildTitle(child, linked)
        var harness = effectiveLastTurnHarness(child)
        if harness.isEmpty, let linked, let lc = linked.collab { harness = lc.harness }
        var model = child.model.trimmingCharacters(in: .whitespacesAndNewlines)
        if model.isEmpty, let linked, let lc = linked.collab { model = firstNonEmptyStr(lc.modelDisplay, lc.modelRaw) }
        var effort = child.reasoningEffort.trimmingCharacters(in: .whitespacesAndNewlines)
        if effort.isEmpty, let linked, let lc = linked.collab { effort = lc.effort.trimmingCharacters(in: .whitespacesAndNewlines) }
        var role = child.role.trimmingCharacters(in: .whitespacesAndNewlines)
        if role.isEmpty, let linked, let lc = linked.collab { role = lc.role.trimmingCharacters(in: .whitespacesAndNewlines) }
        let detail = resolveActiveChildDetail(snapshot, child, linked)
        let startedAtMs = nonZeroUnixMilli(child.createdAt)
        var updatedAtMs = startedAtMs
        let childUpdatedMs = nonZeroUnixMilli(child.updatedAt)
        if childUpdatedMs != 0 { updatedAtMs = childUpdatedMs }

        let key = "sess:\(child.id)"
        byKey[key] = ActiveSubagentItem(
            id: key,
            childSessionId: child.id,
            hostId: child.hostId.trimmingCharacters(in: .whitespacesAndNewlines),
            title: title,
            harness: harness,
            model: model,
            reasoningEffort: effort,
            role: role,
            ephemeral: child.ephemeral,
            waitingApproval: waitingApproval,
            pendingApprovalCount: apprCount,
            activityDetail: detail,
            startedAtMs: startedAtMs,
            updatedAtMs: updatedAtMs,
            sourceItemId: linked?.id ?? ""
        )
    }

    for item in parentSubagentItems {
        let itemTurnActive = isParentTurnActiveForSubagentItem(parentTL, parentRunning, latestTurn, item)
        if !isTimelineSubagentItemActive(item, itemTurnActive) { continue }
        let cid = (item.collab?.childSessionId ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        if !cid.isEmpty {
            if byKey["sess:\(cid)"] != nil { continue }
            if settledChildIDs.contains(cid) { continue }
            if let sess = allSessions[cid] {
                if sess.archived { continue }
                let approvals = snapshot.approvals[cid] ?? []
                var apprCount = max(sess.unreadApprovals, approvals.count)
                let waitingApproval = sess.status == ProtocolConstants.sessionWaitingApproval || apprCount > 0
                let running = !waitingApproval && isSessionEffectivelyRunning(session: sess, timeline: snapshot.timelines[cid])
                if !waitingApproval && !running { continue }
                if waitingApproval && apprCount == 0 { apprCount = 1 }
                let key = "sess:\(cid)"
                byKey[key] = ActiveSubagentItem(
                    id: key,
                    childSessionId: cid,
                    hostId: sess.hostId.trimmingCharacters(in: .whitespacesAndNewlines),
                    title: resolveActiveChildTitle(sess, item),
                    harness: effectiveLastTurnHarness(sess),
                    model: firstNonEmptyStr(sess.model, item.collab?.modelDisplay, item.collab?.modelRaw),
                    reasoningEffort: firstNonEmptyStr(sess.reasoningEffort, item.collab?.effort),
                    role: firstNonEmptyStr(sess.role, item.collab?.role),
                    ephemeral: sess.ephemeral,
                    waitingApproval: waitingApproval,
                    pendingApprovalCount: apprCount,
                    activityDetail: resolveActiveChildDetail(snapshot, sess, item),
                    startedAtMs: nonZeroUnixMilli(sess.createdAt),
                    updatedAtMs: nonZeroUnixMilli(sess.updatedAt),
                    sourceItemId: item.id
                )
                continue
            }
            let key = "sess:\(cid)"
            byKey[key] = buildActiveSubagentFromActivityItem(key: key, childSessionID: cid, item: item)
            continue
        }

        let cleanItemId = item.id.trimmingCharacters(in: .whitespacesAndNewlines)
        let key = "item:\(cleanItemId)"
        if key == "item:" { continue }
        if byKey[key] == nil {
            byKey[key] = buildActiveSubagentFromActivityItem(key: key, childSessionID: "", item: item)
        }
    }

    if byKey.isEmpty { return [] }
    return byKey.values.sorted { a, b in
        if a.waitingApproval != b.waitingApproval { return a.waitingApproval }
        if a.updatedAtMs != b.updatedAtMs { return a.updatedAtMs > b.updatedAtMs }
        if a.startedAtMs != b.startedAtMs { return a.startedAtMs > b.startedAtMs }
        return a.id.utf8.lexicographicallyPrecedes(b.id.utf8)
    }
}

public func buildActiveSubagentsByParent(snapshot: StateSnapshot) -> [String: [ActiveSubagentItem]] {
    var allSessions: [String: Session] = [:]
    var childrenByParent: [String: [Session]] = [:]
    var parentIDs = Set<String>()

    for (mapKey, rawSess) in snapshot.sessions {
        var sess = rawSess
        if sess.id.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            sess.id = mapKey.trimmingCharacters(in: .whitespacesAndNewlines)
        }
        if sess.id.isEmpty { continue }
        allSessions[sess.id] = sess
        if !sess.archived { parentIDs.insert(sess.id) }
        let pid = sess.parentSessionId.trimmingCharacters(in: .whitespacesAndNewlines)
        if !pid.isEmpty && pid != sess.id {
            childrenByParent[pid, default: []].append(sess)
            parentIDs.insert(pid)
        }
    }

    var out: [String: [ActiveSubagentItem]] = [:]
    for pid in parentIDs {
        if let parent = allSessions[pid], parent.archived { continue }
        let items = resolveActiveSubagentsWithIndex(snapshot, allSessions, childrenByParent[pid] ?? [], pid)
        if !items.isEmpty { out[pid] = items }
    }
    return out
}

public func rollupParentActiveSubagents(
    activeByParent: [String: [ActiveSubagentItem]],
    parentId: String
) -> ParentActiveSubagentRollup {
    let items = activeByParent[parentId.trimmingCharacters(in: .whitespacesAndNewlines)] ?? []
    guard !items.isEmpty else { return ParentActiveSubagentRollup() }
    var waiting = false
    var apprCount = 0
    for item in items where item.waitingApproval {
        waiting = true
        apprCount += item.pendingApprovalCount > 0 ? item.pendingApprovalCount : 1
    }
    return ParentActiveSubagentRollup(count: items.count, waitingApproval: waiting, approvalCount: apprCount)
}

// MARK: - Unified Diff Parser & Ordering

private let patchHunkHeaderRegex: NSRegularExpression = try! NSRegularExpression(
    pattern: #"^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@"#
)

private func stripABPrefix(_ p: String, _ prefix: String) -> String {
    p.hasPrefix(prefix) ? String(p.dropFirst(prefix.count)) : p
}

private func cleanPatchPath(_ p: String) -> String {
    p.trimmingCharacters(in: .whitespacesAndNewlines).replacingOccurrences(of: "\\", with: "/")
}

private func firstNonEmptyPatch(_ a: String, _ b: String) -> String {
    a.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? b : a
}

private func unquotePatchToken(_ s: String) -> String {
    let trimmed = s.trimmingCharacters(in: .whitespacesAndNewlines)
    if trimmed.count >= 2, trimmed.hasPrefix("\""), trimmed.hasSuffix("\"") {
        if let u = goUnquoteDoubleQuoted(trimmed) { return u }
    }
    return trimmed
}

private func splitQuotedPatchToken(_ s: String) -> (token: String, rest: String, ok: Bool) {
    guard s.hasPrefix("\"") else { return ("", s, false) }
    let bytes = Array(s.utf8)
    var escaped = false
    var i = 1
    while i < bytes.count {
        let ch = bytes[i]
        if escaped { escaped = false; i += 1; continue }
        if ch == UInt8(ascii: "\\") { escaped = true; i += 1; continue }
        if ch == UInt8(ascii: "\"") {
            let raw = String(decoding: bytes[0...i], as: UTF8.self)
            let unquoted = unquotePatchToken(raw)
            return (unquoted, String(decoding: bytes[(i + 1)...], as: UTF8.self), true)
        }
        i += 1
    }
    return ("", s, false)
}

private func parsePatchDiffGitHeader(_ line: String) -> (String, String) {
    let rest = String(line.dropFirst("diff --git ".count))
    if rest.hasPrefix("\"") {
        let (p1, rem, ok) = splitQuotedPatchToken(rest)
        if ok {
            let p2 = unquotePatchToken(rem.trimmingCharacters(in: .whitespacesAndNewlines))
            return (stripABPrefix(p1, "a/"), stripABPrefix(p2, "b/"))
        }
    }
    if rest.hasPrefix("a/") {
        let bodyBytes = Array(rest.utf8.dropFirst(2))
        if bodyBytes.count >= 3 && (bodyBytes.count - 3) % 2 == 0 {
            let half = (bodyBytes.count - 3) / 2
            if half + 3 <= bodyBytes.count {
                let sep = String(decoding: bodyBytes[half..<(half + 3)], as: UTF8.self)
                if sep == " b/" && bodyBytes[0..<half].elementsEqual(bodyBytes[(half + 3)...]) {
                    let p = String(decoding: bodyBytes[0..<half], as: UTF8.self)
                    return (p, p)
                }
            }
        }
    }
    if let idx = rest.range(of: " b/") {
        let p1 = stripABPrefix(String(rest[..<idx.lowerBound]), "a/")
        let p2 = stripABPrefix(String(rest[idx.upperBound...]), "b/")
        return (p1, p2)
    }
    return ("", "")
}

private func parsePatchMarkerPath(_ line: String, _ marker: String) -> (path: String, isDevNull: Bool) {
    var rest = String(line.dropFirst(marker.count))
    if let tab = rest.firstIndex(of: "\t") { rest = String(rest[..<tab]) }
    rest = rest.trimmingCharacters(in: .whitespacesAndNewlines)
    if rest == "/dev/null" { return ("", true) }
    let unquoted = unquotePatchToken(rest)
    if unquoted == "/dev/null" { return ("", true) }
    if marker == "--- " { return (stripABPrefix(unquoted, "a/"), false) }
    return (stripABPrefix(unquoted, "b/"), false)
}

private func parsePatchHunkHeader(_ line: String) -> (Int, Int, Int, Int, Bool) {
    guard line.hasPrefix("@@ ") else { return (0, 0, 0, 0, false) }
    guard let m = patchHunkHeaderRegex.firstMatch(in: line, range: NSRange(line.startIndex..., in: line)) else {
        return (0, 0, 0, 0, false)
    }
    func intGroup(_ g: Int, default def: Int) -> Int? {
        let r = m.range(at: g)
        guard r.location != NSNotFound else { return def }
        guard let sr = Range(r, in: line) else { return nil }
        return Int(line[sr])
    }
    guard let os = intGroup(1, default: 0), let ol = intGroup(2, default: 1),
          let ns = intGroup(3, default: 0), let nl = intGroup(4, default: 1) else {
        return (0, 0, 0, 0, false)
    }
    return (os, ol, ns, nl, true)
}

private func isFileHeaderLine(_ line: String) -> Bool {
    for p in ["index ", "old mode ", "new mode ", "deleted file mode ", "new file mode ", "copy from ", "copy to ", "rename from ", "rename to ", "similarity index ", "dissimilarity index ", "Binary files ", "GIT binary patch"] where line.hasPrefix(p) {
        return true
    }
    return false
}

public func parseUnifiedPatch(_ patch: String) -> [ParsedDiffFile] {
    if patch.isEmpty { return [] }
    var normalized = patch.replacingOccurrences(of: "\r\n", with: "\n")
    if normalized.hasSuffix("\n") { normalized.removeLast() }
    guard !normalized.isEmpty else { return [] }
    let rawLines = normalized.components(separatedBy: "\n")

    var files: [ParsedDiffFile] = []
    var cur: ParsedDiffFile?
    var curHunk: ParsedDiffHunk?
    var headerOld = "", headerNew = "", renameFrom = "", renameTo = ""
    var sawMinus = false
    var oldCur = 0, newCur = 0
    var oldRem = 0, newRem = 0

    func flushHunk() {
        if var file = cur, let hunk = curHunk {
            file.hunks.append(hunk)
            cur = file
        }
        curHunk = nil
        oldRem = 0
        newRem = 0
    }

    func startFile() {
        var fresh = ParsedDiffFile(hunks: [])
        fresh.status = ""
        cur = fresh
        headerOld = ""
        headerNew = ""
        renameFrom = ""
        renameTo = ""
        sawMinus = false
    }

    func flushFile() {
        flushHunk()
        guard var file = cur else { return }
        if file.status.isEmpty { file.status = "M" }
        switch file.status {
        case "A":
            file.oldPath = ""
            file.newPath = cleanPatchPath(headerNew)
            file.path = file.newPath
        case "D":
            file.oldPath = cleanPatchPath(headerOld)
            file.newPath = ""
            file.path = file.oldPath
        case "R":
            file.oldPath = cleanPatchPath(firstNonEmptyPatch(renameFrom, headerOld))
            file.newPath = cleanPatchPath(firstNonEmptyPatch(renameTo, headerNew))
            file.path = firstNonEmptyPatch(file.newPath, file.oldPath)
        default:
            file.oldPath = cleanPatchPath(firstNonEmptyPatch(headerOld, headerNew))
            file.newPath = cleanPatchPath(firstNonEmptyPatch(headerNew, headerOld))
            file.path = firstNonEmptyPatch(file.newPath, file.oldPath)
        }
        files.append(file)
        cur = nil
        headerOld = ""
        headerNew = ""
        renameFrom = ""
        renameTo = ""
        sawMinus = false
    }

    for rawLine in rawLines {
        var line = rawLine
        if line.hasSuffix("\r") { line.removeLast() }

        if curHunk != nil {
            if oldRem > 0 || newRem > 0 {
                if line.isEmpty {
                    curHunk?.lines.append(ParsedDiffLine(kind: ProtocolConstants.diffLineContext, oldLine: oldCur, newLine: newCur, text: ""))
                    oldCur += 1
                    newCur += 1
                    if oldRem > 0 { oldRem -= 1 }
                    if newRem > 0 { newRem -= 1 }
                    continue
                }
                switch line.first {
                case " ":
                    curHunk?.lines.append(ParsedDiffLine(kind: ProtocolConstants.diffLineContext, oldLine: oldCur, newLine: newCur, text: String(line.dropFirst())))
                    oldCur += 1
                    newCur += 1
                    if oldRem > 0 { oldRem -= 1 }
                    if newRem > 0 { newRem -= 1 }
                    continue
                case "+":
                    curHunk?.lines.append(ParsedDiffLine(kind: ProtocolConstants.diffLineAdd, oldLine: 0, newLine: newCur, text: String(line.dropFirst())))
                    newCur += 1
                    if newRem > 0 { newRem -= 1 }
                    cur?.additions += 1
                    continue
                case "-":
                    curHunk?.lines.append(ParsedDiffLine(kind: ProtocolConstants.diffLineDel, oldLine: oldCur, newLine: 0, text: String(line.dropFirst())))
                    oldCur += 1
                    if oldRem > 0 { oldRem -= 1 }
                    cur?.deletions += 1
                    continue
                case "\\":
                    curHunk?.lines.append(ParsedDiffLine(kind: ProtocolConstants.diffLineNoNewline, oldLine: 0, newLine: 0, text: line))
                    continue
                default:
                    flushHunk()
                }
            } else {
                if line.first == "\\" {
                    curHunk?.lines.append(ParsedDiffLine(kind: ProtocolConstants.diffLineNoNewline, oldLine: 0, newLine: 0, text: line))
                    continue
                }
                flushHunk()
            }
        }

        if line.hasPrefix("diff --git ") {
            flushFile()
            startFile()
            cur?.headers.append(line)
            let (ho, hn) = parsePatchDiffGitHeader(line)
            headerOld = ho
            headerNew = hn
            continue
        }

        if line.hasPrefix("--- ") {
            if cur == nil || sawMinus || !(cur?.hunks.isEmpty ?? true) {
                flushFile()
                startFile()
            }
            sawMinus = true
            cur?.headers.append(line)
            let (p, isNull) = parsePatchMarkerPath(line, "--- ")
            if isNull {
                headerOld = ""
                if cur?.status == "" { cur?.status = "A" }
            } else {
                headerOld = p
            }
            continue
        }

        guard cur != nil else { continue }

        if line.hasPrefix("+++ ") {
            cur?.headers.append(line)
            let (p, isNull) = parsePatchMarkerPath(line, "+++ ")
            if isNull {
                headerNew = ""
                if cur?.status == "" { cur?.status = "D" }
            } else {
                headerNew = p
            }
            continue
        }

        if line.hasPrefix("@@ ") {
            let (os, ol, ns, nl, ok) = parsePatchHunkHeader(line)
            if ok {
                flushHunk()
                curHunk = ParsedDiffHunk(
                    index: cur?.hunks.count ?? 0,
                    header: line,
                    oldStart: os,
                    oldLines: ol,
                    newStart: ns,
                    newLines: nl,
                    lines: []
                )
                oldCur = os
                newCur = ns
                oldRem = ol
                newRem = nl
                continue
            }
        }

        if (cur?.hunks.isEmpty ?? false) && isFileHeaderLine(line) {
            cur?.headers.append(line)
            if line.hasPrefix("new file mode ") {
                cur?.status = "A"
            } else if line.hasPrefix("deleted file mode ") {
                cur?.status = "D"
            } else if line.hasPrefix("rename from ") {
                cur?.status = "R"
                renameFrom = unquotePatchToken(String(line.dropFirst("rename from ".count)))
            } else if line.hasPrefix("rename to ") {
                cur?.status = "R"
                renameTo = unquotePatchToken(String(line.dropFirst("rename to ".count)))
            }
        }
    }

    flushFile()
    return files
}

private let diffLockFiles: Set<String> = [
    "go.sum", "package-lock.json", "pnpm-lock.yaml", "yarn.lock", "cargo.lock",
    "bun.lock", "bun.lockb", "poetry.lock", "composer.lock", "gemfile.lock"
]

private let diffMutedDirs: [String: String] = [
    "fixtures": "fixture",
    "testdata": "testdata",
    "mocks": "mock",
    "__mocks__": "mock",
    "__snapshots__": "snapshot"
]

private let diffSupportingDirs: [String: String] = [
    "locales": "locale",
    "docs": "docs",
    "doc": "docs",
    "scripts": "script"
]

private let diffCoreExts: Set<String> = [
    ".go", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".rs", ".kt", ".kts", ".swift",
    ".py", ".sql", ".c", ".cc", ".cpp", ".cxx", ".h", ".hh", ".hpp", ".java", ".cs",
    ".rb", ".php", ".lua", ".luau", ".zig", ".css", ".scss", ".sass", ".less", ".html",
    ".vue", ".svelte", ".proto", ".graphql", ".gql"
]

private func goPathExt(_ base: String) -> String {
    if let idx = base.lastIndex(of: ".") { return String(base[idx...]) }
    return ""
}

private func isTestFileName(_ base: String) -> Bool {
    if base.hasSuffix("_test.go") { return true }
    if base.contains(".test.") || base.contains(".spec.") { return true }
    let ext = goPathExt(base)
    if !ext.isEmpty {
        let stem = String(base.dropLast(ext.count))
        if stem.hasSuffix("_test") || stem.hasSuffix("_spec") { return true }
    }
    return false
}

private func diffImportanceRank(_ imp: String) -> Int {
    switch imp {
    case ProtocolConstants.diffImportanceCore: return 0
    case ProtocolConstants.diffImportanceSupporting: return 1
    default: return 2
    }
}

private func classifyDiffFile(_ filePath: String) -> (String, String) {
    var norm = filePath.trimmingCharacters(in: .whitespacesAndNewlines).replacingOccurrences(of: "\\", with: "/").lowercased()
    if norm.hasPrefix("./") { norm = String(norm.dropFirst(2)) }
    if norm.hasPrefix("/") { norm = String(norm.dropFirst()) }
    if norm.isEmpty { return (ProtocolConstants.diffImportanceSupporting, "other") }

    let base = goPosixPathBase(norm)
    let segments = norm.split(separator: "/", omittingEmptySubsequences: false).map(String.init)
    let dirSegments = segments.count > 1 ? Array(segments.dropLast()) : []

    if diffLockFiles.contains(base) { return (ProtocolConstants.diffImportanceMuted, "lockfile") }
    for seg in dirSegments where diffMutedDirs[seg] != nil {
        return (ProtocolConstants.diffImportanceMuted, diffMutedDirs[seg]!)
    }
    if base.hasSuffix(".min.js") || base.hasSuffix(".min.css") { return (ProtocolConstants.diffImportanceMuted, "minified") }
    if base.hasSuffix(".snap") { return (ProtocolConstants.diffImportanceMuted, "snapshot") }
    if base.hasSuffix("_gen.go") || base.hasSuffix(".pb.go") || base.hasSuffix("_pb.go") || base.contains(".generated.") || base.contains("_generated.") {
        return (ProtocolConstants.diffImportanceMuted, "generated")
    }
    if isTestFileName(base) { return (ProtocolConstants.diffImportanceMuted, "test") }

    for seg in dirSegments where diffSupportingDirs[seg] != nil {
        return (ProtocolConstants.diffImportanceSupporting, diffSupportingDirs[seg]!)
    }
    if base == "makefile" || base == "dockerfile" || base.hasPrefix("dockerfile.") || base.hasSuffix(".dockerfile") {
        return (ProtocolConstants.diffImportanceSupporting, "build")
    }
    if base == "go.mod" || base == "package.json" || base == "tsconfig.json" || base == "cargo.toml" {
        return (ProtocolConstants.diffImportanceSupporting, "manifest")
    }
    if base == ".gitignore" || base == ".editorconfig" || base == "license" || base.hasPrefix("license.") {
        return (ProtocolConstants.diffImportanceSupporting, "meta")
    }

    switch goPathExt(base) {
    case ".md", ".mdx", ".txt", ".rst": return (ProtocolConstants.diffImportanceSupporting, "docs")
    case ".json", ".toml", ".yaml", ".yml", ".ini", ".cfg", ".env": return (ProtocolConstants.diffImportanceSupporting, "config")
    case ".sh", ".ps1", ".bat", ".cmd": return (ProtocolConstants.diffImportanceSupporting, "script")
    default: break
    }
    let ext = goPathExt(base)
    if diffCoreExts.contains(ext) { return (ProtocolConstants.diffImportanceCore, "source") }
    return (ProtocolConstants.diffImportanceSupporting, "other")
}

private func isOfficeDeliverableExt(_ filePath: String) -> Bool {
    let ext = goPathExt(filePath.lowercased())
    return [
        ".xlsx", ".xls", ".xlsm", ".ods", ".csv", ".tsv",
        ".docx", ".doc", ".odt", ".rtf",
        ".pptx", ".ppt", ".odp",
        ".pdf",
        ".md", ".mdx", ".markdown", ".txt",
        ".png", ".jpg", ".jpeg", ".webp", ".svg"
    ].contains(ext)
}

private func artifactCategoryForPath(_ filePath: String) -> String {
    switch goPathExt(filePath.lowercased()) {
    case ".xlsx", ".xls", ".xlsm", ".xlsb", ".ods", ".csv", ".tsv", ".numbers":
        return ProtocolConstants.artifactCategorySpreadsheet
    case ".docx", ".doc", ".docm", ".odt", ".rtf", ".md", ".mdx", ".markdown", ".txt", ".rst", ".pages", ".tex", ".wps":
        return ProtocolConstants.artifactCategoryDocument
    case ".pptx", ".ppt", ".pptm", ".odp", ".key", ".dps":
        return ProtocolConstants.artifactCategoryPresentation
    case ".pdf":
        return ProtocolConstants.artifactCategoryPdf
    case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".svg", ".bmp", ".tif", ".tiff", ".ico", ".heic", ".avif":
        return ProtocolConstants.artifactCategoryImage
    case ".json", ".jsonl", ".ndjson", ".yaml", ".yml", ".toml", ".xml", ".parquet", ".sqlite", ".sqlite3", ".db", ".ini", ".cfg", ".properties", ".env":
        return ProtocolConstants.artifactCategoryData
    case ".go", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".py", ".rs", ".kt", ".kts", ".swift",
         ".java", ".c", ".cc", ".cpp", ".cxx", ".h", ".hh", ".hpp", ".cs", ".rb", ".php", ".lua",
         ".luau", ".zig", ".sql", ".sh", ".bash", ".zsh", ".ps1", ".bat", ".cmd", ".html", ".htm",
         ".css", ".scss", ".sass", ".less", ".vue", ".svelte", ".proto", ".graphql", ".gql", ".r", ".m":
        return ProtocolConstants.artifactCategoryCode
    default:
        return ProtocolConstants.artifactCategoryOther
    }
}

private func classifyDiffFileForWorkspace(_ filePath: String, _ kind: String) -> (String, String) {
    if kind != ProtocolConstants.workspaceKindFolder { return classifyDiffFile(filePath) }

    var norm = filePath.trimmingCharacters(in: .whitespacesAndNewlines).replacingOccurrences(of: "\\", with: "/").lowercased()
    if norm.hasPrefix("./") { norm = String(norm.dropFirst(2)) }
    if norm.hasPrefix("/") { norm = String(norm.dropFirst()) }
    if norm.isEmpty { return (ProtocolConstants.diffImportanceSupporting, "other") }

    let base = goPosixPathBase(norm)
    let segments = norm.split(separator: "/", omittingEmptySubsequences: false).map(String.init)
    let dirSegments = segments.count > 1 ? Array(segments.dropLast()) : []

    if base.hasPrefix("~$") || base.hasPrefix(".~lock.") || base == ".ds_store" || base == "thumbs.db" || base == "desktop.ini" ||
        base.hasSuffix(".tmp") || base.hasSuffix(".bak") || base.hasSuffix(".swp") {
        return (ProtocolConstants.diffImportanceMuted, "temp")
    }
    for seg in dirSegments {
        if seg == ".skein" { return (ProtocolConstants.diffImportanceMuted, "internal") }
        if let reason = diffMutedDirs[seg] { return (ProtocolConstants.diffImportanceMuted, reason) }
    }
    if base == ".skein" { return (ProtocolConstants.diffImportanceMuted, "internal") }
    if diffLockFiles.contains(base) { return (ProtocolConstants.diffImportanceMuted, "lockfile") }
    if base.hasSuffix(".min.js") || base.hasSuffix(".min.css") { return (ProtocolConstants.diffImportanceMuted, "minified") }
    if base.hasSuffix(".snap") { return (ProtocolConstants.diffImportanceMuted, "snapshot") }

    if isOfficeDeliverableExt(norm) {
        return (ProtocolConstants.diffImportanceCore, artifactCategoryForPath(norm))
    }

    switch goPathExt(base) {
    case ".sh", ".bash", ".zsh", ".ps1", ".bat", ".cmd": return (ProtocolConstants.diffImportanceSupporting, "script")
    case ".json", ".toml", ".yaml", ".yml", ".ini", ".cfg", ".env", ".xml": return (ProtocolConstants.diffImportanceSupporting, "config")
    default: break
    }
    if diffCoreExts.contains(goPathExt(base)) { return (ProtocolConstants.diffImportanceSupporting, "code") }
    return (ProtocolConstants.diffImportanceSupporting, "other")
}

private func goStringLess(_ a: String, _ b: String) -> Bool {
    a.utf8.lexicographicallyPrecedes(b.utf8)
}

public func orderDiffFilesForWorkspace(
    _ files: [DiffFileStat],
    mode: String = ProtocolConstants.diffOrderSmart,
    workspaceKind: String = ProtocolConstants.workspaceKindGit
) -> [OrderedDiffFile] {
    if files.isEmpty { return [] }
    let isFolder = workspaceKind == ProtocolConstants.workspaceKindFolder
    let out = files.enumerated().map { idx, st in
        let (imp, reason) = classifyDiffFileForWorkspace(st.path, workspaceKind)
        return OrderedDiffFile(originalIdx: idx, stat: st, importance: imp, reason: reason)
    }

    let normalizedMode = mode.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    if normalizedMode == ProtocolConstants.diffOrderAlpha {
        return out.sorted { a, b in
            if a.stat.path != b.stat.path { return goStringLess(a.stat.path, b.stat.path) }
            return a.originalIdx < b.originalIdx
        }
    }

    return out.sorted { a, b in
        let ra = diffImportanceRank(a.importance), rb = diffImportanceRank(b.importance)
        if ra != rb { return ra < rb }
        let magA = a.stat.additions + a.stat.deletions
        let magB = b.stat.additions + b.stat.deletions
        if magA != magB { return magA > magB }
        if isFolder {
            let hasModA = !a.stat.modifiedAt.isEmpty
            let hasModB = !b.stat.modifiedAt.isEmpty
            if hasModA != hasModB { return hasModA }
            if hasModA {
                let ta = parseIsoTimestampMs(a.stat.modifiedAt)
                let tb = parseIsoTimestampMs(b.stat.modifiedAt)
                if let ta, let tb {
                    if ta != tb { return ta > tb }
                } else if a.stat.modifiedAt != b.stat.modifiedAt {
                    return goStringLess(b.stat.modifiedAt, a.stat.modifiedAt)
                }
            }
            if a.stat.sizeBytes != b.stat.sizeBytes { return a.stat.sizeBytes > b.stat.sizeBytes }
        }
        if a.stat.path != b.stat.path { return goStringLess(a.stat.path, b.stat.path) }
        return a.originalIdx < b.originalIdx
    }
}

// MARK: - Markdown Table, Outline, Complexity & Relative Time

public func formatMarkdownTableTSV(_ table: MarkdownTableDto) -> String {
    func escapeCell(_ raw: String) -> String {
        let clean = raw.replacingOccurrences(of: "\r\n", with: "\n").trimmingCharacters(in: .whitespaces)
        if clean.contains("\t") || clean.contains("\n") || clean.contains("\"") {
            return "\"" + clean.replacingOccurrences(of: "\"", with: "\"\"") + "\""
        }
        return clean
    }
    var lines: [String] = []
    if !table.headers.isEmpty { lines.append(table.headers.map(escapeCell).joined(separator: "\t")) }
    for row in table.rows { lines.append(row.map(escapeCell).joined(separator: "\t")) }
    return lines.joined(separator: "\n")
}

public func formatMarkdownTableCSV(_ table: MarkdownTableDto, withBom: Bool = true) -> String {
    func escapeCell(_ raw: String) -> String {
        let clean = raw.replacingOccurrences(of: "\r\n", with: "\n").trimmingCharacters(in: .whitespaces)
        if clean.contains(",") || clean.contains("\"") || clean.contains("\n") {
            return "\"" + clean.replacingOccurrences(of: "\"", with: "\"\"") + "\""
        }
        return clean
    }
    var lines: [String] = []
    if !table.headers.isEmpty { lines.append(table.headers.map(escapeCell).joined(separator: ",")) }
    for row in table.rows { lines.append(row.map(escapeCell).joined(separator: ",")) }
    let body = lines.joined(separator: "\r\n") + (lines.isEmpty ? "" : "\r\n")
    return withBom ? "\u{FEFF}" + body : body
}

private func stripBlockquotePrefix(_ line: String) -> (Int, String) {
    var chars = Array(line)
    var depth = 0
    while true {
        var i = 0
        while i < chars.count && i < 3 && chars[i] == " " { i += 1 }
        if i < chars.count && chars[i] == ">" {
            depth += 1
            chars.removeFirst(i + 1)
            if chars.first == " " {
                chars.removeFirst()
            } else if chars.first == "\t" {
                chars.removeFirst()
                chars.insert(contentsOf: Array("   "), at: 0)
            }
            continue
        }
        break
    }
    return (depth, String(chars))
}

private func leadingIndentColumns(_ s: String) -> Int {
    var cols = 0
    for ch in s {
        if ch == " " { cols += 1 }
        else if ch == "\t" { cols += 4 - (cols % 4) }
        else { return cols }
    }
    return cols
}

private func parseFlexibleFenceLine(_ line: String) -> (quoteDepth: Int, fenceChar: Character, fenceLen: Int, info: String, ok: Bool) {
    let (qDepth, rest) = stripBlockquotePrefix(line)
    let chars = Array(rest)
    var i = 0
    while i < chars.count && (chars[i] == " " || chars[i] == "\t") { i += 1 }
    guard i < chars.count else { return (0, " ", 0, "", false) }
    let ch = chars[i]
    guard ch == "`" || ch == "~" else { return (0, " ", 0, "", false) }
    var j = i
    while j < chars.count && chars[j] == ch { j += 1 }
    let n = j - i
    guard n >= 3 else { return (0, " ", 0, "", false) }
    let tail = String(chars[j...])
    if ch == "`" && tail.contains("`") { return (0, " ", 0, "", false) }
    return (qDepth, ch, n, tail.trimmingCharacters(in: .whitespacesAndNewlines), true)
}

private func parseSimpleFenceLine(_ line: String) -> Bool {
    let chars = Array(line)
    var i = 0
    while i < chars.count && i < 3 && chars[i] == " " { i += 1 }
    guard i < chars.count else { return false }
    let ch = chars[i]
    guard ch == "`" || ch == "~" else { return false }
    var j = i
    while j < chars.count && chars[j] == ch { j += 1 }
    guard j - i >= 3 else { return false }
    if ch == "`" && String(chars[j...]).contains("`") { return false }
    return true
}

private func parseSetextUnderline(_ line: String) -> Int? {
    let chars = Array(line)
    var i = 0
    while i < chars.count && i < 3 && chars[i] == " " { i += 1 }
    guard i < chars.count, chars[i] == "=" || chars[i] == "-" else { return nil }
    let ch = chars[i]
    var j = i
    while j < chars.count && chars[j] == ch { j += 1 }
    guard j > i else { return nil }
    for k in j..<chars.count where chars[k] != " " && chars[k] != "\t" { return nil }
    return ch == "=" ? 1 : 2
}

private func isListItemLine(_ line: String) -> Bool {
    let chars = Array(line)
    var i = 0
    while i < chars.count && i < 3 && chars[i] == " " { i += 1 }
    guard i < chars.count else { return false }
    let ch = chars[i]
    if ch == "-" || ch == "*" || ch == "+" {
        return i + 1 < chars.count && (chars[i + 1] == " " || chars[i + 1] == "\t")
    }
    if ch >= "0" && ch <= "9" {
        var j = i
        while j < chars.count && j - i < 9 && chars[j] >= "0" && chars[j] <= "9" { j += 1 }
        if j < chars.count && (chars[j] == "." || chars[j] == ")") {
            return j + 1 < chars.count && (chars[j + 1] == " " || chars[j + 1] == "\t")
        }
    }
    return false
}

private func parseATXHeading(_ line: String) -> (Int, String)? {
    let chars = Array(line)
    var i = 0
    while i < chars.count && i < 3 && chars[i] == " " { i += 1 }
    var j = i
    while j < chars.count && chars[j] == "#" { j += 1 }
    let level = j - i
    guard level >= 1, level <= 6 else { return nil }
    if j < chars.count && chars[j] != " " && chars[j] != "\t" { return nil }
    var rest = String(chars[j...]).trimmingCharacters(in: .whitespacesAndNewlines)
    var trimmedRight = rest
    while trimmedRight.hasSuffix("#") { trimmedRight.removeLast() }
    if trimmedRight.count < rest.count {
        if trimmedRight.isEmpty || trimmedRight.hasSuffix(" ") || trimmedRight.hasSuffix("\t") {
            rest = trimmedRight.trimmingCharacters(in: .whitespacesAndNewlines)
        }
    }
    return (level, rest)
}

private func isHorizontalRule(_ trimmed: String) -> Bool {
    let chars = Array(trimmed)
    if chars.count < 3 { return false }
    var marker: Character?
    var count = 0
    for r in chars {
        if r == " " || r == "\t" { continue }
        if r != "-" && r != "*" && r != "_" { return false }
        if let m = marker { if r != m { return false } } else { marker = r }
        count += 1
    }
    return count >= 3
}

private func hasUnescapedPipe(_ line: String) -> Bool {
    let chars = Array(line)
    var i = 0
    while i < chars.count {
        if chars[i] == "\\" {
            var bs = 0
            while i + bs < chars.count && chars[i + bs] == "\\" { bs += 1 }
            if i + bs < chars.count && chars[i + bs] == "|" {
                if bs % 2 == 0 { return true }
                i += bs + 1
                continue
            }
            i += bs
            continue
        }
        if chars[i] == "|" { return true }
        i += 1
    }
    return false
}

private func splitGFMTableRow(_ line: String) -> [String]? {
    var s = line.trimmingCharacters(in: .whitespacesAndNewlines)
    if s.isEmpty { return nil }
    if s.hasPrefix("|") { s = String(s.dropFirst()) }
    if s.hasSuffix("|") {
        let chars = Array(s)
        var bs = 0
        var i = chars.count - 2
        while i >= 0 && chars[i] == "\\" { bs += 1; i -= 1 }
        if bs % 2 == 0 {
            let prefix = String(chars[0..<(chars.count - 1 - bs)])
            s = prefix + String(repeating: "\\", count: bs / 2)
        }
    }
    let chars = Array(s)
    var cells: [String] = []
    var cur: [Character] = []
    var i = 0
    while i < chars.count {
        if chars[i] == "\\" {
            var bs = 0
            while i + bs < chars.count && chars[i + bs] == "\\" { bs += 1 }
            if i + bs < chars.count && chars[i + bs] == "|" {
                for _ in 0..<(bs / 2) { cur.append("\\") }
                if bs % 2 == 1 {
                    cur.append("|")
                    i += bs + 1
                    continue
                }
                cells.append(String(cur).trimmingCharacters(in: .whitespacesAndNewlines))
                cur = []
                i += bs + 1
                continue
            }
            for _ in 0..<bs { cur.append("\\") }
            i += bs
            continue
        }
        if chars[i] == "|" {
            cells.append(String(cur).trimmingCharacters(in: .whitespacesAndNewlines))
            cur = []
            i += 1
            continue
        }
        cur.append(chars[i])
        i += 1
    }
    cells.append(String(cur).trimmingCharacters(in: .whitespacesAndNewlines))
    return cells.isEmpty ? nil : cells
}

private func isGFMTableTerminator(_ line: String) -> Bool {
    if line.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return true }
    if parseSimpleFenceLine(line) { return true }
    if parseATXHeading(line) != nil { return true }
    let chars = Array(line)
    var i = 0
    while i < chars.count && i < 3 && chars[i] == " " { i += 1 }
    if i < chars.count && chars[i] == ">" { return true }
    if i < chars.count && (i == 0 || chars[i] != " ") && isHorizontalRule(String(chars[i...]).trimmingCharacters(in: .whitespacesAndNewlines)) {
        return true
    }
    return isListItemLine(line)
}

private func parseGFMTableNextIdx(_ lines: [String], _ start: Int) -> Int? {
    if start + 1 >= lines.count { return nil }
    let line = lines[start], delimLine = lines[start + 1]
    guard hasUnescapedPipe(line), hasUnescapedPipe(delimLine),
          let headers = splitGFMTableRow(line), !headers.isEmpty,
          let cells = splitGFMTableRow(delimLine), !cells.isEmpty,
          headers.count == cells.count else { return nil }
    for c in cells {
        let trimmed = c.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.isEmpty { return nil }
        var inner = Array(trimmed)
        if inner.first == ":" { inner.removeFirst() }
        if inner.last == ":" { inner.removeLast() }
        if inner.isEmpty || !inner.allSatisfy({ $0 == "-" }) { return nil }
    }
    var j = start + 2
    while j < lines.count {
        if isGFMTableTerminator(lines[j]) { break }
        guard let rowCells = splitGFMTableRow(lines[j]), !rowCells.isEmpty else { break }
        j += 1
    }
    return j
}

private func isMarkdownEscapableChar(_ ch: Character) -> Bool {
    "\\`{}[]()#+-.!|~<>&*_".contains(ch)
}

private func delimiterBoundaryBefore(_ chars: [Character], _ idx: Int) -> Bool {
    if idx <= 0 { return true }
    guard let s = chars[idx - 1].unicodeScalars.last else { return true }
    return !CharacterSet.letters.contains(s) && !CharacterSet.decimalDigits.contains(s)
}

private func delimiterBoundaryAfter(_ chars: [Character], _ idx: Int) -> Bool {
    if idx >= chars.count { return true }
    guard let s = chars[idx].unicodeScalars.first else { return true }
    return !CharacterSet.letters.contains(s) && !CharacterSet.decimalDigits.contains(s)
}

private func findClosingBackticks(_ chars: [Character], from: Int, ticks: Int) -> Int? {
    var pos = from
    while pos < chars.count {
        if chars[pos] == "`" {
            var count = 0
            while pos + count < chars.count && chars[pos + count] == "`" { count += 1 }
            if count == ticks { return pos }
            pos += count
            continue
        }
        pos += 1
    }
    return nil
}

private func findCharSubsequence(_ chars: [Character], from: Int, needle: [Character]) -> Int? {
    guard !needle.isEmpty, from <= chars.count else { return nil }
    if from + needle.count > chars.count { return nil }
    var i = from
    while i + needle.count <= chars.count {
        var match = true
        for k in 0..<needle.count where chars[i + k] != needle[k] { match = false; break }
        if match { return i }
        i += 1
    }
    return nil
}

private func findClosingSingleEmphasis(_ chars: [Character], from: Int, ch: Character) -> Int? {
    var j = from
    while j < chars.count {
        if chars[j] == "\\" && j + 1 < chars.count { j += 2; continue }
        if chars[j] == ch {
            if j + 1 < chars.count && chars[j + 1] == ch && (j == from || chars[j - 1] == " " || chars[j - 1] == "\t") {
                if let found = findCharSubsequence(chars, from: j + 2, needle: [ch, ch]), found > j + 2 {
                    j = found + 2
                    continue
                }
            }
            if j > from && chars[j - 1] != " " { return j }
        }
        j += 1
    }
    return nil
}

private let namedHTMLEntities: [String: String] = [
    "amp": "&", "lt": "<", "gt": ">", "quot": "\"", "apos": "'",
    "nbsp": "\u{00A0}", "copy": "©", "reg": "®", "trade": "™", "hellip": "…", "mdash": "—", "ndash": "–",
    "lsquo": "‘", "rsquo": "’", "ldquo": "“", "rdquo": "”", "bull": "•", "middot": "·", "times": "×", "divide": "÷",
    "deg": "°", "plusmn": "±", "micro": "µ", "sect": "§", "para": "¶", "laquo": "«", "raquo": "»", "eacute": "é",
    "uuml": "ü", "ouml": "ö", "auml": "ä", "szlig": "ß", "aring": "å", "oslash": "ø"
]

private func decodeHTMLEntitySimple(_ cand: String) -> String? {
    guard cand.hasPrefix("&"), cand.hasSuffix(";"), cand.count >= 4 else { return nil }
    let inner = String(cand.dropFirst().dropLast())
    if inner.hasPrefix("#") {
        let body = String(inner.dropFirst())
        let isHex = body.hasPrefix("x") || body.hasPrefix("X")
        let digits = isHex ? String(body.dropFirst()) : body
        guard let code = UInt32(digits, radix: isHex ? 16 : 10), let scalar = Unicode.Scalar(code), code != 0 else { return nil }
        return String(scalar)
    }
    return namedHTMLEntities[inner] ?? namedHTMLEntities[inner.lowercased()]
}

private func decodeHTMLEntityAt(_ chars: [Character], start: Int) -> (String, Int)? {
    guard start < chars.count, chars[start] == "&" else { return nil }
    let limit = min(chars.count, start + 32)
    var semi = -1
    var j = start + 1
    while j < limit {
        let c = chars[j]
        if c == ";" { semi = j; break }
        if c == " " || c == "\t" || c == "\n" || c == "\r" || c == "<" || c == ">" || c == "&" { break }
        j += 1
    }
    guard semi > start + 1 else { return nil }
    let cand = String(chars[start...semi])
    guard let decoded = decodeHTMLEntitySimple(cand), decoded != cand else { return nil }
    return (decoded, semi + 1)
}

private let inlineFormattingHTMLTags: Set<String> = [
    "b", "strong", "i", "em", "u", "s", "del", "ins",
    "code", "kbd", "samp", "var", "mark", "small", "sub", "sup",
    "span", "a", "abbr", "cite", "q", "time", "font", "tt", "big",
    "strike", "bdi", "bdo", "wbr", "ruby", "rt", "rp", "br"
]

private func isASCIIIdentChar(_ ch: Character) -> Bool {
    ch.isASCII && (ch.isLetter || ch.isNumber || ch == "_")
}

private func asciiIndexFold(_ chars: [Character], from: Int, needle: String) -> Int? {
    let target = Array(needle.lowercased())
    guard !target.isEmpty, from <= chars.count else { return nil }
    var i = from
    while i + target.count <= chars.count {
        var ok = true
        for k in 0..<target.count {
            let ch = chars[i + k]
            if !ch.isASCII || ch.lowercased() != String(target[k]) { ok = false; break }
        }
        if ok { return i }
        i += 1
    }
    return nil
}

private func matchInlineFormattingHTMLTag(_ chars: [Character], start: Int) -> (String, Int)? {
    guard start < chars.count, chars[start] == "<" else { return nil }
    var pos = start + 1
    guard pos < chars.count else { return nil }
    var closing = false
    if chars[pos] == "/" { closing = true; pos += 1 }
    let nameStart = pos
    while pos < chars.count {
        let c = chars[pos]
        if (c >= "a" && c <= "z") || (c >= "A" && c <= "Z") { pos += 1 } else { break }
    }
    if pos == nameStart { return nil }
    let rawName = String(chars[nameStart..<pos])
    let lowerName = rawName.lowercased()
    guard inlineFormattingHTMLTags.contains(lowerName) else { return nil }
    guard pos < chars.count else { return nil }
    let afterName = chars[pos]
    guard afterName == ">" || afterName == "/" || afterName == " " || afterName == "\t" || afterName == "\n" || afterName == "\r" else { return nil }

    var end = -1
    var quote: Character?
    var j = pos
    while j < chars.count {
        let c = chars[j]
        if let q = quote {
            if c == q { quote = nil }
            j += 1
            continue
        }
        if closing {
            if c == ">" { end = j; break }
            if c != " " && c != "\t" { return nil }
            j += 1
            continue
        }
        if c == "\"" || c == "'" { quote = c; j += 1; continue }
        if c == "<" { return nil }
        if c == ">" { end = j; break }
        j += 1
    }
    if end < 0 { return nil }
    let innerAttrs = String(chars[pos..<end]).trimmingCharacters(in: .whitespacesAndNewlines)
    if !closing && !innerAttrs.isEmpty && innerAttrs != "/" {
        if !innerAttrs.contains("=") && innerAttrs.contains(",") { return nil }
    }
    if !closing && rawName.count == 1 && innerAttrs.isEmpty && start > 0 && isASCIIIdentChar(chars[start - 1]) {
        let firstChar = rawName.first!
        if firstChar >= "A" && firstChar <= "Z" { return nil }
        guard let closeRel = asciiIndexFold(chars, from: end + 1, needle: "</\(lowerName)") else { return nil }
        let slice = Array(chars[(end + 1)..<closeRel])
        if asciiIndexFold(slice, from: 0, needle: "<\(lowerName)") != nil { return nil }
    }
    if lowerName == "br" {
        return closing ? ("", end + 1) : ("\n", end + 1)
    }
    if lowerName == "code" && !closing && !innerAttrs.hasSuffix("/") {
        if let closeRel = asciiIndexFold(chars, from: end + 1, needle: "</code") {
            let closeStart = closeRel
            if let closeGt = chars[(closeStart)...].firstIndex(of: ">") {
                let tagInner = String(chars[(closeStart + 6)..<closeGt]).trimmingCharacters(in: .whitespacesAndNewlines)
                if tagInner.isEmpty {
                    let body = String(chars[(end + 1)..<closeStart])
                    return (decodeHTMLEntityString(body), closeGt + 1)
                }
            }
        }
    }
    return ("", end + 1)
}

private func decodeHTMLEntityString(_ s: String) -> String {
    let chars = Array(s)
    var out = ""
    var i = 0
    while i < chars.count {
        if chars[i] == "&", let (decoded, next) = decodeHTMLEntityAt(chars, start: i) {
            out.append(decoded)
            i = next
        } else {
            out.append(chars[i])
            i += 1
        }
    }
    return out
}

private func parseMarkdownLinkChars(_ chars: [Character], openBracket: Int) -> (String, Int)? {
    guard openBracket < chars.count, chars[openBracket] == "[" else { return nil }
    var depth = 0
    var closeBracket = -1
    var i = openBracket
    while i < chars.count {
        if chars[i] == "\\" { i += 2; continue }
        if chars[i] == "[" {
            depth += 1
        } else if chars[i] == "]" {
            depth -= 1
            if depth == 0 { closeBracket = i; break }
        }
        i += 1
    }
    guard closeBracket >= 0, closeBracket + 1 < chars.count, chars[closeBracket + 1] == "(" else { return nil }
    var pDepth = 0
    var closeParen = -1
    i = closeBracket + 1
    while i < chars.count {
        if chars[i] == "\\" { i += 2; continue }
        if chars[i] == "(" { pDepth += 1 }
        else if chars[i] == ")" {
            pDepth -= 1
            if pDepth == 0 { closeParen = i; break }
        }
        i += 1
    }
    guard closeParen >= 0 else { return nil }
    return (String(chars[(openBracket + 1)..<closeBracket]), closeParen + 1)
}

private func stripInlineMarkdown(_ s: String) -> String {
    if s.isEmpty { return "" }
    let chars = Array(s)
    var out = ""
    var i = 0
    while i < chars.count {
        if chars[i] == "\\", i + 1 < chars.count, isMarkdownEscapableChar(chars[i + 1]) {
            out.append(chars[i + 1])
            i += 2
            continue
        }
        if chars[i] == "`" {
            var ticks = 0
            while i + ticks < chars.count && chars[i + ticks] == "`" { ticks += 1 }
            if let closeIdx = findClosingBackticks(chars, from: i + ticks, ticks: ticks) {
                var content = Array(chars[(i + ticks)..<closeIdx])
                if content.count >= 2, content.first == " ", content.last == " ", content.contains(where: { $0 != " " }) {
                    content = Array(content.dropFirst().dropLast())
                }
                out.append(contentsOf: content)
                i = closeIdx + ticks
                continue
            }
            out.append(contentsOf: chars[i..<(i + ticks)])
            i += ticks
            continue
        }
        if chars[i] == "<", let (repl, nextIdx) = matchInlineFormattingHTMLTag(chars, start: i) {
            out.append(repl)
            i = nextIdx
            continue
        }
        if chars[i] == "&", let (decoded, nextIdx) = decodeHTMLEntityAt(chars, start: i) {
            out.append(decoded)
            i = nextIdx
            continue
        }
        if chars[i] == "!", i + 1 < chars.count, chars[i + 1] == "[", let (label, nextIdx) = parseMarkdownLinkChars(chars, openBracket: i + 1) {
            out.append(stripInlineMarkdown(label))
            i = nextIdx
            continue
        }
        if chars[i] == "[", let (label, nextIdx) = parseMarkdownLinkChars(chars, openBracket: i) {
            out.append(stripInlineMarkdown(label))
            i = nextIdx
            continue
        }
        if chars[i] == "~", i + 1 < chars.count, chars[i + 1] == "~" {
            if let mAbs = findCharSubsequence(chars, from: i + 2, needle: ["~", "~"]), mAbs > i + 2 {
                out.append(stripInlineMarkdown(String(chars[(i + 2)..<mAbs])))
                i = mAbs + 2
                continue
            }
        }
        if chars[i] == "*", i + 2 < chars.count, chars[i + 1] == "*", chars[i + 2] == "*" {
            if let mAbs = findCharSubsequence(chars, from: i + 3, needle: ["*", "*", "*"]), mAbs > i + 3 {
                out.append(stripInlineMarkdown(String(chars[(i + 3)..<mAbs])))
                i = mAbs + 3
                continue
            }
            if let innerBold = findCharSubsequence(chars, from: i + 3, needle: ["*", "*"]), innerBold > i + 3 {
                let afterBold = innerBold + 2
                if afterBold <= chars.count, let closeRel = chars[afterBold...].firstIndex(of: "*"), closeRel > i + 1, chars[closeRel - 1] != " " {
                    out.append(stripInlineMarkdown(String(chars[(i + 1)..<closeRel])))
                    i = closeRel + 1
                    continue
                }
            }
        }
        if chars[i] == "_", i + 2 < chars.count, chars[i + 1] == "_", chars[i + 2] == "_", delimiterBoundaryBefore(chars, i) {
            if let mAbs = findCharSubsequence(chars, from: i + 3, needle: ["_", "_", "_"]), mAbs > i + 3, delimiterBoundaryAfter(chars, mAbs + 3) {
                out.append(stripInlineMarkdown(String(chars[(i + 3)..<mAbs])))
                i = mAbs + 3
                continue
            }
        }
        if chars[i] == "*", i + 1 < chars.count, chars[i + 1] == "*" {
            if let mAbs = findCharSubsequence(chars, from: i + 2, needle: ["*", "*"]), mAbs > i + 2 {
                var endIdx = mAbs
                if mAbs + 2 < chars.count && chars[mAbs + 2] == "*" && chars[(i + 2)..<mAbs].contains("*") { endIdx += 1 }
                out.append(stripInlineMarkdown(String(chars[(i + 2)..<endIdx])))
                i = endIdx + 2
                continue
            }
        }
        if chars[i] == "_", i + 1 < chars.count, chars[i + 1] == "_", delimiterBoundaryBefore(chars, i) {
            if let mAbs = findCharSubsequence(chars, from: i + 2, needle: ["_", "_"]), mAbs > i + 2 {
                var endIdx = mAbs
                if mAbs + 2 < chars.count && chars[mAbs + 2] == "_" && chars[(i + 2)..<mAbs].contains("_") { endIdx += 1 }
                if delimiterBoundaryAfter(chars, endIdx + 2) {
                    out.append(stripInlineMarkdown(String(chars[(i + 2)..<endIdx])))
                    i = endIdx + 2
                    continue
                }
            }
        }
        if chars[i] == "*", i + 1 < chars.count, chars[i + 1] != " ", chars[i + 1] != "*" {
            if let closeIdx = findClosingSingleEmphasis(chars, from: i + 1, ch: "*"), closeIdx > i + 1 {
                out.append(stripInlineMarkdown(String(chars[(i + 1)..<closeIdx])))
                i = closeIdx + 1
                continue
            }
        }
        if chars[i] == "_", i + 1 < chars.count, chars[i + 1] != " ", chars[i + 1] != "_", delimiterBoundaryBefore(chars, i) {
            if let closeIdx = findClosingSingleEmphasis(chars, from: i + 1, ch: "_"), closeIdx > i + 1, delimiterBoundaryAfter(chars, closeIdx + 1) {
                out.append(stripInlineMarkdown(String(chars[(i + 1)..<closeIdx])))
                i = closeIdx + 1
                continue
            }
        }
        out.append(chars[i])
        i += 1
    }
    return out
}

private func generateHeadingSlug(_ title: String) -> String {
    var out = ""
    var prevHyphen = false
    let lowered = title.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    for r in lowered.unicodeScalars {
        if CharacterSet.letters.contains(r) || CharacterSet.decimalDigits.contains(r) {
            out.unicodeScalars.append(r)
            prevHyphen = false
        } else if r == "-" {
            out.append("-")
            prevHyphen = true
        } else if r == "_" {
            out.append("_")
            prevHyphen = false
        } else if isGoUnicodeSpace(r.value) {
            if !out.isEmpty && !prevHyphen {
                out.append("-")
                prevHyphen = true
            }
        }
    }
    while out.hasPrefix("-") { out.removeFirst() }
    while out.hasSuffix("-") { out.removeLast() }
    return out.isEmpty ? "section" : out
}

public func extractMarkdownOutline(_ markdown: String) -> [OutlineHeadingDto] {
    let lines = markdown
        .replacingOccurrences(of: "\r\n", with: "\n")
        .replacingOccurrences(of: "\r", with: "\n")
        .components(separatedBy: "\n")
    var headings: [OutlineHeadingDto] = []
    var slugCounts: [String: Int] = [:]

    func addHeading(_ level: Int, _ rawTitle: String, _ lineNum: Int) {
        let title = stripInlineMarkdown(rawTitle).trimmingCharacters(in: .whitespacesAndNewlines)
        if title.isEmpty { return }
        let baseSlug = generateHeadingSlug(title)
        let n = slugCounts[baseSlug] ?? 0
        let slug = n > 0 ? "\(baseSlug)-\(n)" : baseSlug
        slugCounts[baseSlug] = n + 1
        headings.append(OutlineHeadingDto(level: level, title: title, slug: slug, line: lineNum))
    }

    var inFence = false
    var fenceChar: Character = " "
    var fenceLen = 0
    var fenceQuoteDepth = 0
    var canStartIndentedCode = true
    var inIndentedCode = false
    var paraLines: [String] = []
    var paraStartLine = 0

    func clearPara() {
        paraLines = []
        paraStartLine = 0
    }

    var i = 0
    while i < lines.count {
        let line = lines[i]
        let (qDepth, _) = stripBlockquotePrefix(line)
        if inFence && fenceQuoteDepth > 0 && qDepth < fenceQuoteDepth {
            inFence = false
            fenceChar = " "
            fenceLen = 0
            fenceQuoteDepth = 0
        }
        let fence = parseFlexibleFenceLine(line)
        if fence.ok {
            if !inFence {
                inFence = true
                fenceChar = fence.fenceChar
                fenceLen = fence.fenceLen
                fenceQuoteDepth = fence.quoteDepth
                clearPara()
                canStartIndentedCode = false
                inIndentedCode = false
                i += 1
                continue
            }
            if fence.quoteDepth == fenceQuoteDepth && fence.fenceChar == fenceChar && fence.fenceLen >= fenceLen && fence.info.isEmpty {
                inFence = false
                fenceChar = " "
                fenceLen = 0
                fenceQuoteDepth = 0
                canStartIndentedCode = true
                i += 1
                continue
            }
        }
        if inFence { i += 1; continue }

        let trimmed = line.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.isEmpty {
            clearPara()
            canStartIndentedCode = true
            inIndentedCode = false
            i += 1
            continue
        }

        if (canStartIndentedCode || inIndentedCode) && leadingIndentColumns(line) >= 4 {
            clearPara()
            inIndentedCode = true
            canStartIndentedCode = false
            i += 1
            continue
        }
        inIndentedCode = false

        if !paraLines.isEmpty, let level = parseSetextUnderline(line) {
            addHeading(level, paraLines.joined(separator: " "), paraStartLine)
            clearPara()
            canStartIndentedCode = true
            i += 1
            continue
        }

        if let nextIdx = parseGFMTableNextIdx(lines, i) {
            clearPara()
            canStartIndentedCode = false
            i = nextIdx
            continue
        }

        if let (level, rawTitle) = parseATXHeading(line) {
            clearPara()
            canStartIndentedCode = true
            addHeading(level, rawTitle, i + 1)
            i += 1
            continue
        }

        if qDepth > 0 || isListItemLine(line) || (leadingIndentColumns(line) < 4 && isHorizontalRule(trimmed)) {
            clearPara()
            canStartIndentedCode = false
            i += 1
            continue
        }

        if paraLines.isEmpty { paraStartLine = i + 1 }
        paraLines.append(trimmed)
        canStartIndentedCode = false
        i += 1
    }
    return headings
}

public enum MarkdownComplexityGuard: Sendable {
    public static let maxChars: Int = 28_000
    public static let maxLines: Int = 600
    public static let maxFences: Int = 24

    public static func isComplex(_ markdown: String) -> Bool {
        if markdown.count > maxChars { return true }
        var lineCount = 0
        var fenceCount = 0
        for line in markdown.split(separator: "\n", omittingEmptySubsequences: false) {
            lineCount += 1
            if lineCount > maxLines { return true }
            let trimmed = line.trimmingCharacters(in: .whitespaces)
            if trimmed.hasPrefix("```") || trimmed.hasPrefix("~~~") {
                fenceCount += 1
                if fenceCount > maxFences { return true }
            }
        }
        return false
    }
}

public func formatRelativeAge(from isoTimestamp: String, now: Date = Date(), localeTag: String = "en-US") -> String {
    let trimmed = isoTimestamp.trimmingCharacters(in: .whitespacesAndNewlines)
    guard let ms = parseIsoTimestampMs(trimmed) else { return "" }
    if trimmed.hasPrefix("0001-") || ms <= -62_135_596_800_000 { return "" }
    let nowMs = Int64((now.timeIntervalSince1970 * 1000).rounded(.down))
    let elapsedMs = nowMs - ms
    if elapsedMs < 1000 {
        return SkeinStringCatalog.resolve(localeTag, SkeinStr.sidebar_completed_age_just_now)
    }
    let secs = Int(elapsedMs / 1000)
    if secs < 60 {
        return SkeinStringCatalog.resolve(localeTag, SkeinStr.sidebar_completed_age_seconds, secs)
    }
    let mins = secs / 60
    if mins < 60 {
        return SkeinStringCatalog.resolve(localeTag, SkeinStr.sidebar_completed_age_minutes, mins)
    }
    let hours = mins / 60
    if hours < 24 {
        return SkeinStringCatalog.resolve(localeTag, SkeinStr.sidebar_completed_age_hours, hours)
    }
    return SkeinStringCatalog.resolve(localeTag, SkeinStr.sidebar_completed_age_days, hours / 24)
}
