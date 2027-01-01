package io.github.xinghe98.skein

import io.github.xinghe98.skein.ui.screens.pty.AnsiScreenBuffer
import io.github.xinghe98.skein.ui.screens.pty.AnsiStyle
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AnsiScreenBufferTest {

    @Test
    fun `plain text and line wrapping render cleanly`() {
        val buf = AnsiScreenBuffer(initialCols = 10, initialRows = 4)
        buf.feed("hello world!")

        val lines = buf.snapshotLines()
        assertEquals(listOf("hello worl", "d!"), lines.map { it.plainText })
        assertEquals(1, buf.cursorRow)
        assertEquals(2, buf.cursorCol)
    }

    @Test
    fun `carriage return newline and line overwrite behave like VT100`() {
        val buf = AnsiScreenBuffer(initialCols = 40, initialRows = 6)
        buf.feed("Progress 10%\rProgress 100%\r\nDone")

        val lines = buf.snapshotLines().map { it.plainText }
        assertEquals(listOf("Progress 100%", "Done"), lines)
    }

    @Test
    fun `backspace and tab stop expansion work accurately`() {
        val buf = AnsiScreenBuffer(initialCols = 32, initialRows = 4)
        buf.feed("abx\bc\tZ")

        val lines = buf.snapshotLines().map { it.plainText }
        assertEquals(listOf("abc     Z"), lines)
    }

    @Test
    fun `CSI 2J clears entire screen and CSI H repositions cursor`() {
        val buf = AnsiScreenBuffer(initialCols = 20, initialRows = 5)
        buf.feed("line1\r\nline2\r\nline3")
        assertEquals(3, buf.snapshotLines().size)

        buf.feed("\u001B[2J\u001B[2;4HHi")

        val lines = buf.snapshotLines().map { it.plainText }
        assertEquals(listOf("", "   Hi"), lines)
        assertEquals(1, buf.cursorRow)
        assertEquals(5, buf.cursorCol)
    }

    @Test
    fun `CSI K erases to end of line start of line and whole line`() {
        val buf = AnsiScreenBuffer(initialCols = 20, initialRows = 4)
        buf.feed("abcdef\r\u001B[2C\u001B[K")
        assertEquals(listOf("ab"), buf.snapshotLines().map { it.plainText })

        buf.feed("\r\n123456\r\u001B[2C\u001B[1K")
        assertEquals(listOf("ab", "   456"), buf.snapshotLines().map { it.plainText })

        buf.feed("\u001B[2K")
        assertEquals(listOf("ab"), buf.snapshotLines().map { it.plainText })
    }

    @Test
    fun `CSI A B C D move cursor within bounds`() {
        val buf = AnsiScreenBuffer(initialCols = 10, initialRows = 5)
        buf.feed("\u001B[3;5H") // row 2, col 4 (0-based)
        buf.feed("\u001B[2A\u001B[3D") // row 0, col 1
        buf.feed("X")
        buf.feed("\u001B[2B\u001B[2C") // row 2, col 4
        buf.feed("Y")

        val lines = buf.snapshotLines().map { it.plainText }
        assertEquals(listOf(" X", "", "    Y"), lines)
    }

    @Test
    fun `SGR colors bold and reset produce accurate spans across chunked input`() {
        val buf = AnsiScreenBuffer(initialCols = 40, initialRows = 4)
        buf.feed("\u001B[1;")
        buf.feed("31mERR\u001B[22;92mOK\u001B[0m plain")

        val line = buf.snapshotLines().single()
        assertEquals("ERROK plain", line.plainText)
        assertEquals(3, line.spans.size)

        assertEquals("ERR", line.spans[0].text)
        assertEquals(AnsiStyle(fgColorIndex = 1, bold = true), line.spans[0].style)

        assertEquals("OK", line.spans[1].text)
        assertEquals(AnsiStyle(fgColorIndex = 10, bold = false), line.spans[1].style)

        assertEquals(" plain", line.spans[2].text)
        assertEquals(AnsiStyle.DEFAULT, line.spans[2].style)
        assertNull(buf.currentStyle.fgColorIndex)
        assertFalse(buf.currentStyle.bold)
    }

    @Test
    fun `OSC window titles and unknown private CSI sequences are silently swallowed`() {
        val buf = AnsiScreenBuffer(initialCols = 40, initialRows = 4)
        buf.feed("\u001B]0;skein-shell\u0007\u001B]2;title-st\u001B\\\u001B[?25h\u001B[?2004h\u001B[2 qready$")

        val lines = buf.snapshotLines().map { it.plainText }
        assertEquals(listOf("ready$"), lines)
    }

    @Test
    fun `scrollback enforces max cap and preserves most recent output`() {
        val buf = AnsiScreenBuffer(initialCols = 20, initialRows = 4, maxScrollback = 500)
        for (i in 1..600) {
            buf.feed("line-$i")
            if (i < 600) {
                buf.feed("\r\n")
            }
        }

        assertEquals(500, buf.scrollbackSize)
        val lines = buf.snapshotLines().map { it.plainText }
        assertEquals(504, lines.size)
        assertEquals("line-97", lines.first())
        assertEquals("line-600", lines.last())
    }

    @Test
    fun `resize adjusts dimensions preserves content and clamps cursor safely`() {
        val buf = AnsiScreenBuffer(initialCols = 12, initialRows = 4)
        buf.feed("row0-abcdef\r\nrow1-123456\r\nrow2-zzzzzz\r\nrow3-end")

        buf.resize(newCols = 6, newRows = 2)

        assertEquals(6, buf.cols)
        assertEquals(2, buf.rows)
        assertTrue(buf.cursorRow in 0 until 2)
        assertTrue(buf.cursorCol in 0 until 6)
        assertEquals(2, buf.scrollbackSize)

        val lines = buf.snapshotLines().map { it.plainText }
        assertEquals(listOf("row0-a", "row1-1", "row2-z", "row3-e"), lines)

        buf.clear()
        assertTrue(buf.snapshotLines().isEmpty())
        assertEquals(0, buf.scrollbackSize)
        assertEquals(0, buf.cursorRow)
        assertEquals(0, buf.cursorCol)
    }

    @Test
    fun `utf8 chunks split across feeds reassemble cjk and emoji without replacement characters`() {
        val buf = AnsiScreenBuffer(initialCols = 20, initialRows = 4)
        val zhong = "中".encodeToByteArray()
        assertEquals(3, zhong.size)
        buf.feed(byteArrayOf(zhong[0], zhong[1]))
        assertTrue(buf.snapshotLines().isEmpty() || buf.snapshotLines().none { it.plainText.contains('\uFFFD') })
        buf.feed(byteArrayOf(zhong[2]))
        assertEquals(listOf("中"), buf.snapshotLines().map { it.plainText })
        assertFalse(buf.snapshotLines().single().plainText.contains('\uFFFD'))
        assertEquals(2, buf.cursorCol)

        val emoji = "😀".encodeToByteArray()
        assertEquals(4, emoji.size)
        buf.feed(byteArrayOf(emoji[0], emoji[1]))
        buf.feed(byteArrayOf(emoji[2], emoji[3]))
        val text = buf.snapshotLines().single().plainText
        assertEquals("中😀", text)
        assertFalse(text.contains('\uFFFD'))
        assertEquals(4, buf.cursorCol)
    }

    @Test
    fun `cjk advances the cursor by two columns and wraps when one column remains`() {
        val buf = AnsiScreenBuffer(initialCols = 4, initialRows = 3)
        buf.feed("ab中")
        assertEquals(listOf("ab中"), buf.snapshotLines().map { it.plainText })
        assertEquals(0, buf.cursorRow)
        assertEquals(3, buf.cursorCol)

        buf.feed("c")
        buf.feed("中")
        val lines = buf.snapshotLines().map { it.plainText }
        assertEquals(listOf("ab中", "c中"), lines)
        assertEquals(1, buf.cursorRow)
        assertEquals(3, buf.cursorCol)
    }

    @Test
    fun `surrogate pair split across two string feeds stays one emoji`() {
        val buf = AnsiScreenBuffer(initialCols = 8, initialRows = 2)
        val emoji = "😀"
        assertEquals(2, emoji.length)
        buf.feed(emoji.substring(0, 1))
        assertTrue(buf.snapshotLines().isEmpty())
        buf.feed(emoji.substring(1))
        assertEquals(listOf("😀"), buf.snapshotLines().map { it.plainText })
        assertFalse(buf.snapshotLines().single().plainText.contains('\uFFFD'))
        assertEquals(2, buf.cursorCol)
        val ids = buf.snapshotLineIds()
        assertEquals(1, ids.size)
        assertTrue(ids.single() > 0L)
    }
}
