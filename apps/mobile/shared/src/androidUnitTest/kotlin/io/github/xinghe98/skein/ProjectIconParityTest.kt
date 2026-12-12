package io.github.xinghe98.skein

import io.github.xinghe98.skein.platform.ProjectIconBitmapCache
import io.github.xinghe98.skein.platform.decodeBase64Strict
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolJson
import org.junit.After
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

class ProjectIconParityTest {

    companion object {
        private const val ONE_BY_ONE_PNG_BASE64 =
            "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
    }

    @Before
    fun setUp() {
        ProjectIconBitmapCache.clearForTest()
    }

    @After
    fun tearDown() {
        ProjectIconBitmapCache.clearForTest()
    }

    @Test
    fun `project DTO decodes optional icon fields from daemon JSON`() {
        val wireJson = """
            {
              "id": "proj-skein",
              "host_id": "host-local",
              "name": "skein",
              "root_path": "/workspace/skein",
              "default_branch": "main",
              "icon_png_base64": "$ONE_BY_ONE_PNG_BASE64",
              "icon_hash": "0123456789abcdef",
              "icon_source": "assets/logo.png",
              "created_at": "2026-12-12T00:00:00Z",
              "updated_at": "2026-12-12T10:00:00Z"
            }
        """.trimIndent()

        val project = ProtocolJson.decodeFromString<Project>(wireJson)
        assertEquals("proj-skein", project.id)
        assertEquals("host-local", project.hostId)
        assertEquals("skein", project.name)
        assertEquals("/workspace/skein", project.rootPath)
        assertEquals("main", project.defaultBranch)
        assertEquals(ONE_BY_ONE_PNG_BASE64, project.iconPngBase64)
        assertEquals("0123456789abcdef", project.iconHash)
        assertEquals("assets/logo.png", project.iconSource)
    }

    @Test
    fun `project DTO defaults icon fields to empty strings for legacy daemon JSON`() {
        val legacyJson = """
            {
              "id": "proj-legacy",
              "host_id": "host-old",
              "name": "legacy-app",
              "root_path": "/srv/legacy-app",
              "default_branch": "master",
              "created_at": "2026-01-01T00:00:00Z",
              "updated_at": "2026-01-02T00:00:00Z"
            }
        """.trimIndent()

        val project = ProtocolJson.decodeFromString<Project>(legacyJson)
        assertEquals("proj-legacy", project.id)
        assertEquals("legacy-app", project.name)
        assertEquals("", project.iconPngBase64)
        assertEquals("", project.iconHash)
        assertEquals("", project.iconSource)
    }

    @Test
    fun `decodeBase64Strict decodes padded unpadded whitespace-wrapped and PNG payloads`() {
        assertArrayEquals("M".encodeToByteArray(), decodeBase64Strict("TQ=="))
        assertArrayEquals("M".encodeToByteArray(), decodeBase64Strict("TQ"))
        assertArrayEquals("Ma".encodeToByteArray(), decodeBase64Strict("TWE="))
        assertArrayEquals("Ma".encodeToByteArray(), decodeBase64Strict("TWE"))
        assertArrayEquals("Man".encodeToByteArray(), decodeBase64Strict("TWFu"))
        assertArrayEquals(
            byteArrayOf(0xFB.toByte(), 0xEF.toByte(), 0xBE.toByte()),
            decodeBase64Strict("++++"),
        )
        assertArrayEquals(
            byteArrayOf(0xFF.toByte(), 0xFF.toByte(), 0xFF.toByte()),
            decodeBase64Strict("////"),
        )

        val wrappedPng = "  \r\n" + ONE_BY_ONE_PNG_BASE64.chunked(24).joinToString("\n\t ") + "  "
        val pngBytes = decodeBase64Strict(wrappedPng)
        assertNotNull("Expected valid 1x1 PNG Base64 to decode", pngBytes)
        val bytes = pngBytes!!
        assertTrue("Decoded PNG must include 8-byte header", bytes.size >= 8)
        val expectedHeader = byteArrayOf(
            0x89.toByte(),
            0x50,
            0x4E,
            0x47,
            0x0D,
            0x0A,
            0x1A,
            0x0A,
        )
        assertArrayEquals(expectedHeader, bytes.copyOfRange(0, 8))
    }

    @Test
    fun `decodeBase64Strict rejects empty invalid characters and malformed lengths`() {
        assertNull(decodeBase64Strict(""))
        assertNull(decodeBase64Strict("   \r\n\t  "))
        assertNull(decodeBase64Strict("="))
        assertNull(decodeBase64Strict("=="))
        assertNull(decodeBase64Strict("===="))
        assertNull(decodeBase64Strict("A"))
        assertNull(decodeBase64Strict("AAAAA"))
        assertNull(decodeBase64Strict("TQ="))
        assertNull(decodeBase64Strict("A==="))
        assertNull(decodeBase64Strict("T=Q="))
        assertNull(decodeBase64Strict("TW-u"))
        assertNull(decodeBase64Strict("TW_u"))
        assertNull(decodeBase64Strict("TW!u"))
        assertNull(decodeBase64Strict("TWFu="))
    }

    @Test
    fun `ProjectIconBitmapCache handles empty and invalid payloads without throwing`() {
        assertNull(ProjectIconBitmapCache.getOrDecode("", ""))
        assertNull(ProjectIconBitmapCache.getOrDecode("hash-empty", "   "))
        assertEquals(0, ProjectIconBitmapCache.sizeForTest())

        // Invalid Base64 is safely cached as a null decode result without throwing.
        assertNull(ProjectIconBitmapCache.getOrDecode("hash-bad", "!!!not-base64!!!"))
        assertEquals(1, ProjectIconBitmapCache.sizeForTest())
        assertTrue(ProjectIconBitmapCache.containsKeyForTest("hash-bad"))

        // Blank hash falls back to deterministic content hash + length key.
        val fallbackPayload = "!!!fallback-corrupt!!!"
        val expectedKey = "${fallbackPayload.hashCode()}:${fallbackPayload.length}"
        assertNull(ProjectIconBitmapCache.getOrDecode("", fallbackPayload))
        assertTrue(ProjectIconBitmapCache.containsKeyForTest(expectedKey))
    }

    @Test
    fun `ProjectIconBitmapCache enforces bounded 128-entry eviction for distinct hashes`() {
        val totalInserted = ProjectIconBitmapCache.MAX_ENTRIES + 32
        for (i in 0 until totalInserted) {
            ProjectIconBitmapCache.getOrDecode(
                iconHash = "hash-$i",
                iconPngBase64 = ONE_BY_ONE_PNG_BASE64,
            )
        }

        assertEquals(ProjectIconBitmapCache.MAX_ENTRIES, ProjectIconBitmapCache.sizeForTest())
        for (evicted in 0 until 32) {
            assertFalse(
                "Expected oldest entry hash-$evicted to be evicted",
                ProjectIconBitmapCache.containsKeyForTest("hash-$evicted"),
            )
        }
        for (retained in 32 until totalInserted) {
            assertTrue(
                "Expected recent entry hash-$retained to remain cached",
                ProjectIconBitmapCache.containsKeyForTest("hash-$retained"),
            )
        }
    }
}
