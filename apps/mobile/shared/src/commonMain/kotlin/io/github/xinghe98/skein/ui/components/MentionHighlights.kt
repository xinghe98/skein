package io.github.xinghe98.skein.ui.components

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.input.OutputTransformation
import androidx.compose.foundation.text.input.TextFieldBuffer
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.OffsetMapping
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.text.input.TransformedText
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.platform.isImageContextAttachment
import io.github.xinghe98.skein.protocol.ContextAttachment
import io.github.xinghe98.skein.protocol.InlineAnnotation
import io.github.xinghe98.skein.protocol.ModelRoleRules
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ResolvedModelRole
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.ui.theme.SkeinColors
import io.github.xinghe98.skein.ui.theme.SkeinSurfaceTokens
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens

enum class MentionSpanKind {
    SESSION,
    ROLE,
    FILE,
    IMAGE,
}

data class MentionSpan(
    val start: Int,
    val end: Int,
    val kind: MentionSpanKind,
    val target: String,
    val label: String = "",
    val startLine: Int = 0,
)

data class MentionSessionRef(
    val id: String,
    val title: String = "",
)

data class MentionRoleRef(
    val name: String,
    val targetSummary: String = "",
)

data class MentionImageRef(
    val index: Int,
    val path: String,
    val label: String = "",
)

/**
 * Candidate lookup table mirroring `pkg/protocol/mentions.go:MentionLookup`.
 * Both composer live-highlighting and timeline user-bubble highlighting share this
 * deterministic matcher.
 */
data class MentionLookup(
    val pickedSessions: Map<String, MentionSessionRef> = emptyMap(),
    val sessionById: Map<String, MentionSessionRef> = emptyMap(),
    val sessionByLabel: Map<String, MentionSessionRef> = emptyMap(),
    val sessionByTitle: Map<String, MentionSessionRef> = emptyMap(),
    val sessionByRawTitle: Map<String, MentionSessionRef> = emptyMap(),
    val roles: Map<String, MentionRoleRef> = emptyMap(),
    val exactFiles: Map<String, String> = emptyMap(),
    val uniqueFileBase: Map<String, String> = emptyMap(),
    val images: Map<Int, MentionImageRef> = emptyMap(),
    val allowQuotedExtFallback: ((String) -> Boolean)? = null,
) {
    val isEmpty: Boolean
        get() = pickedSessions.isEmpty() &&
            sessionById.isEmpty() &&
            sessionByLabel.isEmpty() &&
            sessionByTitle.isEmpty() &&
            sessionByRawTitle.isEmpty() &&
            roles.isEmpty() &&
            exactFiles.isEmpty() &&
            uniqueFileBase.isEmpty() &&
            images.isEmpty() &&
            allowQuotedExtFallback == null

    companion object {
        val Empty: MentionLookup = MentionLookup()
    }
}

const val IMAGE_MENTION_PREFIX = "[Image #"

/**
 * Reports whether [text] could contain either an `@` mention or an inline
 * `[Image #N]` attachment reference. Mirrors `pkg/protocol.TextMayContainMention`.
 */
fun textMayContainMention(text: String): Boolean =
    text.contains('@') || text.contains(IMAGE_MENTION_PREFIX)

/**
 * Formats a 1-based attached-image ordinal as `[Image #N]`.
 * Mirrors `pkg/protocol.FormatImageMentionToken`.
 */
fun formatImageMentionToken(index: Int): String =
    if (index <= 0) "" else "[Image #$index]"

/**
 * Returns a list aligned with [attachments] where each entry holds the 1-based ordinal
 * among image attachments (1, 2, ...), or 0 for non-image items.
 * Mirrors `pkg/protocol.ImageAttachmentOrdinals`.
 */
fun imageAttachmentOrdinals(attachments: List<ContextAttachment>): List<Int> {
    if (attachments.isEmpty()) return emptyList()
    val out = ArrayList<Int>(attachments.size)
    var next = 0
    for (att in attachments) {
        if (isImageContextAttachment(att)) {
            next++
            out.add(next)
        } else {
            out.add(0)
        }
    }
    return out
}

/**
 * Finds the 1-based image ordinal for [target] in [attachments], matching by reference
 * equality first and falling back to same `kind`/`path`/`content`, or returning 0 if not
 * found or not an image.
 */
fun imageAttachmentOrdinal(
    attachments: List<ContextAttachment>,
    target: ContextAttachment,
): Int {
    if (attachments.isEmpty() || !isImageContextAttachment(target)) return 0
    var next = 0
    var fallbackOrdinal = 0
    for (att in attachments) {
        if (!isImageContextAttachment(att)) continue
        next++
        if (att === target) {
            return next
        }
        if (
            fallbackOrdinal == 0 &&
            att.kind.equals(target.kind, ignoreCase = true) &&
            att.path == target.path &&
            att.content == target.content
        ) {
            fallbackOrdinal = next
        }
    }
    return fallbackOrdinal
}

/**
 * Builds the 1-based [MentionImageRef] table for all image attachments in [attachments],
 * preserving attachment order so `[Image #N]` maps 1:1 to the Nth image chip.
 * Mirrors `pkg/protocol.BuildMentionImagesMap`.
 */
fun buildMentionImagesMap(attachments: List<ContextAttachment>): Map<Int, MentionImageRef> {
    if (attachments.isEmpty()) return emptyMap()
    val out = LinkedHashMap<Int, MentionImageRef>()
    var next = 0
    for (att in attachments) {
        if (!isImageContextAttachment(att)) continue
        next++
        val p = att.path.trim()
        val lbl = mentionPathDisplayBase(p).ifEmpty { p }
        out[next] = MentionImageRef(
            index = next,
            path = p,
            label = lbl,
        )
    }
    return out
}

private data class ParsedImageMentionToken(
    val ordinal: Int,
    val end: Int,
)

private fun parseImageMentionTokenAt(text: String, start: Int): ParsedImageMentionToken? {
    if (start < 0 || !text.startsWith(IMAGE_MENTION_PREFIX, startIndex = start)) {
        return null
    }
    val numStart = start + IMAGE_MENTION_PREFIX.length
    if (numStart >= text.length || text[numStart] !in '1'..'9') {
        return null
    }
    var i = numStart
    while (i < text.length && text[i] in '0'..'9' && i - numStart < 9) {
        i++
    }
    if (i >= text.length || text[i] != ']') {
        return null
    }
    val n = text.substring(numStart, i).toIntOrNull() ?: return null
    if (n <= 0) return null
    return ParsedImageMentionToken(ordinal = n, end = i + 1)
}

private fun isImageMentionNoLeadSpaceAfter(ch: Char): Boolean = when (ch) {
    '(', '[', '{', '（', '【', '「', '『', '《', '"', '\'', '“', '‘' -> true
    else -> false
}

private fun isImageMentionAbsorbTrailSpaceAfter(ch: Char): Boolean {
    if (isImageMentionNoLeadSpaceAfter(ch)) return true
    return when (ch) {
        '、', '，', '。', '；', '：', '！', '？' -> true
        else -> false
    }
}

private fun isImageMentionNoTrailSpaceBefore(ch: Char): Boolean = when (ch) {
    ')', ']', '}', ',', '.', ';', ':', '!', '?',
    '，', '。', '、', '；', '：', '！', '？',
    '）', '】', '」', '』', '》', '”', '’',
    -> true
    else -> false
}

private data class MentionFlexibleFenceLine(
    val quoteDepth: Int,
    val fenceChar: Char,
    val fenceLen: Int,
    val info: String,
)

