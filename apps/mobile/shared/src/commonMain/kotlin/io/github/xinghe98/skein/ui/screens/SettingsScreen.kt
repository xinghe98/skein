package io.github.xinghe98.skein.ui.screens

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.animateColorAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowLeft
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowRight
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Build
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.FolderOpen
import androidx.compose.material.icons.outlined.Groups
import androidx.compose.material.icons.outlined.Hub
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.Memory
import androidx.compose.material.icons.outlined.Notifications
import androidx.compose.material.icons.outlined.Palette
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Tune
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.PlatformBuildInfo
import io.github.xinghe98.skein.platform.rememberPlatformClipboard
import io.github.xinghe98.skein.platform.rememberPlatformLiveUpdatesController
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.state.AppLanguage
import io.github.xinghe98.skein.state.SettingsCategory
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.ReportListScrollInProgress
import io.github.xinghe98.skein.ui.components.LocalSkeinFloatingChromeBottomPadding
import io.github.xinghe98.skein.ui.components.SkeinScreenHeader
import io.github.xinghe98.skein.ui.components.SkeinSegmentedGroup
import io.github.xinghe98.skein.ui.components.SkeinSegmentedRow
import io.github.xinghe98.skein.ui.components.SkeinStatusBarScrim
import io.github.xinghe98.skein.ui.components.skeinDisabledGrayscale
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.skeinPressScale
import kotlinx.coroutines.delay
import org.jetbrains.compose.ui.tooling.preview.Preview

private val SettingsRootGroupRadius: Dp = 16.dp
private val SettingsRootDividerIndent: Dp = 52.dp

private val SettingsCategoryGroups: List<List<SettingsCategory>> = listOf(
    listOf(
        SettingsCategory.APPEARANCE,
        SettingsCategory.NOTIFICATIONS,
        SettingsCategory.GENERAL,
        SettingsCategory.MODEL_ROLES,
        SettingsCategory.HARNESSES,
    ),
    listOf(
        SettingsCategory.COLLABORATION,
        SettingsCategory.PROJECTS,
        SettingsCategory.HOSTS,
    ),
    listOf(
        SettingsCategory.TROUBLESHOOTING,
        SettingsCategory.ABOUT,
    ),
)

enum class SettingsNotificationSummaryState {
    ON,
    PARTIAL,
    OFF,
}

internal fun computeSettingsNotificationSummary(uiState: SkeinUiState): SettingsNotificationSummaryState =
    when {
        uiState.notificationPrefs.enabled -> SettingsNotificationSummaryState.ON
        uiState.liveUpdatesEnabled || uiState.soundPrefs.enabled -> SettingsNotificationSummaryState.PARTIAL
        else -> SettingsNotificationSummaryState.OFF
    }

/**
 * Level-1 Settings root page on compact devices: three calm inset-grouped cards listing
 * scannable categories with current value summaries and disclosure chevrons.
 * Tapping any category drills into [SettingsCategoryScreen] via `DetailRoute.SettingsCategoryDetail`.
 */
@Composable
fun SettingsScreen(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    modifier: Modifier = Modifier,
    onScrollInProgressChanged: ((Boolean) -> Unit)? = null,
) {
    SettingsCategoryIndexList(
        uiState = uiState,
        selectedCategory = null,
        showChevron = true,
        reserveFloatingNavBar = true,
        onSelectCategory = actions.onOpenSettingsCategory,
        onScrollInProgressChanged = onScrollInProgressChanged,
        modifier = modifier,
    )
}

/**
 * Tablet / expanded 2-pane Settings shell matching desktop's grouped sidebar + detail pane:
 * left grouped category index (`304.dp`) paired with the live detail pane on the right.
 */
