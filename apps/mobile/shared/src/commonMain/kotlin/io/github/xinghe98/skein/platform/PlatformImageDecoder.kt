package io.github.xinghe98.skein.platform

import androidx.compose.ui.graphics.ImageBitmap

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
