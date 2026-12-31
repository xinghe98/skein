import Foundation
import ImageIO
import SwiftUI
import UIKit

// MARK: - ImageIO Downsampling & Workspace Image Path Normalization

public func skeinDownsampledImage(data: Data, maxPixelSize: CGFloat) -> UIImage? {
    guard !data.isEmpty, maxPixelSize > 0 else { return nil }
    let sourceOptions: [CFString: Any] = [
        kCGImageSourceShouldCache: false
    ]
    guard let source = CGImageSourceCreateWithData(data as CFData, sourceOptions as CFDictionary) else {
        return UIImage(data: data)
    }
    let clampedMax = max(1, Int(maxPixelSize.rounded()))
    let thumbOptions: [CFString: Any] = [
        kCGImageSourceCreateThumbnailFromImageAlways: true,
        kCGImageSourceShouldCacheImmediately: true,
        kCGImageSourceCreateThumbnailWithTransform: true,
        kCGImageSourceThumbnailMaxPixelSize: clampedMax
    ]
    if let cgImage = CGImageSourceCreateThumbnailAtIndex(source, 0, thumbOptions as CFDictionary) {
        return UIImage(cgImage: cgImage)
    }
    return UIImage(data: data)
}

private let disallowedMarkdownImageSchemes: Set<String> = [
    "http", "https", "mailto", "skein", "javascript", "data",
    "vbscript", "tel", "about", "blob", "ftp", "ftps", "ssh", "ws", "wss"
]

private let allowedMarkdownImageExtensions: Set<String> = [
    "png", "jpg", "jpeg", "webp", "gif", "bmp", "svg", "heic", "heif", "tiff", "tif"
]

private func hasDisallowedImageScheme(_ raw: String) -> Bool {
    guard let colonIdx = raw.firstIndex(of: ":") else { return false }
    let scheme = String(raw[..<colonIdx])
    guard scheme.count >= 2, let first = scheme.unicodeScalars.first,
          (first >= "a" && first <= "z") || (first >= "A" && first <= "Z") else {
        return false
    }
    let validSchemeChars = scheme.unicodeScalars.allSatisfy { s in
        (s >= "a" && s <= "z") || (s >= "A" && s <= "Z") || (s >= "0" && s <= "9") || s == "+" || s == "-" || s == "."
    }
    guard validSchemeChars else { return false }
    let lower = scheme.lowercased()
    if lower == "file" { return false }
    if disallowedMarkdownImageSchemes.contains(lower) { return true }
    return raw[colonIdx...].hasPrefix("://")
}

private func stripImageQueryAndFragment(_ raw: String, isFileUri: Bool) -> String {
    func hasImageExt(_ s: String) -> Bool {
        let lower = s.lowercased()
        return allowedMarkdownImageExtensions.contains { lower.hasSuffix(".\($0)") }
    }
    func containsExtSegment(_ s: String) -> Bool {
        guard !s.isEmpty else { return false }
        let cand = s.split(whereSeparator: { $0 == "?" || $0 == "#" }).first.map(String.init) ?? s
        return hasImageExt(cand)
    }
    for idx in raw.indices {
        let ch = raw[idx]
        if ch == "?" {
            if isFileUri { return String(raw[..<idx]) }
            let prefix = String(raw[..<idx])
            let suffix = String(raw[raw.index(after: idx)...])
            if hasImageExt(prefix) || !containsExtSegment(suffix) {
                return prefix
            }
        } else if ch == "#" {
            let prefix = String(raw[..<idx])
            let suffix = String(raw[raw.index(after: idx)...])
            if hasImageExt(prefix) { return prefix }
            if isFileUri && !containsExtSegment(suffix) { return prefix }
        }
    }
    return raw
}

private func unescapeCommonMarkDestination(_ raw: String) -> String {
    guard raw.contains("\\") else { return raw }
    var out = ""
    out.reserveCapacity(raw.count)
    var i = raw.startIndex
    while i < raw.endIndex {
        let ch = raw[i]
        let next = raw.index(after: i)
        if ch == "\\", next < raw.endIndex {
            let escaped = raw[next]
            if escaped == " " || escaped.isPunctuation || escaped.isSymbol {
                out.append(escaped)
                i = raw.index(after: next)
                continue
            }
        }
        out.append(ch)
        i = next
    }
    return out
}

private func hasParentTraversalSegment(_ path: String) -> Bool {
    path.replacingOccurrences(of: "\\", with: "/")
        .split(separator: "/")
        .contains("..")
}

private func cleanNormalizedSlashPath(_ raw: String) -> String {
    guard !raw.isEmpty else { return "" }
    let rooted = raw.hasPrefix("/")
    let parts = raw.split(separator: "/", omittingEmptySubsequences: false)
    var stack: [Substring] = []
    for seg in parts {
        if seg.isEmpty || seg == "." { continue }
        if seg == ".." {
            if let last = stack.last, last != ".." {
                stack.removeLast()
            } else if !rooted {
                stack.append("..")
            }
            continue
        }
        stack.append(seg)
    }
    if rooted {
        return "/" + stack.joined(separator: "/")
    }
    return stack.joined(separator: "/")
}

public func normalizeWorkspaceImagePath(_ raw: String) -> String? {
    var s = raw.trimmingCharacters(in: .whitespacesAndNewlines)
    guard !s.isEmpty, !s.contains("\r"), !s.contains("\n"), !s.contains("\0") else { return nil }
    if s.hasPrefix("<") && s.hasSuffix(">") && s.count >= 2 {
        s = String(s.dropFirst().dropLast()).trimmingCharacters(in: .whitespacesAndNewlines)
    }
    guard !s.isEmpty, !s.hasPrefix("#") else { return nil }
    if hasDisallowedImageScheme(s) { return nil }

    let lower = s.lowercased()
    let isFileUri = lower.hasPrefix("file://")
    if !isFileUri && lower.hasPrefix("file:") { return nil }

    s = stripImageQueryAndFragment(s, isFileUri: isFileUri)
    guard !s.isEmpty else { return nil }

    if isFileUri {
        var rest = String(s.dropFirst("file://".count))
        if rest.lowercased().hasPrefix("localhost/") {
            rest = String(rest.dropFirst("localhost".count))
        }
        rest = unescapeCommonMarkDestination(rest)
        s = rest.removingPercentEncoding ?? rest
    } else {
        s = unescapeCommonMarkDestination(s)
        if s.contains("%"), let decoded = s.removingPercentEncoding {
            s = decoded
        }
    }

    s = s.trimmingCharacters(in: .whitespacesAndNewlines).replacingOccurrences(of: "\\", with: "/")
    guard !s.isEmpty, s != "/" else { return nil }

    // Reject any raw `..` traversal segment BEFORE collapsing
    if hasParentTraversalSegment(s) { return nil }

    let cleaned = cleanNormalizedSlashPath(s)
    guard !cleaned.isEmpty, cleaned != ".", cleaned != "/", !hasParentTraversalSegment(cleaned) else {
        return nil
    }

    let lowerSegments = cleaned.lowercased().split(separator: "/")
    if lowerSegments.contains(".system_generated") || lowerSegments.contains(".git") {
        return nil
    }

    if cleaned.hasPrefix("./") {
        let stripped = String(cleaned.dropFirst(2))
        return stripped.isEmpty ? nil : stripped
    }
    return cleaned
}

// MARK: - Chunked Workspace Image Loader & Share Sheet

public actor WorkspaceImageLoader {
    public static let shared = WorkspaceImageLoader()
    private static let chunkSize = 65_536
    private static let maxFileBytes = 8 * 1024 * 1024

    private let cache: NSCache<NSString, UIImage> = {
        let c = NSCache<NSString, UIImage>()
        c.countLimit = 48
        c.totalCostLimit = 32 * 1024 * 1024
        return c
    }()

    private init() {}

    public func cachedImage(for key: String) -> UIImage? {
        cache.object(forKey: key as NSString)
    }

    public func store(_ image: UIImage, for key: String) {
        let cost = Int(image.size.width * image.size.height * image.scale * image.scale * 4)
        cache.setObject(image, forKey: key as NSString, cost: max(cost, 1))
    }

    public func clearCache() {
        cache.removeAllObjects()
    }

    public func loadImage(
        client: IosSkeinClient,
        hostId: String,
        projectId: String,
        worktreeId: String,
        path: String,
        maxPixelSize: CGFloat = 2048
    ) async -> UIImage? {
        guard let cleanPath = normalizeWorkspaceImagePath(path), !cleanPath.isEmpty else {
            return nil
        }
        let targetPixels = max(1, Int(maxPixelSize.rounded()))
        let key = "\(hostId)|\(projectId)|\(worktreeId)|\(cleanPath)|\(targetPixels)"
        if let cached = cache.object(forKey: key as NSString) {
            return cached
        }
        guard !hostId.isEmpty, !projectId.isEmpty else { return nil }
        var buffer = Data()
        var offset: Int64 = 0
        var reachedEOF = false
        while buffer.count < Self.maxFileBytes {
            do {
                let chunk = try await client.readWorkspaceFileChunk(
                    hostId: hostId,
                    projectId: projectId,
                    worktreeId: worktreeId,
                    filePath: cleanPath,
                    offset: offset,
                    maxBytes: Self.chunkSize
                )
                if chunk.sizeBytes > Int64(Self.maxFileBytes) {
                    NSLog("WorkspaceImageLoader: rejecting oversized image %@ (%lld bytes > %d)", cleanPath, chunk.sizeBytes, Self.maxFileBytes)
                    return nil
                }
                if !chunk.dataBase64.isEmpty {
                    guard let decoded = Data(base64Encoded: chunk.dataBase64, options: .ignoreUnknownCharacters) else {
                        NSLog("WorkspaceImageLoader: invalid base64 chunk for %@", cleanPath)
                        return nil
                    }
                    buffer.append(decoded)
                    if buffer.count > Self.maxFileBytes {
                        NSLog("WorkspaceImageLoader: image %@ exceeded %d byte cap", cleanPath, Self.maxFileBytes)
                        return nil
                    }
                }
                if chunk.eof {
                    reachedEOF = true
                    break
                }
                if chunk.bytesRead <= 0 {
                    break
                }
                offset += Int64(chunk.bytesRead)
            } catch {
                return nil
            }
        }
        guard reachedEOF, !buffer.isEmpty, buffer.count <= Self.maxFileBytes else {
            NSLog("WorkspaceImageLoader: incomplete image read for %@ (eof=%@, bytes=%d)", cleanPath, reachedEOF ? "true" : "false", buffer.count)
            return nil
        }
        guard let image = skeinDownsampledImage(data: buffer, maxPixelSize: CGFloat(targetPixels)) else {
            return nil
        }
        store(image, for: key)
        return image
    }

    public static func decodeInlineBase64Image(_ raw: String, maxPixelSize: CGFloat = 2048) -> UIImage? {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return nil }
        let b64: String
        if let commaIdx = trimmed.firstIndex(of: ","), trimmed.lowercased().hasPrefix("data:image/") {
            b64 = String(trimmed[trimmed.index(after: commaIdx)...])
        } else {
            b64 = trimmed
        }
        guard let data = Data(base64Encoded: b64, options: .ignoreUnknownCharacters), !data.isEmpty else {
            return nil
        }
        return skeinDownsampledImage(data: data, maxPixelSize: maxPixelSize)
    }
}

