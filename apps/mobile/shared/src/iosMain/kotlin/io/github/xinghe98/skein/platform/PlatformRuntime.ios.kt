package io.github.xinghe98.skein.platform

import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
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
import kotlin.coroutines.resume
import kotlin.math.max
import kotlinx.cinterop.ExperimentalForeignApi
import kotlinx.cinterop.addressOf
import kotlinx.cinterop.ptr
import kotlinx.cinterop.reinterpret
import kotlinx.cinterop.useContents
import kotlinx.cinterop.usePinned
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.IO
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.launch
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import platform.AVFAudio.AVAudioPlayer
import platform.AVFAudio.AVAudioPlayerDelegateProtocol
import platform.AVFAudio.AVAudioSession
import platform.AVFAudio.AVAudioSessionCategoryAmbient
import platform.AVFAudio.AVAudioSessionCategoryOptionMixWithOthers
import platform.AVFAudio.setActive
import platform.CoreFoundation.CFDataRef
import platform.CoreFoundation.CFDictionaryCreateMutable
import platform.CoreFoundation.CFDictionaryGetValue
import platform.CoreFoundation.CFDictionaryRef
import platform.CoreFoundation.CFDictionarySetValue
import platform.CoreFoundation.CFMutableDictionaryRef
import platform.CoreFoundation.CFRelease
import platform.CoreFoundation.CFRetain
import platform.CoreFoundation.CFTypeRef
import platform.CoreFoundation.kCFAllocatorDefault
import platform.CoreFoundation.kCFBooleanTrue
import platform.CoreFoundation.kCFTypeDictionaryKeyCallBacks
import platform.CoreFoundation.kCFTypeDictionaryValueCallBacks
import platform.CoreGraphics.CGBitmapContextCreate
import platform.CoreGraphics.CGColorSpaceCreateDeviceGray
import platform.CoreGraphics.CGColorSpaceRef
import platform.CoreGraphics.CGColorSpaceRelease
import platform.CoreGraphics.CGContextDrawImage
import platform.CoreGraphics.CGContextRef
import platform.CoreGraphics.CGContextRelease
import platform.CoreGraphics.CGContextSetInterpolationQuality
import platform.CoreGraphics.CGImageRef
import platform.CoreGraphics.CGImageRelease
import platform.CoreGraphics.CGRectMake
import platform.CoreGraphics.CGSizeMake
import platform.CoreGraphics.kCGInterpolationNone
import platform.CoreImage.*
import platform.Foundation.CFBridgingRelease
import platform.Foundation.CFBridgingRetain
import platform.Foundation.NSBundle
import platform.Foundation.NSData
import platform.Foundation.NSDate
import platform.Foundation.NSError
import platform.Foundation.NSFileManager
import platform.Foundation.NSFileModificationDate
import platform.Foundation.NSLocale
import platform.Foundation.NSLock
import platform.Foundation.NSNotificationCenter
import platform.Foundation.NSNumber
import platform.Foundation.NSOperationQueue
import platform.Foundation.NSTemporaryDirectory
import platform.Foundation.NSThread
import platform.Foundation.NSURL
import platform.Foundation.NSUUID
import platform.Foundation.base64EncodedStringWithOptions
import platform.Foundation.currentLocale
import platform.Foundation.dataWithBytes
import platform.Foundation.dataWithContentsOfURL
import platform.Foundation.languageCode
import platform.Foundation.lastPathComponent
import platform.Foundation.preferredLanguages
import platform.Foundation.setValue
import platform.Foundation.timeIntervalSince1970
import platform.Foundation.writeToURL
import platform.ImageIO.CGImageSourceCopyPropertiesAtIndex
import platform.ImageIO.CGImageSourceCreateThumbnailAtIndex
import platform.ImageIO.CGImageSourceCreateWithData
import platform.ImageIO.CGImageSourceRef
import platform.ImageIO.kCGImagePropertyPixelHeight
import platform.ImageIO.kCGImagePropertyPixelWidth
import platform.ImageIO.kCGImageSourceCreateThumbnailFromImageAlways
import platform.ImageIO.kCGImageSourceCreateThumbnailWithTransform
import platform.ImageIO.kCGImageSourceShouldCacheImmediately
import platform.ImageIO.kCGImageSourceThumbnailMaxPixelSize
import platform.PhotosUI.PHPickerConfiguration
import platform.PhotosUI.PHPickerConfigurationAssetRepresentationModeCurrent
import platform.PhotosUI.PHPickerFilter
import platform.PhotosUI.PHPickerResult
import platform.PhotosUI.PHPickerViewController
import platform.PhotosUI.PHPickerViewControllerDelegateProtocol
import platform.UIKit.UIAccessibilityIsReduceMotionEnabled
import platform.UIKit.UIAccessibilityReduceMotionStatusDidChangeNotification
import platform.UIKit.UIActivityViewController
import platform.UIKit.UIApplication
import platform.UIKit.UIApplicationDidBecomeActiveNotification
import platform.UIKit.UIApplicationOpenSettingsURLString
import platform.UIKit.UIDocumentPickerDelegateProtocol
import platform.UIKit.UIDocumentPickerViewController
import platform.UIKit.UIGraphicsImageRenderer
import platform.UIKit.UIGraphicsImageRendererFormat
import platform.UIKit.UIImage
import platform.UIKit.UIImageJPEGRepresentation
import platform.UIKit.UIImagePNGRepresentation
import platform.UIKit.UIPasteboard
import platform.UIKit.UIViewController
import platform.UIKit.UIWindow
import platform.UIKit.UIWindowScene
import platform.UIKit.popoverPresentationController
import platform.UIKit.registerForRemoteNotifications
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
    val preferred = (NSLocale.preferredLanguages.firstOrNull() as? String)?.trim().orEmpty()
    val lang = preferred.ifEmpty { NSLocale.currentLocale.languageCode }
    return if (lang.startsWith("zh", ignoreCase = true)) "zh-CN" else "en-US"
}

