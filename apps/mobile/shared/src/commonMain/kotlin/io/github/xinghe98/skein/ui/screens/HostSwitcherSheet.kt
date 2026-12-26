package io.github.xinghe98.skein.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.QrCodeScanner
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.i18n.SkeinErrorLocalizer
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.resolve
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.HostSwitcherSummary
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.SidebarHostScopeEntry
import io.github.xinghe98.skein.ui.components.SkeinCompactSurface
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinSegmentedGroup
import io.github.xinghe98.skein.ui.components.SkeinSegmentedRow
import io.github.xinghe98.skein.ui.components.SkeinTonalCircleButton
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.theme.BraidedThinkingIndicator
import io.github.xinghe98.skein.ui.theme.SkeinTheme

@Composable
internal fun localizedHostDisplayName(
    isLocal: Boolean,
    name: String,
    hostId: String,
): String {
    val trimmed = name.trim()
    val isGenericLocalName = trimmed.isEmpty() ||
        trimmed.equals("local", ignoreCase = true) ||
        trimmed.equals("localhost", ignoreCase = true) ||
        trimmed == "host-local" ||
        trimmed == hostId.trim()
    return if (isLocal && isGenericLocalName) {
        skeinString(SkeinStr.sidebar_host_local)
    } else {
        trimmed.ifEmpty { hostId.trim() }
    }
}

@Composable
internal fun localizedHostScopeName(entry: SidebarHostScopeEntry): String =
    localizedHostDisplayName(
        isLocal = entry.isLocal,
        name = entry.name,
        hostId = entry.hostId,
    )

@Composable
internal fun localizedTransportLabel(mode: String): String = when (mode.trim().lowercase()) {
    ProtocolConstants.TRANSPORT_LOCAL -> skeinString(SkeinStr.transport_local)
    ProtocolConstants.TRANSPORT_SSH -> skeinString(SkeinStr.transport_ssh)
    ProtocolConstants.TRANSPORT_WSS -> skeinString(SkeinStr.transport_wss)
    ProtocolConstants.TRANSPORT_RELAY -> skeinString(SkeinStr.transport_relay)
    else -> mode.trim()
}

