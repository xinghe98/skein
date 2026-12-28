package io.github.xinghe98.skein.platform

import android.Manifest
import android.app.Activity
import android.app.NotificationManager
import android.content.ActivityNotFoundException
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.ContextWrapper
import android.content.Intent
import android.content.pm.PackageManager
import android.database.ContentObserver
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.ImageDecoder
import android.media.AudioAttributes
import android.media.AudioFormat
import android.media.AudioTrack
import android.net.Uri
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.PowerManager
import android.provider.OpenableColumns
import android.provider.Settings
import android.util.Base64
import androidx.activity.compose.BackHandler
import androidx.activity.compose.LocalActivityResultRegistryOwner
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.content.MediaType
import androidx.compose.foundation.content.ReceiveContentListener
import androidx.compose.foundation.content.consume
import androidx.compose.foundation.content.contentReceiver
import androidx.compose.foundation.content.hasMediaType
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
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
import androidx.compose.ui.platform.LocalContext
import androidx.core.app.ActivityCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import androidx.core.content.FileProvider
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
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
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.shared.BuildConfig
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.ByteArrayOutputStream
import java.io.File
import java.security.MessageDigest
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
    actual val versionCode: Long = BuildConfig.APP_VERSION_CODE
    actual val versionName: String = BuildConfig.APP_VERSION_NAME
    actual val targetPlatform: String = ProtocolConstants.UPDATE_TARGET_ANDROID
    actual val hasNativeGoCore: Boolean = BuildConfig.HAS_GOMOBILE_AAR
}

@Suppress("DEPRECATION")
private fun readAndroidSigningCertSha256(context: Context): String = runCatching {
    val pm = context.packageManager
    val pkgName = context.packageName
    val certBytes: ByteArray? = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
        val pkgInfo = pm.getPackageInfo(pkgName, PackageManager.GET_SIGNING_CERTIFICATES)
        val signingInfo = pkgInfo.signingInfo
        val signers = if (signingInfo != null) {
            if (signingInfo.hasMultipleSigners()) {
                signingInfo.apkContentsSigners
            } else {
                signingInfo.signingCertificateHistory?.takeIf { it.isNotEmpty() }
                    ?: signingInfo.apkContentsSigners
            }
        } else {
            null
        }
        signers?.firstOrNull()?.toByteArray()
    } else {
        val pkgInfo = pm.getPackageInfo(pkgName, PackageManager.GET_SIGNATURES)
        pkgInfo.signatures?.firstOrNull()?.toByteArray()
    }
    if (certBytes == null || certBytes.isEmpty()) {
        return@runCatching ""
    }
    val digest = MessageDigest.getInstance("SHA-256").digest(certBytes)
    digest.joinToString(separator = "") { b -> "%02x".format(Locale.US, b.toInt() and 0xff) }
}.getOrDefault("")

private fun readAndroidCanRequestPackageInstalls(context: Context): Boolean =
    runCatching { context.packageManager.canRequestPackageInstalls() }.getOrDefault(false)