public struct SkeinActivityShareSheet: UIViewControllerRepresentable {
    public let activityItems: [Any]

    public init(activityItems: [Any]) {
        self.activityItems = activityItems
    }

    public func makeUIViewController(context: Context) -> UIActivityViewController {
        UIActivityViewController(activityItems: activityItems, applicationActivities: nil)
    }

    public func updateUIViewController(_ uiViewController: UIActivityViewController, context: Context) {}
}

public struct MarkdownImageZoomSheet: View {
    public let image: UIImage
    public let title: String

    @Environment(\.dismiss) private var dismiss
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @State private var scale: CGFloat = 1.0
    @State private var offset: CGSize = .zero

    public init(image: UIImage, title: String) {
        self.image = image
        self.title = title
    }

    public var body: some View {
        NavigationStack {
            ZStack {
                palette.background.ignoresSafeArea()
                Image(uiImage: image)
                    .resizable()
                    .scaledToFit()
                    .scaleEffect(scale)
                    .offset(offset)
                    .gesture(
                        MagnificationGesture()
                            .onChanged { value in
                                scale = min(max(value, 1.0), 5.0)
                            }
                            .onEnded { _ in
                                if scale <= 1.02 {
                                    scale = 1.0
                                    offset = .zero
                                }
                            }
                    )
                    .gesture(
                        DragGesture()
                            .onChanged { value in
                                if scale > 1.02 {
                                    offset = value.translation
                                }
                            }
                    )
                    .padding(SkeinWidgetTokens.space3)
            }
            .navigationTitle(title.isEmpty ? skeinTr(locale, SkeinStr.image_preview_title) : title)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    HStack(spacing: SkeinWidgetTokens.space1) {
                        Button {
                            scale = max(1.0, scale - 0.5)
                            if scale == 1.0 { offset = .zero }
                        } label: {
                            Image(systemName: "minus.magnifyingglass")
                                .frame(minWidth: 44, minHeight: 44)
                                .contentShape(Rectangle())
                        }
                        .accessibilityLabel(skeinTr(locale, SkeinStr.image_zoom_out))
                        Button {
                            scale = min(5.0, scale + 0.5)
                        } label: {
                            Image(systemName: "plus.magnifyingglass")
                                .frame(minWidth: 44, minHeight: 44)
                                .contentShape(Rectangle())
                        }
                        .accessibilityLabel(skeinTr(locale, SkeinStr.image_zoom_in))
                    }
                    .foregroundStyle(palette.text)
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Button {
                        dismiss()
                    } label: {
                        Text(skeinTr(locale, SkeinStr.common_close))
                            .foregroundStyle(palette.accent)
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }
        }
        .presentationDetents([.large])
    }
}

// MARK: - Markdown Block AST & Parser

public enum MarkdownAlertKind: String, Sendable {
    case note
    case tip
    case important
    case warning
    case caution
}

public enum MarkdownTableAlignment: Sendable {
    case leading
    case center
    case trailing
}

public indirect enum MarkdownBlock: Identifiable, Sendable {
    case heading(id: Int, level: Int, text: String)
    case paragraph(id: Int, text: String)
    case listItem(id: Int, marker: String, text: String, indentLevel: Int, checked: Bool?)
    case codeBlock(id: Int, language: String, code: String, indentLevel: Int)
    case blockquote(id: Int, alertKind: MarkdownAlertKind?, blocks: [MarkdownBlock])
    case horizontalRule(id: Int)
    case image(id: Int, alt: String, url: String)
    case table(id: Int, table: MarkdownTableDto, alignments: [MarkdownTableAlignment])
    case details(id: Int, summary: String, blocks: [MarkdownBlock], openByDefault: Bool)
    case mathBlock(id: Int, expression: String)

    public var id: Int {
        switch self {
        case .heading(let id, _, _): return id
        case .paragraph(let id, _): return id
        case .listItem(let id, _, _, _, _): return id
        case .codeBlock(let id, _, _, _): return id
        case .blockquote(let id, _, _): return id
        case .horizontalRule(let id): return id
        case .image(let id, _, _): return id
        case .table(let id, _, _): return id
        case .details(let id, _, _, _): return id
        case .mathBlock(let id, _): return id
        }
    }
}

public enum MarkdownBlockParser: Sendable {
    public static func parse(_ raw: String) -> [MarkdownBlock] {
        let normalized = raw
            .replacingOccurrences(of: "\r\n", with: "\n")
            .replacingOccurrences(of: "\r", with: "\n")
        let lines = normalized.components(separatedBy: "\n")
        var nextId = 0
        func makeId() -> Int {
            defer { nextId += 1 }
            return nextId
        }
        return parseLines(lines, makeId: makeId)
    }

    private static func parseLines(_ lines: [String], makeId: () -> Int) -> [MarkdownBlock] {
        var blocks: [MarkdownBlock] = []
        var paragraphBuffer: [String] = []
        var tableCounter = 0

        func flushParagraph() {
            guard !paragraphBuffer.isEmpty else { return }
            let joined = paragraphBuffer.joined(separator: "\n")
                .trimmingCharacters(in: .newlines)
            if !joined.isEmpty {
                blocks.append(.paragraph(id: makeId(), text: joined))
            }
            paragraphBuffer.removeAll(keepingCapacity: true)
        }

        var i = 0
        while i < lines.count {
            let line = lines[i]
            let trimmed = line.trimmingCharacters(in: .whitespaces)

            if trimmed.isEmpty {
                flushParagraph()
                i += 1
                continue
            }

            // Fenced code block
            if let fence = parseFenceOpen(trimmed) {
                flushParagraph()
                var codeLines: [String] = []
                i += 1
                while i < lines.count {
                    let candidate = lines[i].trimmingCharacters(in: .whitespaces)
                    if isFenceClose(candidate, char: fence.char, minLength: fence.length) {
                        i += 1
                        break
                    }
                    codeLines.append(lines[i])
                    i += 1
                }
                let leadingSpaces = line.prefix(while: { $0 == " " }).count
                blocks.append(.codeBlock(
                    id: makeId(),
                    language: fence.language,
                    code: codeLines.joined(separator: "\n"),
                    indentLevel: leadingSpaces / 2
                ))
                continue
            }

            // Math block $$...$$
            if trimmed.hasPrefix("$$") {
                flushParagraph()
                if trimmed.count > 4 && trimmed.hasSuffix("$$") {
                    let expr = String(trimmed.dropFirst(2).dropLast(2)).trimmingCharacters(in: .whitespaces)
                    blocks.append(.mathBlock(id: makeId(), expression: expr))
                    i += 1
                    continue
                }
                var exprLines: [String] = []
                let rest = String(trimmed.dropFirst(2)).trimmingCharacters(in: .whitespaces)
                if !rest.isEmpty { exprLines.append(rest) }
                i += 1
                while i < lines.count {
                    let t = lines[i].trimmingCharacters(in: .whitespaces)
                    if t.hasSuffix("$$") {
                        let tail = String(t.dropLast(2)).trimmingCharacters(in: .whitespaces)
                        if !tail.isEmpty { exprLines.append(tail) }
                        i += 1
                        break
                    }
                    exprLines.append(lines[i])
                    i += 1
                }
                blocks.append(.mathBlock(id: makeId(), expression: exprLines.joined(separator: "\n")))
                continue
            }

            // Collapsible <details> block
            if let detailsOpen = parseDetailsOpenTag(trimmed) {
                flushParagraph()
                var collectedLines: [String] = []
                let afterOpen = detailsOpen.remainder
                if let closeRange = afterOpen.range(of: "</details>", options: .caseInsensitive) {
                    let beforeClose = String(afterOpen[..<closeRange.lowerBound])
                    if !beforeClose.trimmingCharacters(in: .whitespaces).isEmpty {
                        collectedLines.append(beforeClose)
                    }
                    i += 1
                } else {
                    if !afterOpen.trimmingCharacters(in: .whitespaces).isEmpty {
                        collectedLines.append(afterOpen)
                    }
                    i += 1
                    while i < lines.count {
                        let curLine = lines[i]
                        if let closeRange = curLine.range(of: "</details>", options: .caseInsensitive) {
                            let beforeClose = String(curLine[..<closeRange.lowerBound])
                            if !beforeClose.trimmingCharacters(in: .whitespaces).isEmpty {
                                collectedLines.append(beforeClose)
                            }
                            i += 1
                            break
                        }
                        collectedLines.append(curLine)
                        i += 1
                    }
                }
                let extracted = extractDetailsSummaryAndBody(from: collectedLines)
                let innerBlocks = parseLines(extracted.bodyLines, makeId: makeId)
                blocks.append(.details(
                    id: makeId(),
                    summary: extracted.summary,
                    blocks: innerBlocks,
                    openByDefault: detailsOpen.openByDefault
                ))
                continue
            }

            // Horizontal rule
            if isHorizontalRule(trimmed) {
                flushParagraph()
                blocks.append(.horizontalRule(id: makeId()))
                i += 1
                continue
            }

            // ATX Heading
            if let heading = parseHeading(trimmed) {
                flushParagraph()
                blocks.append(.heading(id: makeId(), level: heading.level, text: heading.text))
                i += 1
                continue
            }

            // GFM Table
            if i + 1 < lines.count,
               line.contains("|"),
               let alignments = parseTableSeparator(lines[i + 1]) {
                flushParagraph()
                let headers = splitTableCells(line)
                var rows: [[String]] = []
                i += 2
                while i < lines.count {
                    let rt = lines[i].trimmingCharacters(in: .whitespaces)
                    if rt.isEmpty || !rt.contains("|") || parseFenceOpen(rt) != nil || isHorizontalRule(rt) {
                        break
                    }
                    var row = splitTableCells(lines[i])
                    while row.count < headers.count { row.append("") }
                    if row.count > headers.count { row = Array(row.prefix(headers.count)) }
                    rows.append(row)
                    i += 1
                }
                let alignStrings = alignments.map { align -> String in
                    switch align {
                    case .leading: return "left"
                    case .center: return "center"
                    case .trailing: return "right"
                    }
                }
                let dto = MarkdownTableDto(index: tableCounter, headers: headers, alignments: alignStrings, rows: rows)
                tableCounter += 1
                blocks.append(.table(id: makeId(), table: dto, alignments: alignments))
                continue
            }

            // Blockquote / GFM Alert
            if trimmed.hasPrefix(">") {
                flushParagraph()
                var quoteLines: [String] = []
                while i < lines.count {
                    let t = lines[i].trimmingCharacters(in: .whitespaces)
                    if t.hasPrefix(">") {
                        var stripped = String(t.dropFirst())
                        if stripped.hasPrefix(" ") { stripped.removeFirst() }
                        quoteLines.append(stripped)
                        i += 1
                    } else if t.isEmpty {
                        break
                    } else {
                        break
                    }
                }
                var alertKind: MarkdownAlertKind?
                if let first = quoteLines.first?.trimmingCharacters(in: .whitespaces),
                   first.hasPrefix("[!") && first.hasSuffix("]") {
                    let tag = String(first.dropFirst(2).dropLast(1)).lowercased()
                    if let parsed = MarkdownAlertKind(rawValue: tag) {
                        alertKind = parsed
                        quoteLines.removeFirst()
                    }
                }
                let inner = parseLines(quoteLines, makeId: makeId)
                blocks.append(.blockquote(id: makeId(), alertKind: alertKind, blocks: inner))
                continue
            }

            // Standalone image ![alt](url)
            if let img = parseStandaloneImage(trimmed) {
                flushParagraph()
                blocks.append(.image(id: makeId(), alt: img.alt, url: img.url))
                i += 1
                continue
            }

            // List item (bullet, numbered, task)
            if let item = parseListItem(line) {
                flushParagraph()
                blocks.append(.listItem(
                    id: makeId(),
                    marker: item.marker,
                    text: item.text,
                    indentLevel: item.indentLevel,
                    checked: item.checked
                ))
                i += 1
                continue
            }

            paragraphBuffer.append(line)
            i += 1
        }

        flushParagraph()
        return blocks
    }

