package io.github.xinghe98.skein.ui.components

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.VerifiedUser
import androidx.compose.material3.ButtonColors
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.R
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens

const val SKEIN_PILL_TINT_ALPHA: Float = 0.10f

@Composable
fun SkeinTopBar(
    title: String,
    modifier: Modifier = Modifier,
    subtitle: String? = null,
    navigationIcon: (@Composable () -> Unit)? = null,
    titleBadge: (@Composable () -> Unit)? = null,
    actions: (@Composable RowScope.() -> Unit)? = null,
) {
    val colors = SkeinTheme.colors
    Column(
        modifier = modifier
            .fillMaxWidth()
            .background(colors.headerBg),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .statusBarsPadding()
                .heightIn(min = 56.dp)
                .padding(
                    start = if (navigationIcon != null) 4.dp else 16.dp,
                    end = 16.dp,
                    top = 4.dp,
                    bottom = 4.dp,
                ),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            if (navigationIcon != null) {
                navigationIcon()
            }

            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Text(
                        text = title,
                        color = colors.text,
                        style = if (subtitle != null) {
                            MaterialTheme.typography.titleMedium
                        } else {
                            MaterialTheme.typography.titleLarge
                        },
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                    if (titleBadge != null) {
                        titleBadge()
                    }
                }
                if (!subtitle.isNullOrBlank()) {
                    Text(
                        text = subtitle,
                        color = colors.textMuted,
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }

            if (actions != null) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    content = actions,
                )
            }
        }

        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(1.dp)
                .background(colors.borderSubtle),
        )
    }
}

@Composable
fun SkeinOutlinedCard(
    modifier: Modifier = Modifier,
    containerColor: Color = SkeinTheme.colors.surface,
    borderColor: Color = SkeinTheme.colors.borderSubtle,
    contentSpacing: Dp = 8.dp,
    contentPadding: PaddingValues = PaddingValues(12.dp),
    onClick: (() -> Unit)? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    val shape = RoundedCornerShape(12.dp)
    if (onClick != null) {
        Surface(
            onClick = onClick,
            modifier = modifier,
            shape = shape,
            color = containerColor,
            border = BorderStroke(1.dp, borderColor),
        ) {
            Column(
                modifier = Modifier.padding(contentPadding),
                verticalArrangement = Arrangement.spacedBy(contentSpacing),
                content = content,
            )
        }
    } else {
        Surface(
            modifier = modifier,
            shape = shape,
            color = containerColor,
            border = BorderStroke(1.dp, borderColor),
        ) {
            Column(
                modifier = Modifier.padding(contentPadding),
                verticalArrangement = Arrangement.spacedBy(contentSpacing),
                content = content,
            )
        }
    }
}

@Composable
fun skeinPrimaryButtonColors(
    containerColor: Color = SkeinTheme.colors.accent,
    contentColor: Color = SkeinTheme.colors.accentText,
): ButtonColors {
    val colors = SkeinTheme.colors
    return ButtonDefaults.buttonColors(
        containerColor = containerColor,
        contentColor = contentColor,
        disabledContainerColor = colors.surfaceHover,
        disabledContentColor = colors.textMuted,
    )
}

@Composable
fun skeinOutlinedButtonColors(
    contentColor: Color = SkeinTheme.colors.text,
): ButtonColors {
    val colors = SkeinTheme.colors
    return ButtonDefaults.outlinedButtonColors(
        contentColor = contentColor,
        disabledContainerColor = colors.surfaceHover,
        disabledContentColor = colors.textMuted,
    )
}

@Composable
fun SkeinPill(
    label: String,
    accentColor: Color,
    modifier: Modifier = Modifier,
    monospace: Boolean = false,
) {
    val colors = SkeinTheme.colors
    val fill = lerp(colors.surfaceInset, accentColor, SKEIN_PILL_TINT_ALPHA)
    Surface(
        modifier = modifier,
        shape = CircleShape,
        color = fill,
        border = BorderStroke(0.5.dp, accentColor.copy(alpha = 0.30f)),
    ) {
        Text(
            text = label,
            color = accentColor,
            style = if (monospace) {
                SkeinTypographyTokens.monoSmall
            } else {
                MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.SansSerif)
            },
            fontWeight = FontWeight.Medium,
            maxLines = 1,
            softWrap = false,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.padding(horizontal = 8.dp, vertical = 3.dp),
        )
    }
}

