package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.protocol.ContextUsageLevel
import io.github.xinghe98.skein.protocol.ContextWindowFallback
import io.github.xinghe98.skein.protocol.ContextWindowUsage
import io.github.xinghe98.skein.protocol.HarnessInfo
import io.github.xinghe98.skein.protocol.ModelInfo
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.TokenUsage
import io.github.xinghe98.skein.protocol.TurnSummary
import io.github.xinghe98.skein.ui.components.allocateComposerMetaRowWidths
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ContextWindowParityTest {

    @Test
    fun `lookupModelContextWindow matches Go builtin table normalization and longest prefix`() {
        assertEquals(200_000L, ContextWindowFallback.lookupModelContextWindow("claude-opus-4-6"))
        assertEquals(200_000L, ContextWindowFallback.lookupModelContextWindow("anthropic/claude-sonnet-4.5@20250929"))
        assertEquals(1_000_000L, ContextWindowFallback.lookupModelContextWindow("claude-opus-4.7"))
        assertEquals(1_000_000L, ContextWindowFallback.lookupModelContextWindow("claude-opus-5-5"))

        assertEquals(400_000L, ContextWindowFallback.lookupModelContextWindow("gpt-5.3-codex"))
        assertEquals(400_000L, ContextWindowFallback.lookupModelContextWindow("openai/gpt-5-3-codex"))
        assertEquals(1_050_000L, ContextWindowFallback.lookupModelContextWindow("gpt-5.4"))
        // More specific prefix "gpt-5.4-mini" (400K) must win over "gpt-5.4" (1.05M)
        assertEquals(400_000L, ContextWindowFallback.lookupModelContextWindow("gpt-5.4-mini"))
        assertEquals(1_047_576L, ContextWindowFallback.lookupModelContextWindow("gpt-4.1"))
        assertEquals(128_000L, ContextWindowFallback.lookupModelContextWindow("gpt-4o"))
        assertEquals(200_000L, ContextWindowFallback.lookupModelContextWindow("o4-mini"))

        assertEquals(1_000_000L, ContextWindowFallback.lookupModelContextWindow("gemini-4-neon"))
        assertEquals(1_048_576L, ContextWindowFallback.lookupModelContextWindow("google/gemini-2.5-pro:free"))

        // Dotted minor stripping: deepseek-v4.1-flash -> deepseek-v4-flash (256K)
        assertEquals(256_000L, ContextWindowFallback.lookupModelContextWindow("deepseek-v4.1-flash"))
        assertEquals(128_000L, ContextWindowFallback.lookupModelContextWindow("deepseek-r1"))

        // More specific prefix "grok-4-fast" (2M) must win over "grok-4" (256K)
        assertEquals(2_000_000L, ContextWindowFallback.lookupModelContextWindow("grok-4-fast"))
        assertEquals(256_000L, ContextWindowFallback.lookupModelContextWindow("grok-4"))

        assertEquals(0L, ContextWindowFallback.lookupModelContextWindow("unknown-custom-model-xyz"))
        assertEquals(0L, ContextWindowFallback.lookupModelContextWindow("   "))
    }

    @Test
    fun `resolveModelContextWindow switches denominator immediately on model change`() {
        val harnesses = listOf(
            HarnessInfo(
                kind = ProtocolConstants.HARNESS_OMP,
                models = listOf(
                    ModelInfo(id = "anthropic/claude-opus-4-6", contextWindow = 200_000L, default = true),
                    ModelInfo(id = "google/gemini-4-neon", contextWindow = 1_000_000L),
                ),
            ),
        )

        // Same model (despite provider prefix & dot/dash variant) keeps runtime usageWindow
        assertEquals(
            250_000L,
            ContextWindowFallback.resolveModelContextWindow(
                harness = ProtocolConstants.HARNESS_OMP,
                activeModelId = "claude-opus-4.6",
                harnesses = harnesses,
                usageWindow = 250_000L,
                usageModelId = "anthropic/claude-opus-4-6",
            ),
        )

        // Model switched -> new model's catalog limit immediately overrides prior turn's usageWindow
        assertEquals(
            1_000_000L,
            ContextWindowFallback.resolveModelContextWindow(
                harness = ProtocolConstants.HARNESS_OMP,
                activeModelId = "google/gemini-4-neon",
                harnesses = harnesses,
                usageWindow = 200_000L,
                usageModelId = "anthropic/claude-opus-4-6",
            ),
        )

        // Model switched to model absent from harness catalog -> falls back to built-in lookup
        assertEquals(
            400_000L,
            ContextWindowFallback.resolveModelContextWindow(
                harness = ProtocolConstants.HARNESS_OMP,
                activeModelId = "gpt-5.3-codex",
                harnesses = harnesses,
                usageWindow = 200_000L,
                usageModelId = "anthropic/claude-opus-4-6",
            ),
        )
    }

    @Test
    fun `computeSessionContextUsage mirrors Go exact contextTokens and model switch`() {
        val harnesses = listOf(
            HarnessInfo(
                kind = ProtocolConstants.HARNESS_OMP,
                models = listOf(
                    ModelInfo(id = "anthropic/claude-opus-4-6", contextWindow = 200_000L, default = true),
                    ModelInfo(id = "google/gemini-4-neon", contextWindow = 1_000_000L),
                ),
            ),
        )

        val timeline = SessionTimeline(
            sessionId = "sess-ctx-1",
            messages = listOf(
                TimelineMessage(id = "u1", seq = 1L, turnId = "t1", role = ProtocolConstants.ROLE_USER, content = "hello"),
                TimelineMessage(id = "a1", seq = 2L, turnId = "t1", role = ProtocolConstants.ROLE_ASSISTANT, content = "world"),
                TimelineMessage(id = "u2", seq = 3L, turnId = "t2", role = ProtocolConstants.ROLE_USER, content = "more"),
                TimelineMessage(id = "a2", seq = 4L, turnId = "t2", role = ProtocolConstants.ROLE_ASSISTANT, content = "reply"),
            ),
            turns = mapOf(
                "t1" to TurnSummary(
                    turnId = "t1",
                    model = "anthropic/claude-opus-4-6",
                    completed = true,
                    completedSeq = 2L,
                    usage = TokenUsage(
                        inputTokens = 10_000L,
                        outputTokens = 2_000L,
                        contextTokens = 12_000L,
                        contextWindow = 200_000L,
                    ),
                ),
                "t2" to TurnSummary(
                    turnId = "t2",
                    model = "anthropic/claude-opus-4-6",
                    completed = true,
                    completedSeq = 5L,
                    usage = TokenUsage(
                        // Multi-step turn billed 450K cumulative, but final step context is 150K.
                        inputTokens = 400_000L,
                        outputTokens = 50_000L,
                        contextTokens = 150_000L,
                        contextWindow = 200_000L,
                    ),
                ),
            ),
        )

        // Same model: uses ContextTokens (150K, NOT 450K sum!) over 200K = 75% (warning).
        val usage = ContextWindowFallback.computeSessionContextUsage(
            harness = ProtocolConstants.HARNESS_OMP,
            modelId = "anthropic/claude-opus-4-6",
            harnesses = harnesses,
            timeline = timeline,
            isRunning = false,
        )
        assertNotNull(usage)
        usage!!
        assertTrue(usage.isValid)
        assertEquals(150_000L, usage.usedTokens)
        assertEquals(200_000L, usage.maxTokens)
        assertEquals(75.0, usage.percent, 0.1)
        assertEquals(ContextUsageLevel.WARNING.wireValue, usage.level)
        assertFalse(usage.isEstimated)
        assertFalse(usage.isLive)
        assertEquals("75% · 15万/20万", ContextWindowFallback.formatContextUsageCompact(usage, "zh-CN"))
        assertEquals("75% · 150K/200K", ContextWindowFallback.formatContextUsageCompact(usage, "en-US"))

        // User switches model to 1M-context Gemini -> denominator immediately updates to 1,000,000 => 15% (normal).
        val switched = ContextWindowFallback.computeSessionContextUsage(
            harness = ProtocolConstants.HARNESS_OMP,
            modelId = "google/gemini-4-neon",
            harnesses = harnesses,
            timeline = timeline,
            isRunning = false,
        )
        assertNotNull(switched)
        switched!!
        assertEquals(1_000_000L, switched.maxTokens)
        assertEquals(150_000L, switched.usedTokens)
        assertEquals(15.0, switched.percent, 0.1)
        assertEquals(ContextUsageLevel.NORMAL.wireValue, switched.level)
    }

    @Test
    fun `computeSessionContextUsage tracks live streaming delta and critical threshold`() {
        val timeline = SessionTimeline(
            sessionId = "sess-ctx-live",
            messages = listOf(
                TimelineMessage(id = "u1", seq = 1L, turnId = "t1", role = ProtocolConstants.ROLE_USER, content = "hi"),
                TimelineMessage(id = "a1", seq = 2L, turnId = "t1", role = ProtocolConstants.ROLE_ASSISTANT, content = "ok"),
                TimelineMessage(id = "u2", seq = 3L, turnId = "t2", role = ProtocolConstants.ROLE_USER, content = "next"),
            ),
            turns = mapOf(
                "t1" to TurnSummary(
                    turnId = "t1",
                    model = "gpt-5.3-codex",
                    completed = true,
                    completedSeq = 2L,
                    usage = TokenUsage(
                        inputTokens = 360_000L,
                        outputTokens = 8_000L,
                        contextTokens = 368_000L,
                        contextWindow = 400_000L,
                    ),
                ),
                "t2" to TurnSummary(
                    turnId = "t2",
                    completed = false,
                    startedAt = "2026-12-12T19:50:00Z",
                    estimatedOutputTokens = 4_000L,
                ),
            ),
        )

        val usage = ContextWindowFallback.computeSessionContextUsage(
            harness = ProtocolConstants.HARNESS_CODEX,
            modelId = "gpt-5.3-codex",
            harnesses = emptyList(),
            timeline = timeline,
            isRunning = true,
        )
        assertNotNull(usage)
        usage!!
        assertEquals(372_000L, usage.usedTokens)
        assertEquals(400_000L, usage.maxTokens)
        assertEquals(28_000L, usage.remainingTokens)
        assertTrue(usage.isLive)
        assertFalse(usage.isEstimated)
        assertEquals(ContextUsageLevel.CRITICAL.wireValue, usage.level)
    }

    @Test
    fun `computeSessionContextUsage handles empty draft default model and transcript fallback`() {
        val harnesses = listOf(
            HarnessInfo(
                kind = ProtocolConstants.HARNESS_CODEX,
                models = listOf(
                    ModelInfo(id = "gpt-5.3-codex", contextWindow = 400_000L, default = true),
                ),
            ),
        )
        val draftUsage = ContextWindowFallback.computeSessionContextUsage(
            harness = ProtocolConstants.HARNESS_CODEX,
            modelId = "",
            harnesses = harnesses,
            timeline = null,
            isRunning = false,
        )
        assertNotNull(draftUsage)
        draftUsage!!
        assertTrue(draftUsage.isValid)
        assertEquals(0L, draftUsage.usedTokens)
        assertEquals(400_000L, draftUsage.maxTokens)
        assertEquals(0.0, draftUsage.ratio, 0.0)
        assertEquals(ContextUsageLevel.NORMAL.wireValue, draftUsage.level)
        assertEquals("gpt-5.3-codex", draftUsage.modelId)
        assertEquals("0% · 0/40万", ContextWindowFallback.formatContextUsageCompact(draftUsage, "zh-CN"))
        assertEquals("0% · 0/400K", ContextWindowFallback.formatContextUsageCompact(draftUsage, "en-US"))

        // Transcript estimation fallback when turns lack harness Usage
        val noUsageTimeline = SessionTimeline(
            sessionId = "sess-est",
            messages = listOf(
                TimelineMessage(
                    id = "u1",
                    seq = 1L,
                    turnId = "t1",
                    role = ProtocolConstants.ROLE_USER,
                    content = "Summarize the repository architecture and verify all protocol contracts.",
                ),
                TimelineMessage(
                    id = "a1",
                    seq = 2L,
                    turnId = "t1",
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    content = "I inspected pkg/protocol, internal/client, apps/desktop, and apps/mobile.",
                ),
            ),
            thoughts = listOf(
                ThoughtBlock(
                    thoughtId = "th-1",
                    seq = 1L,
                    turnId = "t1",
                    content = "Checking token accounting rules across all harnesses.",
                    completed = true,
                ),
            ),
            turns = mapOf(
                "t1" to TurnSummary(turnId = "t1", completed = true, usage = null),
            ),
        )
        val estimated = ContextWindowFallback.computeSessionContextUsage(
            harness = ProtocolConstants.HARNESS_OMP,
            modelId = "claude-sonnet-4-5",
            harnesses = emptyList(),
            timeline = noUsageTimeline,
            isRunning = false,
        )
        assertNotNull(estimated)
        estimated!!
        assertTrue(estimated.usedTokens > 0L)
        assertEquals(200_000L, estimated.maxTokens)
        assertTrue(estimated.isEstimated)
        assertFalse(estimated.isLive)
        assertTrue(
            "Estimated compact readout must carry ~ prefix",
            ContextWindowFallback.formatContextUsageCompact(estimated, "en-US").startsWith("~"),
        )

        // Unknown model with no catalog and no usageWindow returns null
        assertNull(
            ContextWindowFallback.computeSessionContextUsage(
                harness = ProtocolConstants.HARNESS_OMP,
                modelId = "custom-local-model",
                harnesses = emptyList(),
                timeline = null,
                isRunning = false,
            ),
        )
    }

    @Test
    fun `formatting helpers match Go percent and locale units`() {
        assertEquals("0%", ContextWindowFallback.formatContextUsagePercent(0.0))
        assertEquals("0%", ContextWindowFallback.formatContextUsagePercent(Double.NaN))
        assertEquals("4.2%", ContextWindowFallback.formatContextUsagePercent(4.2))
        assertEquals("4%", ContextWindowFallback.formatContextUsagePercent(4.0))
        assertEquals("24%", ContextWindowFallback.formatContextUsagePercent(24.1))
        assertEquals("95%", ContextWindowFallback.formatContextUsagePercent(95.0))

        val normalUsage = ContextWindowFallback.buildContextWindowUsage(
            usedTokens = 48_200L,
            maxTokens = 200_000L,
            modelId = "claude-sonnet-4",
        )
        assertEquals("24% · 4.82万/20万", ContextWindowFallback.formatContextUsageCompact(normalUsage, "zh-CN"))
        assertEquals("24% · 48.2K/200K", ContextWindowFallback.formatContextUsageCompact(normalUsage, "en-US"))

        val billionUsage = ContextWindowFallback.buildContextWindowUsage(
            usedTokens = 120_000_000L,
            maxTokens = 200_000_000L,
            modelId = "future-model",
        )
        assertEquals("60% · 1.2亿/2亿", ContextWindowFallback.formatContextUsageCompact(billionUsage, "zh-CN"))
        assertEquals("60% · 120M/200M", ContextWindowFallback.formatContextUsageCompact(billionUsage, "en-US"))
    }

    @Test
    fun `wire JSON deserialization matches Go ModelInfo TokenUsage TurnSummary and ContextWindowUsage`() {
        val modelJson = """
            {
              "id": "anthropic/claude-opus-4-6",
              "display_name": "Claude Opus 4.6",
              "provider": "anthropic",
              "default": true,
              "context_window": 200000
            }
        """.trimIndent()
        val model = ProtocolJson.decodeFromString<ModelInfo>(modelJson)
        assertEquals("anthropic/claude-opus-4-6", model.id)
        assertEquals(200_000L, model.contextWindow)

        val summaryJson = """
            {
              "turn_id": "turn-88",
              "stop_reason": "end_turn",
              "model": "gpt-5.3-codex",
              "completed_seq": 42,
              "completed": true,
              "usage": {
                "input_tokens": 120000,
                "output_tokens": 3400,
                "context_tokens": 64000,
                "context_window": 400000
              }
            }
        """.trimIndent()
        val summary = ProtocolJson.decodeFromString<TurnSummary>(summaryJson)
        assertEquals("gpt-5.3-codex", summary.model)
        assertEquals(42L, summary.completedSeq)
        assertNotNull(summary.usage)
        assertEquals(64_000L, summary.usage!!.contextTokens)
        assertEquals(400_000L, summary.usage!!.contextWindow)

        val ctxJson = """
            {
              "used_tokens": 150000,
              "max_tokens": 200000,
              "ratio": 0.75,
              "percent": 75.0,
              "level": "warning",
              "model_id": "claude-opus-4-6",
              "is_estimated": false,
              "is_live": true
            }
        """.trimIndent()
        val ctx = ProtocolJson.decodeFromString<ContextWindowUsage>(ctxJson)
        assertTrue(ctx.isValid)
        assertEquals(150_000L, ctx.usedTokens)
        assertEquals(200_000L, ctx.maxTokens)
        assertEquals(50_000L, ctx.remainingTokens)
        assertEquals(0.75, ctx.ratio, 1e-6)
        assertEquals(75.0, ctx.percent, 1e-6)
        assertEquals("warning", ctx.level)
        assertEquals("claude-opus-4-6", ctx.modelId)
        assertFalse(ctx.isEstimated)
        assertTrue(ctx.isLive)
    }

    @Test
    fun `demo preview client populates model context windows and session context usage`() = runTest {
        val demo = DemoPreviewBridgeClient()
        val snap = demo.state.value.snapshot
        val harnesses = snap.hosts.first().harnesses
        assertTrue(harnesses.isNotEmpty())
        harnesses.forEach { h ->
            h.models.forEach { m ->
                assertTrue(
                    "Expected positive contextWindow on demo model ${h.kind}/${m.id}",
                    m.contextWindow > 0L,
                )
            }
        }

        // sess-ssh-pinning: NORMAL (~24.2%, live)
        val pinningSess = snap.sessions.getValue("sess-ssh-pinning")
        val pinningUsage = ContextWindowFallback.computeSessionContextUsage(
            harness = pinningSess.harness,
            modelId = pinningSess.model,
            harnesses = harnesses,
            timeline = snap.timelines["sess-ssh-pinning"],
            isRunning = true,
        )
        assertNotNull(pinningUsage)
        pinningUsage!!
        assertEquals(48_448L, pinningUsage.usedTokens)
        assertEquals(200_000L, pinningUsage.maxTokens)
        assertEquals(ContextUsageLevel.NORMAL.wireValue, pinningUsage.level)
        assertTrue(pinningUsage.isLive)

        // sess-eval-export: WARNING (~74.0%, live)
        val evalSess = snap.sessions.getValue("sess-eval-export")
        val evalUsage = ContextWindowFallback.computeSessionContextUsage(
            harness = evalSess.harness,
            modelId = evalSess.model,
            harnesses = harnesses,
            timeline = snap.timelines["sess-eval-export"],
            isRunning = true,
        )
        assertNotNull(evalUsage)
        evalUsage!!
        assertEquals(296_192L, evalUsage.usedTokens)
        assertEquals(400_000L, evalUsage.maxTokens)
        assertEquals(ContextUsageLevel.WARNING.wireValue, evalUsage.level)
        assertTrue(evalUsage.isLive)

        // sess-relay-bench: NORMAL (~13.5%, idle on 1M Gemini)
        val idleSess = snap.sessions.getValue("sess-relay-bench")
        val idleUsage = ContextWindowFallback.computeSessionContextUsage(
            harness = idleSess.harness,
            modelId = idleSess.model,
            harnesses = harnesses,
            timeline = snap.timelines["sess-relay-bench"],
            isRunning = false,
        )
        assertNotNull(idleUsage)
        idleUsage!!
        assertEquals(142_000L, idleUsage.usedTokens)
        assertEquals(1_048_576L, idleUsage.maxTokens)
        assertEquals(ContextUsageLevel.NORMAL.wireValue, idleUsage.level)
        assertFalse(idleUsage.isLive)

        // Submitting a new demo turn advances context usage monotonically
        demo.startTurn("host-devbox", "sess-ssh-pinning", "Advance context usage", "cmsg-ctx-advance")
        val afterUsage = ContextWindowFallback.computeSessionContextUsage(
            harness = pinningSess.harness,
            modelId = pinningSess.model,
            harnesses = harnesses,
            timeline = demo.state.value.snapshot.timelines["sess-ssh-pinning"],
            isRunning = false,
        )
        assertNotNull(afterUsage)
        assertTrue(
            "Expected context tokens to advance after new turn (was ${pinningUsage.usedTokens}, got ${afterUsage!!.usedTokens})",
            afterUsage.usedTokens > 48_200L,
        )
    }

    @Test
    fun `composer context window bilingual strings resolve cleanly in en-US and zh-CN`() {
        assertEquals("Context window", SkeinStringCatalog.resolve("en-US", SkeinStr.composer_context_window_title))
        assertEquals("上下文窗口", SkeinStringCatalog.resolve("zh-CN", SkeinStr.composer_context_window_title))
        assertEquals("Used 48.2K", SkeinStringCatalog.resolve("en-US", SkeinStr.composer_context_window_used, "48.2K"))
        assertEquals("已用 4.82万", SkeinStringCatalog.resolve("zh-CN", SkeinStr.composer_context_window_used, "4.82万"))
        assertEquals("Limit 200K", SkeinStringCatalog.resolve("en-US", SkeinStr.composer_context_window_limit, "200K"))
        assertEquals("上限 20万", SkeinStringCatalog.resolve("zh-CN", SkeinStr.composer_context_window_limit, "20万"))
        assertEquals("Free 152K", SkeinStringCatalog.resolve("en-US", SkeinStr.composer_context_window_remaining, "152K"))
        assertEquals("剩余 15.2万", SkeinStringCatalog.resolve("zh-CN", SkeinStr.composer_context_window_remaining, "15.2万"))
        assertEquals(
            "Context window 24%, 48.2K of 200K tokens",
            SkeinStringCatalog.resolve("en-US", SkeinStr.composer_context_window_a11y, "24%", "48.2K", "200K"),
        )
        assertEquals(
            "上下文窗口 24%，已用 4.82万 / 20万",
            SkeinStringCatalog.resolve("zh-CN", SkeinStr.composer_context_window_a11y, "24%", "4.82万", "20万"),
        )
    }

    @Test
    fun `formatContextUsagePercentReadout matches Go percentage-only contract`() {
        assertEquals("", ContextWindowFallback.formatContextUsagePercentReadout(null))
        assertEquals(
            "",
            ContextWindowFallback.formatContextUsagePercentReadout(
                ContextWindowUsage(usedTokens = 100L, maxTokens = 0L, percent = 50.0),
            ),
        )

        val zero = ContextWindowFallback.buildContextWindowUsage(
            usedTokens = 0L,
            maxTokens = 200_000L,
            modelId = "claude-sonnet-4",
        )
        assertEquals("0%", ContextWindowFallback.formatContextUsagePercentReadout(zero))

        val zeroEstimated = ContextWindowFallback.buildContextWindowUsage(
            usedTokens = 0L,
            maxTokens = 200_000L,
            modelId = "claude-sonnet-4",
            isEstimated = true,
        )
        assertEquals("0%", ContextWindowFallback.formatContextUsagePercentReadout(zeroEstimated))

        val smallFraction = ContextWindowFallback.buildContextWindowUsage(
            usedTokens = 8_400L,
            maxTokens = 200_000L,
            modelId = "claude-sonnet-4",
        )
        assertEquals("4.2%", ContextWindowFallback.formatContextUsagePercentReadout(smallFraction))

        val midExact = ContextWindowFallback.buildContextWindowUsage(
            usedTokens = 48_200L,
            maxTokens = 200_000L,
            modelId = "claude-sonnet-4",
        )
        assertEquals("24%", ContextWindowFallback.formatContextUsagePercentReadout(midExact))

        val estimated = ContextWindowFallback.buildContextWindowUsage(
            usedTokens = 124_000L,
            maxTokens = 200_000L,
            modelId = "claude-sonnet-4",
            isEstimated = true,
        )
        assertEquals("~62%", ContextWindowFallback.formatContextUsagePercentReadout(estimated))

        val critical = ContextWindowFallback.buildContextWindowUsage(
            usedTokens = 190_000L,
            maxTokens = 200_000L,
            modelId = "claude-sonnet-4",
        )
        assertEquals("95%", ContextWindowFallback.formatContextUsagePercentReadout(critical))
    }

    @Test
    fun `allocateComposerMetaRowWidths guarantees branch switcher visibility across narrow and worst-case phones`() {
        // 1. Standard 360dp & 390dp fit (e.g. 完全访问 + main + ● 24%): both get exact natural widths
        val fit360 = allocateComposerMetaRowWidths(
            totalWidthPx = 332, // 360dp - 28dp horizontal padding
            accessNaturalPx = 92,
            branchNaturalPx = 76,
            contextNaturalPx = 48,
            chipGapPx = 6,
            contextGapPx = 6,
        )
        assertEquals(92, fit360.accessMaxWidthPx)
        assertEquals(76, fit360.branchMaxWidthPx)
        assertEquals(48, fit360.contextMaxWidthPx)

        val fit390 = allocateComposerMetaRowWidths(
            totalWidthPx = 362, // 390dp - 28dp horizontal padding
            accessNaturalPx = 114,
            branchNaturalPx = 82,
            contextNaturalPx = 50,
            chipGapPx = 6,
            contextGapPx = 6,
        )
        assertEquals(114, fit390.accessMaxWidthPx)
        assertEquals(82, fit390.branchMaxWidthPx)
        assertEquals(50, fit390.contextMaxWidthPx)

        // 2. Long branch name (feat/context-bar-redesign) + short Access: Access keeps full width, Branch gets all remaining room
        val longBranch = allocateComposerMetaRowWidths(
            totalWidthPx = 332,
            accessNaturalPx = 92,
            branchNaturalPx = 240,
            contextNaturalPx = 48,
            chipGapPx = 6,
            contextGapPx = 6,
        )
        val availLongBranch = 332 - (48 + 6) - 6 // 272
        assertEquals(92, longBranch.accessMaxWidthPx)
        assertEquals(availLongBranch - 92, longBranch.branchMaxWidthPx)
        assertEquals(48, longBranch.contextMaxWidthPx)
        assertTrue(longBranch.branchMaxWidthPx >= 180)

        // 3. Long Access (Auto-accept edits · Plan) + short branch (main): Branch keeps 100% full width, Access gets remaining room
        val longAccess = allocateComposerMetaRowWidths(
            totalWidthPx = 332,
            accessNaturalPx = 228,
            branchNaturalPx = 76,
            contextNaturalPx = 48,
            chipGapPx = 6,
            contextGapPx = 6,
        )
        val availLongAccess = 332 - (48 + 6) - 6 // 272
        assertEquals(76, longAccess.branchMaxWidthPx)
        assertEquals(availLongAccess - 76, longAccess.accessMaxWidthPx)
        assertEquals(48, longAccess.contextMaxWidthPx)

        // 4. Simultaneous worst-case (Auto-accept edits · Plan + very long branch) at 320dp & 360dp
        for (totalWidth in listOf(292, 332)) {
            val ctxW = 50
            val chipGap = 6
            val ctxGap = 6
            val avail = totalWidth - (ctxW + ctxGap) - chipGap
            val worst = allocateComposerMetaRowWidths(
                totalWidthPx = totalWidth,
                accessNaturalPx = 230,
                branchNaturalPx = 260,
                contextNaturalPx = ctxW,
                chipGapPx = chipGap,
                contextGapPx = ctxGap,
            )
            assertTrue("Branch must receive at least 52% floor share at width=$totalWidth", worst.branchMaxWidthPx >= (avail * 52) / 100)
            assertTrue("Access must receive at least 48% share at width=$totalWidth", worst.accessMaxWidthPx >= (avail * 48) / 100)
            assertTrue("Branch share should be >= Access share at width=$totalWidth", worst.branchMaxWidthPx >= worst.accessMaxWidthPx)
            assertEquals(avail, worst.accessMaxWidthPx + worst.branchMaxWidthPx)
            assertEquals(ctxW, worst.contextMaxWidthPx)
            assertTrue(worst.accessMaxWidthPx + chipGap + worst.branchMaxWidthPx + ctxGap + worst.contextMaxWidthPx <= totalWidth)
        }

        // 5. No context usage (contextNaturalPx == 0): full width minus chipGap goes to Access + Branch
        val noCtx = allocateComposerMetaRowWidths(
            totalWidthPx = 332,
            accessNaturalPx = 180,
            branchNaturalPx = 190,
            contextNaturalPx = 0,
            chipGapPx = 6,
            contextGapPx = 6,
        )
        assertEquals(0, noCtx.contextMaxWidthPx)
        assertEquals(332 - 6, noCtx.accessMaxWidthPx + noCtx.branchMaxWidthPx)
        assertTrue(noCtx.branchMaxWidthPx >= ((332 - 6) * 52) / 100)

        // 6. Extreme / zero / overflowing inputs stay safe with zero negative values or Int overflow
        val zeroWidth = allocateComposerMetaRowWidths(
            totalWidthPx = 0,
            accessNaturalPx = 100,
            branchNaturalPx = 120,
            contextNaturalPx = 48,
            chipGapPx = 6,
            contextGapPx = 6,
        )
        assertEquals(0, zeroWidth.accessMaxWidthPx)
        assertEquals(0, zeroWidth.branchMaxWidthPx)
        assertEquals(0, zeroWidth.contextMaxWidthPx)

        val tinyPositive = allocateComposerMetaRowWidths(
            totalWidthPx = 13,
            accessNaturalPx = 100,
            branchNaturalPx = 120,
            contextNaturalPx = 0,
            chipGapPx = 12,
            contextGapPx = 6,
        )
        // availForChips == 1 -> branch guaranteed min(wantBranch, max(1, floor)) == 1
        assertEquals(1, tinyPositive.branchMaxWidthPx)
        assertEquals(0, tinyPositive.accessMaxWidthPx)

        val hugeNoCtx = allocateComposerMetaRowWidths(
            totalWidthPx = Int.MAX_VALUE,
            accessNaturalPx = Int.MAX_VALUE,
            branchNaturalPx = Int.MAX_VALUE,
            contextNaturalPx = 0,
            chipGapPx = 6,
            contextGapPx = 6,
        )
        assertTrue(hugeNoCtx.accessMaxWidthPx > 0)
        assertTrue(hugeNoCtx.branchMaxWidthPx > 0)
        assertEquals(0, hugeNoCtx.contextMaxWidthPx)
        assertTrue(hugeNoCtx.accessMaxWidthPx.toLong() + hugeNoCtx.branchMaxWidthPx.toLong() <= Int.MAX_VALUE.toLong() - 6L)

        val hugeAll = allocateComposerMetaRowWidths(
            totalWidthPx = Int.MAX_VALUE,
            accessNaturalPx = Int.MAX_VALUE,
            branchNaturalPx = Int.MAX_VALUE,
            contextNaturalPx = Int.MAX_VALUE,
            chipGapPx = 6,
            contextGapPx = 6,
        )
        assertEquals(0, hugeAll.accessMaxWidthPx)
        assertEquals(0, hugeAll.branchMaxWidthPx)
        assertEquals(Int.MAX_VALUE, hugeAll.contextMaxWidthPx)

        val negativeInputs = allocateComposerMetaRowWidths(
            totalWidthPx = -50,
            accessNaturalPx = -10,
            branchNaturalPx = -20,
            contextNaturalPx = -30,
            chipGapPx = -4,
            contextGapPx = -4,
        )
        assertEquals(0, negativeInputs.accessMaxWidthPx)
        assertEquals(0, negativeInputs.branchMaxWidthPx)
        assertEquals(0, negativeInputs.contextMaxWidthPx)
    }
}
