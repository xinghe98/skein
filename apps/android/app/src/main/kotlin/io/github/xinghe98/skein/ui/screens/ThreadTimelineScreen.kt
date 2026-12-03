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
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.automirrored.outlined.Send
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.StopCircle
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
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
import io.github.xinghe98.skein.ui.components.SkeinTopBar
import io.github.xinghe98.skein.ui.components.skeinOutlinedButtonColors
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import java.util.Locale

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
    syncProgress: Float? = null,
) {
    val colors = SkeinTheme.colors
    val expandedThoughts = remember { mutableStateMapOf<String, Boolean>() }
    var draftText by rememberSaveable(session?.id) { mutableStateOf("") }

    val subtitle = listOfNotNull(
        hostLabel.takeIf { it.isNotBlank() },
        session?.harness?.takeIf { it.isNotBlank() },
        session?.worktreeId?.takeIf { it.isNotBlank() },
    ).joinToString(" · ")

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(colors.background),
    ) {
        SkeinTopBar(
            title = session?.title?.ifBlank { session.id } ?: stringResource(R.string.sessions_title),
            subtitle = subtitle.takeIf { it.isNotBlank() },
            navigationIcon = {
                IconButton(onClick = onBack) {
                    Icon(
                        imageVector = Icons.AutoMirrored.Outlined.ArrowBack,
                        contentDescription = stringResource(R.string.nav_back),
                        tint = colors.text,
                    )
                }
            },
            actions = if (session != null) {
                {
                    DiffStatsText(
                        additions = session.additions,
                        deletions = session.deletions,
                    )
                }
            } else {
                null
            },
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
                            style = MaterialTheme.typography.bodyMedium,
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

        val pending = pendingApprovals.firstOrNull()
        if (pending != null || session != null) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(colors.headerBg)
                    .navigationBarsPadding()
                    .imePadding(),
            ) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(1.dp)
                        .background(colors.borderSubtle),
                )

                if (pending != null) {
                    PinnedApprovalStrip(
                        approval = pending,
                        isSyncing = isHostSyncing,
                        syncProgressLabel = syncProgressLabel,
                        syncProgress = syncProgress,
                        onApproveOnce = { onRespondApproval(pending, ProtocolConstants.DECISION_APPROVE_ONCE) },
                        onApproveSession = { onRespondApproval(pending, ProtocolConstants.DECISION_APPROVE_SESSION) },
                        onDeny = { onRespondApproval(pending, ProtocolConstants.DECISION_DENY) },
                    )
                }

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
    }
}

@Composable
private fun TimelineMessageCard(message: TimelineMessage) {
    val colors = SkeinTheme.colors
    val isUser = message.role == ProtocolConstants.ROLE_USER
    val containerColor = if (isUser) colors.composerBg else colors.surface
    val borderColor = if (isUser) colors.accent.copy(alpha = 0.5f) else colors.borderSubtle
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
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                modifier = Modifier.weight(1f),
            ) {
                Text(
                    text = roleLabel,
                    color = if (isUser) colors.accent else colors.textMuted,
                    style = SkeinTypographyTokens.monoSmall,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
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
            SelectionContainer {
                Text(
                    text = message.content,
                    color = colors.text,
                    style = MaterialTheme.typography.bodyMedium,
                )
            }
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
        val secText = String.format(Locale.US, "%.1fs", thought.durationMs / 1000.0)
        stringResource(R.string.timeline_thought_title, secText)
    } else if (thought.completed) {
        stringResource(R.string.timeline_thought_title, "0.0s")
    } else {
        stringResource(R.string.timeline_thought_running)
    }

    SkeinOutlinedCard(
        modifier = Modifier.fillMaxWidth(),
        containerColor = colors.surfaceInset,
        onClick = onToggle,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 24.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(
                text = headerLabel,
                color = colors.textMuted,
                style = SkeinTypographyTokens.monoMedium,
                fontWeight = FontWeight.Medium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            Icon(
                imageVector = if (expanded) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore,
                contentDescription = null,
                tint = colors.textMuted,
                modifier = Modifier.size(18.dp),
            )
        }
        if (expanded && thought.content.isNotBlank()) {
            SelectionContainer {
                Text(
                    text = thought.content,
                    color = colors.textMuted,
                    style = MaterialTheme.typography.bodySmall,
                )
            }
        }
    }
}

