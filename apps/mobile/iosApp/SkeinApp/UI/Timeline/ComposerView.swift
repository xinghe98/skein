import Foundation
import ImageIO
import PhotosUI
import SwiftUI
import UIKit
import UniformTypeIdentifiers

// MARK: - Autocomplete Models & Helpers

public enum ComposerAutocompleteKind: Sendable {
    case mention
    case slash
}

public struct ComposerAutocompleteTrigger: Sendable, Equatable {
    public let kind: ComposerAutocompleteKind
    public let query: String
    public let tokenRange: Range<String.Index>
}

public struct ComposerAutocompleteCandidate: Identifiable, Sendable {
    public let id: String
    public let kind: String // "session", "role", "file", "dir", "command"
    public let label: String
    public let detail: String
    public let insertText: String
    public let badge: String
}

private let composerBuiltinRoleSlugs: Set<String> = [
    ProtocolConstants.roleBuiltinDefault,
    ProtocolConstants.roleBuiltinTask,
    ProtocolConstants.roleBuiltinReview,
    ProtocolConstants.roleBuiltinPlan,
    ProtocolConstants.roleLegacyFast
]

private func isComposerCjkWordChar(_ ch: Character) -> Bool {
    for scalar in ch.unicodeScalars {
        let v = scalar.value
        if (0x4E00...0x9FFF).contains(v) ||
            (0x3400...0x4DBF).contains(v) ||
            (0x20000...0x2A6DF).contains(v) ||
            (0x3040...0x30FF).contains(v) ||
            (0xAC00...0xD7AF).contains(v) {
            return true
        }
    }
    return false
}

private func isComposerPunctuationOrSymbol(_ ch: Character) -> Bool {
    guard let first = ch.unicodeScalars.first else { return false }
    switch first.properties.generalCategory {
    case .connectorPunctuation,
         .dashPunctuation,
         .openPunctuation,
         .closePunctuation,
         .initialPunctuation,
         .finalPunctuation,
         .otherPunctuation,
         .mathSymbol,
         .currencySymbol,
         .modifierSymbol,
         .otherSymbol:
        return true
    default:
        return false
    }
}

private func isComposerMentionPrefixBoundary(_ ch: Character) -> Bool {
    if ch.isWhitespace || isComposerCjkWordChar(ch) { return true }
    switch ch {
    case "[", "_", "-", "/", "\\", ".", "@":
        return false
    default:
        break
    }
    if ch.isLetter || ch.isNumber { return false }
    return isComposerPunctuationOrSymbol(ch)
}

private func isComposerBracketMentionPrefixBoundary(_ ch: Character) -> Bool {
    if ch.isWhitespace || isComposerCjkWordChar(ch) { return true }
    switch ch {
    case "(", "[", "{", ",", ";", ":":
        return true
    default:
        break
    }
    if ch.isLetter || ch.isNumber { return false }
    return isComposerPunctuationOrSymbol(ch)
}

private func isComposerFileMentionStopChar(_ ch: Character) -> Bool {
    if ch.isWhitespace { return true }
    switch ch {
    case "\"", "'", "`", "[", "]", "(", ")", "{", "}", "<", ">",
         "，", "。", "、", "；", "：", "！", "？",
         "（", "）", "【", "】", "《", "》", "「", "」", "『", "』",
         "“", "”", "‘", "’":
        return true
    default:
        return false
    }
}

private func isComposerRoleSlugChar(_ ch: Character) -> Bool {
    guard ch.unicodeScalars.count == 1, let s = ch.unicodeScalars.first else { return false }
    return (s >= "a" && s <= "z") || (s >= "A" && s <= "Z") || (s >= "0" && s <= "9") || s == "_" || s == "-"
}

private func trimComposerMentionTrailingPunctuation(_ raw: String) -> String {
    let trailing: Set<Character> = [",", ".", ";", ":", "!", "?", ")", "]", "}"]
    var s = raw
    while let last = s.last, trailing.contains(last) {
        s.removeLast()
    }
    return s
}

private func normalizeComposerMentionFilePath(_ raw: String) -> String {
    var s = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        .replacingOccurrences(of: "\\", with: "/")
    while s.hasPrefix("./") && s.count > 2 {
        s.removeFirst(2)
    }
    return s
}

private func parseComposerMentionLineSuffix(_ raw: String) -> (path: String, startLine: Int, endLine: Int) {
    let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
    guard !trimmed.isEmpty else { return ("", 0, 0) }
    // Protect Windows drive colon (e.g. C:/...) from being split as a line suffix
    let safeStartOffset: Int
    let chars = Array(trimmed)
    if chars.count >= 2 && chars[0].isLetter && chars[1] == ":" {
        safeStartOffset = 2
    } else if chars.count >= 3 && chars[0] == "/" && chars[1].isLetter && chars[2] == ":" {
        safeStartOffset = 3
    } else {
        safeStartOffset = 0
    }
    let prefix = String(chars[..<safeStartOffset])
    let tail = String(chars[safeStartOffset...])

    guard let colonIdx = tail.lastIndex(of: ":"), colonIdx > tail.startIndex else {
        return (trimmed, 0, 0)
    }
    let baseTail = String(tail[..<colonIdx])
    let suffixRaw = String(tail[tail.index(after: colonIdx)...])
    guard !suffixRaw.isEmpty else { return (trimmed, 0, 0) }

    func parseLineNum(_ token: String) -> Int? {
        var t = token
        if t.hasPrefix("L") || t.hasPrefix("l") { t.removeFirst() }
        guard !t.isEmpty, t.allSatisfy({ $0.isASCII && $0.isNumber }), let n = Int(t), n > 0 else {
            return nil
        }
        return n
    }

    if let dashIdx = suffixRaw.firstIndex(of: "-") {
        let left = String(suffixRaw[..<dashIdx])
        let right = String(suffixRaw[suffixRaw.index(after: dashIdx)...])
        if let start = parseLineNum(left), let end = parseLineNum(right) {
            let lo = min(start, end)
            let hi = max(start, end)
            return (prefix + baseTail, lo, hi == lo ? 0 : hi)
        }
    } else if let line = parseLineNum(suffixRaw) {
        return (prefix + baseTail, line, 0)
    }
    return (trimmed, 0, 0)
}

private func looksLikeComposerFilePath(_ path: String) -> Bool {
    guard !path.isEmpty, path != ".", path != ".." else { return false }
    if path.contains("/") { return true }
    let base = (path as NSString).lastPathComponent
    guard let dotIdx = base.lastIndex(of: ".") else { return false }
    let ext = String(base[base.index(after: dotIdx)...])
    guard !ext.isEmpty, ext.count <= 16 else { return false }
    if dotIdx == base.startIndex {
        return ext.lowercased() == "env"
    }
    return ext.allSatisfy { ch in
        ch.isASCII && (ch.isLetter || ch.isNumber || ch == "_" || ch == "-")
    }
}

