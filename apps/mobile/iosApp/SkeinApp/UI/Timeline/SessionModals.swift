import Foundation
import SwiftUI
import UIKit

// MARK: - RenameSessionSheet

@MainActor
public struct RenameSessionSheet: View {
    public let session: Session

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.dismiss) private var dismiss
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @State private var title: String
    @State private var saving = false

    public init(session: Session) {
        self.session = session
        _title = State(initialValue: session.title)
    }

    public var body: some View {
        NavigationStack {
            VStack(alignment: .leading, spacing: SkeinWidgetTokens.space3) {
                TextField(skeinTr(locale, SkeinStr.thread_rename_placeholder), text: $title)
                    .font(.skein(size: 15))
                    .foregroundStyle(palette.text)
                    .padding(SkeinWidgetTokens.space3)
                    .background(palette.surface)
                    .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                    .overlay(
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                            .strokeBorder(palette.borderControl, lineWidth: 1)
                    )
                    .submitLabel(.done)
                    .onSubmit { save() }

                Spacer()
            }
            .padding(SkeinWidgetTokens.space4)
            .background(palette.background)
            .navigationTitle(skeinTr(locale, SkeinStr.thread_rename_title))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button(skeinTr(locale, SkeinStr.common_cancel)) { dismiss() }
                        .foregroundStyle(palette.textMuted)
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Button(skeinTr(locale, SkeinStr.thread_rename_save)) { save() }
                        .fontWeight(.semibold)
                        .foregroundStyle(palette.accent)
                        .disabled(saving || title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
            }
        }
        .presentationDetents([.medium])
    }

    private func save() {
        let trimmed = title.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, !saving else { return }
        saving = true
        Task {
            do {
                try await store.client.renameSession(hostId: session.hostId, sessionId: session.id, title: trimmed)
                dismiss()
            } catch {
                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
                saving = false
            }
        }
    }
}

// MARK: - HandoffPreviewSheet

