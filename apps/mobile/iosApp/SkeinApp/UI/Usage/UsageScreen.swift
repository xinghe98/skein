import SwiftUI
#if canImport(UIKit)
import UIKit
#endif

// MARK: - Formatting Helpers (1:1 Parity with UsageScreen.kt & Go usage.go)

private func formatUsageCompactTokens(_ n: Int64) -> String {
    if n <= 0 { return "0" }
    if n < 1_000 { return "\(n)" }
    if n < 1_000_000 {
        let v = Double(n) / 1_000.0
        if v >= 999.5 { return formatCompactMillions(Double(n) / 1_000_000.0) }
        if v >= 99.95 { return "\(formatFixedDecimal(v, decimals: 0))K" }
        return "\(trimCompactDecimal(formatFixedDecimal(v, decimals: 1)))K"
    }
    if n < 1_000_000_000 {
        return formatCompactMillions(Double(n) / 1_000_000.0)
    }
    return formatCompactBillions(Double(n) / 1_000_000_000.0)
}

private func formatCompactMillions(_ v: Double) -> String {
    if v >= 999.5 { return formatCompactBillions(v / 1_000.0) }
    if v >= 99.95 { return "\(formatFixedDecimal(v, decimals: 0))M" }
    if v >= 9.995 { return "\(trimCompactDecimal(formatFixedDecimal(v, decimals: 1)))M" }
    return "\(trimCompactDecimal(formatFixedDecimal(v, decimals: 2)))M"
}

private func formatCompactBillions(_ v: Double) -> String {
    if v >= 99.95 { return "\(formatFixedDecimal(v, decimals: 0))B" }
    if v >= 9.995 { return "\(trimCompactDecimal(formatFixedDecimal(v, decimals: 1)))B" }
    return "\(trimCompactDecimal(formatFixedDecimal(v, decimals: 2)))B"
}

private func formatFixedDecimal(_ value: Double, decimals: Int) -> String {
    guard value.isFinite else { return "0" }
    return String(format: "%.\(decimals)f", value)
}

private func trimCompactDecimal(_ s: String) -> String {
    guard s.contains(".") else { return s }
    var out = s
    while out.hasSuffix("0") { out.removeLast() }
    if out.hasSuffix(".") { out.removeLast() }
    return out
}

func formatCostUsd(_ usd: Double, costSource: String = "") -> String {
    if !usd.isFinite || usd <= 0 {
        if costSource.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() == ProtocolConstants.usageCostSourceUnknown {
            return "—"
        }
        return "$0.00"
    }
    if usd < 0.01 {
        return "$\(formatFixedDecimal(usd, decimals: 4))"
    }
    let formatted = formatFixedDecimal(usd, decimals: 2)
    let parts = formatted.split(separator: ".")
    guard let intRaw = parts.first else { return "$\(formatted)" }
    let digits = Array(String(intRaw))
    var grouped = ""
    for (idx, ch) in digits.enumerated() {
        let fromEnd = digits.count - idx
        if idx > 0 && fromEnd % 3 == 0 {
            grouped.append(",")
        }
        grouped.append(ch)
    }
    if parts.count == 2 {
        return "$\(grouped).\(parts[1])"
    }
    return "$\(grouped)"
}

private func formatQuotaPercentNumber(_ value: Double) -> String {
    let clamped = value.isFinite ? min(max(value, 0), 100) : 0
    return trimCompactDecimal(formatFixedDecimal(clamped, decimals: 1))
}

private func formatQuotaResetCountdown(resetsAtIso: String?, locale: String, now: Date = Date()) -> String {
    guard let iso = resetsAtIso, let targetMs = parseIsoTimestampMs(iso) else { return "" }
    let nowMs = Int64(now.timeIntervalSince1970 * 1000)
    let diffMs = targetMs - nowMs
    guard diffMs > 0 else { return "" }
    if diffMs < 60_000 {
        return skeinTr(locale, SkeinStr.elapsed_under_minute)
    }
    let totalMinutes = diffMs / 60_000
    if totalMinutes >= 1440 {
        let days = totalMinutes / 1440
        let hours = (totalMinutes % 1440) / 60
        let dayPart = skeinTr(locale, SkeinStr.elapsed_days, days)
        if hours == 0 { return dayPart }
        return "\(dayPart) \(skeinTr(locale, SkeinStr.elapsed_hours, hours))"
    }
    if totalMinutes >= 60 {
        let hours = totalMinutes / 60
        let mins = totalMinutes % 60
        let hourPart = skeinTr(locale, SkeinStr.elapsed_hours, hours)
        if mins == 0 { return hourPart }
        return "\(hourPart) \(skeinTr(locale, SkeinStr.elapsed_minutes, mins))"
    }
    return skeinTr(locale, SkeinStr.elapsed_minutes, totalMinutes)
}

private func quotaAuthLoginCommand(for harness: String) -> String {
    switch HarnessRegistry.normalizeKind(harness) {
    case ProtocolConstants.harnessCodex: return "codex login"
    case ProtocolConstants.harnessAgy: return "agy login"
    case ProtocolConstants.harnessOmp: return "omp login"
    case ProtocolConstants.harnessDroid: return "droid"
    default: return ""
    }
}

private func quotaAuthHintKey(for harness: String) -> String {
    switch HarnessRegistry.normalizeKind(harness) {
    case ProtocolConstants.harnessCodex: return SkeinStr.usage_quota_auth_hint_codex
    case ProtocolConstants.harnessAgy: return SkeinStr.usage_quota_auth_hint_agy
    case ProtocolConstants.harnessOmp: return SkeinStr.usage_quota_auth_hint_omp
    default: return SkeinStr.usage_quota_auth_hint_generic
    }
}

private func resolveQuotaGroupLabel(_ rawGroup: String, locale: String) -> String {
    let trimmed = rawGroup.trimmingCharacters(in: .whitespacesAndNewlines)
    switch trimmed.lowercased() {
    case "gemini models": return skeinTr(locale, SkeinStr.usage_quota_group_gemini)
    case "claude and gpt models", "claude & gpt models": return skeinTr(locale, SkeinStr.usage_quota_group_claude_gpt)
    case "standard": return skeinTr(locale, SkeinStr.usage_quota_group_standard)
    case "droid core": return skeinTr(locale, SkeinStr.usage_quota_group_droid_core)
    default: return trimmed
    }
}

