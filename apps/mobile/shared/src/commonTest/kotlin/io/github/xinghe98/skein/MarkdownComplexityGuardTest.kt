package io.github.xinghe98.skein

import androidx.compose.ui.text.font.FontWeight
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.MAX_INLINE_SCAN_BUDGET_CHARS
import io.github.xinghe98.skein.ui.components.buildInlineMarkdownAnnotated
import io.github.xinghe98.skein.ui.theme.skeinColorsFor
import kotlin.test.Test
import kotlin.test.assertEquals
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
}
