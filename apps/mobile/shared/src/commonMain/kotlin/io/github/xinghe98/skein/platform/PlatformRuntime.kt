package io.github.xinghe98.skein.platform

import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.protocol.ContextAttachment
import kotlinx.coroutines.CoroutineDispatcher

expect class PlatformLock() {
    fun <T> withLock(block: () -> T): T
}

expect fun currentEpochMillis(): Long

expect fun currentIsoTimestamp(): String

expect fun randomUuidString(): String

expect fun platformDefaultLocale(): String

expect fun platformIoDispatcher(): CoroutineDispatcher

expect object PlatformBuildInfo {
    val versionCode: Long
    val versionName: String
    val targetPlatform: String
    val hasNativeGoCore: Boolean
}

sealed class PlatformInstallResult {
    data object Launched : PlatformInstallResult()
    data object PermissionRequired : PlatformInstallResult()
    data class Failed(val reason: String) : PlatformInstallResult()
}

interface PlatformAppUpdater {
    val canSelfInstall: Boolean
    fun updatesCacheDirPath(): String
    fun installedSigningCertSha256(): String
    fun canRequestPackageInstalls(): Boolean
    fun openUnknownSourcesSettings(): Result<Unit>
    fun installApk(apkPath: String): PlatformInstallResult
    fun openExternalUpdateUrl(url: String): Result<Unit>
}

@Composable
expect fun rememberPlatformAppUpdater(
    onInstallPermissionRefreshed: (Boolean) -> Unit = {},
): PlatformAppUpdater

data class ClipboardPasteResult(
    val attachments: List<ContextAttachment> = emptyList(),
    val text: String? = null,
    val errorMessage: String? = null,
)

interface PlatformClipboard {
    fun copyText(label: String, text: String)
    suspend fun pasteText(): String?
    suspend fun pasteAttachments(locale: String): ClipboardPasteResult = ClipboardPasteResult()
}

@Composable
expect fun rememberPlatformClipboard(): PlatformClipboard

@Composable
expect fun PlatformBackHandler(
    enabled: Boolean = true,
    onBack: () -> Unit,
)

/**
 * Whether this platform relies on in-app interactive leading-edge swipe-back gestures
 * (`true` on iOS; `false` on Android where OS gesture navigation drives [PlatformBackHandler]).
 */
expect val platformInteractiveSwipeBackEnabled: Boolean

/**
 * Whether this platform has hardware GPU backdrop blur (`RenderEffect`) support.
 * Android reports `true` only on API 31+ so Haze never falls back to its RenderScript
 * `draw()`-time `runBlocking` path (deprecated/unreliable on OEM builds, throws out of draw).
 */
expect val platformBackdropBlurSupported: Boolean

@Composable
expect fun rememberPlatformReduceMotion(): Boolean

data class PlatformLiveUpdatesStatus(
    val supported: Boolean = false,
    val notificationsEnabled: Boolean = true,
    val promotedUpdatesSupported: Boolean = false,
    val promotedUpdatesEnabled: Boolean = false,
    val batteryOptimizationSupported: Boolean = false,
    val ignoringBatteryOptimizations: Boolean = true,
    val liveActivityAuthorized: Boolean = true,
)

interface PlatformLiveUpdatesController {
    val status: PlatformLiveUpdatesStatus
    fun requestNotificationPermission()
    fun openLiveUpdateSettings()
    fun openBatteryOptimizationSettings() = Unit
    fun refreshStatus()
}

@Composable
expect fun rememberPlatformLiveUpdatesController(
    onPermissionResult: (Boolean) -> Unit = {},
): PlatformLiveUpdatesController

data class QrMatrix(
    val width: Int,
    val height: Int,
    val modules: BooleanArray,
) {
    operator fun get(x: Int, y: Int): Boolean {
        if (x !in 0 until width || y !in 0 until height) return false
        return modules[y * width + x]
    }

    override fun equals(other: Any?): Boolean {
        if (this === other) return true
        if (other !is QrMatrix) return false
        return width == other.width && height == other.height && modules.contentEquals(other.modules)
    }

    override fun hashCode(): Int {
        var result = width
        result = 31 * result + height
        result = 31 * result + modules.contentHashCode()
        return result
    }
}

