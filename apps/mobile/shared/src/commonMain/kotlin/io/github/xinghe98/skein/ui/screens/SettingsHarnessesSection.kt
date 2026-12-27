package io.github.xinghe98.skein.ui.screens

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.Hub
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material.icons.outlined.Upgrade
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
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
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.rememberPlatformClipboard
import io.github.xinghe98.skein.protocol.HarnessInfo
import io.github.xinghe98.skein.protocol.HarnessRegistry
import io.github.xinghe98.skein.protocol.HarnessUpgradeState
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.state.HarnessUpgradeBusyPrompt
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.BrandLogo
import io.github.xinghe98.skein.ui.components.SkeinActionPill
import io.github.xinghe98.skein.ui.components.SkeinExpandedCollapseFooter
import io.github.xinghe98.skein.ui.components.SkeinIconTile
import io.github.xinghe98.skein.ui.components.SkeinSectionHeader
import io.github.xinghe98.skein.ui.components.SkeinSegmentedGroup
import io.github.xinghe98.skein.ui.components.SkeinSegmentedRow
import io.github.xinghe98.skein.ui.components.SkeinTonalCircleButton
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.skeinPressScale
import kotlinx.coroutines.delay

internal val CANONICAL_HARNESS_KINDS: List<String>
    get() = HarnessRegistry.builtinStructuredKinds

internal fun resolveHarnessesHost(uiState: SkeinUiState): HostState? {
    val trimmed = uiState.selectedHarnessesHostId.trim()
    if (trimmed.isNotEmpty()) {
        uiState.hosts.firstOrNull { it.host.id == trimmed }?.let { return it }
    }
    return uiState.resolveHostState("")
}

internal fun summarizeEffectiveHarnesses(hostState: HostState?): Pair<Int, Int> {
    val effective = HarnessRegistry.effectiveStructuredHarnesses(hostState)
    if (hostState == null) return 0 to effective.size
    val installed = effective.count { it.available }
    return installed to effective.size
}

internal fun countInstalledCanonicalHarnesses(hostState: HostState?): Int =
    summarizeEffectiveHarnesses(hostState).first

internal fun hasAnyHarnessUpdateAvailable(hosts: List<HostState>): Boolean =
    hosts.any { host ->
        host.harnessUpgrades.any { it.checkStatus == ProtocolConstants.HARNESS_CHECK_UPDATE_AVAILABLE }
    }

internal fun formatHarnessVersionLine(
    currentVersion: String,
    latestVersion: String,
    hasUpdate: Boolean,
): String {
    val cur = normalizeVersionBadge(currentVersion)
    val lat = normalizeVersionBadge(latestVersion)
    return when {
        cur.isNotEmpty() && hasUpdate && lat.isNotEmpty() && lat != cur -> "v$cur → v$lat"
        cur.isNotEmpty() -> "v$cur"
        lat.isNotEmpty() -> "v$lat"
        else -> ""
    }
}

private val HARNESS_SEMVER_EXTRACT_RE = Regex("""\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?""")

private fun normalizeVersionBadge(raw: String): String {
    val trimmed = raw.trim()
    if (trimmed.isEmpty()) return ""
    HARNESS_SEMVER_EXTRACT_RE.find(trimmed)?.value?.let { return it }
    return trimmed.removePrefix("v").removePrefix("V").trim()
}

internal fun harnessDisplayName(kind: String, info: HarnessInfo?): String =
    HarnessRegistry.displayName(kind, info)

private enum class HarnessVisualStatus {
    CHECKING,
    UPGRADING,
    UPDATE_AVAILABLE,
    SUCCEEDED,
    UP_TO_DATE,
    FAILED,
    CANCELLED,
    EXTERNAL,
    INSTALLED,
    UNAVAILABLE,
}

