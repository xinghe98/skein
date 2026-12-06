package io.github.xinghe98.skein.ui.screens

import androidx.compose.foundation.BorderStroke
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
import androidx.compose.material.icons.outlined.ContentPaste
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
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.resolve
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.PlatformQrScannerView
import io.github.xinghe98.skein.platform.rememberPlatformClipboard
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
import kotlinx.coroutines.launch
import org.jetbrains.compose.ui.tooling.preview.Preview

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
    val clipboard = rememberPlatformClipboard()
    val coroutineScope = rememberCoroutineScope()
    var selectedTab by remember { mutableIntStateOf(0) } // 0 = Scan QR, 1 = Paste JSON

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(colors.background),
    ) {
        SkeinTopBar(
            title = skeinString(SkeinStr.pairing_title),
            navigationIcon = {
                IconButton(onClick = onBack) {
                    Icon(
                        imageVector = Icons.AutoMirrored.Outlined.ArrowBack,
                        contentDescription = skeinString(SkeinStr.nav_back),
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
                label = skeinString(SkeinStr.pairing_tab_scan),
                selected = selectedTab == 0,
                onClick = { selectedTab = 0 },
                modifier = Modifier.weight(1f),
            )
            PairingModeChip(
                label = skeinString(SkeinStr.pairing_tab_paste),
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
                PlatformQrScannerView(
                    onDetected = onQrScanned,
                    onSwitchToPaste = { selectedTab = 1 },
                    modifier = Modifier.fillMaxWidth(),
                )
            } else {
                SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            text = skeinString(SkeinStr.pairing_paste_label),
                            color = colors.text,
                            style = MaterialTheme.typography.titleSmall,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f),
                        )
                        OutlinedButton(
                            onClick = {
                                coroutineScope.launch {
                                    val pasted = clipboard.pasteText().orEmpty()
                                    if (pasted.isNotBlank()) {
                                        onInputChanged(pasted)
                                    }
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
                                text = skeinString(SkeinStr.pairing_paste_clipboard),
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
                                text = skeinString(SkeinStr.pairing_paste_placeholder),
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
                                    text = skeinString(SkeinStr.pairing_clear_button),
                                    style = MaterialTheme.typography.labelMedium,
                                    maxLines = 1,
                                    softWrap = false,
                                )
                            }
                        }
                    }

                    if (draft.previewBundle == null && draft.parseError == null) {
                        Text(
                            text = skeinString(SkeinStr.pairing_paste_guide),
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
                                text = skeinString(SkeinStr.pairing_connect_button),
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
                        text = errorSpec.resolve(),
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
                    label = skeinString(SkeinStr.pairing_expired_badge),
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
                    label = skeinString(SkeinStr.pairing_channel_wss),
                    accentColor = colors.statusInfo,
                )
            }
            if (bundle.hasRelayFallback) {
                SkeinPill(
                    label = skeinString(SkeinStr.pairing_channel_relay),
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
                    text = skeinString(SkeinStr.pairing_code_label),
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
                    skeinString(SkeinStr.pairing_countdown_expired)
                } else {
                    val mins = (remainingSeconds.coerceAtLeast(0L)) / 60L
                    val secs = (remainingSeconds.coerceAtLeast(0L)) % 60L
                    val formatted = "${mins.toString().padStart(2, '0')}:${secs.toString().padStart(2, '0')}"
                    skeinString(SkeinStr.pairing_countdown_remaining, formatted)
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
                text = skeinString(
                    if (isPairingInFlight) SkeinStr.pairing_connecting_button else SkeinStr.pairing_connect_button,
                ),
                style = MaterialTheme.typography.titleSmall,
                fontWeight = FontWeight.SemiBold,
            )
        }
    }
}

@Preview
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
