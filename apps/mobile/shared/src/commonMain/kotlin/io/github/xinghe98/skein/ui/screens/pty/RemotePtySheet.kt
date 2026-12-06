package io.github.xinghe98.skein.ui.screens.pty

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Send
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ContentPaste
import androidx.compose.material.icons.outlined.DeleteSweep
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.rememberPlatformClipboard
import io.github.xinghe98.skein.state.ActivePtyState
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.theme.SkeinColors
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTokens
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import kotlinx.coroutines.launch

@Composable
fun RemotePtySheet(
    ptyState: ActivePtyState,
    onWriteText: (String) -> Unit,
    onWriteBytes: (ByteArray) -> Unit,
    onResize: (Int, Int) -> Unit,
    onClear: () -> Unit,
    onClose: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val clipboard = rememberPlatformClipboard()
    val haptics = LocalHapticFeedback.current
    val density = LocalDensity.current
    val coroutineScope = rememberCoroutineScope()
    val textMeasurer = rememberTextMeasurer()

    val buffer = remember(ptyState.ptyId) {
        AnsiScreenBuffer(initialCols = 80, initialRows = 24)
    }
    var consumedCount by remember(ptyState.ptyId) { mutableIntStateOf(0) }
    var lastChunksSnapshot by remember(ptyState.ptyId) { mutableStateOf<List<String>>(emptyList()) }
    var renderVersion by remember(ptyState.ptyId) { mutableIntStateOf(0) }
    var lastReportedSize by remember(ptyState.ptyId) { mutableStateOf<Pair<Int, Int>?>(null) }

    var ctrlArmed by remember(ptyState.ptyId) { mutableStateOf(false) }
    var commandInput by remember(ptyState.ptyId) { mutableStateOf("") }

    // Incrementally consume output chunks without replaying already processed chunks.
    LaunchedEffect(ptyState.ptyId, ptyState.outputChunks) {
        val incoming = ptyState.outputChunks
        when {
            incoming.isEmpty() -> {
                if (consumedCount > 0 || lastChunksSnapshot.isNotEmpty()) {
                    buffer.clear()
                    consumedCount = 0
                    lastChunksSnapshot = emptyList()
                    renderVersion++
                }
            }
            consumedCount == 0 -> {
                incoming.forEach { buffer.feed(it) }
                consumedCount = incoming.size
                lastChunksSnapshot = incoming
                renderVersion++
            }
            incoming.size > consumedCount && isPrefixMatch(lastChunksSnapshot, incoming) -> {
                for (i in consumedCount until incoming.size) {
                    buffer.feed(incoming[i])
                }
                consumedCount = incoming.size
                lastChunksSnapshot = incoming
                renderVersion++
            }
            else -> {
                val shift = findSlidingWindowShift(lastChunksSnapshot, incoming)
                if (shift in 1..incoming.size) {
                    for (i in (incoming.size - shift) until incoming.size) {
                        buffer.feed(incoming[i])
                    }
                } else if (incoming != lastChunksSnapshot) {
                    buffer.clear()
                    incoming.forEach { buffer.feed(it) }
                }
                consumedCount = incoming.size
                lastChunksSnapshot = incoming
                renderVersion++
            }
        }
    }

    val lines = remember(renderVersion) { buffer.snapshotLines() }
    val listState = rememberLazyListState()

    LaunchedEffect(lines.size, renderVersion) {
        if (lines.isNotEmpty()) {
            listState.scrollToItem(lines.lastIndex)
        }
    }

    val cellMetrics = remember(density) {
        val measured = textMeasurer.measure(
            text = "M",
            style = SkeinTypographyTokens.monoSmall,
        )
        val charW = measured.size.width.coerceAtLeast(1)
        val lineH = measured.size.height.coerceAtLeast(1)
        charW to lineH
    }

    fun submitInputLine() {
        if (ptyState.closed) return
        val text = commandInput
        if (ctrlArmed && text.length == 1) {
            val ctrlByte = toControlByte(text[0])
            if (ctrlByte != null) {
                onWriteBytes(byteArrayOf(ctrlByte))
                ctrlArmed = false
                commandInput = ""
                return
            }
        }
        if (text.isEmpty()) {
            onWriteBytes(byteArrayOf(0x0D))
        } else {
            onWriteText("$text\r")
            commandInput = ""
        }
    }

    Surface(
        modifier = modifier.fillMaxSize(),
        color = tokens.popoverBg,
    ) {
        Column(modifier = Modifier.fillMaxSize()) {
            // Top bar: title, connection pill, clear, close
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(colors.headerBg)
                    .padding(horizontal = SkeinTokens.Space3, vertical = SkeinTokens.Space2),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(SkeinTokens.Space2),
            ) {
                Icon(
                    imageVector = Icons.Outlined.Terminal,
                    contentDescription = null,
                    tint = colors.accent,
                    modifier = Modifier.size(18.dp),
                )
                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(SkeinTokens.SpaceHair),
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(SkeinTokens.Space2),
                    ) {
                        Text(
                            text = skeinString(SkeinStr.pty_title),
                            color = colors.text,
                            style = MaterialTheme.typography.titleSmall,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        SkeinPill(
                            label = skeinString(
                                if (ptyState.closed) SkeinStr.pty_disconnected else SkeinStr.pty_connected,
                            ),
                            accentColor = if (ptyState.closed) tokens.statusFailed else tokens.statusDone,
                            monospace = true,
                        )
                    }
                    val subtitle = ptyState.cwd.ifBlank { ptyState.worktreeId }.ifBlank { ptyState.hostId }
                    if (subtitle.isNotBlank()) {
                        Text(
                            text = subtitle,
                            color = colors.textMuted,
                            style = SkeinTypographyTokens.monoSmall,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }

                IconButton(
                    onClick = {
                        haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                        buffer.clear()
                        consumedCount = 0
                        lastChunksSnapshot = emptyList()
                        renderVersion++
                        onClear()
                    },
                    modifier = Modifier.defaultMinSize(minWidth = 44.dp, minHeight = 44.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.DeleteSweep,
                        contentDescription = skeinString(SkeinStr.pty_action_clear),
                        tint = colors.text,
                        modifier = Modifier.size(20.dp),
                    )
                }

                IconButton(
                    onClick = onClose,
                    modifier = Modifier.defaultMinSize(minWidth = 44.dp, minHeight = 44.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Close,
                        contentDescription = skeinString(SkeinStr.pty_action_close),
                        tint = colors.text,
                        modifier = Modifier.size(20.dp),
                    )
                }
            }

            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(1.dp)
                    .background(tokens.hairlineBorder),
            )

            if (ptyState.closed && ptyState.closeError.isNotBlank()) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .background(lerp(colors.surfaceInset, colors.badgeDeletion, 0.14f))
                        .padding(horizontal = SkeinTokens.Space3, vertical = SkeinTokens.Space2),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = ptyState.closeError,
                        color = colors.badgeDeletion,
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }

            // Native monospace terminal viewport (zero WebView)
            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .background(colors.surfaceInset)
                    .onSizeChanged { viewportPx: IntSize ->
                        val padPx = with(density) { (SkeinTokens.Space3 * 2).roundToPx() }
                        val usableW = (viewportPx.width - padPx).coerceAtLeast(cellMetrics.first)
                        val usableH = (viewportPx.height - padPx).coerceAtLeast(cellMetrics.second)
                        val computedCols = (usableW / cellMetrics.first).coerceIn(24, 240)
                        val computedRows = (usableH / cellMetrics.second).coerceIn(8, 120)
                        val nextSize = computedCols to computedRows
                        if (nextSize != lastReportedSize) {
                            lastReportedSize = nextSize
                            buffer.resize(computedCols, computedRows)
                            renderVersion++
                            if (!ptyState.closed) {
                                onResize(computedCols, computedRows)
                            }
                        }
                    },
            ) {
                if (lines.isEmpty()) {
                    Box(
                        modifier = Modifier
                            .fillMaxSize()
                            .padding(SkeinTokens.Space4),
                        contentAlignment = Alignment.CenterStart,
                    ) {
                        Text(
                            text = skeinString(
                                if (ptyState.closed) SkeinStr.pty_disconnected else SkeinStr.pty_connecting,
                            ),
                            color = colors.textMuted,
                            style = SkeinTypographyTokens.monoSmall,
                        )
                    }
                } else {
                    SelectionContainer {
                        LazyColumn(
                            state = listState,
                            modifier = Modifier.fillMaxSize(),
                            contentPadding = PaddingValues(SkeinTokens.Space3),
                        ) {
                            itemsIndexed(
                                items = lines,
                                key = { idx, _ -> idx },
                            ) { _, line ->
                                AnsiTerminalLineText(
                                    line = line,
                                    colors = colors,
                                )
                            }
                        }
                    }
                }
            }

            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(1.dp)
                    .background(tokens.hairlineBorder),
            )

            // Bottom touch modifier & key bar + command input
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(tokens.popoverBg)
                    .navigationBarsPadding()
                    .imePadding()
                    .padding(horizontal = SkeinTokens.Space2, vertical = SkeinTokens.Space2),
                verticalArrangement = Arrangement.spacedBy(SkeinTokens.Space2),
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(SkeinTokens.SpaceTight),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    PtyShortcutKeyButton(
                        label = skeinString(SkeinStr.pty_key_esc),
                        enabled = !ptyState.closed,
                        onClick = {
                            haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                            onWriteBytes(byteArrayOf(0x1B))
                        },
                    )
                    PtyShortcutKeyButton(
                        label = skeinString(SkeinStr.pty_key_tab),
                        enabled = !ptyState.closed,
                        onClick = {
                            haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                            onWriteBytes(byteArrayOf(0x09))
                        },
                    )
                    PtyShortcutKeyButton(
                        label = "Ctrl",
                        selected = ctrlArmed,
                        enabled = !ptyState.closed,
                        onClick = {
                            haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                            ctrlArmed = !ctrlArmed
                        },
                    )
                    PtyShortcutKeyButton(
                        label = skeinString(SkeinStr.pty_key_ctrl_c),
                        enabled = !ptyState.closed,
                        danger = true,
                        onClick = {
                            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                            ctrlArmed = false
                            onWriteBytes(byteArrayOf(0x03))
                        },
                    )
                    PtyShortcutKeyButton(
                        label = skeinString(SkeinStr.pty_key_ctrl_d),
                        enabled = !ptyState.closed,
                        onClick = {
                            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                            ctrlArmed = false
                            onWriteBytes(byteArrayOf(0x04))
                        },
                    )
                    PtyShortcutKeyButton(
                        label = skeinString(SkeinStr.pty_key_up),
                        enabled = !ptyState.closed,
                        onClick = { onWriteBytes(KEY_ARROW_UP) },
                    )
                    PtyShortcutKeyButton(
                        label = skeinString(SkeinStr.pty_key_down),
                        enabled = !ptyState.closed,
                        onClick = { onWriteBytes(KEY_ARROW_DOWN) },
                    )
                    PtyShortcutKeyButton(
                        label = "←",
                        enabled = !ptyState.closed,
                        onClick = { onWriteBytes(KEY_ARROW_LEFT) },
                    )
                    PtyShortcutKeyButton(
                        label = "→",
                        enabled = !ptyState.closed,
                        onClick = { onWriteBytes(KEY_ARROW_RIGHT) },
                    )
                    PtyPasteKeyButton(
                        enabled = !ptyState.closed,
                        onClick = {
                            coroutineScope.launch {
                                val pasted = clipboard.pasteText().orEmpty()
                                if (pasted.isNotEmpty()) {
                                    haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                    onWriteText(pasted)
                                }
                            }
                        },
                    )
                }

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(SkeinTokens.Space2),
                ) {
                    OutlinedTextField(
                        value = commandInput,
                        onValueChange = { next ->
                            if (ctrlArmed && next.length > commandInput.length) {
                                val added = next.last()
                                val ctrlByte = toControlByte(added)
                                if (ctrlByte != null) {
                                    haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                    onWriteBytes(byteArrayOf(ctrlByte))
                                    ctrlArmed = false
                                    commandInput = ""
                                    return@OutlinedTextField
                                }
                            }
                            commandInput = next
                        },
                        enabled = !ptyState.closed,
                        modifier = Modifier.weight(1f),
                        singleLine = true,
                        placeholder = {
                            Text(
                                text = skeinString(SkeinStr.pty_input_placeholder),
                                color = colors.textMuted,
                                style = SkeinTypographyTokens.monoSmall,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        },
                        textStyle = SkeinTypographyTokens.monoMedium.copy(color = colors.text),
                        shape = RoundedCornerShape(SkeinTokens.RadiusLG),
                        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                        keyboardActions = KeyboardActions(onSend = { submitInputLine() }),
                        colors = OutlinedTextFieldDefaults.colors(
                            focusedBorderColor = colors.accent,
                            unfocusedBorderColor = if (ctrlArmed) colors.accent else colors.borderControl,
                            focusedContainerColor = colors.surfaceInset,
                            unfocusedContainerColor = colors.surfaceInset,
                        ),
                    )

                    Button(
                        onClick = { submitInputLine() },
                        enabled = !ptyState.closed,
                        modifier = Modifier.defaultMinSize(minWidth = 48.dp, minHeight = 48.dp),
                        shape = RoundedCornerShape(SkeinTokens.RadiusLG),
                        contentPadding = PaddingValues(horizontal = SkeinTokens.Space3, vertical = SkeinTokens.Space2),
                        colors = skeinPrimaryButtonColors(),
                    ) {
                        Icon(
                            imageVector = Icons.AutoMirrored.Outlined.Send,
                            contentDescription = skeinString(SkeinStr.common_send),
                            modifier = Modifier.size(18.dp),
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun AnsiTerminalLineText(
    line: AnsiLine,
    colors: SkeinColors,
) {
    if (line.spans.isEmpty()) {
        Text(
            text = " ",
            style = SkeinTypographyTokens.monoSmall,
            color = colors.text,
            softWrap = false,
            maxLines = 1,
        )
        return
    }

    val annotated = buildAnnotatedString {
        line.spans.forEach { span ->
            val fg = resolveAnsiForegroundColor(span.style.fgColorIndex, colors)
            withStyle(
                SpanStyle(
                    color = fg,
                    fontWeight = if (span.style.bold) FontWeight.Bold else FontWeight.Normal,
                ),
            ) {
                append(span.text)
            }
        }
    }
    Text(
        text = annotated,
        style = SkeinTypographyTokens.monoSmall,
        softWrap = false,
        maxLines = 1,
    )
}

@Composable
private fun PtyShortcutKeyButton(
    label: String,
    enabled: Boolean,
    selected: Boolean = false,
    danger: Boolean = false,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val containerColor = when {
        selected -> lerp(colors.surface, colors.accent, 0.20f)
        danger -> lerp(colors.surface, colors.badgeDeletion, 0.12f)
        else -> colors.surface
    }
    val borderColor = when {
        !enabled -> tokens.hairlineBorder
        selected -> colors.accent
        danger -> colors.badgeDeletion.copy(alpha = 0.65f)
        else -> colors.borderControl
    }
    val textColor = when {
        !enabled -> colors.textMuted
        selected -> colors.accent
        danger -> colors.badgeDeletion
        else -> colors.text
    }

    Surface(
        onClick = onClick,
        enabled = enabled,
        modifier = Modifier.defaultMinSize(minWidth = 44.dp, minHeight = 44.dp),
        shape = RoundedCornerShape(SkeinTokens.RadiusLG),
        color = containerColor,
        border = BorderStroke(1.dp, borderColor),
    ) {
        Box(
            modifier = Modifier.padding(horizontal = SkeinTokens.SpaceSnug, vertical = SkeinTokens.Space2),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = label,
                color = textColor,
                style = SkeinTypographyTokens.monoSmall,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                softWrap = false,
            )
        }
    }
}

@Composable
private fun PtyPasteKeyButton(
    enabled: Boolean,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        onClick = onClick,
        enabled = enabled,
        modifier = Modifier.defaultMinSize(minWidth = 44.dp, minHeight = 44.dp),
        shape = RoundedCornerShape(SkeinTokens.RadiusLG),
        color = colors.surface,
        border = BorderStroke(1.dp, if (enabled) colors.borderControl else tokens.hairlineBorder),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = SkeinTokens.SpaceSnug, vertical = SkeinTokens.Space2),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(SkeinTokens.Space1),
        ) {
            Icon(
                imageVector = Icons.Outlined.ContentPaste,
                contentDescription = null,
                tint = if (enabled) colors.accent else colors.textMuted,
                modifier = Modifier.size(14.dp),
            )
            Text(
                text = skeinString(SkeinStr.pairing_paste_clipboard),
                color = if (enabled) colors.accent else colors.textMuted,
                style = SkeinTypographyTokens.monoSmall,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                softWrap = false,
            )
        }
    }
}

