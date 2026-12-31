import Foundation
import SwiftUI

private struct ActiveDiffNoteTarget: Equatable, Identifiable {
    let filePath: String
    let hunkIndex: Int
    let side: String
    let lineNo: Int
    let lineIdxInHunk: Int

    var id: String { "\(filePath):\(hunkIndex):\(side):\(lineNo):\(lineIdxInHunk)" }
}

private struct OrderedParsedDiffEntry: Identifiable {
    let file: ParsedDiffFile
    let importance: String
    var id: String { file.path.isEmpty ? "\(file.oldPath)->\(file.newPath)" : file.path }
}

/// Interactive unified diff review pane with Smart/Alpha ordering, importance badges,
/// collapsible file cards, per-hunk Apply/Revert, and inline line annotations.
@MainActor
public struct DiffReviewPane: View {
    public let session: Session
    public let project: Project?
    public let worktree: WorktreeInfo?

    @Binding private var selectedFilePath: String?
    @Binding private var pendingAnnotations: [InlineAnnotation]
    @Binding private var loadedDiff: DiffUpdatedPayload?

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    @State private var isRefreshing: Bool = false
    @State private var mutatingHunkKey: String?
    @State private var collapsedPaths: Set<String> = []
    @State private var activeNoteTarget: ActiveDiffNoteTarget?
    @State private var noteDraftText: String = ""
    @State private var batchPromptText: String = ""
    @State private var isSendingAnnotations: Bool = false
    @State private var parsedFiles: [ParsedDiffFile] = []
    @State private var parsedPatchKey: String = ""
    @State private var isParsingPatch: Bool = false

    public init(
        session: Session,
        project: Project?,
        worktree: WorktreeInfo?,
        selectedFilePath: Binding<String?> = .constant(nil),
        pendingAnnotations: Binding<[InlineAnnotation]> = .constant([]),
        loadedDiff: Binding<DiffUpdatedPayload?> = .constant(nil)
    ) {
        self.session = session
        self.project = project
        self.worktree = worktree
        self._selectedFilePath = selectedFilePath
        self._pendingAnnotations = pendingAnnotations
        self._loadedDiff = loadedDiff
    }

    private var hostId: String {
        store.reviewResolveHostId(session.hostId)
    }

    private var workspaceKind: String {
        project?.effectiveWorkspaceKind ?? ProtocolConstants.workspaceKindGit
    }

    private var diffPayload: DiffUpdatedPayload? {
        loadedDiff ?? store.reviewDiff(for: session, worktree: worktree)
    }

    private var worktreeId: String {
        if let id = diffPayload?.worktreeId, !id.isEmpty { return id }
        if let id = worktree?.id, !id.isEmpty { return id }
        return session.worktreeId
    }

    private var canMutateWorktree: Bool {
        !hostId.isEmpty && !worktreeId.isEmpty
    }

    private var patchCacheKey: String {
        let patch = diffPayload?.patch ?? ""
        return "\(worktreeId)|\(patch.utf8.count)|\(patch.hashValue)"
    }

    private var orderedEntries: [OrderedParsedDiffEntry] {
        guard let diff = diffPayload else { return [] }
        let baseFiles: [ParsedDiffFile]
        if parsedPatchKey == patchCacheKey, !parsedFiles.isEmpty {
            baseFiles = parsedFiles
        } else {
            baseFiles = diff.files.map { st in
                ParsedDiffFile(
                    oldPath: st.oldPath,
                    newPath: st.path,
                    path: st.path,
                    status: st.status,
                    additions: st.additions,
                    deletions: st.deletions
                )
            }
        }

        let stats: [DiffFileStat]
        if !diff.files.isEmpty {
            stats = diff.files
        } else {
            stats = baseFiles.map { f in
                DiffFileStat(path: f.path, oldPath: f.oldPath, status: f.status, additions: f.additions, deletions: f.deletions)
            }
        }

        let orderedStats = orderDiffFilesForWorkspace(stats, mode: store.diffOrder.rawValue, workspaceKind: workspaceKind)
        var rankByPath: [String: Int] = [:]
        var importanceByPath: [String: String] = [:]
        for (idx, item) in orderedStats.enumerated() {
            rankByPath[item.stat.path] = idx
            importanceByPath[item.stat.path] = item.importance
        }

        return baseFiles.sorted { a, b in
            (rankByPath[a.path] ?? Int.max) < (rankByPath[b.path] ?? Int.max)
        }.map { file in
            OrderedParsedDiffEntry(
                file: file,
                importance: importanceByPath[file.path] ?? ProtocolConstants.diffImportanceSupporting
            )
        }
    }

