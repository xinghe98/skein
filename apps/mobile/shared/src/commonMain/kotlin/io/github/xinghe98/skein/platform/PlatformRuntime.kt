package io.github.xinghe98.skein.platform

import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import io.github.xinghe98.skein.bridge.SkeinMobileClient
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
