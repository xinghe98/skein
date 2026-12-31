import Foundation
import SwiftUI
#if canImport(UIKit)
import UIKit
#endif

private struct ArtifactPreviewTarget: Identifiable, Sendable {
    let path: String
    var id: String { path }
}

private struct ArtifactBackupFilterTarget: Identifiable, Sendable {
    let filePath: String
    var id: String { filePath.isEmpty ? "__all__" : filePath }
}

private let artifactFilterCategories: [(id: String, labelKey: String)] = [
    ("", SkeinStr.artifacts_filter_all),
    (ProtocolConstants.artifactCategorySpreadsheet, SkeinStr.artifacts_filter_spreadsheet),
    (ProtocolConstants.artifactCategoryDocument, SkeinStr.artifacts_filter_document),
    (ProtocolConstants.artifactCategoryPresentation, SkeinStr.artifacts_filter_presentation),
    (ProtocolConstants.artifactCategoryPdf, SkeinStr.artifacts_filter_pdf),
    (ProtocolConstants.artifactCategoryImage, SkeinStr.artifacts_filter_image)
]

/// Office & Non-Git workspace artifacts pane: category filters, search, Office toolchain probe,
/// spreadsheet/document/image previews, pre-overwrite backup restore with confirmation,
/// and E2EE chunked download + native iOS Share Sheet.
@MainActor
public struct ArtifactsPane: View {
    public let session: Session
    public let project: Project?
    public let worktree: WorktreeInfo?

    @Binding private var cachedResult: WorkspaceArtifactsResult?

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    @State private var localResult: WorkspaceArtifactsResult?
    @State private var searchQuery: String = ""
    @State private var selectedCategory: String = ""
    @State private var isLoading: Bool = false
    @State private var downloadingPath: String?
    @State private var toolchainReport: OfficeToolchainReport?
    @State private var isProbingToolchain: Bool = false
    @State private var previewTarget: ArtifactPreviewTarget?
    @State private var backupFilterTarget: ArtifactBackupFilterTarget?
    @State private var shareItem: ReviewShareItem?

    public init(
        session: Session,
        project: Project?,
        worktree: WorktreeInfo?,
        cachedResult: Binding<WorkspaceArtifactsResult?> = .constant(nil)
    ) {
        self.session = session
        self.project = project
        self.worktree = worktree
        self._cachedResult = cachedResult
    }

    private var hostId: String {
        store.reviewResolveHostId(session.hostId)
    }

    private var worktreeId: String {
        if let id = worktree?.id, !id.isEmpty { return id }
        return session.worktreeId
    }

    private var canLoad: Bool {
        !hostId.isEmpty && (!session.projectId.isEmpty || !worktreeId.isEmpty)
    }

    private var effectiveArtifacts: [ArtifactInfo] {
        let raw = (cachedResult ?? localResult)?.artifacts ?? []
        let q = searchQuery.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        return raw.filter { item in
            let catOk = selectedCategory.isEmpty || item.category.lowercased() == selectedCategory.lowercased()
            let queryOk = q.isEmpty || item.name.lowercased().contains(q) || item.path.lowercased().contains(q)
            return catOk && queryOk
        }
    }

