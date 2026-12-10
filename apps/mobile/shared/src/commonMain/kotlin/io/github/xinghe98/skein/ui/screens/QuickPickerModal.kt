package io.github.xinghe98.skein.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AccountTree
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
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
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.state.MainTab
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.ConnectionPhaseBadge
import io.github.xinghe98.skein.ui.components.SkeinActionPill
import io.github.xinghe98.skein.ui.components.SkeinBackButton
import io.github.xinghe98.skein.ui.components.SkeinEmptyState
import io.github.xinghe98.skein.ui.components.SkeinHarnessTile
import io.github.xinghe98.skein.ui.components.SkeinIconTile
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinProjectTile
import io.github.xinghe98.skein.ui.components.SkeinSectionHeader
import io.github.xinghe98.skein.ui.components.SkeinSegmentedGap
import io.github.xinghe98.skein.ui.components.SkeinSegmentedRow
import io.github.xinghe98.skein.ui.components.SkeinTonalCircleButton
import io.github.xinghe98.skein.ui.components.TransportPill
import io.github.xinghe98.skein.ui.components.harnessShortName
import io.github.xinghe98.skein.ui.components.skeinSegmentShape
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens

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

private data class PickerSections(
    val threads: List<PickerEntry.ThreadEntry>,
    val files: List<PickerEntry.FileEntry>,
    val hosts: List<PickerEntry.HostEntry>,
) {
    val totalCount: Int get() = threads.size + files.size + hosts.size
}