private func resolveQuotaRemainingPercent(_ w: QuotaWindowDto) -> Double {
    if !w.hasPercent || (w.notReadSince?.isEmpty == false) { return 0 }
    if w.remainingPercent > 0 { return min(max(w.remainingPercent, 0), 100) }
    if w.usedPercent > 0 { return min(max(100.0 - w.usedPercent, 0), 100) }
    return 0
}

private func filterQuotaEntries(entries: [HarnessQuotaSnapshot], harnessFilter: String) -> (visible: [HarnessQuotaSnapshot], unsupported: [String]) {
    let filter = HarnessRegistry.normalizeKind(harnessFilter)
    if !filter.isEmpty {
        return (entries.filter { HarnessRegistry.normalizeKind($0.harness) == filter }, [])
    }
    var visible: [HarnessQuotaSnapshot] = []
    var unsupported: Set<String> = []
    for entry in entries {
        let status = entry.status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let kind = HarnessRegistry.normalizeKind(entry.harness)
        if status == ProtocolConstants.quotaStatusUnavailable { continue }
        if HarnessRegistry.foldsUnsupportedQuotas(kind) &&
            status == ProtocolConstants.quotaStatusUnsupported &&
            entry.windows.isEmpty {
            unsupported.insert(kind)
            continue
        }
        visible.append(entry)
    }
    let sortedUnsupported = unsupported.sorted { a, b in
        let oa = HarnessRegistry.quotaOrder(a)
        let ob = HarnessRegistry.quotaOrder(b)
        if oa != ob { return oa < ob }
        return a < b
    }
    return (visible, sortedUnsupported)
}

// MARK: - UsageScreen

@MainActor
public struct UsageScreen: View {
    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    @State private var selectedRange: String = ProtocolConstants.usageRange30d
    @State private var selectedHostId: String = ""
    @State private var selectedHarness: String = ""
    @State private var chartShowsCost: Bool = true
    @State private var isLoadingSummary: Bool = false
    @State private var isLoadingQuotas: Bool = false
    @State private var summaryError: String?
    @State private var quotasError: String?
    @State private var showQuotasSheet: Bool = false

    public init() {}

    private let rangeOptions: [(value: String, key: String)] = [
        (ProtocolConstants.usageRangeToday, SkeinStr.usage_range_today),
        (ProtocolConstants.usageRange7d, SkeinStr.usage_range_7d),
        (ProtocolConstants.usageRange30d, SkeinStr.usage_range_30d),
        (ProtocolConstants.usageRangeAll, SkeinStr.usage_range_all)
    ]

    private var effectiveHostId: String {
        guard !selectedHostId.isEmpty else { return "" }
        if store.snapshot.hosts.contains(where: { $0.host.id == selectedHostId }) {
            return selectedHostId
        }
        return ""
    }

    private var hostAvailabilityKey: String {
        store.snapshot.hosts.map { "\($0.host.id):\($0.isLive ? 1 : 0)" }.joined(separator: ",")
    }

    private var harnessFilterKinds: [String] {
        var kinds = HarnessRegistry.effectiveStructuredHarnessesAcrossHosts(store.snapshot.hosts).map(\.kind)
        if let sum = store.usageSummary {
            for r in sum.byHarness where HarnessRegistry.isStructuredKind(r.harness) && !kinds.contains(HarnessRegistry.normalizeKind(r.harness)) {
                kinds.append(HarnessRegistry.normalizeKind(r.harness))
            }
        }
        return kinds
    }

    private var filteredQuotaResult: (visible: [HarnessQuotaSnapshot], unsupported: [String]) {
        filterQuotaEntries(entries: store.usageQuotas?.entries ?? [], harnessFilter: selectedHarness)
    }

