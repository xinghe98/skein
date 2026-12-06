package io.github.xinghe98.skein.ui.components

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.rememberPlatformClipboard
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import kotlinx.coroutines.delay

sealed class MarkdownBlock {
    data class Heading(val level: Int, val text: String) : MarkdownBlock()
    data class Paragraph(val text: String) : MarkdownBlock()
    data class BulletItem(val marker: String, val text: String) : MarkdownBlock()
    data class CodeBlock(val language: String, val lines: List<String>) : MarkdownBlock()
}

/**
 * Pure view-layer helper that strips raw Markdown syntax tokens so session digest previews
 * read cleanly as plain prose without exposing `###`, `` ` ``, or `**`.
 */
fun stripMarkdownForPreview(raw: String): String {
    if (raw.isBlank()) return ""
    return raw
        .replace("\r\n", "\n")
        .replace(FENCE_REGEX, " ")
        .lines()
        .map { line ->
            line.trim()
                .replace(HEADING_PREFIX_REGEX, "")
                .replace(LIST_PREFIX_REGEX, "")
                .replace(BLOCKQUOTE_PREFIX_REGEX, "")
        }
        .filter { it.isNotBlank() }
        .joinToString(" ")
        .replace(LINK_REGEX, "$1")
        .replace(INLINE_CODE_REGEX, "$1")
        .replace(BOLD_ASTERISK_REGEX, "$1")
        .replace(BOLD_UNDERSCORE_REGEX, "$1")
        .replace(ITALIC_ASTERISK_REGEX, "$1")
        .replace(WHITESPACE_REGEX, " ")
        .trim()
}

private val FENCE_REGEX = Regex("```[A-Za-z0-9_+.-]*")
private val HEADING_PREFIX_REGEX = Regex("^#{1,6}\\s+")
private val LIST_PREFIX_REGEX = Regex("^(?:[-*+]|\\d+\\.)\\s+")
private val BLOCKQUOTE_PREFIX_REGEX = Regex("^>+\\s*")
private val LINK_REGEX = Regex("\\[([^\\]]+)]\\([^)]+\\)")
private val INLINE_CODE_REGEX = Regex("`([^`]+)`")
private val BOLD_ASTERISK_REGEX = Regex("\\*\\*(.+?)\\*\\*")
private val BOLD_UNDERSCORE_REGEX = Regex("__(.+?)__")
private val ITALIC_ASTERISK_REGEX = Regex("(?<!\\*)\\*([^*]+)\\*(?!\\*)")
private val WHITESPACE_REGEX = Regex("\\s+")

/**
 * Parses subset of Markdown used in agent responses (headings, bullet/ordered lists,
 * fenced code/diff blocks, and inline bold / code spans).
 */
object MarkdownParser {
    fun parse(markdown: String): List<MarkdownBlock> {
        if (markdown.isBlank()) return emptyList()
        val blocks = mutableListOf<MarkdownBlock>()
        val lines = markdown.replace("\r\n", "\n").lines()
        var idx = 0
        val paragraphBuf = mutableListOf<String>()

        fun flushParagraph() {
            if (paragraphBuf.isNotEmpty()) {
                blocks += MarkdownBlock.Paragraph(paragraphBuf.joinToString(" "))
                paragraphBuf.clear()
            }
        }

        while (idx < lines.size) {
            val line = lines[idx]
            val trimmed = line.trimStart()
            if (trimmed.startsWith("```")) {
                flushParagraph()
                val lang = trimmed.removePrefix("```").trim()
                val codeLines = mutableListOf<String>()
                idx++
                while (idx < lines.size && !lines[idx].trimStart().startsWith("```")) {
                    codeLines += lines[idx]
                    idx++
                }
                blocks += MarkdownBlock.CodeBlock(language = lang, lines = codeLines)
                idx++
                continue
            }

            if (trimmed.isBlank()) {
                flushParagraph()
                idx++
                continue
            }

            val headingLevel = when {
                trimmed.startsWith("### ") -> 3
                trimmed.startsWith("## ") -> 2
                trimmed.startsWith("# ") -> 1
                else -> 0
            }
            if (headingLevel > 0) {
                flushParagraph()
                val title = trimmed.drop(headingLevel + 1).trim()
                blocks += MarkdownBlock.Heading(level = headingLevel, text = title)
                idx++
                continue
            }

            if (trimmed.startsWith("- ") || trimmed.startsWith("* ")) {
                flushParagraph()
                blocks += MarkdownBlock.BulletItem(
                    marker = "•",
                    text = trimmed.drop(2).trim(),
                )
                idx++
                continue
            }

            val numberedMatch = NUMBERED_ITEM_REGEX.matchEntire(trimmed)
            if (numberedMatch != null) {
                flushParagraph()
                blocks += MarkdownBlock.BulletItem(
                    marker = "${numberedMatch.groupValues[1]}.",
                    text = numberedMatch.groupValues[2].trim(),
                )
                idx++
                continue
            }

            paragraphBuf += line.trim()
            idx++
        }
        flushParagraph()
        return blocks
    }

    private val NUMBERED_ITEM_REGEX = Regex("^(\\d+)\\.\\s+(.*)$")
}

