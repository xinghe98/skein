import SwiftUI

// MARK: - Canonical Efforts & Localization Helpers

private let canonicalRoleEfforts: [String] = [
    "off", "none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra"
]

private func localizedRoleEffortLabel(_ effort: String, locale: String) -> String {
    let norm = effort.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    if norm.isEmpty {
        return skeinTr(locale, SkeinStr.settings_roles_editor_effort_default)
    }
    switch norm {
    case "off": return skeinTr(locale, SkeinStr.effort_off)
    case "none": return skeinTr(locale, SkeinStr.effort_none)
    case "minimal": return skeinTr(locale, SkeinStr.effort_minimal)
    case "low": return skeinTr(locale, SkeinStr.effort_low)
    case "medium": return skeinTr(locale, SkeinStr.effort_medium)
    case "high": return skeinTr(locale, SkeinStr.effort_high)
    case "xhigh": return skeinTr(locale, SkeinStr.effort_xhigh)
    case "max": return skeinTr(locale, SkeinStr.effort_max)
    case "ultra": return skeinTr(locale, SkeinStr.effort_ultra)
    default: return effort.trimmingCharacters(in: .whitespacesAndNewlines)
    }
}

private func findRoleCatalogModel(
    harnesses: [HarnessInfo],
    harnessKind: String,
    modelId: String
) -> ModelInfo? {
    let normHarness = HarnessRegistry.normalizeKind(harnessKind)
    let trimmedModel = modelId.trimmingCharacters(in: .whitespacesAndNewlines)
    guard !normHarness.isEmpty, !trimmedModel.isEmpty else { return nil }
    guard let harness = harnesses.first(where: { HarnessRegistry.normalizeKind($0.kind) == normHarness }) else {
        return nil
    }
    if let exact = harness.models.first(where: { $0.id == trimmedModel }) {
        return exact
    }
    return harness.models.first {
        $0.id.caseInsensitiveCompare(trimmedModel) == .orderedSame ||
            $0.displayName.trimmingCharacters(in: .whitespacesAndNewlines).caseInsensitiveCompare(trimmedModel) == .orderedSame
    }
}

private func effortOptionsForRoleModel(
    harnesses: [HarnessInfo],
    harnessKind: String,
    modelId: String,
    currentEffort: String
) -> [String] {
    let matched = findRoleCatalogModel(harnesses: harnesses, harnessKind: harnessKind, modelId: modelId)
    let rawSupported = (matched?.efforts ?? [])
        .map { $0.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() }
        .filter { !$0.isEmpty }
    var candidateSet: [String] = rawSupported.isEmpty ? canonicalRoleEfforts : rawSupported
    let cur = currentEffort.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    if !cur.isEmpty && !candidateSet.contains(cur) {
        candidateSet.append(cur)
    }
    let setLookup = Set(candidateSet)
    var ordered: [String] = canonicalRoleEfforts.filter { setLookup.contains($0) }
    var seen = Set(ordered)
    for item in candidateSet where !seen.contains(item) {
        seen.insert(item)
        ordered.append(item)
    }
    return ordered
}

// MARK: - Model Role Editor Request

private struct RoleEditorSheetRequest: Identifiable {
    let id = UUID()
    let hostId: String
    let existingRole: ResolvedModelRole?
    let isNewCustom: Bool
}

private struct FallbackDraft: Identifiable, Equatable {
    let id: UUID
    var harness: String
    var model: String
    var effort: String

    init(id: UUID = UUID(), harness: String, model: String, effort: String) {
        self.id = id
        self.harness = harness
        self.model = model
        self.effort = effort
    }
}

// MARK: - SettingsModelRolesSectionView

