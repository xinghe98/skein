import Foundation
import SwiftUI
#if canImport(UIKit)
import UIKit
#endif

private struct PreviewFileTarget: Identifiable, Sendable {
    let stat: DiffFileStat
    var id: String { stat.path }
}

private enum WorkspaceFilePreviewContent {
    case table(WorkspaceTablePreview)
    case document(String)
    case rasterImage(Data)
    case text(content: String, truncated: Bool, isSvg: Bool, loadedBytes: Int64, totalBytes: Int64)
    case binary(mimeType: String, sizeBytes: Int64)
}

/// Changed files browser aligned with Compose `FilesTreePane`:
/// displays worktree changed files grouped into collapsible importance tiers (`core` / `supporting` / `muted`)
/// with Smart / A-Z toggle, per-file diff stats, inline annotation counts, peer overlap alerts,
/// real error + Retry state, and type-aware tap routing (Diff jump, table, raster image, SVG XML, binary).
@MainActor
public struct FilesTreePane: View {
    public let session: Session
    public let project: Project?
    public let worktree: WorktreeInfo?
    private let onOpenFileInDiff: ((String) -> Void)?
    private let diffPayload: DiffUpdatedPayload?
    private let pendingAnnotations: [InlineAnnotation]

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    @State private var searchQuery: String = ""
    @State private var fetchedDiff: DiffUpdatedPayload?
    @State private var parsedPatchStats: [DiffFileStat] = []
    @State private var parsedPatchKey: String = ""
    @State private var isParsingPatch: Bool = false
    @State private var isLoading: Bool = false
    @State private var loadErrorMessage: String?
    @State private var collapsedTiers: Set<String> = []
    @State private var previewTarget: PreviewFileTarget?

    public init(
        session: Session,
        project: Project?,
        worktree: WorktreeInfo?,
        onOpenFileInDiff: ((String) -> Void)? = nil,
        diffPayload: DiffUpdatedPayload? = nil,
        pendingAnnotations: [InlineAnnotation] = []
    ) {
        self.session = session
        self.project = project
        self.worktree = worktree
        self.onOpenFileInDiff = onOpenFileInDiff
        self.diffPayload = diffPayload
        self.pendingAnnotations = pendingAnnotations
    }

    private var isGitProject: Bool {
        project?.isGit ?? true
    }

    private var workspaceKind: String {
        project?.effectiveWorkspaceKind ?? ProtocolConstants.workspaceKindGit
    }

    private var hostId: String {
        store.reviewResolveHostId(session.hostId)
    }

    private var effectiveDiff: DiffUpdatedPayload? {
        fetchedDiff ?? diffPayload ?? store.reviewDiff(for: session, worktree: worktree)
    }

    private var worktreeId: String {
        if let id = effectiveDiff?.worktreeId, !id.isEmpty { return id }
        if let id = worktree?.id, !id.isEmpty { return id }
        return session.worktreeId
    }

    private var canRefresh: Bool {
        !hostId.isEmpty && !worktreeId.isEmpty
    }

    private var patchStatsTaskKey: String {
        let explicitCount = effectiveDiff?.files.count ?? 0
        let patch = effectiveDiff?.patch ?? ""
        return "\(worktreeId)|\(explicitCount)|\(patch.utf8.count)|\(patch.hashValue)"
    }

    private var fileStats: [DiffFileStat] {
        guard let diff = effectiveDiff else { return [] }
        if !diff.files.isEmpty {
            return diff.files
        }
        if parsedPatchKey == patchStatsTaskKey {
            return parsedPatchStats
        }
        return []
    }

    private var orderedFiles: [OrderedDiffFile] {
        guard !fileStats.isEmpty else { return [] }
        return orderDiffFilesForWorkspace(
            fileStats,
            mode: store.diffOrder.rawValue,
            workspaceKind: workspaceKind
        )
    }

    private var filteredFiles: [OrderedDiffFile] {
        let q = searchQuery.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !q.isEmpty else { return orderedFiles }
        return orderedFiles.filter { $0.stat.path.localizedCaseInsensitiveContains(q) }
    }

    private var notesCountByFile: [String: Int] {
        Dictionary(grouping: pendingAnnotations, by: \.filePath).mapValues(\.count)
    }

    private var overlapPaths: Set<String> {
        Set(store.snapshot.overlapsForSession(session.id).map(\.filePath))
    }

    public var body: some View {
        VStack(spacing: 0) {
            searchAndOrderHeader

            if (isLoading || isParsingPatch) && fileStats.isEmpty && loadErrorMessage == nil {
                loadingState
            } else if let errMsg = loadErrorMessage, fileStats.isEmpty {
                errorState(message: errMsg)
            } else if filteredFiles.isEmpty {
                emptyState
            } else if store.diffOrder == .smart {
                smartTieredList
            } else {
                alphaFlatList
            }
        }
        .background(palette.background)
        .task(id: "\(hostId)|\(worktreeId)") {
            if canRefresh && effectiveDiff == nil {
                await loadDiff()
            }
        }
        .task(id: patchStatsTaskKey) {
            await parsePatchStatsInBackground()
        }
        .onChange(of: session.id) { _ in
            searchQuery = ""
            fetchedDiff = nil
            parsedPatchStats = []
            parsedPatchKey = ""
            loadErrorMessage = nil
            collapsedTiers = []
        }
        .onChange(of: diffPayload) { next in
            if let next {
                fetchedDiff = next
                loadErrorMessage = nil
            }
        }
        .onReceive(NotificationCenter.default.publisher(for: .skeinReviewDiffUpdated)) { note in
            let payload = note.userInfo?["diff"] as? DiffUpdatedPayload
            let noteWt = (note.userInfo?["worktreeId"] as? String) ?? payload?.worktreeId ?? ""
            if noteWt.isEmpty || worktreeId.isEmpty || noteWt == worktreeId {
                fetchedDiff = payload
                if payload != nil {
                    loadErrorMessage = nil
                }
            }
        }
        .sheet(item: $previewTarget) { target in
            WorkspaceFilePreviewSheet(
                hostId: hostId,
                projectId: session.projectId,
                worktreeId: worktreeId,
                filePath: target.stat.path,
                diffStat: target.stat,
                onOpenInDiff: isGitProject ? { path in
                    openPathInDiff(path)
                } : nil
            )
            .environmentObject(store)
            .environment(\.skeinPalette, palette)
            .environment(\.skeinLocale, locale)
        }
    }

    // MARK: - Header (Search + Refresh + Smart / A-Z Toggle)

