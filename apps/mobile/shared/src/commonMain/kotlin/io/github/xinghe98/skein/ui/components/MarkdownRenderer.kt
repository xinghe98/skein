package io.github.xinghe98.skein.ui.components

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTransformGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.OpenInNew
import androidx.compose.material.icons.automirrored.outlined.WrapText
import androidx.compose.material.icons.outlined.BrokenImage
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.CheckBox
import androidx.compose.material.icons.outlined.CheckBoxOutlineBlank
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.ErrorOutline
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.Image
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.Lightbulb
import androidx.compose.material.icons.outlined.OpenInFull
import androidx.compose.material.icons.outlined.PriorityHigh
import androidx.compose.material.icons.outlined.TableChart
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material.icons.outlined.ZoomIn
import androidx.compose.material.icons.outlined.ZoomOut
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.BaselineShift
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import io.github.xinghe98.skein.bridge.LocalProtocolRules
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.PlatformLock
import io.github.xinghe98.skein.platform.WorkspaceImageBitmapCache
import io.github.xinghe98.skein.platform.decodeImageBitmapDownsampled
import io.github.xinghe98.skein.platform.decodeInlineAttachmentImageBytes
import io.github.xinghe98.skein.platform.inlineContentImageCacheKey
import io.github.xinghe98.skein.platform.rememberPlatformClipboard
import io.github.xinghe98.skein.protocol.MarkdownTableDto
import io.github.xinghe98.skein.ui.mobileUiCacheClearEpoch
import io.github.xinghe98.skein.ui.theme.LocalSkeinAnimationsActive
import io.github.xinghe98.skein.ui.theme.SkeinChatTypography
import io.github.xinghe98.skein.ui.theme.SkeinColors
import io.github.xinghe98.skein.ui.theme.SkeinMarkdownPalette
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.WcagAaMinContrast
import io.github.xinghe98.skein.ui.theme.blendOver
import io.github.xinghe98.skein.ui.theme.contrastRatio
import io.github.xinghe98.skein.ui.theme.ensureContrastOnSurfaces
import io.github.xinghe98.skein.ui.theme.markdownPaletteFor
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext

enum class MarkdownAlertKind {
    NOTE,
    TIP,
    IMPORTANT,
    WARNING,
    CAUTION,
}

enum class TableColumnAlign {
    START,
    CENTER,
    END,
}

sealed class MarkdownBlock {
    data class Heading(val level: Int, val text: String) : MarkdownBlock()
    data class Paragraph(val text: String, val indentLevel: Int = 0) : MarkdownBlock()
    data class BulletItem(
        val marker: String,
        val text: String,
        val indentLevel: Int = 0,
        val checked: Boolean? = null,
    ) : MarkdownBlock()

    data class CodeBlock(
        val language: String,
        val lines: List<String>,
        val title: String = "",
        val indentLevel: Int = 0,
    ) : MarkdownBlock()
    data class Blockquote(
        val alertKind: MarkdownAlertKind? = null,
        val blocks: List<MarkdownBlock>,
        val indentLevel: Int = 0,
        val alertTitle: String = "",
    ) : MarkdownBlock()

    data object HorizontalRule : MarkdownBlock()
    data class Image(val alt: String, val url: String) : MarkdownBlock()
    data class ImageGroup(val images: List<Image>) : MarkdownBlock()
    data class Table(
        val headers: List<String>,
        val alignments: List<TableColumnAlign>,
        val rows: List<List<String>>,
        val indentLevel: Int = 0,
    ) : MarkdownBlock()
    data class Details(
        val summary: String,
        val blocks: List<MarkdownBlock>,
        val openByDefault: Boolean = false,
    ) : MarkdownBlock()
    data class MathBlock(val expression: String) : MarkdownBlock()
    data class Footnotes(val items: List<Pair<String, String>>) : MarkdownBlock()
}

/**
 * Pure view-layer helper that strips raw Markdown syntax tokens so session digest previews
 * read cleanly as plain prose without exposing `###`, `` ` ``, `**`, links, tables, or alerts.
 * Protects inline code spans from emphasis/escape corruption and preserves prose `|` characters.
 */
fun stripMarkdownForPreview(raw: String): String {
    if (raw.isBlank()) return ""
    val normalized = stripHtmlCommentsOutsideFences(raw.replace("\r\n", "\n").replace("\r", "\n"))
    val lines = normalized.lines()

    // Identify lines belonging to actual GFM table blocks so prose `foo | bar` / `a || b` is never mangled.
    val tableRowFlags = BooleanArray(lines.size)
    var li = 0
    while (li < lines.size) {
        if (li + 1 < lines.size && lines[li].contains('|') && parseTableSeparatorRow(lines[li + 1]) != null) {
            tableRowFlags[li] = true
            tableRowFlags[li + 1] = true
            var rj = li + 2
            while (rj < lines.size) {
                val rt = lines[rj].trim()
                if (rt.isEmpty() || !rt.contains('|') || PREVIEW_FENCE_LINE_REGEX.matches(rt) || isHorizontalRuleLine(rt)) {
                    break
                }
                tableRowFlags[rj] = true
                rj++
            }
            li = rj
            continue
        }
        li++
    }

    val cleanedLines = lines.mapIndexedNotNull { idx, line ->
        val trimmed = line.trim()
        if (trimmed.isEmpty()) return@mapIndexedNotNull null
        if (PREVIEW_FENCE_LINE_REGEX.matches(trimmed)) return@mapIndexedNotNull null
        if (isHorizontalRuleLine(trimmed)) return@mapIndexedNotNull null
        if (parseTableSeparatorRow(trimmed) != null) return@mapIndexedNotNull null
        if (LINK_REF_DEF_REGEX.matches(trimmed)) return@mapIndexedNotNull null
        if (trimmed.equals("<details>", ignoreCase = true) ||
            trimmed.equals("<details open>", ignoreCase = true) ||
            trimmed.equals("</details>", ignoreCase = true)
        ) {
            return@mapIndexedNotNull null
        }

        var text = trimmed
            .replace(BLOCKQUOTE_PREFIX_REGEX, "")
            .replace(PREVIEW_ALERT_TAG_REGEX, "")
            .replace(HEADING_PREFIX_REGEX, "")
            .replace(HEADING_TRAILING_HASH_REGEX, "")
            .replace(LIST_PREFIX_REGEX, "")
            .replace(PREVIEW_SUMMARY_TAG_REGEX, "$1")
            .replace(INLINE_HTML_STYLE_TAG_REGEX, "")
            .replace(HTML_BR_REGEX, " ")
            .trim()
        if (text.isEmpty()) return@mapIndexedNotNull null
        if (tableRowFlags[idx]) {
            text = splitTableCells(text).joinToString(" ")
        }
        text
    }

    val codePlaceholders = ArrayList<String>()
    var joined = cleanedLines.joinToString(" ")
    joined = stripMarkdownLinksAndImagesForPreview(joined)
    joined = protectInlineCodeForPreview(joined, codePlaceholders)
    joined = joined
        .replace(STRIKE_REGEX, "$1")
        .replace(BOLD_ITALIC_ASTERISK_REGEX, "$1")
        .replace(BOLD_ITALIC_UNDERSCORE_REGEX, "$1")
        .replace(BOLD_ASTERISK_REGEX, "$1")
        .replace(BOLD_UNDERSCORE_REGEX, "$1")
        .replace(ITALIC_ASTERISK_REGEX, "$1")
        .replace(ITALIC_UNDERSCORE_REGEX, "$1$2")
        .replace(ESCAPED_PUNCT_REGEX, "$1")
    joined = decodeHtmlEntitiesInText(joined)
    if (codePlaceholders.isNotEmpty()) {
        for (idx in codePlaceholders.indices) {
            joined = joined.replace("\uE000C$idx\uE001", codePlaceholders[idx])
        }
    }
    return joined
        .replace(WHITESPACE_REGEX, " ")
        .trim()
}

private fun protectInlineCodeForPreview(input: String, placeholders: MutableList<String>): String {
    if (!input.contains('`')) return input
    val out = StringBuilder(input.length)
    var i = 0
    while (i < input.length) {
        if (input[i] == '`') {
            var tickCount = 0
            while (i + tickCount < input.length && input[i + tickCount] == '`') {
                tickCount++
            }
            val closeStart = findClosingBackticks(input, fromIndex = i + tickCount, tickCount = tickCount)
            if (closeStart >= 0) {
                val rawCode = input.substring(i + tickCount, closeStart)
                val code = if (
                    rawCode.length >= 2 &&
                    rawCode.startsWith(' ') &&
                    rawCode.endsWith(' ') &&
                    rawCode.any { it != ' ' }
                ) {
                    rawCode.substring(1, rawCode.length - 1)
                } else {
                    rawCode
                }
                val id = placeholders.size
                placeholders.add(code)
                out.append("\uE000C").append(id).append('\uE001')
                i = closeStart + tickCount
                continue
            }
            repeat(tickCount) { out.append('`') }
            i += tickCount
            continue
        }
        out.append(input[i])
        i++
    }
    return out.toString()
}

private fun stripMarkdownLinksAndImagesForPreview(input: String): String {
    val out = StringBuilder(input.length)
    var i = 0
    while (i < input.length) {
        if (input[i] == '!' && i + 1 < input.length && input[i + 1] == '[') {
            val parsed = parseLinkSyntax(input, startBracket = i + 1)
            if (parsed != null) {
                if (parsed.label.isNotBlank()) {
                    out.append(parsed.label)
                }
                i = parsed.nextIndex
                continue
            }
        }
        if (input[i] == '[') {
            val parsed = parseLinkSyntax(input, startBracket = i)
            if (parsed != null) {
                out.append(parsed.label.ifBlank { parsed.dest })
                i = parsed.nextIndex
                continue
            }
        }
        out.append(input[i])
        i++
    }
    return out.toString()
}

private fun stripMultiBacktickCodeForPreview(input: String): String {
    if (!input.contains('`')) return input
    val out = StringBuilder(input.length)
    var i = 0
    while (i < input.length) {
        if (input[i] == '`') {
            var tickCount = 0
            while (i + tickCount < input.length && input[i + tickCount] == '`') {
                tickCount++
            }
            val closeStart = findClosingBackticks(input, fromIndex = i + tickCount, tickCount = tickCount)
            if (closeStart >= 0) {
                val rawCode = input.substring(i + tickCount, closeStart)
                val code = if (
                    rawCode.length >= 2 &&
                    rawCode.startsWith(' ') &&
                    rawCode.endsWith(' ') &&
                    rawCode.any { it != ' ' }
                ) {
                    rawCode.substring(1, rawCode.length - 1)
                } else {
                    rawCode
                }
                out.append(code)
                i = closeStart + tickCount
                continue
            }
            repeat(tickCount) { out.append('`') }
            i += tickCount
            continue
        }
        out.append(input[i])
        i++
    }
    return out.toString()
}

private val PREVIEW_FENCE_LINE_REGEX = Regex("^(?:`{3,}[^`]*|~{3,}.*)$")
private val PREVIEW_ALERT_TAG_REGEX = Regex("^\\[!(?:NOTE|TIP|IMPORTANT|WARNING|CAUTION)]\\s*", RegexOption.IGNORE_CASE)
private val PREVIEW_SUMMARY_TAG_REGEX = Regex("<summary(?:\\s[^>]*)?>(.*?)</summary>", RegexOption.IGNORE_CASE)
private val INLINE_HTML_STYLE_TAG_REGEX = Regex(
    "</?(?:b|strong|i|em|code|kbd|s|del|strike|u|ins|mark|sup|sub)(?:\\s[^>]*)?>",
    RegexOption.IGNORE_CASE,
)
private val HTML_BR_REGEX = Regex("<br\\s*/?>", RegexOption.IGNORE_CASE)
private val HEADING_PREFIX_REGEX = Regex("^#{1,6}(?:\\s+|$)")
private val HEADING_TRAILING_HASH_REGEX = Regex("\\s+#+\\s*$")
private val LIST_PREFIX_REGEX = Regex("^(?:[-*+]|\\d+[.)])\\s+(?:\\[[ xX]]\\s+)?")
private val BLOCKQUOTE_PREFIX_REGEX = Regex("^>+\\s*")
private val STRIKE_REGEX = Regex("(?<!~)~~(?!~)(.+?)(?<!~)~~(?!~)")
private val BOLD_ITALIC_ASTERISK_REGEX = Regex("\\*\\*\\*(.+?)\\*\\*\\*")
private val BOLD_ITALIC_UNDERSCORE_REGEX = Regex("___(.+?)___")
private val BOLD_ASTERISK_REGEX = Regex("\\*\\*(.+?)\\*\\*")
private val BOLD_UNDERSCORE_REGEX = Regex("__(.+?)__")
private val ITALIC_ASTERISK_REGEX = Regex("(?<!\\*)\\*([^*]+)\\*(?!\\*)")
private val ITALIC_UNDERSCORE_REGEX = Regex("(^|[^\\p{L}\\p{N}_])_([^_]+)_(?![\\p{L}\\p{N}_])")
private val ESCAPED_PUNCT_REGEX = Regex("\\\\([!\"#\$%&'()*+,\\-./:;<=>?@\\[\\\\\\]^_`{|}~])")
private val WHITESPACE_REGEX = Regex("\\s+")
private val LINK_REF_DEF_REGEX = Regex("""^\s{0,3}\[([^\]^][^\]]*)]:\s*(?:(?:<([^>\n]+)>|(\S+))(?:[ \t]+(?:"[^"]*"|'[^']*'|\([^)]*\)))?)?\s*$""")
private val FOOTNOTE_DEF_REGEX = Regex("""^\s{0,3}\[\^([^\s\]]+)]:\s*(.*)$""")
private val SETEXT_H1_REGEX = Regex("^=+\\s*$")
private val SETEXT_H2_REGEX = Regex("^-{2,}\\s*$")
private val DETAILS_OPEN_REGEX = Regex("^<details(?:\\s+[^>]*)?>\\s*(.*)$", RegexOption.IGNORE_CASE)
private val DETAILS_CLOSE_REGEX = Regex("^(.*?)</details>\\s*$", RegexOption.IGNORE_CASE)
private val DETAILS_OPEN_ATTR_REGEX = Regex(
    "(?:^|\\s)open(?:\\s*=\\s*(?:\"[^\"]*\"|'[^']*'|[^\\s>]+))?(?=[\\s>/]|$)",
    RegexOption.IGNORE_CASE,
)
private val SUMMARY_INLINE_REGEX = Regex(
    "<summary(?:\\s[^>]*)?>(.*?)</summary>",
    setOf(RegexOption.IGNORE_CASE, RegexOption.DOT_MATCHES_ALL),
)

/**
 * KMP-safe, non-reentrant-lock-safe bounded LRU cache (`commonMain` Android + iOS).
 * Lock is held strictly for map lookups/mutations, never across caller computation.
 */
internal class BoundedLruCache<K : Any, V : Any>(
    val maxEntries: Int,
    val maxTotalWeight: Long = Long.MAX_VALUE,
    private val weightOf: (K, V) -> Int = { _, _ -> 1 },
) {
    private val lock = PlatformLock()
    private val map = LinkedHashMap<K, V>()
    private var currentWeight: Long = 0L

    fun get(key: K): V? = lock.withLock {
        val existing = map.remove(key) ?: return@withLock null
        map[key] = existing
        existing
    }

    fun put(key: K, value: V) {
        if (maxEntries <= 0) return
        val newWeight = weightOf(key, value).coerceAtLeast(0).toLong()
        lock.withLock {
            map.remove(key)?.let { old -> currentWeight -= weightOf(key, old).coerceAtLeast(0).toLong() }
            map[key] = value
            currentWeight += newWeight
            while ((map.size > maxEntries || currentWeight > maxTotalWeight) && map.isNotEmpty()) {
                val oldestKey = map.keys.first()
                val removed = map.remove(oldestKey) ?: break
                currentWeight -= weightOf(oldestKey, removed).coerceAtLeast(0).toLong()
            }
            if (currentWeight < 0L) currentWeight = 0L
        }
    }

    fun size(): Int = lock.withLock { map.size }

    fun totalWeight(): Long = lock.withLock { currentWeight }

    fun clear() = lock.withLock {
        map.clear()
        currentWeight = 0L
    }
}

private fun stripHtmlCommentsOutsideFences(markdown: String): String {
    if (!markdown.contains("<!--")) return markdown
    val lines = markdown.split('\n')
    val out = ArrayList<String>(lines.size)
    var inFence = false
    var fenceChar = '\u0000'
    var fenceLen = 0
    var inComment = false

    for (line in lines) {
        val trimmed = line.trimStart()
        val fenceView = stripLeadingQuoteMarkersForFence(trimmed)
        if (!inComment) {
            if (!inFence && fenceView.length >= 3 && (fenceView[0] == '`' || fenceView[0] == '~')) {
                val ch = fenceView[0]
                var len = 0
                while (len < fenceView.length && fenceView[len] == ch) len++
                if (len >= 3 && (ch != '`' || !fenceView.substring(len).contains('`'))) {
                    inFence = true
                    fenceChar = ch
                    fenceLen = len
                    out.add(line)
                    continue
                }
            } else if (inFence && fenceView.isNotEmpty() && fenceView[0] == fenceChar) {
                var len = 0
                while (len < fenceView.length && fenceView[len] == fenceChar) len++
                if (len >= fenceLen && fenceView.substring(len).isBlank()) {
                    inFence = false
                    fenceChar = '\u0000'
                    fenceLen = 0
                    out.add(line)
                    continue
                }
            }
        }
        if (inFence) {
            out.add(line)
            continue
        }

        // Preserve leading 4-space indented code lines verbatim
        if (!inComment && (line.startsWith("    ") || line.startsWith("\t"))) {
            out.add(line)
            continue
        }

        val sb = StringBuilder(line.length)
        var i = 0
        var hadCommentOnLine = false
        while (i < line.length) {
            if (inComment) {
                val endIdx = line.indexOf("-->", startIndex = i)
                if (endIdx < 0) {
                    hadCommentOnLine = true
                    i = line.length
                } else {
                    hadCommentOnLine = true
                    inComment = false
                    i = endIdx + 3
                }
            } else {
                val ch = line[i]
                if (ch == '`') {
                    var ticks = 0
                    while (i + ticks < line.length && line[i + ticks] == '`') ticks++
                    val close = findClosingBackticks(line, fromIndex = i + ticks, tickCount = ticks)
                    val endSpan = if (close >= 0) close + ticks else i + ticks
                    sb.append(line, i, endSpan)
                    i = endSpan
                    continue
                }
                if (line.startsWith("<!--", i)) {
                    hadCommentOnLine = true
                    val endIdx = line.indexOf("-->", startIndex = i + 4)
                    if (endIdx < 0) {
                        inComment = true
                        i = line.length
                    } else {
                        i = endIdx + 3
                    }
                    continue
                }
                sb.append(ch)
                i++
            }
        }
        val cleaned = sb.toString()
        if (hadCommentOnLine && cleaned.isBlank()) {
            // Omit comment-only lines so comments don't leave ghost paragraphs
            continue
        }
        out.add(cleaned)
    }
    return out.joinToString("\n")
}

private fun stripLeadingQuoteMarkersForFence(line: String): String {
    var s = line
    while (s.startsWith(">")) {
        s = s.removePrefix(">")
        if (s.startsWith(" ")) s = s.drop(1)
        s = s.trimStart()
    }
    return s
}

private fun normalizeLinkRefLabel(raw: String): String =
    raw.trim().replace(WHITESPACE_REGEX, " ").lowercase()

private fun resolveReferenceLinksInLine(line: String, linkRefs: Map<String, String>): String {
    if (linkRefs.isEmpty() || !line.contains('[')) return line
    val out = StringBuilder(line.length + 16)
    var i = 0
    while (i < line.length) {
        val ch = line[i]
        if (ch == '\\' && i + 1 < line.length) {
            out.append(ch).append(line[i + 1])
            i += 2
            continue
        }
        if (ch == '`') {
            var ticks = 0
            while (i + ticks < line.length && line[i + ticks] == '`') ticks++
            val close = findClosingBackticks(line, fromIndex = i + ticks, tickCount = ticks)
            val endSpan = if (close >= 0) close + ticks else i + ticks
            out.append(line, i, endSpan)
            i = endSpan
            continue
        }
        val isImage = ch == '!' && i + 1 < line.length && line[i + 1] == '['
        val bracketStart = if (isImage) i + 1 else i
        if (bracketStart < line.length && line[bracketStart] == '[') {
            // Skip footnote refs [^id]
            if (!isImage && bracketStart + 1 < line.length && line[bracketStart + 1] == '^') {
                out.append(ch)
                i++
                continue
            }
            // If already an inline link [label](url), copy verbatim
            val inlineParsed = parseLinkSyntax(line, startBracket = bracketStart)
            if (inlineParsed != null) {
                out.append(line, i, inlineParsed.nextIndex)
                i = inlineParsed.nextIndex
                continue
            }
            val closeFirst = findMatchingBracket(line, bracketStart)
            if (closeFirst > bracketStart + 1) {
                val label = line.substring(bracketStart + 1, closeFirst)
                // Full reference [label][id] or collapsed reference [id][]
                if (closeFirst + 1 < line.length && line[closeFirst + 1] == '[') {
                    val closeSecond = findMatchingBracket(line, closeFirst + 1)
                    if (closeSecond >= closeFirst + 2) {
                        val refRaw = line.substring(closeFirst + 2, closeSecond)
                        val lookupKey = normalizeLinkRefLabel(refRaw.ifBlank { label })
                        val dest = linkRefs[lookupKey]
                        if (dest != null) {
                            if (isImage) out.append('!')
                            out.append('[').append(label).append("](").append(formatResolvedDest(dest)).append(')')
                            i = closeSecond + 1
                            continue
                        }
                    }
                }
                // Shortcut reference [id] (only when not immediately followed by '(' or '[')
                val nextCh = line.getOrNull(closeFirst + 1)
                if (nextCh != '(' && nextCh != '[') {
                    val lookupKey = normalizeLinkRefLabel(label)
                    val dest = linkRefs[lookupKey]
                    if (dest != null) {
                        if (isImage) out.append('!')
                        out.append('[').append(label).append("](").append(formatResolvedDest(dest)).append(')')
                        i = closeFirst + 1
                        continue
                    }
                }
            }
        }
        out.append(ch)
        i++
    }
    return out.toString()
}

private fun formatResolvedDest(dest: String): String =
    if (dest.any { it.isWhitespace() || it == '(' || it == ')' }) "<$dest>" else dest

private fun findMatchingBracket(input: String, startBracket: Int): Int {
    if (startBracket >= input.length || input[startBracket] != '[') return -1
    var pos = startBracket + 1
    var depth = 1
    while (pos < input.length) {
        val ch = input[pos]
        if (ch == '\\' && pos + 1 < input.length) {
            pos += 2
            continue
        }
        if (ch == '`') {
            var ticks = 0
            while (pos + ticks < input.length && input[pos + ticks] == '`') ticks++
            val close = findClosingBackticks(input, fromIndex = pos + ticks, tickCount = ticks)
            pos = if (close >= 0) close + ticks else pos + ticks
            continue
        }
        if (ch == '[') depth++
        else if (ch == ']') {
            depth--
            if (depth == 0) return pos
        }
        pos++
    }
    return -1
}

private fun decodeHtmlEntityAt(input: String, start: Int): Pair<String, Int>? {
    if (start >= input.length || input[start] != '&') return null
    val semi = input.indexOf(';', startIndex = start + 1)
    if (semi <= start + 1 || semi - start > 12) return null
    val body = input.substring(start + 1, semi)
    val decoded: String? = when {
        body.startsWith("#x", ignoreCase = true) -> {
            val cp = body.substring(2).toIntOrNull(16)
            cp?.let(::codePointToUtf16String)
        }
        body.startsWith("#") -> {
            val cp = body.substring(1).toIntOrNull(10)
            cp?.let(::codePointToUtf16String)
        }
        else -> NAMED_HTML_ENTITIES[body] ?: NAMED_HTML_ENTITIES[body.lowercase()]
    }
    return decoded?.let { it to (semi + 1) }
}

private fun decodeHtmlEntitiesInText(input: String): String {
    if (!input.contains('&')) return input
    val sb = StringBuilder(input.length)
    var i = 0
    while (i < input.length) {
        if (input[i] == '&') {
            val entity = decodeHtmlEntityAt(input, i)
            if (entity != null) {
                sb.append(entity.first)
                i = entity.second
                continue
            }
        }
        sb.append(input[i])
        i++
    }
    return sb.toString()
}

private fun codePointToUtf16String(cp: Int): String? {
    if (cp <= 0 || cp > 0x10FFFF || cp in 0xD800..0xDFFF) return null
    return if (cp <= 0xFFFF) {
        cp.toChar().toString()
    } else {
        val u = cp - 0x10000
        val high = (0xD800 + (u ushr 10)).toChar()
        val low = (0xDC00 + (u and 0x3FF)).toChar()
        "$high$low"
    }
}

private val NAMED_HTML_ENTITIES = mapOf(
    "amp" to "&",
    "lt" to "<",
    "gt" to ">",
    "quot" to "\"",
    "apos" to "'",
    "nbsp" to "\u00A0",
    "ldquo" to "\u201C",
    "rdquo" to "\u201D",
    "lsquo" to "\u2018",
    "rsquo" to "\u2019",
    "mdash" to "—",
    "ndash" to "–",
    "hellip" to "…",
    "copy" to "©",
    "reg" to "®",
    "trade" to "™",
    "times" to "×",
    "divide" to "÷",
    "minus" to "−",
    "plusmn" to "±",
    "deg" to "°",
    "micro" to "µ",
    "ensp" to "\u2002",
    "emsp" to "\u2003",
    "thinsp" to "\u2009",
    "rarr" to "→",
    "larr" to "←",
    "harr" to "↔",
    "rArr" to "⇒",
    "lArr" to "⇐",
    "hArr" to "⇔",
    "le" to "≤",
    "ge" to "≥",
    "ne" to "≠",
    "bull" to "•",
)

/**
 * Full-featured Markdown block parser for agent responses and reasoning blocks:
 * headings H1–H6 (ATX + Setext), nested bullet/ordered (`1.` and `1)`)/task lists with nested
 * code/quote/table blocks, fenced & 4-space indented code/diff blocks, blockquotes & GitHub Alerts,
 * horizontal rules, GFM tables, reference-style links, HTML comments & `<details>`, math blocks,
 * footnotes, and paragraphs with hard line breaks.
 */
data class ParsedMarkdownDocument(
    val blocks: List<MarkdownBlock>,
    val linkRefs: Map<String, String>,
)

object MarkdownParser {
    internal const val PARSE_CACHE_MAX_ENTRIES: Int = 160
    internal const val PARSE_CACHE_MAX_INPUT_CHARS: Int = 524_288
    internal const val PARSE_CACHE_MAX_TOTAL_CHARS: Long = 2_097_152L
    private const val STREAMING_SNAPSHOT_MAX_ENTRIES: Int = 8
    private val parseCache = BoundedLruCache<String, ParsedMarkdownDocument>(
        maxEntries = PARSE_CACHE_MAX_ENTRIES,
        maxTotalWeight = PARSE_CACHE_MAX_TOTAL_CHARS,
        weightOf = { key, _ -> key.length },
    )
    private val streamingSnapshotLock = PlatformLock()
    private val streamingSnapshots = ArrayList<StreamingParseSnapshot>(STREAMING_SNAPSHOT_MAX_ENTRIES)

    private data class StreamingParseSnapshot(
        val markdown: String,
        val blocks: List<MarkdownBlock>,
        val splitBlockIndex: Int,
        val splitCharOffset: Int,
        val hasCarriageReturn: Boolean,
        val containsComment: Boolean,
        val hasLinkRefsOrFootnotes: Boolean,
        val sawUnclosedBlockOpener: Boolean,
    )

    private data class ParsedDocument(
        val blocks: List<MarkdownBlock>,
        val lastTopLevelBlockIndex: Int,
        val lastTopLevelBlockStartOffset: Int,
        val hasCarriageReturn: Boolean,
        val containsComment: Boolean,
        val hasLinkRefsOrFootnotes: Boolean,
        val sawUnclosedBlockOpener: Boolean,
        val linkRefs: Map<String, String> = emptyMap(),
    )

    internal fun parseCacheSize(): Int = parseCache.size()
    internal fun clearParseCache() {
        parseCache.clear()
        streamingSnapshotLock.withLock { streamingSnapshots.clear() }
        clearSegmentedMarkdownCache()
        clearMarkdownImageRefsCache()
    }

    fun parse(markdown: String): List<MarkdownBlock> = parseDocument(markdown).blocks

    internal fun parseDocument(markdown: String): ParsedMarkdownDocument {
        if (markdown.isBlank()) return ParsedMarkdownDocument(emptyList(), emptyMap())
        if (markdown.length > PARSE_CACHE_MAX_INPUT_CHARS) {
            val parsed = parseUncachedWithMeta(markdown)
            return ParsedMarkdownDocument(parsed.blocks, parsed.linkRefs)
        }
        parseCache.get(markdown)?.let { return it }
        val parsed = parseUncachedWithMeta(markdown)
        val document = ParsedMarkdownDocument(parsed.blocks, parsed.linkRefs)
        parseCache.put(markdown, document)
        return document
    }

    internal fun parseDocument(markdown: String, isStreaming: Boolean): ParsedMarkdownDocument {
        if (!isStreaming) return parseDocument(markdown)
        val blocks = parseStreaming(markdown)
        val refs = if (markdown.contains('[')) collectLinkRefDefinitions(markdown) else emptyMap()
        return ParsedMarkdownDocument(blocks, refs)
    }

    /**
     * Uncached parse path for actively streaming messages so transient partial frames never
     * evict settled conversation blocks from [parseCache].
     *
     * Append-only fast path: when [markdown] is a pure append to a recent streaming snapshot and
     * the last top-level block boundary can be reused safely (no CRLF normalization shift, no HTML
     * comments, no reference-link/footnote definitions, and no unclosed multi-line `<details>` or
     * `$$` opener), reuse the unchanged prefix block instances verbatim and reparse only the tail.
     */
    fun parseStreaming(markdown: String): List<MarkdownBlock> {
        if (markdown.isBlank()) return emptyList()

        val matched = streamingSnapshotLock.withLock {
            var best: StreamingParseSnapshot? = null
            for (snapshot in streamingSnapshots) {
                if (markdown.startsWith(snapshot.markdown) &&
                    (best == null || snapshot.markdown.length > best.markdown.length)
                ) {
                    best = snapshot
                }
            }
            best
        }

        if (matched != null && matched.markdown.length == markdown.length) {
            return matched.blocks
        }

        if (matched != null &&
            !matched.hasCarriageReturn &&
            !matched.containsComment &&
            !matched.hasLinkRefsOrFootnotes &&
            !matched.sawUnclosedBlockOpener &&
            matched.splitBlockIndex > 0 &&
            matched.splitCharOffset > 0 &&
            matched.splitCharOffset <= matched.markdown.length
        ) {
            val appended = markdown.substring(matched.markdown.length)
            if (!appended.contains('\r') &&
                !appended.contains("<!--") &&
                !boundaryContains(matched.markdown, appended, "<!--")
            ) {
                val tail = markdown.substring(matched.splitCharOffset)
                val tailParsed = parseUncachedWithMeta(tail)
                if (!tailParsed.hasLinkRefsOrFootnotes) {
                    val combined = ArrayList<MarkdownBlock>(matched.splitBlockIndex + tailParsed.blocks.size)
                    for (i in 0 until matched.splitBlockIndex) {
                        combined.add(matched.blocks[i])
                    }
                    combined.addAll(tailParsed.blocks)
                    val newSplitBlockIndex = if (tailParsed.lastTopLevelBlockIndex >= 0) {
                        matched.splitBlockIndex + tailParsed.lastTopLevelBlockIndex
                    } else {
                        -1
                    }
                    val newSplitCharOffset = if (tailParsed.lastTopLevelBlockIndex >= 0) {
                        matched.splitCharOffset + tailParsed.lastTopLevelBlockStartOffset
                    } else {
                        0
                    }
                    storeStreamingSnapshot(
                        replaced = matched,
                        next = StreamingParseSnapshot(
                            markdown = markdown,
                            blocks = combined,
                            splitBlockIndex = newSplitBlockIndex,
                            splitCharOffset = newSplitCharOffset,
                            hasCarriageReturn = false,
                            containsComment = false,
                            hasLinkRefsOrFootnotes = false,
                            sawUnclosedBlockOpener = tailParsed.sawUnclosedBlockOpener,
                        ),
                    )
                    return combined
                }
            }
        }

        val full = parseUncachedWithMeta(markdown)
        storeStreamingSnapshot(
            replaced = matched,
            next = StreamingParseSnapshot(
                markdown = markdown,
                blocks = full.blocks,
                splitBlockIndex = full.lastTopLevelBlockIndex,
                splitCharOffset = full.lastTopLevelBlockStartOffset,
                hasCarriageReturn = full.hasCarriageReturn,
                containsComment = full.containsComment,
                hasLinkRefsOrFootnotes = full.hasLinkRefsOrFootnotes,
                sawUnclosedBlockOpener = full.sawUnclosedBlockOpener,
            ),
        )
        return full.blocks
    }

    private fun storeStreamingSnapshot(
        replaced: StreamingParseSnapshot?,
        next: StreamingParseSnapshot,
    ) {
        streamingSnapshotLock.withLock {
            if (replaced != null) {
                val idx = streamingSnapshots.indexOfFirst { it === replaced }
                if (idx >= 0) {
                    streamingSnapshots.removeAt(idx)
                }
            }
            streamingSnapshots.add(next)
            while (streamingSnapshots.size > STREAMING_SNAPSHOT_MAX_ENTRIES) {
                streamingSnapshots.removeAt(0)
            }
        }
    }

    private fun boundaryContains(prev: String, appended: String, needle: String): Boolean {
        val windowRadius = needle.length - 1
        if (windowRadius <= 0 || prev.isEmpty() || appended.isEmpty()) return false
        val prevStart = (prev.length - windowRadius).coerceAtLeast(0)
        val appEnd = windowRadius.coerceAtMost(appended.length)
        return (prev.substring(prevStart) + appended.substring(0, appEnd)).contains(needle)
    }

    private const val MAX_MARKDOWN_NESTING_DEPTH = 12

    private fun parseUncached(
        markdown: String,
        inheritedLinkRefs: Map<String, String> = emptyMap(),
        depth: Int = 0,
    ): List<MarkdownBlock> = parseUncachedWithMeta(markdown, inheritedLinkRefs, depth).blocks

