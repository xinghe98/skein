package io.github.xinghe98.skein

import io.github.xinghe98.skein.ui.components.MarkdownBlock
import io.github.xinghe98.skein.ui.components.MarkdownParser
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class MarkdownRendererTest {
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
}
