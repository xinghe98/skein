package io.github.xinghe98.skein.platform

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.database.ContentObserver
import android.media.AudioAttributes
import android.media.AudioFormat
import android.media.AudioTrack
import android.os.Handler
import android.os.Looper
import android.provider.Settings
import androidx.activity.compose.BackHandler
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import com.google.zxing.BarcodeFormat
import com.google.zxing.EncodeHintType
import com.google.zxing.qrcode.QRCodeWriter
import com.google.zxing.qrcode.decoder.ErrorCorrectionLevel
import io.github.xinghe98.skein.bridge.GomobileBridgeClient
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.shared.BuildConfig
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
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