    private fun parseUncachedWithMeta(
        markdown: String,
        inheritedLinkRefs: Map<String, String> = emptyMap(),
        depth: Int = 0,
    ): ParsedDocument {
        if (markdown.isBlank()) {
            return ParsedDocument(
                blocks = emptyList(),
                lastTopLevelBlockIndex = -1,
                lastTopLevelBlockStartOffset = 0,
                hasCarriageReturn = false,
                containsComment = false,
                hasLinkRefsOrFootnotes = false,
                sawUnclosedBlockOpener = false,
            )
        }
        val hasCarriageReturn = markdown.contains('\r')
        val crNormalizedRaw = if (hasCarriageReturn) {
            markdown.replace("\r\n", "\n").replace("\r", "\n")
        } else {
            markdown
        }
        val crNormalized = if (depth == 0) stripLeadingYamlFrontmatter(crNormalizedRaw) else crNormalizedRaw
        val containsComment = crNormalized.contains("<!--")
        val normalized = if (containsComment) stripHtmlCommentsOutsideFences(crNormalized) else crNormalized
        val rawLines = normalized.lines()
        val lineStartOffsets = IntArray(rawLines.size)
        var runningOffset = 0
        for (li in rawLines.indices) {
            lineStartOffsets[li] = runningOffset
            runningOffset += rawLines[li].length + 1
        }

        // Pre-pass: extract reference-style link definitions ([id]: url) and footnote definitions ([^id]: text)
        // outside fenced & 4-space indented code blocks.
        val linkRefs = LinkedHashMap<String, String>(inheritedLinkRefs)
        val footnotes = ArrayList<Pair<String, String>>()
        val lines = ArrayList<String>(rawLines.size)
        val keptRawIndices = ArrayList<Int>(rawLines.size)
        run {
            var inFence = false
            var fenceChar = '\u0000'
            var fenceLen = 0
            var fenceBaseIndent = 0
            var prevBlank = true
            var inIndented = false
            var listContentIndent = -1
            var i = 0
            while (i < rawLines.size) {
                val raw = rawLines[i]
                val trimmed = raw.trimStart()
                val indent = countLeadingIndentSpaces(raw)
                val inListContext = listContentIndent >= 0
                if (!inFence && (prevBlank || inIndented) && indent >= 4 && trimmed.isNotEmpty()) {
                    inIndented = true
                    prevBlank = false
                    lines.add(raw)
                    keptRawIndices.add(i)
                    i++
                    continue
                }
                if (trimmed.isEmpty()) {
                    inIndented = false
                    prevBlank = true
                    lines.add(raw)
                    keptRawIndices.add(i)
                    i++
                    continue
                }
                inIndented = false
                val listItem = if (!inFence) parseListItemStart(trimmed) else null
                if (listItem != null) {
                    listContentIndent = indent + listItem.contentOffset
                } else if (!inFence && inListContext && indent < listContentIndent && indent < 4) {
                    listContentIndent = if (indent > 0) indent else -1
                }
                val fence = parseOpeningFence(trimmed)
                if (!inFence && fence != null && (indent < 4 || inListContext)) {
                    inFence = true
                    fenceChar = fence.char
                    fenceLen = fence.length
                    fenceBaseIndent = if (inListContext && indent >= 2) indent else 0
                    prevBlank = false
                    lines.add(raw)
                    keptRawIndices.add(i)
                    i++
                    continue
                }
                if (inFence) {
                    if (indent <= fenceBaseIndent + 3 && isClosingFence(trimmed, fenceChar, fenceLen)) {
                        inFence = false
                        fenceChar = '\u0000'
                        fenceLen = 0
                        fenceBaseIndent = 0
                    }
                    prevBlank = false
                    lines.add(raw)
                    keptRawIndices.add(i)
                    i++
                    continue
                }

                // Footnote definition: [^id]: body (+ indented continuation lines)
                val fnMatch = FOOTNOTE_DEF_REGEX.matchEntire(raw)
                if (fnMatch != null) {
                    val fnId = fnMatch.groupValues[1].trim()
                    val fnParts = mutableListOf(fnMatch.groupValues[2].trim())
                    i++
                    while (i < rawLines.size) {
                        val cont = rawLines[i]
                        if (cont.isBlank()) break
                        if (countLeadingIndentSpaces(cont) >= 2 &&
                            !FOOTNOTE_DEF_REGEX.matches(cont) &&
                            !LINK_REF_DEF_REGEX.matches(cont)
                        ) {
                            fnParts.add(cont.trim())
                            i++
                        } else {
                            break
                        }
                    }
                    footnotes.add(fnId to fnParts.filter { it.isNotEmpty() }.joinToString(" "))
                    prevBlank = true
                    continue
                }

                // Link reference definition: [id]: url "title" (cannot interrupt a paragraph)
                val refMatch = if (prevBlank) LINK_REF_DEF_REGEX.matchEntire(raw) else null
                if (refMatch != null) {
                    val refKey = normalizeLinkRefLabel(refMatch.groupValues[1])
                    var refDest = (refMatch.groupValues[2].ifEmpty { refMatch.groupValues[3] }).trim()
                    var consumedLines = 1
                    if (refDest.isEmpty() && i + 1 < rawLines.size) {
                        val nextRaw = rawLines[i + 1]
                        val nextTrim = nextRaw.trim()
                        if (nextTrim.isNotEmpty() && countLeadingIndentSpaces(nextRaw) >= 1) {
                            refDest = nextTrim
                            consumedLines = 2
                        }
                    }
                    refDest = decodeHtmlEntitiesInText(refDest)
                    if (refKey.isNotEmpty() && refDest.isNotEmpty() && refKey !in linkRefs) {
                        linkRefs[refKey] = refDest
                    }
                    prevBlank = true
                    i += consumedLines
                    continue
                }

                prevBlank = false
                lines.add(raw)
                keptRawIndices.add(i)
                i++
            }
        }

        val hasLinkRefsOrFootnotes = linkRefs.isNotEmpty() || footnotes.isNotEmpty()
        val blocks = mutableListOf<MarkdownBlock>()
        var idx = 0
        val paragraphBuf = mutableListOf<Pair<String, Boolean>>()
        // Stack of (markerIndentSpaces, contentIndentSpaces) for active nested list context
        val listIndentStack = ArrayList<Pair<Int, Int>>()
        var lastTopLevelBlockIndex = -1
        var lastTopLevelBlockStartLine = 0
        var paragraphStartLine = -1
        var paragraphStartAtTopLevel = false
        var paragraphIndentLevel = 0
        var sawUnclosedBlockOpener = false

        fun markTopLevelBlock(startLine: Int) {
            lastTopLevelBlockIndex = blocks.size
            lastTopLevelBlockStartLine = startLine
        }

        fun resolveRefs(text: String): String =
            if (linkRefs.isEmpty()) text else resolveReferenceLinksInLine(text, linkRefs)

        fun flushParagraph() {
            if (paragraphBuf.isNotEmpty()) {
                val sb = StringBuilder()
                paragraphBuf.forEachIndexed { i, (text, hardBreakAfter) ->
                    sb.append(text)
                    if (i < paragraphBuf.lastIndex) {
                        sb.append(if (hardBreakAfter) "\n" else " ")
                    }
                }
                val content = resolveRefs(sb.toString().trim())
                if (content.isNotEmpty()) {
                    if (paragraphStartAtTopLevel && paragraphStartLine >= 0) {
                        markTopLevelBlock(paragraphStartLine)
                    }
                    blocks += MarkdownBlock.Paragraph(content, indentLevel = paragraphIndentLevel)
                }
                paragraphBuf.clear()
                paragraphStartLine = -1
                paragraphStartAtTopLevel = false
                paragraphIndentLevel = 0
            }
        }

        fun nestedBlockIndentFor(indentSpaces: Int): Int {
            while (listIndentStack.isNotEmpty() && indentSpaces < listIndentStack.last().first + 2) {
                listIndentStack.removeAt(listIndentStack.lastIndex)
            }
            return listIndentStack.size.coerceIn(0, 5)
        }

        while (idx < lines.size) {
            val line = lines[idx]
            val indentSpaces = countLeadingIndentSpaces(line)
            val trimmed = line.trimStart()

            // 0. Blank line
            if (trimmed.isBlank()) {
                flushParagraph()
                idx++
                continue
            }

            // 1. Setext heading underline (=== -> H1, --- -> H2) immediately after paragraph lines
            if (paragraphBuf.isNotEmpty() && indentSpaces < 4 &&
                (SETEXT_H1_REGEX.matches(trimmed) || SETEXT_H2_REGEX.matches(trimmed))
            ) {
                val level = if (trimmed[0] == '=') 1 else 2
                val headingText = resolveRefs(joinLinesWithHardBreaks(paragraphBuf))
                val startLine = paragraphStartLine
                val topLevel = paragraphStartAtTopLevel && startLine >= 0
                paragraphBuf.clear()
                paragraphStartLine = -1
                paragraphStartAtTopLevel = false
                paragraphIndentLevel = 0
                listIndentStack.clear()
                if (headingText.isNotEmpty()) {
                    if (topLevel) {
                        markTopLevelBlock(startLine)
                    }
                    blocks += MarkdownBlock.Heading(level = level, text = headingText)
                }
                idx++
                continue
            }

            // 2. Fenced code block (``` or ~~~, 3+ fence chars) and ````carousel image groups
            //    Supports both top-level and list-indented fenced blocks!
            val fence = parseOpeningFence(trimmed)
            if (fence != null && (indentSpaces < 4 || listIndentStack.isNotEmpty())) {
                val blockStartLine = idx
                val startedAtTopLevel = indentSpaces == 0 || (listIndentStack.isEmpty() && indentSpaces < 4)
                flushParagraph()
                val blockIndentLevel = if (listIndentStack.isNotEmpty() && indentSpaces >= 2) {
                    nestedBlockIndentFor(indentSpaces)
                } else {
                    listIndentStack.clear()
                    0
                }
                val stripCols = if (blockIndentLevel > 0) indentSpaces else 0
                val codeLines = mutableListOf<String>()
                idx++
                while (idx < lines.size) {
                    val fenceLine = lines[idx]
                    if (countLeadingIndentSpaces(fenceLine) <= stripCols + 3 &&
                        isClosingFence(fenceLine.trimStart(), fence.char, fence.length)
                    ) {
                        break
                    }
                    codeLines += if (stripCols > 0) stripLeadingIndentColumns(fenceLine, stripCols) else fenceLine
                    idx++
                }
                if (startedAtTopLevel && blockIndentLevel == 0) {
                    markTopLevelBlock(blockStartLine)
                }
                if (isCarouselFenceInfo(fence.language)) {
                    val carouselImages = extractCarouselImages(codeLines.joinToString("\n"))
                        .map { MarkdownBlock.Image(alt = it.alt, url = it.rawUrl) }
                    when {
                        carouselImages.size == 1 -> blocks += carouselImages[0]
                        carouselImages.size > 1 -> blocks += MarkdownBlock.ImageGroup(carouselImages)
                        else -> blocks += MarkdownBlock.CodeBlock(
                            language = fence.language,
                            lines = codeLines,
                            title = fence.title,
                            indentLevel = blockIndentLevel,
                        )
                    }
                } else {
                    blocks += MarkdownBlock.CodeBlock(
                        language = fence.language,
                        lines = codeLines,
                        title = fence.title,
                        indentLevel = blockIndentLevel,
                    )
                }
                if (idx < lines.size) idx++
                continue
            }

            // 3. 4-space indented code block (when not continuing a paragraph and not inside list nesting)
            val listContentIndent = listIndentStack.lastOrNull()?.second ?: 0
            val isIndentedCode = paragraphBuf.isEmpty() && (
                (listIndentStack.isEmpty() && indentSpaces >= 4) ||
                    (listIndentStack.isNotEmpty() &&
                        indentSpaces >= listContentIndent + 4 &&
                        parseListItemStart(trimmed) == null &&
                        !trimmed.startsWith(">"))
                )
            if (isIndentedCode) {
                val blockStartLine = idx
                val startedAtTopLevel = listIndentStack.isEmpty()
                val blockIndentLevel = if (listIndentStack.isNotEmpty()) listIndentStack.size.coerceIn(0, 5) else 0
                val stripCols = if (blockIndentLevel > 0) listContentIndent + 4 else 4
                val codeLines = mutableListOf<String>()
                while (idx < lines.size) {
                    val cur = lines[idx]
                    if (cur.isBlank()) {
                        codeLines += ""
                        idx++
                        continue
                    }
                    if (countLeadingIndentSpaces(cur) >= stripCols) {
                        codeLines += stripLeadingIndentColumns(cur, stripCols)
                        idx++
                        continue
                    }
                    break
                }
                while (codeLines.isNotEmpty() && codeLines.last().isEmpty()) {
                    codeLines.removeAt(codeLines.lastIndex)
                }
                if (codeLines.isNotEmpty()) {
                    if (startedAtTopLevel && blockIndentLevel == 0) {
                        markTopLevelBlock(blockStartLine)
                    }
                    blocks += MarkdownBlock.CodeBlock(
                        language = "",
                        lines = codeLines,
                        indentLevel = blockIndentLevel,
                    )
                }
                continue
            }

            // 4. Display math block $$...$$ (single-line, content on open/close lines, or multi-line)
            if (indentSpaces < 4 && trimmed.startsWith("$$")) {
                val blockStartLine = idx
                val startedAtTopLevel = indentSpaces == 0 || listIndentStack.isEmpty()
                val afterOpen = trimmed.substring(2)
                val sameLineCloseIdx = afterOpen.indexOf("$$")
                if (sameLineCloseIdx >= 0) {
                    flushParagraph()
                    listIndentStack.clear()
                    val expr = afterOpen.substring(0, sameLineCloseIdx).trim()
                    if (expr.isNotEmpty()) {
                        if (startedAtTopLevel) {
                            markTopLevelBlock(blockStartLine)
                        }
                        blocks += MarkdownBlock.MathBlock(expr)
                    }
                    idx++
                    continue
                } else {
                    var scan = idx + 1
                    var closeLineIdx = -1
                    var closePos = -1
                    while (scan < lines.size) {
                        val p = lines[scan].indexOf("$$")
                        if (p >= 0) {
                            closeLineIdx = scan
                            closePos = p
                            break
                        }
                        scan++
                    }
                    if (closeLineIdx >= 0) {
                        val parts = ArrayList<String>()
                        val firstPart = afterOpen.trim()
                        if (firstPart.isNotEmpty()) parts.add(firstPart)
                        for (k in idx + 1 until closeLineIdx) parts.add(lines[k])
                        val lastPart = lines[closeLineIdx].substring(0, closePos).trim()
                        if (lastPart.isNotEmpty()) parts.add(lastPart)
                        flushParagraph()
                        listIndentStack.clear()
                        val expr = parts.joinToString("\n").trim()
                        if (expr.isNotEmpty()) {
                            if (startedAtTopLevel) {
                                markTopLevelBlock(blockStartLine)
                            }
                            blocks += MarkdownBlock.MathBlock(expr)
                        }
                        idx = closeLineIdx + 1
                        continue
                    } else {
                        sawUnclosedBlockOpener = true
                    }
                }
            }

            // 5. Collapsible <details><summary>...</summary>...</details> block
            if (indentSpaces < 4 && trimmed.startsWith("<details", ignoreCase = true)) {
                val openMatch = DETAILS_OPEN_REGEX.matchEntire(trimmed)
                if (openMatch != null) {
                    val blockStartLine = idx
                    val startedAtTopLevel = indentSpaces == 0 || listIndentStack.isEmpty()
                    val openTag = trimmed.substringBefore('>')
                    val openByDefault = DETAILS_OPEN_ATTR_REGEX.containsMatchIn(openTag)
                    val innerLines = mutableListOf<String>()
                    val firstRemainder = openMatch.groupValues[1]
                    var closed = false
                    var scan = idx + 1
                    val sameLineClose = DETAILS_CLOSE_REGEX.matchEntire(firstRemainder)
                    if (sameLineClose != null) {
                        if (sameLineClose.groupValues[1].isNotBlank()) innerLines += sameLineClose.groupValues[1]
                        closed = true
                    } else {
                        if (firstRemainder.isNotBlank()) innerLines += firstRemainder
                        var nestedDepth = 0
                        var scanInFence = false
                        var scanFenceChar = '\u0000'
                        var scanFenceLen = 0
                        while (scan < lines.size) {
                            val rawLine = lines[scan]
                            val lineTrim = rawLine.trim()
                            if (scanInFence) {
                                if (isClosingFence(lineTrim, scanFenceChar, scanFenceLen)) {
                                    scanInFence = false
                                    scanFenceChar = '\u0000'
                                    scanFenceLen = 0
                                }
                                innerLines += rawLine
                                scan++
                                continue
                            }
                            val fenceHere = parseOpeningFence(lineTrim)
                            if (fenceHere != null) {
                                scanInFence = true
                                scanFenceChar = fenceHere.char
                                scanFenceLen = fenceHere.length
                                innerLines += rawLine
                                scan++
                                continue
                            }
                            val closeMatch = DETAILS_CLOSE_REGEX.matchEntire(lineTrim)
                            if (closeMatch != null) {
                                if (nestedDepth > 0) {
                                    nestedDepth--
                                    innerLines += rawLine
                                    scan++
                                    continue
                                }
                                if (closeMatch.groupValues[1].isNotBlank()) innerLines += closeMatch.groupValues[1]
                                closed = true
                                scan++
                                break
                            }
                            val openHere = countDetailsOpenTags(lineTrim)
                            if (openHere > 0) nestedDepth += openHere
                            innerLines += rawLine
                            scan++
                        }
                    }
                    if (closed) {
                        flushParagraph()
                        listIndentStack.clear()
                        val rawInner = innerLines.joinToString("\n")
                        val summaryMatch = SUMMARY_INLINE_REGEX.find(rawInner)
                        val summaryText: String
                        val bodyMarkdown: String
                        if (summaryMatch != null) {
                            summaryText = summaryMatch.groupValues[1].trim()
                            bodyMarkdown = rawInner.removeRange(summaryMatch.range).trim()
                        } else {
                            summaryText = ""
                            bodyMarkdown = rawInner.trim()
                        }
                        val innerBlocks = if (bodyMarkdown.isEmpty()) {
                            emptyList()
                        } else if (depth >= MAX_MARKDOWN_NESTING_DEPTH) {
                            listOf(MarkdownBlock.Paragraph(resolveRefs(bodyMarkdown)))
                        } else {
                            parseUncached(bodyMarkdown, linkRefs, depth + 1)
                        }
                        if (startedAtTopLevel) {
                            markTopLevelBlock(blockStartLine)
                        }
                        blocks += MarkdownBlock.Details(
                            summary = resolveRefs(summaryText),
                            blocks = innerBlocks,
                            openByDefault = openByDefault,
                        )
                        idx = scan
                        continue
                    } else {
                        sawUnclosedBlockOpener = true
                    }
                }
            }

            // 6. Horizontal rule (---, ***, ___) — checked before bullet lists
            if (indentSpaces < 4 && isHorizontalRuleLine(trimmed)) {
                val blockStartLine = idx
                val startedAtTopLevel = indentSpaces == 0 || listIndentStack.isEmpty()
                flushParagraph()
                listIndentStack.clear()
                if (startedAtTopLevel) {
                    markTopLevelBlock(blockStartLine)
                }
                blocks += MarkdownBlock.HorizontalRule
                idx++
                continue
            }

            // 7. Headings H1–H6
            val headingMatch = if (indentSpaces < 4) HEADING_LINE_REGEX.matchEntire(trimmed) else null
            if (headingMatch != null) {
                val blockStartLine = idx
                val startedAtTopLevel = indentSpaces == 0 || listIndentStack.isEmpty()
                flushParagraph()
                listIndentStack.clear()
                val level = headingMatch.groupValues[1].length
                val rawTitle = headingMatch.groupValues[2].orEmpty().trim()
                val strippedTitle = when {
                    rawTitle.isEmpty() -> ""
                    rawTitle.all { it == '#' } -> ""
                    else -> rawTitle.replace(HEADING_TRAILING_HASH_REGEX, "").trim()
                }
                val title = resolveRefs(strippedTitle)
                if (startedAtTopLevel) {
                    markTopLevelBlock(blockStartLine)
                }
                blocks += MarkdownBlock.Heading(level = level, text = title)
                idx++
                continue
            }

            // 8. Blockquotes & GitHub Alerts (supports nested under list items)
            if (trimmed.startsWith(">")) {
                val blockStartLine = idx
                val startedAtTopLevel = indentSpaces == 0 || listIndentStack.isEmpty()
                flushParagraph()
                val quoteIndentLevel = if (listIndentStack.isNotEmpty() && indentSpaces >= 2) {
                    nestedBlockIndentFor(indentSpaces)
                } else {
                    listIndentStack.clear()
                    0
                }
                val quoteLines = mutableListOf<String>()
                while (idx < lines.size) {
                    val rawQuoteLine = lines[idx]
                    val qt = rawQuoteLine.trimStart()
                    if (qt.startsWith(">")) {
                        val afterGt = qt.removePrefix(">")
                        val content = when {
                            afterGt.startsWith("\t") -> afterGt.drop(1)
                            afterGt.startsWith(" ") -> afterGt.drop(1)
                            else -> afterGt
                        }
                        quoteLines += content
                        idx++
                        continue
                    }
                    if (qt.isBlank()) break
                    // CommonMark lazy paragraph continuation inside blockquotes
                    if (quoteLines.isNotEmpty() && quoteLines.last().isNotBlank() &&
                        !isStructuralBlockStart(rawQuoteLine, lines.getOrNull(idx + 1))
                    ) {
                        quoteLines += rawQuoteLine.trim()
                        idx++
                        continue
                    }
                    break
                }
                var alertKind: MarkdownAlertKind? = null
                var alertTitle = ""
                val innerLines = if (quoteLines.isNotEmpty()) {
                    val alertMatch = ALERT_HEADER_REGEX.matchEntire(quoteLines.first().trim())
                    if (alertMatch != null) {
                        alertKind = when (alertMatch.groupValues[1].uppercase()) {
                            "NOTE" -> MarkdownAlertKind.NOTE
                            "TIP" -> MarkdownAlertKind.TIP
                            "IMPORTANT" -> MarkdownAlertKind.IMPORTANT
                            "WARNING" -> MarkdownAlertKind.WARNING
                            "CAUTION" -> MarkdownAlertKind.CAUTION
                            else -> null
                        }
                        alertTitle = alertMatch.groupValues[2].trim()
                        quoteLines.drop(1)
                    } else {
                        quoteLines
                    }
                } else {
                    quoteLines
                }
                val innerBlocks = if (innerLines.isEmpty()) {
                    emptyList()
                } else if (depth >= MAX_MARKDOWN_NESTING_DEPTH) {
                    val flat = innerLines.joinToString("\n").trim()
                    if (flat.isEmpty()) emptyList() else listOf(MarkdownBlock.Paragraph(resolveRefs(flat)))
                } else {
                    parseUncached(innerLines.joinToString("\n"), linkRefs, depth + 1)
                }
                if (startedAtTopLevel && quoteIndentLevel == 0) {
                    markTopLevelBlock(blockStartLine)
                }
                blocks += MarkdownBlock.Blockquote(
                    alertKind = alertKind,
                    blocks = innerBlocks,
                    indentLevel = quoteIndentLevel,
                    alertTitle = resolveRefs(alertTitle),
                )
                continue
            }

            // 8b. Standalone Markdown Image line `![alt](url)` (single or multi-image row)
            val standaloneImage = parseStandaloneImageBlock(resolveRefs(trimmed))
            if (standaloneImage != null) {
                val blockStartLine = idx
                val startedAtTopLevel = indentSpaces == 0 || listIndentStack.isEmpty()
                flushParagraph()
                if (indentSpaces == 0) listIndentStack.clear()
                if (startedAtTopLevel) {
                    markTopLevelBlock(blockStartLine)
                }
                blocks += standaloneImage
                idx++
                continue
            }

            // 9. GFM Tables (supports nested under list items + rows starting with `-` / `>`)
            if (idx + 1 < lines.size && hasUnescapedTableSeparator(line)) {
                val alignments = parseTableSeparatorRow(lines[idx + 1])
                if (alignments != null) {
                    val headers = splitTableCells(line).map(::resolveRefs)
                    if (headers.isNotEmpty() && headers.size == alignments.size) {
                        val blockStartLine = idx
                        val startedAtTopLevel = indentSpaces == 0 || listIndentStack.isEmpty()
                        flushParagraph()
                        val tableIndentLevel = if (listIndentStack.isNotEmpty() && indentSpaces >= 2) {
                            nestedBlockIndentFor(indentSpaces)
                        } else {
                            listIndentStack.clear()
                            0
                        }
                        idx += 2
                        val rows = mutableListOf<List<String>>()
                        while (idx < lines.size) {
                            val rowLine = lines[idx]
                            val rowTrimmed = rowLine.trimStart()
                            if (rowTrimmed.isBlank() ||
                                rowTrimmed.startsWith(">") ||
                                !hasUnescapedTableSeparator(rowLine) ||
                                parseOpeningFence(rowTrimmed) != null ||
                                isHorizontalRuleLine(rowTrimmed) ||
                                HEADING_LINE_REGEX.matches(rowTrimmed)
                            ) {
                                break
                            }
                            val cellBudget = headers.size.toLong() * (rows.size + 1)
                            if (rows.size < MAX_TABLE_PARSE_ROWS && cellBudget <= MAX_TABLE_PARSE_CELLS) {
                                val rawCells = splitTableCells(rowLine)
                                rows += List(headers.size) { col -> resolveRefs(rawCells.getOrElse(col) { "" }) }
                            }
                            idx++
                        }
                        if (startedAtTopLevel && tableIndentLevel == 0) {
                            markTopLevelBlock(blockStartLine)
                        }
                        blocks += MarkdownBlock.Table(
                            headers = headers,
                            alignments = alignments,
                            rows = rows,
                            indentLevel = tableIndentLevel,
                        )
                        continue
                    }
                }
            }

            // 10. Unordered / Task / Ordered (`1.` and `1)`) lists with clean 2-or-4 space nesting
            val listStart = parseListItemStart(trimmed)
            if (listStart != null) {
                val blockStartLine = idx
                flushParagraph()
                while (listIndentStack.isNotEmpty() && indentSpaces < listIndentStack.last().first) {
                    listIndentStack.removeAt(listIndentStack.lastIndex)
                }
                if (listIndentStack.isEmpty() || indentSpaces > listIndentStack.last().first) {
                    listIndentStack.add(indentSpaces to (indentSpaces + listStart.contentOffset))
                } else {
                    listIndentStack[listIndentStack.lastIndex] = indentSpaces to (indentSpaces + listStart.contentOffset)
                }
                val indentLevel = (listIndentStack.size - 1).coerceIn(0, 5)
                val itemParts = mutableListOf(extractLineTextAndHardBreak(listStart.rawText))
                idx++
                while (idx < lines.size) {
                    val nextLine = lines[idx]
                    val nextTrimmed = nextLine.trimStart()
                    if (nextTrimmed.isBlank()) break
                    if (isStructuralBlockStart(nextLine, lines.getOrNull(idx + 1))) break
                    val nextIndent = countLeadingIndentSpaces(nextLine)
                    if (nextIndent <= indentSpaces) {
                        // CommonMark lazy paragraph continuation inside a list item
                        if (trimmed.startsWith(">")) break
                    }
                    itemParts += extractLineTextAndHardBreak(nextLine)
                    idx++
                }
                val itemText = resolveRefs(joinLinesWithHardBreaks(itemParts))
                var resolvedMarker = listStart.marker
                val delim = resolvedMarker.lastOrNull()
                val firstChar = resolvedMarker.firstOrNull()
                if (indentSpaces == 0 && indentLevel == 0) {
                    markTopLevelBlock(blockStartLine)
                }
                if (delim != null && (delim == '.' || delim == ')')) {
                    val prevBlock = blocks.lastOrNull() as? MarkdownBlock.BulletItem
                    if (firstChar != null && firstChar.isDigit() && prevBlock != null &&
                        prevBlock.indentLevel == indentLevel &&
                        prevBlock.marker.lastOrNull() == delim &&
                        prevBlock.marker.firstOrNull()?.isDigit() == true
                    ) {
                        val prevNum = prevBlock.marker.dropLast(1).toIntOrNull()
                        val curNum = resolvedMarker.dropLast(1).toIntOrNull()
                        if (prevNum != null && curNum != null) {
                            resolvedMarker = "${prevNum + 1}$delim"
                        }
                    }
                }
                blocks += MarkdownBlock.BulletItem(
                    marker = resolvedMarker,
                    text = itemText,
                    indentLevel = indentLevel,
                    checked = listStart.checked,
                )
                continue
            }

            // 11. Paragraph line (with hard line-break preservation)
            if (indentSpaces == 0) {
                listIndentStack.clear()
            }
            if (paragraphBuf.isEmpty()) {
                paragraphStartLine = idx
                paragraphStartAtTopLevel = listIndentStack.isEmpty()
                paragraphIndentLevel = if (listIndentStack.isNotEmpty() && indentSpaces >= 2) {
                    listIndentStack.size.coerceIn(0, 5)
                } else {
                    0
                }
            }
            paragraphBuf += extractLineTextAndHardBreak(line)
            idx++
        }

        flushParagraph()
        if (footnotes.isNotEmpty()) {
            blocks += MarkdownBlock.Footnotes(
                items = footnotes.map { (id, body) -> id to resolveRefs(body) },
            )
        }
        val rawSplitLine = keptRawIndices.getOrNull(lastTopLevelBlockStartLine) ?: -1
        val safeSplitBlockIndex = if (lastTopLevelBlockIndex in blocks.indices &&
            rawSplitLine in lineStartOffsets.indices
        ) {
            lastTopLevelBlockIndex
        } else {
            -1
        }
        val safeSplitOffset = if (safeSplitBlockIndex >= 0) {
            lineStartOffsets[rawSplitLine]
        } else {
            0
        }
        return ParsedDocument(
            blocks = blocks,
            lastTopLevelBlockIndex = safeSplitBlockIndex,
            lastTopLevelBlockStartOffset = safeSplitOffset,
            hasCarriageReturn = hasCarriageReturn,
            containsComment = containsComment,
            hasLinkRefsOrFootnotes = hasLinkRefsOrFootnotes,
            sawUnclosedBlockOpener = sawUnclosedBlockOpener,
            linkRefs = linkRefs,
        )
    }

    private fun countDetailsOpenTags(line: String): Int {
        var count = 0
        var pos = 0
        while (pos < line.length) {
            val idx = line.indexOf("<details", startIndex = pos, ignoreCase = true)
            if (idx < 0) break
            val afterIdx = idx + "<details".length
            if (afterIdx < line.length) {
                val c = line[afterIdx]
                if (c == '>' || c == ' ' || c == '\t' || c == '/') count++
            } else {
                count++
            }
            pos = afterIdx
        }
        return count
    }

    private fun collectLinkRefDefinitions(markdown: String): Map<String, String> {
        if (!markdown.contains('[') || !markdown.contains("]:") && !markdown.contains("]: ")) return emptyMap()
        val out = LinkedHashMap<String, String>()
        val lines = markdown.replace("\r\n", "\n").replace("\r", "\n").split('\n')
        var inFence = false
        var fenceChar = '\u0000'
        var fenceLen = 0
        var prevBlank = true
        var i = 0
        while (i < lines.size) {
            val raw = lines[i]
            val trimmed = raw.trimStart()
            if (trimmed.isEmpty()) {
                prevBlank = true
                i++
                continue
            }
            val fence = parseOpeningFence(trimmed)
            if (!inFence && fence != null && countLeadingIndentSpaces(raw) < 4) {
                inFence = true
                fenceChar = fence.char
                fenceLen = fence.length
                prevBlank = false
                i++
                continue
            }
            if (inFence) {
                if (isClosingFence(trimmed, fenceChar, fenceLen)) inFence = false
                prevBlank = false
                i++
                continue
            }
            if (prevBlank) {
                val refMatch = LINK_REF_DEF_REGEX.matchEntire(raw)
                if (refMatch != null) {
                    val key = normalizeLinkRefLabel(refMatch.groupValues[1])
                    var dest = (refMatch.groupValues[2].ifEmpty { refMatch.groupValues[3] }).trim()
                    var consumed = 1
                    if (dest.isEmpty() && i + 1 < lines.size) {
                        val nextTrim = lines[i + 1].trim()
                        if (nextTrim.isNotEmpty() && countLeadingIndentSpaces(lines[i + 1]) >= 1) {
                            dest = nextTrim
                            consumed = 2
                        }
                    }
                    if (key.isNotEmpty() && dest.isNotEmpty() && key !in out) {
                        out[key] = decodeHtmlEntitiesInText(dest)
                    }
                    prevBlank = true
                    i += consumed
                    continue
                }
            }
            prevBlank = false
            i++
        }
        return out
    }

    private fun stripLeadingYamlFrontmatter(markdown: String): String {
        if (!markdown.startsWith("---")) return markdown
        val firstNl = markdown.indexOf('\n')
        if (firstNl < 0) return markdown
        val firstLine = markdown.substring(0, firstNl).trim()
        if (firstLine != "---") return markdown
        var lineStart = firstNl + 1
        var endLineStart = -1
        var endLineEnd = -1
        var hasKeyValue = false
        var sawMetaLine = false
        while (lineStart <= markdown.length) {
            val nl = markdown.indexOf('\n', lineStart)
            val lineEnd = if (nl < 0) markdown.length else nl
            val line = markdown.substring(lineStart, lineEnd)
            val t = line.trim()
            if (t == "---" || t == "...") {
                if (hasKeyValue) {
                    endLineStart = lineStart
                    endLineEnd = lineEnd
                }
                break
            }
            if (t.isEmpty()) return markdown
            if (!t.startsWith("#")) {
                sawMetaLine = true
                if (t.contains(':')) hasKeyValue = true
            }
            if (nl < 0) break
            lineStart = nl + 1
        }
        if (!hasKeyValue || !sawMetaLine || endLineEnd < 0) return markdown
        val after = if (endLineEnd < markdown.length) markdown.substring(endLineEnd + 1) else ""
        return after.trimStart('\n')
    }

    private data class FenceHeader(
        val char: Char,
        val length: Int,
        val language: String,
        val title: String,
    )
    private data class ListItemStart(
        val marker: String,
        val rawText: String,
        val checked: Boolean?,
        val contentOffset: Int,
    )

    private fun parseOpeningFence(trimmed: String): FenceHeader? {
        if (trimmed.length < 3) return null
        val ch = trimmed[0]
        if (ch != '`' && ch != '~') return null
        var len = 0
        while (len < trimmed.length && trimmed[len] == ch) len++
        if (len < 3) return null
        val info = trimmed.substring(len)
        if (ch == '`' && info.contains('`')) return null
        val (language, title) = parseFenceInfo(info)
        return FenceHeader(char = ch, length = len, language = language, title = title)
    }

    private fun parseFenceInfo(rawInfo: String): Pair<String, String> {
        val trimmed = rawInfo.trim()
        if (trimmed.isEmpty()) return "" to ""

        var title = ""
        val attrMatch = FENCE_TITLE_ATTR_REGEX.find(trimmed)
        if (attrMatch != null) {
            title = (
                attrMatch.groupValues[1].ifEmpty {
                    attrMatch.groupValues[2].ifEmpty { attrMatch.groupValues[3] }
                }
                ).trim()
        }

        val firstToken = trimmed.substringBefore(' ').substringBefore('\t').trim()
        if (firstToken.isEmpty() || firstToken.contains('=') || firstToken.startsWith('{')) {
            return "" to title
        }

        val colonIdx = firstToken.indexOf(':')
        if (colonIdx > 0) {
            val langPart = firstToken.substring(0, colonIdx).trim()
            val pathPart = firstToken.substring(colonIdx + 1).trim()
            if (langPart.isNotEmpty()) {
                return langPart to title.ifEmpty { pathPart }
            }
        }

        return firstToken to title
    }