private fun resolveAnsiForegroundColor(index: Int?, colors: SkeinColors): Color {
    val tokens = colors.tokens
    return when (index) {
        null -> colors.text
        0 -> colors.textMuted
        1 -> colors.badgeDeletion
        2 -> colors.badgeAddition
        3 -> colors.badgeWarning
        4 -> colors.statusInfo
        5 -> colors.statusSteer
        6 -> colors.statusRelay
        7 -> colors.text
        8 -> tokens.mutedFileText
        9 -> tokens.statusFailed
        10 -> tokens.statusDone
        11 -> tokens.effortHigh
        12 -> tokens.statusWorking
        13 -> colors.accent
        14 -> tokens.effortMedium
        15 -> colors.text
        else -> colors.text
    }
}

private fun toControlByte(ch: Char): Byte? =
    when (ch) {
        in 'a'..'z' -> (ch.code - 'a'.code + 1).toByte()
        in 'A'..'Z' -> (ch.code - 'A'.code + 1).toByte()
        '@' -> 0x00.toByte()
        '[' -> 0x1B.toByte()
        '\\' -> 0x1C.toByte()
        ']' -> 0x1D.toByte()
        '^' -> 0x1E.toByte()
        '_' -> 0x1F.toByte()
        else -> null
    }

private fun isPrefixMatch(prefix: List<String>, full: List<String>): Boolean {
    if (prefix.size > full.size) return false
    for (i in prefix.indices) {
        if (prefix[i] != full[i]) return false
    }
    return true
}

private fun findSlidingWindowShift(prev: List<String>, next: List<String>): Int {
    if (prev.isEmpty() || next.isEmpty() || prev.size != next.size) return -1
    val n = prev.size
    val maxShift = minOf(n, 32)
    for (shift in 1..maxShift) {
        var matches = true
        for (i in 0 until (n - shift)) {
            if (prev[i + shift] != next[i]) {
                matches = false
                break
            }
        }
        if (matches) return shift
    }
    return -1
}

private val KEY_ARROW_UP: ByteArray = "\u001B[A".encodeToByteArray()
private val KEY_ARROW_DOWN: ByteArray = "\u001B[B".encodeToByteArray()
private val KEY_ARROW_RIGHT: ByteArray = "\u001B[C".encodeToByteArray()
private val KEY_ARROW_LEFT: ByteArray = "\u001B[D".encodeToByteArray()