@Composable
fun MarkdownText(
    markdown: String,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val blocks = remember(markdown) { MarkdownParser.parse(markdown) }

    Column(
        modifier = modifier,
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        blocks.forEach { block ->
            when (block) {
                is MarkdownBlock.Heading -> {
                    val style = when (block.level) {
                        1 -> MaterialTheme.typography.titleLarge
                        2 -> MaterialTheme.typography.titleMedium
                        else -> MaterialTheme.typography.titleSmall.copy(
                            fontSize = 14.sp,
                            lineHeight = 19.sp,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                    SelectionContainer {
                        Text(
                            text = buildInlineMarkdownAnnotated(block.text, colors.text, colors.surfaceHover, colors.accent),
                            color = colors.text,
                            style = style,
                        )
                    }
                }

                is MarkdownBlock.Paragraph -> {
                    SelectionContainer {
                        Text(
                            text = buildInlineMarkdownAnnotated(block.text, colors.text, colors.surfaceHover, colors.accent),
                            color = colors.text,
                            style = MaterialTheme.typography.bodyMedium,
                        )
                    }
                }

                is MarkdownBlock.BulletItem -> {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            text = block.marker,
                            color = colors.accent,
                            style = MaterialTheme.typography.bodyMedium,
                            fontWeight = FontWeight.SemiBold,
                        )
                        SelectionContainer(modifier = Modifier.weight(1f)) {
                            Text(
                                text = buildInlineMarkdownAnnotated(block.text, colors.text, colors.surfaceHover, colors.accent),
                                color = colors.text,
                                style = MaterialTheme.typography.bodyMedium,
                            )
                        }
                    }
                }

                is MarkdownBlock.CodeBlock -> {
                    val clipboard = rememberPlatformClipboard()
                    var copied by remember(block) { mutableStateOf(false) }
                    LaunchedEffect(copied) {
                        if (copied) {
                            delay(1500L)
                            copied = false
                        }
                    }
                    Surface(
                        modifier = Modifier.fillMaxWidth(),
                        shape = RoundedCornerShape(8.dp),
                        color = colors.surfaceInset,
                        border = BorderStroke(1.dp, colors.borderSubtle),
                    ) {
                        Column(modifier = Modifier.fillMaxWidth()) {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .background(colors.surfaceHover)
                                    .padding(start = 10.dp, end = 4.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Text(
                                    text = block.language.ifBlank { "code" },
                                    color = colors.textMuted,
                                    style = SkeinTypographyTokens.monoSmall,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f),
                                )
                                Row(
                                    modifier = Modifier
                                        .defaultMinSize(minWidth = 48.dp, minHeight = 44.dp)
                                        .clickable(role = Role.Button) {
                                            val codeText = block.lines.joinToString("\n")
                                            clipboard.copyText("code", codeText)
                                            copied = true
                                        }
                                        .padding(horizontal = 8.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                                ) {
                                    Icon(
                                        imageVector = if (copied) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                                        contentDescription = skeinString(
                                            if (copied) SkeinStr.common_copied else SkeinStr.common_copy,
                                        ),
                                        tint = if (copied) colors.badgeSuccess else colors.accent,
                                        modifier = Modifier.size(14.dp),
                                    )
                                    Text(
                                        text = skeinString(
                                            if (copied) SkeinStr.common_copied else SkeinStr.common_copy,
                                        ),
                                        color = if (copied) colors.badgeSuccess else colors.accent,
                                        style = SkeinTypographyTokens.monoSmall,
                                        maxLines = 1,
                                        softWrap = false,
                                    )
                                }
                            }
                            SelectionContainer {
                                Column(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .horizontalScroll(rememberScrollState())
                                        .padding(10.dp),
                                ) {
                                    val isDiff = block.language.equals("diff", ignoreCase = true)
                                    block.lines.forEach { codeLine ->
                                        val lineColor = when {
                                            isDiff && codeLine.startsWith("+") && !codeLine.startsWith("+++") ->
                                                colors.badgeAddition
                                            isDiff && codeLine.startsWith("-") && !codeLine.startsWith("---") ->
                                                colors.badgeDeletion
                                            isDiff && codeLine.startsWith("@@") ->
                                                colors.statusInfo
                                            else -> colors.text
                                        }
                                        Text(
                                            text = codeLine.ifEmpty { " " },
                                            color = lineColor,
                                            style = SkeinTypographyTokens.monoMedium,
                                        )
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

internal fun buildInlineMarkdownAnnotated(
    input: String,
    textColor: Color,
    codeBg: Color,
    codeFg: Color,
): AnnotatedString =
    buildAnnotatedString {
        var i = 0
        while (i < input.length) {
            if (input[i] == '`') {
                val end = input.indexOf('`', startIndex = i + 1)
                if (end > i + 1) {
                    val code = input.substring(i + 1, end)
                    val start = length
                    append(code)
                    addStyle(
                        style = SpanStyle(
                            fontFamily = FontFamily.Monospace,
                            background = codeBg,
                            color = codeFg,
                            fontSize = 13.sp,
                        ),
                        start = start,
                        end = length,
                    )
                    i = end + 1
                    continue
                }
            }
            if (i + 1 < input.length && input[i] == '*' && input[i + 1] == '*') {
                val end = input.indexOf("**", startIndex = i + 2)
                if (end > i + 2) {
                    val bold = input.substring(i + 2, end)
                    val start = length
                    append(bold)
                    addStyle(
                        style = SpanStyle(fontWeight = FontWeight.SemiBold, color = textColor),
                        start = start,
                        end = length,
                    )
                    i = end + 2
                    continue
                }
            }
            append(input[i])
            i++
        }
    }
