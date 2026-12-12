package io.github.xinghe98.skein.ui.components

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.CallMade
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.rotate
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
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.SpaceTight
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.skeinPressScale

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

    val toPresence = peerPresences[message.toSessionId]
    val toSession = sessions.firstOrNull { it.id == message.toSessionId }
    val toTitle = message.toTitle.trim()
        .ifEmpty { toPresence?.title?.trim().orEmpty() }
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
    val highlightBg = lerp(SkeinTheme.cardBg, colors.accent, 0.24f)
    val subtleBorder = colors.text.copy(alpha = if (colors.isDark) 0.08f else 0.09f)
    val headerInteraction = remember { MutableInteractionSource() }
    val chevronRotation by animateFloatAsState(
        targetValue = if (expanded) 180f else 0f,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "peer-card-chevron",
    )

    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = RoundedCornerShape(18.dp),
        color = SkeinTheme.cardBg,
        border = BorderStroke(
            width = if (searchSnippet != null) 1.dp else 0.5.dp,
            color = if (searchSnippet != null) colors.accent else subtleBorder,
        ),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            // Collapsed single-line header row (44dp+ touch target)
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = 46.dp)
                    .skeinPressScale(headerInteraction, pressedScale = 0.99f)
                    .clickable(
                        interactionSource = headerInteraction,
                        indication = null,
                        role = Role.Button,
                    ) { expanded = !expanded }
                    .padding(horizontal = 14.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
            ) {
                Box(
                    modifier = Modifier
                        .size(width = 3.dp, height = 16.dp)
                        .clip(CircleShape)
                        .background(kindTint.copy(alpha = 0.7f)),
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
                Icon(
                    imageVector = Icons.Outlined.ExpandMore,
                    contentDescription = null,
                    tint = colors.textMuted,
                    modifier = Modifier
                        .size(18.dp)
                        .rotate(chevronRotation),
                )
            }

            if (!expanded && searchSnippet != null) {
                Surface(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(start = 14.dp, end = 14.dp, bottom = 10.dp),
                    shape = RoundedCornerShape(12.dp),
                    color = MaterialTheme.colorScheme.surfaceContainerLowest,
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
                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
                    )
                }
            }

            AnimatedVisibility(
                visible = expanded,
                enter = SkeinMotion.expandEnter(reducedMotion),
                exit = SkeinMotion.collapseExit(reducedMotion),
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(IntrinsicSize.Min)
                        .padding(start = 16.dp, end = 14.dp, bottom = 14.dp),
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    // 2.dp vertical accent rail
                    Box(
                        modifier = Modifier
                            .width(2.dp)
                            .fillMaxHeight()
                            .clip(CircleShape)
                            .background(kindTint.copy(alpha = 0.45f)),
                    )
                    Column(
                        modifier = Modifier.weight(1f),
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
                                shape = RoundedCornerShape(14.dp),
                                color = MaterialTheme.colorScheme.surfaceContainerLowest,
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
                                        style = MaterialTheme.typography.bodyMedium,
                                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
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
                                            shape = CircleShape,
                                            color = SkeinTheme.chipBg,
                                        ) {
                                            Text(
                                                text = artifact,
                                                color = colors.accent,
                                                style = SkeinTypographyTokens.monoSmall,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                                modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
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
                            SkeinCompactSurface(
                                onClick = { if (targetExists) onJumpToSession(jumpTargetId) },
                                enabled = targetExists,
                                shape = CircleShape,
                                color = if (targetExists) SkeinTheme.chipBg else SkeinTheme.chipBg.copy(alpha = 0.5f),
                                contentColor = if (targetExists) colors.accent else colors.textMuted,
                            ) {
                                Row(
                                    modifier = Modifier
                                        .defaultMinSize(minHeight = 32.dp)
                                        .padding(horizontal = 11.dp, vertical = 6.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                                ) {
                                    Icon(
                                        imageVector = Icons.AutoMirrored.Outlined.CallMade,
                                        contentDescription = null,
                                        modifier = Modifier.size(14.dp),
                                    )
                                    Text(
                                        text = skeinString(SkeinStr.peer_jump_to_thread),
                                        style = MaterialTheme.typography.labelMedium,
                                        maxLines = 1,
                                        softWrap = false,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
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

internal fun resolvePeerKindLabelKey(kind: String): String =
    when (kind.trim().lowercase()) {
        ProtocolConstants.PEER_MSG_QUESTION -> SkeinStr.peer_kind_question
        ProtocolConstants.PEER_MSG_ANSWER -> SkeinStr.peer_kind_answer
        ProtocolConstants.PEER_MSG_ALERT -> SkeinStr.peer_kind_alert
        ProtocolConstants.PEER_MSG_HANDOFF -> SkeinStr.peer_kind_handoff
        ProtocolConstants.PEER_MSG_CLAIM -> SkeinStr.peer_kind_claim
        ProtocolConstants.PEER_MSG_SPAWN -> SkeinStr.peer_kind_spawn
        else -> SkeinStr.peer_kind_info
    }

@Composable
private fun peerKindStyle(kind: String): Pair<String, Color> {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val normalized = kind.trim().lowercase()
    val tint = when (normalized) {
        ProtocolConstants.PEER_MSG_QUESTION -> tokens.statusWorking
        ProtocolConstants.PEER_MSG_ANSWER -> tokens.statusDone
        ProtocolConstants.PEER_MSG_ALERT -> tokens.statusApproval
        ProtocolConstants.PEER_MSG_HANDOFF -> tokens.statusPlan
        ProtocolConstants.PEER_MSG_SPAWN -> tokens.statusPlan
        ProtocolConstants.PEER_MSG_CLAIM -> colors.textMuted
        else -> tokens.statusPlan
    }
    return skeinString(resolvePeerKindLabelKey(normalized)) to tint
}
