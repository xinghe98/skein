import SwiftUI

// MARK: - Archived Sessions Screen

public struct ArchivedSessionsScreen: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    @State private var searchQuery: String = ""
    @State private var fetchedArchived: [Session] = []
    @State private var isLoading: Bool = false
    @State private var loadError: UiMessageSpec?
    @State private var renamingSession: Session?
    @State private var renameText: String = ""
    @State private var deletingSession: Session?

    public init() {}

    private var projectMap: [String: Project] {
        var map: [String: Project] = [:]
        for p in store.snapshot.projects { map[p.id] = p }
        return map
    }

    private var hostNames: [String: String] {
        var map: [String: String] = [:]
        for hs in store.snapshot.hosts {
            map[hs.host.id] = hs.host.name.isEmpty ? hs.host.id : hs.host.name
        }
        return map
    }

    private var allArchived: [Session] {
        var merged: [String: Session] = [:]
        for s in fetchedArchived where s.archived && !s.ephemeral && !s.id.isEmpty {
            merged[s.id] = s
        }
        for s in store.snapshot.sessions.values where s.archived && !s.ephemeral && !s.id.isEmpty {
            if merged[s.id] == nil {
                merged[s.id] = s
            }
        }
        return merged.values.sorted { $0.updatedAt > $1.updatedAt }
    }

    private var filteredArchived: [Session] {
        let q = searchQuery.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !q.isEmpty else { return allArchived }
        let pMap = projectMap
        let hMap = hostNames
        return allArchived.filter { s in
            let pName = pMap[s.projectId]?.name.lowercased() ?? ""
            let hName = hMap[s.hostId]?.lowercased() ?? ""
            let branch = s.sourceContext?.branch.lowercased() ?? ""
            return s.title.lowercased().contains(q)
                || s.id.lowercased().contains(q)
                || pName.contains(q)
                || hName.contains(q)
                || branch.contains(q)
                || s.harness.lowercased().contains(q)
        }
    }

    public var body: some View {
        let items = filteredArchived
        VStack(spacing: 0) {
            if !allArchived.isEmpty {
                searchBar
                    .padding(.horizontal, SkeinWidgetTokens.space4)
                    .padding(.vertical, SkeinWidgetTokens.space2)
            }

            if isLoading && allArchived.isEmpty {
                Spacer()
                VStack(spacing: SkeinWidgetTokens.space3) {
                    ProgressView().tint(palette.activeControlTint)
                    Text(skeinTr(locale, SkeinStr.archived_sessions_loading))
                        .font(.skein(size: 14, weight: .medium))
                        .foregroundStyle(palette.textMuted)
                }
                Spacer()
            } else if let loadError, allArchived.isEmpty {
                Spacer()
                VStack(spacing: SkeinWidgetTokens.space3) {
                    Image(systemName: "exclamationmark.triangle")
                        .font(.system(size: 28, weight: .light))
                        .foregroundStyle(palette.badgeDeletion)
                    Text(loadError.resolve(localeTag: locale))
                        .font(.skein(size: 13.5, weight: .regular))
                        .foregroundStyle(palette.textMuted)
                        .multilineTextAlignment(.center)
                    Button {
                        Task { await refreshArchived() }
                    } label: {
                        Text(skeinTr(locale, SkeinStr.common_retry))
                            .font(.skein(size: 13.5, weight: .semibold))
                            .foregroundStyle(palette.primaryButtonColors.foreground)
                            .padding(.horizontal, SkeinWidgetTokens.space4)
                            .frame(minWidth: 44, minHeight: 44)
                            .background(Capsule().fill(palette.primaryButtonColors.background))
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
                .padding(SkeinWidgetTokens.space5)
                Spacer()
            } else if items.isEmpty {
                Spacer()
                VStack(spacing: SkeinWidgetTokens.space3) {
                    SkeinMascotView(pose: .empty, size: 100)
                    Text(skeinTr(locale, SkeinStr.archived_sessions_empty_title))
                        .font(.skein(size: 16, weight: .semibold))
                        .foregroundStyle(palette.text)
                    Text(skeinTr(locale, SkeinStr.archived_sessions_empty_body))
                        .font(.skein(size: 13.5, weight: .regular))
                        .foregroundStyle(palette.textMuted)
                        .multilineTextAlignment(.center)
                }
                .padding(SkeinWidgetTokens.space5)
                Spacer()
            } else {
                List {
                    Section {
                        ForEach(items) { session in
                            archivedRow(session)
                                .listRowBackground(palette.surface)
                                .listRowSeparatorTint(palette.borderSubtle)
                        }
                    } header: {
                        HStack(spacing: 6) {
                            Image(systemName: "archivebox")
                                .font(.system(size: 11.5, weight: .medium))
                            Text(skeinTr(locale, SkeinStr.archived_sessions_swipe_hint))
                                .font(.skein(size: 12, weight: .regular))
                        }
                        .foregroundStyle(palette.textMuted)
                        .textCase(nil)
                    }
                }
                .listStyle(.insetGrouped)
                .scrollContentBackground(.hidden)
                .background(palette.background)
                .refreshable {
                    await refreshArchived()
                }
            }
        }
        .background(palette.background)
        .navigationTitle(skeinTr(locale, SkeinStr.archived_sessions_title))
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Button {
                    Task { await refreshArchived() }
                } label: {
                    Group {
                        if isLoading {
                            ProgressView().scaleEffect(0.75).tint(palette.activeControlTint)
                        } else {
                            Image(systemName: "arrow.clockwise")
                                .font(.system(size: 14, weight: .semibold))
                                .foregroundStyle(palette.text)
                        }
                    }
                    .frame(width: 44, height: 44)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(isLoading)
                .accessibilityLabel(skeinTr(locale, SkeinStr.common_refresh))
            }
        }
        .task {
            await refreshArchived()
        }
        .alert(skeinTr(locale, SkeinStr.thread_rename_title), isPresented: Binding(
            get: { renamingSession != nil },
            set: { if !$0 { renamingSession = nil } }
        )) {
            TextField(skeinTr(locale, SkeinStr.thread_rename_placeholder), text: $renameText)
            Button(skeinTr(locale, SkeinStr.common_cancel), role: .cancel) {
                renamingSession = nil
            }
            Button(skeinTr(locale, SkeinStr.thread_rename_save)) {
                guard let target = renamingSession else { return }
                let trimmed = renameText.trimmingCharacters(in: .whitespacesAndNewlines)
                renamingSession = nil
                guard !trimmed.isEmpty else { return }
                Task {
                    do {
                        try await store.client.renameSession(hostId: target.hostId, sessionId: target.id, title: trimmed)
                        await refreshArchived()
                    } catch {
                        store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
                    }
                }
            }
        }
        .alert(skeinTr(locale, SkeinStr.session_delete_confirm_title), isPresented: Binding(
            get: { deletingSession != nil },
            set: { if !$0 { deletingSession = nil } }
        )) {
            Button(skeinTr(locale, SkeinStr.common_cancel), role: .cancel) {
                deletingSession = nil
            }
            Button(skeinTr(locale, SkeinStr.session_delete_confirm_action), role: .destructive) {
                guard let target = deletingSession else { return }
                deletingSession = nil
                Task {
                    do {
                        try await store.client.deleteSession(hostId: target.hostId, sessionId: target.id)
                        fetchedArchived.removeAll { $0.id == target.id }
                    } catch {
                        store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
                    }
                }
            }
        } message: {
            if let target = deletingSession {
                Text(skeinTr(locale, SkeinStr.session_delete_confirm_body, target.title.isEmpty ? target.id : target.title))
            }
        }
    }

    private var searchBar: some View {
        HStack(spacing: SkeinWidgetTokens.space2) {
            Image(systemName: "magnifyingglass")
                .font(.system(size: 14, weight: .medium))
                .foregroundStyle(palette.textMuted)
            TextField(skeinTr(locale, SkeinStr.archived_sessions_search_placeholder), text: $searchQuery)
                .font(.skein(size: 14, weight: .regular))
                .foregroundStyle(palette.text)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled(true)
            if !searchQuery.isEmpty {
                Button {
                    searchQuery = ""
                } label: {
                    Image(systemName: "xmark.circle.fill")
                        .font(.system(size: 15))
                        .foregroundStyle(palette.textMuted)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(skeinTr(locale, SkeinStr.common_clear))
            }
        }
        .padding(.leading, SkeinWidgetTokens.space3)
        .padding(.trailing, searchQuery.isEmpty ? SkeinWidgetTokens.space3 : SkeinWidgetTokens.space1)
        .frame(minHeight: 44)
        .background(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                .fill(palette.sliderTrackBg)
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                        .strokeBorder(palette.borderControl, lineWidth: SkeinWidgetTokens.borderResting)
                )
        )
    }

    private func archivedRow(_ session: Session) -> some View {
        let project = projectMap[session.projectId]
        let pName = (project?.name.isEmpty == false ? project?.name : nil) ?? hostNames[session.hostId] ?? session.hostId
        let branch = session.sourceContext?.branch ?? ""
        let age = formatRelativeAge(from: session.updatedAt, localeTag: locale)
        let brand = resolveHarnessBrandId(session.lastTurnHarness.isEmpty ? session.harness : session.lastTurnHarness)

        return HStack(spacing: SkeinWidgetTokens.spaceSnug) {
            Button {
                store.openThread(session.id, hostId: session.hostId)
            } label: {
                HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                    BrandLogoView(brandId: brand, size: 18)
                        .frame(width: 24, height: 24)
                    VStack(alignment: .leading, spacing: 3) {
                        Text(session.title.isEmpty ? session.id : session.title)
                            .font(.skein(size: 14, weight: .semibold))
                            .foregroundStyle(palette.text)
                            .lineLimit(1)
                        HStack(spacing: 6) {
                            ProjectAvatarView(project: project, fallbackName: pName, size: 14)
                            Text(pName)
                                .font(.skein(size: 11.5, weight: .regular))
                                .foregroundStyle(palette.textMuted)
                                .lineLimit(1)
                            if !branch.isEmpty {
                                Image(systemName: "arrow.triangle.branch")
                                    .font(.system(size: 10))
                                    .foregroundStyle(palette.textMuted)
                                Text(branch)
                                    .font(.skeinMono(size: 11, weight: .regular))
                                    .foregroundStyle(palette.textMuted)
                                    .lineLimit(1)
                            }
                            if !age.isEmpty {
                                Text("· \(age)")
                                    .font(.skeinMono(size: 11, weight: .regular))
                                    .foregroundStyle(palette.textMuted)
                            }
                        }
                    }
                    Spacer(minLength: 4)
                }
                .frame(minHeight: 48)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            Button {
                unarchive(session)
            } label: {
                Image(systemName: "arrow.uturn.backward.circle")
                    .font(.system(size: 18, weight: .medium))
                    .foregroundStyle(palette.activeControlTint)
                    .frame(width: 44, height: 44)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(skeinTr(locale, SkeinStr.thread_action_unarchive))
        }
        .swipeActions(edge: .leading, allowsFullSwipe: true) {
            Button {
                unarchive(session)
            } label: {
                Label(skeinTr(locale, SkeinStr.thread_action_reactivate), systemImage: "arrow.uturn.backward")
            }
            .tint(palette.badgeSuccess)
        }
        .swipeActions(edge: .trailing, allowsFullSwipe: false) {
            Button(role: .destructive) {
                deletingSession = session
            } label: {
                Label(skeinTr(locale, SkeinStr.session_action_delete), systemImage: "trash")
            }
            .tint(palette.badgeDeletion)
        }
        .contextMenu {
            Button {
                unarchive(session)
            } label: {
                Label(skeinTr(locale, SkeinStr.thread_action_reactivate), systemImage: "arrow.uturn.backward")
            }
            Button {
                renameText = session.title
                renamingSession = session
            } label: {
                Label(skeinTr(locale, SkeinStr.thread_action_rename), systemImage: "pencil")
            }
            Button(role: .destructive) {
                deletingSession = session
            } label: {
                Label(skeinTr(locale, SkeinStr.session_action_delete), systemImage: "trash")
            }
        }
    }

    private func unarchive(_ session: Session) {
        Task {
            do {
                try await store.client.archiveSession(hostId: session.hostId, sessionId: session.id, archived: false)
                fetchedArchived.removeAll { $0.id == session.id }
            } catch {
                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }

    private func refreshArchived() async {
        guard !isLoading else { return }
        isLoading = true
        loadError = nil
        defer { isLoading = false }

        var seenHostIds: Set<String> = []
        let allHosts = store.snapshot.hosts.filter { hs in
            let id = hs.host.id.trimmingCharacters(in: .whitespacesAndNewlines)
            return !id.isEmpty && seenHostIds.insert(id).inserted
        }
        let liveHosts = allHosts.filter { $0.isLive || $0.host.connected }
        let targetHosts = liveHosts.isEmpty ? allHosts : liveHosts

        guard !targetHosts.isEmpty else {
            fetchedArchived = []
            return
        }

        var collectedById: [String: Session] = [:]
        var succeededCount = 0
        var firstError: Error?

        for hs in targetHosts {
            do {
                let list = try await store.client.listSessions(
                    hostId: hs.host.id,
                    projectId: "",
                    includeArchived: true
                )
                succeededCount += 1
                for session in list where session.archived && !session.ephemeral {
                    var copy = session
                    if copy.hostId.isEmpty {
                        copy.hostId = hs.host.id
                    }
                    if !copy.id.isEmpty {
                        collectedById[copy.id] = copy
                    }
                }
            } catch {
                if firstError == nil {
                    firstError = error
                }
            }
        }

        let collected = collectedById.values.sorted { $0.updatedAt > $1.updatedAt }
        if succeededCount > 0 {
            fetchedArchived = collected
        }
        if let err = firstError {
            let errSpec = SkeinErrorLocalizer.fromError(err)
            if collected.isEmpty && allArchived.isEmpty {
                loadError = errSpec
            } else {
                store.showToast(title: errSpec, tone: .warning)
            }
        }
    }
}
