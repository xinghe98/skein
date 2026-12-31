import Foundation
import XCTest
@testable import SkeinApp

final class AnsiScreenBufferTests: XCTestCase {
    func testPlainTextAndLineWrapping() {
        let buf = AnsiScreenBuffer(initialCols: 10, initialRows: 4)
        buf.feed("hello world!")

        let lines = buf.snapshotLines().map(\.plainText)
        XCTAssertEqual(lines, ["hello worl", "d!"])
        XCTAssertEqual(buf.cursorRow, 1)
        XCTAssertEqual(buf.cursorCol, 2)
    }

    func testSplitUtf8MultibyteChunksDecodeCleanly() {
        let buf = AnsiScreenBuffer(initialCols: 32, initialRows: 4)
        let utf8Bytes = Array("你好世界🚀OK".utf8)
        // Feed 1 byte at a time to exercise incremental UTF-8 reassembly across chunk boundaries.
        for byte in utf8Bytes {
            buf.feed(Data([byte]))
        }

        let lines = buf.snapshotLines().map(\.plainText)
        XCTAssertEqual(lines, ["你好世界🚀OK"])
    }

    func testCsiCursorPositioningAndErase() {
        let buf = AnsiScreenBuffer(initialCols: 20, initialRows: 5)
        buf.feed("line1\r\nline2\r\nline3")
        XCTAssertEqual(buf.snapshotLines().count, 3)

        buf.feed("\u{001B}[2J\u{001B}[2;4HHi")
        XCTAssertEqual(buf.snapshotLines().map(\.plainText), ["", "   Hi"])
        XCTAssertEqual(buf.cursorRow, 1)
        XCTAssertEqual(buf.cursorCol, 5)

        // Erase to end of line
        buf.feed("\r\nabcdef\r\u{001B}[2C\u{001B}[K")
        XCTAssertEqual(buf.snapshotLines().map(\.plainText), ["", "   Hi", "ab"])
    }

    func testSgrBoldAndColorSpansAcrossChunks() {
        let buf = AnsiScreenBuffer(initialCols: 40, initialRows: 4)
        buf.feed("\u{001B}[1;")
        buf.feed("31mERR\u{001B}[22;92mOK\u{001B}[0m plain")

        let lines = buf.snapshotLines()
        XCTAssertEqual(lines.count, 1)
        let line = lines[0]
        XCTAssertEqual(line.plainText, "ERROK plain")
        XCTAssertEqual(line.spans.count, 3)

        XCTAssertEqual(line.spans[0], AnsiSpan(text: "ERR", style: AnsiStyle(fgColorIndex: 1, bold: true)))
        XCTAssertEqual(line.spans[1], AnsiSpan(text: "OK", style: AnsiStyle(fgColorIndex: 10, bold: false)))
        XCTAssertEqual(line.spans[2], AnsiSpan(text: " plain", style: .default))
        XCTAssertNil(buf.currentStyle.fgColorIndex)
        XCTAssertFalse(buf.currentStyle.bold)
    }

    func testOscTitleSwallowedWithoutLeakingEscapeText() {
        let buf = AnsiScreenBuffer(initialCols: 40, initialRows: 4)
        buf.feed("\u{001B}]0;skein-shell\u{0007}\u{001B}]2;title-st\u{001B}\\\u{001B}[?25h\u{001B}[?2004hready$")

        XCTAssertEqual(buf.snapshotLines().map(\.plainText), ["ready$"])
    }

    func testScrollbackEvictionAndResizeAndClear() {
        let buf = AnsiScreenBuffer(initialCols: 20, initialRows: 4, maxScrollback: 500)
        for i in 1...600 {
            buf.feed("line-\(i)")
            if i < 600 {
                buf.feed("\r\n")
            }
        }

        XCTAssertEqual(buf.scrollbackCount, 500)
        let allLines = buf.snapshotLines(includeScrollback: true).map(\.plainText)
        XCTAssertEqual(allLines.count, 504)
        XCTAssertEqual(allLines.first, "line-97")
        XCTAssertEqual(allLines.last, "line-600")

        let screenOnly = buf.snapshotLines(includeScrollback: false).map(\.plainText)
        XCTAssertEqual(screenOnly.count, 4)

        buf.resize(cols: 6, rows: 2)
        XCTAssertEqual(buf.cols, 6)
        XCTAssertEqual(buf.rows, 2)
        XCTAssertTrue((0..<2).contains(buf.cursorRow))
        XCTAssertTrue((0..<6).contains(buf.cursorCol))

        buf.clear()
        XCTAssertTrue(buf.snapshotLines().isEmpty)
        XCTAssertEqual(buf.scrollbackCount, 0)
        XCTAssertEqual(buf.cursorRow, 0)
        XCTAssertEqual(buf.cursorCol, 0)
    }

