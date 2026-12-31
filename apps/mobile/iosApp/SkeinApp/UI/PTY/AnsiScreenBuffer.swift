import Foundation

/// 24-bit RGB color value (components clamped to 0...255).
public struct AnsiRGB: Sendable, Equatable {
    public var r: Int
    public var g: Int
    public var b: Int

    public init(r: Int, g: Int, b: Int) {
        self.r = min(max(r, 0), 255)
        self.g = min(max(g, 0), 255)
        self.b = min(max(b, 0), 255)
    }
}

/// Text styling attributes for a terminal span.
/// Foreground/background palette indices (`0...255`) and truecolor RGB are mutually
/// exclusive per channel: setting `fgRGB`/`bgRGB` clears the matching color index,
/// and setting a palette index clears the matching RGB value.
public struct AnsiStyle: Sendable, Equatable {
    public static let `default` = AnsiStyle()

    public var fgColorIndex: Int?
    public var bold: Bool
    public var bgColorIndex: Int?
    public var fgRGB: AnsiRGB?
    public var bgRGB: AnsiRGB?
    public var italic: Bool
    public var underline: Bool
    public var inverse: Bool
    public var dim: Bool

    public init(
        fgColorIndex: Int? = nil,
        bold: Bool = false,
        bgColorIndex: Int? = nil,
        fgRGB: AnsiRGB? = nil,
        bgRGB: AnsiRGB? = nil,
        italic: Bool = false,
        underline: Bool = false,
        inverse: Bool = false,
        dim: Bool = false
    ) {
        self.fgColorIndex = fgColorIndex
        self.bold = bold
        self.bgColorIndex = bgColorIndex
        self.fgRGB = fgRGB
        self.bgRGB = bgRGB
        self.italic = italic
        self.underline = underline
        self.inverse = inverse
        self.dim = dim
    }
}

/// Contiguous run of characters sharing the same `AnsiStyle`.
public struct AnsiSpan: Sendable, Equatable {
    public let text: String
    public let style: AnsiStyle

    public init(text: String, style: AnsiStyle = .default) {
        self.text = text
        self.style = style
    }
}

/// Single rendered row of ANSI-styled terminal output.
public struct AnsiLine: Sendable, Equatable {
    public let spans: [AnsiSpan]

    public var plainText: String {
        spans.map(\.text).joined()
    }

    public init(spans: [AnsiSpan] = []) {
        self.spans = spans
    }
}

/// Pure-Foundation VT100/ANSI screen grid & scrollback buffer.
/// Consumes incremental UTF-8 `Data` or `String` terminal chunks across chunk boundaries
/// without leaking raw CSI/OSC/DCS/APC escape sequences onto the rendered screen.
public final class AnsiScreenBuffer: @unchecked Sendable {
    public static let defaultMaxScrollback: Int = 2000

    private static let tabWidth: Int = 8
    private static let maxCsiParamLength: Int = 128
    private static let maxCsiParamValue: Int = 100_000

    private enum ParserState {
        case normal
        case esc
        case escCharset
        case csi
        case osc
        case oscEsc
        case stString
        case stStringEsc
    }

    /// Zero-width placeholder occupying the right column of a double-width character.
    /// Skipped when rendering `AnsiLine` so wide characters never gain extra spaces.
    fileprivate static let continuationMarker: Character = "\u{0000}"

    private struct CursorState {
        var row: Int
        var col: Int
        var style: AnsiStyle
        var pendingWrap: Bool
    }

    private struct MainScreenSnapshot {
        var grid: [GridRow]
        var cursorRow: Int
        var cursorCol: Int
        var style: AnsiStyle
        var scrollback: [AnsiLine]
        var scrollbackHead: Int
        var scrollTop: Int
        var scrollBottom: Int
        var savedCursor: CursorState?
    }

    private final class GridRow {
        static let continuationMarker: Character = AnsiScreenBuffer.continuationMarker

        var chars: [Character]
        var styles: [AnsiStyle]

        init(cols: Int) {
            self.chars = Array(repeating: " ", count: cols)
            self.styles = Array(repeating: .default, count: cols)
        }

        func clearRange(_ startInclusive: Int, _ endExclusive: Int) {
            let from = min(max(startInclusive, 0), chars.count)
            let to = min(max(endExclusive, from), chars.count)
            guard from < to else { return }
            for i in from..<to {
                chars[i] = " "
                styles[i] = .default
            }
        }

        func clearAll() {
            clearRange(0, chars.count)
        }

        func resizeCols(_ newCols: Int) {
            guard newCols != chars.count else { return }
            var nextChars = Array(repeating: Character(" "), count: newCols)
            var nextStyles = Array(repeating: AnsiStyle.default, count: newCols)
            let copyCount = min(chars.count, newCols)
            for i in 0..<copyCount {
                nextChars[i] = chars[i]
                nextStyles[i] = styles[i]
            }
            chars = nextChars
            styles = nextStyles
        }

        func isBlank() -> Bool {
            for ch in chars where ch != " " && ch != Self.continuationMarker {
                return false
            }
            return true
        }

