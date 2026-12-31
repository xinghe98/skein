import Foundation
import SwiftUI

// MARK: - Localized Effort Label Helper

public func localizedEffortLabel(_ raw: String, locale: String) -> String {
    switch raw.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
    case "none": return skeinTr(locale, SkeinStr.effort_none)
    case "off": return skeinTr(locale, SkeinStr.effort_off)
    case "minimal": return skeinTr(locale, SkeinStr.effort_minimal)
    case "low": return skeinTr(locale, SkeinStr.effort_low)
    case "medium": return skeinTr(locale, SkeinStr.effort_medium)
    case "high": return skeinTr(locale, SkeinStr.effort_high)
    case "xhigh": return skeinTr(locale, SkeinStr.effort_xhigh)
    case "max": return skeinTr(locale, SkeinStr.effort_max)
    case "ultra": return skeinTr(locale, SkeinStr.effort_ultra)
    default: return raw.isEmpty ? skeinTr(locale, SkeinStr.effort_medium) : raw.capitalized
    }
}

public func localizedAccessModeLabel(_ mode: String, locale: String) -> String {
    switch mode.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
    case ProtocolConstants.accessPlan: return skeinTr(locale, SkeinStr.access_plan_short)
    case ProtocolConstants.accessAsk: return skeinTr(locale, SkeinStr.access_mode_ask)
    case ProtocolConstants.accessAutoEdit: return skeinTr(locale, SkeinStr.access_mode_auto_edit)
    default: return skeinTr(locale, SkeinStr.access_mode_full_auto)
    }
}

public func validateWorktreeBranchName(_ raw: String) -> (branch: String, errorKey: String?) {
    let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
    if trimmed.isEmpty {
        return ("", SkeinStr.where_create_required_err)
    }
    if trimmed == "@" ||
        trimmed.hasPrefix("-") ||
        trimmed.hasPrefix("/") ||
        trimmed.hasSuffix("/") ||
        trimmed.hasPrefix(".") ||
        trimmed.hasSuffix(".") ||
        trimmed.hasSuffix(".lock") ||
        trimmed.contains("..") ||
        trimmed.contains("@{") ||
        trimmed.contains("//") ||
        trimmed.contains("/.") ||
        trimmed.contains(".lock/") {
        return ("", SkeinStr.where_create_invalid_name_err)
    }
    for scalar in trimmed.unicodeScalars {
        if scalar.properties.isWhitespace || scalar.value < 0x20 || scalar.value == 0x7f {
            return ("", SkeinStr.where_create_invalid_name_err)
        }
    }
    let invalidChars: Set<Character> = ["~", "^", ":", "?", "*", "[", "\\"]
    for ch in trimmed {
        if ch.isWhitespace || invalidChars.contains(ch) {
            return ("", SkeinStr.where_create_invalid_name_err)
        }
    }
    return (trimmed, nil)
}

public func resolveEffectiveEffortLevel(requestedEffort: String, model: ModelInfo) -> String {
    guard !model.efforts.isEmpty else { return "" }
    let candidates = [
        requestedEffort.trimmingCharacters(in: .whitespacesAndNewlines),
        model.reasoningEffort.trimmingCharacters(in: .whitespacesAndNewlines)
    ].filter { !$0.isEmpty }
    for cand in candidates {
        if let matched = model.efforts.first(where: { $0.caseInsensitiveCompare(cand) == .orderedSame }) {
            return matched
        }
    }
    return model.efforts[model.efforts.count / 2]
}

// MARK: - ComposerAttachSheet

@MainActor
public struct ComposerAttachSheet: View {
    public let isDraftMode: Bool
    public let onUploadImage: () -> Void
    public let onUploadFile: () -> Void
    public let onPasteClipboard: () -> Void
    public let onInsertAtMention: () -> Void
    public let onInsertSlashCommand: () -> Void

    @Environment(\.dismiss) private var dismiss
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    public init(
        isDraftMode: Bool,
        onUploadImage: @escaping () -> Void,
        onUploadFile: @escaping () -> Void,
        onPasteClipboard: @escaping () -> Void,
        onInsertAtMention: @escaping () -> Void,
        onInsertSlashCommand: @escaping () -> Void
    ) {
        self.isDraftMode = isDraftMode
        self.onUploadImage = onUploadImage
        self.onUploadFile = onUploadFile
        self.onPasteClipboard = onPasteClipboard
        self.onInsertAtMention = onInsertAtMention
        self.onInsertSlashCommand = onInsertSlashCommand
    }

