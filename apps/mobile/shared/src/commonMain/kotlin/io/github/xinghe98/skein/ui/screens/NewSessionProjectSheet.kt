package io.github.xinghe98.skein.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.CreateNewFolder
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.SkeinIconTile
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinProjectTile
import io.github.xinghe98.skein.ui.components.SkeinSegmentedGroup
import io.github.xinghe98.skein.ui.components.SkeinSegmentedRow
import io.github.xinghe98.skein.ui.components.SkeinTonalCircleButton
import io.github.xinghe98.skein.ui.components.buildUniqueLazyKeys
import io.github.xinghe98.skein.ui.components.skeinDisabledGrayscale
import io.github.xinghe98.skein.ui.components.skeinInsetGroupBorder
import io.github.xinghe98.skein.ui.components.skeinSegmentShape
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTokens
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens

internal enum class ProjectPickerHostStatus {
    ONLINE,
    SYNCING,
    OFFLINE,
}

internal data class ProjectPickerHostGroup(
    val hostId: String,
    val hostName: String,
    val status: ProjectPickerHostStatus,
    val isLocal: Boolean,
    val projects: List<Project>,
)

private fun ProjectPickerHostStatus.sortRank(): Int = when (this) {
    ProjectPickerHostStatus.ONLINE -> 0
    ProjectPickerHostStatus.SYNCING -> 1
    ProjectPickerHostStatus.OFFLINE -> 2
}

/**
 * Pure helper that filters, groups, and sorts projects by host status and locality for
 * [NewSessionProjectSheet].
 *
 * - Matches case-insensitive trimmed substring across `project.name`, `project.rootPath`,
 *   `project.hostId`, and resolved `hostName`.
 * - Resolves host status from [hosts]: when [hosts] is empty (e.g. demo/preview or single
 *   implicit host), treats hosts as [ProjectPickerHostStatus.ONLINE]; otherwise prioritizes
 *   [HostState.isConnectingOrSyncing] -> [ProjectPickerHostStatus.SYNCING],
 *   `isLive || host.connected` -> [ProjectPickerHostStatus.ONLINE], else
 *   [ProjectPickerHostStatus.OFFLINE].
 * - Sorts groups: `ONLINE` -> `SYNCING` -> `OFFLINE`; within the same status tier, local host
 *   first (`hostId == "host-local"` or `TRANSPORT_LOCAL`), then case-insensitive host name.
 * - Preserves original project order within each host group.
 */
