package io.github.xinghe98.skein

import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.ImageBitmapConfig
import androidx.compose.ui.graphics.colorspace.ColorSpace
import androidx.compose.ui.graphics.colorspace.ColorSpaces
import io.github.xinghe98.skein.platform.WorkspaceImageBitmapCache
import io.github.xinghe98.skein.platform.decodeInlineAttachmentImageBytes
import io.github.xinghe98.skein.platform.isImageContextAttachment
import io.github.xinghe98.skein.platform.optimisticImageCacheKey
import io.github.xinghe98.skein.platform.partitionUserBubbleAttachments
import io.github.xinghe98.skein.platform.preCacheOptimisticImageAttachments
import io.github.xinghe98.skein.protocol.ContextAttachment
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.ui.components.MarkdownLinkContext
import io.github.xinghe98.skein.ui.components.resolveUserBubbleImageFetchPath
import org.junit.After
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import java.io.File

class UserBubbleImagesParityTest {

    // Minimal valid 1x1 PNG encoded in standard Base64
    private val samplePngBase64 =
        "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+X2dIAAAAASUVORK5CYII="

    // Minimal JPEG header bytes (FF D8 FF E0 00 10 4A 46 49 46 00 01) encoded in standard Base64
    private val sampleJpegBase64 = "/9j/4AAQSkZJRgAB"

    private fun locateRepoFile(relativePath: String): File {
        return generateSequence(File(".").absoluteFile) { it.parentFile }
            .map { File(it, relativePath) }
            .firstOrNull { it.exists() }
            ?: error("Could not locate $relativePath from ${File(".").absolutePath}")
    }

    @Before
    fun setUp() {
        WorkspaceImageBitmapCache.clearForTest()
    }

    @After
    fun tearDown() {
        WorkspaceImageBitmapCache.clearForTest()
    }

    @Test
    fun `isImageContextAttachment and partitionUserBubbleAttachments classify images vs non-images cleanly`() {
        val stagedPng = ContextAttachment(
            kind = ProtocolConstants.ATTACHMENT_FILE,
            path = ".skein/inbox/1710000-shot.png",
        )
        val workspaceJpg = ContextAttachment(
            kind = ProtocolConstants.ATTACHMENT_FILE,
            path = "docs/shot.jpg",
        )
        val inlineBase64Image = ContextAttachment(
            kind = "image",
            path = "clipboard-image",
            content = "data:image/png;base64,$samplePngBase64",
        )
        val dataUriWithoutKind = ContextAttachment(
            kind = ProtocolConstants.ATTACHMENT_FILE,
            path = "pasted",
            content = "data:image/webp;base64,$samplePngBase64",
        )
        val kotlinFile = ContextAttachment(
            kind = ProtocolConstants.ATTACHMENT_FILE,
            path = "apps/mobile/shared/src/commonMain/kotlin/SessionsScreen.kt",
            startLine = 42,
        )
        val sessionMention = ContextAttachment(
            kind = ProtocolConstants.ATTACHMENT_SESSION,
            path = "sess-123.png",
            content = "Review screenshot.png",
        )

        assertTrue(isImageContextAttachment(stagedPng))
        assertTrue(isImageContextAttachment(workspaceJpg))
        assertTrue(isImageContextAttachment(inlineBase64Image))
        assertTrue(isImageContextAttachment(dataUriWithoutKind))
        assertFalse(isImageContextAttachment(kotlinFile))
        assertFalse("Session mentions must never be misclassified as images", isImageContextAttachment(sessionMention))

        val (images, nonImages) = partitionUserBubbleAttachments(
            listOf(stagedPng, kotlinFile, workspaceJpg, sessionMention, inlineBase64Image, dataUriWithoutKind),
        )
        assertEquals(listOf(stagedPng, workspaceJpg, inlineBase64Image, dataUriWithoutKind), images)
        assertEquals(listOf(kotlinFile, sessionMention), nonImages)
    }