@Composable
fun QuickPickerModal(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
) {
    val colors = SkeinTheme.colors
    val focusManager = LocalFocusManager.current
    val focusRequester = remember { FocusRequester() }
    var query by remember { mutableStateOf("") }
    var category by remember { mutableStateOf(QuickPickerCategory.ALL) }

    LaunchedEffect(Unit) {
        focusRequester.requestFocus()
    }

    val projectMap = remember(uiState.projects) { uiState.projects.associateBy { it.id } }
    val worktreeProjectMap = remember(uiState.worktrees) {
        buildMap {
            uiState.worktrees.forEach { (pid, list) ->
                list.forEach { wt -> put(wt.id, pid) }
            }
        }
    }
    val noProjectLabel = skeinString(SkeinStr.sidebar_no_project)

    val allSections = remember(
        query,
        uiState.sessions,
        uiState.projects,
        uiState.worktrees,
        uiState.worktreeFiles,
        uiState.diffs,
        uiState.hosts,
        noProjectLabel,
    ) {
        val trimmedQuery = query.trim()

        val threads = mutableListOf<PickerEntry.ThreadEntry>()
        uiState.sessions.forEach { sess ->
            val projName = projectMap[sess.projectId]?.name?.ifBlank { noProjectLabel } ?: noProjectLabel
            val branch = sess.sourceContext?.branch?.ifBlank { "" }
                ?: uiState.worktreeForSession(sess.id)?.branch.orEmpty()
            val haystack = "${sess.title} $projName $branch ${sess.harness} ${sess.model} ${sess.id}"
            val score = fuzzyMatchScore(trimmedQuery, haystack)
            if (score != null) {
                threads += PickerEntry.ThreadEntry(
                    key = "thread:${sess.id}",
                    score = score + 20,
                    session = sess,
                    projectName = projName,
                    branch = branch,
                )
            }
        }

        val files = mutableListOf<PickerEntry.FileEntry>()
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
                        files += PickerEntry.FileEntry(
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
        uiState.worktreeFiles.forEach { (wtId, pathList) ->
            val pid = worktreeProjectMap[wtId].orEmpty()
            val proj = projectMap[pid]
            val projName = proj?.name?.ifBlank { noProjectLabel } ?: noProjectLabel
            val hostId = proj?.hostId.orEmpty()
            for (path in pathList) {
                if (path.isBlank()) continue
                val dedupKey = "$wtId::$path"
                if (!seenFiles.add(dedupKey)) continue
                val score = fuzzyMatchScore(trimmedQuery, "$path $projName")
                if (score != null) {
                    files += PickerEntry.FileEntry(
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

        val hosts = mutableListOf<PickerEntry.HostEntry>()
        uiState.hosts.forEach { hs ->
            val haystack = "${hs.host.name} ${hs.host.address} ${hs.effectiveMode} ${hs.phase} ${hs.host.id}"
            val score = fuzzyMatchScore(trimmedQuery, haystack)
            if (score != null) {
                hosts += PickerEntry.HostEntry(
                    key = "host:${hs.host.id}",
                    score = score + 10,
                    hostState = hs,
                )
            }
        }

        if (trimmedQuery.isNotEmpty()) {
            threads.sortByDescending { it.score }
            files.sortByDescending { it.score }
            hosts.sortByDescending { it.score }
        }

        PickerSections(
            threads = threads.take(60),
            files = files.take(60),
            hosts = hosts.take(30),
        )
    }

    val visibleThreads = if (category == QuickPickerCategory.ALL || category == QuickPickerCategory.THREADS) {
        allSections.threads
    } else {
        emptyList()
    }
    val visibleFiles = if (category == QuickPickerCategory.ALL || category == QuickPickerCategory.FILES) {
        allSections.files
    } else {
        emptyList()
    }
    val visibleHosts = if (category == QuickPickerCategory.ALL || category == QuickPickerCategory.HOSTS) {
        allSections.hosts
    } else {
        emptyList()
    }
    val hasResults = visibleThreads.isNotEmpty() || visibleFiles.isNotEmpty() || visibleHosts.isNotEmpty()
    val navBottom = WindowInsets.navigationBars.asPaddingValues().calculateBottomPadding()

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(colors.background)
            .pointerInput(Unit) {
                detectTapGestures { focusManager.clearFocus() }
            }
            .imePadding(),
        contentAlignment = Alignment.TopCenter,
    ) {
        Column(
            modifier = Modifier
                .widthIn(max = 720.dp)
                .fillMaxSize(),
        ) {
            // Search top bar: clean back arrow + CircleShape search input pill
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .statusBarsPadding()
                    .padding(horizontal = 10.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                SkeinBackButton(
                    onClick = {
                        focusManager.clearFocus(force = true)
                        actions.onCloseQuickPicker()
                    },
                    contentDescription = skeinString(SkeinStr.nav_back),
                )
                Spacer(Modifier.width(6.dp))
                Surface(
                    shape = CircleShape,
                    color = MaterialTheme.colorScheme.surfaceContainerHigh,
                    modifier = Modifier.weight(1f),
                ) {
                    Row(
                        modifier = Modifier
                            .heightIn(min = 48.dp)
                            .padding(start = 16.dp, end = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.Search,
                            contentDescription = null,
                            tint = colors.textMuted,
                            modifier = Modifier.size(20.dp),
                        )
                        Spacer(Modifier.width(12.dp))
                        Box(
                            modifier = Modifier.weight(1f),
                            contentAlignment = Alignment.CenterStart,
                        ) {
                            if (query.isEmpty()) {
                                Text(
                                    text = skeinString(SkeinStr.picker_placeholder),
                                    color = colors.textMuted,
                                    style = MaterialTheme.typography.bodyLarge,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                            BasicTextField(
                                value = query,
                                onValueChange = { query = it },
                                singleLine = true,
                                textStyle = MaterialTheme.typography.bodyLarge.copy(color = colors.text),
                                cursorBrush = SolidColor(colors.accent),
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .focusRequester(focusRequester),
                            )
                        }
                        if (query.isNotEmpty()) {
                            SkeinTonalCircleButton(
                                icon = Icons.Outlined.Close,
                                contentDescription = skeinString(SkeinStr.common_clear),
                                onClick = { query = "" },
                                size = 36.dp,
                                iconSize = 18.dp,
                                containerColor = Color.Transparent,
                                contentColor = colors.textMuted,
                            )
                        }
                    }
                }
            }

            // Category Filter Pills (All / Threads / Files / Hosts — strictly no Vim actions)
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState())
                    .padding(horizontal = 16.dp, vertical = 6.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                SkeinActionPill(
                    label = skeinString(SkeinStr.picker_tab_all),
                    selected = category == QuickPickerCategory.ALL,
                    onClick = { category = QuickPickerCategory.ALL },
                    count = if (query.isNotBlank()) allSections.totalCount else null,
                )
                SkeinActionPill(
                    label = skeinString(SkeinStr.picker_tab_threads),
                    selected = category == QuickPickerCategory.THREADS,
                    onClick = { category = QuickPickerCategory.THREADS },
                    count = allSections.threads.size,
                )
                SkeinActionPill(
                    label = skeinString(SkeinStr.picker_tab_files),
                    selected = category == QuickPickerCategory.FILES,
                    onClick = { category = QuickPickerCategory.FILES },
                    count = allSections.files.size,
                )
                SkeinActionPill(
                    label = skeinString(SkeinStr.picker_tab_hosts),
                    selected = category == QuickPickerCategory.HOSTS,
                    onClick = { category = QuickPickerCategory.HOSTS },
                    count = allSections.hosts.size,
                )
            }

            // Segmented Search Results
            LazyColumn(
                modifier = Modifier
                    .fillMaxWidth()
                    .weight(1f),
                contentPadding = PaddingValues(top = 4.dp, bottom = 32.dp + navBottom),
            ) {
                if (!hasResults) {
                    item(key = "picker-empty") {
                        SkeinEmptyState(
                            icon = Icons.Outlined.Search,
                            title = skeinString(SkeinStr.picker_empty, query.trim()),
                        )
                    }
                } else {
                    if (visibleThreads.isNotEmpty()) {
                        item(key = "sec-threads") {
                            SkeinSectionHeader(
                                title = skeinString(SkeinStr.picker_tab_threads),
                                count = visibleThreads.size,
                                modifier = Modifier.animateItem(),
                            )
                        }
                        itemsIndexed(visibleThreads, key = { _, e -> e.key }) { idx, entry ->
                            Box(
                                modifier = Modifier
                                    .animateItem()
                                    .padding(horizontal = 16.dp)
                                    .padding(bottom = SkeinSegmentedGap),
                            ) {
                                PickerThreadRow(
                                    entry = entry,
                                    shape = skeinSegmentShape(idx, visibleThreads.size),
                                    onClick = {
                                        actions.onOpenThread(entry.session.id)
                                        actions.onCloseQuickPicker()
                                    },
                                )
                            }
                        }
                    }

                    if (visibleFiles.isNotEmpty()) {
                        item(key = "sec-files") {
                            SkeinSectionHeader(
                                title = skeinString(SkeinStr.picker_tab_files),
                                count = visibleFiles.size,
                                modifier = Modifier.animateItem(),
                            )
                        }
                        itemsIndexed(visibleFiles, key = { _, e -> e.key }) { idx, entry ->
                            Box(
                                modifier = Modifier
                                    .animateItem()
                                    .padding(horizontal = 16.dp)
                                    .padding(bottom = SkeinSegmentedGap),
                            ) {
                                PickerFileRow(
                                    entry = entry,
                                    shape = skeinSegmentShape(idx, visibleFiles.size),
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
                            }
                        }
                    }

                    if (visibleHosts.isNotEmpty()) {
                        item(key = "sec-hosts") {
                            SkeinSectionHeader(
                                title = skeinString(SkeinStr.picker_tab_hosts),
                                count = visibleHosts.size,
                                modifier = Modifier.animateItem(),
                            )
                        }
                        itemsIndexed(visibleHosts, key = { _, e -> e.key }) { idx, entry ->
                            Box(
                                modifier = Modifier
                                    .animateItem()
                                    .padding(horizontal = 16.dp)
                                    .padding(bottom = SkeinSegmentedGap),
                            ) {
                                PickerHostRow(
                                    entry = entry,
                                    shape = skeinSegmentShape(idx, visibleHosts.size),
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

@Composable
private fun PickerThreadRow(
    entry: PickerEntry.ThreadEntry,
    shape: Shape,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    SkeinSegmentedRow(
        shape = shape,
        onClick = onClick,
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            SkeinHarnessTile(
                harness = entry.session.harness,
                projectName = entry.projectName,
                size = 44.dp,
            )
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(3.dp),
            ) {
                Text(
                    text = entry.session.title.ifBlank { entry.session.id },
                    color = colors.text,
                    style = MaterialTheme.typography.titleMedium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    SkeinProjectTile(name = entry.projectName, size = 16.dp)
                    Text(
                        text = entry.projectName,
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodySmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                    if (entry.branch.isNotBlank()) {
                        Icon(
                            imageVector = Icons.Outlined.AccountTree,
                            contentDescription = null,
                            tint = colors.textMuted.copy(alpha = 0.72f),
                            modifier = Modifier.size(13.dp),
                        )
                        Text(
                            text = entry.branch,
                            color = colors.textMuted.copy(alpha = 0.8f),
                            style = MaterialTheme.typography.bodySmall,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f, fill = false),
                        )
                    }
                }
            }
            Text(
                text = harnessShortName(entry.session.harness),
                color = colors.textMuted,
                style = MaterialTheme.typography.labelMedium,
                maxLines = 1,
                softWrap = false,
            )
        }
    }
}

@Composable
private fun PickerFileRow(
    entry: PickerEntry.FileEntry,
    shape: Shape,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    SkeinSegmentedRow(
        shape = shape,
        onClick = onClick,
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            SkeinIconTile(
                icon = Icons.Outlined.Description,
                tint = if (entry.modified) tokens.statusWorking else colors.textMuted,
                size = 42.dp,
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
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    SkeinProjectTile(name = entry.projectName, size = 15.dp)
                    Text(
                        text = entry.projectName,
                        color = tokens.mutedFileText,
                        style = MaterialTheme.typography.bodySmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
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
    shape: Shape,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val host = entry.hostState.host
    SkeinSegmentedRow(
        shape = shape,
        onClick = onClick,
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            SkeinIconTile(
                icon = Icons.Outlined.Dns,
                tint = colors.accent,
                size = 42.dp,
            )
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = host.name.ifBlank { host.id },
                    color = colors.text,
                    style = MaterialTheme.typography.titleMedium,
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
            Column(
                horizontalAlignment = Alignment.End,
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                ConnectionPhaseBadge(phase = entry.hostState.phase)
                TransportPill(mode = entry.hostState.effectiveMode)
            }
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