actual fun platformIoDispatcher(): CoroutineDispatcher = Dispatchers.IO

actual object PlatformBuildInfo {
    actual val versionCode: Long =
        (NSBundle.mainBundle.infoDictionary?.get("CFBundleVersion") as? String)
            ?.trim()
            ?.toLongOrNull()
            ?.takeIf { it > 0L }
            ?: 1L
    actual val versionName: String =
        (NSBundle.mainBundle.infoDictionary?.get("CFBundleShortVersionString") as? String)
            ?.trim()
            ?.takeIf { it.isNotEmpty() }
            ?: "0.1.38"
    actual val targetPlatform: String = ProtocolConstants.UPDATE_TARGET_IOS
    actual val hasNativeGoCore: Boolean
        get() = IosRuntimeBridgeHolder.delegate?.isLinked == true
}

@OptIn(ExperimentalForeignApi::class)
private inline fun runOnIosMainThread(crossinline block: () -> Unit) {
    if (NSThread.isMainThread) {
        block()
    } else {
        dispatch_async(dispatch_get_main_queue()) {
            block()
        }
    }
}

@OptIn(ExperimentalForeignApi::class)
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
            runOnIosMainThread {
                UIApplication.sharedApplication.openURL(
                    url = nsUrl,
                    options = emptyMap<Any?, Any>(),
                    completionHandler = null,
                )
            }
        }
    }
}

@OptIn(ExperimentalForeignApi::class)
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
            val (picked, firstError) = withContext(Dispatchers.IO) {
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
    // iOS navigation uses header back controls and in-app interactive edge swipe-back gestures.
}

actual val platformInteractiveSwipeBackEnabled: Boolean = true

@OptIn(ExperimentalForeignApi::class)
private object IosReduceMotionObserver {
    private val lock = PlatformLock()
    private val reducedMotionState = mutableStateOf(false)
    private var initialized: Boolean = false

    val isReduceMotionEnabled: Boolean
        get() {
            ensureInitialized()
            return reducedMotionState.value
        }

