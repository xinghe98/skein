package io.github.xinghe98.skein.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.DeleteOutline
import androidx.compose.material.icons.outlined.Link
import androidx.compose.material.icons.outlined.LinkOff
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.R
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.i18n.SkeinErrorLocalizer
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.ConnectionPhaseBadge
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.TransportPill
import io.github.xinghe98.skein.ui.components.ZeroTelemetryPill
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider

@Composable
fun HostsScreen(
    hosts: List<HostState>,
    onOpenPairing: () -> Unit,
    onConnectHost: (String) -> Unit,
    onDisconnectHost: (String) -> Unit,
    onRemoveHost: (String) -> Unit,
    onEnableDemoPreview: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(colors.background),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(colors.headerBg)
                .padding(horizontal = 16.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    text = stringResource(R.string.hosts_title),
                    color = colors.text,
                    fontSize = 18.sp,
                    fontWeight = FontWeight.SemiBold,
                )
                ZeroTelemetryPill()
            }

            Button(
                onClick = onOpenPairing,
                shape = RoundedCornerShape(8.dp),
                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                colors = ButtonDefaults.buttonColors(
                    containerColor = colors.accent,
                    contentColor = colors.accentText,
                ),
            ) {
                Icon(
                    imageVector = Icons.Outlined.Add,
                    contentDescription = null,
                    modifier = Modifier.size(16.dp),
                )
                Spacer(modifier = Modifier.size(4.dp))
                Text(
                    text = stringResource(R.string.hosts_pair_action),
                    fontSize = 13.sp,
                    fontWeight = FontWeight.Medium,
                )
            }
        }

        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(1.dp)
                .background(colors.border),
        )

        if (hosts.isEmpty()) {
            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(20.dp),
                contentAlignment = Alignment.Center,
            ) {
                SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                    Text(
                        text = stringResource(R.string.hosts_empty_title),
                        color = colors.text,
                        fontSize = 16.sp,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Text(
                        text = stringResource(R.string.hosts_empty_body),
                        color = colors.textMuted,
                        fontSize = 13.sp,
                        lineHeight = 19.sp,
                    )
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Button(
                            onClick = onOpenPairing,
                            shape = RoundedCornerShape(8.dp),
                            colors = ButtonDefaults.buttonColors(
                                containerColor = colors.accent,
                                contentColor = colors.accentText,
                            ),
                        ) {
                            Text(text = stringResource(R.string.hosts_pair_action))
                        }
                        OutlinedButton(
                            onClick = onEnableDemoPreview,
                            shape = RoundedCornerShape(8.dp),
                            border = BorderStroke(1.dp, colors.border),
                        ) {
                            Text(
                                text = stringResource(R.string.hosts_demo_preview),
                                color = colors.text,
                            )
                        }
                    }
                }
            }
        } else {
            LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(16.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                items(hosts, key = { it.host.id }) { hostState ->
                    HostCard(
                        hostState = hostState,
                        onConnect = { onConnectHost(hostState.host.id) },
                        onDisconnect = { onDisconnectHost(hostState.host.id) },
                        onRemove = { onRemoveHost(hostState.host.id) },
                    )
                }
            }
        }
    }
}