@Composable
fun ZeroTelemetryPill(modifier: Modifier = Modifier) {
    val colors = SkeinTheme.colors
    val accent = colors.badgeSuccess
    val fill = lerp(colors.surfaceInset, accent, SKEIN_PILL_TINT_ALPHA)
    Surface(
        modifier = modifier,
        shape = CircleShape,
        color = fill,
        border = BorderStroke(0.5.dp, accent.copy(alpha = 0.30f)),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 8.dp, vertical = 3.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Icon(
                imageVector = Icons.Outlined.VerifiedUser,
                contentDescription = null,
                tint = accent,
                modifier = Modifier.size(12.dp),
            )
            Text(
                text = stringResource(R.string.zero_telemetry_pill),
                color = accent,
                style = MaterialTheme.typography.labelSmall.copy(fontFamily = FontFamily.SansSerif),
                fontWeight = FontWeight.Medium,
                maxLines = 1,
                softWrap = false,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
fun TransportPill(
    mode: String,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val (label, tint) = when (mode) {
        ProtocolConstants.TRANSPORT_WSS -> stringResource(R.string.transport_wss) to colors.statusInfo
        ProtocolConstants.TRANSPORT_RELAY -> stringResource(R.string.transport_relay) to colors.statusRelay
        ProtocolConstants.TRANSPORT_SSH -> stringResource(R.string.transport_ssh) to colors.accent
        else -> stringResource(R.string.transport_local) to colors.textMuted
    }
    SkeinPill(label = label, accentColor = tint, modifier = modifier)
}

@Composable
fun ConnectionPhaseBadge(
    phase: String,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val (label, dotColor) = when (phase) {
        ProtocolConstants.PHASE_LIVE -> stringResource(R.string.phase_live) to colors.badgeSuccess
        ProtocolConstants.PHASE_SYNCING_SEQ -> stringResource(R.string.phase_syncing_seq) to colors.badgeWarning
        ProtocolConstants.PHASE_CONNECTING_WSS -> stringResource(R.string.phase_connecting_wss) to colors.statusInfo
        ProtocolConstants.PHASE_FALLBACK_RELAY -> stringResource(R.string.phase_fallback_relay) to colors.statusRelay
        ProtocolConstants.PHASE_CONNECTING_SSH -> stringResource(R.string.phase_connecting_ssh) to colors.accent
        ProtocolConstants.PHASE_CONNECTING_LOCAL -> stringResource(R.string.phase_connecting_local) to colors.accent
        else -> stringResource(R.string.phase_disconnected) to colors.textMuted
    }
    Surface(
        modifier = modifier,
        shape = CircleShape,
        color = colors.surfaceInset,
        border = BorderStroke(0.5.dp, colors.borderSubtle),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 8.dp, vertical = 3.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(5.dp),
        ) {
            Box(
                modifier = Modifier
                    .size(7.dp)
                    .clip(CircleShape)
                    .background(dotColor),
            )
            Text(
                text = label,
                color = colors.text,
                style = SkeinTypographyTokens.monoSmall,
                maxLines = 1,
                softWrap = false,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
fun DiffStatsText(
    additions: Int,
    deletions: Int,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    Text(
        text = buildAnnotatedString {
            withStyle(SpanStyle(color = colors.badgeAddition)) {
                append("+$additions")
            }
            append(" ")
            withStyle(SpanStyle(color = colors.badgeDeletion)) {
                append("-$deletions")
            }
        },
        style = SkeinTypographyTokens.monoSmall,
        fontWeight = FontWeight.Medium,
        maxLines = 1,
        softWrap = false,
        modifier = modifier,
    )
}

/**
 * Formats a cryptographic fingerprint (e.g. `sha256:8f43...`) into 4-character monospace groups
 * so users can compare hashes visually without mid-byte word breaks.
 */
fun formatFingerprintGrouped(raw: String): String {
    val trimmed = raw.trim()
    if (trimmed.isEmpty()) return "-"
    val colonIdx = trimmed.indexOf(':')
    val (prefix, body) = if (colonIdx in 1..16) {
        trimmed.substring(0, colonIdx + 1) to trimmed.substring(colonIdx + 1).replace(" ", "")
    } else {
        "" to trimmed.replace(" ", "")
    }
    if (body.length <= 8) return trimmed
    val grouped = body.chunked(4).joinToString(" ")
    return if (prefix.isNotEmpty()) "$prefix $grouped" else grouped
}
