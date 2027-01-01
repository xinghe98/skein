package io.github.xinghe98.skein

import androidx.compose.ui.text.font.FontWeight
import io.github.xinghe98.skein.bridge.LocalProtocolRules
import io.github.xinghe98.skein.protocol.MarkdownTableDto
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.BoundedLruCache
import io.github.xinghe98.skein.ui.components.CODE_LINE_DISPLAY_MAX_CHARS
import io.github.xinghe98.skein.ui.components.LARGE_MARKDOWN_SLICE_THRESHOLD_CHARS
import io.github.xinghe98.skein.ui.components.MAX_INLINE_SCAN_BUDGET_CHARS
import io.github.xinghe98.skein.ui.components.MarkdownBlock
import io.github.xinghe98.skein.ui.components.MarkdownLinkContext
import io.github.xinghe98.skein.ui.components.MarkdownLinkTarget
import io.github.xinghe98.skein.ui.components.MarkdownParser
import io.github.xinghe98.skein.ui.components.InlineScanBudget
import io.github.xinghe98.skein.ui.components.buildInlineMarkdownAnnotated
import io.github.xinghe98.skein.ui.components.clampCodeLineForDisplay
import io.github.xinghe98.skein.ui.components.computeHeadingAnchorSlug
import io.github.xinghe98.skein.ui.components.computeMarkdownBlockGapDp
import io.github.xinghe98.skein.ui.components.estimateTableCellWidthFast
import io.github.xinghe98.skein.ui.components.isSafeInlineBoundary
import io.github.xinghe98.skein.ui.components.parseMarkdownLinkTarget
import io.github.xinghe98.skein.ui.components.resolveInlineCodeFileLink
import io.github.xinghe98.skein.ui.components.segmentMarkdownForTimeline
import io.github.xinghe98.skein.ui.theme.skeinColorsFor
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNotSame
import kotlin.test.assertNull
import kotlin.test.assertSame
import kotlin.test.assertTrue
import kotlin.time.TimeSource

class MarkdownComplexityGuardTest {

    @Test
    fun pathologicalUnclosedInlineDelimitersCompleteQuicklyWithoutAlteringText() {
        val colors = skeinColorsFor(SkeinThemeId.SKEIN_DARK)

        // Only '*', '_', letters and spaces: none of escape/entity/math/link transforms apply,
        // so rendered plain text must equal the input verbatim even when scan budget saturates.
        val unclosedEmphasis = buildString {
            repeat(9_000) { idx ->
                append(if (idx % 2 == 0) "*a " else "_b ")
            }
        }
        val t1 = TimeSource.Monotonic.markNow()
        val ann1 = buildInlineMarkdownAnnotated(unclosedEmphasis, colors, bypassCache = true)
        val elapsedMs1 = t1.elapsedNow().inWholeMilliseconds
        assertEquals(unclosedEmphasis, ann1.text)
        assertTrue(
            elapsedMs1 < 3_000L,
            "Unclosed emphasis scan took ${elapsedMs1}ms (expected < 3000ms)",
        )

        // Underscores preceded by space and followed by word chars are valid openers but never
        // valid closers (word-boundary rule), giving worst-case O(n^2) lookahead without budget.
        // With empty linkRefs and zero ']' chars, '[' likewise never forms a link or span.
        val unclosedUnderscoreAndBracket = buildString {
            repeat(12_000) {
                append(" _a ")
                append("[label ")
            }
        }
        val t2 = TimeSource.Monotonic.markNow()
        val ann2 = buildInlineMarkdownAnnotated(unclosedUnderscoreAndBracket, colors, bypassCache = true)
        val elapsedMs2 = t2.elapsedNow().inWholeMilliseconds
        assertEquals(unclosedUnderscoreAndBracket, ann2.text)
        assertTrue(
            elapsedMs2 < 3_000L,
            "Unclosed underscore/bracket scan took ${elapsedMs2}ms (expected < 3000ms)",
        )
    }

