package io.github.xinghe98.skein.ui.components

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.WrapText
import androidx.compose.material.icons.outlined.BrokenImage
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.CheckBox
import androidx.compose.material.icons.outlined.CheckBoxOutlineBlank
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.ErrorOutline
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
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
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
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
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
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withLink
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import io.github.xinghe98.skein.bridge.LocalProtocolRules
import io.github.xinghe98.skein.i18n.LocalSkeinLocale
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.PlatformLock
import io.github.xinghe98.skein.platform.WorkspaceImageBitmapCache
import io.github.xinghe98.skein.platform.rememberPlatformClipboard
import io.github.xinghe98.skein.protocol.MarkdownTableDto
import io.github.xinghe98.skein.ui.theme.SkeinChatTypography
import io.github.xinghe98.skein.ui.theme.SkeinColors
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay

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
    data class Paragraph(val text: String) : MarkdownBlock()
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
    ) : MarkdownBlock()
    data class Blockquote(
        val alertKind: MarkdownAlertKind? = null,
        val blocks: List<MarkdownBlock>,
    ) : MarkdownBlock()

    data object HorizontalRule : MarkdownBlock()
    data class Image(val alt: String, val url: String) : MarkdownBlock()
    data class ImageGroup(val images: List<Image>) : MarkdownBlock()
    data class Table(
        val headers: List<String>,
        val alignments: List<TableColumnAlign>,
        val rows: List<List<String>>,
    ) : MarkdownBlock()
}

/**
 * Pure view-layer helper that strips raw Markdown syntax tokens so session digest previews
 * read cleanly as plain prose without exposing `###`, `` ` ``, `**`, links, tables, or alerts.
 */
