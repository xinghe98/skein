import SwiftUI

// MARK: - Quick Picker Sheet (Threads / Files / Hosts Fuzzy Jumper)

public struct QuickPickerSheet: View {
    private enum Category: String, CaseIterable, Identifiable {
        case all
        case threads
        case files
        case hosts

        var id: String { rawValue }
    }

    private struct ThreadEntry: Identifiable {
        let id: String
        let score: Int
        let session: Session
        let project: Project?
        let projectName: String
        let branch: String
    }

    private struct FileEntry: Identifiable {
        let id: String
        let score: Int
        let path: String
        let worktreeId: String
        let projectId: String
        let hostId: String
        let project: Project?
        let projectName: String
        let modified: Bool
    }

    private struct HostEntry: Identifiable {
        let id: String
        let score: Int
        let hostState: HostState
    }

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    private let onDismiss: () -> Void

    @State private var query: String = ""
    @State private var category: Category = .all
    @FocusState private var searchFocused: Bool

    public init(onDismiss: @escaping () -> Void) {
        self.onDismiss = onDismiss
    }

    private var projectMap: [String: Project] {
        var map: [String: Project] = [:]
        for p in store.snapshot.projects {
            map[p.id] = p
        }
        return map
    }

    private var worktreeProjectMap: [String: String] {
        var map: [String: String] = [:]
        for (pid, list) in store.snapshot.worktrees {
            for wt in list {
                map[wt.id] = pid
            }
        }
        return map
    }

    private var computedSections: (threads: [ThreadEntry], files: [FileEntry], hosts: [HostEntry]) {
        let q = query.trimmingCharacters(in: .whitespacesAndNewlines)
        let pMap = projectMap
        let wtProjMap = worktreeProjectMap
        let noProjectLabel = skeinTr(locale, SkeinStr.sidebar_no_project)

        var threads: [ThreadEntry] = []
        var seenSess: Set<String> = []
        for sess in store.snapshot.sessions.values where !sess.ephemeral {
            guard seenSess.insert(sess.id).inserted else { continue }
            let proj = pMap[sess.projectId]
            let projName = (proj?.name.isEmpty == false ? proj?.name : nil) ?? noProjectLabel
            let branch = sess.sourceContext?.branch ?? ""
            let haystack = "\(sess.title) \(projName) \(branch) \(sess.harness) \(sess.model) \(sess.id)"
            if let score = fuzzyMatchScore(query: q, haystack: haystack) {
                threads.append(ThreadEntry(
                    id: sess.id,
                    score: score + 20,
                    session: sess,
                    project: proj,
                    projectName: projName,
                    branch: branch
                ))
            }
        }

        var files: [FileEntry] = []
        var seenFiles: Set<String> = []
        var modifiedKeys: Set<String> = []
        for (wtId, diffPayload) in store.snapshot.diffs {
            let resolvedWtId = diffPayload.worktreeId.isEmpty ? wtId : diffPayload.worktreeId
            let pid = wtProjMap[resolvedWtId] ?? ""
            let proj = pMap[pid]
            let projName = (proj?.name.isEmpty == false ? proj?.name : nil) ?? noProjectLabel
            let hostId = proj?.hostId ?? ""
            for stat in diffPayload.files where !stat.path.isEmpty {
                let dedup = "\(resolvedWtId)::\(stat.path)"
                modifiedKeys.insert(dedup)
                guard seenFiles.insert(dedup).inserted else { continue }
                if let score = fuzzyMatchScore(query: q, haystack: "\(stat.path) \(projName)") {
                    files.append(FileEntry(
                        id: dedup,
                        score: score + 15,
                        path: stat.path,
                        worktreeId: resolvedWtId,
                        projectId: pid,
                        hostId: hostId,
                        project: proj,
                        projectName: projName,
                        modified: true
                    ))
                }
            }
        }
        for (wtId, paths) in store.snapshot.worktreeFiles {
            let pid = wtProjMap[wtId] ?? ""
            let proj = pMap[pid]
            let projName = (proj?.name.isEmpty == false ? proj?.name : nil) ?? noProjectLabel
            let hostId = proj?.hostId ?? ""
            for path in paths where !path.isEmpty {
                let dedup = "\(wtId)::\(path)"
                guard seenFiles.insert(dedup).inserted else { continue }
                if let score = fuzzyMatchScore(query: q, haystack: "\(path) \(projName)") {
                    files.append(FileEntry(
                        id: dedup,
                        score: score,
                        path: path,
                        worktreeId: wtId,
                        projectId: pid,
                        hostId: hostId,
                        project: proj,
                        projectName: projName,
                        modified: modifiedKeys.contains(dedup)
                    ))
                }
            }
        }

        var hosts: [HostEntry] = []
        var seenHosts: Set<String> = []
        for hs in store.snapshot.hosts {
            guard seenHosts.insert(hs.host.id).inserted else { continue }
            let haystack = "\(hs.host.name) \(hs.host.address) \(hs.effectiveMode) \(hs.phase) \(hs.host.id)"
            if let score = fuzzyMatchScore(query: q, haystack: haystack) {
                hosts.append(HostEntry(id: hs.host.id, score: score + 10, hostState: hs))
            }
        }

        if !q.isEmpty {
            threads.sort { $0.score > $1.score }
            files.sort { $0.score > $1.score }
            hosts.sort { $0.score > $1.score }
        } else {
            threads.sort { $0.session.updatedAt > $1.session.updatedAt }
        }

        return (Array(threads.prefix(60)), Array(files.prefix(60)), Array(hosts.prefix(30)))
    }

