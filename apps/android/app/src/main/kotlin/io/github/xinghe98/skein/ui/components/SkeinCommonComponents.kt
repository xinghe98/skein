package io.github.xinghe98.skein.ui.components

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.R
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.ui.theme.SkeinTheme

@Composable
fun SkeinOutlinedCard(
    modifier: Modifier = Modifier,
    containerColor: Color = SkeinTheme.colors.surface,
    borderColor: Color = SkeinTheme.colors.border,
    onClick: (() -> Unit)? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    val shape = RoundedCornerShape(8.dp)
    if (onClick != null) {
        Surface(
            onClick = onClick,
            modifier = modifier,
            shape = shape,
            color = containerColor,
            border = BorderStroke(1.dp, borderColor),
        ) {
            Column(
                modifier = Modifier.padding(12.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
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
                modifier = Modifier.padding(12.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
                content = content,
            )
        }
    }
}

@Composable
fun SkeinPill(
    label: String,
    accentColor: Color,
    modifier: Modifier = Modifier,
    monospace: Boolean = false,
) {
    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(6.dp),
        color = accentColor.copy(alpha = 0.14f),
        border = BorderStroke(1.dp, accentColor.copy(alpha = 0.45f)),
    ) {
        Text(
            text = label,
            color = accentColor,
            fontFamily = if (monospace) FontFamily.Monospace else FontFamily.SansSerif,
            fontWeight = FontWeight.Medium,
            fontSize = 11.sp,
            modifier = Modifier.padding(horizontal = 7.dp, vertical = 3.dp),
        )
    }
}

@Composable
fun ZeroTelemetryPill(modifier: Modifier = Modifier) {
    SkeinPill(
        label = stringResource(R.string.zero_telemetry_pill),
        accentColor = SkeinTheme.colors.badgeSuccess,
        modifier = modifier,
        monospace = true,
    )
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
        shape = RoundedCornerShape(6.dp),
        color = colors.headerBg,
        border = BorderStroke(1.dp, colors.border),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 7.dp, vertical = 3.dp),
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
                fontFamily = FontFamily.Monospace,
                fontSize = 11.sp,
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
        fontFamily = FontFamily.Monospace,
        fontWeight = FontWeight.Medium,
        fontSize = 11.sp,
        modifier = modifier,
    )
}
