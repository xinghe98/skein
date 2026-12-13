package io.github.xinghe98.skein.ui.components

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AccountTree
import androidx.compose.material.icons.outlined.Build
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.i18n.LocalSkeinLocale
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.IsoTimeParser
import io.github.xinghe98.skein.platform.currentEpochMillis
import io.github.xinghe98.skein.platform.rememberPlatformClipboard
import io.github.xinghe98.skein.protocol.ActivityItem
import io.github.xinghe98.skein.protocol.ActivitySummary
import io.github.xinghe98.skein.protocol.ActivitySummaryFallback
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.ui.theme.ActivityCategoryLoader
import io.github.xinghe98.skein.ui.theme.SkeinChatTypography
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.SpaceHair
import io.github.xinghe98.skein.ui.theme.SpaceTight
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.skeinPressScale
import kotlinx.coroutines.delay
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull

/**
 * Anti-flicker dwell window mirroring desktop `liveActivityDwell = 250ms`.
 * Rapid sub-250ms micro-calls fold straight into the summary bar without flashing
 * a standalone running row in and out.
 */
const val LIVE_ACTIVITY_DWELL_MS: Long = 250L

/**
 * Maximum tolerated negative clock drift before treating a future remote `startedAt`
 * timestamp as remote host clock skew and surfacing the live row immediately.
 */
const val LIVE_ACTIVITY_CLOCK_SKEW_TOLERANCE_MS: Long = 50L

const val ACTIVITY_OUTPUT_PREVIEW_MAX_CHARS: Int = 2400

data class LiveActivityDwellResult(
    val visibleItems: List<ActivityItem>,
    val nextWakeupDelayMs: Long,
)

/**
 * Pure KMP anti-flicker dwell filter for live running activity rows.
 *
 * - Subagents are excluded because they remain surfaced as pinned chips.
 * - When [instant] is true, or when an item has no valid [ActivityItem.startedAt]
 *   timestamp, or [nowEpochMs] <= 0, or remote host clock skew places [ActivityItem.startedAt]
 *   more than [LIVE_ACTIVITY_CLOCK_SKEW_TOLERANCE_MS] (50ms) in the future, the active item
 *   surfaces immediately instead of staying hidden until the local clock catches up.
 * - Otherwise, items must remain active for at least [dwellMs] before surfacing, and
 *   [LiveActivityDwellResult.nextWakeupDelayMs] reports the shortest remaining dwell delay.
 */
fun filterVisibleLiveActivityItems(
    items: List<ActivityItem>,
    nowEpochMs: Long,
    instant: Boolean = false,
    dwellMs: Long = LIVE_ACTIVITY_DWELL_MS,
): LiveActivityDwellResult {
    val visible = ArrayList<ActivityItem>()
    var nextWakeup = 0L
    for (item in items) {
        if (!item.active || item.category == ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT) {
            continue
        }
        val startedMs = ActivitySummaryFallback.parseNonZeroEpochMillis(item.startedAt)
        if (instant || startedMs == null || nowEpochMs <= 0L) {
            visible.add(item)
            continue
        }
        val elapsed = nowEpochMs - startedMs
        if (elapsed >= dwellMs || elapsed < -LIVE_ACTIVITY_CLOCK_SKEW_TOLERANCE_MS) {
            visible.add(item)
            continue
        }
        val remaining = (dwellMs - elapsed.coerceAtLeast(0L)).coerceAtLeast(1L)
        if (nextWakeup == 0L || remaining < nextWakeup) {
            nextWakeup = remaining
        }
    }
    return LiveActivityDwellResult(
        visibleItems = visible,
        nextWakeupDelayMs = nextWakeup,
    )
}

/**
 * Formats the collapsible activity summary across all 7 non-empty combinations of
 * `(commandCount, toolCount, editedFileCount)`, falling back to subagent-only and
 * generic total counts when needed, in both `en-US` and `zh-CN`.
 */
