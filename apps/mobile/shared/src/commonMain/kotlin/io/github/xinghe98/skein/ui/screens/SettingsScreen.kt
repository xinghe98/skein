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
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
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
import androidx.compose.material.icons.outlined.Refresh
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
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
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
import io.github.xinghe98.skein.platform.rememberPlatformClipboard
import io.github.xinghe98.skein.platform.rememberPlatformLiveUpdatesController
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import io.github.xinghe98.skein.protocol.normalizeSha256Hex
import io.github.xinghe98.skein.state.AppLanguage
import io.github.xinghe98.skein.state.ApprovalPolicyMode
import io.github.xinghe98.skein.state.DiffOrderMode
import io.github.xinghe98.skein.state.MainTab
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.BrandLogo
import io.github.xinghe98.skein.ui.components.SkeinActionPill
import io.github.xinghe98.skein.ui.components.SkeinCompactSurface
import io.github.xinghe98.skein.ui.components.SkeinFloatingChromeBottomPadding
import io.github.xinghe98.skein.ui.components.SkeinIconTile
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinProjectTile
import io.github.xinghe98.skein.ui.components.SkeinScreenHeader
import io.github.xinghe98.skein.ui.components.SkeinSectionHeader
import io.github.xinghe98.skein.ui.components.SkeinSegmentedGroup
import io.github.xinghe98.skein.ui.components.SkeinSegmentedRow
import io.github.xinghe98.skein.ui.components.SkeinSlidingPillBar
import io.github.xinghe98.skein.ui.components.SkeinStatusBarScrim
import io.github.xinghe98.skein.ui.components.SkeinSwitch
import io.github.xinghe98.skein.ui.components.SkeinTonalCircleButton
import io.github.xinghe98.skein.ui.components.harnessShortName
import io.github.xinghe98.skein.ui.components.resolveHarnessBrand
import io.github.xinghe98.skein.ui.components.skeinDisabledGrayscale
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.skeinColorsFor
import io.github.xinghe98.skein.ui.theme.skeinPressScale
import kotlinx.coroutines.delay
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import org.jetbrains.compose.ui.tooling.preview.Preview

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun SettingsScreen(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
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
    val topInset = WindowInsets.statusBars.asPaddingValues().calculateTopPadding()
    val bottomInset = WindowInsets.navigationBars.asPaddingValues().calculateBottomPadding()

    val hostNames = remember(uiState.hosts) {
        uiState.hosts.associate { it.host.id to it.host.name.ifBlank { it.host.id } }
    }
    val liveHostCount = remember(uiState.hosts) {
        uiState.hosts.count { it.isLive || (it.host.connected && !it.isConnectingOrSyncing) }
    }
    val targetPeerHostId = uiState.settingsPeerTargetHost?.host?.id.orEmpty()
    val isPeerPolicyLocked = uiState.isSettingsPeerPolicyLocked
    val isAddProjectLocked = uiState.isSettingsAddProjectLocked
    val currentPeerPolicy = uiState.effectivePeerPolicy(targetPeerHostId, "")
    val isPeerPolicyOff = currentPeerPolicy.policy == ProtocolConstants.PEER_POLICY_OFF
    val detectedHarnesses = remember(uiState.hosts) {
        uiState.hosts
            .flatMap { it.harnesses }
            .filter { it.available }
            .map { it.kind }
            .distinct()
    }

    Box(
        modifier = modifier
            .fillMaxSize()
            .background(colors.surfaceInset),
    ) {
        LazyColumn(
            state = listState,
            modifier = Modifier.fillMaxSize(),
            contentPadding = PaddingValues(
                top = topInset + 8.dp,
                bottom = SkeinFloatingChromeBottomPadding + bottomInset,
            ),
        ) {
            item(key = "settings-header") {
                SkeinScreenHeader(title = skeinString(SkeinStr.settings_title))
            }

            // Compact iOS Settings summary card
            item(key = "settings-hero") {
                val activeThemeLabel = themeDisplayName(uiState.theme)
                val hostRatio = "$liveHostCount/${uiState.hosts.size}"
                val dotColor by animateColorAsState(
                    targetValue = when {
                        liveHostCount > 0 -> colors.badgeSuccess
                        uiState.connectingHosts.isNotEmpty() -> tokens.statusApproval
                        else -> colors.textMuted.copy(alpha = 0.45f)
                    },
                    animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
                    label = "settings-hero-dot",
                )

                Surface(
                    shape = RoundedCornerShape(12.dp),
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

            // =========================================================================
            // SECTION 1: General (Language, Defaults, Sounds, Approval & Peer Policy)
            // =========================================================================
            item(key = "sec-general-header") {
                SkeinSectionHeader(title = skeinString(SkeinStr.settings_section_general))
            }
            item(key = "sec-general-group") {
                val languageOptions = listOf(
                    AppLanguage.AUTO to skeinString(SkeinStr.settings_language_auto),
                    AppLanguage.EN_US to skeinString(SkeinStr.settings_language_en),
                    AppLanguage.ZH_CN to skeinString(SkeinStr.settings_language_zh),
                )
                val accessOptions = listOf(
                    ProtocolConstants.ACCESS_ASK to skeinString(SkeinStr.access_mode_ask),
                    ProtocolConstants.ACCESS_AUTO_EDIT to skeinString(SkeinStr.access_mode_auto_edit),
                    ProtocolConstants.ACCESS_FULL_AUTO to skeinString(SkeinStr.access_mode_full_auto),
                )
                val approvalOptions = listOf(
                    ApprovalPolicyMode.BOUNDARY to skeinString(SkeinStr.settings_approval_policy_boundary),
                    ApprovalPolicyMode.ASK_ALL to skeinString(SkeinStr.settings_approval_policy_ask_all),
                )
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

                SkeinSegmentedGroup(count = 10) { idx, shape ->
                    when (idx) {
                        // 1A. Language (Sliding Pill Bar)
                        0 -> SkeinSegmentedRow(shape = shape) {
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

                        // 1B. Default Harness (5 tactile pills)
                        1 -> SkeinSegmentedRow(shape = shape) {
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
                                FlowRow(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    verticalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    listOf(
                                        ProtocolConstants.HARNESS_CODEX to SkeinStr.harness_codex,
                                        ProtocolConstants.HARNESS_OMP to SkeinStr.harness_omp,
                                        ProtocolConstants.HARNESS_OPENCODE to SkeinStr.harness_opencode,
                                        ProtocolConstants.HARNESS_AGY to SkeinStr.harness_agy,
                                        ProtocolConstants.HARNESS_DROID to SkeinStr.harness_droid,
                                    ).forEach { (kind, labelKey) ->
                                        SkeinActionPill(
                                            label = skeinString(labelKey),
                                            selected = uiState.defaultHarness == kind,
                                            onClick = { actions.onSetDefaultHarness(kind) },
                                            leadingContent = {
                                                BrandLogo(
                                                    brand = resolveHarnessBrand(kind),
                                                    size = 13.dp,
                                                )
                                            },
                                        )
                                    }
                                }
                            }
                        }

                        // 1C. Default Access Mode (Sliding Pill Bar)
                        2 -> SkeinSegmentedRow(shape = shape) {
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

                        // 1D. Notification Sounds (Master + Animated Cue Sub-rows)
                        3 -> SkeinSegmentedRow(shape = shape) {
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

                        // 1E. System Notifications (Master + Event Toggles + Remote Offline Push)
                        4 -> {
                            val liveStatus = liveUpdatesController.status
                            val notifPrefs = uiState.notificationPrefs
                            val liveHosts = uiState.hosts.filter {
                                it.isLive || (it.host.connected && !it.isConnectingOrSyncing)
                            }
                            val livePushStatuses = liveHosts.mapNotNull { uiState.pushStatusByHost[it.host.id] }
                            val anyPushSupported = livePushStatuses.any { it.pushSupported }
                            val anyRegistered = livePushStatuses.any { it.registeredDevices > 0 }
                            val anyExplicitlyUnsupported = livePushStatuses.isNotEmpty() &&
                                livePushStatuses.none { it.pushSupported }
                            val unsupportedReason = livePushStatuses
                                .firstOrNull { it.unsupportedReason.isNotBlank() }
                                ?.unsupportedReason
                                .orEmpty()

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
                                                val pushDotColor = when {
                                                    liveHosts.isEmpty() -> colors.textMuted
                                                    anyExplicitlyUnsupported -> tokens.statusApproval
                                                    !uiState.pushTokens.hasAnyToken && !anyRegistered -> tokens.statusApproval
                                                    anyPushSupported || anyRegistered -> colors.badgeSuccess
                                                    else -> tokens.statusApproval
                                                }
                                                val pushStatusLabel = when {
                                                    liveHosts.isEmpty() ->
                                                        skeinString(SkeinStr.settings_notif_push_status_offline)
                                                    anyExplicitlyUnsupported ->
                                                        skeinString(SkeinStr.settings_notif_push_status_unsupported)
                                                    !uiState.pushTokens.hasAnyToken && !anyRegistered ->
                                                        skeinString(SkeinStr.settings_notif_push_status_waiting_token)
                                                    anyPushSupported || anyRegistered ->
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
                                                if (anyExplicitlyUnsupported && unsupportedReason.isNotBlank()) {
                                                    Text(
                                                        text = unsupportedReason,
                                                        style = MaterialTheme.typography.bodySmall,
                                                        color = colors.textMuted,
                                                        modifier = Modifier.padding(bottom = 4.dp),
                                                    )
                                                }
                                            }
                                        }
                                    }
                                }
                            }
                        }

                        // 1F. Agent Live Updates / Fluid Cloud
                        5 -> {
                            val liveStatus = liveUpdatesController.status
                            val needsBatteryOpt = liveStatus.batteryOptimizationSupported &&
                                !liveStatus.ignoringBatteryOptimizations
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
                                        visible = uiState.liveUpdatesEnabled &&
                                            (liveStatus.promotedUpdatesSupported || !liveStatus.notificationsEnabled || needsBatteryOpt),
                                        enter = SkeinMotion.expandEnter(reducedMotion),
                                        exit = SkeinMotion.collapseExit(reducedMotion),
                                    ) {
                                        val statusDotColor = when {
                                            !liveStatus.notificationsEnabled -> tokens.statusFailed
                                            liveStatus.promotedUpdatesSupported && !liveStatus.promotedUpdatesEnabled ->
                                                tokens.statusApproval
                                            else -> colors.badgeSuccess
                                        }
                                        val statusLabel = when {
                                            !liveStatus.notificationsEnabled ->
                                                skeinString(SkeinStr.settings_live_updates_status_notif_off)
                                            liveStatus.promotedUpdatesSupported && !liveStatus.promotedUpdatesEnabled ->
                                                skeinString(SkeinStr.settings_live_updates_status_promo_off)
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

                                            if (needsBatteryOpt) {
                                                Text(
                                                    text = skeinString(SkeinStr.settings_live_updates_battery_opt_desc),
                                                    style = MaterialTheme.typography.bodySmall,
                                                    color = colors.textMuted,
                                                )
                                            }

                                            if (!liveStatus.notificationsEnabled || liveStatus.promotedUpdatesSupported || needsBatteryOpt) {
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

                        // 1G. Approval Policy (Sliding Pill Bar)
                        6 -> SkeinSegmentedRow(shape = shape) {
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

                        // 1H. Peer Collaboration Policy (4-way radio cards with detailed bilingual descriptions)
                        7 -> {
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

                        // 1I. Sibling Context Updates Toggle
                        8 -> {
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

                        // 1J. Conflict Auto-Steer Toggle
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

            // =========================================================================
            // SECTION 2: Appearance (6 Themes 3×2 Grid, Inset Cards, Views, Diff Order)
            // =========================================================================
            item(key = "sec-appearance-header") {
                SkeinSectionHeader(title = skeinString(SkeinStr.settings_section_appearance))
            }
            item(key = "sec-appearance-group") {
                val sortOptions = listOf(
                    SessionSortOrder.UPDATED to settingsSortOrderLabel(SessionSortOrder.UPDATED),
                    SessionSortOrder.CREATED to settingsSortOrderLabel(SessionSortOrder.CREATED),
                )
                val diffOrderOptions = listOf(
                    DiffOrderMode.SMART to skeinString(SkeinStr.diff_order_smart),
                    DiffOrderMode.ALPHA to skeinString(SkeinStr.diff_order_alpha),
                )

                SkeinSegmentedGroup(count = 5) { idx, shape ->
                    when (idx) {
                        // 2A. 6 Built-in Themes 3×2 Swatch Grid
                        0 -> SkeinSegmentedRow(shape = shape) {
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

                        // 2B. Inset Cards
                        1 -> SkeinSegmentedRow(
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

                        // 2C. Default Sidebar Classification (6-mode action pill FlowRow)
                        2 -> SkeinSegmentedRow(shape = shape) {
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
                                    SessionGroupMode.entries.forEach { mode ->
                                        SkeinActionPill(
                                            label = settingsGroupModeLabel(mode),
                                            selected = uiState.groupMode == mode,
                                            onClick = { actions.onSetGroupMode(mode) },
                                        )
                                    }
                                }
                            }
                        }

                        // 2D. Default Sidebar Sort Order (Sliding Pill Bar)
                        3 -> SkeinSegmentedRow(shape = shape) {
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

                        // 2E. Diff Ordering (Sliding Pill Bar)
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

            // =========================================================================
            // SECTION 3: Projects
            // =========================================================================
            item(key = "sec-projects-header") {
                SkeinSectionHeader(
                    title = skeinString(SkeinStr.settings_section_projects),
                    count = uiState.projects.size,
                )
            }
            item(key = "sec-projects-group") {
                val projects = uiState.projects
                val rowCount = projects.size.coerceAtLeast(1) + 1
                SkeinSegmentedGroup(count = rowCount) { idx, shape ->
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
                            val isProjHostConnecting = uiState.isHostConnecting(proj.hostId)
                            SkeinSegmentedRow(shape = shape) {
                                Column(
                                    modifier = Modifier.skeinDisabledGrayscale(
                                        disabled = isProjHostConnecting,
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
                                            enabled = !isProjHostConnecting,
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
                                            enabled = !isProjHostConnecting,
                                            onClick = {
                                                actions.onStartDraftSession(proj.hostId, proj.id, "")
                                                actions.onSelectTab(MainTab.SESSIONS)
                                            },
                                            modifier = Modifier.weight(1f),
                                        )
                                        SettingsActionPill(
                                            label = skeinString(SkeinStr.settings_memories_btn),
                                            containerColor = tokens.secondaryBtnBg,
                                            contentColor = colors.text,
                                            enabled = !isProjHostConnecting,
                                            onClick = {
                                                actions.onLoadProjectMemories(proj.hostId, proj.id)
                                                memoriesModalProject = proj
                                            },
                                            modifier = Modifier.weight(1f),
                                        )
                                        SettingsActionPill(
                                            label = skeinString(SkeinStr.common_open),
                                            containerColor = tokens.secondaryBtnBg,
                                            contentColor = colors.text,
                                            enabled = !isProjHostConnecting,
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

            // =========================================================================
            // SECTION 3B: Office Toolchain Readiness per Host
            // =========================================================================
            item(key = "sec-office-toolchain-header") {
                SkeinSectionHeader(title = skeinString(SkeinStr.settings_office_toolchain_section))
            }
            item(key = "sec-office-toolchain-group") {
                val connectedHosts = uiState.hosts.filter { it.isLive || (it.host.connected && !it.isConnectingOrSyncing) }
                val toolchainRowCount = connectedHosts.size.coerceAtLeast(1)
                SkeinSegmentedGroup(count = toolchainRowCount) { idx, shape ->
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

            // =========================================================================
            // SECTION 4: Hosts & Security (Quick Actions + Demo Preview Controls)
            // =========================================================================
            item(key = "sec-hosts-header") {
                SkeinSectionHeader(title = skeinString(SkeinStr.hosts_title))
            }
            item(key = "sec-hosts-group") {
                val hostsGroupCount = if (uiState.demoMode) 4 else 3
                SkeinSegmentedGroup(count = hostsGroupCount) { idx, shape ->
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

                        1 -> SkeinSegmentedRow(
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

                        2 -> SkeinSegmentedRow(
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

            // =========================================================================
            // SECTION 5: About & Diagnostics (Redacted JSON Clipboard Copy)
            // =========================================================================
            item(key = "sec-about-header") {
                SkeinSectionHeader(title = skeinString(SkeinStr.settings_section_about))
            }
            item(key = "sec-about-group") {
                SkeinSegmentedGroup(count = 4) { idx, shape ->
                    when (idx) {
                        0 -> SkeinSegmentedRow(shape = shape) {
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

                        1 -> SkeinSegmentedRow(shape = shape) {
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

                        2 -> SkeinSegmentedRow(shape = shape) {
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
                                    FlowRow(
                                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                                        verticalArrangement = Arrangement.spacedBy(6.dp),
                                    ) {
                                        detectedHarnesses.forEach { kind ->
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
                                                        brand = resolveHarnessBrand(kind),
                                                        size = 13.dp,
                                                    )
                                                    Text(
                                                        text = harnessShortName(kind),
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

                        else -> SkeinSegmentedRow(
                            shape = shape,
                            onClick = {
                                val json = buildRedactedDiagnosticsJson(uiState)
                                clipboard.copyText("skein-diagnostics", json)
                                diagnosticsCopied = true
                            },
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
                    }
                }
            }
        }

        SkeinStatusBarScrim(scrolled = scrolled, color = colors.surfaceInset)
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
}

@Composable
private fun settingsGroupModeLabel(mode: SessionGroupMode): String = when (mode) {
    SessionGroupMode.PROJECTS -> skeinString(SkeinStr.sidebar_view_projects)
    SessionGroupMode.ATTENTION -> skeinString(SkeinStr.sidebar_view_attention)
    SessionGroupMode.STATUS -> skeinString(SkeinStr.sidebar_view_status)
    SessionGroupMode.HOST -> skeinString(SkeinStr.sidebar_view_host)
    SessionGroupMode.HARNESS -> skeinString(SkeinStr.sidebar_view_harness)
    SessionGroupMode.RECENT -> skeinString(SkeinStr.sidebar_view_recent)
}

@Composable
private fun settingsSortOrderLabel(order: SessionSortOrder): String = when (order) {
    SessionSortOrder.UPDATED -> skeinString(SkeinStr.sidebar_sort_updated)
    SessionSortOrder.CREATED -> skeinString(SkeinStr.sidebar_sort_created)
}

@Composable
private fun themeDisplayName(themeId: SkeinThemeId): String =
    when (themeId) {
        SkeinThemeId.SKEIN_DARK -> skeinString(SkeinStr.settings_theme_skein_dark)
        SkeinThemeId.SKEIN_LIGHT -> skeinString(SkeinStr.settings_theme_skein_light)
        SkeinThemeId.DUSK_DARK -> skeinString(SkeinStr.settings_theme_dusk_dark)
        SkeinThemeId.DUSK_LIGHT -> skeinString(SkeinStr.settings_theme_dusk_light)
        SkeinThemeId.EVERFOREST -> skeinString(SkeinStr.settings_theme_everforest)
        SkeinThemeId.GRUVBOX -> skeinString(SkeinStr.settings_theme_gruvbox)
    }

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
            // Live miniature theme preview canvas using actual skeinColorsFor(themeId) tokens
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

private fun buildRedactedDiagnosticsJson(uiState: SkeinUiState): String {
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

@Preview
@Composable
private fun SettingsScreenPreview() {
    SkeinThemeProvider(themeId = SkeinThemeId.DUSK_DARK) {
        SettingsScreen(
            uiState = SkeinUiState(
                language = AppLanguage.AUTO,
                theme = SkeinThemeId.DUSK_DARK,
                demoMode = true,
                schemaVersion = "v1",
            ),
            actions = SkeinUiActions(),
        )
    }
}
