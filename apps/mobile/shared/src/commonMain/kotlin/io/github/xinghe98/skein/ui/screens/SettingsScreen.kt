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
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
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
import androidx.compose.material.icons.outlined.Palette
import androidx.compose.material.icons.outlined.QrCodeScanner
import androidx.compose.material.icons.outlined.Shield
import androidx.compose.material.icons.outlined.SwapHoriz
import androidx.compose.material.icons.outlined.SwapVert
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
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
import io.github.xinghe98.skein.audio.SkeinSoundCue
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.PlatformBuildInfo
import io.github.xinghe98.skein.platform.rememberPlatformClipboard
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import io.github.xinghe98.skein.state.AppLanguage
import io.github.xinghe98.skein.state.ApprovalPolicyMode
import io.github.xinghe98.skein.state.DiffOrderMode
import io.github.xinghe98.skein.state.MainTab
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.BrandLogo
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.ZeronFloatingChromeBottomPadding
import io.github.xinghe98.skein.ui.components.ZeronIconTile
import io.github.xinghe98.skein.ui.components.ZeronPill
import io.github.xinghe98.skein.ui.components.ZeronProjectTile
import io.github.xinghe98.skein.ui.components.ZeronScreenHeader
import io.github.xinghe98.skein.ui.components.ZeronSectionHeader
import io.github.xinghe98.skein.ui.components.ZeronSegmentedGroup
import io.github.xinghe98.skein.ui.components.ZeronSegmentedRow
import io.github.xinghe98.skein.ui.components.ZeronSlidingPillBar
import io.github.xinghe98.skein.ui.components.ZeronStatusBarScrim
import io.github.xinghe98.skein.ui.components.ZeronTonalCircleButton
import io.github.xinghe98.skein.ui.components.harnessShortName
import io.github.xinghe98.skein.ui.components.resolveHarnessBrand
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.skeinColorsFor
import io.github.xinghe98.skein.ui.theme.zeronPressScale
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
    val scheme = MaterialTheme.colorScheme
    val reducedMotion = rememberReducedMotion()
    val clipboard = rememberPlatformClipboard()
    var diagnosticsCopied by remember { mutableStateOf(false) }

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

    val hostNames = remember(uiState.hosts) {
        uiState.hosts.associate { it.host.id to it.host.name.ifBlank { it.host.id } }
    }
    val liveHostCount = remember(uiState.hosts) {
        uiState.hosts.count { it.isLive || it.host.connected }
    }
    val targetPeerHostId = remember(uiState.hosts) {
        uiState.hosts.firstOrNull { it.isLive || it.host.connected }?.host?.id
            ?: uiState.hosts.firstOrNull()?.host?.id.orEmpty()
    }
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
            .background(colors.background),
    ) {
        LazyColumn(
            state = listState,
            modifier = Modifier.fillMaxSize(),
            contentPadding = PaddingValues(
                top = topInset + 8.dp,
                bottom = ZeronFloatingChromeBottomPadding,
            ),
        ) {
            item(key = "settings-header") {
                ZeronScreenHeader(title = skeinString(SkeinStr.settings_title))
            }

            // Zeron Hero Status Card
            item(key = "settings-hero") {
                val activeThemeLabel = themeDisplayName(uiState.theme)
                val transportLabel = skeinString(PlatformBuildInfo.transportLabelKey)
                val hostRatio = "$liveHostCount/${uiState.hosts.size}"
                val dotColor by animateColorAsState(
                    targetValue = if (liveHostCount > 0) colors.badgeSuccess else colors.textMuted.copy(alpha = 0.45f),
                    animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
                    label = "settings-hero-dot",
                )

                Surface(
                    shape = RoundedCornerShape(32.dp),
                    color = scheme.primaryContainer,
                    contentColor = scheme.onPrimaryContainer,
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 16.dp, vertical = 8.dp),
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(20.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Box(
                            modifier = Modifier
                                .size(56.dp)
                                .clip(RoundedCornerShape(20.dp))
                                .background(colors.accent),
                            contentAlignment = Alignment.Center,
                        ) {
                            Icon(
                                imageVector = Icons.Outlined.Hub,
                                contentDescription = null,
                                tint = colors.accentText,
                                modifier = Modifier.size(28.dp),
                            )
                        }
                        Spacer(Modifier.width(16.dp))
                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                Text(
                                    text = skeinString(SkeinStr.app_name),
                                    style = MaterialTheme.typography.titleLarge,
                                    color = scheme.onPrimaryContainer,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                                Surface(
                                    shape = CircleShape,
                                    color = scheme.onPrimaryContainer.copy(alpha = 0.12f),
                                ) {
                                    Row(
                                        modifier = Modifier.padding(horizontal = 8.dp, vertical = 2.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(5.dp),
                                    ) {
                                        Box(
                                            modifier = Modifier
                                                .size(7.dp)
                                                .clip(CircleShape)
                                                .background(dotColor),
                                        )
                                        Text(
                                            text = hostRatio,
                                            style = SkeinTypographyTokens.monoSmall,
                                            color = scheme.onPrimaryContainer,
                                        )
                                    }
                                }
                            }
                            Text(
                                text = "$transportLabel · $activeThemeLabel",
                                style = MaterialTheme.typography.bodyMedium,
                                color = scheme.onPrimaryContainer.copy(alpha = 0.80f),
                                maxLines = 2,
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
                ZeronSectionHeader(title = skeinString(SkeinStr.settings_section_general))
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

                ZeronSegmentedGroup(count = 7) { idx, shape ->
                    when (idx) {
                        // 1A. Language (Sliding Pill Bar)
                        0 -> ZeronSegmentedRow(shape = shape) {
                            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                                ) {
                                    ZeronIconTile(
                                        icon = Icons.Outlined.Language,
                                        tint = colors.accent,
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
                                ZeronSlidingPillBar(
                                    labels = languageOptions.map { it.second.substringBefore(" (") },
                                    selectedIndex = languageOptions.indexOfFirst { it.first == uiState.language }.coerceAtLeast(0),
                                    onSelect = { chosen ->
                                        actions.onSelectLanguage(languageOptions[chosen].first)
                                    },
                                )
                            }
                        }

                        // 1B. Default Harness (4 tactile pills)
                        1 -> ZeronSegmentedRow(shape = shape) {
                            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                                ) {
                                    ZeronIconTile(
                                        icon = Icons.Outlined.Build,
                                        tint = colors.accent,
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
                                    ).forEach { (kind, labelKey) ->
                                        ZeronPill(
                                            label = skeinString(labelKey),
                                            selected = uiState.defaultHarness == kind,
                                            onClick = { actions.onSetDefaultHarness(kind) },
                                            leadingContent = {
                                                BrandLogo(
                                                    brand = resolveHarnessBrand(kind),
                                                    size = 15.dp,
                                                )
                                            },
                                        )
                                    }
                                }
                            }
                        }

                        // 1C. Default Access Mode (Sliding Pill Bar)
                        2 -> ZeronSegmentedRow(shape = shape) {
                            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                                ) {
                                    ZeronIconTile(
                                        icon = Icons.Outlined.GppGood,
                                        tint = colors.statusInfo,
                                    )
                                    Text(
                                        text = skeinString(SkeinStr.settings_default_access_label),
                                        style = MaterialTheme.typography.titleMedium,
                                        color = colors.text,
                                    )
                                }
                                ZeronSlidingPillBar(
                                    labels = accessOptions.map { it.second },
                                    selectedIndex = accessOptions.indexOfFirst { it.first == uiState.defaultAccessMode }.coerceAtLeast(0),
                                    onSelect = { chosen ->
                                        actions.onSetDefaultAccessMode(accessOptions[chosen].first)
                                    },
                                )
                            }
                        }

                        // 1D. Notification Sounds (Master + Animated Cue Sub-rows)
                        3 -> ZeronSegmentedRow(shape = shape) {
                            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                                ) {
                                    ZeronIconTile(
                                        icon = Icons.AutoMirrored.Outlined.VolumeUp,
                                        tint = colors.accent,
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
                                    Switch(
                                        checked = uiState.soundPrefs.enabled,
                                        onCheckedChange = { checked ->
                                            actions.onSetSoundPrefs(uiState.soundPrefs.copy(enabled = checked))
                                        },
                                        colors = zeronSwitchColors(),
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
                                            .clip(RoundedCornerShape(16.dp))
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

                        // 1E. Approval Policy (Sliding Pill Bar)
                        4 -> ZeronSegmentedRow(shape = shape) {
                            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                                Row(
                                    verticalAlignment = Alignment.Top,
                                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                                ) {
                                    ZeronIconTile(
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
                                ZeronSlidingPillBar(
                                    labels = approvalOptions.map { it.second },
                                    selectedIndex = approvalOptions.indexOfFirst { it.first == uiState.approvalPolicy }.coerceAtLeast(0),
                                    onSelect = { chosen ->
                                        actions.onSetApprovalPolicy(approvalOptions[chosen].first)
                                    },
                                )
                            }
                        }

                        // 1F. Peer Collaboration Policy (4-way Zeron radio cards with detailed bilingual descriptions)
                        5 -> ZeronSegmentedRow(shape = shape) {
                            Column(
                                modifier = Modifier.alpha(if (targetPeerHostId.isNotBlank()) 1f else 0.5f),
                                verticalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                Row(
                                    verticalAlignment = Alignment.Top,
                                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                                ) {
                                    ZeronIconTile(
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
                                                colors.accent.copy(alpha = 0.14f)
                                            } else {
                                                MaterialTheme.colorScheme.surfaceContainerHigh
                                            },
                                            animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
                                            label = "peer-policy-card-bg",
                                        )
                                        Surface(
                                            onClick = {
                                                if (targetPeerHostId.isNotBlank()) {
                                                    actions.onUpdatePeerPolicy(
                                                        targetPeerHostId,
                                                        "",
                                                        currentPeerPolicy.copy(policy = policyValue),
                                                    )
                                                }
                                            },
                                            enabled = targetPeerHostId.isNotBlank(),
                                            interactionSource = radioInteraction,
                                            shape = RoundedCornerShape(16.dp),
                                            color = radioBg,
                                            border = if (isSelected) {
                                                BorderStroke(1.dp, colors.accent.copy(alpha = 0.65f))
                                            } else {
                                                null
                                            },
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .defaultMinSize(minHeight = 48.dp)
                                                .zeronPressScale(radioInteraction, pressedScale = 0.985f),
                                        ) {
                                            Row(
                                                modifier = Modifier
                                                    .fillMaxWidth()
                                                    .padding(horizontal = 14.dp, vertical = 12.dp),
                                                verticalAlignment = Alignment.CenterVertically,
                                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                                            ) {
                                                Column(
                                                    modifier = Modifier.weight(1f),
                                                    verticalArrangement = Arrangement.spacedBy(3.dp),
                                                ) {
                                                    Text(
                                                        text = labelText,
                                                        color = if (isSelected) colors.accent else colors.text,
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
                                                        tint = colors.accent,
                                                        modifier = Modifier.size(18.dp),
                                                    )
                                                }
                                            }
                                        }
                                    }
                                }
                            }
                        }

                        // 1G. Sibling Context Updates Toggle
                        else -> {
                            val ambientEnabled = targetPeerHostId.isNotBlank() && !isPeerPolicyOff
                            val ambientChecked = currentPeerPolicy.ambient == ProtocolConstants.PEER_AMBIENT_DELTA
                            ZeronSegmentedRow(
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
                                        .alpha(if (ambientEnabled) 1f else 0.5f),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                                ) {
                                    ZeronIconTile(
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
                                    Switch(
                                        checked = ambientChecked,
                                        enabled = ambientEnabled,
                                        onCheckedChange = { enabled ->
                                            if (targetPeerHostId.isNotBlank()) {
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
                                        colors = zeronSwitchColors(),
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
                ZeronSectionHeader(title = skeinString(SkeinStr.settings_section_appearance))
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

                ZeronSegmentedGroup(count = 5) { idx, shape ->
                    when (idx) {
                        // 2A. 6 Built-in Themes 3×2 Swatch Grid
                        0 -> ZeronSegmentedRow(shape = shape) {
                            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                                ) {
                                    ZeronIconTile(
                                        icon = Icons.Outlined.Palette,
                                        tint = colors.accent,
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
                                            themeId = SkeinThemeId.ZERON_DARK,
                                            label = skeinString(SkeinStr.settings_theme_zeron_dark),
                                            selected = uiState.theme == SkeinThemeId.ZERON_DARK,
                                            onClick = { actions.onSelectTheme(SkeinThemeId.ZERON_DARK) },
                                            modifier = Modifier.weight(1f),
                                        )
                                        ThemePreviewTile(
                                            themeId = SkeinThemeId.ZERON_LIGHT,
                                            label = skeinString(SkeinStr.settings_theme_zeron_light),
                                            selected = uiState.theme == SkeinThemeId.ZERON_LIGHT,
                                            onClick = { actions.onSelectTheme(SkeinThemeId.ZERON_LIGHT) },
                                            modifier = Modifier.weight(1f),
                                        )
                                    }
                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                                    ) {
                                        ThemePreviewTile(
                                            themeId = SkeinThemeId.T3_DARK,
                                            label = skeinString(SkeinStr.settings_theme_t3_dark),
                                            selected = uiState.theme == SkeinThemeId.T3_DARK,
                                            onClick = { actions.onSelectTheme(SkeinThemeId.T3_DARK) },
                                            modifier = Modifier.weight(1f),
                                        )
                                        ThemePreviewTile(
                                            themeId = SkeinThemeId.T3_LIGHT,
                                            label = skeinString(SkeinStr.settings_theme_t3_light),
                                            selected = uiState.theme == SkeinThemeId.T3_LIGHT,
                                            onClick = { actions.onSelectTheme(SkeinThemeId.T3_LIGHT) },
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
                        1 -> ZeronSegmentedRow(
                            shape = shape,
                            onClick = { actions.onSetInsetCards(!uiState.insetCards) },
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                ZeronIconTile(
                                    icon = Icons.AutoMirrored.Outlined.ViewSidebar,
                                    tint = colors.accent,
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
                                Switch(
                                    checked = uiState.insetCards,
                                    onCheckedChange = actions.onSetInsetCards,
                                    colors = zeronSwitchColors(),
                                )
                            }
                        }

                        // 2C. Default Sidebar Classification (6-mode ZeronPill FlowRow)
                        2 -> ZeronSegmentedRow(shape = shape) {
                            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                                Row(
                                    verticalAlignment = Alignment.Top,
                                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                                ) {
                                    ZeronIconTile(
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
                                        ZeronPill(
                                            label = settingsGroupModeLabel(mode),
                                            selected = uiState.groupMode == mode,
                                            onClick = { actions.onSetGroupMode(mode) },
                                        )
                                    }
                                }
                            }
                        }

                        // 2D. Default Sidebar Sort Order (Sliding Pill Bar)
                        3 -> ZeronSegmentedRow(shape = shape) {
                            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                                Row(
                                    verticalAlignment = Alignment.Top,
                                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                                ) {
                                    ZeronIconTile(
                                        icon = Icons.Outlined.SwapVert,
                                        tint = colors.accent,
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
                                ZeronSlidingPillBar(
                                    labels = sortOptions.map { it.second },
                                    selectedIndex = sortOptions.indexOfFirst { it.first == uiState.sortOrder }.coerceAtLeast(0),
                                    onSelect = { chosen ->
                                        actions.onSetSortOrder(sortOptions[chosen].first)
                                    },
                                )
                            }
                        }

                        // 2E. Diff Ordering (Sliding Pill Bar)
                        else -> ZeronSegmentedRow(shape = shape) {
                            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                                Row(
                                    verticalAlignment = Alignment.Top,
                                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                                ) {
                                    ZeronIconTile(
                                        icon = Icons.Outlined.AccountTree,
                                        tint = colors.accent,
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
                                ZeronSlidingPillBar(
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
                ZeronSectionHeader(
                    title = skeinString(SkeinStr.settings_section_projects),
                    count = uiState.projects.size,
                )
            }
            item(key = "sec-projects-group") {
                val projects = uiState.projects
                val rowCount = projects.size.coerceAtLeast(1) + 1
                ZeronSegmentedGroup(count = rowCount) { idx, shape ->
                    when {
                        projects.isEmpty() && idx == 0 -> ZeronSegmentedRow(shape = shape) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                ZeronIconTile(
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

                        idx == rowCount - 1 -> ZeronSegmentedRow(
                            shape = shape,
                            onClick = actions.onOpenProjectModal,
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                ZeronIconTile(
                                    icon = Icons.Outlined.CreateNewFolder,
                                    tint = colors.accent,
                                )
                                Text(
                                    text = skeinString(SkeinStr.settings_projects_add_btn),
                                    style = MaterialTheme.typography.titleMedium,
                                    color = colors.accent,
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
                            ZeronSegmentedRow(shape = shape) {
                                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                                    ) {
                                        ZeronProjectTile(
                                            name = proj.name.ifBlank { proj.id },
                                            size = 40.dp,
                                        )
                                        Column(
                                            modifier = Modifier.weight(1f),
                                            verticalArrangement = Arrangement.spacedBy(2.dp),
                                        ) {
                                            Text(
                                                text = proj.name.ifBlank { proj.id },
                                                style = MaterialTheme.typography.titleMedium,
                                                color = colors.text,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                            val meta = listOf(
                                                hostNames[proj.hostId] ?: proj.hostId,
                                                proj.defaultBranch.ifBlank { "main" },
                                            ).filter { it.isNotBlank() }.joinToString(" · ")
                                            Text(
                                                text = meta,
                                                style = SkeinTypographyTokens.monoSmall,
                                                color = tokens.mutedFileText,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                        }
                                        ZeronTonalCircleButton(
                                            icon = Icons.Outlined.DeleteOutline,
                                            contentDescription = skeinString(SkeinStr.project_remove_action),
                                            onClick = { actions.onRemoveProject(proj.hostId, proj.id) },
                                            size = 38.dp,
                                            iconSize = 18.dp,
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
                                            containerColor = scheme.secondaryContainer,
                                            contentColor = colors.accent,
                                            onClick = {
                                                actions.onStartDraftSession(proj.hostId, proj.id, "")
                                                actions.onSelectTab(MainTab.SESSIONS)
                                            },
                                            modifier = Modifier.weight(1f),
                                        )
                                        SettingsActionPill(
                                            label = skeinString(SkeinStr.common_open),
                                            containerColor = scheme.surfaceContainerHigh,
                                            contentColor = colors.text,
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
            // SECTION 4: Hosts & Security (Quick Actions + Demo Preview Controls)
            // =========================================================================
            item(key = "sec-hosts-header") {
                ZeronSectionHeader(title = skeinString(SkeinStr.hosts_title))
            }
            item(key = "sec-hosts-group") {
                val hostsGroupCount = if (uiState.demoMode) 4 else 3
                ZeronSegmentedGroup(count = hostsGroupCount) { idx, shape ->
                    when (idx) {
                        0 -> ZeronSegmentedRow(
                            shape = shape,
                            onClick = { actions.onSelectTab(MainTab.HOSTS) },
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                ZeronIconTile(
                                    icon = Icons.Outlined.Dns,
                                    tint = colors.accent,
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

                        1 -> ZeronSegmentedRow(
                            shape = shape,
                            onClick = actions.onOpenPairing,
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                ZeronIconTile(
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

                        2 -> ZeronSegmentedRow(
                            shape = shape,
                            onClick = { actions.onToggleDemoMode(!uiState.demoMode) },
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                ZeronIconTile(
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
                                Switch(
                                    checked = uiState.demoMode,
                                    onCheckedChange = actions.onToggleDemoMode,
                                    colors = zeronSwitchColors(),
                                )
                            }
                        }

                        else -> ZeronSegmentedRow(shape = shape) {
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
                ZeronSectionHeader(title = skeinString(SkeinStr.settings_section_about))
            }
            item(key = "sec-about-group") {
                ZeronSegmentedGroup(count = 3) { idx, shape ->
                    when (idx) {
                        0 -> ZeronSegmentedRow(shape = shape) {
                            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                                ) {
                                    ZeronIconTile(
                                        icon = Icons.Outlined.Info,
                                        tint = colors.accent,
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
                                        .clip(RoundedCornerShape(14.dp))
                                        .background(colors.surfaceInset)
                                        .padding(12.dp),
                                    verticalArrangement = Arrangement.spacedBy(6.dp),
                                ) {
                                    SettingsKeyValueRow(
                                        label = skeinString(SkeinStr.settings_about_app_version),
                                        value = PlatformBuildInfo.versionName,
                                        valueColor = colors.text,
                                    )
                                    SettingsKeyValueRow(
                                        label = skeinString(SkeinStr.settings_protocol_label),
                                        value = uiState.schemaVersion,
                                        valueColor = colors.accent,
                                    )
                                    SettingsKeyValueRow(
                                        label = skeinString(SkeinStr.settings_transport_label),
                                        value = skeinString(PlatformBuildInfo.transportLabelKey),
                                        valueColor = if (PlatformBuildInfo.hasNativeGoCore) tokens.statusDone else colors.textMuted,
                                    )
                                }
                            }
                        }

                        1 -> ZeronSegmentedRow(shape = shape) {
                            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                                ) {
                                    ZeronIconTile(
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
                                                shape = CircleShape,
                                                color = lerp(colors.surfaceInset, colors.accent, 0.14f),
                                                border = BorderStroke(0.5.dp, colors.accent.copy(alpha = 0.45f)),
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
                                                        color = colors.accent,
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

                        else -> ZeronSegmentedRow(
                            shape = shape,
                            onClick = {
                                val json = buildRedactedDiagnosticsJson(uiState)
                                clipboard.copyText("skein-diagnostics", json)
                                diagnosticsCopied = true
                            },
                        ) {
                            val copyTint by animateColorAsState(
                                targetValue = if (diagnosticsCopied) tokens.statusDone else colors.accent,
                                animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
                                label = "diag-copy-tint",
                            )
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                ZeronIconTile(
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

        ZeronStatusBarScrim(scrolled = scrolled)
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
        SkeinThemeId.T3_DARK -> skeinString(SkeinStr.settings_theme_t3_dark)
        SkeinThemeId.T3_LIGHT -> skeinString(SkeinStr.settings_theme_t3_light)
        SkeinThemeId.ZERON_DARK -> skeinString(SkeinStr.settings_theme_zeron_dark)
        SkeinThemeId.ZERON_LIGHT -> skeinString(SkeinStr.settings_theme_zeron_light)
        SkeinThemeId.EVERFOREST -> skeinString(SkeinStr.settings_theme_everforest)
        SkeinThemeId.GRUVBOX -> skeinString(SkeinStr.settings_theme_gruvbox)
    }

@Composable
private fun zeronSwitchColors() = SwitchDefaults.colors(
    checkedThumbColor = SkeinTheme.colors.accentText,
    checkedTrackColor = SkeinTheme.colors.accent,
    uncheckedThumbColor = SkeinTheme.colors.textMuted,
    uncheckedTrackColor = MaterialTheme.colorScheme.surfaceContainerHighest,
    uncheckedBorderColor = Color.Transparent,
)

@Composable
private fun SettingsActionPill(
    label: String,
    containerColor: Color,
    contentColor: Color,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val interactionSource = remember { MutableInteractionSource() }
    Surface(
        onClick = onClick,
        interactionSource = interactionSource,
        shape = CircleShape,
        color = containerColor,
        contentColor = contentColor,
        modifier = modifier
            .defaultMinSize(minHeight = 44.dp)
            .zeronPressScale(interactionSource, pressedScale = 0.96f),
    ) {
        Box(
            modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = label,
                style = MaterialTheme.typography.labelLarge,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                softWrap = false,
                overflow = TextOverflow.Ellipsis,
            )
        }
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
        ZeronTonalCircleButton(
            icon = Icons.AutoMirrored.Outlined.VolumeUp,
            contentDescription = skeinString(SkeinStr.settings_sound_test),
            onClick = onPreview,
            enabled = enabled,
            size = 36.dp,
            iconSize = 16.dp,
            containerColor = MaterialTheme.colorScheme.surfaceContainerHigh,
            contentColor = if (enabled) colors.accent else colors.textMuted,
        )
        Switch(
            checked = checked,
            enabled = enabled,
            onCheckedChange = onCheckedChange,
            colors = zeronSwitchColors(),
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
    val reducedMotion = rememberReducedMotion()
    val previewPalette = skeinColorsFor(themeId)
    val interactionSource = remember { MutableInteractionSource() }

    val borderColor by animateColorAsState(
        targetValue = if (selected) colors.accent else Color.Transparent,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "theme-tile-ring",
    )
    val labelColor by animateColorAsState(
        targetValue = if (selected) colors.accent else colors.text,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "theme-tile-label",
    )
    val cardFill by animateColorAsState(
        targetValue = if (selected) {
            lerp(colors.surfaceInset, colors.accent, 0.12f)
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
            .defaultMinSize(minHeight = 96.dp)
            .zeronPressScale(interactionSource, pressedScale = 0.97f),
        shape = RoundedCornerShape(20.dp),
        color = cardFill,
        border = if (selected) BorderStroke(2.dp, borderColor) else null,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(10.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            // Live miniature theme preview canvas using actual skeinColorsFor(themeId) tokens
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(12.dp))
                    .background(previewPalette.background)
                    .padding(8.dp),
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
                            .clip(CircleShape)
                            .background(previewPalette.surface),
                    )
                    Box(
                        modifier = Modifier
                            .size(width = 22.dp, height = 10.dp)
                            .clip(CircleShape)
                            .background(previewPalette.accent),
                    )
                }
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(8.dp))
                        .background(previewPalette.surface)
                        .padding(horizontal = 6.dp, vertical = 5.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .size(8.dp)
                            .clip(CircleShape)
                            .background(previewPalette.accent),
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
                        tint = colors.accent,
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
        put("schema_version", JsonPrimitive(uiState.schemaVersion))
        put(
            "core_transport",
            JsonPrimitive(if (PlatformBuildInfo.hasNativeGoCore) "gomobile_native" else "kmp_stub"),
        )
        put("theme", JsonPrimitive(uiState.theme.id))
        put("language", JsonPrimitive(uiState.language.tag))
        put("inset_cards", JsonPrimitive(uiState.insetCards))
        put("sidebar_view", JsonPrimitive(uiState.groupMode.wireValue))
        put("sidebar_sort", JsonPrimitive(uiState.sortOrder.wireValue))
        put("diff_order", JsonPrimitive(uiState.diffOrder.id))
        put("approval_policy", JsonPrimitive(uiState.approvalPolicy.id))
        put("default_harness", JsonPrimitive(uiState.defaultHarness))
        put("default_access_mode", JsonPrimitive(uiState.defaultAccessMode))
        put("demo_mode", JsonPrimitive(uiState.demoMode))
        put("host_count", JsonPrimitive(uiState.hosts.size))
        put("live_host_count", JsonPrimitive(uiState.hosts.count { it.isLive || it.host.connected }))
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
    SkeinThemeProvider(themeId = SkeinThemeId.ZERON_DARK) {
        SettingsScreen(
            uiState = SkeinUiState(
                language = AppLanguage.AUTO,
                theme = SkeinThemeId.ZERON_DARK,
                demoMode = true,
                schemaVersion = "v1",
            ),
            actions = SkeinUiActions(),
        )
    }
}