        func toAnsiLine() -> AnsiLine {
            var lastNonSpace = -1
            for i in stride(from: chars.count - 1, through: 0, by: -1) {
                if chars[i] != " " && chars[i] != Self.continuationMarker {
                    lastNonSpace = i
                    break
                }
            }
            guard lastNonSpace >= 0 else { return AnsiLine(spans: []) }

            var spans: [AnsiSpan] = []
            var runStyle = AnsiStyle.default
            var runChars: [Character] = []
            var started = false
            runChars.reserveCapacity(lastNonSpace + 1)

            for i in 0...lastNonSpace {
                let ch = chars[i]
                if ch == Self.continuationMarker { continue }
                let st = styles[i]
                if started && st != runStyle {
                    spans.append(AnsiSpan(text: String(runChars), style: runStyle))
                    runChars.removeAll(keepingCapacity: true)
                    runStyle = st
                } else if !started {
                    runStyle = st
                    started = true
                }
                runChars.append(ch)
            }
            if !runChars.isEmpty {
                spans.append(AnsiSpan(text: String(runChars), style: runStyle))
            }
            return AnsiLine(spans: spans)
        }
    }

    private let lock = NSLock()
    private let effectiveMaxScrollback: Int
    private var _cols: Int
    private var _rows: Int
    private var _cursorRow: Int = 0
    private var _cursorCol: Int = 0
    private var _currentStyle: AnsiStyle = .default
    private var grid: [GridRow]
    private var scrollback: [AnsiLine] = []
    private var scrollbackHead: Int = 0
    private var pendingWrap: Bool = false
    private var parserState: ParserState = .normal
    private var csiBuffer: String = ""
    private var utf8Pending: [UInt8] = []
    private var scrollTop: Int = 0
    private var scrollBottom: Int
    private var savedCursor: CursorState?
    private var mainScreenSnapshot: MainScreenSnapshot?
    private var isAlternateScreen: Bool = false
    private var _applicationCursorMode: Bool = false
    private var _cursorVisible: Bool = true

    public var cols: Int {
        lock.lock()
        defer { lock.unlock() }
        return _cols
    }

    public var rows: Int {
        lock.lock()
        defer { lock.unlock() }
        return _rows
    }

    public var cursorRow: Int {
        lock.lock()
        defer { lock.unlock() }
        return _cursorRow
    }

    public var cursorCol: Int {
        lock.lock()
        defer { lock.unlock() }
        return _cursorCol
    }

    public var currentStyle: AnsiStyle {
        lock.lock()
        defer { lock.unlock() }
        return _currentStyle
    }

    public var scrollbackCount: Int {
        lock.lock()
        defer { lock.unlock() }
        return scrollback.count - scrollbackHead
    }

    /// DECCKM state (`CSI ? 1 h` = true, `CSI ? 1 l` = false).
    public var applicationCursorMode: Bool {
        lock.lock()
        defer { lock.unlock() }
        return _applicationCursorMode
    }

    /// DECTCEM cursor visibility (`CSI ? 25 h` = true, `CSI ? 25 l` = false).
    public var cursorVisible: Bool {
        lock.lock()
        defer { lock.unlock() }
        return _cursorVisible
    }

    public init(
        initialCols: Int = 80,
        initialRows: Int = 24,
        maxScrollback: Int = AnsiScreenBuffer.defaultMaxScrollback
    ) {
        let clampedCols = max(1, initialCols)
        let clampedRows = max(1, initialRows)
        self._cols = clampedCols
        self._rows = clampedRows
        self.scrollBottom = clampedRows - 1
        self.effectiveMaxScrollback = max(0, maxScrollback)
        self.grid = (0..<clampedRows).map { _ in GridRow(cols: clampedCols) }
    }

    public func feed(_ data: Data) {
        guard !data.isEmpty else { return }
        lock.lock()
        defer { lock.unlock() }
        let decoded = decodeUtf8Incremental(data)
        processStringLocked(decoded)
    }

    public func feed(_ text: String) {
        guard !text.isEmpty else { return }
        lock.lock()
        defer { lock.unlock() }
        processStringLocked(text)
    }

    private func processStringLocked(_ text: String) {
        for ch in text {
            if ch == "\r\n" {
                // Swift treats CRLF as a single extended grapheme cluster.
                processChar("\r")
                processChar("\n")
            } else {
                processChar(ch)
            }
        }
    }

    public func clear() {
        lock.lock()
        defer { lock.unlock() }
        clearLocked()
    }

