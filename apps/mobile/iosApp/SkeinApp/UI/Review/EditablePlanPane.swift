import Foundation
import SwiftUI

private struct EditablePlanRow: Identifiable, Equatable {
    let uid: UUID
    var step: PlanStep
    var id: UUID { uid }
}

/// Editable session plan checklist using `windowPlanSteps` in read mode and full list in edit mode.
/// Supports status toggling, inline editing, reordering, adding, deleting, saving, and sending revised plans to the agent.
@MainActor
public struct EditablePlanPane: View {
    public let session: Session
    public let project: Project?
    public let worktree: WorktreeInfo?

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    @State private var isEditing: Bool = false
    @State private var windowedSteps: [PlanStep] = []
    @State private var editableRows: [EditablePlanRow] = []
    @State private var newStepTitle: String = ""
    @State private var isSaving: Bool = false

    public init(session: Session, project: Project?, worktree: WorktreeInfo?) {
        self.session = session
        self.project = project
        self.worktree = worktree
    }

    private var hostId: String {
        store.reviewResolveHostId(session.hostId)
    }

    private var snapshotSteps: [PlanStep] {
        store.snapshot.plans[session.id] ?? []
    }

    private var displayedReadSteps: [PlanStep] {
        windowedSteps.isEmpty ? snapshotSteps : windowedSteps
    }

    private var activeStepsForProgress: [PlanStep] {
        isEditing ? editableRows.map(\.step) : snapshotSteps
    }

    private var totalCount: Int { activeStepsForProgress.count }

    private var doneCount: Int {
        activeStepsForProgress.filter { $0.status == ProtocolConstants.planDone }.count
    }

    private var progressFraction: Double {
        guard totalCount > 0 else { return 0 }
        return Double(doneCount) / Double(totalCount)
    }