private fun stripMentionBlockquotePrefix(line: String): Pair<Int, String> {
    var depth = 0
    var s = line
    while (true) {
        var i = 0
        while (i < s.length && i < 3 && s[i] == ' ') {
            i++
        }
        if (i < s.length && s[i] == '>') {
            depth++
            s = s.substring(i + 1)
            if (s.isNotEmpty() && s[0] == ' ') {
                s = s.substring(1)
            } else if (s.isNotEmpty() && s[0] == '\t') {
                s = "   " + s.substring(1)
            }
            continue
        }
        break
    }
    return depth to s
}

private fun parseMentionFlexibleFenceLine(line: String): MentionFlexibleFenceLine? {
    val (quoteDepth, rest) = stripMentionBlockquotePrefix(line)
    var i = 0
    while (i < rest.length && (rest[i] == ' ' || rest[i] == '\t')) {
        i++
    }
    if (i >= rest.length) return null
    val ch = rest[i]
    if (ch != '`' && ch != '~') return null
    var j = i
    while (j < rest.length && rest[j] == ch) {
        j++
    }
    val n = j - i
    if (n < 3) return null
    val tail = rest.substring(j)
    if (ch == '`' && tail.contains('`')) return null
    return MentionFlexibleFenceLine(
        quoteDepth = quoteDepth,
        fenceChar = ch,
        fenceLen = n,
        info = tail.trim(),
    )
}

private fun findClosingMentionBackticks(
    text: String,
    mask: BooleanArray,
    fromIndex: Int,
    tickCount: Int,
): Int {
    var pos = fromIndex
    while (pos < text.length) {
        if (mask[pos]) return -1
        // Blank line ends the paragraph so an unclosed backtick cannot pair across paragraphs.
        if (text[pos] == '\n') {
            var j = pos + 1
            while (j < text.length && (text[j] == ' ' || text[j] == '\t' || text[j] == '\r')) {
                j++
            }
            if (j < text.length && text[j] == '\n') {
                return -1
            }
        }
        if (text[pos] == '`') {
            var count = 0
            while (pos + count < text.length && !mask[pos + count] && text[pos + count] == '`') {
                count++
            }
            if (count == tickCount) {
                return pos
            }
            pos += count
            continue
        }
        pos++
    }
    return -1
}

/**
 * Returns a per-char mask marking characters inside fenced code blocks (` ``` ` / `~~~`)
 * and inline backtick code spans so code examples like `` `[Image #1]` `` or `` `@task` ``
 * are never highlighted or mutated. Mirrors `pkg/protocol/mentions.go:computeMentionCodeMask`.
 */
private fun computeMentionCodeMask(text: String): BooleanArray? {
    if (!text.contains('`') && !text.contains('~')) {
        return null
    }
    val mask = BooleanArray(text.length)

    // Pass 1: mask fenced code blocks (``` / ~~~), including inside blockquotes/lists.
    var inFence = false
    var fenceChar = '\u0000'
    var fenceLen = 0
    var fenceQuoteDepth = 0

    var lineStart = 0
    while (lineStart <= text.length) {
        val nlIdx = text.indexOf('\n', startIndex = lineStart)
        val lineEnd = if (nlIdx >= 0) nlIdx else text.length
        val nextStart = if (nlIdx >= 0) lineEnd + 1 else text.length + 1
        val line = text.substring(lineStart, lineEnd).removeSuffix("\r")

        val (qDepth, _) = stripMentionBlockquotePrefix(line)
        if (inFence && fenceQuoteDepth > 0 && qDepth < fenceQuoteDepth) {
            inFence = false
            fenceChar = '\u0000'
            fenceLen = 0
            fenceQuoteDepth = 0
        }

        val fence = parseMentionFlexibleFenceLine(line)
        if (fence != null) {
            if (!inFence) {
                inFence = true
                fenceChar = fence.fenceChar
                fenceLen = fence.fenceLen
                fenceQuoteDepth = fence.quoteDepth
                for (k in lineStart until lineEnd) {
                    mask[k] = true
                }
                lineStart = nextStart
                continue
            }
            if (
                fence.quoteDepth == fenceQuoteDepth &&
                fence.fenceChar == fenceChar &&
                fence.fenceLen >= fenceLen &&
                fence.info.isEmpty()
            ) {
                for (k in lineStart until lineEnd) {
                    mask[k] = true
                }
                inFence = false
                fenceChar = '\u0000'
                fenceLen = 0
                fenceQuoteDepth = 0
                lineStart = nextStart
                continue
            }
        }

        if (inFence) {
            for (k in lineStart until lineEnd) {
                mask[k] = true
            }
        }
        lineStart = nextStart
    }

    // Pass 2: mask inline backtick code spans outside fenced code blocks,
    // terminating span search at blank lines (paragraph boundaries) or fenced blocks.
    var i = 0
    while (i < text.length) {
        if (mask[i]) {
            i++
            continue
        }
        if (text[i] == '\\' && i + 1 < text.length && text[i + 1] == '`') {
            i += 2
            continue
        }
        if (text[i] == '`') {
            var ticks = 0
            while (i + ticks < text.length && !mask[i + ticks] && text[i + ticks] == '`') {
                ticks++
            }
            val closeIdx = findClosingMentionBackticks(text, mask, i + ticks, ticks)
            if (closeIdx >= 0) {
                for (k in i until closeIdx + ticks) {
                    mask[k] = true
                }
                i = closeIdx + ticks
                continue
            }
            i += ticks
            continue
        }
        i++
    }

    return mask
}

/**
 * Inserts one or more `[Image #N]` tokens into [value] at its selection with natural
 * spacing, clearing IME composition and placing the cursor right after the inserted text.
 * Mirrors `pkg/protocol.InsertImageMentionsAtRange`.
 */
fun insertImageMentionsAtSelection(
    value: TextFieldValue,
    ordinals: List<Int>,
): TextFieldValue {
    val text = value.text
    val rawStart = value.selection.start.coerceIn(0, text.length)
    val rawEnd = value.selection.end.coerceIn(0, text.length)
    val start = minOf(rawStart, rawEnd)
    val end = maxOf(rawStart, rawEnd)

    val tokens = ordinals.mapNotNull { ord ->
        formatImageMentionToken(ord).takeIf { it.isNotEmpty() }
    }
    if (tokens.isEmpty()) {
        return value
    }

    val before = text.substring(0, start)
    val after = text.substring(end)

    val needsLead = before.isNotEmpty() &&
        !before.last().isWhitespace() &&
        !isImageMentionNoLeadSpaceAfter(before.last())

    val needsTrail = if (after.isEmpty()) {
        true
    } else {
        !after.first().isWhitespace() &&
            !isImageMentionNoTrailSpaceBefore(after.first())
    }

    val insertion = buildString {
        if (needsLead) append(' ')
        tokens.forEachIndexed { idx, tok ->
            if (idx > 0) append(' ')
            append(tok)
        }
        if (needsTrail) append(' ')
    }
    val nextText = before + insertion + after
    val nextCursor = start + insertion.length
    return TextFieldValue(
        text = nextText,
        selection = TextRange(nextCursor),
        composition = null,
    )
}

/**
 * Deletes all `[Image #<removedOrdinal>]` tokens outside fenced/inline code blocks
 * (cleaning up redundant adjacent spaces) and shifts `[Image #k]` -> `[Image #(k-1)]`
 * for every `k > removedOrdinal` so inline indices stay 1:1 with remaining image attachments.
 * Mirrors `pkg/protocol.RemoveImageMentionAndRenumber`.
 */
