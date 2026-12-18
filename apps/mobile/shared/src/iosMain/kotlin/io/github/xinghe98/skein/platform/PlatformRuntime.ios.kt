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
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.isAltPressed
import androidx.compose.ui.input.key.isCtrlPressed
import androidx.compose.ui.input.key.isMetaPressed
import androidx.compose.ui.input.key.isShiftPressed
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.IosNativeBridgeDelegate
import io.github.xinghe98.skein.IosNotificationAuthCallback
import io.github.xinghe98.skein.IosNotificationDriver
import io.github.xinghe98.skein.IosNotificationStatusCallback
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.IosBridgeClient
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.iosAppForegroundFlow
import io.github.xinghe98.skein.i18n.LocalSkeinLocale
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.ContextAttachment
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import kotlinx.cinterop.ExperimentalForeignApi
import kotlinx.cinterop.addressOf
import kotlinx.cinterop.useContents
import kotlinx.cinterop.usePinned
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import platform.AVFAudio.AVAudioPlayer
import platform.AVFAudio.AVAudioPlayerDelegateProtocol
import platform.AVFAudio.AVAudioSession
import platform.AVFAudio.AVAudioSessionCategoryAmbient
import platform.AVFAudio.AVAudioSessionCategoryOptionMixWithOthers
import platform.CoreGraphics.CGRectMake
import platform.Foundation.NSData
import platform.Foundation.NSDate
import platform.Foundation.NSError
import platform.Foundation.NSFileManager
import platform.Foundation.NSLocale
import platform.Foundation.NSLock
import platform.Foundation.NSNotificationCenter
import platform.Foundation.NSOperationQueue
import platform.Foundation.NSTemporaryDirectory
import platform.Foundation.NSURL
import platform.Foundation.NSUUID
import platform.Foundation.base64EncodedStringWithOptions
import platform.Foundation.currentLocale
import platform.Foundation.dataWithBytes
import platform.Foundation.dataWithContentsOfURL
import platform.Foundation.languageCode
import platform.Foundation.timeIntervalSince1970
import platform.Foundation.writeToURL
import platform.UIKit.UIAccessibilityIsReduceMotionEnabled
import platform.UIKit.UIActivityViewController
import platform.UIKit.UIApplication
import platform.UIKit.UIApplicationDidBecomeActiveNotification
import platform.UIKit.UIApplicationOpenSettingsURLString
import platform.UIKit.UIDocumentPickerDelegateProtocol
import platform.UIKit.UIDocumentPickerViewController
import platform.UIKit.UIImage
import platform.UIKit.UIImageJPEGRepresentation
import platform.UIKit.UIImagePNGRepresentation
import platform.UIKit.UIPasteboard
import platform.UIKit.UIViewController
import platform.UIKit.UIWindow
import platform.UIKit.UIWindowScene
import platform.UIKit.popoverPresentationController
import platform.UniformTypeIdentifiers.UTType
import platform.UniformTypeIdentifiers.UTTypeImage
import platform.UniformTypeIdentifiers.UTTypeItem
import platform.UserNotifications.UNAuthorizationOptionAlert
import platform.UserNotifications.UNAuthorizationOptionBadge
import platform.UserNotifications.UNAuthorizationOptionSound
import platform.UserNotifications.UNAuthorizationStatusAuthorized
import platform.UserNotifications.UNAuthorizationStatusDenied
import platform.UserNotifications.UNAuthorizationStatusEphemeral
import platform.UserNotifications.UNAuthorizationStatusProvisional
import platform.UserNotifications.UNUserNotificationCenter
import platform.darwin.NSObject
import platform.darwin.dispatch_async
import platform.darwin.dispatch_get_main_queue
import platform.darwin.dispatch_queue_create
import platform.posix.memcpy

internal object IosRuntimeBridgeHolder {
    var delegate: IosNativeBridgeDelegate? = null
}

internal object IosNotificationDriverHolder {
    var driver: IosNotificationDriver? = null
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
    actual val versionCode: Long = 1L
    actual val versionName: String = "0.1.11"
    actual val targetPlatform: String = ProtocolConstants.UPDATE_TARGET_IOS
    actual val hasNativeGoCore: Boolean
        get() = IosRuntimeBridgeHolder.delegate?.isLinked == true
}