@MainActor
public struct HandoffPreviewSheet: View {
    public let session: Session

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.dismiss) private var dismiss
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @State private var targetHarness: String
    @State private var preview: ContextHandoffPacket?
    @State private var previewError: UiMessageSpec?
    @State private var reloadNonce: Int = 0
    @State private var loading = false
    @State private var isApplying = false

    public init(session: Session) {
        self.session = session
        let current = HarnessRegistry.normalizeKind(session.harness)
        let fallback = HarnessRegistry.builtinStructuredKinds.first(where: { $0 != current }) ?? ProtocolConstants.harnessCodex
        _targetHarness = State(initialValue: fallback)
    }

    private var harnessOptions: [HarnessInfo] {
        let hostHarnesses = store.snapshot.hosts.first(where: { $0.host.id == session.hostId })?.harnesses ?? []
        return HarnessRegistry.effectiveStructuredHarnesses(harnesses: hostHarnesses)
    }

    public var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: SkeinWidgetTokens.space3) {
                    Text(skeinTr(locale, SkeinStr.handoff_subtitle))
                        .font(.skein(size: 13))
                        .foregroundStyle(palette.textMuted)

                    // Target harness pills
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: SkeinWidgetTokens.space2) {
                            ForEach(harnessOptions) { hi in
                                let selected = HarnessRegistry.normalizeKind(targetHarness) == hi.kind
                                Button {
                                    targetHarness = hi.kind
                                } label: {
                                    HStack(spacing: SkeinWidgetTokens.spaceTight) {
                                        BrandLogoView(brandId: resolveHarnessBrandId(hi.kind), size: 16)
                                        Text(HarnessRegistry.shortLabel(hi.kind, info: hi))
                                            .font(.skein(size: 13, weight: selected ? .semibold : .medium))
                                            .foregroundStyle(selected ? palette.accent : palette.text)
                                    }
                                    .padding(.horizontal, SkeinWidgetTokens.space3)
                                    .frame(minWidth: 44, minHeight: 44)
                                    .background(selected ? palette.accent.opacity(0.14) : palette.surface)
                                    .clipShape(Capsule())
                                    .overlay(
                                        Capsule()
                                            .strokeBorder(selected ? palette.accent : palette.borderSubtle, lineWidth: 1)
                                    )
                                    .contentShape(Rectangle())
                                }
                                .buttonStyle(.plain)
                            }
                        }
                    }

                    if loading {
                        HStack(spacing: SkeinWidgetTokens.space2) {
                            ProgressView().tint(palette.accent)
                            Text(skeinTr(locale, SkeinStr.common_loading))
                                .font(.skein(size: 13))
                                .foregroundStyle(palette.textMuted)
                        }
                        .frame(maxWidth: .infinity, minHeight: 80)
                    } else if let err = previewError {
                        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                            HStack(alignment: .top, spacing: SkeinWidgetTokens.space2) {
                                Image(systemName: "exclamationmark.triangle.fill")
                                    .font(.system(size: 15))
                                    .foregroundStyle(palette.badgeWarning)
                                Text(err.resolve(localeTag: locale))
                                    .font(.skein(size: 13))
                                    .foregroundStyle(palette.text)
                            }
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
                        .padding(SkeinWidgetTokens.space3)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(palette.surface)
                        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        .overlay(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG).strokeBorder(palette.badgeWarning.opacity(0.45), lineWidth: 1))
                    } else if let pkt = preview {
                        // Budget summary card
                        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                            HStack(spacing: SkeinWidgetTokens.space2) {
                                BrandLogoView(brandId: resolveHarnessBrandId(pkt.sourceHarness.isEmpty ? session.harness : pkt.sourceHarness), size: 16)
                                Text(HarnessRegistry.shortLabel(pkt.sourceHarness.isEmpty ? session.harness : pkt.sourceHarness))
                                    .font(.skeinMono(size: 12.5, weight: .semibold))
                                    .foregroundStyle(palette.text)
                                Image(systemName: "arrow.right")
                                    .font(.system(size: 11))
                                    .foregroundStyle(palette.textMuted)
                                BrandLogoView(brandId: resolveHarnessBrandId(pkt.targetHarness.isEmpty ? targetHarness : pkt.targetHarness), size: 16)
                                Text(HarnessRegistry.shortLabel(pkt.targetHarness.isEmpty ? targetHarness : pkt.targetHarness))
                                    .font(.skeinMono(size: 12.5, weight: .semibold))
                                    .foregroundStyle(palette.text)
                            }
                            Text(skeinTr(locale, SkeinStr.handoff_tokens_summary, pkt.estimatedTokens, pkt.tokenCap, pkt.includedItems))
                                .font(.skeinMono(size: 11.5))
                                .foregroundStyle(palette.textMuted)
                        }
                        .padding(SkeinWidgetTokens.space3)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(palette.surface)
                        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        .overlay(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG).strokeBorder(palette.borderSubtle, lineWidth: 1))

                        if !pkt.changedFiles.isEmpty {
                            VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceTight) {
                                Text(skeinTr(locale, SkeinStr.handoff_changed_files_label))
                                    .font(.skein(size: 12, weight: .semibold))
                                    .foregroundStyle(palette.textMuted)
                                Text(pkt.changedFiles.joined(separator: "\n"))
                                    .font(.skeinMono(size: 11.5))
                                    .foregroundStyle(palette.text)
                                    .textSelection(.enabled)
                            }
                            .padding(SkeinWidgetTokens.space3)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .background(palette.surfaceInset)
                            .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        }

                        if !pkt.promptText.isEmpty {
                            VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceTight) {
                                HStack {
                                    Text(skeinTr(locale, SkeinStr.handoff_prompt_preview_label))
                                        .font(.skein(size: 12, weight: .semibold))
                                        .foregroundStyle(palette.textMuted)
                                    Spacer()
                                    Button {
                                        UIPasteboard.general.string = pkt.promptText
                                        store.showToast(title: .key(SkeinStr.common_copied), tone: .success)
                                    } label: {
                                        Label(skeinTr(locale, SkeinStr.common_copy), systemImage: "doc.on.doc")
                                            .font(.skein(size: 11.5, weight: .medium))
                                            .foregroundStyle(palette.accent)
                                            .frame(minWidth: 44, minHeight: 44)
                                            .contentShape(Rectangle())
                                    }
                                    .buttonStyle(.plain)
                                }
                                Text(pkt.promptText)
                                    .font(.skeinMono(size: 11.5))
                                    .foregroundStyle(palette.text)
                                    .textSelection(.enabled)
                            }
                            .padding(SkeinWidgetTokens.space3)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .background(palette.surfaceInset)
                            .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        }

                        Button {
                            applySwitch()
                        } label: {
                            HStack(spacing: SkeinWidgetTokens.space2) {
                                if isApplying { ProgressView().tint(palette.primaryButtonColors.foreground) }
                                Text(skeinTr(locale, SkeinStr.handoff_apply_switch))
                                    .font(.skein(size: 14, weight: .semibold))
                            }
                            .foregroundStyle(palette.primaryButtonColors.foreground)
                            .frame(maxWidth: .infinity, minHeight: 46)
                            .background(palette.primaryButtonColors.background)
                            .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .disabled(isApplying)
                    }
                }
                .padding(SkeinWidgetTokens.space4)
            }
            .background(palette.background)
            .navigationTitle(skeinTr(locale, SkeinStr.handoff_title))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button(skeinTr(locale, SkeinStr.common_close)) { dismiss() }
                        .foregroundStyle(palette.accent)
                }
            }
            .task(id: "\(targetHarness)|\(reloadNonce)") {
                let requested = targetHarness
                loading = true
                previewError = nil
                preview = nil
                do {
                    let result = try await store.client.previewSessionHandoff(
                        hostId: session.hostId,
                        sessionId: session.id,
                        targetHarness: requested
                    )
                    guard !Task.isCancelled, targetHarness == requested else { return }
                    preview = result
                } catch {
                    guard !Task.isCancelled, targetHarness == requested else { return }
                    let spec = SkeinErrorLocalizer.fromError(error)
                    previewError = spec
                    store.showToast(title: spec, tone: .warning)
                }
                if targetHarness == requested {
                    loading = false
                }
            }
        }
        .presentationDetents([.large])
    }

    private func applySwitch() {
        guard !isApplying else { return }
        isApplying = true
        let targetInfo = harnessOptions.first(where: { $0.kind == HarnessRegistry.normalizeKind(targetHarness) })
        let selectedModelInfo = targetInfo?.models.first(where: \.isDefault) ?? targetInfo?.models.first
        let defaultModel = selectedModelInfo?.id ?? ""
        let resolvedEffort: String = {
            let current = session.reasoningEffort.trimmingCharacters(in: .whitespacesAndNewlines)
            if !current.isEmpty {
                if let efforts = selectedModelInfo?.efforts, !efforts.isEmpty {
                    if efforts.contains(where: { $0.caseInsensitiveCompare(current) == .orderedSame }) {
                        return current
                    }
                } else {
                    return current
                }
            }
            return selectedModelInfo?.reasoningEffort ?? ""
        }()
        Task {
            do {
                try await store.client.setSessionHarness(
                    hostId: session.hostId,
                    sessionId: session.id,
                    harness: targetHarness,
                    model: defaultModel,
                    effort: resolvedEffort
                )
                dismiss()
            } catch {
                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
                isApplying = false
            }
        }
    }
}