internal fun buildNewSessionProjectGroups(
    projects: List<Project>,
    hosts: List<HostState>,
    query: String,
): List<ProjectPickerHostGroup> {
    if (projects.isEmpty()) return emptyList()

    val hostsById = LinkedHashMap<String, HostState>(hosts.size)
    hosts.forEach { hs ->
        val id = hs.host.id.trim()
        if (id.isNotEmpty() && id !in hostsById) {
            hostsById[id] = hs
        }
    }

    val needle = query.trim().lowercase()
    val groupedProjects = LinkedHashMap<String, MutableList<Project>>()
    val resolvedHostById = HashMap<String, HostState?>()

    for (proj in projects) {
        val rawHostId = proj.hostId.trim()
        val hostState = hostsById[rawHostId]
            ?: if (rawHostId.isEmpty() && hosts.size == 1) hosts.first() else null
        val normalizedHostId = hostState?.host?.id?.trim()?.ifEmpty { rawHostId } ?: rawHostId
        val hostName = hostState?.host?.name?.trim().orEmpty().ifBlank { normalizedHostId }

        val matches = needle.isEmpty() ||
            proj.name.lowercase().contains(needle) ||
            proj.rootPath.lowercase().contains(needle) ||
            proj.hostId.lowercase().contains(needle) ||
            hostName.lowercase().contains(needle)
        if (!matches) continue

        if (normalizedHostId !in resolvedHostById) {
            resolvedHostById[normalizedHostId] = hostState
        }
        groupedProjects.getOrPut(normalizedHostId) { mutableListOf() }.add(proj)
    }

    if (groupedProjects.isEmpty()) return emptyList()

    return groupedProjects.entries
        .map { (normalizedHostId, groupProjects) ->
            val hostState = resolvedHostById[normalizedHostId]
            val hostName = hostState?.host?.name?.trim().orEmpty().ifBlank { normalizedHostId }
            val status = when {
                hosts.isEmpty() -> ProjectPickerHostStatus.ONLINE
                hostState == null -> ProjectPickerHostStatus.OFFLINE
                hostState.isConnectingOrSyncing -> ProjectPickerHostStatus.SYNCING
                hostState.isLive || hostState.host.connected -> ProjectPickerHostStatus.ONLINE
                else -> ProjectPickerHostStatus.OFFLINE
            }
            val isLocal = normalizedHostId.equals("host-local", ignoreCase = true) ||
                hostState?.host?.mode.equals(ProtocolConstants.TRANSPORT_LOCAL, ignoreCase = true) ||
                hostState?.effectiveMode.equals(ProtocolConstants.TRANSPORT_LOCAL, ignoreCase = true)
            ProjectPickerHostGroup(
                hostId = normalizedHostId,
                hostName = hostName,
                status = status,
                isLocal = isLocal,
                projects = groupProjects.toList(),
            )
        }
        .sortedWith(
            compareBy<ProjectPickerHostGroup>(
                { it.status.sortRank() },
                { !it.isLocal },
                { it.hostName.lowercase() },
                { it.hostId.lowercase() },
            ),
        )
}

