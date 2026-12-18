package io.github.xinghe98.skein.ui.components

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.Animatable
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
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
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.PeerMessage
import io.github.xinghe98.skein.protocol.PeerPresence
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.ui.theme.SkeinChatTypography
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.SpaceTight
import io.github.xinghe98.skein.ui.theme.mixOklab
import io.github.xinghe98.skein.ui.theme.peerRelayStitchColor
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.skeinPressScale
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlin.math.PI
import kotlin.math.sin
import kotlin.time.TimeSource

private val INLINE_WHITESPACE_REGEX = Regex("\\s+")
private const val PEER_MESSAGE_OPEN_PREFIX = "<skein_peer_message"
private const val PEER_MESSAGE_CLOSE_TAG = "</skein_peer_message>"
private const val PEER_OVERLAP_PREFIX = "[skein peer overlap]"
private const val DEFAULT_PEER_SUMMARY_MAX_CHARS = 96
private const val DEFAULT_PEER_REPLY_PREVIEW_MAX = 72

enum class PeerDirection {
    INCOMING,
    OUTGOING,
    BROADCAST_IN,
    BROADCAST_OUT,
}

data class PeerTurnTrigger(
    val messageId: String = "",
    val fromSessionId: String = "",
    val fromTitle: String = "",
    val fromHarness: String = "",
    val fromBranch: String = "",
    val kind: String = ProtocolConstants.PEER_MSG_INFO,
    val replyToId: String = "",
    val body: String = "",
    val artifacts: List<String> = emptyList(),
    val hopDepth: Int = 0,
    val steered: Boolean = false,
    val overlapNotice: Boolean = false,
)

data class PeerCounterpart(
    val direction: PeerDirection,
    val sessionId: String = "",
    val title: String = "",
    val harness: String = "",
    val branch: String = "",
)

data class PeerReplyContext(
    val messageId: String,
    val senderSessionId: String,
    val senderTag: String,
    val preview: String,
)

private data class EnrichedPeerParticipant(
    val sessionId: String,
    val title: String,
    val harness: String,
    val branch: String,
)

private data class ParsedOpenTag(
    val attrs: Map<String, String>,
    val innerStart: Int,
    val selfClosing: Boolean,
)

private fun isAsciiSpace(ch: Char): Boolean =
    ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r'

private fun isValidPeerMessageKind(kind: String): Boolean =
    when (kind) {
        ProtocolConstants.PEER_MSG_INFO,
        ProtocolConstants.PEER_MSG_QUESTION,
        ProtocolConstants.PEER_MSG_ANSWER,
        ProtocolConstants.PEER_MSG_ALERT,
        ProtocolConstants.PEER_MSG_HANDOFF,
        ProtocolConstants.PEER_MSG_CLAIM,
        -> true
        else -> false
    }

private fun unescapeXmlEntities(raw: String): String {
    if ('&' !in raw) return raw
    val out = StringBuilder(raw.length)
    var i = 0
    while (i < raw.length) {
        if (raw[i] == '&') {
            when {
                raw.startsWith("&quot;", i) -> {
                    out.append('"')
                    i += 6
                    continue
                }
                raw.startsWith("&apos;", i) -> {
                    out.append('\'')
                    i += 6
                    continue
                }
                raw.startsWith("&lt;", i) -> {
                    out.append('<')
                    i += 4
                    continue
                }
                raw.startsWith("&gt;", i) -> {
                    out.append('>')
                    i += 4
                    continue
                }
                raw.startsWith("&amp;", i) -> {
                    out.append('&')
                    i += 5
                    continue
                }
            }
        }
        out.append(raw[i])
        i++
    }
    return out.toString()
}

private fun decodePeerAttrValue(rawQuoted: String, quote: Char): String {
    if (rawQuoted.length < 2) return ""
    val inner = rawQuoted.substring(1, rawQuoted.length - 1)
    if ('\\' !in inner) return unescapeXmlEntities(inner)
    val sb = StringBuilder(inner.length)
    var i = 0
    while (i < inner.length) {
        if (inner[i] == '\\' && i + 1 < inner.length) {
            when (val next = inner[i + 1]) {
                quote, '\\' -> {
                    sb.append(next)
                    i += 2
                    continue
                }
                'n' -> {
                    sb.append('\n')
                    i += 2
                    continue
                }
                't' -> {
                    sb.append('\t')
                    i += 2
                    continue
                }
                'r' -> {
                    sb.append('\r')
                    i += 2
                    continue
                }
                'u' -> {
                    if (quote == '"' && i + 5 < inner.length) {
                        val hex = inner.substring(i + 2, i + 6).toIntOrNull(16)
                        if (hex != null) {
                            sb.append(hex.toChar())
                            i += 6
                            continue
                        }
                    }
                }
            }
        }
        sb.append(inner[i])
        i++
    }
    return unescapeXmlEntities(sb.toString())
}

