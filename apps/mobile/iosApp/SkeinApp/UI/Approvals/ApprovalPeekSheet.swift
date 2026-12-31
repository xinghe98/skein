import SwiftUI

// MARK: - ApprovalPeekSheet (Quick Cross-Session Modal Peek)

@MainActor
public struct ApprovalPeekSheet: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.dismiss) private var dismiss

    public let approval: ApprovalRequest

    @State private var selectedApprovalId: String?

    public init(approval: ApprovalRequest) {
        self.approval = approval
    }

    private var queue: [ApprovalRequest] {
        let items = store.approvalPeekQueue
        if !items.isEmpty {
            return items
        }
        if let peek = store.approvalPeek {
            return [peek]
        }
        return [approval]
    }

    private var currentIndex: Int {
        let items = queue
        guard !items.isEmpty else { return 0 }
        if let selectedId = selectedApprovalId,
           let idx = items.firstIndex(where: { $0.approvalId == selectedId }) {
            return idx
        }
        if let peekId = store.approvalPeek?.approvalId,
           let idx = items.firstIndex(where: { $0.approvalId == peekId }) {
            return idx
        }
        return 0
    }

    private var activeApproval: ApprovalRequest {
        queue[currentIndex]
    }

    private var owningSessionTitle: String {
        let raw = store.snapshot.sessions[activeApproval.sessionId]?.title
            .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        return raw.isEmpty ? activeApproval.sessionId : raw
    }

    public var body: some View {
        let items = queue
        let index = currentIndex
        let current = activeApproval

        VStack(spacing: 0) {
            // Header bar with counter & Prev / Next
            HStack(spacing: SkeinWidgetTokens.space2) {
                Text(skeinTr(locale, SkeinStr.approval_peek_title))
                    .font(.skein(size: 17, weight: .semibold))
                    .foregroundStyle(palette.text)
                    .lineLimit(1)

                Text(skeinTr(locale, SkeinStr.approval_peek_counter, index + 1, items.count))
                    .font(.skeinMono(size: 12, weight: .semibold))
                    .foregroundStyle(palette.badgeWarning)
                    .padding(.horizontal, SkeinWidgetTokens.space2)
                    .padding(.vertical, 3)
                    .background(palette.badgeWarning.opacity(0.14), in: Capsule())

                Spacer()

                if items.count > 1 {
                    HStack(spacing: 2) {
                        Button {
                            let prevIdx = (index - 1 + items.count) % items.count
                            let prevItem = items[prevIdx]
                            selectedApprovalId = prevItem.approvalId
                            store.approvalPeek = prevItem
                        } label: {
                            Image(systemName: "chevron.left")
                                .font(.system(size: 15, weight: .semibold))
                                .foregroundStyle(palette.text)
                                .frame(width: 44, height: 44)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(skeinTr(locale, SkeinStr.approval_peek_prev))

                        Button {
                            let nextIdx = (index + 1) % items.count
                            let nextItem = items[nextIdx]
                            selectedApprovalId = nextItem.approvalId
                            store.approvalPeek = nextItem
                        } label: {
                            Image(systemName: "chevron.right")
                                .font(.system(size: 15, weight: .semibold))
                                .foregroundStyle(palette.text)
                                .frame(width: 44, height: 44)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityLabel(skeinTr(locale, SkeinStr.approval_peek_next))
                    }
                }
            }
            .padding(.horizontal, SkeinWidgetTokens.space4)
            .padding(.top, SkeinWidgetTokens.space3)
            .padding(.bottom, SkeinWidgetTokens.space2)

            // Owning session strip + Open Session jump
            HStack(spacing: SkeinWidgetTokens.space2) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(owningSessionTitle)
                        .font(.skein(size: 14, weight: .semibold))
                        .foregroundStyle(palette.text)
                        .lineLimit(1)
                    if let createdMs = parseIsoTimestampMs(current.createdAt) {
                        TimelineView(.periodic(from: .now, by: 5)) { ctx in
                            let nowMs = Int64(ctx.date.timeIntervalSince1970 * 1000)
                            let compact = formatElapsedCompactMs(nowMs - createdMs, locale: locale)
                            Text(skeinTr(locale, SkeinStr.approval_waiting_elapsed, compact))
                                .font(.skeinMono(size: 11))
                                .foregroundStyle(palette.textMuted)
                        }
                    }
                }
                Spacer()
                Button {
                    closePeek()
                    store.openThread(current.sessionId)
                } label: {
                    Text(skeinTr(locale, SkeinStr.approval_peek_open_session))
                        .font(.skein(size: 13, weight: .semibold))
                        .foregroundStyle(palette.text)
                        .padding(.horizontal, SkeinWidgetTokens.space3)
                        .frame(minWidth: 44, minHeight: 44)
                        .background(palette.surface, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        .overlay(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                                .strokeBorder(palette.borderControl, lineWidth: 0.75)
                        )
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
            .padding(.horizontal, SkeinWidgetTokens.space3)
            .padding(.vertical, SkeinWidgetTokens.space2)
            .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
            .padding(.horizontal, SkeinWidgetTokens.space4)

            // Scrollable Approval Card
            ScrollView {
                ApprovalCardView(approval: current, compact: true)
                    .id(current.approvalId)
                    .padding(.horizontal, SkeinWidgetTokens.space4)
                    .padding(.vertical, SkeinWidgetTokens.space3)
            }

            // Footer: Defer + Close
            HStack(spacing: SkeinWidgetTokens.space2) {
                Button {
                    deferCurrent(current)
                } label: {
                    Text(skeinTr(locale, SkeinStr.approval_peek_defer))
                        .font(.skein(size: 13.5, weight: .medium))
                        .foregroundStyle(palette.text)
                        .padding(.horizontal, SkeinWidgetTokens.space4)
                        .frame(minWidth: 44, minHeight: 44)
                        .background(palette.surface, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        .overlay(
                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                                .strokeBorder(palette.borderControl, lineWidth: 0.75)
                        )
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)

                Spacer()

                Button {
                    closePeek()
                } label: {
                    Text(skeinTr(locale, SkeinStr.common_close))
                        .font(.skein(size: 13.5, weight: .medium))
                        .foregroundStyle(palette.textMuted)
                        .padding(.horizontal, SkeinWidgetTokens.space4)
                        .frame(minWidth: 44, minHeight: 44)
                        .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
            .padding(.horizontal, SkeinWidgetTokens.space4)
            .padding(.vertical, SkeinWidgetTokens.space3)
        }
        .background(palette.background.ignoresSafeArea())
        .presentationDetents([.large])
        .onAppear {
            selectedApprovalId = store.approvalPeek?.approvalId ?? approval.approvalId
        }
        .onChange(of: store.approvalPeek?.approvalId) { nextId in
            selectedApprovalId = nextId
            if nextId == nil {
                dismiss()
            }
        }
        .onChange(of: store.approvalPeekQueue.map(\.approvalId)) { ids in
            if ids.isEmpty && store.approvalPeek == nil {
                closePeek()
            } else if let selectedId = selectedApprovalId, !ids.contains(selectedId) {
                if let next = store.approvalPeek ?? store.approvalPeekQueue.first {
                    selectedApprovalId = next.approvalId
                    store.approvalPeek = next
                } else {
                    closePeek()
                }
            }
        }
    }

    private func deferCurrent(_ item: ApprovalRequest) {
        store.approvalPeek = item
        store.deferCurrentApprovalPeek()
        selectedApprovalId = store.approvalPeek?.approvalId
        if store.approvalPeek == nil {
            dismiss()
        }
    }

    private func closePeek() {
        store.dismissApprovalPeek()
        dismiss()
    }
}
