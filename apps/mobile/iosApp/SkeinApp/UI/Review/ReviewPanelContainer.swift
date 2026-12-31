import Foundation
import SwiftUI
#if canImport(UIKit)
import UIKit
#endif

// MARK: - Shared Review Download Errors & Notifications

public struct WorkspaceFileTooLargeError: Error, Sendable {
    public let limitBytes: Int64

    public init(limitBytes: Int64) {
        self.limitBytes = limitBytes
    }
}

public struct WorkspaceFileIncompleteError: Error, Sendable {
    public let expectedBytes: Int64
    public let loadedBytes: Int64

    public init(expectedBytes: Int64, loadedBytes: Int64) {
        self.expectedBytes = expectedBytes
        self.loadedBytes = loadedBytes
    }
}

extension Notification.Name {
    /// Carries `userInfo["diff"]` (`DiffUpdatedPayload`) and `userInfo["worktreeId"]` (`String`)
    /// whenever a review pane refreshes or merges worktree state so cached panes stay in sync.
    static let skeinReviewDiffUpdated = Notification.Name("io.github.xinghe98.skein.reviewDiffUpdated")
}

func isMethodUnsupportedError(_ err: Error) -> Bool {
    func matches(code: String, message: String) -> Bool {
        let lowerMsg = message.lowercased()
        let lowerCode = code.lowercased()
        return code == ProtocolConstants.errMethodNotFound ||
            code.contains("-32601") ||
            lowerCode == "-32601" ||
            message.contains("ERR_METHOD_NOT_FOUND") ||
            lowerMsg.contains("unknown rpc method") ||
            lowerMsg.contains("method not found")
    }

    if let bridgeErr = err as? IosSkeinBridgeError {
        switch bridgeErr {
        case .rpc(let code, let message, _):
            if matches(code: code, message: message) { return true }
        case .remote(let message):
            if matches(code: "", message: message) { return true }
        default:
            break
        }
    }
    let desc = err.localizedDescription
    return matches(code: "", message: desc)
}

@MainActor
func reviewShowExportErrorToast(store: SkeinAppStore, error: Error) {
    if let tooLarge = error as? WorkspaceFileTooLargeError {
        let mb = max(1, Int(tooLarge.limitBytes / (1024 * 1024)))
        store.showToast(title: .key(SkeinStr.composer_attachment_too_large, ["\(mb)"]), tone: .danger)
    } else if error is WorkspaceFileIncompleteError {
        store.showToast(title: .key(SkeinStr.composer_attachment_read_failed), tone: .danger)
    } else {
        store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
    }
}

func reviewLocalizedDownloadError(_ error: Error, locale: String) -> String {
    if let tooLarge = error as? WorkspaceFileTooLargeError {
        let mb = max(1, Int(tooLarge.limitBytes / (1024 * 1024)))
        return skeinTr(locale, SkeinStr.composer_attachment_too_large, mb)
    }
    if error is WorkspaceFileIncompleteError {
        return skeinTr(locale, SkeinStr.composer_attachment_read_failed)
    }
    return SkeinErrorLocalizer.fromError(error).resolve(localeTag: locale)
}

/// Reads up to `maxBytes` for inline preview without throwing on size overflow.
/// Returns loaded bytes plus whether the file was fully read to EOF and the last chunk metadata.
func reviewReadWorkspacePreviewBytes(
    store: SkeinAppStore,
    hostId: String,
    projectId: String,
    worktreeId: String,
    filePath: String,
    maxBytes: Int64,
    chunkSize: Int = 65_536
) async throws -> (data: Data, reachedEOF: Bool, meta: WorkspaceReadFileResult) {
    var offset: Int64 = 0
    var collected = Data()
    var lastMeta = WorkspaceReadFileResult(path: filePath)

    while true {
        try Task.checkCancellation()
        let reqMax = max(1, Int(min(Int64(chunkSize), maxBytes - offset)))
        let chunk = try await store.client.readWorkspaceFileChunk(
            hostId: hostId,
            projectId: projectId,
            worktreeId: worktreeId,
            filePath: filePath,
            offset: offset,
            maxBytes: reqMax
        )
        lastMeta = chunk
        let decoded: Data
        if chunk.dataBase64.isEmpty {
            decoded = Data()
        } else if let d = Data(base64Encoded: chunk.dataBase64) {
            decoded = d
        } else {
            throw WorkspaceFileIncompleteError(expectedBytes: max(chunk.sizeBytes, offset), loadedBytes: offset)
        }
        if decoded.isEmpty {
            let complete = chunk.eof && (chunk.sizeBytes <= 0 || offset >= chunk.sizeBytes)
            return (collected, complete, lastMeta)
        }
        collected.append(decoded)
        offset += Int64(decoded.count)
        if chunk.eof {
            let expected = chunk.sizeBytes
            let complete = expected <= 0 || offset >= expected
            return (collected, complete, lastMeta)
        }
        if offset >= maxBytes {
            return (collected, false, lastMeta)
        }
    }
}

