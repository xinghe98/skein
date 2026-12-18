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
import androidx.compose.material3.ButtonColors
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.protocol.HarnessInfo
import io.github.xinghe98.skein.protocol.HarnessRegistry
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.ui.theme.RadiusMD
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
            .background(colors.background),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .statusBarsPadding()
                .heightIn(min = 60.dp)
                .padding(
                    start = if (navigationIcon != null) 10.dp else 20.dp,
                    end = 16.dp,
                    top = 6.dp,
                    bottom = 6.dp,
                ),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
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
                            MaterialTheme.typography.headlineSmall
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
                        style = MaterialTheme.typography.bodySmall,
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
    }
}

@Composable
fun SkeinOutlinedCard(
    modifier: Modifier = Modifier,
    containerColor: Color = SkeinTheme.cardBg,
    borderColor: Color = SkeinTheme.tokens.hairlineBorder,
    contentSpacing: Dp = 8.dp,
    contentPadding: PaddingValues = PaddingValues(16.dp),
    onClick: (() -> Unit)? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    val shape = RoundedCornerShape(12.dp)
    val stroke = if (borderColor.alpha > 0f) BorderStroke(0.5.dp, borderColor) else null
    if (onClick != null) {
        Surface(
            onClick = onClick,
            modifier = modifier,
            shape = shape,
            color = containerColor,
            border = stroke,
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
            border = stroke,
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
    containerColor: Color = SkeinTheme.tokens.primaryBtnBg,
    contentColor: Color = SkeinTheme.tokens.primaryBtnText,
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
    ) {
        Text(
            text = label,
            color = accentColor,
            style = if (monospace) {
                SkeinTypographyTokens.monoSmall
            } else {
                MaterialTheme.typography.labelMedium
            },
            fontWeight = FontWeight.Medium,
            maxLines = 1,
            softWrap = false,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
        )
    }
}

@Composable
fun TransportPill(
    mode: String,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val (label, tint) = when (mode) {
        ProtocolConstants.TRANSPORT_WSS -> skeinString(SkeinStr.transport_wss) to colors.statusInfo
        ProtocolConstants.TRANSPORT_RELAY -> skeinString(SkeinStr.transport_relay) to colors.statusRelay
        ProtocolConstants.TRANSPORT_SSH -> skeinString(SkeinStr.transport_ssh) to colors.accent
        else -> skeinString(SkeinStr.transport_local) to colors.textMuted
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
        ProtocolConstants.PHASE_LIVE -> skeinString(SkeinStr.phase_live) to colors.badgeSuccess
        ProtocolConstants.PHASE_SYNCING_SEQ -> skeinString(SkeinStr.phase_syncing_seq) to colors.badgeWarning
        ProtocolConstants.PHASE_CONNECTING_WSS -> skeinString(SkeinStr.phase_connecting_wss) to colors.statusInfo
        ProtocolConstants.PHASE_FALLBACK_RELAY -> skeinString(SkeinStr.phase_fallback_relay) to colors.statusRelay
        ProtocolConstants.PHASE_CONNECTING_SSH -> skeinString(SkeinStr.phase_connecting_ssh) to colors.accent
        ProtocolConstants.PHASE_CONNECTING_LOCAL -> skeinString(SkeinStr.phase_connecting_local) to colors.accent
        else -> skeinString(SkeinStr.phase_disconnected) to colors.textMuted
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

internal fun resolveRiskBoundaryStringKey(boundary: String): String =
    when (boundary.trim().lowercase()) {
        ProtocolConstants.BOUNDARY_WORKSPACE_WRITE -> SkeinStr.approval_boundary_workspace_write
        ProtocolConstants.BOUNDARY_SECRETS -> SkeinStr.approval_boundary_secrets
        ProtocolConstants.BOUNDARY_DESTRUCTIVE_GIT -> SkeinStr.approval_boundary_destructive_git
        ProtocolConstants.BOUNDARY_OUTSIDE_WORKSPACE -> SkeinStr.approval_boundary_outside_workspace
        ProtocolConstants.BOUNDARY_NETWORK -> SkeinStr.approval_boundary_network
        ProtocolConstants.BOUNDARY_PEER_WAKE -> SkeinStr.approval_boundary_peer_wake
        ProtocolConstants.BOUNDARY_PEER_SPAWN -> SkeinStr.approval_boundary_peer_spawn
        ProtocolConstants.BOUNDARY_QUESTION -> SkeinStr.approval_boundary_question
        else -> SkeinStr.approval_boundary_command
    }

/**
 * Semantic approval risk-boundary badge covering all protocol risk boundaries with
 * WCAG-verified token colors matching desktop `apps/desktop/internal/gui`.
 */
@Composable
fun RiskBoundaryBadge(
    boundary: String,
    modifier: Modifier = Modifier,
) {
    val tokens = SkeinTheme.tokens
    val normalized = boundary.trim().lowercase()
    val labelRes = resolveRiskBoundaryStringKey(normalized)
    val accentColor = when (normalized) {
        ProtocolConstants.BOUNDARY_WORKSPACE_WRITE -> tokens.statusWorking
        ProtocolConstants.BOUNDARY_SECRETS,
        ProtocolConstants.BOUNDARY_DESTRUCTIVE_GIT,
        -> tokens.statusFailed
        ProtocolConstants.BOUNDARY_QUESTION -> tokens.statusPlan
        else -> tokens.statusApproval
    }
    SkeinPill(
        label = skeinString(labelRes),
        accentColor = accentColor,
        modifier = modifier,
    )
}

/**
 * Compact 2-character project identity monogram stably hashed into [SkeinSurfaceTokens.identityPalette]
 * (strictly decoupled from Status* colors).
 */
@Composable
fun ProjectIdentityBadge(
    name: String,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val palette = SkeinTheme.tokens.identityPalette
    val swatch = if (palette.isNotEmpty()) {
        palette[projectIdentityIndex(name, palette.size)]
    } else {
        colors.textMuted
    }
    val monogram = projectMonogram(name)

    Surface(
        modifier = modifier.size(22.dp),
        shape = RoundedCornerShape(RadiusMD),
        color = colors.surfaceInset,
        border = BorderStroke(1.dp, swatch.copy(alpha = 0.45f)),
    ) {
        Box(contentAlignment = Alignment.Center) {
            Text(
                text = monogram,
                color = swatch,
                style = SkeinTypographyTokens.monoSmall,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                softWrap = false,
            )
        }
    }
}

fun harnessGlyph(harness: String): String =
    when (HarnessRegistry.normalizeKind(harness)) {
        ProtocolConstants.HARNESS_CODEX -> "◈"
        ProtocolConstants.HARNESS_OMP -> "◆"
        ProtocolConstants.HARNESS_OPENCODE -> "◎"
        ProtocolConstants.HARNESS_AGY -> "✦"
        ProtocolConstants.HARNESS_DROID -> "❖"
        else -> "◇"
    }

fun harnessShortName(harness: String, info: HarnessInfo? = null): String =
    HarnessRegistry.shortLabel(harness, info).ifBlank { "Agent" }

@Composable
fun localizedHarnessShortLabel(kind: String, info: HarnessInfo? = null): String =
    when (HarnessRegistry.normalizeKind(kind)) {
        ProtocolConstants.HARNESS_CODEX -> skeinString(SkeinStr.harness_codex)
        ProtocolConstants.HARNESS_OMP -> skeinString(SkeinStr.harness_omp)
        ProtocolConstants.HARNESS_OPENCODE -> skeinString(SkeinStr.harness_opencode)
        ProtocolConstants.HARNESS_AGY -> skeinString(SkeinStr.harness_agy)
        ProtocolConstants.HARNESS_DROID -> skeinString(SkeinStr.harness_droid)
        else -> HarnessRegistry.shortLabel(kind, info).ifBlank { "Agent" }
    }

fun formatCountdownMmSs(remainingSeconds: Long): String {
    val clamped = remainingSeconds.coerceAtLeast(0L)
    val mins = clamped / 60L
    val secs = clamped % 60L
    return "${mins.toString().padStart(2, '0')}:${secs.toString().padStart(2, '0')}"
}

private fun projectIdentityIndex(name: String, paletteSize: Int): Int {
    if (paletteSize <= 0) return 0
    val normalized = name.trim().lowercase()
    var hash = 2166136261L
    for (ch in normalized) {
        hash = hash xor ch.code.toLong()
        hash = (hash * 16777619L) and 0xFFFFFFFFL
    }
    return (hash % paletteSize.toLong()).toInt()
}

private fun projectMonogram(name: String): String {
    val trimmed = name.trim()
    if (trimmed.isEmpty()) return "--"
    val words = trimmed.split(Regex("[\\s/_-]+")).filter { it.isNotBlank() }
    return if (words.size >= 2) {
        "${words[0].first()}${words[1].first()}".uppercase()
    } else {
        trimmed.take(2).uppercase()
    }
}
