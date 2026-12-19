package io.github.xinghe98.skein.platform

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
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.UIKitView
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.skeinOutlinedButtonColors
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import kotlinx.cinterop.ExperimentalForeignApi
import kotlinx.cinterop.readValue
import platform.AVFoundation.*
import platform.CoreGraphics.CGRectZero
import platform.Foundation.NSNotificationCenter
import platform.Foundation.NSOperationQueue
import platform.QuartzCore.CATransaction
import platform.UIKit.UIApplicationDidBecomeActiveNotification
import platform.UIKit.UIView
import platform.darwin.NSObject
import platform.darwin.dispatch_async
import platform.darwin.dispatch_get_main_queue
import platform.darwin.dispatch_queue_create

@OptIn(ExperimentalForeignApi::class)
private fun readIosCameraAuthorizationStatus(): AVAuthorizationStatus =
    AVCaptureDevice.authorizationStatusForMediaType(AVMediaTypeVideo)

@OptIn(ExperimentalForeignApi::class)
@Composable
actual fun PlatformQrScannerView(
    onDetected: (String) -> Unit,
    onSwitchToPaste: () -> Unit,
    modifier: Modifier,
) {
    val colors = SkeinTheme.colors
    var authStatus by remember { mutableStateOf(readIosCameraAuthorizationStatus()) }

    DisposableEffect(Unit) {
        authStatus = readIosCameraAuthorizationStatus()
        val observer = NSNotificationCenter.defaultCenter.addObserverForName(
            UIApplicationDidBecomeActiveNotification,
            `object` = null,
            queue = NSOperationQueue.mainQueue,
        ) { _ ->
            authStatus = readIosCameraAuthorizationStatus()
        }
        onDispose {
            NSNotificationCenter.defaultCenter.removeObserver(observer)
        }
    }

    when (authStatus) {
        AVAuthorizationStatusNotDetermined -> {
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
                        onClick = {
                            runCatching {
                                AVCaptureDevice.requestAccessForMediaType(AVMediaTypeVideo) { granted ->
                                    dispatch_async(dispatch_get_main_queue()) {
                                        authStatus = if (granted) {
                                            AVAuthorizationStatusAuthorized
                                        } else {
                                            readIosCameraAuthorizationStatus()
                                        }
                                    }
                                }
                            }
                        },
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

        AVAuthorizationStatusDenied, AVAuthorizationStatusRestricted -> {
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
                    text = skeinString(SkeinStr.platform_camera_ios_denied),
                    color = colors.textMuted,
                    style = MaterialTheme.typography.bodySmall,
                )
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Button(
                        onClick = { openIosAppSettings() },
                        modifier = Modifier
                            .weight(1f)
                            .defaultMinSize(minHeight = 48.dp),
                        shape = RoundedCornerShape(8.dp),
                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 10.dp),
                        colors = skeinPrimaryButtonColors(),
                    ) {
                        Text(
                            text = skeinString(SkeinStr.settings_live_updates_open_ios_settings),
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

        else -> {
            IosAvFoundationQrViewport(
                onQrDecoded = onDetected,
                onSwitchToPaste = onSwitchToPaste,
                modifier = modifier.fillMaxWidth(),
            )
        }
    }
}

@OptIn(ExperimentalForeignApi::class)
private class QrPreviewContainerView(
    private val previewLayer: AVCaptureVideoPreviewLayer,
) : UIView(frame = CGRectZero.readValue()) {

    init {
        clipsToBounds = true
        layer.addSublayer(previewLayer)
    }

    override fun layoutSubviews() {
        super.layoutSubviews()
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        previewLayer.frame = bounds
        CATransaction.commit()
    }
}

@OptIn(ExperimentalForeignApi::class)
private class IosQrMetadataDelegate(
    private val onQrDecoded: (String) -> Unit,
) : NSObject(), AVCaptureMetadataOutputObjectsDelegateProtocol {

    override fun captureOutput(
        output: AVCaptureOutput,
        didOutputMetadataObjects: List<*>,
        fromConnection: AVCaptureConnection,
    ) {
        for (item in didOutputMetadataObjects) {
            val codeObj = item as? AVMetadataMachineReadableCodeObject ?: continue
            if (codeObj.type != AVMetadataObjectTypeQRCode) continue
            val text = codeObj.stringValue
            if (!text.isNullOrBlank()) {
                onQrDecoded(text)
                return
            }
        }
    }
}

@OptIn(ExperimentalForeignApi::class)
private class IosQrCameraController {
    val cameraQueue = dispatch_queue_create("io.github.xinghe98.skein.qr.camera", null)
    val device: AVCaptureDevice? = AVCaptureDevice.defaultDeviceWithMediaType(AVMediaTypeVideo)
    val session = AVCaptureSession()
    val previewLayer = AVCaptureVideoPreviewLayer(session = session).apply {
        videoGravity = AVLayerVideoGravityResizeAspectFill
    }
    val hasTorch: Boolean = device?.let {
        it.hasTorch && it.isTorchModeSupported(AVCaptureTorchModeOn)
    } == true

    var metadataOutput: AVCaptureMetadataOutput? = null
    var metadataDelegate: IosQrMetadataDelegate? = null
    var disposed: Boolean = false

    fun setTorchEnabled(enabled: Boolean) {
        val dev = device ?: return
        if (!dev.hasTorch) return
        val mode = if (enabled) AVCaptureTorchModeOn else AVCaptureTorchModeOff
        if (!dev.isTorchModeSupported(mode)) return
        if (dev.lockForConfiguration(null)) {
            try {
                dev.torchMode = mode
            } finally {
                dev.unlockForConfiguration()
            }
        }
    }
}

@OptIn(ExperimentalForeignApi::class)
@Composable
private fun IosAvFoundationQrViewport(
    onQrDecoded: (String) -> Unit,
    onSwitchToPaste: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val currentOnQrDecoded by rememberUpdatedState(onQrDecoded)
    val controller = remember { IosQrCameraController() }
    var torchEnabled by remember { mutableStateOf(false) }
    var cameraUnavailable by remember { mutableStateOf(controller.device == null) }

    DisposableEffect(controller) {
        val dev = controller.device
        if (dev != null) {
            dispatch_async(controller.cameraQueue) {
                if (controller.disposed) return@dispatch_async
                val setupOk = runCatching {
                    val input = AVCaptureDeviceInput.deviceInputWithDevice(dev, null)
                        ?: return@runCatching false
                    val output = AVCaptureMetadataOutput()
                    val session = controller.session
                    session.beginConfiguration()
                    try {
                        if (!session.canAddInput(input) || !session.canAddOutput(output)) {
                            return@runCatching false
                        }
                        session.addInput(input)
                        session.addOutput(output)
                        if (!output.availableMetadataObjectTypes.contains(AVMetadataObjectTypeQRCode)) {
                            return@runCatching false
                        }
                        val delegate = IosQrMetadataDelegate { decodedText ->
                            dispatch_async(dispatch_get_main_queue()) {
                                if (!controller.disposed) {
                                    currentOnQrDecoded(decodedText)
                                }
                            }
                        }
                        controller.metadataDelegate = delegate
                        controller.metadataOutput = output
                        output.setMetadataObjectsDelegate(delegate, controller.cameraQueue)
                        output.metadataObjectTypes = listOf(AVMetadataObjectTypeQRCode)
                    } finally {
                        session.commitConfiguration()
                    }
                    if (!controller.disposed && !session.isRunning()) {
                        session.startRunning()
                    }
                    true
                }.getOrDefault(false)

                if (!setupOk) {
                    dispatch_async(dispatch_get_main_queue()) {
                        if (!controller.disposed) {
                            cameraUnavailable = true
                        }
                    }
                }
            }
        }

        onDispose {
            controller.disposed = true
            dispatch_async(controller.cameraQueue) {
                runCatching {
                    controller.setTorchEnabled(false)
                    controller.metadataOutput?.setMetadataObjectsDelegate(null, null)
                    if (controller.session.isRunning()) {
                        controller.session.stopRunning()
                    }
                    controller.metadataOutput = null
                    controller.metadataDelegate = null
                }
            }
        }
    }

    if (cameraUnavailable) {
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
                UIKitView(
                    factory = { QrPreviewContainerView(controller.previewLayer) },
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

                if (controller.hasTorch) {
                    OutlinedButton(
                        onClick = {
                            val next = !torchEnabled
                            torchEnabled = next
                            dispatch_async(controller.cameraQueue) {
                                runCatching { controller.setTorchEnabled(next) }
                            }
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
}
