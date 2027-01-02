package io.github.xinghe98.skein.ui.screens.review

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTransformGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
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
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.OpenInNew
import androidx.compose.material.icons.outlined.BrokenImage
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.DataObject
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.FolderOpen
import androidx.compose.material.icons.outlined.History
import androidx.compose.material.icons.outlined.Image
import androidx.compose.material.icons.outlined.PictureAsPdf
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Restore
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.outlined.Share
import androidx.compose.material.icons.outlined.Slideshow
import androidx.compose.material.icons.outlined.TableChart
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material.icons.outlined.ZoomIn
import androidx.compose.material.icons.outlined.ZoomOut
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import io.github.xinghe98.skein.i18n.SkeinStr
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import io.github.xinghe98.skein.i18n.UiMessageSpec
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.WorkspaceImageBitmapCache
import io.github.xinghe98.skein.platform.rememberPlatformClipboard
import io.github.xinghe98.skein.platform.rememberPlatformFileSharer
import io.github.xinghe98.skein.protocol.ArtifactInfo
import io.github.xinghe98.skein.protocol.MarkdownTableDto
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.WorkspaceBackupEntry
import io.github.xinghe98.skein.protocol.WorkspaceTablePreview
import io.github.xinghe98.skein.state.SkeinToastTone
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.MarkdownLinkContext
import io.github.xinghe98.skein.ui.components.MarkdownLinkTarget
import io.github.xinghe98.skein.ui.components.MarkdownText
import io.github.xinghe98.skein.ui.components.SkeinActionPill
import io.github.xinghe98.skein.ui.components.SkeinCompactSurface
import io.github.xinghe98.skein.ui.components.SkeinEmptyState
import io.github.xinghe98.skein.ui.components.SkeinIconTile
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinSegmentedGroup
import io.github.xinghe98.skein.ui.components.SkeinSegmentedRow
import io.github.xinghe98.skein.ui.components.SkeinTonalCircleButton
import io.github.xinghe98.skein.ui.components.buildUniqueLazyKeys
import io.github.xinghe98.skein.ui.components.fileExtensionLower
import io.github.xinghe98.skein.ui.components.formatFileSizeBytes
import io.github.xinghe98.skein.ui.components.guessMimeTypeForPath
import io.github.xinghe98.skein.ui.components.isDocumentPreviewExtension
import io.github.xinghe98.skein.ui.components.isImageExtension
import io.github.xinghe98.skein.ui.components.isSpreadsheetExtension
import io.github.xinghe98.skein.ui.components.skeinOutlinedButtonColors
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.mobileUiCacheClearEpoch
import io.github.xinghe98.skein.ui.theme.LocalSkeinAnimationsActive
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay

private val ARTIFACT_FILTER_CATEGORIES = listOf(
    "" to SkeinStr.artifacts_filter_all,
    ProtocolConstants.ARTIFACT_CATEGORY_SPREADSHEET to SkeinStr.artifacts_filter_spreadsheet,
    ProtocolConstants.ARTIFACT_CATEGORY_DOCUMENT to SkeinStr.artifacts_filter_document,
    ProtocolConstants.ARTIFACT_CATEGORY_PRESENTATION to SkeinStr.artifacts_filter_presentation,
    ProtocolConstants.ARTIFACT_CATEGORY_PDF to SkeinStr.artifacts_filter_pdf,
    ProtocolConstants.ARTIFACT_CATEGORY_IMAGE to SkeinStr.artifacts_filter_image,
)

