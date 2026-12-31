import Foundation
import SwiftUI

// MARK: - PeerCardView

@MainActor
public struct PeerCardView: View {
    public let peerMessage: PeerMessage?
    public let trigger: ParsedPeerPrompt?
    public let isOutgoing: Bool
    public let hostId: String
    public let projectId: String
    public let worktreeId: String
    public let onJumpToThread: ((String) -> Void)?
    public let searchQuery: String
    public let replyToSender: String
    public let replyPreview: String
    public let wokeTurn: Bool

    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var expanded: Bool

    public init(
        peerMessage: PeerMessage? = nil,
        trigger: ParsedPeerPrompt? = nil,
        isOutgoing: Bool = false,
        hostId: String = "",
        projectId: String = "",
        worktreeId: String = "",
        initiallyExpanded: Bool = false,
        onJumpToThread: ((String) -> Void)? = nil,
        searchQuery: String = "",
        replyToSender: String = "",
        replyPreview: String = "",
        wokeTurn: Bool = false
    ) {
        self.peerMessage = peerMessage
        self.trigger = trigger
        self.isOutgoing = isOutgoing
        self.hostId = hostId
        self.projectId = projectId
        self.worktreeId = worktreeId
        self.onJumpToThread = onJumpToThread
        self.searchQuery = searchQuery
        self.replyToSender = replyToSender
        self.replyPreview = replyPreview
        self.wokeTurn = wokeTurn
        _expanded = State(initialValue: initiallyExpanded)
    }

    private var kind: String {
        (peerMessage?.kind ?? trigger?.kind ?? ProtocolConstants.peerMsgInfo).lowercased()
    }