@Composable
fun ExpandedSettingsSplitScreen(
    selectedCategory: SettingsCategory,
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    modifier: Modifier = Modifier,
) {
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val clipboard = rememberPlatformClipboard()
    val liveUpdatesController = rememberPlatformLiveUpdatesController { granted ->
        if (granted && uiState.liveUpdatesEnabled) {
            actions.onSetLiveUpdatesEnabled(true)
        }
        if (granted) {
            actions.onRefreshPushStatus()
        }
    }
    var diagnosticsCopied by remember { mutableStateOf(false) }
    var memoriesModalProject by remember { mutableStateOf<Project?>(null) }
    var selectedModelRolesHostId by remember { mutableStateOf("") }
    var editingModelRole by remember { mutableStateOf<ModelRoleEditorRequest?>(null) }

    LaunchedEffect(diagnosticsCopied) {
        if (diagnosticsCopied) {
            delay(2000L)
            diagnosticsCopied = false
        }
    }

    val hostNames = remember(uiState.hosts) {
        uiState.hosts.associate { it.host.id to it.host.name.ifBlank { it.host.id } }
    }
    val liveHostCount = remember(uiState.hosts) {
        uiState.hosts.count { it.isLive || (it.host.connected && !it.isConnectingOrSyncing) }
    }
    val detectedHarnesses = remember(uiState.hosts) {
        uiState.hosts
            .flatMap { it.harnesses }
            .filter { it.available }
            .map { it.kind }
            .distinct()
    }
    val topInset = WindowInsets.statusBars.asPaddingValues().calculateTopPadding()
    val bottomInset = WindowInsets.navigationBars.asPaddingValues().calculateBottomPadding()

    Row(
        modifier = modifier
            .fillMaxSize()
            .background(SkeinTheme.paneCanvas),
    ) {
        SettingsCategoryIndexList(
            uiState = uiState,
            selectedCategory = selectedCategory,
            showChevron = false,
            reserveFloatingNavBar = false,
            onSelectCategory = actions.onOpenSettingsCategory,
            modifier = Modifier
                .width(304.dp)
                .fillMaxHeight(),
        )

        Box(
            modifier = Modifier
                .fillMaxHeight()
                .width(1.dp)
                .background(tokens.hairlineBorder),
        )

        AnimatedContent(
            targetState = selectedCategory,
            modifier = Modifier
                .weight(1f)
                .fillMaxHeight()
                .background(SkeinTheme.paneCanvas),
            transitionSpec = {
                SkeinMotion.tabSwitchTransition(
                    direction = 0,
                    reducedMotion = reducedMotion,
                )
            },
            label = "expanded-settings-detail",
        ) { activeCategory ->
            val listState = rememberLazyListState()
            val scrolled by remember(listState) {
                derivedStateOf { listState.firstVisibleItemIndex > 0 || listState.firstVisibleItemScrollOffset > 0 }
            }

            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .background(SkeinTheme.paneCanvas),
                contentAlignment = Alignment.TopCenter,
            ) {
                LazyColumn(
                    state = listState,
                    modifier = Modifier
                        .fillMaxHeight()
                        .widthIn(max = 680.dp)
                        .fillMaxWidth(),
                    contentPadding = PaddingValues(
                        top = topInset + 8.dp,
                        bottom = bottomInset + 28.dp,
                    ),
                ) {
                    item(key = "expanded-cat-header-${activeCategory.slug}") {
                        SkeinScreenHeader(
                            title = settingsCategoryTitle(activeCategory),
                            actions = {
                                if (activeCategory == SettingsCategory.PROJECTS) {
                                    SettingsTopBarCircleButton(
                                        icon = Icons.Outlined.Add,
                                        contentDescription = skeinString(SkeinStr.settings_projects_add_btn),
                                        onClick = actions.onOpenProjectModal,
                                        enabled = !uiState.isSettingsAddProjectLocked,
                                        modifier = Modifier.skeinDisabledGrayscale(
                                            disabled = uiState.isSettingsAddProjectLocked,
                                        ),
                                        visualSize = 34.dp,
                                        iconSize = 18.dp,
                                    )
                                } else if (activeCategory == SettingsCategory.MODEL_ROLES) {
                                    val roleHost = resolveModelRolesHost(uiState, selectedModelRolesHostId)
                                    val roleHostId = roleHost?.host?.id.orEmpty()
                                    val canRefreshRoles = roleHost != null &&
                                        (uiState.demoMode || roleHost.isLive || roleHost.host.connected) &&
                                        roleHostId !in uiState.modelRolesLoadingHosts
                                    SettingsTopBarCircleButton(
                                        icon = Icons.Outlined.Refresh,
                                        contentDescription = skeinString(SkeinStr.settings_roles_refresh),
                                        onClick = { actions.onRefreshModelRoles(roleHostId, true) },
                                        enabled = canRefreshRoles,
                                        visualSize = 34.dp,
                                        iconSize = 18.dp,
                                    )
                                } else if (activeCategory == SettingsCategory.HARNESSES) {
                                    val harnessHost = resolveHarnessesHost(uiState)
                                    val harnessHostId = harnessHost?.host?.id.orEmpty()
                                    val canRefreshHarnesses = harnessHost != null &&
                                        (uiState.demoMode || harnessHost.isLive || harnessHost.host.connected) &&
                                        !uiState.harnessesCheckBusy
                                    SettingsTopBarCircleButton(
                                        icon = Icons.Outlined.Refresh,
                                        contentDescription = skeinString(SkeinStr.settings_harnesses_refresh),
                                        onClick = { actions.onRefreshHarnessUpgradeStatus(harnessHostId) },
                                        enabled = canRefreshHarnesses,
                                        visualSize = 34.dp,
                                        iconSize = 18.dp,
                                    )
                                }
                            },
                        )
                    }

                    settingsCategoryItems(
                        category = activeCategory,
                        uiState = uiState,
                        actions = actions,
                        reducedMotion = reducedMotion,
                        hostNames = hostNames,
                        liveHostCount = liveHostCount,
                        detectedHarnesses = detectedHarnesses,
                        liveUpdatesController = liveUpdatesController,
                        diagnosticsCopied = diagnosticsCopied,
                        onCopyDiagnostics = {
                            val json = buildRedactedDiagnosticsJson(uiState)
                            clipboard.copyText("skein-diagnostics", json)
                            diagnosticsCopied = true
                        },
                        onOpenProjectMemories = { project ->
                            memoriesModalProject = project
                        },
                        selectedModelRolesHostId = selectedModelRolesHostId,
                        onSelectModelRolesHost = { selectedModelRolesHostId = it },
                        onEditModelRole = { editingModelRole = it },
                    )
                }

                SkeinStatusBarScrim(scrolled = scrolled, color = SkeinTheme.paneCanvas)
            }
        }
    }

    val activeMemProject = memoriesModalProject
    if (activeMemProject != null) {
        MemoriesSheet(
            session = null,
            projectId = activeMemProject.id,
            projectName = activeMemProject.name.ifBlank { activeMemProject.id },
            memories = uiState.memoriesByProject[activeMemProject.id].orEmpty(),
            onRefresh = { actions.onLoadProjectMemories(activeMemProject.hostId, activeMemProject.id) },
            onUpsertMemory = { scope, key, content, tags ->
                if (tags.isEmpty()) {
                    actions.onUpsertProjectMemory(activeMemProject.hostId, activeMemProject.id, scope, key, content)
                } else {
                    actions.onUpsertMemory(activeMemProject.hostId, activeMemProject.id, "", scope, key, content, tags)
                }
            },
            onDeleteMemory = { scope, key ->
                actions.onDeleteProjectMemory(activeMemProject.hostId, activeMemProject.id, scope, key)
            },
            onDismiss = { memoriesModalProject = null },
        )
    }

    val activeRoleEdit = editingModelRole
    if (activeRoleEdit != null) {
        val roleHost = resolveModelRolesHost(uiState, activeRoleEdit.hostId)
        if (roleHost != null) {
            ModelRoleEditorSheet(
                request = activeRoleEdit,
                hostState = roleHost,
                saving = uiState.modelRolesSaving,
                starredModels = uiState.starredModels,
                isRefreshingModels = { harness -> uiState.isRefreshingModels(roleHost.host.id, harness) },
                onRefreshModels = { harness, force ->
                    actions.onRefreshHarnessModels(roleHost.host.id, harness, force)
                },
                onToggleStarredModel = actions.onToggleStarredModel,
                onSave = { nextMap -> actions.onSaveModelRoles(roleHost.host.id, nextMap) },
                onDismiss = { editingModelRole = null },
            )
        }
    }
}

