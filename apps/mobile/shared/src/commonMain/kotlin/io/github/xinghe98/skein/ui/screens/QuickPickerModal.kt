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
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.state.MainTab
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.ConnectionPhaseBadge
import io.github.xinghe98.skein.ui.components.ProjectIdentityBadge
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.TransportPill
import io.github.xinghe98.skein.ui.components.harnessGlyph
import io.github.xinghe98.skein.ui.components.harnessShortName
import io.github.xinghe98.skein.ui.theme.RadiusCard
import io.github.xinghe98.skein.ui.theme.RadiusLG
import io.github.xinghe98.skein.ui.theme.RadiusPill
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.Space4

private enum class QuickPickerCategory {
    ALL,
    THREADS,
    FILES,
    HOSTS,
}

private sealed class PickerEntry {
    abstract val key: String
    abstract val score: Int

    data class ThreadEntry(
        override val key: String,
        override val score: Int,
        val session: Session,
        val projectName: String,
        val branch: String,
    ) : PickerEntry()

    data class FileEntry(
        override val key: String,
        override val score: Int,
        val path: String,
        val worktreeId: String,
        val projectId: String,
        val hostId: String,
        val projectName: String,
        val modified: Boolean,
    ) : PickerEntry()

    data class HostEntry(
        override val key: String,
        override val score: Int,
        val hostState: HostState,
    ) : PickerEntry()
}

