package io.github.xinghe98.skein.ui.screens.pty

import androidx.compose.animation.animateColorAsState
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
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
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
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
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
import io.github.xinghe98.skein.platform.PlatformLock
import io.github.xinghe98.skein.platform.currentEpochMillis
import io.github.xinghe98.skein.platform.rememberPlatformClipboard
import io.github.xinghe98.skein.protocol.PtyOutputEvent
import io.github.xinghe98.skein.state.ActivePtyState
import io.github.xinghe98.skein.ui.components.SkeinCompactSurface
import io.github.xinghe98.skein.ui.components.SkeinIconTile
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinTonalCircleButton
import io.github.xinghe98.skein.ui.theme.SkeinColors
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTokens
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.emptyFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

@Composable
fun RemotePtySheet(
    ptyState: ActivePtyState,
    onWriteText: (String) -> Unit,
    onWriteBytes: (ByteArray) -> Unit,
    onResize: (Int, Int) -> Unit,
    onClear: () -> Unit,
    onClose: () -> Unit,
    modifier: Modifier = Modifier,
    ptyOutputEvents: Flow<PtyOutputEvent> = emptyFlow(),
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
    val bufferLock = remember(ptyState.ptyId) { PlatformLock() }
    var publishedLines by remember(ptyState.ptyId) { mutableStateOf<List<PtyPublishedLine>>(emptyList()) }
    var lastReportedSize by remember(ptyState.ptyId) { mutableStateOf<Pair<Int, Int>?>(null) }
    val follow = remember(ptyState.ptyId) { PtyFollowState() }
    val resizeDebounceJob = remember(ptyState.ptyId) { arrayOfNulls<Job>(1) }

    var ctrlArmed by remember(ptyState.ptyId) { mutableStateOf(false) }
    var commandInput by remember(ptyState.ptyId) { mutableStateOf("") }

    fun mergePublished(entries: List<AnsiLineEntry>): List<PtyPublishedLine> {
        val prev = publishedLines
        if (entries.isEmpty()) return emptyList()
        val next = ArrayList<PtyPublishedLine>(entries.size)
        for (i in entries.indices) {
            val entry = entries[i]
            val old = prev.getOrNull(i)
            if (old != null && old.lineId == entry.lineId && old.line == entry.line) {
                next.add(old)
            } else {
                next.add(PtyPublishedLine(entry.lineId, entry.line))
            }
        }
        return next
    }

    LaunchedEffect(ptyState.ptyId, ptyOutputEvents) {
        withContext(Dispatchers.Default) {
            var lastPublishMs = 0L
            var dirty = false
            var trailing: Job? = null
            suspend fun publishNow() {
                val entries = bufferLock.withLock { buffer.snapshotEntries() }
                val merged = withContext(Dispatchers.Main.immediate) { mergePublished(entries) }
                withContext(Dispatchers.Main.immediate) {
                    publishedLines = merged
                }
                lastPublishMs = currentEpochMillis()
            }
            fun ensureTrailing() {
                if (trailing?.isActive == true) return
                trailing = launch {
                    while (isActive) {
                        val wait = (PTY_FRAME_INTERVAL_MS - (currentEpochMillis() - lastPublishMs)).coerceAtLeast(0L)
                        if (wait > 0L) delay(wait)
                        if (!dirty) break
                        dirty = false
                        publishNow()
                        if (!dirty) break
                    }
                    trailing = null
                }
            }
            ptyOutputEvents.collect { ev ->
                if (ev.ptyId != ptyState.ptyId) return@collect
                bufferLock.withLock { buffer.feed(ev.data) }
                dirty = true
                val now = currentEpochMillis()
                if (now - lastPublishMs >= PTY_FRAME_INTERVAL_MS && trailing?.isActive != true) {
                    dirty = false
                    publishNow()
                } else {
                    ensureTrailing()
                }
            }
        }
    }

    val listState = rememberLazyListState()
    val isAtBottom by remember(listState) {
        derivedStateOf {
            val info = listState.layoutInfo
            val total = info.totalItemsCount
            if (total <= 0) return@derivedStateOf true
            val lastVisible = info.visibleItemsInfo.lastOrNull()?.index ?: 0
            lastVisible >= (total - 2).coerceAtLeast(0)
        }
    }
    LaunchedEffect(listState) {
        snapshotFlow { listState.isScrollInProgress to isAtBottom }
            .distinctUntilChanged()
            .collect { (scrolling, atBottom) ->
                if (atBottom) {
                    follow.autoFollow = true
                } else if (scrolling && !follow.programmatic) {
                    follow.autoFollow = false
                }
            }
    }
    val tailLineKey = publishedLines.lastOrNull()?.let { it.lineId to it.line.plainText }
    LaunchedEffect(publishedLines.size, tailLineKey) {
        if (follow.autoFollow && publishedLines.isNotEmpty()) {
            follow.programmatic = true
            try {
                listState.scrollToItem(publishedLines.lastIndex)
            } finally {
                follow.programmatic = false
            }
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

    Box(
        modifier = modifier
            .fillMaxSize()
            .background(tokens.backdropScrim)
            .statusBarsPadding()
            .padding(top = 12.dp),
    ) {
        Surface(
            modifier = Modifier.fillMaxSize(),
            shape = RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp),
            color = SkeinTheme.sheetBg,
            shadowElevation = 12.dp,
        ) {
            Column(modifier = Modifier.fillMaxSize()) {
                // Sheet drag indicator pill
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(top = 10.dp, bottom = 4.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Box(
                        modifier = Modifier
                            .width(36.dp)
                            .height(4.dp)
                            .clip(CircleShape)
                            .background(colors.textMuted.copy(alpha = 0.35f)),
                    )
                }

                // Header: terminal tile, title, connection pill, clear, close
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 16.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    SkeinIconTile(
                        icon = Icons.Outlined.Terminal,
                        tint = colors.accent,
                        size = 40.dp,
                        iconSize = 20.dp,
                        cornerRadius = 14.dp,
                    )
                    Column(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(2.dp),
                    ) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Text(
                                text = skeinString(SkeinStr.pty_title),
                                color = colors.text,
                                style = MaterialTheme.typography.titleMedium,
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

                    SkeinTonalCircleButton(
                        icon = Icons.Outlined.DeleteSweep,
                        contentDescription = skeinString(SkeinStr.pty_action_clear),
                        onClick = {
                            haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                            bufferLock.withLock { buffer.clear() }
                            publishedLines = emptyList()
                            onClear()
                        },
                        size = 30.dp,
                        iconSize = 15.dp,
                    )

                    SkeinTonalCircleButton(
                        icon = Icons.Outlined.Close,
                        contentDescription = skeinString(SkeinStr.pty_action_close),
                        onClick = onClose,
                        size = 30.dp,
                        iconSize = 15.dp,
                    )
                }

                if (ptyState.closed && ptyState.closeError.isNotBlank()) {
                    Surface(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 12.dp, vertical = 4.dp),
                        shape = RoundedCornerShape(14.dp),
                        color = lerp(colors.surfaceInset, colors.badgeDeletion, 0.14f),
                    ) {
                        Text(
                            text = ptyState.closeError,
                            color = colors.badgeDeletion,
                            style = SkeinTypographyTokens.monoSmall,
                            maxLines = 2,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                        )
                    }
                }

                // Native monospace terminal viewport (Rounded 16.dp, zero WebView)
                Box(
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxWidth()
                        .padding(horizontal = 12.dp, vertical = 4.dp)
                        .clip(RoundedCornerShape(16.dp))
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
                                val entries = bufferLock.withLock {
                                    buffer.resize(computedCols, computedRows)
                                    buffer.snapshotEntries()
                                }
                                publishedLines = mergePublished(entries)
                                resizeDebounceJob[0]?.cancel()
                                resizeDebounceJob[0] = coroutineScope.launch {
                                    delay(PTY_RESIZE_DEBOUNCE_MS)
                                    if (!ptyState.closed) {
                                        onResize(computedCols, computedRows)
                                    }
                                }
                            }
                        },
                ) {
                    if (publishedLines.isEmpty()) {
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
                                items(
                                    items = publishedLines,
                                    key = { it.lineId },
                                    contentType = { _ -> "pty_line" },
                                ) { entry ->
                                    AnsiTerminalLineText(
                                        line = entry.line,
                                        colors = colors,
                                    )
                                }
                            }
                        }
                    }
                }

                // Bottom tactile CircleShape modifier & key bar + command input
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .navigationBarsPadding()
                        .imePadding()
                        .padding(horizontal = 12.dp, vertical = 10.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .horizontalScroll(rememberScrollState()),
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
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
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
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
                            shape = CircleShape,
                            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                            keyboardActions = KeyboardActions(onSend = { submitInputLine() }),
                            colors = OutlinedTextFieldDefaults.colors(
                                focusedBorderColor = colors.accent,
                                unfocusedBorderColor = if (ctrlArmed) colors.accent else Color.Transparent,
                                focusedContainerColor = colors.surfaceInset,
                                unfocusedContainerColor = colors.surfaceInset,
                            ),
                        )

                        SkeinTonalCircleButton(
                            icon = Icons.AutoMirrored.Outlined.Send,
                            contentDescription = skeinString(SkeinStr.common_send),
                            onClick = { submitInputLine() },
                            enabled = !ptyState.closed,
                            size = 38.dp,
                            iconSize = 17.dp,
                            containerColor = colors.accent,
                            contentColor = colors.accentText,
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

    val annotated = remember(line, colors) {
        buildAnnotatedString {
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
    val reducedMotion = rememberReducedMotion()
    val targetBg = when {
        selected -> colors.accent
        danger -> lerp(colors.surfaceInset, colors.badgeDeletion, 0.16f)
        else -> MaterialTheme.colorScheme.surfaceContainerHigh
    }
    val targetFg = when {
        !enabled -> colors.textMuted
        selected -> colors.accentText
        danger -> colors.badgeDeletion
        else -> colors.text
    }
    val bg by animateColorAsState(
        targetValue = targetBg,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "pty-key-bg",
    )
    val fg by animateColorAsState(
        targetValue = targetFg,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "pty-key-fg",
    )

    SkeinCompactSurface(
        onClick = onClick,
        enabled = enabled,
        modifier = Modifier.alpha(if (enabled) 1f else 0.45f),
        shape = CircleShape,
        color = bg,
        contentColor = fg,
        pressedScale = 0.93f,
    ) {
        Box(
            modifier = Modifier
                .defaultMinSize(minWidth = 36.dp, minHeight = 32.dp)
                .padding(horizontal = 11.dp, vertical = 6.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = label,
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
    SkeinCompactSurface(
        onClick = onClick,
        enabled = enabled,
        modifier = Modifier.alpha(if (enabled) 1f else 0.45f),
        shape = CircleShape,
        color = MaterialTheme.colorScheme.secondaryContainer,
        contentColor = if (enabled) colors.accent else colors.textMuted,
        pressedScale = 0.93f,
    ) {
        Row(
            modifier = Modifier
                .defaultMinSize(minWidth = 40.dp, minHeight = 32.dp)
                .padding(horizontal = 11.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(5.dp),
        ) {
            Icon(
                imageVector = Icons.Outlined.ContentPaste,
                contentDescription = null,
                modifier = Modifier.size(14.dp),
            )
            Text(
                text = skeinString(SkeinStr.pairing_paste_clipboard),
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

private class PtyFollowState {
    var autoFollow: Boolean = true
    var programmatic: Boolean = false
}

private data class PtyPublishedLine(
    val lineId: Long,
    val line: AnsiLine,
)

private const val PTY_FRAME_INTERVAL_MS: Long = 33L
private const val PTY_RESIZE_DEBOUNCE_MS: Long = 120L

private val KEY_ARROW_UP: ByteArray = "\u001B[A".encodeToByteArray()
private val KEY_ARROW_DOWN: ByteArray = "\u001B[B".encodeToByteArray()
private val KEY_ARROW_RIGHT: ByteArray = "\u001B[C".encodeToByteArray()
private val KEY_ARROW_LEFT: ByteArray = "\u001B[D".encodeToByteArray()