    @Test
    fun `decodeInlineAttachmentImageBytes decodes data URIs and raw base64 images while rejecting plain text`() {
        // 1. data:image/png;base64,...
        val pngBytes = decodeInlineAttachmentImageBytes("data:image/png;base64,$samplePngBase64")
        assertNotNull("Expected PNG data URI to decode", pngBytes)
        assertEquals(0x89, pngBytes!![0].toInt() and 0xFF)
        assertEquals(0x50, pngBytes[1].toInt() and 0xFF)
        assertEquals(0x4E, pngBytes[2].toInt() and 0xFF)
        assertEquals(0x47, pngBytes[3].toInt() and 0xFF)

        // 2. Raw base64 JPEG (no data: prefix)
        val jpegBytes = decodeInlineAttachmentImageBytes(sampleJpegBase64)
        assertNotNull("Expected raw base64 JPEG to decode", jpegBytes)
        assertArrayEquals(
            byteArrayOf(
                0xFF.toByte(),
                0xD8.toByte(),
                0xFF.toByte(),
                0xE0.toByte(),
                0x00,
                0x10,
                0x4A,
                0x46,
                0x49,
                0x46,
                0x00,
                0x01,
            ),
            jpegBytes,
        )

        // 3. Raw base64 PNG (with surrounding whitespace)
        val rawPngBytes = decodeInlineAttachmentImageBytes("  $samplePngBase64\n")
        assertNotNull("Expected raw base64 PNG to decode", rawPngBytes)
        assertArrayEquals(pngBytes, rawPngBytes)

        // 4. Reject non-image data URIs, invalid base64, and arbitrary ASCII text
        assertNull(decodeInlineAttachmentImageBytes(""))
        assertNull(decodeInlineAttachmentImageBytes("   "))
        assertNull(decodeInlineAttachmentImageBytes("data:text/plain;base64,SGVsbG8="))
        assertNull(decodeInlineAttachmentImageBytes("data:image/png,not-base64"))
        assertNull(decodeInlineAttachmentImageBytes("hello"))
        assertNull(decodeInlineAttachmentImageBytes("SGVsbG8gd29ybGQ="))
    }

    private fun fakeBitmap(w: Int = 16, h: Int = 16): ImageBitmap = object : ImageBitmap {
        override val width: Int = w
        override val height: Int = h
        override val config: ImageBitmapConfig = ImageBitmapConfig.Argb8888
        override val colorSpace: ColorSpace = ColorSpaces.Srgb
        override val hasAlpha: Boolean = true
        override fun readPixels(
            buffer: IntArray,
            startX: Int,
            startY: Int,
            width: Int,
            height: Int,
            bufferOffset: Int,
            stride: Int,
        ) = Unit
        override fun prepareToDraw() = Unit
    }

    @Test
    fun `preCacheOptimisticImageAttachments populates both workspace and optimistic keys in WorkspaceImageBitmapCache`() {
        val attachments = listOf(
            ContextAttachment(
                kind = "image",
                path = ".skein/inbox/shot-1.png",
                content = "data:image/png;base64,$samplePngBase64",
            ),
            ContextAttachment(
                kind = ProtocolConstants.ATTACHMENT_FILE,
                path = "./docs\\shot-2.jpg",
                content = sampleJpegBase64,
            ),
            ContextAttachment(
                kind = ProtocolConstants.ATTACHMENT_FILE,
                path = "src/Main.kt",
                content = "fun main() {}",
            ),
            ContextAttachment(
                kind = ProtocolConstants.ATTACHMENT_FILE,
                path = "docs/remote-only.png",
                content = "",
            ),
        )

        var decodeCount = 0
        val cachedCount = preCacheOptimisticImageAttachments(
            hostId = "host-1",
            projectId = "proj-1",
            worktreeId = "wt-main",
            attachments = attachments,
            decoder = {
                decodeCount++
                fakeBitmap(32, 32)
            },
        )
        assertEquals(2, cachedCount)
        assertEquals("Each image attachment must be decoded ONCE and aliased", 2, decodeCount)
        assertEquals(
            "Shared alias keys for the same ImageBitmap must not double-count totalBytes",
            2L * 32L * 32L * 4L,
            WorkspaceImageBitmapCache.totalBytesForTest(),
        )

        // Verify both workspace-scoped key and optimistic fallback key are populated
        val wsKey1 = WorkspaceImageBitmapCache.cacheKey("host-1", "proj-1", "wt-main", ".skein/inbox/shot-1.png")
        val optKey1 = optimisticImageCacheKey(".skein/inbox/shot-1.png")
        assertTrue("Expected workspace key cached: $wsKey1", WorkspaceImageBitmapCache.contains(wsKey1))
        assertTrue("Expected optimistic key cached: $optKey1", WorkspaceImageBitmapCache.contains(optKey1))

        val wsKey2Norm = WorkspaceImageBitmapCache.cacheKey("host-1", "proj-1", "wt-main", "docs/shot-2.jpg")
        val optKey2Norm = optimisticImageCacheKey("docs/shot-2.jpg")
        assertTrue("Expected normalized workspace key cached: $wsKey2Norm", WorkspaceImageBitmapCache.contains(wsKey2Norm))
        assertTrue("Expected normalized optimistic key cached: $optKey2Norm", WorkspaceImageBitmapCache.contains(optKey2Norm))

        // Non-image & empty-content attachments must not be cached
        assertFalse(
            WorkspaceImageBitmapCache.contains(
                WorkspaceImageBitmapCache.cacheKey("host-1", "proj-1", "wt-main", "src/Main.kt"),
            ),
        )
        assertFalse(
            WorkspaceImageBitmapCache.contains(
                WorkspaceImageBitmapCache.cacheKey("host-1", "proj-1", "wt-main", "docs/remote-only.png"),
            ),
        )
    }