    private static func parseFenceOpen(_ trimmed: String) -> (char: Character, length: Int, language: String)? {
        guard let first = trimmed.first, first == "`" || first == "~" else { return nil }
        var len = 0
        for ch in trimmed {
            if ch == first { len += 1 } else { break }
        }
        guard len >= 3 else { return nil }
        let rest = String(trimmed.dropFirst(len)).trimmingCharacters(in: .whitespaces)
        if first == "`" && rest.contains("`") { return nil }
        let lang = rest.split(separator: " ").first.map(String.init) ?? ""
        return (first, len, lang)
    }

    private static func isFenceClose(_ trimmed: String, char: Character, minLength: Int) -> Bool {
        guard let first = trimmed.first, first == char else { return false }
        var len = 0
        for ch in trimmed {
            if ch == char { len += 1 } else { break }
        }
        guard len >= minLength else { return false }
        return trimmed.dropFirst(len).trimmingCharacters(in: .whitespaces).isEmpty
    }

    private static func isHorizontalRule(_ trimmed: String) -> Bool {
        let stripped = trimmed.replacingOccurrences(of: " ", with: "")
        guard stripped.count >= 3 else { return false }
        return stripped.allSatisfy { $0 == "-" } ||
            stripped.allSatisfy { $0 == "*" } ||
            stripped.allSatisfy { $0 == "_" }
    }

    private static func parseHeading(_ trimmed: String) -> (level: Int, text: String)? {
        var level = 0
        for ch in trimmed {
            if ch == "#" && level < 6 { level += 1 } else { break }
        }
        guard level > 0, level < trimmed.count else { return nil }
        let idx = trimmed.index(trimmed.startIndex, offsetBy: level)
        guard trimmed[idx] == " " || trimmed[idx] == "\t" else { return nil }
        var text = String(trimmed[trimmed.index(after: idx)...]).trimmingCharacters(in: .whitespaces)
        while text.hasSuffix(" #") {
            text = String(text.dropLast(2)).trimmingCharacters(in: .whitespaces)
        }
        guard !text.isEmpty else { return nil }
        return (level, text)
    }

    private static func splitTableCells(_ line: String) -> [String] {
        var trimmed = line.trimmingCharacters(in: .whitespaces)
        if trimmed.hasPrefix("|") { trimmed.removeFirst() }
        if trimmed.hasSuffix("|") && !trimmed.hasSuffix("\\|") { trimmed.removeLast() }
        var cells: [String] = []
        var current = ""
        var escaped = false
        for ch in trimmed {
            if escaped {
                current.append(ch)
                escaped = false
            } else if ch == "\\" {
                escaped = true
            } else if ch == "|" {
                cells.append(current.trimmingCharacters(in: .whitespaces))
                current = ""
            } else {
                current.append(ch)
            }
        }
        cells.append(current.trimmingCharacters(in: .whitespaces))
        return cells
    }

    private static func parseTableSeparator(_ line: String) -> [MarkdownTableAlignment]? {
        guard line.contains("|") && line.contains("-") else { return nil }
        let cells = splitTableCells(line)
        guard !cells.isEmpty else { return nil }
        var aligns: [MarkdownTableAlignment] = []
        for cell in cells {
            let c = cell.trimmingCharacters(in: .whitespaces)
            guard !c.isEmpty else { return nil }
            let startsColon = c.hasPrefix(":")
            let endsColon = c.hasSuffix(":")
            let inner = c.trimmingCharacters(in: CharacterSet(charactersIn: ":"))
            guard !inner.isEmpty && inner.allSatisfy({ $0 == "-" }) else { return nil }
            if startsColon && endsColon {
                aligns.append(.center)
            } else if endsColon {
                aligns.append(.trailing)
            } else {
                aligns.append(.leading)
            }
        }
        return aligns
    }

    static func parseStandaloneImage(_ trimmed: String) -> (alt: String, url: String)? {
        guard trimmed.hasPrefix("!["), trimmed.hasSuffix(")") else {
            return nil
        }
        let altStart = trimmed.index(trimmed.startIndex, offsetBy: 2)
        // Scan balanced [...] respecting backslash escapes
        var idx = altStart
        var bracketDepth = 1
        var escaped = false
        var closeBracketIdx: String.Index?
        while idx < trimmed.endIndex {
            let ch = trimmed[idx]
            if escaped {
                escaped = false
            } else if ch == "\\" {
                escaped = true
            } else if ch == "[" {
                bracketDepth += 1
            } else if ch == "]" {
                bracketDepth -= 1
                if bracketDepth == 0 {
                    closeBracketIdx = idx
                    break
                }
            }
            idx = trimmed.index(after: idx)
        }
        guard let closeBracket = closeBracketIdx else { return nil }
        let openParenIdx = trimmed.index(after: closeBracket)
        guard openParenIdx < trimmed.endIndex, trimmed[openParenIdx] == "(" else { return nil }

        let alt = String(trimmed[altStart..<closeBracket])
        var destIdx = trimmed.index(after: openParenIdx)
        while destIdx < trimmed.endIndex && (trimmed[destIdx] == " " || trimmed[destIdx] == "\t") {
            destIdx = trimmed.index(after: destIdx)
        }
        guard destIdx < trimmed.endIndex else { return nil }

        var rawDest = ""
        if trimmed[destIdx] == "<" {
            // Angle-bracketed destination: <url with spaces or (parens)>
            var scan = trimmed.index(after: destIdx)
            var esc = false
            var closeAngle: String.Index?
            while scan < trimmed.endIndex {
                let c = trimmed[scan]
                if esc {
                    esc = false
                } else if c == "\\" {
                    esc = true
                } else if c == "\n" || c == "\r" {
                    return nil
                } else if c == ">" {
                    closeAngle = scan
                    break
                }
                scan = trimmed.index(after: scan)
            }
            guard let angleEnd = closeAngle else { return nil }
            rawDest = String(trimmed[destIdx...angleEnd])
            var tailScan = trimmed.index(after: angleEnd)
            // Ensure remaining characters up to final ')' are optional title/whitespace only
            var parenDepth = 1
            var inQuote: Character?
            var tailEsc = false
            var finalClose: String.Index?
            while tailScan < trimmed.endIndex {
                let c = trimmed[tailScan]
                if tailEsc {
                    tailEsc = false
                } else if c == "\\" {
                    tailEsc = true
                } else if let q = inQuote {
                    if c == q { inQuote = nil }
                } else if c == "\"" || c == "'" {
                    inQuote = c
                } else if c == "(" {
                    parenDepth += 1
                } else if c == ")" {
                    parenDepth -= 1
                    if parenDepth == 0 {
                        finalClose = tailScan
                        break
                    }
                }
                tailScan = trimmed.index(after: tailScan)
            }
            guard let endParen = finalClose, trimmed.index(after: endParen) == trimmed.endIndex else {
                return nil
            }
        } else {
            // Balanced parentheses destination with optional whitespace-separated title
            var scan = destIdx
            var parenDepth = 1
            var esc = false
            var inQuote: Character?
            var finalClose: String.Index?
            while scan < trimmed.endIndex {
                let c = trimmed[scan]
                if esc {
                    esc = false
                } else if c == "\\" {
                    esc = true
                } else if let q = inQuote {
                    if c == q { inQuote = nil }
                } else if c == "\"" || c == "'" {
                    inQuote = c
                } else if c == "(" {
                    parenDepth += 1
                } else if c == ")" {
                    parenDepth -= 1
                    if parenDepth == 0 {
                        finalClose = scan
                        break
                    }
                }
                scan = trimmed.index(after: scan)
            }
            guard let endParen = finalClose, trimmed.index(after: endParen) == trimmed.endIndex else {
                return nil
            }
            let inner = String(trimmed[destIdx..<endParen]).trimmingCharacters(in: .whitespaces)
            // Strip optional quoted title after whitespace (e.g. `img.png "Caption"`)
            var splitIdx: String.Index?
            var pDepth = 0
            var e = false
            for ci in inner.indices {
                let c = inner[ci]
                if e {
                    e = false
                } else if c == "\\" {
                    e = true
                } else if c == "(" {
                    pDepth += 1
                } else if c == ")" && pDepth > 0 {
                    pDepth -= 1
                } else if (c == " " || c == "\t") && pDepth == 0 {
                    let afterSpace = inner[inner.index(after: ci)...].trimmingCharacters(in: .whitespaces)
                    if afterSpace.hasPrefix("\"") || afterSpace.hasPrefix("'") || afterSpace.hasPrefix("(") {
                        splitIdx = ci
                        break
                    }
                }
            }
            rawDest = (splitIdx.map { String(inner[..<$0]) } ?? inner).trimmingCharacters(in: .whitespaces)
        }

        guard !rawDest.isEmpty, !rawDest.contains("\n"), !rawDest.contains("\r") else { return nil }
        return (alt, rawDest)
    }