    private fun isClosingFence(trimmed: String, fenceChar: Char, minLength: Int): Boolean {
        var len = 0
        while (len < trimmed.length && trimmed[len] == fenceChar) len++
        if (len < minLength) return false
        return trimmed.substring(len).isBlank()
    }

    private fun parseListItemStart(trimmed: String): ListItemStart? {
        val isBullet = (trimmed.length == 1 && (trimmed[0] == '-' || trimmed[0] == '*' || trimmed[0] == '+')) ||
            (trimmed.length >= 2 &&
                (trimmed[0] == '-' || trimmed[0] == '*' || trimmed[0] == '+') &&
                (trimmed[1] == ' ' || trimmed[1] == '\t'))
        if (isBullet) {
            val rest = if (trimmed.length == 1) "" else trimmed.substring(2).trimStart()
            val taskMatch = TASK_ITEM_PREFIX_REGEX.matchEntire(rest)
            return if (taskMatch != null) {
                val checked = taskMatch.groupValues[1].equals("x", ignoreCase = true)
                ListItemStart(marker = "•", rawText = taskMatch.groupValues[2], checked = checked, contentOffset = 2)
            } else {
                ListItemStart(marker = "•", rawText = rest, checked = null, contentOffset = 2)
            }
        }
        val numberedMatch = NUMBERED_ITEM_REGEX.matchEntire(trimmed)
        if (numberedMatch != null) {
            val num = numberedMatch.groupValues[1]
            val delim = numberedMatch.groupValues[2]
            val rest = numberedMatch.groupValues[3].trimStart()
            val taskMatch = TASK_ITEM_PREFIX_REGEX.matchEntire(rest)
            return if (taskMatch != null) {
                val checked = taskMatch.groupValues[1].equals("x", ignoreCase = true)
                ListItemStart(
                    marker = "$num$delim",
                    rawText = taskMatch.groupValues[2],
                    checked = checked,
                    contentOffset = num.length + 2,
                )
            } else {
                ListItemStart(
                    marker = "$num$delim",
                    rawText = numberedMatch.groupValues[3],
                    checked = null,
                    contentOffset = num.length + 2,
                )
            }
        }
        return null
    }

    private fun isListItemStart(trimmed: String): Boolean = parseListItemStart(trimmed) != null

    private fun parseStandaloneImageBlock(trimmed: String): MarkdownBlock? {
        if (!trimmed.startsWith("![")) return null
        val images = mutableListOf<MarkdownBlock.Image>()
        var pos = 0
        while (pos < trimmed.length) {
            while (pos < trimmed.length && (trimmed[pos] == ' ' || trimmed[pos] == '\t')) pos++
            if (pos >= trimmed.length) break
            if (pos + 1 >= trimmed.length || trimmed[pos] != '!' || trimmed[pos + 1] != '[') return null
            val parsed = parseLinkSyntax(trimmed, startBracket = pos + 1) ?: return null
            images += MarkdownBlock.Image(alt = parsed.label.trim(), url = parsed.dest.trim())
            pos = parsed.nextIndex
        }
        return when {
            images.isEmpty() -> null
            images.size == 1 -> images[0]
            else -> MarkdownBlock.ImageGroup(images)
        }
    }

    private fun isStructuralBlockStart(line: String, nextLine: String?): Boolean {
        val trimmed = line.trimStart()
        if (trimmed.isBlank()) return true
        if (parseOpeningFence(trimmed) != null) return true
        if (isHorizontalRuleLine(trimmed)) return true
        if (HEADING_LINE_REGEX.matches(trimmed)) return true
        if (trimmed.startsWith(">")) return true
        if (trimmed.startsWith("$$")) return true
        if (trimmed.startsWith("<details", ignoreCase = true)) return true
        if (parseStandaloneImageBlock(trimmed) != null) return true
        if (isListItemStart(trimmed)) return true
        if (nextLine != null && trimmed.contains('|') && parseTableSeparatorRow(nextLine) != null) return true
        return false
    }

    private fun countLeadingIndentSpaces(line: String): Int {
        var count = 0
        for (ch in line) {
            when (ch) {
                ' ' -> count++
                '\t' -> count += 4 - (count % 4)
                else -> break
            }
        }
        return count
    }

    private fun stripLeadingIndentColumns(line: String, columnsToStrip: Int): String {
        if (columnsToStrip <= 0 || line.isEmpty()) return line
        var cols = 0
        var i = 0
        while (i < line.length && cols < columnsToStrip) {
            when (line[i]) {
                ' ' -> {
                    cols++
                    i++
                }
                '\t' -> {
                    val tabWidth = 4 - (cols % 4)
                    cols += tabWidth
                    i++
                    if (cols > columnsToStrip) {
                        return " ".repeat(cols - columnsToStrip) + line.substring(i)
                    }
                }
                else -> break
            }
        }
        return line.substring(i)
    }

    private fun extractLineTextAndHardBreak(raw: String): Pair<String, Boolean> {
        val twoTrailingSpaces = raw.endsWith("  ")
        val trimmedEnd = raw.trimEnd()
        var trailingBs = 0
        var p = trimmedEnd.length - 1
        while (p >= 0 && trimmedEnd[p] == '\\') {
            trailingBs++
            p--
        }
        val trailingBackslash = !twoTrailingSpaces && (trailingBs % 2 == 1)
        val text = (if (trailingBackslash) trimmedEnd.dropLast(1) else trimmedEnd).trim()
        return text to (twoTrailingSpaces || trailingBackslash)
    }

    private fun joinLinesWithHardBreaks(parts: List<Pair<String, Boolean>>): String {
        val sb = StringBuilder()
        parts.forEachIndexed { i, (text, hardBreakAfter) ->
            sb.append(text)
            if (i < parts.lastIndex) {
                sb.append(if (hardBreakAfter) "\n" else " ")
            }
        }
        return sb.toString().trim()
    }

    private val HEADING_LINE_REGEX = Regex("^(#{1,6})(?:[ \\t]+(.*)|[ \\t]*)$")
    private val ALERT_HEADER_REGEX = Regex("^\\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)]\\s*(.*)$", RegexOption.IGNORE_CASE)
    private val NUMBERED_ITEM_REGEX = Regex("^(\\d+)([.)])(?:[ \\t]+(.*))?$")
    private val TASK_ITEM_PREFIX_REGEX = Regex("^\\[([ xX])](?:[ \\t]+(.*))?$")
    private val FENCE_TITLE_ATTR_REGEX = Regex(
        """(?:^|\s)(?:title|filename|file)\s*=\s*(?:"([^"]*)"|'([^']*)'|(\S+))""",
        RegexOption.IGNORE_CASE,
    )
}

private fun isHorizontalRuleLine(trimmed: String): Boolean {
    if (trimmed.length < 3) return false
    var marker: Char? = null
    var count = 0
    for (ch in trimmed) {
        when (ch) {
            ' ', '\t' -> continue
            '-', '*', '_' -> {
                if (marker == null) {
                    marker = ch
                } else if (marker != ch) {
                    return false
                }
                count++
            }
            else -> return false
        }
    }
    return count >= 3
}

private fun splitTableCells(line: String): List<String> {
    val trimmed = line.trim()
    if (trimmed.isEmpty()) return emptyList()
    val rawCells = mutableListOf<String>()
    val current = StringBuilder()
    var i = 0
    var inBacktickCount = 0
    while (i < trimmed.length) {
        val ch = trimmed[i]
        if (ch == '\\') {
            var bsCount = 0
            while (i + bsCount < trimmed.length && trimmed[i + bsCount] == '\\') bsCount++
            if (i + bsCount < trimmed.length && trimmed[i + bsCount] == '|') {
                // Count consecutive backslashes before '|': pairs produce literal '\\',
                // an odd trailing '\\' escapes '|' as a cell char instead of a column split.
                if (bsCount % 2 == 1) {
                    repeat(bsCount - 1) { current.append('\\') }
                    current.append('|')
                    i += bsCount + 1
                    continue
                } else {
                    repeat(bsCount) { current.append('\\') }
                    i += bsCount
                    continue
                }
            }
            repeat(bsCount) { current.append('\\') }
            i += bsCount
            continue
        }
        if (ch == '`') {
            var count = 0
            while (i + count < trimmed.length && trimmed[i + count] == '`') count++
            if (inBacktickCount == 0) {
                if (hasClosingBacktickRun(trimmed, i + count, count)) {
                    inBacktickCount = count
                }
            } else if (inBacktickCount == count) {
                inBacktickCount = 0
            }
            repeat(count) { current.append('`') }
            i += count
            continue
        }
        if (ch == '|' && inBacktickCount == 0) {
            rawCells += current.toString()
            current.clear()
            i++
            continue
        }
        current.append(ch)
        i++
    }
    rawCells += current.toString()

    var start = 0
    var end = rawCells.size
    // Only drop the synthetic leading empty cell when the raw line actually began with `|`.
    if (line.startsWith("|") && start < end && rawCells[start].isBlank()) {
        start++
    }
    val trailingPipeUnescaped = if (trimmed.endsWith("|")) {
        var bs = 0
        var p = trimmed.length - 2
        while (p >= 0 && trimmed[p] == '\\') {
            bs++
            p--
        }
        bs % 2 == 0
    } else {
        false
    }
    if (trailingPipeUnescaped && end > start && rawCells[end - 1].isBlank()) {
        end--
    }
    return rawCells.subList(start, end).map { it.trim() }
}

private fun hasClosingBacktickRun(input: String, fromIndex: Int, count: Int): Boolean {
    var pos = fromIndex
    while (pos < input.length) {
        if (input[pos] == '`') {
            var run = 0
            while (pos + run < input.length && input[pos + run] == '`') run++
            if (run == count) return true
            pos += run
        } else {
            pos++
        }
    }
    return false
}

internal fun hasUnescapedTableSeparator(line: String): Boolean {
    var i = 0
    var inBacktickCount = 0
    while (i < line.length) {
        val ch = line[i]
        if (ch == '\\') {
            var bs = 0
            while (i + bs < line.length && line[i + bs] == '\\') bs++
            i += bs
            continue
        }
        if (ch == '`') {
            var count = 0
            while (i + count < line.length && line[i + count] == '`') count++
            if (inBacktickCount == 0) {
                if (hasClosingBacktickRun(line, i + count, count)) inBacktickCount = count
            } else if (inBacktickCount == count) {
                inBacktickCount = 0
            }
            i += count
            continue
        }
        if (ch == '|' && inBacktickCount == 0) return true
        i++
    }
    return false
}

private fun parseTableSeparatorRow(line: String): List<TableColumnAlign>? {
    val trimmed = line.trim()
    if (trimmed.isEmpty() || !trimmed.contains('|')) return null
    val cells = splitTableCells(line)
    if (cells.isEmpty()) return null
    val alignments = ArrayList<TableColumnAlign>(cells.size)
    for (cell in cells) {
        if (!TABLE_SEPARATOR_CELL_REGEX.matches(cell)) return null
        val left = cell.startsWith(':')
        val right = cell.endsWith(':')
        alignments += when {
            left && right -> TableColumnAlign.CENTER
            right -> TableColumnAlign.END
            else -> TableColumnAlign.START
        }
    }
    return alignments
}

private val TABLE_SEPARATOR_CELL_REGEX = Regex("^:?-{1,}:?$")

@Composable
fun MarkdownText(
    markdown: String,
    modifier: Modifier = Modifier,
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
    onLinkClick: (MarkdownLinkTarget) -> Unit = {},
    compactMuted: Boolean = false,
    compactBody: Boolean = false,
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    imageCacheScopeKey: String = "",
    formatTableTSV: ((MarkdownTableDto) -> String)? = null,
    showInlineGallery: Boolean = true,
    isStreaming: Boolean = false,
) {
    val blocks = remember(markdown, isStreaming) {
        if (isStreaming) MarkdownParser.parseStreaming(markdown) else MarkdownParser.parse(markdown)
    }
    val galleryRefs = remember(markdown, showInlineGallery, isStreaming, onLoadWorkspaceImage != null) {
        if (showInlineGallery && !isStreaming && onLoadWorkspaceImage != null) {
            extractMarkdownGalleryImageRefs(markdown)
        } else {
            emptyList()
        }
    }
    // Keep a single stable Column root regardless of galleryRefs so transitioning
    // isStreaming: true -> false never tears down and recreates SelectionContainer subtrees.
    Column(modifier = modifier) {
        MarkdownBlockList(
            blocks = blocks,
            modifier = Modifier.fillMaxWidth(),
            linkContext = linkContext,
            onLinkClick = onLinkClick,
            compactMuted = compactMuted,
            compactBody = compactBody,
            onLoadWorkspaceImage = onLoadWorkspaceImage,
            imageCacheScopeKey = imageCacheScopeKey,
            formatTableTSV = formatTableTSV,
            isStreaming = isStreaming,
        )
        if (galleryRefs.isNotEmpty() && onLoadWorkspaceImage != null) {
            MarkdownInlineImageGallery(
                refs = galleryRefs,
                linkContext = linkContext,
                onLoadWorkspaceImage = onLoadWorkspaceImage,
                imageCacheScopeKey = imageCacheScopeKey,
                compactMuted = compactMuted || compactBody,
                modifier = Modifier.fillMaxWidth(),
            )
        }
    }
}

@Immutable
data class MarkdownVirtualSlice(
    val sliceIndex: Int,
    val stableKeySuffix: String,
    val blocks: List<MarkdownBlock>,
    val linkRefs: Map<String, String>,
    val topGapDp: Int,
    val headingSlugs: List<String>,
)

@Immutable
data class MarkdownSegmentedDocument(
    val slices: List<MarkdownVirtualSlice>,
    val galleryRefs: List<MarkdownImageRef>,
    val isComplete: Boolean,
)

const val LARGE_MARKDOWN_SLICE_THRESHOLD_CHARS: Int = 3_200
private const val MARKDOWN_SLICE_TARGET_CHARS: Int = 2_600
private const val MARKDOWN_SLICE_TARGET_BLOCKS: Int = 14
private const val MARKDOWN_PARAGRAPH_SPLIT_TARGET_CHARS: Int = 2_400
private const val INLINE_BOUNDARY_LOOKBACK_CHARS: Int = 16_384
private const val MAX_TABLE_PARSE_ROWS: Int = 5_000
private const val MAX_TABLE_PARSE_CELLS: Long = 200_000L
private const val MAX_TABLE_LAYOUT_COLS: Int = 32
private const val MAX_TABLE_WIDTH_SAMPLE_ROWS: Int = 32
private const val MARKDOWN_COLD_SEGMENT_THRESHOLD_CHARS: Int = 16_384
private const val MARKDOWN_PREVIEW_WINDOW_CHARS: Int = 6_000

private data class MarkdownSegmentKey(
    val markdown: String,
    val isStreaming: Boolean,
    val showInlineGallery: Boolean,
    val hasImageLoader: Boolean,
)

private val segmentedMarkdownCache = BoundedLruCache<MarkdownSegmentKey, MarkdownSegmentedDocument>(
    maxEntries = 128,
    maxTotalWeight = 2_097_152L,
    weightOf = { key, _ -> key.markdown.length },
)

internal fun clearSegmentedMarkdownCache() {
    segmentedMarkdownCache.clear()
}

internal fun segmentedMarkdownCacheSize(): Int = segmentedMarkdownCache.size()

fun computeHeadingAnchorSlug(rawHeadingText: String): String {
    if (rawHeadingText.isEmpty()) return ""
    val stripped = stripInlineMarkdownForAnchor(rawHeadingText)
    val out = StringBuilder(stripped.length)
    var pendingDash = false
    for (ch in stripped) {
        when {
            ch.isLetterOrDigit() -> {
                if (pendingDash && out.isNotEmpty()) out.append('-')
                pendingDash = false
                out.append(ch.lowercaseChar())
            }
            ch == '_' -> {
                if (pendingDash && out.isNotEmpty()) out.append('-')
                pendingDash = false
                out.append('_')
            }
            ch.isWhitespace() || ch == '-' -> {
                if (out.isNotEmpty()) pendingDash = true
            }
            else -> {
                if (out.isNotEmpty()) pendingDash = true
            }
        }
    }
    return out.toString().trim('-')
}

private fun stripInlineMarkdownForAnchor(raw: String): String {
    val sb = StringBuilder(raw.length)
    var i = 0
    val n = raw.length
    while (i < n) {
        val ch = raw[i]
        if (ch == '\\' && i + 1 < n) {
            sb.append(raw[i + 1])
            i += 2
            continue
        }
        if (ch == '!' && i + 1 < n && raw[i + 1] == '[') {
            val parsed = parseLinkSyntax(raw, startBracket = i + 1)
            if (parsed != null) {
                sb.append(parsed.label)
                i = parsed.nextIndex
                continue
            }
        }
        if (ch == '[') {
            val parsed = parseLinkSyntax(raw, startBracket = i)
            if (parsed != null) {
                sb.append(parsed.label)
                i = parsed.nextIndex
                continue
            }
        }
        if (ch == '<') {
            val close = raw.indexOf('>', startIndex = i + 1)
            if (close > i) {
                val inner = raw.substring(i + 1, close)
                if (inner.startsWith("http://", ignoreCase = true) ||
                    inner.startsWith("https://", ignoreCase = true) ||
                    inner.contains('@')
                ) {
                    sb.append(inner)
                } else {
                    sb.append(' ')
                }
                i = close + 1
                continue
            }
        }
        if (ch == '`' || ch == '*' || ch == '~') {
            i++
            continue
        }
        if (ch == '&') {
            val entity = decodeHtmlEntityAt(raw, i)
            if (entity != null) {
                sb.append(entity.first)
                i = entity.second
                continue
            }
        }
        sb.append(ch)
        i++
    }
    return decodeHtmlEntitiesInText(sb.toString())
}

internal fun computeMarkdownBlockGapDp(prev: MarkdownBlock, block: MarkdownBlock): Int = when {
    prev is MarkdownBlock.BulletItem && block is MarkdownBlock.BulletItem -> 6
    block is MarkdownBlock.Heading -> when (block.level) {
        1 -> 22
        2 -> 18
        else -> 14
    }
    prev is MarkdownBlock.Heading -> 6
    prev is MarkdownBlock.CodeBlock || block is MarkdownBlock.CodeBlock ||
        prev is MarkdownBlock.Table || block is MarkdownBlock.Table ||
        prev is MarkdownBlock.Image || block is MarkdownBlock.Image ||
        prev is MarkdownBlock.ImageGroup || block is MarkdownBlock.ImageGroup ||
        prev is MarkdownBlock.Details || block is MarkdownBlock.Details ||
        prev is MarkdownBlock.MathBlock || block is MarkdownBlock.MathBlock ||
        prev is MarkdownBlock.Blockquote || block is MarkdownBlock.Blockquote -> 12
    else -> 12
}

private fun markdownBlockWeight(block: MarkdownBlock): Int = when (block) {
    is MarkdownBlock.Heading -> block.text.length + 16
    is MarkdownBlock.Paragraph -> block.text.length + 8
    is MarkdownBlock.BulletItem -> block.marker.length + block.text.length + 12
    is MarkdownBlock.CodeBlock -> {
        var total = 24 + block.language.length + block.title.length
        for (line in block.lines) total += line.length + 1
        total
    }
    is MarkdownBlock.Blockquote -> 16 + block.blocks.sumOf { markdownBlockWeight(it) }
    is MarkdownBlock.HorizontalRule -> 8
    is MarkdownBlock.Image -> 16 + block.alt.length + block.url.length
    is MarkdownBlock.ImageGroup -> 16 + block.images.sumOf { it.alt.length + it.url.length + 4 }
    is MarkdownBlock.Table -> {
        var total = 32
        for (h in block.headers) total += h.length + 2
        for (row in block.rows) for (cell in row) total += cell.length + 2
        total
    }
    is MarkdownBlock.Details -> 24 + block.summary.length + block.blocks.sumOf { markdownBlockWeight(it) }
    is MarkdownBlock.MathBlock -> block.expression.length + 16
    is MarkdownBlock.Footnotes -> 16 + block.items.sumOf { it.first.length + it.second.length + 4 }
}

private fun isHeavyStandaloneBlock(block: MarkdownBlock): Boolean = when (block) {
    is MarkdownBlock.CodeBlock,
    is MarkdownBlock.Table,
    is MarkdownBlock.Details,
    is MarkdownBlock.MathBlock,
    is MarkdownBlock.ImageGroup,
    is MarkdownBlock.Footnotes,
    -> true
    else -> false
}

fun segmentMarkdownForTimeline(
    markdown: String,
    isStreaming: Boolean = false,
    showInlineGallery: Boolean = true,
    hasImageLoader: Boolean = false,
): MarkdownSegmentedDocument {
    if (markdown.isBlank()) {
        return MarkdownSegmentedDocument(emptyList(), emptyList(), isComplete = true)
    }
    val parsed = MarkdownParser.parseDocument(markdown, isStreaming)
    val galleryRefs = if (showInlineGallery && !isStreaming && hasImageLoader) {
        extractMarkdownGalleryImageRefs(markdown)
    } else {
        emptyList()
    }
    return buildSegmentedMarkdownDocument(
        blocks = parsed.blocks,
        linkRefs = parsed.linkRefs,
        galleryRefs = galleryRefs,
        markdownLength = markdown.length,
        isComplete = true,
    )
}

private fun buildSegmentedMarkdownDocument(
    blocks: List<MarkdownBlock>,
    linkRefs: Map<String, String>,
    galleryRefs: List<MarkdownImageRef>,
    markdownLength: Int,
    isComplete: Boolean,
): MarkdownSegmentedDocument {
    val expanded = splitOversizedParagraphBlocks(blocks)
    if (expanded.isEmpty()) {
        return MarkdownSegmentedDocument(emptyList(), galleryRefs, isComplete)
    }
    val slugByIndex = HashMap<Int, String>(8)
    val slugCounts = HashMap<String, Int>(8)
    for (i in expanded.indices) {
        val block = expanded[i]
        if (block is MarkdownBlock.Heading) {
            val base = computeHeadingAnchorSlug(block.text)
            if (base.isNotEmpty()) {
                val count = slugCounts[base] ?: 0
                val slug = if (count == 0) base else "$base-$count"
                slugCounts[base] = count + 1
                slugByIndex[i] = slug
            }
        }
    }
    if (markdownLength <= LARGE_MARKDOWN_SLICE_THRESHOLD_CHARS && expanded.size <= 20) {
        val slugs = ArrayList<String>(4)
        for (i in expanded.indices) slugByIndex[i]?.let { slugs.add(it) }
        val slice = MarkdownVirtualSlice(
            sliceIndex = 0,
            stableKeySuffix = "s0",
            blocks = expanded,
            linkRefs = linkRefs,
            topGapDp = 0,
            headingSlugs = slugs,
        )
        return MarkdownSegmentedDocument(listOf(slice), galleryRefs, isComplete)
    }

    val items = expanded.mapIndexed { idx, block -> block to slugByIndex[idx] }
    val sliceBuckets = ArrayList<MutableList<Pair<MarkdownBlock, String?>>>()
    var current = ArrayList<Pair<MarkdownBlock, String?>>()
    var currentChars = 0

    fun flushCurrent() {
        if (current.isEmpty()) return
        sliceBuckets.add(current)
        current = ArrayList()
        currentChars = 0
    }

    var i = 0
    while (i < items.size) {
        val pair = items[i]
        val block = pair.first
        val weight = markdownBlockWeight(block)
        val heavy = isHeavyStandaloneBlock(block)
        if (current.isNotEmpty() &&
            (heavy ||
                weight > MARKDOWN_SLICE_TARGET_CHARS / 2 ||
                currentChars + weight > MARKDOWN_SLICE_TARGET_CHARS ||
                current.size >= MARKDOWN_SLICE_TARGET_BLOCKS)
        ) {
            val carried = ArrayList<Pair<MarkdownBlock, String?>>(2)
            while (current.isNotEmpty() && current.last().first is MarkdownBlock.Heading) {
                carried.add(0, current.removeAt(current.lastIndex))
            }
            flushCurrent()
            for (entry in carried) {
                current.add(entry)
                currentChars += markdownBlockWeight(entry.first)
            }
        }
        current.add(pair)
        currentChars += weight
        if (heavy && current.size >= 1) {
            flushCurrent()
        }
        i++
    }
    flushCurrent()

    val slices = ArrayList<MarkdownVirtualSlice>(sliceBuckets.size)
    for (sIdx in sliceBuckets.indices) {
        val bucket = sliceBuckets[sIdx]
        val sliceBlocks = ArrayList<MarkdownBlock>(bucket.size)
        val sliceSlugs = ArrayList<String>(2)
        for (entry in bucket) {
            sliceBlocks.add(entry.first)
            entry.second?.let { sliceSlugs.add(it) }
        }
        val topGap = if (sIdx == 0) {
            0
        } else {
            val prevLast = sliceBuckets[sIdx - 1].last().first
            computeMarkdownBlockGapDp(prevLast, sliceBlocks.first())
        }
        slices.add(
            MarkdownVirtualSlice(
                sliceIndex = sIdx,
                stableKeySuffix = "s$sIdx",
                blocks = sliceBlocks,
                linkRefs = linkRefs,
                topGapDp = topGap,
                headingSlugs = sliceSlugs,
            ),
        )
    }
    return MarkdownSegmentedDocument(slices, galleryRefs, isComplete)
}

private fun splitOversizedParagraphBlocks(blocks: List<MarkdownBlock>): List<MarkdownBlock> {
    var anyOversized = false
    for (b in blocks) {
        if (b is MarkdownBlock.Paragraph && b.text.length > MARKDOWN_PARAGRAPH_SPLIT_TARGET_CHARS) {
            anyOversized = true
            break
        }
    }
    if (!anyOversized) return blocks
    val out = ArrayList<MarkdownBlock>(blocks.size + 4)
    for (b in blocks) {
        if (b is MarkdownBlock.Paragraph && b.text.length > MARKDOWN_PARAGRAPH_SPLIT_TARGET_CHARS) {
            val parts = splitParagraphTextSafely(b.text)
            if (parts.size <= 1) {
                out.add(b)
            } else {
                for (part in parts) out.add(MarkdownBlock.Paragraph(part, b.indentLevel))
            }
        } else {
            out.add(b)
        }
    }
    return out
}

private fun splitParagraphTextSafely(text: String): List<String> {
    val parts = ArrayList<String>()
    var start = 0
    val length = text.length
    val budget = InlineScanBudget(MAX_INLINE_SCAN_BUDGET_CHARS)
    while (start < length) {
        if (length - start <= MARKDOWN_PARAGRAPH_SPLIT_TARGET_CHARS) {
            val tail = text.substring(start).trim()
            if (tail.isNotEmpty()) parts.add(tail)
            break
        }
        val limit = start + MARKDOWN_PARAGRAPH_SPLIT_TARGET_CHARS
        val floor = start + MARKDOWN_PARAGRAPH_SPLIT_TARGET_CHARS / 3
        val windowEnd = minOf(length, limit + MARKDOWN_PARAGRAPH_SPLIT_TARGET_CHARS)
        val points = findSafeParagraphSplitPoints(text, start, windowEnd, budget)
        var split = -1
        var lo = 0
        var hi = points.lastIndex
        while (lo <= hi) {
            val mid = (lo + hi) ushr 1
            val point = points[mid]
            if (point <= floor) {
                lo = mid + 1
            } else if (point <= limit) {
                split = point
                lo = mid + 1
            } else {
                hi = mid - 1
            }
        }
        if (split <= start) split = limit
        val piece = text.substring(start, split).trim()
        if (piece.isNotEmpty()) parts.add(piece)
        start = split
        while (start < length && text[start].isWhitespace()) start++
    }
    return parts
}

internal fun findSafeParagraphSplitPoints(
    text: String,
    start: Int,
    endExclusive: Int,
    budget: InlineScanBudget,
): IntArray {
    val end = endExclusive.coerceIn(0, text.length)
    var i = start.coerceIn(0, end)
    var inCode = false
    var openTickRun = 0
    var bracketDepth = 0
    val points = ArrayList<Int>()
    while (i < end) {
        if (!budget.consumeOne()) break
        val c = text[i]
        if (c == '\\' && !inCode && i + 1 < end) {
            i += 2
            continue
        }
        if (c == '`') {
            var run = 0
            while (i + run < text.length && text[i + run] == '`') run++
            if (!inCode) {
                val close = findClosingBackticks(text, fromIndex = i + run, tickCount = run, budget = budget)
                if (close >= 0 && close + run <= end) {
                    i = close + run
                    continue
                }
                inCode = true
                openTickRun = run
                i += run
                continue
            }
            if (run == openTickRun) inCode = false
            i += run
            continue
        }
        if (!inCode) {
            if (c == '[') bracketDepth++
            else if (c == ']' && bracketDepth > 0) bracketDepth--
            if (bracketDepth == 0 && isParagraphSplitChar(text, i)) {
                points.add(i + 1)
            }
        }
        i++
    }
    return points.toIntArray()
}

private fun isParagraphSplitChar(text: String, index: Int): Boolean {
    val c = text[index]
    if (c == '\n' || c == '。' || c == '！' || c == '？' || c == '；' || c.isWhitespace()) return true
    if ((c == '.' || c == '!' || c == '?' || c == ';') && index + 1 < text.length && text[index + 1] == ' ') {
        return true
    }
    return false
}

internal fun isSafeInlineBoundary(
    text: String,
    boundary: Int,
    budget: InlineScanBudget = InlineScanBudget(MAX_INLINE_SCAN_BUDGET_CHARS),
): Boolean {
    if (boundary <= 0) return true
    val limit = boundary.coerceAtMost(text.length)
    var i = maxOf(0, limit - INLINE_BOUNDARY_LOOKBACK_CHARS)
    var bracketDepth = 0
    while (i < limit) {
        if (!budget.consumeOne()) return false
        val c = text[i]
        if (c == '\\' && i + 1 < limit) {
            i += 2
            continue
        }
        if (c == '`') {
            var run = 0
            while (i + run < text.length && text[i + run] == '`') run++
            val close = findClosingBackticks(text, fromIndex = i + run, tickCount = run, budget = budget)
            if (close >= 0) {
                if (close + run <= limit) {
                    i = close + run
                    continue
                }
                return false
            }
            return false
        }
        if (c == '[') bracketDepth++
        else if (c == ']' && bracketDepth > 0) bracketDepth--
        i++
    }
    return bracketDepth == 0
}

@Composable
fun rememberSegmentedMarkdown(
    markdown: String,
    isStreaming: Boolean = false,
    showInlineGallery: Boolean = true,
    hasImageLoader: Boolean = false,
): MarkdownSegmentedDocument {
    val key = remember(markdown, isStreaming, showInlineGallery, hasImageLoader) {
        MarkdownSegmentKey(markdown, isStreaming, showInlineGallery, hasImageLoader)
    }
    val syncDocument = remember(key) {
        val cached = segmentedMarkdownCache.get(key)
        when {
            cached != null -> cached
            isStreaming || markdown.length <= MARKDOWN_COLD_SEGMENT_THRESHOLD_CHARS -> {
                segmentMarkdownForTimeline(
                    markdown = markdown,
                    isStreaming = isStreaming,
                    showInlineGallery = showInlineGallery,
                    hasImageLoader = hasImageLoader,
                ).also { doc ->
                    if (!isStreaming) segmentedMarkdownCache.put(key, doc)
                }
            }
            else -> null
        }
    }
    if (syncDocument != null) return syncDocument
    val preview = remember(key) {
        buildPreviewSegmentedDocument(markdown, showInlineGallery, hasImageLoader)
    }
    val computed by produceState<MarkdownSegmentedDocument?>(initialValue = null, key) {
        val doc = withContext(Dispatchers.Default) {
            segmentMarkdownForTimeline(
                markdown = markdown,
                isStreaming = false,
                showInlineGallery = showInlineGallery,
                hasImageLoader = hasImageLoader,
            )
        }
        segmentedMarkdownCache.put(key, doc)
        value = doc
    }
    return computed ?: preview
}

internal fun buildPreviewSegmentedDocument(
    markdown: String,
    showInlineGallery: Boolean,
    hasImageLoader: Boolean,
    forceWindow: Boolean = false,
): MarkdownSegmentedDocument {
    if (forceWindow && markdown.length <= MARKDOWN_PREVIEW_WINDOW_CHARS) {
        val blocks = MarkdownParser.parseStreaming(markdown)
        val slices = if (blocks.isEmpty()) {
            emptyList()
        } else {
            listOf(MarkdownVirtualSlice(0, "s0", blocks, emptyMap(), 0, emptyList()))
        }
        return MarkdownSegmentedDocument(slices, emptyList(), isComplete = false)
    }
    if (!forceWindow && markdown.length <= MARKDOWN_PREVIEW_WINDOW_CHARS * 2) {
        return segmentMarkdownForTimeline(
            markdown = markdown,
            isStreaming = false,
            showInlineGallery = showInlineGallery,
            hasImageLoader = hasImageLoader,
        ).copy(isComplete = false)
    }
    val headRaw = markdown.take(MARKDOWN_PREVIEW_WINDOW_CHARS).substringBeforeLast('\n', markdown.take(256))
    val tailRaw = markdown.takeLast(MARKDOWN_PREVIEW_WINDOW_CHARS).substringAfter('\n', "")
    val slices = ArrayList<MarkdownVirtualSlice>(2)
    val headBlocks = MarkdownParser.parseStreaming(headRaw)
    if (headBlocks.isNotEmpty()) {
        val headSlugs = ArrayList<String>()
        val seen = HashMap<String, Int>()
        for (b in headBlocks) {
            if (b is MarkdownBlock.Heading) {
                val base = computeHeadingAnchorSlug(b.text)
                if (base.isNotEmpty()) {
                    val n = seen[base] ?: 0
                    headSlugs.add(if (n == 0) base else "$base-$n")
                    seen[base] = n + 1
                }
            }
        }
        slices.add(MarkdownVirtualSlice(0, "s0", headBlocks, emptyMap(), 0, headSlugs))
    }
    if (tailRaw.isNotBlank()) {
        val tailBlocks = MarkdownParser.parseStreaming(tailRaw)
        if (tailBlocks.isNotEmpty()) {
            val prevLast = slices.lastOrNull()?.blocks?.lastOrNull()
            val topGap = if (prevLast != null) computeMarkdownBlockGapDp(prevLast, tailBlocks.first()) else 0
            slices.add(MarkdownVirtualSlice(slices.size, "s${slices.size}", tailBlocks, emptyMap(), topGap, emptyList()))
        }
    }
    return MarkdownSegmentedDocument(slices, emptyList(), isComplete = false)
}

