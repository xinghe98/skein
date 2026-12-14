package io.github.xinghe98.skein

import io.github.xinghe98.skein.protocol.ActivityItem
import io.github.xinghe98.skein.protocol.ActivitySummary
import io.github.xinghe98.skein.protocol.DiffFileStat
import io.github.xinghe98.skein.protocol.FileLocation
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.SubagentCollab
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.ui.components.MarkdownBlock
import io.github.xinghe98.skein.ui.components.MarkdownLinkContext
import io.github.xinghe98.skein.ui.components.MarkdownLinkTarget
import io.github.xinghe98.skein.ui.components.MarkdownParser
import io.github.xinghe98.skein.ui.components.collectRecentPreviewArtifactPaths
import io.github.xinghe98.skein.ui.components.extractCarouselImages
import io.github.xinghe98.skein.ui.components.extractMarkdownGalleryImageRefs
import io.github.xinghe98.skein.ui.components.extractMarkdownImageRefs
import io.github.xinghe98.skein.ui.components.isAgentArtifactSubpath
import io.github.xinghe98.skein.ui.components.isDocumentPreviewExtension
import io.github.xinghe98.skein.ui.components.matchMentionedPreviewArtifacts
import io.github.xinghe98.skein.ui.components.normalizeImageReferenceUrl
import io.github.xinghe98.skein.ui.components.parseMarkdownLinkTarget
import io.github.xinghe98.skein.ui.components.resolveWorkspaceImageFetchPath
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class MarkdownInlineImagesParityTest {

    @Test
    fun `extractMarkdownImageRefs and gallery dedup cover all forms and mirror Go protocol rules`() {
        val md = buildString {
            appendLine("# Logo Candidates")
            appendLine()
            appendLine("Standalone image:")
            appendLine()
            appendLine("![Option A](design/logo/option_a.png)")
            appendLine()
            appendLine("````carousel")
            appendLine("![Orig](C:/Users/alice/.gemini/antigravity-cli/brain/abc/scratch/original-icon.png)")
            appendLine("<!-- slide -->")
            appendLine("![B](C:/Users/alice/.gemini/antigravity-cli/brain/abc/illus_b.jpg)")
            appendLine("````")
            appendLine()
            appendLine("```markdown")
            appendLine("![Ignored Inside Code](ignored/code.png)")
            appendLine("[Ignored Link](ignored/link.jpg)")
            appendLine("```")
            appendLine()
            appendLine("- Linked file: [Icon Preview](file:///C:/Users/alice/repo/apps/desktop/resources/icon.png)")
            appendLine("- Duplicate of standalone: [Option A Link](design/logo/option_a.png)")
            appendLine("- Inline image in list: ![Inline Badge](charts/badge.webp)")
            appendLine("- Inline code ref: `screenshots/login.bmp`")
            appendLine("- Autolink: <file:///C:/Users/alice/repo/out/chart%201.png>")
            appendLine("- Bare local Windows path: 保存到了 C:\\Users\\alice\\.gemini\\antigravity-cli\\brain\\abc\\illus_c.jpg，请查看。")
            appendLine("- Bare local POSIX path: Also saved to /Users/alice/.gemini/antigravity/brain/abc/illus_d.png.")
            appendLine("- External blocked: ![Tracker](https://example.com/pixel.png) and [Web](https://example.com/a.png) and ![Data](data:image/png;base64,AAAA)")
        }

        val all = extractMarkdownImageRefs(md)
        assertEquals("Expected 9 deduplicated local image refs, got: $all", 9, all.size)

        // 0: standalone Option A remains standalone=true even though linked later
        assertEquals("design/logo/option_a.png", all[0].normalizedPath)
        assertTrue(all[0].explicit)
        assertTrue(all[0].standalone)

        // 1 & 2: carousel slides
        assertEquals("C:/Users/alice/.gemini/antigravity-cli/brain/abc/scratch/original-icon.png", all[1].normalizedPath)
        assertTrue(all[1].explicit)
        assertTrue(all[1].standalone)
        assertEquals("C:/Users/alice/.gemini/antigravity-cli/brain/abc/illus_b.jpg", all[2].normalizedPath)
        assertTrue(all[2].explicit)
        assertTrue(all[2].standalone)

        // 3: Markdown file:// link
        assertEquals("C:/Users/alice/repo/apps/desktop/resources/icon.png", all[3].normalizedPath)
        assertEquals("Icon Preview", all[3].alt)
        assertFalse(all[3].explicit)
        assertFalse(all[3].standalone)

        // 4: Inline image inside bullet list
        assertEquals("charts/badge.webp", all[4].normalizedPath)
        assertTrue(all[4].explicit)
        assertFalse(all[4].standalone)

        // 5: Inline code span
        assertEquals("screenshots/login.bmp", all[5].normalizedPath)
        assertFalse(all[5].explicit)
        assertFalse(all[5].standalone)

        // 6: Angle-bracket autolink with %20 decoded
        assertEquals("C:/Users/alice/repo/out/chart 1.png", all[6].normalizedPath)
        assertFalse(all[6].explicit)
        assertFalse(all[6].standalone)

        // 7: Bare Windows path trimmed cleanly before CJK comma
        assertEquals("C:/Users/alice/.gemini/antigravity-cli/brain/abc/illus_c.jpg", all[7].normalizedPath)
        assertFalse(all[7].explicit)
        assertFalse(all[7].standalone)

        // 8: Bare POSIX path trimmed cleanly before period
        assertEquals("/Users/alice/.gemini/antigravity/brain/abc/illus_d.png", all[8].normalizedPath)
        assertFalse(all[8].explicit)
        assertFalse(all[8].standalone)

        val gallery = extractMarkdownGalleryImageRefs(md)
        assertEquals(6, gallery.size)
        assertTrue(gallery.none { it.standalone })
        assertEquals("C:/Users/alice/repo/out/chart 1.png", gallery[3].normalizedPath)
        assertEquals("C:/Users/alice/.gemini/antigravity-cli/brain/abc/illus_c.jpg", gallery[4].normalizedPath)
        assertEquals("/Users/alice/.gemini/antigravity/brain/abc/illus_d.png", gallery[5].normalizedPath)
    }

    @Test
    fun `markdown parser parses carousel blocks and multi-image lines into ImageGroup while keeping code fences`() {
        val md = """
            ## Visual Comparison

            ````carousel
            ![Concept A](C:/Users/alice/.gemini/antigravity-cli/brain/id1/a.png)
            <!-- slide -->
            ![Concept B](C:/Users/alice/.gemini/antigravity-cli/brain/id1/b.jpg)
            <!-- slide -->
            ![Concept C](C:/Users/alice/.gemini/antigravity-cli/brain/id1/c.webp)
            ````

            ````CAROUSEL
            ![Single Slide](design/single.png)
            ````

            ````carousel
            <!-- no images here -->
            ````

            ![Left](design/left.png) ![Right](design/right.png)

            ```kotlin
            val img = "![Not an image](design/fake.png)"
            ```
        """.trimIndent()

        val blocks = MarkdownParser.parse(md)
        assertEquals(6, blocks.size)
        assertEquals(MarkdownBlock.Heading(2, "Visual Comparison"), blocks[0])

        val group = blocks[1] as MarkdownBlock.ImageGroup
        assertEquals(3, group.images.size)
        assertEquals("Concept A", group.images[0].alt)
        assertEquals("C:/Users/alice/.gemini/antigravity-cli/brain/id1/a.png", group.images[0].url)
        assertEquals("Concept B", group.images[1].alt)
        assertEquals("Concept C", group.images[2].alt)

        val singleCarousel = blocks[2] as MarkdownBlock.Image
        assertEquals("Single Slide", singleCarousel.alt)
        assertEquals("design/single.png", singleCarousel.url)

        val emptyCarouselFallback = blocks[3] as MarkdownBlock.CodeBlock
        assertEquals("carousel", emptyCarouselFallback.language)

        val rowGroup = blocks[4] as MarkdownBlock.ImageGroup
        assertEquals(2, rowGroup.images.size)
        assertEquals("design/left.png", rowGroup.images[0].url)
        assertEquals("design/right.png", rowGroup.images[1].url)

        val codeBlock = blocks[5] as MarkdownBlock.CodeBlock
        assertEquals("kotlin", codeBlock.language)
        assertEquals(1, codeBlock.lines.size)

        val extractedSlides = extractCarouselImages(
            "![One](a.png)\n<!-- slide -->\n![Two](b.png)",
        )
        assertEquals(2, extractedSlides.size)
        assertTrue(extractedSlides.all { it.explicit && it.standalone })
    }

    @Test
    fun `resolveWorkspaceImageFetchPath resolves workspace and agent brain images while enforcing sandbox boundaries`() {
        val ctx = MarkdownLinkContext(
            worktreeRootPath = "C:\\Users\\alice\\repo",
            projectRootPath = "C:\\Users\\alice\\repo",
            diffFiles = listOf(DiffFileStat(path = "design/logo/option_a.png", status = "A")),
            worktreeFiles = listOf("apps/desktop/resources/icon.png", "out/chart 1.png"),
        )

        // Normalize & brain detection parity
        assertEquals(
            "C:/Users/alice/.gemini/antigravity-cli/brain/id1/a.jpg",
            normalizeImageReferenceUrl("file:///C:/Users/alice/.gemini/antigravity-cli/brain/id1/a.jpg"),
        )
        assertTrue(isAgentArtifactSubpath("file:///C:/Users/alice/.gemini/antigravity-cli/brain/id1/a.jpg"))
        assertEquals(
            "/Users/alice/.gemini/antigravity/brain/id1/a.png",
            normalizeImageReferenceUrl("file://localhost/Users/alice/.gemini/antigravity/brain/id1/a.png?v=1#top"),
        )
        assertTrue(isAgentArtifactSubpath("file://localhost/Users/alice/.gemini/antigravity/brain/id1/a.png?v=1#top"))
        assertEquals("design/my logo.png", normalizeImageReferenceUrl("<./design/my%20logo.png>"))
        assertNull(normalizeImageReferenceUrl("https://example.com/a.png"))
        assertNull(normalizeImageReferenceUrl("data:image/png;base64,AAAA"))
        assertNull(normalizeImageReferenceUrl("javascript:alert(1)"))

        // Allowed workspace fetches
        assertEquals("design/logo/option_a.png", resolveWorkspaceImageFetchPath("design/logo/option_a.png", ctx))
        assertEquals(
            "apps/desktop/resources/icon.png",
            resolveWorkspaceImageFetchPath("file:///C:/Users/alice/repo/apps/desktop/resources/icon.png", ctx),
        )
        assertEquals(
            "apps/desktop/resources/icon.png",
            resolveWorkspaceImageFetchPath("C:\\Users\\alice\\repo\\apps\\desktop\\resources\\icon.png", ctx),
        )
        assertEquals(
            "out/chart 1.png",
            resolveWorkspaceImageFetchPath("file:///C:/Users/alice/repo/out/chart%201.png?v=2#top", ctx),
        )
        assertEquals(
            "design/my logo.png",
            resolveWorkspaceImageFetchPath("<./design/my%20logo.png>", ctx),
        )

        // Allowed agent brain image fetches
        assertEquals(
            "C:/Users/alice/.gemini/antigravity-cli/brain/uuid-1/illus_a.jpg",
            resolveWorkspaceImageFetchPath("C:\\Users\\alice\\.gemini\\antigravity-cli\\brain\\uuid-1\\illus_a.jpg", ctx),
        )
        assertEquals(
            "/Users/alice/.gemini/antigravity/brain/uuid-2/illus_b.webp",
            resolveWorkspaceImageFetchPath("file://localhost/Users/alice/.gemini/antigravity/brain/uuid-2/illus_b.webp", ctx),
        )

        // Blocked external, traversal, restricted, non-image brain, and outside-workspace paths
        assertNull(resolveWorkspaceImageFetchPath("https://example.com/logo.png", ctx))
        assertNull(resolveWorkspaceImageFetchPath("http://localhost:8080/logo.png", ctx))
        assertNull(resolveWorkspaceImageFetchPath("data:image/png;base64,AAAA", ctx))
        assertNull(resolveWorkspaceImageFetchPath("../secret.png", ctx))
        assertNull(resolveWorkspaceImageFetchPath("design/../../secret.png", ctx))
        assertNull(resolveWorkspaceImageFetchPath("file:///C:/Users/alice/repo/../secret.png", ctx))
        assertNull(resolveWorkspaceImageFetchPath("design/%2e%2e/secret.png", ctx))
        assertNull(resolveWorkspaceImageFetchPath("C:/Windows/System32/secret.png", ctx))
        assertNull(resolveWorkspaceImageFetchPath("/etc/passwd.png", ctx))
        assertNull(
            resolveWorkspaceImageFetchPath(
                "C:/Users/alice/.gemini/antigravity-cli/brain/uuid-1/.system_generated/trace.png",
                ctx,
            ),
        )
        assertNull(
            resolveWorkspaceImageFetchPath(
                "C:/Users/alice/.gemini/antigravity-cli/brain/uuid-1/illustration_options.md",
                ctx,
            ),
        )

        // Agent brain Markdown link preserves decodedPath in attachPath for FileLinkActionSheet preview
        val brainDocLink = parseMarkdownLinkTarget(
            "file:///C:/Users/alice/.gemini/antigravity-cli/brain/uuid-1/illustration_options.md",
            ctx,
        ) as? MarkdownLinkTarget.FileLink
        assertNotNull(brainDocLink)
        assertEquals(
            "C:/Users/alice/.gemini/antigravity-cli/brain/uuid-1/illustration_options.md",
            brainDocLink!!.file.attachPath,
        )
        assertTrue(isAgentArtifactSubpath(brainDocLink.file.decodedPath))
        assertTrue(isDocumentPreviewExtension(brainDocLink.file.fileName))
    }

    @Test
    fun `matchMentionedPreviewArtifacts and timeline collector resolve illustration_options md from agent questions`() {
        val brainMdPath = "C:\\Users\\mysta\\.gemini\\antigravity-cli\\brain\\abc-123\\illustration_options.md"
        val brainImgPath = "C:/Users/mysta/.gemini/antigravity-cli/brain/abc-123/illus_1.jpg"
        val restrictedPath = "C:/Users/mysta/.gemini/antigravity-cli/brain/abc-123/.system_generated/logs/debug.md"

        val timeline = SessionTimeline(
            sessionId = "s-1",
            toolCalls = listOf(
                ToolCallState(
                    toolCallId = "tc-1",
                    name = "write_file",
                    input = buildJsonObject {
                        put("Path", brainMdPath)
                        put("Content", "# Options\n![One]($brainImgPath)")
                    },
                    locations = listOf(FileLocation(path = brainMdPath)),
                ),
                ToolCallState(
                    toolCallId = "tc-2",
                    name = "read_file",
                    locations = listOf(FileLocation(path = restrictedPath)),
                ),
            ),
            activitySummary = ActivitySummary(
                items = listOf(
                    ActivityItem(
                        id = "act-sub-1",
                        category = "subagent",
                        collab = SubagentCollab(
                            handoff = "Generated concepts saved to $brainImgPath",
                        ),
                    ),
                ),
            ),
        )

        val candidates = collectRecentPreviewArtifactPaths(
            timeline = timeline,
            diffFiles = listOf(DiffFileStat(path = "design/final_logo.png")),
            worktreeFiles = listOf("README.md", "design/final_logo.png"),
        )
        assertTrue(
            "Expected brain illustration_options.md in candidates: $candidates",
            candidates.contains("C:/Users/mysta/.gemini/antigravity-cli/brain/abc-123/illustration_options.md"),
        )
        assertTrue(
            "Expected brain illus_1.jpg in candidates: $candidates",
            candidates.contains(brainImgPath),
        )
        assertFalse(
            "Restricted .system_generated path must never be surfaced",
            candidates.any { it.contains(".system_generated") },
        )

        val questionText = "选哪个插画作为新 logo？（对比见 illustration_options.md，可用 /artifact 打开；也可直接打开 illus_1.jpg 图片文件）"
        val matched = matchMentionedPreviewArtifacts(questionText, candidates)
        assertEquals(
            listOf(
                "C:/Users/mysta/.gemini/antigravity-cli/brain/abc-123/illustration_options.md",
                brainImgPath,
            ),
            matched,
        )

        // Unmentioned files are not returned
        val unrelated = matchMentionedPreviewArtifacts("请选择你喜欢的风格配色。", candidates)
        assertTrue(unrelated.isEmpty())
    }
}
