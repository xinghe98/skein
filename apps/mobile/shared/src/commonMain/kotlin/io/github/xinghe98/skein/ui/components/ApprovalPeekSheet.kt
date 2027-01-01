package io.github.xinghe98.skein.ui.components

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowLeft
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowRight
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.i18n.LocalSkeinLocale
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.IsoTimeParser
import io.github.xinghe98.skein.platform.currentEpochMillis
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.formatElapsedCompact
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.screens.review.WorkspaceArtifactPreviewModal
import io.github.xinghe98.skein.ui.theme.LocalSkeinAnimationsActive
import io.github.xinghe98.skein.ui.theme.RadiusLG
import io.github.xinghe98.skein.ui.theme.RadiusMD
import io.github.xinghe98.skein.ui.theme.RadiusSM
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.Space4
import io.github.xinghe98.skein.ui.theme.SpaceTight
import kotlinx.coroutines.delay

/**
 * Quiet, dismissible cross-session approval Peek chip rendered inside a thread when another
 * session has unresolved pending approvals. Tapping opens [ApprovalPeekSheet] without leaving
 * the current thread.
 */
@Composable
fun CrossSessionApprovalPeekChip(
    count: Int,
    onOpenPeek: () -> Unit,
    onDismiss: () -> Unit,
    modifier: Modifier = Modifier,
) {
    if (count <= 0) return
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val badgeCd = skeinString(SkeinStr.approval_peek_badge_cd, count)

    Surface(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = Space3, vertical = Space1),
        shape = RoundedCornerShape(RadiusLG),
        color = lerp(SkeinTheme.cardBg, tokens.statusApproval, 0.08f),
        border = BorderStroke(0.5.dp, tokens.statusApproval.copy(alpha = 0.42f)),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 48.dp)
                .clickable(role = Role.Button, onClick = onOpenPeek)
                .semantics { contentDescription = badgeCd }
                .padding(start = Space3, end = Space1),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(Space2),
        ) {
            Box(
                modifier = Modifier
                    .size(7.dp)
                    .clip(CircleShape)
                    .background(tokens.statusApproval),
            )
            Text(
                text = skeinString(SkeinStr.approval_peek_other_session),
                color = colors.text,
                style = MaterialTheme.typography.bodySmall,
                fontWeight = FontWeight.Medium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            Box(
                modifier = Modifier
                    .clip(RoundedCornerShape(RadiusSM))
                    .background(lerp(colors.surfaceInset, tokens.statusApproval, 0.16f))
                    .padding(horizontal = 6.dp, vertical = 2.dp),
            ) {
                Text(
                    text = count.toString(),
                    color = tokens.statusApproval,
                    style = MaterialTheme.typography.labelSmall.copy(
                        fontWeight = FontWeight.SemiBold,
                        fontFeatureSettings = "tnum",
                    ),
                    maxLines = 1,
                    softWrap = false,
                )
            }
            Box(
                modifier = Modifier
                    .size(48.dp)
                    .clip(RoundedCornerShape(RadiusMD))
                    .clickable(role = Role.Button, onClick = onDismiss),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    imageVector = Icons.Outlined.Close,
                    contentDescription = skeinString(SkeinStr.common_dismiss),
                    tint = colors.textMuted,
                    modifier = Modifier.size(16.dp),
                )
            }
        }
    }
}

/**
 * Cross-session approval & question Peek bottom sheet allowing users to inspect, approve,
 * deny, answer, or defer pending approvals from any session without losing their place in
 * the active thread. Auto-closes when the non-deferred queue empties.
 */
