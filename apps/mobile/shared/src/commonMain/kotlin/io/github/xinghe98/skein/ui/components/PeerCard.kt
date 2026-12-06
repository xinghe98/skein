package io.github.xinghe98.skein.ui.components

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.animation.core.tween
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.CallMade
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.protocol.PeerMessage
import io.github.xinghe98.skein.protocol.PeerPresence
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.ui.theme.ContentMs
import io.github.xinghe98.skein.ui.theme.RadiusCard
import io.github.xinghe98.skein.ui.theme.RadiusMD
import io.github.xinghe98.skein.ui.theme.RadiusSM
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.SpaceTight
import io.github.xinghe98.skein.ui.theme.effectiveDuration
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion

private val INLINE_WHITESPACE_REGEX = Regex("\\s+")

/**
 * Extracts a clean first-line summary from [body], collapsing inline whitespace and truncating
 * at [maxChars] characters with an ellipsis so collapsed peer cards stay single-line.
 */
internal fun summarizePeerBody(body: String, maxChars: Int = 96): String {
    val trimmed = body.trim()
    if (trimmed.isEmpty()) return ""
    val firstLine = trimmed.lineSequence().firstOrNull { it.isNotBlank() } ?: trimmed
    val compact = firstLine.replace(INLINE_WHITESPACE_REGEX, " ").trim()
    if (compact.isEmpty()) return ""
    if (compact.length <= maxChars) return compact
    return compact.take((maxChars - 1).coerceAtLeast(1)).trimEnd() + "…"
}

/**
 * Formats sender provenance as `[harness · branch]` with graceful fallback to presence/session
 * metadata when the peer message omits either field.
 */
internal fun formatPeerSenderTag(
    message: PeerMessage,
    fallbackLabel: String,
    presences: Map<String, PeerPresence> = emptyMap(),
    sessions: List<Session> = emptyList(),
): String {
    val presence = presences[message.fromSessionId]
    val sourceSession = sessions.firstOrNull { it.id == message.fromSessionId }

    val rawHarness = message.fromHarness.trim()
        .ifEmpty { presence?.harness?.trim().orEmpty() }
        .ifEmpty { sourceSession?.harness?.trim().orEmpty() }
    val harnessLabel = if (rawHarness.isNotEmpty()) harnessShortName(rawHarness) else ""

    val branch = message.fromBranch.trim()
        .ifEmpty { presence?.branch?.trim().orEmpty() }
        .ifEmpty { sourceSession?.sourceContext?.branch?.trim().orEmpty() }

    return when {
        harnessLabel.isNotEmpty() && branch.isNotEmpty() -> "[$harnessLabel · $branch]"
        harnessLabel.isNotEmpty() -> "[$harnessLabel]"
        branch.isNotEmpty() -> "[$branch]"
        message.fromTitle.isNotBlank() -> "[${message.fromTitle.trim()}]"
        message.fromSessionId.isNotBlank() -> "[${message.fromSessionId.trim()}]"
        else -> "[$fallbackLabel]"
    }
}

internal fun extractSearchSnippet(
    text: String,
    query: String,
    radius: Int = 36,
): String? {
    val q = query.trim()
    if (q.isEmpty() || text.isBlank()) return null
    val idx = text.indexOf(q, ignoreCase = true)
    if (idx < 0) return null
    val start = (idx - radius).coerceAtLeast(0)
    val end = (idx + q.length + radius).coerceAtMost(text.length)
    val prefix = if (start > 0) "…" else ""
    val suffix = if (end < text.length) "…" else ""
    return prefix + text.substring(start, end).replace(INLINE_WHITESPACE_REGEX, " ").trim() + suffix
}

internal fun buildSearchHighlightedText(
    text: String,
    query: String,
    highlightBg: Color,
    highlightFg: Color,
): AnnotatedString {
    val q = query.trim()
    if (q.isEmpty() || text.isEmpty()) return AnnotatedString(text)
    return buildAnnotatedString {
        append(text)
        var cursor = 0
        while (cursor < text.length) {
            val found = text.indexOf(q, startIndex = cursor, ignoreCase = true)
            if (found < 0) break
            addStyle(
                style = SpanStyle(
                    background = highlightBg,
                    color = highlightFg,
                    fontWeight = FontWeight.SemiBold,
                ),
                start = found,
                end = found + q.length,
            )
            cursor = found + q.length
        }
    }
}