@Composable
actual fun rememberPlatformAppUpdater(
    onInstallPermissionRefreshed: (Boolean) -> Unit,
): PlatformAppUpdater {
    val context = LocalContext.current
    val appContext = context.applicationContext
    val lifecycleOwner = LocalLifecycleOwner.current
    val currentOnPermissionRefreshed by rememberUpdatedState(onInstallPermissionRefreshed)

    DisposableEffect(lifecycleOwner, appContext) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME) {
                currentOnPermissionRefreshed(readAndroidCanRequestPackageInstalls(appContext))
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
        }
    }

    return remember(context, appContext) {
        val cachedSigningCertSha256 = readAndroidSigningCertSha256(appContext)
        object : PlatformAppUpdater {
            override val canSelfInstall: Boolean = true

            override fun updatesCacheDirPath(): String =
                File(appContext.cacheDir, "skein_updates").apply { mkdirs() }.absolutePath

            override fun installedSigningCertSha256(): String = cachedSigningCertSha256

            override fun canRequestPackageInstalls(): Boolean =
                readAndroidCanRequestPackageInstalls(appContext)

            override fun openUnknownSourcesSettings(): Result<Unit> = runCatching {
                val intents = listOf(
                    Intent(
                        Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                        Uri.parse("package:${appContext.packageName}"),
                    ).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
                    Intent(
                        Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
                        Uri.fromParts("package", appContext.packageName, null),
                    ).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
                )
                var launched = false
                var lastErr: Throwable? = null
                for (intent in intents) {
                    try {
                        appContext.startActivity(intent)
                        launched = true
                        break
                    } catch (e: Throwable) {
                        lastErr = e
                    }
                }
                if (!launched) {
                    throw lastErr ?: IllegalStateException("Unable to open unknown app sources settings")
                }
            }

            override fun installApk(apkPath: String): PlatformInstallResult {
                val file = File(apkPath)
                if (!file.isFile) {
                    return PlatformInstallResult.Failed("Update package file not found")
                }
                if (!canRequestPackageInstalls()) {
                    openUnknownSourcesSettings()
                    return PlatformInstallResult.PermissionRequired
                }
                return runCatching {
                    val uri = FileProvider.getUriForFile(
                        appContext,
                        "${appContext.packageName}.fileprovider",
                        file,
                    )
                    val isActivityContext = context is android.app.Activity
                    val installIntent = Intent(Intent.ACTION_VIEW).apply {
                        setDataAndType(uri, "application/vnd.android.package-archive")
                        clipData = ClipData.newRawUri(file.name, uri)
                        addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                        if (!isActivityContext) {
                            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                        }
                    }
                    context.startActivity(installIntent)
                    PlatformInstallResult.Launched
                }.getOrElse { err ->
                    PlatformInstallResult.Failed(
                        err.message?.takeIf { it.isNotBlank() }
                            ?: err::class.simpleName
                            ?: "Install failed",
                    )
                }
            }

            override fun openExternalUpdateUrl(url: String): Result<Unit> = runCatching {
                val trimmed = url.trim()
                require(
                    trimmed.startsWith("https://", ignoreCase = true) ||
                        trimmed.startsWith("http://", ignoreCase = true),
                ) { "Unsupported update URL scheme" }
                val isActivityContext = context is android.app.Activity
                val viewIntent = Intent(Intent.ACTION_VIEW, Uri.parse(trimmed)).apply {
                    if (!isActivityContext) {
                        addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                    }
                }
                context.startActivity(viewIntent)
            }
        }
    }
}

internal const val MAX_CLIPBOARD_CHARS: Int = 250_000

internal fun clampClipboardText(text: String, maxChars: Int = MAX_CLIPBOARD_CHARS): String =
    if (text.length > maxChars) text.take(maxChars) else text