fun formatActivitySummaryText(
    summary: ActivitySummary,
    localeTag: String,
): String {
    val hasCmd = summary.commandCount > 0
    val hasTool = summary.toolCount > 0
    val hasEdit = summary.editedFileCount > 0

    val cmdNoun = if (hasCmd) {
        val key = if (summary.commandCount == 1) {
            SkeinStr.timeline_activity_commands_noun_one
        } else {
            SkeinStr.timeline_activity_commands_noun_other
        }
        SkeinStringCatalog.resolve(localeTag, key, summary.commandCount)
    } else {
        ""
    }
    val toolNoun = if (hasTool) {
        val key = if (summary.toolCount == 1) {
            SkeinStr.timeline_activity_tools_noun_one
        } else {
            SkeinStr.timeline_activity_tools_noun_other
        }
        SkeinStringCatalog.resolve(localeTag, key, summary.toolCount)
    } else {
        ""
    }
    val editNoun = if (hasEdit) {
        val key = if (summary.editedFileCount == 1) {
            SkeinStr.timeline_activity_files_noun_one
        } else {
            SkeinStr.timeline_activity_files_noun_other
        }
        SkeinStringCatalog.resolve(localeTag, key, summary.editedFileCount)
    } else {
        ""
    }

    return when {
        hasCmd && hasTool && hasEdit ->
            SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_activity_cmd_tool_edit, cmdNoun, toolNoun, editNoun)
        hasCmd && hasTool ->
            SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_activity_cmd_tool, cmdNoun, toolNoun)
        hasCmd && hasEdit ->
            SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_activity_cmd_edit, cmdNoun, editNoun)
        hasTool && hasEdit ->
            SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_activity_tool_edit, toolNoun, editNoun)
        hasCmd ->
            SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_activity_ran_commands, cmdNoun)
        hasTool ->
            SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_activity_used_tools, toolNoun)
        hasEdit ->
            SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_activity_edited_files, editNoun)
        summary.subagentCount > 0 -> {
            val key = if (summary.subagentCount == 1) {
                SkeinStr.timeline_activity_subagents_noun_one
            } else {
                SkeinStr.timeline_activity_subagents_noun_other
            }
            val subNoun = SkeinStringCatalog.resolve(localeTag, key, summary.subagentCount)
            SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_activity_ran_subagents, subNoun)
        }
        else -> {
            val total = maxOf(summary.totalCount, summary.items.size)
            when {
                total <= 0 -> ""
                total == 1 -> SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_activity_fallback_call_single)
                else -> SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_activity_fallback_calls, total)
            }
        }
    }
}

fun formatActivityDuration(durationMs: Long): String {
    if (durationMs <= 0L) return ""
    return when {
        durationMs < 1_000L -> "${durationMs}ms"
        durationMs < 10_000L -> "${IsoTimeParser.formatOneDecimal(durationMs / 1000.0)}s"
        durationMs < 60_000L -> "${durationMs / 1000L}s"
        else -> {
            val sec = durationMs / 1000L
            "${sec / 60L}m ${sec % 60L}s"
        }
    }
}

fun buildActivityDetailFileLines(item: ActivityItem): List<String> {
    val lines = ArrayList<String>(item.locations.size + item.filePaths.size)
    val coveredPaths = HashSet<String>()
    item.locations.forEach { loc ->
        val p = loc.path.trim()
        if (p.isNotEmpty()) {
            coveredPaths.add(p.replace('\\', '/'))
            lines.add(
                when {
                    loc.startLine > 0 && loc.endLine > loc.startLine -> "$p:L${loc.startLine}-L${loc.endLine}"
                    loc.startLine > 0 -> "$p:L${loc.startLine}"
                    else -> p
                },
            )
        }
    }
    item.filePaths.forEach { raw ->
        val p = raw.trim()
        if (p.isNotEmpty() && coveredPaths.add(p.replace('\\', '/'))) {
            lines.add(p)
        }
    }
    return lines
}

fun truncateActivityOutput(
    raw: String,
    maxChars: Int = ACTIVITY_OUTPUT_PREVIEW_MAX_CHARS,
): Triple<String, Boolean, Int> {
    val trimmed = raw.trimEnd('\r', '\n')
    if (maxChars > 0 && trimmed.length > maxChars) {
        return Triple(trimmed.take(maxChars).trimEnd() + "…", true, maxChars)
    }
    return Triple(trimmed, false, trimmed.length)
}

data class ActivityDetailPreview(
    val inputPreview: String,
    val inputTruncated: Boolean,
    val inputShownChars: Int,
    val outputPreview: String,
    val outputTruncated: Boolean,
    val outputShownChars: Int,
)

fun buildActivityDetailPreview(
    item: ActivityItem,
    maxChars: Int = ACTIVITY_OUTPUT_PREVIEW_MAX_CHARS,
): ActivityDetailPreview {
    val (inputPreview, inputTruncated, inputShownChars) = truncateActivityOutput(item.inputText, maxChars)
    val (outputPreview, outputTruncated, outputShownChars) = truncateActivityOutput(item.output, maxChars)
    return ActivityDetailPreview(
        inputPreview = inputPreview,
        inputTruncated = inputTruncated,
        inputShownChars = inputShownChars,
        outputPreview = outputPreview,
        outputTruncated = outputTruncated,
        outputShownChars = outputShownChars,
    )
}

/**
 * Formats the complete copyable detail payload for an expanded [ActivityItem]
 * (command, distinct summary, deduplicated file lines, full input, and full output).
 */
