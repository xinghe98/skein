package io.github.xinghe98.skein.ui.screens

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.animateContentSize
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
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
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowRight
import androidx.compose.material.icons.filled.Star
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.DeleteOutline
import androidx.compose.material.icons.outlined.Hub
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.StarBorder
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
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
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.resolve
import io.github.xinghe98.skein.platform.platformInteractiveSwipeBackEnabled
import io.github.xinghe98.skein.ui.components.IosSwipeBackDismissBox
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.HarnessInfo
import io.github.xinghe98.skein.protocol.HarnessRegistry
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.ModelInfo
import io.github.xinghe98.skein.protocol.ModelRoleConfig
import io.github.xinghe98.skein.protocol.ModelRoleRules
import io.github.xinghe98.skein.protocol.ModelRoleTarget
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ResolvedModelRole
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.BrandLogo
import io.github.xinghe98.skein.ui.components.SheetSearchBar
import io.github.xinghe98.skein.ui.components.SkeinActionPill
import io.github.xinghe98.skein.ui.components.SkeinCompactSurface
import io.github.xinghe98.skein.ui.components.SkeinIconTile
import io.github.xinghe98.skein.ui.components.SkeinSectionHeader
import io.github.xinghe98.skein.ui.components.SkeinSegmentedGroup
import io.github.xinghe98.skein.ui.components.SkeinSegmentedRow
import io.github.xinghe98.skein.ui.components.SkeinSlidingPillBar
import io.github.xinghe98.skein.ui.components.SkeinSwitch
import io.github.xinghe98.skein.ui.components.SkeinTonalCircleButton
import io.github.xinghe98.skein.ui.components.buildUniqueLazyKeys
import io.github.xinghe98.skein.ui.components.harnessShortName
import io.github.xinghe98.skein.ui.components.localizedHarnessShortLabel
import io.github.xinghe98.skein.ui.components.localizedEffortLabel
import io.github.xinghe98.skein.ui.components.resolveHarnessBrand
import io.github.xinghe98.skein.ui.components.resolveModelBrand
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.skeinPressScale

internal const val ROLE_PICKER_TAB_STARRED: String = "starred"
private val ROLE_PICKER_LIST_HEIGHT = 280.dp

internal data class RoleCatalogModelEntry(
    val harnessKind: String,
    val model: ModelInfo,
    val available: Boolean,
)

private sealed interface RoleModelPickerTarget {
    data object None : RoleModelPickerTarget
    data object Primary : RoleModelPickerTarget
    data object FallbackAdd : RoleModelPickerTarget
    data class FallbackReplace(val index: Int) : RoleModelPickerTarget
}

internal fun buildStructuredRoleCatalog(harnesses: List<HarnessInfo>): List<HarnessInfo> =
    HarnessRegistry.effectiveStructuredHarnesses(harnesses)

internal fun findCatalogModel(
    harnesses: List<HarnessInfo>,
    harnessKind: String,
    modelId: String,
): ModelInfo? {
    val normHarness = harnessKind.trim().lowercase()
    val normModel = modelId.trim()
    if (normHarness.isEmpty() || normModel.isEmpty()) return null
    val harness = harnesses.firstOrNull { it.kind.trim().equals(normHarness, ignoreCase = true) }
        ?: return null
    return harness.models.firstOrNull { it.id == normModel }
        ?: harness.models.firstOrNull {
            it.id.equals(normModel, ignoreCase = true) ||
                it.displayName.trim().equals(normModel, ignoreCase = true)
        }
}

internal fun resolveRoleModelDisplayName(
    harnesses: List<HarnessInfo>,
    harnessKind: String,
    modelId: String,
): String {
    val trimmedId = modelId.trim()
    if (trimmedId.isEmpty()) return ""
    val matched = findCatalogModel(harnesses, harnessKind, trimmedId)
    return matched?.displayName?.trim()?.ifEmpty { matched.id.trim() } ?: trimmedId
}

internal fun resolveAvailableRoleEfforts(
    harnesses: List<HarnessInfo>,
    harnessKind: String,
    modelId: String,
): List<String> {
    val matched = findCatalogModel(harnesses, harnessKind, modelId) ?: return emptyList()
    return matched.efforts
        .map { it.trim().lowercase() }
        .filter { it.isNotEmpty() }
        .distinct()
}

internal fun reconcileRoleEffort(
    currentEffort: String,
    model: ModelInfo,
): String {
    val cur = currentEffort.trim().lowercase()
    if (cur.isEmpty() || model.efforts.isEmpty()) return ""
    val matched = model.efforts.firstOrNull { it.trim().equals(cur, ignoreCase = true) }
    return matched?.trim()?.lowercase().orEmpty()
}

internal fun matchesRoleModelQuery(
    model: ModelInfo,
    harnessKind: String,
    query: String,
): Boolean {
    val q = query.trim()
    if (q.isEmpty()) return true
    return model.displayName.contains(q, ignoreCase = true) ||
        model.id.contains(q, ignoreCase = true) ||
        model.provider.contains(q, ignoreCase = true) ||
        harnessKind.contains(q, ignoreCase = true) ||
        harnessShortName(harnessKind).contains(q, ignoreCase = true)
}

