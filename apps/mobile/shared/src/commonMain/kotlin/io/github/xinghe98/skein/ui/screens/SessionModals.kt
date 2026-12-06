package io.github.xinghe98.skein.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.CallMade
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.rememberPlatformClipboard
import io.github.xinghe98.skein.protocol.ContextHandoffPacket
import io.github.xinghe98.skein.protocol.FileOverlap
import io.github.xinghe98.skein.protocol.HarnessInfo
import io.github.xinghe98.skein.protocol.MemoryRecord
import io.github.xinghe98.skein.protocol.PeerMessage
import io.github.xinghe98.skein.protocol.PeerPresence
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.ui.components.PeerCard
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.harnessGlyph
import io.github.xinghe98.skein.ui.components.harnessShortName
import io.github.xinghe98.skein.ui.components.skeinOutlinedButtonColors
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.theme.RadiusCard
import io.github.xinghe98.skein.ui.theme.RadiusComposer
import io.github.xinghe98.skein.ui.theme.RadiusLG
import io.github.xinghe98.skein.ui.theme.RadiusMD
import io.github.xinghe98.skein.ui.theme.RadiusSM
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.Space4
import io.github.xinghe98.skein.ui.theme.SpaceHair
import io.github.xinghe98.skein.ui.theme.SpaceTight
import kotlinx.coroutines.delay

private val HANDOFF_HARNESS_OPTIONS = listOf(
    ProtocolConstants.HARNESS_CODEX,
    ProtocolConstants.HARNESS_OMP,
    ProtocolConstants.HARNESS_OPENCODE,
    ProtocolConstants.HARNESS_AGY,
)

