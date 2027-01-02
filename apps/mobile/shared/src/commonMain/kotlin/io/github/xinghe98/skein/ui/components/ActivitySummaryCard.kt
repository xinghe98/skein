package io.github.xinghe98.skein.ui.components

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.snap
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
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
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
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
import io.github.xinghe98.skein.ui.theme.RadiusMD
import io.github.xinghe98.skein.ui.theme.RadiusSM
import io.github.xinghe98.skein.ui.theme.RadiusXL
import io.github.xinghe98.skein.ui.theme.SkeinChatTypography
import io.github.xinghe98.skein.ui.theme.SkeinColors
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinSurfaceTokens
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.SpaceHair
import io.github.xinghe98.skein.ui.theme.SpaceTight
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.skeinPressScale
import kotlinx.coroutines.delay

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

/**
 * Suppresses fast sub-second `<1s` durations (`1..999` ms) on collapsed/settled rows so
 * routine micro-reads do not add visual noise; expanded detail panels always reveal them.
 */
fun shouldShowCollapsedActivityDuration(durationMs: Long): Boolean =
    durationMs > 0L && !ActivitySummaryFallback.isFastActivityDuration(durationMs)

internal fun resolveApprovalDecisionStringKey(decision: String): String? =
    when (decision.trim().lowercase()) {
        ProtocolConstants.APPROVAL_DECISION_ALLOWED_ONCE -> SkeinStr.approval_decision_allowed_once
        ProtocolConstants.APPROVAL_DECISION_ALLOWED_SESSION -> SkeinStr.approval_decision_allowed_session
        ProtocolConstants.APPROVAL_DECISION_DENIED -> SkeinStr.approval_decision_denied
        else -> null
    }

internal fun resolveActivityAccessDotColor(
    accessKind: String,
    colors: SkeinColors,
    tokens: SkeinSurfaceTokens,
): Color = when (accessKind.trim().lowercase()) {
    ProtocolConstants.ACTIVITY_ACCESS_WRITE -> colors.badgeAddition
    ProtocolConstants.ACTIVITY_ACCESS_EXECUTE -> tokens.statusApproval
    ProtocolConstants.ACTIVITY_ACCESS_SUBAGENT -> tokens.statusPlan
    else -> colors.statusInfo
}