internal fun filterRoleCatalogModels(
    catalog: List<HarnessInfo>,
    activeTab: String,
    starredModels: Set<String>,
    searchQuery: String,
): List<RoleCatalogModelEntry> {
    val trimmedQ = searchQuery.trim()
    if (trimmedQ.isNotEmpty()) {
        val seenKeys = HashSet<String>()
        val orderedHarnesses = catalog.sortedByDescending { it.available }
        return orderedHarnesses.flatMap { hi ->
            val kind = hi.kind.trim().lowercase()
            hi.models.filter { mod ->
                val compoundKey = "$kind:${mod.id}"
                matchesRoleModelQuery(mod, kind, trimmedQ) &&
                    (mod.id.isBlank() || seenKeys.add(compoundKey))
            }.map { mod -> RoleCatalogModelEntry(kind, mod, hi.available) }
        }
    }
    if (activeTab == ROLE_PICKER_TAB_STARRED) {
        val seenKeys = HashSet<String>()
        return catalog.flatMap { hi ->
            val kind = hi.kind.trim().lowercase()
            hi.models.filter { mod ->
                val compoundKey = "$kind:${mod.id}"
                (compoundKey in starredModels || mod.id in starredModels) &&
                    (mod.id.isBlank() || seenKeys.add(compoundKey))
            }.map { mod -> RoleCatalogModelEntry(kind, mod, hi.available) }
        }
    }
    val viewingHarness = catalog.firstOrNull { it.kind.equals(activeTab, ignoreCase = true) }
        ?: return emptyList()
    val kind = viewingHarness.kind.trim().lowercase()
    val seenIds = HashSet<String>()
    return viewingHarness.models
        .filter { mod -> mod.id.isBlank() || seenIds.add(mod.id) }
        .map { mod -> RoleCatalogModelEntry(kind, mod, viewingHarness.available) }
}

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
                                SkeinActionPill(
                                    label = skeinString(SkeinStr.settings_roles_refresh),
                                    selected = false,
                                    enabled = isHostInteractive && !isLoading,
                                    onClick = { actions.onRefreshModelRoles(effectiveHostId, true) },
                                    leadingContent = {
                                        if (isLoading) {
                                            CircularProgressIndicator(
                                                modifier = Modifier.size(12.dp),
                                                strokeWidth = 1.5.dp,
                                                color = colors.accent,
                                            )
                                        } else {
                                            Icon(
                                                imageVector = Icons.Outlined.Refresh,
                                                contentDescription = null,
                                                modifier = Modifier.size(12.dp),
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

    if (targetHost == null || !isHostInteractive) {
        item(key = "cat-roles-no-host") {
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
    val builtinByName = resolvedRoles
        .filter { it.builtin }
        .associateBy { ModelRoleRules.canonicalRoleName(it.name) }
    val builtinList = ModelRoleRules.builtinRoleNames.map { slug ->
        builtinByName[slug]?.copy(name = slug) ?: ResolvedModelRole(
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
            dividerStartIndent = 60.dp,
        ) { idx, shape ->
            val role = builtinList[idx]
            ModelRoleRowItem(
                role = role,
                harnesses = targetHost.harnesses,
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

    // Custom Roles section (add-role row folded into group, matching Projects & Hosts)
    item(key = "cat-roles-custom-header") {
        SkeinSectionHeader(title = skeinString(SkeinStr.settings_roles_custom_section))
    }
    item(key = "cat-roles-custom-group") {
        val colors = SkeinTheme.colors
        val canAddMore = customList.size < ProtocolConstants.MAX_CUSTOM_ROLES && !uiState.modelRolesSaving
        val rowCount = customList.size.coerceAtLeast(1) + 1
        SkeinSegmentedGroup(
            count = rowCount,
            outerRadius = 16.dp,
            dividerStartIndent = 60.dp,
        ) { idx, shape ->
            when {
                customList.isEmpty() && idx == 0 -> SkeinSegmentedRow(shape = shape) {
                    Text(
                        text = skeinString(SkeinStr.settings_roles_custom_empty),
                        style = MaterialTheme.typography.bodyMedium,
                        color = colors.textMuted,
                    )
                }

                idx == rowCount - 1 -> SkeinSegmentedRow(
                    shape = shape,
                    onClick = if (canAddMore) {
                        {
                            onEditRole(
                                ModelRoleEditorRequest(
                                    hostId = effectiveHostId,
                                    existingRole = null,
                                    isNewCustom = true,
                                ),
                            )
                        }
                    } else {
                        null
                    },
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .alpha(if (canAddMore) 1f else 0.46f),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        SkeinIconTile(
                            icon = Icons.Outlined.Add,
                            tint = colors.activeControlTint,
                        )
                        Text(
                            text = skeinString(SkeinStr.settings_roles_add_custom),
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
                    val role = customList[idx]
                    ModelRoleRowItem(
                        role = role,
                        harnesses = targetHost.harnesses,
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
                            nextMap.remove(ModelRoleRules.canonicalRoleName(role.name))
                            actions.onSaveModelRoles(effectiveHostId, nextMap)
                        },
                    )
                }
            }
        }
    }
}

@Composable
private fun ModelRoleRowItem(
    role: ResolvedModelRole,
    harnesses: List<HarnessInfo>,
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
    val matchedModel = remember(harnesses, harnessKey, activeTarget.model) {
        findCatalogModel(harnesses, harnessKey, activeTarget.model)
    }
    val resolvedModelDisplay = remember(harnesses, harnessKey, activeTarget.model) {
        resolveRoleModelDisplayName(harnesses, harnessKey, activeTarget.model)
    }
    val effortDisplay = if (activeTarget.effort.isNotBlank()) {
        localizedEffortLabel(activeTarget.effort)
    } else {
        ""
    }
    val bindingSummary = if (!role.configured || harnessKey.isEmpty()) {
        ""
    } else {
        buildList {
            if (resolvedModelDisplay.isNotEmpty()) add(resolvedModelDisplay)
            add(harnessShortName(harnessKey))
            if (effortDisplay.isNotEmpty()) add(effortDisplay)
        }.joinToString(" · ")
    }

    SkeinSegmentedRow(
        shape = shape,
        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp),
        onClick = if (enabled) onClick else null,
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Box(
                modifier = Modifier
                    .size(34.dp)
                    .clip(RoundedCornerShape(9.dp))
                    .background(SkeinTheme.chipBg),
                contentAlignment = Alignment.Center,
            ) {
                if (role.configured && harnessKey.isNotEmpty()) {
                    CompositionLocalProvider(LocalContentColor provides colors.text) {
                        BrandLogo(
                            brand = resolveModelBrand(
                                modelId = activeTarget.model,
                                displayName = matchedModel?.displayName.orEmpty(),
                                provider = matchedModel?.provider.orEmpty(),
                                harness = harnessKey,
                            ),
                            size = 18.dp,
                            contentDescription = resolvedModelDisplay.ifBlank { harnessShortName(harnessKey) },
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
                    style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.sp),
                    fontWeight = if (role.configured) FontWeight.Medium else FontWeight.Normal,
                    color = if (role.configured) colors.text else colors.textMuted,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }

            if (showDelete && onDelete != null) {
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.DeleteOutline,
                    contentDescription = skeinString(SkeinStr.settings_roles_editor_delete),
                    onClick = onDelete,
                    enabled = enabled,
                    size = 30.dp,
                    iconSize = 15.dp,
                    containerColor = lerp(colors.surfaceInset, tokens.statusFailed, 0.14f),
                    contentColor = tokens.statusFailed,
                )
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
    SkeinActionPill(
        label = label,
        selected = selected,
        onClick = onClick,
        leadingContent = leading,
    )
}

@Composable
private fun RoleSheetActionPill(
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

@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
internal fun ModelRoleEditorSheet(
    request: ModelRoleEditorRequest,
    hostState: HostState,
    saving: Boolean,
    starredModels: Set<String> = emptySet(),
    isRefreshingModels: (harness: String) -> Boolean = { false },
    onRefreshModels: (harness: String, force: Boolean) -> Unit = { _, _ -> },
    onToggleStarredModel: (modelKey: String) -> Unit = {},
    onSave: (Map<String, ModelRoleConfig>) -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    val existing = request.existingRole
    val resolvedRoles = remember(hostState) { effectiveResolvedRolesForHost(hostState) }
    val existingNames = remember(resolvedRoles) {
        resolvedRoles.map { ModelRoleRules.canonicalRoleName(it.name) }.toSet()
    }

    // Strictly restrict model/harness choices to the 5 structured harnesses (never PTY).
    val structuredHarnesses: List<HarnessInfo> = remember(hostState.harnesses) {
        buildStructuredRoleCatalog(hostState.harnesses)
    }
    val isHostConnected = hostState.isLive || hostState.host.connected

    var roleSlug by remember(request) {
        mutableStateOf(existing?.name?.trim()?.lowercase().orEmpty())
    }
    var selectedHarness by remember(request) {
        val initial = existing?.takeIf { it.configured }?.target?.harness?.trim()?.lowercase().orEmpty()
            .takeIf { ModelRoleRules.isStructuredHarness(it) }
            .orEmpty()
        mutableStateOf(initial)
    }
    var selectedModel by remember(request) {
        mutableStateOf(existing?.takeIf { it.configured }?.target?.model?.trim().orEmpty())
    }
    var selectedEffort by remember(request) {
        mutableStateOf(existing?.takeIf { it.configured }?.target?.effort?.trim()?.lowercase().orEmpty())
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
    var validationError by remember(request) { mutableStateOf<String?>(null) }

    var pickerTarget by remember(request) {
        mutableStateOf<RoleModelPickerTarget>(RoleModelPickerTarget.None)
    }
    val defaultPickerHarness = selectedHarness
        .takeIf { ModelRoleRules.isStructuredHarness(it) }
        ?: structuredHarnesses.firstOrNull { it.available }?.kind
        ?: ProtocolConstants.HARNESS_CODEX
    var pickerTab by remember(request) { mutableStateOf(defaultPickerHarness) }
    var lastPickerHarnessTab by remember(request) { mutableStateOf(defaultPickerHarness) }
    var pickerSearchQuery by remember(request) { mutableStateOf("") }
    val autoRefreshedKeys = remember(hostState.host.id) { mutableSetOf<String>() }

    val openPicker: (RoleModelPickerTarget) -> Unit = { target ->
        val initialHarness = when (target) {
            RoleModelPickerTarget.Primary ->
                selectedHarness.takeIf { ModelRoleRules.isStructuredHarness(it) }
                    ?: structuredHarnesses.firstOrNull { it.available }?.kind
                    ?: ProtocolConstants.HARNESS_CODEX

            RoleModelPickerTarget.FallbackAdd ->
                structuredHarnesses.firstOrNull { it.available && !it.kind.equals(selectedHarness, ignoreCase = true) }?.kind
                    ?: selectedHarness.takeIf { ModelRoleRules.isStructuredHarness(it) }
                    ?: structuredHarnesses.firstOrNull { it.available }?.kind
                    ?: ProtocolConstants.HARNESS_CODEX

            is RoleModelPickerTarget.FallbackReplace ->
                fallbacks.getOrNull(target.index)?.harness?.trim()?.lowercase()
                    ?.takeIf { ModelRoleRules.isStructuredHarness(it) }
                    ?: structuredHarnesses.firstOrNull { it.available }?.kind
                    ?: ProtocolConstants.HARNESS_CODEX

            RoleModelPickerTarget.None -> lastPickerHarnessTab
        }
        lastPickerHarnessTab = initialHarness
        pickerTab = initialHarness
        pickerSearchQuery = ""
        pickerTarget = target
    }

    // Auto-populate the currently bound harness catalog on Page 1 so DisplayName & efforts resolve live.
    LaunchedEffect(hostState.host.id, isHostConnected, selectedHarness, hostState.harnesses) {
        if (!isHostConnected || hostState.host.id.isBlank()) return@LaunchedEffect
        if (selectedHarness.isNotEmpty() && ModelRoleRules.isStructuredHarness(selectedHarness)) {
            val info = structuredHarnesses.firstOrNull { it.kind.equals(selectedHarness, ignoreCase = true) }
            if (info != null && info.available && info.models.isEmpty() && info.catalogStatus.trim().isEmpty()) {
                val key = "${hostState.host.id}:${info.kind}"
                if (autoRefreshedKeys.add(key) && !isRefreshingModels(info.kind)) {
                    onRefreshModels(info.kind, false)
                }
            }
        }
    }

    // Auto-populate models on Page 2 when opening an empty available harness tab or searching across harnesses.
    LaunchedEffect(hostState.host.id, isHostConnected, pickerTarget, pickerTab, pickerSearchQuery, hostState.harnesses) {
        if (pickerTarget == RoleModelPickerTarget.None || !isHostConnected || hostState.host.id.isBlank()) {
            return@LaunchedEffect
        }
        if (hostState.harnesses.isEmpty()) {
            val allKey = "${hostState.host.id}:*"
            if (autoRefreshedKeys.add(allKey) && !isRefreshingModels("")) {
                onRefreshModels("", false)
            }
            return@LaunchedEffect
        }
        if (pickerSearchQuery.trim().isNotEmpty()) {
            structuredHarnesses.forEach { hi ->
                if (hi.available && hi.models.isEmpty() && hi.catalogStatus.trim().isEmpty()) {
                    val key = "${hostState.host.id}:${hi.kind}"
                    if (autoRefreshedKeys.add(key) && !isRefreshingModels(hi.kind)) {
                        onRefreshModels(hi.kind, false)
                    }
                }
            }
            return@LaunchedEffect
        }
        if (pickerTab != ROLE_PICKER_TAB_STARRED) {
            val tabInfo = structuredHarnesses.firstOrNull { it.kind == pickerTab } ?: return@LaunchedEffect
            if (tabInfo.available && tabInfo.models.isEmpty() && tabInfo.catalogStatus.trim().isEmpty()) {
                val tabKey = "${hostState.host.id}:${tabInfo.kind}"
                if (autoRefreshedKeys.add(tabKey) && !isRefreshingModels(tabInfo.kind)) {
                    onRefreshModels(tabInfo.kind, false)
                }
            }
        }
    }

    val matchedPrimaryModel = remember(structuredHarnesses, selectedHarness, selectedModel) {
        findCatalogModel(structuredHarnesses, selectedHarness, selectedModel)
    }
    val primaryDisplayName = remember(structuredHarnesses, selectedHarness, selectedModel) {
        resolveRoleModelDisplayName(structuredHarnesses, selectedHarness, selectedModel)
    }
    val supportedEfforts = remember(structuredHarnesses, selectedHarness, selectedModel) {
        resolveAvailableRoleEfforts(structuredHarnesses, selectedHarness, selectedModel)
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
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(max = 640.dp)
                .navigationBarsPadding()
                .animateContentSize(animationSpec = SkeinMotion.intSizeSpatialSpec(reducedMotion)),
        ) {
            AnimatedContent(
                targetState = pickerTarget,
                transitionSpec = {
                    val direction = when {
                        initialState == RoleModelPickerTarget.None && targetState != RoleModelPickerTarget.None -> 1
                        initialState != RoleModelPickerTarget.None && targetState == RoleModelPickerTarget.None -> -1
                        else -> 0
                    }
                    SkeinMotion.tabSwitchTransition(
                        direction = direction,
                        reducedMotion = reducedMotion,
                    )
                },
                label = "role-editor-pages",
            ) { activePage ->
                if (activePage == RoleModelPickerTarget.None) {
                    // Page 1: Role Configuration Form
                    Column(modifier = Modifier.fillMaxWidth()) {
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
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f),
                            )
                            SkeinTonalCircleButton(
                                icon = Icons.Outlined.Close,
                                contentDescription = skeinString(SkeinStr.common_close),
                                onClick = onDismiss,
                                size = 30.dp,
                                iconSize = 15.dp,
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

                            // Primary Model Selector Row (opens Page 2 composer-grade picker)
                            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                Text(
                                    text = skeinString(SkeinStr.settings_roles_editor_primary_section),
                                    style = MaterialTheme.typography.labelLarge,
                                    fontWeight = FontWeight.Medium,
                                    color = colors.text,
                                )
                                val primaryInteraction = remember { MutableInteractionSource() }
                                val hasPrimarySelection = ModelRoleRules.isStructuredHarness(selectedHarness)
                                Surface(
                                    onClick = { openPicker(RoleModelPickerTarget.Primary) },
                                    interactionSource = primaryInteraction,
                                    shape = RoundedCornerShape(12.dp),
                                    color = SkeinTheme.cardBg,
                                    border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .skeinPressScale(primaryInteraction, pressedScale = 0.992f),
                                ) {
                                    Row(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .defaultMinSize(minHeight = 52.dp)
                                            .padding(horizontal = 14.dp, vertical = 10.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                                    ) {
                                        if (hasPrimarySelection) {
                                            CompositionLocalProvider(LocalContentColor provides colors.text) {
                                                BrandLogo(
                                                    brand = resolveModelBrand(
                                                        modelId = selectedModel,
                                                        displayName = matchedPrimaryModel?.displayName.orEmpty(),
                                                        provider = matchedPrimaryModel?.provider.orEmpty(),
                                                        harness = selectedHarness,
                                                    ),
                                                    size = 18.dp,
                                                    contentDescription = primaryDisplayName.ifBlank { harnessShortName(selectedHarness) },
                                                )
                                            }
                                            Column(
                                                modifier = Modifier.weight(1f),
                                                verticalArrangement = Arrangement.spacedBy(2.dp),
                                            ) {
                                                Text(
                                                    text = primaryDisplayName.ifBlank { harnessShortName(selectedHarness) },
                                                    style = MaterialTheme.typography.titleSmall,
                                                    fontWeight = FontWeight.SemiBold,
                                                    color = colors.text,
                                                    maxLines = 1,
                                                    overflow = TextOverflow.Ellipsis,
                                                )
                                                Row(
                                                    verticalAlignment = Alignment.CenterVertically,
                                                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                                                ) {
                                                    CompositionLocalProvider(LocalContentColor provides colors.textMuted) {
                                                        BrandLogo(
                                                            brand = resolveHarnessBrand(selectedHarness),
                                                            size = 12.dp,
                                                            alpha = 0.85f,
                                                        )
                                                    }
                                                    Text(
                                                        text = harnessShortName(selectedHarness),
                                                        style = MaterialTheme.typography.bodySmall,
                                                        color = colors.textMuted,
                                                        maxLines = 1,
                                                        overflow = TextOverflow.Ellipsis,
                                                    )
                                                }
                                            }
                                        } else {
                                            Icon(
                                                imageVector = Icons.Outlined.Hub,
                                                contentDescription = null,
                                                tint = colors.textMuted,
                                                modifier = Modifier.size(18.dp),
                                            )
                                            Text(
                                                text = skeinString(SkeinStr.settings_roles_choose_model_placeholder),
                                                style = MaterialTheme.typography.bodyMedium,
                                                color = colors.textMuted,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                                modifier = Modifier.weight(1f),
                                            )
                                        }
                                        Icon(
                                            imageVector = Icons.AutoMirrored.Outlined.KeyboardArrowRight,
                                            contentDescription = null,
                                            tint = colors.textMuted.copy(alpha = 0.72f),
                                            modifier = Modifier.size(19.dp),
                                        )
                                    }
                                }
                            }

                            // Reasoning Effort pills (dynamically driven by the selected model's catalog efforts)
                            if (supportedEfforts.isNotEmpty()) {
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
                                        val effortChoices = listOf("") + supportedEfforts
                                        effortChoices.forEach { eff ->
                                            val label = if (eff.isEmpty()) {
                                                skeinString(SkeinStr.settings_roles_editor_effort_default)
                                            } else {
                                                localizedEffortLabel(eff)
                                            }
                                            RoleFilterChip(
                                                label = label,
                                                selected = selectedEffort.equals(eff, ignoreCase = true),
                                                onClick = { selectedEffort = eff },
                                            )
                                        }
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
                                        RoleFilterChip(
                                            label = localizedRoleAccessModeLabel(mode),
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

                            // Fallback Targets section (pick/replace via Page 2 composer-grade picker)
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
                                    if (fallbacks.size < ProtocolConstants.MAX_ROLE_FALLBACKS) {
                                        SkeinActionPill(
                                            label = skeinString(SkeinStr.settings_roles_editor_fallback_add),
                                            selected = false,
                                            icon = Icons.Outlined.Add,
                                            onClick = { openPicker(RoleModelPickerTarget.FallbackAdd) },
                                        )
                                    }
                                }

                                if (fallbacks.isEmpty()) {
                                    Text(
                                        text = skeinString(SkeinStr.settings_roles_editor_fallback_empty),
                                        style = MaterialTheme.typography.bodySmall,
                                        color = colors.textMuted,
                                    )
                                }

                                fallbacks.forEachIndexed { idx, fb ->
                                    val fbMatched = findCatalogModel(structuredHarnesses, fb.harness, fb.model)
                                    val fbDisplay = resolveRoleModelDisplayName(
                                        structuredHarnesses,
                                        fb.harness,
                                        fb.model,
                                    ).ifBlank { harnessShortName(fb.harness) }
                                    val fbSub = buildList {
                                        add(harnessShortName(fb.harness))
                                        if (fb.effort.isNotBlank()) add(localizedEffortLabel(fb.effort))
                                    }.joinToString(" · ")
                                    Surface(
                                        onClick = { openPicker(RoleModelPickerTarget.FallbackReplace(idx)) },
                                        shape = RoundedCornerShape(10.dp),
                                        color = SkeinTheme.cardBg,
                                        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                                        modifier = Modifier.fillMaxWidth(),
                                    ) {
                                        Row(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .padding(horizontal = 12.dp, vertical = 9.dp),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                                        ) {
                                            CompositionLocalProvider(LocalContentColor provides colors.text) {
                                                BrandLogo(
                                                    brand = resolveModelBrand(
                                                        modelId = fb.model,
                                                        displayName = fbMatched?.displayName.orEmpty(),
                                                        provider = fbMatched?.provider.orEmpty(),
                                                        harness = fb.harness,
                                                    ),
                                                    size = 15.dp,
                                                    contentDescription = fbDisplay,
                                                )
                                            }
                                            Column(
                                                modifier = Modifier.weight(1f),
                                                verticalArrangement = Arrangement.spacedBy(1.dp),
                                            ) {
                                                Text(
                                                    text = fbDisplay,
                                                    style = MaterialTheme.typography.bodyMedium,
                                                    fontWeight = FontWeight.Medium,
                                                    color = colors.text,
                                                    maxLines = 1,
                                                    overflow = TextOverflow.Ellipsis,
                                                )
                                                Text(
                                                    text = fbSub,
                                                    style = MaterialTheme.typography.bodySmall,
                                                    color = colors.textMuted,
                                                    maxLines = 1,
                                                    overflow = TextOverflow.Ellipsis,
                                                )
                                            }
                                            SkeinTonalCircleButton(
                                                icon = Icons.Outlined.Close,
                                                contentDescription = skeinString(SkeinStr.settings_roles_editor_fallback_remove),
                                                onClick = {
                                                    fallbacks = fallbacks.toMutableList().also { it.removeAt(idx) }
                                                },
                                                size = 28.dp,
                                                iconSize = 14.dp,
                                                containerColor = tokens.secondaryBtnBg,
                                                contentColor = colors.textMuted,
                                            )
                                        }
                                    }
                                }
                            }
                        }

                        HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)

                        // Pinned Action Footer (aligned with SettingsActionPill height & density)
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 16.dp, vertical = 10.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(Space2),
                        ) {
                            if (!request.isNewCustom && existing != null && existing.builtin && existing.configured) {
                                RoleSheetActionPill(
                                    label = skeinString(SkeinStr.settings_roles_editor_clear),
                                    containerColor = lerp(colors.surfaceInset, tokens.statusFailed, 0.14f),
                                    contentColor = tokens.statusFailed,
                                    enabled = !saving,
                                    onClick = {
                                        val nextMap = ModelRoleRules.toConfigMap(resolvedRoles)
                                        nextMap.remove(ModelRoleRules.canonicalRoleName(existing.name))
                                        onSave(nextMap)
                                        onDismiss()
                                    },
                                )
                            }
                            Spacer(Modifier.weight(1f))
                            RoleSheetActionPill(
                                label = skeinString(SkeinStr.settings_roles_editor_cancel),
                                containerColor = tokens.secondaryBtnBg,
                                contentColor = colors.text,
                                enabled = !saving,
                                onClick = onDismiss,
                            )
                            val invalidNameMsg = skeinString(SkeinStr.settings_roles_editor_name_invalid)
                            val duplicateNameMsg = skeinString(SkeinStr.settings_roles_editor_name_duplicate)
                            val harnessReqMsg = skeinString(SkeinStr.settings_roles_editor_harness_required)
                            RoleSheetActionPill(
                                label = skeinString(
                                    if (saving) SkeinStr.settings_roles_editor_saving else SkeinStr.settings_roles_editor_save,
                                ),
                                containerColor = tokens.primaryBtnBg,
                                contentColor = tokens.primaryBtnText,
                                enabled = !saving,
                                onClick = {
                                    val finalSlug = ModelRoleRules.canonicalRoleName(
                                        if (request.isNewCustom) roleSlug else existing?.name.orEmpty(),
                                    )
                                    if (request.isNewCustom) {
                                        if (!ModelRoleRules.isValidRoleName(finalSlug)) {
                                            validationError = invalidNameMsg
                                            return@RoleSheetActionPill
                                        }
                                        if (finalSlug in existingNames || ModelRoleRules.isBuiltinRole(finalSlug)) {
                                            validationError = duplicateNameMsg
                                            return@RoleSheetActionPill
                                        }
                                    }
                                    if (!ModelRoleRules.isStructuredHarness(selectedHarness)) {
                                        validationError = harnessReqMsg
                                        return@RoleSheetActionPill
                                    }
                                    val finalEffort = if (matchedPrimaryModel != null) {
                                        reconcileRoleEffort(selectedEffort, matchedPrimaryModel)
                                    } else {
                                        selectedEffort.trim().lowercase()
                                    }
                                    val nextMap = ModelRoleRules.toConfigMap(resolvedRoles)
                                    nextMap[finalSlug] = ModelRoleConfig(
                                        harness = selectedHarness.trim().lowercase(),
                                        model = selectedModel.trim(),
                                        effort = finalEffort,
                                        accessMode = selectedAccessMode.trim().lowercase(),
                                        whenHint = whenHint.trim().take(ProtocolConstants.MAX_ROLE_WHEN_RUNES),
                                        ephemeral = ephemeral,
                                        fallback = fallbacks.take(ProtocolConstants.MAX_ROLE_FALLBACKS),
                                    )
                                    onSave(nextMap)
                                    onDismiss()
                                },
                            )
                        }
                    }
                } else {
                    // Page 2: Composer-Grade Searchable Model Picker (matches ModelEffortHarnessSheet)
                    val boundHarness = when (activePage) {
                        RoleModelPickerTarget.Primary -> selectedHarness
                        is RoleModelPickerTarget.FallbackReplace ->
                            fallbacks.getOrNull(activePage.index)?.harness.orEmpty()
                        RoleModelPickerTarget.FallbackAdd,
                        RoleModelPickerTarget.None,
                        -> ""
                    }
                    val boundModelId = when (activePage) {
                        RoleModelPickerTarget.Primary -> selectedModel
                        is RoleModelPickerTarget.FallbackReplace ->
                            fallbacks.getOrNull(activePage.index)?.model.orEmpty()
                        RoleModelPickerTarget.FallbackAdd,
                        RoleModelPickerTarget.None,
                        -> ""
                    }
                    IosSwipeBackDismissBox(
                        enabled = platformInteractiveSwipeBackEnabled,
                        gestureKey = activePage,
                        showBackdropScrim = false,
                        modifier = Modifier.fillMaxWidth(),
                        onBack = { pickerTarget = RoleModelPickerTarget.None },
                    ) {
                        RoleModelPickerPage(
                            title = skeinString(
                                if (activePage == RoleModelPickerTarget.Primary) {
                                    SkeinStr.settings_roles_pick_model
                                } else {
                                    SkeinStr.settings_roles_pick_fallback
                                },
                            ),
                            catalog = structuredHarnesses,
                            boundHarness = boundHarness,
                            boundModelId = boundModelId,
                            selectedTab = pickerTab,
                            lastHarnessTab = lastPickerHarnessTab,
                            searchQuery = pickerSearchQuery,
                            starredModels = starredModels,
                            isRefreshingForHarness = isRefreshingModels,
                            onSelectTab = { nextTab ->
                                if (nextTab != ROLE_PICKER_TAB_STARRED) {
                                    lastPickerHarnessTab = nextTab
                                }
                                pickerTab = nextTab
                                pickerSearchQuery = ""
                            },
                            onSearchQueryChanged = { pickerSearchQuery = it },
                            onToggleStarredModel = onToggleStarredModel,
                            onRefreshModels = { targetHarness ->
                                autoRefreshedKeys.remove("${hostState.host.id}:$targetHarness")
                                onRefreshModels(targetHarness, true)
                            },
                            onPickModel = { pickedHarness, pickedModel ->
                                when (activePage) {
                                    RoleModelPickerTarget.Primary -> {
                                        selectedHarness = pickedHarness.trim().lowercase()
                                        selectedModel = pickedModel.id.trim()
                                        selectedEffort = reconcileRoleEffort(selectedEffort, pickedModel)
                                        validationError = null
                                    }

                                    RoleModelPickerTarget.FallbackAdd -> {
                                        val candidate = ModelRoleTarget(
                                            harness = pickedHarness,
                                            model = pickedModel.id,
                                            effort = "",
                                        ).normalized()
                                        if (fallbacks.none {
                                                it.harness == candidate.harness &&
                                                    it.model.equals(candidate.model, ignoreCase = true)
                                            }
                                        ) {
                                            fallbacks = (fallbacks + candidate)
                                                .take(ProtocolConstants.MAX_ROLE_FALLBACKS)
                                        }
                                    }

                                    is RoleModelPickerTarget.FallbackReplace -> {
                                        val prevEffort = fallbacks.getOrNull(activePage.index)?.effort.orEmpty()
                                        val updated = ModelRoleTarget(
                                            harness = pickedHarness,
                                            model = pickedModel.id,
                                            effort = reconcileRoleEffort(prevEffort, pickedModel),
                                        ).normalized()
                                        fallbacks = fallbacks.toMutableList().also { list ->
                                            if (activePage.index in list.indices) {
                                                list[activePage.index] = updated
                                            }
                                        }
                                    }

                                    RoleModelPickerTarget.None -> Unit
                                }
                                pickerTarget = RoleModelPickerTarget.None
                            },
                            onBack = { pickerTarget = RoleModelPickerTarget.None },
                            onClose = onDismiss,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun RoleModelPickerPage(
    title: String,
    catalog: List<HarnessInfo>,
    boundHarness: String,
    boundModelId: String,
    selectedTab: String,
    lastHarnessTab: String,
    searchQuery: String,
    starredModels: Set<String>,
    isRefreshingForHarness: (harness: String) -> Boolean,
    onSelectTab: (String) -> Unit,
    onSearchQueryChanged: (String) -> Unit,
    onToggleStarredModel: (String) -> Unit,
    onRefreshModels: (harness: String) -> Unit,
    onPickModel: (harness: String, model: ModelInfo) -> Unit,
    onBack: () -> Unit,
    onClose: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val trimmedQ = searchQuery.trim()
    val isCrossHarnessSearch = trimmedQ.isNotEmpty()
    val activeRefreshTarget = if (isCrossHarnessSearch || selectedTab == ROLE_PICKER_TAB_STARRED) {
        ""
    } else {
        selectedTab
    }
    val isHeaderRefreshing = isRefreshingForHarness(activeRefreshTarget) ||
        (activeRefreshTarget.isNotEmpty() && catalog.firstOrNull { it.kind == activeRefreshTarget }?.catalogStatus.equals("loading", ignoreCase = true))

    Column(modifier = Modifier.fillMaxWidth()) {
        // Picker Header: Back + Title + Refresh + Close (matches ComposerSheets.kt)
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            SkeinTonalCircleButton(
                icon = Icons.AutoMirrored.Outlined.ArrowBack,
                contentDescription = skeinString(SkeinStr.where_back),
                onClick = onBack,
                size = 28.dp,
                iconSize = 15.dp,
            )
            Text(
                text = title,
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.SemiBold,
                color = colors.text,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            if (isHeaderRefreshing) {
                Surface(
                    modifier = Modifier.size(28.dp),
                    shape = CircleShape,
                    color = tokens.secondaryBtnBg,
                ) {
                    Box(contentAlignment = Alignment.Center) {
                        CircularProgressIndicator(
                            modifier = Modifier.size(14.dp),
                            strokeWidth = 2.dp,
                            color = colors.activeControlTint,
                        )
                    }
                }
            } else {
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.Refresh,
                    contentDescription = skeinString(SkeinStr.model_refresh_btn),
                    onClick = { onRefreshModels(activeRefreshTarget) },
                    size = 28.dp,
                    iconSize = 15.dp,
                )
            }
            SkeinTonalCircleButton(
                icon = Icons.Outlined.Close,
                contentDescription = skeinString(SkeinStr.common_close),
                onClick = onClose,
                size = 28.dp,
                iconSize = 15.dp,
            )
        }

        HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)

        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            // Icon-only Brand SkeinSlidingPillBar across structured harnesses (never PTY)
            val harnessLabels = catalog.map { localizedHarnessShortLabel(it.kind, it) }
            val inUseHarnessIdx = catalog.indexOfFirst { it.kind.equals(boundHarness, ignoreCase = true) }
            val currentHarnessIdx = catalog.indexOfFirst {
                it.kind == (if (selectedTab == ROLE_PICKER_TAB_STARRED) lastHarnessTab else selectedTab)
            }.coerceAtLeast(0)

            SkeinSlidingPillBar(
                labels = harnessLabels,
                selectedIndex = currentHarnessIdx,
                onSelect = { idx -> onSelectTab(catalog[idx].kind) },
                leadingIcons = catalog.map { hi ->
                    val isTabSelected = !isCrossHarnessSearch && selectedTab == hi.kind
                    val isInUse = hi.kind.equals(boundHarness, ignoreCase = true)
                    val slot: @Composable () -> Unit = {
                        BrandLogo(
                            harnessKind = hi.kind,
                            harnessInfo = hi,
                            size = 15.dp,
                            alpha = if (isTabSelected || isInUse) 1f else 0.72f,
                        )
                    }
                    slot
                },
                iconOnly = true,
                inUseIndex = inUseHarnessIdx,
                height = 28.dp,
                modifier = Modifier.alpha(
                    if (isCrossHarnessSearch || selectedTab == ROLE_PICKER_TAB_STARRED) 0.55f else 1f,
                ),
            )

            // Search Bar + Starred toggle pill
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                SheetSearchBar(
                    query = searchQuery,
                    placeholder = skeinString(SkeinStr.settings_roles_search_all_placeholder),
                    onQueryChanged = onSearchQueryChanged,
                    modifier = Modifier.weight(1f),
                )
                val isStarredActive = !isCrossHarnessSearch && selectedTab == ROLE_PICKER_TAB_STARRED
                SkeinActionPill(
                    label = skeinString(SkeinStr.model_tab_starred),
                    selected = isStarredActive,
                    icon = if (isStarredActive) Icons.Filled.Star else Icons.Outlined.StarBorder,
                    onClick = {
                        onSelectTab(
                            if (selectedTab == ROLE_PICKER_TAB_STARRED) {
                                lastHarnessTab
                            } else {
                                ROLE_PICKER_TAB_STARRED
                            },
                        )
                    },
                )
            }

            val tabOrder = remember(catalog) { listOf(ROLE_PICKER_TAB_STARRED) + catalog.map { it.kind } }

            // Fixed deterministic 280dp height catalog list prevents sheet height bounce
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(ROLE_PICKER_LIST_HEIGHT),
            ) {
                if (isCrossHarnessSearch) {
                    val searchEntries = remember(catalog, starredModels, trimmedQ) {
                        filterRoleCatalogModels(catalog, selectedTab, starredModels, trimmedQ)
                    }
                    val searchKeys = remember(searchEntries) {
                        buildUniqueLazyKeys(searchEntries) { idx, it ->
                            "role-search-${it.harnessKind}-${it.model.id.ifBlank { "idx-$idx" }}"
                        }
                    }
                    if (searchEntries.isEmpty()) {
                        RoleCatalogStatusPlaceholder(
                            message = skeinString(SkeinStr.settings_roles_no_matching_models),
                            detail = "",
                            accentColor = colors.textMuted,
                            onRefresh = { onRefreshModels("") },
                        )
                    } else {
                        LazyColumn(
                            modifier = Modifier.fillMaxSize(),
                            verticalArrangement = Arrangement.spacedBy(2.dp),
                        ) {
                            itemsIndexed(
                                items = searchEntries,
                                key = { idx, _ -> searchKeys[idx] },
                            ) { _, entry ->
                                val starKey = "${entry.harnessKind}:${entry.model.id}"
                                val isStarred = starKey in starredModels || entry.model.id in starredModels
                                val isSelected = entry.harnessKind.equals(boundHarness, ignoreCase = true) &&
                                    entry.model.id.equals(boundModelId, ignoreCase = true)
                                RoleModelPickerRow(
                                    harnessKind = entry.harnessKind,
                                    model = entry.model,
                                    showHarnessBadge = true,
                                    isSelected = isSelected,
                                    isStarred = isStarred,
                                    enabled = isSelected || entry.available,
                                    onToggleStar = { onToggleStarredModel(starKey) },
                                    onSelect = { onPickModel(entry.harnessKind, entry.model) },
                                )
                            }
                        }
                    }
                } else {
                    AnimatedContent(
                        targetState = selectedTab,
                        transitionSpec = {
                            val fromIdx = tabOrder.indexOf(initialState)
                            val toIdx = tabOrder.indexOf(targetState)
                            SkeinMotion.tabSwitchTransition(
                                direction = toIdx - fromIdx,
                                reducedMotion = reducedMotion,
                            )
                        },
                        label = "role-picker-catalog-tab",
                    ) { activeTab ->
                        if (activeTab == ROLE_PICKER_TAB_STARRED) {
                            val starredEntries = remember(catalog, starredModels) {
                                filterRoleCatalogModels(catalog, ROLE_PICKER_TAB_STARRED, starredModels, "")
                            }
                            val starredKeys = remember(starredEntries) {
                                buildUniqueLazyKeys(starredEntries) { idx, it ->
                                    "role-star-${it.harnessKind}-${it.model.id.ifBlank { "idx-$idx" }}"
                                }
                            }
                            if (starredEntries.isEmpty()) {
                                Column(
                                    modifier = Modifier.fillMaxSize(),
                                    verticalArrangement = Arrangement.Center,
                                    horizontalAlignment = Alignment.CenterHorizontally,
                                ) {
                                    Text(
                                        text = skeinString(SkeinStr.model_no_starred),
                                        color = colors.text,
                                        style = MaterialTheme.typography.titleMedium,
                                    )
                                    Spacer(modifier = Modifier.height(Space1))
                                    Text(
                                        text = skeinString(SkeinStr.model_no_starred_hint),
                                        color = colors.textMuted,
                                        style = MaterialTheme.typography.bodySmall,
                                    )
                                }
                            } else {
                                LazyColumn(
                                    modifier = Modifier.fillMaxSize(),
                                    verticalArrangement = Arrangement.spacedBy(2.dp),
                                ) {
                                    itemsIndexed(
                                        items = starredEntries,
                                        key = { idx, _ -> starredKeys[idx] },
                                    ) { _, entry ->
                                        val starKey = "${entry.harnessKind}:${entry.model.id}"
                                        val isSelected = entry.harnessKind.equals(boundHarness, ignoreCase = true) &&
                                            entry.model.id.equals(boundModelId, ignoreCase = true)
                                        RoleModelPickerRow(
                                            harnessKind = entry.harnessKind,
                                            model = entry.model,
                                            showHarnessBadge = true,
                                            isSelected = isSelected,
                                            isStarred = true,
                                            enabled = isSelected || entry.available,
                                            onToggleStar = { onToggleStarredModel(starKey) },
                                            onSelect = { onPickModel(entry.harnessKind, entry.model) },
                                        )
                                    }
                                }
                            }
                        } else {
                            val viewingHarness = catalog.firstOrNull { it.kind == activeTab }
                            if (viewingHarness != null) {
                                val status = viewingHarness.catalogStatus.trim().lowercase()
                                val isTabRefreshing = isRefreshingForHarness(viewingHarness.kind)
                                val entries = remember(catalog, activeTab) {
                                    filterRoleCatalogModels(catalog, activeTab, starredModels, "")
                                }
                                val entryKeys = remember(viewingHarness.kind, entries) {
                                    buildUniqueLazyKeys(entries) { idx, it ->
                                        "role-${viewingHarness.kind}-${it.model.id.ifBlank { "idx-$idx" }}"
                                    }
                                }
                                val hasStaleWarning = status == "error" &&
                                    viewingHarness.catalogError.isNotBlank() &&
                                    entries.isNotEmpty()
                                when {
                                    (isTabRefreshing || status == "loading") && entries.isEmpty() -> {
                                        Column(
                                            modifier = Modifier.fillMaxSize(),
                                            verticalArrangement = Arrangement.Center,
                                            horizontalAlignment = Alignment.CenterHorizontally,
                                        ) {
                                            LinearProgressIndicator(
                                                modifier = Modifier
                                                    .fillMaxWidth(0.55f)
                                                    .height(4.dp)
                                                    .clip(CircleShape),
                                                color = colors.activeControlTint,
                                                trackColor = tokens.hairlineBorder,
                                            )
                                            Spacer(modifier = Modifier.height(Space2))
                                            Text(
                                                text = skeinString(SkeinStr.common_loading),
                                                color = colors.textMuted,
                                                style = MaterialTheme.typography.bodySmall,
                                            )
                                        }
                                    }

                                    status == "auth_required" && entries.isEmpty() -> {
                                        RoleCatalogStatusPlaceholder(
                                            message = skeinString(SkeinStr.model_auth_required),
                                            detail = viewingHarness.catalogError,
                                            accentColor = tokens.statusApproval,
                                            onRefresh = { onRefreshModels(viewingHarness.kind) },
                                        )
                                    }

                                    status == "error" && entries.isEmpty() -> {
                                        RoleCatalogStatusPlaceholder(
                                            message = skeinString(SkeinStr.model_load_error),
                                            detail = viewingHarness.catalogError,
                                            accentColor = tokens.statusFailed,
                                            onRefresh = { onRefreshModels(viewingHarness.kind) },
                                        )
                                    }

                                    !viewingHarness.available && entries.isEmpty() -> {
                                        RoleCatalogStatusPlaceholder(
                                            message = skeinString(
                                                SkeinStr.model_agent_unavailable,
                                                localizedHarnessShortLabel(viewingHarness.kind, viewingHarness),
                                            ),
                                            detail = viewingHarness.catalogError,
                                            accentColor = colors.textMuted,
                                            onRefresh = { onRefreshModels(viewingHarness.kind) },
                                        )
                                    }

                                    entries.isEmpty() -> {
                                        RoleCatalogStatusPlaceholder(
                                            message = skeinString(SkeinStr.model_no_models),
                                            detail = viewingHarness.catalogError,
                                            accentColor = colors.textMuted,
                                            onRefresh = { onRefreshModels(viewingHarness.kind) },
                                        )
                                    }

                                    else -> {
                                        Column(
                                            modifier = Modifier.fillMaxSize(),
                                            verticalArrangement = Arrangement.spacedBy(6.dp),
                                        ) {
                                            if (isTabRefreshing || status == "loading") {
                                                LinearProgressIndicator(
                                                    modifier = Modifier
                                                        .fillMaxWidth()
                                                        .height(3.dp)
                                                        .clip(CircleShape),
                                                    color = colors.activeControlTint,
                                                    trackColor = tokens.hairlineBorder,
                                                )
                                            }
                                            if (hasStaleWarning) {
                                                Surface(
                                                    shape = RoundedCornerShape(10.dp),
                                                    color = tokens.statusApproval.copy(alpha = 0.12f),
                                                    modifier = Modifier.fillMaxWidth(),
                                                ) {
                                                    Text(
                                                        text = "⚠ ${viewingHarness.catalogError}",
                                                        color = tokens.statusApproval,
                                                        style = MaterialTheme.typography.labelSmall,
                                                        maxLines = 2,
                                                        overflow = TextOverflow.Ellipsis,
                                                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
                                                    )
                                                }
                                            }
                                            LazyColumn(
                                                modifier = Modifier
                                                    .fillMaxWidth()
                                                    .weight(1f),
                                                verticalArrangement = Arrangement.spacedBy(2.dp),
                                            ) {
                                                itemsIndexed(
                                                    items = entries,
                                                    key = { idx, _ -> entryKeys[idx] },
                                                ) { _, entry ->
                                                    val starKey = "${entry.harnessKind}:${entry.model.id}"
                                                    val isStarred = starKey in starredModels ||
                                                        entry.model.id in starredModels
                                                    val isSelected = entry.harnessKind.equals(boundHarness, ignoreCase = true) &&
                                                        entry.model.id.equals(boundModelId, ignoreCase = true)
                                                    RoleModelPickerRow(
                                                        harnessKind = entry.harnessKind,
                                                        model = entry.model,
                                                        showHarnessBadge = false,
                                                        isSelected = isSelected,
                                                        isStarred = isStarred,
                                                        enabled = isSelected || entry.available,
                                                        onToggleStar = { onToggleStarredModel(starKey) },
                                                        onSelect = { onPickModel(entry.harnessKind, entry.model) },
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
            }
            Spacer(modifier = Modifier.height(6.dp))
        }
    }
}

@Composable
private fun RoleModelPickerRow(
    harnessKind: String,
    model: ModelInfo,
    showHarnessBadge: Boolean,
    isSelected: Boolean,
    isStarred: Boolean,
    enabled: Boolean,
    onToggleStar: () -> Unit,
    onSelect: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val interaction = remember { MutableInteractionSource() }
    val pressed by interaction.collectIsPressedAsState()
    val plate by animateColorAsState(
        targetValue = when {
            isSelected -> tokens.insetSidebarSelectedBg
            pressed && enabled -> tokens.surfacePressed
            else -> Color.Transparent
        },
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "role-model-row-plate",
    )
    val checkAlpha by animateFloatAsState(
        targetValue = if (isSelected) 1f else 0f,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "role-model-row-check",
    )

    Surface(
        onClick = onSelect,
        enabled = enabled,
        interactionSource = interaction,
        shape = RoundedCornerShape(10.dp),
        color = plate,
        modifier = Modifier
            .fillMaxWidth()
            .skeinPressScale(interaction, pressedScale = 0.994f)
            .semantics {
                role = Role.RadioButton
                selected = isSelected
            },
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 54.dp)
                .padding(start = 4.dp, end = 14.dp, top = 8.dp, bottom = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            IconButton(
                onClick = onToggleStar,
                modifier = Modifier.size(40.dp),
            ) {
                Icon(
                    imageVector = if (isStarred) Icons.Filled.Star else Icons.Outlined.StarBorder,
                    contentDescription = skeinString(
                        if (isStarred) SkeinStr.model_unstar_cd else SkeinStr.model_star_cd,
                    ),
                    tint = if (isStarred) colors.badgeWarning else colors.textMuted,
                    modifier = Modifier.size(18.dp),
                )
            }
            BrandLogo(
                brand = resolveModelBrand(
                    modelId = model.id,
                    displayName = model.displayName,
                    provider = model.provider,
                    harness = harnessKind,
                ),
                size = 16.dp,
                alpha = if (enabled) 1f else 0.45f,
            )
            Spacer(modifier = Modifier.width(Space1))
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = model.displayName.ifBlank { model.id },
                    color = if (enabled) colors.text else colors.textMuted,
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = if (isSelected) FontWeight.SemiBold else FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                val sub = listOfNotNull(
                    harnessShortName(harnessKind).takeIf { showHarnessBadge },
                    model.provider.takeIf { it.isNotBlank() },
                    model.id.takeIf { it.isNotBlank() && it != model.displayName },
                ).joinToString(" · ")
                if (sub.isNotEmpty()) {
                    Text(
                        text = sub,
                        color = colors.textMuted,
                        style = SkeinTypographyTokens.monoSmall,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            Spacer(modifier = Modifier.width(6.dp))
            Icon(
                imageVector = Icons.Outlined.Check,
                contentDescription = null,
                tint = colors.activeControlTint,
                modifier = Modifier
                    .size(19.dp)
                    .alpha(checkAlpha),
            )
        }
    }
}

@Composable
private fun RoleCatalogStatusPlaceholder(
    message: String,
    detail: String,
    accentColor: Color,
    onRefresh: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val refreshInteraction = remember { MutableInteractionSource() }
    Column(
        modifier = Modifier
            .fillMaxSize()
            .padding(Space3),
        verticalArrangement = Arrangement.Center,
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Text(
            text = message,
            color = accentColor,
            style = MaterialTheme.typography.titleMedium,
        )
        if (detail.isNotBlank()) {
            Spacer(modifier = Modifier.height(Space1))
            Text(
                text = detail,
                color = colors.textMuted,
                style = MaterialTheme.typography.bodySmall,
                maxLines = 3,
                overflow = TextOverflow.Ellipsis,
            )
        }
        Spacer(modifier = Modifier.height(Space2))
        Surface(
            onClick = onRefresh,
            interactionSource = refreshInteraction,
            modifier = Modifier
                .defaultMinSize(minHeight = 38.dp)
                .skeinPressScale(refreshInteraction, pressedScale = 0.97f),
            shape = RoundedCornerShape(9.dp),
            color = SkeinTheme.tokens.secondaryBtnBg,
            contentColor = colors.text,
        ) {
            Box(
                modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
                contentAlignment = Alignment.Center,
            ) {
                Text(
                    text = skeinString(SkeinStr.model_refresh_btn),
                    style = MaterialTheme.typography.labelLarge,
                )
            }
        }
    }
}

@Composable
private fun localizedRoleAccessModeLabel(mode: String): String =
    when (mode.trim().lowercase()) {
        "" -> skeinString(SkeinStr.settings_roles_editor_access_default)
        ProtocolConstants.ACCESS_PLAN -> skeinString(SkeinStr.access_plan_short)
        ProtocolConstants.ACCESS_ASK -> skeinString(SkeinStr.access_mode_ask)
        ProtocolConstants.ACCESS_AUTO_EDIT -> skeinString(SkeinStr.access_mode_auto_edit)
        ProtocolConstants.ACCESS_FULL_AUTO -> skeinString(SkeinStr.access_mode_full_auto)
        else -> mode
    }

@Composable
private fun builtinRoleDescription(slug: String): String = when (ModelRoleRules.canonicalRoleName(slug)) {
    ProtocolConstants.ROLE_BUILTIN_DEFAULT -> skeinString(SkeinStr.settings_roles_desc_default)
    ProtocolConstants.ROLE_BUILTIN_TASK -> skeinString(SkeinStr.settings_roles_desc_task)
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
