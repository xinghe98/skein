import SwiftUI
#if canImport(UIKit)
import UIKit
#endif

public struct ThreadTimelineView: View {
    @Environment(\.skeinTheme) private var theme
    let store: MobileClientStore
    let sessionID: String
    let onOpenApprovals: (String?) -> Void

    @State private var composerText: String = ""

    public init(
        store: MobileClientStore,
        sessionID: String,
        onOpenApprovals: @escaping (String?) -> Void = { _ in }
    ) {
        self.store = store
        self.sessionID = sessionID
        self.onOpenApprovals = onOpenApprovals
    }

    private var lang: SkeinLanguagePreference {
        store.languagePreference
    }

    private var session: Session? {
        store.snapshot.sessions[sessionID]
    }

    private var timeline: SessionTimeline {
        store.snapshot.timelines[sessionID] ?? SessionTimeline(sessionID: sessionID)
    }

    private var pendingApprovals: [ApprovalRequest] {
        store.snapshot.approvals[sessionID] ?? []
    }

    private var hostState: HostState? {
        store.hostForSession(sessionID)
    }

    private var isSyncingLocked: Bool {
        store.isSessionSyncing(sessionID)
    }

    public var body: some View {
        VStack(spacing: 0) {
            if let session {
                headerStrip(for: session)
            }

            ScrollViewReader { proxy in
                ScrollView {
                    let userMessages = timeline.messages.filter { $0.role == .user }
                    let assistantAndSystemMessages = timeline.messages.filter { $0.role != .user }
                    let isEmptyTimeline = timeline.messages.isEmpty
                        && timeline.thoughts.isEmpty
                        && timeline.workLog.isEmpty
                        && timeline.toolCalls.isEmpty
                        && timeline.optimistic.isEmpty
                        && timeline.lastError == nil

                    LazyVStack(alignment: .leading, spacing: 12) {
                        if isEmptyTimeline {
                            emptyTimelineCard
                        }

                        ForEach(userMessages) { message in
                            TimelineMessageCard(message: message, preference: lang)
                                .id(message.id)
                        }

                        if !timeline.thoughts.isEmpty {
                            ForEach(timeline.thoughts) { thought in
                                ThoughtDisclosureCard(thought: thought, preference: lang)
                            }
                        }

                        if !timeline.workLog.isEmpty {
                            sectionLabel(L10n.string(.timelineWorkLogSection, preference: lang))
                            ForEach(timeline.workLog) { entry in
                                WorkLogRowCard(entry: entry, preference: lang)
                            }
                        }

                        if !timeline.toolCalls.isEmpty {
                            sectionLabel(L10n.string(.timelineToolCallsSection, preference: lang))
                            ForEach(timeline.toolCalls) { toolCall in
                                ToolCallRowCard(toolCall: toolCall, preference: lang)
                            }
                        }

                        ForEach(assistantAndSystemMessages) { message in
                            TimelineMessageCard(message: message, preference: lang)
                                .id(message.id)
                        }

                        if let sessionError = timeline.lastError {
                            SessionErrorCallout(payload: sessionError, preference: lang)
                        }

                        ForEach(timeline.optimistic) { optimistic in
                            OptimisticBubbleCard(
                                message: optimistic,
                                preference: lang,
                                onRetry: {
                                    Task { await store.retryOptimistic(clientMsgID: optimistic.clientMsgID, in: sessionID) }
                                },
                                onDismiss: {
                                    Task { await store.dismissOptimistic(clientMsgID: optimistic.clientMsgID, in: sessionID) }
                                }
                            )
                            .id(optimistic.id)
                        }
                    }
                    .padding(16)
                }
                .onChange(of: timeline.messages.count) { _, _ in
                    if let lastID = timeline.messages.last?.id {
                        withAnimation(.easeOut(duration: 0.2)) {
                            proxy.scrollTo(lastID, anchor: .bottom)
                        }
                    }
                }
            }

            if let firstApproval = pendingApprovals.first {
                PinnedPendingApprovalStrip(
                    approval: firstApproval,
                    isSyncingLocked: isSyncingLocked,
                    preference: lang,
                    onDecide: { decision in
                        triggerHaptic(for: decision)
                        Task { await store.respondApproval(firstApproval, decision: decision) }
                    },
                    onOpenQueue: {
                        onOpenApprovals(firstApproval.approvalID)
                    }
                )
            }

            if let session {
                ChatComposerBar(
                    session: session,
                    text: $composerText,
                    actionMode: store.composerActionMode(for: session),
                    canCancel: store.canCancelTurn(for: session),
                    preference: lang,
                    onSubmit: {
                        let submitted = composerText
                        composerText = ""
                        Task { await store.sendComposerText(submitted, in: sessionID) }
                    },
                    onCancel: {
                        Task { await store.cancelActiveTurn(in: sessionID) }
                    }
                )
            }
        }
        .background(theme.background.ignoresSafeArea())
        .navigationTitle(session?.title ?? sessionID)
        .navigationBarTitleDisplayMode(.inline)
        .toolbarBackground(theme.headerBg, for: .navigationBar)
    }

