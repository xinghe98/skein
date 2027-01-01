package io.github.xinghe98.skein.platform

import android.Manifest
import android.content.pm.PackageManager
import android.os.SystemClock
import android.util.Size
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.camera.core.Camera
import androidx.camera.core.CameraSelector
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.ImageProxy
import androidx.camera.core.Preview as CameraXPreview
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.view.PreviewView
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.CameraAlt
import androidx.compose.material.icons.outlined.FlashlightOff
import androidx.compose.material.icons.outlined.FlashlightOn
import androidx.compose.material.icons.outlined.QrCodeScanner
import androidx.compose.material.icons.outlined.VideocamOff
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.RoundRect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathFillType
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.ContextCompat
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.google.zxing.BarcodeFormat
import com.google.zxing.BinaryBitmap
import com.google.zxing.DecodeHintType
import com.google.zxing.MultiFormatReader
import com.google.zxing.PlanarYUVLuminanceSource
import com.google.zxing.common.HybridBinarizer
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.skeinOutlinedButtonColors
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import java.util.concurrent.Executors

@Composable
actual fun PlatformQrScannerView(
    onDetected: (String) -> Unit,
    onSwitchToPaste: () -> Unit,
    modifier: Modifier,
) {
    val colors = SkeinTheme.colors
    val context = LocalContext.current
    var hasCameraPermission by remember {
        mutableStateOf(
            ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) ==
                PackageManager.PERMISSION_GRANTED,
        )
    }
    val permissionLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestPermission(),
    ) { granted ->
        hasCameraPermission = granted
    }

    if (!hasCameraPermission) {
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
                text = skeinString(SkeinStr.pairing_camera_body),
                color = colors.textMuted,
                style = MaterialTheme.typography.bodySmall,
            )
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Button(
                    onClick = { runCatching { permissionLauncher.launch(Manifest.permission.CAMERA) } },
                    modifier = Modifier
                        .weight(1f)
                        .defaultMinSize(minHeight = 48.dp),
                    shape = RoundedCornerShape(8.dp),
                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 10.dp),
                    colors = skeinPrimaryButtonColors(),
                ) {
                    Text(
                        text = skeinString(SkeinStr.pairing_camera_grant),
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        softWrap = false,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                OutlinedButton(
                    onClick = onSwitchToPaste,
                    modifier = Modifier
                        .weight(1f)
                        .defaultMinSize(minHeight = 48.dp),
                    shape = RoundedCornerShape(8.dp),
                    border = BorderStroke(1.dp, colors.borderControl),
                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 10.dp),
                    colors = skeinOutlinedButtonColors(contentColor = colors.text),
                ) {
                    Text(
                        text = skeinString(SkeinStr.pairing_tab_paste),
                        style = MaterialTheme.typography.labelMedium,
                        maxLines = 1,
                        softWrap = false,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }
        return
    }

    AndroidCameraXQrViewport(
        onQrDecoded = onDetected,
        onSwitchToPaste = onSwitchToPaste,
        modifier = modifier.fillMaxWidth(),
    )
}