fun removeImageMentionAndRenumber(
    value: TextFieldValue,
    removedOrdinal: Int,
): TextFieldValue {
    val text = value.text
    if (text.isEmpty() || removedOrdinal <= 0 || !text.contains(IMAGE_MENTION_PREFIX)) {
        return value
    }

    val cur = value.selection.end.coerceIn(0, text.length)
    val codeMask = computeMentionCodeMask(text)
    fun isInCode(idx: Int): Boolean =
        codeMask != null && idx in codeMask.indices && codeMask[idx]

    val out = StringBuilder(text.length)
    var outCursor = -1

    fun appendLiteral(segStart: Int, segEnd: Int) {
        if (segEnd <= segStart) {
            if (outCursor < 0 && cur == segStart) {
                outCursor = out.length
            }
            return
        }
        if (outCursor < 0 && cur in segStart..segEnd) {
            outCursor = out.length + (cur - segStart)
        }
        out.append(text, segStart, segEnd)
    }

    var pos = 0
    while (pos < text.length) {
        val tokStart = text.indexOf(IMAGE_MENTION_PREFIX, startIndex = pos)
        if (tokStart < 0) {
            appendLiteral(pos, text.length)
            break
        }
        if (isInCode(tokStart)) {
            val nextPos = tokStart + IMAGE_MENTION_PREFIX.length
            appendLiteral(pos, nextPos)
            pos = nextPos
            continue
        }
        val parsed = parseImageMentionTokenAt(text, tokStart)
        if (parsed == null || parsed.ordinal < removedOrdinal) {
            val nextPos = tokStart + IMAGE_MENTION_PREFIX.length
            appendLiteral(pos, nextPos)
            pos = nextPos
            continue
        }

        val ord = parsed.ordinal
        val tokEnd = parsed.end

        if (tokStart > pos) {
            appendLiteral(pos, tokStart)
        }

        if (ord == removedOrdinal) {
            val prevIsSpace = out.isNotEmpty() && out[out.length - 1] == ' '
            val atLineStart = out.isEmpty() || out[out.length - 1] == '\n'
            val prevAbsorbsTrailSpace = atLineStart ||
                (!prevIsSpace && out.isNotEmpty() && isImageMentionAbsorbTrailSpaceAfter(out[out.length - 1]))

            val nextIsSpace = tokEnd < text.length && text[tokEnd] == ' '
            val atLineEnd = tokEnd == text.length || text[tokEnd] == '\n' || text[tokEnd] == '\r'
            val nextAbsorbsLeadSpace = atLineEnd ||
                (!nextIsSpace && tokEnd < text.length && isImageMentionNoTrailSpaceBefore(text[tokEnd]))

            var delEnd = tokEnd
            if ((prevIsSpace && nextIsSpace) || (prevAbsorbsTrailSpace && nextIsSpace)) {
                delEnd++
            } else if (nextAbsorbsLeadSpace && prevIsSpace) {
                out.setLength(out.length - 1)
                if (outCursor > out.length) {
                    outCursor = out.length
                }
            }
            if (outCursor < 0 && cur in tokStart..delEnd) {
                outCursor = out.length
            }
            pos = delEnd
            continue
        }

        // ord > removedOrdinal -> decrement by 1.
        val rep = formatImageMentionToken(ord - 1)
        val repStart = out.length
        out.append(rep)
        if (outCursor < 0 && cur in tokStart..tokEnd) {
            outCursor = if (cur == tokStart) repStart else out.length
        }
        pos = tokEnd
    }

    if (outCursor < 0) {
        outCursor = out.length
    }
    val res = out.toString()
    if (res == text) {
        return value
    }
    return TextFieldValue(
        text = res,
        selection = TextRange(outCursor.coerceIn(0, res.length)),
        composition = null,
    )
}

private val WHITESPACE_RUN_REGEX = Regex("""\s+""")

fun sanitizeSessionMentionLabel(raw: String, fallbackId: String = ""): String {
    val replaced = raw
        .replace('\r', ' ')
        .replace('\n', ' ')
        .replace('[', ' ')
        .replace(']', ' ')
        .trim()
    if (replaced.isNotEmpty()) {
        return replaced.split(WHITESPACE_RUN_REGEX).filter { it.isNotEmpty() }.joinToString(" ")
    }
    return fallbackId.trim()
}

fun shortSessionMentionId(sessionId: String): String {
    val id = sessionId.trim()
    return if (id.length <= 8) id else id.takeLast(6)
}

/**
 * Reports whether [ch] is a CJK / East-Asian script character that acts as a natural
 * word boundary around ASCII `@role`, `@file`, and `@[session]` mentions
 * (e.g. `邀请@task一起做商议` or `请看@app.go这个文件`).
 */
fun isCjkWordChar(ch: Char): Boolean {
    val code = ch.code
    return code in 0x4E00..0x9FFF ||
        code in 0x3400..0x4DBF ||
        code in 0xF900..0xFAFF ||
        code in 0x3040..0x309F ||
        code in 0x30A0..0x30FF ||
        code in 0xAC00..0xD7AF
}

private fun isPunctuationOrSymbol(ch: Char): Boolean = when (ch.category) {
    CharCategory.DASH_PUNCTUATION,
    CharCategory.START_PUNCTUATION,
    CharCategory.END_PUNCTUATION,
    CharCategory.CONNECTOR_PUNCTUATION,
    CharCategory.OTHER_PUNCTUATION,
    CharCategory.INITIAL_QUOTE_PUNCTUATION,
    CharCategory.FINAL_QUOTE_PUNCTUATION,
    CharCategory.MATH_SYMBOL,
    CharCategory.CURRENCY_SYMBOL,
    CharCategory.MODIFIER_SYMBOL,
    CharCategory.OTHER_SYMBOL,
    -> true
    else -> false
}

/**
 * Reports whether [ch] may legally precede `@` for a mention.
 * Rejects email/path/bracket prefixes (`a@task.com`, `dev@review`, `dir/@task`, `[@task]`)
 * while permitting whitespace, CJK word characters, and other punctuation/symbols.
 */
fun isMentionPrefixBoundary(ch: Char): Boolean {
    if (ch.isWhitespace() || isCjkWordChar(ch)) return true
    when (ch) {
        '[', '_', '-', '/', '\\', '.', '@' -> return false
    }
    if (ch.isLetterOrDigit()) return false
    return isPunctuationOrSymbol(ch)
}

fun isRoleMentionSlugChar(ch: Char): Boolean =
    (ch in 'a'..'z') || (ch in 'A'..'Z') || (ch in '0'..'9') || ch == '_' || ch == '-'

/**
 * Reports whether [ch] may immediately follow `@<role>`.
 * Rejects path/extension continuations (`@task/foo.go`, `@task.go`, `@task.com`)
 * and ASCII word continuations while permitting whitespace, CJK word characters,
 * and punctuation/symbols.
 */
fun isRoleMentionSuffixBoundary(ch: Char): Boolean {
    if (ch.isWhitespace() || isCjkWordChar(ch)) return true
    when (ch) {
        '/', '\\', '.', '@', '_', '-' -> return false
    }
    if (ch.isLetterOrDigit()) return false
    return isPunctuationOrSymbol(ch)
}

/**
 * Reports whether [ch] may precede `@[` or `@"`.
 */
fun isBracketMentionPrefixBoundary(ch: Char): Boolean {
    if (ch.isWhitespace() || isCjkWordChar(ch)) return true
    when (ch) {
        '(', '[', '{', ',', ';', ':' -> return true
    }
    if (ch.isLetterOrDigit()) return false
    return isPunctuationOrSymbol(ch)
}

internal fun isFileMentionStopChar(ch: Char): Boolean {
    if (ch.isWhitespace()) return true
    return when (ch) {
        '"', '\'', '`', '[', ']', '(', ')', '{', '}', '<', '>',
        '，', '。', '、', '；', '：', '！', '？',
        '（', '）', '【', '】', '《', '》', '「', '」', '『', '』',
        '“', '”', '‘', '’',
        -> true
        else -> false
    }
}

internal fun trimMentionTrailingAsciiPunctuation(raw: String): String =
    raw.trimEnd { ch -> ch in ",.;:!?)]}" }

internal fun normalizeMentionFilePath(raw: String): String =
    raw.trim().replace('\\', '/').removePrefix("./")

fun isMentionDirPath(raw: String): Boolean =
    normalizeMentionFilePath(raw).endsWith("/")

