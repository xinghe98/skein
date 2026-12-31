import SwiftUI

// MARK: - Open Project & Remote Host Directory Browser Sheet

struct ProjectOpenSheet: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    let initialHostId: String
    let onDismiss: () -> Void
    let onOpenPairing: () -> Void

    @State private var selectedHostId: String = ""
    @State private var rootPath: String = ""
    @State private var displayName: String = ""
    @State private var showEmptyPathError: Bool = false
    @State private var isOpening: Bool = false

    // Remote Directory Browser state
    @State private var isBrowsing: Bool = false
    @State private var browserResult: BrowseProjectDirsResult?
    @State private var browserPath: String = ""
    @State private var browserQuery: String = ""
    @State private var browserIncludeHidden: Bool = false
    @State private var browserLoading: Bool = false
    @State private var browserError: String?
    @State private var browseTask: Task<Void, Never>?

    private var sortedHosts: [HostState] {
        var seen: Set<String> = []
        return store.snapshot.hosts
            .filter { seen.insert($0.host.id).inserted }
            .sorted { a, b in
                let aLive = a.isLive || a.host.connected
                let bLive = b.isLive || b.host.connected
                if aLive != bLive { return aLive }
                return a.host.name.lowercased() < b.host.name.lowercased()
            }
    }

    private var canSubmit: Bool {
        guard let hs = sortedHosts.first(where: { $0.host.id == selectedHostId }) else { return false }
        return hs.isLive || hs.host.connected
    }

    private func hostName(for hostId: String) -> String {
        store.snapshot.hosts.first(where: { $0.host.id == hostId })?.host.name ?? hostId
    }

    var body: some View {
        NavigationStack {
            Group {
                if isBrowsing {
                    directoryBrowserView
                } else {
                    openProjectFormView
                }
            }
            .background(palette.background)
            .navigationTitle(
                isBrowsing
                    ? skeinTr(locale, SkeinStr.project_browse_title)
                    : skeinTr(locale, SkeinStr.project_modal_title)
            )
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                if isBrowsing {
                    ToolbarItem(placement: .topBarLeading) {
                        Button {
                            browseTask?.cancel()
                            isBrowsing = false
                        } label: {
                            HStack(spacing: 4) {
                                Image(systemName: "chevron.left")
                                    .font(.system(size: 14, weight: .semibold))
                                Text(skeinTr(locale, SkeinStr.nav_back))
                                    .font(.skein(size: 14, weight: .medium))
                            }
                            .foregroundStyle(palette.activeControlTint)
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Button {
                        browseTask?.cancel()
                        onDismiss()
                    } label: {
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
        .onAppear {
            resolveInitialHost()
        }
        .onDisappear {
            browseTask?.cancel()
        }
    }

    private func resolveInitialHost() {
        let hosts = sortedHosts
        if !initialHostId.isEmpty,
           hosts.contains(where: { $0.host.id == initialHostId && ($0.isLive || $0.host.connected) }) {
            selectedHostId = initialHostId
            return
        }
        if !store.selectedHostFilter.isEmpty,
           hosts.contains(where: { $0.host.id == store.selectedHostFilter && ($0.isLive || $0.host.connected) }) {
            selectedHostId = store.selectedHostFilter
            return
        }
        selectedHostId = hosts.first(where: { $0.isLive || $0.host.connected })?.host.id ?? hosts.first?.host.id ?? ""
    }

    // MARK: - Form View

    private var openProjectFormView: some View {
        let hosts = sortedHosts
        return List {
            Section {
                Text(skeinTr(locale, SkeinStr.project_modal_subtitle))
                    .font(.skein(size: 13, weight: .regular))
                    .foregroundStyle(palette.textMuted)
                    .listRowBackground(Color.clear)
                    .listRowInsets(EdgeInsets(top: 4, leading: 4, bottom: 4, trailing: 4))
            }

            // Target Host Picker
            Section {
                if hosts.isEmpty {
                    HStack {
                        Text(skeinTr(locale, SkeinStr.hosts_empty_title))
                            .font(.skein(size: 13.5, weight: .regular))
                            .foregroundStyle(palette.textMuted)
                        Spacer()
                        Button {
                            onDismiss()
                            onOpenPairing()
                        } label: {
                            Text(skeinTr(locale, SkeinStr.hosts_pair_action))
                                .font(.skein(size: 13, weight: .semibold))
                                .foregroundStyle(palette.primaryButtonColors.foreground)
                                .padding(.horizontal, 12)
                                .frame(minHeight: 34)
                                .background(Capsule().fill(palette.primaryButtonColors.background))
                                .frame(minWidth: 44, minHeight: 44)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                    .listRowBackground(palette.surface)
                } else {
                    ForEach(hosts) { hs in
                        let isLive = hs.isLive || hs.host.connected
                        let isSelected = isLive && hs.host.id == selectedHostId
                        Button {
                            guard isLive else { return }
                            selectedHostId = hs.host.id
                        } label: {
                            HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                                Image(systemName: "server.rack")
                                    .font(.system(size: 15, weight: .medium))
                                    .foregroundStyle(isSelected ? palette.activeControlTint : palette.textMuted)
                                    .frame(width: 28, height: 28)
                                    .background(
                                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                                            .fill(palette.surfaceInset)
                                    )
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(hs.host.name.isEmpty ? hs.host.id : hs.host.name)
                                        .font(.skein(size: 14, weight: isSelected ? .semibold : .medium))
                                        .foregroundStyle(palette.text)
                                    if !hs.host.address.isEmpty {
                                        Text(hs.host.address)
                                            .font(.skeinMono(size: 11.5, weight: .regular))
                                            .foregroundStyle(palette.textMuted)
                                            .lineLimit(1)
                                    }
                                }
                                Spacer(minLength: 4)
                                Text(localizedConnectionPhase(locale: locale, phase: hs.phase))
                                    .font(.skein(size: 11, weight: .medium))
                                    .foregroundStyle(isLive ? palette.badgeSuccess : palette.textMuted)
                                if isSelected {
                                    Image(systemName: "checkmark")
                                        .font(.system(size: 13, weight: .semibold))
                                        .foregroundStyle(palette.activeControlTint)
                                }
                            }
                            .frame(minHeight: 44)
                            .opacity(isLive ? 1.0 : 0.45)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .disabled(!isLive)
                        .listRowBackground(palette.surface)
                        .listRowSeparatorTint(palette.borderSubtle)
                    }
                }
            } header: {
                Text(skeinTr(locale, SkeinStr.project_target_host_label))
                    .font(.skein(size: 12, weight: .semibold))
                    .foregroundStyle(palette.textMuted)
                    .textCase(nil)
            }

            // Root Path Input + Remote Browser Trigger
            Section {
                HStack(spacing: SkeinWidgetTokens.space2) {
                    TextField(skeinTr(locale, SkeinStr.project_path_placeholder), text: $rootPath)
                        .font(.skeinMono(size: 13.5, weight: .regular))
                        .foregroundStyle(palette.text)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled(true)
                        .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
                        .frame(minHeight: 44)
                        .background(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                                .fill(palette.sliderTrackBg)
                                .overlay(
                                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                                        .strokeBorder(
                                            showEmptyPathError ? palette.badgeDeletion : palette.borderControl,
                                            lineWidth: SkeinWidgetTokens.borderResting
                                        )
                                )
                        )
                        .onChange(of: rootPath) { next in
                            if showEmptyPathError && !next.trimmingCharacters(in: .whitespaces).isEmpty {
                                showEmptyPathError = false
                            }
                        }

                    Button {
                        openDirectoryBrowser()
                    } label: {
                        HStack(spacing: 5) {
                            Image(systemName: "folder")
                                .font(.system(size: 13, weight: .medium))
                            Text(skeinTr(locale, SkeinStr.project_browse_btn))
                                .font(.skein(size: 12.5, weight: .semibold))
                        }
                        .foregroundStyle(palette.text)
                        .padding(.horizontal, 10)
                        .frame(minWidth: 44, minHeight: 44)
                        .background(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                                .fill(palette.surfaceHover)
                                .overlay(
                                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                                        .strokeBorder(palette.borderControl, lineWidth: SkeinWidgetTokens.borderResting)
                                )
                        )
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .disabled(!canSubmit)
                }
                .listRowBackground(palette.surface)

                if showEmptyPathError {
                    Text(skeinTr(locale, SkeinStr.project_err_empty_path))
                        .font(.skein(size: 12, weight: .medium))
                        .foregroundStyle(palette.badgeDeletion)
                        .listRowBackground(palette.surface)
                }
            } header: {
                Text(skeinTr(locale, SkeinStr.project_path_label))
                    .font(.skein(size: 12, weight: .semibold))
                    .foregroundStyle(palette.textMuted)
                    .textCase(nil)
            }

            // Optional Display Name
            Section {
                TextField(skeinTr(locale, SkeinStr.project_name_placeholder), text: $displayName)
                    .font(.skein(size: 14, weight: .regular))
                    .foregroundStyle(palette.text)
                    .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
                    .frame(minHeight: 44)
                    .background(
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                            .fill(palette.sliderTrackBg)
                            .overlay(
                                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                                    .strokeBorder(palette.borderControl, lineWidth: SkeinWidgetTokens.borderResting)
                            )
                    )
                    .listRowBackground(palette.surface)
            } header: {
                Text(skeinTr(locale, SkeinStr.project_name_label))
                    .font(.skein(size: 12, weight: .semibold))
                    .foregroundStyle(palette.textMuted)
                    .textCase(nil)
            }

            // Existing Projects Quick List
            if !store.snapshot.projects.isEmpty {
                Section {
                    ForEach(store.snapshot.projects.prefix(8)) { proj in
                        let hostOnline = isHostOnline(proj.hostId)
                        Button {
                            guard hostOnline else { return }
                            handleRecentProjectTap(proj)
                        } label: {
                            HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                                ProjectAvatarView(project: proj, fallbackName: proj.name, size: 26)
                                VStack(alignment: .leading, spacing: 2) {
                                    HStack(spacing: 6) {
                                        Text(proj.name.isEmpty ? proj.id : proj.name)
                                            .font(.skein(size: 13.5, weight: .medium))
                                            .foregroundStyle(palette.text)
                                            .lineLimit(1)
                                        if !proj.isGit {
                                            Text(skeinTr(locale, SkeinStr.workspace_kind_folder_badge))
                                                .font(.skein(size: 10, weight: .semibold))
                                                .foregroundStyle(palette.textMuted)
                                                .padding(.horizontal, 5)
                                                .padding(.vertical, 1.5)
                                                .background(Capsule().fill(palette.surfaceInset))
                                        }
                                    }
                                    Text("\(hostName(for: proj.hostId)) · \(proj.rootPath)")
                                        .font(.skeinMono(size: 11, weight: .regular))
                                        .foregroundStyle(palette.textMuted)
                                        .lineLimit(1)
                                        .truncationMode(.middle)
                                }
                                Spacer(minLength: 4)
                            }
                            .frame(minHeight: 44)
                            .opacity(hostOnline ? 1.0 : 0.45)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .disabled(!hostOnline)
                        .listRowBackground(palette.surface)
                        .listRowSeparatorTint(palette.borderSubtle)
                    }
                } header: {
                    Text(skeinTr(locale, SkeinStr.project_recent_section))
                        .font(.skein(size: 12, weight: .semibold))
                        .foregroundStyle(palette.textMuted)
                        .textCase(nil)
                }
            }
        }
        .listStyle(.insetGrouped)
        .scrollContentBackground(.hidden)
        .background(palette.background)
        .safeAreaInset(edge: .bottom) {
            HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                Button(action: onDismiss) {
                    Text(skeinTr(locale, SkeinStr.common_cancel))
                        .font(.skein(size: 14.5, weight: .medium))
                        .foregroundStyle(palette.secondaryButtonColors.foreground)
                        .frame(maxWidth: .infinity, minHeight: 46)
                        .background(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                                .fill(palette.secondaryButtonColors.background)
                                .overlay(
                                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                                        .strokeBorder(palette.borderSubtle, lineWidth: SkeinWidgetTokens.borderResting)
                                )
                        )
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)

                Button {
                    submitOpenProject()
                } label: {
                    HStack(spacing: 6) {
                        if isOpening {
                            ProgressView()
                                .progressViewStyle(.circular)
                                .scaleEffect(0.8)
                                .tint(palette.primaryButtonColors.foreground)
                        }
                        Text(isOpening ? skeinTr(locale, SkeinStr.project_opening_btn) : skeinTr(locale, SkeinStr.project_open_btn))
                            .font(.skein(size: 14.5, weight: .semibold))
                    }
                    .foregroundStyle(palette.primaryButtonColors.foreground)
                    .frame(maxWidth: .infinity, minHeight: 46)
                    .background(
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                            .fill(palette.primaryButtonColors.background.opacity(canSubmit && !isOpening ? 1.0 : 0.45))
                    )
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(!canSubmit || isOpening)
            }
            .padding(.horizontal, SkeinWidgetTokens.space4)
            .padding(.vertical, SkeinWidgetTokens.space3)
            .background(palette.background)
        }
    }

    // MARK: - Remote Directory Browser View

    private var directoryBrowserView: some View {
        VStack(spacing: 0) {
            VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                // Quick Root Chips (Home + host-provided roots)
                if let result = browserResult, (!result.homePath.isEmpty || !result.roots.isEmpty) {
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: SkeinWidgetTokens.spaceTight) {
                            if !result.homePath.isEmpty {
                                quickRootChip(
                                    label: skeinTr(locale, SkeinStr.project_browse_root_home),
                                    path: result.homePath,
                                    isActive: browserPath == result.homePath
                                )
                            }
                            ForEach(result.roots) { root in
                                quickRootChip(
                                    label: root.label.isEmpty ? root.path : root.label,
                                    path: root.path,
                                    isActive: browserPath == root.path
                                )
                            }
                        }
                    }
                }

                // Current Path Bar + Parent dir ".."
                HStack(spacing: SkeinWidgetTokens.space2) {
                    Button {
                        if let parent = browserResult?.parentPath, !parent.isEmpty {
                            fetchDirectory(path: parent, query: "")
                            browserQuery = ""
                        }
                    } label: {
                        Image(systemName: "arrow.up")
                            .font(.system(size: 13, weight: .semibold))
                            .foregroundStyle((browserResult?.parentPath.isEmpty == false) ? palette.text : palette.textMuted.opacity(0.45))
                            .frame(width: 34, height: 34)
                            .background(
                                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD, style: .continuous)
                                    .fill(palette.surfaceHover)
                            )
                            .frame(width: 44, height: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .disabled(browserResult?.parentPath.isEmpty != false)
                    .accessibilityLabel(skeinTr(locale, SkeinStr.project_browse_parent_dir))

                    ScrollView(.horizontal, showsIndicators: false) {
                        Text(browserPath.isEmpty ? "/" : browserPath)
                            .font(.skeinMono(size: 12, weight: .medium))
                            .foregroundStyle(palette.text)
                            .lineLimit(1)
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)

                    Button {
                        browserIncludeHidden.toggle()
                        fetchDirectory(path: browserPath, query: browserQuery)
                    } label: {
                        Image(systemName: browserIncludeHidden ? "eye.fill" : "eye.slash")
                            .font(.system(size: 14, weight: .medium))
                            .foregroundStyle(browserIncludeHidden ? palette.activeControlTint : palette.textMuted)
                            .frame(width: 34, height: 34)
                            .background(
                                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD, style: .continuous)
                                    .fill(browserIncludeHidden ? palette.activeControlTint.opacity(0.14) : palette.surfaceHover)
                            )
                            .frame(width: 44, height: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(skeinTr(locale, SkeinStr.project_browse_show_hidden))
                }
                .padding(.horizontal, SkeinWidgetTokens.space1)
                .background(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                        .fill(palette.surfaceInset)
                )

                // Search filter
                HStack(spacing: SkeinWidgetTokens.space2) {
                    Image(systemName: "magnifyingglass")
                        .font(.system(size: 14))
                        .foregroundStyle(palette.textMuted)
                    TextField(skeinTr(locale, SkeinStr.project_browse_search_placeholder), text: $browserQuery)
                        .font(.skein(size: 14, weight: .regular))
                        .foregroundStyle(palette.text)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled(true)
                        .onChange(of: browserQuery) { next in
                            scheduleDebouncedBrowse(query: next)
                        }
                    if !browserQuery.isEmpty {
                        Button {
                            browserQuery = ""
                            fetchDirectory(path: browserPath, query: "")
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
                .padding(.trailing, browserQuery.isEmpty ? SkeinWidgetTokens.space3 : SkeinWidgetTokens.space1)
                .frame(minHeight: 44)
                .background(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                        .fill(palette.sliderTrackBg)
                        .overlay(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                                .strokeBorder(palette.borderControl, lineWidth: SkeinWidgetTokens.borderResting)
                        )
                )
            }
            .padding(.horizontal, SkeinWidgetTokens.space4)
            .padding(.vertical, SkeinWidgetTokens.space2)

            Divider().background(palette.borderSubtle)

            // Browser Content
            if browserLoading && browserResult == nil {
                Spacer()
                VStack(spacing: SkeinWidgetTokens.space3) {
                    ProgressView().tint(palette.activeControlTint)
                    Text(skeinTr(locale, SkeinStr.project_browse_loading))
                        .font(.skein(size: 13.5, weight: .medium))
                        .foregroundStyle(palette.textMuted)
                }
                Spacer()
            } else if let err = browserError {
                Spacer()
                VStack(spacing: SkeinWidgetTokens.space3) {
                    Image(systemName: "exclamationmark.triangle")
                        .font(.system(size: 28, weight: .light))
                        .foregroundStyle(palette.badgeDeletion)
                    Text(skeinTr(locale, SkeinStr.project_browse_error_with_reason, err))
                        .font(.skein(size: 13.5, weight: .regular))
                        .foregroundStyle(palette.textMuted)
                        .multilineTextAlignment(.center)
                    Button {
                        fetchDirectory(path: browserPath, query: browserQuery)
                    } label: {
                        Text(skeinTr(locale, SkeinStr.project_browse_retry))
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
            } else if let result = browserResult {
                List {
                    if !result.parentPath.isEmpty {
                        Button {
                            browserQuery = ""
                            fetchDirectory(path: result.parentPath, query: "")
                        } label: {
                            HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                                Image(systemName: "arrow.turn.left.up")
                                    .font(.system(size: 14, weight: .medium))
                                    .foregroundStyle(palette.textMuted)
                                    .frame(width: 24)
                                Text("..  (\(skeinTr(locale, SkeinStr.project_browse_parent_dir)))")
                                    .font(.skeinMono(size: 13, weight: .medium))
                                    .foregroundStyle(palette.textMuted)
                                Spacer()
                            }
                            .frame(minHeight: 44)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .listRowBackground(palette.surface)
                        .listRowSeparatorTint(palette.borderSubtle)
                    }

                    if result.entries.isEmpty {
                        Text(
                            browserQuery.trimmingCharacters(in: .whitespaces).isEmpty
                                ? skeinTr(locale, SkeinStr.project_browse_empty)
                                : skeinTr(locale, SkeinStr.project_browse_empty_filtered)
                        )
                        .font(.skein(size: 13.5, weight: .regular))
                        .foregroundStyle(palette.textMuted)
                        .frame(maxWidth: .infinity, minHeight: 60, alignment: .center)
                        .listRowBackground(Color.clear)
                    } else {
                        ForEach(result.entries) { entry in
                            Button {
                                browserQuery = ""
                                fetchDirectory(path: entry.path, query: "")
                            } label: {
                                HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                                    Image(systemName: entry.isGit ? "folder.fill" : "folder")
                                        .font(.system(size: 16, weight: .medium))
                                        .foregroundStyle(entry.isGit ? palette.activeControlTint : palette.textMuted)
                                        .frame(width: 24)
                                    Text(entry.name)
                                        .font(.skein(size: 14, weight: .medium))
                                        .foregroundStyle(palette.text)
                                        .opacity(entry.isHidden ? 0.72 : 1.0)
                                        .lineLimit(1)
                                    Spacer(minLength: 4)
                                    if entry.isGit {
                                        Text(skeinTr(locale, SkeinStr.project_browse_git_badge))
                                            .font(.skeinMono(size: 10.5, weight: .semibold))
                                            .foregroundStyle(palette.activeControlTint)
                                            .padding(.horizontal, 6)
                                            .padding(.vertical, 2)
                                            .background(Capsule().fill(palette.activeControlTint.opacity(0.14)))
                                    }
                                    Image(systemName: "chevron.right")
                                        .font(.system(size: 11.5, weight: .semibold))
                                        .foregroundStyle(palette.textMuted.opacity(0.65))
                                }
                                .frame(minHeight: 44)
                                .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            .listRowBackground(palette.surface)
                            .listRowSeparatorTint(palette.borderSubtle)
                        }
                    }

                    if result.truncated {
                        Text(skeinTr(locale, SkeinStr.project_browse_truncated, result.entries.count))
                            .font(.skein(size: 12, weight: .regular))
                            .foregroundStyle(palette.badgeWarning)
                            .listRowBackground(palette.surfaceInset)
                    }
                }
                .listStyle(.insetGrouped)
                .scrollContentBackground(.hidden)
                .background(palette.background)
            }
        }
        .safeAreaInset(edge: .bottom) {
            Button {
                let chosen = browserPath.isEmpty ? (browserResult?.path ?? "") : browserPath
                if !chosen.isEmpty {
                    rootPath = chosen
                    showEmptyPathError = false
                    browseTask?.cancel()
                    isBrowsing = false
                }
            } label: {
                HStack(spacing: SkeinWidgetTokens.space2) {
                    Image(systemName: "checkmark.circle.fill")
                        .font(.system(size: 16, weight: .semibold))
                    Text(skeinTr(locale, SkeinStr.project_browse_select_current))
                        .font(.skein(size: 14.5, weight: .semibold))
                        .lineLimit(1)
                }
                .foregroundStyle(palette.primaryButtonColors.foreground)
                .frame(maxWidth: .infinity, minHeight: 48)
                .background(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                        .fill(palette.primaryButtonColors.background.opacity(!browserPath.isEmpty ? 1.0 : 0.45))
                )
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(browserPath.isEmpty)
            .padding(.horizontal, SkeinWidgetTokens.space4)
            .padding(.vertical, SkeinWidgetTokens.space3)
            .background(palette.background)
        }
    }

    private func quickRootChip(label: String, path: String, isActive: Bool) -> some View {
        Button {
            browserQuery = ""
            fetchDirectory(path: path, query: "")
        } label: {
            Text(label)
                .font(.skein(size: 12, weight: isActive ? .semibold : .medium))
                .foregroundStyle(isActive ? palette.accentText : palette.text)
                .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
                .frame(minHeight: 32)
                .background(
                    Capsule()
                        .fill(isActive ? palette.activeControlTint : palette.surface)
                        .overlay(
                            Capsule()
                                .strokeBorder(isActive ? Color.clear : palette.borderSubtle, lineWidth: 0.75)
                        )
                )
                .frame(minWidth: 44, minHeight: 44)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    // MARK: - Actions

    private func isHostOnline(_ hostId: String) -> Bool {
        let hosts = store.snapshot.hosts
        if hosts.isEmpty { return true }
        let trimmed = hostId.trimmingCharacters(in: .whitespacesAndNewlines)
        if let hs = hosts.first(where: { $0.host.id == trimmed }) {
            return hs.isLive || hs.host.connected
        }
        if trimmed.isEmpty, hosts.count == 1, let only = hosts.first {
            return only.isLive || only.host.connected
        }
        return false
    }

    private func primaryWorktreeId(for projectId: String) -> String? {
        guard !projectId.isEmpty, let list = store.snapshot.worktrees[projectId], !list.isEmpty else { return nil }
        return (list.first(where: { $0.isMain && !$0.id.isEmpty }) ?? list.first(where: { !$0.id.isEmpty }))?.id
    }

    private func handleRecentProjectTap(_ proj: Project) {
        let projectId = proj.id.trimmingCharacters(in: .whitespacesAndNewlines)
        if !projectId.isEmpty {
            let resolvedWorktreeId = primaryWorktreeId(for: projectId)
            browseTask?.cancel()
            onDismiss()
            store.openNewDraftThread(
                projectId: projectId,
                worktreeId: resolvedWorktreeId,
                draftKey: "project:\(projectId)"
            )
            return
        }
        rootPath = proj.rootPath
        if !proj.hostId.isEmpty { selectedHostId = proj.hostId }
        showEmptyPathError = false
        if canSubmit && !isOpening {
            submitOpenProject()
        }
    }

    private func openDirectoryBrowser() {
        guard !selectedHostId.isEmpty else {
            browserError = skeinTr(locale, SkeinStr.project_browse_no_host)
            return
        }
        isBrowsing = true
        let initial = rootPath.trimmingCharacters(in: .whitespacesAndNewlines)
        browserPath = initial
        browserQuery = ""
        fetchDirectory(path: initial, query: "")
    }

    private func scheduleDebouncedBrowse(query: String) {
        browseTask?.cancel()
        let targetPath = browserPath
        browseTask = Task { @MainActor in
            try? await Task.sleep(nanoseconds: 180_000_000)
            guard !Task.isCancelled else { return }
            fetchDirectory(path: targetPath, query: query)
        }
    }

    private func fetchDirectory(path: String, query: String) {
        browseTask?.cancel()
        let hid = selectedHostId
        let includeHidden = browserIncludeHidden
        browserLoading = true
        browserError = nil
        browseTask = Task { @MainActor in
            do {
                let res = try await store.client.browseProjectDirs(
                    hostId: hid,
                    path: path,
                    includeHidden: includeHidden,
                    query: query,
                    limit: 300
                )
                guard !Task.isCancelled else { return }
                browserResult = res
                if !res.path.isEmpty { browserPath = res.path }
                browserLoading = false
            } catch {
                guard !Task.isCancelled else { return }
                browserLoading = false
                let spec = SkeinErrorLocalizer.fromError(error)
                browserError = spec.resolve(localeTag: locale)
            }
        }
    }

    private func submitOpenProject() {
        let trimmed = rootPath.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else {
            showEmptyPathError = true
            return
        }
        guard canSubmit else { return }
        isOpening = true
        let hid = selectedHostId
        let trimmedName = displayName.trimmingCharacters(in: .whitespacesAndNewlines)
        Task { @MainActor in
            defer { isOpening = false }
            do {
                let opened = try await store.client.openProject(hostId: hid, rootPath: trimmed, name: trimmedName)
                store.showToast(title: .plain(opened.name.isEmpty ? opened.rootPath : opened.name), tone: .success)
                onDismiss()
            } catch {
                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }
}
