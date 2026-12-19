package io.github.xinghe98.skein

import androidx.compose.ui.graphics.vector.PathNode
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.protocol.ActivityItem
import io.github.xinghe98.skein.protocol.ActivitySummary
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.state.DraftSessionState
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.ANTIGRAVITY_ARCH_PATH_DATA
import io.github.xinghe98.skein.ui.components.DROID_CORE_PATH_DATA
import io.github.xinghe98.skein.ui.components.DROID_FRAME_PATH_DATA
import io.github.xinghe98.skein.ui.components.OMP_PI_PATH_DATA
import io.github.xinghe98.skein.ui.components.OPENAI_BLOSSOM_PATH_DATA
import io.github.xinghe98.skein.ui.components.OPENCODE_FRAME_PATH_DATA
import io.github.xinghe98.skein.ui.components.SkeinBrandId
import io.github.xinghe98.skein.ui.components.harnessGlyph
import io.github.xinghe98.skein.ui.components.harnessShortName
import io.github.xinghe98.skein.ui.components.parseBrandPathNodes
import io.github.xinghe98.skein.ui.components.resolveHarnessBrand
import io.github.xinghe98.skein.ui.components.resolveModelBrand
import io.github.xinghe98.skein.ui.screens.AssistantHeaderVisual
import io.github.xinghe98.skein.ui.screens.TimelineDisplayItem
import io.github.xinghe98.skein.ui.screens.resolveAssistantHeaderVisual
import io.github.xinghe98.skein.ui.theme.ActivityLoaderKind
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.classifyActivityLoaderKind
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

class BrandAndMotionParityTest {

