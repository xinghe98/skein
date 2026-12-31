import Foundation
import SwiftUI
import UIKit

// MARK: - Subagent Collaboration Helpers

public func resolveCollabPhase(_ item: ActivityItem) -> String {
    let raw = (item.collab?.phase ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    if !raw.isEmpty { return raw }
    switch item.status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
    case "failed", "error", "cancelled", "canceled": return ProtocolConstants.collabPhaseFailed
    case "completed", "done", "succeeded": return ProtocolConstants.collabPhaseReported
    case "pending": return ProtocolConstants.collabPhasePending
    default: return ProtocolConstants.collabPhaseWorking
    }
}

public func resolveCollabDisplayName(_ item: ActivityItem, locale: String, fallbackOrdinal: Int) -> String {
    let ord = (item.collab?.ordinal ?? 0) > 0 ? item.collab!.ordinal : max(fallbackOrdinal, 1)
    if let collab = item.collab {
        let name = collab.displayName.trimmingCharacters(in: .whitespacesAndNewlines)
        if !name.isEmpty && collab.nameSource != "description" && !name.lowercased().contains("invoke_subagent") {
            return name
        }
        switch collab.typeCode.lowercased() {
        case "research": return skeinTr(locale, SkeinStr.collab_type_research)
        case "image": return skeinTr(locale, SkeinStr.collab_type_image)
        case "reviewer": return skeinTr(locale, SkeinStr.collab_type_reviewer)
        case "custom":
            let raw = collab.typeRaw.trimmingCharacters(in: .whitespacesAndNewlines)
            if !raw.isEmpty { return raw }
        default: break
        }
        return skeinTr(locale, SkeinStr.collab_unnamed, ord)
    }
    let fallback = item.title.trimmingCharacters(in: .whitespacesAndNewlines)
    if !fallback.isEmpty && !fallback.lowercased().contains("invoke_subagent") {
        return fallback
    }
    return skeinTr(locale, SkeinStr.collab_unnamed, ord)
}

public func resolveCollabMonogram(_ item: ActivityItem, fallbackOrdinal: Int) -> String {
    let raw = (item.collab?.monogram ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
    if !raw.isEmpty { return raw }
    let ord = (item.collab?.ordinal ?? 0) > 0 ? item.collab!.ordinal : max(fallbackOrdinal, 1)
    return "#\(ord)"
}

public func resolveCollabSummary(_ item: ActivityItem, displayName: String) -> String {
    let candidates: [String] = [
        item.collab?.summary ?? "",
        item.summary.components(separatedBy: .newlines).first ?? "",
        item.collab?.briefSections.first(where: { $0.kind != "rules" && !$0.body.isEmpty })?.body ?? "",
        item.collab?.brief ?? ""
    ]
    for raw in candidates {
        let first = raw.components(separatedBy: .newlines)
            .first(where: { !$0.trimmingCharacters(in: .whitespaces).isEmpty })?
            .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if first.isEmpty { continue }
        if first.caseInsensitiveCompare(displayName) == .orderedSame { continue }
        if first.count > 120 {
            return String(first.prefix(119)).trimmingCharacters(in: .whitespaces) + "…"
        }
        return first
    }
    return ""
}

private let collabRuleBulletRegex: NSRegularExpression? = try? NSRegularExpression(
    pattern: #"^\s*(?:[-*+•]|\d+[.)])\s+\S"#
)

public func countCollabRuleItems(_ rulesSections: [CollabBriefSection]) -> Int {
    guard !rulesSections.isEmpty else { return 0 }
    var bullets = 0
    for sec in rulesSections {
        for rawLine in sec.body.split(separator: "\n", omittingEmptySubsequences: false) {
            let line = String(rawLine)
            let range = NSRange(line.startIndex..., in: line)
            if collabRuleBulletRegex?.firstMatch(in: line, range: range) != nil {
                bullets += 1
            }
        }
    }
    return bullets > 0 ? bullets : rulesSections.count
}

public func resolveCollabMetaTags(_ collab: SubagentCollabItem?, locale: String) -> [String] {
    guard let collab else { return [] }
    var highSignal: [String] = []
    var baseline: [String] = []

    switch collab.workspaceCode.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
    case "branch": highSignal.append(skeinTr(locale, SkeinStr.collab_ws_branch))
    case "copy": highSignal.append(skeinTr(locale, SkeinStr.collab_ws_copy))
    case "shared": baseline.append(skeinTr(locale, SkeinStr.collab_ws_shared))
    default: break
    }
    switch collab.typeCode.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
    case "research": highSignal.append(skeinTr(locale, SkeinStr.collab_type_research))
    case "image": highSignal.append(skeinTr(locale, SkeinStr.collab_type_image))
    case "reviewer": highSignal.append(skeinTr(locale, SkeinStr.collab_type_reviewer))
    case "custom":
        let raw = collab.typeRaw.trimmingCharacters(in: .whitespacesAndNewlines)
        if !raw.isEmpty { highSignal.append(raw) }
    case "generalist": baseline.append(skeinTr(locale, SkeinStr.collab_type_generalist))
    default: break
    }
    switch collab.modelCode.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
    case "pro": highSignal.append("Pro")
    case "flash": highSignal.append("Flash")
    case "flash_lite": highSignal.append("Flash Lite")
    case "custom":
        let raw = collab.modelRaw.trimmingCharacters(in: .whitespacesAndNewlines)
        if !raw.isEmpty { highSignal.append(raw) }
    case "same": baseline.append(skeinTr(locale, SkeinStr.collab_model_same))
    default: break
    }

    var seen = Set<String>()
    var ordered: [String] = []
    for tag in highSignal + baseline where !tag.isEmpty {
        if seen.insert(tag).inserted {
            ordered.append(tag)
        }
    }
    return ordered
}

