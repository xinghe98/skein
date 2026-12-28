package io.github.xinghe98.skein

import androidx.compose.animation.EnterTransition
import androidx.compose.animation.ExitTransition
import androidx.compose.animation.core.Easing
import androidx.compose.animation.core.FiniteAnimationSpec
import androidx.compose.animation.core.SnapSpec
import androidx.compose.animation.core.SpringSpec
import androidx.compose.animation.core.TweenSpec
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import io.github.xinghe98.skein.ui.theme.ContentMs
import io.github.xinghe98.skein.ui.theme.EaseInOutStandard
import io.github.xinghe98.skein.ui.theme.EaseOutExpo
import io.github.xinghe98.skein.ui.theme.EaseOutQuart
import io.github.xinghe98.skein.ui.theme.EaseOutQuint
import io.github.xinghe98.skein.ui.theme.ExitFastMs
import io.github.xinghe98.skein.ui.theme.ExitModalMs
import io.github.xinghe98.skein.ui.theme.FastMs
import io.github.xinghe98.skein.ui.theme.MicroMs
import io.github.xinghe98.skein.ui.theme.ModalMs
import io.github.xinghe98.skein.ui.theme.SkeinGeneratedTokens
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.StandardMs
import io.github.xinghe98.skein.ui.theme.effectiveDuration
import kotlin.math.abs
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotEquals
import kotlin.test.assertTrue

class SkeinMotionTest {

    @Test
    fun motionConstantsAlignWithGeneratedTokens() {
        assertEquals(SkeinGeneratedTokens.MotionMicroMs, MicroMs)
        assertEquals(SkeinGeneratedTokens.MotionFastMs, FastMs)
        assertEquals(SkeinGeneratedTokens.MotionContentMs, ContentMs)
        assertEquals(SkeinGeneratedTokens.MotionFastMs, StandardMs)
        assertEquals(SkeinGeneratedTokens.MotionModalMs, ModalMs)
        assertEquals(SkeinGeneratedTokens.MotionExitFastMs, ExitFastMs)
        assertEquals(SkeinGeneratedTokens.MotionExitModalMs, ExitModalMs)

        assertEquals(SkeinGeneratedTokens.MotionMicroMs, SkeinMotion.MicroMs)
        assertEquals(SkeinGeneratedTokens.MotionFastMs, SkeinMotion.FastMs)
        assertEquals(SkeinGeneratedTokens.MotionContentMs, SkeinMotion.ContentMs)
        assertEquals(SkeinGeneratedTokens.MotionFastMs, SkeinMotion.StandardMs)
        assertEquals(SkeinGeneratedTokens.MotionModalMs, SkeinMotion.ModalMs)
        assertEquals(SkeinGeneratedTokens.MotionExitFastMs, SkeinMotion.ExitFastMs)
        assertEquals(SkeinGeneratedTokens.MotionExitModalMs, SkeinMotion.ExitModalMs)
        assertEquals(SkeinGeneratedTokens.MotionRouteEnterMs, SkeinMotion.RouteEnterMs)
        assertEquals(SkeinGeneratedTokens.MotionRouteExitMs, SkeinMotion.RouteExitMs)
        assertEquals(SkeinGeneratedTokens.MotionTabEnterMs, SkeinMotion.TabEnterMs)
        assertEquals(SkeinGeneratedTokens.MotionTabExitMs, SkeinMotion.TabExitMs)
        assertEquals(SkeinGeneratedTokens.MotionModalMs, SkeinMotion.SheetEnterMs)
        assertEquals(SkeinGeneratedTokens.MotionExitModalMs, SkeinMotion.SheetExitMs)
        assertEquals(SkeinGeneratedTokens.MotionToastEnterMs, SkeinMotion.ToastEnterMs)
        assertEquals(SkeinGeneratedTokens.MotionToastExitMs, SkeinMotion.ToastExitMs)
        assertEquals(SkeinGeneratedTokens.MotionShuttleSweepMs, SkeinMotion.ShuttleSweepMs)
        assertEquals(SkeinGeneratedTokens.MotionStaggerStepMs, SkeinMotion.StaggerStepMs)
        assertEquals(SkeinGeneratedTokens.MotionStaggerMaxItems, SkeinMotion.StaggerMaxItems)

        assertEquals(SkeinGeneratedTokens.MotionSpringBounce, SkeinMotion.SpringBounce)
        assertEquals(SkeinGeneratedTokens.MotionSpringDampingTaut, SkeinMotion.SpringDampingTaut)
        assertEquals(SkeinGeneratedTokens.MotionSpringStiffnessCrisp, SkeinMotion.SpringStiffnessCrisp)
        assertEquals(SkeinGeneratedTokens.MotionSpringStiffnessLead, SkeinMotion.SpringStiffnessLead)
        assertEquals(SkeinGeneratedTokens.MotionSpringStiffnessTrail, SkeinMotion.SpringStiffnessTrail)
        assertEquals(0.92f, SkeinMotion.NavIconPopFromScale)
        assertEquals(0f, SkeinMotion.SpringBounce)
    }

