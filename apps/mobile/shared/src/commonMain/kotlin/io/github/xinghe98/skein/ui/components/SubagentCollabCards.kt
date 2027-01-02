package io.github.xinghe98.skein.ui.components

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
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
import androidx.compose.foundation.layout.fillMaxSize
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
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material3.Icon
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.i18n.LocalSkeinLocale
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.IsoTimeParser
import io.github.xinghe98.skein.platform.rememberPlatformClipboard
import io.github.xinghe98.skein.protocol.ActivityItem
import io.github.xinghe98.skein.protocol.ActivitySummaryFallback
import io.github.xinghe98.skein.protocol.CollabBriefSection
import io.github.xinghe98.skein.protocol.CollabSubTask
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.SubagentCollab
import io.github.xinghe98.skein.protocol.SubagentCollabFallback
import io.github.xinghe98.skein.protocol.SubagentTelemetry
import io.github.xinghe98.skein.protocol.ThroughputTier
import io.github.xinghe98.skein.protocol.TurnMetricsFallback
import io.github.xinghe98.skein.ui.screens.formatCompactTokens
import io.github.xinghe98.skein.ui.screens.formatCostUsd
import io.github.xinghe98.skein.ui.theme.ActivityCategoryLoader
import io.github.xinghe98.skein.ui.theme.LocalSkeinAnimationsActive
import io.github.xinghe98.skein.ui.theme.SkeinChatTypography
import io.github.xinghe98.skein.ui.theme.SkeinColors
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinSurfaceTokens
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.SpaceHair
import io.github.xinghe98.skein.ui.theme.SpaceTight
import io.github.xinghe98.skein.ui.theme.colleagueTone
import io.github.xinghe98.skein.ui.theme.mixOklab
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.skeinPressScale
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.min
import kotlin.math.sin
import kotlin.time.TimeSource

private const val COLLAB_PHONE_MIN_PAIR_WIDTH_DP = 300f
private const val COLLAB_TABLET_MIN_WIDTH_DP = 600f
private const val COLLAB_ACCESSIBILITY_FONT_SCALE = 1.3f
private const val COLLAB_PHONE_INITIAL_CAP = 4
private const val COLLAB_TABLET_INITIAL_CAP = 6
private const val COLLAB_SUMMARY_MAX_CHARS = 120
private val COLLAB_RULE_BULLET_REGEX = Regex("""^\s*(?:[-*+•]|\d+[.)])\s+\S""")

enum class CollabCardLayoutMode {
    WIDE,
    COMPACT,
}

data class CollabCardRowSpec(
    val items: List<ActivityItem>,
    val mode: CollabCardLayoutMode,
)

/**
 * Computes responsive colleague card rows and hidden overflow count:
 * - Accessibility (`fontScale >= 1.3f`) or narrow (`< 300dp`): stacks visible items as full-width [CollabCardLayoutMode.WIDE] rows (cap 4).
 * - Tablet (`>= 600dp`): cap 6; 1 -> WIDE, 2 -> 2-column COMPACT, >=3 -> 3-column COMPACT chunks (odd trailing single -> WIDE).
 * - Phone (`300dp..599dp`): cap 4; 1 -> WIDE, 2 -> 2-column COMPACT side-by-side pair, 3 -> pair + trailing WIDE, >=4 -> 2-column pairs (odd trailing -> WIDE).
 */
fun computeCollabRows(
    subagents: List<ActivityItem>,
    maxWidthDp: Float,
    fontScale: Float,
    showAll: Boolean,
): Pair<List<CollabCardRowSpec>, Int> {
    if (subagents.isEmpty()) return emptyList<CollabCardRowSpec>() to 0

    val forceStacked = fontScale >= COLLAB_ACCESSIBILITY_FONT_SCALE || maxWidthDp < COLLAB_PHONE_MIN_PAIR_WIDTH_DP
    val isTablet = !forceStacked && maxWidthDp >= COLLAB_TABLET_MIN_WIDTH_DP
    val initialCap = if (isTablet) COLLAB_TABLET_INITIAL_CAP else COLLAB_PHONE_INITIAL_CAP
    val visible = if (showAll || subagents.size <= initialCap) subagents else subagents.take(initialCap)
    val hiddenCount = (subagents.size - visible.size).coerceAtLeast(0)

    if (forceStacked || visible.size == 1) {
        return visible.map { CollabCardRowSpec(items = listOf(it), mode = CollabCardLayoutMode.WIDE) } to hiddenCount
    }

    val chunkSize = when {
        isTablet && visible.size >= 3 -> 3
        else -> 2
    }
    val rows = visible.chunked(chunkSize).map { chunk ->
        val mode = if (chunk.size == 1) CollabCardLayoutMode.WIDE else CollabCardLayoutMode.COMPACT
        CollabCardRowSpec(items = chunk, mode = mode)
    }
    return rows to hiddenCount
}

internal fun collabInitialCap(maxWidthDp: Float, fontScale: Float): Int =
    if (fontScale < COLLAB_ACCESSIBILITY_FONT_SCALE && maxWidthDp >= COLLAB_TABLET_MIN_WIDTH_DP) {
        COLLAB_TABLET_INITIAL_CAP
    } else {
        COLLAB_PHONE_INITIAL_CAP
    }

/**
 * Resolves canonical collaboration phase from Layer 1 [SubagentCollab.phase],
 * gracefully falling back to normalized tool status for legacy snapshots.
 */
fun resolveCollabPhase(item: ActivityItem): String {
    val raw = item.collab?.phase?.trim()?.lowercase().orEmpty()
    if (raw.isNotEmpty()) return raw
    return when (ActivitySummaryFallback.normalizeStatus(item.status)) {
        "failed" -> ProtocolConstants.COLLAB_PHASE_FAILED
        "done" -> ProtocolConstants.COLLAB_PHASE_REPORTED
        "pending" -> ProtocolConstants.COLLAB_PHASE_PENDING
        else -> ProtocolConstants.COLLAB_PHASE_WORKING
    }
}

/**
 * Returns true while the colleague is actively running or asynchronously dispatched
 * during an active parent turn (`turnActive == true`), settling calmly once the turn ends.
 */
fun isCollabLive(item: ActivityItem, turnActive: Boolean): Boolean {
    val phase = resolveCollabPhase(item)
    if (phase == ProtocolConstants.COLLAB_PHASE_FAILED ||
        phase == ProtocolConstants.COLLAB_PHASE_REPORTED ||
        phase == ProtocolConstants.COLLAB_PHASE_PENDING
    ) {
        return false
    }
    return phase == ProtocolConstants.COLLAB_PHASE_WORKING ||
        item.active ||
        (phase == ProtocolConstants.COLLAB_PHASE_DISPATCHED && turnActive)
}

/**
 * Returns true when an idle `dispatched` colleague card is tracked as running in the
 * background by the adapter while awaiting its completion wakeup.
 */
internal fun isCollabBackgroundWaiting(
    item: ActivityItem,
    live: Boolean,
    bgWaitingIds: Set<String>,
): Boolean =
    !live &&
        resolveCollabPhase(item) == ProtocolConstants.COLLAB_PHASE_DISPATCHED &&
        item.id.trim() in bgWaitingIds

/**
 * Resolves a human colleague display name, never exposing raw tool identifiers
 * such as `"invoke_subagent"` or `"Run invoke_subagent"`.
 */
fun resolveCollabDisplayName(
    item: ActivityItem,
    localeTag: String,
    fallbackOrdinal: Int,
): String {
    val collab = item.collab
    val effectiveOrdinal = collab?.ordinal?.takeIf { it > 0 } ?: fallbackOrdinal.coerceAtLeast(1)

    if (collab != null) {
        val cleanName = collab.displayName.trim()
        if (cleanName.isNotEmpty() &&
            collab.nameSource != "description" &&
            !SubagentCollabFallback.isGenericCollabName(cleanName)
        ) {
            return cleanName
        }
        val typeLabel = resolveNonGeneralistTypeLabel(collab, localeTag)
        if (typeLabel.isNotEmpty()) {
            return typeLabel
        }
        return SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_unnamed, effectiveOrdinal)
    }

    val fallbackTitle = item.title.trim()
    if (fallbackTitle.isNotEmpty() && !SubagentCollabFallback.isGenericCollabName(fallbackTitle)) {
        return fallbackTitle
    }
    return SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_unnamed, effectiveOrdinal)
}

private fun resolveNonGeneralistTypeLabel(collab: SubagentCollab, localeTag: String): String =
    when (collab.typeCode.trim().lowercase()) {
        "research" -> SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_type_research)
        "image" -> SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_type_image)
        "reviewer" -> SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_type_reviewer)
        "custom" -> collab.typeRaw.trim().takeUnless { SubagentCollabFallback.isGenericCollabName(it) }.orEmpty()
        else -> ""
    }

fun resolveCollabMonogram(item: ActivityItem, fallbackOrdinal: Int): String {
    val raw = item.collab?.monogram?.trim().orEmpty()
    if (raw.isNotEmpty()) return raw
    val ord = item.collab?.ordinal?.takeIf { it > 0 } ?: fallbackOrdinal.coerceAtLeast(1)
    return "#$ord"
}

/**
 * Resolves a clean 1-line human task summary for collapsed colleague cards.
 */
fun resolveCollabSummary(item: ActivityItem, displayName: String): String {
    val collab = item.collab
    val candidates = buildList {
        collab?.summary?.trim()?.takeIf { it.isNotEmpty() }?.let(::add)
        item.summary.trim().lineSequence().firstOrNull { it.isNotBlank() }?.trim()?.let(::add)
        val firstSection = collab?.briefSections?.firstOrNull { it.kind != "rules" && it.body.isNotBlank() }?.body
        val briefFallback = firstSection ?: collab?.brief
        if (!briefFallback.isNullOrBlank()) {
            val plain = stripMarkdownForPreview(briefFallback)
            if (plain.isNotEmpty()) add(plain)
        }
    }
    for (candidate in candidates) {
        val compact = candidate.lineSequence().firstOrNull { it.isNotBlank() }?.trim().orEmpty()
        if (compact.isEmpty()) continue
        if (compact.equals(displayName, ignoreCase = true)) continue
        if (SubagentCollabFallback.isGenericCollabName(compact)) continue
        return if (compact.length > COLLAB_SUMMARY_MAX_CHARS) {
            compact.take(COLLAB_SUMMARY_MAX_CHARS - 1).trimEnd() + "…"
        } else {
            compact
        }
    }
    return ""
}

/**
 * Resolves human-readable meta tags ordered by information value so compact cards
 * display the single most consequential attribute first:
 * isolated workspace (`branch`/`copy`) -> specialized role type -> non-inherited model -> baseline defaults.
 */
fun resolveCollabMetaTags(
    collab: SubagentCollab?,
    localeTag: String,
    isGitProject: Boolean = true,
): List<String> {
    if (collab == null) return emptyList()

    val highSignal = ArrayList<String>(3)
    val baseline = ArrayList<String>(3)

    when (collab.workspaceCode.trim().lowercase()) {
        "branch" -> if (isGitProject) highSignal.add(SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_ws_branch))
        "copy" -> highSignal.add(SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_ws_copy))
        "shared" -> baseline.add(SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_ws_shared))
    }

    when (collab.typeCode.trim().lowercase()) {
        "research" -> highSignal.add(SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_type_research))
        "image" -> highSignal.add(SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_type_image))
        "reviewer" -> highSignal.add(SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_type_reviewer))
        "custom" -> collab.typeRaw.trim().takeIf { it.isNotEmpty() }?.let(highSignal::add)
        "generalist" -> baseline.add(SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_type_generalist))
    }

    when (collab.modelCode.trim().lowercase()) {
        "pro" -> highSignal.add("Pro")
        "flash" -> highSignal.add("Flash")
        "flash_lite" -> highSignal.add("Flash Lite")
        "custom" -> collab.modelRaw.trim().takeIf { it.isNotEmpty() }?.let(highSignal::add)
        "same" -> baseline.add(SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_model_same))
    }

    return (highSignal + baseline).distinct()
}

fun formatCollabByteSize(bytes: Int): String {
    if (bytes <= 0) return "0 B"
    if (bytes < 1024) return "$bytes B"
    if (bytes < 1024 * 1024) return "${IsoTimeParser.formatOneDecimal(bytes / 1024.0)} KB"
    return "${IsoTimeParser.formatOneDecimal(bytes / (1024.0 * 1024.0))} MB"
}

internal fun resolveCollabPhaseLabel(
    phase: String,
    live: Boolean,
    localeTag: String,
    bgWaiting: Boolean = false,
): String = when {
    phase == ProtocolConstants.COLLAB_PHASE_PENDING ->
        SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_phase_pending)
    phase == ProtocolConstants.COLLAB_PHASE_FAILED ->
        SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_phase_failed)
    phase == ProtocolConstants.COLLAB_PHASE_REPORTED ->
        SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_phase_reported)
    live ->
        SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_phase_working)
    bgWaiting ->
        SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_phase_background)
    phase == ProtocolConstants.COLLAB_PHASE_DISPATCHED ->
        SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_phase_dispatched)
    else ->
        SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_phase_working)
}

