package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.LocalPresenterRules
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.protocol.ActivityItem
import io.github.xinghe98.skein.protocol.ActivitySummary
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.ThroughputTier
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.TimelineRenderItemDto
import io.github.xinghe98.skein.protocol.TokenUsage
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.protocol.TurnMetrics
import io.github.xinghe98.skein.protocol.TurnMetricsFallback
import io.github.xinghe98.skein.protocol.TurnSummary
import io.github.xinghe98.skein.protocol.WorkLogPayload
import io.github.xinghe98.skein.ui.components.buildTurnMetricsDetailRows
import io.github.xinghe98.skein.ui.screens.TimelineDisplayItem
import io.github.xinghe98.skein.ui.screens.buildInterleavedTimelineItems
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class TurnMetricsParityTest {

    @Test
    fun `estimateTokenUnits is strictly additive across codepoints including CJK and astral surrogates`() {
        val text = "Hello world! 实现 token 吞吐计速与总量计数，支持万/亿单位。func main() {} \uD840\uDC00"
        val wholeUnits = TurnMetricsFallback.estimateTokenUnits(text)
        assertTrue("Expected positive units, got $wholeUnits", wholeUnits > 0L)

        // Split by Unicode codepoint (preserving surrogate pairs) and verify exact additivity
        var splitUnits = 0L
        var i = 0
        while (i < text.length) {
            val step = if (text[i].isHighSurrogate() && i + 1 < text.length && text[i + 1].isLowSurrogate()) 2 else 1
            splitUnits += TurnMetricsFallback.estimateTokenUnits(text.substring(i, i + step))
            i += step
        }
        assertEquals("Token units must be strictly additive across codepoints", wholeUnits, splitUnits)

        // Astral CJK Extension B codepoint (U+20000) carries full CJK weight (67 units)
        assertEquals(67L, TurnMetricsFallback.estimateTokenUnits("\uD840\uDC00"))

        // CJK runes carry heavier weight (~1.5 runes/tok) than ASCII letters (~4 chars/tok)
        val cjkTok = TurnMetricsFallback.estimateTextTokens("这是一段用于校验中文分词估算权重的测试文本内容")
        val asciiTok = TurnMetricsFallback.estimateTextTokens("abcdefghijklmnopqrstuvwxyz")
        assertTrue("Expected CJK tokens ($cjkTok) > ASCII tokens ($asciiTok)", cjkTok > asciiTok)
    }

    @Test
    fun `computeTurnMetrics mirrors Go for completed OMP turn excluding tool call pause`() {
        val summary = TurnSummary(
            turnId = "turn-omp",
            stopReason = "end_turn",
            durationMs = 22_500L,
            activeStreamMs = 2_000L,
            startedAt = "2026-12-13T03:00:00.000Z",
            firstTokenAt = "2026-12-13T03:00:00.500Z",
            lastTokenAt = "2026-12-13T03:00:22.000Z",
            usage = TokenUsage(
                inputTokens = 10_000L,
                outputTokens = 200L,
                cachedTokens = 2_000L,
            ),
            completed = true,
        )

        val metrics = TurnMetricsFallback.computeTurnMetrics(
            harness = ProtocolConstants.HARNESS_OMP,
            summary = summary,
            message = null,
            thoughts = emptyList(),
            isStreaming = false,
        )
        assertNotNull(metrics)
        metrics!!
        assertFalse(metrics.isLive)
        assertFalse(metrics.isEstimated)
        assertEquals(12_200L, metrics.totalTokens)
        assertEquals(10_000L, metrics.inputTokens)
        assertEquals(200L, metrics.outputTokens)
        assertEquals(2_000L, metrics.cachedTokens)
        assertEquals(2_000L, metrics.activeStreamMs)
        assertEquals(22_500L, metrics.durationMs)
        assertEquals(500L, metrics.ttftMs)
        // 200 output tokens / 2.0s active stream = 100.0 tok/s (not diluted by 18s tool pause)
        assertEquals(100.0, metrics.tokensPerSec, 0.2)
    }

    @Test
    fun `computeTurnMetrics prevents Codex double-counting and applies single-burst batch fallback`() {
        val codexSummary = TurnSummary(
            turnId = "turn-codex",
            durationMs = 4_000L,
            completed = true,
            usage = TokenUsage(
                inputTokens = 12_000L,
                cachedTokens = 3_000L,
                outputTokens = 400L,
                reasoningTokens = 120L,
            ),
        )
        val codexMetrics = TurnMetricsFallback.computeTurnMetrics(
            harness = ProtocolConstants.HARNESS_CODEX,
            summary = codexSummary,
            message = null,
            thoughts = emptyList(),
            isStreaming = false,
        )
        assertNotNull(codexMetrics)
        codexMetrics!!
        assertEquals(12_400L, codexMetrics.totalTokens)
        assertEquals(9_000L, codexMetrics.inputTokens)
        assertEquals(3_000L, codexMetrics.cachedTokens)
        assertEquals(400L, codexMetrics.outputTokens)
        assertEquals(0L, codexMetrics.reasoningTokens)
        assertEquals(100.0, codexMetrics.tokensPerSec, 0.1)

        // Single-burst anomaly guard: 250ms active stream with 1000 output tokens => 4000 tok/s (> 1500),
        // so with a 10s wall DurationMs it falls back to DurationMs => 100.0 tok/s.
        val burstSummary = TurnSummary(
            turnId = "turn-burst",
            durationMs = 10_000L,
            activeStreamMs = 250L,
            completed = true,
            usage = TokenUsage(
                inputTokens = 5_000L,
                outputTokens = 1_000L,
            ),
        )
        val burstMetrics = TurnMetricsFallback.computeTurnMetrics(
            harness = ProtocolConstants.HARNESS_OMP,
            summary = burstSummary,
            message = null,
            thoughts = emptyList(),
            isStreaming = false,
        )
        assertNotNull(burstMetrics)
        assertEquals(100.0, burstMetrics!!.tokensPerSec, 0.1)
    }

    @Test
    fun `computeTurnMetrics handles live streaming estimation and ignores Go zero timestamps`() {
        val liveSummary = TurnSummary(
            turnId = "turn-live",
            completed = false,
            startedAt = "2026-12-13T03:00:00.000Z",
            firstTokenAt = "2026-12-13T03:00:00.500Z",
            lastTokenAt = "2026-12-13T03:00:01.500Z",
            activeStreamMs = 1_000L,
            streamedTokenUnits = 3_000L,
            estimatedOutputTokens = 30L,
            liveTokensPerSec = 20.0,
        )
        val liveMetrics = TurnMetricsFallback.computeTurnMetrics(
            harness = ProtocolConstants.HARNESS_OMP,
            summary = liveSummary,
            message = null,
            thoughts = emptyList(),
            isStreaming = true,
        )
        assertNotNull(liveMetrics)
        liveMetrics!!
        assertTrue(liveMetrics.isLive)
        assertTrue(liveMetrics.isEstimated)
        assertEquals(30L, liveMetrics.totalTokens)
        assertEquals(20.0, liveMetrics.tokensPerSec, 0.1)
        assertEquals(500L, liveMetrics.ttftMs)
        // Wall-clock elapsed time since StartedAt (03:00:00.000Z -> 03:00:01.500Z), including 500ms TTFT
        assertEquals(1_500L, liveMetrics.durationMs)

        // Live wall-clock duration advances with lastActivityAt across a tool pause without diluting tok/s
        val toolPauseSummary = liveSummary.copy(
            lastActivityAt = "2026-12-13T03:00:20.000Z",
        )
        val toolPauseMetrics = TurnMetricsFallback.computeTurnMetrics(
            harness = ProtocolConstants.HARNESS_OMP,
            summary = toolPauseSummary,
            message = null,
            thoughts = emptyList(),
            isStreaming = true,
        )
        assertNotNull(toolPauseMetrics)
        toolPauseMetrics!!
        assertEquals(20_000L, toolPauseMetrics.durationMs)
        assertEquals(20.0, toolPauseMetrics.tokensPerSec, 0.1)

        // Completed turn recovers full wall-clock duration from completedAt - startedAt when durationMs is shorter or 0
        val shorterDurationCompleted = TurnSummary(
            turnId = "turn-wall-recover-shorter",
            completed = true,
            startedAt = "2026-12-13T03:00:00.000Z",
            firstTokenAt = "2026-12-13T03:00:01.000Z",
            lastTokenAt = "2026-12-13T03:00:06.000Z",
            completedAt = "2026-12-13T03:00:45.000Z",
            durationMs = 5_000L,
            activeStreamMs = 2_000L,
            usage = TokenUsage(inputTokens = 1_000L, outputTokens = 200L),
        )
        val shorterRecovered = TurnMetricsFallback.computeTurnMetrics(
            harness = ProtocolConstants.HARNESS_OMP,
            summary = shorterDurationCompleted,
            message = null,
            thoughts = emptyList(),
            isStreaming = false,
        )
        assertNotNull(shorterRecovered)
        assertEquals(45_000L, shorterRecovered!!.durationMs)
        assertEquals(100.0, shorterRecovered.tokensPerSec, 0.1)

        val zeroDurationCompleted = shorterDurationCompleted.copy(
            turnId = "turn-wall-recover-zero",
            durationMs = 0L,
        )
        val zeroRecovered = TurnMetricsFallback.computeTurnMetrics(
            harness = ProtocolConstants.HARNESS_OMP,
            summary = zeroDurationCompleted,
            message = null,
            thoughts = emptyList(),
            isStreaming = false,
        )
        assertNotNull(zeroRecovered)
        assertEquals(45_000L, zeroRecovered!!.durationMs)

        // Duration-only completed turn (no usage, no estimated output text) still emits displayable metrics
        val durationOnlySummary = TurnSummary(
            turnId = "turn-duration-only",
            completed = true,
            durationMs = 12_000L,
        )
        val durationOnlyMetrics = TurnMetricsFallback.computeTurnMetrics(
            harness = ProtocolConstants.HARNESS_OMP,
            summary = durationOnlySummary,
            message = null,
            thoughts = emptyList(),
            isStreaming = false,
        )
        assertNotNull(durationOnlyMetrics)
        durationOnlyMetrics!!
        assertTrue(durationOnlyMetrics.hasDisplayData)
        assertEquals(12_000L, durationOnlyMetrics.durationMs)
        assertEquals(0L, durationOnlyMetrics.totalTokens)
        assertEquals(0.0, durationOnlyMetrics.tokensPerSec, 0.0)
        assertFalse(durationOnlyMetrics.isLive)
        assertFalse(durationOnlyMetrics.isEstimated)

        // Go zero time.Time ("0001-01-01T00:00:00Z") must never produce bogus TTFT/span
        val zeroTsSummary = TurnSummary(
            turnId = "turn-zero-ts",
            completed = false,
            startedAt = "0001-01-01T00:00:00Z",
            firstTokenAt = "2026-12-13T03:00:00.500Z",
            lastTokenAt = "0001-01-01T00:00:00Z",
            activeStreamMs = 0L,
            estimatedOutputTokens = 40L,
        )
        val zeroTsMetrics = TurnMetricsFallback.computeTurnMetrics(
            harness = ProtocolConstants.HARNESS_OMP,
            summary = zeroTsSummary,
            message = null,
            thoughts = emptyList(),
            isStreaming = true,
        )
        assertNotNull(zeroTsMetrics)
        assertEquals(0L, zeroTsMetrics!!.ttftMs)
        assertEquals(0.0, zeroTsMetrics.tokensPerSec, 0.0)
        assertEquals(40L, zeroTsMetrics.totalTokens)
    }

    @Test
    fun `formatting and gauge helpers match Go 1 to 1 across en-US and zh-CN`() {
        assertEquals("", TurnMetricsFallback.formatThroughputTps(0.0, false))
        assertEquals("", TurnMetricsFallback.formatThroughputTps(Double.NaN, false))
        assertEquals("0.1 tok/s", TurnMetricsFallback.formatThroughputTps(0.02, false))
        assertEquals("~58.4 tok/s", TurnMetricsFallback.formatThroughputTps(58.44, true))
        assertEquals("100 tok/s", TurnMetricsFallback.formatThroughputTps(99.95, false))
        assertEquals("142 tok/s", TurnMetricsFallback.formatThroughputTps(142.3, false))

        assertEquals("1.25万 tok", TurnMetricsFallback.formatTurnTokenTotal(12_500L, "zh-CN", false))
        assertEquals("12.5K tok", TurnMetricsFallback.formatTurnTokenTotal(12_500L, "en-US", false))
        assertEquals("1.5亿 tok", TurnMetricsFallback.formatTurnTokenTotal(150_000_000L, "zh-CN", false))
        assertEquals("150M tok", TurnMetricsFallback.formatTurnTokenTotal(150_000_000L, "en-US", false))
        assertEquals("~840 tok", TurnMetricsFallback.formatTurnTokenTotal(840L, "zh-CN", true))

        assertEquals("", TurnMetricsFallback.formatTurnDurationMs(0L))
        assertEquals("420ms", TurnMetricsFallback.formatTurnDurationMs(420L))
        assertEquals("3.4s", TurnMetricsFallback.formatTurnDurationMs(3_420L))
        assertEquals("18s", TurnMetricsFallback.formatTurnDurationMs(18_000L))
        assertEquals("1m 12s", TurnMetricsFallback.formatTurnDurationMs(72_000L))
        assertEquals("1h", TurnMetricsFallback.formatTurnDurationMs(3_600_000L))
        assertEquals("1h 2m", TurnMetricsFallback.formatTurnDurationMs(3_720_000L))
        assertEquals("1h 2m 5s", TurnMetricsFallback.formatTurnDurationMs(3_725_000L))

        assertEquals(0, TurnMetricsFallback.throughputBarCount(0.0, 5))
        val bars12 = TurnMetricsFallback.throughputBarCount(12.0, 5)
        assertTrue("Expected 1..2 bars at 12 tok/s, got $bars12", bars12 in 1..2)
        assertEquals(5, TurnMetricsFallback.throughputBarCount(150.0, 5))

        assertEquals(ThroughputTier.NONE, TurnMetricsFallback.throughputSpeedTier(0.0))
        assertEquals(ThroughputTier.SLOW, TurnMetricsFallback.throughputSpeedTier(18.0))
        assertEquals(ThroughputTier.STEADY, TurnMetricsFallback.throughputSpeedTier(25.0))
        assertEquals(ThroughputTier.STEADY, TurnMetricsFallback.throughputSpeedTier(48.0))
        assertEquals(ThroughputTier.FAST, TurnMetricsFallback.throughputSpeedTier(70.0))
        assertEquals(ThroughputTier.FAST, TurnMetricsFallback.throughputSpeedTier(92.0))

        val compactMetrics = TurnMetrics(
            tokensPerSec = 74.2,
            totalTokens = 12_500L,
            durationMs = 72_000L,
            isEstimated = false,
        )
        assertEquals(
            "74.2 tok/s · 1m 12s",
            TurnMetricsFallback.formatTurnMetricsCompactLine(compactMetrics, "zh-CN"),
        )
        assertEquals(
            "74.2 tok/s · 1m 12s",
            TurnMetricsFallback.formatTurnMetricsCompactLine(compactMetrics, "en-US"),
        )

        val durationOnlyCompact = TurnMetrics(
            durationMs = 4_800L,
            isEstimated = false,
        )
        assertTrue(durationOnlyCompact.hasDisplayData)
        assertEquals(
            "4.8s",
            TurnMetricsFallback.formatTurnMetricsCompactLine(durationOnlyCompact, "zh-CN"),
        )
        assertEquals(
            "4.8s",
            TurnMetricsFallback.formatTurnMetricsCompactLine(durationOnlyCompact, "en-US"),
        )

        val sparseTokenOnlyCompact = TurnMetrics(
            tokensPerSec = 0.0,
            durationMs = 0L,
            totalTokens = 840L,
            isEstimated = true,
        )
        assertEquals(
            "~840 tok",
            TurnMetricsFallback.formatTurnMetricsCompactLine(sparseTokenOnlyCompact, "zh-CN"),
        )
        assertEquals(
            "~840 tok",
            TurnMetricsFallback.formatTurnMetricsCompactLine(sparseTokenOnlyCompact, "en-US"),
        )
    }

    @Test
    fun `TurnSummary TurnMetrics and TimelineRenderItemDto deserialize Go wire JSON accurately`() {
        val renderItemJson = """
            {
              "key": "a-msg-1-10",
              "kind": "assistant_turn",
              "turn_id": "turn-42",
              "harness": "omp",
              "turn_metrics": {
                "tokens_per_sec": 88.5,
                "total_tokens": 18400,
                "input_tokens": 12000,
                "output_tokens": 900,
                "reasoning_tokens": 300,
                "cached_tokens": 4800,
                "cache_write_tokens": 400,
                "duration_ms": 14200,
                "active_stream_ms": 13560,
                "ttft_ms": 480,
                "is_live": false,
                "is_estimated": false
              }
            }
        """.trimIndent()
        val decoded = ProtocolJson.decodeFromString<TimelineRenderItemDto>(renderItemJson)
        val m = decoded.turnMetrics
        assertNotNull(m)
        m!!
        assertTrue(m.hasDisplayData)
        assertEquals(88.5, m.tokensPerSec, 1e-6)
        assertEquals(18_400L, m.totalTokens)
        assertEquals(12_000L, m.inputTokens)
        assertEquals(900L, m.outputTokens)
        assertEquals(300L, m.reasoningTokens)
        assertEquals(4_800L, m.cachedTokens)
        assertEquals(400L, m.cacheWriteTokens)
        assertEquals(14_200L, m.durationMs)
        assertEquals(13_560L, m.activeStreamMs)
        assertEquals(480L, m.ttftMs)
        assertFalse(m.isLive)
        assertFalse(m.isEstimated)

        val summaryJson = """
            {
              "turn_id": "turn-42",
              "stop_reason": "end_turn",
              "duration_ms": 6200,
              "completed": false,
              "started_at": "2026-12-13T03:00:00Z",
              "completed_at": "2026-12-13T03:00:06.200Z",
              "first_token_at": "2026-12-13T03:00:00.420Z",
              "last_token_at": "2026-12-13T03:00:03.620Z",
              "last_activity_at": "2026-12-13T03:00:05.900Z",
              "active_stream_ms": 3200,
              "streamed_token_units": 24800,
              "estimated_output_tokens": 248,
              "live_tokens_per_sec": 77.5
            }
        """.trimIndent()
        val summary = ProtocolJson.decodeFromString<TurnSummary>(summaryJson)
        assertEquals("turn-42", summary.turnId)
        assertEquals("2026-12-13T03:00:06.200Z", summary.completedAt)
        assertEquals("2026-12-13T03:00:05.900Z", summary.lastActivityAt)
        assertEquals(3_200L, summary.activeStreamMs)
        assertEquals(24_800L, summary.streamedTokenUnits)
        assertEquals(248L, summary.estimatedOutputTokens)
        assertEquals(77.5, summary.liveTokensPerSec, 1e-6)
    }

    @Test
    fun `presenter and timeline display builder attach turnMetrics only to final segment per turn`() {
        val timeline = SessionTimeline(
            sessionId = "sess-multi-seg",
            messages = listOf(
                TimelineMessage(
                    id = "u1",
                    seq = 1L,
                    turnId = "turn-1",
                    role = ProtocolConstants.ROLE_USER,
                    content = "Run audit",
                    timestamp = "2026-12-13T03:00:00Z",
                ),
                TimelineMessage(
                    id = "a1-part1",
                    seq = 2L,
                    turnId = "turn-1",
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    harness = ProtocolConstants.HARNESS_OMP,
                    content = "First segment before tool output.",
                    timestamp = "2026-12-13T03:00:01Z",
                ),
                TimelineMessage(
                    id = "a1-part2",
                    seq = 3L,
                    turnId = "turn-1",
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    harness = ProtocolConstants.HARNESS_OMP,
                    content = "Final segment after verification.",
                    timestamp = "2026-12-13T03:00:04Z",
                ),
                TimelineMessage(
                    id = "u2",
                    seq = 4L,
                    turnId = "turn-2",
                    role = ProtocolConstants.ROLE_USER,
                    content = "Stream follow-up",
                    timestamp = "2026-12-13T03:01:00Z",
                ),
                TimelineMessage(
                    id = "a2",
                    seq = 5L,
                    turnId = "turn-2",
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    harness = ProtocolConstants.HARNESS_OMP,
                    content = "Streaming live tokens...",
                    streaming = true,
                    timestamp = "2026-12-13T03:01:02Z",
                ),
            ),
            thoughts = listOf(
                ThoughtBlock(
                    thoughtId = "th-2",
                    seq = 4L,
                    turnId = "turn-2",
                    content = "Drafting answer",
                    completed = false,
                ),
            ),
            turns = mapOf(
                "turn-1" to TurnSummary(
                    turnId = "turn-1",
                    stopReason = "end_turn",
                    durationMs = 4_000L,
                    activeStreamMs = 2_500L,
                    usage = TokenUsage(inputTokens = 8_000L, outputTokens = 250L, cachedTokens = 2_000L),
                    completed = true,
                ),
                "turn-2" to TurnSummary(
                    turnId = "turn-2",
                    completed = false,
                    activeStreamMs = 1_500L,
                    estimatedOutputTokens = 96L,
                    liveTokensPerSec = 64.0,
                ),
            ),
        )

        // 1. LocalPresenterRules (DTO parity)
        val dtoItems = LocalPresenterRules.buildInterleavedTimeline(
            timeline = timeline,
            sessionHarness = ProtocolConstants.HARNESS_OMP,
            isSessionRunning = true,
        )
        val dtoAssts = dtoItems.filter { it.kind == ProtocolConstants.TIMELINE_KIND_ASSISTANT_TURN }
        assertEquals(3, dtoAssts.size)
        assertNull("First segment of multi-segment turn must not duplicate metrics", dtoAssts[0].turnMetrics)
        assertNotNull("Final segment of turn-1 must carry completed metrics", dtoAssts[1].turnMetrics)
        assertEquals(10_250L, dtoAssts[1].turnMetrics!!.totalTokens)
        assertEquals(100.0, dtoAssts[1].turnMetrics!!.tokensPerSec, 0.1)
        assertFalse(dtoAssts[1].turnMetrics!!.isLive)

        assertNotNull("Streaming turn-2 must carry live metrics", dtoAssts[2].turnMetrics)
        assertTrue(dtoAssts[2].turnMetrics!!.isLive)
        assertTrue(dtoAssts[2].turnMetrics!!.isEstimated)
        assertEquals(64.0, dtoAssts[2].turnMetrics!!.tokensPerSec, 0.1)

        // 2. ThreadTimelineScreen display builder
        val displayItems = buildInterleavedTimelineItems(
            timeline = timeline,
            sessionHarness = ProtocolConstants.HARNESS_OMP,
            isSessionRunning = true,
        )
        val displayAssts = displayItems.filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>()
        assertEquals(3, displayAssts.size)
        assertNull("First display segment of turn-1 must not duplicate metrics", displayAssts[0].turnMetrics)
        assertEquals(dtoAssts[1].turnMetrics, displayAssts[1].turnMetrics)
        assertEquals(dtoAssts[2].turnMetrics, displayAssts[2].turnMetrics)
    }

    @Test
    fun `demo preview client populates exact and live turn metrics across demo sessions`() = runTest {
        val demo = DemoPreviewBridgeClient()
        val snap = demo.state.value.snapshot

        val pinningBlocks = buildInterleavedTimelineItems(
            timeline = snap.timelines.getValue("sess-ssh-pinning"),
            sessionHarness = ProtocolConstants.HARNESS_OMP,
            isSessionRunning = true,
        ).filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>()
        assertEquals(2, pinningBlocks.size)
        assertNotNull(pinningBlocks[0].turnMetrics)
        assertFalse(pinningBlocks[0].turnMetrics!!.isLive)
        assertFalse(pinningBlocks[0].turnMetrics!!.isEstimated)
        assertEquals(15_420L, pinningBlocks[0].turnMetrics!!.totalTokens)

        assertNotNull(pinningBlocks[1].turnMetrics)
        assertTrue(pinningBlocks[1].turnMetrics!!.isLive)
        assertTrue(pinningBlocks[1].turnMetrics!!.isEstimated)
        assertEquals(78.4, pinningBlocks[1].turnMetrics!!.tokensPerSec, 0.1)

        // Sending a new demo turn also populates completed turn metrics
        demo.startTurn("host-devbox", "sess-ssh-pinning", "Verify metrics footer", "cmsg-metrics-test")
        val afterBlocks = buildInterleavedTimelineItems(
            timeline = demo.state.value.snapshot.timelines.getValue("sess-ssh-pinning"),
            sessionHarness = ProtocolConstants.HARNESS_OMP,
            isSessionRunning = false,
        ).filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>()
        val latestMetrics = afterBlocks.last().turnMetrics
        assertNotNull(latestMetrics)
        assertTrue(latestMetrics!!.hasDisplayData)
        assertFalse(latestMetrics.isLive)
    }

    @Test
    fun `turn metrics bilingual locale strings resolve cleanly in en-US and zh-CN`() {
        assertEquals("Generating", SkeinStringCatalog.resolve("en-US", SkeinStr.timeline_turn_metrics_live))
        assertEquals("生成中", SkeinStringCatalog.resolve("zh-CN", SkeinStr.timeline_turn_metrics_live))
        assertEquals("Est.", SkeinStringCatalog.resolve("en-US", SkeinStr.timeline_turn_metrics_estimated))
        assertEquals("估算", SkeinStringCatalog.resolve("zh-CN", SkeinStr.timeline_turn_metrics_estimated))
        assertEquals(
            "Speed 74.2 tok/s",
            SkeinStringCatalog.resolve("en-US", SkeinStr.timeline_turn_metrics_detail_speed, "74.2 tok/s"),
        )
        assertEquals(
            "吞吐 74.2 tok/s",
            SkeinStringCatalog.resolve("zh-CN", SkeinStr.timeline_turn_metrics_detail_speed, "74.2 tok/s"),
        )
        assertEquals(
            "TTFT 420ms",
            SkeinStringCatalog.resolve("en-US", SkeinStr.timeline_turn_metrics_detail_ttft, "420ms"),
        )
        assertEquals(
            "首字 420ms",
            SkeinStringCatalog.resolve("zh-CN", SkeinStr.timeline_turn_metrics_detail_ttft, "420ms"),
        )
        assertEquals(
            "Cache write 400",
            SkeinStringCatalog.resolve("en-US", SkeinStr.timeline_turn_metrics_detail_cache_write, "400"),
        )
        assertEquals(
            "缓存写入 400",
            SkeinStringCatalog.resolve("zh-CN", SkeinStr.timeline_turn_metrics_detail_cache_write, "400"),
        )

        val labelAndHintKeys = listOf(
            SkeinStr.timeline_turn_metrics_label_speed,
            SkeinStr.timeline_turn_metrics_hint_speed,
            SkeinStr.timeline_turn_metrics_label_total,
            SkeinStr.timeline_turn_metrics_hint_total,
            SkeinStr.timeline_turn_metrics_label_input,
            SkeinStr.timeline_turn_metrics_hint_input,
            SkeinStr.timeline_turn_metrics_label_output,
            SkeinStr.timeline_turn_metrics_hint_output,
            SkeinStr.timeline_turn_metrics_label_reasoning,
            SkeinStr.timeline_turn_metrics_hint_reasoning,
            SkeinStr.timeline_turn_metrics_label_cached,
            SkeinStr.timeline_turn_metrics_hint_cached,
            SkeinStr.timeline_turn_metrics_label_cache_write,
            SkeinStr.timeline_turn_metrics_hint_cache_write,
            SkeinStr.timeline_turn_metrics_label_duration,
            SkeinStr.timeline_turn_metrics_hint_duration,
            SkeinStr.timeline_turn_metrics_label_ttft,
            SkeinStr.timeline_turn_metrics_hint_ttft,
            SkeinStr.timeline_turn_metrics_hint_estimated,
        )
        labelAndHintKeys.forEach { key ->
            val en = SkeinStringCatalog.resolve("en-US", key)
            val zh = SkeinStringCatalog.resolve("zh-CN", key)
            assertTrue("Missing en-US copy for $key", en.isNotBlank() && en != key)
            assertTrue("Missing zh-CN copy for $key", zh.isNotBlank() && zh != key)
        }
    }

    @Test
    fun `buildTurnMetricsDetailRows emits structured localized explanations and omits zero fields`() {
        val fullMetrics = TurnMetrics(
            tokensPerSec = 88.5,
            totalTokens = 18_400L,
            inputTokens = 12_000L,
            outputTokens = 900L,
            reasoningTokens = 300L,
            cachedTokens = 4_800L,
            cacheWriteTokens = 400L,
            durationMs = 14_200L,
            ttftMs = 480L,
            isEstimated = false,
        )
        val expectedKeys = listOf(
            "speed",
            "total",
            "input",
            "output",
            "reasoning",
            "cached",
            "cache_write",
            "duration",
            "ttft",
        )

        val enRows = buildTurnMetricsDetailRows(fullMetrics, "en-US")
        assertEquals(expectedKeys, enRows.map { it.key })
        assertTrue(enRows.first().isSpeed)
        assertTrue(enRows.drop(1).none { it.isSpeed })
        enRows.forEach { row ->
            assertTrue("Expected non-blank label for ${row.key}", row.label.isNotBlank())
            assertTrue("Expected non-blank hint for ${row.key}", row.hint.isNotBlank())
            assertTrue("Expected non-blank value for ${row.key}", row.value.isNotBlank())
        }
        assertEquals("88.5 tok/s", enRows[0].value)
        assertEquals("18.4K tok", enRows[1].value)
        assertEquals("400 tok", enRows[6].value)
        assertEquals("14s", enRows[7].value)
        assertEquals("480ms", enRows[8].value)

        val zhRows = buildTurnMetricsDetailRows(fullMetrics, "zh-CN")
        assertEquals(expectedKeys, zhRows.map { it.key })
        assertEquals("吞吐速度", zhRows[0].label)
        assertEquals("1.84万 tok", zhRows[1].value)
        assertEquals("缓存写入", zhRows[6].label)
        assertEquals("首字延迟", zhRows[8].label)
        zhRows.forEachIndexed { idx, row ->
            assertTrue("Expected non-blank zh-CN hint for ${row.key}", row.hint.isNotBlank())
            assertFalse("Expected zh-CN hint to differ from en-US for ${row.key}", row.hint == enRows[idx].hint)
        }

        val sparseMetrics = TurnMetrics(
            totalTokens = 650L,
            outputTokens = 650L,
            isEstimated = true,
        )
        val sparseRows = buildTurnMetricsDetailRows(sparseMetrics, "en-US")
        assertEquals(listOf("total", "output"), sparseRows.map { it.key })
        assertEquals("~650 tok", sparseRows[0].value)
        assertEquals("650 tok", sparseRows[1].value)
    }

    @Test
    fun `TurnMetricsFooter uses borderless text button style without trailing live loader animation`() {
        val badgeFile = generateSequence(java.io.File(".").absoluteFile) { it.parentFile }
            .map { java.io.File(it, "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/components/TurnMetricsBadge.kt") }
            .firstOrNull { it.exists() }
            ?: error("Could not locate TurnMetricsBadge.kt")
        val source = badgeFile.readText(Charsets.UTF_8)
        assertFalse(
            "TurnMetricsFooter must not wrap throughput readout in a boxed SkeinCompactSurface background",
            source.contains("SkeinCompactSurface"),
        )
        assertFalse(
            "TurnMetricsFooter must not render a trailing BraidedThinkingIndicator loading animation",
            source.contains("BraidedThinkingIndicator"),
        )
        assertFalse(
            "TurnMetricsFooter must not render the inline live generating pill inside the tok/s readout",
            source.contains("timeline_turn_metrics_live"),
        )
        assertTrue(
            "TurnMetricsFooter should expose borderless clickable Role.Button text-button semantics",
            source.contains("role = Role.Button") && source.contains("ripple("),
        )
        assertFalse(
            "TurnMetricsFooter must use a single-line Row rather than wrapping FlowRow",
            source.contains("FlowRow"),
        )
        assertFalse(
            "TurnMetricsFooter must not read infiniteTransition.animateFloat via property delegation in composable scope",
            Regex("""by\s+infiniteTransition\.animateFloat""").containsMatchIn(source),
        )
        assertTrue(
            "TurnMetricsFooter must gate rememberInfiniteTransition on litBars > 0 and defer activeBarAlpha() read to Canvas",
            source.contains("metrics.isLive && !reducedMotion && litBars > 0") &&
                source.contains("activeBarAlpha: () -> Float") &&
                source.contains("activeBarAlpha()"),
        )
        val footerSource = source.substringAfter("fun TurnMetricsFooter(")
        assertTrue(
            "TurnMetricsFooter must wire TurnMetricsFallback.formatTurnDurationMs(metrics.durationMs) on the collapsed bar",
            footerSource.contains("TurnMetricsFallback.formatTurnDurationMs(metrics.durationMs)"),
        )
    }

    @Test
    fun `AssistantTurnBlock key stays identical across entire turn lifecycle and distinct across multi-segment turns`() {
        val sid = "sess-key-stable"
        val tid = "turn-42"
        val expectedCanonicalKey = "asst-turn-$sid-$tid"
        val userMsg = TimelineMessage(
            id = "u42",
            seq = 1L,
            turnId = tid,
            role = ProtocolConstants.ROLE_USER,
            content = "Eliminate timeline jitter",
            timestamp = "2026-12-14T23:00:00Z",
        )

        // 1. Confirmed user turn while session is running (synthetic pending placeholder)
        val stagePending = buildInterleavedTimelineItems(
            timeline = SessionTimeline(sessionId = sid, messages = listOf(userMsg)),
            sessionHarness = ProtocolConstants.HARNESS_OMP,
            isSessionRunning = true,
        ).filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>().single()
        assertTrue(stagePending.isSyntheticPlaceholder)
        assertEquals(expectedCanonicalKey, stagePending.key)

        // 2. Thought-only streaming stage
        val thought = ThoughtBlock(
            thoughtId = "th-42",
            seq = 2L,
            turnId = tid,
            content = "Auditing LazyColumn keys...",
            completed = false,
            timestamp = "2026-12-14T23:00:01Z",
        )
        val stageThought = buildInterleavedTimelineItems(
            timeline = SessionTimeline(sessionId = sid, messages = listOf(userMsg), thoughts = listOf(thought)),
            sessionHarness = ProtocolConstants.HARNESS_OMP,
            isSessionRunning = true,
        ).filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>().single()
        assertEquals(expectedCanonicalKey, stageThought.key)

        // 3a. Tool-only streaming stage
        val tool = ToolCallState(
            toolCallId = "tc-42",
            seq = 3L,
            turnId = tid,
            name = "read_file",
            kind = "read",
            status = "running",
        )
        val stageTool = buildInterleavedTimelineItems(
            timeline = SessionTimeline(sessionId = sid, messages = listOf(userMsg), toolCalls = listOf(tool)),
            sessionHarness = ProtocolConstants.HARNESS_OMP,
            isSessionRunning = true,
        ).filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>().single()
        assertEquals(expectedCanonicalKey, stageTool.key)

        // 3b. Unkeyed WorkLog-only stage after user turn
        val stageWorkLog = buildInterleavedTimelineItems(
            timeline = SessionTimeline(
                sessionId = sid,
                messages = listOf(userMsg),
                workLog = listOf(WorkLogPayload(entryId = "wl-42", kind = "command", title = "gradlew test", status = "running")),
            ),
            sessionHarness = ProtocolConstants.HARNESS_OMP,
            isSessionRunning = true,
        ).filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>().single()
        assertEquals(expectedCanonicalKey, stageWorkLog.key)

        // 3c. Canonical ActivitySummary-only stage after user turn
        val stageActivity = buildInterleavedTimelineItems(
            timeline = SessionTimeline(
                sessionId = sid,
                messages = listOf(userMsg),
                activitySummary = ActivitySummary(
                    commandCount = 1,
                    totalCount = 1,
                    activeCount = 1,
                    items = listOf(
                        ActivityItem(
                            id = "act-42",
                            turnId = tid,
                            category = ProtocolConstants.ACTIVITY_CATEGORY_COMMAND,
                            title = "gradlew test",
                            status = "running",
                            active = true,
                        ),
                    ),
                ),
            ),
            sessionHarness = ProtocolConstants.HARNESS_OMP,
            isSessionRunning = true,
        ).filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>().single()
        assertEquals(expectedCanonicalKey, stageActivity.key)

        // 4. First streaming message.delta arrives
        val stageDelta = buildInterleavedTimelineItems(
            timeline = SessionTimeline(
                sessionId = sid,
                messages = listOf(
                    userMsg,
                    TimelineMessage(
                        id = "a42",
                        seq = 4L,
                        turnId = tid,
                        role = ProtocolConstants.ROLE_ASSISTANT,
                        content = "Root cause identified:",
                        streaming = true,
                    ),
                ),
                thoughts = listOf(thought.copy(completed = true)),
                toolCalls = listOf(tool.copy(status = "done")),
            ),
            sessionHarness = ProtocolConstants.HARNESS_OMP,
            isSessionRunning = true,
        ).filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>().single()
        assertFalse(stageDelta.isSyntheticPlaceholder)
        assertTrue(stageDelta.isStreaming)
        assertEquals(expectedCanonicalKey, stageDelta.key)

        // 5. Completed message with reconciled seq / lastSeq
        val stageCompleted = buildInterleavedTimelineItems(
            timeline = SessionTimeline(
                sessionId = sid,
                messages = listOf(
                    userMsg,
                    TimelineMessage(
                        id = "a42",
                        seq = 12L,
                        lastSeq = 19L,
                        turnId = tid,
                        role = ProtocolConstants.ROLE_ASSISTANT,
                        content = "Root cause identified and fixed.",
                        streaming = false,
                    ),
                ),
                thoughts = listOf(thought.copy(completed = true)),
                toolCalls = listOf(tool.copy(status = "done")),
                turns = mapOf(
                    tid to TurnSummary(
                        turnId = tid,
                        completed = true,
                        durationMs = 2_400L,
                        usage = TokenUsage(inputTokens = 4_000L, outputTokens = 120L),
                    ),
                ),
            ),
            sessionHarness = ProtocolConstants.HARNESS_OMP,
            isSessionRunning = false,
        ).filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>().single()
        assertFalse(stageCompleted.isStreaming)
        assertEquals(expectedCanonicalKey, stageCompleted.key)

        // 6. Multi-segment turn assigns canonical key to segment 0 and "-seg-1" to segment 1
        val multiSegBlocks = buildInterleavedTimelineItems(
            timeline = SessionTimeline(
                sessionId = sid,
                messages = listOf(
                    userMsg,
                    TimelineMessage(id = "a42-s0", seq = 4L, turnId = tid, role = ProtocolConstants.ROLE_ASSISTANT, content = "Segment 0"),
                    TimelineMessage(id = "a42-s1", seq = 8L, turnId = tid, role = ProtocolConstants.ROLE_ASSISTANT, content = "Segment 1"),
                ),
            ),
            sessionHarness = ProtocolConstants.HARNESS_OMP,
            isSessionRunning = false,
        ).filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>()
        assertEquals(
            listOf(expectedCanonicalKey, "$expectedCanonicalKey-seg-1"),
            multiSegBlocks.map { it.key },
        )

        // 7. Blank turnId omits mutable msg.seq when msg.id is non-blank
        val blankTurnBeforeSeq = buildInterleavedTimelineItems(
            timeline = SessionTimeline(
                sessionId = sid,
                messages = listOf(
                    TimelineMessage(id = "legacy-a1", seq = 1L, turnId = "", role = ProtocolConstants.ROLE_ASSISTANT, content = "Hi"),
                ),
            ),
            sessionHarness = ProtocolConstants.HARNESS_OMP,
        ).filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>().single()
        val blankTurnAfterSeq = buildInterleavedTimelineItems(
            timeline = SessionTimeline(
                sessionId = sid,
                messages = listOf(
                    TimelineMessage(id = "legacy-a1", seq = 99L, turnId = "", role = ProtocolConstants.ROLE_ASSISTANT, content = "Hi there"),
                ),
            ),
            sessionHarness = ProtocolConstants.HARNESS_OMP,
        ).filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>().single()
        assertEquals("a-legacy-a1", blankTurnBeforeSeq.key)
        assertEquals(blankTurnBeforeSeq.key, blankTurnAfterSeq.key)
    }
}
