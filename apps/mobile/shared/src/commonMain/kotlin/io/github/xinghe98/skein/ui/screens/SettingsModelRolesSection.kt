package io.github.xinghe98.skein.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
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
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowRight
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.DeleteOutline
import androidx.compose.material.icons.outlined.Hub
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.resolve
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.HarnessInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.ModelRoleConfig
import io.github.xinghe98.skein.protocol.ModelRoleRules
import io.github.xinghe98.skein.protocol.ModelRoleTarget
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ResolvedModelRole
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.BrandLogo
import io.github.xinghe98.skein.ui.components.SkeinIconTile
import io.github.xinghe98.skein.ui.components.SkeinSectionHeader
import io.github.xinghe98.skein.ui.components.SkeinSegmentedGroup
import io.github.xinghe98.skein.ui.components.SkeinSegmentedRow
import io.github.xinghe98.skein.ui.components.SkeinSwitch
import io.github.xinghe98.skein.ui.components.SkeinTonalCircleButton
import io.github.xinghe98.skein.ui.components.harnessShortName
import io.github.xinghe98.skein.ui.components.resolveHarnessBrand
import io.github.xinghe98.skein.ui.components.skeinOutlinedButtonColors
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2

internal data class ModelRoleEditorRequest(
    val hostId: String,
    val existingRole: ResolvedModelRole?,
    val isNewCustom: Boolean,
)

internal fun resolveModelRolesHost(
    uiState: SkeinUiState,
    selectedHostId: String,
): HostState? {
    val trimmed = selectedHostId.trim()
    if (trimmed.isNotEmpty()) {
        uiState.hosts.firstOrNull { it.host.id == trimmed }?.let { return it }
    }
    return uiState.resolveHostState("")
}

internal fun effectiveResolvedRolesForHost(hostState: HostState?): List<ResolvedModelRole> {
    if (hostState == null) return emptyList()
    if (hostState.roles.isNotEmpty()) return hostState.roles
    return ModelRoleRules.resolveRoles(emptyMap(), hostState.harnesses)
}