internal fun resolveCollabStatusVerb(
    phase: String,
    localeTag: String,
): String = when (phase) {
    ProtocolConstants.COLLAB_PHASE_PENDING ->
        SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_phase_pending)
    ProtocolConstants.COLLAB_PHASE_FAILED ->
        SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_verb_blocked)
    ProtocolConstants.COLLAB_PHASE_REPORTED ->
        SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_verb_handoff)
    ProtocolConstants.COLLAB_PHASE_DISPATCHED ->
        SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_verb_dispatched)
    else ->
        SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_verb_working)
}

internal fun countCollabRuleItems(rulesSections: List<CollabBriefSection>): Int {
    if (rulesSections.isEmpty()) return 0
    var bullets = 0
    for (sec in rulesSections) {
        for (line in sec.body.lineSequence()) {
            if (COLLAB_RULE_BULLET_REGEX.containsMatchIn(line)) {
                bullets++
            }
        }
    }
    return if (bullets > 0) bullets else rulesSections.size
}

/**
 * Enforces row-level mutual exclusion through the existing [expandedItemIds] + [onToggleItem]
 * contract without adding a second state store or expanding the tool-use drawer.
 */
internal fun toggleCollabRowSelection(
    rowItems: List<ActivityItem>,
    expandedItemIds: Map<String, Boolean>,
    tappedId: String,
    onToggleItem: (String) -> Unit,
) {
    val openSiblings = rowItems.filter { it.id != tappedId && expandedItemIds[it.id] == true }
    for (sibling in openSiblings) {
        onToggleItem(sibling.id)
    }
    onToggleItem(tappedId)
}

/**
 * Formats a clean natural-language collaboration transcript for clipboard sharing
 * (Lead assignment -> follow-ups -> colleague status/handoff), never raw JSON.
 */
fun formatCollabHumanTranscript(
    item: ActivityItem,
    localeTag: String,
    turnActive: Boolean,
    fallbackOrdinal: Int,
    bgWaiting: Boolean = false,
): String {
    val collab = item.collab
    val leadName = SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_lead_name)
    val displayName = resolveCollabDisplayName(item, localeTag, fallbackOrdinal)
    val assignedVerb = SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_verb_assigned, displayName)
    val sections = ArrayList<String>(4)

    // 1. Lead assignment
    val assignBody = buildString {
        val briefSections = collab?.briefSections.orEmpty().filter { it.body.isNotBlank() }
        if (briefSections.isNotEmpty()) {
            briefSections.forEachIndexed { idx, sec ->
                if (idx > 0) append("\n\n")
                val label = resolveBriefSectionHeading(sec, localeTag)
                if (label.isNotEmpty()) {
                    append(label)
                    append(":\n")
                }
                append(sec.body.trim())
            }
        } else if (!collab?.brief.isNullOrBlank()) {
            append(collab!!.brief.trim())
        } else {
            val summary = resolveCollabSummary(item, displayName)
            if (summary.isNotEmpty()) append(summary)
        }
        val subTasks = collab?.subTasks.orEmpty()
        if (subTasks.isNotEmpty() && !isBriefSynthesizedFromSubTasks(briefSections, subTasks)) {
            if (isNotEmpty()) append("\n\n")
            append(SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_subtasks_header, subTasks.size))
            for (st in subTasks) {
                append("\n- ")
                if (st.name.isNotBlank()) {
                    append(st.name.trim())
                    if (st.agent.isNotBlank()) append(" (${st.agent.trim()})")
                    if (st.task.isNotBlank()) append(": ")
                }
                if (st.task.isNotBlank()) append(st.task.trim())
            }
        }
        if (collab?.briefTruncated == true && collab.briefOriginalBytes > 0) {
            if (isNotEmpty()) append("\n\n")
            append(
                SkeinStringCatalog.resolve(
                    localeTag,
                    SkeinStr.collab_brief_truncated,
                    formatCollabByteSize(collab.briefOriginalBytes),
                ),
            )
        }
    }.trim()
    if (assignBody.isNotEmpty()) {
        sections.add("$leadName $assignedVerb:\n$assignBody")
    } else {
        sections.add("$leadName $assignedVerb")
    }

    // 2. Follow-ups
    val followUpVerb = SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_verb_followup)
    for (fu in collab?.followUps.orEmpty()) {
        val text = fu.text.trim()
        if (text.isNotEmpty()) {
            sections.add("$leadName $followUpVerb:\n$text")
        }
    }

    // 3. Colleague status / handoff
    val phase = resolveCollabPhase(item)
    val live = isCollabLive(item, turnActive)
    val verb = resolveCollabStatusVerb(phase, localeTag)
    val replyBody = when {
        phase == ProtocolConstants.COLLAB_PHASE_REPORTED -> {
            collab?.handoff?.trim().orEmpty()
                .ifBlank { collab?.updates?.joinToString("\n") { it.text.trim() }?.trim().orEmpty() }
        }
        phase == ProtocolConstants.COLLAB_PHASE_FAILED -> {
            collab?.handoff?.trim().orEmpty()
                .ifBlank { item.output.trim() }
        }
        phase == ProtocolConstants.COLLAB_PHASE_PENDING -> {
            SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_phase_pending)
        }
        live -> buildString {
            append(SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_working_presence))
            for (upd in collab?.updates.orEmpty()) {
                val t = upd.text.trim()
                if (t.isNotEmpty()) append("\n· ").append(t)
            }
        }
        bgWaiting && phase == ProtocolConstants.COLLAB_PHASE_DISPATCHED -> buildString {
            append(SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_background_presence))
            for (upd in collab?.updates.orEmpty()) {
                val t = upd.text.trim()
                if (t.isNotEmpty()) append("\n· ").append(t)
            }
        }
        phase == ProtocolConstants.COLLAB_PHASE_DISPATCHED -> buildString {
            append(SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_dispatched_presence))
            for (upd in collab?.updates.orEmpty()) {
                val t = upd.text.trim()
                if (t.isNotEmpty()) append("\n· ").append(t)
            }
        }
        else -> ""
    }.trim()

    if (replyBody.isNotEmpty()) {
        sections.add("$displayName $verb:\n$replyBody")
    } else {
        sections.add("$displayName $verb")
    }

    return sections.joinToString("\n\n")
}

private fun resolveBriefSectionHeading(sec: CollabBriefSection, localeTag: String): String =
    when (sec.kind.trim().lowercase()) {
        "context" -> SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_section_context)
        "deliverable" -> SkeinStringCatalog.resolve(localeTag, SkeinStr.collab_section_deliverable)
        "task" -> ""
        else -> sec.heading.trim()
    }

private fun isBriefSynthesizedFromSubTasks(
    sections: List<CollabBriefSection>,
    subTasks: List<CollabSubTask>,
): Boolean {
    if (subTasks.size <= 1) return false
    val firstName = subTasks.first().name.trim()
    if (firstName.isEmpty()) return false
    val taskSec = sections.firstOrNull { it.kind == "task" } ?: return false
    return taskSec.body.trimStart().startsWith("- **$firstName**:")
}

private fun phaseSemanticColor(
    phase: String,
    live: Boolean,
    tone: Color,
    colors: SkeinColors,
    tokens: SkeinSurfaceTokens,
    bgWaiting: Boolean = false,
): Color = when {
    phase == ProtocolConstants.COLLAB_PHASE_FAILED -> tokens.statusFailed
    phase == ProtocolConstants.COLLAB_PHASE_REPORTED -> tokens.statusDone
    phase == ProtocolConstants.COLLAB_PHASE_PENDING -> tokens.statusApproval
    live -> tone
    bgWaiting -> tokens.statusBackground
    phase == ProtocolConstants.COLLAB_PHASE_DISPATCHED -> colors.textMuted
    else -> tone
}

/**
 * Responsive colleague collaboration section rendered directly below the folded activity summary bar:
 * - Quiet colleague count header
 * - Side-by-side 2-column (phone) / 3-column (tablet) cards when multiple colleagues run in parallel
 * - Full-width below-row Collaboration Ledger drawer with row-level mutual exclusion and geometric caret notch
 * - Overflow toggle (`N more colleagues` / `Show fewer colleagues`) for large fan-outs
 */
