package io.github.xinghe98.skein

import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.protocol.ModelInfo
import io.github.xinghe98.skein.ui.components.ModelSelectionOutcome
import io.github.xinghe98.skein.ui.components.resolveEffectiveEffortLevel
import io.github.xinghe98.skein.ui.components.resolveEffortSliderFraction
import io.github.xinghe98.skein.ui.components.resolveEffortSliderIndexForFraction
import io.github.xinghe98.skein.ui.components.resolveEffortSliderIndexForPointer
import io.github.xinghe98.skein.ui.components.resolveEffortSliderPointerFraction
import io.github.xinghe98.skein.ui.components.resolveEffortStopIndex
import io.github.xinghe98.skein.ui.components.resolveModelSelectionOutcome
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ModelPickerParityTest {

    @Test
    fun `resolveModelSelectionOutcome keeps single-stage sheet open for multi-effort models and dismisses otherwise`() {
        assertEquals(ModelSelectionOutcome.DISMISS_SHEET, resolveModelSelectionOutcome(-1))
        assertEquals(ModelSelectionOutcome.DISMISS_SHEET, resolveModelSelectionOutcome(0))
        assertEquals(ModelSelectionOutcome.DISMISS_SHEET, resolveModelSelectionOutcome(1))
        assertEquals(ModelSelectionOutcome.KEEP_OPEN, resolveModelSelectionOutcome(2))
        assertEquals(ModelSelectionOutcome.KEEP_OPEN, resolveModelSelectionOutcome(4))
    }

    @Test
    fun `resolveEffectiveEffortLevel preserves matching effort falls back to model default or midpoint and clears on zero efforts`() {
        val multiEffort = ModelInfo(
            id = "gpt-5.4",
            displayName = "GPT-5.4",
            reasoningEffort = "high",
            efforts = listOf("low", "medium", "high", "max"),
        )
        assertEquals("low", resolveEffectiveEffortLevel("LOW", multiEffort))
        assertEquals("high", resolveEffectiveEffortLevel("unsupported", multiEffort))

        val noDefaultEffort = multiEffort.copy(reasoningEffort = "")
        assertEquals("high", resolveEffectiveEffortLevel("", noDefaultEffort))

        val zeroEffort = ModelInfo(id = "gpt-4o-mini", displayName = "GPT-4o Mini", efforts = emptyList())
        assertEquals("", resolveEffectiveEffortLevel("high", zeroEffort))
    }

    @Test
    fun `resolveEffortStopIndex handles exact case-insensitive missing and empty lists`() {
        val efforts = listOf("minimal", "low", "medium", "high", "xhigh", "max")
        assertEquals(0, resolveEffortStopIndex(efforts, "minimal"))
        assertEquals(3, resolveEffortStopIndex(efforts, "high"))
        assertEquals(4, resolveEffortStopIndex(efforts, "  XHIGH "))
        assertEquals(0, resolveEffortStopIndex(efforts, "unknown"))
        assertEquals(0, resolveEffortStopIndex(efforts, ""))
        assertEquals(0, resolveEffortStopIndex(emptyList(), "high"))
    }

    @Test
    fun `resolveEffortSliderFraction handles 2-stop 4-stop 6-stop clamping and single-stop guard`() {
        // <= 1 stop guard
        assertEquals(0f, resolveEffortSliderFraction(0, 0), 1e-5f)
        assertEquals(0f, resolveEffortSliderFraction(0, 1), 1e-5f)
        assertEquals(0f, resolveEffortSliderFraction(3, 1), 1e-5f)

        // 2-stop
        assertEquals(0f, resolveEffortSliderFraction(0, 2), 1e-5f)
        assertEquals(1f, resolveEffortSliderFraction(1, 2), 1e-5f)

        // 4-stop
        assertEquals(0f, resolveEffortSliderFraction(0, 4), 1e-5f)
        assertEquals(1f / 3f, resolveEffortSliderFraction(1, 4), 1e-5f)
        assertEquals(2f / 3f, resolveEffortSliderFraction(2, 4), 1e-5f)
        assertEquals(1f, resolveEffortSliderFraction(3, 4), 1e-5f)

        // 6-stop
        for (i in 0 until 6) {
            assertEquals(i / 5f, resolveEffortSliderFraction(i, 6), 1e-5f)
        }

        // Out-of-range index clamping
        assertEquals(0f, resolveEffortSliderFraction(-2, 4), 1e-5f)
        assertEquals(1f, resolveEffortSliderFraction(99, 4), 1e-5f)
    }

    @Test
    fun `resolveEffortSliderPointerFraction and index mapping align half-cell centers across 2 4 and 6 stops`() {
        // Guard conditions
        assertEquals(0f, resolveEffortSliderPointerFraction(50f, 0f, 4), 1e-5f)
        assertEquals(0f, resolveEffortSliderPointerFraction(50f, -100f, 4), 1e-5f)
        assertEquals(0f, resolveEffortSliderPointerFraction(50f, 400f, 1), 1e-5f)
        assertEquals(0, resolveEffortSliderIndexForPointer(50f, 400f, 1))
        assertEquals(0, resolveEffortSliderIndexForFraction(0.5f, 1))

        // 2-stop: totalWidth = 200 -> cell = 100, halfCell = 50, centers at 50 & 150
        assertEquals(0f, resolveEffortSliderPointerFraction(50f, 200f, 2), 1e-5f)
        assertEquals(1f, resolveEffortSliderPointerFraction(150f, 200f, 2), 1e-5f)
        assertEquals(0, resolveEffortSliderIndexForPointer(-20f, 200f, 2))
        assertEquals(0, resolveEffortSliderIndexForPointer(0f, 200f, 2))
        assertEquals(0, resolveEffortSliderIndexForPointer(99f, 200f, 2))
        assertEquals(1, resolveEffortSliderIndexForPointer(101f, 200f, 2))
        assertEquals(1, resolveEffortSliderIndexForPointer(200f, 200f, 2))
        assertEquals(1, resolveEffortSliderIndexForPointer(260f, 200f, 2))

        // 4-stop: totalWidth = 400 -> cell = 100, halfCell = 50, track = 300, centers at 50, 150, 250, 350
        val fourStopCenters = listOf(50f, 150f, 250f, 350f)
        fourStopCenters.forEachIndexed { idx, cx ->
            assertEquals(
                "4-stop center fraction at $idx",
                idx / 3f,
                resolveEffortSliderPointerFraction(cx, 400f, 4),
                1e-5f,
            )
            assertEquals(idx, resolveEffortSliderIndexForPointer(cx, 400f, 4))
        }
        // Left/right clamping beyond outer half-cells
        assertEquals(0f, resolveEffortSliderPointerFraction(0f, 400f, 4), 1e-5f)
        assertEquals(0f, resolveEffortSliderPointerFraction(-50f, 400f, 4), 1e-5f)
        assertEquals(1f, resolveEffortSliderPointerFraction(400f, 400f, 4), 1e-5f)
        assertEquals(1f, resolveEffortSliderPointerFraction(480f, 400f, 4), 1e-5f)
        assertEquals(0, resolveEffortSliderIndexForPointer(99f, 400f, 4))
        assertEquals(1, resolveEffortSliderIndexForPointer(101f, 400f, 4))
        assertEquals(1, resolveEffortSliderIndexForPointer(199f, 400f, 4))
        assertEquals(2, resolveEffortSliderIndexForPointer(201f, 400f, 4))
        assertEquals(2, resolveEffortSliderIndexForPointer(299f, 400f, 4))
        assertEquals(3, resolveEffortSliderIndexForPointer(301f, 400f, 4))

        // 6-stop: totalWidth = 600 -> cell = 100, halfCell = 50, track = 500, centers at 50..550 step 100
        for (idx in 0 until 6) {
            val cx = 50f + idx * 100f
            assertEquals(
                "6-stop center fraction at $idx",
                idx / 5f,
                resolveEffortSliderPointerFraction(cx, 600f, 6),
                1e-5f,
            )
            assertEquals(idx, resolveEffortSliderIndexForPointer(cx, 600f, 6))
        }
        assertEquals(0, resolveEffortSliderIndexForPointer(-10f, 600f, 6))
        assertEquals(5, resolveEffortSliderIndexForPointer(650f, 600f, 6))
    }

    @Test
    fun `all 9 localized effort keys resolve in both en-US and zh-CN`() {
        val effortKeys = listOf(
            SkeinStr.effort_none,
            SkeinStr.effort_off,
            SkeinStr.effort_minimal,
            SkeinStr.effort_low,
            SkeinStr.effort_medium,
            SkeinStr.effort_high,
            SkeinStr.effort_xhigh,
            SkeinStr.effort_max,
            SkeinStr.effort_ultra,
        )
        effortKeys.forEach { key ->
            val en = SkeinStringCatalog.raw("en-US", key)
            val zh = SkeinStringCatalog.raw("zh-CN", key)
            assertTrue("Expected non-blank en-US translation for $key, got '$en'", en.isNotBlank() && en != key)
            assertTrue("Expected non-blank zh-CN translation for $key, got '$zh'", zh.isNotBlank() && zh != key)
        }
    }

    @Test
    fun `model_switching_status resolves in both en-US and zh-CN`() {
        val en = SkeinStringCatalog.raw("en-US", SkeinStr.model_switching_status)
        val zh = SkeinStringCatalog.raw("zh-CN", SkeinStr.model_switching_status)
        assertTrue("Expected non-blank en-US model_switching_status", en.isNotBlank() && en != SkeinStr.model_switching_status)
        assertTrue("Expected non-blank zh-CN model_switching_status", zh.isNotBlank() && zh != SkeinStr.model_switching_status)
    }

    @Test
    fun `harness terminology uses Harness consistently in model sheet and avoids legacy yinqing wording in zh-CN`() {
        assertEquals("Model & Harness", SkeinStringCatalog.raw("en-US", SkeinStr.model_sheet_title))
        assertEquals("模型与 Harness", SkeinStringCatalog.raw("zh-CN", SkeinStr.model_sheet_title))

        val zhHarnessKeys = listOf(
            SkeinStr.model_sheet_title,
            SkeinStr.settings_default_harness_label,
            SkeinStr.err_harness_unavailable,
            SkeinStr.handoff_subtitle,
        )
        zhHarnessKeys.forEach { key ->
            val zh = SkeinStringCatalog.raw("zh-CN", key)
            assertFalse("Expected zh-CN '$key' not to contain '引擎', got '$zh'", zh.contains("引擎"))
        }
    }
}