expect fun encodeQrMatrix(content: String, quietZone: Int = 0): QrMatrix?

@Composable
expect fun PlatformQrScannerView(
    onDetected: (String) -> Unit,
    onSwitchToPaste: () -> Unit,
    modifier: Modifier = Modifier,
)

expect fun playPcm16MonoAsync(pcm: ShortArray, sampleRate: Int)

expect fun createPlatformLiveClient(): SkeinMobileClient

internal const val ATTACHMENT_MAX_BYTES: Int = 10 * 1024 * 1024
internal const val ATTACHMENT_MAX_MB: Int = 10
internal const val IMAGE_MAX_DIMENSION_PX: Int = 2048
internal const val IMAGE_REENCODE_THRESHOLD_BYTES: Int = 3 * 1024 * 1024
private const val ATTACHMENT_TEXT_INLINE_LIMIT_BYTES: Int = 512 * 1024

internal class AttachmentTooLargeException(val maxMb: Int) :
    IllegalArgumentException("Attachment exceeds $maxMb MB limit")

interface PlatformFileSharer {
    fun openOrShareFile(
        fileName: String,
        mimeType: String,
        bytes: ByteArray,
        shareOnly: Boolean = false,
    ): Result<Unit>
}

@Composable
expect fun rememberPlatformFileSharer(): PlatformFileSharer

internal fun sanitizeArtifactFileName(fileName: String): String {
    val leaf = fileName.trim()
        .replace('\\', '/')
        .substringAfterLast('/')
        .replace(Regex("""[<>:"/\\|?*\u0000-\u001F]"""), "_")
        .trim()
        .trimStart('.')
    return leaf.ifBlank { "artifact.bin" }
}

interface PlatformAttachmentPicker {
    fun launchImagePicker()
    fun launchFilePicker()
}

@Composable
expect fun rememberPlatformAttachmentPicker(
    onPicked: (List<ContextAttachment>) -> Unit,
    onError: (String) -> Unit,
): PlatformAttachmentPicker

@Composable
expect fun Modifier.platformImagePasteReceiver(
    onPasteAttachments: (List<ContextAttachment>) -> Unit,
    onError: (String) -> Unit,
): Modifier

private fun disambiguateAttachmentPath(
    path: String,
    existing: List<ContextAttachment>,
    kind: String,
): String {
    val lastSlash = maxOf(path.lastIndexOf('/'), path.lastIndexOf('\\'))
    val lastDot = path.lastIndexOf('.')
    val hasExt = lastDot > lastSlash + 1 && lastDot < path.length - 1
    val stem = if (hasExt) path.substring(0, lastDot) else path
    val ext = if (hasExt) path.substring(lastDot) else ""
    var suffix = 2
    while (true) {
        val candidate = "$stem-$suffix$ext"
        if (existing.none { it.kind.equals(kind, ignoreCase = true) && it.path == candidate }) {
            return candidate
        }
        suffix++
    }
}

internal data class MergedUploadedAttachmentsResult(
    val merged: List<ContextAttachment>,
    val insertedImageOrdinals: List<Int>,
)

internal fun mergeComposerUploadedAttachmentsWithOrdinals(
    existing: List<ContextAttachment>,
    incoming: List<ContextAttachment>,
): MergedUploadedAttachmentsResult {
    if (incoming.isEmpty()) {
        return MergedUploadedAttachmentsResult(
            merged = existing,
            insertedImageOrdinals = emptyList(),
        )
    }
    val result = existing.toMutableList()
    val insertedOrdinals = ArrayList<Int>()
    var imageCount = existing.count { isImageContextAttachment(it) }

    fun existingImageOrdinalFor(target: ContextAttachment): Int {
        var next = 0
        for (att in result) {
            if (!isImageContextAttachment(att)) continue
            next++
            if (att === target) return next
        }
        return 0
    }

    for (item in incoming) {
        val isImg = isImageContextAttachment(item)
        val exactDuplicate = result.firstOrNull {
            it.kind.equals(item.kind, ignoreCase = true) &&
                it.path == item.path &&
                it.content == item.content
        }
        if (exactDuplicate != null) {
            if (isImg) {
                val ord = existingImageOrdinalFor(exactDuplicate)
                if (ord > 0) {
                    insertedOrdinals.add(ord)
                }
            }
            continue
        }

        val samePathExists = result.any {
            it.kind.equals(item.kind, ignoreCase = true) &&
                it.path == item.path
        }
        val added = if (samePathExists) {
            val uniquePath = disambiguateAttachmentPath(item.path, result, item.kind)
            item.copy(path = uniquePath)
        } else {
            item
        }
        result.add(added)
        if (isImg) {
            imageCount++
            insertedOrdinals.add(imageCount)
        }
    }
    return MergedUploadedAttachmentsResult(
        merged = result,
        insertedImageOrdinals = insertedOrdinals,
    )
}