    @Test
    fun normalInlineFormattingStillAppliesStylesWithinBudget() {
        val colors = skeinColorsFor(SkeinThemeId.SKEIN_DARK)
        assertTrue(MAX_INLINE_SCAN_BUDGET_CHARS >= 65_536)
        val input = "Plain **bold** and *italic* tail"
        val ann = buildInlineMarkdownAnnotated(input, colors, bypassCache = true)
        assertEquals("Plain bold and italic tail", ann.text)
        assertTrue(ann.spanStyles.any { it.item.fontWeight == FontWeight.Bold })
    }

    @Test
    fun parseStreamingReusesPrefixBlockInstancesOnAppendAndFallsBackOnEdit() {
        MarkdownParser.clearParseCache()

        val initial = "# Heading\n\nFirst paragraph.\n\n```kotlin\nval x = 1\n```\n\nTail"
        val first = MarkdownParser.parseStreaming(initial)
        assertEquals(4, first.size)
        assertEquals(MarkdownParser.parse(initial), first)

        // Append a single character to the last paragraph: every earlier block must be the exact same instance.
        val appendedOne = "$initial!"
        val second = MarkdownParser.parseStreaming(appendedOne)
        assertEquals(4, second.size)
        for (i in 0 until 3) {
            assertSame(first[i], second[i], "Prefix block $i should be reused by instance on append")
        }
        assertNotSame(first[3], second[3])
        assertEquals(MarkdownBlock.Paragraph("Tail!"), second[3])
        assertEquals(MarkdownParser.parse(appendedOne), second)

        // Append a new block and then one more char: the previously-tail paragraph is now reused too.
        val withNewFence = "$appendedOne\n\n```kotlin\nfun a()"
        val third = MarkdownParser.parseStreaming(withNewFence)
        assertEquals(5, third.size)
        for (i in 0 until 3) {
            assertSame(first[i], third[i], "Earlier prefix block $i should remain reused")
        }
        val withFenceChar = "$withNewFence {"
        val fourth = MarkdownParser.parseStreaming(withFenceChar)
        assertEquals(5, fourth.size)
        for (i in 0 until 4) {
            assertSame(third[i], fourth[i], "Prefix block $i before open fence should be reused")
        }
        assertEquals(MarkdownParser.parse(withFenceChar), fourth)

        // Non-append edit modifying an earlier block must fall back and parse correctly.
        val edited = appendedOne.replace("# Heading", "# Edited Heading")
        val fifth = MarkdownParser.parseStreaming(edited)
        assertEquals(MarkdownParser.parse(edited), fifth)
        assertEquals(MarkdownBlock.Heading(1, "Edited Heading"), fifth[0])

        // Appending a reference-link definition retroactively resolves earlier links.
        MarkdownParser.clearParseCache()
        val refBefore = "# Title\n\nSee [docs].\n\nTail"
        assertEquals(MarkdownParser.parse(refBefore), MarkdownParser.parseStreaming(refBefore))
        val refAfter = "$refBefore\n\n[docs]: https://example.com"
        assertEquals(MarkdownParser.parse(refAfter), MarkdownParser.parseStreaming(refAfter))

        // Appending </details> after a blank-line body must fall back to full parse cleanly.
        MarkdownParser.clearParseCache()
        val detailsOpen = "<details>\n<summary>More</summary>\n\nBody text"
        assertEquals(MarkdownParser.parse(detailsOpen), MarkdownParser.parseStreaming(detailsOpen))
        val detailsClosed = "$detailsOpen\n</details>"
        val closedBlocks = MarkdownParser.parseStreaming(detailsClosed)
        assertEquals(MarkdownParser.parse(detailsClosed), closedBlocks)
        assertTrue(closedBlocks.single() is MarkdownBlock.Details)

        // CRLF input still matches full parse.
        MarkdownParser.clearParseCache()
        val crlf = "# Title\r\n\r\nPara"
        val crlfBlocks = MarkdownParser.parseStreaming(crlf)
        assertEquals(MarkdownParser.parse(crlf), crlfBlocks)
        val crlfAppended = "$crlf!\r\n\r\nNext"
        assertEquals(MarkdownParser.parse(crlfAppended), MarkdownParser.parseStreaming(crlfAppended))
    }