    public func resize(cols newCols: Int, rows newRows: Int) {
        lock.lock()
        defer { lock.unlock() }

        let targetCols = max(1, newCols)
        let targetRows = max(1, newRows)
        if targetCols == _cols && targetRows == _rows { return }

        if targetCols != _cols {
            for row in grid {
                row.resizeCols(targetCols)
            }
            _cols = targetCols
        }

        if targetRows > _rows {
            let addCount = targetRows - _rows
            for _ in 0..<addCount {
                grid.append(GridRow(cols: _cols))
            }
        } else if targetRows < _rows {
            while grid.count > targetRows {
                if _cursorRow < grid.count - 1, let last = grid.last, last.isBlank() {
                    grid.removeLast()
                } else {
                    let popped = grid.removeFirst()
                    pushScrollback(popped.toAnsiLine())
                    _cursorRow = max(0, _cursorRow - 1)
                }
            }
        }

        _rows = targetRows
        scrollTop = 0
        scrollBottom = targetRows - 1
        _cursorRow = min(max(_cursorRow, 0), _rows - 1)
        _cursorCol = min(max(_cursorCol, 0), _cols - 1)
        pendingWrap = false
    }

    public func snapshotLines(includeScrollback: Bool = true) -> [AnsiLine] {
        lock.lock()
        defer { lock.unlock() }

        var lastNonBlankGridRow = -1
        for r in stride(from: grid.count - 1, through: 0, by: -1) {
            if !grid[r].isBlank() {
                lastNonBlankGridRow = r
                break
            }
        }

        let sbCount = includeScrollback ? (scrollback.count - scrollbackHead) : 0
        let gridCount = max(0, lastNonBlankGridRow + 1)
        let total = sbCount + gridCount
        guard total > 0 else { return [] }

        var result: [AnsiLine] = []
        result.reserveCapacity(total)
        if includeScrollback && scrollbackHead < scrollback.count {
            result.append(contentsOf: scrollback[scrollbackHead...])
        }
        if lastNonBlankGridRow >= 0 {
            for r in 0...lastNonBlankGridRow {
                result.append(grid[r].toAnsiLine())
            }
        }
        return result
    }

    // MARK: - Internal State Operations (Lock Held)

    private func clearLocked() {
        scrollback.removeAll(keepingCapacity: false)
        scrollbackHead = 0
        for row in grid {
            row.clearAll()
        }
        _cursorRow = 0
        _cursorCol = 0
        pendingWrap = false
        _currentStyle = .default
        parserState = .normal
        csiBuffer.removeAll(keepingCapacity: false)
        utf8Pending.removeAll(keepingCapacity: false)
        scrollTop = 0
        scrollBottom = _rows - 1
        savedCursor = nil
        mainScreenSnapshot = nil
        isAlternateScreen = false
        _applicationCursorMode = false
        _cursorVisible = true
    }

    private func decodeUtf8Incremental(_ data: Data) -> String {
        var bytes: [UInt8]
        if utf8Pending.isEmpty {
            bytes = Array(data)
        } else {
            bytes = utf8Pending
            bytes.reserveCapacity(utf8Pending.count + data.count)
            bytes.append(contentsOf: data)
            utf8Pending.removeAll(keepingCapacity: true)
        }

        var output = ""
        output.reserveCapacity(bytes.count)
        var i = 0
        let count = bytes.count

        while i < count {
            let b0 = bytes[i]
            if b0 < 0x80 {
                output.unicodeScalars.append(UnicodeScalar(b0))
                i += 1
                continue
            }

            let expectedLen: Int
            if (b0 & 0xE0) == 0xC0 {
                expectedLen = 2
            } else if (b0 & 0xF0) == 0xE0 {
                expectedLen = 3
            } else if (b0 & 0xF8) == 0xF0 {
                expectedLen = 4
            } else {
                // Invalid leading/continuation byte.
                output.unicodeScalars.append("\u{FFFD}")
                i += 1
                continue
            }

            if i + expectedLen > count {
                // Incomplete multi-byte sequence at end of chunk: verify available bytes
                // are valid continuation bytes before holding them for the next chunk.
                var validPrefix = true
                for j in (i + 1)..<count {
                    if (bytes[j] & 0xC0) != 0x80 {
                        validPrefix = false
                        break
                    }
                }
                if validPrefix {
                    utf8Pending.append(contentsOf: bytes[i..<count])
                    break
                } else {
                    output.unicodeScalars.append("\u{FFFD}")
                    i += 1
                    continue
                }
            }

            var validContinuations = true
            for j in 1..<expectedLen {
                if (bytes[i + j] & 0xC0) != 0x80 {
                    validContinuations = false
                    break
                }
            }
            guard validContinuations else {
                output.unicodeScalars.append("\u{FFFD}")
                i += 1
                continue
            }

            let slice = bytes[i..<(i + expectedLen)]
            if let str = String(bytes: slice, encoding: .utf8) {
                output.append(str)
            } else {
                output.unicodeScalars.append("\u{FFFD}")
            }
            i += expectedLen
        }

        return output
    }

    private func processChar(_ ch: Character) {
        switch parserState {
        case .normal:
            processNormalChar(ch)
        case .esc:
            processEscChar(ch)
        case .escCharset:
            parserState = .normal
        case .csi:
            processCsiChar(ch)
        case .osc:
            processOscChar(ch)
        case .oscEsc:
            processOscEscChar(ch)
        case .stString:
            if ch == "\u{0007}" {
                parserState = .normal
            } else if ch == "\u{001B}" {
                parserState = .stStringEsc
            }
        case .stStringEsc:
            parserState = (ch == "\\") ? .normal : .stString
        }
    }