fun mentionPathDisplayBase(raw: String): String {
    val clean = normalizeMentionFilePath(raw)
    if (clean.isEmpty()) return ""
    if (clean.endsWith("/")) {
        val trimmed = clean.trimEnd('/')
        if (trimmed.isEmpty()) return "/"
        val b = trimmed.substringAfterLast('/')
        return if (b.isEmpty() || b == ".") clean else "$b/"
    }
    val b = clean.substringAfterLast('/')
    return if (b.isEmpty() || b == ".") clean else b
}

fun extractWorkspaceDirectories(files: Iterable<String>): List<String> {
    val seen = LinkedHashSet<String>()
    for (raw in files) {
        val clean = normalizeMentionFilePath(raw)
        if (clean.isEmpty() || clean == "." || clean == "..") continue
        var cur = clean.trimEnd('/')
        if (clean.endsWith("/") && cur.isNotEmpty() && cur != "." && cur != "..") {
            seen += "$cur/"
        }
        while (true) {
            val idx = cur.lastIndexOf('/')
            if (idx <= 0) break
            cur = cur.substring(0, idx)
            if (cur.isEmpty() || cur == "." || cur == "..") break
            seen += "$cur/"
        }
    }
    return seen.sorted()
}

private fun pathBase(cleanPath: String): String {
    val trimmed = cleanPath.trimEnd('/')
    if (trimmed.isEmpty()) return ""
    return trimmed.substringAfterLast('/')
}

private data class ParsedMentionLineSuffix(
    val basePath: String,
    val startLine: Int,
    val suffixLen: Int,
)

private fun parseOptionalMentionLineSuffix(cand: String): ParsedMentionLineSuffix {
    val colon = cand.lastIndexOf(':')
    if (colon <= 0 || colon >= cand.length - 1) {
        return ParsedMentionLineSuffix(cand, 0, 0)
    }
    var tail = cand.substring(colon + 1)
    if (tail.length > 1 && (tail[0] == 'L' || tail[0] == 'l')) {
        tail = tail.substring(1)
    }
    if (tail.isEmpty() || !tail.all { it in '0'..'9' }) {
        return ParsedMentionLineSuffix(cand, 0, 0)
    }
    val lineNum = tail.toIntOrNull() ?: return ParsedMentionLineSuffix(cand, 0, 0)
    if (lineNum <= 0) {
        return ParsedMentionLineSuffix(cand, 0, 0)
    }
    return ParsedMentionLineSuffix(
        basePath = cand.substring(0, colon),
        startLine = lineNum,
        suffixLen = cand.length - colon,
    )
}

private data class UnquotedFileMatch(
    val matchedPath: String,
    val startLine: Int,
    val consumedLen: Int,
)

/**
 * Resolves all `[Image #N]`, `@[session]`, `@"file"`, `@role`, `@sessionID`, and `@file`
 * mentions in [text] against [lookup], returning non-overlapping spans sorted by `start`
 * ascending. Exact precedence mirrors `pkg/protocol/mentions.go:FindMentionSpans`:
 * image mentions -> bracketed sessions -> quoted files -> roles -> unbracketed session IDs -> unquoted files.
 */