    @Test
    fun `resolveUserBubbleImageFetchPath resolves workspace and staged inbox images while blocking traversal and external URLs`() {
        val ctx = MarkdownLinkContext(
            worktreeRootPath = "/repo/skein",
            projectRootPath = "/repo/skein",
        )
        assertEquals(
            ".skein/inbox/shot.png",
            resolveUserBubbleImageFetchPath(
                ContextAttachment(kind = "image", path = ".skein/inbox/shot.png"),
                ctx,
            ),
        )
        assertEquals(
            "docs/shot.jpg",
            resolveUserBubbleImageFetchPath(
                ContextAttachment(kind = ProtocolConstants.ATTACHMENT_FILE, path = "./docs/shot.jpg"),
                ctx,
            ),
        )
        assertNull(
            resolveUserBubbleImageFetchPath(
                ContextAttachment(kind = "image", path = "../secret.png"),
                ctx,
            ),
        )
        assertNull(
            resolveUserBubbleImageFetchPath(
                ContextAttachment(kind = "image", path = "https://example.com/tracker.png"),
                ctx,
            ),
        )
    }

    @Test
    fun `tree connector, done check circle, and user bubble image strip use zero raw colors and stay KMP pure`() {
        val rawColorRegex = Regex("""\bColor\s*\(|\bColor\.(Red|Green|Blue|Yellow|Cyan|Magenta|Gray|DarkGray|LightGray|White|Black)\b""")
        val forbiddenImportRegex = Regex("""^\s*import\s+(android|java)\.""", RegexOption.MULTILINE)

        val expressiveSrc = locateRepoFile(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/components/SkeinExpressive.kt",
        ).readText(Charsets.UTF_8)
        assertTrue("SkeinExpressive.kt must define SkeinTreeConnector", expressiveSrc.contains("fun SkeinTreeConnector("))
        assertTrue("SkeinExpressive.kt must define SkeinDoneCheckCircle", expressiveSrc.contains("fun SkeinDoneCheckCircle("))
        assertTrue("SkeinExpressive.kt must define SkeinApprovalQuestionCircle", expressiveSrc.contains("fun SkeinApprovalQuestionCircle("))
        assertFalse("SkeinExpressive.kt must contain zero raw Color literals", rawColorRegex.containsMatchIn(expressiveSrc))
        assertFalse("SkeinExpressive.kt must contain zero android/java imports", forbiddenImportRegex.containsMatchIn(expressiveSrc))

        val sessionsSrc = locateRepoFile(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/SessionsScreen.kt",
        ).readText(Charsets.UTF_8)
        assertTrue("SessionsScreen.kt must wire SkeinTreeConnector", sessionsSrc.contains("SkeinTreeConnector("))
        assertTrue("SessionsScreen.kt must wire SkeinDoneCheckCircle", sessionsSrc.contains("SkeinDoneCheckCircle("))
        assertTrue("SessionsScreen.kt must wire SkeinApprovalQuestionCircle", sessionsSrc.contains("SkeinApprovalQuestionCircle("))
        assertTrue("SessionsScreen.kt must preserve branch/worktree line", sessionsSrc.contains("Icons.Outlined.AccountTree"))
        assertFalse("SessionsScreen.kt must contain zero raw Color literals", rawColorRegex.containsMatchIn(sessionsSrc))
        assertFalse("SessionsScreen.kt must contain zero android/java imports", forbiddenImportRegex.containsMatchIn(sessionsSrc))

        val stripSrc = locateRepoFile(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/components/UserBubbleImageStrip.kt",
        ).readText(Charsets.UTF_8)
        assertTrue("UserBubbleImageStrip.kt must reuse MarkdownZoomImageDialog", stripSrc.contains("MarkdownZoomImageDialog("))
        assertFalse("UserBubbleImageStrip.kt must contain zero raw Color literals", rawColorRegex.containsMatchIn(stripSrc))
        assertFalse("UserBubbleImageStrip.kt must contain zero android/java imports", forbiddenImportRegex.containsMatchIn(stripSrc))
    }
}