// MARK: - Review Panel Container

@MainActor
public struct ReviewPanelContainer: View {
    public let session: Session
    public let project: Project?
    public let worktree: WorktreeInfo?
    public let activeTab: ReviewTab

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    @State private var selectedTab: ReviewTab
    @State private var selectedDiffFilePath: String?
    @State private var pendingAnnotations: [InlineAnnotation] = []
    @State private var loadedDiff: DiffUpdatedPayload?
    @State private var artifactsResult: WorkspaceArtifactsResult?
    @State private var parsedPatchFileCount: Int = 0
    @State private var countedPatchKey: String = ""

    public init(
        session: Session,
        project: Project?,
        worktree: WorktreeInfo?,
        activeTab: ReviewTab
    ) {
        self.session = session
        self.project = project
        self.worktree = worktree
        self.activeTab = activeTab
        self._selectedTab = State(initialValue: activeTab == .chat ? ((project?.isGit ?? true) ? .diff : .artifacts) : activeTab)
    }

    private var isGitProject: Bool {
        project?.isGit ?? true
    }

    private var visibleTabs: [ReviewTab] {
        if isGitProject {
            return [.diff, .files, .artifacts, .plan]
        }
        return [.artifacts, .files, .plan]
    }

    private var resolvedTab: ReviewTab {
        if visibleTabs.contains(selectedTab) {
            return selectedTab
        }
        return visibleTabs.first ?? .artifacts
    }

    private var resolvedHostId: String {
        store.reviewResolveHostId(session.hostId)
    }

    private var resolvedWorktreeId: String {
        let fromWorktree = worktree?.id.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if !fromWorktree.isEmpty { return fromWorktree }
        return session.worktreeId
    }

    private var effectiveDiff: DiffUpdatedPayload? {
        loadedDiff ?? store.reviewDiff(for: session, worktree: worktree)
    }

    private var changedFilesCount: Int {
        if let files = effectiveDiff?.files, !files.isEmpty {
            return files.count
        }
        guard effectiveDiff?.patch.isEmpty == false else { return 0 }
        return parsedPatchFileCount
    }

    private var filesCountTaskKey: String {
        let patch = effectiveDiff?.patch ?? ""
        let explicitFilesCount = effectiveDiff?.files.count ?? 0
        return "\(resolvedWorktreeId)|\(explicitFilesCount)|\(patch.utf8.count)|\(patch.hashValue)"
    }

    private var artifactsCount: Int {
        artifactsResult?.artifacts.count ?? 0
    }

    private var planSteps: [PlanStep] {
        store.snapshot.plans[session.id] ?? []
    }

    private var planDoneCount: Int {
        planSteps.filter { $0.status == ProtocolConstants.planDone }.count
    }