    @Test
    fun inlineCodeFileLookupUsesFastO1GateAndPrecomputedIndex() {
        val ctx = MarkdownLinkContext(
            worktreeFiles = (0 until 1_200).map { "apps/pkg$it/file$it.kt" },
        )
        val ordinaryTokens = listOf("true", "id", "LazyColumn", "v1.2.3", "returns", "foo_bar", "colors.accent")
        repeat(200) {
            for (token in ordinaryTokens) {
                assertNull(resolveInlineCodeFileLink(token, ctx), "Ordinary token '$token' must not resolve")
            }
        }
        assertFalse(ctx.isLookupIndexInitialized, "Ordinary identifiers must not initialize the lookup index")

        val atPath = resolveInlineCodeFileLink("@apps/pkg77/file77.kt", ctx)
        assertNotNull(atPath)
        assertTrue(ctx.isLookupIndexInitialized)

        val atLine = resolveInlineCodeFileLink("@file77.kt:42", ctx)
        assertNotNull(atLine)
        assertEquals(42, atLine!!.lineStart)
        assertEquals(":42", atLine.lineSuffix)

        val t0 = TimeSource.Monotonic.markNow()
        repeat(3_000) { idx ->
            val n = idx % 1_200
            assertNotNull(resolveInlineCodeFileLink("apps/pkg$n/file$n.kt", ctx))
        }
        val elapsedMs = t0.elapsedNow().inWholeMilliseconds
        assertTrue(elapsedMs < 3_000L, "O(1) indexed file lookups took ${elapsedMs}ms")

        // Context fingerprint changes when worktree files change (O(1) cache key read)
        val colors = skeinColorsFor(SkeinThemeId.SKEIN_DARK)
        val a = buildInlineMarkdownAnnotated("See `apps/pkg1/file1.kt`", colors, ctx)
        val b = buildInlineMarkdownAnnotated(
            "See `apps/pkg1/file1.kt`",
            colors,
            MarkdownLinkContext(worktreeFiles = ctx.worktreeFiles + "apps/pkg1/Other.kt"),
        )
        assertEquals("See apps/pkg1/file1.kt", a.text)
        assertEquals("See apps/pkg1/file1.kt", b.text)
    }

    @Test
    fun parseMarkdownLinkTargetRecognizesAnchorAndWwwUrls() {
        assertEquals(
            MarkdownLinkTarget.WebUrl("https://www.example.com/path"),
            parseMarkdownLinkTarget("www.example.com/path"),
        )
        assertEquals(
            MarkdownLinkTarget.AnchorLink("hello-world"),
            parseMarkdownLinkTarget("#Hello-World"),
        )
        assertEquals(
            MarkdownLinkTarget.AnchorLink("章节-1"),
            parseMarkdownLinkTarget("#%E7%AB%A0%E8%8A%82-1"),
        )
        assertNull(parseMarkdownLinkTarget("#"))
        assertNull(parseMarkdownLinkTarget("#   "))
    }