fun findMentionSpans(text: String, lookup: MentionLookup): List<MentionSpan> {
    val hasAt = text.contains('@')
    val hasImages = lookup.images.isNotEmpty() && text.contains(IMAGE_MENTION_PREFIX)
    if (text.isEmpty() || lookup.isEmpty || (!hasAt && !hasImages)) {
        return emptyList()
    }

    val codeMask = computeMentionCodeMask(text)
    fun isInCode(idx: Int): Boolean =
        codeMask != null && idx in codeMask.indices && codeMask[idx]

    val remaining = text.toCharArray()
    fun maskRange(start: Int, end: Int) {
        val limit = end.coerceAtMost(remaining.size)
        for (i in start until limit) {
            if (remaining[i] != '\n' && remaining[i] != '\r') {
                remaining[i] = ' '
            }
        }
    }

    val spans = ArrayList<MentionSpan>()

    // 0.5. Resolve `[Image #N]` inline references against attached images (1..N)
    // outside fenced/inline code blocks and mask matched spans.
    if (hasImages) {
        var pos = 0
        while (pos < text.length) {
            val start = text.indexOf(IMAGE_MENTION_PREFIX, startIndex = pos)
            if (start < 0) break
            if (isInCode(start)) {
                pos = start + IMAGE_MENTION_PREFIX.length
                continue
            }
            val parsed = parseImageMentionTokenAt(text, start)
            if (parsed == null) {
                pos = start + IMAGE_MENTION_PREFIX.length
                continue
            }
            val ref = lookup.images[parsed.ordinal]
            if (ref != null) {
                spans += MentionSpan(
                    start = start,
                    end = parsed.end,
                    kind = MentionSpanKind.IMAGE,
                    target = ref.path,
                    label = ref.label,
                )
                maskRange(start, parsed.end)
            }
            pos = parsed.end
        }
        if (!hasAt) {
            return spans
        }
    }

    fun addSession(start: Int, end: Int, ref: MentionSessionRef) {
        val id = ref.id.trim()
        if (id.isEmpty()) return
        var title = ref.title.trim()
        if (title.isEmpty()) {
            title = lookup.sessionById[id.lowercase()]?.title?.trim().orEmpty()
        }
        if (title.isEmpty()) {
            title = id
        }
        spans += MentionSpan(
            start = start,
            end = end,
            kind = MentionSpanKind.SESSION,
            target = id,
            label = title,
        )
    }

    fun addFile(start: Int, end: Int, matchedPath: String, startLine: Int) {
        val trimmed = matchedPath.trim()
        if (trimmed.isEmpty()) return
        spans += MentionSpan(
            start = start,
            end = end,
            kind = MentionSpanKind.FILE,
            target = trimmed,
            label = mentionPathDisplayBase(trimmed),
            startLine = startLine,
        )
    }

    fun addRole(start: Int, end: Int, ref: MentionRoleRef) {
        val name = ModelRoleRules.canonicalRoleName(ref.name)
        if (name.isEmpty()) return
        spans += MentionSpan(
            start = start,
            end = end,
            kind = MentionSpanKind.ROLE,
            target = name,
            label = ref.targetSummary.trim(),
        )
    }

    // 1. Resolve bracketed @[...] session mentions and mask matched spans.
    run {
        var pos = 0
        while (pos < text.length) {
            val start = text.indexOf("@[", startIndex = pos)
            if (start < 0) break
            if (isInCode(start)) {
                pos = start + 2
                continue
            }
            if (start > 0 && !isBracketMentionPrefixBoundary(text[start - 1])) {
                pos = start + 2
                continue
            }
            var searchEnd = text.length
            for (k in start + 2 until text.length) {
                if (text[k] == '\r' || text[k] == '\n') {
                    searchEnd = k
                    break
                }
            }
            val closeIdx = text.indexOf(']', startIndex = start + 2)
            if (closeIdx < 0 || closeIdx >= searchEnd) {
                pos = start + 2
                continue
            }
            val end = closeIdx + 1
            val inner = text.substring(start + 2, closeIdx)
            val tok = text.substring(start, end)
            val picked = lookup.pickedSessions[tok]?.takeIf { it.id.isNotBlank() }
            val matchedRef = if (picked != null) {
                picked
            } else {
                val innerSanLower = sanitizeSessionMentionLabel(inner).lowercase()
                val innerRawLower = inner.trim().lowercase()
                when {
                    innerSanLower.isNotEmpty() && lookup.sessionByLabel[innerSanLower]?.id?.isNotBlank() == true ->
                        lookup.sessionByLabel[innerSanLower]
                    innerSanLower.isNotEmpty() && lookup.sessionByTitle[innerSanLower]?.id?.isNotBlank() == true ->
                        lookup.sessionByTitle[innerSanLower]
                    innerRawLower.isNotEmpty() && lookup.sessionByRawTitle[innerRawLower]?.id?.isNotBlank() == true ->
                        lookup.sessionByRawTitle[innerRawLower]
                    innerRawLower.isNotEmpty() && lookup.sessionById[innerRawLower]?.id?.isNotBlank() == true ->
                        lookup.sessionById[innerRawLower]
                    else -> null
                }
            }
            if (matchedRef != null) {
                addSession(start, end, matchedRef)
                maskRange(start, end)
            }
            pos = end
        }
    }

    // 1.5. Resolve quoted @"..." file mentions before role and unquoted file scanning.
    run {
        val remStr = remaining.concatToString()
        var pos = 0
        while (pos < remStr.length) {
            val start = remStr.indexOf("@\"", startIndex = pos)
            if (start < 0) break
            if (isInCode(start)) {
                pos = start + 2
                continue
            }
            if (start > 0 && !isBracketMentionPrefixBoundary(remStr[start - 1])) {
                pos = start + 2
                continue
            }
            var searchEnd = remStr.length
            for (k in start + 2 until remStr.length) {
                if (remStr[k] == '\r' || remStr[k] == '\n') {
                    searchEnd = k
                    break
                }
            }
            val closeIdx = remStr.indexOf('"', startIndex = start + 2)
            if (closeIdx < 0 || closeIdx >= searchEnd) {
                pos = start + 2
                continue
            }
            val end = closeIdx + 1
            val inner = remStr.substring(start + 2, closeIdx)
            val clean = normalizeMentionFilePath(inner)
            val matched = if (clean.isNotEmpty()) {
                lookup.exactFiles[clean]
                    ?: lookup.uniqueFileBase[clean]
                    ?: if (
                        lookup.allowQuotedExtFallback != null &&
                        !clean.startsWith("../") &&
                        clean != ".." &&
                        lookup.allowQuotedExtFallback.invoke(pathBase(clean))
                    ) {
                        clean
                    } else {
                        ""
                    }
            } else {
                ""
            }
            if (matched.isNotEmpty()) {
                addFile(start, end, matched, 0)
                maskRange(start, end)
            }
            pos = end
        }
    }

    // Mask all fenced code blocks and inline backtick code spans before scanning
    // unbracketed @role, @sessionID, and @file mentions.
    if (codeMask != null) {
        for (idx in codeMask.indices) {
            if (codeMask[idx] && remaining[idx] != '\n' && remaining[idx] != '\r') {
                remaining[idx] = ' '
            }
        }
    }

    // 1.75. Resolve standalone @<role> mentions against configured & available non-default roles.
    if (lookup.roles.isNotEmpty()) {
        val roleScan = remaining.concatToString()
        var pos = 0
        while (pos < roleScan.length) {
            val atIdx = roleScan.indexOf('@', startIndex = pos)
            if (atIdx < 0) break
            // Skip unmatched single-line @[...] or @"..." spans so inner text cannot match @role.
            if (atIdx + 1 < roleScan.length && (roleScan[atIdx + 1] == '[' || roleScan[atIdx + 1] == '"')) {
                val closeCh = if (roleScan[atIdx + 1] == '"') '"' else ']'
                val closeIdx = roleScan.indexOf(closeCh, startIndex = atIdx + 2)
                if (closeIdx >= 0 && !roleScan.substring(atIdx + 2, closeIdx).any { it == '\r' || it == '\n' }) {
                    pos = closeIdx + 1
                    continue
                }
            }
            if (atIdx > 0 && !isMentionPrefixBoundary(roleScan[atIdx - 1])) {
                pos = atIdx + 1
                continue
            }
            val slugStart = atIdx + 1
            var slugEnd = slugStart
            while (slugEnd < roleScan.length && isRoleMentionSlugChar(roleScan[slugEnd])) {
                slugEnd++
            }
            if (slugEnd == slugStart) {
                pos = atIdx + 1
                continue
            }
            if (slugEnd < roleScan.length && !isRoleMentionSuffixBoundary(roleScan[slugEnd])) {
                pos = slugEnd
                continue
            }
            val candSlug = ModelRoleRules.canonicalRoleName(roleScan.substring(slugStart, slugEnd))
            val matchedRole = lookup.roles[candSlug]
            if (matchedRole != null) {
                addRole(atIdx, slugEnd, matchedRole)
                maskRange(atIdx, slugEnd)
            }
            pos = slugEnd
        }
    }

    fun tryUnquotedFileCandidate(slice: String): UnquotedFileMatch? {
        if (slice.isEmpty()) return null
        val clean = normalizeMentionFilePath(slice)
        if (clean.isNotEmpty()) {
            lookup.exactFiles[clean]?.let { return UnquotedFileMatch(it, 0, slice.length) }
            lookup.uniqueFileBase[clean]?.let { return UnquotedFileMatch(it, 0, slice.length) }
        }
        val parsed = parseOptionalMentionLineSuffix(slice)
        if (parsed.suffixLen > 0) {
            val cleanBase = normalizeMentionFilePath(parsed.basePath)
            if (cleanBase.isNotEmpty()) {
                lookup.exactFiles[cleanBase]?.let {
                    return UnquotedFileMatch(it, parsed.startLine, slice.length)
                }
                lookup.uniqueFileBase[cleanBase]?.let {
                    return UnquotedFileMatch(it, parsed.startLine, slice.length)
                }
            }
        }
        return null
    }

    fun matchUnquotedFile(rawToken: String): UnquotedFileMatch? {
        // 1) Try full token and ASCII trailing-punctuation stripped variant first
        // so exact CJK filenames (e.g. "docs/方案.md") win over shorter prefixes.
        tryUnquotedFileCandidate(rawToken)?.let { return it }
        val trimmed = trimMentionTrailingAsciiPunctuation(rawToken)
        if (trimmed != rawToken) {
            tryUnquotedFileCandidate(trimmed)?.let { return it }
        }
        // 2) Scan backward across glued trailing CJK prose to find the longest matching prefix.
        var end = trimmed.length
        while (end > 0) {
            if (!isCjkWordChar(trimmed[end - 1])) break
            end--
            val prefix = trimMentionTrailingAsciiPunctuation(trimmed.substring(0, end))
            tryUnquotedFileCandidate(prefix)?.let { return it }
        }
        return null
    }

    // 2. Resolve unbracketed @<sessionID> mentions against sessionById.
    if (lookup.sessionById.isNotEmpty()) {
        val sessScan = remaining.concatToString()
        var pos = 0
        while (pos < sessScan.length) {
            val atIdx = sessScan.indexOf('@', startIndex = pos)
            if (atIdx < 0) break
            if (atIdx + 1 < sessScan.length && (sessScan[atIdx + 1] == '[' || sessScan[atIdx + 1] == '"')) {
                val closeCh = if (sessScan[atIdx + 1] == '"') '"' else ']'
                val closeIdx = sessScan.indexOf(closeCh, startIndex = atIdx + 2)
                if (closeIdx >= 0 && !sessScan.substring(atIdx + 2, closeIdx).any { it == '\r' || it == '\n' }) {
                    pos = closeIdx + 1
                    continue
                }
            }
            if (atIdx > 0 && !isMentionPrefixBoundary(sessScan[atIdx - 1])) {
                pos = atIdx + 1
                continue
            }
            var tokEnd = atIdx + 1
            while (tokEnd < sessScan.length) {
                val ch = sessScan[tokEnd]
                if (isFileMentionStopChar(ch) || isCjkWordChar(ch)) break
                tokEnd++
            }
            val raw = sessScan.substring(atIdx + 1, tokEnd)
            val trimmed = trimMentionTrailingAsciiPunctuation(raw)
            var matched = false
            for (cand in listOf(raw, trimmed)) {
                if (cand.isEmpty()) continue
                val ref = lookup.sessionById[cand.lowercase()]
                if (ref != null) {
                    val end = atIdx + 1 + cand.length
                    addSession(atIdx, end, ref)
                    maskRange(atIdx, end)
                    matched = true
                    break
                }
            }
            pos = if (matched) tokEnd else maxOf(atIdx + 1, tokEnd)
        }
    }

    // 3. Resolve unquoted @file mentions against exactFiles and uniqueFileBase.
    if (lookup.exactFiles.isNotEmpty() || lookup.uniqueFileBase.isNotEmpty()) {
        val fileScan = remaining.concatToString()
        var pos = 0
        while (pos < fileScan.length) {
            val atIdx = fileScan.indexOf('@', startIndex = pos)
            if (atIdx < 0) break
            // Skip unmatched @[...] or @"..." spans so inner text cannot match @file.
            if (atIdx + 1 < fileScan.length && (fileScan[atIdx + 1] == '[' || fileScan[atIdx + 1] == '"')) {
                val closeCh = if (fileScan[atIdx + 1] == '"') '"' else ']'
                val closeIdx = fileScan.indexOf(closeCh, startIndex = atIdx + 2)
                if (closeIdx >= 0 && !fileScan.substring(atIdx + 2, closeIdx).any { it == '\r' || it == '\n' }) {
                    pos = closeIdx + 1
                    continue
                }
            }
            if (atIdx > 0 && !isMentionPrefixBoundary(fileScan[atIdx - 1])) {
                pos = atIdx + 1
                continue
            }
            var tokEnd = atIdx + 1
            while (tokEnd < fileScan.length && !isFileMentionStopChar(fileScan[tokEnd])) {
                tokEnd++
            }
            val raw = fileScan.substring(atIdx + 1, tokEnd)
            if (raw.isNotEmpty()) {
                val match = matchUnquotedFile(raw)
                if (match != null && match.consumedLen > 0) {
                    val end = atIdx + 1 + match.consumedLen
                    addFile(atIdx, end, match.matchedPath, match.startLine)
                    maskRange(atIdx, end)
                    pos = end
                    continue
                }
            }
            pos = maxOf(atIdx + 1, tokEnd)
        }
    }

    if (spans.size > 1) {
        spans.sortWith(compareBy<MentionSpan> { it.start }.thenBy { it.end })
    }
    return spans
}