/**
 * Level-2 pushed Settings detail screen on compact devices: circular tonal `<` back button,
 * centered category title, and a focused scrollable detail surface for [category].
 */
@Composable
fun SettingsCategoryScreen(
    category: SettingsCategory,
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val reducedMotion = rememberReducedMotion()
    val clipboard = rememberPlatformClipboard()
    val liveUpdatesController = rememberPlatformLiveUpdatesController { granted ->
        if (granted && uiState.liveUpdatesEnabled) {
            actions.onSetLiveUpdatesEnabled(true)
        }
        if (granted) {
            actions.onRefreshPushStatus()
        }
    }
    var diagnosticsCopied by remember { mutableStateOf(false) }
    var memoriesModalProject by remember { mutableStateOf<Project?>(null) }
    var selectedModelRolesHostId by remember { mutableStateOf("") }
    var editingModelRole by remember { mutableStateOf<ModelRoleEditorRequest?>(null) }

    LaunchedEffect(diagnosticsCopied) {
        if (diagnosticsCopied) {
            delay(2000L)
            diagnosticsCopied = false
        }
    }

    val listState = rememberLazyListState()
    val scrolled by remember(listState) {
        derivedStateOf { listState.firstVisibleItemIndex > 0 || listState.firstVisibleItemScrollOffset > 0 }
    }
    val bottomInset = WindowInsets.navigationBars.asPaddingValues().calculateBottomPadding()

    val hostNames = remember(uiState.hosts) {
        uiState.hosts.associate { it.host.id to it.host.name.ifBlank { it.host.id } }
    }
    val liveHostCount = remember(uiState.hosts) {
        uiState.hosts.count { it.isLive || (it.host.connected && !it.isConnectingOrSyncing) }
    }
    val detectedHarnesses = remember(uiState.hosts) {
        uiState.hosts
            .flatMap { it.harnesses }
            .filter { it.available }
            .map { it.kind }
            .distinct()
    }

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(SkeinTheme.paneCanvas),
    ) {
        SettingsDetailTopBar(
            title = settingsCategoryTitle(category),
            scrolled = scrolled,
            onBack = onBack,
            trailingAction = when (category) {
                SettingsCategory.PROJECTS -> {
                    {
                        SettingsTopBarCircleButton(
                            icon = Icons.Outlined.Add,
                            contentDescription = skeinString(SkeinStr.settings_projects_add_btn),
                            onClick = actions.onOpenProjectModal,
                            enabled = !uiState.isSettingsAddProjectLocked,
                            modifier = Modifier.skeinDisabledGrayscale(
                                disabled = uiState.isSettingsAddProjectLocked,
                            ),
                            visualSize = 36.dp,
                            iconSize = 18.dp,
                        )
                    }
                }
                SettingsCategory.MODEL_ROLES -> {
                    {
                        val roleHost = resolveModelRolesHost(uiState, selectedModelRolesHostId)
                        val roleHostId = roleHost?.host?.id.orEmpty()
                        val canRefreshRoles = roleHost != null &&
                            (uiState.demoMode || roleHost.isLive || roleHost.host.connected) &&
                            roleHostId !in uiState.modelRolesLoadingHosts
                        SettingsTopBarCircleButton(
                            icon = Icons.Outlined.Refresh,
                            contentDescription = skeinString(SkeinStr.settings_roles_refresh),
                            onClick = { actions.onRefreshModelRoles(roleHostId, true) },
                            enabled = canRefreshRoles,
                            visualSize = 36.dp,
                            iconSize = 18.dp,
                        )
                    }
                }
                SettingsCategory.HARNESSES -> {
                    {
                        val harnessHost = resolveHarnessesHost(uiState)
                        val harnessHostId = harnessHost?.host?.id.orEmpty()
                        val canRefreshHarnesses = harnessHost != null &&
                            (uiState.demoMode || harnessHost.isLive || harnessHost.host.connected) &&
                            !uiState.harnessesCheckBusy
                        SettingsTopBarCircleButton(
                            icon = Icons.Outlined.Refresh,
                            contentDescription = skeinString(SkeinStr.settings_harnesses_refresh),
                            onClick = { actions.onRefreshHarnessUpgradeStatus(harnessHostId) },
                            enabled = canRefreshHarnesses,
                            visualSize = 36.dp,
                            iconSize = 18.dp,
                        )
                    }
                }
                else -> null
            },
        )

        LazyColumn(
            state = listState,
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth(),
            contentPadding = PaddingValues(
                top = 4.dp,
                bottom = bottomInset + 24.dp,
            ),
        ) {
            settingsCategoryItems(
                category = category,
                uiState = uiState,
                actions = actions,
                reducedMotion = reducedMotion,
                hostNames = hostNames,
                liveHostCount = liveHostCount,
                detectedHarnesses = detectedHarnesses,
                liveUpdatesController = liveUpdatesController,
                diagnosticsCopied = diagnosticsCopied,
                onCopyDiagnostics = {
                    val json = buildRedactedDiagnosticsJson(uiState)
                    clipboard.copyText("skein-diagnostics", json)
                    diagnosticsCopied = true
                },
                onOpenProjectMemories = { project ->
                    memoriesModalProject = project
                },
                selectedModelRolesHostId = selectedModelRolesHostId,
                onSelectModelRolesHost = { selectedModelRolesHostId = it },
                onEditModelRole = { editingModelRole = it },
            )
        }
    }

    val activeMemProject = memoriesModalProject
    if (activeMemProject != null) {
        MemoriesSheet(
            session = null,
            projectId = activeMemProject.id,
            projectName = activeMemProject.name.ifBlank { activeMemProject.id },
            memories = uiState.memoriesByProject[activeMemProject.id].orEmpty(),
            onRefresh = { actions.onLoadProjectMemories(activeMemProject.hostId, activeMemProject.id) },
            onUpsertMemory = { scope, key, content, tags ->
                if (tags.isEmpty()) {
                    actions.onUpsertProjectMemory(activeMemProject.hostId, activeMemProject.id, scope, key, content)
                } else {
                    actions.onUpsertMemory(activeMemProject.hostId, activeMemProject.id, "", scope, key, content, tags)
                }
            },
            onDeleteMemory = { scope, key ->
                actions.onDeleteProjectMemory(activeMemProject.hostId, activeMemProject.id, scope, key)
            },
            onDismiss = { memoriesModalProject = null },
        )
    }

    val activeRoleEdit = editingModelRole
    if (activeRoleEdit != null) {
        val roleHost = resolveModelRolesHost(uiState, activeRoleEdit.hostId)
        if (roleHost != null) {
            ModelRoleEditorSheet(
                request = activeRoleEdit,
                hostState = roleHost,
                saving = uiState.modelRolesSaving,
                starredModels = uiState.starredModels,
                isRefreshingModels = { harness -> uiState.isRefreshingModels(roleHost.host.id, harness) },
                onRefreshModels = { harness, force ->
                    actions.onRefreshHarnessModels(roleHost.host.id, harness, force)
                },
                onToggleStarredModel = actions.onToggleStarredModel,
                onSave = { nextMap -> actions.onSaveModelRoles(roleHost.host.id, nextMap) },
                onDismiss = { editingModelRole = null },
            )
        }
    }
}

