package io.github.xinghe98.skein.ui.screens

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowRight
import androidx.compose.material.icons.automirrored.outlined.ViewSidebar
import androidx.compose.material.icons.automirrored.outlined.VolumeUp
import androidx.compose.material.icons.outlined.AccountTree
import androidx.compose.material.icons.outlined.Build
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.CreateNewFolder
import androidx.compose.material.icons.outlined.DeleteOutline
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.FolderOpen
import androidx.compose.material.icons.outlined.Forum
import androidx.compose.material.icons.outlined.GppGood
import androidx.compose.material.icons.outlined.Groups
import androidx.compose.material.icons.outlined.Hub
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.Language
import androidx.compose.material.icons.outlined.Memory
import androidx.compose.material.icons.outlined.Notifications
import androidx.compose.material.icons.outlined.NotificationsActive
import androidx.compose.material.icons.outlined.Palette
import androidx.compose.material.icons.outlined.QrCodeScanner
import androidx.compose.material.icons.outlined.Shield
import androidx.compose.material.icons.outlined.SwapHoriz
import androidx.compose.material.icons.outlined.SwapVert
import androidx.compose.material.icons.outlined.SystemUpdate
import androidx.compose.material.icons.outlined.TableChart
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.audio.SkeinSoundCue
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.resolve
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.PlatformBuildInfo
import io.github.xinghe98.skein.platform.PlatformLiveUpdatesController
import io.github.xinghe98.skein.protocol.HarnessRegistry
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import io.github.xinghe98.skein.protocol.normalizeSha256Hex
import io.github.xinghe98.skein.state.AppLanguage
import io.github.xinghe98.skein.state.ApprovalPolicyMode
import io.github.xinghe98.skein.state.DiffOrderMode
import io.github.xinghe98.skein.state.MainTab
import io.github.xinghe98.skein.state.SettingsCategory
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.BrandLogo
import io.github.xinghe98.skein.ui.components.SkeinActionPill
import io.github.xinghe98.skein.ui.components.SkeinCompactSurface
import io.github.xinghe98.skein.ui.components.SkeinIconTile
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinProjectTile
import io.github.xinghe98.skein.ui.components.SkeinSectionHeader
import io.github.xinghe98.skein.ui.components.SkeinSegmentedGroup
import io.github.xinghe98.skein.ui.components.SkeinSegmentedRow
import io.github.xinghe98.skein.ui.components.SkeinSlidingPillBar
import io.github.xinghe98.skein.ui.components.SkeinSwitch
import io.github.xinghe98.skein.ui.components.SkeinTonalCircleButton
import io.github.xinghe98.skein.ui.components.harnessShortName
import io.github.xinghe98.skein.ui.components.localizedHarnessShortLabel
import io.github.xinghe98.skein.ui.components.skeinDisabledGrayscale
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.skeinColorsFor
import io.github.xinghe98.skein.ui.theme.skeinPressScale
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject

@OptIn(ExperimentalLayoutApi::class)
internal fun LazyListScope.settingsCategoryItems(
    category: SettingsCategory,
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    reducedMotion: Boolean,
    hostNames: Map<String, String>,
    liveHostCount: Int,
    detectedHarnesses: List<String>,
    liveUpdatesController: PlatformLiveUpdatesController,
    diagnosticsCopied: Boolean,
    onCopyDiagnostics: () -> Unit,
    onOpenProjectMemories: (Project) -> Unit,
    selectedModelRolesHostId: String = "",
    onSelectModelRolesHost: (String) -> Unit = {},
    onEditModelRole: (ModelRoleEditorRequest) -> Unit = {},
) {
    when (category) {
        SettingsCategory.APPEARANCE -> appearanceCategoryItems(
            uiState = uiState,
            actions = actions,
        )

        SettingsCategory.NOTIFICATIONS -> notificationsCategoryItems(
            uiState = uiState,
            actions = actions,
            reducedMotion = reducedMotion,
            liveUpdatesController = liveUpdatesController,
        )

        SettingsCategory.GENERAL -> generalCategoryItems(
            uiState = uiState,
            actions = actions,
        )

        SettingsCategory.MODEL_ROLES -> modelRolesCategoryItems(
            uiState = uiState,
            actions = actions,
            selectedHostId = selectedModelRolesHostId,
            onSelectHost = onSelectModelRolesHost,
            onEditRole = onEditModelRole,
        )

        SettingsCategory.HARNESSES -> harnessesCategoryItems(
            uiState = uiState,
            actions = actions,
        )

        SettingsCategory.COLLABORATION -> collaborationCategoryItems(
            uiState = uiState,
            actions = actions,
            reducedMotion = reducedMotion,
        )

        SettingsCategory.PROJECTS -> projectsCategoryItems(
            uiState = uiState,
            actions = actions,
            hostNames = hostNames,
            onOpenProjectMemories = onOpenProjectMemories,
        )

        SettingsCategory.HOSTS -> hostsCategoryItems(
            uiState = uiState,
            actions = actions,
            liveHostCount = liveHostCount,
        )

        SettingsCategory.TROUBLESHOOTING -> troubleshootingCategoryItems(
            uiState = uiState,
            actions = actions,
            reducedMotion = reducedMotion,
            detectedHarnesses = detectedHarnesses,
            diagnosticsCopied = diagnosticsCopied,
            onCopyDiagnostics = onCopyDiagnostics,
        )

        SettingsCategory.ABOUT -> aboutCategoryItems(
            uiState = uiState,
            actions = actions,
            reducedMotion = reducedMotion,
            liveHostCount = liveHostCount,
        )
    }
}

// =============================================================================
// 1. APPEARANCE (Theme 3×2 Swatch Grid + Layout & Lists)
// =============================================================================

@OptIn(ExperimentalLayoutApi::class)
private fun LazyListScope.appearanceCategoryItems(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
) {
    item(key = "cat-appearance-theme-header") {
        SkeinSectionHeader(title = skeinString(SkeinStr.settings_theme_section))
    }
    item(key = "cat-appearance-theme-group") {
        val colors = SkeinTheme.colors
        SkeinSegmentedGroup(count = 1, outerRadius = 16.dp) { _, shape ->
            SkeinSegmentedRow(shape = shape) {
                Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        SkeinIconTile(
                            icon = Icons.Outlined.Palette,
                            tint = colors.activeControlTint,
                        )
                        Text(
                            text = skeinString(SkeinStr.settings_theme_section),
                            style = MaterialTheme.typography.titleMedium,
                            color = colors.text,
                        )
                    }
                    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            ThemePreviewTile(
                                themeId = SkeinThemeId.DUSK_DARK,
                                label = skeinString(SkeinStr.settings_theme_dusk_dark),
                                selected = uiState.theme == SkeinThemeId.DUSK_DARK,
                                onClick = { actions.onSelectTheme(SkeinThemeId.DUSK_DARK) },
                                modifier = Modifier.weight(1f),
                            )
                            ThemePreviewTile(
                                themeId = SkeinThemeId.DUSK_LIGHT,
                                label = skeinString(SkeinStr.settings_theme_dusk_light),
                                selected = uiState.theme == SkeinThemeId.DUSK_LIGHT,
                                onClick = { actions.onSelectTheme(SkeinThemeId.DUSK_LIGHT) },
                                modifier = Modifier.weight(1f),
                            )
                        }
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            ThemePreviewTile(
                                themeId = SkeinThemeId.SKEIN_DARK,
                                label = skeinString(SkeinStr.settings_theme_skein_dark),
                                selected = uiState.theme == SkeinThemeId.SKEIN_DARK,
                                onClick = { actions.onSelectTheme(SkeinThemeId.SKEIN_DARK) },
                                modifier = Modifier.weight(1f),
                            )
                            ThemePreviewTile(
                                themeId = SkeinThemeId.SKEIN_LIGHT,
                                label = skeinString(SkeinStr.settings_theme_skein_light),
                                selected = uiState.theme == SkeinThemeId.SKEIN_LIGHT,
                                onClick = { actions.onSelectTheme(SkeinThemeId.SKEIN_LIGHT) },
                                modifier = Modifier.weight(1f),
                            )
                        }
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            ThemePreviewTile(
                                themeId = SkeinThemeId.EVERFOREST,
                                label = skeinString(SkeinStr.settings_theme_everforest),
                                selected = uiState.theme == SkeinThemeId.EVERFOREST,
                                onClick = { actions.onSelectTheme(SkeinThemeId.EVERFOREST) },
                                modifier = Modifier.weight(1f),
                            )
                            ThemePreviewTile(
                                themeId = SkeinThemeId.GRUVBOX,
                                label = skeinString(SkeinStr.settings_theme_gruvbox),
                                selected = uiState.theme == SkeinThemeId.GRUVBOX,
                                onClick = { actions.onSelectTheme(SkeinThemeId.GRUVBOX) },
                                modifier = Modifier.weight(1f),
                            )
                        }
                    }
                }
            }
        }
    }

    item(key = "cat-appearance-layout-header") {
        SkeinSectionHeader(title = skeinString(SkeinStr.settings_appearance_layout_section))
    }
    item(key = "cat-appearance-layout-group") {
        val colors = SkeinTheme.colors
        val sortOptions = listOf(
            SessionSortOrder.UPDATED to settingsSortOrderLabel(SessionSortOrder.UPDATED),
            SessionSortOrder.CREATED to settingsSortOrderLabel(SessionSortOrder.CREATED),
            SessionSortOrder.MANUAL to settingsSortOrderLabel(SessionSortOrder.MANUAL),
        )
        val diffOrderOptions = listOf(
            DiffOrderMode.SMART to skeinString(SkeinStr.diff_order_smart),
            DiffOrderMode.ALPHA to skeinString(SkeinStr.diff_order_alpha),
        )

        SkeinSegmentedGroup(count = 4, outerRadius = 16.dp) { idx, shape ->
            when (idx) {
                // Inset Card Shell
                0 -> SkeinSegmentedRow(
                    shape = shape,
                    onClick = { actions.onSetInsetCards(!uiState.insetCards) },
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        SkeinIconTile(
                            icon = Icons.AutoMirrored.Outlined.ViewSidebar,
                            tint = colors.activeControlTint,
                        )
                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(2.dp),
                        ) {
                            Text(
                                text = skeinString(SkeinStr.settings_inset_cards_label),
                                style = MaterialTheme.typography.titleMedium,
                                color = colors.text,
                            )
                            Text(
                                text = skeinString(SkeinStr.settings_inset_cards_desc),
                                style = MaterialTheme.typography.bodySmall,
                                color = colors.textMuted,
                            )
                        }
                        SkeinSwitch(
                            checked = uiState.insetCards,
                            onCheckedChange = actions.onSetInsetCards,
                        )
                    }
                }

                // Default Threads View (5-mode action pill FlowRow)
                1 -> SkeinSegmentedRow(shape = shape) {
                    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        Row(
                            verticalAlignment = Alignment.Top,
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            SkeinIconTile(
                                icon = Icons.Outlined.Forum,
                                tint = colors.statusInfo,
                            )
                            Column(
                                modifier = Modifier.weight(1f),
                                verticalArrangement = Arrangement.spacedBy(2.dp),
                            ) {
                                Text(
                                    text = skeinString(SkeinStr.settings_sidebar_view_label),
                                    style = MaterialTheme.typography.titleMedium,
                                    color = colors.text,
                                )
                                Text(
                                    text = skeinString(SkeinStr.settings_sidebar_view_desc),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = colors.textMuted,
                                )
                            }
                        }
                        FlowRow(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            SessionGroupMode.selectableModes.forEach { mode ->
                                SkeinActionPill(
                                    label = settingsGroupModeLabel(mode),
                                    selected = uiState.groupMode == mode,
                                    onClick = { actions.onSetGroupMode(mode) },
                                )
                            }
                        }
                    }
                }

                // Default Thread Sort (Sliding Pill Bar)
                2 -> SkeinSegmentedRow(shape = shape) {
                    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        Row(
                            verticalAlignment = Alignment.Top,
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            SkeinIconTile(
                                icon = Icons.Outlined.SwapVert,
                                tint = colors.activeControlTint,
                            )
                            Column(
                                modifier = Modifier.weight(1f),
                                verticalArrangement = Arrangement.spacedBy(2.dp),
                            ) {
                                Text(
                                    text = skeinString(SkeinStr.settings_sidebar_sort_label),
                                    style = MaterialTheme.typography.titleMedium,
                                    color = colors.text,
                                )
                                Text(
                                    text = skeinString(SkeinStr.settings_sidebar_sort_desc),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = colors.textMuted,
                                )
                            }
                        }
                        SkeinSlidingPillBar(
                            labels = sortOptions.map { it.second },
                            selectedIndex = sortOptions.indexOfFirst { it.first == uiState.sortOrder }.coerceAtLeast(0),
                            onSelect = { chosen ->
                                actions.onSetSortOrder(sortOptions[chosen].first)
                            },
                        )
                    }
                }

                // Default Diff Ordering (Sliding Pill Bar)
                else -> SkeinSegmentedRow(shape = shape) {
                    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        Row(
                            verticalAlignment = Alignment.Top,
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            SkeinIconTile(
                                icon = Icons.Outlined.AccountTree,
                                tint = colors.activeControlTint,
                            )
                            Column(
                                modifier = Modifier.weight(1f),
                                verticalArrangement = Arrangement.spacedBy(2.dp),
                            ) {
                                Text(
                                    text = skeinString(SkeinStr.settings_diff_order_label),
                                    style = MaterialTheme.typography.titleMedium,
                                    color = colors.text,
                                )
                                Text(
                                    text = skeinString(SkeinStr.settings_diff_order_desc),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = colors.textMuted,
                                )
                            }
                        }
                        SkeinSlidingPillBar(
                            labels = diffOrderOptions.map { it.second },
                            selectedIndex = diffOrderOptions.indexOfFirst { it.first == uiState.diffOrder }.coerceAtLeast(0),
                            onSelect = { chosen ->
                                actions.onSetDiffOrder(diffOrderOptions[chosen].first)
                            },
                        )
                    }
                }
            }
        }
    }
}

