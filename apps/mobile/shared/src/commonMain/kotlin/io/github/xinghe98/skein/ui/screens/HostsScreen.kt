package io.github.xinghe98.skein.ui.screens

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.snap
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.DeleteOutline
import androidx.compose.material.icons.outlined.Devices
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.MoreHoriz
import androidx.compose.material.icons.outlined.QrCode2
import androidx.compose.material.icons.outlined.QrCodeScanner
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.Button
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.i18n.SkeinErrorLocalizer
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.resolve
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.rememberPlatformClipboard
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.PairedClient
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.SkeinCompactSurface
import io.github.xinghe98.skein.ui.components.SkeinEmptyState
import io.github.xinghe98.skein.ui.components.SkeinFloatingChromeBottomPadding
import io.github.xinghe98.skein.ui.components.SkeinIconTile
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinQrCodeBox
import io.github.xinghe98.skein.ui.components.SkeinScreenHeader
import io.github.xinghe98.skein.ui.components.SkeinSectionHeader
import io.github.xinghe98.skein.ui.components.SkeinSegmentedGroup
import io.github.xinghe98.skein.ui.components.SkeinSegmentedRow
import io.github.xinghe98.skein.ui.components.SkeinSlidingPillBar
import io.github.xinghe98.skein.ui.components.SkeinStatusBarScrim
import io.github.xinghe98.skein.ui.components.SkeinTonalCircleButton
import io.github.xinghe98.skein.ui.components.formatCountdownMmSs
import io.github.xinghe98.skein.ui.components.skeinDisabledGrayscale
import io.github.xinghe98.skein.ui.components.skeinInsetGroupBorder
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.components.skeinSegmentShape
import io.github.xinghe98.skein.ui.theme.BraidedThinkingIndicator
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space4
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.skeinPressScale
import kotlin.math.roundToInt
import kotlinx.coroutines.delay
import org.jetbrains.compose.ui.tooling.preview.Preview

