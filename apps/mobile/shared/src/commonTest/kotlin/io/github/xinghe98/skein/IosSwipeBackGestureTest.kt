package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.platform.PlatformBuildInfo
import io.github.xinghe98.skein.platform.platformInteractiveSwipeBackEnabled
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.state.DetailRoute
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SettingsCategory
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.IosSwipeBackDefaults
import io.github.xinghe98.skein.ui.components.SwipeBackSlopDecision
import io.github.xinghe98.skein.ui.components.computeSwipeBackDragFraction
import io.github.xinghe98.skein.ui.components.computeSwipeBackEdgeShadowAlpha
import io.github.xinghe98.skein.ui.components.computeSwipeBackProgressVelocity
import io.github.xinghe98.skein.ui.components.evaluateSwipeBackSlop
import io.github.xinghe98.skein.ui.components.isWithinSwipeBackEdge
import io.github.xinghe98.skein.ui.components.shouldCommitSwipeBack
import io.github.xinghe98.skein.ui.screens.CompactRoute
import io.github.xinghe98.skein.ui.screens.resolveCompactBackTargetRoute
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class IosSwipeBackGestureTest {

    @Test
    fun platformCapabilityEnablesInteractiveSwipeBackOnIosOnly() {
        val expectedIos = PlatformBuildInfo.targetPlatform == ProtocolConstants.UPDATE_TARGET_IOS
        assertEquals(expectedIos, platformInteractiveSwipeBackEnabled)
    }

    @Test
    fun edgeHitZoneAcceptsLeadingEdgeOnlyAndRespectsContainerCapAndRtl() {
        // Standard iPhone width (390pt * 3 = 1170px), edge width 96px (32pt)
        assertTrue(isWithinSwipeBackEdge(downX = 0f, containerWidthPx = 1170f, edgeWidthPx = 96f))
        assertTrue(isWithinSwipeBackEdge(downX = 48f, containerWidthPx = 1170f, edgeWidthPx = 96f))
        assertTrue(isWithinSwipeBackEdge(downX = 96f, containerWidthPx = 1170f, edgeWidthPx = 96f))
        assertFalse(isWithinSwipeBackEdge(downX = 96.5f, containerWidthPx = 1170f, edgeWidthPx = 96f))
        assertFalse(isWithinSwipeBackEdge(downX = 500f, containerWidthPx = 1170f, edgeWidthPx = 96f))
        assertFalse(isWithinSwipeBackEdge(downX = -1f, containerWidthPx = 1170f, edgeWidthPx = 96f))

        // Narrow pane caps effective edge to 25% of container width (e.g. 200px * 0.25 = 50px)
        assertTrue(isWithinSwipeBackEdge(downX = 50f, containerWidthPx = 200f, edgeWidthPx = 96f))
        assertFalse(isWithinSwipeBackEdge(downX = 51f, containerWidthPx = 200f, edgeWidthPx = 96f))

        // RTL mirrors the activation zone to the trailing (right) edge
        assertTrue(isWithinSwipeBackEdge(downX = 1170f, containerWidthPx = 1170f, edgeWidthPx = 96f, isRtl = true))
        assertTrue(isWithinSwipeBackEdge(downX = 1074f, containerWidthPx = 1170f, edgeWidthPx = 96f, isRtl = true))
        assertFalse(isWithinSwipeBackEdge(downX = 1073f, containerWidthPx = 1170f, edgeWidthPx = 96f, isRtl = true))
        assertFalse(isWithinSwipeBackEdge(downX = 20f, containerWidthPx = 1170f, edgeWidthPx = 96f, isRtl = true))

        // Non-finite or non-positive geometry is safely rejected
        assertFalse(isWithinSwipeBackEdge(downX = Float.NaN, containerWidthPx = 1000f, edgeWidthPx = 96f))
        assertFalse(isWithinSwipeBackEdge(downX = 10f, containerWidthPx = 0f, edgeWidthPx = 96f))
        assertFalse(isWithinSwipeBackEdge(downX = 10f, containerWidthPx = 1000f, edgeWidthPx = 0f))
    }

    @Test
    fun slopEvaluationCommitsRightwardDominantDragAndYieldsToVerticalOrLeftwardMotion() {
        val slop = 24f

        // Small jitter below touch slop stays undecided
        assertEquals(SwipeBackSlopDecision.UNDECIDED, evaluateSwipeBackSlop(directedDx = 10f, dy = 4f, touchSlopPx = slop))
        assertEquals(SwipeBackSlopDecision.UNDECIDED, evaluateSwipeBackSlop(directedDx = 0f, dy = 0f, touchSlopPx = slop))

        // Pure rightward drag past touch slop commits
        assertEquals(SwipeBackSlopDecision.COMMIT, evaluateSwipeBackSlop(directedDx = 24f, dy = 0f, touchSlopPx = slop))
        assertEquals(SwipeBackSlopDecision.COMMIT, evaluateSwipeBackSlop(directedDx = 30f, dy = 12f, touchSlopPx = slop))

        // Pure vertical scroll rejects cleanly so LazyColumn/ScrollView is never hijacked
        assertEquals(SwipeBackSlopDecision.REJECT, evaluateSwipeBackSlop(directedDx = 4f, dy = 26f, touchSlopPx = slop))
        assertEquals(SwipeBackSlopDecision.REJECT, evaluateSwipeBackSlop(directedDx = 4f, dy = -26f, touchSlopPx = slop))

        // Ambiguous 45-degree diagonal yields to vertical scroll
        assertEquals(SwipeBackSlopDecision.REJECT, evaluateSwipeBackSlop(directedDx = 26f, dy = 26f, touchSlopPx = slop))

        // Leftward drag immediately rejects
        assertEquals(SwipeBackSlopDecision.REJECT, evaluateSwipeBackSlop(directedDx = -14f, dy = 0f, touchSlopPx = slop))

        // Non-finite input safely rejects
        assertEquals(SwipeBackSlopDecision.REJECT, evaluateSwipeBackSlop(directedDx = Float.NaN, dy = 0f, touchSlopPx = slop))
    }

    @Test
    fun commitDecisionBalancesDistanceThresholdRightwardFlingAndLeftwardCancelFlick() {
        val commitVel = 1260f // 420dp * 3
        val cancelVel = 900f // 300dp * 3

        // Slow drag past 35% threshold commits
        assertTrue(shouldCommitSwipeBack(dragFraction = 0.35f, directedVelocityPxPerSec = 0f, commitVelocityPxPerSec = commitVel, cancelVelocityPxPerSec = cancelVel))
        assertTrue(shouldCommitSwipeBack(dragFraction = 0.60f, directedVelocityPxPerSec = 100f, commitVelocityPxPerSec = commitVel, cancelVelocityPxPerSec = cancelVel))

        // Slow drag below 35% cancels
        assertFalse(shouldCommitSwipeBack(dragFraction = 0.34f, directedVelocityPxPerSec = 200f, commitVelocityPxPerSec = commitVel, cancelVelocityPxPerSec = cancelVel))
        assertFalse(shouldCommitSwipeBack(dragFraction = 0.10f, directedVelocityPxPerSec = 0f, commitVelocityPxPerSec = commitVel, cancelVelocityPxPerSec = cancelVel))

        // Fast rightward flick commits even at small distance (>= 2%)
        assertTrue(shouldCommitSwipeBack(dragFraction = 0.05f, directedVelocityPxPerSec = commitVel, commitVelocityPxPerSec = commitVel, cancelVelocityPxPerSec = cancelVel))
        assertTrue(shouldCommitSwipeBack(dragFraction = 0.02f, directedVelocityPxPerSec = commitVel + 400f, commitVelocityPxPerSec = commitVel, cancelVelocityPxPerSec = cancelVel))

        // Micro-tap jitter (< 2%) does not commit even with noisy velocity
        assertFalse(shouldCommitSwipeBack(dragFraction = 0.01f, directedVelocityPxPerSec = commitVel * 2f, commitVelocityPxPerSec = commitVel, cancelVelocityPxPerSec = cancelVel))

        // Deliberate leftward flick back cancels even if dragged past 35%
        assertFalse(shouldCommitSwipeBack(dragFraction = 0.55f, directedVelocityPxPerSec = -cancelVel, commitVelocityPxPerSec = commitVel, cancelVelocityPxPerSec = cancelVel))
        assertFalse(shouldCommitSwipeBack(dragFraction = 0.80f, directedVelocityPxPerSec = -cancelVel - 500f, commitVelocityPxPerSec = commitVel, cancelVelocityPxPerSec = cancelVel))

        // Non-finite inputs never throw or accidentally commit
        assertFalse(shouldCommitSwipeBack(dragFraction = Float.NaN, directedVelocityPxPerSec = Float.POSITIVE_INFINITY, commitVelocityPxPerSec = commitVel, cancelVelocityPxPerSec = cancelVel))
    }

    @Test
    fun dragFractionVelocityNormalizationAndShadowAlphaStayBounded() {
        assertEquals(0f, computeSwipeBackDragFraction(directedOffsetPx = -40f, containerWidthPx = 1000f))
        assertEquals(0.25f, computeSwipeBackDragFraction(directedOffsetPx = 250f, containerWidthPx = 1000f), 1e-5f)
        assertEquals(1f, computeSwipeBackDragFraction(directedOffsetPx = 1500f, containerWidthPx = 1000f))
        assertEquals(0f, computeSwipeBackDragFraction(directedOffsetPx = 200f, containerWidthPx = 0f))

        // Positive rightward drag velocity yields negative detailProgress velocity (toward 0f)
        assertEquals(-2f, computeSwipeBackProgressVelocity(directedVelocityPxPerSec = 2000f, containerWidthPx = 1000f), 1e-5f)
        assertEquals(1.5f, computeSwipeBackProgressVelocity(directedVelocityPxPerSec = -1500f, containerWidthPx = 1000f), 1e-5f)
        assertEquals(
            -IosSwipeBackDefaults.MaxNormalizedVelocityPerSec,
            computeSwipeBackProgressVelocity(directedVelocityPxPerSec = 999_999f, containerWidthPx = 1000f),
            1e-5f,
        )
        assertEquals(0f, computeSwipeBackProgressVelocity(directedVelocityPxPerSec = Float.NaN, containerWidthPx = 1000f))

        // Edge shadow is completely invisible at settled endpoints (0f and 1f) and proportional mid-drag
        assertEquals(0f, computeSwipeBackEdgeShadowAlpha(0f))
        assertEquals(0f, computeSwipeBackEdgeShadowAlpha(1f))
        assertEquals(0f, computeSwipeBackEdgeShadowAlpha(0.0005f))
        assertEquals(0f, computeSwipeBackEdgeShadowAlpha(0.9995f))
        assertEquals(
            IosSwipeBackDefaults.MaxEdgeShadowAlpha * 0.5f,
            computeSwipeBackEdgeShadowAlpha(0.5f),
            1e-5f,
        )
    }

    @Test
    fun resolveCompactBackTargetRoutePredictsMainTabsAndLevel2DetailUnderlays() {
        val parent = Session(id = "sess-parent", hostId = "h1", projectId = "p1", title = "Parent")
        val ephemeralChild = Session(
            id = "sess-child",
            hostId = "h1",
            projectId = "p1",
            title = "Child",
            parentSessionId = "sess-parent",
            ephemeral = true,
        )
        val standaloneChild = Session(
            id = "sess-standalone",
            hostId = "h1",
            projectId = "p1",
            title = "Standalone",
            parentSessionId = "sess-parent",
            ephemeral = false,
        )
        val orphanChild = Session(
            id = "sess-orphan",
            hostId = "h1",
            projectId = "p1",
            title = "Orphan",
            parentSessionId = "sess-missing",
            ephemeral = true,
        )

        val state = SkeinUiState(
            sessions = listOf(parent, ephemeralChild, standaloneChild, orphanChild),
        )

        assertNull(resolveCompactBackTargetRoute(CompactRoute.MainTabs, state))
        assertEquals(CompactRoute.MainTabs, resolveCompactBackTargetRoute(CompactRoute.Approvals, state))
        assertEquals(CompactRoute.MainTabs, resolveCompactBackTargetRoute(CompactRoute.ArchivedSessions, state))
        assertEquals(
            CompactRoute.MainTabs,
            resolveCompactBackTargetRoute(CompactRoute.SettingsDetail(SettingsCategory.APPEARANCE), state),
        )
        assertEquals(CompactRoute.MainTabs, resolveCompactBackTargetRoute(CompactRoute.Thread(null), state))
        assertEquals(CompactRoute.MainTabs, resolveCompactBackTargetRoute(CompactRoute.Thread("sess-parent"), state))
        assertEquals(CompactRoute.MainTabs, resolveCompactBackTargetRoute(CompactRoute.Thread("sess-standalone"), state))
        assertEquals(CompactRoute.MainTabs, resolveCompactBackTargetRoute(CompactRoute.Thread("sess-orphan"), state))

        // Ephemeral subagent child pops back to its live parent thread
        assertEquals(
            CompactRoute.Thread("sess-parent"),
            resolveCompactBackTargetRoute(CompactRoute.Thread("sess-child"), state),
        )

        // Pairing opened from Hosts root pops back to MainTabs
        assertEquals(CompactRoute.MainTabs, resolveCompactBackTargetRoute(CompactRoute.QrPairing, state))

        // Pairing opened from Settings -> Hosts pops back to SettingsDetail(HOSTS)
        val fromSettingsState = state.copy(returnSettingsCategoryAfterPairing = SettingsCategory.HOSTS)
        assertEquals(
            CompactRoute.SettingsDetail(SettingsCategory.HOSTS),
            resolveCompactBackTargetRoute(CompactRoute.QrPairing, fromSettingsState),
        )
    }

    @Test
    fun viewModelSynchronizesReturnSettingsCategoryAfterPairingForSwipeBackPrediction() =
        runTest(UnconfinedTestDispatcher()) {
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences().apply { setDemoMode(true) },
                liveClientFactory = { DemoPreviewBridgeClient() },
                scope = this,
            )

            // Opening pairing from Settings -> Hosts publishes returnSettingsCategoryAfterPairing in uiState
            vm.openSettingsCategory(SettingsCategory.HOSTS)
            assertNull(vm.uiState.value.returnSettingsCategoryAfterPairing)

            vm.openPairing()
            assertEquals(DetailRoute.QrPairing, vm.uiState.value.detailRoute)
            assertEquals(SettingsCategory.HOSTS, vm.uiState.value.returnSettingsCategoryAfterPairing)
            assertEquals(
                CompactRoute.SettingsDetail(SettingsCategory.HOSTS),
                resolveCompactBackTargetRoute(CompactRoute.QrPairing, vm.uiState.value),
            )

            // First back pop returns to Settings -> Hosts and clears returnSettingsCategoryAfterPairing
            vm.closeDetail()
            assertEquals(DetailRoute.SettingsCategoryDetail(SettingsCategory.HOSTS), vm.uiState.value.detailRoute)
            assertNull(vm.uiState.value.returnSettingsCategoryAfterPairing)
            assertEquals(
                CompactRoute.MainTabs,
                resolveCompactBackTargetRoute(CompactRoute.SettingsDetail(SettingsCategory.HOSTS), vm.uiState.value),
            )

            // Opening pairing from root Hosts tab leaves returnSettingsCategoryAfterPairing null
            vm.closeDetail()
            vm.openPairing()
            assertNull(vm.uiState.value.returnSettingsCategoryAfterPairing)
            assertEquals(
                CompactRoute.MainTabs,
                resolveCompactBackTargetRoute(CompactRoute.QrPairing, vm.uiState.value),
            )

            vm.close()
        }
}