internal fun mergeComposerUploadedAttachments(
    existing: List<ContextAttachment>,
    incoming: List<ContextAttachment>,
): List<ContextAttachment> = mergeComposerUploadedAttachmentsWithOrdinals(existing, incoming).merged

internal val IMAGE_INPUT_EXTENSIONS = setOf(
    "png", "jpg", "jpeg", "webp", "gif", "bmp", "heic", "heif", "avif",
)

private val SUPPORTED_IMAGE_MIME_BY_EXT = mapOf(
    "png" to "image/png",
    "jpg" to "image/jpeg",
    "jpeg" to "image/jpeg",
    "webp" to "image/webp",
    "gif" to "image/gif",
)

private val SUPPORTED_IMAGE_EXT_BY_MIME = mapOf(
    "image/png" to "png",
    "image/jpeg" to "jpg",
    "image/webp" to "webp",
    "image/gif" to "gif",
)

internal fun detectSupportedImageMime(bytes: ByteArray): String? {
    if (bytes.size >= 8 &&
        bytes[0] == 0x89.toByte() &&
        bytes[1] == 0x50.toByte() &&
        bytes[2] == 0x4E.toByte() &&
        bytes[3] == 0x47.toByte() &&
        bytes[4] == 0x0D.toByte() &&
        bytes[5] == 0x0A.toByte() &&
        bytes[6] == 0x1A.toByte() &&
        bytes[7] == 0x0A.toByte()
    ) {
        return "image/png"
    }
    if (bytes.size >= 3 &&
        bytes[0] == 0xFF.toByte() &&
        bytes[1] == 0xD8.toByte() &&
        bytes[2] == 0xFF.toByte()
    ) {
        return "image/jpeg"
    }
    if (bytes.size >= 6 &&
        bytes[0] == 'G'.code.toByte() &&
        bytes[1] == 'I'.code.toByte() &&
        bytes[2] == 'F'.code.toByte() &&
        bytes[3] == '8'.code.toByte() &&
        (bytes[4] == '7'.code.toByte() || bytes[4] == '9'.code.toByte()) &&
        bytes[5] == 'a'.code.toByte()
    ) {
        return "image/gif"
    }
    if (bytes.size >= 12 &&
        bytes[0] == 'R'.code.toByte() &&
        bytes[1] == 'I'.code.toByte() &&
        bytes[2] == 'F'.code.toByte() &&
        bytes[3] == 'F'.code.toByte() &&
        bytes[8] == 'W'.code.toByte() &&
        bytes[9] == 'E'.code.toByte() &&
        bytes[10] == 'B'.code.toByte() &&
        bytes[11] == 'P'.code.toByte()
    ) {
        return "image/webp"
    }
    return null
}

internal fun ensureCanonicalImageFileName(safeName: String, mimeType: String): String {
    val canonicalExt = SUPPORTED_IMAGE_EXT_BY_MIME[mimeType] ?: "jpg"
    val hasDot = safeName.contains('.')
    val ext = if (hasDot) safeName.substringAfterLast('.', "").lowercase() else ""
    if (mimeType == "image/jpeg" && (ext == "jpg" || ext == "jpeg")) {
        return safeName
    }
    if (ext == canonicalExt) {
        return safeName
    }
    if (hasDot && ext in IMAGE_INPUT_EXTENSIONS) {
        val stem = safeName.substringBeforeLast('.').ifBlank { "image" }
        return "$stem.$canonicalExt"
    }
    val base = safeName.trimEnd('.').ifBlank { "image" }
    return "$base.$canonicalExt"
}