    private var emptyTimelineCard: some View {
        VStack(spacing: 10) {
            Image(systemName: "bubble.left.and.text.bubble.right")
                .font(.system(size: 30))
                .foregroundStyle(theme.accent)
            Text(L10n.string(.timelineEmptyTitle, preference: lang))
                .font(.headline)
                .foregroundStyle(theme.text)
            Text(L10n.string(.timelineEmptyBody, preference: lang))
                .font(.subheadline)
                .foregroundStyle(theme.textMuted)
                .multilineTextAlignment(.center)
        }
        .frame(maxWidth: .infinity)
        .padding(24)
        .skeinCard()
    }

    private func headerStrip(for session: Session) -> some View {
        HStack(spacing: 8) {
            if let hostState {
                Text(hostState.host.name)
                    .font(SkeinTypography.monoCaption2.weight(.semibold))
                    .foregroundStyle(theme.text)
                Text("·")
                    .foregroundStyle(theme.textMuted)
            }

            Text(session.harness.rawValue)
                .font(SkeinTypography.monoCaption2.weight(.semibold))
                .foregroundStyle(theme.accent)

            if let model = session.model, !model.isEmpty {
                Text(model)
                    .font(SkeinTypography.monoCaption2)
                    .foregroundStyle(theme.textMuted)
                    .lineLimit(1)
            }

            Spacer()

            HStack(spacing: 4) {
                Text("+\(session.additions)")
                    .foregroundStyle(theme.badgeAddition)
                Text("-\(session.deletions)")
                    .foregroundStyle(theme.badgeDeletion)
            }
            .font(SkeinTypography.monoCaption2.weight(.semibold))
            .monospacedDigit()
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 8)
        .background(theme.headerBg)
        .overlay(alignment: .bottom) {
            Rectangle()
                .fill(theme.border)
                .frame(height: theme.borderWidth)
        }
    }

    private func sectionLabel(_ title: String) -> some View {
        Text(title.uppercased())
            .font(SkeinTypography.monoCaption2.weight(.semibold))
            .foregroundStyle(theme.textMuted)
            .padding(.top, 2)
    }

    private func triggerHaptic(for decision: ApprovalDecision) {
        #if canImport(UIKit)
        let style: UIImpactFeedbackGenerator.FeedbackStyle = (decision == .deny) ? .heavy : .medium
        let generator = UIImpactFeedbackGenerator(style: style)
        generator.prepare()
        generator.impactOccurred()
        #endif
    }
}

// MARK: - Custom Markdown + Fenced Monospace Code Renderer

public struct MarkdownBlockView: View {
    @Environment(\.skeinTheme) private var theme
    let source: String
    let preference: SkeinLanguagePreference

    private enum Segment: Identifiable {
        case prose(id: Int, text: String)
        case code(id: Int, language: String, code: String)

        var id: Int {
            switch self {
            case .prose(let id, _), .code(let id, _, _): return id
            }
        }
    }

