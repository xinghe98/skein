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
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import kotlinx.coroutines.delay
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
import io.github.xinghe98.skein.platform.currentEpochMillis
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.TimelineLivePhase
import io.github.xinghe98.skein.protocol.TimelineLiveStatus
import io.github.xinghe98.skein.ui.theme.ActivityCategoryLoader
import io.github.xinghe98.skein.ui.theme.BraidedThinkingIndicator
import io.github.xinghe98.skein.ui.theme.EaseOutExpo
import io.github.xinghe98.skein.ui.theme.GentleEllipsisIndicator
import io.github.xinghe98.skein.ui.theme.LocalSkeinAnimationsActive
import io.github.xinghe98.skein.ui.theme.SkeinChatTypography
import io.github.xinghe98.skein.ui.theme.SkeinColors
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinSurfaceTokens
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion

/**
 * Maps a canonical Layer 1 [TimelineLivePhase] to its generated i18n string key in [SkeinStr].
 */
fun timelineLiveStatusLabelKeyFor(status: TimelineLiveStatus): String {
    if (status.phase == TimelineLivePhase.WAITING_BACKGROUND) {
        return when (status.backgroundKind.trim().lowercase()) {
            ProtocolConstants.BG_ACTIVITY_COMMAND -> SkeinStr.timeline_live_status_waiting_background_command
            ProtocolConstants.BG_ACTIVITY_SUBAGENT,
            ProtocolConstants.BG_ACTIVITY_SWARM,
            -> SkeinStr.timeline_live_status_waiting_background_subagent
            ProtocolConstants.BG_ACTIVITY_TIMER -> SkeinStr.timeline_live_status_waiting_background_timer
            ProtocolConstants.BG_ACTIVITY_PEER_WATCH -> SkeinStr.timeline_live_status_waiting_background_peer
            else -> SkeinStr.timeline_live_status_waiting_background
        }
    }
    return timelineLiveStatusLabelKey(status.phase)
}

fun timelineLiveStatusLabelKey(phase: TimelineLivePhase): String = when (phase) {
    TimelineLivePhase.NONE -> ""
    TimelineLivePhase.WAITING_APPROVAL -> SkeinStr.timeline_live_status_waiting_approval
    TimelineLivePhase.WAITING_QUESTION -> SkeinStr.timeline_live_status_waiting_question
    TimelineLivePhase.WAITING_BACKGROUND -> SkeinStr.timeline_live_status_waiting_background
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
    TimelineLivePhase.WAITING_BACKGROUND -> tokens.statusBackground
    TimelineLivePhase.NONE -> colors.textMuted
    else -> tokens.statusWorking
}

internal fun formatLiveWaitElapsed(elapsedMs: Long): String {
    val totalSec = (elapsedMs.coerceAtLeast(0L) / 1000L)
    val h = totalSec / 3600L
    val m = (totalSec % 3600L) / 60L
    val s = totalSec % 60L
    return when {
        h > 0L -> "${h}h ${m}m"
        m > 0L -> "${m}m ${s}s"
        else -> "${s}s"
    }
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
    val rawLabelKey = timelineLiveStatusLabelKeyFor(status)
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
        val labelKey = timelineLiveStatusLabelKeyFor(activeStatus)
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
                val phaseLabelKey = timelineLiveStatusLabelKeyFor(phaseStatus)
                val phaseLabel = if (phaseLabelKey.isNotEmpty()) skeinString(phaseLabelKey) else label

                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Box(
                        modifier = if (phase == TimelineLivePhase.STARTING) {
                            Modifier.size(MascotStartingInlineSize)
                        } else {
                            Modifier.size(width = 18.dp, height = 16.dp)
                        },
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

                            TimelineLivePhase.WAITING_BACKGROUND -> {
                                CalmBackgroundPresenceRing(
                                    color = tint,
                                    size = 14.dp,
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

                            TimelineLivePhase.STARTING -> {
                                MascotWorkingLoadingIndicator(
                                    size = MascotStartingInlineSize,
                                    contentDescription = null,
                                )
                            }

                            TimelineLivePhase.THINKING,
                            TimelineLivePhase.STREAMING,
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

            if (activeStatus.phase == TimelineLivePhase.WAITING_BACKGROUND && activeStatus.startedAtMs > 0L) {
                val animationsActive = LocalSkeinAnimationsActive.current
                var nowMs by remember(activeStatus.startedAtMs) { mutableLongStateOf(currentEpochMillis()) }
                LaunchedEffect(activeStatus.startedAtMs, animationsActive) {
                    if (!animationsActive) return@LaunchedEffect
                    while (true) {
                        delay(1000L)
                        nowMs = currentEpochMillis()
                    }
                }
                val elapsed = formatLiveWaitElapsed(nowMs - activeStatus.startedAtMs)
                Text(
                    text = skeinString(SkeinStr.bg_activity_elapsed, elapsed),
                    color = colors.textMuted,
                    style = SkeinTheme.chatStyle(SkeinChatTypography.meta).copy(fontFeatureSettings = "tnum"),
                    maxLines = 1,
                    softWrap = false,
                )
            }
        }
    }
}