private fun parsePeerMessageOpenTag(s: String): ParsedOpenTag? {
    var i = PEER_MESSAGE_OPEN_PREFIX.length
    if (i >= s.length) return null
    val boundary = s[i]
    val startsSelfClose = boundary == '/' && i + 1 < s.length && s[i + 1] == '>'
    if (!isAsciiSpace(boundary) && boundary != '>' && !startsSelfClose) {
        return null
    }

    val attrs = LinkedHashMap<String, String>()
    while (i < s.length) {
        while (i < s.length && isAsciiSpace(s[i])) i++
        if (i >= s.length) return null
        if (s[i] == '>') {
            return ParsedOpenTag(attrs = attrs, innerStart = i + 1, selfClosing = false)
        }
        if (s[i] == '/' && i + 1 < s.length && s[i + 1] == '>') {
            return ParsedOpenTag(attrs = attrs, innerStart = i + 2, selfClosing = true)
        }

        val keyStart = i
        while (i < s.length && !isAsciiSpace(s[i]) && s[i] != '=' && s[i] != '>' && s[i] != '/') {
            i++
        }
        val key = s.substring(keyStart, i).trim().lowercase()
        if (key.isEmpty()) return null

        while (i < s.length && isAsciiSpace(s[i])) i++
        if (i >= s.length || s[i] != '=') return null
        i++ // skip '='
        while (i < s.length && isAsciiSpace(s[i])) i++
        if (i >= s.length) return null

        val value = if (s[i] == '"' || s[i] == '\'') {
            val quote = s[i]
            val valStart = i
            i++
            var closed = false
            while (i < s.length) {
                if (s[i] == '\\' && i + 1 < s.length) {
                    i += 2
                    continue
                }
                if (s[i] == quote) {
                    closed = true
                    i++
                    break
                }
                i++
            }
            if (!closed) return null
            decodePeerAttrValue(s.substring(valStart, i), quote)
        } else {
            val valStart = i
            while (i < s.length && !isAsciiSpace(s[i]) && s[i] != '>') {
                i++
            }
            unescapeXmlEntities(s.substring(valStart, i))
        }
        attrs[key] = value
    }
    return null
}

private fun cutLastTagBlock(s: String, tag: String): Pair<String, String>? {
    val closeTag = "</$tag>"
    val closeIdx = s.lastIndexOf(closeTag)
    if (closeIdx < 0) return null
    val openTag = "<$tag>"
    val openIdx = s.substring(0, closeIdx).lastIndexOf(openTag)
    if (openIdx < 0) return null

    val inner = s.substring(openIdx + openTag.length, closeIdx)
    var before = s.substring(0, openIdx)
    var after = s.substring(closeIdx + closeTag.length)

    when {
        before.endsWith("\r\n") && (after.isEmpty() || after.startsWith("\n") || after.startsWith("\r\n")) -> {
            before = before.dropLast(2)
        }
        before.endsWith("\n") && (after.isEmpty() || after.startsWith("\n") || after.startsWith("\r\n")) -> {
            before = before.dropLast(1)
        }
        before.isEmpty() && after.startsWith("\r\n") -> {
            after = after.drop(2)
        }
        before.isEmpty() && after.startsWith("\n") -> {
            after = after.drop(1)
        }
    }
    return inner to (before + after)
}

private fun parsePeerArtifactsList(raw: String): List<String> {
    if (raw.isBlank()) return emptyList()
    return raw.split(',').mapNotNull { part -> part.trim().takeIf { it.isNotEmpty() } }
}

/**
 * Parses a peer-woken or peer-steered turn prompt (`<skein_peer_message ...>...</skein_peer_message>`
 * or `[skein peer overlap] ...`), mirroring Go `client.ParsePeerTurnPrompt`.
 * Returns `null` for normal human prompts and malformed inputs.
 */
internal fun parsePeerTurnPrompt(content: String, steered: Boolean = false): PeerTurnTrigger? {
    val trimmed = content.trim()
    if (trimmed.isEmpty()) return null

    if (trimmed.startsWith(PEER_OVERLAP_PREFIX)) {
        val rest = trimmed.substring(PEER_OVERLAP_PREFIX.length)
        if (rest.isEmpty() || isAsciiSpace(rest[0])) {
            return PeerTurnTrigger(
                kind = ProtocolConstants.PEER_MSG_ALERT,
                body = rest.trim(),
                steered = steered,
                overlapNotice = true,
            )
        }
    }

    if (!trimmed.startsWith(PEER_MESSAGE_OPEN_PREFIX)) return null
    val parsedTag = parsePeerMessageOpenTag(trimmed) ?: return null

    val inner = if (parsedTag.selfClosing) {
        if (parsedTag.innerStart != trimmed.length) return null
        ""
    } else {
        if (!trimmed.endsWith(PEER_MESSAGE_CLOSE_TAG)) return null
        val closeStart = trimmed.length - PEER_MESSAGE_CLOSE_TAG.length
        if (closeStart < parsedTag.innerStart) return null
        trimmed.substring(parsedTag.innerStart, closeStart)
    }

    var body = inner
    cutLastTagBlock(body, "reply_hint")?.let { (_, rest) ->
        body = rest
    }
    var artifacts = emptyList<String>()
    cutLastTagBlock(body, "artifacts")?.let { (rawArtifacts, rest) ->
        body = rest
        artifacts = parsePeerArtifactsList(rawArtifacts)
    }
    body = body.trim()

    val rawKind = parsedTag.attrs["kind"]?.trim().orEmpty()
    val kind = if (isValidPeerMessageKind(rawKind)) rawKind else ProtocolConstants.PEER_MSG_INFO
    val hopDepth = parsedTag.attrs["hop_depth"]?.trim()?.toIntOrNull()?.takeIf { it > 0 } ?: 0

    return PeerTurnTrigger(
        messageId = parsedTag.attrs["id"]?.trim().orEmpty(),
        fromSessionId = parsedTag.attrs["from"]?.trim().orEmpty(),
        fromTitle = parsedTag.attrs["from_title"]?.trim().orEmpty(),
        fromHarness = parsedTag.attrs["from_harness"]?.trim().orEmpty(),
        fromBranch = parsedTag.attrs["from_branch"]?.trim().orEmpty(),
        kind = kind,
        replyToId = parsedTag.attrs["reply_to"]?.trim().orEmpty(),
        body = body,
        artifacts = artifacts,
        hopDepth = hopDepth,
        steered = steered,
        overlapNotice = false,
    )
}