@Composable
private fun SettingsCategoryIndexList(
    uiState: SkeinUiState,
    selectedCategory: SettingsCategory?,
    showChevron: Boolean,
    reserveFloatingNavBar: Boolean,
    onSelectCategory: (SettingsCategory) -> Unit,
    modifier: Modifier = Modifier,
    onScrollInProgressChanged: ((Boolean) -> Unit)? = null,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val listState = rememberLazyListState()
    ReportListScrollInProgress(listState, onScrollInProgressChanged)
    val scrolled by remember(listState) {
        derivedStateOf { listState.firstVisibleItemIndex > 0 || listState.firstVisibleItemScrollOffset > 0 }
    }
    val topInset = WindowInsets.statusBars.asPaddingValues().calculateTopPadding()
    val bottomInset = WindowInsets.navigationBars.asPaddingValues().calculateBottomPadding()

    val liveHostCount = remember(uiState.hosts) {
        uiState.hosts.count { it.isLive || (it.host.connected && !it.isConnectingOrSyncing) }
    }
    val targetPeerHostId = uiState.settingsPeerTargetHost?.host?.id.orEmpty()
    val currentPeerPolicy = uiState.effectivePeerPolicy(targetPeerHostId, "")
    val hostDotColor by animateColorAsState(
        targetValue = when {
            liveHostCount > 0 -> colors.badgeSuccess
            uiState.connectingHosts.isNotEmpty() -> tokens.statusApproval
            else -> colors.textMuted.copy(alpha = 0.45f)
        },
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "settings-hosts-dot",
    )

    Box(
        modifier = modifier
            .fillMaxSize()
            .background(SkeinTheme.paneCanvas),
    ) {
        LazyColumn(
            state = listState,
            modifier = Modifier.fillMaxSize(),
            contentPadding = PaddingValues(
                top = topInset + 8.dp,
                bottom = if (reserveFloatingNavBar) {
                    LocalSkeinFloatingChromeBottomPadding.current + bottomInset
                } else {
                    bottomInset + 24.dp
                },
            ),
        ) {
            item(key = "settings-root-header") {
                SkeinScreenHeader(title = skeinString(SkeinStr.settings_title))
            }

            SettingsCategoryGroups.forEachIndexed { groupIdx, groupCategories ->
                item(key = "settings-root-group-$groupIdx") {
                    Spacer(Modifier.height(if (groupIdx == 0) 8.dp else 14.dp))
                    SkeinSegmentedGroup(
                        count = groupCategories.size,
                        outerRadius = SettingsRootGroupRadius,
                        dividerStartIndent = SettingsRootDividerIndent,
                    ) { rowIdx, shape ->
                        val category = groupCategories[rowIdx]
                        val trailingValue = settingsCategorySummaryValue(
                            category = category,
                            uiState = uiState,
                            liveHostCount = liveHostCount,
                            peerPolicy = currentPeerPolicy.policy,
                        )
                        val trailingDotColor = when (category) {
                            SettingsCategory.HOSTS -> hostDotColor
                            SettingsCategory.HARNESSES -> if (hasAnyHarnessUpdateAvailable(uiState.hosts)) colors.accent else null
                            SettingsCategory.ABOUT -> if (uiState.appUpdate.availableRelease != null) colors.accent else null
                            else -> null
                        }
                        val monospaceValue = category == SettingsCategory.HARNESSES ||
                            category == SettingsCategory.PROJECTS ||
                            category == SettingsCategory.HOSTS ||
                            category == SettingsCategory.ABOUT

                        SettingsCategoryIndexRow(
                            icon = settingsCategoryIcon(category),
                            title = settingsCategoryTitle(category),
                            trailingValue = trailingValue,
                            trailingDotColor = trailingDotColor,
                            monospaceValue = monospaceValue,
                            selected = selectedCategory == category,
                            showChevron = showChevron,
                            shape = shape,
                            onClick = { onSelectCategory(category) },
                        )
                    }
                }
            }
        }

        SkeinStatusBarScrim(scrolled = scrolled, color = SkeinTheme.paneCanvas)
    }
}