/**
 * Global New Session project selector bottom sheet.
 *
 * Lets the user pick an online host's project before starting a draft thread, or jump directly
 * to opening a new project folder / Git repository.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun NewSessionProjectSheet(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    activeProjectId: String? = null,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    var searchQuery by remember { mutableStateOf("") }

    val groups = remember(uiState.projects, uiState.hosts, searchQuery) {
        buildNewSessionProjectGroups(
            projects = uiState.projects,
            hosts = uiState.hosts,
            query = searchQuery,
        )
    }
    val groupHeaderKeys = remember(groups) {
        buildUniqueLazyKeys(groups) { idx, g ->
            "nspp-host:${g.hostId.ifBlank { "idx-$idx" }}"
        }
    }

    ModalBottomSheet(
        onDismissRequest = actions.onCloseNewSessionProjectPicker,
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
                .imePadding()
                .padding(horizontal = 16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            // Header: title + subtitle + trailing tonal close circle
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 4.dp),
                verticalAlignment = Alignment.Top,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Text(
                        text = skeinString(SkeinStr.new_thread_picker_title),
                        color = colors.text,
                        style = MaterialTheme.typography.titleLarge,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Text(
                        text = skeinString(SkeinStr.new_thread_picker_subtitle),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodySmall,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.Close,
                    contentDescription = skeinString(SkeinStr.common_close),
                    onClick = actions.onCloseNewSessionProjectPicker,
                    size = 32.dp,
                    iconSize = 16.dp,
                )
            }

            // Inset rounded-10 search bar (no auto-focus so thumb selection is immediate)
            NewSessionProjectSearchBar(
                query = searchQuery,
                placeholder = skeinString(SkeinStr.new_thread_picker_search_placeholder),
                onQueryChanged = { searchQuery = it },
            )

            // Scrollable host-grouped segmented project list
            if (groups.isEmpty()) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(vertical = 28.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Text(
                        text = skeinString(SkeinStr.new_thread_picker_no_matches),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodyMedium,
                    )
                }
            } else {
                LazyColumn(
                    modifier = Modifier
                        .fillMaxWidth()
                        .weight(1f, fill = false)
                        .heightIn(max = 440.dp),
                    contentPadding = PaddingValues(bottom = 4.dp),
                ) {
                    groups.forEachIndexed { groupIdx, group ->
                        val headerKey = groupHeaderKeys[groupIdx]
                        val isOnline = group.status == ProjectPickerHostStatus.ONLINE
                        val dotColor = when (group.status) {
                            ProjectPickerHostStatus.ONLINE -> tokens.statusDone
                            ProjectPickerHostStatus.SYNCING -> tokens.statusApproval
                            ProjectPickerHostStatus.OFFLINE -> tokens.statusMuted
                        }
                        val statusLabelKey = when (group.status) {
                            ProjectPickerHostStatus.ONLINE -> null
                            ProjectPickerHostStatus.SYNCING -> SkeinStr.new_thread_picker_host_syncing
                            ProjectPickerHostStatus.OFFLINE -> SkeinStr.new_thread_picker_host_offline
                        }

                        item(key = headerKey) {
                            val displayHostName = if (
                                group.isLocal && (
                                    group.hostName.isBlank() ||
                                        group.hostName.equals("local", ignoreCase = true) ||
                                        group.hostName.equals("localhost", ignoreCase = true) ||
                                        group.hostName.equals("host-local", ignoreCase = true)
                                    )
                            ) {
                                skeinString(SkeinStr.sidebar_host_local)
                            } else {
                                group.hostName.ifBlank { skeinString(SkeinStr.sidebar_host_local) }
                            }
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(
                                        start = 4.dp,
                                        end = 4.dp,
                                        top = if (groupIdx == 0) 2.dp else 14.dp,
                                        bottom = 6.dp,
                                    ),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(6.dp),
                            ) {
                                Icon(
                                    imageVector = Icons.Outlined.Dns,
                                    contentDescription = null,
                                    tint = colors.textMuted,
                                    modifier = Modifier.size(14.dp),
                                )
                                Text(
                                    text = displayHostName,
                                    color = colors.textMuted,
                                    style = MaterialTheme.typography.labelMedium,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f, fill = false),
                                )
                                Box(
                                    modifier = Modifier
                                        .size(7.dp)
                                        .clip(CircleShape)
                                        .background(dotColor),
                                )
                                if (statusLabelKey != null) {
                                    Text(
                                        text = skeinString(statusLabelKey),
                                        color = colors.textMuted,
                                        style = MaterialTheme.typography.labelSmall,
                                        maxLines = 1,
                                        softWrap = false,
                                    )
                                }
                            }
                        }

                        val projectKeys = buildUniqueLazyKeys(group.projects) { pIdx, p ->
                            "nspp-proj:$headerKey:${p.id.ifBlank { "idx-$pIdx" }}"
                        }
                        itemsIndexed(
                            items = group.projects,
                            key = { idx, _ -> projectKeys[idx] },
                        ) { projIdx, proj ->
                            val shape = skeinSegmentShape(
                                index = projIdx,
                                count = group.projects.size,
                                outer = 12.dp,
                                inner = 0.dp,
                            )
                            val showBottomDivider = projIdx < group.projects.lastIndex
                            val isCurrent = !activeProjectId.isNullOrBlank() &&
                                proj.id == activeProjectId &&
                                isOnline

                            Box(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .skeinInsetGroupBorder(
                                        index = projIdx,
                                        count = group.projects.size,
                                        outerRadius = 12.dp,
                                        borderColor = tokens.hairlineBorder,
                                    ),
                            ) {
                                SkeinSegmentedRow(
                                    shape = shape,
                                    modifier = Modifier.defaultMinSize(minHeight = 48.dp),
                                    selected = isCurrent,
                                    contentPadding = PaddingValues(horizontal = 14.dp, vertical = 10.dp),
                                    showBottomDivider = showBottomDivider,
                                    onClick = if (isOnline) {
                                        {
                                            actions.onCloseNewSessionProjectPicker()
                                            actions.onStartDraftSession(
                                                proj.hostId.ifBlank { group.hostId },
                                                proj.id,
                                                "",
                                            )
                                        }
                                    } else {
                                        null
                                    },
                                ) {
                                    Row(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .skeinDisabledGrayscale(
                                                disabled = !isOnline,
                                                consumePointerEvents = false,
                                            ),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                                    ) {
                                        SkeinProjectTile(
                                            name = proj.name.ifBlank { proj.id },
                                            size = 34.dp,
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
                                                    fontWeight = FontWeight.SemiBold,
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
                                            if (proj.rootPath.isNotBlank()) {
                                                Text(
                                                    text = proj.rootPath,
                                                    color = tokens.mutedFileText,
                                                    style = SkeinTypographyTokens.monoSmall,
                                                    maxLines = 1,
                                                    overflow = TextOverflow.Ellipsis,
                                                )
                                            }
                                        }
                                        if (isCurrent) {
                                            Box(
                                                modifier = Modifier
                                                    .size(24.dp)
                                                    .clip(CircleShape)
                                                    .background(colors.activeControlTint),
                                                contentAlignment = Alignment.Center,
                                            ) {
                                                Icon(
                                                    imageVector = Icons.Outlined.Check,
                                                    contentDescription = skeinString(SkeinStr.new_thread_picker_current_badge),
                                                    tint = SkeinTokens.contrastInk(colors.activeControlTint),
                                                    modifier = Modifier.size(14.dp),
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

            // Pinned Footer Action Row (+ Open project…)
            SkeinSegmentedGroup(
                count = 1,
                horizontalPadding = 0.dp,
            ) { _, shape ->
                SkeinSegmentedRow(
                    shape = shape,
                    modifier = Modifier.defaultMinSize(minHeight = 48.dp),
                    contentPadding = PaddingValues(horizontal = 14.dp, vertical = 10.dp),
                    onClick = {
                        actions.onCloseNewSessionProjectPicker()
                        actions.onOpenProjectModal()
                    },
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        SkeinIconTile(
                            icon = Icons.Outlined.CreateNewFolder,
                            tint = colors.activeControlTint,
                            size = 34.dp,
                            iconSize = 18.dp,
                            cornerRadius = 8.dp,
                        )
                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(2.dp),
                        ) {
                            Text(
                                text = skeinString(SkeinStr.new_thread_picker_open_project),
                                color = colors.text,
                                style = MaterialTheme.typography.titleSmall,
                                fontWeight = FontWeight.SemiBold,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                            Text(
                                text = skeinString(SkeinStr.new_thread_picker_open_project_hint),
                                color = colors.textMuted,
                                style = MaterialTheme.typography.bodySmall,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
            }

            Spacer(modifier = Modifier.height(6.dp))
        }
    }
}

@Composable
private fun NewSessionProjectSearchBar(
    query: String,
    placeholder: String,
    onQueryChanged: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = RoundedCornerShape(10.dp),
        color = tokens.sliderTrackBg,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 40.dp)
                .padding(start = 12.dp, end = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Icon(
                imageVector = Icons.Outlined.Search,
                contentDescription = null,
                tint = colors.textMuted,
                modifier = Modifier.size(16.dp),
            )
            Box(
                modifier = Modifier.weight(1f),
                contentAlignment = Alignment.CenterStart,
            ) {
                if (query.isEmpty()) {
                    Text(
                        text = placeholder,
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodyMedium,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                BasicTextField(
                    value = query,
                    onValueChange = onQueryChanged,
                    singleLine = true,
                    textStyle = MaterialTheme.typography.bodyMedium.copy(color = colors.text),
                    cursorBrush = SolidColor(colors.activeControlTint),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            if (query.isNotEmpty()) {
                IconButton(
                    onClick = { onQueryChanged("") },
                    modifier = Modifier.size(32.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Close,
                        contentDescription = skeinString(SkeinStr.common_clear),
                        tint = colors.textMuted,
                        modifier = Modifier.size(15.dp),
                    )
                }
            }
        }
    }
}