// MARK: - MemoriesSheet

@MainActor
public struct MemoriesSheet: View {
    public let session: Session

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.dismiss) private var dismiss
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @State private var scope: String = "project"
    @State private var records: [MemoryRecord] = []
    @State private var loadError: UiMessageSpec?
    @State private var reloadNonce: Int = 0
    @State private var loading = false
    @State private var newKey = ""
    @State private var newContent = ""
    @State private var newTags = ""
    @State private var saving = false

    private let scopes: [(id: String, key: String)] = [
        ("session", SkeinStr.memories_scope_session),
        ("project", SkeinStr.memories_scope_project),
        ("office", SkeinStr.memories_scope_office),
        ("template", SkeinStr.memories_scope_template)
    ]

    public init(session: Session) {
        self.session = session
    }

    public var body: some View {
        NavigationStack {
            VStack(spacing: 0) {
                Picker("", selection: $scope) {
                    ForEach(scopes, id: \.id) { s in
                        Text(skeinTr(locale, s.key)).tag(s.id)
                    }
                }
                .pickerStyle(.segmented)
                .padding(.horizontal, SkeinWidgetTokens.space4)
                .padding(.vertical, SkeinWidgetTokens.space2)

                ScrollView {
                    VStack(alignment: .leading, spacing: SkeinWidgetTokens.space3) {
                        // Add memory card
                        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                            Text(skeinTr(locale, SkeinStr.memories_add_title))
                                .font(.skein(size: 13, weight: .semibold))
                                .foregroundStyle(palette.text)
                            TextField(skeinTr(locale, SkeinStr.memories_key_placeholder), text: $newKey)
                                .font(.skeinMono(size: 13))
                                .foregroundStyle(palette.text)
                                .padding(SkeinWidgetTokens.space2)
                                .background(palette.surfaceInset)
                                .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                                .overlay(
                                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD)
                                        .strokeBorder(palette.borderControl, lineWidth: 1)
                                )
                            TextField(skeinTr(locale, SkeinStr.memories_content_placeholder), text: $newContent, axis: .vertical)
                                .font(.skein(size: 13.5))
                                .foregroundStyle(palette.text)
                                .lineLimit(2...5)
                                .padding(SkeinWidgetTokens.space2)
                                .background(palette.surfaceInset)
                                .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                                .overlay(
                                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD)
                                        .strokeBorder(palette.borderControl, lineWidth: 1)
                                )
                            TextField(skeinTr(locale, SkeinStr.memories_tags_placeholder), text: $newTags)
                                .font(.skein(size: 12.5))
                                .foregroundStyle(palette.text)
                                .padding(SkeinWidgetTokens.space2)
                                .background(palette.surfaceInset)
                                .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD))
                                .overlay(
                                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusMD)
                                        .strokeBorder(palette.borderControl, lineWidth: 1)
                                )
                            Button {
                                saveMemory()
                            } label: {
                                Text(skeinTr(locale, SkeinStr.memories_save_btn))
                                    .font(.skein(size: 13, weight: .semibold))
                                    .foregroundStyle(palette.primaryButtonColors.foreground)
                                    .frame(maxWidth: .infinity, minHeight: 44)
                                    .background(palette.primaryButtonColors.background)
                                    .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                                    .contentShape(Rectangle())
                            }
                            .buttonStyle(.plain)
                            .disabled(saving || newKey.trimmingCharacters(in: .whitespaces).isEmpty || newContent.trimmingCharacters(in: .whitespaces).isEmpty)
                        }
                        .padding(SkeinWidgetTokens.space3)
                        .background(palette.surface)
                        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL))
                        .overlay(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL).strokeBorder(palette.borderSubtle, lineWidth: 1))

                        if let err = loadError {
                            VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                                HStack(alignment: .top, spacing: SkeinWidgetTokens.space2) {
                                    Image(systemName: "exclamationmark.triangle.fill")
                                        .font(.system(size: 14))
                                        .foregroundStyle(palette.badgeWarning)
                                    Text(err.resolve(localeTag: locale))
                                        .font(.skein(size: 13))
                                        .foregroundStyle(palette.text)
                                }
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
                            .padding(SkeinWidgetTokens.space3)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .background(palette.surface)
                            .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                            .overlay(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG).strokeBorder(palette.badgeWarning.opacity(0.45), lineWidth: 1))
                        }

                        if loading && records.isEmpty {
                            ProgressView()
                                .tint(palette.accent)
                                .frame(maxWidth: .infinity, minHeight: 60)
                        } else if records.isEmpty && loadError == nil {
                            Text(skeinTr(locale, SkeinStr.memories_empty))
                                .font(.skein(size: 13.5))
                                .foregroundStyle(palette.textMuted)
                                .frame(maxWidth: .infinity, minHeight: 80)
                        } else if !records.isEmpty {
                            if loading {
                                HStack(spacing: SkeinWidgetTokens.space2) {
                                    ProgressView().scaleEffect(0.75).tint(palette.accent)
                                    Text(skeinTr(locale, SkeinStr.common_loading))
                                        .font(.skein(size: 12))
                                        .foregroundStyle(palette.textMuted)
                                }
                                .frame(maxWidth: .infinity, alignment: .leading)
                            }
                            ForEach(records) { rec in
                                VStack(alignment: .leading, spacing: SkeinWidgetTokens.space1) {
                                    HStack {
                                        Text(rec.key)
                                            .font(.skeinMono(size: 12.5, weight: .semibold))
                                            .foregroundStyle(palette.text)
                                        Spacer()
                                        Button {
                                            deleteMemory(rec)
                                        } label: {
                                            Image(systemName: "trash")
                                                .font(.system(size: 13))
                                                .foregroundStyle(palette.badgeDeletion)
                                                .frame(minWidth: 44, minHeight: 44)
                                                .contentShape(Rectangle())
                                        }
                                        .buttonStyle(.plain)
                                        .accessibilityLabel(skeinTr(locale, SkeinStr.memories_delete_cd))
                                    }
                                    Text(rec.content)
                                        .font(.skein(size: 13))
                                        .foregroundStyle(palette.textMuted)
                                        .textSelection(.enabled)
                                    if !rec.tags.isEmpty {
                                        Text(rec.tags.joined(separator: " · "))
                                            .font(.skein(size: 11))
                                            .foregroundStyle(palette.accent)
                                    }
                                }
                                .padding(SkeinWidgetTokens.space3)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .background(palette.surface)
                                .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                                .overlay(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG).strokeBorder(palette.borderSubtle, lineWidth: 1))
                            }
                        }
                    }
                    .padding(SkeinWidgetTokens.space4)
                }
            }
            .background(palette.background)
            .navigationTitle(skeinTr(locale, SkeinStr.memories_title))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button(skeinTr(locale, SkeinStr.common_close)) { dismiss() }
                        .foregroundStyle(palette.accent)
                }
            }
            .task(id: "\(scope)|\(reloadNonce)") {
                await loadMemories()
            }
        }
        .presentationDetents([.large])
    }

    private func loadMemories() async {
        let requestedScope = scope
        loading = true
        loadError = nil
        do {
            let fetched = try await store.client.listMemories(
                hostId: session.hostId,
                projectId: session.projectId,
                sessionId: requestedScope == "session" ? session.id : "",
                scope: requestedScope
            )
            guard !Task.isCancelled, scope == requestedScope else { return }
            records = fetched
        } catch {
            guard !Task.isCancelled, scope == requestedScope else { return }
            loadError = SkeinErrorLocalizer.fromError(error)
        }
        if scope == requestedScope {
            loading = false
        }
    }

    private func saveMemory() {
        let key = newKey.trimmingCharacters(in: .whitespacesAndNewlines)
        let content = newContent.trimmingCharacters(in: .whitespacesAndNewlines)
        let tags = newTags.split(separator: ",").map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }.filter { !$0.isEmpty }
        guard !key.isEmpty, !content.isEmpty else { return }
        saving = true
        Task {
            do {
                let payload: [String: Any] = [
                    "project_id": session.projectId,
                    "session_id": scope == "session" ? session.id : "",
                    "scope": scope,
                    "key": key,
                    "content": content,
                    "tags": tags
                ]
                let data = try JSONSerialization.data(withJSONObject: payload)
                let json = String(data: data, encoding: .utf8) ?? "{}"
                try await store.client.upsertMemory(hostId: session.hostId, paramsJSON: json)
                newKey = ""
                newContent = ""
                newTags = ""
                await loadMemories()
            } catch {
                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
            saving = false
        }
    }

    private func deleteMemory(_ rec: MemoryRecord) {
        let deletedKey = rec.key
        Task {
            do {
                try await store.client.deleteMemory(
                    hostId: session.hostId,
                    projectId: rec.projectId.isEmpty ? session.projectId : rec.projectId,
                    scope: rec.scope.isEmpty ? scope : rec.scope,
                    key: deletedKey
                )
                store.showToast(title: .key(SkeinStr.memories_deleted_toast, [deletedKey]), tone: .info)
                await loadMemories()
            } catch {
                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }
}

// MARK: - OutlineSheet

public struct OutlineTargetItem: Identifiable, Sendable {
    public let id: String
    public let scrollKey: String
    public let heading: OutlineHeadingDto

    public init(scrollKey: String, heading: OutlineHeadingDto) {
        self.id = "\(scrollKey):\(heading.line):\(heading.slug)"
        self.scrollKey = scrollKey
        self.heading = heading
    }
}

@MainActor
public struct OutlineSheet: View {
    public let items: [OutlineTargetItem]
    public let onSelect: (String) -> Void

    @Environment(\.dismiss) private var dismiss
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    public init(items: [OutlineTargetItem], onSelect: @escaping (String) -> Void) {
        self.items = items
        self.onSelect = onSelect
    }

    public var body: some View {
        NavigationStack {
            Group {
                if items.isEmpty {
                    VStack(spacing: SkeinWidgetTokens.space2) {
                        Image(systemName: "list.bullet.indent")
                            .font(.system(size: 28))
                            .foregroundStyle(palette.textMuted)
                        Text(skeinTr(locale, SkeinStr.outline_sheet_empty))
                            .font(.skein(size: 14))
                            .foregroundStyle(palette.textMuted)
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    List(items) { item in
                        Button {
                            dismiss()
                            onSelect(item.scrollKey)
                        } label: {
                            HStack(spacing: SkeinWidgetTokens.space2) {
                                Text("H\(item.heading.level)")
                                    .font(.skeinMono(size: 10.5, weight: .semibold))
                                    .foregroundStyle(palette.accent)
                                Text(item.heading.title)
                                    .font(.skein(size: 14, weight: item.heading.level <= 2 ? .semibold : .regular))
                                    .foregroundStyle(palette.text)
                                    .lineLimit(2)
                                Spacer()
                            }
                            .padding(.leading, CGFloat(max(0, item.heading.level - 1)) * 12)
                            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                            .contentShape(Rectangle())
                        }
                        .listRowBackground(palette.surface)
                    }
                    .listStyle(.insetGrouped)
                    .scrollContentBackground(.hidden)
                }
            }
            .background(palette.background)
            .navigationTitle(skeinTr(locale, SkeinStr.outline_sheet_title))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button(skeinTr(locale, SkeinStr.common_close)) { dismiss() }
                        .foregroundStyle(palette.accent)
                }
            }
        }
        .presentationDetents([.medium, .large])
    }
}

