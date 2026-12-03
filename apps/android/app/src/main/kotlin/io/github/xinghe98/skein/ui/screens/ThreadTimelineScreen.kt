package io.github.xinghe98.skein.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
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
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.automirrored.outlined.Send
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.StopCircle
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.R
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.i18n.SkeinErrorLocalizer
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.OptimisticMessage
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionErrorPayload
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.protocol.WorkLogPayload
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.DiffStatsText
import io.github.xinghe98.skein.ui.components.MarkdownText
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider

@Composable
fun ThreadTimelineScreen(
    session: Session?,
    timeline: SessionTimeline?,
    pendingApprovals: List<ApprovalRequest>,
    isHostSyncing: Boolean,
    syncProgressLabel: String,
    hostLabel: String,
    onBack: () -> Unit,
    onSendOrSteer: (String) -> Unit,
    onCancelTurn: () -> Unit,
    onRetryOptimistic: (String) -> Unit,
    onDismissOptimistic: (String) -> Unit,
    onRespondApproval: (ApprovalRequest, String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val expandedThoughts = remember { mutableStateMapOf<String, Boolean>() }
    var draftText by rememberSaveable(session?.id) { mutableStateOf("") }

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(colors.background),
    ) {
        // Header
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(colors.headerBg)
                .padding(horizontal = 8.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            IconButton(onClick = onBack) {
                Icon(
                    imageVector = Icons.AutoMirrored.Outlined.ArrowBack,
                    contentDescription = stringResource(R.string.nav_back),
                    tint = colors.text,
                )
            }
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = session?.title?.ifBlank { session.id } ?: stringResource(R.string.sessions_title),
                    color = colors.text,
                    fontSize = 15.sp,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                val meta = listOfNotNull(
                    hostLabel.takeIf { it.isNotBlank() },
                    session?.harness?.takeIf { it.isNotBlank() },
                    session?.worktreeId?.takeIf { it.isNotBlank() },
                ).joinToString(" · ")
                if (meta.isNotBlank()) {
                    Text(
                        text = meta,
                        color = colors.textMuted,
                        fontFamily = FontFamily.Monospace,
                        fontSize = 11.sp,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            if (session != null) {
                DiffStatsText(
                    additions = session.additions,
                    deletions = session.deletions,
                    modifier = Modifier.padding(end = 8.dp),
                )
            }
        }

        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(1.dp)
                .background(colors.border),
        )

        // Scrollable Timeline Content
        val messages = timeline?.messages.orEmpty()
        val thoughts = timeline?.thoughts.orEmpty()
        val workLog = timeline?.workLog.orEmpty()
        val toolCalls = timeline?.toolCalls.orEmpty()
        val optimistic = timeline?.optimistic.orEmpty()
        val lastError = timeline?.lastError

        val hasAnyItem = messages.isNotEmpty() ||
            thoughts.isNotEmpty() ||
            workLog.isNotEmpty() ||
            toolCalls.isNotEmpty() ||
            optimistic.isNotEmpty() ||
            lastError != null

        LazyColumn(
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth(),
            contentPadding = PaddingValues(16.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            if (!hasAnyItem) {
                item {
                    SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                        Text(
                            text = stringResource(R.string.timeline_empty),
                            color = colors.textMuted,
                            fontSize = 13.sp,
                        )
                    }
                }
            }

            // Show user prompt(s) first, then thoughts/worklog/tools, then assistant replies cleanly ordered
            val userMessages = messages.filter { it.role == ProtocolConstants.ROLE_USER }
            val assistantAndSystem = messages.filter { it.role != ProtocolConstants.ROLE_USER }

            items(userMessages, key = { "u-${it.id}-${it.seq}" }) { msg ->
                TimelineMessageCard(message = msg)
            }

            items(thoughts, key = { "th-${it.thoughtId}" }) { thought ->
                val isExpanded = expandedThoughts[thought.thoughtId] ?: false
                ThoughtCard(
                    thought = thought,
                    expanded = isExpanded,
                    onToggle = { expandedThoughts[thought.thoughtId] = !isExpanded },
                )
            }

            if (workLog.isNotEmpty()) {
                item(key = "worklog-group") {
                    WorkLogGroupCard(entries = workLog)
                }
            }

            if (toolCalls.isNotEmpty()) {
                item(key = "tools-group") {
                    ToolCallsGroupCard(toolCalls = toolCalls)
                }
            }

            items(assistantAndSystem, key = { "a-${it.id}-${it.seq}" }) { msg ->
                TimelineMessageCard(message = msg)
            }

            if (lastError != null) {
                item(key = "session-error") {
                    SessionErrorCard(payload = lastError)
                }
            }

            items(optimistic, key = { "opt-${it.clientMsgId}" }) { opt ->
                OptimisticBubbleCard(
                    message = opt,
                    onRetry = { onRetryOptimistic(opt.clientMsgId) },
                    onDismiss = { onDismissOptimistic(opt.clientMsgId) },
                )
            }
        }

        // Pinned PendingApproval Quick-Action Strip
        pendingApprovals.firstOrNull()?.let { pending ->
            PinnedApprovalStrip(
                approval = pending,
                isSyncing = isHostSyncing,
                syncProgressLabel = syncProgressLabel,
                onApproveOnce = { onRespondApproval(pending, ProtocolConstants.DECISION_APPROVE_ONCE) },
                onApproveSession = { onRespondApproval(pending, ProtocolConstants.DECISION_APPROVE_SESSION) },
                onDeny = { onRespondApproval(pending, ProtocolConstants.DECISION_DENY) },
            )
        }

        // Floating ChatComposer
        if (session != null) {
            ChatComposerBar(
                session = session,
                text = draftText,
                onTextChanged = { draftText = it },
                onSubmit = {
                    val toSend = draftText.trim()
                    if (toSend.isNotEmpty()) {
                        onSendOrSteer(toSend)
                        draftText = ""
                    }
                },
                onCancelTurn = onCancelTurn,
            )
        }
    }
}

@Composable
private fun TimelineMessageCard(message: TimelineMessage) {
    val colors = SkeinTheme.colors
    val isUser = message.role == ProtocolConstants.ROLE_USER
    val containerColor = if (isUser) colors.composerBg else colors.surface
    val borderColor = if (isUser) colors.accent.copy(alpha = 0.5f) else colors.border
    val roleLabel = when (message.role) {
        ProtocolConstants.ROLE_USER -> stringResource(R.string.timeline_role_user)
        ProtocolConstants.ROLE_SYSTEM -> stringResource(R.string.timeline_role_system)
        else -> stringResource(R.string.timeline_role_assistant)
    }

    SkeinOutlinedCard(
        modifier = Modifier.fillMaxWidth(),
        containerColor = containerColor,
        borderColor = borderColor,
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = roleLabel,
                    color = if (isUser) colors.accent else colors.textMuted,
                    fontFamily = FontFamily.Monospace,
                    fontWeight = FontWeight.SemiBold,
                    fontSize = 11.sp,
                )
                if (message.steered) {
                    SkeinPill(
                        label = stringResource(R.string.timeline_steered_badge),
                        accentColor = colors.statusSteer,
                    )
                }
            }
            if (message.streaming) {
                SkeinPill(
                    label = stringResource(R.string.timeline_streaming_badge),
                    accentColor = colors.badgeSuccess,
                )
            }
        }

        if (isUser) {
            Text(
                text = message.content,
                color = colors.text,
                fontSize = 14.sp,
                lineHeight = 20.sp,
            )
        } else {
            MarkdownText(
                markdown = message.content,
                modifier = Modifier.fillMaxWidth(),
            )
        }
    }
}