@Composable
fun PeerCard(
    message: PeerMessage,
    currentSessionId: String,
    sessions: List<Session>,
    peerPresences: Map<String, PeerPresence>,
    onJumpToSession: (String) -> Unit,
    modifier: Modifier = Modifier,
    searchQuery: String = "",
    initialExpanded: Boolean = false,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    var expanded by rememberSaveable(message.id, message.deliveredSeq) { mutableStateOf(initialExpanded) }

    val fallbackPeer = skeinString(SkeinStr.peer_sender_fallback)
    val senderTag = formatPeerSenderTag(
        message = message,
        fallbackLabel = fallbackPeer,
        presences = peerPresences,
        sessions = sessions,
    )
    val (kindLabel, kindTint) = peerKindStyle(message.kind)
    val summary = summarizePeerBody(message.body)

    val fromPresence = peerPresences[message.fromSessionId]
    val fromSession = sessions.firstOrNull { it.id == message.fromSessionId }
    val fromTitle = message.fromTitle.trim()
        .ifEmpty { fromPresence?.title?.trim().orEmpty() }
        .ifEmpty { fromSession?.title?.trim().orEmpty() }
        .ifEmpty { message.fromSessionId.ifBlank { fallbackPeer } }

    val toSession = sessions.firstOrNull { it.id == message.toSessionId }
    val toTitle = message.toTitle.trim()
        .ifEmpty { toSession?.title?.trim().orEmpty() }
        .ifEmpty { message.toSessionId.ifBlank { fallbackPeer } }

    val jumpTargetId = when {
        message.fromSessionId.isNotBlank() && message.fromSessionId != currentSessionId -> message.fromSessionId
        message.toSessionId.isNotBlank() && message.toSessionId != currentSessionId -> message.toSessionId
        else -> message.fromSessionId
    }.trim()
    val targetExists = jumpTargetId.isNotEmpty() && sessions.any { it.id == jumpTargetId }

    val searchTextPool = rememberSearchPool(message, senderTag, fromTitle, toTitle)
    val searchSnippet = if (searchQuery.isNotBlank()) {
        extractSearchSnippet(searchTextPool, searchQuery)
    } else {
        null
    }
    val highlightBg = lerp(tokens.trayBg, colors.accent, 0.24f)

    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = RoundedCornerShape(RadiusCard),
        color = tokens.trayBg,
        border = BorderStroke(
            width = 1.dp,
            color = if (searchSnippet != null) colors.accent else tokens.hairlineBorder,
        ),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            // Collapsed single-line header row (44dp+ touch target)
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = 44.dp)
                    .clickable(role = Role.Button) { expanded = !expanded }
                    .padding(horizontal = Space3, vertical = Space2),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
            ) {
                Text(
                    text = if (expanded) "▾" else "▸",
                    color = colors.textMuted,
                    style = SkeinTypographyTokens.monoSmall,
                    fontWeight = FontWeight.SemiBold,
                )
                Text(
                    text = senderTag,
                    color = colors.text,
                    style = SkeinTypographyTokens.monoSmall,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                SkeinPill(
                    label = kindLabel,
                    accentColor = kindTint,
                    monospace = true,
                )
                if (summary.isNotEmpty()) {
                    Text(
                        text = summary,
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodySmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                } else {
                    Spacer(modifier = Modifier.weight(1f))
                }
            }

            if (!expanded && searchSnippet != null) {
                Surface(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(start = Space3, end = Space3, bottom = Space2),
                    shape = RoundedCornerShape(RadiusSM),
                    color = colors.surfaceInset,
                    border = BorderStroke(0.5.dp, colors.accent.copy(alpha = 0.45f)),
                ) {
                    Text(
                        text = buildSearchHighlightedText(
                            text = searchSnippet,
                            query = searchQuery,
                            highlightBg = highlightBg,
                            highlightFg = colors.text,
                        ),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodySmall,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.padding(horizontal = Space2, vertical = Space1),
                    )
                }
            }

            AnimatedVisibility(
                visible = expanded,
                enter = expandVertically(tween(effectiveDuration(ContentMs, reducedMotion))) +
                    fadeIn(tween(effectiveDuration(ContentMs, reducedMotion))),
                exit = shrinkVertically(tween(effectiveDuration(ContentMs, reducedMotion))) +
                    fadeOut(tween(effectiveDuration(ContentMs, reducedMotion))),
            ) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(start = Space3, end = Space3, bottom = Space3),
                    verticalArrangement = Arrangement.spacedBy(Space2),
                ) {
                    // Route line: FromTitle -> ToTitle
                    Text(
                        text = "$fromTitle → $toTitle",
                        color = colors.textMuted,
                        style = SkeinTypographyTokens.monoSmall,
                        fontWeight = FontWeight.Medium,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )

                    if (message.body.isNotBlank()) {
                        Surface(
                            modifier = Modifier.fillMaxWidth(),
                            shape = RoundedCornerShape(RadiusMD),
                            color = colors.surfaceInset,
                            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                        ) {
                            SelectionContainer {
                                Text(
                                    text = if (searchQuery.isNotBlank()) {
                                        buildSearchHighlightedText(
                                            text = message.body.trim(),
                                            query = searchQuery,
                                            highlightBg = highlightBg,
                                            highlightFg = colors.text,
                                        )
                                    } else {
                                        AnnotatedString(message.body.trim())
                                    },
                                    color = colors.text,
                                    style = MaterialTheme.typography.bodySmall,
                                    modifier = Modifier.padding(Space2),
                                )
                            }
                        }
                    }

                    if (message.artifacts.isNotEmpty()) {
                        Column(verticalArrangement = Arrangement.spacedBy(Space1)) {
                            Text(
                                text = skeinString(SkeinStr.peer_artifacts_label),
                                color = colors.textMuted,
                                style = SkeinTypographyTokens.monoSmall,
                            )
                            FlowRow(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                                verticalArrangement = Arrangement.spacedBy(Space1),
                            ) {
                                message.artifacts.forEach { artifact ->
                                    Surface(
                                        shape = RoundedCornerShape(RadiusSM),
                                        color = tokens.cardBg,
                                        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                                    ) {
                                        Text(
                                            text = artifact,
                                            color = colors.accent,
                                            style = SkeinTypographyTokens.monoSmall,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                            modifier = Modifier.padding(horizontal = SpaceTight, vertical = 3.dp),
                                        )
                                    }
                                }
                            }
                        }
                    }

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(Space2),
                    ) {
                        OutlinedButton(
                            onClick = { if (targetExists) onJumpToSession(jumpTargetId) },
                            enabled = targetExists,
                            modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                            shape = RoundedCornerShape(RadiusMD),
                            border = BorderStroke(
                                1.dp,
                                if (targetExists) colors.borderControl else tokens.hairlineBorder,
                            ),
                            contentPadding = PaddingValues(horizontal = Space3, vertical = Space2),
                            colors = skeinOutlinedButtonColors(contentColor = colors.accent),
                        ) {
                            Icon(
                                imageVector = Icons.AutoMirrored.Outlined.CallMade,
                                contentDescription = null,
                                modifier = Modifier.size(15.dp),
                            )
                            Spacer(modifier = Modifier.size(Space1))
                            Text(
                                text = skeinString(SkeinStr.peer_jump_to_thread),
                                style = MaterialTheme.typography.labelMedium,
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }

                        if (!targetExists) {
                            Text(
                                text = skeinString(SkeinStr.peer_jump_target_closed),
                                color = colors.textMuted,
                                style = MaterialTheme.typography.bodySmall,
                                maxLines = 2,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f),
                            )
                        }
                    }
                }
            }
        }
    }
}

