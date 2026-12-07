package io.github.xinghe98.skein.ui.screens

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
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
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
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
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.Hub
import androidx.compose.material.icons.outlined.Link
import androidx.compose.material.icons.outlined.LinkOff
import androidx.compose.material.icons.outlined.QrCode2
import androidx.compose.material.icons.outlined.QrCodeScanner
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Shield
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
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
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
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
import io.github.xinghe98.skein.ui.components.ConnectionPhaseBadge
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinQrCodeBox
import io.github.xinghe98.skein.ui.components.TransportPill
import io.github.xinghe98.skein.ui.components.ZeronEmptyState
import io.github.xinghe98.skein.ui.components.ZeronFloatingChromeBottomPadding
import io.github.xinghe98.skein.ui.components.ZeronIconTile
import io.github.xinghe98.skein.ui.components.ZeronScreenHeader
import io.github.xinghe98.skein.ui.components.ZeronSectionHeader
import io.github.xinghe98.skein.ui.components.ZeronSegmentedGap
import io.github.xinghe98.skein.ui.components.ZeronSegmentedGroup
import io.github.xinghe98.skein.ui.components.ZeronSegmentedRow
import io.github.xinghe98.skein.ui.components.ZeronSlidingPillBar
import io.github.xinghe98.skein.ui.components.ZeronStatusBarScrim
import io.github.xinghe98.skein.ui.components.ZeronTonalCircleButton
import io.github.xinghe98.skein.ui.components.formatCountdownMmSs
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.components.zeronSegmentShape
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space4
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.zeronPressScale
import kotlinx.coroutines.delay
import org.jetbrains.compose.ui.tooling.preview.Preview

