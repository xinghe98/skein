package io.github.xinghe98.skein.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.LockClock
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.R
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider

@Composable
fun ApprovalsScreen(
    approvals: List<ApprovalRequest>,
    sessions: List<Session>,
    isAnyHostSyncing: Boolean,
    syncProgressLabel: String,
    onRespond: (ApprovalRequest, String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val sessionTitles = sessions.associate { it.id to it.title }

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
            Text(
                text = stringResource(R.string.approvals_title),
                color = colors.text,
                fontSize = 18.sp,
                fontWeight = FontWeight.SemiBold,
            )
            SkeinPill(
                label = "${approvals.size}",
                accentColor = if (approvals.isNotEmpty()) colors.badgeWarning else colors.badgeSuccess,
                monospace = true,
            )
        }

        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(1.dp)
                .background(colors.border),
        )

        if (isAnyHostSyncing) {
            Surface(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp, vertical = 10.dp),
                shape = RoundedCornerShape(8.dp),
                color = colors.badgeWarning.copy(alpha = 0.14f),
                border = BorderStroke(1.dp, colors.badgeWarning),
            ) {
                Row(
                    modifier = Modifier.padding(12.dp),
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
                        fontSize = 12.sp,
                        fontWeight = FontWeight.Medium,
                    )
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
                        fontSize = 16.sp,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Text(
                        text = stringResource(R.string.approvals_empty_body),
                        color = colors.textMuted,
                        fontSize = 13.sp,
                        lineHeight = 19.sp,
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

    SkeinOutlinedCard(
        modifier = Modifier.fillMaxWidth(),
        borderColor = if (lockedForSync) colors.border else colors.badgeWarning,
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            SkeinPill(label = kindLabel, accentColor = colors.badgeWarning)
            Text(
                text = sessionTitle,
                color = colors.textMuted,
                fontSize = 12.sp,
            )
        }

        if (approval.command.isNotBlank()) {
            Surface(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(6.dp),
                color = colors.headerBg,
                border = BorderStroke(1.dp, colors.border),
            ) {
                Text(
                    text = approval.command,
                    color = colors.text,
                    fontFamily = FontFamily.Monospace,
                    fontSize = 12.sp,
                    modifier = Modifier.padding(10.dp),
                )
            }
        }

        if (approval.cwd.isNotBlank()) {
            Text(
                text = stringResource(R.string.approvals_cwd_label, approval.cwd),
                color = colors.textMuted,
                fontFamily = FontFamily.Monospace,
                fontSize = 11.sp,
            )
        }

        if (approval.filePath.isNotBlank()) {
            Text(
                text = stringResource(R.string.approvals_file_label, approval.filePath),
                color = colors.textMuted,
                fontFamily = FontFamily.Monospace,
                fontSize = 11.sp,
            )
        }

        if (approval.reasonCode.isNotBlank()) {
            Text(
                text = stringResource(R.string.approvals_reason_label, approval.reasonCode),
                color = colors.textMuted,
                fontFamily = FontFamily.Monospace,
                fontSize = 11.sp,
            )
        }

        if (approval.patch.isNotBlank()) {
            Surface(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(6.dp),
                color = colors.headerBg,
                border = BorderStroke(1.dp, colors.border),
            ) {
                Column(
                    modifier = Modifier
                        .horizontalScroll(rememberScrollState())
                        .padding(10.dp),
                ) {
                    approval.patch.lines().forEach { line ->
                        val lineColor = when {
                            line.startsWith("+") && !line.startsWith("+++") -> colors.badgeAddition
                            line.startsWith("-") && !line.startsWith("---") -> colors.badgeDeletion
                            else -> colors.text
                        }
                        Text(
                            text = line.ifEmpty { " " },
                            color = lineColor,
                            fontFamily = FontFamily.Monospace,
                            fontSize = 11.sp,
                        )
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
                modifier = Modifier.weight(1f),
                shape = RoundedCornerShape(8.dp),
                colors = ButtonDefaults.buttonColors(
                    containerColor = colors.badgeSuccess,
                    contentColor = colors.accentText,
                ),
            ) {
                Text(
                    text = stringResource(R.string.approvals_approve_once),
                    fontSize = 12.sp,
                    fontWeight = FontWeight.SemiBold,
                )
            }

            OutlinedButton(
                onClick = {
                    haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                    onRespond(ProtocolConstants.DECISION_APPROVE_SESSION)
                },
                enabled = !lockedForSync,
                modifier = Modifier.weight(1f),
                shape = RoundedCornerShape(8.dp),
                border = BorderStroke(
                    1.dp,
                    if (lockedForSync) colors.border.copy(alpha = 0.4f) else colors.border,
                ),
            ) {
                Text(
                    text = stringResource(R.string.approvals_approve_session),
                    color = if (lockedForSync) colors.textMuted.copy(alpha = 0.5f) else colors.text,
                    fontSize = 12.sp,
                )
            }

            OutlinedButton(
                onClick = {
                    haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                    onRespond(ProtocolConstants.DECISION_DENY)
                },
                enabled = !lockedForSync,
                modifier = Modifier.weight(1f),
                shape = RoundedCornerShape(8.dp),
                border = BorderStroke(
                    1.dp,
                    if (lockedForSync) colors.border.copy(alpha = 0.4f) else colors.badgeDeletion.copy(alpha = 0.6f),
                ),
            ) {
                Text(
                    text = stringResource(R.string.approvals_deny),
                    color = if (lockedForSync) colors.textMuted.copy(alpha = 0.5f) else colors.badgeDeletion,
                    fontSize = 12.sp,
                )
            }
        }
    }
}

@Preview(showBackground = true)
@Composable
private fun ApprovalsScreenPreview() {
    val demo = DemoPreviewBridgeClient()
    val snap = demo.state.value.snapshot
    SkeinThemeProvider(themeId = SkeinThemeId.GRUVBOX) {
        ApprovalsScreen(
            approvals = snap.allApprovals(),
            sessions = snap.sessions.values.toList(),
            isAnyHostSyncing = true,
            syncProgressLabel = "lab-gpu-01 84/112",
            onRespond = { _, _ -> },
        )
    }
}