    private fun ensureInitialized() {
        if (initialized) return
        val shouldRegister = lock.withLock {
            if (initialized) {
                false
            } else {
                initialized = true
                true
            }
        }
        if (!shouldRegister) return
        reducedMotionState.value = UIAccessibilityIsReduceMotionEnabled()
        NSNotificationCenter.defaultCenter.addObserverForName(
            UIAccessibilityReduceMotionStatusDidChangeNotification,
            `object` = null,
            queue = NSOperationQueue.mainQueue,
        ) { _ ->
            reducedMotionState.value = UIAccessibilityIsReduceMotionEnabled()
        }
    }
}

@Composable
actual fun rememberPlatformReduceMotion(): Boolean = IosReduceMotionObserver.isReduceMotionEnabled

@OptIn(ExperimentalForeignApi::class)
internal fun openIosAppSettings() {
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
                onResult(notificationsEnabled, false)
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

@OptIn(ExperimentalForeignApi::class)
actual fun encodeQrMatrix(content: String, quietZone: Int): QrMatrix? {
    if (content.isBlank()) return null
    return runCatching {
        val payloadData = content.encodeToByteArray().toIosNSData()
        val filter = CIFilter.filterWithName("CIQRCodeGenerator") ?: return@runCatching null
        filter.setValue(payloadData, forKey = "inputMessage")
        filter.setValue("M", forKey = "inputCorrectionLevel")

        val outputImage = filter.outputImage ?: return@runCatching null
        val extent = outputImage.extent
        val (w, h) = extent.useContents {
            size.width.toInt() to size.height.toInt()
        }
        if (w <= 0 || h <= 0) return@runCatching null

        val cgImage: CGImageRef = CIContext.context().createCGImage(outputImage, fromRect = extent)
            ?: return@runCatching null

        val rawBytes = ByteArray(w * h)
        var colorSpace: CGColorSpaceRef? = null
        try {
            colorSpace = CGColorSpaceCreateDeviceGray() ?: return@runCatching null
            val drawn = rawBytes.usePinned { pinned ->
                var ctx: CGContextRef? = null
                try {
                    ctx = CGBitmapContextCreate(
                        data = pinned.addressOf(0),
                        width = w.toULong(),
                        height = h.toULong(),
                        bitsPerComponent = 8UL,
                        bytesPerRow = w.toULong(),
                        space = colorSpace,
                        bitmapInfo = 0u,
                    )
                    val bitmapCtx = ctx ?: return@usePinned false
                    CGContextSetInterpolationQuality(bitmapCtx, kCGInterpolationNone)
                    CGContextDrawImage(
                        bitmapCtx,
                        CGRectMake(0.0, 0.0, w.toDouble(), h.toDouble()),
                        cgImage,
                    )
                    true
                } finally {
                    if (ctx != null) CGContextRelease(ctx)
                }
            }
            if (!drawn) return@runCatching null
        } finally {
            if (colorSpace != null) CGColorSpaceRelease(colorSpace)
            CGImageRelease(cgImage)
        }

        val q = quietZone.coerceAtLeast(0)
        val outW = w + q * 2
        val outH = h + q * 2
        val bits = BooleanArray(outW * outH)
        for (y in 0 until h) {
            val srcRow = y * w
            val dstRow = (y + q) * outW + q
            for (x in 0 until w) {
                val luminance = rawBytes[srcRow + x].toInt() and 0xFF
                bits[dstRow + x] = luminance < 128
            }
        }
        QrMatrix(width = outW, height = outH, modules = bits)
    }.getOrNull()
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

private fun computeScaledDimensions(width: Int, height: Int, maxDim: Int): Pair<Int, Int> {
    if (width <= 0 || height <= 0) return width to height
    val longest = max(width, height)
    if (longest <= maxDim) return width to height
    val scale = maxDim.toDouble() / longest.toDouble()
    val targetW = (width * scale).toInt().coerceAtLeast(1)
    val targetH = (height * scale).toInt().coerceAtLeast(1)
    return targetW to targetH
}

@OptIn(ExperimentalForeignApi::class)
private fun scaleIosUiImageIfNeeded(
    image: UIImage,
    maxDimensionPx: Int = IMAGE_MAX_DIMENSION_PX,
): UIImage {
    val (pixelW, pixelH) = image.size.useContents {
        val imgScale = image.scale.takeIf { it > 0.0 } ?: 1.0
        (width * imgScale).toInt() to (height * imgScale).toInt()
    }
    if (pixelW <= 0 || pixelH <= 0) return image
    val (targetW, targetH) = computeScaledDimensions(pixelW, pixelH, maxDimensionPx)
    if (targetW == pixelW && targetH == pixelH) return image
    val format = UIGraphicsImageRendererFormat.defaultFormat().apply {
        scale = 1.0
        opaque = false
    }
    val renderer = UIGraphicsImageRenderer(
        size = CGSizeMake(targetW.toDouble(), targetH.toDouble()),
        format = format,
    )
    return renderer.imageWithActions { _ ->
        image.drawInRect(CGRectMake(0.0, 0.0, targetW.toDouble(), targetH.toDouble()))
    }
}

@OptIn(ExperimentalForeignApi::class)
private fun readIosImagePixelDimensions(nsData: NSData): Pair<Int, Int>? {
    val cfDataRaw = CFBridgingRetain(nsData) ?: return null
    val cfData: CFDataRef = cfDataRaw.reinterpret()
    var imageSource: CGImageSourceRef? = null
    var propsRef: CFDictionaryRef? = null
    try {
        imageSource = CGImageSourceCreateWithData(cfData, null) ?: return null
        propsRef = CGImageSourceCopyPropertiesAtIndex(imageSource, 0UL, null) ?: return null
        val widthRaw = CFDictionaryGetValue(propsRef, kCGImagePropertyPixelWidth)
        val heightRaw = CFDictionaryGetValue(propsRef, kCGImagePropertyPixelHeight)
        val widthObj = widthRaw?.let { CFBridgingRelease(CFRetain(it)) }
        val heightObj = heightRaw?.let { CFBridgingRelease(CFRetain(it)) }
        val width = (widthObj as? Number)?.toInt() ?: (widthObj as? NSNumber)?.intValue ?: 0
        val height = (heightObj as? Number)?.toInt() ?: (heightObj as? NSNumber)?.intValue ?: 0
        return if (width > 0 && height > 0) width to height else null
    } finally {
        if (propsRef != null) CFRelease(propsRef)
        if (imageSource != null) CFRelease(imageSource)
        CFRelease(cfData)
    }
}

@OptIn(ExperimentalForeignApi::class)
private fun decodeDownscaledIosImage(
    nsData: NSData,
    maxDimensionPx: Int = IMAGE_MAX_DIMENSION_PX,
): UIImage? {
    val origDims = readIosImagePixelDimensions(nsData)
    val effectiveMaxDim = if (origDims != null) {
        minOf(max(origDims.first, origDims.second), maxDimensionPx).coerceAtLeast(1)
    } else {
        maxDimensionPx
    }

    val cfDataRaw = CFBridgingRetain(nsData)
    if (cfDataRaw != null) {
        val cfData: CFDataRef = cfDataRaw.reinterpret()
        var imageSource: CGImageSourceRef? = null
        var options: CFMutableDictionaryRef? = null
        var cfMaxPixel: CFTypeRef? = null
        var thumbnail: CGImageRef? = null
        try {
            imageSource = CGImageSourceCreateWithData(cfData, null)
            if (imageSource != null) {
                options = CFDictionaryCreateMutable(
                    kCFAllocatorDefault,
                    4L,
                    kCFTypeDictionaryKeyCallBacks.ptr,
                    kCFTypeDictionaryValueCallBacks.ptr,
                )
                if (options != null) {
                    cfMaxPixel = CFBridgingRetain(NSNumber(int = effectiveMaxDim))
                    CFDictionarySetValue(options, kCGImageSourceCreateThumbnailFromImageAlways, kCFBooleanTrue)
                    CFDictionarySetValue(options, kCGImageSourceCreateThumbnailWithTransform, kCFBooleanTrue)
                    CFDictionarySetValue(options, kCGImageSourceShouldCacheImmediately, kCFBooleanTrue)
                    if (cfMaxPixel != null) {
                        CFDictionarySetValue(options, kCGImageSourceThumbnailMaxPixelSize, cfMaxPixel)
                    }
                    thumbnail = CGImageSourceCreateThumbnailAtIndex(imageSource, 0UL, options)
                    if (thumbnail != null) {
                        return UIImage.imageWithCGImage(thumbnail)
                    }
                }
            }
        } finally {
            if (thumbnail != null) CGImageRelease(thumbnail)
            if (cfMaxPixel != null) CFRelease(cfMaxPixel)
            if (options != null) CFRelease(options)
            if (imageSource != null) CFRelease(imageSource)
            CFRelease(cfData)
        }
    }

    return UIImage.imageWithData(nsData)?.let { scaleIosUiImageIfNeeded(it, maxDimensionPx) }
}

@OptIn(ExperimentalForeignApi::class)
private fun encodeIosNormalizedImage(
    image: UIImage,
    preferPng: Boolean,
): Pair<NSData, String>? {
    if (preferPng) {
        val pngData = UIImagePNGRepresentation(image)
        if (pngData != null && pngData.length > 0UL && pngData.length <= IMAGE_REENCODE_THRESHOLD_BYTES.toULong()) {
            return pngData to "image/png"
        }
        val jpgData = UIImageJPEGRepresentation(image, 0.88)?.let { candidate ->
            if (candidate.length > IMAGE_REENCODE_THRESHOLD_BYTES.toULong()) {
                UIImageJPEGRepresentation(image, 0.75) ?: candidate
            } else {
                candidate
            }
        }
        if (jpgData != null && jpgData.length > 0UL) {
            return jpgData to "image/jpeg"
        }
        if (pngData != null && pngData.length > 0UL) {
            return pngData to "image/png"
        }
        return null
    }

    val jpgData = UIImageJPEGRepresentation(image, 0.88)?.let { candidate ->
        if (candidate.length > IMAGE_REENCODE_THRESHOLD_BYTES.toULong()) {
            UIImageJPEGRepresentation(image, 0.75) ?: candidate
        } else {
            candidate
        }
    }
    return if (jpgData != null && jpgData.length > 0UL) jpgData to "image/jpeg" else null
}

@OptIn(ExperimentalForeignApi::class)
private fun encodeIosUiImageAttachment(
    image: UIImage,
    fileName: String,
): Result<ContextAttachment> {
    val normalized = scaleIosUiImageIfNeeded(image, IMAGE_MAX_DIMENSION_PX)
    val (finalNsData, finalMime) = encodeIosNormalizedImage(normalized, preferPng = true)
        ?: return Result.failure(IllegalArgumentException("Unable to encode clipboard image"))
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

@OptIn(ExperimentalForeignApi::class)
private fun readIosAttachmentFromData(
    nsData: NSData,
    fileName: String,
    preferredMimeType: String?,
    isImagePick: Boolean,
): Result<ContextAttachment> {
    if (nsData.length == 0UL) {
        return Result.failure(IllegalStateException("Unable to read selected file"))
    }
    val ext = if (fileName.contains('.')) fileName.substringAfterLast('.', "").lowercase() else ""
    val mimeType = preferredMimeType?.takeIf { it.isNotBlank() } ?: if (ext.isNotEmpty()) {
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

    if (nsData.length > ATTACHMENT_MAX_BYTES.toULong()) {
        val decoded = decodeDownscaledIosImage(nsData, IMAGE_MAX_DIMENSION_PX)
            ?: return Result.failure(AttachmentTooLargeException(ATTACHMENT_MAX_MB))
        val (encoded, encodedMime) = encodeIosNormalizedImage(decoded, preferPng = false)
            ?: return Result.failure(IllegalArgumentException("Unable to encode image attachment"))
        if (encoded.length > ATTACHMENT_MAX_BYTES.toULong()) {
            return Result.failure(AttachmentTooLargeException(ATTACHMENT_MAX_MB))
        }
        return buildUploadedContextAttachment(
            fileName = fileName,
            mimeType = encodedMime,
            bytes = encoded.toByteArray(),
            base64Encoder = { encoded.base64EncodedStringWithOptions(0UL) },
            forceImage = true,
        )
    }

    var finalNsData: NSData = nsData
    var finalBytes: ByteArray = nsData.toByteArray()
    var finalMime: String? = mimeType
    val isImage = likelyImage || isImageAttachmentCandidate(fileName, mimeType, finalBytes, forceImage = isImagePick)

    if (isImage) {
        val detectedMime = detectSupportedImageMime(finalBytes)
        val dims = readIosImagePixelDimensions(nsData)
        val maxDim = dims?.let { max(it.first, it.second) } ?: -1
        val needsTranscode = detectedMime == null ||
            dims == null ||
            maxDim > IMAGE_MAX_DIMENSION_PX ||
            nsData.length > IMAGE_REENCODE_THRESHOLD_BYTES.toULong()
        if (needsTranscode) {
            val decoded = decodeDownscaledIosImage(nsData, IMAGE_MAX_DIMENSION_PX)
                ?: return Result.failure(IllegalArgumentException("Unable to decode image attachment"))
            val (encoded, encodedMime) = encodeIosNormalizedImage(
                image = decoded,
                preferPng = detectedMime == "image/png",
            ) ?: return Result.failure(IllegalArgumentException("Unable to encode image attachment"))
            if (encoded.length > ATTACHMENT_MAX_BYTES.toULong()) {
                return Result.failure(AttachmentTooLargeException(ATTACHMENT_MAX_MB))
            }
            finalNsData = encoded
            finalBytes = encoded.toByteArray()
            finalMime = encodedMime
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

@OptIn(ExperimentalForeignApi::class)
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
    return readIosAttachmentFromData(
        nsData = nsData,
        fileName = fileName,
        preferredMimeType = null,
        isImagePick = isImagePick,
    )
}

@OptIn(ExperimentalForeignApi::class)
private suspend fun loadPhotoPickerResultData(
    result: PHPickerResult,
): Result<Pair<NSData, String>> = suspendCancellableCoroutine { cont ->
    val provider = result.itemProvider
    val typeId = if (provider.hasItemConformingToTypeIdentifier(UTTypeImage.identifier)) {
        UTTypeImage.identifier
    } else {
        (provider.registeredTypeIdentifiers.firstOrNull() as? String) ?: UTTypeImage.identifier
    }
    val progress = provider.loadFileRepresentationForTypeIdentifier(typeId) { url, error ->
        val outcome: Result<Pair<NSData, String>> = if (error != null || url == null) {
            Result.failure(
                IllegalStateException(error?.localizedDescription ?: "Unable to load selected photo"),
            )
        } else {
            // Copy temp file bytes synchronously BEFORE returning from Apple's completion block,
            // because iOS deletes the temporary representation as soon as this callback returns.
            val copiedData = NSData.dataWithContentsOfURL(url)
            if (copiedData == null || copiedData.length == 0UL) {
                Result.failure(IllegalStateException("Unable to read selected photo"))
            } else {
                val suggested = provider.suggestedName?.trim()?.takeIf { it.isNotEmpty() }
                val leaf = url.lastPathComponent?.trim()?.takeIf { it.isNotEmpty() }
                val leafExt = leaf
                    ?.takeIf { it.contains('.') }
                    ?.substringAfterLast('.', "")
                    ?.takeIf { it.isNotEmpty() }
                val resolvedName = when {
                    suggested != null && suggested.contains('.') -> suggested
                    suggested != null && leafExt != null -> "$suggested.$leafExt"
                    suggested != null -> suggested
                    leaf != null -> leaf
                    else -> "image"
                }
                Result.success(copiedData to resolvedName)
            }
        }
        if (cont.isActive) {
            cont.resume(outcome)
        }
    }
    cont.invokeOnCancellation {
        runCatching { progress.cancel() }
    }
}

@OptIn(ExperimentalForeignApi::class)
private class IosPhotoPickerDelegate(
    private val coroutineScope: CoroutineScope,
    private val getLocale: () -> String,
    private val onPicked: (List<ContextAttachment>) -> Unit,
    private val onError: (String) -> Unit,
    private val onComplete: (NSObject) -> Unit,
) : NSObject(), PHPickerViewControllerDelegateProtocol {

    override fun picker(
        picker: PHPickerViewController,
        didFinishPicking: List<*>,
    ) {
        picker.dismissViewControllerAnimated(true, completion = null)
        val results = didFinishPicking.mapNotNull { it as? PHPickerResult }
        if (results.isEmpty()) {
            onComplete(this)
            return
        }
        val locale = getLocale()
        val self = this
        coroutineScope.launch(Dispatchers.IO) {
            try {
                val picked = ArrayList<ContextAttachment>(results.size)
                var firstError: String? = null
                for (result in results) {
                    loadPhotoPickerResultData(result).fold(
                        onSuccess = { (nsData, fileName) ->
                            readIosAttachmentFromData(
                                nsData = nsData,
                                fileName = fileName,
                                preferredMimeType = null,
                                isImagePick = true,
                            )
                                .onSuccess { picked.add(it) }
                                .onFailure { err ->
                                    if (firstError == null) {
                                        firstError = formatIosAttachmentError(locale, err)
                                    }
                                }
                        },
                        onFailure = { err ->
                            if (firstError == null) {
                                firstError = formatIosAttachmentError(locale, err)
                            }
                        },
                    )
                }
                withContext(Dispatchers.Main) {
                    if (picked.isNotEmpty()) {
                        onPicked(picked)
                    }
                    if (firstError != null) {
                        onError(firstError)
                    }
                }
            } finally {
                withContext(NonCancellable + Dispatchers.Main) {
                    onComplete(self)
                }
            }
        }
    }
}

@OptIn(ExperimentalForeignApi::class)
private class IosDocumentPickerDelegate(
    private val isImagePick: Boolean,
    private val coroutineScope: CoroutineScope,
    private val getLocale: () -> String,
    private val onPicked: (List<ContextAttachment>) -> Unit,
    private val onError: (String) -> Unit,
    private val onComplete: (NSObject) -> Unit,
) : NSObject(), UIDocumentPickerDelegateProtocol {

    override fun documentPicker(
        controller: UIDocumentPickerViewController,
        didPickDocumentsAtURLs: List<*>,
    ) {
        val urls = didPickDocumentsAtURLs.mapNotNull { it as? NSURL }
        if (urls.isEmpty()) {
            onComplete(this)
            return
        }
        val locale = getLocale()
        val self = this
        coroutineScope.launch(Dispatchers.IO) {
            try {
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
                withContext(Dispatchers.Main) {
                    if (picked.isNotEmpty()) {
                        onPicked(picked)
                    }
                    if (firstError != null) {
                        onError(firstError)
                    }
                }
            } finally {
                withContext(NonCancellable + Dispatchers.Main) {
                    onComplete(self)
                }
            }
        }
    }

    override fun documentPickerWasCancelled(controller: UIDocumentPickerViewController) {
        onComplete(this)
    }
}

@OptIn(ExperimentalForeignApi::class)
@Composable
actual fun rememberPlatformAttachmentPicker(
    onPicked: (List<ContextAttachment>) -> Unit,
    onError: (String) -> Unit,
): PlatformAttachmentPicker {
    val locale = LocalSkeinLocale.current
    val coroutineScope = rememberCoroutineScope()
    val currentOnPicked by rememberUpdatedState(onPicked)
    val currentOnError by rememberUpdatedState(onError)
    val currentLocale by rememberUpdatedState(locale)

    val holder = remember(coroutineScope) {
        object : PlatformAttachmentPicker {
            val activeDelegates = mutableSetOf<NSObject>()

            override fun launchImagePicker() {
                runOnIosMainThread {
                    val presenter = findTopIosViewController()
                    if (presenter == null) {
                        currentOnError(skeinString(currentLocale, SkeinStr.composer_attachment_read_failed))
                        return@runOnIosMainThread
                    }
                    val config = PHPickerConfiguration().apply {
                        filter = PHPickerFilter.imagesFilter
                        selectionLimit = 0L
                        preferredAssetRepresentationMode = PHPickerConfigurationAssetRepresentationModeCurrent
                    }
                    val delegate = IosPhotoPickerDelegate(
                        coroutineScope = coroutineScope,
                        getLocale = { currentLocale },
                        onPicked = { currentOnPicked(it) },
                        onError = { currentOnError(it) },
                        onComplete = { activeDelegates.remove(it) },
                    )
                    activeDelegates.add(delegate)
                    val picker = PHPickerViewController(configuration = config).apply {
                        this.delegate = delegate
                    }
                    presenter.presentViewController(picker, animated = true, completion = null)
                }
            }

            override fun launchFilePicker() {
                runOnIosMainThread {
                    val presenter = findTopIosViewController()
                    if (presenter == null) {
                        currentOnError(skeinString(currentLocale, SkeinStr.composer_attachment_read_failed))
                        return@runOnIosMainThread
                    }
                    val delegate = IosDocumentPickerDelegate(
                        isImagePick = false,
                        coroutineScope = coroutineScope,
                        getLocale = { currentLocale },
                        onPicked = { currentOnPicked(it) },
                        onError = { currentOnError(it) },
                        onComplete = { activeDelegates.remove(it) },
                    )
                    activeDelegates.add(delegate)
                    val picker = UIDocumentPickerViewController(
                        forOpeningContentTypes = listOf(UTTypeItem),
                        asCopy = true,
                    ).apply {
                        allowsMultipleSelection = true
                        this.delegate = delegate
                    }
                    presenter.presentViewController(picker, animated = true, completion = null)
                }
            }
        }
    }

    DisposableEffect(holder) {
        onDispose {
            holder.activeDelegates.clear()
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
        val isPasteShortcut = keyEvent.type == KeyEventType.KeyDown &&
            keyEvent.key == Key.V &&
            (keyEvent.isMetaPressed || keyEvent.isCtrlPressed) &&
            !keyEvent.isAltPressed &&
            !keyEvent.isShiftPressed
        if (!isPasteShortcut) return@onPreviewKeyEvent false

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

private const val IOS_ARTIFACT_STALE_AGE_SECONDS: Double = 3600.0

@OptIn(ExperimentalForeignApi::class)
private fun pruneStaleIosArtifacts(dirPath: String) {
    runCatching {
        val fm = NSFileManager.defaultManager
        val entries = fm.contentsOfDirectoryAtPath(dirPath, error = null) ?: return@runCatching
        val nowSeconds = NSDate().timeIntervalSince1970
        for (rawEntry in entries) {
            val name = rawEntry as? String ?: continue
            val entryPath = "$dirPath/$name"
            val attrs = fm.attributesOfItemAtPath(entryPath, error = null) ?: continue
            val modDate = attrs[NSFileModificationDate] as? NSDate ?: continue
            if ((nowSeconds - modDate.timeIntervalSince1970) > IOS_ARTIFACT_STALE_AGE_SECONDS) {
                fm.removeItemAtPath(entryPath, error = null)
            }
        }
    }
}

@OptIn(ExperimentalForeignApi::class)
private fun presentIosShareSheet(fileUrl: NSURL) {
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
            pruneStaleIosArtifacts(dirPath)
            val fileUrl = NSURL.fileURLWithPath("$dirPath/$safeName")
            val wrote = bytes.toIosNSData().writeToURL(fileUrl, atomically = true)
            require(wrote) { "Failed to write temporary artifact file" }
            if (NSThread.isMainThread) {
                presentIosShareSheet(fileUrl)
            } else {
                dispatch_async(dispatch_get_main_queue()) {
                    runCatching { presentIosShareSheet(fileUrl) }
                }
            }
        }
    }
}
