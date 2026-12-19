package io.github.xinghe98.skein.ui.screens

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.DragIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SidebarGroup
import io.github.xinghe98.skein.protocol.SidebarGroupingFallback
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinProjectTile
import io.github.xinghe98.skein.ui.theme.SkeinTheme

private const val PROJECT_HEADER_KEY_PREFIX = "proj-hdr:"
private const val PROJECT_KEY_DELIMITER = ":project:"

internal data class ProjectHeaderGeometry(
    val projectId: String,
    val topPx: Float,
    val heightPx: Float,
)

internal data class ActiveProjectDragState(
    val hostId: String,
    val keyNamespace: String,
    val projectId: String,
    val project: Project,
    val sessionCount: Int,
    val collapsed: Boolean,
    val initialVisibleOrder: List<String>,
    val currentVisibleOrder: List<String>,
    val pointerY: Float,
    val grabOffsetY: Float,
    val cardHeightPx: Float,
)

/**
 * Resolves whether the currently dragged project header should swap with its immediate
 * upper or lower sibling in [orderedIds] using a symmetric `0.70h` hysteresis deadband
 * (`0.65h` upward trigger, `0.35h` downward trigger) so both collapsed and expanded
 * sibling projects swap smoothly with zero oscillation.
 *
 * When [visibleHeaders] also contains [draggedId]'s current drop-slot header, verifies
 * that layout geometry reflects [orderedIds] before allowing another swap to prevent
 * bounce-back during pre-relayout pointer ticks.
 */
internal fun resolveProjectDragSwapTargetIndex(
    orderedIds: List<String>,
    draggedId: String,
    draggedCenterY: Float,
    visibleHeaders: Map<String, ProjectHeaderGeometry>,
): Int? {
    val curIdx = orderedIds.indexOf(draggedId)
    if (curIdx < 0) return null
    val draggedHeader = visibleHeaders[draggedId]

    // Moving UP: swap once dragged center crosses upper 65% of previous sibling header
    if (curIdx > 0) {
        val prevHeader = visibleHeaders[orderedIds[curIdx - 1]]
        if (prevHeader != null &&
            (draggedHeader == null || prevHeader.topPx < draggedHeader.topPx) &&
            draggedCenterY < prevHeader.topPx + prevHeader.heightPx * 0.65f
        ) {
            return curIdx - 1
        }
    }

    // Moving DOWN: swap once dragged center crosses lower 35% of next sibling header
    if (curIdx < orderedIds.lastIndex) {
        val nextHeader = visibleHeaders[orderedIds[curIdx + 1]]
        if (nextHeader != null &&
            (draggedHeader == null || nextHeader.topPx > draggedHeader.topPx) &&
            draggedCenterY > nextHeader.topPx + nextHeader.heightPx * 0.35f
        ) {
            return curIdx + 1
        }
    }

    return null
}

/**
 * Computes a smooth, proportional vertical scroll delta (in px per tick) when [pointerY]
 * approaches the top or bottom edge zone of a list viewport of height [viewportHeight].
 * Returns negative px near the top edge, positive px near the bottom edge, and `0f` in
 * the middle or when bounds are non-positive.
 */
internal fun computeEdgeAutoScrollDeltaPx(
    pointerY: Float,
    viewportHeight: Float,
    edgeZonePx: Float,
    maxStepPx: Float,
): Float {
    if (viewportHeight <= 0f || edgeZonePx <= 0f || maxStepPx <= 0f) return 0f
    val effectiveZone = edgeZonePx.coerceAtMost(viewportHeight * 0.45f)
    if (effectiveZone <= 0f) return 0f
    return when {
        pointerY < effectiveZone -> {
            val intensity = ((effectiveZone - pointerY) / effectiveZone).coerceIn(0f, 1f)
            -maxStepPx * intensity
        }
        pointerY > viewportHeight - effectiveZone -> {
            val intensity = ((pointerY - (viewportHeight - effectiveZone)) / effectiveZone).coerceIn(0f, 1f)
            maxStepPx * intensity
        }
        else -> 0f
    }
}

/**
 * Parses a LazyColumn project section header key of the form
 * `"proj-hdr:$keyNamespace:project:$projectId"` into `(keyNamespace, projectId)`.
 */
internal fun parseProjectHeaderKey(itemKey: Any): Pair<String, String>? {
    val raw = itemKey as? String ?: return null
    if (!raw.startsWith(PROJECT_HEADER_KEY_PREFIX)) return null
    val rest = raw.removePrefix(PROJECT_HEADER_KEY_PREFIX)
    val delimIdx = rest.indexOf(PROJECT_KEY_DELIMITER)
    if (delimIdx <= 0) return null
    val keyNamespace = rest.substring(0, delimIdx)
    val projectId = rest.substring(delimIdx + PROJECT_KEY_DELIMITER.length)
    if (keyNamespace.isBlank() || projectId.isBlank()) return null
    return keyNamespace to projectId
}

/**
 * Reorders only the registered project group entries in [groups] whose project IDs appear
 * in [orderedProjectIds], keeping pinned or orphan groups anchored in place.
 */