    static func parseCarouselSlides(_ code: String) -> [(alt: String, url: String)] {
        let normalized = code
            .replacingOccurrences(of: "\r\n", with: "\n")
            .replacingOccurrences(of: "\r", with: "\n")
        var items: [(alt: String, url: String)] = []
        for rawLine in normalized.components(separatedBy: "\n") {
            let trimmed = rawLine.trimmingCharacters(in: .whitespacesAndNewlines)
            if trimmed.isEmpty { continue }
            if trimmed.hasPrefix("<!--") && trimmed.hasSuffix("-->") { continue }
            if let img = parseStandaloneImage(trimmed) {
                items.append((alt: img.alt, url: img.url))
            } else {
                let fallbackAlt = (trimmed as NSString).lastPathComponent
                items.append((alt: fallbackAlt, url: trimmed))
            }
        }
        return items
    }

    private static func parseListItem(_ line: String) -> (marker: String, text: String, indentLevel: Int, checked: Bool?)? {
        let leadingSpaces = line.prefix(while: { $0 == " " || $0 == "\t" }).reduce(0) { acc, ch in
            acc + (ch == "\t" ? 2 : 1)
        }
        let trimmed = line.trimmingCharacters(in: .whitespaces)
        guard !trimmed.isEmpty else { return nil }

        // Bullet item
        if trimmed.count >= 2,
           let first = trimmed.first,
           first == "-" || first == "*" || first == "+",
           trimmed[trimmed.index(after: trimmed.startIndex)] == " " {
            let body = String(trimmed.dropFirst(2))
            if body.hasPrefix("[ ] ") {
                return ("", String(body.dropFirst(4)), min(leadingSpaces / 2, 4), false)
            }
            if body.hasPrefix("[x] ") || body.hasPrefix("[X] ") {
                return ("", String(body.dropFirst(4)), min(leadingSpaces / 2, 4), true)
            }
            return ("•", body, min(leadingSpaces / 2, 4), nil)
        }

        // Ordered item
        var digitEnd = trimmed.startIndex
        while digitEnd < trimmed.endIndex && trimmed[digitEnd].isNumber {
            digitEnd = trimmed.index(after: digitEnd)
        }
        if digitEnd > trimmed.startIndex && digitEnd < trimmed.endIndex {
            let delim = trimmed[digitEnd]
            let afterDelim = trimmed.index(after: digitEnd)
            if (delim == "." || delim == ")"), afterDelim < trimmed.endIndex, trimmed[afterDelim] == " " {
                let marker = String(trimmed[..<digitEnd]) + "."
                let body = String(trimmed[trimmed.index(after: afterDelim)...])
                return (marker, body, min(leadingSpaces / 2, 4), nil)
            }
        }
        return nil
    }

    private static let detailsOpenAttrRegex: NSRegularExpression? = try? NSRegularExpression(
        pattern: #"(?i)\bopen(?:\s*=\s*(?:["'](?:open|true|)["']|(?:open|true)\b)|(?!\s*=))"#
    )

    private static func parseDetailsOpenTag(_ trimmed: String) -> (openByDefault: Bool, remainder: String)? {
        let lower = trimmed.lowercased()
        guard lower.hasPrefix("<details") else { return nil }
        let afterTagName = trimmed.index(trimmed.startIndex, offsetBy: "<details".count)
        if afterTagName < trimmed.endIndex {
            let boundaryChar = trimmed[afterTagName]
            guard boundaryChar == ">" || boundaryChar == " " || boundaryChar == "\t" || boundaryChar == "/" else {
                return nil
            }
        }
        guard let closeAngle = trimmed.firstIndex(of: ">") else { return nil }
        let openTag = String(trimmed[...closeAngle])
        let openByDefault: Bool
        if let regex = detailsOpenAttrRegex {
            let range = NSRange(openTag.startIndex..., in: openTag)
            openByDefault = regex.firstMatch(in: openTag, range: range) != nil
        } else {
            openByDefault = false
        }
        let remainder = String(trimmed[trimmed.index(after: closeAngle)...])
        return (openByDefault, remainder)
    }

    private static func extractDetailsSummaryAndBody(from rawLines: [String]) -> (summary: String, bodyLines: [String]) {
        var summaryText = ""
        var bodyLines: [String] = []
        var collectingSummary = false
        var summaryChunks: [String] = []

        for line in rawLines {
            if collectingSummary {
                if let endRange = line.range(of: "</summary>", options: .caseInsensitive) {
                    summaryChunks.append(String(line[..<endRange.lowerBound]))
                    summaryText = summaryChunks.joined(separator: " ").trimmingCharacters(in: .whitespacesAndNewlines)
                    summaryChunks.removeAll()
                    collectingSummary = false
                    let afterClose = String(line[endRange.upperBound...]).trimmingCharacters(in: .whitespaces)
                    if !afterClose.isEmpty {
                        bodyLines.append(afterClose)
                    }
                } else {
                    summaryChunks.append(line.trimmingCharacters(in: .whitespaces))
                }
                continue
            }

            if summaryText.isEmpty, let openStart = line.range(of: "<summary", options: .caseInsensitive) {
                let afterName = openStart.upperBound
                let validTagBoundary = afterName < line.endIndex && (
                    line[afterName] == ">" || line[afterName] == " " || line[afterName] == "\t"
                )
                if validTagBoundary,
                   let openCloseAngle = line[afterName...].firstIndex(of: ">") {
                    let beforeTag = String(line[..<openStart.lowerBound]).trimmingCharacters(in: .whitespaces)
                    if !beforeTag.isEmpty {
                        bodyLines.append(beforeTag)
                    }
                    let afterOpenAngle = line.index(after: openCloseAngle)
                    if let closeRange = line.range(of: "</summary>", options: .caseInsensitive, range: afterOpenAngle..<line.endIndex) {
                        summaryText = String(line[afterOpenAngle..<closeRange.lowerBound])
                            .trimmingCharacters(in: .whitespacesAndNewlines)
                        let afterClose = String(line[closeRange.upperBound...]).trimmingCharacters(in: .whitespaces)
                        if !afterClose.isEmpty {
                            bodyLines.append(afterClose)
                        }
                    } else {
                        collectingSummary = true
                        summaryChunks.append(String(line[afterOpenAngle...]).trimmingCharacters(in: .whitespaces))
                    }
                    continue
                }
            }

            bodyLines.append(line)
        }

        if collectingSummary && summaryText.isEmpty {
            summaryText = summaryChunks.joined(separator: " ").trimmingCharacters(in: .whitespacesAndNewlines)
        }

        return (summaryText, bodyLines)
    }
}

// MARK: - Bounded Thread-Safe Block Parse Cache

private final class MarkdownBlockCache: @unchecked Sendable {
    static let shared = MarkdownBlockCache()

    private let lock = NSLock()
    private let maxEntries = 128
    private var entries: [String: [MarkdownBlock]] = [:]
    private var lruKeys: [String] = []

    func blocks(for markdown: String) -> [MarkdownBlock] {
        lock.lock()
        if let cached = entries[markdown] {
            if let idx = lruKeys.firstIndex(of: markdown), idx != lruKeys.count - 1 {
                lruKeys.remove(at: idx)
                lruKeys.append(markdown)
            }
            lock.unlock()
            return cached
        }
        lock.unlock()

        let parsed = MarkdownBlockParser.parse(markdown)

        lock.lock()
        if entries[markdown] == nil {
            if lruKeys.count >= maxEntries, let evicted = lruKeys.first {
                lruKeys.removeFirst()
                entries.removeValue(forKey: evicted)
            }
            entries[markdown] = parsed
            lruKeys.append(markdown)
        }
        lock.unlock()
        return parsed
    }
}

// MARK: - Markdown Link Classification & In-App Workspace File Preview

private struct WorkspaceFileLinkTarget: Identifiable, Sendable, Equatable {
    let id = UUID()
    let path: String
    let lineStart: Int?
    let lineEnd: Int?

    var fileName: String {
        let base = (path as NSString).lastPathComponent
        return base.isEmpty ? path : base
    }

    var copyTarget: String {
        if let s = lineStart, let e = lineEnd, e != s {
            return "\(path):\(s)-\(e)"
        }
        if let s = lineStart {
            return "\(path):\(s)"
        }
        return path
    }
}

private enum ResolvedMarkdownLink: Sendable {
    case systemURL(URL)
    case workspaceFile(WorkspaceFileLinkTarget)
    case discarded
}

private let knownNonFileMarkdownSchemes: Set<String> = [
    "tel", "sms", "urn", "data", "javascript", "vbscript", "blob", "about", "cid", "mid", "geo", "sip", "sips"
]

private let allowedSystemMarkdownSchemes: Set<String> = [
    "http", "https", "mailto", "skein"
]

