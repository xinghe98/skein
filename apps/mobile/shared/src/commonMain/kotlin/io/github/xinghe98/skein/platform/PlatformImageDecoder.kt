package io.github.xinghe98.skein.platform

import androidx.compose.ui.graphics.ImageBitmap
import io.github.xinghe98.skein.protocol.ContextAttachment
import io.github.xinghe98.skein.protocol.ProtocolConstants

/**
 * Decodes raw encoded PNG bytes into a platform [ImageBitmap], returning `null`
 * if the bytes are empty or corrupt.
 */
expect fun decodePngToImageBitmap(bytes: ByteArray): ImageBitmap?

/**
 * Pure Kotlin RFC 4648 standard Base64 (`+`/`/`) decoder with zero experimental APIs.
 *
 * - Ignores ASCII whitespace (`' '`, `'\t'`, `'\n'`, `'\r'`).
 * - Accepts optional trailing `'='` padding (when present, total non-whitespace length must be a multiple of 4).
 * - Returns `null` on empty input, invalid characters, misplaced padding, or invalid length (`len % 4 == 1`).
 */
internal fun decodeBase64Strict(input: String): ByteArray? {
    if (input.isEmpty()) return null

    var dataCount = 0
    var padCount = 0
    for (i in 0 until input.length) {
        val ch = input[i]
        if (ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r') continue
        if (ch == '=') {
            padCount += 1
            if (padCount > 2) return null
        } else {
            if (padCount > 0) return null
            if (base64CharValue(ch) < 0) return null
            dataCount += 1
        }
    }

    if (dataCount == 0) return null
    val rem = dataCount % 4
    if (rem == 1) return null
    if (padCount > 0 && (dataCount + padCount) % 4 != 0) return null

    val tailBytes = when (rem) {
        0 -> 0
        2 -> 1
        3 -> 2
        else -> return null
    }
    val out = ByteArray((dataCount / 4) * 3 + tailBytes)

    var acc = 0
    var bits = 0
    var outIdx = 0
    for (i in 0 until input.length) {
        val ch = input[i]
        if (ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r') continue
        if (ch == '=') break
        val value = base64CharValue(ch)
        acc = (acc shl 6) or value
        bits += 6
        if (bits >= 8) {
            bits -= 8
            out[outIdx++] = ((acc ushr bits) and 0xFF).toByte()
            acc = acc and ((1 shl bits) - 1)
        }
    }
    return out
}

private fun base64CharValue(ch: Char): Int = when (ch) {
    in 'A'..'Z' -> ch.code - 'A'.code
    in 'a'..'z' -> ch.code - 'a'.code + 26
    in '0'..'9' -> ch.code - '0'.code + 52
    '+' -> 62
    '/' -> 63
    else -> -1
}

/**
 * Bounded cross-platform in-memory cache of decoded project logo [ImageBitmap]s.
 *
 * Also caches failed (`null`) decodes so Compose recompositions never repeatedly
 * re-attempt decoding corrupt payloads.
 */
object ProjectIconBitmapCache {
    internal const val MAX_ENTRIES: Int = 128

    private class CachedBitmap(val bitmap: ImageBitmap?)

    private val lock = PlatformLock()
    private val entries = LinkedHashMap<String, CachedBitmap>()

    internal fun cacheKey(iconHash: String, iconPngBase64: String): String =
        iconHash.ifBlank { "${iconPngBase64.hashCode()}:${iconPngBase64.length}" }

    fun getOrDecode(iconHash: String, iconPngBase64: String): ImageBitmap? {
        if (iconPngBase64.isBlank()) return null
        val key = cacheKey(iconHash, iconPngBase64)
        val cached = lock.withLock { entries[key] }
        if (cached != null) return cached.bitmap

        val decoded = decodeBase64Strict(iconPngBase64)?.let { bytes ->
            decodePngToImageBitmap(bytes)
        }

        return lock.withLock {
            val existing = entries[key]
            if (existing != null) {
                existing.bitmap
            } else {
                while (entries.size >= MAX_ENTRIES) {
                    val oldestKey = entries.keys.firstOrNull() ?: break
                    entries.remove(oldestKey)
                }
                entries[key] = CachedBitmap(decoded)
                decoded
            }
        }
    }

    fun clear() {
        lock.withLock {
            entries.clear()
        }
    }

    internal fun clearForTest() = clear()

    internal fun sizeForTest(): Int = lock.withLock { entries.size }

    internal fun containsKeyForTest(key: String): Boolean = lock.withLock { entries.containsKey(key) }
}

/**
 * Bounded cross-platform in-memory cache of decoded workspace image [ImageBitmap]s
 * (PNG / JPEG / WebP / GIF), keyed by `"$hostId|$projectId|$worktreeId|$path"`.
 */
object WorkspaceImageBitmapCache {
    internal const val MAX_ENTRIES: Int = 64
    internal const val MAX_TOTAL_BYTES: Long = 48L * 1024L * 1024L
    private const val BYTES_PER_PIXEL: Long = 4L

    private class CachedBitmap(
        val bitmap: ImageBitmap?,
        val byteSize: Long,
    )

    private val lock = PlatformLock()
    private val entries = LinkedHashMap<String, CachedBitmap>()
    private var totalBytes: Long = 0L

    internal fun estimateDimensionsBytes(width: Int, height: Int): Long {
        if (width <= 0 || height <= 0) return 0L
        return width.toLong() * height.toLong() * BYTES_PER_PIXEL
    }

    internal fun estimateBitmapBytes(bitmap: ImageBitmap?): Long =
        if (bitmap == null) 0L else estimateDimensionsBytes(bitmap.width, bitmap.height)

    fun cacheKey(
        hostId: String,
        projectId: String,
        worktreeId: String,
        path: String,
    ): String = "$hostId|$projectId|$worktreeId|$path"

    fun get(key: String): ImageBitmap? = lock.withLock { entries[key]?.bitmap }

    fun contains(key: String): Boolean = lock.withLock { entries.containsKey(key) }

    fun putAndDecode(key: String, bytes: ByteArray): ImageBitmap? {
        if (key.isBlank()) return null
        val cached = lock.withLock { entries[key] }
        if (cached != null) return cached.bitmap

        val decoded = if (bytes.isEmpty()) null else decodePngToImageBitmap(bytes)
        val estimatedBytes = estimateBitmapBytes(decoded)

        return lock.withLock {
            insertLocked(key = key, bitmap = decoded, byteSize = estimatedBytes)
        }
    }

    private fun insertLocked(
        key: String,
        bitmap: ImageBitmap?,
        byteSize: Long,
    ): ImageBitmap? {
        val existing = entries[key]
        if (existing != null) {
            return existing.bitmap
        }
        val clampedBytes = byteSize.coerceAtLeast(0L)
        if (clampedBytes > MAX_TOTAL_BYTES) {
            return bitmap
        }
        while (
            entries.isNotEmpty() &&
            (entries.size >= MAX_ENTRIES || (clampedBytes > 0L && totalBytes + clampedBytes > MAX_TOTAL_BYTES))
        ) {
            val oldestKey = entries.keys.firstOrNull() ?: break
            val removed = entries.remove(oldestKey)
            if (removed != null) {
                totalBytes = (totalBytes - removed.byteSize).coerceAtLeast(0L)
            }
        }
        entries[key] = CachedBitmap(bitmap = bitmap, byteSize = clampedBytes)
        totalBytes += clampedBytes
        return bitmap
    }

    internal fun putSizedEntryForTest(
        key: String,
        width: Int,
        height: Int,
        bitmap: ImageBitmap? = null,
    ) {
        if (key.isBlank()) return
        val simulatedBytes = estimateDimensionsBytes(width, height)
        lock.withLock {
            insertLocked(key = key, bitmap = bitmap, byteSize = simulatedBytes)
        }
    }

    fun clear() {
        lock.withLock {
            entries.clear()
            totalBytes = 0L
        }
    }

    fun trimToMaxBytes(maxBytes: Long) {
        val target = maxBytes.coerceAtLeast(0L)
        lock.withLock {
            while (entries.isNotEmpty() && totalBytes > target) {
                val oldestKey = entries.keys.firstOrNull() ?: break
                val removed = entries.remove(oldestKey)
                if (removed != null) {
                    totalBytes = (totalBytes - removed.byteSize).coerceAtLeast(0L)
                }
            }
        }
    }

    internal fun clearForTest() = clear()

    internal fun sizeForTest(): Int = lock.withLock { entries.size }

    internal fun totalBytesForTest(): Long = lock.withLock { totalBytes }
}

private val INLINE_IMAGE_ATTACHMENT_EXTENSIONS = setOf(
    "png",
    "jpg",
    "jpeg",
    "webp",
    "gif",
    "bmp",
    "heic",
    "heif",
    "avif",
)

/**
 * Reports whether [att] represents an image attachment suitable for inline thumbnail preview.
 * Session mentions (`kind == "session"`) and role mentions (`kind == "role"`) are never treated as images.
 */
internal fun isImageContextAttachment(att: ContextAttachment): Boolean {
    if (att.kind.equals(ProtocolConstants.ATTACHMENT_SESSION, ignoreCase = true)) return false
    if (att.kind.equals(ProtocolConstants.CONTEXT_ATTACHMENT_ROLE, ignoreCase = true)) return false
    if (att.kind.equals("image", ignoreCase = true)) return true
    if (att.content.trimStart().startsWith("data:image/", ignoreCase = true)) return true
    val ext = att.path.substringAfterLast('.', "").lowercase()
    return ext in INLINE_IMAGE_ATTACHMENT_EXTENSIONS
}

/**
 * Splits a user message's attachments into `(imageAttachments, nonImageAttachments)` while
 * preserving original order within each group.
 */
internal fun partitionUserBubbleAttachments(
    attachments: List<ContextAttachment>,
): Pair<List<ContextAttachment>, List<ContextAttachment>> {
    if (attachments.isEmpty()) return emptyList<ContextAttachment>() to emptyList()
    val images = mutableListOf<ContextAttachment>()
    val others = mutableListOf<ContextAttachment>()
    attachments.forEach { att ->
        if (isImageContextAttachment(att)) {
            images += att
        } else {
            others += att
        }
    }
    return images to others
}

/**
 * Decodes inline image bytes from either a `data:image/...;base64,...` URI or raw standard Base64
 * encoding a recognized image format (PNG, JPEG, GIF, WebP, BMP, HEIC/HEIF/AVIF).
 * Pure Kotlin Multiplatform implementation with zero `java.*` / `android.*` dependencies.
 */
internal fun decodeInlineAttachmentImageBytes(content: String): ByteArray? {
    val trimmed = content.trim()
    if (trimmed.isEmpty()) return null

    if (trimmed.startsWith("data:", ignoreCase = true)) {
        if (!trimmed.startsWith("data:image/", ignoreCase = true)) return null
        val commaIdx = trimmed.indexOf(',')
        if (commaIdx <= 0 || commaIdx >= trimmed.lastIndex) return null
        val header = trimmed.substring(0, commaIdx)
        if (!header.contains(";base64", ignoreCase = true)) return null
        val payload = trimmed.substring(commaIdx + 1)
        return decodeBase64Strict(payload)
    }

    val decoded = decodeBase64Strict(trimmed) ?: return null
    return if (hasKnownImageMagicBytes(decoded)) decoded else null
}

private fun hasKnownImageMagicBytes(bytes: ByteArray): Boolean {
    if (bytes.size < 2) return false
    // PNG: 89 50 4E 47
    if (bytes.size >= 4 &&
        (bytes[0].toInt() and 0xFF) == 0x89 &&
        (bytes[1].toInt() and 0xFF) == 0x50 &&
        (bytes[2].toInt() and 0xFF) == 0x4E &&
        (bytes[3].toInt() and 0xFF) == 0x47
    ) {
        return true
    }
    // JPEG: FF D8 FF
    if (bytes.size >= 3 &&
        (bytes[0].toInt() and 0xFF) == 0xFF &&
        (bytes[1].toInt() and 0xFF) == 0xD8 &&
        (bytes[2].toInt() and 0xFF) == 0xFF
    ) {
        return true
    }
    // GIF: GIF8
    if (bytes.size >= 4 &&
        (bytes[0].toInt() and 0xFF) == 0x47 &&
        (bytes[1].toInt() and 0xFF) == 0x49 &&
        (bytes[2].toInt() and 0xFF) == 0x46 &&
        (bytes[3].toInt() and 0xFF) == 0x38
    ) {
        return true
    }
    // WebP: RIFF....WEBP
    if (bytes.size >= 12 &&
        (bytes[0].toInt() and 0xFF) == 0x52 &&
        (bytes[1].toInt() and 0xFF) == 0x49 &&
        (bytes[2].toInt() and 0xFF) == 0x46 &&
        (bytes[3].toInt() and 0xFF) == 0x46 &&
        (bytes[8].toInt() and 0xFF) == 0x57 &&
        (bytes[9].toInt() and 0xFF) == 0x45 &&
        (bytes[10].toInt() and 0xFF) == 0x42 &&
        (bytes[11].toInt() and 0xFF) == 0x50
    ) {
        return true
    }
    // BMP: BM
    if ((bytes[0].toInt() and 0xFF) == 0x42 && (bytes[1].toInt() and 0xFF) == 0x4D) {
        return true
    }
    // HEIC / HEIF / AVIF (ISO BMFF): ....ftyp
    if (bytes.size >= 12 &&
        (bytes[4].toInt() and 0xFF) == 0x66 &&
        (bytes[5].toInt() and 0xFF) == 0x74 &&
        (bytes[6].toInt() and 0xFF) == 0x79 &&
        (bytes[7].toInt() and 0xFF) == 0x70
    ) {
        return true
    }
    return false
}

internal fun optimisticImageCacheKey(path: String): String =
    "optimistic|${path.trim()}"

/**
 * Pre-populates [WorkspaceImageBitmapCache] with decoded inline image bytes right when sending a
 * turn so optimistic user bubbles render thumbnails immediately even after the Go bridge strips
 * raw base64 payloads from mobile snapshots.
 */
internal fun preCacheOptimisticImageAttachments(
    hostId: String,
    projectId: String,
    worktreeId: String,
    attachments: List<ContextAttachment>,
): Int {
    if (attachments.isEmpty()) return 0
    var cachedCount = 0
    attachments.forEach { att ->
        if (!isImageContextAttachment(att) || att.content.isBlank()) return@forEach
        val bytes = decodeInlineAttachmentImageBytes(att.content) ?: return@forEach
        val rawPath = att.path.trim()
        val normalizedPath = rawPath.replace('\\', '/').removePrefix("./").trim()
        if (rawPath.isNotEmpty()) {
            WorkspaceImageBitmapCache.putAndDecode(
                key = WorkspaceImageBitmapCache.cacheKey(hostId, projectId, worktreeId, rawPath),
                bytes = bytes,
            )
            if (normalizedPath.isNotEmpty() && normalizedPath != rawPath) {
                WorkspaceImageBitmapCache.putAndDecode(
                    key = WorkspaceImageBitmapCache.cacheKey(hostId, projectId, worktreeId, normalizedPath),
                    bytes = bytes,
                )
            }
            WorkspaceImageBitmapCache.putAndDecode(
                key = optimisticImageCacheKey(rawPath),
                bytes = bytes,
            )
            if (normalizedPath.isNotEmpty() && normalizedPath != rawPath) {
                WorkspaceImageBitmapCache.putAndDecode(
                    key = optimisticImageCacheKey(normalizedPath),
                    bytes = bytes,
                )
            }
            cachedCount += 1
        } else {
            val inlineKey = "optimistic|inline-${att.content.hashCode()}-${att.content.length}"
            WorkspaceImageBitmapCache.putAndDecode(key = inlineKey, bytes = bytes)
            cachedCount += 1
        }
    }
    return cachedCount
}
