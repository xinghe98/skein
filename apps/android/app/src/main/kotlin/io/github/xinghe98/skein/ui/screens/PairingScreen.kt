package io.github.xinghe98.skein.ui.screens

import android.Manifest
import android.content.pm.PackageManager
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
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.outlined.CameraAlt
import androidx.compose.material.icons.outlined.FlashlightOff
import androidx.compose.material.icons.outlined.FlashlightOn
import androidx.compose.material.icons.outlined.QrCodeScanner
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.ContextCompat
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.google.zxing.BarcodeFormat
import com.google.zxing.BinaryBitmap
import com.google.zxing.DecodeHintType
import com.google.zxing.MultiFormatReader
import com.google.zxing.PlanarYUVLuminanceSource
import com.google.zxing.common.HybridBinarizer
import io.github.xinghe98.skein.R
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.RelayEndpoint
import io.github.xinghe98.skein.state.PairingDraftState
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import java.util.concurrent.Executors

@Composable
fun PairingScreen(
    draft: PairingDraftState,
    onBack: () -> Unit,
    onInputChanged: (String) -> Unit,
    onQrScanned: (String) -> Unit,
    onClear: () -> Unit,
    onSubmitPair: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val context = LocalContext.current
    var selectedTab by remember { mutableIntStateOf(0) } // 0 = Scan QR, 1 = Paste JSON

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

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(colors.background),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(colors.headerBg)
                .padding(horizontal = 8.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            IconButton(onClick = onBack) {
                Icon(
                    imageVector = Icons.AutoMirrored.Outlined.ArrowBack,
                    contentDescription = stringResource(R.string.nav_back),
                    tint = colors.text,
                )
            }
            Text(
                text = stringResource(R.string.pairing_title),
                color = colors.text,
                fontSize = 18.sp,
                fontWeight = FontWeight.SemiBold,
            )
        }

        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(1.dp)
                .background(colors.border),
        )

        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 12.dp),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            PairingModeChip(
                label = stringResource(R.string.pairing_tab_scan),
                selected = selectedTab == 0,
                onClick = { selectedTab = 0 },
                modifier = Modifier.weight(1f),
            )
            PairingModeChip(
                label = stringResource(R.string.pairing_tab_paste),
                selected = selectedTab == 1,
                onClick = { selectedTab = 1 },
                modifier = Modifier.weight(1f),
            )
        }

        Column(
            modifier = Modifier
                .fillMaxSize()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 16.dp, vertical = 4.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            if (selectedTab == 0) {
                if (!hasCameraPermission) {
                    SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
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
                                text = stringResource(R.string.pairing_camera_title),
                                color = colors.text,
                                fontSize = 15.sp,
                                fontWeight = FontWeight.SemiBold,
                            )
                        }
                        Text(
                            text = stringResource(R.string.pairing_camera_body),
                            color = colors.textMuted,
                            fontSize = 13.sp,
                            lineHeight = 19.sp,
                        )
                        Button(
                            onClick = { permissionLauncher.launch(Manifest.permission.CAMERA) },
                            shape = RoundedCornerShape(8.dp),
                            colors = ButtonDefaults.buttonColors(
                                containerColor = colors.accent,
                                contentColor = colors.accentText,
                            ),
                        ) {
                            Text(text = stringResource(R.string.pairing_camera_grant))
                        }
                    }
                } else {
                    QrScannerViewport(
                        onQrDecoded = onQrScanned,
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(304.dp),
                    )
                }
            } else {
                SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                    Text(
                        text = stringResource(R.string.pairing_paste_label),
                        color = colors.text,
                        fontSize = 13.sp,
                        fontWeight = FontWeight.Medium,
                    )
                    OutlinedTextField(
                        value = draft.rawInput,
                        onValueChange = onInputChanged,
                        modifier = Modifier.fillMaxWidth(),
                        minLines = 5,
                        maxLines = 8,
                        placeholder = {
                            Text(
                                text = stringResource(R.string.pairing_paste_placeholder),
                                color = colors.textMuted,
                                fontSize = 12.sp,
                            )
                        },
                        textStyle = TextStyle(
                            fontFamily = FontFamily.Monospace,
                            fontSize = 12.sp,
                            color = colors.text,
                        ),
                        shape = RoundedCornerShape(8.dp),
                        colors = OutlinedTextFieldDefaults.colors(
                            focusedBorderColor = colors.accent,
                            unfocusedBorderColor = colors.border,
                            focusedContainerColor = colors.headerBg,
                            unfocusedContainerColor = colors.headerBg,
                        ),
                    )
                    if (draft.rawInput.isNotBlank()) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.End,
                        ) {
                            OutlinedButton(
                                onClick = onClear,
                                shape = RoundedCornerShape(8.dp),
                                border = BorderStroke(1.dp, colors.border),
                                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                            ) {
                                Text(
                                    text = stringResource(R.string.pairing_clear_button),
                                    color = colors.text,
                                    fontSize = 12.sp,
                                )
                            }
                        }
                    }
                }
            }

            draft.parseError?.let { errorSpec ->
                val accent = if (draft.isShortCodeHint) colors.badgeWarning else colors.badgeDeletion
                SkeinOutlinedCard(
                    modifier = Modifier.fillMaxWidth(),
                    borderColor = accent,
                ) {
                    Text(
                        text = errorSpec.resolve(context),
                        color = accent,
                        fontSize = 13.sp,
                    )
                }
            }

            draft.previewBundle?.let { bundle ->
                PairingBundlePreviewCard(
                    bundle = bundle,
                    remainingSeconds = draft.remainingSeconds,
                    isExpired = draft.isExpired,
                    isPairingInFlight = draft.isPairingInFlight,
                    onSubmitPair = onSubmitPair,
                )
            }

            Spacer(modifier = Modifier.height(16.dp))
        }
    }
}