internal fun applyVisibleProjectOrderToGroups(
    groups: List<Pair<SidebarGroup, List<Session>>>,
    orderedProjectIds: List<String>,
): List<Pair<SidebarGroup, List<Session>>> {
    if (orderedProjectIds.size < 2 || groups.size < 2) return groups
    val orderSet = orderedProjectIds.toHashSet()
    val byProjectId = HashMap<String, Pair<SidebarGroup, List<Session>>>(orderedProjectIds.size)
    for (pair in groups) {
        val g = pair.first
        if (g.kind != ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED && g.projectId in orderSet) {
            byProjectId[g.projectId] = pair
        }
    }
    val reorderedProjects = orderedProjectIds.mapNotNull { byProjectId[it] }
    if (reorderedProjects.size < 2) return groups
    var nextProjIdx = 0
    return groups.map { pair ->
        val g = pair.first
        if (g.kind != ProtocolConstants.SIDEBAR_GROUP_KIND_PINNED &&
            g.projectId in orderSet &&
            nextProjIdx < reorderedProjects.size
        ) {
            reorderedProjects[nextProjIdx++]
        } else {
            pair
        }
    }
}

/**
 * Maps a completed drag gesture's [currentVisibleOrder] back onto the full ordered list
 * of projects on the same host ([allHostIds]), preserving relative positions of any
 * filtered-out projects. Returns `null` if the drag resulted in no net position change.
 */
internal fun resolveFinalHostProjectOrderAfterDrag(
    allHostIds: List<String>,
    initialVisibleOrder: List<String>,
    currentVisibleOrder: List<String>,
    draggedId: String,
): List<String>? {
    if (initialVisibleOrder == currentVisibleOrder) return null
    val initialIdx = initialVisibleOrder.indexOf(draggedId)
    val finalIdx = currentVisibleOrder.indexOf(draggedId)
    if (initialIdx < 0 || finalIdx < 0 || initialIdx == finalIdx) return null
    val (targetId, insertAfter) = if (finalIdx < initialIdx) {
        val nextNeighbor = currentVisibleOrder.getOrNull(finalIdx + 1) ?: return null
        nextNeighbor to false
    } else {
        val prevNeighbor = currentVisibleOrder.getOrNull(finalIdx - 1) ?: return null
        prevNeighbor to true
    }
    return SidebarGroupingFallback.reorderVisibleProjectIds(
        allHostIds = allHostIds,
        visibleIds = initialVisibleOrder,
        draggedId = draggedId,
        targetId = targetId,
        insertAfter = insertAfter,
    )
}

/**
 * Resolves the full host project order after a menu action (`Move Up`, `Move Down`,
 * or `Move to Top`) targeting [targetVisibleIndex] within [visibleOrder].
 */
internal fun resolveProjectMenuMoveOrder(
    allHostIds: List<String>,
    visibleOrder: List<String>,
    projectId: String,
    targetVisibleIndex: Int,
): List<String>? {
    val curIdx = visibleOrder.indexOf(projectId)
    if (curIdx < 0 || visibleOrder.size < 2) return null
    val clampedTarget = targetVisibleIndex.coerceIn(0, visibleOrder.lastIndex)
    if (clampedTarget == curIdx) return null
    val (targetId, insertAfter) = if (clampedTarget < curIdx) {
        visibleOrder[clampedTarget] to false
    } else {
        visibleOrder[clampedTarget] to true
    }
    return SidebarGroupingFallback.reorderVisibleProjectIds(
        allHostIds = allHostIds,
        visibleIds = visibleOrder,
        draggedId = projectId,
        targetId = targetId,
        insertAfter = insertAfter,
    )
}

@Composable
internal fun FloatingDraggedProjectCard(
    dragState: ActiveProjectDragState,
    horizontalPad: Dp,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val displayName = dragState.project.name.ifBlank { dragState.project.id }

    Surface(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = horizontalPad),
        shape = RoundedCornerShape(12.dp),
        color = SkeinTheme.cardBg,
        border = BorderStroke(1.dp, colors.activeControlTint.copy(alpha = 0.72f)),
        shadowElevation = 8.dp,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 44.dp)
                .padding(horizontal = 10.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Icon(
                imageVector = Icons.Outlined.DragIndicator,
                contentDescription = skeinString(SkeinStr.project_drag_reorder_hint),
                tint = colors.activeControlTint,
                modifier = Modifier.size(16.dp),
            )
            SkeinProjectTile(
                name = displayName,
                size = 20.dp,
                iconPngBase64 = dragState.project.iconPngBase64,
                iconHash = dragState.project.iconHash,
            )
            Text(
                text = displayName,
                color = colors.text,
                style = MaterialTheme.typography.titleSmall.copy(
                    fontSize = 14.sp,
                    lineHeight = 18.sp,
                ),
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            if (dragState.sessionCount > 0) {
                Box(
                    modifier = Modifier
                        .defaultMinSize(minWidth = 20.dp)
                        .clip(CircleShape)
                        .background(tokens.secondaryBtnBg)
                        .padding(horizontal = 6.dp, vertical = 2.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Text(
                        text = "${dragState.sessionCount}",
                        color = colors.textMuted,
                        style = MaterialTheme.typography.labelSmall.copy(
                            fontSize = 11.sp,
                            lineHeight = 13.sp,
                            fontFeatureSettings = "tnum",
                        ),
                        fontWeight = FontWeight.Medium,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
            }
            SkeinPill(
                label = skeinString(SkeinStr.project_drag_reordering_badge),
                accentColor = colors.activeControlTint,
            )
        }
    }
}