public func formatCollabTranscript(_ item: ActivityItem, locale: String, fallbackOrdinal: Int) -> String {
    let lead = skeinTr(locale, SkeinStr.collab_lead_name)
    let name = resolveCollabDisplayName(item, locale: locale, fallbackOrdinal: fallbackOrdinal)
    var sections: [String] = []
    let assignedVerb = skeinTr(locale, SkeinStr.collab_verb_assigned, name)
    if let brief = item.collab?.brief, !brief.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
        sections.append("\(lead) \(assignedVerb):\n\(brief.trimmingCharacters(in: .whitespacesAndNewlines))")
    } else {
        let sum = resolveCollabSummary(item, displayName: name)
        sections.append(sum.isEmpty ? "\(lead) \(assignedVerb)" : "\(lead) \(assignedVerb):\n\(sum)")
    }
    for fu in item.collab?.followUps ?? [] where !fu.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
        let fuVerb = skeinTr(locale, SkeinStr.collab_verb_followup)
        sections.append("\(lead) \(fuVerb):\n\(fu.text.trimmingCharacters(in: .whitespacesAndNewlines))")
    }
    let handoff = (item.collab?.handoff ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
    let fallbackOutput = item.output.trimmingCharacters(in: .whitespacesAndNewlines)
    if !handoff.isEmpty {
        sections.append("\(name):\n\(handoff)")
    } else if !fallbackOutput.isEmpty {
        sections.append("\(name):\n\(fallbackOutput)")
    }
    return sections.joined(separator: "\n\n")
}

// MARK: - SubagentCollabCardsView (Responsive Colleague Cards + Live Ledger Sheet)

private struct CollabContainerWidthKey: PreferenceKey {
    static let defaultValue: CGFloat = 0
    static func reduce(value: inout CGFloat, nextValue: () -> CGFloat) {
        let next = nextValue()
        if next > 0 { value = next }
    }
}

private struct SelectedCollabLedgerTarget: Equatable {
    let id: String
    let ordinal: Int
    let fallbackItem: ActivityItem
}

@MainActor
public struct SubagentCollabCardsView: View {
    public let items: [ActivityItem]
    public let turnActive: Bool
    public let hostId: String
    public let projectId: String
    public let worktreeId: String
    public let onOpenChildSession: ((String) -> Void)?

    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    @State private var showAll = false
    @State private var containerWidth: CGFloat = 0
    @State private var selectedLedgerTarget: SelectedCollabLedgerTarget?

    private static let phoneMinPairWidth: CGFloat = 300
    private static let tabletMinWidth: CGFloat = 600
    private static let phoneInitialCap = 4
    private static let tabletInitialCap = 6