    private var bodyText: String {
        let raw = peerMessage?.body ?? trigger?.body ?? ""
        return raw.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    private var senderTitle: String {
        if let msg = peerMessage {
            let name = isOutgoing ? msg.toTitle : msg.fromTitle
            if !name.isEmpty { return name }
            let sid = isOutgoing ? msg.toSessionId : msg.fromSessionId
            return sid.isEmpty ? skeinTr(locale, SkeinStr.peer_sender_fallback) : sid
        }
        if let t = trigger {
            if t.overlapNotice {
                let overlapTarget: String = {
                    if let firstFile = t.artifacts.first(where: { !$0.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }) {
                        let clean = firstFile.trimmingCharacters(in: .whitespacesAndNewlines)
                        let base = (clean as NSString).lastPathComponent
                        if t.artifacts.count > 1 {
                            return "\(base) +\(t.artifacts.count - 1)"
                        }
                        return base
                    }
                    let summary = summarizePeerBody(t.body, maxChars: 48)
                    if !summary.isEmpty { return summary }
                    if !t.fromTitle.isEmpty { return t.fromTitle }
                    return t.fromSessionId.isEmpty ? skeinTr(locale, SkeinStr.peer_sender_fallback) : t.fromSessionId
                }()
                return skeinTr(locale, SkeinStr.peer_overlap_warning, overlapTarget)
            }
            if !t.fromTitle.isEmpty { return t.fromTitle }
            return t.fromSessionId.isEmpty ? skeinTr(locale, SkeinStr.peer_sender_fallback) : t.fromSessionId
        }
        return skeinTr(locale, SkeinStr.peer_sender_fallback)
    }

    private var trimmedReplySender: String {
        replyToSender.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    private var trimmedReplyPreview: String {
        replyPreview.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    private var hasReplyContext: Bool {
        !trimmedReplySender.isEmpty || !trimmedReplyPreview.isEmpty
    }

    private var replyQuoteLine: String {
        if !trimmedReplySender.isEmpty && !trimmedReplyPreview.isEmpty {
            return "↩ " + skeinTr(locale, SkeinStr.peer_card_reply_context, trimmedReplySender, trimmedReplyPreview)
        }
        if !trimmedReplyPreview.isEmpty {
            return "↩ " + skeinTr(
                locale,
                SkeinStr.peer_card_reply_context,
                skeinTr(locale, SkeinStr.peer_sender_fallback),
                trimmedReplyPreview
            )
        }
        return "↩ " + skeinTr(locale, SkeinStr.peer_turn_responding_to, trimmedReplySender)
    }

    private var matchesSearchQuery: Bool {
        let q = searchQuery.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !q.isEmpty else { return false }
        let haystack = [bodyText, senderTitle, branchName, trimmedReplySender, trimmedReplyPreview, artifacts.joined(separator: " ")]
            .joined(separator: "\n")
        return haystack.localizedCaseInsensitiveContains(q)
    }

    private var harnessKind: String {
        if let msg = peerMessage {
            return isOutgoing ? msg.toHarness : msg.fromHarness
        }
        return trigger?.fromHarness ?? ""
    }

    private var branchName: String {
        if let msg = peerMessage {
            return isOutgoing ? msg.toBranch : msg.fromBranch
        }
        return trigger?.fromBranch ?? ""
    }

    private var targetSessionId: String {
        if let msg = peerMessage {
            return isOutgoing ? msg.toSessionId : msg.fromSessionId
        }
        return trigger?.fromSessionId ?? ""
    }

    private var artifacts: [String] {
        peerMessage?.artifacts ?? trigger?.artifacts ?? []
    }

    private var hopDepth: Int {
        peerMessage?.hopDepth ?? trigger?.hopDepth ?? 0
    }

    private var kindColor: Color {
        switch kind {
        case ProtocolConstants.peerMsgAlert: return palette.badgeWarning
        case ProtocolConstants.peerMsgQuestion: return palette.accent
        case ProtocolConstants.peerMsgAnswer: return palette.badgeSuccess
        case ProtocolConstants.peerMsgHandoff: return palette.statusRelay
        case ProtocolConstants.peerMsgClaim: return palette.statusSteer
        case ProtocolConstants.peerMsgSpawn: return palette.colleague2
        default: return palette.statusInfo
        }
    }

    private var kindLabelKey: String {
        switch kind {
        case ProtocolConstants.peerMsgAlert: return SkeinStr.peer_kind_alert
        case ProtocolConstants.peerMsgQuestion: return SkeinStr.peer_kind_question
        case ProtocolConstants.peerMsgAnswer: return SkeinStr.peer_kind_answer
        case ProtocolConstants.peerMsgHandoff: return SkeinStr.peer_kind_handoff
        case ProtocolConstants.peerMsgClaim: return SkeinStr.peer_kind_claim
        case ProtocolConstants.peerMsgSpawn: return SkeinStr.peer_kind_spawn
        default: return SkeinStr.peer_kind_info
        }
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceTight) {
            // Header row
            Button {
                withAnimation(SkeinMotion.fast(reduceMotion: reduceMotion)) {
                    expanded.toggle()
                }
            } label: {
                HStack(spacing: SkeinWidgetTokens.spaceTight) {
                    if !harnessKind.isEmpty {
                        BrandLogoView(brandId: resolveHarnessBrandId(harnessKind), size: 15)
                    } else {
                        Image(systemName: isOutgoing ? "arrow.up.right.circle.fill" : "arrow.down.left.circle.fill")
                            .font(.system(size: 13))
                            .foregroundStyle(kindColor)
                    }

                    Text(senderTitle)
                        .font(.skein(size: 12.5, weight: .semibold))
                        .foregroundStyle(palette.text)
                        .lineLimit(1)

                    Text(skeinTr(locale, kindLabelKey))
                        .font(.skein(size: 10.5, weight: .semibold))
                        .foregroundStyle(kindColor)
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(kindColor.opacity(0.14))
                        .clipShape(Capsule())

                    if wokeTurn {
                        Text(skeinTr(locale, SkeinStr.peer_card_woke_badge))
                            .font(.skein(size: 10, weight: .semibold))
                            .foregroundStyle(palette.statusInfo)
                            .padding(.horizontal, 5)
                            .padding(.vertical, 1.5)
                            .background(palette.statusInfo.opacity(0.14))
                            .clipShape(Capsule())
                    }

                    if trigger?.steered == true {
                        Text(skeinTr(locale, SkeinStr.peer_card_steered_badge))
                            .font(.skein(size: 10, weight: .semibold))
                            .foregroundStyle(palette.statusSteer)
                            .padding(.horizontal, 5)
                            .padding(.vertical, 1.5)
                            .background(palette.statusSteer.opacity(0.14))
                            .clipShape(Capsule())
                    }

                    Spacer(minLength: 4)

                    if hopDepth >= 2 {
                        Text(skeinTr(locale, SkeinStr.peer_card_hop_depth, hopDepth))
                            .font(.skeinMono(size: 10))
                            .foregroundStyle(palette.textMuted)
                    }

                    Image(systemName: "chevron.down")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(palette.textMuted)
                        .rotationEffect(.degrees(expanded ? 180 : 0))
                }
                .frame(maxWidth: .infinity, minHeight: 44)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            // Secondary metadata line
            HStack(spacing: SkeinWidgetTokens.spaceTight) {
                Text(skeinTr(locale, isOutgoing ? SkeinStr.peer_card_sent : SkeinStr.peer_card_received))
                    .font(.skein(size: 11))
                    .foregroundStyle(palette.textMuted)
                if !branchName.isEmpty {
                    Text("· \(branchName)")
                        .font(.skeinMono(size: 10.5))
                        .foregroundStyle(palette.textMuted)
                        .lineLimit(1)
                }
                Spacer(minLength: 4)
                if !targetSessionId.isEmpty, let onJump = onJumpToThread {
                    Button {
                        onJump(targetSessionId)
                    } label: {
                        HStack(spacing: 3) {
                            Text(skeinTr(locale, SkeinStr.peer_jump_to_thread))
                                .font(.skein(size: 11, weight: .medium))
                            Image(systemName: "arrow.up.right")
                                .font(.system(size: 10, weight: .semibold))
                        }
                        .foregroundStyle(palette.accent)
                        .padding(.horizontal, 6)
                        .frame(minWidth: 44, minHeight: 44)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }

            if hasReplyContext {
                Text(replyQuoteLine)
                    .font(.skein(size: 11.5))
                    .foregroundStyle(palette.textMuted)
                    .lineLimit(2)
                    .padding(.horizontal, SkeinWidgetTokens.space2)
                    .padding(.vertical, 4)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(palette.surfaceInset)
                    .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusSM))
            }

            if expanded {
                if !bodyText.isEmpty {
                    MarkdownRendererView(
                        markdown: bodyText,
                        hostId: hostId,
                        projectId: projectId,
                        worktreeId: worktreeId,
                        searchQuery: searchQuery,
                        fontSize: 13.5,
                        compact: true
                    )
                    .padding(.top, 2)
                }

                if !artifacts.isEmpty {
                    VStack(alignment: .leading, spacing: 4) {
                        Text(skeinTr(locale, SkeinStr.peer_artifacts_label))
                            .font(.skein(size: 10.5, weight: .semibold))
                            .foregroundStyle(palette.textMuted)
                        ScrollView(.horizontal, showsIndicators: false) {
                            HStack(spacing: 6) {
                                ForEach(artifacts, id: \.self) { path in
                                    Text((path as NSString).lastPathComponent)
                                        .font(.skeinMono(size: 10.5))
                                        .foregroundStyle(palette.text)
                                        .padding(.horizontal, 7)
                                        .padding(.vertical, 3)
                                        .background(palette.surfaceInset)
                                        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusSM))
                                        .overlay(
                                            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusSM)
                                                .strokeBorder(palette.borderSubtle, lineWidth: 0.75)
                                        )
                                }
                            }
                        }
                    }
                    .padding(.top, 2)
                }
            } else if !bodyText.isEmpty {
                Text(summarizePeerBody(bodyText, maxChars: 96))
                    .font(.skein(size: 12.5))
                    .foregroundStyle(palette.textMuted)
                    .lineLimit(1)
            }
        }
        .padding(SkeinWidgetTokens.space3)
        .background(palette.surface)
        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL))
        .overlay(
            RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL)
                .strokeBorder(kindColor.opacity(0.35), lineWidth: 1)
        )
        .overlay(alignment: .leading) {
            RoundedRectangle(cornerRadius: 2)
                .fill(kindColor)
                .frame(width: 3)
                .padding(.vertical, 8)
                .padding(.leading, 1)
        }
        .onAppear {
            if matchesSearchQuery {
                expanded = true
            }
        }
        .onChange(of: searchQuery) { _ in
            if matchesSearchQuery {
                expanded = true
            }
        }
    }
}