func mergeComposerMentionAttachments(
    prompt: String,
    attachments: [ContextAttachment],
    roleSummaries: [String: String]
) -> [ContextAttachment] {
    guard !prompt.isEmpty, prompt.contains("@") else { return attachments }

    var normalizedSummaries: [String: String] = [:]
    var customRoleSlugs: Set<String> = []
    for (rawKey, summary) in roleSummaries {
        let lower = ModelRoleRules.normalizeRoleName(rawKey)
        let canonical = ModelRoleRules.canonicalRoleName(rawKey)
        if !lower.isEmpty {
            normalizedSummaries[lower] = summary
            customRoleSlugs.insert(lower)
        }
        if !canonical.isEmpty {
            if normalizedSummaries[canonical] == nil {
                normalizedSummaries[canonical] = summary
            }
            customRoleSlugs.insert(canonical)
        }
    }

    struct DedupKey: Hashable {
        let kind: String
        let path: String
        let startLine: Int
        let endLine: Int
    }

    func dedupKey(for att: ContextAttachment) -> DedupKey {
        let normKind = att.kind.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let normPath: String
        if normKind == ProtocolConstants.contextAttachmentRole {
            normPath = ModelRoleRules.canonicalRoleName(att.path)
        } else {
            normPath = att.path
        }
        return DedupKey(kind: normKind, path: normPath, startLine: att.startLine, endLine: att.endLine)
    }

    var result = attachments
    var seen = Set(attachments.map(dedupKey))

    func appendUnique(_ att: ContextAttachment) {
        let key = dedupKey(for: att)
        if seen.insert(key).inserted {
            result.append(att)
        }
    }

    let chars = Array(prompt)
    var i = 0
    while i < chars.count {
        if chars[i] != "@" {
            i += 1
            continue
        }
        guard i + 1 < chars.count else { break }
        let next = chars[i + 1]

        // Skip @[...] bracketed session tokens
        if next == "[" {
            var j = i + 2
            var foundClose = -1
            while j < chars.count {
                if chars[j] == "\n" || chars[j] == "\r" { break }
                if chars[j] == "]" {
                    foundClose = j
                    break
                }
                j += 1
            }
            i = foundClose >= 0 ? foundClose + 1 : i + 2
            continue
        }

        // Quoted @"path with spaces" (optional :line or :start-end inside or right after quote)
        if next == "\"" {
            if i > 0 && !isComposerBracketMentionPrefixBoundary(chars[i - 1]) {
                i += 2
                continue
            }
            var j = i + 2
            var foundClose = -1
            while j < chars.count {
                if chars[j] == "\n" || chars[j] == "\r" { break }
                if chars[j] == "\"" {
                    foundClose = j
                    break
                }
                j += 1
            }
            guard foundClose >= 0 else {
                i += 2
                continue
            }
            let innerRaw = String(chars[(i + 2)..<foundClose]).trimmingCharacters(in: .whitespacesAndNewlines)
            var nextPos = foundClose + 1
            var trailingSuffix = ""
            if nextPos < chars.count && chars[nextPos] == ":" {
                var k = nextPos + 1
                while k < chars.count && !isComposerFileMentionStopChar(chars[k]) {
                    k += 1
                }
                let cand = trimComposerMentionTrailingPunctuation(String(chars[nextPos..<k]))
                if !cand.isEmpty {
                    trailingSuffix = cand
                    nextPos = k
                }
            }
            if !innerRaw.isEmpty {
                let combined = trailingSuffix.isEmpty ? innerRaw : (innerRaw + trailingSuffix)
                let parsed = parseComposerMentionLineSuffix(combined)
                let normPath = normalizeComposerMentionFilePath(parsed.path)
                if !normPath.isEmpty {
                    appendUnique(ContextAttachment(
                        kind: ProtocolConstants.attachmentFile,
                        path: normPath,
                        startLine: parsed.startLine,
                        endLine: parsed.endLine,
                        content: ""
                    ))
                }
            }
            i = nextPos
            continue
        }

        // Unquoted @mention: enforce prefix boundary (skips emails like user@example.com)
        if i > 0 && !isComposerMentionPrefixBoundary(chars[i - 1]) {
            i += 1
            continue
        }

        var end = i + 1
        while end < chars.count && !isComposerFileMentionStopChar(chars[end]) {
            end += 1
        }
        let rawToken = trimComposerMentionTrailingPunctuation(String(chars[(i + 1)..<end]))
            .trimmingCharacters(in: .whitespacesAndNewlines)
        i = max(i + 1, end)
        guard !rawToken.isEmpty else { continue }

        // Check role slug first (strict role-slug charset so @task/foo.go or @task.swift stay file paths)
        if rawToken.allSatisfy(isComposerRoleSlugChar) {
            let lower = rawToken.lowercased()
            let canonical = ModelRoleRules.canonicalRoleName(lower)
            if composerBuiltinRoleSlugs.contains(lower) ||
                composerBuiltinRoleSlugs.contains(canonical) ||
                customRoleSlugs.contains(lower) ||
                customRoleSlugs.contains(canonical) {
                let resolvedSlug = customRoleSlugs.contains(lower) ? lower : canonical
                let summary = normalizedSummaries[lower] ?? normalizedSummaries[canonical] ?? ""
                appendUnique(ContextAttachment(
                    kind: ProtocolConstants.contextAttachmentRole,
                    path: resolvedSlug,
                    content: summary
                ))
                continue
            }
        }

        // File path mention (with optional :line or :start-end)
        let parsed = parseComposerMentionLineSuffix(rawToken)
        let normPath = normalizeComposerMentionFilePath(parsed.path)
        if looksLikeComposerFilePath(normPath) {
            appendUnique(ContextAttachment(
                kind: ProtocolConstants.attachmentFile,
                path: normPath,
                startLine: parsed.startLine,
                endLine: parsed.endLine,
                content: ""
            ))
        }
    }

    return result
}

public func detectComposerAutocompleteTrigger(
    in text: String,
    cursorOffset: Int? = nil
) -> ComposerAutocompleteTrigger? {
    guard !text.isEmpty else { return nil }
    let cursorIdx: String.Index
    if let offset = cursorOffset {
        let clamped = min(max(offset, 0), text.count)
        cursorIdx = text.index(text.startIndex, offsetBy: clamped)
    } else {
        cursorIdx = text.endIndex
    }
    guard cursorIdx > text.startIndex else { return nil }
    if cursorIdx < text.endIndex && !text[cursorIdx].isWhitespace {
        return nil
    }

    let beforeCursor = text[..<cursorIdx]

    // Line-start slash command: `/query` with no whitespace before caret
    if beforeCursor.hasPrefix("/") && !beforeCursor.contains(where: { $0.isWhitespace }) {
        let query = String(beforeCursor.dropFirst())
        return ComposerAutocompleteTrigger(kind: .slash, query: query, tokenRange: text.startIndex..<cursorIdx)
    }

    // Restrict mention scan to current line before cursor
    var lineStart = text.startIndex
    var scan = cursorIdx
    while scan > text.startIndex {
        let prev = text.index(before: scan)
        let ch = text[prev]
        if ch == "\n" || ch == "\r" {
            lineStart = scan
            break
        }
        scan = prev
    }
    let linePrefix = text[lineStart..<cursorIdx]

    // Quoted `@"path with spaces` (unclosed) or `@"path with spaces"` (closing quote paired with @" at cursor)
    if linePrefix.hasSuffix("\"") {
        let beforeClosingQuote = text.index(before: cursorIdx)
        if beforeClosingQuote > lineStart {
            let innerSearchRange = lineStart..<beforeClosingQuote
            if let openRange = text.range(of: "@\"", options: .backwards, range: innerSearchRange) {
                let afterOpen = text[openRange.upperBound..<beforeClosingQuote]
                let boundaryOk = openRange.lowerBound == text.startIndex
                    || isComposerBracketMentionPrefixBoundary(text[text.index(before: openRange.lowerBound)])
                if boundaryOk && !afterOpen.contains("\"") && !afterOpen.contains("\n") && !afterOpen.contains("\r") {
                    return ComposerAutocompleteTrigger(
                        kind: .mention,
                        query: String(afterOpen),
                        tokenRange: openRange.lowerBound..<cursorIdx
                    )
                }
            }
        }
    } else if let openRange = text.range(of: "@\"", options: .backwards, range: lineStart..<cursorIdx) {
        let afterOpen = text[openRange.upperBound..<cursorIdx]
        let boundaryOk = openRange.lowerBound == text.startIndex
            || isComposerBracketMentionPrefixBoundary(text[text.index(before: openRange.lowerBound)])
        if boundaryOk && !afterOpen.contains("\"") && !afterOpen.contains("\n") && !afterOpen.contains("\r") {
            return ComposerAutocompleteTrigger(
                kind: .mention,
                query: String(afterOpen),
                tokenRange: openRange.lowerBound..<cursorIdx
            )
        }
    }

    // Trailing unquoted `@query` on current line before cursor
    var idx = cursorIdx
    while idx > lineStart {
        let prev = text.index(before: idx)
        let ch = text[prev]
        if isComposerFileMentionStopChar(ch) { break }
        if ch == "@" {
            let boundaryOk = prev == text.startIndex
                || isComposerMentionPrefixBoundary(text[text.index(before: prev)])
            if boundaryOk {
                let query = String(text[text.index(after: prev)..<cursorIdx])
                return ComposerAutocompleteTrigger(kind: .mention, query: query, tokenRange: prev..<cursorIdx)
            }
            break
        }
        idx = prev
    }
    return nil
}