@Composable
private fun WorkLogGroupCard(entries: List<WorkLogPayload>) {
    val colors = SkeinTheme.colors
    SkeinOutlinedCard(
        modifier = Modifier.fillMaxWidth(),
        containerColor = colors.surfaceInset,
    ) {
        Text(
            text = stringResource(R.string.timeline_worklog_header, entries.size),
            color = colors.textMuted,
            style = SkeinTypographyTokens.monoSmall,
            fontWeight = FontWeight.SemiBold,
        )
        entries.forEach { entry ->
            Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Text(
                        text = entry.title,
                        color = colors.text,
                        style = MaterialTheme.typography.bodySmall,
                        fontWeight = FontWeight.Medium,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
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
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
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
        containerColor = colors.surfaceInset,
    ) {
        Text(
            text = stringResource(R.string.timeline_tool_header, toolCalls.size),
            color = colors.textMuted,
            style = SkeinTypographyTokens.monoSmall,
            fontWeight = FontWeight.SemiBold,
        )
        toolCalls.forEach { tc ->
            val statusTint = when (tc.status) {
                "done" -> colors.badgeSuccess
                "failed" -> colors.badgeDeletion
                "running" -> colors.statusInfo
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
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Text(
                        text = tc.name.ifBlank { tc.kind },
                        color = colors.text,
                        style = SkeinTypographyTokens.monoMedium,
                        fontWeight = FontWeight.Medium,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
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
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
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
        containerColor = lerp(colors.surfaceInset, colors.badgeDeletion, 0.10f),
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
                style = MaterialTheme.typography.labelMedium,
                fontWeight = FontWeight.SemiBold,
            )
        }
        Text(
            text = SkeinErrorLocalizer.fromRpcError(payload.error).resolve(context),
            color = colors.text,
            style = MaterialTheme.typography.bodySmall,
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
        shape = RoundedCornerShape(12.dp),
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
                style = MaterialTheme.typography.bodyMedium,
            )
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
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
                    style = MaterialTheme.typography.bodySmall,
                    fontWeight = FontWeight.Medium,
                    modifier = Modifier.weight(1f),
                )
                if (message.deliveryFailed) {
                    OutlinedButton(
                        onClick = onDismiss,
                        modifier = Modifier.defaultMinSize(minWidth = 48.dp, minHeight = 44.dp),
                        shape = RoundedCornerShape(8.dp),
                        border = BorderStroke(1.dp, colors.borderControl),
                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 8.dp),
                        colors = skeinOutlinedButtonColors(contentColor = colors.text),
                    ) {
                        Text(
                            text = stringResource(R.string.timeline_optimistic_dismiss),
                            style = MaterialTheme.typography.labelMedium,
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

@Composable
private fun PinnedApprovalStrip(
    approval: ApprovalRequest,
    isSyncing: Boolean,
    syncProgressLabel: String,
    syncProgress: Float?,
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
            .padding(start = 12.dp, end = 12.dp, top = 8.dp, bottom = 2.dp),
        shape = RoundedCornerShape(10.dp),
        color = colors.surface,
        border = BorderStroke(
            1.dp,
            if (isSyncing) colors.borderSubtle else colors.badgeWarning,
        ),
    ) {
        Column(
            modifier = Modifier.padding(horizontal = 10.dp, vertical = 8.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Text(
                text = stringResource(R.string.timeline_pending_approval_title, label),
                color = colors.badgeWarning,
                style = SkeinTypographyTokens.monoSmall,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
            if (isSyncing) {
                Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Text(
                        text = stringResource(R.string.approvals_syncing_lockout, syncProgressLabel),
                        color = colors.badgeWarning,
                        style = MaterialTheme.typography.bodySmall,
                    )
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
                    modifier = Modifier
                        .weight(1f)
                        .defaultMinSize(minHeight = 44.dp),
                    shape = RoundedCornerShape(8.dp),
                    contentPadding = PaddingValues(horizontal = 8.dp, vertical = 8.dp),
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
                        onApproveSession()
                    },
                    enabled = !isSyncing,
                    modifier = Modifier
                        .weight(1f)
                        .defaultMinSize(minHeight = 44.dp),
                    shape = RoundedCornerShape(8.dp),
                    border = BorderStroke(
                        1.dp,
                        if (isSyncing) colors.borderSubtle else colors.borderControl,
                    ),
                    contentPadding = PaddingValues(horizontal = 8.dp, vertical = 8.dp),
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
                        onDeny()
                    },
                    enabled = !isSyncing,
                    modifier = Modifier
                        .weight(1f)
                        .defaultMinSize(minHeight = 44.dp),
                    shape = RoundedCornerShape(8.dp),
                    border = BorderStroke(
                        1.dp,
                        if (isSyncing) colors.borderSubtle else colors.badgeDeletion.copy(alpha = 0.7f),
                    ),
                    contentPadding = PaddingValues(horizontal = 8.dp, vertical = 8.dp),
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
    var inputFocused by remember { mutableStateOf(false) }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 12.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        val statusCaption = if (isRunning && !canSteer) {
            stringResource(R.string.timeline_capability_no_steer)
        } else {
            "${session.harness} · ${session.model}".trim(' ', '·')
        }
        if (statusCaption.isNotBlank()) {
            Text(
                text = statusCaption,
                color = if (isRunning && !canSteer) colors.badgeWarning else colors.textMuted,
                style = SkeinTypographyTokens.monoSmall,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.Bottom,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Surface(
                modifier = Modifier.weight(1f),
                shape = RoundedCornerShape(8.dp),
                color = colors.surfaceInset,
                border = BorderStroke(
                    1.dp,
                    if (inputFocused) colors.accent else colors.borderControl,
                ),
            ) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(min = 44.dp)
                        .padding(horizontal = 12.dp, vertical = 10.dp),
                    contentAlignment = Alignment.CenterStart,
                ) {
                    if (text.isEmpty()) {
                        Text(
                            text = stringResource(
                                if (isRunning && canSteer) {
                                    R.string.timeline_composer_steer_placeholder
                                } else {
                                    R.string.timeline_composer_placeholder
                                },
                            ),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodyMedium,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    BasicTextField(
                        value = text,
                        onValueChange = onTextChanged,
                        modifier = Modifier
                            .fillMaxWidth()
                            .onFocusChanged { inputFocused = it.isFocused },
                        maxLines = 4,
                        textStyle = MaterialTheme.typography.bodyMedium.copy(color = colors.text),
                        cursorBrush = SolidColor(colors.accent),
                    )
                }
            }

            if (isRunning && supportsCancel) {
                OutlinedButton(
                    onClick = onCancelTurn,
                    modifier = Modifier.defaultMinSize(minWidth = 48.dp, minHeight = 44.dp),
                    shape = RoundedCornerShape(8.dp),
                    border = BorderStroke(1.dp, colors.badgeDeletion),
                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 10.dp),
                    colors = skeinOutlinedButtonColors(contentColor = colors.badgeDeletion),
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
                        style = MaterialTheme.typography.labelMedium,
                        maxLines = 1,
                        softWrap = false,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }

            Button(
                onClick = onSubmit,
                enabled = canSubmit,
                modifier = Modifier.defaultMinSize(minWidth = 48.dp, minHeight = 44.dp),
                shape = RoundedCornerShape(8.dp),
                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 10.dp),
                colors = skeinPrimaryButtonColors(
                    containerColor = if (isRunning && canSteer) colors.statusSteer else colors.accent,
                    contentColor = colors.accentText,
                ),
            ) {
                Icon(
                    imageVector = Icons.AutoMirrored.Outlined.Send,
                    contentDescription = null,
                    modifier = Modifier.size(15.dp),
                )
                Spacer(modifier = Modifier.size(4.dp))
                Text(
                    text = stringResource(
                        if (isRunning && canSteer) {
                            R.string.timeline_action_steer
                        } else {
                            R.string.timeline_action_send
                        },
                    ),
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

@Preview(showBackground = true)
@Composable
private fun ThreadTimelineScreenPreview() {
    val state = remember { DemoPreviewBridgeClient().state }.collectAsState().value
    val snap = state.snapshot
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