@OptIn(ExperimentalLayoutApi::class)
internal fun LazyListScope.modelRolesCategoryItems(
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    selectedHostId: String,
    onSelectHost: (String) -> Unit,
    onEditRole: (ModelRoleEditorRequest) -> Unit,
) {
    val targetHost = resolveModelRolesHost(uiState, selectedHostId)
    val effectiveHostId = targetHost?.host?.id.orEmpty()
    val isHostInteractive = targetHost != null &&
        (uiState.demoMode || targetHost.isLive || targetHost.host.connected)
    val isLoading = effectiveHostId.isNotEmpty() && effectiveHostId in uiState.modelRolesLoadingHosts

    if (uiState.modelRolesError != null) {
        item(key = "cat-roles-error") {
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
                        .defaultMinSize(minHeight = 48.dp)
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
                        text = uiState.modelRolesError.resolve(),
                        color = colors.text,
                        style = MaterialTheme.typography.bodySmall,
                        modifier = Modifier.weight(1f),
                    )
                    SkeinTonalCircleButton(
                        icon = Icons.Outlined.Close,
                        contentDescription = skeinString(SkeinStr.common_close),
                        onClick = actions.onClearModelRolesError,
                        size = 32.dp,
                        iconSize = 16.dp,
                    )
                }
            }
        }
    }

    if (uiState.hosts.size > 1) {
        item(key = "cat-roles-host-header") {
            SkeinSectionHeader(title = skeinString(SkeinStr.settings_roles_host_section))
        }
        item(key = "cat-roles-host-selector") {
            val colors = SkeinTheme.colors
            val tokens = SkeinTheme.tokens
            SkeinSegmentedGroup(count = 1, outerRadius = 16.dp) { _, shape ->
                SkeinSegmentedRow(shape = shape) {
                    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        FlowRow(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            uiState.hosts.forEach { hs ->
                                val selected = hs.host.id == effectiveHostId
                                val hostLabel = hs.host.name.ifBlank { hs.host.id }
                                RoleFilterChip(
                                    label = hostLabel,
                                    selected = selected,
                                    onClick = {
                                        onSelectHost(hs.host.id)
                                        if (hs.roles.isEmpty() && (uiState.demoMode || hs.isLive || hs.host.connected)) {
                                            actions.onRefreshModelRoles(hs.host.id, false)
                                        }
                                    },
                                )
                            }
                            if (effectiveHostId.isNotEmpty()) {
                                Surface(
                                    onClick = { actions.onRefreshModelRoles(effectiveHostId, true) },
                                    enabled = isHostInteractive && !isLoading,
                                    shape = RoundedCornerShape(10.dp),
                                    color = SkeinTheme.chipBg,
                                    border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                                    modifier = Modifier.defaultMinSize(minHeight = 48.dp),
                                ) {
                                    Row(
                                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                                    ) {
                                        if (isLoading) {
                                            CircularProgressIndicator(
                                                modifier = Modifier.size(14.dp),
                                                strokeWidth = 1.6.dp,
                                                color = colors.accent,
                                            )
                                        } else {
                                            Icon(
                                                imageVector = Icons.Outlined.Refresh,
                                                contentDescription = null,
                                                tint = colors.text,
                                                modifier = Modifier.size(16.dp),
                                            )
                                        }
                                        Text(
                                            text = skeinString(SkeinStr.settings_roles_refresh),
                                            color = colors.text,
                                            style = MaterialTheme.typography.labelLarge,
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

    if (targetHost == null || !isHostInteractive) {
        item(key = "cat-roles-no-host") {
            val colors = SkeinTheme.colors
            Spacer(Modifier.height(12.dp))
            SkeinSegmentedGroup(count = 1, outerRadius = 16.dp) { _, shape ->
                SkeinSegmentedRow(shape = shape) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .defaultMinSize(minHeight = 48.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        SkeinIconTile(
                            icon = Icons.Outlined.Hub,
                            tint = colors.textMuted,
                        )
                        Text(
                            text = skeinString(SkeinStr.settings_roles_no_live_host),
                            style = MaterialTheme.typography.bodyMedium,
                            color = colors.textMuted,
                        )
                    }
                }
            }
        }
        return
    }

    val resolvedRoles = effectiveResolvedRolesForHost(targetHost)
    val builtinByName = resolvedRoles.filter { it.builtin }.associateBy { it.name.lowercase() }
    val builtinList = ModelRoleRules.builtinRoleNames.map { slug ->
        builtinByName[slug] ?: ResolvedModelRole(
            name = slug,
            builtin = true,
            configured = false,
            accessMode = ModelRoleRules.defaultRoleAccessMode(slug),
            ephemeral = ModelRoleRules.defaultRoleEphemeral(slug),
        )
    }
    val customList = resolvedRoles.filter { !it.builtin }

    // Built-in Roles section
    item(key = "cat-roles-builtin-header") {
        SkeinSectionHeader(title = skeinString(SkeinStr.settings_roles_builtin_section))
    }
    item(key = "cat-roles-builtin-group") {
        SkeinSegmentedGroup(
            count = builtinList.size,
            outerRadius = 16.dp,
            dividerStartIndent = 56.dp,
        ) { idx, shape ->
            val role = builtinList[idx]
            ModelRoleRowItem(
                role = role,
                description = builtinRoleDescription(role.name),
                shape = shape,
                showDelete = false,
                enabled = !uiState.modelRolesSaving,
                onClick = {
                    onEditRole(
                        ModelRoleEditorRequest(
                            hostId = effectiveHostId,
                            existingRole = role,
                            isNewCustom = false,
                        ),
                    )
                },
                onDelete = null,
            )
        }
    }

    // Custom Roles section
    item(key = "cat-roles-custom-header") {
        SkeinSectionHeader(title = skeinString(SkeinStr.settings_roles_custom_section))
    }
    item(key = "cat-roles-custom-group") {
        val colors = SkeinTheme.colors
        if (customList.isEmpty()) {
            SkeinSegmentedGroup(count = 1, outerRadius = 16.dp) { _, shape ->
                SkeinSegmentedRow(shape = shape) {
                    Text(
                        text = skeinString(SkeinStr.settings_roles_custom_empty),
                        style = MaterialTheme.typography.bodyMedium,
                        color = colors.textMuted,
                    )
                }
            }
        } else {
            SkeinSegmentedGroup(
                count = customList.size,
                outerRadius = 16.dp,
                dividerStartIndent = 56.dp,
            ) { idx, shape ->
                val role = customList[idx]
                ModelRoleRowItem(
                    role = role,
                    description = role.whenHint.trim(),
                    shape = shape,
                    showDelete = true,
                    enabled = !uiState.modelRolesSaving,
                    onClick = {
                        onEditRole(
                            ModelRoleEditorRequest(
                                hostId = effectiveHostId,
                                existingRole = role,
                                isNewCustom = false,
                            ),
                        )
                    },
                    onDelete = {
                        val nextMap = ModelRoleRules.toConfigMap(resolvedRoles)
                        nextMap.remove(ModelRoleRules.normalizeRoleName(role.name))
                        actions.onSaveModelRoles(effectiveHostId, nextMap)
                    },
                )
            }
        }
    }

    // + Add Role button (>= 48.dp touch height)
    item(key = "cat-roles-add-button") {
        val canAddMore = customList.size < ProtocolConstants.MAX_CUSTOM_ROLES && !uiState.modelRolesSaving
        Spacer(Modifier.height(12.dp))
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp),
        ) {
            OutlinedButton(
                onClick = {
                    onEditRole(
                        ModelRoleEditorRequest(
                            hostId = effectiveHostId,
                            existingRole = null,
                            isNewCustom = true,
                        ),
                    )
                },
                enabled = canAddMore,
                colors = skeinOutlinedButtonColors(),
                shape = RoundedCornerShape(12.dp),
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = 48.dp),
            ) {
                Icon(
                    imageVector = Icons.Outlined.Add,
                    contentDescription = null,
                    modifier = Modifier.size(18.dp),
                )
                Spacer(Modifier.width(8.dp))
                Text(
                    text = skeinString(SkeinStr.settings_roles_add_custom),
                    style = MaterialTheme.typography.labelLarge,
                    fontWeight = FontWeight.Medium,
                )
            }
        }
    }
}

@Composable
private fun ModelRoleRowItem(
    role: ResolvedModelRole,
    description: String,
    shape: androidx.compose.ui.graphics.Shape,
    showDelete: Boolean,
    enabled: Boolean,
    onClick: () -> Unit,
    onDelete: (() -> Unit)?,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val activeTarget = if (role.fallbackUsed && role.effectiveTarget.harness.isNotBlank()) {
        role.effectiveTarget
    } else {
        role.target
    }
    val harnessKey = activeTarget.harness.trim()
    val bindingSummary = remember(role, activeTarget) {
        if (!role.configured || harnessKey.isEmpty()) {
            ""
        } else {
            buildList {
                add(harnessShortName(harnessKey))
                if (activeTarget.model.isNotBlank()) add(activeTarget.model.trim())
                if (activeTarget.effort.isNotBlank()) add(activeTarget.effort.trim())
            }.joinToString(" · ")
        }
    }

    SkeinSegmentedRow(
        shape = shape,
        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp),
        onClick = if (enabled) onClick else null,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 48.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Box(
                modifier = Modifier
                    .size(32.dp)
                    .clip(RoundedCornerShape(9.dp))
                    .background(SkeinTheme.chipBg),
                contentAlignment = Alignment.Center,
            ) {
                if (role.configured && harnessKey.isNotEmpty()) {
                    CompositionLocalProvider(LocalContentColor provides colors.text) {
                        BrandLogo(
                            brand = resolveHarnessBrand(harnessKey),
                            size = 18.dp,
                            contentDescription = harnessShortName(harnessKey),
                        )
                    }
                } else {
                    Icon(
                        imageVector = Icons.Outlined.Hub,
                        contentDescription = null,
                        tint = colors.textMuted,
                        modifier = Modifier.size(18.dp),
                    )
                }
            }

            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Text(
                        text = role.name,
                        style = MaterialTheme.typography.titleSmall.copy(fontSize = 15.sp),
                        fontWeight = FontWeight.SemiBold,
                        color = colors.text,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    if (role.ephemeral) {
                        RoleMiniTag(
                            text = skeinString(SkeinStr.settings_roles_ephemeral_tag),
                            textColor = colors.textMuted,
                            bgColor = SkeinTheme.chipBg,
                        )
                    }
                    if (role.configured && role.fallbackUsed) {
                        RoleMiniTag(
                            text = skeinString(SkeinStr.settings_roles_fallback_active),
                            textColor = tokens.statusApproval,
                            bgColor = tokens.statusApproval.copy(alpha = 0.14f),
                        )
                    } else if (role.configured && !role.available) {
                        RoleMiniTag(
                            text = unavailableReasonLabel(role.unavailableReason),
                            textColor = tokens.statusFailed,
                            bgColor = tokens.statusFailed.copy(alpha = 0.14f),
                        )
                    }
                }

                if (description.isNotBlank()) {
                    Text(
                        text = description,
                        style = MaterialTheme.typography.bodySmall,
                        color = colors.textMuted,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }

                val bindingText = bindingSummary.ifBlank { skeinString(SkeinStr.settings_roles_unconfigured) }
                val metaTail = buildList {
                    add(bindingText)
                    if (role.fallback.isNotEmpty()) {
                        add(skeinString(SkeinStr.settings_roles_fallback_count, role.fallback.size))
                    }
                }.joinToString(" · ")
                Text(
                    text = metaTail,
                    style = SkeinTypographyTokens.monoSmall.copy(fontSize = 12.sp),
                    color = if (role.configured) colors.text else colors.textMuted,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }

            if (showDelete && onDelete != null) {
                Box(
                    modifier = Modifier
                        .size(48.dp)
                        .clip(CircleShape)
                        .clickable(
                            enabled = enabled,
                            role = Role.Button,
                            onClick = onDelete,
                        ),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = Icons.Outlined.DeleteOutline,
                        contentDescription = skeinString(SkeinStr.settings_roles_editor_delete),
                        tint = colors.badgeDeletion,
                        modifier = Modifier.size(20.dp),
                    )
                }
            } else {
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

@Composable
private fun RoleMiniTag(
    text: String,
    textColor: androidx.compose.ui.graphics.Color,
    bgColor: androidx.compose.ui.graphics.Color,
) {
    Surface(
        shape = RoundedCornerShape(5.dp),
        color = bgColor,
    ) {
        Text(
            text = text,
            color = textColor,
            style = MaterialTheme.typography.labelSmall.copy(fontSize = 10.5.sp),
            fontWeight = FontWeight.Medium,
            maxLines = 1,
            softWrap = false,
            modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp),
        )
    }
}

@Composable
private fun RoleFilterChip(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    leading: (@Composable () -> Unit)? = null,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        onClick = onClick,
        shape = RoundedCornerShape(10.dp),
        color = if (selected) tokens.primaryBtnBg else SkeinTheme.chipBg,
        border = if (selected) null else BorderStroke(0.5.dp, tokens.hairlineBorder),
        modifier = Modifier.defaultMinSize(minHeight = 48.dp),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            if (leading != null) {
                CompositionLocalProvider(
                    LocalContentColor provides if (selected) tokens.primaryBtnText else colors.text,
                ) {
                    leading()
                }
            }
            Text(
                text = label,
                color = if (selected) tokens.primaryBtnText else colors.text,
                style = MaterialTheme.typography.labelLarge,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                maxLines = 1,
                softWrap = false,
            )
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
internal fun ModelRoleEditorSheet(
    request: ModelRoleEditorRequest,
    hostState: HostState,
    saving: Boolean,
    onSave: (Map<String, ModelRoleConfig>) -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    val existing = request.existingRole
    val resolvedRoles = remember(hostState) { effectiveResolvedRolesForHost(hostState) }
    val existingNames = remember(resolvedRoles) {
        resolvedRoles.map { ModelRoleRules.normalizeRoleName(it.name) }.toSet()
    }

    // Strictly restrict model/harness choices to the 5 structured harnesses (never PTY).
    val structuredHarnesses: List<HarnessInfo> = remember(hostState.harnesses) {
        val byKind = hostState.harnesses
            .filter { ModelRoleRules.isStructuredHarness(it.kind) }
            .associateBy { it.kind.trim().lowercase() }
        ModelRoleRules.structuredHarnessKinds.map { kind ->
            byKind[kind] ?: HarnessInfo(
                kind = kind,
                displayName = harnessShortName(kind),
                available = false,
            )
        }
    }

    var roleSlug by remember(request) {
        mutableStateOf(existing?.name?.trim()?.lowercase().orEmpty())
    }
    var selectedHarness by remember(request) {
        val initial = existing?.target?.harness?.trim()?.lowercase().orEmpty()
            .takeIf { ModelRoleRules.isStructuredHarness(it) }
            ?: structuredHarnesses.firstOrNull { it.available }?.kind?.trim()?.lowercase()
            ?: ProtocolConstants.HARNESS_CODEX
        mutableStateOf(initial)
    }
    var selectedModel by remember(request) {
        mutableStateOf(existing?.target?.model?.trim().orEmpty())
    }
    var selectedEffort by remember(request) {
        mutableStateOf(existing?.target?.effort?.trim()?.lowercase().orEmpty())
    }
    var selectedAccessMode by remember(request) {
        mutableStateOf(existing?.accessMode?.trim()?.lowercase().orEmpty())
    }
    var ephemeral by remember(request) {
        mutableStateOf(
            existing?.ephemeral ?: ModelRoleRules.defaultRoleEphemeral(roleSlug),
        )
    }
    var whenHint by remember(request) {
        mutableStateOf(existing?.whenHint?.trim().orEmpty())
    }
    var fallbacks by remember(request) {
        mutableStateOf(existing?.fallback.orEmpty())
    }
    var addingFallback by remember(request) { mutableStateOf(false) }
    var fbHarness by remember(request) {
        mutableStateOf(
            structuredHarnesses.firstOrNull { it.available && it.kind != selectedHarness }?.kind
                ?: structuredHarnesses.firstOrNull()?.kind
                ?: ProtocolConstants.HARNESS_CODEX,
        )
    }
    var fbModel by remember(request) { mutableStateOf("") }
    var fbEffort by remember(request) { mutableStateOf("") }
    var validationError by remember(request) { mutableStateOf<String?>(null) }

    val activeHarnessInfo = structuredHarnesses.firstOrNull {
        it.kind.equals(selectedHarness, ignoreCase = true)
    }

    val textFieldColors = OutlinedTextFieldDefaults.colors(
        focusedTextColor = colors.text,
        unfocusedTextColor = colors.text,
        focusedBorderColor = colors.accent,
        unfocusedBorderColor = colors.borderControl,
        focusedContainerColor = SkeinTheme.cardBg,
        unfocusedContainerColor = SkeinTheme.cardBg,
        cursorColor = colors.accent,
    )

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 18.dp, topEnd = 18.dp),
        containerColor = SkeinTheme.sheetBg,
        contentColor = colors.text,
        scrimColor = tokens.backdropScrim,
        dragHandle = { BottomSheetDefaults.DragHandle(color = colors.borderControl.copy(alpha = 0.7f)) },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(max = 640.dp)
                .navigationBarsPadding(),
        ) {
            // Pinned Header
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp, vertical = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = if (request.isNewCustom) {
                        skeinString(SkeinStr.settings_roles_editor_new_title)
                    } else {
                        skeinString(SkeinStr.settings_roles_editor_edit_title, existing?.name.orEmpty())
                    },
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.SemiBold,
                    color = colors.text,
                    modifier = Modifier.weight(1f),
                )
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.Close,
                    contentDescription = skeinString(SkeinStr.common_close),
                    onClick = onDismiss,
                    size = 32.dp,
                    iconSize = 16.dp,
                )
            }

            HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)

            // Scrollable Form Content
            Column(
                modifier = Modifier
                    .weight(1f, fill = false)
                    .fillMaxWidth()
                    .verticalScroll(rememberScrollState())
                    .padding(horizontal = 16.dp, vertical = 14.dp),
                verticalArrangement = Arrangement.spacedBy(16.dp),
            ) {
                if (validationError != null) {
                    Surface(
                        shape = RoundedCornerShape(10.dp),
                        color = tokens.statusFailed.copy(alpha = 0.12f),
                        border = BorderStroke(0.5.dp, tokens.statusFailed.copy(alpha = 0.4f)),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text(
                            text = validationError.orEmpty(),
                            color = tokens.statusFailed,
                            style = MaterialTheme.typography.bodySmall,
                            modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                        )
                    }
                }

                // Role slug input (new custom role only)
                if (request.isNewCustom) {
                    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Text(
                            text = skeinString(SkeinStr.settings_roles_editor_name_label),
                            style = MaterialTheme.typography.labelLarge,
                            fontWeight = FontWeight.Medium,
                            color = colors.text,
                        )
                        OutlinedTextField(
                            value = roleSlug,
                            onValueChange = { raw ->
                                roleSlug = raw.lowercase().take(ProtocolConstants.MAX_ROLE_NAME_LEN)
                                validationError = null
                            },
                            singleLine = true,
                            placeholder = {
                                Text(
                                    text = skeinString(SkeinStr.settings_roles_editor_name_hint),
                                    color = colors.textMuted,
                                )
                            },
                            colors = textFieldColors,
                            shape = RoundedCornerShape(12.dp),
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }

                // Primary Harness + Cross-Harness Model Picker
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(
                        text = skeinString(SkeinStr.settings_roles_editor_primary_section),
                        style = MaterialTheme.typography.labelLarge,
                        fontWeight = FontWeight.Medium,
                        color = colors.text,
                    )
                    FlowRow(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        structuredHarnesses.forEach { h ->
                            val isSel = selectedHarness.equals(h.kind, ignoreCase = true)
                            RoleFilterChip(
                                label = harnessShortName(h.kind),
                                selected = isSel,
                                onClick = {
                                    selectedHarness = h.kind.lowercase()
                                    if (h.models.none { it.id.equals(selectedModel, ignoreCase = true) }) {
                                        selectedModel = h.models.firstOrNull { it.default }?.id
                                            ?: h.models.firstOrNull()?.id
                                            ?: ""
                                    }
                                    validationError = null
                                },
                                leading = {
                                    BrandLogo(
                                        brand = resolveHarnessBrand(h.kind),
                                        size = 14.dp,
                                        contentDescription = null,
                                    )
                                },
                            )
                        }
                    }

                    // Live catalog models across structured harnesses (prioritize selected harness first)
                    val catalogModels = remember(structuredHarnesses, selectedHarness) {
                        val primaryModels = activeHarnessInfo?.models.orEmpty().map { selectedHarness to it }
                        val otherModels = structuredHarnesses
                            .filterNot { it.kind.equals(selectedHarness, ignoreCase = true) }
                            .flatMap { h -> h.models.take(3).map { h.kind.lowercase() to it } }
                        primaryModels + otherModels
                    }
                    if (catalogModels.isNotEmpty()) {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(12.dp))
                                .background(SkeinTheme.cardBg),
                        ) {
                            catalogModels.forEachIndexed { idx, (hKind, modelInfo) ->
                                val isChosen = selectedHarness.equals(hKind, ignoreCase = true) &&
                                    selectedModel.equals(modelInfo.id, ignoreCase = true)
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .defaultMinSize(minHeight = 48.dp)
                                        .clickable(role = Role.Button) {
                                            selectedHarness = hKind
                                            selectedModel = modelInfo.id
                                            validationError = null
                                        }
                                        .padding(horizontal = 12.dp, vertical = 10.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                                ) {
                                    CompositionLocalProvider(
                                        LocalContentColor provides if (isChosen) colors.accent else colors.textMuted,
                                    ) {
                                        BrandLogo(
                                            brand = resolveHarnessBrand(hKind),
                                            size = 15.dp,
                                            contentDescription = null,
                                        )
                                    }
                                    Column(modifier = Modifier.weight(1f)) {
                                        Text(
                                            text = modelInfo.displayName.ifBlank { modelInfo.id },
                                            style = MaterialTheme.typography.bodyMedium,
                                            fontWeight = if (isChosen) FontWeight.SemiBold else FontWeight.Normal,
                                            color = colors.text,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                        Text(
                                            text = "${harnessShortName(hKind)} · ${modelInfo.id}",
                                            style = SkeinTypographyTokens.monoSmall.copy(fontSize = 11.5.sp),
                                            color = colors.textMuted,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                    if (isChosen) {
                                        Icon(
                                            imageVector = Icons.Outlined.Check,
                                            contentDescription = null,
                                            tint = colors.accent,
                                            modifier = Modifier.size(18.dp),
                                        )
                                    }
                                }
                                if (idx < catalogModels.lastIndex) {
                                    HorizontalDivider(
                                        thickness = 0.5.dp,
                                        color = tokens.hairlineBorder,
                                        modifier = Modifier.padding(start = 37.dp),
                                    )
                                }
                            }
                        }
                    }

                    // Manual / custom Model ID field
                    OutlinedTextField(
                        value = selectedModel,
                        onValueChange = { selectedModel = it.trimStart() },
                        singleLine = true,
                        label = { Text(skeinString(SkeinStr.settings_roles_editor_model_label)) },
                        placeholder = {
                            Text(
                                text = skeinString(SkeinStr.settings_roles_editor_custom_model_placeholder),
                                color = colors.textMuted,
                            )
                        },
                        colors = textFieldColors,
                        shape = RoundedCornerShape(12.dp),
                        modifier = Modifier.fillMaxWidth(),
                    )
                }

                // Reasoning Effort chips
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(
                        text = skeinString(SkeinStr.settings_roles_editor_effort_label),
                        style = MaterialTheme.typography.labelLarge,
                        fontWeight = FontWeight.Medium,
                        color = colors.text,
                    )
                    FlowRow(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        ModelRoleRules.effortOptions.forEach { eff ->
                            val label = if (eff.isEmpty()) {
                                skeinString(SkeinStr.settings_roles_editor_effort_default)
                            } else {
                                eff
                            }
                            RoleFilterChip(
                                label = label,
                                selected = selectedEffort == eff,
                                onClick = { selectedEffort = eff },
                            )
                        }
                    }
                }

                // Access Mode chips
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(
                        text = skeinString(SkeinStr.settings_roles_editor_access_label),
                        style = MaterialTheme.typography.labelLarge,
                        fontWeight = FontWeight.Medium,
                        color = colors.text,
                    )
                    FlowRow(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        ModelRoleRules.accessModeOptions.forEach { mode ->
                            val label = if (mode.isEmpty()) {
                                skeinString(SkeinStr.settings_roles_editor_access_default)
                            } else {
                                mode
                            }
                            RoleFilterChip(
                                label = label,
                                selected = selectedAccessMode == mode,
                                onClick = { selectedAccessMode = mode },
                            )
                        }
                    }
                }

                // Ephemeral session toggle
                Surface(
                    shape = RoundedCornerShape(12.dp),
                    color = SkeinTheme.cardBg,
                    border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .defaultMinSize(minHeight = 56.dp)
                            .clickable(role = Role.Switch) { ephemeral = !ephemeral }
                            .padding(horizontal = 12.dp, vertical = 10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        Column(modifier = Modifier.weight(1f)) {
                            Text(
                                text = skeinString(SkeinStr.settings_roles_editor_ephemeral_title),
                                style = MaterialTheme.typography.bodyMedium,
                                fontWeight = FontWeight.Medium,
                                color = colors.text,
                            )
                            Text(
                                text = skeinString(SkeinStr.settings_roles_editor_ephemeral_subtitle),
                                style = MaterialTheme.typography.bodySmall,
                                color = colors.textMuted,
                            )
                        }
                        SkeinSwitch(
                            checked = ephemeral,
                            onCheckedChange = { ephemeral = it },
                        )
                    }
                }

                // Routing hint (when)
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(
                            text = skeinString(SkeinStr.settings_roles_editor_when_label),
                            style = MaterialTheme.typography.labelLarge,
                            fontWeight = FontWeight.Medium,
                            color = colors.text,
                        )
                        Text(
                            text = "${whenHint.length}/${ProtocolConstants.MAX_ROLE_WHEN_RUNES}",
                            style = SkeinTypographyTokens.monoSmall,
                            color = colors.textMuted,
                        )
                    }
                    OutlinedTextField(
                        value = whenHint,
                        onValueChange = { whenHint = it.take(ProtocolConstants.MAX_ROLE_WHEN_RUNES) },
                        maxLines = 3,
                        placeholder = {
                            Text(
                                text = skeinString(SkeinStr.settings_roles_editor_when_placeholder),
                                color = colors.textMuted,
                            )
                        },
                        colors = textFieldColors,
                        shape = RoundedCornerShape(12.dp),
                        modifier = Modifier.fillMaxWidth(),
                    )
                }

                // Fallback Targets section
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(
                            text = skeinString(SkeinStr.settings_roles_editor_fallback_section),
                            style = MaterialTheme.typography.labelLarge,
                            fontWeight = FontWeight.Medium,
                            color = colors.text,
                        )
                        if (fallbacks.size < ProtocolConstants.MAX_ROLE_FALLBACKS && !addingFallback) {
                            TextButton(
                                onClick = { addingFallback = true },
                                modifier = Modifier.defaultMinSize(minHeight = 48.dp),
                            ) {
                                Icon(
                                    imageVector = Icons.Outlined.Add,
                                    contentDescription = null,
                                    tint = colors.accent,
                                    modifier = Modifier.size(16.dp),
                                )
                                Spacer(Modifier.width(4.dp))
                                Text(
                                    text = skeinString(SkeinStr.settings_roles_editor_fallback_add),
                                    color = colors.accent,
                                )
                            }
                        }
                    }

                    if (fallbacks.isEmpty() && !addingFallback) {
                        Text(
                            text = skeinString(SkeinStr.settings_roles_editor_fallback_empty),
                            style = MaterialTheme.typography.bodySmall,
                            color = colors.textMuted,
                        )
                    }

                    fallbacks.forEachIndexed { idx, fb ->
                        Surface(
                            shape = RoundedCornerShape(10.dp),
                            color = SkeinTheme.cardBg,
                            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .defaultMinSize(minHeight = 48.dp)
                                    .padding(start = 12.dp, end = 4.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                CompositionLocalProvider(LocalContentColor provides colors.textMuted) {
                                    BrandLogo(
                                        brand = resolveHarnessBrand(fb.harness),
                                        size = 14.dp,
                                        contentDescription = null,
                                    )
                                }
                                Text(
                                    text = listOf(
                                        harnessShortName(fb.harness),
                                        fb.model.trim(),
                                        fb.effort.trim(),
                                    ).filter { it.isNotEmpty() }.joinToString(" · "),
                                    style = SkeinTypographyTokens.monoSmall.copy(fontSize = 12.sp),
                                    color = colors.text,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f),
                                )
                                Box(
                                    modifier = Modifier
                                        .size(48.dp)
                                        .clip(CircleShape)
                                        .clickable(role = Role.Button) {
                                            fallbacks = fallbacks.toMutableList().also { it.removeAt(idx) }
                                        },
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Icon(
                                        imageVector = Icons.Outlined.Close,
                                        contentDescription = skeinString(SkeinStr.settings_roles_editor_fallback_remove),
                                        tint = colors.textMuted,
                                        modifier = Modifier.size(16.dp),
                                    )
                                }
                            }
                        }
                    }

                    if (addingFallback) {
                        Surface(
                            shape = RoundedCornerShape(12.dp),
                            color = SkeinTheme.cardBg,
                            border = BorderStroke(0.5.dp, colors.accent.copy(alpha = 0.4f)),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(12.dp),
                                verticalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                FlowRow(
                                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                                    verticalArrangement = Arrangement.spacedBy(6.dp),
                                ) {
                                    structuredHarnesses.forEach { h ->
                                        RoleFilterChip(
                                            label = harnessShortName(h.kind),
                                            selected = fbHarness.equals(h.kind, ignoreCase = true),
                                            onClick = {
                                                fbHarness = h.kind.lowercase()
                                                fbModel = h.models.firstOrNull { it.default }?.id
                                                    ?: h.models.firstOrNull()?.id
                                                    ?: ""
                                            },
                                        )
                                    }
                                }
                                OutlinedTextField(
                                    value = fbModel,
                                    onValueChange = { fbModel = it.trimStart() },
                                    singleLine = true,
                                    placeholder = {
                                        Text(
                                            text = skeinString(SkeinStr.settings_roles_editor_custom_model_placeholder),
                                            color = colors.textMuted,
                                        )
                                    },
                                    colors = textFieldColors,
                                    shape = RoundedCornerShape(10.dp),
                                    modifier = Modifier.fillMaxWidth(),
                                )
                                FlowRow(
                                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                                    verticalArrangement = Arrangement.spacedBy(6.dp),
                                ) {
                                    ModelRoleRules.effortOptions.forEach { eff ->
                                        RoleFilterChip(
                                            label = if (eff.isEmpty()) skeinString(SkeinStr.settings_roles_editor_effort_default) else eff,
                                            selected = fbEffort == eff,
                                            onClick = { fbEffort = eff },
                                        )
                                    }
                                }
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.End,
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    TextButton(
                                        onClick = { addingFallback = false },
                                        modifier = Modifier.defaultMinSize(minHeight = 48.dp),
                                    ) {
                                        Text(
                                            text = skeinString(SkeinStr.settings_roles_editor_cancel),
                                            color = colors.textMuted,
                                        )
                                    }
                                    Spacer(Modifier.width(Space1))
                                    Button(
                                        onClick = {
                                            if (ModelRoleRules.isStructuredHarness(fbHarness)) {
                                                fallbacks = (fallbacks + ModelRoleTarget(
                                                    harness = fbHarness,
                                                    model = fbModel.trim(),
                                                    effort = fbEffort,
                                                ).normalized()).take(ProtocolConstants.MAX_ROLE_FALLBACKS)
                                                fbModel = ""
                                                fbEffort = ""
                                                addingFallback = false
                                            }
                                        },
                                        colors = skeinPrimaryButtonColors(),
                                        shape = RoundedCornerShape(10.dp),
                                        modifier = Modifier.defaultMinSize(minHeight = 48.dp),
                                    ) {
                                        Text(skeinString(SkeinStr.settings_roles_editor_fallback_add))
                                    }
                                }
                            }
                        }
                    }
                }
            }

            HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)

            // Pinned Action Footer (>= 48.dp touch targets)
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp, vertical = 12.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(Space2),
            ) {
                if (!request.isNewCustom && existing != null && existing.builtin && existing.configured) {
                    TextButton(
                        onClick = {
                            val nextMap = ModelRoleRules.toConfigMap(resolvedRoles)
                            nextMap.remove(ModelRoleRules.normalizeRoleName(existing.name))
                            onSave(nextMap)
                            onDismiss()
                        },
                        enabled = !saving,
                        modifier = Modifier.defaultMinSize(minHeight = 48.dp),
                    ) {
                        Text(
                            text = skeinString(SkeinStr.settings_roles_editor_clear),
                            color = colors.badgeDeletion,
                        )
                    }
                }
                Spacer(Modifier.weight(1f))
                OutlinedButton(
                    onClick = onDismiss,
                    enabled = !saving,
                    colors = skeinOutlinedButtonColors(),
                    shape = RoundedCornerShape(10.dp),
                    modifier = Modifier.defaultMinSize(minHeight = 48.dp),
                ) {
                    Text(skeinString(SkeinStr.settings_roles_editor_cancel))
                }
                val invalidNameMsg = skeinString(SkeinStr.settings_roles_editor_name_invalid)
                val duplicateNameMsg = skeinString(SkeinStr.settings_roles_editor_name_duplicate)
                val harnessReqMsg = skeinString(SkeinStr.settings_roles_editor_harness_required)
                Button(
                    onClick = {
                        val finalSlug = ModelRoleRules.normalizeRoleName(
                            if (request.isNewCustom) roleSlug else existing?.name.orEmpty(),
                        )
                        if (request.isNewCustom) {
                            if (!ModelRoleRules.isValidRoleName(finalSlug)) {
                                validationError = invalidNameMsg
                                return@Button
                            }
                            if (finalSlug in existingNames || ModelRoleRules.isBuiltinRole(finalSlug)) {
                                validationError = duplicateNameMsg
                                return@Button
                            }
                        }
                        if (!ModelRoleRules.isStructuredHarness(selectedHarness)) {
                            validationError = harnessReqMsg
                            return@Button
                        }
                        val nextMap = ModelRoleRules.toConfigMap(resolvedRoles)
                        nextMap[finalSlug] = ModelRoleConfig(
                            harness = selectedHarness.trim().lowercase(),
                            model = selectedModel.trim(),
                            effort = selectedEffort.trim().lowercase(),
                            accessMode = selectedAccessMode.trim().lowercase(),
                            whenHint = whenHint.trim().take(ProtocolConstants.MAX_ROLE_WHEN_RUNES),
                            ephemeral = ephemeral,
                            fallback = fallbacks.take(ProtocolConstants.MAX_ROLE_FALLBACKS),
                        )
                        onSave(nextMap)
                        onDismiss()
                    },
                    enabled = !saving,
                    colors = skeinPrimaryButtonColors(),
                    shape = RoundedCornerShape(10.dp),
                    modifier = Modifier.defaultMinSize(minHeight = 48.dp),
                ) {
                    Text(
                        text = skeinString(
                            if (saving) SkeinStr.settings_roles_editor_saving else SkeinStr.settings_roles_editor_save,
                        ),
                    )
                }
            }
        }
    }
}