internal fun enrichTriggerFromPeerMessage(
    trigger: PeerTurnTrigger,
    peerMessage: PeerMessage,
): PeerTurnTrigger = trigger.copy(
    fromSessionId = trigger.fromSessionId.ifBlank { peerMessage.fromSessionId.trim() },
    fromTitle = trigger.fromTitle.ifBlank { peerMessage.fromTitle.trim() },
    fromHarness = trigger.fromHarness.ifBlank { peerMessage.fromHarness.trim() },
    fromBranch = trigger.fromBranch.ifBlank { peerMessage.fromBranch.trim() },
    kind = if (isValidPeerMessageKind(trigger.kind.trim())) {
        trigger.kind.trim()
    } else if (isValidPeerMessageKind(peerMessage.kind.trim())) {
        peerMessage.kind.trim()
    } else {
        ProtocolConstants.PEER_MSG_INFO
    },
    replyToId = trigger.replyToId.ifBlank { peerMessage.replyToId.trim() },
    body = trigger.body.ifBlank { peerMessage.body.trim() },
    artifacts = trigger.artifacts.ifEmpty { peerMessage.artifacts.toList() },
    hopDepth = if (trigger.hopDepth > 0) trigger.hopDepth else peerMessage.hopDepth,
)

internal fun resolvePeerDirection(currentSessionId: String, message: PeerMessage): PeerDirection {
    val cur = currentSessionId.trim()
    val from = message.fromSessionId.trim()
    val to = message.toSessionId.trim()
    if (to.isEmpty()) {
        return if (cur.isNotEmpty() && from == cur) {
            PeerDirection.BROADCAST_OUT
        } else {
            PeerDirection.BROADCAST_IN
        }
    }
    if (cur.isNotEmpty() && from == cur && to != cur) {
        return PeerDirection.OUTGOING
    }
    return PeerDirection.INCOMING
}

private fun enrichPeerParticipant(
    rawSessionId: String,
    rawTitle: String,
    rawHarness: String,
    rawBranch: String,
    presences: Map<String, PeerPresence>,
    sessions: List<Session>,
): EnrichedPeerParticipant {
    val sid = rawSessionId.trim()
    var title = rawTitle.trim()
    var harness = rawHarness.trim()
    var branch = rawBranch.trim()

    if (sid.isNotEmpty()) {
        presences[sid]?.let { pres ->
            if (harness.isEmpty()) harness = pres.harness.trim()
            if (branch.isEmpty()) branch = pres.branch.trim()
            if (title.isEmpty()) title = pres.title.trim()
        }
        sessions.firstOrNull { it.id == sid }?.let { sess ->
            if (harness.isEmpty()) harness = sess.harness.trim()
            if (branch.isEmpty()) branch = sess.sourceContext?.branch?.trim().orEmpty()
            if (title.isEmpty()) title = sess.title.trim()
        }
    }
    return EnrichedPeerParticipant(
        sessionId = sid,
        title = title,
        harness = harness,
        branch = branch,
    )
}

private fun formatPeerIdentityTag(
    harness: String,
    branch: String,
    title: String,
    sessionId: String,
    fallbackLabel: String,
): String {
    val rawHarness = harness.trim()
    val harnessLabel = if (rawHarness.isNotEmpty()) harnessShortName(rawHarness) else ""
    val cleanBranch = branch.trim()
    val cleanTitle = title.trim()
    val cleanId = sessionId.trim()
    val cleanFallback = fallbackLabel.trim()
    return when {
        harnessLabel.isNotEmpty() && cleanBranch.isNotEmpty() -> "[$harnessLabel · $cleanBranch]"
        harnessLabel.isNotEmpty() -> "[$harnessLabel]"
        cleanBranch.isNotEmpty() -> "[$cleanBranch]"
        cleanTitle.isNotEmpty() -> "[$cleanTitle]"
        cleanId.isNotEmpty() -> "[$cleanId]"
        cleanFallback.isNotEmpty() -> "[$cleanFallback]"
        else -> ""
    }
}