@Composable
fun ArtifactsPane(
    sessionId: String,
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val fileSharer = rememberPlatformFileSharer()

    val session = remember(uiState.sessions, uiState.archivedSessions, sessionId) {
        uiState.findSession(sessionId)
    }
    val hostId = uiState.resolveHostId(session?.hostId.orEmpty())
    val projectId = session?.projectId.orEmpty()
    val worktreeId = session?.worktreeId.orEmpty()
    val canLoad = hostId.isNotBlank() && (projectId.isNotBlank() || worktreeId.isNotBlank())

    var searchQuery by rememberSaveable(sessionId) { mutableStateOf("") }
    var selectedCategory by rememberSaveable(sessionId) { mutableStateOf("") }
    var previewFilePath by rememberSaveable(sessionId) { mutableStateOf<String?>(null) }
    var backupsFilePath by rememberSaveable(sessionId) { mutableStateOf<String?>(null) }
    var downloadingPath by remember(sessionId) { mutableStateOf<String?>(null) }

    LaunchedEffect(hostId, projectId, worktreeId, selectedCategory, searchQuery) {
        if (canLoad) {
            actions.onLoadWorkspaceArtifacts(hostId, projectId, worktreeId, searchQuery, selectedCategory)
        }
    }

    val artifactsResult = uiState.artifactsForWorkspace(hostId, projectId, worktreeId)
    val artifacts = remember(artifactsResult, searchQuery, selectedCategory) {
        val raw = artifactsResult?.artifacts.orEmpty()
        val q = searchQuery.trim()
        raw.filter { item ->
            val catOk = selectedCategory.isBlank() || item.category.equals(selectedCategory, ignoreCase = true)
            val qOk = q.isEmpty() ||
                item.name.contains(q, ignoreCase = true) ||
                item.path.contains(q, ignoreCase = true)
            catOk && qOk
        }
    }
    val artifactKeys = remember(artifacts) {
        buildUniqueLazyKeys(artifacts) { idx, it ->
            it.path.ifBlank { "artifact-$idx" }
        }
    }
    val backupsList = uiState.backupsForWorkspace(hostId, projectId, worktreeId)

    val triggerOpenOrShare: (ArtifactInfo, Boolean) -> Unit = { artifact, shareOnly ->
        downloadingPath = artifact.path
        actions.onDownloadWorkspaceFile(hostId, projectId, worktreeId, artifact.path) { res ->
            downloadingPath = null
            res.onSuccess { (meta, bytes) ->
                val name = meta.name.ifBlank { artifact.name.ifBlank { artifact.path.substringAfterLast('/') } }
                val mime = meta.mimeType.ifBlank { artifact.mimeType.ifBlank { guessMimeTypeForPath(name) } }
                fileSharer.openOrShareFile(
                    fileName = name,
                    mimeType = mime,
                    bytes = bytes,
                    shareOnly = shareOnly,
                ).onFailure {
                    actions.onShowToast(
                        UiMessageSpec.StringKeySpec(SkeinStr.file_share_failed),
                        SkeinToastTone.DANGER,
                    )
                }
            }.onFailure { err ->
                val errSpec = err.message?.takeIf { it.isNotBlank() }
                    ?.let { UiMessageSpec.PlainText(it) }
                    ?: UiMessageSpec.StringKeySpec(SkeinStr.file_share_failed)
                actions.onShowToast(errSpec, SkeinToastTone.DANGER)
            }
        }
    }

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(colors.background),
    ) {
        // Search bar + Refresh + Backups button
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp, vertical = 4.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Surface(
                    shape = RoundedCornerShape(8.dp),
                    color = colors.surfaceHover,
                    border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                    modifier = Modifier
                        .weight(1f)
                        .height(34.dp),
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxSize()
                            .padding(start = 8.dp, end = 4.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(5.dp),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.Search,
                            contentDescription = null,
                            tint = colors.textMuted,
                            modifier = Modifier.size(15.dp),
                        )
                        Box(
                            modifier = Modifier.weight(1f),
                            contentAlignment = Alignment.CenterStart,
                        ) {
                            if (searchQuery.isEmpty()) {
                                Text(
                                    text = skeinString(SkeinStr.artifacts_search_placeholder),
                                    style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.5.sp),
                                    color = colors.textMuted,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                            BasicTextField(
                                value = searchQuery,
                                onValueChange = { searchQuery = it },
                                singleLine = true,
                                textStyle = MaterialTheme.typography.bodySmall.copy(
                                    fontSize = 12.5.sp,
                                    color = colors.text,
                                ),
                                cursorBrush = SolidColor(colors.activeControlTint),
                                modifier = Modifier.fillMaxWidth(),
                            )
                        }
                        if (searchQuery.isNotEmpty()) {
                            SkeinTonalCircleButton(
                                icon = Icons.Outlined.Close,
                                contentDescription = skeinString(SkeinStr.common_clear),
                                onClick = { searchQuery = "" },
                                size = 24.dp,
                                iconSize = 13.dp,
                                containerColor = Color.Transparent,
                                contentColor = colors.textMuted,
                            )
                        }
                    }
                }

                if (canLoad) {
                    SkeinTonalCircleButton(
                        icon = Icons.Outlined.History,
                        contentDescription = skeinString(SkeinStr.artifacts_action_backups),
                        onClick = {
                            actions.onLoadWorkspaceBackups(hostId, projectId, worktreeId, "")
                            backupsFilePath = ""
                        },
                        size = 28.dp,
                        iconSize = 14.dp,
                        minTouchTarget = 36.dp,
                    )
                    SkeinTonalCircleButton(
                        icon = Icons.Outlined.Refresh,
                        contentDescription = skeinString(SkeinStr.common_refresh),
                        onClick = {
                            actions.onLoadWorkspaceArtifacts(hostId, projectId, worktreeId, searchQuery, selectedCategory)
                        },
                        size = 28.dp,
                        iconSize = 14.dp,
                        minTouchTarget = 36.dp,
                    )
                }
            }

            // Category filter pills
            LazyRow(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                items(ARTIFACT_FILTER_CATEGORIES, key = { it.first.ifEmpty { "all" } }) { (catId, labelKey) ->
                    SkeinActionPill(
                        label = skeinString(labelKey),
                        selected = selectedCategory == catId,
                        onClick = { selectedCategory = catId },
                    )
                }
            }
        }

        if (uiState.artifactsLoading && artifacts.isEmpty()) {
            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
                contentAlignment = Alignment.Center,
            ) {
                CircularProgressIndicator(
                    modifier = Modifier.size(26.dp),
                    strokeWidth = 2.5.dp,
                    color = colors.activeControlTint,
                )
            }
        } else if (artifacts.isEmpty()) {
            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
                contentAlignment = Alignment.Center,
            ) {
                SkeinEmptyState(
                    icon = Icons.Outlined.FolderOpen,
                    title = skeinString(SkeinStr.artifacts_empty_title),
                    body = skeinString(SkeinStr.artifacts_empty_body),
                )
            }
        } else {
            LazyColumn(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                itemsIndexed(artifacts, key = { idx, _ -> artifactKeys[idx] }) { _, artifact ->
                    ArtifactDeliverableCard(
                        artifact = artifact,
                        isDownloading = downloadingPath == artifact.path,
                        onPreview = { previewFilePath = artifact.path },
                        onOpen = { triggerOpenOrShare(artifact, false) },
                        onShare = { triggerOpenOrShare(artifact, true) },
                        onBackups = {
                            actions.onLoadWorkspaceBackups(hostId, projectId, worktreeId, artifact.path)
                            backupsFilePath = artifact.path
                        },
                    )
                }
            }
        }
    }

    val activePreviewPath = previewFilePath
    if (activePreviewPath != null && canLoad) {
        WorkspaceArtifactPreviewModal(
            hostId = hostId,
            projectId = projectId,
            worktreeId = worktreeId,
            filePath = activePreviewPath,
            uiState = uiState,
            actions = actions,
            onDismiss = {
                previewFilePath = null
                actions.onClearTablePreview()
            },
        )
    }

    val activeBackupFilter = backupsFilePath
    if (activeBackupFilter != null && canLoad) {
        val visibleBackups = remember(backupsList, activeBackupFilter) {
            val base = if (activeBackupFilter.isBlank()) backupsList
            else backupsList.filter { it.originalPath == activeBackupFilter }
            val seenIds = HashSet<String>()
            base.filter { it.id.isBlank() || seenIds.add(it.id) }
        }
        WorkspaceBackupsSheet(
            backups = visibleBackups,
            onRestore = { entry ->
                actions.onRestoreWorkspaceBackup(hostId, projectId, worktreeId, entry.id)
                val targetName = entry.originalPath.substringAfterLast('/').ifBlank { entry.originalPath }
                actions.onShowToast(
                    UiMessageSpec.StringKeySpec(SkeinStr.backups_restored_toast, listOf(targetName)),
                    SkeinToastTone.SUCCESS,
                )
                backupsFilePath = null
            },
            onDismiss = { backupsFilePath = null },
        )
    }
}