@Composable
private fun SettingsDetailTopBar(
    title: String,
    scrolled: Boolean,
    onBack: () -> Unit,
    trailingAction: (@Composable () -> Unit)? = null,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val dividerColor by animateColorAsState(
        targetValue = if (scrolled) tokens.hairlineBorder else Color.Transparent,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "settings-detail-topbar-divider",
    )

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .background(SkeinTheme.paneCanvas),
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .statusBarsPadding()
                .heightIn(min = 56.dp)
                .padding(horizontal = 10.dp, vertical = 4.dp),
        ) {
            SettingsTopBarCircleButton(
                icon = Icons.AutoMirrored.Outlined.KeyboardArrowLeft,
                contentDescription = skeinString(SkeinStr.nav_back),
                onClick = onBack,
                visualSize = 36.dp,
                iconSize = 20.dp,
                modifier = Modifier.align(Alignment.CenterStart),
            )

            Text(
                text = title,
                style = MaterialTheme.typography.titleMedium.copy(
                    fontSize = 17.sp,
                    fontWeight = FontWeight.SemiBold,
                ),
                color = colors.text,
                textAlign = TextAlign.Center,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier
                    .align(Alignment.Center)
                    .padding(horizontal = 52.dp),
            )

            if (trailingAction != null) {
                Box(modifier = Modifier.align(Alignment.CenterEnd)) {
                    trailingAction()
                }
            }
        }

        HorizontalDivider(
            thickness = 0.5.dp,
            color = dividerColor,
        )
    }
}