    public var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: SkeinWidgetTokens.space3) {
                rangeSelectorBar
                filterBar

                if let summaryError {
                    Text(skeinTr(locale, SkeinStr.usage_error_prefix, summaryError))
                        .font(.skein(size: 13))
                        .foregroundStyle(palette.badgeDeletion)
                        .padding(SkeinWidgetTokens.space3)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(palette.badgeDeletion.opacity(0.12), in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                }

                if store.snapshot.hosts.isEmpty {
                    emptyState
                } else if let summary = store.usageSummary {
                    kpiGrid(summary: summary)
                        .opacity(isLoadingSummary ? 0.6 : 1.0)

                    if !summary.daily.isEmpty {
                        dailyChartCard(daily: summary.daily)
                    }

                    if !summary.byHarness.isEmpty {
                        harnessBreakdownSection(rows: summary.byHarness)
                    }

                    if !summary.byModel.isEmpty {
                        modelBreakdownSection(rows: summary.byModel)
                    }

                    if !summary.byProject.isEmpty {
                        projectBreakdownSection(rows: summary.byProject)
                    }

                    if !summary.recentSessions.isEmpty {
                        recentSessionsSection(sessions: summary.recentSessions)
                    }
                } else if isLoadingSummary {
                    HStack(spacing: SkeinWidgetTokens.space2) {
                        ProgressView().tint(palette.accent)
                        Text(skeinTr(locale, SkeinStr.usage_loading))
                            .font(.skein(size: 14))
                            .foregroundStyle(palette.textMuted)
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, SkeinWidgetTokens.space6)
                } else {
                    emptyState
                }

                quotasInlineSection

                Text(skeinTr(locale, SkeinStr.usage_footnote))
                    .font(.skein(size: 11.5))
                    .foregroundStyle(palette.textMuted)
                    .padding(.horizontal, SkeinWidgetTokens.space1)
                    .padding(.top, SkeinWidgetTokens.space1)
            }
            .padding(.horizontal, SkeinWidgetTokens.space4)
            .padding(.vertical, SkeinWidgetTokens.space3)
        }
        .background(palette.background.ignoresSafeArea())
        .navigationTitle(skeinTr(locale, SkeinStr.usage_title))
        .toolbar {
            ToolbarItemGroup(placement: .topBarTrailing) {
                Button {
                    showQuotasSheet = true
                } label: {
                    Image(systemName: "gauge.with.dots.needle.33percent")
                        .font(.system(size: 15, weight: .semibold))
                        .foregroundStyle(quotaAlertColor ?? palette.text)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .accessibilityLabel(skeinTr(locale, SkeinStr.usage_quota_drawer_cd))

                Button {
                    Task { await reloadAll(forceQuotas: false) }
                } label: {
                    Group {
                        if isLoadingSummary {
                            ProgressView().controlSize(.small).tint(palette.accent)
                        } else {
                            Image(systemName: "arrow.clockwise")
                                .font(.system(size: 15, weight: .semibold))
                                .foregroundStyle(palette.text)
                        }
                    }
                    .frame(width: 44, height: 44)
                    .contentShape(Rectangle())
                }
                .disabled(store.snapshot.hosts.isEmpty || isLoadingSummary)
                .accessibilityLabel(skeinTr(locale, SkeinStr.usage_action_refresh))
            }
        }
        .sheet(isPresented: $showQuotasSheet) {
            NavigationStack {
                ScrollView {
                    VStack(alignment: .leading, spacing: SkeinWidgetTokens.space3) {
                        quotasCardsContent
                    }
                    .padding(SkeinWidgetTokens.space4)
                }
                .background(palette.background)
                .navigationTitle(skeinTr(locale, SkeinStr.usage_quota_section_title))
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .topBarLeading) {
                        Button {
                            Task { await reloadQuotas(forceRefresh: true) }
                        } label: {
                            Text(skeinTr(locale, isLoadingQuotas ? SkeinStr.usage_quota_refreshing : SkeinStr.usage_quota_refresh_btn))
                        }
                        .disabled(store.snapshot.hosts.isEmpty || isLoadingQuotas)
                    }
                    ToolbarItem(placement: .confirmationAction) {
                        Button(skeinTr(locale, SkeinStr.common_close)) { showQuotasSheet = false }
                    }
                }
            }
            .presentationDetents([.medium, .large])
        }
        .onChange(of: store.snapshot.hosts.map(\.host.id)) { ids in
            if !selectedHostId.isEmpty && !ids.contains(selectedHostId) {
                selectedHostId = ""
            }
        }
        .task(id: "\(effectiveHostId)|\(selectedRange)|\(selectedHarness)|\(hostAvailabilityKey)") {
            guard !store.snapshot.hosts.isEmpty else { return }
            await reloadAll(forceQuotas: false)
        }
    }

    private var quotaAlertColor: Color? {
        for entry in filteredQuotaResult.visible {
            for w in entry.windows {
                let s = w.status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
                if s == ProtocolConstants.quotaWindowExhausted { return palette.badgeDeletion }
                if s == ProtocolConstants.quotaWindowWarning { return palette.badgeWarning }
            }
        }
        return nil
    }

    private var rangeSelectorBar: some View {
        Picker("", selection: $selectedRange) {
            ForEach(rangeOptions, id: \.value) { opt in
                Text(skeinTr(locale, opt.key)).tag(opt.value)
            }
        }
        .pickerStyle(.segmented)
    }

    private var filterBar: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: SkeinWidgetTokens.space2) {
                if store.snapshot.hosts.count > 1 {
                    Menu {
                        Button {
                            selectedHostId = ""
                        } label: {
                            Label(
                                skeinTr(locale, SkeinStr.usage_filter_all_hosts),
                                systemImage: effectiveHostId.isEmpty ? "checkmark" : "server.rack"
                            )
                        }
                        ForEach(store.snapshot.hosts) { hs in
                            Button {
                                selectedHostId = hs.host.id
                            } label: {
                                Label(
                                    hs.host.name.isEmpty ? hs.host.id : hs.host.name,
                                    systemImage: hs.host.id == effectiveHostId ? "checkmark" : "server.rack"
                                )
                            }
                        }
                    } label: {
                        let currentName: String = {
                            if effectiveHostId.isEmpty {
                                return skeinTr(locale, SkeinStr.usage_filter_all_hosts)
                            }
                            if let hs = store.snapshot.hosts.first(where: { $0.host.id == effectiveHostId }) {
                                return hs.host.name.isEmpty ? hs.host.id : hs.host.name
                            }
                            return skeinTr(locale, SkeinStr.usage_filter_all_hosts)
                        }()
                        Label(currentName, systemImage: "server.rack")
                            .font(.skein(size: 12.5, weight: .medium))
                            .foregroundStyle(palette.text)
                            .padding(.horizontal, SkeinWidgetTokens.space3)
                            .frame(minHeight: 36)
                            .background(palette.surface, in: Capsule())
                            .overlay(Capsule().strokeBorder(palette.borderSubtle, lineWidth: 0.75))
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                }

                filterPill(
                    label: skeinTr(locale, SkeinStr.usage_filter_all_harnesses),
                    selected: selectedHarness.isEmpty
                ) {
                    selectedHarness = ""
                }

                ForEach(harnessFilterKinds, id: \.self) { kind in
                    filterPill(
                        label: HarnessRegistry.shortLabel(kind),
                        selected: selectedHarness == kind
                    ) {
                        selectedHarness = (selectedHarness == kind) ? "" : kind
                    }
                }
            }
        }
    }

    private func filterPill(label: String, selected: Bool, action: @escaping () -> Void) -> some View {
        let primary = palette.primaryButtonColors
        return Button(action: action) {
            Text(label)
                .font(.skein(size: 12.5, weight: selected ? .semibold : .medium))
                .foregroundStyle(selected ? primary.foreground : palette.text)
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .frame(minHeight: 36)
                .background(selected ? primary.background : palette.surface, in: Capsule())
                .overlay(
                    Capsule().strokeBorder(selected ? Color.clear : palette.borderSubtle, lineWidth: 0.75)
                )
                .frame(minWidth: 44, minHeight: 44)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    private func kpiGrid(summary: UsageSummaryResult) -> some View {
        let totals = summary.totals
        let costSource: String = {
            if totals.reportedCostUsd > 0 && totals.estimatedCostUsd > 0 { return ProtocolConstants.usageCostSourceMixed }
            if totals.reportedCostUsd > 0 { return ProtocolConstants.usageCostSourceReported }
            if totals.estimatedCostUsd > 0 { return ProtocolConstants.usageCostSourceEstimated }
            return ProtocolConstants.usageCostSourceUnknown
        }()
        let costMeta: String = {
            switch costSource {
            case ProtocolConstants.usageCostSourceMixed:
                return skeinTr(
                    locale,
                    SkeinStr.usage_kpi_cost_reported_est,
                    formatCostUsd(totals.reportedCostUsd, costSource: ProtocolConstants.usageCostSourceReported),
                    formatCostUsd(totals.estimatedCostUsd, costSource: ProtocolConstants.usageCostSourceEstimated)
                )
            case ProtocolConstants.usageCostSourceReported:
                return skeinTr(locale, SkeinStr.usage_kpi_cost_reported_only)
            case ProtocolConstants.usageCostSourceEstimated:
                return skeinTr(locale, SkeinStr.usage_kpi_cost_estimated_only)
            default:
                return skeinTr(locale, SkeinStr.usage_kpi_cost_unpriced, totals.unpricedTurns)
            }
        }()
        let cachePct = Int(((totals.cacheHitRate.isFinite ? min(max(totals.cacheHitRate, 0), 1) : 0) * 100).rounded())

        return LazyVGrid(
            columns: [GridItem(.flexible(), spacing: SkeinWidgetTokens.space2), GridItem(.flexible(), spacing: SkeinWidgetTokens.space2)],
            spacing: SkeinWidgetTokens.space2
        ) {
            kpiCard(
                label: skeinTr(locale, SkeinStr.usage_kpi_cost_label),
                value: formatCostUsd(totals.costUsd, costSource: costSource),
                meta: costMeta,
                accent: palette.accent
            )
            kpiCard(
                label: skeinTr(locale, SkeinStr.usage_kpi_tokens_label),
                value: formatUsageCompactTokens(totals.totalTokens),
                meta: skeinTr(
                    locale,
                    SkeinStr.usage_kpi_tokens_breakdown,
                    formatUsageCompactTokens(totals.inputTokens),
                    formatUsageCompactTokens(totals.outputTokens),
                    formatUsageCompactTokens(totals.cachedTokens)
                ),
                accent: palette.statusInfo
            )
            kpiCard(
                label: skeinTr(locale, SkeinStr.usage_kpi_turns_label),
                value: skeinTr(locale, SkeinStr.usage_kpi_turns_value, totals.turns),
                meta: skeinTr(locale, SkeinStr.usage_kpi_sessions_models, totals.sessions, summary.byModel.count),
                accent: palette.text
            )
            kpiCard(
                label: skeinTr(locale, SkeinStr.usage_kpi_cache_label),
                value: "\(cachePct)%",
                meta: formatUsageCompactTokens(totals.cachedTokens),
                accent: palette.badgeSuccess
            )
        }
    }

    private func kpiCard(label: String, value: String, meta: String, accent: Color) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(label)
                .font(.skein(size: 11.5, weight: .medium))
                .foregroundStyle(palette.textMuted)
                .lineLimit(1)
            Text(value)
                .font(.skeinMono(size: 20, weight: .bold))
                .foregroundStyle(accent)
                .lineLimit(1)
                .minimumScaleFactor(0.75)
            Text(meta)
                .font(.skein(size: 11))
                .foregroundStyle(palette.textMuted)
                .lineLimit(1)
        }
        .padding(SkeinWidgetTokens.space3)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(palette.surface, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL))
        .overlay(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL)
                .strokeBorder(palette.borderSubtle, lineWidth: 0.75)
        )
    }

    private func dailyChartCard(daily: [UsageDailyBucket]) -> some View {
        let maxVal: Double = daily.map { chartShowsCost ? $0.costUsd : Double($0.totalTokens) }.max() ?? 0
        let peakBucket = daily.max { a, b in
            (chartShowsCost ? a.costUsd : Double(a.totalTokens)) < (chartShowsCost ? b.costUsd : Double(b.totalTokens))
        }
        let peakLabel: String = {
            guard let p = peakBucket, maxVal > 0 else { return "—" }
            return chartShowsCost ? formatCostUsd(p.costUsd) : formatUsageCompactTokens(p.totalTokens)
        }()

        return VStack(alignment: .leading, spacing: SkeinWidgetTokens.space3) {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text(skeinTr(locale, SkeinStr.usage_chart_title))
                        .font(.skein(size: 14, weight: .semibold))
                        .foregroundStyle(palette.text)
                    Text(skeinTr(locale, SkeinStr.usage_chart_peak_label, peakLabel))
                        .font(.skeinMono(size: 11.5))
                        .foregroundStyle(palette.textMuted)
                }
                Spacer()
                HStack(spacing: 4) {
                    metricToggle(label: skeinTr(locale, SkeinStr.usage_chart_metric_cost), active: chartShowsCost) {
                        chartShowsCost = true
                    }
                    metricToggle(label: skeinTr(locale, SkeinStr.usage_chart_metric_tokens), active: !chartShowsCost) {
                        chartShowsCost = false
                    }
                }
            }

            HStack(alignment: .bottom, spacing: 3) {
                ForEach(daily) { bucket in
                    let val = chartShowsCost ? bucket.costUsd : Double(bucket.totalTokens)
                    let frac = maxVal > 0 ? max(0.04, val / maxVal) : 0.04
                    let isPeak = bucket.id == peakBucket?.id && maxVal > 0
                    RoundedRectangle(cornerRadius: 3)
                        .fill(isPeak ? palette.accent : palette.statusInfo.opacity(0.65))
                        .frame(maxWidth: .infinity)
                        .frame(height: 112 * frac)
                }
            }
            .frame(height: 120, alignment: .bottom)

            if let first = daily.first, let last = daily.last {
                HStack {
                    Text(String(first.date.suffix(5)))
                        .font(.skeinMono(size: 10.5))
                        .foregroundStyle(palette.textMuted)
                    Spacer()
                    Text(String(last.date.suffix(5)))
                        .font(.skeinMono(size: 10.5))
                        .foregroundStyle(palette.textMuted)
                }
            }
        }
        .padding(SkeinWidgetTokens.space4)
        .background(palette.surface, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard))
        .overlay(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard)
                .strokeBorder(palette.borderSubtle, lineWidth: 0.75)
        )
    }

    private func metricToggle(label: String, active: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(label)
                .font(.skein(size: 11.5, weight: active ? .semibold : .medium))
                .foregroundStyle(active ? palette.accentText : palette.textMuted)
                .padding(.horizontal, SkeinWidgetTokens.space2)
                .frame(minHeight: 30)
                .background(active ? palette.accent : palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                .frame(minWidth: 44, minHeight: 44)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    private func harnessBreakdownSection(rows: [UsageBreakdownRow]) -> some View {
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
            sectionTitle(skeinTr(locale, SkeinStr.usage_section_harnesses))
            VStack(spacing: 0) {
                ForEach(Array(rows.enumerated()), id: \.element.id) { idx, row in
                    HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                        BrandLogoView(brandId: resolveHarnessBrandId(row.harness), size: 18)
                            .frame(width: 28, height: 28)
                            .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))

                        VStack(alignment: .leading, spacing: 2) {
                            Text(HarnessRegistry.displayName(row.harness))
                                .font(.skein(size: 14, weight: .semibold))
                                .foregroundStyle(palette.text)
                            Text(skeinTr(locale, SkeinStr.usage_harness_meta, row.turns, row.sessions))
                                .font(.skeinMono(size: 11.5))
                                .foregroundStyle(palette.textMuted)
                        }
                        Spacer()
                        costCell(row: row)
                    }
                    .padding(.horizontal, SkeinWidgetTokens.space3)
                    .padding(.vertical, SkeinWidgetTokens.spaceSnug)

                    if idx < rows.count - 1 {
                        Divider().overlay(palette.borderSubtle).padding(.leading, 52)
                    }
                }
            }
            .background(palette.surface, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard))
            .overlay(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard)
                    .strokeBorder(palette.borderSubtle, lineWidth: 0.75)
            )
        }
    }

    private func modelBreakdownSection(rows: [UsageBreakdownRow]) -> some View {
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
            sectionTitle(skeinTr(locale, SkeinStr.usage_section_models))
            VStack(spacing: 0) {
                ForEach(Array(rows.enumerated()), id: \.element.id) { idx, row in
                    let title = row.displayName.isEmpty ? (row.model.isEmpty ? skeinTr(locale, SkeinStr.usage_model_unknown) : row.model) : row.displayName
                    VStack(alignment: .leading, spacing: 6) {
                        HStack(spacing: SkeinWidgetTokens.space2) {
                            BrandLogoView(brandId: resolveHarnessBrandId(row.harness), size: 15)
                            Text(title)
                                .font(.skein(size: 13.5, weight: .semibold))
                                .foregroundStyle(palette.text)
                                .lineLimit(1)
                            Spacer()
                            costCell(row: row)
                        }
                        HStack {
                            Text(
                                skeinTr(
                                    locale,
                                    SkeinStr.usage_model_meta,
                                    row.turns,
                                    formatUsageCompactTokens(row.inputTokens),
                                    formatUsageCompactTokens(row.outputTokens)
                                )
                            )
                                .font(.skeinMono(size: 11))
                                .foregroundStyle(palette.textMuted)
                            Spacer()
                            let share = Int(((row.tokenShare.isFinite ? min(max(row.tokenShare, 0), 1) : 0) * 100).rounded())
                            Text("\(share)%")
                                .font(.skeinMono(size: 11, weight: .medium))
                                .foregroundStyle(palette.textMuted)
                        }
                        GeometryReader { geo in
                            let w = max(2, geo.size.width * (row.tokenShare.isFinite ? min(max(row.tokenShare, 0), 1) : 0))
                            ZStack(alignment: .leading) {
                                Capsule().fill(palette.surfaceInset)
                                Capsule().fill(palette.accent.opacity(0.75)).frame(width: w)
                            }
                        }
                        .frame(height: 4)
                    }
                    .padding(.horizontal, SkeinWidgetTokens.space3)
                    .padding(.vertical, SkeinWidgetTokens.spaceSnug)

                    if idx < rows.count - 1 {
                        Divider().overlay(palette.borderSubtle).padding(.leading, SkeinWidgetTokens.space3)
                    }
                }
            }
            .background(palette.surface, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard))
            .overlay(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard)
                    .strokeBorder(palette.borderSubtle, lineWidth: 0.75)
            )
        }
    }

    private func projectBreakdownSection(rows: [UsageBreakdownRow]) -> some View {
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
            sectionTitle(skeinTr(locale, SkeinStr.usage_section_projects))
            VStack(spacing: 0) {
                ForEach(Array(rows.enumerated()), id: \.element.id) { idx, row in
                    let proj = store.snapshot.projects.first(where: { $0.id == row.projectId })
                    let name = row.projectName.isEmpty ? (proj?.name ?? skeinTr(locale, SkeinStr.usage_project_unknown)) : row.projectName
                    HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                        ProjectAvatarView(project: proj, fallbackName: name, size: 26)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(name)
                                .font(.skein(size: 14, weight: .semibold))
                                .foregroundStyle(palette.text)
                                .lineLimit(1)
                            Text(skeinTr(locale, SkeinStr.usage_harness_meta, row.turns, row.sessions))
                                .font(.skeinMono(size: 11.5))
                                .foregroundStyle(palette.textMuted)
                        }
                        Spacer()
                        costCell(row: row)
                    }
                    .padding(.horizontal, SkeinWidgetTokens.space3)
                    .padding(.vertical, SkeinWidgetTokens.spaceSnug)

                    if idx < rows.count - 1 {
                        Divider().overlay(palette.borderSubtle).padding(.leading, 50)
                    }
                }
            }
            .background(palette.surface, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard))
            .overlay(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard)
                    .strokeBorder(palette.borderSubtle, lineWidth: 0.75)
            )
        }
    }

    private func recentSessionsSection(sessions: [UsageRecentSession]) -> some View {
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
            sectionTitle(skeinTr(locale, SkeinStr.usage_section_sessions))
            VStack(spacing: 0) {
                ForEach(Array(sessions.enumerated()), id: \.offset) { idx, item in
                    let displayTitle: String = {
                        let t = item.title.trimmingCharacters(in: .whitespacesAndNewlines)
                        if !t.isEmpty { return t }
                        if !item.sessionId.isEmpty { return item.sessionId }
                        if !item.model.isEmpty { return item.model }
                        return HarnessRegistry.displayName(item.harness)
                    }()
                    let modelOrHarness: String = {
                        let m = item.model.trimmingCharacters(in: .whitespacesAndNewlines)
                        let h = HarnessRegistry.shortLabel(item.harness)
                        if !m.isEmpty && !h.isEmpty { return "\(h) · \(m)" }
                        if !m.isEmpty { return m }
                        return h
                    }()
                    let baseMeta = skeinTr(locale, SkeinStr.usage_session_meta, modelOrHarness, item.turns)
                    let subtitle = item.projectName.isEmpty ? baseMeta : "\(item.projectName) · \(baseMeta)"
                    let brandKey = item.brand.isEmpty ? resolveHarnessBrandId(item.harness) : item.brand

                    Button {
                        guard !item.sessionId.isEmpty else { return }
                        store.openThread(item.sessionId, hostId: item.hostId.isEmpty ? nil : item.hostId)
                    } label: {
                        HStack(spacing: SkeinWidgetTokens.spaceSnug) {
                            BrandLogoView(brandId: brandKey, size: 18)
                                .frame(width: 28, height: 28)
                                .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))

                            VStack(alignment: .leading, spacing: 2) {
                                Text(displayTitle)
                                    .font(.skein(size: 14, weight: .semibold))
                                    .foregroundStyle(palette.text)
                                    .lineLimit(1)
                                Text(subtitle)
                                    .font(.skeinMono(size: 11.5))
                                    .foregroundStyle(palette.textMuted)
                                    .lineLimit(1)
                            }
                            Spacer(minLength: 6)
                            VStack(alignment: .trailing, spacing: 2) {
                                Text(formatCostUsd(item.costUsd, costSource: item.costSource))
                                    .font(.skeinMono(size: 13, weight: .semibold))
                                    .foregroundStyle(palette.text)
                                Text(formatUsageCompactTokens(item.totalTokens))
                                    .font(.skeinMono(size: 11))
                                    .foregroundStyle(palette.textMuted)
                            }
                            Image(systemName: "chevron.right")
                                .font(.system(size: 12, weight: .semibold))
                                .foregroundStyle(palette.textMuted)
                        }
                        .padding(.horizontal, SkeinWidgetTokens.space3)
                        .padding(.vertical, SkeinWidgetTokens.spaceSnug)
                        .frame(minHeight: 50)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .disabled(item.sessionId.isEmpty)

                    if idx < sessions.count - 1 {
                        Divider().overlay(palette.borderSubtle).padding(.leading, 52)
                    }
                }
            }
            .background(palette.surface, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard))
            .overlay(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard)
                    .strokeBorder(palette.borderSubtle, lineWidth: 0.75)
            )
        }
    }

    private func costCell(row: UsageBreakdownRow) -> some View {
        VStack(alignment: .trailing, spacing: 2) {
            Text(formatCostUsd(row.costUsd, costSource: row.costSource))
                .font(.skeinMono(size: 13.5, weight: .semibold))
                .foregroundStyle(palette.text)
            if row.costSource == ProtocolConstants.usageCostSourceEstimated {
                Text(skeinTr(locale, SkeinStr.usage_cost_badge_est))
                    .font(.skein(size: 10, weight: .medium))
                    .foregroundStyle(palette.textMuted)
            } else if row.costSource == ProtocolConstants.usageCostSourceMixed {
                Text(skeinTr(locale, SkeinStr.usage_cost_badge_mixed))
                    .font(.skein(size: 10, weight: .medium))
                    .foregroundStyle(palette.badgeWarning)
            } else if row.costSource == ProtocolConstants.usageCostSourceUnknown {
                Text(skeinTr(locale, SkeinStr.usage_cost_badge_unpriced))
                    .font(.skein(size: 10, weight: .medium))
                    .foregroundStyle(palette.textMuted)
            }
        }
    }

    private var quotasInlineSection: some View {
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
            HStack {
                sectionTitle(skeinTr(locale, SkeinStr.usage_quota_section_title))
                Spacer()
                Button {
                    Task { await reloadQuotas(forceRefresh: true) }
                } label: {
                    HStack(spacing: 4) {
                        if isLoadingQuotas {
                            ProgressView().controlSize(.mini).tint(palette.accent)
                        } else {
                            Image(systemName: "arrow.clockwise").font(.system(size: 11, weight: .semibold))
                        }
                        Text(skeinTr(locale, isLoadingQuotas ? SkeinStr.usage_quota_refreshing : SkeinStr.usage_quota_refresh_btn))
                            .font(.skein(size: 12, weight: .semibold))
                    }
                    .foregroundStyle(palette.accent)
                    .frame(minWidth: 44, minHeight: 44)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(store.snapshot.hosts.isEmpty || isLoadingQuotas)
            }

            quotasCardsContent
        }
    }

    @ViewBuilder
    private var quotasCardsContent: some View {
        let (visible, unsupported) = filteredQuotaResult

        if let quotasError {
            Text(skeinTr(locale, SkeinStr.usage_quota_error_prefix, quotasError))
                .font(.skein(size: 12.5))
                .foregroundStyle(palette.badgeDeletion)
                .padding(SkeinWidgetTokens.space3)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(palette.badgeDeletion.opacity(0.12), in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
        }

        if isLoadingQuotas && visible.isEmpty {
            HStack(spacing: SkeinWidgetTokens.space2) {
                ProgressView().controlSize(.small).tint(palette.accent)
                Text(skeinTr(locale, SkeinStr.usage_quota_loading))
                    .font(.skein(size: 13))
                    .foregroundStyle(palette.textMuted)
            }
            .padding(SkeinWidgetTokens.space4)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(palette.surface, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard))
        } else if visible.isEmpty {
            Text(skeinTr(locale, SkeinStr.usage_quota_empty))
                .font(.skein(size: 13))
                .foregroundStyle(palette.textMuted)
                .padding(SkeinWidgetTokens.space4)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(palette.surface, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard))
        } else {
            ForEach(visible) { entry in
                QuotaEntryCardView(entry: entry)
            }
        }

        if !unsupported.isEmpty {
            let names = unsupported.map { HarnessRegistry.shortLabel($0) }.joined(separator: ", ")
            Text(skeinTr(locale, SkeinStr.usage_quota_unsupported_footnote, names))
                .font(.skein(size: 11.5))
                .foregroundStyle(palette.textMuted)
                .padding(.horizontal, SkeinWidgetTokens.space1)
        }

        Text(skeinTr(locale, SkeinStr.usage_quota_provenance))
            .font(.skein(size: 11))
            .foregroundStyle(palette.textMuted)
            .padding(.horizontal, SkeinWidgetTokens.space1)
    }

    private func sectionTitle(_ title: String) -> some View {
        Text(title)
            .font(.skein(size: 13, weight: .semibold))
            .foregroundStyle(palette.textMuted)
            .textCase(.uppercase)
            .padding(.horizontal, SkeinWidgetTokens.space1)
    }

    private var emptyState: some View {
        VStack(spacing: SkeinWidgetTokens.space3) {
            SkeinMascotView(pose: .empty, size: 68)
            Text(skeinTr(locale, SkeinStr.usage_empty_title))
                .font(.skein(size: 17, weight: .semibold))
                .foregroundStyle(palette.text)
            Text(skeinTr(locale, SkeinStr.usage_empty_body))
                .font(.skein(size: 14))
                .foregroundStyle(palette.textMuted)
                .multilineTextAlignment(.center)
        }
        .padding(.vertical, SkeinWidgetTokens.space5)
        .frame(maxWidth: .infinity)
    }

    private func reloadAll(forceQuotas: Bool) async {
        guard !store.snapshot.hosts.isEmpty else { return }
        let reqHost = effectiveHostId
        let reqRange = selectedRange
        let reqHarness = selectedHarness
        summaryError = nil
        isLoadingSummary = true
        defer {
            if reqHost == effectiveHostId && reqRange == selectedRange && reqHarness == selectedHarness {
                isLoadingSummary = false
            }
        }
        do {
            let sum = try await store.client.getUsageSummary(hostId: reqHost, range: reqRange, harness: reqHarness)
            guard !Task.isCancelled,
                  reqHost == effectiveHostId,
                  reqRange == selectedRange,
                  reqHarness == selectedHarness else { return }
            store.usageSummary = sum
        } catch {
            guard !Task.isCancelled,
                  reqHost == effectiveHostId,
                  reqRange == selectedRange,
                  reqHarness == selectedHarness else { return }
            summaryError = SkeinErrorLocalizer.fromError(error).resolve(localeTag: locale)
        }
        await reloadQuotas(forceRefresh: forceQuotas)
    }

    private func reloadQuotas(forceRefresh: Bool) async {
        guard !store.snapshot.hosts.isEmpty else { return }
        let reqHost = effectiveHostId
        let reqRange = selectedRange
        let reqHarness = selectedHarness
        quotasError = nil
        isLoadingQuotas = true
        defer {
            if reqHost == effectiveHostId && reqRange == selectedRange && reqHarness == selectedHarness {
                isLoadingQuotas = false
            }
        }
        do {
            let q = try await store.client.getUsageQuotas(hostId: reqHost, harness: "", forceRefresh: forceRefresh)
            guard !Task.isCancelled,
                  reqHost == effectiveHostId,
                  reqRange == selectedRange,
                  reqHarness == selectedHarness else { return }
            store.usageQuotas = q
        } catch {
            guard !Task.isCancelled,
                  reqHost == effectiveHostId,
                  reqRange == selectedRange,
                  reqHarness == selectedHarness else { return }
            quotasError = SkeinErrorLocalizer.fromError(error).resolve(localeTag: locale)
        }
    }
}