@Composable
internal fun SubagentCollabSection(
    subagents: List<ActivityItem>,
    expandedItemIds: Map<String, Boolean>,
    turnActive: Boolean,
    onToggleItem: (String) -> Unit,
    modifier: Modifier = Modifier,
    bgWaitingIds: Set<String> = emptySet(),
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
    onLinkClick: (MarkdownLinkTarget) -> Unit = {},
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    imageCacheScopeKey: String = "",
    onOpenChildSession: ((String) -> Unit)? = null,
    isGitProject: Boolean = true,
) {
    if (subagents.isEmpty()) return

    val colors = SkeinTheme.colors
    val reducedMotion = rememberReducedMotion()
    val fontScale = LocalDensity.current.fontScale
    var showAll by remember(subagents.firstOrNull()?.turnId) { mutableStateOf(false) }

    val ordinalById = remember(subagents) {
        buildMap(subagents.size) {
            subagents.forEachIndexed { idx, item ->
                put(item.id, item.collab?.ordinal?.takeIf { it > 0 } ?: (idx + 1))
            }
        }
    }

    BoxWithConstraints(modifier = modifier.fillMaxWidth()) {
        val availableWidthDp = maxWidth.value
        val (rows, hiddenCount) = remember(subagents, availableWidthDp, fontScale, showAll) {
            computeCollabRows(
                subagents = subagents,
                maxWidthDp = availableWidthDp,
                fontScale = fontScale,
                showAll = showAll,
            )
        }
        val initialCap = remember(availableWidthDp, fontScale) {
            collabInitialCap(availableWidthDp, fontScale)
        }

        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(SpaceTight),
        ) {
            // Quiet colleague section label
            Text(
                text = if (subagents.size == 1) {
                    skeinString(SkeinStr.collab_section_count_one)
                } else {
                    skeinString(SkeinStr.collab_section_count_other, subagents.size)
                },
                color = colors.textMuted,
                style = SkeinTheme.chatStyle(SkeinChatTypography.meta),
                fontWeight = FontWeight.Medium,
                modifier = Modifier.padding(horizontal = 4.dp),
            )

            rows.forEach { rowSpec ->
                CollabCardRowWithDrawer(
                    rowSpec = rowSpec,
                    ordinalById = ordinalById,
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

            // Overflow toggle for 5+ (phone) / 7+ (tablet) parallel colleagues
            if (hiddenCount > 0 || (showAll && subagents.size > initialCap)) {
                val overflowInteraction = remember { MutableInteractionSource() }
                val chevronDeg = SkeinMotion.rememberChevronRotation(
                    expanded = showAll,
                    label = "collab-overflow-chevron",
                )
                val overflowLabel = when {
                    showAll -> skeinString(SkeinStr.collab_less)
                    hiddenCount == 1 -> skeinString(SkeinStr.collab_more_one)
                    else -> skeinString(SkeinStr.collab_more, hiddenCount)
                }
                Surface(
                    modifier = Modifier.fillMaxWidth(),
                    shape = RoundedCornerShape(12.dp),
                    color = SkeinTheme.cardBg,
                    border = BorderStroke(0.5.dp, SkeinTheme.tokens.hairlineBorder),
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .defaultMinSize(minHeight = 48.dp)
                            .skeinPressScale(overflowInteraction, pressedScale = 0.99f)
                            .clickable(
                                interactionSource = overflowInteraction,
                                indication = null,
                                role = Role.Button,
                            ) { showAll = !showAll }
                            .padding(horizontal = 12.dp, vertical = 10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.Center,
                    ) {
                        Text(
                            text = overflowLabel,
                            color = colors.textMuted,
                            style = SkeinChatTypography.meta,
                            fontWeight = FontWeight.Medium,
                        )
                        Spacer(modifier = Modifier.size(4.dp))
                        Icon(
                            imageVector = Icons.Outlined.ExpandMore,
                            contentDescription = null,
                            tint = colors.textMuted,
                            modifier = Modifier
                                .size(16.dp)
                                .rotate(chevronDeg),
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun CollabCardRowWithDrawer(
    rowSpec: CollabCardRowSpec,
    ordinalById: Map<String, Int>,
    expandedItemIds: Map<String, Boolean>,
    turnActive: Boolean,
    onToggleItem: (String) -> Unit,
    bgWaitingIds: Set<String> = emptySet(),
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
    onLinkClick: (MarkdownLinkTarget) -> Unit = {},
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    imageCacheScopeKey: String = "",
    onOpenChildSession: ((String) -> Unit)? = null,
    isGitProject: Boolean = true,
) {
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val selectedIndexInRow = rowSpec.items.indexOfFirst { expandedItemIds[it.id] == true }
    val selectedItem = if (selectedIndexInRow >= 0) rowSpec.items[selectedIndexInRow] else null

    // Remember last active selection so collapse exit transitions stay smooth without flashing empty.
    var lastNotchIndex by remember(rowSpec.items.size) { mutableStateOf(0) }
    var lastSelectedItem by remember(rowSpec.items) { mutableStateOf<ActivityItem?>(null) }
    SideEffect {
        if (selectedIndexInRow >= 0 && selectedItem != null) {
            lastNotchIndex = selectedIndexInRow
            lastSelectedItem = selectedItem
        }
    }
    val effectiveNotchIndex = if (selectedIndexInRow >= 0) selectedIndexInRow else lastNotchIndex
    val animatedNotchIndex by animateFloatAsState(
        targetValue = effectiveNotchIndex.toFloat(),
        animationSpec = SkeinMotion.fastSpatialFloatSpring(reducedMotion),
        label = "collab-notch-position",
    )

    Column(modifier = Modifier.fillMaxWidth()) {
        if (rowSpec.mode == CollabCardLayoutMode.COMPACT) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(IntrinsicSize.Min),
                horizontalArrangement = Arrangement.spacedBy(Space2),
            ) {
                rowSpec.items.forEachIndexed { idx, item ->
                    val ord = ordinalById[item.id] ?: (idx + 1)
                    ColleagueCompactCard(
                        item = item,
                        fallbackOrdinal = ord,
                        turnActive = turnActive,
                        selected = idx == selectedIndexInRow,
                        onClick = {
                            toggleCollabRowSelection(
                                rowItems = rowSpec.items,
                                expandedItemIds = expandedItemIds,
                                tappedId = item.id,
                                onToggleItem = onToggleItem,
                            )
                        },
                        bgWaitingIds = bgWaitingIds,
                        isGitProject = isGitProject,
                        modifier = Modifier
                            .weight(1f)
                            .fillMaxHeight(),
                    )
                }
            }
        } else {
            val item = rowSpec.items.first()
            val ord = ordinalById[item.id] ?: 1
            ColleagueWideCard(
                item = item,
                fallbackOrdinal = ord,
                turnActive = turnActive,
                selected = selectedIndexInRow == 0,
                onClick = {
                    toggleCollabRowSelection(
                        rowItems = rowSpec.items,
                        expandedItemIds = expandedItemIds,
                        tappedId = item.id,
                        onToggleItem = onToggleItem,
                    )
                },
                bgWaitingIds = bgWaitingIds,
                isGitProject = isGitProject,
            )
        }

        // Full-width below-row Collaboration Ledger Drawer with geometric caret notch
        AnimatedVisibility(
            visible = selectedItem != null,
            enter = SkeinMotion.expandEnter(reducedMotion),
            exit = SkeinMotion.collapseExit(reducedMotion),
        ) {
            val activeItem = selectedItem ?: lastSelectedItem ?: return@AnimatedVisibility
            val activeOrdinal = ordinalById[activeItem.id] ?: 1
            val activeToneIndex = activeItem.collab?.toneIndex ?: (activeOrdinal - 1)
            val activeTone = tokens.colleagueTone(activeToneIndex)

            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(top = 2.dp),
            ) {
                CollabDrawerPointerNotch(
                    columnCount = rowSpec.items.size,
                    animatedIndex = animatedNotchIndex,
                    fillColor = tokens.trayBg,
                    borderColor = activeTone.copy(alpha = 0.45f),
                )
                AnimatedContent(
                    targetState = activeItem,
                    contentKey = { it.id },
                    transitionSpec = {
                        fadeIn(SkeinMotion.fastEffectsSpec(reducedMotion)) togetherWith
                            fadeOut(SkeinMotion.exitFastEffectsSpec(reducedMotion))
                    },
                    label = "collab-ledger-swap",
                ) { target ->
                    val targetOrdinal = ordinalById[target.id] ?: 1
                    ColleagueLedgerDrawer(
                        item = target,
                        fallbackOrdinal = targetOrdinal,
                        turnActive = turnActive,
                        bgWaitingIds = bgWaitingIds,
                        linkContext = linkContext,
                        onLinkClick = onLinkClick,
                        onLoadWorkspaceImage = onLoadWorkspaceImage,
                        imageCacheScopeKey = imageCacheScopeKey,
                        onOpenChildSession = onOpenChildSession,
                        onCollapse = { onToggleItem(target.id) },
                        isGitProject = isGitProject,
                    )
                }
            }
        }
    }
}

/**
 * Wide colleague card + inline Collaboration Ledger used inside the expanded
 * activity drawer so colleagues keep the exact same identity regardless of fold state.
 */
@Composable
internal fun ColleagueExpandedDrawerItem(
    item: ActivityItem,
    fallbackOrdinal: Int,
    turnActive: Boolean,
    expanded: Boolean,
    onToggle: () -> Unit,
    modifier: Modifier = Modifier,
    bgWaitingIds: Set<String> = emptySet(),
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
    onLinkClick: (MarkdownLinkTarget) -> Unit = {},
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    imageCacheScopeKey: String = "",
    onOpenChildSession: ((String) -> Unit)? = null,
    isGitProject: Boolean = true,
) {
    val reducedMotion = rememberReducedMotion()
    Column(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 10.dp, vertical = 6.dp),
        verticalArrangement = Arrangement.spacedBy(Space1),
    ) {
        ColleagueWideCard(
            item = item,
            fallbackOrdinal = fallbackOrdinal,
            turnActive = turnActive,
            selected = expanded,
            onClick = onToggle,
            bgWaitingIds = bgWaitingIds,
            isGitProject = isGitProject,
        )
        AnimatedVisibility(
            visible = expanded,
            enter = SkeinMotion.expandEnter(reducedMotion),
            exit = SkeinMotion.collapseExit(reducedMotion),
        ) {
            ColleagueLedgerDrawer(
                item = item,
                fallbackOrdinal = fallbackOrdinal,
                turnActive = turnActive,
                bgWaitingIds = bgWaitingIds,
                linkContext = linkContext,
                onLinkClick = onLinkClick,
                onLoadWorkspaceImage = onLoadWorkspaceImage,
                imageCacheScopeKey = imageCacheScopeKey,
                onOpenChildSession = onOpenChildSession,
                onCollapse = onToggle,
                isGitProject = isGitProject,
            )
        }
    }
}

@Composable
private fun ColleagueCompactCard(
    item: ActivityItem,
    fallbackOrdinal: Int,
    turnActive: Boolean,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    bgWaitingIds: Set<String> = emptySet(),
    isGitProject: Boolean = true,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val localeTag = LocalSkeinLocale.current
    val reducedMotion = rememberReducedMotion()
    val interaction = remember { MutableInteractionSource() }

    val tone = tokens.colleagueTone(item.collab?.toneIndex ?: (fallbackOrdinal - 1))
    val phase = resolveCollabPhase(item)
    val live = isCollabLive(item, turnActive)
    val bgWaiting = isCollabBackgroundWaiting(item, live, bgWaitingIds)
    val monogram = remember(item.collab?.monogram, item.collab?.ordinal, fallbackOrdinal) {
        resolveCollabMonogram(item, fallbackOrdinal)
    }
    val displayName = remember(item, localeTag, fallbackOrdinal) {
        resolveCollabDisplayName(item, localeTag, fallbackOrdinal)
    }
    val summary = remember(item, displayName) {
        resolveCollabSummary(item, displayName)
    }
    val metaTags = remember(item.collab, localeTag, isGitProject) {
        resolveCollabMetaTags(item.collab, localeTag, isGitProject)
    }
    val phaseLabel = remember(phase, live, bgWaiting, localeTag) {
        resolveCollabPhaseLabel(phase, live, localeTag, bgWaiting)
    }
    val phaseColor = phaseSemanticColor(phase, live, tone, colors, tokens, bgWaiting)
    val durationLabel = remember(item.durationMs) { formatActivityDuration(item.durationMs) }
    val collabHarness = item.collab?.harness?.trim().orEmpty()
    val configSummary = remember(item.collab) { formatCollabConfigMeta(item.collab) }
    val footerMeta = remember(configSummary, metaTags, durationLabel, displayName) {
        val primary = if (configSummary.isNotBlank()) {
            configSummary
        } else {
            metaTags.firstOrNull { !it.equals(displayName, ignoreCase = true) }
                ?: metaTags.firstOrNull().orEmpty()
        }
        listOf(primary, durationLabel).filter { it.isNotBlank() }.joinToString(" · ")
    }
    val chevronDeg = SkeinMotion.rememberChevronRotation(
        expanded = selected,
        label = "collab-compact-chevron",
    )
    var sawLive by remember(item.id) { mutableStateOf(live) }
    val handoffWeftSweep = remember(item.id) { Animatable(0f) }
    LaunchedEffect(phase, live, reducedMotion) {
        if (live) sawLive = true
        val settledNow = sawLive && phase == ProtocolConstants.COLLAB_PHASE_REPORTED
        if (settledNow && !reducedMotion) {
            sawLive = false
            handoffWeftSweep.snapTo(0f)
            handoffWeftSweep.animateTo(1f, SkeinMotion.shuttleSweepSpec(reducedMotion))
            handoffWeftSweep.snapTo(0f)
        } else if (reducedMotion || phase != ProtocolConstants.COLLAB_PHASE_REPORTED) {
            handoffWeftSweep.snapTo(0f)
        }
    }
    val cardBg by animateColorAsState(
        targetValue = lerp(SkeinTheme.cardBg, tone, if (selected) 0.11f else 0.05f),
        animationSpec = SkeinMotion.microEffectsSpec(reducedMotion),
        label = "collab-compact-bg",
    )
    val cardBorderColor by animateColorAsState(
        targetValue = tone.copy(alpha = if (selected) 0.55f else 0.28f),
        animationSpec = SkeinMotion.microEffectsSpec(reducedMotion),
        label = "collab-compact-border",
    )

    Surface(
        modifier = modifier.defaultMinSize(minHeight = 112.dp),
        shape = RoundedCornerShape(14.dp),
        color = cardBg,
        border = BorderStroke(
            width = if (selected) 1.dp else 0.5.dp,
            color = cardBorderColor,
        ),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .fillMaxHeight()
                .drawBehind {
                    val p = handoffWeftSweep.value
                    if (!reducedMotion && p in 0.001f..0.999f) {
                        val fade = (1f - p).coerceIn(0f, 1f)
                        drawLine(
                            color = tokens.statusDone.copy(alpha = fade * 0.65f),
                            start = Offset(0f, 1.dp.toPx()),
                            end = Offset(size.width * p, 1.dp.toPx()),
                            strokeWidth = 1.5.dp.toPx(),
                            cap = StrokeCap.Round,
                        )
                    }
                }
                .skeinPressScale(interaction, pressedScale = 0.985f)
                .semantics { this.selected = selected }
                .clickable(
                    interactionSource = interaction,
                    indication = null,
                    role = Role.Button,
                    onClick = onClick,
                )
                .padding(horizontal = 11.dp, vertical = 10.dp),
            verticalArrangement = Arrangement.spacedBy(Space1),
        ) {
            // Row 1: Monogram presence ring + concise phase label
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
            ) {
                ColleagueAvatarRing(
                    monogram = monogram,
                    tone = tone,
                    phase = phase,
                    live = live,
                    size = 28.dp,
                    settleKey = item.id,
                    bgWaiting = bgWaiting,
                )
                Spacer(modifier = Modifier.weight(1f))
                Text(
                    text = phaseLabel,
                    color = phaseColor,
                    style = SkeinTheme.chatStyle(SkeinChatTypography.meta),
                    fontWeight = FontWeight.Medium,
                    maxLines = 1,
                    softWrap = false,
                    overflow = TextOverflow.Ellipsis,
                )
            }

            // Row 2: Colleague display name
            Text(
                text = displayName,
                color = colors.text,
                style = SkeinTheme.chatStyle(SkeinChatTypography.activityRowTitle),
                fontWeight = FontWeight.SemiBold,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )

            // Row 3: Concise 2-line human summary (sans prose, never mono)
            if (summary.isNotBlank()) {
                Text(
                    text = summary,
                    color = colors.textMuted,
                    style = SkeinTheme.chatStyle(SkeinChatTypography.activitySubtitle),
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            }

            Spacer(modifier = Modifier.weight(1f, fill = true))

            // Row 4: Harness icon + role/model/effort config + duration + expand chevron
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                if (collabHarness.isNotBlank()) {
                    CompositionLocalProvider(LocalContentColor provides colors.textMuted) {
                        BrandLogo(
                            brand = resolveHarnessBrand(collabHarness),
                            size = 13.dp,
                            contentDescription = harnessShortName(collabHarness),
                        )
                    }
                }
                Text(
                    text = footerMeta,
                    color = colors.textMuted,
                    style = SkeinTheme.chatStyle(SkeinChatTypography.meta),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                Icon(
                    imageVector = Icons.Outlined.ExpandMore,
                    contentDescription = skeinString(
                        if (selected) SkeinStr.timeline_activity_collapse_cd else SkeinStr.timeline_activity_expand_cd,
                    ),
                    tint = if (selected) tone else colors.textMuted,
                    modifier = Modifier
                        .size(16.dp)
                        .rotate(chevronDeg),
                )
            }
        }
    }
}

@Composable
private fun ColleagueWideCard(
    item: ActivityItem,
    fallbackOrdinal: Int,
    turnActive: Boolean,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    bgWaitingIds: Set<String> = emptySet(),
    isGitProject: Boolean = true,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val localeTag = LocalSkeinLocale.current
    val reducedMotion = rememberReducedMotion()
    val interaction = remember { MutableInteractionSource() }

    val tone = tokens.colleagueTone(item.collab?.toneIndex ?: (fallbackOrdinal - 1))
    val phase = resolveCollabPhase(item)
    val live = isCollabLive(item, turnActive)
    val bgWaiting = isCollabBackgroundWaiting(item, live, bgWaitingIds)
    val monogram = remember(item.collab?.monogram, item.collab?.ordinal, fallbackOrdinal) {
        resolveCollabMonogram(item, fallbackOrdinal)
    }
    val displayName = remember(item, localeTag, fallbackOrdinal) {
        resolveCollabDisplayName(item, localeTag, fallbackOrdinal)
    }
    val summary = remember(item, displayName) {
        resolveCollabSummary(item, displayName)
    }
    val metaTags = remember(item.collab, localeTag, isGitProject) {
        resolveCollabMetaTags(item.collab, localeTag, isGitProject)
    }
    val phaseLabel = remember(phase, live, bgWaiting, localeTag) {
        resolveCollabPhaseLabel(phase, live, localeTag, bgWaiting)
    }
    val phaseColor = phaseSemanticColor(phase, live, tone, colors, tokens, bgWaiting)
    val durationLabel = remember(item.durationMs) { formatActivityDuration(item.durationMs) }
    val chevronDeg = SkeinMotion.rememberChevronRotation(
        expanded = selected,
        label = "collab-wide-chevron",
    )
    var sawLive by remember(item.id) { mutableStateOf(live) }
    val handoffWeftSweep = remember(item.id) { Animatable(0f) }
    LaunchedEffect(phase, live, reducedMotion) {
        if (live) sawLive = true
        val settledNow = sawLive && phase == ProtocolConstants.COLLAB_PHASE_REPORTED
        if (settledNow && !reducedMotion) {
            sawLive = false
            handoffWeftSweep.snapTo(0f)
            handoffWeftSweep.animateTo(1f, SkeinMotion.shuttleSweepSpec(reducedMotion))
            handoffWeftSweep.snapTo(0f)
        } else if (reducedMotion || phase != ProtocolConstants.COLLAB_PHASE_REPORTED) {
            handoffWeftSweep.snapTo(0f)
        }
    }
    val cardBg by animateColorAsState(
        targetValue = lerp(SkeinTheme.cardBg, tone, if (selected) 0.11f else 0.05f),
        animationSpec = SkeinMotion.microEffectsSpec(reducedMotion),
        label = "collab-wide-bg",
    )
    val cardBorderColor by animateColorAsState(
        targetValue = tone.copy(alpha = if (selected) 0.55f else 0.28f),
        animationSpec = SkeinMotion.microEffectsSpec(reducedMotion),
        label = "collab-wide-border",
    )

    Surface(
        modifier = modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 64.dp),
        shape = RoundedCornerShape(14.dp),
        color = cardBg,
        border = BorderStroke(
            width = if (selected) 1.dp else 0.5.dp,
            color = cardBorderColor,
        ),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .drawBehind {
                    val p = handoffWeftSweep.value
                    if (!reducedMotion && p in 0.001f..0.999f) {
                        val fade = (1f - p).coerceIn(0f, 1f)
                        drawLine(
                            color = tokens.statusDone.copy(alpha = fade * 0.65f),
                            start = Offset(0f, 1.dp.toPx()),
                            end = Offset(size.width * p, 1.dp.toPx()),
                            strokeWidth = 1.5.dp.toPx(),
                            cap = StrokeCap.Round,
                        )
                    }
                }
                .skeinPressScale(interaction, pressedScale = 0.99f)
                .semantics { this.selected = selected }
                .clickable(
                    interactionSource = interaction,
                    indication = null,
                    role = Role.Button,
                    onClick = onClick,
                )
                .padding(horizontal = 12.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            ColleagueAvatarRing(
                monogram = monogram,
                tone = tone,
                phase = phase,
                live = live,
                size = 30.dp,
                settleKey = item.id,
                bgWaiting = bgWaiting,
            )

            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(SpaceHair),
            ) {
                Text(
                    text = displayName,
                    color = colors.text,
                    style = SkeinTheme.chatStyle(SkeinChatTypography.activityRowTitle),
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                if (summary.isNotBlank()) {
                    Text(
                        text = summary,
                        color = colors.textMuted,
                        style = SkeinTheme.chatStyle(SkeinChatTypography.activitySubtitle),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                val collabHarness = item.collab?.harness?.trim().orEmpty()
                val configMeta = remember(item.collab) { formatCollabConfigMeta(item.collab) }
                val metaLine = if (configMeta.isNotBlank()) {
                    configMeta
                } else {
                    metaTags.filterNot { it.equals(displayName, ignoreCase = true) }
                        .ifEmpty { metaTags }
                        .joinToString(" · ")
                }
                if (collabHarness.isNotBlank() || metaLine.isNotBlank()) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(5.dp),
                    ) {
                        if (collabHarness.isNotBlank()) {
                            CompositionLocalProvider(LocalContentColor provides colors.textMuted) {
                                BrandLogo(
                                    brand = resolveHarnessBrand(collabHarness),
                                    size = 13.dp,
                                    contentDescription = harnessShortName(collabHarness),
                                )
                            }
                        }
                        if (metaLine.isNotBlank()) {
                            Text(
                                text = metaLine,
                                color = colors.textMuted,
                                style = SkeinTheme.chatStyle(SkeinChatTypography.meta),
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
            }

            Column(
                horizontalAlignment = Alignment.End,
                verticalArrangement = Arrangement.spacedBy(SpaceHair),
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Text(
                        text = phaseLabel,
                        color = phaseColor,
                        style = SkeinTheme.chatStyle(SkeinChatTypography.meta),
                        fontWeight = FontWeight.Medium,
                        maxLines = 1,
                        softWrap = false,
                    )
                    Icon(
                        imageVector = Icons.Outlined.ExpandMore,
                        contentDescription = skeinString(
                            if (selected) SkeinStr.timeline_activity_collapse_cd else SkeinStr.timeline_activity_expand_cd,
                        ),
                        tint = if (selected) tone else colors.textMuted,
                        modifier = Modifier
                            .size(16.dp)
                            .rotate(chevronDeg),
                    )
                }
                if (durationLabel.isNotBlank()) {
                    Text(
                        text = durationLabel,
                        color = colors.textMuted,
                        style = SkeinChatTypography.metaMono,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
            }
        }
    }
}

/**
 * Monogram avatar encircled by a live or settled semantic presence ring:
 * - Live (`working` or `dispatched && turnActive`): faint track + orbiting 110° arc (static under Reduced Motion)
 * - Background-waiting (`!live && dispatched && bgWaiting`): softer, slower 72° arc using `tokens.statusWorking` (static under Reduced Motion)
 * - Settled `dispatched`: static dashed ring
 * - `reported`: solid done ring with tiny corner check pip
 * - `failed`: solid failed ring
 * - `pending`: dotted approval ring
 */
private class AvatarRingDrawCache {
    private var solidWidth = Float.NaN
    private var solidStroke: Stroke? = null
    private var roundWidth = Float.NaN
    private var roundStroke: Stroke? = null
    private var dashWidth = Float.NaN
    private var dashOn = Float.NaN
    private var dashOff = Float.NaN
    private var dashStroke: Stroke? = null
    val checkPath = Path()

    fun solid(width: Float): Stroke {
        val existing = solidStroke
        if (existing != null && solidWidth == width) return existing
        solidWidth = width
        return Stroke(width = width).also { solidStroke = it }
    }

    fun round(width: Float): Stroke {
        val existing = roundStroke
        if (existing != null && roundWidth == width) return existing
        roundWidth = width
        return Stroke(width = width, cap = StrokeCap.Round).also { roundStroke = it }
    }

    fun dashed(width: Float, on: Float, off: Float): Stroke {
        val existing = dashStroke
        if (existing != null && dashWidth == width && dashOn == on && dashOff == off) return existing
        dashWidth = width
        dashOn = on
        dashOff = off
        return Stroke(
            width = width,
            cap = StrokeCap.Round,
            pathEffect = PathEffect.dashPathEffect(floatArrayOf(on, off), 0f),
        ).also { dashStroke = it }
    }
}
@Composable
private fun ColleagueAvatarRing(
    monogram: String,
    tone: Color,
    phase: String,
    live: Boolean,
    size: Dp,
    settleKey: String = "",
    bgWaiting: Boolean = false,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()

    // Track whether this item was ever live in this composition so historical settled
    // records mounted while scrolling do NOT replay the settle sweep.
    var sawLive by remember(settleKey) { mutableStateOf(live) }
    val reportSettleAnim = remember(settleKey) {
        Animatable(if (phase == ProtocolConstants.COLLAB_PHASE_REPORTED && !live) 1f else 0f)
    }
    LaunchedEffect(settleKey, phase, live, reducedMotion) {
        if (live) {
            sawLive = true
            if (reportSettleAnim.value != 0f) {
                reportSettleAnim.snapTo(0f)
            }
        } else if (phase == ProtocolConstants.COLLAB_PHASE_REPORTED) {
            if (reducedMotion || !sawLive) {
                if (reportSettleAnim.value != 1f) {
                    reportSettleAnim.snapTo(1f)
                }
            } else if (reportSettleAnim.value < 1f) {
                reportSettleAnim.animateTo(
                    targetValue = 1f,
                    animationSpec = SkeinMotion.shuttleSweepSpec(reducedMotion = false),
                )
            }
        } else if (reportSettleAnim.value != 0f) {
            reportSettleAnim.snapTo(0f)
        }
    }

    val animationsActive = LocalSkeinAnimationsActive.current
    val orbitAngle = remember { mutableFloatStateOf(-55f) }
    LaunchedEffect(live, bgWaiting, reducedMotion, animationsActive) {
        if ((!live && !bgWaiting) || reducedMotion) {
            orbitAngle.floatValue = -55f
            return@LaunchedEffect
        }
        if (!animationsActive) {
            return@LaunchedEffect
        }
        val cycleMs = if (live) 1600L else 4200L
        val start = TimeSource.Monotonic.markNow()
        while (isActive) {
            val elapsedMs = start.elapsedNow().inWholeMilliseconds
            orbitAngle.floatValue = ((elapsedMs % cycleMs) / cycleMs.toFloat()) * 360f
            delay(SkeinMotion.ThinkingFrameIntervalMs)
        }
    }

    val ringDraw = remember { AvatarRingDrawCache() }
    Box(
        modifier = Modifier.size(size),
        contentAlignment = Alignment.Center,
    ) {
        Canvas(
            modifier = Modifier
                .fillMaxSize()
                .clearAndSetSemantics {},
        ) {
            val minDim = min(this.size.width, this.size.height)
            if (minDim <= 2f) return@Canvas
            val cx = this.size.width * 0.5f
            val cy = this.size.height * 0.5f
            val strokePx = 1.6.dp.toPx()
            val outerR = (minDim - strokePx) * 0.5f
            val innerR = minDim * 0.36f

            // Inner tinted avatar disc
            drawCircle(
                color = tone.copy(alpha = 0.14f),
                radius = innerR,
                center = Offset(cx, cy),
            )

            when {
                phase == ProtocolConstants.COLLAB_PHASE_PENDING -> {
                    drawCircle(
                        color = tokens.statusApproval.copy(alpha = 0.80f),
                        radius = outerR,
                        center = Offset(cx, cy),
                        style = ringDraw.dashed(strokePx, 1.6.dp.toPx(), 2.6.dp.toPx()),
                    )
                }

                phase == ProtocolConstants.COLLAB_PHASE_FAILED -> {
                    drawCircle(
                        color = tokens.statusFailed.copy(alpha = 0.85f),
                        radius = outerR,
                        center = Offset(cx, cy),
                        style = ringDraw.solid(strokePx),
                    )
                }

                phase == ProtocolConstants.COLLAB_PHASE_REPORTED -> {
                    val settleP = reportSettleAnim.value.coerceIn(0f, 1f)
                    if (settleP >= 0.999f) {
                        drawCircle(
                            color = tokens.statusDone.copy(alpha = 0.78f),
                            radius = outerR,
                            center = Offset(cx, cy),
                        style = ringDraw.solid(strokePx),
                        )
                    } else {
                        drawCircle(
                            color = tokens.statusDone.copy(alpha = 0.18f),
                            radius = outerR,
                            center = Offset(cx, cy),
                        style = ringDraw.solid(strokePx),
                        )
                        drawArc(
                            color = tokens.statusDone.copy(alpha = 0.86f),
                            startAngle = -90f,
                            sweepAngle = 360f * settleP,
                            useCenter = false,
                            topLeft = Offset(cx - outerR, cy - outerR),
                            size = Size(outerR * 2f, outerR * 2f),
                        style = ringDraw.round(strokePx),
                        )
                    }
                    // Subtle corner completion badge with crisp check glyph settling cleanly
                    val pipScale = ((settleP - 0.52f) / 0.48f).coerceIn(0f, 1f)
                    if (pipScale > 0.01f) {
                        val pipR = 4.dp.toPx() * pipScale
                        val pipCenter = Offset(cx + outerR * 0.68f, cy + outerR * 0.68f)
                        drawCircle(
                            color = tokens.cardBg.copy(alpha = pipScale),
                            radius = pipR + 1.dp.toPx() * pipScale,
                            center = pipCenter,
                        )
                        drawCircle(
                            color = tokens.statusDone.copy(alpha = pipScale),
                            radius = pipR,
                            center = pipCenter,
                        )
                        val checkPath = ringDraw.checkPath.apply {
                            reset()
                            moveTo(pipCenter.x - 1.8.dp.toPx() * pipScale, pipCenter.y)
                            lineTo(
                                pipCenter.x - 0.3.dp.toPx() * pipScale,
                                pipCenter.y + 1.5.dp.toPx() * pipScale,
                            )
                            lineTo(
                                pipCenter.x + 2.0.dp.toPx() * pipScale,
                                pipCenter.y - 1.4.dp.toPx() * pipScale,
                            )
                        }
                        drawPath(
                            path = checkPath,
                            color = colors.background.copy(alpha = pipScale),
                            style = Stroke(
                                width = 1.1.dp.toPx() * pipScale,
                                cap = StrokeCap.Round,
                                join = StrokeJoin.Round,
                            ),
                        )
                    }
                }

                live -> {
                    drawCircle(
                        color = tone.copy(alpha = 0.20f),
                        radius = outerR,
                        center = Offset(cx, cy),
                        style = Stroke(width = strokePx),
                    )
                    val sweepDeg = 110f
                    val angle = orbitAngle.floatValue
                    drawArc(
                        color = tone.copy(alpha = 0.92f),
                        startAngle = angle,
                        sweepAngle = sweepDeg,
                        useCenter = false,
                        topLeft = Offset(cx - outerR, cy - outerR),
                        size = Size(outerR * 2f, outerR * 2f),
                        style = Stroke(width = strokePx * 1.08f, cap = StrokeCap.Round),
                    )
                    val tipRad = ((angle + sweepDeg) * PI / 180.0)
                    val tipX = cx + outerR * cos(tipRad).toFloat()
                    val tipY = cy + outerR * sin(tipRad).toFloat()
                    drawCircle(
                        color = tone,
                        radius = strokePx * 0.78f,
                        center = Offset(tipX, tipY),
                    )
                }

                bgWaiting -> {
                    val bgColor = tokens.statusWorking
                    drawCircle(
                        color = bgColor.copy(alpha = 0.16f),
                        radius = outerR,
                        center = Offset(cx, cy),
                        style = Stroke(width = strokePx * 0.92f),
                    )
                    drawArc(
                        color = bgColor.copy(alpha = 0.62f),
                        startAngle = orbitAngle.floatValue,
                        sweepAngle = 72f,
                        useCenter = false,
                        topLeft = Offset(cx - outerR, cy - outerR),
                        size = Size(outerR * 2f, outerR * 2f),
                        style = Stroke(width = strokePx * 0.92f, cap = StrokeCap.Round),
                    )
                }

                phase == ProtocolConstants.COLLAB_PHASE_DISPATCHED -> {
                    drawCircle(
                        color = tone.copy(alpha = 0.65f),
                        radius = outerR,
                        center = Offset(cx, cy),
                        style = Stroke(
                            width = strokePx,
                            cap = StrokeCap.Round,
                            pathEffect = PathEffect.dashPathEffect(
                                intervals = floatArrayOf(3.dp.toPx(), 2.5.dp.toPx()),
                                phase = 0f,
                            ),
                        ),
                    )
                }

                else -> {
                    drawCircle(
                        color = tone.copy(alpha = 0.45f),
                        radius = outerR,
                        center = Offset(cx, cy),
                        style = Stroke(width = strokePx),
                    )
                }
            }
        }

        Text(
            text = monogram,
            color = tone,
            fontWeight = FontWeight.Bold,
            fontSize = if (monogram.length >= 2) 9.sp else 10.5.sp,
            lineHeight = 11.sp,
            maxLines = 1,
            softWrap = false,
        )
    }
}

/**
 * Calm, slower presence ring for background-waiting subagents and tools.
 * Uses a soft 72° orbiting arc (4200ms cycle) and respects reduced motion.
 */
@Composable
internal fun CalmBackgroundPresenceRing(
    color: Color,
    modifier: Modifier = Modifier,
    size: Dp = 15.dp,
    strokeWidth: Dp = 1.5.dp,
) {
    val reducedMotion = rememberReducedMotion()
    val animationsActive = LocalSkeinAnimationsActive.current
    val orbitAngle = remember { mutableFloatStateOf(-55f) }
    LaunchedEffect(reducedMotion, animationsActive) {
        if (reducedMotion) {
            orbitAngle.floatValue = -55f
            return@LaunchedEffect
        }
        if (!animationsActive) {
            return@LaunchedEffect
        }
        val cycleMs = 4200L
        val start = TimeSource.Monotonic.markNow()
        while (isActive) {
            val elapsedMs = start.elapsedNow().inWholeMilliseconds
            orbitAngle.floatValue = ((elapsedMs % cycleMs) / cycleMs.toFloat()) * 360f
            delay(SkeinMotion.ThinkingFrameIntervalMs)
        }
    }
    Canvas(
        modifier = modifier
            .size(size)
            .clearAndSetSemantics {},
    ) {
        val minDim = min(this.size.width, this.size.height)
        if (minDim <= 2f) return@Canvas
        val cx = this.size.width * 0.5f
        val cy = this.size.height * 0.5f
        val strokePx = strokeWidth.toPx()
        val outerR = (minDim - strokePx) * 0.5f
        drawCircle(
            color = color.copy(alpha = 0.22f),
            radius = outerR,
            center = Offset(cx, cy),
            style = Stroke(width = strokePx),
        )
        drawArc(
            color = color.copy(alpha = 0.72f),
            startAngle = orbitAngle.floatValue,
            sweepAngle = 72f,
            useCenter = false,
            topLeft = Offset(cx - outerR, cy - outerR),
            size = Size(outerR * 2f, outerR * 2f),
            style = Stroke(width = strokePx, cap = StrokeCap.Round),
        )
    }
}

@Composable
private fun ColleagueMiniMonogram(
    monogram: String,
    tint: Color,
    modifier: Modifier = Modifier,
) {
    Box(
        modifier = modifier
            .size(22.dp)
            .clip(CircleShape)
            .background(tint.copy(alpha = 0.14f))
            .border(0.75.dp, tint.copy(alpha = 0.42f), CircleShape),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = monogram,
            color = tint,
            fontWeight = FontWeight.Bold,
            fontSize = if (monogram.length >= 2) 8.5.sp else 10.sp,
            lineHeight = 10.sp,
            maxLines = 1,
            softWrap = false,
        )
    }
}

@Composable
private fun CollabShuttleArrow(
    lineColor: Color,
    arrowColor: Color,
    modifier: Modifier = Modifier,
    shuttleProgress: Float = 1f,
) {
    Canvas(
        modifier = modifier
            .size(width = 28.dp, height = 14.dp)
            .clearAndSetSemantics {},
    ) {
        if (size.width <= 4f || size.height <= 4f) return@Canvas
        val p = shuttleProgress.coerceIn(0f, 1f)
        if (p <= 0.01f) return@Canvas
        val y = size.height * 0.5f
        val startX = 1.dp.toPx()
        val endX = size.width - 1.dp.toPx()
        val headW = 4.5.dp.toPx()
        val headH = 3.2.dp.toPx()
        val maxLineEnd = (endX - headW).coerceAtLeast(startX)
        val lineSweep = (p / 0.85f).coerceIn(0f, 1f)
        val currentEndX = startX + (maxLineEnd - startX) * lineSweep
        if (currentEndX > startX) {
            drawLine(
                color = lineColor,
                start = Offset(startX, y),
                end = Offset(currentEndX, y),
                strokeWidth = 1.15.dp.toPx(),
                cap = StrokeCap.Round,
                pathEffect = PathEffect.dashPathEffect(
                    intervals = floatArrayOf(3.dp.toPx(), 2.5.dp.toPx()),
                    phase = 0f,
                ),
            )
        }
        val headAlpha = ((p - 0.55f) / 0.45f).coerceIn(0f, 1f)
        if (headAlpha > 0.01f) {
            val headTipX = maxLineEnd + headW * headAlpha
            val arrowPath = Path().apply {
                moveTo(headTipX - headW, y - headH)
                lineTo(headTipX, y)
                lineTo(headTipX - headW, y + headH)
                close()
            }
            drawPath(path = arrowPath, color = arrowColor.copy(alpha = arrowColor.alpha * headAlpha))
        }
    }
}

@Composable
private fun CollabDrawerPointerNotch(
    columnCount: Int,
    animatedIndex: Float,
    fillColor: Color,
    borderColor: Color,
) {
    Canvas(
        modifier = Modifier
            .fillMaxWidth()
            .height(6.dp)
            .clearAndSetSemantics {},
    ) {
        val cols = columnCount.coerceAtLeast(1)
        val gapPx = if (cols > 1) Space2.toPx() else 0f
        val colW = (size.width - gapPx * (cols - 1)) / cols.toFloat()
        val tipX = (animatedIndex * (colW + gapPx) + colW * 0.5f)
            .coerceIn(18.dp.toPx(), (size.width - 18.dp.toPx()).coerceAtLeast(18.dp.toPx()))
        val halfBase = 6.dp.toPx()
        val bottomY = size.height + 0.5.dp.toPx()
        val topY = 0.5.dp.toPx()

        val fillPath = Path().apply {
            moveTo(tipX - halfBase, bottomY)
            lineTo(tipX, topY)
            lineTo(tipX + halfBase, bottomY)
            close()
        }
        drawPath(path = fillPath, color = fillColor)

        val borderPath = Path().apply {
            moveTo(tipX - halfBase, bottomY)
            lineTo(tipX, topY)
            lineTo(tipX + halfBase, bottomY)
        }
        drawPath(
            path = borderPath,
            color = borderColor,
            style = Stroke(width = 1.dp.toPx(), cap = StrokeCap.Round, join = StrokeJoin.Round),
        )
    }
}

/**
 * Full-width two-voice Collaboration Ledger drawer:
 * - Header: Lead `(主)` ─ ─ ─▸ Colleague `(ME)` + Copy Transcript pill button + display name & meta line
 * - Body: Chronological Lead Assignment -> Follow-ups -> Colleague Status / Handoff joined by a Selvedge dashed stitch
 * - Footer: Progressive raw payload disclosure (collapsed by default)
 */
@Composable
internal fun ColleagueLedgerDrawer(
    item: ActivityItem,
    fallbackOrdinal: Int,
    turnActive: Boolean,
    modifier: Modifier = Modifier,
    bgWaitingIds: Set<String> = emptySet(),
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
    onLinkClick: (MarkdownLinkTarget) -> Unit = {},
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    imageCacheScopeKey: String = "",
    onOpenChildSession: ((String) -> Unit)? = null,
    onCollapse: (() -> Unit)? = null,
    isGitProject: Boolean = true,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val localeTag = LocalSkeinLocale.current
    val reducedMotion = rememberReducedMotion()
    val clipboard = rememberPlatformClipboard()

    val collab = item.collab
    val tone = tokens.colleagueTone(collab?.toneIndex ?: (fallbackOrdinal - 1))
    val phase = resolveCollabPhase(item)
    val live = isCollabLive(item, turnActive)
    val bgWaiting = isCollabBackgroundWaiting(item, live, bgWaitingIds)
    val monogram = remember(collab?.monogram, collab?.ordinal, fallbackOrdinal) {
        resolveCollabMonogram(item, fallbackOrdinal)
    }
    val displayName = remember(item, localeTag, fallbackOrdinal) {
        resolveCollabDisplayName(item, localeTag, fallbackOrdinal)
    }
    val summary = remember(item, displayName) {
        resolveCollabSummary(item, displayName)
    }
    val metaTags = remember(collab, localeTag, isGitProject) {
        resolveCollabMetaTags(collab, localeTag, isGitProject)
    }
    val durationLabel = remember(item.durationMs) { formatActivityDuration(item.durationMs) }
    val phaseLabel = remember(phase, live, bgWaiting, localeTag) {
        resolveCollabPhaseLabel(phase, live, localeTag, bgWaiting)
    }
    val phaseColor = phaseSemanticColor(phase, live, tone, colors, tokens, bgWaiting)
    val statusVerb = remember(phase, localeTag) {
        resolveCollabStatusVerb(phase, localeTag)
    }
    val leadName = skeinString(SkeinStr.collab_lead_name)
    val leadMonogram = skeinString(SkeinStr.collab_lead_monogram)
    val stitchColor = remember(tone, colors.textMuted) {
        mixOklab(tone, colors.textMuted, 0.45f).copy(alpha = 0.48f)
    }
    val dividerColor = colors.text.copy(alpha = if (colors.isDark) 0.08f else 0.09f)

    val transcriptText = remember(item, localeTag, turnActive, fallbackOrdinal, bgWaiting) {
        formatCollabHumanTranscript(item, localeTag, turnActive, fallbackOrdinal, bgWaiting)
    }
    var copiedTranscript by remember(item.id) { mutableStateOf(false) }
    LaunchedEffect(copiedTranscript) {
        if (copiedTranscript) {
            delay(1500L)
            copiedTranscript = false
        }
    }

    var rulesExpanded by remember(item.id) { mutableStateOf(false) }
    var rawExpanded by remember(item.id) { mutableStateOf(false) }
    val shuttleAnim = remember(item.id) {
        Animatable(if (reducedMotion) 1f else 0f)
    }
    LaunchedEffect(item.id, reducedMotion) {
        if (reducedMotion) {
            if (shuttleAnim.value != 1f) {
                shuttleAnim.snapTo(1f)
            }
        } else if (shuttleAnim.value < 1f) {
            shuttleAnim.animateTo(
                targetValue = 1f,
                animationSpec = SkeinMotion.shuttleSweepSpec(reducedMotion = false),
            )
        }
    }

    val detailFiles = remember(item.locations, item.filePaths) {
        buildActivityDetailFileLines(item)
    }
    val allSections = collab?.briefSections.orEmpty().filter { it.body.isNotBlank() }
    val inlineSections = remember(allSections) { allSections.filter { it.kind != "rules" } }
    val rulesSections = remember(allSections) { allSections.filter { it.kind == "rules" } }
    val subTasks = collab?.subTasks.orEmpty()
    val skipSynthesizedTaskBody = remember(inlineSections, subTasks) {
        isBriefSynthesizedFromSubTasks(inlineSections, subTasks)
    }
    val startClock = remember(item.startedAt) { formatPeerClockTime(item.startedAt) }
    val endClock = remember(item.updatedAt, collab?.updates) {
        formatPeerClockTime(item.updatedAt).ifEmpty {
            collab?.updates?.lastOrNull()?.at?.let(::formatPeerClockTime).orEmpty()
        }
    }

    Surface(
        modifier = modifier.fillMaxWidth(),
        shape = RoundedCornerShape(14.dp),
        color = tokens.trayBg,
        border = BorderStroke(1.dp, tone.copy(alpha = 0.45f)),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            // 1. Ledger Header
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 12.dp, vertical = 10.dp),
                verticalArrangement = Arrangement.spacedBy(Space1),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                ) {
                    ColleagueMiniMonogram(monogram = leadMonogram, tint = colors.accent)
                    CollabShuttleArrow(
                        lineColor = stitchColor,
                        arrowColor = tone,
                        shuttleProgress = shuttleAnim.value,
                    )
                    ColleagueMiniMonogram(monogram = monogram, tint = tone)
                    Spacer(modifier = Modifier.weight(1f))

                    val childSessionId = collab?.childSessionId?.trim().orEmpty()
                    if (childSessionId.isNotEmpty() && onOpenChildSession != null) {
                        val inspectLabel = skeinString(SkeinStr.subagent_tray_action_inspect)
                        val inspectInteraction = remember { MutableInteractionSource() }
                        Box(
                            modifier = Modifier
                                .defaultMinSize(minWidth = 48.dp, minHeight = 48.dp)
                                .skeinPressScale(inspectInteraction, pressedScale = 0.95f)
                                .clip(CircleShape)
                                .clickable(
                                    interactionSource = inspectInteraction,
                                    indication = null,
                                    role = Role.Button,
                                ) {
                                    onOpenChildSession(childSessionId)
                                },
                            contentAlignment = Alignment.Center,
                        ) {
                            Surface(
                                shape = CircleShape,
                                color = lerp(SkeinTheme.chipBg, colors.accent, 0.14f),
                                border = BorderStroke(0.5.dp, colors.accent.copy(alpha = 0.35f)),
                            ) {
                                Text(
                                    text = inspectLabel,
                                    color = colors.accent,
                                    style = MaterialTheme.typography.labelSmall,
                                    fontWeight = FontWeight.Medium,
                                    maxLines = 1,
                                    softWrap = false,
                                    modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
                                )
                            }
                        }
                    }

                    // 48.dp touch-target Copy Transcript pill button
                    val copyLabel = skeinString(
                        if (copiedTranscript) {
                            SkeinStr.timeline_activity_copied_detail
                        } else {
                            SkeinStr.collab_copy_transcript
                        },
                    )
                    val copyBg by animateColorAsState(
                        targetValue = if (copiedTranscript) {
                            lerp(SkeinTheme.chipBg, tokens.statusDone, 0.18f)
                        } else {
                            SkeinTheme.chipBg
                        },
                        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
                        label = "collab-copy-bg",
                    )
                    val copyInteraction = remember { MutableInteractionSource() }
                    Box(
                        modifier = Modifier
                            .defaultMinSize(minWidth = 48.dp, minHeight = 48.dp)
                            .skeinPressScale(copyInteraction, pressedScale = 0.95f)
                            .clip(CircleShape)
                            .clickable(
                                interactionSource = copyInteraction,
                                indication = null,
                                role = Role.Button,
                            ) {
                                clipboard.copyText("collab_transcript", transcriptText)
                                copiedTranscript = true
                            },
                        contentAlignment = Alignment.Center,
                    ) {
                        Surface(
                            shape = CircleShape,
                            color = copyBg,
                            border = BorderStroke(0.5.dp, dividerColor),
                        ) {
                            Row(
                                modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(5.dp),
                            ) {
                                Icon(
                                    imageVector = if (copiedTranscript) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                                    contentDescription = copyLabel,
                                    tint = if (copiedTranscript) tokens.statusDone else colors.text,
                                    modifier = Modifier.size(13.dp),
                                )
                                Text(
                                    text = copyLabel,
                                    color = if (copiedTranscript) tokens.statusDone else colors.text,
                                    style = MaterialTheme.typography.labelSmall,
                                    fontWeight = FontWeight.Medium,
                                    maxLines = 1,
                                    softWrap = false,
                                )
                            }
                        }
                    }
                }

                Text(
                    text = displayName,
                    color = colors.text,
                    style = SkeinTheme.chatStyle(SkeinChatTypography.activitySummaryTitle),
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )

                val metaParts = buildList {
                    add(phaseLabel)
                    if (durationLabel.isNotBlank()) add(durationLabel)
                    metaTags.filterNot { it.equals(displayName, ignoreCase = true) }.forEach(::add)
                }
                if (metaParts.isNotEmpty()) {
                    Text(
                        text = buildAnnotatedString {
                            withStyle(SpanStyle(color = phaseColor, fontWeight = FontWeight.Medium)) {
                                append(metaParts.first())
                            }
                            if (metaParts.size > 1) {
                                withStyle(SpanStyle(color = colors.textMuted)) {
                                    append(" · ")
                                    append(metaParts.drop(1).joinToString(" · "))
                                }
                            }
                        },
                        style = SkeinTheme.chatStyle(SkeinChatTypography.meta),
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }

            val showTelemetryStrip = hasSubagentTelemetryStripContent(item, collab)
            if (showTelemetryStrip && collab != null) {
                SubagentRunTelemetryStrip(
                    item = item,
                    collab = collab,
                    localeTag = localeTag,
                )
            } else {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(0.5.dp)
                        .background(dividerColor),
                )
            }

            // 2. Two-Voice Chronological Ledger Body (bounded deterministic scroll; only intercepts drags when overflowing)
            val ledgerScroll = rememberScrollState()
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(max = 380.dp)
                    .verticalScroll(ledgerScroll, enabled = ledgerScroll.maxValue > 0)
                    .padding(horizontal = 12.dp, vertical = 10.dp),
            ) {
                // Entry A: Lead Assignment
                CollabLedgerEntry(
                    monogram = leadMonogram,
                    monogramTint = colors.accent,
                    speakerName = leadName,
                    verbText = skeinString(SkeinStr.collab_verb_assigned, displayName),
                    clockText = startClock,
                    showStitchBelow = true,
                    stitchColor = stitchColor,
                ) {
                    Column(
                        modifier = Modifier.fillMaxWidth(),
                        verticalArrangement = Arrangement.spacedBy(Space2),
                    ) {
                        val visibleSections = if (skipSynthesizedTaskBody) {
                            inlineSections.filterNot { it.kind == "task" }
                        } else {
                            inlineSections
                        }

                        if (visibleSections.isNotEmpty()) {
                            visibleSections.forEach { sec ->
                                val secLabel = resolveBriefSectionHeading(sec, localeTag)
                                Column(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalArrangement = Arrangement.spacedBy(SpaceHair),
                                ) {
                                    if (secLabel.isNotEmpty()) {
                                        Text(
                                            text = secLabel,
                                            color = colors.textMuted,
                                            style = SkeinChatTypography.meta,
                                            fontWeight = FontWeight.SemiBold,
                                        )
                                    }
                                    MarkdownText(
                                        markdown = sec.body.trim(),
                                        linkContext = linkContext,
                                        onLinkClick = onLinkClick,
                                        compactMuted = false,
                                        onLoadWorkspaceImage = onLoadWorkspaceImage,
                                        imageCacheScopeKey = imageCacheScopeKey,
                                        modifier = Modifier.fillMaxWidth(),
                                    )
                                }
                            }
                        } else if (!skipSynthesizedTaskBody && !collab?.brief.isNullOrBlank()) {
                            MarkdownText(
                                markdown = collab!!.brief.trim(),
                                linkContext = linkContext,
                                onLinkClick = onLinkClick,
                                compactMuted = false,
                                onLoadWorkspaceImage = onLoadWorkspaceImage,
                                imageCacheScopeKey = imageCacheScopeKey,
                                modifier = Modifier.fillMaxWidth(),
                            )
                        } else if (subTasks.isEmpty() && summary.isNotBlank()) {
                            SelectionContainer {
                                Text(
                                    text = summary,
                                    color = colors.text,
                                    style = SkeinChatTypography.body,
                                )
                            }
                        }

                        // Parallel SubTasks (if present, e.g., omp task fan-out)
                        if (subTasks.isNotEmpty()) {
                            Column(
                                modifier = Modifier.fillMaxWidth(),
                                verticalArrangement = Arrangement.spacedBy(Space1),
                            ) {
                                Text(
                                    text = skeinString(SkeinStr.collab_subtasks_header, subTasks.size),
                                    color = colors.textMuted,
                                    style = SkeinChatTypography.meta,
                                    fontWeight = FontWeight.SemiBold,
                                )
                                subTasks.forEach { st ->
                                    Surface(
                                        modifier = Modifier.fillMaxWidth(),
                                        shape = RoundedCornerShape(10.dp),
                                        color = SkeinTheme.cardBg,
                                        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                                    ) {
                                        Column(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .padding(horizontal = 10.dp, vertical = 8.dp),
                                            verticalArrangement = Arrangement.spacedBy(SpaceHair),
                                        ) {
                                            Row(
                                                modifier = Modifier.fillMaxWidth(),
                                                verticalAlignment = Alignment.CenterVertically,
                                                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                                            ) {
                                                if (st.name.isNotBlank()) {
                                                    Text(
                                                        text = st.name,
                                                        color = colors.text,
                                                        style = SkeinChatTypography.activityRowTitle,
                                                        fontWeight = FontWeight.SemiBold,
                                                        maxLines = 1,
                                                        overflow = TextOverflow.Ellipsis,
                                                        modifier = Modifier.weight(1f, fill = false),
                                                    )
                                                }
                                                if (st.agent.isNotBlank()) {
                                                    SkeinPill(
                                                        label = st.agent,
                                                        accentColor = tone,
                                                        monospace = true,
                                                    )
                                                }
                                            }
                                            if (st.task.isNotBlank()) {
                                                Text(
                                                    text = st.task,
                                                    color = colors.textMuted,
                                                    style = SkeinChatTypography.activitySubtitle,
                                                )
                                            }
                                        }
                                    }
                                }
                            }
                        }

                        // Truncation notice for historical snapshots
                        if (collab?.briefTruncated == true && collab.briefOriginalBytes > 0) {
                            Text(
                                text = skeinString(
                                    SkeinStr.collab_brief_truncated,
                                    formatCollabByteSize(collab.briefOriginalBytes),
                                ),
                                color = colors.textMuted,
                                style = SkeinChatTypography.meta,
                            )
                        }

                        // Collapsible Ground Rules (folded by default)
                        if (rulesSections.isNotEmpty()) {
                            val ruleCount = remember(rulesSections) { countCollabRuleItems(rulesSections) }
                            val rulesChevronDeg = SkeinMotion.rememberChevronRotation(
                                expanded = rulesExpanded,
                                label = "collab-rules-chevron",
                            )
                            Column(
                                modifier = Modifier.fillMaxWidth(),
                                verticalArrangement = Arrangement.spacedBy(Space1),
                            ) {
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .defaultMinSize(minHeight = 44.dp)
                                        .clip(RoundedCornerShape(10.dp))
                                        .clickable(role = Role.Button) { rulesExpanded = !rulesExpanded }
                                        .padding(horizontal = 4.dp, vertical = 6.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                                ) {
                                    Icon(
                                        imageVector = Icons.Outlined.ExpandMore,
                                        contentDescription = null,
                                        tint = colors.textMuted,
                                        modifier = Modifier
                                            .size(16.dp)
                                            .rotate(rulesChevronDeg),
                                    )
                                    Text(
                                        text = skeinString(SkeinStr.collab_rules_fold, ruleCount),
                                        color = colors.textMuted,
                                        style = SkeinChatTypography.meta,
                                        fontWeight = FontWeight.Medium,
                                    )
                                }
                                AnimatedVisibility(
                                    visible = rulesExpanded,
                                    enter = SkeinMotion.expandEnter(reducedMotion),
                                    exit = SkeinMotion.collapseExit(reducedMotion),
                                ) {
                                    Surface(
                                        modifier = Modifier.fillMaxWidth(),
                                        shape = RoundedCornerShape(10.dp),
                                        color = SkeinTheme.cardBg,
                                        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                                    ) {
                                        Column(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .padding(horizontal = 10.dp, vertical = 8.dp),
                                            verticalArrangement = Arrangement.spacedBy(Space2),
                                        ) {
                                            rulesSections.forEach { sec ->
                                                Column(
                                                    modifier = Modifier.fillMaxWidth(),
                                                    verticalArrangement = Arrangement.spacedBy(SpaceHair),
                                                ) {
                                                    if (sec.heading.isNotBlank()) {
                                                        Text(
                                                            text = sec.heading,
                                                            color = colors.textMuted,
                                                            style = SkeinChatTypography.meta,
                                                            fontWeight = FontWeight.SemiBold,
                                                        )
                                                    }
                                                    MarkdownText(
                                                        markdown = sec.body.trim(),
                                                        linkContext = linkContext,
                                                        onLinkClick = onLinkClick,
                                                        compactMuted = true,
                                                        onLoadWorkspaceImage = onLoadWorkspaceImage,
                                                        imageCacheScopeKey = imageCacheScopeKey,
                                                        modifier = Modifier.fillMaxWidth(),
                                                    )
                                                }
                                            }
                                        }
                                    }
                                }
                            }
                        }

                        // Referenced workspace files as compact tonal chips
                        if (detailFiles.isNotEmpty()) {
                            FlowRow(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                                verticalArrangement = Arrangement.spacedBy(Space1),
                            ) {
                                detailFiles.forEach { fileLine ->
                                    Surface(
                                        shape = RoundedCornerShape(8.dp),
                                        color = SkeinTheme.cardBg,
                                        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                                    ) {
                                        Row(
                                            modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(5.dp),
                                        ) {
                                            PeerFileGlyph(color = colors.textMuted)
                                            Text(
                                                text = fileLine,
                                                color = colors.textMuted,
                                                style = SkeinTypographyTokens.monoSmall,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                        }
                                    }
                                }
                            }
                        }
                    }
                }

                // Entry B: Linked Lead Follow-ups (send_message)
                val followUps = collab?.followUps.orEmpty().filter { it.text.isNotBlank() }
                followUps.forEach { fu ->
                    CollabLedgerEntry(
                        monogram = leadMonogram,
                        monogramTint = colors.accent,
                        speakerName = leadName,
                        verbText = skeinString(SkeinStr.collab_verb_followup),
                        clockText = formatPeerClockTime(fu.at),
                        showStitchBelow = true,
                        stitchColor = stitchColor,
                    ) {
                        MarkdownText(
                            markdown = fu.text.trim(),
                            linkContext = linkContext,
                            onLinkClick = onLinkClick,
                            compactMuted = false,
                            onLoadWorkspaceImage = onLoadWorkspaceImage,
                            imageCacheScopeKey = imageCacheScopeKey,
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }

                // Entry C: Colleague Status / Handoff Reply
                CollabLedgerEntry(
                    monogram = monogram,
                    monogramTint = tone,
                    speakerName = displayName,
                    verbText = statusVerb,
                    clockText = endClock,
                    showStitchBelow = false,
                    stitchColor = stitchColor,
                ) {
                    Column(
                        modifier = Modifier.fillMaxWidth(),
                        verticalArrangement = Arrangement.spacedBy(Space1),
                    ) {
                        val updates = collab?.updates.orEmpty().filter { it.text.isNotBlank() }
                        when {
                            phase == ProtocolConstants.COLLAB_PHASE_REPORTED -> {
                                val handoff = collab?.handoff?.trim().orEmpty()
                                if (handoff.isNotEmpty()) {
                                    MarkdownText(
                                        markdown = handoff,
                                        linkContext = linkContext,
                                        onLinkClick = onLinkClick,
                                        compactMuted = false,
                                        onLoadWorkspaceImage = onLoadWorkspaceImage,
                                        imageCacheScopeKey = imageCacheScopeKey,
                                        modifier = Modifier.fillMaxWidth(),
                                    )
                                } else if (updates.isNotEmpty()) {
                                    CollabProgressUpdatesList(updates = updates.map { it.text })
                                } else {
                                    Text(
                                        text = phaseLabel,
                                        color = tokens.statusDone,
                                        style = SkeinChatTypography.activitySubtitle,
                                    )
                                }
                            }

                            phase == ProtocolConstants.COLLAB_PHASE_FAILED -> {
                                val errBody = collab?.handoff?.trim().orEmpty()
                                    .ifBlank { item.output.trim() }
                                    .ifBlank { phaseLabel }
                                Surface(
                                    modifier = Modifier.fillMaxWidth(),
                                    shape = RoundedCornerShape(10.dp),
                                    color = lerp(SkeinTheme.cardBg, tokens.statusFailed, 0.08f),
                                    border = BorderStroke(1.dp, tokens.statusFailed.copy(alpha = 0.35f)),
                                ) {
                                    MarkdownText(
                                        markdown = errBody,
                                        linkContext = linkContext,
                                        onLinkClick = onLinkClick,
                                        compactMuted = false,
                                        onLoadWorkspaceImage = onLoadWorkspaceImage,
                                        imageCacheScopeKey = imageCacheScopeKey,
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .padding(horizontal = 10.dp, vertical = 8.dp),
                                    )
                                }
                            }

                            phase == ProtocolConstants.COLLAB_PHASE_PENDING -> {
                                Text(
                                    text = phaseLabel,
                                    color = tokens.statusApproval,
                                    style = SkeinChatTypography.activitySubtitle,
                                )
                            }

                            live -> {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                                ) {
                                    ActivityCategoryLoader(
                                        category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                                        kind = item.kind,
                                        name = item.name,
                                        color = tone,
                                        modifier = Modifier.size(16.dp),
                                    )
                                    Text(
                                        text = skeinString(SkeinStr.collab_working_presence),
                                        color = colors.textMuted,
                                        style = SkeinChatTypography.activitySubtitle,
                                        modifier = Modifier.weight(1f),
                                    )
                                }
                                if (updates.isNotEmpty()) {
                                    CollabProgressUpdatesList(updates = updates.map { it.text })
                                }
                            }

                            bgWaiting -> {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                                ) {
                                    CalmBackgroundPresenceRing(
                                        color = tokens.statusWorking,
                                        size = 15.dp,
                                    )
                                    Text(
                                        text = skeinString(SkeinStr.collab_background_presence),
                                        color = colors.textMuted,
                                        style = SkeinChatTypography.activitySubtitle,
                                        modifier = Modifier.weight(1f),
                                    )
                                }
                                if (updates.isNotEmpty()) {
                                    CollabProgressUpdatesList(updates = updates.map { it.text })
                                }
                            }

                            phase == ProtocolConstants.COLLAB_PHASE_DISPATCHED -> {
                                Text(
                                    text = skeinString(SkeinStr.collab_dispatched_presence),
                                    color = colors.textMuted,
                                    style = SkeinChatTypography.activitySubtitle,
                                )
                                if (updates.isNotEmpty()) {
                                    CollabProgressUpdatesList(updates = updates.map { it.text })
                                }
                            }
                        }
                    }
                }
            }

            // 3. Quiet Footer: Progressive Raw Payload Disclosure + inline Collapse button
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(0.5.dp)
                    .background(dividerColor),
            )
            val rawChevronDeg = SkeinMotion.rememberChevronRotation(
                expanded = rawExpanded,
                label = "collab-raw-chevron",
            )
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 4.dp, vertical = 2.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(SpaceTight),
            ) {
                Row(
                    modifier = Modifier
                        .weight(1f)
                        .defaultMinSize(minHeight = 36.dp)
                        .clip(RoundedCornerShape(6.dp))
                        .clickable(role = Role.Button) { rawExpanded = !rawExpanded }
                        .padding(horizontal = 8.dp, vertical = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.ExpandMore,
                        contentDescription = null,
                        tint = colors.textMuted,
                        modifier = Modifier
                            .size(16.dp)
                            .rotate(rawChevronDeg),
                    )
                    Text(
                        text = skeinString(
                            if (rawExpanded) SkeinStr.collab_raw_hide else SkeinStr.collab_raw_toggle,
                        ),
                        color = colors.textMuted,
                        style = SkeinChatTypography.meta,
                        fontWeight = FontWeight.Medium,
                    )
                }
                if (onCollapse != null && !rawExpanded) {
                    SkeinInlineCollapseButton(onCollapse = onCollapse)
                }
            }

            AnimatedVisibility(
                visible = rawExpanded,
                enter = SkeinMotion.expandEnter(reducedMotion),
                exit = SkeinMotion.collapseExit(reducedMotion),
            ) {
                Column(
                    modifier = Modifier.fillMaxWidth(),
                    verticalArrangement = Arrangement.spacedBy(Space1),
                ) {
                    val rawIds = buildList {
                        if (item.name.isNotBlank()) add(item.name.trim())
                        if (item.id.isNotBlank()) add(item.id.trim())
                        if (!collab?.conversationId.isNullOrBlank()) add(collab!!.conversationId.trim())
                    }.joinToString(" · ")
                    if (rawIds.isNotBlank()) {
                        SelectionContainer {
                            Text(
                                text = rawIds,
                                color = colors.textMuted,
                                style = SkeinTypographyTokens.monoSmall,
                                modifier = Modifier.padding(horizontal = 16.dp),
                            )
                        }
                    }
                    ActivityItemDetailPanel(
                        item = item,
                        railTint = phaseColor,
                    )
                    if (onCollapse != null) {
                        SkeinExpandedCollapseFooter(onCollapse = onCollapse)
                    }
                }
            }
        }
    }
}

@Composable
private fun CollabLedgerEntry(
    monogram: String,
    monogramTint: Color,
    speakerName: String,
    verbText: String,
    clockText: String,
    showStitchBelow: Boolean,
    stitchColor: Color,
    content: @Composable () -> Unit,
) {
    val colors = SkeinTheme.colors

    Column(modifier = Modifier.fillMaxWidth()) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            ColleagueMiniMonogram(monogram = monogram, tint = monogramTint)
            Text(
                text = buildAnnotatedString {
                    withStyle(SpanStyle(color = colors.text, fontWeight = FontWeight.SemiBold)) {
                        append(speakerName)
                    }
                    if (verbText.isNotBlank()) {
                        append(' ')
                        withStyle(SpanStyle(color = colors.textMuted, fontWeight = FontWeight.Normal)) {
                            append(verbText)
                        }
                    }
                },
                style = SkeinChatTypography.activityRowTitle,
                modifier = Modifier.weight(1f),
            )
            if (clockText.isNotBlank()) {
                Text(
                    text = clockText,
                    color = colors.textMuted,
                    style = SkeinChatTypography.metaMono,
                    maxLines = 1,
                    softWrap = false,
                )
            }
        }

        Box(
            modifier = Modifier
                .fillMaxWidth()
                .then(
                    if (showStitchBelow) {
                        Modifier.drawBehind {
                            val x = 11.dp.toPx()
                            val topY = 2.dp.toPx()
                            val bottomY = (size.height - 2.dp.toPx()).coerceAtLeast(topY)
                            if (bottomY > topY) {
                                drawLine(
                                    color = stitchColor,
                                    start = Offset(x, topY),
                                    end = Offset(x, bottomY),
                                    strokeWidth = 1.25.dp.toPx(),
                                    cap = StrokeCap.Round,
                                    pathEffect = PathEffect.dashPathEffect(
                                        intervals = floatArrayOf(2.5.dp.toPx(), 2.5.dp.toPx()),
                                        phase = 0f,
                                    ),
                                )
                            }
                        }
                    } else {
                        Modifier
                    },
                )
                .padding(
                    start = 30.dp,
                    top = 4.dp,
                    bottom = if (showStitchBelow) 12.dp else 2.dp,
                ),
        ) {
            content()
        }
    }
}