    public init(source: String, preference: SkeinLanguagePreference) {
        self.source = source
        self.preference = preference
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            ForEach(parseSegments()) { segment in
                switch segment {
                case .prose(_, let text):
                    proseView(text)
                case .code(_, let language, let code):
                    fencedCodeBlock(language: language, code: code)
                }
            }
        }
    }

    @ViewBuilder
    private func proseView(_ text: String) -> some View {
        let lines = text.components(separatedBy: .newlines)
        VStack(alignment: .leading, spacing: 5) {
            ForEach(Array(lines.enumerated()), id: \.offset) { idx, line in
                let trimmed = line.trimmingCharacters(in: .whitespaces)
                if trimmed.isEmpty {
                    if idx > 0 && idx < lines.count - 1 {
                        Spacer().frame(height: 8)
                    }
                } else if trimmed.hasPrefix("### ") {
                    inlineMarkdownText(String(trimmed.dropFirst(4)))
                        .font(.subheadline.weight(.bold))
                        .foregroundStyle(theme.text)
                } else if trimmed.hasPrefix("## ") {
                    inlineMarkdownText(String(trimmed.dropFirst(3)))
                        .font(.headline.weight(.bold))
                        .foregroundStyle(theme.text)
                } else if trimmed.hasPrefix("# ") {
                    inlineMarkdownText(String(trimmed.dropFirst(2)))
                        .font(.title3.weight(.bold))
                        .foregroundStyle(theme.text)
                } else if trimmed.hasPrefix("- ") || trimmed.hasPrefix("* ") {
                    HStack(alignment: .top, spacing: 6) {
                        Text("•")
                            .font(.subheadline.weight(.bold))
                            .foregroundStyle(theme.accent)
                        inlineMarkdownText(String(trimmed.dropFirst(2)))
                            .font(.subheadline)
                            .foregroundStyle(theme.text)
                    }
                } else if let ordered = parseOrderedListItem(trimmed) {
                    HStack(alignment: .top, spacing: 6) {
                        Text(ordered.marker)
                            .font(.subheadline.weight(.semibold))
                            .monospacedDigit()
                            .foregroundStyle(theme.accent)
                        inlineMarkdownText(ordered.content)
                            .font(.subheadline)
                            .foregroundStyle(theme.text)
                    }
                } else {
                    inlineMarkdownText(line)
                        .font(.subheadline)
                        .foregroundStyle(theme.text)
                }
            }
        }
    }

    private func parseOrderedListItem(_ trimmed: String) -> (marker: String, content: String)? {
        guard let dotIndex = trimmed.firstIndex(of: ".") else { return nil }
        let digits = trimmed[..<dotIndex]
        guard !digits.isEmpty, digits.allSatisfy(\.isNumber) else { return nil }
        let afterDot = trimmed.index(after: dotIndex)
        guard afterDot < trimmed.endIndex, trimmed[afterDot] == " " else { return nil }
        let content = String(trimmed[trimmed.index(after: afterDot)...]).trimmingCharacters(in: .whitespaces)
        return ("\(digits).", content)
    }

    private func inlineMarkdownText(_ content: String) -> Text {
        let options = AttributedString.MarkdownParsingOptions(
            interpretedSyntax: .inlineOnlyPreservingWhitespace
        )
        if let attributed = try? AttributedString(markdown: content, options: options) {
            return Text(attributed)
        }
        return Text(content)
    }

    private func fencedCodeBlock(language: String, code: String) -> some View {
        let isDiff = language.lowercased() == "diff"
        return VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text(language.isEmpty ? "code" : language)
                    .font(SkeinTypography.monoCaption2.weight(.semibold))
                    .foregroundStyle(theme.textMuted)
                Spacer()
                Button {
                    #if canImport(UIKit)
                    UIPasteboard.general.string = code
                    #endif
                } label: {
                    Label(L10n.string(.commonCopy, preference: preference), systemImage: "doc.on.doc")
                        .font(.caption2.weight(.medium))
                        .foregroundStyle(theme.accent)
                        .padding(.horizontal, 8)
                        .frame(minWidth: 44, minHeight: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
            .padding(.leading, 10)
            .padding(.trailing, 2)
            .background(theme.headerBg)
            .overlay(alignment: .bottom) {
                Rectangle()
                    .fill(theme.borderSubtle)
                    .frame(height: theme.borderWidth)
            }

            ScrollView(.horizontal, showsIndicators: true) {
                if isDiff {
                    VStack(alignment: .leading, spacing: 2) {
                        let lines = code.components(separatedBy: .newlines)
                        ForEach(Array(lines.enumerated()), id: \.offset) { _, line in
                            Text(line.isEmpty ? " " : line)
                                .font(SkeinTypography.monoCaption)
                                .foregroundStyle(SkeinFormatting.diffLineColor(for: line, theme: theme))
                        }
                    }
                    .textSelection(.enabled)
                    .padding(10)
                } else {
                    Text(code)
                        .font(SkeinTypography.monoCaption)
                        .foregroundStyle(theme.text)
                        .textSelection(.enabled)
                        .padding(10)
                }
            }
        }
        .skeinCard(background: theme.surfaceInset, cornerRadius: theme.cornerRadius)
    }

    private func parseSegments() -> [Segment] {
        var result: [Segment] = []
        var currentProse: [String] = []
        var currentCode: [String] = []
        var codeLanguage = ""
        var inCodeBlock = false
        var segmentID = 0

        let lines = source.components(separatedBy: .newlines)
        for line in lines {
            let trimmed = line.trimmingCharacters(in: .whitespaces)
            if trimmed.hasPrefix("```") {
                if !inCodeBlock {
                    let proseJoined = currentProse.joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
                    if !proseJoined.isEmpty {
                        result.append(.prose(id: segmentID, text: proseJoined))
                        segmentID += 1
                    }
                    currentProse.removeAll()
                    codeLanguage = String(trimmed.dropFirst(3)).trimmingCharacters(in: .whitespaces)
                    currentCode.removeAll()
                    inCodeBlock = true
                } else {
                    result.append(.code(id: segmentID, language: codeLanguage, code: currentCode.joined(separator: "\n")))
                    segmentID += 1
                    currentCode.removeAll()
                    codeLanguage = ""
                    inCodeBlock = false
                }
            } else if inCodeBlock {
                currentCode.append(line)
            } else {
                currentProse.append(line)
            }
        }

        if inCodeBlock {
            result.append(.code(id: segmentID, language: codeLanguage, code: currentCode.joined(separator: "\n")))
        } else {
            let proseJoined = currentProse.joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
            if !proseJoined.isEmpty {
                result.append(.prose(id: segmentID, text: proseJoined))
            }
        }
        return result
    }
}

