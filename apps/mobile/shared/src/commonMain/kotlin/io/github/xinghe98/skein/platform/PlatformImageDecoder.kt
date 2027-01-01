package io.github.xinghe98.skein.platform

import androidx.compose.ui.graphics.ImageBitmap
import io.github.xinghe98.skein.protocol.ContextAttachment
import io.github.xinghe98.skein.protocol.ProtocolConstants
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withPermit

/**
 * Decodes raw encoded image bytes into a platform [ImageBitmap], returning `null`
 * if the bytes are empty or corrupt.
 */
expect fun decodePngToImageBitmap(bytes: ByteArray): ImageBitmap?

/**
 * Decodes raw encoded image bytes downsampled so the longest edge fits within [maxDimensionPx],
 * returning `null` if the bytes are empty or corrupt.
 */
expect fun decodeImageBitmapDownsampled(bytes: ByteArray, maxDimensionPx: Int): ImageBitmap?


private val imageDecodePermits = Semaphore(2)

internal suspend fun <T> withImageDecodePermit(block: suspend () -> T): T =
    imageDecodePermits.withPermit { block() }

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
 * Bounded LRU cross-platform in-memory cache of decoded project logo [ImageBitmap]s.
 *
 * Also caches failed (`null`) decodes so Compose recompositions never repeatedly
 * re-attempt decoding corrupt payloads.
 */
object ProjectIconBitmapCache {
    internal const val MAX_ENTRIES: Int = 128
    internal const val MAX_TOTAL_BYTES: Long = 8L * 1024L * 1024L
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

    private fun estimateBitmapBytes(bitmap: ImageBitmap?): Long =
        if (bitmap == null) 0L else estimateDimensionsBytes(bitmap.width, bitmap.height)

    internal fun cacheKey(iconHash: String, iconPngBase64: String): String =
        iconHash.ifBlank { "${iconPngBase64.hashCode()}:${iconPngBase64.length}" }

    fun getOrDecode(iconHash: String, iconPngBase64: String): ImageBitmap? {
        if (iconPngBase64.isBlank()) return null
        val key = cacheKey(iconHash, iconPngBase64)
        val cached = lock.withLock {
            val existing = entries.remove(key)
            if (existing != null) {
                entries[key] = existing
            }
            existing
        }
        if (cached != null) return cached.bitmap

        val decoded = decodeBase64Strict(iconPngBase64)?.let { bytes ->
            decodePngToImageBitmap(bytes)
        }
        val byteSize = estimateBitmapBytes(decoded)

        return lock.withLock {
            val existing = entries.remove(key)
            if (existing != null) {
                entries[key] = existing
                existing.bitmap
            } else {
                insertNewLocked(key = key, bitmap = decoded, byteSize = byteSize)
            }
        }
    }

    private fun insertNewLocked(
        key: String,
        bitmap: ImageBitmap?,
        byteSize: Long,
    ): ImageBitmap? {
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

    fun clear() {
        lock.withLock {
            entries.clear()
            totalBytes = 0L
        }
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
            val existing = entries.remove(key)
            if (existing != null) {
                totalBytes = (totalBytes - existing.byteSize).coerceAtLeast(0L)
            }
            insertNewLocked(key = key, bitmap = bitmap, byteSize = simulatedBytes)
        }
    }

    internal fun touchForTest(key: String): Boolean = lock.withLock {
        val existing = entries.remove(key) ?: return@withLock false
        entries[key] = existing
        true
    }

    internal fun clearForTest() = clear()

    internal fun sizeForTest(): Int = lock.withLock { entries.size }

    internal fun totalBytesForTest(): Long = lock.withLock { totalBytes }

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

    private class BitmapByteRef(
        val bitmap: ImageBitmap,
        val byteSize: Long,
        var refCount: Int,
    )

    private class CachedBitmap(
        val bitmap: ImageBitmap?,
        val byteSize: Long,
        val byteRef: BitmapByteRef? = null,
    )

    private val lock = PlatformLock()
    private val inFlightLocks = HashMap<String, PlatformLock>()
    private val entries = LinkedHashMap<String, CachedBitmap>()
    private val bitmapRefs = ArrayList<BitmapByteRef>()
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