private func isUnsupportedMarkdownUriScheme(_ raw: String) -> Bool {
    guard let colonIdx = raw.firstIndex(of: ":") else { return false }
    let scheme = String(raw[..<colonIdx])
    guard scheme.count >= 2 else { return false }
    guard let first = scheme.unicodeScalars.first,
          (first >= "a" && first <= "z") || (first >= "A" && first <= "Z") else {
        return false
    }
    let validScheme = scheme.unicodeScalars.allSatisfy { s in
        (s >= "a" && s <= "z") || (s >= "A" && s <= "Z") || (s >= "0" && s <= "9") || s == "+" || s == "-" || s == "."
    }
    guard validScheme else { return false }
    if raw[colonIdx...].hasPrefix("://") { return true }

    // Allow `foo.swift:42` or `foo.swift:10-20` (file:line refs) while blocking `javascript:`, `data:`, `tel:123`
    let afterColon = String(raw[raw.index(after: colonIdx)...])
    let looksLikeLineRef: Bool = {
        let parts = afterColon.split(separator: "-", maxSplits: 1)
        if parts.count == 2 {
            return parts.allSatisfy { part in
                var p = String(part)
                if p.hasPrefix("L") || p.hasPrefix("l") { p.removeFirst() }
                return !p.isEmpty && p.allSatisfy { $0.isASCII && $0.isNumber }
            }
        }
        let colParts = afterColon.split(separator: ":", maxSplits: 1)
        if colParts.count == 2 {
            return colParts.allSatisfy { !$0.isEmpty && $0.allSatisfy { $0.isASCII && $0.isNumber } }
        }
        var single = afterColon
        if single.hasPrefix("L") || single.hasPrefix("l") { single.removeFirst() }
        return !single.isEmpty && single.allSatisfy { $0.isASCII && $0.isNumber }
    }()

    if looksLikeLineRef {
        if scheme.contains(".") { return false }
        return knownNonFileMarkdownSchemes.contains(scheme.lowercased())
    }
    return true
}

private func parseMarkdownFileLineRange(_ raw: String) -> (path: String, lineStart: Int?, lineEnd: Int?) {
    var working = raw
    var lineStart: Int?
    var lineEnd: Int?

    func parseLineToken(_ rawTok: String) -> Int? {
        var t = rawTok.trimmingCharacters(in: .whitespacesAndNewlines)
        if t.hasPrefix("L") || t.hasPrefix("l") { t.removeFirst() }
        if let cIdx = t.firstIndex(where: { $0 == "C" || $0 == "c" || $0 == ":" }) {
            t = String(t[..<cIdx])
        }
        guard !t.isEmpty, t.allSatisfy({ $0.isASCII && $0.isNumber }), let n = Int(t), n > 0 else { return nil }
        return n
    }

    // Check #L10-L20 or #10 fragment
    if let hashIdx = working.lastIndex(of: "#") {
        let frag = String(working[working.index(after: hashIdx)...])
        let parts = frag.split(separator: "-", maxSplits: 1)
        if parts.count == 2, let s = parseLineToken(String(parts[0])), let e = parseLineToken(String(parts[1])) {
            lineStart = min(s, e)
            let hi = max(s, e)
            lineEnd = hi == lineStart ? nil : hi
            working = String(working[..<hashIdx])
        } else if let s = parseLineToken(frag) {
            lineStart = s
            working = String(working[..<hashIdx])
        } else {
            working = String(working[..<hashIdx])
        }
    }

    if let qIdx = working.firstIndex(of: "?") {
        working = String(working[..<qIdx])
    }

    // Check trailing :line or :start-end or :line:col
    if lineStart == nil {
        let chars = Array(working)
        let safeStart: Int
        if chars.count >= 2 && chars[0].isLetter && chars[1] == ":" {
            safeStart = 2
        } else if chars.count >= 3 && chars[0] == "/" && chars[1].isLetter && chars[2] == ":" {
            safeStart = 3
        } else {
            safeStart = 0
        }
        let prefix = String(chars[..<safeStart])
        let tail = String(chars[safeStart...])

        if let colonIdx = tail.lastIndex(of: ":"), colonIdx > tail.startIndex {
            let base = String(tail[..<colonIdx])
            let suffix = String(tail[tail.index(after: colonIdx)...])
            let rangeParts = suffix.split(separator: "-", maxSplits: 1)
            if rangeParts.count == 2,
               let s = parseLineToken(String(rangeParts[0])),
               let e = parseLineToken(String(rangeParts[1])) {
                lineStart = min(s, e)
                let hi = max(s, e)
                lineEnd = hi == lineStart ? nil : hi
                working = prefix + base
            } else if let s = parseLineToken(suffix) {
                // Check if preceded by another :line (for file.swift:42:8)
                if let prevColon = base.lastIndex(of: ":"),
                   prevColon > base.startIndex,
                   let prevLine = parseLineToken(String(base[base.index(after: prevColon)...])) {
                    lineStart = prevLine
                    working = prefix + String(base[..<prevColon])
                } else {
                    lineStart = s
                    working = prefix + base
                }
            }
        }
    }

    return (working, lineStart, lineEnd)
}

private func resolveMarkdownOpenURL(_ url: URL) -> ResolvedMarkdownLink {
    var dest = url.absoluteString.trimmingCharacters(in: .whitespacesAndNewlines)
    if dest.hasPrefix("<") && dest.hasSuffix(">") && dest.count >= 2 {
        dest = String(dest.dropFirst().dropLast()).trimmingCharacters(in: .whitespacesAndNewlines)
    }
    guard !dest.isEmpty, !dest.hasPrefix("#") else { return .discarded }

    let lower = dest.lowercased()
    if lower.hasPrefix("http://") || lower.hasPrefix("https://") || lower.hasPrefix("mailto:") || lower.hasPrefix("skein://") {
        if let scheme = url.scheme?.lowercased(), allowedSystemMarkdownSchemes.contains(scheme) {
            return .systemURL(url)
        }
        return .discarded
    }

    let isFileUri = lower.hasPrefix("file://")
    if !isFileUri && isUnsupportedMarkdownUriScheme(dest) {
        return .discarded
    }

    var rawPath = dest
    if isFileUri {
        rawPath = String(dest.dropFirst("file://".count))
        if rawPath.lowercased().hasPrefix("localhost/") {
            rawPath = String(rawPath.dropFirst("localhost".count))
        }
    }
    let decoded = rawPath.removingPercentEncoding ?? rawPath
    let parsed = parseMarkdownFileLineRange(decoded)
    var cleanPath = parsed.path
        .trimmingCharacters(in: .whitespacesAndNewlines)
        .replacingOccurrences(of: "\\", with: "/")
    guard !cleanPath.isEmpty, !hasParentTraversalSegment(cleanPath) else { return .discarded }
    cleanPath = cleanNormalizedSlashPath(cleanPath)
    guard !cleanPath.isEmpty, cleanPath != ".", cleanPath != "/", !hasParentTraversalSegment(cleanPath) else {
        return .discarded
    }
    if cleanPath.hasPrefix("./") {
        cleanPath = String(cleanPath.dropFirst(2))
    }
    guard !cleanPath.isEmpty else { return .discarded }
    return .workspaceFile(WorkspaceFileLinkTarget(
        path: cleanPath,
        lineStart: parsed.lineStart,
        lineEnd: parsed.lineEnd
    ))
}