    private var searchAndOrderHeader: some View {
        VStack(spacing: SkeinWidgetTokens.spaceTight) {
            HStack(spacing: SkeinWidgetTokens.space2) {
                HStack(spacing: SkeinWidgetTokens.spaceTight) {
                    Image(systemName: "magnifyingglass")
                        .font(.skein(size: 13, weight: .medium))
                        .foregroundStyle(palette.textMuted)
                    TextField(
                        "",
                        text: $searchQuery,
                        prompt: Text(skeinTr(locale, SkeinStr.common_search))
                            .foregroundColor(palette.textMuted)
                    )
                    .font(.skein(size: 13, weight: .regular))
                    .foregroundStyle(palette.text)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled(true)

                    if !searchQuery.isEmpty {
                        Button {
                            searchQuery = ""
                        } label: {
                            Image(systemName: "xmark.circle.fill")
                                .font(.skein(size: 14, weight: .regular))
                                .foregroundStyle(palette.textMuted)
                                .frame(minWidth: 44, minHeight: 44)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(skeinTr(locale, SkeinStr.common_clear))
                    }
                }
                .padding(.leading, SkeinWidgetTokens.spaceSnug)
                .padding(.trailing, searchQuery.isEmpty ? SkeinWidgetTokens.spaceSnug : 0)
                .frame(minHeight: 44)
                .background(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                        .fill(palette.surfaceHover)
                        .overlay(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                                .strokeBorder(palette.borderControl, lineWidth: SkeinWidgetTokens.borderResting)
                        )
                )

                if canRefresh {
                    Button {
                        Task { await loadDiff() }
                    } label: {
                        Group {
                            if isLoading {
                                ProgressView()
                                    .controlSize(.small)
                                    .tint(palette.text)
                            } else {
                                Image(systemName: "arrow.clockwise")
                                    .font(.skein(size: 13, weight: .semibold))
                                    .foregroundStyle(palette.text)
                            }
                        }
                        .frame(width: 44, height: 44)
                        .background(Circle().fill(palette.surfaceHover).frame(width: 30, height: 30))
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .disabled(isLoading)
                    .accessibilityLabel(skeinTr(locale, SkeinStr.common_refresh))
                }
            }

            HStack(spacing: SkeinWidgetTokens.space2) {
                orderToggle
                Spacer()
                Text("\(filteredFiles.count)")
                    .font(.skeinMono(size: 11, weight: .medium))
                    .foregroundStyle(palette.textMuted)
            }
        }
        .padding(.horizontal, SkeinWidgetTokens.space3)
        .padding(.vertical, SkeinWidgetTokens.space1)
    }

    private var orderToggle: some View {
        HStack(spacing: SkeinWidgetTokens.spaceHair) {
            orderToggleButton(mode: .smart, label: skeinTr(locale, SkeinStr.diff_order_smart))
            orderToggleButton(mode: .alpha, label: skeinTr(locale, SkeinStr.diff_order_alpha))
        }
        .padding(2)
        .background(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD, style: .continuous)
                .fill(palette.surfaceInset)
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD, style: .continuous)
                        .strokeBorder(palette.borderSubtle, lineWidth: SkeinWidgetTokens.borderResting)
                )
        )
    }

    private func orderToggleButton(mode: DiffOrderMode, label: String) -> some View {
        let selected = store.diffOrder == mode
        return Button {
            withAnimation(SkeinMotion.fast(reduceMotion: reduceMotion)) {
                store.setDiffOrder(mode)
            }
        } label: {
            Text(label)
                .font(.skein(size: 11.5, weight: selected ? .semibold : .medium))
                .foregroundStyle(selected ? palette.text : palette.textMuted)
                .padding(.horizontal, SkeinWidgetTokens.space2)
                .frame(minWidth: 44, minHeight: 28)
                .background(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusSM, style: .continuous)
                        .fill(selected ? palette.surface : Color.clear)
                )
                .frame(minWidth: 44, minHeight: 44)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    // MARK: - Tiered & Flat Lists

    private var smartTieredList: some View {
        let coreFiles = filteredFiles.filter { $0.importance == ProtocolConstants.diffImportanceCore }
        let supportingFiles = filteredFiles.filter {
            $0.importance != ProtocolConstants.diffImportanceCore &&
                $0.importance != ProtocolConstants.diffImportanceMuted
        }
        let mutedFiles = filteredFiles.filter { $0.importance == ProtocolConstants.diffImportanceMuted }

        let tiers: [(key: String, label: String, accent: Color, entries: [OrderedDiffFile])] = [
            (ProtocolConstants.diffImportanceCore, skeinTr(locale, SkeinStr.diff_tier_core), palette.accent, coreFiles),
            (ProtocolConstants.diffImportanceSupporting, skeinTr(locale, SkeinStr.diff_tier_supporting), palette.statusInfo, supportingFiles),
            (ProtocolConstants.diffImportanceMuted, skeinTr(locale, SkeinStr.diff_tier_muted), palette.textMuted, mutedFiles)
        ].filter { !$0.entries.isEmpty }

        return ScrollView {
            LazyVStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                ForEach(tiers, id: \.key) { tier in
                    let isExpanded = !collapsedTiers.contains(tier.key)
                    let isMutedTier = tier.key == ProtocolConstants.diffImportanceMuted

                    VStack(alignment: .leading, spacing: SkeinWidgetTokens.space1) {
                        Button {
                            withAnimation(SkeinMotion.fast(reduceMotion: reduceMotion)) {
                                if isExpanded {
                                    collapsedTiers.insert(tier.key)
                                } else {
                                    collapsedTiers.remove(tier.key)
                                }
                            }
                        } label: {
                            HStack(spacing: SkeinWidgetTokens.spaceTight) {
                                Image(systemName: isExpanded ? "chevron.down" : "chevron.right")
                                    .font(.skein(size: 10.5, weight: .semibold))
                                    .foregroundStyle(palette.textMuted)
                                    .frame(width: 14)

                                Circle()
                                    .fill(tier.accent)
                                    .frame(width: 7, height: 7)

                                Text(tier.label)
                                    .font(.skein(size: 12, weight: .semibold))
                                    .foregroundStyle(isMutedTier ? palette.textMuted : palette.text)

                                Text("\(tier.entries.count)")
                                    .font(.skeinMono(size: 10.5, weight: .semibold))
                                    .foregroundStyle(tier.accent)
                                    .padding(.horizontal, 6)
                                    .padding(.vertical, 1)
                                    .background(Capsule().fill(tier.accent.opacity(0.14)))

                                Spacer()
                            }
                            .padding(.horizontal, SkeinWidgetTokens.space1)
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)

                        if isExpanded {
                            insetFilesGroup(
                                entries: tier.entries,
                                showImportanceTag: false,
                                forceMutedStyle: isMutedTier
                            )
                        }
                    }
                }
            }
            .padding(.horizontal, SkeinWidgetTokens.space3)
            .padding(.vertical, SkeinWidgetTokens.spaceTight)
        }
    }

    private var alphaFlatList: some View {
        ScrollView {
            insetFilesGroup(
                entries: filteredFiles,
                showImportanceTag: true,
                forceMutedStyle: false
            )
            .padding(.horizontal, SkeinWidgetTokens.space3)
            .padding(.vertical, SkeinWidgetTokens.spaceTight)
        }
    }

    private func insetFilesGroup(
        entries: [OrderedDiffFile],
        showImportanceTag: Bool,
        forceMutedStyle: Bool
    ) -> some View {
        LazyVStack(spacing: 0) {
            ForEach(Array(entries.enumerated()), id: \.element.id) { idx, entry in
                fileRow(
                    entry: entry,
                    showImportanceTag: showImportanceTag,
                    mutedStyle: forceMutedStyle || entry.importance == ProtocolConstants.diffImportanceMuted,
                    annotationCount: notesCountByFile[entry.stat.path] ?? 0,
                    hasOverlap: overlapPaths.contains(entry.stat.path),
                    showBottomDivider: idx < entries.count - 1
                )
            }
        }
        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                .strokeBorder(palette.borderSubtle, lineWidth: SkeinWidgetTokens.borderResting)
        )
    }

    // MARK: - Row & States

    private func fileRow(
        entry: OrderedDiffFile,
        showImportanceTag: Bool,
        mutedStyle: Bool,
        annotationCount: Int,
        hasOverlap: Bool,
        showBottomDivider: Bool
    ) -> some View {
        let stat = entry.stat
        let baseName = reviewFileBasename(stat.path)
        let dirPath = reviewFileDirectory(stat.path)
        let primaryColor = mutedStyle ? palette.textMuted : palette.text
        let secondaryColor = palette.textMuted
        let statusTint = statColor(stat.status)
        let isBinaryOrOffice = stat.binary || reviewIsOfficeDeliverableExtension(stat.path)
        let impColor = reviewImportanceColor(entry.importance, palette: palette)

        return Button {
            handleFileTap(stat)
        } label: {
            VStack(spacing: 0) {
                HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                    ZStack(alignment: .bottomTrailing) {
                        Image(systemName: fileSymbol(for: stat.path))
                            .font(.skein(size: 15, weight: .medium))
                            .foregroundStyle(secondaryColor)
                            .frame(width: 24, height: 24)
                        Circle()
                            .fill(statusTint)
                            .frame(width: 7, height: 7)
                    }

                    VStack(alignment: .leading, spacing: 2) {
                        HStack(spacing: SkeinWidgetTokens.spaceTight) {
                            Text(baseName.isEmpty ? stat.path : baseName)
                                .font(.skein(size: 13, weight: mutedStyle ? .medium : .semibold))
                                .foregroundStyle(primaryColor)
                                .lineLimit(1)

                            if hasOverlap {
                                Image(systemName: "exclamationmark.triangle.fill")
                                    .font(.skein(size: 11.5, weight: .semibold))
                                    .foregroundStyle(palette.badgeWarning)
                                    .accessibilityLabel(skeinTr(locale, SkeinStr.peer_overlap_warning, stat.path))
                            }
                        }

                        if !dirPath.isEmpty {
                            Text(reviewTruncatePathMiddle(dirPath, maxChars: 44))
                                .font(.skeinMono(size: 10.5, weight: .regular))
                                .foregroundStyle(secondaryColor)
                                .lineLimit(1)
                        }

                        if showImportanceTag {
                            Text(reviewImportanceLabel(entry.importance, locale: locale))
                                .font(.skeinMono(size: 9.5, weight: .semibold))
                                .foregroundStyle(impColor)
                                .padding(.horizontal, 5)
                                .padding(.vertical, 1)
                                .background(Capsule().fill(impColor.opacity(0.14)))
                        }
                    }

                    Spacer(minLength: SkeinWidgetTokens.space1)

                    if annotationCount > 0 {
                        HStack(spacing: 3) {
                            Image(systemName: "bubble.left")
                                .font(.skein(size: 9.5, weight: .semibold))
                                .foregroundStyle(palette.textMuted)
                            Text("\(annotationCount)")
                                .font(.skeinMono(size: 10.5, weight: .semibold))
                                .foregroundStyle(palette.text)
                        }
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(
                            Capsule()
                                .fill(palette.surfaceHover)
                                .overlay(Capsule().strokeBorder(palette.borderSubtle, lineWidth: SkeinWidgetTokens.borderResting))
                        )
                    }

                    if isBinaryOrOffice {
                        HStack(spacing: SkeinWidgetTokens.space1) {
                            let badgeText = stat.category.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                                ? skeinTr(locale, SkeinStr.artifacts_binary_badge)
                                : reviewArtifactCategoryLabel(stat.category, locale: locale)
                            Text(badgeText)
                                .font(.skeinMono(size: 9.5, weight: .semibold))
                                .foregroundStyle(palette.activeControlTint)
                                .padding(.horizontal, 5)
                                .padding(.vertical, 1)
                                .background(Capsule().fill(palette.activeControlTint.opacity(0.14)))
                            if stat.sizeBytes > 0 {
                                Text(reviewFormatFileSize(stat.sizeBytes))
                                    .font(.skeinMono(size: 10.5, weight: .regular))
                                    .foregroundStyle(palette.textMuted)
                                    .lineLimit(1)
                            }
                        }
                    } else {
                        HStack(spacing: SkeinWidgetTokens.space1) {
                            Text("+\(stat.additions)")
                                .font(.skeinMono(size: 10.5, weight: .medium))
                                .foregroundStyle(palette.badgeAddition)
                            Text("-\(stat.deletions)")
                                .font(.skeinMono(size: 10.5, weight: .medium))
                                .foregroundStyle(palette.badgeDeletion)
                        }
                    }
                }
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .padding(.vertical, SkeinWidgetTokens.space2)
                .frame(minHeight: 48)

                if showBottomDivider {
                    Rectangle()
                        .fill(palette.borderSubtle)
                        .frame(height: 0.5)
                        .padding(.leading, 46)
                }
            }
            .background(
                ZStack {
                    palette.surface
                    if hasOverlap {
                        palette.badgeWarning.opacity(0.08)
                    }
                }
            )
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    private var loadingState: some View {
        VStack(spacing: SkeinWidgetTokens.space3) {
            ProgressView()
                .tint(palette.accent)
            Text(skeinTr(locale, SkeinStr.common_loading))
                .font(.skein(size: 13, weight: .medium))
                .foregroundStyle(palette.textMuted)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private func errorState(message: String) -> some View {
        VStack(spacing: SkeinWidgetTokens.space3) {
            Image(systemName: "exclamationmark.triangle")
                .font(.skein(size: 30, weight: .light))
                .foregroundStyle(palette.badgeDeletion)
            Text(message)
                .font(.skein(size: 13, weight: .regular))
                .foregroundStyle(palette.textMuted)
                .multilineTextAlignment(.center)
                .padding(.horizontal, SkeinWidgetTokens.space5)
            if canRefresh {
                Button {
                    Task { await loadDiff() }
                } label: {
                    Label(skeinTr(locale, SkeinStr.common_retry), systemImage: "arrow.clockwise")
                        .font(.skein(size: 13, weight: .semibold))
                        .foregroundStyle(palette.primaryButtonColors.foreground)
                        .padding(.horizontal, SkeinWidgetTokens.space4)
                        .frame(minWidth: 44, minHeight: 44)
                        .background(
                            Capsule().fill(palette.primaryButtonColors.background)
                        )
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(isLoading)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private var emptyState: some View {
        VStack(spacing: SkeinWidgetTokens.space3) {
            Image(systemName: "folder")
                .font(.skein(size: 32, weight: .light))
                .foregroundStyle(palette.textMuted)
            Text(skeinTr(locale, SkeinStr.thread_tab_files))
                .font(.skein(size: 15, weight: .semibold))
                .foregroundStyle(palette.text)
            Text(skeinTr(locale, SkeinStr.files_empty_hint))
                .font(.skein(size: 13, weight: .regular))
                .foregroundStyle(palette.textMuted)
                .multilineTextAlignment(.center)
                .padding(.horizontal, SkeinWidgetTokens.space5)
            if canRefresh && searchQuery.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                Button {
                    Task { await loadDiff() }
                } label: {
                    Label(skeinTr(locale, SkeinStr.common_refresh), systemImage: "arrow.clockwise")
                        .font(.skein(size: 13, weight: .semibold))
                        .foregroundStyle(palette.text)
                        .padding(.horizontal, SkeinWidgetTokens.space4)
                        .frame(minWidth: 44, minHeight: 44)
                        .background(
                            Capsule()
                                .fill(palette.surface)
                                .overlay(Capsule().strokeBorder(palette.borderSubtle, lineWidth: SkeinWidgetTokens.borderResting))
                        )
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(isLoading)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    // MARK: - Routing & Loading

    private func handleFileTap(_ stat: DiffFileStat) {
        let path = stat.path
        let ext = reviewFileExtensionLower(path)
        let shouldOpenPreviewSheet = reviewIsSpreadsheetExtension(path) ||
            reviewUsesRasterImagePreview(path) ||
            ext == "svg" ||
            stat.binary ||
            reviewIsOfficeDeliverableExtension(path) ||
            reviewIsKnownBinaryExtension(path) ||
            !isGitProject

        if shouldOpenPreviewSheet {
            previewTarget = PreviewFileTarget(stat: stat)
        } else {
            openPathInDiff(path)
        }
    }

    private func openPathInDiff(_ path: String) {
        if let onOpenFileInDiff {
            onOpenFileInDiff(path)
        } else {
            store.activeReviewTab = .diff
        }
    }

    private func loadDiff() async {
        guard canRefresh, !isLoading else { return }
        isLoading = true
        defer { isLoading = false }
        do {
            let next = try await store.client.diffWorktree(hostId: hostId, worktreeId: worktreeId)
            fetchedDiff = next
            loadErrorMessage = nil
            NotificationCenter.default.post(
                name: .skeinReviewDiffUpdated,
                object: nil,
                userInfo: ["diff": next, "worktreeId": worktreeId]
            )
        } catch {
            if fileStats.isEmpty {
                loadErrorMessage = SkeinErrorLocalizer.fromError(error).resolve(localeTag: locale)
            } else {
                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }

    private func parsePatchStatsInBackground() async {
        guard let diff = effectiveDiff, diff.files.isEmpty, !diff.patch.isEmpty else {
            parsedPatchStats = []
            parsedPatchKey = patchStatsTaskKey
            isParsingPatch = false
            return
        }
        let key = patchStatsTaskKey
        if parsedPatchKey == key { return }
        isParsingPatch = true
        let snapshotPatch = diff.patch
        let parsed = await Task.detached(priority: .userInitiated) {
            parseUnifiedPatch(snapshotPatch).map { pf in
                DiffFileStat(
                    path: pf.path,
                    oldPath: pf.oldPath,
                    status: pf.status,
                    additions: pf.additions,
                    deletions: pf.deletions
                )
            }
        }.value
        guard patchStatsTaskKey == key else { return }
        parsedPatchStats = parsed
        parsedPatchKey = key
        isParsingPatch = false
    }

    private func fileSymbol(for path: String) -> String {
        if reviewIsImageExtension(path) { return "photo" }
        if reviewIsSpreadsheetExtension(path) { return "tablecells" }
        if reviewFileExtensionLower(path) == "pdf" { return "doc.richtext" }
        return "doc.text"
    }

    private func statColor(_ status: String) -> Color {
        switch status.trimmingCharacters(in: .whitespacesAndNewlines).uppercased() {
        case "A": return palette.badgeAddition
        case "D": return palette.badgeDeletion
        case "R": return palette.statusInfo
        default: return palette.accent
        }
    }
}

// MARK: - Type-Aware File Preview Sheet (Table / Raster Image / SVG XML / Text / Binary)

@MainActor
private struct WorkspaceFilePreviewSheet: View {
    private static let textPreviewLimitBytes: Int64 = 2 * 1024 * 1024
    private static let imagePreviewLimitBytes: Int64 = 10 * 1024 * 1024

    let hostId: String
    let projectId: String
    let worktreeId: String
    let filePath: String
    let diffStat: DiffFileStat?
    let onOpenInDiff: ((String) -> Void)?

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.dismiss) private var dismiss

    @State private var isLoading: Bool = true
    @State private var isLoadingMoreRows: Bool = false
    @State private var isDownloadingShare: Bool = false
    @State private var errorMessage: String = ""
    @State private var previewContent: WorkspaceFilePreviewContent?
    @State private var completeFileData: Data?
    @State private var resolvedFileName: String = ""
    @State private var imageZoom: CGFloat = 1.0
    @State private var copied: Bool = false
    @State private var copiedTsv: Bool = false
    @State private var shareItem: ReviewShareItem?

    private var fileName: String {
        let name = reviewFileBasename(filePath)
        return name.isEmpty ? filePath : name
    }

    private var extLower: String {
        reviewFileExtensionLower(fileName)
    }

    private var isSpreadsheet: Bool {
        reviewIsSpreadsheetExtension(fileName)
    }

    private var isRasterImage: Bool {
        reviewUsesRasterImagePreview(fileName)
    }

    private var isSvg: Bool {
        extLower == "svg"
    }

    private var isDocx: Bool {
        extLower == "docx"
    }

    private var isKnownNonPreviewableBinary: Bool {
        if isSpreadsheet || isRasterImage || isSvg || isDocx { return false }
        if diffStat?.binary == true { return true }
        return reviewIsKnownBinaryExtension(fileName)
    }

    private var copyableTextState: (text: String, truncated: Bool)? {
        guard let previewContent else { return nil }
        switch previewContent {
        case .text(let content, let truncated, _, _, _):
            return content.isEmpty ? nil : (content, truncated)
        case .document(let content):
            return content.isEmpty ? nil : (content, false)
        default:
            return nil
        }
    }

    var body: some View {
        NavigationStack {
            Group {
                if isLoading {
                    VStack(spacing: SkeinWidgetTokens.space3) {
                        ProgressView()
                            .tint(palette.accent)
                        Text(skeinTr(locale, SkeinStr.common_loading))
                            .font(.skein(size: 13, weight: .medium))
                            .foregroundStyle(palette.textMuted)
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else if !errorMessage.isEmpty {
                    VStack(spacing: SkeinWidgetTokens.space3) {
                        Image(systemName: "exclamationmark.triangle")
                            .font(.skein(size: 28, weight: .light))
                            .foregroundStyle(palette.badgeDeletion)
                        Text(errorMessage)
                            .font(.skein(size: 13, weight: .regular))
                            .foregroundStyle(palette.textMuted)
                            .multilineTextAlignment(.center)
                        Button {
                            Task { await loadContent() }
                        } label: {
                            Label(skeinTr(locale, SkeinStr.common_retry), systemImage: "arrow.clockwise")
                                .font(.skein(size: 13, weight: .semibold))
                                .foregroundStyle(palette.primaryButtonColors.foreground)
                                .padding(.horizontal, SkeinWidgetTokens.space4)
                                .frame(minWidth: 44, minHeight: 44)
                                .background(Capsule().fill(palette.primaryButtonColors.background))
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                    .padding(SkeinWidgetTokens.space4)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else if let previewContent {
                    switch previewContent {
                    case .table(let table):
                        spreadsheetPreviewBody(table)
                    case .document(let text):
                        documentPreviewBody(text)
                    case .rasterImage(let data):
                        imagePreviewBody(data)
                    case .text(let content, let truncated, let isSvgFile, let loadedBytes, let totalBytes):
                        textPreviewBody(
                            content: content,
                            truncated: truncated,
                            isSvgFile: isSvgFile,
                            loadedBytes: loadedBytes,
                            totalBytes: totalBytes
                        )
                    case .binary(let mimeType, let sizeBytes):
                        binaryPreviewBody(mimeType: mimeType, sizeBytes: sizeBytes)
                    }
                } else {
                    binaryPreviewBody(mimeType: diffStat?.mimeType ?? "", sizeBytes: diffStat?.sizeBytes ?? 0)
                }
            }
            .background(palette.background.ignoresSafeArea())
            .navigationTitle(fileName)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button {
                        dismiss()
                    } label: {
                        Image(systemName: "xmark")
                            .font(.skein(size: 14, weight: .semibold))
                            .foregroundStyle(palette.text)
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(skeinTr(locale, SkeinStr.common_close))
                }
                ToolbarItemGroup(placement: .topBarTrailing) {
                    if let copyState = copyableTextState {
                        Button {
                            reviewCopyTextToClipboard(copyState.text)
                            copied = true
                            store.showToast(title: .key(SkeinStr.common_copied), tone: .success)
                        } label: {
                            Image(systemName: copied ? "checkmark" : "doc.on.doc")
                                .font(.skein(size: 14, weight: .medium))
                                .foregroundStyle(copyState.truncated ? palette.textMuted : palette.text)
                                .frame(minWidth: 44, minHeight: 44)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .disabled(copyState.truncated)
                        .opacity(copyState.truncated ? 0.45 : 1.0)
                        .accessibilityLabel(skeinTr(locale, SkeinStr.common_copy))
                    }

                    Button {
                        Task { await shareFullFile() }
                    } label: {
                        Group {
                            if isDownloadingShare {
                                ProgressView().controlSize(.small)
                            } else {
                                Image(systemName: "square.and.arrow.up")
                                    .font(.skein(size: 14, weight: .medium))
                                    .foregroundStyle(palette.text)
                            }
                        }
                        .frame(minWidth: 44, minHeight: 44)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .disabled(isDownloadingShare || hostId.isEmpty)
                    .accessibilityLabel(skeinTr(locale, SkeinStr.artifacts_action_share))
                }
            }
            .safeAreaInset(edge: .bottom) {
                if let stat = diffStat, !stat.binary, let onOpenInDiff {
                    Button {
                        dismiss()
                        onOpenInDiff(filePath)
                    } label: {
                        Label(skeinTr(locale, SkeinStr.markdown_file_link_open_diff), systemImage: "chevron.left.forwardslash.chevron.right")
                            .font(.skein(size: 13, weight: .semibold))
                            .foregroundStyle(palette.primaryButtonColors.foreground)
                            .frame(maxWidth: .infinity, minHeight: 44)
                            .background(
                                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                                    .fill(palette.primaryButtonColors.background)
                            )
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .padding(.horizontal, SkeinWidgetTokens.space3)
                    .padding(.vertical, SkeinWidgetTokens.space2)
                    .background(palette.surface)
                }
            }
            .task {
                await loadContent()
            }
            .sheet(item: $shareItem) { item in
                #if canImport(UIKit)
                ReviewShareSheet(items: [item.url])
                    .presentationDetents([.medium, .large])
                #endif
            }
        }
        .presentationDetents([.large])
        .presentationDragIndicator(.visible)
    }

    // MARK: - Preview Renderers

    private func textPreviewBody(
        content: String,
        truncated: Bool,
        isSvgFile: Bool,
        loadedBytes: Int64,
        totalBytes: Int64
    ) -> some View {
        VStack(spacing: 0) {
            if isSvgFile {
                HStack(spacing: SkeinWidgetTokens.spaceTight) {
                    Image(systemName: "chevron.left.forwardslash.chevron.right")
                        .font(.skein(size: 12, weight: .semibold))
                        .foregroundStyle(palette.statusInfo)
                    Text(skeinTr(locale, SkeinStr.markdown_image_svg_preview_hint))
                        .font(.skein(size: 12, weight: .medium))
                        .foregroundStyle(palette.textMuted)
                    Spacer()
                }
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .padding(.vertical, SkeinWidgetTokens.space2)
                .background(palette.surface)
                Rectangle().fill(palette.borderSubtle).frame(height: 0.5)
            }

            if truncated {
                HStack(spacing: SkeinWidgetTokens.space2) {
                    Image(systemName: "exclamationmark.triangle.fill")
                        .font(.skein(size: 13, weight: .semibold))
                        .foregroundStyle(palette.badgeWarning)
                    Text(skeinTr(locale, SkeinStr.timeline_activity_output_truncated, content.count))
                        .font(.skein(size: 12, weight: .medium))
                        .foregroundStyle(palette.text)
                    Spacer(minLength: SkeinWidgetTokens.space1)
                    if totalBytes > 0 {
                        Text("\(reviewFormatFileSize(loadedBytes)) / \(reviewFormatFileSize(totalBytes))")
                            .font(.skeinMono(size: 10.5, weight: .medium))
                            .foregroundStyle(palette.textMuted)
                            .lineLimit(1)
                    }
                }
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .padding(.vertical, SkeinWidgetTokens.space2)
                .background(palette.badgeWarning.opacity(0.14))
                Rectangle().fill(palette.badgeWarning.opacity(0.35)).frame(height: 0.5)
            }

            ScrollView([.vertical, .horizontal], showsIndicators: true) {
                Text(content.isEmpty ? " " : content)
                    .font(.skeinMono(size: 12, weight: .regular))
                    .foregroundStyle(palette.text)
                    .textSelection(.enabled)
                    .padding(SkeinWidgetTokens.space3)
                    .frame(maxWidth: .infinity, alignment: .topLeading)
            }
        }
    }

    private func documentPreviewBody(_ text: String) -> some View {
        ScrollView([.vertical], showsIndicators: true) {
            Text(text)
                .font(.skein(size: 14, weight: .regular))
                .foregroundStyle(palette.text)
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(SkeinWidgetTokens.space4)
        }
    }

    private func imagePreviewBody(_ data: Data) -> some View {
        VStack(spacing: 0) {
            HStack(spacing: SkeinWidgetTokens.space2) {
                Text(skeinTr(locale, SkeinStr.image_preview_zoom_hint))
                    .font(.skein(size: 12, weight: .regular))
                    .foregroundStyle(palette.textMuted)
                Spacer()
                Button {
                    imageZoom = max(0.75, imageZoom - 0.5)
                } label: {
                    Image(systemName: "minus.magnifyingglass")
                        .font(.skein(size: 15, weight: .medium))
                        .foregroundStyle(palette.text)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(skeinTr(locale, SkeinStr.image_zoom_out))
                Text("\(Int(imageZoom * 100))%")
                    .font(.skeinMono(size: 11.5, weight: .medium))
                    .foregroundStyle(palette.text)
                Button {
                    imageZoom = min(4.0, imageZoom + 0.5)
                } label: {
                    Image(systemName: "plus.magnifyingglass")
                        .font(.skein(size: 15, weight: .medium))
                        .foregroundStyle(palette.text)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(skeinTr(locale, SkeinStr.image_zoom_in))
            }
            .padding(.horizontal, SkeinWidgetTokens.space3)
            .background(palette.surface)

            Rectangle().fill(palette.borderSubtle).frame(height: 0.5)

            Group {
                #if canImport(UIKit)
                if let uiImage = UIImage(data: data) {
                    GeometryReader { geo in
                        ScrollView([.vertical, .horizontal], showsIndicators: true) {
                            Image(uiImage: uiImage)
                                .resizable()
                                .scaledToFit()
                                .frame(
                                    width: max(geo.size.width - 32, 120) * imageZoom,
                                    height: max(geo.size.height - 32, 120) * imageZoom
                                )
                                .padding(SkeinWidgetTokens.space4)
                        }
                    }
                } else {
                    Text(skeinTr(locale, SkeinStr.image_preview_unavailable))
                        .font(.skein(size: 13, weight: .regular))
                        .foregroundStyle(palette.textMuted)
                }
                #else
                Text(skeinTr(locale, SkeinStr.image_preview_unavailable))
                    .font(.skein(size: 13, weight: .regular))
                    .foregroundStyle(palette.textMuted)
                #endif
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    private func spreadsheetPreviewBody(_ preview: WorkspaceTablePreview) -> some View {
        let rowCountDisplay = preview.totalRows > 0 ? preview.totalRows : preview.rows.count
        let colCountDisplay = preview.totalCols > 0 ? preview.totalCols : preview.headers.count
        let colWidths: [CGFloat] = preview.headers.indices.map { col in
            var maxLen = preview.headers[col].count
            for row in preview.rows.prefix(80) where col < row.count {
                maxLen = max(maxLen, row[col].count)
            }
            return min(max(CGFloat(maxLen * 8 + 28), 96), 220)
        }

        return VStack(spacing: 0) {
            VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                if preview.sheets.count > 1 {
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: SkeinWidgetTokens.spaceTight) {
                            ForEach(preview.sheets, id: \.self) { sheetName in
                                let selected = (sheetName == preview.activeSheet)
                                Button {
                                    Task { await loadTable(sheet: sheetName, offsetRow: 0, append: false) }
                                } label: {
                                    Text(sheetName)
                                        .font(.skein(size: 12, weight: selected ? .semibold : .medium))
                                        .foregroundStyle(selected ? palette.primaryButtonColors.foreground : palette.text)
                                        .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
                                        .frame(minHeight: 30)
                                        .background(
                                            Capsule()
                                                .fill(selected ? palette.primaryButtonColors.background : palette.surfaceHover)
                                        )
                                        .frame(minWidth: 44, minHeight: 44)
                                        .contentShape(Rectangle())
                                }
                                .buttonStyle(.plain)
                            }
                        }
                    }
                }

                HStack(spacing: SkeinWidgetTokens.space2) {
                    Text(skeinTr(locale, SkeinStr.table_preview_dims, rowCountDisplay, colCountDisplay))
                        .font(.skeinMono(size: 11, weight: .medium))
                        .foregroundStyle(palette.textMuted)
                        .lineLimit(1)

                    Spacer(minLength: SkeinWidgetTokens.space1)

                    Button {
                        let dto = MarkdownTableDto(headers: preview.headers, rows: preview.rows)
                        reviewCopyTextToClipboard(formatMarkdownTableTSV(dto))
                        copiedTsv = true
                        store.showToast(title: .key(SkeinStr.table_action_copied_excel), tone: .success)
                    } label: {
                        Label(
                            skeinTr(locale, copiedTsv ? SkeinStr.table_action_copied_excel : SkeinStr.table_action_copy_excel),
                            systemImage: copiedTsv ? "checkmark" : "doc.on.doc"
                        )
                        .font(.skein(size: 11.5, weight: .semibold))
                        .foregroundStyle(palette.primaryButtonColors.foreground)
                        .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
                        .frame(minHeight: 30)
                        .background(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD, style: .continuous)
                                .fill(palette.primaryButtonColors.background)
                        )
                        .frame(minWidth: 44, minHeight: 44)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)

                    Button {
                        shareCsv(preview)
                    } label: {
                        Label(skeinTr(locale, SkeinStr.table_action_share_csv), systemImage: "square.and.arrow.up")
                            .font(.skein(size: 11.5, weight: .semibold))
                            .foregroundStyle(palette.text)
                            .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
                            .frame(minHeight: 30)
                            .background(
                                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD, style: .continuous)
                                    .fill(palette.surfaceHover)
                            )
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(.horizontal, SkeinWidgetTokens.space3)
            .padding(.vertical, SkeinWidgetTokens.space2)
            .background(palette.surface)

            Rectangle().fill(palette.borderSubtle).frame(height: 0.5)

            ScrollView([.vertical, .horizontal], showsIndicators: true) {
                LazyVStack(alignment: .leading, spacing: 0, pinnedViews: [.sectionHeaders]) {
                    Section {
                        ForEach(Array(preview.rows.enumerated()), id: \.offset) { rowIdx, row in
                            HStack(spacing: 0) {
                                ForEach(preview.headers.indices, id: \.self) { col in
                                    let cellText = col < row.count ? row[col] : ""
                                    Text(cellText)
                                        .font(.skeinMono(size: 12, weight: .regular))
                                        .foregroundStyle(palette.text)
                                        .lineLimit(3)
                                        .frame(width: colWidths[col], alignment: .leading)
                                        .padding(.horizontal, SkeinWidgetTokens.space2)
                                        .padding(.vertical, SkeinWidgetTokens.spaceTight)
                                }
                            }
                            .background(rowIdx % 2 == 1 ? palette.surfaceInset.opacity(0.6) : palette.background)
                            .overlay(alignment: .bottom) {
                                Rectangle().fill(palette.borderSubtle.opacity(0.55)).frame(height: 0.5)
                            }
                        }
                    } header: {
                        HStack(spacing: 0) {
                            ForEach(preview.headers.indices, id: \.self) { col in
                                Text(preview.headers[col])
                                    .font(.skein(size: 12, weight: .semibold))
                                    .foregroundStyle(palette.text)
                                    .lineLimit(2)
                                    .frame(width: colWidths[col], alignment: .leading)
                                    .padding(.horizontal, SkeinWidgetTokens.space2)
                                    .padding(.vertical, SkeinWidgetTokens.space2)
                            }
                        }
                        .background(palette.surfaceInset)
                        .overlay(alignment: .bottom) {
                            Rectangle().fill(palette.borderSubtle).frame(height: 1)
                        }
                    }

                    if preview.truncated {
                        HStack(spacing: SkeinWidgetTokens.space3) {
                            Text(skeinTr(locale, SkeinStr.table_preview_truncated, preview.rows.count, preview.totalRows))
                                .font(.skein(size: 12, weight: .regular))
                                .foregroundStyle(palette.textMuted)
                            Button {
                                let nextOffset = preview.offsetRow + preview.rows.count
                                Task { await loadTable(sheet: preview.activeSheet, offsetRow: nextOffset, append: true) }
                            } label: {
                                Group {
                                    if isLoadingMoreRows {
                                        ProgressView().controlSize(.small)
                                    } else {
                                        Text(skeinTr(locale, SkeinStr.table_preview_load_more))
                                            .font(.skein(size: 12, weight: .semibold))
                                            .foregroundStyle(palette.accent)
                                    }
                                }
                                .padding(.horizontal, SkeinWidgetTokens.space3)
                                .frame(minHeight: 34)
                                .background(
                                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                                        .fill(palette.surfaceHover)
                                )
                                .frame(minWidth: 44, minHeight: 44)
                                .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            .disabled(isLoadingMoreRows)
                        }
                        .padding(SkeinWidgetTokens.space3)
                    }
                }
            }
            .textSelection(.enabled)
        }
    }

    private func binaryPreviewBody(mimeType: String, sizeBytes: Int64) -> some View {
        let resolvedMime = mimeType.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            ? reviewGuessMimeType(for: fileName)
            : mimeType
        let metaLine: String = {
            var parts: [String] = []
            if sizeBytes > 0 { parts.append(reviewFormatFileSize(sizeBytes)) }
            if !resolvedMime.isEmpty { parts.append(resolvedMime) }
            return parts.joined(separator: " · ")
        }()

        return VStack(spacing: SkeinWidgetTokens.space3) {
            Image(systemName: reviewFileExtensionLower(fileName) == "pdf" ? "doc.richtext" : "doc.fill")
                .font(.skein(size: 40, weight: .light))
                .foregroundStyle(palette.accent)

            Text(skeinTr(locale, SkeinStr.artifacts_binary_badge))
                .font(.skeinMono(size: 10.5, weight: .semibold))
                .foregroundStyle(palette.activeControlTint)
                .padding(.horizontal, SkeinWidgetTokens.space2)
                .padding(.vertical, 3)
                .background(Capsule().fill(palette.activeControlTint.opacity(0.14)))

            Text(fileName)
                .font(.skein(size: 16, weight: .semibold))
                .foregroundStyle(palette.text)
                .multilineTextAlignment(.center)

            Text(filePath)
                .font(.skeinMono(size: 11.5, weight: .regular))
                .foregroundStyle(palette.textMuted)
                .multilineTextAlignment(.center)

            if !metaLine.isEmpty {
                Text(metaLine)
                    .font(.skeinMono(size: 11, weight: .medium))
                    .foregroundStyle(palette.textMuted)
            }

            Button {
                Task { await shareFullFile() }
            } label: {
                Label(
                    skeinTr(locale, isDownloadingShare ? SkeinStr.artifacts_downloading : SkeinStr.artifacts_action_share),
                    systemImage: "square.and.arrow.up"
                )
                .font(.skein(size: 14, weight: .semibold))
                .foregroundStyle(palette.primaryButtonColors.foreground)
                .padding(.horizontal, SkeinWidgetTokens.space5)
                .frame(minWidth: 44, minHeight: 48)
                .background(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                        .fill(palette.primaryButtonColors.background)
                )
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(isDownloadingShare || hostId.isEmpty)
        }
        .padding(SkeinWidgetTokens.space5)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    // MARK: - Loading & Sharing

    private func loadContent() async {
        isLoading = true
        errorMessage = ""
        defer { isLoading = false }

        if isKnownNonPreviewableBinary {
            previewContent = .binary(
                mimeType: diffStat?.mimeType ?? reviewGuessMimeType(for: fileName),
                sizeBytes: diffStat?.sizeBytes ?? 0
            )
            return
        }

        if isSpreadsheet || isDocx {
            await loadTable(sheet: "", offsetRow: 0, append: false)
            return
        }

        if isRasterImage {
            do {
                let res = try await store.reviewDownloadWorkspaceFile(
                    hostId: hostId,
                    projectId: projectId,
                    worktreeId: worktreeId,
                    filePath: filePath,
                    chunkSize: 65_536,
                    maxBytes: Self.imagePreviewLimitBytes
                )
                completeFileData = res.data
                resolvedFileName = res.meta.name
                previewContent = .rasterImage(res.data)
            } catch {
                errorMessage = reviewLocalizedDownloadError(error, locale: locale)
            }
            return
        }

        do {
            let res = try await reviewReadWorkspacePreviewBytes(
                store: store,
                hostId: hostId,
                projectId: projectId,
                worktreeId: worktreeId,
                filePath: filePath,
                maxBytes: Self.textPreviewLimitBytes
            )
            resolvedFileName = res.meta.name
            let loadedBytes = Int64(res.data.count)
            let totalBytes = max(res.meta.sizeBytes, diffStat?.sizeBytes ?? 0)
            let isTruncated = !res.reachedEOF || (totalBytes > 0 && loadedBytes < totalBytes)
            let mime = res.meta.mimeType.isEmpty ? (diffStat?.mimeType ?? "") : res.meta.mimeType

            if !isTruncated {
                completeFileData = res.data
            }

            if reviewLooksLikeBinaryData(res.data, mimeType: mime, path: filePath, truncated: isTruncated) {
                previewContent = .binary(mimeType: mime, sizeBytes: max(totalBytes, loadedBytes))
            } else if let text = reviewDecodeUTF8Preview(res.data, truncated: isTruncated) {
                previewContent = .text(
                    content: text,
                    truncated: isTruncated,
                    isSvg: isSvg,
                    loadedBytes: loadedBytes,
                    totalBytes: totalBytes
                )
            } else {
                previewContent = .binary(mimeType: mime, sizeBytes: max(totalBytes, loadedBytes))
            }
        } catch {
            errorMessage = reviewLocalizedDownloadError(error, locale: locale)
        }
    }

    private func loadTable(sheet: String, offsetRow: Int, append: Bool) async {
        if append {
            isLoadingMoreRows = true
        } else {
            isLoading = true
            errorMessage = ""
        }
        defer {
            isLoading = false
            isLoadingMoreRows = false
        }
        do {
            let next = try await store.client.previewWorkspaceTable(
                hostId: hostId,
                projectId: projectId,
                worktreeId: worktreeId,
                filePath: filePath,
                sheet: sheet,
                offsetRow: offsetRow,
                maxRows: 100,
                maxCols: 24
            )
            if append, case .table(var existing) = previewContent {
                existing.rows.append(contentsOf: next.rows)
                existing.truncated = next.truncated
                existing.totalRows = max(existing.totalRows, next.totalRows)
                previewContent = .table(existing)
            } else if !next.headers.isEmpty {
                previewContent = .table(next)
            } else if !next.textPreview.isEmpty {
                previewContent = .document(next.textPreview)
            } else {
                previewContent = .binary(
                    mimeType: diffStat?.mimeType ?? reviewGuessMimeType(for: fileName),
                    sizeBytes: diffStat?.sizeBytes ?? 0
                )
            }
        } catch {
            if !append && (isDocx || !reviewIsSpreadsheetTableExtension(fileName)) {
                previewContent = .binary(
                    mimeType: diffStat?.mimeType ?? reviewGuessMimeType(for: fileName),
                    sizeBytes: diffStat?.sizeBytes ?? 0
                )
            } else {
                errorMessage = SkeinErrorLocalizer.fromError(error).resolve(localeTag: locale)
            }
        }
    }

    private func shareCsv(_ preview: WorkspaceTablePreview) {
        let dto = MarkdownTableDto(headers: preview.headers, rows: preview.rows)
        let csv = formatMarkdownTableCSV(dto, withBom: true)
        let base = (fileName as NSString).deletingPathExtension
        let csvName = preview.activeSheet.isEmpty ? "\(base).csv" : "\(base)_\(preview.activeSheet).csv"
        do {
            let url = try reviewWriteTempShareFile(fileName: csvName, data: Data(csv.utf8))
            shareItem = ReviewShareItem(url: url)
        } catch {
            store.showToast(title: .key(SkeinStr.file_share_failed), tone: .danger)
        }
    }

    private func shareFullFile() async {
        guard !isDownloadingShare else { return }
        if let completeFileData, !completeFileData.isEmpty {
            do {
                let name = resolvedFileName.isEmpty ? fileName : resolvedFileName
                let url = try reviewWriteTempShareFile(fileName: name, data: completeFileData)
                shareItem = ReviewShareItem(url: url)
            } catch {
                store.showToast(title: .key(SkeinStr.file_share_failed), tone: .danger)
            }
            return
        }
        guard !hostId.isEmpty else {
            store.showToast(title: .key(SkeinStr.settings_notif_push_status_offline), tone: .danger)
            return
        }
        isDownloadingShare = true
        defer { isDownloadingShare = false }
        do {
            let result = try await store.reviewDownloadWorkspaceFile(
                hostId: hostId,
                projectId: projectId,
                worktreeId: worktreeId,
                filePath: filePath
            )
            completeFileData = result.data
            let name = result.meta.name.isEmpty ? fileName : result.meta.name
            resolvedFileName = name
            let url = try reviewWriteTempShareFile(fileName: name, data: result.data)
            shareItem = ReviewShareItem(url: url)
        } catch let error as WorkspaceFileTooLargeError {
            let mb = max(1, Int(error.limitBytes / (1024 * 1024)))
            store.showToast(title: .key(SkeinStr.composer_attachment_too_large, [String(mb)]), tone: .danger)
        } catch is WorkspaceFileIncompleteError {
            store.showToast(title: .key(SkeinStr.composer_attachment_read_failed), tone: .danger)
        } catch {
            store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
        }
    }
}
