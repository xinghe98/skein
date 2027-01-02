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
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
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
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

private enum class ReviewPanelTab {
    ARTIFACTS,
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

    val session = remember(uiState.sessions, uiState.archivedSessions, sessionId) {
        uiState.findSession(sessionId)
    }
    val project = remember(uiState.projects, session?.projectId) {
        uiState.projects.firstOrNull { it.id == session?.projectId }
    }
    val isGitProject = project?.isGit != false
    val visibleTabs = remember(isGitProject) {
        if (!isGitProject) {
            listOf(ReviewPanelTab.ARTIFACTS, ReviewPanelTab.PLAN)
        } else {
            listOf(ReviewPanelTab.DIFF, ReviewPanelTab.FILES, ReviewPanelTab.ARTIFACTS, ReviewPanelTab.PLAN)
        }
    }
    val defaultTab = if (!isGitProject) ReviewPanelTab.ARTIFACTS else ReviewPanelTab.DIFF

    var activeTab by rememberSaveable(sessionId, defaultTab) { mutableStateOf(defaultTab) }
    val resolvedTab = if (activeTab in visibleTabs) activeTab else visibleTabs.first()
    var selectedFilePath by rememberSaveable(sessionId) { mutableStateOf<String?>(null) }

    val hostId = uiState.resolveHostId(session?.hostId.orEmpty())
    val projectId = session?.projectId.orEmpty()
    val worktreeId = session?.worktreeId.orEmpty()
    val artifactsCount = uiState.artifactsForWorkspace(hostId, projectId, worktreeId)?.artifacts?.size ?: 0

    val diff = if (isGitProject) uiState.diffForSession(sessionId) else null
    val currentParsePatch by rememberUpdatedState(actions.parseUnifiedPatch)
    val filesCount by produceState(
        initialValue = if (isGitProject) diff?.files.orEmpty().size else 0,
        isGitProject,
        diff?.files,
        diff?.patch,
    ) {
        if (!isGitProject || diff == null) {
            value = 0
            return@produceState
        }
        val explicit = diff.files
        if (explicit.isNotEmpty()) {
            value = explicit.size
            return@produceState
        }
        val patch = diff.patch
        if (patch.isBlank()) {
            value = 0
            return@produceState
        }
        value = withContext(Dispatchers.Default) {
            runCatching { currentParsePatch(patch).size }.getOrDefault(0)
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

    val artifactsLabel = skeinString(SkeinStr.thread_tab_artifacts)
    val diffLabel = skeinString(SkeinStr.thread_tab_diff)
    val filesLabel = skeinString(SkeinStr.thread_tab_files)
    val planBase = skeinString(SkeinStr.thread_tab_plan)
    val planLabel = if (planSteps.isNotEmpty()) {
        "$planBase $planDoneCount/${planSteps.size}"
    } else {
        planBase
    }

    val tabLabels = visibleTabs.map { tab ->
        when (tab) {
            ReviewPanelTab.ARTIFACTS -> artifactsLabel
            ReviewPanelTab.DIFF -> diffLabel
            ReviewPanelTab.FILES -> filesLabel
            ReviewPanelTab.PLAN -> planLabel
        }
    }
    val tabBadges = visibleTabs.map { tab ->
        when (tab) {
            ReviewPanelTab.ARTIFACTS -> artifactsCount
            ReviewPanelTab.DIFF -> pendingNotesCount
            ReviewPanelTab.FILES -> filesCount
            ReviewPanelTab.PLAN -> 0
        }
    }
    val selectedTabIdx = visibleTabs.indexOf(resolvedTab).coerceAtLeast(0)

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
                labels = tabLabels,
                selectedIndex = selectedTabIdx,
                onSelect = { idx ->
                    activeTab = visibleTabs.getOrElse(idx) { defaultTab }
                },
                height = 28.dp,
                badgeCounts = tabBadges,
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 12.dp, vertical = 4.dp),
            )

            AnimatedContent(
                targetState = resolvedTab,
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
                transitionSpec = {
                    val fromIdx = visibleTabs.indexOf(initialState).coerceAtLeast(0)
                    val toIdx = visibleTabs.indexOf(targetState).coerceAtLeast(0)
                    SkeinMotion.tabSwitchTransition(
                        direction = toIdx - fromIdx,
                        reducedMotion = reducedMotion,
                    )
                },
                label = "review-panel-tab-content",
            ) { tab ->
                when (tab) {
                    ReviewPanelTab.ARTIFACTS -> ArtifactsPane(
                        sessionId = sessionId,
                        uiState = uiState,
                        actions = actions,
                        modifier = Modifier.fillMaxSize(),
                    )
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
                            if (ReviewPanelTab.DIFF in visibleTabs) {
                                activeTab = ReviewPanelTab.DIFF
                            }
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
