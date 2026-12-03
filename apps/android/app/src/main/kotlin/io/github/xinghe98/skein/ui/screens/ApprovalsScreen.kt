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
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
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
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.R
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinTopBar
import io.github.xinghe98.skein.ui.components.skeinOutlinedButtonColors
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens

@Composable
fun ApprovalsScreen(
    approvals: List<ApprovalRequest>,
    sessions: List<Session>,
    isAnyHostSyncing: Boolean,
    syncProgressLabel: String,
    onRespond: (ApprovalRequest, String) -> Unit,
    modifier: Modifier = Modifier,
    syncProgress: Float? = null,
) {
    val colors = SkeinTheme.colors
    val sessionTitles = sessions.associate { it.id to it.title }

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(colors.background),
    ) {
        SkeinTopBar(
            title = stringResource(R.string.approvals_title),
            actions = {
                SkeinPill(
                    label = "${approvals.size}",
                    accentColor = if (approvals.isNotEmpty()) colors.badgeWarning else colors.badgeSuccess,
                    monospace = true,
                )
            },
        )

        if (isAnyHostSyncing) {
            Surface(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp, vertical = 10.dp),
                shape = RoundedCornerShape(10.dp),
                color = lerp(colors.surfaceInset, colors.badgeWarning, 0.12f),
                border = BorderStroke(1.dp, colors.badgeWarning),
            ) {
                Column(
                    modifier = Modifier.padding(12.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.LockClock,
                            contentDescription = null,
                            tint = colors.badgeWarning,
                            modifier = Modifier.size(18.dp),
                        )
                        Text(
                            text = stringResource(R.string.approvals_syncing_lockout, syncProgressLabel),
                            color = colors.badgeWarning,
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
                            color = colors.badgeWarning,
                            trackColor = colors.borderSubtle,
                        )
                    } else {
                        LinearProgressIndicator(
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(4.dp),
                            color = colors.badgeWarning,
                            trackColor = colors.borderSubtle,
                        )
                    }
                }
            }
        }

        if (approvals.isEmpty()) {
            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(20.dp),
                contentAlignment = Alignment.Center,
            ) {
                SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                    Text(
                        text = stringResource(R.string.approvals_empty_title),
                        color = colors.text,
                        style = MaterialTheme.typography.titleMedium,
                    )
                    Text(
                        text = stringResource(R.string.approvals_empty_body),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
            }
        } else {
            LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(16.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                items(approvals, key = { it.approvalId }) { req ->
                    ApprovalQueueCard(
                        approval = req,
                        sessionTitle = sessionTitles[req.sessionId].orEmpty().ifBlank { req.sessionId },
                        lockedForSync = isAnyHostSyncing,
                        onRespond = { decision -> onRespond(req, decision) },
                    )
                }
            }
        }
    }
}

@Composable
private fun ApprovalQueueCard(
    approval: ApprovalRequest,
    sessionTitle: String,
    lockedForSync: Boolean,
    onRespond: (String) -> Unit,
) {
    val colors = SkeinTheme.colors
    val haptics = LocalHapticFeedback.current
    val kindLabel = when (approval.kind) {
        ProtocolConstants.APPROVAL_FILE_EDIT -> stringResource(R.string.approvals_kind_file_edit)
        ProtocolConstants.APPROVAL_NETWORK -> stringResource(R.string.approvals_kind_network)
        ProtocolConstants.APPROVAL_MCP -> stringResource(R.string.approvals_kind_mcp)
        else -> stringResource(R.string.approvals_kind_command)
    }
    val reasonDisplay = when (approval.reasonCode.uppercase()) {
        "EXEC_OUTSIDE_SANDBOX" -> stringResource(R.string.approvals_reason_exec_outside_sandbox)
        else -> approval.reasonCode
    }

    SkeinOutlinedCard(
        modifier = Modifier.fillMaxWidth(),
        borderColor = if (lockedForSync) colors.borderSubtle else colors.badgeWarning.copy(alpha = 0.65f),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            SkeinPill(label = kindLabel, accentColor = colors.badgeWarning)
            Text(
                text = sessionTitle,
                color = colors.textMuted,
                style = MaterialTheme.typography.bodySmall,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                textAlign = TextAlign.End,
                modifier = Modifier.weight(1f),
            )
        }

        if (approval.command.isNotBlank()) {
            Surface(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(8.dp),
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
                        text = stringResource(R.string.approvals_cwd_label, approval.cwd),
                        color = colors.textMuted,
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }

                if (approval.filePath.isNotBlank()) {
                    Text(
                        text = stringResource(R.string.approvals_file_label, approval.filePath),
                        color = colors.textMuted,
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }

                if (approval.reasonCode.isNotBlank()) {
                    Text(
                        text = stringResource(R.string.approvals_reason_label, reasonDisplay),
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
                shape = RoundedCornerShape(8.dp),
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
            horizontalArrangement = Arrangement.spacedBy(8.dp),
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
                shape = RoundedCornerShape(8.dp),
                contentPadding = PaddingValues(horizontal = 8.dp, vertical = 10.dp),
                colors = skeinPrimaryButtonColors(
                    containerColor = colors.badgeSuccess,
                    contentColor = colors.accentText,
                ),
            ) {
                Text(
                    text = stringResource(R.string.approvals_approve_once),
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
                shape = RoundedCornerShape(8.dp),
                contentPadding = PaddingValues(horizontal = 8.dp, vertical = 10.dp),
                border = BorderStroke(
                    1.dp,
                    if (lockedForSync) colors.borderSubtle else colors.borderControl,
                ),
                colors = skeinOutlinedButtonColors(contentColor = colors.text),
            ) {
                Text(
                    text = stringResource(R.string.approvals_approve_session),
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
                shape = RoundedCornerShape(8.dp),
                contentPadding = PaddingValues(horizontal = 8.dp, vertical = 10.dp),
                border = BorderStroke(
                    1.dp,
                    if (lockedForSync) colors.borderSubtle else colors.badgeDeletion.copy(alpha = 0.7f),
                ),
                colors = skeinOutlinedButtonColors(contentColor = colors.badgeDeletion),
            ) {
                Text(
                    text = stringResource(R.string.approvals_deny),
                    style = MaterialTheme.typography.labelMedium,
                    maxLines = 1,
                    softWrap = false,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

@Preview(showBackground = true)
@Composable
private fun ApprovalsScreenPreview() {
    val state = androidx.compose.runtime.remember { DemoPreviewBridgeClient().state }.collectAsState().value
    val snap = state.snapshot
    SkeinThemeProvider(themeId = SkeinThemeId.GRUVBOX) {
        ApprovalsScreen(
            approvals = snap.allApprovals(),
            sessions = snap.sessions.values.toList(),
            isAnyHostSyncing = true,
            syncProgressLabel = "lab-gpu-01 84/112",
            syncProgress = 0.75f,
            onRespond = { _, _ -> },
        )
    }
}
