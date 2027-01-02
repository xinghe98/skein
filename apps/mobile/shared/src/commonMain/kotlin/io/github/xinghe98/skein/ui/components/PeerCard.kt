package io.github.xinghe98.skein.ui.components

import androidx.compose.animation.core.Animatable
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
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
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.IsoTimeParser
import io.github.xinghe98.skein.protocol.PeerMessage
import io.github.xinghe98.skein.protocol.PeerPresence
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.ui.theme.LocalSkeinAnimationsActive
import io.github.xinghe98.skein.ui.theme.RadiusLG
import io.github.xinghe98.skein.ui.theme.RadiusMD
import io.github.xinghe98.skein.ui.theme.RadiusSM
import io.github.xinghe98.skein.ui.theme.SkeinChatTypography
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.WcagNonTextMinContrast
import io.github.xinghe98.skein.ui.theme.contrastInk
import io.github.xinghe98.skein.ui.theme.ensureContrast
import io.github.xinghe98.skein.ui.theme.peerRelayStitchColor
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.skeinPressScale
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlin.math.PI
import kotlin.math.sin
import kotlin.time.TimeSource

private val INLINE_WHITESPACE_REGEX = Regex("\\s+")
private val CHANGED_FILES_MORE_SUFFIX_REGEX = Regex("""(?:^|\s+)\(\+\d+\s+more\)$""")
private const val PEER_MESSAGE_OPEN_PREFIX = "<skein_peer_message"
private const val PEER_MESSAGE_CLOSE_TAG = "</skein_peer_message>"
private const val SUBAGENT_COMPLETED_OPEN_PREFIX = "<skein_subagent_completed"
private const val SUBAGENT_COMPLETED_CLOSE_TAG = "</skein_subagent_completed>"
private const val PEER_WATCH_OPEN_PREFIX = "<skein_peer_watch_triggered"
private const val PEER_WATCH_CLOSE_TAG = "</skein_peer_watch_triggered>"
private const val PEER_OVERLAP_PREFIX = "[skein peer overlap]"
private const val DEFAULT_PEER_SUMMARY_MAX_CHARS = 96
private const val DEFAULT_PEER_PREVIEW_MAX_CHARS = 180
private const val DEFAULT_PEER_REPLY_PREVIEW_MAX = 72
private const val QUEUED_PEER_PREVIEW_MAX_CHARS = 140
private val SUBAGENT_COMPLETED_INNER_TAGS = setOf("note", "title", "final_reply", "error", "changed_files")
private val PEER_WATCH_INNER_TAGS = setOf("note", "reply", "final_reply", "changed_files")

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