    public var body: some View {
        let sections = computedSections
        let visibleThreads = (category == .all || category == .threads) ? sections.threads : []
        let visibleFiles = (category == .all || category == .files) ? sections.files : []
        let visibleHosts = (category == .all || category == .hosts) ? sections.hosts : []
        let totalCount = sections.threads.count + sections.files.count + sections.hosts.count
        let hasResults = !visibleThreads.isEmpty || !visibleFiles.isEmpty || !visibleHosts.isEmpty

        NavigationStack {
            VStack(spacing: 0) {
                searchBar
                    .padding(.horizontal, SkeinWidgetTokens.space4)
                    .padding(.top, SkeinWidgetTokens.space2)

                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: SkeinWidgetTokens.space2) {
                        categoryPill(.all, label: skeinTr(locale, SkeinStr.picker_tab_all), count: query.trimmingCharacters(in: .whitespaces).isEmpty ? nil : totalCount)
                        categoryPill(.threads, label: skeinTr(locale, SkeinStr.picker_tab_threads), count: sections.threads.count)
                        categoryPill(.files, label: skeinTr(locale, SkeinStr.picker_tab_files), count: sections.files.count)
                        categoryPill(.hosts, label: skeinTr(locale, SkeinStr.picker_tab_hosts), count: sections.hosts.count)
                    }
                    .padding(.horizontal, SkeinWidgetTokens.space4)
                    .padding(.vertical, SkeinWidgetTokens.spaceSnug)
                }

                Divider().background(palette.borderSubtle)

                if !hasResults {
                    Spacer()
                    VStack(spacing: SkeinWidgetTokens.space3) {
                        Image(systemName: "magnifyingglass")
                            .font(.system(size: 30, weight: .light))
                            .foregroundStyle(palette.textMuted)
                        Text(skeinTr(locale, SkeinStr.picker_empty, query.trimmingCharacters(in: .whitespaces)))
                            .font(.skein(size: 14, weight: .medium))
                            .foregroundStyle(palette.textMuted)
                            .multilineTextAlignment(.center)
                    }
                    .padding(SkeinWidgetTokens.space5)
                    Spacer()
                } else {
                    List {
                        if !visibleThreads.isEmpty {
                            Section {
                                ForEach(visibleThreads) { entry in
                                    threadRow(entry)
                                        .listRowBackground(palette.surface)
                                        .listRowSeparatorTint(palette.borderSubtle)
                                }
                            } header: {
                                sectionHeader(skeinTr(locale, SkeinStr.picker_tab_threads), count: visibleThreads.count)
                            }
                        }

                        if !visibleFiles.isEmpty {
                            Section {
                                ForEach(visibleFiles) { entry in
                                    fileRow(entry)
                                        .listRowBackground(palette.surface)
                                        .listRowSeparatorTint(palette.borderSubtle)
                                }
                            } header: {
                                sectionHeader(skeinTr(locale, SkeinStr.picker_tab_files), count: visibleFiles.count)
                            }
                        }

                        if !visibleHosts.isEmpty {
                            Section {
                                ForEach(visibleHosts) { entry in
                                    hostRow(entry)
                                        .listRowBackground(palette.surface)
                                        .listRowSeparatorTint(palette.borderSubtle)
                                }
                            } header: {
                                sectionHeader(skeinTr(locale, SkeinStr.picker_tab_hosts), count: visibleHosts.count)
                            }
                        }
                    }
                    .listStyle(.insetGrouped)
                    .scrollContentBackground(.hidden)
                    .background(palette.background)
                }
            }
            .background(palette.background)
            .navigationTitle(skeinTr(locale, SkeinStr.picker_title))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button(action: onDismiss) {
                        Image(systemName: "xmark")
                            .font(.system(size: 13, weight: .semibold))
                            .foregroundStyle(palette.textMuted)
                            .frame(width: 30, height: 30)
                            .background(Circle().fill(palette.surfaceHover))
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(skeinTr(locale, SkeinStr.common_close))
                }
            }
        }
        .presentationDetents([.medium, .large])
        .onAppear {
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) {
                searchFocused = true
            }
        }
    }

    private var searchBar: some View {
        HStack(spacing: SkeinWidgetTokens.space2) {
            Image(systemName: "magnifyingglass")
                .font(.system(size: 15, weight: .medium))
                .foregroundStyle(palette.textMuted)

            TextField(skeinTr(locale, SkeinStr.picker_placeholder), text: $query)
                .font(.skein(size: 15, weight: .regular))
                .foregroundStyle(palette.text)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled(true)
                .focused($searchFocused)

            if !query.isEmpty {
                Button {
                    query = ""
                } label: {
                    Image(systemName: "xmark.circle.fill")
                        .font(.system(size: 16))
                        .foregroundStyle(palette.textMuted)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(skeinTr(locale, SkeinStr.common_clear))
            }
        }
        .padding(.leading, SkeinWidgetTokens.space3)
        .padding(.trailing, query.isEmpty ? SkeinWidgetTokens.space3 : SkeinWidgetTokens.space1)
        .frame(minHeight: 44)
        .background(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                .fill(palette.sliderTrackBg)
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                        .strokeBorder(palette.borderControl, lineWidth: 0.75)
                )
        )
    }

    private func categoryPill(_ target: Category, label: String, count: Int?) -> some View {
        let isSelected = category == target
        return Button {
            category = target
        } label: {
            HStack(spacing: 5) {
                Text(label)
                    .font(.skein(size: 13, weight: isSelected ? .semibold : .medium))
                if let count {
                    Text("\(count)")
                        .font(.skeinMono(size: 11, weight: .medium))
                        .foregroundStyle(isSelected ? palette.accentText.opacity(0.85) : palette.textMuted)
                }
            }
            .foregroundStyle(isSelected ? palette.accentText : palette.text)
            .padding(.horizontal, SkeinWidgetTokens.space3)
            .frame(minHeight: 36)
            .background(
                Capsule()
                    .fill(isSelected ? palette.activeControlTint : palette.surface)
                    .overlay(
                        Capsule()
                            .strokeBorder(isSelected ? Color.clear : palette.borderControl, lineWidth: 0.75)
                    )
            )
            .frame(minWidth: 44, minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    private func sectionHeader(_ title: String, count: Int) -> some View {
        HStack(spacing: SkeinWidgetTokens.spaceTight) {
            Text(title)
                .font(.skein(size: 12, weight: .semibold))
                .foregroundStyle(palette.textMuted)
            Text("\(count)")
                .font(.skeinMono(size: 11, weight: .medium))
                .foregroundStyle(palette.textMuted)
        }
        .textCase(nil)
    }

    private func threadRow(_ entry: ThreadEntry) -> some View {
        Button {
            store.openThread(entry.session.id, hostId: entry.session.hostId)
            onDismiss()
        } label: {
            HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                BrandLogoView(
                    brandId: resolveHarnessBrandId(entry.session.lastTurnHarness.isEmpty ? entry.session.harness : entry.session.lastTurnHarness),
                    size: 18
                )
                .frame(width: 24, height: 24)

                VStack(alignment: .leading, spacing: 3) {
                    Text(entry.session.title.isEmpty ? entry.session.id : entry.session.title)
                        .font(.skein(size: 14, weight: .semibold))
                        .foregroundStyle(palette.text)
                        .lineLimit(1)

                    HStack(spacing: 6) {
                        ProjectAvatarView(project: entry.project, fallbackName: entry.projectName, size: 14)
                        Text(entry.projectName)
                            .font(.skein(size: 12, weight: .regular))
                            .foregroundStyle(palette.textMuted)
                            .lineLimit(1)
                        if !entry.branch.isEmpty {
                            Image(systemName: "arrow.triangle.branch")
                                .font(.system(size: 10, weight: .medium))
                                .foregroundStyle(palette.textMuted)
                            Text(entry.branch)
                                .font(.skeinMono(size: 11, weight: .regular))
                                .foregroundStyle(palette.textMuted)
                                .lineLimit(1)
                        }
                    }
                }
                Spacer(minLength: 4)
                Image(systemName: "chevron.right")
                    .font(.system(size: 12, weight: .semibold))
                    .foregroundStyle(palette.textMuted.opacity(0.7))
            }
            .frame(minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    private func fileRow(_ entry: FileEntry) -> some View {
        Button {
            let target = store.snapshot.sessions.values.first {
                !entry.worktreeId.isEmpty && $0.worktreeId == entry.worktreeId
            } ?? store.snapshot.sessions.values.first {
                !entry.projectId.isEmpty && $0.projectId == entry.projectId
            }
            if let target {
                store.openThread(target.id, hostId: target.hostId)
            } else {
                store.openNewDraftThread()
            }
            onDismiss()
        } label: {
            HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                Image(systemName: "doc.text")
                    .font(.system(size: 15, weight: .medium))
                    .foregroundStyle(entry.modified ? palette.statusInfo : palette.textMuted)
                    .frame(width: 28, height: 28)
                    .background(
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD, style: .continuous)
                            .fill(palette.surfaceInset)
                    )

                VStack(alignment: .leading, spacing: 3) {
                    Text(entry.path)
                        .font(.skeinMono(size: 12.5, weight: .medium))
                        .foregroundStyle(palette.text)
                        .lineLimit(1)
                        .truncationMode(.middle)
                    HStack(spacing: 5) {
                        ProjectAvatarView(project: entry.project, fallbackName: entry.projectName, size: 14)
                        Text(entry.projectName)
                            .font(.skein(size: 11.5, weight: .regular))
                            .foregroundStyle(palette.textMuted)
                            .lineLimit(1)
                    }
                }
                Spacer(minLength: 4)
                if entry.modified {
                    Text(skeinTr(locale, SkeinStr.autocomplete_badge_modified))
                        .font(.skeinMono(size: 10.5, weight: .medium))
                        .foregroundStyle(palette.statusInfo)
                        .padding(.horizontal, 7)
                        .padding(.vertical, 3)
                        .background(Capsule().fill(palette.statusInfo.opacity(0.14)))
                }
            }
            .frame(minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    private func hostRow(_ entry: HostEntry) -> some View {
        let hs = entry.hostState
        let statusColor: Color = hs.isLive ? palette.badgeSuccess : (hs.isConnectingOrSyncing ? palette.badgeWarning : palette.textMuted)
        return Button {
            store.activeTab = .hosts
            store.navigationPath = []
            onDismiss()
        } label: {
            HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                Image(systemName: "server.rack")
                    .font(.system(size: 15, weight: .medium))
                    .foregroundStyle(palette.activeControlTint)
                    .frame(width: 28, height: 28)
                    .background(
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD, style: .continuous)
                            .fill(palette.surfaceInset)
                    )

                VStack(alignment: .leading, spacing: 2) {
                    Text(hs.host.name.isEmpty ? hs.host.id : hs.host.name)
                        .font(.skein(size: 14, weight: .semibold))
                        .foregroundStyle(palette.text)
                        .lineLimit(1)
                    if !hs.host.address.isEmpty {
                        Text(hs.host.address)
                            .font(.skeinMono(size: 11.5, weight: .regular))
                            .foregroundStyle(palette.textMuted)
                            .lineLimit(1)
                    }
                }
                Spacer(minLength: 4)
                VStack(alignment: .trailing, spacing: 4) {
                    HStack(spacing: 4) {
                        Circle().fill(statusColor).frame(width: 6, height: 6)
                        Text(localizedConnectionPhase(locale: locale, phase: hs.phase))
                            .font(.skein(size: 11, weight: .medium))
                            .foregroundStyle(statusColor)
                    }
                    Text(localizedTransportMode(locale: locale, mode: hs.effectiveMode))
                        .font(.skeinMono(size: 10.5, weight: .medium))
                        .foregroundStyle(palette.textMuted)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(Capsule().fill(palette.surfaceInset))
                }
            }
            .frame(minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

// MARK: - Fuzzy Scoring & Shared Label Helpers

func fuzzyMatchScore(query: String, haystack: String) -> Int? {
    if query.isEmpty { return 0 }
    let q = query.lowercased()
    let h = haystack.lowercased()
    if h.hasPrefix(q) { return 1000 }
    if let range = h.range(of: q) {
        let idx = h.distance(from: h.startIndex, to: range.lowerBound)
        return max(350, 600 - idx)
    }
    var qi = q.startIndex
    var firstHit = -1
    var lastHit = -1
    var hi = 0
    for ch in h {
        if ch == q[qi] {
            if firstHit < 0 { firstHit = hi }
            lastHit = hi
            qi = q.index(after: qi)
            if qi == q.endIndex {
                let span = max(1, lastHit - firstHit + 1)
                let bonus = max(0, 120 - span)
                return max(50, 220 + bonus - firstHit)
            }
        }
        hi += 1
    }
    return nil
}

func localizedConnectionPhase(locale: String, phase: String) -> String {
    switch phase {
    case ProtocolConstants.phaseLive: return skeinTr(locale, SkeinStr.phase_live)
    case ProtocolConstants.phaseSyncingSeq: return skeinTr(locale, SkeinStr.phase_syncing_seq)
    case ProtocolConstants.phaseConnectingWss: return skeinTr(locale, SkeinStr.phase_connecting_wss)
    case ProtocolConstants.phaseFallbackRelay: return skeinTr(locale, SkeinStr.phase_fallback_relay)
    case ProtocolConstants.phaseConnectingSsh: return skeinTr(locale, SkeinStr.phase_connecting_ssh)
    case ProtocolConstants.phaseConnectingLocal: return skeinTr(locale, SkeinStr.phase_connecting_local)
    default: return skeinTr(locale, SkeinStr.phase_disconnected)
    }
}

func localizedTransportMode(locale: String, mode: String) -> String {
    switch mode.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
    case ProtocolConstants.transportLocal: return skeinTr(locale, SkeinStr.transport_local)
    case ProtocolConstants.transportSsh: return skeinTr(locale, SkeinStr.transport_ssh)
    case ProtocolConstants.transportWss: return skeinTr(locale, SkeinStr.transport_wss)
    case ProtocolConstants.transportRelay: return skeinTr(locale, SkeinStr.transport_relay)
    default: return mode
    }
}