internal fun resolvePeerCounterpart(
    currentSessionId: String,
    message: PeerMessage,
    presences: Map<String, PeerPresence> = emptyMap(),
    sessions: List<Session> = emptyList(),
): PeerCounterpart {
    val direction = resolvePeerDirection(currentSessionId, message)
    val enriched = if (direction == PeerDirection.OUTGOING) {
        enrichPeerParticipant(
            rawSessionId = message.toSessionId,
            rawTitle = message.toTitle,
            rawHarness = "",
            rawBranch = "",
            presences = presences,
            sessions = sessions,
        )
    } else {
        enrichPeerParticipant(
            rawSessionId = message.fromSessionId,
            rawTitle = message.fromTitle,
            rawHarness = message.fromHarness,
            rawBranch = message.fromBranch,
            presences = presences,
            sessions = sessions,
        )
    }
    return PeerCounterpart(
        direction = direction,
        sessionId = enriched.sessionId,
        title = enriched.title,
        harness = enriched.harness,
        branch = enriched.branch,
    )
}

internal fun resolvePeerReplyContext(
    message: PeerMessage,
    allPeerMessages: List<PeerMessage>,
    fallbackLabel: String = "",
    presences: Map<String, PeerPresence> = emptyMap(),
    sessions: List<Session> = emptyList(),
): PeerReplyContext? {
    val replyToId = message.replyToId.trim()
    if (replyToId.isEmpty() || allPeerMessages.isEmpty()) return null
    val parent = allPeerMessages.firstOrNull { it.id.trim() == replyToId } ?: return null
    val enriched = enrichPeerParticipant(
        rawSessionId = parent.fromSessionId,
        rawTitle = parent.fromTitle,
        rawHarness = parent.fromHarness,
        rawBranch = parent.fromBranch,
        presences = presences,
        sessions = sessions,
    )
    return PeerReplyContext(
        messageId = replyToId,
        senderSessionId = enriched.sessionId,
        senderTag = formatPeerIdentityTag(
            harness = enriched.harness,
            branch = enriched.branch,
            title = enriched.title,
            sessionId = enriched.sessionId,
            fallbackLabel = fallbackLabel,
        ),
        preview = summarizePeerBody(parent.body, DEFAULT_PEER_REPLY_PREVIEW_MAX),
    )
}

internal fun formatPeerTriggerTag(
    trigger: PeerTurnTrigger,
    fallbackLabel: String,
    presences: Map<String, PeerPresence> = emptyMap(),
    sessions: List<Session> = emptyList(),
): String {
    val enriched = enrichPeerParticipant(
        rawSessionId = trigger.fromSessionId,
        rawTitle = trigger.fromTitle,
        rawHarness = trigger.fromHarness,
        rawBranch = trigger.fromBranch,
        presences = presences,
        sessions = sessions,
    )
    return formatPeerIdentityTag(
        harness = enriched.harness,
        branch = enriched.branch,
        title = enriched.title,
        sessionId = enriched.sessionId,
        fallbackLabel = fallbackLabel,
    )
}

internal fun synthesizePeerMessageFromTrigger(
    sessionId: String,
    msg: TimelineMessage,
    trigger: PeerTurnTrigger,
): PeerMessage {
    val sid = sessionId.trim()
    val msgId = msg.id.trim()
    val id = trigger.messageId.trim().ifEmpty {
        val prefix = if (trigger.overlapNotice) "overlap" else "peer-turn"
        if (msgId.isNotEmpty()) "$prefix-$msgId" else "$prefix-$sid-${msg.seq}"
    }
    val kind = when {
        isValidPeerMessageKind(trigger.kind.trim()) -> trigger.kind.trim()
        trigger.overlapNotice -> ProtocolConstants.PEER_MSG_ALERT
        else -> ProtocolConstants.PEER_MSG_INFO
    }
    return PeerMessage(
        id = id,
        fromSessionId = trigger.fromSessionId.trim(),
        fromTitle = trigger.fromTitle.trim(),
        fromHarness = trigger.fromHarness.trim(),
        fromBranch = trigger.fromBranch.trim(),
        toSessionId = sid,
        kind = kind,
        replyToId = trigger.replyToId.trim(),
        body = trigger.body,
        artifacts = trigger.artifacts.toList(),
        hopDepth = trigger.hopDepth,
        deliveredSeq = msg.seq,
        createdAt = msg.timestamp,
    )
}

/**
 * Extracts a clean first-line summary from [body], collapsing inline whitespace and truncating
 * at [maxChars] characters with an ellipsis so collapsed peer cards stay single-line.
 */
