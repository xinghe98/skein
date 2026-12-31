import SwiftUI

// MARK: - New Session Project Selector Sheet

struct NewSessionProjectSheet: View {
    private enum HostStatus: Int {
        case online = 0
        case syncing = 1
        case offline = 2
    }

    private struct HostGroup: Identifiable {
        var id: String { hostId.isEmpty ? "default" : hostId }
        let hostId: String
        let hostName: String
        let status: HostStatus
        let isLocal: Bool
        let projects: [Project]
    }

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    let activeProjectId: String?
    let onDismiss: () -> Void
    let onOpenNewProject: () -> Void

    @State private var searchQuery: String = ""

    private var groups: [HostGroup] {
        let projects = store.snapshot.projects
        let hosts = store.snapshot.hosts
        guard !projects.isEmpty else { return [] }

        var hostsById: [String: HostState] = [:]
        for hs in hosts {
            let id = hs.host.id.trimmingCharacters(in: .whitespacesAndNewlines)
            if !id.isEmpty && hostsById[id] == nil {
                hostsById[id] = hs
            }
        }

        let needle = searchQuery.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        var grouped: [String: [Project]] = [:]
        var orderedKeys: [String] = []
        var resolvedHost: [String: HostState] = [:]

        for proj in projects {
            let rawHid = proj.hostId.trimmingCharacters(in: .whitespacesAndNewlines)
            let hs = hostsById[rawHid] ?? (rawHid.isEmpty && hosts.count == 1 ? hosts.first : nil)
            let normHid = hs?.host.id.trimmingCharacters(in: .whitespacesAndNewlines) ?? rawHid
            let hName = (hs?.host.name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty == false ? hs?.host.name : nil) ?? normHid

            if !needle.isEmpty {
                let matches = proj.name.lowercased().contains(needle)
                    || proj.rootPath.lowercased().contains(needle)
                    || proj.hostId.lowercased().contains(needle)
                    || hName.lowercased().contains(needle)
                if !matches { continue }
            }

            if grouped[normHid] == nil {
                orderedKeys.append(normHid)
                grouped[normHid] = []
            }
            if let hs { resolvedHost[normHid] = hs }
            grouped[normHid]?.append(proj)
        }

        let out = orderedKeys.compactMap { hid -> HostGroup? in
            guard let list = grouped[hid], !list.isEmpty else { return nil }
            let hs = resolvedHost[hid]
            let hName = (hs?.host.name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty == false ? hs?.host.name : nil) ?? hid
            let status: HostStatus = {
                if hosts.isEmpty { return .online }
                guard let hs else { return .offline }
                if hs.isConnectingOrSyncing { return .syncing }
                if hs.isLive || hs.host.connected { return .online }
                return .offline
            }()
            let isLocal = hid.lowercased() == "host-local"
                || hs?.host.mode.lowercased() == ProtocolConstants.transportLocal
                || hs?.effectiveMode.lowercased() == ProtocolConstants.transportLocal
            return HostGroup(hostId: hid, hostName: hName, status: status, isLocal: isLocal, projects: list)
        }

        return out.sorted { a, b in
            if a.status.rawValue != b.status.rawValue { return a.status.rawValue < b.status.rawValue }
            if a.isLocal != b.isLocal { return a.isLocal }
            return a.hostName.lowercased() < b.hostName.lowercased()
        }
    }

