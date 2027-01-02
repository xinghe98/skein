package io.github.xinghe98.skein.ui.screens

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.interaction.MutableInteractionSource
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
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.CallMade
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.DeleteOutline
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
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
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.rememberPlatformClipboard
import io.github.xinghe98.skein.protocol.ContextHandoffPacket
import io.github.xinghe98.skein.protocol.FileOverlap
import io.github.xinghe98.skein.protocol.HarnessInfo
import io.github.xinghe98.skein.protocol.HarnessRegistry
import io.github.xinghe98.skein.protocol.MemoryRecord
import io.github.xinghe98.skein.protocol.PeerMessage
import io.github.xinghe98.skein.protocol.PeerPresence
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.ui.components.BrandLogo
import io.github.xinghe98.skein.ui.components.PeerCard
import io.github.xinghe98.skein.ui.components.SkeinCompactSurface
import io.github.xinghe98.skein.ui.components.SkeinHarnessTile
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinSegmentedGap
import io.github.xinghe98.skein.ui.components.SkeinSegmentedRow
import io.github.xinghe98.skein.ui.components.SkeinSlidingPillBar
import io.github.xinghe98.skein.ui.components.SkeinTonalCircleButton
import io.github.xinghe98.skein.ui.components.buildUniqueLazyKeys
import io.github.xinghe98.skein.ui.components.harnessShortName
import io.github.xinghe98.skein.ui.components.localizedHarnessShortLabel
import io.github.xinghe98.skein.ui.components.resolveHarnessBrand
import io.github.xinghe98.skein.ui.components.resolvePeerReplyContext
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.components.skeinSegmentShape
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.SpaceHair
import io.github.xinghe98.skein.ui.theme.SpaceTight
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.skeinPressScale
import kotlinx.coroutines.delay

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
    val reducedMotion = rememberReducedMotion()
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val clipboard = rememberPlatformClipboard()

    val harnessOptions = remember(harnesses) {
        HarnessRegistry.effectiveStructuredHarnesses(harnesses)
    }

    val defaultTarget = remember(session.id, session.harness, harnessOptions) {
        val current = HarnessRegistry.normalizeKind(session.harness)
        harnessOptions.firstOrNull { it.available && it.kind != current }?.kind
            ?: harnessOptions.firstOrNull { it.kind != current }?.kind
            ?: harnessOptions.firstOrNull()?.kind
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

    val normalizedTarget = HarnessRegistry.normalizeKind(targetHarness)
    val targetHarnessInfo = harnessOptions.firstOrNull { it.kind == normalizedTarget }
    val targetDefaultModel = targetHarnessInfo?.models?.firstOrNull { it.default }
        ?: targetHarnessInfo?.models?.firstOrNull()
    val selectedHarnessIdx = harnessOptions.indexOfFirst {
        it.kind == normalizedTarget
    }.coerceAtLeast(0)

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 20.dp, topEnd = 20.dp),
        containerColor = SkeinTheme.sheetBg,
        contentColor = colors.text,
        scrimColor = tokens.backdropScrim,
        dragHandle = { BottomSheetDefaults.DragHandle(color = colors.borderControl.copy(alpha = 0.7f)) },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 20.dp, vertical = 4.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 2.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = skeinString(SkeinStr.handoff_title),
                        color = colors.text,
                        style = MaterialTheme.typography.titleLarge,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Spacer(Modifier.height(2.dp))
                    Text(
                        text = skeinString(SkeinStr.handoff_subtitle),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodyMedium,
                    )
                }
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.Close,
                    contentDescription = skeinString(SkeinStr.common_close),
                    onClick = onDismiss,
                    size = 32.dp,
                    iconSize = 17.dp,
                    containerColor = tokens.secondaryBtnBg,
                    contentColor = colors.text,
                )
            }

            // Gliding spring pill switcher for target harness with colored brand logos
            SkeinSlidingPillBar(
                labels = harnessOptions.map { localizedHarnessShortLabel(it.kind, it) },
                selectedIndex = selectedHarnessIdx,
                onSelect = { idx -> targetHarness = harnessOptions[idx].kind },
                leadingIcons = harnessOptions.map { hi ->
                    {
                        BrandLogo(
                            harnessKind = hi.kind,
                            harnessInfo = hi,
                            size = 15.dp,
                        )
                    }
                },
                height = 44.dp,
            )

            AnimatedContent(
                targetState = preview,
                transitionSpec = {
                    fadeIn(SkeinMotion.fastEffectsSpec(reducedMotion)) togetherWith
                        fadeOut(SkeinMotion.fastEffectsSpec(reducedMotion))
                },
                label = "handoff-preview-state",
            ) { currentPreview ->
                if (currentPreview == null) {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(vertical = 24.dp),
                        verticalArrangement = Arrangement.spacedBy(Space2),
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        LinearProgressIndicator(
                            modifier = Modifier
                                .fillMaxWidth(0.6f)
                                .height(3.dp)
                                .clip(CircleShape),
                            color = tokens.primaryBtnBg,
                            trackColor = tokens.hairlineBorder,
                        )
                        Text(
                            text = skeinString(SkeinStr.common_loading),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodySmall,
                        )
                    }
                } else {
                    Column(
                        modifier = Modifier.fillMaxWidth(),
                        verticalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        // Source -> Target + token/item budget card
                        Surface(
                            modifier = Modifier.fillMaxWidth(),
                            shape = RoundedCornerShape(14.dp),
                            color = SkeinTheme.cardBg,
                            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                        ) {
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(14.dp),
                                verticalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                val src = currentPreview.sourceHarness.ifBlank { session.harness }
                                val dst = currentPreview.targetHarness.ifBlank { targetHarness }
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(Space1),
                                ) {
                                    BrandLogo(
                                        brand = resolveHarnessBrand(src),
                                        size = 15.dp,
                                    )
                                    Text(
                                        text = harnessShortName(src),
                                        color = colors.text,
                                        style = SkeinTypographyTokens.monoMedium,
                                        fontWeight = FontWeight.SemiBold,
                                    )
                                    Text(
                                        text = "→",
                                        color = colors.textMuted,
                                        style = SkeinTypographyTokens.monoMedium,
                                    )
                                    BrandLogo(
                                        brand = resolveHarnessBrand(dst),
                                        size = 15.dp,
                                    )
                                    Text(
                                        text = harnessShortName(dst),
                                        color = colors.text,
                                        style = SkeinTypographyTokens.monoMedium,
                                        fontWeight = FontWeight.SemiBold,
                                    )
                                }
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(Space2),
                                ) {
                                    SkeinPill(
                                        label = skeinString(
                                            SkeinStr.handoff_tokens_summary,
                                            currentPreview.estimatedTokens,
                                            currentPreview.tokenCap,
                                            currentPreview.includedItems,
                                        ),
                                        accentColor = if (colors.isDark) colors.accent else colors.text,
                                        monospace = true,
                                    )
                                    if (currentPreview.omittedItems > 0) {
                                        Text(
                                            text = "-${currentPreview.omittedItems}",
                                            color = colors.textMuted,
                                            style = SkeinTypographyTokens.monoSmall,
                                        )
                                    }
                                }
                            }
                        }

                        if (currentPreview.changedFiles.isNotEmpty()) {
                            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                Text(
                                    text = skeinString(SkeinStr.handoff_changed_files_label),
                                    color = colors.textMuted,
                                    style = MaterialTheme.typography.labelLarge,
                                    fontWeight = FontWeight.SemiBold,
                                    modifier = Modifier.padding(horizontal = 4.dp),
                                )
                                FlowRow(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                                    verticalArrangement = Arrangement.spacedBy(Space1),
                                ) {
                                    currentPreview.changedFiles.forEach { file ->
                                        Surface(
                                            shape = RoundedCornerShape(8.dp),
                                            color = SkeinTheme.chipBg,
                                            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                                        ) {
                                            Text(
                                                text = file,
                                                color = colors.text,
                                                style = SkeinTypographyTokens.monoSmall,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                                modifier = Modifier.padding(horizontal = 10.dp, vertical = 5.dp),
                                            )
                                        }
                                    }
                                }
                            }
                        }

                        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            Text(
                                text = skeinString(SkeinStr.handoff_prompt_preview_label),
                                color = colors.textMuted,
                                style = MaterialTheme.typography.labelLarge,
                                fontWeight = FontWeight.SemiBold,
                                modifier = Modifier.padding(horizontal = 4.dp),
                            )
                            Surface(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .heightIn(min = 110.dp, max = 210.dp),
                                shape = RoundedCornerShape(12.dp),
                                color = SkeinTheme.cardBg,
                                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                            ) {
                                Box(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .verticalScroll(rememberScrollState())
                                        .padding(14.dp),
                                ) {
                                    SelectionContainer {
                                        Text(
                                            text = currentPreview.promptText.ifBlank { currentPreview.originalRequest },
                                            color = colors.text,
                                            style = SkeinTypographyTokens.monoSmall,
                                        )
                                    }
                                }
                            }
                        }

                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            val copyInteraction = remember { MutableInteractionSource() }
                            Surface(
                                onClick = {
                                    val textToCopy = currentPreview.promptText.ifBlank { currentPreview.originalRequest }
                                    clipboard.copyText("handoff", textToCopy)
                                    copied = true
                                },
                                interactionSource = copyInteraction,
                                modifier = Modifier
                                    .weight(1f)
                                    .defaultMinSize(minHeight = 48.dp)
                                    .skeinPressScale(copyInteraction, pressedScale = 0.97f),
                                shape = RoundedCornerShape(12.dp),
                                color = tokens.secondaryBtnBg,
                                contentColor = if (copied) tokens.statusDone else colors.text,
                                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                            ) {
                                Row(
                                    modifier = Modifier.padding(horizontal = 16.dp, vertical = 12.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.Center,
                                ) {
                                    Icon(
                                        imageVector = if (copied) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                                        contentDescription = null,
                                        modifier = Modifier.size(16.dp),
                                    )
                                    Spacer(modifier = Modifier.width(6.dp))
                                    Text(
                                        text = skeinString(if (copied) SkeinStr.common_copied else SkeinStr.common_copy),
                                        style = MaterialTheme.typography.labelLarge,
                                    )
                                }
                            }

                            val canSwitch = !targetHarness.equals(session.harness, ignoreCase = true)
                            val switchInteraction = remember { MutableInteractionSource() }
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
                                interactionSource = switchInteraction,
                                modifier = Modifier
                                    .weight(1f)
                                    .defaultMinSize(minHeight = 48.dp)
                                    .skeinPressScale(switchInteraction, pressedScale = 0.97f),
                                shape = RoundedCornerShape(12.dp),
                                colors = skeinPrimaryButtonColors(
                                    containerColor = tokens.primaryBtnBg,
                                    contentColor = tokens.primaryBtnText,
                                ),
                            ) {
                                Text(
                                    text = skeinString(SkeinStr.handoff_apply_switch),
                                    style = MaterialTheme.typography.labelLarge,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }
                    }
                }
            }

            Spacer(modifier = Modifier.height(6.dp))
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
    isGitProject: Boolean = true,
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
    val peerSheetReservedKeys = remember { setOf("peers-header", "peer-msgs-header") }
    val overlapKeys = remember(peerOverlaps) {
        buildUniqueLazyKeys(peerOverlaps, reservedKeys = peerSheetReservedKeys) { idx, it ->
            "ov-${it.filePath.ifBlank { "idx-$idx" }}-${it.detectedAt}"
        }
    }
    val projectPeerKeys = remember(projectPeers, overlapKeys) {
        buildUniqueLazyKeys(projectPeers, reservedKeys = peerSheetReservedKeys + overlapKeys) { idx, it ->
            "peer-pres-${it.sessionId.ifBlank { "idx-$idx" }}"
        }
    }
    val peerMessageKeys = remember(peerMessages, overlapKeys, projectPeerKeys) {
        buildUniqueLazyKeys(
            items = peerMessages,
            reservedKeys = peerSheetReservedKeys + overlapKeys + projectPeerKeys,
        ) { idx, it ->
            "pm-sheet-${it.id.ifBlank { "idx-$idx" }}-${it.deliveredSeq}"
        }
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 20.dp, topEnd = 20.dp),
        containerColor = SkeinTheme.sheetBg,
        contentColor = colors.text,
        scrimColor = tokens.backdropScrim,
        dragHandle = { BottomSheetDefaults.DragHandle(color = colors.borderControl.copy(alpha = 0.7f)) },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .padding(horizontal = 20.dp, vertical = 4.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 2.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    text = skeinString(SkeinStr.settings_peer_section),
                    color = colors.text,
                    style = MaterialTheme.typography.titleLarge,
                    fontWeight = FontWeight.SemiBold,
                    modifier = Modifier.weight(1f),
                )
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.Refresh,
                    contentDescription = skeinString(SkeinStr.common_refresh),
                    onClick = onRefresh,
                    size = 32.dp,
                    iconSize = 16.dp,
                    containerColor = tokens.secondaryBtnBg,
                    contentColor = colors.text,
                )
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.Close,
                    contentDescription = skeinString(SkeinStr.common_close),
                    onClick = onDismiss,
                    size = 32.dp,
                    iconSize = 17.dp,
                    containerColor = tokens.secondaryBtnBg,
                    contentColor = colors.text,
                )
            }

            LazyColumn(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(min = 200.dp, max = 460.dp),
                verticalArrangement = Arrangement.spacedBy(SkeinSegmentedGap),
                contentPadding = PaddingValues(bottom = Space3),
            ) {
                if (peerOverlaps.isNotEmpty()) {
                    itemsIndexed(peerOverlaps, key = { idx, _ -> overlapKeys[idx] }) { _, overlap ->
                        Surface(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(bottom = 8.dp),
                            shape = RoundedCornerShape(14.dp),
                            color = lerp(SkeinTheme.cardBg, tokens.statusApproval, 0.10f),
                            border = BorderStroke(0.5.dp, tokens.statusApproval.copy(alpha = 0.55f)),
                        ) {
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(14.dp),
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
                                if (isGitProject && overlap.branches.isNotEmpty()) {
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
                                            SkeinCompactSurface(
                                                onClick = {
                                                    if (canJump) {
                                                        onJumpToSession(sid)
                                                        onDismiss()
                                                    }
                                                },
                                                enabled = canJump,
                                                shape = RoundedCornerShape(10.dp),
                                                color = SkeinTheme.chipBg,
                                                contentColor = if (canJump) colors.text else colors.textMuted,
                                                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                                            ) {
                                                Row(
                                                    modifier = Modifier
                                                        .defaultMinSize(minHeight = 30.dp)
                                                        .padding(horizontal = 10.dp, vertical = 5.dp),
                                                    verticalAlignment = Alignment.CenterVertically,
                                                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                                                ) {
                                                    Icon(
                                                        imageVector = Icons.AutoMirrored.Outlined.CallMade,
                                                        contentDescription = null,
                                                        modifier = Modifier.size(14.dp),
                                                    )
                                                    Text(
                                                        text = title,
                                                        style = MaterialTheme.typography.labelMedium,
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
                }

                item(key = "peers-header") {
                    Text(
                        text = skeinString(SkeinStr.peer_presence_section),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.labelLarge,
                        fontWeight = FontWeight.SemiBold,
                        modifier = Modifier.padding(start = 4.dp, top = 4.dp, bottom = 6.dp),
                    )
                }

                itemsIndexed(projectPeers, key = { idx, _ -> projectPeerKeys[idx] }) { idx, peer ->
                    val isSelf = peer.sessionId == session.id
                    val canJump = !isSelf && sessions.any { it.id == peer.sessionId }
                    val shape = skeinSegmentShape(
                        index = idx,
                        count = projectPeers.size,
                        outer = 12.dp,
                        inner = 0.dp,
                    )
                    SkeinSegmentedRow(
                        shape = shape,
                        selected = isSelf,
                        selectedContainerColor = tokens.menuSelectedBg,
                        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp),
                        onClick = if (canJump) {
                            {
                                onJumpToSession(peer.sessionId)
                                onDismiss()
                            }
                        } else {
                            null
                        },
                    ) {
                        Column(
                            modifier = Modifier.fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                SkeinHarnessTile(
                                    harness = peer.harness,
                                    projectName = peer.title.ifBlank { peer.sessionId },
                                    size = 32.dp,
                                )
                                Text(
                                    text = peer.title.ifBlank { peer.sessionId },
                                    color = colors.text,
                                    style = MaterialTheme.typography.titleMedium,
                                    fontWeight = if (isSelf) FontWeight.SemiBold else FontWeight.Medium,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f),
                                )
                                if (isGitProject && peer.branch.isNotBlank()) {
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
                                        tint = colors.textMuted,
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
                            if (idx < projectPeers.lastIndex) {
                                HorizontalDivider(
                                    thickness = 0.5.dp,
                                    color = tokens.hairlineBorder,
                                    modifier = Modifier.padding(top = 4.dp),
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
                            style = MaterialTheme.typography.labelLarge,
                            fontWeight = FontWeight.SemiBold,
                            modifier = Modifier.padding(start = 4.dp, top = 14.dp, bottom = 6.dp),
                        )
                    }
                    itemsIndexed(peerMessages, key = { idx, _ -> peerMessageKeys[idx] }) { _, pm ->
                        val fallbackPeer = skeinString(SkeinStr.peer_sender_fallback)
                        val replyCtx = resolvePeerReplyContext(
                            message = pm,
                            allPeerMessages = peerMessages,
                            fallbackLabel = fallbackPeer,
                            presences = peerPresences,
                            sessions = sessions,
                            isGitProject = isGitProject,
                        )
                        Box(modifier = Modifier.padding(bottom = 6.dp)) {
                            PeerCard(
                                message = pm,
                                currentSessionId = session.id,
                                sessions = sessions,
                                peerPresences = peerPresences,
                                onJumpToSession = { targetSid ->
                                    onJumpToSession(targetSid)
                                    onDismiss()
                                },
                                allPeerMessages = peerMessages,
                                replyToSender = replyCtx?.senderTag.orEmpty(),
                                replyToSenderSessionId = replyCtx?.senderSessionId.orEmpty(),
                                replyToPreview = replyCtx?.preview.orEmpty(),
                                isGitProject = isGitProject,
                            )
                        }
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
    session: Session? = null,
    memories: List<MemoryRecord>,
    onRefresh: (scope: String) -> Unit,
    onUpsertMemory: (scope: String, key: String, content: String, tags: List<String>) -> Unit,
    onDismiss: () -> Unit,
    projectId: String = session?.projectId.orEmpty(),
    projectName: String = "",
    onDeleteMemory: ((scope: String, key: String) -> Unit)? = null,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val stateKey = session?.id?.ifBlank { projectId } ?: projectId

    val scopeTabs = remember(session != null) {
        buildList {
            add("project" to SkeinStr.memories_scope_project)
            add("template" to SkeinStr.memories_scope_template)
            add("office" to SkeinStr.memories_scope_office)
            if (session != null) {
                add("session" to SkeinStr.memories_scope_session)
            }
        }
    }

    var activeScope by rememberSaveable(stateKey) { mutableStateOf("project") }
    var draftKey by rememberSaveable(stateKey) { mutableStateOf("") }
    var draftContent by rememberSaveable(stateKey) { mutableStateOf("") }
    var draftTags by rememberSaveable(stateKey) { mutableStateOf("") }

    LaunchedEffect(stateKey, activeScope) {
        onRefresh(activeScope)
    }

    val canSave = draftKey.trim().isNotEmpty() && draftContent.trim().isNotEmpty()
    val scopeIndex = scopeTabs.indexOfFirst { it.first == activeScope }.coerceAtLeast(0)

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 20.dp, topEnd = 20.dp),
        containerColor = SkeinTheme.sheetBg,
        contentColor = colors.text,
        scrimColor = tokens.backdropScrim,
        dragHandle = { BottomSheetDefaults.DragHandle(color = colors.borderControl.copy(alpha = 0.7f)) },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 20.dp, vertical = 4.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 2.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = skeinString(SkeinStr.memories_title),
                        color = colors.text,
                        style = MaterialTheme.typography.titleLarge,
                        fontWeight = FontWeight.SemiBold,
                    )
                    if (projectName.isNotBlank()) {
                        Text(
                            text = projectName,
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodySmall,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.Refresh,
                    contentDescription = skeinString(SkeinStr.common_refresh),
                    onClick = { onRefresh(activeScope) },
                    size = 32.dp,
                    iconSize = 16.dp,
                    containerColor = tokens.secondaryBtnBg,
                    contentColor = colors.text,
                )
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.Close,
                    contentDescription = skeinString(SkeinStr.common_close),
                    onClick = onDismiss,
                    size = 32.dp,
                    iconSize = 17.dp,
                    containerColor = tokens.secondaryBtnBg,
                    contentColor = colors.text,
                )
            }

            // Gliding spring pill switcher for Project / Template / Office (/ Session) scopes
            SkeinSlidingPillBar(
                labels = scopeTabs.map { skeinString(it.second) },
                selectedIndex = scopeIndex,
                onSelect = { idx -> activeScope = scopeTabs.getOrElse(idx) { scopeTabs.first() }.first },
                height = 42.dp,
            )

            // Fixed-height 220dp memory list with directional crossfade
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(220.dp),
            ) {
                AnimatedContent(
                    targetState = activeScope,
                    transitionSpec = {
                        val fromIdx = scopeTabs.indexOfFirst { it.first == initialState }.coerceAtLeast(0)
                        val toIdx = scopeTabs.indexOfFirst { it.first == targetState }.coerceAtLeast(0)
                        SkeinMotion.tabSwitchTransition(direction = toIdx - fromIdx, reducedMotion = reducedMotion)
                    },
                    label = "memories-scope-tab",
                ) { scope ->
                    val scopeMemories = remember(memories, scope, session?.id) {
                        memories.filter { rec ->
                            when (scope) {
                                "session" -> rec.scope.equals("session", ignoreCase = true) &&
                                    (rec.sessionId.isBlank() || rec.sessionId == session?.id)
                                "template" -> rec.scope.equals("template", ignoreCase = true)
                                "office" -> rec.scope.equals("office", ignoreCase = true)
                                else -> rec.scope.isBlank() || rec.scope.equals("project", ignoreCase = true)
                            }
                        }
                    }
                    val scopeMemoryKeys = remember(scopeMemories) {
                        buildUniqueLazyKeys(scopeMemories) { idx, it ->
                            it.id.ifBlank { "${it.scope}:${it.key.ifBlank { "idx-$idx" }}" }
                        }
                    }
                    if (scopeMemories.isEmpty()) {
                        Box(
                            modifier = Modifier.fillMaxSize(),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                text = skeinString(SkeinStr.memories_empty),
                                color = colors.textMuted,
                                style = MaterialTheme.typography.bodyMedium,
                            )
                        }
                    } else {
                        LazyColumn(
                            modifier = Modifier.fillMaxSize(),
                            verticalArrangement = Arrangement.spacedBy(SkeinSegmentedGap),
                        ) {
                            itemsIndexed(
                                items = scopeMemories,
                                key = { idx, _ -> scopeMemoryKeys[idx] },
                            ) { idx, rec ->
                                SkeinSegmentedRow(
                                    shape = skeinSegmentShape(idx, scopeMemories.size, outer = 12.dp, inner = 0.dp),
                                    contentPadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp),
                                    onClick = {
                                        draftKey = rec.key
                                        draftContent = rec.content
                                        draftTags = rec.tags.joinToString(", ")
                                    },
                                ) {
                                    Column(
                                        modifier = Modifier.fillMaxWidth(),
                                        verticalArrangement = Arrangement.spacedBy(Space1),
                                    ) {
                                        Row(
                                            modifier = Modifier.fillMaxWidth(),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                                        ) {
                                            Text(
                                                text = rec.key,
                                                color = if (colors.isDark) colors.accent else colors.text,
                                                style = SkeinTypographyTokens.monoSmall,
                                                fontWeight = FontWeight.SemiBold,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                                modifier = Modifier.weight(1f),
                                            )
                                            val scopeLabelKey = when (rec.scope.trim().lowercase()) {
                                                "session" -> SkeinStr.memories_scope_session
                                                "template" -> SkeinStr.memories_scope_template
                                                "office" -> SkeinStr.memories_scope_office
                                                else -> SkeinStr.memories_scope_project
                                            }
                                            SkeinPill(
                                                label = skeinString(scopeLabelKey),
                                                accentColor = colors.textMuted,
                                            )
                                            if (onDeleteMemory != null) {
                                                SkeinTonalCircleButton(
                                                    icon = Icons.Outlined.DeleteOutline,
                                                    contentDescription = skeinString(SkeinStr.memories_delete_cd),
                                                    onClick = {
                                                        onDeleteMemory(rec.scope.ifBlank { scope }, rec.key)
                                                    },
                                                    size = 32.dp,
                                                    iconSize = 16.dp,
                                                    containerColor = Color.Transparent,
                                                    contentColor = tokens.statusFailed,
                                                )
                                            }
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
                                        if (idx < scopeMemories.lastIndex) {
                                            HorizontalDivider(
                                                thickness = 0.5.dp,
                                                color = tokens.hairlineBorder,
                                                modifier = Modifier.padding(top = 4.dp),
                                            )
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }

            // Inline upsert form (Cupertino grouped card + hairline inputs + monochrome primary CTA)
            Surface(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(14.dp),
                color = SkeinTheme.cardBg,
                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
            ) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(14.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Text(
                        text = skeinString(SkeinStr.memories_add_title),
                        color = colors.text,
                        style = MaterialTheme.typography.titleMedium,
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
                        minHeight = 68.dp,
                    )
                    MemoryTextField(
                        value = draftTags,
                        onValueChange = { draftTags = it },
                        placeholder = skeinString(SkeinStr.memories_tags_placeholder),
                        singleLine = true,
                    )
                    val saveInteraction = remember { MutableInteractionSource() }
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
                        interactionSource = saveInteraction,
                        modifier = Modifier
                            .fillMaxWidth()
                            .defaultMinSize(minHeight = 46.dp)
                            .skeinPressScale(saveInteraction, pressedScale = 0.98f),
                        shape = RoundedCornerShape(12.dp),
                        colors = skeinPrimaryButtonColors(
                            containerColor = tokens.primaryBtnBg,
                            contentColor = tokens.primaryBtnText,
                        ),
                    ) {
                        Text(
                            text = skeinString(SkeinStr.memories_save_btn),
                            style = MaterialTheme.typography.labelLarge,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                }
            }

            Spacer(modifier = Modifier.height(6.dp))
        }
    }
}

@Composable
private fun MemoryTextField(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    singleLine: Boolean,
    minHeight: androidx.compose.ui.unit.Dp = 44.dp,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val controlInk = if (colors.isDark) colors.accent else tokens.primaryBtnBg
    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(10.dp),
        color = if (colors.isDark) colors.surfaceInset else colors.background,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = minHeight)
                .padding(horizontal = 12.dp, vertical = 10.dp),
            contentAlignment = Alignment.TopStart,
        ) {
            if (value.isEmpty()) {
                Text(
                    text = placeholder,
                    color = colors.textMuted,
                    style = MaterialTheme.typography.bodyMedium,
                )
            }
            BasicTextField(
                value = value,
                onValueChange = onValueChange,
                singleLine = singleLine,
                maxLines = if (singleLine) 1 else 4,
                textStyle = MaterialTheme.typography.bodyMedium.copy(color = colors.text),
                cursorBrush = SolidColor(controlInk),
                modifier = Modifier.fillMaxWidth(),
            )
        }
    }
}