/**
 * 48.dp touch-target wrapper around a crisp circular tonal button so compact visual chrome
 * stays visually restrained while honoring 48.dp / 44.pt touch ergonomics.
 */
@Composable
private fun SettingsTopBarCircleButton(
    icon: ImageVector,
    contentDescription: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    visualSize: Dp = 36.dp,
    iconSize: Dp = 20.dp,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val interactionSource = remember { MutableInteractionSource() }

    Box(
        modifier = modifier
            .size(48.dp)
            .clip(CircleShape)
            .clickable(
                enabled = enabled,
                interactionSource = interactionSource,
                indication = null,
                role = Role.Button,
                onClick = onClick,
            ),
        contentAlignment = Alignment.Center,
    ) {
        Box(
            modifier = Modifier
                .size(visualSize)
                .then(
                    if (enabled) {
                        Modifier.skeinPressScale(interactionSource, pressedScale = 0.92f)
                    } else {
                        Modifier
                    },
                )
                .clip(CircleShape)
                .background(if (enabled) tokens.secondaryBtnBg else tokens.secondaryBtnBg.copy(alpha = 0.5f)),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                imageVector = icon,
                contentDescription = contentDescription,
                tint = if (enabled) colors.text else colors.text.copy(alpha = 0.45f),
                modifier = Modifier.size(iconSize),
            )
        }
    }
}