fun buildActivityItemCopyText(item: ActivityItem): String {
    val sections = ArrayList<String>(5)
    val command = item.command.trim()
    if (command.isNotEmpty()) {
        sections.add("Command:\n$command")
    }
    val summary = item.summary.trim()
    if (summary.isNotEmpty() && summary != command) {
        sections.add("Summary:\n$summary")
    }
    val files = buildActivityDetailFileLines(item)
    if (files.isNotEmpty()) {
        sections.add("Files:\n${files.joinToString("\n")}")
    }
    val input = item.inputText.trimEnd('\r', '\n')
    if (input.isNotBlank()) {
        sections.add("Input:\n$input")
    }
    val output = item.output.trimEnd('\r', '\n')
    if (output.isNotBlank()) {
        sections.add("Output:\n$output")
    }
    if (sections.isNotEmpty()) {
        return sections.joinToString("\n\n")
    }
    return listOf(item.name, item.title, item.kind)
        .firstOrNull { it.isNotBlank() }
        ?.trim()
        .orEmpty()
}

/**
 * Extracts a concise human-readable subtitle (such as subagent role or task prompt)
 * for a pinned subagent card so parallel `invoke_subagent` calls are distinguishable
 * even before expanding their full detail drawer.
 */
fun extractSubagentSubtitle(item: ActivityItem, maxChars: Int = 90): String {
    val cleanTitle = item.title.trim()
    val cleanSummary = item.summary.trim().lineSequence().firstOrNull { it.isNotBlank() }?.trim().orEmpty()
    if (cleanSummary.isNotEmpty() && !cleanSummary.equals(cleanTitle, ignoreCase = true)) {
        return if (maxChars > 0 && cleanSummary.length > maxChars) {
            cleanSummary.take(maxChars).trimEnd() + "…"
        } else {
            cleanSummary
        }
    }
    val rawInput = item.inputText.trim()
    if (!rawInput.startsWith("{")) return ""
    val obj = runCatching { Json.parseToJsonElement(rawInput) as? JsonObject }.getOrNull() ?: return ""
    val preferredKeys = listOf("Role", "role", "description", "Description", "TypeName", "type_name", "Prompt", "prompt")
    for (key in preferredKeys) {
        val prim = obj[key] as? JsonPrimitive ?: continue
        if (!prim.isString) continue
        val line = prim.contentOrNull
            ?.lineSequence()
            ?.firstOrNull { it.isNotBlank() }
            ?.trim()
            .orEmpty()
        if (line.isNotEmpty() && !line.equals(cleanTitle, ignoreCase = true)) {
            return if (maxChars > 0 && line.length > maxChars) {
                line.take(maxChars).trimEnd() + "…"
            } else {
                line
            }
        }
    }
    return ""
}

/**
 * Collapsible activity summary card shared across Android & iOS via KMP Compose:
 * - Sleek horizontal bordered summary bar ("横框") with wrench icon and categorized counts.
 * - Preserved subagent cards visible while folded with independent inline detail expansion
 *   (tapping a subagent card expands ONLY that subagent, never hijacking the tool summary drawer).
 * - Steady 250ms dwell-filtered live running rows with independent inline detail expansion.
 * - Click-to-expand per-item command / summary / files / input / output detail drawer.
 * - Exact visual-to-touch bounds (`>= 46.dp` header rows) strictly using theme tokens.
 */
