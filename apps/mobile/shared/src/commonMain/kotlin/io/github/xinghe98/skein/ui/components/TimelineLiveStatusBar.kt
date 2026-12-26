package io.github.xinghe98.skein.ui.components

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.snap
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.size
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.TimelineLivePhase
import io.github.xinghe98.skein.protocol.TimelineLiveStatus
import io.github.xinghe98.skein.ui.theme.ActivityCategoryLoader
import io.github.xinghe98.skein.ui.theme.BraidedThinkingIndicator
import io.github.xinghe98.skein.ui.theme.EaseOutExpo
import io.github.xinghe98.skein.ui.theme.GentleEllipsisIndicator
import io.github.xinghe98.skein.ui.theme.SkeinChatTypography
import io.github.xinghe98.skein.ui.theme.SkeinColors
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinSurfaceTokens
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion

/**
 * Maps a canonical Layer 1 [TimelineLivePhase] to its generated i18n string key in [SkeinStr].
 */
fun timelineLiveStatusLabelKey(phase: TimelineLivePhase): String = when (phase) {
    TimelineLivePhase.NONE -> ""
    TimelineLivePhase.WAITING_APPROVAL -> SkeinStr.timeline_live_status_waiting_approval
    TimelineLivePhase.WAITING_QUESTION -> SkeinStr.timeline_live_status_waiting_question
    TimelineLivePhase.STARTING -> SkeinStr.timeline_live_status_starting
    TimelineLivePhase.RUNNING_COMMAND -> SkeinStr.timeline_live_status_running_command
    TimelineLivePhase.EDITING_FILES -> SkeinStr.timeline_live_status_editing_files
    TimelineLivePhase.SEARCHING -> SkeinStr.timeline_live_status_searching
    TimelineLivePhase.RUNNING_SUBAGENT -> SkeinStr.timeline_live_status_running_subagent
    TimelineLivePhase.RUNNING_TOOL -> SkeinStr.timeline_live_status_running_tool
    TimelineLivePhase.THINKING -> SkeinStr.timeline_live_status_thinking
    TimelineLivePhase.STREAMING -> SkeinStr.timeline_live_status_streaming
    TimelineLivePhase.WORKING -> SkeinStr.timeline_live_status_working
}

/**
 * Resolves the semantic WCAG 2.1 AA (>= 4.5:1) foreground tint for a [TimelineLivePhase]
 * strictly from design-system tokens with zero raw color literals.
 */
fun timelineLiveStatusTint(
    phase: TimelineLivePhase,
    tokens: SkeinSurfaceTokens,
    colors: SkeinColors,
): Color = when (phase) {
    TimelineLivePhase.WAITING_APPROVAL,
    TimelineLivePhase.WAITING_QUESTION,
    -> tokens.statusApproval
    TimelineLivePhase.NONE -> colors.textMuted
    else -> tokens.statusWorking
}

internal fun formatTimelineLiveStatusDetail(status: TimelineLiveStatus): String {
    val detail = status.detail.trim()
    val extraSuffix = if (status.activeCount > 1) " (+${status.activeCount - 1})" else ""
    return when {
        detail.isNotEmpty() -> "· $detail$extraSuffix"
        extraSuffix.isNotEmpty() -> "·$extraSuffix"
        else -> ""
    }
}

/**
 * Always-visible borderless bottom live-status row rendered as the tail-most item of an
 * active thread timeline before a turn finishes. Displays a semantic activity/thinking/waiting
 * loader alongside the localized phase label and optional concise detail, then unmounts cleanly
 * (zero background animation loops) once the turn settles.
 */