/**
 * Builds a [MentionLookup] for the live composer from eligible project sessions,
 * delegatable host roles, and worktree/modified file paths.
 */
fun buildComposerMentionLookup(
    sessions: List<Session> = emptyList(),
    roles: List<ResolvedModelRole> = emptyList(),
    worktreeFiles: List<String> = emptyList(),
    modifiedFiles: Set<String> = emptySet(),
    attachments: List<ContextAttachment> = emptyList(),
    currentSessionId: String? = null,
    projectId: String? = null,
    allowQuotedExtFallback: ((String) -> Boolean)? = null,
): MentionLookup {
    val normProjectId = projectId?.trim().orEmpty()
    val normCurrentId = currentSessionId?.trim().orEmpty()

    val sessionById = LinkedHashMap<String, MentionSessionRef>()
    val sessionByLabel = LinkedHashMap<String, MentionSessionRef>()
    val sessionByTitle = LinkedHashMap<String, MentionSessionRef>()
    val sessionByRawTitle = LinkedHashMap<String, MentionSessionRef>()

    val eligibleSessions = ArrayList<MentionSessionRef>()
    val seenSessionIds = HashSet<String>()
    val sanTitleCount = HashMap<String, Int>()
    val rawTitleCount = HashMap<String, Int>()

    for (sess in sessions) {
        val id = sess.id.trim()
        if (id.isEmpty() || !seenSessionIds.add(id)) continue
        if (sess.archived) continue
        if (normProjectId.isNotEmpty() && sess.projectId != normProjectId) continue
        if (normCurrentId.isNotEmpty() && id == normCurrentId) continue
        val title = sess.title.trim().ifEmpty { id }
        val ref = MentionSessionRef(id = id, title = title)
        eligibleSessions += ref
        val sanLower = sanitizeSessionMentionLabel(title, id).lowercase()
        if (sanLower.isNotEmpty()) {
            sanTitleCount[sanLower] = (sanTitleCount[sanLower] ?: 0) + 1
        }
        val rawLower = title.lowercase()
        if (rawLower.isNotEmpty()) {
            rawTitleCount[rawLower] = (rawTitleCount[rawLower] ?: 0) + 1
        }
    }

    for (ref in eligibleSessions) {
        sessionById[ref.id.lowercase()] = ref
        val san = sanitizeSessionMentionLabel(ref.title, ref.id)
        val sanLower = san.lowercase()
        if (sanLower.isNotEmpty()) {
            if (sanTitleCount[sanLower] == 1) {
                sessionByTitle[sanLower] = ref
            }
            val shortId = shortSessionMentionId(ref.id)
            if (shortId.isNotEmpty()) {
                sessionByLabel["${sanLower} (${shortId.lowercase()})"] = ref
            }
        }
        val rawLower = ref.title.lowercase()
        if (rawLower.isNotEmpty() && rawTitleCount[rawLower] == 1) {
            sessionByRawTitle[rawLower] = ref
        }
    }

    val roleMap = LinkedHashMap<String, MentionRoleRef>()
    for (role in ModelRoleRules.delegatableRoles(roles)) {
        if (role.name !in roleMap) {
            roleMap[role.name] = MentionRoleRef(
                name = role.name,
                targetSummary = ModelRoleRules.formatRoleTargetSummary(role.effectiveTarget),
            )
        }
    }

    val exactFiles = LinkedHashMap<String, String>()
    val uniqueFileBase = LinkedHashMap<String, String>()
    val baseCount = HashMap<String, Int>()
    val seenFiles = HashSet<String>()

    fun registerFile(rawPath: String) {
        val clean = normalizeMentionFilePath(rawPath)
        if (clean.isEmpty() || !seenFiles.add(clean)) return
        exactFiles[clean] = clean
        if (clean.endsWith("/")) {
            val trimmed = clean.trimEnd('/')
            if (trimmed.isNotEmpty() && trimmed.contains('/') && trimmed !in exactFiles) {
                exactFiles[trimmed] = clean
            }
            val b = mentionPathDisplayBase(clean)
            if (b.isNotEmpty() && b != "/") {
                val next = (baseCount[b] ?: 0) + 1
                baseCount[b] = next
                if (next == 1) {
                    uniqueFileBase[b] = clean
                } else {
                    uniqueFileBase.remove(b)
                }
            }
            return
        }
        val b = pathBase(clean)
        if (b.isNotEmpty() && b != "." && b != "/") {
            val next = (baseCount[b] ?: 0) + 1
            baseCount[b] = next
            if (next == 1) {
                uniqueFileBase[b] = clean
            } else {
                uniqueFileBase.remove(b)
            }
        }
    }

    worktreeFiles.forEach(::registerFile)
    modifiedFiles.forEach(::registerFile)
    extractWorkspaceDirectories(worktreeFiles + modifiedFiles).forEach(::registerFile)

    return MentionLookup(
        sessionById = sessionById,
        sessionByLabel = sessionByLabel,
        sessionByTitle = sessionByTitle,
        sessionByRawTitle = sessionByRawTitle,
        roles = roleMap,
        exactFiles = exactFiles,
        uniqueFileBase = uniqueFileBase,
        images = buildMentionImagesMap(attachments),
        allowQuotedExtFallback = allowQuotedExtFallback,
    )
}

/**
 * Builds a [MentionLookup] scoped strictly to the attachments and inline annotations
 * on a persisted user message so timeline highlighting never produces false positives.
 */
