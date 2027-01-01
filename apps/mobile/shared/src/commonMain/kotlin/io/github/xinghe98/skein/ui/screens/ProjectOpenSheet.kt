package io.github.xinghe98.skein.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowRight
import androidx.compose.material.icons.outlined.ArrowUpward
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.ErrorOutline
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.FolderOpen
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material.icons.outlined.VisibilityOff
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.resolve
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.platformInteractiveSwipeBackEnabled
import io.github.xinghe98.skein.ui.components.IosSwipeBackDismissBox
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.state.ProjectDirBrowserState
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.ConnectionPhaseBadge
import io.github.xinghe98.skein.ui.components.SkeinCompactSurface
import io.github.xinghe98.skein.ui.components.SkeinIconTile
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinProjectTile
import io.github.xinghe98.skein.ui.components.SkeinSegmentedGroup
import io.github.xinghe98.skein.ui.components.SkeinSegmentedRow
import io.github.xinghe98.skein.ui.components.SkeinTonalCircleButton
import io.github.xinghe98.skein.ui.components.skeinDisabledGrayscale
import io.github.xinghe98.skein.ui.components.skeinOutlinedButtonColors
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import kotlinx.coroutines.delay

internal fun resolvePreferredProjectHostId(
    sortedHosts: List<HostState>,
    preselectedProjectHostId: String,
    selectedHostFilterId: String,
    isHostLocked: (String) -> Boolean,
): String {
    fun pickIfSelectable(rawId: String): String? {
        val trimmed = rawId.trim()
        if (trimmed.isEmpty()) return null
        return sortedHosts
            .firstOrNull { it.host.id == trimmed && !isHostLocked(it.host.id) }
            ?.host?.id
    }
    return pickIfSelectable(preselectedProjectHostId)
        ?: pickIfSelectable(selectedHostFilterId)
        ?: sortedHosts.firstOrNull { !isHostLocked(it.host.id) }?.host?.id.orEmpty()
}

/**
 * Strict modal sheet for opening a Git project or folder on a connected host.
 *
 * Clicking the backdrop or pressing system Back never dismisses this dialog;
 * only the explicit Close (`✕`) or Cancel button dismisses it, forwarding
 * `dismissedEmpty = uiState.projects.isEmpty()` to [SkeinUiActions.onCloseProjectModal].
 */
