package io.github.xinghe98.skein

import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.protocol.ModelInfo
import io.github.xinghe98.skein.ui.components.ModelSelectionOutcome
import io.github.xinghe98.skein.ui.components.resolveEffectiveEffortLevel
import io.github.xinghe98.skein.ui.components.resolveModelSelectionOutcome
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class ModelPickerParityTest {

    @Test
    fun `resolveModelSelectionOutcome collapses to Stage 1 for multi-effort models and dismisses otherwise`() {
        assertEquals(ModelSelectionOutcome.DISMISS_SHEET, resolveModelSelectionOutcome(-1))
        assertEquals(ModelSelectionOutcome.DISMISS_SHEET, resolveModelSelectionOutcome(0))
        assertEquals(ModelSelectionOutcome.DISMISS_SHEET, resolveModelSelectionOutcome(1))
        assertEquals(ModelSelectionOutcome.COLLAPSE_TO_STAGE_1, resolveModelSelectionOutcome(2))
        assertEquals(ModelSelectionOutcome.COLLAPSE_TO_STAGE_1, resolveModelSelectionOutcome(4))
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
    fun `model_switching_status resolves in both en-US and zh-CN`() {
        val en = SkeinStringCatalog.raw("en-US", SkeinStr.model_switching_status)
        val zh = SkeinStringCatalog.raw("zh-CN", SkeinStr.model_switching_status)
        assertTrue("Expected non-blank en-US model_switching_status", en.isNotBlank() && en != SkeinStr.model_switching_status)
        assertTrue("Expected non-blank zh-CN model_switching_status", zh.isNotBlank() && zh != SkeinStr.model_switching_status)
    }
}
