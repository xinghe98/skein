package io.github.xinghe98.skein.ui.components

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.ui.theme.SkeinTheme

sealed class MarkdownBlock {
    data class Heading(val level: Int, val text: String) : MarkdownBlock()
    data class Paragraph(val text: String) : MarkdownBlock()
    data class BulletItem(val marker: String, val text: String) : MarkdownBlock()
    data class CodeBlock(val language: String, val lines: List<String>) : MarkdownBlock()
}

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
                    val fontSize = when (block.level) {
                        1 -> 17.sp
                        2 -> 15.sp
                        else -> 14.sp
                    }
                    Text(
                        text = buildInlineMarkdownAnnotated(block.text, colors.text, colors.surfaceHover, colors.accent),
                        color = colors.text,
                        fontSize = fontSize,
                        fontWeight = FontWeight.SemiBold,
                        lineHeight = (fontSize.value + 5).sp,
                    )
                }

                is MarkdownBlock.Paragraph -> {
                    Text(
                        text = buildInlineMarkdownAnnotated(block.text, colors.text, colors.surfaceHover, colors.accent),
                        color = colors.text,
                        fontSize = 14.sp,
                        lineHeight = 20.sp,
                    )
                }

                is MarkdownBlock.BulletItem -> {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            text = block.marker,
                            color = colors.accent,
                            fontSize = 14.sp,
                            fontWeight = FontWeight.SemiBold,
                        )
                        Text(
                            text = buildInlineMarkdownAnnotated(block.text, colors.text, colors.surfaceHover, colors.accent),
                            color = colors.text,
                            fontSize = 14.sp,
                            lineHeight = 20.sp,
                            modifier = Modifier.weight(1f),
                        )
                    }
                }

                is MarkdownBlock.CodeBlock -> {
                    Surface(
                        modifier = Modifier.fillMaxWidth(),
                        shape = RoundedCornerShape(8.dp),
                        color = colors.headerBg,
                        border = BorderStroke(1.dp, colors.border),
                    ) {
                        Column(modifier = Modifier.fillMaxWidth()) {
                            if (block.language.isNotBlank()) {
                                Text(
                                    text = block.language,
                                    color = colors.textMuted,
                                    fontFamily = FontFamily.Monospace,
                                    fontSize = 10.sp,
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .background(colors.surfaceHover)
                                        .padding(horizontal = 10.dp, vertical = 4.dp),
                                )
                            }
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
                                        fontFamily = FontFamily.Monospace,
                                        fontSize = 12.sp,
                                        lineHeight = 17.sp,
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