    private func processNormalChar(_ ch: Character) {
        switch ch {
        case "\u{001B}":
            parserState = .esc
        case "\r":
            _cursorCol = 0
            pendingWrap = false
        case "\n":
            lineFeed()
        case "\u{0008}":
            if pendingWrap {
                pendingWrap = false
            } else if _cursorCol > 0 {
                _cursorCol -= 1
            }
        case "\t":
            pendingWrap = false
            let nextStop = ((_cursorCol / Self.tabWidth) + 1) * Self.tabWidth
            _cursorCol = min(nextStop, _cols - 1)
        default:
            if let scalar = ch.unicodeScalars.first {
                if scalar.value >= 0x20 && scalar.value != 0x7F {
                    putPrintableChar(ch)
                }
            }
        }
    }

    private func processEscChar(_ ch: Character) {
        switch ch {
        case "[":
            csiBuffer.removeAll(keepingCapacity: true)
            parserState = .csi
        case "]":
            parserState = .osc
        case "(", ")", "*", "+":
            parserState = .escCharset
        case "P", "_", "^", "X":
            parserState = .stString
        case "7":
            saveCursorLocked()
            parserState = .normal
        case "8":
            restoreCursorLocked()
            parserState = .normal
        case "M":
            reverseIndexLocked()
            parserState = .normal
        case "D":
            pendingWrap = false
            lineFeed()
            parserState = .normal
        case "c":
            clearLocked()
        default:
            parserState = .normal
        }
    }

    private func processCsiChar(_ ch: Character) {
        if ch == "\u{001B}" {
            csiBuffer.removeAll(keepingCapacity: true)
            parserState = .esc
            return
        }
        guard let scalar = ch.unicodeScalars.first, ch.unicodeScalars.count == 1 else {
            csiBuffer.removeAll(keepingCapacity: true)
            parserState = .normal
            return
        }
        let code = scalar.value
        if (0x20...0x3F).contains(code) {
            if csiBuffer.count < Self.maxCsiParamLength {
                csiBuffer.append(ch)
            }
        } else if (0x40...0x7E).contains(code) {
            let params = csiBuffer
            csiBuffer.removeAll(keepingCapacity: true)
            parserState = .normal
            handleCsi(params: params, finalChar: ch)
        } else {
            csiBuffer.removeAll(keepingCapacity: true)
            parserState = .normal
        }
    }

    private func processOscChar(_ ch: Character) {
        if ch == "\u{0007}" {
            parserState = .normal
        } else if ch == "\u{001B}" {
            parserState = .oscEsc
        }
    }

    private func processOscEscChar(_ ch: Character) {
        if ch == "\\" {
            parserState = .normal
        } else if ch == "\u{001B}" {
            parserState = .oscEsc
        } else if ch == "[" {
            csiBuffer.removeAll(keepingCapacity: true)
            parserState = .csi
        } else {
            parserState = .osc
        }
    }

    private func charColumnWidth(_ ch: Character) -> Int {
        if ch.unicodeScalars.allSatisfy({ CharacterSet.nonBaseCharacters.contains($0) }) {
            return 0
        }
        guard let scalar = ch.unicodeScalars.first else { return 0 }
        let v = scalar.value
        switch v {
        case 0x1100...0x115F,
             0x2329...0x232A,
             0x2E80...0xA4CF,
             0xAC00...0xD7A3,
             0xF900...0xFAFF,
             0xFE10...0xFE19,
             0xFE30...0xFE4F,
             0xFF00...0xFF60,
             0xFFE0...0xFFE6,
             0x1F300...0x1FAFF,
             0x20000...0x3FFFD:
            return 2
        case 0x231A...0x231B, 0x23E9...0x23EC, 0x23F0, 0x23F3,
             0x25FD...0x25FE, 0x2614...0x2615, 0x2648...0x2653,
             0x267F, 0x2693, 0x26A1, 0x26AA...0x26AB, 0x26BD...0x26BE,
             0x26C4...0x26C5, 0x26CE, 0x26D4, 0x26EA, 0x26F2...0x26F3,
             0x26F5, 0x26FA, 0x26FD, 0x2705, 0x270A...0x270B, 0x2728,
             0x274C, 0x274E, 0x2753...0x2755, 0x2757, 0x2795...0x2797,
             0x27B0, 0x27BF, 0x2B1B...0x2B1C, 0x2B50, 0x2B55:
            return 2
        default:
            return 1
        }
    }

    /// Clears the partner cell if `col` (or its neighbour) belongs to a wide character,
    /// preventing half-overwritten CJK/emoji glyphs from overlapping following text.
    private func clearWidePairAt(_ row: GridRow, _ col: Int) {
        guard col >= 0, col < row.chars.count else { return }
        if row.chars[col] == GridRow.continuationMarker {
            if col > 0 {
                row.chars[col - 1] = " "
                row.styles[col - 1] = .default
            }
        } else if charColumnWidth(row.chars[col]) == 2, col + 1 < row.chars.count,
                  row.chars[col + 1] == GridRow.continuationMarker {
            row.chars[col + 1] = " "
            row.styles[col + 1] = .default
        }
    }