@Composable
private fun PairingModeChip(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    Surface(
        onClick = onClick,
        modifier = modifier,
        shape = RoundedCornerShape(8.dp),
        color = if (selected) colors.accent.copy(alpha = 0.16f) else colors.surface,
        border = BorderStroke(1.dp, if (selected) colors.accent else colors.border),
    ) {
        Box(
            modifier = Modifier.padding(vertical = 10.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = label,
                color = if (selected) colors.accent else colors.textMuted,
                fontSize = 13.sp,
                fontWeight = FontWeight.Medium,
            )
        }
    }
}

@Composable
private fun QrScannerViewport(
    onQrDecoded: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    var torchEnabled by remember { mutableStateOf(false) }
    var boundCamera by remember { mutableStateOf<Camera?>(null) }
    val previewView = remember {
        PreviewView(context).apply {
            scaleType = PreviewView.ScaleType.FILL_CENTER
        }
    }
    val analysisExecutor = remember { Executors.newSingleThreadExecutor() }

    DisposableEffect(lifecycleOwner) {
        val providerFuture = ProcessCameraProvider.getInstance(context)
        val mainExecutor = ContextCompat.getMainExecutor(context)
        val analyzer = OfflineZxingQrAnalyzer(onDecoded = onQrDecoded)

        providerFuture.addListener(
            {
                runCatching {
                    val cameraProvider = providerFuture.get()
                    val preview = CameraXPreview.Builder().build().also {
                        it.surfaceProvider = previewView.surfaceProvider
                    }
                    val imageAnalysis = ImageAnalysis.Builder()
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
            },
            mainExecutor,
        )

        onDispose {
            runCatching { providerFuture.get().unbindAll() }
            analysisExecutor.shutdown()
        }
    }

    Surface(
        modifier = modifier.clip(RoundedCornerShape(8.dp)),
        shape = RoundedCornerShape(8.dp),
        border = BorderStroke(1.dp, colors.border),
        color = colors.headerBg,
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

                // Reticle overlay centered strictly inside camera viewport above footer bar
                val reticleColor = colors.accent
                Canvas(modifier = Modifier.fillMaxSize()) {
                    val boxSize = size.minDimension * 0.64f
                    val left = (size.width - boxSize) / 2f
                    val top = (size.height - boxSize) / 2f
                    val right = left + boxSize
                    val bottom = top + boxSize
                    val corner = 24.dp.toPx()
                    val stroke = 2.dp.toPx()

                    // Top-left
                    drawLine(reticleColor, Offset(left, top), Offset(left + corner, top), stroke, StrokeCap.Round)
                    drawLine(reticleColor, Offset(left, top), Offset(left, top + corner), stroke, StrokeCap.Round)
                    // Top-right
                    drawLine(reticleColor, Offset(right - corner, top), Offset(right, top), stroke, StrokeCap.Round)
                    drawLine(reticleColor, Offset(right, top), Offset(right, top + corner), stroke, StrokeCap.Round)
                    // Bottom-left
                    drawLine(reticleColor, Offset(left, bottom - corner), Offset(left, bottom), stroke, StrokeCap.Round)
                    drawLine(reticleColor, Offset(left, bottom), Offset(left + corner, bottom), stroke, StrokeCap.Round)
                    // Bottom-right
                    drawLine(reticleColor, Offset(right - corner, bottom), Offset(right, bottom), stroke, StrokeCap.Round)
                    drawLine(reticleColor, Offset(right, bottom - corner), Offset(right, bottom), stroke, StrokeCap.Round)
                }
            }

            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(1.dp)
                    .background(colors.border),
            )

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(colors.headerBg)
                    .padding(horizontal = 12.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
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
                        text = stringResource(R.string.pairing_scan_hint),
                        color = colors.text,
                        fontSize = 12.sp,
                    )
                }

                OutlinedButton(
                    onClick = {
                        val next = !torchEnabled
                        torchEnabled = next
                        boundCamera?.cameraControl?.enableTorch(next)
                    },
                    shape = RoundedCornerShape(6.dp),
                    border = BorderStroke(1.dp, colors.border),
                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                ) {
                    Icon(
                        imageVector = if (torchEnabled) Icons.Outlined.FlashlightOn else Icons.Outlined.FlashlightOff,
                        contentDescription = null,
                        tint = if (torchEnabled) colors.badgeWarning else colors.textMuted,
                        modifier = Modifier.size(15.dp),
                    )
                    Spacer(modifier = Modifier.size(4.dp))
                    Text(
                        text = stringResource(if (torchEnabled) R.string.pairing_torch_on else R.string.pairing_torch_off),
                        color = colors.text,
                        fontSize = 11.sp,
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
                DecodeHintType.TRY_HARDER to true,
            ),
        )
    }

    override fun analyze(image: ImageProxy) {
        try {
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
            if (result != null && !result.text.isNullOrBlank()) {
                onDecoded(result.text)
            }
        } finally {
            reader.reset()
            image.close()
        }
    }
}