@MainActor
struct SettingsModelRolesSectionView: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    @State private var selectedHostId: String = ""
    @State private var isLoading = false
    @State private var isSaving = false
    @State private var errorText: String?
    @State private var editorRequest: RoleEditorSheetRequest?

    private var targetHost: HostState? {
        if !selectedHostId.isEmpty, let hs = store.snapshot.hosts.first(where: { $0.host.id == selectedHostId }) {
            return hs
        }
        return store.snapshot.hosts.first(where: \.isLive) ?? store.snapshot.hosts.first
    }

    private var effectiveHostId: String { targetHost?.host.id ?? "" }

    private var isHostInteractive: Bool {
        guard let hs = targetHost else { return false }
        return hs.isLive || hs.host.connected
    }

    private var resolvedRoles: [ResolvedModelRole] {
        guard let hs = targetHost else { return [] }
        return hs.roles
    }

    private var builtinRoles: [ResolvedModelRole] {
        let byName = Dictionary(
            resolvedRoles.filter(\.builtin).map { (ModelRoleRules.canonicalRoleName($0.name), $0) },
            uniquingKeysWith: { first, _ in first }
        )
        return ModelRoleRules.builtinRoleNames.map { slug in
            byName[slug] ?? ResolvedModelRole(
                name: slug,
                builtin: true,
                configured: false,
                accessMode: ModelRoleRules.defaultRoleAccessMode(slug),
                ephemeral: ModelRoleRules.defaultRoleEphemeral(slug)
            )
        }
    }

    private var customRoles: [ResolvedModelRole] {
        resolvedRoles.filter { !$0.builtin }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space4) {
            if let errorText {
                Text(errorText)
                    .font(.skein(size: 13))
                    .foregroundStyle(palette.badgeDeletion)
                    .padding(SkeinWidgetTokens.space3)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(palette.badgeDeletion.opacity(0.12), in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
            }

            if store.snapshot.hosts.count > 1 {
                SettingsSectionCard(title: skeinTr(locale, SkeinStr.settings_roles_host_section)) {
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: SkeinWidgetTokens.space2) {
                            ForEach(store.snapshot.hosts) { hs in
                                let selected = hs.host.id == effectiveHostId
                                Button {
                                    selectedHostId = hs.host.id
                                    Task { await refreshRoles(force: false) }
                                } label: {
                                    Text(hs.host.name.isEmpty ? hs.host.id : hs.host.name)
                                        .font(.skein(size: 12.5, weight: selected ? .semibold : .medium))
                                        .foregroundStyle(selected ? palette.primaryButtonColors.foreground : palette.text)
                                        .padding(.horizontal, SkeinWidgetTokens.space3)
                                        .frame(minHeight: 36)
                                        .background(selected ? palette.primaryButtonColors.background : palette.surfaceInset, in: Capsule())
                                        .frame(minWidth: 44, minHeight: 44)
                                        .contentShape(Rectangle())
                                }
                                .buttonStyle(.plain)
                            }
                        }
                        .padding(SkeinWidgetTokens.space3)
                    }
                }
            }

            if !isHostInteractive {
                SettingsSectionCard {
                    Text(skeinTr(locale, SkeinStr.settings_roles_no_live_host))
                        .font(.skein(size: 14))
                        .foregroundStyle(palette.textMuted)
                        .padding(SkeinWidgetTokens.space3)
                }
            } else {
                HStack {
                    Spacer()
                    Button {
                        Task { await refreshRoles(force: true) }
                    } label: {
                        HStack(spacing: 5) {
                            if isLoading {
                                ProgressView().controlSize(.mini).tint(palette.accent)
                            } else {
                                Image(systemName: "arrow.clockwise").font(.system(size: 12, weight: .semibold))
                            }
                            Text(skeinTr(locale, SkeinStr.settings_roles_refresh))
                                .font(.skein(size: 12.5, weight: .semibold))
                        }
                        .foregroundStyle(palette.accent)
                        .frame(minWidth: 44, minHeight: 44)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .disabled(isLoading)
                }

                SettingsSectionCard(title: skeinTr(locale, SkeinStr.settings_roles_builtin_section)) {
                    ForEach(Array(builtinRoles.enumerated()), id: \.element.name) { idx, role in
                        roleRow(role: role, description: builtinDescription(role.name), showDelete: false)
                        if idx < builtinRoles.count - 1 {
                            Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)
                        }
                    }
                }

                SettingsSectionCard(title: skeinTr(locale, SkeinStr.settings_roles_custom_section)) {
                    if customRoles.isEmpty {
                        Text(skeinTr(locale, SkeinStr.settings_roles_custom_empty))
                            .font(.skein(size: 13.5))
                            .foregroundStyle(palette.textMuted)
                            .padding(SkeinWidgetTokens.space3)
                    } else {
                        ForEach(Array(customRoles.enumerated()), id: \.element.name) { idx, role in
                            roleRow(role: role, description: role.whenHint, showDelete: true)
                            if idx < customRoles.count - 1 {
                                Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)
                            }
                        }
                    }

                    Divider().overlay(palette.borderSubtle)

                    let canAdd = customRoles.count < ProtocolConstants.maxCustomRoles && !isSaving
                    Button {
                        editorRequest = RoleEditorSheetRequest(hostId: effectiveHostId, existingRole: nil, isNewCustom: true)
                    } label: {
                        HStack(spacing: SkeinWidgetTokens.space2) {
                            Image(systemName: "plus.circle.fill")
                                .foregroundStyle(palette.accent)
                            Text(skeinTr(locale, SkeinStr.settings_roles_add_custom))
                                .font(.skein(size: 14.5, weight: .semibold))
                                .foregroundStyle(palette.text)
                            Spacer()
                            Image(systemName: "chevron.right")
                                .font(.system(size: 12, weight: .semibold))
                                .foregroundStyle(palette.textMuted)
                        }
                        .padding(.horizontal, SkeinWidgetTokens.space3)
                        .frame(minHeight: 48)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .disabled(!canAdd)
                    .opacity(canAdd ? 1.0 : 0.45)
                }
            }
        }
        .sheet(item: $editorRequest) { req in
            Group {
                if let hs = store.snapshot.hosts.first(where: { $0.host.id == req.hostId }) {
                    ModelRoleEditorSheet(
                        request: req,
                        hostState: hs,
                        existingRoles: resolvedRoles,
                        onSave: { nextMap in
                            await saveRoles(hostId: req.hostId, nextMap: nextMap)
                        }
                    )
                }
            }
            .presentationDetents([.large])
        }
        .task(id: effectiveHostId) {
            guard isHostInteractive else { return }
            await refreshRoles(force: false)
        }
    }

    private func roleRow(role: ResolvedModelRole, description: String, showDelete: Bool) -> some View {
        let activeTarget = (role.fallbackUsed && !role.effectiveTarget.harness.isEmpty) ? role.effectiveTarget : role.target
        let summaryText: String = {
            guard role.configured, !activeTarget.harness.isEmpty else {
                return skeinTr(locale, SkeinStr.settings_roles_unconfigured)
            }
            var parts = [activeTarget.model.isEmpty ? activeTarget.harness : activeTarget.model, HarnessRegistry.shortLabel(activeTarget.harness)]
            if !activeTarget.effort.isEmpty {
                parts.append(localizedRoleEffortLabel(activeTarget.effort, locale: locale))
            }
            if !role.fallback.isEmpty {
                parts.append(skeinTr(locale, SkeinStr.settings_roles_fallback_count, role.fallback.count))
            }
            return parts.joined(separator: " · ")
        }()

        return HStack(spacing: SkeinWidgetTokens.spaceSnug) {
            Button {
                editorRequest = RoleEditorSheetRequest(hostId: effectiveHostId, existingRole: role, isNewCustom: false)
            } label: {
                HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                    ZStack {
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD)
                            .fill(palette.surfaceInset)
                        if role.configured && !activeTarget.harness.isEmpty {
                            BrandLogoView(brandId: resolveHarnessBrandId(activeTarget.harness), size: 17)
                        } else {
                            Image(systemName: "cpu")
                                .font(.system(size: 14))
                                .foregroundStyle(palette.textMuted)
                        }
                    }
                    .frame(width: 32, height: 32)

                    VStack(alignment: .leading, spacing: 2) {
                        HStack(spacing: 6) {
                            Text(role.name)
                                .font(.skein(size: 14.5, weight: .semibold))
                                .foregroundStyle(palette.text)
                            if role.ephemeral {
                                Text(skeinTr(locale, SkeinStr.settings_roles_ephemeral_tag))
                                    .font(.skein(size: 10, weight: .medium))
                                    .foregroundStyle(palette.textMuted)
                                    .padding(.horizontal, 5)
                                    .padding(.vertical, 1)
                                    .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: 4))
                            }
                            if role.configured && role.fallbackUsed {
                                Text(skeinTr(locale, SkeinStr.settings_roles_fallback_active))
                                    .font(.skein(size: 10, weight: .semibold))
                                    .foregroundStyle(palette.badgeWarning)
                                    .padding(.horizontal, 5)
                                    .padding(.vertical, 1)
                                    .background(palette.badgeWarning.opacity(0.14), in: RoundedRectangle(cornerRadius: 4))
                            }
                        }
                        if !description.isEmpty {
                            Text(description)
                                .font(.skein(size: 12))
                                .foregroundStyle(palette.textMuted)
                                .lineLimit(2)
                        }
                        Text(summaryText)
                            .font(.skeinMono(size: 11.5))
                            .foregroundStyle(role.configured ? palette.text : palette.textMuted)
                            .lineLimit(1)
                    }
                    Spacer()
                    if !showDelete {
                        Image(systemName: "chevron.right")
                            .font(.system(size: 12, weight: .semibold))
                            .foregroundStyle(palette.textMuted)
                    }
                }
                .frame(minHeight: 44)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if showDelete {
                Button(role: .destructive) {
                    var nextMap = ModelRoleRules.toConfigMap(resolvedRoles)
                    nextMap.removeValue(forKey: ModelRoleRules.canonicalRoleName(role.name))
                    Task { await saveRoles(hostId: effectiveHostId, nextMap: nextMap) }
                } label: {
                    Image(systemName: "trash")
                        .font(.system(size: 14))
                        .foregroundStyle(palette.badgeDeletion)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(skeinTr(locale, SkeinStr.settings_roles_editor_delete))
            }
        }
        .padding(.horizontal, SkeinWidgetTokens.space3)
        .padding(.vertical, SkeinWidgetTokens.space2)
    }

    private func builtinDescription(_ name: String) -> String {
        switch ModelRoleRules.canonicalRoleName(name) {
        case ProtocolConstants.roleBuiltinDefault: return skeinTr(locale, SkeinStr.settings_roles_desc_default)
        case ProtocolConstants.roleBuiltinTask: return skeinTr(locale, SkeinStr.settings_roles_desc_task)
        case ProtocolConstants.roleBuiltinReview: return skeinTr(locale, SkeinStr.settings_roles_desc_review)
        case ProtocolConstants.roleBuiltinPlan: return skeinTr(locale, SkeinStr.settings_roles_desc_plan)
        default: return ""
        }
    }

    private func refreshRoles(force: Bool) async {
        guard !effectiveHostId.isEmpty else { return }
        isLoading = true
        errorText = nil
        defer { isLoading = false }
        do {
            _ = try await store.client.listRoles(hostId: effectiveHostId, refresh: force)
            await store.client.refreshSnapshot(forceFull: false)
        } catch {
            errorText = skeinTr(locale, SkeinStr.settings_roles_load_failed, SkeinErrorLocalizer.fromError(error).resolve(localeTag: locale))
        }
    }

    private func saveRoles(hostId: String, nextMap: [String: ModelRoleConfig]) async -> Bool {
        isSaving = true
        errorText = nil
        defer { isSaving = false }
        do {
            _ = try await store.client.setRoles(hostId: hostId, configs: nextMap)
            store.showToast(title: .key(SkeinStr.settings_roles_saved_toast), tone: .success)
            return true
        } catch {
            errorText = skeinTr(locale, SkeinStr.settings_roles_save_failed, SkeinErrorLocalizer.fromError(error).resolve(localeTag: locale))
            return false
        }
    }
}

