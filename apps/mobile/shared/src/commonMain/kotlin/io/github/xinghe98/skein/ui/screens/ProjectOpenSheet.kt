package io.github.xinghe98.skein.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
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
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.FolderOpen
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.ConnectionPhaseBadge
import io.github.xinghe98.skein.ui.components.SkeinIconTile
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinProjectTile
import io.github.xinghe98.skein.ui.components.SkeinSegmentedGroup
import io.github.xinghe98.skein.ui.components.SkeinSegmentedRow
import io.github.xinghe98.skein.ui.components.SkeinSlidingPillBar
import io.github.xinghe98.skein.ui.components.SkeinTonalCircleButton
import io.github.xinghe98.skein.ui.components.skeinDisabledGrayscale
import io.github.xinghe98.skein.ui.components.skeinOutlinedButtonColors
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3

/**
 * Strict modal sheet for opening a Git project on a connected host.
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
    val sortedHosts = remember(uiState.hosts) {
        uiState.hosts.sortedWith(
            compareByDescending<HostState> { it.isLive || (it.host.connected && !it.isConnectingOrSyncing) }
                .thenBy { it.isConnectingOrSyncing },
        )
    }
    var selectedHostId by remember {
        mutableStateOf(
            sortedHosts.firstOrNull { !it.isConnectingOrSyncing }?.host?.id.orEmpty(),
        )
    }
    var rootPath by remember { mutableStateOf("") }
    var displayName by remember { mutableStateOf("") }
    var selectedProfile by remember { mutableStateOf(ProtocolConstants.WORKSPACE_PROFILE_AUTO) }
    var showEmptyPathError by remember { mutableStateOf(false) }

    LaunchedEffect(sortedHosts) {
        val currentSelected = sortedHosts.firstOrNull { it.host.id == selectedHostId }
        if (currentSelected == null || currentSelected.isConnectingOrSyncing) {
            selectedHostId = sortedHosts.firstOrNull { !it.isConnectingOrSyncing }?.host?.id.orEmpty()
        }
    }

    val selectedHost = sortedHosts.firstOrNull { it.host.id == selectedHostId }
    val canSubmitProject = selectedHost != null && !selectedHost.isConnectingOrSyncing

    val hostNames = remember(uiState.hosts) {
        uiState.hosts.associate { it.host.id to it.host.name.ifBlank { it.host.id } }
    }
    val onExplicitDismiss = {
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
                                    val isHostConnecting = hs.isConnectingOrSyncing
                                    val selected = !isHostConnecting && hs.host.id == selectedHostId
                                    SkeinSegmentedRow(
                                        shape = shape,
                                        selected = selected,
                                        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 10.dp),
                                        onClick = if (!isHostConnecting) {
                                            { selectedHostId = hs.host.id }
                                        } else {
                                            null
                                        },
                                    ) {
                                        Row(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .skeinDisabledGrayscale(
                                                    disabled = isHostConnecting,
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
                                    val isProjHostConnecting = uiState.isHostConnecting(proj.hostId)
                                    SkeinSegmentedRow(
                                        shape = shape,
                                        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 10.dp),
                                        onClick = if (!isProjHostConnecting) {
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
                                                    disabled = isProjHostConnecting,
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
                                                    if (proj.effectiveProfile == ProtocolConstants.WORKSPACE_PROFILE_OFFICE) {
                                                        SkeinPill(
                                                            label = skeinString(SkeinStr.workspace_profile_office),
                                                            accentColor = colors.activeControlTint,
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

                        // Repository Root Path Input (RoundedCornerShape(10.dp) field)
                        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            Text(
                                text = skeinString(SkeinStr.project_path_label),
                                color = colors.text,
                                style = MaterialTheme.typography.titleSmall,
                                modifier = Modifier.padding(start = 4.dp),
                            )
                            SkeinTonalTextField(
                                value = rootPath,
                                onValueChange = {
                                    rootPath = it
                                    if (showEmptyPathError && it.isNotBlank()) {
                                        showEmptyPathError = false
                                    }
                                },
                                placeholder = skeinString(SkeinStr.project_path_placeholder),
                                textStyle = SkeinTypographyTokens.monoMedium.copy(color = colors.text),
                                placeholderStyle = SkeinTypographyTokens.monoMedium.copy(color = colors.textMuted),
                                isError = showEmptyPathError,
                            )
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
                            )
                        }

                        // Workspace Profile selector (Auto / Code / Office)
                        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            Text(
                                text = skeinString(SkeinStr.workspace_profile_label),
                                color = colors.text,
                                style = MaterialTheme.typography.titleSmall,
                                modifier = Modifier.padding(start = 4.dp),
                            )
                            val profileOptions = listOf(
                                ProtocolConstants.WORKSPACE_PROFILE_AUTO to skeinString(SkeinStr.workspace_profile_auto),
                                ProtocolConstants.WORKSPACE_PROFILE_CODE to skeinString(SkeinStr.workspace_profile_code),
                                ProtocolConstants.WORKSPACE_PROFILE_OFFICE to skeinString(SkeinStr.workspace_profile_office),
                            )
                            SkeinSlidingPillBar(
                                labels = profileOptions.map { it.second },
                                selectedIndex = profileOptions.indexOfFirst { it.first == selectedProfile }.coerceAtLeast(0),
                                onSelect = { idx ->
                                    selectedProfile = profileOptions[idx].first
                                },
                                height = 38.dp,
                            )
                            Text(
                                text = skeinString(SkeinStr.workspace_profile_desc),
                                color = colors.textMuted,
                                style = MaterialTheme.typography.bodySmall,
                                modifier = Modifier.padding(start = 4.dp),
                            )
                        }

                        // iOS Action Buttons (RoundedCornerShape(10.dp), height = 44.dp)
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
                                    val trimmedPath = rootPath.trim()
                                    if (trimmedPath.isEmpty()) {
                                        showEmptyPathError = true
                                        return@Button
                                    }
                                    if (canSubmitProject) {
                                        actions.onOpenProjectWithProfile(
                                            selectedHostId,
                                            trimmedPath,
                                            displayName.trim(),
                                            selectedProfile,
                                        )
                                    }
                                },
                                enabled = canSubmitProject,
                                modifier = Modifier
                                    .weight(1f)
                                    .height(44.dp),
                                shape = RoundedCornerShape(10.dp),
                                contentPadding = PaddingValues(horizontal = 16.dp),
                                colors = skeinPrimaryButtonColors(),
                            ) {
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

                        Spacer(Modifier.height(2.dp))
                    }
                }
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
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = RoundedCornerShape(10.dp),
        color = colors.surfaceInset,
        border = BorderStroke(
            width = if (isError) 1.dp else 0.5.dp,
            color = if (isError) tokens.statusFailed else tokens.hairlineBorder,
        ),
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = 44.dp)
                .padding(horizontal = 14.dp, vertical = 11.dp),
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
                singleLine = true,
                textStyle = textStyle,
                cursorBrush = SolidColor(colors.activeControlTint),
                modifier = Modifier.fillMaxWidth(),
            )
        }
    }
}
