package io.github.xinghe98.skein.ui.screens

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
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
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowRight
import androidx.compose.material.icons.outlined.GppGood
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.MarkdownLinkContext
import io.github.xinghe98.skein.ui.components.MarkdownLinkTarget
import io.github.xinghe98.skein.ui.components.RiskBoundaryBadge
import io.github.xinghe98.skein.ui.components.SkeinBackButton
import io.github.xinghe98.skein.ui.components.SkeinCompactSurface
import io.github.xinghe98.skein.ui.components.SkeinEmptyState
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinSectionHeader
import io.github.xinghe98.skein.ui.components.SkeinSegmentedRow
import io.github.xinghe98.skein.ui.components.SkeinStatusBannerPill
import io.github.xinghe98.skein.ui.components.SkeinTopBar
import io.github.xinghe98.skein.ui.components.StructuredQuestionTrayCard
import io.github.xinghe98.skein.ui.components.buildUniqueLazyKeys
import io.github.xinghe98.skein.ui.components.collectRecentPreviewArtifactPaths
import io.github.xinghe98.skein.ui.components.isPreviewableArtifactExtension
import io.github.xinghe98.skein.ui.components.skeinDisabledGrayscale
import io.github.xinghe98.skein.ui.components.skeinInsetGroupBorder
import io.github.xinghe98.skein.ui.components.skeinSegmentShape
import io.github.xinghe98.skein.ui.screens.review.WorkspaceArtifactPreviewModal
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import org.jetbrains.compose.ui.tooling.preview.Preview

private data class ApprovalArtifactPreviewTarget(
    val hostId: String,
    val projectId: String,
    val worktreeId: String,
    val filePath: String,
)