@Composable
fun MarkdownSliceContent(
    slice: MarkdownVirtualSlice,
    modifier: Modifier = Modifier,
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
    onLinkClick: (MarkdownLinkTarget) -> Unit = {},
    compactMuted: Boolean = false,
    compactBody: Boolean = false,
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    imageCacheScopeKey: String = "",
    formatTableTSV: ((MarkdownTableDto) -> String)? = null,
    galleryRefs: List<MarkdownImageRef> = emptyList(),
    isStreaming: Boolean = false,
) {
    Column(modifier = modifier) {
        MarkdownBlockList(
            blocks = slice.blocks,
            modifier = Modifier.fillMaxWidth(),
            linkContext = linkContext,
            onLinkClick = onLinkClick,
            compactMuted = compactMuted,
            compactBody = compactBody,
            onLoadWorkspaceImage = onLoadWorkspaceImage,
            imageCacheScopeKey = imageCacheScopeKey,
            formatTableTSV = formatTableTSV,
            isStreaming = isStreaming,
            linkRefs = slice.linkRefs,
        )
        if (galleryRefs.isNotEmpty() && onLoadWorkspaceImage != null) {
            MarkdownInlineImageGallery(
                refs = galleryRefs,
                linkContext = linkContext,
                onLoadWorkspaceImage = onLoadWorkspaceImage,
                imageCacheScopeKey = imageCacheScopeKey,
                compactMuted = compactMuted || compactBody,
                modifier = Modifier.fillMaxWidth(),
            )
        }
    }
}

private const val MAX_MARKDOWN_RENDER_NESTING_DEPTH = 12

private fun bulletGlyphForIndentLevel(indentLevel: Int): String = when (indentLevel.coerceIn(0, 5)) {
    0 -> "•"
    1 -> "◦"
    2 -> "▪"
    3 -> "▫"
    4 -> "‣"
    else -> "⁃"
}

private fun isScrollableOrStandaloneContainerBlock(block: MarkdownBlock, depth: Int = 0): Boolean =
    when (block) {
        is MarkdownBlock.CodeBlock,
        is MarkdownBlock.Table,
        is MarkdownBlock.Image,
        is MarkdownBlock.ImageGroup,
        is MarkdownBlock.Details,
        -> true
        is MarkdownBlock.Blockquote ->
            depth < MAX_MARKDOWN_RENDER_NESTING_DEPTH &&
                block.blocks.any { isScrollableOrStandaloneContainerBlock(it, depth + 1) }
        else -> false
    }

@Composable
private fun MarkdownBlockList(
    blocks: List<MarkdownBlock>,
    modifier: Modifier = Modifier,
    linkContext: MarkdownLinkContext,
    onLinkClick: (MarkdownLinkTarget) -> Unit,
    compactMuted: Boolean,
    compactBody: Boolean = false,
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    imageCacheScopeKey: String = "",
    formatTableTSV: ((MarkdownTableDto) -> String)? = null,
    baseTextColorOverride: Color? = null,
    isStreaming: Boolean = false,
    insideSelectionContainer: Boolean = false,
    blockPathPrefix: String = "root",
    nestingDepth: Int = 0,
    linkRefs: Map<String, String> = emptyMap(),
) {
    val colors = SkeinTheme.colors
    val chatFont = SkeinTheme.chatFontFamily
    val mdPalette = remember(colors) { markdownPaletteFor(colors) }
    val latestOnLinkClick by rememberUpdatedState(onLinkClick)
    val stableOnLinkClick: (MarkdownLinkTarget) -> Unit = remember {
        { target -> latestOnLinkClick(target) }
    }
    val compactScale = compactMuted || compactBody
    val baseTextColor = baseTextColorOverride ?: if (compactMuted) colors.textMuted else colors.text
    val bodyStyle = (when {
        compactBody -> SkeinChatTypography.peerBody
        compactMuted -> SkeinChatTypography.thoughtBody
        else -> SkeinChatTypography.body
    }).copy(fontFamily = chatFont)
    val inlineCodeSize = when {
        compactBody -> SkeinChatTypography.peerInlineCodeSize
        compactMuted -> SkeinChatTypography.thoughtInlineCodeSize
        else -> SkeinChatTypography.inlineCodeSize
    }

    fun gapBefore(prev: MarkdownBlock, block: MarkdownBlock) = when {
        prev is MarkdownBlock.BulletItem && block is MarkdownBlock.BulletItem ->
            when {
                compactBody -> 3.dp
                compactMuted -> 4.dp
                else -> 6.dp
            }
        block is MarkdownBlock.Heading ->
            when {
                compactBody -> if (block.level <= 2) 8.dp else 6.dp
                compactMuted -> if (block.level <= 2) 12.dp else 10.dp
                block.level == 1 -> 22.dp
                block.level == 2 -> 18.dp
                else -> 14.dp
            }
        prev is MarkdownBlock.Heading ->
            if (compactScale) 3.dp else 6.dp
        prev is MarkdownBlock.CodeBlock || block is MarkdownBlock.CodeBlock ||
            prev is MarkdownBlock.Table || block is MarkdownBlock.Table ||
            prev is MarkdownBlock.Image || block is MarkdownBlock.Image ||
            prev is MarkdownBlock.ImageGroup || block is MarkdownBlock.ImageGroup ||
            prev is MarkdownBlock.Details || block is MarkdownBlock.Details ||
            prev is MarkdownBlock.MathBlock || block is MarkdownBlock.MathBlock ||
            prev is MarkdownBlock.Blockquote || block is MarkdownBlock.Blockquote ->
            when {
                compactBody -> 6.dp
                compactMuted -> 8.dp
                else -> 12.dp
            }
        else ->
            when {
                compactBody -> 5.dp
                compactMuted -> 8.dp
                else -> 12.dp
            }
    }

    @Composable
    fun RenderSingleBlock(index: Int, block: MarkdownBlock, inSelection: Boolean) {
        val blockKey = "$blockPathPrefix|$index"
        when (block) {
            is MarkdownBlock.Heading -> {
                val headingColor = if (compactMuted || block.level >= 6) colors.textMuted else baseTextColor
                val style = (when {
                    compactBody -> when (block.level) {
                        1, 2 -> SkeinChatTypography.peerHeadingLarge
                        else -> SkeinChatTypography.peerHeadingSmall
                    }
                    compactMuted -> when (block.level) {
                        1, 2 -> SkeinChatTypography.thoughtHeadingLarge
                        else -> SkeinChatTypography.thoughtHeadingSmall
                    }
                    else -> when (block.level) {
                        1 -> SkeinChatTypography.heading1
                        2 -> SkeinChatTypography.heading2
                        3 -> SkeinChatTypography.heading3
                        4 -> SkeinChatTypography.heading4
                        5 -> SkeinChatTypography.heading5
                        else -> SkeinChatTypography.heading6
                    }
                }).copy(fontFamily = chatFont)
                val headingInlineCodeSize = when {
                    compactBody -> SkeinChatTypography.peerInlineCodeSize
                    compactMuted -> SkeinChatTypography.thoughtInlineCodeSize
                    else -> SkeinChatTypography.headingInlineCodeSize(block.level)
                }
                val annotated = remember(block.text, colors, linkContext, headingColor, headingInlineCodeSize, compactMuted, isStreaming, stableOnLinkClick, linkRefs) {
                    buildInlineMarkdownAnnotated(
                        input = block.text,
                        colors = colors,
                        linkContext = linkContext,
                        onLinkClick = stableOnLinkClick,
                        baseTextColor = headingColor,
                        inlineCodeFontSize = headingInlineCodeSize,
                        isMutedThought = compactMuted,
                        linkRefs = linkRefs,
                        bypassCache = isStreaming,
                    )
                }
                if (block.level == 2 && !compactScale) {
                    Column(modifier = Modifier.fillMaxWidth()) {
                        Text(
                            text = annotated,
                            color = headingColor,
                            style = style,
                        )
                        HorizontalDivider(
                            thickness = 0.5.dp,
                            color = mdPalette.rule,
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(top = 6.dp),
                        )
                    }
                } else {
                    Text(
                        text = annotated,
                        color = headingColor,
                        style = style,
                    )
                }
            }

            is MarkdownBlock.Paragraph -> {
                val annotated = remember(block.text, colors, linkContext, baseTextColor, inlineCodeSize, compactMuted, isStreaming, stableOnLinkClick, linkRefs) {
                    buildInlineMarkdownAnnotated(
                        input = block.text,
                        colors = colors,
                        linkContext = linkContext,
                        onLinkClick = stableOnLinkClick,
                        baseTextColor = baseTextColor,
                        inlineCodeFontSize = inlineCodeSize,
                        isMutedThought = compactMuted,
                        linkRefs = linkRefs,
                        bypassCache = isStreaming,
                    )
                }
                val paragraphIndent = (block.indentLevel.coerceIn(0, 5) * 16).dp
                Text(
                    text = annotated,
                    color = baseTextColor,
                    style = bodyStyle,
                    modifier = if (paragraphIndent > 0.dp) Modifier.padding(start = paragraphIndent) else Modifier,
                )
            }

            is MarkdownBlock.BulletItem -> {
                val indentLevel = block.indentLevel.coerceIn(0, 5)
                val indentStart = (indentLevel * 16).dp
                val itemTextColor = if (block.checked == true) colors.textMuted else baseTextColor
                val annotated = remember(block.text, colors, linkContext, itemTextColor, inlineCodeSize, compactMuted, isStreaming, stableOnLinkClick, linkRefs) {
                    buildInlineMarkdownAnnotated(
                        input = block.text,
                        colors = colors,
                        linkContext = linkContext,
                        onLinkClick = stableOnLinkClick,
                        baseTextColor = itemTextColor,
                        inlineCodeFontSize = inlineCodeSize,
                        isMutedThought = compactMuted,
                        linkRefs = linkRefs,
                        bypassCache = isStreaming,
                    )
                }
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(start = indentStart),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.Top,
                ) {
                    Box(
                        modifier = Modifier.width(24.dp),
                        contentAlignment = Alignment.TopCenter,
                    ) {
                        if (block.checked != null) {
                            Icon(
                                imageVector = if (block.checked) {
                                    Icons.Outlined.CheckBox
                                } else {
                                    Icons.Outlined.CheckBoxOutlineBlank
                                },
                                contentDescription = null,
                                tint = if (block.checked) colors.accent else colors.textMuted,
                                modifier = Modifier
                                    .padding(top = if (compactMuted) 2.dp else 3.dp)
                                    .size(if (compactMuted) 14.dp else 16.dp),
                            )
                        } else if (block.marker != "•") {
                            // Fixed 24dp gutter with tabular numerals keeps `1.`..`10.` aligned cleanly
                            Text(
                                text = block.marker,
                                color = colors.textMuted,
                                style = bodyStyle.copy(fontFeatureSettings = "tnum"),
                                fontWeight = FontWeight.Medium,
                                textAlign = TextAlign.End,
                                maxLines = 1,
                                softWrap = false,
                                modifier = Modifier.widthIn(min = 24.dp),
                            )
                        } else {
                            Text(
                                text = bulletGlyphForIndentLevel(indentLevel),
                                color = colors.textMuted,
                                style = bodyStyle,
                                fontWeight = FontWeight.Normal,
                            )
                        }
                    }
                    Text(
                        text = annotated,
                        color = itemTextColor,
                        style = if (block.checked == true) {
                            bodyStyle.copy(textDecoration = TextDecoration.LineThrough)
                        } else {
                            bodyStyle
                        },
                        modifier = Modifier.weight(1f),
                    )
                }
            }

            is MarkdownBlock.Blockquote -> {
                if (nestingDepth < MAX_MARKDOWN_RENDER_NESTING_DEPTH) {
                    val indentStart = (block.indentLevel.coerceIn(0, 3) * 16).dp
                    MarkdownBlockquoteBlock(
                        block = block,
                        linkContext = linkContext,
                        onLinkClick = stableOnLinkClick,
                        compactMuted = compactMuted,
                        compactBody = compactBody,
                        onLoadWorkspaceImage = onLoadWorkspaceImage,
                        imageCacheScopeKey = imageCacheScopeKey,
                        formatTableTSV = formatTableTSV,
                        isStreaming = isStreaming,
                        insideSelectionContainer = inSelection,
                        blockPathPrefix = "$blockKey|q",
                        nestingDepth = nestingDepth + 1,
                        modifier = if (indentStart > 0.dp) Modifier.padding(start = indentStart) else Modifier,
                    )
                }
            }

            is MarkdownBlock.HorizontalRule -> {
                HorizontalDivider(
                    thickness = 0.5.dp,
                    color = mdPalette.rule,
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(vertical = if (compactBody) 6.dp else 12.dp),
                )
            }

            is MarkdownBlock.Image -> {
                MarkdownImageBlock(
                    block = block,
                    linkContext = linkContext,
                    onLinkClick = stableOnLinkClick,
                    onLoadWorkspaceImage = onLoadWorkspaceImage,
                    imageCacheScopeKey = imageCacheScopeKey,
                )
            }

            is MarkdownBlock.ImageGroup -> {
                MarkdownImageGroupBlock(
                    block = block,
                    linkContext = linkContext,
                    onLinkClick = stableOnLinkClick,
                    onLoadWorkspaceImage = onLoadWorkspaceImage,
                    imageCacheScopeKey = imageCacheScopeKey,
                )
            }

            is MarkdownBlock.Table -> {
                val indentStart = (block.indentLevel.coerceIn(0, 3) * 16).dp
                MarkdownTableBlock(
                    block = block,
                    blockKey = "$blockKey|table",
                    linkContext = linkContext,
                    onLinkClick = stableOnLinkClick,
                    compactMuted = compactMuted,
                    compactBody = compactBody,
                    formatTableTSV = formatTableTSV,
                    isStreaming = isStreaming,
                    insideSelectionContainer = inSelection,
                    modifier = if (indentStart > 0.dp) Modifier.padding(start = indentStart) else Modifier,
                )
            }

            is MarkdownBlock.CodeBlock -> {
                val indentStart = (block.indentLevel.coerceIn(0, 3) * 16).dp
                MarkdownCodeBlock(
                    block = block,
                    blockKey = "$blockKey|code",
                    compactMuted = compactScale,
                    insideSelectionContainer = inSelection,
                    isStreaming = isStreaming,
                    modifier = if (indentStart > 0.dp) Modifier.padding(start = indentStart) else Modifier,
                )
            }

            is MarkdownBlock.Details -> {
                if (nestingDepth < MAX_MARKDOWN_RENDER_NESTING_DEPTH) {
                    MarkdownDetailsBlock(
                        block = block,
                        blockKey = "$blockKey|details",
                        linkContext = linkContext,
                        onLinkClick = stableOnLinkClick,
                        compactMuted = compactMuted,
                        compactBody = compactBody,
                        onLoadWorkspaceImage = onLoadWorkspaceImage,
                        imageCacheScopeKey = imageCacheScopeKey,
                        formatTableTSV = formatTableTSV,
                        isStreaming = isStreaming,
                        insideSelectionContainer = inSelection,
                        nestingDepth = nestingDepth + 1,
                    )
                }
            }

            is MarkdownBlock.MathBlock -> {
                Surface(
                    modifier = Modifier.fillMaxWidth(),
                    shape = RoundedCornerShape(8.dp),
                    color = mdPalette.codeBlockBg,
                    border = BorderStroke(0.5.dp, mdPalette.codeBlockBorder),
                ) {
                    Text(
                        text = block.expression,
                        color = mdPalette.syntaxText,
                        style = if (compactScale) SkeinChatTypography.thoughtCodeBlock else SkeinChatTypography.codeBlock,
                        textAlign = TextAlign.Center,
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 12.dp, vertical = 10.dp),
                    )
                }
            }

            is MarkdownBlock.Footnotes -> {
                Column(
                    modifier = Modifier.fillMaxWidth(),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    HorizontalDivider(
                        thickness = 0.5.dp,
                        color = mdPalette.rule,
                        modifier = Modifier.padding(vertical = 4.dp),
                    )
                    block.items.forEach { (fnId, fnText) ->
                        val fnAnnotated = remember(fnText, colors, linkContext, inlineCodeSize, isStreaming, stableOnLinkClick) {
                            buildInlineMarkdownAnnotated(
                                input = fnText,
                                colors = colors,
                                linkContext = linkContext,
                                onLinkClick = stableOnLinkClick,
                                baseTextColor = colors.textMuted,
                                inlineCodeFontSize = SkeinChatTypography.thoughtInlineCodeSize,
                                isMutedThought = true,
                                bypassCache = isStreaming,
                            )
                        }
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                            verticalAlignment = Alignment.Top,
                        ) {
                            Text(
                                text = "[$fnId]",
                                color = colors.accent,
                                style = SkeinChatTypography.thoughtBody.copy(
                                    fontFamily = chatFont,
                                    fontWeight = FontWeight.SemiBold,
                                    fontFeatureSettings = "tnum",
                                ),
                                maxLines = 1,
                                softWrap = false,
                            )
                            Text(
                                text = fnAnnotated,
                                color = colors.textMuted,
                                style = SkeinChatTypography.thoughtBody.copy(fontFamily = chatFont),
                                modifier = Modifier.weight(1f),
                            )
                        }
                    }
                }
            }
        }
    }

    Column(modifier = modifier) {
        // One walk for streaming and settled text. Standalone blocks (code, table,
        // image, details) stay direct children of this Column, so flipping
        // isStreaming does not remount them. Only the prose run swaps between a
        // plain Column and SelectionContainer.
        var i = 0
        while (i < blocks.size) {
            if (i > 0) {
                Spacer(modifier = Modifier.height(gapBefore(blocks[i - 1], blocks[i])))
            }
            if (isScrollableOrStandaloneContainerBlock(blocks[i])) {
                RenderSingleBlock(index = i, block = blocks[i], inSelection = false)
                i++
            } else {
                val runStart = i
                var runEnd = i + 1
                while (runEnd < blocks.size && !isScrollableOrStandaloneContainerBlock(blocks[runEnd])) {
                    runEnd++
                }
                if (isStreaming || insideSelectionContainer) {
                    Column(modifier = Modifier.fillMaxWidth()) {
                        for (idx in runStart until runEnd) {
                            if (idx > runStart) {
                                Spacer(modifier = Modifier.height(gapBefore(blocks[idx - 1], blocks[idx])))
                            }
                            RenderSingleBlock(
                                index = idx,
                                block = blocks[idx],
                                inSelection = insideSelectionContainer,
                            )
                        }
                    }
                } else {
                    SelectionContainer(modifier = Modifier.fillMaxWidth()) {
                        Column(modifier = Modifier.fillMaxWidth()) {
                            for (idx in runStart until runEnd) {
                                if (idx > runStart) {
                                    Spacer(modifier = Modifier.height(gapBefore(blocks[idx - 1], blocks[idx])))
                                }
                                RenderSingleBlock(index = idx, block = blocks[idx], inSelection = true)
                            }
                        }
                    }
                }
                i = runEnd
            }
        }
    }
}

@Composable
private fun MarkdownDetailsBlock(
    block: MarkdownBlock.Details,
    blockKey: String,
    linkContext: MarkdownLinkContext,
    onLinkClick: (MarkdownLinkTarget) -> Unit,
    compactMuted: Boolean,
    compactBody: Boolean,
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)?,
    imageCacheScopeKey: String,
    formatTableTSV: ((MarkdownTableDto) -> String)?,
    isStreaming: Boolean,
    insideSelectionContainer: Boolean,
    nestingDepth: Int = 1,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val chatFont = SkeinTheme.chatFontFamily
    var expanded by remember(blockKey) { mutableStateOf(block.openByDefault) }
    val displaySummary = block.summary.ifBlank { skeinString(SkeinStr.markdown_details_default) }
    val summaryAnnotated = remember(displaySummary, colors, linkContext, compactMuted, isStreaming, onLinkClick) {
        buildInlineMarkdownAnnotated(
            input = displaySummary,
            colors = colors,
            linkContext = linkContext,
            onLinkClick = onLinkClick,
            baseTextColor = colors.text,
            inlineCodeFontSize = SkeinChatTypography.thoughtInlineCodeSize,
            isMutedThought = compactMuted,
            bypassCache = isStreaming,
        )
    }

    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(10.dp),
        color = tokens.trayBg,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = 44.dp)
                    .clickable(role = Role.Button) { expanded = !expanded }
                    .padding(horizontal = 12.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Icon(
                    imageVector = if (expanded) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore,
                    contentDescription = null,
                    tint = colors.textMuted,
                    modifier = Modifier.size(18.dp),
                )
                Text(
                    text = summaryAnnotated,
                    color = colors.text,
                    style = (if (compactMuted || compactBody) {
                        SkeinChatTypography.thoughtCalloutTitle
                    } else {
                        SkeinChatTypography.calloutTitle
                    }).copy(fontFamily = chatFont),
                    modifier = Modifier.weight(1f),
                )
            }
            if (expanded && block.blocks.isNotEmpty()) {
                HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)
                MarkdownBlockList(
                    blocks = block.blocks,
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 12.dp, vertical = 10.dp),
                    linkContext = linkContext,
                    onLinkClick = onLinkClick,
                    compactMuted = compactMuted,
                    compactBody = compactBody,
                    onLoadWorkspaceImage = onLoadWorkspaceImage,
                    imageCacheScopeKey = imageCacheScopeKey,
                    formatTableTSV = formatTableTSV,
                    isStreaming = isStreaming,
                    insideSelectionContainer = insideSelectionContainer,
                    blockPathPrefix = "$blockKey|body",
                    nestingDepth = nestingDepth,
                )
            }
        }
    }
}

@Composable
private fun MarkdownBlockquoteBlock(
    block: MarkdownBlock.Blockquote,
    linkContext: MarkdownLinkContext,
    onLinkClick: (MarkdownLinkTarget) -> Unit,
    compactMuted: Boolean,
    compactBody: Boolean = false,
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    imageCacheScopeKey: String = "",
    formatTableTSV: ((MarkdownTableDto) -> String)? = null,
    isStreaming: Boolean = false,
    insideSelectionContainer: Boolean = false,
    blockPathPrefix: String = "quote",
    nestingDepth: Int = 1,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val chatFont = SkeinTheme.chatFontFamily
    val mdPalette = remember(colors) { markdownPaletteFor(colors) }
    val compactScale = compactMuted || compactBody
    val alertKind = block.alertKind
    if (alertKind != null) {
        val alertStyle = resolveAlertVisual(alertKind, colors)
        val alertLabel = block.alertTitle.ifBlank { skeinString(alertStyle.titleKey) }
        Surface(
            modifier = modifier.fillMaxWidth(),
            shape = RoundedCornerShape(10.dp),
            color = alertStyle.tint.copy(alpha = markdownAlertBgAlpha(colors.isDark)),
            border = BorderStroke(0.5.dp, alertStyle.tint.copy(alpha = if (colors.isDark) 0.26f else 0.18f)),
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .drawBehind {
                        val barX = 8.dp.toPx()
                        val barY = 8.dp.toPx()
                        val barW = 2.dp.toPx()
                        val barH = (size.height - 16.dp.toPx()).coerceAtLeast(0f)
                        if (barH > 0f) {
                            drawRoundRect(
                                color = alertStyle.tint.copy(alpha = 0.85f),
                                topLeft = Offset(barX, barY),
                                size = Size(barW, barH),
                                cornerRadius = CornerRadius(barW / 2f, barW / 2f),
                            )
                        }
                    }
                    .padding(start = 20.dp, end = 12.dp, top = 10.dp, bottom = 10.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Icon(
                        imageVector = alertStyle.icon,
                        contentDescription = alertLabel,
                        tint = alertStyle.tint,
                        modifier = Modifier.size(15.dp),
                    )
                    Text(
                        text = alertLabel,
                        color = alertStyle.tint,
                        style = (if (compactScale) {
                            SkeinChatTypography.thoughtCalloutTitle
                        } else {
                            SkeinChatTypography.calloutTitle
                        }).copy(fontFamily = chatFont),
                    )
                }
                if (block.blocks.isNotEmpty()) {
                    MarkdownBlockList(
                        blocks = block.blocks,
                        modifier = Modifier.fillMaxWidth(),
                        linkContext = linkContext,
                        onLinkClick = onLinkClick,
                        compactMuted = compactMuted,
                        compactBody = compactBody,
                        onLoadWorkspaceImage = onLoadWorkspaceImage,
                        imageCacheScopeKey = imageCacheScopeKey,
                        formatTableTSV = formatTableTSV,
                        isStreaming = isStreaming,
                        insideSelectionContainer = insideSelectionContainer,
                        blockPathPrefix = blockPathPrefix,
                        nestingDepth = nestingDepth,
                    )
                }
            }
        }
    } else {
        Column(
            modifier = modifier
                .fillMaxWidth()
                .clip(RoundedCornerShape(8.dp))
                .background(mdPalette.quoteBg)
                .drawBehind {
                    val barX = 8.dp.toPx()
                    val barY = 8.dp.toPx()
                    val barW = 2.dp.toPx()
                    val barH = (size.height - 16.dp.toPx()).coerceAtLeast(0f)
                    if (barH > 0f) {
                        drawRoundRect(
                            color = mdPalette.quoteBar,
                            topLeft = Offset(barX, barY),
                            size = Size(barW, barH),
                            cornerRadius = CornerRadius(barW / 2f, barW / 2f),
                        )
                    }
                }
                .padding(start = 20.dp, end = 12.dp, top = 8.dp, bottom = 8.dp),
        ) {
            MarkdownBlockList(
                blocks = block.blocks,
                modifier = Modifier.fillMaxWidth(),
                linkContext = linkContext,
                onLinkClick = onLinkClick,
                compactMuted = compactMuted,
                compactBody = compactBody,
                onLoadWorkspaceImage = onLoadWorkspaceImage,
                imageCacheScopeKey = imageCacheScopeKey,
                formatTableTSV = formatTableTSV,
                baseTextColorOverride = if (compactMuted) null else mdPalette.quoteText,
                isStreaming = isStreaming,
                insideSelectionContainer = insideSelectionContainer,
                blockPathPrefix = blockPathPrefix,
                nestingDepth = nestingDepth,
            )
        }
    }
}

private data class AlertVisual(
    val tint: Color,
    val icon: ImageVector,
    val titleKey: String,
)

internal fun markdownAlertTint(kind: MarkdownAlertKind, colors: SkeinColors): Color {
    val raw = when (kind) {
        MarkdownAlertKind.NOTE -> colors.tokens.statusPlan
        MarkdownAlertKind.TIP -> colors.badgeSuccess
        MarkdownAlertKind.IMPORTANT -> colors.accent
        MarkdownAlertKind.WARNING -> colors.badgeWarning
        MarkdownAlertKind.CAUTION -> colors.badgeDeletion
    }
    val bgAlpha = markdownAlertBgAlpha(colors.isDark)
    val alertBg = blendOver(raw.copy(alpha = bgAlpha), colors.background)
    var tint = ensureContrastOnSurfaces(
        fg = raw,
        surfaces = listOf(colors.background, alertBg),
        dark = colors.isDark,
        minRatio = WcagAaMinContrast,
        checkPill = false,
    )
    // Ensure contrast against the tint's own alpha-composited alert background (the actual surface).
    val ownBg = blendOver(tint.copy(alpha = bgAlpha), colors.background)
    if (contrastRatio(tint, ownBg) < WcagAaMinContrast) {
        tint = ensureContrastOnSurfaces(
            fg = tint,
            surfaces = listOf(colors.background, ownBg),
            dark = colors.isDark,
            minRatio = WcagAaMinContrast,
            checkPill = false,
        )
    }
    return tint
}

internal fun markdownAlertBgAlpha(isDark: Boolean): Float =
    if (isDark) 0.10f else 0.06f

private fun resolveAlertVisual(kind: MarkdownAlertKind, colors: SkeinColors): AlertVisual {
    val tint = markdownAlertTint(kind, colors)
    return when (kind) {
        MarkdownAlertKind.NOTE -> AlertVisual(tint, Icons.Outlined.Info, SkeinStr.markdown_alert_note)
        MarkdownAlertKind.TIP -> AlertVisual(tint, Icons.Outlined.Lightbulb, SkeinStr.markdown_alert_tip)
        MarkdownAlertKind.IMPORTANT -> AlertVisual(tint, Icons.Outlined.PriorityHigh, SkeinStr.markdown_alert_important)
        MarkdownAlertKind.WARNING -> AlertVisual(tint, Icons.Outlined.WarningAmber, SkeinStr.markdown_alert_warning)
        MarkdownAlertKind.CAUTION -> AlertVisual(tint, Icons.Outlined.ErrorOutline, SkeinStr.markdown_alert_caution)
    }
}

private const val IMAGE_GALLERY_INITIAL_VISIBLE_CAP = 8
private const val IMAGE_GALLERY_MAX_PREFETCH = 8
private const val IMAGE_GALLERY_MAX_EXPANDED_CAP = 24
private const val IMAGE_GALLERY_FETCH_BATCH_SIZE = 4
private const val IMAGE_GALLERY_THUMB_MAX_DIM_PX = 512
private const val IMAGE_BLOCK_SINGLE_THUMB_MAX_DIM_PX = 768
private const val IMAGE_ZOOM_FULL_MAX_DIM_PX = 2048

private enum class MarkdownImageLoadState {
    LOADING,
    LOADED,
    FAILED,
}

@Composable
private fun MarkdownImageGroupBlock(
    block: MarkdownBlock.ImageGroup,
    linkContext: MarkdownLinkContext,
    onLinkClick: (MarkdownLinkTarget) -> Unit = {},
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)?,
    imageCacheScopeKey: String,
    modifier: Modifier = Modifier,
) {
    if (block.images.isEmpty()) return
    var showAll by remember(block.images) { mutableStateOf(false) }
    val visibleImages = if (showAll || block.images.size <= IMAGE_GALLERY_INITIAL_VISIBLE_CAP) {
        block.images
    } else {
        block.images.take(IMAGE_GALLERY_INITIAL_VISIBLE_CAP)
    }
    val remaining = (block.images.size - visibleImages.size).coerceAtLeast(0)

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        if (visibleImages.size == 1) {
            MarkdownImageBlock(
                block = visibleImages[0],
                linkContext = linkContext,
                onLinkClick = onLinkClick,
                onLoadWorkspaceImage = onLoadWorkspaceImage,
                imageCacheScopeKey = imageCacheScopeKey,
                compact = false,
                hideOnError = false,
            )
        } else {
            visibleImages.chunked(2).forEach { rowPair ->
                if (rowPair.size == 1) {
                    MarkdownImageBlock(
                        block = rowPair[0],
                        linkContext = linkContext,
                        onLinkClick = onLinkClick,
                        onLoadWorkspaceImage = onLoadWorkspaceImage,
                        imageCacheScopeKey = imageCacheScopeKey,
                        compact = false,
                        hideOnError = false,
                    )
                } else {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        rowPair.forEach { img ->
                            MarkdownImageBlock(
                                block = img,
                                linkContext = linkContext,
                                onLinkClick = onLinkClick,
                                onLoadWorkspaceImage = onLoadWorkspaceImage,
                                imageCacheScopeKey = imageCacheScopeKey,
                                compact = true,
                                hideOnError = false,
                                modifier = Modifier.weight(1f),
                            )
                        }
                    }
                }
            }
        }
        if (remaining > 0) {
            MarkdownImageGalleryExpandPill(
                remainingCount = remaining,
                onClick = { showAll = true },
            )
        }
    }
}

private data class ResolvedGalleryEntry(
    val ref: MarkdownImageRef,
    val fetchPath: String?,
    val cacheKey: String,
    val thumbCacheKey: String,
    val entryKey: String,
)