@Composable
fun PairingBundlePreviewCard(
    bundle: PairingBundle,
    remainingSeconds: Long,
    isExpired: Boolean,
    isPairingInFlight: Boolean,
    onSubmitPair: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors

    SkeinOutlinedCard(
        modifier = modifier.fillMaxWidth(),
        borderColor = if (isExpired) colors.badgeDeletion else colors.accent,
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Text(
                text = bundle.hostName,
                color = colors.text,
                fontSize = 16.sp,
                fontWeight = FontWeight.SemiBold,
            )
            if (isExpired) {
                SkeinPill(
                    label = stringResource(R.string.pairing_expired_badge),
                    accentColor = colors.badgeDeletion,
                    monospace = true,
                )
            }
        }

        Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            if (bundle.hasDirectWss) {
                SkeinPill(
                    label = stringResource(R.string.pairing_channel_wss),
                    accentColor = colors.statusInfo,
                )
            }
            if (bundle.hasRelayFallback) {
                SkeinPill(
                    label = stringResource(R.string.pairing_channel_relay),
                    accentColor = colors.statusRelay,
                )
            }
        }

        if (bundle.wssUrl.isNotBlank()) {
            Text(
                text = bundle.wssUrl,
                color = colors.textMuted,
                fontFamily = FontFamily.Monospace,
                fontSize = 12.sp,
            )
        }
        if (bundle.certFingerprintSha256.isNotBlank()) {
            Text(
                text = bundle.certFingerprintSha256,
                color = colors.textMuted,
                fontFamily = FontFamily.Monospace,
                fontSize = 11.sp,
            )
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Column {
                Text(
                    text = stringResource(R.string.pairing_code_label),
                    color = colors.textMuted,
                    fontSize = 11.sp,
                )
                Text(
                    text = bundle.oneTimeCode,
                    color = colors.accent,
                    fontFamily = FontFamily.Monospace,
                    fontWeight = FontWeight.SemiBold,
                    fontSize = 15.sp,
                )
            }

            if (bundle.expiresAt.isNotBlank()) {
                val countdownText = if (isExpired) {
                    stringResource(R.string.pairing_countdown_expired)
                } else {
                    val mins = remainingSeconds / 60L
                    val secs = remainingSeconds % 60L
                    val formatted = if (mins > 0) "${mins}m ${secs}s" else "${secs}s"
                    stringResource(R.string.pairing_countdown_remaining, formatted)
                }
                Text(
                    text = countdownText,
                    color = if (isExpired) colors.badgeDeletion else colors.badgeWarning,
                    fontFamily = FontFamily.Monospace,
                    fontSize = 12.sp,
                )
            }
        }

        Button(
            onClick = onSubmitPair,
            enabled = !isExpired && !isPairingInFlight,
            modifier = Modifier.fillMaxWidth(),
            shape = RoundedCornerShape(8.dp),
            colors = ButtonDefaults.buttonColors(
                containerColor = colors.accent,
                contentColor = colors.accentText,
            ),
        ) {
            Text(
                text = stringResource(
                    if (isPairingInFlight) R.string.pairing_connecting_button else R.string.pairing_connect_button,
                ),
                fontWeight = FontWeight.SemiBold,
            )
        }
    }
}

@Preview(showBackground = true)
@Composable
private fun PairingBundlePreviewCardPreview() {
    SkeinThemeProvider(themeId = SkeinThemeId.T3_DARK) {
        Box(
            modifier = Modifier
                .background(SkeinTheme.colors.background)
                .padding(16.dp),
        ) {
            PairingBundlePreviewCard(
                bundle = PairingBundle(
                    hostName = "lab-gpu-01",
                    wssUrl = "wss://100.84.12.9:49280/ws",
                    certFingerprintSha256 = "sha256:8f434346648f6b96df89dda901c5176b10a6d83961dd3c1ac88b59b2dc327aa4",
                    relay = RelayEndpoint(
                        relayUrl = "wss://relay.skein.example.net/v1/route",
                        routeId = "rt_9f82b1c4d5e6a708192a3b4c",
                        hostPublicKeyX25519 = "MC4CAQAwBQYDK2VuBCIEIJ8v4s1n7qZ0",
                    ),
                    oneTimeCode = "SKN-9482-7310",
                    expiresAt = "2026-12-03T04:00:00Z",
                ),
                remainingSeconds = 252L,
                isExpired = false,
                isPairingInFlight = false,
                onSubmitPair = {},
            )
        }
    }
}
