package io.github.xinghe98.skein.ui.screens

import androidx.compose.animation.AnimatedContent
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.ContentPaste
import androidx.compose.material.icons.outlined.Hub
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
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
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.resolve
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.PlatformQrScannerView
import io.github.xinghe98.skein.platform.rememberPlatformClipboard
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.RelayEndpoint
import io.github.xinghe98.skein.state.PairingDraftState
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.SkeinBackButton
import io.github.xinghe98.skein.ui.components.SkeinCompactSurface
import io.github.xinghe98.skein.ui.components.SkeinIconTile
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinScreenHeader
import io.github.xinghe98.skein.ui.components.SkeinSlidingPillBar
import io.github.xinghe98.skein.ui.components.formatCountdownMmSs
import io.github.xinghe98.skein.ui.components.formatFingerprintGrouped
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.skeinPressScale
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
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val clipboard = rememberPlatformClipboard()
    val coroutineScope = rememberCoroutineScope()
    var selectedTab by remember { mutableIntStateOf(0) } // 0 = Scan QR, 1 = Paste JSON

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(colors.surfaceInset)
            .statusBarsPadding(),
    ) {
        SkeinScreenHeader(
            title = skeinString(SkeinStr.pairing_title),
            navigationIcon = {
                SkeinBackButton(
                    onClick = onBack,
                    contentDescription = skeinString(SkeinStr.nav_back),
                )
            },
        )

        SkeinSlidingPillBar(
            labels = listOf(
                skeinString(SkeinStr.pairing_tab_scan),
                skeinString(SkeinStr.pairing_tab_paste),
            ),
            selectedIndex = selectedTab,
            onSelect = { selectedTab = it },
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 6.dp),
        )

        Column(
            modifier = Modifier
                .fillMaxSize()
                .verticalScroll(rememberScrollState())
                .navigationBarsPadding()
                .imePadding()
                .padding(horizontal = 16.dp, vertical = 10.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            AnimatedContent(
                targetState = selectedTab,
                transitionSpec = {
                    SkeinMotion.tabSwitchTransition(
                        direction = targetState - initialState,
                        reducedMotion = reducedMotion,
                    )
                },
                label = "pairing-mode-tab",
            ) { tab ->
                if (tab == 0) {
                    Surface(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(12.dp)),
                        shape = RoundedCornerShape(12.dp),
                        color = SkeinTheme.cardBg,
                        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                    ) {
                        PlatformQrScannerView(
                            onDetected = onQrScanned,
                            onSwitchToPaste = { selectedTab = 1 },
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                } else {
                    val disabledPairInteraction = remember { MutableInteractionSource() }
                    Surface(
                        modifier = Modifier.fillMaxWidth(),
                        shape = RoundedCornerShape(12.dp),
                        color = SkeinTheme.cardBg,
                        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                    ) {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(16.dp),
                            verticalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Text(
                                    text = skeinString(SkeinStr.pairing_paste_label),
                                    color = colors.text,
                                    style = MaterialTheme.typography.titleMedium,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f),
                                )
                                SkeinCompactSurface(
                                    onClick = {
                                        coroutineScope.launch {
                                            val pasted = clipboard.pasteText().orEmpty()
                                            if (pasted.isNotBlank()) {
                                                onInputChanged(pasted)
                                            }
                                        }
                                    },
                                    shape = RoundedCornerShape(8.dp),
                                    color = tokens.secondaryBtnBg,
                                    contentColor = colors.text,
                                    pressedScale = 0.96f,
                                ) {
                                    Row(
                                        modifier = Modifier
                                            .heightIn(min = 28.dp)
                                            .padding(horizontal = 9.dp, vertical = 4.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(5.dp),
                                    ) {
                                        Icon(
                                            imageVector = Icons.Outlined.ContentPaste,
                                            contentDescription = null,
                                            modifier = Modifier.size(13.dp),
                                        )
                                        Text(
                                            text = skeinString(SkeinStr.pairing_paste_clipboard),
                                            style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.sp),
                                            fontWeight = FontWeight.SemiBold,
                                            maxLines = 1,
                                            softWrap = false,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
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
                                shape = RoundedCornerShape(10.dp),
                                colors = OutlinedTextFieldDefaults.colors(
                                    focusedBorderColor = colors.activeControlTint,
                                    unfocusedBorderColor = tokens.hairlineBorder,
                                    focusedContainerColor = colors.surfaceInset,
                                    unfocusedContainerColor = colors.surfaceInset,
                                ),
                            )

                            if (draft.rawInput.isNotBlank()) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.End,
                                ) {
                                    SkeinCompactSurface(
                                        onClick = onClear,
                                        shape = RoundedCornerShape(8.dp),
                                        color = tokens.secondaryBtnBg,
                                        contentColor = colors.text,
                                    ) {
                                        Box(
                                            modifier = Modifier
                                                .heightIn(min = 28.dp)
                                                .padding(horizontal = 10.dp, vertical = 4.dp),
                                            contentAlignment = Alignment.Center,
                                        ) {
                                            Text(
                                                text = skeinString(SkeinStr.pairing_clear_button),
                                                style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.sp),
                                                maxLines = 1,
                                                softWrap = false,
                                            )
                                        }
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
                                    interactionSource = disabledPairInteraction,
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .height(40.dp),
                                    shape = RoundedCornerShape(10.dp),
                                    contentPadding = PaddingValues(horizontal = 16.dp, vertical = 8.dp),
                                    colors = skeinPrimaryButtonColors(),
                                ) {
                                    Text(
                                        text = skeinString(SkeinStr.pairing_connect_button),
                                        style = MaterialTheme.typography.titleSmall.copy(fontSize = 13.5.sp),
                                        fontWeight = FontWeight.SemiBold,
                                    )
                                }
                            }
                        }
                    }
                }
            }

            draft.parseError?.let { errorSpec ->
                val accent = if (draft.isShortCodeHint) colors.badgeWarning else colors.badgeDeletion
                Surface(
                    modifier = Modifier.fillMaxWidth(),
                    shape = RoundedCornerShape(12.dp),
                    color = lerp(colors.surfaceInset, accent, 0.12f),
                    border = BorderStroke(0.5.dp, accent.copy(alpha = 0.35f)),
                ) {
                    Text(
                        text = errorSpec.resolve(),
                        color = accent,
                        style = MaterialTheme.typography.bodyMedium,
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 14.dp),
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
    val tokens = SkeinTheme.tokens
    val submitInteraction = remember { MutableInteractionSource() }

    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = RoundedCornerShape(12.dp),
        color = SkeinTheme.cardBg,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                SkeinIconTile(
                    icon = Icons.Outlined.Hub,
                    tint = if (isExpired) colors.badgeDeletion else colors.activeControlTint,
                )
                Text(
                    text = bundle.hostName,
                    color = colors.text,
                    style = MaterialTheme.typography.titleLarge,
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
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(10.dp))
                        .background(colors.surfaceInset)
                        .padding(12.dp),
                    verticalArrangement = Arrangement.spacedBy(5.dp),
                ) {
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
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(10.dp))
                    .background(colors.surfaceInset)
                    .padding(horizontal = 14.dp, vertical = 12.dp),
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
                            color = colors.text,
                            style = SkeinTypographyTokens.monoLarge,
                        )
                    }
                }

                if (bundle.expiresAt.isNotBlank()) {
                    val countdownText = if (isExpired) {
                        skeinString(SkeinStr.pairing_countdown_expired)
                    } else {
                        skeinString(
                            SkeinStr.pairing_countdown_remaining,
                            formatCountdownMmSs(remainingSeconds),
                        )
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
                interactionSource = submitInteraction,
                modifier = Modifier
                    .fillMaxWidth()
                    .height(40.dp)
                    .skeinPressScale(submitInteraction, pressedScale = 0.98f),
                shape = RoundedCornerShape(10.dp),
                contentPadding = PaddingValues(horizontal = 16.dp, vertical = 8.dp),
                colors = skeinPrimaryButtonColors(),
            ) {
                Text(
                    text = skeinString(
                        if (isPairingInFlight) SkeinStr.pairing_connecting_button else SkeinStr.pairing_connect_button,
                    ),
                    style = MaterialTheme.typography.titleSmall.copy(fontSize = 13.5.sp),
                    fontWeight = FontWeight.SemiBold,
                )
            }
        }
    }
}

@Preview
@Composable
private fun PairingBundlePreviewCardPreview() {
    SkeinThemeProvider(themeId = SkeinThemeId.DUSK_DARK) {
        Box(
            modifier = Modifier
                .background(SkeinTheme.colors.surfaceInset)
                .padding(16.dp),
        ) {
            PairingBundlePreviewCard(
                bundle = PairingBundle(
                    hostName = "lab-gpu-01",
                    wssUrl = "wss://100.84.12.9:49280/ws",
                    certFingerprintSha256 = "sha256:8f434346648f6b96df89dda901c5176b10a6d83961dd3c1ac88b59b2dc327aa4",
                    relay = RelayEndpoint(
                        relayUrl = "https://relay.example.net",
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