// MARK: - Subcomponents

private struct ThoughtDisclosureCard: View {
    @Environment(\.skeinTheme) private var theme
    let thought: ThoughtBlock
    let preference: SkeinLanguagePreference
    @State private var isExpanded: Bool = false

    private var titleText: String {
        if let durationMs = thought.durationMs, durationMs > 0 {
            let seconds = String(format: "%.1f", Double(durationMs) / 1000.0)
            return L10n.string(.timelineThoughtLabel, preference: preference, args: ["seconds": seconds])
        }
        return L10n.string(.timelineThoughtStreaming, preference: preference)
    }

    var body: some View {
        DisclosureGroup(isExpanded: $isExpanded) {
            Text(thought.content)
                .font(.caption)
                .foregroundStyle(theme.textMuted)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.top, 6)
                .textSelection(.enabled)
        } label: {
            HStack(spacing: 6) {
                Image(systemName: thought.completed ? "brain.head.profile" : "ellipsis.circle")
                    .font(.caption)
                    .foregroundStyle(theme.statusSteer)
                Text(titleText)
                    .font(.caption.weight(.semibold))
                    .monospacedDigit()
                    .foregroundStyle(theme.textMuted)
            }
        }
        .tint(theme.textMuted)
        .padding(12)
        .skeinCard(background: theme.surfaceInset)
    }
}