    private var displayedEntries: [OrderedParsedDiffEntry] {
        guard let selected = selectedFilePath,
              orderedEntries.contains(where: { $0.file.path == selected }) else {
            return orderedEntries
        }
        return orderedEntries.filter { $0.file.path == selected }
    }

    private var totalAdditions: Int {
        if let n = diffPayload?.totalAdditions, n > 0 { return n }
        return orderedEntries.reduce(0) { $0 + $1.file.additions }
    }

    private var totalDeletions: Int {
        if let n = diffPayload?.totalDeletions, n > 0 { return n }
        return orderedEntries.reduce(0) { $0 + $1.file.deletions }
    }

    private var annotationsByFile: [String: [InlineAnnotation]] {
        Dictionary(grouping: pendingAnnotations, by: \.filePath)
    }

    public var body: some View {
        VStack(spacing: 0) {
            headerSection

            if orderedEntries.isEmpty {
                if isParsingPatch && !(diffPayload?.patch.isEmpty ?? true) {
                    loadingState
                } else {
                    emptyState
                }
            } else {
                ScrollView {
                    LazyVStack(spacing: SkeinWidgetTokens.space2) {
                        ForEach(displayedEntries) { entry in
                            diffFileCard(entry)
                        }
                    }
                    .padding(.horizontal, SkeinWidgetTokens.space3)
                    .padding(.vertical, SkeinWidgetTokens.spaceTight)
                }
            }

            if !pendingAnnotations.isEmpty {
                pendingAnnotationsBar
            }
        }
        .background(palette.background)
        .task(id: "\(hostId)|\(worktreeId)") {
            if canMutateWorktree {
                let needsHydrate = (diffPayload == nil) || ((diffPayload?.patch.isEmpty ?? true) && ((diffPayload?.totalAdditions ?? 0) > 0 || (diffPayload?.totalDeletions ?? 0) > 0 || !(diffPayload?.files.isEmpty ?? true)))
                if needsHydrate {
                    await refreshDiff()
                }
            }
        }
        .task(id: patchCacheKey) {
            await parsePatchInBackground()
        }
        .onAppear {
            if let path = selectedFilePath {
                collapsedPaths.remove(path)
            }
        }
        .onChange(of: selectedFilePath) { path in
            if let path {
                collapsedPaths.remove(path)
            }
        }
        .onReceive(NotificationCenter.default.publisher(for: .skeinReviewDiffUpdated)) { note in
            let payload = note.userInfo?["diff"] as? DiffUpdatedPayload
            let noteWt = (note.userInfo?["worktreeId"] as? String) ?? payload?.worktreeId ?? ""
            if noteWt.isEmpty || worktreeId.isEmpty || noteWt == worktreeId {
                loadedDiff = payload
            }
        }
    }

    private func parsePatchInBackground() async {
        guard let patch = diffPayload?.patch, !patch.isEmpty else {
            parsedFiles = []
            parsedPatchKey = patchCacheKey
            isParsingPatch = false
            return
        }
        let key = patchCacheKey
        if parsedPatchKey == key { return }
        isParsingPatch = true
        let snapshotPatch = patch
        let parsed = await Task.detached(priority: .userInitiated) {
            parseUnifiedPatch(snapshotPatch)
        }.value
        guard patchCacheKey == key else { return }
        parsedFiles = parsed
        parsedPatchKey = key
        isParsingPatch = false
    }

    // MARK: - Header & Filter Bar