// MARK: - Quota Entry Card

@MainActor
private struct QuotaEntryCardView: View {
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    let entry: HarnessQuotaSnapshot
    @State private var copiedCmd = false

    private var status: String {
        entry.status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    }

    private var displayName: String {
        entry.displayName.isEmpty ? HarnessRegistry.displayName(entry.harness) : entry.displayName
    }

    var body: some View {
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceSnug) {
            HStack(spacing: SkeinWidgetTokens.space2) {
                BrandLogoView(brandId: resolveHarnessBrandId(entry.harness), size: 18)
                VStack(alignment: .leading, spacing: 1) {
                    Text(displayName)
                        .font(.skein(size: 14.5, weight: .semibold))
                        .foregroundStyle(palette.text)
                    if !entry.plan.isEmpty || !entry.accountLabel.isEmpty {
                        Text([entry.plan, entry.accountLabel].filter { !$0.isEmpty }.joined(separator: " · "))
                            .font(.skein(size: 11.5))
                            .foregroundStyle(palette.textMuted)
                            .lineLimit(1)
                    }
                }
                Spacer()
                if entry.refreshing {
                    ProgressView().controlSize(.mini).tint(palette.accent)
                } else if entry.stale || status == ProtocolConstants.quotaStatusStale {
                    Text(skeinTr(locale, SkeinStr.usage_quota_stale_badge))
                        .font(.skein(size: 10.5, weight: .semibold))
                        .foregroundStyle(palette.badgeWarning)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(palette.badgeWarning.opacity(0.14), in: Capsule())
                } else if status == ProtocolConstants.quotaStatusReady {
                    Text(skeinTr(locale, SkeinStr.usage_quota_live_badge))
                        .font(.skein(size: 10.5, weight: .semibold))
                        .foregroundStyle(palette.badgeSuccess)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(palette.badgeSuccess.opacity(0.14), in: Capsule())
                }
            }

            if status == ProtocolConstants.quotaStatusAuthRequired {
                authRequiredView
            } else if status == ProtocolConstants.quotaStatusError && entry.windows.isEmpty {
                Text(entry.error.isEmpty ? skeinTr(locale, SkeinStr.usage_quota_status_error) : entry.error)
                    .font(.skein(size: 12.5))
                    .foregroundStyle(palette.badgeDeletion)
            } else if status == ProtocolConstants.quotaStatusUnsupported && entry.windows.isEmpty {
                Text(skeinTr(locale, SkeinStr.usage_quota_unsupported_body, displayName))
                    .font(.skein(size: 12.5))
                    .foregroundStyle(palette.textMuted)
            } else if entry.windows.isEmpty {
                Text(skeinTr(locale, SkeinStr.usage_quota_empty_windows))
                    .font(.skein(size: 12.5))
                    .foregroundStyle(palette.textMuted)
            } else {
                ForEach(entry.windows) { w in
                    quotaWindowRow(w)
                }
            }

            if entry.creditsUnlimited {
                Text(skeinTr(locale, SkeinStr.usage_quota_credits_unlimited))
                    .font(.skein(size: 11.5))
                    .foregroundStyle(palette.badgeSuccess)
            } else if !entry.creditsBalance.isEmpty {
                Text(skeinTr(locale, SkeinStr.usage_quota_credits_balance, entry.creditsBalance))
                    .font(.skeinMono(size: 11.5))
                    .foregroundStyle(palette.textMuted)
            }

            if entry.resetCreditsAvailable > 0 {
                Text(skeinTr(locale, SkeinStr.usage_quota_reset_credits, entry.resetCreditsAvailable))
                    .font(.skein(size: 11.5))
                    .foregroundStyle(palette.textMuted)
            }
        }
        .padding(SkeinWidgetTokens.space3)
        .background(palette.surface, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard))
        .overlay(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard)
                .strokeBorder(palette.borderSubtle, lineWidth: 0.75)
        )
    }

    private func quotaWindowRow(_ w: QuotaWindowDto) -> some View {
        let wStatus = w.status.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        let isResetPending = wStatus == ProtocolConstants.quotaWindowResetPending || (w.notReadSince?.isEmpty == false)
        let remPct = resolveQuotaRemainingPercent(w)
        let barColor: Color = {
            if wStatus == ProtocolConstants.quotaWindowExhausted { return palette.badgeDeletion }
            if wStatus == ProtocolConstants.quotaWindowWarning { return palette.badgeWarning }
            if isResetPending { return palette.textMuted }
            return palette.badgeSuccess
        }()
        let title = w.label.isEmpty ? resolveQuotaGroupLabel(w.group, locale: locale) : w.label

        return VStack(alignment: .leading, spacing: 4) {
            HStack {
                Text(title)
                    .font(.skein(size: 12.5, weight: .medium))
                    .foregroundStyle(palette.text)
                    .lineLimit(1)
                Spacer()
                if w.unlimited {
                    Text(skeinTr(locale, SkeinStr.usage_quota_unlimited))
                        .font(.skein(size: 11.5, weight: .semibold))
                        .foregroundStyle(palette.badgeSuccess)
                } else if isResetPending {
                    Text(skeinTr(locale, SkeinStr.usage_quota_reset_pending))
                        .font(.skein(size: 11.5))
                        .foregroundStyle(palette.textMuted)
                } else if wStatus == ProtocolConstants.quotaWindowExhausted {
                    Text(skeinTr(locale, SkeinStr.usage_quota_exhausted))
                        .font(.skein(size: 11.5, weight: .semibold))
                        .foregroundStyle(palette.badgeDeletion)
                } else if w.hasPercent {
                    Text(skeinTr(locale, SkeinStr.usage_quota_left_pct, formatQuotaPercentNumber(remPct)))
                        .font(.skeinMono(size: 11.5, weight: .semibold))
                        .foregroundStyle(barColor)
                } else if !w.displayText.isEmpty {
                    Text(w.displayText)
                        .font(.skeinMono(size: 11.5))
                        .foregroundStyle(palette.textMuted)
                }
            }

            if !w.unlimited && w.hasPercent && !isResetPending {
                ProgressView(value: remPct / 100.0)
                    .tint(barColor)
            }

            if let resetsAt = w.resetsAt, !resetsAt.isEmpty {
                TimelineView(.periodic(from: .now, by: 30)) { context in
                    let resetCountdown = formatQuotaResetCountdown(
                        resetsAtIso: resetsAt,
                        locale: locale,
                        now: context.date
                    )
                    if !resetCountdown.isEmpty {
                        Text(skeinTr(locale, SkeinStr.usage_quota_reset_in, resetCountdown))
                            .font(.skeinMono(size: 10.5))
                            .foregroundStyle(palette.textMuted)
                    }
                }
            }
        }
    }

    private var authRequiredView: some View {
        let cmd = quotaAuthLoginCommand(for: entry.harness)
        return VStack(alignment: .leading, spacing: 6) {
            Text(skeinTr(locale, quotaAuthHintKey(for: entry.harness)))
                .font(.skein(size: 12.5))
                .foregroundStyle(palette.textMuted)
            if !cmd.isEmpty {
                Button {
                    #if canImport(UIKit)
                    UIPasteboard.general.string = cmd
                    #endif
                    copiedCmd = true
                } label: {
                    Label(
                        skeinTr(locale, copiedCmd ? SkeinStr.usage_quota_copied_cmd : SkeinStr.usage_quota_copy_cmd, cmd),
                        systemImage: copiedCmd ? "checkmark" : "doc.on.doc"
                    )
                    .font(.skeinMono(size: 11.5, weight: .medium))
                    .foregroundStyle(palette.accent)
                    .padding(.horizontal, SkeinWidgetTokens.space2)
                    .frame(minHeight: 34)
                    .background(palette.surfaceInset, in: RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                    .frame(minWidth: 44, minHeight: 44)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
    }
}