@Composable
actual fun rememberPlatformClipboard(): PlatformClipboard {
    val context = LocalContext.current.applicationContext
    return remember(context) {
        object : PlatformClipboard {
            private val manager: ClipboardManager? =
                runCatching {
                    context.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager
                }.getOrNull()

            override fun copyText(label: String, text: String) {
                val safeText = clampClipboardText(text)
                runCatching {
                    manager?.setPrimaryClip(ClipData.newPlainText(label, safeText))
                }
            }

            override suspend fun pasteText(): String? = runCatching {
                val clip = manager?.primaryClip ?: return@runCatching null
                if (clip.itemCount <= 0) return@runCatching null
                val item = clip.getItemAt(0) ?: return@runCatching null
                if (item.text != null) {
                    item.text?.toString()
                } else {
                    runCatching { item.coerceToText(context)?.toString() }.getOrNull()
                }
            }.getOrNull()

            override suspend fun pasteAttachments(locale: String): ClipboardPasteResult {
                val clip = runCatching { manager?.primaryClip }.getOrNull()
                    ?: return ClipboardPasteResult()
                val uris = extractClipUris(clip)
                val descHasImage = clip.description?.hasMimeType("image/*") == true
                if (uris.isEmpty()) {
                    val plainText = runCatching {
                        if (clip.itemCount <= 0) return@runCatching null
                        val item = clip.getItemAt(0) ?: return@runCatching null
                        if (item.text != null) {
                            item.text?.toString()
                        } else {
                            runCatching { item.coerceToText(context)?.toString() }.getOrNull()
                        }
                    }.getOrNull()
                    return ClipboardPasteResult(text = plainText)
                }
                return runCatching {
                    val (picked, firstError) = readAndroidClipUris(
                        context = context,
                        uris = uris,
                        descHasImage = descHasImage,
                        locale = locale,
                    )
                    val fallbackText = if (picked.isEmpty()) pasteText() else null
                    ClipboardPasteResult(
                        attachments = picked,
                        text = fallbackText,
                        errorMessage = firstError,
                    )
                }.getOrElse { err ->
                    ClipboardPasteResult(
                        errorMessage = formatAndroidAttachmentError(locale, err),
                    )
                }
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

actual val platformInteractiveSwipeBackEnabled: Boolean = false

private object AndroidReduceMotionObserver {
    private val lock = Any()
    private val reducedMotionState = mutableStateOf(false)
    private var registeredAppContext: Context? = null

    private fun readReduced(context: Context): Boolean = runCatching {
        val scale = Settings.Global.getFloat(
            context.contentResolver,
            Settings.Global.ANIMATOR_DURATION_SCALE,
            1f,
        )
        scale <= 0f
    }.getOrDefault(false)

    fun observe(context: Context): Boolean {
        val appContext = context.applicationContext ?: context
        if (registeredAppContext !== appContext) {
            val shouldRegister = synchronized(lock) {
                if (registeredAppContext === appContext) {
                    false
                } else {
                    registeredAppContext = appContext
                    true
                }
            }
            if (shouldRegister) {
                reducedMotionState.value = readReduced(appContext)
                runCatching {
                    val resolver = appContext.contentResolver
                    val uri = Settings.Global.getUriFor(Settings.Global.ANIMATOR_DURATION_SCALE)
                    val observer = object : ContentObserver(Handler(Looper.getMainLooper())) {
                        override fun onChange(selfChange: Boolean) {
                            reducedMotionState.value = readReduced(appContext)
                        }
                    }
                    resolver.registerContentObserver(uri, false, observer)
                }
            }
        }
        return reducedMotionState.value
    }
}

@Composable
actual fun rememberPlatformReduceMotion(): Boolean =
    AndroidReduceMotionObserver.observe(LocalContext.current)

private const val PERMISSION_PREFS_NAME = "skein_permission_prefs"
private const val KEY_POST_NOTIFICATIONS_REQUESTED = "post_notifications_requested"

fun wasAndroidNotificationPermissionRequested(context: Context): Boolean =
    runCatching {
        context.applicationContext
            .getSharedPreferences(PERMISSION_PREFS_NAME, Context.MODE_PRIVATE)
            .getBoolean(KEY_POST_NOTIFICATIONS_REQUESTED, false)
    }.getOrDefault(false)

fun markAndroidNotificationPermissionRequested(context: Context) {
    runCatching {
        context.applicationContext
            .getSharedPreferences(PERMISSION_PREFS_NAME, Context.MODE_PRIVATE)
            .edit()
            .putBoolean(KEY_POST_NOTIFICATIONS_REQUESTED, true)
            .apply()
    }
}

private fun Context.findActivity(): Activity? {
    var current: Context? = this
    while (current is ContextWrapper) {
        if (current is Activity) return current
        current = current.baseContext
    }
    return current as? Activity
}

private fun readAndroidLiveUpdatesStatus(context: Context): PlatformLiveUpdatesStatus {
    val nm = context.getSystemService(NotificationManager::class.java)
    val postNotifGranted = Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU ||
        ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) ==
        PackageManager.PERMISSION_GRANTED
    val notificationsEnabled = postNotifGranted &&
        runCatching { NotificationManagerCompat.from(context).areNotificationsEnabled() }.getOrDefault(false)
    val promotedSupported = Build.VERSION.SDK_INT >= 36
    val promotedEnabled = if (promotedSupported && nm != null) {
        runCatching { nm.canPostPromotedNotifications() }.getOrDefault(false)
    } else {
        false
    }
    val powerManager = context.getSystemService(PowerManager::class.java)
    val ignoringBatteryOptimizations = if (powerManager != null) {
        runCatching { powerManager.isIgnoringBatteryOptimizations(context.packageName) }.getOrDefault(true)
    } else {
        true
    }
    return PlatformLiveUpdatesStatus(
        supported = true,
        notificationsEnabled = notificationsEnabled,
        promotedUpdatesSupported = promotedSupported,
        promotedUpdatesEnabled = promotedEnabled,
        batteryOptimizationSupported = true,
        ignoringBatteryOptimizations = ignoringBatteryOptimizations,
    )
}

private fun launchFirstSettingsIntent(context: Context, intents: List<Intent>) {
    for (intent in intents) {
        try {
            context.startActivity(intent)
            return
        } catch (_: ActivityNotFoundException) {
            // Try next fallback settings screen.
        } catch (_: SecurityException) {
            // Try next fallback settings screen.
        }
    }
}

private fun openAndroidNotificationSettings(context: Context) {
    launchFirstSettingsIntent(
        context = context,
        intents = listOf(
            Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                .putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
            Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS)
                .setData(Uri.fromParts("package", context.packageName, null))
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
        ),
    )
}

private fun openAndroidLiveUpdateSettings(context: Context) {
    val intents = buildList {
        if (Build.VERSION.SDK_INT >= 36) {
            add(
                Intent(Settings.ACTION_APP_NOTIFICATION_PROMOTION_SETTINGS)
                    .putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName)
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
            )
        }
        add(
            Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                .putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
        )
        add(
            Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS)
                .setData(Uri.fromParts("package", context.packageName, null))
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
        )
    }
    launchFirstSettingsIntent(context = context, intents = intents)
}