@Composable
fun ActivitySummaryCard(
    summary: ActivitySummary,
    expanded: Boolean,
    expandedItemIds: Map<String, Boolean>,
    onToggleExpanded: () -> Unit,
    onToggleItem: (String) -> Unit,
    onInspectActiveItem: (String) -> Unit = {},
    modifier: Modifier = Modifier,
    nowEpochMsProvider: () -> Long = ::currentEpochMillis,
) {
    if (!summary.hasActivity) return

    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val localeTag = LocalSkeinLocale.current
    val reducedMotion = rememberReducedMotion()
    val summaryText = remember(summary, localeTag) {
        formatActivitySummaryText(summary, localeTag)
    }
    if (summaryText.isBlank()) return

    var dwellTick by remember(summary.items) { mutableIntStateOf(0) }
    val dwellResult = remember(summary.items, expanded, dwellTick) {
        if (expanded || summary.activeCount <= 0) {
            LiveActivityDwellResult(visibleItems = emptyList(), nextWakeupDelayMs = 0L)
        } else {
            filterVisibleLiveActivityItems(
                items = summary.items,
                nowEpochMs = nowEpochMsProvider(),
            )
        }
    }

    LaunchedEffect(summary.items, expanded, dwellTick, dwellResult.nextWakeupDelayMs) {
        if (!expanded && dwellResult.nextWakeupDelayMs > 0L) {
            delay(dwellResult.nextWakeupDelayMs)
            dwellTick++
        }
    }

    val subagents = remember(summary) { summary.subagentItems() }
    val chevronRotation by animateFloatAsState(
        targetValue = if (expanded) 180f else 0f,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "activity-summary-chevron",
    )
    val headerInteraction = remember { MutableInteractionSource() }
    val subtleBorder = colors.text.copy(alpha = if (colors.isDark) 0.08f else 0.09f)

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(SpaceTight),
    ) {
        // 1. Tonal activity summary bar + expandable per-item drawer
        Surface(
            modifier = Modifier.fillMaxWidth(),
            shape = RoundedCornerShape(18.dp),
            color = SkeinTheme.cardBg,
            border = BorderStroke(0.5.dp, subtleBorder),
        ) {
            Column(modifier = Modifier.fillMaxWidth()) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .defaultMinSize(minHeight = 48.dp)
                        .skeinPressScale(headerInteraction, pressedScale = 0.99f)
                        .clickable(
                            interactionSource = headerInteraction,
                            indication = null,
                            role = Role.Button,
                            onClick = onToggleExpanded,
                        )
                        .padding(horizontal = 14.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    val leadActive = summary.items.lastOrNull { it.active }
                    Box(
                        modifier = Modifier
                            .size(26.dp)
                            .clip(RoundedCornerShape(9.dp))
                            .background(
                                if (summary.activeCount > 0) {
                                    tokens.statusWorking.copy(alpha = 0.14f)
                                } else {
                                    colors.text.copy(alpha = 0.06f)
                                },
                            ),
                        contentAlignment = Alignment.Center,
                    ) {
                        if (summary.activeCount > 0) {
                            ActivityCategoryLoader(
                                category = leadActive?.category.orEmpty(),
                                kind = leadActive?.kind.orEmpty(),
                                name = leadActive?.name.orEmpty(),
                                color = tokens.statusWorking,
                                modifier = Modifier.size(15.dp),
                            )
                        } else {
                            Icon(
                                imageVector = Icons.Outlined.Build,
                                contentDescription = null,
                                tint = colors.textMuted,
                                modifier = Modifier.size(14.dp),
                            )
                        }
                    }
                    Text(
                        text = summaryText,
                        color = colors.text,
                        style = SkeinChatTypography.activitySummaryTitle,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    if (!expanded && summary.activeCount > 0) {
                        SkeinPill(
                            label = skeinString(SkeinStr.timeline_activity_active_badge, summary.activeCount),
                            accentColor = tokens.statusWorking,
                        )
                    }
                    if (!expanded && summary.failedCount > 0) {
                        SkeinPill(
                            label = skeinString(SkeinStr.timeline_activity_failed_badge, summary.failedCount),
                            accentColor = tokens.statusFailed,
                        )
                    }
                    Icon(
                        imageVector = Icons.Outlined.ExpandMore,
                        contentDescription = skeinString(
                            if (expanded) SkeinStr.timeline_activity_collapse_cd else SkeinStr.timeline_activity_expand_cd,
                        ),
                        tint = colors.textMuted,
                        modifier = Modifier
                            .size(18.dp)
                            .rotate(chevronRotation),
                    )
                }

                AnimatedVisibility(
                    visible = expanded && summary.items.isNotEmpty(),
                    enter = SkeinMotion.expandEnter(reducedMotion),
                    exit = SkeinMotion.collapseExit(reducedMotion),
                ) {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(bottom = Space1),
                    ) {
                        summary.items.forEach { item ->
                            Box(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = 14.dp)
                                    .height(0.5.dp)
                                    .background(subtleBorder),
                            )
                            ActivityDetailRow(
                                item = item,
                                expanded = expandedItemIds[item.id] ?: false,
                                onToggle = { onToggleItem(item.id) },
                            )
                        }
                    }
                }
            }
        }

        // 2. Preserved subagent cards stay surfaced while folded and expand ONLY their own detail panel inline
        AnimatedVisibility(
            visible = !expanded && subagents.isNotEmpty(),
            enter = SkeinMotion.expandEnter(reducedMotion),
            exit = SkeinMotion.collapseExit(reducedMotion),
        ) {
            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(Space1),
            ) {
                subagents.forEach { sa ->
                    SubagentActivityCard(
                        item = sa,
                        expanded = expandedItemIds[sa.id] ?: false,
                        onToggle = { onToggleItem(sa.id) },
                    )
                }
            }
        }

        // 3. Anti-flicker 250ms dwell-filtered live running rows when folded (expand inline without opening full tool drawer)
        AnimatedVisibility(
            visible = !expanded && dwellResult.visibleItems.isNotEmpty(),
            enter = SkeinMotion.expandEnter(reducedMotion),
            exit = SkeinMotion.collapseExit(reducedMotion),
        ) {
            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(Space1),
            ) {
                dwellResult.visibleItems.takeLast(2).forEach { activeItem ->
                    ActiveActivityCompactRow(
                        item = activeItem,
                        expanded = expandedItemIds[activeItem.id] ?: false,
                        onToggle = { onToggleItem(activeItem.id) },
                    )
                }
            }
        }
    }
}