@Composable
fun HostsScreen(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    var showManualDialog by remember { mutableStateOf(false) }
    var lastInviteHostId by remember { mutableStateOf("") }
    val expandedPairedHosts = remember { mutableStateMapOf<String, Boolean>() }

    val listState = rememberLazyListState()
    val scrolled by remember(listState) {
        derivedStateOf { listState.firstVisibleItemIndex > 0 || listState.firstVisibleItemScrollOffset > 0 }
    }
    val topInset = WindowInsets.statusBars.asPaddingValues().calculateTopPadding()
    val liveCount = remember(uiState.hosts) {
        uiState.hosts.count { it.isLive || it.host.connected }
    }

    Box(
        modifier = modifier
            .fillMaxSize()
            .background(colors.background),
    ) {
        LazyColumn(
            state = listState,
            modifier = Modifier.fillMaxSize(),
            contentPadding = PaddingValues(
                top = topInset + 8.dp,
                bottom = ZeronFloatingChromeBottomPadding,
            ),
        ) {
            item(key = "hosts-header") {
                ZeronScreenHeader(
                    title = skeinString(SkeinStr.hosts_title),
                    subtitle = if (uiState.hosts.isNotEmpty()) "$liveCount / ${uiState.hosts.size}" else null,
                    actions = {
                        ZeronTonalCircleButton(
                            icon = Icons.Outlined.Add,
                            contentDescription = skeinString(SkeinStr.hosts_add_manual),
                            onClick = { showManualDialog = true },
                        )
                        ZeronTonalCircleButton(
                            icon = Icons.Outlined.QrCodeScanner,
                            contentDescription = skeinString(SkeinStr.hosts_pair_action),
                            onClick = actions.onOpenPairing,
                            containerColor = colors.accent,
                            contentColor = colors.accentText,
                        )
                    },
                )
            }

            if (uiState.hosts.isEmpty()) {
                item(key = "hosts-empty") {
                    ZeronEmptyState(
                        icon = Icons.Outlined.Dns,
                        title = skeinString(SkeinStr.hosts_empty_title),
                        body = skeinString(SkeinStr.hosts_empty_body),
                        action = {
                            Column(
                                modifier = Modifier.fillMaxWidth(),
                                verticalArrangement = Arrangement.spacedBy(10.dp),
                                horizontalAlignment = Alignment.CenterHorizontally,
                            ) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                                ) {
                                    HostPillActionButton(
                                        label = skeinString(SkeinStr.hosts_pair_action),
                                        icon = Icons.Outlined.QrCodeScanner,
                                        containerColor = colors.accent,
                                        contentColor = colors.accentText,
                                        onClick = actions.onOpenPairing,
                                        modifier = Modifier.weight(1f),
                                    )
                                    HostPillActionButton(
                                        label = skeinString(SkeinStr.hosts_add_manual),
                                        icon = Icons.Outlined.Terminal,
                                        containerColor = MaterialTheme.colorScheme.surfaceContainerHigh,
                                        contentColor = colors.text,
                                        onClick = { showManualDialog = true },
                                        modifier = Modifier.weight(1f),
                                    )
                                }
                                HostPillActionButton(
                                    label = skeinString(SkeinStr.hosts_demo_preview),
                                    containerColor = MaterialTheme.colorScheme.secondaryContainer,
                                    contentColor = colors.accent,
                                    onClick = { actions.onToggleDemoMode(true) },
                                    modifier = Modifier.fillMaxWidth(),
                                )
                            }
                        },
                    )
                }

                item(key = "hosts-empty-trust-note") {
                    TrustBoundaryNoteCard(
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 6.dp),
                    )
                }
            } else {
                item(key = "hosts-section-header") {
                    ZeronSectionHeader(
                        title = skeinString(SkeinStr.hosts_title),
                        count = uiState.hosts.size,
                    )
                }

                itemsIndexed(
                    items = uiState.hosts,
                    key = { _, hostState -> hostState.host.id },
                ) { index, hostState ->
                    val hostId = hostState.host.id
                    val devicesExpanded = expandedPairedHosts[hostId] == true
                    val shape = zeronSegmentShape(
                        index = index,
                        count = uiState.hosts.size,
                        outer = 24.dp,
                        inner = 6.dp,
                    )
                    Column(
                        modifier = Modifier
                            .animateItem()
                            .padding(horizontal = 16.dp),
                    ) {
                        HostSegmentedRow(
                            hostState = hostState,
                            shape = shape,
                            pairedClients = uiState.pairedClientsByHost[hostId].orEmpty(),
                            pairedDevicesExpanded = devicesExpanded,
                            onTogglePairedDevices = {
                                val next = !devicesExpanded
                                expandedPairedHosts[hostId] = next
                                if (next) {
                                    actions.onRefreshPairedClients(hostId)
                                }
                            },
                            onRefreshPairedDevices = { actions.onRefreshPairedClients(hostId) },
                            onRevokePairedClient = { clientId ->
                                actions.onRevokePairedClient(hostId, clientId)
                            },
                            onGenerateInvite = {
                                lastInviteHostId = hostId
                                actions.onCreatePairInvite(hostId)
                            },
                            onConnect = { actions.onConnectHost(hostId) },
                            onDisconnect = { actions.onDisconnectHost(hostId) },
                            onRemove = { actions.onRemoveHost(hostId) },
                        )
                        if (index < uiState.hosts.lastIndex) {
                            Spacer(Modifier.height(ZeronSegmentedGap))
                        }
                    }
                }

                item(key = "trust-boundary-note") {
                    TrustBoundaryNoteCard(
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 14.dp),
                    )
                }
            }
        }

        ZeronStatusBarScrim(scrolled = scrolled)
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
private fun TrustBoundaryNoteCard(
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = RoundedCornerShape(24.dp),
        color = colors.surfaceInset,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(16.dp),
            verticalAlignment = Alignment.Top,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            ZeronIconTile(
                icon = Icons.Outlined.Shield,
                tint = colors.accent,
                size = 38.dp,
                iconSize = 18.dp,
                cornerRadius = 12.dp,
            )
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Text(
                    text = skeinString(SkeinStr.hosts_trust_boundary_title),
                    color = colors.text,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.SemiBold,
                )
                Text(
                    text = skeinString(SkeinStr.hosts_trust_boundary_desc),
                    color = colors.textMuted,
                    style = MaterialTheme.typography.bodySmall,
                )
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun HostSegmentedRow(
    hostState: HostState,
    shape: Shape,
    pairedClients: List<PairedClient>,
    pairedDevicesExpanded: Boolean,
    onTogglePairedDevices: () -> Unit,
    onRefreshPairedDevices: () -> Unit,
    onRevokePairedClient: (String) -> Unit,
    onGenerateInvite: () -> Unit,
    onConnect: () -> Unit,
    onDisconnect: () -> Unit,
    onRemove: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val scheme = MaterialTheme.colorScheme
    val reducedMotion = rememberReducedMotion()
    val host = hostState.host
    val isConnected = hostState.isLive || host.connected

    val (modeIcon, modeTint) = when (hostState.effectiveMode) {
        ProtocolConstants.TRANSPORT_RELAY -> Icons.Outlined.Hub to colors.statusRelay
        ProtocolConstants.TRANSPORT_WSS -> Icons.Outlined.Link to colors.statusInfo
        ProtocolConstants.TRANSPORT_SSH -> Icons.Outlined.Terminal to colors.accent
        else -> Icons.Outlined.Dns to colors.textMuted
    }
    val statusDotColor by animateColorAsState(
        targetValue = if (isConnected) colors.badgeSuccess else colors.textMuted.copy(alpha = 0.35f),
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "host-status-dot",
    )
    val chevronRotation by animateFloatAsState(
        targetValue = if (pairedDevicesExpanded) 180f else 0f,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "paired-chevron",
    )

    ZeronSegmentedRow(shape = shape) {
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            // Top header: transport icon tile + host name & address + live status dot & remove
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                ZeronIconTile(
                    icon = modeIcon,
                    tint = modeTint,
                    size = 44.dp,
                    iconSize = 21.dp,
                    cornerRadius = 15.dp,
                )
                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(3.dp),
                ) {
                    Text(
                        text = host.name.ifBlank { host.id },
                        color = colors.text,
                        style = MaterialTheme.typography.titleMedium,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    if (host.address.isNotBlank()) {
                        Text(
                            text = host.address,
                            color = colors.textMuted,
                            style = SkeinTypographyTokens.monoSmall,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
                Box(
                    modifier = Modifier
                        .size(10.dp)
                        .clip(CircleShape)
                        .background(statusDotColor),
                )
                ZeronTonalCircleButton(
                    icon = Icons.Outlined.DeleteOutline,
                    contentDescription = skeinString(SkeinStr.hosts_delete_cd, host.name),
                    onClick = onRemove,
                    size = 36.dp,
                    iconSize = 18.dp,
                    containerColor = lerp(colors.surfaceInset, tokens.statusFailed, 0.14f),
                    contentColor = tokens.statusFailed,
                )
            }

            // Status & transport pills
            FlowRow(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                ConnectionPhaseBadge(phase = hostState.phase)
                TransportPill(mode = hostState.effectiveMode)
                if (host.relayRouteId.isNotBlank() && hostState.effectiveMode != ProtocolConstants.TRANSPORT_RELAY) {
                    SkeinPill(
                        label = skeinString(SkeinStr.hosts_relay_ready),
                        accentColor = colors.statusRelay,
                    )
                }
            }

            if (host.certFingerprintSha256.isNotBlank()) {
                val shortFp = if (host.certFingerprintSha256.length > 26) {
                    host.certFingerprintSha256.take(22) + "..."
                } else {
                    host.certFingerprintSha256
                }
                Text(
                    text = skeinString(SkeinStr.hosts_fingerprint_label, shortFp),
                    color = colors.textMuted,
                    style = SkeinTypographyTokens.monoSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }

            if (hostState.isSyncing) {
                val progress = if (hostState.syncTargetSeq > 0L) {
                    (hostState.syncLocalSeq.toFloat() / hostState.syncTargetSeq.toFloat()).coerceIn(0f, 1f)
                } else {
                    0f
                }
                Column(verticalArrangement = Arrangement.spacedBy(5.dp)) {
                    Text(
                        text = skeinString(
                            SkeinStr.sync_progress_label,
                            hostState.syncLocalSeq,
                            hostState.syncTargetSeq,
                        ),
                        color = tokens.statusApproval,
                        style = SkeinTypographyTokens.monoSmall,
                    )
                    if (hostState.syncTargetSeq > 0L) {
                        LinearProgressIndicator(
                            progress = { progress },
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(5.dp)
                                .clip(CircleShape),
                            color = tokens.statusApproval,
                            trackColor = colors.surfaceInset,
                        )
                    } else {
                        LinearProgressIndicator(
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(5.dp)
                                .clip(CircleShape),
                            color = tokens.statusApproval,
                            trackColor = colors.surfaceInset,
                        )
                    }
                }
            }

            hostState.lastError?.let { rpcErr ->
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(12.dp))
                        .background(lerp(colors.surfaceInset, tokens.statusFailed, 0.12f))
                        .padding(horizontal = 10.dp, vertical = 8.dp),
                ) {
                    Text(
                        text = SkeinErrorLocalizer.fromRpcError(rpcErr).resolve(),
                        color = tokens.statusFailed,
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
            }

            // Compact tactile pill actions
            FlowRow(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                if (isConnected) {
                    HostPillActionButton(
                        label = skeinString(SkeinStr.hosts_invite_action),
                        icon = Icons.Outlined.QrCode2,
                        containerColor = scheme.secondaryContainer,
                        contentColor = colors.accent,
                        onClick = onGenerateInvite,
                    )
                    HostPillActionButton(
                        label = skeinString(SkeinStr.hosts_disconnect),
                        icon = Icons.Outlined.LinkOff,
                        containerColor = scheme.surfaceContainerHigh,
                        contentColor = colors.text,
                        onClick = onDisconnect,
                    )
                    HostPillActionButton(
                        label = skeinString(SkeinStr.hosts_reconnect),
                        icon = Icons.Outlined.Refresh,
                        containerColor = colors.surfaceInset,
                        contentColor = colors.textMuted,
                        onClick = onConnect,
                    )
                } else {
                    HostPillActionButton(
                        label = skeinString(SkeinStr.hosts_connect),
                        icon = Icons.Outlined.Link,
                        containerColor = colors.accent,
                        contentColor = colors.accentText,
                        onClick = onConnect,
                    )
                }
            }

            // Expandable Paired Devices drawer for connected hosts
            if (isConnected) {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .defaultMinSize(minHeight = 42.dp)
                            .clip(RoundedCornerShape(14.dp))
                            .background(colors.surfaceInset)
                            .clickable(onClick = onTogglePairedDevices)
                            .padding(horizontal = 12.dp, vertical = 8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.Devices,
                            contentDescription = null,
                            tint = colors.textMuted,
                            modifier = Modifier.size(16.dp),
                        )
                        Text(
                            text = skeinString(SkeinStr.hosts_paired_devices_title),
                            color = colors.text,
                            style = MaterialTheme.typography.labelLarge,
                            modifier = Modifier.weight(1f),
                        )
                        if (pairedDevicesExpanded) {
                            ZeronTonalCircleButton(
                                icon = Icons.Outlined.Refresh,
                                contentDescription = skeinString(SkeinStr.common_refresh),
                                onClick = onRefreshPairedDevices,
                                size = 32.dp,
                                iconSize = 16.dp,
                                containerColor = scheme.surfaceContainerHigh,
                                contentColor = colors.textMuted,
                            )
                        }
                        Icon(
                            imageVector = Icons.Outlined.ExpandMore,
                            contentDescription = null,
                            tint = colors.textMuted,
                            modifier = Modifier
                                .size(18.dp)
                                .rotate(chevronRotation),
                        )
                    }

                    AnimatedVisibility(
                        visible = pairedDevicesExpanded,
                        enter = SkeinMotion.expandEnter(reducedMotion),
                        exit = SkeinMotion.collapseExit(reducedMotion),
                    ) {
                        if (pairedClients.isEmpty()) {
                            Text(
                                text = skeinString(SkeinStr.hosts_paired_devices_empty),
                                color = colors.textMuted,
                                style = MaterialTheme.typography.bodySmall,
                                modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp),
                            )
                        } else {
                            ZeronSegmentedGroup(
                                count = pairedClients.size,
                                horizontalPadding = 0.dp,
                                outerRadius = 18.dp,
                                innerRadius = 6.dp,
                            ) { idx, clientShape ->
                                val client = pairedClients[idx]
                                PairedClientRow(
                                    client = client,
                                    shape = clientShape,
                                    onRevoke = { onRevokePairedClient(client.id) },
                                )
                            }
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
) {
    val interactionSource = remember { MutableInteractionSource() }
    Surface(
        onClick = onClick,
        interactionSource = interactionSource,
        shape = CircleShape,
        color = containerColor,
        contentColor = contentColor,
        modifier = modifier
            .defaultMinSize(minHeight = 42.dp)
            .zeronPressScale(interactionSource, pressedScale = 0.96f),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 14.dp, vertical = 9.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.CenterHorizontally),
        ) {
            if (icon != null) {
                Icon(
                    imageVector = icon,
                    contentDescription = null,
                    modifier = Modifier.size(16.dp),
                )
            }
            Text(
                text = label,
                style = MaterialTheme.typography.labelLarge,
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
    ZeronSegmentedRow(
        shape = shape,
        containerColor = colors.surfaceInset,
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
                    containerColor = lerp(SkeinTheme.zeronCardBg, tokens.statusFailed, 0.14f),
                    contentColor = tokens.statusFailed,
                    onClick = onRevoke,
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
                shape = RoundedCornerShape(28.dp),
                color = SkeinTheme.zeronSheetBg,
                shadowElevation = 12.dp,
            ) {
                Column(
                    modifier = Modifier
                        .verticalScroll(rememberScrollState())
                        .padding(20.dp),
                    verticalArrangement = Arrangement.spacedBy(14.dp),
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(Space2),
                    ) {
                        ZeronIconTile(
                            icon = Icons.Outlined.Terminal,
                            tint = colors.accent,
                        )
                        Text(
                            text = skeinString(SkeinStr.hosts_manual_title),
                            color = colors.text,
                            style = MaterialTheme.typography.titleLarge,
                            modifier = Modifier.weight(1f),
                        )
                        ZeronTonalCircleButton(
                            icon = Icons.Outlined.Close,
                            contentDescription = skeinString(SkeinStr.common_close),
                            onClick = onDismiss,
                            size = 40.dp,
                            iconSize = 18.dp,
                        )
                    }

                    // Mode selector: Local / SSH (Zeron Sliding Pill Bar)
                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Text(
                            text = skeinString(SkeinStr.hosts_manual_mode_label),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.labelLarge,
                        )
                        ZeronSlidingPillBar(
                            labels = modes.map { it.second },
                            selectedIndex = modes.indexOfFirst { it.first == mode }.coerceAtLeast(0),
                            onSelect = { idx -> mode = modes[idx].first },
                        )
                    }

                    val fieldColors = OutlinedTextFieldDefaults.colors(
                        focusedBorderColor = colors.accent,
                        unfocusedBorderColor = Color.Transparent,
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
                        shape = RoundedCornerShape(18.dp),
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
                        shape = RoundedCornerShape(18.dp),
                        colors = fieldColors,
                    )

                    OutlinedTextField(
                        value = token,
                        onValueChange = { token = it },
                        modifier = Modifier.fillMaxWidth(),
                        singleLine = true,
                        label = { Text(skeinString(SkeinStr.hosts_manual_token_label)) },
                        textStyle = SkeinTypographyTokens.monoMedium.copy(color = colors.text),
                        shape = RoundedCornerShape(18.dp),
                        colors = fieldColors,
                    )

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        HostPillActionButton(
                            label = skeinString(SkeinStr.common_cancel),
                            containerColor = MaterialTheme.colorScheme.surfaceContainerHigh,
                            contentColor = colors.text,
                            onClick = onDismiss,
                            modifier = Modifier
                                .weight(1f)
                                .defaultMinSize(minHeight = 48.dp),
                        )
                        Button(
                            onClick = { onSubmit(name, mode, address, token) },
                            enabled = address.isNotBlank(),
                            interactionSource = submitInteraction,
                            modifier = Modifier
                                .weight(1f)
                                .defaultMinSize(minHeight = 48.dp)
                                .zeronPressScale(submitInteraction, pressedScale = 0.96f),
                            shape = CircleShape,
                            colors = skeinPrimaryButtonColors(),
                        ) {
                            Text(
                                text = skeinString(SkeinStr.hosts_manual_submit),
                                style = MaterialTheme.typography.labelLarge,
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
                shape = RoundedCornerShape(28.dp),
                color = SkeinTheme.zeronSheetBg,
                shadowElevation = 12.dp,
            ) {
                Column(
                    modifier = Modifier
                        .verticalScroll(rememberScrollState())
                        .padding(20.dp),
                    verticalArrangement = Arrangement.spacedBy(14.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        ZeronIconTile(
                            icon = Icons.Outlined.QrCode2,
                            tint = colors.accent,
                        )
                        Column(modifier = Modifier.weight(1f)) {
                            Text(
                                text = skeinString(SkeinStr.hosts_invite_title),
                                color = colors.text,
                                style = MaterialTheme.typography.titleLarge,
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
                        ZeronTonalCircleButton(
                            icon = Icons.Outlined.Close,
                            contentDescription = skeinString(SkeinStr.common_close),
                            onClick = onDismiss,
                            size = 40.dp,
                            iconSize = 18.dp,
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
                                    val chipInteraction = remember(candidate) { MutableInteractionSource() }
                                    Surface(
                                        onClick = {
                                            selectedWssUrl = candidate
                                            copiedJson = false
                                        },
                                        interactionSource = chipInteraction,
                                        shape = CircleShape,
                                        color = if (isSelected) colors.accent.copy(alpha = 0.16f) else colors.surfaceInset,
                                        contentColor = if (isSelected) colors.accent else colors.textMuted,
                                        border = BorderStroke(
                                            width = 1.dp,
                                            color = if (isSelected) colors.accent else tokens.hairlineBorder,
                                        ),
                                        modifier = Modifier
                                            .defaultMinSize(minHeight = 44.dp)
                                            .zeronPressScale(chipInteraction, pressedScale = 0.96f),
                                    ) {
                                        Box(
                                            modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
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
                        shape = RoundedCornerShape(18.dp),
                        color = colors.surfaceInset,
                    ) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 14.dp, vertical = 12.dp),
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
                                        color = colors.accent,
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
                            ZeronTonalCircleButton(
                                icon = if (copiedCode) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                                contentDescription = skeinString(
                                    if (copiedCode) SkeinStr.common_copied else SkeinStr.common_copy,
                                ),
                                onClick = {
                                    clipboard.copyText("skein-code", bundle.oneTimeCode)
                                    copiedCode = true
                                },
                                size = 38.dp,
                                iconSize = 18.dp,
                                containerColor = MaterialTheme.colorScheme.surfaceContainerHigh,
                                contentColor = if (copiedCode) tokens.statusDone else colors.accent,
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
                            containerColor = MaterialTheme.colorScheme.surfaceContainerHigh,
                            contentColor = if (copiedJson) tokens.statusDone else colors.text,
                            onClick = {
                                clipboard.copyText("skein-pairing-bundle", bundleJson)
                                copiedJson = true
                            },
                            modifier = Modifier
                                .weight(1f)
                                .defaultMinSize(minHeight = 48.dp),
                        )

                        Button(
                            onClick = onRegenerate,
                            interactionSource = regenInteraction,
                            modifier = Modifier
                                .weight(1f)
                                .defaultMinSize(minHeight = 48.dp)
                                .zeronPressScale(regenInteraction, pressedScale = 0.96f),
                            shape = CircleShape,
                            contentPadding = PaddingValues(horizontal = 12.dp, vertical = 10.dp),
                            colors = skeinPrimaryButtonColors(),
                        ) {
                            Icon(
                                imageVector = Icons.Outlined.Refresh,
                                contentDescription = null,
                                modifier = Modifier.size(16.dp),
                            )
                            Spacer(modifier = Modifier.size(6.dp))
                            Text(
                                text = skeinString(SkeinStr.hosts_invite_regenerate),
                                style = MaterialTheme.typography.labelLarge,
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
    SkeinThemeProvider(themeId = SkeinThemeId.ZERON_DARK) {
        HostsScreen(
            uiState = SkeinUiState(hosts = state.snapshot.hosts),
            actions = SkeinUiActions(),
        )
    }
}

@Preview
@Composable
private fun HostsScreenEmptyPreview() {
    SkeinThemeProvider(themeId = SkeinThemeId.ZERON_LIGHT) {
        HostsScreen(
            uiState = SkeinUiState(hosts = emptyList()),
            actions = SkeinUiActions(),
        )
    }
}
