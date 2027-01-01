package io.github.xinghe98.skein.ui.screens.pty

/**
 * Pure-Kotlin VT100/ANSI screen grid & scrollback buffer with zero Android/UI dependencies.
 * Consumes incremental UTF-8 / ByteArray terminal chunks across chunk boundaries without
 * leaking raw CSI/OSC escape sequences onto the rendered screen.
 */
data class AnsiStyle(
    val fgColorIndex: Int? = null,
    val bold: Boolean = false,
) {
    companion object {
        val DEFAULT = AnsiStyle()
    }
}

data class AnsiSpan(
    val text: String,
    val style: AnsiStyle = AnsiStyle.DEFAULT,
)

data class AnsiLine(
    val spans: List<AnsiSpan> = emptyList(),
) {
    val plainText: String
        get() = buildString {
            spans.forEach { append(it.text) }
        }
}

/**
 * Stable identity for one screen or scrollback row. [lineId] survives a row moving from the
 * grid into scrollback so a LazyColumn can key rows without rebinding on index shifts.
 * [AnsiLine] equality stays span-only so existing snapshot assertions are unchanged.
 */
data class AnsiLineEntry(
    val lineId: Long,
    val line: AnsiLine,
)

class AnsiScreenBuffer(
    initialCols: Int = 80,
    initialRows: Int = 24,
    private val maxScrollback: Int = DEFAULT_MAX_SCROLLBACK,
) {
    private enum class ParserState {
        NORMAL,
        ESC,
        ESC_CHARSET,
        CSI,
        OSC,
        OSC_ESC,
        ST_STRING,
        ST_STRING_ESC,
    }

    private class GridRow(cols: Int, val lineId: Long) {
        var codePoints: IntArray = IntArray(cols) { CODE_SPACE }
        var styles: Array<AnsiStyle> = Array(cols) { AnsiStyle.DEFAULT }

        fun clearRange(startInclusive: Int, endExclusive: Int) {
            val from = startInclusive.coerceIn(0, codePoints.size)
            val to = endExclusive.coerceIn(from, codePoints.size)
            for (i in from until to) {
                codePoints[i] = CODE_SPACE
                styles[i] = AnsiStyle.DEFAULT
            }
        }

        fun clearAll() {
            clearRange(0, codePoints.size)
        }

        fun resizeCols(newCols: Int) {
            if (newCols == codePoints.size) return
            val nextChars = IntArray(newCols) { CODE_SPACE }
            val nextStyles = Array(newCols) { AnsiStyle.DEFAULT }
            val copyCount = minOf(codePoints.size, newCols)
            for (i in 0 until copyCount) {
                nextChars[i] = codePoints[i]
                nextStyles[i] = styles[i]
            }
            codePoints = nextChars
            styles = nextStyles
        }

        fun isBlank(): Boolean {
            for (cp in codePoints) {
                if (cp != CODE_SPACE && cp != CONTINUATION) return false
            }
            return true
        }

        fun toAnsiLine(): AnsiLine {
            var lastNonSpace = -1
            for (i in codePoints.lastIndex downTo 0) {
                val cp = codePoints[i]
                if (cp != CODE_SPACE && cp != CONTINUATION) {
                    lastNonSpace = i
                    break
                }
            }
            if (lastNonSpace < 0) return AnsiLine(emptyList())

            val spans = mutableListOf<AnsiSpan>()
            var runStyle: AnsiStyle? = null
            val sb = StringBuilder()
            for (i in 0..lastNonSpace) {
                val cp = codePoints[i]
                if (cp == CONTINUATION) continue
                val st = styles[i]
                if (runStyle != null && st != runStyle && sb.isNotEmpty()) {
                    spans += AnsiSpan(sb.toString(), runStyle!!)
                    sb.setLength(0)
                }
                runStyle = st
                appendCodePoint(sb, cp)
            }
            if (sb.isNotEmpty()) {
                spans += AnsiSpan(sb.toString(), runStyle ?: AnsiStyle.DEFAULT)
            }
            return AnsiLine(spans)
        }
    }

    private class StoredScrollLine(val lineId: Long, val line: AnsiLine)

    var cols: Int = initialCols.coerceAtLeast(1)
        private set
    var rows: Int = initialRows.coerceAtLeast(1)
        private set
    var cursorRow: Int = 0
        private set
    var cursorCol: Int = 0
        private set
    var currentStyle: AnsiStyle = AnsiStyle.DEFAULT
        private set

    private val effectiveMaxScrollback: Int = maxScrollback.coerceAtLeast(0)
    private var nextLineId: Long = 1L
    private val grid: MutableList<GridRow> = MutableList(rows) { GridRow(cols, allocLineId()) }
    private val scrollback: ArrayDeque<StoredScrollLine> = ArrayDeque()

    private var pendingWrap: Boolean = false
    private var parserState: ParserState = ParserState.NORMAL
    private val csiBuffer = StringBuilder()
    private val pendingUtf8 = ByteArray(4)
    private var pendingUtf8Count: Int = 0
    private var pendingHighSurrogate: Int = -1

    val scrollbackSize: Int
        get() = scrollback.size

    fun feed(bytes: ByteArray) {
        if (pendingHighSurrogate >= 0) {
            pendingHighSurrogate = -1
            processCodePoint(UNICODE_REPLACEMENT)
        }
        if (bytes.isEmpty()) return
        var data = bytes
        var off = 0
        var limit = bytes.size
        if (pendingUtf8Count > 0) {
            val merged = ByteArray(pendingUtf8Count + bytes.size)
            pendingUtf8.copyInto(merged, destinationOffset = 0, startIndex = 0, endIndex = pendingUtf8Count)
            bytes.copyInto(merged, destinationOffset = pendingUtf8Count)
            pendingUtf8Count = 0
            data = merged
            limit = merged.size
        }
        while (off < limit) {
            val lead = data[off].toInt() and 0xFF
            val need = utf8SequenceLength(lead)
            if (need <= 0) {
                processCodePoint(UNICODE_REPLACEMENT)
                off++
                continue
            }
            val available = limit - off
            if (available < need) {
                if (!utf8PrefixValid(data, off, available)) {
                    processCodePoint(UNICODE_REPLACEMENT)
                    off++
                    continue
                }
                var kept = 0
                while (off < limit && kept < pendingUtf8.size) {
                    pendingUtf8[kept++] = data[off++]
                }
                pendingUtf8Count = kept
                return
            }
            if (!utf8SequenceValid(data, off, need)) {
                processCodePoint(UNICODE_REPLACEMENT)
                off++
                continue
            }
            processCodePoint(decodeUtf8(data, off, need))
            off += need
        }
    }

    fun feed(text: String) {
        if (pendingUtf8Count > 0) {
            pendingUtf8Count = 0
            processCodePoint(UNICODE_REPLACEMENT)
        }
        if (text.isEmpty()) {
            return
        }
        var i = 0
        if (pendingHighSurrogate >= 0) {
            val high = pendingHighSurrogate
            pendingHighSurrogate = -1
            if (isLowSurrogate(text[0])) {
                processCodePoint(composeSurrogate(high, text[0].code))
                i = 1
            } else {
                processCodePoint(UNICODE_REPLACEMENT)
            }
        }
        while (i < text.length) {
            val ch = text[i]
            if (isHighSurrogate(ch)) {
                if (i + 1 < text.length && isLowSurrogate(text[i + 1])) {
                    processCodePoint(composeSurrogate(ch.code, text[i + 1].code))
                    i += 2
                } else if (i + 1 >= text.length) {
                    pendingHighSurrogate = ch.code
                    i++
                } else {
                    processCodePoint(UNICODE_REPLACEMENT)
                    i++
                }
            } else if (isLowSurrogate(ch)) {
                processCodePoint(UNICODE_REPLACEMENT)
                i++
            } else {
                processCodePoint(ch.code)
                i++
            }
        }
    }

    fun clear() {
        scrollback.clear()
        grid.forEach { it.clearAll() }
        cursorRow = 0
        cursorCol = 0
        pendingWrap = false
        currentStyle = AnsiStyle.DEFAULT
        parserState = ParserState.NORMAL
        csiBuffer.setLength(0)
        pendingUtf8Count = 0
        pendingHighSurrogate = -1
    }

    fun resize(newCols: Int, newRows: Int) {
        val targetCols = newCols.coerceAtLeast(1)
        val targetRows = newRows.coerceAtLeast(1)
        if (targetCols == cols && targetRows == rows) return

        if (targetCols != cols) {
            grid.forEach { it.resizeCols(targetCols) }
            cols = targetCols
        }

        if (targetRows > rows) {
            repeat(targetRows - rows) {
                grid.add(GridRow(cols, allocLineId()))
            }
        } else if (targetRows < rows) {
            while (grid.size > targetRows) {
                if (cursorRow < grid.lastIndex && grid.last().isBlank()) {
                    grid.removeAt(grid.lastIndex)
                } else {
                    val popped = grid.removeAt(0)
                    pushScrollback(popped.lineId, popped.toAnsiLine())
                    cursorRow = (cursorRow - 1).coerceAtLeast(0)
                }
            }
        }

        rows = targetRows
        cursorRow = cursorRow.coerceIn(0, rows - 1)
        cursorCol = cursorCol.coerceIn(0, cols - 1)
        pendingWrap = false
    }

    fun snapshotLines(): List<AnsiLine> {
        val entries = snapshotEntries()
        if (entries.isEmpty()) return emptyList()
        return entries.map { it.line }
    }

    fun snapshotLineIds(): List<Long> = snapshotEntries().map { it.lineId }

    fun snapshotEntries(): List<AnsiLineEntry> {
        var lastNonBlankGridRow = -1
        for (r in grid.lastIndex downTo 0) {
            if (!grid[r].isBlank()) {
                lastNonBlankGridRow = r
                break
            }
        }

        val totalCapacity = scrollback.size + (lastNonBlankGridRow + 1).coerceAtLeast(0)
        if (totalCapacity == 0) return emptyList()

        val result = ArrayList<AnsiLineEntry>(totalCapacity)
        scrollback.forEach { result.add(AnsiLineEntry(it.lineId, it.line)) }
        for (r in 0..lastNonBlankGridRow) {
            val row = grid[r]
            result.add(AnsiLineEntry(row.lineId, row.toAnsiLine()))
        }
        return result
    }

    private fun allocLineId(): Long = nextLineId++

    private fun processCodePoint(cp: Int) {
        if (cp > 0x7F) {
            when (parserState) {
                ParserState.NORMAL -> putPrintableCodePoint(cp)
                ParserState.ESC, ParserState.ESC_CHARSET -> {
                    parserState = ParserState.NORMAL
                    putPrintableCodePoint(cp)
                }
                ParserState.CSI -> {
                    csiBuffer.setLength(0)
                    parserState = ParserState.NORMAL
                    putPrintableCodePoint(cp)
                }
                ParserState.OSC_ESC -> parserState = ParserState.OSC
                ParserState.ST_STRING_ESC -> parserState = ParserState.ST_STRING
                ParserState.OSC, ParserState.ST_STRING -> Unit
            }
            return
        }
        val ch = cp.toChar()
        when (parserState) {
            ParserState.NORMAL -> processNormalChar(ch)
            ParserState.ESC -> processEscChar(ch)
            ParserState.ESC_CHARSET -> {
                parserState = ParserState.NORMAL
            }
            ParserState.CSI -> processCsiChar(ch)
            ParserState.OSC -> processOscChar(ch)
            ParserState.OSC_ESC -> processOscEscChar(ch)
            ParserState.ST_STRING -> {
                when (ch) {
                    '\u0007' -> parserState = ParserState.NORMAL
                    '\u001B' -> parserState = ParserState.ST_STRING_ESC
                }
            }
            ParserState.ST_STRING_ESC -> {
                parserState = if (ch == '\\') ParserState.NORMAL else ParserState.ST_STRING
            }
        }
    }

    private fun processNormalChar(ch: Char) {
        when (ch) {
            '\u001B' -> {
                parserState = ParserState.ESC
            }
            '\r' -> {
                cursorCol = 0
                pendingWrap = false
            }
            '\n' -> {
                lineFeed()
            }
            '\b' -> {
                if (pendingWrap) {
                    pendingWrap = false
                } else if (cursorCol > 0) {
                    cursorCol--
                }
            }
            '\t' -> {
                pendingWrap = false
                val nextStop = ((cursorCol / TAB_WIDTH) + 1) * TAB_WIDTH
                cursorCol = nextStop.coerceAtMost(cols - 1)
            }
            else -> {
                if (ch.code >= 0x20 && ch.code != 0x7F) {
                    putPrintableCodePoint(ch.code)
                }
            }
        }
    }

    private fun processEscChar(ch: Char) {
        when (ch) {
            '[' -> {
                csiBuffer.setLength(0)
                parserState = ParserState.CSI
            }
            ']' -> {
                parserState = ParserState.OSC
            }
            '(', ')', '*', '+' -> {
                parserState = ParserState.ESC_CHARSET
            }
            'P', '_', '^', 'X' -> {
                parserState = ParserState.ST_STRING
            }
            'c' -> {
                clear()
            }
            else -> {
                parserState = ParserState.NORMAL
            }
        }
    }

    private fun processCsiChar(ch: Char) {
        val code = ch.code
        when {
            code in 0x20..0x3F -> {
                if (csiBuffer.length < MAX_CSI_PARAM_LEN) {
                    csiBuffer.append(ch)
                }
            }
            code in 0x40..0x7E -> {
                val params = csiBuffer.toString()
                csiBuffer.setLength(0)
                parserState = ParserState.NORMAL
                handleCsi(params, ch)
            }
            ch == '\u001B' -> {
                csiBuffer.setLength(0)
                parserState = ParserState.ESC
            }
            else -> {
                csiBuffer.setLength(0)
                parserState = ParserState.NORMAL
            }
        }
    }

    private fun processOscChar(ch: Char) {
        when (ch) {
            '\u0007' -> parserState = ParserState.NORMAL
            '\u001B' -> parserState = ParserState.OSC_ESC
        }
    }

    private fun processOscEscChar(ch: Char) {
        when (ch) {
            '\\' -> parserState = ParserState.NORMAL
            '\u001B' -> parserState = ParserState.OSC_ESC
            '[' -> {
                csiBuffer.setLength(0)
                parserState = ParserState.CSI
            }
            else -> parserState = ParserState.OSC
        }
    }

    private fun putPrintableCodePoint(cp: Int) {
        val width = codePointWidth(cp)
        if (width <= 0) return
        if (pendingWrap) {
            pendingWrap = false
            cursorCol = 0
            lineFeed()
        }
        if (width == 2 && cols >= 2 && cursorCol >= cols - 1) {
            cursorCol = 0
            lineFeed()
        }
        cursorRow = cursorRow.coerceIn(0, rows - 1)
        cursorCol = cursorCol.coerceIn(0, cols - 1)
        val row = grid[cursorRow]
        clearWideOccupancy(row, cursorCol)
        if (width == 2 && cursorCol + 1 < cols) {
            clearWideOccupancy(row, cursorCol + 1)
        }
        row.codePoints[cursorCol] = cp
        row.styles[cursorCol] = currentStyle
        if (width == 2 && cursorCol + 1 < cols) {
            row.codePoints[cursorCol + 1] = CONTINUATION
            row.styles[cursorCol + 1] = currentStyle
        }
        val advance = if (width == 2 && cursorCol + 1 >= cols) 1 else width
        if (cursorCol + advance >= cols) {
            pendingWrap = true
            cursorCol = cols - 1
        } else {
            cursorCol += advance
        }
    }

    private fun clearWideOccupancy(row: GridRow, col: Int) {
        if (col !in row.codePoints.indices) return
        val cp = row.codePoints[col]
        if (cp == CONTINUATION) {
            if (col > 0) {
                val prev = row.codePoints[col - 1]
                if (prev != CONTINUATION && prev != CODE_SPACE && codePointWidth(prev) == 2) {
                    row.codePoints[col - 1] = CODE_SPACE
                    row.styles[col - 1] = AnsiStyle.DEFAULT
                }
            }
        } else if (cp != CODE_SPACE && codePointWidth(cp) == 2 &&
            col + 1 < row.codePoints.size && row.codePoints[col + 1] == CONTINUATION
        ) {
            row.codePoints[col + 1] = CODE_SPACE
            row.styles[col + 1] = AnsiStyle.DEFAULT
        }
    }

    private fun lineFeed() {
        pendingWrap = false
        if (cursorRow + 1 < rows) {
            cursorRow++
        } else {
            val top = grid.removeAt(0)
            pushScrollback(top.lineId, top.toAnsiLine())
            grid.add(GridRow(cols, allocLineId()))
        }
    }

    private fun pushScrollback(lineId: Long, line: AnsiLine) {
        if (effectiveMaxScrollback <= 0) return
        while (scrollback.size >= effectiveMaxScrollback) {
            scrollback.removeFirst()
        }
        scrollback.addLast(StoredScrollLine(lineId, line))
    }

    private fun handleCsi(rawParams: String, finalChar: Char) {
        // Silently swallow private mode CSI sequences (e.g. ESC[?25h, ESC[?2004h, ESC[>0c).
        if (rawParams.isNotEmpty() && rawParams[0] in charArrayOf('?', '>', '<', '=')) {
            return
        }

        val parsed = parseCsiParams(rawParams)

        fun posParam(idx: Int, defaultVal: Int): Int {
            val v = parsed.getOrNull(idx) ?: return defaultVal
            return if (v <= 0) defaultVal else v
        }

        fun rawParam(idx: Int, defaultVal: Int): Int {
            return parsed.getOrNull(idx) ?: defaultVal
        }

        when (finalChar) {
            'A' -> {
                cursorRow = (cursorRow.toLong() - posParam(0, 1).toLong())
                    .coerceIn(0L, (rows - 1).toLong())
                    .toInt()
                pendingWrap = false
            }
            'B' -> {
                cursorRow = (cursorRow.toLong() + posParam(0, 1).toLong())
                    .coerceIn(0L, (rows - 1).toLong())
                    .toInt()
                pendingWrap = false
            }
            'C' -> {
                cursorCol = (cursorCol.toLong() + posParam(0, 1).toLong())
                    .coerceIn(0L, (cols - 1).toLong())
                    .toInt()
                pendingWrap = false
            }
            'D' -> {
                cursorCol = (cursorCol.toLong() - posParam(0, 1).toLong())
                    .coerceIn(0L, (cols - 1).toLong())
                    .toInt()
                pendingWrap = false
            }
            'G' -> {
                cursorCol = (posParam(0, 1).toLong() - 1L)
                    .coerceIn(0L, (cols - 1).toLong())
                    .toInt()
                pendingWrap = false
            }
            'H', 'f' -> {
                cursorRow = (posParam(0, 1).toLong() - 1L)
                    .coerceIn(0L, (rows - 1).toLong())
                    .toInt()
                cursorCol = (posParam(1, 1).toLong() - 1L)
                    .coerceIn(0L, (cols - 1).toLong())
                    .toInt()
                pendingWrap = false
            }
            'J' -> {
                pendingWrap = false
                when (rawParam(0, 0)) {
                    0 -> {
                        grid[cursorRow].clearRange(cursorCol, cols)
                        for (r in (cursorRow + 1) until rows) {
                            grid[r].clearAll()
                        }
                    }
                    1 -> {
                        for (r in 0 until cursorRow) {
                            grid[r].clearAll()
                        }
                        grid[cursorRow].clearRange(0, (cursorCol + 1).coerceAtMost(cols))
                    }
                    2 -> {
                        grid.forEach { it.clearAll() }
                    }
                    3 -> {
                        scrollback.clear()
                        grid.forEach { it.clearAll() }
                    }
                }
            }
            'K' -> {
                pendingWrap = false
                val row = grid[cursorRow]
                when (rawParam(0, 0)) {
                    0 -> row.clearRange(cursorCol, cols)
                    1 -> row.clearRange(0, (cursorCol + 1).coerceAtMost(cols))
                    2 -> row.clearAll()
                }
            }
            'm' -> {
                applySgr(if (parsed.isEmpty()) listOf(0) else parsed)
            }
            else -> {
                // Unknown CSI sequences are silently ignored so escape noise never renders.
            }
        }
    }

    private fun applySgr(codes: List<Int>) {
        var i = 0
        while (i < codes.size) {
            val code = codes[i]
            when (code) {
                0 -> currentStyle = AnsiStyle.DEFAULT
                1 -> currentStyle = currentStyle.copy(bold = true)
                22 -> currentStyle = currentStyle.copy(bold = false)
                in 30..37 -> currentStyle = currentStyle.copy(fgColorIndex = code - 30)
                39 -> currentStyle = currentStyle.copy(fgColorIndex = null)
                in 90..97 -> currentStyle = currentStyle.copy(fgColorIndex = code - 90 + 8)
                38 -> {
                    val mode = codes.getOrNull(i + 1)
                    if (mode == 5) {
                        val colorIdx = codes.getOrNull(i + 2)
                        if (colorIdx != null && colorIdx in 0..15) {
                            currentStyle = currentStyle.copy(fgColorIndex = colorIdx)
                        }
                        i += 2
                    } else if (mode == 2) {
                        i += 4
                    }
                }
                48 -> {
                    val mode = codes.getOrNull(i + 1)
                    if (mode == 5) {
                        i += 2
                    } else if (mode == 2) {
                        i += 4
                    }
                }
            }
            i++
        }
    }

    private fun parseCsiParams(raw: String): List<Int> {
        if (raw.isEmpty()) return emptyList()
        val parts = raw.split(';')
        val out = ArrayList<Int>(parts.size)
        for (part in parts) {
            val digitsOnly = part.filter { it in '0'..'9' }.trimStart('0')
            val parsedVal = when {
                digitsOnly.isEmpty() -> 0
                digitsOnly.length > 5 -> MAX_CSI_PARAM_VALUE
                else -> (digitsOnly.toIntOrNull() ?: MAX_CSI_PARAM_VALUE).coerceIn(0, MAX_CSI_PARAM_VALUE)
            }
            out += parsedVal
        }
        return out
    }

    private fun codePointWidth(cp: Int): Int {
        if (cp == 0 || cp == CONTINUATION) return 0
        if (cp in 0x0300..0x036F) return 0
        if (cp in 0x1100..0x115F) return 2
        if (cp in 0x2E80..0xA4CF) return 2
        if (cp in 0xAC00..0xD7A3) return 2
        if (cp in 0xF900..0xFAFF) return 2
        if (cp in 0xFE30..0xFE4F) return 2
        if (cp in 0xFF00..0xFF60) return 2
        if (cp in 0xFFE0..0xFFE6) return 2
        if (cp in 0x1F300..0x1FAFF) return 2
        if (cp in 0x20000..0x3FFFD) return 2
        return 1
    }

    companion object {
        const val DEFAULT_MAX_SCROLLBACK: Int = 500
        private const val TAB_WIDTH: Int = 8
        private const val MAX_CSI_PARAM_LEN: Int = 128
        private const val MAX_CSI_PARAM_VALUE: Int = 10_000
        private const val CODE_SPACE: Int = 0x20
        private const val CONTINUATION: Int = 0
        private const val UNICODE_REPLACEMENT: Int = 0xFFFD

        private fun appendCodePoint(sb: StringBuilder, cp: Int) {
            if (cp <= 0) return
            if (cp <= 0xFFFF) {
                sb.append(cp.toChar())
            } else {
                val adjusted = cp - 0x10000
                val high = ((adjusted shr 10) + 0xD800)
                val low = ((adjusted and 0x3FF) + 0xDC00)
                sb.append(high.toChar())
                sb.append(low.toChar())
            }
        }

        private fun isHighSurrogate(ch: Char): Boolean = ch.code in 0xD800..0xDBFF

        private fun isLowSurrogate(ch: Char): Boolean = ch.code in 0xDC00..0xDFFF

        private fun composeSurrogate(high: Int, low: Int): Int =
            ((high - 0xD800) shl 10) + (low - 0xDC00) + 0x10000

        private fun utf8SequenceLength(lead: Int): Int = when (lead) {
            in 0x00..0x7F -> 1
            in 0xC2..0xDF -> 2
            in 0xE0..0xEF -> 3
            in 0xF0..0xF4 -> 4
            else -> 0
        }

        private fun isContinuationByte(b: Int): Boolean = b in 0x80..0xBF

        private fun utf8PrefixValid(data: ByteArray, off: Int, len: Int): Boolean {
            if (len <= 0) return false
            val b0 = data[off].toInt() and 0xFF
            val need = utf8SequenceLength(b0)
            if (need <= 1 || len >= need) return false
            if (len >= 2 && !secondByteValid(b0, data[off + 1].toInt() and 0xFF)) return false
            if (len >= 3 && !isContinuationByte(data[off + 2].toInt() and 0xFF)) return false
            return true
        }

        private fun secondByteValid(lead: Int, second: Int): Boolean = when (lead) {
            0xE0 -> second in 0xA0..0xBF
            0xED -> second in 0x80..0x9F
            in 0xE1..0xEF -> isContinuationByte(second)
            0xF0 -> second in 0x90..0xBF
            0xF4 -> second in 0x80..0x8F
            in 0xF1..0xF3 -> isContinuationByte(second)
            in 0xC2..0xDF -> isContinuationByte(second)
            else -> false
        }

        private fun utf8SequenceValid(data: ByteArray, off: Int, len: Int): Boolean {
            val b0 = data[off].toInt() and 0xFF
            if (utf8SequenceLength(b0) != len) return false
            if (len == 1) return b0 <= 0x7F
            if (!secondByteValid(b0, data[off + 1].toInt() and 0xFF)) return false
            for (i in 2 until len) {
                if (!isContinuationByte(data[off + i].toInt() and 0xFF)) return false
            }
            return true
        }

        private fun decodeUtf8(data: ByteArray, off: Int, len: Int): Int {
            val b0 = data[off].toInt() and 0xFF
            return when (len) {
                1 -> b0
                2 -> ((b0 and 0x1F) shl 6) or (data[off + 1].toInt() and 0x3F)
                3 -> ((b0 and 0x0F) shl 12) or
                    ((data[off + 1].toInt() and 0x3F) shl 6) or
                    (data[off + 2].toInt() and 0x3F)
                4 -> ((b0 and 0x07) shl 18) or
                    ((data[off + 1].toInt() and 0x3F) shl 12) or
                    ((data[off + 2].toInt() and 0x3F) shl 6) or
                    (data[off + 3].toInt() and 0x3F)
                else -> UNICODE_REPLACEMENT
            }
        }
    }
}
