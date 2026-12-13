package io.github.xinghe98.skein.ui.screens.pty

/**
 * Pure-JVM VT100/ANSI screen grid & scrollback buffer with zero Android/UI dependencies.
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

    private class GridRow(cols: Int) {
        var chars: CharArray = CharArray(cols) { ' ' }
        var styles: Array<AnsiStyle> = Array(cols) { AnsiStyle.DEFAULT }

        fun clearRange(startInclusive: Int, endExclusive: Int) {
            val from = startInclusive.coerceIn(0, chars.size)
            val to = endExclusive.coerceIn(from, chars.size)
            for (i in from until to) {
                chars[i] = ' '
                styles[i] = AnsiStyle.DEFAULT
            }
        }

        fun clearAll() {
            clearRange(0, chars.size)
        }

        fun resizeCols(newCols: Int) {
            if (newCols == chars.size) return
            val nextChars = CharArray(newCols) { ' ' }
            val nextStyles = Array(newCols) { AnsiStyle.DEFAULT }
            val copyCount = minOf(chars.size, newCols)
            for (i in 0 until copyCount) {
                nextChars[i] = chars[i]
                nextStyles[i] = styles[i]
            }
            chars = nextChars
            styles = nextStyles
        }

        fun isBlank(): Boolean {
            for (i in chars.indices) {
                if (chars[i] != ' ') return false
            }
            return true
        }

        fun toAnsiLine(): AnsiLine {
            var lastNonSpace = -1
            for (i in chars.lastIndex downTo 0) {
                if (chars[i] != ' ') {
                    lastNonSpace = i
                    break
                }
            }
            if (lastNonSpace < 0) return AnsiLine(emptyList())

            val spans = mutableListOf<AnsiSpan>()
            var runStyle = styles[0]
            val sb = StringBuilder()
            for (i in 0..lastNonSpace) {
                val st = styles[i]
                if (st != runStyle && sb.isNotEmpty()) {
                    spans += AnsiSpan(sb.toString(), runStyle)
                    sb.setLength(0)
                    runStyle = st
                }
                sb.append(chars[i])
            }
            if (sb.isNotEmpty()) {
                spans += AnsiSpan(sb.toString(), runStyle)
            }
            return AnsiLine(spans)
        }
    }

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
    private val grid: MutableList<GridRow> = MutableList(rows) { GridRow(cols) }
    private val scrollback: ArrayDeque<AnsiLine> = ArrayDeque()

    private var pendingWrap: Boolean = false
    private var parserState: ParserState = ParserState.NORMAL
    private val csiBuffer = StringBuilder()

    val scrollbackSize: Int
        get() = scrollback.size

    fun feed(bytes: ByteArray) {
        if (bytes.isEmpty()) return
        feed(bytes.decodeToString())
    }

    fun feed(text: String) {
        if (text.isEmpty()) return
        for (i in 0 until text.length) {
            processChar(text[i])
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
                grid.add(GridRow(cols))
            }
        } else if (targetRows < rows) {
            while (grid.size > targetRows) {
                if (cursorRow < grid.lastIndex && grid.last().isBlank()) {
                    grid.removeAt(grid.lastIndex)
                } else {
                    val popped = grid.removeAt(0)
                    pushScrollback(popped.toAnsiLine())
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
        var lastNonBlankGridRow = -1
        for (r in grid.lastIndex downTo 0) {
            if (!grid[r].isBlank()) {
                lastNonBlankGridRow = r
                break
            }
        }

        val totalCapacity = scrollback.size + (lastNonBlankGridRow + 1).coerceAtLeast(0)
        if (totalCapacity == 0) return emptyList()

        val result = ArrayList<AnsiLine>(totalCapacity)
        scrollback.forEach { result.add(it) }
        for (r in 0..lastNonBlankGridRow) {
            result.add(grid[r].toAnsiLine())
        }
        return result
    }

    private fun processChar(ch: Char) {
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
                    putPrintableChar(ch)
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

    private fun putPrintableChar(ch: Char) {
        if (pendingWrap) {
            pendingWrap = false
            cursorCol = 0
            lineFeed()
        }
        cursorRow = cursorRow.coerceIn(0, rows - 1)
        cursorCol = cursorCol.coerceIn(0, cols - 1)
        val row = grid[cursorRow]
        row.chars[cursorCol] = ch
        row.styles[cursorCol] = currentStyle
        if (cursorCol >= cols - 1) {
            pendingWrap = true
        } else {
            cursorCol++
        }
    }

    private fun lineFeed() {
        pendingWrap = false
        if (cursorRow + 1 < rows) {
            cursorRow++
        } else {
            val top = grid.removeAt(0)
            pushScrollback(top.toAnsiLine())
            grid.add(GridRow(cols))
        }
    }

    private fun pushScrollback(line: AnsiLine) {
        if (effectiveMaxScrollback <= 0) return
        while (scrollback.size >= effectiveMaxScrollback) {
            scrollback.removeFirst()
        }
        scrollback.addLast(line)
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

    companion object {
        const val DEFAULT_MAX_SCROLLBACK: Int = 500
        private const val TAB_WIDTH: Int = 8
        private const val MAX_CSI_PARAM_LEN: Int = 128
        private const val MAX_CSI_PARAM_VALUE: Int = 10_000
    }
}