@Composable
private fun SubagentActivityCard(
    item: ActivityItem,
    expanded: Boolean,
    onToggle: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val headerInteraction = remember { MutableInteractionSource() }
    val chevronDeg by animateFloatAsState(
        targetValue = if (expanded) 180f else 0f,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "subagent-card-chevron",
    )
    val normalizedStatus = ActivitySummaryFallback.normalizeStatus(item.status)
    val statusTint = when {
        normalizedStatus == "failed" -> tokens.statusFailed
        normalizedStatus == "done" -> tokens.statusDone
        normalizedStatus == "pending" -> tokens.statusApproval
        item.active || normalizedStatus == "running" -> tokens.statusWorking
        else -> tokens.statusPlan
    }
    val statusLabel = when {
        normalizedStatus == "failed" -> skeinString(SkeinStr.timeline_tool_failed)
        normalizedStatus == "done" -> skeinString(SkeinStr.timeline_tool_done)
        normalizedStatus == "pending" -> skeinString(SkeinStr.timeline_tool_pending)
        else -> skeinString(SkeinStr.timeline_activity_running_status)
    }
    val rawTitle = item.title.ifBlank { item.name }.ifBlank { item.kind }
    val subtitle = remember(item.summary, item.inputText, rawTitle) {
        extractSubagentSubtitle(item)
    }
    val cardBorder = tokens.statusPlan.copy(alpha = if (colors.isDark) 0.28f else 0.22f)

    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(14.dp),
        color = lerp(SkeinTheme.cardBg, tokens.statusPlan, 0.09f),
        border = BorderStroke(0.5.dp, cardBorder),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(IntrinsicSize.Min)
                    .defaultMinSize(minHeight = 46.dp)
                    .skeinPressScale(headerInteraction, pressedScale = 0.99f)
                    .clickable(
                        interactionSource = headerInteraction,
                        indication = null,
                        role = Role.Button,
                        onClick = onToggle,
                    )
                    .padding(horizontal = 12.dp, vertical = 9.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Box(
                    modifier = Modifier
                        .width(2.dp)
                        .fillMaxHeight()
                        .clip(CircleShape)
                        .background(tokens.statusPlan.copy(alpha = 0.70f)),
                )
                if (item.active) {
                    ActivityCategoryLoader(
                        category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                        kind = item.kind,
                        name = item.name,
                        color = tokens.statusPlan,
                        modifier = Modifier.size(16.dp),
                    )
                } else {
                    Icon(
                        imageVector = Icons.Outlined.AccountTree,
                        contentDescription = null,
                        tint = tokens.statusPlan,
                        modifier = Modifier.size(16.dp),
                    )
                }
                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(SpaceHair),
                ) {
                    Text(
                        text = "${skeinString(SkeinStr.thread_subagent_badge)} · $rawTitle",
                        color = colors.text,
                        style = SkeinChatTypography.activityRowTitle,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    if (subtitle.isNotBlank()) {
                        Text(
                            text = subtitle,
                            color = colors.textMuted,
                            style = SkeinChatTypography.activityDetailMono,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
                SkeinPill(
                    label = statusLabel,
                    accentColor = statusTint,
                    monospace = true,
                )
                Icon(
                    imageVector = Icons.Outlined.ExpandMore,
                    contentDescription = skeinString(
                        if (expanded) SkeinStr.timeline_activity_collapse_cd else SkeinStr.timeline_activity_expand_cd,
                    ),
                    tint = tokens.statusPlan,
                    modifier = Modifier
                        .size(16.dp)
                        .rotate(chevronDeg),
                )
            }

            AnimatedVisibility(
                visible = expanded,
                enter = SkeinMotion.expandEnter(reducedMotion),
                exit = SkeinMotion.collapseExit(reducedMotion),
            ) {
                ActivityItemDetailPanel(item = item, railTint = statusTint)
            }
        }
    }
}

@Composable
private fun ActiveActivityCompactRow(
    item: ActivityItem,
    expanded: Boolean,
    onToggle: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val interaction = remember { MutableInteractionSource() }
    val chevronDeg by animateFloatAsState(
        targetValue = if (expanded) 180f else 0f,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "active-activity-chevron",
    )
    val headline = item.command
        .ifBlank { item.title }
        .ifBlank { item.name }
        .ifBlank { item.kind }

    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(14.dp),
        color = lerp(SkeinTheme.cardBg, tokens.statusWorking, 0.08f),
        border = BorderStroke(0.5.dp, tokens.statusWorking.copy(alpha = if (colors.isDark) 0.24f else 0.20f)),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(IntrinsicSize.Min)
                    .defaultMinSize(minHeight = 46.dp)
                    .skeinPressScale(interaction, pressedScale = 0.99f)
                    .clickable(
                        interactionSource = interaction,
                        indication = null,
                        role = Role.Button,
                        onClick = onToggle,
                    )
                    .padding(horizontal = 12.dp, vertical = 9.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                // 2.dp vertical tool rail
                Box(
                    modifier = Modifier
                        .width(2.dp)
                        .fillMaxHeight()
                        .clip(CircleShape)
                        .background(tokens.statusWorking.copy(alpha = 0.65f)),
                )
                ActivityCategoryLoader(
                    category = item.category,
                    kind = item.kind,
                    name = item.name,
                    color = tokens.statusWorking,
                    modifier = Modifier.size(16.dp),
                )
                Text(
                    text = headline,
                    color = colors.text,
                    style = if (item.category == ProtocolConstants.ACTIVITY_CATEGORY_COMMAND) {
                        SkeinChatTypography.activityCommandTitle
                    } else {
                        SkeinChatTypography.activityRowTitle
                    },
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                SkeinPill(
                    label = skeinString(SkeinStr.timeline_activity_running_status),
                    accentColor = tokens.statusWorking,
                )
                Icon(
                    imageVector = Icons.Outlined.ExpandMore,
                    contentDescription = skeinString(
                        if (expanded) SkeinStr.timeline_activity_collapse_cd else SkeinStr.timeline_activity_expand_cd,
                    ),
                    tint = colors.textMuted,
                    modifier = Modifier
                        .size(16.dp)
                        .rotate(chevronDeg),
                )
            }

            AnimatedVisibility(
                visible = expanded,
                enter = SkeinMotion.expandEnter(reducedMotion),
                exit = SkeinMotion.collapseExit(reducedMotion),
            ) {
                ActivityItemDetailPanel(item = item, railTint = tokens.statusWorking)
            }
        }
    }
}