// MARK: - Model Role Editor Sheet

@MainActor
private struct ModelRoleEditorSheet: View {
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.dismiss) private var dismiss

    let request: RoleEditorSheetRequest
    let hostState: HostState
    let existingRoles: [ResolvedModelRole]
    let onSave: ([String: ModelRoleConfig]) async -> Bool

    @State private var roleName: String
    @State private var primaryHarness: String
    @State private var primaryModel: String
    @State private var primaryEffort: String
    @State private var accessMode: String
    @State private var ephemeral: Bool
    @State private var whenHint: String
    @State private var fallbacks: [FallbackDraft]
    @State private var isSaving = false
    @State private var validationError: String?

    init(
        request: RoleEditorSheetRequest,
        hostState: HostState,
        existingRoles: [ResolvedModelRole],
        onSave: @escaping ([String: ModelRoleConfig]) async -> Bool
    ) {
        self.request = request
        self.hostState = hostState
        self.existingRoles = existingRoles
        self.onSave = onSave

        let harnesses = HarnessRegistry.effectiveStructuredHarnesses(harnesses: hostState.harnesses)
        let defaultHarness = harnesses.first?.kind ?? ProtocolConstants.harnessCodex
        if let role = request.existingRole {
            let normHarness = HarnessRegistry.normalizeKind(role.target.harness)
            _roleName = State(initialValue: role.name)
            _primaryHarness = State(initialValue: normHarness.isEmpty ? defaultHarness : normHarness)
            _primaryModel = State(initialValue: role.target.model)
            _primaryEffort = State(initialValue: role.target.effort.trimmingCharacters(in: .whitespacesAndNewlines).lowercased())
            _accessMode = State(initialValue: role.accessMode)
            _ephemeral = State(initialValue: role.ephemeral)
            _whenHint = State(initialValue: role.whenHint)
            _fallbacks = State(initialValue: role.fallback.map { fb in
                let fbHarness = HarnessRegistry.normalizeKind(fb.harness)
                return FallbackDraft(
                    harness: fbHarness.isEmpty ? defaultHarness : fbHarness,
                    model: fb.model,
                    effort: fb.effort.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
                )
            })
        } else {
            _roleName = State(initialValue: "")
            _primaryHarness = State(initialValue: defaultHarness)
            _primaryModel = State(initialValue: "")
            _primaryEffort = State(initialValue: "")
            _accessMode = State(initialValue: "")
            _ephemeral = State(initialValue: true)
            _whenHint = State(initialValue: "")
            _fallbacks = State(initialValue: [])
        }
    }

    private var structuredHarnesses: [HarnessInfo] {
        HarnessRegistry.effectiveStructuredHarnesses(harnesses: hostState.harnesses)
    }

    private var selectedHarnessModels: [ModelInfo] {
        structuredHarnesses.first(where: { $0.kind == primaryHarness })?.models ?? []
    }

    private var primaryEffortOptions: [String] {
        effortOptionsForRoleModel(
            harnesses: structuredHarnesses,
            harnessKind: primaryHarness,
            modelId: primaryModel,
            currentEffort: primaryEffort
        )
    }

    var body: some View {
        NavigationStack {
            Form {
                if request.isNewCustom {
                    Section(skeinTr(locale, SkeinStr.settings_roles_editor_name_label)) {
                        TextField(skeinTr(locale, SkeinStr.settings_roles_editor_name_hint), text: $roleName)
                            .font(.skeinMono(size: 14))
                            .foregroundStyle(palette.text)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                            .padding(SkeinWidgetTokens.space2)
                            .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                            .overlay(
                                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD)
                                    .strokeBorder(palette.borderControl, lineWidth: SkeinWidgetTokens.borderResting)
                            )
                    }
                    .listRowBackground(palette.surface)
                }

                Section(skeinTr(locale, SkeinStr.settings_roles_editor_primary_section)) {
                    Picker(skeinTr(locale, SkeinStr.settings_roles_editor_harness_label), selection: $primaryHarness) {
                        ForEach(structuredHarnesses, id: \.kind) { h in
                            Text(HarnessRegistry.displayName(h.kind, info: h)).tag(h.kind)
                        }
                    }

                    if !selectedHarnessModels.isEmpty {
                        Picker(skeinTr(locale, SkeinStr.settings_roles_editor_model_label), selection: $primaryModel) {
                            Text(skeinTr(locale, SkeinStr.settings_roles_choose_model_placeholder)).tag("")
                            if !primaryModel.isEmpty && !selectedHarnessModels.contains(where: { $0.id == primaryModel }) {
                                Text(primaryModel).tag(primaryModel)
                            }
                            ForEach(selectedHarnessModels) { m in
                                Text(m.displayName.isEmpty ? m.id : m.displayName).tag(m.id)
                            }
                        }
                    } else {
                        TextField(skeinTr(locale, SkeinStr.settings_roles_editor_model_label), text: $primaryModel)
                            .font(.skeinMono(size: 13.5))
                            .foregroundStyle(palette.text)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                            .padding(SkeinWidgetTokens.space2)
                            .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                            .overlay(
                                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD)
                                    .strokeBorder(palette.borderControl, lineWidth: SkeinWidgetTokens.borderResting)
                            )
                    }

                    Picker(skeinTr(locale, SkeinStr.settings_roles_editor_effort_label), selection: $primaryEffort) {
                        Text(localizedRoleEffortLabel("", locale: locale)).tag("")
                        ForEach(primaryEffortOptions, id: \.self) { e in
                            Text(localizedRoleEffortLabel(e, locale: locale)).tag(e)
                        }
                    }

                    Picker(skeinTr(locale, SkeinStr.settings_roles_editor_access_label), selection: $accessMode) {
                        Text(skeinTr(locale, SkeinStr.settings_roles_editor_access_default)).tag("")
                        Text(skeinTr(locale, SkeinStr.access_plan_mode)).tag(ProtocolConstants.accessPlan)
                        Text(skeinTr(locale, SkeinStr.access_mode_ask)).tag(ProtocolConstants.accessAsk)
                        Text(skeinTr(locale, SkeinStr.access_mode_auto_edit)).tag(ProtocolConstants.accessAutoEdit)
                        Text(skeinTr(locale, SkeinStr.access_mode_full_auto)).tag(ProtocolConstants.accessFullAuto)
                    }

                    Toggle(isOn: $ephemeral) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(skeinTr(locale, SkeinStr.settings_roles_editor_ephemeral_title))
                                .font(.skein(size: 14.5))
                            Text(skeinTr(locale, SkeinStr.settings_roles_editor_ephemeral_subtitle))
                                .font(.skein(size: 12))
                                .foregroundStyle(palette.textMuted)
                        }
                    }
                    .tint(palette.accent)

                    TextField(skeinTr(locale, SkeinStr.settings_roles_editor_when_placeholder), text: $whenHint, axis: .vertical)
                        .lineLimit(2...4)
                        .font(.skein(size: 13.5))
                        .foregroundStyle(palette.text)
                        .padding(SkeinWidgetTokens.space2)
                        .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                        .overlay(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD)
                                .strokeBorder(palette.borderControl, lineWidth: SkeinWidgetTokens.borderResting)
                        )
                }
                .listRowBackground(palette.surface)

                Section(skeinTr(locale, SkeinStr.settings_roles_editor_fallback_section)) {
                    if fallbacks.isEmpty {
                        Text(skeinTr(locale, SkeinStr.settings_roles_editor_fallback_empty))
                            .font(.skein(size: 13))
                            .foregroundStyle(palette.textMuted)
                    }
                    ForEach($fallbacks) { $fb in
                        let fbId = fb.id
                        ModelRoleFallbackRowView(
                            draft: $fb,
                            structuredHarnesses: structuredHarnesses,
                            onRemove: {
                                fallbacks.removeAll { $0.id == fbId }
                            }
                        )
                    }
                    if fallbacks.count < ProtocolConstants.maxRoleFallbacks {
                        Button {
                            fallbacks.append(FallbackDraft(harness: primaryHarness, model: "", effort: ""))
                        } label: {
                            Label(skeinTr(locale, SkeinStr.settings_roles_editor_fallback_add), systemImage: "plus.circle")
                                .foregroundStyle(palette.accent)
                                .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                }
                .listRowBackground(palette.surface)

                if let validationError {
                    Section {
                        Text(validationError)
                            .font(.skein(size: 13))
                            .foregroundStyle(palette.badgeDeletion)
                    }
                    .listRowBackground(palette.badgeDeletion.opacity(0.1))
                }

                if let existing = request.existingRole, !request.isNewCustom && existing.configured {
                    Section {
                        Button(role: .destructive) {
                            clearOrDelete(existing)
                        } label: {
                            Text(skeinTr(locale, existing.builtin ? SkeinStr.settings_roles_editor_clear : SkeinStr.settings_roles_editor_delete))
                                .frame(maxWidth: .infinity, minHeight: 44, alignment: .center)
                                .contentShape(Rectangle())
                        }
                    }
                    .listRowBackground(palette.surface)
                }
            }
            .scrollContentBackground(.hidden)
            .background(palette.background)
            .navigationTitle(
                request.isNewCustom
                    ? skeinTr(locale, SkeinStr.settings_roles_editor_new_title)
                    : skeinTr(locale, SkeinStr.settings_roles_editor_edit_title, request.existingRole?.name ?? "")
            )
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(skeinTr(locale, SkeinStr.settings_roles_editor_cancel)) { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(skeinTr(locale, isSaving ? SkeinStr.settings_roles_editor_saving : SkeinStr.settings_roles_editor_save)) {
                        save()
                    }
                    .disabled(isSaving)
                }
            }
            .onChange(of: primaryHarness) { nextHarness in
                let models = structuredHarnesses.first(where: { $0.kind == nextHarness })?.models ?? []
                if !models.isEmpty {
                    if !models.contains(where: { $0.id == primaryModel }) {
                        primaryModel = models.first(where: \.isDefault)?.id ?? ""
                    }
                } else {
                    primaryModel = ""
                }
                reconcilePrimaryEffort(forHarness: nextHarness, modelId: primaryModel)
            }
            .onChange(of: primaryModel) { nextModel in
                reconcilePrimaryEffort(forHarness: primaryHarness, modelId: nextModel)
            }
        }
        .presentationDetents([.large])
    }

    private func reconcilePrimaryEffort(forHarness harnessKind: String, modelId: String) {
        let cur = primaryEffort.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !cur.isEmpty else { return }
        if let model = findRoleCatalogModel(harnesses: structuredHarnesses, harnessKind: harnessKind, modelId: modelId),
           !model.efforts.isEmpty {
            let supported = model.efforts.map { $0.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() }
            if !supported.contains(cur) {
                primaryEffort = ""
            }
        }
    }

    private func save() {
        let normalizedName = ModelRoleRules.canonicalRoleName(request.isNewCustom ? roleName : (request.existingRole?.name ?? ""))
        if request.isNewCustom {
            if !ModelRoleRules.isValidRoleName(normalizedName) {
                validationError = skeinTr(locale, SkeinStr.settings_roles_editor_name_invalid)
                return
            }
            if existingRoles.contains(where: { ModelRoleRules.canonicalRoleName($0.name) == normalizedName }) {
                validationError = skeinTr(locale, SkeinStr.settings_roles_editor_name_duplicate)
                return
            }
        }
        guard !primaryHarness.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
            validationError = skeinTr(locale, SkeinStr.settings_roles_editor_harness_required)
            return
        }

        validationError = nil
        var nextMap = ModelRoleRules.toConfigMap(existingRoles)
        let clippedHint = String(whenHint.trimmingCharacters(in: .whitespacesAndNewlines).prefix(ProtocolConstants.maxRoleWhenRunes))
        let normalizedFallbacks = Array(
            fallbacks
                .map { ModelRoleTarget(harness: $0.harness, model: $0.model, effort: $0.effort).normalized() }
                .filter { !$0.harness.isEmpty }
                .prefix(ProtocolConstants.maxRoleFallbacks)
        )
        nextMap[normalizedName] = ModelRoleConfig(
            harness: primaryHarness,
            model: primaryModel.trimmingCharacters(in: .whitespacesAndNewlines),
            effort: primaryEffort.trimmingCharacters(in: .whitespacesAndNewlines).lowercased(),
            accessMode: accessMode,
            whenHint: clippedHint,
            ephemeral: ephemeral,
            fallback: normalizedFallbacks
        )

        isSaving = true
        Task {
            let ok = await onSave(nextMap)
            isSaving = false
            if ok { dismiss() }
        }
    }

    private func clearOrDelete(_ role: ResolvedModelRole) {
        var nextMap = ModelRoleRules.toConfigMap(existingRoles)
        nextMap.removeValue(forKey: ModelRoleRules.canonicalRoleName(role.name))
        isSaving = true
        Task {
            let ok = await onSave(nextMap)
            isSaving = false
            if ok { dismiss() }
        }
    }
}