@Composable
private fun CollabProgressUpdatesList(updates: List<String>) {
    val colors = SkeinTheme.colors
    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(SpaceHair),
    ) {
        updates.forEach { line ->
            Text(
                text = "· ${line.trim()}",
                color = colors.textMuted,
                style = SkeinChatTypography.meta,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

/**
 * Humanized expanded detail body for unlinked `send_message` follow-ups inside the
 * expanded activity drawer: shows the human follow-up note with progressive raw payload disclosure.
 */
@Composable
internal fun CollabFollowUpDetailPanel(
    item: ActivityItem,
    railTint: Color,
    modifier: Modifier = Modifier,
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
    onLinkClick: (MarkdownLinkTarget) -> Unit = {},
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    imageCacheScopeKey: String = "",
    onCollapse: (() -> Unit)? = null,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    var rawExpanded by remember(item.id) { mutableStateOf(false) }
    val rawChevronDeg = SkeinMotion.rememberChevronRotation(
        expanded = rawExpanded,
        label = "collab-followup-raw-chevron",
    )

    val collab = item.collab
    val noteBody = collab?.brief?.trim().orEmpty()
        .ifBlank { collab?.summary?.trim().orEmpty() }
        .ifBlank { item.summary.trim() }
    val recipient = collab?.recipient?.trim().orEmpty()
    val clockText = remember(item.startedAt) { formatPeerClockTime(item.startedAt) }

    Column(
        modifier = modifier
            .fillMaxWidth()
            .padding(start = 14.dp, end = 14.dp, bottom = 10.dp),
        verticalArrangement = Arrangement.spacedBy(Space1),
    ) {
        Surface(
            modifier = Modifier.fillMaxWidth(),
            shape = RoundedCornerShape(12.dp),
            color = tokens.trayBg,
            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
        ) {
            Column(modifier = Modifier.fillMaxWidth()) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 12.dp, vertical = 10.dp),
                    verticalArrangement = Arrangement.spacedBy(Space1),
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        ColleagueMiniMonogram(
                            monogram = skeinString(SkeinStr.collab_lead_monogram),
                            tint = colors.accent,
                        )
                        Text(
                            text = buildAnnotatedString {
                                withStyle(SpanStyle(color = colors.text, fontWeight = FontWeight.SemiBold)) {
                                    append(skeinString(SkeinStr.collab_lead_name))
                                }
                                append(' ')
                                withStyle(SpanStyle(color = colors.textMuted)) {
                                    append(skeinString(SkeinStr.collab_verb_followup))
                                    if (recipient.isNotEmpty()) {
                                        append(" · ")
                                        append(recipient)
                                    }
                                }
                            },
                            style = SkeinChatTypography.activityRowTitle,
                            modifier = Modifier.weight(1f),
                        )
                        if (clockText.isNotBlank()) {
                            Text(
                                text = clockText,
                                color = colors.textMuted,
                                style = SkeinChatTypography.metaMono,
                                maxLines = 1,
                                softWrap = false,
                            )
                        }
                    }

                    if (noteBody.isNotEmpty()) {
                        MarkdownText(
                            markdown = noteBody,
                            linkContext = linkContext,
                            onLinkClick = onLinkClick,
                            compactMuted = false,
                            onLoadWorkspaceImage = onLoadWorkspaceImage,
                            imageCacheScopeKey = imageCacheScopeKey,
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(start = 30.dp),
                        )
                    }
                }

                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(0.5.dp)
                        .background(tokens.hairlineBorder),
                )
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 4.dp, vertical = 2.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                ) {
                    Row(
                        modifier = Modifier
                            .weight(1f)
                            .defaultMinSize(minHeight = 36.dp)
                            .clip(RoundedCornerShape(6.dp))
                            .clickable(role = Role.Button) { rawExpanded = !rawExpanded }
                            .padding(horizontal = 8.dp, vertical = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.ExpandMore,
                            contentDescription = null,
                            tint = colors.textMuted,
                            modifier = Modifier
                                .size(16.dp)
                                .rotate(rawChevronDeg),
                        )
                        Text(
                            text = skeinString(
                                if (rawExpanded) SkeinStr.collab_raw_hide else SkeinStr.collab_raw_toggle,
                            ),
                            color = colors.textMuted,
                            style = SkeinChatTypography.meta,
                            fontWeight = FontWeight.Medium,
                        )
                    }
                    if (onCollapse != null && !rawExpanded) {
                        SkeinInlineCollapseButton(onCollapse = onCollapse)
                    }
                }

                AnimatedVisibility(
                    visible = rawExpanded,
                    enter = SkeinMotion.expandEnter(reducedMotion),
                    exit = SkeinMotion.collapseExit(reducedMotion),
                ) {
                    Column(modifier = Modifier.fillMaxWidth()) {
                        ActivityItemDetailPanel(item = item, railTint = railTint)
                        if (onCollapse != null) {
                            SkeinExpandedCollapseFooter(onCollapse = onCollapse)
                        }
                    }
                }
            }
        }
    }
}