private data class PeekArtifactPreviewTarget(
    val hostId: String,
    val projectId: String,
    val worktreeId: String,
    val filePath: String,
)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ApprovalPeekSheet(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    onDismiss: () -> Unit,
    questionDrafts: MutableMap<String, QuestionDraftState>? = null,
) {
    val queue = uiState.peekApprovalQueue
    if (queue.isEmpty()) {
        LaunchedEffect(Unit) { onDismiss() }
        return
    }

    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val localeTag = LocalSkeinLocale.current
    val haptics = LocalHapticFeedback.current
    val uriHandler = LocalUriHandler.current
    val safeIndex = uiState.peekIndex.coerceIn(0, queue.lastIndex)
    val current = queue[safeIndex]
    val session = remember(uiState.sessions, current.sessionId) {
        uiState.findSession(current.sessionId)
    }
    val sessionTitle = session?.title?.ifBlank { current.sessionId } ?: current.sessionId
    val projectRoot = remember(uiState.projects, session?.projectId) {
        session?.projectId?.let { pid -> uiState.projects.firstOrNull { it.id == pid }?.rootPath }.orEmpty()
    }
    val reqWorktree = uiState.worktreeForSession(current.sessionId)
    val workspaceRoot = reqWorktree?.path.orEmpty().ifBlank { projectRoot }
    val boundary = actions.classifyApprovalBoundary(current, workspaceRoot)
    val isSyncing = uiState.isHostSyncingForSession(current.sessionId)
    val syncingHost = uiState.syncingHosts.firstOrNull()
    val syncProgress: Float? = syncingHost?.syncProgressFraction

    val reqHostId = uiState.resolveHostId(session?.hostId.orEmpty())
    val reqProjectId = session?.projectId.orEmpty()
    val reqWorktreeId = session?.worktreeId.orEmpty()
    val reqDiffFiles = uiState.diffForSession(current.sessionId)?.files.orEmpty()
    val reqWorktreeFiles = uiState.worktreeFiles[reqWorktreeId].orEmpty()
    val reqTimeline = uiState.timelines[current.sessionId]
    val reqWorkspaceArtifacts = uiState.artifactsForWorkspace(reqHostId, reqProjectId, reqWorktreeId)
    var activePreview by remember { mutableStateOf<PeekArtifactPreviewTarget?>(null) }

    val reqLinkContext = remember(reqWorktree?.path, projectRoot, reqDiffFiles, reqWorktreeFiles) {
        MarkdownLinkContext(
            worktreeRootPath = reqWorktree?.path.orEmpty(),
            projectRootPath = projectRoot,
            diffFiles = reqDiffFiles,
            worktreeFiles = reqWorktreeFiles,
        )
    }
    val reqRecentArtifacts = remember(reqTimeline, reqDiffFiles, reqWorktreeFiles, reqWorkspaceArtifacts) {
        collectRecentPreviewArtifactPaths(
            timeline = reqTimeline,
            diffFiles = reqDiffFiles,
            worktreeFiles = reqWorktreeFiles,
            workspaceArtifactPaths = reqWorkspaceArtifacts?.artifacts?.map { it.path }.orEmpty(),
        )
    }
    val reqLoadImage: (suspend (String) -> ByteArray?)? = remember(reqHostId, reqProjectId, reqWorktreeId, actions) {
        if (reqHostId.isBlank()) {
            null
        } else {
            { imgPath ->
                actions.onReadWorkspaceFileBytes(reqHostId, reqProjectId, reqWorktreeId, imgPath)
            }
        }
    }
    val reqOnLinkClick: (MarkdownLinkTarget) -> Unit = remember(reqHostId, reqProjectId, reqWorktreeId, uriHandler, actions) {
        { target ->
            when (target) {
                is MarkdownLinkTarget.WebUrl -> runCatching { uriHandler.openUri(target.url) }
                is MarkdownLinkTarget.DeepLink -> actions.onHandleDeepLink(target.url)
                is MarkdownLinkTarget.AnchorLink -> Unit
                is MarkdownLinkTarget.FileLink -> {
                    if (reqHostId.isNotBlank() && isPreviewableArtifactExtension(target.file.fileName)) {
                        activePreview = PeekArtifactPreviewTarget(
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

    val animationsActive = LocalSkeinAnimationsActive.current
    var nowMs by remember(current.approvalId) { mutableLongStateOf(currentEpochMillis()) }
    LaunchedEffect(current.approvalId, animationsActive) {
        if (!animationsActive) return@LaunchedEffect
        nowMs = currentEpochMillis()
        while (true) {
            delay(5_000L)
            nowMs = currentEpochMillis()
        }
    }
    val createdMs = remember(current.createdAt) { IsoTimeParser.parseEpochMillis(current.createdAt) }
    val waitingText = remember(createdMs, nowMs, localeTag) {
        if (createdMs != null) {
            val elapsed = (nowMs - createdMs).coerceAtLeast(0L)
            skeinString(
                localeTag,
                SkeinStr.approval_waiting_elapsed,
                formatElapsedCompact(elapsed, SkeinStringCatalog, localeTag),
            )
        } else {
            ""
        }
    }

    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = SkeinTheme.elevatedBg,
        contentColor = colors.text,
        dragHandle = { BottomSheetDefaults.DragHandle(color = colors.borderControl) },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .padding(horizontal = Space4)
                .padding(bottom = Space4),
            verticalArrangement = Arrangement.spacedBy(Space3),
        ) {
            // Header: title + 1/N counter + Prev/Next navigation
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(Space2),
            ) {
                Text(
                    text = skeinString(SkeinStr.approval_peek_title),
                    color = colors.text,
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                Box(
                    modifier = Modifier
                        .clip(RoundedCornerShape(RadiusSM))
                        .background(lerp(colors.surfaceInset, tokens.statusApproval, 0.14f))
                        .padding(horizontal = 8.dp, vertical = 3.dp),
                ) {
                    Text(
                        text = skeinString(SkeinStr.approval_peek_counter, safeIndex + 1, queue.size),
                        color = tokens.statusApproval,
                        style = MaterialTheme.typography.labelMedium.copy(
                            fontWeight = FontWeight.SemiBold,
                            fontFeatureSettings = "tnum",
                        ),
                        maxLines = 1,
                        softWrap = false,
                    )
                }
                if (queue.size > 1) {
                    Row(horizontalArrangement = Arrangement.spacedBy(Space1)) {
                        Box(
                            modifier = Modifier
                                .size(48.dp)
                                .clip(RoundedCornerShape(RadiusMD))
                                .clickable(role = Role.Button, onClick = actions.onPrevPeekApproval),
                            contentAlignment = Alignment.Center,
                        ) {
                            Icon(
                                imageVector = Icons.AutoMirrored.Outlined.KeyboardArrowLeft,
                                contentDescription = skeinString(SkeinStr.approval_peek_prev),
                                tint = colors.text,
                                modifier = Modifier.size(20.dp),
                            )
                        }
                        Box(
                            modifier = Modifier
                                .size(48.dp)
                                .clip(RoundedCornerShape(RadiusMD))
                                .clickable(role = Role.Button, onClick = actions.onNextPeekApproval),
                            contentAlignment = Alignment.Center,
                        ) {
                            Icon(
                                imageVector = Icons.AutoMirrored.Outlined.KeyboardArrowRight,
                                contentDescription = skeinString(SkeinStr.approval_peek_next),
                                tint = colors.text,
                                modifier = Modifier.size(20.dp),
                            )
                        }
                    }
                }
            }

            // Owning session header + Open session jump button
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(RadiusMD))
                    .background(colors.surfaceInset)
                    .padding(horizontal = Space3, vertical = SpaceTight),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(Space2),
            ) {
                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Text(
                        text = sessionTitle,
                        color = colors.text,
                        style = MaterialTheme.typography.titleSmall,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    if (waitingText.isNotEmpty()) {
                        Text(
                            text = waitingText,
                            color = colors.textMuted,
                            style = MaterialTheme.typography.labelSmall.copy(fontFeatureSettings = "tnum"),
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }
                SkeinCompactSurface(
                    onClick = actions.onOpenPeekedSession,
                    shape = RoundedCornerShape(RadiusMD),
                    color = tokens.secondaryBtnBg,
                    contentColor = colors.text,
                ) {
                    Box(
                        modifier = Modifier
                            .defaultMinSize(minHeight = 30.dp)
                            .padding(horizontal = 10.dp, vertical = 5.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = skeinString(SkeinStr.approval_peek_open_session),
                            style = MaterialTheme.typography.labelMedium,
                            fontWeight = FontWeight.Medium,
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }
            }

            // Approval or structured question payload
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .weight(1f, fill = false)
                    .verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(Space2),
            ) {
                if (current.isQuestion) {
                    StructuredQuestionTrayCard(
                        approval = current,
                        isSyncing = isSyncing,
                        syncProgressLabel = uiState.syncProgressLabelArg,
                        syncProgress = syncProgress,
                        onSubmit = { answers ->
                            questionDrafts?.remove(current.approvalId)
                            actions.onRespondQuestion(current, answers, false)
                        },
                        onCancel = {
                            questionDrafts?.remove(current.approvalId)
                            actions.onRespondQuestion(current, emptyList(), true)
                        },
                        modifier = Modifier.fillMaxWidth(),
                        linkContext = reqLinkContext,
                        onLinkClick = reqOnLinkClick,
                        onLoadWorkspaceImage = reqLoadImage,
                        imageCacheScopeKey = "$reqHostId|$reqProjectId|$reqWorktreeId",
                        recentArtifactPaths = reqRecentArtifacts,
                        onPreviewArtifactPath = if (reqHostId.isNotBlank()) {
                            { path ->
                                activePreview = PeekArtifactPreviewTarget(
                                    hostId = reqHostId,
                                    projectId = reqProjectId,
                                    worktreeId = reqWorktreeId,
                                    filePath = path,
                                )
                            }
                        } else {
                            null
                        },
                        questionDrafts = questionDrafts,
                    )
                } else {
                    val targetLabel = current.command.ifBlank { current.filePath }.ifBlank { current.kind }
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                    ) {
                        RiskBoundaryBadge(boundary = boundary)
                        Text(
                            text = targetLabel,
                            color = colors.text,
                            style = SkeinTypographyTokens.monoSmall,
                            fontWeight = FontWeight.Medium,
                            maxLines = 2,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f),
                        )
                    }

                    ApprovalInlineDetailsWell(approval = current)

                    if (isSyncing) {
                        Column(verticalArrangement = Arrangement.spacedBy(Space1)) {
                            Text(
                                text = skeinString(SkeinStr.approvals_syncing_lockout, uiState.syncProgressLabelArg),
                                color = tokens.statusApproval,
                                style = MaterialTheme.typography.bodySmall,
                            )
                            if (syncProgress != null) {
                                LinearProgressIndicator(
                                    progress = { syncProgress },
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .height(4.dp)
                                        .clip(CircleShape),
                                    color = tokens.statusApproval,
                                    trackColor = tokens.hairlineBorder,
                                )
                            } else {
                                LinearProgressIndicator(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .height(4.dp)
                                        .clip(CircleShape),
                                    color = tokens.statusApproval,
                                    trackColor = tokens.hairlineBorder,
                                )
                            }
                        }
                    }

                    BoxWithConstraints(modifier = Modifier.fillMaxWidth()) {
                        val stackNarrow = maxWidth < 380.dp
                        val approveOnceBtn: @Composable (Modifier) -> Unit = { btnMod ->
                            SkeinCompactSurface(
                                onClick = {
                                    haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                                    actions.onRespondApproval(current, ProtocolConstants.DECISION_APPROVE_ONCE)
                                },
                                enabled = !isSyncing,
                                modifier = btnMod.alpha(if (isSyncing) 0.5f else 1f),
                                shape = RoundedCornerShape(RadiusMD),
                                color = tokens.primaryBtnBg,
                                contentColor = tokens.primaryBtnText,
                            ) {
                                Box(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .defaultMinSize(minHeight = 38.dp)
                                        .padding(horizontal = 10.dp, vertical = 7.dp),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Text(
                                        text = skeinString(SkeinStr.approvals_approve_once),
                                        style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.5.sp),
                                        fontWeight = FontWeight.SemiBold,
                                        maxLines = 1,
                                        softWrap = false,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                            }
                        }
                        val approveSessionBtn: @Composable (Modifier) -> Unit = { btnMod ->
                            SkeinCompactSurface(
                                onClick = {
                                    haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                                    actions.onRespondApproval(current, ProtocolConstants.DECISION_APPROVE_SESSION)
                                },
                                enabled = !isSyncing,
                                modifier = btnMod,
                                shape = RoundedCornerShape(RadiusMD),
                                color = tokens.secondaryBtnBg,
                                contentColor = if (isSyncing) colors.textMuted else colors.text,
                            ) {
                                Box(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .defaultMinSize(minHeight = 38.dp)
                                        .padding(horizontal = 10.dp, vertical = 7.dp),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Text(
                                        text = skeinString(SkeinStr.approvals_approve_session),
                                        style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.5.sp),
                                        maxLines = 1,
                                        softWrap = false,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                            }
                        }
                        val denyBtn: @Composable (Modifier) -> Unit = { btnMod ->
                            SkeinCompactSurface(
                                onClick = {
                                    haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                                    actions.onRespondApproval(current, ProtocolConstants.DECISION_DENY)
                                },
                                enabled = !isSyncing,
                                modifier = btnMod,
                                shape = RoundedCornerShape(RadiusMD),
                                color = lerp(colors.surfaceInset, tokens.statusFailed, 0.14f),
                                contentColor = if (isSyncing) colors.textMuted else tokens.statusFailed,
                            ) {
                                Box(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .defaultMinSize(minHeight = 38.dp)
                                        .padding(horizontal = 10.dp, vertical = 7.dp),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Text(
                                        text = skeinString(SkeinStr.approvals_deny),
                                        style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.5.sp),
                                        fontWeight = FontWeight.Medium,
                                        maxLines = 1,
                                        softWrap = false,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                            }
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

            // Footer: Defer + Close
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(Space2),
            ) {
                SkeinCompactSurface(
                    onClick = actions.onDeferCurrentPeekApproval,
                    shape = RoundedCornerShape(RadiusMD),
                    color = tokens.secondaryBtnBg,
                    contentColor = colors.text,
                ) {
                    Box(
                        modifier = Modifier
                            .defaultMinSize(minHeight = 36.dp)
                            .padding(horizontal = 14.dp, vertical = 6.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = skeinString(SkeinStr.approval_peek_defer),
                            style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.5.sp),
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }
                Spacer(modifier = Modifier.weight(1f))
                SkeinCompactSurface(
                    onClick = onDismiss,
                    shape = RoundedCornerShape(RadiusMD),
                    color = colors.surfaceInset,
                    contentColor = colors.textMuted,
                ) {
                    Box(
                        modifier = Modifier
                            .defaultMinSize(minHeight = 36.dp)
                            .padding(horizontal = 14.dp, vertical = 6.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = skeinString(SkeinStr.common_close),
                            style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.5.sp),
                            maxLines = 1,
                            softWrap = false,
                        )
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