@Composable
private fun ThoughtCard(
    thought: ThoughtBlock,
    expanded: Boolean,
    onToggle: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val headerLabel = if (thought.completed && thought.durationMs > 0L) {
        val secText = String.format("%.1fs", thought.durationMs / 1000.0)
        stringResource(R.string.timeline_thought_title, secText)
    } else if (thought.completed) {
        stringResource(R.string.timeline_thought_title, "0.0s")
    } else {
        stringResource(R.string.timeline_thought_running)
    }

    SkeinOutlinedCard(
        modifier = Modifier.fillMaxWidth(),
        containerColor = colors.headerBg,
        onClick = onToggle,
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Text(
                text = headerLabel,
                color = colors.textMuted,
                fontFamily = FontFamily.Monospace,
                fontSize = 12.sp,
                fontWeight = FontWeight.Medium,
            )
            Icon(
                imageVector = if (expanded) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore,
                contentDescription = null,
                tint = colors.textMuted,
                modifier = Modifier.size(18.dp),
            )
        }
        if (expanded && thought.content.isNotBlank()) {
            Text(
                text = thought.content,
                color = colors.textMuted,
                fontSize = 12.sp,
                lineHeight = 18.sp,
            )
        }
    }
}

@Composable
private fun WorkLogGroupCard(entries: List<WorkLogPayload>) {
    val colors = SkeinTheme.colors
    SkeinOutlinedCard(
        modifier = Modifier.fillMaxWidth(),
        containerColor = colors.headerBg,
    ) {
        Text(
            text = stringResource(R.string.timeline_worklog_header, entries.size),
            color = colors.textMuted,
            fontFamily = FontFamily.Monospace,
            fontSize = 11.sp,
            fontWeight = FontWeight.SemiBold,
        )
        entries.forEach { entry ->
            Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    Text(
                        text = entry.title,
                        color = colors.text,
                        fontSize = 12.sp,
                        fontWeight = FontWeight.Medium,
                        modifier = Modifier.weight(1f),
                    )
                    if (entry.additions > 0 || entry.deletions > 0) {
                        DiffStatsText(additions = entry.additions, deletions = entry.deletions)
                    }
                }
                if (entry.filePaths.isNotEmpty()) {
                    Text(
                        text = entry.filePaths.joinToString(", "),
                        color = colors.textMuted,
                        fontFamily = FontFamily.Monospace,
                        fontSize = 11.sp,
                    )
                }
            }
        }
    }
}