    public init(
        items: [ActivityItem],
        turnActive: Bool = false,
        hostId: String = "",
        projectId: String = "",
        worktreeId: String = "",
        onOpenChildSession: ((String) -> Void)? = nil
    ) {
        self.items = items
        self.turnActive = turnActive
        self.hostId = hostId
        self.projectId = projectId
        self.worktreeId = worktreeId
        self.onOpenChildSession = onOpenChildSession
    }

    public var body: some View {
        if !items.isEmpty {
            let forceStacked = dynamicTypeSize.isAccessibilitySize ||
                (containerWidth > 0 && containerWidth < Self.phoneMinPairWidth)
            let isTablet = !forceStacked && containerWidth >= Self.tabletMinWidth
            let initialCap = isTablet ? Self.tabletInitialCap : Self.phoneInitialCap
            let visible = (showAll || items.count <= initialCap) ? items : Array(items.prefix(initialCap))
            let hiddenCount = max(0, items.count - visible.count)

            VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceTight) {
                if forceStacked || visible.count == 1 {
                    ForEach(Array(visible.enumerated()), id: \.element.id) { idx, item in
                        ColleagueCardTile(
                            item: item,
                            ordinal: idx + 1,
                            toneIndex: item.collab?.toneIndex ?? idx,
                            turnActive: turnActive,
                            onTap: {
                                selectedLedgerTarget = SelectedCollabLedgerTarget(
                                    id: item.id,
                                    ordinal: idx + 1,
                                    fallbackItem: item
                                )
                            }
                        )
                    }
                } else {
                    let columns = (isTablet && visible.count >= 3) ? 3 : 2
                    let rows = stride(from: 0, to: visible.count, by: columns).map { start -> [Int] in
                        let end = min(start + columns, visible.count)
                        return Array(start..<end)
                    }
                    ForEach(Array(rows.enumerated()), id: \.offset) { _, indices in
                        HStack(alignment: .top, spacing: SkeinWidgetTokens.spaceTight) {
                            ForEach(indices, id: \.self) { idx in
                                let item = visible[idx]
                                ColleagueCardTile(
                                    item: item,
                                    ordinal: idx + 1,
                                    toneIndex: item.collab?.toneIndex ?? idx,
                                    turnActive: turnActive,
                                    onTap: {
                                        selectedLedgerTarget = SelectedCollabLedgerTarget(
                                            id: item.id,
                                            ordinal: idx + 1,
                                            fallbackItem: item
                                        )
                                    }
                                )
                            }
                        }
                    }
                }

                if hiddenCount > 0 || (showAll && items.count > initialCap) {
                    Button {
                        showAll.toggle()
                    } label: {
                        Text(
                            showAll
                                ? skeinTr(locale, SkeinStr.collab_less)
                                : (hiddenCount == 1
                                    ? skeinTr(locale, SkeinStr.collab_more_one)
                                    : skeinTr(locale, SkeinStr.collab_more, hiddenCount))
                        )
                        .font(.skein(size: 11.5, weight: .medium))
                        .foregroundStyle(palette.accent)
                        .padding(.horizontal, 4)
                        .frame(minWidth: 44, minHeight: 44)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }
            .background(
                GeometryReader { geo in
                    Color.clear.preference(key: CollabContainerWidthKey.self, value: geo.size.width)
                }
            )
            .onPreferenceChange(CollabContainerWidthKey.self) { width in
                if width > 0 && abs(width - containerWidth) > 0.5 {
                    containerWidth = width
                }
            }
            .sheet(isPresented: Binding(
                get: { selectedLedgerTarget != nil },
                set: { if !$0 { selectedLedgerTarget = nil } }
            )) {
                if let target = selectedLedgerTarget {
                    let liveIdx = items.firstIndex(where: { $0.id == target.id })
                    let liveItem = liveIdx.map { items[$0] } ?? target.fallbackItem
                    let liveOrdinal = liveIdx.map { $0 + 1 } ?? target.ordinal
                    ColleagueLedgerSheet(
                        item: liveItem,
                        ordinal: liveOrdinal,
                        toneIndex: liveItem.collab?.toneIndex ?? (liveOrdinal - 1),
                        turnActive: turnActive,
                        hostId: hostId,
                        projectId: projectId,
                        worktreeId: worktreeId,
                        onOpenChildSession: onOpenChildSession
                    )
                }
            }
        }
    }
}

@MainActor
private struct ColleagueCardTile: View {
    let item: ActivityItem
    let ordinal: Int
    let toneIndex: Int
    let turnActive: Bool
    let onTap: () -> Void

    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    private var toneColor: Color {
        palette.colleagueColor(index: toneIndex)
    }