// -----------------------------------------------------------------------------
// 1. Portable Context Handoff Preview Sheet
// -----------------------------------------------------------------------------

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun HandoffPreviewSheet(
    session: Session,
    harnesses: List<HarnessInfo>,
    preview: ContextHandoffPacket?,
    onRequestPreview: (targetHarness: String) -> Unit,
    onSwitchHarness: (targetHarness: String, defaultModel: String, defaultEffort: String) -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val clipboard = rememberPlatformClipboard()

    val defaultTarget = remember(session.id, session.harness, harnesses) {
        val current = session.harness.lowercase()
        harnesses.firstOrNull { it.available && it.kind.lowercase() != current }?.kind
            ?: HANDOFF_HARNESS_OPTIONS.firstOrNull { it != current }
            ?: ProtocolConstants.HARNESS_CODEX
    }
    var targetHarness by rememberSaveable(session.id) { mutableStateOf(defaultTarget) }
    var copied by remember { mutableStateOf(false) }

    LaunchedEffect(session.id, targetHarness) {
        onRequestPreview(targetHarness)
    }
    LaunchedEffect(copied) {
        if (copied) {
            delay(1500L)
            copied = false
        }
    }

    val targetHarnessInfo = harnesses.firstOrNull { it.kind.equals(targetHarness, ignoreCase = true) }
    val targetDefaultModel = targetHarnessInfo?.models?.firstOrNull { it.default }
        ?: targetHarnessInfo?.models?.firstOrNull()

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = RadiusComposer, topEnd = RadiusComposer),
        containerColor = tokens.popoverBg,
        contentColor = colors.text,
        scrimColor = tokens.backdropScrim,
        dragHandle = { BottomSheetDefaults.DragHandle(color = colors.borderControl) },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = Space4, vertical = Space2),
            verticalArrangement = Arrangement.spacedBy(Space3),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = skeinString(SkeinStr.handoff_title),
                        color = colors.text,
                        style = MaterialTheme.typography.titleMedium,
                    )
                    Text(
                        text = skeinString(SkeinStr.handoff_subtitle),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
                IconButton(
                    onClick = onDismiss,
                    modifier = Modifier.size(40.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Close,
                        contentDescription = skeinString(SkeinStr.common_close),
                        tint = colors.textMuted,
                    )
                }
            }

            // Target harness chips
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(Space2),
            ) {
                HANDOFF_HARNESS_OPTIONS.forEach { kind ->
                    val selected = kind.equals(targetHarness, ignoreCase = true)
                    val isCurrent = kind.equals(session.harness, ignoreCase = true)
                    Surface(
                        modifier = Modifier
                            .defaultMinSize(minHeight = 40.dp)
                            .clip(RoundedCornerShape(RadiusMD))
                            .clickable(role = Role.RadioButton) { targetHarness = kind },
                        shape = RoundedCornerShape(RadiusMD),
                        color = if (selected) tokens.menuSelectedBg else Color.Transparent,
                        border = BorderStroke(
                            1.dp,
                            if (selected) tokens.activeBorder else tokens.hairlineBorder,
                        ),
                    ) {
                        Row(
                            modifier = Modifier.padding(horizontal = Space3, vertical = Space2),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(Space1),
                        ) {
                            Text(
                                text = harnessGlyph(kind),
                                color = if (selected) colors.accent else colors.textMuted,
                                style = SkeinTypographyTokens.monoSmall,
                            )
                            Text(
                                text = harnessShortName(kind),
                                color = if (selected) colors.text else colors.textMuted,
                                style = MaterialTheme.typography.labelMedium,
                                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                            )
                            if (isCurrent) {
                                SkeinPill(
                                    label = skeinString(SkeinStr.model_in_use_badge),
                                    accentColor = colors.textMuted,
                                )
                            }
                        }
                    }
                }
            }

            if (preview == null) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(vertical = Space4),
                    verticalArrangement = Arrangement.spacedBy(Space2),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    LinearProgressIndicator(
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(4.dp),
                        color = colors.accent,
                        trackColor = tokens.hairlineBorder,
                    )
                    Text(
                        text = skeinString(SkeinStr.common_loading),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
            } else {
                // Source -> Target + token/item budget card
                Surface(
                    modifier = Modifier.fillMaxWidth(),
                    shape = RoundedCornerShape(RadiusLG),
                    color = colors.surfaceInset,
                    border = BorderStroke(1.dp, tokens.hairlineBorder),
                ) {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(Space3),
                        verticalArrangement = Arrangement.spacedBy(Space1),
                    ) {
                        val src = preview.sourceHarness.ifBlank { session.harness }
                        val dst = preview.targetHarness.ifBlank { targetHarness }
                        Text(
                            text = "${harnessGlyph(src)} ${harnessShortName(src)} → ${harnessGlyph(dst)} ${harnessShortName(dst)}",
                            color = colors.text,
                            style = SkeinTypographyTokens.monoMedium,
                            fontWeight = FontWeight.SemiBold,
                        )
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(Space2),
                        ) {
                            SkeinPill(
                                label = skeinString(
                                    SkeinStr.handoff_tokens_summary,
                                    preview.estimatedTokens,
                                    preview.tokenCap,
                                    preview.includedItems,
                                ),
                                accentColor = colors.accent,
                                monospace = true,
                            )
                            if (preview.omittedItems > 0) {
                                Text(
                                    text = "-${preview.omittedItems}",
                                    color = colors.textMuted,
                                    style = SkeinTypographyTokens.monoSmall,
                                )
                            }
                        }
                    }
                }

                if (preview.changedFiles.isNotEmpty()) {
                    Column(verticalArrangement = Arrangement.spacedBy(Space1)) {
                        Text(
                            text = skeinString(SkeinStr.handoff_changed_files_label),
                            color = colors.textMuted,
                            style = SkeinTypographyTokens.monoSmall,
                            fontWeight = FontWeight.SemiBold,
                        )
                        FlowRow(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                            verticalArrangement = Arrangement.spacedBy(Space1),
                        ) {
                            preview.changedFiles.forEach { file ->
                                Surface(
                                    shape = RoundedCornerShape(RadiusSM),
                                    color = colors.surfaceInset,
                                    border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                                ) {
                                    Text(
                                        text = file,
                                        color = colors.text,
                                        style = SkeinTypographyTokens.monoSmall,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                        modifier = Modifier.padding(horizontal = SpaceTight, vertical = 3.dp),
                                    )
                                }
                            }
                        }
                    }
                }

                Column(verticalArrangement = Arrangement.spacedBy(Space1)) {
                    Text(
                        text = skeinString(SkeinStr.handoff_prompt_preview_label),
                        color = colors.textMuted,
                        style = SkeinTypographyTokens.monoSmall,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Surface(
                        modifier = Modifier
                            .fillMaxWidth()
                            .heightIn(min = 110.dp, max = 210.dp),
                        shape = RoundedCornerShape(RadiusLG),
                        color = colors.surfaceInset,
                        border = BorderStroke(1.dp, tokens.hairlineBorder),
                    ) {
                        Box(
                            modifier = Modifier
                                .fillMaxWidth()
                                .verticalScroll(rememberScrollState())
                                .padding(Space3),
                        ) {
                            SelectionContainer {
                                Text(
                                    text = preview.promptText.ifBlank { preview.originalRequest },
                                    color = colors.text,
                                    style = SkeinTypographyTokens.monoSmall,
                                )
                            }
                        }
                    }
                }

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(Space2),
                ) {
                    OutlinedButton(
                        onClick = {
                            val textToCopy = preview.promptText.ifBlank { preview.originalRequest }
                            clipboard.copyText("handoff", textToCopy)
                            copied = true
                        },
                        modifier = Modifier
                            .weight(1f)
                            .defaultMinSize(minHeight = 48.dp),
                        shape = RoundedCornerShape(RadiusLG),
                        border = BorderStroke(1.dp, colors.borderControl),
                        colors = skeinOutlinedButtonColors(
                            contentColor = if (copied) tokens.statusDone else colors.text,
                        ),
                    ) {
                        Icon(
                            imageVector = if (copied) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                            contentDescription = null,
                            modifier = Modifier.size(16.dp),
                        )
                        Spacer(modifier = Modifier.width(Space1))
                        Text(
                            text = skeinString(if (copied) SkeinStr.common_copied else SkeinStr.common_copy),
                            style = MaterialTheme.typography.labelMedium,
                        )
                    }

                    val canSwitch = !targetHarness.equals(session.harness, ignoreCase = true)
                    Button(
                        onClick = {
                            onSwitchHarness(
                                targetHarness,
                                targetDefaultModel?.id.orEmpty(),
                                targetDefaultModel?.reasoningEffort.orEmpty(),
                            )
                            onDismiss()
                        },
                        enabled = canSwitch,
                        modifier = Modifier
                            .weight(1f)
                            .defaultMinSize(minHeight = 48.dp),
                        shape = RoundedCornerShape(RadiusLG),
                        colors = skeinPrimaryButtonColors(
                            containerColor = colors.accent,
                            contentColor = colors.accentText,
                        ),
                    ) {
                        Text(
                            text = skeinString(SkeinStr.handoff_apply_switch),
                            style = MaterialTheme.typography.labelMedium,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
            }

            Spacer(modifier = Modifier.height(Space1))
        }
    }
}