    private func sanitizeWidePairs(in row: GridRow) {
        var i = 0
        while i < row.chars.count {
            let ch = row.chars[i]
            if ch == GridRow.continuationMarker {
                if i == 0 || row.chars[i - 1] == GridRow.continuationMarker || charColumnWidth(row.chars[i - 1]) != 2 {
                    row.chars[i] = " "
                    row.styles[i] = .default
                }
                i += 1
            } else if charColumnWidth(ch) == 2, i + 1 < row.chars.count {
                row.chars[i + 1] = GridRow.continuationMarker
                row.styles[i + 1] = row.styles[i]
                i += 2
            } else {
                i += 1
            }
        }
    }

    private func putPrintableChar(_ ch: Character) {
        _cursorRow = min(max(_cursorRow, 0), _rows - 1)
        _cursorCol = min(max(_cursorCol, 0), _cols - 1)
        let width = charColumnWidth(ch)

        if width == 0 {
            // Zero-width combining mark: attach to the preceding base cell without advancing cursor.
            var targetCol = pendingWrap ? (_cols - 1) : (_cursorCol - 1)
            if targetCol >= 0 {
                let row = grid[_cursorRow]
                if row.chars[targetCol] == GridRow.continuationMarker, targetCol > 0 {
                    targetCol -= 1
                }
                row.chars[targetCol] = Character(String(row.chars[targetCol]) + String(ch))
            }
            return
        }

        if pendingWrap {
            pendingWrap = false
            _cursorCol = 0
            lineFeed()
            _cursorRow = min(max(_cursorRow, 0), _rows - 1)
        }

        if width == 2 && _cols >= 2 {
            // Deferred wrap when only 1 column remains on this row.
            if _cursorCol >= _cols - 1 {
                _cursorCol = 0
                lineFeed()
                _cursorRow = min(max(_cursorRow, 0), _rows - 1)
            }
            let writeRow = grid[_cursorRow]
            let targetCol = min(max(_cursorCol, 0), _cols - 2)
            clearWidePairAt(writeRow, targetCol)
            clearWidePairAt(writeRow, targetCol + 1)
            writeRow.chars[targetCol] = ch
            writeRow.styles[targetCol] = _currentStyle
            writeRow.chars[targetCol + 1] = GridRow.continuationMarker
            writeRow.styles[targetCol + 1] = _currentStyle
            _cursorCol = targetCol + 2
            if _cursorCol >= _cols {
                _cursorCol = _cols - 1
                pendingWrap = true
            }
        } else {
            let row = grid[_cursorRow]
            clearWidePairAt(row, _cursorCol)
            row.chars[_cursorCol] = ch
            row.styles[_cursorCol] = _currentStyle
            if _cursorCol >= _cols - 1 {
                pendingWrap = true
            } else {
                _cursorCol += 1
            }
        }
    }

    private func lineFeed() {
        pendingWrap = false
        if _cursorRow == scrollBottom {
            scrollUpRegion(count: 1)
        } else if _cursorRow + 1 < _rows {
            _cursorRow += 1
        }
    }

    private func pushScrollback(_ line: AnsiLine) {
        guard effectiveMaxScrollback > 0 else { return }
        scrollback.append(line)
        let activeCount = scrollback.count - scrollbackHead
        if activeCount > effectiveMaxScrollback {
            scrollbackHead += activeCount - effectiveMaxScrollback
            if scrollbackHead >= 256 && scrollbackHead * 2 >= scrollback.count {
                scrollback.removeFirst(scrollbackHead)
                scrollbackHead = 0
            }
        }
    }

    /// Scrolls `[scrollTop...scrollBottom]` upward, inserting `count` blank rows at the region bottom.
    private func scrollUpRegion(count: Int) {
        let top = min(max(scrollTop, 0), _rows - 1)
        let bottom = min(max(scrollBottom, top), _rows - 1)
        let lines = min(max(count, 1), bottom - top + 1)
        for _ in 0..<lines {
            let removed = grid.remove(at: top)
            if top == 0 && !isAlternateScreen {
                pushScrollback(removed.toAnsiLine())
            }
            grid.insert(GridRow(cols: _cols), at: bottom)
        }
    }

    /// Scrolls `[scrollTop...scrollBottom]` downward, inserting `count` blank rows at the region top.
    private func scrollDownRegion(count: Int) {
        let top = min(max(scrollTop, 0), _rows - 1)
        let bottom = min(max(scrollBottom, top), _rows - 1)
        let lines = min(max(count, 1), bottom - top + 1)
        for _ in 0..<lines {
            grid.remove(at: bottom)
            grid.insert(GridRow(cols: _cols), at: top)
        }
    }

    private func saveCursorLocked() {
        savedCursor = CursorState(
            row: _cursorRow,
            col: _cursorCol,
            style: _currentStyle,
            pendingWrap: pendingWrap
        )
    }