    private var phase: String {
        resolveCollabPhase(item)
    }

    private var isLive: Bool {
        if phase == ProtocolConstants.collabPhaseFailed ||
            phase == ProtocolConstants.collabPhaseReported ||
            phase == ProtocolConstants.collabPhasePending {
            return false
        }
        return phase == ProtocolConstants.collabPhaseWorking ||
            item.active ||
            (phase == ProtocolConstants.collabPhaseDispatched && turnActive)
    }

    private var phaseLabelKey: String {
        switch phase {
        case ProtocolConstants.collabPhasePending: return SkeinStr.collab_phase_pending
        case ProtocolConstants.collabPhaseFailed: return SkeinStr.collab_phase_failed
        case ProtocolConstants.collabPhaseReported: return SkeinStr.collab_phase_reported
        case ProtocolConstants.collabPhaseDispatched:
            return isLive ? SkeinStr.collab_phase_working : SkeinStr.collab_phase_dispatched
        default: return SkeinStr.collab_phase_working
        }
    }

    private var phaseColor: Color {
        switch phase {
        case ProtocolConstants.collabPhaseFailed: return palette.badgeDeletion
        case ProtocolConstants.collabPhaseReported: return palette.badgeSuccess
        case ProtocolConstants.collabPhasePending: return palette.textMuted
        default: return toneColor
        }
    }

    var body: some View {
        let name = resolveCollabDisplayName(item, locale: locale, fallbackOrdinal: ordinal)
        let monogram = resolveCollabMonogram(item, fallbackOrdinal: ordinal)
        let summary = resolveCollabSummary(item, displayName: name)
        let tags = resolveCollabMetaTags(item.collab, locale: locale)

        Button(action: onTap) {
            VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceTight) {
                HStack(spacing: SkeinWidgetTokens.spaceTight) {
                    Text(monogram)
                        .font(.skeinMono(size: 10.5, weight: .bold))
                        .foregroundStyle(toneColor)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 3)
                        .background(toneColor.opacity(0.16))
                        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusSM))

                    Text(name)
                        .font(.skein(size: 12.5, weight: .semibold))
                        .foregroundStyle(palette.text)
                        .lineLimit(1)

                    Spacer(minLength: 2)

                    if isLive {
                        ProgressView()
                            .scaleEffect(0.6)
                            .tint(toneColor)
                    } else {
                        Circle()
                            .fill(phaseColor)
                            .frame(width: 7, height: 7)
                    }
                }

                if !summary.isEmpty {
                    Text(summary)
                        .font(.skein(size: 11.5))
                        .foregroundStyle(palette.textMuted)
                        .lineLimit(2)
                        .multilineTextAlignment(.leading)
                }