    @Test
    fun segmentationSplitsLargeDocsKeepsHeadingsWithNextAndDedupesSlugs() {
        val md = buildString {
            append("## Intro\n\n")
            var i = 0
            while (length <= LARGE_MARKDOWN_SLICE_THRESHOLD_CHARS + 4_000) {
                append("Paragraph ").append(i).append(' ').append("内容".repeat(12)).append("\n\n")
                i++
            }
            append("## Same\n\n").append("Body A ".repeat(40)).append("\n\n")
            append("## Same\n\n").append("Body B ".repeat(40)).append('\n')
        }
        val originalBlocks = MarkdownParser.parse(md)
        val doc = segmentMarkdownForTimeline(md, isStreaming = false)
        assertTrue(doc.slices.size > 1, "Large markdown should be segmented into multiple slices")
        assertEquals(1, doc.slices.count { it.blocks.any { b -> b is MarkdownBlock.Heading && b.text == "Intro" } })

        val flatBlocks = doc.slices.flatMap { it.blocks }
        assertEquals(originalBlocks, flatBlocks, "Segmentation must preserve parsed block content and order")

        for (idx in doc.slices.indices) {
            val slice = doc.slices[idx]
            assertEquals(idx, slice.sliceIndex)
            assertEquals("s$idx", slice.stableKeySuffix)
            if (idx == 0) {
                assertEquals(0, slice.topGapDp)
            } else {
                val prevLast = doc.slices[idx - 1].blocks.last()
                val curFirst = slice.blocks.first()
                assertEquals(computeMarkdownBlockGapDp(prevLast, curFirst), slice.topGapDp)
            }
            if (idx < doc.slices.lastIndex) {
                assertFalse(
                    slice.blocks.last() is MarkdownBlock.Heading,
                    "Heading must never be left at the end of a non-final slice",
                )
            }
        }
        val allSlugs = doc.slices.flatMap { it.headingSlugs }
        assertEquals(listOf("intro", "same", "same-1"), allSlugs)

        // Small document fast path: single slice with zero top gap
        val small = segmentMarkdownForTimeline("# Title\n\nSmall paragraph")
        assertEquals(1, small.slices.size)
        assertEquals("s0", small.slices[0].stableKeySuffix)
        assertEquals(0, small.slices[0].topGapDp)
        assertEquals(listOf("title"), small.slices[0].headingSlugs)
        assertTrue(small.isComplete)
    }

    @Test
    fun segmentationSplitsOversizedParagraphsOutsideInlineCodeAndLinks() {
        val codeSpan = "`code_span_${"x".repeat(180)}`"
        val sentence = "Sentence text with inline $codeSpan 以及中文句子。"
        val rawParagraph = buildString {
            repeat(140) { append(sentence).append(' ') }
        }
        assertTrue(rawParagraph.length > 10_000)
        val md = "# Heading\n\n$rawParagraph"
        val doc = segmentMarkdownForTimeline(md)
        assertTrue(doc.slices.size > 2)
        val paragraphs = doc.slices.flatMap { it.blocks }.filterIsInstance<MarkdownBlock.Paragraph>()
        assertTrue(paragraphs.size > 2)
        paragraphs.forEach { p ->
            assertTrue(
                p.text.length <= 2_400,
                "Split paragraph exceeded 2400 chars: ${p.text.length}",
            )
            val backticks = p.text.count { it == '`' }
            assertEquals(0, backticks % 2, "Paragraph split landed inside an inline code span")
        }
        val preservedSentences = paragraphs.sumOf { p -> Regex("Sentence text").findAll(p.text).count() }
        assertEquals(140, preservedSentences)
    }

    @Test
    fun clampCodeLineAndTableWidthFastEstimatorAndWeightedLruCache() {
        assertEquals(5, estimateTableCellWidthFast("line1<br/>line2"))
        assertEquals(5, estimateTableCellWidthFast("line1<br />line2"))
        assertEquals(5, estimateTableCellWidthFast("[label](https://very-long.example/path/that/is/long)"))
        assertEquals(4, estimateTableCellWidthFast("中文"))
        assertEquals(2, estimateTableCellWidthFast("😀"))
        assertEquals(6, estimateTableCellWidthFast("`code` x"))
        assertEquals(0, estimateTableCellWidthFast(""))

        val longLine = "a".repeat(CODE_LINE_DISPLAY_MAX_CHARS + 700)
        val clamped = clampCodeLineForDisplay(longLine, softWrap = false)
        assertEquals(CODE_LINE_DISPLAY_MAX_CHARS + 2, clamped.length)
        assertTrue(clamped.endsWith("…"))
        assertEquals("short", clampCodeLineForDisplay("short", softWrap = false))

        val cache = BoundedLruCache<String, String>(
            maxEntries = 10,
            maxTotalWeight = 10L,
            weightOf = { key, _ -> key.length },
        )
        cache.put("aaaa", "1")
        cache.put("bbbb", "2")
        assertEquals(2, cache.size())
        assertEquals(8L, cache.totalWeight())
        cache.put("cccc", "3")
        assertNull(cache.get("aaaa"))
        assertEquals(2, cache.size())
        assertEquals(8L, cache.totalWeight())
        assertNotNull(cache.get("bbbb"))
        cache.put("aaaa", "4")
        assertEquals(2, cache.size())
        assertEquals(8L, cache.totalWeight())
        assertNull(cache.get("cccc"))
        cache.clear()
        assertEquals(0, cache.size())
        assertEquals(0L, cache.totalWeight())
    }