data class PeerRepliesSummary(
    val count: Int = 0,
    val latestMessageId: String = "",
    val latestSenderId: String = "",
    val latestSenderTag: String = "",
    val latestDirection: PeerDirection = PeerDirection.INCOMING,
    val latestPreview: String = "",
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

private data class ParsedWrappedXml(
    val attrs: Map<String, String>,
    val inner: String,
)

private data class ParsedInnerXmlElement(
    val name: String,
    val attrs: Map<String, String>,
    val content: String,
)

private fun parseXmlOpenTag(s: String, openPrefix: String): ParsedOpenTag? {
    if (!s.startsWith(openPrefix)) return null
    var i = openPrefix.length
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

private fun parseWrappedXmlBlock(
    trimmed: String,
    openPrefix: String,
    closeTag: String,
    forbidNestedCloseTag: Boolean = false,
): ParsedWrappedXml? {
    if (!trimmed.startsWith(openPrefix)) return null
    val parsedTag = parseXmlOpenTag(trimmed, openPrefix) ?: return null
    val inner = if (parsedTag.selfClosing) {
        if (parsedTag.innerStart != trimmed.length) return null
        ""
    } else {
        if (!trimmed.endsWith(closeTag)) return null
        val closeStart = trimmed.length - closeTag.length
        if (closeStart < parsedTag.innerStart) return null
        val slice = trimmed.substring(parsedTag.innerStart, closeStart)
        if (forbidNestedCloseTag && slice.contains(closeTag)) return null
        slice
    }
    return ParsedWrappedXml(attrs = parsedTag.attrs, inner = inner)
}

private fun parseInnerXmlElements(
    inner: String,
    knownTags: Set<String>,
): List<ParsedInnerXmlElement> {
    if (inner.isBlank()) return emptyList()
    val elements = ArrayList<ParsedInnerXmlElement>(4)
    var i = 0
    while (i < inner.length) {
        while (i < inner.length && isAsciiSpace(inner[i])) i++
        if (i >= inner.length) break
        if (inner[i] != '<') {
            val nextLt = inner.indexOf('<', i)
            if (nextLt < 0) break
            i = nextLt
        }
        var nameEnd = i + 1
        while (nameEnd < inner.length && (inner[nameEnd].isLetterOrDigit() || inner[nameEnd] == '_')) {
            nameEnd++
        }
        val rawTagName = inner.substring(i + 1, nameEnd)
        val tagName = rawTagName.lowercase()
        if (tagName !in knownTags) {
            i++
            continue
        }
        val openTag = parseXmlOpenTag(inner.substring(i), "<$rawTagName")
        if (openTag == null) {
            i++
            continue
        }
        if (openTag.selfClosing) {
            elements.add(ParsedInnerXmlElement(name = tagName, attrs = openTag.attrs, content = ""))
            i += openTag.innerStart
            continue
        }
        val contentStart = i + openTag.innerStart
        val closeMarker = "</$tagName>"
        val closeIdx = inner.indexOf(closeMarker, contentStart, ignoreCase = true)
        if (closeIdx < 0) {
            i = contentStart
            continue
        }
        val rawContent = inner.substring(contentStart, closeIdx)
        elements.add(ParsedInnerXmlElement(name = tagName, attrs = openTag.attrs, content = rawContent))
        i = closeIdx + closeMarker.length
    }
    return elements
}

internal fun cutLastTagBlock(s: String, tag: String): Pair<String, String>? {
    val trimmedRight = s.trimEnd()
    val closeTag = "</$tag>"
    if (!trimmedRight.endsWith(closeTag)) return null
    val closeIdx = trimmedRight.length - closeTag.length
    val openTag = "<$tag>"
    val openIdx = trimmedRight.substring(0, closeIdx).lastIndexOf(openTag)
    if (openIdx < 0) return null

    val inner = trimmedRight.substring(openIdx + openTag.length, closeIdx)
    var before = trimmedRight.substring(0, openIdx)
    when {
        before.endsWith("\r\n") -> before = before.dropLast(2)
        before.endsWith("\n") -> before = before.dropLast(1)
    }
    return inner to before
}

private fun parsePeerArtifactsList(raw: String): List<String> {
    if (raw.isBlank()) return emptyList()
    return raw.split(',').mapNotNull { part -> part.trim().takeIf { it.isNotEmpty() } }
}

private fun parsePeerChangedFilesList(raw: String): List<String> {
    val trimmed = raw.trim()
    if (trimmed.isEmpty()) return emptyList()
    val parts = trimmed.split(',')
    return parts.mapIndexedNotNull { index, part ->
        val cleaned = if (index == parts.lastIndex) {
            part.trim().replace(CHANGED_FILES_MORE_SUFFIX_REGEX, "").trim()
        } else {
            part.trim()
        }
        cleaned.takeIf { it.isNotEmpty() }
    }
}

private fun parseSubagentCompletedPrompt(trimmed: String, steered: Boolean): PeerTurnTrigger? {
    val wrapped = parseWrappedXmlBlock(
        trimmed = trimmed,
        openPrefix = SUBAGENT_COMPLETED_OPEN_PREFIX,
        closeTag = SUBAGENT_COMPLETED_CLOSE_TAG,
        forbidNestedCloseTag = true,
    ) ?: return null

    var noteText = ""
    var titleText = ""
    var finalReply = ""
    var errorText = ""
    var artifacts = emptyList<String>()
    for (elem in parseInnerXmlElements(wrapped.inner, SUBAGENT_COMPLETED_INNER_TAGS)) {
        when (elem.name) {
            "note" -> noteText = elem.content.trim()
            "title" -> titleText = elem.content.trim()
            "final_reply" -> finalReply = elem.content.trim()
            "error" -> errorText = elem.content.trim()
            "changed_files" -> artifacts = parsePeerChangedFilesList(elem.content)
        }
    }

    val childSessionId = wrapped.attrs["child_session_id"]?.trim().orEmpty()
    val role = wrapped.attrs["role"]?.trim().orEmpty()
    val harness = wrapped.attrs["harness"]?.trim().orEmpty()
    val status = wrapped.attrs["status"]?.trim().orEmpty()
    val statusLower = status.lowercase()

    val kind = if (statusLower == "error" || statusLower == "cancelled" || errorText.isNotBlank()) {
        ProtocolConstants.PEER_MSG_ALERT
    } else {
        ProtocolConstants.PEER_MSG_HANDOFF
    }

    val mainBody = listOf(errorText, finalReply)
        .filter { it.isNotBlank() }
        .joinToString("\n\n")
    val combinedBody = if (noteText.isNotBlank()) {
        listOf(noteText, mainBody)
            .filter { it.isNotBlank() }
            .joinToString("\n\n")
    } else {
        mainBody
    }
    val body = combinedBody.ifBlank {
        titleText.ifBlank { status.ifBlank { "completed" } }
    }

    return PeerTurnTrigger(
        fromSessionId = childSessionId,
        fromTitle = titleText.ifBlank { role },
        fromHarness = harness,
        kind = kind,
        body = body,
        artifacts = artifacts,
        steered = steered,
        overlapNotice = false,
    )
}

private fun parsePeerWatchTriggeredPrompt(trimmed: String, steered: Boolean): PeerTurnTrigger? {
    val wrapped = parseWrappedXmlBlock(
        trimmed = trimmed,
        openPrefix = PEER_WATCH_OPEN_PREFIX,
        closeTag = PEER_WATCH_CLOSE_TAG,
        forbidNestedCloseTag = true,
    ) ?: return null

    var noteText = ""
    var hasReplyTag = false
    var replyFrom = ""
    var replyId = ""
    var replyBody = ""
    var finalReply = ""
    var artifacts = emptyList<String>()
    for (elem in parseInnerXmlElements(wrapped.inner, PEER_WATCH_INNER_TAGS)) {
        when (elem.name) {
            "note" -> noteText = elem.content.trim()
            "reply" -> {
                hasReplyTag = true
                replyFrom = elem.attrs["from"]?.trim().orEmpty()
                replyId = elem.attrs["id"]?.trim().orEmpty()
                replyBody = elem.content.trim()
            }
            "final_reply" -> finalReply = elem.content.trim()
            "changed_files" -> artifacts = parsePeerChangedFilesList(elem.content)
        }
    }

    val watchId = wrapped.attrs["watch_id"]?.trim().orEmpty()
    val target = wrapped.attrs["target"]?.trim().orEmpty()
    val reason = wrapped.attrs["reason"]?.trim().orEmpty()
    val replyTo = wrapped.attrs["reply_to"]?.trim().orEmpty()
    val reasonLower = reason.lowercase()

    val kind = when {
        hasReplyTag || reasonLower == "reply" -> ProtocolConstants.PEER_MSG_ANSWER
        reasonLower == "error" || reasonLower == "waiting_approval" -> ProtocolConstants.PEER_MSG_ALERT
        finalReply.isNotBlank() || artifacts.isNotEmpty() -> ProtocolConstants.PEER_MSG_HANDOFF
        else -> ProtocolConstants.PEER_MSG_INFO
    }

    val mainBody = listOf(replyBody, finalReply)
        .filter { it.isNotBlank() }
        .distinct()
        .joinToString("\n\n")
    val combinedBody = if (noteText.isNotBlank()) {
        listOf(noteText, mainBody)
            .filter { it.isNotBlank() }
            .joinToString("\n\n")
    } else {
        mainBody
    }
    val body = combinedBody.ifBlank { reason }

    return PeerTurnTrigger(
        messageId = replyId.ifBlank { watchId },
        fromSessionId = replyFrom.ifBlank { target },
        kind = kind,
        replyToId = replyTo,
        body = body,
        artifacts = artifacts,
        steered = steered,
        overlapNotice = false,
    )
}

/**
 * Fast substring pre-check reporting whether [content] may contain a peer-woken,
 * subagent-completion, peer-watch, or peer-overlap turn prompt.
 */
internal fun isLikelyPeerTurnPrompt(content: String): Boolean =
    content.contains(PEER_MESSAGE_OPEN_PREFIX) ||
        content.contains(SUBAGENT_COMPLETED_OPEN_PREFIX) ||
        content.contains(PEER_WATCH_OPEN_PREFIX) ||
        content.contains(PEER_OVERLAP_PREFIX)

/**
 * Parses a peer-woken or peer-steered turn prompt (`<skein_peer_message ...>...</skein_peer_message>`,
 * `<skein_subagent_completed ...>...</skein_subagent_completed>`,
 * `<skein_peer_watch_triggered ...>...</skein_peer_watch_triggered>`,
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

    if (trimmed.startsWith(SUBAGENT_COMPLETED_OPEN_PREFIX)) {
        return parseSubagentCompletedPrompt(trimmed, steered)
    }
    if (trimmed.startsWith(PEER_WATCH_OPEN_PREFIX)) {
        return parsePeerWatchTriggeredPrompt(trimmed, steered)
    }

    val wrapped = parseWrappedXmlBlock(
        trimmed = trimmed,
        openPrefix = PEER_MESSAGE_OPEN_PREFIX,
        closeTag = PEER_MESSAGE_CLOSE_TAG,
        forbidNestedCloseTag = true,
    ) ?: return null

    var body = wrapped.inner
    var artifacts = emptyList<String>()
    var strippedReplyHint = false
    var strippedArtifacts = false
    while (true) {
        if (!strippedReplyHint) {
            val cutHint = cutLastTagBlock(body, "reply_hint")
            if (cutHint != null) {
                body = cutHint.second
                strippedReplyHint = true
                continue
            }
        }
        if (!strippedArtifacts) {
            val cutArt = cutLastTagBlock(body, "artifacts")
            if (cutArt != null) {
                body = cutArt.second
                artifacts = parsePeerArtifactsList(cutArt.first)
                strippedArtifacts = true
                continue
            }
        }
        break
    }
    body = body.trim()

    val rawKind = wrapped.attrs["kind"]?.trim().orEmpty()
    val kind = if (isValidPeerMessageKind(rawKind)) rawKind else ProtocolConstants.PEER_MSG_INFO
    val hopDepth = wrapped.attrs["hop_depth"]?.trim()?.toIntOrNull()?.takeIf { it > 0 } ?: 0

    return PeerTurnTrigger(
        messageId = wrapped.attrs["id"]?.trim().orEmpty(),
        fromSessionId = wrapped.attrs["from"]?.trim().orEmpty(),
        fromTitle = wrapped.attrs["from_title"]?.trim().orEmpty(),
        fromHarness = wrapped.attrs["from_harness"]?.trim().orEmpty(),
        fromBranch = wrapped.attrs["from_branch"]?.trim().orEmpty(),
        kind = kind,
        replyToId = wrapped.attrs["reply_to"]?.trim().orEmpty(),
        body = body,
        artifacts = artifacts,
        hopDepth = hopDepth,
        steered = steered,
        overlapNotice = false,
    )
}

/**
 * Formats a queued turn prompt into a clean single-line human-readable preview for
 * queue trays (never rendering raw `<skein_*>` XML wrappers).
 */
internal fun formatQueuedTurnPreview(prompt: String, isGitProject: Boolean = true): String {
    val trig = parsePeerTurnPrompt(prompt, steered = false)
        ?: return prompt
            .replace("\r\n", " ")
            .replace('\n', ' ')
            .trim()

    val summary = summarizePeerBody(trig.body, maxChars = QUEUED_PEER_PREVIEW_MAX_CHARS)
    if (trig.overlapNotice) {
        return if (summary.isNotEmpty()) "[overlap] $summary" else "[overlap]"
    }

    val cleanHarness = trig.fromHarness.replace(INLINE_WHITESPACE_REGEX, " ").trim()
    val cleanBranch = if (isGitProject) trig.fromBranch.replace(INLINE_WHITESPACE_REGEX, " ").trim() else ""
    val cleanTitle = trig.fromTitle.replace(INLINE_WHITESPACE_REGEX, " ").trim()
    val cleanSid = trig.fromSessionId.replace(INLINE_WHITESPACE_REGEX, " ").trim()

    val tag = formatPeerIdentityTag(
        harness = cleanHarness,
        branch = cleanBranch,
        title = cleanTitle,
        sessionId = cleanSid,
        fallbackLabel = "",
    )
    val titleNotInTag = cleanHarness.isNotEmpty() || cleanBranch.isNotEmpty()
    val detail = if (cleanTitle.isNotEmpty() && titleNotInTag) {
        if (summary.isNotEmpty() && summary != cleanTitle) {
            "$cleanTitle · $summary"
        } else {
            cleanTitle
        }
    } else {
        summary
    }
    return when {
        tag.isNotEmpty() && detail.isNotEmpty() -> "$tag $detail"
        tag.isNotEmpty() -> tag
        detail.isNotEmpty() -> detail
        else -> {
            val cleanMsgId = trig.messageId.replace(INLINE_WHITESPACE_REGEX, " ").trim()
            if (cleanMsgId.isNotEmpty()) {
                "[$cleanMsgId]"
            } else {
                val cleanKind = trig.kind.trim().takeIf { isValidPeerMessageKind(it) } ?: ProtocolConstants.PEER_MSG_INFO
                "[$cleanKind]"
            }
        }
    }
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

internal fun isPeerDirectionOutgoing(direction: PeerDirection): Boolean =
    direction == PeerDirection.OUTGOING || direction == PeerDirection.BROADCAST_OUT

internal fun isPeerDirectionBroadcast(direction: PeerDirection): Boolean =
    direction == PeerDirection.BROADCAST_IN || direction == PeerDirection.BROADCAST_OUT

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
    isGitProject: Boolean = true,
): EnrichedPeerParticipant {
    val sid = rawSessionId.trim()
    var title = rawTitle.trim()
    var harness = rawHarness.trim()
    var branch = if (isGitProject) rawBranch.trim() else ""

    if (sid.isNotEmpty()) {
        presences[sid]?.let { pres ->
            if (harness.isEmpty()) harness = pres.harness.trim()
            if (isGitProject && branch.isEmpty()) branch = pres.branch.trim()
            if (title.isEmpty()) title = pres.title.trim()
        }
        sessions.firstOrNull { it.id == sid }?.let { sess ->
            if (harness.isEmpty()) harness = sess.harness.trim()
            if (isGitProject && branch.isEmpty()) branch = sess.sourceContext?.branch?.trim().orEmpty()
            if (title.isEmpty()) title = sess.title.trim()
        }
    }
    return EnrichedPeerParticipant(
        sessionId = sid,
        title = title,
        harness = harness,
        branch = if (isGitProject) branch else "",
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
    isGitProject: Boolean = true,
): PeerCounterpart {
    val direction = resolvePeerDirection(currentSessionId, message)
    val enriched = if (direction == PeerDirection.OUTGOING) {
        enrichPeerParticipant(
            rawSessionId = message.toSessionId,
            rawTitle = message.toTitle,
            rawHarness = message.toHarness,
            rawBranch = message.toBranch,
            presences = presences,
            sessions = sessions,
            isGitProject = isGitProject,
        )
    } else {
        enrichPeerParticipant(
            rawSessionId = message.fromSessionId,
            rawTitle = message.fromTitle,
            rawHarness = message.fromHarness,
            rawBranch = message.fromBranch,
            presences = presences,
            sessions = sessions,
            isGitProject = isGitProject,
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
    isGitProject: Boolean = true,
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
        isGitProject = isGitProject,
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
    isGitProject: Boolean = true,
): String {
    val enriched = enrichPeerParticipant(
        rawSessionId = trigger.fromSessionId,
        rawTitle = trigger.fromTitle,
        rawHarness = trigger.fromHarness,
        rawBranch = trigger.fromBranch,
        presences = presences,
        sessions = sessions,
        isGitProject = isGitProject,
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

private fun stripPeerPreviewLinePrefix(raw: String): String {
    var line = raw.trim()
    while (line.isNotEmpty()) {
        when {
            line.startsWith("> ") -> line = line.substring(2).trim()
            line == ">" -> return ""
            line.startsWith("#") -> {
                var i = 0
                while (i < line.length && line[i] == '#' && i < 6) i++
                if (i > 0 && i < line.length && (line[i] == ' ' || line[i] == '\t')) {
                    line = line.substring(i + 1).trim()
                    continue
                }
                return line.replace(INLINE_WHITESPACE_REGEX, " ").trim()
            }
            else -> return line.replace(INLINE_WHITESPACE_REGEX, " ").trim()
        }
    }
    return ""
}

/**
 * Mirrors Go `client.SummarizePeerPreview`: skips blank lines, gently strips
 * leading Markdown heading/quote markers, joins non-empty lines with spaces,
 * and truncates at [maxChars] (default 180).
 */
internal fun summarizePeerPreview(body: String, maxChars: Int = DEFAULT_PEER_PREVIEW_MAX_CHARS): String {
    val limit = if (maxChars > 0) maxChars else DEFAULT_PEER_PREVIEW_MAX_CHARS
    val trimmed = body.trim()
    if (trimmed.isEmpty()) return ""
    val parts = buildList {
        trimmed.replace("\r\n", "\n").replace('\r', '\n').lineSequence().forEach { rawLine ->
            val cleaned = stripPeerPreviewLinePrefix(rawLine)
            if (cleaned.isNotEmpty()) add(cleaned)
        }
    }
    val compact = parts.joinToString(" ").replace(INLINE_WHITESPACE_REGEX, " ").trim()
    if (compact.isEmpty()) return ""
    if (compact.length <= limit) return compact
    if (limit == 1) return "…"
    return compact.take((limit - 1).coerceAtLeast(1)).trimEnd() + "…"
}

private fun peerReplyIsNewer(
    candidate: PeerMessage,
    candidateIdx: Int,
    current: PeerMessage,
    currentIdx: Int,
): Boolean {
    val candTs = IsoTimeParser.parseEpochMillis(candidate.createdAt) ?: 0L
    val currTs = IsoTimeParser.parseEpochMillis(current.createdAt) ?: 0L
    if (candTs > 0L && currTs > 0L && candTs != currTs) return candTs > currTs
    if (candidate.deliveredSeq > 0L && current.deliveredSeq > 0L && candidate.deliveredSeq != current.deliveredSeq) {
        return candidate.deliveredSeq > current.deliveredSeq
    }
    return candidateIdx > currentIdx
}

/**
 * Mirrors Go `client.IndexPeerRepliesByParentID`: aggregates reply counts and
 * latest reply metadata keyed by parent message ID.
 */
internal fun indexPeerRepliesByParentId(
    currentSessionId: String,
    allPeerMessages: List<PeerMessage>,
    presences: Map<String, PeerPresence> = emptyMap(),
    sessions: List<Session> = emptyList(),
    isGitProject: Boolean = true,
): Map<String, PeerRepliesSummary> {
    if (allPeerMessages.isEmpty()) return emptyMap()
    val counts = LinkedHashMap<String, Int>()
    val latest = LinkedHashMap<String, Pair<Int, PeerMessage>>()
    allPeerMessages.forEachIndexed { idx, message ->
        val parentId = message.replyToId.trim()
        if (parentId.isEmpty()) return@forEachIndexed
        counts[parentId] = (counts[parentId] ?: 0) + 1
        val current = latest[parentId]
        if (current == null || peerReplyIsNewer(message, idx, current.second, current.first)) {
            latest[parentId] = idx to message
        }
    }
    if (counts.isEmpty()) return emptyMap()
    val out = LinkedHashMap<String, PeerRepliesSummary>(counts.size)
    counts.forEach { (parentId, count) ->
        val reply = latest[parentId]?.second
        if (reply == null) {
            out[parentId] = PeerRepliesSummary(count = count)
            return@forEach
        }
        val enriched = enrichPeerParticipant(
            rawSessionId = reply.fromSessionId,
            rawTitle = reply.fromTitle,
            rawHarness = reply.fromHarness,
            rawBranch = reply.fromBranch,
            presences = presences,
            sessions = sessions,
            isGitProject = isGitProject,
        )
        out[parentId] = PeerRepliesSummary(
            count = count,
            latestMessageId = reply.id.trim(),
            latestSenderId = reply.fromSessionId.trim(),
            latestSenderTag = formatPeerIdentityTag(
                harness = enriched.harness,
                branch = enriched.branch,
                title = enriched.title,
                sessionId = enriched.sessionId,
                fallbackLabel = "",
            ),
            latestDirection = resolvePeerDirection(currentSessionId, reply),
            latestPreview = summarizePeerPreview(reply.body),
        )
    }
    return out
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
    isGitProject: Boolean = true,
): String {
    val enriched = enrichPeerParticipant(
        rawSessionId = message.fromSessionId,
        rawTitle = message.fromTitle,
        rawHarness = message.fromHarness,
        rawBranch = message.fromBranch,
        presences = presences,
        sessions = sessions,
        isGitProject = isGitProject,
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
    replyToSenderSessionId: String = "",
    replyToPreview: String = "",
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
    onLinkClick: (MarkdownLinkTarget) -> Unit = {},
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    imageCacheScopeKey: String = "",
    coupledBelow: Boolean = false,
    coupledLive: Boolean = false,
    expanded: Boolean? = null,
    onExpandedChange: ((Boolean) -> Unit)? = null,
    allPeerMessages: List<PeerMessage> = emptyList(),
    repliesSummary: PeerRepliesSummary? = null,
    onJumpToPeerMessage: (String) -> Unit = {},
    isGitProject: Boolean = true,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val animationsActive = LocalSkeinAnimationsActive.current
    val selvedgeScratchPath = remember { Path() }
    val density = LocalDensity.current
    var localExpanded by rememberSaveable(message.id, message.deliveredSeq) { mutableStateOf(initialExpanded) }
    val isExpanded = expanded ?: localExpanded
    val updateExpanded: (Boolean) -> Unit = { next ->
        if (expanded == null) localExpanded = next
        onExpandedChange?.invoke(next)
    }
    var headerHeightPx by remember(message.id) { mutableIntStateOf(0) }
    val headerBottomY: Dp = with(density) {
        (if (headerHeightPx > 0) headerHeightPx.toFloat() else 32.dp.toPx()).toDp()
    }
    val headerCenterY: Dp = with(density) {
        (if (headerHeightPx > 0) headerHeightPx / 2f else 16.dp.toPx()).toDp()
    }

    val fallbackPeer = skeinString(SkeinStr.peer_sender_fallback)
    val broadcastLabel = skeinString(SkeinStr.peer_card_broadcast)
    val currentId = currentSessionId.trim()
    val counterpart = resolvePeerCounterpart(
        currentSessionId = currentSessionId,
        message = message,
        presences = peerPresences,
        sessions = sessions,
        isGitProject = isGitProject,
    )
    val direction = counterpart.direction
    val isOutgoing = isPeerDirectionOutgoing(direction)
    val isBroadcastDir = isPeerDirectionBroadcast(direction)
    val directionBadgeText = (if (isOutgoing) "↗ " else "↘ ") +
        skeinString(if (isOutgoing) SkeinStr.peer_card_sent else SkeinStr.peer_card_received)
    val directionBg = if (isOutgoing) colors.text else tokens.statusWorking
    val directionFg = contrastInk(directionBg)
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
    val summary = summarizePeerPreview(message.body, 180)
    val hasReplyRef = message.replyToId.isNotBlank() || replyToPreview.isNotBlank()
    val replyParentAvailable = message.replyToId.isNotBlank() &&
        allPeerMessages.any { it.id.trim() == message.replyToId.trim() }
    val statusMicroCue = when {
        wokeTurn -> "· " + skeinString(SkeinStr.peer_card_woke_badge)
        steeredTurn -> "· " + skeinString(SkeinStr.peer_card_steered_badge)
        else -> ""
    }
    val hopDepthText = if (message.hopDepth >= 2) {
        skeinString(SkeinStr.peer_card_hop_depth, message.hopDepth.toString())
    } else {
        ""
    }
    val clockTimeText = formatPeerClockTime(message.createdAt)
    val footerMeta = buildList {
        when {
            wokeTurn -> add(skeinString(SkeinStr.peer_card_woke_badge))
            steeredTurn -> add(skeinString(SkeinStr.peer_card_steered_badge))
        }
        if (hopDepthText.isNotEmpty()) add(hopDepthText)
        if (clockTimeText.isNotEmpty()) add(clockTimeText)
    }.joinToString(" · ")

    val fromParticipant = enrichPeerParticipant(
        rawSessionId = message.fromSessionId,
        rawTitle = message.fromTitle,
        rawHarness = message.fromHarness,
        rawBranch = message.fromBranch,
        presences = peerPresences,
        sessions = sessions,
        isGitProject = isGitProject,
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
            rawHarness = message.toHarness,
            rawBranch = message.toBranch,
            presences = peerPresences,
            sessions = sessions,
            isGitProject = isGitProject,
        )
    }
    val fromCurrent = currentId.isNotEmpty() && message.fromSessionId.trim() == currentId
    val toCurrent = if (isBroadcast) {
        !fromCurrent
    } else {
        currentId.isNotEmpty() && message.toSessionId.trim() == currentId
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

    val peerBodyStyle = SkeinTheme.chatStyle(SkeinChatTypography.peerBody)
    val peerQuoteStyle = SkeinTheme.chatStyle(SkeinChatTypography.peerQuote)

    val timelineBg = colors.background
    val cardPalette = remember(colors, tokens, kindTint) {
        val inBorder = ensureContrast(tokens.statusWorking, timelineBg, WcagNonTextMinContrast)
        val outBorder = ensureContrast(colors.textMuted, tokens.cardBg, WcagNonTextMinContrast)
        val gIn = ensureContrast(tokens.statusWorking, timelineBg, WcagNonTextMinContrast)
        val gOut = ensureContrast(colors.textMuted, timelineBg, WcagNonTextMinContrast)
        val qStitch = ensureContrast(colors.textMuted, tokens.trayBg, WcagNonTextMinContrast)
        val rLine = ensureContrast(kindTint, tokens.cardBg, WcagNonTextMinContrast)
        val rShuttle = ensureContrast(kindTint, tokens.cardBg, WcagNonTextMinContrast)
        val liveStitch = peerRelayStitchColor(kindTint, colors)
        PeerCardComputedColors(
            incomingBorder = inBorder,
            outgoingBorder = outBorder,
            gutterIn = gIn,
            gutterOut = gOut,
            quoteStitchColor = qStitch,
            routeLineColor = rLine,
            routeShuttleColor = rShuttle,
            threadLive = liveStitch,
        )
    }
    val incomingBorder = cardPalette.incomingBorder
    val outgoingBorder = cardPalette.outgoingBorder
    val cardBorder = if (isOutgoing) outgoingBorder else incomingBorder
    val headerBandBg = if (isOutgoing) tokens.cardBg else tokens.trayBg
    val gutterInk = if (isOutgoing) cardPalette.gutterOut else cardPalette.gutterIn
    val quoteStitchColor = cardPalette.quoteStitchColor
    val routeLineColor = cardPalette.routeLineColor
    val routeShuttleColor = cardPalette.routeShuttleColor
    val repliesByParent = remember(repliesSummary == null, currentSessionId, allPeerMessages, peerPresences, sessions, isGitProject) {
        if (repliesSummary != null || allPeerMessages.isEmpty()) emptyMap()
        else indexPeerRepliesByParentId(currentSessionId, allPeerMessages, peerPresences, sessions, isGitProject = isGitProject)
    }
    val effectiveReplies = repliesSummary ?: repliesByParent[message.id.trim()]
    val effectiveReplyPreview = replyToPreview.trim()
    val effectiveReplySender = when {
        replyToSenderSessionId.trim().isNotEmpty() && replyToSenderSessionId.trim() == currentId ->
            skeinString(SkeinStr.peer_card_you)
        replyToSender.trim().isNotEmpty() -> replyToSender.trim()
        else -> "[$fallbackPeer]"
    }
    val replyQuoteText = when {
        !hasReplyRef -> ""
        effectiveReplyPreview.isEmpty() -> "↩ " + skeinString(SkeinStr.peer_card_earlier_reply)
        else -> "↩ " + skeinString(
            SkeinStr.peer_card_reply_context,
            effectiveReplySender,
            effectiveReplyPreview,
        )
    }

    // Selvedge & Shuttle gutter colors & live relay phase driver (read ONLY in drawBehind -> 0 recompositions/frame).
    val selvedgeMark = resolvePeerSelvedgeMark(direction, message.kind, steeredTurn)
    val threadLive = cardPalette.threadLive
    val selvedgeSpec = PeerSelvedgeSpec(
        mark = selvedgeMark,
        knot = gutterInk,
        ring = gutterInk,
        thread = gutterInk,
        live = threadLive,
        snag = tokens.statusApproval.copy(alpha = 0.90f),
        expanded = isExpanded,
        coupled = coupledBelow,
        relayLive = coupledLive,
        hopKnots = peerHopKnots(message.hopDepth),
        strokeDp = tokens.glyphStroke * 0.9f,
        direction = direction,
        isOutgoing = isOutgoing,
        isBroadcast = isBroadcastDir || isBroadcast,
        headerCenterY = headerCenterY,
        headerBottomY = headerBottomY,
    )
    val relayPhase = remember { mutableFloatStateOf(0f) }
    LaunchedEffect(coupledLive, reducedMotion, animationsActive) {
        if (!coupledLive || reducedMotion) {
            relayPhase.floatValue = 0f
            return@LaunchedEffect
        }
        if (!animationsActive) {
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

    val shuttleAnim = remember(message.id) { Animatable(if (isExpanded || reducedMotion) 1f else 0f) }
    LaunchedEffect(isExpanded, reducedMotion) {
        when {
            !isExpanded -> shuttleAnim.snapTo(0f)
            reducedMotion -> shuttleAnim.snapTo(1f)
            else -> if (shuttleAnim.value < 1f) {
                shuttleAnim.animateTo(1f, SkeinMotion.shuttleSweepSpec(reducedMotion))
            }
        }
    }

    val headerInteraction = remember { MutableInteractionSource() }
    val headerA11yLabel = when {
        isBroadcastDir || isBroadcast -> skeinString(
            if (isExpanded) SkeinStr.peer_card_collapse_broadcast_label else SkeinStr.peer_card_expand_broadcast_label,
        )
        isOutgoing -> skeinString(
            if (isExpanded) SkeinStr.peer_card_collapse_outgoing_label else SkeinStr.peer_card_expand_outgoing_label,
            counterpartTag,
        )
        else -> skeinString(
            if (isExpanded) SkeinStr.peer_card_collapse_label else SkeinStr.peer_card_expand_label,
            counterpartTag,
        )
    }
    val chevronRotation = SkeinMotion.rememberChevronRotation(
        expanded = isExpanded,
        label = "peer-card-chevron",
    )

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
                    scratchPath = selvedgeScratchPath,
                )
            }
            .padding(start = 28.dp),
        verticalArrangement = Arrangement.spacedBy(0.dp),
    ) {
        Surface(
            modifier = Modifier
                .fillMaxWidth()
                .then(
                    if (isOutgoing) Modifier.peerCardBastingBorder(cardBorder) else Modifier,
                ),
            shape = RoundedCornerShape(RadiusLG),
            color = tokens.cardBg,
            border = if (isOutgoing) null else BorderStroke(1.dp, cardBorder),
        ) {
            Column(modifier = Modifier.fillMaxWidth()) {
                BoxWithConstraints(
                    modifier = Modifier
                        .fillMaxWidth()
                        .onSizeChanged { headerHeightPx = it.height }
                        .defaultMinSize(minHeight = 44.dp)
                        .background(headerBandBg)
                        .skeinPressScale(headerInteraction, pressedScale = 0.99f)
                        .semantics {
                            contentDescription = headerA11yLabel
                            role = Role.Button
                        }
                        .clickable(
                            interactionSource = headerInteraction,
                            indication = null,
                            role = Role.Button,
                        ) { updateExpanded(!isExpanded) }
                        .padding(horizontal = 8.dp, vertical = 6.dp),
                ) {
                    val isNarrowHeader = maxWidth < 360.dp
                    if (!isNarrowHeader) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(Space1),
                        ) {
                            Text(
                                text = directionBadgeText,
                                color = directionFg,
                                style = SkeinChatTypography.peerMeta,
                                fontWeight = FontWeight.Bold,
                                maxLines = 1,
                                softWrap = false,
                                modifier = Modifier
                                    .clip(RoundedCornerShape(RadiusSM))
                                    .background(directionBg)
                                    .padding(horizontal = 5.dp, vertical = 1.dp),
                            )
                            if (isBroadcastDir) {
                                Surface(
                                    shape = RoundedCornerShape(RadiusSM),
                                    color = tokens.cardBg,
                                    border = BorderStroke(1.dp, tokens.hairlineBorder),
                                ) {
                                    Text(
                                        text = skeinString(SkeinStr.peer_card_broadcast_chip),
                                        color = colors.textMuted,
                                        style = SkeinChatTypography.peerMeta,
                                        fontWeight = FontWeight.Bold,
                                        maxLines = 1,
                                        softWrap = false,
                                        modifier = Modifier.padding(horizontal = 5.dp, vertical = 1.dp),
                                    )
                                }
                            }
                            Surface(
                                shape = RoundedCornerShape(RadiusSM),
                                color = kindTint.copy(alpha = 0.14f),
                                border = BorderStroke(1.dp, kindTint.copy(alpha = 0.35f)),
                            ) {
                                Text(
                                    text = kindLabel,
                                    color = kindTint,
                                    style = SkeinChatTypography.peerMeta,
                                    fontWeight = FontWeight.Bold,
                                    maxLines = 1,
                                    softWrap = false,
                                    modifier = Modifier.padding(horizontal = 5.dp, vertical = 1.dp),
                                )
                            }
                            if (showCounterpartLogo) {
                                BrandLogo(
                                    brand = resolveHarnessBrand(counterpart.harness),
                                    size = 12.dp,
                                )
                            }
                            Text(
                                text = counterpartTag,
                                color = colors.text,
                                style = SkeinChatTypography.peerTag,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f),
                            )
                            if (statusMicroCue.isNotEmpty()) {
                                Text(
                                    text = statusMicroCue,
                                    color = colors.textMuted,
                                    style = SkeinChatTypography.peerMeta,
                                    maxLines = 1,
                                    softWrap = false,
                                )
                            }
                            if (hopDepthText.isNotEmpty()) {
                                Text(
                                    text = "· $hopDepthText",
                                    color = colors.textMuted,
                                    style = SkeinChatTypography.peerMeta.copy(fontFeatureSettings = "tnum"),
                                    maxLines = 1,
                                    softWrap = false,
                                )
                            }
                            if (clockTimeText.isNotEmpty()) {
                                Text(
                                    text = clockTimeText,
                                    color = colors.textMuted,
                                    style = SkeinChatTypography.peerMeta.copy(fontFeatureSettings = "tnum"),
                                    maxLines = 1,
                                    softWrap = false,
                                )
                            }
                            Icon(
                                imageVector = Icons.Outlined.ExpandMore,
                                contentDescription = null,
                                tint = colors.textMuted,
                                modifier = Modifier
                                    .size(15.dp)
                                    .rotate(chevronRotation),
                            )
                        }
                    } else {
                        Column(
                            modifier = Modifier.fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(3.dp),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(Space1),
                            ) {
                                Text(
                                    text = directionBadgeText,
                                    color = directionFg,
                                    style = SkeinChatTypography.peerMeta,
                                    fontWeight = FontWeight.Bold,
                                    maxLines = 1,
                                    softWrap = false,
                                    modifier = Modifier
                                        .clip(RoundedCornerShape(RadiusSM))
                                        .background(directionBg)
                                        .padding(horizontal = 5.dp, vertical = 1.dp),
                                )
                                if (isBroadcastDir) {
                                    Surface(
                                        shape = RoundedCornerShape(RadiusSM),
                                        color = tokens.cardBg,
                                        border = BorderStroke(1.dp, tokens.hairlineBorder),
                                    ) {
                                        Text(
                                            text = skeinString(SkeinStr.peer_card_broadcast_chip),
                                            color = colors.textMuted,
                                            style = SkeinChatTypography.peerMeta,
                                            fontWeight = FontWeight.Bold,
                                            maxLines = 1,
                                            softWrap = false,
                                            modifier = Modifier.padding(horizontal = 5.dp, vertical = 1.dp),
                                        )
                                    }
                                }
                                Surface(
                                    shape = RoundedCornerShape(RadiusSM),
                                    color = kindTint.copy(alpha = 0.14f),
                                    border = BorderStroke(1.dp, kindTint.copy(alpha = 0.35f)),
                                ) {
                                    Text(
                                        text = kindLabel,
                                        color = kindTint,
                                        style = SkeinChatTypography.peerMeta,
                                        fontWeight = FontWeight.Bold,
                                        maxLines = 1,
                                        softWrap = false,
                                        modifier = Modifier.padding(horizontal = 5.dp, vertical = 1.dp),
                                    )
                                }
                                Spacer(modifier = Modifier.weight(1f))
                                if (clockTimeText.isNotEmpty()) {
                                    Text(
                                        text = clockTimeText,
                                        color = colors.textMuted,
                                        style = SkeinChatTypography.peerMeta.copy(fontFeatureSettings = "tnum"),
                                        maxLines = 1,
                                        softWrap = false,
                                    )
                                }
                                Icon(
                                    imageVector = Icons.Outlined.ExpandMore,
                                    contentDescription = null,
                                    tint = colors.textMuted,
                                    modifier = Modifier
                                        .size(15.dp)
                                        .rotate(chevronRotation),
                                )
                            }
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(Space1),
                            ) {
                                if (showCounterpartLogo) {
                                    BrandLogo(
                                        brand = resolveHarnessBrand(counterpart.harness),
                                        size = 12.dp,
                                    )
                                }
                                Text(
                                    text = counterpartTag,
                                    color = colors.text,
                                    style = SkeinChatTypography.peerTag,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f),
                                )
                                if (statusMicroCue.isNotEmpty()) {
                                    Text(
                                        text = statusMicroCue,
                                        color = colors.textMuted,
                                        style = SkeinChatTypography.peerMeta,
                                        maxLines = 1,
                                        softWrap = false,
                                    )
                                }
                                if (hopDepthText.isNotEmpty()) {
                                    Text(
                                        text = "· $hopDepthText",
                                        color = colors.textMuted,
                                        style = SkeinChatTypography.peerMeta.copy(fontFeatureSettings = "tnum"),
                                        maxLines = 1,
                                        softWrap = false,
                                    )
                                }
                            }
                        }
                    }
                }

                if (isOutgoing) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(1.dp)
                            .drawBehind {
                                drawLine(
                                    color = outgoingBorder,
                                    start = Offset(0f, size.height / 2f),
                                    end = Offset(size.width, size.height / 2f),
                                    strokeWidth = 1.dp.toPx(),
                                    pathEffect = PathEffect.dashPathEffect(
                                        intervals = floatArrayOf(3.dp.toPx(), 2.5.dp.toPx()),
                                        phase = 0f,
                                    ),
                                )
                            },
                    )
                } else {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(1.dp)
                            .background(tokens.hairlineBorder),
                    )
                }

                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .background(tokens.cardBg)
                        .padding(
                            horizontal = 10.dp,
                            vertical = if (isExpanded) 7.dp else 5.dp,
                        ),
                    verticalArrangement = Arrangement.spacedBy(Space1),
                ) {
                    if (isExpanded) {
                    // Route header: [FromLogo] FromTitle [FromBranch] ──◆──› [ToLogo] ToTitle/All peers [ToBranch]
                    val routeA11yLabel = skeinString(SkeinStr.peer_card_route_label, fromTitle, routeDestLabel)
                    FlowRow(
                        modifier = Modifier
                            .fillMaxWidth()
                            .semantics(mergeDescendants = true) {
                                contentDescription = routeA11yLabel
                            },
                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                        verticalArrangement = Arrangement.spacedBy(3.dp),
                        itemVerticalAlignment = Alignment.CenterVertically,
                    ) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(3.dp),
                        ) {
                            if (fromParticipant.harness.isNotBlank()) {
                                BrandLogo(
                                    brand = resolveHarnessBrand(fromParticipant.harness),
                                    size = 12.dp,
                                )
                            }
                            Text(
                                text = fromTitle,
                                color = colors.textMuted,
                                style = SkeinChatTypography.peerMeta,
                                fontWeight = FontWeight.Medium,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        if (isGitProject && fromParticipant.branch.isNotBlank()) {
                            PeerBranchPill(branch = fromParticipant.branch)
                        }
                        if (fromCurrent) {
                            PeerThisThreadChip()
                        }
                        PeerRouteBridge(
                            lineColor = routeLineColor,
                            shuttleColor = routeShuttleColor,
                            broadcast = isBroadcast,
                            shuttleProgress = if (reducedMotion) 1f else shuttleAnim.value,
                        )
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(3.dp),
                        ) {
                            if (!isBroadcast && toParticipant != null && toParticipant.harness.isNotBlank()) {
                                BrandLogo(
                                    brand = resolveHarnessBrand(toParticipant.harness),
                                    size = 12.dp,
                                )
                            }
                            Text(
                                text = routeDestLabel,
                                color = colors.textMuted,
                                style = SkeinChatTypography.peerMeta,
                                fontWeight = FontWeight.Medium,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        if (isGitProject && !isBroadcast && toParticipant != null && toParticipant.branch.isNotBlank()) {
                            PeerBranchPill(branch = toParticipant.branch)
                        }
                        if (toCurrent) {
                            PeerThisThreadChip()
                        }
                    }
                    }

                    // Stitched Reply-To quote ribbon — always visible (collapsed and expanded).
                    if (hasReplyRef) {
                        val quoteInteraction = remember { MutableInteractionSource() }
                        Surface(
                            modifier = Modifier
                                .fillMaxWidth()
                                .then(
                                    if (replyParentAvailable) {
                                        Modifier
                                            .defaultMinSize(minHeight = 44.dp)
                                            .skeinPressScale(quoteInteraction, pressedScale = 0.99f)
                                            .semantics { role = Role.Button }
                                            .clickable(
                                                interactionSource = quoteInteraction,
                                                indication = null,
                                                role = Role.Button,
                                            ) { onJumpToPeerMessage(message.replyToId.trim()) }
                                    } else {
                                        Modifier
                                    },
                                ),
                            shape = RoundedCornerShape(RadiusMD),
                            color = tokens.trayBg,
                        ) {
                            Box(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .peerQuoteStitchBorder(quoteStitchColor)
                                    .padding(start = 11.dp, end = 8.dp, top = 3.dp, bottom = 3.dp),
                                contentAlignment = Alignment.CenterStart,
                            ) {
                                Text(
                                    text = replyQuoteText,
                                    color = colors.textMuted,
                                    style = peerQuoteStyle,
                                    maxLines = if (isExpanded) 2 else 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }
                    }

                    // Collapsed preview / expanded Markdown body, both on the main CardBg reading surface.
                    if (!isExpanded) {
                        if (summary.isNotEmpty()) {
                            val previewInteraction = remember { MutableInteractionSource() }
                            Text(
                                text = summary,
                                color = colors.text,
                                style = peerBodyStyle,
                                maxLines = 2,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clickable(
                                        interactionSource = previewInteraction,
                                        indication = null,
                                    ) { updateExpanded(true) },
                            )
                        }
                        if (searchSnippet != null) {
                            Surface(
                                modifier = Modifier.fillMaxWidth(),
                                shape = RoundedCornerShape(RadiusMD),
                                color = tokens.trayBg,
                            ) {
                                Text(
                                    text = buildSearchHighlightedText(
                                        text = searchSnippet,
                                        query = searchQuery,
                                        highlightBg = highlightBg,
                                        highlightFg = colors.text,
                                    ),
                                    color = colors.text,
                                    style = peerQuoteStyle,
                                    maxLines = 2,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp),
                                )
                            }
                        }
                    } else if (message.body.isNotBlank()) {
                        if (searchQuery.isNotBlank() && searchSnippet != null) {
                            Surface(
                                modifier = Modifier.fillMaxWidth(),
                                shape = RoundedCornerShape(RadiusMD),
                                color = tokens.trayBg,
                            ) {
                                Text(
                                    text = buildSearchHighlightedText(
                                        text = searchSnippet,
                                        query = searchQuery,
                                        highlightBg = highlightBg,
                                        highlightFg = colors.text,
                                    ),
                                    color = colors.text,
                                    style = peerQuoteStyle,
                                    maxLines = 2,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp),
                                )
                            }
                        }
                        MarkdownText(
                            markdown = message.body.trim(),
                            linkContext = linkContext,
                            onLinkClick = onLinkClick,
                            compactBody = true,
                            onLoadWorkspaceImage = onLoadWorkspaceImage,
                            imageCacheScopeKey = imageCacheScopeKey,
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }

                    // Artifact chips with folded-corner file glyph + muted text (Desktop parity)
                    if (isExpanded && message.artifacts.isNotEmpty()) {
                        Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                            Text(
                                text = skeinString(SkeinStr.peer_artifacts_label),
                                color = colors.textMuted,
                                style = SkeinChatTypography.peerMeta,
                            )
                            FlowRow(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(Space1),
                                verticalArrangement = Arrangement.spacedBy(Space1),
                            ) {
                                message.artifacts.forEach { artifact ->
                                    Surface(
                                        shape = RoundedCornerShape(RadiusSM),
                                        color = tokens.trayBg,
                                        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                                    ) {
                                        Row(
                                            modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                                        ) {
                                            PeerFileGlyph(color = colors.textMuted)
                                            Text(
                                                text = artifact,
                                                color = colors.textMuted,
                                                style = SkeinChatTypography.peerMeta,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                        }
                                    }
                                }
                            }
                        }
                    }

                    // Footer row: quiet hop/time meta on the left + StatusPlan Jump CTA on the right
                    if (isExpanded && (footerMeta.isNotEmpty() || showJumpRow)) {
                        Column(
                            modifier = Modifier.fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(2.dp),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(Space1),
                            ) {
                                if (footerMeta.isNotEmpty()) {
                                    Text(
                                        text = footerMeta,
                                        color = colors.textMuted,
                                        style = SkeinChatTypography.peerMeta,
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
                                            .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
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
                                                modifier = Modifier.padding(horizontal = 9.dp, vertical = 4.dp),
                                                verticalAlignment = Alignment.CenterVertically,
                                                horizontalArrangement = Arrangement.spacedBy(4.dp),
                                            ) {
                                                Icon(
                                                    imageVector = Icons.AutoMirrored.Outlined.CallMade,
                                                    contentDescription = null,
                                                    modifier = Modifier.size(12.dp),
                                                )
                                                Text(
                                                    text = skeinString(SkeinStr.peer_jump_to_thread),
                                                    style = peerQuoteStyle,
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
                                    style = SkeinChatTypography.peerQuote,
                                    maxLines = 2,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }
                    }

                    if (isExpanded) {
                        SkeinExpandedCollapseFooter(onCollapse = { updateExpanded(false) })
                    }
                }
                effectiveReplies?.takeIf { it.count > 0 }?.let { replies ->
                    PeerRepliesReceipt(
                        summary = replies,
                        currentSessionId = currentId,
                        fallbackPeer = fallbackPeer,
                        expanded = isExpanded,
                        onJump = { targetId -> onJumpToPeerMessage(targetId.trim()) },
                    )
                }
            }
        }
    }
}

@Composable
private fun PeerThisThreadChip() {
    val colors = SkeinTheme.colors
    val accent = colors.accent
    Surface(
        shape = RoundedCornerShape(RadiusSM),
        color = accent,
    ) {
        Text(
            text = skeinString(SkeinStr.peer_card_this_thread),
            color = contrastInk(accent),
            style = SkeinChatTypography.peerMeta,
            fontWeight = FontWeight.Bold,
            maxLines = 1,
            softWrap = false,
            modifier = Modifier.padding(horizontal = 5.dp, vertical = 1.dp),
        )
    }
}

@Composable
private fun PeerRepliesReceipt(
    summary: PeerRepliesSummary,
    currentSessionId: String,
    fallbackPeer: String,
    expanded: Boolean,
    onJump: (String) -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val interaction = remember { MutableInteractionSource() }
    val countLabel = if (summary.count == 1) {
        skeinString(SkeinStr.peer_card_replies_count_one)
    } else {
        skeinString(SkeinStr.peer_card_replies_count, summary.count.toString())
    }
    val sender = when {
        summary.latestSenderId.trim().isNotEmpty() && summary.latestSenderId.trim() == currentSessionId.trim() ->
            skeinString(SkeinStr.peer_card_you)
        summary.latestSenderTag.trim().isNotEmpty() -> summary.latestSenderTag.trim()
        else -> "[$fallbackPeer]"
    }
    val preview = summary.latestPreview.trim()
    val clickable = summary.latestMessageId.trim().isNotEmpty()
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .background(tokens.trayBg),
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(1.dp)
                .background(tokens.hairlineBorder),
        )
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 44.dp)
                .semantics {
                    contentDescription = "↩ $countLabel · $sender"
                    if (clickable) role = Role.Button
                }
                .clickable(
                    enabled = clickable,
                    interactionSource = interaction,
                    indication = null,
                    role = Role.Button,
                ) { onJump(summary.latestMessageId) }
                .padding(horizontal = 10.dp, vertical = 6.dp),
            verticalArrangement = Arrangement.spacedBy(2.dp, Alignment.CenterVertically),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(Space1),
            ) {
                Text(
                    text = "↩",
                    color = tokens.statusDone,
                    style = SkeinChatTypography.peerMeta,
                    fontWeight = FontWeight.Bold,
                    maxLines = 1,
                    softWrap = false,
                )
                Text(
                    text = countLabel,
                    color = colors.text,
                    style = SkeinChatTypography.peerMeta,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    softWrap = false,
                )
                Text(
                    text = "· $sender",
                    color = colors.textMuted,
                    style = SkeinChatTypography.peerMeta,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
            }
            if (preview.isNotEmpty()) {
                Text(
                    text = preview,
                    color = colors.text,
                    style = SkeinTheme.chatStyle(SkeinChatTypography.peerQuote),
                    maxLines = if (expanded) 2 else 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

@Composable
private fun PeerBranchPill(branch: String) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        shape = RoundedCornerShape(RadiusSM),
        color = tokens.trayBg,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Text(
            text = branch,
            color = colors.textMuted,
            style = SkeinChatTypography.peerMeta,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.padding(horizontal = 5.dp, vertical = 1.dp),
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

private data class PeerCardComputedColors(
    val incomingBorder: Color,
    val outgoingBorder: Color,
    val gutterIn: Color,
    val gutterOut: Color,
    val quoteStitchColor: Color,
    val routeLineColor: Color,
    val routeShuttleColor: Color,
    val threadLive: Color,
)

@Composable
private fun peerKindStyle(kind: String): Pair<String, Color> {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val normalized = kind.trim().lowercase()
    return skeinString(resolvePeerKindLabelKey(normalized)) to peerKindTint(normalized, colors, tokens)
}