@Composable
private fun ActivityDetailRow(
    item: ActivityItem,
    expanded: Boolean,
    onToggle: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val rowChevronDeg by animateFloatAsState(
        targetValue = if (expanded) 180f else 0f,
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "activity-row-chevron",
    )
    val normalizedStatus = ActivitySummaryFallback.normalizeStatus(item.status)
    val statusTint = when {
        normalizedStatus == "failed" -> tokens.statusFailed
        normalizedStatus == "done" -> tokens.statusDone
        normalizedStatus == "pending" -> tokens.statusApproval
        item.active || normalizedStatus == "running" -> tokens.statusWorking
        else -> tokens.statusApproval
    }
    val statusLabel = when {
        normalizedStatus == "failed" -> skeinString(SkeinStr.timeline_tool_failed)
        normalizedStatus == "done" -> skeinString(SkeinStr.timeline_tool_done)
        normalizedStatus == "pending" -> skeinString(SkeinStr.timeline_tool_pending)
        else -> skeinString(SkeinStr.timeline_activity_running_status)
    }
    val iconTint = when {
        normalizedStatus == "failed" -> tokens.statusFailed
        item.active || normalizedStatus == "running" -> tokens.statusWorking
        item.category == ProtocolConstants.ACTIVITY_CATEGORY_EDIT -> colors.badgeAddition
        item.category == ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT -> tokens.statusPlan
        else -> colors.textMuted
    }
    val displayTitle = item.title
        .ifBlank { item.command }
        .ifBlank { item.name }
        .ifBlank { item.kind }
    val locationSubtitle = when {
        item.locations.isNotEmpty() -> item.locations.joinToString(" · ") { it.formatCompact() }
        item.filePaths.isNotEmpty() -> item.filePaths.joinToString(" · ")
        item.summary.isNotBlank() -> item.summary
        else -> ""
    }
    val subtitleIsFile = item.locations.isNotEmpty() || item.filePaths.isNotEmpty()

    Column(modifier = Modifier.fillMaxWidth()) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 48.dp)
                .clickable(role = Role.Button, onClick = onToggle)
                .padding(horizontal = 14.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            if (item.active) {
                ActivityCategoryLoader(
                    category = item.category,
                    kind = item.kind,
                    name = item.name,
                    color = iconTint,
                    modifier = Modifier.size(16.dp),
                )
            } else {
                Icon(
                    imageVector = activityCategoryIcon(item.category),
                    contentDescription = null,
                    tint = iconTint,
                    modifier = Modifier.size(16.dp),
                )
            }
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(SpaceHair),
            ) {
                Text(
                    text = displayTitle,
                    color = colors.text,
                    style = if (item.category == ProtocolConstants.ACTIVITY_CATEGORY_COMMAND) {
                        SkeinChatTypography.activityCommandTitle
                    } else {
                        SkeinChatTypography.activityRowTitle
                    },
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
                if (locationSubtitle.isNotBlank()) {
                    Text(
                        text = locationSubtitle,
                        color = if (subtitleIsFile) colors.accent else colors.textMuted,
                        style = if (subtitleIsFile) {
                            SkeinChatTypography.activityDetailMono
                        } else {
                            SkeinChatTypography.activitySubtitle
                        },
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
            ) {
                if (item.additions > 0 || item.deletions > 0) {
                    DiffStatsText(additions = item.additions, deletions = item.deletions)
                }
                SkeinPill(label = statusLabel, accentColor = statusTint, monospace = true)
                Icon(
                    imageVector = Icons.Outlined.ExpandMore,
                    contentDescription = null,
                    tint = colors.textMuted,
                    modifier = Modifier
                        .size(16.dp)
                        .rotate(rowChevronDeg),
                )
            }
        }

        AnimatedVisibility(
            visible = expanded,
            enter = SkeinMotion.expandEnter(reducedMotion),
            exit = SkeinMotion.collapseExit(reducedMotion),
        ) {
            ActivityItemDetailPanel(item = item, railTint = statusTint)
        }
    }
}