@Composable
private fun HostCard(
    hostState: HostState,
    onConnect: () -> Unit,
    onDisconnect: () -> Unit,
    onRemove: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val context = LocalContext.current
    val host = hostState.host
    val isConnected = hostState.isLive || host.connected
    val statusDotColor = when {
        hostState.isSyncing -> colors.badgeWarning
        isConnected -> colors.badgeSuccess
        hostState.lastError != null -> colors.badgeDeletion
        else -> colors.textMuted
    }

    SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                modifier = Modifier.weight(1f),
            ) {
                Box(
                    modifier = Modifier
                        .size(9.dp)
                        .clip(CircleShape)
                        .background(statusDotColor),
                )
                Text(
                    text = host.name.ifBlank { host.id },
                    color = colors.text,
                    fontSize = 15.sp,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            ConnectionPhaseBadge(phase = hostState.phase)
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            TransportPill(mode = hostState.effectiveMode)
            if (host.relayRouteId.isNotBlank() && hostState.effectiveMode != ProtocolConstants.TRANSPORT_RELAY) {
                SkeinPill(
                    label = stringResource(R.string.hosts_relay_ready),
                    accentColor = colors.statusRelay,
                )
            }
        }

        if (host.address.isNotBlank()) {
            Text(
                text = host.address,
                color = colors.textMuted,
                fontFamily = FontFamily.Monospace,
                fontSize = 12.sp,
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
                text = stringResource(R.string.hosts_fingerprint_label, shortFp),
                color = colors.textMuted,
                fontFamily = FontFamily.Monospace,
                fontSize = 11.sp,
            )
        }

        if (hostState.isSyncing) {
            val progress = if (hostState.syncTargetSeq > 0L) {
                (hostState.syncLocalSeq.toFloat() / hostState.syncTargetSeq.toFloat()).coerceIn(0f, 1f)
            } else {
                0f
            }
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Text(
                    text = stringResource(
                        R.string.sync_progress_label,
                        hostState.syncLocalSeq,
                        hostState.syncTargetSeq,
                    ),
                    color = colors.badgeWarning,
                    fontFamily = FontFamily.Monospace,
                    fontSize = 11.sp,
                )
                if (hostState.syncTargetSeq > 0L) {
                    LinearProgressIndicator(
                        progress = { progress },
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(4.dp),
                        color = colors.badgeWarning,
                        trackColor = colors.border,
                    )
                } else {
                    LinearProgressIndicator(
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(4.dp),
                        color = colors.badgeWarning,
                        trackColor = colors.border,
                    )
                }
            }
        }

        hostState.lastError?.let { rpcErr ->
            Text(
                text = SkeinErrorLocalizer.fromRpcError(rpcErr).resolve(context),
                color = colors.badgeDeletion,
                fontSize = 12.sp,
            )
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                if (isConnected) {
                    OutlinedButton(
                        onClick = onDisconnect,
                        shape = RoundedCornerShape(8.dp),
                        border = BorderStroke(1.dp, colors.border),
                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.LinkOff,
                            contentDescription = null,
                            tint = colors.text,
                            modifier = Modifier.size(15.dp),
                        )
                        Spacer(modifier = Modifier.size(5.dp))
                        Text(
                            text = stringResource(R.string.hosts_disconnect),
                            color = colors.text,
                            fontSize = 12.sp,
                        )
                    }
                    OutlinedButton(
                        onClick = onConnect,
                        shape = RoundedCornerShape(8.dp),
                        border = BorderStroke(1.dp, colors.border),
                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.Refresh,
                            contentDescription = null,
                            tint = colors.accent,
                            modifier = Modifier.size(15.dp),
                        )
                        Spacer(modifier = Modifier.size(5.dp))
                        Text(
                            text = stringResource(R.string.hosts_reconnect),
                            color = colors.accent,
                            fontSize = 12.sp,
                        )
                    }
                } else {
                    Button(
                        onClick = onConnect,
                        shape = RoundedCornerShape(8.dp),
                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                        colors = ButtonDefaults.buttonColors(
                            containerColor = colors.accent,
                            contentColor = colors.accentText,
                        ),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.Link,
                            contentDescription = null,
                            modifier = Modifier.size(15.dp),
                        )
                        Spacer(modifier = Modifier.size(5.dp))
                        Text(
                            text = stringResource(R.string.hosts_connect),
                            fontSize = 12.sp,
                        )
                    }
                }
            }

            IconButton(onClick = onRemove) {
                Icon(
                    imageVector = Icons.Outlined.DeleteOutline,
                    contentDescription = stringResource(R.string.hosts_delete_cd, host.name),
                    tint = colors.textMuted,
                    modifier = Modifier.size(20.dp),
                )
            }
        }
    }
}

@Preview(showBackground = true)
@Composable
private fun HostsScreenPreview() {
    val demo = DemoPreviewBridgeClient()
    SkeinThemeProvider(themeId = SkeinThemeId.T3_DARK) {
        HostsScreen(
            hosts = demo.state.value.snapshot.hosts,
            onOpenPairing = {},
            onConnectHost = {},
            onDisconnectHost = {},
            onRemoveHost = {},
            onEnableDemoPreview = {},
        )
    }
}

@Preview(showBackground = true)
@Composable
private fun HostsScreenEmptyPreview() {
    SkeinThemeProvider(themeId = SkeinThemeId.T3_LIGHT) {
        HostsScreen(
            hosts = emptyList(),
            onOpenPairing = {},
            onConnectHost = {},
            onDisconnectHost = {},
            onRemoveHost = {},
            onEnableDemoPreview = {},
        )
    }
}