    @Test
    fun exitDurationsNeverExceedEnterDurations() {
        assertTrue(SkeinMotion.ExitFastMs <= SkeinMotion.FastMs)
        assertTrue(SkeinMotion.ExitModalMs <= SkeinMotion.ModalMs)
        assertTrue(SkeinMotion.RouteExitMs <= SkeinMotion.RouteEnterMs)
        assertTrue(SkeinMotion.TabExitMs <= SkeinMotion.TabEnterMs)
        assertTrue(SkeinMotion.SheetExitMs <= SkeinMotion.SheetEnterMs)
        assertTrue(SkeinMotion.ToastExitMs <= SkeinMotion.ToastEnterMs)

        assertTrue(SkeinMotion.MicroMs in 90..200)
        assertTrue(SkeinMotion.FastMs in 110..200)
        assertTrue(SkeinMotion.ModalMs in 110..220)
        assertTrue(SkeinMotion.ShuttleSweepMs in 200..400)
    }

    @Test
    fun allSpringsRespectZeroBounceTautDampingInvariant() {
        assertTrue(SkeinGeneratedTokens.MotionSpringDampingTaut >= 0.95f)

        val floatSprings: List<Pair<String, FiniteAnimationSpec<Float>>> = listOf(
            "spatialSpring" to SkeinMotion.spatialSpring(reducedMotion = false),
            "fastSpatialSpring" to SkeinMotion.fastSpatialSpring(reducedMotion = false),
            "spatialFloatSpring" to SkeinMotion.spatialFloatSpring(reducedMotion = false),
            "fastSpatialFloatSpring" to SkeinMotion.fastSpatialFloatSpring(reducedMotion = false),
            "navCapsuleLeadSpring" to SkeinMotion.navCapsuleLeadSpring(reducedMotion = false),
            "navCapsuleTrailSpring" to SkeinMotion.navCapsuleTrailSpring(reducedMotion = false),
            "navCapsuleLeadFloatSpring" to SkeinMotion.navCapsuleLeadFloatSpring(reducedMotion = false),
            "navCapsuleTrailFloatSpring" to SkeinMotion.navCapsuleTrailFloatSpring(reducedMotion = false),
            "navIconPopSpring" to SkeinMotion.navIconPopSpring(reducedMotion = false),
            "navStackPushFloatSpring" to SkeinMotion.navStackPushFloatSpring(reducedMotion = false),
            "navStackPopFloatSpring" to SkeinMotion.navStackPopFloatSpring(reducedMotion = false),
        )
        for ((name, spec) in floatSprings) {
            assertTrue(spec is SpringSpec<*>, "$name should be a SpringSpec")
            val spring = spec as SpringSpec<*>
            assertTrue(
                spring.dampingRatio >= 0.95f,
                "$name dampingRatio=${spring.dampingRatio} violates taut >= 0.95f zero-bounce rule",
            )
        }

        val intOffsetSpec: FiniteAnimationSpec<IntOffset> =
            SkeinMotion.intOffsetSpatialSpec(reducedMotion = false)
        assertTrue(intOffsetSpec is TweenSpec<*>, "intOffsetSpatialSpec should be a TweenSpec")
        assertEquals(SkeinMotion.RouteEnterMs, (intOffsetSpec as TweenSpec<*>).durationMillis)

        val intSizeSpec: FiniteAnimationSpec<IntSize> =
            SkeinMotion.intSizeSpatialSpec(reducedMotion = false)
        assertTrue(intSizeSpec is SpringSpec<*>, "intSizeSpatialSpec should be a SpringSpec")
        assertTrue((intSizeSpec as SpringSpec<*>).dampingRatio >= 0.95f)

        val floatSubpixelSprings: List<Pair<String, FiniteAnimationSpec<Float>>> = listOf(
            "spatialFloatSpring" to SkeinMotion.spatialFloatSpring(reducedMotion = false),
            "fastSpatialFloatSpring" to SkeinMotion.fastSpatialFloatSpring(reducedMotion = false),
            "navCapsuleLeadFloatSpring" to SkeinMotion.navCapsuleLeadFloatSpring(reducedMotion = false),
            "navCapsuleTrailFloatSpring" to SkeinMotion.navCapsuleTrailFloatSpring(reducedMotion = false),
            "navStackPushFloatSpring" to SkeinMotion.navStackPushFloatSpring(reducedMotion = false),
            "navStackPopFloatSpring" to SkeinMotion.navStackPopFloatSpring(reducedMotion = false),
        )
        for ((name, spec) in floatSubpixelSprings) {
            val threshold = (spec as SpringSpec<Float>).visibilityThreshold
            assertTrue(
                threshold != null && threshold <= 0.002f,
                "$name should use crisp sub-pixel visibilityThreshold, was $threshold",
            )
        }

        val lead = SkeinMotion.navCapsuleLeadSpring<Float>(false) as SpringSpec<*>
        val trail = SkeinMotion.navCapsuleTrailSpring<Float>(false) as SpringSpec<*>
        assertTrue(
            lead.stiffness > trail.stiffness,
            "Floating nav lead stiffness (${lead.stiffness}) must exceed trail (${trail.stiffness}) for taut loom stretch",
        )

        val pushSpring = SkeinMotion.navStackPushFloatSpring(false) as SpringSpec<*>
        val popSpring = SkeinMotion.navStackPopFloatSpring(false) as SpringSpec<*>
        assertTrue(
            popSpring.stiffness >= pushSpring.stiffness,
            "Navigation stack pop stiffness (${popSpring.stiffness}) must be >= push (${pushSpring.stiffness}) so exit <= enter",
        )
    }