internal fun isImageAttachmentCandidate(
    fileName: String,
    mimeType: String?,
    bytes: ByteArray,
    forceImage: Boolean = false,
): Boolean {
    if (forceImage) return true
    if (detectSupportedImageMime(bytes) != null) return true
    val normalizedMime = mimeType?.trim()?.substringBefore(';')?.trim()?.lowercase().orEmpty()
    if (normalizedMime.startsWith("image/")) return true
    val safeName = fileName.trim().replace('\\', '/').substringAfterLast('/')
    val ext = if (safeName.contains('.')) safeName.substringAfterLast('.', "").lowercase() else ""
    return ext in IMAGE_INPUT_EXTENSIONS
}

private val TEXT_MIME_TYPES = setOf(
    "application/json",
    "application/xml",
    "application/javascript",
    "application/x-yaml",
)

private val TEXT_FILE_EXTENSIONS = setOf(
    "kt", "go", "swift", "ts", "tsx", "js", "py", "rs",
    "md", "txt", "json", "yaml", "yml", "toml", "xml", "csv",
    "sh", "ps1", "sql", "html", "css", "c", "h", "cpp", "java",
    "gradle", "properties", "env",
)

internal fun buildUploadedContextAttachment(
    fileName: String,
    mimeType: String?,
    bytes: ByteArray,
    base64Encoder: (ByteArray) -> String,
    maxBytes: Int = ATTACHMENT_MAX_BYTES,
    forceImage: Boolean = false,
): Result<ContextAttachment> {
    if (bytes.isEmpty()) {
        return Result.failure(IllegalArgumentException("Attachment is empty"))
    }
    if (bytes.size > maxBytes) {
        val maxMb = (maxBytes / (1024 * 1024)).coerceAtLeast(1)
        return Result.failure(AttachmentTooLargeException(maxMb))
    }
    val safeName = fileName.trim()
        .replace('\\', '/')
        .substringAfterLast('/')
        .ifBlank { if (forceImage) "image" else "attachment" }
    val ext = if (safeName.contains('.')) safeName.substringAfterLast('.', "").lowercase() else ""
    val normalizedMime = mimeType?.trim()?.substringBefore(';')?.trim()?.lowercase().orEmpty()
    val detectedImageMime = detectSupportedImageMime(bytes)

    val isImage = forceImage ||
        detectedImageMime != null ||
        normalizedMime.startsWith("image/") ||
        ext in IMAGE_INPUT_EXTENSIONS
    if (isImage) {
        // Prefer magic-byte MIME over untrusted extension/platform MIME, and reject
        // untranscoded/unsupported image types instead of sending unreadable payloads.
        val resolvedMime = detectedImageMime
            ?: normalizedMime.takeIf { it in SUPPORTED_IMAGE_EXT_BY_MIME }
            ?: SUPPORTED_IMAGE_MIME_BY_EXT[ext]
            ?: return Result.failure(IllegalArgumentException("Unsupported image format"))
        val canonicalName = ensureCanonicalImageFileName(safeName, resolvedMime)
        // Emit clean raw standard base64 with a canonical image extension so both updated
        // and already-running skeind instances decode raw bytes without double-encoding.
        return Result.success(
            ContextAttachment(
                kind = "file",
                path = canonicalName,
                content = base64Encoder(bytes),
            ),
        )
    }

    val isTextLike = normalizedMime.startsWith("text/") ||
        normalizedMime in TEXT_MIME_TYPES ||
        ext in TEXT_FILE_EXTENSIONS
    if (isTextLike && bytes.size <= ATTACHMENT_TEXT_INLINE_LIMIT_BYTES) {
        return Result.success(
            ContextAttachment(
                kind = "file",
                path = safeName,
                content = bytes.decodeToString(),
            ),
        )
    }

    val resolvedMime = normalizedMime.ifBlank { "application/octet-stream" }
    return Result.success(
        ContextAttachment(
            kind = "file",
            path = safeName,
            content = "data:$resolvedMime;base64,${base64Encoder(bytes)}",
        ),
    )
}