@Composable
fun QuickPickerModal(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    var query by remember { mutableStateOf("") }
    var category by remember { mutableStateOf(QuickPickerCategory.ALL) }

    val projectMap = remember(uiState.projects) { uiState.projects.associateBy { it.id } }
    val worktreeProjectMap = remember(uiState.worktrees) {
        buildMap {
            uiState.worktrees.forEach { (pid, list) ->
                list.forEach { wt -> put(wt.id, pid) }
            }
        }
    }
    val noProjectLabel = skeinString(SkeinStr.sidebar_no_project)

    val entries = remember(
        query,
        category,
        uiState.sessions,
        uiState.projects,
        uiState.worktrees,
        uiState.worktreeFiles,
        uiState.diffs,
        uiState.hosts,
        noProjectLabel,
    ) {
        val trimmedQuery = query.trim()
        val result = mutableListOf<PickerEntry>()

        if (category == QuickPickerCategory.ALL || category == QuickPickerCategory.THREADS) {
            uiState.sessions.forEach { sess ->
                val projName = projectMap[sess.projectId]?.name?.ifBlank { noProjectLabel } ?: noProjectLabel
                val branch = sess.sourceContext?.branch?.ifBlank { "" }
                    ?: uiState.worktreeForSession(sess.id)?.branch.orEmpty()
                val haystack = "${sess.title} $projName $branch ${sess.harness} ${sess.model} ${sess.id}"
                val score = fuzzyMatchScore(trimmedQuery, haystack)
                if (score != null) {
                    result += PickerEntry.ThreadEntry(
                        key = "thread:${sess.id}",
                        score = score + 20,
                        session = sess,
                        projectName = projName,
                        branch = branch,
                    )
                }
            }
        }

        if (category == QuickPickerCategory.ALL || category == QuickPickerCategory.FILES) {
            val seenFiles = HashSet<String>()
            val modifiedKeys = HashSet<String>()
            uiState.diffs.forEach { (wtId, diffPayload) ->
                val resolvedWtId = diffPayload.worktreeId.ifBlank { wtId }
                val pid = worktreeProjectMap[resolvedWtId].orEmpty()
                val proj = projectMap[pid]
                val projName = proj?.name?.ifBlank { noProjectLabel } ?: noProjectLabel
                val hostId = proj?.hostId.orEmpty()
                diffPayload.files.forEach { stat ->
                    if (stat.path.isBlank()) return@forEach
                    val dedupKey = "$resolvedWtId::${stat.path}"
                    modifiedKeys += dedupKey
                    if (seenFiles.add(dedupKey)) {
                        val score = fuzzyMatchScore(trimmedQuery, "${stat.path} $projName")
                        if (score != null) {
                            result += PickerEntry.FileEntry(
                                key = "file:$dedupKey",
                                score = score + 15,
                                path = stat.path,
                                worktreeId = resolvedWtId,
                                projectId = pid,
                                hostId = hostId,
                                projectName = projName,
                                modified = true,
                            )
                        }
                    }
                }
            }
            uiState.worktreeFiles.forEach { (wtId, files) ->
                val pid = worktreeProjectMap[wtId].orEmpty()
                val proj = projectMap[pid]
                val projName = proj?.name?.ifBlank { noProjectLabel } ?: noProjectLabel
                val hostId = proj?.hostId.orEmpty()
                for (path in files) {
                    if (path.isBlank()) continue
                    val dedupKey = "$wtId::$path"
                    if (!seenFiles.add(dedupKey)) continue
                    val score = fuzzyMatchScore(trimmedQuery, "$path $projName")
                    if (score != null) {
                        result += PickerEntry.FileEntry(
                            key = "file:$dedupKey",
                            score = score,
                            path = path,
                            worktreeId = wtId,
                            projectId = pid,
                            hostId = hostId,
                            projectName = projName,
                            modified = dedupKey in modifiedKeys,
                        )
                    }
                }
            }
        }

        if (category == QuickPickerCategory.ALL || category == QuickPickerCategory.HOSTS) {
            uiState.hosts.forEach { hs ->
                val haystack = "${hs.host.name} ${hs.host.address} ${hs.effectiveMode} ${hs.phase} ${hs.host.id}"
                val score = fuzzyMatchScore(trimmedQuery, haystack)
                if (score != null) {
                    result += PickerEntry.HostEntry(
                        key = "host:${hs.host.id}",
                        score = score + 10,
                        hostState = hs,
                    )
                }
            }
        }

        if (trimmedQuery.isNotEmpty()) {
            result.sortByDescending { it.score }
        }
        result.take(150)
    }

    Dialog(
        onDismissRequest = actions.onCloseQuickPicker,
        properties = DialogProperties(
            dismissOnBackPress = true,
            dismissOnClickOutside = true,
            usePlatformDefaultWidth = false,
        ),
    ) {
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(tokens.backdropScrim)
                .clickable(onClick = actions.onCloseQuickPicker)
                .imePadding()
                .padding(horizontal = Space4, vertical = Space4),
            contentAlignment = Alignment.TopCenter,
        ) {
            Surface(
                modifier = Modifier
                    .widthIn(max = 640.dp)
                    .fillMaxWidth()
                    .heightIn(max = 620.dp)
                    .clickable(enabled = false, onClick = {}),
                shape = RoundedCornerShape(RadiusCard),
                color = tokens.popoverBg,
                border = BorderStroke(1.dp, tokens.hairlineBorder),
                shadowElevation = 8.dp,
            ) {
                Column(modifier = Modifier.fillMaxWidth()) {
                    // Header
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(start = Space4, end = Space2, top = Space3, bottom = Space2),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(Space2),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.Search,
                            contentDescription = null,
                            tint = colors.accent,
                            modifier = Modifier.size(20.dp),
                        )
                        Text(
                            text = skeinString(SkeinStr.picker_title),
                            color = colors.text,
                            style = MaterialTheme.typography.titleMedium,
                            modifier = Modifier.weight(1f),
                        )
                        IconButton(onClick = actions.onCloseQuickPicker) {
                            Icon(
                                imageVector = Icons.Outlined.Close,
                                contentDescription = skeinString(SkeinStr.common_close),
                                tint = colors.textMuted,
                            )
                        }
                    }

                    // Search field
                    OutlinedTextField(
                        value = query,
                        onValueChange = { query = it },
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = Space4),
                        singleLine = true,
                        placeholder = {
                            Text(
                                text = skeinString(SkeinStr.picker_placeholder),
                                color = colors.textMuted,
                                style = MaterialTheme.typography.bodyMedium,
                            )
                        },
                        trailingIcon = if (query.isNotEmpty()) {
                            {
                                IconButton(onClick = { query = "" }) {
                                    Icon(
                                        imageVector = Icons.Outlined.Close,
                                        contentDescription = skeinString(SkeinStr.common_clear),
                                        tint = colors.textMuted,
                                        modifier = Modifier.size(18.dp),
                                    )
                                }
                            }
                        } else {
                            null
                        },
                        textStyle = MaterialTheme.typography.bodyMedium.copy(color = colors.text),
                        shape = RoundedCornerShape(RadiusLG),
                        colors = OutlinedTextFieldDefaults.colors(
                            focusedBorderColor = tokens.activeBorder,
                            unfocusedBorderColor = tokens.hairlineBorder,
                            focusedContainerColor = colors.surfaceInset,
                            unfocusedContainerColor = colors.surfaceInset,
                        ),
                    )

                    // 4 Category Chips (All / Threads / Files / Hosts — strictly no Vim actions)
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .horizontalScroll(rememberScrollState())
                            .padding(horizontal = Space4, vertical = Space3),
                        horizontalArrangement = Arrangement.spacedBy(Space2),
                    ) {
                        PickerCategoryChip(
                            label = skeinString(SkeinStr.picker_tab_all),
                            selected = category == QuickPickerCategory.ALL,
                            onClick = { category = QuickPickerCategory.ALL },
                        )
                        PickerCategoryChip(
                            label = skeinString(SkeinStr.picker_tab_threads),
                            selected = category == QuickPickerCategory.THREADS,
                            onClick = { category = QuickPickerCategory.THREADS },
                        )
                        PickerCategoryChip(
                            label = skeinString(SkeinStr.picker_tab_files),
                            selected = category == QuickPickerCategory.FILES,
                            onClick = { category = QuickPickerCategory.FILES },
                        )
                        PickerCategoryChip(
                            label = skeinString(SkeinStr.picker_tab_hosts),
                            selected = category == QuickPickerCategory.HOSTS,
                            onClick = { category = QuickPickerCategory.HOSTS },
                        )
                    }

                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(1.dp)
                            .background(tokens.hairlineBorder),
                    )

                    if (entries.isEmpty()) {
                        Box(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = Space4, vertical = 32.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                text = skeinString(SkeinStr.picker_empty, query.trim()),
                                color = colors.textMuted,
                                style = MaterialTheme.typography.bodyMedium,
                            )
                        }
                    } else {
                        LazyColumn(
                            modifier = Modifier
                                .fillMaxWidth()
                                .weight(1f, fill = false),
                            contentPadding = PaddingValues(vertical = Space2, horizontal = Space2),
                            verticalArrangement = Arrangement.spacedBy(2.dp),
                        ) {
                            items(entries, key = { it.key }) { entry ->
                                when (entry) {
                                    is PickerEntry.ThreadEntry -> PickerThreadRow(
                                        entry = entry,
                                        onClick = {
                                            actions.onOpenThread(entry.session.id)
                                            actions.onCloseQuickPicker()
                                        },
                                    )

                                    is PickerEntry.FileEntry -> PickerFileRow(
                                        entry = entry,
                                        onClick = {
                                            val targetSession = uiState.sessions.firstOrNull {
                                                entry.worktreeId.isNotBlank() && it.worktreeId == entry.worktreeId
                                            } ?: uiState.sessions.firstOrNull {
                                                entry.projectId.isNotBlank() && it.projectId == entry.projectId
                                            }
                                            if (targetSession != null) {
                                                actions.onOpenThread(targetSession.id)
                                            } else if (entry.projectId.isNotBlank()) {
                                                actions.onStartDraftSession(
                                                    entry.hostId,
                                                    entry.projectId,
                                                    entry.worktreeId,
                                                )
                                            }
                                            actions.onCloseQuickPicker()
                                        },
                                    )

                                    is PickerEntry.HostEntry -> PickerHostRow(
                                        entry = entry,
                                        onClick = {
                                            actions.onSelectTab(MainTab.HOSTS)
                                            actions.onCloseQuickPicker()
                                        },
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

@Composable
private fun PickerCategoryChip(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        onClick = onClick,
        modifier = Modifier.defaultMinSize(minHeight = 40.dp),
        shape = RoundedCornerShape(RadiusPill),
        color = if (selected) tokens.menuSelectedBg else Color.Transparent,
        border = BorderStroke(
            width = 1.dp,
            color = if (selected) tokens.activeBorder else tokens.hairlineBorder,
        ),
    ) {
        Box(
            modifier = Modifier.padding(horizontal = 14.dp, vertical = 8.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = label,
                color = if (selected) colors.accent else colors.textMuted,
                style = MaterialTheme.typography.labelMedium,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                maxLines = 1,
                softWrap = false,
            )
        }
    }
}

@Composable
private fun PickerThreadRow(
    entry: PickerEntry.ThreadEntry,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        onClick = onClick,
        modifier = Modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 52.dp),
        shape = RoundedCornerShape(RadiusLG),
        color = Color.Transparent,
    ) {
        Row(
            modifier = Modifier.padding(horizontal = Space3, vertical = Space2),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(Space2),
        ) {
            ProjectIdentityBadge(name = entry.projectName)
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = entry.session.title.ifBlank { entry.session.id },
                    color = colors.text,
                    style = MaterialTheme.typography.titleSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                val subtitle = listOf(entry.projectName, entry.branch, harnessShortName(entry.session.harness))
                    .filter { it.isNotBlank() }
                    .joinToString(" · ")
                Text(
                    text = subtitle,
                    color = tokens.mutedFileText,
                    style = SkeinTypographyTokens.monoSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            Text(
                text = harnessGlyph(entry.session.harness),
                color = colors.textMuted,
                style = SkeinTypographyTokens.monoMedium,
            )
        }
    }
}

@Composable
private fun PickerFileRow(
    entry: PickerEntry.FileEntry,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        onClick = onClick,
        modifier = Modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 52.dp),
        shape = RoundedCornerShape(RadiusLG),
        color = Color.Transparent,
    ) {
        Row(
            modifier = Modifier.padding(horizontal = Space3, vertical = Space2),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(Space2),
        ) {
            Icon(
                imageVector = Icons.Outlined.Description,
                contentDescription = null,
                tint = colors.textMuted,
                modifier = Modifier.size(18.dp),
            )
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = entry.path,
                    color = colors.text,
                    style = SkeinTypographyTokens.monoMedium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    text = entry.projectName,
                    color = tokens.mutedFileText,
                    style = MaterialTheme.typography.bodySmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            if (entry.modified) {
                SkeinPill(
                    label = skeinString(SkeinStr.autocomplete_badge_modified),
                    accentColor = tokens.statusWorking,
                    monospace = true,
                )
            }
        }
    }
}

@Composable
private fun PickerHostRow(
    entry: PickerEntry.HostEntry,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val host = entry.hostState.host
    Surface(
        onClick = onClick,
        modifier = Modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 52.dp),
        shape = RoundedCornerShape(RadiusLG),
        color = Color.Transparent,
    ) {
        Row(
            modifier = Modifier.padding(horizontal = Space3, vertical = Space2),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(Space2),
        ) {
            Icon(
                imageVector = Icons.Outlined.Dns,
                contentDescription = null,
                tint = colors.accent,
                modifier = Modifier.size(18.dp),
            )
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = host.name.ifBlank { host.id },
                    color = colors.text,
                    style = MaterialTheme.typography.titleSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                if (host.address.isNotBlank()) {
                    Text(
                        text = host.address,
                        color = tokens.mutedFileText,
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            TransportPill(mode = entry.hostState.effectiveMode)
            ConnectionPhaseBadge(phase = entry.hostState.phase)
        }
    }
}

internal fun fuzzyMatchScore(query: String, haystack: String): Int? {
    if (query.isEmpty()) return 0
    val q = query.lowercase()
    val h = haystack.lowercase()
    if (h.startsWith(q)) return 1000
    val subIdx = h.indexOf(q)
    if (subIdx >= 0) return (600 - subIdx).coerceAtLeast(350)

    var qi = 0
    var firstHit = -1
    var lastHit = -1
    for (hi in h.indices) {
        if (h[hi] == q[qi]) {
            if (firstHit < 0) firstHit = hi
            lastHit = hi
            qi++
            if (qi == q.length) {
                val spread = (lastHit - firstHit) - q.length
                return (300 - spread).coerceAtLeast(1)
            }
        }
    }
    return null
}
