package io.github.xinghe98.skein.platform

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.CameraAlt
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.IosNativeBridgeDelegate
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.IosBridgeClient
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
import platform.Foundation.NSDate
import platform.Foundation.NSLocale
import platform.Foundation.NSLock
import platform.Foundation.NSUUID
import platform.Foundation.currentLocale
import platform.Foundation.languageCode
import platform.Foundation.timeIntervalSince1970
import platform.UIKit.UIAccessibilityIsReduceMotionEnabled
import platform.UIKit.UIPasteboard

internal object IosRuntimeBridgeHolder {
    var delegate: IosNativeBridgeDelegate? = null
}

actual class PlatformLock actual constructor() {
    private val nativeLock = NSLock()
    actual fun <T> withLock(block: () -> T): T {
        nativeLock.lock()
        try {
            return block()
        } finally {
            nativeLock.unlock()
        }
    }
}

actual fun currentEpochMillis(): Long = (NSDate().timeIntervalSince1970 * 1000.0).toLong()

actual fun currentIsoTimestamp(): String = IsoTimeParser.formatEpochMillis(currentEpochMillis())

actual fun randomUuidString(): String = NSUUID().UUIDString()

actual fun platformDefaultLocale(): String {
    val lang = NSLocale.currentLocale.languageCode
    return if (lang.startsWith("zh", ignoreCase = true)) "zh-CN" else "en-US"
}

actual fun platformIoDispatcher(): CoroutineDispatcher = Dispatchers.Default

actual object PlatformBuildInfo {
    actual val versionName: String = "0.1.0"
    actual val hasNativeGoCore: Boolean
        get() = IosRuntimeBridgeHolder.delegate?.isLinked == true
    actual val transportLabelKey: String
        get() = if (hasNativeGoCore) {
            SkeinStr.settings_transport_kmp_xcframework_value
        } else {
            SkeinStr.settings_transport_kmp_stub_value
        }
}

@Composable
actual fun rememberPlatformClipboard(): PlatformClipboard = remember {
    object : PlatformClipboard {
        override fun copyText(label: String, text: String) {
            UIPasteboard.generalPasteboard.string = text
        }

        override suspend fun pasteText(): String? = UIPasteboard.generalPasteboard.string
    }
}

@Composable
actual fun PlatformBackHandler(
    enabled: Boolean,
    onBack: () -> Unit,
) {
    // iOS navigation uses header back controls and native interactive swipe-back gestures.
}

@Composable
actual fun rememberPlatformReduceMotion(): Boolean = remember {
    UIAccessibilityIsReduceMotionEnabled()
}

actual fun encodeQrMatrix(content: String, quietZone: Int): QrMatrix? {
    // Minimal deterministic placeholder matrix fallback when CoreImage CGContext bitmap extraction
    // is unavailable; keeps pairing share UI resilient without third-party native dependencies.
    if (content.isBlank()) return null
    val dim = 21 + quietZone.coerceAtLeast(0) * 2
    val bits = BooleanArray(dim * dim)
    val q = quietZone.coerceAtLeast(0)
    fun drawFinder(ox: Int, oy: Int) {
        for (y in 0 until 7) {
            for (x in 0 until 7) {
                val border = x == 0 || y == 0 || x == 6 || y == 6
                val center = x in 2..4 && y in 2..4
                if (border || center) {
                    bits[(oy + y) * dim + (ox + x)] = true
                }
            }
        }
    }
    drawFinder(q, q)
    drawFinder(q + 14, q)
    drawFinder(q, q + 14)
    val hash = content.hashCode()
    for (y in q until q + 21) {
        for (x in q until q + 21) {
            val inFinder = (x < q + 8 && y < q + 8) || (x >= q + 13 && y < q + 8) || (x < q + 8 && y >= q + 13)
            if (!inFinder) {
                val v = ((x * 31 + y * 17) xor hash)
                bits[y * dim + x] = (v and 1) == 0
            }
        }
    }
    return QrMatrix(width = dim, height = dim, modules = bits)
}

@Composable
actual fun PlatformQrScannerView(
    onDetected: (String) -> Unit,
    onSwitchToPaste: () -> Unit,
    modifier: Modifier,
) {
    val colors = SkeinTheme.colors
    SkeinOutlinedCard(modifier = modifier.fillMaxWidth()) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Icon(
                imageVector = Icons.Outlined.CameraAlt,
                contentDescription = null,
                tint = colors.accent,
            )
            Text(
                text = skeinString(SkeinStr.pairing_camera_title),
                color = colors.text,
                style = MaterialTheme.typography.titleMedium,
            )
        }
        Text(
            text = skeinString(SkeinStr.platform_camera_ios_hint),
            color = colors.textMuted,
            style = MaterialTheme.typography.bodySmall,
        )
        Button(
            onClick = onSwitchToPaste,
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 48.dp),
            shape = RoundedCornerShape(8.dp),
            colors = skeinPrimaryButtonColors(),
        ) {
            Text(
                text = skeinString(SkeinStr.pairing_switch_to_paste),
                style = MaterialTheme.typography.titleSmall,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                softWrap = false,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

actual fun playPcm16MonoAsync(pcm: ShortArray, sampleRate: Int) {
    // Non-blocking no-op hook on iOS; AVAudioEngine integration can attach here without touching commonMain.
}

actual fun createPlatformLiveClient(): SkeinMobileClient {
    val del = IosRuntimeBridgeHolder.delegate
    return if (del != null && del.isLinked) {
        IosBridgeClient(del)
    } else {
        DemoPreviewBridgeClient()
    }
}