@MainActor
private struct ModelRoleFallbackRowView: View {
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    @Binding var draft: FallbackDraft
    let structuredHarnesses: [HarnessInfo]
    let onRemove: () -> Void

    private var harnessModels: [ModelInfo] {
        structuredHarnesses.first(where: { $0.kind == draft.harness })?.models ?? []
    }

    private var effortOptions: [String] {
        effortOptionsForRoleModel(
            harnesses: structuredHarnesses,
            harnessKind: draft.harness,
            modelId: draft.model,
            currentEffort: draft.effort
        )
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                Picker(skeinTr(locale, SkeinStr.settings_roles_editor_harness_label), selection: $draft.harness) {
                    ForEach(structuredHarnesses, id: \.kind) { h in
                        Text(HarnessRegistry.shortLabel(h.kind)).tag(h.kind)
                    }
                }
                Button(role: .destructive, action: onRemove) {
                    Image(systemName: "minus.circle.fill")
                        .foregroundStyle(palette.badgeDeletion)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(skeinTr(locale, SkeinStr.settings_roles_editor_fallback_remove))
            }

            if !harnessModels.isEmpty {
                Picker(skeinTr(locale, SkeinStr.settings_roles_editor_model_label), selection: $draft.model) {
                    Text(skeinTr(locale, SkeinStr.settings_roles_choose_model_placeholder)).tag("")
                    if !draft.model.isEmpty && !harnessModels.contains(where: { $0.id == draft.model }) {
                        Text(draft.model).tag(draft.model)
                    }
                    ForEach(harnessModels) { m in
                        Text(m.displayName.isEmpty ? m.id : m.displayName).tag(m.id)
                    }
                }
            } else {
                TextField(skeinTr(locale, SkeinStr.settings_roles_editor_model_label), text: $draft.model)
                    .font(.skeinMono(size: 13))
                    .foregroundStyle(palette.text)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .padding(SkeinWidgetTokens.space2)
                    .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                    .overlay(
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD)
                            .strokeBorder(palette.borderControl, lineWidth: SkeinWidgetTokens.borderResting)
                    )
            }