    private var headerSection: some View {
        VStack(spacing: SkeinWidgetTokens.spaceTight) {
            HStack(spacing: SkeinWidgetTokens.space2) {
                if !orderedEntries.isEmpty {
                    Text(skeinTr(locale, SkeinStr.thread_files_changed_chip, orderedEntries.count, totalAdditions, totalDeletions))
                        .font(.skeinMono(size: 11, weight: .medium))
                        .foregroundStyle(palette.textMuted)
                        .lineLimit(1)
                        .minimumScaleFactor(0.85)
                } else {
                    Text(skeinTr(locale, SkeinStr.thread_tab_diff))
                        .font(.skein(size: 13, weight: .semibold))
                        .foregroundStyle(palette.text)
                }

                Spacer(minLength: SkeinWidgetTokens.space1)

                if !orderedEntries.isEmpty {
                    orderToggle
                }

                Button {
                    Task { await refreshDiff() }
                } label: {
                    Group {
                        if isRefreshing {
                            ProgressView()
                                .controlSize(.small)
                                .tint(palette.text)
                        } else {
                            Image(systemName: "arrow.clockwise")
                                .font(.skein(size: 13, weight: .semibold))
                                .foregroundStyle(canMutateWorktree ? palette.text : palette.textMuted)
                        }
                    }
                    .frame(width: 44, height: 44)
                    .background(Circle().fill(palette.surfaceHover).frame(width: 30, height: 30))
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(!canMutateWorktree || isRefreshing)
                .accessibilityLabel(skeinTr(locale, SkeinStr.common_refresh))
            }
            .padding(.horizontal, SkeinWidgetTokens.space3)

            if !orderedEntries.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: SkeinWidgetTokens.spaceTight) {
                        fileFilterChip(
                            label: skeinTr(locale, SkeinStr.picker_tab_all),
                            count: orderedEntries.count,
                            selected: selectedFilePath == nil || !orderedEntries.contains(where: { $0.file.path == selectedFilePath })
                        ) {
                            selectedFilePath = nil
                        }
                        ForEach(orderedEntries) { entry in
                            let notesCount = annotationsByFile[entry.file.path]?.count ?? 0
                            fileFilterChip(
                                label: reviewFileBasename(entry.file.path),
                                count: notesCount > 0 ? notesCount : nil,
                                selected: selectedFilePath == entry.file.path
                            ) {
                                selectedFilePath = entry.file.path
                            }
                        }
                    }
                    .padding(.horizontal, SkeinWidgetTokens.space3)
                }
            }
        }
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
                .font(.skein(size: 11, weight: selected ? .semibold : .medium))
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

    private func fileFilterChip(label: String, count: Int?, selected: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: SkeinWidgetTokens.space1) {
                Text(label)
                    .font(.skein(size: 11.5, weight: selected ? .semibold : .medium))
                    .foregroundStyle(selected ? palette.primaryButtonColors.foreground : palette.text)
                    .lineLimit(1)
                if let count, count > 0 {
                    Text("\(count)")
                        .font(.skeinMono(size: 10, weight: .semibold))
                        .foregroundStyle(selected ? palette.primaryButtonColors.foreground.opacity(0.85) : palette.textMuted)
                }
            }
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

    // MARK: - Empty State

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

    private var emptyState: some View {
        VStack(spacing: SkeinWidgetTokens.space3) {
            Image(systemName: "doc.text.magnifyingglass")
                .font(.skein(size: 32, weight: .light))
                .foregroundStyle(palette.textMuted)
            Text(skeinTr(locale, SkeinStr.thread_tab_diff))
                .font(.skein(size: 15, weight: .semibold))
                .foregroundStyle(palette.text)
            Text(skeinTr(locale, SkeinStr.diff_empty_hint))
                .font(.skein(size: 13, weight: .regular))
                .foregroundStyle(palette.textMuted)
                .multilineTextAlignment(.center)
                .padding(.horizontal, SkeinWidgetTokens.space5)
            if canMutateWorktree {
                Button {
                    Task { await refreshDiff() }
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
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    // MARK: - File Card & Hunks

    private func diffFileCard(_ entry: OrderedParsedDiffEntry) -> some View {
        let file = entry.file
        let isExpanded = !collapsedPaths.contains(file.path)
        let fileNotes = annotationsByFile[file.path] ?? []
        let baseName = reviewFileBasename(file.path)
        let dirPath = reviewFileDirectory(file.path)
        let impColor = reviewImportanceColor(entry.importance, palette: palette)
        let statusTint = diffStatusColor(file.status)

        return VStack(spacing: 0) {
            Button {
                withAnimation(SkeinMotion.fast(reduceMotion: reduceMotion)) {
                    if isExpanded {
                        collapsedPaths.insert(file.path)
                    } else {
                        collapsedPaths.remove(file.path)
                    }
                }
            } label: {
                HStack(spacing: SkeinWidgetTokens.space2) {
                    Text(file.status.isEmpty ? "M" : file.status.uppercased())
                        .font(.skeinMono(size: 10, weight: .bold))
                        .foregroundStyle(statusTint)
                        .padding(.horizontal, SkeinWidgetTokens.spaceTight)
                        .padding(.vertical, 3)
                        .background(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusSM, style: .continuous)
                                .fill(statusTint.opacity(0.14))
                        )

                    VStack(alignment: .leading, spacing: 2) {
                        HStack(spacing: SkeinWidgetTokens.spaceTight) {
                            Text(baseName.isEmpty ? file.path : baseName)
                                .font(.skein(size: 13, weight: .semibold))
                                .foregroundStyle(entry.importance == ProtocolConstants.diffImportanceMuted ? palette.textMuted : palette.text)
                                .lineLimit(1)

                            Text(reviewImportanceLabel(entry.importance, locale: locale))
                                .font(.skeinMono(size: 9.5, weight: .semibold))
                                .foregroundStyle(impColor)
                                .padding(.horizontal, 5)
                                .padding(.vertical, 1)
                                .background(Capsule().fill(impColor.opacity(0.14)))
                        }
                        if !dirPath.isEmpty {
                            Text(reviewTruncatePathMiddle(dirPath, maxChars: 40))
                                .font(.skeinMono(size: 10.5, weight: .regular))
                                .foregroundStyle(palette.textMuted)
                                .lineLimit(1)
                        }
                    }

                    Spacer(minLength: SkeinWidgetTokens.space1)

                    diffStatsText(additions: file.additions, deletions: file.deletions)

                    Image(systemName: isExpanded ? "chevron.down" : "chevron.right")
                        .font(.skein(size: 11, weight: .semibold))
                        .foregroundStyle(palette.textMuted)
                }
                .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
                .padding(.vertical, SkeinWidgetTokens.space2)
                .frame(minHeight: 48)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if isExpanded {
                VStack(spacing: SkeinWidgetTokens.space2) {
                    if file.hunks.isEmpty {
                        Text(file.path)
                            .font(.skeinMono(size: 11.5, weight: .regular))
                            .foregroundStyle(palette.textMuted)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(SkeinWidgetTokens.spaceSnug)
                            .background(
                                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                                    .fill(palette.surfaceInset)
                            )
                    } else {
                        ForEach(file.hunks) { hunk in
                            diffHunkSection(file: file, hunk: hunk, fileNotes: fileNotes)
                        }
                    }
                }
                .padding(.horizontal, SkeinWidgetTokens.space2)
                .padding(.bottom, SkeinWidgetTokens.space2)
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

    private func diffHunkSection(
        file: ParsedDiffFile,
        hunk: ParsedDiffHunk,
        fileNotes: [InlineAnnotation]
    ) -> some View {
        let hunkKey = "\(file.path)#\(hunk.index)"
        let isBusy = (mutatingHunkKey == hunkKey)
        let hunkHeaderText = hunk.header.isEmpty
            ? "@@ -\(hunk.oldStart),\(hunk.oldLines) +\(hunk.newStart),\(hunk.newLines) @@"
            : hunk.header

        return VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceTight) {
            VStack(alignment: .leading, spacing: SkeinWidgetTokens.space1) {
                HStack(spacing: SkeinWidgetTokens.spaceTight) {
                    Text(skeinTr(locale, SkeinStr.diff_hunk_position, hunk.index + 1, file.hunks.count))
                        .font(.skeinMono(size: 10, weight: .semibold))
                        .foregroundStyle(palette.accent)
                        .padding(.horizontal, SkeinWidgetTokens.spaceTight)
                        .padding(.vertical, 2)
                        .background(Capsule().fill(palette.accent.opacity(0.14)))

                    Text(hunkHeaderText)
                        .font(.skeinMono(size: 10.5, weight: .regular))
                        .foregroundStyle(palette.textMuted)
                        .lineLimit(1)
                }

                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: SkeinWidgetTokens.spaceTight) {
                        hunkActionChip(
                            label: skeinTr(locale, SkeinStr.diff_hunk_keep),
                            systemImage: "checkmark",
                            bg: palette.badgeAddition.opacity(0.14),
                            fg: palette.badgeAddition,
                            enabled: canMutateWorktree && !isBusy
                        ) {
                            Task { await mutateHunk(file: file, hunk: hunk, revert: false) }
                        }

                        hunkActionChip(
                            label: skeinTr(locale, SkeinStr.diff_hunk_revert),
                            systemImage: "arrow.uturn.backward",
                            bg: palette.badgeDeletion.opacity(0.14),
                            fg: palette.badgeDeletion,
                            enabled: canMutateWorktree && !isBusy
                        ) {
                            Task { await mutateHunk(file: file, hunk: hunk, revert: true) }
                        }

                        hunkActionChip(
                            label: skeinTr(locale, SkeinStr.diff_add_annotation),
                            systemImage: "plus.bubble",
                            bg: palette.surfaceHover,
                            fg: palette.text,
                            enabled: true
                        ) {
                            openDefaultNoteTarget(filePath: file.path, hunk: hunk)
                        }
                    }
                }
            }
            .padding(.horizontal, SkeinWidgetTokens.space1)

            // Diff lines well: fixed per-row height + explicit LazyVStack height prevents greedy
            // full-hunk measurement inside the outer file-card LazyVStack while keeping horizontal code scroll.
            VStack(spacing: 0) {
                ScrollView(.horizontal, showsIndicators: false) {
                    LazyVStack(alignment: .leading, spacing: 0) {
                        ForEach(Array(hunk.lines.enumerated()), id: \.offset) { idx, line in
                            let matchedNotes = fileNotes.filter { annotationMatchesLine($0, hunkIndex: hunk.index, line: line) }
                            let targetMatch = activeNoteTarget?.filePath == file.path &&
                                activeNoteTarget?.hunkIndex == hunk.index &&
                                activeNoteTarget?.lineIdxInHunk == idx

                            diffCodeLineRow(
                                line: line,
                                hasNotes: !matchedNotes.isEmpty,
                                isSelected: targetMatch
                            ) {
                                guard line.kind != ProtocolConstants.diffLineNoNewline else { return }
                                let side = (line.kind == ProtocolConstants.diffLineDel) ? "old" : "new"
                                let lineNo = (side == "old") ? max(1, line.oldLine) : (line.newLine > 0 ? line.newLine : max(1, line.oldLine))
                                let nextTarget = ActiveDiffNoteTarget(
                                    filePath: file.path,
                                    hunkIndex: hunk.index,
                                    side: side,
                                    lineNo: lineNo,
                                    lineIdxInHunk: idx
                                )
                                if activeNoteTarget != nextTarget {
                                    noteDraftText = ""
                                }
                                activeNoteTarget = nextTarget
                            }
                            .frame(minWidth: 640, alignment: .leading)
                            .frame(height: 24, alignment: .leading)
                        }
                    }
                    .frame(height: CGFloat(hunk.lines.count) * 24, alignment: .topLeading)
                }

                // Staged annotations & active composer rendered full-width beneath code block
                let hunkAnnotations = fileNotes.filter { $0.hunkIndex == hunk.index }
                if !hunkAnnotations.isEmpty {
                    VStack(spacing: SkeinWidgetTokens.spaceTight) {
                        ForEach(hunkAnnotations) { ann in
                            stagedAnnotationCard(ann)
                        }
                    }
                    .padding(SkeinWidgetTokens.space2)
                }

                if let target = activeNoteTarget, target.filePath == file.path, target.hunkIndex == hunk.index {
                    inlineNoteComposerCard(target)
                        .padding(SkeinWidgetTokens.space2)
                }
            }
            .padding(.vertical, SkeinWidgetTokens.space1)
            .background(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                    .fill(palette.surfaceInset)
            )
        }
    }

    private func diffCodeLineRow(
        line: ParsedDiffLine,
        hasNotes: Bool,
        isSelected: Bool,
        action: @escaping () -> Void
    ) -> some View {
        let rowBg: Color
        let gutterColor: Color
        let sign: String
        let textColor: Color

        switch line.kind {
        case ProtocolConstants.diffLineAdd:
            rowBg = isSelected ? palette.accent.opacity(0.18) : palette.badgeAddition.opacity(0.09)
            gutterColor = (hasNotes || isSelected) ? palette.accent : palette.badgeAddition.opacity(0.75)
            sign = "+"
            textColor = palette.badgeAddition
        case ProtocolConstants.diffLineDel:
            rowBg = isSelected ? palette.accent.opacity(0.18) : palette.badgeDeletion.opacity(0.09)
            gutterColor = (hasNotes || isSelected) ? palette.accent : palette.badgeDeletion.opacity(0.75)
            sign = "-"
            textColor = palette.badgeDeletion
        case ProtocolConstants.diffLineNoNewline:
            rowBg = Color.clear
            gutterColor = Color.clear
            sign = "\\"
            textColor = palette.textMuted
        default:
            rowBg = isSelected ? palette.accent.opacity(0.18) : Color.clear
            gutterColor = (hasNotes || isSelected) ? palette.accent : Color.clear
            sign = " "
            textColor = palette.text
        }

        let oldStr = line.oldLine > 0 ? String(format: "%4d", line.oldLine) : "    "
        let newStr = line.newLine > 0 ? String(format: "%4d", line.newLine) : "    "

        return Button(action: action) {
            HStack(spacing: 0) {
                Rectangle()
                    .fill(gutterColor)
                    .frame(width: 2.5, height: 18)

                Text(" \(oldStr) \(newStr) ")
                    .font(.skeinMono(size: 11, weight: .regular))
                    .foregroundStyle(palette.textMuted)

                Text("\(sign) ")
                    .font(.skeinMono(size: 11, weight: .bold))
                    .foregroundStyle(textColor)

                Text(line.text.isEmpty ? " " : line.text)
                    .font(.skeinMono(size: 11.5, weight: .regular))
                    .foregroundStyle(textColor)
                    .lineLimit(1)
                    .fixedSize(horizontal: true, vertical: false)

                Spacer(minLength: SkeinWidgetTokens.space4)
            }
            .padding(.vertical, 2)
            .background(rowBg)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(line.kind == ProtocolConstants.diffLineNoNewline)
    }

    private func hunkActionChip(
        label: String,
        systemImage: String,
        bg: Color,
        fg: Color,
        enabled: Bool,
        action: @escaping () -> Void
    ) -> some View {
        Button(action: action) {
            HStack(spacing: SkeinWidgetTokens.space1) {
                Image(systemName: systemImage)
                    .font(.skein(size: 10.5, weight: .semibold))
                Text(label)
                    .font(.skein(size: 11, weight: .semibold))
                    .lineLimit(1)
            }
            .foregroundStyle(enabled ? fg : palette.textMuted)
            .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
            .frame(minHeight: 28)
            .background(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD, style: .continuous)
                    .fill(bg)
            )
            .frame(minWidth: 44, minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(!enabled)
        .opacity(enabled ? 1.0 : 0.45)
    }

    private func stagedAnnotationCard(_ ann: InlineAnnotation) -> some View {
        HStack(alignment: .top, spacing: SkeinWidgetTokens.space2) {
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: SkeinWidgetTokens.spaceTight) {
                    Text(skeinTr(locale, SkeinStr.diff_annotation_title, ann.line))
                        .font(.skeinMono(size: 10.5, weight: .semibold))
                        .foregroundStyle(palette.accent)
                    Text(ann.side.isEmpty ? "new" : ann.side)
                        .font(.skeinMono(size: 9.5, weight: .medium))
                        .foregroundStyle(palette.textMuted)
                        .padding(.horizontal, 5)
                        .padding(.vertical, 1)
                        .background(Capsule().fill(palette.surfaceHover))
                }
                Text(ann.comment)
                    .font(.skein(size: 12, weight: .regular))
                    .foregroundStyle(palette.text)
            }
            Spacer(minLength: SkeinWidgetTokens.space1)
            Button {
                pendingAnnotations.removeAll { $0.id == ann.id }
            } label: {
                Image(systemName: "trash")
                    .font(.skein(size: 13, weight: .medium))
                    .foregroundStyle(palette.badgeDeletion)
                    .frame(width: 44, height: 44)
                    .background(Circle().fill(palette.badgeDeletion.opacity(0.14)).frame(width: 28, height: 28))
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(skeinTr(locale, SkeinStr.common_remove))
        }
        .padding(.leading, SkeinWidgetTokens.spaceSnug)
        .padding(.vertical, SkeinWidgetTokens.space1)
        .background(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                .fill(palette.surface)
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                        .strokeBorder(palette.borderSubtle, lineWidth: SkeinWidgetTokens.borderResting)
                )
        )
    }

    private func inlineNoteComposerCard(_ target: ActiveDiffNoteTarget) -> some View {
        let canSave = !noteDraftText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        return VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
            HStack(spacing: SkeinWidgetTokens.spaceTight) {
                Image(systemName: "text.bubble")
                    .font(.skein(size: 13, weight: .semibold))
                    .foregroundStyle(palette.accent)
                Text(skeinTr(locale, SkeinStr.diff_annotation_title, target.lineNo))
                    .font(.skein(size: 12, weight: .semibold))
                    .foregroundStyle(palette.text)
                Text(target.side)
                    .font(.skeinMono(size: 10, weight: .medium))
                    .foregroundStyle(palette.textMuted)
                    .padding(.horizontal, 5)
                    .padding(.vertical, 1)
                    .background(Capsule().fill(palette.surfaceHover))
                Spacer()
                Button {
                    activeNoteTarget = nil
                    noteDraftText = ""
                } label: {
                    Image(systemName: "xmark")
                        .font(.skein(size: 12, weight: .semibold))
                        .foregroundStyle(palette.textMuted)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(skeinTr(locale, SkeinStr.common_cancel))
            }

            TextField(
                "",
                text: $noteDraftText,
                prompt: Text(skeinTr(locale, SkeinStr.diff_annotation_placeholder))
                    .foregroundColor(palette.textMuted),
                axis: .vertical
            )
            .font(.skein(size: 12.5, weight: .regular))
            .foregroundStyle(palette.text)
            .lineLimit(2...5)
            .padding(SkeinWidgetTokens.space2)
            .background(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                    .fill(palette.surfaceInset)
                    .overlay(
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                            .strokeBorder(palette.borderControl, lineWidth: SkeinWidgetTokens.borderResting)
                    )
            )

            HStack(spacing: SkeinWidgetTokens.space2) {
                Spacer()
                Button {
                    activeNoteTarget = nil
                    noteDraftText = ""
                } label: {
                    Text(skeinTr(locale, SkeinStr.common_cancel))
                        .font(.skein(size: 12, weight: .medium))
                        .foregroundStyle(palette.text)
                        .padding(.horizontal, SkeinWidgetTokens.space3)
                        .frame(minHeight: 32)
                        .background(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD, style: .continuous)
                                .fill(palette.surfaceHover)
                        )
                        .frame(minWidth: 44, minHeight: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                Button {
                    saveInlineNote(target)
                } label: {
                    Text(skeinTr(locale, SkeinStr.common_save))
                        .font(.skein(size: 12, weight: .semibold))
                        .foregroundStyle(canSave ? palette.primaryButtonColors.foreground : palette.textMuted)
                        .padding(.horizontal, SkeinWidgetTokens.space3)
                        .frame(minHeight: 32)
                        .background(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD, style: .continuous)
                                .fill(canSave ? palette.primaryButtonColors.background : palette.surfaceHover)
                        )
                        .frame(minWidth: 44, minHeight: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(!canSave)
            }
        }
        .padding(SkeinWidgetTokens.spaceSnug)
        .background(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                .fill(palette.surface)
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                        .strokeBorder(palette.borderSubtle, lineWidth: SkeinWidgetTokens.borderResting)
                )
        )
    }

    private var pendingAnnotationsBar: some View {
        VStack(spacing: SkeinWidgetTokens.spaceTight) {
            TextField(
                "",
                text: $batchPromptText,
                prompt: Text(skeinTr(locale, SkeinStr.timeline_composer_placeholder))
                    .foregroundColor(palette.textMuted)
            )
            .font(.skein(size: 12.5, weight: .regular))
            .foregroundStyle(palette.text)
            .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
            .frame(minHeight: 38)
            .background(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                    .fill(palette.surfaceInset)
                    .overlay(
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                            .strokeBorder(palette.borderControl, lineWidth: SkeinWidgetTokens.borderResting)
                    )
            )

            Button {
                Task { await sendAllAnnotations() }
            } label: {
                HStack(spacing: SkeinWidgetTokens.spaceTight) {
                    if isSendingAnnotations {
                        ProgressView()
                            .controlSize(.small)
                            .tint(palette.primaryButtonColors.foreground)
                    } else {
                        Image(systemName: "paperplane.fill")
                            .font(.skein(size: 12, weight: .semibold))
                    }
                    Text(skeinTr(locale, SkeinStr.diff_send_all_notes, pendingAnnotations.count))
                        .font(.skein(size: 12.5, weight: .semibold))
                }
                .foregroundStyle(palette.primaryButtonColors.foreground)
                .frame(maxWidth: .infinity, minHeight: 44)
                .background(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                        .fill(palette.primaryButtonColors.background)
                )
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(isSendingAnnotations)
        }
        .padding(.horizontal, SkeinWidgetTokens.space3)
        .padding(.vertical, SkeinWidgetTokens.space2)
        .background(palette.surface)
        .overlay(alignment: .top) {
            Rectangle().fill(palette.borderSubtle).frame(height: 0.5)
        }
    }

    // MARK: - Helpers & Actions

    private func diffStatsText(additions: Int, deletions: Int) -> some View {
        HStack(spacing: SkeinWidgetTokens.space1) {
            Text("+\(additions)")
                .font(.skeinMono(size: 11, weight: .medium))
                .foregroundStyle(palette.badgeAddition)
            Text("-\(deletions)")
                .font(.skeinMono(size: 11, weight: .medium))
                .foregroundStyle(palette.badgeDeletion)
        }
    }

    private func diffStatusColor(_ status: String) -> Color {
        switch status.trimmingCharacters(in: .whitespacesAndNewlines).uppercased() {
        case "A": return palette.badgeAddition
        case "D": return palette.badgeDeletion
        case "R": return palette.statusInfo
        default: return palette.accent
        }
    }

    private func openDefaultNoteTarget(filePath: String, hunk: ParsedDiffHunk) {
        let preferredIdx = hunk.lines.firstIndex {
            $0.kind == ProtocolConstants.diffLineAdd || $0.kind == ProtocolConstants.diffLineDel
        } ?? hunk.lines.firstIndex { $0.kind != ProtocolConstants.diffLineNoNewline } ?? 0
        let line = hunk.lines.indices.contains(preferredIdx) ? hunk.lines[preferredIdx] : nil
        let side = (line?.kind == ProtocolConstants.diffLineDel) ? "old" : "new"
        let lineNo: Int
        if let line {
            lineNo = (side == "old") ? max(1, line.oldLine) : (line.newLine > 0 ? line.newLine : max(1, line.oldLine))
        } else {
            lineNo = max(1, hunk.newStart)
        }
        activeNoteTarget = ActiveDiffNoteTarget(
            filePath: filePath,
            hunkIndex: hunk.index,
            side: side,
            lineNo: lineNo,
            lineIdxInHunk: preferredIdx
        )
        noteDraftText = ""
    }

    private func saveInlineNote(_ target: ActiveDiffNoteTarget) {
        let trimmed = noteDraftText.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        let note = InlineAnnotation(
            id: "note-\(UUID().uuidString.prefix(8))",
            filePath: target.filePath,
            side: target.side,
            line: target.lineNo,
            hunkIndex: target.hunkIndex,
            comment: trimmed,
            createdAt: ISO8601DateFormatter().string(from: Date())
        )
        pendingAnnotations.append(note)
        activeNoteTarget = nil
        noteDraftText = ""
    }

    private func annotationMatchesLine(_ ann: InlineAnnotation, hunkIndex: Int, line: ParsedDiffLine) -> Bool {
        guard line.kind != ProtocolConstants.diffLineNoNewline else { return false }
        if ann.hunkIndex >= 0 && ann.hunkIndex != hunkIndex { return false }
        let side = ann.side.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if side == "old" {
            return line.kind == ProtocolConstants.diffLineDel && line.oldLine == ann.line
        }
        return line.kind != ProtocolConstants.diffLineDel && line.newLine == ann.line
    }

    private func refreshDiff() async {
        guard canMutateWorktree, !isRefreshing else { return }
        isRefreshing = true
        defer { isRefreshing = false }
        do {
            let next = try await store.client.diffWorktree(hostId: hostId, worktreeId: worktreeId)
            loadedDiff = next
            NotificationCenter.default.post(
                name: .skeinReviewDiffUpdated,
                object: nil,
                userInfo: ["diff": next, "worktreeId": worktreeId]
            )
        } catch {
            if let fallback = store.reviewDiff(for: session, worktree: worktree) {
                loadedDiff = fallback
            } else {
                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .warning)
            }
        }
    }

    private func mutateHunk(file: ParsedDiffFile, hunk: ParsedDiffHunk, revert: Bool) async {
        guard canMutateWorktree else { return }
        let key = "\(file.path)#\(hunk.index)"
        mutatingHunkKey = key
        defer { mutatingHunkKey = nil }

        let patch = buildSingleHunkUnifiedPatch(file: file, hunk: hunk)
        do {
            if revert {
                try await store.client.revertHunk(hostId: hostId, worktreeId: worktreeId, patch: patch)
            } else {
                try await store.client.applyHunk(hostId: hostId, worktreeId: worktreeId, patch: patch)
            }
            await refreshDiff()
        } catch {
            store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
        }
    }

    private func sendAllAnnotations() async {
        guard !pendingAnnotations.isEmpty, !isSendingAnnotations else { return }
        isSendingAnnotations = true
        defer { isSendingAnnotations = false }

        let batch = pendingAnnotations
        let userNote = batchPromptText.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !hostId.isEmpty else {
            store.showToast(title: .key(SkeinStr.settings_notif_push_status_offline), tone: .danger)
            return
        }

        let prompt = formatInlineAnnotationsPrompt(annotations: batch, userNote: userNote)

        do {
            let encoder = JSONEncoder()
            let annData = try encoder.encode(batch)
            let annObj = (try? JSONSerialization.jsonObject(with: annData)) ?? []
            let payloadDict: [String: Any] = [
                "session_id": session.id,
                "prompt": userNote,
                "annotations": annObj
            ]
            let payloadData = try JSONSerialization.data(withJSONObject: payloadDict)
            let payloadJSON = String(data: payloadData, encoding: .utf8) ?? "{}"
            try await store.client.submitAnnotations(hostId: hostId, paramsJSON: payloadJSON)
            await store.client.refreshSnapshot(forceFull: false)
            let sentIds = Set(batch.map(\.id))
            pendingAnnotations.removeAll { sentIds.contains($0.id) }
            batchPromptText = ""
        } catch let submitError {
            // Only fall back to a prompt turn when the daemon lacks the RPC method.
            // Network/timeout failures never auto-resend (avoids duplicate delivery) and keep notes.
            guard isMethodUnsupportedError(submitError) else {
                store.showToast(title: SkeinErrorLocalizer.fromError(submitError), tone: .danger)
                return
            }
            do {
                _ = try await store.client.sendTurnWithDelivery(
                    hostId: hostId,
                    sessionId: session.id,
                    prompt: prompt,
                    delivery: ProtocolConstants.deliverySteer
                )
                await store.client.refreshSnapshot(forceFull: false)
                let sentIds = Set(batch.map(\.id))
                pendingAnnotations.removeAll { sentIds.contains($0.id) }
                batchPromptText = ""
            } catch {
                do {
                    _ = try await store.client.sendTurnWithDelivery(
                        hostId: hostId,
                        sessionId: session.id,
                        prompt: prompt,
                        delivery: ProtocolConstants.deliveryQueue
                    )
                    await store.client.refreshSnapshot(forceFull: false)
                    let sentIds = Set(batch.map(\.id))
                    pendingAnnotations.removeAll { sentIds.contains($0.id) }
                    batchPromptText = ""
                } catch let deliveryError {
                    store.showToast(title: SkeinErrorLocalizer.fromError(deliveryError), tone: .danger)
                }
            }
        }
    }
}