fun buildBubbleMentionLookup(
    attachments: List<ContextAttachment>,
    annotations: List<InlineAnnotation> = emptyList(),
    fallbackChips: List<String> = emptyList(),
): MentionLookup {
    val sessionById = LinkedHashMap<String, MentionSessionRef>()
    val sessionByLabel = LinkedHashMap<String, MentionSessionRef>()
    val sessionByTitle = LinkedHashMap<String, MentionSessionRef>()
    val sessionByRawTitle = LinkedHashMap<String, MentionSessionRef>()
    val roleMap = LinkedHashMap<String, MentionRoleRef>()
    val exactFiles = LinkedHashMap<String, String>()
    val uniqueFileBase = LinkedHashMap<String, String>()

    val seenFiles = HashSet<String>()
    val baseCount = HashMap<String, Int>()
    fun registerFile(rawPath: String) {
        val clean = normalizeMentionFilePath(rawPath)
        if (clean.isEmpty() || !seenFiles.add(clean)) return
        exactFiles[clean] = clean
        if (clean.endsWith("/")) {
            val trimmed = clean.trimEnd('/')
            if (trimmed.isNotEmpty() && trimmed.contains('/') && trimmed !in exactFiles) {
                exactFiles[trimmed] = clean
            }
            val b = mentionPathDisplayBase(clean)
            if (b.isNotEmpty() && b != "/") {
                val next = (baseCount[b] ?: 0) + 1
                baseCount[b] = next
                if (next == 1) {
                    uniqueFileBase[b] = clean
                } else {
                    uniqueFileBase.remove(b)
                }
            }
            return
        }
        val b = pathBase(clean)
        if (b.isNotEmpty() && b != "." && b != "/") {
            val next = (baseCount[b] ?: 0) + 1
            baseCount[b] = next
            if (next == 1) {
                uniqueFileBase[b] = clean
            } else {
                uniqueFileBase.remove(b)
            }
        }
    }

    fun registerSession(rawId: String, rawTitle: String) {
        var id = rawId.trim()
        var title = rawTitle.trim()
        if (id.isEmpty() && title.isEmpty()) return
        if (id.isEmpty()) id = title
        if (title.isEmpty()) title = id
        val ref = MentionSessionRef(id = id, title = title)
        sessionById[id.lowercase()] = ref
        val san = sanitizeSessionMentionLabel(title, id)
        if (san.isNotEmpty()) {
            val sanLower = san.lowercase()
            sessionByTitle[sanLower] = ref
            val shortId = shortSessionMentionId(id)
            if (shortId.isNotEmpty()) {
                sessionByLabel["$sanLower (${shortId.lowercase()})"] = ref
            }
        }
        sessionByRawTitle[title.lowercase()] = ref
    }

    for (att in attachments) {
        when (att.kind.trim().lowercase()) {
            ProtocolConstants.ATTACHMENT_SESSION -> registerSession(att.path, att.content)
            ProtocolConstants.CONTEXT_ATTACHMENT_ROLE -> {
                val name = ModelRoleRules.canonicalRoleName(att.path)
                if (name.isNotEmpty()) {
                    roleMap[name] = MentionRoleRef(
                        name = name,
                        targetSummary = att.content.trim(),
                    )
                }
            }
            "", ProtocolConstants.ATTACHMENT_FILE, "image", "diff", "symbol" -> registerFile(att.path)
        }
    }
    for (ann in annotations) {
        registerFile(ann.filePath)
    }

    if (attachments.isEmpty() && fallbackChips.isNotEmpty()) {
        for (chip in fallbackChips) {
            val c = chip.trim()
            if (c.startsWith("◈ @")) {
                val title = c.removePrefix("◈ @").trim()
                registerSession(title, title)
            } else if (c.startsWith("@")) {
                val body = c.removePrefix("@").trim()
                val parsed = parseOptionalMentionLineSuffix(body)
                registerFile(parsed.basePath)
            }
        }
    }

    return MentionLookup(
        sessionById = sessionById,
        sessionByLabel = sessionByLabel,
        sessionByTitle = sessionByTitle,
        sessionByRawTitle = sessionByRawTitle,
        roles = roleMap,
        exactFiles = exactFiles,
        uniqueFileBase = uniqueFileBase,
        images = buildMentionImagesMap(attachments),
    )
}

/**
 * Semantic accent color for each mention category using theme tokens only.
 */
fun mentionSpanColor(
    kind: MentionSpanKind,
    colors: SkeinColors,
    tokens: SkeinSurfaceTokens = colors.tokens,
): Color = when (kind) {
    MentionSpanKind.SESSION -> tokens.statusWorking
    MentionSpanKind.ROLE -> colors.accent
    MentionSpanKind.FILE -> tokens.colleague2
    MentionSpanKind.IMAGE -> tokens.colleague4
}

private fun mentionSpanStyle(
    kind: MentionSpanKind,
    sessionColor: Color,
    roleColor: Color,
    fileColor: Color,
    imageColor: Color,
    surfaceBg: Color,
): SpanStyle {
    val fg = when (kind) {
        MentionSpanKind.SESSION -> sessionColor
        MentionSpanKind.ROLE -> roleColor
        MentionSpanKind.FILE -> fileColor
        MentionSpanKind.IMAGE -> imageColor
    }
    return SpanStyle(
        color = fg,
        background = lerp(surfaceBg, fg, 0.14f),
        fontWeight = if (kind == MentionSpanKind.FILE) FontWeight.Medium else FontWeight.SemiBold,
        fontFamily = if (kind == MentionSpanKind.FILE) FontFamily.Monospace else null,
    )
}

/**
 * Live composer [VisualTransformation] that styles resolved `@` and `[Image #N]` mention tokens
 * while preserving [OffsetMapping.Identity] so cursor, selection, and IME stay glitch-free.
 */
class MentionHighlightVisualTransformation(
    private val lookup: MentionLookup,
    private val sessionColor: Color,
    private val roleColor: Color,
    private val fileColor: Color,
    private val surfaceBg: Color,
    private val imageColor: Color = fileColor,
) : VisualTransformation {

    override fun filter(text: AnnotatedString): TransformedText {
        val raw = text.text
        if (raw.isEmpty() || !textMayContainMention(raw) || lookup.isEmpty) {
            return TransformedText(text, OffsetMapping.Identity)
        }
        val spans = findMentionSpans(raw, lookup)
        if (spans.isEmpty()) {
            return TransformedText(text, OffsetMapping.Identity)
        }
        val styled = buildAnnotatedString {
            append(raw)
            for (span in spans) {
                addStyle(
                    style = mentionSpanStyle(
                        kind = span.kind,
                        sessionColor = sessionColor,
                        roleColor = roleColor,
                        fileColor = fileColor,
                        imageColor = imageColor,
                        surfaceBg = surfaceBg,
                    ),
                    start = span.start,
                    end = span.end,
                )
            }
        }
        return TransformedText(styled, OffsetMapping.Identity)
    }

    override fun equals(other: Any?): Boolean {
        if (this === other) return true
        if (other !is MentionHighlightVisualTransformation) return false
        return lookup == other.lookup &&
            sessionColor == other.sessionColor &&
            roleColor == other.roleColor &&
            fileColor == other.fileColor &&
            imageColor == other.imageColor &&
            surfaceBg == other.surfaceBg
    }

    override fun hashCode(): Int {
        var result = lookup.hashCode()
        result = 31 * result + sessionColor.hashCode()
        result = 31 * result + roleColor.hashCode()
        result = 31 * result + fileColor.hashCode()
        result = 31 * result + imageColor.hashCode()
        result = 31 * result + surfaceBg.hashCode()
        return result
    }
}

/**
 * Live composer [OutputTransformation] for `BasicTextField(state = ...)` that styles
 * resolved `@` and `[Image #N]` mention tokens while preserving text indices and IME composition.
 */