/**
 * Top-level Host Switcher & Connection Status bottom sheet for Sessions.
 *
 * Presents all paired hosts in a native [ModalBottomSheet] with scope switching (in multi-host
 * mode), live connection/sync status, inline reconnect, and quick navigation to Pairing or the
 * full Hosts management tab—keeping the Sessions list behind it free of layout shifts.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun HostSwitcherSheet(
    hostScopeEntries: List<SidebarHostScopeEntry>,
    hostStateById: Map<String, HostState>,
    summary: HostSwitcherSummary,
    effectiveHostFilter: String,
    isMultiHost: Boolean,
    onSelectHostFilter: (String) -> Unit,
    onReconnectHost: (String) -> Unit,
    onOpenPairing: () -> Unit,
    onManageHosts: () -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val totalProjects = remember(hostScopeEntries) { hostScopeEntries.sumOf { it.projectCount } }
    val totalSessions = remember(hostScopeEntries) { hostScopeEntries.sumOf { it.sessionCount } }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 16.dp, topEnd = 16.dp),
        containerColor = SkeinTheme.paneCanvas,
        contentColor = colors.text,
        scrimColor = tokens.backdropScrim,
        dragHandle = { BottomSheetDefaults.DragHandle(color = tokens.hairlineBorder) },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .padding(horizontal = 16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            // 1. Header row: Title + compact {live}/{total} status pill + close button
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    text = skeinString(SkeinStr.hosts_title),
                    color = colors.text,
                    style = MaterialTheme.typography.titleLarge,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                if (summary.totalCount > 0) {
                    val countAccent = when {
                        summary.activeConnecting -> tokens.statusApproval
                        summary.liveCount > 0 -> tokens.statusDone
                        else -> colors.textMuted
                    }
                    SkeinPill(
                        label = "${summary.liveCount}/${summary.totalCount}",
                        accentColor = countAccent,
                        monospace = true,
                    )
                }
                Spacer(modifier = Modifier.weight(1f))
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.Close,
                    contentDescription = skeinString(SkeinStr.common_close),
                    onClick = onDismiss,
                    size = 32.dp,
                    iconSize = 16.dp,
                )
            }

            // 2. Scrollable host scope & connection list
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(max = 420.dp)
                    .verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                if (isMultiHost) {
                    val allSelected = effectiveHostFilter.isEmpty()
                    Text(
                        text = skeinString(SkeinStr.sidebar_host_scope_label),
                        style = MaterialTheme.typography.labelSmall,
                        color = colors.textMuted,
                        fontWeight = FontWeight.SemiBold,
                        modifier = Modifier.padding(start = 4.dp),
                    )
                    SkeinSegmentedGroup(
                        count = 1,
                        horizontalPadding = 0.dp,
                    ) { _, shape ->
                        SkeinSegmentedRow(
                            shape = shape,
                            modifier = Modifier.defaultMinSize(minHeight = 52.dp),
                            selected = allSelected,
                            containerColor = SkeinTheme.cardBg,
                            selectedContainerColor = tokens.menuSelectedBg,
                            contentPadding = PaddingValues(horizontal = 14.dp, vertical = 10.dp),
                            onClick = {
                                onSelectHostFilter("")
                                onDismiss()
                            },
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                Box(
                                    modifier = Modifier.width(16.dp),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Icon(
                                        imageVector = Icons.Outlined.Dns,
                                        contentDescription = null,
                                        tint = if (allSelected) colors.activeControlTint else colors.textMuted,
                                        modifier = Modifier.size(16.dp),
                                    )
                                }
                                Column(
                                    modifier = Modifier.weight(1f),
                                    verticalArrangement = Arrangement.spacedBy(2.dp),
                                ) {
                                    Text(
                                        text = skeinString(SkeinStr.sidebar_host_scope_all),
                                        style = MaterialTheme.typography.titleSmall.copy(fontSize = 13.5.sp),
                                        fontWeight = if (allSelected) FontWeight.SemiBold else FontWeight.Medium,
                                        color = if (allSelected) colors.activeControlTint else colors.text,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                    Text(
                                        text = skeinString(
                                            SkeinStr.sidebar_host_counts_summary,
                                            totalProjects,
                                            totalSessions,
                                        ),
                                        style = MaterialTheme.typography.bodySmall.copy(fontSize = 11.5.sp),
                                        color = colors.textMuted,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                                if (allSelected) {
                                    Icon(
                                        imageVector = Icons.Outlined.Check,
                                        contentDescription = null,
                                        tint = colors.activeControlTint,
                                        modifier = Modifier.size(16.dp),
                                    )
                                }
                            }
                        }
                    }
                }

                if (hostScopeEntries.isNotEmpty()) {
                    SkeinSegmentedGroup(
                        count = hostScopeEntries.size,
                        horizontalPadding = 0.dp,
                        dividerStartIndent = 40.dp,
                    ) { index, shape ->
                        val entry = hostScopeEntries[index]
                        val hostState = hostStateById[entry.hostId]
                        val isConnectingOrSyncing = hostState?.isConnectingOrSyncing == true
                        val isConnected = hostState?.let {
                            it.isLive || (it.host.connected && !it.isConnectingOrSyncing)
                        } ?: (entry.connected || entry.isLocal)
                        val isSelected = isMultiHost && effectiveHostFilter == entry.hostId
                        val hostTitle = localizedHostScopeName(entry)
                        val transportLabel = localizedTransportLabel(entry.transport)

                        val rpcError = hostState?.lastError
                        val detailText = if (rpcError != null) {
                            SkeinErrorLocalizer.fromRpcError(rpcError).resolve()
                        } else {
                            val phaseText = if (hostState != null) {
                                val pct = hostState.syncProgressPercent
                                if (hostState.isSyncing && pct != null) {
                                    skeinString(SkeinStr.sync_progress_label, pct)
                                } else {
                                    when (hostState.phase) {
                                        ProtocolConstants.PHASE_LIVE -> skeinString(SkeinStr.phase_live)
                                        ProtocolConstants.PHASE_SYNCING_SEQ -> skeinString(SkeinStr.phase_syncing_seq)
                                        ProtocolConstants.PHASE_CONNECTING_WSS -> skeinString(SkeinStr.phase_connecting_wss)
                                        ProtocolConstants.PHASE_FALLBACK_RELAY -> skeinString(SkeinStr.phase_fallback_relay)
                                        ProtocolConstants.PHASE_CONNECTING_SSH -> skeinString(SkeinStr.phase_connecting_ssh)
                                        ProtocolConstants.PHASE_CONNECTING_LOCAL -> skeinString(SkeinStr.phase_connecting_local)
                                        else -> skeinString(SkeinStr.phase_disconnected)
                                    }
                                }
                            } else if (isConnected) {
                                skeinString(SkeinStr.phase_live)
                            } else {
                                skeinString(SkeinStr.phase_disconnected)
                            }

                            val endpointText = if (!entry.isLocal && hostState != null) {
                                compactHostEndpoint(hostState.host.address).ifBlank {
                                    compactHostEndpoint(hostState.host.relayUrl)
                                }
                            } else {
                                ""
                            }

                            val daemonVersionText = if (
                                hostState != null &&
                                endpointText.isBlank() &&
                                hostState.host.daemonVersion.isNotBlank()
                            ) {
                                "v" + hostState.host.daemonVersion.trim().removePrefix("v")
                            } else {
                                ""
                            }

                            val countsText = if (entry.projectCount == 0 && entry.sessionCount == 0) {
                                skeinString(SkeinStr.sidebar_host_empty_projects)
                            } else {
                                skeinString(
                                    SkeinStr.sidebar_host_counts_summary,
                                    entry.projectCount,
                                    entry.sessionCount,
                                )
                            }

                            buildList {
                                if (phaseText.isNotBlank()) add(phaseText)
                                if (endpointText.isNotBlank()) add(endpointText)
                                if (daemonVersionText.isNotBlank()) add(daemonVersionText)
                                if (countsText.isNotBlank()) add(countsText)
                            }.joinToString(" · ")
                        }

                        val detailColor = when {
                            rpcError != null -> tokens.statusFailed
                            isConnectingOrSyncing -> tokens.statusApproval
                            else -> colors.textMuted
                        }

                        SkeinSegmentedRow(
                            shape = shape,
                            modifier = Modifier.defaultMinSize(minHeight = 56.dp),
                            selected = isSelected,
                            containerColor = SkeinTheme.cardBg,
                            selectedContainerColor = tokens.menuSelectedBg,
                            contentPadding = PaddingValues(horizontal = 14.dp, vertical = 10.dp),
                            onClick = if (isMultiHost) {
                                {
                                    onSelectHostFilter(entry.hostId)
                                    onDismiss()
                                }
                            } else {
                                null
                            },
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                Box(
                                    modifier = Modifier.width(16.dp),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    if (isConnectingOrSyncing) {
                                        BraidedThinkingIndicator(
                                            color = tokens.statusApproval,
                                            modifier = Modifier.size(width = 14.dp, height = 10.dp),
                                        )
                                    } else {
                                        Box(
                                            modifier = Modifier
                                                .size(7.dp)
                                                .clip(CircleShape)
                                                .background(if (isConnected) tokens.statusDone else tokens.statusMuted),
                                        )
                                    }
                                }

                                Column(
                                    modifier = Modifier.weight(1f),
                                    verticalArrangement = Arrangement.spacedBy(2.dp),
                                ) {
                                    Row(
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                                    ) {
                                        Text(
                                            text = hostTitle,
                                            style = MaterialTheme.typography.titleSmall.copy(fontSize = 13.5.sp),
                                            fontWeight = if (isSelected || !isMultiHost) FontWeight.SemiBold else FontWeight.Medium,
                                            color = if (isSelected) colors.activeControlTint else colors.text,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                            modifier = Modifier.weight(1f, fill = false),
                                        )
                                        if (transportLabel.isNotBlank()) {
                                            SkeinPill(
                                                label = transportLabel,
                                                accentColor = colors.textMuted,
                                                monospace = true,
                                            )
                                        }
                                    }
                                    Text(
                                        text = detailText,
                                        style = MaterialTheme.typography.bodySmall.copy(fontSize = 11.5.sp),
                                        color = detailColor,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }

                                if (!isConnected &&
                                    !isConnectingOrSyncing &&
                                    hostState != null &&
                                    hostState.host.id.isNotBlank()
                                ) {
                                    SkeinCompactSurface(
                                        onClick = { onReconnectHost(hostState.host.id) },
                                        shape = RoundedCornerShape(6.dp),
                                        color = tokens.secondaryBtnBg,
                                        contentColor = colors.activeControlTint,
                                        pressedScale = 0.96f,
                                    ) {
                                        Text(
                                            text = skeinString(SkeinStr.hosts_reconnect),
                                            style = MaterialTheme.typography.labelMedium.copy(fontSize = 11.5.sp),
                                            fontWeight = FontWeight.SemiBold,
                                            maxLines = 1,
                                            softWrap = false,
                                            modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp),
                                        )
                                    }
                                }

                                if (isSelected) {
                                    Icon(
                                        imageVector = Icons.Outlined.Check,
                                        contentDescription = null,
                                        tint = colors.activeControlTint,
                                        modifier = Modifier.size(16.dp),
                                    )
                                }
                            }
                        }
                    }
                }
            }

            // 3. Bottom thumb-friendly action bar: Manage hosts + Pair host
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Button(
                    onClick = {
                        onDismiss()
                        onManageHosts()
                    },
                    shape = RoundedCornerShape(10.dp),
                    colors = ButtonDefaults.buttonColors(
                        containerColor = tokens.secondaryBtnBg,
                        contentColor = colors.text,
                    ),
                    elevation = ButtonDefaults.buttonElevation(
                        defaultElevation = 0.dp,
                        pressedElevation = 0.dp,
                    ),
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 10.dp),
                    modifier = Modifier
                        .weight(1f)
                        .defaultMinSize(minHeight = 44.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Dns,
                        contentDescription = null,
                        modifier = Modifier.size(16.dp),
                    )
                    Spacer(modifier = Modifier.width(6.dp))
                    Text(
                        text = skeinString(SkeinStr.sidebar_host_details_manage),
                        style = MaterialTheme.typography.labelLarge.copy(fontSize = 12.5.sp),
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }

                Button(
                    onClick = {
                        onDismiss()
                        onOpenPairing()
                    },
                    shape = RoundedCornerShape(10.dp),
                    colors = skeinPrimaryButtonColors(),
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 10.dp),
                    modifier = Modifier
                        .weight(1f)
                        .defaultMinSize(minHeight = 44.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.QrCodeScanner,
                        contentDescription = null,
                        modifier = Modifier.size(16.dp),
                    )
                    Spacer(modifier = Modifier.width(6.dp))
                    Text(
                        text = skeinString(SkeinStr.hosts_pair_action),
                        style = MaterialTheme.typography.labelLarge.copy(fontSize = 12.5.sp),
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }

            Spacer(modifier = Modifier.height(6.dp))
        }
    }
}
