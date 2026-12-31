import Foundation
import SwiftUI
#if canImport(UIKit)
import UIKit
#endif

/// Full-featured native VT100/ANSI remote PTY terminal sheet (zero WebView).
@MainActor
public struct RemotePtySheet: View {
    public let hostId: String
    public let worktreeId: String
    public let title: String

    @EnvironmentObject private var store: SkeinAppStore
    @Environment(\.skeinPalette) private var palette
    @Environment(\.skeinLocale) private var locale
    @Environment(\.dismiss) private var dismiss

    @State private var ptyId: String?
    @State private var isConnecting: Bool = false
    @State private var isClosed: Bool = false
    @State private var closeError: String = ""
    @State private var ctrlArmed: Bool = false
    @State private var commandInput: String = ""
    @State private var lastCommandInputLen: Int = 0
    @State private var buffer = AnsiScreenBuffer(initialCols: 80, initialRows: 24)
    @State private var renderedLines: [AnsiLine] = []
    @State private var currentCols: Int = 80
    @State private var currentRows: Int = 24
    @State private var didAppear: Bool = false
    @State private var isDismissed: Bool = false
    @State private var renderRefreshTask: Task<Void, Never>?

    public init(hostId: String, worktreeId: String, title: String = "") {
        self.hostId = hostId
        self.worktreeId = worktreeId
        self.title = title
    }

