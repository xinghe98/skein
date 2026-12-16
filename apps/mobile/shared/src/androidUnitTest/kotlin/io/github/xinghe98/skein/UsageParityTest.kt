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
import io.github.xinghe98.skein.protocol.UsageQuotaEntry
import io.github.xinghe98.skein.protocol.UsageQuotaWindow
import io.github.xinghe98.skein.protocol.UsageQuotasParams
import io.github.xinghe98.skein.protocol.UsageQuotasResult
import io.github.xinghe98.skein.protocol.UsageSummaryParams
import io.github.xinghe98.skein.protocol.UsageSummaryResult
import io.github.xinghe98.skein.protocol.UsageTotals
import io.github.xinghe98.skein.protocol.mergeUsageQuotas
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.DetailRoute
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.MainTab
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.state.toUiActions
import io.github.xinghe98.skein.ui.components.SkeinBrandId
import io.github.xinghe98.skein.ui.screens.applyElapsedQuotaResets
import io.github.xinghe98.skein.ui.screens.computeUsageQuotasAlertTone
import io.github.xinghe98.skein.ui.screens.filterUsageQuotaEntries
import io.github.xinghe98.skein.ui.screens.formatCompactTokens
import io.github.xinghe98.skein.ui.screens.formatCostUsd
import io.github.xinghe98.skein.ui.screens.formatModelRatePerMtok
import io.github.xinghe98.skein.ui.screens.formatQuotaRelativeAge
import io.github.xinghe98.skein.ui.screens.formatQuotaResetCountdown
import io.github.xinghe98.skein.ui.screens.partitionUsageQuotaEntries
import io.github.xinghe98.skein.ui.screens.quotaAuthLoginCommand
import io.github.xinghe98.skein.ui.screens.resolveQuotaGroupLabel
import io.github.xinghe98.skein.ui.screens.resolveQuotaRemainingPercent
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

    @Test
    fun `usage quotas DTOs and HostState usage_quotas round-trip Go wire format accurately`() {
        assertEquals("usage.quotas", ProtocolConstants.METHOD_USAGE_QUOTAS)
        assertEquals("usage.quotas_updated", ProtocolConstants.NOTIFY_USAGE_QUOTAS_UPDATED)
        assertEquals("ready", ProtocolConstants.QUOTA_STATUS_READY)
        assertEquals("loading", ProtocolConstants.QUOTA_STATUS_LOADING)
        assertEquals("stale", ProtocolConstants.QUOTA_STATUS_STALE)
        assertEquals("auth_required", ProtocolConstants.QUOTA_STATUS_AUTH_REQUIRED)
        assertEquals("unsupported", ProtocolConstants.QUOTA_STATUS_UNSUPPORTED)
        assertEquals("unavailable", ProtocolConstants.QUOTA_STATUS_UNAVAILABLE)
        assertEquals("error", ProtocolConstants.QUOTA_STATUS_ERROR)
        assertEquals("ok", ProtocolConstants.QUOTA_WINDOW_OK)
        assertEquals("warning", ProtocolConstants.QUOTA_WINDOW_WARNING)
        assertEquals("exhausted", ProtocolConstants.QUOTA_WINDOW_EXHAUSTED)
        assertEquals("reset_pending", ProtocolConstants.QUOTA_WINDOW_RESET_PENDING)
        assertEquals("unknown", ProtocolConstants.QUOTA_WINDOW_UNKNOWN)
        assertEquals("5h", ProtocolConstants.QUOTA_WINDOW_KIND_5H)
        assertEquals("weekly", ProtocolConstants.QUOTA_WINDOW_KIND_WEEKLY)
        assertEquals("monthly", ProtocolConstants.QUOTA_WINDOW_KIND_MONTHLY)
        assertEquals("spend", ProtocolConstants.QUOTA_WINDOW_KIND_SPEND)
        assertEquals("custom", ProtocolConstants.QUOTA_WINDOW_KIND_CUSTOM)
        assertEquals("droid_limits", ProtocolConstants.QUOTA_SOURCE_DROID_LIMITS)

        val wireJson = """
            {
              "host_id": "host-devbox",
              "refreshing": true,
              "generated_at": "2026-12-16T06:00:00Z",
              "entries": [
                {
                  "id": "host-devbox:codex",
                  "host_id": "host-devbox",
                  "host_name": "devbox",
                  "harness": "codex",
                  "provider": "openai",
                  "display_name": "Codex",
                  "brand": "codex",
                  "account_label": "a***@example.com",
                  "plan": "Plus",
                  "status": "stale",
                  "refreshing": true,
                  "source": "codex_rpc",
                  "credits_balance": "$12.50",
                  "credits_unlimited": false,
                  "reset_credits_available": 2,
                  "note": "cached reading",
                  "error": "",
                  "read_error": "timeout contacting codex",
                  "fetched_at": "2026-12-16T05:55:00Z",
                  "stale": true,
                  "windows": [
                    {
                      "id": "5h",
                      "group": "Core",
                      "group_description": "Primary pool",
                      "label": "5h",
                      "window_kind": "5h",
                      "duration_minutes": 300,
                      "used_percent": 36.0,
                      "remaining_percent": 64.0,
                      "has_percent": true,
                      "unlimited": false,
                      "amount_used": 3.6,
                      "amount_limit": 10.0,
                      "amount_remaining": 6.4,
                      "unit": "USD",
                      "display_text": "$6.40 left",
                      "resets_at": "2026-12-16T09:00:00Z",
                      "status": "ok",
                      "note": "rolling"
                    },
                    {
                      "id": "weekly",
                      "label": "Weekly",
                      "window_kind": "weekly",
                      "duration_minutes": 10080,
                      "used_percent": 0.0,
                      "remaining_percent": 0.0,
                      "has_percent": false,
                      "not_read_since": "2026-12-16T05:00:00Z",
                      "status": "reset_pending"
                    }
                  ]
                }
              ]
            }
        """.trimIndent()

        val decoded = ProtocolJson.decodeFromString<UsageQuotasResult>(wireJson)
        assertEquals("host-devbox", decoded.hostId)
        assertTrue(decoded.refreshing)
        assertEquals("2026-12-16T06:00:00Z", decoded.generatedAt)
        assertEquals(1, decoded.entries.size)

        val entry = decoded.entries[0]
        assertEquals("host-devbox:codex", entry.id)
        assertEquals("devbox", entry.hostName)
        assertEquals("codex", entry.harness)
        assertEquals("a***@example.com", entry.accountLabel)
        assertEquals("Plus", entry.plan)
        assertEquals("stale", entry.status)
        assertTrue(entry.stale)
        assertTrue(entry.refreshing)
        assertEquals("$12.50", entry.creditsBalance)
        assertEquals(2L, entry.resetCreditsAvailable)
        assertEquals("timeout contacting codex", entry.readError)
        assertEquals("2026-12-16T05:55:00Z", entry.fetchedAt)
        assertEquals(2, entry.windows.size)

        val w0 = entry.windows[0]
        assertEquals("Core", w0.group)
        assertEquals("Primary pool", w0.groupDescription)
        assertEquals(300L, w0.durationMinutes)
        assertEquals(36.0, w0.usedPercent, 1e-9)
        assertEquals(64.0, w0.remainingPercent, 1e-9)
        assertTrue(w0.hasPercent)
        assertEquals(3.6, w0.amountUsed!!, 1e-9)
        assertEquals(10.0, w0.amountLimit!!, 1e-9)
        assertEquals(6.4, w0.amountRemaining!!, 1e-9)
        assertEquals("USD", w0.unit)
        assertEquals("2026-12-16T09:00:00Z", w0.resetsAt)
        assertEquals("ok", w0.status)

        val w1 = entry.windows[1]
        assertEquals("2026-12-16T05:00:00Z", w1.notReadSince)
        assertEquals("reset_pending", w1.status)
        assertFalse(w1.hasPercent)

        // Round-trip through HostState.usageQuotas
        val hostState = HostState(
            host = HostInfo(id = "host-devbox", name = "devbox", connected = true),
            phase = ProtocolConstants.PHASE_LIVE,
            usageQuotas = decoded,
        )
        val encodedHost = ProtocolJson.encodeToString(hostState)
        assertTrue(encodedHost.contains("\"usage_quotas\""))
        val roundTrippedHost = ProtocolJson.decodeFromString<HostState>(encodedHost)
        assertEquals(decoded, roundTrippedHost.usageQuotas)

        // Go nil-slice tolerance for entries / windows
        val nullSliceJson = """{"host_id":"h1","entries":[{"id":"h1:droid","harness":"droid","status":"unsupported","windows":null}]}"""
        val decodedNullSlice = ProtocolJson.decodeFromString<UsageQuotasResult>(nullSliceJson)
        assertEquals(1, decodedNullSlice.entries.size)
        assertTrue(decodedNullSlice.entries[0].windows.isEmpty())

        // UsageQuotasParams wire keys
        val encodedParams = ProtocolJson.encodeToString(
            UsageQuotasParams(harness = ProtocolConstants.HARNESS_CODEX, forceRefresh = true),
        )
        assertTrue(encodedParams.contains("\"harness\":\"codex\""))
        assertTrue(encodedParams.contains("\"force_refresh\":true"))
    }

    @Test
    fun `compiled gomobile Bridge exposes getUsageQuotasJSON`() {
        val method = Bridge::class.java.methods.firstOrNull { m ->
            m.name == "getUsageQuotasJSON" &&
                m.parameterTypes.map { it.name } == listOf("java.lang.String", "java.lang.String")
        }
        assertNotNull("Bridge must expose getUsageQuotasJSON(String, String)", method)
        assertEquals("java.lang.String", method!!.returnType.name)
    }

    @Test
    fun `filterUsageQuotaEntries matches Go FilterUsageQuotaEntries visibility rules`() {
        val entries = listOf(
            UsageQuotaEntry(
                id = "h1:codex",
                harness = ProtocolConstants.HARNESS_CODEX,
                displayName = "Codex",
                status = ProtocolConstants.QUOTA_STATUS_READY,
                windows = listOf(UsageQuotaWindow(id = "5h", hasPercent = true, remainingPercent = 64.0)),
            ),
            UsageQuotaEntry(
                id = "h1:agy",
                harness = ProtocolConstants.HARNESS_AGY,
                displayName = "Antigravity",
                status = ProtocolConstants.QUOTA_STATUS_UNAVAILABLE,
            ),
            UsageQuotaEntry(
                id = "h1:omp",
                harness = ProtocolConstants.HARNESS_OMP,
                displayName = "Anthropic (OMP)",
                status = ProtocolConstants.QUOTA_STATUS_AUTH_REQUIRED,
            ),
            UsageQuotaEntry(
                id = "h1:opencode",
                harness = ProtocolConstants.HARNESS_OPENCODE,
                displayName = "OpenCode",
                status = ProtocolConstants.QUOTA_STATUS_UNSUPPORTED,
                windows = emptyList(),
            ),
            UsageQuotaEntry(
                id = "h1:droid",
                harness = ProtocolConstants.HARNESS_DROID,
                displayName = "Droid",
                status = ProtocolConstants.QUOTA_STATUS_UNSUPPORTED,
                windows = emptyList(),
            ),
        )

        // All harnesses: omits unavailable, hides pure unsupported droid/opencode into sorted footnote list
        val (allVisible, allUnsupported) = filterUsageQuotaEntries(entries, "")
        assertEquals(listOf("h1:codex", "h1:omp"), allVisible.map { it.id })
        assertEquals(
            listOf(ProtocolConstants.HARNESS_DROID, ProtocolConstants.HARNESS_OPENCODE),
            allUnsupported,
        )

        // Explicit droid filter returns explicit unsupported card and empty footnote list
        val (droidVisible, droidUnsupported) = filterUsageQuotaEntries(entries, ProtocolConstants.HARNESS_DROID)
        assertEquals(listOf("h1:droid"), droidVisible.map { it.id })
        assertEquals(ProtocolConstants.QUOTA_STATUS_UNSUPPORTED, droidVisible[0].status)
        assertTrue(droidUnsupported.isEmpty())

        // Explicit agy filter surfaces unavailable card cleanly
        val (agyVisible, agyUnsupported) = filterUsageQuotaEntries(entries, ProtocolConstants.HARNESS_AGY)
        assertEquals(listOf("h1:agy"), agyVisible.map { it.id })
        assertEquals(ProtocolConstants.QUOTA_STATUS_UNAVAILABLE, agyVisible[0].status)
        assertTrue(agyUnsupported.isEmpty())
    }

    @Test
    fun `formatQuotaResetCountdown matches Go FormatQuotaResetCountdown in en-US and zh-CN`() {
        val nowMs = 1_765_843_200_000L // 2026-12-16T00:00:00Z
        val minMs = 60_000L
        val hourMs = 3_600_000L
        val dayMs = 86_400_000L

        val vectors = listOf(
            Triple(io.github.xinghe98.skein.platform.IsoTimeParser.formatEpochMillis(nowMs + 30_000L), "<1m", "<1分钟"),
            Triple(io.github.xinghe98.skein.platform.IsoTimeParser.formatEpochMillis(nowMs + 42L * minMs), "42m", "42分钟"),
            Triple(io.github.xinghe98.skein.platform.IsoTimeParser.formatEpochMillis(nowMs + 3L * hourMs), "3h", "3小时"),
            Triple(io.github.xinghe98.skein.platform.IsoTimeParser.formatEpochMillis(nowMs + 3L * hourMs + 51L * minMs), "3h 51m", "3小时 51分"),
            Triple(io.github.xinghe98.skein.platform.IsoTimeParser.formatEpochMillis(nowMs + 2L * dayMs), "2d", "2天"),
            Triple(io.github.xinghe98.skein.platform.IsoTimeParser.formatEpochMillis(nowMs + 3L * dayMs + 17L * hourMs), "3d 17h", "3天 17小时"),
        )
        vectors.forEach { (iso, expectedEn, expectedZh) ->
            assertEquals("en-US for $iso", expectedEn, formatQuotaResetCountdown(iso, nowMs, "en-US"))
            assertEquals("zh-CN for $iso", expectedZh, formatQuotaResetCountdown(iso, nowMs, "zh-CN"))
        }

        // Elapsed, blank, null, or invalid return ""
        val elapsedIso = io.github.xinghe98.skein.platform.IsoTimeParser.formatEpochMillis(nowMs - 5_000L)
        assertEquals("", formatQuotaResetCountdown(elapsedIso, nowMs, "en-US"))
        assertEquals("", formatQuotaResetCountdown(null, nowMs, "en-US"))
        assertEquals("", formatQuotaResetCountdown("", nowMs, "zh-CN"))
        assertEquals("", formatQuotaResetCountdown("not-a-timestamp", nowMs, "en-US"))
    }

    @Test
    fun `demo preview bridge client returns subscription quotas and filters by host and harness`() =
        runTest(UnconfinedTestDispatcher()) {
            val demo = DemoPreviewBridgeClient()

            val all = demo.getUsageQuotas("", UsageQuotasParams()).getOrThrow()
            assertTrue("demo quotas must include entries", all.entries.isNotEmpty())
            val harnesses = all.entries.map { it.harness }
            assertTrue(ProtocolConstants.HARNESS_CODEX in harnesses)
            assertTrue(ProtocolConstants.HARNESS_AGY in harnesses)
            assertTrue(ProtocolConstants.HARNESS_OMP in harnesses)
            assertTrue(ProtocolConstants.HARNESS_DROID in harnesses)
            assertTrue(ProtocolConstants.HARNESS_OPENCODE in harnesses)

            // Verify canonical ordering: codex before agy before omp before droid before opencode
            val firstIdx = { h: String -> harnesses.indexOf(h) }
            assertTrue(firstIdx(ProtocolConstants.HARNESS_CODEX) < firstIdx(ProtocolConstants.HARNESS_AGY))
            assertTrue(firstIdx(ProtocolConstants.HARNESS_AGY) < firstIdx(ProtocolConstants.HARNESS_OMP))
            assertTrue(firstIdx(ProtocolConstants.HARNESS_OMP) < firstIdx(ProtocolConstants.HARNESS_DROID))
            assertTrue(firstIdx(ProtocolConstants.HARNESS_DROID) < firstIdx(ProtocolConstants.HARNESS_OPENCODE))

            val devboxOnly = demo.getUsageQuotas("host-devbox", UsageQuotasParams()).getOrThrow()
            assertEquals("host-devbox", devboxOnly.hostId)
            assertTrue(devboxOnly.entries.isNotEmpty())
            assertTrue(devboxOnly.entries.all { it.hostId == "host-devbox" })

            val droidOnly = demo.getUsageQuotas("", UsageQuotasParams(harness = ProtocolConstants.HARNESS_DROID)).getOrThrow()
            assertTrue(droidOnly.entries.isNotEmpty())
            assertTrue(droidOnly.entries.all { it.harness == ProtocolConstants.HARNESS_DROID })
            assertTrue(droidOnly.entries.all { it.status == ProtocolConstants.QUOTA_STATUS_READY })
            assertTrue(droidOnly.entries.all { it.source == ProtocolConstants.QUOTA_SOURCE_DROID_LIMITS })
            val droidEntry = droidOnly.entries.first()
            assertEquals("d***@factory.local", droidEntry.accountLabel)
            val standardWindows = droidEntry.windows.filter { it.group == "Standard" }
            val coreWindows = droidEntry.windows.filter { it.group == "Droid Core" }
            assertEquals(3, standardWindows.size)
            assertEquals(listOf(92.0, 84.0, 95.0), standardWindows.map { it.remainingPercent })
            assertEquals(2, coreWindows.size)
            assertEquals(listOf(100.0, 98.0), coreWindows.map { it.remainingPercent })

            val opencodeOnly = demo.getUsageQuotas("", UsageQuotasParams(harness = ProtocolConstants.HARNESS_OPENCODE)).getOrThrow()
            assertTrue(opencodeOnly.entries.isNotEmpty())
            assertTrue(opencodeOnly.entries.all { it.harness == ProtocolConstants.HARNESS_OPENCODE })
            assertTrue(opencodeOnly.entries.all { it.status == ProtocolConstants.QUOTA_STATUS_UNSUPPORTED })

            val (visibleAll, unsupportedAll) = filterUsageQuotaEntries(all.entries, "")
            assertTrue(visibleAll.any { it.harness == ProtocolConstants.HARNESS_DROID && it.status == ProtocolConstants.QUOTA_STATUS_READY })
            assertEquals(listOf(ProtocolConstants.HARNESS_OPENCODE), unsupportedAll)

            demo.close()
        }

    @Test
    fun `view model loads quotas on openUsage reacts to live HostState pushes and force refreshes`() =
        runTest(UnconfinedTestDispatcher()) {
            val dispatcher = UnconfinedTestDispatcher(testScheduler)
            val recordedQuotaCalls = mutableListOf<Pair<String, UsageQuotasParams>>()
            val recordedSummaryCalls = mutableListOf<UsageSummaryParams>()

            val hostA = HostState(
                host = HostInfo(id = "host-a", name = "alpha", mode = ProtocolConstants.TRANSPORT_WSS, connected = true),
                activeMode = ProtocolConstants.TRANSPORT_WSS,
                phase = ProtocolConstants.PHASE_LIVE,
            )
            val hostB = HostState(
                host = HostInfo(id = "host-b", name = "beta", mode = ProtocolConstants.TRANSPORT_RELAY, connected = true),
                activeMode = ProtocolConstants.TRANSPORT_RELAY,
                phase = ProtocolConstants.PHASE_LIVE,
            )

            val quotaClient = object : SkeinMobileClient {
                private val _state = MutableStateFlow(
                    ClientBridgeState(snapshot = StateSnapshot(hosts = listOf(hostA, hostB))),
                )
                override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()
                private val _tokens = MutableSharedFlow<IssuedTokenEvent>()
                override val issuedTokens: Flow<IssuedTokenEvent> = _tokens.asSharedFlow()
                private val _alerts = MutableSharedFlow<SecurityAlertEvent>()
                override val securityAlerts: Flow<SecurityAlertEvent> = _alerts.asSharedFlow()

                fun pushState(block: (ClientBridgeState) -> ClientBridgeState) {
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
                    recordedSummaryCalls += params
                    return Result.success(UsageSummaryResult(hostId = hostId, range = params.range))
                }

                override suspend fun getUsageQuotas(hostId: String, params: UsageQuotasParams): Result<UsageQuotasResult> {
                    recordedQuotaCalls += hostId to params
                    return Result.success(
                        UsageQuotasResult(
                            hostId = hostId,
                            entries = listOf(
                                UsageQuotaEntry(
                                    id = "host-a:codex",
                                    hostId = "host-a",
                                    hostName = "alpha",
                                    harness = ProtocolConstants.HARNESS_CODEX,
                                    displayName = "Codex",
                                    status = ProtocolConstants.QUOTA_STATUS_READY,
                                    windows = listOf(
                                        UsageQuotaWindow(
                                            id = "5h",
                                            label = "5h",
                                            windowKind = ProtocolConstants.QUOTA_WINDOW_KIND_5H,
                                            usedPercent = 20.0,
                                            remainingPercent = 80.0,
                                            hasPercent = true,
                                            status = ProtocolConstants.QUOTA_WINDOW_OK,
                                        ),
                                    ),
                                ),
                            ),
                            generatedAt = "2026-12-16T06:00:00Z",
                        ),
                    )
                }
            }

            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(demoMode = false),
                liveClientFactory = { quotaClient },
                scope = CoroutineScope(SupervisorJob() + dispatcher),
            )
            val actions = vm.toUiActions()

            // 1. openUsage keeps drawer closed and triggers ZERO getUsageQuotas RPC calls (on-demand anti-ban)
            actions.onOpenUsage()
            assertEquals(MainTab.USAGE, vm.uiState.value.currentTab)
            assertFalse(vm.uiState.value.usageQuotasDrawerOpen)
            assertEquals(0, recordedQuotaCalls.size)
            assertEquals(1, recordedSummaryCalls.size)

            // 2. While drawer is closed, onRefreshUsage refreshes summary ONLY (zero quota RPCs)
            actions.onRefreshUsage()
            assertEquals(2, recordedSummaryCalls.size)
            assertTrue(recordedSummaryCalls.last().refreshPricing)
            assertEquals(0, recordedQuotaCalls.size)

            // 3. While drawer is closed, harness filter & foreground resume trigger ZERO quota RPCs
            actions.onSelectUsageHarness(ProtocolConstants.HARNESS_CODEX)
            vm.onAppForeground()
            assertEquals(0, recordedQuotaCalls.size)
            actions.onSelectUsageHarness("")
            assertEquals(0, recordedQuotaCalls.size)

            // 4. Live snapshot update with HostState.usageQuotas pushes still projects reactively while drawer is closed
            quotaClient.pushState { cur ->
                cur.copy(
                    snapshot = cur.snapshot.copy(
                        hosts = listOf(
                            hostB.copy(
                                usageQuotas = UsageQuotasResult(
                                    hostId = "host-b",
                                    entries = listOf(
                                        UsageQuotaEntry(
                                            id = "host-b:omp",
                                            harness = ProtocolConstants.HARNESS_OMP,
                                            displayName = "Anthropic (OMP)",
                                            status = ProtocolConstants.QUOTA_STATUS_READY,
                                            windows = listOf(UsageQuotaWindow(id = "5h", hasPercent = true, remainingPercent = 55.0)),
                                        ),
                                    ),
                                    generatedAt = "2026-12-16T06:01:00Z",
                                ),
                            ),
                            hostA.copy(
                                usageQuotas = UsageQuotasResult(
                                    hostId = "host-a",
                                    entries = listOf(
                                        UsageQuotaEntry(
                                            id = "host-a:codex",
                                            harness = ProtocolConstants.HARNESS_CODEX,
                                            displayName = "Codex",
                                            status = ProtocolConstants.QUOTA_STATUS_READY,
                                            source = ProtocolConstants.QUOTA_SOURCE_CODEX_LIVE,
                                            windows = listOf(UsageQuotaWindow(id = "5h", hasPercent = true, remainingPercent = 64.0)),
                                        ),
                                    ),
                                    generatedAt = "2026-12-16T06:02:00Z",
                                ),
                            ),
                        ),
                    ),
                )
            }
            assertEquals(0, recordedQuotaCalls.size)
            val pushedEntries = vm.uiState.value.usageQuotas?.entries.orEmpty()
            assertEquals(listOf("host-a:codex", "host-b:omp"), pushedEntries.map { it.id })
            assertEquals(64.0, pushedEntries[0].windows[0].remainingPercent, 1e-9)
            assertEquals("alpha", pushedEntries[0].hostName)
            assertEquals("beta", pushedEntries[1].hostName)

            // 5. Switching host filter while drawer is closed re-projects cached HostState.usageQuotas with ZERO quota RPCs
            actions.onSelectUsageHost("host-b")
            assertEquals(0, recordedQuotaCalls.size)
            assertEquals(listOf("host-b:omp"), vm.uiState.value.usageQuotas?.entries?.map { it.id })
            actions.onSelectUsageHost("")
            assertEquals(0, recordedQuotaCalls.size)
            assertEquals(listOf("host-a:codex", "host-b:omp"), vm.uiState.value.usageQuotas?.entries?.map { it.id })

            // 6. Opening the quotas drawer sets usageQuotasDrawerOpen=true and triggers getUsageQuotas(forceRefresh=false)
            actions.onOpenUsageQuotasDrawer()
            assertTrue(vm.uiState.value.usageQuotasDrawerOpen)
            assertEquals(1, recordedQuotaCalls.size)
            assertFalse(recordedQuotaCalls[0].second.forceRefresh)
            assertFalse(vm.uiState.value.usageQuotasLoading)
            assertNull(vm.uiState.value.usageQuotasError)
            assertEquals(1, vm.uiState.value.usageQuotas?.entries?.size)
            assertEquals(80.0, vm.uiState.value.usageQuotas!!.entries[0].windows[0].remainingPercent, 1e-9)

            // 7. While drawer is OPEN, onRefreshUsage refreshes BOTH summary (refreshPricing=true) AND quotas (forceRefresh=true)
            val summaryCountBefore = recordedSummaryCalls.size
            val quotaCountBefore = recordedQuotaCalls.size
            actions.onRefreshUsage()
            assertEquals(summaryCountBefore + 1, recordedSummaryCalls.size)
            assertTrue(recordedSummaryCalls.last().refreshPricing)
            assertEquals(quotaCountBefore + 1, recordedQuotaCalls.size)
            assertTrue(recordedQuotaCalls.last().second.forceRefresh)

            // 8. onRefreshUsageQuotas force-refreshes quotas ONLY (never re-queries summary)
            actions.onRefreshUsageQuotas()
            assertEquals(summaryCountBefore + 1, recordedSummaryCalls.size)
            assertEquals(quotaCountBefore + 2, recordedQuotaCalls.size)
            assertTrue(recordedQuotaCalls.last().second.forceRefresh)

            // 9. Closing drawer sets usageQuotasDrawerOpen=false and stops onRefreshUsage from querying quotas
            actions.onCloseUsageQuotasDrawer()
            assertFalse(vm.uiState.value.usageQuotasDrawerOpen)
            val quotaCountAfterClose = recordedQuotaCalls.size
            val summaryCountAfterClose = recordedSummaryCalls.size
            actions.onRefreshUsage()
            assertEquals(summaryCountAfterClose + 1, recordedSummaryCalls.size)
            assertEquals(quotaCountAfterClose, recordedQuotaCalls.size)

            // 10. Navigating away from Usage (selectTab / detail routes) resets usageQuotasDrawerOpen=false
            actions.onOpenUsageQuotasDrawer()
            assertTrue(vm.uiState.value.usageQuotasDrawerOpen)
            actions.onSelectTab(MainTab.SESSIONS)
            assertEquals(MainTab.SESSIONS, vm.uiState.value.currentTab)
            assertFalse(vm.uiState.value.usageQuotasDrawerOpen)

            actions.onOpenUsage()
            actions.onOpenUsageQuotasDrawer()
            assertTrue(vm.uiState.value.usageQuotasDrawerOpen)
            actions.onOpenApprovals()
            assertFalse(vm.uiState.value.usageQuotasDrawerOpen)

            vm.close()
        }

    @Test
    fun `computeUsageQuotasAlertTone surfaces exhausted and warning dots and ignores healthy or elapsed reset_pending`() {
        val nowMs = 1_765_843_200_000L // 2026-12-16T00:00:00Z
        val fetchedBeforeReset = io.github.xinghe98.skein.platform.IsoTimeParser.formatEpochMillis(nowMs - 30 * 60_000L)
        val elapsedResetIso = io.github.xinghe98.skein.platform.IsoTimeParser.formatEpochMillis(nowMs - 5 * 60_000L)
        val futureResetIso = io.github.xinghe98.skein.platform.IsoTimeParser.formatEpochMillis(nowMs + 45 * 60_000L)

        // Empty list -> null
        assertNull(computeUsageQuotasAlertTone(emptyList(), "", nowMs))

        // Healthy & unlimited -> null
        val healthyEntry = UsageQuotaEntry(
            id = "h1:codex",
            harness = ProtocolConstants.HARNESS_CODEX,
            status = ProtocolConstants.QUOTA_STATUS_READY,
            fetchedAt = fetchedBeforeReset,
            windows = listOf(
                UsageQuotaWindow(
                    id = "5h",
                    hasPercent = true,
                    usedPercent = 30.0,
                    remainingPercent = 70.0,
                    resetsAt = futureResetIso,
                    status = ProtocolConstants.QUOTA_WINDOW_OK,
                ),
                UsageQuotaWindow(
                    id = "bonus",
                    unlimited = true,
                    status = ProtocolConstants.QUOTA_WINDOW_OK,
                ),
            ),
        )
        assertNull(computeUsageQuotasAlertTone(listOf(healthyEntry), "", nowMs))

        // Warning window -> "warning"
        val warningEntry = UsageQuotaEntry(
            id = "h1:omp",
            harness = ProtocolConstants.HARNESS_OMP,
            status = ProtocolConstants.QUOTA_STATUS_READY,
            fetchedAt = fetchedBeforeReset,
            windows = listOf(
                UsageQuotaWindow(
                    id = "5h",
                    hasPercent = true,
                    usedPercent = 85.0,
                    remainingPercent = 15.0,
                    resetsAt = futureResetIso,
                    status = ProtocolConstants.QUOTA_WINDOW_WARNING,
                ),
            ),
        )
        assertEquals(
            ProtocolConstants.QUOTA_WINDOW_WARNING,
            computeUsageQuotasAlertTone(listOf(healthyEntry, warningEntry), "", nowMs),
        )

        // Exhausted window -> "exhausted" (takes precedence over warning)
        val exhaustedEntry = UsageQuotaEntry(
            id = "h1:agy",
            harness = ProtocolConstants.HARNESS_AGY,
            status = ProtocolConstants.QUOTA_STATUS_READY,
            fetchedAt = fetchedBeforeReset,
            windows = listOf(
                UsageQuotaWindow(
                    id = "5h",
                    hasPercent = true,
                    usedPercent = 100.0,
                    remainingPercent = 0.0,
                    resetsAt = futureResetIso,
                    status = ProtocolConstants.QUOTA_WINDOW_EXHAUSTED,
                ),
            ),
        )
        assertEquals(
            ProtocolConstants.QUOTA_WINDOW_EXHAUSTED,
            computeUsageQuotasAlertTone(listOf(healthyEntry, warningEntry, exhaustedEntry), "", nowMs),
        )

        // Active harness filter scopes alert tone strictly to matching visible harness
        assertNull(
            computeUsageQuotasAlertTone(
                entries = listOf(healthyEntry, warningEntry, exhaustedEntry),
                harnessFilter = ProtocolConstants.HARNESS_CODEX,
                nowEpochMs = nowMs,
            ),
        )
        assertEquals(
            ProtocolConstants.QUOTA_WINDOW_WARNING,
            computeUsageQuotasAlertTone(
                entries = listOf(healthyEntry, warningEntry, exhaustedEntry),
                harnessFilter = ProtocolConstants.HARNESS_OMP,
                nowEpochMs = nowMs,
            ),
        )

        // Elapsed exhausted/warning windows flip to reset_pending -> null (no stale red/amber dot)
        val elapsedExhaustedEntry = UsageQuotaEntry(
            id = "h1:codex-elapsed",
            harness = ProtocolConstants.HARNESS_CODEX,
            status = ProtocolConstants.QUOTA_STATUS_READY,
            fetchedAt = fetchedBeforeReset,
            windows = listOf(
                UsageQuotaWindow(
                    id = "5h",
                    hasPercent = true,
                    usedPercent = 100.0,
                    remainingPercent = 0.0,
                    resetsAt = elapsedResetIso,
                    status = ProtocolConstants.QUOTA_WINDOW_EXHAUSTED,
                ),
            ),
        )
        assertNull(computeUsageQuotasAlertTone(listOf(elapsedExhaustedEntry), "", nowMs))
    }

    @Test
    fun `applyElapsedQuotaResets mirrors Go ApplyElapsedQuotaResets without fabricating 100 percent`() {
        val nowMs = 1_765_843_200_000L // 2026-12-16T00:00:00Z
        val fetchedBeforeReset = io.github.xinghe98.skein.platform.IsoTimeParser.formatEpochMillis(nowMs - 30 * 60_000L)
        val fetchedAfterReset = io.github.xinghe98.skein.platform.IsoTimeParser.formatEpochMillis(nowMs - 1 * 60_000L)
        val elapsedResetIso = io.github.xinghe98.skein.platform.IsoTimeParser.formatEpochMillis(nowMs - 5 * 60_000L)
        val futureResetIso = io.github.xinghe98.skein.platform.IsoTimeParser.formatEpochMillis(nowMs + 45 * 60_000L)
        val existingNotReadIso = io.github.xinghe98.skein.platform.IsoTimeParser.formatEpochMillis(nowMs - 120 * 60_000L)

        val windows = listOf(
            UsageQuotaWindow(
                id = "elapsed",
                label = "5h",
                hasPercent = true,
                usedPercent = 65.0,
                remainingPercent = 35.0,
                resetsAt = elapsedResetIso,
                status = ProtocolConstants.QUOTA_WINDOW_OK,
            ),
            UsageQuotaWindow(
                id = "future",
                label = "Weekly",
                hasPercent = true,
                usedPercent = 20.0,
                remainingPercent = 80.0,
                resetsAt = futureResetIso,
                status = ProtocolConstants.QUOTA_WINDOW_OK,
            ),
            UsageQuotaWindow(
                id = "unlimited",
                label = "Unlimited pool",
                unlimited = true,
                resetsAt = elapsedResetIso,
                status = ProtocolConstants.QUOTA_WINDOW_OK,
            ),
            UsageQuotaWindow(
                id = "already-pending",
                label = "Monthly",
                notReadSince = existingNotReadIso,
                status = "",
            ),
        )

        val adjusted = applyElapsedQuotaResets(windows, fetchedBeforeReset, nowMs)
        assertEquals(4, adjusted.size)

        // Elapsed reset flips to reset_pending and zeroes percent (never fabricates 100%)
        val wElapsed = adjusted[0]
        assertEquals(ProtocolConstants.QUOTA_WINDOW_RESET_PENDING, wElapsed.status)
        assertEquals(elapsedResetIso, wElapsed.notReadSince)
        assertNull(wElapsed.resetsAt)
        assertFalse(wElapsed.hasPercent)
        assertEquals(0.0, wElapsed.remainingPercent, 1e-9)
        assertEquals(0.0, wElapsed.usedPercent, 1e-9)

        // Future reset remains untouched
        val wFuture = adjusted[1]
        assertEquals(ProtocolConstants.QUOTA_WINDOW_OK, wFuture.status)
        assertNull(wFuture.notReadSince)
        assertEquals(futureResetIso, wFuture.resetsAt)
        assertTrue(wFuture.hasPercent)
        assertEquals(80.0, wFuture.remainingPercent, 1e-9)

        // Unlimited window stays untouched even when resetsAt <= now
        val wUnlimited = adjusted[2]
        assertTrue(wUnlimited.unlimited)
        assertEquals(ProtocolConstants.QUOTA_WINDOW_OK, wUnlimited.status)
        assertNull(wUnlimited.notReadSince)

        // Existing notReadSince preserves timestamp and gets reset_pending status
        val wAlreadyPending = adjusted[3]
        assertEquals(ProtocolConstants.QUOTA_WINDOW_RESET_PENDING, wAlreadyPending.status)
        assertEquals(existingNotReadIso, wAlreadyPending.notReadSince)

        // When fetchedAt is AFTER resetsAt, clears resetsAt without marking reset_pending
        val postResetFetch = applyElapsedQuotaResets(listOf(windows[0]), fetchedAfterReset, nowMs)
        assertEquals(ProtocolConstants.QUOTA_WINDOW_OK, postResetFetch[0].status)
        assertNull(postResetFetch[0].notReadSince)
        assertNull(postResetFetch[0].resetsAt)
        assertTrue(postResetFetch[0].hasPercent)
        assertEquals(35.0, postResetFetch[0].remainingPercent, 1e-9)

        // When fetchedAt is null/blank, elapsed reset flips to reset_pending
        val nilFetched = applyElapsedQuotaResets(listOf(windows[0]), null, nowMs)
        assertEquals(ProtocolConstants.QUOTA_WINDOW_RESET_PENDING, nilFetched[0].status)
        assertEquals(elapsedResetIso, nilFetched[0].notReadSince)

        // Remaining percent helper never fabricates 100% for exhausted 0/0 windows
        assertEquals(
            0.0,
            resolveQuotaRemainingPercent(
                UsageQuotaWindow(hasPercent = true, remainingPercent = 0.0, usedPercent = 0.0),
                isResetPending = false,
            ),
            1e-9,
        )
        assertEquals(
            64.0,
            resolveQuotaRemainingPercent(
                UsageQuotaWindow(hasPercent = true, remainingPercent = 0.0, usedPercent = 36.0),
                isResetPending = false,
            ),
            1e-9,
        )
        assertEquals(
            100.0,
            resolveQuotaRemainingPercent(
                UsageQuotaWindow(hasPercent = true, remainingPercent = 100.0, usedPercent = 0.0),
                isResetPending = false,
            ),
            1e-9,
        )
        assertEquals(
            0.0,
            resolveQuotaRemainingPercent(
                UsageQuotaWindow(hasPercent = true, remainingPercent = 75.0),
                isResetPending = true,
            ),
            1e-9,
        )
    }

    @Test
    fun `formatQuotaRelativeAge matches Desktop across en-US and zh-CN buckets`() {
        val nowMs = 1_765_843_200_000L // 2026-12-16T00:00:00Z
        val minMs = 60_000L
        val hourMs = 3_600_000L
        val dayMs = 86_400_000L

        val vectors = listOf(
            Triple(io.github.xinghe98.skein.platform.IsoTimeParser.formatEpochMillis(nowMs + 5_000L), "Just now", "刚刚"),
            Triple(io.github.xinghe98.skein.platform.IsoTimeParser.formatEpochMillis(nowMs - 25_000L), "Just now", "刚刚"),
            Triple(io.github.xinghe98.skein.platform.IsoTimeParser.formatEpochMillis(nowMs - 3L * minMs), "3m ago", "3分钟前"),
            Triple(io.github.xinghe98.skein.platform.IsoTimeParser.formatEpochMillis(nowMs - 2L * hourMs), "2h ago", "2小时前"),
            Triple(io.github.xinghe98.skein.platform.IsoTimeParser.formatEpochMillis(nowMs - 2L * dayMs), "2d ago", "2天前"),
        )
        vectors.forEach { (iso, expectedEn, expectedZh) ->
            assertEquals("en-US for $iso", expectedEn, formatQuotaRelativeAge(iso, nowMs, "en-US"))
            assertEquals("zh-CN for $iso", expectedZh, formatQuotaRelativeAge(iso, nowMs, "zh-CN"))
        }

        assertEquals("", formatQuotaRelativeAge(null, nowMs, "en-US"))
        assertEquals("", formatQuotaRelativeAge("", nowMs, "zh-CN"))
        assertEquals("", formatQuotaRelativeAge("invalid-ts", nowMs, "en-US"))
    }

    @Test
    fun `partitionUsageQuotaEntries separates active ledger rail and explicit notices`() {
        val visible = listOf(
            UsageQuotaEntry(
                id = "h1:codex",
                harness = ProtocolConstants.HARNESS_CODEX,
                status = ProtocolConstants.QUOTA_STATUS_READY,
                windows = listOf(UsageQuotaWindow(id = "5h", hasPercent = true, remainingPercent = 64.0)),
            ),
            UsageQuotaEntry(
                id = "h1:agy-loading",
                harness = ProtocolConstants.HARNESS_AGY,
                status = ProtocolConstants.QUOTA_STATUS_LOADING,
                windows = emptyList(),
            ),
            UsageQuotaEntry(
                id = "h1:omp-stale-with-error",
                harness = ProtocolConstants.HARNESS_OMP,
                status = ProtocolConstants.QUOTA_STATUS_ERROR,
                windows = listOf(UsageQuotaWindow(id = "5h", hasPercent = true, remainingPercent = 40.0)),
            ),
            UsageQuotaEntry(
                id = "h1:omp-auth",
                harness = ProtocolConstants.HARNESS_OMP,
                status = ProtocolConstants.QUOTA_STATUS_AUTH_REQUIRED,
                windows = emptyList(),
            ),
            UsageQuotaEntry(
                id = "h1:agy-error",
                harness = ProtocolConstants.HARNESS_AGY,
                status = ProtocolConstants.QUOTA_STATUS_ERROR,
                windows = emptyList(),
            ),
            UsageQuotaEntry(
                id = "h1:droid-unsupported",
                harness = ProtocolConstants.HARNESS_DROID,
                status = ProtocolConstants.QUOTA_STATUS_UNSUPPORTED,
                windows = emptyList(),
            ),
            UsageQuotaEntry(
                id = "h1:codex-unavailable",
                harness = ProtocolConstants.HARNESS_CODEX,
                status = ProtocolConstants.QUOTA_STATUS_UNAVAILABLE,
                windows = emptyList(),
            ),
        )

        val partitioned = partitionUsageQuotaEntries(visible)
        assertEquals(
            listOf("h1:codex", "h1:agy-loading", "h1:omp-stale-with-error"),
            partitioned.active.map { it.id },
        )
        assertEquals(
            listOf("h1:omp-auth", "h1:agy-error"),
            partitioned.rail.map { it.id },
        )
        assertEquals(
            listOf("h1:droid-unsupported", "h1:codex-unavailable"),
            partitioned.notices.map { it.id },
        )

        // Group localization & CLI login command helpers
        assertEquals("Gemini Models", resolveQuotaGroupLabel("Gemini Models", "en-US"))
        assertEquals("Gemini 模型", resolveQuotaGroupLabel("Gemini Models", "zh-CN"))
        assertEquals("Claude & GPT Models", resolveQuotaGroupLabel("Claude and GPT models", "en-US"))
        assertEquals("Claude 与 GPT 模型", resolveQuotaGroupLabel("Claude and GPT models", "zh-CN"))
        assertEquals("Claude 与 GPT 模型", resolveQuotaGroupLabel("Claude & GPT Models", "zh-CN"))
        assertEquals("Standard", resolveQuotaGroupLabel("Standard", "en-US"))
        assertEquals("标准模型", resolveQuotaGroupLabel("Standard", "zh-CN"))
        assertEquals("Droid Core", resolveQuotaGroupLabel("Droid Core", "en-US"))
        assertEquals("Droid Core", resolveQuotaGroupLabel("Droid Core", "zh-CN"))
        assertEquals("Custom Pool", resolveQuotaGroupLabel("Custom Pool", "zh-CN"))

        assertEquals("codex login", quotaAuthLoginCommand(ProtocolConstants.HARNESS_CODEX))
        assertEquals("agy login", quotaAuthLoginCommand(ProtocolConstants.HARNESS_AGY))
        assertEquals("omp login", quotaAuthLoginCommand(ProtocolConstants.HARNESS_OMP))
        assertEquals("droid", quotaAuthLoginCommand(ProtocolConstants.HARNESS_DROID))
        assertEquals("", quotaAuthLoginCommand(ProtocolConstants.HARNESS_OPENCODE))
    }

    @Test
    fun `all subscription quota i18n keys resolve in both en-US and zh-CN`() {
        val keys = listOf(
            SkeinStr.usage_quota_section_title,
            SkeinStr.usage_quota_provenance,
            SkeinStr.usage_quota_refresh_btn,
            SkeinStr.usage_quota_refreshing,
            SkeinStr.usage_quota_loading,
            SkeinStr.usage_quota_stale_badge,
            SkeinStr.usage_quota_stale_with_age,
            SkeinStr.usage_quota_live_badge,
            SkeinStr.usage_quota_left_pct,
            SkeinStr.usage_quota_unit_left,
            SkeinStr.usage_quota_exhausted,
            SkeinStr.usage_quota_unlimited,
            SkeinStr.usage_quota_reset_in,
            SkeinStr.usage_quota_reset_pending,
            SkeinStr.usage_quota_age_just_now,
            SkeinStr.usage_quota_age_minutes,
            SkeinStr.usage_quota_age_hours,
            SkeinStr.usage_quota_age_days,
            SkeinStr.usage_quota_group_gemini,
            SkeinStr.usage_quota_group_claude_gpt,
            SkeinStr.usage_quota_group_standard,
            SkeinStr.usage_quota_group_droid_core,
            SkeinStr.usage_quota_window_5h,
            SkeinStr.usage_quota_window_weekly,
            SkeinStr.usage_quota_window_monthly,
            SkeinStr.usage_quota_window_spend,
            SkeinStr.usage_quota_status_auth_required,
            SkeinStr.usage_quota_status_not_signed_in,
            SkeinStr.usage_quota_rail_collapsed_one,
            SkeinStr.usage_quota_rail_collapsed,
            SkeinStr.usage_quota_copy_cmd,
            SkeinStr.usage_quota_copied_cmd,
            SkeinStr.usage_quota_retry,
            SkeinStr.usage_quota_auth_hint_codex,
            SkeinStr.usage_quota_auth_hint_agy,
            SkeinStr.usage_quota_auth_hint_omp,
            SkeinStr.usage_quota_auth_hint_generic,
            SkeinStr.usage_quota_status_unsupported,
            SkeinStr.usage_quota_unsupported_body,
            SkeinStr.usage_quota_status_unavailable,
            SkeinStr.usage_quota_unavailable_body,
            SkeinStr.usage_quota_status_error,
            SkeinStr.usage_quota_stale_read_error,
            SkeinStr.usage_quota_error_prefix,
            SkeinStr.usage_quota_credits_balance,
            SkeinStr.usage_quota_credits_unlimited,
            SkeinStr.usage_quota_reset_credits,
            SkeinStr.usage_quota_unsupported_footnote,
            SkeinStr.usage_quota_empty_windows,
            SkeinStr.usage_quota_drawer_btn,
            SkeinStr.usage_quota_drawer_cd,
            SkeinStr.usage_quota_filter_active,
            SkeinStr.usage_quota_show_all,
            SkeinStr.usage_quota_empty,
        )
        assertEquals(54, keys.size)
        keys.forEach { key ->
            val en = SkeinStringCatalog.raw("en-US", key)
            val zh = SkeinStringCatalog.raw("zh-CN", key)
            assertTrue("Missing en-US value for $key", en.isNotBlank() && en != key)
            assertTrue("Missing zh-CN value for $key", zh.isNotBlank() && zh != key)
        }
        assertEquals("64% left", SkeinStringCatalog.resolve("en-US", SkeinStr.usage_quota_left_pct, "64"))
        assertEquals("剩余 64%", SkeinStringCatalog.resolve("zh-CN", SkeinStr.usage_quota_left_pct, "64"))
        assertEquals("Cached · 5m ago", SkeinStringCatalog.resolve("en-US", SkeinStr.usage_quota_stale_with_age, "5m ago"))
        assertEquals("缓存 · 5分钟前", SkeinStringCatalog.resolve("zh-CN", SkeinStr.usage_quota_stale_with_age, "5分钟前"))
        assertEquals("Copied codex login", SkeinStringCatalog.resolve("en-US", SkeinStr.usage_quota_copied_cmd, "codex login"))
        assertEquals("已复制 codex login", SkeinStringCatalog.resolve("zh-CN", SkeinStr.usage_quota_copied_cmd, "codex login"))
        assertEquals("Filtered: Codex", SkeinStringCatalog.resolve("en-US", SkeinStr.usage_quota_filter_active, "Codex"))
        assertEquals("当前筛选：Codex", SkeinStringCatalog.resolve("zh-CN", SkeinStr.usage_quota_filter_active, "Codex"))
    }
}