@Composable
private fun SettingsCategoryIndexRow(
    icon: ImageVector,
    title: String,
    trailingValue: String?,
    trailingDotColor: Color?,
    monospaceValue: Boolean,
    selected: Boolean,
    showChevron: Boolean,
    shape: Shape,
    onClick: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val iconTint = if (selected) colors.activeControlTint else colors.text.copy(alpha = 0.84f)

    SkeinSegmentedRow(
        shape = shape,
        selected = selected,
        contentPadding = PaddingValues(horizontal = 16.dp, vertical = 14.dp),
        onClick = onClick,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 24.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Icon(
                imageVector = icon,
                contentDescription = null,
                tint = iconTint,
                modifier = Modifier.size(21.dp),
            )
            Spacer(Modifier.width(15.dp))
            Text(
                text = title,
                style = MaterialTheme.typography.titleMedium.copy(
                    fontSize = 15.5.sp,
                    fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                ),
                color = colors.text,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            if (trailingDotColor != null || !trailingValue.isNullOrBlank()) {
                Spacer(Modifier.width(10.dp))
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    if (trailingDotColor != null) {
                        Box(
                            modifier = Modifier
                                .size(6.dp)
                                .clip(CircleShape)
                                .background(trailingDotColor),
                        )
                    }
                    if (!trailingValue.isNullOrBlank()) {
                        Text(
                            text = trailingValue,
                            style = if (monospaceValue) {
                                SkeinTypographyTokens.monoSmall.copy(fontSize = 13.5.sp)
                            } else {
                                MaterialTheme.typography.bodyMedium.copy(fontSize = 14.sp)
                            },
                            color = colors.textMuted,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.widthIn(max = 136.dp),
                        )
                    }
                }
            }
            if (showChevron) {
                Spacer(Modifier.width(6.dp))
                Icon(
                    imageVector = Icons.AutoMirrored.Outlined.KeyboardArrowRight,
                    contentDescription = null,
                    tint = colors.textMuted.copy(alpha = 0.72f),
                    modifier = Modifier.size(19.dp),
                )
            }
        }
    }
}

private fun settingsCategoryIcon(category: SettingsCategory): ImageVector = when (category) {
    SettingsCategory.APPEARANCE -> Icons.Outlined.Palette
    SettingsCategory.NOTIFICATIONS -> Icons.Outlined.Notifications
    SettingsCategory.GENERAL -> Icons.Outlined.Tune
    SettingsCategory.MODEL_ROLES -> Icons.Outlined.Hub
    SettingsCategory.HARNESSES -> Icons.Outlined.Memory
    SettingsCategory.COLLABORATION -> Icons.Outlined.Groups
    SettingsCategory.PROJECTS -> Icons.Outlined.FolderOpen
    SettingsCategory.HOSTS -> Icons.Outlined.Dns
    SettingsCategory.TROUBLESHOOTING -> Icons.Outlined.Build
    SettingsCategory.ABOUT -> Icons.Outlined.Info
}

@Composable
internal fun settingsCategoryTitle(category: SettingsCategory): String = when (category) {
    SettingsCategory.APPEARANCE -> skeinString(SkeinStr.settings_section_appearance)
    SettingsCategory.NOTIFICATIONS -> skeinString(SkeinStr.settings_category_notifications)
    SettingsCategory.GENERAL -> skeinString(SkeinStr.settings_section_general)
    SettingsCategory.MODEL_ROLES -> skeinString(SkeinStr.settings_category_model_roles)
    SettingsCategory.HARNESSES -> skeinString(SkeinStr.settings_category_harnesses)
    SettingsCategory.COLLABORATION -> skeinString(SkeinStr.settings_section_collaboration)
    SettingsCategory.PROJECTS -> skeinString(SkeinStr.settings_section_projects)
    SettingsCategory.HOSTS -> skeinString(SkeinStr.settings_category_hosts)
    SettingsCategory.TROUBLESHOOTING -> skeinString(SkeinStr.settings_category_troubleshooting)
    SettingsCategory.ABOUT -> skeinString(SkeinStr.settings_section_about)
}