    private var isDirty: Bool {
        guard isEditing else { return false }
        return editableRows.map(\.step) != snapshotSteps || !newStepTitle.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    private var snapshotSyncKey: String {
        let fingerprint = snapshotSteps.map { "\($0.id):\($0.status):\($0.title)" }.joined(separator: "\u{1F}")
        return "\(session.id)|\(snapshotSteps.count)|\(fingerprint.hashValue)"
    }

    public var body: some View {
        VStack(spacing: 0) {
            progressHeaderCard
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .padding(.vertical, SkeinWidgetTokens.space1)

            if !isEditing && snapshotSteps.isEmpty {
                emptyState
            } else {
                ScrollView {
                    LazyVStack(spacing: isEditing ? SkeinWidgetTokens.spaceTight : 1) {
                        if !isEditing {
                            ForEach(Array(displayedReadSteps.enumerated()), id: \.offset) { idx, step in
                                readStepRow(index: idx, step: step)
                            }
                        } else {
                            ForEach(Array(editableRows.enumerated()), id: \.element.id) { idx, row in
                                editStepRow(index: idx, total: editableRows.count, row: row)
                            }
                            addStepInputRow
                        }
                    }
                    .padding(.horizontal, SkeinWidgetTokens.space3)
                    .padding(.vertical, SkeinWidgetTokens.spaceTight)
                }
            }

            if isEditing {
                editBottomBar
            }
        }
        .background(palette.background)
        .onChange(of: session.id) { _ in
            isEditing = false
            newStepTitle = ""
            syncEditableRowsFromSnapshot()
        }
        .onChange(of: isEditing) { editing in
            if !editing {
                syncEditableRowsIfNotEditing()
            }
        }
        .task(id: snapshotSyncKey) {
            await refreshWindowedSteps()
            syncEditableRowsIfNotEditing()
        }
    }

    // MARK: - Progress Header

    private var progressHeaderCard: some View {
        let summaryText = (totalCount > 0 && doneCount == totalCount)
            ? skeinTr(locale, SkeinStr.plan_tray_all_done, totalCount)
            : skeinTr(locale, SkeinStr.plan_tray_summary, doneCount, totalCount)
        let barColor = (totalCount > 0 && doneCount == totalCount) ? palette.badgeSuccess : palette.accent

        return VStack(spacing: SkeinWidgetTokens.spaceTight) {
            HStack(spacing: SkeinWidgetTokens.space2) {
                Text(summaryText)
                    .font(.skein(size: 13.5, weight: .semibold))
                    .foregroundStyle(palette.text)
                    .lineLimit(1)

                if isDirty {
                    Text(skeinTr(locale, SkeinStr.plan_unsent_badge))
                        .font(.skeinMono(size: 10, weight: .semibold))
                        .foregroundStyle(palette.badgeWarning)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(Capsule().fill(palette.badgeWarning.opacity(0.14)))
                }

                Spacer(minLength: SkeinWidgetTokens.space1)

                Button {
                    withAnimation(SkeinMotion.fast(reduceMotion: reduceMotion)) {
                        if isEditing {
                            syncEditableRowsFromSnapshot()
                            newStepTitle = ""
                            isEditing = false
                        } else {
                            syncEditableRowsFromSnapshot()
                            isEditing = true
                        }
                    }
                } label: {
                    HStack(spacing: SkeinWidgetTokens.space1) {
                        if !isEditing {
                            Image(systemName: "pencil")
                                .font(.skein(size: 11.5, weight: .semibold))
                        }
                        Text(skeinTr(locale, isEditing ? SkeinStr.common_cancel : SkeinStr.plan_edit_btn))
                            .font(.skein(size: 12, weight: .semibold))
                    }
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

            GeometryReader { geo in
                ZStack(alignment: .leading) {
                    Capsule().fill(palette.surfaceInset)
                    Capsule()
                        .fill(barColor)
                        .frame(width: max(0, geo.size.width * progressFraction))
                }
            }
            .frame(height: 5)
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

    // MARK: - Empty State

    private var emptyState: some View {
        VStack(spacing: SkeinWidgetTokens.space3) {
            Image(systemName: "checklist")
                .font(.skein(size: 32, weight: .light))
                .foregroundStyle(palette.textMuted)
            Text(skeinTr(locale, SkeinStr.thread_tab_plan))
                .font(.skein(size: 15, weight: .semibold))
                .foregroundStyle(palette.text)
            Text(skeinTr(locale, SkeinStr.plan_empty_hint))
                .font(.skein(size: 13, weight: .regular))
                .foregroundStyle(palette.textMuted)
                .multilineTextAlignment(.center)
                .padding(.horizontal, SkeinWidgetTokens.space5)
            Button {
                syncEditableRowsFromSnapshot()
                isEditing = true
            } label: {
                Label(skeinTr(locale, SkeinStr.plan_add_step_btn), systemImage: "plus")
                    .font(.skein(size: 13, weight: .semibold))
                    .foregroundStyle(palette.primaryButtonColors.foreground)
                    .padding(.horizontal, SkeinWidgetTokens.space4)
                    .frame(minWidth: 44, minHeight: 44)
                    .background(
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                            .fill(palette.primaryButtonColors.background)
                    )
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    // MARK: - Read Row

    private func readStepRow(index: Int, step: PlanStep) -> some View {
        let vis = statusVisuals(for: step.status)
        let isStruck = (step.status == ProtocolConstants.planDone || step.status == ProtocolConstants.planSkipped)

        return Button {
            guard !isSaving else { return }
            Task { await toggleReadStepStatus(step) }
        } label: {
            HStack(alignment: .top, spacing: SkeinWidgetTokens.spaceSnug) {
                ZStack {
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD, style: .continuous)
                        .fill(vis.color.opacity(0.14))
                    Image(systemName: vis.symbol)
                        .font(.skein(size: 13.5, weight: .semibold))
                        .foregroundStyle(vis.color)
                }
                .frame(width: 26, height: 26)

                VStack(alignment: .leading, spacing: 3) {
                    Text("\(index + 1). \(step.title)")
                        .font(.skein(size: 13.5, weight: .regular))
                        .foregroundStyle(step.status == ProtocolConstants.planSkipped ? palette.textMuted : palette.text)
                        .strikethrough(isStruck, color: palette.textMuted)
                        .multilineTextAlignment(.leading)

                    Text(vis.label)
                        .font(.skeinMono(size: 10, weight: .semibold))
                        .foregroundStyle(vis.color)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 1)
                        .background(Capsule().fill(vis.color.opacity(0.14)))
                }

                Spacer(minLength: SkeinWidgetTokens.space1)
            }
            .padding(.horizontal, SkeinWidgetTokens.space3)
            .padding(.vertical, SkeinWidgetTokens.spaceSnug)
            .frame(minHeight: 48)
            .background(palette.surface)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    // MARK: - Edit Row & Add Row

    private func editStepRow(index: Int, total: Int, row: EditablePlanRow) -> some View {
        let vis = statusVisuals(for: row.step.status)

        return VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceTight) {
            HStack(spacing: SkeinWidgetTokens.space1) {
                Text("#\(index + 1)")
                    .font(.skeinMono(size: 11, weight: .semibold))
                    .foregroundStyle(palette.textMuted)

                Button {
                    if let idx = editableRows.firstIndex(where: { $0.id == row.id }) {
                        editableRows[idx].step.status = nextPlanStatus(editableRows[idx].step.status)
                    }
                } label: {
                    HStack(spacing: 4) {
                        Image(systemName: vis.symbol)
                            .font(.skein(size: 11.5, weight: .semibold))
                        Text(vis.label)
                            .font(.skein(size: 11, weight: .semibold))
                    }
                    .foregroundStyle(vis.color)
                    .padding(.horizontal, SkeinWidgetTokens.space2)
                    .frame(minHeight: 28)
                    .background(Capsule().fill(vis.color.opacity(0.14)))
                    .frame(minWidth: 44, minHeight: 44)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)

                Spacer()

                Button {
                    moveRow(at: index, offset: -1)
                } label: {
                    Image(systemName: "arrow.up")
                        .font(.skein(size: 12, weight: .semibold))
                        .foregroundStyle(index > 0 ? palette.text : palette.textMuted.opacity(0.4))
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(index <= 0)
                .accessibilityLabel(skeinTr(locale, SkeinStr.pty_key_up))

                Button {
                    moveRow(at: index, offset: 1)
                } label: {
                    Image(systemName: "arrow.down")
                        .font(.skein(size: 12, weight: .semibold))
                        .foregroundStyle(index < total - 1 ? palette.text : palette.textMuted.opacity(0.4))
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(index >= total - 1)
                .accessibilityLabel(skeinTr(locale, SkeinStr.pty_key_down))

                Button {
                    editableRows.removeAll { $0.id == row.id }
                } label: {
                    Image(systemName: "trash")
                        .font(.skein(size: 12.5, weight: .medium))
                        .foregroundStyle(palette.badgeDeletion)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(skeinTr(locale, SkeinStr.plan_delete_step_cd))
            }

            TextField(
                "",
                text: Binding(
                    get: {
                        editableRows.first(where: { $0.id == row.id })?.step.title ?? ""
                    },
                    set: { newValue in
                        if let idx = editableRows.firstIndex(where: { $0.id == row.id }) {
                            editableRows[idx].step.title = newValue
                        }
                    }
                ),
                prompt: Text(skeinTr(locale, SkeinStr.plan_add_step_placeholder))
                    .foregroundColor(palette.textMuted),
                axis: .vertical
            )
            .font(.skein(size: 13.5, weight: .regular))
            .foregroundStyle(palette.text)
            .lineLimit(1...3)
            .padding(SkeinWidgetTokens.space2)
            .background(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                    .fill(palette.surfaceInset)
                    .overlay(
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                            .strokeBorder(palette.borderControl, lineWidth: SkeinWidgetTokens.borderResting)
                    )
            )
        }
        .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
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

    private var addStepInputRow: some View {
        HStack(spacing: SkeinWidgetTokens.space2) {
            TextField(
                "",
                text: $newStepTitle,
                prompt: Text(skeinTr(locale, SkeinStr.plan_add_step_placeholder))
                    .foregroundColor(palette.textMuted)
            )
            .font(.skein(size: 13, weight: .regular))
            .foregroundStyle(palette.text)
            .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
            .frame(minHeight: 40)
            .background(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                    .fill(palette.surfaceInset)
                    .overlay(
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                            .strokeBorder(palette.borderControl, lineWidth: SkeinWidgetTokens.borderResting)
                    )
            )
            .onSubmit {
                appendNewStepIfNeeded()
            }

            Button {
                appendNewStepIfNeeded()
            } label: {
                Image(systemName: "plus")
                    .font(.skein(size: 16, weight: .bold))
                    .foregroundStyle(palette.primaryButtonColors.foreground)
                    .frame(width: 44, height: 44)
                    .background(Circle().fill(palette.primaryButtonColors.background))
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(newStepTitle.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            .opacity(newStepTitle.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? 0.45 : 1.0)
            .accessibilityLabel(skeinTr(locale, SkeinStr.plan_add_step_btn))
        }
        .padding(SkeinWidgetTokens.space2)
        .background(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                .fill(palette.surface)
                .overlay(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                        .strokeBorder(palette.borderSubtle, lineWidth: SkeinWidgetTokens.borderResting)
                )
        )
    }

    private var editBottomBar: some View {
        HStack(spacing: SkeinWidgetTokens.space2) {
            Button {
                Task { await savePlan(notifyAgent: false) }
            } label: {
                Text(skeinTr(locale, SkeinStr.common_save))
                    .font(.skein(size: 13.5, weight: .semibold))
                    .foregroundStyle(palette.text)
                    .frame(maxWidth: .infinity, minHeight: 44)
                    .background(
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                            .fill(palette.surfaceHover)
                            .overlay(
                                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                                    .strokeBorder(palette.borderSubtle, lineWidth: SkeinWidgetTokens.borderResting)
                            )
                    )
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(isSaving)

            Button {
                Task { await savePlan(notifyAgent: true) }
            } label: {
                HStack(spacing: SkeinWidgetTokens.spaceTight) {
                    if isSaving {
                        ProgressView()
                            .controlSize(.small)
                            .tint(palette.primaryButtonColors.foreground)
                    } else {
                        Image(systemName: "paperplane.fill")
                            .font(.skein(size: 12, weight: .semibold))
                    }
                    Text(skeinTr(locale, SkeinStr.plan_send_revised_btn))
                        .font(.skein(size: 13, weight: .semibold))
                        .lineLimit(1)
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
            .disabled(isSaving)
        }
        .padding(.horizontal, SkeinWidgetTokens.space3)
        .padding(.vertical, SkeinWidgetTokens.space2)
        .background(palette.surface)
        .overlay(alignment: .top) {
            Rectangle().fill(palette.borderSubtle).frame(height: 0.5)
        }
    }

    // MARK: - Helpers & Actions

    private func statusVisuals(for status: String) -> (label: String, symbol: String, color: Color) {
        switch status {
        case ProtocolConstants.planInProgress:
            return (skeinTr(locale, SkeinStr.plan_status_in_progress), "arrow.triangle.2.circlepath", palette.statusInfo)
        case ProtocolConstants.planDone:
            return (skeinTr(locale, SkeinStr.plan_status_done), "checkmark.circle.fill", palette.badgeSuccess)
        case ProtocolConstants.planSkipped:
            return (skeinTr(locale, SkeinStr.plan_status_skipped), "minus.circle", palette.textMuted)
        case ProtocolConstants.planFailed:
            return (skeinTr(locale, SkeinStr.plan_status_failed), "exclamationmark.circle.fill", palette.badgeDeletion)
        default:
            return (skeinTr(locale, SkeinStr.plan_status_pending), "circle", palette.textMuted)
        }
    }

    private func nextPlanStatus(_ current: String) -> String {
        switch current {
        case ProtocolConstants.planPending: return ProtocolConstants.planInProgress
        case ProtocolConstants.planInProgress: return ProtocolConstants.planDone
        case ProtocolConstants.planDone: return ProtocolConstants.planSkipped
        default: return ProtocolConstants.planPending
        }
    }

    private func syncEditableRowsFromSnapshot() {
        editableRows = snapshotSteps.map { EditablePlanRow(uid: UUID(), step: $0) }
    }

    private func syncEditableRowsIfNotEditing() {
        guard !isEditing else { return }
        syncEditableRowsFromSnapshot()
    }

    private func moveRow(at index: Int, offset: Int) {
        let target = index + offset
        guard editableRows.indices.contains(index), editableRows.indices.contains(target) else { return }
        editableRows.swapAt(index, target)
    }

    private func appendNewStepIfNeeded() {
        let trimmed = newStepTitle.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        let step = PlanStep(
            id: "step-\(UUID().uuidString.prefix(8))",
            title: trimmed,
            status: ProtocolConstants.planPending
        )
        editableRows.append(EditablePlanRow(uid: UUID(), step: step))
        newStepTitle = ""
    }

    private func sanitizedEditedSteps() -> [PlanStep] {
        var out: [PlanStep] = editableRows.compactMap { row in
            let title = row.step.title.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !title.isEmpty else { return nil }
            var copy = row.step
            copy.title = title
            return copy
        }
        let extra = newStepTitle.trimmingCharacters(in: .whitespacesAndNewlines)
        if !extra.isEmpty {
            out.append(PlanStep(
                id: "step-\(UUID().uuidString.prefix(8))",
                title: extra,
                status: ProtocolConstants.planPending
            ))
        }
        return out
    }

    private func refreshWindowedSteps() async {
        let steps = snapshotSteps
        guard !steps.isEmpty else {
            windowedSteps = []
            return
        }
        if let windowed = try? await store.client.windowPlanSteps(steps: steps, maxUnwindowed: 8, windowSize: 5) {
            windowedSteps = windowed
        } else {
            windowedSteps = steps
        }
    }

    private func toggleReadStepStatus(_ target: PlanStep) async {
        guard !hostId.isEmpty else { return }
        isSaving = true
        defer { isSaving = false }
        var updated = snapshotSteps
        if let idx = updated.firstIndex(where: { $0.id == target.id && $0.title == target.title }) {
            updated[idx].status = nextPlanStatus(updated[idx].status)
        } else if let idx = updated.firstIndex(where: { $0.id == target.id }) {
            updated[idx].status = nextPlanStatus(updated[idx].status)
        } else {
            return
        }
        do {
            try await store.client.updatePlan(hostId: hostId, sessionId: session.id, steps: updated)
            await refreshWindowedSteps()
        } catch {
            store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
        }
    }

    private func savePlan(notifyAgent: Bool) async {
        guard !hostId.isEmpty else {
            store.showToast(title: .key(SkeinStr.settings_notif_push_status_offline), tone: .danger)
            return
        }
        let steps = sanitizedEditedSteps()
        isSaving = true
        defer { isSaving = false }
        do {
            try await store.client.updatePlan(
                hostId: hostId,
                sessionId: session.id,
                steps: steps,
                sendToAgent: notifyAgent
            )
            if notifyAgent {
                store.showToast(title: .key(SkeinStr.plan_revised_toast), tone: .success)
            }
            newStepTitle = ""
            isEditing = false
            await refreshWindowedSteps()
        } catch {
            store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
        }
    }
}