            Picker(skeinTr(locale, SkeinStr.settings_roles_editor_effort_label), selection: $draft.effort) {
                Text(localizedRoleEffortLabel("", locale: locale)).tag("")
                ForEach(effortOptions, id: \.self) { e in
                    Text(localizedRoleEffortLabel(e, locale: locale)).tag(e)
                }
            }
        }
        .onChange(of: draft.harness) { nextHarness in
            let models = structuredHarnesses.first(where: { $0.kind == nextHarness })?.models ?? []
            if !models.isEmpty {
                if !models.contains(where: { $0.id == draft.model }) {
                    draft.model = models.first(where: \.isDefault)?.id ?? ""
                }
            } else {
                draft.model = ""
            }
            reconcileEffort(forHarness: nextHarness, modelId: draft.model)
        }
        .onChange(of: draft.model) { nextModel in
            reconcileEffort(forHarness: draft.harness, modelId: nextModel)
        }
    }

    private func reconcileEffort(forHarness harnessKind: String, modelId: String) {
        let cur = draft.effort.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !cur.isEmpty else { return }
        if let model = findRoleCatalogModel(harnesses: structuredHarnesses, harnessKind: harnessKind, modelId: modelId),
           !model.efforts.isEmpty {
            let supported = model.efforts.map { $0.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() }
            if !supported.contains(cur) {
                draft.effort = ""
            }
        }
    }
}