    func testEd3ClearsScrollbackOnly() {
        let buf = AnsiScreenBuffer(initialCols: 20, initialRows: 3)
        buf.feed("one\r\ntwo\r\nthree\r\nfour")

        XCTAssertEqual(buf.scrollbackCount, 1)
        let screenBefore = buf.snapshotLines(includeScrollback: false).map(\.plainText)
        XCTAssertEqual(screenBefore, ["two", "three", "four"])

        buf.feed("\u{001B}[3J")
        XCTAssertEqual(buf.scrollbackCount, 0)
        XCTAssertEqual(buf.snapshotLines(includeScrollback: false).map(\.plainText), screenBefore)
    }

    func testNegativeCsiParameterAndOverflowClamping() {
        let buf = AnsiScreenBuffer(initialCols: 20, initialRows: 4)
        buf.feed("0123456789")
        XCTAssertEqual(buf.cursorCol, 10)

        // Negative CUF moves left rather than being stripped to +3.
        buf.feed("\u{001B}[-3C")
        XCTAssertEqual(buf.cursorCol, 7)
        buf.feed("X")
        XCTAssertEqual(buf.snapshotLines().map(\.plainText), ["0123456X89"])

        // Oversized numeric parameter clamps instead of overflowing Int.
        buf.feed("\u{001B}[9999999999999999999999999999C")
        XCTAssertEqual(buf.cursorCol, 19)

        // Non-? private prefixes (like DA2 >0c) are swallowed without moving cursor or leaking text.
        buf.feed("\u{001B}[>0c")
        XCTAssertEqual(buf.cursorCol, 19)
        XCTAssertEqual(buf.snapshotLines().map(\.plainText).last, "0123456X89")
    }

    func testAlternateScreenRestoresMainScreenAndIsIdempotent() {
        let buf = AnsiScreenBuffer(initialCols: 20, initialRows: 4)
        buf.feed("main1\r\nmain2\r\nmain3")
        buf.feed("\u{001B}[32m") // green foreground active on main screen
        XCTAssertEqual(buf.cursorRow, 2)
        XCTAssertEqual(buf.cursorCol, 5)

        buf.feed("\u{001B}[?1049h")
        XCTAssertEqual(buf.snapshotLines(includeScrollback: false).map(\.plainText), [])
        XCTAssertEqual(buf.cursorRow, 0)
        XCTAssertEqual(buf.cursorCol, 0)
        XCTAssertEqual(buf.currentStyle, .default)

        buf.feed("ALT-SCREEN")
        // Re-entering 1049h while already in alt screen must not wipe alt or overwrite saved main screen.
        buf.feed("\u{001B}[?1049h")
        XCTAssertEqual(buf.snapshotLines(includeScrollback: false).map(\.plainText), ["ALT-SCREEN"])
        XCTAssertEqual(buf.cursorCol, 10)

        buf.feed("\u{001B}[?1049l")
        XCTAssertEqual(buf.snapshotLines(includeScrollback: false).map(\.plainText), ["main1", "main2", "main3"])
        XCTAssertEqual(buf.cursorRow, 2)
        XCTAssertEqual(buf.cursorCol, 5)
        XCTAssertEqual(buf.currentStyle.fgColorIndex, 2)

        // Repeated exit is harmless.
        buf.feed("\u{001B}[?1049l")
        XCTAssertEqual(buf.snapshotLines(includeScrollback: false).map(\.plainText), ["main1", "main2", "main3"])
    }

    func testAlternateScreenPreservesMainScrollback() {
        let buf = AnsiScreenBuffer(initialCols: 20, initialRows: 3)
        for i in 1...6 {
            buf.feed("line\(i)")
            if i < 6 { buf.feed("\r\n") }
        }
        let sbBefore = buf.scrollbackCount
        let allBefore = buf.snapshotLines(includeScrollback: true).map(\.plainText)

        buf.feed("\u{001B}[?47h")
        for i in 0..<10 {
            buf.feed("alt\(i)\r\n")
        }
        buf.feed("\u{001B}[?47l")

        XCTAssertEqual(buf.scrollbackCount, sbBefore)
        XCTAssertEqual(buf.snapshotLines(includeScrollback: true).map(\.plainText), allBefore)
    }

