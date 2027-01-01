package io.github.xinghe98.skein

import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.BaselineShift
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.protocol.DiffFileStat
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.INLINE_LINKED_CACHE_MAX_ENTRIES
import io.github.xinghe98.skein.ui.components.INLINE_PLAIN_CACHE_MAX_ENTRIES
import io.github.xinghe98.skein.ui.components.MarkdownAlertKind
import io.github.xinghe98.skein.ui.components.MarkdownBlock
import io.github.xinghe98.skein.ui.components.MarkdownLinkContext
import io.github.xinghe98.skein.ui.components.MarkdownLinkTarget
import io.github.xinghe98.skein.ui.components.MarkdownParser
import io.github.xinghe98.skein.ui.components.TableColumnAlign
import io.github.xinghe98.skein.ui.components.buildInlineMarkdownAnnotated
import io.github.xinghe98.skein.ui.components.clearInlineMarkdownCache
import io.github.xinghe98.skein.ui.components.formatFileLinkDisplayLabel
import io.github.xinghe98.skein.ui.components.formatFingerprintGrouped
import io.github.xinghe98.skein.ui.components.highlightMarkdownCodeLine
import io.github.xinghe98.skein.ui.components.inlineMarkdownCacheSize
import io.github.xinghe98.skein.ui.components.parseMarkdownLinkTarget
import io.github.xinghe98.skein.ui.components.percentDecodeUtf8
import io.github.xinghe98.skein.ui.components.resolveInlineCodeFileLink
import io.github.xinghe98.skein.ui.components.stripMarkdownForPreview
import io.github.xinghe98.skein.ui.theme.SkeinChatTypography
import io.github.xinghe98.skein.ui.theme.markdownPaletteFor
import io.github.xinghe98.skein.ui.theme.skeinColorsFor
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class MarkdownRendererTest {
    private val darkColors = skeinColorsFor(SkeinThemeId.SKEIN_DARK)
    private val lightColors = skeinColorsFor(SkeinThemeId.SKEIN_LIGHT)

    @Test
    fun `parses headings bullets paragraphs and fenced diff blocks`() {
        val md = """
            ### Transport Pinning Complete

            Verified `VerifyConnection` with **Ed25519**:
            - Checked SHA-256 pin
            1. Started keepalive

            ```diff
            - old line
            + new line
            ```
        """.trimIndent()

        val blocks = MarkdownParser.parse(md)
        assertEquals(5, blocks.size)
        assertEquals(MarkdownBlock.Heading(3, "Transport Pinning Complete"), blocks[0])
        assertTrue(blocks[1] is MarkdownBlock.Paragraph)
        assertEquals(MarkdownBlock.BulletItem("•", "Checked SHA-256 pin"), blocks[2])
        assertEquals(MarkdownBlock.BulletItem("1.", "Started keepalive"), blocks[3])
        val code = blocks[4] as MarkdownBlock.CodeBlock
        assertEquals("diff", code.language)
        assertEquals(listOf("- old line", "+ new line"), code.lines)
    }

    @Test
    fun `stripMarkdownForPreview removes headings backticks bold and excess newlines`() {
        val raw = """
            ### Transport Pinning Complete
            Streaming calibration shards to `/data/ml/trainer/out/fp8.parquet` at **1.84 GB/s** on ARM64.
        """.trimIndent()

        assertEquals(
            "Transport Pinning Complete Streaming calibration shards to /data/ml/trainer/out/fp8.parquet at 1.84 GB/s on ARM64.",
            stripMarkdownForPreview(raw),
        )
    }

    @Test
    fun `formatFingerprintGrouped chunks sha256 hashes into 4-character monospace groups`() {
        assertEquals(
            "sha256: 8f43 4346 648f 6b96",
            formatFingerprintGrouped("sha256:8f434346648f6b96"),
        )
        assertEquals("-", formatFingerprintGrouped("   "))
    }

    @Test
    fun `reproduces user screenshot markdown with clean file links recursive bold code and nested indent`() {
        val screenshotMd = """
            15. **`[Mobile]` 细节交互与无障碍小瑕疵**
               - [ThreadTimelineScreen.kt](file:///C:/Users/mysta/Documents/skein/apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/ThreadTimelineScreen.kt#L1618) 的底部跳转按钮缺少无障碍描述
               - [ThreadTimelineScreen.kt](file:///C:/Users/mysta/Documents/skein/apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/ThreadTimelineScreen.kt#L2768-L2776) 与 `DiffReviewPane.kt:717-757` 的对比
        """.trimIndent()

        val diffStat = DiffFileStat(
            path = "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/ThreadTimelineScreen.kt",
            status = "M",
            additions = 42,
            deletions = 11,
        )
        val context = MarkdownLinkContext(
            worktreeRootPath = "C:\\Users\\mysta\\Documents\\skein",
            diffFiles = listOf(diffStat),
            worktreeFiles = listOf(
                diffStat.path,
                "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/review/DiffReviewPane.kt",
            ),
        )

        val blocks = MarkdownParser.parse(screenshotMd)
        assertEquals(3, blocks.size)

        val item0 = blocks[0] as MarkdownBlock.BulletItem
        assertEquals("15.", item0.marker)
        assertEquals(0, item0.indentLevel)

        val item1 = blocks[1] as MarkdownBlock.BulletItem
        assertEquals("•", item1.marker)
        assertEquals(1, item1.indentLevel)

        val item2 = blocks[2] as MarkdownBlock.BulletItem
        assertEquals("•", item2.marker)
        assertEquals(1, item2.indentLevel)

        // 1. Heading-like bold item with nested inline code `[Mobile]` renders ZERO literal backticks
        val darkMd = markdownPaletteFor(darkColors)
        val clicked0 = mutableListOf<MarkdownLinkTarget>()
        val ann0 = buildInlineMarkdownAnnotated(item0.text, darkColors, context, clicked0::add)
        assertEquals("[Mobile] 细节交互与无障碍小瑕疵", ann0.text)
        assertFalse(ann0.text.contains("`"))
        assertTrue(ann0.spanStyles.any { it.item.fontWeight == FontWeight.Bold })
        assertTrue(
            ann0.spanStyles.any {
                it.item.fontFamily == FontFamily.Monospace &&
                    it.item.color == darkMd.inlineCodeFg &&
                    it.item.background == darkMd.inlineCodeBg &&
                    it.item.fontSize == SkeinChatTypography.inlineCodeSize
            },
        )
        assertTrue("Inline `[Mobile]` should not become a clickable file link", clicked0.isEmpty())

        // 2. Indented bullet 1: file:///...#L1618 renders as ThreadTimelineScreen.kt:1618 with zero file:///
        val clicked1 = mutableListOf<MarkdownLinkTarget>()
        val ann1 = buildInlineMarkdownAnnotated(item1.text, darkColors, context, clicked1::add)
        assertFalse(ann1.text.contains("file:///"))
        assertTrue(ann1.text.startsWith("ThreadTimelineScreen.kt:1618 的底部跳转按钮"))
        val links1 = ann1.getLinkAnnotations(0, ann1.length)
        assertEquals(1, links1.size)
        val link1 = links1[0].item as LinkAnnotation.Clickable
        link1.linkInteractionListener?.onClick(link1)
        assertEquals(1, clicked1.size)
        val file1 = (clicked1[0] as MarkdownLinkTarget.FileLink).file
        assertEquals(1618, file1.lineStart)
        assertNull(file1.lineEnd)
        assertEquals(":1618", file1.lineSuffix)
        assertEquals(diffStat, file1.matchedDiffFile)
        assertEquals(diffStat.path, file1.relativePath)
        assertEquals("${diffStat.path}:1618", file1.copyTarget)
        assertEquals(diffStat.path, file1.attachPath)

        // 3. Indented bullet 2: #L2768-L2776 link AND inline-code `DiffReviewPane.kt:717-757` file ref
        val clicked2 = mutableListOf<MarkdownLinkTarget>()
        val ann2 = buildInlineMarkdownAnnotated(item2.text, darkColors, context, clicked2::add)
        assertFalse(ann2.text.contains("file:///"))
        assertFalse(ann2.text.contains("`"))
        assertEquals("ThreadTimelineScreen.kt:2768-2776 与 DiffReviewPane.kt:717-757 的对比", ann2.text)
        val links2 = ann2.getLinkAnnotations(0, ann2.length)
        assertEquals(2, links2.size)
        links2.forEach { range ->
            val clickable = range.item as LinkAnnotation.Clickable
            clickable.linkInteractionListener?.onClick(clickable)
        }
        assertEquals(2, clicked2.size)
        val rangeFile = (clicked2[0] as MarkdownLinkTarget.FileLink).file
        assertEquals(2768, rangeFile.lineStart)
        assertEquals(2776, rangeFile.lineEnd)
        assertEquals(":2768-2776", rangeFile.lineSuffix)

        val inlineCodeFile = (clicked2[1] as MarkdownLinkTarget.FileLink).file
        assertEquals("DiffReviewPane.kt", inlineCodeFile.fileName)
        assertEquals(717, inlineCodeFile.lineStart)
        assertEquals(757, inlineCodeFile.lineEnd)
        assertEquals(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/review/DiffReviewPane.kt",
            inlineCodeFile.matchedWorktreePath,
        )
        assertEquals(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/review/DiffReviewPane.kt:717-757",
            inlineCodeFile.copyTarget,
        )
    }

    @Test
    fun `parses nested lists plus bullets task lists headings h1 to h6 and continuation lines`() {
        val md = """
            # H1 Title #
            ## H2 Title
            #### H4 Title
            ###### H6 Title

            + Level 0 plus item
              - [ ] Level 1 unchecked task
                * [x] Level 2 checked task
                  with indented continuation
              - [X] Level 1 uppercase checked
        """.trimIndent()

        val blocks = MarkdownParser.parse(md)
        assertEquals(MarkdownBlock.Heading(1, "H1 Title"), blocks[0])
        assertEquals(MarkdownBlock.Heading(2, "H2 Title"), blocks[1])
        assertEquals(MarkdownBlock.Heading(4, "H4 Title"), blocks[2])
        assertEquals(MarkdownBlock.Heading(6, "H6 Title"), blocks[3])

        assertEquals(MarkdownBlock.BulletItem("•", "Level 0 plus item", indentLevel = 0, checked = null), blocks[4])
        assertEquals(MarkdownBlock.BulletItem("•", "Level 1 unchecked task", indentLevel = 1, checked = false), blocks[5])
        assertEquals(
            MarkdownBlock.BulletItem("•", "Level 2 checked task with indented continuation", indentLevel = 2, checked = true),
            blocks[6],
        )
        assertEquals(MarkdownBlock.BulletItem("•", "Level 1 uppercase checked", indentLevel = 1, checked = true), blocks[7])
    }

    @Test
    fun `parses blockquotes all five GitHub alerts horizontal rules GFM tables and extended fences`() {
        val md = """
            > Standard quote line
            > - Quoted bullet

            > [!NOTE]
            > Informational note

            > [!TIP]
            > Helpful tip

            > [!IMPORTANT]
            > Critical contract

            > [!WARNING]
            > Watch out

            > [!CAUTION]
            > Destructive operation

            ---

            ***

            | File | Lines | Status |
            | :--- | :---: | ---: |
            | `app.go` | 10–20 | OK |
            | a \| b | `x | y` | Done |

            ~~~kotlin
            val tilde = true
            ~~~

            ````markdown
            ```go
            fmt.Println("nested")
            ```
            ````
        """.trimIndent()

        val blocks = MarkdownParser.parse(md)
        val quote = blocks[0] as MarkdownBlock.Blockquote
        assertNull(quote.alertKind)
        assertEquals(2, quote.blocks.size)
        assertEquals(MarkdownBlock.Paragraph("Standard quote line"), quote.blocks[0])
        assertEquals(MarkdownBlock.BulletItem("•", "Quoted bullet"), quote.blocks[1])

        val expectedAlerts = listOf(
            MarkdownAlertKind.NOTE to "Informational note",
            MarkdownAlertKind.TIP to "Helpful tip",
            MarkdownAlertKind.IMPORTANT to "Critical contract",
            MarkdownAlertKind.WARNING to "Watch out",
            MarkdownAlertKind.CAUTION to "Destructive operation",
        )
        expectedAlerts.forEachIndexed { offset, (kind, text) ->
            val alert = blocks[1 + offset] as MarkdownBlock.Blockquote
            assertEquals(kind, alert.alertKind)
            assertEquals(listOf(MarkdownBlock.Paragraph(text)), alert.blocks)
        }

        assertEquals(MarkdownBlock.HorizontalRule, blocks[6])
        assertEquals(MarkdownBlock.HorizontalRule, blocks[7])

        val table = blocks[8] as MarkdownBlock.Table
        assertEquals(listOf("File", "Lines", "Status"), table.headers)
        assertEquals(
            listOf(TableColumnAlign.START, TableColumnAlign.CENTER, TableColumnAlign.END),
            table.alignments,
        )
        assertEquals(2, table.rows.size)
        assertEquals(listOf("`app.go`", "10–20", "OK"), table.rows[0])
        assertEquals(listOf("a | b", "`x | y`", "Done"), table.rows[1])

        val tildeFence = blocks[9] as MarkdownBlock.CodeBlock
        assertEquals("kotlin", tildeFence.language)
        assertEquals(listOf("val tilde = true"), tildeFence.lines)

        val fourTickFence = blocks[10] as MarkdownBlock.CodeBlock
        assertEquals("markdown", fourTickFence.language)
        assertEquals(listOf("```go", """fmt.Println("nested")""", "```"), fourTickFence.lines)
    }

    @Test
    fun `parses recursive inline formatting escapes balanced parens autolinks and snake_case guard`() {
        val clicked = mutableListOf<MarkdownLinkTarget>()
        val input = buildString {
            append("***both*** ")
            append("~~old~~ ")
            append("my_snake_case_name and _real italic_ ")
            append("""\*escaped\* `)not code` """)
            append("[Kotlin](https://en.wikipedia.org/wiki/Kotlin_(programming_language) \"Wiki\") ")
            append("<mailto:dev@example.com> ")
            append("<skein://session/s1?host=h1> ")
            append("请看 https://example.com/docs。后续")
        }

        val ann = buildInlineMarkdownAnnotated(input, lightColors, MarkdownLinkContext.Empty, clicked::add)
        assertTrue(ann.text.contains("both"))
        assertTrue(ann.text.contains("old"))
        assertTrue(ann.text.contains("my_snake_case_name and real italic"))
        assertTrue(ann.text.contains("*escaped*"))
        assertTrue(ann.text.contains("Kotlin"))
        assertTrue(ann.text.contains("dev@example.com"))
        assertTrue(ann.text.contains("skein://session/s1?host=h1"))
        assertTrue(ann.text.contains("请看 https://example.com/docs。后续"))

        // Verify snake_case was NOT italicized while _real italic_ WAS italicized
        val snakeStart = ann.text.indexOf("my_snake_case_name")
        val snakeEnd = snakeStart + "my_snake_case_name".length
        assertFalse(
            "snake_case should never be italicized",
            ann.spanStyles.any { it.item.fontStyle == FontStyle.Italic && it.start >= snakeStart && it.end <= snakeEnd },
        )
        val italicStart = ann.text.indexOf("real italic")
        assertTrue(
            ann.spanStyles.any { it.item.fontStyle == FontStyle.Italic && it.start <= italicStart && it.end >= italicStart + 11 },
        )
        assertTrue(ann.spanStyles.any { it.item.textDecoration == TextDecoration.LineThrough })

        // Trigger all links and verify exact destinations (balanced parens, mailto, deep link, bare URL trimmed before CJK punct)
        val links = ann.getLinkAnnotations(0, ann.length)
        assertEquals(4, links.size)
        links.forEach { range ->
            val clickable = range.item as LinkAnnotation.Clickable
            clickable.linkInteractionListener?.onClick(clickable)
        }
        assertEquals(
            listOf(
                MarkdownLinkTarget.WebUrl("https://en.wikipedia.org/wiki/Kotlin_(programming_language)"),
                MarkdownLinkTarget.WebUrl("mailto:dev@example.com"),
                MarkdownLinkTarget.DeepLink("skein://session/s1?host=h1"),
                MarkdownLinkTarget.WebUrl("https://example.com/docs"),
            ),
            clicked,
        )
    }

    @Test
    fun `decodes percent-encoded CJK file paths and validates inline-code file guards`() {
        assertEquals("测试 文件 100% done", percentDecodeUtf8("%E6%B5%8B%E8%AF%95%20%E6%96%87%E4%BB%B6%20100%25%20done"))
        assertEquals("100% raw %ZZ", percentDecodeUtf8("100% raw %ZZ"))

        val target = parseMarkdownLinkTarget(
            "file://localhost/Users/dev/%E6%B5%8B%E8%AF%95%20%E6%96%87%E4%BB%B6.kt#L12C4",
            MarkdownLinkContext(worktreeRootPath = "/Users/dev"),
        ) as MarkdownLinkTarget.FileLink
        assertEquals("/Users/dev/测试 文件.kt", target.file.decodedPath)
        assertEquals("测试 文件.kt", target.file.relativePath)
        assertEquals("测试 文件.kt", target.file.fileName)
        assertEquals(12, target.file.lineStart)
        assertEquals(4, target.file.column)
        assertEquals("测试 文件.kt:12", formatFileLinkDisplayLabel("", target.file))
        assertEquals("查看这里", formatFileLinkDisplayLabel("查看这里", target.file))
        assertEquals("测试 文件.kt:12", formatFileLinkDisplayLabel("file:///Users/dev/x.kt", target.file))

        // Positive inline-code file refs
        assertNotNull(resolveInlineCodeFileLink("DiffReviewPane.kt:717-757"))
        assertNotNull(resolveInlineCodeFileLink("apps/desktop/internal/gui/app.go"))
        val winPath = resolveInlineCodeFileLink("C:/Users/mysta/Documents/skein/app.go:42:8")
        assertNotNull(winPath)
        assertEquals("C:/Users/mysta/Documents/skein/app.go", winPath!!.decodedPath)
        assertEquals(42, winPath.lineStart)
        assertEquals(8, winPath.column)

        // Strict negative guards
        val nonFiles = listOf(
            "colors.accent",
            "v1.2.3",
            "126dp vs 156dp",
            "skeinInsetGroupBorder",
            "@ThreadTimelineScreen.kt",
            "/plan",
            "-flag",
            "https://example.com/a.kt",
            "skein://session/1",
            "[Mobile]",
            "foo.bar()",
            "line1\nline2",
        )
        nonFiles.forEach { sample ->
            assertNull("Expected '$sample' to NOT resolve as a file link", resolveInlineCodeFileLink(sample))
        }
    }

    @Test
    fun `stripMarkdownForPreview handles file links balanced parens strikethrough tables and alerts`() {
        val raw = """
            > [!NOTE]
            > Updated [ThreadTimelineScreen.kt](file:///C:/Users/mysta/Documents/skein/ThreadTimelineScreen.kt#L1618) and [Kotlin](https://en.wikipedia.org/wiki/Kotlin_(programming_language)).
            - [x] ~~Legacy parser~~ replaced with ![badge](https://example.com/ok.png)

            | Col A | Col B |
            | --- | ---: |
            | `foo` | **bar** |

            ~~~go
            return nil
            ~~~
        """.trimIndent()

        val preview = stripMarkdownForPreview(raw)
        assertFalse(preview.contains("file:///"))
        assertFalse(preview.contains("[!NOTE]"))
        assertFalse(preview.contains("---"))
        assertFalse(preview.contains("~~"))
        assertFalse(preview.contains("~~~"))
        assertTrue(preview.contains("Updated ThreadTimelineScreen.kt and Kotlin."))
        assertTrue(preview.contains("Legacy parser replaced with badge"))
        assertTrue(preview.contains("Col A Col B foo bar"))
    }

    @Test
    fun `parses fenced code block titles across attribute and colon syntaxes`() {
        val md = """
            ```go title="router.go"
            package router
            ```

            ```ts title='src/app.ts'
            export const ok = true
            ```

            ```ts:src/app.ts
            export const colon = true
            ```

            ```toml filename="Cargo.toml"
            name = "skein"
            ```

            ```filename="Cargo.toml"
            version = "0.1.0"
            ```

            ```go file="internal/daemon/peer.go"
            func dial() {}
            ```

            ```diff:apps/mobile/MarkdownRenderer.kt
            - old
            + new
            ```

            ```kotlin
            val plain = 1
            ```

            ```
            unlabeled
            ```
        """.trimIndent()

        val blocks = MarkdownParser.parse(md)
        assertEquals(9, blocks.size)

        val b0 = blocks[0] as MarkdownBlock.CodeBlock
        assertEquals("go", b0.language)
        assertEquals("router.go", b0.title)
        assertEquals(listOf("package router"), b0.lines)

        val b1 = blocks[1] as MarkdownBlock.CodeBlock
        assertEquals("ts", b1.language)
        assertEquals("src/app.ts", b1.title)

        val b2 = blocks[2] as MarkdownBlock.CodeBlock
        assertEquals("ts", b2.language)
        assertEquals("src/app.ts", b2.title)

        val b3 = blocks[3] as MarkdownBlock.CodeBlock
        assertEquals("toml", b3.language)
        assertEquals("Cargo.toml", b3.title)

        val b4 = blocks[4] as MarkdownBlock.CodeBlock
        assertEquals("", b4.language)
        assertEquals("Cargo.toml", b4.title)

        val b5 = blocks[5] as MarkdownBlock.CodeBlock
        assertEquals("go", b5.language)
        assertEquals("internal/daemon/peer.go", b5.title)

        val b6 = blocks[6] as MarkdownBlock.CodeBlock
        assertEquals("diff", b6.language)
        assertEquals("apps/mobile/MarkdownRenderer.kt", b6.title)
        assertEquals(listOf("- old", "+ new"), b6.lines)

        val b7 = blocks[7] as MarkdownBlock.CodeBlock
        assertEquals("kotlin", b7.language)
        assertEquals("", b7.title)

        val b8 = blocks[8] as MarkdownBlock.CodeBlock
        assertEquals("", b8.language)
        assertEquals("", b8.title)
        assertEquals(listOf("unlabeled"), b8.lines)

        val preview = stripMarkdownForPreview("```go title=\"router.go\"\npackage router\n```")
        assertEquals("package router", preview)
    }

    @Test
    fun `styles bold and compact inline code with balanced Skein Markdown tokens`() {
        val boldAnn = buildInlineMarkdownAnnotated("**strong** and ***both***", lightColors)
        assertTrue(boldAnn.spanStyles.any { it.item.fontWeight == FontWeight.Bold && it.item.fontStyle == null })
        assertTrue(boldAnn.spanStyles.any { it.item.fontWeight == FontWeight.Bold && it.item.fontStyle == FontStyle.Italic })

        val lightMd = markdownPaletteFor(lightColors)
        val proseCodeAnn = buildInlineMarkdownAnnotated("Use `skein` here", lightColors)
        assertTrue(
            proseCodeAnn.spanStyles.any {
                it.item.fontFamily == FontFamily.Monospace &&
                    it.item.color == lightMd.inlineCodeFg &&
                    it.item.background == lightMd.inlineCodeBg
            },
        )

        val compactAnn = buildInlineMarkdownAnnotated(
            input = "Use `skein` here",
            colors = lightColors,
            baseTextColor = lightColors.textMuted,
            inlineCodeFontSize = 11.sp,
        )
        assertTrue(
            compactAnn.spanStyles.any {
                it.item.fontFamily == FontFamily.Monospace &&
                    it.item.fontSize == 11.sp &&
                    it.item.color == lightColors.textMuted &&
                    it.item.background == lightColors.accent.copy(alpha = 0.06f)
            },
        )

        val darkCompactAnn = buildInlineMarkdownAnnotated(
            input = "Use `skein` here",
            colors = darkColors,
            baseTextColor = darkColors.textMuted,
            inlineCodeFontSize = 11.sp,
        )
        assertTrue(
            darkCompactAnn.spanStyles.any {
                it.item.fontFamily == FontFamily.Monospace &&
                    it.item.fontSize == 11.sp &&
                    it.item.color == darkColors.textMuted &&
                    it.item.background == darkColors.accent.copy(alpha = 0.08f)
            },
        )
    }

    @Test
    fun `MarkdownParser LRU cache returns consistent blocks and enforces upper bound`() {
        MarkdownParser.clearParseCache()
        val sample = """
            ## Cache Verification

            - First bullet with **bold**
            - Second bullet with `code`
        """.trimIndent()

        val first = MarkdownParser.parse(sample)
        val second = MarkdownParser.parse(sample)
        assertEquals(first, second)
        assertEquals(1, MarkdownParser.parseCacheSize())

        val overflowCount = MarkdownParser.PARSE_CACHE_MAX_ENTRIES + 40
        for (i in 0 until overflowCount) {
            val md = "### Heading $i\n\nParagraph content for item **$i**."
            val parsed = MarkdownParser.parse(md)
            assertEquals(2, parsed.size)
            assertEquals(MarkdownBlock.Heading(3, "Heading $i"), parsed[0])
        }
        assertEquals(MarkdownParser.PARSE_CACHE_MAX_ENTRIES, MarkdownParser.parseCacheSize())
        // Re-parsing an evicted entry still produces identical blocks cleanly
        assertEquals(first, MarkdownParser.parse(sample))
        assertEquals(MarkdownParser.PARSE_CACHE_MAX_ENTRIES, MarkdownParser.parseCacheSize())
    }

    @Test
    fun `inline markdown LRU cache stays bounded and isolates per-caller link click handlers`() {
        clearInlineMarkdownCache()
        val samplePlain = "Status: **ready** with `build_ok` token"
        val plainA = buildInlineMarkdownAnnotated(samplePlain, darkColors)
        val plainB = buildInlineMarkdownAnnotated(samplePlain, darkColors)
        assertEquals(plainA, plainB)
        assertEquals(1, inlineMarkdownCacheSize())

        for (i in 0 until INLINE_PLAIN_CACHE_MAX_ENTRIES + 30) {
            val ann = buildInlineMarkdownAnnotated("Item **$i** with `code_$i`", darkColors)
            assertEquals("Item $i with code_$i", ann.text)
        }
        assertEquals(INLINE_PLAIN_CACHE_MAX_ENTRIES, inlineMarkdownCacheSize())

        // Link-bearing inline markdown must never bleed stale onLinkClick handlers across callers
        val clickedA = mutableListOf<MarkdownLinkTarget>()
        val clickedB = mutableListOf<MarkdownLinkTarget>()
        val linkedText = "See [Skein Docs](https://example.com/skein) for details"
        val annA = buildInlineMarkdownAnnotated(linkedText, darkColors, onLinkClick = clickedA::add)
        val annB = buildInlineMarkdownAnnotated(linkedText, darkColors, onLinkClick = clickedB::add)

        val linkA = annA.getLinkAnnotations(0, annA.length).single().item as LinkAnnotation.Clickable
        val linkB = annB.getLinkAnnotations(0, annB.length).single().item as LinkAnnotation.Clickable
        linkA.linkInteractionListener?.onClick(linkA)
        linkB.linkInteractionListener?.onClick(linkB)

        assertEquals(listOf(MarkdownLinkTarget.WebUrl("https://example.com/skein")), clickedA)
        assertEquals(listOf(MarkdownLinkTarget.WebUrl("https://example.com/skein")), clickedB)

        for (i in 0 until INLINE_LINKED_CACHE_MAX_ENTRIES + 20) {
            buildInlineMarkdownAnnotated("Link [$i](https://example.com/$i)", darkColors)
        }
        assertTrue(
            "Inline markdown cache must stay bounded at plain + linked capacities",
            inlineMarkdownCacheSize() <= INLINE_PLAIN_CACHE_MAX_ENTRIES + INLINE_LINKED_CACHE_MAX_ENTRIES,
        )
    }

    @Test
    fun `parser handles setext guard fence indents comments refs details headings frontmatter blockquotes and tables`() {
        // Single '-' must not flash Setext H2
        val dashSingle = MarkdownParser.parse("Paragraph line\n-")
        assertTrue(dashSingle.none { it is MarkdownBlock.Heading && it.level == 2 })
        val dashDouble = MarkdownParser.parse("Title Two\n--")
        assertEquals(MarkdownBlock.Heading(2, "Title Two"), dashDouble.first())

        // 4-space indented closing fence is literal code
        val fenceMd = "```\nline1\n    ```\nline2\n```"
        val code = MarkdownParser.parse(fenceMd).filterIsInstance<MarkdownBlock.CodeBlock>().single()
        assertEquals(listOf("line1", "    ```", "line2"), code.lines)

        // HTML comment inside a blockquote fence must be preserved
        val commentMd = "> ```html\n> <!-- keep -->\n> <div>ok</div>\n> ```\n\nAfter"
        val commentBlocks = MarkdownParser.parse(commentMd)
        val quote = commentBlocks.first() as MarkdownBlock.Blockquote
        val quoteCode = quote.blocks.filterIsInstance<MarkdownBlock.CodeBlock>().single()
        assertTrue(quoteCode.lines.any { it.contains("<!-- keep -->") })
        assertEquals(MarkdownBlock.Paragraph("After"), commentBlocks.last())

        // Reference definition cannot interrupt a paragraph; 2-line definition works after blank
        val refNoInterrupt = MarkdownParser.parse("Hello\n[id]: https://example.com")
        assertTrue(refNoInterrupt.none { it is MarkdownBlock.Heading })
        val refBlocks = MarkdownParser.parse("See [docs].\n\n[docs]:\n  https://example.com")
        val refPara = refBlocks.filterIsInstance<MarkdownBlock.Paragraph>().single()
        val clicked = mutableListOf<MarkdownLinkTarget>()
        val ann = buildInlineMarkdownAnnotated(refPara.text, darkColors, MarkdownLinkContext.Empty, clicked::add)
        val link = ann.getLinkAnnotations(0, ann.length).single().item as LinkAnnotation.Clickable
        link.linkInteractionListener?.onClick(link)
        assertEquals(listOf(MarkdownLinkTarget.WebUrl("https://example.com")), clicked)

        // Tilde fence info may contain backticks in title
        val tildeMd = "~~~markdown title=\"use `foo`\"\nbody\n~~~"
        val tilde = MarkdownParser.parse(tildeMd).filterIsInstance<MarkdownBlock.CodeBlock>().single()
        assertEquals("markdown", tilde.language)
        assertEquals("use `foo`", tilde.title)

        // Table preserves intentional empty first cell on indented row, breaks on '>'
        val tableMd = "| h1 | h2 | h3 |\n| --- | --- | --- |\n   | col2 | col3\n> quote after"
        val parsedTable = MarkdownParser.parse(tableMd)
        val table = parsedTable.first() as MarkdownBlock.Table
        assertEquals(listOf("h1", "h2", "h3"), table.headers)
        assertEquals(listOf(listOf("", "col2", "col3")), table.rows)
        assertEquals(MarkdownBlock.Paragraph("quote after"), (parsedTable[1] as MarkdownBlock.Blockquote).blocks.single())

        // Blockquote lazy continuation and alert custom title
        val quoteMd = "> First line\ncontinued lazy\n\nAfter"
        val quoteLazy = MarkdownParser.parse(quoteMd)
        assertEquals(MarkdownBlock.Paragraph("First line continued lazy"), (quoteLazy[0] as MarkdownBlock.Blockquote).blocks.single())
        assertEquals(MarkdownBlock.Paragraph("After"), quoteLazy[1])

        val alertCustom = MarkdownParser.parse("> [!NOTE] Custom Title\n> Body text").single() as MarkdownBlock.Blockquote
        assertEquals(MarkdownAlertKind.NOTE, alertCustom.alertKind)
        assertEquals("Custom Title", alertCustom.alertTitle)
        assertEquals(listOf(MarkdownBlock.Paragraph("Body text")), alertCustom.blocks)

        // Empty ATX headings and hash-only closing headings; 'C#' preserved
        val headings = MarkdownParser.parse("#\n\n## \n\n### ###\n\n# C#").filterIsInstance<MarkdownBlock.Heading>()
        assertEquals(listOf(1, 2, 3, 1), headings.map { it.level })
        assertEquals(listOf("", "", "", "C#"), headings.map { it.text })

        // YAML frontmatter stripped completely
        val fm = MarkdownParser.parse("---\nname: demo\ndescription: test\n---\n# Hello")
        assertEquals(listOf(MarkdownBlock.Heading(1, "Hello")), fm)

        // Details: open attribute word boundary, summary attributes, nested details, default summary, fenced close skip
        val nested = MarkdownParser.parse(
            "<details open><summary class=\"x\">Outer</summary>\n<details>\n<summary>Inner</summary>\nBody\n</details>\n</details>",
        ).single() as MarkdownBlock.Details
        assertTrue(nested.openByDefault)
        assertEquals("Outer", nested.summary)
        val inner = nested.blocks.filterIsInstance<MarkdownBlock.Details>().single()
        assertEquals("Inner", inner.summary)

        val dataOpen = MarkdownParser.parse("<details data-open=\"true\"><summary>X</summary>\nY\n</details>").single() as MarkdownBlock.Details
        assertFalse(dataOpen.openByDefault)

        val defaultSummary = MarkdownParser.parse("<details>\nBody only\n</details>").single() as MarkdownBlock.Details
        assertEquals("", defaultSummary.summary)

        val fencedClose = MarkdownParser.parse(
            "<details>\n<summary>S</summary>\n```\n</details>\n```\nBody inside\n</details>",
        ).single() as MarkdownBlock.Details
        assertTrue(fencedClose.blocks.any { it is MarkdownBlock.CodeBlock })
        assertTrue(fencedClose.blocks.any { it is MarkdownBlock.Paragraph && it.text.contains("Body inside") })
    }

    @Test
    fun `list parser supports six levels ordered tasks empty items auto increment lazy and multi paragraph indent`() {
        val nested = MarkdownParser.parse(
            "- L0\n  - L1\n    - L2\n      - L3\n        - L4\n          - L5",
        ).filterIsInstance<MarkdownBlock.BulletItem>()
        assertEquals(listOf(0, 1, 2, 3, 4, 5), nested.map { it.indentLevel })
        assertEquals(listOf("L0", "L1", "L2", "L3", "L4", "L5"), nested.map { it.text })

        val ordered = MarkdownParser.parse("1.\n1.\n1.").filterIsInstance<MarkdownBlock.BulletItem>()
        assertEquals(listOf("1.", "2.", "3."), ordered.map { it.marker })
        assertEquals(listOf("", "", ""), ordered.map { it.text })

        val orderedTask = MarkdownParser.parse("1. [ ] todo\n2. [x] done").filterIsInstance<MarkdownBlock.BulletItem>()
        assertEquals(listOf(false, true), orderedTask.map { it.checked })
        assertEquals(listOf("todo", "done"), orderedTask.map { it.text })

        val lazy = MarkdownParser.parse("- first line\nlazy continuation")
        val lazyItem = lazy.single() as MarkdownBlock.BulletItem
        assertEquals("first line lazy continuation", lazyItem.text)

        val multiPara = MarkdownParser.parse("- Para 1\n\n  Para 2").filterIsInstance<MarkdownBlock.Paragraph>()
        assertEquals(1, multiPara.size)
        assertEquals("Para 2", multiPara.single().text)
        assertTrue(multiPara.single().indentLevel > 0)
    }

    @Test
    fun `inline parser enforces flanking math html entities html tags anchors and formatted file link suffix`() {
        val colors = darkColors
        val md = markdownPaletteFor(colors)

        val flank = buildInlineMarkdownAnnotated("修改了*.kt和*.go文件", colors, bypassCache = true)
        assertEquals("修改了*.kt和*.go文件", flank.text)
        assertTrue(flank.spanStyles.none { it.item.fontStyle == FontStyle.Italic })

        val flank2 = buildInlineMarkdownAnnotated("a*“斜体”*b", colors, bypassCache = true)
        assertEquals("a*“斜体”*b", flank2.text)
        assertTrue(flank2.spanStyles.none { it.item.fontStyle == FontStyle.Italic })

        val nested = buildInlineMarkdownAnnotated("**outer *inner* outer**", colors, bypassCache = true)
        assertEquals("outer inner outer", nested.text)
        assertTrue(nested.spanStyles.any { it.item.fontWeight == FontWeight.Bold })
        assertTrue(nested.spanStyles.any { it.item.fontStyle == FontStyle.Italic })

        val tripleTilde = buildInlineMarkdownAnnotated("~~~x~~~", colors, bypassCache = true)
        assertEquals("~~~x~~~", tripleTilde.text)
        assertTrue(tripleTilde.spanStyles.none { it.item.textDecoration == TextDecoration.LineThrough })

        val shellInput = "\$HOME/\$USER and \${a}/\${b} and \$FOO=\$BAR"
        val shell = buildInlineMarkdownAnnotated(shellInput, colors, bypassCache = true)
        assertEquals(shellInput, shell.text)
        assertTrue(shell.spanStyles.none { it.item.fontFamily == FontFamily.Monospace })

        val mathOk = buildInlineMarkdownAnnotated("Inline \$a_b + c_d\$ ok", colors, bypassCache = true)
        assertEquals("Inline a_b + c_d ok", mathOk.text)
        assertTrue(mathOk.spanStyles.any { it.item.fontFamily == FontFamily.Monospace })

        val multiMath = buildInlineMarkdownAnnotated("Value \$\$ a + b\n + c \$\$ end", colors, bypassCache = true)
        assertTrue(multiMath.text.contains("a + b"))
        assertTrue(multiMath.text.contains("+ c"))
        assertFalse(multiMath.text.contains("$$"))

        val clicked = mutableListOf<MarkdownLinkTarget>()
        val linkAnn = buildInlineMarkdownAnnotated(
            "Go [docs](https://a.example/?a=1&amp;b=2)",
            colors,
            MarkdownLinkContext.Empty,
            clicked::add,
            bypassCache = true,
        )
        val clickable = linkAnn.getLinkAnnotations(0, linkAnn.length).single().item as LinkAnnotation.Clickable
        clickable.linkInteractionListener?.onClick(clickable)
        assertEquals(listOf(MarkdownLinkTarget.WebUrl("https://a.example/?a=1&b=2")), clicked)
        assertEquals(md.linkFg, clickable.styles?.style?.color)

        val anchorClicks = mutableListOf<MarkdownLinkTarget>()
        val anchorAnn = buildInlineMarkdownAnnotated(
            "See [Section](#my-section)",
            colors,
            MarkdownLinkContext.Empty,
            anchorClicks::add,
            bypassCache = true,
        )
        val anchorClickable = anchorAnn.getLinkAnnotations(0, anchorAnn.length).single().item as LinkAnnotation.Clickable
        anchorClickable.linkInteractionListener?.onClick(anchorClickable)
        assertEquals(listOf(MarkdownLinkTarget.AnchorLink("my-section")), anchorClicks)

        val htmlAnn = buildInlineMarkdownAnnotated(
            "Hello <b>bold</b> <i>it</i> <code>`raw`</code> <kbd>K</kbd> <s>gone</s> <u>under</u> <mark>hi</mark> <sup>2</sup> <sub>1</sub><br/>next State<S> ok",
            colors,
            bypassCache = true,
        )
        assertFalse(htmlAnn.text.contains("<b>"))
        assertTrue(htmlAnn.text.contains("Hello bold it `raw` K gone under hi 2 1"))
        assertTrue(htmlAnn.text.contains("next State<S> ok"))
        assertTrue(htmlAnn.spanStyles.any { it.item.fontWeight == FontWeight.Bold })
        assertTrue(htmlAnn.spanStyles.any { it.item.fontStyle == FontStyle.Italic })
        assertTrue(htmlAnn.spanStyles.any { it.item.fontFamily == FontFamily.Monospace })
        assertTrue(htmlAnn.spanStyles.any { it.item.textDecoration == TextDecoration.LineThrough })
        assertTrue(htmlAnn.spanStyles.any { it.item.textDecoration == TextDecoration.Underline })
        assertTrue(htmlAnn.spanStyles.any { it.item.baselineShift == BaselineShift.Superscript })

        val fileAnn = buildInlineMarkdownAnnotated("[**App.kt**](file:///repo/App.kt#L42)", colors, bypassCache = true)
        assertEquals("App.kt:42", fileAnn.text)

        val ent = buildInlineMarkdownAnnotated(
            "&ldquo;hi&rdquo; &ndash; &hellip; &rarr; &le; &ge; &ne; &plusmn; &trade;",
            colors,
            bypassCache = true,
        )
        assertEquals("\u201Chi\u201D – … → ≤ ≥ ≠ ± ™", ent.text)
    }

    @Test
    fun `highlightMarkdownCodeLine tokenizes Go Kotlin Python JSON SQL and leaves plain text unstyled`() {
        val palette = markdownPaletteFor(darkColors)

        fun assertTokenStyle(
            ann: androidx.compose.ui.text.AnnotatedString,
            token: String,
            expectedColor: androidx.compose.ui.graphics.Color,
            expectedItalic: Boolean = false,
        ) {
            val start = ann.text.indexOf(token)
            assertTrue("Expected token '$token' in '${ann.text}'", start >= 0)
            val end = start + token.length
            val match = ann.spanStyles.firstOrNull { it.start == start && it.end == end }
            assertNotNull("Expected span for '$token' [$start..$end] in '${ann.text}'", match)
            assertEquals("Color mismatch for '$token'", expectedColor, match!!.item.color)
            if (expectedItalic) {
                assertEquals("Expected italic style for '$token'", FontStyle.Italic, match.item.fontStyle)
            }
        }

        // 1. Go: keywords, primitive types, function calls, numbers, string containing `//`, and trailing comment
        val goLine = """func Dial(url string) error { return fmt.Println("https://skein.dev//ok", 42) // connect }"""
        val goAnn = highlightMarkdownCodeLine(goLine, "go", palette)
        assertEquals(goLine, goAnn.text)
        assertTokenStyle(goAnn, "func", palette.syntaxKeyword)
        assertTokenStyle(goAnn, "Dial", palette.syntaxFunction)
        assertTokenStyle(goAnn, "string", palette.syntaxType)
        assertTokenStyle(goAnn, "error", palette.syntaxType)
        assertTokenStyle(goAnn, "return", palette.syntaxKeyword)
        assertTokenStyle(goAnn, "Println", palette.syntaxFunction)
        assertTokenStyle(goAnn, "\"https://skein.dev//ok\"", palette.syntaxString)
        assertTokenStyle(goAnn, "42", palette.syntaxNumber)
        assertTokenStyle(goAnn, "// connect }", palette.syntaxComment)

        // 2. Kotlin: `if (` stays keyword, PascalCase type, number, boolean, function call, and comment
        val ktLine = """val count: Int = 100; if (ready == true) render(UserCard) // items"""
        val ktAnn = highlightMarkdownCodeLine(ktLine, "kotlin", palette)
        assertEquals(ktLine, ktAnn.text)
        assertTokenStyle(ktAnn, "val", palette.syntaxKeyword)
        assertTokenStyle(ktAnn, "Int", palette.syntaxType)
        assertTokenStyle(ktAnn, "100", palette.syntaxNumber)
        assertTokenStyle(ktAnn, "if", palette.syntaxKeyword)
        assertTokenStyle(ktAnn, "true", palette.syntaxNumber)
        assertTokenStyle(ktAnn, "render", palette.syntaxFunction)
        assertTokenStyle(ktAnn, "UserCard", palette.syntaxType)
        assertTokenStyle(ktAnn, "// items", palette.syntaxComment)

        // 3. Python: `#` inside single-quoted string is NOT treated as a comment; trailing `#` is upright comment
        val pyLine = """def fetch(url: str = 'https://a.b#frag') -> None: # load"""
        val pyAnn = highlightMarkdownCodeLine(pyLine, "python", palette)
        assertEquals(pyLine, pyAnn.text)
        assertTokenStyle(pyAnn, "def", palette.syntaxKeyword)
        assertTokenStyle(pyAnn, "fetch", palette.syntaxFunction)
        assertTokenStyle(pyAnn, "str", palette.syntaxType)
        assertTokenStyle(pyAnn, "'https://a.b#frag'", palette.syntaxString)
        assertTokenStyle(pyAnn, "None", palette.syntaxNumber)
        assertTokenStyle(pyAnn, "# load", palette.syntaxComment)

        // 4. JSON: keys vs string values (with `//` inside value), numbers, booleans, null
        val jsonLine = """{"host": "https://api.skein.dev//v1", "port": 8080, "tls": true, "proxy": null}"""
        val jsonAnn = highlightMarkdownCodeLine(jsonLine, "json", palette)
        assertEquals(jsonLine, jsonAnn.text)
        assertTokenStyle(jsonAnn, "\"host\"", palette.syntaxFunction)
        assertTokenStyle(jsonAnn, "\"https://api.skein.dev//v1\"", palette.syntaxString)
        assertTokenStyle(jsonAnn, "\"port\"", palette.syntaxFunction)
        assertTokenStyle(jsonAnn, "8080", palette.syntaxNumber)
        assertTokenStyle(jsonAnn, "true", palette.syntaxNumber)
        assertTokenStyle(jsonAnn, "null", palette.syntaxNumber)

        // 5. SQL: case-insensitive keywords + `--` comment
        val sqlLine = "SELECT id FROM sessions WHERE active = true -- live rows"
        val sqlAnn = highlightMarkdownCodeLine(sqlLine, "sql", palette)
        assertEquals(sqlLine, sqlAnn.text)
        assertTokenStyle(sqlAnn, "SELECT", palette.syntaxKeyword)
        assertTokenStyle(sqlAnn, "FROM", palette.syntaxKeyword)
        assertTokenStyle(sqlAnn, "WHERE", palette.syntaxKeyword)
        assertTokenStyle(sqlAnn, "true", palette.syntaxNumber)
        assertTokenStyle(sqlAnn, "-- live rows", palette.syntaxComment)

        // 6. Plain text / unlabeled code blocks stay completely unstyled (no false keyword/comment hits)
        val plainLine = """func return "https://example.com" // plain prose 42"""
        val unlabeledAnn = highlightMarkdownCodeLine(plainLine, "", palette)
        assertEquals(plainLine, unlabeledAnn.text)
        assertTrue("Unlabeled code lines should carry no syntax spans", unlabeledAnn.spanStyles.isEmpty())

        val textAnn = highlightMarkdownCodeLine(plainLine, "text", palette)
        assertEquals(plainLine, textAnn.text)
        assertTrue("Plain text code lines should carry no syntax spans", textAnn.spanStyles.isEmpty())
    }
}