private fun openAndroidBatteryOptimizationSettings(context: Context) {
    val alreadyIgnoring = try {
        val powerMgr = context.applicationContext.getSystemService(PowerManager::class.java)
        powerMgr?.isIgnoringBatteryOptimizations(context.packageName) ?: false
    } catch (_: Throwable) {
        false
    }
    val intents = buildList {
        if (!alreadyIgnoring) {
            add(
                Intent(
                    Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS,
                    Uri.parse("package:${context.packageName}"),
                ).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
            )
        }
        add(
            Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS)
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
        )
        add(
            Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS)
                .setData(Uri.fromParts("package", context.packageName, null))
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
        )
    }
    launchFirstSettingsIntent(context = context, intents = intents)
}

@Composable
actual fun rememberPlatformLiveUpdatesController(
    onPermissionResult: (Boolean) -> Unit,
): PlatformLiveUpdatesController {
    val context = LocalContext.current
    val appContext = context.applicationContext
    val lifecycleOwner = LocalLifecycleOwner.current
    val currentOnPermissionResult by rememberUpdatedState(onPermissionResult)
    var statusState by remember(appContext) {
        mutableStateOf(readAndroidLiveUpdatesStatus(appContext))
    }

    val hasRegistry = LocalActivityResultRegistryOwner.current != null
    val permissionLauncher = if (hasRegistry) {
        rememberLauncherForActivityResult(
            contract = ActivityResultContracts.RequestPermission(),
        ) { granted ->
            statusState = readAndroidLiveUpdatesStatus(appContext)
            if (!granted && Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                val activity = context.findActivity()
                if (activity != null &&
                    !ActivityCompat.shouldShowRequestPermissionRationale(
                        activity,
                        Manifest.permission.POST_NOTIFICATIONS,
                    )
                ) {
                    openAndroidNotificationSettings(appContext)
                }
            }
            currentOnPermissionResult(granted)
        }
    } else {
        null
    }

    DisposableEffect(lifecycleOwner, appContext) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME) {
                statusState = readAndroidLiveUpdatesStatus(appContext)
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose {
            lifecycleOwner.lifecycle.removeObserver(observer)
        }
    }

    return remember(context, appContext, permissionLauncher) {
        object : PlatformLiveUpdatesController {
            override val status: PlatformLiveUpdatesStatus
                get() = statusState

            override fun requestNotificationPermission() {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                    val postNotifGranted = ContextCompat.checkSelfPermission(
                        appContext,
                        Manifest.permission.POST_NOTIFICATIONS,
                    ) == PackageManager.PERMISSION_GRANTED
                    if (!postNotifGranted) {
                        val activity = context.findActivity()
                        val alreadyRequested = wasAndroidNotificationPermissionRequested(appContext)
                        val permanentlyDenied = alreadyRequested &&
                            activity != null &&
                            !ActivityCompat.shouldShowRequestPermissionRationale(
                                activity,
                                Manifest.permission.POST_NOTIFICATIONS,
                            )
                        if (permanentlyDenied || permissionLauncher == null) {
                            openAndroidNotificationSettings(appContext)
                        } else {
                            markAndroidNotificationPermissionRequested(appContext)
                            runCatching {
                                permissionLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
                            }.onFailure {
                                openAndroidNotificationSettings(appContext)
                            }
                        }
                    } else {
                        openAndroidNotificationSettings(appContext)
                    }
                } else {
                    openAndroidNotificationSettings(appContext)
                }
            }

            override fun openLiveUpdateSettings() {
                openAndroidLiveUpdateSettings(appContext)
            }

            override fun openBatteryOptimizationSettings() {
                openAndroidBatteryOptimizationSettings(appContext)
            }

            override fun refreshStatus() {
                statusState = readAndroidLiveUpdatesStatus(appContext)
            }
        }
    }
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