    public var body: some View {
        NavigationStack {
            VStack(spacing: SkeinWidgetTokens.space3) {
                HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                    uploadCard(
                        icon: "photo.on.rectangle.angled",
                        title: skeinTr(locale, SkeinStr.composer_upload_image),
                        hint: skeinTr(locale, SkeinStr.composer_upload_image_hint)
                    ) {
                        dismiss()
                        onUploadImage()
                    }
                    uploadCard(
                        icon: "paperclip",
                        title: skeinTr(locale, SkeinStr.composer_upload_file),
                        hint: skeinTr(locale, SkeinStr.composer_upload_file_hint)
                    ) {
                        dismiss()
                        onUploadFile()
                    }
                }

                VStack(spacing: 1) {
                    quickRow(
                        icon: "doc.on.clipboard",
                        title: skeinTr(locale, SkeinStr.composer_paste_clipboard),
                        hint: skeinTr(locale, SkeinStr.composer_paste_clipboard_hint)
                    ) {
                        dismiss()
                        onPasteClipboard()
                    }
                    quickRow(
                        icon: "at",
                        title: skeinTr(locale, SkeinStr.composer_attach_file),
                        hint: skeinTr(locale, SkeinStr.composer_attach_file_hint)
                    ) {
                        dismiss()
                        onInsertAtMention()
                    }
                    if !isDraftMode {
                        quickRow(
                            icon: "terminal",
                            title: skeinTr(locale, SkeinStr.composer_slash_commands),
                            hint: skeinTr(locale, SkeinStr.composer_slash_commands_hint)
                        ) {
                            dismiss()
                            onInsertSlashCommand()
                        }
                    }
                }
                .background(palette.surface)
                .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL))
                .overlay(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL).strokeBorder(palette.borderSubtle, lineWidth: 1))

                Spacer()
            }
            .padding(SkeinWidgetTokens.space4)
            .background(palette.background)
            .navigationTitle(skeinTr(locale, SkeinStr.composer_attach_sheet_title))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button {
                        dismiss()
                    } label: {
                        Text(skeinTr(locale, SkeinStr.common_close))
                            .foregroundStyle(palette.accent)
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }
        }
        .presentationDetents([.height(isDraftMode ? 330 : 390)])
    }

    private func uploadCard(icon: String, title: String, hint: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceTight) {
                Image(systemName: icon)
                    .font(.system(size: 20, weight: .medium))
                    .foregroundStyle(palette.accent)
                Text(title)
                    .font(.skein(size: 13.5, weight: .semibold))
                    .foregroundStyle(palette.text)
                Text(hint)
                    .font(.skein(size: 11.5))
                    .foregroundStyle(palette.textMuted)
                    .lineLimit(1)
            }
            .padding(SkeinWidgetTokens.space3)
            .frame(maxWidth: .infinity, minHeight: 96, alignment: .topLeading)
            .background(palette.surface)
            .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL))
            .overlay(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL).strokeBorder(palette.borderSubtle, lineWidth: 1))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    private func quickRow(icon: String, title: String, hint: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack(spacing: SkeinWidgetTokens.space3) {
                Image(systemName: icon)
                    .font(.system(size: 15, weight: .medium))
                    .foregroundStyle(palette.textMuted)
                    .frame(width: 28, height: 28)
                    .background(palette.surfaceInset)
                    .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                VStack(alignment: .leading, spacing: 1) {
                    Text(title)
                        .font(.skein(size: 13.5, weight: .semibold))
                        .foregroundStyle(palette.text)
                    Text(hint)
                        .font(.skein(size: 11.5))
                        .foregroundStyle(palette.textMuted)
                        .lineLimit(1)
                }
                Spacer()
            }
            .padding(.horizontal, SkeinWidgetTokens.space3)
            .padding(.vertical, 10)
            .frame(minHeight: 52)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

// MARK: - AccessModeSheet

@MainActor
public struct AccessModeSheet: View {
    public let currentMode: String
    public let onSelect: (String) -> Void

    @Environment(\.dismiss) private var dismiss
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    private let modes: [(id: String, titleKey: String, hintKey: String, icon: String)] = [
        (ProtocolConstants.accessPlan, SkeinStr.access_plan_mode, SkeinStr.access_plan_mode_hint, "map"),
        (ProtocolConstants.accessAsk, SkeinStr.access_mode_ask, SkeinStr.access_mode_ask_hint, "hand.raised"),
        (ProtocolConstants.accessAutoEdit, SkeinStr.access_mode_auto_edit, SkeinStr.access_mode_auto_edit_hint, "pencil.and.outline"),
        (ProtocolConstants.accessFullAuto, SkeinStr.access_mode_full_auto, SkeinStr.access_mode_full_auto_hint, "bolt.shield")
    ]

    public init(currentMode: String, onSelect: @escaping (String) -> Void) {
        self.currentMode = currentMode
        self.onSelect = onSelect
    }

    public var body: some View {
        NavigationStack {
            VStack(spacing: SkeinWidgetTokens.space2) {
                ForEach(modes, id: \.id) { m in
                    let isSelected = currentMode.lowercased() == m.id
                    Button {
                        onSelect(m.id)
                        dismiss()
                    } label: {
                        HStack(spacing: SkeinWidgetTokens.space3) {
                            Image(systemName: m.icon)
                                .font(.system(size: 16, weight: .medium))
                                .foregroundStyle(isSelected ? palette.accent : palette.textMuted)
                                .frame(width: 34, height: 34)
                                .background(isSelected ? palette.accent.opacity(0.14) : palette.surfaceInset)
                                .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))

                            VStack(alignment: .leading, spacing: 2) {
                                Text(skeinTr(locale, m.titleKey))
                                    .font(.skein(size: 14.5, weight: .semibold))
                                    .foregroundStyle(palette.text)
                                Text(skeinTr(locale, m.hintKey))
                                    .font(.skein(size: 12))
                                    .foregroundStyle(palette.textMuted)
                                    .multilineTextAlignment(.leading)
                            }
                            Spacer()
                            if isSelected {
                                Image(systemName: "checkmark")
                                    .font(.system(size: 14, weight: .bold))
                                    .foregroundStyle(palette.accent)
                            }
                        }
                        .padding(SkeinWidgetTokens.space3)
                        .frame(maxWidth: .infinity, minHeight: 58, alignment: .leading)
                        .background(palette.surface)
                        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL))
                        .overlay(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL)
                                .strokeBorder(isSelected ? palette.accent : palette.borderSubtle, lineWidth: isSelected ? 1.5 : 1)
                        )
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
                Spacer()
            }
            .padding(SkeinWidgetTokens.space4)
            .background(palette.background)
            .navigationTitle(skeinTr(locale, SkeinStr.access_sheet_title))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button {
                        dismiss()
                    } label: {
                        Text(skeinTr(locale, SkeinStr.common_close))
                            .foregroundStyle(palette.accent)
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }
        }
        .presentationDetents([.height(380)])
    }
}

