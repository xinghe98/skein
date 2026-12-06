package io.github.xinghe98.skein.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.VolumeUp
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.DeleteOutline
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.QrCodeScanner
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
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
import androidx.compose.ui.semantics.Role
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
import io.github.xinghe98.skein.ui.components.ProjectIdentityBadge
import io.github.xinghe98.skein.ui.components.SkeinOutlinedCard
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinTopBar
import io.github.xinghe98.skein.ui.components.harnessGlyph
import io.github.xinghe98.skein.ui.components.harnessShortName
import io.github.xinghe98.skein.ui.components.skeinOutlinedButtonColors
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.theme.RadiusLG
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.Space4
import io.github.xinghe98.skein.ui.theme.skeinColorsFor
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
    val clipboard = rememberPlatformClipboard()
    var diagnosticsCopied by remember { mutableStateOf(false) }

    LaunchedEffect(diagnosticsCopied) {
        if (diagnosticsCopied) {
            delay(2000L)
            diagnosticsCopied = false
        }
    }

    val hostNames = remember(uiState.hosts) {
        uiState.hosts.associate { it.host.id to it.host.name.ifBlank { it.host.id } }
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

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(colors.background),
    ) {
        SkeinTopBar(
            title = skeinString(SkeinStr.settings_title),
        )

        Column(
            modifier = Modifier
                .fillMaxSize()
                .verticalScroll(rememberScrollState())
                .padding(Space4),
            verticalArrangement = Arrangement.spacedBy(Space4),
        ) {
            // =========================================================================
            // SECTION 1: General (Language, Defaults, Sounds, Approval & Peer Policy)
            // =========================================================================
            SettingsSectionLabel(skeinString(SkeinStr.settings_section_general))

            // 1A. Language
            SkeinOutlinedCard(
                modifier = Modifier.fillMaxWidth(),
                contentSpacing = 0.dp,
                contentPadding = PaddingValues(0.dp),
            ) {
                Text(
                    text = skeinString(SkeinStr.settings_language_section),
                    color = colors.text,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.SemiBold,
                    modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
                )
                SettingsHairlineDivider()
                SettingsRadioRow(
                    label = skeinString(SkeinStr.settings_language_auto),
                    selected = uiState.language == AppLanguage.AUTO,
                    onClick = { actions.onSelectLanguage(AppLanguage.AUTO) },
                )
                SettingsInsetDivider()
                SettingsRadioRow(
                    label = skeinString(SkeinStr.settings_language_en),
                    selected = uiState.language == AppLanguage.EN_US,
                    onClick = { actions.onSelectLanguage(AppLanguage.EN_US) },
                )
                SettingsInsetDivider()
                SettingsRadioRow(
                    label = skeinString(SkeinStr.settings_language_zh),
                    selected = uiState.language == AppLanguage.ZH_CN,
                    onClick = { actions.onSelectLanguage(AppLanguage.ZH_CN) },
                )
            }

            // 1B. Default Harness (4 options) & Default Access Mode (3 options)
            SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                Text(
                    text = skeinString(SkeinStr.settings_default_harness_label),
                    color = colors.text,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.SemiBold,
                )
                FlowRow(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(Space2),
                    verticalArrangement = Arrangement.spacedBy(Space2),
                ) {
                    listOf(
                        ProtocolConstants.HARNESS_CODEX to SkeinStr.harness_codex,
                        ProtocolConstants.HARNESS_OMP to SkeinStr.harness_omp,
                        ProtocolConstants.HARNESS_OPENCODE to SkeinStr.harness_opencode,
                        ProtocolConstants.HARNESS_AGY to SkeinStr.harness_agy,
                    ).forEach { (kind, labelKey) ->
                        val selected = uiState.defaultHarness == kind
                        SettingsSelectChip(
                            label = "${harnessGlyph(kind)} ${skeinString(labelKey)}",
                            selected = selected,
                            onClick = { actions.onSetDefaultHarness(kind) },
                        )
                    }
                }

                SettingsHairlineDivider()

                Text(
                    text = skeinString(SkeinStr.settings_default_access_label),
                    color = colors.text,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.SemiBold,
                )
                FlowRow(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(Space2),
                    verticalArrangement = Arrangement.spacedBy(Space2),
                ) {
                    listOf(
                        ProtocolConstants.ACCESS_ASK to SkeinStr.access_mode_ask,
                        ProtocolConstants.ACCESS_AUTO_EDIT to SkeinStr.access_mode_auto_edit,
                        ProtocolConstants.ACCESS_FULL_AUTO to SkeinStr.access_mode_full_auto,
                    ).forEach { (mode, labelKey) ->
                        SettingsSelectChip(
                            label = skeinString(labelKey),
                            selected = uiState.defaultAccessMode == mode,
                            onClick = { actions.onSetDefaultAccessMode(mode) },
                        )
                    }
                }
            }

            // 1C. Notification Sounds (Master + Done / Needs Input / Attention + Preview Buttons)
            SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                Text(
                    text = skeinString(SkeinStr.settings_sound_section),
                    color = colors.text,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.SemiBold,
                )
                SettingsToggleRow(
                    title = skeinString(SkeinStr.settings_sound_master),
                    subtitle = skeinString(SkeinStr.settings_sound_master_desc),
                    checked = uiState.soundPrefs.enabled,
                    enabled = true,
                    onCheckedChange = { checked ->
                        actions.onSetSoundPrefs(uiState.soundPrefs.copy(enabled = checked))
                    },
                )
                SettingsHairlineDivider()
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

            // 1D. Approval Policy & Peer Collaboration Policy (4-way radio + Sibling Context Updates)
            SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                Text(
                    text = skeinString(SkeinStr.settings_section_collaboration),
                    color = colors.text,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.SemiBold,
                )

                Text(
                    text = skeinString(SkeinStr.settings_approval_policy_label),
                    color = colors.text,
                    style = MaterialTheme.typography.labelMedium,
                    fontWeight = FontWeight.Medium,
                )
                Text(
                    text = skeinString(SkeinStr.settings_approval_policy_desc),
                    color = colors.textMuted,
                    style = MaterialTheme.typography.bodySmall,
                )
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(Space2),
                ) {
                    SettingsSelectChip(
                        label = skeinString(SkeinStr.settings_approval_policy_boundary),
                        selected = uiState.approvalPolicy == ApprovalPolicyMode.BOUNDARY,
                        onClick = { actions.onSetApprovalPolicy(ApprovalPolicyMode.BOUNDARY) },
                        modifier = Modifier.weight(1f),
                    )
                    SettingsSelectChip(
                        label = skeinString(SkeinStr.settings_approval_policy_ask_all),
                        selected = uiState.approvalPolicy == ApprovalPolicyMode.ASK_ALL,
                        onClick = { actions.onSetApprovalPolicy(ApprovalPolicyMode.ASK_ALL) },
                        modifier = Modifier.weight(1f),
                    )
                }

                SettingsHairlineDivider()

                Text(
                    text = skeinString(SkeinStr.settings_peer_section),
                    color = colors.text,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.SemiBold,
                )
                Text(
                    text = skeinString(SkeinStr.settings_peer_section_hint),
                    color = colors.textMuted,
                    style = MaterialTheme.typography.bodySmall,
                )

                Surface(
                    modifier = Modifier.fillMaxWidth(),
                    shape = RoundedCornerShape(RadiusLG),
                    color = colors.surfaceInset,
                    border = BorderStroke(1.dp, tokens.hairlineBorder),
                ) {
                    Column(modifier = Modifier.fillMaxWidth()) {
                        val peerOptions = listOf(
                            ProtocolConstants.PEER_POLICY_OFF to SkeinStr.settings_peer_policy_off,
                            ProtocolConstants.PEER_POLICY_AMBIENT_READ to SkeinStr.settings_peer_policy_ambient_read,
                            ProtocolConstants.PEER_POLICY_ASK_ON_WAKE to SkeinStr.settings_peer_policy_ask_on_wake,
                            ProtocolConstants.PEER_POLICY_AUTO_COLLABORATE to SkeinStr.settings_peer_policy_auto_collaborate,
                        )
                        peerOptions.forEachIndexed { idx, (policyValue, labelKey) ->
                            if (idx > 0) SettingsInsetDivider()
                            SettingsRadioRow(
                                label = skeinString(labelKey),
                                selected = currentPeerPolicy.policy == policyValue,
                                enabled = targetPeerHostId.isNotBlank(),
                                onClick = {
                                    if (targetPeerHostId.isNotBlank()) {
                                        actions.onUpdatePeerPolicy(
                                            targetPeerHostId,
                                            "",
                                            currentPeerPolicy.copy(policy = policyValue),
                                        )
                                    }
                                },
                            )
                        }
                    }
                }

                SettingsToggleRow(
                    title = skeinString(SkeinStr.settings_peer_ambient_label),
                    subtitle = skeinString(SkeinStr.settings_peer_ambient_desc),
                    checked = currentPeerPolicy.ambient == ProtocolConstants.PEER_AMBIENT_DELTA,
                    enabled = targetPeerHostId.isNotBlank() && !isPeerPolicyOff,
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
                )
            }

            // =========================================================================
            // SECTION 2: Appearance (6 Themes 3×2 Grid, Inset Cards, Diff Order)
            // =========================================================================
            SettingsSectionLabel(skeinString(SkeinStr.settings_section_appearance))

            SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                Text(
                    text = skeinString(SkeinStr.settings_theme_section),
                    color = colors.text,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.SemiBold,
                )
                // Row 1: T3 Dark / T3 Light
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(Space2),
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
                // Row 2: Zeron Dark / Zeron Light
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(Space2),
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
                // Row 3: Everforest / Gruvbox
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(Space2),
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

                SettingsHairlineDivider()

                SettingsToggleRow(
                    title = skeinString(SkeinStr.settings_inset_cards_label),
                    subtitle = skeinString(SkeinStr.settings_inset_cards_desc),
                    checked = uiState.insetCards,
                    enabled = true,
                    onCheckedChange = actions.onSetInsetCards,
                )

                SettingsHairlineDivider()

                Text(
                    text = skeinString(SkeinStr.settings_sidebar_view_label),
                    color = colors.text,
                    style = MaterialTheme.typography.labelMedium,
                    fontWeight = FontWeight.Medium,
                )
                Text(
                    text = skeinString(SkeinStr.settings_sidebar_view_desc),
                    color = colors.textMuted,
                    style = MaterialTheme.typography.bodySmall,
                )
                FlowRow(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(Space2),
                    verticalArrangement = Arrangement.spacedBy(Space2),
                ) {
                    listOf(
                        SessionGroupMode.PROJECTS to SkeinStr.sidebar_view_projects,
                        SessionGroupMode.ATTENTION to SkeinStr.sidebar_view_attention,
                        SessionGroupMode.STATUS to SkeinStr.sidebar_view_status,
                        SessionGroupMode.HOST to SkeinStr.sidebar_view_host,
                        SessionGroupMode.HARNESS to SkeinStr.sidebar_view_harness,
                        SessionGroupMode.RECENT to SkeinStr.sidebar_view_recent,
                    ).forEach { (mode, labelKey) ->
                        SettingsSelectChip(
                            label = skeinString(labelKey),
                            selected = uiState.groupMode == mode,
                            onClick = { actions.onSetGroupMode(mode) },
                        )
                    }
                }

                SettingsHairlineDivider()

                Text(
                    text = skeinString(SkeinStr.settings_sidebar_sort_label),
                    color = colors.text,
                    style = MaterialTheme.typography.labelMedium,
                    fontWeight = FontWeight.Medium,
                )
                Text(
                    text = skeinString(SkeinStr.settings_sidebar_sort_desc),
                    color = colors.textMuted,
                    style = MaterialTheme.typography.bodySmall,
                )
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(Space2),
                ) {
                    SettingsSelectChip(
                        label = skeinString(SkeinStr.sidebar_sort_updated),
                        selected = uiState.sortOrder == SessionSortOrder.UPDATED,
                        onClick = { actions.onSetSortOrder(SessionSortOrder.UPDATED) },
                        modifier = Modifier.weight(1f),
                    )
                    SettingsSelectChip(
                        label = skeinString(SkeinStr.sidebar_sort_created),
                        selected = uiState.sortOrder == SessionSortOrder.CREATED,
                        onClick = { actions.onSetSortOrder(SessionSortOrder.CREATED) },
                        modifier = Modifier.weight(1f),
                    )
                }

                SettingsHairlineDivider()

                Text(
                    text = skeinString(SkeinStr.settings_diff_order_label),
                    color = colors.text,
                    style = MaterialTheme.typography.labelMedium,
                    fontWeight = FontWeight.Medium,
                )
                Text(
                    text = skeinString(SkeinStr.settings_diff_order_desc),
                    color = colors.textMuted,
                    style = MaterialTheme.typography.bodySmall,
                )
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(Space2),
                ) {
                    SettingsSelectChip(
                        label = skeinString(SkeinStr.diff_order_smart),
                        selected = uiState.diffOrder == DiffOrderMode.SMART,
                        onClick = { actions.onSetDiffOrder(DiffOrderMode.SMART) },
                        modifier = Modifier.weight(1f),
                    )
                    SettingsSelectChip(
                        label = skeinString(SkeinStr.diff_order_alpha),
                        selected = uiState.diffOrder == DiffOrderMode.ALPHA,
                        onClick = { actions.onSetDiffOrder(DiffOrderMode.ALPHA) },
                        modifier = Modifier.weight(1f),
                    )
                }
            }

            // =========================================================================
            // SECTION 3: Projects
            // =========================================================================
            SettingsSectionLabel(skeinString(SkeinStr.settings_section_projects))

            SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                if (uiState.projects.isEmpty()) {
                    Text(
                        text = skeinString(SkeinStr.settings_projects_empty),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodySmall,
                    )
                } else {
                    Column(verticalArrangement = Arrangement.spacedBy(Space2)) {
                        uiState.projects.forEach { proj ->
                            Surface(
                                modifier = Modifier.fillMaxWidth(),
                                shape = RoundedCornerShape(RadiusLG),
                                color = colors.surfaceInset,
                                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                            ) {
                                Column(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .padding(Space3),
                                    verticalArrangement = Arrangement.spacedBy(6.dp),
                                ) {
                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(Space2),
                                    ) {
                                        ProjectIdentityBadge(name = proj.name.ifBlank { proj.id })
                                        Column(modifier = Modifier.weight(1f)) {
                                            Text(
                                                text = proj.name.ifBlank { proj.id },
                                                color = colors.text,
                                                style = MaterialTheme.typography.titleSmall,
                                                fontWeight = FontWeight.SemiBold,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                            val meta = listOf(
                                                hostNames[proj.hostId] ?: proj.hostId,
                                                proj.defaultBranch.ifBlank { "main" },
                                            ).filter { it.isNotBlank() }.joinToString(" · ")
                                            Text(
                                                text = meta,
                                                color = tokens.mutedFileText,
                                                style = SkeinTypographyTokens.monoSmall,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                        }
                                        IconButton(
                                            onClick = { actions.onRemoveProject(proj.hostId, proj.id) },
                                        ) {
                                            Icon(
                                                imageVector = Icons.Outlined.DeleteOutline,
                                                contentDescription = skeinString(SkeinStr.project_remove_action),
                                                tint = tokens.statusFailed.copy(alpha = 0.85f),
                                                modifier = Modifier.size(18.dp),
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
                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        horizontalArrangement = Arrangement.spacedBy(Space2),
                                    ) {
                                        OutlinedButton(
                                            onClick = {
                                                actions.onStartDraftSession(proj.hostId, proj.id, "")
                                                actions.onSelectTab(MainTab.SESSIONS)
                                            },
                                            modifier = Modifier
                                                .weight(1f)
                                                .defaultMinSize(minHeight = 40.dp),
                                            shape = RoundedCornerShape(RadiusLG),
                                            border = BorderStroke(1.dp, colors.borderControl),
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                                            colors = skeinOutlinedButtonColors(contentColor = colors.accent),
                                        ) {
                                            Text(
                                                text = skeinString(SkeinStr.sidebar_new_thread),
                                                style = MaterialTheme.typography.labelMedium,
                                                maxLines = 1,
                                                softWrap = false,
                                            )
                                        }
                                        OutlinedButton(
                                            onClick = {
                                                actions.onSetGroupMode(SessionGroupMode.PROJECTS)
                                                actions.onSelectTab(MainTab.SESSIONS)
                                            },
                                            modifier = Modifier
                                                .weight(1f)
                                                .defaultMinSize(minHeight = 40.dp),
                                            shape = RoundedCornerShape(RadiusLG),
                                            border = BorderStroke(1.dp, colors.borderControl),
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                                            colors = skeinOutlinedButtonColors(contentColor = colors.text),
                                        ) {
                                            Text(
                                                text = skeinString(SkeinStr.common_open),
                                                style = MaterialTheme.typography.labelMedium,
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

                Button(
                    onClick = actions.onOpenProjectModal,
                    modifier = Modifier
                        .fillMaxWidth()
                        .defaultMinSize(minHeight = 48.dp),
                    shape = RoundedCornerShape(RadiusLG),
                    colors = skeinPrimaryButtonColors(),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Add,
                        contentDescription = null,
                        modifier = Modifier.size(16.dp),
                    )
                    Spacer(modifier = Modifier.size(6.dp))
                    Text(
                        text = skeinString(SkeinStr.settings_projects_add_btn),
                        style = MaterialTheme.typography.titleSmall,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }

            // =========================================================================
            // SECTION 4: Hosts & Security (Quick Actions + Demo Preview Controls)
            // =========================================================================
            SettingsSectionLabel(skeinString(SkeinStr.hosts_title))

            SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(Space2),
                ) {
                    OutlinedButton(
                        onClick = { actions.onSelectTab(MainTab.HOSTS) },
                        modifier = Modifier
                            .weight(1f)
                            .defaultMinSize(minHeight = 48.dp),
                        shape = RoundedCornerShape(RadiusLG),
                        border = BorderStroke(1.dp, colors.borderControl),
                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 10.dp),
                        colors = skeinOutlinedButtonColors(contentColor = colors.text),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.Dns,
                            contentDescription = null,
                            modifier = Modifier.size(16.dp),
                        )
                        Spacer(modifier = Modifier.size(6.dp))
                        Text(
                            text = skeinString(SkeinStr.hosts_title),
                            style = MaterialTheme.typography.labelMedium,
                            maxLines = 1,
                            softWrap = false,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    OutlinedButton(
                        onClick = actions.onOpenPairing,
                        modifier = Modifier
                            .weight(1f)
                            .defaultMinSize(minHeight = 48.dp),
                        shape = RoundedCornerShape(RadiusLG),
                        border = BorderStroke(1.dp, colors.accent.copy(alpha = 0.65f)),
                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 10.dp),
                        colors = skeinOutlinedButtonColors(contentColor = colors.accent),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.QrCodeScanner,
                            contentDescription = null,
                            modifier = Modifier.size(16.dp),
                        )
                        Spacer(modifier = Modifier.size(6.dp))
                        Text(
                            text = skeinString(SkeinStr.hosts_pair_action),
                            style = MaterialTheme.typography.labelMedium,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            softWrap = false,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }

                SettingsHairlineDivider()

                SettingsToggleRow(
                    title = skeinString(SkeinStr.settings_demo_section),
                    subtitle = skeinString(SkeinStr.settings_demo_toggle),
                    checked = uiState.demoMode,
                    enabled = true,
                    onCheckedChange = actions.onToggleDemoMode,
                )
                Text(
                    text = skeinString(SkeinStr.settings_demo_desc),
                    color = colors.textMuted,
                    style = MaterialTheme.typography.bodySmall,
                )
                if (uiState.demoMode) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(Space2),
                    ) {
                        OutlinedButton(
                            onClick = actions.onTriggerDemoSecurityAlert,
                            modifier = Modifier
                                .weight(1f)
                                .defaultMinSize(minHeight = 48.dp),
                            shape = RoundedCornerShape(RadiusLG),
                            contentPadding = PaddingValues(horizontal = 8.dp, vertical = 10.dp),
                            border = BorderStroke(1.dp, tokens.statusFailed.copy(alpha = 0.7f)),
                            colors = skeinOutlinedButtonColors(contentColor = tokens.statusFailed),
                        ) {
                            Text(
                                text = skeinString(SkeinStr.settings_demo_trigger_security),
                                style = MaterialTheme.typography.labelMedium,
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        OutlinedButton(
                            onClick = { actions.onToggleDemoSyncLockout(!uiState.isAnyHostSyncing) },
                            modifier = Modifier
                                .weight(1f)
                                .defaultMinSize(minHeight = 48.dp),
                            shape = RoundedCornerShape(RadiusLG),
                            contentPadding = PaddingValues(horizontal = 8.dp, vertical = 10.dp),
                            border = BorderStroke(1.dp, tokens.statusApproval.copy(alpha = 0.75f)),
                            colors = skeinOutlinedButtonColors(contentColor = tokens.statusApproval),
                        ) {
                            Text(
                                text = skeinString(
                                    if (uiState.isAnyHostSyncing) {
                                        SkeinStr.settings_demo_clear_sync
                                    } else {
                                        SkeinStr.settings_demo_trigger_sync
                                    },
                                ),
                                style = MaterialTheme.typography.labelMedium,
                                maxLines = 1,
                                softWrap = false,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
            }

            // =========================================================================
            // SECTION 5: About & Diagnostics (Redacted JSON Clipboard Copy)
            // =========================================================================
            SettingsSectionLabel(skeinString(SkeinStr.settings_section_about))

            SkeinOutlinedCard(modifier = Modifier.fillMaxWidth()) {
                Text(
                    text = skeinString(SkeinStr.settings_diagnostics_section),
                    color = colors.text,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.SemiBold,
                )
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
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

                SettingsHairlineDivider()

                Text(
                    text = skeinString(SkeinStr.settings_about_harnesses_label),
                    color = colors.textMuted,
                    style = MaterialTheme.typography.labelMedium,
                )
                if (detectedHarnesses.isEmpty()) {
                    Text(
                        text = skeinString(SkeinStr.settings_about_harnesses_none),
                        color = colors.textMuted,
                        style = MaterialTheme.typography.bodySmall,
                    )
                } else {
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        detectedHarnesses.forEach { kind ->
                            SkeinPill(
                                label = "${harnessGlyph(kind)} ${harnessShortName(kind)}",
                                accentColor = colors.accent,
                                monospace = true,
                            )
                        }
                    }
                }

                OutlinedButton(
                    onClick = {
                        val json = buildRedactedDiagnosticsJson(uiState)
                        clipboard.copyText("skein-diagnostics", json)
                        diagnosticsCopied = true
                    },
                    modifier = Modifier
                        .fillMaxWidth()
                        .defaultMinSize(minHeight = 48.dp),
                    shape = RoundedCornerShape(RadiusLG),
                    border = BorderStroke(
                        1.dp,
                        if (diagnosticsCopied) tokens.statusDone else colors.borderControl,
                    ),
                    colors = skeinOutlinedButtonColors(
                        contentColor = if (diagnosticsCopied) tokens.statusDone else colors.text,
                    ),
                ) {
                    Icon(
                        imageVector = if (diagnosticsCopied) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                        contentDescription = null,
                        modifier = Modifier.size(16.dp),
                    )
                    Spacer(modifier = Modifier.size(6.dp))
                    Text(
                        text = skeinString(
                            if (diagnosticsCopied) {
                                SkeinStr.settings_about_diagnostics_copied
                            } else {
                                SkeinStr.settings_about_copy_diagnostics
                            },
                        ),
                        style = MaterialTheme.typography.labelMedium,
                        fontWeight = FontWeight.Medium,
                    )
                }
            }

            Spacer(modifier = Modifier.height(Space3))
        }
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

@Composable
private fun SettingsSectionLabel(text: String) {
    val colors = SkeinTheme.colors
    Text(
        text = text.uppercase(),
        color = colors.textMuted,
        style = MaterialTheme.typography.labelMedium,
        fontWeight = FontWeight.SemiBold,
        modifier = Modifier.padding(horizontal = 2.dp),
    )
}

@Composable
private fun SettingsHairlineDivider() {
    Box(
        modifier = Modifier
            .fillMaxWidth()
            .height(1.dp)
            .background(SkeinTheme.tokens.hairlineBorder),
    )
}

@Composable
private fun SettingsInsetDivider() {
    Box(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 14.dp)
            .height(1.dp)
            .background(SkeinTheme.tokens.hairlineBorder),
    )
}

@Composable
private fun SettingsToggleRow(
    title: String,
    subtitle: String,
    checked: Boolean,
    enabled: Boolean,
    onCheckedChange: (Boolean) -> Unit,
) {
    val colors = SkeinTheme.colors
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .alpha(if (enabled) 1f else 0.5f),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(Space2),
    ) {
        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(2.dp),
        ) {
            Text(
                text = title,
                color = colors.text,
                style = MaterialTheme.typography.titleSmall,
                fontWeight = FontWeight.Medium,
            )
            if (subtitle.isNotBlank()) {
                Text(
                    text = subtitle,
                    color = colors.textMuted,
                    style = MaterialTheme.typography.bodySmall,
                )
            }
        }
        Switch(
            checked = checked,
            enabled = enabled,
            onCheckedChange = onCheckedChange,
            colors = SwitchDefaults.colors(
                checkedThumbColor = colors.accentText,
                checkedTrackColor = colors.accent,
            ),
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
            .alpha(if (enabled) 1f else 0.5f),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(Space2),
    ) {
        Text(
            text = label,
            color = colors.text,
            style = MaterialTheme.typography.bodyMedium,
            modifier = Modifier.weight(1f),
        )
        IconButton(
            onClick = onPreview,
            enabled = enabled,
        ) {
            Icon(
                imageVector = Icons.AutoMirrored.Outlined.VolumeUp,
                contentDescription = skeinString(SkeinStr.settings_sound_test),
                tint = if (enabled) colors.accent else colors.textMuted,
                modifier = Modifier.size(18.dp),
            )
        }
        Switch(
            checked = checked,
            enabled = enabled,
            onCheckedChange = onCheckedChange,
            colors = SwitchDefaults.colors(
                checkedThumbColor = colors.accentText,
                checkedTrackColor = colors.accent,
            ),
        )
    }
}

@Composable
private fun SettingsSelectChip(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        onClick = onClick,
        modifier = modifier.defaultMinSize(minHeight = 42.dp),
        shape = RoundedCornerShape(RadiusLG),
        color = if (selected) tokens.menuSelectedBg else colors.surfaceInset,
        border = BorderStroke(
            width = if (selected) 1.5.dp else 1.dp,
            color = if (selected) tokens.activeBorder else tokens.hairlineBorder,
        ),
    ) {
        Box(
            modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = label,
                color = if (selected) colors.accent else colors.text,
                style = MaterialTheme.typography.labelMedium,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                maxLines = 1,
                softWrap = false,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun SettingsRadioRow(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    enabled: Boolean = true,
) {
    val colors = SkeinTheme.colors
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 48.dp)
            .alpha(if (enabled) 1f else 0.5f)
            .background(if (selected) lerp(colors.surface, colors.accent, 0.12f) else Color.Transparent)
            .clickable(enabled = enabled, role = Role.RadioButton, onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(Space2),
    ) {
        Text(
            text = label,
            color = if (selected) colors.accent else colors.text,
            style = MaterialTheme.typography.titleSmall,
            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        if (selected) {
            Icon(
                imageVector = Icons.Outlined.Check,
                contentDescription = null,
                tint = colors.accent,
                modifier = Modifier.size(18.dp),
            )
        }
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
    val previewPalette = skeinColorsFor(themeId)
    val swatchBorder = colors.text.copy(alpha = 0.25f)

    Surface(
        onClick = onClick,
        modifier = modifier.defaultMinSize(minHeight = 64.dp),
        shape = RoundedCornerShape(RadiusLG),
        color = if (selected) lerp(colors.surface, colors.accent, 0.12f) else colors.surfaceInset,
        border = BorderStroke(
            width = if (selected) 1.5.dp else 1.dp,
            color = if (selected) colors.accent else colors.borderControl,
        ),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 10.dp, vertical = 10.dp),
            verticalArrangement = Arrangement.spacedBy(Space2),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Row(horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                    Box(
                        modifier = Modifier
                            .size(14.dp)
                            .clip(CircleShape)
                            .background(previewPalette.background)
                            .border(1.dp, swatchBorder, CircleShape),
                    )
                    Box(
                        modifier = Modifier
                            .size(14.dp)
                            .clip(CircleShape)
                            .background(previewPalette.surface)
                            .border(1.dp, swatchBorder, CircleShape),
                    )
                    Box(
                        modifier = Modifier
                            .size(14.dp)
                            .clip(CircleShape)
                            .background(previewPalette.accent)
                            .border(1.dp, swatchBorder, CircleShape),
                    )
                }
                if (selected) {
                    Icon(
                        imageVector = Icons.Outlined.CheckCircle,
                        contentDescription = null,
                        tint = colors.accent,
                        modifier = Modifier.size(16.dp),
                    )
                }
            }
            Text(
                text = label,
                color = if (selected) colors.accent else colors.text,
                style = MaterialTheme.typography.titleSmall,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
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