    func testSaveRestoreCursorEscAndCsi() {
        let buf = AnsiScreenBuffer(initialCols: 20, initialRows: 5)
        buf.feed("\u{001B}[2;5H\u{001B}[1;32mAB\u{001B}7")
        XCTAssertEqual(buf.cursorRow, 1)
        XCTAssertEqual(buf.cursorCol, 6)

        buf.feed("\u{001B}[4;10HX\u{001B}[0m")
        XCTAssertEqual(buf.currentStyle, .default)

        buf.feed("\u{001B}8C")
        XCTAssertEqual(buf.cursorRow, 1)
        XCTAssertEqual(buf.cursorCol, 7)
        XCTAssertEqual(buf.currentStyle.fgColorIndex, 2)
        XCTAssertTrue(buf.currentStyle.bold)
        XCTAssertEqual(buf.snapshotLines().map(\.plainText)[1], "    ABC")

        buf.feed("\u{001B}[5;3H\u{001B}[s\u{001B}[H\u{001B}[u")
        XCTAssertEqual(buf.cursorRow, 4)
        XCTAssertEqual(buf.cursorCol, 2)
    }

    func testReverseIndexAndIndex() {
        let buf = AnsiScreenBuffer(initialCols: 10, initialRows: 4)
        buf.feed("L0\r\nL1\r\nL2\r\nL3")
        buf.feed("\u{001B}[H\u{001B}M")
        XCTAssertEqual(buf.snapshotLines(includeScrollback: false).map(\.plainText), ["", "L0", "L1", "L2"])
        XCTAssertEqual(buf.cursorRow, 0)

        buf.feed("\u{001B}[3;1H\u{001B}M")
        XCTAssertEqual(buf.cursorRow, 1)
        XCTAssertEqual(buf.snapshotLines(includeScrollback: false).map(\.plainText), ["", "L0", "L1", "L2"])

        // IND moves down without carriage return.
        let ind = AnsiScreenBuffer(initialCols: 10, initialRows: 3)
        ind.feed("ab\u{001B}DZ")
        XCTAssertEqual(ind.cursorRow, 1)
        XCTAssertEqual(ind.cursorCol, 3)
        XCTAssertEqual(ind.snapshotLines(includeScrollback: false).map(\.plainText), ["ab", "  Z"])

        // IND at scrollBottom scrolls inside region.
        let bottom = AnsiScreenBuffer(initialCols: 10, initialRows: 2)
        bottom.feed("r0\r\nr1\u{001B}D")
        XCTAssertEqual(bottom.snapshotLines(includeScrollback: false).map(\.plainText), ["r1"])
        XCTAssertEqual(bottom.cursorRow, 1)
    }

    func testDecstbmRegionScrollingAndReset() {
        let buf = AnsiScreenBuffer(initialCols: 10, initialRows: 6)
        buf.feed("A0\r\nA1\r\nA2\r\nA3\r\nA4\r\nA5")

        buf.feed("\u{001B}[2;4r")
        XCTAssertEqual(buf.cursorRow, 0)
        XCTAssertEqual(buf.cursorCol, 0)

        // LF at bottom margin scrolls only rows 1...3 (0-based), leaving rows 0 and 4-5 intact.
        buf.feed("\u{001B}[4;1H\r\nX")
        XCTAssertEqual(
            buf.snapshotLines(includeScrollback: false).map(\.plainText),
            ["A0", "A2", "A3", "X", "A4", "A5"]
        )
        XCTAssertEqual(buf.scrollbackCount, 0)

        // LF above bottom margin just advances cursor inside region without scrolling.
        buf.feed("\u{001B}[2;1H\n")
        XCTAssertEqual(buf.cursorRow, 2)

        // Invalid region leaves margins unchanged and does not home cursor.
        buf.feed("\u{001B}[5;1H")
        buf.feed("\u{001B}[5;2r")
        XCTAssertEqual(buf.cursorRow, 4)

        // Reset margins via CSI r -> full-screen scrolling resumes and homes cursor.
        buf.feed("\u{001B}[r")
        XCTAssertEqual(buf.cursorRow, 0)
        XCTAssertEqual(buf.cursorCol, 0)
        buf.feed("\u{001B}[6;1H\n")
        XCTAssertEqual(buf.scrollbackCount, 1)
        XCTAssertEqual(buf.cursorRow, 5)
    }