// MARK: - WorktreeWhereSheet

@MainActor
public struct WorktreeWhereSheet: View {
    public let hostId: String
    public let projectId: String
    public let currentWorktreeId: String
    public let sessionId: String?
    public let onSelectWorktree: (WorktreeInfo) -> Void

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.dismiss) private var dismiss
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @State private var search = ""
    @State private var newBranchName = ""
    @State private var baseBranch = ""
    @State private var creating = false
    @State private var branchValidationTriggered = false
    @State private var loadError: UiMessageSpec?

    public init(
        hostId: String,
        projectId: String,
        currentWorktreeId: String,
        sessionId: String? = nil,
        onSelectWorktree: @escaping (WorktreeInfo) -> Void
    ) {
        self.hostId = hostId
        self.projectId = projectId
        self.currentWorktreeId = currentWorktreeId
        self.sessionId = sessionId
        self.onSelectWorktree = onSelectWorktree
    }

    private var worktrees: [WorktreeInfo] {
        let all = store.snapshot.worktrees[projectId] ?? []
        let q = search.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if q.isEmpty { return all }
        return all.filter { $0.branch.lowercased().contains(q) || $0.name.lowercased().contains(q) || $0.path.lowercased().contains(q) }
    }

    private var branches: [BranchRef] {
        store.snapshot.branches[projectId] ?? []
    }

    private var branchValidation: (branch: String, errorKey: String?) {
        validateWorktreeBranchName(newBranchName)
    }

    private var shouldShowBranchError: Bool {
        branchValidation.errorKey != nil && (branchValidationTriggered || !newBranchName.isEmpty)
    }

    public var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: SkeinWidgetTokens.space3) {
                    TextField(skeinTr(locale, SkeinStr.where_branch_search), text: $search)
                        .font(.skein(size: 14))
                        .foregroundStyle(palette.text)
                        .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
                        .frame(minHeight: 44)
                        .background(palette.surface)
                        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        .overlay(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG).strokeBorder(palette.borderControl, lineWidth: 1))

                    if let loadError {
                        Text(loadError.resolve(localeTag: locale))
                            .font(.skein(size: 12.5))
                            .foregroundStyle(palette.badgeWarning)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(SkeinWidgetTokens.space3)
                            .background(palette.badgeWarning.opacity(0.1))
                            .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                    }

                    if !worktrees.isEmpty {
                        VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceTight) {
                            Text(skeinTr(locale, SkeinStr.where_branch_worktree))
                                .font(.skein(size: 12, weight: .semibold))
                                .foregroundStyle(palette.textMuted)
                            ForEach(worktrees) { wt in
                                let selected = wt.id == currentWorktreeId
                                Button {
                                    applySelection(wt)
                                } label: {
                                    HStack(spacing: SkeinWidgetTokens.space2) {
                                        Image(systemName: wt.isMain ? "folder.fill" : "arrow.triangle.branch")
                                            .font(.system(size: 14))
                                            .foregroundStyle(selected ? palette.accent : palette.textMuted)
                                        VStack(alignment: .leading, spacing: 2) {
                                            Text(wt.branch.isEmpty ? wt.name : wt.branch)
                                                .font(.skeinMono(size: 13, weight: selected ? .semibold : .medium))
                                                .foregroundStyle(palette.text)
                                            Text(wt.path)
                                                .font(.skeinMono(size: 10.5))
                                                .foregroundStyle(palette.textMuted)
                                                .lineLimit(1)
                                        }
                                        Spacer()
                                        if wt.additions > 0 || wt.deletions > 0 {
                                            Text("+\(wt.additions) -\(wt.deletions)")
                                                .font(.skeinMono(size: 10.5))
                                                .foregroundStyle(palette.textMuted)
                                        }
                                        if selected {
                                            Image(systemName: "checkmark")
                                                .font(.system(size: 13, weight: .bold))
                                                .foregroundStyle(palette.accent)
                                        }
                                    }
                                    .padding(SkeinWidgetTokens.space3)
                                    .frame(maxWidth: .infinity, minHeight: 52, alignment: .leading)
                                    .background(palette.surface)
                                    .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                                    .overlay(
                                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                                            .strokeBorder(selected ? palette.accent : palette.borderSubtle, lineWidth: 1)
                                    )
                                    .contentShape(Rectangle())
                                }
                                .buttonStyle(.plain)
                            }
                        }
                    }

                    // Create new worktree
                    VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                        Text(skeinTr(locale, SkeinStr.where_create_title))
                            .font(.skein(size: 12.5, weight: .semibold))
                            .foregroundStyle(palette.text)

                        TextField(skeinTr(locale, SkeinStr.worktree_new_branch_placeholder), text: $newBranchName)
                            .font(.skeinMono(size: 13))
                            .foregroundStyle(palette.text)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                            .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
                            .frame(minHeight: 44)
                            .background(palette.surfaceInset)
                            .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                            .overlay(
                                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD)
                                    .strokeBorder(shouldShowBranchError ? palette.badgeDeletion : palette.borderControl, lineWidth: 1)
                            )

                        if let errKey = branchValidation.errorKey, shouldShowBranchError {
                            Text(skeinTr(locale, errKey))
                                .font(.skein(size: 11.5))
                                .foregroundStyle(palette.badgeDeletion)
                                .fixedSize(horizontal: false, vertical: true)
                        }

                        if !branches.isEmpty {
                            Menu {
                                Button(skeinTr(locale, SkeinStr.where_branch_default)) { baseBranch = "" }
                                ForEach(branches) { b in
                                    Button(b.name) { baseBranch = b.name }
                                }
                            } label: {
                                let baseLabel = baseBranch.isEmpty ? skeinTr(locale, SkeinStr.where_branch_default) : baseBranch
                                HStack {
                                    Text(skeinTr(locale, SkeinStr.where_create_base_hint, baseLabel))
                                        .font(.skeinMono(size: 12))
                                        .foregroundStyle(palette.textMuted)
                                    Spacer()
                                    Image(systemName: "chevron.up.chevron.down")
                                        .font(.system(size: 10))
                                        .foregroundStyle(palette.textMuted)
                                }
                                .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
                                .frame(maxWidth: .infinity, minHeight: 44)
                                .background(palette.surfaceInset)
                                .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                                .overlay(
                                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD)
                                        .strokeBorder(palette.borderControl, lineWidth: 1)
                                )
                                .contentShape(Rectangle())
                            }
                        }

                        Button {
                            createNewWorktree()
                        } label: {
                            HStack(spacing: SkeinWidgetTokens.space2) {
                                if creating { ProgressView().scaleEffect(0.75).tint(palette.primaryButtonColors.foreground) }
                                Text(skeinTr(locale, creating ? SkeinStr.worktree_creating_btn : SkeinStr.worktree_new_create_btn))
                                    .font(.skein(size: 13.5, weight: .semibold))
                            }
                            .foregroundStyle(palette.primaryButtonColors.foreground)
                            .frame(maxWidth: .infinity, minHeight: 44)
                            .background(palette.primaryButtonColors.background)
                            .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .disabled(creating || hostId.isEmpty || projectId.isEmpty || branchValidation.errorKey != nil)
                        .opacity((creating || hostId.isEmpty || projectId.isEmpty || branchValidation.errorKey != nil) ? 0.55 : 1.0)
                    }
                    .padding(SkeinWidgetTokens.space3)
                    .background(palette.surface)
                    .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL))
                    .overlay(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL).strokeBorder(palette.borderSubtle, lineWidth: 1))
                }
                .padding(SkeinWidgetTokens.space4)
            }
            .background(palette.background)
            .navigationTitle(skeinTr(locale, SkeinStr.where_sheet_title))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button {
                        dismiss()
                    } label: {
                        Text(skeinTr(locale, SkeinStr.common_close))
                            .foregroundStyle(palette.accent)
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }
            .task {
                guard !hostId.isEmpty && !projectId.isEmpty else { return }
                var firstError: Error?
                do {
                    _ = try await store.client.listWorktrees(hostId: hostId, projectId: projectId)
                } catch {
                    firstError = error
                }
                do {
                    _ = try await store.client.listBranches(hostId: hostId, projectId: projectId)
                } catch {
                    if firstError == nil { firstError = error }
                }
                if let err = firstError {
                    let spec = SkeinErrorLocalizer.fromError(err)
                    loadError = spec
                    store.showToast(title: spec, tone: .warning)
                } else {
                    loadError = nil
                }
            }
        }
        .presentationDetents([.medium, .large])
    }

    private func applySelection(_ wt: WorktreeInfo) {
        if let sid = sessionId, !sid.isEmpty, wt.id != currentWorktreeId {
            Task {
                do {
                    try await store.client.moveSessionWorktree(
                        hostId: hostId,
                        sessionId: sid,
                        worktreeId: wt.id,
                        branch: wt.branch,
                        createWorktree: false
                    )
                    onSelectWorktree(wt)
                    dismiss()
                } catch {
                    store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
                }
            }
        } else {
            onSelectWorktree(wt)
            dismiss()
        }
    }

    private func createNewWorktree() {
        branchValidationTriggered = true
        let validation = validateWorktreeBranchName(newBranchName)
        guard validation.errorKey == nil, !validation.branch.isEmpty else {
            return
        }
        creating = true
        let branch = validation.branch
        Task {
            do {
                let wt = try await store.client.createWorktree(
                    hostId: hostId,
                    projectId: projectId,
                    branch: branch,
                    baseBranch: baseBranch
                )
                applySelection(wt)
            } catch {
                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
            creating = false
        }
    }
}