    @Test
    fun csvExportAndTableSplittingRespectEscapesAndBackticks() {
        val dto = MarkdownTableDto(
            headers = listOf("Name", "Note"),
            rows = listOf(listOf("a,b", "quote \"x\""), listOf("plain", "line")),
        )
        assertEquals(
            "Name,Note\r\n\"a,b\",\"quote \"\"x\"\"\"\r\nplain,line\r\n",
            LocalProtocolRules.formatMarkdownTableCSV(dto),
        )
        assertEquals(
            listOf("a | b", "`x | y`", "Done"),
            LocalProtocolRules.splitGFMTableRow("a \\| b | `x | y` | Done"),
        )
        // Unclosed backtick does not swallow later pipe separators
        assertEquals(
            listOf("`unclosed", "b"),
            LocalProtocolRules.splitGFMTableRow("`unclosed | b"),
        )
        // An unescaped pipe outside backticks is still a separator even after escaped backslash pair
        assertEquals(
            listOf("a\\\\", "b"),
            LocalProtocolRules.splitGFMTableRow("a\\\\ | b"),
        )
    }

    @Test
    fun headingAnchorSlugStripsMarkdownAndKeepsCjkAndHyphens() {
        assertEquals("hello-world", computeHeadingAnchorSlug("Hello, **World**!"))
        assertEquals("api-v2-接口-说明", computeHeadingAnchorSlug("`API` v2 — 接口 说明"))
        assertEquals("code-app-kt", computeHeadingAnchorSlug("Code `[App.kt](file:///repo/App.kt)`"))
        assertEquals("section-title", computeHeadingAnchorSlug("<span>Section</span> Title"))
        assertEquals("", computeHeadingAnchorSlug("!!!"))
    }

    @Test
    fun unclosedBacktickParagraphSplitsLinearlyAndHugeTablesStopGrowing() {
        val text = buildString(60_000) {
            append('`')
            repeat(10_000) {
                append("word ")
                append('。')
            }
        }
        assertTrue(text.length > 8_000)
        val mark = TimeSource.Monotonic.markNow()
        val doc = segmentMarkdownForTimeline(
            markdown = text,
            isStreaming = false,
            showInlineGallery = false,
            hasImageLoader = false,
        )
        val elapsedMs = mark.elapsedNow().inWholeMilliseconds
        assertTrue(doc.slices.isNotEmpty())
        val paragraphChars = doc.slices.sumOf { slice ->
            slice.blocks.sumOf { block ->
                if (block is MarkdownBlock.Paragraph) block.text.length else 0
            }
        }
        assertTrue(paragraphChars > 0)
        assertTrue(elapsedMs < 2_000L, "unclosed paragraph split took ${elapsedMs}ms")
        assertFalse(
            isSafeInlineBoundary(
                text = text,
                boundary = 400,
                budget = InlineScanBudget(32),
            ),
        )

        val table = buildString {
            append("| a | b |\n| --- | --- |\n")
            repeat(5_001) { append("| x | y |\n") }
        }
        val parsed = MarkdownParser.parse(table).filterIsInstance<MarkdownBlock.Table>()
        assertEquals(1, parsed.size)
        assertEquals(5_000, parsed.single().rows.size)
    }

    @Test
    fun streamingMarkdownSegmentsAreNotCached() {
        assertFalse(io.github.xinghe98.skein.ui.screens.shouldCacheTimelineMarkdownSegment(isStreaming = true))
        assertTrue(io.github.xinghe98.skein.ui.screens.shouldCacheTimelineMarkdownSegment(isStreaming = false))
    }
}