    public var body: some View {
        VStack(spacing: 0) {
            tabBar
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .padding(.vertical, SkeinWidgetTokens.space1)

            Group {
                switch resolvedTab {
                case .diff:
                    DiffReviewPane(
                        session: session,
                        project: project,
                        worktree: worktree,
                        selectedFilePath: $selectedDiffFilePath,
                        pendingAnnotations: $pendingAnnotations,
                        loadedDiff: $loadedDiff
                    )
                case .files:
                    FilesTreePane(
                        session: session,
                        project: project,
                        worktree: worktree,
                        onOpenFileInDiff: { path in
                            selectedDiffFilePath = path
                            if visibleTabs.contains(.diff) {
                                store.activeReviewTab = .diff
                                withAnimation(SkeinMotion.fast(reduceMotion: reduceMotion)) {
                                    selectedTab = .diff
                                }
                            }
                        },
                        diffPayload: effectiveDiff,
                        pendingAnnotations: pendingAnnotations
                    )
                case .artifacts:
                    ArtifactsPane(
                        session: session,
                        project: project,
                        worktree: worktree,
                        cachedResult: $artifactsResult
                    )
                case .plan:
                    EditablePlanPane(
                        session: session,
                        project: project,
                        worktree: worktree
                    )
                case .chat:
                    DiffReviewPane(
                        session: session,
                        project: project,
                        worktree: worktree,
                        selectedFilePath: $selectedDiffFilePath,
                        pendingAnnotations: $pendingAnnotations,
                        loadedDiff: $loadedDiff
                    )
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
        .background(store.insetCards ? palette.surface : palette.background)
        .clipShape(RoundedRectangle(cornerRadius: store.insetCards ? SkeinWidgetTokens.radiusXL : 0, style: .continuous))
        .overlay {
            if store.insetCards {
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                    .strokeBorder(palette.borderSubtle, lineWidth: SkeinWidgetTokens.borderResting)
            }
        }
        .onChange(of: activeTab) { next in
            if next != .chat && visibleTabs.contains(next) {
                selectedTab = next
            }
        }
        .onChange(of: session.id) { _ in
            selectedDiffFilePath = nil
            pendingAnnotations = []
            loadedDiff = nil
            artifactsResult = nil
            parsedPatchFileCount = 0
            countedPatchKey = ""
            let defaultTab: ReviewTab = isGitProject ? .diff : .artifacts
            selectedTab = (activeTab != .chat && visibleTabs.contains(activeTab)) ? activeTab : defaultTab
        }
        .task(id: "\(session.id)|\(resolvedHostId)|\(resolvedWorktreeId)") {
            await preloadSummaryMetadata()
        }
        .task(id: filesCountTaskKey) {
            await updateParsedPatchFileCount()
        }
        .onChange(of: store.reviewDiff(for: session, worktree: worktree)) { nextSnapshotDiff in
            if let nextSnapshotDiff {
                loadedDiff = nextSnapshotDiff
            }
        }
        .onReceive(NotificationCenter.default.publisher(for: .skeinReviewDiffUpdated)) { note in
            let payload = note.userInfo?["diff"] as? DiffUpdatedPayload
            let noteWt = (note.userInfo?["worktreeId"] as? String) ?? payload?.worktreeId ?? ""
            if noteWt.isEmpty || resolvedWorktreeId.isEmpty || noteWt == resolvedWorktreeId {
                loadedDiff = payload
            }
        }
    }

    private func updateParsedPatchFileCount() async {
        guard let patch = effectiveDiff?.patch, !patch.isEmpty, (effectiveDiff?.files.isEmpty ?? true) else {
            parsedPatchFileCount = 0
            countedPatchKey = filesCountTaskKey
            return
        }
        let key = filesCountTaskKey
        if countedPatchKey == key { return }
        let snapshotPatch = patch
        let count = await Task.detached(priority: .utility) {
            parseUnifiedPatch(snapshotPatch).count
        }.value
        guard filesCountTaskKey == key else { return }
        parsedPatchFileCount = count
        countedPatchKey = key
    }

    private var tabBar: some View {
        HStack(spacing: SkeinWidgetTokens.spaceHair) {
            ForEach(visibleTabs) { tab in
                let isSelected = (resolvedTab == tab)
                let label = tabTitle(tab)
                let badge = tabBadgeCount(tab)
                Button {
                    store.activeReviewTab = tab
                    withAnimation(SkeinMotion.fast(reduceMotion: reduceMotion)) {
                        selectedTab = tab
                    }
                } label: {
                    HStack(spacing: SkeinWidgetTokens.space1) {
                        Text(label)
                            .font(.skein(size: 12, weight: isSelected ? .semibold : .medium))
                            .foregroundStyle(isSelected ? palette.text : palette.textMuted)
                            .lineLimit(1)
                            .minimumScaleFactor(0.85)
                        if badge > 0 {
                            Text("\(badge)")
                                .font(.skeinMono(size: 10, weight: .semibold))
                                .foregroundStyle(isSelected ? palette.accentText : palette.textMuted)
                                .padding(.horizontal, 5)
                                .padding(.vertical, 1)
                                .background(
                                    Capsule().fill(isSelected ? palette.activeControlTint : palette.surfaceHover)
                                )
                        }
                    }
                    .frame(maxWidth: .infinity, minHeight: 36)
                    .background(
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD, style: .continuous)
                            .fill(isSelected ? palette.surface : Color.clear)
                    )
                    .frame(minWidth: 44, minHeight: 44)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
        .padding(3)
        .background(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                .fill(palette.surfaceInset)
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                        .strokeBorder(palette.borderSubtle, lineWidth: SkeinWidgetTokens.borderResting)
                )
        )
    }

    private func tabTitle(_ tab: ReviewTab) -> String {
        switch tab {
        case .diff:
            return skeinTr(locale, SkeinStr.thread_tab_diff)
        case .files:
            return skeinTr(locale, SkeinStr.thread_tab_files)
        case .artifacts:
            return skeinTr(locale, SkeinStr.thread_tab_artifacts)
        case .plan:
            let base = skeinTr(locale, SkeinStr.thread_tab_plan)
            if !planSteps.isEmpty {
                return "\(base) \(planDoneCount)/\(planSteps.count)"
            }
            return base
        case .chat:
            return skeinTr(locale, SkeinStr.thread_tab_chat)
        }
    }

    private func tabBadgeCount(_ tab: ReviewTab) -> Int {
        switch tab {
        case .diff: return pendingAnnotations.count
        case .files: return changedFilesCount
        case .artifacts: return artifactsCount
        case .plan, .chat: return 0
        }
    }

    private func preloadSummaryMetadata() async {
        let hostId = resolvedHostId
        let wtId = resolvedWorktreeId
        guard !hostId.isEmpty else { return }
        if artifactsResult == nil && (!session.projectId.isEmpty || !wtId.isEmpty) {
            if let res = try? await store.client.listWorkspaceArtifacts(
                hostId: hostId,
                projectId: session.projectId,
                worktreeId: wtId,
                query: "",
                category: "",
                limit: 200
            ) {
                artifactsResult = res
            }
        }
    }
}

// MARK: - SkeinAppStore Review Helpers

extension SkeinAppStore {
    func reviewResolveHostId(_ raw: String) -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        if !trimmed.isEmpty { return trimmed }
        return snapshot.hosts.first(where: \.isLive)?.host.id ?? snapshot.hosts.first?.host.id ?? ""
    }

    func reviewDiff(for session: Session, worktree: WorktreeInfo?) -> DiffUpdatedPayload? {
        if let wtId = worktree?.id, !wtId.isEmpty, let diff = snapshot.diffForWorktree(wtId) {
            return diff
        }
        if !session.worktreeId.isEmpty, let diff = snapshot.diffForWorktree(session.worktreeId) {
            return diff
        }
        return nil
    }

    func reviewDownloadWorkspaceFile(
        hostId: String,
        projectId: String,
        worktreeId: String,
        filePath: String,
        chunkSize: Int = 65_536,
        maxBytes: Int64 = 50 * 1024 * 1024
    ) async throws -> (meta: WorkspaceReadFileResult, data: Data) {
        let limit = maxBytes > 0 ? maxBytes : 50 * 1024 * 1024
        let pageSize = max(1, chunkSize)
        var offset: Int64 = 0
        var collected = Data()
        var lastMeta = WorkspaceReadFileResult(path: filePath)

        while true {
            try Task.checkCancellation()
            let chunk = try await client.readWorkspaceFileChunk(
                hostId: hostId,
                projectId: projectId,
                worktreeId: worktreeId,
                filePath: filePath,
                offset: offset,
                maxBytes: pageSize
            )
            lastMeta = chunk
            if chunk.sizeBytes > limit {
                throw WorkspaceFileTooLargeError(limitBytes: limit)
            }
            let decoded: Data
            if chunk.dataBase64.isEmpty {
                decoded = Data()
            } else if let d = Data(base64Encoded: chunk.dataBase64) {
                decoded = d
            } else {
                throw WorkspaceFileIncompleteError(
                    expectedBytes: max(chunk.sizeBytes, offset),
                    loadedBytes: offset
                )
            }

            if decoded.isEmpty {
                if chunk.eof {
                    let expected = chunk.sizeBytes
                    if expected > 0 && offset < expected {
                        throw WorkspaceFileIncompleteError(expectedBytes: expected, loadedBytes: offset)
                    }
                    return (lastMeta, collected)
                }
                throw WorkspaceFileIncompleteError(
                    expectedBytes: max(chunk.sizeBytes, offset),
                    loadedBytes: offset
                )
            }

            if offset + Int64(decoded.count) > limit {
                throw WorkspaceFileTooLargeError(limitBytes: limit)
            }

            collected.append(decoded)
            offset += Int64(decoded.count)

            if chunk.eof {
                if chunk.sizeBytes > 0 && offset < chunk.sizeBytes {
                    throw WorkspaceFileIncompleteError(expectedBytes: chunk.sizeBytes, loadedBytes: offset)
                }
                return (lastMeta, collected)
            }

            if offset >= limit {
                throw WorkspaceFileTooLargeError(limitBytes: limit)
            }
        }
    }
}

// MARK: - Review Shared Helpers

func reviewFileExtensionLower(_ path: String) -> String {
    let base = reviewFileBasename(path)
    return (base as NSString).pathExtension.lowercased()
}

func reviewIsSpreadsheetExtension(_ path: String) -> Bool {
    let ext = reviewFileExtensionLower(path)
    return ["xlsx", "xlsm", "xls", "csv", "tsv", "ods"].contains(ext)
}

func reviewUsesRasterImagePreview(_ path: String) -> Bool {
    reviewIsImageExtension(path) && reviewFileExtensionLower(path) != "svg"
}

func reviewSupportsWorkspaceTablePreview(_ path: String) -> Bool {
    let ext = reviewFileExtensionLower(path)
    return ["xlsx", "xlsm", "csv", "tsv", "docx", "md", "markdown", "mdx", "txt"].contains(ext)
}

func reviewIsSpreadsheetTableExtension(_ path: String) -> Bool {
    let ext = reviewFileExtensionLower(path)
    return ["xlsx", "xlsm", "csv", "tsv"].contains(ext)
}

func reviewIsKnownBinaryExtension(_ path: String) -> Bool {
    let ext = reviewFileExtensionLower(path)
    return [
        "pdf", "zip", "tar", "gz", "tgz", "bz2", "xz", "7z", "rar",
        "dmg", "pkg", "apk", "ipa", "aar", "jar", "war", "class",
        "o", "a", "so", "dylib", "dll", "exe", "wasm", "bin", "dat",
        "sqlite", "sqlite3", "db", "ttf", "otf", "woff", "woff2",
        "mp3", "mp4", "m4a", "mov", "avi", "mkv", "wav", "flac", "ogg",
        "doc", "docx", "xls", "xlsx", "xlsm", "ppt", "pptx", "odt", "ods", "odp",
        "psd", "ai", "sketch", "fig", "ico", "icns",
        "png", "jpg", "jpeg", "gif", "webp", "bmp", "heic", "tiff"
    ].contains(ext)
}

func reviewDecodeUTF8Preview(_ data: Data, truncated: Bool) -> String? {
    if data.isEmpty { return "" }
    if let exact = String(data: data, encoding: .utf8) {
        return exact
    }
    guard truncated else { return nil }
    let maxDrop = min(3, data.count)
    for drop in 1...maxDrop {
        let sliced = data.prefix(data.count - drop)
        if let decoded = String(data: sliced, encoding: .utf8) {
            return decoded
        }
    }
    return nil
}

func reviewLooksLikeBinaryData(_ data: Data, mimeType: String = "", path: String = "", truncated: Bool = false) -> Bool {
    if data.prefix(8192).contains(0) { return true }
    if !path.isEmpty && reviewIsKnownBinaryExtension(path) && !reviewIsSpreadsheetExtension(path) && reviewFileExtensionLower(path) != "svg" {
        return true
    }
    let mime = mimeType.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    if !mime.isEmpty && mime != "application/octet-stream" {
        let isTextMime = mime.hasPrefix("text/") ||
            mime.contains("json") ||
            mime.contains("xml") ||
            mime.contains("svg") ||
            mime.contains("javascript") ||
            mime.contains("ecmascript") ||
            mime.contains("typescript") ||
            mime.contains("yaml") ||
            mime.contains("toml") ||
            mime.contains("sql") ||
            mime.contains("graphql") ||
            mime.contains("csv") ||
            mime.contains("markdown") ||
            mime.contains("xhtml") ||
            mime.contains("x-sh") ||
            mime.contains("shellscript") ||
            mime.contains("x-python") ||
            mime.contains("x-ruby") ||
            mime.contains("x-perl") ||
            mime.contains("x-php") ||
            mime.contains("x-diff") ||
            mime.contains("x-patch")
        if !isTextMime {
            return true
        }
    }
    if !data.isEmpty && reviewDecodeUTF8Preview(data, truncated: truncated) == nil {
        return true
    }
    return false
}

func reviewArtifactCategoryLabel(_ category: String, locale: String) -> String {
    switch category.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
    case ProtocolConstants.artifactCategorySpreadsheet: return skeinTr(locale, SkeinStr.artifacts_category_spreadsheet)
    case ProtocolConstants.artifactCategoryDocument: return skeinTr(locale, SkeinStr.artifacts_category_document)
    case ProtocolConstants.artifactCategoryPresentation: return skeinTr(locale, SkeinStr.artifacts_category_presentation)
    case ProtocolConstants.artifactCategoryPdf: return skeinTr(locale, SkeinStr.artifacts_category_pdf)
    case ProtocolConstants.artifactCategoryImage: return skeinTr(locale, SkeinStr.artifacts_category_image)
    case ProtocolConstants.artifactCategoryData: return skeinTr(locale, SkeinStr.artifacts_category_data)
    case ProtocolConstants.artifactCategoryCode: return skeinTr(locale, SkeinStr.artifacts_category_code)
    default: return skeinTr(locale, SkeinStr.artifacts_category_other)
    }
}

func reviewIsImageExtension(_ path: String) -> Bool {
    let ext = reviewFileExtensionLower(path)
    return ["png", "jpg", "jpeg", "gif", "webp", "bmp", "heic", "tiff", "svg"].contains(ext)
}

func reviewIsDocumentPreviewExtension(_ path: String) -> Bool {
    let ext = reviewFileExtensionLower(path)
    return ["docx", "doc", "md", "markdown", "mdx", "txt", "json", "yaml", "yml", "xml", "log", "rtf"].contains(ext)
}

func reviewIsOfficeDeliverableExtension(_ path: String) -> Bool {
    let ext = reviewFileExtensionLower(path)
    return ["xlsx", "xlsm", "xls", "csv", "tsv", "docx", "doc", "pptx", "ppt", "pdf", "ods", "odt", "odp"].contains(ext)
}

func reviewGuessMimeType(for path: String) -> String {
    switch reviewFileExtensionLower(path) {
    case "xlsx": return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
    case "xlsm": return "application/vnd.ms-excel.sheet.macroEnabled.12"
    case "xls": return "application/vnd.ms-excel"
    case "csv": return "text/csv"
    case "tsv": return "text/tab-separated-values"
    case "docx": return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
    case "doc": return "application/msword"
    case "pptx": return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
    case "ppt": return "application/vnd.ms-powerpoint"
    case "pdf": return "application/pdf"
    case "png": return "image/png"
    case "jpg", "jpeg": return "image/jpeg"
    case "gif": return "image/gif"
    case "webp": return "image/webp"
    case "svg": return "image/svg+xml"
    case "md", "markdown": return "text/markdown"
    case "json": return "application/json"
    case "txt", "log": return "text/plain"
    default: return "application/octet-stream"
    }
}

func reviewFormatFileSize(_ bytes: Int64) -> String {
    guard bytes > 0 else { return "0 B" }
    let kb = Double(bytes) / 1024.0
    if kb < 1.0 { return "\(bytes) B" }
    let mb = kb / 1024.0
    if mb < 1.0 { return String(format: "%.1f KB", kb) }
    let gb = mb / 1024.0
    if gb < 1.0 { return String(format: "%.1f MB", mb) }
    return String(format: "%.2f GB", gb)
}

func reviewFileBasename(_ path: String) -> String {
    let norm = path.replacingOccurrences(of: "\\", with: "/").trimmingCharacters(in: CharacterSet(charactersIn: "/"))
    guard let idx = norm.lastIndex(of: "/") else { return norm }
    return String(norm[norm.index(after: idx)...])
}

func reviewFileDirectory(_ path: String) -> String {
    let norm = path.replacingOccurrences(of: "\\", with: "/").trimmingCharacters(in: CharacterSet(charactersIn: "/"))
    guard let idx = norm.lastIndex(of: "/") else { return "" }
    return String(norm[..<idx])
}

func reviewTruncatePathMiddle(_ path: String, maxChars: Int) -> String {
    guard path.count > maxChars, maxChars >= 8 else { return path }
    let keep = (maxChars - 1) / 2
    return "\(path.prefix(keep))…\(path.suffix(maxChars - 1 - keep))"
}

func reviewImportanceLabel(_ importance: String, locale: String) -> String {
    switch importance {
    case ProtocolConstants.diffImportanceCore:
        return skeinTr(locale, SkeinStr.diff_tier_core)
    case ProtocolConstants.diffImportanceMuted:
        return skeinTr(locale, SkeinStr.diff_tier_muted)
    default:
        return skeinTr(locale, SkeinStr.diff_tier_supporting)
    }
}

func reviewImportanceColor(_ importance: String, palette: SkeinWidgetPalette) -> Color {
    switch importance {
    case ProtocolConstants.diffImportanceCore:
        return palette.accent
    case ProtocolConstants.diffImportanceMuted:
        return palette.textMuted
    default:
        return palette.statusInfo
    }
}

func buildSingleHunkUnifiedPatch(file: ParsedDiffFile, hunk: ParsedDiffHunk) -> String {
    var out: [String] = []
    let oldPath = file.oldPath.isEmpty ? file.path : file.oldPath
    let newPath = file.newPath.isEmpty ? file.path : file.newPath
    let minusHeader = file.status == "A" ? "/dev/null" : "a/\(oldPath)"
    let plusHeader = file.status == "D" ? "/dev/null" : "b/\(newPath)"

    if !file.headers.isEmpty {
        var sawMinus = false
        var sawPlus = false
        for h in file.headers {
            if h.hasPrefix("--- ") { sawMinus = true }
            if h.hasPrefix("+++ ") { sawPlus = true }
            out.append(h)
        }
        if !sawMinus { out.append("--- \(minusHeader)") }
        if !sawPlus { out.append("+++ \(plusHeader)") }
    } else {
        out.append("diff --git a/\(oldPath) b/\(newPath)")
        out.append("--- \(minusHeader)")
        out.append("+++ \(plusHeader)")
    }

    let header = hunk.header.isEmpty
        ? "@@ -\(hunk.oldStart),\(hunk.oldLines) +\(hunk.newStart),\(hunk.newLines) @@"
        : hunk.header
    out.append(header)

    for line in hunk.lines {
        switch line.kind {
        case ProtocolConstants.diffLineAdd:
            out.append("+\(line.text)")
        case ProtocolConstants.diffLineDel:
            out.append("-\(line.text)")
        case ProtocolConstants.diffLineNoNewline:
            out.append(line.text.hasPrefix("\\") ? line.text : "\\ No newline at end of file")
        default:
            out.append(" \(line.text)")
        }
    }
    return out.joined(separator: "\n") + "\n"
}

func formatInlineAnnotationsPrompt(annotations: [InlineAnnotation], userNote: String) -> String {
    var lines: [String] = []
    let trimmedNote = userNote.trimmingCharacters(in: .whitespacesAndNewlines)
    if !trimmedNote.isEmpty {
        lines.append(trimmedNote)
        lines.append("")
    }
    lines.append("Inline diff review annotations:")
    for (idx, ann) in annotations.enumerated() {
        let side = ann.side.isEmpty ? "new" : ann.side
        lines.append("\(idx + 1). \(ann.filePath):L\(ann.line) (\(side), hunk \(ann.hunkIndex + 1)): \(ann.comment)")
    }
    return lines.joined(separator: "\n")
}

func reviewCopyTextToClipboard(_ text: String) {
    #if canImport(UIKit)
    UIPasteboard.general.string = text
    #endif
}

func reviewWriteTempShareFile(fileName: String, data: Data) throws -> URL {
    let cleanName = reviewFileBasename(fileName).isEmpty ? "artifact.bin" : reviewFileBasename(fileName)
    let dir = FileManager.default.temporaryDirectory
        .appendingPathComponent("skein-share", isDirectory: true)
    try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    let target = dir.appendingPathComponent(cleanName)
    try data.write(to: target, options: .atomic)
    return target
}

struct ReviewShareItem: Identifiable, Sendable {
    let id = UUID()
    let url: URL
}

#if canImport(UIKit)
struct ReviewShareSheet: UIViewControllerRepresentable {
    let items: [Any]

    func makeUIViewController(context: Context) -> UIActivityViewController {
        UIActivityViewController(activityItems: items, applicationActivities: nil)
    }

    func updateUIViewController(_ uiViewController: UIActivityViewController, context: Context) {}
}
#endif
