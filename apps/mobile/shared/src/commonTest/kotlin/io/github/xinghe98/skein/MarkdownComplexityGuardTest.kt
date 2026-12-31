package io.github.xinghe98.skein

import androidx.compose.ui.text.font.FontWeight
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.MAX_INLINE_SCAN_BUDGET_CHARS
import io.github.xinghe98.skein.ui.components.MarkdownBlock
import io.github.xinghe98.skein.ui.components.MarkdownParser
import io.github.xinghe98.skein.ui.components.buildInlineMarkdownAnnotated
import io.github.xinghe98.skein.ui.theme.skeinColorsFor
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotSame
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
}