@Composable
private fun MarkdownInlineImageGallery(
    refs: List<MarkdownImageRef>,
    linkContext: MarkdownLinkContext,
    onLoadWorkspaceImage: suspend (String) -> ByteArray?,
    imageCacheScopeKey: String,
    compactMuted: Boolean,
    modifier: Modifier = Modifier,
) {
    val cacheEpoch by mobileUiCacheClearEpoch.collectAsState()
    val isUiActive = LocalSkeinAnimationsActive.current
    val allEntries = remember(refs, linkContext, imageCacheScopeKey) {
        refs.take(IMAGE_GALLERY_MAX_EXPANDED_CAP).mapIndexed { idx, ref ->
            val fetchPath = resolveWorkspaceImageFetchPath(ref.rawUrl, linkContext)
            val cacheKey = if (fetchPath != null) "$imageCacheScopeKey|$fetchPath" else ""
            val thumbCacheKey = if (cacheKey.isNotEmpty()) "$cacheKey|thumb512" else ""
            val entryKey = if (cacheKey.isNotEmpty()) "$idx|$cacheKey" else "$idx|${ref.normalizedPath}"
            ResolvedGalleryEntry(
                ref = ref,
                fetchPath = fetchPath,
                cacheKey = cacheKey,
                thumbCacheKey = thumbCacheKey,
                entryKey = entryKey,
            )
        }
    }
    var showAll by remember(allEntries) { mutableStateOf(false) }
    val entriesToFetch = remember(allEntries, showAll) {
        if (showAll || allEntries.size <= IMAGE_GALLERY_MAX_PREFETCH) {
            allEntries
        } else {
            allEntries.take(IMAGE_GALLERY_MAX_PREFETCH)
        }
    }

    val bitmaps = remember(allEntries, cacheEpoch) {
        mutableStateMapOf<String, ImageBitmap?>().apply {
            allEntries.forEach { entry ->
                if (entry.thumbCacheKey.isNotEmpty()) {
                    WorkspaceImageBitmapCache.get(entry.thumbCacheKey)?.let { bmp ->
                        put(entry.entryKey, bmp)
                    }
                }
            }
        }
    }
    val settled = remember(allEntries, cacheEpoch) {
        mutableStateMapOf<String, Boolean>().apply {
            allEntries.forEach { entry ->
                when {
                    entry.thumbCacheKey.isNotEmpty() && WorkspaceImageBitmapCache.get(entry.thumbCacheKey) != null ->
                        put(entry.entryKey, true)
                    entry.fetchPath == null ->
                        put(entry.entryKey, true)
                }
            }
        }
    }

    LaunchedEffect(entriesToFetch, onLoadWorkspaceImage, cacheEpoch, isUiActive) {
        if (!isUiActive) return@LaunchedEffect
        val pending = entriesToFetch.filter { entry ->
            entry.fetchPath != null &&
                entry.thumbCacheKey.isNotEmpty() &&
                bitmaps[entry.entryKey] == null &&
                settled[entry.entryKey] != true
        }
        if (pending.isEmpty()) return@LaunchedEffect
        for (batch in pending.chunked(IMAGE_GALLERY_FETCH_BATCH_SIZE)) {
            coroutineScope {
                batch.map { entry ->
                    async {
                        val decoded = try {
                            val bytes = onLoadWorkspaceImage(entry.fetchPath!!)
                            if (bytes != null && bytes.isNotEmpty()) {
                                withContext(Dispatchers.Default) {
                                    WorkspaceImageBitmapCache.putAndDecode(
                                        entry.thumbCacheKey,
                                        bytes,
                                        maxDimensionPx = IMAGE_GALLERY_THUMB_MAX_DIM_PX,
                                    )
                                }
                            } else {
                                null
                            }
                        } catch (ce: CancellationException) {
                            throw ce
                        } catch (_: Throwable) {
                            null
                        }
                        if (decoded != null) {
                            bitmaps[entry.entryKey] = decoded
                        }
                        settled[entry.entryKey] = true
                    }
                }.awaitAll()
            }
        }
    }

    fun fullResLoaderFor(entry: ResolvedGalleryEntry): (suspend () -> ImageBitmap?)? {
        val fetchPath = entry.fetchPath ?: return null
        if (entry.cacheKey.isEmpty()) return null
        return {
            WorkspaceImageBitmapCache.get(entry.cacheKey) ?: run {
                val bytes = onLoadWorkspaceImage(fetchPath)
                if (bytes != null && bytes.isNotEmpty()) {
                    withContext(Dispatchers.Default) {
                        WorkspaceImageBitmapCache.putAndDecode(
                            entry.cacheKey,
                            bytes,
                            maxDimensionPx = IMAGE_ZOOM_FULL_MAX_DIM_PX,
                        )
                    }
                } else {
                    null
                }
            }
        }
    }

    // Only render explicit inline images and successfully loaded implicit images so missing/deleted
    // mentions produce zero broken boxes, zero half-empty grid rows, and zero phantom spacing.
    val displayEntries = entriesToFetch.filter { entry ->
        entry.ref.explicit || bitmaps[entry.entryKey] != null
    }
    if (displayEntries.isEmpty()) return

    val visibleEntries = if (showAll || displayEntries.size <= IMAGE_GALLERY_INITIAL_VISIBLE_CAP) {
        displayEntries
    } else {
        displayEntries.take(IMAGE_GALLERY_INITIAL_VISIBLE_CAP)
    }
    val unexpandedExtraCount = if (!showAll) {
        (allEntries.size - IMAGE_GALLERY_MAX_PREFETCH).coerceAtLeast(0)
    } else {
        0
    }
    val remaining = (displayEntries.size - visibleEntries.size).coerceAtLeast(0) + unexpandedExtraCount

    Column(
        modifier = modifier.padding(top = if (compactMuted) 8.dp else 10.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        if (visibleEntries.size == 1) {
            val entry = visibleEntries[0]
            val bmp = bitmaps[entry.entryKey]
            val state = when {
                bmp != null -> MarkdownImageLoadState.LOADED
                settled[entry.entryKey] == true -> MarkdownImageLoadState.FAILED
                else -> MarkdownImageLoadState.LOADING
            }
            MarkdownImageSurfaceCard(
                caption = entry.ref.alt.ifBlank { entry.ref.normalizedPath.substringAfterLast('/') },
                displayPath = entry.fetchPath ?: entry.ref.normalizedPath,
                bitmap = bmp,
                loadState = state,
                compact = false,
                onLoadFullRes = fullResLoaderFor(entry),
            )
        } else {
            visibleEntries.chunked(2).forEach { rowPair ->
                if (rowPair.size == 1) {
                    val entry = rowPair[0]
                    val bmp = bitmaps[entry.entryKey]
                    val state = when {
                        bmp != null -> MarkdownImageLoadState.LOADED
                        settled[entry.entryKey] == true -> MarkdownImageLoadState.FAILED
                        else -> MarkdownImageLoadState.LOADING
                    }
                    MarkdownImageSurfaceCard(
                        caption = entry.ref.alt.ifBlank { entry.ref.normalizedPath.substringAfterLast('/') },
                        displayPath = entry.fetchPath ?: entry.ref.normalizedPath,
                        bitmap = bmp,
                        loadState = state,
                        compact = false,
                        onLoadFullRes = fullResLoaderFor(entry),
                    )
                } else {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        rowPair.forEach { entry ->
                            val bmp = bitmaps[entry.entryKey]
                            val state = when {
                                bmp != null -> MarkdownImageLoadState.LOADED
                                settled[entry.entryKey] == true -> MarkdownImageLoadState.FAILED
                                else -> MarkdownImageLoadState.LOADING
                            }
                            MarkdownImageSurfaceCard(
                                caption = entry.ref.alt.ifBlank { entry.ref.normalizedPath.substringAfterLast('/') },
                                displayPath = entry.fetchPath ?: entry.ref.normalizedPath,
                                bitmap = bmp,
                                loadState = state,
                                compact = true,
                                onLoadFullRes = fullResLoaderFor(entry),
                                modifier = Modifier.weight(1f),
                            )
                        }
                    }
                }
            }
        }
        if (remaining > 0) {
            MarkdownImageGalleryExpandPill(
                remainingCount = remaining,
                onClick = { showAll = true },
            )
        }
    }
}

@Composable
private fun MarkdownImageGalleryExpandPill(
    remainingCount: Int,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        modifier = Modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 34.dp)
            .clip(RoundedCornerShape(9.dp))
            .clickable(role = Role.Button, onClick = onClick),
        shape = RoundedCornerShape(9.dp),
        color = SkeinTheme.chipBg,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 34.dp)
                .padding(horizontal = 12.dp, vertical = 7.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.Center,
        ) {
            Icon(
                imageVector = Icons.Outlined.Image,
                contentDescription = null,
                tint = colors.accent,
                modifier = Modifier.size(14.dp),
            )
            Spacer(modifier = Modifier.width(6.dp))
            Text(
                text = "+$remainingCount ${skeinString(SkeinStr.artifacts_filter_image)}",
                color = colors.accent,
                style = MaterialTheme.typography.labelMedium,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                softWrap = false,
            )
        }
    }
}

@Composable
private fun MarkdownImageBlock(
    block: MarkdownBlock.Image,
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
    onLinkClick: (MarkdownLinkTarget) -> Unit = {},
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)?,
    imageCacheScopeKey: String,
    compact: Boolean = false,
    hideOnError: Boolean = false,
    modifier: Modifier = Modifier,
) {
    val rawUrl = block.url.trim()
    val isDataImageUri = remember(rawUrl) {
        rawUrl.startsWith("data:image/", ignoreCase = true)
    }
    val isExternalHttp = remember(rawUrl) {
        rawUrl.startsWith("http://", ignoreCase = true) || rawUrl.startsWith("https://", ignoreCase = true)
    }
    val fetchPath = remember(rawUrl, linkContext, isDataImageUri, isExternalHttp) {
        if (isDataImageUri || isExternalHttp) null else resolveWorkspaceImageFetchPath(rawUrl, linkContext)
    }
    val displayPath = remember(rawUrl, fetchPath) {
        fetchPath ?: normalizeImageReferenceUrl(rawUrl) ?: rawUrl
    }
    val isSvgImage = remember(displayPath, rawUrl, isDataImageUri) {
        !isDataImageUri && (fileExtensionLower(displayPath) == "svg" || rawUrl.lowercase().substringBefore('?').substringBefore('#').endsWith(".svg"))
    }
    val caption = block.alt.ifBlank { displayPath.substringAfterLast('/').ifBlank { displayPath } }

    // 1. External http(s):// image -> clickable external image card (zero silent tracking fetches, zero BrokenImage error)
    if (isExternalHttp) {
        MarkdownActionableImagePlaceholderCard(
            caption = caption,
            subtitle = rawUrl,
            hint = skeinString(SkeinStr.markdown_image_open_external),
            icon = Icons.AutoMirrored.Outlined.OpenInNew,
            onClick = { onLinkClick(MarkdownLinkTarget.WebUrl(rawUrl)) },
            modifier = modifier,
        )
        return
    }

    // 2. Local .svg image -> clickable SVG preview/artifact card (neither Android BitmapFactory nor Skia decodes SVG via makeFromEncoded)
    if (isSvgImage) {
        val svgTarget = remember(rawUrl, linkContext) { parseMarkdownLinkTarget(rawUrl, linkContext) }
        MarkdownActionableImagePlaceholderCard(
            caption = caption,
            subtitle = displayPath,
            hint = skeinString(SkeinStr.markdown_image_svg_preview_hint),
            icon = Icons.Outlined.Image,
            onClick = svgTarget?.let { target -> { onLinkClick(target) } },
            modifier = modifier,
        )
        return
    }

    val cacheEpoch by mobileUiCacheClearEpoch.collectAsState()
    val isUiActive = LocalSkeinAnimationsActive.current
    val thumbMaxDim = if (compact) IMAGE_GALLERY_THUMB_MAX_DIM_PX else IMAGE_BLOCK_SINGLE_THUMB_MAX_DIM_PX
    val thumbSuffix = if (compact) "|thumb512" else "|thumb768"
    val cacheKey = remember(imageCacheScopeKey, fetchPath, rawUrl, isDataImageUri) {
        when {
            isDataImageUri -> inlineContentImageCacheKey("md-data", rawUrl)
            fetchPath != null -> "$imageCacheScopeKey|$fetchPath"
            else -> ""
        }
    }
    val thumbCacheKey = remember(cacheKey, thumbSuffix) {
        if (cacheKey.isNotEmpty()) "$cacheKey$thumbSuffix" else ""
    }
    var bitmap by remember(thumbCacheKey, cacheEpoch) {
        mutableStateOf<ImageBitmap?>(if (thumbCacheKey.isNotEmpty()) WorkspaceImageBitmapCache.get(thumbCacheKey) else null)
    }
    var loadState by remember(thumbCacheKey, fetchPath, isDataImageUri, onLoadWorkspaceImage, cacheEpoch) {
        mutableStateOf(
            when {
                bitmap != null -> MarkdownImageLoadState.LOADED
                isDataImageUri -> MarkdownImageLoadState.LOADING
                fetchPath == null || onLoadWorkspaceImage == null -> MarkdownImageLoadState.FAILED
                else -> MarkdownImageLoadState.LOADING
            },
        )
    }

    LaunchedEffect(thumbCacheKey, fetchPath, isDataImageUri, rawUrl, onLoadWorkspaceImage, cacheEpoch, isUiActive) {
        if (bitmap != null) {
            loadState = MarkdownImageLoadState.LOADED
            return@LaunchedEffect
        }
        if (!isUiActive) {
            return@LaunchedEffect
        }
        if (isDataImageUri) {
            loadState = MarkdownImageLoadState.LOADING
            val decoded = try {
                withContext(Dispatchers.Default) {
                    val bytes = decodeInlineAttachmentImageBytes(rawUrl) ?: return@withContext null
                    val bmp = decodeImageBitmapDownsampled(bytes, thumbMaxDim) ?: return@withContext null
                    if (thumbCacheKey.isNotEmpty()) {
                        WorkspaceImageBitmapCache.putDecoded(thumbCacheKey, bmp)
                    }
                    bmp
                }
            } catch (ce: CancellationException) {
                throw ce
            } catch (_: Throwable) {
                null
            }
            bitmap = decoded
            loadState = if (decoded != null) MarkdownImageLoadState.LOADED else MarkdownImageLoadState.FAILED
            return@LaunchedEffect
        }
        if (fetchPath == null || onLoadWorkspaceImage == null) {
            loadState = MarkdownImageLoadState.FAILED
            return@LaunchedEffect
        }
        loadState = MarkdownImageLoadState.LOADING
        val decoded = try {
            val bytes = onLoadWorkspaceImage(fetchPath)
            if (bytes != null && bytes.isNotEmpty()) {
                withContext(Dispatchers.Default) {
                    WorkspaceImageBitmapCache.putAndDecode(
                        thumbCacheKey,
                        bytes,
                        maxDimensionPx = thumbMaxDim,
                    )
                }
            } else {
                null
            }
        } catch (ce: CancellationException) {
            throw ce
        } catch (_: Throwable) {
            null
        }
        bitmap = decoded
        loadState = if (decoded != null) MarkdownImageLoadState.LOADED else MarkdownImageLoadState.FAILED
    }

    if (hideOnError && (loadState != MarkdownImageLoadState.LOADED || bitmap == null)) {
        return
    }

    val loadFullRes: (suspend () -> ImageBitmap?)? = remember(
        cacheKey,
        isDataImageUri,
        rawUrl,
        fetchPath,
        onLoadWorkspaceImage,
    ) {
        when {
            cacheKey.isEmpty() -> null
            isDataImageUri -> {
                {
                    WorkspaceImageBitmapCache.get(cacheKey) ?: withContext(Dispatchers.Default) {
                        val bytes = decodeInlineAttachmentImageBytes(rawUrl) ?: return@withContext null
                        val bmp = decodeImageBitmapDownsampled(bytes, IMAGE_ZOOM_FULL_MAX_DIM_PX)
                            ?: return@withContext null
                        WorkspaceImageBitmapCache.putDecoded(cacheKey, bmp)
                    }
                }
            }
            fetchPath != null && onLoadWorkspaceImage != null -> {
                {
                    WorkspaceImageBitmapCache.get(cacheKey) ?: run {
                        val bytes = onLoadWorkspaceImage(fetchPath)
                        if (bytes != null && bytes.isNotEmpty()) {
                            withContext(Dispatchers.Default) {
                                WorkspaceImageBitmapCache.putAndDecode(
                                    cacheKey,
                                    bytes,
                                    maxDimensionPx = IMAGE_ZOOM_FULL_MAX_DIM_PX,
                                )
                            }
                        } else {
                            null
                        }
                    }
                }
            }
            else -> null
        }
    }

    MarkdownImageSurfaceCard(
        caption = caption,
        displayPath = displayPath,
        bitmap = bitmap,
        loadState = loadState,
        compact = compact,
        onLoadFullRes = loadFullRes,
        modifier = modifier,
    )
}

