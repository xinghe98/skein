package io.github.xinghe98.skein.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.GppBad
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.state.SecurityBlockingAlert
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.ZeronIconTile
import io.github.xinghe98.skein.ui.components.formatFingerprintGrouped
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.zeronPressScale
import org.jetbrains.compose.ui.tooling.preview.Preview

@Composable
fun SecurityBlockingDialog(
    alert: SecurityBlockingAlert,
    onRepinPairing: () -> Unit,
    onDisconnectClose: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val repinInteraction = remember { MutableInteractionSource() }
    val disconnectInteraction = remember { MutableInteractionSource() }

    // Non-dismissible No-Bypass gate: zero ignore / trust-anyway escape hatch.
    Dialog(
        onDismissRequest = {},
        properties = DialogProperties(
            dismissOnBackPress = false,
            dismissOnClickOutside = false,
            usePlatformDefaultWidth = false,
        ),
    ) {
        Surface(
            modifier = Modifier
                .widthIn(max = 480.dp)
                .fillMaxWidth()
                .padding(horizontal = 20.dp, vertical = 24.dp),
            shape = RoundedCornerShape(28.dp),
            color = SkeinTheme.zeronSheetBg,
            border = BorderStroke(1.dp, colors.badgeDeletion.copy(alpha = 0.55f)),
            shadowElevation = 12.dp,
        ) {
            Column(
                modifier = Modifier
                    .verticalScroll(rememberScrollState())
                    .imePadding()
                    .padding(20.dp),
                verticalArrangement = Arrangement.spacedBy(14.dp),
            ) {
                Row(
                    verticalAlignment = Alignment.Top,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    ZeronIconTile(
                        icon = Icons.Outlined.GppBad,
                        tint = colors.badgeDeletion,
                        size = 46.dp,
                        iconSize = 24.dp,
                        cornerRadius = 16.dp,
                    )
                    Column(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Text(
                            text = skeinString(SkeinStr.security_modal_title),
                            color = colors.badgeDeletion,
                            style = MaterialTheme.typography.titleLarge,
                        )
                        if (alert.errorCode.isNotBlank()) {
                            SkeinPill(
                                label = alert.errorCode,
                                accentColor = colors.badgeDeletion,
                                monospace = true,
                            )
                        }
                    }
                }

                Text(
                    text = if (alert.isRelayAuthFailure) {
                        skeinString(SkeinStr.security_modal_body_relay, alert.hostName)
                    } else {
                        skeinString(SkeinStr.security_modal_body_cert, alert.hostName)
                    },
                    color = colors.text,
                    style = MaterialTheme.typography.bodyMedium,
                )

                FingerprintComparisonBox(
                    label = skeinString(SkeinStr.security_expected_label),
                    value = alert.expectedFingerprint,
                    accent = colors.badgeSuccess,
                )

                FingerprintComparisonBox(
                    label = skeinString(SkeinStr.security_actual_label),
                    value = alert.actualFingerprint,
                    accent = colors.badgeDeletion,
                )

                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Button(
                        onClick = onRepinPairing,
                        interactionSource = repinInteraction,
                        modifier = Modifier
                            .fillMaxWidth()
                            .defaultMinSize(minHeight = 48.dp)
                            .zeronPressScale(repinInteraction, pressedScale = 0.97f),
                        shape = CircleShape,
                        colors = skeinPrimaryButtonColors(),
                    ) {
                        Text(
                            text = skeinString(SkeinStr.security_action_repin),
                            style = MaterialTheme.typography.titleSmall,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }

                    Surface(
                        onClick = onDisconnectClose,
                        interactionSource = disconnectInteraction,
                        modifier = Modifier
                            .fillMaxWidth()
                            .defaultMinSize(minHeight = 48.dp)
                            .zeronPressScale(disconnectInteraction, pressedScale = 0.97f),
                        shape = CircleShape,
                        color = MaterialTheme.colorScheme.surfaceContainerHigh,
                        contentColor = colors.text,
                    ) {
                        Box(
                            modifier = Modifier.padding(horizontal = 16.dp, vertical = 12.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                text = skeinString(SkeinStr.security_action_disconnect),
                                style = MaterialTheme.typography.titleSmall,
                                fontWeight = FontWeight.Medium,
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun FingerprintComparisonBox(
    label: String,
    value: String,
    accent: Color,
) {
    val colors = SkeinTheme.colors
    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(16.dp),
        color = colors.surfaceInset,
    ) {
        Column(
            modifier = Modifier.padding(horizontal = 14.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Text(
                text = label,
                color = accent,
                style = MaterialTheme.typography.labelLarge,
                fontWeight = FontWeight.SemiBold,
            )
            SelectionContainer {
                Text(
                    text = formatFingerprintGrouped(value),
                    color = colors.text,
                    style = SkeinTypographyTokens.monoSmall,
                )
            }
        }
    }
}

@Preview
@Composable
private fun SecurityBlockingDialogPreview() {
    SkeinThemeProvider(themeId = SkeinThemeId.ZERON_DARK) {
        SecurityBlockingDialog(
            alert = SecurityBlockingAlert(
                hostId = "host-lab-gpu-01",
                hostName = "lab-gpu-01",
                errorCode = ProtocolConstants.ERR_CERT_FINGERPRINT_MISMATCH,
                expectedFingerprint = "sha256:8f434346648f6b96df89dda901c5176b10a6d83961dd3c1ac88b59b2dc327aa4",
                actualFingerprint = "sha256:de9f2c7fd25e1b3afad3e85a0bd17d9b100db4b3c0ffee1234567890abcdef12",
            ),
            onRepinPairing = {},
            onDisconnectClose = {},
        )
    }
}