    private func restoreCursorLocked() {
        guard let state = savedCursor else { return }
        _cursorRow = clamp(state.row, 0, _rows - 1)
        _cursorCol = clamp(state.col, 0, _cols - 1)
        _currentStyle = state.style
        pendingWrap = state.pendingWrap
    }

    private func reverseIndexLocked() {
        pendingWrap = false
        if _cursorRow == scrollTop {
            scrollDownRegion(count: 1)
        } else if _cursorRow > 0 {
            _cursorRow -= 1
        }
    }

    private func enterAlternateScreenLocked() {
        guard !isAlternateScreen else { return }
        mainScreenSnapshot = MainScreenSnapshot(
            grid: grid,
            cursorRow: _cursorRow,
            cursorCol: _cursorCol,
            style: _currentStyle,
            scrollback: scrollback,
            scrollbackHead: scrollbackHead,
            scrollTop: scrollTop,
            scrollBottom: scrollBottom,
            savedCursor: savedCursor
        )
        grid = (0..<_rows).map { _ in GridRow(cols: _cols) }
        scrollTop = 0
        scrollBottom = _rows - 1
        _cursorRow = 0
        _cursorCol = 0
        pendingWrap = false
        _currentStyle = .default
        savedCursor = nil
        isAlternateScreen = true
    }

    private func exitAlternateScreenLocked() {
        guard isAlternateScreen else { return }
        if let snapshot = mainScreenSnapshot {
            var restoredGrid = snapshot.grid
            for row in restoredGrid {
                row.resizeCols(_cols)
                sanitizeWidePairs(in: row)
            }
            while restoredGrid.count < _rows {
                restoredGrid.append(GridRow(cols: _cols))
            }
            while restoredGrid.count > _rows {
                restoredGrid.removeLast()
            }
            grid = restoredGrid
            scrollback = snapshot.scrollback
            scrollbackHead = snapshot.scrollbackHead
            let top = min(max(snapshot.scrollTop, 0), _rows - 1)
            let bottom = min(max(snapshot.scrollBottom, top), _rows - 1)
            scrollTop = top
            scrollBottom = bottom
            _cursorRow = clamp(snapshot.cursorRow, 0, _rows - 1)
            _cursorCol = clamp(snapshot.cursorCol, 0, _cols - 1)
            _currentStyle = snapshot.style
            savedCursor = snapshot.savedCursor
        }
        mainScreenSnapshot = nil
        isAlternateScreen = false
        pendingWrap = false
    }

    private func handlePrivateMode(_ params: [Int], enable: Bool) {
        for mode in params {
            switch mode {
            case 1:
                _applicationCursorMode = enable
            case 25:
                _cursorVisible = enable
            case 47, 1047, 1049:
                if enable {
                    enterAlternateScreenLocked()
                } else {
                    exitAlternateScreenLocked()
                }
            default:
                break
            }
        }
    }