@Composable
private fun MarkdownActionableImagePlaceholderCard(
    caption: String,
    subtitle: String,
    hint: String,
    icon: ImageVector,
    onClick: (() -> Unit)?,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        modifier = modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 44.dp)
            .clip(RoundedCornerShape(10.dp))
            .then(
                if (onClick != null) {
                    Modifier.clickable(role = Role.Button, onClick = onClick)
                } else {
                    Modifier
                },
            ),
        shape = RoundedCornerShape(10.dp),
        color = tokens.trayBg,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Icon(
                imageVector = icon,
                contentDescription = null,
                tint = if (onClick != null) colors.accent else colors.textMuted,
                modifier = Modifier.size(18.dp),
            )
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = caption.ifBlank { hint },
                    color = colors.text,
                    style = MaterialTheme.typography.bodySmall,
                    fontWeight = FontWeight.Medium,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
                if (subtitle.isNotBlank() && subtitle != caption) {
                    Text(
                        text = subtitle,
                        color = colors.textMuted,
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                Text(
                    text = hint,
                    color = if (onClick != null) colors.accent else colors.textMuted,
                    style = MaterialTheme.typography.labelSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

@Composable
private fun MarkdownImageSurfaceCard(
    caption: String,
    displayPath: String,
    bitmap: ImageBitmap?,
    loadState: MarkdownImageLoadState,
    compact: Boolean,
    onLoadFullRes: (suspend () -> ImageBitmap?)? = null,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val cacheEpoch by mobileUiCacheClearEpoch.collectAsState()
    var expanded by remember(displayPath, bitmap, cacheEpoch) { mutableStateOf(false) }
    var fullResBitmap by remember(displayPath, bitmap, cacheEpoch) { mutableStateOf<ImageBitmap?>(null) }

    LaunchedEffect(expanded, onLoadFullRes, cacheEpoch) {
        if (!expanded) {
            fullResBitmap = null
            return@LaunchedEffect
        }
        if (onLoadFullRes != null && fullResBitmap == null) {
            fullResBitmap = try {
                onLoadFullRes()
            } catch (ce: CancellationException) {
                throw ce
            } catch (_: Throwable) {
                null
            }
        }
    }

    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = RoundedCornerShape(10.dp),
        // Desktop parity: CodeBlockBackground / fenced frames paint Tokens.TrayBg.
        color = tokens.trayBg,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            when {
                bitmap != null -> {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clickable(role = Role.Button) { expanded = true },
                    ) {
                        Box(
                            modifier = Modifier
                                .fillMaxWidth()
                                .then(if (compact) Modifier.height(156.dp) else Modifier)
                                .padding(6.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Image(
                                bitmap = bitmap,
                                contentDescription = caption.ifBlank { skeinString(SkeinStr.image_preview_title) },
                                contentScale = ContentScale.Fit,
                                modifier = if (compact) {
                                    Modifier
                                        .fillMaxSize()
                                        .clip(RoundedCornerShape(8.dp))
                                } else {
                                    Modifier
                                        .fillMaxWidth()
                                        .heightIn(min = 96.dp, max = 300.dp)
                                        .clip(RoundedCornerShape(8.dp))
                                },
                            )
                        }
                        if (caption.isNotBlank()) {
                            HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(
                                        horizontal = if (compact) 8.dp else 10.dp,
                                        vertical = 6.dp,
                                    ),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(6.dp),
                            ) {
                                Icon(
                                    imageVector = Icons.Outlined.Image,
                                    contentDescription = null,
                                    tint = colors.textMuted,
                                    modifier = Modifier.size(14.dp),
                                )
                                Text(
                                    text = caption,
                                    color = colors.textMuted,
                                    style = MaterialTheme.typography.bodySmall,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f),
                                )
                                Icon(
                                    imageVector = Icons.Outlined.OpenInFull,
                                    contentDescription = skeinString(SkeinStr.table_action_expand),
                                    tint = colors.textMuted,
                                    modifier = Modifier.size(14.dp),
                                )
                            }
                        }
                    }
                }
                loadState == MarkdownImageLoadState.LOADING -> {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .then(if (compact) Modifier.height(156.dp) else Modifier)
                            .padding(horizontal = 12.dp, vertical = 16.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp, if (compact) Alignment.CenterHorizontally else Alignment.Start),
                    ) {
                        CircularProgressIndicator(
                            modifier = Modifier.size(18.dp),
                            strokeWidth = 2.dp,
                            color = colors.activeControlTint,
                        )
                        Text(
                            text = caption.ifBlank { skeinString(SkeinStr.image_preview_title) },
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodySmall,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
                else -> {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 12.dp, vertical = 10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.BrokenImage,
                            contentDescription = null,
                            tint = colors.textMuted,
                            modifier = Modifier.size(18.dp),
                        )
                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(2.dp),
                        ) {
                            Text(
                                text = caption.ifBlank { skeinString(SkeinStr.image_preview_unavailable) },
                                color = colors.text,
                                style = MaterialTheme.typography.bodySmall,
                                fontWeight = FontWeight.Medium,
                                maxLines = 2,
                                overflow = TextOverflow.Ellipsis,
                            )
                            if (displayPath.isNotBlank() && displayPath != caption) {
                                Text(
                                    text = displayPath,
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
    }

    if (expanded && bitmap != null) {
        MarkdownZoomImageDialog(
            bitmap = fullResBitmap ?: bitmap,
            title = caption.ifBlank { skeinString(SkeinStr.image_preview_title) },
            onDismiss = { expanded = false },
        )
    }
}

@Composable
fun MarkdownZoomImageDialog(
    bitmap: ImageBitmap,
    title: String,
    onDismiss: () -> Unit,
    trailingAction: (@Composable () -> Unit)? = null,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    var zoom by remember { mutableFloatStateOf(1f) }
    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Surface(
            modifier = Modifier
                .fillMaxSize()
                .padding(12.dp),
            shape = RoundedCornerShape(16.dp),
            color = SkeinTheme.sheetBg,
            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
        ) {
            Column(modifier = Modifier.fillMaxSize()) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 12.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Text(
                        text = title,
                        color = colors.text,
                        style = MaterialTheme.typography.titleSmall,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    Box(
                        modifier = Modifier
                            .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                            .clip(RoundedCornerShape(8.dp))
                            .clickable(role = Role.Button) { zoom = (zoom - 0.5f).coerceAtLeast(0.75f) },
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.ZoomOut,
                            contentDescription = skeinString(SkeinStr.image_zoom_out),
                            tint = colors.text,
                            modifier = Modifier.size(18.dp),
                        )
                    }
                    Text(
                        text = "${(zoom * 100).toInt()}%",
                        color = colors.textMuted,
                        style = SkeinTypographyTokens.monoSmall,
                    )
                    Box(
                        modifier = Modifier
                            .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                            .clip(RoundedCornerShape(8.dp))
                            .clickable(role = Role.Button) { zoom = (zoom + 0.5f).coerceAtMost(4f) },
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.ZoomIn,
                            contentDescription = skeinString(SkeinStr.image_zoom_in),
                            tint = colors.text,
                            modifier = Modifier.size(18.dp),
                        )
                    }
                    if (trailingAction != null) {
                        trailingAction()
                    }
                    Box(
                        modifier = Modifier
                            .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                            .clip(RoundedCornerShape(8.dp))
                            .clickable(role = Role.Button, onClick = onDismiss),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.Close,
                            contentDescription = skeinString(SkeinStr.common_close),
                            tint = colors.text,
                            modifier = Modifier.size(18.dp),
                        )
                    }
                }
                HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)
                BoxWithConstraints(
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxWidth()
                        .pointerInput(bitmap) {
                            detectTransformGestures { _, _, gestureZoom, _ ->
                                if (gestureZoom != 1f) {
                                    zoom = (zoom * gestureZoom).coerceIn(0.75f, 4f)
                                }
                            }
                        },
                    contentAlignment = Alignment.Center,
                ) {
                    val availW = (maxWidth - 32.dp).coerceAtLeast(120.dp)
                    val availH = (maxHeight - 32.dp).coerceAtLeast(120.dp)
                    val bmpAspect = if (bitmap.width > 0 && bitmap.height > 0) {
                        bitmap.width.toFloat() / bitmap.height.toFloat()
                    } else {
                        1f
                    }
                    val availAspect = availW.value / availH.value
                    val baseW = if (bmpAspect >= availAspect) availW else availH * bmpAspect
                    val baseH = if (bmpAspect >= availAspect) availW / bmpAspect else availH
                    val targetW = (baseW * zoom).coerceAtLeast(64.dp)
                    val targetH = (baseH * zoom).coerceAtLeast(64.dp)
                    Box(
                        modifier = Modifier
                            .fillMaxSize()
                            .horizontalScroll(rememberScrollState())
                            .verticalScroll(rememberScrollState())
                            .padding(16.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Image(
                            bitmap = bitmap,
                            contentDescription = title,
                            contentScale = ContentScale.Fit,
                            modifier = Modifier.size(width = targetW, height = targetH),
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun MarkdownTableBlock(
    block: MarkdownBlock.Table,
    blockKey: String,
    linkContext: MarkdownLinkContext,
    onLinkClick: (MarkdownLinkTarget) -> Unit,
    compactMuted: Boolean,
    compactBody: Boolean = false,
    formatTableTSV: ((MarkdownTableDto) -> String)? = null,
    isStreaming: Boolean = false,
    insideSelectionContainer: Boolean = false,
    modifier: Modifier = Modifier,
) {
    if (block.headers.isEmpty()) return
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val mdPalette = remember(colors) { markdownPaletteFor(colors) }
    val clipboard = rememberPlatformClipboard()
    var copiedTsv by remember(blockKey) { mutableStateOf(false) }
    var copiedCsv by remember(blockKey) { mutableStateOf(false) }
    var expanded by remember(blockKey) { mutableStateOf(false) }
    val maxInlineRows = 120
    var visibleRowLimit by remember(blockKey, block.rows.size) {
        mutableIntStateOf(if (block.rows.size > 16) minOf(12, block.rows.size) else block.rows.size)
    }
    LaunchedEffect(copiedTsv) {
        if (copiedTsv) {
            delay(1500L)
            copiedTsv = false
        }
    }
    LaunchedEffect(copiedCsv) {
        if (copiedCsv) {
            delay(1500L)
            copiedCsv = false
        }
    }
    val tableDto = remember(block) {
        MarkdownTableDto(headers = block.headers, rows = block.rows)
    }
    val copyAsTsv = {
        val tsv = formatTableTSV?.invoke(tableDto) ?: LocalProtocolRules.formatMarkdownTableTSV(tableDto)
        clipboard.copyText("table", tsv)
        copiedTsv = true
    }
    val copyAsCsv = {
        val csv = LocalProtocolRules.formatMarkdownTableCSV(tableDto)
        clipboard.copyText("table", csv)
        copiedCsv = true
    }

    // Editorial booktabs ledger directly on open canvas (no heavy TrayBg box).
    Column(modifier = modifier.fillMaxWidth()) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Icon(
                imageVector = Icons.Outlined.TableChart,
                contentDescription = null,
                tint = colors.textMuted,
                modifier = Modifier.size(14.dp),
            )
            Text(
                text = skeinString(SkeinStr.table_preview_dims, block.rows.size, block.headers.size),
                color = colors.textMuted,
                style = SkeinTypographyTokens.monoSmall.copy(fontFeatureSettings = "tnum"),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            Box(
                modifier = Modifier
                    .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                    .clip(RoundedCornerShape(8.dp))
                    .clickable(role = Role.Button, onClick = copyAsTsv)
                    .padding(horizontal = 8.dp),
                contentAlignment = Alignment.Center,
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Icon(
                        imageVector = if (copiedTsv) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                        contentDescription = skeinString(
                            if (copiedTsv) SkeinStr.table_action_copied_excel else SkeinStr.table_action_copy_excel,
                        ),
                        tint = if (copiedTsv) colors.badgeSuccess else colors.textMuted,
                        modifier = Modifier.size(14.dp),
                    )
                    Text(
                        text = skeinString(
                            if (copiedTsv) SkeinStr.table_action_copied_excel else SkeinStr.table_action_copy_excel,
                        ),
                        color = if (copiedTsv) colors.badgeSuccess else colors.textMuted,
                        style = MaterialTheme.typography.labelSmall,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
            }
            Box(
                modifier = Modifier
                    .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                    .clip(RoundedCornerShape(8.dp))
                    .clickable(role = Role.Button, onClick = copyAsCsv)
                    .padding(horizontal = 8.dp),
                contentAlignment = Alignment.Center,
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Icon(
                        imageVector = if (copiedCsv) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                        contentDescription = skeinString(
                            if (copiedCsv) SkeinStr.table_action_copied_csv else SkeinStr.table_action_copy_csv,
                        ),
                        tint = if (copiedCsv) colors.badgeSuccess else colors.textMuted,
                        modifier = Modifier.size(14.dp),
                    )
                    Text(
                        text = skeinString(
                            if (copiedCsv) SkeinStr.table_action_copied_csv else SkeinStr.table_action_copy_csv,
                        ),
                        color = if (copiedCsv) colors.badgeSuccess else colors.textMuted,
                        style = MaterialTheme.typography.labelSmall,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
            }
            Box(
                modifier = Modifier
                    .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                    .clip(RoundedCornerShape(8.dp))
                    .clickable(role = Role.Button) { expanded = true },
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    imageVector = Icons.Outlined.OpenInFull,
                    contentDescription = skeinString(SkeinStr.table_action_expand),
                    tint = colors.textMuted,
                    modifier = Modifier.size(15.dp),
                )
            }
        }
        MarkdownTableGridContent(
            block = block,
            linkContext = linkContext,
            onLinkClick = onLinkClick,
            compactMuted = compactMuted || compactBody,
            isStreaming = isStreaming,
            insideSelectionContainer = insideSelectionContainer,
            stickyHeaderVerticalScroll = false,
            inlineVisibleRows = visibleRowLimit,
        )
        if (block.rows.size > 16) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(top = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                val remaining = (block.rows.size - visibleRowLimit).coerceAtLeast(0)
                if (remaining > 0 && visibleRowLimit < maxInlineRows) {
                    val nextLimit = minOf(visibleRowLimit + 32, minOf(block.rows.size, maxInlineRows))
                    val step = nextLimit - visibleRowLimit
                    Box(
                        modifier = Modifier
                            .defaultMinSize(minHeight = 44.dp)
                            .clip(RoundedCornerShape(8.dp))
                            .clickable(role = Role.Button) { visibleRowLimit = nextLimit }
                            .padding(horizontal = 8.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = skeinString(
                                SkeinStr.markdown_table_show_more,
                                step,
                                visibleRowLimit.coerceAtMost(block.rows.size),
                                block.rows.size,
                            ),
                            color = colors.activeControlTint,
                            style = MaterialTheme.typography.labelSmall,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                        )
                    }
                }
                if (remaining > 0) {
                    Box(
                        modifier = Modifier
                            .defaultMinSize(minHeight = 44.dp)
                            .clip(RoundedCornerShape(8.dp))
                            .clickable(role = Role.Button) { expanded = true }
                            .padding(horizontal = 8.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = skeinString(SkeinStr.markdown_table_show_all, block.rows.size),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.labelSmall,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                        )
                    }
                }
                if (visibleRowLimit > 12) {
                    Box(
                        modifier = Modifier
                            .defaultMinSize(minHeight = 44.dp)
                            .clip(RoundedCornerShape(8.dp))
                            .clickable(role = Role.Button) { visibleRowLimit = 12 }
                            .padding(horizontal = 8.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = skeinString(SkeinStr.markdown_table_collapse),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.labelSmall,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                        )
                    }
                }
            }
        }
        HorizontalDivider(thickness = 0.5.dp, color = mdPalette.rule)
    }

    if (expanded) {
        Dialog(
            onDismissRequest = { expanded = false },
            properties = DialogProperties(usePlatformDefaultWidth = false),
        ) {
            Surface(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(12.dp),
                shape = RoundedCornerShape(16.dp),
                color = SkeinTheme.sheetBg,
                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
            ) {
                Column(modifier = Modifier.fillMaxSize()) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(start = 14.dp, end = 6.dp, top = 6.dp, bottom = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.TableChart,
                            contentDescription = null,
                            tint = colors.activeControlTint,
                            modifier = Modifier.size(18.dp),
                        )
                        Text(
                            text = skeinString(SkeinStr.table_preview_dims, block.rows.size, block.headers.size),
                            color = colors.text,
                            style = MaterialTheme.typography.titleSmall,
                            fontWeight = FontWeight.SemiBold,
                            modifier = Modifier.weight(1f),
                        )
                        Box(
                            modifier = Modifier
                                .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                                .clip(RoundedCornerShape(8.dp))
                                .clickable(role = Role.Button, onClick = copyAsTsv)
                                .padding(horizontal = 8.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(4.dp),
                            ) {
                                Icon(
                                    imageVector = if (copiedTsv) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                                    contentDescription = null,
                                    tint = if (copiedTsv) colors.badgeSuccess else colors.activeControlTint,
                                    modifier = Modifier.size(15.dp),
                                )
                                Text(
                                    text = skeinString(
                                        if (copiedTsv) SkeinStr.table_action_copied_excel else SkeinStr.table_action_copy_excel,
                                    ),
                                    color = if (copiedTsv) colors.badgeSuccess else colors.activeControlTint,
                                    style = MaterialTheme.typography.labelMedium,
                                    fontWeight = FontWeight.SemiBold,
                                )
                            }
                        }
                        Box(
                            modifier = Modifier
                                .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                                .clip(RoundedCornerShape(8.dp))
                                .clickable(role = Role.Button, onClick = copyAsCsv)
                                .padding(horizontal = 8.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(4.dp),
                            ) {
                                Icon(
                                    imageVector = if (copiedCsv) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                                    contentDescription = null,
                                    tint = if (copiedCsv) colors.badgeSuccess else colors.activeControlTint,
                                    modifier = Modifier.size(15.dp),
                                )
                                Text(
                                    text = skeinString(
                                        if (copiedCsv) SkeinStr.table_action_copied_csv else SkeinStr.table_action_copy_csv,
                                    ),
                                    color = if (copiedCsv) colors.badgeSuccess else colors.activeControlTint,
                                    style = MaterialTheme.typography.labelMedium,
                                    fontWeight = FontWeight.SemiBold,
                                )
                            }
                        }
                        Box(
                            modifier = Modifier
                                .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                                .clip(RoundedCornerShape(8.dp))
                                .clickable(role = Role.Button) { expanded = false },
                            contentAlignment = Alignment.Center,
                        ) {
                            Icon(
                                imageVector = Icons.Outlined.Close,
                                contentDescription = skeinString(SkeinStr.common_close),
                                tint = colors.text,
                                modifier = Modifier.size(18.dp),
                            )
                        }
                    }
                    HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)
                    MarkdownTableGridContent(
                        block = block,
                        linkContext = linkContext,
                        onLinkClick = onLinkClick,
                        compactMuted = false,
                        isStreaming = isStreaming,
                        insideSelectionContainer = false,
                        stickyHeaderVerticalScroll = true,
                        modifier = Modifier
                            .weight(1f)
                            .fillMaxWidth()
                            .padding(12.dp),
                    )
                }
            }
        }
    }
}

@Composable
private fun MarkdownTableGridContent(
    block: MarkdownBlock.Table,
    linkContext: MarkdownLinkContext,
    onLinkClick: (MarkdownLinkTarget) -> Unit,
    compactMuted: Boolean,
    isStreaming: Boolean = false,
    insideSelectionContainer: Boolean = false,
    stickyHeaderVerticalScroll: Boolean = false,
    inlineVisibleRows: Int = Int.MAX_VALUE,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val chatFont = SkeinTheme.chatFontFamily
    val baseTextColor = if (compactMuted) colors.textMuted else colors.text
    val cellStyle = (if (compactMuted) {
        SkeinChatTypography.thoughtTableCell
    } else {
        SkeinChatTypography.tableCell
    }).copy(fontFamily = chatFont, fontFeatureSettings = "tnum")
    val headerStyle = (if (compactMuted) {
        SkeinChatTypography.thoughtTableHeader
    } else {
        SkeinChatTypography.tableHeader
    }).copy(fontFamily = chatFont, fontFeatureSettings = "tnum")
    val inlineCodeSize = if (compactMuted) {
        SkeinChatTypography.thoughtTableInlineCodeSize
    } else {
        SkeinChatTypography.tableInlineCodeSize
    }
    val layoutColCount = block.headers.size.coerceAtMost(MAX_TABLE_LAYOUT_COLS)
    val lastCol = (layoutColCount - 1).coerceAtLeast(0)

    val naturalColWidths = remember(block) {
        val sampleRows = if (block.rows.size > MAX_TABLE_WIDTH_SAMPLE_ROWS) {
            block.rows.take(MAX_TABLE_WIDTH_SAMPLE_ROWS)
        } else {
            block.rows
        }
        (0 until layoutColCount).map { col ->
            val headerLen = estimateTableCellWidthFast(block.headers[col])
            val maxRowLen = sampleRows.maxOfOrNull { row ->
                estimateTableCellWidthFast(row.getOrElse(col) { "" })
            } ?: 0
            val units = maxOf(headerLen, maxRowLen)
            (units * 8 + 24).coerceIn(76, 240).dp
        }
    }
    val renderedRowCount = minOf(block.rows.size, inlineVisibleRows)
    val naturalTotalWidth = remember(naturalColWidths) {
        naturalColWidths.fold(0.dp) { acc, w -> acc + w }
    }
    val hScrollState = rememberScrollState()

    BoxWithConstraints(modifier = modifier.fillMaxWidth()) {
        val availableWidth = if (constraints.hasBoundedWidth && maxWidth > 0.dp) maxWidth else naturalTotalWidth
        val tableWidth = maxOf(naturalTotalWidth, availableWidth)
        val colWidths = remember(naturalColWidths, naturalTotalWidth, tableWidth) {
            if (naturalTotalWidth <= 0.dp || tableWidth <= naturalTotalWidth) {
                naturalColWidths
            } else {
                val scale = tableWidth.value / naturalTotalWidth.value
                var usedDp = 0f
                naturalColWidths.mapIndexed { idx, w ->
                    if (idx == naturalColWidths.lastIndex) {
                        (tableWidth.value - usedDp).coerceAtLeast(w.value).dp
                    } else {
                        val scaled = w.value * scale
                        usedDp += scaled
                        scaled.dp
                    }
                }
            }
        }
        val resolvedTableWidth = remember(colWidths) {
            colWidths.fold(0.dp) { acc, w -> acc + w }
        }
        val isHorizontallyScrollable = naturalTotalWidth > availableWidth + 2.dp

        @Composable
        fun HeaderRowContent() {
            Row(verticalAlignment = Alignment.CenterVertically) {
                block.headers.take(layoutColCount).forEachIndexed { col, headerText ->
                    val align = block.alignments.getOrElse(col) { TableColumnAlign.START }.toTextAlign()
                    val startPad = if (col == 0) 0.dp else 12.dp
                    val endPad = if (col == lastCol) 0.dp else 12.dp
                    val annotated = remember(headerText, colors, linkContext, baseTextColor, inlineCodeSize, compactMuted, isStreaming, onLinkClick) {
                        buildInlineMarkdownAnnotated(
                            input = headerText,
                            colors = colors,
                            linkContext = linkContext,
                            onLinkClick = onLinkClick,
                            baseTextColor = baseTextColor,
                            inlineCodeFontSize = inlineCodeSize,
                            isMutedThought = compactMuted,
                            bypassCache = isStreaming,
                        )
                    }
                    Text(
                        text = annotated,
                        color = baseTextColor,
                        style = headerStyle,
                        textAlign = align,
                        modifier = Modifier
                            .width(colWidths[col])
                            .padding(start = startPad, end = endPad, top = 8.dp, bottom = 8.dp),
                    )
                }
            }
        }

        @Composable
        fun BodyRowContent(row: List<String>) {
            Row(verticalAlignment = Alignment.Top) {
                for (col in 0 until layoutColCount) {
                    val cellText = row.getOrElse(col) { "" }
                    val align = block.alignments.getOrElse(col) { TableColumnAlign.START }.toTextAlign()
                    val startPad = if (col == 0) 0.dp else 12.dp
                    val endPad = if (col == lastCol) 0.dp else 12.dp
                    val annotated = remember(cellText, colors, linkContext, baseTextColor, inlineCodeSize, compactMuted, isStreaming, onLinkClick) {
                        buildInlineMarkdownAnnotated(
                            input = cellText,
                            colors = colors,
                            linkContext = linkContext,
                            onLinkClick = onLinkClick,
                            baseTextColor = baseTextColor,
                            inlineCodeFontSize = inlineCodeSize,
                            isMutedThought = compactMuted,
                            bypassCache = isStreaming,
                        )
                    }
                    Text(
                        text = annotated,
                        color = baseTextColor,
                        style = cellStyle,
                        textAlign = align,
                        modifier = Modifier
                            .width(colWidths[col])
                            .padding(start = startPad, end = endPad, top = 8.dp, bottom = 8.dp),
                    )
                }
            }
        }

        @Composable
        fun BodyRowsContent() {
            Column(modifier = Modifier.width(resolvedTableWidth)) {
                val count = if (stickyHeaderVerticalScroll) block.rows.size else renderedRowCount
                for (rowIdx in 0 until count) {
                    BodyRowContent(block.rows[rowIdx])
                    if (rowIdx < count - 1) {
                        HorizontalDivider(
                            thickness = 0.5.dp,
                            color = tokens.hairlineBorder.copy(alpha = 0.65f),
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }
            }
        }

        Column(modifier = Modifier.fillMaxWidth()) {
            if (isHorizontallyScrollable) {
                Text(
                    text = skeinString(SkeinStr.markdown_table_scroll_hint),
                    color = colors.textMuted,
                    style = MaterialTheme.typography.labelSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.padding(bottom = 4.dp),
                )
            }
            if (stickyHeaderVerticalScroll) {
                // Fullscreen Dialog: sticky header row pinned above vertical-scrollable body,
                // sharing the same horizontalScroll state, with scroll OUTSIDE SelectionContainer.
                Column(modifier = Modifier.fillMaxSize()) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .horizontalScroll(hScrollState),
                    ) {
                        Column(modifier = Modifier.width(resolvedTableWidth)) {
                            if (insideSelectionContainer) {
                                HeaderRowContent()
                            } else {
                                SelectionContainer { HeaderRowContent() }
                            }
                            HorizontalDivider(
                                thickness = 0.5.dp,
                                color = tokens.hairlineBorder,
                                modifier = Modifier.fillMaxWidth(),
                            )
                        }
                    }
                    Box(
                        modifier = Modifier
                            .weight(1f)
                            .fillMaxWidth()
                            .horizontalScroll(hScrollState),
                    ) {
                        val lazyBody: @Composable () -> Unit = {
                            LazyColumn(modifier = Modifier.width(resolvedTableWidth)) {
                                itemsIndexed(block.rows) { rowIdx, row ->
                                    BodyRowContent(row)
                                    if (rowIdx < block.rows.lastIndex) {
                                        HorizontalDivider(
                                            thickness = 0.5.dp,
                                            color = tokens.hairlineBorder.copy(alpha = 0.65f),
                                            modifier = Modifier.fillMaxWidth(),
                                        )
                                    }
                                }
                            }
                        }
                        if (insideSelectionContainer) {
                            lazyBody()
                        } else {
                            SelectionContainer { lazyBody() }
                        }
                    }
                }
            } else {
                // Inline table: horizontalScroll OUTSIDE a single SelectionContainer (never 186 per-cell containers)
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(hScrollState),
                ) {
                    val content: @Composable () -> Unit = {
                        Column(modifier = Modifier.width(resolvedTableWidth)) {
                            HeaderRowContent()
                            HorizontalDivider(
                                thickness = 0.5.dp,
                                color = tokens.hairlineBorder,
                                modifier = Modifier.fillMaxWidth(),
                            )
                            BodyRowsContent()
                        }
                    }
                    if (insideSelectionContainer) {
                        content()
                    } else {
                        SelectionContainer { content() }
                    }
                }
            }
        }
    }
}

private fun TableColumnAlign.toTextAlign(): TextAlign = when (this) {
    TableColumnAlign.START -> TextAlign.Start
    TableColumnAlign.CENTER -> TextAlign.Center
    TableColumnAlign.END -> TextAlign.End
}

internal fun estimateTableCellWidthFast(raw: String): Int {
    if (raw.isEmpty()) return 0
    var maxWidth = 0
    var lineWidth = 0
    var i = 0
    val n = raw.length
    while (i < n) {
        val c = raw[i]
        if (c == '\n') {
            if (lineWidth > maxWidth) maxWidth = lineWidth
            lineWidth = 0
            i++
            continue
        }
        if (c == '<') {
            val brEnd = matchHtmlBrTagAt(raw, i)
            if (brEnd > i) {
                if (lineWidth > maxWidth) maxWidth = lineWidth
                lineWidth = 0
                i = brEnd
                continue
            }
            val close = raw.indexOf('>', startIndex = i + 1)
            if (close > i) {
                i = close + 1
                continue
            }
        }
        if (c == '`' || c == '*' || c == '~' || c == '\\') {
            i++
            continue
        }
        if (c == '!' && i + 1 < n && raw[i + 1] == '[') {
            i++
            continue
        }
        if (c == '[') {
            val closeBracket = raw.indexOf(']', startIndex = i + 1)
            if (closeBracket > i + 1 && closeBracket + 1 < n && raw[closeBracket + 1] == '(') {
                val closeParen = raw.indexOf(')', startIndex = closeBracket + 2)
                if (closeParen > closeBracket) {
                    lineWidth += estimateTableCellWidthFast(raw.substring(i + 1, closeBracket))
                    i = closeParen + 1
                    continue
                }
            }
        }
        if (c == '&') {
            val entity = decodeHtmlEntityAt(raw, i)
            if (entity != null) {
                for (ec in entity.first) lineWidth += if (isWideDisplayChar(ec)) 2 else 1
                i = entity.second
                continue
            }
        }
        if (c.isHighSurrogate() && i + 1 < n && raw[i + 1].isLowSurrogate()) {
            lineWidth += 2
            i += 2
            continue
        }
        lineWidth += if (isWideDisplayChar(c)) 2 else 1
        i++
    }
    return maxOf(maxWidth, lineWidth)
}

private fun isWideDisplayChar(c: Char): Boolean {
    val code = c.code
    return code >= 0x2E80 ||
        code in 0x1100..0x115F ||
        code in 0xAC00..0xD7A3 ||
        code in 0xF900..0xFAFF ||
        code in 0xFF00..0xFF60 ||
        code in 0xFFE0..0xFFE6
}

internal const val CODE_LINE_DISPLAY_MAX_CHARS: Int = 1_800
private const val CODE_DEFAULT_FOLD_LINES: Int = 64
private const val CODE_STREAM_TAIL_THRESHOLD_LINES: Int = 240
private const val CODE_CHUNK_LINES: Int = 48
private const val CODE_SHOW_MORE_STEP: Int = 200
private const val CODE_EXPAND_ALL_MAX_INLINE: Int = 480

internal fun clampCodeLineForDisplay(line: String, softWrap: Boolean): String {
    if (line.length <= CODE_LINE_DISPLAY_MAX_CHARS) return line
    return line.take(CODE_LINE_DISPLAY_MAX_CHARS) + " …"
}

@Composable
private fun CodeFooterTextButton(
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    tint: Color? = null,
) {
    val resolvedTint = tint ?: SkeinTheme.colors.activeControlTint
    Box(
        modifier = modifier
            .defaultMinSize(minHeight = 44.dp)
            .clip(RoundedCornerShape(8.dp))
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 8.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = label,
            color = resolvedTint,
            style = MaterialTheme.typography.labelSmall,
            fontWeight = FontWeight.SemiBold,
            maxLines = 1,
            softWrap = false,
        )
    }
}

@Composable
private fun MarkdownCodeBlock(
    block: MarkdownBlock.CodeBlock,
    blockKey: String = "",
    compactMuted: Boolean = false,
    insideSelectionContainer: Boolean = false,
    isStreaming: Boolean = false,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val mdPalette = remember(colors) { markdownPaletteFor(colors) }
    val clipboard = rememberPlatformClipboard()
    val stateKey = blockKey.ifEmpty { block.language + ":" + block.title }
    var copied by remember(stateKey) { mutableStateOf(false) }
    var softWrap by remember(stateKey) { mutableStateOf(false) }
    var fullscreen by remember(stateKey) { mutableStateOf(false) }
    val scrollState = rememberScrollState()
    LaunchedEffect(copied) {
        if (copied) {
            delay(1500L)
            copied = false
        }
    }

    val headerLabel = block.title.ifBlank { block.language }
    val wrapContentDesc = skeinString(SkeinStr.markdown_code_toggle_wrap)
    val copyContentDesc = skeinString(if (copied) SkeinStr.common_copied else SkeinStr.common_copy)
    val openFullDesc = skeinString(SkeinStr.markdown_code_open_full)
    val isDiff = block.language.equals("diff", ignoreCase = true)
    val totalLineCount = block.lines.size
    val totalChars = remember(block.lines) {
        var sum = 0
        for (line in block.lines) sum += line.length
        sum
    }
    val shouldFold = !isStreaming && (totalLineCount > 120 || totalChars > 16_384)
    val streamingTailWindow = isStreaming && totalLineCount > CODE_STREAM_TAIL_THRESHOLD_LINES
    var visibleLineLimit by remember(stateKey, totalLineCount, shouldFold) {
        mutableIntStateOf(
            if (shouldFold || streamingTailWindow) minOf(CODE_DEFAULT_FOLD_LINES, totalLineCount) else totalLineCount,
        )
    }
    val visibleStart = if (streamingTailWindow) (totalLineCount - CODE_DEFAULT_FOLD_LINES).coerceAtLeast(0) else 0
    val effectiveLimit = if (streamingTailWindow) {
        (totalLineCount - visibleStart).coerceAtLeast(0)
    } else {
        visibleLineLimit.coerceIn(0, totalLineCount)
    }
    val visibleDisplayLines = remember(block.lines, visibleStart, effectiveLimit, softWrap) {
        val out = ArrayList<String>(effectiveLimit)
        for (idx in visibleStart until visibleStart + effectiveLimit) {
            out.add(clampCodeLineForDisplay(block.lines[idx], softWrap))
        }
        out
    }
    val highlightedChunks = remember(visibleDisplayLines, block.language, mdPalette, isDiff, isStreaming) {
        if (isDiff) {
            emptyList()
        } else if (isStreaming) {
            visibleDisplayLines.chunked(CODE_CHUNK_LINES).map { chunk ->
                buildAnnotatedString {
                    chunk.forEachIndexed { idx, line ->
                        if (idx > 0) append('\n')
                        append(line)
                    }
                }
            }
        } else {
            val anns = highlightMarkdownCodeLines(visibleDisplayLines, block.language, mdPalette)
            anns.chunked(CODE_CHUNK_LINES).map { chunk ->
                buildAnnotatedString {
                    chunk.forEachIndexed { idx, lineAnn ->
                        if (idx > 0) append('\n')
                        append(lineAnn)
                    }
                }
            }
        }
    }
    val codeTextStyle = if (compactMuted) {
        SkeinChatTypography.thoughtCodeBlock
    } else {
        SkeinChatTypography.codeBlock
    }

    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = RoundedCornerShape(10.dp),
        color = mdPalette.codeBlockBg,
        border = BorderStroke(0.5.dp, mdPalette.codeBlockBorder),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            // Seamless flush header inside the same recessed well
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 12.dp, end = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (headerLabel.isNotEmpty()) {
                    Text(
                        text = headerLabel,
                        color = colors.textMuted,
                        style = SkeinChatTypography.codeBlockHeader,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                } else {
                    Spacer(modifier = Modifier.weight(1f))
                }

                Box(
                    modifier = Modifier
                        .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                        .clip(RoundedCornerShape(8.dp))
                        .semantics { selected = softWrap }
                        .clickable(role = Role.Button) { softWrap = !softWrap },
                    contentAlignment = Alignment.Center,
                ) {
                    Box(
                        modifier = Modifier
                            .size(28.dp)
                            .clip(RoundedCornerShape(6.dp))
                            .background(
                                if (softWrap) {
                                    colors.text.copy(alpha = if (colors.isDark) 0.10f else 0.07f)
                                } else {
                                    Color.Transparent
                                },
                            ),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            imageVector = Icons.AutoMirrored.Outlined.WrapText,
                            contentDescription = wrapContentDesc,
                            tint = if (softWrap) colors.text else colors.textMuted,
                            modifier = Modifier.size(15.dp),
                        )
                    }
                }

                Box(
                    modifier = Modifier
                        .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                        .clip(RoundedCornerShape(8.dp))
                        .clickable(role = Role.Button) {
                            val codeText = block.lines.joinToString("\n")
                            clipboard.copyText("code", codeText)
                            copied = true
                        },
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = if (copied) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                        contentDescription = copyContentDesc,
                        tint = if (copied) colors.badgeSuccess else colors.textMuted,
                        modifier = Modifier.size(15.dp),
                    )
                }

                Box(
                    modifier = Modifier
                        .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                        .clip(RoundedCornerShape(8.dp))
                        .clickable(role = Role.Button) { fullscreen = true },
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = Icons.Outlined.OpenInFull,
                        contentDescription = openFullDesc,
                        tint = colors.textMuted,
                        modifier = Modifier.size(15.dp),
                    )
                }
            }

            HorizontalDivider(
                thickness = 0.5.dp,
                color = mdPalette.codeBlockHeaderDivider,
            )

            // Scroll container sits OUTSIDE SelectionContainer so horizontal scrolling never fights selection
            val scrollWrapperModifier = if (softWrap) {
                Modifier
                    .fillMaxWidth()
                    .padding(vertical = 10.dp)
            } else {
                Modifier
                    .fillMaxWidth()
                    .horizontalScroll(scrollState)
                    .padding(vertical = 10.dp)
            }
            Box(modifier = scrollWrapperModifier) {
                val codeBodyContent: @Composable () -> Unit = {
                    if (isDiff) {
                        Column(
                            modifier = if (softWrap) Modifier.fillMaxWidth() else Modifier,
                        ) {
                            for (lineIdx in visibleStart until visibleStart + effectiveLimit) {
                                val rawLine = block.lines[lineIdx]
                                val codeLine = clampCodeLineForDisplay(rawLine, softWrap)
                                val isAdd = rawLine.startsWith("+") && !rawLine.startsWith("+++")
                                val isDel = rawLine.startsWith("-") && !rawLine.startsWith("---")
                                val isHunk = rawLine.startsWith("@@")
                                val lineColor = when {
                                    isAdd -> colors.badgeAddition
                                    isDel -> colors.badgeDeletion
                                    isHunk -> colors.statusInfo
                                    else -> mdPalette.syntaxText
                                }
                                val lineBg = when {
                                    isAdd -> colors.badgeAddition.copy(alpha = 0.12f)
                                    isDel -> colors.badgeDeletion.copy(alpha = 0.12f)
                                    isHunk -> colors.statusInfo.copy(alpha = 0.08f)
                                    else -> Color.Transparent
                                }
                                Text(
                                    text = codeLine.ifEmpty { " " },
                                    color = lineColor,
                                    style = codeTextStyle,
                                    softWrap = softWrap,
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .background(lineBg)
                                        .padding(horizontal = 12.dp),
                                )
                            }
                        }
                    } else {
                        Column(
                            modifier = if (softWrap) Modifier.fillMaxWidth() else Modifier,
                        ) {
                            highlightedChunks.forEach { chunk ->
                                Text(
                                    text = chunk,
                                    color = mdPalette.syntaxText,
                                    style = codeTextStyle,
                                    softWrap = softWrap,
                                    modifier = (if (softWrap) Modifier.fillMaxWidth() else Modifier)
                                        .padding(horizontal = 12.dp),
                                )
                            }
                        }
                    }
                }
                if (insideSelectionContainer) {
                    codeBodyContent()
                } else {
                    SelectionContainer { codeBodyContent() }
                }
            }

            if (!streamingTailWindow && (shouldFold || visibleLineLimit < totalLineCount)) {
                HorizontalDivider(
                    thickness = 0.5.dp,
                    color = mdPalette.codeBlockHeaderDivider,
                )
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    val shown = visibleLineLimit.coerceIn(0, totalLineCount)
                    val remaining = (totalLineCount - shown).coerceAtLeast(0)
                    if (remaining > 0) {
                        val step = minOf(CODE_SHOW_MORE_STEP, remaining)
                        val nextLimit = shown + step
                        CodeFooterTextButton(
                            label = skeinString(SkeinStr.markdown_code_show_more, step, nextLimit, totalLineCount),
                            onClick = { visibleLineLimit = nextLimit },
                        )
                        CodeFooterTextButton(
                            label = skeinString(SkeinStr.markdown_code_expand_all, totalLineCount),
                            onClick = {
                                if (totalLineCount <= CODE_EXPAND_ALL_MAX_INLINE) {
                                    visibleLineLimit = totalLineCount
                                } else {
                                    fullscreen = true
                                }
                            },
                        )
                    } else if (totalLineCount > CODE_DEFAULT_FOLD_LINES) {
                        CodeFooterTextButton(
                            label = skeinString(SkeinStr.markdown_code_collapse),
                            onClick = { visibleLineLimit = CODE_DEFAULT_FOLD_LINES },
                            tint = colors.textMuted,
                        )
                    }
                }
            }
        }
    }

    if (fullscreen) {
        Dialog(
            onDismissRequest = { fullscreen = false },
            properties = DialogProperties(usePlatformDefaultWidth = false),
        ) {
            Surface(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(12.dp),
                shape = RoundedCornerShape(16.dp),
                color = SkeinTheme.sheetBg,
                border = BorderStroke(0.5.dp, SkeinTheme.tokens.hairlineBorder),
            ) {
                Column(modifier = Modifier.fillMaxSize()) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(start = 14.dp, end = 6.dp, top = 6.dp, bottom = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            text = headerLabel.ifBlank { openFullDesc },
                            color = colors.text,
                            style = MaterialTheme.typography.titleSmall,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f),
                        )
                        Box(
                            modifier = Modifier
                                .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                                .clip(RoundedCornerShape(8.dp))
                                .clickable(role = Role.Button) {
                                    clipboard.copyText("code", block.lines.joinToString("\n"))
                                    copied = true
                                },
                            contentAlignment = Alignment.Center,
                        ) {
                            Icon(
                                imageVector = if (copied) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                                contentDescription = copyContentDesc,
                                tint = if (copied) colors.badgeSuccess else colors.text,
                                modifier = Modifier.size(18.dp),
                            )
                        }
                        Box(
                            modifier = Modifier
                                .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                                .clip(RoundedCornerShape(8.dp))
                                .clickable(role = Role.Button) { fullscreen = false },
                            contentAlignment = Alignment.Center,
                        ) {
                            Icon(
                                imageVector = Icons.Outlined.Close,
                                contentDescription = skeinString(SkeinStr.common_close),
                                tint = colors.text,
                                modifier = Modifier.size(18.dp),
                            )
                        }
                    }
                    HorizontalDivider(thickness = 0.5.dp, color = SkeinTheme.tokens.hairlineBorder)
                    LazyColumn(
                        modifier = Modifier
                            .weight(1f)
                            .fillMaxWidth()
                            .padding(horizontal = 12.dp, vertical = 8.dp),
                    ) {
                        itemsIndexed(block.lines) { _, rawLine ->
                            val displayLine = clampCodeLineForDisplay(rawLine, softWrap = true)
                            val textValue = if (isDiff) {
                                val isAdd = rawLine.startsWith("+") && !rawLine.startsWith("+++")
                                val isDel = rawLine.startsWith("-") && !rawLine.startsWith("---")
                                val isHunk = rawLine.startsWith("@@")
                                val lineColor = when {
                                    isAdd -> colors.badgeAddition
                                    isDel -> colors.badgeDeletion
                                    isHunk -> colors.statusInfo
                                    else -> mdPalette.syntaxText
                                }
                                val lineBg = when {
                                    isAdd -> colors.badgeAddition.copy(alpha = 0.12f)
                                    isDel -> colors.badgeDeletion.copy(alpha = 0.12f)
                                    isHunk -> colors.statusInfo.copy(alpha = 0.08f)
                                    else -> Color.Transparent
                                }
                                val displayText = displayLine.ifEmpty { " " }
                                buildAnnotatedString {
                                    addStyle(SpanStyle(color = lineColor, background = lineBg), 0, displayText.length)
                                    append(displayText)
                                }
                            } else if (isStreaming) {
                                AnnotatedString(displayLine)
                            } else {
                                highlightMarkdownCodeLine(displayLine, block.language, mdPalette)
                            }
                            Text(
                                text = textValue,
                                color = mdPalette.syntaxText,
                                style = codeTextStyle,
                                softWrap = true,
                            )
                        }
                    }
                }
            }
        }
    }
}

// -----------------------------------------------------------------------------
// Lightweight Single-Pass O(N) Syntax Highlighter for Fenced Code Blocks
// -----------------------------------------------------------------------------

private enum class CodeHighlightLang {
    GO,
    KOTLIN,
    SWIFT,
    RUST,
    JS_TS,
    PYTHON,
    JSON,
    SHELL,
    SQL,
    YAML,
    TOML,
    C_LIKE,
}

private fun resolveCodeHighlightLang(language: String): CodeHighlightLang? =
    when (language.trim().lowercase()) {
        "go", "golang" -> CodeHighlightLang.GO
        "kotlin", "kt", "kts" -> CodeHighlightLang.KOTLIN
        "swift" -> CodeHighlightLang.SWIFT
        "rust", "rs" -> CodeHighlightLang.RUST
        "ts", "tsx", "js", "jsx", "mjs", "cjs", "typescript", "javascript" -> CodeHighlightLang.JS_TS
        "py", "python", "python3" -> CodeHighlightLang.PYTHON
        "json", "jsonc" -> CodeHighlightLang.JSON
        "sh", "bash", "zsh", "shell", "fish", "pwsh", "powershell", "ps1" -> CodeHighlightLang.SHELL
        "sql", "postgres", "postgresql", "sqlite", "mysql" -> CodeHighlightLang.SQL
        "yaml", "yml" -> CodeHighlightLang.YAML
        "toml" -> CodeHighlightLang.TOML
        "c", "h", "cpp", "cc", "cxx", "hpp", "c++", "java" -> CodeHighlightLang.C_LIKE
        else -> null
    }

private fun CodeHighlightLang.supportsSlashComments(): Boolean =
    when (this) {
        CodeHighlightLang.GO,
        CodeHighlightLang.KOTLIN,
        CodeHighlightLang.SWIFT,
        CodeHighlightLang.RUST,
        CodeHighlightLang.JS_TS,
        CodeHighlightLang.JSON,
        CodeHighlightLang.C_LIKE,
        -> true
        else -> false
    }

private fun CodeHighlightLang.supportsBlockComments(): Boolean =
    supportsSlashComments() || this == CodeHighlightLang.SQL

private fun CodeHighlightLang.isHashCommentStart(line: String, index: Int): Boolean =
    when (this) {
        CodeHighlightLang.PYTHON,
        CodeHighlightLang.TOML,
        -> true
        CodeHighlightLang.YAML ->
            index == 0 || line[index - 1].isWhitespace()
        CodeHighlightLang.SHELL ->
            index == 0 ||
                line[index - 1].isWhitespace() ||
                line[index - 1] == ';' ||
                line[index - 1] == '|' ||
                line[index - 1] == '&' ||
                line[index - 1] == '('
        else -> false
    }

private fun CodeHighlightLang.supportsBacktickStrings(): Boolean =
    when (this) {
        CodeHighlightLang.GO,
        CodeHighlightLang.JS_TS,
        CodeHighlightLang.SHELL,
        CodeHighlightLang.SQL,
        -> true
        else -> false
    }

private fun CodeHighlightLang.supportsDecorators(): Boolean =
    when (this) {
        CodeHighlightLang.KOTLIN,
        CodeHighlightLang.SWIFT,
        CodeHighlightLang.PYTHON,
        CodeHighlightLang.JS_TS,
        CodeHighlightLang.C_LIKE,
        -> true
        else -> false
    }

private fun CodeHighlightLang.keywords(): Set<String> =
    when (this) {
        CodeHighlightLang.GO -> GO_KEYWORDS
        CodeHighlightLang.KOTLIN -> KOTLIN_KEYWORDS
        CodeHighlightLang.SWIFT -> SWIFT_KEYWORDS
        CodeHighlightLang.RUST -> RUST_KEYWORDS
        CodeHighlightLang.JS_TS -> JS_TS_KEYWORDS
        CodeHighlightLang.PYTHON -> PYTHON_KEYWORDS
        CodeHighlightLang.JSON -> emptySet()
        CodeHighlightLang.SHELL -> SHELL_KEYWORDS
        CodeHighlightLang.SQL -> SQL_KEYWORDS
        CodeHighlightLang.YAML -> emptySet()
        CodeHighlightLang.TOML -> emptySet()
        CodeHighlightLang.C_LIKE -> C_LIKE_KEYWORDS
    }

private fun CodeHighlightLang.primitiveTypes(): Set<String> =
    when (this) {
        CodeHighlightLang.GO -> GO_PRIMITIVE_TYPES
        CodeHighlightLang.KOTLIN -> KOTLIN_PRIMITIVE_TYPES
        CodeHighlightLang.SWIFT -> SWIFT_PRIMITIVE_TYPES
        CodeHighlightLang.RUST -> RUST_PRIMITIVE_TYPES
        CodeHighlightLang.JS_TS -> JS_TS_PRIMITIVE_TYPES
        CodeHighlightLang.PYTHON -> PYTHON_PRIMITIVE_TYPES
        CodeHighlightLang.JSON -> emptySet()
        CodeHighlightLang.SHELL -> emptySet()
        CodeHighlightLang.SQL -> SQL_PRIMITIVE_TYPES
        CodeHighlightLang.YAML -> emptySet()
        CodeHighlightLang.TOML -> emptySet()
        CodeHighlightLang.C_LIKE -> C_LIKE_PRIMITIVE_TYPES
    }

private fun CodeHighlightLang.literals(): Set<String> =
    when (this) {
        CodeHighlightLang.GO -> GO_LITERALS
        CodeHighlightLang.PYTHON -> PYTHON_LITERALS
        CodeHighlightLang.JS_TS -> JS_TS_LITERALS
        CodeHighlightLang.SQL -> SQL_LITERALS
        else -> COMMON_LITERALS
    }

private enum class CodeHighlightState {
    NONE,
    BLOCK_COMMENT,
    TRIPLE_DOUBLE_QUOTE,
    TRIPLE_SINGLE_QUOTE,
    BACKTICK_STRING,
}

private data class HighlightedLineCacheKey(
    val line: String,
    val lang: CodeHighlightLang,
    val palette: SkeinMarkdownPalette,
    val startState: CodeHighlightState,
)

private data class HighlightedLineResult(
    val annotated: AnnotatedString,
    val endState: CodeHighlightState,
)

private const val CODE_LINE_HIGHLIGHT_CACHE_MAX_ENTRIES: Int = 2_048
internal const val CODE_LINE_HIGHLIGHT_CACHE_MAX_LINE_CHARS: Int = 4_096
private val codeLineHighlightCache =
    BoundedLruCache<HighlightedLineCacheKey, HighlightedLineResult>(CODE_LINE_HIGHLIGHT_CACHE_MAX_ENTRIES)


internal fun clearCodeHighlightCache() = codeLineHighlightCache.clear()
internal fun codeHighlightCacheSize(): Int = codeLineHighlightCache.size()

private fun CodeHighlightLang.supportsTripleDoubleQuotes(): Boolean =
    this == CodeHighlightLang.PYTHON ||
        this == CodeHighlightLang.KOTLIN ||
        this == CodeHighlightLang.SWIFT ||
        this == CodeHighlightLang.TOML

private fun CodeHighlightLang.supportsMultilineBacktickStrings(): Boolean =
    this == CodeHighlightLang.GO || this == CodeHighlightLang.JS_TS

internal fun highlightMarkdownCodeLines(
    lines: List<String>,
    language: String,
    palette: SkeinMarkdownPalette,
): List<AnnotatedString> {
    if (lines.isEmpty()) return emptyList()
    val lang = resolveCodeHighlightLang(language) ?: return lines.map { AnnotatedString(it) }
    var state = CodeHighlightState.NONE
    return lines.map { line ->
        val res = highlightMarkdownCodeLineStateful(line, lang, palette, state)
        state = res.endState
        res.annotated
    }
}

internal fun highlightMarkdownCodeLine(
    line: String,
    language: String,
    palette: SkeinMarkdownPalette,
): AnnotatedString {
    if (line.isEmpty()) return AnnotatedString("")
    val lang = resolveCodeHighlightLang(language) ?: return AnnotatedString(line)
    return highlightMarkdownCodeLineStateful(line, lang, palette, CodeHighlightState.NONE).annotated
}

