import Foundation
import SwiftUI

/// Linear Commit / Merge sheet supporting Squash and Rebase Fast-Forward strategies,
/// live commit message validation, and merge conflict recovery.
@MainActor
public struct CommitMergeSheet: View {
    public let session: Session
    public let project: Project?
    public let worktree: WorktreeInfo?
    private let onMergeCompleted: ((DiffUpdatedPayload?) -> Void)?

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.dismiss) private var dismiss

    @State private var strategy: String = ProtocolConstants.mergeStrategySquash
    @State private var sourceBranch: String = ""
    @State private var targetBranch: String = ""
    @State private var availableBranches: [BranchRef] = []
    @State private var commitMessage: String = ""
    @State private var validationResult: MergeValidationResultDto = MergeValidationResultDto()
    @State private var isMerging: Bool = false
    @State private var isAskingAgent: Bool = false
    @State private var hasMergeConflict: Bool = false
    @State private var conflictDescription: String = ""
    @State private var conflictFiles: [String] = []
    @State private var errorMessage: String = ""
    @State private var validationTask: Task<Void, Never>?

    public init(
        session: Session,
        project: Project?,
        worktree: WorktreeInfo?,
        onMergeCompleted: ((DiffUpdatedPayload?) -> Void)? = nil
    ) {
        self.session = session
        self.project = project
        self.worktree = worktree
        self.onMergeCompleted = onMergeCompleted
    }

    private var hostId: String {
        store.reviewResolveHostId(session.hostId)
    }

    private var resolvedWorktreeId: String {
        let fromWt = worktree?.id.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        return fromWt.isEmpty ? session.worktreeId : fromWt
    }

    private var projectName: String {
        project?.name ?? ""
    }

    private var resolvedSource: String {
        let trimmed = sourceBranch.trimmingCharacters(in: .whitespacesAndNewlines)
        if !trimmed.isEmpty { return trimmed }
        if let wtBranch = worktree?.branch, !wtBranch.isEmpty { return wtBranch }
        return "HEAD"
    }

    private var resolvedTarget: String {
        let trimmed = targetBranch.trimmingCharacters(in: .whitespacesAndNewlines)
        if !trimmed.isEmpty { return trimmed }
        if let base = worktree?.baseBranch, !base.isEmpty { return base }
        if let def = project?.defaultBranch, !def.isEmpty { return def }
        return "main"
    }

    private var localValidationError: String {
        guard strategy == ProtocolConstants.mergeStrategySquash else { return ProtocolConstants.mergeErrNone }
        let trimmed = commitMessage.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.isEmpty { return ProtocolConstants.mergeErrEmpty }
        if trimmed.lowercased().hasPrefix("merge branch") {
            return ProtocolConstants.mergeErrBareMergeTitle
        }
        return ProtocolConstants.mergeErrNone
    }

    private var effectiveValidationError: String {
        if strategy != ProtocolConstants.mergeStrategySquash {
            return ProtocolConstants.mergeErrNone
        }
        if !validationResult.valid && !validationResult.errorCode.isEmpty {
            return validationResult.errorCode
        }
        return localValidationError
    }

    private var canConfirm: Bool {
        !isMerging && !hostId.isEmpty && !resolvedWorktreeId.isEmpty && effectiveValidationError.isEmpty
    }

    public var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: SkeinWidgetTokens.space4) {
                    headerCard
                    strategySelector
                    branchPickers

                    if strategy == ProtocolConstants.mergeStrategySquash {
                        commitMessageEditor
                    }

                    if hasMergeConflict {
                        conflictRecoveryCard
                    }

                    if !errorMessage.isEmpty && !hasMergeConflict {
                        Text(errorMessage)
                            .font(.skein(size: 12, weight: .medium))
                            .foregroundStyle(palette.badgeDeletion)
                            .padding(SkeinWidgetTokens.space3)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .background(
                                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                                    .fill(palette.badgeDeletion.opacity(0.12))
                            )
                    }

                    actionButtons
                }
                .padding(SkeinWidgetTokens.space4)
            }
            .background(palette.background.ignoresSafeArea())
            .navigationTitle(skeinTr(locale, SkeinStr.commit_title, resolvedSource, resolvedTarget))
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
                await initializeSheet()
            }
            .onDisappear {
                validationTask?.cancel()
            }
        }
        .presentationDetents([.large])
        .presentationDragIndicator(.visible)
    }

    // MARK: - Sections

    private var headerCard: some View {
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceTight) {
            Text(skeinTr(locale, SkeinStr.commit_title, resolvedSource, resolvedTarget))
                .font(.skein(size: 17, weight: .semibold))
                .foregroundStyle(palette.text)
            HStack(spacing: SkeinWidgetTokens.spaceTight) {
                Image(systemName: "arrow.triangle.branch")
                    .font(.skein(size: 12, weight: .medium))
                    .foregroundStyle(palette.accent)
                Text("\(resolvedSource) → \(resolvedTarget)")
                    .font(.skeinMono(size: 12, weight: .medium))
                    .foregroundStyle(palette.textMuted)
                    .lineLimit(1)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var strategySelector: some View {
        HStack(spacing: SkeinWidgetTokens.spaceHair) {
            strategyButton(
                id: ProtocolConstants.mergeStrategySquash,
                label: skeinTr(locale, SkeinStr.commit_strategy_squash)
            )
            strategyButton(
                id: ProtocolConstants.mergeStrategyRebaseFf,
                label: skeinTr(locale, SkeinStr.commit_strategy_rebase_ff)
            )
        }
        .padding(3)
        .background(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                .fill(palette.surfaceInset)
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                        .strokeBorder(palette.borderSubtle, lineWidth: SkeinWidgetTokens.borderResting)
                )
        )
    }

    private func strategyButton(id: String, label: String) -> some View {
        let selected = strategy == id
        return Button {
            strategy = id
            scheduleValidation()
        } label: {
            Text(label)
                .font(.skein(size: 13, weight: selected ? .semibold : .medium))
                .foregroundStyle(selected ? palette.text : palette.textMuted)
                .lineLimit(1)
                .minimumScaleFactor(0.85)
                .frame(maxWidth: .infinity, minHeight: 44)
                .background(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                        .fill(selected ? palette.surface : Color.clear)
                )
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    @ViewBuilder
    private var branchPickers: some View {
        if !availableBranches.isEmpty {
            HStack(spacing: SkeinWidgetTokens.space2) {
                Menu {
                    ForEach(availableBranches) { branch in
                        Button(branch.name) {
                            sourceBranch = branch.name
                        }
                    }
                } label: {
                    branchChip(label: resolvedSource, icon: "arrow.up.right.square")
                }

                Image(systemName: "arrow.right")
                    .font(.skein(size: 12, weight: .semibold))
                    .foregroundStyle(palette.textMuted)

                Menu {
                    ForEach(availableBranches) { branch in
                        Button(branch.name) {
                            targetBranch = branch.name
                        }
                    }
                } label: {
                    branchChip(label: resolvedTarget, icon: "arrow.triangle.merge")
                }
            }
        }
    }

    private func branchChip(label: String, icon: String) -> some View {
        HStack(spacing: SkeinWidgetTokens.spaceTight) {
            Image(systemName: icon)
                .font(.skein(size: 11, weight: .medium))
                .foregroundStyle(palette.accent)
            Text(label)
                .font(.skeinMono(size: 12, weight: .medium))
                .foregroundStyle(palette.text)
                .lineLimit(1)
            Image(systemName: "chevron.down")
                .font(.skein(size: 9, weight: .semibold))
                .foregroundStyle(palette.textMuted)
        }
        .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
        .frame(maxWidth: .infinity, minHeight: 44)
        .background(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                .fill(palette.surface)
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                        .strokeBorder(palette.borderControl, lineWidth: SkeinWidgetTokens.borderResting)
                )
        )
        .contentShape(Rectangle())
    }

    private var commitMessageEditor: some View {
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceTight) {
            TextEditor(text: $commitMessage)
                .font(.skeinMono(size: 13, weight: .regular))
                .foregroundStyle(palette.text)
                .scrollContentBackground(.hidden)
                .padding(SkeinWidgetTokens.space2)
                .frame(minHeight: 88, maxHeight: 140)
                .background(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                        .fill(palette.surface)
                        .overlay(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                                .strokeBorder(
                                    effectiveValidationError.isEmpty ? palette.borderControl : palette.badgeDeletion,
                                    lineWidth: effectiveValidationError.isEmpty ? SkeinWidgetTokens.borderResting : 1.5
                                )
                        )
                )
                .overlay(alignment: .topLeading) {
                    if commitMessage.isEmpty {
                        Text(skeinTr(locale, SkeinStr.commit_message_placeholder))
                            .font(.skeinMono(size: 13, weight: .regular))
                            .foregroundStyle(palette.textMuted)
                            .padding(.horizontal, SkeinWidgetTokens.space3)
                            .padding(.vertical, SkeinWidgetTokens.space3)
                            .allowsHitTesting(false)
                    }
                }
                .onChange(of: commitMessage) { _ in
                    scheduleValidation()
                }

            if effectiveValidationError == ProtocolConstants.mergeErrEmpty {
                Text(skeinTr(locale, SkeinStr.commit_validation_empty))
                    .font(.skein(size: 12, weight: .medium))
                    .foregroundStyle(palette.badgeDeletion)
            } else if effectiveValidationError == ProtocolConstants.mergeErrBareMergeTitle {
                Text(skeinTr(locale, SkeinStr.commit_validation_bare_merge))
                    .font(.skein(size: 12, weight: .medium))
                    .foregroundStyle(palette.badgeDeletion)
            }
        }
    }

    private var conflictRecoveryCard: some View {
        let descriptionText = conflictDescription.isEmpty
            ? skeinTr(locale, SkeinStr.err_worktree_conflict, resolvedSource)
            : conflictDescription

        return VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceSnug) {
            HStack(spacing: SkeinWidgetTokens.spaceTight) {
                Image(systemName: "exclamationmark.triangle.fill")
                    .font(.skein(size: 15, weight: .semibold))
                    .foregroundStyle(palette.badgeDeletion)
                Text(skeinTr(locale, SkeinStr.merge_conflict_title, resolvedSource))
                    .font(.skein(size: 14, weight: .semibold))
                    .foregroundStyle(palette.badgeDeletion)
            }

            Text(descriptionText)
                .font(.skein(size: 12.5, weight: .regular))
                .foregroundStyle(palette.text)

            HStack(spacing: SkeinWidgetTokens.spaceTight) {
                Image(systemName: "arrow.triangle.branch")
                    .font(.skein(size: 11, weight: .medium))
                    .foregroundStyle(palette.textMuted)
                Text("\(resolvedSource) → \(resolvedTarget)")
                    .font(.skeinMono(size: 11.5, weight: .medium))
                    .foregroundStyle(palette.textMuted)
                    .lineLimit(1)
            }

            if !conflictFiles.isEmpty {
                Text(skeinTr(locale, SkeinStr.merge_conflict_files_label))
                    .font(.skein(size: 12, weight: .regular))
                    .foregroundStyle(palette.textMuted)

                VStack(spacing: 1) {
                    ForEach(conflictFiles, id: \.self) { file in
                        Text(file)
                            .font(.skeinMono(size: 12, weight: .regular))
                            .foregroundStyle(palette.text)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(.horizontal, SkeinWidgetTokens.space3)
                            .padding(.vertical, SkeinWidgetTokens.space2)
                            .background(palette.surface)
                    }
                }
                .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous))
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                        .strokeBorder(palette.borderSubtle, lineWidth: SkeinWidgetTokens.borderResting)
                )
            }

            HStack(spacing: SkeinWidgetTokens.space2) {
                Button {
                    Task { await askAgentToResolveConflicts() }
                } label: {
                    HStack(spacing: SkeinWidgetTokens.spaceTight) {
                        if isAskingAgent {
                            ProgressView()
                                .controlSize(.small)
                                .tint(palette.primaryButtonColors.foreground)
                        }
                        Text(skeinTr(locale, SkeinStr.merge_conflict_ask_agent))
                            .font(.skein(size: 13, weight: .semibold))
                            .lineLimit(1)
                            .minimumScaleFactor(0.85)
                    }
                    .foregroundStyle(palette.primaryButtonColors.foreground)
                    .frame(maxWidth: .infinity, minHeight: 44)
                    .background(
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                            .fill(palette.primaryButtonColors.background)
                    )
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(isAskingAgent || isMerging)

                Button {
                    hasMergeConflict = false
                    conflictDescription = ""
                    conflictFiles = []
                    errorMessage = ""
                } label: {
                    Text(skeinTr(locale, SkeinStr.merge_conflict_dismiss))
                        .font(.skein(size: 13, weight: .medium))
                        .foregroundStyle(palette.text)
                        .padding(.horizontal, SkeinWidgetTokens.space3)
                        .frame(minWidth: 44, minHeight: 44)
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
                .disabled(isAskingAgent)
            }
        }
        .padding(SkeinWidgetTokens.space3)
        .background(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard, style: .continuous)
                .fill(palette.badgeDeletion.opacity(0.10))
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard, style: .continuous)
                        .strokeBorder(palette.badgeDeletion.opacity(0.45), lineWidth: SkeinWidgetTokens.borderResting)
                )
        )
    }

    private var actionButtons: some View {
        HStack(spacing: SkeinWidgetTokens.spaceSnug) {
            Button {
                dismiss()
            } label: {
                Text(skeinTr(locale, SkeinStr.common_cancel))
                    .font(.skein(size: 14, weight: .medium))
                    .foregroundStyle(palette.text)
                    .frame(maxWidth: .infinity, minHeight: 48)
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
                Task { await executeMerge() }
            } label: {
                HStack(spacing: SkeinWidgetTokens.spaceTight) {
                    if isMerging {
                        ProgressView()
                            .tint(palette.primaryButtonColors.foreground)
                    }
                    Text(skeinTr(locale, isMerging ? SkeinStr.commit_merging : SkeinStr.commit_action_confirm))
                        .font(.skein(size: 14, weight: .semibold))
                        .foregroundStyle(canConfirm ? palette.primaryButtonColors.foreground : palette.textMuted)
                }
                .frame(maxWidth: .infinity, minHeight: 48)
                .background(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                        .fill(canConfirm ? palette.primaryButtonColors.background : palette.surfaceHover)
                )
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(!canConfirm)
        }
    }

    // MARK: - Actions

    private func initializeSheet() async {
        sourceBranch = worktree?.branch ?? ""
        targetBranch = worktree?.baseBranch ?? project?.defaultBranch ?? ""
        commitMessage = Self.defaultSquashCommitMessage(projectName: projectName, sessionTitle: session.title)

        if !hostId.isEmpty && !session.projectId.isEmpty {
            if let branches = try? await store.client.listBranches(hostId: hostId, projectId: session.projectId) {
                availableBranches = branches
                if sourceBranch.isEmpty, let current = branches.first(where: \.current) {
                    sourceBranch = current.name
                }
                if targetBranch.isEmpty, let def = branches.first(where: \.isDefault) {
                    targetBranch = def.name
                }
            }
        }
        await runValidation()
    }

    private func scheduleValidation() {
        validationTask?.cancel()
        validationTask = Task {
            try? await Task.sleep(nanoseconds: 120_000_000)
            guard !Task.isCancelled else { return }
            await runValidation()
        }
    }

    private func runValidation() async {
        guard let result = try? await store.client.validateLinearMerge(
            strategy: strategy,
            commitMessage: commitMessage,
            projectName: projectName,
            sessionTitle: session.title
        ) else {
            return
        }
        validationResult = result
        if commitMessage.isEmpty && !result.defaultTitle.isEmpty {
            commitMessage = result.defaultTitle
        }
    }

    private func executeMerge() async {
        guard canConfirm else { return }
        isMerging = true
        errorMessage = ""
        hasMergeConflict = false
        conflictDescription = ""
        conflictFiles = []
        defer { isMerging = false }

        do {
            let raw = try await store.client.mergeWorktree(
                hostId: hostId,
                projectId: session.projectId,
                worktreeId: resolvedWorktreeId,
                sourceBranch: resolvedSource,
                targetBranch: resolvedTarget,
                strategy: strategy,
                commitMessage: commitMessage.trimmingCharacters(in: .whitespacesAndNewlines)
            )
            let parsedConflicts = extractConflictFiles(from: raw)
            if !parsedConflicts.isEmpty {
                hasMergeConflict = true
                conflictDescription = skeinTr(locale, SkeinStr.err_worktree_conflict, resolvedSource)
                conflictFiles = parsedConflicts
                return
            }
            await store.client.refreshSnapshot(forceFull: false)
            let updatedDiff = try? await store.client.diffWorktree(hostId: hostId, worktreeId: resolvedWorktreeId)
            var noteInfo: [String: Any] = ["worktreeId": resolvedWorktreeId]
            if let updatedDiff {
                noteInfo["diff"] = updatedDiff
            }
            NotificationCenter.default.post(
                name: .skeinReviewDiffUpdated,
                object: nil,
                userInfo: noteInfo
            )
            onMergeCompleted?(updatedDiff)

            let label = strategy == ProtocolConstants.mergeStrategySquash
                ? skeinTr(locale, SkeinStr.commit_strategy_squash)
                : skeinTr(locale, SkeinStr.commit_strategy_rebase_ff)
            store.showToast(title: .key(SkeinStr.commit_applied_toast, [label]), tone: .success)
            dismiss()
        } catch let bridgeError as IosSkeinBridgeError {
            if case .rpc(let code, let message, let args) = bridgeError {
                var parsed = extractConflictFiles(fromArgs: args)
                if parsed.isEmpty {
                    parsed = extractConflictFiles(from: message)
                }
                if code == ProtocolConstants.errWorktreeConflict || !parsed.isEmpty {
                    hasMergeConflict = true
                    conflictDescription = SkeinErrorLocalizer.fromError(bridgeError).resolve(localeTag: locale)
                    conflictFiles = parsed
                    return
                }
            }
            let desc = bridgeError.localizedDescription
            let extracted = extractConflictFiles(from: desc)
            if !extracted.isEmpty || desc.contains(ProtocolConstants.errWorktreeConflict) {
                hasMergeConflict = true
                conflictDescription = SkeinErrorLocalizer.fromError(bridgeError).resolve(localeTag: locale)
                conflictFiles = extracted
            } else {
                errorMessage = SkeinErrorLocalizer.fromError(bridgeError).resolve(localeTag: locale)
            }
        } catch {
            let desc = error.localizedDescription
            let extracted = extractConflictFiles(from: desc)
            if !extracted.isEmpty || desc.contains(ProtocolConstants.errWorktreeConflict) {
                hasMergeConflict = true
                conflictDescription = SkeinErrorLocalizer.fromError(error).resolve(localeTag: locale)
                conflictFiles = extracted
            } else {
                errorMessage = SkeinErrorLocalizer.fromError(error).resolve(localeTag: locale)
            }
        }
    }

    private func askAgentToResolveConflicts() async {
        guard !isAskingAgent else { return }
        guard !hostId.isEmpty else {
            store.showToast(title: .key(SkeinStr.settings_notif_push_status_offline), tone: .danger)
            return
        }
        isAskingAgent = true
        defer { isAskingAgent = false }
        let prompt = buildConflictResolutionPrompt()
        do {
            _ = try await store.client.sendTurnWithDelivery(
                hostId: hostId,
                sessionId: session.id,
                prompt: prompt,
                delivery: ProtocolConstants.deliveryAuto
            )
            dismiss()
        } catch {
            store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
        }
    }

    private func extractConflictFiles(fromArgs args: [String: String]) -> [String] {
        for key in ["conflicted_files", "conflict_files", "conflicts", "files"] {
            if let raw = args[key], !raw.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                let parsed = parseConflictFilesList(raw)
                if !parsed.isEmpty {
                    return parsed
                }
            }
        }
        return []
    }

    private func parseConflictFilesList(_ raw: String) -> [String] {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return [] }

        if trimmed.hasPrefix("["),
           let data = trimmed.data(using: .utf8),
           let parsed = try? JSONSerialization.jsonObject(with: data) as? [Any] {
            let items = parsed.compactMap { elem -> String? in
                let s = (elem as? String) ?? String(describing: elem)
                let clean = s.trimmingCharacters(in: .whitespacesAndNewlines)
                return clean.isEmpty ? nil : clean
            }
            if !items.isEmpty {
                return deduplicatedPreservingOrder(items)
            }
        }

        var body = trimmed
        if (body.hasPrefix("[") && body.hasSuffix("]")) || (body.hasPrefix("(") && body.hasSuffix(")")) {
            body = String(body.dropFirst().dropLast())
        }
        let separators = CharacterSet(charactersIn: ",;\r\n")
        let quoteChars = CharacterSet(charactersIn: "\"'")
        let parts = body
            .components(separatedBy: separators)
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines).trimmingCharacters(in: quoteChars).trimmingCharacters(in: .whitespacesAndNewlines) }
            .filter { !$0.isEmpty }
        return deduplicatedPreservingOrder(parts)
    }

    private func deduplicatedPreservingOrder(_ items: [String]) -> [String] {
        var seen: Set<String> = []
        var out: [String] = []
        for item in items where seen.insert(item).inserted {
            out.append(item)
        }
        return out
    }

    private func extractConflictFiles(from raw: String) -> [String] {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return [] }
        if let start = trimmed.firstIndex(of: "{"),
           let data = String(trimmed[start...]).data(using: .utf8),
           let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] {
            let containers: [[String: Any]] = [
                obj,
                obj["args"] as? [String: Any],
                obj["error_args"] as? [String: Any]
            ].compactMap { $0 }
            for container in containers {
                for key in ["conflicted_files", "conflict_files", "conflicts", "files"] {
                    if let list = container[key] as? [String] {
                        let cleaned = deduplicatedPreservingOrder(list.map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }.filter { !$0.isEmpty })
                        if !cleaned.isEmpty { return cleaned }
                    } else if let str = container[key] as? String {
                        let parsed = parseConflictFilesList(str)
                        if !parsed.isEmpty { return parsed }
                    }
                }
            }
        }
        if let regex = try? NSRegularExpression(pattern: #"conflicts?\s*[:=]\s*\[?([^\]\n]+)\]?"#, options: [.caseInsensitive]),
           let match = regex.firstMatch(in: trimmed, range: NSRange(trimmed.startIndex..<trimmed.endIndex, in: trimmed)),
           let range = Range(match.range(at: 1), in: trimmed) {
            return parseConflictFilesList(String(trimmed[range]))
        }
        return []
    }

    private func buildConflictResolutionPrompt() -> String {
        let cleaned = deduplicatedPreservingOrder(
            conflictFiles.map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }.filter { !$0.isEmpty }
        )
        if cleaned.isEmpty {
            return "Linear merge (\(resolvedSource) -> \(resolvedTarget)) failed due to conflicts. Inspect git status in this worktree, resolve all merge conflicts cleanly without losing intended changes, and run tests to verify."
        }
        let fileList = cleaned.map { "- \($0)" }.joined(separator: "\n")
        return "Linear merge (\(resolvedSource) -> \(resolvedTarget)) failed due to conflicts in the following files:\n\(fileList)\n\nPlease resolve these merge conflicts cleanly in this worktree without losing intended changes and verify with tests."
    }

    private static func defaultSquashCommitMessage(projectName: String, sessionTitle: String) -> String {
        let rawScope = projectName
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .lowercased()
            .replacingOccurrences(of: "[^a-z0-9._-]+", with: "-", options: .regularExpression)
            .trimmingCharacters(in: CharacterSet(charactersIn: "-"))
        let scope = rawScope.isEmpty ? "workspace" : rawScope
        let firstLine = sessionTitle
            .components(separatedBy: .newlines)
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
            .first(where: { !$0.isEmpty }) ?? ""
        let summary = firstLine.isEmpty ? "update changes" : String(firstLine.prefix(72))
        return "feat(\(scope)): \(summary)"
    }
}