    private func handleCsi(params rawParams: String, finalChar: Character) {
        // Strip DEC private parameter prefix (`?`, `>`, `<`, `=`) before numeric parsing.
        var privateMarker: Character? = nil
        var numericStart = rawParams.startIndex
        if let first = rawParams.first, first == "?" || first == ">" || first == "<" || first == "=" {
            privateMarker = first
            numericStart = rawParams.index(after: rawParams.startIndex)
        }
        let isPrivate = privateMarker != nil
        let numericPart = numericStart < rawParams.endIndex ? String(rawParams[numericStart...]) : ""
        let parsed = parseCsiParams(numericPart)

        if isPrivate {
            if privateMarker == "?", finalChar == "h" || finalChar == "l" {
                handlePrivateMode(parsed, enable: finalChar == "h")
            }
            return
        }

        _cursorRow = clamp(_cursorRow, 0, _rows - 1)
        _cursorCol = clamp(_cursorCol, 0, _cols - 1)

        func posParam(_ idx: Int, defaultVal: Int) -> Int {
            guard idx < parsed.count else { return defaultVal }
            let v = parsed[idx]
            return v <= 0 ? defaultVal : v
        }

        func signedMoveParam(_ idx: Int) -> Int {
            guard idx < parsed.count else { return 1 }
            let v = parsed[idx]
            return v == 0 ? 1 : v
        }

        func rawParam(_ idx: Int, defaultVal: Int) -> Int {
            guard idx < parsed.count else { return defaultVal }
            return parsed[idx]
        }

        switch finalChar {
        case "A":
            _cursorRow = clamp(_cursorRow - signedMoveParam(0), 0, _rows - 1)
            pendingWrap = false
        case "B":
            _cursorRow = clamp(_cursorRow + signedMoveParam(0), 0, _rows - 1)
            pendingWrap = false
        case "C":
            _cursorCol = clamp(_cursorCol + signedMoveParam(0), 0, _cols - 1)
            pendingWrap = false
        case "D":
            _cursorCol = clamp(_cursorCol - signedMoveParam(0), 0, _cols - 1)
            pendingWrap = false
        case "E":
            _cursorRow = clamp(_cursorRow + posParam(0, defaultVal: 1), 0, _rows - 1)
            _cursorCol = 0
            pendingWrap = false
        case "F":
            _cursorRow = clamp(_cursorRow - posParam(0, defaultVal: 1), 0, _rows - 1)
            _cursorCol = 0
            pendingWrap = false
        case "G":
            _cursorCol = clamp(posParam(0, defaultVal: 1) - 1, 0, _cols - 1)
            pendingWrap = false
        case "H", "f":
            _cursorRow = clamp(posParam(0, defaultVal: 1) - 1, 0, _rows - 1)
            _cursorCol = clamp(posParam(1, defaultVal: 1) - 1, 0, _cols - 1)
            pendingWrap = false
        case "S":
            scrollUpRegion(count: posParam(0, defaultVal: 1))
            pendingWrap = false
        case "T":
            scrollDownRegion(count: posParam(0, defaultVal: 1))
            pendingWrap = false
        case "J":
            pendingWrap = false
            switch rawParam(0, defaultVal: 0) {
            case 0:
                grid[_cursorRow].clearRange(_cursorCol, _cols)
                sanitizeWidePairs(in: grid[_cursorRow])
                if _cursorRow + 1 < _rows {
                    for r in (_cursorRow + 1)..<_rows {
                        grid[r].clearAll()
                    }
                }
            case 1:
                if _cursorRow > 0 {
                    for r in 0..<_cursorRow {
                        grid[r].clearAll()
                    }
                }
                grid[_cursorRow].clearRange(0, min(_cursorCol + 1, _cols))
                sanitizeWidePairs(in: grid[_cursorRow])
            case 2:
                for row in grid { row.clearAll() }
            case 3:
                // ED3 clears scrollback only; visible screen grid is left intact.
                scrollback.removeAll(keepingCapacity: false)
                scrollbackHead = 0
            default:
                break
            }
        case "K":
            pendingWrap = false
            let row = grid[_cursorRow]
            switch rawParam(0, defaultVal: 0) {
            case 0:
                row.clearRange(_cursorCol, _cols)
            case 1:
                row.clearRange(0, min(_cursorCol + 1, _cols))
            case 2:
                row.clearAll()
            default:
                break
            }
            sanitizeWidePairs(in: row)
        case "L":
            // IL: insert blank lines at cursor row within scroll region; cursor stays put.
            if _cursorRow >= scrollTop && _cursorRow <= scrollBottom {
                let count = min(posParam(0, defaultVal: 1), scrollBottom - _cursorRow + 1)
                for _ in 0..<count {
                    grid.insert(GridRow(cols: _cols), at: _cursorRow)
                    grid.remove(at: scrollBottom + 1)
                }
                pendingWrap = false
            }
        case "M":
            // DL: delete lines at cursor row within scroll region and pad bottom with blanks.
            if _cursorRow >= scrollTop && _cursorRow <= scrollBottom {
                let count = min(posParam(0, defaultVal: 1), scrollBottom - _cursorRow + 1)
                for _ in 0..<count {
                    grid.remove(at: _cursorRow)
                    grid.insert(GridRow(cols: _cols), at: scrollBottom)
                }
                pendingWrap = false
            }
        case "@":
            // ICH: insert n blank cells at cursor column, shifting right and truncating line end.
            let count = min(posParam(0, defaultVal: 1), _cols - _cursorCol)
            if count > 0 {
                let row = grid[_cursorRow]
                var newChars = Array(row.chars[0..<_cursorCol])
                newChars.append(contentsOf: repeatElement(Character(" "), count: count))
                newChars.append(contentsOf: row.chars[_cursorCol..<(_cols - count)])
                var newStyles = Array(row.styles[0..<_cursorCol])
                newStyles.append(contentsOf: repeatElement(AnsiStyle.default, count: count))
                newStyles.append(contentsOf: row.styles[_cursorCol..<(_cols - count)])
                row.chars = newChars
                row.styles = newStyles
                sanitizeWidePairs(in: row)
                pendingWrap = false
            }
        case "P":
            // DCH: delete n cells from cursor column, shifting left and padding line end.
            let count = min(posParam(0, defaultVal: 1), _cols - _cursorCol)
            if count > 0 {
                let row = grid[_cursorRow]
                var newChars = Array(row.chars[0..<_cursorCol])
                newChars.append(contentsOf: row.chars[(_cursorCol + count)..<_cols])
                newChars.append(contentsOf: repeatElement(Character(" "), count: count))
                var newStyles = Array(row.styles[0..<_cursorCol])
                newStyles.append(contentsOf: row.styles[(_cursorCol + count)..<_cols])
                newStyles.append(contentsOf: repeatElement(AnsiStyle.default, count: count))
                row.chars = newChars
                row.styles = newStyles
                sanitizeWidePairs(in: row)
                pendingWrap = false
            }
        case "r":
            // DECSTBM: 1-based top/bottom, 0 or omitted -> top 1 / bottom rows.
            // Invalid ranges leave existing margins unchanged; reset restores full screen and homes cursor.
            let top = posParam(0, defaultVal: 1)
            let bottom = posParam(1, defaultVal: _rows)
            if top >= 1 && bottom <= _rows && top < bottom {
                scrollTop = top - 1
                scrollBottom = bottom - 1
            } else if parsed.isEmpty || (top == 1 && bottom == _rows) || _rows == 1 {
                scrollTop = 0
                scrollBottom = _rows - 1
            } else {
                break
            }
            _cursorRow = 0
            _cursorCol = 0
            pendingWrap = false
        case "s":
            saveCursorLocked()
        case "u":
            restoreCursorLocked()
        case "m":
            applySgr(parsed.isEmpty ? [0] : parsed)
        default:
            break
        }
    }