// =============================================================================
// 2. NOTIFICATIONS (System Notifications, Agent Live Updates, Synthesized Cues)
// =============================================================================

@OptIn(ExperimentalLayoutApi::class)
private fun LazyListScope.notificationsCategoryItems(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    reducedMotion: Boolean,
    liveUpdatesController: PlatformLiveUpdatesController,
) {
    // 2A. System Notifications
    item(key = "cat-notifications-system-header") {
        SkeinSectionHeader(title = skeinString(SkeinStr.settings_notif_master))
    }
    item(key = "cat-notifications-system-group") {
        val colors = SkeinTheme.colors
        val tokens = SkeinTheme.tokens
        val liveStatus = liveUpdatesController.status
        val notifPrefs = uiState.notificationPrefs
        val liveHosts = uiState.hosts.filter {
            it.isLive || (it.host.connected && !it.isConnectingOrSyncing)
        }
        val livePushStatuses = liveHosts.mapNotNull { uiState.pushStatusByHost[it.host.id] }
        val anyPushSupported = livePushStatuses.any { it.pushSupported }
        val anyDirectApns = livePushStatuses.any { it.directApnsConfigured }
        val anyRegistered = livePushStatuses.any { it.registeredDevices > 0 }
        val totalRegisteredDevices = livePushStatuses.sumOf { it.registeredDevices }
        val anyExplicitlyUnsupported = livePushStatuses.isNotEmpty() &&
            livePushStatuses.none { it.pushSupported }
        val unsupportedReason = livePushStatuses
            .firstOrNull { it.unsupportedReason.isNotBlank() }
            ?.unsupportedReason
            .orEmpty()
        val directApnsError = livePushStatuses
            .firstOrNull { it.directApnsError.isNotBlank() }
            ?.directApnsError
            .orEmpty()
        val activeTransport = livePushStatuses
            .firstOrNull { it.pushTransport.isNotBlank() && it.pushTransport != "none" }
            ?.pushTransport
            ?: if (anyDirectApns) "direct_apns" else if (anyPushSupported) "relay" else "none"
        val latestDeviceError = livePushStatuses
            .asSequence()
            .flatMap { it.devices.asSequence() }
            .firstOrNull { it.lastError.isNotBlank() }
            ?.lastError
            .orEmpty()
        val allDevices = livePushStatuses.flatMap { it.devices }
        val hasAlertToken = uiState.pushTokens.alertToken.isNotBlank() || allDevices.any { it.hasAlertToken }
        val hasLiveToken = uiState.pushTokens.liveActivityToken.isNotBlank() || allDevices.any { it.hasLiveActivityToken }
        val hasStartToken = uiState.pushTokens.liveActivityStartToken.isNotBlank() || allDevices.any { it.hasLiveActivityStartToken }

        SkeinSegmentedGroup(count = 1, outerRadius = 16.dp) { _, shape ->
            SkeinSegmentedRow(shape = shape) {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        SkeinIconTile(
                            icon = Icons.Outlined.Notifications,
                            tint = colors.activeControlTint,
                        )
                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(2.dp),
                        ) {
                            Text(
                                text = skeinString(SkeinStr.settings_notif_master),
                                style = MaterialTheme.typography.titleMedium,
                                color = colors.text,
                            )
                            Text(
                                text = skeinString(SkeinStr.settings_notif_master_desc),
                                style = MaterialTheme.typography.bodySmall,
                                color = colors.textMuted,
                            )
                        }
                        SkeinSwitch(
                            checked = notifPrefs.enabled,
                            onCheckedChange = { checked ->
                                actions.onSetNotificationPrefs(notifPrefs.copy(enabled = checked))
                                if (checked && !liveStatus.notificationsEnabled) {
                                    liveUpdatesController.requestNotificationPermission()
                                }
                            },
                        )
                    }

                    AnimatedVisibility(
                        visible = notifPrefs.enabled && !liveStatus.notificationsEnabled,
                        enter = SkeinMotion.expandEnter(reducedMotion),
                        exit = SkeinMotion.collapseExit(reducedMotion),
                    ) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(10.dp))
                                .background(colors.surfaceInset)
                                .padding(horizontal = 12.dp, vertical = 8.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Surface(
                                shape = CircleShape,
                                color = SkeinTheme.cardBg,
                                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                            ) {
                                Row(
                                    modifier = Modifier.padding(horizontal = 9.dp, vertical = 4.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                                ) {
                                    Box(
                                        modifier = Modifier
                                            .size(6.dp)
                                            .clip(CircleShape)
                                            .background(tokens.statusFailed),
                                    )
                                    Text(
                                        text = skeinString(SkeinStr.settings_live_updates_status_notif_off),
                                        style = MaterialTheme.typography.labelMedium,
                                        fontWeight = FontWeight.Medium,
                                        color = colors.text,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                            }
                            Spacer(Modifier.weight(1f))
                            SettingsActionPill(
                                label = skeinString(SkeinStr.settings_live_updates_allow_notifications),
                                containerColor = tokens.primaryBtnBg,
                                contentColor = tokens.primaryBtnText,
                                onClick = { liveUpdatesController.requestNotificationPermission() },
                            )
                        }
                    }

                    AnimatedVisibility(
                        visible = notifPrefs.enabled,
                        enter = SkeinMotion.expandEnter(reducedMotion),
                        exit = SkeinMotion.collapseExit(reducedMotion),
                    ) {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(10.dp))
                                .background(colors.surfaceInset)
                                .padding(horizontal = 12.dp, vertical = 6.dp),
                            verticalArrangement = Arrangement.spacedBy(2.dp),
                        ) {
                            NotificationToggleRow(
                                label = skeinString(SkeinStr.settings_notif_on_approval),
                                checked = notifPrefs.onApproval,
                                enabled = notifPrefs.enabled,
                                onCheckedChange = { checked ->
                                    actions.onSetNotificationPrefs(notifPrefs.copy(onApproval = checked))
                                },
                            )
                            NotificationToggleRow(
                                label = skeinString(SkeinStr.settings_notif_on_input),
                                checked = notifPrefs.onInput,
                                enabled = notifPrefs.enabled,
                                onCheckedChange = { checked ->
                                    actions.onSetNotificationPrefs(notifPrefs.copy(onInput = checked))
                                },
                            )
                            NotificationToggleRow(
                                label = skeinString(SkeinStr.settings_notif_on_done),
                                checked = notifPrefs.onDone,
                                enabled = notifPrefs.enabled,
                                onCheckedChange = { checked ->
                                    actions.onSetNotificationPrefs(notifPrefs.copy(onDone = checked))
                                },
                            )
                            NotificationToggleRow(
                                label = skeinString(SkeinStr.settings_notif_on_error),
                                checked = notifPrefs.onError,
                                enabled = notifPrefs.enabled,
                                onCheckedChange = { checked ->
                                    actions.onSetNotificationPrefs(notifPrefs.copy(onError = checked))
                                },
                            )
                            NotificationToggleRow(
                                label = skeinString(SkeinStr.settings_notif_on_peer_alert),
                                checked = notifPrefs.onPeerAlert,
                                enabled = notifPrefs.enabled,
                                onCheckedChange = { checked ->
                                    actions.onSetNotificationPrefs(notifPrefs.copy(onPeerAlert = checked))
                                },
                            )
                            Box(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(vertical = 4.dp)
                                    .height(0.5.dp)
                                    .background(tokens.hairlineBorder),
                            )
                            NotificationToggleRow(
                                label = skeinString(SkeinStr.settings_notif_only_background),
                                checked = notifPrefs.onlyWhenBackground,
                                enabled = notifPrefs.enabled,
                                onCheckedChange = { checked ->
                                    actions.onSetNotificationPrefs(notifPrefs.copy(onlyWhenBackground = checked))
                                },
                            )
                            NotificationToggleRow(
                                label = skeinString(SkeinStr.settings_notif_vibrate),
                                checked = notifPrefs.vibrate,
                                enabled = notifPrefs.enabled,
                                onCheckedChange = { checked ->
                                    actions.onSetNotificationPrefs(notifPrefs.copy(vibrate = checked))
                                },
                            )
                            Box(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(vertical = 4.dp)
                                    .height(0.5.dp)
                                    .background(tokens.hairlineBorder),
                            )
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(vertical = 4.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(Space2),
                            ) {
                                Column(
                                    modifier = Modifier.weight(1f),
                                    verticalArrangement = Arrangement.spacedBy(2.dp),
                                ) {
                                    Text(
                                        text = skeinString(SkeinStr.settings_notif_remote_push),
                                        color = colors.text,
                                        style = MaterialTheme.typography.bodyMedium,
                                    )
                                    Text(
                                        text = skeinString(SkeinStr.settings_notif_remote_push_desc),
                                        color = colors.textMuted,
                                        style = MaterialTheme.typography.bodySmall,
                                    )
                                }
                                SkeinSwitch(
                                    checked = notifPrefs.remotePushEnabled,
                                    enabled = notifPrefs.enabled,
                                    onCheckedChange = { checked ->
                                        actions.onSetNotificationPrefs(
                                            notifPrefs.copy(remotePushEnabled = checked),
                                        )
                                    },
                                )
                            }
                            if (notifPrefs.remotePushEnabled) {
                                val pushDotColor by animateColorAsState(
                                    targetValue = when {
                                        liveHosts.isEmpty() -> colors.textMuted
                                        directApnsError.isNotBlank() || latestDeviceError.isNotBlank() -> colors.badgeDeletion
                                        anyExplicitlyUnsupported -> tokens.statusApproval
                                        !uiState.pushTokens.hasAnyToken && !anyRegistered -> tokens.statusApproval
                                        anyPushSupported -> colors.badgeSuccess
                                        else -> tokens.statusApproval
                                    },
                                    animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
                                    label = "notif-push-status-dot",
                                )
                                val pushStatusLabel = when {
                                    liveHosts.isEmpty() ->
                                        skeinString(SkeinStr.settings_notif_push_status_offline)
                                    directApnsError.isNotBlank() || latestDeviceError.isNotBlank() ->
                                        skeinString(SkeinStr.settings_notif_push_status_error)
                                    anyExplicitlyUnsupported ->
                                        skeinString(SkeinStr.settings_notif_push_status_unsupported)
                                    !uiState.pushTokens.hasAnyToken && !anyRegistered ->
                                        skeinString(SkeinStr.settings_notif_push_status_waiting_token)
                                    anyDirectApns ->
                                        skeinString(SkeinStr.settings_notif_push_status_ready_direct)
                                    anyPushSupported ->
                                        skeinString(SkeinStr.settings_notif_push_status_ready)
                                    else ->
                                        skeinString(SkeinStr.settings_notif_push_status_waiting_token)
                                }
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .padding(top = 2.dp, bottom = 4.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    Surface(
                                        shape = CircleShape,
                                        color = SkeinTheme.cardBg,
                                        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                                    ) {
                                        Row(
                                            modifier = Modifier.padding(horizontal = 9.dp, vertical = 4.dp),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                                        ) {
                                            Box(
                                                modifier = Modifier
                                                    .size(6.dp)
                                                    .clip(CircleShape)
                                                    .background(pushDotColor),
                                            )
                                            Text(
                                                text = pushStatusLabel,
                                                style = MaterialTheme.typography.labelMedium,
                                                fontWeight = FontWeight.Medium,
                                                color = colors.text,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                        }
                                    }
                                    Spacer(Modifier.weight(1f))
                                    if (liveHosts.isNotEmpty()) {
                                        SettingsActionPill(
                                            label = skeinString(SkeinStr.settings_notif_push_refresh),
                                            containerColor = tokens.secondaryBtnBg,
                                            contentColor = colors.text,
                                            onClick = actions.onRefreshPushStatus,
                                        )
                                    }
                                }
                                if (livePushStatuses.isNotEmpty()) {
                                    Text(
                                        text = skeinString(
                                            SkeinStr.settings_notif_push_diag_devices,
                                            totalRegisteredDevices,
                                            activeTransport,
                                        ),
                                        style = MaterialTheme.typography.bodySmall,
                                        color = colors.textMuted,
                                    )
                                    Text(
                                        text = skeinString(
                                            SkeinStr.settings_notif_push_diag_tokens,
                                            if (hasAlertToken) "✓" else "–",
                                            if (hasLiveToken) "✓" else "–",
                                            if (hasStartToken) "✓" else "–",
                                        ),
                                        style = MaterialTheme.typography.bodySmall,
                                        color = colors.textMuted,
                                    )
                                }
                                if (anyExplicitlyUnsupported) {
                                    val localizedReason = when (unsupportedReason) {
                                        "apns_config_error" -> skeinString(SkeinStr.settings_notif_push_reason_apns_config)
                                        "relay_push_unsupported" -> skeinString(SkeinStr.settings_notif_push_reason_relay_unsupported)
                                        "relay_disconnected", "" -> skeinString(SkeinStr.settings_notif_push_reason_no_transport)
                                        else -> unsupportedReason
                                    }
                                    Text(
                                        text = localizedReason,
                                        style = MaterialTheme.typography.bodySmall,
                                        color = colors.textMuted,
                                        modifier = Modifier.padding(bottom = 2.dp),
                                    )
                                }
                                val surfaceErr = directApnsError.ifBlank { latestDeviceError }
                                if (surfaceErr.isNotBlank()) {
                                    Text(
                                        text = skeinString(SkeinStr.settings_notif_push_diag_last_error, surfaceErr),
                                        style = MaterialTheme.typography.bodySmall,
                                        color = colors.badgeDeletion,
                                        modifier = Modifier.padding(bottom = 4.dp),
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    // 2A-2. Attention Triage & Focus Controls (4-Layer Desktop Parity)
    item(key = "cat-notifications-attention-group") {
        val colors = SkeinTheme.colors
        SkeinSegmentedGroup(count = 4, outerRadius = 16.dp) { index, shape ->
            val (titleKey, descKey, checked, onChange) = when (index) {
                0 -> AttentionToggleSpec(
                    titleKey = SkeinStr.settings_notif_auto_summon_peek,
                    descKey = SkeinStr.settings_notif_auto_summon_peek_desc,
                    checked = uiState.autoSummonPeek,
                    onChange = actions.onSetAutoSummonPeek,
                )
                1 -> AttentionToggleSpec(
                    titleKey = SkeinStr.settings_notif_quiet_when_viewing,
                    descKey = SkeinStr.settings_notif_quiet_when_viewing_desc,
                    checked = uiState.doneInSightQuiet,
                    onChange = actions.onSetDoneInSightQuiet,
                )
                2 -> AttentionToggleSpec(
                    titleKey = SkeinStr.settings_notif_waiting_escalation,
                    descKey = SkeinStr.settings_notif_waiting_escalation_desc,
                    checked = uiState.waitingEscalationEnabled,
                    onChange = actions.onSetWaitingEscalationEnabled,
                )
                else -> AttentionToggleSpec(
                    titleKey = SkeinStr.settings_notif_chatty_mute_suggestion,
                    descKey = SkeinStr.settings_notif_chatty_mute_suggestion_desc,
                    checked = uiState.chattyMuteSuggestionEnabled,
                    onChange = actions.onSetChattyMuteSuggestionEnabled,
                )
            }
            SkeinSegmentedRow(
                shape = shape,
                showBottomDivider = index < 3,
                onClick = { onChange(!checked) },
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .defaultMinSize(minHeight = 48.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(Space2),
                ) {
                    Column(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(2.dp),
                    ) {
                        Text(
                            text = skeinString(titleKey),
                            style = MaterialTheme.typography.bodyMedium,
                            color = colors.text,
                        )
                        Text(
                            text = skeinString(descKey),
                            style = MaterialTheme.typography.bodySmall,
                            color = colors.textMuted,
                        )
                    }
                    SkeinSwitch(
                        checked = checked,
                        onCheckedChange = onChange,
                    )
                }
            }
        }
    }

    // 2B. Agent Live Updates / Fluid Cloud
    item(key = "cat-notifications-live-header") {
        SkeinSectionHeader(title = skeinString(SkeinStr.settings_live_updates_label))
    }
    item(key = "cat-notifications-live-group") {
        val colors = SkeinTheme.colors
        val tokens = SkeinTheme.tokens
        val liveStatus = liveUpdatesController.status
        val needsBatteryOpt = liveStatus.batteryOptimizationSupported &&
            !liveStatus.ignoringBatteryOptimizations
        val needsLiveActivityAuth = liveStatus.supported && !liveStatus.liveActivityAuthorized

        SkeinSegmentedGroup(count = 1, outerRadius = 16.dp) { _, shape ->
            SkeinSegmentedRow(shape = shape) {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        SkeinIconTile(
                            icon = Icons.Outlined.NotificationsActive,
                            tint = colors.activeControlTint,
                        )
                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(2.dp),
                        ) {
                            Text(
                                text = skeinString(SkeinStr.settings_live_updates_label),
                                style = MaterialTheme.typography.titleMedium,
                                color = colors.text,
                            )
                            Text(
                                text = skeinString(SkeinStr.settings_live_updates_desc),
                                style = MaterialTheme.typography.bodySmall,
                                color = colors.textMuted,
                            )
                        }
                        SkeinSwitch(
                            checked = uiState.liveUpdatesEnabled,
                            onCheckedChange = { checked ->
                                actions.onSetLiveUpdatesEnabled(checked)
                                if (checked && !liveStatus.notificationsEnabled) {
                                    liveUpdatesController.requestNotificationPermission()
                                }
                            },
                        )
                    }

                    AnimatedVisibility(
                        visible = (uiState.liveUpdatesEnabled &&
                            (liveStatus.promotedUpdatesSupported ||
                                !liveStatus.notificationsEnabled ||
                                needsLiveActivityAuth ||
                                needsBatteryOpt)) ||
                            (uiState.notificationPrefs.enabled && needsBatteryOpt),
                        enter = SkeinMotion.expandEnter(reducedMotion),
                        exit = SkeinMotion.collapseExit(reducedMotion),
                    ) {
                        val statusDotColor by animateColorAsState(
                            targetValue = when {
                                !liveStatus.notificationsEnabled -> tokens.statusFailed
                                liveStatus.promotedUpdatesSupported && !liveStatus.promotedUpdatesEnabled ->
                                    tokens.statusApproval
                                needsLiveActivityAuth -> tokens.statusApproval
                                else -> colors.badgeSuccess
                            },
                            animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
                            label = "live-updates-status-dot",
                        )
                        val statusLabel = when {
                            !liveStatus.notificationsEnabled ->
                                skeinString(SkeinStr.settings_live_updates_status_notif_off)
                            liveStatus.promotedUpdatesSupported && !liveStatus.promotedUpdatesEnabled ->
                                skeinString(SkeinStr.settings_live_updates_status_promo_off)
                            needsLiveActivityAuth ->
                                skeinString(SkeinStr.settings_live_updates_status_la_off)
                            else -> skeinString(SkeinStr.settings_live_updates_status_ready)
                        }

                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(10.dp))
                                .background(colors.surfaceInset)
                                .padding(horizontal = 12.dp, vertical = 10.dp),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Surface(
                                shape = CircleShape,
                                color = SkeinTheme.cardBg,
                                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                            ) {
                                Row(
                                    modifier = Modifier.padding(horizontal = 9.dp, vertical = 4.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                                ) {
                                    Box(
                                        modifier = Modifier
                                            .size(6.dp)
                                            .clip(CircleShape)
                                            .background(statusDotColor),
                                    )
                                    Text(
                                        text = statusLabel,
                                        style = MaterialTheme.typography.labelMedium,
                                        fontWeight = FontWeight.Medium,
                                        color = colors.text,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                            }

                            if (liveStatus.promotedUpdatesSupported) {
                                Text(
                                    text = skeinString(SkeinStr.settings_live_updates_open_settings_desc),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = colors.textMuted,
                                )
                            }

                            if (needsLiveActivityAuth) {
                                Text(
                                    text = skeinString(SkeinStr.settings_live_updates_la_off_desc),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = colors.textMuted,
                                )
                            }

                            if (needsBatteryOpt) {
                                Text(
                                    text = skeinString(SkeinStr.settings_live_updates_battery_opt_desc),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = colors.textMuted,
                                )
                            }

                            if (!liveStatus.notificationsEnabled ||
                                liveStatus.promotedUpdatesSupported ||
                                needsLiveActivityAuth ||
                                needsBatteryOpt
                            ) {
                                FlowRow(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    verticalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    if (!liveStatus.notificationsEnabled) {
                                        SettingsActionPill(
                                            label = skeinString(SkeinStr.settings_live_updates_allow_notifications),
                                            containerColor = tokens.primaryBtnBg,
                                            contentColor = tokens.primaryBtnText,
                                            onClick = { liveUpdatesController.requestNotificationPermission() },
                                        )
                                    }
                                    if (liveStatus.promotedUpdatesSupported) {
                                        val emphasizeSettings = liveStatus.notificationsEnabled &&
                                            !liveStatus.promotedUpdatesEnabled
                                        SettingsActionPill(
                                            label = skeinString(SkeinStr.settings_live_updates_open_settings),
                                            containerColor = if (emphasizeSettings) {
                                                tokens.primaryBtnBg
                                            } else {
                                                tokens.secondaryBtnBg
                                            },
                                            contentColor = if (emphasizeSettings) {
                                                tokens.primaryBtnText
                                            } else {
                                                colors.text
                                            },
                                            onClick = { liveUpdatesController.openLiveUpdateSettings() },
                                        )
                                    }
                                    if (needsLiveActivityAuth) {
                                        val emphasizeIosSettings = liveStatus.notificationsEnabled
                                        SettingsActionPill(
                                            label = skeinString(SkeinStr.settings_live_updates_open_ios_settings),
                                            containerColor = if (emphasizeIosSettings) {
                                                tokens.primaryBtnBg
                                            } else {
                                                tokens.secondaryBtnBg
                                            },
                                            contentColor = if (emphasizeIosSettings) {
                                                tokens.primaryBtnText
                                            } else {
                                                colors.text
                                            },
                                            onClick = { liveUpdatesController.openLiveUpdateSettings() },
                                        )
                                    }
                                    if (needsBatteryOpt) {
                                        SettingsActionPill(
                                            label = skeinString(SkeinStr.settings_live_updates_battery_opt),
                                            containerColor = tokens.secondaryBtnBg,
                                            contentColor = colors.text,
                                            onClick = { liveUpdatesController.openBatteryOptimizationSettings() },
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

    // 2C. Notification Sounds / Synthesized Cues
    item(key = "cat-notifications-sound-header") {
        SkeinSectionHeader(title = skeinString(SkeinStr.settings_sound_section))
    }
    item(key = "cat-notifications-sound-group") {
        val colors = SkeinTheme.colors
        SkeinSegmentedGroup(count = 1, outerRadius = 16.dp) { _, shape ->
            SkeinSegmentedRow(shape = shape) {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        SkeinIconTile(
                            icon = Icons.AutoMirrored.Outlined.VolumeUp,
                            tint = colors.activeControlTint,
                        )
                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(2.dp),
                        ) {
                            Text(
                                text = skeinString(SkeinStr.settings_sound_master),
                                style = MaterialTheme.typography.titleMedium,
                                color = colors.text,
                            )
                            Text(
                                text = skeinString(SkeinStr.settings_sound_master_desc),
                                style = MaterialTheme.typography.bodySmall,
                                color = colors.textMuted,
                            )
                        }
                        SkeinSwitch(
                            checked = uiState.soundPrefs.enabled,
                            onCheckedChange = { checked ->
                                actions.onSetSoundPrefs(uiState.soundPrefs.copy(enabled = checked))
                            },
                        )
                    }

                    AnimatedVisibility(
                        visible = uiState.soundPrefs.enabled,
                        enter = SkeinMotion.expandEnter(reducedMotion),
                        exit = SkeinMotion.collapseExit(reducedMotion),
                    ) {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(10.dp))
                                .background(colors.surfaceInset)
                                .padding(horizontal = 12.dp, vertical = 6.dp),
                            verticalArrangement = Arrangement.spacedBy(2.dp),
                        ) {
                            SoundCueToggleRow(
                                label = skeinString(SkeinStr.settings_sound_on_done),
                                checked = uiState.soundPrefs.onDone,
                                enabled = uiState.soundPrefs.enabled,
                                onCheckedChange = { checked ->
                                    actions.onSetSoundPrefs(uiState.soundPrefs.copy(onDone = checked))
                                },
                                onPreview = { actions.onPlayTestSoundCue(SkeinSoundCue.DONE) },
                            )
                            SoundCueToggleRow(
                                label = skeinString(SkeinStr.settings_sound_on_input),
                                checked = uiState.soundPrefs.onInput,
                                enabled = uiState.soundPrefs.enabled,
                                onCheckedChange = { checked ->
                                    actions.onSetSoundPrefs(uiState.soundPrefs.copy(onInput = checked))
                                },
                                onPreview = { actions.onPlayTestSoundCue(SkeinSoundCue.NEEDS_INPUT) },
                            )
                            SoundCueToggleRow(
                                label = skeinString(SkeinStr.settings_sound_on_attention),
                                checked = uiState.soundPrefs.onAttention,
                                enabled = uiState.soundPrefs.enabled,
                                onCheckedChange = { checked ->
                                    actions.onSetSoundPrefs(uiState.soundPrefs.copy(onAttention = checked))
                                },
                                onPreview = { actions.onPlayTestSoundCue(SkeinSoundCue.ATTENTION) },
                            )
                        }
                    }
                }
            }
        }
    }
}

// =============================================================================
// 3. GENERAL (Language + Session Defaults)
// =============================================================================

@OptIn(ExperimentalLayoutApi::class)
private fun LazyListScope.generalCategoryItems(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
) {
    item(key = "cat-general-language-header") {
        SkeinSectionHeader(title = skeinString(SkeinStr.settings_language_section))
    }
    item(key = "cat-general-language-group") {
        val colors = SkeinTheme.colors
        val languageOptions = listOf(
            AppLanguage.AUTO to skeinString(SkeinStr.settings_language_auto),
            AppLanguage.EN_US to skeinString(SkeinStr.settings_language_en),
            AppLanguage.ZH_CN to skeinString(SkeinStr.settings_language_zh),
        )

        SkeinSegmentedGroup(count = 1, outerRadius = 16.dp) { _, shape ->
            SkeinSegmentedRow(shape = shape) {
                Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        SkeinIconTile(
                            icon = Icons.Outlined.Language,
                            tint = colors.activeControlTint,
                        )
                        Column(modifier = Modifier.weight(1f)) {
                            Text(
                                text = skeinString(SkeinStr.settings_language_section),
                                style = MaterialTheme.typography.titleMedium,
                                color = colors.text,
                            )
                            Text(
                                text = languageOptions.firstOrNull { it.first == uiState.language }?.second.orEmpty(),
                                style = MaterialTheme.typography.bodySmall,
                                color = colors.textMuted,
                            )
                        }
                    }
                    SkeinSlidingPillBar(
                        labels = languageOptions.map { it.second.substringBefore(" (") },
                        selectedIndex = languageOptions.indexOfFirst { it.first == uiState.language }.coerceAtLeast(0),
                        onSelect = { chosen ->
                            actions.onSelectLanguage(languageOptions[chosen].first)
                        },
                    )
                }
            }
        }
    }

    item(key = "cat-general-defaults-header") {
        SkeinSectionHeader(title = skeinString(SkeinStr.settings_general_defaults_section))
    }
    item(key = "cat-general-defaults-group") {
        val colors = SkeinTheme.colors
        val accessOptions = listOf(
            ProtocolConstants.ACCESS_ASK to skeinString(SkeinStr.access_mode_ask),
            ProtocolConstants.ACCESS_AUTO_EDIT to skeinString(SkeinStr.access_mode_auto_edit),
            ProtocolConstants.ACCESS_FULL_AUTO to skeinString(SkeinStr.access_mode_full_auto),
        )

        SkeinSegmentedGroup(count = 2, outerRadius = 16.dp) { idx, shape ->
            when (idx) {
                // Default Harness (5 tactile pills with BrandLogo)
                0 -> SkeinSegmentedRow(shape = shape) {
                    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            SkeinIconTile(
                                icon = Icons.Outlined.Build,
                                tint = colors.activeControlTint,
                            )
                            Text(
                                text = skeinString(SkeinStr.settings_default_harness_label),
                                style = MaterialTheme.typography.titleMedium,
                                color = colors.text,
                            )
                        }
                        val harnessChoices = remember(uiState.hosts) {
                            HarnessRegistry.effectiveStructuredHarnessesAcrossHosts(uiState.hosts)
                        }
                        val selectedDefaultKind = HarnessRegistry.normalizeKind(uiState.defaultHarness)
                        FlowRow(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            harnessChoices.forEach { hi ->
                                SkeinActionPill(
                                    label = localizedHarnessShortLabel(hi.kind, hi),
                                    selected = selectedDefaultKind == hi.kind,
                                    onClick = { actions.onSetDefaultHarness(hi.kind) },
                                    leadingContent = {
                                        BrandLogo(
                                            harnessKind = hi.kind,
                                            harnessInfo = hi,
                                            size = 13.dp,
                                        )
                                    },
                                )
                            }
                        }
                    }
                }

                // Default Access Mode (Sliding Pill Bar)
                else -> SkeinSegmentedRow(shape = shape) {
                    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            SkeinIconTile(
                                icon = Icons.Outlined.GppGood,
                                tint = colors.statusInfo,
                            )
                            Text(
                                text = skeinString(SkeinStr.settings_default_access_label),
                                style = MaterialTheme.typography.titleMedium,
                                color = colors.text,
                            )
                        }
                        SkeinSlidingPillBar(
                            labels = accessOptions.map { it.second },
                            selectedIndex = accessOptions.indexOfFirst { it.first == uiState.defaultAccessMode }.coerceAtLeast(0),
                            onSelect = { chosen ->
                                actions.onSetDefaultAccessMode(accessOptions[chosen].first)
                            },
                        )
                    }
                }
            }
        }
    }
}

// =============================================================================
// 4. COLLABORATION (Approval Policy + Peer Collaboration Policy & Switches)
// =============================================================================

private fun LazyListScope.collaborationCategoryItems(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    reducedMotion: Boolean,
) {
    item(key = "cat-collaboration-approval-header") {
        SkeinSectionHeader(title = skeinString(SkeinStr.settings_approval_policy_label))
    }
    item(key = "cat-collaboration-approval-group") {
        val colors = SkeinTheme.colors
        val tokens = SkeinTheme.tokens
        val approvalOptions = listOf(
            ApprovalPolicyMode.BOUNDARY to skeinString(SkeinStr.settings_approval_policy_boundary),
            ApprovalPolicyMode.ASK_ALL to skeinString(SkeinStr.settings_approval_policy_ask_all),
        )

        SkeinSegmentedGroup(count = 1, outerRadius = 16.dp) { _, shape ->
            SkeinSegmentedRow(shape = shape) {
                Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    Row(
                        verticalAlignment = Alignment.Top,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        SkeinIconTile(
                            icon = Icons.Outlined.Shield,
                            tint = tokens.statusApproval,
                        )
                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(2.dp),
                        ) {
                            Text(
                                text = skeinString(SkeinStr.settings_approval_policy_label),
                                style = MaterialTheme.typography.titleMedium,
                                color = colors.text,
                            )
                            Text(
                                text = skeinString(SkeinStr.settings_approval_policy_desc),
                                style = MaterialTheme.typography.bodySmall,
                                color = colors.textMuted,
                            )
                        }
                    }
                    SkeinSlidingPillBar(
                        labels = approvalOptions.map { it.second },
                        selectedIndex = approvalOptions.indexOfFirst { it.first == uiState.approvalPolicy }.coerceAtLeast(0),
                        onSelect = { chosen ->
                            actions.onSetApprovalPolicy(approvalOptions[chosen].first)
                        },
                    )
                }
            }
        }
    }

    item(key = "cat-collaboration-peer-header") {
        SkeinSectionHeader(title = skeinString(SkeinStr.settings_peer_section))
    }
    item(key = "cat-collaboration-peer-group") {
        val colors = SkeinTheme.colors
        val tokens = SkeinTheme.tokens
        val targetPeerHostId = uiState.settingsPeerTargetHost?.host?.id.orEmpty()
        val isPeerPolicyLocked = uiState.isSettingsPeerPolicyLocked
        val currentPeerPolicy = uiState.effectivePeerPolicy(targetPeerHostId, "")
        val isPeerPolicyOff = currentPeerPolicy.policy == ProtocolConstants.PEER_POLICY_OFF
        val peerOptions = listOf(
            Triple(
                ProtocolConstants.PEER_POLICY_OFF,
                skeinString(SkeinStr.settings_peer_policy_off),
                skeinString(SkeinStr.settings_peer_policy_off_desc),
            ),
            Triple(
                ProtocolConstants.PEER_POLICY_AMBIENT_READ,
                skeinString(SkeinStr.settings_peer_policy_ambient_read),
                skeinString(SkeinStr.settings_peer_policy_ambient_read_desc),
            ),
            Triple(
                ProtocolConstants.PEER_POLICY_ASK_ON_WAKE,
                skeinString(SkeinStr.settings_peer_policy_ask_on_wake),
                skeinString(SkeinStr.settings_peer_policy_ask_on_wake_desc),
            ),
            Triple(
                ProtocolConstants.PEER_POLICY_AUTO_COLLABORATE,
                skeinString(SkeinStr.settings_peer_policy_auto_collaborate),
                skeinString(SkeinStr.settings_peer_policy_auto_collaborate_desc),
            ),
        )

        SkeinSegmentedGroup(count = 3, outerRadius = 16.dp) { idx, shape ->
            when (idx) {
                // Peer Collaboration Policy (4-way radio cards)
                0 -> {
                    val peerControlsEnabled = targetPeerHostId.isNotBlank() && !isPeerPolicyLocked
                    SkeinSegmentedRow(shape = shape) {
                        Column(
                            modifier = Modifier
                                .skeinDisabledGrayscale(
                                    disabled = isPeerPolicyLocked,
                                    consumePointerEvents = false,
                                )
                                .alpha(if (targetPeerHostId.isNotBlank() || isPeerPolicyLocked) 1f else 0.5f),
                            verticalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            Row(
                                verticalAlignment = Alignment.Top,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                SkeinIconTile(
                                    icon = Icons.Outlined.Groups,
                                    tint = colors.statusRelay,
                                )
                                Column(
                                    modifier = Modifier.weight(1f),
                                    verticalArrangement = Arrangement.spacedBy(2.dp),
                                ) {
                                    Text(
                                        text = skeinString(SkeinStr.settings_peer_section),
                                        style = MaterialTheme.typography.titleMedium,
                                        color = colors.text,
                                    )
                                    Text(
                                        text = skeinString(SkeinStr.settings_peer_section_hint),
                                        style = MaterialTheme.typography.bodySmall,
                                        color = colors.textMuted,
                                    )
                                }
                            }
                            Column(
                                modifier = Modifier.fillMaxWidth(),
                                verticalArrangement = Arrangement.spacedBy(6.dp),
                            ) {
                                peerOptions.forEach { (policyValue, labelText, descText) ->
                                    val isSelected = currentPeerPolicy.policy == policyValue
                                    val radioInteraction = remember { MutableInteractionSource() }
                                    val radioBg by animateColorAsState(
                                        targetValue = if (isSelected) {
                                            tokens.insetSidebarSelectedBg
                                        } else {
                                            colors.surfaceInset
                                        },
                                        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
                                        label = "peer-policy-card-bg",
                                    )
                                    Surface(
                                        onClick = {
                                            if (peerControlsEnabled) {
                                                actions.onUpdatePeerPolicy(
                                                    targetPeerHostId,
                                                    "",
                                                    currentPeerPolicy.copy(policy = policyValue),
                                                )
                                            }
                                        },
                                        enabled = peerControlsEnabled,
                                        interactionSource = radioInteraction,
                                        shape = RoundedCornerShape(9.dp),
                                        color = radioBg,
                                        border = BorderStroke(
                                            width = if (isSelected) 1.dp else 0.5.dp,
                                            color = if (isSelected) colors.activeControlTint else tokens.hairlineBorder,
                                        ),
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .defaultMinSize(minHeight = 40.dp)
                                            .then(
                                                if (peerControlsEnabled) {
                                                    Modifier.skeinPressScale(radioInteraction, pressedScale = 0.99f)
                                                } else {
                                                    Modifier
                                                },
                                            ),
                                    ) {
                                        Row(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .padding(horizontal = 12.dp, vertical = 8.dp),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                                        ) {
                                            Column(
                                                modifier = Modifier.weight(1f),
                                                verticalArrangement = Arrangement.spacedBy(2.dp),
                                            ) {
                                                Text(
                                                    text = labelText,
                                                    color = colors.text,
                                                    style = MaterialTheme.typography.titleSmall,
                                                    fontWeight = if (isSelected) FontWeight.SemiBold else FontWeight.Medium,
                                                    maxLines = 1,
                                                    overflow = TextOverflow.Ellipsis,
                                                )
                                                Text(
                                                    text = descText,
                                                    color = colors.textMuted,
                                                    style = MaterialTheme.typography.bodySmall,
                                                )
                                            }
                                            if (isSelected) {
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
                    }
                }

                // Sibling Context Updates Toggle
                1 -> {
                    val ambientEnabled = targetPeerHostId.isNotBlank() && !isPeerPolicyLocked && !isPeerPolicyOff
                    val ambientChecked = currentPeerPolicy.ambient == ProtocolConstants.PEER_AMBIENT_DELTA
                    SkeinSegmentedRow(
                        shape = shape,
                        onClick = if (ambientEnabled) {
                            {
                                val nextAmbient = if (!ambientChecked) {
                                    ProtocolConstants.PEER_AMBIENT_DELTA
                                } else {
                                    ProtocolConstants.PEER_AMBIENT_OFF
                                }
                                actions.onUpdatePeerPolicy(
                                    targetPeerHostId,
                                    "",
                                    currentPeerPolicy.copy(ambient = nextAmbient),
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
                                    disabled = isPeerPolicyLocked,
                                    consumePointerEvents = false,
                                )
                                .alpha(if (ambientEnabled || isPeerPolicyLocked) 1f else 0.5f),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            SkeinIconTile(
                                icon = Icons.Outlined.SwapHoriz,
                                tint = colors.statusRelay,
                            )
                            Column(
                                modifier = Modifier.weight(1f),
                                verticalArrangement = Arrangement.spacedBy(2.dp),
                            ) {
                                Text(
                                    text = skeinString(SkeinStr.settings_peer_ambient_label),
                                    style = MaterialTheme.typography.titleMedium,
                                    color = colors.text,
                                )
                                Text(
                                    text = skeinString(SkeinStr.settings_peer_ambient_desc),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = colors.textMuted,
                                )
                            }
                            SkeinSwitch(
                                checked = ambientChecked,
                                enabled = ambientEnabled,
                                onCheckedChange = { enabled ->
                                    if (ambientEnabled) {
                                        val nextAmbient = if (enabled) {
                                            ProtocolConstants.PEER_AMBIENT_DELTA
                                        } else {
                                            ProtocolConstants.PEER_AMBIENT_OFF
                                        }
                                        actions.onUpdatePeerPolicy(
                                            targetPeerHostId,
                                            "",
                                            currentPeerPolicy.copy(ambient = nextAmbient),
                                        )
                                    }
                                },
                            )
                        }
                    }
                }

                // Conflict Auto-Steer Toggle
                else -> {
                    val steerConflictEnabled = targetPeerHostId.isNotBlank() && !isPeerPolicyLocked && !isPeerPolicyOff
                    val steerConflictChecked = currentPeerPolicy.steerOnConflict
                    SkeinSegmentedRow(
                        shape = shape,
                        onClick = if (steerConflictEnabled) {
                            {
                                actions.onUpdatePeerPolicy(
                                    targetPeerHostId,
                                    "",
                                    currentPeerPolicy.copy(steerOnConflict = !steerConflictChecked),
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
                                    disabled = isPeerPolicyLocked,
                                    consumePointerEvents = false,
                                )
                                .alpha(if (steerConflictEnabled || isPeerPolicyLocked) 1f else 0.5f),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            SkeinIconTile(
                                icon = Icons.Outlined.WarningAmber,
                                tint = colors.statusSteer,
                            )
                            Column(
                                modifier = Modifier.weight(1f),
                                verticalArrangement = Arrangement.spacedBy(2.dp),
                            ) {
                                Text(
                                    text = skeinString(SkeinStr.settings_peer_steer_conflict_label),
                                    style = MaterialTheme.typography.titleMedium,
                                    color = colors.text,
                                )
                                Text(
                                    text = skeinString(SkeinStr.settings_peer_steer_conflict_desc),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = colors.textMuted,
                                )
                            }
                            SkeinSwitch(
                                checked = steerConflictChecked,
                                enabled = steerConflictEnabled,
                                onCheckedChange = { enabled ->
                                    if (steerConflictEnabled) {
                                        actions.onUpdatePeerPolicy(
                                            targetPeerHostId,
                                            "",
                                            currentPeerPolicy.copy(steerOnConflict = enabled),
                                        )
                                    }
                                },
                            )
                        }
                    }
                }
            }
        }
    }
}

// =============================================================================
// 5. PROJECTS (Opened Workspaces + Memories + Open Project)
// =============================================================================

private fun LazyListScope.projectsCategoryItems(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    hostNames: Map<String, String>,
    onOpenProjectMemories: (Project) -> Unit,
) {
    item(key = "cat-projects-header") {
        SkeinSectionHeader(
            title = skeinString(SkeinStr.settings_section_projects),
            count = uiState.projects.size,
        )
    }
    item(key = "cat-projects-group") {
        val colors = SkeinTheme.colors
        val tokens = SkeinTheme.tokens
        val projects = uiState.projects
        val isAddProjectLocked = uiState.isSettingsAddProjectLocked
        val rowCount = projects.size.coerceAtLeast(1) + 1

        SkeinSegmentedGroup(count = rowCount, outerRadius = 16.dp) { idx, shape ->
            when {
                projects.isEmpty() && idx == 0 -> SkeinSegmentedRow(shape = shape) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        SkeinIconTile(
                            icon = Icons.Outlined.FolderOpen,
                            tint = colors.textMuted,
                        )
                        Text(
                            text = skeinString(SkeinStr.settings_projects_empty),
                            style = MaterialTheme.typography.bodyMedium,
                            color = colors.textMuted,
                            modifier = Modifier.weight(1f),
                        )
                    }
                }

                idx == rowCount - 1 -> SkeinSegmentedRow(
                    shape = shape,
                    onClick = if (!isAddProjectLocked) actions.onOpenProjectModal else null,
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .skeinDisabledGrayscale(
                                disabled = isAddProjectLocked,
                                consumePointerEvents = false,
                            ),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        SkeinIconTile(
                            icon = Icons.Outlined.CreateNewFolder,
                            tint = colors.activeControlTint,
                        )
                        Text(
                            text = skeinString(SkeinStr.settings_projects_add_btn),
                            style = MaterialTheme.typography.titleMedium,
                            color = colors.text,
                            modifier = Modifier.weight(1f),
                        )
                        Icon(
                            imageVector = Icons.AutoMirrored.Outlined.KeyboardArrowRight,
                            contentDescription = null,
                            tint = colors.textMuted,
                            modifier = Modifier.size(20.dp),
                        )
                    }
                }

                else -> {
                    val proj = projects[idx]
                    val isProjHostLocked = uiState.isHostConnectionLocked(proj.hostId)
                    SkeinSegmentedRow(shape = shape) {
                        Column(
                            modifier = Modifier.skeinDisabledGrayscale(
                                disabled = isProjHostLocked,
                                consumePointerEvents = false,
                            ),
                            verticalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                SkeinProjectTile(
                                    name = proj.name.ifBlank { proj.id },
                                    size = 40.dp,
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
                                            style = MaterialTheme.typography.titleMedium,
                                            color = colors.text,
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
                                    val meta = listOfNotNull(
                                        (hostNames[proj.hostId] ?: proj.hostId).takeIf { it.isNotBlank() },
                                        if (proj.isGit) proj.defaultBranch.ifBlank { "main" } else null,
                                    ).joinToString(" · ")
                                    Text(
                                        text = meta,
                                        style = SkeinTypographyTokens.monoSmall,
                                        color = tokens.mutedFileText,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                                SkeinTonalCircleButton(
                                    icon = Icons.Outlined.DeleteOutline,
                                    contentDescription = skeinString(SkeinStr.project_remove_action),
                                    onClick = { actions.onRemoveProject(proj.hostId, proj.id) },
                                    enabled = !isProjHostLocked,
                                    size = 30.dp,
                                    iconSize = 15.dp,
                                    containerColor = lerp(colors.surfaceInset, tokens.statusFailed, 0.14f),
                                    contentColor = tokens.statusFailed,
                                )
                            }

                            if (proj.rootPath.isNotBlank()) {
                                Text(
                                    text = proj.rootPath,
                                    style = SkeinTypographyTokens.monoSmall,
                                    color = tokens.mutedFileText,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }

                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                SettingsActionPill(
                                    label = skeinString(SkeinStr.sidebar_new_thread),
                                    containerColor = tokens.primaryBtnBg,
                                    contentColor = tokens.primaryBtnText,
                                    enabled = !isProjHostLocked,
                                    onClick = {
                                        actions.onStartDraftSession(proj.hostId, proj.id, "")
                                    },
                                    modifier = Modifier.weight(1f),
                                )
                                SettingsActionPill(
                                    label = skeinString(SkeinStr.settings_memories_btn),
                                    containerColor = tokens.secondaryBtnBg,
                                    contentColor = colors.text,
                                    enabled = !isProjHostLocked,
                                    onClick = {
                                        actions.onLoadProjectMemories(proj.hostId, proj.id)
                                        onOpenProjectMemories(proj)
                                    },
                                    modifier = Modifier.weight(1f),
                                )
                                SettingsActionPill(
                                    label = skeinString(SkeinStr.common_open),
                                    containerColor = tokens.secondaryBtnBg,
                                    contentColor = colors.text,
                                    enabled = !isProjHostLocked,
                                    onClick = {
                                        actions.onSetGroupMode(SessionGroupMode.PROJECTS)
                                        actions.onSelectTab(MainTab.SESSIONS)
                                    },
                                    modifier = Modifier.weight(1f),
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

// =============================================================================
// 6. HOSTS (Remote Hosts + Pairing + Local-First Trust Boundary)
// =============================================================================

private fun LazyListScope.hostsCategoryItems(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    liveHostCount: Int,
) {
    item(key = "cat-hosts-manage-header") {
        SkeinSectionHeader(title = skeinString(SkeinStr.hosts_title))
    }
    item(key = "cat-hosts-manage-group") {
        val colors = SkeinTheme.colors
        SkeinSegmentedGroup(count = 2, outerRadius = 16.dp) { idx, shape ->
            when (idx) {
                0 -> SkeinSegmentedRow(
                    shape = shape,
                    onClick = { actions.onSelectTab(MainTab.HOSTS) },
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        SkeinIconTile(
                            icon = Icons.Outlined.Dns,
                            tint = colors.activeControlTint,
                        )
                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(2.dp),
                        ) {
                            Text(
                                text = skeinString(SkeinStr.hosts_title),
                                style = MaterialTheme.typography.titleMedium,
                                color = colors.text,
                            )
                            Text(
                                text = "$liveHostCount / ${uiState.hosts.size}",
                                style = SkeinTypographyTokens.monoSmall,
                                color = colors.textMuted,
                            )
                        }
                        Icon(
                            imageVector = Icons.AutoMirrored.Outlined.KeyboardArrowRight,
                            contentDescription = null,
                            tint = colors.textMuted,
                            modifier = Modifier.size(20.dp),
                        )
                    }
                }

                else -> SkeinSegmentedRow(
                    shape = shape,
                    onClick = actions.onOpenPairing,
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        SkeinIconTile(
                            icon = Icons.Outlined.QrCodeScanner,
                            tint = colors.statusRelay,
                        )
                        Text(
                            text = skeinString(SkeinStr.hosts_pair_action),
                            style = MaterialTheme.typography.titleMedium,
                            color = colors.text,
                            modifier = Modifier.weight(1f),
                        )
                        Icon(
                            imageVector = Icons.AutoMirrored.Outlined.KeyboardArrowRight,
                            contentDescription = null,
                            tint = colors.textMuted,
                            modifier = Modifier.size(20.dp),
                        )
                    }
                }
            }
        }
    }

    item(key = "cat-hosts-trust-header") {
        SkeinSectionHeader(title = skeinString(SkeinStr.hosts_trust_boundary_title))
    }
    item(key = "cat-hosts-trust-group") {
        val colors = SkeinTheme.colors
        SkeinSegmentedGroup(count = 1, outerRadius = 16.dp) { _, shape ->
            SkeinSegmentedRow(shape = shape) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.Top,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    SkeinIconTile(
                        icon = Icons.Outlined.GppGood,
                        tint = colors.statusInfo,
                    )
                    Column(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        Text(
                            text = skeinString(SkeinStr.hosts_trust_boundary_title),
                            style = MaterialTheme.typography.titleMedium,
                            color = colors.text,
                        )
                        Text(
                            text = skeinString(SkeinStr.hosts_trust_boundary_desc),
                            style = MaterialTheme.typography.bodySmall,
                            color = colors.textMuted,
                        )
                    }
                }
            }
        }
    }
}

// =============================================================================
// 7. TROUBLESHOOTING (Detected Harnesses, Office Toolchain, Diagnostics & Demo)
// =============================================================================

@OptIn(ExperimentalLayoutApi::class)
private fun LazyListScope.troubleshootingCategoryItems(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    reducedMotion: Boolean,
    detectedHarnesses: List<String>,
    diagnosticsCopied: Boolean,
    onCopyDiagnostics: () -> Unit,
) {
    // 7A. Detected Harnesses
    item(key = "cat-troubleshooting-harnesses-header") {
        SkeinSectionHeader(title = skeinString(SkeinStr.settings_about_harnesses_label))
    }
    item(key = "cat-troubleshooting-harnesses-group") {
        val colors = SkeinTheme.colors
        val tokens = SkeinTheme.tokens
        SkeinSegmentedGroup(count = 1, outerRadius = 16.dp) { _, shape ->
            SkeinSegmentedRow(shape = shape) {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        SkeinIconTile(
                            icon = Icons.Outlined.Memory,
                            tint = colors.statusInfo,
                        )
                        Text(
                            text = skeinString(SkeinStr.settings_about_harnesses_label),
                            style = MaterialTheme.typography.titleMedium,
                            color = colors.text,
                        )
                    }
                    if (detectedHarnesses.isEmpty()) {
                        Text(
                            text = skeinString(SkeinStr.settings_about_harnesses_none),
                            style = MaterialTheme.typography.bodySmall,
                            color = colors.textMuted,
                        )
                    } else {
                        val detectedInfoByKind = remember(uiState.hosts) {
                            HarnessRegistry.effectiveStructuredHarnessesAcrossHosts(uiState.hosts)
                                .associateBy { it.kind }
                        }
                        FlowRow(
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                            verticalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            detectedHarnesses.forEach { kind ->
                                val normKind = HarnessRegistry.normalizeKind(kind)
                                val info = detectedInfoByKind[normKind]
                                Surface(
                                    shape = RoundedCornerShape(8.dp),
                                    color = colors.surfaceInset,
                                    border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                                ) {
                                    Row(
                                        modifier = Modifier.padding(horizontal = Space2, vertical = Space1),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(Space1),
                                    ) {
                                        BrandLogo(
                                            harnessKind = kind,
                                            harnessInfo = info,
                                            size = 13.dp,
                                        )
                                        Text(
                                            text = harnessShortName(kind, info),
                                            color = colors.text,
                                            style = SkeinTypographyTokens.monoSmall,
                                            fontWeight = FontWeight.Medium,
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

    // 7B. Office Toolchain Readiness per Host
    item(key = "cat-troubleshooting-office-header") {
        SkeinSectionHeader(title = skeinString(SkeinStr.settings_office_toolchain_section))
    }
    item(key = "cat-troubleshooting-office-group") {
        val colors = SkeinTheme.colors
        val tokens = SkeinTheme.tokens
        val connectedHosts = uiState.hosts.filter { it.isLive || (it.host.connected && !it.isConnectingOrSyncing) }
        val toolchainRowCount = connectedHosts.size.coerceAtLeast(1)

        SkeinSegmentedGroup(count = toolchainRowCount, outerRadius = 16.dp) { idx, shape ->
            if (connectedHosts.isEmpty()) {
                SkeinSegmentedRow(shape = shape) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        SkeinIconTile(
                            icon = Icons.Outlined.TableChart,
                            tint = colors.textMuted,
                        )
                        Text(
                            text = skeinString(SkeinStr.settings_office_toolchain_empty),
                            style = MaterialTheme.typography.bodySmall,
                            color = colors.textMuted,
                            modifier = Modifier.weight(1f),
                        )
                    }
                }
            } else {
                val hs = connectedHosts[idx]
                val report = uiState.officeToolchainByHost[hs.host.id]
                SkeinSegmentedRow(shape = shape) {
                    Column(
                        modifier = Modifier.fillMaxWidth(),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            SkeinIconTile(
                                icon = Icons.Outlined.TableChart,
                                tint = colors.activeControlTint,
                            )
                            Column(
                                modifier = Modifier.weight(1f),
                                verticalArrangement = Arrangement.spacedBy(2.dp),
                            ) {
                                Text(
                                    text = hs.host.name.ifBlank { hs.host.id },
                                    style = MaterialTheme.typography.titleMedium,
                                    color = colors.text,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                                Text(
                                    text = if (report != null) {
                                        val ready = report.tools.count { it.available }
                                        skeinString(
                                            SkeinStr.settings_office_toolchain_ready_count,
                                            ready,
                                            report.tools.size,
                                        )
                                    } else {
                                        skeinString(SkeinStr.settings_office_toolchain_desc)
                                    },
                                    style = MaterialTheme.typography.bodySmall,
                                    color = colors.textMuted,
                                )
                            }
                            if (uiState.officeToolchainLoading) {
                                CircularProgressIndicator(
                                    modifier = Modifier.size(20.dp),
                                    strokeWidth = 2.dp,
                                    color = colors.activeControlTint,
                                )
                            } else {
                                SettingsActionPill(
                                    label = skeinString(SkeinStr.settings_office_toolchain_probe_btn),
                                    containerColor = tokens.secondaryBtnBg,
                                    contentColor = colors.activeControlTint,
                                    onClick = { actions.onProbeOfficeToolchain(hs.host.id, true) },
                                )
                            }
                        }

                        if (report != null) {
                            FlowRow(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(6.dp),
                                verticalArrangement = Arrangement.spacedBy(6.dp),
                            ) {
                                SkeinPill(
                                    label = if (report.pythonAvailable) {
                                        skeinString(
                                            SkeinStr.settings_office_toolchain_python_ready,
                                            report.pythonVersion.ifBlank { "3" },
                                        )
                                    } else {
                                        skeinString(SkeinStr.settings_office_toolchain_python_missing)
                                    },
                                    accentColor = if (report.pythonAvailable) {
                                        colors.badgeSuccess
                                    } else {
                                        tokens.statusFailed
                                    },
                                    monospace = true,
                                )
                                report.tools.forEach { tool ->
                                    val toolLabel = if (tool.available && tool.version.isNotBlank()) {
                                        "${tool.name} ${tool.version}"
                                    } else {
                                        tool.name
                                    }
                                    SkeinPill(
                                        label = toolLabel,
                                        accentColor = if (tool.available) {
                                            colors.badgeSuccess
                                        } else {
                                            tokens.statusApproval
                                        },
                                        monospace = true,
                                    )
                                }
                            }
                            val firstMissingHint = report.tools
                                .firstOrNull { !it.available && it.installHint.isNotBlank() }
                                ?.installHint
                            if (!firstMissingHint.isNullOrBlank()) {
                                Text(
                                    text = skeinString(
                                        SkeinStr.settings_office_toolchain_missing_hint,
                                        firstMissingHint,
                                    ),
                                    style = SkeinTypographyTokens.monoSmall,
                                    color = colors.textMuted,
                                )
                            }
                        }
                    }
                }
            }
        }
    }

    // 7C. Diagnostics & Preview Tools
    item(key = "cat-troubleshooting-tools-header") {
        SkeinSectionHeader(title = skeinString(SkeinStr.settings_troubleshooting_tools_section))
    }
    item(key = "cat-troubleshooting-tools-group") {
        val colors = SkeinTheme.colors
        val tokens = SkeinTheme.tokens
        val toolsRowCount = if (uiState.demoMode) 3 else 2

        SkeinSegmentedGroup(count = toolsRowCount, outerRadius = 16.dp) { idx, shape ->
            when (idx) {
                0 -> SkeinSegmentedRow(
                    shape = shape,
                    onClick = onCopyDiagnostics,
                ) {
                    val copyTint by animateColorAsState(
                        targetValue = if (diagnosticsCopied) tokens.statusDone else colors.activeControlTint,
                        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
                        label = "diag-copy-tint",
                    )
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        SkeinIconTile(
                            icon = if (diagnosticsCopied) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                            tint = copyTint,
                        )
                        Text(
                            text = skeinString(
                                if (diagnosticsCopied) {
                                    SkeinStr.settings_about_diagnostics_copied
                                } else {
                                    SkeinStr.settings_about_copy_diagnostics
                                },
                            ),
                            style = MaterialTheme.typography.titleMedium,
                            color = if (diagnosticsCopied) tokens.statusDone else colors.text,
                            modifier = Modifier.weight(1f),
                        )
                    }
                }

                1 -> SkeinSegmentedRow(
                    shape = shape,
                    onClick = { actions.onToggleDemoMode(!uiState.demoMode) },
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        SkeinIconTile(
                            icon = Icons.Outlined.Terminal,
                            tint = colors.statusInfo,
                        )
                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(2.dp),
                        ) {
                            Text(
                                text = skeinString(SkeinStr.settings_demo_section),
                                style = MaterialTheme.typography.titleMedium,
                                color = colors.text,
                            )
                            Text(
                                text = skeinString(SkeinStr.settings_demo_desc),
                                style = MaterialTheme.typography.bodySmall,
                                color = colors.textMuted,
                            )
                        }
                        SkeinSwitch(
                            checked = uiState.demoMode,
                            onCheckedChange = actions.onToggleDemoMode,
                        )
                    }
                }

                else -> SkeinSegmentedRow(shape = shape) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        SettingsActionPill(
                            label = skeinString(SkeinStr.settings_demo_trigger_security),
                            containerColor = lerp(colors.surfaceInset, tokens.statusFailed, 0.14f),
                            contentColor = tokens.statusFailed,
                            onClick = actions.onTriggerDemoSecurityAlert,
                            modifier = Modifier.weight(1f),
                        )
                        SettingsActionPill(
                            label = skeinString(
                                if (uiState.isAnyHostSyncing) {
                                    SkeinStr.settings_demo_clear_sync
                                } else {
                                    SkeinStr.settings_demo_trigger_sync
                                },
                            ),
                            containerColor = lerp(colors.surfaceInset, tokens.statusApproval, 0.14f),
                            contentColor = tokens.statusApproval,
                            onClick = { actions.onToggleDemoSyncLockout(!uiState.isAnyHostSyncing) },
                            modifier = Modifier.weight(1f),
                        )
                    }
                }
            }
        }
    }
}

// =============================================================================
// 8. ABOUT (App Identity Hero, Version & Protocol, Self-Update)
// =============================================================================

@OptIn(ExperimentalLayoutApi::class)
private fun LazyListScope.aboutCategoryItems(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    reducedMotion: Boolean,
    liveHostCount: Int,
) {
    // 8A. Compact App Identity Hero Card
    item(key = "cat-about-hero") {
        val colors = SkeinTheme.colors
        val tokens = SkeinTheme.tokens
        val activeThemeLabel = themeDisplayName(uiState.theme)
        val hostRatio = "$liveHostCount/${uiState.hosts.size}"
        val dotColor by animateColorAsState(
            targetValue = when {
                liveHostCount > 0 -> colors.badgeSuccess
                uiState.connectingHosts.isNotEmpty() -> tokens.statusApproval
                else -> colors.textMuted.copy(alpha = 0.45f)
            },
            animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
            label = "about-hero-dot",
        )

        Surface(
            shape = RoundedCornerShape(16.dp),
            color = SkeinTheme.cardBg,
            contentColor = colors.text,
            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 6.dp),
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 14.dp, vertical = 12.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Box(
                    modifier = Modifier
                        .size(38.dp)
                        .clip(RoundedCornerShape(10.dp))
                        .background(tokens.primaryBtnBg),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Hub,
                        contentDescription = null,
                        tint = tokens.primaryBtnText,
                        modifier = Modifier.size(20.dp),
                    )
                }
                Spacer(Modifier.width(12.dp))
                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            text = skeinString(SkeinStr.app_name),
                            style = MaterialTheme.typography.titleMedium,
                            fontWeight = FontWeight.SemiBold,
                            color = colors.text,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        Surface(
                            shape = CircleShape,
                            color = colors.surfaceInset,
                            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                        ) {
                            Row(
                                modifier = Modifier.padding(horizontal = 7.dp, vertical = 2.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(5.dp),
                            ) {
                                Box(
                                    modifier = Modifier
                                        .size(6.dp)
                                        .clip(CircleShape)
                                        .background(dotColor),
                                )
                                Text(
                                    text = hostRatio,
                                    style = SkeinTypographyTokens.monoSmall,
                                    color = colors.textMuted,
                                )
                            }
                        }
                    }
                    Text(
                        text = "v${PlatformBuildInfo.versionName} · $activeThemeLabel",
                        style = MaterialTheme.typography.bodySmall,
                        color = colors.textMuted,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }
    }

    // 8B. Version & Protocol
    item(key = "cat-about-version-header") {
        SkeinSectionHeader(title = skeinString(SkeinStr.settings_diagnostics_section))
    }
    item(key = "cat-about-version-group") {
        val colors = SkeinTheme.colors
        SkeinSegmentedGroup(count = 1, outerRadius = 16.dp) { _, shape ->
            SkeinSegmentedRow(shape = shape) {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        SkeinIconTile(
                            icon = Icons.Outlined.Info,
                            tint = colors.activeControlTint,
                        )
                        Text(
                            text = skeinString(SkeinStr.settings_diagnostics_section),
                            style = MaterialTheme.typography.titleMedium,
                            color = colors.text,
                        )
                    }
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(10.dp))
                            .background(colors.surfaceInset)
                            .padding(12.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        SettingsKeyValueRow(
                            label = skeinString(SkeinStr.settings_about_app_version),
                            value = "v${PlatformBuildInfo.versionName} (#${PlatformBuildInfo.versionCode})",
                            valueColor = colors.text,
                        )
                        SettingsKeyValueRow(
                            label = skeinString(SkeinStr.settings_protocol_label),
                            value = uiState.schemaVersion,
                            valueColor = colors.text,
                        )
                    }
                }
            }
        }
    }

    // 8C. App Updates
    item(key = "cat-about-update-header") {
        SkeinSectionHeader(title = skeinString(SkeinStr.update_section_title))
    }
    item(key = "cat-about-update-group") {
        val colors = SkeinTheme.colors
        val tokens = SkeinTheme.tokens
        SkeinSegmentedGroup(count = 1, outerRadius = 16.dp) { _, shape ->
            SkeinSegmentedRow(shape = shape) {
                val appUpdate = uiState.appUpdate
                val release = appUpdate.availableRelease
                val isIosTarget = PlatformBuildInfo.targetPlatform == ProtocolConstants.UPDATE_TARGET_IOS ||
                    (release != null && release.externalUrl.isNotBlank() && release.fileName.isBlank())
                val hostLabel = appUpdate.availableHostName.ifBlank { appUpdate.availableHostId }
                val subtitleText = when {
                    appUpdate.checking -> skeinString(SkeinStr.update_checking)
                    release != null -> skeinString(
                        SkeinStr.update_available_summary,
                        release.versionName,
                        release.versionCode.toString(),
                        hostLabel.ifBlank { "skeind" },
                    )
                    appUpdate.upToDateFeedback -> skeinString(SkeinStr.update_up_to_date)
                    else -> skeinString(SkeinStr.update_no_package_hosted)
                }

                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        SkeinIconTile(
                            icon = Icons.Outlined.SystemUpdate,
                            tint = if (release != null) colors.accent else colors.activeControlTint,
                        )
                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(2.dp),
                        ) {
                            Text(
                                text = skeinString(SkeinStr.update_section_title),
                                style = MaterialTheme.typography.titleMedium,
                                color = colors.text,
                            )
                            Text(
                                text = subtitleText,
                                style = MaterialTheme.typography.bodySmall,
                                color = if (appUpdate.upToDateFeedback) {
                                    colors.badgeSuccess
                                } else {
                                    colors.textMuted
                                },
                            )
                        }
                        if (appUpdate.checking) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(18.dp),
                                strokeWidth = 2.dp,
                                color = colors.activeControlTint,
                            )
                        }
                    }

                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(10.dp))
                            .background(colors.surfaceInset)
                            .padding(12.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        SettingsKeyValueRow(
                            label = skeinString(SkeinStr.update_current_build_label),
                            value = "v${PlatformBuildInfo.versionName} (#${PlatformBuildInfo.versionCode})",
                            valueColor = colors.text,
                        )
                        if (appUpdate.updatesUrl.isNotBlank()) {
                            SettingsKeyValueRow(
                                label = skeinString(SkeinStr.update_ota_source_label),
                                value = appUpdate.updatesUrl,
                                valueColor = colors.textMuted,
                            )
                        }
                        if (release != null) {
                            val latestParts = buildList {
                                val ver = if (release.versionCode > 0L) {
                                    "v${release.versionName} (#${release.versionCode})"
                                } else {
                                    "v${release.versionName}"
                                }
                                add(ver)
                                val sizeStr = formatAppUpdateBytes(release.sizeBytes)
                                if (sizeStr.isNotBlank()) add(sizeStr)
                                val shortCommit = release.gitCommit.trim().take(7)
                                if (shortCommit.isNotBlank()) add(shortCommit)
                            }
                            SettingsKeyValueRow(
                                label = skeinString(SkeinStr.update_latest_build_label),
                                value = latestParts.joinToString(" · "),
                                valueColor = colors.activeControlTint,
                            )
                            if (hostLabel.isNotBlank()) {
                                SettingsKeyValueRow(
                                    label = skeinString(SkeinStr.update_host_source_label),
                                    value = hostLabel,
                                    valueColor = colors.text,
                                )
                            }
                            val normSha = normalizeSha256Hex(release.sha256).ifBlank { release.sha256.trim() }
                            if (normSha.isNotBlank()) {
                                SettingsKeyValueRow(
                                    label = "SHA-256",
                                    value = if (normSha.length > 16) "${normSha.take(16)}…" else normSha,
                                    valueColor = colors.textMuted,
                                )
                            }
                            if (release.notes.isNotBlank()) {
                                Text(
                                    text = release.notes.trim(),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = colors.textMuted,
                                    maxLines = 3,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }
                    }

                    if (appUpdate.signingCertMismatch) {
                        Surface(
                            modifier = Modifier.fillMaxWidth(),
                            shape = RoundedCornerShape(8.dp),
                            color = lerp(colors.surfaceInset, tokens.statusApproval, 0.14f),
                            border = BorderStroke(0.5.dp, tokens.statusApproval.copy(alpha = 0.45f)),
                        ) {
                            Row(
                                modifier = Modifier.padding(horizontal = 10.dp, vertical = 8.dp),
                                verticalAlignment = Alignment.Top,
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Icon(
                                    imageVector = Icons.Outlined.WarningAmber,
                                    contentDescription = null,
                                    tint = tokens.statusApproval,
                                    modifier = Modifier.size(16.dp),
                                )
                                Text(
                                    text = skeinString(SkeinStr.update_signing_mismatch_warning),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = colors.text,
                                )
                            }
                        }
                    }

                    if (appUpdate.isDownloadingOrVerifying) {
                        val fraction = appUpdate.downloadProgressFraction
                        val statusLine = if (appUpdate.download.phase == ProtocolConstants.UPDATE_PHASE_VERIFYING) {
                            skeinString(SkeinStr.update_banner_verifying)
                        } else {
                            val pct = ((fraction ?: 0f) * 100f).toInt().coerceIn(0, 100)
                            skeinString(SkeinStr.update_banner_downloading, pct)
                        }
                        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            Text(
                                text = statusLine,
                                style = MaterialTheme.typography.bodySmall,
                                color = colors.text,
                            )
                            if (appUpdate.download.phase == ProtocolConstants.UPDATE_PHASE_DOWNLOADING && fraction != null) {
                                LinearProgressIndicator(
                                    progress = { fraction },
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .height(5.dp)
                                        .clip(CircleShape),
                                    color = colors.accent,
                                    trackColor = tokens.sliderTrackBg,
                                )
                            } else {
                                LinearProgressIndicator(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .height(5.dp)
                                        .clip(CircleShape),
                                    color = colors.accent,
                                    trackColor = tokens.sliderTrackBg,
                                )
                            }
                        }
                    }

                    if (appUpdate.needsInstallPermission) {
                        Text(
                            text = skeinString(SkeinStr.update_banner_permission_needed),
                            style = MaterialTheme.typography.bodySmall,
                            color = tokens.statusApproval,
                        )
                    }

                    appUpdate.errorMessage?.let { errSpec ->
                        Text(
                            text = skeinString(SkeinStr.update_banner_failed, errSpec.resolve()),
                            style = MaterialTheme.typography.bodySmall,
                            color = tokens.statusFailed,
                        )
                    }

                    if (isIosTarget && release != null && release.externalUrl.isBlank()) {
                        Text(
                            text = skeinString(SkeinStr.update_ios_external_hint),
                            style = MaterialTheme.typography.bodySmall,
                            color = colors.textMuted,
                        )
                    }

                    FlowRow(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        SettingsActionPill(
                            label = skeinString(SkeinStr.update_action_check),
                            containerColor = tokens.secondaryBtnBg,
                            contentColor = colors.activeControlTint,
                            enabled = !appUpdate.checking && !appUpdate.isDownloadingOrVerifying,
                            onClick = actions.onCheckAppUpdate,
                        )
                        if (release != null) {
                            when {
                                appUpdate.isDownloadingOrVerifying -> {
                                    SettingsActionPill(
                                        label = skeinString(SkeinStr.update_action_cancel),
                                        containerColor = lerp(colors.surfaceInset, tokens.statusFailed, 0.14f),
                                        contentColor = tokens.statusFailed,
                                        onClick = actions.onCancelAppUpdateDownload,
                                    )
                                }
                                appUpdate.needsInstallPermission -> {
                                    SettingsActionPill(
                                        label = skeinString(SkeinStr.update_action_allow_install),
                                        containerColor = tokens.primaryBtnBg,
                                        contentColor = tokens.primaryBtnText,
                                        onClick = actions.onAllowUnknownAppInstalls,
                                    )
                                    if (appUpdate.isDownloadReady) {
                                        SettingsActionPill(
                                            label = skeinString(SkeinStr.update_action_install),
                                            containerColor = tokens.secondaryBtnBg,
                                            contentColor = colors.text,
                                            onClick = actions.onInstallDownloadedAppUpdate,
                                        )
                                    }
                                }
                                appUpdate.isDownloadReady -> {
                                    SettingsActionPill(
                                        label = skeinString(SkeinStr.update_action_install),
                                        containerColor = tokens.primaryBtnBg,
                                        contentColor = tokens.primaryBtnText,
                                        onClick = actions.onInstallDownloadedAppUpdate,
                                    )
                                }
                                isIosTarget -> {
                                    if (release.externalUrl.isNotBlank()) {
                                        SettingsActionPill(
                                            label = skeinString(SkeinStr.update_action_open_link),
                                            containerColor = tokens.primaryBtnBg,
                                            contentColor = tokens.primaryBtnText,
                                            onClick = { actions.onOpenExternalAppUpdateUrl(release.externalUrl) },
                                        )
                                    }
                                }
                                else -> {
                                    val btnLabel = if (
                                        appUpdate.download.phase == ProtocolConstants.UPDATE_PHASE_FAILED ||
                                        appUpdate.errorMessage != null
                                    ) {
                                        skeinString(SkeinStr.update_action_retry)
                                    } else {
                                        skeinString(SkeinStr.update_action_download)
                                    }
                                    SettingsActionPill(
                                        label = btnLabel,
                                        containerColor = tokens.primaryBtnBg,
                                        contentColor = tokens.primaryBtnText,
                                        onClick = actions.onStartAppUpdateDownload,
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

// =============================================================================
// Shared Internal Helpers
// =============================================================================

@Composable
internal fun settingsGroupModeLabel(mode: SessionGroupMode): String = when (mode) {
    SessionGroupMode.PROJECTS -> skeinString(SkeinStr.sidebar_view_projects)
    SessionGroupMode.ATTENTION -> skeinString(SkeinStr.sidebar_view_attention)
    SessionGroupMode.STATUS -> skeinString(SkeinStr.sidebar_view_status)
    SessionGroupMode.HOST -> skeinString(SkeinStr.sidebar_view_host)
    SessionGroupMode.HARNESS -> skeinString(SkeinStr.sidebar_view_harness)
    SessionGroupMode.RECENT -> skeinString(SkeinStr.sidebar_view_recent)
}

@Composable
internal fun settingsSortOrderLabel(order: SessionSortOrder): String = when (order) {
    SessionSortOrder.UPDATED -> skeinString(SkeinStr.sidebar_sort_updated)
    SessionSortOrder.CREATED -> skeinString(SkeinStr.sidebar_sort_created)
    SessionSortOrder.MANUAL -> skeinString(SkeinStr.sidebar_sort_manual)
}

@Composable
internal fun themeDisplayName(themeId: SkeinThemeId): String =
    when (themeId) {
        SkeinThemeId.SKEIN_DARK -> skeinString(SkeinStr.settings_theme_skein_dark)
        SkeinThemeId.SKEIN_LIGHT -> skeinString(SkeinStr.settings_theme_skein_light)
        SkeinThemeId.DUSK_DARK -> skeinString(SkeinStr.settings_theme_dusk_dark)
        SkeinThemeId.DUSK_LIGHT -> skeinString(SkeinStr.settings_theme_dusk_light)
        SkeinThemeId.EVERFOREST -> skeinString(SkeinStr.settings_theme_everforest)
        SkeinThemeId.GRUVBOX -> skeinString(SkeinStr.settings_theme_gruvbox)
    }

internal fun buildRedactedDiagnosticsJson(uiState: SkeinUiState): String {
    val obj = buildJsonObject {
        put("app_version", JsonPrimitive(PlatformBuildInfo.versionName))
        put("app_version_code", JsonPrimitive(PlatformBuildInfo.versionCode))
        put("schema_version", JsonPrimitive(uiState.schemaVersion))
        put("theme", JsonPrimitive(uiState.theme.id))
        put("language", JsonPrimitive(uiState.language.tag))
        put("inset_cards", JsonPrimitive(uiState.insetCards))
        put("sidebar_view", JsonPrimitive(uiState.groupMode.wireValue))
        put("sidebar_sort", JsonPrimitive(uiState.sortOrder.wireValue))
        put("diff_order", JsonPrimitive(uiState.diffOrder.id))
        put("approval_policy", JsonPrimitive(uiState.approvalPolicy.id))
        put("live_updates_enabled", JsonPrimitive(uiState.liveUpdatesEnabled))
        put("notifications_enabled", JsonPrimitive(uiState.notificationPrefs.enabled))
        put("remote_push_enabled", JsonPrimitive(uiState.notificationPrefs.remotePushEnabled))
        put("default_harness", JsonPrimitive(uiState.defaultHarness))
        put("default_access_mode", JsonPrimitive(uiState.defaultAccessMode))
        put("demo_mode", JsonPrimitive(uiState.demoMode))
        put("host_count", JsonPrimitive(uiState.hosts.size))
        put(
            "live_host_count",
            JsonPrimitive(uiState.hosts.count { it.isLive || (it.host.connected && !it.isConnectingOrSyncing) }),
        )
        put("project_count", JsonPrimitive(uiState.projects.size))
        put("session_count", JsonPrimitive(uiState.sessions.size))
        put("pending_approval_count", JsonPrimitive(uiState.approvals.size))
        put(
            "hosts",
            buildJsonArray {
                uiState.hosts.forEach { hs ->
                    add(
                        buildJsonObject {
                            put("mode", JsonPrimitive(hs.effectiveMode))
                            put("phase", JsonPrimitive(hs.phase))
                            put(
                                "available_harnesses",
                                buildJsonArray {
                                    hs.harnesses.filter { it.available }.forEach { h ->
                                        add(JsonPrimitive(h.kind))
                                    }
                                },
                            )
                        },
                    )
                }
            },
        )
    }
    return obj.toString()
}

// =============================================================================
// Private Helper Composables
// =============================================================================

@Composable
private fun SettingsActionPill(
    label: String,
    containerColor: Color,
    contentColor: Color,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
) {
    SkeinCompactSurface(
        onClick = onClick,
        enabled = enabled,
        shape = RoundedCornerShape(9.dp),
        color = containerColor,
        contentColor = contentColor,
        modifier = modifier,
    ) {
        Box(
            modifier = Modifier
                .heightIn(min = 34.dp)
                .padding(horizontal = 12.dp, vertical = 6.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = label,
                style = MaterialTheme.typography.labelLarge.copy(fontSize = 12.5.sp),
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                softWrap = false,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun NotificationToggleRow(
    label: String,
    checked: Boolean,
    enabled: Boolean,
    onCheckedChange: (Boolean) -> Unit,
) {
    val colors = SkeinTheme.colors
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .alpha(if (enabled) 1f else 0.5f)
            .padding(vertical = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(Space2),
    ) {
        Text(
            text = label,
            color = colors.text,
            style = MaterialTheme.typography.bodyMedium,
            modifier = Modifier.weight(1f),
        )
        SkeinSwitch(
            checked = checked,
            enabled = enabled,
            onCheckedChange = onCheckedChange,
        )
    }
}

@Composable
private fun SoundCueToggleRow(
    label: String,
    checked: Boolean,
    enabled: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    onPreview: () -> Unit,
) {
    val colors = SkeinTheme.colors
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .alpha(if (enabled) 1f else 0.5f)
            .padding(vertical = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(Space2),
    ) {
        Text(
            text = label,
            color = colors.text,
            style = MaterialTheme.typography.bodyMedium,
            modifier = Modifier.weight(1f),
        )
        SkeinTonalCircleButton(
            icon = Icons.AutoMirrored.Outlined.VolumeUp,
            contentDescription = skeinString(SkeinStr.settings_sound_test),
            onClick = onPreview,
            enabled = enabled,
            size = 28.dp,
            iconSize = 14.dp,
            containerColor = SkeinTheme.tokens.secondaryBtnBg,
            contentColor = if (enabled) colors.activeControlTint else colors.textMuted,
        )
        SkeinSwitch(
            checked = checked,
            enabled = enabled,
            onCheckedChange = onCheckedChange,
        )
    }
}

@Composable
private fun ThemePreviewTile(
    themeId: SkeinThemeId,
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val previewPalette = skeinColorsFor(themeId)
    val interactionSource = remember { MutableInteractionSource() }

    val borderColor by animateColorAsState(
        targetValue = if (selected) colors.activeControlTint else tokens.hairlineBorder,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "theme-tile-ring",
    )
    val labelColor by animateColorAsState(
        targetValue = if (selected) colors.activeControlTint else colors.text,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "theme-tile-label",
    )
    val cardFill by animateColorAsState(
        targetValue = if (selected) {
            tokens.insetSidebarSelectedBg
        } else {
            colors.surfaceInset
        },
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "theme-tile-bg",
    )

    Surface(
        onClick = onClick,
        interactionSource = interactionSource,
        modifier = modifier
            .defaultMinSize(minHeight = 92.dp)
            .skeinPressScale(interactionSource, pressedScale = 0.98f),
        shape = RoundedCornerShape(12.dp),
        color = cardFill,
        border = BorderStroke(if (selected) 1.5.dp else 0.5.dp, borderColor),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(9.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(8.dp))
                    .background(previewPalette.background)
                    .padding(7.dp),
                verticalArrangement = Arrangement.spacedBy(5.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .weight(1f)
                            .height(10.dp)
                            .clip(RoundedCornerShape(4.dp))
                            .background(previewPalette.surface),
                    )
                    Box(
                        modifier = Modifier
                            .size(width = 22.dp, height = 10.dp)
                            .clip(RoundedCornerShape(4.dp))
                            .background(previewPalette.tokens.primaryBtnBg),
                    )
                }
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(6.dp))
                        .background(previewPalette.surface)
                        .padding(horizontal = 6.dp, vertical = 5.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .size(7.dp)
                            .clip(CircleShape)
                            .background(previewPalette.badgeSuccess),
                    )
                    Box(
                        modifier = Modifier
                            .weight(1f)
                            .height(4.dp)
                            .clip(CircleShape)
                            .background(previewPalette.text.copy(alpha = 0.7f)),
                    )
                    Box(
                        modifier = Modifier
                            .width(14.dp)
                            .height(4.dp)
                            .clip(CircleShape)
                            .background(previewPalette.textMuted.copy(alpha = 0.55f)),
                    )
                }
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = label,
                    color = labelColor,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                if (selected) {
                    Icon(
                        imageVector = Icons.Outlined.CheckCircle,
                        contentDescription = null,
                        tint = colors.activeControlTint,
                        modifier = Modifier.size(16.dp),
                    )
                }
            }
        }
    }
}

@Composable
private fun SettingsKeyValueRow(
    label: String,
    value: String,
    valueColor: Color,
) {
    val colors = SkeinTheme.colors
    Row(
        modifier = Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(Space2),
    ) {
        Text(
            text = label,
            color = colors.textMuted,
            style = MaterialTheme.typography.bodySmall,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        Text(
            text = value,
            color = valueColor,
            style = SkeinTypographyTokens.monoMedium,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            textAlign = TextAlign.End,
            modifier = Modifier.weight(1f),
        )
    }
}

private data class AttentionToggleSpec(
    val titleKey: String,
    val descKey: String,
    val checked: Boolean,
    val onChange: (Boolean) -> Unit,
)
