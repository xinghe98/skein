package io.github.xinghe98.skein.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.GppBad
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import io.github.xinghe98.skein.R
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.state.SecurityBlockingAlert
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider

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
        ),
    ) {
        Surface(
            modifier = Modifier.fillMaxWidth(),
            shape = RoundedCornerShape(10.dp),
            color = colors.surface,
            border = BorderStroke(1.dp, colors.badgeDeletion),
        ) {
            Column(
                modifier = Modifier.padding(18.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.GppBad,
                        contentDescription = null,
                        tint = colors.badgeDeletion,
                        modifier = Modifier.size(24.dp),
                    )
                    Text(
                        text = stringResource(R.string.security_modal_title),
                        color = colors.badgeDeletion,
                        fontSize = 15.sp,
                        fontWeight = FontWeight.SemiBold,
                    )
                }

                Text(
                    text = if (alert.isRelayAuthFailure) {
                        stringResource(R.string.security_modal_body_relay, alert.hostName)
                    } else {
                        stringResource(R.string.security_modal_body_cert, alert.hostName)
                    },
                    color = colors.text,
                    fontSize = 13.sp,
                    lineHeight = 19.sp,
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
                        modifier = Modifier.fillMaxWidth(),
                        shape = RoundedCornerShape(8.dp),
                        colors = ButtonDefaults.buttonColors(
                            containerColor = colors.accent,
                            contentColor = colors.accentText,
                        ),
                    ) {
                        Text(
                            text = stringResource(R.string.security_action_repin),
                            fontSize = 13.sp,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }

                    OutlinedButton(
                        onClick = onDisconnectClose,
                        modifier = Modifier.fillMaxWidth(),
                        shape = RoundedCornerShape(8.dp),
                        border = BorderStroke(1.dp, colors.border),
                    ) {
                        Text(
                            text = stringResource(R.string.security_action_disconnect),
                            color = colors.text,
                            fontSize = 13.sp,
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
    accent: androidx.compose.ui.graphics.Color,
) {
    val colors = SkeinTheme.colors
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .background(colors.headerBg, RoundedCornerShape(8.dp))
            .padding(10.dp),
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Text(
            text = label,
            color = accent,
            fontSize = 11.sp,
            fontWeight = FontWeight.Medium,
        )
        Text(
            text = value.ifBlank { "-" },
            color = colors.text,
            fontFamily = FontFamily.Monospace,
            fontSize = 11.sp,
            lineHeight = 16.sp,
        )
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