@Composable
fun ApprovalsScreen(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    onBack: () -> Unit = {},
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val uriHandler = LocalUriHandler.current
    val sessionsById = remember(uiState.sessions) { uiState.sessions.associateBy { it.id } }
    val projectsById = remember(uiState.projects) { uiState.projects.associateBy { it.id } }
    var activePreview by remember { mutableStateOf<ApprovalArtifactPreviewTarget?>(null) }

    val syncingHost = uiState.syncingHosts.firstOrNull()
    val syncProgress: Float? = syncingHost?.syncProgressFraction

    val listState = rememberLazyListState()
    val isAppLocked = uiState.isAppConnectionLocked
    val approvalKeys = remember(uiState.approvals) {
        buildUniqueLazyKeys(
            items = uiState.approvals,
            reservedKeys = setOf("approvals-sync-lockout", "approvals-empty", "approvals-section-header"),
        ) { idx, req ->
            "${req.sessionId}:${req.approvalId.ifBlank { "idx-$idx" }}"
        }
    }

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(SkeinTheme.paneCanvas)
            .navigationBarsPadding(),
    ) {
        SkeinTopBar(
            title = skeinString(SkeinStr.nav_approvals),
            subtitle = if (uiState.approvals.isNotEmpty()) {
                skeinString(SkeinStr.sidebar_needs_you_count, uiState.approvals.size)
            } else {
                null
            },
            navigationIcon = {
                SkeinBackButton(
                    onClick = onBack,
                    contentDescription = skeinString(SkeinStr.nav_back),
                )
            },
            actions = {
                SkeinPill(
                    label = "${uiState.approvals.size}",
                    accentColor = if (uiState.approvals.isNotEmpty()) tokens.statusApproval else tokens.statusDone,
                    monospace = true,
                )
            },
        )

        LazyColumn(
            state = listState,
            userScrollEnabled = !isAppLocked,
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth()
                .skeinDisabledGrayscale(disabled = isAppLocked),
            contentPadding = PaddingValues(
                top = 8.dp,
                bottom = 32.dp,
            ),
        ) {

            item(key = "approvals-sync-lockout") {
                AnimatedVisibility(
                    visible = uiState.isAnyHostSyncing,
                    enter = SkeinMotion.expandEnter(reducedMotion),
                    exit = SkeinMotion.collapseExit(reducedMotion),
                ) {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 16.dp, vertical = 6.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        SkeinStatusBannerPill(
                            text = skeinString(SkeinStr.approvals_syncing_lockout, uiState.syncProgressLabelArg),
                            containerColor = lerp(colors.surfaceInset, tokens.statusApproval, 0.16f),
                            contentColor = tokens.statusApproval,
                            modifier = Modifier.fillMaxWidth(),
                        )
                        if (syncProgress != null) {
                            LinearProgressIndicator(
                                progress = { syncProgress },
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = 8.dp)
                                    .height(4.dp)
                                    .clip(CircleShape),
                                color = tokens.statusApproval,
                                trackColor = tokens.sliderTrackBg,
                            )
                        } else {
                            LinearProgressIndicator(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = 8.dp)
                                    .height(4.dp)
                                    .clip(CircleShape),
                                color = tokens.statusApproval,
                                trackColor = tokens.sliderTrackBg,
                            )
                        }
                    }
                }
            }

            if (uiState.approvals.isEmpty()) {
                item(key = "approvals-empty") {
                    SkeinEmptyState(
                        icon = Icons.Outlined.GppGood,
                        title = skeinString(SkeinStr.approvals_empty_title),
                        body = skeinString(SkeinStr.approvals_empty_body),
                    )
                }
            } else {
                item(key = "approvals-section-header") {
                    SkeinSectionHeader(
                        title = skeinString(SkeinStr.timeline_pending_approval_title),
                        count = uiState.approvals.size,
                        accentColor = tokens.statusApproval,
                    )
                }

                itemsIndexed(
                    items = uiState.approvals,
                    key = { idx, _ -> approvalKeys[idx] },
                ) { index, req ->
                    val session = sessionsById[req.sessionId]
                    val sessionTitle = session?.title?.ifBlank { req.sessionId } ?: req.sessionId
                    val workspaceRoot = uiState.worktreeForSession(req.sessionId)?.path.orEmpty()
                        .ifBlank { session?.projectId?.let { projectsById[it]?.rootPath }.orEmpty() }
                    val boundary = actions.classifyApprovalBoundary(req, workspaceRoot)
                    val shape = skeinSegmentShape(
                        index = index,
                        count = uiState.approvals.size,
                        outer = 12.dp,
                        inner = 0.dp,
                    )

                    Box(
                        modifier = Modifier
                            .animateItem()
                            .padding(horizontal = 16.dp)
                            .skeinInsetGroupBorder(
                                index = index,
                                count = uiState.approvals.size,
                                outerRadius = 12.dp,
                                borderColor = tokens.hairlineBorder,
                            ),
                    ) {
                        if (req.isQuestion) {
                            val reqHostId = uiState.resolveHostId(session?.hostId.orEmpty())
                            val reqProjectId = session?.projectId.orEmpty()
                            val reqWorktreeId = session?.worktreeId.orEmpty()
                            val reqWorktree = uiState.worktreeForSession(req.sessionId)
                            val reqProject = reqProjectId.takeIf { it.isNotBlank() }?.let { projectsById[it] }
                            val reqDiffFiles = uiState.diffForSession(req.sessionId)?.files.orEmpty()
                            val reqWorktreeFiles = uiState.worktreeFiles[reqWorktreeId].orEmpty()
                            val reqTimeline = uiState.timelines[req.sessionId]
                            val reqWorkspaceArtifacts = uiState.artifactsForWorkspace(reqHostId, reqProjectId, reqWorktreeId)
                            val reqLinkContext = remember(
                                reqWorktree?.path,
                                reqProject?.rootPath,
                                reqDiffFiles,
                                reqWorktreeFiles,
                            ) {
                                MarkdownLinkContext(
                                    worktreeRootPath = reqWorktree?.path.orEmpty(),
                                    projectRootPath = reqProject?.rootPath.orEmpty(),
                                    diffFiles = reqDiffFiles,
                                    worktreeFiles = reqWorktreeFiles,
                                )
                            }
                            val reqRecentArtifacts = remember(
                                reqTimeline,
                                reqDiffFiles,
                                reqWorktreeFiles,
                                reqWorkspaceArtifacts,
                            ) {
                                collectRecentPreviewArtifactPaths(
                                    timeline = reqTimeline,
                                    diffFiles = reqDiffFiles,
                                    worktreeFiles = reqWorktreeFiles,
                                    workspaceArtifactPaths = reqWorkspaceArtifacts?.artifacts?.map { it.path }.orEmpty(),
                                )
                            }
                            val reqLoadImage: (suspend (String) -> ByteArray?)? = remember(
                                reqHostId,
                                reqProjectId,
                                reqWorktreeId,
                                actions,
                            ) {
                                if (reqHostId.isBlank()) {
                                    null
                                } else {
                                    { imgPath ->
                                        actions.onReadWorkspaceFileBytes(
                                            reqHostId,
                                            reqProjectId,
                                            reqWorktreeId,
                                            imgPath,
                                        )
                                    }
                                }
                            }
                            val reqOnLinkClick: (MarkdownLinkTarget) -> Unit = remember(
                                reqHostId,
                                reqProjectId,
                                reqWorktreeId,
                                uriHandler,
                                actions,
                            ) {
                                { target ->
                                    when (target) {
                                        is MarkdownLinkTarget.WebUrl -> runCatching { uriHandler.openUri(target.url) }
                                        is MarkdownLinkTarget.DeepLink -> actions.onHandleDeepLink(target.url)
                                        is MarkdownLinkTarget.AnchorLink -> Unit
                                        is MarkdownLinkTarget.FileLink -> {
                                            if (reqHostId.isNotBlank() && isPreviewableArtifactExtension(target.file.fileName)) {
                                                activePreview = ApprovalArtifactPreviewTarget(
                                                    hostId = reqHostId,
                                                    projectId = reqProjectId,
                                                    worktreeId = reqWorktreeId,
                                                    filePath = target.file.attachPath.ifBlank { target.file.displayPath },
                                                )
                                            }
                                        }
                                    }
                                }
                            }
                            SkeinSegmentedRow(
                                shape = shape,
                                showBottomDivider = index < uiState.approvals.lastIndex,
                            ) {
                                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                    Row(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .defaultMinSize(minHeight = 48.dp)
                                            .clip(RoundedCornerShape(8.dp))
                                            .clickable(onClick = { actions.onOpenThread(req.sessionId) })
                                            .padding(horizontal = 2.dp, vertical = 4.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                                    ) {
                                        Text(
                                            text = sessionTitle,
                                            color = colors.text,
                                            style = MaterialTheme.typography.titleMedium,
                                            fontWeight = FontWeight.SemiBold,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                            modifier = Modifier.weight(1f),
                                        )
                                        Icon(
                                            imageVector = Icons.AutoMirrored.Outlined.KeyboardArrowRight,
                                            contentDescription = null,
                                            tint = colors.textMuted,
                                            modifier = Modifier.size(18.dp),
                                        )
                                    }
                                    StructuredQuestionTrayCard(
                                        approval = req,
                                        isSyncing = uiState.isAnyHostSyncing,
                                        syncProgressLabel = uiState.syncProgressLabelArg,
                                        syncProgress = syncProgress,
                                        onSubmit = { answers -> actions.onRespondQuestion(req, answers, false) },
                                        onCancel = { actions.onRespondQuestion(req, emptyList(), true) },
                                        modifier = Modifier.fillMaxWidth(),
                                        linkContext = reqLinkContext,
                                        onLinkClick = reqOnLinkClick,
                                        onLoadWorkspaceImage = reqLoadImage,
                                        imageCacheScopeKey = "$reqHostId|$reqProjectId|$reqWorktreeId",
                                        recentArtifactPaths = reqRecentArtifacts,
                                        onPreviewArtifactPath = if (reqHostId.isNotBlank()) {
                                            { path ->
                                                activePreview = ApprovalArtifactPreviewTarget(
                                                    hostId = reqHostId,
                                                    projectId = reqProjectId,
                                                    worktreeId = reqWorktreeId,
                                                    filePath = path,
                                                )
                                            }
                                        } else {
                                            null
                                        },
                                    )
                                }
                            }
                        } else {
                            ApprovalQueueRow(
                                approval = req,
                                boundary = boundary,
                                sessionTitle = sessionTitle,
                                shape = shape,
                                showBottomDivider = index < uiState.approvals.lastIndex,
                                lockedForSync = uiState.isAnyHostSyncing,
                                onOpenThread = { actions.onOpenThread(req.sessionId) },
                                onRespond = { decision -> actions.onRespondApproval(req, decision) },
                            )
                        }
                    }
                }
            }
        }
    }

    val previewTarget = activePreview
    if (previewTarget != null) {
        WorkspaceArtifactPreviewModal(
            hostId = previewTarget.hostId,
            projectId = previewTarget.projectId,
            worktreeId = previewTarget.worktreeId,
            filePath = previewTarget.filePath,
            uiState = uiState,
            actions = actions,
            onDismiss = {
                activePreview = null
                actions.onClearTablePreview()
            },
            onLinkClick = { target ->
                when (target) {
                    is MarkdownLinkTarget.WebUrl -> runCatching { uriHandler.openUri(target.url) }
                    is MarkdownLinkTarget.DeepLink -> actions.onHandleDeepLink(target.url)
                    is MarkdownLinkTarget.AnchorLink -> Unit
                    is MarkdownLinkTarget.FileLink -> {
                        if (isPreviewableArtifactExtension(target.file.fileName)) {
                            activePreview = previewTarget.copy(
                                filePath = target.file.attachPath.ifBlank { target.file.displayPath },
                            )
                        }
                    }
                }
            },
        )
    }
}

