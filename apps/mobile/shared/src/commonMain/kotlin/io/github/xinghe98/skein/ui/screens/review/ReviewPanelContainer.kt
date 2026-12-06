package io.github.xinghe98.skein.ui.screens.review

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.lerp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTokens
import io.github.xinghe98.skein.ui.theme.effectiveDuration
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion

private enum class ReviewPanelTab {
    DIFF,
    FILES,
    PLAN,
}

@Composable
fun ReviewPanelContainer(
    sessionId: String,
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val transitionDurationMs = effectiveDuration(SkeinMotion.MicroMs, reducedMotion)

    var activeTab by rememberSaveable(sessionId) { mutableStateOf(ReviewPanelTab.DIFF) }
    var selectedFilePath by rememberSaveable(sessionId) { mutableStateOf<String?>(null) }

    val diff = uiState.diffForSession(sessionId)
    val filesCount = remember(diff?.files, diff?.patch) {
        val explicit = diff?.files.orEmpty()
        if (explicit.isNotEmpty()) {
            explicit.size
        } else {
            actions.parseUnifiedPatch(diff?.patch.orEmpty()).size
        }
    }
    val planSteps = uiState.plans[sessionId].orEmpty()
    val planDoneCount = remember(planSteps) {
        planSteps.count { it.status == ProtocolConstants.PLAN_DONE }
    }
    val pendingNotesCount = uiState.pendingAnnotationsBySession[sessionId].orEmpty().size

    val containerShape = if (uiState.insetCards) {
        RoundedCornerShape(SkeinTokens.RadiusCard)
    } else {
        RoundedCornerShape(0.dp)
    }

    Surface(
        modifier = modifier
            .fillMaxSize()
            .clip(containerShape),
        shape = containerShape,
        color = if (uiState.insetCards) tokens.cardBg else colors.background,
        border = if (uiState.insetCards) BorderStroke(1.dp, tokens.hairlineBorder) else null,
    ) {
        Column(modifier = Modifier.fillMaxSize()) {
            // 3-segment top bar: [Diff | Files(N) | Plan(done/total)]
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(colors.headerBg)
                    .padding(horizontal = SkeinTokens.Space2, vertical = SkeinTokens.SpaceTight),
                horizontalArrangement = Arrangement.spacedBy(SkeinTokens.SpaceTight),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                val diffBase = skeinString(SkeinStr.thread_tab_diff)
                val diffLabel = if (pendingNotesCount > 0) "$diffBase ($pendingNotesCount)" else diffBase
                val filesLabel = "${skeinString(SkeinStr.thread_tab_files)} ($filesCount)"
                val planBase = skeinString(SkeinStr.thread_tab_plan)
                val planLabel = if (planSteps.isNotEmpty()) {
                    "$planBase ($planDoneCount/${planSteps.size})"
                } else {
                    planBase
                }

                ReviewSegmentButton(
                    label = diffLabel,
                    selected = activeTab == ReviewPanelTab.DIFF,
                    onClick = { activeTab = ReviewPanelTab.DIFF },
                    modifier = Modifier.weight(1f),
                )
                ReviewSegmentButton(
                    label = filesLabel,
                    selected = activeTab == ReviewPanelTab.FILES,
                    onClick = { activeTab = ReviewPanelTab.FILES },
                    modifier = Modifier.weight(1f),
                )
                ReviewSegmentButton(
                    label = planLabel,
                    selected = activeTab == ReviewPanelTab.PLAN,
                    onClick = { activeTab = ReviewPanelTab.PLAN },
                    modifier = Modifier.weight(1f),
                )
            }

            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(1.dp)
                    .background(tokens.hairlineBorder),
            )

            AnimatedContent(
                targetState = activeTab,
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
                transitionSpec = {
                    fadeIn(animationSpec = tween(durationMillis = transitionDurationMs)) togetherWith
                        fadeOut(animationSpec = tween(durationMillis = transitionDurationMs))
                },
                label = "review-panel-tab-content",
            ) { tab ->
                when (tab) {
                    ReviewPanelTab.DIFF -> DiffReviewPane(
                        sessionId = sessionId,
                        uiState = uiState,
                        actions = actions,
                        selectedFilePath = selectedFilePath,
                        onSelectFilePath = { selectedFilePath = it },
                        modifier = Modifier.fillMaxSize(),
                    )
                    ReviewPanelTab.FILES -> FilesTreePane(
                        sessionId = sessionId,
                        uiState = uiState,
                        actions = actions,
                        onOpenFileInDiff = { filePath ->
                            selectedFilePath = filePath
                            activeTab = ReviewPanelTab.DIFF
                        },
                        modifier = Modifier.fillMaxSize(),
                    )
                    ReviewPanelTab.PLAN -> EditablePlanPane(
                        sessionId = sessionId,
                        uiState = uiState,
                        actions = actions,
                        modifier = Modifier.fillMaxSize(),
                    )
                }
            }
        }
    }
}

@Composable
private fun ReviewSegmentButton(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    Surface(
        onClick = onClick,
        modifier = modifier.defaultMinSize(minHeight = 44.dp),
        shape = RoundedCornerShape(SkeinTokens.RadiusLG),
        color = if (selected) lerp(colors.surface, colors.accent, 0.14f) else colors.surface,
        border = BorderStroke(1.dp, if (selected) colors.accent else tokens.hairlineBorder),
    ) {
        Box(
            modifier = Modifier.padding(horizontal = SkeinTokens.Space2, vertical = SkeinTokens.Space2),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = label,
                color = if (selected) colors.accent else colors.textMuted,
                style = MaterialTheme.typography.labelMedium,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                maxLines = 1,
                softWrap = false,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}