    public var body: some View {
        VStack(spacing: 0) {
            headerSection

            if isLoading && effectiveArtifacts.isEmpty {
                ProgressView()
                    .tint(palette.accent)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                ScrollView {
                    LazyVStack(spacing: SkeinWidgetTokens.space2) {
                        toolchainStatusCard

                        if effectiveArtifacts.isEmpty {
                            emptyState
                                .padding(.top, SkeinWidgetTokens.space5)
                        } else {
                            ForEach(effectiveArtifacts, id: \.path) { artifact in
                                artifactCard(artifact)
                            }
                        }
                    }
                    .padding(.horizontal, SkeinWidgetTokens.space3)
                    .padding(.vertical, SkeinWidgetTokens.spaceTight)
                }
            }
        }
        .background(palette.background)
        .task(id: "\(hostId)|\(session.projectId)|\(worktreeId)|\(selectedCategory)|\(searchQuery)") {
            if canLoad {
                await loadArtifacts()
            }
        }
        .task(id: "probe:\(hostId)") {
            if !hostId.isEmpty && toolchainReport == nil {
                await probeToolchain(force: false)
            }
        }
        .sheet(item: $previewTarget) { target in
            ArtifactPreviewSheet(
                hostId: hostId,
                projectId: session.projectId,
                worktreeId: worktreeId,
                filePath: target.path
            )
            .environmentObject(store)
            .environment(\.skeinPalette, palette)
            .environment(\.skeinLocale, locale)
        }
        .sheet(item: $backupFilterTarget) { target in
            WorkspaceBackupsSheet(
                hostId: hostId,
                projectId: session.projectId,
                worktreeId: worktreeId,
                filterPath: target.filePath
            )
            .environmentObject(store)
            .environment(\.skeinPalette, palette)
            .environment(\.skeinLocale, locale)
        }
        .sheet(item: $shareItem) { item in
            #if canImport(UIKit)
            ReviewShareSheet(items: [item.url])
                .presentationDetents([.medium, .large])
            #endif
        }
    }

    // MARK: - Header & Filters