@Composable
private fun ToolCallsGroupCard(toolCalls: List<ToolCallState>) {
    val colors = SkeinTheme.colors
    SkeinOutlinedCard(
        modifier = Modifier.fillMaxWidth(),
        containerColor = colors.headerBg,
    ) {
        Text(
            text = stringResource(R.string.timeline_tool_header, toolCalls.size),
            color = colors.textMuted,
            fontFamily = FontFamily.Monospace,
            fontSize = 11.sp,
            fontWeight = FontWeight.SemiBold,
        )
        toolCalls.forEach { tc ->
            val statusTint = when (tc.status) {
                "done" -> colors.badgeSuccess
                "failed" -> colors.badgeDeletion
                else -> colors.badgeWarning
            }
            val statusLabel = when (tc.status) {
                "done" -> stringResource(R.string.timeline_tool_done)
                "failed" -> stringResource(R.string.timeline_tool_failed)
                else -> stringResource(R.string.timeline_tool_running)
            }
            Column(verticalArrangement = Arrangement.spacedBy(3.dp)) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    Text(
                        text = tc.name.ifBlank { tc.kind },
                        color = colors.text,
                        fontFamily = FontFamily.Monospace,
                        fontSize = 12.sp,
                        fontWeight = FontWeight.Medium,
                    )
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        if (tc.additions > 0 || tc.deletions > 0) {
                            DiffStatsText(additions = tc.additions, deletions = tc.deletions)
                        }
                        SkeinPill(label = statusLabel, accentColor = statusTint, monospace = true)
                    }
                }
                if (tc.locations.isNotEmpty()) {
                    Text(
                        text = tc.locations.joinToString(" · ") { it.formatCompact() },
                        color = colors.accent,
                        fontFamily = FontFamily.Monospace,
                        fontSize = 11.sp,
                    )
                }
            }
        }
    }
}

@Composable
private fun SessionErrorCard(payload: SessionErrorPayload) {
    val colors = SkeinTheme.colors
    val context = LocalContext.current
    SkeinOutlinedCard(
        modifier = Modifier.fillMaxWidth(),
        borderColor = colors.badgeDeletion,
        containerColor = colors.badgeDeletion.copy(alpha = 0.08f),
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Icon(
                imageVector = Icons.Outlined.WarningAmber,
                contentDescription = null,
                tint = colors.badgeDeletion,
                modifier = Modifier.size(16.dp),
            )
            Text(
                text = stringResource(R.string.timeline_session_error_title),
                color = colors.badgeDeletion,
                fontSize = 12.sp,
                fontWeight = FontWeight.SemiBold,
            )
        }
        Text(
            text = SkeinErrorLocalizer.fromRpcError(payload.error).resolve(context),
            color = colors.text,
            fontSize = 12.sp,
        )
    }
}