private struct WorkLogRowCard: View {
    @Environment(\.skeinTheme) private var theme
    let entry: WorkLogEntry
    let preference: SkeinLanguagePreference

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 8) {
                Image(systemName: iconName)
                    .font(.caption)
                    .foregroundStyle(theme.accent)
                Text(entry.title)
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(theme.text)
                    .lineLimit(2)
                Spacer(minLength: 4)
                if let adds = entry.additions, let dels = entry.deletions, (adds > 0 || dels > 0) {
                    HStack(spacing: 4) {
                        Text("+\(adds)").foregroundStyle(theme.badgeAddition)
                        Text("-\(dels)").foregroundStyle(theme.badgeDeletion)
                    }
                    .font(SkeinTypography.monoCaption2.weight(.semibold))
                    .monospacedDigit()
                }
                Text(L10n.workStatusLabel(entry.status, preference: preference))
                    .font(SkeinTypography.monoCaption2)
                    .lineLimit(1)
                    .foregroundStyle(statusColor)
            }

            if let paths = entry.filePaths, !paths.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        ForEach(paths, id: \.self) { path in
                            Text(path)
                                .font(SkeinTypography.monoCaption2)
                                .foregroundStyle(theme.textMuted)
                                .padding(.horizontal, 6)
                                .padding(.vertical, 3)
                                .skeinPill(fill: theme.surface, stroke: theme.borderSubtle)
                        }
                    }
                }
            }
        }
        .padding(10)
        .skeinCard(background: theme.surfaceInset)
    }

    private var iconName: String {
        switch entry.kind {
        case "edit": return "pencil.line"
        case "read": return "doc.text"
        case "search": return "magnifyingglass"
        case "command": return "terminal"
        default: return "cpu"
        }
    }

    private var statusColor: Color {
        switch entry.status {
        case "done": return theme.badgeSuccess
        case "failed": return theme.badgeDeletion
        case "running": return theme.statusInfo
        default: return theme.badgeWarning
        }
    }
}

private struct ToolCallRowCard: View {
    @Environment(\.skeinTheme) private var theme
    let toolCall: ToolCallState
    let preference: SkeinLanguagePreference
    @State private var showOutput = false

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 8) {
                Image(systemName: "wrench.and.screwdriver")
                    .font(.caption)
                    .foregroundStyle(theme.statusInfo)
                Text(toolCall.name)
                    .font(SkeinTypography.monoCaption.weight(.semibold))
                    .foregroundStyle(theme.text)
                    .lineLimit(1)

                Text(toolCall.kind)
                    .font(SkeinTypography.monoCaption2)
                    .foregroundStyle(theme.textMuted)
                    .lineLimit(1)

                Spacer(minLength: 4)

                Text(localizedStatus)
                    .font(SkeinTypography.monoCaption2.weight(.semibold))
                    .lineLimit(1)
                    .foregroundStyle(statusColor)
                    .padding(.horizontal, 7)
                    .padding(.vertical, 2)
                    .skeinPill(fill: theme.surface, stroke: statusColor.opacity(0.35))
            }

            if let locations = toolCall.locations, !locations.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        ForEach(locations, id: \.self) { loc in
                            Text(loc.formattedReference)
                                .font(SkeinTypography.monoCaption2)
                                .foregroundStyle(theme.accent)
                                .padding(.horizontal, 7)
                                .padding(.vertical, 3)
                                .skeinPill(fill: theme.surface, stroke: theme.borderSubtle)
                                .textSelection(.enabled)
                        }
                    }
                }
            }

            if let output = toolCall.output, !output.isEmpty {
                DisclosureGroup(isExpanded: $showOutput) {
                    ScrollView(.horizontal, showsIndicators: true) {
                        Text(output)
                            .font(SkeinTypography.monoCaption2)
                            .foregroundStyle(theme.textMuted)
                            .textSelection(.enabled)
                    }
                    .padding(.top, 4)
                } label: {
                    Text(output.components(separatedBy: .newlines).first ?? "")
                        .font(SkeinTypography.monoCaption2)
                        .foregroundStyle(theme.textMuted)
                        .lineLimit(1)
                }
                .tint(theme.textMuted)
            }
        }
        .padding(10)
        .skeinCard(background: theme.surfaceInset)
    }

    private var localizedStatus: String {
        L10n.workStatusLabel(toolCall.status, preference: preference)
    }

    private var statusColor: Color {
        switch toolCall.status {
        case "done": return theme.badgeSuccess
        case "failed": return theme.badgeDeletion
        case "running": return theme.statusInfo
        default: return theme.badgeWarning
        }
    }
}

