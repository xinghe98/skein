package io.github.xinghe98.skein.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowRight
import androidx.compose.material.icons.outlined.LockClock
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import org.jetbrains.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.RiskBoundaryBadge
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinTopBar
import io.github.xinghe98.skein.ui.components.skeinOutlinedButtonColors
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.theme.RadiusLG
import io.github.xinghe98.skein.ui.theme.RadiusMD
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.Space4

@Composable
fun ApprovalsScreen(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val sessionsById = remember(uiState.sessions) { uiState.sessions.associateBy { it.id } }
    val projectsById = remember(uiState.projects) { uiState.projects.associateBy { it.id } }

    val syncingHost = uiState.syncingHosts.firstOrNull()
    val syncProgress: Float? = syncingHost?.takeIf { it.syncTargetSeq > 0L }?.let {
        (it.syncLocalSeq.toFloat() / it.syncTargetSeq.toFloat()).coerceIn(0f, 1f)
    }

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(colors.background),
    ) {
        SkeinTopBar(
            title = skeinString(SkeinStr.approvals_title),
            actions = {
                SkeinPill(
                    label = "${uiState.approvals.size}",
                    accentColor = if (uiState.approvals.isNotEmpty()) tokens.statusApproval else tokens.statusDone,
                    monospace = true,
                )
            },
        )

        if (uiState.isAnyHostSyncing) {
            Surface(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = Space4, vertical = 10.dp),
                shape = RoundedCornerShape(10.dp),
                color = lerp(colors.surfaceInset, tokens.statusApproval, 0.12f),
                border = BorderStroke(1.dp, tokens.statusApproval),
            ) {
                Column(
                    modifier = Modifier.padding(Space3),
                    verticalArrangement = Arrangement.spacedBy(Space2),
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(Space2),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.LockClock,
                            contentDescription = null,
                            tint = tokens.statusApproval,
                            modifier = Modifier.size(18.dp),
                        )
                        Text(
                            text = skeinString(SkeinStr.approvals_syncing_lockout, uiState.syncProgressLabelArg),
                            color = tokens.statusApproval,
                            style = MaterialTheme.typography.bodySmall,
                            fontWeight = FontWeight.Medium,
                            modifier = Modifier.weight(1f),
                        )
                    }
                    if (syncProgress != null) {
                        LinearProgressIndicator(
                            progress = { syncProgress },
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
        }

        if (uiState.approvals.isEmpty()) {
            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(20.dp),
                contentAlignment = Alignment.Center,
            ) {
                SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                    Text(
                        text = skeinString(SkeinStr.approvals_empty_title),
                        color = colors.text,
                        style = MaterialTheme.typography.titleMedium,
                    )
                    Text(
                        text = skeinString(SkeinStr.approvals_empty_body),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
            }
        } else {
            LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(Space4),
                verticalArrangement = Arrangement.spacedBy(Space3),
            ) {
                items(uiState.approvals, key = { it.approvalId }) { req ->
                    val session = sessionsById[req.sessionId]
                    val sessionTitle = session?.title?.ifBlank { req.sessionId } ?: req.sessionId
                    val workspaceRoot = uiState.worktreeForSession(req.sessionId)?.path.orEmpty()
                        .ifBlank { session?.projectId?.let { projectsById[it]?.rootPath }.orEmpty() }
                    val boundary = actions.classifyApprovalBoundary(req, workspaceRoot)

                    ApprovalQueueCard(
                        approval = req,
                        boundary = boundary,
                        sessionTitle = sessionTitle,
                        lockedForSync = uiState.isAnyHostSyncing,
                        onOpenThread = { actions.onOpenThread(req.sessionId) },
                        onRespond = { decision -> actions.onRespondApproval(req, decision) },
                    )
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ApprovalQueueCard(
    approval: ApprovalRequest,
    boundary: String,
    sessionTitle: String,
    lockedForSync: Boolean,
    onOpenThread: () -> Unit,
    onRespond: (String) -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val haptics = LocalHapticFeedback.current

    val kindLabel = when (approval.kind) {
        ProtocolConstants.APPROVAL_FILE_EDIT -> skeinString(SkeinStr.approvals_kind_file_edit)
        ProtocolConstants.APPROVAL_NETWORK -> skeinString(SkeinStr.approvals_kind_network)
        ProtocolConstants.APPROVAL_MCP -> skeinString(SkeinStr.approvals_kind_mcp)
        else -> skeinString(SkeinStr.approvals_kind_command)
    }
    val reasonDisplay = when (approval.reasonCode.uppercase()) {
        "EXEC_OUTSIDE_SANDBOX" -> skeinString(SkeinStr.approvals_reason_exec_outside_sandbox)
        else -> approval.reasonCode
    }
    val boundaryBorderColor = when (boundary.lowercase()) {
        ProtocolConstants.BOUNDARY_SECRETS,
        ProtocolConstants.BOUNDARY_DESTRUCTIVE_GIT -> tokens.statusFailed.copy(alpha = 0.70f)
        ProtocolConstants.BOUNDARY_WORKSPACE_WRITE -> tokens.statusWorking.copy(alpha = 0.55f)
        else -> tokens.statusApproval.copy(alpha = 0.65f)
    }

    SkeinOutlinedCard(
        modifier = Modifier.fillMaxWidth(),
        borderColor = if (lockedForSync) colors.borderSubtle else boundaryBorderColor,
    ) {
        // Header: 7-Class RiskBoundaryBadge + Kind pill + Clickable Session Jump
        FlowRow(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            RiskBoundaryBadge(boundary = boundary)
            SkeinPill(label = kindLabel, accentColor = colors.textMuted)
            if (approval.autoApproved) {
                SkeinPill(
                    label = skeinString(SkeinStr.approval_auto_approved_badge),
                    accentColor = tokens.statusDone,
                )
            }
        }

        // Clickable session title row jumping into the thread context
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 40.dp)
                .clip(RoundedCornerShape(RadiusMD))
                .clickable(onClick = onOpenThread)
                .padding(vertical = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Text(
                text = sessionTitle,
                color = colors.accent,
                style = MaterialTheme.typography.titleSmall,
                fontWeight = FontWeight.Medium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            Icon(
                imageVector = Icons.AutoMirrored.Outlined.KeyboardArrowRight,
                contentDescription = null,
                tint = colors.accent,
                modifier = Modifier.size(18.dp),
            )
        }

        if (approval.command.isNotBlank()) {
            Surface(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(RadiusLG),
                color = colors.surfaceInset,
                border = BorderStroke(1.dp, colors.borderSubtle),
            ) {
                SelectionContainer {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .horizontalScroll(rememberScrollState())
                            .padding(10.dp),
                    ) {
                        Text(
                            text = approval.command,
                            color = colors.text,
                            style = SkeinTypographyTokens.monoMedium,
                        )
                    }
                }
            }
        }

        val hasMetadata = approval.cwd.isNotBlank() ||
            approval.filePath.isNotBlank() ||
            approval.reasonCode.isNotBlank()
        if (hasMetadata) {
            Column(verticalArrangement = Arrangement.spacedBy(3.dp)) {
                if (approval.cwd.isNotBlank()) {
                    Text(
                        text = skeinString(SkeinStr.approvals_cwd_label, approval.cwd),
                        color = colors.textMuted,
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }

                if (approval.filePath.isNotBlank()) {
                    Text(
                        text = skeinString(SkeinStr.approvals_file_label, approval.filePath),
                        color = colors.textMuted,
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }

                if (approval.reasonCode.isNotBlank()) {
                    Text(
                        text = skeinString(SkeinStr.approvals_reason_label, reasonDisplay),
                        color = colors.textMuted,
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }

        if (approval.patch.isNotBlank()) {
            Surface(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(RadiusLG),
                color = colors.surfaceInset,
                border = BorderStroke(1.dp, colors.borderSubtle),
            ) {
                SelectionContainer {
                    Column(
                        modifier = Modifier
                            .horizontalScroll(rememberScrollState())
                            .padding(10.dp),
                    ) {
                        approval.patch.lines().forEach { line ->
                            val lineColor = when {
                                line.startsWith("+") && !line.startsWith("+++") -> colors.badgeAddition
                                line.startsWith("-") && !line.startsWith("---") -> colors.badgeDeletion
                                line.startsWith("@@") -> colors.statusInfo
                                else -> colors.text
                            }
                            Text(
                                text = line.ifEmpty { " " },
                                color = lineColor,
                                style = SkeinTypographyTokens.monoSmall,
                            )
                        }
                    }
                }
            }
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(Space2),
        ) {
            Button(
                onClick = {
                    haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                    onRespond(ProtocolConstants.DECISION_APPROVE_ONCE)
                },
                enabled = !lockedForSync,
                modifier = Modifier
                    .weight(1f)
                    .defaultMinSize(minHeight = 48.dp),
                shape = RoundedCornerShape(RadiusLG),
                contentPadding = PaddingValues(horizontal = 8.dp, vertical = 10.dp),
                colors = skeinPrimaryButtonColors(
                    containerColor = colors.badgeSuccess,
                    contentColor = colors.accentText,
                ),
            ) {
                Text(
                    text = skeinString(SkeinStr.approvals_approve_once),
                    style = MaterialTheme.typography.labelMedium,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    softWrap = false,
                    overflow = TextOverflow.Ellipsis,
                )
            }

            OutlinedButton(
                onClick = {
                    haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                    onRespond(ProtocolConstants.DECISION_APPROVE_SESSION)
                },
                enabled = !lockedForSync,
                modifier = Modifier
                    .weight(1f)
                    .defaultMinSize(minHeight = 48.dp),
                shape = RoundedCornerShape(RadiusLG),
                contentPadding = PaddingValues(horizontal = 8.dp, vertical = 10.dp),
                border = BorderStroke(
                    1.dp,
                    if (lockedForSync) colors.borderSubtle else colors.borderControl,
                ),
                colors = skeinOutlinedButtonColors(contentColor = colors.text),
            ) {
                Text(
                    text = skeinString(SkeinStr.approvals_approve_session),
                    style = MaterialTheme.typography.labelMedium,
                    maxLines = 1,
                    softWrap = false,
                    overflow = TextOverflow.Ellipsis,
                )
            }

            OutlinedButton(
                onClick = {
                    haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                    onRespond(ProtocolConstants.DECISION_DENY)
                },
                enabled = !lockedForSync,
                modifier = Modifier
                    .weight(1f)
                    .defaultMinSize(minHeight = 48.dp),
                shape = RoundedCornerShape(RadiusLG),
                contentPadding = PaddingValues(horizontal = 8.dp, vertical = 10.dp),
                border = BorderStroke(
                    1.dp,
                    if (lockedForSync) colors.borderSubtle else colors.badgeDeletion.copy(alpha = 0.7f),
                ),
                colors = skeinOutlinedButtonColors(contentColor = colors.badgeDeletion),
            ) {
                Text(
                    text = skeinString(SkeinStr.approvals_deny),
                    style = MaterialTheme.typography.labelMedium,
                    maxLines = 1,
                    softWrap = false,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

@Preview
@Composable
private fun ApprovalsScreenPreview() {
    val state = remember { DemoPreviewBridgeClient().state }.collectAsState().value
    val snap = state.snapshot
    SkeinThemeProvider(themeId = SkeinThemeId.GRUVBOX) {
        ApprovalsScreen(
            uiState = SkeinUiState(
                hosts = snap.hosts,
                projects = snap.projects,
                sessions = snap.sessions.values.toList(),
                approvals = snap.allApprovals(),
            ),
            actions = SkeinUiActions(),
        )
    }
}