    @Test
    fun `resolveHarnessBrand maps all 5 structured harnesses and falls back to OpenRouter`() {
        assertEquals(SkeinBrandId.CODEX, resolveHarnessBrand(ProtocolConstants.HARNESS_CODEX))
        assertEquals(SkeinBrandId.OMP, resolveHarnessBrand(ProtocolConstants.HARNESS_OMP))
        assertEquals(SkeinBrandId.OPENCODE, resolveHarnessBrand(ProtocolConstants.HARNESS_OPENCODE))
        assertEquals(SkeinBrandId.ANTIGRAVITY, resolveHarnessBrand(ProtocolConstants.HARNESS_AGY))
        assertEquals(SkeinBrandId.ANTIGRAVITY, resolveHarnessBrand("antigravity"))
        assertEquals(SkeinBrandId.DROID, resolveHarnessBrand(ProtocolConstants.HARNESS_DROID))
        assertEquals(SkeinBrandId.DROID, resolveHarnessBrand("factory"))
        assertEquals(SkeinBrandId.OPENROUTER, resolveHarnessBrand("unknown"))
        assertEquals("❖", harnessGlyph(ProtocolConstants.HARNESS_DROID))
        assertEquals("❖", harnessGlyph("factory"))
        assertEquals("Droid", harnessShortName(ProtocolConstants.HARNESS_DROID))
        assertEquals("Droid", harnessShortName("factory"))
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
        assertEquals(SkeinBrandId.DROID, resolveModelBrand("auto", "Auto Model", "factory", ProtocolConstants.HARNESS_DROID))
        assertEquals(SkeinBrandId.DROID, resolveModelBrand("auto", "Auto Model", "", ProtocolConstants.HARNESS_DROID))
        assertEquals(SkeinBrandId.ANTHROPIC, resolveModelBrand("claude-opus-5-5", "Opus 5.5", "anthropic", ProtocolConstants.HARNESS_DROID))
        assertEquals(SkeinBrandId.ANTHROPIC, resolveModelBrand("claude-opus-5-5", "Opus 5.5", "factory", ProtocolConstants.HARNESS_DROID))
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
    fun `harness vector paths match exact coordinates and parse cleanly via PathParser`() {
        assertTrue(OPENAI_BLOSSOM_PATH_DATA.startsWith("M9.205 8.658"))
        assertTrue(OPENAI_BLOSSOM_PATH_DATA.endsWith("4.162 1.713z"))
        assertEquals("M10 14h44v9H43v33h-9V23h-9v22h-9V23H10z", OMP_PI_PATH_DATA)
        assertEquals("M128 96H384V416H128ZM192 160V352H320V160Z", OPENCODE_FRAME_PATH_DATA)
        assertTrue(ANTIGRAVITY_ARCH_PATH_DATA.startsWith("M21.751 22.607"))
        assertTrue(ANTIGRAVITY_ARCH_PATH_DATA.endsWith("9.714 9.715z"))
        assertEquals(
            "M7.5 2.5H16.5L21.5 7.5V16.5L16.5 21.5H7.5L2.5 16.5V7.5ZM9.2 6.5L6.5 9.2V14.8L9.2 17.5H14.8L17.5 14.8V9.2L14.8 6.5Z",
            DROID_FRAME_PATH_DATA,
        )
        assertEquals("M9.5 10H14.5V14H9.5Z", DROID_CORE_PATH_DATA)

        // 1. Codex / OpenAI 6-petal blossom (8 closed subpaths, 8 SVG arcs including compressed arc flags)
        val blossomNodes = parseBrandPathNodes(OPENAI_BLOSSOM_PATH_DATA)
        assertTrue("Expected non-empty OpenAI blossom nodes", blossomNodes.size > 40)
        assertEquals(8, blossomNodes.count { it === PathNode.Close })
        val arcs = blossomNodes.filter { it is PathNode.ArcTo || it is PathNode.RelativeArcTo }
        assertEquals("Expected all 8 OpenAI blossom SVG arcs to parse cleanly", 8, arcs.size)
        val arc0 = arcs[0] as PathNode.RelativeArcTo
        assertEquals(0.797f, arc0.horizontalEllipseRadius, 1e-4f)
        assertEquals(false, arc0.isMoreThanHalf)
        assertEquals(false, arc0.isPositiveArc)
        assertEquals(-0.856f, arc0.arcStartDx, 1e-4f)
        val arc1 = arcs[1] as PathNode.RelativeArcTo
        assertEquals(0.433f, arc1.horizontalEllipseRadius, 1e-4f)
        assertEquals(false, arc1.isMoreThanHalf)
        assertEquals(true, arc1.isPositiveArc)
        assertEquals(0.476f, arc1.arcStartDx, 1e-4f)
        val arc2 = arcs[2] as PathNode.ArcTo
        assertEquals(4.482f, arc2.horizontalEllipseRadius, 1e-4f)
        assertEquals(false, arc2.isMoreThanHalf)
        assertEquals(true, arc2.isPositiveArc)
        assertEquals(4.21f, arc2.arcStartX, 1e-4f)
        assertEquals(6.327f, arc2.arcStartY, 1e-4f)
        val arc3 = arcs[3] as PathNode.RelativeArcTo
        assertEquals(0.432f, arc3.horizontalEllipseRadius, 1e-4f)
        assertEquals(false, arc3.isMoreThanHalf)
        assertEquals(true, arc3.isPositiveArc)
        assertEquals(-0.476f, arc3.arcStartDx, 1e-4f)
        val arc4 = arcs[4] as PathNode.RelativeArcTo
        assertEquals(5.947f, arc4.horizontalEllipseRadius, 1e-4f)
        assertEquals(false, arc4.isMoreThanHalf)
        assertEquals(false, arc4.isPositiveArc)
        assertEquals(5.827f, arc4.arcStartDx, 1e-4f)
        assertEquals(-4.756f, arc4.arcStartDy, 1e-4f)
        val arc5 = arcs[5] as PathNode.ArcTo
        assertEquals(5.962f, arc5.horizontalEllipseRadius, 1e-4f)
        assertEquals(false, arc5.isMoreThanHalf)
        assertEquals(false, arc5.isPositiveArc)
        assertEquals(10.205f, arc5.arcStartX, 1e-4f)
        assertEquals(0f, arc5.arcStartY, 1e-4f)
        val arc6 = arcs[6] as PathNode.RelativeArcTo
        assertEquals(5.947f, arc6.horizontalEllipseRadius, 1e-4f)
        assertEquals(false, arc6.isMoreThanHalf)
        assertEquals(false, arc6.isPositiveArc)
        assertEquals(-5.827f, arc6.arcStartDx, 1e-4f)
        assertEquals(4.757f, arc6.arcStartDy, 1e-4f)
        val arc7 = arcs[7] as PathNode.RelativeArcTo
        assertEquals(5.96f, arc7.horizontalEllipseRadius, 1e-4f)
        assertEquals(false, arc7.isMoreThanHalf)
        assertEquals(false, arc7.isPositiveArc)
        assertEquals(4.162f, arc7.arcStartDx, 1e-4f)
        assertEquals(1.713f, arc7.arcStartDy, 1e-4f)

        // 2. OMP asymmetric geometric block-pi
        val ompNodes = parseBrandPathNodes(OMP_PI_PATH_DATA)
        assertEquals(13, ompNodes.size)
        assertEquals(PathNode.MoveTo(10f, 14f), ompNodes.first())
        assertEquals(PathNode.Close, ompNodes.last())

        // 3. OpenCode architectural O-block frame (2 closed subpaths for EvenOdd cutout)
        val openCodeNodes = parseBrandPathNodes(OPENCODE_FRAME_PATH_DATA)
        assertEquals(10, openCodeNodes.size)
        assertEquals(2, openCodeNodes.count { it === PathNode.Close })

        // 4. Antigravity smooth rainbow arch
        val agyNodes = parseBrandPathNodes(ANTIGRAVITY_ARCH_PATH_DATA)
        assertEquals(8, agyNodes.size)
        assertEquals(PathNode.MoveTo(21.751f, 22.607f), agyNodes.first())
        assertEquals(6, agyNodes.count { it is PathNode.CurveTo || it is PathNode.RelativeCurveTo })
        val agyLeftSweep = agyNodes[3] as PathNode.CurveTo
        assertEquals(0.815f, agyLeftSweep.x3, 1e-4f)
        assertEquals(21.1f, agyLeftSweep.y3, 1e-4f)
        assertEquals(PathNode.Close, agyNodes.last())

        // 5. Droid chamfered octagonal frame (2 closed subpaths for EvenOdd cutout) + central core
        val droidFrameNodes = parseBrandPathNodes(DROID_FRAME_PATH_DATA)
        assertEquals(18, droidFrameNodes.size)
        assertEquals(PathNode.MoveTo(7.5f, 2.5f), droidFrameNodes.first())
        assertEquals(2, droidFrameNodes.count { it === PathNode.Close })
        assertEquals(PathNode.Close, droidFrameNodes.last())

        val droidCoreNodes = parseBrandPathNodes(DROID_CORE_PATH_DATA)
        assertEquals(5, droidCoreNodes.size)
        assertEquals(PathNode.MoveTo(9.5f, 10f), droidCoreNodes.first())
        assertEquals(1, droidCoreNodes.count { it === PathNode.Close })
        assertEquals(PathNode.Close, droidCoreNodes.last())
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

    @Test
    fun `peer timeline provenance and conflict auto-steer strings exist in both en-US and zh-CN catalogs`() {
        val keys = listOf(
            SkeinStr.peer_card_broadcast,
            SkeinStr.peer_card_woke_badge,
            SkeinStr.peer_card_steered_badge,
            SkeinStr.peer_card_reply_context,
            SkeinStr.peer_card_route_label,
            SkeinStr.peer_card_hop_depth,
            SkeinStr.peer_card_expand_label,
            SkeinStr.peer_card_collapse_label,
            SkeinStr.peer_turn_responding_to,
            SkeinStr.settings_peer_steer_conflict_label,
            SkeinStr.settings_peer_steer_conflict_desc,
        )
        keys.forEach { key ->
            val en = SkeinStringCatalog.resolve("en-US", key)
            val zh = SkeinStringCatalog.resolve("zh-CN", key)
            assertTrue("Expected non-blank en-US copy for $key", en.isNotBlank())
            assertTrue("Expected non-blank zh-CN copy for $key", zh.isNotBlank())
            assertNotEquals("Expected localized zh-CN copy distinct from en-US for $key", en, zh)
        }
    }

    @Test
    fun `peer relay stitch motion period stays at 1_4s and matches desktop glyph painter when present`() {
        assertEquals(1.4f, SkeinMotion.PeerRelayStitchPeriodSec, 1e-5f)
        val desktopGlyphs = generateSequence(File(".").absoluteFile) { it.parentFile }
            .map { File(it, "apps/desktop/internal/gui/timeline_peer_glyphs.go") }
            .firstOrNull { it.exists() }
        if (desktopGlyphs != null) {
            val match = Regex("""peerRelayStitchPeriodSec\s*=\s*([0-9]+(?:\.[0-9]+)?)""")
                .find(desktopGlyphs.readText(Charsets.UTF_8))
            assertTrue("Expected peerRelayStitchPeriodSec constant in timeline_peer_glyphs.go", match != null)
            assertEquals(
                "Desktop and mobile peer relay stitch period must match",
                match!!.groupValues[1].toFloat(),
                SkeinMotion.PeerRelayStitchPeriodSec,
                1e-5f,
            )
        }
    }

    @Test
    fun `resolveAssistantHeaderVisual keeps loader animated during streaming prose and active work`() {
        fun sampleBlock(
            content: String = "",
            isStreaming: Boolean = false,
            isSyntheticPlaceholder: Boolean = false,
            thoughts: List<ThoughtBlock> = emptyList(),
            toolCalls: List<ToolCallState> = emptyList(),
            activitySummary: ActivitySummary = ActivitySummary(),
        ) = TimelineDisplayItem.AssistantTurnBlock(
            key = "k-1",
            turnId = "t-1",
            harness = ProtocolConstants.HARNESS_OMP,
            message = if (content.isNotEmpty()) {
                TimelineMessage(
                    id = "m-1",
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    content = content,
                    streaming = isStreaming,
                )
            } else {
                null
            },
            thoughts = thoughts,
            toolCalls = toolCalls,
            pinnedSubagents = emptyList(),
            regularWorkLogs = emptyList(),
            activitySummary = activitySummary,
            isStreaming = isStreaming,
            isSyntheticPlaceholder = isSyntheticPlaceholder,
            showDiffSummary = false,
            diffFilesCount = 0,
            diffAdditions = 0,
            diffDeletions = 0,
        )

        // 1. Streaming prose must stay animated with BraidedThinking instead of reverting to static BrandLogo
        assertEquals(
            AssistantHeaderVisual.BraidedThinking,
            resolveAssistantHeaderVisual(sampleBlock(content = "Streaming answer...", isStreaming = true)),
        )

        // 2. Dominant active activity takes precedence and routes to ActivityCategoryLoader
        val activeCmd = ActivityItem(
            id = "act-1",
            category = ProtocolConstants.ACTIVITY_CATEGORY_COMMAND,
            kind = "command",
            name = "bash",
            active = true,
        )
        assertEquals(
            AssistantHeaderVisual.ActiveActivity(
                category = ProtocolConstants.ACTIVITY_CATEGORY_COMMAND,
                kind = "command",
                name = "bash",
            ),
            resolveAssistantHeaderVisual(
                sampleBlock(
                    content = "Running tests...",
                    isStreaming = true,
                    activitySummary = ActivitySummary(activeCount = 1, totalCount = 1, items = listOf(activeCmd)),
                ),
            ),
        )

        // 3. Active legacy tool call routes to ActivityCategoryLoader
        assertEquals(
            AssistantHeaderVisual.ActiveActivity(
                category = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
                kind = "read",
                name = "read_file",
            ),
            resolveAssistantHeaderVisual(
                sampleBlock(
                    isStreaming = true,
                    toolCalls = listOf(ToolCallState(toolCallId = "tc-1", kind = "read", name = "read_file", status = "running")),
                ),
            ),
        )

        // 4. Live synthetic placeholder before first chunk stays animated
        assertEquals(
            AssistantHeaderVisual.BraidedThinking,
            resolveAssistantHeaderVisual(sampleBlock(isStreaming = true, isSyntheticPlaceholder = true)),
        )

        // 5. Settled synthetic placeholder (e.g. historical unkeyed coord_reply or tool-only completed turn)
        //    must return static BrandLogo and NEVER BraidedThinking
        val completedActivity = ActivityItem(
            id = "act-done",
            category = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
            kind = "tool",
            name = "coord_reply",
            status = "done",
            active = false,
        )
        assertEquals(
            AssistantHeaderVisual.Brand,
            resolveAssistantHeaderVisual(
                sampleBlock(
                    content = "",
                    isStreaming = false,
                    isSyntheticPlaceholder = true,
                    thoughts = listOf(ThoughtBlock(thoughtId = "th-done", content = "Historical thought", completed = true)),
                    toolCalls = listOf(ToolCallState(toolCallId = "tc-done", kind = "tool", name = "coord_reply", status = "done")),
                    activitySummary = ActivitySummary(activeCount = 0, totalCount = 1, items = listOf(completedActivity)),
                ),
            ),
        )
        assertEquals(
            AssistantHeaderVisual.Brand,
            resolveAssistantHeaderVisual(sampleBlock(content = "", isStreaming = false, isSyntheticPlaceholder = true)),
        )

        // 6. Completed turn with no active work returns static BrandLogo
        assertEquals(
            AssistantHeaderVisual.Brand,
            resolveAssistantHeaderVisual(
                sampleBlock(
                    content = "Done.",
                    isStreaming = false,
                    thoughts = listOf(ThoughtBlock(thoughtId = "th-1", content = "thought", completed = true)),
                ),
            ),
        )
    }
}
