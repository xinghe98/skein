package io.github.xinghe98.skein.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.GppBad
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import io.github.xinghe98.skein.R
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.state.SecurityBlockingAlert
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.formatFingerprintGrouped
import io.github.xinghe98.skein.ui.components.skeinOutlinedButtonColors
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens

@Composable
fun SecurityBlockingDialog(
    alert: SecurityBlockingAlert,
    onRepinPairing: () -> Unit,
    onDisconnectClose: () -> Unit,
) {
    val colors = SkeinTheme.colors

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
                .fillMaxWidth()
                .padding(horizontal = 20.dp, vertical = 24.dp),
            shape = RoundedCornerShape(12.dp),
            color = colors.surface,
            border = BorderStroke(1.dp, colors.badgeDeletion),
        ) {
            Column(
                modifier = Modifier
                    .verticalScroll(rememberScrollState())
                    .imePadding()
                    .padding(18.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Row(
                    verticalAlignment = Alignment.Top,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.GppBad,
                        contentDescription = null,
                        tint = colors.badgeDeletion,
                        modifier = Modifier
                            .padding(top = 2.dp)
                            .size(24.dp),
                    )
                    Column(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        Text(
                            text = stringResource(R.string.security_modal_title),
                            color = colors.badgeDeletion,
                            style = MaterialTheme.typography.titleMedium,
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
                        stringResource(R.string.security_modal_body_relay, alert.hostName)
                    } else {
                        stringResource(R.string.security_modal_body_cert, alert.hostName)
                    },
                    color = colors.text,
                    style = MaterialTheme.typography.bodyMedium,
                )

                FingerprintComparisonBox(
                    label = stringResource(R.string.security_expected_label),
                    value = alert.expectedFingerprint,
                    accent = colors.badgeSuccess,
                )

                FingerprintComparisonBox(
                    label = stringResource(R.string.security_actual_label),
                    value = alert.actualFingerprint,
                    accent = colors.badgeDeletion,
                )

                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Button(
                        onClick = onRepinPairing,
                        modifier = Modifier
                            .fillMaxWidth()
                            .defaultMinSize(minHeight = 48.dp),
                        shape = RoundedCornerShape(8.dp),
                        colors = skeinPrimaryButtonColors(),
                    ) {
                        Text(
                            text = stringResource(R.string.security_action_repin),
                            style = MaterialTheme.typography.titleSmall,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }

                    OutlinedButton(
                        onClick = onDisconnectClose,
                        modifier = Modifier
                            .fillMaxWidth()
                            .defaultMinSize(minHeight = 48.dp),
                        shape = RoundedCornerShape(8.dp),
                        border = BorderStroke(1.dp, colors.borderControl),
                        colors = skeinOutlinedButtonColors(contentColor = colors.text),
                    ) {
                        Text(
                            text = stringResource(R.string.security_action_disconnect),
                            style = MaterialTheme.typography.titleSmall,
                        )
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
        shape = RoundedCornerShape(8.dp),
        color = colors.surfaceInset,
        border = BorderStroke(1.dp, accent.copy(alpha = 0.65f)),
    ) {
        Column(
            modifier = Modifier.padding(10.dp),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Text(
                text = label,
                color = accent,
                style = MaterialTheme.typography.labelMedium,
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

@Preview(showBackground = true)
@Composable
private fun SecurityBlockingDialogPreview() {
    SkeinThemeProvider(themeId = SkeinThemeId.T3_DARK) {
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