@Composable
private fun builtinRoleDescription(slug: String): String = when (slug.trim().lowercase()) {
    ProtocolConstants.ROLE_BUILTIN_DEFAULT -> skeinString(SkeinStr.settings_roles_desc_default)
    ProtocolConstants.ROLE_BUILTIN_FAST -> skeinString(SkeinStr.settings_roles_desc_fast)
    ProtocolConstants.ROLE_BUILTIN_REVIEW -> skeinString(SkeinStr.settings_roles_desc_review)
    ProtocolConstants.ROLE_BUILTIN_PLAN -> skeinString(SkeinStr.settings_roles_desc_plan)
    else -> ""
}

@Composable
private fun unavailableReasonLabel(reason: String): String = when (reason.trim().lowercase()) {
    ProtocolConstants.ROLE_UNAVAILABLE_NOT_CONFIGURED -> skeinString(SkeinStr.settings_roles_unconfigured)
    ProtocolConstants.ROLE_UNAVAILABLE_HARNESS_UNAVAILABLE -> skeinString(SkeinStr.settings_roles_reason_harness_unavailable)
    ProtocolConstants.ROLE_UNAVAILABLE_MODEL_NOT_FOUND, "model_unavailable" -> skeinString(SkeinStr.settings_roles_reason_model_unavailable)
    ProtocolConstants.ROLE_UNAVAILABLE_EFFORT_UNSUPPORTED -> skeinString(SkeinStr.settings_roles_reason_effort_unsupported)
    "unsupported_harness" -> skeinString(SkeinStr.settings_roles_reason_unsupported_harness)
    else -> skeinString(SkeinStr.settings_roles_unavailable)
}