internal fun resolveActivityAccessLabelKey(accessKind: String): String =
    when (accessKind.trim().lowercase()) {
        ProtocolConstants.ACTIVITY_ACCESS_WRITE -> SkeinStr.tool_access_write
        ProtocolConstants.ACTIVITY_ACCESS_EXECUTE -> SkeinStr.tool_access_execute
        ProtocolConstants.ACTIVITY_ACCESS_SUBAGENT -> SkeinStr.tool_access_subagent
        else -> SkeinStr.tool_access_read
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
 * Collapsible activity summary card shared across Android & iOS via KMP Compose:
 * - Compact, height-stable horizontal bordered summary bar ("折叠框") with wrench/live
 *   loader icon, categorized counts, and inline active tool/command preview when folded
 *   (zero standalone live rows popping in/out below, ensuring 0dp runtime height jitter).
 * - Preserved colleague collaboration cards stay surfaced while folded with responsive
 *   side-by-side layout and full-width below-row Collaboration Ledger drawers
 *   (tapping a colleague card toggles ONLY that colleague via [onToggleItem], never
 *   hijacking the tool summary drawer).
 * - Click-to-expand per-item command / summary / files / input / output detail drawer.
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
    turnActive: Boolean = false,
    bgWaitingIds: Set<String> = emptySet(),
    activeBgTools: Map<String, io.github.xinghe98.skein.protocol.BackgroundActivity> = emptyMap(),
    nowEpochMsProvider: () -> Long = ::currentEpochMillis,
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
    onLinkClick: (MarkdownLinkTarget) -> Unit = {},
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    imageCacheScopeKey: String = "",
    onOpenChildSession: ((String) -> Unit)? = null,
    isGitProject: Boolean = true,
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

    val inlineActivePreview = remember(summary) {
        ActivitySummaryFallback.inlineActiveActivityPreview(summary)
    }
    val subagents = remember(summary) { summary.subagentItems() }
    val drawerItems = remember(summary.items) {
        summary.items.filterNot { item ->
            item.collab?.kind == ProtocolConstants.COLLAB_KIND_FOLLOWUP &&
                item.collab.linkedItemId.isNotEmpty()
        }
    }
    val chevronRotation = SkeinMotion.rememberChevronRotation(
        expanded = expanded,
        label = "activity-summary-chevron",
    )
    val headerInteraction = remember { MutableInteractionSource() }
    val subtleBorder = colors.text.copy(alpha = if (colors.isDark) 0.08f else 0.09f)
    val railColor = colors.text.copy(alpha = if (colors.isDark) 0.14f else 0.16f)

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(SpaceTight),
    ) {
        // 1. Borderless inline TextButton trigger — minimal vertical footprint, zero card frame.
        val leadActive = summary.items.lastOrNull {
            it.active && it.category != ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT
        } ?: summary.items.lastOrNull { it.active }
        val hasActiveSummary = summary.activeCount > 0
        val headerAnnotatedText = remember(
            summaryText,
            inlineActivePreview,
            expanded,
            hasActiveSummary,
            colors.text,
            colors.textMuted,
        ) {
            buildAnnotatedString {
                withStyle(
                    SpanStyle(
                        color = if (hasActiveSummary) colors.text else colors.textMuted,
                        fontWeight = FontWeight.Medium,
                    ),
                ) {
                    append(summaryText)
                }
                if (!expanded && inlineActivePreview.isNotEmpty()) {
                    withStyle(SpanStyle(color = colors.textMuted, fontWeight = FontWeight.Normal)) {
                        append(" · ")
                        append(inlineActivePreview)
                    }
                }
            }
        }

        Row(
            modifier = Modifier
                .clip(RoundedCornerShape(RadiusSM))
                .skeinPressScale(headerInteraction, pressedScale = 0.98f)
                .clickable(
                    interactionSource = headerInteraction,
                    indication = null,
                    role = Role.Button,
                    onClick = onToggleExpanded,
                )
                .padding(horizontal = 4.dp, vertical = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            AnimatedContent(
                targetState = hasActiveSummary,
                transitionSpec = {
                    if (reducedMotion) {
                        fadeIn(snap()) togetherWith fadeOut(snap())
                    } else {
                        fadeIn(SkeinMotion.microEffectsSpec(false)) togetherWith
                            fadeOut(SkeinMotion.exitFastEffectsSpec(false))
                    }
                },
                label = "activity-summary-badge-icon",
            ) { isActive ->
                if (isActive) {
                    ActivityCategoryLoader(
                        category = leadActive?.category.orEmpty(),
                        kind = leadActive?.kind.orEmpty(),
                        name = leadActive?.name.orEmpty(),
                        color = tokens.statusWorking,
                        modifier = Modifier.size(13.dp),
                    )
                } else {
                    Icon(
                        imageVector = Icons.Outlined.Build,
                        contentDescription = null,
                        tint = colors.textMuted,
                        modifier = Modifier.size(13.dp),
                    )
                }
            }
            Text(
                text = headerAnnotatedText,
                style = SkeinTheme.chatStyle(SkeinChatTypography.activitySubtitle).copy(
                    fontWeight = FontWeight.Medium,
                    fontFeatureSettings = "tnum",
                ),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false),
            )
            if (!expanded && summary.activeCount > 0) {
                ActivitySummaryCompactBadge(
                    label = skeinString(SkeinStr.timeline_activity_active_badge, summary.activeCount),
                    accentColor = tokens.statusWorking,
                )
            }
            if (!expanded && summary.failedCount > 0) {
                ActivitySummaryCompactBadge(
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
                    .size(15.dp)
                    .rotate(chevronRotation),
            )
        }

        AnimatedVisibility(
            visible = expanded && drawerItems.isNotEmpty(),
            enter = SkeinMotion.expandEnter(reducedMotion),
            exit = SkeinMotion.collapseExit(reducedMotion),
        ) {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 4.dp)
                    .drawBehind {
                        val barW = 2.dp.toPx()
                        drawRoundRect(
                            color = railColor,
                            topLeft = Offset(0f, 0f),
                            size = Size(barW, size.height),
                            cornerRadius = CornerRadius(barW / 2f, barW / 2f),
                        )
                    }
                    .padding(start = 10.dp),
            ) {
                Column(modifier = Modifier.fillMaxWidth()) {
                    var subagentOrdinal = 0
                    drawerItems.forEachIndexed { idx, item ->
                        if (idx > 0) {
                            Box(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .height(0.5.dp)
                                    .background(subtleBorder),
                            )
                        }
                        val isColleagueAssignment =
                            item.category == ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT &&
                                item.collab?.kind != ProtocolConstants.COLLAB_KIND_FOLLOWUP
                        if (isColleagueAssignment) {
                            subagentOrdinal++
                            ColleagueExpandedDrawerItem(
                                item = item,
                                fallbackOrdinal = subagentOrdinal,
                                turnActive = turnActive,
                                expanded = expandedItemIds[item.id] ?: false,
                                onToggle = { onToggleItem(item.id) },
                                bgWaitingIds = bgWaitingIds,
                                linkContext = linkContext,
                                onLinkClick = onLinkClick,
                                onLoadWorkspaceImage = onLoadWorkspaceImage,
                                imageCacheScopeKey = imageCacheScopeKey,
                                onOpenChildSession = onOpenChildSession,
                                isGitProject = isGitProject,
                            )
                        } else {
                            ActivityDetailRow(
                                item = item,
                                expanded = expandedItemIds[item.id] ?: false,
                                onToggle = { onToggleItem(item.id) },
                                bgActivity = if (!turnActive) activeBgTools[item.id.trim()] else null,
                                linkContext = linkContext,
                                onLinkClick = onLinkClick,
                                onLoadWorkspaceImage = onLoadWorkspaceImage,
                                imageCacheScopeKey = imageCacheScopeKey,
                            )
                        }
                    }
                    SkeinExpandedCollapseFooter(onCollapse = onToggleExpanded)
                }
            }
        }

        // 2. Preserved colleague collaboration cards stay surfaced while folded and expand
        // their full-width below-row Collaboration Ledger via onToggleItem only.
        AnimatedVisibility(
            visible = !expanded && subagents.isNotEmpty(),
            enter = SkeinMotion.expandEnter(reducedMotion),
            exit = SkeinMotion.collapseExit(reducedMotion),
        ) {
            SubagentCollabSection(
                subagents = subagents,
                expandedItemIds = expandedItemIds,
                turnActive = turnActive,
                onToggleItem = onToggleItem,
                bgWaitingIds = bgWaitingIds,
                linkContext = linkContext,
                onLinkClick = onLinkClick,
                onLoadWorkspaceImage = onLoadWorkspaceImage,
                imageCacheScopeKey = imageCacheScopeKey,
                onOpenChildSession = onOpenChildSession,
                isGitProject = isGitProject,
            )
        }
    }
}