@Composable
fun HostsScreen(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    var showManualDialog by remember { mutableStateOf(false) }
    var lastInviteHostId by remember { mutableStateOf("") }
    var openSwipeHostId by remember { mutableStateOf<String?>(null) }
    var pairedDevicesHostId by remember { mutableStateOf<String?>(null) }

    val listState = rememberLazyListState()
    val scrolled by remember(listState) {
        derivedStateOf { listState.firstVisibleItemIndex > 0 || listState.firstVisibleItemScrollOffset > 0 }
    }
    val topInset = WindowInsets.statusBars.asPaddingValues().calculateTopPadding()
    val liveCount = remember(uiState.hosts) {
        uiState.hosts.count { it.isLive || it.host.connected }
    }
    val isAppConnecting = uiState.isAppConnecting

    Box(
        modifier = modifier
            .fillMaxSize()
            .background(colors.surfaceInset),
    ) {
        LazyColumn(
            state = listState,
            modifier = Modifier.fillMaxSize(),
            contentPadding = PaddingValues(
                top = topInset + 6.dp,
                bottom = SkeinFloatingChromeBottomPadding,
            ),
        ) {
            item(key = "hosts-header") {
                Box(modifier = Modifier.skeinDisabledGrayscale(disabled = isAppConnecting)) {
                    SkeinScreenHeader(
                        title = skeinString(SkeinStr.hosts_title),
                        subtitle = if (uiState.hosts.isNotEmpty()) "$liveCount / ${uiState.hosts.size}" else null,
                        actions = {
                            SkeinTonalCircleButton(
                                icon = Icons.Outlined.Add,
                                contentDescription = skeinString(SkeinStr.hosts_add_manual),
                                onClick = { showManualDialog = true },
                                enabled = !isAppConnecting,
                                size = 30.dp,
                                iconSize = 15.dp,
                                containerColor = tokens.secondaryBtnBg,
                                contentColor = colors.text,
                            )
                            SkeinTonalCircleButton(
                                icon = Icons.Outlined.QrCodeScanner,
                                contentDescription = skeinString(SkeinStr.hosts_pair_action),
                                onClick = actions.onOpenPairing,
                                enabled = !isAppConnecting,
                                size = 30.dp,
                                iconSize = 15.dp,
                                containerColor = tokens.primaryBtnBg,
                                contentColor = tokens.primaryBtnText,
                            )
                        },
                    )
                }
            }

            if (uiState.hosts.isEmpty()) {
                item(key = "hosts-empty") {
                    SkeinEmptyState(
                        icon = Icons.Outlined.Dns,
                        title = skeinString(SkeinStr.hosts_empty_title),
                        body = skeinString(SkeinStr.hosts_empty_body),
                        action = {
                            Column(
                                modifier = Modifier.fillMaxWidth(),
                                verticalArrangement = Arrangement.spacedBy(8.dp),
                                horizontalAlignment = Alignment.CenterHorizontally,
                            ) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    HostPillActionButton(
                                        label = skeinString(SkeinStr.hosts_pair_action),
                                        icon = Icons.Outlined.QrCodeScanner,
                                        containerColor = tokens.primaryBtnBg,
                                        contentColor = tokens.primaryBtnText,
                                        onClick = actions.onOpenPairing,
                                        modifier = Modifier.weight(1f),
                                    )
                                    HostPillActionButton(
                                        label = skeinString(SkeinStr.hosts_add_manual),
                                        icon = Icons.Outlined.Terminal,
                                        containerColor = SkeinTheme.cardBg,
                                        contentColor = colors.text,
                                        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                                        onClick = { showManualDialog = true },
                                        modifier = Modifier.weight(1f),
                                    )
                                }
                                HostPillActionButton(
                                    label = skeinString(SkeinStr.hosts_demo_preview),
                                    containerColor = tokens.secondaryBtnBg,
                                    contentColor = colors.text,
                                    onClick = { actions.onToggleDemoMode(true) },
                                    modifier = Modifier.fillMaxWidth(),
                                )
                            }
                        },
                    )
                }
            } else {
                item(key = "hosts-section-header") {
                    SkeinSectionHeader(
                        title = skeinString(SkeinStr.hosts_title),
                        count = uiState.hosts.size,
                        modifier = Modifier.skeinDisabledGrayscale(disabled = isAppConnecting),
                    )
                }

                itemsIndexed(
                    items = uiState.hosts,
                    key = { _, hostState -> hostState.host.id },
                ) { index, hostState ->
                    val hostId = hostState.host.id
                    val shape = skeinSegmentShape(
                        index = index,
                        count = uiState.hosts.size,
                        outer = 12.dp,
                        inner = 0.dp,
                    )
                    HostSwipeToDeleteRow(
                        hostId = hostId,
                        hostName = hostState.host.name.ifBlank { hostId },
                        index = index,
                        count = uiState.hosts.size,
                        shape = shape,
                        isOpen = openSwipeHostId == hostId,
                        onOpenSwipe = { openSwipeHostId = hostId },
                        onCloseSwipe = {
                            if (openSwipeHostId == hostId) {
                                openSwipeHostId = null
                            }
                        },
                        onRemove = {
                            openSwipeHostId = null
                            actions.onRemoveHost(hostId)
                        },
                        modifier = Modifier
                            .animateItem()
                            .padding(horizontal = 16.dp),
                    ) {
                        HostSegmentedRow(
                            hostState = hostState,
                            shape = shape,
                            showBottomDivider = index < uiState.hosts.lastIndex,
                            isSwipeOpen = openSwipeHostId == hostId,
                            onDismissSwipe = { openSwipeHostId = null },
                            onOpenPairedDevices = {
                                openSwipeHostId = null
                                pairedDevicesHostId = hostId
                                actions.onRefreshPairedClients(hostId)
                            },
                            onGenerateInvite = {
                                openSwipeHostId = null
                                lastInviteHostId = hostId
                                actions.onCreatePairInvite(hostId)
                            },
                            onConnect = {
                                openSwipeHostId = null
                                actions.onConnectHost(hostId)
                            },
                            onDisconnect = {
                                openSwipeHostId = null
                                actions.onDisconnectHost(hostId)
                            },
                        )
                    }
                }
            }
        }

        SkeinStatusBarScrim(scrolled = scrolled, color = colors.surfaceInset)
    }

    if (showManualDialog) {
        ManualHostDialog(
            onDismiss = { showManualDialog = false },
            onSubmit = { name, mode, address, token ->
                actions.onAddHostManually(name, mode, address, token, true)
                showManualDialog = false
            },
        )
    }

    pairedDevicesHostId?.let { hostId ->
        val hostName = uiState.hosts.firstOrNull { it.host.id == hostId }?.host?.name?.ifBlank { hostId } ?: hostId
        PairedDevicesDialog(
            hostName = hostName,
            pairedClients = uiState.pairedClientsByHost[hostId].orEmpty(),
            onRefresh = { actions.onRefreshPairedClients(hostId) },
            onRevokeClient = { clientId -> actions.onRevokePairedClient(hostId, clientId) },
            onDismiss = { pairedDevicesHostId = null },
        )
    }

    uiState.activePairInvite?.let { invite ->
        val regenerateHostId = lastInviteHostId.ifBlank {
            uiState.hosts.firstOrNull { it.host.name == invite.hostName }?.host?.id
                ?: uiState.hosts.firstOrNull { it.isLive || it.host.connected }?.host?.id.orEmpty()
        }
        PairInviteQrDialog(
            bundle = invite,
            remainingSeconds = uiState.pairInviteRemainingSec,
            onRegenerate = {
                if (regenerateHostId.isNotBlank()) {
                    actions.onCreatePairInvite(regenerateHostId)
                }
            },
            onDismiss = actions.onDismissPairInvite,
        )
    }
}