internal fun resolveApprovalReasonStringKey(reasonCode: String): String? =
    when (reasonCode.trim().lowercase()) {
        "exec_outside_sandbox" -> SkeinStr.approvals_reason_exec_outside_sandbox
        "peer_wake", "peer_wake_approval" -> SkeinStr.approval_reason_peer_wake
        "peer_spawn", "peer_spawn_approval" -> SkeinStr.approval_reason_peer_spawn
        else -> null
    }

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ApprovalQueueRow(
    approval: ApprovalRequest,
    boundary: String,
    sessionTitle: String,
    shape: Shape,
    showBottomDivider: Boolean,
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
    val reasonDisplay = resolveApprovalReasonStringKey(approval.reasonCode)
        ?.let { skeinString(it) }
        ?: approval.reasonCode

    SkeinSegmentedRow(
        shape = shape,
        showBottomDivider = showBottomDivider,
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            // 7-Class RiskBoundaryBadge + Kind pill + Auto-approved pill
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
                    .defaultMinSize(minHeight = 44.dp)
                    .clip(RoundedCornerShape(8.dp))
                    .clickable(onClick = onOpenThread)
                    .padding(horizontal = 2.dp, vertical = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Text(
                    text = sessionTitle,
                    color = colors.text,
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                Icon(
                    imageVector = Icons.AutoMirrored.Outlined.KeyboardArrowRight,
                    contentDescription = null,
                    tint = colors.textMuted,
                    modifier = Modifier.size(18.dp),
                )
            }

            if (approval.command.isNotBlank()) {
                Surface(
                    modifier = Modifier.fillMaxWidth(),
                    shape = RoundedCornerShape(10.dp),
                    color = colors.surfaceInset,
                    border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                ) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .horizontalScroll(rememberScrollState())
                            .padding(horizontal = 12.dp, vertical = 10.dp),
                    ) {
                        SelectionContainer {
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
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(10.dp))
                        .background(colors.surfaceInset)
                        .padding(horizontal = 12.dp, vertical = 9.dp),
                    verticalArrangement = Arrangement.spacedBy(3.dp),
                ) {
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
                    shape = RoundedCornerShape(10.dp),
                    color = colors.surfaceInset,
                    border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                ) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .horizontalScroll(rememberScrollState())
                            .padding(horizontal = 12.dp, vertical = 10.dp),
                    ) {
                        SelectionContainer {
                            Column {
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
            }

            BoxWithConstraints(modifier = Modifier.fillMaxWidth()) {
                val stackNarrow = maxWidth < 380.dp
                val approveOnceBtn: @Composable (Modifier) -> Unit = { btnMod ->
                    ApprovalTonalPillButton(
                        label = skeinString(SkeinStr.approvals_approve_once),
                        enabled = !lockedForSync,
                        containerColor = tokens.primaryBtnBg,
                        contentColor = tokens.primaryBtnText,
                        onClick = {
                            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                            onRespond(ProtocolConstants.DECISION_APPROVE_ONCE)
                        },
                        modifier = btnMod,
                    )
                }
                val approveSessionBtn: @Composable (Modifier) -> Unit = { btnMod ->
                    ApprovalTonalPillButton(
                        label = skeinString(SkeinStr.approvals_approve_session),
                        enabled = !lockedForSync,
                        containerColor = tokens.secondaryBtnBg,
                        contentColor = colors.text,
                        onClick = {
                            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                            onRespond(ProtocolConstants.DECISION_APPROVE_SESSION)
                        },
                        modifier = btnMod,
                    )
                }
                val denyBtn: @Composable (Modifier) -> Unit = { btnMod ->
                    ApprovalTonalPillButton(
                        label = skeinString(SkeinStr.approvals_deny),
                        enabled = !lockedForSync,
                        containerColor = lerp(colors.surfaceInset, colors.badgeDeletion, 0.14f),
                        contentColor = colors.badgeDeletion,
                        onClick = {
                            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                            onRespond(ProtocolConstants.DECISION_DENY)
                        },
                        modifier = btnMod,
                    )
                }
                if (stackNarrow) {
                    Column(
                        modifier = Modifier.fillMaxWidth(),
                        verticalArrangement = Arrangement.spacedBy(Space2),
                    ) {
                        approveOnceBtn(Modifier.fillMaxWidth())
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(Space2),
                        ) {
                            approveSessionBtn(Modifier.weight(1f))
                            denyBtn(Modifier.weight(1f))
                        }
                    }
                } else {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(Space2),
                    ) {
                        approveOnceBtn(Modifier.weight(1f))
                        approveSessionBtn(Modifier.weight(1f))
                        denyBtn(Modifier.weight(1f))
                    }
                }
            }
        }
    }
}

@Composable
private fun ApprovalTonalPillButton(
    label: String,
    enabled: Boolean,
    containerColor: Color,
    contentColor: Color,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    SkeinCompactSurface(
        onClick = onClick,
        enabled = enabled,
        shape = RoundedCornerShape(9.dp),
        color = containerColor,
        contentColor = contentColor,
        modifier = modifier.alpha(if (enabled) 1f else 0.45f),
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = 34.dp)
                .padding(horizontal = 10.dp, vertical = 6.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = label,
                style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.5.sp),
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                softWrap = false,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Preview
@Composable
private fun ApprovalsScreenPreview() {
    val state = remember { DemoPreviewBridgeClient().state }.collectAsState().value
    val snap = state.snapshot
    SkeinThemeProvider(themeId = SkeinThemeId.DUSK_DARK) {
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
