package io.github.xinghe98.skein.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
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
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.Link
import androidx.compose.material.icons.outlined.LinkOff
import androidx.compose.material.icons.outlined.QrCode2
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Shield
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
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
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinQrCodeBox
import io.github.xinghe98.skein.ui.components.SkeinTopBar
import io.github.xinghe98.skein.ui.components.TransportPill
import io.github.xinghe98.skein.ui.components.formatCountdownMmSs
import io.github.xinghe98.skein.ui.components.skeinOutlinedButtonColors
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.theme.RadiusCard
import io.github.xinghe98.skein.ui.theme.RadiusLG
import io.github.xinghe98.skein.ui.theme.RadiusMD
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.Space4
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

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(colors.background),
    ) {
        SkeinTopBar(
            title = skeinString(SkeinStr.hosts_title),
            actions = {
                OutlinedButton(
                    onClick = { showManualDialog = true },
                    modifier = Modifier.defaultMinSize(minWidth = 44.dp, minHeight = 40.dp),
                    shape = RoundedCornerShape(RadiusLG),
                    border = BorderStroke(1.dp, colors.borderControl),
                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                    colors = skeinOutlinedButtonColors(contentColor = colors.text),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Terminal,
                        contentDescription = null,
                        modifier = Modifier.size(15.dp),
                    )
                    Spacer(modifier = Modifier.size(4.dp))
                    Text(
                        text = skeinString(SkeinStr.hosts_add_manual),
                        style = MaterialTheme.typography.labelMedium,
                        maxLines = 1,
                        softWrap = false,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                Button(
                    onClick = actions.onOpenPairing,
                    modifier = Modifier.defaultMinSize(minWidth = 44.dp, minHeight = 40.dp),
                    shape = RoundedCornerShape(RadiusLG),
                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                    colors = skeinPrimaryButtonColors(),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Add,
                        contentDescription = null,
                        modifier = Modifier.size(15.dp),
                    )
                    Spacer(modifier = Modifier.size(4.dp))
                    Text(
                        text = skeinString(SkeinStr.hosts_pair_action),
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        softWrap = false,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            },
        )

        if (uiState.hosts.isEmpty()) {
            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(20.dp),
                contentAlignment = Alignment.Center,
            ) {
                Column(verticalArrangement = Arrangement.spacedBy(Space3)) {
                    SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                        Text(
                            text = skeinString(SkeinStr.hosts_empty_title),
                            color = colors.text,
                            style = MaterialTheme.typography.titleMedium,
                        )
                        Text(
                            text = skeinString(SkeinStr.hosts_empty_body),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodySmall,
                        )
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            Button(
                                onClick = actions.onOpenPairing,
                                modifier = Modifier
                                    .weight(1f)
                                    .defaultMinSize(minHeight = 48.dp),
                                shape = RoundedCornerShape(RadiusLG),
                                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 10.dp),
                                colors = skeinPrimaryButtonColors(),
                            ) {
                                Text(
                                    text = skeinString(SkeinStr.hosts_pair_action),
                                    style = MaterialTheme.typography.labelMedium,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    softWrap = false,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                            OutlinedButton(
                                onClick = { showManualDialog = true },
                                modifier = Modifier
                                    .weight(1f)
                                    .defaultMinSize(minHeight = 48.dp),
                                shape = RoundedCornerShape(RadiusLG),
                                border = BorderStroke(1.dp, colors.borderControl),
                                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 10.dp),
                                colors = skeinOutlinedButtonColors(contentColor = colors.text),
                            ) {
                                Text(
                                    text = skeinString(SkeinStr.hosts_add_manual),
                                    style = MaterialTheme.typography.labelMedium,
                                    maxLines = 1,
                                    softWrap = false,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }
                        OutlinedButton(
                            onClick = { actions.onToggleDemoMode(true) },
                            modifier = Modifier
                                .fillMaxWidth()
                                .defaultMinSize(minHeight = 48.dp),
                            shape = RoundedCornerShape(RadiusLG),
                            border = BorderStroke(1.dp, colors.borderControl),
                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 10.dp),
                            colors = skeinOutlinedButtonColors(contentColor = colors.accent),
                        ) {
                            Text(
                                text = skeinString(SkeinStr.hosts_demo_preview),
                                style = MaterialTheme.typography.labelMedium,
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }

                    TrustBoundaryNoteCard()
                }
            }
        } else {
            LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(Space4),
                verticalArrangement = Arrangement.spacedBy(Space3),
            ) {
                items(uiState.hosts, key = { it.host.id }) { hostState ->
                    val hostId = hostState.host.id
                    val devicesExpanded = expandedPairedHosts[hostId] == true
                    HostCard(
                        hostState = hostState,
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
                }

                item(key = "trust-boundary-note") {
                    TrustBoundaryNoteCard()
                }
            }
        }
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
private fun TrustBoundaryNoteCard() {
    val colors = SkeinTheme.colors
    SkeinOutlinedCard(
        modifier = Modifier.fillMaxWidth(),
        containerColor = colors.surfaceInset,
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(Space2),
        ) {
            Icon(
                imageVector = Icons.Outlined.Shield,
                contentDescription = null,
                tint = colors.accent,
                modifier = Modifier.size(16.dp),
            )
            Text(
                text = skeinString(SkeinStr.hosts_trust_boundary_title),
                color = colors.text,
                style = MaterialTheme.typography.titleSmall,
                fontWeight = FontWeight.SemiBold,
            )
        }
        Text(
            text = skeinString(SkeinStr.hosts_trust_boundary_desc),
            color = colors.textMuted,
            style = MaterialTheme.typography.bodySmall,
        )
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun HostCard(
    hostState: HostState,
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
    val host = hostState.host
    val isConnected = hostState.isLive || host.connected

    SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(Space2),
        ) {
            Text(
                text = host.name.ifBlank { host.id },
                color = colors.text,
                style = MaterialTheme.typography.titleMedium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            ConnectionPhaseBadge(phase = hostState.phase)
        }

        FlowRow(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            TransportPill(mode = hostState.effectiveMode)
            if (host.relayRouteId.isNotBlank() && hostState.effectiveMode != ProtocolConstants.TRANSPORT_RELAY) {
                SkeinPill(
                    label = skeinString(SkeinStr.hosts_relay_ready),
                    accentColor = colors.statusRelay,
                )
            }
        }

        if (host.address.isNotBlank() || host.certFingerprintSha256.isNotBlank()) {
            Column(verticalArrangement = Arrangement.spacedBy(3.dp)) {
                if (host.address.isNotBlank()) {
                    Text(
                        text = host.address,
                        color = colors.textMuted,
                        style = SkeinTypographyTokens.monoMedium,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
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
            }
        }

        if (hostState.isSyncing) {
            val progress = if (hostState.syncTargetSeq > 0L) {
                (hostState.syncLocalSeq.toFloat() / hostState.syncTargetSeq.toFloat()).coerceIn(0f, 1f)
            } else {
                0f
            }
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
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
                            .height(4.dp),
                        color = tokens.statusApproval,
                        trackColor = colors.borderSubtle,
                    )
                } else {
                    LinearProgressIndicator(
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(4.dp),
                        color = tokens.statusApproval,
                        trackColor = colors.borderSubtle,
                    )
                }
            }
        }

        hostState.lastError?.let { rpcErr ->
            Text(
                text = SkeinErrorLocalizer.fromRpcError(rpcErr).resolve(),
                color = tokens.statusFailed,
                style = MaterialTheme.typography.bodySmall,
            )
        }

        // Primary host connection controls
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            FlowRow(
                modifier = Modifier.weight(1f),
                horizontalArrangement = Arrangement.spacedBy(Space2),
                verticalArrangement = Arrangement.spacedBy(Space2),
            ) {
                if (isConnected) {
                    OutlinedButton(
                        onClick = onDisconnect,
                        modifier = Modifier.defaultMinSize(minWidth = 48.dp, minHeight = 44.dp),
                        shape = RoundedCornerShape(RadiusLG),
                        border = BorderStroke(1.dp, colors.borderControl),
                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                        colors = skeinOutlinedButtonColors(contentColor = colors.text),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.LinkOff,
                            contentDescription = null,
                            tint = colors.text,
                            modifier = Modifier.size(15.dp),
                        )
                        Spacer(modifier = Modifier.size(5.dp))
                        Text(
                            text = skeinString(SkeinStr.hosts_disconnect),
                            style = MaterialTheme.typography.labelMedium,
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                    OutlinedButton(
                        onClick = onGenerateInvite,
                        modifier = Modifier.defaultMinSize(minWidth = 48.dp, minHeight = 44.dp),
                        shape = RoundedCornerShape(RadiusLG),
                        border = BorderStroke(1.dp, colors.accent.copy(alpha = 0.65f)),
                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                        colors = skeinOutlinedButtonColors(contentColor = colors.accent),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.QrCode2,
                            contentDescription = null,
                            tint = colors.accent,
                            modifier = Modifier.size(15.dp),
                        )
                        Spacer(modifier = Modifier.size(5.dp))
                        Text(
                            text = skeinString(SkeinStr.hosts_invite_action),
                            style = MaterialTheme.typography.labelMedium,
                            fontWeight = FontWeight.Medium,
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                    TextButton(
                        onClick = onConnect,
                        modifier = Modifier.defaultMinSize(minWidth = 48.dp, minHeight = 44.dp),
                        shape = RoundedCornerShape(RadiusLG),
                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 8.dp),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.Refresh,
                            contentDescription = null,
                            tint = colors.textMuted,
                            modifier = Modifier.size(15.dp),
                        )
                        Spacer(modifier = Modifier.size(4.dp))
                        Text(
                            text = skeinString(SkeinStr.hosts_reconnect),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.labelMedium,
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                } else {
                    Button(
                        onClick = onConnect,
                        modifier = Modifier.defaultMinSize(minWidth = 48.dp, minHeight = 48.dp),
                        shape = RoundedCornerShape(RadiusLG),
                        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 10.dp),
                        colors = skeinPrimaryButtonColors(),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.Link,
                            contentDescription = null,
                            modifier = Modifier.size(15.dp),
                        )
                        Spacer(modifier = Modifier.size(5.dp))
                        Text(
                            text = skeinString(SkeinStr.hosts_connect),
                            style = MaterialTheme.typography.labelMedium,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }
            }

            IconButton(onClick = onRemove) {
                Icon(
                    imageVector = Icons.Outlined.DeleteOutline,
                    contentDescription = skeinString(SkeinStr.hosts_delete_cd, host.name),
                    tint = tokens.statusFailed.copy(alpha = 0.85f),
                    modifier = Modifier.size(20.dp),
                )
            }
        }

        // Expandable Paired Devices section for connected hosts
        if (isConnected) {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(1.dp)
                    .background(tokens.hairlineBorder),
            )
            Column(verticalArrangement = Arrangement.spacedBy(Space2)) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .defaultMinSize(minHeight = 40.dp)
                        .clip(RoundedCornerShape(RadiusMD))
                        .clickable(onClick = onTogglePairedDevices)
                        .padding(vertical = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(Space2),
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
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = FontWeight.Medium,
                        modifier = Modifier.weight(1f),
                    )
                    if (pairedDevicesExpanded) {
                        IconButton(
                            onClick = onRefreshPairedDevices,
                            modifier = Modifier.size(32.dp),
                        ) {
                            Icon(
                                imageVector = Icons.Outlined.Refresh,
                                contentDescription = skeinString(SkeinStr.common_refresh),
                                tint = colors.textMuted,
                                modifier = Modifier.size(16.dp),
                            )
                        }
                    }
                    Icon(
                        imageVector = if (pairedDevicesExpanded) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore,
                        contentDescription = null,
                        tint = colors.textMuted,
                        modifier = Modifier.size(18.dp),
                    )
                }

                if (pairedDevicesExpanded) {
                    if (pairedClients.isEmpty()) {
                        Text(
                            text = skeinString(SkeinStr.hosts_paired_devices_empty),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodySmall,
                        )
                    } else {
                        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            pairedClients.forEach { client ->
                                PairedClientRow(
                                    client = client,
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
private fun PairedClientRow(
    client: PairedClient,
    onRevoke: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(RadiusLG),
        color = colors.surfaceInset,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = Space3, vertical = Space2),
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
                OutlinedButton(
                    onClick = onRevoke,
                    modifier = Modifier.defaultMinSize(minHeight = 40.dp),
                    shape = RoundedCornerShape(RadiusLG),
                    border = BorderStroke(1.dp, tokens.statusFailed.copy(alpha = 0.7f)),
                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                    colors = skeinOutlinedButtonColors(contentColor = tokens.statusFailed),
                ) {
                    Text(
                        text = skeinString(SkeinStr.hosts_revoke_device),
                        style = MaterialTheme.typography.labelMedium,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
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

    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(tokens.backdropScrim)
                .clickable(onClick = onDismiss)
                .imePadding()
                .padding(Space4),
            contentAlignment = Alignment.Center,
        ) {
            Surface(
                modifier = Modifier
                    .widthIn(max = 520.dp)
                    .fillMaxWidth()
                    .clickable(enabled = false, onClick = {}),
                shape = RoundedCornerShape(RadiusCard),
                color = tokens.popoverBg,
                border = BorderStroke(1.dp, tokens.hairlineBorder),
                shadowElevation = 8.dp,
            ) {
                Column(
                    modifier = Modifier
                        .verticalScroll(rememberScrollState())
                        .padding(Space4),
                    verticalArrangement = Arrangement.spacedBy(Space3),
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.SpaceBetween,
                    ) {
                        Text(
                            text = skeinString(SkeinStr.hosts_manual_title),
                            color = colors.text,
                            style = MaterialTheme.typography.titleMedium,
                            modifier = Modifier.weight(1f),
                        )
                        IconButton(onClick = onDismiss) {
                            Icon(
                                imageVector = Icons.Outlined.Close,
                                contentDescription = skeinString(SkeinStr.common_close),
                                tint = colors.textMuted,
                            )
                        }
                    }

                    // Mode selector: Local / SSH
                    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Text(
                            text = skeinString(SkeinStr.hosts_manual_mode_label),
                            color = colors.text,
                            style = MaterialTheme.typography.labelMedium,
                            fontWeight = FontWeight.SemiBold,
                        )
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(Space2),
                        ) {
                            listOf(
                                ProtocolConstants.TRANSPORT_LOCAL to SkeinStr.transport_local,
                                ProtocolConstants.TRANSPORT_SSH to SkeinStr.transport_ssh,
                            ).forEach { (candidateMode, labelKey) ->
                                val selected = mode == candidateMode
                                Surface(
                                    onClick = { mode = candidateMode },
                                    modifier = Modifier
                                        .weight(1f)
                                        .defaultMinSize(minHeight = 44.dp),
                                    shape = RoundedCornerShape(RadiusLG),
                                    color = if (selected) tokens.menuSelectedBg else colors.surfaceInset,
                                    border = BorderStroke(
                                        width = if (selected) 1.5.dp else 1.dp,
                                        color = if (selected) tokens.activeBorder else tokens.hairlineBorder,
                                    ),
                                ) {
                                    Box(
                                        modifier = Modifier.padding(horizontal = Space3, vertical = Space2),
                                        contentAlignment = Alignment.Center,
                                    ) {
                                        Text(
                                            text = skeinString(labelKey),
                                            color = if (selected) colors.accent else colors.text,
                                            style = MaterialTheme.typography.labelMedium,
                                            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                                        )
                                    }
                                }
                            }
                        }
                    }

                    OutlinedTextField(
                        value = name,
                        onValueChange = { name = it },
                        modifier = Modifier.fillMaxWidth(),
                        singleLine = true,
                        label = { Text(skeinString(SkeinStr.hosts_manual_name_label)) },
                        textStyle = MaterialTheme.typography.bodyMedium.copy(color = colors.text),
                        shape = RoundedCornerShape(RadiusLG),
                        colors = OutlinedTextFieldDefaults.colors(
                            focusedBorderColor = tokens.activeBorder,
                            unfocusedBorderColor = colors.borderControl,
                            focusedContainerColor = colors.surfaceInset,
                            unfocusedContainerColor = colors.surfaceInset,
                        ),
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
                        shape = RoundedCornerShape(RadiusLG),
                        colors = OutlinedTextFieldDefaults.colors(
                            focusedBorderColor = tokens.activeBorder,
                            unfocusedBorderColor = colors.borderControl,
                            focusedContainerColor = colors.surfaceInset,
                            unfocusedContainerColor = colors.surfaceInset,
                        ),
                    )

                    OutlinedTextField(
                        value = token,
                        onValueChange = { token = it },
                        modifier = Modifier.fillMaxWidth(),
                        singleLine = true,
                        label = { Text(skeinString(SkeinStr.hosts_manual_token_label)) },
                        textStyle = SkeinTypographyTokens.monoMedium.copy(color = colors.text),
                        shape = RoundedCornerShape(RadiusLG),
                        colors = OutlinedTextFieldDefaults.colors(
                            focusedBorderColor = tokens.activeBorder,
                            unfocusedBorderColor = colors.borderControl,
                            focusedContainerColor = colors.surfaceInset,
                            unfocusedContainerColor = colors.surfaceInset,
                        ),
                    )

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(Space2),
                    ) {
                        OutlinedButton(
                            onClick = onDismiss,
                            modifier = Modifier
                                .weight(1f)
                                .defaultMinSize(minHeight = 48.dp),
                            shape = RoundedCornerShape(RadiusLG),
                            border = BorderStroke(1.dp, colors.borderControl),
                            colors = skeinOutlinedButtonColors(contentColor = colors.text),
                        ) {
                            Text(text = skeinString(SkeinStr.common_cancel))
                        }
                        Button(
                            onClick = { onSubmit(name, mode, address, token) },
                            enabled = address.isNotBlank(),
                            modifier = Modifier
                                .weight(1f)
                                .defaultMinSize(minHeight = 48.dp),
                            shape = RoundedCornerShape(RadiusLG),
                            colors = skeinPrimaryButtonColors(),
                        ) {
                            Text(
                                text = skeinString(SkeinStr.hosts_manual_submit),
                                fontWeight = FontWeight.SemiBold,
                            )
                        }
                    }
                }
            }
        }
    }
}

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

    val bundleJson = remember(bundle) {
        ProtocolJson.encodeToString(PairingBundle.serializer(), bundle)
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
                .clickable(onClick = onDismiss)
                .padding(Space4),
            contentAlignment = Alignment.Center,
        ) {
            Surface(
                modifier = Modifier
                    .widthIn(max = 480.dp)
                    .fillMaxWidth()
                    .clickable(enabled = false, onClick = {}),
                shape = RoundedCornerShape(RadiusCard),
                color = tokens.popoverBg,
                border = BorderStroke(1.dp, tokens.hairlineBorder),
                shadowElevation = 8.dp,
            ) {
                Column(
                    modifier = Modifier
                        .verticalScroll(rememberScrollState())
                        .padding(Space4),
                    verticalArrangement = Arrangement.spacedBy(Space3),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(Space2),
                    ) {
                        Column(modifier = Modifier.weight(1f)) {
                            Text(
                                text = skeinString(SkeinStr.hosts_invite_title),
                                color = colors.text,
                                style = MaterialTheme.typography.titleMedium,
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
                        IconButton(onClick = onDismiss) {
                            Icon(
                                imageVector = Icons.Outlined.Close,
                                contentDescription = skeinString(SkeinStr.common_close),
                                tint = colors.textMuted,
                            )
                        }
                    }

                    // Offline high-contrast ZXing QR box (4-module quiet zone)
                    SkeinQrCodeBox(
                        payload = bundleJson,
                        modifier = Modifier.size(220.dp),
                    )

                    // One-Time Short Code + Copy + 5-min countdown
                    Surface(
                        modifier = Modifier.fillMaxWidth(),
                        shape = RoundedCornerShape(RadiusLG),
                        color = colors.surfaceInset,
                        border = BorderStroke(1.dp, tokens.hairlineBorder),
                    ) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = Space3, vertical = Space2),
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
                            IconButton(
                                onClick = {
                                    clipboard.copyText("skein-code", bundle.oneTimeCode)
                                    copiedCode = true
                                },
                            ) {
                                Icon(
                                    imageVector = if (copiedCode) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                                    contentDescription = skeinString(
                                        if (copiedCode) SkeinStr.common_copied else SkeinStr.common_copy,
                                    ),
                                    tint = if (copiedCode) tokens.statusDone else colors.accent,
                                    modifier = Modifier.size(18.dp),
                                )
                            }
                        }
                    }

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(Space2),
                    ) {
                        OutlinedButton(
                            onClick = {
                                clipboard.copyText("skein-pairing-bundle", bundleJson)
                                copiedJson = true
                            },
                            modifier = Modifier
                                .weight(1f)
                                .defaultMinSize(minHeight = 48.dp),
                            shape = RoundedCornerShape(RadiusLG),
                            border = BorderStroke(1.dp, colors.borderControl),
                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 10.dp),
                            colors = skeinOutlinedButtonColors(
                                contentColor = if (copiedJson) tokens.statusDone else colors.text,
                            ),
                        ) {
                            Icon(
                                imageVector = if (copiedJson) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                                contentDescription = null,
                                modifier = Modifier.size(15.dp),
                            )
                            Spacer(modifier = Modifier.size(4.dp))
                            Text(
                                text = skeinString(
                                    if (copiedJson) SkeinStr.common_copied else SkeinStr.hosts_invite_copy_json,
                                ),
                                style = MaterialTheme.typography.labelMedium,
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }

                        Button(
                            onClick = onRegenerate,
                            modifier = Modifier
                                .weight(1f)
                                .defaultMinSize(minHeight = 48.dp),
                            shape = RoundedCornerShape(RadiusLG),
                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 10.dp),
                            colors = skeinPrimaryButtonColors(),
                        ) {
                            Icon(
                                imageVector = Icons.Outlined.Refresh,
                                contentDescription = null,
                                modifier = Modifier.size(15.dp),
                            )
                            Spacer(modifier = Modifier.size(4.dp))
                            Text(
                                text = skeinString(SkeinStr.hosts_invite_regenerate),
                                style = MaterialTheme.typography.labelMedium,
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
    SkeinThemeProvider(themeId = SkeinThemeId.T3_DARK) {
        HostsScreen(
            uiState = SkeinUiState(hosts = state.snapshot.hosts),
            actions = SkeinUiActions(),
        )
    }
}

@Preview
@Composable
private fun HostsScreenEmptyPreview() {
    SkeinThemeProvider(themeId = SkeinThemeId.T3_LIGHT) {
        HostsScreen(
            uiState = SkeinUiState(hosts = emptyList()),
            actions = SkeinUiActions(),
        )
    }
}