@Composable
private fun ArtifactDeliverableCard(
    artifact: ArtifactInfo,
    isDownloading: Boolean,
    onPreview: () -> Unit,
    onOpen: () -> Unit,
    onShare: () -> Unit,
    onBackups: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val displayName = artifact.name.ifBlank { artifact.path.substringAfterLast('/') }
    val dirPath = artifact.path.substringBeforeLast('/', "")
    val categoryIcon = artifactCategoryIcon(artifact.category, displayName)
    val categoryLabel = artifactCategoryLabel(artifact.category)
    val canInlinePreview = artifact.previewable ||
        isSpreadsheetExtension(displayName) ||
        isImageExtension(displayName) ||
        isDocumentPreviewExtension(displayName)

    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(12.dp),
        color = SkeinTheme.cardBg,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(12.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clickable(role = Role.Button) {
                        if (canInlinePreview) onPreview() else onOpen()
                    },
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                SkeinIconTile(
                    icon = categoryIcon,
                    tint = colors.activeControlTint,
                    size = 36.dp,
                    iconSize = 18.dp,
                    cornerRadius = 9.dp,
                )
                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Text(
                        text = displayName,
                        color = colors.text,
                        style = MaterialTheme.typography.titleSmall,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    val metaParts = buildList {
                        if (dirPath.isNotEmpty() && dirPath != displayName) add(dirPath)
                        if (artifact.sizeBytes > 0L) add(formatFileSizeBytes(artifact.sizeBytes))
                        if (artifact.modifiedAt.isNotBlank()) add(artifact.modifiedAt.take(16).replace('T', ' '))
                    }.joinToString(" · ")
                    if (metaParts.isNotEmpty()) {
                        Text(
                            text = metaParts,
                            color = colors.textMuted,
                            style = SkeinTypographyTokens.monoSmall,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
                Column(
                    horizontalAlignment = Alignment.End,
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    SkeinPill(
                        label = categoryLabel,
                        accentColor = colors.activeControlTint,
                    )
                    if (artifact.hasBackup) {
                        SkeinPill(
                            label = skeinString(SkeinStr.artifacts_backup_badge),
                            accentColor = colors.badgeSuccess,
                        )
                    }
                }
            }

            HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (canInlinePreview) {
                    ArtifactActionChip(
                        icon = Icons.Outlined.Visibility,
                        label = skeinString(SkeinStr.artifacts_action_preview),
                        accent = true,
                        onClick = onPreview,
                    )
                }
                ArtifactActionChip(
                    icon = Icons.AutoMirrored.Outlined.OpenInNew,
                    label = if (isDownloading) {
                        skeinString(SkeinStr.artifacts_downloading)
                    } else {
                        skeinString(SkeinStr.artifacts_action_open)
                    },
                    accent = !canInlinePreview,
                    enabled = !isDownloading,
                    onClick = onOpen,
                )
                ArtifactActionChip(
                    icon = Icons.Outlined.Share,
                    label = skeinString(SkeinStr.artifacts_action_share),
                    enabled = !isDownloading,
                    onClick = onShare,
                )
                if (artifact.hasBackup) {
                    ArtifactActionChip(
                        icon = Icons.Outlined.History,
                        label = skeinString(SkeinStr.artifacts_action_backups),
                        onClick = onBackups,
                    )
                }
            }
        }
    }
}

@Composable
private fun ArtifactActionChip(
    icon: ImageVector,
    label: String,
    accent: Boolean = false,
    enabled: Boolean = true,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    SkeinCompactSurface(
        onClick = onClick,
        enabled = enabled,
        shape = RoundedCornerShape(8.dp),
        color = if (accent) tokens.primaryBtnBg else tokens.secondaryBtnBg,
        contentColor = if (accent) tokens.primaryBtnText else colors.text,
        border = if (accent) null else BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Row(
            modifier = Modifier
                .heightIn(min = 30.dp)
                .padding(horizontal = 9.dp, vertical = 5.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Icon(
                imageVector = icon,
                contentDescription = null,
                modifier = Modifier.size(13.5.dp),
            )
            Text(
                text = label,
                style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.sp),
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                softWrap = false,
            )
        }
    }
}