@Composable
private fun HostSwipeToDeleteRow(
    hostId: String,
    hostName: String,
    index: Int,
    count: Int,
    shape: Shape,
    isOpen: Boolean,
    onOpenSwipe: () -> Unit,
    onCloseSwipe: () -> Unit,
    onRemove: () -> Unit,
    modifier: Modifier = Modifier,
    content: @Composable () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val density = LocalDensity.current
    val haptics = LocalHapticFeedback.current
    val revealWidthDp = 80.dp
    val revealWidthPx = with(density) { revealWidthDp.toPx() }
    val snapThresholdPx = revealWidthPx * 0.5f

    var isDragging by remember(hostId) { mutableStateOf(false) }
    var dragOffsetPx by remember(hostId) { mutableFloatStateOf(if (isOpen) -revealWidthPx else 0f) }

    LaunchedEffect(isOpen, revealWidthPx) {
        if (!isDragging) {
            dragOffsetPx = if (isOpen) -revealWidthPx else 0f
        }
    }

    val targetOffsetPx = if (isDragging) {
        dragOffsetPx
    } else if (isOpen) {
        -revealWidthPx
    } else {
        0f
    }
    val animatedOffsetPx by animateFloatAsState(
        targetValue = targetOffsetPx,
        animationSpec = if (isDragging) snap() else SkeinMotion.spatialSpring(reducedMotion),
        label = "host-swipe-delete",
    )

    Box(
        modifier = modifier
            .fillMaxWidth()
            .clip(shape)
            .skeinInsetGroupBorder(
                index = index,
                count = count,
                outerRadius = 12.dp,
                borderColor = tokens.hairlineBorder,
            )
            .pointerInput(hostId, isOpen, revealWidthPx) {
                detectHorizontalDragGestures(
                    onDragStart = {
                        isDragging = true
                        dragOffsetPx = if (isOpen) -revealWidthPx else 0f
                    },
                    onHorizontalDrag = { change, dragAmount ->
                        change.consume()
                        dragOffsetPx = (dragOffsetPx + dragAmount).coerceIn(-revealWidthPx * 1.06f, 0f)
                    },
                    onDragEnd = {
                        isDragging = false
                        if (dragOffsetPx <= -snapThresholdPx) {
                            if (!isOpen) {
                                haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                            }
                            dragOffsetPx = -revealWidthPx
                            onOpenSwipe()
                        } else {
                            dragOffsetPx = 0f
                            onCloseSwipe()
                        }
                    },
                    onDragCancel = {
                        isDragging = false
                        dragOffsetPx = if (isOpen) -revealWidthPx else 0f
                    },
                )
            },
    ) {
        if (animatedOffsetPx < -1f) {
            Box(
                modifier = Modifier
                    .matchParentSize()
                    .background(colors.badgeDeletion),
                contentAlignment = Alignment.CenterEnd,
            ) {
                Column(
                    modifier = Modifier
                        .width(revealWidthDp)
                        .fillMaxHeight()
                        .defaultMinSize(minHeight = 56.dp)
                        .clickable {
                            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                            onRemove()
                        },
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(2.dp, Alignment.CenterVertically),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.DeleteOutline,
                        contentDescription = skeinString(SkeinStr.hosts_delete_cd, hostName),
                        tint = colors.accentText,
                        modifier = Modifier.size(18.dp),
                    )
                    Text(
                        text = skeinString(SkeinStr.hosts_delete),
                        color = colors.accentText,
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
            }
        }

        Box(
            modifier = Modifier
                .fillMaxWidth()
                .offset { IntOffset(animatedOffsetPx.roundToInt(), 0) },
        ) {
            content()
        }
    }
}

@Composable
private fun HostSegmentedRow(
    hostState: HostState,
    shape: Shape,
    showBottomDivider: Boolean,
    isSwipeOpen: Boolean,
    onDismissSwipe: () -> Unit,
    onOpenPairedDevices: () -> Unit,
    onGenerateInvite: () -> Unit,
    onConnect: () -> Unit,
    onDisconnect: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val host = hostState.host
    val isConnectingOrSyncing = hostState.isConnectingOrSyncing
    val isConnected = hostState.isLive || (host.connected && !isConnectingOrSyncing)
    var overflowExpanded by remember { mutableStateOf(false) }

    val statusDotColor by animateColorAsState(
        targetValue = when {
            isConnectingOrSyncing -> tokens.statusApproval
            isConnected -> colors.badgeSuccess
            else -> colors.textMuted.copy(alpha = 0.35f)
        },
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "host-status-dot",
    )

    val phaseLabel = when (hostState.phase) {
        ProtocolConstants.PHASE_LIVE -> skeinString(SkeinStr.phase_live)
        ProtocolConstants.PHASE_SYNCING_SEQ -> skeinString(SkeinStr.phase_syncing_seq)
        ProtocolConstants.PHASE_CONNECTING_WSS -> skeinString(SkeinStr.phase_connecting_wss)
        ProtocolConstants.PHASE_FALLBACK_RELAY -> skeinString(SkeinStr.phase_fallback_relay)
        ProtocolConstants.PHASE_CONNECTING_SSH -> skeinString(SkeinStr.phase_connecting_ssh)
        ProtocolConstants.PHASE_CONNECTING_LOCAL -> skeinString(SkeinStr.phase_connecting_local)
        else -> skeinString(SkeinStr.phase_disconnected)
    }
    val modeLabel = when (hostState.effectiveMode) {
        ProtocolConstants.TRANSPORT_WSS -> skeinString(SkeinStr.transport_wss)
        ProtocolConstants.TRANSPORT_RELAY -> skeinString(SkeinStr.transport_relay)
        ProtocolConstants.TRANSPORT_SSH -> skeinString(SkeinStr.transport_ssh)
        else -> skeinString(SkeinStr.transport_local)
    }
    val compactAddr = remember(host.address) { compactHostEndpoint(host.address) }

    val rpcError = hostState.lastError
    val (subtitleText, subtitleColor) = when {
        rpcError != null ->
            SkeinErrorLocalizer.fromRpcError(rpcError).resolve() to tokens.statusFailed
        hostState.isSyncing ->
            skeinString(
                SkeinStr.sync_progress_label,
                hostState.syncLocalSeq,
                hostState.syncTargetSeq,
            ) to tokens.statusApproval
        else -> {
            val summary = buildString {
                append(phaseLabel)
                append(" · ")
                append(modeLabel)
                if (compactAddr.isNotBlank()) {
                    append(" · ")
                    append(compactAddr)
                }
            }
            summary to if (isConnectingOrSyncing) tokens.statusApproval else colors.textMuted
        }
    }

    SkeinSegmentedRow(
        shape = shape,
        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 10.dp),
        showBottomDivider = showBottomDivider,
        dividerStartIndent = 32.dp,
        onClick = if (isSwipeOpen) onDismissSwipe else null,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 38.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            if (isConnectingOrSyncing) {
                BraidedThinkingIndicator(
                    color = tokens.statusApproval,
                    modifier = Modifier.size(width = 16.dp, height = 10.dp),
                )
            } else {
                Box(
                    modifier = Modifier
                        .size(8.dp)
                        .clip(CircleShape)
                        .background(statusDotColor),
                )
            }

            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = host.name.ifBlank { host.id },
                    color = colors.text,
                    style = MaterialTheme.typography.titleMedium.copy(fontSize = 15.sp),
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    text = subtitleText,
                    color = subtitleColor,
                    style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.sp, lineHeight = 16.sp),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }

            if (isConnected) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    SkeinCompactSurface(
                        onClick = onDisconnect,
                        shape = RoundedCornerShape(8.dp),
                        color = tokens.secondaryBtnBg,
                        contentColor = colors.text,
                    ) {
                        Box(
                            modifier = Modifier
                                .heightIn(min = 26.dp)
                                .padding(horizontal = 10.dp, vertical = 4.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                text = skeinString(SkeinStr.hosts_disconnect),
                                style = MaterialTheme.typography.labelMedium.copy(fontSize = 11.5.sp),
                                fontWeight = FontWeight.SemiBold,
                                maxLines = 1,
                                softWrap = false,
                            )
                        }
                    }

                    Box {
                        SkeinCompactSurface(
                            onClick = { overflowExpanded = true },
                            shape = RoundedCornerShape(8.dp),
                            color = tokens.secondaryBtnBg,
                            contentColor = colors.textMuted,
                        ) {
                            Box(
                                modifier = Modifier.size(28.dp),
                                contentAlignment = Alignment.Center,
                            ) {
                                Icon(
                                    imageVector = Icons.Outlined.MoreHoriz,
                                    contentDescription = skeinString(SkeinStr.thread_action_more),
                                    tint = colors.text,
                                    modifier = Modifier.size(15.dp),
                                )
                            }
                        }

                        DropdownMenu(
                            expanded = overflowExpanded,
                            onDismissRequest = { overflowExpanded = false },
                            containerColor = tokens.popoverBg,
                            shape = RoundedCornerShape(12.dp),
                        ) {
                            DropdownMenuItem(
                                leadingIcon = {
                                    Icon(
                                        imageVector = Icons.Outlined.QrCode2,
                                        contentDescription = null,
                                        tint = colors.text,
                                        modifier = Modifier.size(18.dp),
                                    )
                                },
                                text = {
                                    Text(
                                        text = skeinString(SkeinStr.hosts_invite_action),
                                        color = colors.text,
                                        style = MaterialTheme.typography.bodyMedium,
                                    )
                                },
                                onClick = {
                                    overflowExpanded = false
                                    onGenerateInvite()
                                },
                            )
                            DropdownMenuItem(
                                leadingIcon = {
                                    Icon(
                                        imageVector = Icons.Outlined.Refresh,
                                        contentDescription = null,
                                        tint = colors.text,
                                        modifier = Modifier.size(18.dp),
                                    )
                                },
                                text = {
                                    Text(
                                        text = skeinString(SkeinStr.hosts_reconnect),
                                        color = colors.text,
                                        style = MaterialTheme.typography.bodyMedium,
                                    )
                                },
                                onClick = {
                                    overflowExpanded = false
                                    onConnect()
                                },
                            )
                            DropdownMenuItem(
                                leadingIcon = {
                                    Icon(
                                        imageVector = Icons.Outlined.Devices,
                                        contentDescription = null,
                                        tint = colors.text,
                                        modifier = Modifier.size(18.dp),
                                    )
                                },
                                text = {
                                    Text(
                                        text = skeinString(SkeinStr.hosts_paired_devices_title),
                                        color = colors.text,
                                        style = MaterialTheme.typography.bodyMedium,
                                    )
                                },
                                onClick = {
                                    overflowExpanded = false
                                    onOpenPairedDevices()
                                },
                            )
                        }
                    }
                }
            } else if (isConnectingOrSyncing) {
                SkeinCompactSurface(
                    onClick = onDisconnect,
                    shape = RoundedCornerShape(8.dp),
                    color = tokens.secondaryBtnBg,
                    contentColor = colors.text,
                ) {
                    Box(
                        modifier = Modifier
                            .heightIn(min = 26.dp)
                            .padding(horizontal = 10.dp, vertical = 4.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = skeinString(SkeinStr.hosts_disconnect),
                            style = MaterialTheme.typography.labelMedium.copy(fontSize = 11.5.sp),
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }
            } else {
                SkeinCompactSurface(
                    onClick = onConnect,
                    shape = RoundedCornerShape(8.dp),
                    color = tokens.primaryBtnBg,
                    contentColor = tokens.primaryBtnText,
                ) {
                    Box(
                        modifier = Modifier
                            .heightIn(min = 26.dp)
                            .padding(horizontal = 10.dp, vertical = 4.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = skeinString(SkeinStr.hosts_connect),
                            style = MaterialTheme.typography.labelMedium.copy(fontSize = 11.5.sp),
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }
            }
        }
    }
}

private fun compactHostEndpoint(rawUrl: String): String {
    val trimmed = rawUrl.trim()
    if (trimmed.isEmpty()) return ""
    val withoutScheme = trimmed
        .removePrefix("wss://")
        .removePrefix("ws://")
        .removePrefix("https://")
        .removePrefix("http://")
        .removePrefix("ssh://")
    val cleaned = withoutScheme
        .substringBefore('?')
        .substringBefore('#')
        .removeSuffix("/ws")
        .removeSuffix("/")
    return cleaned.ifBlank { trimmed }
}

@Composable
private fun PairedDevicesDialog(
    hostName: String,
    pairedClients: List<PairedClient>,
    onRefresh: () -> Unit,
    onRevokeClient: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(tokens.backdropScrim)
                .clickable(
                    interactionSource = remember { MutableInteractionSource() },
                    indication = null,
                    onClick = onDismiss,
                )
                .padding(Space4),
            contentAlignment = Alignment.Center,
        ) {
            Surface(
                modifier = Modifier
                    .widthIn(max = 460.dp)
                    .fillMaxWidth()
                    .clickable(
                        interactionSource = remember { MutableInteractionSource() },
                        indication = null,
                        onClick = {},
                    ),
                shape = RoundedCornerShape(16.dp),
                color = SkeinTheme.sheetBg,
                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                shadowElevation = 8.dp,
            ) {
                Column(
                    modifier = Modifier
                        .verticalScroll(rememberScrollState())
                        .padding(16.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Column(modifier = Modifier.weight(1f)) {
                            Text(
                                text = skeinString(SkeinStr.hosts_paired_devices_title),
                                color = colors.text,
                                style = MaterialTheme.typography.titleMedium,
                                fontWeight = FontWeight.SemiBold,
                            )
                            Text(
                                text = hostName,
                                color = colors.textMuted,
                                style = SkeinTypographyTokens.monoSmall,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        SkeinTonalCircleButton(
                            icon = Icons.Outlined.Refresh,
                            contentDescription = skeinString(SkeinStr.common_refresh),
                            onClick = onRefresh,
                            size = 30.dp,
                            iconSize = 15.dp,
                        )
                        SkeinTonalCircleButton(
                            icon = Icons.Outlined.Close,
                            contentDescription = skeinString(SkeinStr.common_close),
                            onClick = onDismiss,
                            size = 30.dp,
                            iconSize = 15.dp,
                        )
                    }

                    if (pairedClients.isEmpty()) {
                        Text(
                            text = skeinString(SkeinStr.hosts_paired_devices_empty),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodySmall,
                            modifier = Modifier.padding(vertical = 8.dp),
                        )
                    } else {
                        SkeinSegmentedGroup(
                            count = pairedClients.size,
                            horizontalPadding = 0.dp,
                        ) { idx, clientShape ->
                            val client = pairedClients[idx]
                            PairedClientRow(
                                client = client,
                                shape = clientShape,
                                onRevoke = { onRevokeClient(client.id) },
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun HostPillActionButton(
    label: String,
    containerColor: Color,
    contentColor: Color,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    icon: ImageVector? = null,
    border: BorderStroke? = null,
    minHeight: Dp = 38.dp,
) {
    SkeinCompactSurface(
        onClick = onClick,
        shape = RoundedCornerShape(10.dp),
        color = containerColor,
        contentColor = contentColor,
        border = border,
        modifier = modifier,
    ) {
        Row(
            modifier = Modifier
                .heightIn(min = minHeight)
                .padding(horizontal = 12.dp, vertical = 7.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.CenterHorizontally),
        ) {
            if (icon != null) {
                Icon(
                    imageVector = icon,
                    contentDescription = null,
                    modifier = Modifier.size(15.dp),
                )
            }
            Text(
                text = label,
                style = MaterialTheme.typography.labelLarge.copy(fontSize = 13.sp),
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                softWrap = false,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun PairedClientRow(
    client: PairedClient,
    shape: Shape,
    onRevoke: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    SkeinSegmentedRow(
        shape = shape,
        containerColor = SkeinTheme.cardBg,
        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 10.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(Space2),
        ) {
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = client.clientName.ifBlank { client.id },
                    color = colors.text,
                    style = MaterialTheme.typography.titleSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                val meta = listOf(
                    client.clientPlatform,
                    client.lastSeenAt.ifBlank { client.issuedAt },
                ).filter { it.isNotBlank() }.joinToString(" · ")
                if (meta.isNotBlank()) {
                    Text(
                        text = meta,
                        color = tokens.mutedFileText,
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }

            if (client.revoked) {
                SkeinPill(
                    label = skeinString(SkeinStr.hosts_revoked_badge),
                    accentColor = tokens.statusFailed,
                )
            } else {
                HostPillActionButton(
                    label = skeinString(SkeinStr.hosts_revoke_device),
                    containerColor = lerp(SkeinTheme.cardBg, tokens.statusFailed, 0.14f),
                    contentColor = tokens.statusFailed,
                    onClick = onRevoke,
                    minHeight = 30.dp,
                )
            }
        }
    }
}

@Composable
private fun ManualHostDialog(
    onDismiss: () -> Unit,
    onSubmit: (name: String, mode: String, address: String, token: String) -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    var name by remember { mutableStateOf("") }
    var mode by remember { mutableStateOf(ProtocolConstants.TRANSPORT_LOCAL) }
    var address by remember { mutableStateOf("") }
    var token by remember { mutableStateOf("") }
    val submitInteraction = remember { MutableInteractionSource() }

    val modes = listOf(
        ProtocolConstants.TRANSPORT_LOCAL to skeinString(SkeinStr.transport_local),
        ProtocolConstants.TRANSPORT_SSH to skeinString(SkeinStr.transport_ssh),
    )

    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(tokens.backdropScrim)
                .clickable(
                    interactionSource = remember { MutableInteractionSource() },
                    indication = null,
                    onClick = onDismiss,
                )
                .imePadding()
                .padding(Space4),
            contentAlignment = Alignment.Center,
        ) {
            Surface(
                modifier = Modifier
                    .widthIn(max = 520.dp)
                    .fillMaxWidth()
                    .clickable(
                        interactionSource = remember { MutableInteractionSource() },
                        indication = null,
                        onClick = {},
                    ),
                shape = RoundedCornerShape(16.dp),
                color = SkeinTheme.sheetBg,
                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                shadowElevation = 8.dp,
            ) {
                Column(
                    modifier = Modifier
                        .verticalScroll(rememberScrollState())
                        .padding(18.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(Space2),
                    ) {
                        SkeinIconTile(
                            icon = Icons.Outlined.Terminal,
                            tint = colors.activeControlTint,
                        )
                        Text(
                            text = skeinString(SkeinStr.hosts_manual_title),
                            color = colors.text,
                            style = MaterialTheme.typography.titleMedium,
                            fontWeight = FontWeight.SemiBold,
                            modifier = Modifier.weight(1f),
                        )
                        SkeinTonalCircleButton(
                            icon = Icons.Outlined.Close,
                            contentDescription = skeinString(SkeinStr.common_close),
                            onClick = onDismiss,
                            size = 30.dp,
                            iconSize = 15.dp,
                        )
                    }

                    // Mode selector: Local / SSH (iOS segmented control)
                    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Text(
                            text = skeinString(SkeinStr.hosts_manual_mode_label),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.labelMedium,
                        )
                        SkeinSlidingPillBar(
                            labels = modes.map { it.second },
                            selectedIndex = modes.indexOfFirst { it.first == mode }.coerceAtLeast(0),
                            onSelect = { idx -> mode = modes[idx].first },
                        )
                    }

                    val fieldColors = OutlinedTextFieldDefaults.colors(
                        focusedBorderColor = colors.activeControlTint,
                        unfocusedBorderColor = tokens.hairlineBorder,
                        focusedContainerColor = colors.surfaceInset,
                        unfocusedContainerColor = colors.surfaceInset,
                    )

                    OutlinedTextField(
                        value = name,
                        onValueChange = { name = it },
                        modifier = Modifier.fillMaxWidth(),
                        singleLine = true,
                        label = { Text(skeinString(SkeinStr.hosts_manual_name_label)) },
                        textStyle = MaterialTheme.typography.bodyMedium.copy(color = colors.text),
                        shape = RoundedCornerShape(10.dp),
                        colors = fieldColors,
                    )

                    OutlinedTextField(
                        value = address,
                        onValueChange = { address = it },
                        modifier = Modifier.fillMaxWidth(),
                        singleLine = true,
                        label = { Text(skeinString(SkeinStr.hosts_manual_address_label)) },
                        placeholder = {
                            Text(
                                text = if (mode == ProtocolConstants.TRANSPORT_SSH) {
                                    "ssh://user@host:22"
                                } else {
                                    "ws://127.0.0.1:49280/ws"
                                },
                                color = colors.textMuted,
                                style = SkeinTypographyTokens.monoMedium,
                            )
                        },
                        textStyle = SkeinTypographyTokens.monoMedium.copy(color = colors.text),
                        shape = RoundedCornerShape(10.dp),
                        colors = fieldColors,
                    )

                    OutlinedTextField(
                        value = token,
                        onValueChange = { token = it },
                        modifier = Modifier.fillMaxWidth(),
                        singleLine = true,
                        label = { Text(skeinString(SkeinStr.hosts_manual_token_label)) },
                        textStyle = SkeinTypographyTokens.monoMedium.copy(color = colors.text),
                        shape = RoundedCornerShape(10.dp),
                        colors = fieldColors,
                    )

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        HostPillActionButton(
                            label = skeinString(SkeinStr.common_cancel),
                            containerColor = tokens.secondaryBtnBg,
                            contentColor = colors.text,
                            onClick = onDismiss,
                            minHeight = 36.dp,
                            modifier = Modifier.weight(1f),
                        )
                        Button(
                            onClick = { onSubmit(name, mode, address, token) },
                            enabled = address.isNotBlank(),
                            interactionSource = submitInteraction,
                            modifier = Modifier
                                .weight(1f)
                                .heightIn(min = 36.dp)
                                .skeinPressScale(submitInteraction, pressedScale = 0.97f),
                            shape = RoundedCornerShape(10.dp),
                            contentPadding = PaddingValues(horizontal = 12.dp, vertical = 7.dp),
                            colors = skeinPrimaryButtonColors(),
                        ) {
                            Text(
                                text = skeinString(SkeinStr.hosts_manual_submit),
                                style = MaterialTheme.typography.labelLarge.copy(fontSize = 13.sp),
                                fontWeight = FontWeight.SemiBold,
                            )
                        }
                    }
                }
            }
        }
    }
}

private fun compactWssAddressLabel(rawUrl: String): String {
    val trimmed = rawUrl.trim()
    if (trimmed.isEmpty()) return ""
    val withoutScheme = trimmed
        .removePrefix("wss://")
        .removePrefix("ws://")
        .removePrefix("https://")
        .removePrefix("http://")
    val authority = withoutScheme.substringBefore('/').substringBefore('?').substringBefore('#')
    return authority.ifBlank { trimmed }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun PairInviteQrDialog(
    bundle: PairingBundle,
    remainingSeconds: Long,
    onRegenerate: () -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val clipboard = rememberPlatformClipboard()
    val regenInteraction = remember { MutableInteractionSource() }

    var selectedWssUrl by remember(bundle.oneTimeCode, bundle.wssUrl) {
        mutableStateOf(bundle.wssUrl)
    }
    val effectiveBundle = remember(bundle, selectedWssUrl) {
        bundle.copy(wssUrl = selectedWssUrl, wssCandidates = emptyList())
    }
    val bundleJson = remember(effectiveBundle) {
        ProtocolJson.encodeToString(PairingBundle.serializer(), effectiveBundle)
    }
    var copiedCode by remember { mutableStateOf(false) }
    var copiedJson by remember { mutableStateOf(false) }

    LaunchedEffect(copiedCode) {
        if (copiedCode) {
            delay(1800L)
            copiedCode = false
        }
    }
    LaunchedEffect(copiedJson) {
        if (copiedJson) {
            delay(1800L)
            copiedJson = false
        }
    }

    val isExpired = bundle.expiresAt.isNotBlank() && remainingSeconds <= 0L

    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(tokens.backdropScrim)
                .clickable(
                    interactionSource = remember { MutableInteractionSource() },
                    indication = null,
                    onClick = onDismiss,
                )
                .padding(Space4),
            contentAlignment = Alignment.Center,
        ) {
            Surface(
                modifier = Modifier
                    .widthIn(max = 480.dp)
                    .fillMaxWidth()
                    .clickable(
                        interactionSource = remember { MutableInteractionSource() },
                        indication = null,
                        onClick = {},
                    ),
                shape = RoundedCornerShape(16.dp),
                color = SkeinTheme.sheetBg,
                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                shadowElevation = 8.dp,
            ) {
                Column(
                    modifier = Modifier
                        .verticalScroll(rememberScrollState())
                        .padding(18.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        SkeinIconTile(
                            icon = Icons.Outlined.QrCode2,
                            tint = colors.activeControlTint,
                        )
                        Column(modifier = Modifier.weight(1f)) {
                            Text(
                                text = skeinString(SkeinStr.hosts_invite_title),
                                color = colors.text,
                                style = MaterialTheme.typography.titleMedium,
                                fontWeight = FontWeight.SemiBold,
                            )
                            if (bundle.hostName.isNotBlank()) {
                                Text(
                                    text = bundle.hostName,
                                    color = colors.textMuted,
                                    style = SkeinTypographyTokens.monoSmall,
                                )
                            }
                        }
                        if (isExpired) {
                            SkeinPill(
                                label = skeinString(SkeinStr.pairing_expired_badge),
                                accentColor = tokens.statusFailed,
                                monospace = true,
                            )
                        }
                        SkeinTonalCircleButton(
                            icon = Icons.Outlined.Close,
                            contentDescription = skeinString(SkeinStr.common_close),
                            onClick = onDismiss,
                            size = 30.dp,
                            iconSize = 15.dp,
                        )
                    }

                    // Offline high-contrast ZXing QR box (4-module quiet zone)
                    SkeinQrCodeBox(
                        payload = bundleJson,
                        modifier = Modifier.size(220.dp),
                    )

                    if (selectedWssUrl.isNotBlank()) {
                        Text(
                            text = selectedWssUrl,
                            color = colors.textMuted,
                            style = SkeinTypographyTokens.monoSmall,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            textAlign = TextAlign.Center,
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }

                    if (bundle.wssCandidates.size > 1) {
                        FlowRow(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.CenterHorizontally),
                            verticalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            bundle.wssCandidates.forEach { candidate ->
                                val label = compactWssAddressLabel(candidate)
                                if (label.isNotBlank()) {
                                    val isSelected = candidate == selectedWssUrl
                                    SkeinCompactSurface(
                                        onClick = {
                                            selectedWssUrl = candidate
                                            copiedJson = false
                                        },
                                        shape = RoundedCornerShape(8.dp),
                                        color = if (isSelected) tokens.primaryBtnBg else colors.surfaceInset,
                                        contentColor = if (isSelected) tokens.primaryBtnText else colors.textMuted,
                                        border = BorderStroke(
                                            width = 0.5.dp,
                                            color = if (isSelected) tokens.primaryBtnBg else tokens.hairlineBorder,
                                        ),
                                        pressedScale = 0.97f,
                                    ) {
                                        Box(
                                            modifier = Modifier
                                                .heightIn(min = 28.dp)
                                                .padding(horizontal = 10.dp, vertical = 5.dp),
                                            contentAlignment = Alignment.Center,
                                        ) {
                                            Text(
                                                text = label,
                                                style = SkeinTypographyTokens.monoSmall,
                                                fontWeight = if (isSelected) FontWeight.SemiBold else FontWeight.Normal,
                                                maxLines = 1,
                                                softWrap = false,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                        }
                                    }
                                }
                            }
                        }
                    }

                    // One-Time Short Code + Copy + 5-min countdown
                    Surface(
                        modifier = Modifier.fillMaxWidth(),
                        shape = RoundedCornerShape(12.dp),
                        color = colors.surfaceInset,
                        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                    ) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 14.dp, vertical = 10.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(Space2),
                        ) {
                            Column(modifier = Modifier.weight(1f)) {
                                Text(
                                    text = skeinString(SkeinStr.pairing_code_label),
                                    color = colors.textMuted,
                                    style = MaterialTheme.typography.labelSmall,
                                )
                                SelectionContainer {
                                    Text(
                                        text = bundle.oneTimeCode,
                                        color = colors.text,
                                        style = SkeinTypographyTokens.monoLarge,
                                    )
                                }
                            }
                            if (bundle.expiresAt.isNotBlank()) {
                                Text(
                                    text = if (isExpired) {
                                        skeinString(SkeinStr.pairing_countdown_expired)
                                    } else {
                                        skeinString(
                                            SkeinStr.pairing_countdown_remaining,
                                            formatCountdownMmSs(remainingSeconds),
                                        )
                                    },
                                    color = if (isExpired) tokens.statusFailed else tokens.statusApproval,
                                    style = SkeinTypographyTokens.monoSmall,
                                )
                            }
                            SkeinTonalCircleButton(
                                icon = if (copiedCode) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                                contentDescription = skeinString(
                                    if (copiedCode) SkeinStr.common_copied else SkeinStr.common_copy,
                                ),
                                onClick = {
                                    clipboard.copyText("skein-code", bundle.oneTimeCode)
                                    copiedCode = true
                                },
                                size = 30.dp,
                                iconSize = 15.dp,
                                containerColor = tokens.secondaryBtnBg,
                                contentColor = if (copiedCode) tokens.statusDone else colors.text,
                            )
                        }
                    }

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        HostPillActionButton(
                            label = skeinString(
                                if (copiedJson) SkeinStr.common_copied else SkeinStr.hosts_invite_copy_json,
                            ),
                            icon = if (copiedJson) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                            containerColor = tokens.secondaryBtnBg,
                            contentColor = if (copiedJson) tokens.statusDone else colors.text,
                            onClick = {
                                clipboard.copyText("skein-pairing-bundle", bundleJson)
                                copiedJson = true
                            },
                            minHeight = 36.dp,
                            modifier = Modifier.weight(1f),
                        )

                        Button(
                            onClick = onRegenerate,
                            interactionSource = regenInteraction,
                            modifier = Modifier
                                .weight(1f)
                                .heightIn(min = 36.dp)
                                .skeinPressScale(regenInteraction, pressedScale = 0.97f),
                            shape = RoundedCornerShape(10.dp),
                            contentPadding = PaddingValues(horizontal = 12.dp, vertical = 7.dp),
                            colors = skeinPrimaryButtonColors(),
                        ) {
                            Icon(
                                imageVector = Icons.Outlined.Refresh,
                                contentDescription = null,
                                modifier = Modifier.size(15.dp),
                            )
                            Spacer(modifier = Modifier.size(6.dp))
                            Text(
                                text = skeinString(SkeinStr.hosts_invite_regenerate),
                                style = MaterialTheme.typography.labelLarge.copy(fontSize = 13.sp),
                                fontWeight = FontWeight.SemiBold,
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
            }
        }
    }
}

@Preview
@Composable
private fun HostsScreenPreview() {
    val state = remember { DemoPreviewBridgeClient().state }.collectAsState().value
    SkeinThemeProvider(themeId = SkeinThemeId.DUSK_DARK) {
        HostsScreen(
            uiState = SkeinUiState(hosts = state.snapshot.hosts),
            actions = SkeinUiActions(),
        )
    }
}

@Preview
@Composable
private fun HostsScreenEmptyPreview() {
    SkeinThemeProvider(themeId = SkeinThemeId.DUSK_LIGHT) {
        HostsScreen(
            uiState = SkeinUiState(hosts = emptyList()),
            actions = SkeinUiActions(),
        )
    }
}
