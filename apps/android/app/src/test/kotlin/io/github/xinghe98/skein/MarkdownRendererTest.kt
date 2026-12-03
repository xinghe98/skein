package io.github.xinghe98.skein

import io.github.xinghe98.skein.ui.components.MarkdownBlock
import io.github.xinghe98.skein.ui.components.MarkdownParser
import io.github.xinghe98.skein.ui.components.formatFingerprintGrouped
import io.github.xinghe98.skein.ui.components.stripMarkdownForPreview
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
}