@Composable
private fun OptimisticBubbleCard(
    message: OptimisticMessage,
    onRetry: () -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val borderColor = if (message.deliveryFailed) colors.badgeDeletion else colors.accent.copy(alpha = 0.5f)
    Surface(
        modifier = Modifier
            .fillMaxWidth()
            .then(
                if (message.deliveryFailed) {
                    Modifier.clickable(onClick = onRetry)
                } else {
                    Modifier
                },
            ),
        shape = RoundedCornerShape(8.dp),
        color = colors.composerBg,
        border = BorderStroke(1.dp, borderColor),
    ) {
        Column(
            modifier = Modifier.padding(12.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Text(
                text = message.text,
                color = colors.text,
                fontSize = 14.sp,
            )
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = stringResource(
                        if (message.deliveryFailed) {
                            R.string.timeline_optimistic_failed
                        } else {
                            R.string.timeline_optimistic_pending
                        },
                    ),
                    color = if (message.deliveryFailed) colors.badgeDeletion else colors.textMuted,
                    fontSize = 12.sp,
                    fontWeight = FontWeight.Medium,
                )
                if (message.deliveryFailed) {
                    OutlinedButton(
                        onClick = onDismiss,
                        shape = RoundedCornerShape(6.dp),
                        border = BorderStroke(1.dp, colors.border),
                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 4.dp),
                    ) {
                        Text(
                            text = stringResource(R.string.timeline_optimistic_dismiss),
                            color = colors.textMuted,
                            fontSize = 11.sp,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun PinnedApprovalStrip(
    approval: ApprovalRequest,
    isSyncing: Boolean,
    syncProgressLabel: String,
    onApproveOnce: () -> Unit,
    onApproveSession: () -> Unit,
    onDeny: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val haptics = LocalHapticFeedback.current
    val label = approval.command.ifBlank { approval.filePath }.ifBlank { approval.kind }

    Surface(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 12.dp, vertical = 6.dp),
        shape = RoundedCornerShape(8.dp),
        color = colors.surface,
        border = BorderStroke(1.dp, colors.badgeWarning),
    ) {
        Column(
            modifier = Modifier.padding(10.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Text(
                text = stringResource(R.string.timeline_pending_approval_title, label),
                color = colors.badgeWarning,
                fontFamily = FontFamily.Monospace,
                fontSize = 11.sp,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
            if (isSyncing) {
                Text(
                    text = stringResource(R.string.approvals_syncing_lockout, syncProgressLabel),
                    color = colors.badgeWarning,
                    fontSize = 11.sp,
                )
            }
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Button(
                    onClick = {
                        haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                        onApproveOnce()
                    },
                    enabled = !isSyncing,
                    modifier = Modifier.weight(1f),
                    shape = RoundedCornerShape(6.dp),
                    contentPadding = PaddingValues(vertical = 6.dp),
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
                        onApproveSession()
                    },
                    enabled = !isSyncing,
                    modifier = Modifier.weight(1f),
                    shape = RoundedCornerShape(6.dp),
                    border = BorderStroke(
                        1.dp,
                        if (isSyncing) colors.border.copy(alpha = 0.4f) else colors.border,
                    ),
                    contentPadding = PaddingValues(vertical = 6.dp),
                ) {
                    Text(
                        text = stringResource(R.string.approvals_approve_session),
                        color = if (isSyncing) colors.textMuted.copy(alpha = 0.5f) else colors.text,
                        fontSize = 12.sp,
                    )
                }
                OutlinedButton(
                    onClick = {
                        haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                        onDeny()
                    },
                    enabled = !isSyncing,
                    modifier = Modifier.weight(1f),
                    shape = RoundedCornerShape(6.dp),
                    border = BorderStroke(
                        1.dp,
                        if (isSyncing) colors.border.copy(alpha = 0.4f) else colors.badgeDeletion.copy(alpha = 0.6f),
                    ),
                    contentPadding = PaddingValues(vertical = 6.dp),
                ) {
                    Text(
                        text = stringResource(R.string.approvals_deny),
                        color = if (isSyncing) colors.textMuted.copy(alpha = 0.5f) else colors.badgeDeletion,
                        fontSize = 12.sp,
                    )
                }
            }
        }
    }
}

@Composable
private fun ChatComposerBar(
    session: Session,
    text: String,
    onTextChanged: (String) -> Unit,
    onSubmit: () -> Unit,
    onCancelTurn: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val isRunning = session.status == ProtocolConstants.SESSION_RUNNING
    val canSteer = session.capabilities.canSteer
    val supportsCancel = session.capabilities.supportsCancel
    val canSubmit = text.isNotBlank() && (!isRunning || canSteer)

    Surface(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 12.dp, vertical = 10.dp),
        shape = RoundedCornerShape(10.dp),
        color = colors.composerBg,
        border = BorderStroke(1.dp, colors.border),
    ) {
        Column(
            modifier = Modifier.padding(10.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            OutlinedTextField(
                value = text,
                onValueChange = onTextChanged,
                modifier = Modifier.fillMaxWidth(),
                maxLines = 4,
                placeholder = {
                    Text(
                        text = stringResource(
                            if (isRunning && canSteer) {
                                R.string.timeline_composer_steer_placeholder
                            } else {
                                R.string.timeline_composer_placeholder
                            },
                        ),
                        color = colors.textMuted,
                        fontSize = 13.sp,
                    )
                },
                textStyle = TextStyle(color = colors.text, fontSize = 14.sp),
                shape = RoundedCornerShape(8.dp),
                colors = OutlinedTextFieldDefaults.colors(
                    focusedBorderColor = colors.accent,
                    unfocusedBorderColor = colors.border,
                    focusedContainerColor = colors.headerBg,
                    unfocusedContainerColor = colors.headerBg,
                ),
            )

            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                if (isRunning && !canSteer) {
                    Text(
                        text = stringResource(R.string.timeline_capability_no_steer),
                        color = colors.textMuted,
                        fontSize = 11.sp,
                        modifier = Modifier.weight(1f),
                    )
                } else {
                    Text(
                        text = "${session.harness} · ${session.model}".trim(' ', '·'),
                        color = colors.textMuted,
                        fontFamily = FontFamily.Monospace,
                        fontSize = 11.sp,
                        modifier = Modifier.weight(1f),
                    )
                }

                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    if (isRunning && supportsCancel) {
                        OutlinedButton(
                            onClick = onCancelTurn,
                            shape = RoundedCornerShape(8.dp),
                            border = BorderStroke(1.dp, colors.badgeDeletion),
                            contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                        ) {
                            Icon(
                                imageVector = Icons.Outlined.StopCircle,
                                contentDescription = null,
                                tint = colors.badgeDeletion,
                                modifier = Modifier.size(16.dp),
                            )
                            Spacer(modifier = Modifier.size(4.dp))
                            Text(
                                text = stringResource(R.string.timeline_action_stop),
                                color = colors.badgeDeletion,
                                fontSize = 12.sp,
                            )
                        }
                    }

                    Button(
                        onClick = onSubmit,
                        enabled = canSubmit,
                        shape = RoundedCornerShape(8.dp),
                        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 6.dp),
                        colors = ButtonDefaults.buttonColors(
                            containerColor = if (isRunning && canSteer) colors.statusSteer else colors.accent,
                            contentColor = colors.accentText,
                        ),
                    ) {
                        Icon(
                            imageVector = Icons.AutoMirrored.Outlined.Send,
                            contentDescription = null,
                            modifier = Modifier.size(15.dp),
                        )
                        Spacer(modifier = Modifier.size(5.dp))
                        Text(
                            text = stringResource(
                                if (isRunning && canSteer) {
                                    R.string.timeline_action_steer
                                } else {
                                    R.string.timeline_action_send
                                },
                            ),
                            fontSize = 12.sp,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                }
            }
        }
    }
}

@Preview(showBackground = true)
@Composable
private fun ThreadTimelineScreenPreview() {
    val demo = DemoPreviewBridgeClient()
    val snap = demo.state.value.snapshot
    val sid = "sess-ssh-pinning"
    SkeinThemeProvider(themeId = SkeinThemeId.T3_DARK) {
        ThreadTimelineScreen(
            session = snap.sessions[sid],
            timeline = snap.timelines[sid],
            pendingApprovals = snap.approvals[sid].orEmpty(),
            isHostSyncing = false,
            syncProgressLabel = "",
            hostLabel = "devbox",
            onBack = {},
            onSendOrSteer = {},
            onCancelTurn = {},
            onRetryOptimistic = {},
            onDismissOptimistic = {},
            onRespondApproval = { _, _ -> },
        )
    }
}