/**
 * Formats the concise `role · model · effort` metadata line displayed on collapsed
 * subagent colleague cards (wide & compact 2-column). Returns empty string when none
 * of the structured fields are populated so callers fall back to legacy meta tags.
 */
internal fun formatCollabConfigMeta(collab: SubagentCollab?): String {
    if (collab == null) return ""
    val role = collab.role.trim()
    val model = collab.modelDisplay.trim().ifEmpty { collab.modelRaw.trim() }
    val effort = collab.effort.trim()
    return listOf(role, model, effort).filter { it.isNotEmpty() }.joinToString(" · ")
}

internal fun hasSubagentTelemetryStripContent(
    item: ActivityItem,
    collab: SubagentCollab?,
): Boolean {
    if (collab == null) return false
    if (collab.harness.isNotBlank() ||
        collab.modelDisplay.isNotBlank() ||
        collab.modelRaw.isNotBlank() ||
        collab.role.isNotBlank() ||
        collab.effort.isNotBlank()
    ) {
        return true
    }
    val m = collab.metrics ?: return false
    return m.costUsd > 0.0 ||
        m.tokensPerSec > 0.0 ||
        m.totalTokens > 0L ||
        m.durationMs > 0L ||
        m.ttftMs > 0L ||
        item.durationMs > 0L
}