private struct TimelineMessageCard: View {
    @Environment(\.skeinTheme) private var theme
    let message: TimelineMessage
    let preference: SkeinLanguagePreference

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Text(roleLabel)
                    .font(SkeinTypography.monoCaption2.weight(.bold))
                    .foregroundStyle(roleColor)

                if message.steered == true {
                    Text(L10n.string(.timelineSteeredBadge, preference: preference))
                        .font(.caption2.weight(.semibold))
                        .lineLimit(1)
                        .foregroundStyle(theme.statusSteer)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .skeinPill(fill: theme.surfaceInset, stroke: theme.statusSteer.opacity(0.35))
                }

                if message.streaming == true {
                    HStack(spacing: 4) {
                        ProgressView()
                            .controlSize(.mini)
                        Text(L10n.string(.timelineStreamingBadge, preference: preference))
                            .font(.caption2.weight(.medium))
                            .lineLimit(1)
                    }
                    .foregroundStyle(theme.badgeSuccess)
                }

                Spacer()

                Text("#\(message.seq)")
                    .font(SkeinTypography.monoCaption2)
                    .monospacedDigit()
                    .foregroundStyle(theme.textMuted)
            }

            MarkdownBlockView(source: message.content, preference: preference)

            if let attachments = message.attachments, !attachments.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        ForEach(attachments, id: \.self) { att in
                            let ref = FileLocation(path: att.path ?? att.kind, startLine: att.startLine, endLine: att.endLine).formattedReference
                            Label(ref, systemImage: "paperclip")
                                .font(SkeinTypography.monoCaption2)
                                .foregroundStyle(theme.textMuted)
                                .padding(.horizontal, 7)
                                .padding(.vertical, 3)
                                .skeinPill(fill: theme.surfaceInset, stroke: theme.borderSubtle)
                        }
                    }
                }
            }
        }
        .padding(14)
        .skeinCard(background: message.role == .user ? theme.surfaceHover : theme.surface)
    }

    private var roleLabel: String {
        switch message.role {
        case .user: return L10n.string(.timelineRoleUser, preference: preference)
        case .assistant: return L10n.string(.timelineRoleAssistant, preference: preference)
        case .system: return L10n.string(.timelineRoleSystem, preference: preference)
        }
    }

    private var roleColor: Color {
        switch message.role {
        case .user: return theme.accent
        case .assistant: return theme.badgeSuccess
        case .system: return theme.textMuted
        }
    }
}

private struct SessionErrorCallout: View {
    @Environment(\.skeinTheme) private var theme
    let payload: SessionErrorPayload
    let preference: SkeinLanguagePreference

    var body: some View {
        let color = payload.recoverable ? theme.badgeWarning : theme.badgeDeletion
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                Label(L10n.string(.timelineErrorTitle, preference: preference), systemImage: "exclamationmark.triangle.fill")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(color)
                Spacer()
                Text(payload.recoverable
                    ? L10n.string(.timelineRecoverable, preference: preference)
                    : L10n.string(.timelineFatal, preference: preference))
                    .font(SkeinTypography.monoCaption2.weight(.semibold))
                    .foregroundStyle(color)
            }

            Text(L10n.formatRPCError(payload.error, preference: preference))
                .font(.caption)
                .foregroundStyle(theme.text)
        }
        .padding(12)
        .skeinCard(background: theme.sidebarBg, border: color)
    }
}

