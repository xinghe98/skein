package io.github.xinghe98.skein

import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.ImageBitmapConfig
import androidx.compose.ui.graphics.colorspace.ColorSpace
import androidx.compose.ui.graphics.colorspace.ColorSpaces
import io.github.xinghe98.skein.platform.WorkspaceImageBitmapCache
import io.github.xinghe98.skein.platform.optimisticImageCacheKey
import io.github.xinghe98.skein.platform.preCacheOptimisticImageAttachments
import io.github.xinghe98.skein.protocol.ContextAttachment
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

class AndroidBridgeHardeningTest {

    private val samplePngBase64 =
        "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+X2dIAAAAASUVORK5CYII="

    @Before
    fun setUp() {
        WorkspaceImageBitmapCache.clearForTest()
    }

    @After
    fun tearDown() {
        WorkspaceImageBitmapCache.clearForTest()
    }

    private fun fakeBitmap(w: Int = 32, h: Int = 32): ImageBitmap = object : ImageBitmap {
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
    fun optimisticPreCachePopulatesThumbSuffixedAliasesWithoutMultiplyingBytesOrDecodes() {
        val attachment = ContextAttachment(
            kind = "image",
            path = "shots/a.png",
            content = "data:image/png;base64,$samplePngBase64",
        )
        var decodeCalls = 0
        val bmp = fakeBitmap(32, 32)
        val cached = preCacheOptimisticImageAttachments(
            hostId = "h1",
            projectId = "p1",
            worktreeId = "w1",
            attachments = listOf(attachment),
            decoder = {
                decodeCalls++
                bmp
            },
        )
        assertEquals(1, cached)
        assertEquals(1, decodeCalls)

        val wsKey = WorkspaceImageBitmapCache.cacheKey("h1", "p1", "w1", "shots/a.png")
        val optKey = optimisticImageCacheKey("shots/a.png")
        val keys = listOf(
            wsKey,
            optKey,
            "$wsKey|thumb512",
            "$wsKey|thumb768",
            "$optKey|thumb512",
            "$optKey|thumb768",
        )
        for (k in keys) {
            assertTrue("Expected cached alias $k", WorkspaceImageBitmapCache.contains(k))
            assertSame("Alias must reuse identical bitmap instance", bmp, WorkspaceImageBitmapCache.get(k))
        }
        assertEquals(
            "Aliasing the same ImageBitmap must only count its bytes once",
            32L * 32L * 4L,
            WorkspaceImageBitmapCache.totalBytesForTest(),
        )
    }
}