    @Test
    fun tweenSpecsRespectPrecisionDurationAndZeroOvershootEasing() {
        val tweens: List<Triple<String, FiniteAnimationSpec<Float>, Int>> = listOf(
            Triple("microEffectsSpec", SkeinMotion.microEffectsSpec(false), SkeinMotion.MicroMs),
            Triple("exitFastEffectsSpec", SkeinMotion.exitFastEffectsSpec(false), SkeinMotion.ExitFastMs),
            Triple("fastEffectsSpec", SkeinMotion.fastEffectsSpec(false), SkeinMotion.ContentMs),
            Triple("defaultEffectsSpec", SkeinMotion.defaultEffectsSpec(false), SkeinMotion.ModalMs),
            Triple("emphasisSpec", SkeinMotion.emphasisSpec(false), SkeinMotion.RouteEnterMs),
            Triple("toastEnterSpec", SkeinMotion.toastEnterSpec(false), SkeinMotion.ToastEnterMs),
            Triple("toastExitSpec", SkeinMotion.toastExitSpec(false), SkeinMotion.ToastExitMs),
            Triple("shuttleSweepSpec", SkeinMotion.shuttleSweepSpec(false), SkeinMotion.ShuttleSweepMs),
            Triple("disclosureChevronSpec", SkeinMotion.disclosureChevronSpec(false), SkeinMotion.MicroMs),
        )
        for ((name, spec, expectedMs) in tweens) {
            assertTrue(spec is TweenSpec<*>, "$name should be a TweenSpec")
            assertEquals(expectedMs, (spec as TweenSpec<*>).durationMillis, "$name duration mismatch")
        }

        val easings: List<Pair<String, Easing>> = listOf(
            "EaseOutQuart" to EaseOutQuart,
            "EaseOutQuint" to EaseOutQuint,
            "EaseOutExpo" to EaseOutExpo,
            "EaseInOutStandard" to EaseInOutStandard,
        )
        for ((name, easing) in easings) {
            assertTrue(abs(easing.transform(0f)) < 1e-4f, "$name(0) should be 0")
            assertTrue(abs(easing.transform(1f) - 1f) < 1e-4f, "$name(1) should be 1")
            var prev = -1e-4f
            for (step in 0..20) {
                val t = step / 20f
                val v = easing.transform(t)
                assertTrue(v in -1e-4f..1.0001f, "$name($t)=$v must stay within [0, 1] without overshoot")
                assertTrue(v >= prev - 1e-4f, "$name must be monotonic at t=$t")
                prev = v
            }
        }

        // Exponential deceleration curves reach >75% distance by midpoint
        assertTrue(EaseOutQuart.transform(0.5f) > 0.75f)
        assertTrue(EaseOutQuint.transform(0.5f) > 0.80f)
        assertTrue(EaseOutExpo.transform(0.5f) > 0.85f)
    }