@Composable
actual fun rememberPlatformFileSharer(): PlatformFileSharer {
    val context = LocalContext.current
    val appContext = context.applicationContext
    return remember(context, appContext) {
        object : PlatformFileSharer {
            override fun openOrShareFile(
                fileName: String,
                mimeType: String,
                bytes: ByteArray,
                shareOnly: Boolean,
            ): Result<Unit> = runCatching {
                val safeName = sanitizeArtifactFileName(fileName)
                val resolvedMime = mimeType.trim().substringBefore(';').trim().ifBlank { "application/octet-stream" }
                val cacheDir = File(appContext.cacheDir, "skein_artifacts").apply { mkdirs() }
                val targetFile = File(cacheDir, safeName)
                targetFile.writeBytes(bytes)
                val uri = FileProvider.getUriForFile(
                    appContext,
                    "${appContext.packageName}.fileprovider",
                    targetFile,
                )
                val launchContext = context
                val isActivityContext = launchContext is android.app.Activity

                fun launchShareChooser() {
                    val sendIntent = Intent(Intent.ACTION_SEND).apply {
                        type = resolvedMime
                        putExtra(Intent.EXTRA_STREAM, uri)
                        putExtra(Intent.EXTRA_SUBJECT, safeName)
                        clipData = ClipData.newRawUri(safeName, uri)
                        addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                    }
                    val chooser = Intent.createChooser(sendIntent, safeName).apply {
                        if (!isActivityContext) {
                            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                        }
                        addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                    }
                    launchContext.startActivity(chooser)
                }

                if (!shareOnly) {
                    val viewIntent = Intent(Intent.ACTION_VIEW).apply {
                        setDataAndType(uri, resolvedMime)
                        clipData = ClipData.newRawUri(safeName, uri)
                        addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                        if (!isActivityContext) {
                            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                        }
                    }
                    try {
                        launchContext.startActivity(viewIntent)
                    } catch (_: ActivityNotFoundException) {
                        launchShareChooser()
                    } catch (_: SecurityException) {
                        launchShareChooser()
                    }
                } else {
                    launchShareChooser()
                }
            }
        }
    }
}

private data class NormalizedImagePayload(
    val mimeType: String,
    val bytes: ByteArray,
)

private fun computeScaledDimensions(width: Int, height: Int, maxDim: Int): Pair<Int, Int> {
    if (width <= 0 || height <= 0) return width to height
    val longest = max(width, height)
    if (longest <= maxDim) return width to height
    val scale = maxDim.toDouble() / longest.toDouble()
    val targetW = (width * scale).toInt().coerceAtLeast(1)
    val targetH = (height * scale).toInt().coerceAtLeast(1)
    return targetW to targetH
}

private fun decodeScaledAndroidBitmap(context: Context, uri: Uri): Bitmap? {
    val resolver = context.contentResolver
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
        val source = ImageDecoder.createSource(resolver, uri)
        return ImageDecoder.decodeBitmap(source) { decoder, info, _ ->
            val size = info.size
            val (targetW, targetH) = computeScaledDimensions(
                width = size.width,
                height = size.height,
                maxDim = IMAGE_MAX_DIMENSION_PX,
            )
            if (targetW > 0 && targetH > 0 && (targetW != size.width || targetH != size.height)) {
                decoder.setTargetSize(targetW, targetH)
            }
            decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
        }
    }

    val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
    resolver.openInputStream(uri)?.use { stream ->
        BitmapFactory.decodeStream(stream, null, bounds)
    }
    if (bounds.outWidth <= 0 || bounds.outHeight <= 0) return null

    var sampleSize = 1
    var halfW = bounds.outWidth / 2
    var halfH = bounds.outHeight / 2
    while (halfW / sampleSize >= IMAGE_MAX_DIMENSION_PX || halfH / sampleSize >= IMAGE_MAX_DIMENSION_PX) {
        sampleSize *= 2
    }
    val decodeOpts = BitmapFactory.Options().apply { inSampleSize = sampleSize }
    val decoded = resolver.openInputStream(uri)?.use { stream ->
        BitmapFactory.decodeStream(stream, null, decodeOpts)
    } ?: return null

    val (targetW, targetH) = computeScaledDimensions(
        width = decoded.width,
        height = decoded.height,
        maxDim = IMAGE_MAX_DIMENSION_PX,
    )
    if (targetW == decoded.width && targetH == decoded.height) {
        return decoded
    }
    val scaled = Bitmap.createScaledBitmap(decoded, targetW, targetH, true)
    if (scaled !== decoded) {
        decoded.recycle()
    }
    return scaled
}