@Composable
private fun AndroidCameraXQrViewport(
    onQrDecoded: (String) -> Unit,
    onSwitchToPaste: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    var torchEnabled by remember { mutableStateOf(false) }
    var boundCamera by remember { mutableStateOf<Camera?>(null) }
    var cameraBindFailed by remember { mutableStateOf(false) }
    val currentOnQrDecoded by rememberUpdatedState(onQrDecoded)
    val previewView = remember {
        PreviewView(context).apply {
            scaleType = PreviewView.ScaleType.FILL_CENTER
        }
    }
    val analysisExecutor = remember(lifecycleOwner) { Executors.newSingleThreadExecutor() }

    DisposableEffect(lifecycleOwner) {
        var disposed = false
        val providerFuture = ProcessCameraProvider.getInstance(context)
        val mainExecutor = ContextCompat.getMainExecutor(context)
        val analyzer = OfflineZxingQrAnalyzer(
            onDecoded = { text ->
                mainExecutor.execute {
                    if (!disposed) {
                        currentOnQrDecoded(text)
                    }
                }
            },
        )

        providerFuture.addListener(
            {
                if (disposed || analysisExecutor.isShutdown) {
                    return@addListener
                }
                val bindResult = runCatching {
                    val cameraProvider = providerFuture.get()
                    if (!cameraProvider.hasCamera(CameraSelector.DEFAULT_BACK_CAMERA)) {
                        error("No rear camera available")
                    }
                    val preview = CameraXPreview.Builder().build().also {
                        it.surfaceProvider = previewView.surfaceProvider
                    }
                    @Suppress("DEPRECATION")
                    val imageAnalysis = ImageAnalysis.Builder()
                        .setTargetResolution(Size(640, 480))
                        .setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST)
                        .build()
                        .also { it.setAnalyzer(analysisExecutor, analyzer) }

                    cameraProvider.unbindAll()
                    val cam = cameraProvider.bindToLifecycle(
                        lifecycleOwner,
                        CameraSelector.DEFAULT_BACK_CAMERA,
                        preview,
                        imageAnalysis,
                    )
                    boundCamera = cam
                }
                if (bindResult.isFailure && !disposed) {
                    cameraBindFailed = true
                }
            },
            mainExecutor,
        )

        onDispose {
            disposed = true
            boundCamera = null
            if (providerFuture.isDone) {
                runCatching { providerFuture.get().unbindAll() }
            } else {
                providerFuture.addListener(
                    { runCatching { providerFuture.get().unbindAll() } },
                    mainExecutor,
                )
            }
            runCatching { analysisExecutor.shutdown() }
        }
    }

    if (cameraBindFailed) {
        SkeinOutlinedCard(modifier = modifier) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Icon(
                    imageVector = Icons.Outlined.VideocamOff,
                    contentDescription = null,
                    tint = colors.badgeWarning,
                    modifier = Modifier.size(20.dp),
                )
                Text(
                    text = skeinString(SkeinStr.pairing_camera_unavailable_title),
                    color = colors.text,
                    style = MaterialTheme.typography.titleMedium,
                )
            }
            Text(
                text = skeinString(SkeinStr.pairing_camera_unavailable_body),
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
        return
    }

    Surface(
        modifier = modifier
            .height(312.dp)
            .clip(RoundedCornerShape(12.dp)),
        shape = RoundedCornerShape(12.dp),
        border = BorderStroke(1.dp, colors.borderSubtle),
        color = colors.surfaceInset,
    ) {
        Column(modifier = Modifier.fillMaxSize()) {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .weight(1f),
            ) {
                AndroidView(
                    factory = { previewView },
                    modifier = Modifier.fillMaxSize(),
                )

                // Dark vignette scrim with EvenOdd cutout + high-contrast protected corner reticle
                Canvas(modifier = Modifier.fillMaxSize()) {
                    val boxSize = size.minDimension * 0.64f
                    val left = (size.width - boxSize) / 2f
                    val top = (size.height - boxSize) / 2f
                    val right = left + boxSize
                    val bottom = top + boxSize
                    val corner = 24.dp.toPx()
                    val cutoutRadius = 12.dp.toPx()

                    val scrimPath = Path().apply {
                        fillType = PathFillType.EvenOdd
                        addRect(Rect(0f, 0f, size.width, size.height))
                        addRoundRect(
                            RoundRect(
                                rect = Rect(left, top, right, bottom),
                                cornerRadius = CornerRadius(cutoutRadius, cutoutRadius),
                            ),
                        )
                    }
                    drawPath(scrimPath, color = Color.Black.copy(alpha = 0.55f)) // design-lint:allow

                    val haloStroke = 5.dp.toPx()
                    val reticleStroke = 3.dp.toPx()
                    val haloColor = Color.Black.copy(alpha = 0.65f) // design-lint:allow
                    val reticleColor = Color.White // design-lint:allow

                    fun drawCorners(color: Color, strokeWidth: Float) {
                        drawLine(color, Offset(left, top), Offset(left + corner, top), strokeWidth, StrokeCap.Round)
                        drawLine(color, Offset(left, top), Offset(left, top + corner), strokeWidth, StrokeCap.Round)
                        drawLine(color, Offset(right - corner, top), Offset(right, top), strokeWidth, StrokeCap.Round)
                        drawLine(color, Offset(right, top), Offset(right, top + corner), strokeWidth, StrokeCap.Round)
                        drawLine(color, Offset(left, bottom - corner), Offset(left, bottom), strokeWidth, StrokeCap.Round)
                        drawLine(color, Offset(left, bottom), Offset(left + corner, bottom), strokeWidth, StrokeCap.Round)
                        drawLine(color, Offset(right - corner, bottom), Offset(right, bottom), strokeWidth, StrokeCap.Round)
                        drawLine(color, Offset(right, bottom - corner), Offset(right, bottom), strokeWidth, StrokeCap.Round)
                    }

                    drawCorners(haloColor, haloStroke)
                    drawCorners(reticleColor, reticleStroke)
                }
            }

            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(1.dp)
                    .background(colors.borderSubtle),
            )

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(colors.headerBg)
                    .padding(horizontal = 12.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    modifier = Modifier.weight(1f),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.QrCodeScanner,
                        contentDescription = null,
                        tint = colors.accent,
                        modifier = Modifier.size(16.dp),
                    )
                    Text(
                        text = skeinString(SkeinStr.pairing_scan_hint),
                        color = colors.text,
                        style = MaterialTheme.typography.bodySmall,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }

                OutlinedButton(
                    onClick = {
                        val next = !torchEnabled
                        torchEnabled = next
                        runCatching { boundCamera?.cameraControl?.enableTorch(next) }
                    },
                    modifier = Modifier.defaultMinSize(minWidth = 48.dp, minHeight = 44.dp),
                    shape = RoundedCornerShape(8.dp),
                    border = BorderStroke(1.dp, colors.borderControl),
                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                    colors = skeinOutlinedButtonColors(contentColor = colors.text),
                ) {
                    Icon(
                        imageVector = if (torchEnabled) Icons.Outlined.FlashlightOn else Icons.Outlined.FlashlightOff,
                        contentDescription = null,
                        tint = if (torchEnabled) colors.badgeWarning else colors.textMuted,
                        modifier = Modifier.size(15.dp),
                    )
                    Spacer(modifier = Modifier.size(4.dp))
                    Text(
                        text = skeinString(if (torchEnabled) SkeinStr.pairing_torch_on else SkeinStr.pairing_torch_off),
                        style = MaterialTheme.typography.labelMedium,
                        maxLines = 1,
                        softWrap = false,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }
    }
}

