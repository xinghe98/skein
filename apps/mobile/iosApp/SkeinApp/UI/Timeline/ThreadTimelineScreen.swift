import Foundation
import SwiftUI
import UIKit

// MARK: - SkeinAppStore Timeline Convenience Helpers

private let timelineWideReadingDefaultsKey = "skein.timeline.wideReading"

extension SkeinAppStore {
    public var timelineWideReading: Bool {
        get { UserDefaults.standard.bool(forKey: timelineWideReadingDefaultsKey) }
        set {
            UserDefaults.standard.set(newValue, forKey: timelineWideReadingDefaultsKey)
            objectWillChange.send()
        }
    }

    public func toggleSessionPinned(_ session: Session) {
        Task {
            do {
                try await client.setSessionState(
                    hostId: session.hostId,
                    sessionId: session.id,
                    pinned: !session.pinned
                )
            } catch {
                showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }

    public func setSessionArchived(_ session: Session, archived: Bool) {
        Task {
            do {
                try await client.archiveSession(
                    hostId: session.hostId,
                    sessionId: session.id,
                    archived: archived
                )
            } catch {
                showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }

    public func sendTurnWithAttachments(
        session: Session,
        prompt: String,
        attachments: [ContextAttachment],
        delivery: String
    ) async throws {
        _ = try await client.sendTurnWithDelivery(
            hostId: session.hostId,
            sessionId: session.id,
            prompt: prompt,
            attachments: attachments,
            delivery: delivery
        )
    }
}

private struct AttachmentPreviewTarget: Identifiable, Sendable {
    let hostId: String
    let projectId: String
    let worktreeId: String
    let filePath: String
    let startLine: Int
    let endLine: Int

    var id: String { "\(hostId):\(projectId):\(worktreeId):\(filePath):\(startLine):\(endLine)" }
}

// MARK: - ThreadTimelineScreen (Exported Entry Point)

@MainActor
public struct ThreadTimelineScreen: View {
    public let sessionId: String?

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private static let bottomSentinelId = "__bottom__"

    // Active thread UI state
    @State private var composerText = ""
    @State private var composerAttachments: [ContextAttachment] = []
    @State private var showSearch = false
    @State private var searchQuery = ""
    @State private var searchMatchIndex = 0
    @State private var showCommitSheet = false
    @State private var showPtySheet = false
    @State private var showRenameSheet = false
    @State private var showHandoffSheet = false
    @State private var showMemoriesSheet = false
    @State private var showOutlineSheet = false
    @State private var showPeersSheet = false
    @State private var previewAttachmentTarget: AttachmentPreviewTarget?
    @State private var openModelPickerSignal = false
    @State private var isNearBottom = true
    @State private var pendingScrollTarget: String?
    @State private var scrollToBottomToken = UUID()
    @State private var didInitialScrollForSession: String? = nil

    // New Draft Thread state (when sessionId == nil)
    @State private var draftHostId = ""
    @State private var draftProjectId = ""
    @State private var draftWorktreeId = ""
    @State private var draftCreateWorktree = false
    @State private var draftHarness = ""
    @State private var draftModel = ""
    @State private var draftEffort = ""
    @State private var draftAccessMode = ""
    @State private var draftCreating = false
    @State private var loadedDraftKey: String? = nil
    @State private var loadedSessionComposerId: String? = nil
    @State private var draftWorktreesFallback: [WorktreeInfo] = []

    public init(sessionId: String?) {
        self.sessionId = sessionId
    }

    // MARK: Derived Models

    private var session: Session? {
        guard let sid = sessionId, !sid.isEmpty else { return nil }
        return store.snapshot.sessions[sid]
    }

    private var timeline: SessionTimeline? {
        guard let sid = sessionId, !sid.isEmpty else { return nil }
        return store.snapshot.timelines[sid]
    }

    private var project: Project? {
        let pid = session?.projectId ?? draftProjectId
        guard !pid.isEmpty else { return nil }
        return store.snapshot.projects.first(where: { $0.id == pid })
    }

    private var hostState: HostState? {
        let hid = session?.hostId ?? draftHostId
        if !hid.isEmpty, let match = store.snapshot.hosts.first(where: { $0.host.id == hid }) {
            return match
        }
        return store.snapshot.hosts.first(where: \.isLive) ?? store.snapshot.hosts.first
    }

    private var worktree: WorktreeInfo? {
        let pid = session?.projectId ?? draftProjectId
        let wid = session?.worktreeId ?? draftWorktreeId
        let list = store.snapshot.worktrees[pid] ?? []
        if !wid.isEmpty, let match = list.first(where: { $0.id == wid }) { return match }
        return list.first(where: \.isMain) ?? list.first
    }

    private var diffPayload: DiffUpdatedPayload? {
        guard let wid = worktree?.id ?? session?.worktreeId, !wid.isEmpty else { return nil }
        return store.snapshot.diffForWorktree(wid)
    }

    private var planSteps: [PlanStep] {
        guard let sid = sessionId else { return [] }
        return store.snapshot.plans[sid] ?? []
    }

    private var pendingApprovals: [ApprovalRequest] {
        guard let sid = sessionId else { return [] }
        return store.snapshot.approvals[sid] ?? []
    }

    private var activeSubagents: [ActiveSubagentItem] {
        guard let sid = sessionId else { return [] }
        return store.activeSubagentsByParent[sid] ?? []
    }

    private var isRunning: Bool {
        isSessionEffectivelyRunning(session: session, timeline: timeline)
    }

    private var activeTurnId: String {
        if let tl = timeline {
            if let open = tl.turns.values.first(where: { !$0.completed && !$0.turnId.isEmpty }) {
                return open.turnId
            }
            if let lastMsg = tl.messages.last(where: { $0.streaming && !$0.turnId.isEmpty }) {
                return lastMsg.turnId
            }
        }
        return ""
    }

    private var rawRenderItems: [TimelineRenderItemDto] {
        guard let sid = sessionId, !sid.isEmpty else { return [] }
        if store.activeThreadSessionId == sid && !store.activeTimelineItems.isEmpty {
            return store.activeTimelineItems
        }
        return Self.buildFallbackRenderItems(timeline: timeline, session: session)
    }

    private var renderItems: [TimelineRenderItemDto] {
        let q = showSearch ? searchQuery.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() : ""
        return rawRenderItems.filter { item in
            if item.kind != ProtocolConstants.timelineKindSessionError {
                return true
            }
            guard !q.isEmpty else { return false }
            return timelineItemMatchesQuery(item, lowercasedQuery: q)
        }
    }

    private var visibleTimeline: SessionTimeline? {
        guard let sid = sessionId, !sid.isEmpty, var tl = timeline else { return nil }
        if let payload = tl.lastError {
            let key = "\(payload.error.errorCode):\(payload.error.message)"
            if store.isSessionErrorDismissed(sessionId: sid, key: key) {
                tl.lastError = nil
            }
        }
        return tl
    }

    private var contextUsage: ContextWindowUsage? {
        guard let tl = timeline else { return nil }
        let activeHarness = session?.harness ?? draftHarness
        let lastWithUsage = tl.turns.values
            .filter { ($0.usage?.contextTokens ?? 0) > 0 || ($0.usage?.effectiveTotalTokens(harness: activeHarness) ?? 0) > 0 }
            .sorted { $0.completedSeq < $1.completedSeq }
            .last
        guard let turn = lastWithUsage, let usage = turn.usage else { return nil }
        let used = usage.contextTokens > 0 ? usage.contextTokens : usage.effectiveTotalTokens(harness: activeHarness)
        let currentModel = session?.model ?? draftModel
        let catalogMax = hostState?.harnesses
            .flatMap(\.models)
            .first(where: { $0.id == currentModel })?.contextWindow ?? 0
        let modelMax: Int64
        if catalogMax > 0 {
            modelMax = catalogMax
        } else if usage.contextWindow > 0 && (currentModel.isEmpty || turn.model.isEmpty || turn.model == currentModel) {
            modelMax = usage.contextWindow
        } else {
            modelMax = 0
        }
        guard modelMax > 0 else { return nil }
        let ratio = min(max(Double(used) / Double(modelMax), 0), 1)
        let level: String = ratio >= 0.9 ? "critical" : (ratio >= 0.7 ? "warning" : "normal")
        return ContextWindowUsage(
            usedTokens: used,
            maxTokens: modelMax,
            ratio: ratio,
            percent: (ratio * 1000).rounded() / 10,
            level: level,
            modelId: currentModel,
            isEstimated: usage.contextTokens <= 0,
            isLive: isRunning
        )
    }

    private func timelineItemMatchesQuery(_ item: TimelineRenderItemDto, lowercasedQuery q: String) -> Bool {
        var parts: [String] = [
            item.message?.content ?? "",
            item.peerMessage?.body ?? "",
            item.peerMessage?.fromTitle ?? "",
            item.peerMessage?.toTitle ?? "",
            item.peerTrigger?.body ?? "",
            item.peerTrigger?.fromTitle ?? "",
            item.optimistic?.text ?? "",
            item.thoughts.map(\.content).joined(separator: " ")
        ]
        if let err = item.sessionError?.error {
            parts.append(err.errorCode)
            parts.append(err.message)
            parts.append(SkeinErrorLocalizer.fromRpcError(err).resolve(localeTag: locale))
        }
        return parts.joined(separator: "\n").lowercased().contains(q)
    }

    private var searchMatchingKeys: [String] {
        let q = searchQuery.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !q.isEmpty else { return [] }
        return renderItems.compactMap { item in
            timelineItemMatchesQuery(item, lowercasedQuery: q) ? item.key : nil
        }
    }

    private var outlineTargets: [OutlineTargetItem] {
        var out: [OutlineTargetItem] = []
        for item in renderItems where item.kind == ProtocolConstants.timelineKindAssistantTurn {
            guard let content = item.message?.content, !content.isEmpty else { continue }
            for heading in extractMarkdownOutline(content) {
                out.append(OutlineTargetItem(scrollKey: item.key, heading: heading))
            }
        }
        return out
    }

    private var liveStatus: TimelineLiveStatus {
        TimelineLiveStatus.resolve(
            session: session,
            timeline: timeline,
            activitySummary: store.activeActivitySummary,
            pendingApproval: pendingApprovals.first
        )
    }

    // MARK: Body

    public var body: some View {
        VStack(spacing: 0) {
            if let sess = session {
                topChrome(session: sess)
                if showSearch {
                    searchBar
                }
                segmentedReviewBar(session: sess)

                if store.activeReviewTab != .chat {
                    ReviewPanelContainer(
                        session: sess,
                        project: project,
                        worktree: worktree,
                        activeTab: store.activeReviewTab
                    )
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    chatTimelineArea(session: sess)
                }

                TelescopingTraysView(
                    session: sess,
                    timeline: visibleTimeline,
                    planSteps: planSteps,
                    pendingApprovals: pendingApprovals,
                    activeSubagents: activeSubagents,
                    isRunning: isRunning,
                    onOpenPlanTab: { store.activeReviewTab = .plan },
                    onOpenModelHarnessPicker: { openModelPickerSignal = true },
                    onInspectSubagent: { childId in store.openThread(childId, hostId: sess.hostId) },
                    onDismissSessionError: {
                        if let err = timeline?.lastError?.error {
                            store.dismissSessionError(sessionId: sess.id, key: "\(err.errorCode):\(err.message)")
                        }
                    }
                )

                ComposerView(
                    session: sess,
                    isDraftMode: false,
                    hostId: sess.hostId,
                    projectId: sess.projectId,
                    worktreeId: sess.worktreeId,
                    branchLabel: worktree?.branch ?? "",
                    harness: sess.harness,
                    model: sess.model,
                    effort: sess.reasoningEffort,
                    accessMode: sess.accessMode,
                    isRunning: isRunning,
                    activeTurnId: activeTurnId,
                    contextUsage: contextUsage,
                    modifiedFiles: diffPayload?.files.map(\.path) ?? [],
                    text: $composerText,
                    attachments: $composerAttachments,
                    onUpdateAccessMode: { mode in
                        Task {
                            try? await store.client.setSessionAccessMode(hostId: sess.hostId, sessionId: sess.id, mode: mode)
                        }
                    },
                    onUpdateWorktree: { _ in },
                    onUpdateModelHarness: { nextHarness, nextModel, nextEffort in
                        Task {
                            do {
                                if HarnessRegistry.normalizeKind(nextHarness) != HarnessRegistry.normalizeKind(sess.harness) {
                                    try await store.client.setSessionHarness(
                                        hostId: sess.hostId,
                                        sessionId: sess.id,
                                        harness: nextHarness,
                                        model: nextModel,
                                        effort: nextEffort
                                    )
                                } else {
                                    try await store.client.setSessionModel(
                                        hostId: sess.hostId,
                                        sessionId: sess.id,
                                        model: nextModel,
                                        effort: nextEffort
                                    )
                                }
                            } catch {
                                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
                            }
                        }
                    },
                    onSendVerb: { delivery in handleSend(session: sess, delivery: delivery) },
                    onStop: { store.cancelActiveTurn(sessionId: sess.id, turnId: activeTurnId) },
                    onReactivate: { store.setSessionArchived(sess, archived: false) },
                    externalModelPickerTrigger: $openModelPickerSignal
                )
            } else {
                draftThreadView
            }
        }
        .background(palette.background.ignoresSafeArea())
        .navigationBarTitleDisplayMode(.inline)
        .sheet(isPresented: $showCommitSheet) {
            if let sess = session {
                CommitMergeSheet(session: sess, project: project, worktree: worktree)
                    .presentationDetents([.large])
            }
        }
        .sheet(isPresented: $showPtySheet) {
            if let sess = session {
                RemotePtySheet(
                    hostId: sess.hostId,
                    worktreeId: sess.worktreeId,
                    title: sess.title
                )
                .presentationDetents([.large])
            }
        }
        .sheet(isPresented: $showRenameSheet) {
            if let sess = session {
                RenameSessionSheet(session: sess)
                    .presentationDetents([.medium])
            }
        }
        .sheet(isPresented: $showHandoffSheet) {
            if let sess = session {
                HandoffPreviewSheet(session: sess)
                    .presentationDetents([.large])
            }
        }
        .sheet(isPresented: $showMemoriesSheet) {
            if let sess = session {
                MemoriesSheet(session: sess)
                    .presentationDetents([.large])
            }
        }
        .sheet(isPresented: $showOutlineSheet) {
            OutlineSheet(items: outlineTargets) { key in
                pendingScrollTarget = key
            }
            .presentationDetents([.medium, .large])
        }
        .sheet(isPresented: $showPeersSheet) {
            if let sess = session {
                PeerPresenceSheet(session: sess)
                    .presentationDetents([.medium, .large])
            }
        }
        .sheet(item: $previewAttachmentTarget) { target in
            AttachmentFilePreviewSheet(target: target)
                .presentationDetents([.large])
        }
        .onAppear {
            initializeDraftOrLoadComposer()
        }
        .onChange(of: sessionId) { _ in
            initializeDraftOrLoadComposer()
        }
        .onChange(of: store.activeNewDraftKey) { _ in
            if sessionId == nil || sessionId?.isEmpty == true {
                initializeDraftOrLoadComposer()
            }
        }
        .onChange(of: store.snapshot.projects.first?.id) { _ in
            if (sessionId == nil || sessionId?.isEmpty == true),
               draftProjectId.isEmpty,
               (loadedDraftKey == nil || loadedDraftKey == "project:") {
                loadedDraftKey = nil
                initializeDraftOrLoadComposer()
            }
        }
        .task(id: store.activeNewDraftKey) {
            if sessionId == nil || sessionId?.isEmpty == true {
                initializeDraftOrLoadComposer()
            }
        }
    }

    // MARK: Top Chrome

    private func topChrome(session: Session) -> some View {
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space1) {
            HStack(spacing: SkeinWidgetTokens.space2) {
                ProjectAvatarView(project: project, fallbackName: project?.name ?? session.title, size: 28)

                VStack(alignment: .leading, spacing: 1) {
                    Text(session.title.isEmpty ? skeinTr(locale, SkeinStr.draft_thread_title) : session.title)
                        .font(.skein(size: 15, weight: .semibold))
                        .foregroundStyle(palette.text)
                        .lineLimit(1)
                    let hostName = hostState?.host.name ?? session.hostId
                    let projName = project?.name ?? session.projectId
                    Text("\(projName)@\(hostName)")
                        .font(.skeinMono(size: 11))
                        .foregroundStyle(palette.textMuted)
                        .lineLimit(1)
                }

                Spacer(minLength: 4)

                // Commit / Merge pill with +add -del
                Button {
                    showCommitSheet = true
                } label: {
                    let add = worktree?.additions ?? session.additions
                    let del = worktree?.deletions ?? session.deletions
                    HStack(spacing: 4) {
                        Image(systemName: "arrow.triangle.merge")
                            .font(.system(size: 11, weight: .semibold))
                        if add > 0 || del > 0 {
                            Text("+\(add)")
                                .font(.skeinMono(size: 10.5, weight: .semibold))
                                .foregroundStyle(palette.badgeAddition)
                            Text("-\(del)")
                                .font(.skeinMono(size: 10.5, weight: .semibold))
                                .foregroundStyle(palette.badgeDeletion)
                        } else {
                            Text(skeinTr(locale, SkeinStr.thread_action_commit))
                                .font(.skein(size: 11, weight: .semibold))
                        }
                    }
                    .foregroundStyle(palette.text)
                    .padding(.horizontal, 8)
                    .frame(minHeight: 34)
                    .background(palette.surface)
                    .clipShape(Capsule())
                    .overlay(Capsule().strokeBorder(palette.borderSubtle, lineWidth: 1))
                    .frame(minWidth: 44, minHeight: 44)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)

                // Search toggle
                Button {
                    withAnimation(SkeinMotion.fast(reduceMotion: reduceMotion)) {
                        showSearch.toggle()
                        if !showSearch { searchQuery = "" }
                    }
                } label: {
                    Image(systemName: "magnifyingglass")
                        .font(.system(size: 15, weight: .medium))
                        .foregroundStyle(showSearch ? palette.accent : palette.text)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(skeinTr(locale, SkeinStr.thread_action_search))

                // Remote PTY terminal button
                Button {
                    showPtySheet = true
                } label: {
                    Image(systemName: "terminal")
                        .font(.system(size: 14.5, weight: .medium))
                        .foregroundStyle(palette.text)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(skeinTr(locale, SkeinStr.thread_action_terminal))

                // Overflow menu
                Menu {
                    Button {
                        store.toggleSessionPinned(session)
                    } label: {
                        Label(skeinTr(locale, session.pinned ? SkeinStr.thread_action_unpin : SkeinStr.thread_action_pin), systemImage: session.pinned ? "pin.slash" : "pin")
                    }
                    Button {
                        showRenameSheet = true
                    } label: {
                        Label(skeinTr(locale, SkeinStr.thread_action_rename), systemImage: "pencil")
                    }
                    Button {
                        showHandoffSheet = true
                    } label: {
                        Label(skeinTr(locale, SkeinStr.thread_action_handoff), systemImage: "arrow.left.arrow.right")
                    }
                    Button {
                        showMemoriesSheet = true
                    } label: {
                        Label(skeinTr(locale, SkeinStr.thread_action_memories), systemImage: "brain")
                    }
                    Button {
                        showPeersSheet = true
                    } label: {
                        Label(skeinTr(locale, SkeinStr.settings_peer_section), systemImage: "person.2")
                    }
                    Button {
                        showOutlineSheet = true
                    } label: {
                        Label(skeinTr(locale, SkeinStr.outline_sheet_title), systemImage: "list.bullet.indent")
                    }
                    Divider()
                    Button {
                        store.timelineWideReading.toggle()
                    } label: {
                        Label(
                            skeinTr(locale, store.timelineWideReading ? SkeinStr.workspace_wide_reading_off : SkeinStr.workspace_wide_reading_on),
                            systemImage: "arrow.left.and.right.text.vertical"
                        )
                    }
                    Button {
                        store.setSessionArchived(session, archived: !session.archived)
                    } label: {
                        Label(skeinTr(locale, session.archived ? SkeinStr.thread_action_unarchive : SkeinStr.thread_action_archive), systemImage: session.archived ? "tray.and.arrow.up" : "archivebox")
                    }
                } label: {
                    Image(systemName: "ellipsis")
                        .font(.system(size: 16, weight: .semibold))
                        .foregroundStyle(palette.text)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .accessibilityLabel(skeinTr(locale, SkeinStr.thread_action_more))
            }
            .padding(.horizontal, SkeinWidgetTokens.space3)
            .padding(.top, SkeinWidgetTokens.spaceTight)

            // Parent lineage pill when spawned/ephemeral
            if !session.parentSessionId.isEmpty {
                let parentTitle = store.snapshot.sessions[session.parentSessionId]?.title.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                let parentLabel = parentTitle.isEmpty ? session.parentSessionId : parentTitle
                Button {
                    store.openThread(session.parentSessionId, hostId: session.hostId)
                } label: {
                    HStack(spacing: 4) {
                        Image(systemName: "arrow.turn.left.up")
                            .font(.system(size: 10, weight: .semibold))
                        Text(session.ephemeral
                             ? skeinTr(locale, SkeinStr.thread_subagent_badge)
                             : skeinTr(locale, SkeinStr.thread_parent_badge, parentLabel))
                            .font(.skein(size: 11, weight: .semibold))
                            .lineLimit(1)
                        if session.ephemeral && !parentTitle.isEmpty {
                            Text("· \(parentTitle)")
                                .font(.skein(size: 11))
                                .lineLimit(1)
                        }
                    }
                    .foregroundStyle(palette.accent)
                    .padding(.horizontal, 9)
                    .frame(minHeight: 28)
                    .background(palette.accent.opacity(0.12))
                    .clipShape(Capsule())
                    .frame(minHeight: 44)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .accessibilityLabel(skeinTr(locale, SkeinStr.thread_parent_jump_cd))
            }
        }
        .padding(.bottom, SkeinWidgetTokens.space1)
        .background(palette.headerBg)
    }

    private var searchBar: some View {
        let matches = searchMatchingKeys
        return HStack(spacing: SkeinWidgetTokens.space1) {
            HStack(spacing: SkeinWidgetTokens.space2) {
                Image(systemName: "magnifyingglass")
                    .font(.system(size: 13))
                    .foregroundStyle(palette.textMuted)
                TextField(skeinTr(locale, SkeinStr.thread_search_placeholder), text: $searchQuery)
                    .font(.skein(size: 13.5))
                    .foregroundStyle(palette.text)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .onChange(of: searchQuery) { _ in
                        searchMatchIndex = 0
                        if let first = searchMatchingKeys.first {
                            pendingScrollTarget = first
                        }
                    }
            }
            .padding(.horizontal, SkeinWidgetTokens.space2)
            .frame(minHeight: 44)
            .background(palette.surfaceInset)
            .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
            .overlay(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD)
                    .strokeBorder(palette.borderControl, lineWidth: 1)
            )
            if !searchQuery.isEmpty {
                Text(matches.isEmpty
                     ? skeinTr(locale, SkeinStr.thread_search_no_match)
                     : skeinTr(locale, SkeinStr.thread_search_matches, min(searchMatchIndex + 1, matches.count), matches.count))
                    .font(.skeinMono(size: 11))
                    .foregroundStyle(palette.textMuted)
                Button {
                    guard !matches.isEmpty else { return }
                    searchMatchIndex = (searchMatchIndex - 1 + matches.count) % matches.count
                    pendingScrollTarget = matches[searchMatchIndex]
                } label: {
                    Image(systemName: "chevron.up")
                        .foregroundStyle(palette.text)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(skeinTr(locale, SkeinStr.thread_search_prev))
                Button {
                    guard !matches.isEmpty else { return }
                    searchMatchIndex = (searchMatchIndex + 1) % matches.count
                    pendingScrollTarget = matches[searchMatchIndex]
                } label: {
                    Image(systemName: "chevron.down")
                        .foregroundStyle(palette.text)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(skeinTr(locale, SkeinStr.thread_search_next))
            }
            Button {
                showSearch = false
                searchQuery = ""
            } label: {
                Image(systemName: "xmark.circle.fill")
                    .foregroundStyle(palette.textMuted)
                    .frame(width: 44, height: 44)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(skeinTr(locale, SkeinStr.common_close))
        }
        .padding(.horizontal, SkeinWidgetTokens.space3)
        .padding(.vertical, 4)
        .background(palette.surface)
        .overlay(alignment: .bottom) {
            Rectangle().fill(palette.borderSubtle).frame(height: 1)
        }
    }

    private func segmentedReviewBar(session: Session) -> some View {
        let diffCount = diffPayload?.files.count ?? 0
        let fileCount = worktree?.changedFiles ?? diffCount
        let tabs: [(tab: ReviewTab, labelKey: String, badge: Int)] = [
            (.chat, SkeinStr.thread_tab_chat, 0),
            (.diff, SkeinStr.thread_tab_diff, diffCount),
            (.files, SkeinStr.thread_tab_files, fileCount),
            (.artifacts, SkeinStr.thread_tab_artifacts, 0),
            (.plan, SkeinStr.thread_tab_plan, planSteps.count)
        ]

        return HStack(spacing: 4) {
            ForEach(tabs, id: \.tab) { entry in
                let selected = store.activeReviewTab == entry.tab
                Button {
                    withAnimation(SkeinMotion.fast(reduceMotion: reduceMotion)) {
                        store.activeReviewTab = entry.tab
                    }
                } label: {
                    HStack(spacing: 4) {
                        Text(skeinTr(locale, entry.labelKey))
                            .font(.skein(size: 12, weight: selected ? .semibold : .medium))
                            .lineLimit(1)
                        if entry.badge > 0 {
                            Text("\(entry.badge)")
                                .font(.skeinMono(size: 10, weight: .semibold))
                                .monospacedDigit()
                                .padding(.horizontal, 4.5)
                                .padding(.vertical, 1)
                                .background(selected ? palette.accent.opacity(0.2) : palette.surfaceInset)
                                .clipShape(Capsule())
                        }
                    }
                    .foregroundStyle(selected ? palette.accent : palette.textMuted)
                    .frame(maxWidth: .infinity, minHeight: 44)
                    .background(selected ? palette.surface : Color.clear)
                    .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
        .padding(3)
        .background(palette.surfaceInset)
        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
        .padding(.horizontal, SkeinWidgetTokens.space3)
        .padding(.vertical, SkeinWidgetTokens.spaceTight)
        .overlay(alignment: .bottom) {
            Rectangle().fill(palette.borderSubtle).frame(height: 1)
        }
    }

    // MARK: Chat Timeline

    private func makeLastItemContentToken(items: [TimelineRenderItemDto], liveStatus: TimelineLiveStatus) -> String {
        guard let last = items.last else {
            return "empty:\(liveStatus.active ? 1 : 0):\(liveStatus.detail.count)"
        }
        let msgLen = last.message?.content.count ?? 0
        let thoughtLen = last.thoughts.reduce(0) { $0 + $1.content.count }
        let toolCount = last.toolCalls.count
        let activeToolCount = last.activeToolCalls.count
        let optLen = last.optimistic?.text.count ?? 0
        let peerLen = last.peerMessage?.body.count ?? 0
        return "\(items.count)|\(last.key)|\(msgLen)|\(thoughtLen)|\(toolCount)|\(activeToolCount)|\(optLen)|\(peerLen)|\(last.isStreaming ? 1 : 0)|\(last.stopReason)|\(liveStatus.active ? 1 : 0)"
    }

    private func chatTimelineArea(session: Session) -> some View {
        let items = renderItems
        let maxContentWidth: CGFloat = store.timelineWideReading ? .infinity : SkeinWidgetTokens.proseMaxWidth
        let lastItemContentToken = makeLastItemContentToken(items: items, liveStatus: liveStatus)

        return ScrollViewReader { proxy in
            ZStack(alignment: .bottomTrailing) {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: SkeinWidgetTokens.space4) {
                        if timeline?.timelineIncomplete == true {
                            HStack(spacing: SkeinWidgetTokens.space2) {
                                ProgressView().scaleEffect(0.75).tint(palette.accent)
                                Text(skeinTr(locale, SkeinStr.timeline_loading_history))
                                    .font(.skein(size: 12.5))
                                    .foregroundStyle(palette.textMuted)
                            }
                            .frame(maxWidth: .infinity)
                            .padding(.vertical, SkeinWidgetTokens.space2)
                            .background(palette.surface)
                            .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        }

                        if items.isEmpty && !isRunning {
                            VStack(spacing: SkeinWidgetTokens.space3) {
                                SkeinMascotView(pose: .empty, size: 72)
                                Text(skeinTr(locale, SkeinStr.timeline_empty))
                                    .font(.skein(size: 14))
                                    .foregroundStyle(palette.textMuted)
                                    .multilineTextAlignment(.center)
                            }
                            .frame(maxWidth: .infinity, minHeight: 240)
                        } else {
                            ForEach(items) { item in
                                renderTimelineRow(item: item, session: session)
                                    .id(item.key)
                            }
                        }

                        if liveStatus.active {
                            TimelineLiveStatusBar(status: liveStatus)
                                .padding(.top, SkeinWidgetTokens.space1)
                        }

                        Color.clear
                            .frame(height: 1)
                            .id(Self.bottomSentinelId)
                            .onAppear { isNearBottom = true }
                            .onDisappear { isNearBottom = false }
                    }
                    .frame(maxWidth: maxContentWidth, alignment: .leading)
                    .padding(.horizontal, SkeinWidgetTokens.space3)
                    .padding(.vertical, SkeinWidgetTokens.space3)
                    .frame(maxWidth: .infinity)
                }
                .onAppear {
                    if !items.isEmpty && didInitialScrollForSession != session.id {
                        didInitialScrollForSession = session.id
                        isNearBottom = true
                        proxy.scrollTo(Self.bottomSentinelId, anchor: .bottom)
                    }
                }
                .onChange(of: items.isEmpty) { nowEmpty in
                    if !nowEmpty && didInitialScrollForSession != session.id {
                        didInitialScrollForSession = session.id
                        isNearBottom = true
                        proxy.scrollTo(Self.bottomSentinelId, anchor: .bottom)
                    }
                }
                .onChange(of: items.count) { _ in
                    if !items.isEmpty && didInitialScrollForSession != session.id {
                        didInitialScrollForSession = session.id
                        isNearBottom = true
                        proxy.scrollTo(Self.bottomSentinelId, anchor: .bottom)
                    } else if isNearBottom {
                        proxy.scrollTo(Self.bottomSentinelId, anchor: .bottom)
                    }
                }
                .onChange(of: lastItemContentToken) { _ in
                    if isNearBottom {
                        proxy.scrollTo(Self.bottomSentinelId, anchor: .bottom)
                    }
                }
                .onChange(of: scrollToBottomToken) { _ in
                    isNearBottom = true
                    proxy.scrollTo(Self.bottomSentinelId, anchor: .bottom)
                }
                .onChange(of: pendingScrollTarget) { target in
                    guard let target else { return }
                    withAnimation(SkeinMotion.content(reduceMotion: reduceMotion)) {
                        proxy.scrollTo(target, anchor: .top)
                    }
                    pendingScrollTarget = nil
                }

                if !isNearBottom && !items.isEmpty {
                    Button {
                        isNearBottom = true
                        withAnimation(SkeinMotion.fast(reduceMotion: reduceMotion)) {
                            proxy.scrollTo(Self.bottomSentinelId, anchor: .bottom)
                        }
                    } label: {
                        HStack(spacing: 5) {
                            Image(systemName: "arrow.down")
                                .font(.system(size: 12, weight: .bold))
                            Text(skeinTr(locale, SkeinStr.timeline_jump_latest))
                                .font(.skein(size: 12, weight: .semibold))
                        }
                        .foregroundStyle(palette.text)
                        .padding(.horizontal, SkeinWidgetTokens.space3)
                        .frame(minHeight: 38)
                        .background(palette.popoverBg)
                        .clipShape(Capsule())
                        .overlay(Capsule().strokeBorder(palette.borderControl.opacity(0.6), lineWidth: 1))
                        .frame(minWidth: 44, minHeight: 44)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .padding(SkeinWidgetTokens.space3)
                    .accessibilityLabel(skeinTr(locale, SkeinStr.timeline_jump_latest_cd))
                }
            }
        }
        .id(session.id)
    }

    @ViewBuilder
    private func renderTimelineRow(item: TimelineRenderItemDto, session: Session) -> some View {
        switch item.kind {
        case ProtocolConstants.timelineKindUser:
            if let msg = item.message {
                if let parsedPeer = parsePeerTurnPrompt(msg.content, steered: msg.steered) {
                    PeerCardView(
                        trigger: parsedPeer,
                        isOutgoing: false,
                        hostId: session.hostId,
                        projectId: session.projectId,
                        worktreeId: session.worktreeId,
                        onJumpToThread: { sid in store.openThread(sid, hostId: session.hostId) },
                        searchQuery: searchQuery,
                        replyToSender: item.peerReplySender,
                        replyPreview: item.peerReplyPreview,
                        wokeTurn: item.peerWokeTurn || (!parsedPeer.steered && !parsedPeer.overlapNotice)
                    )
                } else {
                    userBubbleView(message: msg, session: session)
                }
            }

        case ProtocolConstants.timelineKindAssistantTurn:
            assistantTurnView(item: item, session: session)

        case ProtocolConstants.timelineKindSystem:
            if let msg = item.message, !msg.content.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                systemMessageView(message: msg, session: session)
            }

        case ProtocolConstants.timelineKindPeer:
            PeerCardView(
                peerMessage: item.peerMessage,
                trigger: item.peerTrigger.map { dto in
                    ParsedPeerPrompt(
                        messageId: dto.messageId,
                        fromSessionId: dto.fromSessionId,
                        fromTitle: dto.fromTitle,
                        fromHarness: dto.fromHarness,
                        fromBranch: dto.fromBranch,
                        kind: dto.kind,
                        replyToId: dto.replyToId,
                        body: dto.body,
                        artifacts: dto.artifacts,
                        hopDepth: dto.hopDepth,
                        steered: dto.steered,
                        overlapNotice: dto.overlapNotice
                    )
                },
                isOutgoing: item.peerDirection == "outgoing" || item.peerDirection == "broadcast_out",
                hostId: session.hostId,
                projectId: session.projectId,
                worktreeId: session.worktreeId,
                onJumpToThread: { sid in store.openThread(sid, hostId: session.hostId) },
                searchQuery: searchQuery,
                replyToSender: item.peerReplySender,
                replyPreview: item.peerReplyPreview,
                wokeTurn: item.peerWokeTurn
            )

        case ProtocolConstants.timelineKindOptimistic:
            if let opt = item.optimistic {
                optimisticBubbleView(opt: opt, session: session)
            }

        case ProtocolConstants.timelineKindSessionError:
            if let err = item.sessionError {
                SessionErrorTrayCard(
                    payload: err,
                    onSwitchModel: { openModelPickerSignal = true },
                    onDismiss: {
                        store.dismissSessionError(
                            sessionId: session.id,
                            key: "\(err.error.errorCode):\(err.error.message)"
                        )
                    }
                )
            }

        default:
            if let msg = item.message, !msg.content.isEmpty {
                Text(msg.content)
                    .font(.skein(size: 12))
                    .foregroundStyle(palette.textMuted)
                    .frame(maxWidth: .infinity, alignment: .center)
                    .padding(.vertical, 4)
            }
        }
    }

    private func systemMessageView(message: TimelineMessage, session: Session) -> some View {
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceTight) {
            Text(skeinTr(locale, SkeinStr.timeline_role_system))
                .font(.skeinMono(size: 11, weight: .semibold))
                .foregroundStyle(palette.textMuted)

            MarkdownRendererView(
                markdown: message.content,
                hostId: session.hostId,
                projectId: session.projectId,
                worktreeId: session.worktreeId,
                searchQuery: searchQuery,
                fontSize: 13.5,
                compact: true
            )
        }
        .padding(.horizontal, SkeinWidgetTokens.space3)
        .padding(.vertical, SkeinWidgetTokens.spaceSnug)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(palette.surface)
        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard))
        .overlay(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusCard)
                .strokeBorder(palette.borderSubtle, lineWidth: 1)
        )
    }

    @ViewBuilder
    private func nonImageAttachmentsStrip(files: [ContextAttachment], session: Session) -> some View {
        if !files.isEmpty {
            let canOpenWorkspaceFile = !session.hostId.isEmpty && !session.projectId.isEmpty
            let resolvedWorktreeId = (worktree?.id.isEmpty == false ? worktree?.id : nil) ?? session.worktreeId
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: SkeinWidgetTokens.spaceTight) {
                    ForEach(Array(files.enumerated()), id: \.offset) { _, att in
                        let normKind = att.kind.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
                        if normKind == ProtocolConstants.attachmentSession {
                            let title = att.content.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                                ? att.path
                                : att.content.trimmingCharacters(in: .whitespacesAndNewlines)
                            let targetSid = att.path.trimmingCharacters(in: .whitespacesAndNewlines)
                            Button {
                                guard !targetSid.isEmpty else { return }
                                store.openThread(targetSid, hostId: session.hostId)
                            } label: {
                                Text("◈ @\(title)")
                                    .font(.skein(size: 12, weight: .semibold))
                                    .foregroundStyle(palette.statusInfo)
                                    .lineLimit(1)
                                    .padding(.horizontal, 10)
                                    .frame(minHeight: 30)
                                    .background(palette.statusInfo.opacity(0.14))
                                    .clipShape(Capsule())
                                    .overlay(Capsule().strokeBorder(palette.statusInfo.opacity(0.35), lineWidth: 1))
                                    .frame(minWidth: 44, minHeight: 44)
                                    .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                        } else if normKind == ProtocolConstants.contextAttachmentRole {
                            let canonical = ModelRoleRules.canonicalRoleName(att.path)
                            let slug = canonical.isEmpty ? att.path.trimmingCharacters(in: .whitespacesAndNewlines) : canonical
                            Text("@\(slug)")
                                .font(.skein(size: 12, weight: .semibold))
                                .foregroundStyle(palette.accent)
                                .lineLimit(1)
                                .padding(.horizontal, 10)
                                .frame(minHeight: 30)
                                .background(palette.accent.opacity(0.14))
                                .clipShape(Capsule())
                                .overlay(Capsule().strokeBorder(palette.accent.opacity(0.35), lineWidth: 1))
                        } else {
                            let trimmedPath = att.path.trimmingCharacters(in: .whitespacesAndNewlines)
                            let baseName = (trimmedPath as NSString).lastPathComponent
                            let fileName = baseName.isEmpty ? trimmedPath : baseName
                            let lineSuffix: String = {
                                if att.startLine > 0 && att.endLine > att.startLine {
                                    return ":L\(att.startLine)-\(att.endLine)"
                                }
                                if att.startLine > 0 {
                                    return ":L\(att.startLine)"
                                }
                                return ""
                            }()
                            if canOpenWorkspaceFile && !trimmedPath.isEmpty {
                                Button {
                                    previewAttachmentTarget = AttachmentPreviewTarget(
                                        hostId: session.hostId,
                                        projectId: session.projectId,
                                        worktreeId: resolvedWorktreeId,
                                        filePath: trimmedPath,
                                        startLine: att.startLine,
                                        endLine: att.endLine
                                    )
                                } label: {
                                    HStack(spacing: 4) {
                                        Image(systemName: "doc.text")
                                            .font(.system(size: 11, weight: .medium))
                                        Text("\(fileName)\(lineSuffix)")
                                            .font(.skeinMono(size: 11.5, weight: .medium))
                                            .lineLimit(1)
                                    }
                                    .foregroundStyle(palette.colleague2)
                                    .padding(.horizontal, 10)
                                    .frame(minHeight: 30)
                                    .background(palette.colleague2.opacity(0.12))
                                    .clipShape(Capsule())
                                    .overlay(Capsule().strokeBorder(palette.colleague2.opacity(0.35), lineWidth: 1))
                                    .frame(minWidth: 44, minHeight: 44)
                                    .contentShape(Rectangle())
                                }
                                .buttonStyle(.plain)
                            } else {
                                HStack(spacing: 4) {
                                    Image(systemName: "doc.text")
                                        .font(.system(size: 11, weight: .medium))
                                    Text("\(trimmedPath)\(lineSuffix)")
                                        .font(.skeinMono(size: 11.5, weight: .medium))
                                        .lineLimit(1)
                                }
                                .foregroundStyle(palette.textMuted)
                                .padding(.horizontal, 10)
                                .frame(minHeight: 30)
                                .background(palette.surfaceInset)
                                .clipShape(Capsule())
                                .overlay(Capsule().strokeBorder(palette.borderSubtle, lineWidth: 1))
                            }
                        }
                    }
                }
            }
        }
    }

    @ViewBuilder
    private func inlineAnnotationsBlock(annotations: [InlineAnnotation], session: Session) -> some View {
        if !annotations.isEmpty {
            let canOpenWorkspaceFile = !session.hostId.isEmpty && !session.projectId.isEmpty
            let resolvedWorktreeId = (worktree?.id.isEmpty == false ? worktree?.id : nil) ?? session.worktreeId
            VStack(alignment: .trailing, spacing: SkeinWidgetTokens.space1) {
                ForEach(Array(annotations.enumerated()), id: \.offset) { _, ann in
                    let trimmedPath = ann.filePath.trimmingCharacters(in: .whitespacesAndNewlines)
                    let baseName = (trimmedPath as NSString).lastPathComponent
                    let displayFile = baseName.isEmpty ? trimmedPath : baseName
                    let lineTag = ann.line > 0 ? ":L\(ann.line)" : ""
                    let comment = ann.comment.trimmingCharacters(in: .whitespacesAndNewlines)

                    VStack(alignment: .leading, spacing: 3) {
                        if canOpenWorkspaceFile && !trimmedPath.isEmpty {
                            Button {
                                previewAttachmentTarget = AttachmentPreviewTarget(
                                    hostId: session.hostId,
                                    projectId: session.projectId,
                                    worktreeId: resolvedWorktreeId,
                                    filePath: trimmedPath,
                                    startLine: ann.line,
                                    endLine: ann.line
                                )
                            } label: {
                                HStack(spacing: 4) {
                                    Image(systemName: "text.quote")
                                        .font(.system(size: 10.5, weight: .semibold))
                                    Text("\(displayFile)\(lineTag)")
                                        .font(.skeinMono(size: 11, weight: .semibold))
                                        .lineLimit(1)
                                }
                                .foregroundStyle(palette.accent)
                                .frame(minWidth: 44, minHeight: 44, alignment: .leading)
                                .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                        } else if !displayFile.isEmpty {
                            HStack(spacing: 4) {
                                Image(systemName: "text.quote")
                                    .font(.system(size: 10.5, weight: .semibold))
                                Text("\(displayFile)\(lineTag)")
                                    .font(.skeinMono(size: 11, weight: .semibold))
                                    .lineLimit(1)
                            }
                            .foregroundStyle(palette.accent)
                        }
                        if !comment.isEmpty {
                            Text(comment)
                                .font(.skein(size: 12.5))
                                .foregroundStyle(palette.text)
                                .textSelection(.enabled)
                        }
                    }
                    .padding(.horizontal, SkeinWidgetTokens.spaceSnug)
                    .padding(.vertical, SkeinWidgetTokens.spaceTight)
                    .background(palette.surfaceInset)
                    .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                    .overlay(
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                            .strokeBorder(palette.borderSubtle, lineWidth: 1)
                    )
                }
            }
        }
    }

    private func userBubbleView(message: TimelineMessage, session: Session) -> some View {
        let partitioned = partitionUserBubbleAttachments(message.attachments)
        return VStack(alignment: .trailing, spacing: SkeinWidgetTokens.spaceTight) {
            if !partitioned.images.isEmpty {
                UserBubbleImageStrip(
                    imageAttachments: partitioned.images,
                    hostId: session.hostId,
                    projectId: session.projectId,
                    worktreeId: session.worktreeId
                )
            }
            if !partitioned.files.isEmpty {
                nonImageAttachmentsStrip(files: partitioned.files, session: session)
            }
            if !message.content.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                Text(highlightedUserText(message.content))
                    .font(.skein(size: 14.5))
                    .lineSpacing(3)
                    .textSelection(.enabled)
                    .padding(.horizontal, SkeinWidgetTokens.space3)
                    .padding(.vertical, SkeinWidgetTokens.spaceSnug)
                    .background(palette.surface)
                    .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL))
                    .overlay(
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL)
                            .strokeBorder(palette.borderSubtle, lineWidth: 1)
                    )
            }
            if !message.annotations.isEmpty {
                inlineAnnotationsBlock(annotations: message.annotations, session: session)
            }
            if message.steered {
                Text(skeinTr(locale, SkeinStr.timeline_steered_badge))
                    .font(.skein(size: 10, weight: .semibold))
                    .foregroundStyle(palette.statusSteer)
            }
        }
        .frame(maxWidth: .infinity, alignment: .trailing)
        .padding(.leading, 36)
    }

    private func highlightedUserText(_ raw: String) -> AttributedString {
        var base = AttributeContainer()
        base.foregroundColor = palette.text
        var attr = AttributedString(raw, attributes: base)

        let patterns: [(String, Color)] = [
            (#"\[Image #\d+\]"#, palette.accent),
            (#"@\"[^\"]+\""#, palette.statusInfo),
            (#"@[A-Za-z0-9_./:-]+"#, palette.statusInfo)
        ]
        for (pattern, color) in patterns {
            if let regex = try? NSRegularExpression(pattern: pattern) {
                var highlight = AttributeContainer()
                highlight.foregroundColor = color
                highlight.font = .skein(size: 14.5, weight: .semibold)
                let nsRange = NSRange(raw.startIndex..., in: raw)
                for match in regex.matches(in: raw, range: nsRange) {
                    if let sr = Range(match.range, in: raw),
                       let aStart = AttributedString.Index(sr.lowerBound, within: attr),
                       let aEnd = AttributedString.Index(sr.upperBound, within: attr) {
                        attr[aStart..<aEnd].mergeAttributes(highlight, mergePolicy: .keepNew)
                    }
                }
            }
        }
        return attr
    }

    private func peerTriggerSenderTag(_ trigger: PeerTurnTriggerDto) -> String {
        let title = trigger.fromTitle.trimmingCharacters(in: .whitespacesAndNewlines)
        if !title.isEmpty { return title }
        let sid = trigger.fromSessionId.trimmingCharacters(in: .whitespacesAndNewlines)
        if !sid.isEmpty {
            if let sessTitle = store.snapshot.sessions[sid]?.title.trimmingCharacters(in: .whitespacesAndNewlines), !sessTitle.isEmpty {
                return sessTitle
            }
            if let presenceTitle = store.snapshot.peerPresences[sid]?.title.trimmingCharacters(in: .whitespacesAndNewlines), !presenceTitle.isEmpty {
                return presenceTitle
            }
            return sid
        }
        return skeinTr(locale, SkeinStr.peer_sender_fallback)
    }

    private func assistantTurnView(item: TimelineRenderItemDto, session: Session) -> some View {
        let hKind = item.harness.isEmpty ? (item.message?.harness.isEmpty == false ? item.message!.harness : session.harness) : item.harness
        let activitySummary = buildActivitySummaryFromToolCalls(item.toolCalls, pinnedSubagents: item.pinnedSubagents)
        let content = item.message?.content ?? ""

        return VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
            // Harness header
            HStack(spacing: SkeinWidgetTokens.spaceTight) {
                BrandLogoView(brandId: resolveHarnessBrandId(hKind), size: 15)
                Text(HarnessRegistry.shortLabel(hKind))
                    .font(.skein(size: 12, weight: .semibold))
                    .foregroundStyle(palette.textMuted)
                if item.isStreaming {
                    Text(skeinTr(locale, SkeinStr.timeline_streaming_badge))
                        .font(.skein(size: 10.5, weight: .semibold))
                        .foregroundStyle(palette.accent)
                }
                Spacer()
                if !content.isEmpty {
                    Menu {
                        Button {
                            UIPasteboard.general.string = content
                            store.showToast(title: .key(SkeinStr.thread_copied_message), tone: .success)
                        } label: {
                            Label(skeinTr(locale, SkeinStr.common_copy), systemImage: "doc.on.doc")
                        }
                        if !outlineTargets.isEmpty {
                            Button {
                                showOutlineSheet = true
                            } label: {
                                Label(skeinTr(locale, SkeinStr.outline_sheet_title), systemImage: "list.bullet.indent")
                            }
                        }
                    } label: {
                        Image(systemName: "ellipsis")
                            .font(.system(size: 13))
                            .foregroundStyle(palette.textMuted)
                            .frame(width: 44, height: 44)
                            .contentShape(Rectangle())
                    }
                    .accessibilityLabel(skeinTr(locale, SkeinStr.thread_action_more))
                }
            }

            if let trigger = item.peerTrigger, !trigger.overlapNotice {
                let triggerText = "↩ \(skeinTr(locale, SkeinStr.peer_turn_responding_to, peerTriggerSenderTag(trigger)))"
                let targetSid = trigger.fromSessionId.trimmingCharacters(in: .whitespacesAndNewlines)
                if !targetSid.isEmpty {
                    Button {
                        store.openThread(targetSid, hostId: session.hostId)
                    } label: {
                        Text(triggerText)
                            .font(.skein(size: 11.5, weight: .semibold))
                            .foregroundStyle(palette.statusInfo)
                            .lineLimit(1)
                            .padding(.horizontal, 9)
                            .frame(minHeight: 28)
                            .background(palette.statusInfo.opacity(0.12))
                            .clipShape(Capsule())
                            .overlay(Capsule().strokeBorder(palette.statusInfo.opacity(0.3), lineWidth: 1))
                            .frame(minWidth: 44, minHeight: 44, alignment: .leading)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(skeinTr(locale, SkeinStr.peer_jump_to_thread))
                } else {
                    Text(triggerText)
                        .font(.skein(size: 11.5, weight: .semibold))
                        .foregroundStyle(palette.statusInfo)
                        .lineLimit(1)
                        .padding(.horizontal, 9)
                        .frame(minHeight: 28)
                        .background(palette.statusInfo.opacity(0.12))
                        .clipShape(Capsule())
                        .overlay(Capsule().strokeBorder(palette.statusInfo.opacity(0.3), lineWidth: 1))
                }
            }

            if !item.thoughts.isEmpty {
                ThoughtBlockView(thoughts: item.thoughts)
            }

            if activitySummary.hasActivity {
                ActivitySummaryCard(
                    summary: activitySummary,
                    turnActive: item.isStreaming,
                    hostId: session.hostId,
                    projectId: session.projectId,
                    worktreeId: session.worktreeId,
                    onOpenChildSession: { childId in store.openThread(childId, hostId: session.hostId) }
                )
            }

            if !content.isEmpty {
                MarkdownRendererView(
                    markdown: content,
                    hostId: session.hostId,
                    projectId: session.projectId,
                    worktreeId: session.worktreeId,
                    searchQuery: searchQuery,
                    fontSize: 15
                )
            }

            if item.showDiffSummary && item.diffFilesCount > 0 {
                Button {
                    store.activeReviewTab = .diff
                } label: {
                    HStack(spacing: 6) {
                        Image(systemName: "doc.badge.gearshape")
                            .font(.system(size: 12))
                        Text(skeinTr(locale, SkeinStr.thread_files_changed_chip, item.diffFilesCount, item.diffAdditions, item.diffDeletions))
                            .font(.skeinMono(size: 11.5, weight: .medium))
                    }
                    .foregroundStyle(palette.text)
                    .padding(.horizontal, 10)
                    .frame(minHeight: 34)
                    .background(palette.surface)
                    .clipShape(Capsule())
                    .overlay(Capsule().strokeBorder(palette.borderSubtle, lineWidth: 1))
                    .frame(minHeight: 44)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }

            if let metrics = item.turnMetrics, metrics.hasDisplayData {
                TurnMetricsBadge(metrics: metrics)
            }

            if !item.stopReason.isEmpty {
                let stopKey: String? = {
                    switch item.stopReason.lowercased() {
                    case "cancelled", "canceled": return SkeinStr.timeline_stop_reason_cancelled
                    case "error": return SkeinStr.timeline_stop_reason_error
                    case "max_tokens": return SkeinStr.timeline_stop_reason_max_tokens
                    default: return nil
                    }
                }()
                if let stopKey {
                    Text(skeinTr(locale, stopKey))
                        .font(.skein(size: 11.5, weight: .medium))
                        .foregroundStyle(item.stopReason.lowercased() == "error" ? palette.badgeDeletion : palette.textMuted)
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func optimisticBubbleView(opt: OptimisticMessage, session: Session) -> some View {
        let partitioned = partitionUserBubbleAttachments(opt.attachments)
        return VStack(alignment: .trailing, spacing: SkeinWidgetTokens.spaceTight) {
            if !partitioned.images.isEmpty {
                UserBubbleImageStrip(
                    imageAttachments: partitioned.images,
                    hostId: session.hostId,
                    projectId: session.projectId,
                    worktreeId: session.worktreeId
                )
            }
            if !partitioned.files.isEmpty {
                nonImageAttachmentsStrip(files: partitioned.files, session: session)
            }
            if !opt.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                Text(highlightedUserText(opt.text))
                    .font(.skein(size: 14.5))
                    .lineSpacing(3)
                    .padding(.horizontal, SkeinWidgetTokens.space3)
                    .padding(.vertical, SkeinWidgetTokens.spaceSnug)
                    .background(palette.surface.opacity(opt.deliveryFailed ? 0.95 : 0.7))
                    .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL))
                    .overlay(
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL)
                            .strokeBorder(opt.deliveryFailed ? palette.badgeDeletion : palette.borderSubtle, lineWidth: 1)
                    )
            }
            if !opt.annotations.isEmpty {
                inlineAnnotationsBlock(annotations: opt.annotations, session: session)
            }

            HStack(spacing: SkeinWidgetTokens.space2) {
                if opt.deliveryFailed {
                    Text(skeinTr(locale, SkeinStr.timeline_optimistic_failed))
                        .font(.skein(size: 11, weight: .medium))
                        .foregroundStyle(palette.badgeDeletion)
                    Button {
                        Task { try? await store.client.retryOptimistic(clientMsgId: opt.clientMsgId) }
                    } label: {
                        Text(skeinTr(locale, SkeinStr.common_retry))
                            .font(.skein(size: 11.5, weight: .semibold))
                            .foregroundStyle(palette.accent)
                            .padding(.horizontal, 8)
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    Button {
                        Task { _ = try? await store.client.dismissOptimistic(clientMsgId: opt.clientMsgId) }
                    } label: {
                        Text(skeinTr(locale, SkeinStr.timeline_optimistic_dismiss))
                            .font(.skein(size: 11.5, weight: .medium))
                            .foregroundStyle(palette.textMuted)
                            .padding(.horizontal, 8)
                            .frame(minWidth: 44, minHeight: 44)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                } else {
                    ProgressView().scaleEffect(0.6).tint(palette.textMuted)
                    Text(skeinTr(locale, SkeinStr.timeline_optimistic_pending))
                        .font(.skein(size: 11))
                        .foregroundStyle(palette.textMuted)
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .trailing)
        .padding(.leading, 36)
    }

    // MARK: New Draft Thread Mode (sessionId == nil)

    private var draftThreadView: some View {
        let projects = store.snapshot.projects
        let resolvedHost = draftHostId.isEmpty ? (hostState?.host.id ?? "") : draftHostId
        let resolvedProject = draftProjectId.isEmpty ? (projects.first?.id ?? "") : draftProjectId
        let resolvedHarness = draftHarness.isEmpty ? store.defaultHarness : draftHarness
        let resolvedAccess = draftAccessMode.isEmpty ? store.defaultAccessMode : draftAccessMode
        let snapshotWorktrees = store.snapshot.worktrees[resolvedProject] ?? []
        let draftWorktrees = snapshotWorktrees.isEmpty ? draftWorktreesFallback : snapshotWorktrees
        let resolvedWorktree = draftWorktrees.first(where: { $0.id == draftWorktreeId })
            ?? draftWorktrees.first(where: \.isMain)
            ?? draftWorktrees.first
        let selectedProjectObj = projects.first(where: { $0.id == resolvedProject })
        let projectName = selectedProjectObj?.name.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let displayProject = projectName.isEmpty ? skeinTr(locale, SkeinStr.sidebar_no_project) : projectName
        let rawBranch = resolvedWorktree?.branch.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        let displayBranch = rawBranch.isEmpty ? (selectedProjectObj?.defaultBranch.isEmpty == false ? selectedProjectObj!.defaultBranch : "main") : rawBranch
        let displayHarness = HarnessRegistry.shortLabel(resolvedHarness)

        return VStack(spacing: 0) {
            ScrollView {
                VStack(spacing: SkeinWidgetTokens.space4) {
                    SkeinMascotView(pose: .welcome, size: 78)
                        .padding(.top, SkeinWidgetTokens.space5)

                    Text(skeinTr(locale, SkeinStr.draft_thread_title))
                        .font(.skein(size: 20, weight: .bold))
                        .foregroundStyle(palette.text)

                    Text(skeinTr(locale, SkeinStr.draft_ready_hint, displayProject, displayBranch, displayHarness))
                        .font(.skein(size: 13.5))
                        .foregroundStyle(palette.textMuted)
                        .multilineTextAlignment(.center)
                        .padding(.horizontal, SkeinWidgetTokens.space5)

                    // Project / Host picker
                    if !projects.isEmpty {
                        Menu {
                            ForEach(projects) { p in
                                Button {
                                    draftProjectId = p.id
                                    draftHostId = p.hostId
                                    draftWorktreeId = ""
                                    draftCreateWorktree = false
                                    draftWorktreesFallback = []
                                } label: {
                                    Text(p.name.isEmpty ? p.rootPath : p.name)
                                }
                            }
                        } label: {
                            HStack(spacing: SkeinWidgetTokens.space2) {
                                ProjectAvatarView(
                                    project: selectedProjectObj,
                                    size: 24
                                )
                                Text(selectedProjectObj?.name ?? resolvedProject)
                                    .font(.skein(size: 14, weight: .semibold))
                                    .foregroundStyle(palette.text)
                                Spacer()
                                Image(systemName: "chevron.up.chevron.down")
                                    .font(.system(size: 11))
                                    .foregroundStyle(palette.textMuted)
                            }
                            .padding(.horizontal, SkeinWidgetTokens.space3)
                            .frame(maxWidth: 320, minHeight: 48)
                            .background(palette.surface)
                            .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL))
                            .overlay(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL).strokeBorder(palette.borderControl, lineWidth: 1))
                            .contentShape(Rectangle())
                        }
                    }

                    if draftCreating {
                        HStack(spacing: SkeinWidgetTokens.space2) {
                            ProgressView().tint(palette.accent)
                            Text(draftCreateWorktree
                                 ? skeinTr(locale, SkeinStr.draft_creating_worktree_status)
                                 : skeinTr(locale, SkeinStr.draft_starting_session, displayHarness))
                                .font(.skein(size: 13))
                                .foregroundStyle(palette.textMuted)
                        }
                    }
                }
                .frame(maxWidth: .infinity)
                .padding(.horizontal, SkeinWidgetTokens.space4)
            }

            ComposerView(
                session: nil,
                isDraftMode: true,
                hostId: resolvedHost,
                projectId: resolvedProject,
                worktreeId: resolvedWorktree?.id ?? draftWorktreeId,
                branchLabel: resolvedWorktree?.branch ?? "",
                harness: resolvedHarness,
                model: draftModel,
                effort: draftEffort,
                accessMode: resolvedAccess,
                isRunning: false,
                activeTurnId: "",
                contextUsage: nil,
                text: $composerText,
                attachments: $composerAttachments,
                onUpdateAccessMode: { draftAccessMode = $0 },
                onUpdateWorktree: { wt in
                    draftWorktreeId = wt.id
                    draftCreateWorktree = false
                },
                onUpdateModelHarness: { h, m, e in
                    let harnessChanged = HarnessRegistry.normalizeKind(h) != HarnessRegistry.normalizeKind(draftHarness)
                    draftHarness = h
                    if harnessChanged && m.isEmpty {
                        draftModel = defaultModelForHarness(h, hostId: resolvedHost)
                        draftEffort = ""
                    } else {
                        draftModel = m
                        draftEffort = harnessChanged && e.isEmpty ? "" : e
                    }
                },
                onSendVerb: { _ in
                    createAndStartDraft(
                        hostId: resolvedHost,
                        projectId: resolvedProject,
                        worktreeId: resolvedWorktree?.id ?? draftWorktreeId,
                        harness: resolvedHarness,
                        model: draftModel,
                        effort: draftEffort,
                        accessMode: resolvedAccess
                    )
                },
                onStop: {},
                onReactivate: {},
                externalModelPickerTrigger: $openModelPickerSignal
            )
        }
        .task(id: "\(resolvedHost)|\(resolvedProject)") {
            guard !resolvedHost.isEmpty, !resolvedProject.isEmpty else {
                draftWorktreesFallback = []
                return
            }
            if let list = try? await store.client.listWorktrees(hostId: resolvedHost, projectId: resolvedProject) {
                draftWorktreesFallback = list
            }
        }
    }

    // MARK: Actions & Fallback Timeline Builder

    private func defaultModelForHarness(_ harness: String, hostId: String) -> String {
        let norm = HarnessRegistry.normalizeKind(harness)
        guard !norm.isEmpty else { return "" }
        let hostHarnesses = store.snapshot.hosts.first(where: { $0.host.id == hostId })?.harnesses
            ?? hostState?.harnesses
            ?? []
        if let info = hostHarnesses.first(where: { HarnessRegistry.normalizeKind($0.kind) == norm }) {
            return info.models.first(where: \.isDefault)?.id ?? info.models.first?.id ?? ""
        }
        return ""
    }

    private func initializeDraftOrLoadComposer() {
        if let sid = sessionId, !sid.isEmpty {
            loadedDraftKey = nil
            if loadedSessionComposerId != sid {
                let saved = store.composerDrafts.sessionDrafts[sid]
                composerText = saved?.text ?? ""
                composerAttachments = saved?.attachments ?? []
                loadedSessionComposerId = sid
                isNearBottom = true
                pendingScrollTarget = nil
                didInitialScrollForSession = nil
            }
            return
        }

        loadedSessionComposerId = nil
        let firstProj = store.snapshot.projects.first
        let effectiveProject = draftProjectId.isEmpty ? (firstProj?.id ?? "") : draftProjectId
        let draftKey = store.activeNewDraftKey ?? "project:\(effectiveProject)"
        guard loadedDraftKey != draftKey else { return }

        if let saved = store.composerDrafts.newSessionDrafts[draftKey] {
            let resolvedProjId = saved.projectId.isEmpty ? effectiveProject : saved.projectId
            let matchedProj = store.snapshot.projects.first(where: { $0.id == resolvedProjId })
            draftProjectId = resolvedProjId
            draftHostId = !saved.hostId.isEmpty
                ? saved.hostId
                : (matchedProj?.hostId ?? store.snapshot.hosts.first(where: \.isLive)?.host.id ?? "")
            draftWorktreeId = saved.worktreeId
            draftCreateWorktree = saved.createWorktree
            let resolvedHarness = saved.harness.isEmpty ? store.defaultHarness : saved.harness
            draftHarness = resolvedHarness
            draftModel = saved.model
            draftEffort = saved.reasoningEffort
            draftAccessMode = saved.accessMode.isEmpty ? store.defaultAccessMode : saved.accessMode
            composerText = saved.prompt
            composerAttachments = saved.attachments
            loadedDraftKey = draftKey
        } else {
            let keyProjectId: String? = {
                guard let activeKey = store.activeNewDraftKey, activeKey.hasPrefix("project:") else { return nil }
                let pid = String(activeKey.dropFirst("project:".count)).trimmingCharacters(in: .whitespacesAndNewlines)
                return pid.isEmpty ? nil : pid
            }()
            if let keyProjectId {
                draftProjectId = keyProjectId
            } else if draftProjectId.isEmpty {
                draftProjectId = firstProj?.id ?? ""
            }
            let matchedProj = store.snapshot.projects.first(where: { $0.id == draftProjectId })
            if let projHost = matchedProj?.hostId, !projHost.isEmpty {
                draftHostId = projHost
            } else if draftHostId.isEmpty {
                draftHostId = firstProj?.hostId ?? store.snapshot.hosts.first(where: \.isLive)?.host.id ?? ""
            }
            draftWorktreeId = ""
            draftCreateWorktree = false
            let nextHarness = store.defaultHarness
            let harnessChanged = draftHarness.isEmpty || HarnessRegistry.normalizeKind(draftHarness) != HarnessRegistry.normalizeKind(nextHarness)
            draftHarness = nextHarness
            if harnessChanged {
                draftModel = defaultModelForHarness(nextHarness, hostId: draftHostId)
                draftEffort = ""
            }
            draftAccessMode = store.defaultAccessMode
            composerText = ""
            composerAttachments = []
            loadedDraftKey = draftKey
        }
    }

    private static func buildRoleSummaryMap(_ roles: [ResolvedModelRole]) -> [String: String] {
        var map: [String: String] = [:]
        for role in roles where role.configured {
            let rawSlug = ModelRoleRules.normalizeRoleName(role.name)
            let canonical = ModelRoleRules.canonicalRoleName(role.name)
            guard !canonical.isEmpty else { continue }
            let hint = role.whenHint.trimmingCharacters(in: .whitespacesAndNewlines)
            let summary: String
            if !hint.isEmpty {
                summary = hint
            } else {
                let eff = role.effectiveTarget.isEmpty ? role.target : role.effectiveTarget
                let hLabel = eff.harness.isEmpty ? "" : HarnessRegistry.shortLabel(eff.harness)
                summary = [hLabel, eff.model].filter { !$0.isEmpty }.joined(separator: " · ")
            }
            map[canonical] = summary
            if !rawSlug.isEmpty && rawSlug != canonical {
                map[rawSlug] = summary
            }
        }
        return map
    }

    private func handleSend(session: Session, delivery: String) {
        let previousText = composerText
        let prompt = previousText.trimmingCharacters(in: .whitespacesAndNewlines)
        let previousAttachments = composerAttachments
        guard !prompt.isEmpty || !previousAttachments.isEmpty else { return }

        let normalizedDelivery: String = {
            switch delivery.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
            case ProtocolConstants.deliverySteer: return ProtocolConstants.deliverySteer
            case ProtocolConstants.deliveryQueue: return ProtocolConstants.deliveryQueue
            case ProtocolConstants.deliveryInterrupt: return ProtocolConstants.deliveryInterrupt
            default: return ProtocolConstants.deliveryAuto
            }
        }()

        composerText = ""
        composerAttachments = []
        store.saveComposerDraft(sessionId: session.id, text: "", attachments: [])
        isNearBottom = true
        scrollToBottomToken = UUID()

        Task {
            do {
                let roles = (try? await store.client.listRoles(hostId: session.hostId))
                    ?? store.snapshot.hosts.first(where: { $0.host.id == session.hostId })?.roles
                    ?? []
                let roleMap = Self.buildRoleSummaryMap(roles)
                let mergedAttachments = mergeComposerMentionAttachments(
                    prompt: prompt,
                    attachments: previousAttachments,
                    roleSummaries: roleMap
                )
                _ = try await store.client.sendTurnWithDelivery(
                    hostId: session.hostId,
                    sessionId: session.id,
                    prompt: prompt,
                    attachments: mergedAttachments,
                    delivery: normalizedDelivery
                )
                store.clearDismissedSessionError(sessionId: session.id)
                isNearBottom = true
                scrollToBottomToken = UUID()
            } catch {
                if composerText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                    composerText = previousText
                }
                if composerAttachments.isEmpty {
                    composerAttachments = previousAttachments
                }
                store.saveComposerDraft(sessionId: session.id, text: previousText, attachments: previousAttachments)
                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }

    private func createAndStartDraft(
        hostId: String,
        projectId: String,
        worktreeId: String,
        harness: String,
        model: String,
        effort: String,
        accessMode: String
    ) {
        guard !draftCreating else { return }
        let previousText = composerText
        let prompt = previousText.trimmingCharacters(in: .whitespacesAndNewlines)
        let previousAttachments = composerAttachments
        guard !prompt.isEmpty || !previousAttachments.isEmpty else { return }
        guard !hostId.isEmpty, !projectId.isEmpty else {
            store.showToast(title: .key(SkeinStr.draft_no_project_err), tone: .warning)
            return
        }

        let draftKey = store.activeNewDraftKey ?? "project:\(projectId)"
        let shouldCreateWorktree = draftCreateWorktree
        draftCreating = true

        Task {
            var createdSession: Session?
            var resolvedHostId = hostId
            do {
                let roles = (try? await store.client.listRoles(hostId: hostId))
                    ?? store.snapshot.hosts.first(where: { $0.host.id == hostId })?.roles
                    ?? []
                let roleMap = Self.buildRoleSummaryMap(roles)
                let mergedAttachments = mergeComposerMentionAttachments(
                    prompt: prompt,
                    attachments: previousAttachments,
                    roleSummaries: roleMap
                )
                let created = try await store.client.createSession(
                    hostId: hostId,
                    projectId: projectId,
                    worktreeId: worktreeId,
                    title: "",
                    harness: harness,
                    model: model,
                    accessMode: accessMode,
                    createWorktree: shouldCreateWorktree,
                    reasoningEffort: effort
                )
                createdSession = created
                resolvedHostId = created.hostId.isEmpty ? hostId : created.hostId

                _ = try await store.client.sendTurnWithDelivery(
                    hostId: resolvedHostId,
                    sessionId: created.id,
                    prompt: prompt,
                    attachments: mergedAttachments,
                    delivery: ProtocolConstants.deliveryAuto
                )

                store.deleteNewSessionDraft(key: draftKey)
                loadedDraftKey = nil
                composerText = ""
                composerAttachments = []
                draftCreateWorktree = false
                store.openThread(created.id, hostId: resolvedHostId)
            } catch {
                if let orphan = createdSession {
                    try? await store.client.archiveSession(
                        hostId: resolvedHostId,
                        sessionId: orphan.id,
                        archived: true
                    )
                }
                if composerText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                    composerText = previousText
                }
                if composerAttachments.isEmpty {
                    composerAttachments = previousAttachments
                }
                store.saveNewSessionDraft(
                    key: draftKey,
                    draft: PersistedNewSessionDraft(
                        hostId: hostId,
                        projectId: projectId,
                        worktreeId: worktreeId,
                        createWorktree: shouldCreateWorktree,
                        harness: harness,
                        model: model,
                        reasoningEffort: effort,
                        accessMode: accessMode,
                        nonPlanAccessMode: accessMode == ProtocolConstants.accessPlan ? store.defaultAccessMode : accessMode,
                        prompt: previousText,
                        attachments: previousAttachments,
                        updatedAtMs: Int64(Date().timeIntervalSince1970 * 1000)
                    )
                )
                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
            draftCreating = false
        }
    }

    private struct IndexedFallbackEntry {
        var item: TimelineRenderItemDto
        let seq: Int64
        let tsMs: Int64?
        let order: Int
    }

    private static func buildFallbackRenderItems(
        timeline: SessionTimeline?,
        session: Session?
    ) -> [TimelineRenderItemDto] {
        guard let tl = timeline else { return [] }
        let sessionHarness = session?.harness ?? ""
        let isSessionRunning = isSessionEffectivelyRunning(session: session, timeline: tl)

        // Sort messages chronologically by seq / timestamp while preserving order on ties.
        let orderedMessages: [TimelineMessage] = tl.messages.enumerated().sorted { a, b in
            if a.element.seq > 0 && b.element.seq > 0 && a.element.seq != b.element.seq {
                return a.element.seq < b.element.seq
            }
            if let ta = parseIsoTimestampMs(a.element.timestamp),
               let tb = parseIsoTimestampMs(b.element.timestamp),
               ta != tb {
                return ta < tb
            }
            return a.offset < b.offset
        }.map(\.element)

        // Group thoughts, tool calls, and subagent worklogs by turnId in insertion/seq order.
        var thoughtsByTurn: [String: [ThoughtBlock]] = [:]
        var thoughtTurnOrder: [String] = []
        for th in tl.thoughts.sorted(by: { $0.seq < $1.seq }) {
            let tid = th.turnId.trimmingCharacters(in: .whitespacesAndNewlines)
            if thoughtsByTurn[tid] == nil { thoughtTurnOrder.append(tid) }
            thoughtsByTurn[tid, default: []].append(th)
        }
        var toolsByTurn: [String: [ToolCallState]] = [:]
        var toolTurnOrder: [String] = []
        for tc in tl.toolCalls.sorted(by: { $0.seq < $1.seq }) {
            let tid = tc.turnId.trimmingCharacters(in: .whitespacesAndNewlines)
            if toolsByTurn[tid] == nil { toolTurnOrder.append(tid) }
            toolsByTurn[tid, default: []].append(tc)
        }
        var pinnedByTurn: [String: [WorkLogPayload]] = [:]
        var pinnedTurnOrder: [String] = []
        for wl in tl.workLog.sorted(by: { $0.seq < $1.seq }) where wl.subagent != nil {
            let tid = wl.turnId.trimmingCharacters(in: .whitespacesAndNewlines)
            if pinnedByTurn[tid] == nil { pinnedTurnOrder.append(tid) }
            pinnedByTurn[tid, default: []].append(wl)
        }

        func drainThoughts(_ tid: String, cutoffSeq: Int64, takeAll: Bool) -> [ThoughtBlock] {
            guard let bucket = thoughtsByTurn[tid], !bucket.isEmpty else { return [] }
            if takeAll || cutoffSeq <= 0 {
                thoughtsByTurn[tid] = []
                return bucket
            }
            var taken: [ThoughtBlock] = []
            var remaining: [ThoughtBlock] = []
            for item in bucket {
                if item.seq == 0 || item.seq <= cutoffSeq {
                    taken.append(item)
                } else {
                    remaining.append(item)
                }
            }
            thoughtsByTurn[tid] = remaining
            return taken
        }

        func drainTools(_ tid: String, cutoffSeq: Int64, takeAll: Bool) -> [ToolCallState] {
            guard let bucket = toolsByTurn[tid], !bucket.isEmpty else { return [] }
            if takeAll || cutoffSeq <= 0 {
                toolsByTurn[tid] = []
                return bucket
            }
            var taken: [ToolCallState] = []
            var remaining: [ToolCallState] = []
            for item in bucket {
                if item.seq == 0 || item.seq <= cutoffSeq {
                    taken.append(item)
                } else {
                    remaining.append(item)
                }
            }
            toolsByTurn[tid] = remaining
            return taken
        }

        func drainPinned(_ tid: String, cutoffSeq: Int64, takeAll: Bool) -> [WorkLogPayload] {
            guard let bucket = pinnedByTurn[tid], !bucket.isEmpty else { return [] }
            if takeAll || cutoffSeq <= 0 {
                pinnedByTurn[tid] = []
                return bucket
            }
            var taken: [WorkLogPayload] = []
            var remaining: [WorkLogPayload] = []
            for item in bucket {
                if item.seq == 0 || item.seq <= cutoffSeq {
                    taken.append(item)
                } else {
                    remaining.append(item)
                }
            }
            pinnedByTurn[tid] = remaining
            return taken
        }

        // Pre-scan per-message lookahead inside each turnId (matching Go presenter.go:408-428).
        var nextSteerSeqAfter = Array(repeating: Int64(0), count: orderedMessages.count)
        var hasLaterAssistantInTurn = Array(repeating: false, count: orderedMessages.count)
        var seenSteerSeqByTurn: [String: Int64] = [:]
        var seenAsstByTurn: [String: Bool] = [:]
        var harnessByTurn: [String: String] = [:]
        for msg in orderedMessages {
            let tid = msg.turnId.trimmingCharacters(in: .whitespacesAndNewlines)
            if !tid.isEmpty && !msg.harness.isEmpty {
                harnessByTurn[tid] = msg.harness
            }
        }
        for i in stride(from: orderedMessages.count - 1, through: 0, by: -1) {
            let m = orderedMessages[i]
            let tid = m.turnId.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !tid.isEmpty else { continue }
            nextSteerSeqAfter[i] = seenSteerSeqByTurn[tid] ?? 0
            hasLaterAssistantInTurn[i] = seenAsstByTurn[tid] ?? false
            if m.role == ProtocolConstants.roleUser && m.steered && m.seq > 0 {
                seenSteerSeqByTurn[tid] = m.seq
            } else if m.role == ProtocolConstants.roleAssistant {
                seenAsstByTurn[tid] = true
            }
        }

        var knownPeerIds: Set<String> = []
        for pm in tl.peerMessages {
            let id = pm.id.trimmingCharacters(in: .whitespacesAndNewlines)
            if !id.isEmpty { knownPeerIds.insert(id) }
        }
        var peerTriggerByTurn: [String: PeerTurnTriggerDto] = [:]
        var wokePeerIds: Set<String> = []
        var steeredPeerIds: Set<String> = []
        var triggerSeqByPeerId: [String: Int64] = [:]
        var triggerTsByPeerId: [String: Int64] = [:]

        var synthCountByTurn: [String: Int] = [:]
        var normalEntries: [IndexedFallbackEntry] = []
        var orderCounter = 0

        func emitSyntheticAssistant(turnId tid: String, cutoffSeq: Int64, takeAll: Bool, settledByBarrier: Bool) {
            guard !tid.isEmpty else { return }
            let turnThoughts = drainThoughts(tid, cutoffSeq: cutoffSeq, takeAll: takeAll)
            let turnTools = drainTools(tid, cutoffSeq: cutoffSeq, takeAll: takeAll)
            let turnPinned = drainPinned(tid, cutoffSeq: cutoffSeq, takeAll: takeAll)
            guard !turnThoughts.isEmpty || !turnTools.isEmpty || !turnPinned.isEmpty else { return }

            let segIdx = synthCountByTurn[tid] ?? 0
            synthCountByTurn[tid] = segIdx + 1
            let key = segIdx > 0
                ? "asst-pending-\(tl.sessionId)-\(tid)-seg-\(segIdx)"
                : "asst-pending-\(tl.sessionId)-\(tid)"

            let turnCompleted = tl.turns[tid]?.completed == true
            let activeTools = turnTools.filter {
                let s = $0.status.lowercased()
                return s == "running" || s == "in_progress" || s == "pending"
            }
            let completedTools = turnTools.filter {
                let s = $0.status.lowercased()
                return s != "running" && s != "in_progress" && s != "pending"
            }
            let streaming = turnThoughts.contains(where: { !$0.completed })
                || !activeTools.isEmpty
                || (!settledByBarrier && isSessionRunning && !turnCompleted)

            let minSeqCandidates = [
                turnThoughts.first?.seq ?? 0,
                turnTools.first?.seq ?? 0,
                turnPinned.first?.seq ?? 0
            ].filter { $0 > 0 }
            let minTsCandidates = [
                turnThoughts.first.flatMap { parseIsoTimestampMs($0.timestamp) },
                turnTools.first.flatMap { parseIsoTimestampMs($0.timestamp) }
            ].compactMap { $0 }

            let item = TimelineRenderItemDto(
                key: key,
                kind: ProtocolConstants.timelineKindAssistantTurn,
                turnId: tid,
                harness: (harnessByTurn[tid]?.isEmpty == false ? harnessByTurn[tid]! : sessionHarness),
                thoughts: turnThoughts,
                toolCalls: turnTools,
                activeToolCalls: activeTools,
                completedToolCalls: completedTools,
                pinnedSubagents: turnPinned,
                isStreaming: streaming,
                isSyntheticPlaceholder: true,
                peerTrigger: peerTriggerByTurn[tid]
            )
            normalEntries.append(IndexedFallbackEntry(
                item: item,
                seq: minSeqCandidates.min() ?? 0,
                tsMs: minTsCandidates.min(),
                order: orderCounter
            ))
            orderCounter += 1
        }

        var lastActiveTurnId = ""
        for (idx, msg) in orderedMessages.enumerated() {
            let trimmedId = msg.id.trimmingCharacters(in: .whitespacesAndNewlines)
            let stableMsgKey = trimmedId.isEmpty ? "\(tl.sessionId)-\(msg.seq)-\(idx)" : trimmedId
            let tid = msg.turnId.trimmingCharacters(in: .whitespacesAndNewlines)
            let msgTs = parseIsoTimestampMs(msg.timestamp)

            if msg.role == ProtocolConstants.roleUser {
                if msg.steered {
                    if !tid.isEmpty && msg.seq > 0 {
                        emitSyntheticAssistant(turnId: tid, cutoffSeq: msg.seq, takeAll: false, settledByBarrier: true)
                    }
                    if !tid.isEmpty { lastActiveTurnId = tid }
                } else {
                    if !lastActiveTurnId.isEmpty && lastActiveTurnId != tid {
                        emitSyntheticAssistant(turnId: lastActiveTurnId, cutoffSeq: 0, takeAll: true, settledByBarrier: true)
                    }
                    if !tid.isEmpty { lastActiveTurnId = tid }
                }

                if let parsedPeer = parsePeerTurnPrompt(msg.content, steered: msg.steered) {
                    let triggerDto = PeerTurnTriggerDto(
                        messageId: parsedPeer.messageId,
                        fromSessionId: parsedPeer.fromSessionId,
                        fromTitle: parsedPeer.fromTitle,
                        fromHarness: parsedPeer.fromHarness,
                        fromBranch: parsedPeer.fromBranch,
                        kind: parsedPeer.kind,
                        replyToId: parsedPeer.replyToId,
                        body: parsedPeer.body,
                        artifacts: parsedPeer.artifacts,
                        hopDepth: parsedPeer.hopDepth,
                        steered: parsedPeer.steered,
                        overlapNotice: parsedPeer.overlapNotice
                    )
                    if !tid.isEmpty && (!parsedPeer.overlapNotice || peerTriggerByTurn[tid] == nil) {
                        peerTriggerByTurn[tid] = triggerDto
                    }
                    let peerId = parsedPeer.messageId.trimmingCharacters(in: .whitespacesAndNewlines)
                    if !peerId.isEmpty && knownPeerIds.contains(peerId) {
                        if msg.steered {
                            steeredPeerIds.insert(peerId)
                        } else if !parsedPeer.overlapNotice {
                            wokePeerIds.insert(peerId)
                        }
                        if msg.seq > 0 && triggerSeqByPeerId[peerId] == nil {
                            triggerSeqByPeerId[peerId] = msg.seq
                        }
                        if let msgTs, triggerTsByPeerId[peerId] == nil {
                            triggerTsByPeerId[peerId] = msgTs
                        }
                        continue
                    }
                }

                normalEntries.append(IndexedFallbackEntry(
                    item: TimelineRenderItemDto(
                        key: "u-\(stableMsgKey)-\(msg.seq)",
                        kind: ProtocolConstants.timelineKindUser,
                        turnId: msg.turnId,
                        harness: msg.harness,
                        message: msg
                    ),
                    seq: msg.seq,
                    tsMs: msgTs,
                    order: orderCounter
                ))
                orderCounter += 1
            } else if msg.role == ProtocolConstants.roleSystem {
                normalEntries.append(IndexedFallbackEntry(
                    item: TimelineRenderItemDto(
                        key: "sys-\(stableMsgKey)-\(msg.seq)",
                        kind: ProtocolConstants.timelineKindSystem,
                        turnId: msg.turnId,
                        message: msg
                    ),
                    seq: msg.seq,
                    tsMs: msgTs,
                    order: orderCounter
                ))
                orderCounter += 1
            } else {
                if !tid.isEmpty { lastActiveTurnId = tid }
                let effEndSeq = max(msg.seq, msg.lastSeq)
                let cutoffSeq: Int64
                let takeAll: Bool
                if msg.streaming {
                    if nextSteerSeqAfter[idx] > 0 {
                        cutoffSeq = nextSteerSeqAfter[idx]
                        takeAll = false
                    } else if hasLaterAssistantInTurn[idx] && effEndSeq > 0 {
                        cutoffSeq = effEndSeq
                        takeAll = false
                    } else {
                        cutoffSeq = 0
                        takeAll = true
                    }
                } else {
                    let hasProse = !msg.content.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                    if effEndSeq > 0 && (nextSteerSeqAfter[idx] > 0 || hasLaterAssistantInTurn[idx] || hasProse) {
                        cutoffSeq = effEndSeq
                        takeAll = false
                    } else {
                        cutoffSeq = 0
                        takeAll = true
                    }
                }

                let turnThoughts = tid.isEmpty ? [] : drainThoughts(tid, cutoffSeq: cutoffSeq, takeAll: takeAll)
                let turnTools = tid.isEmpty ? [] : drainTools(tid, cutoffSeq: cutoffSeq, takeAll: takeAll)
                let turnPinned = tid.isEmpty ? [] : drainPinned(tid, cutoffSeq: cutoffSeq, takeAll: takeAll)
                let activeTools = turnTools.filter {
                    let s = $0.status.lowercased()
                    return s == "running" || s == "in_progress" || s == "pending"
                }
                let completedTools = turnTools.filter {
                    let s = $0.status.lowercased()
                    return s != "running" && s != "in_progress" && s != "pending"
                }
                let resolvedHarness = !msg.harness.isEmpty
                    ? msg.harness
                    : ((harnessByTurn[tid]?.isEmpty == false ? harnessByTurn[tid]! : sessionHarness))
                let streaming = msg.streaming || turnThoughts.contains(where: { !$0.completed }) || !activeTools.isEmpty

                normalEntries.append(IndexedFallbackEntry(
                    item: TimelineRenderItemDto(
                        key: "a-\(stableMsgKey)-\(msg.seq)",
                        kind: ProtocolConstants.timelineKindAssistantTurn,
                        turnId: msg.turnId,
                        harness: resolvedHarness,
                        message: msg,
                        thoughts: turnThoughts,
                        toolCalls: turnTools,
                        activeToolCalls: activeTools,
                        completedToolCalls: completedTools,
                        pinnedSubagents: turnPinned,
                        isStreaming: streaming,
                        isSyntheticPlaceholder: false,
                        stopReason: msg.stopReason,
                        peerTrigger: peerTriggerByTurn[tid]
                    ),
                    seq: msg.seq,
                    tsMs: msgTs,
                    order: orderCounter
                ))
                orderCounter += 1
            }
        }

        // Flush remaining unattached thoughts/tools/pinnedSubagents into synthetic placeholders.
        var flushedTurns: Set<String> = []
        for tid in thoughtTurnOrder + toolTurnOrder + pinnedTurnOrder where !tid.isEmpty {
            guard flushedTurns.insert(tid).inserted else { continue }
            let settled = !lastActiveTurnId.isEmpty && tid != lastActiveTurnId
            emitSyntheticAssistant(turnId: tid, cutoffSeq: 0, takeAll: true, settledByBarrier: settled)
        }

        // Build peer entries ordered by seq/timestamp and interleave with normalEntries.
        var peerEntries: [IndexedFallbackEntry] = []
        for (idx, pm) in tl.peerMessages.enumerated() {
            let rawId = pm.id.trimmingCharacters(in: .whitespacesAndNewlines)
            let peerKeyId = rawId.isEmpty ? "\(tl.sessionId)-\(pm.deliveredSeq)-\(idx)" : rawId
            let isWoke = !rawId.isEmpty && wokePeerIds.contains(rawId)
            let isSteered = !rawId.isEmpty && steeredPeerIds.contains(rawId)
            let trigSeq = triggerSeqByPeerId[rawId] ?? 0
            let entrySeq: Int64 = ((isWoke || isSteered) && trigSeq > 0)
                ? trigSeq
                : (pm.deliveredSeq > 0 ? pm.deliveredSeq : trigSeq)
            let pmTs = parseIsoTimestampMs(pm.createdAt)
            let trigTs = triggerTsByPeerId[rawId]
            let entryTs: Int64? = ((isWoke || isSteered) && trigTs != nil) ? trigTs : (pmTs ?? trigTs)
            let direction: String = {
                if pm.fromSessionId == session?.id {
                    return pm.toSessionId.isEmpty ? "broadcast_out" : "outgoing"
                }
                return pm.toSessionId.isEmpty ? "broadcast_in" : "incoming"
            }()

            peerEntries.append(IndexedFallbackEntry(
                item: TimelineRenderItemDto(
                    key: "peer-\(peerKeyId)",
                    kind: ProtocolConstants.timelineKindPeer,
                    peerMessage: pm,
                    peerDirection: direction,
                    peerWokeTurn: isWoke,
                    peerSteeredTurn: isSteered
                ),
                seq: entrySeq,
                tsMs: entryTs,
                order: idx
            ))
        }
        peerEntries.sort { a, b in
            if a.seq > 0 && b.seq > 0 && a.seq != b.seq { return a.seq < b.seq }
            if let ta = a.tsMs, let tb = b.tsMs, ta != tb { return ta < tb }
            return a.order < b.order
        }

        // Build optimistic entries ordered by createdAt timestamp.
        var optimisticEntries: [IndexedFallbackEntry] = tl.optimistic.enumerated().map { idx, opt in
            let optKey = opt.clientMsgId.trimmingCharacters(in: .whitespacesAndNewlines)
            let key = optKey.isEmpty ? "opt-\(idx)" : "opt-\(optKey)"
            return IndexedFallbackEntry(
                item: TimelineRenderItemDto(
                    key: key,
                    kind: ProtocolConstants.timelineKindOptimistic,
                    optimistic: opt
                ),
                seq: 0,
                tsMs: parseIsoTimestampMs(opt.createdAt),
                order: idx
            )
        }
        optimisticEntries.sort { a, b in
            if let ta = a.tsMs, let tb = b.tsMs, ta != tb { return ta < tb }
            return a.order < b.order
        }

        // Two-pointer merge normalEntries and peerEntries.
        var mergedEntries: [IndexedFallbackEntry] = []
        mergedEntries.reserveCapacity(normalEntries.count + peerEntries.count + optimisticEntries.count + 1)
        var ni = 0
        var pi = 0
        while ni < normalEntries.count && pi < peerEntries.count {
            let n = normalEntries[ni]
            let p = peerEntries[pi]
            let peerBeforeNormal: Bool = {
                if p.seq > 0 && n.seq > 0 { return p.seq < n.seq }
                if let pt = p.tsMs, let nt = n.tsMs, pt != nt { return pt < nt }
                return false
            }()
            if peerBeforeNormal {
                mergedEntries.append(p)
                pi += 1
            } else {
                mergedEntries.append(n)
                ni += 1
            }
        }
        while ni < normalEntries.count {
            mergedEntries.append(normalEntries[ni])
            ni += 1
        }
        while pi < peerEntries.count {
            mergedEntries.append(peerEntries[pi])
            pi += 1
        }

        // Interleave optimistic entries by timestamp (items without earlier timestamp remain at tail).
        var finalItems: [TimelineRenderItemDto] = []
        finalItems.reserveCapacity(mergedEntries.count + optimisticEntries.count + 1)
        var mi = 0
        var oi = 0
        while mi < mergedEntries.count && oi < optimisticEntries.count {
            let m = mergedEntries[mi]
            let o = optimisticEntries[oi]
            let optBeforeMerged: Bool = {
                if let ot = o.tsMs, let mt = m.tsMs { return ot < mt }
                return false
            }()
            if optBeforeMerged {
                finalItems.append(o.item)
                oi += 1
            } else {
                finalItems.append(m.item)
                mi += 1
            }
        }
        while mi < mergedEntries.count {
            finalItems.append(mergedEntries[mi].item)
            mi += 1
        }
        while oi < optimisticEntries.count {
            finalItems.append(optimisticEntries[oi].item)
            oi += 1
        }

        if let err = tl.lastError {
            finalItems.append(TimelineRenderItemDto(
                key: "session-error-\(tl.sessionId)",
                kind: ProtocolConstants.timelineKindSessionError,
                sessionError: err
            ))
        }

        // Ensure unique keys so SwiftUI ForEach never collides.
        var seenKeys: [String: Int] = [:]
        for i in finalItems.indices {
            let k = finalItems[i].key
            if let count = seenKeys[k] {
                seenKeys[k] = count + 1
                finalItems[i].key = "\(k)-\(count)"
            } else {
                seenKeys[k] = 1
            }
        }
        return finalItems
    }
}

// MARK: - Lightweight Attachment File Preview Sheet

@MainActor
private struct AttachmentFilePreviewSheet: View {
    let target: AttachmentPreviewTarget

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.dismiss) private var dismiss
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    @State private var loading = true
    @State private var content = ""
    @State private var loadError: UiMessageSpec?
    @State private var reloadNonce = 0

    private var fileName: String {
        let base = (target.filePath as NSString).lastPathComponent
        return base.isEmpty ? target.filePath : base
    }

    var body: some View {
        NavigationStack {
            VStack(alignment: .leading, spacing: 0) {
                HStack(spacing: SkeinWidgetTokens.space2) {
                    Text(target.filePath)
                        .font(.skeinMono(size: 11))
                        .foregroundStyle(palette.textMuted)
                        .lineLimit(1)
                        .truncationMode(.middle)
                    Spacer()
                    if target.startLine > 0 {
                        let lineText = target.endLine > target.startLine
                            ? skeinTr(locale, SkeinStr.markdown_file_link_lines, target.startLine, target.endLine)
                            : skeinTr(locale, SkeinStr.markdown_file_link_line, target.startLine)
                        Text(lineText)
                            .font(.skeinMono(size: 10.5, weight: .semibold))
                            .foregroundStyle(palette.accent)
                            .padding(.horizontal, 7)
                            .padding(.vertical, 2)
                            .background(palette.accent.opacity(0.14))
                            .clipShape(Capsule())
                    }
                }
                .padding(.horizontal, SkeinWidgetTokens.space4)
                .padding(.vertical, SkeinWidgetTokens.space2)
                .background(palette.surface)
                .overlay(alignment: .bottom) {
                    Rectangle().fill(palette.borderSubtle).frame(height: 1)
                }

                if loading {
                    HStack(spacing: SkeinWidgetTokens.space2) {
                        ProgressView().tint(palette.accent)
                        Text(skeinTr(locale, SkeinStr.common_loading))
                            .font(.skein(size: 13))
                            .foregroundStyle(palette.textMuted)
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else if let err = loadError {
                    VStack(spacing: SkeinWidgetTokens.space3) {
                        Image(systemName: "exclamationmark.triangle.fill")
                            .font(.system(size: 24))
                            .foregroundStyle(palette.badgeWarning)
                        Text(err.resolve(localeTag: locale))
                            .font(.skein(size: 13))
                            .foregroundStyle(palette.textMuted)
                            .multilineTextAlignment(.center)
                        Button {
                            reloadNonce += 1
                        } label: {
                            Text(skeinTr(locale, SkeinStr.common_retry))
                                .font(.skein(size: 13, weight: .semibold))
                                .foregroundStyle(palette.primaryButtonColors.foreground)
                                .padding(.horizontal, SkeinWidgetTokens.space3)
                                .frame(minWidth: 44, minHeight: 44)
                                .background(palette.primaryButtonColors.background)
                                .clipShape(Capsule())
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                    .padding(SkeinWidgetTokens.space4)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    ScrollView([.vertical, .horizontal], showsIndicators: true) {
                        Text(content)
                            .font(.skeinMono(size: 12))
                            .foregroundStyle(palette.text)
                            .textSelection(.enabled)
                            .padding(SkeinWidgetTokens.space3)
                            .frame(maxWidth: .infinity, alignment: .topLeading)
                    }
                }
            }
            .background(palette.background)
            .navigationTitle(fileName)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button(skeinTr(locale, SkeinStr.common_close)) { dismiss() }
                        .foregroundStyle(palette.textMuted)
                }
                ToolbarItem(placement: .topBarTrailing) {
                    if !content.isEmpty {
                        Button {
                            UIPasteboard.general.string = content
                            store.showToast(title: .key(SkeinStr.common_copied), tone: .success)
                        } label: {
                            Label(skeinTr(locale, SkeinStr.common_copy), systemImage: "doc.on.doc")
                                .font(.skein(size: 13, weight: .medium))
                                .foregroundStyle(palette.accent)
                                .frame(minWidth: 44, minHeight: 44)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
            .task(id: "\(target.id)|\(reloadNonce)") {
                await loadFileChunk()
            }
        }
        .presentationDetents([.large])
    }

    private func loadFileChunk() async {
        let requestedId = target.id
        loading = true
        loadError = nil
        do {
            let chunk = try await store.client.readWorkspaceFileChunk(
                hostId: target.hostId,
                projectId: target.projectId,
                worktreeId: target.worktreeId,
                filePath: target.filePath,
                offset: 0,
                maxBytes: 131_072
            )
            guard !Task.isCancelled, target.id == requestedId else { return }
            let rawData = Data(base64Encoded: chunk.dataBase64) ?? Data()
            content = String(data: rawData, encoding: .utf8) ?? String(decoding: rawData, as: UTF8.self)
        } catch {
            guard !Task.isCancelled, target.id == requestedId else { return }
            loadError = SkeinErrorLocalizer.fromError(error)
        }
        if target.id == requestedId {
            loading = false
        }
    }
}