private fun encodeAndroidBitmap(bitmap: Bitmap): NormalizedImagePayload? {
    if (bitmap.hasAlpha()) {
        val pngOut = ByteArrayOutputStream()
        if (bitmap.compress(Bitmap.CompressFormat.PNG, 100, pngOut)) {
            val pngBytes = pngOut.toByteArray()
            if (pngBytes.isNotEmpty() && pngBytes.size <= IMAGE_REENCODE_THRESHOLD_BYTES) {
                return NormalizedImagePayload(mimeType = "image/png", bytes = pngBytes)
            }
        }
    }
    for (quality in intArrayOf(88, 75)) {
        val jpgOut = ByteArrayOutputStream()
        if (bitmap.compress(Bitmap.CompressFormat.JPEG, quality, jpgOut)) {
            val jpgBytes = jpgOut.toByteArray()
            if (jpgBytes.isNotEmpty() && (jpgBytes.size <= IMAGE_REENCODE_THRESHOLD_BYTES || quality == 75)) {
                return NormalizedImagePayload(mimeType = "image/jpeg", bytes = jpgBytes)
            }
        }
    }
    return null
}

private fun transcodeAndroidImageFromUri(context: Context, uri: Uri): NormalizedImagePayload? {
    val bitmap = runCatching { decodeScaledAndroidBitmap(context, uri) }.getOrNull() ?: return null
    return try {
        encodeAndroidBitmap(bitmap)
    } finally {
        bitmap.recycle()
    }
}

private fun readAndroidAttachmentFromUri(
    context: Context,
    uri: Uri,
    forceImage: Boolean = false,
): Result<ContextAttachment> {
    val resolver = context.contentResolver
    val displayName = runCatching {
        resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { cursor ->
            if (cursor.moveToFirst()) cursor.getString(0) else null
        }
    }.getOrNull()?.takeIf { it.isNotBlank() }
        ?: uri.lastPathSegment?.substringAfterLast('/')?.takeIf { it.isNotBlank() }
        ?: if (forceImage) "image" else "attachment"
    val mimeType = runCatching { resolver.getType(uri) }.getOrNull()
    val safeExt = displayName.trim().replace('\\', '/').substringAfterLast('/')
        .let { if (it.contains('.')) it.substringAfterLast('.', "").lowercase() else "" }
    val likelyImage = forceImage ||
        mimeType?.startsWith("image/", ignoreCase = true) == true ||
        safeExt in IMAGE_INPUT_EXTENSIONS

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

    if (bytes.isEmpty()) {
        return Result.failure(IllegalArgumentException("Attachment is empty"))
    }

    if (bytes.size > ATTACHMENT_MAX_BYTES) {
        if (likelyImage) {
            val transcoded = transcodeAndroidImageFromUri(context, uri)
            if (transcoded != null && transcoded.bytes.size <= ATTACHMENT_MAX_BYTES) {
                return buildUploadedContextAttachment(
                    fileName = displayName,
                    mimeType = transcoded.mimeType,
                    bytes = transcoded.bytes,
                    base64Encoder = { Base64.encodeToString(it, Base64.NO_WRAP) },
                    forceImage = true,
                )
            }
        }
        return Result.failure(AttachmentTooLargeException(ATTACHMENT_MAX_MB))
    }

    if (isImageAttachmentCandidate(displayName, mimeType, bytes, forceImage = forceImage)) {
        val detectedMime = detectSupportedImageMime(bytes)
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        runCatching { BitmapFactory.decodeByteArray(bytes, 0, bytes.size, bounds) }
        val maxDim = max(bounds.outWidth, bounds.outHeight)
        val needsTranscode = detectedMime == null ||
            bounds.outWidth <= 0 ||
            bounds.outHeight <= 0 ||
            maxDim > IMAGE_MAX_DIMENSION_PX ||
            bytes.size > IMAGE_REENCODE_THRESHOLD_BYTES

        val finalPayload = if (needsTranscode) {
            transcodeAndroidImageFromUri(context, uri)
                ?: return Result.failure(IllegalArgumentException("Unable to decode image attachment"))
        } else {
            NormalizedImagePayload(mimeType = detectedMime, bytes = bytes)
        }

        return buildUploadedContextAttachment(
            fileName = displayName,
            mimeType = finalPayload.mimeType,
            bytes = finalPayload.bytes,
            base64Encoder = { Base64.encodeToString(it, Base64.NO_WRAP) },
            forceImage = true,
        )
    }

    return buildUploadedContextAttachment(
        fileName = displayName,
        mimeType = mimeType,
        bytes = bytes,
        base64Encoder = { Base64.encodeToString(it, Base64.NO_WRAP) },
        forceImage = false,
    )
}

