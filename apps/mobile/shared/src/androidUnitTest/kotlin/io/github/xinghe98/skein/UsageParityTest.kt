package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.core.mobile.Bridge
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.TokenUsage
import io.github.xinghe98.skein.protocol.TurnCompletedPayload
import io.github.xinghe98.skein.protocol.UsageSummaryParams
import io.github.xinghe98.skein.protocol.UsageSummaryResult
import io.github.xinghe98.skein.protocol.UsageTotals
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.DetailRoute
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.MainTab
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.state.toUiActions
import io.github.xinghe98.skein.ui.components.SkeinBrandId
import io.github.xinghe98.skein.ui.screens.formatCompactTokens
import io.github.xinghe98.skein.ui.screens.formatCostUsd
import io.github.xinghe98.skein.ui.screens.formatModelRatePerMtok
import io.github.xinghe98.skein.ui.screens.resolveUsageBrand
import io.github.xinghe98.skein.ui.screens.usageContentTargetAlpha
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.encodeToString
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class UsageParityTest {

    @Test
    fun `usage summary DTOs deserialize Go wire format accurately`() {
        assertEquals("usage.summary", ProtocolConstants.METHOD_USAGE_SUMMARY)
        assertEquals("online", ProtocolConstants.USAGE_PRICING_SOURCE_ONLINE)
        assertEquals("cache", ProtocolConstants.USAGE_PRICING_SOURCE_CACHE)
        assertEquals("builtin", ProtocolConstants.USAGE_PRICING_SOURCE_BUILTIN)

        val wireJson = """
            {
              "host_id": "host-devbox",
              "range": "30d",
              "from": "2026-11-12T00:00:00Z",
              "to": "2026-12-12T10:00:00Z",
              "totals": {
                "turns": 15,
                "sessions": 4,
                "input_tokens": 14000,
                "output_tokens": 3000,
                "reasoning_tokens": 700,
                "cached_tokens": 10000,
                "cache_write_tokens": 500,
                "total_tokens": 20000,
                "cost_usd": 2.0,
                "reported_cost_usd": 0.6,
                "estimated_cost_usd": 1.4,
                "unpriced_turns": 2,
                "cache_hit_rate": 0.5
              },
              "by_model": [
                {
                  "model": "claude-sonnet-4.5",
                  "display_name": "Claude Sonnet 4.5",
                  "provider": "anthropic",
                  "brand": "anthropic",
                  "harness": "omp",
                  "turns": 9,
                  "sessions": 2,
                  "input_tokens": 6000,
                  "output_tokens": 1800,
                  "reasoning_tokens": 400,
                  "cached_tokens": 6000,
                  "cache_write_tokens": 500,
                  "total_tokens": 12000,
                  "cost_usd": 1.25,
                  "cost_source": "reported",
                  "input_price_per_mtok": 3.0,
                  "output_price_per_mtok": 15.0,
                  "cache_read_price_per_mtok": 0.3,
                  "cache_write_price_per_mtok": 3.75,
                  "pricing_source": "online",
                  "token_share": 0.6,
                  "cost_share": 0.625,
                  "last_used_at": "2026-12-12T09:50:00Z"
                }
              ],
              "by_harness": [
                {
                  "harness": "omp",
                  "brand": "omp",
                  "turns": 9,
                  "sessions": 2,
                  "total_tokens": 12000,
                  "cost_usd": 1.25,
                  "token_share": 0.6,
                  "cost_share": 0.625
                }
              ],
              "by_project": [
                {
                  "project_id": "proj-skein",
                  "project_name": "skein",
                  "turns": 15,
                  "sessions": 4,
                  "total_tokens": 20000,
                  "cost_usd": 2.0,
                  "token_share": 1.0
                }
              ],
              "daily": [
                {
                  "date": "2026-12-11",
                  "turns": 6,
                  "input_tokens": 5000,
                  "output_tokens": 1200,
                  "cached_tokens": 4000,
                  "total_tokens": 8000,
                  "cost_usd": 0.75
                },
                {
                  "date": "2026-12-12",
                  "turns": 9,
                  "input_tokens": 9000,
                  "output_tokens": 1800,
                  "cached_tokens": 6000,
                  "total_tokens": 12000,
                  "cost_usd": 1.25
                }
              ],
              "recent_sessions": [
                {
                  "session_id": "sess-ssh-pinning",
                  "host_id": "host-devbox",
                  "title": "SSH keepalive & Ed25519 pinning",
                  "project_id": "proj-skein",
                  "project_name": "skein",
                  "harness": "omp",
                  "model": "claude-sonnet-4.5",
                  "brand": "anthropic",
                  "turns": 9,
                  "total_tokens": 12000,
                  "cost_usd": 1.25,
                  "cost_source": "reported",
                  "last_used_at": "2026-12-12T09:50:00Z"
                }
              ],
              "pricing_source": "online",
              "pricing_synced_at": "2026-12-12T09:55:00Z",
              "generated_at": "2026-12-12T10:00:00Z"
            }
        """.trimIndent()

        val decoded = ProtocolJson.decodeFromString<UsageSummaryResult>(wireJson)
        assertEquals("host-devbox", decoded.hostId)
        assertEquals("30d", decoded.range)
        assertEquals("2026-11-12T00:00:00Z", decoded.from)
        assertEquals(15L, decoded.totals.turns)
        assertEquals(4L, decoded.totals.sessions)
        assertEquals(500L, decoded.totals.cacheWriteTokens)
        assertEquals(20_000L, decoded.totals.totalTokens)
        assertEquals(2.0, decoded.totals.costUsd, 1e-9)
        assertEquals(0.6, decoded.totals.reportedCostUsd, 1e-9)
        assertEquals(1.4, decoded.totals.estimatedCostUsd, 1e-9)
        assertEquals(2L, decoded.totals.unpricedTurns)
        assertEquals(0.5, decoded.totals.cacheHitRate, 1e-9)

        assertEquals(1, decoded.byModel.size)
        assertEquals("claude-sonnet-4.5", decoded.byModel[0].model)
        assertEquals("Claude Sonnet 4.5", decoded.byModel[0].displayName)
        assertEquals("reported", decoded.byModel[0].costSource)
        assertEquals(3.0, decoded.byModel[0].inputPricePerMtok, 1e-9)
        assertEquals(15.0, decoded.byModel[0].outputPricePerMtok, 1e-9)
        assertEquals(0.3, decoded.byModel[0].cacheReadPricePerMtok, 1e-9)
        assertEquals(3.75, decoded.byModel[0].cacheWritePricePerMtok, 1e-9)
        assertEquals("online", decoded.byModel[0].pricingSource)
        assertEquals("online", decoded.pricingSource)
        assertEquals("2026-12-12T09:55:00Z", decoded.pricingSyncedAt)
        assertEquals(1, decoded.byHarness.size)
        assertEquals("omp", decoded.byHarness[0].harness)
        assertEquals(1, decoded.byProject.size)
        assertEquals("skein", decoded.byProject[0].projectName)
        assertEquals(2, decoded.daily.size)
        assertEquals("2026-12-11", decoded.daily[0].date)
        assertEquals("2026-12-12", decoded.daily[1].date)
        assertEquals(1, decoded.recentSessions.size)
        assertEquals("sess-ssh-pinning", decoded.recentSessions[0].sessionId)

        // Extended TokenUsage & TurnCompletedPayload wire compatibility
        val turnJson = """
            {
              "turn_id": "t-42",
              "stop_reason": "end_turn",
              "duration_ms": 1820,
              "harness": "omp",
              "model": "claude-sonnet-4.5",
              "usage": {
                "input_tokens": 1200,
                "output_tokens": 340,
                "reasoning_tokens": 100,
                "cached_tokens": 4000,
                "cache_write_tokens": 250,
                "cost_usd": 0.0185,
                "cost_source": "reported"
              }
            }
        """.trimIndent()
        val turn = ProtocolJson.decodeFromString<TurnCompletedPayload>(turnJson)
        assertEquals("t-42", turn.turnId)
        assertEquals("omp", turn.harness)
        assertEquals("claude-sonnet-4.5", turn.model)
        assertEquals(
            TokenUsage(
                inputTokens = 1200L,
                outputTokens = 340L,
                reasoningTokens = 100L,
                cachedTokens = 4000L,
                cacheWriteTokens = 250L,
                costUsd = 0.0185,
                costSource = "reported",
            ),
            turn.usage,
        )

        // Params wire keys
        assertFalse(UsageSummaryParams().refreshPricing)
        val encodedParams = ProtocolJson.encodeToString(
            UsageSummaryParams(
                range = "7d",
                harness = "codex",
                projectId = "proj-skein",
                tzOffsetMinutes = 480,
                refreshPricing = true,
            ),
        )
        assertTrue(encodedParams.contains("\"range\":\"7d\""))
        assertTrue(encodedParams.contains("\"harness\":\"codex\""))
        assertTrue(encodedParams.contains("\"project_id\":\"proj-skein\""))
        assertTrue(encodedParams.contains("\"tz_offset_minutes\":480"))
        assertTrue(encodedParams.contains("\"refresh_pricing\":true"))
    }

    @Test
    fun `demo preview bridge client returns consistent usage summaries across ranges harnesses and hosts`() =
        runTest(UnconfinedTestDispatcher()) {
            val demo = DemoPreviewBridgeClient()

            val today = demo.getUsageSummary("", UsageSummaryParams(range = ProtocolConstants.USAGE_RANGE_TODAY)).getOrThrow()
            val d7 = demo.getUsageSummary("", UsageSummaryParams(range = ProtocolConstants.USAGE_RANGE_7D)).getOrThrow()
            val d30 = demo.getUsageSummary("", UsageSummaryParams(range = ProtocolConstants.USAGE_RANGE_30D)).getOrThrow()
            val all = demo.getUsageSummary("", UsageSummaryParams(range = ProtocolConstants.USAGE_RANGE_ALL)).getOrThrow()

            assertTrue("today turns must be positive", today.totals.turns > 0L)
            assertTrue("7d turns (${d7.totals.turns}) > today (${today.totals.turns})", d7.totals.turns > today.totals.turns)
            assertTrue("30d turns (${d30.totals.turns}) > 7d (${d7.totals.turns})", d30.totals.turns > d7.totals.turns)
            assertTrue("all turns (${all.totals.turns}) > 30d (${d30.totals.turns})", all.totals.turns > d30.totals.turns)

            assertTrue("30d should include reported and estimated spend", d30.totals.reportedCostUsd > 0.0 && d30.totals.estimatedCostUsd > 0.0)
            assertTrue("30d should include multiple models", d30.byModel.size >= 3)
            assertEquals(ProtocolConstants.USAGE_PRICING_SOURCE_ONLINE, d30.pricingSource)
            assertNotNull(d30.pricingSyncedAt)
            assertTrue(
                "30d demo models should include per-1M pricing metadata",
                d30.byModel.all {
                    it.inputPricePerMtok > 0.0 &&
                        it.outputPricePerMtok > 0.0 &&
                        it.pricingSource == ProtocolConstants.USAGE_PRICING_SOURCE_ONLINE
                },
            )
            assertTrue("30d should include daily points", d30.daily.isNotEmpty())
            val demoSessionIds = demo.state.value.snapshot.sessions.keys
            assertTrue(
                "30d recent sessions should match live demo session IDs for click-through navigation",
                d30.recentSessions.any { it.sessionId in demoSessionIds },
            )

            // Harness filter narrows strictly to matching harness (Codex & Droid)
            val codexOnly = demo.getUsageSummary(
                "",
                UsageSummaryParams(range = ProtocolConstants.USAGE_RANGE_30D, harness = ProtocolConstants.HARNESS_CODEX),
            ).getOrThrow()
            assertTrue(codexOnly.totals.turns > 0L)
            assertTrue(codexOnly.byModel.all { it.harness == ProtocolConstants.HARNESS_CODEX })
            assertTrue(codexOnly.byHarness.all { it.harness == ProtocolConstants.HARNESS_CODEX })
            assertTrue(codexOnly.recentSessions.all { it.harness == ProtocolConstants.HARNESS_CODEX })

            val droidOnly = demo.getUsageSummary(
                "",
                UsageSummaryParams(range = ProtocolConstants.USAGE_RANGE_30D, harness = ProtocolConstants.HARNESS_DROID),
            ).getOrThrow()
            assertTrue("droid demo usage turns must be positive", droidOnly.totals.turns > 0L)
            assertTrue(droidOnly.byModel.all { it.harness == ProtocolConstants.HARNESS_DROID })
            assertTrue(droidOnly.byHarness.all { it.harness == ProtocolConstants.HARNESS_DROID })
            assertTrue(droidOnly.recentSessions.all { it.harness == ProtocolConstants.HARNESS_DROID })

            // Host filter narrows strictly to matching host
            val devboxOnly = demo.getUsageSummary(
                "host-devbox",
                UsageSummaryParams(range = ProtocolConstants.USAGE_RANGE_30D),
            ).getOrThrow()
            assertEquals("host-devbox", devboxOnly.hostId)
            assertTrue(devboxOnly.totals.turns in 1L until d30.totals.turns)
            assertTrue(devboxOnly.recentSessions.all { it.hostId == "host-devbox" })

            // Unmatched harness produces clean empty summary
            val none = demo.getUsageSummary(
                "",
                UsageSummaryParams(range = ProtocolConstants.USAGE_RANGE_30D, harness = "nonexistent"),
            ).getOrThrow()
            assertEquals(0L, none.totals.turns)
            assertTrue(none.byModel.isEmpty())

            demo.close()
        }

    @Test
    fun `compiled gomobile Bridge exposes getUsageSummaryJSON`() {
        val method = Bridge::class.java.methods.firstOrNull { m ->
            m.name == "getUsageSummaryJSON" &&
                m.parameterTypes.map { it.name } == listOf("java.lang.String", "java.lang.String")
        }
        assertNotNull("Bridge must expose getUsageSummaryJSON(String, String)", method)
        assertEquals("java.lang.String", method!!.returnType.name)
    }

    @Test
    fun `formatCompactTokens matches Go FormatCompactTokens 1 to 1 across all edge cases`() {
        val vectors = listOf(
            -500L to "0",
            -1L to "0",
            0L to "0",
            42L to "42",
            842L to "842",
            999L to "999",
            1_000L to "1K",
            1_200L to "1.2K",
            1_500L to "1.5K",
            12_500L to "12.5K",
            48_500L to "48.5K",
            99_900L to "99.9K",
            99_950L to "100K",
            100_000L to "100K",
            999_000L to "999K",
            999_500L to "1M",
            1_000_000L to "1M",
            1_250_000L to "1.25M",
            14_200_000L to "14.2M",
            14_000_000L to "14M",
            100_000_000L to "100M",
            999_500_000L to "1B",
            1_000_000_000L to "1B",
            1_120_000_000L to "1.12B",
            12_500_000_000L to "12.5B",
            120_000_000_000L to "120B",
        )
        vectors.forEach { (input, expected) ->
            assertEquals("formatCompactTokens($input)", expected, formatCompactTokens(input))
            assertEquals("formatCompactTokens($input, en-US)", expected, formatCompactTokens(input, "en-US"))
        }
    }

    @Test
    fun `formatCompactTokens zh-CN matches Go FormatCompactTokensForLocale wan and yi 1 to 1 across all edge cases`() {
        val vectors = listOf(
            -500L to "0",
            -1L to "0",
            0L to "0",
            42L to "42",
            842L to "842",
            999L to "999",
            1_200L to "1200",
            9_999L to "9999",
            10_000L to "1万",
            12_500L to "1.25万",
            48_500L to "4.85万",
            99_900L to "9.99万",
            99_950L to "10万",
            100_000L to "10万",
            125_000L to "12.5万",
            999_000L to "99.9万",
            999_500L to "100万",
            1_000_000L to "100万",
            1_250_000L to "125万",
            14_200_000L to "1420万",
            99_990_000L to "9999万",
            99_995_000L to "1亿",
            100_000_000L to "1亿",
            125_000_000L to "1.25亿",
            999_500_000L to "10亿",
            1_000_000_000L to "10亿",
            1_120_000_000L to "11.2亿",
            12_500_000_000L to "125亿",
            120_000_000_000L to "1200亿",
        )
        vectors.forEach { (input, expected) ->
            assertEquals("formatCompactTokens($input, zh-CN)", expected, formatCompactTokens(input, "zh-CN"))
        }
        assertEquals("$3/$15 /百万", formatModelRatePerMtok(3.0, 15.0, "zh-CN"))
        assertEquals("$1.75/$14 /1M", formatModelRatePerMtok(1.75, 14.0, "en-US"))
    }

    @Test
    fun `formatCostUsd matches Go FormatCostUSD 1 to 1 across all edge cases`() {
        val vectors = listOf(
            Triple(0.0, ProtocolConstants.USAGE_COST_SOURCE_UNKNOWN, "—"),
            Triple(-1.5, ProtocolConstants.USAGE_COST_SOURCE_UNKNOWN, "—"),
            Triple(Double.NaN, ProtocolConstants.USAGE_COST_SOURCE_UNKNOWN, "—"),
            Triple(0.0, ProtocolConstants.USAGE_COST_SOURCE_ESTIMATED, "$0.00"),
            Triple(0.0, ProtocolConstants.USAGE_COST_SOURCE_REPORTED, "$0.00"),
            Triple(0.0, "", "$0.00"),
            Triple(-0.25, "", "$0.00"),
            Triple(Double.POSITIVE_INFINITY, "", "$0.00"),
            Triple(0.0001, ProtocolConstants.USAGE_COST_SOURCE_ESTIMATED, "$0.0001"),
            Triple(0.0042, ProtocolConstants.USAGE_COST_SOURCE_REPORTED, "$0.0042"),
            Triple(0.01, ProtocolConstants.USAGE_COST_SOURCE_REPORTED, "$0.01"),
            Triple(12.48, ProtocolConstants.USAGE_COST_SOURCE_MIXED, "$12.48"),
            Triple(999.99, ProtocolConstants.USAGE_COST_SOURCE_REPORTED, "$999.99"),
            Triple(999.999, ProtocolConstants.USAGE_COST_SOURCE_REPORTED, "$1,000.00"),
            Triple(1000.0, ProtocolConstants.USAGE_COST_SOURCE_REPORTED, "$1,000.00"),
            Triple(1234.56, ProtocolConstants.USAGE_COST_SOURCE_REPORTED, "$1,234.56"),
            Triple(1234567.89, ProtocolConstants.USAGE_COST_SOURCE_REPORTED, "$1,234,567.89"),
        )
        vectors.forEach { (usd, source, expected) ->
            assertEquals("formatCostUsd($usd, $source)", expected, formatCostUsd(usd, source))
        }
    }

    @Test
    fun `formatModelRatePerMtok matches Go FormatModelRatePerMTok 1 to 1 across all edge cases`() {
        val vectors = listOf(
            Triple(0.0, 0.0, ""),
            Triple(-1.0, 0.0, ""),
            Triple(Double.NaN, Double.POSITIVE_INFINITY, ""),
            Triple(3.0, 15.0, "$3/$15 /1M"),
            Triple(1.75, 14.0, "$1.75/$14 /1M"),
            Triple(0.20, 1.25, "$0.2/$1.25 /1M"),
            Triple(0.05, 0.40, "$0.05/$0.4 /1M"),
            Triple(0.003, 0.012, "$0.003/$0.01 /1M"),
            Triple(0.003, 0.009, "$0.003/$0.009 /1M"),
        )
        vectors.forEach { (inRate, outRate, expected) ->
            assertEquals("formatModelRatePerMtok($inRate, $outRate)", expected, formatModelRatePerMtok(inRate, outRate))
        }
    }

    @Test
    fun `onRefreshUsage forces pricing refresh while filter switches keep refreshPricing false`() =
        runTest(UnconfinedTestDispatcher()) {
            val dispatcher = UnconfinedTestDispatcher(testScheduler)
            val recordedParams = mutableListOf<UsageSummaryParams>()
            val recordingClient = object : SkeinMobileClient {
                private val _state = MutableStateFlow(ClientBridgeState())
                override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()
                private val _tokens = MutableSharedFlow<IssuedTokenEvent>()
                override val issuedTokens: Flow<IssuedTokenEvent> = _tokens.asSharedFlow()
                private val _alerts = MutableSharedFlow<SecurityAlertEvent>()
                override val securityAlerts: Flow<SecurityAlertEvent> = _alerts.asSharedFlow()
                override suspend fun restoreHosts(records: List<StoredHostRecord>) = Unit
                override suspend fun registerAndConnectPairing(bundleJson: String) = Result.failure<HostInfo>(UnsupportedOperationException())
                override suspend fun connectHost(hostId: String) = Result.success(Unit)
                override suspend fun disconnectHost(hostId: String) = Result.success(Unit)
                override suspend fun removeHost(hostId: String) = Result.success(Unit)
                override suspend fun refreshSnapshot() = Result.success(Unit)
                override suspend fun fetchSessionDigest(hostId: String, sessionId: String) = Result.failure<SessionDigest>(UnsupportedOperationException())
                override suspend fun startTurn(hostId: String, sessionId: String, prompt: String, clientMsgId: String) = Result.success("")
                override suspend fun steerTurn(hostId: String, sessionId: String, turnId: String, instruction: String, clientMsgId: String) = Result.success("")
                override suspend fun retryOptimistic(clientMsgId: String) = Result.success(Unit)
                override suspend fun dismissOptimistic(clientMsgId: String) = false
                override suspend fun cancelTurn(hostId: String, sessionId: String, turnId: String) = Result.success(Unit)
                override suspend fun respondApproval(hostId: String, sessionId: String, approvalId: String, decision: String, note: String) = Result.success(Unit)
                override fun setLocale(localeTag: String) = Unit
                override fun parsePairingPreview(rawJson: String) = Result.failure<PairingBundle>(UnsupportedOperationException())
                override fun close() = Unit
                override suspend fun getUsageSummary(hostId: String, params: UsageSummaryParams): Result<UsageSummaryResult> {
                    recordedParams += params
                    return Result.success(
                        UsageSummaryResult(
                            hostId = hostId,
                            range = params.range,
                            totals = UsageTotals(turns = 1L, totalTokens = 1_000L),
                            pricingSource = ProtocolConstants.USAGE_PRICING_SOURCE_ONLINE,
                        ),
                    )
                }
            }

            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(demoMode = false),
                liveClientFactory = { recordingClient },
                scope = CoroutineScope(SupervisorJob() + dispatcher),
            )
            val actions = vm.toUiActions()

            actions.onOpenUsage()
            actions.onSelectUsageRange(ProtocolConstants.USAGE_RANGE_7D)
            actions.onRefreshUsage()

            assertEquals(3, recordedParams.size)
            assertFalse("openUsage should not force pricing refresh", recordedParams[0].refreshPricing)
            assertEquals(ProtocolConstants.USAGE_RANGE_7D, recordedParams[1].range)
            assertFalse("onSelectUsageRange should send refreshPricing=false", recordedParams[1].refreshPricing)
            assertEquals(ProtocolConstants.USAGE_RANGE_7D, recordedParams[2].range)
            assertTrue("onRefreshUsage should send refreshPricing=true", recordedParams[2].refreshPricing)

            vm.close()
        }

    @Test
    fun `view model opens usage screen switches filters and ignores stale concurrent responses`() =
        runTest(UnconfinedTestDispatcher()) {
            val dispatcher = UnconfinedTestDispatcher(testScheduler)
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(demoMode = true),
                scope = CoroutineScope(SupervisorJob() + dispatcher),
            )
            val actions = vm.toUiActions()

            // openUsage selects MainTab.USAGE with no detailRoute and loads demo summary
            actions.onOpenUsage()
            assertEquals(MainTab.USAGE, vm.uiState.value.currentTab)
            assertNull(vm.uiState.value.detailRoute)
            assertFalse(vm.uiState.value.usageLoading)
            assertNull(vm.uiState.value.usageError)
            val initial30d = vm.uiState.value.usageSummary
            assertNotNull(initial30d)
            assertEquals("30d", initial30d!!.range)

            // Switch range to 7d
            actions.onSelectUsageRange(ProtocolConstants.USAGE_RANGE_7D)
            assertEquals("7d", vm.uiState.value.usageRange)
            assertEquals("7d", vm.uiState.value.usageSummary?.range)
            assertTrue(vm.uiState.value.usageSummary!!.totals.turns < initial30d.totals.turns)

            // Switch harness filter to codex
            actions.onSelectUsageHarness(ProtocolConstants.HARNESS_CODEX)
            assertEquals(ProtocolConstants.HARNESS_CODEX, vm.uiState.value.usageHarnessFilter)
            assertTrue(vm.uiState.value.usageSummary!!.byModel.all { it.harness == ProtocolConstants.HARNESS_CODEX })

            // Switch host filter and chart metric
            actions.onSelectUsageHost("host-devbox")
            assertEquals("host-devbox", vm.uiState.value.usageHostFilter)
            assertEquals("host-devbox", vm.uiState.value.usageSummary?.hostId)

            actions.onSelectUsageChartMetric("cost")
            assertEquals("cost", vm.uiState.value.usageChartMetric)
            actions.onSelectUsageChartMetric("tokens")
            assertEquals("tokens", vm.uiState.value.usageChartMetric)

            // Switch away and reopen via deep link
            actions.onSelectTab(MainTab.SESSIONS)
            assertEquals(MainTab.SESSIONS, vm.uiState.value.currentTab)
            assertNull(vm.uiState.value.detailRoute)
            vm.handleDeepLink("skein://usage")
            assertEquals(MainTab.USAGE, vm.uiState.value.currentTab)
            assertNull(vm.uiState.value.detailRoute)

            vm.close()

            // Verify stale response guard using controllable async client
            val firstDeferred = CompletableDeferred<Result<UsageSummaryResult>>()
            val secondDeferred = CompletableDeferred<Result<UsageSummaryResult>>()
            var callCount = 0
            val racingClient = object : SkeinMobileClient {
                private val _state = MutableStateFlow(ClientBridgeState())
                override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()
                private val _tokens = MutableSharedFlow<IssuedTokenEvent>()
                override val issuedTokens: Flow<IssuedTokenEvent> = _tokens.asSharedFlow()
                private val _alerts = MutableSharedFlow<SecurityAlertEvent>()
                override val securityAlerts: Flow<SecurityAlertEvent> = _alerts.asSharedFlow()
                override suspend fun restoreHosts(records: List<StoredHostRecord>) = Unit
                override suspend fun registerAndConnectPairing(bundleJson: String) = Result.failure<HostInfo>(UnsupportedOperationException())
                override suspend fun connectHost(hostId: String) = Result.success(Unit)
                override suspend fun disconnectHost(hostId: String) = Result.success(Unit)
                override suspend fun removeHost(hostId: String) = Result.success(Unit)
                override suspend fun refreshSnapshot() = Result.success(Unit)
                override suspend fun fetchSessionDigest(hostId: String, sessionId: String) = Result.failure<SessionDigest>(UnsupportedOperationException())
                override suspend fun startTurn(hostId: String, sessionId: String, prompt: String, clientMsgId: String) = Result.success("")
                override suspend fun steerTurn(hostId: String, sessionId: String, turnId: String, instruction: String, clientMsgId: String) = Result.success("")
                override suspend fun retryOptimistic(clientMsgId: String) = Result.success(Unit)
                override suspend fun dismissOptimistic(clientMsgId: String) = false
                override suspend fun cancelTurn(hostId: String, sessionId: String, turnId: String) = Result.success(Unit)
                override suspend fun respondApproval(hostId: String, sessionId: String, approvalId: String, decision: String, note: String) = Result.success(Unit)
                override fun setLocale(localeTag: String) = Unit
                override fun parsePairingPreview(rawJson: String) = Result.failure<PairingBundle>(UnsupportedOperationException())
                override fun close() = Unit
                override suspend fun getUsageSummary(hostId: String, params: UsageSummaryParams): Result<UsageSummaryResult> {
                    callCount += 1
                    return if (callCount == 1) firstDeferred.await() else secondDeferred.await()
                }
            }

            val raceVm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(demoMode = false),
                liveClientFactory = { racingClient },
                scope = CoroutineScope(SupervisorJob() + dispatcher),
            )
            raceVm.openUsage()
            assertTrue(raceVm.uiState.value.usageLoading)

            raceVm.selectUsageRange(ProtocolConstants.USAGE_RANGE_TODAY)
            // Complete the newer request first
            secondDeferred.complete(
                Result.success(
                    UsageSummaryResult(
                        range = ProtocolConstants.USAGE_RANGE_TODAY,
                        totals = UsageTotals(turns = 3L, totalTokens = 3_000L),
                    ),
                ),
            )
            assertFalse(raceVm.uiState.value.usageLoading)
            assertEquals("today", raceVm.uiState.value.usageSummary?.range)
            assertEquals(3L, raceVm.uiState.value.usageSummary?.totals?.turns)

            // Late completion of older request must be ignored
            firstDeferred.complete(
                Result.success(
                    UsageSummaryResult(
                        range = ProtocolConstants.USAGE_RANGE_30D,
                        totals = UsageTotals(turns = 99L, totalTokens = 999_000L),
                    ),
                ),
            )
            assertEquals("today", raceVm.uiState.value.usageSummary?.range)
            assertEquals(3L, raceVm.uiState.value.usageSummary?.totals?.turns)

            raceVm.close()
        }

    @Test
    fun `all 45 usage i18n keys resolve in both en-US and zh-CN`() {
        val keys = listOf(
            SkeinStr.usage_title,
            SkeinStr.usage_subtitle,
            SkeinStr.usage_settings_row_title,
            SkeinStr.usage_settings_row_subtitle,
            SkeinStr.usage_action_open_cd,
            SkeinStr.usage_action_refresh,
            SkeinStr.usage_range_today,
            SkeinStr.usage_range_7d,
            SkeinStr.usage_range_30d,
            SkeinStr.usage_range_all,
            SkeinStr.usage_filter_all_harnesses,
            SkeinStr.usage_filter_all_hosts,
            SkeinStr.usage_kpi_cost_label,
            SkeinStr.usage_kpi_tokens_label,
            SkeinStr.usage_kpi_turns_label,
            SkeinStr.usage_kpi_turns_value,
            SkeinStr.usage_kpi_sessions_models,
            SkeinStr.usage_kpi_cost_reported_est,
            SkeinStr.usage_kpi_cost_reported_only,
            SkeinStr.usage_kpi_cost_estimated_only,
            SkeinStr.usage_kpi_cost_unpriced,
            SkeinStr.usage_kpi_tokens_breakdown,
            SkeinStr.usage_kpi_cache_rate,
            SkeinStr.usage_chart_title,
            SkeinStr.usage_chart_metric_tokens,
            SkeinStr.usage_chart_metric_cost,
            SkeinStr.usage_chart_peak_label,
            SkeinStr.usage_section_models,
            SkeinStr.usage_section_harnesses,
            SkeinStr.usage_section_projects,
            SkeinStr.usage_section_sessions,
            SkeinStr.usage_model_unknown,
            SkeinStr.usage_project_unknown,
            SkeinStr.usage_model_meta,
            SkeinStr.usage_model_cache_meta,
            SkeinStr.usage_cost_badge_est,
            SkeinStr.usage_cost_badge_mixed,
            SkeinStr.usage_cost_badge_unpriced,
            SkeinStr.usage_harness_meta,
            SkeinStr.usage_session_meta,
            SkeinStr.usage_empty_title,
            SkeinStr.usage_empty_body,
            SkeinStr.usage_loading,
            SkeinStr.usage_error_prefix,
            SkeinStr.usage_footnote,
        )
        assertEquals(45, keys.size)
        keys.forEach { key ->
            val en = SkeinStringCatalog.raw("en-US", key)
            val zh = SkeinStringCatalog.raw("zh-CN", key)
            assertTrue("Missing en-US value for $key", en.isNotBlank() && en != key)
            assertTrue("Missing zh-CN value for $key", zh.isNotBlank() && zh != key)
        }
    }

    @Test
    fun `usage content alpha dims only stale-while-revalidate refreshes`() {
        // Idle with and without data: fully opaque.
        assertEquals(1f, usageContentTargetAlpha(loading = false, hasSummary = false), 0f)
        assertEquals(1f, usageContentTargetAlpha(loading = false, hasSummary = true), 0f)
        // Cold initial load has no prior data to dim.
        assertEquals(1f, usageContentTargetAlpha(loading = true, hasSummary = false), 0f)
        // Only a refresh above already-shown data dims, in place.
        assertEquals(0.58f, usageContentTargetAlpha(loading = true, hasSummary = true), 0f)
    }

    @Test
    fun `resolveUsageBrand recognizes droid and factory brand identifiers`() {
        assertEquals(SkeinBrandId.DROID, resolveUsageBrand(brand = "droid"))
        assertEquals(SkeinBrandId.DROID, resolveUsageBrand(brand = "factory"))
        assertEquals(SkeinBrandId.DROID, resolveUsageBrand(brand = "", model = "custom-local", harness = ProtocolConstants.HARNESS_DROID))
        assertEquals(SkeinBrandId.ANTHROPIC, resolveUsageBrand(brand = "", model = "claude-opus-4-6", harness = ProtocolConstants.HARNESS_DROID))
    }

    @Test
    fun `usage refresh lock scopes strictly to failed host while keeping connecting and live hosts active`() {
        val reconnHost = HostState(
            host = HostInfo(id = "host-reconn", name = "reconn", mode = ProtocolConstants.TRANSPORT_WSS, connected = false),
            activeMode = ProtocolConstants.TRANSPORT_WSS,
            phase = ProtocolConstants.PHASE_CONNECTING_WSS,
        )
        val failedHost = HostState(
            host = HostInfo(id = "host-failed", name = "failed", mode = ProtocolConstants.TRANSPORT_WSS, connected = false),
            activeMode = ProtocolConstants.TRANSPORT_WSS,
            phase = ProtocolConstants.PHASE_DISCONNECTED,
        )
        val liveHost = HostState(
            host = HostInfo(id = "host-live", name = "live", mode = ProtocolConstants.TRANSPORT_WSS, connected = true),
            activeMode = ProtocolConstants.TRANSPORT_WSS,
            phase = ProtocolConstants.PHASE_LIVE,
        )

        // While actively connecting/retrying, visual refresh lock stays false while silent polling pauses.
        val singleReconn = SkeinUiState(hosts = listOf(reconnHost), usageHostFilter = "")
        assertFalse(singleReconn.isUsageRefreshLocked)
        assertTrue(singleReconn.isUsageSilentTickPaused)

        // Once retries are exhausted, refresh lock scopes strictly to failed host(s).
        val singleFailed = SkeinUiState(
            hosts = listOf(failedHost),
            connectionFailedHostIds = setOf(failedHost.host.id),
            usageHostFilter = "",
        )
        assertTrue(singleFailed.isUsageRefreshLocked)

        val multiPartialAll = SkeinUiState(
            hosts = listOf(failedHost, liveHost),
            connectionFailedHostIds = setOf(failedHost.host.id),
            usageHostFilter = "",
        )
        assertFalse(multiPartialAll.isUsageRefreshLocked)
        assertTrue(multiPartialAll.isHostConnectionLocked("host-failed"))
        assertFalse(multiPartialAll.isHostConnectionLocked("host-live"))

        val multiSelectedFailed = multiPartialAll.copy(usageHostFilter = "host-failed")
        assertTrue(multiSelectedFailed.isUsageRefreshLocked)

        val multiSelectedLive = multiPartialAll.copy(usageHostFilter = "host-live")
        assertFalse(multiSelectedLive.isUsageRefreshLocked)
    }

    private class ControllableUsageClient(
        initialState: ClientBridgeState = ClientBridgeState(),
    ) : SkeinMobileClient {
        private val _state = MutableStateFlow(initialState)
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()
        private val _tokens = MutableSharedFlow<IssuedTokenEvent>()
        override val issuedTokens: Flow<IssuedTokenEvent> = _tokens.asSharedFlow()
        private val _alerts = MutableSharedFlow<SecurityAlertEvent>()
        override val securityAlerts: Flow<SecurityAlertEvent> = _alerts.asSharedFlow()

        val recordedCalls = mutableListOf<Pair<String, UsageSummaryParams>>()
        var handler: suspend (String, UsageSummaryParams, Int) -> Result<UsageSummaryResult> = { hostId, params, callIndex ->
            Result.success(
                UsageSummaryResult(
                    hostId = hostId,
                    range = params.range,
                    totals = UsageTotals(
                        turns = callIndex.toLong(),
                        totalTokens = callIndex.toLong() * 1_000L,
                    ),
                    pricingSource = ProtocolConstants.USAGE_PRICING_SOURCE_ONLINE,
                ),
            )
        }

        fun updateState(block: (ClientBridgeState) -> ClientBridgeState) {
            _state.update(block)
        }

        override suspend fun restoreHosts(records: List<StoredHostRecord>) = Unit
        override suspend fun registerAndConnectPairing(bundleJson: String) = Result.failure<HostInfo>(UnsupportedOperationException())
        override suspend fun connectHost(hostId: String) = Result.success(Unit)
        override suspend fun disconnectHost(hostId: String) = Result.success(Unit)
        override suspend fun removeHost(hostId: String) = Result.success(Unit)
        override suspend fun refreshSnapshot() = Result.success(Unit)
        override suspend fun fetchSessionDigest(hostId: String, sessionId: String) = Result.failure<SessionDigest>(UnsupportedOperationException())
        override suspend fun startTurn(hostId: String, sessionId: String, prompt: String, clientMsgId: String) = Result.success("")
        override suspend fun steerTurn(hostId: String, sessionId: String, turnId: String, instruction: String, clientMsgId: String) = Result.success("")
        override suspend fun retryOptimistic(clientMsgId: String) = Result.success(Unit)
        override suspend fun dismissOptimistic(clientMsgId: String) = false
        override suspend fun cancelTurn(hostId: String, sessionId: String, turnId: String) = Result.success(Unit)
        override suspend fun respondApproval(hostId: String, sessionId: String, approvalId: String, decision: String, note: String) = Result.success(Unit)
        override fun setLocale(localeTag: String) = Unit
        override fun parsePairingPreview(rawJson: String) = Result.failure<PairingBundle>(UnsupportedOperationException())
        override fun close() = Unit

        override suspend fun getUsageSummary(hostId: String, params: UsageSummaryParams): Result<UsageSummaryResult> {
            recordedCalls += hostId to params
            return handler(hostId, params, recordedCalls.size)
        }
    }

    @Test
    fun `usage auto-refresh default interval matches Go Layer 1 two-minute contract`() {
        assertEquals(120_000L, SkeinAppViewModel.USAGE_AUTO_REFRESH_INTERVAL_MS)
    }

    @Test
    fun `usage screen silently auto-refreshes every 2 minutes without flashing loading or transient errors`() =
        runTest(UnconfinedTestDispatcher()) {
            val dispatcher = UnconfinedTestDispatcher(testScheduler)
            val baseEpochMs = 1_750_000_000_000L
            val client = ControllableUsageClient()
            var silentGate: CompletableDeferred<Result<UsageSummaryResult>>? = null
            var nextTurns = 0L
            var shouldFailNext = false

            client.handler = { hostId, params, callIndex ->
                val gate = silentGate
                if (gate != null) {
                    silentGate = null
                    gate.await()
                } else if (shouldFailNext) {
                    shouldFailNext = false
                    Result.failure(IllegalStateException("transient timeout #$callIndex"))
                } else {
                    nextTurns += 1L
                    Result.success(
                        UsageSummaryResult(
                            hostId = hostId,
                            range = params.range,
                            totals = UsageTotals(turns = nextTurns, totalTokens = nextTurns * 1_000L),
                            pricingSource = ProtocolConstants.USAGE_PRICING_SOURCE_ONLINE,
                        ),
                    )
                }
            }

            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(demoMode = false),
                liveClientFactory = { client },
                nowMsProvider = { baseEpochMs + testScheduler.currentTime },
                scope = CoroutineScope(SupervisorJob() + dispatcher),
            )

            // 1. Opening Usage triggers initial fetch (turns=1, refreshPricing=false)
            vm.openUsage()
            assertEquals(1, client.recordedCalls.size)
            assertFalse(client.recordedCalls[0].second.refreshPricing)
            assertEquals(1L, vm.uiState.value.usageSummary?.totals?.turns)
            assertFalse(vm.uiState.value.usageLoading)
            assertNull(vm.uiState.value.usageError)

            // 2. Advancing 119_999 ms triggers NO extra refresh
            advanceTimeBy(119_999L)
            runCurrent()
            assertEquals(1, client.recordedCalls.size)

            // 3. Advancing 1 ms (total 120s) fires silent refresh without flashing usageLoading=true
            val gate = CompletableDeferred<Result<UsageSummaryResult>>()
            silentGate = gate
            advanceTimeBy(1L)
            runCurrent()
            assertEquals(2, client.recordedCalls.size)
            assertFalse("Silent tick must keep refreshPricing=false", client.recordedCalls[1].second.refreshPricing)
            assertFalse("Silent tick must NOT flash usageLoading=true while summary is present", vm.uiState.value.usageLoading)
            assertEquals(1L, vm.uiState.value.usageSummary?.totals?.turns)

            gate.complete(
                Result.success(
                    UsageSummaryResult(
                        range = ProtocolConstants.USAGE_RANGE_30D,
                        totals = UsageTotals(turns = 2L, totalTokens = 2_000L),
                    ),
                ),
            )
            nextTurns = 2L
            assertEquals(2L, vm.uiState.value.usageSummary?.totals?.turns)
            assertFalse(vm.uiState.value.usageLoading)
            assertNull(vm.uiState.value.usageError)

            // 4. Transient failure on silent tick preserves existing summary and suppresses error banner
            shouldFailNext = true
            advanceTimeBy(SkeinAppViewModel.USAGE_AUTO_REFRESH_INTERVAL_MS)
            runCurrent()
            assertEquals(3, client.recordedCalls.size)
            assertFalse(client.recordedCalls[2].second.refreshPricing)
            assertEquals(2L, vm.uiState.value.usageSummary?.totals?.turns)
            assertFalse(vm.uiState.value.usageLoading)
            assertNull("Silent failure with existing summary must not show transient error banner", vm.uiState.value.usageError)

            // 5. Next 2-minute tick recovers cleanly to turns=3
            advanceTimeBy(SkeinAppViewModel.USAGE_AUTO_REFRESH_INTERVAL_MS)
            runCurrent()
            assertEquals(4, client.recordedCalls.size)
            assertFalse(client.recordedCalls[3].second.refreshPricing)
            assertEquals(3L, vm.uiState.value.usageSummary?.totals?.turns)
            assertNull(vm.uiState.value.usageError)

            // 6. Manual refresh resets the 2-minute countdown
            advanceTimeBy(60_000L)
            runCurrent()
            assertEquals(4, client.recordedCalls.size)
            vm.refreshUsage(forcePricing = true)
            assertEquals(5, client.recordedCalls.size)
            assertTrue(client.recordedCalls[4].second.refreshPricing)
            assertEquals(4L, vm.uiState.value.usageSummary?.totals?.turns)

            advanceTimeBy(119_999L)
            runCurrent()
            assertEquals("Countdown must have reset on manual refresh", 5, client.recordedCalls.size)
            advanceTimeBy(1L)
            runCurrent()
            assertEquals(6, client.recordedCalls.size)
            assertFalse(client.recordedCalls[5].second.refreshPricing)
            assertEquals(5L, vm.uiState.value.usageSummary?.totals?.turns)

            vm.close()
        }

    @Test
    fun `usage auto-refresh pauses on tab switch background and thread overlay and resumes cleanly`() =
        runTest(UnconfinedTestDispatcher()) {
            val dispatcher = UnconfinedTestDispatcher(testScheduler)
            val baseEpochMs = 1_750_000_000_000L
            val liveHost = HostState(
                host = HostInfo(id = "host-1", name = "dev", mode = ProtocolConstants.TRANSPORT_WSS, connected = true),
                activeMode = ProtocolConstants.TRANSPORT_WSS,
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val session = Session(
                id = "sess-1",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Fix billing",
                status = ProtocolConstants.SESSION_IDLE,
            )
            val client = ControllableUsageClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(
                        hosts = listOf(liveHost),
                        sessions = mapOf(session.id to session),
                    ),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(demoMode = false),
                liveClientFactory = { client },
                nowMsProvider = { baseEpochMs + testScheduler.currentTime },
                scope = CoroutineScope(SupervisorJob() + dispatcher),
            )

            // Open Usage -> call #1
            vm.openUsage()
            assertEquals(1, client.recordedCalls.size)
            assertEquals(1L, vm.uiState.value.usageSummary?.totals?.turns)

            // 1. Switching away to Sessions stops periodic refreshes even after 10 minutes
            vm.selectTab(MainTab.SESSIONS)
            advanceTimeBy(10 * 60_000L)
            runCurrent()
            assertEquals(1, client.recordedCalls.size)

            // Return to Usage -> call #2
            vm.openUsage()
            assertEquals(2, client.recordedCalls.size)
            assertEquals(2L, vm.uiState.value.usageSummary?.totals?.turns)

            // 2. Backgrounding app while on Usage stops periodic refreshes even after 10 minutes
            vm.setAppInForeground(false)
            advanceTimeBy(10 * 60_000L)
            runCurrent()
            assertEquals(2, client.recordedCalls.size)

            // 3. Returning to foreground via onAppForeground immediately triggers silent refresh (call #3)
            //    and resumes the 2-minute cadence (call #4 after 120s)
            vm.onAppForeground()
            assertEquals(3, client.recordedCalls.size)
            assertFalse(client.recordedCalls[2].second.refreshPricing)
            assertEquals(3L, vm.uiState.value.usageSummary?.totals?.turns)

            advanceTimeBy(SkeinAppViewModel.USAGE_AUTO_REFRESH_INTERVAL_MS)
            runCurrent()
            assertEquals(4, client.recordedCalls.size)
            assertEquals(4L, vm.uiState.value.usageSummary?.totals?.turns)

            // 4. Opening a thread from Usage pauses periodic refreshes
            vm.openThread(session.id)
            assertEquals(DetailRoute.ThreadTimeline(session.id), vm.uiState.value.detailRoute)
            advanceTimeBy(10 * 60_000L)
            runCurrent()
            assertEquals(4, client.recordedCalls.size)

            // Closing thread detail back to Usage immediately triggers silent refresh (call #5)
            // and resumes the 2-minute cadence (call #6 after 120s)
            vm.closeDetail()
            assertNull(vm.uiState.value.detailRoute)
            assertEquals(5, client.recordedCalls.size)
            assertFalse(client.recordedCalls[4].second.refreshPricing)
            assertEquals(5L, vm.uiState.value.usageSummary?.totals?.turns)

            advanceTimeBy(SkeinAppViewModel.USAGE_AUTO_REFRESH_INTERVAL_MS)
            runCurrent()
            assertEquals(6, client.recordedCalls.size)
            assertEquals(6L, vm.uiState.value.usageSummary?.totals?.turns)

            // 5. Opening Approvals pauses ticker, and immediate closeDetail does NOT trigger an extra immediate RPC
            vm.openApprovals()
            assertEquals(DetailRoute.Approvals, vm.uiState.value.detailRoute)
            vm.closeDetail()
            assertEquals(6, client.recordedCalls.size)
            // Resumed ticker still fires at 120s
            advanceTimeBy(SkeinAppViewModel.USAGE_AUTO_REFRESH_INTERVAL_MS)
            runCurrent()
            assertEquals(7, client.recordedCalls.size)

            vm.close()
        }

    @Test
    fun `usage silent ticks skip when host refresh is locked or a request is already in flight`() =
        runTest(UnconfinedTestDispatcher()) {
            val dispatcher = UnconfinedTestDispatcher(testScheduler)
            val baseEpochMs = 1_750_000_000_000L
            val liveHost = HostState(
                host = HostInfo(id = "host-1", name = "dev", mode = ProtocolConstants.TRANSPORT_WSS, connected = true),
                activeMode = ProtocolConstants.TRANSPORT_WSS,
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val client = ControllableUsageClient(
                ClientBridgeState(
                    snapshot = StateSnapshot(hosts = listOf(liveHost)),
                ),
            )
            var pendingGate: CompletableDeferred<Result<UsageSummaryResult>>? = null
            client.handler = { hostId, params, callIndex ->
                val gate = pendingGate
                if (gate != null) {
                    pendingGate = null
                    gate.await()
                } else {
                    Result.success(
                        UsageSummaryResult(
                            hostId = hostId,
                            range = params.range,
                            totals = UsageTotals(turns = callIndex.toLong(), totalTokens = callIndex.toLong() * 1_000L),
                        ),
                    )
                }
            }

            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(demoMode = false),
                liveClientFactory = { client },
                nowMsProvider = { baseEpochMs + testScheduler.currentTime },
                scope = CoroutineScope(SupervisorJob() + dispatcher),
            )

            // Initial load -> call #1
            vm.openUsage()
            assertEquals(1, client.recordedCalls.size)

            // 1. Slow silent tick in flight: next 2-minute tick must NOT overlap
            val inFlightGate = CompletableDeferred<Result<UsageSummaryResult>>()
            pendingGate = inFlightGate
            advanceTimeBy(SkeinAppViewModel.USAGE_AUTO_REFRESH_INTERVAL_MS)
            runCurrent()
            assertEquals(2, client.recordedCalls.size)
            assertFalse(vm.uiState.value.usageLoading)

            // Another 2 minutes pass while call #2 is still in flight -> must skip
            advanceTimeBy(SkeinAppViewModel.USAGE_AUTO_REFRESH_INTERVAL_MS)
            runCurrent()
            assertEquals("Must not overlap an already in-flight silent refresh", 2, client.recordedCalls.size)

            // Complete call #2
            inFlightGate.complete(
                Result.success(
                    UsageSummaryResult(
                        range = ProtocolConstants.USAGE_RANGE_30D,
                        totals = UsageTotals(turns = 20L, totalTokens = 20_000L),
                    ),
                ),
            )
            assertEquals(20L, vm.uiState.value.usageSummary?.totals?.turns)

            // 2. Host enters PHASE_CONNECTING_WSS -> UI stays unlocked while silent ticks pause
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        hosts = listOf(
                            liveHost.copy(
                                host = liveHost.host.copy(connected = false),
                                phase = ProtocolConstants.PHASE_CONNECTING_WSS,
                            ),
                        ),
                    ),
                )
            }
            assertFalse(vm.uiState.value.isUsageRefreshLocked)
            assertTrue(vm.uiState.value.isUsageSilentTickPaused)

            advanceTimeBy(3 * SkeinAppViewModel.USAGE_AUTO_REFRESH_INTERVAL_MS)
            runCurrent()
            assertEquals("Must skip silent ticks while host is reconnecting", 2, client.recordedCalls.size)

            // 3. Host returns to PHASE_LIVE -> applyBridgeState triggers silent refresh and resumes cadence
            client.updateState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        hosts = listOf(liveHost),
                    ),
                )
            }
            assertFalse(vm.uiState.value.isUsageRefreshLocked)
            assertFalse(vm.uiState.value.isUsageSilentTickPaused)
            assertEquals(3, client.recordedCalls.size)
            assertFalse(client.recordedCalls[2].second.refreshPricing)
            assertFalse(vm.uiState.value.usageLoading)

            advanceTimeBy(SkeinAppViewModel.USAGE_AUTO_REFRESH_INTERVAL_MS)
            runCurrent()
            assertEquals(4, client.recordedCalls.size)

            vm.close()
        }
}