                HStack(spacing: 4) {
                    Text(skeinTr(locale, phaseLabelKey))
                        .font(.skein(size: 10.5, weight: .medium))
                        .foregroundStyle(phaseColor)
                    if let firstTag = tags.first {
                        Text("· \(firstTag)")
                            .font(.skein(size: 10.5))
                            .foregroundStyle(palette.textMuted)
                            .lineLimit(1)
                    }
                    Spacer(minLength: 0)
                    if item.durationMs > 0 {
                        Text(formatActivityDuration(item.durationMs))
                            .font(.skeinMono(size: 10))
                            .monospacedDigit()
                            .foregroundStyle(palette.textMuted)
                    }
                }
            }
            .padding(SkeinWidgetTokens.spaceSnug)
            .frame(maxWidth: .infinity, minHeight: 72, alignment: .topLeading)
            .background(palette.surface)
            .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
            .overlay(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                    .strokeBorder(toneColor.opacity(0.32), lineWidth: 1)
            )
            .overlay(alignment: .top) {
                RoundedRectangle(cornerRadius: 2)
                    .fill(toneColor)
                    .frame(height: 2.5)
                    .padding(.horizontal, 10)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

// MARK: - ColleagueLedgerSheet

@MainActor
public struct ColleagueLedgerSheet: View {
    public let item: ActivityItem
    public let ordinal: Int
    public let toneIndex: Int
    public let turnActive: Bool
    public let hostId: String
    public let projectId: String
    public let worktreeId: String
    public let onOpenChildSession: ((String) -> Void)?

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.dismiss) private var dismiss
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @State private var showRules = false
    @State private var showRaw = false

    public init(
        item: ActivityItem,
        ordinal: Int,
        toneIndex: Int,
        turnActive: Bool,
        hostId: String = "",
        projectId: String = "",
        worktreeId: String = "",
        onOpenChildSession: ((String) -> Void)? = nil
    ) {
        self.item = item
        self.ordinal = ordinal
        self.toneIndex = toneIndex
        self.turnActive = turnActive
        self.hostId = hostId
        self.projectId = projectId
        self.worktreeId = worktreeId
        self.onOpenChildSession = onOpenChildSession
    }

    private var toneColor: Color {
        palette.colleagueColor(index: toneIndex)
    }

    public var body: some View {
        let name = resolveCollabDisplayName(item, locale: locale, fallbackOrdinal: ordinal)
        let monogram = resolveCollabMonogram(item, fallbackOrdinal: ordinal)
        let tags = resolveCollabMetaTags(item.collab, locale: locale)
        let childId = (item.collab?.childSessionId ?? "").trimmingCharacters(in: .whitespacesAndNewlines)

        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: SkeinWidgetTokens.space3) {
                    // Header Card
                    HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                        Text(monogram)
                            .font(.skeinMono(size: 14, weight: .bold))
                            .foregroundStyle(toneColor)
                            .frame(width: 40, height: 40)
                            .background(toneColor.opacity(0.16))
                            .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        VStack(alignment: .leading, spacing: 2) {
                            Text(name)
                                .font(.skein(size: 16, weight: .semibold))
                                .foregroundStyle(palette.text)
                            if !tags.isEmpty {
                                Text(tags.joined(separator: " · "))
                                    .font(.skein(size: 12))
                                    .foregroundStyle(palette.textMuted)
                            }
                        }
                        Spacer()
                        if let harness = item.collab?.harness, !harness.isEmpty {
                            BrandLogoView(brandId: resolveHarnessBrandId(harness), size: 20)
                        }
                    }
                    .padding(SkeinWidgetTokens.space3)
                    .background(palette.surface)
                    .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL))
                    .overlay(
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL)
                            .strokeBorder(toneColor.opacity(0.35), lineWidth: 1)
                    )

                    // Action Buttons
                    HStack(spacing: SkeinWidgetTokens.space2) {
                        if !childId.isEmpty, let onOpen = onOpenChildSession {
                            Button {
                                dismiss()
                                onOpen(childId)
                            } label: {
                                Label(skeinTr(locale, SkeinStr.peer_jump_to_thread), systemImage: "arrow.up.right.square")
                                    .font(.skein(size: 13, weight: .semibold))
                                    .foregroundStyle(palette.primaryButtonColors.foreground)
                                    .padding(.horizontal, SkeinWidgetTokens.space3)
                                    .frame(maxWidth: .infinity, minHeight: 44)
                                    .background(palette.primaryButtonColors.background)
                                    .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                                    .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                        }

                        Button {
                            let transcript = formatCollabTranscript(item, locale: locale, fallbackOrdinal: ordinal)
                            UIPasteboard.general.string = transcript
                            store.showToast(title: .key(SkeinStr.common_copied), tone: .success)
                        } label: {
                            Label(skeinTr(locale, SkeinStr.collab_copy_transcript), systemImage: "doc.on.doc")
                                .font(.skein(size: 13, weight: .medium))
                                .foregroundStyle(palette.text)
                                .padding(.horizontal, SkeinWidgetTokens.space3)
                                .frame(maxWidth: .infinity, minHeight: 44)
                                .background(palette.surface)
                                .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                                .overlay(
                                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                                        .strokeBorder(palette.borderSubtle, lineWidth: 1)
                                )
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }

                    // Telemetry Chips
                    if let m = item.collab?.metrics {
                        ScrollView(.horizontal, showsIndicators: false) {
                            HStack(spacing: SkeinWidgetTokens.spaceTight) {
                                if m.inputTokens > 0 {
                                    telemetryChip(skeinTr(locale, SkeinStr.collab_telemetry_in, formatCompactTokens(m.inputTokens, localeTag: locale)))
                                }
                                if m.outputTokens > 0 {
                                    telemetryChip(skeinTr(locale, SkeinStr.collab_telemetry_out, formatCompactTokens(m.outputTokens, localeTag: locale)))
                                }
                                if m.cachedTokens > 0 {
                                    telemetryChip(skeinTr(locale, SkeinStr.collab_telemetry_cached, formatCompactTokens(m.cachedTokens, localeTag: locale)))
                                }
                                if m.reasoningTokens > 0 {
                                    telemetryChip(skeinTr(locale, SkeinStr.collab_telemetry_reasoning, formatCompactTokens(m.reasoningTokens, localeTag: locale)))
                                }
                                if m.ttftMs > 0 {
                                    telemetryChip(skeinTr(locale, SkeinStr.collab_telemetry_ttft, formatActivityDuration(m.ttftMs)))
                                }
                                if m.durationMs > 0 {
                                    telemetryChip(formatActivityDuration(m.durationMs))
                                }
                                if m.costUsd > 0 {
                                    telemetryChip(formatCompactCostUsd(m.costUsd))
                                }
                                if item.collab?.ephemeral == true {
                                    telemetryChip(skeinTr(locale, SkeinStr.collab_telemetry_ephemeral))
                                }
                            }
                        }
                    }

                    // Lead Assignment Brief
                    if let collab = item.collab {
                        let normalSections = collab.briefSections.filter { $0.kind != "rules" && !$0.body.isEmpty }
                        let rulesSections = collab.briefSections.filter { $0.kind == "rules" && !$0.body.isEmpty }

                        if !normalSections.isEmpty {
                            ForEach(Array(normalSections.enumerated()), id: \.offset) { _, sec in
                                ledgerSection(title: sec.heading.isEmpty ? skeinTr(locale, SkeinStr.collab_section_context) : sec.heading) {
                                    MarkdownRendererView(
                                        markdown: sec.body,
                                        hostId: hostId,
                                        projectId: projectId,
                                        worktreeId: worktreeId,
                                        fontSize: 13.5,
                                        compact: true
                                    )
                                }
                            }
                        } else if !collab.brief.isEmpty {
                            ledgerSection(title: skeinTr(locale, SkeinStr.collab_lead_name)) {
                                MarkdownRendererView(
                                    markdown: collab.brief,
                                    hostId: hostId,
                                    projectId: projectId,
                                    worktreeId: worktreeId,
                                    fontSize: 13.5,
                                    compact: true
                                )
                            }
                        }

                        if !rulesSections.isEmpty {
                            let ruleCount = countCollabRuleItems(rulesSections)
                            DisclosureGroup(
                                isExpanded: $showRules,
                                content: {
                                    VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                                        ForEach(Array(rulesSections.enumerated()), id: \.offset) { _, sec in
                                            MarkdownRendererView(markdown: sec.body, fontSize: 12.5, compact: true)
                                        }
                                    }
                                    .padding(.top, SkeinWidgetTokens.space1)
                                },
                                label: {
                                    Text(skeinTr(locale, SkeinStr.collab_rules_fold, ruleCount))
                                        .font(.skein(size: 12.5, weight: .semibold))
                                        .foregroundStyle(palette.textMuted)
                                        .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                                        .contentShape(Rectangle())
                                }
                            )
                            .padding(SkeinWidgetTokens.space3)
                            .background(palette.surfaceInset)
                            .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        }

                        // Sub-tasks
                        if !collab.subTasks.isEmpty {
                            ledgerSection(title: skeinTr(locale, SkeinStr.collab_subtasks_header, collab.subTasks.count)) {
                                VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceTight) {
                                    ForEach(Array(collab.subTasks.enumerated()), id: \.offset) { _, st in
                                        VStack(alignment: .leading, spacing: 2) {
                                            Text(st.name + (st.agent.isEmpty ? "" : " (\(st.agent))"))
                                                .font(.skein(size: 12.5, weight: .semibold))
                                                .foregroundStyle(palette.text)
                                            if !st.task.isEmpty {
                                                Text(st.task)
                                                    .font(.skein(size: 12))
                                                    .foregroundStyle(palette.textMuted)
                                            }
                                        }
                                    }
                                }
                            }
                        }

                        // Follow-ups
                        forEachFollowUps(collab.followUps)

                        // Handoff / Output
                        let handoff = collab.handoff.trimmingCharacters(in: .whitespacesAndNewlines)
                        let updatesText = collab.updates.map(\.text).filter { !$0.isEmpty }.joined(separator: "\n")
                        let bodyMarkdown = !handoff.isEmpty ? handoff : (!updatesText.isEmpty ? updatesText : item.output)
                        if !bodyMarkdown.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                            ledgerSection(title: skeinTr(locale, SkeinStr.collab_section_deliverable)) {
                                MarkdownRendererView(
                                    markdown: bodyMarkdown,
                                    hostId: hostId,
                                    projectId: projectId,
                                    worktreeId: worktreeId,
                                    fontSize: 13.5,
                                    compact: true
                                )
                            }
                        }
                    } else if !item.output.isEmpty {
                        ledgerSection(title: skeinTr(locale, SkeinStr.timeline_activity_detail_output)) {
                            Text(item.output)
                                .font(.skeinMono(size: 12))
                                .foregroundStyle(palette.text)
                                .textSelection(.enabled)
                        }
                    }

                    // Raw toggle
                    if !item.inputText.isEmpty {
                        Button {
                            showRaw.toggle()
                        } label: {
                            Text(skeinTr(locale, showRaw ? SkeinStr.collab_raw_hide : SkeinStr.collab_raw_toggle))
                                .font(.skein(size: 12, weight: .medium))
                                .foregroundStyle(palette.textMuted)
                                .padding(.horizontal, 4)
                                .frame(minWidth: 44, minHeight: 44)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)

                        if showRaw {
                            Text(item.inputText)
                                .font(.skeinMono(size: 11.5))
                                .foregroundStyle(palette.textMuted)
                                .textSelection(.enabled)
                                .padding(SkeinWidgetTokens.space3)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .background(palette.surfaceInset)
                                .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        }
                    }
                }
                .padding(SkeinWidgetTokens.space4)
            }
            .background(palette.background)
            .navigationTitle(name)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button(skeinTr(locale, SkeinStr.common_close)) {
                        dismiss()
                    }
                    .foregroundStyle(palette.accent)
                    .frame(minWidth: 44, minHeight: 44)
                    .contentShape(Rectangle())
                }
            }
        }
        .presentationDetents([.large])
    }

    @ViewBuilder
    private func forEachFollowUps(_ followUps: [CollabFollowUp]) -> some View {
        let nonEmpty = followUps.filter { !$0.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
        if !nonEmpty.isEmpty {
            ledgerSection(title: skeinTr(locale, SkeinStr.collab_verb_followup)) {
                VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceTight) {
                    ForEach(Array(nonEmpty.enumerated()), id: \.offset) { _, fu in
                        Text(fu.text)
                            .font(.skein(size: 12.5))
                            .foregroundStyle(palette.text)
                    }
                }
            }
        }
    }

    private func telemetryChip(_ text: String) -> some View {
        Text(text)
            .font(.skeinMono(size: 11, weight: .medium))
            .monospacedDigit()
            .foregroundStyle(palette.textMuted)
            .padding(.horizontal, 8)
            .padding(.vertical, 4)
            .background(palette.surfaceInset)
            .clipShape(Capsule())
            .overlay(Capsule().strokeBorder(palette.borderSubtle, lineWidth: 0.75))
    }

    private func ledgerSection<Content: View>(title: String, @ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceTight) {
            Text(title)
                .font(.skein(size: 12, weight: .semibold))
                .foregroundStyle(palette.textMuted)
            content()
        }
        .padding(SkeinWidgetTokens.space3)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(palette.surface)
        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
        .overlay(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                .strokeBorder(palette.borderSubtle, lineWidth: 1)
        )
    }
}