// MARK: - PeerPresenceSheet

@MainActor
public struct PeerPresenceSheet: View {
    public let session: Session

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.dismiss) private var dismiss
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale

    @State private var fetchedMessages: [PeerMessage] = []
    @State private var hasLoadedMessages = false
    @State private var refreshing = false
    @State private var loadError: UiMessageSpec?
    @State private var reloadNonce: Int = 0

    public init(session: Session) {
        self.session = session
    }

    private var livePeers: [PeerPresence] {
        let projectId = session.projectId.trimmingCharacters(in: .whitespacesAndNewlines)
        let hostId = session.hostId.trimmingCharacters(in: .whitespacesAndNewlines)
        return store.snapshot.peerPresences.values
            .filter { peer in
                guard peer.sessionId != session.id else { return false }
                if !projectId.isEmpty {
                    return peer.projectId == projectId
                }
                if !hostId.isEmpty, let peerSession = store.snapshot.sessions[peer.sessionId] {
                    return peerSession.hostId == hostId
                }
                return true
            }
            .sorted { a, b in
                let aRunning = a.status == ProtocolConstants.sessionRunning
                let bRunning = b.status == ProtocolConstants.sessionRunning
                if aRunning != bRunning { return aRunning }
                if a.updatedAt != b.updatedAt { return a.updatedAt > b.updatedAt }
                return a.sessionId < b.sessionId
            }
    }

    private var overlaps: [FileOverlap] {
        store.snapshot.overlapsForSession(session.id)
    }

    private var recentMessages: [PeerMessage] {
        if hasLoadedMessages {
            return fetchedMessages
        }
        return store.snapshot.timelines[session.id]?.peerMessages ?? []
    }

    public var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: SkeinWidgetTokens.space4) {
                    if let err = loadError {
                        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                            HStack(alignment: .top, spacing: SkeinWidgetTokens.space2) {
                                Image(systemName: "exclamationmark.triangle.fill")
                                    .font(.system(size: 14))
                                    .foregroundStyle(palette.badgeWarning)
                                Text(err.resolve(localeTag: locale))
                                    .font(.skein(size: 13))
                                    .foregroundStyle(palette.text)
                            }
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
                        .padding(SkeinWidgetTokens.space3)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(palette.surface)
                        .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                        .overlay(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG).strokeBorder(palette.badgeWarning.opacity(0.45), lineWidth: 1))
                    }

                    // Active Sibling Peers
                    VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                        HStack {
                            Text(skeinTr(locale, SkeinStr.peer_presence_section))
                                .font(.skein(size: 13, weight: .semibold))
                                .foregroundStyle(palette.textMuted)
                            Spacer()
                            if refreshing {
                                ProgressView()
                                    .scaleEffect(0.7)
                                    .tint(palette.accent)
                            }
                        }

                        if livePeers.isEmpty {
                            Text(skeinTr(locale, SkeinStr.sidebar_project_empty_threads))
                                .font(.skein(size: 13))
                                .foregroundStyle(palette.textMuted)
                                .padding(SkeinWidgetTokens.space3)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .background(palette.surface)
                                .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                                .overlay(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG).strokeBorder(palette.borderSubtle, lineWidth: 1))
                        } else {
                            ForEach(livePeers) { peer in
                                peerPresenceRow(peer)
                            }
                        }
                    }

                    // File Overlaps
                    if !overlaps.isEmpty {
                        VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                            Text(skeinTr(locale, SkeinStr.sidebar_overlap_badge, overlaps.count))
                                .font(.skein(size: 13, weight: .semibold))
                                .foregroundStyle(palette.badgeWarning)

                            ForEach(overlaps) { overlap in
                                VStack(alignment: .leading, spacing: SkeinWidgetTokens.space1) {
                                    HStack(spacing: SkeinWidgetTokens.spaceTight) {
                                        Image(systemName: "exclamationmark.triangle.fill")
                                            .font(.system(size: 12))
                                            .foregroundStyle(palette.badgeWarning)
                                        Text(skeinTr(locale, SkeinStr.peer_overlap_warning, overlap.filePath))
                                            .font(.skeinMono(size: 12, weight: .semibold))
                                            .foregroundStyle(palette.text)
                                            .lineLimit(2)
                                    }
                                    let peerSummary = !overlap.sessionTitles.isEmpty
                                        ? overlap.sessionTitles.joined(separator: " · ")
                                        : overlap.branches.joined(separator: " · ")
                                    if !peerSummary.isEmpty {
                                        Text(peerSummary)
                                            .font(.skein(size: 11.5))
                                            .foregroundStyle(palette.textMuted)
                                            .lineLimit(2)
                                    }
                                }
                                .padding(SkeinWidgetTokens.space3)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .background(palette.surface)
                                .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                                .overlay(
                                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                                        .strokeBorder(palette.badgeWarning.opacity(0.45), lineWidth: 1)
                                )
                            }
                        }
                    }

                    // Recent Peer Messages
                    VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                        Text(skeinTr(locale, SkeinStr.peer_card_title))
                            .font(.skein(size: 13, weight: .semibold))
                            .foregroundStyle(palette.textMuted)

                        if recentMessages.isEmpty {
                            Text(skeinTr(locale, SkeinStr.timeline_empty))
                                .font(.skein(size: 13))
                                .foregroundStyle(palette.textMuted)
                                .padding(SkeinWidgetTokens.space3)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .background(palette.surface)
                                .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
                                .overlay(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG).strokeBorder(palette.borderSubtle, lineWidth: 1))
                        } else {
                            ForEach(recentMessages) { pm in
                                PeerCardView(
                                    peerMessage: pm,
                                    isOutgoing: pm.fromSessionId == session.id,
                                    hostId: session.hostId,
                                    projectId: session.projectId,
                                    worktreeId: session.worktreeId,
                                    onJumpToThread: { sid in
                                        dismiss()
                                        store.openThread(sid, hostId: session.hostId)
                                    }
                                )
                            }
                        }
                    }
                }
                .padding(SkeinWidgetTokens.space4)
            }
            .background(palette.background)
            .navigationTitle(skeinTr(locale, SkeinStr.settings_peer_section))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button {
                        reloadNonce += 1
                    } label: {
                        HStack(spacing: 4) {
                            Image(systemName: "arrow.clockwise")
                                .font(.system(size: 13, weight: .semibold))
                            Text(skeinTr(locale, refreshing ? SkeinStr.common_refreshing : SkeinStr.common_refresh))
                                .font(.skein(size: 13, weight: .medium))
                        }
                        .foregroundStyle(palette.accent)
                        .frame(minWidth: 44, minHeight: 44)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .disabled(refreshing)
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Button(skeinTr(locale, SkeinStr.common_close)) { dismiss() }
                        .foregroundStyle(palette.accent)
                }
            }
            .task(id: "\(session.id)|\(reloadNonce)") {
                await refreshPeersAndMessages()
            }
        }
        .presentationDetents([.medium, .large])
    }

    private func peerPresenceRow(_ peer: PeerPresence) -> some View {
        let title = peer.title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            ? (store.snapshot.sessions[peer.sessionId]?.title ?? peer.sessionId)
            : peer.title
        let statusColor = colorForPeerStatus(peer.status)
        let statusLabel = labelForPeerStatus(peer.status)

        return Button {
            dismiss()
            store.openThread(peer.sessionId, hostId: session.hostId)
        } label: {
            VStack(alignment: .leading, spacing: SkeinWidgetTokens.space1) {
                HStack(spacing: SkeinWidgetTokens.spaceTight) {
                    if !peer.harness.isEmpty {
                        BrandLogoView(brandId: resolveHarnessBrandId(peer.harness), size: 15)
                    } else {
                        Circle()
                            .fill(statusColor)
                            .frame(width: 8, height: 8)
                    }
                    Text(title.isEmpty ? skeinTr(locale, SkeinStr.peer_sender_fallback) : title)
                        .font(.skein(size: 13.5, weight: .semibold))
                        .foregroundStyle(palette.text)
                        .lineLimit(1)
                    Spacer(minLength: 4)
                    Text(statusLabel)
                        .font(.skein(size: 10.5, weight: .semibold))
                        .foregroundStyle(statusColor)
                        .padding(.horizontal, 7)
                        .padding(.vertical, 2)
                        .background(statusColor.opacity(0.14))
                        .clipShape(Capsule())
                    Image(systemName: "chevron.right")
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(palette.textMuted)
                }

                HStack(spacing: SkeinWidgetTokens.spaceTight) {
                    if !peer.branch.isEmpty {
                        Text(peer.branch)
                            .font(.skeinMono(size: 11))
                            .foregroundStyle(palette.textMuted)
                            .lineLimit(1)
                    }
                    if !peer.activeTool.isEmpty {
                        Text(skeinTr(locale, SkeinStr.sessions_active_tool, peer.activeTool))
                            .font(.skeinMono(size: 11))
                            .foregroundStyle(palette.accent)
                            .lineLimit(1)
                    }
                }

                if !peer.currentIntent.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                    Text(peer.currentIntent)
                        .font(.skein(size: 12))
                        .foregroundStyle(palette.textMuted)
                        .lineLimit(2)
                }
            }
            .padding(SkeinWidgetTokens.space3)
            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
            .background(palette.surface)
            .clipShape(RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG))
            .overlay(
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG)
                    .strokeBorder(palette.borderSubtle, lineWidth: 1)
            )
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(skeinTr(locale, SkeinStr.peer_jump_to_thread))
    }

    private func colorForPeerStatus(_ status: String) -> Color {
        switch status.lowercased() {
        case ProtocolConstants.sessionRunning: return palette.badgeSuccess
        case ProtocolConstants.sessionWaitingApproval: return palette.badgeWarning
        case ProtocolConstants.sessionError: return palette.badgeDeletion
        default: return palette.textMuted
        }
    }

    private func labelForPeerStatus(_ status: String) -> String {
        switch status.lowercased() {
        case ProtocolConstants.sessionRunning: return skeinTr(locale, SkeinStr.status_running)
        case ProtocolConstants.sessionWaitingApproval: return skeinTr(locale, SkeinStr.status_waiting_approval)
        case ProtocolConstants.sessionError: return skeinTr(locale, SkeinStr.status_error)
        case ProtocolConstants.sessionStopped: return skeinTr(locale, SkeinStr.status_stopped)
        default: return skeinTr(locale, SkeinStr.status_idle)
        }
    }

    private func refreshPeersAndMessages() async {
        let requestedSessionId = session.id
        refreshing = true
        loadError = nil
        var firstError: Error?
        do {
            try await store.client.refreshHostPeers(hostId: session.hostId)
            await store.client.refreshSnapshot(forceFull: false)
        } catch {
            firstError = error
        }
        do {
            let messages = try await store.client.listPeerMessages(
                hostId: session.hostId,
                sessionId: requestedSessionId,
                limit: 50
            )
            guard !Task.isCancelled, session.id == requestedSessionId else { return }
            fetchedMessages = messages
            hasLoadedMessages = true
        } catch {
            if firstError == nil {
                firstError = error
            }
        }
        guard !Task.isCancelled, session.id == requestedSessionId else { return }
        if let firstError {
            loadError = SkeinErrorLocalizer.fromError(firstError)
        }
        refreshing = false
    }
}