/**
 * Formats subagent USD spend following anti-fake-data discipline: returns empty string when
 * [metrics] has no positive finite cost so `$0.00` is never fabricated for running or unknown runs.
 */
internal fun formatSubagentCostText(metrics: SubagentTelemetry?): String {
    if (metrics == null) return ""
    val usd = metrics.costUsd
    if (usd.isNaN() || usd.isInfinite() || usd <= 0.0) return ""
    val base = formatCostUsd(usd, metrics.costSource)
    if (base.isEmpty() || base == "—") return ""
    val prefix = if (metrics.costSource.trim().equals(ProtocolConstants.USAGE_COST_SOURCE_ESTIMATED, ignoreCase = true)) {
        "~"
    } else {
        ""
    }
    return prefix + base
}

/**
 * Formats compact total tokens plus non-zero breakdown (`in`, `out`, `cached`, `reasoning`, `cache_write`).
 * Returns empty string when [metrics] has no positive token total.
 */
internal fun formatSubagentTokensSummary(
    metrics: SubagentTelemetry?,
    localeTag: String,
): String {
    if (metrics == null) return ""
    val effectiveTotal = if (metrics.totalTokens > 0L) {
        metrics.totalTokens
    } else {
        metrics.inputTokens + metrics.outputTokens
    }
    if (effectiveTotal <= 0L) return ""
    val totalStr = "${formatCompactTokens(effectiveTotal, localeTag)} tok"
    val parts = buildList {
        if (metrics.inputTokens > 0L) {
            add(
                SkeinStringCatalog.resolve(
                    localeTag,
                    SkeinStr.collab_telemetry_in,
                    formatCompactTokens(metrics.inputTokens, localeTag),
                ),
            )
        }
        if (metrics.outputTokens > 0L) {
            add(
                SkeinStringCatalog.resolve(
                    localeTag,
                    SkeinStr.collab_telemetry_out,
                    formatCompactTokens(metrics.outputTokens, localeTag),
                ),
            )
        }
        if (metrics.cachedTokens > 0L) {
            add(
                SkeinStringCatalog.resolve(
                    localeTag,
                    SkeinStr.collab_telemetry_cached,
                    formatCompactTokens(metrics.cachedTokens, localeTag),
                ),
            )
        }
        if (metrics.reasoningTokens > 0L) {
            add(
                SkeinStringCatalog.resolve(
                    localeTag,
                    SkeinStr.collab_telemetry_reasoning,
                    formatCompactTokens(metrics.reasoningTokens, localeTag),
                ),
            )
        }
        if (metrics.cacheWriteTokens > 0L) {
            add(
                SkeinStringCatalog.resolve(
                    localeTag,
                    SkeinStr.timeline_turn_metrics_detail_cache_write,
                    formatCompactTokens(metrics.cacheWriteTokens, localeTag),
                ),
            )
        }
    }
    return if (parts.isEmpty()) totalStr else "$totalStr (${parts.joinToString(" · ")})"
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun SubagentRunTelemetryStrip(
    item: ActivityItem,
    collab: SubagentCollab,
    localeTag: String,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val metrics = collab.metrics
    val monoTnum = remember {
        SkeinChatTypography.metaMono.copy(fontFeatureSettings = "tnum")
    }

    val harnessKey = collab.harness.trim()
    val modelLabel = collab.modelDisplay.trim().ifEmpty { collab.modelRaw.trim() }
    val effortLabel = collab.effort.trim()
    val roleLabel = collab.role.trim()

    val configText = remember(harnessKey, modelLabel, effortLabel) {
        buildList {
            if (harnessKey.isNotEmpty()) add(harnessShortName(harnessKey))
            if (modelLabel.isNotEmpty()) add(modelLabel)
            if (effortLabel.isNotEmpty()) add(effortLabel)
        }.joinToString(" · ")
    }

    val costText = remember(metrics) { formatSubagentCostText(metrics) }
    val tps = metrics?.tokensPerSec?.takeIf { it > 0.0 && !it.isNaN() && !it.isInfinite() } ?: 0.0
    val speedTier = remember(metrics?.throughputTier, tps) {
        when (metrics?.throughputTier?.trim()?.lowercase().orEmpty()) {
            "fast" -> ThroughputTier.FAST
            "steady" -> ThroughputTier.STEADY
            "slow" -> ThroughputTier.SLOW
            else -> TurnMetricsFallback.throughputSpeedTier(tps)
        }
    }
    val speedColor = when (speedTier) {
        ThroughputTier.FAST -> tokens.statusDone
        ThroughputTier.STEADY -> tokens.statusWorking
        ThroughputTier.SLOW, ThroughputTier.NONE -> colors.textMuted
    }
    val tokensSummary = remember(metrics, localeTag) {
        formatSubagentTokensSummary(metrics, localeTag)
    }
    val durationMs = (metrics?.durationMs ?: 0L).takeIf { it > 0L }
        ?: item.durationMs.takeIf { it > 0L }
        ?: 0L
    val durationText = remember(durationMs) {
        if (durationMs > 0L) TurnMetricsFallback.formatTurnDurationMs(durationMs) else ""
    }
    val ttftMs = metrics?.ttftMs?.takeIf { it > 0L } ?: 0L
    val ttftText = remember(ttftMs, localeTag) {
        if (ttftMs > 0L) {
            SkeinStringCatalog.resolve(
                localeTag,
                SkeinStr.collab_telemetry_ttft,
                TurnMetricsFallback.formatTurnDurationMs(ttftMs),
            )
        } else {
            ""
        }
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .background(SkeinTheme.cardBg),
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(1.dp)
                .background(tokens.hairlineBorder),
        )
        FlowRow(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp, vertical = 8.dp),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            // 1. Config: Harness logo + Harness · Model · Effort + subtle role pill
            if (harnessKey.isNotEmpty() || configText.isNotEmpty() || roleLabel.isNotEmpty()) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    if (harnessKey.isNotEmpty()) {
                        CompositionLocalProvider(LocalContentColor provides colors.textMuted) {
                            BrandLogo(
                                brand = resolveHarnessBrand(harnessKey),
                                size = 13.dp,
                                contentDescription = harnessShortName(harnessKey),
                            )
                        }
                    }
                    if (configText.isNotEmpty()) {
                        Text(
                            text = configText,
                            color = colors.text,
                            style = SkeinChatTypography.meta,
                            fontWeight = FontWeight.Medium,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    if (roleLabel.isNotEmpty()) {
                        Surface(
                            shape = RoundedCornerShape(4.dp),
                            color = SkeinTheme.chipBg,
                            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                        ) {
                            Text(
                                text = roleLabel,
                                color = colors.textMuted,
                                style = SkeinChatTypography.meta,
                                fontWeight = FontWeight.Medium,
                                maxLines = 1,
                                softWrap = false,
                                modifier = Modifier.padding(horizontal = 5.dp, vertical = 1.dp),
                            )
                        }
                    }
                    if (collab.ephemeral) {
                        Text(
                            text = skeinString(SkeinStr.collab_telemetry_ephemeral),
                            color = colors.textMuted,
                            style = SkeinChatTypography.meta,
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }
            }

            // 2. Cost (strictly omitted when <= 0 / unknown)
            if (costText.isNotEmpty()) {
                Text(
                    text = costText,
                    color = colors.text,
                    style = monoTnum,
                    fontWeight = FontWeight.Medium,
                    maxLines = 1,
                    softWrap = false,
                )
            }

            // 3. Speed: 5-bar logarithmic micro meter + tok/s tinted by tier
            if (tps > 0.0) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    SubagentThroughputMicroMeter(
                        filledBars = TurnMetricsFallback.throughputBarCount(tps),
                        activeColor = speedColor,
                        inactiveColor = colors.textMuted.copy(alpha = 0.24f),
                    )
                    Text(
                        text = TurnMetricsFallback.formatThroughputTps(tps, estimated = false),
                        color = speedColor,
                        style = monoTnum,
                        fontWeight = FontWeight.Medium,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
            }

            // 4. Tokens: compact total + non-zero breakdown
            if (tokensSummary.isNotEmpty()) {
                Text(
                    text = tokensSummary,
                    color = colors.textMuted,
                    style = monoTnum,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }

            // 5. Duration & TTFT (strictly omitted when <= 0)
            val timingText = listOf(durationText, ttftText).filter { it.isNotEmpty() }.joinToString(" · ")
            if (timingText.isNotEmpty()) {
                Text(
                    text = timingText,
                    color = colors.textMuted,
                    style = monoTnum,
                    maxLines = 1,
                    softWrap = false,
                )
            }
        }
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(1.dp)
                .background(tokens.hairlineBorder),
        )
    }
}

@Composable
private fun SubagentThroughputMicroMeter(
    filledBars: Int,
    activeColor: Color,
    inactiveColor: Color,
    modifier: Modifier = Modifier,
) {
    val heights = remember { listOf(4.dp, 6.dp, 8.dp, 10.dp, 12.dp) }
    val clamped = filledBars.coerceIn(0, heights.size)
    Row(
        modifier = modifier.clearAndSetSemantics {},
        verticalAlignment = Alignment.Bottom,
        horizontalArrangement = Arrangement.spacedBy(1.5.dp),
    ) {
        heights.forEachIndexed { idx, barHeight ->
            Box(
                modifier = Modifier
                    .width(2.dp)
                    .height(barHeight)
                    .clip(RoundedCornerShape(1.dp))
                    .background(if (idx < clamped) activeColor else inactiveColor),
            )
        }
    }
}