private fun resolveHarnessVisualStatus(
    info: HarnessInfo?,
    upgrade: HarnessUpgradeState?,
): HarnessVisualStatus {
    val available = info?.available == true
    val phase = upgrade?.phase?.trim()?.lowercase().orEmpty()
    val checkStatus = upgrade?.checkStatus?.trim()?.lowercase().orEmpty()
    return when {
        phase == ProtocolConstants.HARNESS_UPGRADE_PHASE_CHECKING -> HarnessVisualStatus.CHECKING
        phase == ProtocolConstants.HARNESS_UPGRADE_PHASE_UPGRADING -> HarnessVisualStatus.UPGRADING
        phase == ProtocolConstants.HARNESS_UPGRADE_PHASE_FAILED -> HarnessVisualStatus.FAILED
        phase == ProtocolConstants.HARNESS_UPGRADE_PHASE_CANCELLED -> HarnessVisualStatus.CANCELLED
        phase == ProtocolConstants.HARNESS_UPGRADE_PHASE_SUCCEEDED -> HarnessVisualStatus.SUCCEEDED
        checkStatus == ProtocolConstants.HARNESS_CHECK_UPDATE_AVAILABLE -> HarnessVisualStatus.UPDATE_AVAILABLE
        phase == ProtocolConstants.HARNESS_UPGRADE_PHASE_UP_TO_DATE ||
            checkStatus == ProtocolConstants.HARNESS_CHECK_UP_TO_DATE -> HarnessVisualStatus.UP_TO_DATE
        !available -> HarnessVisualStatus.UNAVAILABLE
        phase == ProtocolConstants.HARNESS_UPGRADE_PHASE_UNSUPPORTED ||
            (upgrade != null && !upgrade.supportsUpgrade) -> HarnessVisualStatus.EXTERNAL
        else -> HarnessVisualStatus.INSTALLED
    }
}

