package io.github.xinghe98.skein.ui.screens.review

import androidx.compose.animation.AnimatedContent
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Surface
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.SkeinSlidingPillBar
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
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
        RoundedCornerShape(12.dp)
    } else {
        RoundedCornerShape(0.dp)
    }

    val diffLabel = skeinString(SkeinStr.thread_tab_diff)
    val filesLabel = skeinString(SkeinStr.thread_tab_files)
    val planBase = skeinString(SkeinStr.thread_tab_plan)
    val planLabel = if (planSteps.isNotEmpty()) {
        "$planBase $planDoneCount/${planSteps.size}"
    } else {
        planBase
    }

    Surface(
        modifier = modifier
            .fillMaxSize()
            .clip(containerShape),
        shape = containerShape,
        color = if (uiState.insetCards) SkeinTheme.cardBg else colors.background,
        border = if (uiState.insetCards) BorderStroke(0.5.dp, tokens.hairlineBorder) else null,
    ) {
        Column(modifier = Modifier.fillMaxSize()) {
            SkeinSlidingPillBar(
                labels = listOf(diffLabel, filesLabel, planLabel),
                selectedIndex = activeTab.ordinal,
                onSelect = { idx ->
                    activeTab = ReviewPanelTab.entries.getOrElse(idx) { ReviewPanelTab.DIFF }
                },
                height = 28.dp,
                badgeCounts = listOf(pendingNotesCount, filesCount, 0),
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 12.dp, vertical = 4.dp),
            )

            AnimatedContent(
                targetState = activeTab,
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
                transitionSpec = {
                    SkeinMotion.tabSwitchTransition(
                        direction = targetState.ordinal - initialState.ordinal,
                        reducedMotion = reducedMotion,
                    )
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