fun stripMarkdownForPreview(raw: String): String {
    if (raw.isBlank()) return ""
    val normalized = raw.replace("\r\n", "\n").replace("\r", "\n")
    val cleanedLines = normalized.lines().mapNotNull { line ->
        val trimmed = line.trim()
        if (trimmed.isEmpty()) return@mapNotNull null
        if (PREVIEW_FENCE_LINE_REGEX.matches(trimmed)) return@mapNotNull null
        if (isHorizontalRuleLine(trimmed)) return@mapNotNull null
        if (parseTableSeparatorRow(trimmed) != null) return@mapNotNull null

        var text = trimmed
            .replace(BLOCKQUOTE_PREFIX_REGEX, "")
            .replace(PREVIEW_ALERT_TAG_REGEX, "")
            .replace(HEADING_PREFIX_REGEX, "")
            .replace(HEADING_TRAILING_HASH_REGEX, "")
            .replace(LIST_PREFIX_REGEX, "")
            .trim()
        if (text.isEmpty()) return@mapNotNull null
        if (text.contains('|')) {
            text = text.replace("\\|", "|").trim('|').replace('|', ' ')
        }
        text
    }

    var joined = cleanedLines.joinToString(" ")
    joined = stripMarkdownLinksAndImagesForPreview(joined)
    joined = stripMultiBacktickCodeForPreview(joined)
    joined = joined
        .replace(STRIKE_REGEX, "$1")
        .replace(BOLD_ITALIC_ASTERISK_REGEX, "$1")
        .replace(BOLD_ITALIC_UNDERSCORE_REGEX, "$1")
        .replace(BOLD_ASTERISK_REGEX, "$1")
        .replace(BOLD_UNDERSCORE_REGEX, "$1")
        .replace(ITALIC_ASTERISK_REGEX, "$1")
        .replace(ITALIC_UNDERSCORE_REGEX, "$1$2")
        .replace(ESCAPED_PUNCT_REGEX, "$1")
        .replace(WHITESPACE_REGEX, " ")
        .trim()
    return joined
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

private val PREVIEW_FENCE_LINE_REGEX = Regex("^(?:`{3,}|~{3,})[^`]*$")
private val PREVIEW_ALERT_TAG_REGEX = Regex("^\\[!(?:NOTE|TIP|IMPORTANT|WARNING|CAUTION)]\\s*", RegexOption.IGNORE_CASE)
private val HEADING_PREFIX_REGEX = Regex("^#{1,6}\\s+")
private val HEADING_TRAILING_HASH_REGEX = Regex("\\s+#+\\s*$")
private val LIST_PREFIX_REGEX = Regex("^(?:[-*+]|\\d+\\.)\\s+(?:\\[[ xX]]\\s+)?")
private val BLOCKQUOTE_PREFIX_REGEX = Regex("^>+\\s*")
private val STRIKE_REGEX = Regex("~~(.+?)~~")
private val BOLD_ITALIC_ASTERISK_REGEX = Regex("\\*\\*\\*(.+?)\\*\\*\\*")
private val BOLD_ITALIC_UNDERSCORE_REGEX = Regex("___(.+?)___")
private val BOLD_ASTERISK_REGEX = Regex("\\*\\*(.+?)\\*\\*")
private val BOLD_UNDERSCORE_REGEX = Regex("__(.+?)__")
private val ITALIC_ASTERISK_REGEX = Regex("(?<!\\*)\\*([^*]+)\\*(?!\\*)")
private val ITALIC_UNDERSCORE_REGEX = Regex("(^|[^A-Za-z0-9_])_([^_]+)_(?![A-Za-z0-9_])")
private val ESCAPED_PUNCT_REGEX = Regex("\\\\([\\\\`*_{}\\[\\]()#+\\-.!|~<>])")
private val WHITESPACE_REGEX = Regex("\\s+")

/**
 * KMP-safe, non-reentrant-lock-safe bounded LRU cache (`commonMain` Android + iOS).
 * Lock is held strictly for map lookups/mutations, never across caller computation.
 */
internal class BoundedLruCache<K : Any, V : Any>(
    val maxEntries: Int,
) {
    private val lock = PlatformLock()
    private val map = LinkedHashMap<K, V>()

    fun get(key: K): V? = lock.withLock {
        val existing = map.remove(key) ?: return@withLock null
        map[key] = existing
        existing
    }

    fun put(key: K, value: V) {
        if (maxEntries <= 0) return
        lock.withLock {
            map.remove(key)
            map[key] = value
            while (map.size > maxEntries) {
                val oldestKey = map.keys.firstOrNull() ?: break
                map.remove(oldestKey)
            }
        }
    }

    fun size(): Int = lock.withLock { map.size }

    fun clear() = lock.withLock { map.clear() }
}

/**
 * Full-featured Markdown block parser for agent responses and reasoning blocks:
 * headings H1–H6, nested bullet/ordered/task lists with continuation lines, fenced code/diff blocks
 * (3+ backticks or tildes), blockquotes & GitHub Alerts, horizontal rules, GFM tables, and paragraphs
 * with hard line breaks.
 */
object MarkdownParser {
    internal const val PARSE_CACHE_MAX_ENTRIES: Int = 160
    private val parseCache = BoundedLruCache<String, List<MarkdownBlock>>(PARSE_CACHE_MAX_ENTRIES)

    internal fun parseCacheSize(): Int = parseCache.size()
    internal fun clearParseCache() = parseCache.clear()

    fun parse(markdown: String): List<MarkdownBlock> {
        if (markdown.isBlank()) return emptyList()
        parseCache.get(markdown)?.let { return it }
        val parsed = parseUncached(markdown)
        parseCache.put(markdown, parsed)
        return parsed
    }

    private fun parseUncached(markdown: String): List<MarkdownBlock> {
        if (markdown.isBlank()) return emptyList()
        val blocks = mutableListOf<MarkdownBlock>()
        val lines = markdown.replace("\r\n", "\n").replace("\r", "\n").lines()
        var idx = 0
        val paragraphBuf = mutableListOf<Pair<String, Boolean>>()

        fun flushParagraph() {
            if (paragraphBuf.isNotEmpty()) {
                val sb = StringBuilder()
                paragraphBuf.forEachIndexed { i, (text, hardBreakAfter) ->
                    sb.append(text)
                    if (i < paragraphBuf.lastIndex) {
                        sb.append(if (hardBreakAfter) "\n" else " ")
                    }
                }
                val content = sb.toString().trim()
                if (content.isNotEmpty()) {
                    blocks += MarkdownBlock.Paragraph(content)
                }
                paragraphBuf.clear()
            }
        }

        while (idx < lines.size) {
            val line = lines[idx]
            val trimmed = line.trimStart()

            // 1. Fenced code block (``` or ~~~, 3+ fence chars) and ````carousel image groups
            val fence = parseOpeningFence(trimmed)
            if (fence != null) {
                flushParagraph()
                val codeLines = mutableListOf<String>()
                idx++
                while (idx < lines.size && !isClosingFence(lines[idx].trimStart(), fence.char, fence.length)) {
                    codeLines += lines[idx]
                    idx++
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
                        )
                    }
                } else {
                    blocks += MarkdownBlock.CodeBlock(
                        language = fence.language,
                        lines = codeLines,
                        title = fence.title,
                    )
                }
                if (idx < lines.size) idx++
                continue
            }

            // 2. Blank line
            if (trimmed.isBlank()) {
                flushParagraph()
                idx++
                continue
            }

            // 3. Horizontal rule (---, ***, ___) — checked before bullet lists
            if (isHorizontalRuleLine(trimmed)) {
                flushParagraph()
                blocks += MarkdownBlock.HorizontalRule
                idx++
                continue
            }

            // 4. Headings H1–H6
            val headingMatch = HEADING_LINE_REGEX.matchEntire(trimmed)
            if (headingMatch != null) {
                flushParagraph()
                val level = headingMatch.groupValues[1].length
                val title = headingMatch.groupValues[2]
                    .replace(HEADING_TRAILING_HASH_REGEX, "")
                    .trim()
                blocks += MarkdownBlock.Heading(level = level, text = title)
                idx++
                continue
            }

            // 5. Blockquotes & GitHub Alerts (> [!NOTE], > [!TIP], > [!IMPORTANT], > [!WARNING], > [!CAUTION])
            if (trimmed.startsWith(">")) {
                flushParagraph()
                val quoteLines = mutableListOf<String>()
                while (idx < lines.size) {
                    val qt = lines[idx].trimStart()
                    if (!qt.startsWith(">")) break
                    val afterGt = qt.removePrefix(">")
                    quoteLines += if (afterGt.startsWith(" ")) afterGt.drop(1) else afterGt
                    idx++
                }
                var alertKind: MarkdownAlertKind? = null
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
                        val remainder = alertMatch.groupValues[2].trim()
                        if (remainder.isNotEmpty()) {
                            listOf(remainder) + quoteLines.drop(1)
                        } else {
                            quoteLines.drop(1)
                        }
                    } else {
                        quoteLines
                    }
                } else {
                    quoteLines
                }
                val innerBlocks = if (innerLines.isEmpty()) emptyList() else parseUncached(innerLines.joinToString("\n"))
                blocks += MarkdownBlock.Blockquote(alertKind = alertKind, blocks = innerBlocks)
                continue
            }

            // 5b. Standalone Markdown Image line `![alt](url)` (single or multi-image row)
            val standaloneImage = parseStandaloneImageBlock(trimmed)
            if (standaloneImage != null) {
                flushParagraph()
                blocks += standaloneImage
                idx++
                continue
            }

            // 6. GFM Tables
            if (idx + 1 < lines.size && trimmed.contains('|')) {
                val alignments = parseTableSeparatorRow(lines[idx + 1])
                if (alignments != null) {
                    val headers = splitTableCells(line)
                    if (headers.isNotEmpty() && headers.size == alignments.size) {
                        flushParagraph()
                        idx += 2
                        val rows = mutableListOf<List<String>>()
                        while (idx < lines.size) {
                            val rowLine = lines[idx]
                            val rowTrimmed = rowLine.trimStart()
                            if (rowTrimmed.isBlank() ||
                                !rowTrimmed.contains('|') ||
                                parseOpeningFence(rowTrimmed) != null ||
                                isHorizontalRuleLine(rowTrimmed) ||
                                HEADING_LINE_REGEX.matches(rowTrimmed) ||
                                rowTrimmed.startsWith(">") ||
                                isListItemStart(rowTrimmed)
                            ) {
                                break
                            }
                            val rawCells = splitTableCells(rowLine)
                            rows += List(headers.size) { col -> rawCells.getOrElse(col) { "" } }
                            idx++
                        }
                        blocks += MarkdownBlock.Table(
                            headers = headers,
                            alignments = alignments,
                            rows = rows,
                        )
                        continue
                    }
                }
            }

            // 7. Unordered / Task / Ordered lists with nesting & indented continuation lines
            val indentSpaces = countLeadingIndentSpaces(line)
            val listStart = parseListItemStart(trimmed)
            if (listStart != null) {
                flushParagraph()
                val indentLevel = (indentSpaces / 2).coerceIn(0, 3)
                val itemParts = mutableListOf(extractLineTextAndHardBreak(listStart.rawText))
                idx++
                while (idx < lines.size) {
                    val nextLine = lines[idx]
                    val nextTrimmed = nextLine.trimStart()
                    if (nextTrimmed.isBlank()) break
                    val nextIndent = countLeadingIndentSpaces(nextLine)
                    if (nextIndent <= indentSpaces) break
                    if (isStructuralBlockStart(nextLine, lines.getOrNull(idx + 1))) break
                    itemParts += extractLineTextAndHardBreak(nextLine)
                    idx++
                }
                val itemText = joinLinesWithHardBreaks(itemParts)
                blocks += MarkdownBlock.BulletItem(
                    marker = listStart.marker,
                    text = itemText,
                    indentLevel = indentLevel,
                    checked = listStart.checked,
                )
                continue
            }

            // 8. Paragraph line (with hard line-break preservation)
            paragraphBuf += extractLineTextAndHardBreak(line)
            idx++
        }

        flushParagraph()
        return blocks
    }

    private data class FenceHeader(
        val char: Char,
        val length: Int,
        val language: String,
        val title: String,
    )
    private data class ListItemStart(val marker: String, val rawText: String, val checked: Boolean?)

    private fun parseOpeningFence(trimmed: String): FenceHeader? {
        if (trimmed.length < 3) return null
        val ch = trimmed[0]
        if (ch != '`' && ch != '~') return null
        var len = 0
        while (len < trimmed.length && trimmed[len] == ch) len++
        if (len < 3) return null
        val info = trimmed.substring(len)
        // CommonMark: backtick fence info strings cannot contain backticks (avoids ```inline```)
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
        if (trimmed.length >= 2 &&
            (trimmed[0] == '-' || trimmed[0] == '*' || trimmed[0] == '+') &&
            (trimmed[1] == ' ' || trimmed[1] == '\t')
        ) {
            val rest = trimmed.substring(2).trimStart()
            val taskMatch = TASK_ITEM_PREFIX_REGEX.matchEntire(rest)
            return if (taskMatch != null) {
                val checked = taskMatch.groupValues[1].equals("x", ignoreCase = true)
                ListItemStart(marker = "•", rawText = taskMatch.groupValues[2], checked = checked)
            } else {
                ListItemStart(marker = "•", rawText = rest, checked = null)
            }
        }
        val numberedMatch = NUMBERED_ITEM_REGEX.matchEntire(trimmed)
        if (numberedMatch != null) {
            return ListItemStart(
                marker = "${numberedMatch.groupValues[1]}.",
                rawText = numberedMatch.groupValues[2],
                checked = null,
            )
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
                '\t' -> count += 4
                else -> break
            }
        }
        return count
    }

    private fun extractLineTextAndHardBreak(raw: String): Pair<String, Boolean> {
        val twoTrailingSpaces = raw.endsWith("  ")
        val trimmedEnd = raw.trimEnd()
        val trailingBackslash = !twoTrailingSpaces &&
            trimmedEnd.endsWith("\\") &&
            !trimmedEnd.endsWith("\\\\")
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

    private val HEADING_LINE_REGEX = Regex("^(#{1,6})\\s+(.*)$")
    private val ALERT_HEADER_REGEX = Regex("^\\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)]\\s*(.*)$", RegexOption.IGNORE_CASE)
    private val NUMBERED_ITEM_REGEX = Regex("^(\\d+)\\.\\s+(.*)$")
    private val TASK_ITEM_PREFIX_REGEX = Regex("^\\[([ xX])](?:\\s+(.*))?$")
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
        if (ch == '\\' && i + 1 < trimmed.length && trimmed[i + 1] == '|') {
            current.append('|')
            i += 2
            continue
        }
        if (ch == '`') {
            var count = 0
            while (i + count < trimmed.length && trimmed[i + count] == '`') count++
            if (inBacktickCount == 0) {
                inBacktickCount = count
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
    if (trimmed.startsWith("|") && start < end && rawCells[start].isBlank()) {
        start++
    }
    if (trimmed.endsWith("|") && !trimmed.endsWith("\\|") && end > start && rawCells[end - 1].isBlank()) {
        end--
    }
    return rawCells.subList(start, end).map { it.trim() }
}

private fun parseTableSeparatorRow(line: String): List<TableColumnAlign>? {
    val trimmed = line.trim()
    if (trimmed.isEmpty() || !trimmed.contains('|')) return null
    val cells = splitTableCells(trimmed)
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
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    imageCacheScopeKey: String = "",
    formatTableTSV: ((MarkdownTableDto) -> String)? = null,
    showInlineGallery: Boolean = true,
) {
    val blocks = remember(markdown) { MarkdownParser.parse(markdown) }
    val galleryRefs = remember(markdown, showInlineGallery, onLoadWorkspaceImage != null) {
        if (showInlineGallery && onLoadWorkspaceImage != null) {
            extractMarkdownGalleryImageRefs(markdown)
        } else {
            emptyList()
        }
    }
    if (galleryRefs.isEmpty() || onLoadWorkspaceImage == null) {
        MarkdownBlockList(
            blocks = blocks,
            modifier = modifier,
            linkContext = linkContext,
            onLinkClick = onLinkClick,
            compactMuted = compactMuted,
            onLoadWorkspaceImage = onLoadWorkspaceImage,
            imageCacheScopeKey = imageCacheScopeKey,
            formatTableTSV = formatTableTSV,
        )
    } else {
        Column(modifier = modifier) {
            MarkdownBlockList(
                blocks = blocks,
                modifier = Modifier.fillMaxWidth(),
                linkContext = linkContext,
                onLinkClick = onLinkClick,
                compactMuted = compactMuted,
                onLoadWorkspaceImage = onLoadWorkspaceImage,
                imageCacheScopeKey = imageCacheScopeKey,
                formatTableTSV = formatTableTSV,
            )
            MarkdownInlineImageGallery(
                refs = galleryRefs,
                linkContext = linkContext,
                onLoadWorkspaceImage = onLoadWorkspaceImage,
                imageCacheScopeKey = imageCacheScopeKey,
                compactMuted = compactMuted,
                modifier = Modifier.fillMaxWidth(),
            )
        }
    }
}

@Composable
private fun MarkdownBlockList(
    blocks: List<MarkdownBlock>,
    modifier: Modifier = Modifier,
    linkContext: MarkdownLinkContext,
    onLinkClick: (MarkdownLinkTarget) -> Unit,
    compactMuted: Boolean,
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    imageCacheScopeKey: String = "",
    formatTableTSV: ((MarkdownTableDto) -> String)? = null,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val baseTextColor = if (compactMuted) colors.textMuted else colors.text
    val bodyStyle = if (compactMuted) {
        SkeinChatTypography.thoughtBody
    } else {
        SkeinChatTypography.body
    }
    val inlineCodeSize = if (compactMuted) {
        SkeinChatTypography.thoughtInlineCodeSize
    } else {
        SkeinChatTypography.inlineCodeSize
    }

    Column(modifier = modifier) {
        blocks.forEachIndexed { index, block ->
            if (index > 0) {
                val prev = blocks[index - 1]
                val gap = when {
                    prev is MarkdownBlock.BulletItem && block is MarkdownBlock.BulletItem ->
                        if (compactMuted) 3.dp else 4.dp
                    block is MarkdownBlock.Heading ->
                        if (compactMuted) 10.dp else 16.dp
                    prev is MarkdownBlock.Heading ->
                        if (compactMuted) 4.dp else 6.dp
                    prev is MarkdownBlock.CodeBlock || block is MarkdownBlock.CodeBlock ||
                        prev is MarkdownBlock.Table || block is MarkdownBlock.Table ||
                        prev is MarkdownBlock.Image || block is MarkdownBlock.Image ||
                        prev is MarkdownBlock.ImageGroup || block is MarkdownBlock.ImageGroup ||
                        prev is MarkdownBlock.Blockquote || block is MarkdownBlock.Blockquote ->
                        if (compactMuted) 8.dp else 10.dp
                    else ->
                        if (compactMuted) 6.dp else 10.dp
                }
                Spacer(modifier = Modifier.height(gap))
            }

            when (block) {
                is MarkdownBlock.Heading -> {
                    val headingColor = if (compactMuted || block.level >= 6) colors.textMuted else colors.text
                    val style = if (compactMuted) {
                        when (block.level) {
                            1, 2 -> SkeinChatTypography.thoughtHeadingLarge
                            else -> SkeinChatTypography.thoughtHeadingSmall
                        }
                    } else {
                        when (block.level) {
                            1 -> SkeinChatTypography.heading1
                            2 -> SkeinChatTypography.heading2
                            else -> SkeinChatTypography.heading3
                        }
                    }
                    val headingInlineCodeSize = if (compactMuted) {
                        SkeinChatTypography.thoughtInlineCodeSize
                    } else {
                        SkeinChatTypography.headingInlineCodeSize(block.level)
                    }
                    val annotated = remember(block.text, colors, linkContext, headingColor, headingInlineCodeSize, onLinkClick) {
                        buildInlineMarkdownAnnotated(
                            input = block.text,
                            colors = colors,
                            linkContext = linkContext,
                            onLinkClick = onLinkClick,
                            baseTextColor = headingColor,
                            inlineCodeFontSize = headingInlineCodeSize,
                        )
                    }
                    SelectionContainer(modifier = Modifier.fillMaxWidth()) {
                        Text(
                            text = annotated,
                            color = headingColor,
                            style = style,
                        )
                    }
                }

                is MarkdownBlock.Paragraph -> {
                    val annotated = remember(block.text, colors, linkContext, baseTextColor, inlineCodeSize, onLinkClick) {
                        buildInlineMarkdownAnnotated(
                            input = block.text,
                            colors = colors,
                            linkContext = linkContext,
                            onLinkClick = onLinkClick,
                            baseTextColor = baseTextColor,
                            inlineCodeFontSize = inlineCodeSize,
                        )
                    }
                    SelectionContainer {
                        Text(
                            text = annotated,
                            color = baseTextColor,
                            style = bodyStyle,
                        )
                    }
                }

                is MarkdownBlock.BulletItem -> {
                    val indentStart = (block.indentLevel.coerceIn(0, 3) * 16).dp
                    val itemTextColor = if (block.checked == true) colors.textMuted else baseTextColor
                    val annotated = remember(block.text, colors, linkContext, itemTextColor, inlineCodeSize, onLinkClick) {
                        buildInlineMarkdownAnnotated(
                            input = block.text,
                            colors = colors,
                            linkContext = linkContext,
                            onLinkClick = onLinkClick,
                            baseTextColor = itemTextColor,
                            inlineCodeFontSize = inlineCodeSize,
                        )
                    }
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(start = indentStart),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalAlignment = Alignment.Top,
                    ) {
                        if (block.checked != null) {
                            Icon(
                                imageVector = if (block.checked) {
                                    Icons.Outlined.CheckBox
                                } else {
                                    Icons.Outlined.CheckBoxOutlineBlank
                                },
                                contentDescription = null,
                                tint = if (block.checked) colors.badgeSuccess else colors.textMuted,
                                modifier = Modifier
                                    .padding(top = if (compactMuted) 2.dp else 3.dp)
                                    .size(if (compactMuted) 14.dp else 16.dp),
                            )
                        } else {
                            val displayMarker = if (block.marker == "•") {
                                when (block.indentLevel) {
                                    0 -> "•"
                                    1 -> "◦"
                                    else -> "▪"
                                }
                            } else {
                                block.marker
                            }
                            Text(
                                text = displayMarker,
                                color = colors.textMuted,
                                style = if (block.marker != "•") {
                                    bodyStyle.copy(fontFeatureSettings = "tnum")
                                } else {
                                    bodyStyle
                                },
                                fontWeight = if (block.marker != "•") FontWeight.Medium else FontWeight.Normal,
                            )
                        }
                        SelectionContainer(modifier = Modifier.weight(1f)) {
                            Text(
                                text = annotated,
                                color = itemTextColor,
                                style = if (block.checked == true) {
                                    bodyStyle.copy(textDecoration = TextDecoration.LineThrough)
                                } else {
                                    bodyStyle
                                },
                            )
                        }
                    }
                }

                is MarkdownBlock.Blockquote -> {
                    MarkdownBlockquoteBlock(
                        block = block,
                        linkContext = linkContext,
                        onLinkClick = onLinkClick,
                        compactMuted = compactMuted,
                        onLoadWorkspaceImage = onLoadWorkspaceImage,
                        imageCacheScopeKey = imageCacheScopeKey,
                        formatTableTSV = formatTableTSV,
                    )
                }

                is MarkdownBlock.HorizontalRule -> {
                    HorizontalDivider(
                        thickness = 0.5.dp,
                        color = if (colors.isDark) colors.textMuted.copy(alpha = 0.28f) else tokens.hairlineBorder,
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(vertical = 8.dp),
                    )
                }

                is MarkdownBlock.Image -> {
                    MarkdownImageBlock(
                        block = block,
                        linkContext = linkContext,
                        onLoadWorkspaceImage = onLoadWorkspaceImage,
                        imageCacheScopeKey = imageCacheScopeKey,
                    )
                }

                is MarkdownBlock.ImageGroup -> {
                    MarkdownImageGroupBlock(
                        block = block,
                        linkContext = linkContext,
                        onLoadWorkspaceImage = onLoadWorkspaceImage,
                        imageCacheScopeKey = imageCacheScopeKey,
                    )
                }

                is MarkdownBlock.Table -> {
                    MarkdownTableBlock(
                        block = block,
                        linkContext = linkContext,
                        onLinkClick = onLinkClick,
                        compactMuted = compactMuted,
                        formatTableTSV = formatTableTSV,
                    )
                }

                is MarkdownBlock.CodeBlock -> {
                    MarkdownCodeBlock(block = block, compactMuted = compactMuted)
                }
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
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    imageCacheScopeKey: String = "",
    formatTableTSV: ((MarkdownTableDto) -> String)? = null,
) {
    val colors = SkeinTheme.colors
    val alertKind = block.alertKind
    if (alertKind != null) {
        val alertStyle = resolveAlertVisual(alertKind, colors)
        val alertLabel = skeinString(alertStyle.titleKey)
        Surface(
            modifier = Modifier.fillMaxWidth(),
            shape = RoundedCornerShape(10.dp),
            color = alertStyle.tint.copy(alpha = if (colors.isDark) 0.10f else 0.06f),
            border = BorderStroke(0.5.dp, alertStyle.tint.copy(alpha = 0.30f)),
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .drawBehind {
                        val barW = 2.5.dp.toPx()
                        drawRoundRect(
                            color = alertStyle.tint,
                            topLeft = Offset(0f, 0f),
                            size = Size(barW, size.height),
                            cornerRadius = CornerRadius(barW / 2f, barW / 2f),
                        )
                    }
                    .padding(start = 14.dp, end = 12.dp, top = 10.dp, bottom = 10.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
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
                        style = if (compactMuted) {
                            SkeinChatTypography.thoughtCalloutTitle
                        } else {
                            SkeinChatTypography.calloutTitle
                        },
                    )
                }
                if (block.blocks.isNotEmpty()) {
                    MarkdownBlockList(
                        blocks = block.blocks,
                        modifier = Modifier.fillMaxWidth(),
                        linkContext = linkContext,
                        onLinkClick = onLinkClick,
                        compactMuted = compactMuted,
                        onLoadWorkspaceImage = onLoadWorkspaceImage,
                        imageCacheScopeKey = imageCacheScopeKey,
                        formatTableTSV = formatTableTSV,
                    )
                }
            }
        }
    } else {
        val railColor = (if (compactMuted) colors.textMuted else colors.text).copy(alpha = 0.32f)
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .drawBehind {
                    val barW = 2.dp.toPx()
                    drawRoundRect(
                        color = railColor,
                        topLeft = Offset(0f, 0f),
                        size = Size(barW, size.height),
                        cornerRadius = CornerRadius(barW / 2f, barW / 2f),
                    )
                }
                .padding(start = 12.dp, top = 2.dp, bottom = 2.dp),
        ) {
            MarkdownBlockList(
                blocks = block.blocks,
                modifier = Modifier.fillMaxWidth(),
                linkContext = linkContext,
                onLinkClick = onLinkClick,
                compactMuted = compactMuted,
                onLoadWorkspaceImage = onLoadWorkspaceImage,
                imageCacheScopeKey = imageCacheScopeKey,
                formatTableTSV = formatTableTSV,
            )
        }
    }
}

private data class AlertVisual(
    val tint: Color,
    val icon: ImageVector,
    val titleKey: String,
)

private fun resolveAlertVisual(kind: MarkdownAlertKind, colors: SkeinColors): AlertVisual =
    when (kind) {
        MarkdownAlertKind.NOTE -> AlertVisual(colors.statusInfo, Icons.Outlined.Info, SkeinStr.markdown_alert_note)
        MarkdownAlertKind.TIP -> AlertVisual(colors.badgeSuccess, Icons.Outlined.Lightbulb, SkeinStr.markdown_alert_tip)
        MarkdownAlertKind.IMPORTANT -> AlertVisual(colors.accent, Icons.Outlined.PriorityHigh, SkeinStr.markdown_alert_important)
        MarkdownAlertKind.WARNING -> AlertVisual(colors.badgeWarning, Icons.Outlined.WarningAmber, SkeinStr.markdown_alert_warning)
        MarkdownAlertKind.CAUTION -> AlertVisual(colors.badgeDeletion, Icons.Outlined.ErrorOutline, SkeinStr.markdown_alert_caution)
    }

private const val IMAGE_GALLERY_INITIAL_VISIBLE_CAP = 8
private const val IMAGE_GALLERY_MAX_PREFETCH = 24
private const val IMAGE_GALLERY_FETCH_BATCH_SIZE = 4

private enum class MarkdownImageLoadState {
    LOADING,
    LOADED,
    FAILED,
}

@Composable
private fun MarkdownImageGroupBlock(
    block: MarkdownBlock.ImageGroup,
    linkContext: MarkdownLinkContext,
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
    val entries = remember(refs, linkContext, imageCacheScopeKey) {
        refs.take(IMAGE_GALLERY_MAX_PREFETCH).mapIndexed { idx, ref ->
            val fetchPath = resolveWorkspaceImageFetchPath(ref.rawUrl, linkContext)
            val cacheKey = if (fetchPath != null) "$imageCacheScopeKey|$fetchPath" else ""
            val entryKey = if (cacheKey.isNotEmpty()) "$idx|$cacheKey" else "$idx|${ref.normalizedPath}"
            ResolvedGalleryEntry(
                ref = ref,
                fetchPath = fetchPath,
                cacheKey = cacheKey,
                entryKey = entryKey,
            )
        }
    }

    val bitmaps = remember(entries) {
        mutableStateMapOf<String, ImageBitmap?>().apply {
            entries.forEach { entry ->
                if (entry.cacheKey.isNotEmpty()) {
                    WorkspaceImageBitmapCache.get(entry.cacheKey)?.let { bmp ->
                        put(entry.entryKey, bmp)
                    }
                }
            }
        }
    }
    val settled = remember(entries) {
        mutableStateMapOf<String, Boolean>().apply {
            entries.forEach { entry ->
                when {
                    entry.cacheKey.isNotEmpty() && WorkspaceImageBitmapCache.get(entry.cacheKey) != null ->
                        put(entry.entryKey, true)
                    entry.fetchPath == null ->
                        put(entry.entryKey, true)
                }
            }
        }
    }

    LaunchedEffect(entries, onLoadWorkspaceImage) {
        val pending = entries.filter { entry ->
            entry.fetchPath != null &&
                entry.cacheKey.isNotEmpty() &&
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
                                WorkspaceImageBitmapCache.putAndDecode(entry.cacheKey, bytes)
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

    // Only render explicit inline images and successfully loaded implicit images so missing/deleted
    // mentions produce zero broken boxes, zero half-empty grid rows, and zero phantom spacing.
    val displayEntries = entries.filter { entry ->
        entry.ref.explicit || bitmaps[entry.entryKey] != null
    }
    if (displayEntries.isEmpty()) return

    var showAll by remember(entries) { mutableStateOf(false) }
    val visibleEntries = if (showAll || displayEntries.size <= IMAGE_GALLERY_INITIAL_VISIBLE_CAP) {
        displayEntries
    } else {
        displayEntries.take(IMAGE_GALLERY_INITIAL_VISIBLE_CAP)
    }
    val remaining = (displayEntries.size - visibleEntries.size).coerceAtLeast(0)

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
            .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
            .clip(RoundedCornerShape(10.dp))
            .clickable(role = Role.Button, onClick = onClick),
        shape = RoundedCornerShape(10.dp),
        color = SkeinTheme.chipBg,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 44.dp)
                .padding(horizontal = 12.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.Center,
        ) {
            Icon(
                imageVector = Icons.Outlined.Image,
                contentDescription = null,
                tint = colors.accent,
                modifier = Modifier.size(16.dp),
            )
            Spacer(modifier = Modifier.width(6.dp))
            Text(
                text = "+$remainingCount ${skeinString(SkeinStr.artifacts_filter_image)}",
                color = colors.accent,
                style = MaterialTheme.typography.labelLarge,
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
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)?,
    imageCacheScopeKey: String,
    compact: Boolean = false,
    hideOnError: Boolean = false,
    modifier: Modifier = Modifier,
) {
    val fetchPath = remember(block.url, linkContext) {
        resolveWorkspaceImageFetchPath(block.url, linkContext)
    }
    val displayPath = remember(block.url, fetchPath) {
        fetchPath ?: normalizeImageReferenceUrl(block.url) ?: block.url.trim()
    }
    val cacheKey = remember(imageCacheScopeKey, fetchPath) {
        if (fetchPath != null) "$imageCacheScopeKey|$fetchPath" else ""
    }
    var bitmap by remember(cacheKey) {
        mutableStateOf<ImageBitmap?>(if (cacheKey.isNotEmpty()) WorkspaceImageBitmapCache.get(cacheKey) else null)
    }
    var loadState by remember(cacheKey, fetchPath, onLoadWorkspaceImage) {
        mutableStateOf(
            when {
                bitmap != null -> MarkdownImageLoadState.LOADED
                fetchPath == null || onLoadWorkspaceImage == null -> MarkdownImageLoadState.FAILED
                else -> MarkdownImageLoadState.LOADING
            },
        )
    }

    LaunchedEffect(cacheKey, fetchPath, onLoadWorkspaceImage) {
        if (bitmap != null) {
            loadState = MarkdownImageLoadState.LOADED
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
                WorkspaceImageBitmapCache.putAndDecode(cacheKey, bytes)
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

    val caption = block.alt.ifBlank { displayPath.substringAfterLast('/').ifBlank { displayPath } }
    MarkdownImageSurfaceCard(
        caption = caption,
        displayPath = displayPath,
        bitmap = bitmap,
        loadState = loadState,
        compact = compact,
        modifier = modifier,
    )
}

@Composable
private fun MarkdownImageSurfaceCard(
    caption: String,
    displayPath: String,
    bitmap: ImageBitmap?,
    loadState: MarkdownImageLoadState,
    compact: Boolean,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    var expanded by remember(displayPath, bitmap) { mutableStateOf(false) }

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
            bitmap = bitmap,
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
                            contentDescription = "Zoom out",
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
                            .clickable(role = Role.Button) { zoom = (zoom + 0.5f).coerceAtMost(3f) },
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.ZoomIn,
                            contentDescription = "Zoom in",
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
                Box(
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState())
                        .verticalScroll(rememberScrollState())
                        .padding(16.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Image(
                        bitmap = bitmap,
                        contentDescription = title,
                        contentScale = ContentScale.Fit,
                        modifier = Modifier
                            .graphicsLayer(scaleX = zoom, scaleY = zoom)
                            .fillMaxWidth(),
                    )
                }
            }
        }
    }
}

@Composable
private fun MarkdownTableBlock(
    block: MarkdownBlock.Table,
    linkContext: MarkdownLinkContext,
    onLinkClick: (MarkdownLinkTarget) -> Unit,
    compactMuted: Boolean,
    formatTableTSV: ((MarkdownTableDto) -> String)? = null,
) {
    if (block.headers.isEmpty()) return
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val clipboard = rememberPlatformClipboard()
    var copiedTsv by remember(block) { mutableStateOf(false) }
    var expanded by remember(block) { mutableStateOf(false) }
    LaunchedEffect(copiedTsv) {
        if (copiedTsv) {
            delay(1500L)
            copiedTsv = false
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

    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(10.dp),
        // Desktop parity: CodeBlockBackground / fenced frames paint Tokens.TrayBg.
        color = tokens.trayBg,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            // Compact flush action toolbar above every table
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 10.dp, end = 4.dp),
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
                    style = SkeinTypographyTokens.monoSmall,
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
                            tint = if (copiedTsv) colors.badgeSuccess else colors.activeControlTint,
                            modifier = Modifier.size(14.dp),
                        )
                        Text(
                            text = skeinString(
                                if (copiedTsv) SkeinStr.table_action_copied_excel else SkeinStr.table_action_copy_excel,
                            ),
                            color = if (copiedTsv) colors.badgeSuccess else colors.activeControlTint,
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
            HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)
            Box(modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp)) {
                MarkdownTableGridContent(
                    block = block,
                    linkContext = linkContext,
                    onLinkClick = onLinkClick,
                    compactMuted = compactMuted,
                )
            }
        }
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
                    Box(
                        modifier = Modifier
                            .weight(1f)
                            .fillMaxWidth()
                            .verticalScroll(rememberScrollState())
                            .padding(12.dp),
                    ) {
                        MarkdownTableGridContent(
                            block = block,
                            linkContext = linkContext,
                            onLinkClick = onLinkClick,
                            compactMuted = false,
                        )
                    }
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
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val baseTextColor = if (compactMuted) colors.textMuted else colors.text
    val cellStyle = if (compactMuted) {
        SkeinChatTypography.thoughtTableCell
    } else {
        SkeinChatTypography.tableCell
    }
    val headerStyle = if (compactMuted) {
        SkeinChatTypography.thoughtTableHeader
    } else {
        SkeinChatTypography.tableHeader
    }
    val inlineCodeSize = if (compactMuted) {
        SkeinChatTypography.thoughtTableInlineCodeSize
    } else {
        SkeinChatTypography.tableInlineCodeSize
    }
    val lastCol = block.headers.lastIndex

    val naturalColWidths = remember(block) {
        block.headers.indices.map { col ->
            val headerLen = estimateCellDisplayUnits(block.headers[col])
            val maxRowLen = block.rows.maxOfOrNull { row ->
                estimateCellDisplayUnits(row.getOrElse(col) { "" })
            } ?: 0
            val units = maxOf(headerLen, maxRowLen)
            (units * 8 + 24).coerceIn(76, 240).dp
        }
    }
    val naturalTotalWidth = remember(naturalColWidths) {
        naturalColWidths.fold(0.dp) { acc, w -> acc + w }
    }

    BoxWithConstraints(modifier = Modifier.fillMaxWidth()) {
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

        Column(
            modifier = Modifier
                .fillMaxWidth()
                .horizontalScroll(rememberScrollState()),
        ) {
            Column(modifier = Modifier.width(resolvedTableWidth)) {
                // Header row (transparent, flush outer edges, crisp hairline rule below)
                Row(verticalAlignment = Alignment.CenterVertically) {
                    block.headers.forEachIndexed { col, headerText ->
                        val align = block.alignments.getOrElse(col) { TableColumnAlign.START }.toTextAlign()
                        val startPad = if (col == 0) 0.dp else 12.dp
                        val endPad = if (col == lastCol) 0.dp else 12.dp
                        val annotated = remember(headerText, colors, linkContext, baseTextColor, inlineCodeSize, onLinkClick) {
                            buildInlineMarkdownAnnotated(
                                input = headerText,
                                colors = colors,
                                linkContext = linkContext,
                                onLinkClick = onLinkClick,
                                baseTextColor = baseTextColor,
                                inlineCodeFontSize = inlineCodeSize,
                            )
                        }
                        SelectionContainer(
                            modifier = Modifier
                                .width(colWidths[col])
                                .padding(start = startPad, end = endPad, top = 8.dp, bottom = 8.dp),
                        ) {
                            Text(
                                text = annotated,
                                color = baseTextColor,
                                style = headerStyle,
                                textAlign = align,
                                modifier = Modifier.fillMaxWidth(),
                            )
                        }
                    }
                }

                HorizontalDivider(
                    thickness = 0.5.dp,
                    color = tokens.hairlineBorder,
                    modifier = Modifier.fillMaxWidth(),
                )

                // Body rows (transparent, top-aligned, subtle horizontal rules only)
                block.rows.forEachIndexed { rowIdx, row ->
                    Row(verticalAlignment = Alignment.Top) {
                        block.headers.indices.forEach { col ->
                            val cellText = row.getOrElse(col) { "" }
                            val align = block.alignments.getOrElse(col) { TableColumnAlign.START }.toTextAlign()
                            val startPad = if (col == 0) 0.dp else 12.dp
                            val endPad = if (col == lastCol) 0.dp else 12.dp
                            val annotated = remember(cellText, colors, linkContext, baseTextColor, inlineCodeSize, onLinkClick) {
                                buildInlineMarkdownAnnotated(
                                    input = cellText,
                                    colors = colors,
                                    linkContext = linkContext,
                                    onLinkClick = onLinkClick,
                                    baseTextColor = baseTextColor,
                                    inlineCodeFontSize = inlineCodeSize,
                                )
                            }
                            SelectionContainer(
                                modifier = Modifier
                                    .width(colWidths[col])
                                    .padding(start = startPad, end = endPad, top = 8.dp, bottom = 8.dp),
                            ) {
                                Text(
                                    text = annotated,
                                    color = baseTextColor,
                                    style = cellStyle,
                                    textAlign = align,
                                    modifier = Modifier.fillMaxWidth(),
                                )
                            }
                        }
                    }
                    if (rowIdx < block.rows.lastIndex) {
                        HorizontalDivider(
                            thickness = 0.5.dp,
                            color = tokens.hairlineBorder.copy(alpha = 0.7f),
                            modifier = Modifier.fillMaxWidth(),
                        )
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

private fun estimateCellDisplayUnits(raw: String): Int {
    val plain = stripMarkdownForPreview(raw)
    var units = 0
    for (ch in plain) {
        units += if (ch.code > 0x2E80) 2 else 1
    }
    return units
}

@Composable
private fun MarkdownCodeBlock(
    block: MarkdownBlock.CodeBlock,
    compactMuted: Boolean = false,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val locale = LocalSkeinLocale.current
    val clipboard = rememberPlatformClipboard()
    var copied by remember(block) { mutableStateOf(false) }
    var softWrap by remember(block) { mutableStateOf(false) }
    val scrollState = rememberScrollState()
    LaunchedEffect(copied) {
        if (copied) {
            delay(1500L)
            copied = false
        }
    }

    val headerLabel = block.title.ifBlank { block.language }
    val wrapContentDesc = if (SkeinStringCatalog.isChineseLocale(locale)) "自动换行" else "Toggle line wrap"
    val copyContentDesc = skeinString(if (copied) SkeinStr.common_copied else SkeinStr.common_copy)
    val frameBorderColor = if (colors.isDark) tokens.hairlineBorder.copy(alpha = 0.45f) else tokens.hairlineBorder

    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(10.dp),
        // Desktop parity: CodeBlockBackground / fenced frames paint Tokens.TrayBg.
        color = tokens.trayBg,
        border = BorderStroke(0.5.dp, frameBorderColor),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            // Seamless flush header inside the same recessed surface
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
            }

            SelectionContainer {
                val bodyModifier = if (softWrap) {
                    Modifier
                        .fillMaxWidth()
                        .padding(top = 4.dp, bottom = 10.dp)
                } else {
                    Modifier
                        .fillMaxWidth()
                        .horizontalScroll(scrollState)
                        .padding(top = 4.dp, bottom = 10.dp)
                }
                Column(modifier = bodyModifier) {
                    val isDiff = block.language.equals("diff", ignoreCase = true)
                    block.lines.forEach { codeLine ->
                        val isAdd = isDiff && codeLine.startsWith("+") && !codeLine.startsWith("+++")
                        val isDel = isDiff && codeLine.startsWith("-") && !codeLine.startsWith("---")
                        val isHunk = isDiff && codeLine.startsWith("@@")
                        val lineColor = when {
                            isAdd -> colors.badgeAddition
                            isDel -> colors.badgeDeletion
                            isHunk -> colors.statusInfo
                            else -> colors.text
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
                            style = if (compactMuted) {
                                SkeinChatTypography.thoughtCodeBlock
                            } else {
                                SkeinChatTypography.codeBlock
                            },
                            softWrap = softWrap,
                            modifier = (if (softWrap) Modifier.fillMaxWidth() else Modifier)
                                .background(lineBg)
                                .padding(horizontal = 12.dp),
                        )
                    }
                }
            }
        }
    }
}

// -----------------------------------------------------------------------------
// Recursive Inline Markdown Parser (Links, File Refs, Code, Bold/Italic/Strike)
// -----------------------------------------------------------------------------

private data class InlineStyleEnv(
    val colors: SkeinColors,
    val linkContext: MarkdownLinkContext,
    val onLinkClick: (MarkdownLinkTarget) -> Unit,
    val baseTextColor: Color,
    val inlineCodeFontSize: TextUnit,
)

private data class ParsedLinkSyntax(
    val label: String,
    val dest: String,
    val nextIndex: Int,
)

private data class InlineMarkdownCacheKey(
    val input: String,
    val colors: SkeinColors,
    val linkContext: MarkdownLinkContext,
    val baseTextColor: Color,
    val inlineCodeFontSize: TextUnit,
)

private class InlineLinkedCacheKey(
    val base: InlineMarkdownCacheKey,
    val onLinkClick: (MarkdownLinkTarget) -> Unit,
) {
    override fun equals(other: Any?): Boolean =
        this === other || (other is InlineLinkedCacheKey && base == other.base && onLinkClick === other.onLinkClick)

    // Hash strictly by immutable `base`: bound function references on mutable receivers
    // (e.g. `mutableList::add`) have unstable hashCodes and value-based equality.
    override fun hashCode(): Int = base.hashCode()
}

internal const val INLINE_PLAIN_CACHE_MAX_ENTRIES: Int = 256
internal const val INLINE_LINKED_CACHE_MAX_ENTRIES: Int = 64

private val inlinePlainMarkdownCache =
    BoundedLruCache<InlineMarkdownCacheKey, AnnotatedString>(INLINE_PLAIN_CACHE_MAX_ENTRIES)
private val inlineLinkedMarkdownCache =
    BoundedLruCache<InlineLinkedCacheKey, AnnotatedString>(INLINE_LINKED_CACHE_MAX_ENTRIES)

internal fun inlineMarkdownCacheSize(): Int =
    inlinePlainMarkdownCache.size() + inlineLinkedMarkdownCache.size()

internal fun clearInlineMarkdownCache() {
    inlinePlainMarkdownCache.clear()
    inlineLinkedMarkdownCache.clear()
}

internal fun buildInlineMarkdownAnnotated(
    input: String,
    colors: SkeinColors,
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
    onLinkClick: (MarkdownLinkTarget) -> Unit = {},
    baseTextColor: Color = colors.text,
    inlineCodeFontSize: TextUnit = SkeinChatTypography.inlineCodeSize,
): AnnotatedString {
    if (input.isEmpty()) return AnnotatedString("")
    val baseKey = InlineMarkdownCacheKey(
        input = input,
        colors = colors,
        linkContext = linkContext,
        baseTextColor = baseTextColor,
        inlineCodeFontSize = inlineCodeFontSize,
    )
    inlinePlainMarkdownCache.get(baseKey)?.let { return it }
    val linkedKey = InlineLinkedCacheKey(base = baseKey, onLinkClick = onLinkClick)
    inlineLinkedMarkdownCache.get(linkedKey)?.let { return it }

    val built = buildAnnotatedString {
        val env = InlineStyleEnv(
            colors = colors,
            linkContext = linkContext,
            onLinkClick = onLinkClick,
            baseTextColor = baseTextColor,
            inlineCodeFontSize = inlineCodeFontSize,
        )
        appendInlineMarkdown(input = input, env = env, insideLink = false, depth = 0)
    }
    if (built.getLinkAnnotations(0, built.length).isEmpty()) {
        inlinePlainMarkdownCache.put(baseKey, built)
    } else {
        inlineLinkedMarkdownCache.put(linkedKey, built)
    }
    return built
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
            color = env.colors.accent,
            fontWeight = FontWeight.Medium,
            textDecoration = TextDecoration.Underline,
        ),
        pressedStyle = SpanStyle(
            color = env.colors.accent,
            fontWeight = FontWeight.Medium,
            textDecoration = TextDecoration.Underline,
            background = env.colors.accent.copy(alpha = if (env.colors.isDark) 0.22f else 0.14f),
        ),
    )

    var i = 0
    while (i < input.length) {
        val ch = input[i]

        // 1. Backslash escape
        if (ch == '\\' && i + 1 < input.length && input[i + 1] in ESCAPABLE_MARKDOWN_CHARS) {
            append(input[i + 1])
            i += 2
            continue
        }

        // 2. Single or multi-backtick inline code span
        if (ch == '`') {
            var tickCount = 0
            while (i + tickCount < input.length && input[i + tickCount] == '`') tickCount++
            val closeStart = findClosingBackticks(input, fromIndex = i + tickCount, tickCount = tickCount)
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
                            color = env.colors.accent,
                            fontWeight = FontWeight.Medium,
                            textDecoration = TextDecoration.Underline,
                            background = env.colors.accent.copy(alpha = if (env.colors.isDark) 0.14f else 0.08f),
                        ),
                        pressedStyle = SpanStyle(
                            fontFamily = FontFamily.Monospace,
                            fontSize = env.inlineCodeFontSize,
                            color = env.colors.accent,
                            fontWeight = FontWeight.Medium,
                            textDecoration = TextDecoration.Underline,
                            background = env.colors.accent.copy(alpha = if (env.colors.isDark) 0.24f else 0.16f),
                        ),
                    )
                    withLink(
                        LinkAnnotation.Clickable(
                            tag = "file:${fileRef.copyTarget}",
                            styles = codeLinkStyles,
                            linkInteractionListener = {
                                env.onLinkClick(MarkdownLinkTarget.FileLink(fileRef))
                            },
                        ),
                    ) {
                        append(code)
                    }
                } else {
                    val codeColor = if (insideLink) env.colors.accent else env.baseTextColor
                    val codeBg = if (insideLink) {
                        env.colors.accent.copy(alpha = if (env.colors.isDark) 0.14f else 0.09f)
                    } else {
                        env.baseTextColor.copy(alpha = 0.09f)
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

        // 3. Markdown image ![alt](url)
        if (ch == '!' && i + 1 < input.length && input[i + 1] == '[') {
            val parsed = parseLinkSyntax(input, startBracket = i + 1)
            if (parsed != null) {
                val alt = parsed.label.trim().ifBlank {
                    parsed.dest.substringAfterLast('/').ifBlank { "image" }
                }
                val target = parseMarkdownLinkTarget(parsed.dest, env.linkContext)
                if (!insideLink && target is MarkdownLinkTarget.WebUrl) {
                    withLink(
                        LinkAnnotation.Clickable(
                            tag = "web:${target.url}",
                            styles = linkStyles,
                            linkInteractionListener = { env.onLinkClick(target) },
                        ),
                    ) {
                        append("[$alt]")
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

        // 4. Markdown link [label](dest) / [label](dest "title") / [label](<dest>)
        if (ch == '[') {
            val parsed = parseLinkSyntax(input, startBracket = i)
            if (parsed != null) {
                val target = parseMarkdownLinkTarget(parsed.dest, env.linkContext)
                if (target != null && !insideLink) {
                    val tag = when (target) {
                        is MarkdownLinkTarget.FileLink -> "file:${target.file.copyTarget}"
                        is MarkdownLinkTarget.WebUrl -> "web:${target.url}"
                        is MarkdownLinkTarget.DeepLink -> "deep:${target.url}"
                    }
                    withLink(
                        LinkAnnotation.Clickable(
                            tag = tag,
                            styles = linkStyles,
                            linkInteractionListener = { env.onLinkClick(target) },
                        ),
                    ) {
                        appendLinkLabel(
                            rawLabel = parsed.label,
                            target = target,
                            env = env,
                            depth = depth + 1,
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

        // 5. Angle-bracket autolinks <https://...>, <http://...>, <mailto:...>, <file:///...>, <skein://...>
        if (ch == '<' && !insideLink) {
            val closeGt = findAutolinkEnd(input, startIndex = i)
            if (closeGt > i + 1) {
                val rawAuto = input.substring(i + 1, closeGt)
                if (isSupportedAutolinkScheme(rawAuto)) {
                    val target = parseMarkdownLinkTarget(rawAuto, env.linkContext)
                    if (target != null) {
                        val display = when (target) {
                            is MarkdownLinkTarget.FileLink -> formatFileLinkDisplayLabel("", target.file)
                            is MarkdownLinkTarget.WebUrl -> target.url.removePrefix("mailto:")
                            is MarkdownLinkTarget.DeepLink -> target.url
                        }
                        val tag = when (target) {
                            is MarkdownLinkTarget.FileLink -> "file:${target.file.copyTarget}"
                            is MarkdownLinkTarget.WebUrl -> "web:${target.url}"
                            is MarkdownLinkTarget.DeepLink -> "deep:${target.url}"
                        }
                        withLink(
                            LinkAnnotation.Clickable(
                                tag = tag,
                                styles = linkStyles,
                                linkInteractionListener = { env.onLinkClick(target) },
                            ),
                        ) {
                            append(display)
                        }
                        i = closeGt + 1
                        continue
                    }
                }
            }
        }

        // 6. Bare http:// or https:// URLs
        if (!insideLink &&
            (input.startsWith("https://", i, ignoreCase = true) ||
                input.startsWith("http://", i, ignoreCase = true)) &&
            (i == 0 || !isAsciiWordChar(input[i - 1]))
        ) {
            val bareUrl = extractBareUrl(input, startIndex = i)
            if (bareUrl != null) {
                val target = MarkdownLinkTarget.WebUrl(bareUrl)
                withLink(
                    LinkAnnotation.Clickable(
                        tag = "web:$bareUrl",
                        styles = linkStyles,
                        linkInteractionListener = { env.onLinkClick(target) },
                    ),
                ) {
                    append(bareUrl)
                }
                i += bareUrl.length
                continue
            }
        }

        // 7. Bold + Italic (***...*** or ___...___)
        if (input.startsWith("***", i) && i + 3 < input.length && !input[i + 3].isWhitespace()) {
            val close = findClosingDelimiter(input, start = i + 3, delimiter = "***")
            if (close > i + 3) {
                withStyle(SpanStyle(fontWeight = FontWeight.Bold, fontStyle = FontStyle.Italic)) {
                    appendInlineMarkdown(input.substring(i + 3, close), env, insideLink, depth + 1)
                }
                i = close + 3
                continue
            }
        }
        if (input.startsWith("___", i) &&
            (i == 0 || !isAsciiWordChar(input[i - 1])) &&
            i + 3 < input.length &&
            !input[i + 3].isWhitespace()
        ) {
            val close = findClosingDelimiter(
                input = input,
                start = i + 3,
                delimiter = "___",
                requireWordBoundaryAfter = true,
            )
            if (close > i + 3) {
                withStyle(SpanStyle(fontWeight = FontWeight.Bold, fontStyle = FontStyle.Italic)) {
                    appendInlineMarkdown(input.substring(i + 3, close), env, insideLink, depth + 1)
                }
                i = close + 3
                continue
            }
        }

        // 8. Bold (**...** or __...__)
        if (input.startsWith("**", i) && i + 2 < input.length && !input[i + 2].isWhitespace()) {
            val close = findClosingDelimiter(input, start = i + 2, delimiter = "**")
            if (close > i + 2) {
                withStyle(SpanStyle(fontWeight = FontWeight.Bold)) {
                    appendInlineMarkdown(input.substring(i + 2, close), env, insideLink, depth + 1)
                }
                i = close + 2
                continue
            }
        }
        if (input.startsWith("__", i) &&
            (i == 0 || !isAsciiWordChar(input[i - 1])) &&
            i + 2 < input.length &&
            !input[i + 2].isWhitespace()
        ) {
            val close = findClosingDelimiter(
                input = input,
                start = i + 2,
                delimiter = "__",
                requireWordBoundaryAfter = true,
            )
            if (close > i + 2) {
                withStyle(SpanStyle(fontWeight = FontWeight.Bold)) {
                    appendInlineMarkdown(input.substring(i + 2, close), env, insideLink, depth + 1)
                }
                i = close + 2
                continue
            }
        }

        // 9. Strikethrough (~~...~~)
        if (input.startsWith("~~", i) && i + 2 < input.length && !input[i + 2].isWhitespace()) {
            val close = findClosingDelimiter(input, start = i + 2, delimiter = "~~")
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

        // 10. Italic (*...* or word-boundary _..._)
        if (ch == '*' &&
            (i + 1 >= input.length || input[i + 1] != '*') &&
            i + 1 < input.length &&
            !input[i + 1].isWhitespace()
        ) {
            val close = findClosingDelimiter(input, start = i + 1, delimiter = "*")
            if (close > i + 1) {
                withStyle(SpanStyle(fontStyle = FontStyle.Italic)) {
                    appendInlineMarkdown(input.substring(i + 1, close), env, insideLink, depth + 1)
                }
                i = close + 1
                continue
            }
        }
        if (ch == '_' &&
            (i == 0 || !isAsciiWordChar(input[i - 1])) &&
            (i + 1 >= input.length || input[i + 1] != '_') &&
            i + 1 < input.length &&
            !input[i + 1].isWhitespace()
        ) {
            val close = findClosingDelimiter(
                input = input,
                start = i + 1,
                delimiter = "_",
                requireWordBoundaryAfter = true,
            )
            if (close > i + 1) {
                withStyle(SpanStyle(fontStyle = FontStyle.Italic)) {
                    appendInlineMarkdown(input.substring(i + 1, close), env, insideLink, depth + 1)
                }
                i = close + 1
                continue
            }
        }

        append(ch)
        i++
    }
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
                    color = env.colors.accent,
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
        appendInlineMarkdown(rawLabel, env, insideLink = true, depth = depth)
        return
    }

    if (rawLabel.isBlank()) {
        val fallback = when (target) {
            is MarkdownLinkTarget.WebUrl -> target.url
            is MarkdownLinkTarget.DeepLink -> target.url
            is MarkdownLinkTarget.FileLink -> target.file.displayPath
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
        if (ch == '*' || ch == '`' || ch == '~' || ch == '\\' || ch == '[' || ch == '<') return true
    }
    return false
}

private fun findClosingBackticks(input: String, fromIndex: Int, tickCount: Int): Int {
    var pos = fromIndex
    while (pos < input.length) {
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

private fun parseLinkSyntax(input: String, startBracket: Int): ParsedLinkSyntax? {
    if (startBracket >= input.length || input[startBracket] != '[') return null
    var pos = startBracket + 1
    var bracketDepth = 1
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
    val dest = destBuilder.toString().trim()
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
        if (c.isWhitespace() || c.code > 0x7E || c == '<' || c == '>' || c == '"' || c == '\'') break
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
    val schemeLen = if (candidate.startsWith("https://", ignoreCase = true)) 8 else 7
    if (candidate.length <= schemeLen + 1) return null
    val hostPart = candidate.substring(schemeLen).substringBefore('/').substringBefore('?').substringBefore('#')
    if (hostPart.isBlank()) return null
    return candidate
}

private fun findClosingDelimiter(
    input: String,
    start: Int,
    delimiter: String,
    requireWordBoundaryAfter: Boolean = false,
): Int {
    val dLen = delimiter.length
    val dChar = delimiter[0]
    var pos = start
    while (pos <= input.length - dLen) {
        val c = input[pos]
        if (c == '\\' && pos + 1 < input.length) {
            pos += 2
            continue
        }
        if (c == '`') {
            var ticks = 0
            while (pos + ticks < input.length && input[pos + ticks] == '`') ticks++
            val close = findClosingBackticks(input, fromIndex = pos + ticks, tickCount = ticks)
            pos = if (close >= 0) close + ticks else pos + ticks
            continue
        }
        if (input.startsWith(delimiter, pos)) {
            var runLen = 0
            while (pos + runLen < input.length && input[pos + runLen] == dChar) runLen++

            if (dLen == 1) {
                // Single '*' or '_': skip exact double delimiter (nested bold), allow single or triple (closing italic + bold)
                if (runLen == 2) {
                    pos += 2
                    continue
                }
            } else if (dLen == 2 && runLen == 3) {
                // For '**bold *italic***', match the trailing '**' so inner '*italic*' closes properly
                pos++
                continue
            }

            if (pos > start && !input[pos - 1].isWhitespace()) {
                val afterIdx = pos + dLen
                if (!requireWordBoundaryAfter || afterIdx >= input.length || !isAsciiWordChar(input[afterIdx])) {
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

private fun isAsciiWordChar(c: Char): Boolean =
    c in 'a'..'z' || c in 'A'..'Z' || c in '0'..'9' || c == '_'

private val ESCAPABLE_MARKDOWN_CHARS = setOf(
    '\\', '`', '*', '_', '{', '}', '[', ']', '(', ')', '#', '+', '-', '.', '!', '|', '~', '<', '>',
)

private val BARE_URL_TRAILING_PUNCT = setOf(
    '.', ',', ';', ':', '!', '?', '。', '，', '；', '：', '！', '？', '、', '”', '’', '」', '』', '】', '》',
)