private struct OptimisticBubbleCard: View {
    @Environment(\.skeinTheme) private var theme
    let message: OptimisticMessage
    let preference: SkeinLanguagePreference
    let onRetry: () -> Void
    let onDismiss: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(message.text)
                .font(.subheadline)
                .foregroundStyle(theme.text)

            if message.deliveryFailed {
                HStack(spacing: 10) {
                    Button(action: onRetry) {
                        Text(L10n.string(.optimisticDeliveryFailed, preference: preference))
                            .font(.caption.weight(.semibold))
                            .foregroundStyle(theme.badgeDeletion)
                            .frame(minHeight: 44, alignment: .leading)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)

                    Spacer()

                    Button(action: onDismiss) {
                        Text(L10n.string(.commonDismiss, preference: preference))
                            .font(.caption.weight(.medium))
                            .lineLimit(1)
                    }
                    .buttonStyle(
                        SkeinSecondaryButtonStyle(
                            foreground: theme.text,
                            borderColor: theme.borderControl,
                            minHeight: 44
                        )
                    )
                }
            } else {
                HStack(spacing: 6) {
                    ProgressView()
                        .controlSize(.mini)
                    Text(L10n.string(.optimisticPending, preference: preference))
                        .font(.caption)
                        .foregroundStyle(theme.textMuted)
                }
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .skeinCard(
            background: theme.surfaceHover,
            border: message.deliveryFailed ? theme.badgeDeletion : theme.accent.opacity(0.6)
        )
    }
}

private struct PinnedPendingApprovalStrip: View {
    @Environment(\.skeinTheme) private var theme
    let approval: ApprovalRequest
    let isSyncingLocked: Bool
    let preference: SkeinLanguagePreference
    let onDecide: (ApprovalDecision) -> Void
    let onOpenQueue: () -> Void