@OptIn(ExperimentalLayoutApi::class)
internal fun LazyListScope.harnessesCategoryItems(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
) {
    val targetHost = resolveHarnessesHost(uiState)
    val effectiveHostId = targetHost?.host?.id.orEmpty()
    val isHostInteractive = targetHost != null &&
        (uiState.demoMode || targetHost.isLive || targetHost.host.connected)

    // 1. Error Callout
    val errorText = uiState.harnessUpgradeError
    if (!errorText.isNullOrBlank()) {
        item(key = "cat-harnesses-error") {
            val colors = SkeinTheme.colors
            val tokens = SkeinTheme.tokens
            Spacer(Modifier.height(8.dp))
            Surface(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp),
                shape = RoundedCornerShape(14.dp),
                color = tokens.statusFailed.copy(alpha = 0.12f),
                border = BorderStroke(0.5.dp, tokens.statusFailed.copy(alpha = 0.4f)),
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 12.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.WarningAmber,
                        contentDescription = null,
                        tint = tokens.statusFailed,
                        modifier = Modifier.size(18.dp),
                    )
                    Text(
                        text = errorText,
                        color = colors.text,
                        style = MaterialTheme.typography.bodySmall,
                        modifier = Modifier.weight(1f),
                    )
                    SkeinTonalCircleButton(
                        icon = Icons.Outlined.Close,
                        contentDescription = skeinString(SkeinStr.common_close),
                        onClick = actions.onClearHarnessUpgradeError,
                        size = 36.dp,
                        iconSize = 16.dp,
                    )
                }
            }
        }
    }

    // 2. Inline Busy-Sessions Confirmation Callout
    val busyPrompt = uiState.harnessUpgradeBusyPrompt
    if (busyPrompt != null) {
        item(key = "cat-harnesses-busy-prompt") {
            HarnessBusySessionsCallout(
                prompt = busyPrompt,
                onUpgradeAnyway = {
                    actions.onUpgradeHarness(busyPrompt.hostId, busyPrompt.harness, true)
                },
                onDismiss = actions.onDismissHarnessUpgradeBusyPrompt,
            )
        }
    }

    // 3. Host Selector Pill Row (when multiple hosts exist)
    if (uiState.hosts.size > 1) {
        item(key = "cat-harnesses-host-header") {
            SkeinSectionHeader(title = skeinString(SkeinStr.settings_harnesses_host_section))
        }
        item(key = "cat-harnesses-host-selector") {
            SkeinSegmentedGroup(count = 1, outerRadius = 16.dp) { _, shape ->
                SkeinSegmentedRow(shape = shape) {
                    FlowRow(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        uiState.hosts.forEach { hs ->
                            val selected = hs.host.id == effectiveHostId
                            val hostLabel = hs.host.name.ifBlank { hs.host.id }
                            SkeinActionPill(
                                label = hostLabel,
                                selected = selected,
                                onClick = { actions.onSelectHarnessesHost(hs.host.id) },
                            )
                        }
                    }
                }
            }
        }
    }

    // 4. Empty / Disconnected Host State
    if (targetHost == null || !isHostInteractive) {
        item(key = "cat-harnesses-no-host") {
            val colors = SkeinTheme.colors
            Spacer(Modifier.height(12.dp))
            SkeinSegmentedGroup(count = 1, outerRadius = 16.dp) { _, shape ->
                SkeinSegmentedRow(shape = shape) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        SkeinIconTile(
                            icon = Icons.Outlined.Hub,
                            tint = colors.textMuted,
                        )
                        Text(
                            text = skeinString(SkeinStr.settings_harnesses_no_live_host),
                            style = MaterialTheme.typography.bodyMedium,
                            color = colors.textMuted,
                        )
                    }
                }
            }
        }
        return
    }

    val effectiveHarnesses = HarnessRegistry.effectiveStructuredHarnesses(targetHost)
    val upgradeByKind = targetHost.harnessUpgrades.associateBy { HarnessRegistry.normalizeKind(it.kind) }
    val anyUpgrading = targetHost.harnessUpgrades.any {
        it.phase == ProtocolConstants.HARNESS_UPGRADE_PHASE_UPGRADING
    }
    val anyChecking = uiState.harnessesCheckBusy || targetHost.harnessUpgrades.any {
        it.phase == ProtocolConstants.HARNESS_UPGRADE_PHASE_CHECKING
    }
    val hasUpgradableHarness = effectiveHarnesses.any { info ->
        val up = upgradeByKind[info.kind]
        (up?.supportsUpgrade == true) ||
            (up == null && (info.supportsUpgrade || info.available))
    }
    val updatesAvailableCount = targetHost.harnessUpgrades.count { it.hasUpdateAvailable }

    // 5. Header Action Row (Check Updates + Upgrade All)
    item(key = "cat-harnesses-actions-header") {
        SkeinSectionHeader(title = skeinString(SkeinStr.settings_harnesses_actions_section))
    }
    item(key = "cat-harnesses-actions-group") {
        val colors = SkeinTheme.colors
        val tokens = SkeinTheme.tokens
        SkeinSegmentedGroup(count = 1, outerRadius = 16.dp) { _, shape ->
            SkeinSegmentedRow(
                shape = shape,
                contentPadding = PaddingValues(horizontal = 14.dp, vertical = 10.dp),
            ) {
                FlowRow(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    HarnessTouchPillButton(
                        label = if (anyChecking) {
                            skeinString(SkeinStr.settings_harnesses_checking)
                        } else {
                            skeinString(SkeinStr.settings_harnesses_check_updates)
                        },
                        containerColor = tokens.secondaryBtnBg,
                        contentColor = colors.text,
                        enabled = !anyChecking,
                        loading = anyChecking,
                        icon = Icons.Outlined.Refresh,
                        onClick = { actions.onCheckHarnessUpdates(effectiveHostId, "", true) },
                    )
                    HarnessTouchPillButton(
                        label = if (anyUpgrading) {
                            skeinString(SkeinStr.settings_harnesses_upgrading)
                        } else {
                            skeinString(SkeinStr.settings_harnesses_upgrade_all)
                        },
                        containerColor = if (updatesAvailableCount > 0) {
                            tokens.primaryBtnBg
                        } else {
                            tokens.secondaryBtnBg
                        },
                        contentColor = if (updatesAvailableCount > 0) {
                            tokens.primaryBtnText
                        } else {
                            colors.text
                        },
                        enabled = hasUpgradableHarness && !anyUpgrading,
                        loading = anyUpgrading,
                        icon = Icons.Outlined.Upgrade,
                        onClick = { actions.onUpgradeHarness(effectiveHostId, "", false) },
                    )
                }
            }
        }
    }

    // 6. Dynamic Structured Harness Cards
    item(key = "cat-harnesses-list-header") {
        SkeinSectionHeader(title = skeinString(SkeinStr.settings_harnesses_list_section))
    }
    item(key = "cat-harnesses-list-group") {
        SkeinSegmentedGroup(
            count = effectiveHarnesses.size,
            outerRadius = 16.dp,
            dividerStartIndent = 16.dp,
        ) { idx, shape ->
            val info = effectiveHarnesses[idx]
            val kind = info.kind
            val upgrade = upgradeByKind[kind]
            HarnessCardRow(
                hostId = effectiveHostId,
                kind = kind,
                info = info,
                upgrade = upgrade,
                shape = shape,
                checkBusy = uiState.harnessesCheckBusy,
                onCheck = { actions.onCheckHarnessUpdates(effectiveHostId, kind, true) },
                onUpgrade = { actions.onUpgradeHarness(effectiveHostId, kind, false) },
                onCancel = { actions.onCancelHarnessUpgrade(effectiveHostId, kind) },
            )
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun HarnessBusySessionsCallout(
    prompt: HarnessUpgradeBusyPrompt,
    onUpgradeAnyway: () -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val body = if (prompt.harness.isNotBlank()) {
        skeinString(
            SkeinStr.settings_harnesses_busy_body_single,
            harnessDisplayName(prompt.harness, null),
            prompt.activeSessions,
        )
    } else {
        skeinString(SkeinStr.settings_harnesses_busy_body_all, prompt.activeSessions)
    }

    Spacer(Modifier.height(8.dp))
    Surface(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp),
        shape = RoundedCornerShape(14.dp),
        color = tokens.statusApproval.copy(alpha = 0.12f),
        border = BorderStroke(0.5.dp, tokens.statusApproval.copy(alpha = 0.45f)),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 14.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Icon(
                    imageVector = Icons.Outlined.WarningAmber,
                    contentDescription = null,
                    tint = tokens.statusApproval,
                    modifier = Modifier.size(18.dp),
                )
                Text(
                    text = skeinString(SkeinStr.settings_harnesses_busy_title),
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.SemiBold,
                    color = colors.text,
                )
            }
            Text(
                text = body,
                style = MaterialTheme.typography.bodySmall,
                color = colors.textMuted,
            )
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                HarnessTouchPillButton(
                    label = skeinString(SkeinStr.settings_harnesses_upgrade_anyway),
                    containerColor = tokens.primaryBtnBg,
                    contentColor = tokens.primaryBtnText,
                    onClick = onUpgradeAnyway,
                )
                HarnessTouchPillButton(
                    label = skeinString(SkeinStr.settings_harnesses_dismiss),
                    containerColor = tokens.secondaryBtnBg,
                    contentColor = colors.text,
                    onClick = onDismiss,
                )
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun HarnessCardRow(
    hostId: String,
    kind: String,
    info: HarnessInfo?,
    upgrade: HarnessUpgradeState?,
    shape: Shape,
    checkBusy: Boolean,
    onCheck: () -> Unit,
    onUpgrade: () -> Unit,
    onCancel: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val clipboard = rememberPlatformClipboard()

    val status = resolveHarnessVisualStatus(info, upgrade)
    val isActive = upgrade?.isActive == true
    val isUpgrading = upgrade?.phase == ProtocolConstants.HARNESS_UPGRADE_PHASE_UPGRADING
    val isFailed = upgrade?.phase == ProtocolConstants.HARNESS_UPGRADE_PHASE_FAILED
    val hasUpdate = upgrade?.hasUpdateAvailable == true
    val available = info?.available == true
    val supportsCheck = upgrade?.supportsCheck ?: (info?.supportsUpgradeCheck == true)
    val supportsUpgrade = upgrade?.supportsUpgrade ?: (info?.supportsUpgrade == true)

    val logContent = remember(upgrade?.outputTail, upgrade?.errorMessage) {
        buildList {
            val tail = upgrade?.outputTail?.trim().orEmpty()
            val err = upgrade?.errorMessage?.trim().orEmpty()
            if (tail.isNotEmpty()) add(tail)
            if (err.isNotEmpty() && !tail.contains(err)) add(err)
        }.joinToString("\n\n")
    }
    val hasLog = logContent.isNotEmpty()

    var logToggled by remember(hostId, kind) { mutableStateOf<Boolean?>(null) }
    var logCopied by remember(hostId, kind) { mutableStateOf(false) }

    LaunchedEffect(isUpgrading, isFailed) {
        if (isUpgrading || isFailed) {
            logToggled = true
        }
    }
    LaunchedEffect(logCopied) {
        if (logCopied) {
            delay(2000L)
            logCopied = false
        }
    }

    val logExpanded = hasLog && (logToggled ?: (isUpgrading || isFailed))
    val currentVer = upgrade?.currentVersion?.ifBlank { info?.version.orEmpty() }
        ?: info?.version.orEmpty()
    val latestVer = upgrade?.latestVersion.orEmpty()
    val versionLine = formatHarnessVersionLine(currentVer, latestVer, hasUpdate)
    val modelsCount = info?.models?.size ?: 0
    val activeSessions = upgrade?.activeSessions ?: 0
    val binaryPath = info?.binaryPath?.trim().orEmpty()
    val commandPreview = upgrade?.commandPreview?.trim().orEmpty()
    val methodLabel = upgrade?.method?.trim().orEmpty()

    SkeinSegmentedRow(
        shape = shape,
        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp),
    ) {
        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            // Top header: BrandLogo + Display Name + Status Pill
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Box(
                    modifier = Modifier
                        .size(34.dp)
                        .clip(RoundedCornerShape(9.dp))
                        .background(SkeinTheme.chipBg)
                        .alpha(if (available) 1f else 0.55f),
                    contentAlignment = Alignment.Center,
                ) {
                    CompositionLocalProvider(LocalContentColor provides colors.text) {
                        BrandLogo(
                            harnessKind = kind,
                            harnessInfo = info,
                            size = 20.dp,
                            contentDescription = harnessDisplayName(kind, info),
                        )
                    }
                }

                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Text(
                        text = harnessDisplayName(kind, info),
                        style = MaterialTheme.typography.titleSmall.copy(fontSize = 15.sp),
                        fontWeight = FontWeight.SemiBold,
                        color = colors.text,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )

                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            text = versionLine.ifEmpty { skeinString(SkeinStr.settings_harnesses_version_unknown) },
                            style = SkeinTypographyTokens.monoSmall.copy(fontSize = 12.sp),
                            color = if (hasUpdate) colors.accent else colors.textMuted,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        if (modelsCount > 0) {
                            Text(
                                text = "· ${skeinString(SkeinStr.settings_harnesses_models_count, modelsCount)}",
                                style = MaterialTheme.typography.bodySmall.copy(fontSize = 11.5.sp),
                                color = colors.textMuted,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        if (activeSessions > 0) {
                            Text(
                                text = "· ${skeinString(SkeinStr.settings_harnesses_active_sessions, activeSessions)}",
                                style = MaterialTheme.typography.labelSmall.copy(fontSize = 11.sp),
                                fontWeight = FontWeight.Medium,
                                color = tokens.statusApproval,
                                maxLines = 1,
                            )
                        }
                    }
                }

                HarnessStatusPill(status = status)
            }

            // Binary path (single line ellipsis)
            if (binaryPath.isNotEmpty()) {
                Text(
                    text = binaryPath,
                    style = SkeinTypographyTokens.monoSmall.copy(fontSize = 11.sp),
                    color = colors.textMuted,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }

            // Upgrade command preview or external hint
            if (commandPreview.isNotEmpty()) {
                val previewText = if (methodLabel.isNotEmpty()) {
                    "$methodLabel · $commandPreview"
                } else {
                    commandPreview
                }
                Text(
                    text = previewText,
                    style = SkeinTypographyTokens.monoSmall.copy(fontSize = 11.sp),
                    color = colors.textMuted.copy(alpha = 0.85f),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            } else if (available && !supportsUpgrade && status == HarnessVisualStatus.EXTERNAL) {
                Text(
                    text = skeinString(SkeinStr.settings_harnesses_method_external_hint),
                    style = MaterialTheme.typography.bodySmall.copy(fontSize = 11.5.sp),
                    color = colors.textMuted,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }

            // Action pills (48dp touch ergonomics)
            if (isActive || supportsUpgrade || supportsCheck || hasLog) {
                FlowRow(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    if (isActive) {
                        HarnessTouchPillButton(
                            label = skeinString(SkeinStr.settings_harnesses_cancel_btn),
                            containerColor = tokens.statusFailed.copy(alpha = 0.14f),
                            contentColor = tokens.statusFailed,
                            icon = Icons.Outlined.Close,
                            onClick = onCancel,
                        )
                    } else {
                        if (supportsUpgrade) {
                            HarnessTouchPillButton(
                                label = skeinString(SkeinStr.settings_harnesses_upgrade_btn),
                                containerColor = if (hasUpdate) tokens.primaryBtnBg else tokens.secondaryBtnBg,
                                contentColor = if (hasUpdate) tokens.primaryBtnText else colors.text,
                                icon = Icons.Outlined.Upgrade,
                                onClick = onUpgrade,
                            )
                        }
                        if (supportsCheck) {
                            HarnessTouchPillButton(
                                label = skeinString(SkeinStr.settings_harnesses_check_btn),
                                containerColor = tokens.secondaryBtnBg,
                                contentColor = colors.text,
                                enabled = !checkBusy,
                                icon = Icons.Outlined.Refresh,
                                onClick = onCheck,
                            )
                        }
                    }

                    if (hasLog) {
                        HarnessTouchPillButton(
                            label = if (logExpanded) {
                                skeinString(SkeinStr.settings_harnesses_log_hide)
                            } else {
                                skeinString(SkeinStr.settings_harnesses_log_show)
                            },
                            containerColor = SkeinTheme.chipBg,
                            contentColor = colors.text,
                            icon = Icons.Outlined.Terminal,
                            onClick = { logToggled = !logExpanded },
                        )
                    }
                }
            }

            // Expandable Monospace Log Box
            AnimatedVisibility(
                visible = logExpanded,
                enter = SkeinMotion.expandEnter(reducedMotion),
                exit = SkeinMotion.collapseExit(reducedMotion),
            ) {
                Surface(
                    modifier = Modifier.fillMaxWidth(),
                    shape = RoundedCornerShape(10.dp),
                    color = colors.surfaceInset,
                    border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                ) {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 10.dp, vertical = 8.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.End,
                        ) {
                            HarnessTouchPillButton(
                                label = if (logCopied) {
                                    skeinString(SkeinStr.settings_harnesses_log_copied)
                                } else {
                                    skeinString(SkeinStr.settings_harnesses_copy_log)
                                },
                                containerColor = SkeinTheme.cardBg,
                                contentColor = if (logCopied) colors.badgeSuccess else colors.text,
                                icon = if (logCopied) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                                onClick = {
                                    clipboard.copyText("skein-harness-log-$kind", logContent)
                                    logCopied = true
                                },
                            )
                        }
                        Text(
                            text = logContent,
                            style = SkeinTypographyTokens.monoSmall.copy(fontSize = 11.sp, lineHeight = 16.sp),
                            color = if (isFailed) tokens.statusFailed else colors.text,
                            modifier = Modifier.fillMaxWidth(),
                        )
                        SkeinExpandedCollapseFooter(onCollapse = { logToggled = false })
                    }
                }
            }
        }
    }
}