@MainActor
private struct WorkspaceLinkPreviewSheet: View {
    let target: WorkspaceFileLinkTarget
    let hostId: String
    let projectId: String
    let worktreeId: String

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.dismiss) private var dismiss
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    private static let chunkSize = 65_536
    private static let maxPreviewBytes = 2 * 1024 * 1024

    @State private var loading = true
    @State private var contentText = ""
    @State private var isBinary = false
    @State private var truncated = false
    @State private var errorSpec: UiMessageSpec?
    @State private var reloadToken = 0

    private var lines: [String] {
        contentText
            .replacingOccurrences(of: "\r\n", with: "\n")
            .replacingOccurrences(of: "\r", with: "\n")
            .components(separatedBy: "\n")
    }

    private func isHighlightedLine(_ lineNumber: Int) -> Bool {
        guard let start = target.lineStart else { return false }
        let end = target.lineEnd ?? start
        return lineNumber >= start && lineNumber <= end
    }

    var body: some View {
        NavigationStack {
            VStack(spacing: 0) {
                // Path + optional line range header bar
                HStack(spacing: SkeinWidgetTokens.space2) {
                    Text(target.path)
                        .font(.skeinMono(size: 11.5))
                        .foregroundStyle(palette.textMuted)
                        .lineLimit(1)
                        .truncationMode(.middle)
                    Spacer()
                    if let start = target.lineStart {
                        let badgeText = target.lineEnd.map {
                            skeinTr(locale, SkeinStr.markdown_file_link_lines, start, $0)
                        } ?? skeinTr(locale, SkeinStr.markdown_file_link_line, start)
                        Text(badgeText)
                            .font(.skeinMono(size: 10.5, weight: .semibold))
                            .foregroundStyle(palette.accent)
                            .padding(.horizontal, 6)
                            .padding(.vertical, 2)
                            .background(palette.accent.opacity(0.14))
                            .clipShape(Capsule())
                    }
                }
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .padding(.vertical, SkeinWidgetTokens.space2)
                .background(palette.surface)
                .overlay(alignment: .bottom) {
                    Rectangle().fill(palette.borderSubtle).frame(height: 1)
                }

                if truncated {
                    Text(skeinTr(locale, SkeinStr.timeline_activity_output_truncated, contentText.count))
                        .font(.skein(size: 11.5, weight: .medium))
                        .foregroundStyle(palette.badgeWarning)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.horizontal, SkeinWidgetTokens.space3)
                        .padding(.vertical, SkeinWidgetTokens.spaceTight)
                        .background(palette.badgeWarning.opacity(0.1))
                }

                if loading {
                    VStack(spacing: SkeinWidgetTokens.space2) {
                        ProgressView().tint(palette.accent)
                        Text(skeinTr(locale, SkeinStr.common_loading))
                            .font(.skein(size: 13))
                            .foregroundStyle(palette.textMuted)
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else if let errorSpec {
                    VStack(spacing: SkeinWidgetTokens.space3) {
                        Text(errorSpec.resolve(localeTag: locale))
                            .font(.skein(size: 13))
                            .foregroundStyle(palette.badgeDeletion)
                            .multilineTextAlignment(.center)
                            .padding(.horizontal, SkeinWidgetTokens.space4)
                        Button {
                            reloadToken += 1
                        } label: {
                            Text(skeinTr(locale, SkeinStr.common_retry))
                                .font(.skein(size: 13, weight: .semibold))
                                .foregroundStyle(palette.primaryButtonColors.foreground)
                                .padding(.horizontal, SkeinWidgetTokens.space4)
                                .frame(minWidth: 44, minHeight: 44)
                                .background(palette.primaryButtonColors.background)
                                .clipShape(Capsule())
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else if isBinary {
                    VStack(spacing: SkeinWidgetTokens.space2) {
                        Image(systemName: "doc.fill")
                            .font(.system(size: 28))
                            .foregroundStyle(palette.textMuted)
                        Text(skeinTr(locale, SkeinStr.artifacts_binary_badge))
                            .font(.skein(size: 13.5, weight: .semibold))
                            .foregroundStyle(palette.textMuted)
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    ScrollView([.vertical, .horizontal]) {
                        LazyVStack(alignment: .leading, spacing: 2) {
                            ForEach(Array(lines.enumerated()), id: \.offset) { idx, lineText in
                                let lineNum = idx + 1
                                HStack(alignment: .top, spacing: SkeinWidgetTokens.space2) {
                                    Text("\(lineNum)")
                                        .font(.skeinMono(size: 11.5))
                                        .monospacedDigit()
                                        .foregroundStyle(palette.textMuted)
                                        .frame(minWidth: 34, alignment: .trailing)
                                    Text(lineText.isEmpty ? " " : lineText)
                                        .font(.skeinMono(size: 12.5))
                                        .foregroundStyle(palette.text)
                                        .textSelection(.enabled)
                                }
                                .padding(.horizontal, SkeinWidgetTokens.space2)
                                .padding(.vertical, 1)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .background(isHighlightedLine(lineNum) ? palette.accent.opacity(0.16) : Color.clear)
                            }
                        }
                        .padding(.vertical, SkeinWidgetTokens.space2)
                    }
                }
            }
            .background(palette.background)
            .navigationTitle(target.fileName.isEmpty ? skeinTr(locale, SkeinStr.markdown_file_link_title) : target.fileName)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button {
                        UIPasteboard.general.string = target.copyTarget
                        store.showToast(title: .key(SkeinStr.common_copied), tone: .success)
                    } label: {
                        Image(systemName: "doc.on.doc")
                            .foregroundStyle(palette.text)
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(skeinTr(locale, SkeinStr.markdown_file_link_copy_path))
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Button {
                        dismiss()
                    } label: {
                        Text(skeinTr(locale, SkeinStr.common_close))
                            .foregroundStyle(palette.accent)
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }
            .task(id: "\(target.path)|\(reloadToken)") {
                await loadFile()
            }
        }
        .presentationDetents([.large])
    }

    private func loadFile() async {
        loading = true
        errorSpec = nil
        isBinary = false
        truncated = false
        contentText = ""

        guard !hostId.isEmpty, !projectId.isEmpty else {
            loading = false
            errorSpec = .key(SkeinStr.composer_attachment_read_failed)
            return
        }

        var buffer = Data()
        var offset: Int64 = 0
        var reachedEOF = false

        do {
            while buffer.count < Self.maxPreviewBytes {
                let remaining = Self.maxPreviewBytes - buffer.count
                let chunk = try await store.client.readWorkspaceFileChunk(
                    hostId: hostId,
                    projectId: projectId,
                    worktreeId: worktreeId,
                    filePath: target.path,
                    offset: offset,
                    maxBytes: min(Self.chunkSize, remaining)
                )
                if chunk.sizeBytes > Int64(Self.maxPreviewBytes) {
                    truncated = true
                }
                if !chunk.dataBase64.isEmpty,
                   let decoded = Data(base64Encoded: chunk.dataBase64, options: .ignoreUnknownCharacters) {
                    buffer.append(decoded)
                }
                if chunk.eof {
                    reachedEOF = true
                    break
                }
                if chunk.bytesRead <= 0 {
                    break
                }
                offset += Int64(chunk.bytesRead)
            }
            if !reachedEOF {
                truncated = true
            }
            if buffer.contains(0) {
                isBinary = true
            } else if let str = String(data: buffer, encoding: .utf8) {
                contentText = str
            } else {
                contentText = String(decoding: buffer, as: UTF8.self)
            }
        } catch {
            errorSpec = SkeinErrorLocalizer.fromError(error)
        }
        loading = false
    }
}

// MARK: - MarkdownRendererView (Pure Native SwiftUI — Zero WebView)

@MainActor
public struct MarkdownRendererView: View {
    public let markdown: String
    public var hostId: String = ""
    public var projectId: String = ""
    public var worktreeId: String = ""
    public var searchQuery: String = ""
    public var fontSize: CGFloat = 15
    public var compact: Bool = false

    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @State private var previewLinkTarget: WorkspaceFileLinkTarget?

    public init(
        markdown: String,
        hostId: String = "",
        projectId: String = "",
        worktreeId: String = "",
        searchQuery: String = "",
        fontSize: CGFloat = 15,
        compact: Bool = false
    ) {
        self.markdown = markdown
        self.hostId = hostId
        self.projectId = projectId
        self.worktreeId = worktreeId
        self.searchQuery = searchQuery
        self.fontSize = fontSize
        self.compact = compact
    }

    public var body: some View {
        let blocks = MarkdownBlockCache.shared.blocks(for: markdown)
        LazyVStack(alignment: .leading, spacing: compact ? SkeinWidgetTokens.spaceTight : SkeinWidgetTokens.space2) {
            ForEach(blocks) { block in
                MarkdownBlockView(
                    block: block,
                    hostId: hostId,
                    projectId: projectId,
                    worktreeId: worktreeId,
                    searchQuery: searchQuery,
                    fontSize: fontSize,
                    compact: compact
                )
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .environment(\.openURL, OpenURLAction { url in
            switch resolveMarkdownOpenURL(url) {
            case .systemURL(let safeURL):
                return .systemAction(safeURL)
            case .workspaceFile(let target):
                Task { @MainActor in
                    previewLinkTarget = target
                }
                return .handled
            case .discarded:
                return .discarded
            }
        })
        .sheet(item: $previewLinkTarget) { target in
            WorkspaceLinkPreviewSheet(
                target: target,
                hostId: hostId,
                projectId: projectId,
                worktreeId: worktreeId
            )
        }
    }
}

@MainActor
private struct MarkdownBlockView: View {
    let block: MarkdownBlock
    let hostId: String
    let projectId: String
    let worktreeId: String
    let searchQuery: String
    let fontSize: CGFloat
    let compact: Bool

    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    var body: some View {
        switch block {
        case .heading(_, let level, let text):
            let scale: CGFloat = {
                switch level {
                case 1: return 1.42
                case 2: return 1.26
                case 3: return 1.14
                case 4: return 1.05
                default: return 1.0
                }
            }()
            inlineText(text, size: fontSize * scale, weight: level <= 2 ? .bold : .semibold, color: level == 6 ? palette.textMuted : palette.text)
                .padding(.top, level <= 2 ? SkeinWidgetTokens.space2 : SkeinWidgetTokens.space1)
                .textSelection(.enabled)

        case .paragraph(_, let text):
            inlineText(text, size: fontSize, weight: .regular, color: palette.text)
                .lineSpacing(compact ? 2.5 : 4.0)
                .textSelection(.enabled)

        case .listItem(_, let marker, let text, let indentLevel, let checked):
            HStack(alignment: .firstTextBaseline, spacing: SkeinWidgetTokens.space2) {
                if let checked {
                    Image(systemName: checked ? "checkmark.square.fill" : "square")
                        .font(.system(size: max(fontSize - 1, 13)))
                        .foregroundStyle(checked ? palette.badgeSuccess : palette.textMuted)
                } else {
                    Text(marker)
                        .font(.skein(size: fontSize, weight: marker == "•" ? .bold : .medium))
                        .foregroundStyle(palette.textMuted)
                        .frame(minWidth: marker == "•" ? 10 : 20, alignment: .trailing)
                }
                inlineText(text, size: fontSize, weight: .regular, color: palette.text)
                    .lineSpacing(compact ? 2.0 : 3.5)
                    .textSelection(.enabled)
            }
            .padding(.leading, CGFloat(indentLevel) * 16)

        case .codeBlock(_, let language, let code, let indentLevel):
            if language.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == "carousel" {
                let slides = MarkdownBlockParser.parseCarouselSlides(code)
                if !slides.isEmpty {
                    MarkdownCarouselView(
                        slides: slides,
                        hostId: hostId,
                        projectId: projectId,
                        worktreeId: worktreeId
                    )
                    .padding(.leading, CGFloat(indentLevel) * 12)
                } else {
                    MarkdownCodeBlockView(language: language, code: code)
                        .padding(.leading, CGFloat(indentLevel) * 12)
                }
            } else {
                MarkdownCodeBlockView(language: language, code: code)
                    .padding(.leading, CGFloat(indentLevel) * 12)
            }

        case .blockquote(_, let alertKind, let innerBlocks):
            MarkdownBlockquoteView(
                alertKind: alertKind,
                blocks: innerBlocks,
                hostId: hostId,
                projectId: projectId,
                worktreeId: worktreeId,
                searchQuery: searchQuery,
                fontSize: fontSize
            )

        case .horizontalRule:
            Rectangle()
                .fill(palette.borderSubtle)
                .frame(height: 1)
                .padding(.vertical, SkeinWidgetTokens.space1)

        case .image(_, let alt, let url):
            MarkdownInlineImageView(
                alt: alt,
                url: url,
                hostId: hostId,
                projectId: projectId,
                worktreeId: worktreeId
            )

        case .table(_, let table, let alignments):
            MarkdownTableCardView(table: table, alignments: alignments, fontSize: fontSize)

        case .details(_, let summary, let innerBlocks, let openByDefault):
            MarkdownDetailsView(
                summary: summary,
                blocks: innerBlocks,
                openByDefault: openByDefault,
                hostId: hostId,
                projectId: projectId,
                worktreeId: worktreeId,
                searchQuery: searchQuery,
                fontSize: fontSize
            )

        case .mathBlock(_, let expression):
            ScrollView(.horizontal, showsIndicators: false) {
                Text(expression)
                    .font(.skeinMono(size: max(fontSize - 1, 13)))
                    .foregroundStyle(palette.text)
                    .textSelection(.enabled)
                    .padding(SkeinWidgetTokens.space3)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(palette.surfaceInset)
            .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
            .overlay(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                    .strokeBorder(palette.borderSubtle, lineWidth: 1)
            )
        }
    }

    private func inlineText(_ raw: String, size: CGFloat, weight: Font.Weight, color: Color) -> some View {
        var attributed: AttributedString
        if let parsed = try? AttributedString(
            markdown: raw,
            options: AttributedString.MarkdownParsingOptions(
                interpretedSyntax: .inlineOnlyPreservingWhitespace,
                failurePolicy: .returnPartiallyParsedIfPossible
            )
        ) {
            attributed = parsed
        } else {
            attributed = AttributedString(raw)
        }

        // Apply base and inline-presentation fonts/colors per run via AttributeContainer
        // so outer modifiers never wipe out inline code, bold, italic, or link styling.
        for run in attributed.runs {
            let intent = run.inlinePresentationIntent ?? []
            var container = AttributeContainer()
            if intent.contains(.code) {
                container[AttributeScopes.SwiftUIAttributes.FontAttribute.self] = .skeinMono(size: max(size - 1.5, 12))
                container[AttributeScopes.SwiftUIAttributes.BackgroundColorAttribute.self] = palette.surfaceInset
                container[AttributeScopes.SwiftUIAttributes.ForegroundColorAttribute.self] = run.link != nil ? palette.accent : palette.text
                if run.link != nil {
                    container[AttributeScopes.SwiftUIAttributes.UnderlineStyleAttribute.self] = .single
                }
            } else {
                let effectiveWeight: Font.Weight = intent.contains(.stronglyEmphasized) ? .bold : weight
                var runFont = Font.skein(size: size, weight: effectiveWeight)
                if intent.contains(.emphasized) {
                    runFont = runFont.italic()
                }
                container[AttributeScopes.SwiftUIAttributes.FontAttribute.self] = runFont
                container[AttributeScopes.SwiftUIAttributes.ForegroundColorAttribute.self] = run.link != nil ? palette.accent : color
                if intent.contains(.strikethrough) {
                    container[AttributeScopes.SwiftUIAttributes.StrikethroughStyleAttribute.self] = .single
                }
                if run.link != nil {
                    container[AttributeScopes.SwiftUIAttributes.UnderlineStyleAttribute.self] = .single
                }
            }
            attributed[run.range].mergeAttributes(container)
        }

        let trimmedQuery = searchQuery.trimmingCharacters(in: .whitespacesAndNewlines)
        if !trimmedQuery.isEmpty {
            let lowerText = String(attributed.characters).lowercased()
            let lowerQuery = trimmedQuery.lowercased()
            var searchStart = lowerText.startIndex
            while let found = lowerText.range(of: lowerQuery, range: searchStart..<lowerText.endIndex) {
                if let attrStart = AttributedString.Index(found.lowerBound, within: attributed),
                   let attrEnd = AttributedString.Index(found.upperBound, within: attributed) {
                    var highlight = AttributeContainer()
                    highlight[AttributeScopes.SwiftUIAttributes.BackgroundColorAttribute.self] = palette.badgeWarning.opacity(0.32)
                    attributed[attrStart..<attrEnd].mergeAttributes(highlight)
                }
                searchStart = found.upperBound
            }
        }

        return Text(attributed)
            .tint(palette.accent)
    }
}

@MainActor
private struct MarkdownCarouselView: View {
    let slides: [(alt: String, url: String)]
    let hostId: String
    let projectId: String
    let worktreeId: String

    @Environment(\.skeinPalette) private var palette
    @State private var currentIndex = 0

    var body: some View {
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceTight) {
            TabView(selection: $currentIndex) {
                ForEach(Array(slides.enumerated()), id: \.offset) { idx, slide in
                    MarkdownInlineImageView(
                        alt: slide.alt,
                        url: slide.url,
                        hostId: hostId,
                        projectId: projectId,
                        worktreeId: worktreeId
                    )
                    .padding(SkeinWidgetTokens.space2)
                    .tag(idx)
                }
            }
            .tabViewStyle(.page(indexDisplayMode: slides.count > 1 ? .automatic : .never))
            .frame(height: 260)

            if slides.count > 1 {
                HStack {
                    if currentIndex >= 0 && currentIndex < slides.count, !slides[currentIndex].alt.isEmpty {
                        Text(slides[currentIndex].alt)
                            .font(.skein(size: 11.5))
                            .foregroundStyle(palette.textMuted)
                            .lineLimit(1)
                    }
                    Spacer()
                    Text("\(min(currentIndex + 1, slides.count)) / \(slides.count)")
                        .font(.skeinMono(size: 11, weight: .medium))
                        .monospacedDigit()
                        .foregroundStyle(palette.textMuted)
                }
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .padding(.bottom, SkeinWidgetTokens.space2)
            }
        }
        .background(palette.surfaceInset)
        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
        .overlay(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                .strokeBorder(palette.borderSubtle, lineWidth: 1)
        )
    }
}

@MainActor
private struct MarkdownCodeBlockView: View {
    let language: String
    let code: String

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @State private var copied = false
    @State private var wrapLines = false

    private var trimmedLanguage: String {
        language.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: SkeinWidgetTokens.space1) {
                if !trimmedLanguage.isEmpty {
                    Text(trimmedLanguage)
                        .font(.skeinMono(size: 11, weight: .medium))
                        .foregroundStyle(palette.textMuted)
                }
                Spacer()
                Button {
                    wrapLines.toggle()
                } label: {
                    Image(systemName: wrapLines ? "arrow.turn.down.left" : "text.alignleft")
                        .font(.system(size: 12, weight: .medium))
                        .foregroundStyle(wrapLines ? palette.accent : palette.textMuted)
                        .frame(minWidth: 44, minHeight: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(skeinTr(locale, SkeinStr.markdown_code_toggle_wrap))

                Button {
                    UIPasteboard.general.string = code
                    copied = true
                    store.showToast(title: .key(SkeinStr.thread_copied_code), tone: .success)
                    Task {
                        try? await Task.sleep(nanoseconds: 1_500_000_000)
                        copied = false
                    }
                } label: {
                    HStack(spacing: 4) {
                        Image(systemName: copied ? "checkmark" : "doc.on.doc")
                            .font(.system(size: 11, weight: .medium))
                        Text(skeinTr(locale, copied ? SkeinStr.common_copied : SkeinStr.common_copy))
                            .font(.skein(size: 11, weight: .medium))
                    }
                    .foregroundStyle(copied ? palette.badgeSuccess : palette.textMuted)
                    .padding(.horizontal, SkeinWidgetTokens.space2)
                    .frame(minWidth: 44, minHeight: 44)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
            .padding(.leading, SkeinWidgetTokens.space3)
            .padding(.trailing, SkeinWidgetTokens.space1)
            .background(palette.surface)
            .overlay(alignment: .bottom) {
                Rectangle().fill(palette.borderSubtle).frame(height: 1)
            }

            if wrapLines {
                Text(code)
                    .font(.skeinMono(size: 12.5))
                    .foregroundStyle(palette.text)
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(SkeinWidgetTokens.space3)
            } else {
                ScrollView(.horizontal, showsIndicators: true) {
                    Text(code)
                        .font(.skeinMono(size: 12.5))
                        .foregroundStyle(palette.text)
                        .textSelection(.enabled)
                        .padding(SkeinWidgetTokens.space3)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .background(palette.surfaceInset)
        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
        .overlay(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                .strokeBorder(palette.borderSubtle, lineWidth: 1)
        )
    }
}

@MainActor
private struct MarkdownBlockquoteView: View {
    let alertKind: MarkdownAlertKind?
    let blocks: [MarkdownBlock]
    let hostId: String
    let projectId: String
    let worktreeId: String
    let searchQuery: String
    let fontSize: CGFloat

    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    private var accentColor: Color {
        switch alertKind {
        case .note: return palette.statusInfo
        case .tip: return palette.badgeSuccess
        case .important: return palette.accent
        case .warning: return palette.badgeWarning
        case .caution: return palette.badgeDeletion
        case nil: return palette.borderControl
        }
    }

    private var alertTitleKey: String? {
        switch alertKind {
        case .note: return SkeinStr.markdown_alert_note
        case .tip: return SkeinStr.markdown_alert_tip
        case .important: return SkeinStr.markdown_alert_important
        case .warning: return SkeinStr.markdown_alert_warning
        case .caution: return SkeinStr.markdown_alert_caution
        case nil: return nil
        }
    }

    private var alertSymbol: String {
        switch alertKind {
        case .note: return "info.circle.fill"
        case .tip: return "lightbulb.fill"
        case .important: return "exclamationmark.circle.fill"
        case .warning: return "exclamationmark.triangle.fill"
        case .caution: return "xmark.octagon.fill"
        case nil: return "text.quote"
        }
    }

    var body: some View {
        HStack(alignment: .top, spacing: SkeinWidgetTokens.spaceSnug) {
            RoundedRectangle(cornerRadius: 2)
                .fill(accentColor)
                .frame(width: 3)
            VStack(alignment: .leading, spacing: SkeinWidgetTokens.space1) {
                if let key = alertTitleKey {
                    HStack(spacing: SkeinWidgetTokens.space1) {
                        Image(systemName: alertSymbol)
                            .font(.system(size: 12, weight: .semibold))
                        Text(skeinTr(locale, key))
                            .font(.skein(size: 12, weight: .semibold))
                    }
                    .foregroundStyle(accentColor)
                }
                ForEach(blocks) { child in
                    MarkdownBlockView(
                        block: child,
                        hostId: hostId,
                        projectId: projectId,
                        worktreeId: worktreeId,
                        searchQuery: searchQuery,
                        fontSize: max(fontSize - 0.5, 13),
                        compact: true
                    )
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(.vertical, SkeinWidgetTokens.space1)
        .padding(.horizontal, SkeinWidgetTokens.space2)
        .background(alertKind != nil ? accentColor.opacity(0.08) : palette.surfaceInset.opacity(0.5))
        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
    }
}

@MainActor
private struct MarkdownDetailsView: View {
    let summary: String
    let blocks: [MarkdownBlock]
    let openByDefault: Bool
    let hostId: String
    let projectId: String
    let worktreeId: String
    let searchQuery: String
    let fontSize: CGFloat

    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @State private var expanded: Bool

    init(summary: String, blocks: [MarkdownBlock], openByDefault: Bool, hostId: String, projectId: String, worktreeId: String, searchQuery: String, fontSize: CGFloat) {
        self.summary = summary
        self.blocks = blocks
        self.openByDefault = openByDefault
        self.hostId = hostId
        self.projectId = projectId
        self.worktreeId = worktreeId
        self.searchQuery = searchQuery
        self.fontSize = fontSize
        _expanded = State(initialValue: openByDefault)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space1) {
            Button {
                expanded.toggle()
            } label: {
                HStack(spacing: SkeinWidgetTokens.space2) {
                    Image(systemName: expanded ? "chevron.down" : "chevron.right")
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(palette.textMuted)
                    Text(summary.isEmpty ? skeinTr(locale, SkeinStr.approval_details_show) : summary)
                        .font(.skein(size: max(fontSize - 1, 13), weight: .semibold))
                        .foregroundStyle(palette.text)
                    Spacer()
                }
                .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if expanded {
                VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                    ForEach(blocks) { child in
                        MarkdownBlockView(
                            block: child,
                            hostId: hostId,
                            projectId: projectId,
                            worktreeId: worktreeId,
                            searchQuery: searchQuery,
                            fontSize: fontSize,
                            compact: true
                        )
                    }
                }
                .padding(.leading, SkeinWidgetTokens.space3)
                .padding(.bottom, SkeinWidgetTokens.space2)
            }
        }
        .padding(.horizontal, SkeinWidgetTokens.space3)
        .background(palette.surfaceInset)
        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
        .overlay(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                .strokeBorder(palette.borderSubtle, lineWidth: 1)
        )
    }
}

@MainActor
private struct MarkdownTableCardView: View {
    let table: MarkdownTableDto
    let alignments: [MarkdownTableAlignment]
    let fontSize: CGFloat

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @State private var csvShareURL: URL?
    @State private var showShareSheet = false
    @State private var showExpandedSheet = false

    private func cellAlignment(col: Int) -> Alignment {
        guard col < alignments.count else { return .leading }
        switch alignments[col] {
        case .leading: return .leading
        case .center: return .center
        case .trailing: return .trailing
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: SkeinWidgetTokens.space2) {
                Image(systemName: "tablecells")
                    .font(.system(size: 12, weight: .medium))
                    .foregroundStyle(palette.textMuted)
                Text("\(table.rows.count) × \(table.headers.count)")
                    .font(.skeinMono(size: 11))
                    .foregroundStyle(palette.textMuted)
                Spacer()
                Button {
                    let tsv = formatMarkdownTableTSV(table)
                    UIPasteboard.general.string = tsv
                    store.showToast(title: .key(SkeinStr.table_action_copied_excel), tone: .success)
                } label: {
                    HStack(spacing: 4) {
                        Image(systemName: "doc.on.clipboard")
                            .font(.system(size: 11))
                        Text(skeinTr(locale, SkeinStr.table_action_copy_excel))
                            .font(.skein(size: 11, weight: .medium))
                    }
                    .foregroundStyle(palette.textMuted)
                    .padding(.horizontal, SkeinWidgetTokens.space2)
                    .frame(minWidth: 44, minHeight: 44)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)

                Button {
                    let csv = formatMarkdownTableCSV(table)
                    let tempURL = FileManager.default.temporaryDirectory
                        .appendingPathComponent("skein-table-\(table.index + 1).csv")
                    do {
                        try csv.write(to: tempURL, atomically: true, encoding: .utf8)
                        csvShareURL = tempURL
                        showShareSheet = true
                    } catch {
                        store.showToast(title: .key(SkeinStr.file_share_failed), tone: .danger)
                    }
                } label: {
                    HStack(spacing: 4) {
                        Image(systemName: "square.and.arrow.up")
                            .font(.system(size: 11))
                        Text(skeinTr(locale, SkeinStr.table_action_share_csv))
                            .font(.skein(size: 11, weight: .medium))
                    }
                    .foregroundStyle(palette.textMuted)
                    .padding(.horizontal, SkeinWidgetTokens.space2)
                    .frame(minWidth: 44, minHeight: 44)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)

                Button {
                    showExpandedSheet = true
                } label: {
                    Image(systemName: "arrow.up.left.and.arrow.down.right")
                        .font(.system(size: 11))
                        .foregroundStyle(palette.textMuted)
                        .frame(minWidth: 44, minHeight: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(skeinTr(locale, SkeinStr.table_action_expand))
            }
            .padding(.horizontal, SkeinWidgetTokens.space2)
            .background(palette.surface)
            .overlay(alignment: .bottom) {
                Rectangle().fill(palette.borderSubtle).frame(height: 1)
            }

            tableGridContent
        }
        .background(palette.surfaceInset)
        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
        .overlay(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                .strokeBorder(palette.borderSubtle, lineWidth: 1)
        )
        .sheet(isPresented: $showShareSheet) {
            if let url = csvShareURL {
                SkeinActivityShareSheet(activityItems: [url])
                    .presentationDetents([.medium, .large])
            }
        }
        .sheet(isPresented: $showExpandedSheet) {
            NavigationStack {
                ScrollView([.horizontal, .vertical]) {
                    tableGridContent
                        .padding(SkeinWidgetTokens.space3)
                }
                .background(palette.background)
                .navigationTitle(skeinTr(locale, SkeinStr.table_preview_title))
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .topBarTrailing) {
                        Button {
                            showExpandedSheet = false
                        } label: {
                            Text(skeinTr(locale, SkeinStr.common_close))
                                .foregroundStyle(palette.accent)
                                .frame(minWidth: 44, minHeight: 44)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
            .presentationDetents([.large])
        }
    }

    private var tableGridContent: some View {
        ScrollView(.horizontal, showsIndicators: true) {
            VStack(alignment: .leading, spacing: 0) {
                HStack(spacing: 0) {
                    ForEach(Array(table.headers.enumerated()), id: \.offset) { col, header in
                        Text(header)
                            .font(.skein(size: max(fontSize - 2, 12), weight: .semibold))
                            .foregroundStyle(palette.text)
                            .frame(minWidth: 88, maxWidth: 260, alignment: cellAlignment(col: col))
                            .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
                            .padding(.vertical, SkeinWidgetTokens.space2)
                            .background(palette.surfaceHover.opacity(0.65))
                    }
                }
                Rectangle().fill(palette.borderSubtle).frame(height: 1)
                ForEach(Array(table.rows.enumerated()), id: \.offset) { rowIdx, row in
                    HStack(spacing: 0) {
                        ForEach(Array(row.enumerated()), id: \.offset) { col, cell in
                            Text(cell)
                                .font(.skein(size: max(fontSize - 2.5, 12)))
                                .foregroundStyle(palette.text)
                                .textSelection(.enabled)
                                .frame(minWidth: 88, maxWidth: 260, alignment: cellAlignment(col: col))
                                .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
                                .padding(.vertical, SkeinWidgetTokens.spaceTight)
                        }
                    }
                    .background(rowIdx.isMultiple(of: 2) ? Color.clear : palette.surface.opacity(0.45))
                    if rowIdx < table.rows.count - 1 {
                        Rectangle().fill(palette.borderSubtle.opacity(0.5)).frame(height: 0.5)
                    }
                }
            }
        }
    }
}

@MainActor
private struct MarkdownInlineImageView: View {
    let alt: String
    let url: String
    let hostId: String
    let projectId: String
    let worktreeId: String

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @State private var loadedImage: UIImage?
    @State private var failed = false
    @State private var showZoom = false

    private var isRemoteURL: Bool {
        let lower = url.lowercased()
        return lower.hasPrefix("http://") || lower.hasPrefix("https://")
    }

    var body: some View {
        Group {
            if let img = loadedImage {
                Button {
                    showZoom = true
                } label: {
                    Image(uiImage: img)
                        .resizable()
                        .scaledToFit()
                        .frame(maxWidth: .infinity, minHeight: 44, maxHeight: 300, alignment: .leading)
                        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        .overlay(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                                .strokeBorder(palette.borderSubtle, lineWidth: 1)
                        )
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .sheet(isPresented: $showZoom) {
                    MarkdownImageZoomSheet(image: img, title: alt)
                        .presentationDetents([.large])
                }
            } else if isRemoteURL, let remoteURL = URL(string: url) {
                AsyncImage(url: remoteURL) { phase in
                    switch phase {
                    case .success(let image):
                        image
                            .resizable()
                            .scaledToFit()
                            .frame(maxWidth: .infinity, maxHeight: 300, alignment: .leading)
                            .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                    case .failure:
                        fallbackChip
                    default:
                        ProgressView()
                            .tint(palette.textMuted)
                            .frame(height: 80)
                    }
                }
            } else if failed {
                fallbackChip
            } else {
                HStack(spacing: SkeinWidgetTokens.space2) {
                    ProgressView()
                        .scaleEffect(0.8)
                        .tint(palette.textMuted)
                    Text(alt.isEmpty ? url : alt)
                        .font(.skein(size: 12))
                        .foregroundStyle(palette.textMuted)
                        .lineLimit(1)
                }
                .padding(SkeinWidgetTokens.space3)
                .background(palette.surfaceInset)
                .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
            }
        }
        .task(id: "\(hostId)|\(projectId)|\(worktreeId)|\(url)") {
            guard !isRemoteURL else { return }
            if url.lowercased().hasPrefix("data:image/") {
                if let decoded = WorkspaceImageLoader.decodeInlineBase64Image(url) {
                    loadedImage = decoded
                } else {
                    failed = true
                }
                return
            }
            if let img = await WorkspaceImageLoader.shared.loadImage(
                client: store.client,
                hostId: hostId,
                projectId: projectId,
                worktreeId: worktreeId,
                path: url
            ) {
                loadedImage = img
            } else {
                failed = true
            }
        }
    }

    private var fallbackChip: some View {
        HStack(spacing: SkeinWidgetTokens.space2) {
            Image(systemName: "photo")
                .font(.system(size: 13))
                .foregroundStyle(palette.textMuted)
            Text(alt.isEmpty ? (url as NSString).lastPathComponent : alt)
                .font(.skein(size: 12))
                .foregroundStyle(palette.textMuted)
                .lineLimit(1)
        }
        .padding(.horizontal, SkeinWidgetTokens.space3)
        .padding(.vertical, SkeinWidgetTokens.space2)
        .background(palette.surfaceInset)
        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
        .overlay(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD)
                .strokeBorder(palette.borderSubtle, lineWidth: 1)
        )
    }
}