    func testInsertDeleteLinesAndCharacters() {
        let il = AnsiScreenBuffer(initialCols: 10, initialRows: 5)
        il.feed("0\r\n1\r\n2\r\n3\r\n4")
        il.feed("\u{001B}[2;1H\u{001B}[2L")
        XCTAssertEqual(il.snapshotLines(includeScrollback: false).map(\.plainText), ["0", "", "", "1", "2"])
        XCTAssertEqual(il.cursorRow, 1)

        let dl = AnsiScreenBuffer(initialCols: 10, initialRows: 5)
        dl.feed("0\r\n1\r\n2\r\n3\r\n4")
        // Restrict scroll region to rows 1...3 (1-based 2..4) so padded blanks sit above non-blank row 4.
        dl.feed("\u{001B}[2;4r\u{001B}[2;1H\u{001B}[2M")
        XCTAssertEqual(dl.snapshotLines(includeScrollback: false).map(\.plainText), ["0", "3", "", "", "4"])
        XCTAssertEqual(dl.cursorRow, 1)

        // DL also works on full-screen default region (trailing blank rows omitted by snapshotLines).
        let dlFull = AnsiScreenBuffer(initialCols: 10, initialRows: 5)
        dlFull.feed("0\r\n1\r\n2\r\n3\r\n4")
        dlFull.feed("\u{001B}[2;1H\u{001B}[2M")
        XCTAssertEqual(dlFull.snapshotLines(includeScrollback: false).map(\.plainText), ["0", "3", "4"])
        XCTAssertEqual(dlFull.cursorRow, 1)

        // IL outside active scroll region is ignored.
        dl.feed("\u{001B}[1;1H\u{001B}[1L")
        XCTAssertEqual(dl.snapshotLines(includeScrollback: false).map(\.plainText), ["0", "3", "", "", "4"])

        let ich = AnsiScreenBuffer(initialCols: 10, initialRows: 2)
        ich.feed("0123456789\r\u{001B}[5G\u{001B}[3@")
        XCTAssertEqual(ich.snapshotLines(includeScrollback: false).map(\.plainText), ["0123   456"])
        XCTAssertEqual(ich.cursorCol, 4)

        let dch = AnsiScreenBuffer(initialCols: 10, initialRows: 2)
        dch.feed("0123456789\r\u{001B}[4G\u{001B}[2P")
        XCTAssertEqual(dch.snapshotLines(includeScrollback: false).map(\.plainText), ["01256789"])
        XCTAssertEqual(dch.cursorCol, 3)
    }

    func testCjkAndEmojiDoubleWidthWrapping() {
        let buf = AnsiScreenBuffer(initialCols: 10, initialRows: 4)
        buf.feed("中文测试")
        XCTAssertEqual(buf.cursorRow, 0)
        XCTAssertEqual(buf.cursorCol, 8)
        XCTAssertEqual(buf.snapshotLines().map(\.plainText), ["中文测试"])

        // Partial line followed by CJK and wrap across boundary.
        let wrap = AnsiScreenBuffer(initialCols: 5, initialRows: 4)
        wrap.feed("ab中cd")
        XCTAssertEqual(wrap.snapshotLines(includeScrollback: false).map(\.plainText), ["ab中c", "d"])
        XCTAssertEqual(wrap.cursorRow, 1)
        XCTAssertEqual(wrap.cursorCol, 1)

        // Wide char does not split when only 1 column remains at right edge.
        let edge = AnsiScreenBuffer(initialCols: 4, initialRows: 4)
        edge.feed("abc中")
        XCTAssertEqual(edge.snapshotLines(includeScrollback: false).map(\.plainText), ["abc", "中"])
        XCTAssertEqual(edge.cursorRow, 1)
        XCTAssertEqual(edge.cursorCol, 2)

        // Emoji is width 2.
        let emoji = AnsiScreenBuffer(initialCols: 6, initialRows: 2)
        emoji.feed("🚀🚀🚀")
        XCTAssertEqual(emoji.snapshotLines().map(\.plainText), ["🚀🚀🚀"])

        // Overwriting left half or right half of a wide character cleans its partner cell.
        let overwriteLeft = AnsiScreenBuffer(initialCols: 8, initialRows: 2)
        overwriteLeft.feed("中文\r\u{001B}[2CX")
        XCTAssertEqual(overwriteLeft.snapshotLines().map(\.plainText), ["中X"])

        let overwriteRight = AnsiScreenBuffer(initialCols: 8, initialRows: 2)
        overwriteRight.feed("中文\r\u{001B}[3CX")
        XCTAssertEqual(overwriteRight.snapshotLines().map(\.plainText), ["中 X"])
    }