public func formatMentionInsertToken(_ path: String, isDir: Bool = false) -> String {
    let trimmed = path.trimmingCharacters(in: .whitespacesAndNewlines)
    let normalized = isDir && !trimmed.hasSuffix("/") ? "\(trimmed)/" : trimmed
    if normalized.contains(" ") {
        return "@\"\(normalized)\" "
    }
    return "@\(normalized) "
}

public func removeImageTagAndRenumber(in text: String, removedOrdinal: Int) -> String {
    var out = text.replacingOccurrences(of: "[Image #\(removedOrdinal)]", with: "")
    // Renumber any higher ordinals down by 1
    var n = removedOrdinal + 1
    while n <= 32 {
        let marker = "[Image #\(n)]"
        if out.contains(marker) {
            out = out.replacingOccurrences(of: marker, with: "[Image #\(n - 1)]")
        }
        n += 1
    }
    while out.contains("  ") {
        out = out.replacingOccurrences(of: "  ", with: " ")
    }
    return out.trimmingCharacters(in: .whitespaces)
}

public func extractImageOrdinals(in text: String) -> Set<Int> {
    var result: Set<Int> = []
    guard let regex = try? NSRegularExpression(pattern: #"\[Image #(\d+)\]"#) else { return result }
    let range = NSRange(text.startIndex..., in: text)
    for match in regex.matches(in: text, range: range) {
        let g = match.range(at: 1)
        if g.location != NSNotFound, let sr = Range(g, in: text), let n = Int(text[sr]) {
            result.insert(n)
        }
    }
    return result
}

// MARK: - ComposerView (Context Bar + Autocomplete + Attachments + 4-Verb Send)

@MainActor
public struct ComposerView: View {
    public let session: Session?
    public let isDraftMode: Bool
    public let hostId: String
    public let projectId: String
    public let worktreeId: String
    public let branchLabel: String
    public let harness: String
    public let model: String
    public let effort: String
    public let accessMode: String
    public let isRunning: Bool
    public let activeTurnId: String
    public let contextUsage: ContextWindowUsage?
    public let modifiedFiles: [String]
    @Binding public var text: String
    @Binding public var attachments: [ContextAttachment]
    public let onUpdateAccessMode: (String) -> Void
    public let onUpdateWorktree: (WorktreeInfo) -> Void
    public let onUpdateModelHarness: (_ harness: String, _ model: String, _ effort: String) -> Void
    public let onSendVerb: (_ delivery: String) -> Void
    public let onStop: () -> Void
    public let onReactivate: () -> Void
    public let externalModelPickerTrigger: Binding<Bool>?

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    @State private var showAttachSheet = false
    @State private var showAccessSheet = false
    @State private var showWhereSheet = false
    @State private var showModelSheet = false
    @State private var showContextSheet = false
    @State private var showPhotoPicker = false
    @State private var showFileImporter = false
    @State private var selectedPhotoItems: [PhotosPickerItem] = []
    @State private var uploadingAttachment = false
    @State private var rankedFiles: [RankedFileCandidateDto] = []
    @State private var sessionCommands: [SlashCommand] = []
    @State private var modelRoles: [ResolvedModelRole] = []
    @State private var allWorktreeFiles: [String] = []
    @FocusState private var isTextFocused: Bool

    private nonisolated static let maxAttachmentBytes = 10 * 1024 * 1024
    private nonisolated static let maxAttachmentMB = 10
    private nonisolated static let imageMaxDimensionPx: CGFloat = 2048
    private nonisolated static let attachmentTextInlineLimitBytes = 512 * 1024

    private nonisolated static let imageInputExtensions: Set<String> = [
        "png", "jpg", "jpeg", "webp", "gif", "bmp", "heic", "heif", "avif", "tiff", "tif"
    ]

    private nonisolated static let textMimeTypes: Set<String> = [
        "application/json",
        "application/xml",
        "application/javascript",
        "application/x-yaml"
    ]

    private nonisolated static let textFileExtensions: Set<String> = [
        "kt", "go", "swift", "ts", "tsx", "js", "py", "rs",
        "md", "txt", "json", "yaml", "yml", "toml", "xml", "csv",
        "sh", "ps1", "sql", "html", "css", "c", "h", "cpp", "java",
        "gradle", "properties", "env"
    ]

    public init(
        session: Session?,
        isDraftMode: Bool,
        hostId: String,
        projectId: String,
        worktreeId: String,
        branchLabel: String,
        harness: String,
        model: String,
        effort: String,
        accessMode: String,
        isRunning: Bool,
        activeTurnId: String,
        contextUsage: ContextWindowUsage?,
        modifiedFiles: [String] = [],
        text: Binding<String>,
        attachments: Binding<[ContextAttachment]>,
        onUpdateAccessMode: @escaping (String) -> Void,
        onUpdateWorktree: @escaping (WorktreeInfo) -> Void,
        onUpdateModelHarness: @escaping (_ harness: String, _ model: String, _ effort: String) -> Void,
        onSendVerb: @escaping (_ delivery: String) -> Void,
        onStop: @escaping () -> Void,
        onReactivate: @escaping () -> Void,
        externalModelPickerTrigger: Binding<Bool>? = nil
    ) {
        self.session = session
        self.isDraftMode = isDraftMode
        self.hostId = hostId
        self.projectId = projectId
        self.worktreeId = worktreeId
        self.branchLabel = branchLabel
        self.harness = harness
        self.model = model
        self.effort = effort
        self.accessMode = accessMode
        self.isRunning = isRunning
        self.activeTurnId = activeTurnId
        self.contextUsage = contextUsage
        self.modifiedFiles = modifiedFiles
        self._text = text
        self._attachments = attachments
        self.onUpdateAccessMode = onUpdateAccessMode
        self.onUpdateWorktree = onUpdateWorktree
        self.onUpdateModelHarness = onUpdateModelHarness
        self.onSendVerb = onSendVerb
        self.onStop = onStop
        self.onReactivate = onReactivate
        self.externalModelPickerTrigger = externalModelPickerTrigger
    }

    private var canSteer: Bool {
        session?.capabilities.canSteer ?? false
    }

    private var supportsCancel: Bool {
        session?.capabilities.supportsCancel ?? true
    }

    private var hasContent: Bool {
        !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || !attachments.isEmpty
    }

    private var isArchived: Bool {
        session?.archived ?? false
    }

    private var activeTrigger: ComposerAutocompleteTrigger? {
        detectComposerAutocompleteTrigger(in: text)
    }

    private var autocompleteCandidates: [ComposerAutocompleteCandidate] {
        guard let trigger = activeTrigger else { return [] }
        let q = trigger.query.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()

        if trigger.kind == .slash {
            let cmds = sessionCommands.isEmpty ? (session.flatMap { store.snapshot.sessionCommands[$0.id] } ?? []) : sessionCommands
            let filtered = q.isEmpty ? cmds : cmds.filter { $0.name.lowercased().contains(q) || $0.description.lowercased().contains(q) }
            return Array(filtered.prefix(12)).map { cmd in
                ComposerAutocompleteCandidate(
                    id: "cmd:\(cmd.name)",
                    kind: "command",
                    label: "/\(cmd.name)",
                    detail: cmd.description,
                    insertText: "/\(cmd.name) ",
                    badge: cmd.source
                )
            }
        }

        // @mention: peers + roles + ranked files & directories
        var out: [ComposerAutocompleteCandidate] = []

        // Peer sessions in same project
        let peers = store.snapshot.sessions.values.filter { s in
            !s.archived && s.id != session?.id && (projectId.isEmpty || s.projectId == projectId)
        }
        for p in peers where q.isEmpty || p.title.lowercased().contains(q) || p.id.lowercased().contains(q) {
            out.append(ComposerAutocompleteCandidate(
                id: "sess:\(p.id)",
                kind: "session",
                label: p.title.isEmpty ? p.id : p.title,
                detail: HarnessRegistry.shortLabel(p.harness),
                insertText: "",
                badge: skeinTr(locale, SkeinStr.timeline_role_assistant)
            ))
            if out.count >= 4 { break }
        }

        // Configured model roles
        let roles = modelRoles.isEmpty ? (store.snapshot.hosts.first(where: { $0.host.id == hostId })?.roles ?? []) : modelRoles
        for role in roles where role.configured && (q.isEmpty || role.name.lowercased().contains(q)) {
            let effTarget = role.effectiveTarget.harness.isEmpty ? role.target : role.effectiveTarget
            let harnessLabel = HarnessRegistry.shortLabel(effTarget.harness)
            let summary = effTarget.model.isEmpty ? harnessLabel : "\(harnessLabel) · \(effTarget.model)"
            out.append(ComposerAutocompleteCandidate(
                id: "role:\(role.name)",
                kind: "role",
                label: "@\(role.name)",
                detail: summary,
                insertText: "@\(role.name) ",
                badge: skeinTr(locale, SkeinStr.composer_autocomplete_badge_role)
            ))
            if out.count >= 8 { break }
        }

        // Directories derived from files
        var dirSet: Set<String> = []
        let sourceFiles = allWorktreeFiles.isEmpty ? (store.snapshot.worktreeFiles[worktreeId] ?? []) : allWorktreeFiles
        for file in sourceFiles {
            let ns = file as NSString
            let dir = ns.deletingLastPathComponent
            if !dir.isEmpty && dir != "." { dirSet.insert(dir) }
        }
        let matchingDirs = dirSet.sorted().filter { q.isEmpty || $0.lowercased().contains(q) }.prefix(3)
        for dir in matchingDirs {
            out.append(ComposerAutocompleteCandidate(
                id: "dir:\(dir)",
                kind: "dir",
                label: "\(dir)/",
                detail: "",
                insertText: formatMentionInsertToken(dir, isDir: true),
                badge: ""
            ))
        }

        // Ranked files
        let fileList = rankedFiles.isEmpty
            ? sourceFiles.filter { q.isEmpty || $0.lowercased().contains(q) }.prefix(10).map { RankedFileCandidateDto(path: $0, modified: modifiedFiles.contains($0), score: 0) }
            : Array(rankedFiles.prefix(10))
        for rf in fileList {
            out.append(ComposerAutocompleteCandidate(
                id: "file:\(rf.path)",
                kind: "file",
                label: (rf.path as NSString).lastPathComponent,
                detail: rf.path,
                insertText: formatMentionInsertToken(rf.path, isDir: false),
                badge: rf.modified ? "M" : ""
            ))
        }

        return Array(out.prefix(16))
    }

    private var contextFillColor: Color {
        switch (contextUsage?.level ?? "normal").lowercased() {
        case "critical": return palette.badgeDeletion
        case "warning": return palette.badgeWarning
        default: return palette.badgeSuccess
        }
    }

    private var shortModelLabel: String {
        let base = model.isEmpty ? HarnessRegistry.shortLabel(harness) : (model.split(separator: "/").last.map(String.init) ?? model)
        if !effort.isEmpty {
            return "\(base) · \(localizedEffortLabel(effort, locale: locale))"
        }
        return base
    }

    private var placeholderText: String {
        if isRunning {
            if canSteer { return skeinTr(locale, SkeinStr.timeline_composer_steer_placeholder) }
            return skeinTr(locale, SkeinStr.composer_placeholder_queue)
        }
        return skeinTr(locale, SkeinStr.timeline_composer_placeholder)
    }

    public var body: some View {
        VStack(spacing: SkeinWidgetTokens.spaceTight) {
            // Archived banner
            if isArchived {
                HStack(spacing: SkeinWidgetTokens.space2) {
                    Image(systemName: "archivebox")
                        .font(.system(size: 14))
                        .foregroundStyle(palette.badgeWarning)
                    Text(skeinTr(locale, SkeinStr.archived_sessions_banner_body))
                        .font(.skein(size: 12.5))
                        .foregroundStyle(palette.text)
                        .lineLimit(2)
                    Spacer()
                    Button(action: onReactivate) {
                        Text(skeinTr(locale, SkeinStr.thread_action_reactivate))
                            .font(.skein(size: 12.5, weight: .semibold))
                            .foregroundStyle(palette.primaryButtonColors.foreground)
                            .padding(.horizontal, SkeinWidgetTokens.space3)
                            .frame(minHeight: 38)
                            .background(palette.primaryButtonColors.background)
                            .clipShape(Capsule())
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
                .padding(SkeinWidgetTokens.space3)
                .background(palette.surface)
                .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL))
                .overlay(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL).strokeBorder(palette.badgeWarning.opacity(0.4), lineWidth: 1))
                .padding(.horizontal, SkeinWidgetTokens.space2)
            } else {
                // Autocomplete tray floating above composer
                if let trigger = activeTrigger, !autocompleteCandidates.isEmpty {
                    autocompleteTray(trigger: trigger)
                        .padding(.horizontal, SkeinWidgetTokens.space2)
                }

                // Main Composer Card
                VStack(alignment: .leading, spacing: 0) {
                    // Top-edge context window progress bar
                    if let usage = contextUsage, usage.isValid {
                        GeometryReader { geo in
                            let inset: CGFloat = 14
                            let trackW = max(0, geo.size.width - inset * 2)
                            let ratio = min(max(usage.ratio, 0), 1)
                            ZStack(alignment: .leading) {
                                Capsule()
                                    .fill(palette.borderSubtle.opacity(0.55))
                                    .frame(width: trackW, height: 2.5)
                                if usage.usedTokens > 0 {
                                    Capsule()
                                        .fill(contextFillColor)
                                        .frame(width: max(4, trackW * ratio), height: 2.5)
                                }
                            }
                            .padding(.horizontal, inset)
                        }
                        .frame(height: 3)
                    }

                    // ComposerContextBar (Access Mode + Worktree/Branch + Context %)
                    HStack(spacing: SkeinWidgetTokens.spaceTight) {
                        Button {
                            showAccessSheet = true
                        } label: {
                            HStack(spacing: 4) {
                                Image(systemName: accessMode == ProtocolConstants.accessPlan ? "map" : "shield.lefthalf.filled")
                                    .font(.system(size: 11))
                                Text(localizedAccessModeLabel(accessMode, locale: locale))
                                    .font(.skein(size: 11.5, weight: .medium))
                                    .lineLimit(1)
                                Image(systemName: "chevron.down")
                                    .font(.system(size: 8.5, weight: .bold))
                            }
                            .foregroundStyle(accessMode == ProtocolConstants.accessPlan ? palette.accent : palette.textMuted)
                            .padding(.horizontal, 8)
                            .frame(minHeight: 32)
                            .background(palette.surfaceInset.opacity(0.8))
                            .clipShape(Capsule())
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)

                        Button {
                            showWhereSheet = true
                        } label: {
                            HStack(spacing: 4) {
                                Image(systemName: "arrow.triangle.branch")
                                    .font(.system(size: 10.5))
                                Text(branchLabel.isEmpty ? "main" : branchLabel)
                                    .font(.skeinMono(size: 11, weight: .medium))
                                    .lineLimit(1)
                                Image(systemName: "chevron.down")
                                    .font(.system(size: 8.5, weight: .bold))
                            }
                            .foregroundStyle(palette.textMuted)
                            .padding(.horizontal, 8)
                            .frame(minHeight: 32)
                            .background(palette.surfaceInset.opacity(0.8))
                            .clipShape(Capsule())
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .disabled(projectId.isEmpty)

                        Spacer(minLength: 4)

                        if let usage = contextUsage, usage.isValid {
                            Button {
                                showContextSheet = true
                            } label: {
                                HStack(spacing: 4) {
                                    Circle()
                                        .fill(contextFillColor)
                                        .frame(width: 5.5, height: 5.5)
                                    let pct = Int((usage.percent > 0 ? usage.percent : usage.ratio * 100).rounded())
                                    let approxPrefix = (usage.isEstimated && usage.usedTokens > 0) ? "~" : ""
                                    Text("\(approxPrefix)\(pct)%")
                                        .font(.skeinMono(size: 11, weight: .medium))
                                        .monospacedDigit()
                                }
                                .foregroundStyle(usage.level == "normal" ? palette.textMuted : contextFillColor)
                                .padding(.horizontal, 7)
                                .frame(minHeight: 32)
                                .background(usage.level == "normal" ? Color.clear : contextFillColor.opacity(0.12))
                                .clipShape(Capsule())
                                .frame(minWidth: 44, minHeight: 44)
                                .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                        }
                    }
                    .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
                    .padding(.top, SkeinWidgetTokens.spaceTight)

                    // Staged attachment chips
                    if !attachments.isEmpty || uploadingAttachment {
                        ScrollView(.horizontal, showsIndicators: false) {
                            HStack(spacing: SkeinWidgetTokens.spaceTight) {
                                ForEach(Array(attachments.enumerated()), id: \.offset) { idx, att in
                                    let isImg = isImageContextAttachment(att)
                                    let isSession = att.kind.lowercased() == ProtocolConstants.attachmentSession
                                    let isRole = att.kind.lowercased() == ProtocolConstants.contextAttachmentRole
                                    let imageOrdinal = isImg
                                        ? attachments[...idx].filter { isImageContextAttachment($0) }.count
                                        : 0
                                    let chipIcon = isImg ? "photo" : (isSession ? "bubble.left.and.bubble.right" : (isRole ? "person.badge.key" : "doc"))
                                    let chipLabel: String = {
                                        if isImg { return "[Image #\(imageOrdinal)]" }
                                        if isSession { return att.content.isEmpty ? att.path : att.content }
                                        if isRole { return "@\(att.path)" }
                                        return (att.path as NSString).lastPathComponent
                                    }()
                                    HStack(spacing: 4) {
                                        Image(systemName: chipIcon)
                                            .font(.system(size: 11))
                                            .foregroundStyle(isRole ? palette.statusSteer : palette.accent)
                                        Text(chipLabel)
                                            .font(.skeinMono(size: 11, weight: .medium))
                                            .foregroundStyle(palette.text)
                                            .lineLimit(1)
                                        Button {
                                            removeAttachment(at: idx, isImage: isImg, imageOrdinal: imageOrdinal)
                                        } label: {
                                            Image(systemName: "xmark.circle.fill")
                                                .font(.system(size: 13))
                                                .foregroundStyle(palette.textMuted)
                                                .frame(minWidth: 44, minHeight: 44)
                                                .contentShape(Rectangle())
                                        }
                                        .buttonStyle(.plain)
                                        .accessibilityLabel(skeinTr(locale, SkeinStr.common_remove))
                                    }
                                    .padding(.leading, 10)
                                    .padding(.trailing, 2)
                                    .background(palette.surfaceInset)
                                    .clipShape(Capsule())
                                    .overlay(Capsule().strokeBorder(palette.borderSubtle, lineWidth: 0.75))
                                }
                                if uploadingAttachment {
                                    HStack(spacing: 4) {
                                        ProgressView().scaleEffect(0.65).tint(palette.accent)
                                        Text(skeinTr(locale, SkeinStr.common_loading))
                                            .font(.skein(size: 11))
                                            .foregroundStyle(palette.textMuted)
                                    }
                                    .padding(.horizontal, 8)
                                }
                            }
                            .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
                            .padding(.top, 6)
                        }
                    }

                    // Multi-line Text Input
                    TextField(placeholderText, text: $text, axis: .vertical)
                        .font(.skein(size: 15))
                        .foregroundStyle(palette.text)
                        .lineLimit(1...6)
                        .focused($isTextFocused)
                        .padding(.horizontal, SkeinWidgetTokens.space3)
                        .padding(.vertical, SkeinWidgetTokens.spaceSnug)
                        .onChange(of: text) { newValue in
                            refreshAutocompleteIfNeeded(for: newValue)
                            persistCurrentDraft(text: newValue, attachments: attachments)
                        }

                    // Bottom toolbar: Attach + Model/Harness chip + 4 Dynamic Send Verbs
                    HStack(spacing: SkeinWidgetTokens.spaceTight) {
                        Button {
                            showAttachSheet = true
                        } label: {
                            Image(systemName: "plus")
                                .font(.system(size: 16, weight: .semibold))
                                .foregroundStyle(palette.text)
                                .frame(width: 38, height: 38)
                                .background(palette.surfaceInset)
                                .clipShape(Circle())
                                .frame(minWidth: 44, minHeight: 44)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(skeinTr(locale, SkeinStr.composer_attach_sheet_title))

                        Button {
                            showModelSheet = true
                        } label: {
                            HStack(spacing: 5) {
                                BrandLogoView(brandId: resolveHarnessBrandId(harness), size: 14)
                                Text(shortModelLabel)
                                    .font(.skein(size: 12, weight: .medium))
                                    .foregroundStyle(palette.text)
                                    .lineLimit(1)
                            }
                            .padding(.horizontal, 9)
                            .frame(minHeight: 34)
                            .background(palette.surfaceInset.opacity(0.85))
                            .clipShape(Capsule())
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)

                        Spacer(minLength: 4)

                        sendVerbButtons
                    }
                    .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
                    .padding(.bottom, SkeinWidgetTokens.space2)
                }
                .background(palette.composerBg)
                .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusComposer))
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusComposer)
                        .strokeBorder(palette.borderControl, lineWidth: isTextFocused ? 1.5 : 1)
                )
                .padding(.horizontal, SkeinWidgetTokens.space2)
            }
        }
        .padding(.bottom, SkeinWidgetTokens.space1)
        .sheet(isPresented: $showAttachSheet) {
            ComposerAttachSheet(
                isDraftMode: isDraftMode,
                onUploadImage: { showPhotoPicker = true },
                onUploadFile: { showFileImporter = true },
                onPasteClipboard: handlePasteClipboard,
                onInsertAtMention: {
                    if !text.isEmpty && !text.hasSuffix(" ") { text.append(" ") }
                    text.append("@")
                    isTextFocused = true
                },
                onInsertSlashCommand: {
                    if !text.hasPrefix("/") {
                        text = "/" + text
                    }
                    isTextFocused = true
                }
            )
        }
        .sheet(isPresented: $showAccessSheet) {
            AccessModeSheet(currentMode: accessMode, onSelect: onUpdateAccessMode)
        }
        .sheet(isPresented: $showWhereSheet) {
            WorktreeWhereSheet(
                hostId: hostId,
                projectId: projectId,
                currentWorktreeId: worktreeId,
                sessionId: session?.id,
                onSelectWorktree: onUpdateWorktree
            )
        }
        .sheet(isPresented: $showModelSheet) {
            ModelHarnessPickerSheet(
                hostId: hostId,
                currentHarness: harness,
                currentModel: model,
                currentEffort: effort,
                onSelect: onUpdateModelHarness
            )
        }
        .sheet(isPresented: $showContextSheet) {
            if let usage = contextUsage {
                ComposerContextWindowSheet(usage: usage)
            }
        }
        .photosPicker(isPresented: $showPhotoPicker, selection: $selectedPhotoItems, maxSelectionCount: 6, matching: .images)
        .onChange(of: selectedPhotoItems) { items in
            guard !items.isEmpty else { return }
            selectedPhotoItems = []
            Task { await handlePickedPhotos(items) }
        }
        .fileImporter(isPresented: $showFileImporter, allowedContentTypes: [.item], allowsMultipleSelection: true) { result in
            switch result {
            case .success(let urls):
                Task { await handleImportedFiles(urls) }
            case .failure:
                break
            }
        }
        .onChange(of: externalModelPickerTrigger?.wrappedValue ?? false) { triggered in
            if triggered {
                showModelSheet = true
                externalModelPickerTrigger?.wrappedValue = false
            }
        }
        .task(id: "\(hostId)|\(worktreeId)|\(session?.id ?? "")") {
            await preloadAutocompleteData()
        }
    }

    @ViewBuilder
    private var sendVerbButtons: some View {
        if isRunning {
            HStack(spacing: 4) {
                if hasContent {
                    // Secondary Queue / Interrupt verbs
                    if canSteer {
                        Button {
                            onSendVerb(ProtocolConstants.deliveryQueue)
                        } label: {
                            Image(systemName: "text.badge.plus")
                                .font(.system(size: 13, weight: .semibold))
                                .foregroundStyle(palette.text)
                                .frame(width: 36, height: 36)
                                .background(palette.surfaceInset)
                                .clipShape(Circle())
                                .frame(minWidth: 44, minHeight: 44)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(skeinTr(locale, SkeinStr.composer_action_queue))
                    }

                    if supportsCancel {
                        Button {
                            onSendVerb(ProtocolConstants.deliveryInterrupt)
                        } label: {
                            Image(systemName: "bolt.fill")
                                .font(.system(size: 12.5, weight: .semibold))
                                .foregroundStyle(palette.badgeWarning)
                                .frame(width: 36, height: 36)
                                .background(palette.badgeWarning.opacity(0.14))
                                .clipShape(Circle())
                                .frame(minWidth: 44, minHeight: 44)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(skeinTr(locale, SkeinStr.composer_action_interrupt_send))
                    }

                    // Primary Steer (when supported) or Queue
                    Button {
                        onSendVerb(canSteer ? ProtocolConstants.deliverySteer : ProtocolConstants.deliveryQueue)
                    } label: {
                        Image(systemName: canSteer ? "arrow.turn.up.right" : "text.append")
                            .font(.system(size: 14, weight: .bold))
                            .foregroundStyle(palette.primaryButtonColors.foreground)
                            .frame(width: 38, height: 38)
                            .background(canSteer ? palette.statusSteer : palette.primaryButtonColors.background)
                            .clipShape(Circle())
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(skeinTr(locale, canSteer ? SkeinStr.timeline_action_steer : SkeinStr.composer_action_queue))
                } else if supportsCancel {
                    Button(action: onStop) {
                        Image(systemName: "stop.fill")
                            .font(.system(size: 13, weight: .bold))
                            .foregroundStyle(palette.badgeDeletion)
                            .frame(width: 38, height: 38)
                            .background(palette.badgeDeletion.opacity(0.14))
                            .clipShape(Circle())
                            .overlay(Circle().strokeBorder(palette.badgeDeletion.opacity(0.4), lineWidth: 1))
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(skeinTr(locale, SkeinStr.timeline_action_stop))
                }
            }
        } else {
            Button {
                guard hasContent else { return }
                onSendVerb(ProtocolConstants.deliveryAuto)
            } label: {
                Image(systemName: "arrow.up")
                    .font(.system(size: 15, weight: .bold))
                    .foregroundStyle(hasContent ? palette.primaryButtonColors.foreground : palette.textMuted)
                    .frame(width: 38, height: 38)
                    .background(hasContent ? palette.primaryButtonColors.background : palette.surfaceInset)
                    .clipShape(Circle())
                    .frame(minWidth: 44, minHeight: 44)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(!hasContent)
            .accessibilityLabel(skeinTr(locale, SkeinStr.timeline_action_send))
        }
    }

    private func autocompleteTray(trigger: ComposerAutocompleteTrigger) -> some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 2) {
                ForEach(autocompleteCandidates) { cand in
                    Button {
                        applyCandidate(cand, trigger: trigger)
                    } label: {
                        HStack(spacing: SkeinWidgetTokens.space2) {
                            Image(systemName: iconForCandidate(cand.kind))
                                .font(.system(size: 13))
                                .foregroundStyle(cand.kind == "role" ? palette.statusSteer : palette.accent)
                                .frame(width: 22)
                            VStack(alignment: .leading, spacing: 1) {
                                Text(cand.label)
                                    .font(cand.kind == "command" || cand.kind == "file" || cand.kind == "dir" ? .skeinMono(size: 12.5, weight: .medium) : .skein(size: 12.5, weight: .medium))
                                    .foregroundStyle(palette.text)
                                    .lineLimit(1)
                                if !cand.detail.isEmpty {
                                    Text(cand.detail)
                                        .font(.skein(size: 11))
                                        .foregroundStyle(palette.textMuted)
                                        .lineLimit(1)
                                }
                            }
                            Spacer()
                            if !cand.badge.isEmpty {
                                Text(cand.badge)
                                    .font(.skeinMono(size: 10, weight: .semibold))
                                    .foregroundStyle(palette.accent)
                                    .padding(.horizontal, 5)
                                    .padding(.vertical, 1.5)
                                    .background(palette.accent.opacity(0.12))
                                    .clipShape(Capsule())
                            }
                        }
                        .padding(.horizontal, SkeinWidgetTokens.space3)
                        .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(.vertical, 4)
        }
        .frame(maxHeight: 200)
        .background(palette.popoverBg)
        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL))
        .overlay(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL)
                .strokeBorder(palette.borderSubtle, lineWidth: 1)
        )
    }

    private func iconForCandidate(_ kind: String) -> String {
        switch kind {
        case "command": return "terminal"
        case "session": return "bubble.left.and.bubble.right"
        case "role": return "person.badge.key"
        case "dir": return "folder"
        default: return "doc.text"
        }
    }

    private func persistCurrentDraft(text nextText: String, attachments nextAttachments: [ContextAttachment]) {
        if let sid = session?.id, !sid.isEmpty {
            store.saveComposerDraft(sessionId: sid, text: nextText, attachments: nextAttachments)
        } else {
            let key = store.activeNewDraftKey ?? "project:\(projectId)"
            var draft = store.composerDrafts.newSessionDrafts[key] ?? PersistedNewSessionDraft()
            if draft.hostId.isEmpty { draft.hostId = hostId }
            if draft.projectId.isEmpty { draft.projectId = projectId }
            if draft.worktreeId.isEmpty { draft.worktreeId = worktreeId }
            if draft.branch.isEmpty { draft.branch = branchLabel }
            if draft.harness.isEmpty { draft.harness = harness }
            if draft.model.isEmpty { draft.model = model }
            if draft.reasoningEffort.isEmpty { draft.reasoningEffort = effort }
            if draft.accessMode.isEmpty { draft.accessMode = accessMode }
            draft.prompt = nextText
            draft.attachments = nextAttachments
            draft.updatedAtMs = Int64(Date().timeIntervalSince1970 * 1000)
            store.saveNewSessionDraft(key: key, draft: draft)
        }
    }

    private func applyCandidate(_ cand: ComposerAutocompleteCandidate, trigger: ComposerAutocompleteTrigger) {
        var nextAttachments = attachments
        if cand.kind == "file" || cand.kind == "dir" {
            let path = cand.kind == "dir" ? cand.label : cand.detail
            if !nextAttachments.contains(where: { $0.kind.lowercased() == ProtocolConstants.attachmentFile && $0.path == path }) {
                nextAttachments.append(ContextAttachment(kind: ProtocolConstants.attachmentFile, path: path))
            }
        } else if cand.kind == "session" {
            let sid = cand.id.hasPrefix("sess:") ? String(cand.id.dropFirst("sess:".count)) : cand.id
            if !sid.isEmpty,
               !nextAttachments.contains(where: { $0.kind.lowercased() == ProtocolConstants.attachmentSession && $0.path == sid }) {
                nextAttachments.append(ContextAttachment(
                    kind: ProtocolConstants.attachmentSession,
                    path: sid,
                    content: cand.label
                ))
            }
        } else if cand.kind == "role" {
            let rawSlug = cand.id.hasPrefix("role:") ? String(cand.id.dropFirst("role:".count)) : cand.id
            let slug = ModelRoleRules.canonicalRoleName(rawSlug)
            if !slug.isEmpty,
               !nextAttachments.contains(where: {
                   $0.kind.lowercased() == ProtocolConstants.contextAttachmentRole &&
                   ModelRoleRules.canonicalRoleName($0.path) == slug
               }) {
                nextAttachments.append(ContextAttachment(
                    kind: ProtocolConstants.contextAttachmentRole,
                    path: slug,
                    content: cand.detail
                ))
            }
        }
        var nextText = text
        nextText.replaceSubrange(trigger.tokenRange, with: cand.insertText)
        attachments = nextAttachments
        text = nextText
        persistCurrentDraft(text: nextText, attachments: nextAttachments)
    }

    private func removeAttachment(at index: Int, isImage: Bool, imageOrdinal: Int) {
        guard index >= 0 && index < attachments.count else { return }
        var nextAttachments = attachments
        nextAttachments.remove(at: index)
        var nextText = text
        if isImage && imageOrdinal > 0 {
            nextText = removeImageTagAndRenumber(in: nextText, removedOrdinal: imageOrdinal)
        }
        attachments = nextAttachments
        text = nextText
        persistCurrentDraft(text: nextText, attachments: nextAttachments)
    }

    private func refreshAutocompleteIfNeeded(for currentText: String) {
        guard let trigger = detectComposerAutocompleteTrigger(in: currentText),
              trigger.kind == .mention else { return }
        let source = allWorktreeFiles.isEmpty ? (store.snapshot.worktreeFiles[worktreeId] ?? []) : allWorktreeFiles
        guard !source.isEmpty else { return }
        let q = trigger.query
        Task {
            if let ranked = try? await store.client.rankWorktreeFiles(files: source, modified: modifiedFiles, query: q, limit: 15) {
                rankedFiles = ranked
            }
        }
    }

    private func preloadAutocompleteData() async {
        guard !hostId.isEmpty else { return }
        if let sid = session?.id, !sid.isEmpty {
            if let cmds = try? await store.client.listSessionCommands(hostId: hostId, sessionId: sid) {
                sessionCommands = cmds
            }
        }
        if let roles = try? await store.client.listRoles(hostId: hostId) {
            modelRoles = roles
        }
        if !worktreeId.isEmpty {
            if let files = try? await store.client.listWorktreeFiles(hostId: hostId, worktreeId: worktreeId, limit: 300) {
                allWorktreeFiles = files
            }
        }
    }

    private struct TranscodedImagePayload: Sendable {
        let data: Data
        let mimeType: String
        let ext: String
    }

    private enum ImportedFileReadResult: Sendable {
        case loaded(fileName: String, mimeType: String, data: Data, isImage: Bool)
        case tooLarge
        case failed
    }

    private nonisolated static func cgImageHasAlpha(_ cgImage: CGImage) -> Bool {
        switch cgImage.alphaInfo {
        case .none, .noneSkipLast, .noneSkipFirst:
            return false
        default:
            return true
        }
    }

    private nonisolated static func transcodeImageData(
        _ rawData: Data,
        maxDimension: CGFloat = imageMaxDimensionPx
    ) -> TranscodedImagePayload? {
        guard !rawData.isEmpty else { return nil }
        var decodedCG: CGImage?
        if let source = CGImageSourceCreateWithData(rawData as CFData, [kCGImageSourceShouldCache: false] as CFDictionary) {
            var targetMax = Int(maxDimension.rounded())
            if let props = CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [CFString: Any],
               let pw = props[kCGImagePropertyPixelWidth] as? CGFloat,
               let ph = props[kCGImagePropertyPixelHeight] as? CGFloat,
               pw > 0, ph > 0 {
                let longest = max(pw, ph)
                targetMax = max(1, Int(min(longest, maxDimension).rounded()))
            }
            let opts: [CFString: Any] = [
                kCGImageSourceCreateThumbnailFromImageAlways: true,
                kCGImageSourceShouldCacheImmediately: true,
                kCGImageSourceCreateThumbnailWithTransform: true,
                kCGImageSourceThumbnailMaxPixelSize: targetMax
            ]
            decodedCG = CGImageSourceCreateThumbnailAtIndex(source, 0, opts as CFDictionary)
        }

        let finalImage: UIImage
        let hasAlpha: Bool
        if let cg = decodedCG {
            finalImage = UIImage(cgImage: cg)
            hasAlpha = cgImageHasAlpha(cg)
        } else if let img = UIImage(data: rawData) {
            let pixelW = img.size.width * img.scale
            let pixelH = img.size.height * img.scale
            let longest = max(pixelW, pixelH)
            if longest > maxDimension, longest > 0 {
                let ratio = maxDimension / longest
                let targetSize = CGSize(width: max(1, (pixelW * ratio).rounded()), height: max(1, (pixelH * ratio).rounded()))
                let format = UIGraphicsImageRendererFormat()
                format.scale = 1.0
                let renderer = UIGraphicsImageRenderer(size: targetSize, format: format)
                let scaled = renderer.image { _ in
                    img.draw(in: CGRect(origin: .zero, size: targetSize))
                }
                finalImage = scaled
                hasAlpha = scaled.cgImage.map(cgImageHasAlpha) ?? false
            } else {
                finalImage = img
                hasAlpha = img.cgImage.map(cgImageHasAlpha) ?? false
            }
        } else {
            return nil
        }

        if hasAlpha, let pngData = finalImage.pngData(), !pngData.isEmpty {
            return TranscodedImagePayload(data: pngData, mimeType: "image/png", ext: "png")
        }
        if let jpegData = finalImage.jpegData(compressionQuality: 0.85), !jpegData.isEmpty {
            return TranscodedImagePayload(data: jpegData, mimeType: "image/jpeg", ext: "jpg")
        }
        return nil
    }

    private nonisolated static func canonicalImageFileName(_ originalName: String, ext: String) -> String {
        let safe = sanitizeAttachmentFileName(originalName, fallback: "image")
        let ns = safe as NSString
        let currentExt = ns.pathExtension.lowercased()
        if currentExt == ext || (ext == "jpg" && currentExt == "jpeg") {
            return safe
        }
        let stem = currentExt.isEmpty ? safe : ns.deletingPathExtension
        let cleanStem = stem.trimmingCharacters(in: CharacterSet(charactersIn: "."))
        return "\(cleanStem.isEmpty ? "image" : cleanStem).\(ext)"
    }

    private nonisolated static func sanitizeAttachmentFileName(_ raw: String, fallback: String) -> String {
        let normalized = raw.trimmingCharacters(in: .whitespacesAndNewlines)
            .replacingOccurrences(of: "\\", with: "/")
        let leaf = (normalized as NSString).lastPathComponent
            .trimmingCharacters(in: .whitespacesAndNewlines)
        return leaf.isEmpty ? fallback : leaf
    }

    private nonisolated static func readImportedFileInBackground(url: URL) -> ImportedFileReadResult {
        let accessing = url.startAccessingSecurityScopedResource()
        defer { if accessing { url.stopAccessingSecurityScopedResource() } }

        let name = url.lastPathComponent
        let ext = url.pathExtension.lowercased()
        let mime = UTType(filenameExtension: ext)?.preferredMIMEType ?? "application/octet-stream"
        let isImg = imageInputExtensions.contains(ext) || mime.lowercased().hasPrefix("image/")

        do {
            let handle = try FileHandle(forReadingFrom: url)
            defer { try? handle.close() }
            guard let data = try handle.read(upToCount: maxAttachmentBytes + 1), !data.isEmpty else {
                return .failed
            }
            if data.count > maxAttachmentBytes {
                return .tooLarge
            }
            if isImg {
                guard let transcoded = transcodeImageData(data, maxDimension: imageMaxDimensionPx) else {
                    return .failed
                }
                if transcoded.data.count > maxAttachmentBytes {
                    return .tooLarge
                }
                let finalName = canonicalImageFileName(name, ext: transcoded.ext)
                return .loaded(fileName: finalName, mimeType: transcoded.mimeType, data: transcoded.data, isImage: true)
            }
            return .loaded(fileName: name, mimeType: mime, data: data, isImage: false)
        } catch {
            return .failed
        }
    }

    private func handlePasteClipboard() {
        if let img = UIPasteboard.general.image, let rawPng = img.pngData() {
            let stamp = Int(Date().timeIntervalSince1970)
            Task {
                uploadingAttachment = true
                let transcoded = await Task.detached(priority: .userInitiated) {
                    Self.transcodeImageData(rawPng, maxDimension: Self.imageMaxDimensionPx)
                }.value
                uploadingAttachment = false
                if let transcoded {
                    await stageUploadedBytes(
                        fileName: "clipboard-\(stamp).\(transcoded.ext)",
                        mimeType: transcoded.mimeType,
                        data: transcoded.data,
                        isImage: true
                    )
                } else {
                    store.showToast(title: .key(SkeinStr.composer_attachment_read_failed), tone: .warning)
                }
            }
        } else if let str = UIPasteboard.general.string, !str.isEmpty {
            let nextText = text.isEmpty ? str : "\(text)\n\(str)"
            text = nextText
            persistCurrentDraft(text: nextText, attachments: attachments)
        } else {
            store.showToast(title: .key(SkeinStr.composer_clipboard_no_image), tone: .info)
        }
    }

    private func handlePickedPhotos(_ items: [PhotosPickerItem]) async {
        for (idx, item) in items.enumerated() {
            guard let rawData = try? await item.loadTransferable(type: Data.self), !rawData.isEmpty else {
                store.showToast(title: .key(SkeinStr.composer_attachment_read_failed), tone: .warning)
                continue
            }
            uploadingAttachment = true
            let transcoded = await Task.detached(priority: .userInitiated) {
                Self.transcodeImageData(rawData, maxDimension: Self.imageMaxDimensionPx)
            }.value
            uploadingAttachment = false
            guard let transcoded else {
                store.showToast(title: .key(SkeinStr.composer_attachment_read_failed), tone: .warning)
                continue
            }
            await stageUploadedBytes(
                fileName: "image-\(Int(Date().timeIntervalSince1970))-\(idx + 1).\(transcoded.ext)",
                mimeType: transcoded.mimeType,
                data: transcoded.data,
                isImage: true
            )
        }
    }

    private func handleImportedFiles(_ urls: [URL]) async {
        for url in urls {
            uploadingAttachment = true
            let readResult = await Task.detached(priority: .userInitiated) {
                Self.readImportedFileInBackground(url: url)
            }.value
            uploadingAttachment = false

            switch readResult {
            case .loaded(let fileName, let mimeType, let data, let isImage):
                await stageUploadedBytes(fileName: fileName, mimeType: mimeType, data: data, isImage: isImage)
            case .tooLarge:
                store.showToast(
                    title: .key(SkeinStr.composer_attachment_too_large, [String(Self.maxAttachmentBytes / (1024 * 1024))]),
                    tone: .warning
                )
            case .failed:
                store.showToast(title: .key(SkeinStr.composer_attachment_read_failed), tone: .warning)
            }
        }
    }

    private func stageUploadedBytes(fileName: String, mimeType: String, data: Data, isImage: Bool) async {
        guard !data.isEmpty else {
            store.showToast(title: .key(SkeinStr.composer_attachment_read_failed), tone: .warning)
            return
        }
        guard data.count <= Self.maxAttachmentBytes else {
            store.showToast(
                title: .key(SkeinStr.composer_attachment_too_large, [String(Self.maxAttachmentBytes / (1024 * 1024))]),
                tone: .warning
            )
            return
        }
        uploadingAttachment = true
        defer { uploadingAttachment = false }

        let safeFileName = Self.sanitizeAttachmentFileName(fileName, fallback: isImage ? "image.jpg" : "attachment")
        let normalizedMime = mimeType
            .split(separator: ";", maxSplits: 1)
            .first
            .map { String($0).trimmingCharacters(in: .whitespacesAndNewlines).lowercased() } ?? ""
        let ext = (safeFileName as NSString).pathExtension.lowercased()
        let isTextLike = !isImage && (
            normalizedMime.hasPrefix("text/") ||
            Self.textMimeTypes.contains(normalizedMime) ||
            Self.textFileExtensions.contains(ext)
        )

        let inlineContent: String
        if isTextLike && data.count <= Self.attachmentTextInlineLimitBytes {
            inlineContent = String(decoding: data, as: UTF8.self)
        } else {
            let resolvedMime = normalizedMime.isEmpty ? (isImage ? "image/jpeg" : "application/octet-stream") : normalizedMime
            let b64 = await Task.detached(priority: .userInitiated) {
                data.base64EncodedString()
            }.value
            inlineContent = "data:\(resolvedMime);base64,\(b64)"
        }

        let att = ContextAttachment(
            kind: ProtocolConstants.attachmentFile,
            path: safeFileName,
            content: inlineContent
        )

        var nextAttachments = attachments
        nextAttachments.append(att)
        var nextText = text
        if isImage {
            let ordinal = nextAttachments.filter { isImageContextAttachment($0) }.count
            let tag = "[Image #\(ordinal)]"
            if !nextText.isEmpty && !nextText.hasSuffix(" ") && !nextText.hasSuffix("\n") {
                nextText.append(" ")
            }
            nextText.append("\(tag) ")
        }

        attachments = nextAttachments
        text = nextText
        persistCurrentDraft(text: nextText, attachments: nextAttachments)
    }
}