private class OfflineZxingQrAnalyzer(
    private val onDecoded: (String) -> Unit,
) : ImageAnalysis.Analyzer {
    private val reader = MultiFormatReader().apply {
        setHints(
            mapOf(
                DecodeHintType.POSSIBLE_FORMATS to listOf(BarcodeFormat.QR_CODE),
            ),
        )
    }
    private var lastReportedText: String? = null
    private var lastAnalyzeAtMs: Long = 0L

    override fun analyze(image: ImageProxy) {
        try {
            val now = SystemClock.elapsedRealtime()
            if (lastAnalyzeAtMs != 0L && now - lastAnalyzeAtMs < MIN_ANALYZE_INTERVAL_MS) {
                return
            }
            lastAnalyzeAtMs = now
            val plane = image.planes.firstOrNull() ?: return
            val buffer = plane.buffer
            val bytes = ByteArray(buffer.remaining())
            buffer.get(bytes)

            val source = PlanarYUVLuminanceSource(
                bytes,
                plane.rowStride,
                image.height,
                0,
                0,
                image.width.coerceAtMost(plane.rowStride),
                image.height,
                false,
            )
            val bitmap = BinaryBitmap(HybridBinarizer(source))
            val result = runCatching { reader.decodeWithState(bitmap) }.getOrNull()
            val text = result?.text
            if (!text.isNullOrBlank() && text != lastReportedText) {
                lastReportedText = text
                onDecoded(text)
            }
        } catch (_: Throwable) {
            // Swallow closed-image or OEM YUV stride exceptions so the analyzer thread survives.
        } finally {
            runCatching { reader.reset() }
            runCatching { image.close() }
        }
    }

    private companion object {
        const val MIN_ANALYZE_INTERVAL_MS = 200L
    }
}