@Composable
private fun ActivitySummaryCompactBadge(
    label: String,
    accentColor: Color,
) {
    ActivityFlatChip(label = label, accentColor = accentColor)
}

@Composable
private fun ActivityFlatChip(
    label: String,
    accentColor: Color,
) {
    val colors = SkeinTheme.colors
    val fill = lerp(colors.surfaceInset, accentColor, SKEIN_PILL_TINT_ALPHA)
    Box(
        modifier = Modifier
            .clip(RoundedCornerShape(RadiusSM))
            .background(fill)
            .padding(horizontal = 6.dp, vertical = 2.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = label,
            color = accentColor,
            style = SkeinTheme.chatStyle(SkeinChatTypography.meta).copy(
                fontWeight = FontWeight.Medium,
                fontFeatureSettings = "tnum",
            ),
            maxLines = 1,
            softWrap = false,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ActivityDetailRow(
    item: ActivityItem,
    expanded: Boolean,
    onToggle: () -> Unit,
    bgActivity: io.github.xinghe98.skein.protocol.BackgroundActivity? = null,
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
    onLinkClick: (MarkdownLinkTarget) -> Unit = {},
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    imageCacheScopeKey: String = "",
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val rowChevronDeg = SkeinMotion.rememberChevronRotation(
        expanded = expanded,
        label = "activity-row-chevron",
    )
    val isBgRunning = !item.active && bgActivity != null
    val normalizedStatus = ActivitySummaryFallback.normalizeStatus(item.status)
    val statusTint = when {
        isBgRunning -> tokens.statusBackground
        normalizedStatus == "failed" -> tokens.statusFailed
        normalizedStatus == "done" -> tokens.statusDone
        normalizedStatus == "pending" -> tokens.statusApproval
        item.active || normalizedStatus == "running" -> tokens.statusWorking
        else -> tokens.statusApproval
    }
    val statusLabel = when {
        isBgRunning -> skeinString(SkeinStr.bg_activity_running_badge)
        normalizedStatus == "failed" -> skeinString(SkeinStr.timeline_tool_failed)
        normalizedStatus == "done" -> skeinString(SkeinStr.timeline_tool_done)
        normalizedStatus == "pending" -> skeinString(SkeinStr.timeline_tool_pending)
        else -> skeinString(SkeinStr.timeline_activity_running_status)
    }
    val iconTint = when {
        isBgRunning -> tokens.statusBackground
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

    val resolvedAccessKind = remember(item.accessKind, item.kind, item.name, item.category) {
        item.accessKind.ifBlank {
            ActivitySummaryFallback.classifyActivityAccessKind(item.kind, item.name, item.category)
        }
    }
    val accessDotColor = resolveActivityAccessDotColor(resolvedAccessKind, colors, tokens)
    val accessLabel = skeinString(resolveActivityAccessLabelKey(resolvedAccessKind))
    val decisionKey = resolveApprovalDecisionStringKey(item.approvalDecision)
    val decisionTint = if (item.approvalDecision.trim().equals(ProtocolConstants.APPROVAL_DECISION_DENIED, ignoreCase = true)) {
        tokens.statusFailed
    } else {
        tokens.statusDone
    }
    val collapsedDurationText = remember(item.durationMs) {
        if (shouldShowCollapsedActivityDuration(item.durationMs)) {
            formatActivityDuration(item.durationMs)
        } else {
            ""
        }
    }

    val rowTitleStyle = SkeinTheme.chatStyle(SkeinChatTypography.activityRowTitle)
    val rowSubtitleStyle = SkeinTheme.chatStyle(SkeinChatTypography.activitySubtitle)
    val metaStyle = SkeinTheme.chatStyle(SkeinChatTypography.meta)

    Column(modifier = Modifier.fillMaxWidth()) {
        BoxWithConstraints(modifier = Modifier.fillMaxWidth()) {
            val isNarrow = maxWidth < 380.dp
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = 48.dp)
                    .clickable(role = Role.Button, onClick = onToggle)
                    .padding(horizontal = 14.dp, vertical = 10.dp),
                verticalArrangement = Arrangement.spacedBy(Space1),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .size(6.dp)
                            .clip(CircleShape)
                            .background(accessDotColor)
                            .semantics { contentDescription = accessLabel },
                    )
                    AnimatedContent(
                        targetState = item.active || isBgRunning,
                        transitionSpec = {
                            if (reducedMotion) {
                                fadeIn(snap()) togetherWith fadeOut(snap())
                            } else {
                                fadeIn(SkeinMotion.microEffectsSpec(false)) togetherWith
                                    fadeOut(SkeinMotion.exitFastEffectsSpec(false))
                            }
                        },
                        label = "activity-detail-row-icon",
                    ) { isActive ->
                        if (isActive && isBgRunning) {
                            CalmBackgroundPresenceRing(
                                color = tokens.statusBackground,
                                size = 14.dp,
                            )
                        } else if (isActive) {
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
                                rowTitleStyle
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
                                    rowSubtitleStyle
                                },
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                    if (!isNarrow) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                        ) {
                            if (item.additions > 0 || item.deletions > 0) {
                                DiffStatsText(additions = item.additions, deletions = item.deletions)
                            }
                            if (decisionKey != null) {
                                ActivityFlatChip(
                                    label = skeinString(decisionKey),
                                    accentColor = decisionTint,
                                )
                            }
                            if (!expanded && collapsedDurationText.isNotEmpty()) {
                                Text(
                                    text = collapsedDurationText,
                                    color = colors.textMuted,
                                    style = metaStyle.copy(fontFeatureSettings = "tnum"),
                                    maxLines = 1,
                                    softWrap = false,
                                )
                            }
                            ActivityFlatChip(label = statusLabel, accentColor = statusTint)
                            Icon(
                                imageVector = Icons.Outlined.ExpandMore,
                                contentDescription = null,
                                tint = colors.textMuted,
                                modifier = Modifier
                                    .size(16.dp)
                                    .rotate(rowChevronDeg),
                            )
                        }
                    } else {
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
                if (isNarrow) {
                    FlowRow(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(start = 30.dp),
                        horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                        verticalArrangement = Arrangement.spacedBy(Space1),
                        itemVerticalAlignment = Alignment.CenterVertically,
                    ) {
                        ActivityFlatChip(label = statusLabel, accentColor = statusTint)
                        if (item.additions > 0 || item.deletions > 0) {
                            DiffStatsText(additions = item.additions, deletions = item.deletions)
                        }
                        if (decisionKey != null) {
                            ActivityFlatChip(
                                label = skeinString(decisionKey),
                                accentColor = decisionTint,
                            )
                        }
                        if (!expanded && collapsedDurationText.isNotEmpty()) {
                            Text(
                                text = collapsedDurationText,
                                color = colors.textMuted,
                                style = metaStyle.copy(fontFeatureSettings = "tnum"),
                                maxLines = 1,
                                softWrap = false,
                            )
                        }
                    }
                }
            }
        }

        AnimatedVisibility(
            visible = expanded,
            enter = SkeinMotion.expandEnter(reducedMotion),
            exit = SkeinMotion.collapseExit(reducedMotion),
        ) {
            val isUnlinkedFollowUp =
                item.collab?.kind == ProtocolConstants.COLLAB_KIND_FOLLOWUP &&
                    item.collab.linkedItemId.isEmpty()
            if (isUnlinkedFollowUp) {
                CollabFollowUpDetailPanel(
                    item = item,
                    railTint = statusTint,
                    linkContext = linkContext,
                    onLinkClick = onLinkClick,
                    onLoadWorkspaceImage = onLoadWorkspaceImage,
                    imageCacheScopeKey = imageCacheScopeKey,
                    onCollapse = onToggle,
                )
            } else {
                ActivityItemDetailPanel(
                    item = item,
                    railTint = statusTint,
                    onCollapse = onToggle,
                )
            }
        }
    }
}

@Composable
internal fun ActivityItemDetailPanel(
    item: ActivityItem,
    railTint: Color,
    onCollapse: (() -> Unit)? = null,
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

    // Borderless tonal inset well with 2.dp left vertical rail (flattened single-surface discipline)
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
        Column(
            modifier = Modifier
                .weight(1f)
                .clip(RoundedCornerShape(RadiusMD))
                .background(colors.surfaceInset)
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
                            style = SkeinChatTypography.meta.copy(fontFeatureSettings = "tnum"),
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
                                .clip(RoundedCornerShape(RadiusSM))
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
                            Row(
                                modifier = Modifier
                                    .clip(RoundedCornerShape(RadiusSM))
                                    .background(copyBg)
                                    .padding(horizontal = 10.dp, vertical = 5.dp),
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
            if (onCollapse != null) {
                SkeinExpandedCollapseFooter(onCollapse = onCollapse)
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
    val tokens = SkeinTheme.tokens
    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(SpaceHair),
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(0.5.dp)
                .background(tokens.hairlineBorder),
        )
        Text(
            text = label,
            color = colors.textMuted,
            style = SkeinTheme.chatStyle(SkeinChatTypography.meta),
            fontWeight = FontWeight.SemiBold,
        )
        if (scrollableBody && useCardContainer) {
            val vScroll = rememberScrollState()
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(max = 180.dp)
                    .clip(RoundedCornerShape(RadiusSM))
                    .background(colors.background.copy(alpha = if (colors.isDark) 0.45f else 0.72f))
                    .verticalScroll(vScroll, enabled = vScroll.maxValue > 0)
                    .padding(horizontal = 10.dp, vertical = 8.dp),
            ) {
                SelectionContainer {
                    Text(
                        text = body,
                        color = bodyColor,
                        style = SkeinChatTypography.activityDetailMono,
                    )
                }
            }
        } else if (scrollableBody) {
            val vScroll = rememberScrollState()
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(max = 180.dp)
                    .verticalScroll(vScroll, enabled = vScroll.maxValue > 0),
            ) {
                SelectionContainer {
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