@Composable
fun WorkspaceArtifactPreviewModal(
    hostId: String,
    projectId: String,
    worktreeId: String,
    filePath: String,
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    onDismiss: () -> Unit,
    onLinkClick: ((MarkdownLinkTarget) -> Unit)? = null,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val clipboard = rememberPlatformClipboard()
    val fileSharer = rememberPlatformFileSharer()
    val uriHandler = LocalUriHandler.current

    val previewLinkContext = remember(
        projectId,
        worktreeId,
        uiState.projects,
        uiState.worktrees,
        uiState.diffs,
        uiState.worktreeFiles,
    ) {
        val project = uiState.projects.firstOrNull { it.id == projectId }
        val wt = uiState.worktrees[projectId]?.firstOrNull { it.id == worktreeId }
            ?: uiState.worktrees.values.flatten().firstOrNull { it.id == worktreeId }
            ?: uiState.worktrees[projectId]?.firstOrNull { it.isMain }
        val diffFiles = if (project?.isGit != false) uiState.diffs[worktreeId]?.files.orEmpty() else emptyList()
        val wtFiles = uiState.worktreeFiles[worktreeId].orEmpty()
        MarkdownLinkContext(
            worktreeRootPath = wt?.path.orEmpty(),
            projectRootPath = project?.rootPath.orEmpty(),
            diffFiles = diffFiles,
            worktreeFiles = wtFiles,
        )
    }
    val effectiveOnLinkClick: (MarkdownLinkTarget) -> Unit = remember(onLinkClick, uriHandler, actions, clipboard) {
        { target ->
            if (onLinkClick != null) {
                onLinkClick(target)
            } else {
                when (target) {
                    is MarkdownLinkTarget.WebUrl -> runCatching { uriHandler.openUri(target.url) }
                    is MarkdownLinkTarget.DeepLink -> actions.onHandleDeepLink(target.url)
                    is MarkdownLinkTarget.AnchorLink -> Unit
                    is MarkdownLinkTarget.FileLink -> clipboard.copyText("path", target.file.copyTarget)
                }
            }
        }
    }
    val imageCacheScopeKey = remember(hostId, projectId, worktreeId) {
        "$hostId|$projectId|$worktreeId"
    }
    val loadWorkspaceImage: (suspend (String) -> ByteArray?)? = remember(hostId, projectId, worktreeId, actions) {
        if (hostId.isBlank()) {
            null
        } else {
            { imgPath -> actions.onReadWorkspaceFileBytes(hostId, projectId, worktreeId, imgPath) }
        }
    }

    val fileName = remember(filePath) { filePath.replace('\\', '/').substringAfterLast('/').ifBlank { filePath } }
    val isSheet = remember(fileName) { isSpreadsheetExtension(fileName) }
    val isImage = remember(fileName) { isImageExtension(fileName) }
    val isDoc = remember(fileName) { isDocumentPreviewExtension(fileName) }

    val cacheEpoch by mobileUiCacheClearEpoch.collectAsState()
    val isUiActive = LocalSkeinAnimationsActive.current
    var copiedTsv by remember(filePath) { mutableStateOf(false) }
    var imageBitmap by remember(filePath, cacheEpoch) { mutableStateOf<ImageBitmap?>(null) }
    var imageLoading by remember(filePath, cacheEpoch) { mutableStateOf(false) }
    var imageZoom by remember(filePath) { mutableFloatStateOf(1f) }
    var downloadingFile by remember(filePath) { mutableStateOf(false) }
    var actionFeedback by remember(filePath) { mutableStateOf<String?>(null) }
    val shareFailedMsg = skeinString(SkeinStr.file_share_failed)

    LaunchedEffect(copiedTsv) {
        if (copiedTsv) {
            delay(1500L)
            copiedTsv = false
        }
    }

    LaunchedEffect(hostId, projectId, worktreeId, filePath) {
        if (isSheet || isDoc) {
            actions.onPreviewWorkspaceTable(hostId, projectId, worktreeId, filePath, "", 0)
        }
    }

    LaunchedEffect(hostId, projectId, worktreeId, filePath, cacheEpoch, isUiActive) {
        if (!isImage || !isUiActive) return@LaunchedEffect
        val cacheKey = "$hostId|$projectId|$worktreeId|$filePath"
        val cached = WorkspaceImageBitmapCache.get(cacheKey)
        if (cached != null) {
            imageBitmap = cached
            imageLoading = false
        } else {
            imageLoading = true
            imageBitmap = try {
                val bytes = actions.onReadWorkspaceFileBytes(hostId, projectId, worktreeId, filePath)
                if (bytes != null && bytes.isNotEmpty()) {
                    withContext(Dispatchers.Default) {
                        WorkspaceImageBitmapCache.putAndDecode(cacheKey, bytes, maxDimensionPx = 2048)
                    }
                } else {
                    null
                }
            } catch (ce: CancellationException) {
                throw ce
            } catch (_: Throwable) {
                null
            }
            imageLoading = false
        }
    }

    val openOrShareOriginal: (Boolean) -> Unit = { shareOnly ->
        downloadingFile = true
        actions.onDownloadWorkspaceFile(hostId, projectId, worktreeId, filePath) { res ->
            downloadingFile = false
            res.onSuccess { (meta, bytes) ->
                val resolvedName = meta.name.ifBlank { fileName }
                val mime = meta.mimeType.ifBlank { guessMimeTypeForPath(resolvedName) }
                fileSharer.openOrShareFile(resolvedName, mime, bytes, shareOnly = shareOnly)
                    .onFailure { actionFeedback = shareFailedMsg }
            }.onFailure { err ->
                actionFeedback = err.message?.takeIf { it.isNotBlank() } ?: shareFailedMsg
            }
        }
    }

    val normalizedFilePath = remember(filePath) { filePath.replace('\\', '/') }
    val preview = uiState.activeTablePreview?.takeIf {
        val normPreviewPath = it.path.replace('\\', '/')
        normPreviewPath == normalizedFilePath || normPreviewPath.endsWith("/$fileName", ignoreCase = true)
    }

    Dialog(
        onDismissRequest = onDismiss,
        properties = DialogProperties(usePlatformDefaultWidth = false),
    ) {
        Surface(
            modifier = Modifier
                .fillMaxSize()
                .padding(10.dp),
            shape = RoundedCornerShape(16.dp),
            color = SkeinTheme.sheetBg,
            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
        ) {
            Column(
                modifier = Modifier
                    .fillMaxSize()
                    .navigationBarsPadding(),
            ) {
                // Header
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(start = 14.dp, end = 6.dp, top = 8.dp, bottom = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Icon(
                        imageVector = artifactCategoryIcon("", fileName),
                        contentDescription = null,
                        tint = colors.activeControlTint,
                        modifier = Modifier.size(18.dp),
                    )
                    Column(modifier = Modifier.weight(1f)) {
                        Text(
                            text = fileName,
                            color = colors.text,
                            style = MaterialTheme.typography.titleSmall,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        if (filePath != fileName) {
                            Text(
                                text = filePath,
                                color = colors.textMuted,
                                style = SkeinTypographyTokens.monoSmall,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                    Box(
                        modifier = Modifier
                            .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                            .clip(RoundedCornerShape(8.dp))
                            .clickable(role = Role.Button) { openOrShareOriginal(false) },
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            imageVector = Icons.AutoMirrored.Outlined.OpenInNew,
                            contentDescription = skeinString(SkeinStr.artifacts_action_open),
                            tint = colors.activeControlTint,
                            modifier = Modifier.size(18.dp),
                        )
                    }
                    Box(
                        modifier = Modifier
                            .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                            .clip(RoundedCornerShape(8.dp))
                            .clickable(role = Role.Button) { openOrShareOriginal(true) },
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.Share,
                            contentDescription = skeinString(SkeinStr.artifacts_action_share),
                            tint = colors.text,
                            modifier = Modifier.size(18.dp),
                        )
                    }
                    Box(
                        modifier = Modifier
                            .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                            .clip(RoundedCornerShape(8.dp))
                            .clickable(role = Role.Button, onClick = onDismiss),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.Close,
                            contentDescription = skeinString(SkeinStr.common_close),
                            tint = colors.text,
                            modifier = Modifier.size(18.dp),
                        )
                    }
                }

                HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)

                if (actionFeedback != null) {
                    Surface(
                        color = colors.surfaceInset,
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text(
                            text = actionFeedback.orEmpty(),
                            color = tokens.statusFailed,
                            style = MaterialTheme.typography.bodySmall,
                            modifier = Modifier.padding(horizontal = 14.dp, vertical = 6.dp),
                        )
                    }
                }

                when {
                    isImage -> {
                        // Zoom controls bar
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 12.dp, vertical = 4.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Text(
                                text = skeinString(SkeinStr.image_preview_zoom_hint),
                                color = colors.textMuted,
                                style = MaterialTheme.typography.bodySmall,
                                modifier = Modifier.weight(1f),
                            )
                            Box(
                                modifier = Modifier
                                    .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                                    .clip(RoundedCornerShape(8.dp))
                                    .clickable(role = Role.Button) { imageZoom = (imageZoom - 0.5f).coerceAtLeast(0.75f) },
                                contentAlignment = Alignment.Center,
                            ) {
                                Icon(
                                    imageVector = Icons.Outlined.ZoomOut,
                                    contentDescription = skeinString(SkeinStr.image_zoom_out),
                                    tint = colors.text,
                                    modifier = Modifier.size(18.dp),
                                )
                            }
                            Text(
                                text = "${(imageZoom * 100).toInt()}%",
                                color = colors.text,
                                style = SkeinTypographyTokens.monoSmall,
                            )
                            Box(
                                modifier = Modifier
                                    .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                                    .clip(RoundedCornerShape(8.dp))
                                    .clickable(role = Role.Button) { imageZoom = (imageZoom + 0.5f).coerceAtMost(4f) },
                                contentAlignment = Alignment.Center,
                            ) {
                                Icon(
                                    imageVector = Icons.Outlined.ZoomIn,
                                    contentDescription = skeinString(SkeinStr.image_zoom_in),
                                    tint = colors.text,
                                    modifier = Modifier.size(18.dp),
                                )
                            }
                        }
                        HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)
                        BoxWithConstraints(
                            modifier = Modifier
                                .weight(1f)
                                .fillMaxWidth()
                                .pointerInput(filePath) {
                                    detectTransformGestures { _, _, gestureZoom, _ ->
                                        if (gestureZoom != 1f) {
                                            imageZoom = (imageZoom * gestureZoom).coerceIn(0.75f, 4f)
                                        }
                                    }
                                },
                            contentAlignment = Alignment.Center,
                        ) {
                            when {
                                imageLoading -> CircularProgressIndicator(color = colors.activeControlTint)
                                imageBitmap != null -> {
                                    val bmp = imageBitmap!!
                                    val availW = (maxWidth - 32.dp).coerceAtLeast(120.dp)
                                    val availH = (maxHeight - 32.dp).coerceAtLeast(120.dp)
                                    val bmpAspect = if (bmp.width > 0 && bmp.height > 0) {
                                        bmp.width.toFloat() / bmp.height.toFloat()
                                    } else {
                                        1f
                                    }
                                    val availAspect = availW.value / availH.value
                                    val baseW = if (bmpAspect >= availAspect) availW else availH * bmpAspect
                                    val baseH = if (bmpAspect >= availAspect) availW / bmpAspect else availH
                                    val targetW = (baseW * imageZoom).coerceAtLeast(64.dp)
                                    val targetH = (baseH * imageZoom).coerceAtLeast(64.dp)
                                    Box(
                                        modifier = Modifier
                                            .fillMaxSize()
                                            .horizontalScroll(rememberScrollState())
                                            .verticalScroll(rememberScrollState())
                                            .padding(16.dp),
                                        contentAlignment = Alignment.Center,
                                    ) {
                                        Image(
                                            bitmap = bmp,
                                            contentDescription = fileName,
                                            contentScale = ContentScale.Fit,
                                            modifier = Modifier.size(width = targetW, height = targetH),
                                        )
                                    }
                                }
                                else -> SkeinEmptyState(
                                    icon = Icons.Outlined.BrokenImage,
                                    title = skeinString(SkeinStr.image_preview_unavailable),
                                    body = filePath,
                                    mascot = null,
                                )
                            }
                        }
                    }

                    isSheet || (isDoc && preview != null) -> {
                        if (uiState.tablePreviewLoading && preview == null) {
                            Box(
                                modifier = Modifier
                                    .weight(1f)
                                    .fillMaxWidth(),
                                contentAlignment = Alignment.Center,
                            ) {
                                CircularProgressIndicator(color = colors.activeControlTint)
                            }
                        } else if (uiState.tablePreviewError != null && preview == null) {
                            Box(
                                modifier = Modifier
                                    .weight(1f)
                                    .fillMaxWidth()
                                    .padding(20.dp),
                                contentAlignment = Alignment.Center,
                            ) {
                                Text(
                                    text = uiState.tablePreviewError.orEmpty(),
                                    color = tokens.statusFailed,
                                    style = MaterialTheme.typography.bodyMedium,
                                )
                            }
                        } else if (preview != null && preview.headers.isNotEmpty()) {
                            SpreadsheetPreviewContent(
                                preview = preview,
                                copiedTsv = copiedTsv,
                                loadingMore = uiState.tablePreviewLoading,
                                onSelectSheet = { sheetName ->
                                    actions.onPreviewWorkspaceTable(hostId, projectId, worktreeId, filePath, sheetName, 0)
                                },
                                onCopyTsv = {
                                    val dto = MarkdownTableDto(headers = preview.headers, rows = preview.rows)
                                    clipboard.copyText("sheet", actions.onFormatTableTSV(dto))
                                    copiedTsv = true
                                },
                                onShareCsv = {
                                    val dto = MarkdownTableDto(headers = preview.headers, rows = preview.rows)
                                    val csv = actions.onFormatTableCSV(dto, true)
                                    val base = fileName.substringBeforeLast('.')
                                    val csvName = if (preview.activeSheet.isNotBlank()) {
                                        "${base}_${preview.activeSheet}.csv"
                                    } else {
                                        "$base.csv"
                                    }
                                    fileSharer.openOrShareFile(
                                        fileName = csvName,
                                        mimeType = "text/csv",
                                        bytes = csv.encodeToByteArray(),
                                        shareOnly = true,
                                    ).onFailure { actionFeedback = shareFailedMsg }
                                },
                                onLoadMore = {
                                    val nextOffset = preview.offsetRow + preview.rows.size
                                    actions.onPreviewWorkspaceTable(
                                        hostId,
                                        projectId,
                                        worktreeId,
                                        filePath,
                                        preview.activeSheet,
                                        nextOffset,
                                    )
                                },
                                modifier = Modifier
                                    .weight(1f)
                                    .fillMaxWidth(),
                            )
                        } else if (preview != null && preview.textPreview.isNotBlank()) {
                            Column(
                                modifier = Modifier
                                    .weight(1f)
                                    .fillMaxWidth()
                                    .verticalScroll(rememberScrollState())
                                    .padding(16.dp),
                            ) {
                                val ext = fileExtensionLower(fileName)
                                if (ext == "md" || ext == "markdown" || ext == "mdx") {
                                    MarkdownText(
                                        markdown = preview.textPreview,
                                        linkContext = previewLinkContext,
                                        onLinkClick = effectiveOnLinkClick,
                                        onLoadWorkspaceImage = loadWorkspaceImage,
                                        imageCacheScopeKey = imageCacheScopeKey,
                                        formatTableTSV = actions.onFormatTableTSV,
                                        modifier = Modifier.fillMaxWidth(),
                                    )
                                } else {
                                    SelectionContainer {
                                        Text(
                                            text = preview.textPreview,
                                            color = colors.text,
                                            style = MaterialTheme.typography.bodyMedium,
                                        )
                                    }
                                }
                            }
                        } else {
                            Box(
                                modifier = Modifier
                                    .weight(1f)
                                    .fillMaxWidth(),
                                contentAlignment = Alignment.Center,
                            ) {
                                SkeinEmptyState(
                                    icon = Icons.Outlined.Description,
                                    title = skeinString(SkeinStr.table_preview_empty),
                                    body = filePath,
                                    mascot = null,
                                )
                            }
                        }
                    }

                    else -> {
                        // Binary office deliverables (PDF, PPTX, etc.) — native open & share launchpad
                        Column(
                            modifier = Modifier
                                .weight(1f)
                                .fillMaxWidth()
                                .padding(24.dp),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(16.dp, Alignment.CenterVertically),
                        ) {
                            SkeinIconTile(
                                icon = artifactCategoryIcon("", fileName),
                                tint = colors.activeControlTint,
                                size = 56.dp,
                                iconSize = 28.dp,
                                cornerRadius = 14.dp,
                            )
                            Text(
                                text = fileName,
                                color = colors.text,
                                style = MaterialTheme.typography.titleMedium,
                                fontWeight = FontWeight.SemiBold,
                            )
                            Text(
                                text = filePath,
                                color = colors.textMuted,
                                style = SkeinTypographyTokens.monoSmall,
                            )
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                Button(
                                    onClick = { openOrShareOriginal(false) },
                                    enabled = !downloadingFile,
                                    modifier = Modifier
                                        .weight(1f)
                                        .height(40.dp),
                                    shape = RoundedCornerShape(10.dp),
                                    colors = skeinPrimaryButtonColors(),
                                ) {
                                    Icon(
                                        imageVector = Icons.AutoMirrored.Outlined.OpenInNew,
                                        contentDescription = null,
                                        modifier = Modifier.size(15.dp),
                                    )
                                    Spacer(Modifier.width(6.dp))
                                    Text(
                                        text = if (downloadingFile) {
                                            skeinString(SkeinStr.artifacts_downloading)
                                        } else {
                                            skeinString(SkeinStr.artifacts_action_open)
                                        },
                                    )
                                }
                                OutlinedButton(
                                    onClick = { openOrShareOriginal(true) },
                                    enabled = !downloadingFile,
                                    modifier = Modifier
                                        .weight(1f)
                                        .height(40.dp),
                                    shape = RoundedCornerShape(10.dp),
                                    border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                                    colors = skeinOutlinedButtonColors(contentColor = colors.text),
                                ) {
                                    Icon(
                                        imageVector = Icons.Outlined.Share,
                                        contentDescription = null,
                                        modifier = Modifier.size(15.dp),
                                    )
                                    Spacer(Modifier.width(6.dp))
                                    Text(text = skeinString(SkeinStr.artifacts_action_share))
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun SpreadsheetPreviewContent(
    preview: WorkspaceTablePreview,
    copiedTsv: Boolean,
    loadingMore: Boolean,
    onSelectSheet: (String) -> Unit,
    onCopyTsv: () -> Unit,
    onShareCsv: () -> Unit,
    onLoadMore: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val hScroll = rememberScrollState()
    val colWidths = remember(preview.headers, preview.rows) {
        preview.headers.indices.map { col ->
            val maxChars = maxOf(
                preview.headers[col].length,
                preview.rows.take(80).maxOfOrNull { it.getOrElse(col) { "" }.length } ?: 0,
            )
            (maxChars * 8 + 28).coerceIn(88, 220).dp
        }
    }

    Column(modifier = modifier) {
        // Sheet switcher pills + TSV/CSV actions
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp, vertical = 8.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            if (preview.sheets.size > 1) {
                val sheetKeys = remember(preview.sheets) {
                    buildUniqueLazyKeys(preview.sheets) { idx, name ->
                        name.ifBlank { "sheet-$idx" }
                    }
                }
                LazyRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    itemsIndexed(preview.sheets, key = { idx, _ -> sheetKeys[idx] }) { _, sheetName ->
                        SkeinActionPill(
                            label = sheetName,
                            selected = sheetName == preview.activeSheet,
                            onClick = { onSelectSheet(sheetName) },
                        )
                    }
                }
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    text = skeinString(
                        SkeinStr.table_preview_dims,
                        preview.totalRows.takeIf { it > 0 } ?: preview.rows.size,
                        preview.totalCols.takeIf { it > 0 } ?: preview.headers.size,
                    ),
                    color = colors.textMuted,
                    style = SkeinTypographyTokens.monoSmall,
                    modifier = Modifier.weight(1f),
                )
                ArtifactActionChip(
                    icon = if (copiedTsv) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                    label = skeinString(
                        if (copiedTsv) SkeinStr.table_action_copied_excel else SkeinStr.table_action_copy_excel,
                    ),
                    accent = true,
                    onClick = onCopyTsv,
                )
                ArtifactActionChip(
                    icon = Icons.Outlined.Share,
                    label = skeinString(SkeinStr.table_action_share_csv),
                    onClick = onShareCsv,
                )
            }
        }

        HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)

        // Sticky header row synchronized with horizontal scroll
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(colors.surfaceInset)
                .horizontalScroll(hScroll)
                .padding(horizontal = 12.dp, vertical = 8.dp),
        ) {
            preview.headers.forEachIndexed { col, header ->
                Text(
                    text = header,
                    color = colors.text,
                    style = MaterialTheme.typography.labelMedium.copy(fontFeatureSettings = "tnum"),
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier
                        .width(colWidths[col])
                        .padding(end = 10.dp),
                )
            }
        }
        HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)

        // Vertically scrollable data rows
        LazyColumn(
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth(),
            contentPadding = PaddingValues(bottom = 16.dp),
        ) {
            items(preview.rows.size) { rowIdx ->
                val row = preview.rows[rowIdx]
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .background(if (rowIdx % 2 == 1) colors.surfaceInset.copy(alpha = 0.45f) else Color.Transparent)
                        .horizontalScroll(hScroll)
                        .padding(horizontal = 12.dp, vertical = 7.dp),
                ) {
                    preview.headers.indices.forEach { col ->
                        val cell = row.getOrElse(col) { "" }
                        SelectionContainer(
                            modifier = Modifier
                                .width(colWidths[col])
                                .padding(end = 10.dp),
                        ) {
                            Text(
                                text = cell,
                                color = colors.text,
                                style = MaterialTheme.typography.bodySmall.copy(
                                    fontSize = 12.5.sp,
                                    fontFeatureSettings = "tnum",
                                ),
                                maxLines = 3,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
                HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder.copy(alpha = 0.5f))
            }

            if (preview.truncated) {
                item(key = "load-more-rows") {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 12.dp, vertical = 12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.SpaceBetween,
                    ) {
                        Text(
                            text = skeinString(SkeinStr.table_preview_truncated, preview.rows.size, preview.totalRows),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodySmall,
                        )
                        SkeinCompactSurface(
                            onClick = onLoadMore,
                            enabled = !loadingMore,
                            shape = RoundedCornerShape(8.dp),
                            color = tokens.secondaryBtnBg,
                            contentColor = colors.activeControlTint,
                            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                        ) {
                            Box(
                                modifier = Modifier
                                    .heightIn(min = 30.dp)
                                    .padding(horizontal = 10.dp, vertical = 5.dp),
                                contentAlignment = Alignment.Center,
                            ) {
                                Text(
                                    text = skeinString(SkeinStr.table_preview_load_more),
                                    style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.sp),
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    softWrap = false,
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun WorkspaceBackupsSheet(
    backups: List<WorkspaceBackupEntry>,
    onRestore: (WorkspaceBackupEntry) -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 16.dp, topEnd = 16.dp),
        containerColor = SkeinTheme.sheetBg,
        contentColor = colors.text,
        scrimColor = tokens.backdropScrim,
        dragHandle = { BottomSheetDefaults.DragHandle(color = colors.borderControl.copy(alpha = 0.7f)) },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .padding(horizontal = 16.dp, vertical = 6.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = skeinString(SkeinStr.backups_sheet_title),
                    color = colors.text,
                    style = MaterialTheme.typography.titleLarge,
                )
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.Close,
                    contentDescription = skeinString(SkeinStr.common_close),
                    onClick = onDismiss,
                    size = 32.dp,
                    iconSize = 16.dp,
                )
            }

            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(min = 200.dp, max = 420.dp),
            ) {
                if (backups.isEmpty()) {
                    Box(
                        modifier = Modifier.fillMaxSize(),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = skeinString(SkeinStr.backups_empty),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodyMedium,
                        )
                    }
                } else {
                    LazyColumn(
                        modifier = Modifier.fillMaxWidth(),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        item(key = "backups-group") {
                            SkeinSegmentedGroup(
                                count = backups.size,
                                horizontalPadding = 0.dp,
                            ) { idx, shape ->
                                val entry = backups[idx]
                                val baseName = entry.originalPath.substringAfterLast('/').ifBlank { entry.originalPath }
                                SkeinSegmentedRow(
                                    shape = shape,
                                    showBottomDivider = idx < backups.lastIndex,
                                    contentPadding = PaddingValues(horizontal = 14.dp, vertical = 10.dp),
                                ) {
                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                                    ) {
                                        Column(
                                            modifier = Modifier.weight(1f),
                                            verticalArrangement = Arrangement.spacedBy(2.dp),
                                        ) {
                                            Text(
                                                text = baseName,
                                                color = colors.text,
                                                style = MaterialTheme.typography.titleSmall,
                                                fontWeight = FontWeight.SemiBold,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                            val meta = buildList {
                                                if (entry.createdAt.isNotBlank()) {
                                                    add(entry.createdAt.take(19).replace('T', ' '))
                                                }
                                                if (entry.sizeBytes > 0L) add(formatFileSizeBytes(entry.sizeBytes))
                                                if (entry.reason.isNotBlank()) add(entry.reason)
                                            }.joinToString(" · ")
                                            Text(
                                                text = meta,
                                                color = colors.textMuted,
                                                style = SkeinTypographyTokens.monoSmall,
                                                maxLines = 2,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                        }
                                        SkeinCompactSurface(
                                            onClick = { onRestore(entry) },
                                            shape = RoundedCornerShape(8.dp),
                                            color = tokens.secondaryBtnBg,
                                            contentColor = colors.activeControlTint,
                                            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                                        ) {
                                            Row(
                                                modifier = Modifier
                                                    .heightIn(min = 30.dp)
                                                    .padding(horizontal = 10.dp, vertical = 5.dp),
                                                verticalAlignment = Alignment.CenterVertically,
                                                horizontalArrangement = Arrangement.spacedBy(4.dp),
                                            ) {
                                                Icon(
                                                    imageVector = Icons.Outlined.Restore,
                                                    contentDescription = null,
                                                    modifier = Modifier.size(14.dp),
                                                )
                                                Text(
                                                    text = skeinString(SkeinStr.backups_restore_btn),
                                                    style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.sp),
                                                    fontWeight = FontWeight.SemiBold,
                                                    maxLines = 1,
                                                    softWrap = false,
                                                )
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }
            Spacer(Modifier.height(6.dp))
        }
    }
}

internal fun artifactCategoryIcon(category: String, fileName: String): ImageVector {
    val normCat = category.trim().lowercase()
    return when {
        normCat == ProtocolConstants.ARTIFACT_CATEGORY_SPREADSHEET || isSpreadsheetExtension(fileName) ->
            Icons.Outlined.TableChart
        normCat == ProtocolConstants.ARTIFACT_CATEGORY_PDF || fileExtensionLower(fileName) == "pdf" ->
            Icons.Outlined.PictureAsPdf
        normCat == ProtocolConstants.ARTIFACT_CATEGORY_PRESENTATION || fileExtensionLower(fileName) in setOf("pptx", "ppt", "odp") ->
            Icons.Outlined.Slideshow
        normCat == ProtocolConstants.ARTIFACT_CATEGORY_IMAGE || isImageExtension(fileName) ->
            Icons.Outlined.Image
        normCat == ProtocolConstants.ARTIFACT_CATEGORY_DATA ->
            Icons.Outlined.DataObject
        else -> Icons.Outlined.Description
    }
}

@Composable
internal fun artifactCategoryLabel(category: String): String = when (category.trim().lowercase()) {
    ProtocolConstants.ARTIFACT_CATEGORY_SPREADSHEET -> skeinString(SkeinStr.artifacts_category_spreadsheet)
    ProtocolConstants.ARTIFACT_CATEGORY_DOCUMENT -> skeinString(SkeinStr.artifacts_category_document)
    ProtocolConstants.ARTIFACT_CATEGORY_PRESENTATION -> skeinString(SkeinStr.artifacts_category_presentation)
    ProtocolConstants.ARTIFACT_CATEGORY_PDF -> skeinString(SkeinStr.artifacts_category_pdf)
    ProtocolConstants.ARTIFACT_CATEGORY_IMAGE -> skeinString(SkeinStr.artifacts_category_image)
    ProtocolConstants.ARTIFACT_CATEGORY_DATA -> skeinString(SkeinStr.artifacts_category_data)
    ProtocolConstants.ARTIFACT_CATEGORY_CODE -> skeinString(SkeinStr.artifacts_category_code)
    else -> skeinString(SkeinStr.artifacts_category_other)
}