// MARK: - ModelHarnessPickerSheet (All 5 Harnesses + Effort + Refresh + Starred)

@MainActor
public struct ModelHarnessPickerSheet: View {
    public let hostId: String
    public let currentHarness: String
    public let currentModel: String
    public let currentEffort: String
    public let onSelect: (_ harness: String, _ model: String, _ effort: String) -> Void
    public let onSelectEffort: ((String) -> Void)?

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.dismiss) private var dismiss
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    private static let starredTabId = "__starred__"
    @State private var selectedTab: String
    @State private var selectedEffort: String
    @State private var search = ""
    @State private var refreshing = false

    public init(
        hostId: String,
        currentHarness: String,
        currentModel: String,
        currentEffort: String,
        onSelect: @escaping (_ harness: String, _ model: String, _ effort: String) -> Void,
        onSelectEffort: ((String) -> Void)? = nil
    ) {
        self.hostId = hostId
        self.currentHarness = currentHarness
        self.currentModel = currentModel
        self.currentEffort = currentEffort
        self.onSelect = onSelect
        self.onSelectEffort = onSelectEffort
        let norm = HarnessRegistry.normalizeKind(currentHarness)
        _selectedTab = State(initialValue: norm.isEmpty ? ProtocolConstants.harnessCodex : norm)
        _selectedEffort = State(initialValue: currentEffort)
    }

    private var harnessList: [HarnessInfo] {
        let hostHarnesses = store.snapshot.hosts.first(where: { $0.host.id == hostId })?.harnesses
            ?? store.snapshot.hosts.flatMap(\.harnesses)
        return HarnessRegistry.effectiveStructuredHarnesses(harnesses: hostHarnesses)
    }

    private var viewingHarnessInfo: HarnessInfo? {
        harnessList.first(where: { $0.kind == selectedTab })
    }

    private var currentHarnessKind: String {
        let norm = HarnessRegistry.normalizeKind(currentHarness)
        if !norm.isEmpty && harnessList.contains(where: { $0.kind == norm }) {
            return norm
        }
        return harnessList.first?.kind ?? ProtocolConstants.harnessCodex
    }

    private var currentHarnessInfo: HarnessInfo? {
        harnessList.first(where: { $0.kind == currentHarnessKind }) ?? harnessList.first
    }

    private var activeModelInfo: ModelInfo? {
        guard let models = currentHarnessInfo?.models, !models.isEmpty else { return nil }
        if !currentModel.isEmpty,
           let match = models.first(where: {
               $0.id == currentModel || $0.displayName.caseInsensitiveCompare(currentModel) == .orderedSame
           }) {
            return match
        }
        return models.first(where: \.isDefault) ?? models.first
    }

    private var effortChoices: [String] {
        activeModelInfo?.efforts ?? []
    }

    private var effectiveSelectedEffort: String {
        guard let activeModel = activeModelInfo else { return "" }
        return resolveEffectiveEffortLevel(requestedEffort: selectedEffort, model: activeModel)
    }

    private struct ModelPickerEntry: Sendable {
        let harness: HarnessInfo
        let model: ModelInfo
        var entryKey: String { "\(harness.kind):\(model.id)" }
    }

    private var filteredEntries: [ModelPickerEntry] {
        let q = search.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let base: [ModelPickerEntry]
        if selectedTab == Self.starredTabId {
            base = harnessList.flatMap { h in
                h.models.compactMap { m -> ModelPickerEntry? in
                    let key = "\(h.kind):\(m.id)"
                    return (store.starredModels.contains(key) || store.starredModels.contains(m.id))
                        ? ModelPickerEntry(harness: h, model: m)
                        : nil
                }
            }
        } else if let info = viewingHarnessInfo {
            base = info.models.map { ModelPickerEntry(harness: info, model: $0) }
        } else {
            base = []
        }
        if q.isEmpty { return base }
        return base.filter { entry in
            entry.model.id.lowercased().contains(q) ||
                entry.model.displayName.lowercased().contains(q) ||
                entry.model.provider.lowercased().contains(q)
        }
    }

    public var body: some View {
        NavigationStack {
            VStack(spacing: SkeinWidgetTokens.space2) {
                // Harness horizontal tabs + Starred tab
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: SkeinWidgetTokens.spaceTight) {
                        harnessTabPill(id: Self.starredTabId, label: skeinTr(locale, SkeinStr.model_tab_starred), brandId: nil, star: true, available: true)
                        ForEach(harnessList) { hi in
                            harnessTabPill(
                                id: hi.kind,
                                label: HarnessRegistry.shortLabel(hi.kind, info: hi),
                                brandId: resolveHarnessBrandId(hi.kind),
                                star: false,
                                available: hi.available
                            )
                        }
                    }
                    .padding(.horizontal, SkeinWidgetTokens.space4)
                }

                // Search bar + Refresh models button
                HStack(spacing: SkeinWidgetTokens.space2) {
                    TextField(skeinTr(locale, SkeinStr.model_search_placeholder), text: $search)
                        .font(.skein(size: 14))
                        .foregroundStyle(palette.text)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .padding(.horizontal, SkeinWidgetTokens.space3)
                        .frame(minHeight: 44)
                        .background(palette.surface)
                        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        .overlay(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG).strokeBorder(palette.borderControl, lineWidth: 1))

                    if selectedTab != Self.starredTabId {
                        Button {
                            refreshModels()
                        } label: {
                            Group {
                                if refreshing {
                                    ProgressView().scaleEffect(0.8).tint(palette.accent)
                                } else {
                                    Image(systemName: "arrow.clockwise")
                                        .font(.system(size: 15, weight: .medium))
                                        .foregroundStyle(palette.text)
                                }
                            }
                            .frame(width: 44, height: 44)
                            .background(palette.surface)
                            .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                            .overlay(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG).strokeBorder(palette.borderControl, lineWidth: 1))
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .disabled(refreshing || hostId.isEmpty)
                        .accessibilityLabel(skeinTr(locale, SkeinStr.model_refresh_btn))
                    }
                }
                .padding(.horizontal, SkeinWidgetTokens.space4)

                // Reasoning effort selector (only shown when active model supports effort levels)
                if !effortChoices.isEmpty {
                    VStack(alignment: .leading, spacing: 4) {
                        Text(skeinTr(locale, SkeinStr.model_reasoning_label))
                            .font(.skein(size: 11.5, weight: .semibold))
                            .foregroundStyle(palette.textMuted)
                            .padding(.horizontal, SkeinWidgetTokens.space4)
                        ScrollView(.horizontal, showsIndicators: false) {
                            HStack(spacing: SkeinWidgetTokens.spaceTight) {
                                let resolvedEffort = effectiveSelectedEffort
                                ForEach(effortChoices, id: \.self) { eff in
                                    let active = resolvedEffort.caseInsensitiveCompare(eff) == .orderedSame
                                    Button {
                                        commitEffortSelection(eff)
                                    } label: {
                                        Text(localizedEffortLabel(eff, locale: locale))
                                            .font(.skein(size: 12, weight: active ? .semibold : .medium))
                                            .foregroundStyle(active ? palette.primaryButtonColors.foreground : palette.text)
                                            .padding(.horizontal, SkeinWidgetTokens.space3)
                                            .frame(minHeight: 34)
                                            .background(active ? palette.primaryButtonColors.background : palette.surface)
                                            .clipShape(Capsule())
                                            .overlay(Capsule().strokeBorder(active ? Color.clear : palette.borderSubtle, lineWidth: 1))
                                            .frame(minWidth: 44, minHeight: 44)
                                            .contentShape(Rectangle())
                                    }
                                    .buttonStyle(.plain)
                                }
                            }
                            .padding(.horizontal, SkeinWidgetTokens.space4)
                        }
                    }
                }

                // Models list
                ScrollView {
                    LazyVStack(spacing: SkeinWidgetTokens.spaceTight) {
                        if let info = viewingHarnessInfo, !info.available, selectedTab != Self.starredTabId {
                            Text(skeinTr(locale, SkeinStr.model_agent_unavailable, HarnessRegistry.displayName(info.kind, info: info)))
                                .font(.skein(size: 12.5))
                                .foregroundStyle(palette.badgeWarning)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .padding(SkeinWidgetTokens.space3)
                                .background(palette.badgeWarning.opacity(0.1))
                                .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        }

                        if filteredEntries.isEmpty {
                            VStack(spacing: SkeinWidgetTokens.space1) {
                                Text(skeinTr(locale, selectedTab == Self.starredTabId ? SkeinStr.model_no_starred : SkeinStr.model_no_models))
                                    .font(.skein(size: 14, weight: .semibold))
                                    .foregroundStyle(palette.text)
                                if selectedTab == Self.starredTabId {
                                    Text(skeinTr(locale, SkeinStr.model_no_starred_hint))
                                        .font(.skein(size: 12))
                                        .foregroundStyle(palette.textMuted)
                                }
                            }
                            .frame(maxWidth: .infinity, minHeight: 120)
                        } else {
                            ForEach(filteredEntries, id: \.entryKey) { entry in
                                let key = entry.entryKey
                                let isInUse = HarnessRegistry.normalizeKind(currentHarness) == entry.harness.kind && currentModel == entry.model.id
                                let isStarred = store.starredModels.contains(key) || store.starredModels.contains(entry.model.id)
                                let isRowEnabled = isInUse || entry.harness.available

                                HStack(spacing: SkeinWidgetTokens.space2) {
                                    Button {
                                        let coercedEffort = resolveEffectiveEffortLevel(
                                            requestedEffort: selectedEffort,
                                            model: entry.model
                                        )
                                        selectedEffort = coercedEffort
                                        onSelect(entry.harness.kind, entry.model.id, coercedEffort)
                                        dismiss()
                                    } label: {
                                        HStack(spacing: SkeinWidgetTokens.space2) {
                                            BrandLogoView(brandId: resolveHarnessBrandId(entry.harness.kind), size: 16)
                                            VStack(alignment: .leading, spacing: 2) {
                                                HStack(spacing: 6) {
                                                    Text(entry.model.displayName.isEmpty ? entry.model.id : entry.model.displayName)
                                                        .font(.skein(size: 13.5, weight: isInUse ? .semibold : .medium))
                                                        .foregroundStyle(palette.text)
                                                        .lineLimit(1)
                                                    if isInUse {
                                                        Text(skeinTr(locale, SkeinStr.model_in_use_badge))
                                                            .font(.skein(size: 10, weight: .semibold))
                                                            .foregroundStyle(palette.accent)
                                                            .padding(.horizontal, 5)
                                                            .padding(.vertical, 1.5)
                                                            .background(palette.accent.opacity(0.14))
                                                            .clipShape(Capsule())
                                                    }
                                                }
                                                HStack(spacing: 6) {
                                                    Text(entry.model.id)
                                                        .font(.skeinMono(size: 11))
                                                        .foregroundStyle(palette.textMuted)
                                                        .lineLimit(1)
                                                    if entry.model.contextWindow > 0 {
                                                        Text("· \(formatCompactTokens(entry.model.contextWindow, localeTag: locale))")
                                                            .font(.skeinMono(size: 10.5))
                                                            .foregroundStyle(palette.textMuted)
                                                    }
                                                }
                                            }
                                            Spacer()
                                            if isInUse {
                                                Image(systemName: "checkmark")
                                                    .font(.system(size: 13, weight: .bold))
                                                    .foregroundStyle(palette.accent)
                                            }
                                        }
                                        .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                                        .contentShape(Rectangle())
                                    }
                                    .buttonStyle(.plain)
                                    .disabled(!isRowEnabled)
                                    .opacity(isRowEnabled ? 1.0 : 0.5)

                                    Button {
                                        store.toggleStarredModel(key)
                                    } label: {
                                        Image(systemName: isStarred ? "star.fill" : "star")
                                            .font(.system(size: 15))
                                            .foregroundStyle(isStarred ? palette.badgeWarning : palette.textMuted)
                                            .frame(minWidth: 44, minHeight: 44)
                                            .contentShape(Rectangle())
                                    }
                                    .buttonStyle(.plain)
                                    .accessibilityLabel(skeinTr(locale, isStarred ? SkeinStr.model_unstar_cd : SkeinStr.model_star_cd))
                                }
                                .padding(.leading, SkeinWidgetTokens.space3)
                                .padding(.trailing, SkeinWidgetTokens.space1)
                                .padding(.vertical, 4)
                                .background(palette.surface)
                                .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                                .overlay(
                                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                                        .strokeBorder(isInUse ? palette.accent : palette.borderSubtle, lineWidth: 1)
                                )
                            }
                        }
                    }
                    .padding(.horizontal, SkeinWidgetTokens.space4)
                    .padding(.bottom, SkeinWidgetTokens.space4)
                }
            }
            .padding(.top, SkeinWidgetTokens.space2)
            .background(palette.background)
            .navigationTitle(skeinTr(locale, SkeinStr.model_sheet_title))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button {
                        dismiss()
                    } label: {
                        Text(skeinTr(locale, SkeinStr.common_close))
                            .foregroundStyle(palette.accent)
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }
            .onChange(of: currentEffort) { next in
                selectedEffort = next
            }
        }
        .presentationDetents([.medium, .large])
    }

    private func commitEffortSelection(_ effort: String) {
        selectedEffort = effort
        if let onSelectEffort {
            onSelectEffort(effort)
            return
        }
        let targetHarness = currentHarnessInfo?.kind ?? currentHarnessKind
        let targetModel = activeModelInfo?.id ?? currentModel
        guard !targetHarness.isEmpty, !targetModel.isEmpty else { return }
        onSelect(targetHarness, targetModel, effort)
    }

    private func harnessTabPill(id: String, label: String, brandId: String?, star: Bool, available: Bool) -> some View {
        let selected = selectedTab == id
        return Button {
            selectedTab = id
        } label: {
            HStack(spacing: 5) {
                if star {
                    Image(systemName: "star.fill")
                        .font(.system(size: 11))
                        .foregroundStyle(selected ? palette.badgeWarning : palette.textMuted)
                } else if let b = brandId {
                    BrandLogoView(brandId: b, size: 14)
                        .opacity(available ? 1.0 : 0.45)
                }
                Text(label)
                    .font(.skein(size: 12.5, weight: selected ? .semibold : .medium))
                    .foregroundStyle(selected ? palette.accent : (available ? palette.text : palette.textMuted))
            }
            .padding(.horizontal, SkeinWidgetTokens.space3)
            .frame(minHeight: 38)
            .background(selected ? palette.accent.opacity(0.14) : palette.surface)
            .clipShape(Capsule())
            .overlay(Capsule().strokeBorder(selected ? palette.accent : palette.borderSubtle, lineWidth: 1))
            .frame(minWidth: 44, minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    private func refreshModels() {
        guard !hostId.isEmpty, selectedTab != Self.starredTabId else { return }
        refreshing = true
        Task {
            do {
                _ = try await store.client.refreshHarnessModels(hostId: hostId, harness: selectedTab, force: true)
            } catch {
                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .warning)
            }
            refreshing = false
        }
    }
}

// MARK: - ComposerContextWindowSheet

@MainActor
public struct ComposerContextWindowSheet: View {
    public let usage: ContextWindowUsage

    @Environment(\.dismiss) private var dismiss
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    public init(usage: ContextWindowUsage) {
        self.usage = usage
    }

    private var fillColor: Color {
        switch usage.level.lowercased() {
        case "critical": return palette.badgeDeletion
        case "warning": return palette.badgeWarning
        default: return palette.badgeSuccess
        }
    }

    public var body: some View {
        let ratio = min(max(usage.ratio, 0), 1)
        NavigationStack {
            VStack(alignment: .leading, spacing: SkeinWidgetTokens.space3) {
                GeometryReader { geo in
                    ZStack(alignment: .leading) {
                        Capsule().fill(palette.surfaceInset)
                        Capsule()
                            .fill(fillColor)
                            .frame(width: max(6, geo.size.width * ratio))
                    }
                }
                .frame(height: 10)

                row(skeinTr(locale, SkeinStr.composer_context_window_used_label), "\(formatCompactTokens(usage.usedTokens, localeTag: locale)) tok")
                row(skeinTr(locale, SkeinStr.composer_context_window_remaining_label), "\(formatCompactTokens(usage.remainingTokens, localeTag: locale)) tok")
                row(skeinTr(locale, SkeinStr.composer_context_window_limit_label), "\(formatCompactTokens(usage.maxTokens, localeTag: locale)) tok")

                if !usage.modelId.isEmpty {
                    Text(usage.modelId)
                        .font(.skeinMono(size: 11.5))
                        .foregroundStyle(palette.textMuted)
                        .padding(.top, SkeinWidgetTokens.space1)
                }
                Spacer()
            }
            .padding(SkeinWidgetTokens.space4)
            .background(palette.background)
            .navigationTitle(skeinTr(locale, SkeinStr.composer_context_window_title))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button {
                        dismiss()
                    } label: {
                        Text(skeinTr(locale, SkeinStr.common_close))
                            .foregroundStyle(palette.accent)
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }
        }
        .presentationDetents([.height(270)])
    }

    private func row(_ label: String, _ value: String) -> some View {
        HStack {
            Text(label)
                .font(.skein(size: 14))
                .foregroundStyle(palette.textMuted)
            Spacer()
            Text(value)
                .font(.skeinMono(size: 14, weight: .semibold))
                .monospacedDigit()
                .foregroundStyle(palette.text)
        }
    }
}