private fun highlightMarkdownCodeLineStateful(
    line: String,
    lang: CodeHighlightLang,
    palette: SkeinMarkdownPalette,
    startState: CodeHighlightState,
): HighlightedLineResult {
    if (line.isEmpty()) return HighlightedLineResult(AnnotatedString(""), startState)
    val cacheKey = if (line.length <= CODE_LINE_HIGHLIGHT_CACHE_MAX_LINE_CHARS) {
        HighlightedLineCacheKey(line, lang, palette, startState)
    } else {
        null
    }
    if (cacheKey != null) {
        codeLineHighlightCache.get(cacheKey)?.let { return it }
    }

    // Keep comments upright (parity with desktop: crisp CJK comments with zero synthetic oblique slant).
    val commentStyle = SpanStyle(color = palette.syntaxComment)
    val stringStyle = SpanStyle(color = palette.syntaxString)
    val keywordStyle = SpanStyle(color = palette.syntaxKeyword)
    val numberStyle = SpanStyle(color = palette.syntaxNumber)
    val typeStyle = SpanStyle(color = palette.syntaxType)
    val functionStyle = SpanStyle(color = palette.syntaxFunction)

    val keywords = lang.keywords()
    val primitiveTypes = lang.primitiveTypes()
    val literals = lang.literals()
    val n = line.length
    var state = startState

    val annotated = buildAnnotatedString {
        var i = 0

        // Continue any active multi-line state from previous line
        when (state) {
            CodeHighlightState.BLOCK_COMMENT -> {
                val closeIdx = line.indexOf("*/")
                if (closeIdx < 0) {
                    withStyle(commentStyle) { append(line) }
                    i = n
                } else {
                    withStyle(commentStyle) { append(line, 0, closeIdx + 2) }
                    i = closeIdx + 2
                    state = CodeHighlightState.NONE
                }
            }
            CodeHighlightState.TRIPLE_DOUBLE_QUOTE -> {
                val closeIdx = findTripleQuoteClose(line, 0, '"')
                if (closeIdx < 0) {
                    withStyle(stringStyle) { append(line) }
                    i = n
                } else {
                    withStyle(stringStyle) { append(line, 0, closeIdx + 3) }
                    i = closeIdx + 3
                    state = CodeHighlightState.NONE
                }
            }
            CodeHighlightState.TRIPLE_SINGLE_QUOTE -> {
                val closeIdx = findTripleQuoteClose(line, 0, '\'')
                if (closeIdx < 0) {
                    withStyle(stringStyle) { append(line) }
                    i = n
                } else {
                    withStyle(stringStyle) { append(line, 0, closeIdx + 3) }
                    i = closeIdx + 3
                    state = CodeHighlightState.NONE
                }
            }
            CodeHighlightState.BACKTICK_STRING -> {
                val supportsEscape = lang == CodeHighlightLang.JS_TS
                val (endIdx, closed) = scanBacktickStringClosing(line, 0, supportsEscape)
                withStyle(stringStyle) { append(line, 0, endIdx) }
                i = endIdx
                if (closed) state = CodeHighlightState.NONE
            }
            CodeHighlightState.NONE -> Unit
        }

        while (i < n) {
            val ch = line[i]

            // 1. Line comments
            if (ch == '/' && i + 1 < n && line[i + 1] == '/' && lang.supportsSlashComments()) {
                withStyle(commentStyle) { append(line, i, n) }
                break
            }
            if (ch == '-' && i + 1 < n && line[i + 1] == '-' && lang == CodeHighlightLang.SQL) {
                withStyle(commentStyle) { append(line, i, n) }
                break
            }
            if (ch == '#' && lang.isHashCommentStart(line, i)) {
                withStyle(commentStyle) { append(line, i, n) }
                break
            }

            // 2. Block comments /* ... */ (supports multi-line state)
            if (ch == '/' && i + 1 < n && line[i + 1] == '*' && lang.supportsBlockComments()) {
                val closeIdx = line.indexOf("*/", startIndex = i + 2)
                if (closeIdx < 0) {
                    withStyle(commentStyle) { append(line, i, n) }
                    state = CodeHighlightState.BLOCK_COMMENT
                    break
                } else {
                    withStyle(commentStyle) { append(line, i, closeIdx + 2) }
                    i = closeIdx + 2
                    continue
                }
            }

            // 3. Double-quoted strings (including multi-line triple-quoted literals and JSON keys)
            if (ch == '"') {
                if (lang.supportsTripleDoubleQuotes() && i + 2 < n && line[i + 1] == '"' && line[i + 2] == '"') {
                    val closeIdx = findTripleQuoteClose(line, i + 3, '"')
                    if (closeIdx < 0) {
                        withStyle(stringStyle) { append(line, i, n) }
                        state = CodeHighlightState.TRIPLE_DOUBLE_QUOTE
                        break
                    } else {
                        withStyle(stringStyle) { append(line, i, closeIdx + 3) }
                        i = closeIdx + 3
                        continue
                    }
                }
                val end = scanDoubleQuotedString(line, i, lang)
                val style = if (lang == CodeHighlightLang.JSON && isFollowedByColon(line, end)) {
                    functionStyle
                } else {
                    stringStyle
                }
                withStyle(style) { append(line, i, end) }
                i = end
                continue
            }

            // 4. Single-quoted strings / char literals (including multi-line Python triple single-quoted strings)
            if (ch == '\'' && lang != CodeHighlightLang.JSON) {
                if (lang == CodeHighlightLang.PYTHON && i + 2 < n && line[i + 1] == '\'' && line[i + 2] == '\'') {
                    val closeIdx = findTripleQuoteClose(line, i + 3, '\'')
                    if (closeIdx < 0) {
                        withStyle(stringStyle) { append(line, i, n) }
                        state = CodeHighlightState.TRIPLE_SINGLE_QUOTE
                        break
                    } else {
                        withStyle(stringStyle) { append(line, i, closeIdx + 3) }
                        i = closeIdx + 3
                        continue
                    }
                }
                val end = scanSingleQuotedString(line, i, lang)
                if (end > i) {
                    withStyle(stringStyle) { append(line, i, end) }
                    i = end
                    continue
                }
            }

            // 5. Backtick strings / template literals (multi-line for Go & JS/TS)
            if (ch == '`' && lang.supportsBacktickStrings()) {
                val supportsEscape = lang == CodeHighlightLang.JS_TS || lang == CodeHighlightLang.SHELL
                val (endIdx, closed) = scanBacktickStringClosing(line, i + 1, supportsEscape)
                withStyle(stringStyle) { append(line, i, endIdx) }
                i = endIdx
                if (!closed && lang.supportsMultilineBacktickStrings()) {
                    state = CodeHighlightState.BACKTICK_STRING
                    break
                }
                continue
            }

            // 6. Numeric literals
            if (ch in '0'..'9') {
                val end = scanNumericLiteral(line, i)
                withStyle(numberStyle) { append(line, i, end) }
                i = end
                continue
            }

            // 7. Annotations / decorators (@Composable, @dataclass, @MainActor)
            if (ch == '@' && i + 1 < n && isCodeIdentStart(line[i + 1]) && lang.supportsDecorators()) {
                var end = i + 2
                while (end < n && isCodeIdentPart(line[end])) end++
                withStyle(typeStyle) { append(line, i, end) }
                i = end
                continue
            }

            // 8. Identifiers (keywords, booleans/null, primitive types, YAML/TOML keys, calls, PascalCase types)
            if (isCodeIdentStart(ch)) {
                var end = i + 1
                while (end < n && isCodeIdentPart(line[end])) end++
                val word = line.substring(i, end)

                if ((lang == CodeHighlightLang.YAML || lang == CodeHighlightLang.TOML) &&
                    isConfigKeyToken(line, i, end, lang)
                ) {
                    withStyle(keywordStyle) { append(line, i, end) }
                    i = end
                    continue
                }

                val lookup = if (lang == CodeHighlightLang.SQL) word.lowercase() else word
                val style = when {
                    lookup in keywords -> keywordStyle
                    lookup in literals -> numberStyle
                    lookup in primitiveTypes -> typeStyle
                    isFollowedByOpenParen(line, end) -> functionStyle
                    isPascalCaseTypeIdent(word) -> typeStyle
                    else -> null
                }
                if (style != null) {
                    withStyle(style) { append(line, i, end) }
                } else {
                    append(line, i, end)
                }
                i = end
                continue
            }

            append(ch)
            i++
        }
    }

    val result = HighlightedLineResult(annotated, state)
    if (cacheKey != null) {
        codeLineHighlightCache.put(cacheKey, result)
    }
    return result
}

private fun findTripleQuoteClose(line: String, fromIndex: Int, quote: Char): Int {
    val n = line.length
    var j = fromIndex
    while (j < n) {
        if (line[j] == '\\' && j + 1 < n) {
            j += 2
            continue
        }
        if (j + 2 < n && line[j] == quote && line[j + 1] == quote && line[j + 2] == quote) {
            return j
        }
        j++
    }
    return -1
}

private fun scanBacktickStringClosing(line: String, start: Int, supportsEscape: Boolean): Pair<Int, Boolean> {
    val n = line.length
    var j = start
    while (j < n) {
        val c = line[j]
        if (supportsEscape && c == '\\' && j + 1 < n) {
            j += 2
            continue
        }
        if (c == '`') return (j + 1) to true
        j++
    }
    return n to false
}

private fun scanDoubleQuotedString(line: String, start: Int, lang: CodeHighlightLang): Int {
    val n = line.length
    val supportsTriple = lang == CodeHighlightLang.PYTHON ||
        lang == CodeHighlightLang.KOTLIN ||
        lang == CodeHighlightLang.SWIFT ||
        lang == CodeHighlightLang.TOML
    if (supportsTriple && start + 2 < n && line[start + 1] == '"' && line[start + 2] == '"') {
        var j = start + 3
        while (j < n) {
            if (line[j] == '\\' && j + 1 < n) {
                j += 2
                continue
            }
            if (j + 2 < n && line[j] == '"' && line[j + 1] == '"' && line[j + 2] == '"') {
                return j + 3
            }
            j++
        }
        return n
    }
    var j = start + 1
    while (j < n) {
        val c = line[j]
        if (c == '\\' && j + 1 < n) {
            j += 2
            continue
        }
        if (c == '"') return j + 1
        j++
    }
    return n
}

private fun scanSingleQuotedString(line: String, start: Int, lang: CodeHighlightLang): Int {
    val n = line.length
    if (lang == CodeHighlightLang.RUST) {
        // Distinguish Rust char literals ('a', '\n', '\x7f') from lifetimes ('a, 'static).
        if (start + 2 < n && line[start + 1] != '\\' && line[start + 1] != '\'' && line[start + 2] == '\'') {
            return start + 3
        }
        if (start + 3 < n && line[start + 1] == '\\') {
            var j = start + 2
            val limit = minOf(n, start + 12)
            while (j < limit) {
                if (line[j] == '\'') return j + 1
                if (line[j].isWhitespace()) break
                j++
            }
        }
        return -1
    }
    if (lang == CodeHighlightLang.PYTHON && start + 2 < n && line[start + 1] == '\'' && line[start + 2] == '\'') {
        var j = start + 3
        while (j < n) {
            if (line[j] == '\\' && j + 1 < n) {
                j += 2
                continue
            }
            if (j + 2 < n && line[j] == '\'' && line[j + 1] == '\'' && line[j + 2] == '\'') {
                return j + 3
            }
            j++
        }
        return n
    }
    val supportsBackslash = lang != CodeHighlightLang.SQL && lang != CodeHighlightLang.TOML
    var j = start + 1
    while (j < n) {
        val c = line[j]
        if (supportsBackslash && c == '\\' && j + 1 < n) {
            j += 2
            continue
        }
        if (c == '\'') {
            if (lang == CodeHighlightLang.SQL && j + 1 < n && line[j + 1] == '\'') {
                j += 2
                continue
            }
            return j + 1
        }
        j++
    }
    return n
}

private fun scanBacktickString(line: String, start: Int, supportsEscape: Boolean): Int {
    val n = line.length
    var j = start + 1
    while (j < n) {
        val c = line[j]
        if (supportsEscape && c == '\\' && j + 1 < n) {
            j += 2
            continue
        }
        if (c == '`') return j + 1
        j++
    }
    return n
}

private fun scanNumericLiteral(line: String, start: Int): Int {
    val n = line.length
    var j = start
    if (line[j] == '0' && j + 1 < n) {
        when (line[j + 1]) {
            'x', 'X' -> {
                j += 2
                while (j < n && (line[j] in '0'..'9' || line[j] in 'a'..'f' || line[j] in 'A'..'F' || line[j] == '_')) j++
                return consumeNumericSuffix(line, j)
            }
            'b', 'B' -> {
                j += 2
                while (j < n && (line[j] == '0' || line[j] == '1' || line[j] == '_')) j++
                return consumeNumericSuffix(line, j)
            }
            'o', 'O' -> {
                j += 2
                while (j < n && (line[j] in '0'..'7' || line[j] == '_')) j++
                return consumeNumericSuffix(line, j)
            }
        }
    }
    while (j < n && (line[j] in '0'..'9' || line[j] == '_')) j++
    if (j + 1 < n && line[j] == '.' && line[j + 1] in '0'..'9') {
        j++
        while (j < n && (line[j] in '0'..'9' || line[j] == '_')) j++
    }
    if (j < n && (line[j] == 'e' || line[j] == 'E')) {
        var expIdx = j + 1
        if (expIdx < n && (line[expIdx] == '+' || line[expIdx] == '-')) expIdx++
        if (expIdx < n && line[expIdx] in '0'..'9') {
            j = expIdx + 1
            while (j < n && (line[j] in '0'..'9' || line[j] == '_')) j++
        }
    }
    return consumeNumericSuffix(line, j)
}

private fun consumeNumericSuffix(line: String, index: Int): Int {
    val n = line.length
    var j = index
    while (j < n && line[j] in NUMERIC_SUFFIX_CHARS) j++
    return j
}

private fun isFollowedByOpenParen(line: String, index: Int): Boolean {
    var j = index
    while (j < line.length && (line[j] == ' ' || line[j] == '\t')) j++
    return j < line.length && line[j] == '('
}

private fun isFollowedByColon(line: String, index: Int): Boolean {
    var j = index
    while (j < line.length && (line[j] == ' ' || line[j] == '\t')) j++
    return j < line.length && line[j] == ':'
}

private fun isConfigKeyToken(line: String, start: Int, end: Int, lang: CodeHighlightLang): Boolean {
    var p = 0
    while (p < start && (line[p] == ' ' || line[p] == '\t')) p++
    if (lang == CodeHighlightLang.YAML && p + 1 < start && line[p] == '-' && line[p + 1] == ' ') {
        p += 2
        while (p < start && (line[p] == ' ' || line[p] == '\t')) p++
    }
    if (p != start) return false
    var j = end
    while (j < line.length && (line[j] == '-' || line[j] == '.' || isCodeIdentPart(line[j]))) j++
    while (j < line.length && (line[j] == ' ' || line[j] == '\t')) j++
    return j < line.length && when (lang) {
        CodeHighlightLang.YAML -> line[j] == ':'
        CodeHighlightLang.TOML -> line[j] == '='
        else -> false
    }
}

private fun isCodeIdentStart(c: Char): Boolean =
    c in 'a'..'z' || c in 'A'..'Z' || c == '_'

private fun isCodeIdentPart(c: Char): Boolean =
    c in 'a'..'z' || c in 'A'..'Z' || c in '0'..'9' || c == '_'

private fun isPascalCaseTypeIdent(word: String): Boolean {
    if (word.length < 2 || word[0] !in 'A'..'Z') return false
    for (idx in 1 until word.length) {
        if (word[idx] in 'a'..'z') return true
    }
    return false
}

private val NUMERIC_SUFFIX_CHARS = setOf('u', 'U', 'l', 'L', 'f', 'F', 'd', 'D')
private val COMMON_LITERALS = setOf("true", "false", "null", "nil")
private val GO_LITERALS = setOf("true", "false", "nil", "iota")
private val PYTHON_LITERALS = setOf("True", "False", "None")
private val JS_TS_LITERALS = setOf("true", "false", "null", "undefined", "NaN", "Infinity")
private val SQL_LITERALS = setOf("true", "false", "null")

private val GO_KEYWORDS = setOf(
    "break", "case", "chan", "const", "continue", "default", "defer", "else", "fallthrough",
    "for", "func", "go", "goto", "if", "import", "interface", "map", "package", "range",
    "return", "select", "struct", "switch", "type", "var",
)
private val GO_PRIMITIVE_TYPES = setOf(
    "any", "bool", "byte", "comparable", "complex64", "complex128", "error", "float32", "float64",
    "int", "int8", "int16", "int32", "int64", "rune", "string", "uint", "uint8", "uint16",
    "uint32", "uint64", "uintptr",
)

private val KOTLIN_KEYWORDS = setOf(
    "abstract", "actual", "annotation", "as", "break", "by", "catch", "class", "companion",
    "const", "constructor", "continue", "crossinline", "data", "do", "else", "enum", "expect",
    "external", "final", "finally", "for", "fun", "get", "if", "import", "in", "infix", "init",
    "inline", "inner", "interface", "internal", "is", "lateinit", "noinline", "object", "open",
    "operator", "out", "override", "package", "private", "protected", "public", "reified",
    "return", "sealed", "set", "super", "suspend", "tailrec", "this", "throw", "try", "typealias",
    "val", "var", "vararg", "when", "where", "while",
)
private val KOTLIN_PRIMITIVE_TYPES = setOf(
    "Any", "Boolean", "Byte", "Char", "Double", "Float", "Int", "Long", "Nothing", "Short", "String", "Unit",
)

private val SWIFT_KEYWORDS = setOf(
    "actor", "as", "associatedtype", "async", "await", "break", "case", "catch", "class",
    "continue", "default", "defer", "deinit", "do", "else", "enum", "extension", "fallthrough",
    "fileprivate", "for", "func", "guard", "if", "import", "in", "init", "inout", "internal",
    "is", "let", "mutating", "nonisolated", "open", "operator", "override", "private", "protocol",
    "public", "repeat", "rethrows", "return", "self", "Self", "some", "static", "struct",
    "subscript", "super", "switch", "throw", "throws", "try", "typealias", "var", "where", "while",
)
private val SWIFT_PRIMITIVE_TYPES = setOf(
    "Any", "Bool", "Double", "Float", "Int", "Int32", "Int64", "String", "UInt", "Void",
)

private val RUST_KEYWORDS = setOf(
    "as", "async", "await", "break", "const", "continue", "crate", "dyn", "else", "enum",
    "extern", "fn", "for", "if", "impl", "in", "let", "loop", "match", "mod", "move", "mut",
    "pub", "ref", "return", "self", "static", "struct", "super", "trait", "type", "unsafe",
    "use", "where", "while",
)
private val RUST_PRIMITIVE_TYPES = setOf(
    "bool", "char", "f32", "f64", "i8", "i16", "i32", "i64", "i128", "isize", "Self", "str",
    "u8", "u16", "u32", "u64", "u128", "usize",
)

private val JS_TS_KEYWORDS = setOf(
    "abstract", "as", "async", "await", "break", "case", "catch", "class", "const", "continue",
    "debugger", "declare", "default", "delete", "do", "else", "enum", "export", "extends",
    "finally", "for", "from", "function", "get", "if", "implements", "import", "in", "instanceof",
    "interface", "keyof", "let", "module", "namespace", "new", "of", "override", "package",
    "private", "protected", "public", "readonly", "return", "satisfies", "set", "static", "super",
    "switch", "this", "throw", "try", "type", "typeof", "var", "void", "while", "with", "yield",
)
private val JS_TS_PRIMITIVE_TYPES = setOf(
    "any", "bigint", "boolean", "never", "number", "object", "string", "symbol", "unknown", "void",
)

private val PYTHON_KEYWORDS = setOf(
    "and", "as", "assert", "async", "await", "break", "case", "class", "continue", "def", "del",
    "elif", "else", "except", "finally", "for", "from", "global", "if", "import", "in", "is",
    "lambda", "match", "nonlocal", "not", "or", "pass", "raise", "return", "try", "while",
    "with", "yield",
)
private val PYTHON_PRIMITIVE_TYPES = setOf(
    "bool", "bytes", "complex", "dict", "float", "frozenset", "int", "list", "object", "set",
    "str", "tuple",
)

private val SHELL_KEYWORDS = setOf(
    "break", "case", "continue", "do", "done", "elif", "else", "esac", "export", "fi", "for",
    "foreach", "function", "if", "in", "local", "param", "readonly", "return", "select", "set",
    "shift", "then", "trap", "unset", "until", "while",
)

private val SQL_KEYWORDS = setOf(
    "add", "all", "alter", "and", "as", "asc", "between", "by", "case", "check", "constraint",
    "create", "cross", "default", "delete", "desc", "distinct", "drop", "else", "end", "exists",
    "foreign", "from", "full", "group", "having", "in", "index", "inner", "insert", "into", "is",
    "join", "key", "left", "like", "limit", "not", "offset", "on", "or", "order", "outer",
    "primary", "references", "returning", "right", "select", "set", "table", "then", "union",
    "unique", "update", "values", "view", "when", "where", "with",
)
private val SQL_PRIMITIVE_TYPES = setOf(
    "bigint", "blob", "bool", "boolean", "bytea", "char", "date", "decimal", "double", "float",
    "int", "integer", "json", "jsonb", "numeric", "real", "serial", "smallint", "text",
    "timestamp", "timestamptz", "uuid", "varchar",
)

private val C_LIKE_KEYWORDS = setOf(
    "abstract", "alignas", "auto", "break", "case", "catch", "class", "const", "constexpr",
    "continue", "default", "delete", "do", "else", "enum", "explicit", "export", "extends",
    "extern", "final", "finally", "for", "friend", "goto", "if", "implements", "import", "inline",
    "instanceof", "interface", "mutable", "namespace", "native", "new", "noexcept", "nullptr",
    "operator", "override", "package", "private", "protected", "public", "record", "return",
    "sealed", "sizeof", "static", "struct", "super", "switch", "synchronized", "template", "this",
    "throw", "throws", "try", "typedef", "typename", "union", "using", "virtual", "volatile",
    "while",
)
private val C_LIKE_PRIMITIVE_TYPES = setOf(
    "bool", "boolean", "byte", "char", "double", "float", "int", "int8_t", "int16_t", "int32_t",
    "int64_t", "long", "short", "signed", "size_t", "uint8_t", "uint16_t", "uint32_t", "uint64_t",
    "unsigned", "void",
)

// -----------------------------------------------------------------------------
// Recursive Inline Markdown Parser (Links, File Refs, Code, Bold/Italic/Strike)
// -----------------------------------------------------------------------------

private data class CachedInlineLink(
    val start: Int,
    val end: Int,
    val tag: String,
    val target: MarkdownLinkTarget,
    val styles: TextLinkStyles,
)

private data class CachedLinkedInline(
    val baseAnnotated: AnnotatedString,
    val links: List<CachedInlineLink>,
)

private data class InlineStyleEnv(
    val colors: SkeinColors,
    val mdPalette: SkeinMarkdownPalette,
    val linkContext: MarkdownLinkContext,
    val baseTextColor: Color,
    val inlineCodeFontSize: TextUnit,
    val isMutedThought: Boolean,
    val linkRefs: Map<String, String> = emptyMap(),
    val collectedLinks: MutableList<CachedInlineLink> = ArrayList(2),
    val scanBudget: InlineScanBudget = InlineScanBudget(MAX_INLINE_SCAN_BUDGET_CHARS),
)

/**
 * Per-`buildInlineMarkdownAnnotated`-invocation character-inspection budget shared across all
 * delimiter/backtick/link lookahead scans (including recursive inline spans).
 *
 * Streaming paragraphs re-parse every ~50ms with `bypassCache = true` on the main thread. Without
 * a shared budget, many unclosed `*`, `_`, `` ` ``, `[` or `$` runs each scan to the end of a long
 * paragraph (O(n^2) per token update), freezing main-thread draw/scroll/IME animations. Once the
 * budget is exhausted, lookahead scanners return not-found in O(1) so the parser falls back to its
 * literal-text path and advances monotonically, preserving exact output text and O(n) total work.
 */
internal class InlineScanBudget(initialChars: Int) {
    var remaining: Int = initialChars
        private set

    fun consumeOne(): Boolean {
        if (remaining <= 0) return false
        remaining--
        return true
    }
}

private data class ParsedLinkSyntax(
    val label: String,
    val dest: String,
    val nextIndex: Int,
)

private data class InlineLinkContextKey(
    val contextKeyHash: Long,
)

private fun inlineLinkContextKeyOf(context: MarkdownLinkContext): InlineLinkContextKey =
    InlineLinkContextKey(context.lookupIndex.contextKeyHash)

private data class InlineMarkdownCacheKey(
    val input: String,
    val colors: SkeinColors,
    val linkContextKey: InlineLinkContextKey,
    val baseTextColor: Color,
    val inlineCodeFontSize: TextUnit,
    val isMutedThought: Boolean,
    val linkRefs: Map<String, String>,
)

internal const val INLINE_PLAIN_CACHE_MAX_ENTRIES: Int = 1_024
internal const val INLINE_LINKED_CACHE_MAX_ENTRIES: Int = 256
internal const val INLINE_MARKDOWN_CACHE_MAX_INPUT_CHARS: Int = 524_288
internal const val MAX_INLINE_SCAN_BUDGET_CHARS: Int = 131_072
private const val INLINE_MARKDOWN_CACHE_MAX_TOTAL_CHARS: Long = 2_097_152L

private val inlinePlainMarkdownCache = BoundedLruCache<InlineMarkdownCacheKey, AnnotatedString>(
    maxEntries = INLINE_PLAIN_CACHE_MAX_ENTRIES,
    maxTotalWeight = INLINE_MARKDOWN_CACHE_MAX_TOTAL_CHARS,
    weightOf = { key, _ -> key.input.length },
)
private val inlineLinkedMarkdownCache = BoundedLruCache<InlineMarkdownCacheKey, CachedLinkedInline>(
    maxEntries = INLINE_LINKED_CACHE_MAX_ENTRIES,
    maxTotalWeight = INLINE_MARKDOWN_CACHE_MAX_TOTAL_CHARS,
    weightOf = { key, _ -> key.input.length },
)

internal fun inlineMarkdownCacheSize(): Int =
    inlinePlainMarkdownCache.size() + inlineLinkedMarkdownCache.size()

internal fun clearInlineMarkdownCache() {
    inlinePlainMarkdownCache.clear()
    inlineLinkedMarkdownCache.clear()
}

private fun materializeLinkedAnnotated(
    cached: CachedLinkedInline,
    onLinkClick: (MarkdownLinkTarget) -> Unit,
): AnnotatedString = buildAnnotatedString {
    append(cached.baseAnnotated)
    for (link in cached.links) {
        addLink(
            LinkAnnotation.Clickable(
                tag = link.tag,
                styles = link.styles,
                linkInteractionListener = { onLinkClick(link.target) },
            ),
            link.start,
            link.end,
        )
    }
}

internal fun buildInlineMarkdownAnnotated(
    input: String,
    colors: SkeinColors,
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
    onLinkClick: (MarkdownLinkTarget) -> Unit = {},
    baseTextColor: Color = colors.text,
    inlineCodeFontSize: TextUnit = SkeinChatTypography.inlineCodeSize,
    isMutedThought: Boolean = (baseTextColor != colors.text && inlineCodeFontSize != SkeinChatTypography.inlineCodeSize),
    linkRefs: Map<String, String> = emptyMap(),
    bypassCache: Boolean = false,
): AnnotatedString {
    if (input.isEmpty()) return AnnotatedString("")
    val allowCache = !bypassCache &&
        input.length <= INLINE_MARKDOWN_CACHE_MAX_INPUT_CHARS &&
        linkRefs.size <= 64
    val baseKey = if (allowCache) {
        InlineMarkdownCacheKey(
            input = input,
            colors = colors,
            linkContextKey = inlineLinkContextKeyOf(linkContext),
            baseTextColor = baseTextColor,
            inlineCodeFontSize = inlineCodeFontSize,
            isMutedThought = isMutedThought,
            linkRefs = linkRefs,
        )
    } else {
        null
    }
    if (baseKey != null) {
        inlinePlainMarkdownCache.get(baseKey)?.let { return it }
        inlineLinkedMarkdownCache.get(baseKey)?.let { cached ->
            return materializeLinkedAnnotated(cached, onLinkClick)
        }
    }

    val collectedLinks = ArrayList<CachedInlineLink>(2)
    val baseAnnotated = buildAnnotatedString {
        val env = InlineStyleEnv(
            colors = colors,
            mdPalette = markdownPaletteFor(colors),
            linkContext = linkContext,
            baseTextColor = baseTextColor,
            inlineCodeFontSize = inlineCodeFontSize,
            isMutedThought = isMutedThought,
            linkRefs = linkRefs,
            collectedLinks = collectedLinks,
        )
        appendInlineMarkdown(input = input, env = env, insideLink = false, depth = 0)
    }
    if (collectedLinks.isEmpty()) {
        if (baseKey != null) {
            inlinePlainMarkdownCache.put(baseKey, baseAnnotated)
        }
        return baseAnnotated
    }
    val cachedLinked = CachedLinkedInline(
        baseAnnotated = baseAnnotated,
        links = collectedLinks.toList(),
    )
    if (baseKey != null) {
        inlineLinkedMarkdownCache.put(baseKey, cachedLinked)
    }
    return materializeLinkedAnnotated(cachedLinked, onLinkClick)
}

private fun AnnotatedString.Builder.appendInlineMarkdown(
    input: String,
    env: InlineStyleEnv,
    insideLink: Boolean,
    depth: Int,
) {
    if (input.isEmpty()) return
    if (depth > 8) {
        append(input)
        return
    }

    val linkStyles = TextLinkStyles(
        style = SpanStyle(
            color = env.mdPalette.linkFg,
            fontWeight = FontWeight.Medium,
            textDecoration = TextDecoration.Underline,
        ),
        pressedStyle = SpanStyle(
            color = env.mdPalette.linkPressedFg,
            fontWeight = FontWeight.Medium,
            textDecoration = TextDecoration.Underline,
            background = env.colors.accent.copy(alpha = if (env.colors.isDark) 0.22f else 0.14f),
        ),
    )

    var i = 0
    while (i < input.length) {
        val ch = input[i]

        // 1. Backslash escape (all 32 CommonMark ASCII punctuation chars)
        if (ch == '\\' && i + 1 < input.length && input[i + 1] in ESCAPABLE_MARKDOWN_CHARS) {
            append(input[i + 1])
            i += 2
            continue
        }

        // 2. Single or multi-backtick inline code span
        if (ch == '`') {
            var tickCount = 0
            while (i + tickCount < input.length && input[i + tickCount] == '`') tickCount++
            val closeStart = findClosingBackticks(input, fromIndex = i + tickCount, tickCount = tickCount, budget = env.scanBudget)
            if (closeStart >= 0) {
                val rawCode = input.substring(i + tickCount, closeStart).replace('\n', ' ')
                val code = if (
                    rawCode.length >= 2 &&
                    rawCode.startsWith(' ') &&
                    rawCode.endsWith(' ') &&
                    rawCode.any { it != ' ' }
                ) {
                    rawCode.substring(1, rawCode.length - 1)
                } else {
                    rawCode
                }
                val fileRef = if (!insideLink) resolveInlineCodeFileLink(code, env.linkContext) else null
                if (fileRef != null) {
                    val codeLinkStyles = TextLinkStyles(
                        style = SpanStyle(
                            fontFamily = FontFamily.Monospace,
                            fontSize = env.inlineCodeFontSize,
                            color = env.mdPalette.linkFg,
                            fontWeight = FontWeight.Medium,
                            textDecoration = TextDecoration.Underline,
                            background = env.colors.accent.copy(alpha = if (env.colors.isDark) 0.14f else 0.08f),
                        ),
                        pressedStyle = SpanStyle(
                            fontFamily = FontFamily.Monospace,
                            fontSize = env.inlineCodeFontSize,
                            color = env.mdPalette.linkPressedFg,
                            fontWeight = FontWeight.Medium,
                            textDecoration = TextDecoration.Underline,
                            background = env.colors.accent.copy(alpha = if (env.colors.isDark) 0.24f else 0.16f),
                        ),
                    )
                    val linkStart = length
                    append(code)
                    val linkEnd = length
                    if (linkEnd > linkStart) {
                        env.collectedLinks.add(
                            CachedInlineLink(
                                start = linkStart,
                                end = linkEnd,
                                tag = "file:${fileRef.copyTarget}",
                                target = MarkdownLinkTarget.FileLink(fileRef),
                                styles = codeLinkStyles,
                            ),
                        )
                    }
                } else {
                    val codeColor = when {
                        insideLink -> env.colors.accent
                        !env.isMutedThought -> env.mdPalette.inlineCodeFg
                        else -> env.baseTextColor
                    }
                    val codeBg = when {
                        insideLink -> env.colors.accent.copy(alpha = if (env.colors.isDark) 0.14f else 0.09f)
                        !env.isMutedThought -> env.mdPalette.inlineCodeBg
                        else -> env.colors.accent.copy(alpha = if (env.colors.isDark) 0.08f else 0.06f)
                    }
                    withStyle(
                        SpanStyle(
                            fontFamily = FontFamily.Monospace,
                            fontSize = env.inlineCodeFontSize,
                            color = codeColor,
                            background = codeBg,
                        ),
                    ) {
                        append(code)
                    }
                }
                i = closeStart + tickCount
                continue
            }
            repeat(tickCount) { append('`') }
            i += tickCount
            continue
        }

        // 2b. Display-style inline math $$ ... $$ (may span lines and have content on open/close lines)
        if (ch == '$' && i + 1 < input.length && input[i + 1] == '$') {
            var closeDouble = -1
            var scan = i + 2
            while (scan + 1 < input.length) {
                if (input[scan] == '\\' && scan + 1 < input.length) {
                    scan += 2
                    continue
                }
                if (input[scan] == '$' && input[scan + 1] == '$') {
                    closeDouble = scan
                    break
                }
                scan++
            }
            if (closeDouble > i + 2) {
                val mathExpr = input.substring(i + 2, closeDouble).trim()
                if (mathExpr.isNotEmpty()) {
                    withStyle(
                        SpanStyle(
                            fontFamily = FontFamily.Monospace,
                            fontSize = env.inlineCodeFontSize,
                            color = if (env.isMutedThought) env.baseTextColor else env.mdPalette.inlineCodeFg,
                            background = if (env.isMutedThought) {
                                env.colors.accent.copy(alpha = if (env.colors.isDark) 0.08f else 0.06f)
                            } else {
                                env.mdPalette.inlineCodeBg
                            },
                        ),
                    ) {
                        append(mathExpr.replace('\n', ' '))
                    }
                    i = closeDouble + 2
                    continue
                }
            }
        }

        // 2b2. Inline math span $...$ (protected from emphasis/escape corruption; ignores currency/shell vars)
        if (ch == '$' && i + 1 < input.length &&
            input[i + 1] != '$' && input[i + 1] != '{' && !input[i + 1].isWhitespace() && !input[i + 1].isDigit()
        ) {
            val closeDollar = findClosingInlineMathDollar(input, start = i + 1, budget = env.scanBudget)
            if (closeDollar > i + 1) {
                val mathExpr = input.substring(i + 1, closeDollar)
                withStyle(
                    SpanStyle(
                        fontFamily = FontFamily.Monospace,
                        fontSize = env.inlineCodeFontSize,
                        color = if (env.isMutedThought) env.baseTextColor else env.mdPalette.inlineCodeFg,
                        background = if (env.isMutedThought) {
                            env.colors.accent.copy(alpha = if (env.colors.isDark) 0.08f else 0.06f)
                        } else {
                            env.mdPalette.inlineCodeBg
                        },
                    ),
                ) {
                    append(mathExpr)
                }
                i = closeDollar + 1
                continue
            }
        }

        // 2c. Inline HTML <br> / <br/> / <br /> and paired inline style tags
        if (ch == '<') {
            val brEnd = matchHtmlBrTagAt(input, i)
            if (brEnd > i) {
                append('\n')
                i = brEnd
                continue
            }
            val htmlTag = matchInlineHtmlOpenTag(input, i)
            if (htmlTag != null) {
                val tagName = htmlTag.first
                val tagEnd = htmlTag.second
                val closeStart = findClosingInlineHtmlTag(input, tagEnd, tagName)
                if (closeStart >= 0) {
                    val inner = input.substring(tagEnd, closeStart)
                    val tagStyle = inlineHtmlSpanStyle(tagName, env)
                    if (tagName == "code" || tagName == "kbd") {
                        withStyle(tagStyle) { append(inner) }
                    } else {
                        withStyle(tagStyle) {
                            appendInlineMarkdown(inner, env, insideLink, depth + 1)
                        }
                    }
                    i = closeStart + tagName.length + 3
                    continue
                }
            }
        }

        // 2d. HTML entities (&amp;, &lt;, &gt;, &quot;, &nbsp;, &mdash;, &#NNN;, &#xHHH;)
        if (ch == '&') {
            val entity = decodeHtmlEntityAt(input, i)
            if (entity != null) {
                append(entity.first)
                i = entity.second
                continue
            }
        }

        // 3. Markdown image ![alt](url) or reference image ![alt][id]
        if (ch == '!' && i + 1 < input.length && input[i + 1] == '[') {
            val parsed = parseLinkSyntax(input, startBracket = i + 1, budget = env.scanBudget)
                ?: parseReferenceLinkSyntax(input, startBracket = i + 1, linkRefs = env.linkRefs)
            if (parsed != null) {
                val alt = parsed.label.trim().ifBlank {
                    parsed.dest.substringAfterLast('/').ifBlank { "image" }
                }
                val target = parseMarkdownLinkTarget(parsed.dest, env.linkContext)
                if (!insideLink && target is MarkdownLinkTarget.WebUrl) {
                    val linkStart = length
                    append("[$alt]")
                    val linkEnd = length
                    if (linkEnd > linkStart) {
                        env.collectedLinks.add(
                            CachedInlineLink(
                                start = linkStart,
                                end = linkEnd,
                                tag = "web:${target.url}",
                                target = target,
                                styles = linkStyles,
                            ),
                        )
                    }
                } else {
                    withStyle(SpanStyle(color = env.colors.textMuted)) {
                        append("[$alt]")
                    }
                }
                i = parsed.nextIndex
                continue
            }
        }

        // 3b. Footnote reference [^id] -> superscript accent badge
        if (ch == '[' && i + 2 < input.length && input[i + 1] == '^') {
            val closeFn = input.indexOf(']', startIndex = i + 2)
            if (closeFn > i + 2) {
                val fnId = input.substring(i + 2, closeFn)
                if (fnId.isNotEmpty() && fnId.none { it.isWhitespace() || it == '[' }) {
                    withStyle(
                        SpanStyle(
                            color = env.colors.accent,
                            fontSize = 10.sp,
                            fontWeight = FontWeight.SemiBold,
                            baselineShift = BaselineShift.Superscript,
                        ),
                    ) {
                        append("[$fnId]")
                    }
                    i = closeFn + 1
                    continue
                }
            }
        }

        // 4. Markdown link [label](dest) / [label](dest "title") / [label](<dest>) / reference link [label][id]
        if (ch == '[') {
            val parsed = parseLinkSyntax(input, startBracket = i, budget = env.scanBudget)
                ?: parseReferenceLinkSyntax(input, startBracket = i, linkRefs = env.linkRefs)
            if (parsed != null) {
                val target = parseMarkdownLinkTarget(parsed.dest, env.linkContext)
                if (target != null && !insideLink) {
                    val tag = when (target) {
                        is MarkdownLinkTarget.FileLink -> "file:${target.file.copyTarget}"
                        is MarkdownLinkTarget.WebUrl -> "web:${target.url}"
                        is MarkdownLinkTarget.DeepLink -> "deep:${target.url}"
                        is MarkdownLinkTarget.AnchorLink -> "anchor:${target.slug}"
                    }
                    val linkStart = length
                    appendLinkLabel(
                        rawLabel = parsed.label,
                        target = target,
                        env = env,
                        depth = depth + 1,
                    )
                    val linkEnd = length
                    if (linkEnd > linkStart) {
                        env.collectedLinks.add(
                            CachedInlineLink(
                                start = linkStart,
                                end = linkEnd,
                                tag = tag,
                                target = target,
                                styles = linkStyles,
                            ),
                        )
                    }
                } else {
                    val fallback = parsed.label.ifBlank { parsed.dest }
                    appendInlineMarkdown(fallback, env, insideLink = insideLink, depth = depth + 1)
                }
                i = parsed.nextIndex
                continue
            }
        }

        // 5. Angle-bracket autolinks <https://...>, <http://...>, <mailto:...>, <file:///...>, <skein://...>, <user@domain>
        if (ch == '<' && !insideLink) {
            val closeGt = findAutolinkEnd(input, startIndex = i)
            if (closeGt > i + 1) {
                val rawAuto = input.substring(i + 1, closeGt)
                val normalizedAuto = when {
                    isSupportedAutolinkScheme(rawAuto) -> rawAuto
                    EMAIL_AUTOLINK_REGEX.matches(rawAuto) -> "mailto:$rawAuto"
                    else -> null
                }
                if (normalizedAuto != null) {
                    val target = parseMarkdownLinkTarget(normalizedAuto, env.linkContext)
                    if (target != null) {
                        val display = when (target) {
                            is MarkdownLinkTarget.FileLink -> formatFileLinkDisplayLabel("", target.file)
                            is MarkdownLinkTarget.WebUrl -> target.url.removePrefix("mailto:")
                            is MarkdownLinkTarget.DeepLink -> target.url
                            is MarkdownLinkTarget.AnchorLink -> "#${target.slug}"
                        }
                        val tag = when (target) {
                            is MarkdownLinkTarget.FileLink -> "file:${target.file.copyTarget}"
                            is MarkdownLinkTarget.WebUrl -> "web:${target.url}"
                            is MarkdownLinkTarget.DeepLink -> "deep:${target.url}"
                            is MarkdownLinkTarget.AnchorLink -> "anchor:${target.slug}"
                        }
                        val linkStart = length
                        append(display)
                        val linkEnd = length
                        if (linkEnd > linkStart) {
                            env.collectedLinks.add(
                                CachedInlineLink(
                                    start = linkStart,
                                    end = linkEnd,
                                    tag = tag,
                                    target = target,
                                    styles = linkStyles,
                                ),
                            )
                        }
                        i = closeGt + 1
                        continue
                    }
                }
            }
        }

        // 6. Bare http://, https://, or www. URLs (with Unicode IRI support)
        if (!insideLink &&
            (input.startsWith("https://", i, ignoreCase = true) ||
                input.startsWith("http://", i, ignoreCase = true) ||
                input.startsWith("www.", i, ignoreCase = true)) &&
            (i == 0 || (!isUnicodeWordChar(input[i - 1]) && input[i - 1] != '.'))
        ) {
            val bareUrl = extractBareUrl(input, startIndex = i)
            if (bareUrl != null) {
                val resolvedUrl = if (bareUrl.startsWith("www.", ignoreCase = true)) "https://$bareUrl" else bareUrl
                val target = MarkdownLinkTarget.WebUrl(resolvedUrl)
                val linkStart = length
                append(bareUrl)
                val linkEnd = length
                if (linkEnd > linkStart) {
                    env.collectedLinks.add(
                        CachedInlineLink(
                            start = linkStart,
                            end = linkEnd,
                            tag = "web:$resolvedUrl",
                            target = target,
                            styles = linkStyles,
                        ),
                    )
                }
                i += bareUrl.length
                continue
            }
        }

        // 7. Bold + Italic with CommonMark left/right flanking (***...***, **...**, *...*, same for _)
        if (ch == '*' || ch == '_') {
            var runLen = 0
            while (i + runLen < input.length && input[i + runLen] == ch) runLen++
            val (canOpen, _) = delimiterFlankingFlags(input, i, runLen)
            if (canOpen) {
                if (runLen >= 4) {
                    val close = findClosingEmphasisDelimiter(input, start = i + 2, delimChar = ch, delimRun = 2, budget = env.scanBudget)
                    if (close > i + 2) {
                        withStyle(SpanStyle(fontWeight = FontWeight.Bold)) {
                            appendInlineMarkdown(input.substring(i + 2, close), env, insideLink, depth + 1)
                        }
                        i = close + 2
                        continue
                    }
                } else if (runLen == 3) {
                    val close3 = findClosingEmphasisDelimiter(input, start = i + 3, delimChar = ch, delimRun = 3, budget = env.scanBudget)
                    if (close3 > i + 3) {
                        withStyle(SpanStyle(fontWeight = FontWeight.Bold, fontStyle = FontStyle.Italic)) {
                            appendInlineMarkdown(input.substring(i + 3, close3), env, insideLink, depth + 1)
                        }
                        i = close3 + 3
                        continue
                    }
                    val close1 = findClosingEmphasisDelimiter(input, start = i + 1, delimChar = ch, delimRun = 1, budget = env.scanBudget)
                    val close2 = findClosingEmphasisDelimiter(input, start = i + 2, delimChar = ch, delimRun = 2, budget = env.scanBudget)
                    if (close1 > i + 3 && (close2 < 0 || close1 > close2)) {
                        withStyle(SpanStyle(fontStyle = FontStyle.Italic)) {
                            appendInlineMarkdown(input.substring(i + 1, close1), env, insideLink, depth + 1)
                        }
                        i = close1 + 1
                        continue
                    }
                    if (close2 > i + 2) {
                        withStyle(SpanStyle(fontWeight = FontWeight.Bold)) {
                            appendInlineMarkdown(input.substring(i + 2, close2), env, insideLink, depth + 1)
                        }
                        i = close2 + 2
                        continue
                    }
                } else if (runLen == 2) {
                    val close = findClosingEmphasisDelimiter(input, start = i + 2, delimChar = ch, delimRun = 2, budget = env.scanBudget)
                    if (close > i + 2) {
                        withStyle(SpanStyle(fontWeight = FontWeight.Bold)) {
                            appendInlineMarkdown(input.substring(i + 2, close), env, insideLink, depth + 1)
                        }
                        i = close + 2
                        continue
                    }
                } else {
                    val close = findClosingEmphasisDelimiter(input, start = i + 1, delimChar = ch, delimRun = 1, budget = env.scanBudget)
                    if (close > i + 1) {
                        withStyle(SpanStyle(fontStyle = FontStyle.Italic)) {
                            appendInlineMarkdown(input.substring(i + 1, close), env, insideLink, depth + 1)
                        }
                        i = close + 1
                        continue
                    }
                }
            }
        }

        // 8. Strikethrough (~~...~~, reject 3+ tilde runs)
        if (ch == '~' && input.startsWith("~~", i) && !input.startsWith("~~~", i) && i + 2 < input.length && !input[i + 2].isWhitespace()) {
            val close = findClosingStrikeDelimiter(input, start = i + 2, budget = env.scanBudget)
            if (close > i + 2) {
                val strikeStyle = if (insideLink) {
                    SpanStyle(textDecoration = TextDecoration.LineThrough)
                } else {
                    SpanStyle(textDecoration = TextDecoration.LineThrough, color = env.colors.textMuted)
                }
                withStyle(strikeStyle) {
                    appendInlineMarkdown(input.substring(i + 2, close), env, insideLink, depth + 1)
                }
                i = close + 2
                continue
            }
        }

        append(ch)
        i++
    }
}