    private var summaryText: String {
        if let cmd = approval.command, !cmd.isEmpty { return cmd }
        if let file = approval.filePath, !file.isEmpty { return file }
        return approval.approvalID
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Label(L10n.string(.approvalPendingStripTitle, preference: preference), systemImage: "hand.raised.fill")
                    .font(.caption.weight(.bold))
                    .foregroundStyle(theme.badgeWarning)
                Spacer()
                Button(action: onOpenQueue) {
                    Text(L10n.string(.approvalReviewAll, preference: preference))
                        .font(.caption2.weight(.semibold))
                        .foregroundStyle(theme.accent)
                        .frame(minWidth: 44, minHeight: 44, alignment: .trailing)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
            .padding(.vertical, -8)

            Text(summaryText)
                .font(SkeinTypography.monoCaption)
                .foregroundStyle(theme.text)
                .lineLimit(2)

            if isSyncingLocked {
                Text(L10n.string(.approvalSyncingLocked, preference: preference))
                    .font(.caption2.weight(.semibold))
                    .foregroundStyle(theme.badgeWarning)
            }

            HStack(spacing: 8) {
                Button {
                    onDecide(.approveOnce)
                } label: {
                    Text(L10n.string(.approvalApprove, preference: preference))
                        .font(.caption.weight(.semibold))
                        .lineLimit(1)
                        .minimumScaleFactor(0.85)
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(
                    SkeinPrimaryButtonStyle(
                        fill: theme.badgeSuccess,
                        foreground: theme.accentText,
                        minHeight: 44,
                        horizontalPadding: 8
                    )
                )
                .disabled(isSyncingLocked)

                Button {
                    onDecide(.approveSession)
                } label: {
                    Text(L10n.string(.approvalAlways, preference: preference))
                        .font(.caption.weight(.semibold))
                        .lineLimit(1)
                        .minimumScaleFactor(0.85)
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(
                    SkeinSecondaryButtonStyle(
                        foreground: theme.text,
                        borderColor: theme.borderControl,
                        minHeight: 44,
                        horizontalPadding: 8
                    )
                )
                .disabled(isSyncingLocked)

                Button(role: .destructive) {
                    onDecide(.deny)
                } label: {
                    Text(L10n.string(.approvalDeny, preference: preference))
                        .font(.caption.weight(.semibold))
                        .lineLimit(1)
                        .minimumScaleFactor(0.85)
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(
                    SkeinSecondaryButtonStyle(
                        foreground: theme.badgeDeletion,
                        borderColor: theme.badgeDeletion.opacity(0.7),
                        minHeight: 44,
                        horizontalPadding: 8
                    )
                )
                .disabled(isSyncingLocked)
            }
        }
        .padding(12)
        .background(theme.surface)
        .overlay(alignment: .top) {
            Rectangle()
                .fill(isSyncingLocked ? theme.borderSubtle : theme.badgeWarning)
                .frame(height: theme.borderWidth)
        }
    }
}

private struct ChatComposerBar: View {
    @Environment(\.skeinTheme) private var theme
    let session: Session
    @Binding var text: String
    let actionMode: ComposerActionMode
    let canCancel: Bool
    let preference: SkeinLanguagePreference
    let onSubmit: () -> Void
    let onCancel: () -> Void

    private var isInputDisabled: Bool {
        actionMode == .steerUnsupported
    }

    private var placeholder: String {
        switch actionMode {
        case .send:
            return L10n.string(.composerPlaceholderAsk, preference: preference)
        case .steerEnabled:
            return L10n.string(.composerPlaceholderSteer, preference: preference)
        case .steerUnsupported:
            return L10n.string(.capUnsupportedNote, preference: preference)
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if actionMode == .steerUnsupported {
                Text(L10n.string(.capUnsupportedSteer, preference: preference))
                    .font(.caption2)
                    .foregroundStyle(theme.badgeWarning)
            }

            HStack(alignment: .bottom, spacing: 8) {
                TextField(placeholder, text: $text, axis: .vertical)
                    .lineLimit(1...4)
                    .font(.subheadline)
                    .foregroundStyle(theme.text)
                    .padding(.horizontal, 12)
                    .padding(.vertical, 10)
                    .frame(minHeight: 44)
                    .skeinCard(
                        background: theme.surfaceInset,
                        border: theme.borderControl,
                        cornerRadius: theme.cornerRadius
                    )
                    .disabled(isInputDisabled)

                if session.status == .running {
                    Button(action: onCancel) {
                        Text(L10n.string(.composerStop, preference: preference))
                            .font(.caption.weight(.semibold))
                            .lineLimit(1)
                    }
                    .buttonStyle(
                        SkeinSecondaryButtonStyle(
                            foreground: theme.badgeDeletion,
                            borderColor: theme.badgeDeletion.opacity(0.75),
                            minHeight: 44,
                            horizontalPadding: 10
                        )
                    )
                    .disabled(!canCancel)
                    .help(canCancel ? "" : L10n.string(.capUnsupportedCancel, preference: preference))
                }

                Button(action: onSubmit) {
                    Text(actionMode == .send
                        ? L10n.string(.composerSend, preference: preference)
                        : L10n.string(.composerSteer, preference: preference))
                        .font(.caption.weight(.semibold))
                        .lineLimit(1)
                }
                .buttonStyle(
                    SkeinPrimaryButtonStyle(
                        fill: actionMode == .steerEnabled ? theme.statusSteer : theme.accent,
                        foreground: theme.accentText,
                        minHeight: 44,
                        horizontalPadding: 14
                    )
                )
                .disabled(isInputDisabled || text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
        }
        .padding(12)
        .background(theme.composerBg)
        .overlay(alignment: .top) {
            Rectangle()
                .fill(theme.borderSubtle)
                .frame(height: theme.borderWidth)
        }
    }
}

#Preview("Thread Timeline") {
    let store = MobileClientStore.demoPreview()
    return NavigationStack {
        ThreadTimelineView(store: store, sessionID: "sess-ssh-pinning")
    }
    .environment(\.skeinTheme, store.selectedTheme.palette)
    .preferredColorScheme(.dark)
}
