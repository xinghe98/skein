package io.github.xinghe98.skein.platform

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.database.ContentObserver
import android.media.AudioAttributes
import android.media.AudioFormat
import android.media.AudioTrack
import android.net.Uri
import android.os.Handler
import android.os.Looper
import android.provider.OpenableColumns
import android.provider.Settings
import android.util.Base64
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import com.google.zxing.BarcodeFormat
import com.google.zxing.EncodeHintType
import com.google.zxing.qrcode.QRCodeWriter
import com.google.zxing.qrcode.decoder.ErrorCorrectionLevel
import io.github.xinghe98.skein.bridge.GomobileBridgeClient
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.i18n.LocalSkeinLocale
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.ContextAttachment
import io.github.xinghe98.skein.shared.BuildConfig
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.ByteArrayOutputStream
import java.time.Instant
import java.util.Locale
import java.util.UUID
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import kotlin.math.max

actual class PlatformLock actual constructor() {
    private val monitor = Any()
    actual fun <T> withLock(block: () -> T): T = synchronized(monitor, block)
}

actual fun currentEpochMillis(): Long = System.currentTimeMillis()

actual fun currentIsoTimestamp(): String = Instant.now().toString()

actual fun randomUuidString(): String = UUID.randomUUID().toString()

actual fun platformDefaultLocale(): String {
    val locale = Locale.getDefault()
    return if (locale.language.equals("zh", ignoreCase = true)) "zh-CN" else "en-US"
}

actual fun platformIoDispatcher(): CoroutineDispatcher = Dispatchers.IO

actual object PlatformBuildInfo {
    actual val versionName: String = BuildConfig.APP_VERSION_NAME
    actual val hasNativeGoCore: Boolean = BuildConfig.HAS_GOMOBILE_AAR
    actual val transportLabelKey: String = if (BuildConfig.HAS_GOMOBILE_AAR) {
        SkeinStr.settings_transport_kmp_aar_value
    } else {
        SkeinStr.settings_transport_kmp_stub_value
    }
}

@Composable
actual fun rememberPlatformClipboard(): PlatformClipboard {
    val context = LocalContext.current.applicationContext
    return remember(context) {
        object : PlatformClipboard {
            private val manager: ClipboardManager? =
                context.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager

            override fun copyText(label: String, text: String) {
                manager?.setPrimaryClip(ClipData.newPlainText(label, text))
            }

            override suspend fun pasteText(): String? {
                val clip = manager?.primaryClip ?: return null
                if (clip.itemCount <= 0) return null
                return clip.getItemAt(0)?.coerceToText(context)?.toString()
            }
        }
    }
}

@Composable
actual fun PlatformBackHandler(
    enabled: Boolean,
    onBack: () -> Unit,
) {
    BackHandler(enabled = enabled, onBack = onBack)
}

@Composable
actual fun rememberPlatformReduceMotion(): Boolean {
    val context = LocalContext.current
    fun readReduced(): Boolean = runCatching {
        val scale = Settings.Global.getFloat(
            context.contentResolver,
            Settings.Global.ANIMATOR_DURATION_SCALE,
            1f,
        )
        scale <= 0f
    }.getOrDefault(false)

    var reduced by remember(context) { mutableStateOf(readReduced()) }

    DisposableEffect(context) {
        val resolver = context.contentResolver
        val uri = Settings.Global.getUriFor(Settings.Global.ANIMATOR_DURATION_SCALE)
        val observer = object : ContentObserver(Handler(Looper.getMainLooper())) {
            override fun onChange(selfChange: Boolean) {
                reduced = readReduced()
            }
        }
        runCatching { resolver.registerContentObserver(uri, false, observer) }
        onDispose {
            runCatching { resolver.unregisterContentObserver(observer) }
        }
    }
    return reduced
}

actual fun encodeQrMatrix(content: String, quietZone: Int): QrMatrix? {
    if (content.isBlank()) return null
    return runCatching {
        val hints = mapOf(
            EncodeHintType.CHARACTER_SET to "UTF-8",
            EncodeHintType.ERROR_CORRECTION to ErrorCorrectionLevel.M,
            EncodeHintType.MARGIN to quietZone.coerceAtLeast(0),
        )
        val matrix = QRCodeWriter().encode(content, BarcodeFormat.QR_CODE, 0, 0, hints)
        val w = matrix.width
        val h = matrix.height
        val bits = BooleanArray(w * h)
        for (y in 0 until h) {
            for (x in 0 until w) {
                bits[y * w + x] = matrix[x, y]
            }
        }
        QrMatrix(width = w, height = h, modules = bits)
    }.getOrNull()
}

private val AndroidSoundPlaybackExecutor: ExecutorService by lazy {
    Executors.newSingleThreadExecutor { runnable ->
        Thread(runnable, "skein-sound-player").apply { isDaemon = true }
    }
}

