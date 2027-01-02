package io.github.xinghe98.skein

import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.state.MainTab
import io.github.xinghe98.skein.ui.components.MAX_NATIVE_TAB_BAR_FOOTPRINT_DP
import io.github.xinghe98.skein.ui.components.MIN_NATIVE_TAB_BAR_FOOTPRINT_DP
import io.github.xinghe98.skein.ui.components.SkeinBottomNavBarFootprint
import io.github.xinghe98.skein.ui.components.SkeinFloatingChromeBottomPadding
import io.github.xinghe98.skein.ui.components.SkeinMainTabOrder
import io.github.xinghe98.skein.ui.components.clampNativeTabBarFootprintDp
import io.github.xinghe98.skein.ui.components.computeFloatingChromeBottomPadding
import io.github.xinghe98.skein.ui.components.mainTabToNativeIndex
import io.github.xinghe98.skein.ui.components.nativeIndexToMainTab
import io.github.xinghe98.skein.ui.components.shouldEnableNavBackdropBlur
import io.github.xinghe98.skein.ui.components.shouldShowNativeBottomTabBar
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class NavBackdropBlurPolicyTest {

    @Test
    fun backdropBlurRequiresPlatformHardwareSupport() {
        assertFalse(
            shouldEnableNavBackdropBlur(
                platformBlurSupported = false,
                inDetail = false,
                detailTransitionActive = false,
                interactivePopDragging = false,
            ),
        )
    }

    @Test
    fun backdropBlurDisengagesDuringDetailTransitionAndDrag() {
        assertTrue(
            shouldEnableNavBackdropBlur(
                platformBlurSupported = true,
                inDetail = false,
                detailTransitionActive = false,
                interactivePopDragging = false,
            ),
        )
        assertFalse(
            shouldEnableNavBackdropBlur(
                platformBlurSupported = true,
                inDetail = true,
                detailTransitionActive = false,
                interactivePopDragging = false,
            ),
        )
        assertFalse(
            shouldEnableNavBackdropBlur(
                platformBlurSupported = true,
                inDetail = false,
                detailTransitionActive = true,
                interactivePopDragging = false,
            ),
        )
        assertFalse(
            shouldEnableNavBackdropBlur(
                platformBlurSupported = true,
                inDetail = false,
                detailTransitionActive = false,
                interactivePopDragging = true,
            ),
        )
    }

    @Test
    fun backdropBlurDisengagesWhileMainTabScrollsAndDefaultsOff() {
        assertTrue(
            shouldEnableNavBackdropBlur(
                platformBlurSupported = true,
                inDetail = false,
                detailTransitionActive = false,
                interactivePopDragging = false,
                mainTabScrollInProgress = false,
            ),
        )
        assertFalse(
            shouldEnableNavBackdropBlur(
                platformBlurSupported = true,
                inDetail = false,
                detailTransitionActive = false,
                interactivePopDragging = false,
                mainTabScrollInProgress = true,
            ),
        )
    }

    @Test
    fun backdropBlurDisengagesWhenNativeIosLiquidGlassTabBarIsActive() {
        assertFalse(
            shouldEnableNavBackdropBlur(
                platformBlurSupported = true,
                inDetail = false,
                detailTransitionActive = false,
                interactivePopDragging = false,
                mainTabScrollInProgress = false,
                nativeBottomTabBarActive = true,
            ),
        )
    }

    @Test
    fun nativeTabBarVisibilityGatesCoverAllCompactExpandedAndOverlayStates() {
        assertTrue(
            shouldShowNativeBottomTabBar(
                isExpandedLayout = false,
                inDetail = false,
                hasMountedDetailRoute = false,
                detailTransitionActive = false,
                interactivePopDragging = false,
                quickPickerOpen = false,
                hasSecurityAlert = false,
            ),
        )
        assertFalse(
            shouldShowNativeBottomTabBar(
                isExpandedLayout = true,
                inDetail = false,
                hasMountedDetailRoute = false,
                detailTransitionActive = false,
                interactivePopDragging = false,
                quickPickerOpen = false,
                hasSecurityAlert = false,
            ),
        )
        assertFalse(
            shouldShowNativeBottomTabBar(
                isExpandedLayout = false,
                inDetail = true,
                hasMountedDetailRoute = false,
                detailTransitionActive = false,
                interactivePopDragging = false,
                quickPickerOpen = false,
                hasSecurityAlert = false,
            ),
        )
        assertFalse(
            shouldShowNativeBottomTabBar(
                isExpandedLayout = false,
                inDetail = false,
                hasMountedDetailRoute = true,
                detailTransitionActive = false,
                interactivePopDragging = false,
                quickPickerOpen = false,
                hasSecurityAlert = false,
            ),
        )
        assertFalse(
            shouldShowNativeBottomTabBar(
                isExpandedLayout = false,
                inDetail = false,
                hasMountedDetailRoute = false,
                detailTransitionActive = true,
                interactivePopDragging = false,
                quickPickerOpen = false,
                hasSecurityAlert = false,
            ),
        )
        assertFalse(
            shouldShowNativeBottomTabBar(
                isExpandedLayout = false,
                inDetail = false,
                hasMountedDetailRoute = false,
                detailTransitionActive = false,
                interactivePopDragging = true,
                quickPickerOpen = false,
                hasSecurityAlert = false,
            ),
        )
        assertFalse(
            shouldShowNativeBottomTabBar(
                isExpandedLayout = false,
                inDetail = false,
                hasMountedDetailRoute = false,
                detailTransitionActive = false,
                interactivePopDragging = false,
                quickPickerOpen = true,
                hasSecurityAlert = false,
            ),
        )
        assertFalse(
            shouldShowNativeBottomTabBar(
                isExpandedLayout = false,
                inDetail = false,
                hasMountedDetailRoute = false,
                detailTransitionActive = false,
                interactivePopDragging = false,
                quickPickerOpen = false,
                hasSecurityAlert = true,
            ),
        )
    }

    @Test
    fun nativeTabIndexMappingAndFootprintClampingPreserveDefaults() {
        assertEquals(
            listOf(MainTab.SESSIONS, MainTab.HOSTS, MainTab.USAGE, MainTab.SETTINGS),
            SkeinMainTabOrder,
        )
        SkeinMainTabOrder.forEachIndexed { idx, tab ->
            assertEquals(idx, mainTabToNativeIndex(tab))
            assertEquals(tab, nativeIndexToMainTab(idx))
        }
        assertEquals(MainTab.SESSIONS, nativeIndexToMainTab(-1))
        assertEquals(MainTab.SESSIONS, nativeIndexToMainTab(99))

        assertEquals(SkeinBottomNavBarFootprint, clampNativeTabBarFootprintDp(Float.NaN))
        assertEquals(SkeinBottomNavBarFootprint, clampNativeTabBarFootprintDp(0f))
        assertEquals(MIN_NATIVE_TAB_BAR_FOOTPRINT_DP.dp, clampNativeTabBarFootprintDp(12f))
        assertEquals(MAX_NATIVE_TAB_BAR_FOOTPRINT_DP.dp, clampNativeTabBarFootprintDp(240f))
        assertEquals(54.5.dp, clampNativeTabBarFootprintDp(54.5f))
        assertEquals(
            SkeinFloatingChromeBottomPadding,
            computeFloatingChromeBottomPadding(SkeinBottomNavBarFootprint),
        )
    }
}