@Composable
private fun HarnessStatusPill(status: HarnessVisualStatus) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val (label, textColor, bgColor) = when (status) {
        HarnessVisualStatus.CHECKING -> Triple(
            skeinString(SkeinStr.settings_harnesses_status_checking),
            colors.statusInfo,
            colors.statusInfo.copy(alpha = 0.14f),
        )
        HarnessVisualStatus.UPGRADING -> Triple(
            skeinString(SkeinStr.settings_harnesses_status_upgrading),
            colors.accent,
            colors.accent.copy(alpha = 0.16f),
        )
        HarnessVisualStatus.UPDATE_AVAILABLE -> Triple(
            skeinString(SkeinStr.settings_harnesses_status_update_available),
            colors.accent,
            colors.accent.copy(alpha = 0.16f),
        )
        HarnessVisualStatus.SUCCEEDED -> Triple(
            skeinString(SkeinStr.settings_harnesses_status_succeeded),
            colors.badgeSuccess,
            colors.badgeSuccess.copy(alpha = 0.16f),
        )
        HarnessVisualStatus.UP_TO_DATE -> Triple(
            skeinString(SkeinStr.settings_harnesses_status_up_to_date),
            colors.badgeSuccess,
            colors.badgeSuccess.copy(alpha = 0.14f),
        )
        HarnessVisualStatus.FAILED -> Triple(
            skeinString(SkeinStr.settings_harnesses_status_failed),
            tokens.statusFailed,
            tokens.statusFailed.copy(alpha = 0.14f),
        )
        HarnessVisualStatus.CANCELLED -> Triple(
            skeinString(SkeinStr.settings_harnesses_status_cancelled),
            tokens.statusApproval,
            tokens.statusApproval.copy(alpha = 0.14f),
        )
        HarnessVisualStatus.EXTERNAL -> Triple(
            skeinString(SkeinStr.settings_harnesses_status_external),
            colors.textMuted,
            SkeinTheme.chipBg,
        )
        HarnessVisualStatus.INSTALLED -> Triple(
            skeinString(SkeinStr.settings_harnesses_status_installed),
            colors.badgeSuccess,
            colors.badgeSuccess.copy(alpha = 0.14f),
        )
        HarnessVisualStatus.UNAVAILABLE -> Triple(
            skeinString(SkeinStr.settings_harnesses_status_unavailable),
            colors.textMuted,
            SkeinTheme.chipBg,
        )
    }

    Surface(
        shape = CircleShape,
        color = bgColor,
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(5.dp),
        ) {
            if (status == HarnessVisualStatus.CHECKING || status == HarnessVisualStatus.UPGRADING) {
                CircularProgressIndicator(
                    modifier = Modifier.size(10.dp),
                    strokeWidth = 1.5.dp,
                    color = textColor,
                )
            }
            Text(
                text = label,
                style = MaterialTheme.typography.labelSmall.copy(fontSize = 11.sp),
                fontWeight = FontWeight.Medium,
                color = textColor,
                maxLines = 1,
                softWrap = false,
            )
        }
    }
}