actual fun playPcm16MonoAsync(pcm: ShortArray, sampleRate: Int) {
    if (pcm.isEmpty()) return
    runCatching {
        AndroidSoundPlaybackExecutor.execute {
            runCatching {
                val byteCount = pcm.size * 2
                val minBufferBytes = AudioTrack.getMinBufferSize(
                    sampleRate,
                    AudioFormat.CHANNEL_OUT_MONO,
                    AudioFormat.ENCODING_PCM_16BIT,
                )
                val bufferSize = max(byteCount, if (minBufferBytes > 0) minBufferBytes else byteCount)
                val track = AudioTrack.Builder()
                    .setAudioAttributes(
                        AudioAttributes.Builder()
                            .setUsage(AudioAttributes.USAGE_ASSISTANCE_SONIFICATION)
                            .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION)
                            .build(),
                    )
                    .setAudioFormat(
                        AudioFormat.Builder()
                            .setEncoding(AudioFormat.ENCODING_PCM_16BIT)
                            .setSampleRate(sampleRate)
                            .setChannelMask(AudioFormat.CHANNEL_OUT_MONO)
                            .build(),
                    )
                    .setBufferSizeInBytes(bufferSize)
                    .setTransferMode(AudioTrack.MODE_STATIC)
                    .build()
                try {
                    track.write(pcm, 0, pcm.size)
                    track.play()
                    val sleepMs = (pcm.size * 1000L) / sampleRate + 40L
                    Thread.sleep(sleepMs)
                } finally {
                    runCatching { track.stop() }
                    runCatching { track.release() }
                }
            }
        }
    }
}

actual fun createPlatformLiveClient(): SkeinMobileClient = GomobileBridgeClient()

private fun readAndroidAttachmentFromUri(
    context: Context,
    uri: Uri,
): Result<ContextAttachment> {
    val resolver = context.contentResolver
    val displayName = runCatching {
        resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { cursor ->
            if (cursor.moveToFirst()) cursor.getString(0) else null
        }
    }.getOrNull()?.takeIf { it.isNotBlank() }
        ?: uri.lastPathSegment?.substringAfterLast('/')?.takeIf { it.isNotBlank() }
        ?: "attachment"
    val mimeType = runCatching { resolver.getType(uri) }.getOrNull()

    val bytes = try {
        resolver.openInputStream(uri)?.use { stream ->
            val out = ByteArrayOutputStream()
            val buf = ByteArray(8192)
            var total = 0
            while (true) {
                val read = stream.read(buf)
                if (read <= 0) break
                val remainingCap = (ATTACHMENT_MAX_BYTES + 1) - total
                val toWrite = read.coerceAtMost(remainingCap)
                if (toWrite > 0) {
                    out.write(buf, 0, toWrite)
                    total += toWrite
                }
                if (total > ATTACHMENT_MAX_BYTES) break
            }
            out.toByteArray()
        } ?: return Result.failure(IllegalStateException("Unable to open input stream"))
    } catch (t: Throwable) {
        return Result.failure(t)
    }

    return buildUploadedContextAttachment(
        fileName = displayName,
        mimeType = mimeType,
        bytes = bytes,
        base64Encoder = { Base64.encodeToString(it, Base64.NO_WRAP) },
    )
}

@Composable
actual fun rememberPlatformAttachmentPicker(
    onPicked: (ContextAttachment) -> Unit,
    onError: (String) -> Unit,
): PlatformAttachmentPicker {
    val context = LocalContext.current.applicationContext
    val locale = LocalSkeinLocale.current
    val coroutineScope = rememberCoroutineScope()
    val currentOnPicked by rememberUpdatedState(onPicked)
    val currentOnError by rememberUpdatedState(onError)
    val currentLocale by rememberUpdatedState(locale)

    val launcher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.GetContent(),
    ) { uri: Uri? ->
        if (uri == null) return@rememberLauncherForActivityResult
        coroutineScope.launch {
            val result = withContext(Dispatchers.IO) {
                readAndroidAttachmentFromUri(context, uri)
            }
            result.onSuccess { attachment ->
                currentOnPicked(attachment)
            }.onFailure { err ->
                val msg = if (err is AttachmentTooLargeException) {
                    skeinString(currentLocale, SkeinStr.composer_attachment_too_large, err.maxMb)
                } else {
                    skeinString(currentLocale, SkeinStr.composer_attachment_read_failed)
                }
                currentOnError(msg)
            }
        }
    }

    return remember(launcher) {
        object : PlatformAttachmentPicker {
            override fun launchImagePicker() {
                runCatching { launcher.launch("image/*") }.onFailure {
                    currentOnError(skeinString(currentLocale, SkeinStr.composer_attachment_read_failed))
                }
            }

            override fun launchFilePicker() {
                runCatching { launcher.launch("*/*") }.onFailure {
                    currentOnError(skeinString(currentLocale, SkeinStr.composer_attachment_read_failed))
                }
            }
        }
    }
}