@Composable
fun ProjectOpenSheet(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val sortedHosts = remember(uiState.hosts, uiState.connectionFailedHostIds) {
        val seenIds = HashSet<String>()
        uiState.hosts
            .filter { it.host.id.isBlank() || seenIds.add(it.host.id) }
            .sortedWith(
                compareByDescending<HostState> { it.isLive || (it.host.connected && !uiState.isHostConnectionLocked(it.host.id)) }
                    .thenBy { uiState.isHostConnectionLocked(it.host.id) },
            )
    }
    var selectedHostId by remember {
        mutableStateOf(
            resolvePreferredProjectHostId(
                sortedHosts = sortedHosts,
                preselectedProjectHostId = uiState.preselectedProjectHostId,
                selectedHostFilterId = uiState.selectedHostFilterId,
                isHostLocked = uiState::isHostConnectionLocked,
            ),
        )
    }
    var rootPath by remember { mutableStateOf("") }
    var displayName by remember { mutableStateOf("") }
    var showEmptyPathError by remember { mutableStateOf(false) }

    val browser = uiState.projectDirBrowser

    LaunchedEffect(uiState.preselectedProjectHostId) {
        val preferred = uiState.preselectedProjectHostId.trim()
        if (preferred.isNotEmpty()) {
            val match = sortedHosts.firstOrNull {
                it.host.id == preferred && !uiState.isHostConnectionLocked(it.host.id)
            }
            if (match != null && selectedHostId != match.host.id) {
                if (browser.visible && browser.hostId != match.host.id) {
                    actions.onCloseProjectDirBrowser()
                }
                selectedHostId = match.host.id
            }
        }
    }

    LaunchedEffect(sortedHosts, uiState.connectionFailedHostIds, browser.visible, browser.hostId) {
        val currentSelected = sortedHosts.firstOrNull { it.host.id == selectedHostId }
        if (currentSelected == null || uiState.isHostConnectionLocked(currentSelected.host.id)) {
            val nextHostId = resolvePreferredProjectHostId(
                sortedHosts = sortedHosts,
                preselectedProjectHostId = uiState.preselectedProjectHostId,
                selectedHostFilterId = uiState.selectedHostFilterId,
                isHostLocked = uiState::isHostConnectionLocked,
            )
            if (browser.visible && (browser.hostId == selectedHostId || browser.hostId != nextHostId)) {
                actions.onCloseProjectDirBrowser()
            }
            selectedHostId = nextHostId
        } else if (browser.visible && browser.hostId.isNotBlank()) {
            val browserHost = sortedHosts.firstOrNull { it.host.id == browser.hostId }
            if (browserHost == null || uiState.isHostConnectionLocked(browserHost.host.id)) {
                actions.onCloseProjectDirBrowser()
            }
        }
    }

    val selectedHost = sortedHosts.firstOrNull { it.host.id == selectedHostId }
    val isOpening = uiState.projectOpenInFlight
    val isCloning = uiState.projectOpenCloning
    val openError = uiState.projectOpenError
    val canSubmitProject = selectedHost != null && !uiState.isHostConnectionLocked(selectedHost.host.id)

    val hostNames = remember(uiState.hosts) {
        uiState.hosts.associate { it.host.id to it.host.name.ifBlank { it.host.id } }
    }
    val onExplicitDismiss = {
        actions.onCloseProjectDirBrowser()
        actions.onCloseProjectModal(uiState.projects.isEmpty())
    }

    Dialog(
        onDismissRequest = {},
        properties = DialogProperties(
            dismissOnBackPress = false,
            dismissOnClickOutside = false,
            usePlatformDefaultWidth = false,
        ),
    ) {
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(tokens.backdropScrim)
                .imePadding(),
            contentAlignment = Alignment.BottomCenter,
        ) {
            Surface(
                modifier = Modifier
                    .widthIn(max = 600.dp)
                    .fillMaxWidth(),
                shape = RoundedCornerShape(topStart = 16.dp, topEnd = 16.dp),
                color = SkeinTheme.sheetBg,
                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
            ) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .navigationBarsPadding(),
                ) {
                    // Subtle sheet handle pill
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(top = 12.dp, bottom = 6.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Box(
                            modifier = Modifier
                                .width(36.dp)
                                .height(4.dp)
                                .clip(CircleShape)
                                .background(colors.borderControl.copy(alpha = 0.65f)),
                        )
                    }

                    if (browser.visible) {
                        IosSwipeBackDismissBox(
                            enabled = platformInteractiveSwipeBackEnabled,
                            gestureKey = browser.visible,
                            showBackdropScrim = false,
                            modifier = Modifier.fillMaxWidth(),
                            onBack = { actions.onCloseProjectDirBrowser() },
                        ) {
                            ProjectDirBrowserContent(
                                browser = browser,
                                hostLabel = hostNames[browser.hostId] ?: browser.hostId,
                                actions = actions,
                                onSelectPath = { chosen ->
                                    rootPath = chosen
                                    showEmptyPathError = false
                                    actions.onClearProjectOpenError()
                                    actions.onCloseProjectDirBrowser()
                                },
                                onBackToForm = { actions.onCloseProjectDirBrowser() },
                                onExplicitDismiss = onExplicitDismiss,
                            )
                        }
                    } else {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .verticalScroll(rememberScrollState())
                                .padding(horizontal = 20.dp, vertical = 10.dp),
                            verticalArrangement = Arrangement.spacedBy(16.dp),
                        ) {
                            // Header: headlineSmall + explicit tonal close circle
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.Top,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                SkeinIconTile(
                                    icon = Icons.Outlined.FolderOpen,
                                    tint = colors.activeControlTint,
                                    size = 36.dp,
                                )
                                Column(
                                    modifier = Modifier.weight(1f),
                                    verticalArrangement = Arrangement.spacedBy(3.dp),
                                ) {
                                    Text(
                                        text = skeinString(SkeinStr.project_modal_title),
                                        color = colors.text,
                                        style = MaterialTheme.typography.titleLarge,
                                    )
                                    Text(
                                        text = skeinString(SkeinStr.project_modal_subtitle),
                                        color = colors.textMuted,
                                        style = MaterialTheme.typography.bodySmall,
                                    )
                                }
                                SkeinTonalCircleButton(
                                    icon = Icons.Outlined.Close,
                                    contentDescription = skeinString(SkeinStr.common_close),
                                    onClick = onExplicitDismiss,
                                    size = 32.dp,
                                    iconSize = 16.dp,
                                )
                            }

                            // Target Host Picker (SkeinSegmentedGroup)
                            Column(verticalArrangement = Arrangement.spacedBy(Space2)) {
                                Text(
                                    text = skeinString(SkeinStr.project_target_host_label),
                                    color = colors.textMuted,
                                    style = MaterialTheme.typography.labelMedium,
                                    fontWeight = FontWeight.SemiBold,
                                    modifier = Modifier.padding(start = 4.dp),
                                )
                                if (sortedHosts.isEmpty()) {
                                    SkeinSegmentedGroup(count = 1, horizontalPadding = 0.dp) { _, shape ->
                                        SkeinSegmentedRow(shape = shape) {
                                            Row(
                                                modifier = Modifier.fillMaxWidth(),
                                                verticalAlignment = Alignment.CenterVertically,
                                                horizontalArrangement = Arrangement.spacedBy(Space2),
                                            ) {
                                                Text(
                                                    text = skeinString(SkeinStr.hosts_empty_title),
                                                    color = colors.textMuted,
                                                    style = MaterialTheme.typography.bodySmall,
                                                    modifier = Modifier.weight(1f),
                                                )
                                                Button(
                                                    onClick = {
                                                        actions.onCloseProjectModal(false)
                                                        actions.onOpenPairing()
                                                    },
                                                    modifier = Modifier.height(36.dp),
                                                    shape = RoundedCornerShape(8.dp),
                                                    contentPadding = PaddingValues(horizontal = 14.dp),
                                                    colors = skeinPrimaryButtonColors(),
                                                ) {
                                                    Text(
                                                        text = skeinString(SkeinStr.hosts_pair_action),
                                                        style = MaterialTheme.typography.labelMedium,
                                                        fontWeight = FontWeight.SemiBold,
                                                        maxLines = 1,
                                                        softWrap = false,
                                                    )
                                                }
                                            }
                                        }
                                    }
                                } else {
                                    SkeinSegmentedGroup(
                                        count = sortedHosts.size,
                                        horizontalPadding = 0.dp,
                                    ) { idx, shape ->
                                        val hs = sortedHosts[idx]
                                        val isHostLocked = uiState.isHostConnectionLocked(hs.host.id)
                                        val selected = !isHostLocked && hs.host.id == selectedHostId
                                        SkeinSegmentedRow(
                                            shape = shape,
                                            selected = selected,
                                            contentPadding = PaddingValues(horizontal = 14.dp, vertical = 10.dp),
                                            onClick = if (!isHostLocked && !isOpening) {
                                                {
                                                    if (selectedHostId != hs.host.id && browser.visible) {
                                                        actions.onCloseProjectDirBrowser()
                                                    }
                                                    actions.onClearProjectOpenError()
                                                    selectedHostId = hs.host.id
                                                }
                                            } else {
                                                null
                                            },
                                        ) {
                                            Row(
                                                modifier = Modifier
                                                    .fillMaxWidth()
                                                    .skeinDisabledGrayscale(
                                                        disabled = isHostLocked,
                                                        consumePointerEvents = false,
                                                    ),
                                                verticalAlignment = Alignment.CenterVertically,
                                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                                            ) {
                                                SkeinIconTile(
                                                    icon = Icons.Outlined.Dns,
                                                    tint = if (selected) colors.activeControlTint else colors.textMuted,
                                                    size = 32.dp,
                                                    iconSize = 16.dp,
                                                    cornerRadius = 8.dp,
                                                )
                                                Column(
                                                    modifier = Modifier.weight(1f),
                                                    verticalArrangement = Arrangement.spacedBy(1.dp),
                                                ) {
                                                    Text(
                                                        text = hs.host.name.ifBlank { hs.host.id },
                                                        color = colors.text,
                                                        style = MaterialTheme.typography.titleSmall,
                                                        fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                                                        maxLines = 1,
                                                        overflow = TextOverflow.Ellipsis,
                                                    )
                                                    if (hs.host.address.isNotBlank()) {
                                                        Text(
                                                            text = hs.host.address,
                                                            color = tokens.mutedFileText,
                                                            style = SkeinTypographyTokens.monoSmall,
                                                            maxLines = 1,
                                                            overflow = TextOverflow.Ellipsis,
                                                        )
                                                    }
                                                }
                                                ConnectionPhaseBadge(phase = hs.phase)
                                                if (selected) {
                                                    Icon(
                                                        imageVector = Icons.Outlined.Check,
                                                        contentDescription = null,
                                                        tint = colors.activeControlTint,
                                                        modifier = Modifier.size(18.dp),
                                                    )
                                                }
                                            }
                                        }
                                    }
                                }
                            }

                            // Existing Opened Projects Quick List (SkeinSegmentedGroup)
                            if (uiState.projects.isNotEmpty()) {
                                Column(verticalArrangement = Arrangement.spacedBy(Space2)) {
                                    Text(
                                        text = skeinString(SkeinStr.project_recent_section),
                                        color = colors.textMuted,
                                        style = MaterialTheme.typography.labelMedium,
                                        fontWeight = FontWeight.SemiBold,
                                        modifier = Modifier.padding(start = 4.dp),
                                    )
                                    SkeinSegmentedGroup(
                                        count = uiState.projects.size,
                                        horizontalPadding = 0.dp,
                                    ) { idx, shape ->
                                        val proj = uiState.projects[idx]
                                        val isProjHostLocked = uiState.isHostConnectionLocked(proj.hostId)
                                        SkeinSegmentedRow(
                                            shape = shape,
                                            contentPadding = PaddingValues(horizontal = 14.dp, vertical = 10.dp),
                                            onClick = if (!isProjHostLocked && !isOpening) {
                                                {
                                                    actions.onCloseProjectModal(false)
                                                    actions.onStartDraftSession(proj.hostId, proj.id, "")
                                                }
                                            } else {
                                                null
                                            },
                                        ) {
                                            Row(
                                                modifier = Modifier
                                                    .fillMaxWidth()
                                                    .skeinDisabledGrayscale(
                                                        disabled = isProjHostLocked,
                                                        consumePointerEvents = false,
                                                    ),
                                                verticalAlignment = Alignment.CenterVertically,
                                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                                            ) {
                                                SkeinProjectTile(
                                                    name = proj.name.ifBlank { proj.id },
                                                    size = 28.dp,
                                                    iconPngBase64 = proj.iconPngBase64,
                                                    iconHash = proj.iconHash,
                                                )
                                                Column(
                                                    modifier = Modifier.weight(1f),
                                                    verticalArrangement = Arrangement.spacedBy(2.dp),
                                                ) {
                                                    Row(
                                                        verticalAlignment = Alignment.CenterVertically,
                                                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                                                    ) {
                                                        Text(
                                                            text = proj.name.ifBlank { proj.id },
                                                            color = colors.text,
                                                            style = MaterialTheme.typography.titleSmall,
                                                            maxLines = 1,
                                                            overflow = TextOverflow.Ellipsis,
                                                            modifier = Modifier.weight(1f, fill = false),
                                                        )
                                                        if (!proj.isGit) {
                                                            SkeinPill(
                                                                label = skeinString(SkeinStr.workspace_kind_folder_badge),
                                                                accentColor = colors.textMuted,
                                                            )
                                                        }
                                                    }
                                                    val meta = listOf(
                                                        hostNames[proj.hostId] ?: proj.hostId,
                                                        proj.rootPath,
                                                    ).filter { it.isNotBlank() }.joinToString(" · ")
                                                    Text(
                                                        text = meta,
                                                        color = tokens.mutedFileText,
                                                        style = SkeinTypographyTokens.monoSmall,
                                                        maxLines = 1,
                                                        overflow = TextOverflow.Ellipsis,
                                                    )
                                                }
                                            }
                                        }
                                    }
                                }
                            }

                            // Repository Root Path Input + Browse trigger
                            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                Text(
                                    text = skeinString(SkeinStr.project_path_label),
                                    color = colors.text,
                                    style = MaterialTheme.typography.titleSmall,
                                    modifier = Modifier.padding(start = 4.dp),
                                )
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    SkeinTonalTextField(
                                        value = rootPath,
                                        onValueChange = {
                                            rootPath = it
                                            if (showEmptyPathError && it.isNotBlank()) {
                                                showEmptyPathError = false
                                            }
                                            if (openError != null) {
                                                actions.onClearProjectOpenError()
                                            }
                                        },
                                        placeholder = skeinString(SkeinStr.project_path_placeholder),
                                        textStyle = SkeinTypographyTokens.monoMedium.copy(color = colors.text),
                                        placeholderStyle = SkeinTypographyTokens.monoMedium.copy(color = colors.textMuted),
                                        isError = showEmptyPathError || openError != null,
                                        enabled = !isOpening,
                                        modifier = Modifier.weight(1f),
                                    )
                                    OutlinedButton(
                                        onClick = {
                                            actions.onOpenProjectDirBrowser(selectedHostId, rootPath.trim())
                                        },
                                        enabled = canSubmitProject && !isOpening,
                                        modifier = Modifier.heightIn(min = 44.dp),
                                        shape = RoundedCornerShape(10.dp),
                                        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                                        contentPadding = PaddingValues(horizontal = 12.dp),
                                        colors = skeinOutlinedButtonColors(contentColor = colors.text),
                                    ) {
                                        Icon(
                                            imageVector = Icons.Outlined.FolderOpen,
                                            contentDescription = null,
                                            modifier = Modifier.size(16.dp),
                                        )
                                        Spacer(Modifier.width(6.dp))
                                        Text(
                                            text = skeinString(SkeinStr.project_browse_btn),
                                            style = MaterialTheme.typography.labelLarge,
                                            fontWeight = FontWeight.Medium,
                                            maxLines = 1,
                                            softWrap = false,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                }
                                if (showEmptyPathError) {
                                    Text(
                                        text = skeinString(SkeinStr.project_err_empty_path),
                                        color = tokens.statusFailed,
                                        style = MaterialTheme.typography.bodySmall,
                                        modifier = Modifier.padding(start = 6.dp),
                                    )
                                }
                            }

                            // Optional Display Name Input
                            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                Text(
                                    text = skeinString(SkeinStr.project_name_label),
                                    color = colors.text,
                                    style = MaterialTheme.typography.titleSmall,
                                    modifier = Modifier.padding(start = 4.dp),
                                )
                                SkeinTonalTextField(
                                    value = displayName,
                                    onValueChange = { displayName = it },
                                    placeholder = skeinString(SkeinStr.project_name_placeholder),
                                    textStyle = MaterialTheme.typography.bodyMedium.copy(color = colors.text),
                                    placeholderStyle = MaterialTheme.typography.bodyMedium.copy(color = colors.textMuted),
                                    isError = false,
                                    enabled = !isOpening,
                                )
                            }

                            // Inline Error Banner (rendered inside Dialog above scrim so failures are always visible)
                            if (openError != null && !showEmptyPathError) {
                                Surface(
                                    modifier = Modifier.fillMaxWidth(),
                                    shape = RoundedCornerShape(10.dp),
                                    color = tokens.statusFailed.copy(alpha = 0.10f),
                                    border = BorderStroke(0.5.dp, tokens.statusFailed.copy(alpha = 0.55f)),
                                ) {
                                    Row(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .padding(horizontal = 12.dp, vertical = 10.dp),
                                        verticalAlignment = Alignment.Top,
                                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    ) {
                                        Icon(
                                            imageVector = Icons.Outlined.ErrorOutline,
                                            contentDescription = null,
                                            tint = tokens.statusFailed,
                                            modifier = Modifier
                                                .padding(top = 1.dp)
                                                .size(16.dp),
                                        )
                                        Text(
                                            text = openError.resolve(),
                                            color = tokens.statusFailed,
                                            style = MaterialTheme.typography.bodySmall,
                                            modifier = Modifier.weight(1f),
                                        )
                                    }
                                }
                            }

                            // iOS Action Buttons (RoundedCornerShape(10.dp), height = 44.dp)
                            val submitButtonColors = if (isOpening) {
                                ButtonDefaults.buttonColors(
                                    containerColor = tokens.primaryBtnBg,
                                    contentColor = tokens.primaryBtnText,
                                    disabledContainerColor = tokens.primaryBtnBg,
                                    disabledContentColor = tokens.primaryBtnText,
                                )
                            } else {
                                skeinPrimaryButtonColors()
                            }
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(top = 4.dp, bottom = Space3),
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                OutlinedButton(
                                    onClick = onExplicitDismiss,
                                    modifier = Modifier
                                        .weight(1f)
                                        .height(44.dp),
                                    shape = RoundedCornerShape(10.dp),
                                    border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                                    contentPadding = PaddingValues(horizontal = 16.dp),
                                    colors = skeinOutlinedButtonColors(contentColor = colors.text),
                                ) {
                                    Text(
                                        text = skeinString(SkeinStr.common_cancel),
                                        style = MaterialTheme.typography.titleSmall,
                                        maxLines = 1,
                                        softWrap = false,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                                Button(
                                    onClick = {
                                        if (isOpening) return@Button
                                        val trimmedPath = rootPath.trim()
                                        if (trimmedPath.isEmpty()) {
                                            showEmptyPathError = true
                                            return@Button
                                        }
                                        if (canSubmitProject) {
                                            actions.onOpenProject(
                                                selectedHostId,
                                                trimmedPath,
                                                displayName.trim(),
                                            )
                                        }
                                    },
                                    enabled = canSubmitProject && !isOpening,
                                    modifier = Modifier
                                        .weight(1f)
                                        .height(44.dp),
                                    shape = RoundedCornerShape(10.dp),
                                    contentPadding = PaddingValues(horizontal = 16.dp),
                                    colors = submitButtonColors,
                                ) {
                                    if (isOpening) {
                                        Row(
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                                        ) {
                                            CircularProgressIndicator(
                                                modifier = Modifier.size(16.dp),
                                                strokeWidth = 2.dp,
                                                color = tokens.primaryBtnText,
                                            )
                                            Text(
                                                text = skeinString(
                                                    if (isCloning) {
                                                        SkeinStr.project_cloning_btn
                                                    } else {
                                                        SkeinStr.project_opening_btn
                                                    },
                                                ),
                                                style = MaterialTheme.typography.titleSmall,
                                                fontWeight = FontWeight.SemiBold,
                                                maxLines = 1,
                                                softWrap = false,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                        }
                                    } else {
                                        Text(
                                            text = skeinString(SkeinStr.project_open_btn),
                                            style = MaterialTheme.typography.titleSmall,
                                            fontWeight = FontWeight.SemiBold,
                                            maxLines = 1,
                                            softWrap = false,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                }
                            }

                            Spacer(Modifier.height(2.dp))
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ProjectDirBrowserContent(
    browser: ProjectDirBrowserState,
    hostLabel: String,
    actions: SkeinUiActions,
    onSelectPath: (String) -> Unit,
    onBackToForm: () -> Unit,
    onExplicitDismiss: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val latestHostId by rememberUpdatedState(browser.hostId)
    val latestCurrentPath by rememberUpdatedState(browser.currentPath)
    var filterText by remember(browser.hostId) { mutableStateOf(browser.filterQuery) }
    var lastDispatchedQuery by remember(browser.hostId) { mutableStateOf(browser.filterQuery) }

    LaunchedEffect(browser.filterQuery, browser.hostId) {
        if (browser.filterQuery != lastDispatchedQuery) {
            filterText = browser.filterQuery
            lastDispatchedQuery = browser.filterQuery
        }
    }

    LaunchedEffect(filterText, browser.visible, browser.hostId) {
        if (!browser.visible || filterText == lastDispatchedQuery) return@LaunchedEffect
        delay(180L)
        if (!browser.visible || filterText == lastDispatchedQuery) return@LaunchedEffect
        lastDispatchedQuery = filterText
        actions.onBrowseProjectDirs(latestHostId, latestCurrentPath, null, filterText)
    }

    val navigateTo: (String) -> Unit = { targetPath ->
        filterText = ""
        lastDispatchedQuery = ""
        actions.onBrowseProjectDirs(browser.hostId, targetPath, null, "")
    }

    val loadFailedText = skeinString(SkeinStr.project_browse_load_failed)
    val pathScrollState = rememberScrollState()
    LaunchedEffect(browser.currentPath) {
        pathScrollState.scrollTo(pathScrollState.maxValue)
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 20.dp, vertical = 10.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        // Header: 48dp Back + title/host subtitle + 48dp explicit Close
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            IconButton(
                onClick = onBackToForm,
                modifier = Modifier.size(48.dp),
            ) {
                Box(
                    modifier = Modifier
                        .size(32.dp)
                        .clip(CircleShape)
                        .background(colors.surfaceInset),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = Icons.AutoMirrored.Outlined.ArrowBack,
                        contentDescription = skeinString(SkeinStr.nav_back),
                        tint = colors.text,
                        modifier = Modifier.size(18.dp),
                    )
                }
            }
            Column(
                modifier = Modifier
                    .weight(1f)
                    .padding(horizontal = 4.dp),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = skeinString(SkeinStr.project_browse_title),
                    color = colors.text,
                    style = MaterialTheme.typography.titleLarge,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                if (hostLabel.isNotBlank()) {
                    Text(
                        text = hostLabel,
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodySmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            IconButton(
                onClick = onExplicitDismiss,
                modifier = Modifier.size(48.dp),
            ) {
                Box(
                    modifier = Modifier
                        .size(32.dp)
                        .clip(CircleShape)
                        .background(colors.surfaceInset),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Close,
                        contentDescription = skeinString(SkeinStr.common_close),
                        tint = colors.textMuted,
                        modifier = Modifier.size(16.dp),
                    )
                }
            }
        }

        // Quick navigation roots
        if (browser.roots.isNotEmpty()) {
            LazyRow(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                itemsIndexed(
                    items = browser.roots,
                    key = { idx, root -> "root:$idx:${root.kind}:${root.path}" },
                ) { _, root ->
                    val label = if (
                        root.kind == "home" &&
                        (root.label.isBlank() || root.label.equals("Home", ignoreCase = true))
                    ) {
                        skeinString(SkeinStr.project_browse_root_home)
                    } else {
                        root.label.ifBlank { root.path }
                    }
                    val selected = browser.currentPath == root.path
                    SkeinCompactSurface(
                        onClick = { navigateTo(root.path) },
                        shape = RoundedCornerShape(8.dp),
                        color = if (selected) {
                            colors.activeControlTint.copy(alpha = 0.14f)
                        } else {
                            colors.surfaceInset
                        },
                        contentColor = if (selected) colors.activeControlTint else colors.text,
                        border = BorderStroke(
                            width = 0.5.dp,
                            color = if (selected) colors.activeControlTint else tokens.hairlineBorder,
                        ),
                    ) {
                        Box(
                            modifier = Modifier
                                .heightIn(min = 30.dp)
                                .padding(horizontal = 10.dp, vertical = 5.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                text = label,
                                color = if (selected) colors.activeControlTint else colors.text,
                                style = MaterialTheme.typography.labelMedium,
                                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
            }
        }

        // Current path strip + Up button
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Surface(
                modifier = Modifier
                    .weight(1f)
                    .heightIn(min = 34.dp),
                shape = RoundedCornerShape(9.dp),
                color = colors.surfaceInset,
                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
            ) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(pathScrollState)
                        .padding(horizontal = 10.dp, vertical = 7.dp),
                    contentAlignment = Alignment.CenterStart,
                ) {
                    Text(
                        text = browser.currentPath.ifBlank { "—" },
                        color = colors.text,
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
            }
            val upEnabled = browser.parentPath.isNotBlank() && !browser.isLoading
            SkeinCompactSurface(
                onClick = { navigateTo(browser.parentPath) },
                enabled = upEnabled,
                modifier = Modifier.alpha(if (upEnabled) 1f else 0.45f),
                shape = RoundedCornerShape(9.dp),
                color = tokens.secondaryBtnBg,
                contentColor = colors.text,
                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
            ) {
                Row(
                    modifier = Modifier
                        .heightIn(min = 34.dp)
                        .padding(horizontal = 10.dp, vertical = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.ArrowUpward,
                        contentDescription = null,
                        modifier = Modifier.size(14.dp),
                    )
                    Text(
                        text = skeinString(SkeinStr.project_browse_parent_dir),
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        softWrap = false,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }

        // Compact filter input + Hidden folders toggle
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            SkeinTonalTextField(
                value = filterText,
                onValueChange = { filterText = it },
                placeholder = skeinString(SkeinStr.project_browse_search_placeholder),
                textStyle = MaterialTheme.typography.bodyMedium.copy(color = colors.text),
                placeholderStyle = MaterialTheme.typography.bodyMedium.copy(color = colors.textMuted),
                isError = false,
                leadingIcon = {
                    Icon(
                        imageVector = Icons.Outlined.Search,
                        contentDescription = null,
                        tint = colors.textMuted,
                        modifier = Modifier.size(16.dp),
                    )
                },
                trailingIcon = if (filterText.isNotEmpty()) {
                    {
                        IconButton(
                            onClick = {
                                filterText = ""
                                lastDispatchedQuery = ""
                                actions.onBrowseProjectDirs(browser.hostId, browser.currentPath, null, "")
                            },
                            modifier = Modifier.size(44.dp),
                        ) {
                            Icon(
                                imageVector = Icons.Outlined.Close,
                                contentDescription = skeinString(SkeinStr.common_clear),
                                tint = colors.textMuted,
                                modifier = Modifier.size(16.dp),
                            )
                        }
                    }
                } else {
                    null
                },
                modifier = Modifier.weight(1f),
            )
            SkeinCompactSurface(
                onClick = {
                    lastDispatchedQuery = filterText
                    actions.onBrowseProjectDirs(
                        browser.hostId,
                        browser.currentPath,
                        !browser.includeHidden,
                        filterText,
                    )
                },
                shape = RoundedCornerShape(9.dp),
                color = if (browser.includeHidden) {
                    colors.activeControlTint.copy(alpha = 0.14f)
                } else {
                    colors.surfaceInset
                },
                contentColor = if (browser.includeHidden) colors.activeControlTint else colors.text,
                border = BorderStroke(
                    width = 0.5.dp,
                    color = if (browser.includeHidden) colors.activeControlTint else tokens.hairlineBorder,
                ),
            ) {
                Row(
                    modifier = Modifier
                        .heightIn(min = 34.dp)
                        .padding(horizontal = 10.dp, vertical = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    Icon(
                        imageVector = if (browser.includeHidden) {
                            Icons.Outlined.Visibility
                        } else {
                            Icons.Outlined.VisibilityOff
                        },
                        contentDescription = null,
                        tint = if (browser.includeHidden) colors.activeControlTint else colors.textMuted,
                        modifier = Modifier.size(14.dp),
                    )
                    Text(
                        text = skeinString(SkeinStr.project_browse_show_hidden),
                        color = if (browser.includeHidden) colors.activeControlTint else colors.text,
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = FontWeight.Medium,
                        maxLines = 1,
                        softWrap = false,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }

        // Deterministic-height directory list container (no nested verticalScroll!)
        Surface(
            modifier = Modifier
                .fillMaxWidth()
                .weight(1f, fill = false)
                .heightIn(min = 180.dp, max = 380.dp),
            shape = RoundedCornerShape(12.dp),
            color = SkeinTheme.cardBg,
            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
        ) {
            when {
                browser.isLoading -> {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .heightIn(min = 180.dp)
                            .padding(24.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Column(
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(24.dp),
                                strokeWidth = 2.dp,
                                color = colors.activeControlTint,
                            )
                            Text(
                                text = skeinString(SkeinStr.project_browse_loading),
                                color = colors.textMuted,
                                style = MaterialTheme.typography.bodySmall,
                            )
                        }
                    }
                }

                browser.isUnsupported -> {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .heightIn(min = 180.dp)
                            .padding(20.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Column(
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            Icon(
                                imageVector = Icons.Outlined.WarningAmber,
                                contentDescription = null,
                                tint = colors.badgeWarning,
                                modifier = Modifier.size(28.dp),
                            )
                            Text(
                                text = skeinString(SkeinStr.project_browse_unsupported),
                                color = colors.text,
                                style = MaterialTheme.typography.bodySmall,
                                textAlign = TextAlign.Center,
                            )
                            SkeinCompactSurface(
                                onClick = onBackToForm,
                                shape = RoundedCornerShape(9.dp),
                                color = tokens.secondaryBtnBg,
                                contentColor = colors.text,
                                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                            ) {
                                Box(
                                    modifier = Modifier
                                        .heightIn(min = 34.dp)
                                        .padding(horizontal = 14.dp, vertical = 6.dp),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Text(
                                        text = skeinString(SkeinStr.nav_back),
                                        style = MaterialTheme.typography.labelMedium,
                                        fontWeight = FontWeight.SemiBold,
                                        maxLines = 1,
                                        softWrap = false,
                                    )
                                }
                            }
                        }
                    }
                }

                browser.errorMessage.isNotBlank() -> {
                    val message = if (browser.errorMessage == loadFailedText) {
                        loadFailedText
                    } else {
                        skeinString(SkeinStr.project_browse_error_with_reason, browser.errorMessage)
                    }
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .heightIn(min = 180.dp)
                            .padding(20.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Column(
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            Icon(
                                imageVector = Icons.Outlined.ErrorOutline,
                                contentDescription = null,
                                tint = tokens.statusFailed,
                                modifier = Modifier.size(28.dp),
                            )
                            Text(
                                text = message,
                                color = colors.text,
                                style = MaterialTheme.typography.bodySmall,
                                textAlign = TextAlign.Center,
                            )
                            SkeinCompactSurface(
                                onClick = {
                                    lastDispatchedQuery = filterText
                                    actions.onBrowseProjectDirs(
                                        browser.hostId,
                                        browser.currentPath,
                                        null,
                                        filterText,
                                    )
                                },
                                shape = RoundedCornerShape(9.dp),
                                color = tokens.secondaryBtnBg,
                                contentColor = colors.text,
                                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                            ) {
                                Row(
                                    modifier = Modifier
                                        .heightIn(min = 34.dp)
                                        .padding(horizontal = 12.dp, vertical = 6.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                                ) {
                                    Icon(
                                        imageVector = Icons.Outlined.Refresh,
                                        contentDescription = null,
                                        modifier = Modifier.size(14.dp),
                                    )
                                    Text(
                                        text = skeinString(SkeinStr.project_browse_retry),
                                        style = MaterialTheme.typography.labelMedium,
                                        fontWeight = FontWeight.SemiBold,
                                        maxLines = 1,
                                        softWrap = false,
                                    )
                                }
                            }
                        }
                    }
                }

                browser.entries.isEmpty() -> {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .heightIn(min = 180.dp)
                            .padding(24.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = skeinString(
                                if (browser.filterQuery.isNotBlank()) {
                                    SkeinStr.project_browse_empty_filtered
                                } else {
                                    SkeinStr.project_browse_empty
                                },
                            ),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodySmall,
                            textAlign = TextAlign.Center,
                        )
                    }
                }

                else -> {
                    LazyColumn(
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        itemsIndexed(
                            items = browser.entries,
                            key = { idx, entry -> "entry:$idx:${entry.path}" },
                        ) { idx, entry ->
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .heightIn(min = 48.dp)
                                    .clickable { navigateTo(entry.path) }
                                    .padding(horizontal = 14.dp, vertical = 10.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                Icon(
                                    imageVector = Icons.Outlined.Folder,
                                    contentDescription = null,
                                    tint = if (entry.isGit) colors.activeControlTint else colors.textMuted,
                                    modifier = Modifier.size(20.dp),
                                )
                                Text(
                                    text = entry.name,
                                    color = if (entry.isHidden) colors.textMuted else colors.text,
                                    style = MaterialTheme.typography.bodyMedium,
                                    fontWeight = if (entry.isGit) FontWeight.Medium else FontWeight.Normal,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f),
                                )
                                if (entry.isGit) {
                                    SkeinPill(
                                        label = skeinString(SkeinStr.project_browse_git_badge),
                                        accentColor = colors.activeControlTint,
                                    )
                                }
                                Icon(
                                    imageVector = Icons.AutoMirrored.Outlined.KeyboardArrowRight,
                                    contentDescription = null,
                                    tint = colors.textMuted,
                                    modifier = Modifier.size(18.dp),
                                )
                            }
                            if (idx < browser.entries.lastIndex) {
                                HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)
                            }
                        }
                        if (browser.truncated) {
                            item(key = "truncated_footer") {
                                HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)
                                Text(
                                    text = skeinString(SkeinStr.project_browse_truncated, browser.entries.size),
                                    color = colors.textMuted,
                                    style = MaterialTheme.typography.bodySmall,
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .padding(horizontal = 14.dp, vertical = 10.dp),
                                )
                            }
                        }
                    }
                }
            }
        }

        // Footer action bar
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(top = 4.dp, bottom = Space3),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            OutlinedButton(
                onClick = onBackToForm,
                modifier = Modifier
                    .weight(1f)
                    .height(44.dp),
                shape = RoundedCornerShape(10.dp),
                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                contentPadding = PaddingValues(horizontal = 16.dp),
                colors = skeinOutlinedButtonColors(contentColor = colors.text),
            ) {
                Text(
                    text = skeinString(SkeinStr.common_cancel),
                    style = MaterialTheme.typography.titleSmall,
                    maxLines = 1,
                    softWrap = false,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            Button(
                onClick = { onSelectPath(browser.currentPath) },
                enabled = browser.currentPath.isNotBlank() &&
                    !browser.isLoading &&
                    !browser.isUnsupported &&
                    browser.errorMessage.isBlank(),
                modifier = Modifier
                    .weight(1f)
                    .height(44.dp),
                shape = RoundedCornerShape(10.dp),
                contentPadding = PaddingValues(horizontal = 16.dp),
                colors = skeinPrimaryButtonColors(),
            ) {
                Text(
                    text = skeinString(SkeinStr.project_browse_select_current),
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    softWrap = false,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

@Composable
private fun SkeinTonalTextField(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    textStyle: TextStyle,
    placeholderStyle: TextStyle,
    isError: Boolean,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    leadingIcon: (@Composable () -> Unit)? = null,
    trailingIcon: (@Composable () -> Unit)? = null,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        modifier = modifier
            .fillMaxWidth()
            .alpha(if (enabled) 1f else 0.65f),
        shape = RoundedCornerShape(10.dp),
        color = colors.surfaceInset,
        border = BorderStroke(
            width = if (isError) 1.dp else 0.5.dp,
            color = if (isError) tokens.statusFailed else tokens.hairlineBorder,
        ),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = 44.dp)
                .padding(start = 12.dp, end = if (trailingIcon != null) 2.dp else 12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            if (leadingIcon != null) {
                leadingIcon()
            }
            Box(
                modifier = Modifier
                    .weight(1f)
                    .padding(vertical = 10.dp),
                contentAlignment = Alignment.CenterStart,
            ) {
                if (value.isEmpty()) {
                    Text(
                        text = placeholder,
                        style = placeholderStyle,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                BasicTextField(
                    value = value,
                    onValueChange = onValueChange,
                    enabled = enabled,
                    singleLine = true,
                    textStyle = textStyle,
                    cursorBrush = SolidColor(colors.activeControlTint),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            if (trailingIcon != null) {
                trailingIcon()
            }
        }
    }
}