    @Test
    fun staggerDelaysCapAtMaxItemsAndZeroOnReducedMotion() {
        assertEquals(0, SkeinMotion.staggerDelayMs(-1, reducedMotion = false))
        assertEquals(0, SkeinMotion.staggerDelayMs(0, reducedMotion = false))
        assertEquals(SkeinMotion.StaggerStepMs, SkeinMotion.staggerDelayMs(1, reducedMotion = false))

        val expectedCap = (SkeinMotion.StaggerMaxItems - 1).coerceAtLeast(0) * SkeinMotion.StaggerStepMs
        assertEquals(
            expectedCap,
            SkeinMotion.staggerDelayMs(SkeinMotion.StaggerMaxItems - 1, reducedMotion = false),
        )
        assertEquals(
            expectedCap,
            SkeinMotion.staggerDelayMs(SkeinMotion.StaggerMaxItems, reducedMotion = false),
        )
        assertEquals(
            expectedCap,
            SkeinMotion.staggerDelayMs(SkeinMotion.StaggerMaxItems + 25, reducedMotion = false),
        )

        for (i in 0..(SkeinMotion.StaggerMaxItems + 5)) {
            assertEquals(0, SkeinMotion.staggerDelayMs(i, reducedMotion = true))
        }
    }

    @Test
    fun reducedMotionEnforcesZeroDurationSnapAndInstantTransitions() {
        assertEquals(0, effectiveDuration(SkeinMotion.ModalMs, reducedMotion = true))
        assertEquals(0, effectiveDuration(-5, reducedMotion = false))

        val reducedFloatSpecs: List<Pair<String, FiniteAnimationSpec<Float>>> = listOf(
            "spatialSpring" to SkeinMotion.spatialSpring(true),
            "fastSpatialSpring" to SkeinMotion.fastSpatialSpring(true),
            "spatialFloatSpring" to SkeinMotion.spatialFloatSpring(true),
            "fastSpatialFloatSpring" to SkeinMotion.fastSpatialFloatSpring(true),
            "microEffectsSpec" to SkeinMotion.microEffectsSpec(true),
            "exitFastEffectsSpec" to SkeinMotion.exitFastEffectsSpec(true),
            "fastEffectsSpec" to SkeinMotion.fastEffectsSpec(true),
            "defaultEffectsSpec" to SkeinMotion.defaultEffectsSpec(true),
            "emphasisSpec" to SkeinMotion.emphasisSpec(true),
            "toastEnterSpec" to SkeinMotion.toastEnterSpec(true),
            "toastExitSpec" to SkeinMotion.toastExitSpec(true),
            "shuttleSweepSpec" to SkeinMotion.shuttleSweepSpec(true),
            "disclosureChevronSpec" to SkeinMotion.disclosureChevronSpec(true),
            "navCapsuleLeadSpring" to SkeinMotion.navCapsuleLeadSpring(true),
            "navCapsuleTrailSpring" to SkeinMotion.navCapsuleTrailSpring(true),
            "navCapsuleLeadFloatSpring" to SkeinMotion.navCapsuleLeadFloatSpring(true),
            "navCapsuleTrailFloatSpring" to SkeinMotion.navCapsuleTrailFloatSpring(true),
            "navIconPopSpring" to SkeinMotion.navIconPopSpring(true),
            "navStackPushFloatSpring" to SkeinMotion.navStackPushFloatSpring(true),
            "navStackPopFloatSpring" to SkeinMotion.navStackPopFloatSpring(true),
        )
        for ((name, spec) in reducedFloatSpecs) {
            assertTrue(spec is SnapSpec<*>, "$name(reducedMotion=true) must return SnapSpec")
        }

        val intOffsetReduced: FiniteAnimationSpec<IntOffset> = SkeinMotion.intOffsetSpatialSpec(true)
        assertTrue(intOffsetReduced is SnapSpec<*>)
        val intSizeReduced: FiniteAnimationSpec<IntSize> = SkeinMotion.intSizeSpatialSpec(true)
        assertTrue(intSizeReduced is SnapSpec<*>)

        val enterPairs: List<Pair<EnterTransition, EnterTransition>> = listOf(
            SkeinMotion.modalOverlayEnter(false) to SkeinMotion.modalOverlayEnter(true),
            SkeinMotion.expandEnter(false) to SkeinMotion.expandEnter(true),
            SkeinMotion.toastEnterTransition(false) to SkeinMotion.toastEnterTransition(true),
            SkeinMotion.scaleFadeEnter(false) to SkeinMotion.scaleFadeEnter(true),
        )
        for ((normal, reduced) in enterPairs) {
            assertNotEquals(normal, reduced)
        }

        val exitPairs: List<Pair<ExitTransition, ExitTransition>> = listOf(
            SkeinMotion.modalOverlayExit(false) to SkeinMotion.modalOverlayExit(true),
            SkeinMotion.collapseExit(false) to SkeinMotion.collapseExit(true),
            SkeinMotion.toastExitTransition(false) to SkeinMotion.toastExitTransition(true),
            SkeinMotion.scaleFadeExit(false) to SkeinMotion.scaleFadeExit(true),
        )
        for ((normal, reduced) in exitPairs) {
            assertNotEquals(normal, reduced)
        }

        val pushNormal = SkeinMotion.screenPushTransition(forward = true, reducedMotion = false)
        val pushReduced = SkeinMotion.screenPushTransition(forward = true, reducedMotion = true)
        assertNotEquals(pushNormal.targetContentEnter, pushReduced.targetContentEnter)
        assertNotEquals(pushNormal.initialContentExit, pushReduced.initialContentExit)

        val tabNormal = SkeinMotion.tabSwitchTransition(direction = 1, reducedMotion = false)
        val tabReduced = SkeinMotion.tabSwitchTransition(direction = 1, reducedMotion = true)
        assertNotEquals(tabNormal.targetContentEnter, tabReduced.targetContentEnter)
        assertNotEquals(tabNormal.initialContentExit, tabReduced.initialContentExit)

        val composerNormal = SkeinMotion.composerMorphTransition(reducedMotion = false)
        val composerReduced = SkeinMotion.composerMorphTransition(reducedMotion = true)
        assertNotEquals(composerNormal.targetContentEnter, composerReduced.targetContentEnter)
        assertNotEquals(composerNormal.initialContentExit, composerReduced.initialContentExit)
    }
}