    private var headerSection: some View {
        VStack(spacing: SkeinWidgetTokens.spaceTight) {
            HStack(spacing: SkeinWidgetTokens.space2) {
                HStack(spacing: SkeinWidgetTokens.spaceTight) {
                    Image(systemName: "magnifyingglass")
                        .font(.skein(size: 13, weight: .medium))
                        .foregroundStyle(palette.textMuted)
                    TextField(
                        "",
                        text: $searchQuery,
                        prompt: Text(skeinTr(locale, SkeinStr.artifacts_search_placeholder))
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

                if canLoad {
                    Button {
                        backupFilterTarget = ArtifactBackupFilterTarget(filePath: "")
                    } label: {
                        Image(systemName: "clock.arrow.circlepath")
                            .font(.skein(size: 14, weight: .medium))
                            .foregroundStyle(palette.text)
                            .frame(width: 44, height: 44)
                            .background(Circle().fill(palette.surfaceHover).frame(width: 30, height: 30))
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(skeinTr(locale, SkeinStr.artifacts_action_backups))

                    Button {
                        Task { await loadArtifacts() }
                    } label: {
                        Image(systemName: "arrow.clockwise")
                            .font(.skein(size: 13, weight: .semibold))
                            .foregroundStyle(palette.text)
                            .frame(width: 44, height: 44)
                            .background(Circle().fill(palette.surfaceHover).frame(width: 30, height: 30))
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .disabled(isLoading)
                    .accessibilityLabel(skeinTr(locale, SkeinStr.common_refresh))
                }
            }

            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: SkeinWidgetTokens.spaceTight) {
                    ForEach(artifactFilterCategories, id: \.id) { cat in
                        let selected = selectedCategory == cat.id
                        Button {
                            selectedCategory = cat.id
                        } label: {
                            Text(skeinTr(locale, cat.labelKey))
                                .font(.skein(size: 11.5, weight: selected ? .semibold : .medium))
                                .foregroundStyle(selected ? palette.primaryButtonColors.foreground : palette.text)
                                .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
                                .frame(minHeight: 28)
                                .background(
                                    Capsule()
                                        .fill(selected ? palette.primaryButtonColors.background : palette.surface)
                                        .overlay(
                                            Capsule().strokeBorder(selected ? Color.clear : palette.borderSubtle, lineWidth: SkeinWidgetTokens.borderResting)
                                        )
                                )
                                .frame(minWidth: 44, minHeight: 44)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
        }
        .padding(.horizontal, SkeinWidgetTokens.space3)
        .padding(.vertical, SkeinWidgetTokens.space1)
    }

    // MARK: - Office Toolchain Probe Card

    private var toolchainStatusCard: some View {
        let readyCount = toolchainReport?.tools.filter(\.available).count ?? 0
        let totalCount = toolchainReport?.tools.count ?? 0
        let pythonReady = toolchainReport?.pythonAvailable ?? false
        let summaryText: String = {
            if let report = toolchainReport, !report.tools.isEmpty {
                return skeinTr(locale, SkeinStr.settings_office_toolchain_ready_count, readyCount, totalCount)
            }
            return skeinTr(locale, SkeinStr.settings_office_toolchain_empty)
        }()

        return HStack(spacing: SkeinWidgetTokens.spaceSnug) {
            ZStack {
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                    .fill((pythonReady ? palette.badgeSuccess : palette.badgeWarning).opacity(0.14))
                Image(systemName: pythonReady ? "checkmark.seal.fill" : "wrench.and.screwdriver")
                    .font(.skein(size: 15, weight: .semibold))
                    .foregroundStyle(pythonReady ? palette.badgeSuccess : palette.badgeWarning)
            }
            .frame(width: 34, height: 34)

            VStack(alignment: .leading, spacing: 2) {
                Text(skeinTr(locale, SkeinStr.settings_office_toolchain_section))
                    .font(.skein(size: 12.5, weight: .semibold))
                    .foregroundStyle(palette.text)
                Text(summaryText)
                    .font(.skeinMono(size: 10.5, weight: .regular))
                    .foregroundStyle(palette.textMuted)
                    .lineLimit(1)
            }

            Spacer(minLength: SkeinWidgetTokens.space1)

            Button {
                Task { await probeToolchain(force: true) }
            } label: {
                Group {
                    if isProbingToolchain {
                        ProgressView()
                            .controlSize(.small)
                            .tint(palette.accent)
                    } else {
                        Text(skeinTr(locale, SkeinStr.settings_office_toolchain_probe_btn))
                            .font(.skein(size: 11.5, weight: .semibold))
                            .foregroundStyle(palette.accent)
                    }
                }
                .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
                .frame(minWidth: 44, minHeight: 44)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(hostId.isEmpty || isProbingToolchain)
        }
        .padding(.horizontal, SkeinWidgetTokens.space3)
        .padding(.vertical, SkeinWidgetTokens.space2)
        .background(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                .fill(palette.surface)
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                        .strokeBorder(palette.borderSubtle, lineWidth: SkeinWidgetTokens.borderResting)
                )
        )
    }

    // MARK: - Artifact Card

    private func artifactCard(_ artifact: ArtifactInfo) -> some View {
        let displayName = artifact.name.isEmpty ? reviewFileBasename(artifact.path) : artifact.name
        let dirPath = reviewFileDirectory(artifact.path)
        let isDownloading = (downloadingPath == artifact.path)
        let canInlinePreview = artifact.previewable ||
            reviewIsSpreadsheetExtension(displayName) ||
            reviewIsImageExtension(displayName) ||
            reviewIsDocumentPreviewExtension(displayName)

        let metaParts: [String] = {
            var out: [String] = []
            if !dirPath.isEmpty && dirPath != displayName { out.append(dirPath) }
            if artifact.sizeBytes > 0 { out.append(reviewFormatFileSize(artifact.sizeBytes)) }
            if !artifact.modifiedAt.isEmpty {
                let short = String(artifact.modifiedAt.prefix(16)).replacingOccurrences(of: "T", with: " ")
                out.append(short)
            }
            return out
        }()

        return VStack(spacing: 0) {
            Button {
                if canInlinePreview {
                    previewTarget = ArtifactPreviewTarget(path: artifact.path)
                } else {
                    Task { await downloadAndShare(artifact: artifact) }
                }
            } label: {
                HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                    ZStack {
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                            .fill(palette.activeControlTint.opacity(0.14))
                        Image(systemName: artifactCategorySymbol(category: artifact.category, fileName: displayName))
                            .font(.skein(size: 16, weight: .medium))
                            .foregroundStyle(palette.activeControlTint)
                    }
                    .frame(width: 36, height: 36)

                    VStack(alignment: .leading, spacing: 2) {
                        Text(displayName)
                            .font(.skein(size: 13.5, weight: .semibold))
                            .foregroundStyle(palette.text)
                            .lineLimit(1)
                        if !metaParts.isEmpty {
                            Text(metaParts.joined(separator: " · "))
                                .font(.skeinMono(size: 10.5, weight: .regular))
                                .foregroundStyle(palette.textMuted)
                                .lineLimit(1)
                        }
                    }

                    Spacer(minLength: SkeinWidgetTokens.space1)

                    VStack(alignment: .trailing, spacing: 3) {
                        Text(artifactCategoryLabel(artifact.category))
                            .font(.skeinMono(size: 10, weight: .semibold))
                            .foregroundStyle(palette.activeControlTint)
                            .padding(.horizontal, 6)
                            .padding(.vertical, 2)
                            .background(Capsule().fill(palette.activeControlTint.opacity(0.14)))
                        if artifact.hasBackup {
                            Text(skeinTr(locale, SkeinStr.artifacts_backup_badge))
                                .font(.skeinMono(size: 9.5, weight: .semibold))
                                .foregroundStyle(palette.badgeSuccess)
                                .padding(.horizontal, 6)
                                .padding(.vertical, 1)
                                .background(Capsule().fill(palette.badgeSuccess.opacity(0.14)))
                        }
                    }
                }
                .padding(SkeinWidgetTokens.space3)
                .frame(minHeight: 48)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            Rectangle()
                .fill(palette.borderSubtle)
                .frame(height: 0.5)

            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: SkeinWidgetTokens.spaceTight) {
                    if canInlinePreview {
                        actionChip(
                            label: skeinTr(locale, SkeinStr.artifacts_action_preview),
                            systemImage: "eye",
                            accent: true,
                            enabled: true
                        ) {
                            previewTarget = ArtifactPreviewTarget(path: artifact.path)
                        }
                    }

                    actionChip(
                        label: skeinTr(locale, isDownloading ? SkeinStr.artifacts_downloading : SkeinStr.artifacts_action_share),
                        systemImage: "square.and.arrow.up",
                        accent: !canInlinePreview,
                        enabled: !isDownloading
                    ) {
                        Task { await downloadAndShare(artifact: artifact) }
                    }

                    if artifact.hasBackup {
                        actionChip(
                            label: skeinTr(locale, SkeinStr.artifacts_action_backups),
                            systemImage: "clock.arrow.circlepath",
                            accent: false,
                            enabled: true
                        ) {
                            backupFilterTarget = ArtifactBackupFilterTarget(filePath: artifact.path)
                        }
                    }
                }
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .padding(.vertical, SkeinWidgetTokens.space1)
            }
        }
        .background(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                .fill(palette.surface)
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                        .strokeBorder(palette.borderSubtle, lineWidth: SkeinWidgetTokens.borderResting)
                )
        )
    }

    private func actionChip(
        label: String,
        systemImage: String,
        accent: Bool,
        enabled: Bool,
        action: @escaping () -> Void
    ) -> some View {
        Button(action: action) {
            HStack(spacing: SkeinWidgetTokens.space1) {
                Image(systemName: systemImage)
                    .font(.skein(size: 11.5, weight: .semibold))
                Text(label)
                    .font(.skein(size: 12, weight: .semibold))
                    .lineLimit(1)
            }
            .foregroundStyle(accent ? palette.primaryButtonColors.foreground : palette.text)
            .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
            .frame(minHeight: 30)
            .background(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                    .fill(accent ? palette.primaryButtonColors.background : palette.surfaceHover)
            )
            .frame(minWidth: 44, minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(!enabled)
        .opacity(enabled ? 1.0 : 0.45)
    }

    private var emptyState: some View {
        VStack(spacing: SkeinWidgetTokens.space3) {
            Image(systemName: "tray")
                .font(.skein(size: 32, weight: .light))
                .foregroundStyle(palette.textMuted)
            Text(skeinTr(locale, SkeinStr.artifacts_empty_title))
                .font(.skein(size: 15, weight: .semibold))
                .foregroundStyle(palette.text)
            Text(skeinTr(locale, SkeinStr.artifacts_empty_body))
                .font(.skein(size: 13, weight: .regular))
                .foregroundStyle(palette.textMuted)
                .multilineTextAlignment(.center)
                .padding(.horizontal, SkeinWidgetTokens.space5)
        }
        .frame(maxWidth: .infinity)
    }

    // MARK: - Actions

    private func loadArtifacts() async {
        guard canLoad else { return }
        isLoading = true
        defer { isLoading = false }
        if let res = try? await store.client.listWorkspaceArtifacts(
            hostId: hostId,
            projectId: session.projectId,
            worktreeId: worktreeId,
            query: searchQuery,
            category: selectedCategory,
            limit: 200
        ) {
            localResult = res
            cachedResult = res
        }
    }

    private func probeToolchain(force: Bool) async {
        guard !hostId.isEmpty else { return }
        isProbingToolchain = true
        defer { isProbingToolchain = false }
        if let report = try? await store.client.probeOfficeToolchain(hostId: hostId, force: force) {
            toolchainReport = report
        }
    }

    private func downloadAndShare(artifact: ArtifactInfo) async {
        guard canLoad, downloadingPath == nil else { return }
        downloadingPath = artifact.path
        defer { downloadingPath = nil }
        do {
            let result = try await store.reviewDownloadWorkspaceFile(
                hostId: hostId,
                projectId: session.projectId,
                worktreeId: worktreeId,
                filePath: artifact.path
            )
            let name = result.meta.name.isEmpty ? (artifact.name.isEmpty ? reviewFileBasename(artifact.path) : artifact.name) : result.meta.name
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

    private func artifactCategorySymbol(category: String, fileName: String) -> String {
        let norm = category.lowercased()
        if norm == ProtocolConstants.artifactCategorySpreadsheet || reviewIsSpreadsheetExtension(fileName) {
            return "tablecells"
        }
        if norm == ProtocolConstants.artifactCategoryPdf || reviewFileExtensionLower(fileName) == "pdf" {
            return "doc.richtext"
        }
        if norm == ProtocolConstants.artifactCategoryPresentation || ["pptx", "ppt", "odp"].contains(reviewFileExtensionLower(fileName)) {
            return "play.rectangle"
        }
        if norm == ProtocolConstants.artifactCategoryImage || reviewIsImageExtension(fileName) {
            return "photo"
        }
        return "doc.text"
    }

    private func artifactCategoryLabel(_ category: String) -> String {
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
}

// MARK: - Artifact Preview Sheet (Spreadsheet / Document / Image / Download+Share)

@MainActor
private struct ArtifactPreviewSheet: View {
    private static let svgPreviewLimitBytes: Int64 = 2 * 1024 * 1024

    let hostId: String
    let projectId: String
    let worktreeId: String
    let filePath: String

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.dismiss) private var dismiss

    @State private var isLoading: Bool = false
    @State private var isLoadingMore: Bool = false
    @State private var isDownloading: Bool = false
    @State private var errorMessage: String = ""
    @State private var tablePreview: WorkspaceTablePreview?
    @State private var imageData: Data = Data()
    @State private var imageZoom: CGFloat = 1.0
    @State private var svgTextContent: String = ""
    @State private var svgTruncated: Bool = false
    @State private var svgLoadedBytes: Int64 = 0
    @State private var svgTotalBytes: Int64 = 0
    @State private var svgCopied: Bool = false
    @State private var forcedBinaryFallback: Bool = false
    @State private var copiedTsv: Bool = false
    @State private var shareItem: ReviewShareItem?

    private var fileName: String {
        let base = reviewFileBasename(filePath)
        return base.isEmpty ? filePath : base
    }

    private var isSheet: Bool { reviewIsSpreadsheetExtension(fileName) }
    private var isRasterImage: Bool { reviewUsesRasterImagePreview(fileName) }
    private var isSvg: Bool { reviewFileExtensionLower(fileName) == "svg" }
    private var isDoc: Bool { reviewIsDocumentPreviewExtension(fileName) }

    var body: some View {
        NavigationStack {
            Group {
                if isLoading {
                    ProgressView()
                        .tint(palette.accent)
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
                            Task { await loadInitialPreview() }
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
                } else if forcedBinaryFallback {
                    binaryFallbackView
                } else if isRasterImage {
                    imagePreviewView
                } else if isSvg {
                    svgSourcePreviewView
                } else if let preview = tablePreview, !preview.headers.isEmpty {
                    spreadsheetPreviewView(preview)
                } else if let preview = tablePreview, !preview.textPreview.isEmpty {
                    documentPreviewView(preview.textPreview)
                } else if isSheet {
                    Text(skeinTr(locale, SkeinStr.table_preview_empty))
                        .font(.skein(size: 13, weight: .regular))
                        .foregroundStyle(palette.textMuted)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    binaryFallbackView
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
                    if isSvg && !forcedBinaryFallback && !svgTextContent.isEmpty {
                        Button {
                            reviewCopyTextToClipboard(svgTextContent)
                            svgCopied = true
                            store.showToast(title: .key(SkeinStr.common_copied), tone: .success)
                        } label: {
                            Image(systemName: svgCopied ? "checkmark" : "doc.on.doc")
                                .font(.skein(size: 14, weight: .medium))
                                .foregroundStyle(svgTruncated ? palette.textMuted : palette.text)
                                .frame(minWidth: 44, minHeight: 44)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .disabled(svgTruncated)
                        .opacity(svgTruncated ? 0.45 : 1.0)
                        .accessibilityLabel(skeinTr(locale, SkeinStr.common_copy))
                    }
                    Button {
                        Task { await downloadAndShareOriginal() }
                    } label: {
                        Group {
                            if isDownloading {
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
                    .disabled(isDownloading)
                    .accessibilityLabel(skeinTr(locale, SkeinStr.artifacts_action_share))
                }
            }
            .task {
                await loadInitialPreview()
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

    // MARK: - Spreadsheet Grid

    private func spreadsheetPreviewView(_ preview: WorkspaceTablePreview) -> some View {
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
                                    if isLoadingMore {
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
                            .disabled(isLoadingMore)
                        }
                        .padding(SkeinWidgetTokens.space3)
                    }
                }
            }
            .textSelection(.enabled)
        }
    }

    // MARK: - Document / Image / Binary Views

    private var svgSourcePreviewView: some View {
        VStack(spacing: 0) {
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

            if svgTruncated {
                HStack(spacing: SkeinWidgetTokens.space2) {
                    Image(systemName: "exclamationmark.triangle.fill")
                        .font(.skein(size: 13, weight: .semibold))
                        .foregroundStyle(palette.badgeWarning)
                    Text(skeinTr(locale, SkeinStr.timeline_activity_output_truncated, svgTextContent.count))
                        .font(.skein(size: 12, weight: .medium))
                        .foregroundStyle(palette.text)
                    Spacer(minLength: SkeinWidgetTokens.space1)
                    if svgTotalBytes > 0 {
                        Text("\(reviewFormatFileSize(svgLoadedBytes)) / \(reviewFormatFileSize(svgTotalBytes))")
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
                Text(svgTextContent.isEmpty ? " " : svgTextContent)
                    .font(.skeinMono(size: 12, weight: .regular))
                    .foregroundStyle(palette.text)
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .topLeading)
                    .padding(SkeinWidgetTokens.space3)
            }
        }
    }

    private func documentPreviewView(_ text: String) -> some View {
        ScrollView([.vertical], showsIndicators: true) {
            Text(text)
                .font(.skein(size: 14, weight: .regular))
                .foregroundStyle(palette.text)
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(SkeinWidgetTokens.space4)
        }
    }

    private var imagePreviewView: some View {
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
                if let uiImage = UIImage(data: imageData) {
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

    private var binaryFallbackView: some View {
        VStack(spacing: SkeinWidgetTokens.space4) {
            Image(systemName: "doc")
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
            Text(filePath)
                .font(.skeinMono(size: 11.5, weight: .regular))
                .foregroundStyle(palette.textMuted)
                .multilineTextAlignment(.center)
            Text(reviewGuessMimeType(for: fileName))
                .font(.skeinMono(size: 11, weight: .medium))
                .foregroundStyle(palette.textMuted)
            Button {
                Task { await downloadAndShareOriginal() }
            } label: {
                Label(skeinTr(locale, isDownloading ? SkeinStr.artifacts_downloading : SkeinStr.artifacts_action_share), systemImage: "square.and.arrow.up")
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
            .disabled(isDownloading)
        }
        .padding(SkeinWidgetTokens.space5)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    // MARK: - Actions

    private func loadInitialPreview() async {
        errorMessage = ""
        forcedBinaryFallback = false
        if isRasterImage {
            isLoading = true
            defer { isLoading = false }
            do {
                let res = try await store.reviewDownloadWorkspaceFile(
                    hostId: hostId,
                    projectId: projectId,
                    worktreeId: worktreeId,
                    filePath: filePath,
                    maxBytes: 10 * 1024 * 1024
                )
                imageData = res.data
            } catch {
                errorMessage = reviewLocalizedDownloadError(error, locale: locale)
            }
        } else if isSvg {
            isLoading = true
            defer { isLoading = false }
            do {
                let res = try await reviewReadWorkspacePreviewBytes(
                    store: store,
                    hostId: hostId,
                    projectId: projectId,
                    worktreeId: worktreeId,
                    filePath: filePath,
                    maxBytes: Self.svgPreviewLimitBytes
                )
                let loaded = Int64(res.data.count)
                let total = res.meta.sizeBytes
                let truncated = !res.reachedEOF || (total > 0 && loaded < total)
                if reviewLooksLikeBinaryData(res.data, mimeType: res.meta.mimeType, path: filePath, truncated: truncated) {
                    forcedBinaryFallback = true
                } else if let text = reviewDecodeUTF8Preview(res.data, truncated: truncated) {
                    svgTextContent = text
                    svgTruncated = truncated
                    svgLoadedBytes = loaded
                    svgTotalBytes = total
                } else {
                    forcedBinaryFallback = true
                }
            } catch {
                errorMessage = reviewLocalizedDownloadError(error, locale: locale)
            }
        } else if isSheet || isDoc {
            await loadTable(sheet: "", offsetRow: 0, append: false)
        } else {
            forcedBinaryFallback = true
        }
    }

    private func loadTable(sheet: String, offsetRow: Int, append: Bool) async {
        if append {
            isLoadingMore = true
        } else {
            isLoading = true
            errorMessage = ""
        }
        defer {
            isLoading = false
            isLoadingMore = false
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
            if append, var existing = tablePreview {
                existing.rows.append(contentsOf: next.rows)
                existing.truncated = next.truncated
                existing.totalRows = max(existing.totalRows, next.totalRows)
                tablePreview = existing
            } else {
                tablePreview = next
            }
        } catch {
            if !append && !reviewSupportsWorkspaceTablePreview(fileName) {
                forcedBinaryFallback = true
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

    private func downloadAndShareOriginal() async {
        guard !isDownloading else { return }
        isDownloading = true
        defer { isDownloading = false }
        do {
            let res = try await store.reviewDownloadWorkspaceFile(
                hostId: hostId,
                projectId: projectId,
                worktreeId: worktreeId,
                filePath: filePath
            )
            let name = res.meta.name.isEmpty ? fileName : res.meta.name
            let url = try reviewWriteTempShareFile(fileName: name, data: res.data)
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

// MARK: - Binary Pre-Overwrite Backups Sheet

@MainActor
private struct WorkspaceBackupsSheet: View {
    let hostId: String
    let projectId: String
    let worktreeId: String
    let filterPath: String

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.dismiss) private var dismiss

    @State private var backups: [WorkspaceBackupEntry] = []
    @State private var isLoading: Bool = true
    @State private var restoringId: String?
    @State private var pendingRestoreEntry: WorkspaceBackupEntry?

    var body: some View {
        NavigationStack {
            Group {
                if isLoading {
                    ProgressView()
                        .tint(palette.accent)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else if backups.isEmpty {
                    Text(skeinTr(locale, SkeinStr.backups_empty))
                        .font(.skein(size: 13.5, weight: .regular))
                        .foregroundStyle(palette.textMuted)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    ScrollView {
                        LazyVStack(spacing: 1) {
                            ForEach(backups) { entry in
                                backupRow(entry)
                            }
                        }
                        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous))
                        .overlay(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                                .strokeBorder(palette.borderSubtle, lineWidth: SkeinWidgetTokens.borderResting)
                        )
                        .padding(SkeinWidgetTokens.space3)
                    }
                }
            }
            .background(palette.background.ignoresSafeArea())
            .navigationTitle(skeinTr(locale, SkeinStr.backups_sheet_title))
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
            }
            .task {
                await loadBackups()
            }
            .confirmationDialog(
                skeinTr(locale, SkeinStr.backups_sheet_title),
                isPresented: Binding(
                    get: { pendingRestoreEntry != nil },
                    set: { if !$0 { pendingRestoreEntry = nil } }
                ),
                titleVisibility: .visible
            ) {
                if let entry = pendingRestoreEntry {
                    Button(skeinTr(locale, SkeinStr.backups_restore_btn)) {
                        Task { await restore(entry) }
                    }
                }
                Button(skeinTr(locale, SkeinStr.common_cancel), role: .cancel) {
                    pendingRestoreEntry = nil
                }
            } message: {
                if let entry = pendingRestoreEntry {
                    Text(reviewFileBasename(entry.originalPath))
                }
            }
        }
        .presentationDetents([.medium, .large])
        .presentationDragIndicator(.visible)
    }

    private func backupRow(_ entry: WorkspaceBackupEntry) -> some View {
        let baseName = reviewFileBasename(entry.originalPath)
        let reasonText = entry.reason.isEmpty ? skeinTr(locale, SkeinStr.backups_reason_pre_edit) : entry.reason
        let meta: String = {
            var parts: [String] = []
            if !entry.createdAt.isEmpty {
                parts.append(String(entry.createdAt.prefix(19)).replacingOccurrences(of: "T", with: " "))
            }
            if entry.sizeBytes > 0 { parts.append(reviewFormatFileSize(entry.sizeBytes)) }
            parts.append(reasonText)
            return parts.joined(separator: " · ")
        }()

        return HStack(spacing: SkeinWidgetTokens.spaceSnug) {
            VStack(alignment: .leading, spacing: 2) {
                Text(baseName.isEmpty ? entry.originalPath : baseName)
                    .font(.skein(size: 13.5, weight: .semibold))
                    .foregroundStyle(palette.text)
                    .lineLimit(1)
                Text(meta)
                    .font(.skeinMono(size: 10.5, weight: .regular))
                    .foregroundStyle(palette.textMuted)
                    .lineLimit(2)
            }
            Spacer(minLength: SkeinWidgetTokens.space1)
            Button {
                pendingRestoreEntry = entry
            } label: {
                Group {
                    if restoringId == entry.id {
                        ProgressView().controlSize(.small)
                    } else {
                        Label(skeinTr(locale, SkeinStr.backups_restore_btn), systemImage: "arrow.counterclockwise")
                            .font(.skein(size: 12, weight: .semibold))
                            .foregroundStyle(palette.accent)
                    }
                }
                .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
                .frame(minHeight: 32)
                .background(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                        .fill(palette.surfaceHover)
                )
                .frame(minWidth: 44, minHeight: 44)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(restoringId != nil)
        }
        .padding(.horizontal, SkeinWidgetTokens.space3)
        .padding(.vertical, SkeinWidgetTokens.space2)
        .background(palette.surface)
    }

    private func loadBackups() async {
        isLoading = true
        defer { isLoading = false }
        if let list = try? await store.client.listWorkspaceBackups(
            hostId: hostId,
            projectId: projectId,
            worktreeId: worktreeId,
            filePath: filterPath
        ) {
            backups = list
        }
    }

    private func restore(_ entry: WorkspaceBackupEntry) async {
        restoringId = entry.id
        defer { restoringId = nil }
        do {
            _ = try await store.client.restoreWorkspaceBackup(
                hostId: hostId,
                projectId: projectId,
                worktreeId: worktreeId,
                backupId: entry.id
            )
            let name = reviewFileBasename(entry.originalPath)
            store.showToast(
                title: .key(SkeinStr.backups_restored_toast, [name.isEmpty ? entry.originalPath : name]),
                tone: .success
            )
            pendingRestoreEntry = nil
            dismiss()
        } catch {
            store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
        }
    }
}