@Composable
fun TimelineLiveStatusBar(
    status: TimelineLiveStatus,
    modifier: Modifier = Modifier,
) {
    val reducedMotion = rememberReducedMotion()
    val rawLabelKey = timelineLiveStatusLabelKey(status.phase)
    val isDisplayable = status.active && status.phase != TimelineLivePhase.NONE && rawLabelKey.isNotEmpty()
    var lastActiveStatus by remember { mutableStateOf<TimelineLiveStatus?>(null) }
    val statusByPhase = remember { mutableStateMapOf<TimelineLivePhase, TimelineLiveStatus>() }
    SideEffect {
        if (isDisplayable) {
            lastActiveStatus = status
            statusByPhase[status.phase] = status
        }
    }
    val displayStatus = if (isDisplayable) status else lastActiveStatus

    AnimatedVisibility(
        visible = isDisplayable,
        enter = SkeinMotion.expandEnter(reducedMotion),
        exit = SkeinMotion.collapseExit(reducedMotion),
    ) {
        val activeStatus = displayStatus ?: return@AnimatedVisibility
        val labelKey = timelineLiveStatusLabelKey(activeStatus.phase)
        if (labelKey.isEmpty()) return@AnimatedVisibility

        val colors = SkeinTheme.colors
        val tokens = SkeinTheme.tokens
        val targetTint = timelineLiveStatusTint(activeStatus.phase, tokens, colors)
        val tint by animateColorAsState(
            targetValue = targetTint,
            animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
            label = "live-status-tint",
        )
        val label = skeinString(labelKey)
        val detailText = formatTimelineLiveStatusDetail(activeStatus)
        val accessibilityText = if (detailText.isNotEmpty()) "$label $detailText" else label

        Row(
            modifier = modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 20.dp)
                .semantics(mergeDescendants = true) {
                    contentDescription = accessibilityText
                },
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            AnimatedContent(
                targetState = activeStatus.phase,
                transitionSpec = {
                    if (reducedMotion) {
                        fadeIn(snap()) togetherWith fadeOut(snap())
                    } else {
                        (fadeIn(tween(durationMillis = SkeinMotion.MicroMs, easing = EaseOutExpo)) +
                            slideInVertically(tween(durationMillis = SkeinMotion.MicroMs, easing = EaseOutExpo)) { it / 3 }) togetherWith
                            (fadeOut(tween(durationMillis = SkeinMotion.ExitFastMs, easing = EaseOutExpo)) +
                                slideOutVertically(tween(durationMillis = SkeinMotion.ExitFastMs, easing = EaseOutExpo)) { -it / 3 })
                    }
                },
                label = "live-status-phase",
            ) { phase ->
                val phaseStatus = if (phase == activeStatus.phase) {
                    activeStatus
                } else {
                    statusByPhase[phase] ?: activeStatus
                }
                val phaseLabelKey = timelineLiveStatusLabelKey(phase)
                val phaseLabel = if (phaseLabelKey.isNotEmpty()) skeinString(phaseLabelKey) else label

                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Box(
                        modifier = Modifier.size(width = 18.dp, height = 16.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        when (phase) {
                            TimelineLivePhase.WAITING_APPROVAL,
                            TimelineLivePhase.WAITING_QUESTION,
                            -> {
                                GentleEllipsisIndicator(
                                    color = tint,
                                    modifier = Modifier.size(width = 18.dp, height = 12.dp),
                                )
                            }

                            TimelineLivePhase.RUNNING_COMMAND,
                            TimelineLivePhase.EDITING_FILES,
                            TimelineLivePhase.SEARCHING,
                            TimelineLivePhase.RUNNING_SUBAGENT,
                            TimelineLivePhase.RUNNING_TOOL,
                            -> {
                                val loaderCategory = phaseStatus.activityCategory.ifBlank {
                                    when (phase) {
                                        TimelineLivePhase.RUNNING_COMMAND -> ProtocolConstants.ACTIVITY_CATEGORY_COMMAND
                                        TimelineLivePhase.EDITING_FILES -> ProtocolConstants.ACTIVITY_CATEGORY_EDIT
                                        TimelineLivePhase.RUNNING_SUBAGENT -> ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT
                                        else -> ProtocolConstants.ACTIVITY_CATEGORY_TOOL
                                    }
                                }
                                val loaderKind = phaseStatus.activityKind.ifBlank {
                                    if (phase == TimelineLivePhase.SEARCHING) "search" else ""
                                }
                                ActivityCategoryLoader(
                                    category = loaderCategory,
                                    kind = loaderKind,
                                    name = phaseStatus.activityName,
                                    color = tint,
                                    mutedColor = colors.textMuted,
                                    modifier = Modifier.size(15.dp),
                                )
                            }

                            TimelineLivePhase.THINKING,
                            TimelineLivePhase.STREAMING,
                            TimelineLivePhase.STARTING,
                            TimelineLivePhase.WORKING,
                            -> {
                                BraidedThinkingIndicator(
                                    color = tint,
                                    mutedColor = tint.copy(alpha = 0.45f),
                                    modifier = Modifier.size(width = 16.dp, height = 12.dp),
                                )
                            }

                            TimelineLivePhase.NONE -> Unit
                        }
                    }

                    Text(
                        text = phaseLabel,
                        color = tint,
                        style = SkeinTheme.chatStyle(SkeinChatTypography.meta),
                        fontWeight = FontWeight.Medium,
                        maxLines = 1,
                        softWrap = false,
                    )
                }
            }

            if (detailText.isNotEmpty()) {
                Text(
                    text = detailText,
                    color = colors.textMuted,
                    style = SkeinTheme.chatStyle(SkeinChatTypography.meta).copy(fontFeatureSettings = "tnum"),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
            }
        }
    }
}