internal fun summarizePeerBody(body: String, maxChars: Int = DEFAULT_PEER_SUMMARY_MAX_CHARS): String {
    val limit = if (maxChars > 0) maxChars else DEFAULT_PEER_SUMMARY_MAX_CHARS
    val trimmed = body.trim()
    if (trimmed.isEmpty()) return ""
    val firstLine = trimmed.lineSequence().firstOrNull { it.isNotBlank() } ?: trimmed
    val compact = firstLine.replace(INLINE_WHITESPACE_REGEX, " ").trim()
    if (compact.isEmpty()) return ""
    if (compact.length <= limit) return compact
    if (limit == 1) return "…"
    return compact.take((limit - 1).coerceAtLeast(1)).trimEnd() + "…"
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
    val enriched = enrichPeerParticipant(
        rawSessionId = message.fromSessionId,
        rawTitle = message.fromTitle,
        rawHarness = message.fromHarness,
        rawBranch = message.fromBranch,
        presences = presences,
        sessions = sessions,
    )
    return formatPeerIdentityTag(
        harness = enriched.harness,
        branch = enriched.branch,
        title = enriched.title,
        sessionId = enriched.sessionId,
        fallbackLabel = fallbackLabel,
    )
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
    wokeTurn: Boolean = false,
    steeredTurn: Boolean = false,
    replyToSender: String = "",
    replyToPreview: String = "",
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
    onLinkClick: (MarkdownLinkTarget) -> Unit = {},
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    imageCacheScopeKey: String = "",
    coupledBelow: Boolean = false,
    coupledLive: Boolean = false,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    var expanded by rememberSaveable(message.id, message.deliveredSeq) { mutableStateOf(initialExpanded) }

    val fallbackPeer = skeinString(SkeinStr.peer_sender_fallback)
    val broadcastLabel = skeinString(SkeinStr.peer_card_broadcast)
    val counterpart = resolvePeerCounterpart(
        currentSessionId = currentSessionId,
        message = message,
        presences = peerPresences,
        sessions = sessions,
    )
    val direction = counterpart.direction
    val isOutgoing = direction == PeerDirection.OUTGOING || direction == PeerDirection.BROADCAST_OUT
    val directionGlyph = when (direction) {
        PeerDirection.INCOMING -> "←"
        PeerDirection.OUTGOING -> "→"
        PeerDirection.BROADCAST_IN, PeerDirection.BROADCAST_OUT -> "⇄"
    }
    val showCounterpartLogo = direction != PeerDirection.BROADCAST_OUT && counterpart.harness.isNotBlank()
    val counterpartTag = when (direction) {
        PeerDirection.BROADCAST_OUT -> "[$broadcastLabel]"
        else -> formatPeerIdentityTag(
            harness = counterpart.harness,
            branch = counterpart.branch,
            title = counterpart.title,
            sessionId = counterpart.sessionId,
            fallbackLabel = fallbackPeer,
        )
    }
    val (kindLabel, kindTint) = peerKindStyle(message.kind)
    val summary = summarizePeerBody(message.body)
    val hasReplyRef = replyToPreview.isNotBlank() || message.replyToId.isNotBlank()
    val microCue = buildString {
        if (hasReplyRef) append("↩")
        when {
            wokeTurn -> {
                if (isNotEmpty()) append(' ')
                append("· ")
                append(skeinString(SkeinStr.peer_card_woke_badge))
            }
            steeredTurn -> {
                if (isNotEmpty()) append(' ')
                append("· ")
                append(skeinString(SkeinStr.peer_card_steered_badge))
            }
        }
    }

    val fromParticipant = enrichPeerParticipant(
        rawSessionId = message.fromSessionId,
        rawTitle = message.fromTitle,
        rawHarness = message.fromHarness,
        rawBranch = message.fromBranch,
        presences = peerPresences,
        sessions = sessions,
    )
    val fromTitle = fromParticipant.title
        .ifEmpty { fromParticipant.sessionId.ifBlank { fallbackPeer } }

    val isBroadcast = message.toSessionId.isBlank()
    val toParticipant = if (isBroadcast) {
        null
    } else {
        enrichPeerParticipant(
            rawSessionId = message.toSessionId,
            rawTitle = message.toTitle,
            rawHarness = "",
            rawBranch = "",
            presences = peerPresences,
            sessions = sessions,
        )
    }
    val routeDestLabel = if (isBroadcast) {
        broadcastLabel
    } else {
        toParticipant!!.title.ifEmpty { toParticipant.sessionId.ifBlank { fallbackPeer } }
    }

    val jumpTargetId = when {
        message.fromSessionId.isNotBlank() && message.fromSessionId != currentSessionId -> message.fromSessionId
        message.toSessionId.isNotBlank() && message.toSessionId != currentSessionId -> message.toSessionId
        else -> ""
    }.trim()
    val showJumpRow = jumpTargetId.isNotEmpty() && jumpTargetId != currentSessionId.trim()
    val targetExists = showJumpRow && sessions.any { it.id == jumpTargetId }

    val searchTextPool = rememberSearchPool(
        message = message,
        counterpartTag = counterpartTag,
        fromTitle = fromTitle,
        toTitle = routeDestLabel,
        replyToSender = replyToSender,
        replyToPreview = replyToPreview,
    )
    val searchSnippet = if (searchQuery.isNotBlank()) {
        extractSearchSnippet(searchTextPool, searchQuery)
    } else {
        null
    }
    val highlightBg = lerp(tokens.cardBg, colors.accent, 0.24f)

    // Selvedge & Shuttle gutter colors & live relay phase driver (read ONLY in drawBehind -> 0 recompositions/frame).
    val selvedgeMark = resolvePeerSelvedgeMark(direction, message.kind, steeredTurn)
    val threadRest = mixOklab(kindTint, colors.textMuted, 0.35f).copy(alpha = if (isOutgoing) 0.40f else 0.55f)
    val threadLive = peerRelayStitchColor(kindTint, colors)
    val selvedgeSpec = PeerSelvedgeSpec(
        mark = selvedgeMark,
        knot = kindTint,
        ring = kindTint.copy(alpha = 0.85f),
        thread = threadRest,
        live = threadLive,
        snag = tokens.statusApproval.copy(alpha = 0.90f),
        expanded = expanded,
        coupled = coupledBelow,
        relayLive = coupledLive,
        hopKnots = peerHopKnots(message.hopDepth),
        strokeDp = tokens.glyphStroke * 0.9f,
    )
    val relayPhase = remember { mutableFloatStateOf(0f) }
    LaunchedEffect(coupledLive, reducedMotion) {
        if (!coupledLive || reducedMotion) {
            relayPhase.floatValue = 0f
            return@LaunchedEffect
        }
        val start = TimeSource.Monotonic.markNow()
        while (isActive) {
            val elapsedSec = start.elapsedNow().inWholeMilliseconds / 1000.0
            relayPhase.floatValue = ((elapsedSec / SkeinMotion.PeerRelayStitchPeriodSec) % 1.0).toFloat()
            delay(SkeinMotion.ThinkingFrameIntervalMs)
        }
    }

    val settleSweepAnim = remember(message.id) { Animatable(0f) }
    var prevCoupledLive by remember(message.id) { mutableStateOf(coupledLive) }
    LaunchedEffect(coupledLive, reducedMotion) {
        val transitionedToSettled = prevCoupledLive && !coupledLive && coupledBelow
        prevCoupledLive = coupledLive
        if (transitionedToSettled && !reducedMotion) {
            settleSweepAnim.snapTo(0f)
            settleSweepAnim.animateTo(1f, SkeinMotion.shuttleSweepSpec(reducedMotion))
            settleSweepAnim.snapTo(0f)
        } else {
            settleSweepAnim.snapTo(0f)
        }
    }

    val shuttleAnim = remember(message.id) { Animatable(if (expanded || reducedMotion) 1f else 0f) }
    LaunchedEffect(expanded, reducedMotion) {
        when {
            !expanded -> shuttleAnim.snapTo(0f)
            reducedMotion -> shuttleAnim.snapTo(1f)
            else -> if (shuttleAnim.value < 1f) {
                shuttleAnim.animateTo(1f, SkeinMotion.shuttleSweepSpec(reducedMotion))
            }
        }
    }

    val headerInteraction = remember { MutableInteractionSource() }
    val isHeaderPressed by headerInteraction.collectIsPressedAsState()
    val headerA11yLabel = skeinString(
        if (expanded) SkeinStr.peer_card_collapse_label else SkeinStr.peer_card_expand_label,
        counterpartTag,
    )
    val chevronRotation = SkeinMotion.rememberChevronRotation(
        expanded = expanded,
        label = "peer-card-chevron",
    )

    val targetCapsuleBg = when {
        isHeaderPressed -> colors.surfaceHover
        expanded -> tokens.trayBg
        else -> Color.Transparent
    }
    val capsuleBg by animateColorAsState(
        targetValue = targetCapsuleBg,
        animationSpec = SkeinMotion.microEffectsSpec(reducedMotion),
        label = "peer-capsule-bg",
    )
    val capsuleModifier = when {
        isHeaderPressed -> Modifier
            .background(capsuleBg, CircleShape)
            .border(1.dp, colors.accent.copy(alpha = 0.45f), CircleShape)
        expanded -> Modifier
            .background(capsuleBg, CircleShape)
            .border(1.dp, tokens.hairlineBorder, CircleShape)
        searchSnippet != null -> Modifier
            .background(capsuleBg, CircleShape)
            .border(1.dp, colors.accent, CircleShape)
        else -> Modifier
            .background(capsuleBg, CircleShape)
            .peerBastingBorder(colors.textMuted.copy(alpha = 0.50f))
    }

    val hopDepthText = if (message.hopDepth >= 2) {
        skeinString(SkeinStr.peer_card_hop_depth, message.hopDepth.toString())
    } else {
        ""
    }
    val clockTimeText = formatPeerClockTime(message.createdAt)
    val footerMeta = listOf(hopDepthText, clockTimeText).filter { it.isNotEmpty() }.joinToString(" · ")

    Column(
        modifier = modifier
            .fillMaxWidth()
            .drawBehind {
                val phase = if (coupledLive && !reducedMotion) relayPhase.floatValue else 0f
                val haloAlpha = when {
                    !coupledLive -> 0f
                    reducedMotion -> 0.20f
                    else -> 0.16f + 0.10f * (0.5f + 0.5f * sin(2f * PI.toFloat() * phase))
                }
                drawPeerSelvedge(
                    spec = selvedgeSpec,
                    relayPhase = phase,
                    haloAlpha = haloAlpha,
                    settleSweep = if (reducedMotion) 0f else settleSweepAnim.value,
                )
            }
            .padding(start = 28.dp),
        verticalArrangement = Arrangement.spacedBy(Space1),
    ) {
        // Collapsed/opened capsule header row (48.dp minimum touch target)
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 48.dp)
                .skeinPressScale(headerInteraction, pressedScale = 0.99f)
                .then(capsuleModifier)
                .clip(CircleShape)
                .semantics {
                    contentDescription = headerA11yLabel
                    role = Role.Button
                }
                .clickable(
                    interactionSource = headerInteraction,
                    indication = null,
                    role = Role.Button,
                ) { expanded = !expanded }
                .padding(horizontal = 12.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(SpaceTight),
        ) {
            Text(
                text = directionGlyph,
                color = colors.textMuted,
                style = SkeinTypographyTokens.monoSmall,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                softWrap = false,
            )
            if (showCounterpartLogo) {
                BrandLogo(
                    brand = resolveHarnessBrand(counterpart.harness),
                    size = 14.dp,
                )
            }
            Text(
                text = counterpartTag,
                color = colors.text,
                style = SkeinTypographyTokens.monoSmall,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.widthIn(max = 160.dp),
            )
            SkeinPill(
                label = kindLabel,
                accentColor = kindTint,
                monospace = true,
            )
            if (microCue.isNotEmpty()) {
                Text(
                    text = microCue,
                    color = colors.textMuted,
                    style = SkeinTypographyTokens.monoSmall,
                    maxLines = 1,
                    softWrap = false,
                )
            }
            if (hopDepthText.isNotEmpty()) {
                Text(
                    text = "· $hopDepthText",
                    color = colors.textMuted,
                    style = SkeinTypographyTokens.monoSmall,
                    maxLines = 1,
                    softWrap = false,
                )
            }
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
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(12.dp),
                color = tokens.trayBg,
                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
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
            Surface(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(14.dp),
                color = tokens.cardBg,
                border = BorderStroke(1.dp, tokens.hairlineBorder),
            ) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 12.dp, vertical = 10.dp),
                    verticalArrangement = Arrangement.spacedBy(Space2),
                ) {
                    // Route header: [FromLogo] FromTitle [FromBranch] ──◆──› [ToLogo] ToTitle/All peers [ToBranch]
                    val routeA11yLabel = skeinString(SkeinStr.peer_card_route_label, fromTitle, routeDestLabel)
                    FlowRow(
                        modifier = Modifier
                            .fillMaxWidth()
                            .semantics(mergeDescendants = true) {
                                contentDescription = routeA11yLabel
                            },
                        horizontalArrangement = Arrangement.spacedBy(5.dp),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                        itemVerticalAlignment = Alignment.CenterVertically,
                    ) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            if (fromParticipant.harness.isNotBlank()) {
                                BrandLogo(
                                    brand = resolveHarnessBrand(fromParticipant.harness),
                                    size = 14.dp,
                                )
                            }
                            Text(
                                text = fromTitle,
                                color = colors.textMuted,
                                style = SkeinTypographyTokens.monoSmall,
                                fontWeight = FontWeight.Medium,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        if (fromParticipant.branch.isNotBlank()) {
                            PeerBranchPill(branch = fromParticipant.branch)
                        }
                        PeerRouteBridge(
                            lineColor = threadRest,
                            shuttleColor = kindTint,
                            broadcast = isBroadcast,
                            shuttleProgress = if (reducedMotion) 1f else shuttleAnim.value,
                        )
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            if (!isBroadcast && toParticipant != null && toParticipant.harness.isNotBlank()) {
                                BrandLogo(
                                    brand = resolveHarnessBrand(toParticipant.harness),
                                    size = 14.dp,
                                )
                            }
                            Text(
                                text = routeDestLabel,
                                color = colors.textMuted,
                                style = SkeinTypographyTokens.monoSmall,
                                fontWeight = FontWeight.Medium,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        if (!isBroadcast && toParticipant != null && toParticipant.branch.isNotBlank()) {
                            PeerBranchPill(branch = toParticipant.branch)
                        }
                    }

                    // Stitched Reply-To quote ribbon
                    if (replyToPreview.isNotBlank()) {
                        val effectiveReplySender = replyToSender.ifBlank { "[$fallbackPeer]" }
                        Surface(
                            modifier = Modifier.fillMaxWidth(),
                            shape = RoundedCornerShape(10.dp),
                            color = tokens.trayBg,
                        ) {
                            Box(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .peerQuoteStitchBorder(colors.textMuted.copy(alpha = 0.55f))
                                    .padding(start = 14.dp, end = 10.dp, top = 6.dp, bottom = 6.dp),
                            ) {
                                Text(
                                    text = "↩ " + skeinString(
                                        SkeinStr.peer_card_reply_context,
                                        effectiveReplySender,
                                        replyToPreview,
                                    ),
                                    color = colors.textMuted,
                                    style = MaterialTheme.typography.bodySmall,
                                    maxLines = 2,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }
                    }

                    // Markdown body inside WCAG-safe recessed tray surface
                    if (message.body.isNotBlank()) {
                        Surface(
                            modifier = Modifier.fillMaxWidth(),
                            shape = RoundedCornerShape(10.dp),
                            color = tokens.trayBg,
                        ) {
                            if (searchQuery.isNotBlank()) {
                                SelectionContainer {
                                    Text(
                                        text = buildSearchHighlightedText(
                                            text = message.body.trim(),
                                            query = searchQuery,
                                            highlightBg = highlightBg,
                                            highlightFg = colors.text,
                                        ),
                                        color = colors.text,
                                        style = SkeinChatTypography.body,
                                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                                    )
                                }
                            } else {
                                MarkdownText(
                                    markdown = message.body.trim(),
                                    linkContext = linkContext,
                                    onLinkClick = onLinkClick,
                                    onLoadWorkspaceImage = onLoadWorkspaceImage,
                                    imageCacheScopeKey = imageCacheScopeKey,
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .padding(horizontal = 12.dp, vertical = 10.dp),
                                )
                            }
                        }
                    }

                    // Artifact chips with folded-corner file glyph + muted text (Desktop parity)
                    if (message.artifacts.isNotEmpty()) {
                        Column(verticalArrangement = Arrangement.spacedBy(Space1)) {
                            Text(
                                text = skeinString(SkeinStr.peer_artifacts_label),
                                color = colors.textMuted,
                                style = SkeinChatTypography.metaMono,
                            )
                            FlowRow(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                                verticalArrangement = Arrangement.spacedBy(Space1),
                            ) {
                                message.artifacts.forEach { artifact ->
                                    Surface(
                                        shape = RoundedCornerShape(8.dp),
                                        color = tokens.trayBg,
                                        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                                    ) {
                                        Row(
                                            modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(5.dp),
                                        ) {
                                            PeerFileGlyph(color = colors.textMuted)
                                            Text(
                                                text = artifact,
                                                color = colors.textMuted,
                                                style = SkeinTypographyTokens.monoSmall,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                        }
                                    }
                                }
                            }
                        }
                    }

                    // Footer row: quiet hop/time meta on the left + StatusPlan Jump CTA (>= 48.dp touch target) on the right
                    if (footerMeta.isNotEmpty() || showJumpRow) {
                        Column(
                            modifier = Modifier.fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(Space1),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(Space2),
                            ) {
                                if (footerMeta.isNotEmpty()) {
                                    Text(
                                        text = footerMeta,
                                        color = colors.textMuted,
                                        style = SkeinTypographyTokens.monoSmall,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                        modifier = Modifier.weight(1f),
                                    )
                                } else {
                                    Spacer(modifier = Modifier.weight(1f))
                                }

                                if (showJumpRow) {
                                    val jumpInteraction = remember { MutableInteractionSource() }
                                    val jumpA11yLabel = if (targetExists) {
                                        skeinString(SkeinStr.peer_jump_to_thread)
                                    } else {
                                        "${skeinString(SkeinStr.peer_jump_to_thread)} · ${skeinString(SkeinStr.peer_jump_target_closed)}"
                                    }
                                    Box(
                                        modifier = Modifier
                                            .defaultMinSize(minHeight = 48.dp)
                                            .then(
                                                if (targetExists) {
                                                    Modifier.skeinPressScale(jumpInteraction, pressedScale = 0.96f)
                                                } else {
                                                    Modifier
                                                },
                                            )
                                            .clip(CircleShape)
                                            .semantics {
                                                contentDescription = jumpA11yLabel
                                                role = Role.Button
                                            }
                                            .clickable(
                                                enabled = targetExists,
                                                interactionSource = jumpInteraction,
                                                indication = null,
                                                role = Role.Button,
                                            ) {
                                                if (targetExists) onJumpToSession(jumpTargetId)
                                            },
                                        contentAlignment = Alignment.Center,
                                    ) {
                                        Surface(
                                            shape = CircleShape,
                                            color = if (targetExists) {
                                                tokens.statusPlan.copy(alpha = 0.14f)
                                            } else {
                                                tokens.trayBg
                                            },
                                            contentColor = if (targetExists) tokens.statusPlan else colors.textMuted,
                                            border = BorderStroke(
                                                width = 1.dp,
                                                color = if (targetExists) {
                                                    tokens.statusPlan.copy(alpha = 0.35f)
                                                } else {
                                                    tokens.hairlineBorder
                                                },
                                            ),
                                        ) {
                                            Row(
                                                modifier = Modifier.padding(horizontal = 12.dp, vertical = 7.dp),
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
                                                    fontWeight = FontWeight.Medium,
                                                    maxLines = 1,
                                                    softWrap = false,
                                                    overflow = TextOverflow.Ellipsis,
                                                )
                                            }
                                        }
                                    }
                                }
                            }

                            if (showJumpRow && !targetExists) {
                                Text(
                                    text = skeinString(SkeinStr.peer_jump_target_closed),
                                    color = colors.textMuted,
                                    style = MaterialTheme.typography.bodySmall,
                                    maxLines = 2,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun PeerBranchPill(branch: String) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        shape = RoundedCornerShape(6.dp),
        color = tokens.trayBg,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Text(
            text = branch,
            color = colors.textMuted,
            style = SkeinTypographyTokens.monoSmall,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp),
        )
    }
}

private fun rememberSearchPool(
    message: PeerMessage,
    counterpartTag: String,
    fromTitle: String,
    toTitle: String,
    replyToSender: String,
    replyToPreview: String,
): String = buildString {
    append(counterpartTag)
    append(' ')
    append(fromTitle)
    append(' ')
    append(toTitle)
    if (replyToSender.isNotBlank()) {
        append(' ')
        append(replyToSender)
    }
    if (replyToPreview.isNotBlank()) {
        append(' ')
        append(replyToPreview)
    }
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
    return skeinString(resolvePeerKindLabelKey(normalized)) to peerKindTint(normalized, colors, tokens)
}
