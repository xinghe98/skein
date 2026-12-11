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
    val versionName: String
    val hasNativeGoCore: Boolean
    val transportLabelKey: String
}

interface PlatformClipboard {
    fun copyText(label: String, text: String)
    suspend fun pasteText(): String?
}

@Composable
expect fun rememberPlatformClipboard(): PlatformClipboard

@Composable
expect fun PlatformBackHandler(
    enabled: Boolean = true,
    onBack: () -> Unit,
)

@Composable
expect fun rememberPlatformReduceMotion(): Boolean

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
private const val ATTACHMENT_TEXT_INLINE_LIMIT_BYTES: Int = 512 * 1024

internal class AttachmentTooLargeException(val maxMb: Int) :
    IllegalArgumentException("Attachment exceeds $maxMb MB limit")

interface PlatformAttachmentPicker {
    fun launchImagePicker()
    fun launchFilePicker()
}

@Composable
expect fun rememberPlatformAttachmentPicker(
    onPicked: (ContextAttachment) -> Unit,
    onError: (String) -> Unit,
): PlatformAttachmentPicker

private val IMAGE_MIME_BY_EXT = mapOf(
    "png" to "image/png",
    "jpg" to "image/jpeg",
    "jpeg" to "image/jpeg",
    "webp" to "image/webp",
    "gif" to "image/gif",
    "bmp" to "image/bmp",
    "heic" to "image/heic",
)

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
): Result<ContextAttachment> {
    if (bytes.size > maxBytes) {
        val maxMb = (maxBytes / (1024 * 1024)).coerceAtLeast(1)
        return Result.failure(AttachmentTooLargeException(maxMb))
    }
    val safeName = fileName.trim()
        .replace('\\', '/')
        .substringAfterLast('/')
        .ifBlank { "attachment" }
    val ext = safeName.substringAfterLast('.', "").lowercase()
    val normalizedMime = mimeType?.trim()?.substringBefore(';')?.trim()?.lowercase().orEmpty()

    val isImage = normalizedMime.startsWith("image/") || ext in IMAGE_MIME_BY_EXT
    if (isImage) {
        val resolvedMime = normalizedMime.takeIf { it.startsWith("image/") }
            ?: IMAGE_MIME_BY_EXT[ext]
            ?: "image/png"
        return Result.success(
            ContextAttachment(
                kind = "file",
                path = safeName,
                content = "data:$resolvedMime;base64,${base64Encoder(bytes)}",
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
