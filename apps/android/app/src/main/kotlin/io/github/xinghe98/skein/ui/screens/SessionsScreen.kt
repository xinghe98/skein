package io.github.xinghe98.skein.ui.screens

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
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.R
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.state.SessionFilter
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.DiffStatsText
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinTopBar
import io.github.xinghe98.skein.ui.components.stripMarkdownForPreview
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens

@Composable
fun SessionsScreen(
    sessions: List<Session>,
    digests: Map<String, SessionDigest>,
    hosts: List<HostState>,
    activeFilter: SessionFilter,
    onSelectFilter: (SessionFilter) -> Unit,
    onOpenSession: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val hostNames = hosts.associate { it.host.id to it.host.name }

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(colors.background),
    ) {
        SkeinTopBar(
            title = stringResource(R.string.sessions_title),
            actions = {
                SkeinPill(
                    label = "${sessions.size}",
                    accentColor = colors.accent,
                    monospace = true,
                )
            },
        )

        Row(
            modifier = Modifier
                .fillMaxWidth()
                .horizontalScroll(rememberScrollState())
                .padding(horizontal = 16.dp, vertical = 6.dp),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            SessionFilterChip(
                label = stringResource(R.string.sessions_filter_all),
                selected = activeFilter == SessionFilter.ALL,
                onClick = { onSelectFilter(SessionFilter.ALL) },
            )
            SessionFilterChip(
                label = stringResource(R.string.sessions_filter_needs_approval),
                selected = activeFilter == SessionFilter.NEEDS_APPROVAL,
                onClick = { onSelectFilter(SessionFilter.NEEDS_APPROVAL) },
            )
            SessionFilterChip(
                label = stringResource(R.string.sessions_filter_running),
                selected = activeFilter == SessionFilter.RUNNING,
                onClick = { onSelectFilter(SessionFilter.RUNNING) },
            )
            SessionFilterChip(
                label = stringResource(R.string.sessions_filter_idle),
                selected = activeFilter == SessionFilter.IDLE,
                onClick = { onSelectFilter(SessionFilter.IDLE) },
            )
        }

        if (sessions.isEmpty()) {
            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(20.dp),
                contentAlignment = Alignment.Center,
            ) {
                SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                    Text(
                        text = stringResource(R.string.sessions_empty),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodyMedium,
                    )
                }
            }
        } else {
            LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(horizontal = 16.dp, vertical = 6.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                items(sessions, key = { it.id }) { session ->
                    SessionDigestCard(
                        session = session,
                        digest = digests[session.id],
                        hostLabel = hostNames[session.hostId] ?: session.hostId,
                        onClick = { onOpenSession(session.id) },
                    )
                }
            }
        }
    }
}

@Composable
private fun SessionFilterChip(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    Surface(
        onClick = onClick,
        modifier = Modifier.defaultMinSize(minWidth = 56.dp, minHeight = 44.dp),
        shape = RoundedCornerShape(8.dp),
        color = if (selected) lerp(colors.surface, colors.accent, 0.14f) else colors.surface,
        border = BorderStroke(1.dp, if (selected) colors.accent else colors.borderControl),
    ) {
        Box(
            modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = label,
                color = if (selected) colors.accent else colors.textMuted,
                style = MaterialTheme.typography.labelMedium,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                maxLines = 1,
                softWrap = false,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun SessionDigestCard(
    session: Session,
    digest: SessionDigest?,
    hostLabel: String,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val statusColor = when (session.status) {
        ProtocolConstants.SESSION_WAITING_APPROVAL -> colors.badgeWarning
        ProtocolConstants.SESSION_RUNNING -> colors.badgeSuccess
        ProtocolConstants.SESSION_ERROR -> colors.badgeDeletion
        else -> colors.textMuted
    }
    val statusText = when (session.status) {
        ProtocolConstants.SESSION_WAITING_APPROVAL -> stringResource(R.string.status_waiting_approval)
        ProtocolConstants.SESSION_RUNNING -> stringResource(R.string.status_running)
        ProtocolConstants.SESSION_ERROR -> stringResource(R.string.status_error)
        ProtocolConstants.SESSION_STOPPED -> stringResource(R.string.status_stopped)
        else -> stringResource(R.string.status_idle)
    }

    SkeinOutlinedCard(
        modifier = Modifier.fillMaxWidth(),
        borderColor = if (session.unreadApprovals > 0) colors.badgeWarning.copy(alpha = 0.65f) else colors.borderSubtle,
        onClick = onClick,
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    text = session.title.ifBlank { session.id },
                    color = colors.text,
                    style = MaterialTheme.typography.titleMedium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                SkeinPill(label = statusText, accentColor = statusColor)
            }

            val metaParts = listOf(hostLabel, session.harness, session.worktreeId)
                .filter { it.isNotBlank() }
                .joinToString(" · ")
            if (metaParts.isNotBlank()) {
                Text(
                    text = metaParts,
                    color = colors.textMuted,
                    style = SkeinTypographyTokens.monoSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }

        val activeTool = digest?.activeTool.orEmpty()
        if (activeTool.isNotBlank()) {
            SkeinPill(
                label = stringResource(R.string.sessions_active_tool, activeTool),
                accentColor = colors.statusInfo,
                monospace = true,
            )
        }

        val rawSummary = digest?.summary.orEmpty()
        val summary = remember(rawSummary) { stripMarkdownForPreview(rawSummary) }
        if (summary.isNotBlank()) {
            Text(
                text = summary,
                color = colors.textMuted,
                style = MaterialTheme.typography.bodySmall,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            DiffStatsText(
                additions = digest?.additions ?: session.additions,
                deletions = digest?.deletions ?: session.deletions,
                modifier = Modifier.weight(1f),
            )
            if (session.unreadApprovals > 0) {
                SkeinPill(
                    label = stringResource(R.string.sessions_unread_approvals, session.unreadApprovals),
                    accentColor = colors.badgeWarning,
                    monospace = true,
                )
            }
        }
    }
}

@Preview(showBackground = true)
@Composable
private fun SessionsScreenPreview() {
    val state = remember { DemoPreviewBridgeClient().state }.collectAsState().value
    val snap = state.snapshot
    SkeinThemeProvider(themeId = SkeinThemeId.EVERFOREST) {
        SessionsScreen(
            sessions = snap.sessions.values.toList(),
            digests = state.digests,
            hosts = snap.hosts,
            activeFilter = SessionFilter.ALL,
            onSelectFilter = {},
            onOpenSession = {},
        )
    }
}
