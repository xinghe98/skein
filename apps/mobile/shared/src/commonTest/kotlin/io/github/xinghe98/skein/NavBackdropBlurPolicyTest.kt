package io.github.xinghe98.skein

import io.github.xinghe98.skein.ui.components.shouldEnableNavBackdropBlur
import kotlin.test.Test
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
}