    fun get(key: String): ImageBitmap? = lock.withLock {
        val v = entries.remove(key) ?: return@withLock null
        entries[key] = v
        v.bitmap
    }

    fun contains(key: String): Boolean = lock.withLock { entries.containsKey(key) }

    fun putDecoded(key: String, bitmap: ImageBitmap): ImageBitmap {
        if (key.isBlank()) return bitmap
        val estimatedBytes = estimateBitmapBytes(bitmap)
        return lock.withLock {
            insertLocked(key = key, bitmap = bitmap, byteSize = estimatedBytes)
        } ?: bitmap
    }

    fun putAndDecode(
        key: String,
        bytes: ByteArray,
        maxDimensionPx: Int = 2048,
    ): ImageBitmap? {
        if (key.isBlank()) return null
        val cached = lock.withLock {
            val existing = entries.remove(key)
            if (existing != null) {
                entries[key] = existing
            }
            existing
        }
        if (cached != null) return cached.bitmap

        val keyLock = lock.withLock { inFlightLocks.getOrPut(key) { PlatformLock() } }
        try {
            return keyLock.withLock {
                val again = lock.withLock {
                    val existing = entries.remove(key)
                    if (existing != null) {
                        entries[key] = existing
                    }
                    existing
                }
                if (again != null) return@withLock again.bitmap
                val effectiveMaxDim = maxDimensionPx.coerceIn(64, 2048)
                val decoded = if (bytes.isEmpty()) null else decodeImageBitmapDownsampled(bytes, effectiveMaxDim)
                if (decoded == null) {
                    null
                } else {
                    putDecoded(key = key, bitmap = decoded)
                }
            }
        } finally {
            lock.withLock {
                if (inFlightLocks[key] === keyLock) {
                    inFlightLocks.remove(key)
                }
            }
        }
    }

    private fun findBitmapRefLocked(bitmap: ImageBitmap): BitmapByteRef? {
        for (i in 0 until bitmapRefs.size) {
            val ref = bitmapRefs[i]
            if (ref.bitmap === bitmap) {
                return ref
            }
        }
        return null
    }

    private fun releaseEntryBytesLocked(removed: CachedBitmap) {
        val ref = removed.byteRef
        if (ref != null) {
            ref.refCount -= 1
            if (ref.refCount <= 0) {
                bitmapRefs.remove(ref)
                totalBytes = (totalBytes - ref.byteSize).coerceAtLeast(0L)
            }
        } else {
            totalBytes = (totalBytes - removed.byteSize).coerceAtLeast(0L)
        }
    }