    var body: some View {
        let hostGroups = groups
        NavigationStack {
            VStack(spacing: 0) {
                VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceTight) {
                    Text(skeinTr(locale, SkeinStr.new_thread_picker_subtitle))
                        .font(.skein(size: 13, weight: .regular))
                        .foregroundStyle(palette.textMuted)
                    searchBar
                }
                .padding(.horizontal, SkeinWidgetTokens.space4)
                .padding(.vertical, SkeinWidgetTokens.space2)

                if hostGroups.isEmpty {
                    Spacer()
                    Text(skeinTr(locale, SkeinStr.new_thread_picker_no_matches))
                        .font(.skein(size: 14, weight: .medium))
                        .foregroundStyle(palette.textMuted)
                        .padding(SkeinWidgetTokens.space5)
                    Spacer()
                } else {
                    List {
                        ForEach(hostGroups) { group in
                            let isOnline = group.status == .online
                            Section {
                                ForEach(group.projects) { proj in
                                    projectRow(proj, isOnline: isOnline)
                                        .listRowBackground(palette.surface)
                                        .listRowSeparatorTint(palette.borderSubtle)
                                }
                            } header: {
                                hostHeader(group)
                            }
                        }
                    }
                    .listStyle(.insetGrouped)
                    .scrollContentBackground(.hidden)
                    .background(palette.background)
                }
            }
            .background(palette.background)
            .safeAreaInset(edge: .bottom) {
                Button {
                    onDismiss()
                    onOpenNewProject()
                } label: {
                    HStack(spacing: SkeinWidgetTokens.space3) {
                        Image(systemName: "folder.badge.plus")
                            .font(.system(size: 17, weight: .medium))
                            .foregroundStyle(palette.activeControlTint)
                            .frame(width: 34, height: 34)
                            .background(
                                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                                    .fill(palette.activeControlTint.opacity(0.14))
                            )
                        VStack(alignment: .leading, spacing: 2) {
                            Text(skeinTr(locale, SkeinStr.new_thread_picker_open_project))
                                .font(.skein(size: 14, weight: .semibold))
                                .foregroundStyle(palette.text)
                            Text(skeinTr(locale, SkeinStr.new_thread_picker_open_project_hint))
                                .font(.skein(size: 12, weight: .regular))
                                .foregroundStyle(palette.textMuted)
                                .lineLimit(1)
                        }
                        Spacer(minLength: 4)
                        Image(systemName: "chevron.right")
                            .font(.system(size: 12, weight: .semibold))
                            .foregroundStyle(palette.textMuted)
                    }
                    .padding(.horizontal, SkeinWidgetTokens.space3)
                    .padding(.vertical, SkeinWidgetTokens.spaceSnug)
                    .frame(minHeight: 54)
                    .background(
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard, style: .continuous)
                            .fill(palette.surface)
                            .overlay(
                                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard, style: .continuous)
                                    .strokeBorder(palette.borderSubtle, lineWidth: 0.75)
                            )
                    )
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .padding(.horizontal, SkeinWidgetTokens.space4)
                .padding(.vertical, SkeinWidgetTokens.space2)
                .background(palette.background)
            }
            .navigationTitle(skeinTr(locale, SkeinStr.new_thread_picker_title))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button(action: onDismiss) {
                        Image(systemName: "xmark")
                            .font(.system(size: 13, weight: .semibold))
                            .foregroundStyle(palette.textMuted)
                            .frame(width: 30, height: 30)
                            .background(Circle().fill(palette.surfaceHover))
                            .frame(width: 44, height: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(skeinTr(locale, SkeinStr.common_close))
                }
            }
        }
        .presentationDetents([.large])
    }

    private var searchBar: some View {
        HStack(spacing: SkeinWidgetTokens.space2) {
            Image(systemName: "magnifyingglass")
                .font(.system(size: 14, weight: .medium))
                .foregroundStyle(palette.textMuted)
            TextField(skeinTr(locale, SkeinStr.new_thread_picker_search_placeholder), text: $searchQuery)
                .font(.skein(size: 14.5, weight: .regular))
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

    private func hostHeader(_ group: HostGroup) -> some View {
        let dotColor: Color = {
            switch group.status {
            case .online: return palette.badgeSuccess
            case .syncing: return palette.badgeWarning
            case .offline: return palette.textMuted
            }
        }()
        return HStack(spacing: 6) {
            Image(systemName: "server.rack")
                .font(.system(size: 12, weight: .medium))
                .foregroundStyle(palette.textMuted)
            Text(localizedHostDisplayName(locale: locale, isLocal: group.isLocal, name: group.hostName, hostId: group.hostId))
                .font(.skein(size: 12, weight: .semibold))
                .foregroundStyle(palette.textMuted)
                .lineLimit(1)
            Circle().fill(dotColor).frame(width: 7, height: 7)
            if group.status == .syncing {
                Text(skeinTr(locale, SkeinStr.new_thread_picker_host_syncing))
                    .font(.skein(size: 11, weight: .regular))
                    .foregroundStyle(palette.badgeWarning)
            } else if group.status == .offline {
                Text(skeinTr(locale, SkeinStr.new_thread_picker_host_offline))
                    .font(.skein(size: 11, weight: .regular))
                    .foregroundStyle(palette.textMuted)
            }
        }
        .textCase(nil)
    }

    private func projectRow(_ proj: Project, isOnline: Bool) -> some View {
        let selectedProjectId = proj.id.trimmingCharacters(in: .whitespacesAndNewlines)
        let isSelectable = isOnline && !selectedProjectId.isEmpty
        let isCurrent = isSelectable && activeProjectId == selectedProjectId
        return Button {
            guard isSelectable else { return }
            startSession(project: proj)
        } label: {
            HStack(spacing: SkeinWidgetTokens.space3) {
                ProjectAvatarView(project: proj, fallbackName: proj.name, size: 34)
                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 6) {
                        Text(proj.name.isEmpty ? proj.id : proj.name)
                            .font(.skein(size: 14.5, weight: .semibold))
                            .foregroundStyle(palette.text)
                            .lineLimit(1)
                        if !proj.isGit {
                            Text(skeinTr(locale, SkeinStr.workspace_kind_folder_badge))
                                .font(.skein(size: 10, weight: .semibold))
                                .foregroundStyle(palette.textMuted)
                                .padding(.horizontal, 6)
                                .padding(.vertical, 2)
                                .background(Capsule().fill(palette.surfaceInset))
                        }
                    }
                    if !proj.rootPath.isEmpty {
                        Text(proj.rootPath)
                            .font(.skeinMono(size: 11.5, weight: .regular))
                            .foregroundStyle(palette.textMuted)
                            .lineLimit(1)
                            .truncationMode(.middle)
                    }
                }
                Spacer(minLength: 4)
                if isCurrent {
                    Image(systemName: "checkmark.circle.fill")
                        .font(.system(size: 18))
                        .foregroundStyle(palette.activeControlTint)
                }
            }
            .frame(minHeight: 48)
            .opacity(isSelectable ? 1.0 : 0.45)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(!isSelectable)
    }

    private func primaryWorktreeId(for projectId: String) -> String? {
        guard !projectId.isEmpty, let list = store.snapshot.worktrees[projectId], !list.isEmpty else { return nil }
        return (list.first(where: { $0.isMain && !$0.id.isEmpty }) ?? list.first(where: { !$0.id.isEmpty }))?.id
    }

    private func startSession(project: Project) {
        let selectedProjectId = project.id.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !selectedProjectId.isEmpty else { return }
        let resolvedWorktreeId = primaryWorktreeId(for: selectedProjectId)
        onDismiss()
        store.openNewDraftThread(
            projectId: selectedProjectId,
            worktreeId: resolvedWorktreeId,
            draftKey: "project:\(selectedProjectId)"
        )
    }
}
