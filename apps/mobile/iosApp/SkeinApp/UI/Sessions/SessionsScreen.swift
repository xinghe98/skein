import SwiftUI

// MARK: - Sessions Triage Screen

public struct SessionsScreen: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.skeinOpenQuickPicker) private var openQuickPicker
    @Environment(\.horizontalSizeClass) private var horizontalSizeClass

    @State private var showHostSwitcher: Bool = false
    @State private var showNewSessionPicker: Bool = false
    @State private var showProjectOpenSheet: Bool = false
    @State private var projectOpenHostId: String = ""

    @State private var renamingSession: Session?
    @State private var renameText: String = ""
    @State private var deletingSession: Session?
    @State private var removingProject: Project?

    public init() {}

    // MARK: - Lookups

    private var projectMap: [String: Project] {
        var map: [String: Project] = [:]
        for p in store.snapshot.projects { map[p.id] = p }
        return map
    }

    private var hostStateById: [String: HostState] {
        var map: [String: HostState] = [:]
        for hs in store.snapshot.hosts {
            let key = hs.host.id.trimmingCharacters(in: .whitespacesAndNewlines)
            if !key.isEmpty { map[key] = hs }
        }
        return map
    }

    private var effectiveHostFilter: String {
        let filter = store.selectedHostFilter.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !filter.isEmpty, store.snapshot.hosts.count >= 2 else { return "" }
        return filter
    }

    private func matchesHostScope(_ hostId: String) -> Bool {
        let f = effectiveHostFilter
        if f.isEmpty { return true }
        let norm = hostId.trimmingCharacters(in: .whitespacesAndNewlines)
        return (norm.isEmpty ? "host-local" : norm) == f
    }

    private var allUnarchivedSessions: [Session] {
        store.snapshot.sessions.values.filter {
            !$0.archived && !$0.ephemeral && matchesHostScope($0.hostId)
        }
    }

    private var needsApprovalCount: Int {
        allUnarchivedSessions.filter { s in
            let rollup = rollupParentActiveSubagents(activeByParent: store.activeSubagentsByParent, parentId: s.id)
            return s.status == ProtocolConstants.sessionWaitingApproval
                || s.unreadApprovals > 0
                || s.status == ProtocolConstants.sessionError
                || rollup.waitingApproval
        }.count
    }

    private var runningCount: Int {
        allUnarchivedSessions.filter { s in
            let rollup = rollupParentActiveSubagents(activeByParent: store.activeSubagentsByParent, parentId: s.id)
            let ownNeeds = s.status == ProtocolConstants.sessionWaitingApproval
                || s.unreadApprovals > 0
                || s.status == ProtocolConstants.sessionError
            return !ownNeeds && !rollup.waitingApproval && s.status != ProtocolConstants.sessionStopped
                && (isSessionEffectivelyRunning(session: s, timeline: store.snapshot.timelines[s.id]) || rollup.count > 0)
        }.count
    }

    private func matchesFilter(_ s: Session) -> Bool {
        let rollup = rollupParentActiveSubagents(activeByParent: store.activeSubagentsByParent, parentId: s.id)
        let ownNeeds = s.status == ProtocolConstants.sessionWaitingApproval
            || s.unreadApprovals > 0
            || s.status == ProtocolConstants.sessionError
            || rollup.waitingApproval
        let ownRunning = !ownNeeds && s.status != ProtocolConstants.sessionStopped
            && (isSessionEffectivelyRunning(session: s, timeline: store.snapshot.timelines[s.id]) || rollup.count > 0)

        switch store.sessionFilter {
        case .all: return true
        case .needsApproval: return ownNeeds
        case .running: return ownRunning
        case .idle: return !ownNeeds && !ownRunning
        }
    }

    private var archivedCount: Int {
        store.snapshot.sessions.values.filter { $0.archived && !$0.ephemeral && matchesHostScope($0.hostId) }.count
    }

    private var orphanNewSessionDrafts: [(key: String, draft: PersistedNewSessionDraft)] {
        guard store.sessionFilter == .all else { return [] }
        let q = store.searchQuery.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let pMap = projectMap
        return store.composerDrafts.newSessionDrafts
            .filter { _, draft in
                let hasContent = !draft.prompt.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || !draft.attachments.isEmpty
                guard hasContent else { return false }
                let hid = draft.hostId.isEmpty ? (pMap[draft.projectId]?.hostId ?? "") : draft.hostId
                guard matchesHostScope(hid) else { return false }
                if q.isEmpty { return true }
                let pName = pMap[draft.projectId]?.name.lowercased() ?? ""
                return draft.prompt.lowercased().contains(q) || pName.contains(q)
            }
            .sorted { $0.key < $1.key }
            .map { (key: $0.key, draft: $0.value) }
    }

    private struct DisplayGroup: Identifiable {
        let id: String
        let kind: String
        let label: String
        let projectId: String
        let hostId: String
        let harness: String
        let sessions: [Session]
    }

    private var displayGroups: [DisplayGroup] {
        let pMap = projectMap
        let hMap = hostStateById
        let q = store.searchQuery.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let mode = store.groupMode
        let sort = store.sortOrder

        let candidates = allUnarchivedSessions.filter { s in
            guard matchesFilter(s) else { return false }
            if q.isEmpty { return true }
            let pName = pMap[s.projectId]?.name.lowercased() ?? ""
            let hName = hMap[s.hostId]?.host.name.lowercased() ?? ""
            let branch = s.sourceContext?.branch.lowercased() ?? ""
            return s.title.lowercased().contains(q)
                || s.id.lowercased().contains(q)
                || pName.contains(q)
                || hName.contains(q)
                || branch.contains(q)
                || s.harness.lowercased().contains(q)
        }.sorted { a, b in
            if a.pinned != b.pinned { return a.pinned }
            if sort == .created { return a.createdAt > b.createdAt }
            return a.updatedAt > b.updatedAt
        }

        // Hoist pinned sessions into dedicated Pinned section when viewing Projects/Host/Harness/Recent.
        var pinned: [Session] = []
        var nonPinned: [Session] = []
        for s in candidates {
            if s.pinned && mode != .attention && mode != .status {
                pinned.append(s)
            } else {
                nonPinned.append(s)
            }
        }

        var result: [DisplayGroup] = []
        if !pinned.isEmpty {
            result.append(DisplayGroup(
                id: "pinned",
                kind: ProtocolConstants.sidebarGroupKindPinned,
                label: skeinTr(locale, SkeinStr.sidebar_section_pinned),
                projectId: "",
                hostId: "",
                harness: "",
                sessions: pinned
            ))
        }

        switch mode {
        case .projects:
            var byProject: [String: [Session]] = [:]
            for s in nonPinned {
                let key = s.projectId.isEmpty ? "__none__" : s.projectId
                byProject[key, default: []].append(s)
            }
            let orderedProjects = store.snapshot.projects
                .filter { matchesHostScope($0.hostId) }
                .sorted { a, b in
                    if a.sortOrder != b.sortOrder { return a.sortOrder < b.sortOrder }
                    return a.name.lowercased() < b.name.lowercased()
                }
            var emittedIds: Set<String> = []
            for proj in orderedProjects {
                let list = byProject[proj.id] ?? []
                let retainEmpty = store.sessionFilter == .all && q.isEmpty
                if !list.isEmpty || retainEmpty {
                    emittedIds.insert(proj.id)
                    result.append(DisplayGroup(
                        id: "proj:\(proj.id)",
                        kind: "project",
                        label: proj.name.isEmpty ? proj.id : proj.name,
                        projectId: proj.id,
                        hostId: proj.hostId,
                        harness: "",
                        sessions: list
                    ))
                }
            }
            for (pid, list) in byProject where !emittedIds.contains(pid) && !list.isEmpty {
                let label = pid == "__none__" ? skeinTr(locale, SkeinStr.sidebar_no_project) : (pMap[pid]?.name ?? pid)
                result.append(DisplayGroup(
                    id: "proj:\(pid)",
                    kind: pid == "__none__" ? "unassigned" : "project",
                    label: label,
                    projectId: pid == "__none__" ? "" : pid,
                    hostId: list.first?.hostId ?? "",
                    harness: "",
                    sessions: list
                ))
            }

        case .attention, .status:
            var needsYou: [Session] = []
            var working: [Session] = []
            var settled: [Session] = []
            for s in nonPinned {
                let rollup = rollupParentActiveSubagents(activeByParent: store.activeSubagentsByParent, parentId: s.id)
                let ownNeeds = s.status == ProtocolConstants.sessionWaitingApproval
                    || s.unreadApprovals > 0
                    || s.status == ProtocolConstants.sessionError
                    || rollup.waitingApproval
                let ownWorking = !ownNeeds && s.status != ProtocolConstants.sessionStopped
                    && (isSessionEffectivelyRunning(session: s, timeline: store.snapshot.timelines[s.id]) || rollup.count > 0)
                if ownNeeds {
                    needsYou.append(s)
                } else if ownWorking {
                    working.append(s)
                } else {
                    settled.append(s)
                }
            }
            if !needsYou.isEmpty {
                result.append(DisplayGroup(
                    id: "att:needs_you",
                    kind: ProtocolConstants.sidebarStatusNeedsYou,
                    label: skeinTr(locale, SkeinStr.sidebar_section_needs_you),
                    projectId: "",
                    hostId: "",
                    harness: "",
                    sessions: needsYou
                ))
            }
            if !working.isEmpty {
                result.append(DisplayGroup(
                    id: "att:working",
                    kind: ProtocolConstants.sidebarStatusWorking,
                    label: skeinTr(locale, SkeinStr.sidebar_section_working),
                    projectId: "",
                    hostId: "",
                    harness: "",
                    sessions: working
                ))
            }
            if !settled.isEmpty {
                result.append(DisplayGroup(
                    id: "att:settled",
                    kind: ProtocolConstants.sidebarStatusSettled,
                    label: skeinTr(locale, SkeinStr.sidebar_section_settled),
                    projectId: "",
                    hostId: "",
                    harness: "",
                    sessions: settled
                ))
            }

        case .harness:
            var byHarness: [String: [Session]] = [:]
            for s in nonPinned {
                let h = HarnessRegistry.normalizeKind(s.lastTurnHarness.isEmpty ? s.harness : s.lastTurnHarness)
                let key = h.isEmpty ? "other" : h
                byHarness[key, default: []].append(s)
            }
            for key in byHarness.keys.sorted(by: { HarnessRegistry.order($0) < HarnessRegistry.order($1) }) {
                let label = key == "other" ? skeinTr(locale, SkeinStr.sidebar_harness_unknown) : HarnessRegistry.displayName(key)
                result.append(DisplayGroup(
                    id: "harness:\(key)",
                    kind: "harness",
                    label: label,
                    projectId: "",
                    hostId: "",
                    harness: key,
                    sessions: byHarness[key] ?? []
                ))
            }

        case .host:
            var byHost: [String: [Session]] = [:]
            for s in nonPinned {
                let key = s.hostId.isEmpty ? "host-local" : s.hostId
                byHost[key, default: []].append(s)
            }
            for key in byHost.keys.sorted() {
                let hs = hMap[key]
                let isLocal = key == "host-local" || hs?.effectiveMode == ProtocolConstants.transportLocal
                let label = localizedHostDisplayName(locale: locale, isLocal: isLocal, name: hs?.host.name ?? "", hostId: key)
                result.append(DisplayGroup(
                    id: "host:\(key)",
                    kind: "host",
                    label: label,
                    projectId: "",
                    hostId: key,
                    harness: "",
                    sessions: byHost[key] ?? []
                ))
            }

        case .recent:
            if !nonPinned.isEmpty {
                result.append(DisplayGroup(
                    id: "recent",
                    kind: "recent",
                    label: skeinTr(locale, SkeinStr.sidebar_view_recent),
                    projectId: "",
                    hostId: "",
                    harness: "",
                    sessions: nonPinned
                ))
            }
        }

        return result
    }

    private var reorderableProjectsForHost: [String: [Project]] {
        var map: [String: [Project]] = [:]
        for p in store.snapshot.projects {
            map[p.hostId, default: []].append(p)
        }
        for (hid, list) in map {
            map[hid] = list.sorted { a, b in
                if a.sortOrder != b.sortOrder { return a.sortOrder < b.sortOrder }
                return a.name.lowercased() < b.name.lowercased()
            }
        }
        return map
    }

    // MARK: - Body

    public var body: some View {
        let groups = displayGroups
        let drafts = orphanNewSessionDrafts
        let hasNoHostsOrProjects = store.snapshot.hosts.isEmpty || store.snapshot.projects.isEmpty

        VStack(spacing: 0) {
            headerBar
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .padding(.top, SkeinWidgetTokens.space1)
                .padding(.bottom, SkeinWidgetTokens.space2)

            if !store.snapshot.hosts.isEmpty {
                searchAndControlsBar
                    .padding(.horizontal, SkeinWidgetTokens.space3)
                    .padding(.bottom, SkeinWidgetTokens.space2)
            }

            if hasNoHostsOrProjects && allUnarchivedSessions.isEmpty {
                welcomeStateView
            } else {
                List {
                    if !drafts.isEmpty {
                        Section {
                            ForEach(drafts, id: \.key) { item in
                                orphanDraftRow(key: item.key, draft: item.draft)
                                    .listRowBackground(palette.surface)
                                    .listRowSeparatorTint(palette.borderSubtle)
                            }
                        } header: {
                            sectionHeaderLabel(
                                icon: "doc.badge.ellipsis",
                                title: skeinTr(locale, SkeinStr.sidebar_draft_section),
                                count: drafts.count,
                                tint: palette.badgeWarning
                            )
                        }
                    }

                    if groups.isEmpty {
                        Section {
                            emptyListStateView
                                .listRowBackground(Color.clear)
                                .listRowSeparator(.hidden)
                        }
                    } else {
                        ForEach(groups) { group in
                            let isCollapsed = store.collapsedGroups.contains(group.id)
                            Section {
                                if !isCollapsed {
                                    if group.sessions.isEmpty && group.kind == "project" {
                                        projectEmptyRow(group)
                                            .listRowBackground(palette.surface)
                                            .listRowSeparatorTint(palette.borderSubtle)
                                    } else {
                                        ForEach(group.sessions) { session in
                                            sessionRow(session, showProjectBadge: store.groupMode != .projects)
                                                .listRowBackground(
                                                    store.activeThreadSessionId == session.id
                                                        ? palette.surfaceHover
                                                        : palette.surface
                                                )
                                                .listRowSeparatorTint(palette.borderSubtle)
                                        }
                                    }
                                }
                            } header: {
                                groupHeaderView(group, isCollapsed: isCollapsed)
                            }
                        }
                    }

                    // Archived Sessions Footer Link
                    Section {
                        Button {
                            store.openArchivedSessions()
                        } label: {
                            HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                                Image(systemName: "archivebox")
                                    .font(.system(size: 15, weight: .medium))
                                    .foregroundStyle(palette.textMuted)
                                Text(skeinTr(locale, SkeinStr.sidebar_show_archived))
                                    .font(.skein(size: 14, weight: .medium))
                                    .foregroundStyle(palette.textMuted)
                                Spacer()
                                if archivedCount > 0 {
                                    Text("\(archivedCount)")
                                        .font(.skeinMono(size: 11.5, weight: .medium))
                                        .foregroundStyle(palette.textMuted)
                                }
                                Image(systemName: "chevron.right")
                                    .font(.system(size: 12, weight: .semibold))
                                    .foregroundStyle(palette.textMuted.opacity(0.6))
                            }
                            .frame(minHeight: 44)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .listRowBackground(palette.surface)
                    }
                }
                .listStyle(.insetGrouped)
                .scrollContentBackground(.hidden)
                .background(palette.background)
                .safeAreaInset(edge: .bottom) {
                    // Reserve breathing room for the floating 4-tab bar on compact iPhones.
                    if horizontalSizeClass != .regular {
                        Color.clear.frame(height: 76)
                    }
                }
                .refreshable {
                    await store.client.refreshSnapshot(forceFull: false)
                }
            }
        }
        .background(palette.background)
        .toolbar(.hidden, for: .navigationBar)
        .sheet(isPresented: $showHostSwitcher) {
            HostSwitcherSheet(
                onDismiss: { showHostSwitcher = false },
                onManageHosts: {
                    store.activeTab = .hosts
                    store.navigationPath = []
                },
                onOpenPairing: {
                    store.openQrPairing()
                }
            )
            .environmentObject(store)
            .environment(\.skeinPalette, palette)
            .environment(\.skeinLocale, locale)
            .preferredColorScheme(palette.isDark ? .dark : .light)
            .presentationDetents([.medium, .large])
        }
        .sheet(isPresented: $showNewSessionPicker) {
            NewSessionProjectSheet(
                activeProjectId: store.activeThreadSessionId.flatMap { store.snapshot.sessions[$0]?.projectId },
                onDismiss: { showNewSessionPicker = false },
                onOpenNewProject: {
                    projectOpenHostId = effectiveHostFilter
                    showProjectOpenSheet = true
                }
            )
            .environmentObject(store)
            .environment(\.skeinPalette, palette)
            .environment(\.skeinLocale, locale)
            .preferredColorScheme(palette.isDark ? .dark : .light)
            .presentationDetents([.large])
        }
        .sheet(isPresented: $showProjectOpenSheet) {
            ProjectOpenSheet(
                initialHostId: projectOpenHostId,
                onDismiss: { showProjectOpenSheet = false },
                onOpenPairing: { store.openQrPairing() }
            )
            .environmentObject(store)
            .environment(\.skeinPalette, palette)
            .environment(\.skeinLocale, locale)
            .preferredColorScheme(palette.isDark ? .dark : .light)
            .presentationDetents([.large])
        }
        .alert(skeinTr(locale, SkeinStr.thread_rename_title), isPresented: Binding(
            get: { renamingSession != nil },
            set: { if !$0 { renamingSession = nil } }
        )) {
            TextField(skeinTr(locale, SkeinStr.thread_rename_placeholder), text: $renameText)
            Button(skeinTr(locale, SkeinStr.common_cancel), role: .cancel) { renamingSession = nil }
            Button(skeinTr(locale, SkeinStr.thread_rename_save)) {
                guard let target = renamingSession else { return }
                let trimmed = renameText.trimmingCharacters(in: .whitespacesAndNewlines)
                renamingSession = nil
                guard !trimmed.isEmpty else { return }
                Task {
                    do {
                        try await store.client.renameSession(hostId: target.hostId, sessionId: target.id, title: trimmed)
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
            Button(skeinTr(locale, SkeinStr.common_cancel), role: .cancel) { deletingSession = nil }
            Button(skeinTr(locale, SkeinStr.session_delete_confirm_action), role: .destructive) {
                guard let target = deletingSession else { return }
                deletingSession = nil
                Task {
                    do {
                        try await store.client.deleteSession(hostId: target.hostId, sessionId: target.id)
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
        .alert(skeinTr(locale, SkeinStr.project_remove_action), isPresented: Binding(
            get: { removingProject != nil },
            set: { if !$0 { removingProject = nil } }
        )) {
            Button(skeinTr(locale, SkeinStr.common_cancel), role: .cancel) { removingProject = nil }
            Button(skeinTr(locale, SkeinStr.common_remove), role: .destructive) {
                guard let target = removingProject else { return }
                removingProject = nil
                Task {
                    do {
                        try await store.client.removeProject(hostId: target.hostId, projectId: target.id)
                    } catch {
                        store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
                    }
                }
            }
        } message: {
            if let target = removingProject {
                Text(target.name.isEmpty ? target.rootPath : target.name)
            }
        }
    }

    // MARK: - Header Bar

    private var headerBar: some View {
        HStack(spacing: SkeinWidgetTokens.spaceTight) {
            hostStatusPill
            Spacer(minLength: 4)

            if store.totalPendingApprovalCount > 0 {
                Button {
                    store.openApprovals()
                } label: {
                    HStack(spacing: 4) {
                        Image(systemName: "shield.lefthalf.filled.badge.checkmark")
                            .font(.system(size: 13, weight: .semibold))
                        Text("\(store.totalPendingApprovalCount)")
                            .font(.skeinMono(size: 12, weight: .bold))
                    }
                    .foregroundStyle(palette.badgeWarning)
                    .padding(.horizontal, SkeinWidgetTokens.space2)
                    .frame(minHeight: 34)
                    .background(
                        Capsule()
                            .fill(palette.badgeWarning.opacity(0.16))
                            .overlay(Capsule().strokeBorder(palette.badgeWarning.opacity(0.35), lineWidth: 0.75))
                    )
                    .frame(minWidth: 44, minHeight: 44)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(skeinTr(locale, SkeinStr.sessions_unread_approvals, store.totalPendingApprovalCount))
            }

            headerCircleButton(symbol: "magnifyingglass", label: skeinTr(locale, SkeinStr.picker_title)) {
                openQuickPicker()
            }

            headerCircleButton(symbol: "folder.badge.plus", label: skeinTr(locale, SkeinStr.sidebar_open_project)) {
                projectOpenHostId = effectiveHostFilter
                showProjectOpenSheet = true
            }

            Button {
                if store.snapshot.projects.isEmpty {
                    projectOpenHostId = effectiveHostFilter
                    showProjectOpenSheet = true
                } else {
                    showNewSessionPicker = true
                }
            } label: {
                Image(systemName: "plus")
                    .font(.system(size: 16, weight: .bold))
                    .foregroundStyle(palette.primaryButtonColors.foreground)
                    .frame(width: 34, height: 34)
                    .background(Circle().fill(palette.primaryButtonColors.background))
                    .frame(width: 44, height: 44)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(skeinTr(locale, SkeinStr.sidebar_new_thread))
        }
    }

    private func headerCircleButton(symbol: String, label: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: symbol)
                .font(.system(size: 15, weight: .medium))
                .foregroundStyle(palette.text)
                .frame(width: 34, height: 34)
                .background(
                    Circle()
                        .fill(palette.surface)
                        .overlay(Circle().strokeBorder(palette.borderSubtle, lineWidth: 0.75))
                )
                .frame(width: 44, height: 44)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
    }

    private var hostStatusPill: some View {
        let hosts = store.snapshot.hosts
        let liveCount = hosts.filter(\.isLive).count
        let anyConnecting = hosts.contains(where: \.isConnectingOrSyncing)
        let dotColor: Color = hosts.isEmpty ? palette.textMuted : (anyConnecting ? palette.badgeWarning : (liveCount > 0 ? palette.badgeSuccess : palette.textMuted))

        let label: String = {
            if hosts.isEmpty {
                return skeinTr(locale, SkeinStr.sessions_host_none)
            }
            if !effectiveHostFilter.isEmpty, let scoped = hostStateById[effectiveHostFilter] {
                let isLocal = scoped.host.id == "host-local" || scoped.effectiveMode == ProtocolConstants.transportLocal
                let name = localizedHostDisplayName(locale: locale, isLocal: isLocal, name: scoped.host.name, hostId: scoped.host.id)
                if scoped.isConnectingOrSyncing { return skeinTr(locale, SkeinStr.sessions_host_connecting_named, name) }
                if scoped.isLive || scoped.host.connected { return skeinTr(locale, SkeinStr.sessions_host_online_named, name) }
                return skeinTr(locale, SkeinStr.sessions_host_offline_named, name)
            }
            if hosts.count == 1, let only = hosts.first {
                let isLocal = only.host.id == "host-local" || only.effectiveMode == ProtocolConstants.transportLocal
                let name = localizedHostDisplayName(locale: locale, isLocal: isLocal, name: only.host.name, hostId: only.host.id)
                if only.isConnectingOrSyncing { return skeinTr(locale, SkeinStr.sessions_host_connecting_named, name) }
                if only.isLive || only.host.connected { return skeinTr(locale, SkeinStr.sessions_host_online_named, name) }
                return skeinTr(locale, SkeinStr.sessions_host_offline_named, name)
            }
            return skeinTr(locale, SkeinStr.sessions_host_online_count, liveCount, hosts.count)
        }()

        return Button {
            if hosts.isEmpty {
                store.openQrPairing()
            } else {
                showHostSwitcher = true
            }
        } label: {
            HStack(spacing: 7) {
                if anyConnecting {
                    ProgressView()
                        .progressViewStyle(.circular)
                        .scaleEffect(0.6)
                        .tint(palette.badgeWarning)
                        .frame(width: 12, height: 12)
                } else {
                    Circle().fill(dotColor).frame(width: 8, height: 8)
                }
                Text(label)
                    .font(.skein(size: 13.5, weight: .semibold))
                    .foregroundStyle(palette.text)
                    .lineLimit(1)
                if !hosts.isEmpty {
                    Image(systemName: "chevron.down")
                        .font(.system(size: 10.5, weight: .semibold))
                        .foregroundStyle(palette.textMuted)
                }
            }
            .padding(.horizontal, SkeinWidgetTokens.space3)
            .frame(minHeight: 36)
            .background(
                Capsule()
                    .fill(palette.surface)
                    .overlay(Capsule().strokeBorder(palette.borderSubtle, lineWidth: 0.75))
            )
            .frame(minWidth: 44, minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    // MARK: - Search, Filter Pills, Group Mode & Sort Menus

    private var searchAndControlsBar: some View {
        VStack(spacing: SkeinWidgetTokens.space2) {
            HStack(spacing: SkeinWidgetTokens.space2) {
                Image(systemName: "magnifyingglass")
                    .font(.system(size: 14, weight: .medium))
                    .foregroundStyle(palette.textMuted)
                TextField(skeinTr(locale, SkeinStr.sidebar_search_placeholder), text: Binding(
                    get: { store.searchQuery },
                    set: { store.setSearchQuery($0) }
                ))
                .font(.skein(size: 14, weight: .regular))
                .foregroundStyle(palette.text)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled(true)

                if !store.searchQuery.isEmpty {
                    Button {
                        store.setSearchQuery("")
                    } label: {
                        Image(systemName: "xmark.circle.fill")
                            .font(.system(size: 15))
                            .foregroundStyle(palette.textMuted)
                            .frame(width: 44, height: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(skeinTr(locale, SkeinStr.sidebar_search_clear))
                }
            }
            .padding(.leading, SkeinWidgetTokens.space3)
            .padding(.trailing, store.searchQuery.isEmpty ? SkeinWidgetTokens.space3 : SkeinWidgetTokens.space1)
            .frame(minHeight: 44)
            .background(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                    .fill(palette.sliderTrackBg)
                    .overlay(
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                            .strokeBorder(palette.borderControl, lineWidth: SkeinWidgetTokens.borderResting)
                    )
            )

            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: SkeinWidgetTokens.spaceTight) {
                    filterPill(.all, label: skeinTr(locale, SkeinStr.sessions_filter_all), count: nil)
                    filterPill(.needsApproval, label: skeinTr(locale, SkeinStr.sessions_filter_needs_approval), count: needsApprovalCount > 0 ? needsApprovalCount : nil, highlight: needsApprovalCount > 0 ? palette.badgeWarning : nil)
                    filterPill(.running, label: skeinTr(locale, SkeinStr.sessions_filter_running), count: runningCount > 0 ? runningCount : nil, highlight: runningCount > 0 ? palette.statusInfo : nil)
                    filterPill(.idle, label: skeinTr(locale, SkeinStr.sessions_filter_idle), count: nil)

                    Divider()
                        .frame(height: 18)
                        .background(palette.borderSubtle)
                        .padding(.horizontal, 2)

                    groupModeMenu
                    sortOrderMenu
                }
            }
        }
    }

    private func filterPill(_ target: SessionFilter, label: String, count: Int?, highlight: Color? = nil) -> some View {
        let isSelected = store.sessionFilter == target
        return Button {
            store.sessionFilter = target
        } label: {
            HStack(spacing: 4) {
                Text(label)
                    .font(.skein(size: 12.5, weight: isSelected ? .semibold : .medium))
                    .lineLimit(1)
                if let count {
                    Text("\(count)")
                        .font(.skeinMono(size: 10.5, weight: .bold))
                        .foregroundStyle(isSelected ? palette.accentText.opacity(0.9) : (highlight ?? palette.textMuted))
                }
            }
            .foregroundStyle(isSelected ? palette.accentText : palette.text)
            .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
            .frame(minHeight: 32)
            .background(
                Capsule()
                    .fill(isSelected ? palette.activeControlTint : palette.surface)
                    .overlay(
                        Capsule()
                            .strokeBorder(isSelected ? Color.clear : palette.borderSubtle, lineWidth: 0.75)
                    )
            )
            .frame(minWidth: 44, minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    private var groupModeMenu: some View {
        Menu {
            ForEach(SessionGroupMode.selectableModes, id: \.rawValue) { mode in
                Button {
                    store.setGroupMode(mode)
                } label: {
                    HStack {
                        Text(groupModeLabel(mode))
                        if store.groupMode == mode {
                            Image(systemName: "checkmark")
                        }
                    }
                }
            }
        } label: {
            HStack(spacing: 4) {
                Image(systemName: "square.grid.2x2")
                    .font(.system(size: 11.5, weight: .medium))
                Text(groupModeLabel(store.groupMode))
                    .font(.skein(size: 12.5, weight: .medium))
                    .lineLimit(1)
                Image(systemName: "chevron.down")
                    .font(.system(size: 9.5, weight: .semibold))
            }
            .foregroundStyle(palette.textMuted)
            .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
            .frame(minHeight: 32)
            .background(
                Capsule()
                    .fill(palette.surface)
                    .overlay(Capsule().strokeBorder(palette.borderSubtle, lineWidth: 0.75))
            )
            .frame(minWidth: 44, minHeight: 44)
            .contentShape(Rectangle())
        }
        .accessibilityLabel(skeinTr(locale, SkeinStr.sidebar_group_by_label))
    }

    private var sortOrderMenu: some View {
        Menu {
            ForEach(SessionSortOrder.allCases, id: \.rawValue) { order in
                Button {
                    store.setSortOrder(order)
                } label: {
                    HStack {
                        Text(order == .updated ? skeinTr(locale, SkeinStr.sidebar_sort_updated) : skeinTr(locale, SkeinStr.sidebar_sort_created))
                        if store.sortOrder == order {
                            Image(systemName: "checkmark")
                        }
                    }
                }
            }
        } label: {
            HStack(spacing: 4) {
                Image(systemName: "arrow.up.arrow.down")
                    .font(.system(size: 11.5, weight: .medium))
                Text(store.sortOrder == .updated ? skeinTr(locale, SkeinStr.sidebar_sort_updated) : skeinTr(locale, SkeinStr.sidebar_sort_created))
                    .font(.skein(size: 12.5, weight: .medium))
                    .lineLimit(1)
            }
            .foregroundStyle(palette.textMuted)
            .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
            .frame(minHeight: 32)
            .background(
                Capsule()
                    .fill(palette.surface)
                    .overlay(Capsule().strokeBorder(palette.borderSubtle, lineWidth: 0.75))
            )
            .frame(minWidth: 44, minHeight: 44)
            .contentShape(Rectangle())
        }
        .accessibilityLabel(skeinTr(locale, SkeinStr.sidebar_sort_by_label))
    }

    private func groupModeLabel(_ mode: SessionGroupMode) -> String {
        switch mode {
        case .projects: return skeinTr(locale, SkeinStr.sidebar_view_projects)
        case .attention: return skeinTr(locale, SkeinStr.sidebar_view_attention)
        case .status: return skeinTr(locale, SkeinStr.sidebar_view_status)
        case .harness: return skeinTr(locale, SkeinStr.sidebar_view_harness)
        case .host: return skeinTr(locale, SkeinStr.sidebar_view_host)
        case .recent: return skeinTr(locale, SkeinStr.sidebar_view_recent)
        }
    }

    // MARK: - Section Headers & Project Reordering

    private func sectionHeaderLabel(icon: String, title: String, count: Int, tint: Color) -> some View {
        HStack(spacing: 6) {
            Image(systemName: icon)
                .font(.system(size: 12, weight: .semibold))
                .foregroundStyle(tint)
            Text(title)
                .font(.skein(size: 12.5, weight: .semibold))
                .foregroundStyle(palette.textMuted)
            Text("\(count)")
                .font(.skeinMono(size: 11, weight: .medium))
                .foregroundStyle(palette.textMuted)
        }
        .textCase(nil)
    }

    private func groupHeaderView(_ group: DisplayGroup, isCollapsed: Bool) -> some View {
        let proj = projectMap[group.projectId]
        let reorderList = reorderableProjectsForHost[group.hostId] ?? []
        let projIdx = reorderList.firstIndex(where: { $0.id == group.projectId })

        return HStack(spacing: SkeinWidgetTokens.spaceTight) {
            Button {
                store.toggleGroupCollapsed(group.id)
            } label: {
                HStack(spacing: 7) {
                    Image(systemName: isCollapsed ? "chevron.right" : "chevron.down")
                        .font(.system(size: 10.5, weight: .semibold))
                        .foregroundStyle(palette.textMuted)
                        .frame(width: 14)

                    if group.kind == "project", let proj {
                        ProjectAvatarView(project: proj, fallbackName: group.label, size: 18)
                    } else if group.kind == ProtocolConstants.sidebarGroupKindPinned {
                        Image(systemName: "pin.fill")
                            .font(.system(size: 11.5))
                            .foregroundStyle(palette.accent)
                    } else if group.kind == "harness" {
                        BrandLogoView(brandId: resolveHarnessBrandId(group.harness), size: 15)
                    } else if group.kind == ProtocolConstants.sidebarStatusNeedsYou {
                        Image(systemName: "exclamationmark.circle.fill")
                            .font(.system(size: 12))
                            .foregroundStyle(palette.badgeWarning)
                    } else if group.kind == ProtocolConstants.sidebarStatusWorking {
                        Image(systemName: "sparkles")
                            .font(.system(size: 12))
                            .foregroundStyle(palette.statusInfo)
                    } else if group.kind == "host" {
                        Image(systemName: "server.rack")
                            .font(.system(size: 12))
                            .foregroundStyle(palette.textMuted)
                    }

                    Text(group.label)
                        .font(.skein(size: 12.5, weight: .semibold))
                        .foregroundStyle(palette.text)
                        .lineLimit(1)

                    if let proj, !proj.isGit {
                        Text(skeinTr(locale, SkeinStr.workspace_kind_folder_badge))
                            .font(.skein(size: 9.5, weight: .semibold))
                            .foregroundStyle(palette.textMuted)
                            .padding(.horizontal, 5)
                            .padding(.vertical, 1.5)
                            .background(Capsule().fill(palette.surfaceInset))
                    }

                    Text("\(group.sessions.count)")
                        .font(.skeinMono(size: 11, weight: .medium))
                        .foregroundStyle(palette.textMuted)
                    Spacer(minLength: 4)
                }
                .frame(minHeight: 44)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if group.kind == "project", let proj {
                Button {
                    createThreadInProject(proj)
                } label: {
                    Image(systemName: "plus")
                        .font(.system(size: 12.5, weight: .semibold))
                        .foregroundStyle(palette.textMuted)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(skeinTr(locale, SkeinStr.sidebar_new_thread))

                Menu {
                    Button {
                        createThreadInProject(proj)
                    } label: {
                        Label(skeinTr(locale, SkeinStr.sidebar_new_thread), systemImage: "plus.bubble")
                    }
                    if let idx = projIdx {
                        if idx > 0 {
                            Button {
                                reorderProject(proj, hostId: group.hostId, toIndex: 0)
                            } label: {
                                Label(skeinTr(locale, SkeinStr.project_action_move_top), systemImage: "arrow.up.to.line")
                            }
                            Button {
                                reorderProject(proj, hostId: group.hostId, toIndex: idx - 1)
                            } label: {
                                Label(skeinTr(locale, SkeinStr.project_action_move_up), systemImage: "arrow.up")
                            }
                        }
                        if idx < reorderList.count - 1 {
                            Button {
                                reorderProject(proj, hostId: group.hostId, toIndex: idx + 1)
                            } label: {
                                Label(skeinTr(locale, SkeinStr.project_action_move_down), systemImage: "arrow.down")
                            }
                        }
                    }
                    Divider()
                    Button(role: .destructive) {
                        removingProject = proj
                    } label: {
                        Label(skeinTr(locale, SkeinStr.project_remove_action), systemImage: "trash")
                    }
                } label: {
                    Image(systemName: "ellipsis")
                        .font(.system(size: 13, weight: .semibold))
                        .foregroundStyle(palette.textMuted)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .accessibilityLabel(skeinTr(locale, SkeinStr.thread_action_more))
            }
        }
        .textCase(nil)
    }

    private func projectEmptyRow(_ group: DisplayGroup) -> some View {
        let proj = projectMap[group.projectId]
        return Button {
            if let proj { createThreadInProject(proj) }
        } label: {
            HStack(spacing: SkeinWidgetTokens.space2) {
                Image(systemName: "plus.bubble")
                    .font(.system(size: 14, weight: .medium))
                    .foregroundStyle(palette.activeControlTint)
                Text(skeinTr(locale, SkeinStr.sidebar_project_empty_threads))
                    .font(.skein(size: 13, weight: .regular))
                    .foregroundStyle(palette.textMuted)
                Spacer()
            }
            .frame(minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    // MARK: - Orphan New-Session Draft Row

    private func orphanDraftRow(key: String, draft: PersistedNewSessionDraft) -> some View {
        let proj = projectMap[draft.projectId]
        let pName = (proj?.name.isEmpty == false ? proj?.name : nil) ?? skeinTr(locale, SkeinStr.sidebar_no_project)
        let snippet: String = {
            let trimmed = draft.prompt.trimmingCharacters(in: .whitespacesAndNewlines)
            if !trimmed.isEmpty { return trimmed }
            if draft.attachments.count == 1 { return skeinTr(locale, SkeinStr.sidebar_draft_attachment) }
            return skeinTr(locale, SkeinStr.sidebar_draft_attachments_count, draft.attachments.count)
        }()

        return Button {
            store.openNewDraftThread(
                projectId: draft.projectId.isEmpty ? nil : draft.projectId,
                worktreeId: draft.worktreeId.isEmpty ? nil : draft.worktreeId,
                draftKey: key
            )
        } label: {
            HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                ProjectAvatarView(project: proj, fallbackName: pName, size: 28)
                VStack(alignment: .leading, spacing: 3) {
                    Text(pName)
                        .font(.skein(size: 14, weight: .semibold))
                        .foregroundStyle(palette.text)
                        .lineLimit(1)
                    HStack(spacing: 4) {
                        Text(skeinTr(locale, SkeinStr.sidebar_draft_prefix))
                            .font(.skein(size: 12.5, weight: .semibold))
                            .foregroundStyle(palette.badgeDeletion)
                        Text(snippet)
                            .font(.skein(size: 12.5, weight: .regular))
                            .foregroundStyle(palette.textMuted)
                            .lineLimit(1)
                    }
                }
                Spacer(minLength: 4)
            }
            .frame(minHeight: 48)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .swipeActions(edge: .trailing, allowsFullSwipe: true) {
            Button(role: .destructive) {
                store.deleteNewSessionDraft(key: key)
            } label: {
                Label(skeinTr(locale, SkeinStr.sidebar_draft_discard), systemImage: "trash")
            }
            .tint(palette.badgeDeletion)
        }
    }

    // MARK: - Session Row

    private func sessionRow(_ session: Session, showProjectBadge: Bool) -> some View {
        let project = projectMap[session.projectId]
        let pName = (project?.name.isEmpty == false ? project?.name : nil) ?? ""
        let digest = store.digests[session.id]
        let rollup = rollupParentActiveSubagents(activeByParent: store.activeSubagentsByParent, parentId: session.id)
        let pendingApprovals = store.snapshot.approvals[session.id] ?? []
        let pendingApprovalCount = max(pendingApprovals.count, session.unreadApprovals)
        let hasError = session.status == ProtocolConstants.sessionError
        let needsInput = session.status == ProtocolConstants.sessionWaitingApproval || pendingApprovalCount > 0 || rollup.waitingApproval
        let isRunning = !needsInput && !hasError && session.status != ProtocolConstants.sessionStopped
            && (isSessionEffectivelyRunning(session: session, timeline: store.snapshot.timelines[session.id]) || rollup.count > 0)
        let isSleeping = session.status == ProtocolConstants.sessionStopped
        let draft = store.composerDrafts.sessionDrafts[session.id]
        let hasDraft = draft.map { !$0.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || !$0.attachments.isEmpty } ?? false
        let primaryHarness = session.lastTurnHarness.isEmpty ? session.harness : session.lastTurnHarness
        let displayHarnesses: [String] = {
            var arr: [String] = []
            if !primaryHarness.isEmpty { arr.append(primaryHarness) }
            for h in session.usedHarnesses where !h.isEmpty && !arr.contains(h) {
                arr.append(h)
            }
            return arr.isEmpty ? [ProtocolConstants.harnessCodex] : arr
        }()
        let branch = session.sourceContext?.branch ?? ""
        let overlapCount = max(store.snapshot.overlapsForSession(session.id).count, digest?.overlapCount ?? 0)
        let completedAgeIso = (session.lastCompletedAt?.isEmpty == false ? session.lastCompletedAt : nil) ?? session.updatedAt
        let ageText = formatRelativeAge(from: completedAgeIso, localeTag: locale)
        let rowBg = store.activeThreadSessionId == session.id ? palette.surfaceHover : palette.surface

        return Button {
            store.openThread(session.id, hostId: session.hostId)
        } label: {
            HStack(alignment: .center, spacing: SkeinWidgetTokens.spaceSnug) {
                // Leading Mascot + Overlapped Harness Logo (when running/needs input) OR Harness Logo
                ZStack(alignment: .topTrailing) {
                    if needsInput || isRunning {
                        SidebarMascotWithHarnessOverlap(
                            pose: needsInput ? .sidebarNeedsInput : .sidebarWorking,
                            sessionId: session.id,
                            harnesses: displayHarnesses,
                            cutoutRingColor: rowBg
                        )
                    } else {
                        BrandLogoView(brandId: resolveHarnessBrandId(primaryHarness), size: 20)
                            .frame(width: 28, height: 24)
                    }

                    if session.unread {
                        Circle()
                            .fill(palette.badgeDeletion)
                            .frame(width: 8.5, height: 8.5)
                            .overlay(Circle().strokeBorder(rowBg, lineWidth: 1))
                            .offset(x: 2, y: -2)
                            .accessibilityLabel(skeinTr(locale, SkeinStr.sidebar_badge_unread))
                    }
                }
                .frame(minWidth: 30, alignment: .leading)

                // Center Content
                VStack(alignment: .leading, spacing: 3) {
                    HStack(spacing: 5) {
                        if session.pinned {
                            Image(systemName: "pin.fill")
                                .font(.system(size: 10.5))
                                .foregroundStyle(palette.accent)
                                .accessibilityLabel(skeinTr(locale, SkeinStr.sidebar_badge_pinned))
                        }
                        Text(session.title.isEmpty ? session.id : session.title)
                            .font(.skein(size: 14, weight: (session.unread || needsInput) ? .semibold : .medium))
                            .foregroundStyle(palette.text)
                            .lineLimit(1)
                        if session.muted {
                            Image(systemName: "bell.slash")
                                .font(.system(size: 10.5))
                                .foregroundStyle(palette.textMuted)
                                .accessibilityLabel(skeinTr(locale, SkeinStr.sidebar_badge_muted))
                        }
                        if !session.parentSessionId.isEmpty {
                            Text(skeinTr(locale, SkeinStr.sidebar_child_badge))
                                .font(.skein(size: 9.5, weight: .semibold))
                                .foregroundStyle(palette.statusSteer)
                                .padding(.horizontal, 5)
                                .padding(.vertical, 1)
                                .background(Capsule().fill(palette.statusSteer.opacity(0.14)))
                        }
                    }

                    // Subtitle: WeChat-style [Draft] OR Subagent rollup OR Active tool / summary
                    if hasDraft, let draft {
                        HStack(spacing: 4) {
                            Text(skeinTr(locale, SkeinStr.sidebar_draft_prefix))
                                .font(.skein(size: 12, weight: .semibold))
                                .foregroundStyle(palette.badgeDeletion)
                            Text(draftSnippet(draft))
                                .font(.skein(size: 12, weight: .regular))
                                .foregroundStyle(palette.textMuted)
                                .lineLimit(1)
                        }
                    } else if rollup.count > 0 {
                        HStack(spacing: 5) {
                            Image(systemName: rollup.waitingApproval ? "exclamationmark.triangle.fill" : "person.2.fill")
                                .font(.system(size: 10.5))
                                .foregroundStyle(rollup.waitingApproval ? palette.badgeWarning : palette.statusInfo)
                            Text(
                                rollup.count == 1
                                    ? skeinTr(locale, SkeinStr.sidebar_subagent_running_one)
                                    : skeinTr(locale, SkeinStr.sidebar_subagent_running_many, rollup.count)
                            )
                            .font(.skein(size: 12, weight: .medium))
                            .foregroundStyle(rollup.waitingApproval ? palette.badgeWarning : palette.statusInfo)
                            .lineLimit(1)
                        }
                    } else if let tool = digest?.activeTool, !tool.isEmpty, isRunning {
                        Text(skeinTr(locale, SkeinStr.sessions_active_tool, tool))
                            .font(.skeinMono(size: 11.5, weight: .regular))
                            .foregroundStyle(palette.statusInfo)
                            .lineLimit(1)
                    } else if let summary = digest?.summary, !summary.isEmpty {
                        Text(summary)
                            .font(.skein(size: 12, weight: .regular))
                            .foregroundStyle(palette.textMuted)
                            .lineLimit(1)
                    }

                    // Meta Row: Project badge + branch + diff stats + overlap + completed age
                    HStack(spacing: 6) {
                        if showProjectBadge && !pName.isEmpty {
                            HStack(spacing: 3) {
                                ProjectAvatarView(project: project, fallbackName: pName, size: 12)
                                Text(pName)
                                    .font(.skein(size: 11, weight: .regular))
                                    .foregroundStyle(palette.textMuted)
                                    .lineLimit(1)
                            }
                        }
                        if !branch.isEmpty {
                            HStack(spacing: 2) {
                                Image(systemName: "arrow.triangle.branch")
                                    .font(.system(size: 9.5))
                                    .foregroundStyle(palette.textMuted)
                                Text(branch)
                                    .font(.skeinMono(size: 10.5, weight: .regular))
                                    .foregroundStyle(palette.textMuted)
                                    .lineLimit(1)
                            }
                        }
                        if session.additions > 0 || session.deletions > 0 {
                            HStack(spacing: 3) {
                                if session.additions > 0 {
                                    Text("+\(session.additions)")
                                        .font(.skeinMono(size: 10.5, weight: .medium))
                                        .foregroundStyle(palette.badgeAddition)
                                }
                                if session.deletions > 0 {
                                    Text("-\(session.deletions)")
                                        .font(.skeinMono(size: 10.5, weight: .medium))
                                        .foregroundStyle(palette.badgeDeletion)
                                }
                            }
                        }
                        if overlapCount > 0 {
                            Text(skeinTr(locale, SkeinStr.sidebar_overlap_badge, overlapCount))
                                .font(.skein(size: 10, weight: .semibold))
                                .foregroundStyle(palette.badgeWarning)
                                .padding(.horizontal, 5)
                                .padding(.vertical, 1)
                                .background(Capsule().fill(palette.badgeWarning.opacity(0.14)))
                        }
                        Spacer(minLength: 2)
                        if !ageText.isEmpty && !isRunning && !needsInput {
                            Text(ageText)
                                .font(.skeinMono(size: 10.5, weight: .regular))
                                .foregroundStyle(palette.textMuted)
                        }
                    }
                }

                // Trailing Status Badge
                trailingBadge(
                    hasError: hasError,
                    needsInput: needsInput,
                    pendingCount: max(pendingApprovalCount, rollup.approvalCount),
                    isSleeping: isSleeping
                )
            }
            .padding(.vertical, 3)
            .frame(minHeight: 52)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .swipeActions(edge: .leading, allowsFullSwipe: true) {
            Button {
                setSessionPinned(session, pinned: !session.pinned)
            } label: {
                Label(
                    session.pinned ? skeinTr(locale, SkeinStr.thread_action_unpin) : skeinTr(locale, SkeinStr.thread_action_pin),
                    systemImage: session.pinned ? "pin.slash" : "pin"
                )
            }
            .tint(palette.accent)
        }
        .swipeActions(edge: .trailing, allowsFullSwipe: false) {
            Button(role: .destructive) {
                deletingSession = session
            } label: {
                Label(skeinTr(locale, SkeinStr.session_action_delete), systemImage: "trash")
            }
            .tint(palette.badgeDeletion)

            Button {
                setSessionMuted(session, muted: !session.muted)
            } label: {
                Label(
                    session.muted ? skeinTr(locale, SkeinStr.session_action_unmute) : skeinTr(locale, SkeinStr.session_action_mute),
                    systemImage: session.muted ? "bell" : "bell.slash"
                )
            }
            .tint(palette.badgeWarning)

            Button {
                archiveSession(session)
            } label: {
                Label(skeinTr(locale, SkeinStr.thread_action_archive), systemImage: "archivebox")
            }
            .tint(palette.statusInfo)
        }
        .contextMenu {
            Button {
                setSessionPinned(session, pinned: !session.pinned)
            } label: {
                Label(
                    session.pinned ? skeinTr(locale, SkeinStr.thread_action_unpin) : skeinTr(locale, SkeinStr.thread_action_pin),
                    systemImage: session.pinned ? "pin.slash" : "pin"
                )
            }
            Button {
                setSessionUnread(session, unread: !session.unread)
            } label: {
                Label(
                    session.unread ? skeinTr(locale, SkeinStr.session_action_mark_read) : skeinTr(locale, SkeinStr.session_action_mark_unread),
                    systemImage: session.unread ? "envelope.open" : "envelope.badge"
                )
            }
            Button {
                setSessionMuted(session, muted: !session.muted)
            } label: {
                Label(
                    session.muted ? skeinTr(locale, SkeinStr.session_action_unmute) : skeinTr(locale, SkeinStr.session_action_mute),
                    systemImage: session.muted ? "bell" : "bell.slash"
                )
            }
            Button {
                sleepSession(session)
            } label: {
                Label(skeinTr(locale, SkeinStr.session_action_sleep), systemImage: "moon")
            }
            Button {
                archiveSession(session)
            } label: {
                Label(skeinTr(locale, SkeinStr.thread_action_archive), systemImage: "archivebox")
            }
            Button {
                renameText = session.title
                renamingSession = session
            } label: {
                Label(skeinTr(locale, SkeinStr.thread_action_rename), systemImage: "pencil")
            }
            Divider()
            Button(role: .destructive) {
                deletingSession = session
            } label: {
                Label(skeinTr(locale, SkeinStr.session_action_delete), systemImage: "trash")
            }
        }
    }

    @ViewBuilder
    private func trailingBadge(hasError: Bool, needsInput: Bool, pendingCount: Int, isSleeping: Bool) -> some View {
        if hasError {
            Image(systemName: "exclamationmark.triangle.fill")
                .font(.system(size: 14, weight: .semibold))
                .foregroundStyle(palette.badgeDeletion)
                .accessibilityLabel(skeinTr(locale, SkeinStr.sidebar_badge_error))
        } else if needsInput {
            Text(pendingCount > 0 ? "\(pendingCount)" : "!")
                .font(.skeinMono(size: 11, weight: .bold))
                .foregroundStyle(palette.accentText)
                .padding(.horizontal, 6)
                .frame(minWidth: 20, minHeight: 20)
                .background(Capsule().fill(palette.badgeWarning))
                .accessibilityLabel(skeinTr(locale, SkeinStr.sidebar_badge_approval))
        } else if isSleeping {
            Image(systemName: "moon.zzz")
                .font(.system(size: 12.5))
                .foregroundStyle(palette.textMuted)
                .accessibilityLabel(skeinTr(locale, SkeinStr.sidebar_badge_sleeping))
        }
    }

    private func draftSnippet(_ draft: ComposerDraft) -> String {
        let trimmed = draft.text.trimmingCharacters(in: .whitespacesAndNewlines)
        if !trimmed.isEmpty { return trimmed }
        if draft.attachments.count == 1 { return skeinTr(locale, SkeinStr.sidebar_draft_attachment) }
        return skeinTr(locale, SkeinStr.sidebar_draft_attachments_count, draft.attachments.count)
    }

    // MARK: - Welcome & Empty States

    private var welcomeStateView: some View {
        let hasHosts = !store.snapshot.hosts.isEmpty
        return ScrollView {
            VStack(spacing: SkeinWidgetTokens.space4) {
                Spacer(minLength: 36)
                SkeinMascotView(pose: .welcome, size: 148)
                Text(hasHosts ? skeinTr(locale, SkeinStr.project_empty_landing_title) : skeinTr(locale, SkeinStr.hosts_empty_title))
                    .font(.skein(size: 20, weight: .semibold))
                    .foregroundStyle(palette.text)
                    .multilineTextAlignment(.center)
                Text(hasHosts ? skeinTr(locale, SkeinStr.project_empty_landing_body) : skeinTr(locale, SkeinStr.hosts_empty_body))
                    .font(.skein(size: 14, weight: .regular))
                    .foregroundStyle(palette.textMuted)
                    .multilineTextAlignment(.center)
                    .frame(maxWidth: 320)

                Button {
                    if hasHosts {
                        projectOpenHostId = effectiveHostFilter
                        showProjectOpenSheet = true
                    } else {
                        store.openQrPairing()
                    }
                } label: {
                    HStack(spacing: SkeinWidgetTokens.space2) {
                        Image(systemName: hasHosts ? "folder.badge.plus" : "qrcode.viewfinder")
                            .font(.system(size: 15, weight: .semibold))
                        Text(hasHosts ? skeinTr(locale, SkeinStr.sidebar_open_project) : skeinTr(locale, SkeinStr.hosts_pair_action))
                            .font(.skein(size: 15, weight: .semibold))
                    }
                    .foregroundStyle(palette.primaryButtonColors.foreground)
                    .padding(.horizontal, SkeinWidgetTokens.space5)
                    .frame(minWidth: 44, minHeight: 48)
                    .background(Capsule().fill(palette.primaryButtonColors.background))
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .padding(.top, SkeinWidgetTokens.space2)

                Spacer(minLength: 88)
            }
            .padding(.horizontal, SkeinWidgetTokens.space5)
            .frame(maxWidth: .infinity)
        }
    }

    private var emptyListStateView: some View {
        VStack(spacing: SkeinWidgetTokens.space3) {
            SkeinMascotView(pose: .empty, size: 108)
            Text(
                store.searchQuery.trimmingCharacters(in: .whitespaces).isEmpty
                    ? skeinTr(locale, SkeinStr.sessions_empty)
                    : skeinTr(locale, SkeinStr.sidebar_search_empty, store.searchQuery)
            )
            .font(.skein(size: 14, weight: .medium))
            .foregroundStyle(palette.textMuted)
            .multilineTextAlignment(.center)
        }
        .padding(.vertical, SkeinWidgetTokens.space5)
        .frame(maxWidth: .infinity)
    }

    // MARK: - Actions

    private func setSessionPinned(_ session: Session, pinned: Bool) {
        Task {
            do {
                try await store.client.setSessionState(hostId: session.hostId, sessionId: session.id, pinned: pinned)
            } catch {
                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }

    private func setSessionUnread(_ session: Session, unread: Bool) {
        Task {
            do {
                try await store.client.setSessionState(hostId: session.hostId, sessionId: session.id, unread: unread)
            } catch {
                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }

    private func setSessionMuted(_ session: Session, muted: Bool) {
        Task {
            do {
                try await store.client.setSessionState(hostId: session.hostId, sessionId: session.id, muted: muted)
            } catch {
                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }

    private func archiveSession(_ session: Session) {
        Task {
            do {
                try await store.client.archiveSession(hostId: session.hostId, sessionId: session.id, archived: true)
            } catch {
                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }

    private func sleepSession(_ session: Session) {
        Task {
            do {
                try await store.client.sleepSession(hostId: session.hostId, sessionId: session.id)
            } catch {
                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }

    private func reorderProject(_ project: Project, hostId: String, toIndex: Int) {
        var list = reorderableProjectsForHost[hostId] ?? []
        guard let currentIndex = list.firstIndex(where: { $0.id == project.id }),
              toIndex >= 0, toIndex < list.count, toIndex != currentIndex else {
            return
        }
        let item = list.remove(at: currentIndex)
        list.insert(item, at: toIndex)
        let ids = list.map(\.id)
        Task {
            do {
                try await store.client.reorderProjects(hostId: hostId, projectIds: ids)
            } catch {
                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }

    private func primaryWorktreeId(for projectId: String) -> String? {
        guard !projectId.isEmpty, let list = store.snapshot.worktrees[projectId], !list.isEmpty else { return nil }
        return (list.first(where: { $0.isMain && !$0.id.isEmpty }) ?? list.first(where: { !$0.id.isEmpty }))?.id
    }

    private func createThreadInProject(_ project: Project) {
        let projectId = project.id.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !projectId.isEmpty else { return }
        let resolvedWorktreeId = primaryWorktreeId(for: projectId)
        store.openNewDraftThread(
            projectId: projectId,
            worktreeId: resolvedWorktreeId,
            draftKey: "project:\(projectId)"
        )
    }
}