private fun formatAndroidAttachmentError(locale: String, err: Throwable): String =
    if (err is AttachmentTooLargeException) {
        skeinString(locale, SkeinStr.composer_attachment_too_large, err.maxMb)
    } else {
        skeinString(locale, SkeinStr.composer_attachment_read_failed)
    }

private fun extractClipUris(clip: ClipData): List<Uri> {
    val count = clip.itemCount
    if (count <= 0) return emptyList()
    val uris = ArrayList<Uri>(count)
    for (idx in 0 until count) {
        clip.getItemAt(idx)?.uri?.let { uris.add(it) }
    }
    return uris
}

private suspend fun readAndroidClipUris(
    context: Context,
    uris: List<Uri>,
    descHasImage: Boolean,
    locale: String,
): Pair<List<ContextAttachment>, String?> = withContext(Dispatchers.IO) {
    val picked = ArrayList<ContextAttachment>(uris.size)
    var firstError: String? = null
    for (uri in uris) {
        val resolvedType = runCatching { context.contentResolver.getType(uri) }.getOrNull()
        val isImage = descHasImage || resolvedType?.startsWith("image/", ignoreCase = true) == true
        readAndroidAttachmentFromUri(context, uri, forceImage = isImage)
            .onSuccess { picked.add(it) }
            .onFailure { err ->
                if (firstError == null) {
                    firstError = formatAndroidAttachmentError(locale, err)
                }
            }
    }
    picked to firstError
}