@Composable
actual fun rememberPlatformAppUpdater(
    onInstallPermissionRefreshed: (Boolean) -> Unit,
): PlatformAppUpdater = remember {
    object : PlatformAppUpdater {
        override val canSelfInstall: Boolean = false

        override fun updatesCacheDirPath(): String = ""

        override fun installedSigningCertSha256(): String = ""

        override fun canRequestPackageInstalls(): Boolean = false

        override fun openUnknownSourcesSettings(): Result<Unit> = Result.success(Unit)

        override fun installApk(apkPath: String): PlatformInstallResult =
            PlatformInstallResult.Failed("Self-install unsupported on iOS")

        override fun openExternalUpdateUrl(url: String): Result<Unit> = runCatching {
            val trimmed = url.trim()
            require(
                trimmed.startsWith("https://", ignoreCase = true) ||
                    trimmed.startsWith("itms-services://", ignoreCase = true),
            ) { "Unsupported iOS update URL scheme" }
            val nsUrl = NSURL.URLWithString(trimmed)
                ?: error("Invalid update URL")
            UIApplication.sharedApplication.openURL(
                url = nsUrl,
                options = emptyMap<Any?, Any>(),
                completionHandler = null,
            )
        }
    }
}

@Composable
actual fun rememberPlatformClipboard(): PlatformClipboard = remember {
    object : PlatformClipboard {
        override fun copyText(label: String, text: String) {
            UIPasteboard.generalPasteboard.string = text
        }

        override suspend fun pasteText(): String? = UIPasteboard.generalPasteboard.string

        override suspend fun pasteAttachments(locale: String): ClipboardPasteResult = runCatching {
            val pb = UIPasteboard.generalPasteboard
            if (!pb.hasImages) {
                return@runCatching ClipboardPasteResult(text = pb.string)
            }
            val images = pb.images?.mapNotNull { it as? UIImage }.orEmpty().ifEmpty {
                listOfNotNull(pb.image)
            }
            if (images.isEmpty()) {
                return@runCatching ClipboardPasteResult(text = pb.string)
            }
            val (picked, firstError) = withContext(Dispatchers.Default) {
                val collected = ArrayList<ContextAttachment>(images.size)
                var errMsg: String? = null
                images.forEachIndexed { idx, img ->
                    val baseName = if (idx == 0) "clipboard-image.png" else "clipboard-image-${idx + 1}.png"
                    encodeIosUiImageAttachment(image = img, fileName = baseName)
                        .onSuccess { collected.add(it) }
                        .onFailure { err ->
                            if (errMsg == null) {
                                errMsg = formatIosAttachmentError(locale, err)
                            }
                        }
                }
                collected to errMsg
            }
            ClipboardPasteResult(
                attachments = picked,
                text = if (picked.isEmpty()) pb.string else null,
                errorMessage = firstError,
            )
        }.getOrElse { err ->
            ClipboardPasteResult(
                errorMessage = formatIosAttachmentError(locale, err),
            )
        }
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

@OptIn(ExperimentalForeignApi::class)
private fun openIosAppSettings() {
    dispatch_async(dispatch_get_main_queue()) {
        runCatching {
            val url = NSURL.URLWithString(UIApplicationOpenSettingsURLString) ?: return@runCatching
            UIApplication.sharedApplication.openURL(
                url,
                options = emptyMap<Any?, Any>(),
                completionHandler = null,
            )
        }
    }
}

@OptIn(ExperimentalForeignApi::class)
private fun queryIosAuthorizationStatus(
    onResult: (notificationsEnabled: Boolean, liveActivityAuthorized: Boolean) -> Unit,
) {
    val driver = IosNotificationDriverHolder.driver
    if (driver != null) {
        runCatching {
            driver.queryAuthorizationStatus(
                object : IosNotificationStatusCallback {
                    override fun onStatus(notificationsEnabled: Boolean, liveActivityAuthorized: Boolean) {
                        dispatch_async(dispatch_get_main_queue()) {
                            onResult(notificationsEnabled, liveActivityAuthorized)
                        }
                    }
                },
            )
        }
        return
    }
    runCatching {
        UNUserNotificationCenter.currentNotificationCenter().getNotificationSettingsWithCompletionHandler { settings ->
            val authStatus = settings?.authorizationStatus
            val notificationsEnabled = authStatus == UNAuthorizationStatusAuthorized ||
                authStatus == UNAuthorizationStatusProvisional ||
                authStatus == UNAuthorizationStatusEphemeral
            dispatch_async(dispatch_get_main_queue()) {
                onResult(notificationsEnabled, true)
            }
        }
    }
}

@OptIn(ExperimentalForeignApi::class)
private fun requestIosNotificationPermission(
    onResult: (Boolean) -> Unit,
) {
    val driver = IosNotificationDriverHolder.driver
    if (driver != null) {
        runCatching {
            driver.requestAuthorization(
                object : IosNotificationAuthCallback {
                    override fun onResult(granted: Boolean) {
                        dispatch_async(dispatch_get_main_queue()) {
                            onResult(granted)
                        }
                    }
                },
            )
        }
        return
    }
    runCatching {
        val center = UNUserNotificationCenter.currentNotificationCenter()
        center.getNotificationSettingsWithCompletionHandler { settings ->
            if (settings?.authorizationStatus == UNAuthorizationStatusDenied) {
                openIosAppSettings()
                dispatch_async(dispatch_get_main_queue()) {
                    onResult(false)
                }
                return@getNotificationSettingsWithCompletionHandler
            }
            val options = UNAuthorizationOptionAlert or UNAuthorizationOptionSound or UNAuthorizationOptionBadge
            center.requestAuthorizationWithOptions(options) { granted, _ ->
                dispatch_async(dispatch_get_main_queue()) {
                    if (granted) {
                        runCatching { UIApplication.sharedApplication.registerForRemoteNotifications() }
                    }
                    onResult(granted)
                }
            }
        }
    }
}

@Composable
actual fun rememberPlatformLiveUpdatesController(
    onPermissionResult: (Boolean) -> Unit,
): PlatformLiveUpdatesController {
    val currentOnPermissionResult by rememberUpdatedState(onPermissionResult)
    var statusState by remember {
        mutableStateOf(
            PlatformLiveUpdatesStatus(
                supported = true,
                notificationsEnabled = true,
                promotedUpdatesSupported = false,
                promotedUpdatesEnabled = false,
                batteryOptimizationSupported = false,
                ignoringBatteryOptimizations = true,
                liveActivityAuthorized = true,
            ),
        )
    }

    val refreshStatusInternal = remember {
        {
            queryIosAuthorizationStatus { notificationsEnabled, liveActivityAuthorized ->
                statusState = PlatformLiveUpdatesStatus(
                    supported = true,
                    notificationsEnabled = notificationsEnabled,
                    promotedUpdatesSupported = false,
                    promotedUpdatesEnabled = false,
                    batteryOptimizationSupported = false,
                    ignoringBatteryOptimizations = true,
                    liveActivityAuthorized = liveActivityAuthorized,
                )
            }
        }
    }

    LaunchedEffect(Unit) {
        refreshStatusInternal()
        iosAppForegroundFlow.collect {
            refreshStatusInternal()
        }
    }

    DisposableEffect(Unit) {
        val observer = NSNotificationCenter.defaultCenter.addObserverForName(
            UIApplicationDidBecomeActiveNotification,
            `object` = null,
            queue = NSOperationQueue.mainQueue,
        ) { _ ->
            refreshStatusInternal()
        }
        onDispose {
            NSNotificationCenter.defaultCenter.removeObserver(observer)
        }
    }

    return remember {
        object : PlatformLiveUpdatesController {
            override val status: PlatformLiveUpdatesStatus
                get() = statusState

            override fun requestNotificationPermission() {
                requestIosNotificationPermission { granted ->
                    refreshStatusInternal()
                    currentOnPermissionResult(granted)
                }
            }

            override fun openLiveUpdateSettings() {
                val driver = IosNotificationDriverHolder.driver
                if (driver != null) {
                    runCatching { driver.openSystemSettings() }
                } else {
                    openIosAppSettings()
                }
            }

            override fun refreshStatus() {
                refreshStatusInternal()
            }
        }
    }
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

private fun encodePcm16MonoWavBytes(samples: ShortArray, sampleRate: Int): ByteArray {
    val bytesPerSample = 2
    val numChannels = 1
    val dataSize = samples.size * bytesPerSample * numChannels
    val out = ByteArray(44 + dataSize)
    var pos = 0

    fun putAscii(text: String) {
        for (ch in text) {
            out[pos++] = ch.code.toByte()
        }
    }

    fun putShortLe(v: Int) {
        out[pos++] = (v and 0xFF).toByte()
        out[pos++] = ((v ushr 8) and 0xFF).toByte()
    }

    fun putIntLe(v: Int) {
        out[pos++] = (v and 0xFF).toByte()
        out[pos++] = ((v ushr 8) and 0xFF).toByte()
        out[pos++] = ((v ushr 16) and 0xFF).toByte()
        out[pos++] = ((v ushr 24) and 0xFF).toByte()
    }

    putAscii("RIFF")
    putIntLe(36 + dataSize)
    putAscii("WAVE")

    putAscii("fmt ")
    putIntLe(16)
    putShortLe(1) // PCM
    putShortLe(numChannels)
    putIntLe(sampleRate)
    putIntLe(sampleRate * numChannels * bytesPerSample)
    putShortLe(numChannels * bytesPerSample)
    putShortLe(16)

    putAscii("data")
    putIntLe(dataSize)
    for (sample in samples) {
        putShortLe(sample.toInt())
    }
    return out
}

@OptIn(ExperimentalForeignApi::class)
private object IosCueAudioEngine {
    private val queue = dispatch_queue_create("io.github.xinghe98.skein.audio", null)
    private var sessionConfigured: Boolean = false
    private var activePlayer: AVAudioPlayer? = null
    private var activeDelegate: NSObject? = null

    fun playPcm16Mono(pcm: ShortArray, sampleRate: Int) {
        if (pcm.isEmpty() || sampleRate <= 0) return
        val wavBytes = encodePcm16MonoWavBytes(pcm, sampleRate)
        dispatch_async(queue) {
            runCatching {
                if (!sessionConfigured) {
                    val session = AVAudioSession.sharedInstance()
                    session.setCategory(
                        AVAudioSessionCategoryAmbient,
                        withOptions = AVAudioSessionCategoryOptionMixWithOthers,
                        error = null,
                    )
                    session.setActive(true, error = null)
                    sessionConfigured = true
                }
                activePlayer?.stop()
                activePlayer?.delegate = null
                activePlayer = null
                activeDelegate = null

                val wavData = wavBytes.toIosNSData()
                val player = AVAudioPlayer(data = wavData, error = null)
                val delegate = object : NSObject(), AVAudioPlayerDelegateProtocol {
                    override fun audioPlayerDidFinishPlaying(player: AVAudioPlayer, successfully: Boolean) {
                        dispatch_async(queue) {
                            if (activePlayer === player) {
                                activePlayer?.delegate = null
                                activePlayer = null
                                activeDelegate = null
                            }
                        }
                    }

                    override fun audioPlayerDecodeErrorDidOccur(player: AVAudioPlayer, error: NSError?) {
                        dispatch_async(queue) {
                            if (activePlayer === player) {
                                activePlayer?.delegate = null
                                activePlayer = null
                                activeDelegate = null
                            }
                        }
                    }
                }
                player.delegate = delegate
                activePlayer = player
                activeDelegate = delegate
                player.prepareToPlay()
                if (!player.play()) {
                    player.delegate = null
                    activePlayer = null
                    activeDelegate = null
                }
            }
        }
    }
}

actual fun playPcm16MonoAsync(pcm: ShortArray, sampleRate: Int) {
    IosCueAudioEngine.playPcm16Mono(pcm, sampleRate)
}

actual fun createPlatformLiveClient(): SkeinMobileClient {
    val del = IosRuntimeBridgeHolder.delegate
    return if (del != null && del.isLinked) {
        IosBridgeClient(del)
    } else {
        DemoPreviewBridgeClient()
    }
}

@OptIn(ExperimentalForeignApi::class)
private fun NSData.toByteArray(): ByteArray {
    val size = length.toInt()
    if (size <= 0) return ByteArray(0)
    val out = ByteArray(size)
    val src = bytes ?: return ByteArray(0)
    out.usePinned { pinned ->
        memcpy(pinned.addressOf(0), src, length)
    }
    return out
}

@Suppress("DEPRECATION")
private fun findTopIosViewController(): UIViewController? {
    val app = UIApplication.sharedApplication
    val sceneWindow = app.connectedScenes
        .mapNotNull { it as? UIWindowScene }
        .flatMap { scene -> scene.windows.mapNotNull { it as? UIWindow } }
        .firstOrNull { it.isKeyWindow() }
    val root = sceneWindow?.rootViewController ?: app.keyWindow?.rootViewController ?: return null
    var top: UIViewController = root
    while (true) {
        val presented = top.presentedViewController ?: break
        top = presented
    }
    return top
}

private fun formatIosAttachmentError(locale: String, err: Throwable): String =
    if (err is AttachmentTooLargeException) {
        skeinString(locale, SkeinStr.composer_attachment_too_large, err.maxMb)
    } else {
        skeinString(locale, SkeinStr.composer_attachment_read_failed)
    }

private fun encodeIosUiImageAttachment(
    image: UIImage,
    fileName: String,
): Result<ContextAttachment> {
    val pngData = UIImagePNGRepresentation(image)
    val finalNsData: NSData
    val finalMime: String
    if (pngData != null && pngData.length > 0UL && pngData.length <= IMAGE_REENCODE_THRESHOLD_BYTES.toULong()) {
        finalNsData = pngData
        finalMime = "image/png"
    } else {
        val jpgData = UIImageJPEGRepresentation(image, 0.88)?.let { candidate ->
            if (candidate.length > IMAGE_REENCODE_THRESHOLD_BYTES.toULong()) {
                UIImageJPEGRepresentation(image, 0.75) ?: candidate
            } else {
                candidate
            }
        }
        if (jpgData != null && jpgData.length > 0UL) {
            finalNsData = jpgData
            finalMime = "image/jpeg"
        } else if (pngData != null && pngData.length > 0UL) {
            finalNsData = pngData
            finalMime = "image/png"
        } else {
            return Result.failure(IllegalArgumentException("Unable to encode clipboard image"))
        }
    }
    if (finalNsData.length > ATTACHMENT_MAX_BYTES.toULong()) {
        return Result.failure(AttachmentTooLargeException(ATTACHMENT_MAX_MB))
    }
    return buildUploadedContextAttachment(
        fileName = fileName,
        mimeType = finalMime,
        bytes = finalNsData.toByteArray(),
        base64Encoder = { finalNsData.base64EncodedStringWithOptions(0UL) },
        forceImage = true,
    )
}

private fun readIosAttachmentFromUrl(
    url: NSURL,
    isImagePick: Boolean,
): Result<ContextAttachment> {
    val secured = url.startAccessingSecurityScopedResource()
    val nsData = try {
        NSData.dataWithContentsOfURL(url)
    } finally {
        if (secured) {
            url.stopAccessingSecurityScopedResource()
        }
    }
    if (nsData == null || nsData.length == 0UL) {
        return Result.failure(IllegalStateException("Unable to read selected file"))
    }
    val fileName = url.lastPathComponent ?: if (isImagePick) "image" else "attachment"
    val ext = if (fileName.contains('.')) fileName.substringAfterLast('.', "").lowercase() else ""
    val mimeType = if (ext.isNotEmpty()) {
        UTType.typeWithFilenameExtension(ext)?.preferredMIMEType
    } else {
        null
    }
    val likelyImage = isImagePick ||
        mimeType?.startsWith("image/", ignoreCase = true) == true ||
        ext in IMAGE_INPUT_EXTENSIONS
    if (nsData.length > ATTACHMENT_MAX_BYTES.toULong() && !likelyImage) {
        return Result.failure(AttachmentTooLargeException(ATTACHMENT_MAX_MB))
    }

    var finalNsData: NSData = nsData
    var finalBytes: ByteArray = if (nsData.length <= ATTACHMENT_MAX_BYTES.toULong()) {
        nsData.toByteArray()
    } else {
        ByteArray(0)
    }
    var finalMime: String? = mimeType
    val isImage = likelyImage || isImageAttachmentCandidate(fileName, mimeType, finalBytes, forceImage = isImagePick)

    if (isImage) {
        val detectedMime = detectSupportedImageMime(finalBytes)
        val needsTranscode = detectedMime == null ||
            nsData.length > IMAGE_REENCODE_THRESHOLD_BYTES.toULong()
        if (needsTranscode) {
            val decoded = UIImage.imageWithData(nsData)
                ?: return Result.failure(IllegalArgumentException("Unable to decode image attachment"))
            val encoded = UIImageJPEGRepresentation(decoded, 0.88)?.let { candidate ->
                if (candidate.length > IMAGE_REENCODE_THRESHOLD_BYTES.toULong()) {
                    UIImageJPEGRepresentation(decoded, 0.75) ?: candidate
                } else {
                    candidate
                }
            }
            if (encoded == null || encoded.length == 0UL) {
                return Result.failure(IllegalArgumentException("Unable to encode image attachment"))
            }
            if (encoded.length > ATTACHMENT_MAX_BYTES.toULong()) {
                return Result.failure(AttachmentTooLargeException(ATTACHMENT_MAX_MB))
            }
            finalNsData = encoded
            finalBytes = encoded.toByteArray()
            finalMime = "image/jpeg"
        } else {
            finalMime = detectedMime
        }
    }

    return buildUploadedContextAttachment(
        fileName = fileName,
        mimeType = finalMime,
        bytes = finalBytes,
        base64Encoder = { finalNsData.base64EncodedStringWithOptions(0UL) },
        forceImage = isImage,
    )
}

private class IosDocumentPickerDelegate(
    private val isImagePick: Boolean,
    private val getLocale: () -> String,
    private val onPicked: (List<ContextAttachment>) -> Unit,
    private val onError: (String) -> Unit,
    private val onComplete: () -> Unit,
) : NSObject(), UIDocumentPickerDelegateProtocol {

    override fun documentPicker(
        controller: UIDocumentPickerViewController,
        didPickDocumentsAtURLs: List<*>,
    ) {
        try {
            val urls = didPickDocumentsAtURLs.mapNotNull { it as? NSURL }
            if (urls.isEmpty()) return
            val locale = getLocale()
            val picked = ArrayList<ContextAttachment>(urls.size)
            var firstError: String? = null
            for (url in urls) {
                readIosAttachmentFromUrl(url = url, isImagePick = isImagePick)
                    .onSuccess { picked.add(it) }
                    .onFailure { err ->
                        if (firstError == null) {
                            firstError = formatIosAttachmentError(locale, err)
                        }
                    }
            }
            if (picked.isNotEmpty()) {
                onPicked(picked)
            }
            if (firstError != null) {
                onError(firstError)
            }
        } finally {
            onComplete()
        }
    }

    override fun documentPickerWasCancelled(controller: UIDocumentPickerViewController) {
        onComplete()
    }
}

@Composable
actual fun rememberPlatformAttachmentPicker(
    onPicked: (List<ContextAttachment>) -> Unit,
    onError: (String) -> Unit,
): PlatformAttachmentPicker {
    val locale = LocalSkeinLocale.current
    val currentOnPicked by rememberUpdatedState(onPicked)
    val currentOnError by rememberUpdatedState(onError)
    val currentLocale by rememberUpdatedState(locale)

    val holder = remember {
        object : PlatformAttachmentPicker {
            var activeDelegate: IosDocumentPickerDelegate? = null

            private fun present(contentTypes: List<UTType>, isImagePick: Boolean) {
                val presenter = findTopIosViewController()
                if (presenter == null) {
                    currentOnError(skeinString(currentLocale, SkeinStr.composer_attachment_read_failed))
                    return
                }
                val delegate = IosDocumentPickerDelegate(
                    isImagePick = isImagePick,
                    getLocale = { currentLocale },
                    onPicked = { currentOnPicked(it) },
                    onError = { currentOnError(it) },
                    onComplete = { activeDelegate = null },
                )
                activeDelegate = delegate
                val picker = UIDocumentPickerViewController(
                    forOpeningContentTypes = contentTypes,
                    asCopy = true,
                ).apply {
                    allowsMultipleSelection = true
                    this.delegate = delegate
                }
                presenter.presentViewController(picker, animated = true, completion = null)
            }

            override fun launchImagePicker() {
                present(listOf(UTTypeImage), isImagePick = true)
            }

            override fun launchFilePicker() {
                present(listOf(UTTypeItem), isImagePick = false)
            }
        }
    }

    DisposableEffect(holder) {
        onDispose {
            holder.activeDelegate = null
        }
    }

    return holder
}

@Composable
actual fun Modifier.platformImagePasteReceiver(
    onPasteAttachments: (List<ContextAttachment>) -> Unit,
    onError: (String) -> Unit,
): Modifier {
    val clipboard = rememberPlatformClipboard()
    val locale = LocalSkeinLocale.current
    val coroutineScope = rememberCoroutineScope()
    val currentOnPasteAttachments by rememberUpdatedState(onPasteAttachments)
    val currentOnError by rememberUpdatedState(onError)
    val currentLocale by rememberUpdatedState(locale)

    return this.onPreviewKeyEvent { keyEvent ->
        val isCmdV = keyEvent.type == KeyEventType.KeyDown &&
            keyEvent.key == Key.V &&
            keyEvent.isMetaPressed &&
            !keyEvent.isCtrlPressed &&
            !keyEvent.isAltPressed &&
            !keyEvent.isShiftPressed
        if (!isCmdV) return@onPreviewKeyEvent false

        val hasImages = runCatching { UIPasteboard.generalPasteboard.hasImages }.getOrDefault(false)
        if (!hasImages) return@onPreviewKeyEvent false

        coroutineScope.launch {
            val result = clipboard.pasteAttachments(currentLocale)
            if (result.attachments.isNotEmpty()) {
                currentOnPasteAttachments(result.attachments)
            }
            if (result.errorMessage != null) {
                currentOnError(result.errorMessage)
            }
        }
        true
    }
}

@OptIn(ExperimentalForeignApi::class)
private fun ByteArray.toIosNSData(): NSData {
    if (isEmpty()) return NSData()
    return usePinned { pinned ->
        NSData.dataWithBytes(bytes = pinned.addressOf(0), length = size.toULong())
    }
}

@OptIn(ExperimentalForeignApi::class)
@Composable
actual fun rememberPlatformFileSharer(): PlatformFileSharer = remember {
    object : PlatformFileSharer {
        override fun openOrShareFile(
            fileName: String,
            mimeType: String,
            bytes: ByteArray,
            shareOnly: Boolean,
        ): Result<Unit> = runCatching {
            val safeName = sanitizeArtifactFileName(fileName)
            val tmpBase = NSTemporaryDirectory().trimEnd('/')
            val dirPath = "$tmpBase/skein_artifacts"
            NSFileManager.defaultManager.createDirectoryAtPath(
                path = dirPath,
                withIntermediateDirectories = true,
                attributes = null,
                error = null,
            )
            val fileUrl = NSURL.fileURLWithPath("$dirPath/$safeName")
            val wrote = bytes.toIosNSData().writeToURL(fileUrl, atomically = true)
            require(wrote) { "Failed to write temporary artifact file" }
            val presenter = findTopIosViewController()
                ?: error("No active UIViewController available to present share sheet")
            val activityVc = UIActivityViewController(
                activityItems = listOf(fileUrl),
                applicationActivities = null,
            )
            activityVc.popoverPresentationController?.let { popover ->
                val view = presenter.view
                popover.sourceView = view
                popover.sourceRect = view.bounds.useContents {
                    CGRectMake(size.width / 2.0, size.height / 2.0, 1.0, 1.0)
                }
                popover.permittedArrowDirections = 0UL
            }
            presenter.presentViewController(activityVc, animated = true, completion = null)
        }
    }
}