    private func applySgr(_ codes: [Int]) {
        var i = 0
        while i < codes.count {
            let code = codes[i]
            switch code {
            case 0:
                _currentStyle = .default
            case 1:
                _currentStyle.bold = true
            case 2:
                _currentStyle.dim = true
            case 3:
                _currentStyle.italic = true
            case 4:
                _currentStyle.underline = true
            case 7:
                _currentStyle.inverse = true
            case 22:
                _currentStyle.bold = false
                _currentStyle.dim = false
            case 23:
                _currentStyle.italic = false
            case 24:
                _currentStyle.underline = false
            case 27:
                _currentStyle.inverse = false
            case 30...37:
                _currentStyle.fgColorIndex = code - 30
                _currentStyle.fgRGB = nil
            case 39:
                _currentStyle.fgColorIndex = nil
                _currentStyle.fgRGB = nil
            case 40...47:
                _currentStyle.bgColorIndex = code - 40
                _currentStyle.bgRGB = nil
            case 49:
                _currentStyle.bgColorIndex = nil
                _currentStyle.bgRGB = nil
            case 90...97:
                _currentStyle.fgColorIndex = code - 90 + 8
                _currentStyle.fgRGB = nil
            case 100...107:
                _currentStyle.bgColorIndex = code - 100 + 8
                _currentStyle.bgRGB = nil
            case 38:
                let mode = (i + 1 < codes.count) ? codes[i + 1] : -1
                if mode == 5 {
                    if i + 2 < codes.count {
                        let colorIdx = codes[i + 2]
                        if (0...255).contains(colorIdx) {
                            _currentStyle.fgColorIndex = colorIdx
                            _currentStyle.fgRGB = nil
                        }
                    }
                    i += 2
                } else if mode == 2 {
                    if i + 4 < codes.count {
                        let r = codes[i + 2], g = codes[i + 3], b = codes[i + 4]
                        _currentStyle.fgRGB = AnsiRGB(r: r, g: g, b: b)
                        _currentStyle.fgColorIndex = nil
                    }
                    i += 4
                }
            case 48:
                let mode = (i + 1 < codes.count) ? codes[i + 1] : -1
                if mode == 5 {
                    if i + 2 < codes.count {
                        let colorIdx = codes[i + 2]
                        if (0...255).contains(colorIdx) {
                            _currentStyle.bgColorIndex = colorIdx
                            _currentStyle.bgRGB = nil
                        }
                    }
                    i += 2
                } else if mode == 2 {
                    if i + 4 < codes.count {
                        let r = codes[i + 2], g = codes[i + 3], b = codes[i + 4]
                        _currentStyle.bgRGB = AnsiRGB(r: r, g: g, b: b)
                        _currentStyle.bgColorIndex = nil
                    }
                    i += 4
                }
            default:
                break
            }
            i += 1
        }
    }

    private func parseCsiParams(_ raw: String) -> [Int] {
        guard !raw.isEmpty else { return [] }
        let parts = raw.split(separator: ";", omittingEmptySubsequences: false)
        var out: [Int] = []
        out.reserveCapacity(parts.count)
        for part in parts {
            // Handle VT `:` subparameters safely by reading the primary parameter value.
            let primary = part.split(separator: ":", omittingEmptySubsequences: false).first ?? Substring()
            out.append(parseCsiParamValue(primary))
        }
        return out
    }

    private func parseCsiParamValue(_ text: Substring) -> Int {
        guard !text.isEmpty else { return 0 }
        var index = text.startIndex
        var negative = false
        if text[index] == "-" {
            negative = true
            index = text.index(after: index)
        } else if text[index] == "+" {
            index = text.index(after: index)
        }
        guard index < text.endIndex else { return 0 }

        var value = 0
        var sawDigit = false
        while index < text.endIndex {
            let ch = text[index]
            guard ch >= "0" && ch <= "9", let digit = ch.wholeNumberValue else { break }
            sawDigit = true
            value = min(value * 10 + digit, Self.maxCsiParamValue)
            index = text.index(after: index)
        }
        guard sawDigit else { return 0 }
        return negative ? -value : value
    }

    private func clamp(_ value: Int, _ lower: Int, _ upper: Int) -> Int {
        min(max(value, lower), upper)
    }
}