@Composable
private fun ActivityItemDetailPanel(
    item: ActivityItem,
    railTint: Color,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val clipboard = rememberPlatformClipboard()
    val detailFiles = remember(item.locations, item.filePaths) {
        buildActivityDetailFileLines(item)
    }
    val hasCommand = item.command.isNotBlank()
    val hasSummary = item.summary.isNotBlank() && item.summary != item.command
    val hasInput = item.inputText.isNotBlank()
    val hasFiles = detailFiles.isNotEmpty()
    val hasOutput = item.output.isNotBlank()
    val preview = remember(item.inputText, item.output) {
        buildActivityDetailPreview(item, ACTIVITY_OUTPUT_PREVIEW_MAX_CHARS)
    }
    val durationLabel = remember(item.durationMs) { formatActivityDuration(item.durationMs) }
    val copyPayload = remember(item) { buildActivityItemCopyText(item) }
    var copiedDetail by remember(item.id) { mutableStateOf(false) }

    LaunchedEffect(copiedDetail) {
        if (copiedDetail) {
            delay(1500L)
            copiedDetail = false
        }
    }

    val metaText = when {
        durationLabel.isNotBlank() && item.kind.isNotBlank() -> "${item.kind} · $durationLabel"
        durationLabel.isNotBlank() -> durationLabel
        item.kind.isNotBlank() -> item.kind
        else -> ""
    }
    val railColor = if (railTint == tokens.statusFailed || railTint == tokens.statusWorking) {
        railTint.copy(alpha = 0.55f)
    } else {
        colors.text.copy(alpha = if (colors.isDark) 0.14f else 0.16f)
    }

    // Tool detail well with 2.dp left vertical rail (no heavy outer box)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .height(IntrinsicSize.Min)
            .padding(start = 18.dp, end = 14.dp, bottom = 10.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Box(
            modifier = Modifier
                .width(2.dp)
                .fillMaxHeight()
                .clip(CircleShape)
                .background(railColor),
        )
        Surface(
            modifier = Modifier.weight(1f),
            shape = RoundedCornerShape(14.dp),
            color = MaterialTheme.colorScheme.surfaceContainerLowest,
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 12.dp, vertical = 10.dp),
                verticalArrangement = Arrangement.spacedBy(Space2),
            ) {
                if (metaText.isNotBlank() || copyPayload.isNotBlank()) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(Space2),
                    ) {
                        if (metaText.isNotBlank()) {
                            Text(
                                text = metaText,
                                color = colors.textMuted,
                                style = SkeinChatTypography.metaMono,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f),
                            )
                        } else {
                            Spacer(modifier = Modifier.weight(1f))
                        }

                        if (copyPayload.isNotBlank()) {
                            val copyLabel = skeinString(
                                if (copiedDetail) {
                                    SkeinStr.timeline_activity_copied_detail
                                } else {
                                    SkeinStr.timeline_activity_copy_detail
                                },
                            )
                            val copyBg by animateColorAsState(
                                targetValue = if (copiedDetail) {
                                    lerp(SkeinTheme.chipBg, tokens.statusDone, 0.16f)
                                } else {
                                    SkeinTheme.chipBg
                                },
                                animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
                                label = "activity-copy-bg",
                            )
                            val copyInteraction = remember { MutableInteractionSource() }
                            Box(
                                modifier = Modifier
                                    .defaultMinSize(minWidth = 48.dp, minHeight = 48.dp)
                                    .skeinPressScale(copyInteraction, pressedScale = 0.94f)
                                    .clip(CircleShape)
                                    .clickable(
                                        interactionSource = copyInteraction,
                                        indication = null,
                                        role = Role.Button,
                                    ) {
                                        clipboard.copyText("activity_detail", copyPayload)
                                        copiedDetail = true
                                    },
                                contentAlignment = Alignment.Center,
                            ) {
                                Surface(
                                    shape = CircleShape,
                                    color = copyBg,
                                ) {
                                    Row(
                                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 5.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(5.dp),
                                    ) {
                                        Icon(
                                            imageVector = if (copiedDetail) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                                            contentDescription = copyLabel,
                                            tint = if (copiedDetail) tokens.statusDone else colors.text,
                                            modifier = Modifier.size(14.dp),
                                        )
                                        Text(
                                            text = copyLabel,
                                            color = if (copiedDetail) tokens.statusDone else colors.text,
                                            style = MaterialTheme.typography.labelSmall,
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

                if (hasCommand) {
                    ActivityDetailSection(
                        label = skeinString(SkeinStr.timeline_activity_detail_command),
                        body = item.command,
                    )
                }
                if (hasSummary) {
                    ActivityDetailSection(
                        label = skeinString(SkeinStr.timeline_activity_detail_summary),
                        body = item.summary,
                        bodyColor = colors.textMuted,
                    )
                }
                if (hasFiles) {
                    ActivityDetailSection(
                        label = skeinString(SkeinStr.timeline_activity_detail_files),
                        body = detailFiles.joinToString("\n"),
                        bodyColor = colors.accent,
                        scrollableBody = true,
                        useCardContainer = false,
                    )
                }
                if (hasInput) {
                    val inputHeader = if (preview.inputTruncated) {
                        "${skeinString(SkeinStr.timeline_activity_detail_input)} ${
                            skeinString(SkeinStr.timeline_activity_output_truncated, preview.inputShownChars)
                        }"
                    } else {
                        skeinString(SkeinStr.timeline_activity_detail_input)
                    }
                    ActivityDetailSection(
                        label = inputHeader,
                        body = preview.inputPreview,
                        scrollableBody = true,
                        useCardContainer = true,
                    )
                }
                if (hasOutput) {
                    val outputHeader = if (preview.outputTruncated) {
                        "${skeinString(SkeinStr.timeline_activity_detail_output)} ${
                            skeinString(SkeinStr.timeline_activity_output_truncated, preview.outputShownChars)
                        }"
                    } else {
                        skeinString(SkeinStr.timeline_activity_detail_output)
                    }
                    ActivityDetailSection(
                        label = outputHeader,
                        body = preview.outputPreview,
                        scrollableBody = true,
                        useCardContainer = true,
                    )
                }
                if (!hasCommand && !hasSummary && !hasInput && !hasFiles && !hasOutput) {
                    val fallbackText = listOf(item.name, item.title, item.kind)
                        .firstOrNull { it.isNotBlank() }
                        .orEmpty()
                    if (fallbackText.isNotBlank()) {
                        SelectionContainer {
                            Text(
                                text = fallbackText,
                                color = colors.textMuted,
                                style = SkeinChatTypography.activityDetailMono,
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ActivityDetailSection(
    label: String,
    body: String,
    bodyColor: Color = SkeinTheme.colors.text,
    scrollableBody: Boolean = false,
    useCardContainer: Boolean = false,
) {
    val colors = SkeinTheme.colors
    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(SpaceHair),
    ) {
        Text(
            text = label,
            color = colors.textMuted,
            style = SkeinChatTypography.meta,
            fontWeight = FontWeight.SemiBold,
        )
        if (scrollableBody && useCardContainer) {
            Surface(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(12.dp),
                color = MaterialTheme.colorScheme.surfaceContainerLow,
            ) {
                SelectionContainer {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .heightIn(max = 180.dp)
                            .verticalScroll(rememberScrollState())
                            .padding(horizontal = 10.dp, vertical = 8.dp),
                    ) {
                        Text(
                            text = body,
                            color = bodyColor,
                            style = SkeinChatTypography.activityDetailMono,
                        )
                    }
                }
            }
        } else if (scrollableBody) {
            SelectionContainer {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(max = 180.dp)
                        .verticalScroll(rememberScrollState()),
                ) {
                    Text(
                        text = body,
                        color = bodyColor,
                        style = SkeinChatTypography.activityDetailMono,
                    )
                }
            }
        } else {
            SelectionContainer {
                Text(
                    text = body,
                    color = bodyColor,
                    style = SkeinChatTypography.activityDetailMono,
                )
            }
        }
    }
}

private fun activityCategoryIcon(category: String): ImageVector =
    when (category) {
        ProtocolConstants.ACTIVITY_CATEGORY_COMMAND -> Icons.Outlined.Terminal
        ProtocolConstants.ACTIVITY_CATEGORY_EDIT -> Icons.Outlined.Edit
        ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT -> Icons.Outlined.AccountTree
        else -> Icons.Outlined.Build
    }