@Composable
actual fun rememberPlatformAttachmentPicker(
    onPicked: (List<ContextAttachment>) -> Unit,
    onError: (String) -> Unit,
): PlatformAttachmentPicker {
    val context = LocalContext.current.applicationContext
    val locale = LocalSkeinLocale.current
    val coroutineScope = rememberCoroutineScope()
    val currentOnPicked by rememberUpdatedState(onPicked)
    val currentOnError by rememberUpdatedState(onError)
    val currentLocale by rememberUpdatedState(locale)
    var pendingFilePickerForceImage by remember { mutableStateOf(false) }

    fun processPickedUris(uris: List<Uri>, forceImage: Boolean) {
        if (uris.isEmpty()) return
        coroutineScope.launch {
            val (picked, firstError) = withContext(Dispatchers.IO) {
                val collected = ArrayList<ContextAttachment>(uris.size)
                var errMsg: String? = null
                for (uri in uris) {
                    readAndroidAttachmentFromUri(context, uri, forceImage = forceImage)
                        .onSuccess { collected.add(it) }
                        .onFailure { err ->
                            if (errMsg == null) {
                                errMsg = formatAndroidAttachmentError(currentLocale, err)
                            }
                        }
                }
                collected to errMsg
            }
            if (picked.isNotEmpty()) {
                currentOnPicked(picked)
            }
            if (firstError != null) {
                currentOnError(firstError)
            }
        }
    }

    val hasRegistry = LocalActivityResultRegistryOwner.current != null
    val imageLauncher = if (hasRegistry) {
        rememberLauncherForActivityResult(
            contract = ActivityResultContracts.PickMultipleVisualMedia(),
        ) { uris: List<Uri> ->
            processPickedUris(uris, forceImage = true)
        }
    } else {
        null
    }

    val fileLauncher = if (hasRegistry) {
        rememberLauncherForActivityResult(
            contract = ActivityResultContracts.GetMultipleContents(),
        ) { uris: List<Uri> ->
            val forceImage = pendingFilePickerForceImage
            pendingFilePickerForceImage = false
            processPickedUris(uris, forceImage = forceImage)
        }
    } else {
        null
    }

    return remember(imageLauncher, fileLauncher) {
        object : PlatformAttachmentPicker {
            override fun launchImagePicker() {
                val launchedVisual = imageLauncher != null && runCatching {
                    imageLauncher.launch(
                        PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly),
                    )
                }.isSuccess
                if (launchedVisual) return

                val launchedFallback = fileLauncher != null && runCatching {
                    pendingFilePickerForceImage = true
                    fileLauncher.launch("image/*")
                }.isSuccess
                if (!launchedFallback) {
                    pendingFilePickerForceImage = false
                    currentOnError(skeinString(currentLocale, SkeinStr.composer_attachment_read_failed))
                }
            }

            override fun launchFilePicker() {
                pendingFilePickerForceImage = false
                val launched = fileLauncher != null && runCatching {
                    fileLauncher.launch("*/*")
                }.isSuccess
                if (!launched) {
                    currentOnError(skeinString(currentLocale, SkeinStr.composer_attachment_read_failed))
                }
            }
        }
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
actual fun Modifier.platformImagePasteReceiver(
    onPasteAttachments: (List<ContextAttachment>) -> Unit,
    onError: (String) -> Unit,
): Modifier {
    val appContext = LocalContext.current.applicationContext
    val locale = LocalSkeinLocale.current
    val coroutineScope = rememberCoroutineScope()
    val currentOnPasteAttachments by rememberUpdatedState(onPasteAttachments)
    val currentOnError by rememberUpdatedState(onError)
    val currentLocale by rememberUpdatedState(locale)

    val clipboardManager = remember(appContext) {
        runCatching {
            appContext.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager
        }.getOrNull()
    }

    val receiveContentListener = remember(appContext, coroutineScope) {
        ReceiveContentListener { transferableContent ->
            val clipData = transferableContent.clipEntry.clipData
            val uris = extractClipUris(clipData)
            if (uris.isEmpty()) {
                return@ReceiveContentListener transferableContent
            }
            val descHasImage = transferableContent.hasMediaType(MediaType.Image) ||
                clipData.description?.hasMimeType("image/*") == true
            coroutineScope.launch {
                val (picked, firstError) = readAndroidClipUris(
                    context = appContext,
                    uris = uris,
                    descHasImage = descHasImage,
                    locale = currentLocale,
                )
                if (picked.isNotEmpty()) {
                    currentOnPasteAttachments(picked)
                }
                if (firstError != null) {
                    currentOnError(firstError)
                }
            }
            transferableContent.consume { item -> item.uri != null }
        }
    }

    return this
        .contentReceiver(receiveContentListener)
        .onPreviewKeyEvent { keyEvent ->
            val isPasteShortcut = keyEvent.type == KeyEventType.KeyDown &&
                keyEvent.key == Key.V &&
                (keyEvent.isCtrlPressed || keyEvent.isMetaPressed) &&
                !keyEvent.isAltPressed &&
                !keyEvent.isShiftPressed
            if (!isPasteShortcut) return@onPreviewKeyEvent false

            val clip = runCatching { clipboardManager?.primaryClip }.getOrNull()
                ?: return@onPreviewKeyEvent false
            val uris = extractClipUris(clip)
            if (uris.isEmpty()) return@onPreviewKeyEvent false

            val descHasImage = clip.description?.hasMimeType("image/*") == true
            coroutineScope.launch {
                val (picked, firstError) = readAndroidClipUris(
                    context = appContext,
                    uris = uris,
                    descHasImage = descHasImage,
                    locale = currentLocale,
                )
                if (picked.isNotEmpty()) {
                    currentOnPasteAttachments(picked)
                }
                if (firstError != null) {
                    currentOnError(firstError)
                }
            }
            true
        }
}