    func testDecckmAndCursorVisibilityModes() {
        let buf = AnsiScreenBuffer(initialCols: 20, initialRows: 4)
        XCTAssertFalse(buf.applicationCursorMode)
        XCTAssertTrue(buf.cursorVisible)

        buf.feed("\u{001B}[?1h")
        XCTAssertTrue(buf.applicationCursorMode)
        buf.feed("\u{001B}[?1l")
        XCTAssertFalse(buf.applicationCursorMode)

        buf.feed("\u{001B}[?25l")
        XCTAssertFalse(buf.cursorVisible)
        XCTAssertFalse(buf.applicationCursorMode)
        buf.feed("\u{001B}[?25h")
        XCTAssertTrue(buf.cursorVisible)
    }

    func testSgr256TruecolorAndBackgroundColors() {
        let buf = AnsiScreenBuffer(initialCols: 40, initialRows: 4)

        buf.feed("\u{001B}[1;38;5;196;48;2;10;20;30mX")
        var st = buf.currentStyle
        XCTAssertTrue(st.bold)
        XCTAssertEqual(st.fgColorIndex, 196)
        XCTAssertNil(st.fgRGB)
        XCTAssertNil(st.bgColorIndex)
        XCTAssertEqual(st.bgRGB, AnsiRGB(r: 10, g: 20, b: 30))
        XCTAssertEqual(buf.snapshotLines()[0].spans[0].style, st)

        buf.feed("\u{001B}[0;38;2;1;2;3;48;5;42mY")
        st = buf.currentStyle
        XCTAssertEqual(st.fgRGB, AnsiRGB(r: 1, g: 2, b: 3))
        XCTAssertNil(st.fgColorIndex)
        XCTAssertEqual(st.bgColorIndex, 42)
        XCTAssertNil(st.bgRGB)

        // 38;5;n in 0...15 also syncs legacy fgColorIndex for existing renderer.
        buf.feed("\u{001B}[38;5;9mZ")
        XCTAssertEqual(buf.currentStyle.fgColorIndex, 9)
        XCTAssertNil(buf.currentStyle.fgRGB)

        // Partial resets 39 / 49 only clear their own channel.
        buf.feed("\u{001B}[48;2;7;8;9m\u{001B}[39m")
        XCTAssertNil(buf.currentStyle.fgColorIndex)
        XCTAssertNil(buf.currentStyle.fgRGB)
        XCTAssertEqual(buf.currentStyle.bgRGB, AnsiRGB(r: 7, g: 8, b: 9))
        buf.feed("\u{001B}[49m")
        XCTAssertNil(buf.currentStyle.bgColorIndex)
        XCTAssertNil(buf.currentStyle.bgRGB)

        // Bright 16-color background & foreground and partial attribute resets.
        buf.feed("\u{001B}[91;104;3;4;7;2m")
        XCTAssertEqual(buf.currentStyle.fgColorIndex, 9)
        XCTAssertEqual(buf.currentStyle.bgColorIndex, 12)
        XCTAssertTrue(buf.currentStyle.italic)
        XCTAssertTrue(buf.currentStyle.underline)
        XCTAssertTrue(buf.currentStyle.inverse)
        XCTAssertTrue(buf.currentStyle.dim)

        buf.feed("\u{001B}[23;24m")
        XCTAssertFalse(buf.currentStyle.italic)
        XCTAssertFalse(buf.currentStyle.underline)
        XCTAssertTrue(buf.currentStyle.inverse)
        buf.feed("\u{001B}[27;22m")
        XCTAssertFalse(buf.currentStyle.inverse)
        XCTAssertFalse(buf.currentStyle.dim)
    }
}