    public var body: some View {
        VStack(spacing: 0) {
            headerBar

            if isClosed && !closeError.isEmpty {
                HStack(spacing: SkeinWidgetTokens.space2) {
                    Image(systemName: "exclamationmark.triangle.fill")
                        .font(.skein(size: 13, weight: .semibold))
                        .foregroundStyle(palette.badgeDeletion)
                    Text(closeError)
                        .font(.skeinMono(size: 11, weight: .regular))
                        .foregroundStyle(palette.badgeDeletion)
                        .lineLimit(2)
                    Spacer()
                }
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .padding(.vertical, SkeinWidgetTokens.space2)
                .background(
                    RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusLG, style: .continuous)
                        .fill(palette.badgeDeletion.opacity(0.14))
                )
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .padding(.bottom, SkeinWidgetTokens.space1)
            }

            terminalViewport
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .padding(.vertical, SkeinWidgetTokens.space1)

            bottomControls
        }
        .background(palette.surface.ignoresSafeArea())
        .presentationDetents([.large])
        .onAppear {
            isDismissed = false
            guard !didAppear else { return }
            didAppear = true
            Task { await openSession() }
        }
        .onDisappear {
            isDismissed = true
            renderRefreshTask?.cancel()
            renderRefreshTask = nil
            closeSessionIfNeeded()
        }
        .onReceive(NotificationCenter.default.publisher(for: .skeinPTYOutputChunk)) { note in
            guard let chunkPtyId = note.userInfo?["ptyId"] as? String,
                  !chunkPtyId.isEmpty,
                  let currentPtyId = ptyId,
                  chunkPtyId == currentPtyId,
                  let chunkData = note.userInfo?["data"] as? Data else { return }
            buffer.feed(chunkData)
            scheduleRenderRefresh()
        }
        .onReceive(NotificationCenter.default.publisher(for: .skeinPTYSessionClosed)) { note in
            guard let closedPtyId = note.userInfo?["ptyId"] as? String,
                  !closedPtyId.isEmpty,
                  closedPtyId == ptyId else { return }
            isClosed = true
            isConnecting = false
            if let message = note.userInfo?["error"] as? String, !message.isEmpty {
                closeError = message
            }
            renderRefreshTask?.cancel()
            renderRefreshTask = nil
            renderedLines = buffer.snapshotLines()
        }
        .onChange(of: store.activePtyId) { nextActiveId in
            if ptyId != nil, nextActiveId == nil, !isConnecting {
                isClosed = true
                renderedLines = buffer.snapshotLines()
            }
        }
    }

    // MARK: - Header

    private var headerBar: some View {
        HStack(spacing: SkeinWidgetTokens.spaceSnug) {
            ZStack {
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusXL, style: .continuous)
                    .fill(palette.accent.opacity(0.15))
                Image(systemName: "terminal")
                    .font(.skein(size: 18, weight: .semibold))
                    .foregroundStyle(palette.accent)
            }
            .frame(width: 40, height: 40)

            VStack(alignment: .leading, spacing: SkeinWidgetTokens.spaceHair) {
                HStack(spacing: SkeinWidgetTokens.space2) {
                    Text(title.isEmpty ? skeinTr(locale, SkeinStr.pty_title) : title)
                        .font(.skein(size: 15, weight: .semibold))
                        .foregroundStyle(palette.text)
                        .lineLimit(1)

                    statusBadge
                }

                let subtitle = worktreeId.isEmpty ? hostId : worktreeId
                if !subtitle.isEmpty {
                    Text(subtitle)
                        .font(.skeinMono(size: 11, weight: .regular))
                        .foregroundStyle(palette.textMuted)
                        .lineLimit(1)
                }
            }

            Spacer(minLength: SkeinWidgetTokens.space1)

            Button {
                clearScreen()
            } label: {
                Image(systemName: "trash")
                    .font(.skein(size: 15, weight: .medium))
                    .foregroundStyle(palette.text)
                    .frame(width: 44, height: 44)
                    .background(Circle().fill(palette.surfaceHover))
                    .contentShape(Rectangle())
            }
            .accessibilityLabel(skeinTr(locale, SkeinStr.pty_action_clear))

            Button {
                closeSessionIfNeeded()
                dismiss()
            } label: {
                Image(systemName: "xmark")
                    .font(.skein(size: 15, weight: .semibold))
                    .foregroundStyle(palette.text)
                    .frame(width: 44, height: 44)
                    .background(Circle().fill(palette.surfaceHover))
                    .contentShape(Rectangle())
            }
            .accessibilityLabel(skeinTr(locale, SkeinStr.pty_action_close))
        }
        .padding(.horizontal, SkeinWidgetTokens.space3)
        .padding(.top, SkeinWidgetTokens.space3)
        .padding(.bottom, SkeinWidgetTokens.space2)
    }

    private var statusBadge: some View {
        let badgeColor: Color
        let labelKey: String
        if isConnecting {
            badgeColor = palette.badgeWarning
            labelKey = SkeinStr.pty_connecting
        } else if isClosed || ptyId == nil {
            badgeColor = palette.badgeDeletion
            labelKey = SkeinStr.pty_disconnected
        } else {
            badgeColor = palette.badgeSuccess
            labelKey = SkeinStr.pty_connected
        }
        return Text(skeinTr(locale, labelKey))
            .font(.skeinMono(size: 10, weight: .semibold))
            .foregroundStyle(badgeColor)
            .padding(.horizontal, SkeinWidgetTokens.spaceTight)
            .padding(.vertical, SkeinWidgetTokens.spaceHair)
            .background(
                Capsule().fill(badgeColor.opacity(0.14))
            )
    }

    // MARK: - Terminal Viewport

    private var terminalViewport: some View {
        GeometryReader { geo in
            ZStack(alignment: .topLeading) {
                RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusComposer, style: .continuous)
                    .fill(palette.surfaceInset)
                    .overlay(
                        RoundedRectangle(cornerRadius: SkeinWidgetTokens.radiusComposer, style: .continuous)
                            .strokeBorder(palette.borderSubtle, lineWidth: SkeinWidgetTokens.borderResting)
                    )

                if renderedLines.isEmpty {
                    VStack(alignment: .leading, spacing: SkeinWidgetTokens.space2) {
                        Text(skeinTr(locale, isClosed ? SkeinStr.pty_disconnected : SkeinStr.pty_connecting))
                            .font(.skeinMono(size: 12, weight: .regular))
                            .foregroundStyle(palette.textMuted)
                        if isClosed {
                            Button {
                                Task { await reconnect() }
                            } label: {
                                Label(skeinTr(locale, SkeinStr.pty_action_reconnect), systemImage: "arrow.clockwise")
                                    .font(.skein(size: 13, weight: .semibold))
                                    .foregroundStyle(palette.accentText)
                                    .padding(.horizontal, SkeinWidgetTokens.space3)
                                    .frame(minWidth: 44, minHeight: 44)
                                    .background(Capsule().fill(palette.accent))
                                    .contentShape(Rectangle())
                            }
                        }
                    }
                    .padding(SkeinWidgetTokens.space4)
                } else {
                    ScrollViewReader { proxy in
                        ScrollView([.vertical, .horizontal], showsIndicators: true) {
                            LazyVStack(alignment: .leading, spacing: 2) {
                                ForEach(Array(renderedLines.enumerated()), id: \.offset) { idx, line in
                                    ansiLineView(line)
                                        .id(idx)
                                }
                            }
                            .padding(SkeinWidgetTokens.space3)
                            .textSelection(.enabled)
                        }
                        .onChange(of: renderedLines.count) { count in
                            guard count > 0 else { return }
                            withAnimation(nil) {
                                proxy.scrollTo(count - 1, anchor: .bottom)
                            }
                        }
                    }
                }
            }
            .onChange(of: geo.size) { size in
                updateTerminalDimensions(for: size)
            }
            .onAppear {
                updateTerminalDimensions(for: geo.size)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    private func ansiLineView(_ line: AnsiLine) -> Text {
        guard !line.spans.isEmpty else {
            return Text(" ")
                .font(.skeinMono(size: 12, weight: .regular))
                .foregroundColor(palette.text)
        }
        var full = AttributedString()
        for span in line.spans {
            let colors = palette.ansiSpanColors(span.style)
            var piece = AttributedString(span.text)
            let baseFont = Font.skeinMono(size: 12, weight: span.style.bold ? .bold : .regular)
            piece.font = span.style.italic ? baseFont.italic() : baseFont
            piece.foregroundColor = colors.foreground
            if let bg = colors.background {
                piece.backgroundColor = bg
            }
            if span.style.underline {
                piece.underlineStyle = .single
            }
            full.append(piece)
        }
        return Text(full)
    }

    // MARK: - Bottom Toolbar & Input

    private var bottomControls: some View {
        VStack(spacing: SkeinWidgetTokens.space2) {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: SkeinWidgetTokens.spaceTight) {
                    keyChip(label: skeinTr(locale, SkeinStr.pty_key_esc)) {
                        sendBytes(Data([0x1B]))
                    }
                    keyChip(label: skeinTr(locale, SkeinStr.pty_key_tab)) {
                        sendBytes(Data([0x09]))
                    }
                    keyChip(label: "Ctrl", selected: ctrlArmed) {
                        ctrlArmed.toggle()
                    }
                    keyChip(label: skeinTr(locale, SkeinStr.pty_key_ctrl_c), danger: true) {
                        ctrlArmed = false
                        sendBytes(Data([0x03]))
                    }
                    keyChip(label: skeinTr(locale, SkeinStr.pty_key_ctrl_d)) {
                        ctrlArmed = false
                        sendBytes(Data([0x04]))
                    }
                    keyChip(label: skeinTr(locale, SkeinStr.pty_key_up)) {
                        sendText(cursorKeySequence("A"))
                    }
                    keyChip(label: skeinTr(locale, SkeinStr.pty_key_down)) {
                        sendText(cursorKeySequence("B"))
                    }
                    keyChip(label: "←") {
                        sendText(cursorKeySequence("D"))
                    }
                    keyChip(label: "→") {
                        sendText(cursorKeySequence("C"))
                    }
                    pasteChip
                    keyChip(label: skeinTr(locale, SkeinStr.pty_action_clear), enabledAlways: true) {
                        clearScreen()
                    }
                    keyChip(label: skeinTr(locale, SkeinStr.pty_action_reconnect), enabledAlways: true) {
                        Task { await reconnect() }
                    }
                }
                .padding(.horizontal, SkeinWidgetTokens.space3)
            }

            HStack(spacing: SkeinWidgetTokens.space2) {
                TextField(
                    "",
                    text: $commandInput,
                    prompt: Text(skeinTr(locale, SkeinStr.pty_input_placeholder))
                        .foregroundColor(palette.textMuted)
                )
                .font(.skeinMono(size: 13, weight: .regular))
                .foregroundStyle(palette.text)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled(true)
                .submitLabel(.send)
                .onSubmit {
                    submitInput()
                }
                .onChange(of: commandInput) { newValue in
                    defer { lastCommandInputLen = commandInput.count }
                    if ctrlArmed && newValue.count > lastCommandInputLen, let last = newValue.last,
                       let ctrlByte = controlByte(for: last) {
                        sendBytes(Data([ctrlByte]))
                        ctrlArmed = false
                        commandInput = ""
                    }
                }
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .frame(minHeight: 44)
                .background(
                    Capsule()
                        .fill(palette.surfaceInset)
                        .overlay(
                            Capsule().strokeBorder(
                                ctrlArmed ? palette.accent : palette.borderControl,
                                lineWidth: ctrlArmed ? palette.activeBorderWidth : SkeinWidgetTokens.borderResting
                            )
                        )
                )
                .disabled(isClosed || ptyId == nil)

                Button {
                    submitInput()
                } label: {
                    Image(systemName: "arrow.up")
                        .font(.skein(size: 16, weight: .bold))
                        .foregroundStyle(palette.accentText)
                        .frame(width: 44, height: 44)
                        .background(Circle().fill(palette.accent))
                        .contentShape(Rectangle())
                        .opacity((isClosed || ptyId == nil) ? 0.45 : 1.0)
                }
                .disabled(isClosed || ptyId == nil)
                .accessibilityLabel(skeinTr(locale, SkeinStr.common_send))
            }
            .padding(.horizontal, SkeinWidgetTokens.space3)
            .padding(.bottom, SkeinWidgetTokens.space3)
        }
        .padding(.top, SkeinWidgetTokens.space2)
        .background(palette.surface)
    }

    private func keyChip(
        label: String,
        selected: Bool = false,
        danger: Bool = false,
        enabledAlways: Bool = false,
        action: @escaping () -> Void
    ) -> some View {
        let isEnabled = enabledAlways || (!isClosed && ptyId != nil)
        let bg: Color
        let fg: Color
        if selected {
            bg = palette.accent
            fg = palette.accentText
        } else if danger {
            bg = palette.badgeDeletion.opacity(0.16)
            fg = palette.badgeDeletion
        } else {
            bg = palette.surfaceHover
            fg = palette.text
        }
        return Button(action: action) {
            Text(label)
                .font(.skeinMono(size: 12, weight: .semibold))
                .foregroundStyle(isEnabled ? fg : palette.textMuted)
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .frame(minWidth: 44, minHeight: 44)
                .background(
                    Capsule()
                        .fill(bg)
                        .overlay(
                            Capsule().strokeBorder(palette.borderControl, lineWidth: SkeinWidgetTokens.borderResting)
                        )
                )
                .contentShape(Rectangle())
        }
        .disabled(!isEnabled)
        .opacity(isEnabled ? 1.0 : 0.45)
    }

    private var pasteChip: some View {
        let isEnabled = !isClosed && ptyId != nil
        return Button {
            #if canImport(UIKit)
            if let pasted = UIPasteboard.general.string, !pasted.isEmpty {
                sendText(pasted)
            }
            #endif
        } label: {
            Label(skeinTr(locale, SkeinStr.pairing_paste_clipboard), systemImage: "doc.on.clipboard")
                .font(.skeinMono(size: 12, weight: .semibold))
                .foregroundStyle(isEnabled ? palette.accent : palette.textMuted)
                .padding(.horizontal, SkeinWidgetTokens.space3)
                .frame(minWidth: 44, minHeight: 44)
                .background(
                    Capsule()
                        .fill(palette.accent.opacity(0.14))
                        .overlay(
                            Capsule().strokeBorder(palette.accent.opacity(0.35), lineWidth: SkeinWidgetTokens.borderResting)
                        )
                )
                .contentShape(Rectangle())
        }
        .disabled(!isEnabled)
        .opacity(isEnabled ? 1.0 : 0.45)
    }

    // MARK: - PTY Lifecycle & I/O

    private func openSession() async {
        guard !isConnecting, !isDismissed else { return }
        isConnecting = true
        buffer.clear()
        renderedLines = []
        isClosed = false
        closeError = ""
        defer { isConnecting = false }

        guard !hostId.isEmpty else {
            isClosed = true
            closeError = skeinTr(locale, SkeinStr.pty_disconnected)
            return
        }

        let cols = min(max(currentCols, 20), 240)
        let rows = min(max(currentRows, 5), 120)
        currentCols = cols
        currentRows = rows
        buffer.resize(cols: cols, rows: rows)

        do {
            let openedId = try await store.client.openPTY(
                hostId: hostId,
                worktreeId: worktreeId,
                cols: cols,
                rows: rows
            )
            if isDismissed || Task.isCancelled {
                try? await store.client.closePTY(ptyId: openedId)
                return
            }
            let cleanedId = openedId.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !cleanedId.isEmpty else {
                isClosed = true
                return
            }
            ptyId = cleanedId
            store.activePtyId = cleanedId
            renderedLines = buffer.snapshotLines()
        } catch {
            guard !isDismissed, !Task.isCancelled else { return }
            isClosed = true
            closeError = SkeinErrorLocalizer.fromError(error).resolve(localeTag: locale)
        }
    }

    private func reconnect() async {
        closeSessionIfNeeded()
        buffer.clear()
        renderedLines = []
        await openSession()
    }

    private func closeSessionIfNeeded() {
        guard let id = ptyId else { return }
        ptyId = nil
        if store.activePtyId == id {
            store.activePtyId = nil
        }
        Task {
            do {
                try await store.client.closePTY(ptyId: id)
            } catch {
                NSLog("RemotePtySheet closePTY failed: \(error.localizedDescription)")
            }
        }
    }

    private func clearScreen() {
        buffer.clear()
        renderedLines = []
    }

    private func submitInput() {
        guard !isClosed, ptyId != nil else { return }
        if ctrlArmed && commandInput.count == 1, let ch = commandInput.first, let byte = controlByte(for: ch) {
            sendBytes(Data([byte]))
            ctrlArmed = false
            commandInput = ""
            return
        }
        if commandInput.isEmpty {
            sendBytes(Data([0x0D]))
        } else {
            sendText(commandInput + "\r")
            commandInput = ""
        }
    }

    private func sendText(_ text: String) {
        sendBytes(Data(text.utf8))
    }

    private func cursorKeySequence(_ finalByte: Character) -> String {
        let ss3 = buffer.applicationCursorMode
        switch finalByte {
        case "A": return ss3 ? "\u{1b}OA" : "\u{1b}[A"
        case "B": return ss3 ? "\u{1b}OB" : "\u{1b}[B"
        case "C": return ss3 ? "\u{1b}OC" : "\u{1b}[C"
        case "D": return ss3 ? "\u{1b}OD" : "\u{1b}[D"
        default: return ss3 ? "\u{1b}O\(finalByte)" : "\u{1b}[\(finalByte)"
        }
    }

    private func sendBytes(_ data: Data) {
        guard let id = ptyId, !isClosed, !data.isEmpty else { return }
        Task {
            do {
                try await store.client.writePTY(ptyId: id, data: data)
            } catch {
                store.showToast(title: SkeinErrorLocalizer.fromError(error), tone: .danger)
            }
        }
    }

    private func updateTerminalDimensions(for size: CGSize) {
        guard size.width > 1, size.height > 1 else { return }
        let usableW = max(size.width - SkeinWidgetTokens.space3 * 2, 0)
        let usableH = max(size.height - SkeinWidgetTokens.space3 * 2, 0)
        // Approximate monospaced glyph dimensions at 12pt, clamped to safe minimums.
        let estCols = min(max(Int(usableW / 7.3), 20), 240)
        let estRows = min(max(Int(usableH / 16.5), 5), 120)
        guard estCols != currentCols || estRows != currentRows else { return }
        currentCols = estCols
        currentRows = estRows
        buffer.resize(cols: estCols, rows: estRows)
        renderedLines = buffer.snapshotLines()
        if let id = ptyId, !isClosed {
            Task {
                do {
                    try await store.client.resizePTY(ptyId: id, cols: estCols, rows: estRows)
                } catch {
                    NSLog("RemotePtySheet resizePTY failed: \(error.localizedDescription)")
                }
            }
        }
    }

    private func scheduleRenderRefresh() {
        guard renderRefreshTask == nil else { return }
        renderRefreshTask = Task { @MainActor in
            do {
                try await Task.sleep(nanoseconds: 33_000_000)
            } catch {
                renderRefreshTask = nil
                return
            }
            guard !Task.isCancelled else {
                renderRefreshTask = nil
                return
            }
            renderedLines = buffer.snapshotLines()
            renderRefreshTask = nil
        }
    }

    private func controlByte(for ch: Character) -> UInt8? {
        guard let ascii = ch.asciiValue else { return nil }
        switch ch {
        case "a"..."z": return ascii - Character("a").asciiValue! + 1
        case "A"..."Z": return ascii - Character("A").asciiValue! + 1
        case "@": return 0x00
        case "[": return 0x1B
        case "\\": return 0x1C
        case "]": return 0x1D
        case "^": return 0x1E
        case "_": return 0x1F
        default: return nil
        }
    }
}