class MentionHighlightOutputTransformation(
    private val lookup: MentionLookup,
    private val sessionColor: Color,
    private val roleColor: Color,
    private val fileColor: Color,
    private val surfaceBg: Color,
    private val imageColor: Color = fileColor,
) : OutputTransformation {

    private class SpanCacheEntry(
        val raw: String,
        val lookup: MentionLookup,
        val styles: List<AnnotatedString.Range<SpanStyle>>,
    )

    @kotlin.concurrent.Volatile
    private var spanCache: SpanCacheEntry? = null

    internal fun matches(
        lookup: MentionLookup,
        sessionColor: Color,
        roleColor: Color,
        fileColor: Color,
        surfaceBg: Color,
        imageColor: Color,
    ): Boolean = this.lookup === lookup &&
        this.sessionColor == sessionColor &&
        this.roleColor == roleColor &&
        this.fileColor == fileColor &&
        this.imageColor == imageColor &&
        this.surfaceBg == surfaceBg

    internal fun computeSpanStyles(raw: String): List<AnnotatedString.Range<SpanStyle>> {
        if (raw.isEmpty() || lookup.isEmpty || !textMayContainMention(raw)) {
            return emptyList()
        }
        val cached = spanCache
        if (cached != null && cached.raw == raw && cached.lookup === lookup) {
            return cached.styles
        }
        val spans = findMentionSpans(raw, lookup)
        val styles = if (spans.isEmpty()) {
            emptyList()
        } else {
            spans.map { span ->
                AnnotatedString.Range(
                    item = mentionSpanStyle(
                        kind = span.kind,
                        sessionColor = sessionColor,
                        roleColor = roleColor,
                        fileColor = fileColor,
                        imageColor = imageColor,
                        surfaceBg = surfaceBg,
                    ),
                    start = span.start,
                    end = span.end,
                )
            }
        }
        spanCache = SpanCacheEntry(raw = raw, lookup = lookup, styles = styles)
        return styles
    }

    override fun TextFieldBuffer.transformOutput() {
        if (lookup.isEmpty) return
        val raw = asCharSequence().toString()
        if (raw.isEmpty() || !textMayContainMention(raw)) return
        for (range in computeSpanStyles(raw)) {
            addStyle(range.item, range.start, range.end)
        }
    }

    override fun equals(other: Any?): Boolean {
        if (this === other) return true
        if (other !is MentionHighlightOutputTransformation) return false
        return lookup == other.lookup &&
            sessionColor == other.sessionColor &&
            roleColor == other.roleColor &&
            fileColor == other.fileColor &&
            imageColor == other.imageColor &&
            surfaceBg == other.surfaceBg
    }

    override fun hashCode(): Int {
        var result = lookup.hashCode()
        result = 31 * result + sessionColor.hashCode()
        result = 31 * result + roleColor.hashCode()
        result = 31 * result + fileColor.hashCode()
        result = 31 * result + imageColor.hashCode()
        result = 31 * result + surfaceBg.hashCode()
        return result
    }
}

/**
 * Stable [OutputTransformation] wrapper whose instance identity never flips between `null`
 * and non-`null` during active IME composition when [MentionLookup] or theme tokens update.
 */
class StableMentionHighlightOutputTransformation : OutputTransformation {
    private var delegate by mutableStateOf<MentionHighlightOutputTransformation?>(null)

    fun update(
        lookup: MentionLookup,
        sessionColor: Color,
        roleColor: Color,
        fileColor: Color,
        surfaceBg: Color,
        imageColor: Color = fileColor,
    ) {
        if (lookup.isEmpty) {
            delegate = null
            return
        }
        val current = delegate
        if (current != null &&
            current.matches(
                lookup = lookup,
                sessionColor = sessionColor,
                roleColor = roleColor,
                fileColor = fileColor,
                surfaceBg = surfaceBg,
                imageColor = imageColor,
            )
        ) {
            return
        }
        delegate = MentionHighlightOutputTransformation(
            lookup = lookup,
            sessionColor = sessionColor,
            roleColor = roleColor,
            fileColor = fileColor,
            surfaceBg = surfaceBg,
            imageColor = imageColor,
        )
    }

    override fun TextFieldBuffer.transformOutput() {
        val current = delegate ?: return
        with(current) {
            transformOutput()
        }
    }
}

/**
 * Builds the styled [AnnotatedString] for a user message bubble: applies scoped
 * `@` and `[Image #N]` mention highlights first, then layers case-insensitive search match highlights on top.
 */
fun buildUserBubbleAnnotatedText(
    text: String,
    attachments: List<ContextAttachment>,
    annotations: List<InlineAnnotation>,
    searchQuery: String,
    sessionColor: Color,
    roleColor: Color,
    fileColor: Color,
    bubbleBg: Color,
    searchHighlightBg: Color,
    searchHighlightFg: Color,
    imageColor: Color = fileColor,
): AnnotatedString {
    if (text.isEmpty()) return AnnotatedString("")
    val lookup = buildBubbleMentionLookup(attachments = attachments, annotations = annotations)
    val mentionSpans = findMentionSpans(text, lookup)
    val trimmedQuery = searchQuery.trim()
    if (mentionSpans.isEmpty() && trimmedQuery.isEmpty()) {
        return AnnotatedString(text)
    }
    return buildAnnotatedString {
        append(text)
        for (span in mentionSpans) {
            addStyle(
                style = mentionSpanStyle(
                    kind = span.kind,
                    sessionColor = sessionColor,
                    roleColor = roleColor,
                    fileColor = fileColor,
                    imageColor = imageColor,
                    surfaceBg = bubbleBg,
                ),
                start = span.start,
                end = span.end,
            )
        }
        if (trimmedQuery.isNotEmpty()) {
            var cursor = 0
            while (cursor < text.length) {
                val found = text.indexOf(trimmedQuery, startIndex = cursor, ignoreCase = true)
                if (found < 0) break
                addStyle(
                    style = SpanStyle(
                        background = searchHighlightBg,
                        color = searchHighlightFg,
                        fontWeight = FontWeight.SemiBold,
                    ),
                    start = found,
                    end = found + trimmedQuery.length,
                )
                cursor = found + trimmedQuery.length
            }
        }
    }
}

/**
 * Refined bordered attachment pill for user message bubbles (sessions, roles, files, annotations).
 */
@Composable
fun MentionAttachmentPill(
    label: String,
    glyph: String?,
    accentColor: Color,
    bubbleBg: Color,
    monospace: Boolean = false,
    onClick: (() -> Unit)? = null,
    modifier: Modifier = Modifier,
) {
    val fill = lerp(bubbleBg, accentColor, 0.14f)
    val textStyle = if (monospace) {
        SkeinTypographyTokens.monoSmall
    } else {
        MaterialTheme.typography.labelMedium
    }
    val weight = if (monospace) FontWeight.Medium else FontWeight.SemiBold

    val pillContent: @Composable (Modifier) -> Unit = { surfaceModifier ->
        Surface(
            modifier = surfaceModifier,
            shape = CircleShape,
            color = fill,
            border = BorderStroke(0.75.dp, accentColor.copy(alpha = 0.32f)),
        ) {
            Row(
                modifier = Modifier.padding(horizontal = 8.dp, vertical = 3.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                if (!glyph.isNullOrEmpty()) {
                    Text(
                        text = glyph,
                        color = accentColor,
                        style = textStyle,
                        fontWeight = weight,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
                Text(
                    text = label,
                    color = accentColor,
                    style = textStyle,
                    fontWeight = weight,
                    maxLines = 1,
                    softWrap = false,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }

    if (onClick != null) {
        Box(
            modifier = modifier
                .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                .clip(CircleShape)
                .clickable(role = Role.Button, onClick = onClick),
            contentAlignment = Alignment.Center,
        ) {
            pillContent(Modifier)
        }
    } else {
        pillContent(modifier)
    }
}