    private fun insertLocked(
        key: String,
        bitmap: ImageBitmap?,
        byteSize: Long,
    ): ImageBitmap? {
        val clampedBytes = byteSize.coerceAtLeast(0L)
        val existing = entries.remove(key)
        if (existing != null) {
            val sameEntry = if (bitmap != null && existing.bitmap != null) {
                existing.bitmap === bitmap
            } else {
                existing.bitmap == null && bitmap == null && existing.byteSize == clampedBytes
            }
            if (sameEntry) {
                entries[key] = existing
                return existing.bitmap
            }
            releaseEntryBytesLocked(existing)
        }
        val existingRef = if (bitmap != null) findBitmapRefLocked(bitmap) else null
        val addedBytes = if (existingRef != null) 0L else clampedBytes
        if (addedBytes > MAX_TOTAL_BYTES) {
            return bitmap
        }
        while (
            entries.isNotEmpty() &&
            (entries.size >= MAX_ENTRIES || (addedBytes > 0L && totalBytes + addedBytes > MAX_TOTAL_BYTES))
        ) {
            val oldestKey = entries.keys.firstOrNull() ?: break
            val removed = entries.remove(oldestKey)
            if (removed != null) {
                releaseEntryBytesLocked(removed)
            }
        }
        val ref = when {
            existingRef != null -> {
                existingRef.refCount += 1
                existingRef
            }
            bitmap != null -> {
                val created = BitmapByteRef(bitmap = bitmap, byteSize = clampedBytes, refCount = 1)
                bitmapRefs.add(created)
                totalBytes += clampedBytes
                created
            }
            else -> {
                totalBytes += clampedBytes
                null
            }
        }
        entries[key] = CachedBitmap(bitmap = bitmap, byteSize = clampedBytes, byteRef = ref)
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
            bitmapRefs.clear()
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
                    releaseEntryBytesLocked(removed)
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
    "svg",
    "heic",
    "heif",
    "avif",
)

/**
 * Reports whether [att] represents an image attachment suitable for inline thumbnail preview.
 * Session mentions (`kind == "session"`) and role mentions (`kind == "role"`) are never treated as images.
 */
internal fun isImageContextAttachment(att: ContextAttachment): Boolean {
    val kind = att.kind.trim()
    if (kind.equals(ProtocolConstants.ATTACHMENT_SESSION, ignoreCase = true)) return false
    if (kind.equals(ProtocolConstants.CONTEXT_ATTACHMENT_ROLE, ignoreCase = true)) return false
    if (kind.equals("image", ignoreCase = true)) return true
    if (att.content.trimStart().startsWith("data:image/", ignoreCase = true)) return true
    val norm = att.path.trim().replace('\\', '/')
    if (norm.isEmpty()) return false
    val base = norm.trimEnd('/').substringAfterLast('/')
    val ext = base.substringAfterLast('.', "").lowercase()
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
    if (content.isEmpty()) return null
    var start = 0
    var end = content.length
    while (start < end && isInlineAsciiWhitespace(content[start])) start++
    while (end > start && isInlineAsciiWhitespace(content[end - 1])) end--
    if (start >= end) return null

    if (regionStartsWithIgnoreCase(content, start, end, "data:")) {
        if (!regionStartsWithIgnoreCase(content, start, end, "data:image/")) return null
        val commaIdx = content.indexOf(',', start)
        if (commaIdx < 0 || commaIdx >= end - 1) return null
        if (!regionContainsIgnoreCase(content, start, commaIdx, ";base64")) return null
        var payloadStart = commaIdx + 1
        var payloadEnd = end
        while (payloadStart < payloadEnd && isInlineAsciiWhitespace(content[payloadStart])) payloadStart++
        while (payloadEnd > payloadStart && isInlineAsciiWhitespace(content[payloadEnd - 1])) payloadEnd--
        if (payloadStart >= payloadEnd) return null
        if (nonWhitespaceCount(content, payloadStart, payloadEnd) > MAX_INLINE_BASE64_CHARS) return null
        return decodeBase64Strict(content.substring(payloadStart, payloadEnd))
    }

    if (nonWhitespaceCount(content, start, end) > MAX_INLINE_BASE64_CHARS) return null
    val decoded = decodeBase64Strict(content.substring(start, end)) ?: return null
    return if (hasKnownImageMagicBytes(decoded)) decoded else null
}

private const val MAX_INLINE_BASE64_CHARS: Int = 14_000_000

private fun isInlineAsciiWhitespace(ch: Char): Boolean =
    ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r'

private fun nonWhitespaceCount(value: String, start: Int, end: Int): Int {
    var count = 0
    for (i in start until end) {
        if (!isInlineAsciiWhitespace(value[i])) count++
    }
    return count
}

private fun regionStartsWithIgnoreCase(value: String, start: Int, end: Int, prefix: String): Boolean {
    if (end - start < prefix.length) return false
    for (i in prefix.indices) {
        if (!value[start + i].equals(prefix[i], ignoreCase = true)) return false
    }
    return true
}

private fun regionContainsIgnoreCase(value: String, start: Int, end: Int, needle: String): Boolean {
    if (needle.isEmpty() || end - start < needle.length) return false
    val last = end - needle.length
    var i = start
    while (i <= last) {
        var matched = true
        for (j in needle.indices) {
            if (!value[i + j].equals(needle[j], ignoreCase = true)) {
                matched = false
                break
            }
        }
        if (matched) return true
        i++
    }
    return false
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

internal fun fnv1a64Hex(input: String): String {
    var hash = -3750763034362895579L // 0xcbf29ce484222325
    val prime = 1099511628211L       // 0x100000001b3
    for (i in 0 until input.length) {
        val code = input[i].code
        hash = hash xor (code and 0xFF).toLong()
        hash *= prime
        if (code > 0xFF) {
            hash = hash xor ((code ushr 8) and 0xFF).toLong()
            hash *= prime
        }
    }
    val hexChars = "0123456789abcdef"
    return buildString(16) {
        for (shift in 60 downTo 0 step 4) {
            append(hexChars[((hash ushr shift) and 0xFL).toInt()])
        }
    }
}

internal fun inlineContentImageCacheKey(prefix: String, content: String): String =
    "$prefix|inline-${fnv1a64Hex(content)}-${content.length}"

internal fun optimisticImageCacheKey(path: String): String =
    "optimistic|${path.trim()}"

private const val OPTIMISTIC_PRECACHE_THUMB_MAX_DIM_PX: Int = 512
private const val THUMB_512_CACHE_SUFFIX: String = "|thumb512"
private const val THUMB_768_CACHE_SUFFIX: String = "|thumb768"

/**
 * Pre-populates [WorkspaceImageBitmapCache] with decoded inline image bytes right when sending a
 * turn so optimistic user bubbles render thumbnails immediately even after the Go bridge strips
 * raw base64 payloads from mobile snapshots.
 *
 * Each image attachment is decoded at most ONCE and aliased across workspace + optimistic keys
 * without multiplying byte accounting.
 */
internal fun preCacheOptimisticImageAttachments(
    hostId: String,
    projectId: String,
    worktreeId: String,
    attachments: List<ContextAttachment>,
    decoder: (ByteArray) -> ImageBitmap? = { bytes ->
        decodeImageBitmapDownsampled(bytes, OPTIMISTIC_PRECACHE_THUMB_MAX_DIM_PX)
    },
): Int {
    if (attachments.isEmpty()) return 0
    var cachedCount = 0
    attachments.forEach { att ->
        if (!isImageContextAttachment(att) || att.content.isBlank()) return@forEach
        val bytes = decodeInlineAttachmentImageBytes(att.content) ?: return@forEach
        val rawPath = att.path.trim()
        val normalizedPath = rawPath.replace('\\', '/').removePrefix("./").trim()
        val aliasKeys = LinkedHashSet<String>()
        if (rawPath.isNotEmpty()) {
            aliasKeys += WorkspaceImageBitmapCache.cacheKey(hostId, projectId, worktreeId, rawPath)
            if (normalizedPath.isNotEmpty() && normalizedPath != rawPath) {
                aliasKeys += WorkspaceImageBitmapCache.cacheKey(hostId, projectId, worktreeId, normalizedPath)
            }
            aliasKeys += optimisticImageCacheKey(rawPath)
            if (normalizedPath.isNotEmpty() && normalizedPath != rawPath) {
                aliasKeys += optimisticImageCacheKey(normalizedPath)
            }
        } else {
            aliasKeys += inlineContentImageCacheKey("optimistic", att.content)
        }
        val thumbAliasKeys = aliasKeys.flatMap { key ->
            listOf(key + THUMB_512_CACHE_SUFFIX, key + THUMB_768_CACHE_SUFFIX)
        }
        val existingBitmap = (aliasKeys + thumbAliasKeys).firstNotNullOfOrNull { WorkspaceImageBitmapCache.get(it) }
        val bitmap = existingBitmap ?: decoder(bytes) ?: return@forEach
        // Alias the exact same ImageBitmap instance across base keys (fallback lookups) and
        // thumbnail-suffixed keys (UserBubbleImageTile's primary lookup). WorkspaceImageBitmapCache
        // deduplicates byte accounting by bitmap identity, so byte cost is counted once.
        aliasKeys.forEach { aliasKey ->
            WorkspaceImageBitmapCache.putDecoded(key = aliasKey, bitmap = bitmap)
        }
        thumbAliasKeys.forEach { thumbKey ->
            WorkspaceImageBitmapCache.putDecoded(key = thumbKey, bitmap = bitmap)
        }
        cachedCount += 1
    }
    return cachedCount
}
