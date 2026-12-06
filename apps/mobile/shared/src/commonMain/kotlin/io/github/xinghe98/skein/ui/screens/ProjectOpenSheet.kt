package io.github.xinghe98.skein.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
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
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.FolderOpen
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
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
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.ConnectionPhaseBadge
import io.github.xinghe98.skein.ui.components.ProjectIdentityBadge
import io.github.xinghe98.skein.ui.components.skeinOutlinedButtonColors
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.theme.RadiusCard
import io.github.xinghe98.skein.ui.theme.RadiusLG
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.Space4

/**
 * Strict modal sheet for opening a Git project on a connected host.
 *
 * Clicking the backdrop or pressing system Back never dismisses this dialog;
 * only the explicit Close (`✕`) or Cancel button dismisses it, forwarding
 * `dismissedEmpty = uiState.projects.isEmpty()` to [SkeinUiActions.onCloseProjectModal].
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun ProjectOpenSheet(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val sortedHosts = remember(uiState.hosts) {
        uiState.hosts.sortedByDescending { it.isLive || it.host.connected }
    }
    var selectedHostId by remember {
        mutableStateOf(sortedHosts.firstOrNull()?.host?.id.orEmpty())
    }
    var rootPath by remember { mutableStateOf("") }
    var displayName by remember { mutableStateOf("") }
    var showEmptyPathError by remember { mutableStateOf(false) }

    LaunchedEffect(sortedHosts) {
        if (selectedHostId.isBlank() || sortedHosts.none { it.host.id == selectedHostId }) {
            selectedHostId = sortedHosts.firstOrNull()?.host?.id.orEmpty()
        }
    }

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
                .imePadding()
                .padding(horizontal = Space4, vertical = Space4),
            contentAlignment = Alignment.Center,
        ) {
            Surface(
                modifier = Modifier
                    .widthIn(max = 560.dp)
                    .fillMaxWidth(),
                shape = RoundedCornerShape(RadiusCard),
                color = tokens.popoverBg,
                border = BorderStroke(1.dp, tokens.hairlineBorder),
                shadowElevation = 8.dp,
            ) {
                Column(
                    modifier = Modifier
                        .verticalScroll(rememberScrollState())
                        .padding(Space4),
                    verticalArrangement = Arrangement.spacedBy(Space3),
                ) {
                    // Header with explicit ✕ dismiss
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.Top,
                        horizontalArrangement = Arrangement.spacedBy(Space2),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.FolderOpen,
                            contentDescription = null,
                            tint = colors.accent,
                            modifier = Modifier
                                .padding(top = 2.dp)
                                .size(22.dp),
                        )
                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(2.dp),
                        ) {
                            Text(
                                text = skeinString(SkeinStr.project_modal_title),
                                color = colors.text,
                                style = MaterialTheme.typography.titleMedium,
                            )
                            Text(
                                text = skeinString(SkeinStr.project_modal_subtitle),
                                color = colors.textMuted,
                                style = MaterialTheme.typography.bodySmall,
                            )
                        }
                        IconButton(onClick = onExplicitDismiss) {
                            Icon(
                                imageVector = Icons.Outlined.Close,
                                contentDescription = skeinString(SkeinStr.common_close),
                                tint = colors.textMuted,
                            )
                        }
                    }

                    // Target Host Picker
                    Column(verticalArrangement = Arrangement.spacedBy(Space2)) {
                        Text(
                            text = skeinString(SkeinStr.project_target_host_label),
                            color = colors.text,
                            style = MaterialTheme.typography.labelMedium,
                            fontWeight = FontWeight.SemiBold,
                        )
                        if (sortedHosts.isEmpty()) {
                            Surface(
                                modifier = Modifier.fillMaxWidth(),
                                shape = RoundedCornerShape(RadiusLG),
                                color = colors.surfaceInset,
                                border = BorderStroke(1.dp, tokens.hairlineBorder),
                            ) {
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .padding(Space3),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(Space2),
                                ) {
                                    Text(
                                        text = skeinString(SkeinStr.hosts_empty_title),
                                        color = colors.textMuted,
                                        style = MaterialTheme.typography.bodySmall,
                                        modifier = Modifier.weight(1f),
                                    )
                                    OutlinedButton(
                                        onClick = {
                                            actions.onCloseProjectModal(false)
                                            actions.onOpenPairing()
                                        },
                                        modifier = Modifier.defaultMinSize(minHeight = 40.dp),
                                        shape = RoundedCornerShape(RadiusLG),
                                        border = BorderStroke(1.dp, colors.borderControl),
                                        colors = skeinOutlinedButtonColors(contentColor = colors.accent),
                                    ) {
                                        Text(
                                            text = skeinString(SkeinStr.hosts_pair_action),
                                            style = MaterialTheme.typography.labelMedium,
                                            maxLines = 1,
                                            softWrap = false,
                                        )
                                    }
                                }
                            }
                        } else {
                            FlowRow(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(Space2),
                                verticalArrangement = Arrangement.spacedBy(Space2),
                            ) {
                                sortedHosts.forEach { hs ->
                                    val selected = hs.host.id == selectedHostId
                                    Surface(
                                        onClick = { selectedHostId = hs.host.id },
                                        modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                                        shape = RoundedCornerShape(RadiusLG),
                                        color = if (selected) tokens.menuSelectedBg else colors.surfaceInset,
                                        border = BorderStroke(
                                            width = if (selected) 1.5.dp else 1.dp,
                                            color = if (selected) tokens.activeBorder else tokens.hairlineBorder,
                                        ),
                                    ) {
                                        Row(
                                            modifier = Modifier.padding(horizontal = Space3, vertical = Space2),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(Space2),
                                        ) {
                                            Text(
                                                text = hs.host.name.ifBlank { hs.host.id },
                                                color = if (selected) colors.accent else colors.text,
                                                style = MaterialTheme.typography.labelMedium,
                                                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                            ConnectionPhaseBadge(phase = hs.phase)
                                        }
                                    }
                                }
                            }
                        }
                    }

                    // Existing Opened Projects Quick List
                    if (uiState.projects.isNotEmpty()) {
                        Column(verticalArrangement = Arrangement.spacedBy(Space2)) {
                            Text(
                                text = skeinString(SkeinStr.project_recent_section),
                                color = colors.text,
                                style = MaterialTheme.typography.labelMedium,
                                fontWeight = FontWeight.SemiBold,
                            )
                            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                uiState.projects.forEach { proj ->
                                    Surface(
                                        onClick = {
                                            actions.onCloseProjectModal(false)
                                            actions.onStartDraftSession(proj.hostId, proj.id, "")
                                        },
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .defaultMinSize(minHeight = 48.dp),
                                        shape = RoundedCornerShape(RadiusLG),
                                        color = colors.surfaceInset,
                                        border = BorderStroke(1.dp, tokens.hairlineBorder),
                                    ) {
                                        Row(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .padding(horizontal = Space3, vertical = Space2),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(Space2),
                                        ) {
                                            ProjectIdentityBadge(name = proj.name.ifBlank { proj.id })
                                            Column(
                                                modifier = Modifier.weight(1f),
                                                verticalArrangement = Arrangement.spacedBy(2.dp),
                                            ) {
                                                Text(
                                                    text = proj.name.ifBlank { proj.id },
                                                    color = colors.text,
                                                    style = MaterialTheme.typography.titleSmall,
                                                    maxLines = 1,
                                                    overflow = TextOverflow.Ellipsis,
                                                )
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
                    }

                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(1.dp)
                            .background(tokens.hairlineBorder),
                    )

                    // Repository Root Path Input
                    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text(
                            text = skeinString(SkeinStr.project_path_label),
                            color = colors.text,
                            style = MaterialTheme.typography.labelMedium,
                            fontWeight = FontWeight.SemiBold,
                        )
                        OutlinedTextField(
                            value = rootPath,
                            onValueChange = {
                                rootPath = it
                                if (showEmptyPathError && it.isNotBlank()) {
                                    showEmptyPathError = false
                                }
                            },
                            modifier = Modifier.fillMaxWidth(),
                            singleLine = true,
                            isError = showEmptyPathError,
                            placeholder = {
                                Text(
                                    text = skeinString(SkeinStr.project_path_placeholder),
                                    color = colors.textMuted,
                                    style = SkeinTypographyTokens.monoMedium,
                                )
                            },
                            textStyle = SkeinTypographyTokens.monoMedium.copy(color = colors.text),
                            shape = RoundedCornerShape(RadiusLG),
                            colors = OutlinedTextFieldDefaults.colors(
                                focusedBorderColor = tokens.activeBorder,
                                unfocusedBorderColor = colors.borderControl,
                                errorBorderColor = tokens.statusFailed,
                                focusedContainerColor = colors.surfaceInset,
                                unfocusedContainerColor = colors.surfaceInset,
                            ),
                        )
                        if (showEmptyPathError) {
                            Text(
                                text = skeinString(SkeinStr.project_err_empty_path),
                                color = tokens.statusFailed,
                                style = MaterialTheme.typography.bodySmall,
                            )
                        }
                    }

                    // Optional Display Name Input
                    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text(
                            text = skeinString(SkeinStr.project_name_label),
                            color = colors.text,
                            style = MaterialTheme.typography.labelMedium,
                            fontWeight = FontWeight.SemiBold,
                        )
                        OutlinedTextField(
                            value = displayName,
                            onValueChange = { displayName = it },
                            modifier = Modifier.fillMaxWidth(),
                            singleLine = true,
                            placeholder = {
                                Text(
                                    text = skeinString(SkeinStr.project_name_placeholder),
                                    color = colors.textMuted,
                                    style = MaterialTheme.typography.bodyMedium,
                                )
                            },
                            textStyle = MaterialTheme.typography.bodyMedium.copy(color = colors.text),
                            shape = RoundedCornerShape(RadiusLG),
                            colors = OutlinedTextFieldDefaults.colors(
                                focusedBorderColor = tokens.activeBorder,
                                unfocusedBorderColor = colors.borderControl,
                                focusedContainerColor = colors.surfaceInset,
                                unfocusedContainerColor = colors.surfaceInset,
                            ),
                        )
                    }

                    // Action Buttons
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(Space2),
                    ) {
                        OutlinedButton(
                            onClick = onExplicitDismiss,
                            modifier = Modifier
                                .weight(1f)
                                .defaultMinSize(minHeight = 48.dp),
                            shape = RoundedCornerShape(RadiusLG),
                            border = BorderStroke(1.dp, colors.borderControl),
                            contentPadding = PaddingValues(horizontal = 12.dp, vertical = 10.dp),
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
                                if (selectedHostId.isNotBlank()) {
                                    actions.onOpenProject(selectedHostId, trimmedPath, displayName.trim())
                                }
                            },
                            enabled = selectedHostId.isNotBlank(),
                            modifier = Modifier
                                .weight(1f)
                                .defaultMinSize(minHeight = 48.dp),
                            shape = RoundedCornerShape(RadiusLG),
                            contentPadding = PaddingValues(horizontal = 12.dp, vertical = 10.dp),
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
                }
            }
        }
    }
}