private fun rememberSearchPool(
    message: PeerMessage,
    senderTag: String,
    fromTitle: String,
    toTitle: String,
): String = buildString {
    append(senderTag)
    append(' ')
    append(fromTitle)
    append(' ')
    append(toTitle)
    append(' ')
    append(message.body)
    if (message.artifacts.isNotEmpty()) {
        append(' ')
        append(message.artifacts.joinToString(" "))
    }
}

@Composable
private fun peerKindStyle(kind: String): Pair<String, Color> {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    return when (kind.trim().lowercase()) {
        ProtocolConstants.PEER_MSG_QUESTION -> skeinString(SkeinStr.peer_kind_question) to tokens.statusWorking
        ProtocolConstants.PEER_MSG_ANSWER -> skeinString(SkeinStr.peer_kind_answer) to tokens.statusDone
        ProtocolConstants.PEER_MSG_ALERT -> skeinString(SkeinStr.peer_kind_alert) to tokens.statusApproval
        ProtocolConstants.PEER_MSG_HANDOFF -> skeinString(SkeinStr.peer_kind_handoff) to tokens.statusPlan
        ProtocolConstants.PEER_MSG_CLAIM -> skeinString(SkeinStr.peer_kind_claim) to colors.textMuted
        else -> skeinString(SkeinStr.peer_kind_info) to tokens.statusPlan
    }
}