/**
 * 48.dp touch-target action pill wrapping a crisp 32.dp visual pill so controls stay compact
 * while satisfying mobile 48.dp / 44.pt touch ergonomics.
 */
@Composable
private fun HarnessTouchPillButton(
    label: String,
    containerColor: Color,
    contentColor: Color,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    loading: Boolean = false,
    icon: ImageVector? = null,
) {
    val tokens = SkeinTheme.tokens
    val interactionSource = remember { MutableInteractionSource() }
    val effectiveBg = if (enabled) containerColor else containerColor.copy(alpha = 0.55f)
    val effectiveFg = if (enabled) contentColor else contentColor.copy(alpha = 0.5f)

    Box(
        modifier = modifier
            .defaultMinSize(minWidth = 48.dp, minHeight = 48.dp)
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
        Surface(
            modifier = Modifier.then(
                if (enabled) {
                    Modifier.skeinPressScale(interactionSource, pressedScale = 0.95f)
                } else {
                    Modifier
                },
            ),
            shape = CircleShape,
            color = effectiveBg,
            contentColor = effectiveFg,
            border = BorderStroke(0.5.dp, tokens.hairlineBorder.copy(alpha = 0.6f)),
        ) {
            Row(
                modifier = Modifier
                    .heightIn(min = 32.dp)
                    .padding(horizontal = 12.dp, vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                if (loading) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(13.dp),
                        strokeWidth = 1.6.dp,
                        color = effectiveFg,
                    )
                } else if (icon != null) {
                    Icon(
                        imageVector = icon,
                        contentDescription = null,
                        tint = effectiveFg,
                        modifier = Modifier.size(14.dp),
                    )
                }
                Text(
                    text = label,
                    style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.5.sp),
                    fontWeight = FontWeight.SemiBold,
                    color = effectiveFg,
                    maxLines = 1,
                    softWrap = false,
                )
            }
        }
    }
}
