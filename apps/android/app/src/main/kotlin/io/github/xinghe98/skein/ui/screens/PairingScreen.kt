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
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.outlined.CameraAlt
import androidx.compose.material.icons.outlined.ContentPaste
import androidx.compose.material.icons.outlined.FlashlightOff
import androidx.compose.material.icons.outlined.FlashlightOn
import androidx.compose.material.icons.outlined.QrCodeScanner
import androidx.compose.material.icons.outlined.VideocamOff
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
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
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.RoundRect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathFillType
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.tooling.preview.Preview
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
import io.github.xinghe98.skein.R
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.RelayEndpoint
import io.github.xinghe98.skein.state.PairingDraftState
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinTopBar
import io.github.xinghe98.skein.ui.components.formatFingerprintGrouped
import io.github.xinghe98.skein.ui.components.skeinOutlinedButtonColors
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import java.util.Locale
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
    val clipboardManager = LocalClipboardManager.current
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
        SkeinTopBar(
            title = stringResource(R.string.pairing_title),
            navigationIcon = {
                IconButton(onClick = onBack) {
                    Icon(
                        imageVector = Icons.AutoMirrored.Outlined.ArrowBack,
                        contentDescription = stringResource(R.string.nav_back),
                        tint = colors.text,
                    )
                }
            },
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
                .navigationBarsPadding()
                .imePadding()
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
                                style = MaterialTheme.typography.titleMedium,
                            )
                        }
                        Text(
                            text = stringResource(R.string.pairing_camera_body),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodySmall,
                        )
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Button(
                                onClick = { permissionLauncher.launch(Manifest.permission.CAMERA) },
                                modifier = Modifier
                                    .weight(1f)
                                    .defaultMinSize(minHeight = 48.dp),
                                shape = RoundedCornerShape(8.dp),
                                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 10.dp),
                                colors = skeinPrimaryButtonColors(),
                            ) {
                                Text(
                                    text = stringResource(R.string.pairing_camera_grant),
                                    style = MaterialTheme.typography.labelMedium,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    softWrap = false,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                            OutlinedButton(
                                onClick = { selectedTab = 1 },
                                modifier = Modifier
                                    .weight(1f)
                                    .defaultMinSize(minHeight = 48.dp),
                                shape = RoundedCornerShape(8.dp),
                                border = BorderStroke(1.dp, colors.borderControl),
                                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 10.dp),
                                colors = skeinOutlinedButtonColors(contentColor = colors.text),
                            ) {
                                Text(
                                    text = stringResource(R.string.pairing_tab_paste),
                                    style = MaterialTheme.typography.labelMedium,
                                    maxLines = 1,
                                    softWrap = false,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }
                    }
                } else {
                    QrScannerViewport(
                        onQrDecoded = onQrScanned,
                        onSwitchToPaste = { selectedTab = 1 },
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            } else {
                SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            text = stringResource(R.string.pairing_paste_label),
                            color = colors.text,
                            style = MaterialTheme.typography.titleSmall,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f),
                        )
                        OutlinedButton(
                            onClick = {
                                val pasted = clipboardManager.getText()?.text.orEmpty()
                                if (pasted.isNotBlank()) {
                                    onInputChanged(pasted)
                                }
                            },
                            modifier = Modifier.defaultMinSize(minWidth = 48.dp, minHeight = 44.dp),
                            shape = RoundedCornerShape(8.dp),
                            border = BorderStroke(1.dp, colors.borderControl),
                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                            colors = skeinOutlinedButtonColors(contentColor = colors.accent),
                        ) {
                            Icon(
                                imageVector = Icons.Outlined.ContentPaste,
                                contentDescription = null,
                                tint = colors.accent,
                                modifier = Modifier.size(15.dp),
                            )
                            Spacer(modifier = Modifier.size(5.dp))
                            Text(
                                text = stringResource(R.string.pairing_paste_clipboard),
                                style = MaterialTheme.typography.labelMedium,
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }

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
                                style = SkeinTypographyTokens.monoMedium,
                            )
                        },
                        textStyle = SkeinTypographyTokens.monoMedium.copy(color = colors.text),
                        shape = RoundedCornerShape(8.dp),
                        colors = OutlinedTextFieldDefaults.colors(
                            focusedBorderColor = colors.accent,
                            unfocusedBorderColor = colors.borderControl,
                            focusedContainerColor = colors.surfaceInset,
                            unfocusedContainerColor = colors.surfaceInset,
                        ),
                    )

                    if (draft.rawInput.isNotBlank()) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.End,
                        ) {
                            OutlinedButton(
                                onClick = onClear,
                                modifier = Modifier.defaultMinSize(minWidth = 48.dp, minHeight = 44.dp),
                                shape = RoundedCornerShape(8.dp),
                                border = BorderStroke(1.dp, colors.borderControl),
                                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                                colors = skeinOutlinedButtonColors(contentColor = colors.text),
                            ) {
                                Text(
                                    text = stringResource(R.string.pairing_clear_button),
                                    style = MaterialTheme.typography.labelMedium,
                                    maxLines = 1,
                                    softWrap = false,
                                )
                            }
                        }
                    }

                    if (draft.previewBundle == null && draft.parseError == null) {
                        Text(
                            text = stringResource(R.string.pairing_paste_guide),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodySmall,
                        )
                        Button(
                            onClick = onSubmitPair,
                            enabled = false,
                            modifier = Modifier
                                .fillMaxWidth()
                                .defaultMinSize(minHeight = 48.dp),
                            shape = RoundedCornerShape(8.dp),
                            colors = skeinPrimaryButtonColors(),
                        ) {
                            Text(
                                text = stringResource(R.string.pairing_connect_button),
                                style = MaterialTheme.typography.titleSmall,
                                fontWeight = FontWeight.SemiBold,
                            )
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
                        style = MaterialTheme.typography.bodySmall,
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
        modifier = modifier.defaultMinSize(minHeight = 48.dp),
        shape = RoundedCornerShape(8.dp),
        color = if (selected) lerp(colors.surface, colors.accent, 0.14f) else colors.surface,
        border = BorderStroke(1.dp, if (selected) colors.accent else colors.borderControl),
    ) {
        Box(
            modifier = Modifier.padding(horizontal = 12.dp, vertical = 12.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = label,
                color = if (selected) colors.accent else colors.textMuted,
                style = MaterialTheme.typography.titleSmall,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                maxLines = 1,
                softWrap = false,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun QrScannerViewport(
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
                val bindResult = runCatching {
                    val cameraProvider = providerFuture.get()
                    if (!cameraProvider.hasCamera(CameraSelector.DEFAULT_BACK_CAMERA)) {
                        error("No rear camera available")
                    }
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
                if (bindResult.isFailure) {
                    cameraBindFailed = true
                }
            },
            mainExecutor,
        )

        onDispose {
            runCatching { providerFuture.get().unbindAll() }
            analysisExecutor.shutdown()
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
                    text = stringResource(R.string.pairing_camera_unavailable_title),
                    color = colors.text,
                    style = MaterialTheme.typography.titleMedium,
                )
            }
            Text(
                text = stringResource(R.string.pairing_camera_unavailable_body),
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
                    text = stringResource(R.string.pairing_switch_to_paste),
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
                    drawPath(scrimPath, color = Color.Black.copy(alpha = 0.55f))

                    val haloStroke = 5.dp.toPx()
                    val reticleStroke = 3.dp.toPx()
                    val haloColor = Color.Black.copy(alpha = 0.65f)
                    val reticleColor = Color.White

                    fun drawCorners(color: Color, strokeWidth: Float) {
                        // Top-left
                        drawLine(color, Offset(left, top), Offset(left + corner, top), strokeWidth, StrokeCap.Round)
                        drawLine(color, Offset(left, top), Offset(left, top + corner), strokeWidth, StrokeCap.Round)
                        // Top-right
                        drawLine(color, Offset(right - corner, top), Offset(right, top), strokeWidth, StrokeCap.Round)
                        drawLine(color, Offset(right, top), Offset(right, top + corner), strokeWidth, StrokeCap.Round)
                        // Bottom-left
                        drawLine(color, Offset(left, bottom - corner), Offset(left, bottom), strokeWidth, StrokeCap.Round)
                        drawLine(color, Offset(left, bottom), Offset(left + corner, bottom), strokeWidth, StrokeCap.Round)
                        // Bottom-right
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
                        text = stringResource(R.string.pairing_scan_hint),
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
                        boundCamera?.cameraControl?.enableTorch(next)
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
                        text = stringResource(if (torchEnabled) R.string.pairing_torch_on else R.string.pairing_torch_off),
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

@OptIn(ExperimentalLayoutApi::class)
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
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(
                text = bundle.hostName,
                color = colors.text,
                style = MaterialTheme.typography.titleMedium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            if (isExpired) {
                SkeinPill(
                    label = stringResource(R.string.pairing_expired_badge),
                    accentColor = colors.badgeDeletion,
                    monospace = true,
                )
            }
        }

        FlowRow(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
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

        if (bundle.wssUrl.isNotBlank() || bundle.certFingerprintSha256.isNotBlank()) {
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                if (bundle.wssUrl.isNotBlank()) {
                    Text(
                        text = bundle.wssUrl,
                        color = colors.textMuted,
                        style = SkeinTypographyTokens.monoMedium,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                if (bundle.certFingerprintSha256.isNotBlank()) {
                    SelectionContainer {
                        Text(
                            text = formatFingerprintGrouped(bundle.certFingerprintSha256),
                            color = colors.textMuted,
                            style = SkeinTypographyTokens.monoSmall,
                        )
                    }
                }
            }
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = stringResource(R.string.pairing_code_label),
                    color = colors.textMuted,
                    style = MaterialTheme.typography.labelSmall,
                )
                SelectionContainer {
                    Text(
                        text = bundle.oneTimeCode,
                        color = colors.accent,
                        style = SkeinTypographyTokens.monoLarge,
                    )
                }
            }

            if (bundle.expiresAt.isNotBlank()) {
                val countdownText = if (isExpired) {
                    stringResource(R.string.pairing_countdown_expired)
                } else {
                    val mins = (remainingSeconds.coerceAtLeast(0L)) / 60L
                    val secs = (remainingSeconds.coerceAtLeast(0L)) % 60L
                    val formatted = String.format(Locale.US, "%02d:%02d", mins, secs)
                    stringResource(R.string.pairing_countdown_remaining, formatted)
                }
                Text(
                    text = countdownText,
                    color = if (isExpired) colors.badgeDeletion else colors.badgeWarning,
                    style = SkeinTypographyTokens.monoMedium,
                    maxLines = 1,
                    softWrap = false,
                )
            }
        }

        Button(
            onClick = onSubmitPair,
            enabled = !isExpired && !isPairingInFlight,
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 48.dp),
            shape = RoundedCornerShape(8.dp),
            colors = skeinPrimaryButtonColors(),
        ) {
            Text(
                text = stringResource(
                    if (isPairingInFlight) R.string.pairing_connecting_button else R.string.pairing_connect_button,
                ),
                style = MaterialTheme.typography.titleSmall,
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