@Composable
private fun settingsCategorySummaryValue(
    category: SettingsCategory,
    uiState: SkeinUiState,
    liveHostCount: Int,
    peerPolicy: String,
): String? = when (category) {
    SettingsCategory.APPEARANCE -> themeDisplayName(uiState.theme)
    SettingsCategory.NOTIFICATIONS -> when (computeSettingsNotificationSummary(uiState)) {
        SettingsNotificationSummaryState.ON -> skeinString(SkeinStr.settings_summary_on)
        SettingsNotificationSummaryState.PARTIAL -> skeinString(SkeinStr.settings_summary_partial)
        SettingsNotificationSummaryState.OFF -> skeinString(SkeinStr.settings_summary_off)
    }
    SettingsCategory.GENERAL -> when (uiState.language) {
        AppLanguage.AUTO -> skeinString(SkeinStr.settings_language_short_auto)
        AppLanguage.EN_US -> skeinString(SkeinStr.settings_language_short_en)
        AppLanguage.ZH_CN -> skeinString(SkeinStr.settings_language_short_zh)
    }
    SettingsCategory.MODEL_ROLES -> {
        val roles = effectiveResolvedRolesForHost(uiState.resolveHostState(""))
        val builtinTotal = 4
        val configuredBuiltins = roles.count { it.builtin && it.configured }
        val customCount = roles.count { !it.builtin && it.configured }
        if (customCount > 0) {
            skeinString(
                SkeinStr.settings_roles_summary_configured_with_custom,
                configuredBuiltins,
                builtinTotal,
                customCount,
            )
        } else {
            skeinString(
                SkeinStr.settings_roles_summary_configured,
                configuredBuiltins,
                builtinTotal,
            )
        }
    }
    SettingsCategory.HARNESSES -> {
        val (installed, total) = summarizeEffectiveHarnesses(resolveHarnessesHost(uiState))
        skeinString(
            SkeinStr.settings_harnesses_summary_installed,
            installed,
            total,
        )
    }
    SettingsCategory.COLLABORATION -> peerPolicyShortLabel(peerPolicy)
    SettingsCategory.PROJECTS -> uiState.projects.size.toString()
    SettingsCategory.HOSTS -> "$liveHostCount/${uiState.hosts.size}"
    SettingsCategory.TROUBLESHOOTING -> if (uiState.demoMode) {
        skeinString(SkeinStr.settings_summary_demo_active)
    } else {
        null
    }
    SettingsCategory.ABOUT -> PlatformBuildInfo.versionName
}

@Composable
private fun peerPolicyShortLabel(policy: String): String = when (policy) {
    ProtocolConstants.PEER_POLICY_OFF -> skeinString(SkeinStr.settings_peer_policy_off)
    ProtocolConstants.PEER_POLICY_AMBIENT_READ -> skeinString(SkeinStr.settings_peer_policy_ambient_read)
    ProtocolConstants.PEER_POLICY_ASK_ON_WAKE -> skeinString(SkeinStr.settings_peer_policy_ask_on_wake)
    else -> skeinString(SkeinStr.settings_peer_policy_auto_collaborate)
}

@Preview
@Composable
private fun SettingsScreenPreview() {
    SkeinThemeProvider(themeId = SkeinThemeId.SKEIN_LIGHT) {
        SettingsScreen(
            uiState = SkeinUiState(
                language = AppLanguage.AUTO,
                theme = SkeinThemeId.SKEIN_LIGHT,
                demoMode = false,
                schemaVersion = "v1",
            ),
            actions = SkeinUiActions(),
        )
    }
}

@Preview
@Composable
private fun SettingsCategoryDetailPreview() {
    SkeinThemeProvider(themeId = SkeinThemeId.DUSK_DARK) {
        SettingsCategoryScreen(
            category = SettingsCategory.APPEARANCE,
            uiState = SkeinUiState(
                language = AppLanguage.AUTO,
                theme = SkeinThemeId.DUSK_DARK,
                schemaVersion = "v1",
            ),
            actions = SkeinUiActions(),
            onBack = {},
        )
    }
}