private fun parseReferenceLinkSyntax(
    input: String,
    startBracket: Int,
    linkRefs: Map<String, String>,
): ParsedLinkSyntax? {
    if (linkRefs.isEmpty() || startBracket >= input.length || input[startBracket] != '[') return null
    val closeFirst = findMatchingBracket(input, startBracket)
    if (closeFirst <= startBracket + 1) return null
    val label = input.substring(startBracket + 1, closeFirst)
    if (closeFirst + 1 < input.length && input[closeFirst + 1] == '[') {
        val closeSecond = findMatchingBracket(input, closeFirst + 1)
        if (closeSecond >= closeFirst + 2) {
            val refRaw = input.substring(closeFirst + 2, closeSecond)
            val key = normalizeLinkRefLabel(refRaw.ifBlank { label })
            val dest = linkRefs[key]
            if (dest != null) {
                return ParsedLinkSyntax(label = label, dest = dest, nextIndex = closeSecond + 1)
            }
        }
    }
    val nextCh = input.getOrNull(closeFirst + 1)
    if (nextCh != '(' && nextCh != '[') {
        val dest = linkRefs[normalizeLinkRefLabel(label)]
        if (dest != null) {
            return ParsedLinkSyntax(label = label, dest = dest, nextIndex = closeFirst + 1)
        }
    }
    return null
}

private fun findClosingInlineMathDollar(input: String, start: Int, budget: InlineScanBudget? = null): Int {
    var pos = start
    while (pos < input.length) {
        if (budget != null && !budget.consumeOne()) return -1
        val c = input[pos]
        if (c == '\n') return -1
        if (c == '\\' && pos + 1 < input.length) {
            pos += 2
            continue
        }
        if (c == '$') {
            if (pos + 1 < input.length) {
                val next = input[pos + 1]
                val nextIsAsciiWord = next in 'a'..'z' || next in 'A'..'Z' || next in '0'..'9' || next == '_'
                if (next == '$' || nextIsAsciiWord || next == '/' || next == '{' || next == '}') {
                    return -1
                }
            }
            if (pos > start && input[pos - 1] == '$') return -1
            if (pos > start && !input[pos - 1].isWhitespace()) {
                return pos
            }
            return -1
        }
        pos++
    }
    return -1
}

private fun matchHtmlBrTagAt(input: String, start: Int): Int {
    if (start + 3 >= input.length || input[start] != '<') return -1
    val c1 = input[start + 1]
    val c2 = input[start + 2]
    if ((c1 != 'b' && c1 != 'B') || (c2 != 'r' && c2 != 'R')) return -1
    var p = start + 3
    while (p < input.length && (input[p] == ' ' || input[p] == '\t')) p++
    if (p < input.length && input[p] == '/') p++
    while (p < input.length && (input[p] == ' ' || input[p] == '\t')) p++
    return if (p < input.length && input[p] == '>') p + 1 else -1
}

private val INLINE_HTML_TAG_NAMES = setOf(
    "b", "strong", "i", "em", "code", "kbd", "s", "del", "strike", "u", "ins", "mark", "sup", "sub",
)

private fun matchInlineHtmlOpenTag(input: String, start: Int): Pair<String, Int>? {
    if (start + 2 >= input.length || input[start] != '<') return null
    val next = input[start + 1]
    if (!next.isLetter()) return null
    if (next.isUpperCase() && start + 2 < input.length && input[start + 2] == '>') return null
    var p = start + 1
    while (p < input.length && (input[p].isLetterOrDigit() || input[p] == '-')) p++
    val rawName = input.substring(start + 1, p)
    val name = rawName.lowercase()
    if (name !in INLINE_HTML_TAG_NAMES) return null
    while (p < input.length && (input[p] == ' ' || input[p] == '\t')) p++
    if (p >= input.length || input[p] != '>') return null
    return name to (p + 1)
}

private fun findClosingInlineHtmlTag(input: String, fromIndex: Int, name: String): Int {
    val closeToken = "</$name>"
    val openToken = "<$name"
    var depth = 1
    var pos = fromIndex
    while (pos < input.length) {
        val closeIdx = input.indexOf(closeToken, startIndex = pos, ignoreCase = true)
        if (closeIdx < 0) return -1
        var openIdx = input.indexOf(openToken, startIndex = pos, ignoreCase = true)
        while (openIdx >= 0) {
            val after = openIdx + openToken.length
            val boundaryOk = after >= input.length || !input[after].isLetterOrDigit()
            val isClose = input.startsWith("</", openIdx)
            if (!boundaryOk || isClose) {
                openIdx = input.indexOf(openToken, startIndex = after, ignoreCase = true)
            } else {
                break
            }
        }
        if (openIdx >= 0 && openIdx < closeIdx) {
            depth++
            pos = openIdx + openToken.length
            continue
        }
        depth--
        if (depth <= 0) return closeIdx
        pos = closeIdx + closeToken.length
    }
    return -1
}

private fun inlineHtmlSpanStyle(name: String, env: InlineStyleEnv): SpanStyle = when (name) {
    "b", "strong" -> SpanStyle(fontWeight = FontWeight.Bold)
    "i", "em" -> SpanStyle(fontStyle = FontStyle.Italic)
    "code" -> SpanStyle(
        fontFamily = FontFamily.Monospace,
        fontSize = env.inlineCodeFontSize,
        color = if (env.isMutedThought) env.baseTextColor else env.mdPalette.inlineCodeFg,
        background = if (env.isMutedThought) {
            env.colors.accent.copy(alpha = if (env.colors.isDark) 0.08f else 0.06f)
        } else {
            env.mdPalette.inlineCodeBg
        },
    )
    "kbd" -> SpanStyle(
        fontFamily = FontFamily.Monospace,
        fontSize = env.inlineCodeFontSize,
        color = if (env.isMutedThought) env.baseTextColor else env.mdPalette.inlineCodeFg,
        background = env.colors.text.copy(alpha = if (env.colors.isDark) 0.12f else 0.08f),
    )
    "s", "del", "strike" -> SpanStyle(textDecoration = TextDecoration.LineThrough)
    "u", "ins" -> SpanStyle(textDecoration = TextDecoration.Underline)
    "mark" -> SpanStyle(background = env.colors.accent.copy(alpha = if (env.colors.isDark) 0.28f else 0.18f))
    "sup" -> SpanStyle(baselineShift = BaselineShift.Superscript, fontSize = 10.sp)
    "sub" -> SpanStyle(baselineShift = BaselineShift.Subscript, fontSize = 10.sp)
    else -> SpanStyle()
}

private fun AnnotatedString.Builder.appendLinkLabel(
    rawLabel: String,
    target: MarkdownLinkTarget,
    env: InlineStyleEnv,
    depth: Int,
) {
    if (target is MarkdownLinkTarget.FileLink) {
        val trimmed = rawLabel.trim()
        if (trimmed.isEmpty() || trimmed.startsWith("file://", ignoreCase = true)) {
            append(formatFileLinkDisplayLabel(rawLabel, target.file))
            return
        }
        val unwrappedCode = unwrapSingleInlineCodeSpan(trimmed)
        if (unwrappedCode != null) {
            val formatted = formatFileLinkDisplayLabel(unwrappedCode, target.file)
            withStyle(
                SpanStyle(
                    fontFamily = FontFamily.Monospace,
                    fontSize = env.inlineCodeFontSize,
                    color = env.mdPalette.linkFg,
                    background = env.colors.accent.copy(alpha = if (env.colors.isDark) 0.14f else 0.08f),
                ),
            ) {
                append(formatted)
            }
            return
        }
        if (!containsInlineFormattingChars(trimmed)) {
            append(formatFileLinkDisplayLabel(rawLabel, target.file))
            return
        }
        val beforeLength = length
        appendInlineMarkdown(rawLabel, env, insideLink = true, depth = depth)
        val rendered = length > beforeLength
        val lineSuffix = target.file.lineSuffix
        if (rendered && lineSuffix.isNotEmpty() && !labelHasLineSuffix(trimmed)) {
            append(lineSuffix)
        }
        if (!rendered) {
            append(formatFileLinkDisplayLabel("", target.file))
        }
        return
    }

    if (rawLabel.isBlank()) {
        val fallback = when (target) {
            is MarkdownLinkTarget.WebUrl -> target.url
            is MarkdownLinkTarget.DeepLink -> target.url
            is MarkdownLinkTarget.FileLink -> target.file.displayPath
            is MarkdownLinkTarget.AnchorLink -> "#${target.slug}"
        }
        append(fallback)
        return
    }
    appendInlineMarkdown(rawLabel, env, insideLink = true, depth = depth)
}

private fun unwrapSingleInlineCodeSpan(trimmed: String): String? {
    if (!trimmed.startsWith('`')) return null
    var ticks = 0
    while (ticks < trimmed.length && trimmed[ticks] == '`') ticks++
    val close = findClosingBackticks(trimmed, fromIndex = ticks, tickCount = ticks)
    if (close < 0 || close + ticks != trimmed.length) return null
    val raw = trimmed.substring(ticks, close)
    return if (raw.length >= 2 && raw.startsWith(' ') && raw.endsWith(' ') && raw.any { it != ' ' }) {
        raw.substring(1, raw.length - 1)
    } else {
        raw
    }
}

private fun containsInlineFormattingChars(text: String): Boolean {
    for (ch in text) {
        if (ch == '*' || ch == '`' || ch == '~' || ch == '\\' || ch == '[' || ch == '<' ||
            ch == '_' || ch == '&' || ch == '$'
        ) {
            return true
        }
    }
    return false
}

private val LABEL_LINE_SUFFIX_REGEX = Regex(""":\d+(?:-\d+)?(?:[:C]\d+)?$""")

private fun labelHasLineSuffix(label: String): Boolean {
    val plain = buildString(label.length) {
        for (ch in label) {
            if (ch != '*' && ch != '_' && ch != '~' && ch != '`' && ch != '\\') append(ch)
        }
    }.trim()
    return LABEL_LINE_SUFFIX_REGEX.containsMatchIn(plain)
}

private fun findClosingBackticks(input: String, fromIndex: Int, tickCount: Int, budget: InlineScanBudget? = null): Int {
    var pos = fromIndex
    while (pos < input.length) {
        if (budget != null && !budget.consumeOne()) return -1
        if (input[pos] == '`') {
            var count = 0
            while (pos + count < input.length && input[pos + count] == '`') count++
            if (count == tickCount) return pos
            pos += count
        } else {
            pos++
        }
    }
    return -1
}

private fun parseLinkSyntax(input: String, startBracket: Int, budget: InlineScanBudget? = null): ParsedLinkSyntax? {
    if (startBracket >= input.length || input[startBracket] != '[') return null
    var pos = startBracket + 1
    var bracketDepth = 1
    while (pos < input.length) {
        if (budget != null && !budget.consumeOne()) return null
        val ch = input[pos]
        if (ch == '\\' && pos + 1 < input.length) {
            pos += 2
            continue
        }
        if (ch == '`') {
            var ticks = 0
            while (pos + ticks < input.length && input[pos + ticks] == '`') ticks++
            val close = findClosingBackticks(input, fromIndex = pos + ticks, tickCount = ticks, budget = budget)
            pos = if (close >= 0) close + ticks else pos + ticks
            continue
        }
        if (ch == '[') {
            bracketDepth++
        } else if (ch == ']') {
            bracketDepth--
            if (bracketDepth == 0) break
        }
        pos++
    }
    if (bracketDepth != 0 || pos >= input.length) return null
    val closeBracket = pos
    if (closeBracket + 1 >= input.length || input[closeBracket + 1] != '(') return null

    var destPos = closeBracket + 2
    while (destPos < input.length && (input[destPos] == ' ' || input[destPos] == '\t')) destPos++
    if (destPos >= input.length) return null

    val destBuilder = StringBuilder()
    var closeParen = -1

    if (input[destPos] == '<') {
        destPos++
        while (destPos < input.length) {
            if (budget != null && !budget.consumeOne()) return null
            val c = input[destPos]
            if (c == '\\' && destPos + 1 < input.length) {
                destBuilder.append(input[destPos + 1])
                destPos += 2
                continue
            }
            if (c == '\n' || c == '<') return null
            if (c == '>') {
                destPos++
                break
            }
            destBuilder.append(c)
            destPos++
        }
        closeParen = skipOptionalLinkTitleAndCloseParen(input, destPos)
    } else {
        var parenDepth = 0
        while (destPos < input.length) {
            if (budget != null && !budget.consumeOne()) return null
            val c = input[destPos]
            if (c == '\\' && destPos + 1 < input.length) {
                destBuilder.append(input[destPos + 1])
                destPos += 2
                continue
            }
            if (c == '\n') return null
            if (c == ' ' || c == '\t') {
                if (parenDepth == 0) {
                    closeParen = skipOptionalLinkTitleAndCloseParen(input, destPos)
                    break
                }
                return null
            }
            if (c == '(') {
                parenDepth++
                destBuilder.append(c)
                destPos++
                continue
            }
            if (c == ')') {
                if (parenDepth == 0) {
                    closeParen = destPos
                    break
                }
                parenDepth--
                destBuilder.append(c)
                destPos++
                continue
            }
            destBuilder.append(c)
            destPos++
        }
    }

    if (closeParen < 0) return null
    val label = input.substring(startBracket + 1, closeBracket)
    val dest = decodeHtmlEntitiesInText(destBuilder.toString().trim()).trim()
    if (dest.isEmpty()) return null
    return ParsedLinkSyntax(label = label, dest = dest, nextIndex = closeParen + 1)
}

private fun skipOptionalLinkTitleAndCloseParen(input: String, startPos: Int): Int {
    var pos = startPos
    while (pos < input.length && (input[pos] == ' ' || input[pos] == '\t')) pos++
    if (pos >= input.length) return -1
    if (input[pos] == ')') return pos

    val quote = input[pos]
    val closeQuote = when (quote) {
        '"' -> '"'
        '\'' -> '\''
        '(' -> ')'
        else -> return -1
    }
    pos++
    while (pos < input.length) {
        val c = input[pos]
        if (c == '\\' && pos + 1 < input.length) {
            pos += 2
            continue
        }
        if (c == '\n') return -1
        if (c == closeQuote) {
            pos++
            break
        }
        pos++
    }
    while (pos < input.length && (input[pos] == ' ' || input[pos] == '\t')) pos++
    return if (pos < input.length && input[pos] == ')') pos else -1
}

private fun findAutolinkEnd(input: String, startIndex: Int): Int {
    var pos = startIndex + 1
    while (pos < input.length) {
        val c = input[pos]
        if (c == '>') return pos
        if (c.isWhitespace() || c == '<') return -1
        pos++
    }
    return -1
}

private fun isSupportedAutolinkScheme(raw: String): Boolean =
    raw.startsWith("https://", ignoreCase = true) ||
        raw.startsWith("http://", ignoreCase = true) ||
        raw.startsWith("mailto:", ignoreCase = true) ||
        raw.startsWith("file://", ignoreCase = true) ||
        raw.startsWith("skein://", ignoreCase = true)

private fun extractBareUrl(input: String, startIndex: Int): String? {
    var end = startIndex
    while (end < input.length) {
        val c = input[end]
        if (c.isWhitespace() || c.isISOControl() || c == '<' || c == '>' || c == '"' || c == '\'' || c in BARE_URL_STOP_CJK_PUNCT) {
            break
        }
        end++
    }
    var candidate = input.substring(startIndex, end)
    while (candidate.isNotEmpty()) {
        val last = candidate.last()
        when {
            last in BARE_URL_TRAILING_PUNCT -> candidate = candidate.dropLast(1)
            last == ')' && candidate.count { it == ')' } > candidate.count { it == '(' } ->
                candidate = candidate.dropLast(1)
            last == ']' && candidate.count { it == ']' } > candidate.count { it == '[' } ->
                candidate = candidate.dropLast(1)
            else -> break
        }
    }
    val hostBody = when {
        candidate.startsWith("https://", ignoreCase = true) -> candidate.substring(8)
        candidate.startsWith("http://", ignoreCase = true) -> candidate.substring(7)
        candidate.startsWith("www.", ignoreCase = true) -> candidate
        else -> return null
    }
    val hostPart = hostBody.substringBefore('/').substringBefore('?').substringBefore('#')
    if (hostPart.isBlank()) return null
    if (candidate.startsWith("www.", ignoreCase = true) && !hostPart.substringAfter("www.").contains('.')) {
        return null
    }
    return candidate
}

private fun isMarkdownFlankingPunct(c: Char?): Boolean =
    c != null && !c.isWhitespace() && !c.isLetterOrDigit()

private fun delimiterFlankingFlags(input: String, pos: Int, runLen: Int): Pair<Boolean, Boolean> {
    val before = if (pos > 0) input[pos - 1] else null
    val after = if (pos + runLen < input.length) input[pos + runLen] else null
    val beforeWs = before == null || before.isWhitespace()
    val afterWs = after == null || after.isWhitespace()
    val beforePunct = isMarkdownFlankingPunct(before)
    val afterPunct = isMarkdownFlankingPunct(after)
    val leftFlanking = !afterWs && (!afterPunct || beforeWs || beforePunct)
    val rightFlanking = !beforeWs && (!beforePunct || afterWs || afterPunct)
    return if (input[pos] == '_') {
        (leftFlanking && (!rightFlanking || beforePunct)) to (rightFlanking && (!leftFlanking || afterPunct))
    } else {
        leftFlanking to rightFlanking
    }
}

private fun findClosingEmphasisDelimiter(
    input: String,
    start: Int,
    delimChar: Char,
    delimRun: Int,
    budget: InlineScanBudget? = null,
): Int {
    var pos = start
    while (pos < input.length) {
        if (budget != null && !budget.consumeOne()) return -1
        val c = input[pos]
        if (c == '\\' && pos + 1 < input.length) {
            pos += 2
            continue
        }
        if (c == '`') {
            var ticks = 0
            while (pos + ticks < input.length && input[pos + ticks] == '`') ticks++
            val close = findClosingBackticks(input, fromIndex = pos + ticks, tickCount = ticks, budget = budget)
            pos = if (close >= 0) close + ticks else pos + ticks
            continue
        }
        if (c == '!' && pos + 1 < input.length && input[pos + 1] == '[') {
            val parsed = parseLinkSyntax(input, startBracket = pos + 1, budget = budget)
            if (parsed != null) {
                pos = parsed.nextIndex
                continue
            }
        }
        if (c == '[') {
            val parsed = parseLinkSyntax(input, startBracket = pos, budget = budget)
            if (parsed != null) {
                pos = parsed.nextIndex
                continue
            }
        }
        if (c == '<') {
            val closeGt = findAutolinkEnd(input, startIndex = pos)
            if (closeGt > pos + 1) {
                val inner = input.substring(pos + 1, closeGt)
                if (isSupportedAutolinkScheme(inner) || EMAIL_AUTOLINK_REGEX.matches(inner)) {
                    pos = closeGt + 1
                    continue
                }
            }
        }
        if ((input.startsWith("https://", pos, ignoreCase = true) ||
                input.startsWith("http://", pos, ignoreCase = true)) &&
            (pos == 0 || !isUnicodeWordChar(input[pos - 1]))
        ) {
            val bare = extractBareUrl(input, startIndex = pos)
            if (bare != null) {
                pos += bare.length
                continue
            }
        }
        if (c == delimChar) {
            var run = 0
            while (pos + run < input.length && input[pos + run] == delimChar) run++
            val (canOpen, canClose) = delimiterFlankingFlags(input, pos, run)
            if (canClose && run >= delimRun) {
                val closePos = when {
                    run == delimRun -> pos
                    delimRun == 1 -> pos + run - 1
                    delimRun == 2 -> pos + run - 2
                    else -> pos + run - delimRun
                }
                if (closePos > start && !input[closePos - 1].isWhitespace()) {
                    return closePos
                }
            }
            if (canOpen && !canClose && run >= delimRun) {
                val innerClose = findClosingEmphasisDelimiter(
                    input = input,
                    start = pos + run,
                    delimChar = delimChar,
                    delimRun = run.coerceAtMost(3),
                    budget = budget,
                )
                if (innerClose > pos + run) {
                    pos = innerClose + run.coerceAtMost(3)
                    continue
                }
            }
            pos += run
            continue
        }
        pos++
    }
    return -1
}

private fun findClosingStrikeDelimiter(
    input: String,
    start: Int,
    budget: InlineScanBudget? = null,
): Int {
    var pos = start
    while (pos < input.length) {
        if (budget != null && !budget.consumeOne()) return -1
        val c = input[pos]
        if (c == '\\' && pos + 1 < input.length) {
            pos += 2
            continue
        }
        if (c == '`') {
            var ticks = 0
            while (pos + ticks < input.length && input[pos + ticks] == '`') ticks++
            val close = findClosingBackticks(input, fromIndex = pos + ticks, tickCount = ticks, budget = budget)
            pos = if (close >= 0) close + ticks else pos + ticks
            continue
        }
        if (c == '~') {
            var run = 0
            while (pos + run < input.length && input[pos + run] == '~') run++
            if (run == 2 && pos > start && !input[pos - 1].isWhitespace()) return pos
            pos += run
            continue
        }
        pos++
    }
    return -1
}

private fun findClosingDelimiter(
    input: String,
    start: Int,
    delimiter: String,
    requireWordBoundaryAfter: Boolean = false,
    budget: InlineScanBudget? = null,
): Int {
    val dLen = delimiter.length
    val dChar = delimiter[0]
    var pos = start
    while (pos <= input.length - dLen) {
        if (budget != null && !budget.consumeOne()) return -1
        val c = input[pos]
        if (c == '\\' && pos + 1 < input.length) {
            pos += 2
            continue
        }
        if (c == '`') {
            var ticks = 0
            while (pos + ticks < input.length && input[pos + ticks] == '`') ticks++
            val close = findClosingBackticks(input, fromIndex = pos + ticks, tickCount = ticks, budget = budget)
            pos = if (close >= 0) close + ticks else pos + ticks
            continue
        }
        // Skip over inline links [label](url), images ![alt](url), autolinks <...>, and bare URLs
        // so underscores/asterisks inside URLs (e.g. `_see [docs](https://a.com/foo_bar)_`) never break links.
        if (c == '!' && pos + 1 < input.length && input[pos + 1] == '[') {
            val parsed = parseLinkSyntax(input, startBracket = pos + 1, budget = budget)
            if (parsed != null) {
                pos = parsed.nextIndex
                continue
            }
        }
        if (c == '[') {
            val parsed = parseLinkSyntax(input, startBracket = pos, budget = budget)
            if (parsed != null) {
                pos = parsed.nextIndex
                continue
            }
        }
        if (c == '<') {
            val closeGt = findAutolinkEnd(input, startIndex = pos)
            if (closeGt > pos + 1) {
                val inner = input.substring(pos + 1, closeGt)
                if (isSupportedAutolinkScheme(inner) || EMAIL_AUTOLINK_REGEX.matches(inner)) {
                    pos = closeGt + 1
                    continue
                }
            }
        }
        if ((input.startsWith("https://", pos, ignoreCase = true) ||
                input.startsWith("http://", pos, ignoreCase = true)) &&
            (pos == 0 || !isUnicodeWordChar(input[pos - 1]))
        ) {
            val bare = extractBareUrl(input, startIndex = pos)
            if (bare != null) {
                pos += bare.length
                continue
            }
        }
        if (input.startsWith(delimiter, pos)) {
            var runLen = 0
            while (pos + runLen < input.length && input[pos + runLen] == dChar) runLen++

            if (dLen == 1) {
                // Single '*' or '_': skip exact double delimiter (nested bold); for triple (e.g. `*italic **bold***`),
                // close on the trailing char (pos + 2) so inner `**bold**` stays intact.
                if (runLen == 2) {
                    pos += 2
                    continue
                }
                if (runLen >= 3) {
                    val closePos = pos + runLen - 1
                    if (closePos > start && !input[closePos - 1].isWhitespace()) {
                        val afterIdx = closePos + 1
                        if (!requireWordBoundaryAfter || afterIdx >= input.length || !isUnicodeWordChar(input[afterIdx])) {
                            return closePos
                        }
                    }
                    pos += runLen
                    continue
                }
            } else if (dLen == 2 && runLen >= 3) {
                // For '**bold *italic***' or '****text****', match the trailing '**' so nested inner spans close cleanly.
                val closePos = pos + runLen - 2
                if (closePos > start && !input[closePos - 1].isWhitespace()) {
                    val afterIdx = closePos + 2
                    if (!requireWordBoundaryAfter || afterIdx >= input.length || !isUnicodeWordChar(input[afterIdx])) {
                        return closePos
                    }
                }
                pos += runLen
                continue
            }

            if (pos > start && !input[pos - 1].isWhitespace()) {
                val afterIdx = pos + dLen
                if (!requireWordBoundaryAfter || afterIdx >= input.length || !isUnicodeWordChar(input[afterIdx])) {
                    return pos
                }
            }
            pos += runLen
            continue
        }
        pos++
    }
    return -1
}

private fun isUnicodeWordChar(c: Char): Boolean =
    c.isLetterOrDigit() || c == '_'

private val EMAIL_AUTOLINK_REGEX = Regex("^[A-Za-z0-9.!#$%&'*+/=?^_`{|}~-]+@[A-Za-z0-9-]+(?:\\.[A-Za-z0-9-]+)+$")

// All 32 CommonMark ASCII punctuation characters
private val ESCAPABLE_MARKDOWN_CHARS = setOf(
    '!', '"', '#', '$', '%', '&', '\'', '(', ')', '*', '+', ',', '-', '.', '/',
    ':', ';', '<', '=', '>', '?', '@', '[', '\\', ']', '^', '_', '`', '{', '|', '}', '~',
)

private val BARE_URL_STOP_CJK_PUNCT = setOf(
    '。', '，', '；', '：', '！', '？', '、', '”', '’', '“', '‘',
    '（', '）', '【', '】', '「', '」', '『', '』', '《', '》',
)

private val BARE_URL_TRAILING_PUNCT = setOf(
    '.', ',', ';', ':', '!', '?', '。', '，', '；', '：', '！', '？', '、', '”', '’', '」', '』', '】', '》',
)