// -----------------------------------------------------------------------------
// 2. Peer Presence, Overlaps & Messages Sheet
// -----------------------------------------------------------------------------

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PeerPresenceSheet(
    session: Session,
    sessions: List<Session>,
    peerPresences: Map<String, PeerPresence>,
    peerOverlaps: List<FileOverlap>,
    peerMessages: List<PeerMessage>,
    onRefresh: () -> Unit,
    onJumpToSession: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    LaunchedEffect(session.id) {
        onRefresh()
    }

    val projectPeers = remember(peerPresences, session.projectId) {
        peerPresences.values
            .filter { session.projectId.isBlank() || it.projectId == session.projectId }
            .sortedByDescending { it.sessionId == session.id }
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = RadiusComposer, topEnd = RadiusComposer),
        containerColor = tokens.popoverBg,
        contentColor = colors.text,
        scrimColor = tokens.backdropScrim,
        dragHandle = { BottomSheetDefaults.DragHandle(color = colors.borderControl) },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .padding(horizontal = Space4, vertical = Space2),
            verticalArrangement = Arrangement.spacedBy(Space2),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(Space2),
            ) {
                Text(
                    text = skeinString(SkeinStr.settings_peer_section),
                    color = colors.text,
                    style = MaterialTheme.typography.titleMedium,
                    modifier = Modifier.weight(1f),
                )
                IconButton(
                    onClick = onRefresh,
                    modifier = Modifier.size(40.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Refresh,
                        contentDescription = skeinString(SkeinStr.common_refresh),
                        tint = colors.textMuted,
                    )
                }
                IconButton(
                    onClick = onDismiss,
                    modifier = Modifier.size(40.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Close,
                        contentDescription = skeinString(SkeinStr.common_close),
                        tint = colors.textMuted,
                    )
                }
            }

            LazyColumn(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(min = 200.dp, max = 440.dp),
                verticalArrangement = Arrangement.spacedBy(Space2),
                contentPadding = PaddingValues(bottom = Space3),
            ) {
                if (peerOverlaps.isNotEmpty()) {
                    items(peerOverlaps, key = { "ov-${it.filePath}-${it.detectedAt}" }) { overlap ->
                        Surface(
                            modifier = Modifier.fillMaxWidth(),
                            shape = RoundedCornerShape(RadiusCard),
                            color = lerp(tokens.cardBg, tokens.statusApproval, 0.10f),
                            border = BorderStroke(1.dp, tokens.statusApproval),
                        ) {
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(Space3),
                                verticalArrangement = Arrangement.spacedBy(SpaceTight),
                            ) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                                ) {
                                    Icon(
                                        imageVector = Icons.Outlined.WarningAmber,
                                        contentDescription = null,
                                        tint = tokens.statusApproval,
                                        modifier = Modifier.size(16.dp),
                                    )
                                    Text(
                                        text = skeinString(SkeinStr.peer_overlap_warning, overlap.filePath),
                                        color = tokens.statusApproval,
                                        style = SkeinTypographyTokens.monoSmall,
                                        fontWeight = FontWeight.SemiBold,
                                        modifier = Modifier.weight(1f),
                                    )
                                }
                                if (overlap.branches.isNotEmpty()) {
                                    Text(
                                        text = overlap.branches.joinToString(" · "),
                                        color = colors.textMuted,
                                        style = SkeinTypographyTokens.monoSmall,
                                    )
                                }
                                val siblingIds = overlap.sessionIds.filter { it != session.id }
                                if (siblingIds.isNotEmpty()) {
                                    FlowRow(
                                        horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                                        verticalArrangement = Arrangement.spacedBy(Space1),
                                    ) {
                                        siblingIds.forEach { sid ->
                                            val title = sessions.firstOrNull { it.id == sid }?.title
                                                ?: peerPresences[sid]?.title
                                                ?: sid
                                            val canJump = sessions.any { it.id == sid }
                                            OutlinedButton(
                                                onClick = {
                                                    if (canJump) {
                                                        onJumpToSession(sid)
                                                        onDismiss()
                                                    }
                                                },
                                                enabled = canJump,
                                                modifier = Modifier.defaultMinSize(minHeight = 36.dp),
                                                shape = RoundedCornerShape(RadiusMD),
                                                border = BorderStroke(1.dp, colors.borderControl),
                                                contentPadding = PaddingValues(horizontal = Space2, vertical = Space1),
                                                colors = skeinOutlinedButtonColors(contentColor = colors.accent),
                                            ) {
                                                Icon(
                                                    imageVector = Icons.AutoMirrored.Outlined.CallMade,
                                                    contentDescription = null,
                                                    modifier = Modifier.size(14.dp),
                                                )
                                                Spacer(modifier = Modifier.width(Space1))
                                                Text(
                                                    text = title,
                                                    style = MaterialTheme.typography.labelSmall,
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
                }

                item(key = "peers-header") {
                    Text(
                        text = skeinString(SkeinStr.peer_presence_section),
                        color = colors.textMuted,
                        style = SkeinTypographyTokens.monoSmall,
                        fontWeight = FontWeight.SemiBold,
                    )
                }

                items(projectPeers, key = { "peer-pres-${it.sessionId}" }) { peer ->
                    val isSelf = peer.sessionId == session.id
                    val canJump = !isSelf && sessions.any { it.id == peer.sessionId }
                    Surface(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(RadiusLG))
                            .then(
                                if (canJump) {
                                    Modifier.clickable(role = Role.Button) {
                                        onJumpToSession(peer.sessionId)
                                        onDismiss()
                                    }
                                } else {
                                    Modifier
                                },
                            ),
                        shape = RoundedCornerShape(RadiusLG),
                        color = if (isSelf) tokens.menuSelectedBg else colors.surfaceInset,
                        border = BorderStroke(
                            1.dp,
                            if (isSelf) tokens.activeBorder else tokens.hairlineBorder,
                        ),
                    ) {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(Space3),
                            verticalArrangement = Arrangement.spacedBy(Space1),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                            ) {
                                Text(
                                    text = harnessGlyph(peer.harness),
                                    color = colors.accent,
                                    style = SkeinTypographyTokens.monoSmall,
                                )
                                Text(
                                    text = peer.title.ifBlank { peer.sessionId },
                                    color = colors.text,
                                    style = MaterialTheme.typography.titleSmall,
                                    fontWeight = FontWeight.Medium,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f),
                                )
                                if (peer.branch.isNotBlank()) {
                                    SkeinPill(
                                        label = "⎇ ${peer.branch}",
                                        accentColor = colors.textMuted,
                                        monospace = true,
                                    )
                                }
                                if (canJump) {
                                    Icon(
                                        imageVector = Icons.AutoMirrored.Outlined.CallMade,
                                        contentDescription = skeinString(SkeinStr.peer_jump_to_thread),
                                        tint = colors.accent,
                                        modifier = Modifier.size(16.dp),
                                    )
                                }
                            }
                            if (peer.currentIntent.isNotBlank()) {
                                Text(
                                    text = peer.currentIntent,
                                    color = colors.textMuted,
                                    style = MaterialTheme.typography.bodySmall,
                                    maxLines = 2,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                            if (peer.touchedFiles.isNotEmpty()) {
                                Text(
                                    text = peer.touchedFiles.joinToString(" · "),
                                    color = colors.textMuted,
                                    style = SkeinTypographyTokens.monoSmall,
                                    maxLines = 2,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }
                    }
                }

                if (peerMessages.isNotEmpty()) {
                    item(key = "peer-msgs-header") {
                        Text(
                            text = skeinString(SkeinStr.peer_card_title),
                            color = colors.textMuted,
                            style = SkeinTypographyTokens.monoSmall,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                    items(peerMessages, key = { "pm-sheet-${it.id}-${it.deliveredSeq}" }) { pm ->
                        PeerCard(
                            message = pm,
                            currentSessionId = session.id,
                            sessions = sessions,
                            peerPresences = peerPresences,
                            onJumpToSession = { targetSid ->
                                onJumpToSession(targetSid)
                                onDismiss()
                            },
                        )
                    }
                }
            }
        }
    }
}

// -----------------------------------------------------------------------------
// 3. Structured Memories Drawer Sheet
// -----------------------------------------------------------------------------

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun MemoriesSheet(
    session: Session,
    memories: List<MemoryRecord>,
    onRefresh: (scope: String) -> Unit,
    onUpsertMemory: (scope: String, key: String, content: String, tags: List<String>) -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    var activeScope by rememberSaveable(session.id) { mutableStateOf("project") }
    var draftKey by rememberSaveable(session.id) { mutableStateOf("") }
    var draftContent by rememberSaveable(session.id) { mutableStateOf("") }
    var draftTags by rememberSaveable(session.id) { mutableStateOf("") }

    LaunchedEffect(session.id, activeScope) {
        onRefresh(activeScope)
    }

    val filteredMemories = remember(memories, activeScope, session.id) {
        memories.filter { rec ->
            when (activeScope) {
                "session" -> rec.scope.equals("session", ignoreCase = true) &&
                    (rec.sessionId.isBlank() || rec.sessionId == session.id)
                else -> rec.scope.isBlank() || rec.scope.equals("project", ignoreCase = true)
            }
        }
    }

    val canSave = draftKey.trim().isNotEmpty() && draftContent.trim().isNotEmpty()

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = RadiusComposer, topEnd = RadiusComposer),
        containerColor = tokens.popoverBg,
        contentColor = colors.text,
        scrimColor = tokens.backdropScrim,
        dragHandle = { BottomSheetDefaults.DragHandle(color = colors.borderControl) },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = Space4, vertical = Space2),
            verticalArrangement = Arrangement.spacedBy(Space2),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(Space2),
            ) {
                Text(
                    text = skeinString(SkeinStr.memories_title),
                    color = colors.text,
                    style = MaterialTheme.typography.titleMedium,
                    modifier = Modifier.weight(1f),
                )
                IconButton(
                    onClick = { onRefresh(activeScope) },
                    modifier = Modifier.size(40.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Refresh,
                        contentDescription = skeinString(SkeinStr.common_refresh),
                        tint = colors.textMuted,
                    )
                }
                IconButton(
                    onClick = onDismiss,
                    modifier = Modifier.size(40.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Close,
                        contentDescription = skeinString(SkeinStr.common_close),
                        tint = colors.textMuted,
                    )
                }
            }

            // Scope filter segmented toggle
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(Space2),
            ) {
                MemoryScopeChip(
                    label = skeinString(SkeinStr.memories_scope_project),
                    selected = activeScope == "project",
                    onClick = { activeScope = "project" },
                    modifier = Modifier.weight(1f),
                )
                MemoryScopeChip(
                    label = skeinString(SkeinStr.memories_scope_session),
                    selected = activeScope == "session",
                    onClick = { activeScope = "session" },
                    modifier = Modifier.weight(1f),
                )
            }

            // Fixed-height 220dp memory list
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(220.dp),
            ) {
                if (filteredMemories.isEmpty()) {
                    Box(
                        modifier = Modifier.fillMaxSize(),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = skeinString(SkeinStr.memories_empty),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodySmall,
                        )
                    }
                } else {
                    LazyColumn(
                        modifier = Modifier.fillMaxSize(),
                        verticalArrangement = Arrangement.spacedBy(SpaceTight),
                    ) {
                        items(filteredMemories, key = { it.id.ifBlank { "${it.scope}:${it.key}" } }) { rec ->
                            Surface(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clip(RoundedCornerShape(RadiusLG))
                                    .clickable {
                                        draftKey = rec.key
                                        draftContent = rec.content
                                        draftTags = rec.tags.joinToString(", ")
                                    },
                                shape = RoundedCornerShape(RadiusLG),
                                color = colors.surfaceInset,
                                border = BorderStroke(1.dp, tokens.hairlineBorder),
                            ) {
                                Column(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .padding(Space3),
                                    verticalArrangement = Arrangement.spacedBy(Space1),
                                ) {
                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                                    ) {
                                        Text(
                                            text = rec.key,
                                            color = colors.accent,
                                            style = SkeinTypographyTokens.monoSmall,
                                            fontWeight = FontWeight.SemiBold,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                            modifier = Modifier.weight(1f),
                                        )
                                        SkeinPill(
                                            label = skeinString(
                                                if (rec.scope.equals("session", ignoreCase = true)) {
                                                    SkeinStr.memories_scope_session
                                                } else {
                                                    SkeinStr.memories_scope_project
                                                },
                                            ),
                                            accentColor = colors.textMuted,
                                        )
                                    }
                                    SelectionContainer {
                                        Text(
                                            text = rec.content,
                                            color = colors.text,
                                            style = MaterialTheme.typography.bodySmall,
                                        )
                                    }
                                    if (rec.tags.isNotEmpty()) {
                                        FlowRow(
                                            horizontalArrangement = Arrangement.spacedBy(Space1),
                                            verticalArrangement = Arrangement.spacedBy(SpaceHair),
                                        ) {
                                            rec.tags.forEach { tag ->
                                                SkeinPill(
                                                    label = "#$tag",
                                                    accentColor = colors.textMuted,
                                                    monospace = true,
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

            // Inline upsert form
            Surface(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(RadiusCard),
                color = colors.surfaceInset,
                border = BorderStroke(1.dp, tokens.hairlineBorder),
            ) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(Space3),
                    verticalArrangement = Arrangement.spacedBy(Space2),
                ) {
                    Text(
                        text = skeinString(SkeinStr.memories_add_title),
                        color = colors.text,
                        style = MaterialTheme.typography.titleSmall,
                        fontWeight = FontWeight.SemiBold,
                    )
                    MemoryTextField(
                        value = draftKey,
                        onValueChange = { draftKey = it },
                        placeholder = skeinString(SkeinStr.memories_key_placeholder),
                        singleLine = true,
                    )
                    MemoryTextField(
                        value = draftContent,
                        onValueChange = { draftContent = it },
                        placeholder = skeinString(SkeinStr.memories_content_placeholder),
                        singleLine = false,
                        minHeight = 64.dp,
                    )
                    MemoryTextField(
                        value = draftTags,
                        onValueChange = { draftTags = it },
                        placeholder = skeinString(SkeinStr.memories_tags_placeholder),
                        singleLine = true,
                    )
                    Button(
                        onClick = {
                            val parsedTags = draftTags
                                .split(',', '，')
                                .map { it.trim() }
                                .filter { it.isNotEmpty() }
                                .distinct()
                            onUpsertMemory(activeScope, draftKey.trim(), draftContent.trim(), parsedTags)
                            draftKey = ""
                            draftContent = ""
                            draftTags = ""
                        },
                        enabled = canSave,
                        modifier = Modifier
                            .fillMaxWidth()
                            .defaultMinSize(minHeight = 44.dp),
                        shape = RoundedCornerShape(RadiusLG),
                        colors = skeinPrimaryButtonColors(
                            containerColor = colors.accent,
                            contentColor = colors.accentText,
                        ),
                    ) {
                        Text(
                            text = skeinString(SkeinStr.memories_save_btn),
                            style = MaterialTheme.typography.labelMedium,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                }
            }

            Spacer(modifier = Modifier.height(Space1))
        }
    }
}

@Composable
private fun MemoryScopeChip(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        modifier = modifier
            .defaultMinSize(minHeight = 40.dp)
            .clip(RoundedCornerShape(RadiusMD))
            .clickable(role = Role.Tab, onClick = onClick),
        shape = RoundedCornerShape(RadiusMD),
        color = if (selected) tokens.menuSelectedBg else Color.Transparent,
        border = BorderStroke(
            1.dp,
            if (selected) tokens.activeBorder else tokens.hairlineBorder,
        ),
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .padding(vertical = Space2),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = label,
                color = if (selected) colors.accent else colors.textMuted,
                style = MaterialTheme.typography.labelMedium,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
            )
        }
    }
}

@Composable
private fun MemoryTextField(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    singleLine: Boolean,
    minHeight: androidx.compose.ui.unit.Dp = 42.dp,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(RadiusMD),
        color = tokens.cardBg,
        border = BorderStroke(1.dp, tokens.hairlineBorder),
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = minHeight)
                .padding(horizontal = Space2, vertical = Space2),
            contentAlignment = Alignment.TopStart,
        ) {
            if (value.isEmpty()) {
                Text(
                    text = placeholder,
                    color = colors.textMuted,
                    style = MaterialTheme.typography.bodySmall,
                )
            }
            BasicTextField(
                value = value,
                onValueChange = onValueChange,
                singleLine = singleLine,
                maxLines = if (singleLine) 1 else 4,
                textStyle = MaterialTheme.typography.bodySmall.copy(color = colors.text),
                cursorBrush = SolidColor(colors.accent),
                modifier = Modifier.fillMaxWidth(),
            )
        }
    }
}
