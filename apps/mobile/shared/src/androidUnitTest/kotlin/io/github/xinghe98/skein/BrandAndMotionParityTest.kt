package io.github.xinghe98.skein

import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.state.DraftSessionState
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.SkeinBrandId
import io.github.xinghe98.skein.ui.components.resolveHarnessBrand
import io.github.xinghe98.skein.ui.components.resolveModelBrand
import io.github.xinghe98.skein.ui.theme.ActivityLoaderKind
import io.github.xinghe98.skein.ui.theme.classifyActivityLoaderKind
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class BrandAndMotionParityTest {

    @Test
    fun `resolveHarnessBrand maps all 4 structured harnesses and falls back to OpenRouter`() {
        assertEquals(SkeinBrandId.CODEX, resolveHarnessBrand(ProtocolConstants.HARNESS_CODEX))
        assertEquals(SkeinBrandId.OMP, resolveHarnessBrand(ProtocolConstants.HARNESS_OMP))
        assertEquals(SkeinBrandId.OPENCODE, resolveHarnessBrand(ProtocolConstants.HARNESS_OPENCODE))
        assertEquals(SkeinBrandId.ANTIGRAVITY, resolveHarnessBrand(ProtocolConstants.HARNESS_AGY))
        assertEquals(SkeinBrandId.ANTIGRAVITY, resolveHarnessBrand("antigravity"))
        assertEquals(SkeinBrandId.OPENROUTER, resolveHarnessBrand("unknown"))
    }

    @Test
    fun `resolveModelBrand matches Go pkg protocol routing-group-aware rules across all brands`() {
        assertEquals(
            SkeinBrandId.XAI,
            resolveModelBrand("routing-group/grok-4.7", "Grok 4.7", "OpenRouter", ProtocolConstants.HARNESS_OPENCODE),
        )
        assertEquals(
            SkeinBrandId.DEEPSEEK,
            resolveModelBrand("openrouter/deepseek/v4-pro", "V4 Pro", "OpenRouter", ProtocolConstants.HARNESS_OPENCODE),
        )
        assertEquals(
            SkeinBrandId.ANTHROPIC,
            resolveModelBrand("openrouter/anthropic/claude-haiku-5.5", "OpenRouter/Claude Haiku 5.5", "OpenRouter", ProtocolConstants.HARNESS_OPENCODE),
        )
        assertEquals(
            SkeinBrandId.OPENROUTER,
            resolveModelBrand("openrouter/vendor/custom-001", "Custom 001", "OpenRouter", ProtocolConstants.HARNESS_OPENCODE),
        )
        assertEquals(SkeinBrandId.OPENAI, resolveModelBrand("gpt-5.3-codex", "GPT-5.3 Codex", "OpenAI", ProtocolConstants.HARNESS_CODEX))
        assertEquals(SkeinBrandId.OPENAI, resolveModelBrand("o3-mini", "OpenAI o3 mini", "", ProtocolConstants.HARNESS_CODEX))
        assertEquals(SkeinBrandId.GOOGLE, resolveModelBrand("gemini-2.5-pro", "Gemini 2.5 Pro", "Google", ProtocolConstants.HARNESS_AGY))
        assertEquals(SkeinBrandId.ZHIPU, resolveModelBrand("glm-4.5", "GLM 4.5", "Zhipu", ProtocolConstants.HARNESS_OMP))
        assertEquals(SkeinBrandId.QWEN, resolveModelBrand("qwen-2.5-coder-32b", "Qwen 2.5 Coder", "Alibaba", ProtocolConstants.HARNESS_OMP))
        assertEquals(SkeinBrandId.MOONSHOT, resolveModelBrand("kimi-k2", "Kimi K2", "Moonshot", ProtocolConstants.HARNESS_OMP))
        assertEquals(SkeinBrandId.META, resolveModelBrand("meta-llama/llama-3.3-70b", "Llama 3.3", "", ProtocolConstants.HARNESS_OPENCODE))
        assertEquals(SkeinBrandId.MISTRAL, resolveModelBrand("codestral-latest", "Codestral", "Mistral", ProtocolConstants.HARNESS_OPENCODE))
        assertEquals(SkeinBrandId.MINIMAX, resolveModelBrand("minimax-m1", "MiniMax M1", "MiniMax", ProtocolConstants.HARNESS_OMP))
        // Bounded token guard: "iso3" / "pro" must NOT falsely match OpenAI o3
        assertEquals(
            SkeinBrandId.OMP,
            resolveModelBrand("iso3-pro-v2", "Custom Iso3 Pro", "", ProtocolConstants.HARNESS_OMP),
        )
    }

    @Test
    fun `classifyActivityLoaderKind distinguishes command scan edit subagent and tool loaders`() {
        assertEquals(
            ActivityLoaderKind.COMMAND,
            classifyActivityLoaderKind(ProtocolConstants.ACTIVITY_CATEGORY_COMMAND, "command", "bash"),
        )
        assertEquals(
            ActivityLoaderKind.EDIT,
            classifyActivityLoaderKind(ProtocolConstants.ACTIVITY_CATEGORY_EDIT, "edit", "write_file"),
        )
        assertEquals(
            ActivityLoaderKind.SUBAGENT,
            classifyActivityLoaderKind(ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT, "subagent", "Scout"),
        )
        assertEquals(
            ActivityLoaderKind.SCAN,
            classifyActivityLoaderKind(ProtocolConstants.ACTIVITY_CATEGORY_TOOL, "read", "read_file"),
        )
        assertEquals(
            ActivityLoaderKind.SCAN,
            classifyActivityLoaderKind(ProtocolConstants.ACTIVITY_CATEGORY_TOOL, "search", "ripgrep"),
        )
        assertEquals(
            ActivityLoaderKind.TOOL,
            classifyActivityLoaderKind(ProtocolConstants.ACTIVITY_CATEGORY_TOOL, "mcp", "github_issue"),
        )
    }

    @Test
    fun `default access mode across mobile state models is full_auto`() {
        assertEquals(ProtocolConstants.ACCESS_FULL_AUTO, Session().accessMode)
        assertEquals(ProtocolConstants.ACCESS_FULL_AUTO, DraftSessionState().accessMode)
        assertEquals(ProtocolConstants.ACCESS_FULL_AUTO, DraftSessionState().nonPlanAccessMode)
        assertEquals(ProtocolConstants.ACCESS_FULL_AUTO, SkeinUiState().defaultAccessMode)
        assertEquals(ProtocolConstants.ACCESS_FULL_AUTO, InMemoryAppPreferences().getDefaultAccessMode())
    }

    @Test
    fun `peer policy detailed subtitles exist in both en-US and zh-CN catalogs`() {
        val keys = listOf(
            SkeinStr.settings_peer_policy_off_desc,
            SkeinStr.settings_peer_policy_ambient_read_desc,
            SkeinStr.settings_peer_policy_ask_on_wake_desc,
            SkeinStr.settings_peer_policy_auto_collaborate_desc,
        )
        keys.forEach { key ->
            val en = SkeinStringCatalog.resolve("en-US", key)
            val zh = SkeinStringCatalog.resolve("zh-CN", key)
            assertTrue("Expected non-blank en-US copy for $key", en.isNotBlank())
            assertTrue("Expected non-blank zh-CN copy for $key", zh.isNotBlank())
            assertNotEquals("Expected localized zh-CN copy distinct from en-US for $key", en, zh)
        }
    }
}
