package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.LocalPresenterRules
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.protocol.ActivityItem
import io.github.xinghe98.skein.protocol.ActivitySummaryFallback
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.HarnessInfo
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.ModelInfo
import io.github.xinghe98.skein.protocol.ModelRoleConfig
import io.github.xinghe98.skein.protocol.ModelRoleRules
import io.github.xinghe98.skein.protocol.ModelRoleTarget
import io.github.xinghe98.skein.protocol.PeerMessage
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.ResolvedModelRole
import io.github.xinghe98.skein.protocol.RolesListResult
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.SidebarGroupingFallback
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.SubagentCollab
import io.github.xinghe98.skein.protocol.SubagentCollabFallback
import io.github.xinghe98.skein.protocol.SubagentRunMeta
import io.github.xinghe98.skein.protocol.SubagentTelemetry
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.TokenUsage
import io.github.xinghe98.skein.protocol.WorkLogPayload
import io.github.xinghe98.skein.protocol.WorktreeInfo
import io.github.xinghe98.skein.protocol.canonicalHarnessKind
import io.github.xinghe98.skein.protocol.effectiveLastTurnHarness
import io.github.xinghe98.skein.protocol.sessionDisplayHarnesses
import io.github.xinghe98.skein.ui.screens.sessionHarnessStackWidth
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.state.DetailRoute
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SettingsCategory
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.toUiActions
import io.github.xinghe98.skein.ui.components.formatCollabConfigMeta
import io.github.xinghe98.skein.ui.components.formatSubagentCostText
import io.github.xinghe98.skein.ui.components.formatSubagentTokensSummary
import io.github.xinghe98.skein.ui.components.orderWhereWorktrees
import io.github.xinghe98.skein.ui.screens.ROLE_PICKER_TAB_STARRED
import io.github.xinghe98.skein.ui.screens.TimelineDisplayItem
import io.github.xinghe98.skein.ui.screens.buildInterleavedTimelineItems
import io.github.xinghe98.skein.ui.screens.buildStructuredRoleCatalog
import io.github.xinghe98.skein.ui.screens.filterRoleCatalogModels
import io.github.xinghe98.skein.ui.screens.reconcileRoleEffort
import io.github.xinghe98.skein.ui.screens.resolveAvailableRoleEfforts
import io.github.xinghe98.skein.ui.screens.resolveRoleModelDisplayName
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.encodeToString
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class ModelRolesAndSubagentTelemetryParityTest {

    @Test
    fun `ProtocolModels roundtrip ResolvedModelRole, ModelRoleConfig, Session fields, and SubagentTelemetry`() {
        val cfg = ModelRoleConfig(
            harness = ProtocolConstants.HARNESS_CODEX,
            model = "gpt-5.3-codex",
            effort = "high",
            accessMode = ProtocolConstants.ACCESS_PLAN,
            whenHint = "Use for patch verification",
            ephemeral = true,
            fallback = listOf(ModelRoleTarget(harness = ProtocolConstants.HARNESS_OMP, model = "claude-sonnet-4", effort = "medium")),
        )
        val encodedCfg = ProtocolJson.encodeToString(cfg)
        assertTrue(encodedCfg.contains("\"when\":\"Use for patch verification\""))
        assertTrue(encodedCfg.contains("\"access_mode\":\"plan\""))
        val decodedCfg = ProtocolJson.decodeFromString<ModelRoleConfig>(encodedCfg)
        assertEquals(cfg, decodedCfg)

        val rawRoles = """
            {
              "roles": [
                {
                  "name": "review",
                  "builtin": true,
                  "configured": true,
                  "target": {"harness": "codex", "model": "gpt-5.3-codex", "effort": "high"},
                  "effective_target": {"harness": "omp", "model": "claude-sonnet-4", "effort": "medium"},
                  "fallback": [{"harness": "omp", "model": "claude-sonnet-4", "effort": "medium"}],
                  "fallback_used": true,
                  "available": true,
                  "access_mode": "plan",
                  "when": "Security review",
                  "ephemeral": true
                }
              ]
            }
        """.trimIndent()
        val rolesList = ProtocolJson.decodeFromString<RolesListResult>(rawRoles)
        assertEquals(1, rolesList.roles.size)
        val role = rolesList.roles.first()
        assertEquals("review", role.name)
        assertTrue(role.fallbackUsed)
        assertEquals("omp", role.effectiveTarget.harness)
        assertEquals("Security review", role.whenHint)
        assertTrue(role.ephemeral)

        // Legacy session JSON without new fields deserializes with safe defaults
        val legacySession = ProtocolJson.decodeFromString<Session>("""{"id":"s-1","harness":"omp","title":"Old"}""")
        assertEquals("", legacySession.role)
        assertFalse(legacySession.ephemeral)
        assertEquals("", legacySession.lastTurnHarness)

        val modernSession = ProtocolJson.decodeFromString<Session>(
            """{"id":"s-2","harness":"omp","last_turn_harness":"codex","role":"review","ephemeral":true}""",
        )
        assertEquals("codex", modernSession.lastTurnHarness)
        assertEquals("review", modernSession.role)
        assertTrue(modernSession.ephemeral)

        val rawCollab = """
            {
              "kind": "assignment",
              "child_session_id": "sess-child-1",
              "role": "review",
              "harness": "codex",
              "model_display": "gpt-5.3-codex",
              "effort": "high",
              "ephemeral": true,
              "metrics": {
                "cost_usd": 0.0042,
                "cost_source": "estimated",
                "tokens_per_sec": 84.2,
                "throughput_tier": "fast",
                "total_tokens": 5800,
                "input_tokens": 4200,
                "output_tokens": 310,
                "reasoning_tokens": 90,
                "cached_tokens": 1200,
                "duration_ms": 4200,
                "active_stream_ms": 3600,
                "ttft_ms": 380
              }
            }
        """.trimIndent()
        val collab = ProtocolJson.decodeFromString<SubagentCollab>(rawCollab)
        assertEquals("sess-child-1", collab.childSessionId)
        assertEquals("review", collab.role)
        assertEquals("codex", collab.harness)
        assertEquals("gpt-5.3-codex", collab.modelDisplay)
        assertEquals("high", collab.effort)
        assertTrue(collab.ephemeral)
        assertNotNull(collab.metrics)
        assertEquals(0.0042, collab.metrics!!.costUsd, 1e-9)
        assertEquals("fast", collab.metrics!!.throughputTier)
        assertEquals(380L, collab.metrics!!.ttftMs)
    }

    @Test
    fun `SidebarGroupingFallback filters ephemeral sessions across all 6 modes and computes effectiveLastTurnHarness`() {
        val normalSession = Session(
            id = "sess-regular",
            projectId = "proj-1",
            hostId = "host-1",
            title = "Regular feature work",
            harness = ProtocolConstants.HARNESS_OMP,
            lastTurnHarness = ProtocolConstants.HARNESS_CODEX,
            status = ProtocolConstants.SESSION_RUNNING,
            updatedAt = "2026-12-03T10:00:00Z",
        )
        val fallbackHarnessSession = Session(
            id = "sess-fallback-harness",
            projectId = "proj-1",
            hostId = "host-1",
            title = "Single harness session",
            harness = ProtocolConstants.HARNESS_AGY,
            lastTurnHarness = "",
            status = ProtocolConstants.SESSION_IDLE,
            updatedAt = "2026-12-03T09:00:00Z",
        )
        val ephemeralSession = Session(
            id = "sess-ephemeral-subagent",
            projectId = "proj-1",
            hostId = "host-1",
            title = "Ephemeral review subagent",
            harness = ProtocolConstants.HARNESS_CODEX,
            role = ProtocolConstants.ROLE_BUILTIN_REVIEW,
            ephemeral = true,
            status = ProtocolConstants.SESSION_RUNNING,
            pinned = true,
            updatedAt = "2026-12-03T11:00:00Z",
        )

        assertEquals(ProtocolConstants.HARNESS_CODEX, effectiveLastTurnHarness(normalSession))
        assertEquals(ProtocolConstants.HARNESS_AGY, effectiveLastTurnHarness(fallbackHarnessSession))
        assertEquals(ProtocolConstants.HARNESS_CODEX, SidebarGroupingFallback.effectiveLastTurnHarness(normalSession))

        val multiHarnessSession = normalSession.copy(
            harness = ProtocolConstants.HARNESS_AGY,
            lastTurnHarness = ProtocolConstants.HARNESS_AGY,
            usedHarnesses = listOf("factory", "antigravity", ProtocolConstants.HARNESS_CODEX),
        )
        assertEquals(
            listOf(ProtocolConstants.HARNESS_AGY, ProtocolConstants.HARNESS_DROID, ProtocolConstants.HARNESS_CODEX),
            sessionDisplayHarnesses(multiHarnessSession, listOf(ProtocolConstants.HARNESS_DROID)),
        )
        assertEquals(ProtocolConstants.HARNESS_DROID, canonicalHarnessKind("factory"))
        assertEquals(ProtocolConstants.HARNESS_AGY, canonicalHarnessKind("antigravity"))
        assertEquals(15f, sessionHarnessStackWidth(1).value)
        assertEquals(26f, sessionHarnessStackWidth(2).value)
        assertEquals(36f, sessionHarnessStackWidth(3).value)
        assertEquals(36f, sessionHarnessStackWidth(5).value)

        val snap = StateSnapshot(
            hosts = listOf(HostState(host = HostInfo(id = "host-1", name = "devbox", connected = true))),
            projects = listOf(Project(id = "proj-1", hostId = "host-1", name = "skein")),
            sessions = mapOf(
                normalSession.id to normalSession,
                fallbackHarnessSession.id to fallbackHarnessSession,
                ephemeralSession.id to ephemeralSession,
            ),
        )

        SessionGroupMode.entries.forEach { mode ->
            val groups = SidebarGroupingFallback.groupSessions(snap, mode, SessionSortOrder.UPDATED, "")
            val allIds = groups.flatMap { it.sessionIds }
            assertFalse("Ephemeral session must be excluded in mode $mode", ephemeralSession.id in allIds)
            assertTrue("Regular session must appear in mode $mode", normalSession.id in allIds)
            assertTrue("Fallback session must appear in mode $mode", fallbackHarnessSession.id in allIds)
        }
    }

    @Test
    fun `SubagentCollabFallback projects SubagentRunMeta telemetry and enriches native subagents`() {
        val wl = WorkLogPayload(
            entryId = "wl-sub-1",
            turnId = "turn-1",
            kind = "subagent",
            title = "Security Audit",
            summary = "Auditing handshake verification",
            status = "done",
            subagent = SubagentRunMeta(
                childSessionId = "sess-child-42",
                role = "review",
                harness = ProtocolConstants.HARNESS_CODEX,
                model = "gpt-5.3-codex",
                reasoningEffort = "high",
                ephemeral = true,
                prompt = "Audit TLS verification paths.",
                finalReply = "All checks passed with constant-time compare.",
                durationMs = 4200L,
                activeStreamMs = 3600L,
                ttftMs = 380L,
                tokensPerSec = 84.24,
                usage = TokenUsage(
                    inputTokens = 4200L,
                    outputTokens = 310L,
                    reasoningTokens = 90L,
                    cachedTokens = 1200L,
                    costUsd = 0.0042,
                    costSource = ProtocolConstants.USAGE_COST_SOURCE_ESTIMATED,
                ),
            ),
        )

        val summary = ActivitySummaryFallback.summarize(toolCalls = emptyList(), workLog = listOf(wl))
        assertEquals(1, summary.subagentCount)
        val item = summary.subagentItems().single()
        assertEquals(4200L, item.durationMs)
        val collab = item.collab
        assertNotNull(collab)
        assertEquals("sess-child-42", collab!!.childSessionId)
        assertEquals("review", collab.role)
        assertEquals(ProtocolConstants.HARNESS_CODEX, collab.harness)
        assertEquals("gpt-5.3-codex", collab.modelDisplay)
        assertEquals("high", collab.effort)
        assertTrue(collab.ephemeral)
        assertEquals("review · gpt-5.3-codex · high", formatCollabConfigMeta(collab))

        val metrics = collab.metrics
        assertNotNull(metrics)
        assertEquals(0.0042, metrics!!.costUsd, 1e-9)
        assertEquals("~$0.0042", formatSubagentCostText(metrics))
        assertEquals(84.2, metrics.tokensPerSec, 1e-9)
        assertEquals("fast", metrics.throughputTier)
        assertEquals(380L, metrics.ttftMs)

        val tokEn = formatSubagentTokensSummary(metrics, "en-US")
        assertTrue(tokEn.contains("tok"))
        assertTrue(tokEn.contains("in"))
        assertTrue(tokEn.contains("out"))
        assertTrue(tokEn.contains("cached"))
        // Codex folds reasoning tokens into output_tokens so reasoning bucket is 0 and omitted
        assertFalse(tokEn.contains("reasoning"))

        // Non-Codex harnesses (e.g. OMP/AGY) keep reasoning tokens distinct and display them when > 0
        val ompMetrics = SubagentCollabFallback.buildSubagentTelemetry(
            wl.subagent!!.copy(
                harness = ProtocolConstants.HARNESS_OMP,
                usage = wl.subagent!!.usage!!.copy(cacheWriteTokens = 250L),
            ),
        )
        assertNotNull(ompMetrics)
        val ompSummary = formatSubagentTokensSummary(ompMetrics, "en-US")
        assertTrue(ompSummary.contains("reasoning"))
        assertTrue("Non-zero cache_write tokens must be included in breakdown: $ompSummary", ompSummary.contains("Cache write"))

        // Anti-fake-data checks: zero cost / empty metrics never fabricate $0.00
        assertEquals("", formatSubagentCostText(null))
        assertEquals("", formatSubagentCostText(SubagentTelemetry(costUsd = 0.0, costSource = "reported")))
        assertEquals("", formatSubagentTokensSummary(SubagentTelemetry(totalTokens = 0L), "en-US"))

        // Enrich native subagent lacking explicit SubagentRunMeta with parent context
        val nativeItem = ActivityItem(
            id = "tc-native",
            category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
            collab = SubagentCollab(
                kind = ProtocolConstants.COLLAB_KIND_ASSIGNMENT,
                modelCode = "same",
            ),
        )
        val enriched = SubagentCollabFallback.enrichContext(
            items = listOf(nativeItem),
            sessionHarness = ProtocolConstants.HARNESS_OMP,
            sessionModel = "claude-sonnet-4",
            sessionEffort = "high",
        )
        assertEquals(ProtocolConstants.HARNESS_OMP, enriched.single().collab?.harness)
        assertEquals("claude-sonnet-4", enriched.single().collab?.modelDisplay)
        assertEquals("high", enriched.single().collab?.effort)
    }

    @Test
    fun `ModelRoleRules validates slugs, structured harnesses, defaults, and fallback resolution`() {
        assertTrue(ModelRoleRules.isValidRoleName("default"))
        assertTrue(ModelRoleRules.isValidRoleName("sec_audit-1"))
        assertFalse(ModelRoleRules.isValidRoleName(""))
        assertFalse(ModelRoleRules.isValidRoleName("-bad"))
        assertFalse(ModelRoleRules.isValidRoleName("bad space"))
        assertFalse(ModelRoleRules.isValidRoleName("a".repeat(33)))

        assertTrue(ModelRoleRules.isStructuredHarness(ProtocolConstants.HARNESS_CODEX))
        assertTrue(ModelRoleRules.isStructuredHarness(ProtocolConstants.HARNESS_DROID))
        assertFalse(ModelRoleRules.isStructuredHarness(ProtocolConstants.HARNESS_PTY))

        assertEquals(
            listOf(
                ProtocolConstants.ROLE_BUILTIN_DEFAULT,
                ProtocolConstants.ROLE_BUILTIN_TASK,
                ProtocolConstants.ROLE_BUILTIN_REVIEW,
                ProtocolConstants.ROLE_BUILTIN_PLAN,
            ),
            ModelRoleRules.builtinRoleNames,
        )
        assertEquals(ProtocolConstants.ROLE_BUILTIN_TASK, ModelRoleRules.canonicalRoleName("fast"))
        assertEquals(ProtocolConstants.ROLE_BUILTIN_TASK, ModelRoleRules.canonicalRoleName("  FAST "))
        assertEquals(ProtocolConstants.ROLE_BUILTIN_TASK, ModelRoleRules.canonicalRoleName("task"))
        assertTrue(ModelRoleRules.isBuiltinRole("task"))
        assertTrue(ModelRoleRules.isBuiltinRole("fast"))

        assertFalse(ModelRoleRules.defaultRoleEphemeral("default"))
        assertTrue(ModelRoleRules.defaultRoleEphemeral("plan"))
        assertTrue(ModelRoleRules.defaultRoleEphemeral("task"))
        assertTrue(ModelRoleRules.defaultRoleEphemeral("fast"))
        assertTrue(ModelRoleRules.defaultRoleEphemeral("review"))
        assertTrue(ModelRoleRules.defaultRoleEphemeral("custom_worker"))

        val harnesses = listOf(
            HarnessInfo(kind = ProtocolConstants.HARNESS_CODEX, available = false),
            HarnessInfo(
                kind = ProtocolConstants.HARNESS_OMP,
                available = true,
                catalogStatus = "ready",
                models = listOf(ModelInfo(id = "claude-sonnet-4", efforts = listOf("low", "medium", "high"))),
            ),
        )
        val resolved = ModelRoleRules.resolveRoles(
            configs = mapOf(
                "review" to ModelRoleConfig(
                    harness = ProtocolConstants.HARNESS_CODEX,
                    model = "gpt-5.3-codex",
                    fallback = listOf(ModelRoleTarget(harness = ProtocolConstants.HARNESS_OMP, model = "claude-sonnet-4")),
                ),
                "bad_model" to ModelRoleConfig(
                    harness = ProtocolConstants.HARNESS_OMP,
                    model = "nonexistent-model",
                ),
                "bad_effort" to ModelRoleConfig(
                    harness = ProtocolConstants.HARNESS_OMP,
                    model = "claude-sonnet-4",
                    effort = "xhigh",
                ),
                "offline_only" to ModelRoleConfig(
                    harness = ProtocolConstants.HARNESS_CODEX,
                    model = "gpt-5.3-codex",
                ),
            ),
            harnesses = harnesses,
        )
        val defaultSlot = resolved.first { it.name == "default" }
        assertFalse(defaultSlot.configured)
        assertEquals(ProtocolConstants.ROLE_UNAVAILABLE_NOT_CONFIGURED, defaultSlot.unavailableReason)

        val review = resolved.first { it.name == "review" }
        assertTrue(review.configured)
        assertTrue(review.available)
        assertTrue(review.fallbackUsed)
        assertEquals(ProtocolConstants.HARNESS_OMP, review.effectiveTarget.harness)

        val badModel = resolved.first { it.name == "bad_model" }
        assertFalse(badModel.available)
        assertEquals(ProtocolConstants.ROLE_UNAVAILABLE_MODEL_NOT_FOUND, badModel.unavailableReason)

        val badEffort = resolved.first { it.name == "bad_effort" }
        assertFalse(badEffort.available)
        assertEquals(ProtocolConstants.ROLE_UNAVAILABLE_EFFORT_UNSUPPORTED, badEffort.unavailableReason)

        val offlineOnly = resolved.first { it.name == "offline_only" }
        assertFalse(offlineOnly.available)
        assertEquals(ProtocolConstants.ROLE_UNAVAILABLE_HARNESS_UNAVAILABLE, offlineOnly.unavailableReason)
    }

    @Test
    fun `ModelRoleRules and DemoPreviewBridgeClient transparently migrate legacy fast alias to task with task precedence`() =
        runTest(UnconfinedTestDispatcher()) {
        val harnesses = listOf(
            HarnessInfo(
                kind = ProtocolConstants.HARNESS_AGY,
                available = true,
                catalogStatus = "ready",
                models = listOf(
                    ModelInfo(id = "gemini-2.5-flash", displayName = "Gemini 2.5 Flash", efforts = listOf("low", "medium")),
                ),
            ),
            HarnessInfo(
                kind = ProtocolConstants.HARNESS_OMP,
                available = true,
                catalogStatus = "ready",
                models = listOf(
                    ModelInfo(id = "claude-haiku-4-5", displayName = "Claude Haiku 4.5", efforts = listOf("low")),
                ),
            ),
        )

        // Legacy-only "fast" config migrates transparently to built-in "task" slot.
        val migrated = ModelRoleRules.resolveRoles(
            configs = mapOf(
                "fast" to ModelRoleConfig(
                    harness = ProtocolConstants.HARNESS_AGY,
                    model = "gemini-2.5-flash",
                    effort = "low",
                    whenHint = "Routine edits",
                ),
            ),
            harnesses = harnesses,
        )
        assertTrue(migrated.none { it.name == "fast" })
        val taskFromLegacy = migrated.first { it.name == ProtocolConstants.ROLE_BUILTIN_TASK }
        assertTrue(taskFromLegacy.builtin)
        assertTrue(taskFromLegacy.configured)
        assertTrue(taskFromLegacy.available)
        assertEquals(ProtocolConstants.HARNESS_AGY, taskFromLegacy.target.harness)
        assertEquals("gemini-2.5-flash", taskFromLegacy.target.model)

        // Explicit "task" takes precedence over legacy "fast" regardless of map order.
        val withPrecedence = ModelRoleRules.resolveRoles(
            configs = linkedMapOf(
                "fast" to ModelRoleConfig(harness = ProtocolConstants.HARNESS_AGY, model = "gemini-2.5-flash"),
                "task" to ModelRoleConfig(harness = ProtocolConstants.HARNESS_OMP, model = "claude-haiku-4-5"),
            ),
            harnesses = harnesses,
        )
        val winningTask = withPrecedence.first { it.name == ProtocolConstants.ROLE_BUILTIN_TASK }
        assertEquals(ProtocolConstants.HARNESS_OMP, winningTask.target.harness)
        assertEquals("claude-haiku-4-5", winningTask.target.model)
        assertTrue(withPrecedence.none { it.name == "fast" })

        // toConfigMap also canonicalizes legacy "fast" resolved rows to "task".
        val normalizedMap = ModelRoleRules.toConfigMap(
            listOf(
                ResolvedModelRole(
                    name = "fast",
                    builtin = true,
                    configured = true,
                    target = ModelRoleTarget(harness = ProtocolConstants.HARNESS_AGY, model = "gemini-2.5-flash"),
                ),
            ),
        )
        assertFalse(normalizedMap.containsKey("fast"))
        assertTrue(normalizedMap.containsKey(ProtocolConstants.ROLE_BUILTIN_TASK))

        // DemoPreviewBridgeClient migrates legacy "fast" payload to canonical "task".
        val demoClient = DemoPreviewBridgeClient()
        val hostId = demoClient.state.value.snapshot.hosts.first().host.id
        val saved = demoClient.setRoles(
            hostId = hostId,
            roles = mapOf(
                "fast" to ModelRoleConfig(
                    harness = ProtocolConstants.HARNESS_OMP,
                    model = "claude-sonnet-4",
                    effort = "low",
                ),
            ),
        ).getOrThrow()
        assertTrue(saved.none { it.name == "fast" })
        val savedTask = saved.first { it.name == ProtocolConstants.ROLE_BUILTIN_TASK }
        assertTrue(savedTask.configured)
        assertEquals(ProtocolConstants.HARNESS_OMP, savedTask.target.harness)
        assertEquals("claude-sonnet-4", savedTask.target.model)
    }

    @Test
    fun `Role model picker helpers resolve display names, dynamic efforts, effort reconciliation, and cross-harness search`() {
        val harnesses = listOf(
            HarnessInfo(
                kind = ProtocolConstants.HARNESS_CODEX,
                displayName = "Codex",
                available = true,
                catalogStatus = "ready",
                models = listOf(
                    ModelInfo(
                        id = "gpt-5.3-codex",
                        displayName = "GPT-5.3 Codex",
                        provider = "openai",
                        efforts = listOf("low", "medium", "high", "xhigh"),
                    ),
                ),
            ),
            HarnessInfo(
                kind = ProtocolConstants.HARNESS_OMP,
                displayName = "Oh-My-Pi",
                available = true,
                catalogStatus = "ready",
                models = listOf(
                    ModelInfo(
                        id = "claude-sonnet-4",
                        displayName = "Claude Sonnet 4",
                        provider = "anthropic",
                        efforts = listOf("low", "medium", "high"),
                    ),
                    ModelInfo(
                        id = "deepseek-chat",
                        displayName = "DeepSeek V3",
                        provider = "deepseek",
                        efforts = emptyList(),
                    ),
                ),
            ),
            HarnessInfo(
                kind = ProtocolConstants.HARNESS_AGY,
                displayName = "Antigravity",
                available = false,
                catalogStatus = "ready",
                models = listOf(
                    ModelInfo(
                        id = "gemini-2.5-flash",
                        displayName = "Gemini 2.5 Flash",
                        provider = "google",
                        efforts = listOf("low", "medium"),
                    ),
                ),
            ),
            HarnessInfo(
                kind = ProtocolConstants.HARNESS_PTY,
                displayName = "PTY",
                available = true,
                models = listOf(ModelInfo(id = "bash", displayName = "Bash")),
            ),
        )

        // Strictly 5 structured harnesses; PTY is never included.
        val catalog = buildStructuredRoleCatalog(harnesses)
        assertEquals(ModelRoleRules.structuredHarnessKinds, catalog.map { it.kind })
        assertTrue(catalog.none { it.kind == ProtocolConstants.HARNESS_PTY })

        // Display name resolution falls back cleanly to raw ID when uncataloged.
        assertEquals(
            "Claude Sonnet 4",
            resolveRoleModelDisplayName(catalog, ProtocolConstants.HARNESS_OMP, "claude-sonnet-4"),
        )
        assertEquals(
            "custom-legacy-id",
            resolveRoleModelDisplayName(catalog, ProtocolConstants.HARNESS_OMP, "custom-legacy-id"),
        )
        assertEquals("", resolveRoleModelDisplayName(catalog, ProtocolConstants.HARNESS_OMP, ""))

        // Dynamic efforts reflect ONLY the selected model's supported catalog efforts.
        assertEquals(
            listOf("low", "medium", "high"),
            resolveAvailableRoleEfforts(catalog, ProtocolConstants.HARNESS_OMP, "claude-sonnet-4"),
        )
        assertEquals(
            emptyList<String>(),
            resolveAvailableRoleEfforts(catalog, ProtocolConstants.HARNESS_OMP, "deepseek-chat"),
        )

        // Effort reconciliation preserves supported effort and resets unsupported effort to "".
        val sonnet = catalog.first { it.kind == ProtocolConstants.HARNESS_OMP }.models.first { it.id == "claude-sonnet-4" }
        val deepseek = catalog.first { it.kind == ProtocolConstants.HARNESS_OMP }.models.first { it.id == "deepseek-chat" }
        assertEquals("high", reconcileRoleEffort("HIGH", sonnet))
        assertEquals("", reconcileRoleEffort("xhigh", sonnet))
        assertEquals("", reconcileRoleEffort("high", deepseek))
        assertEquals("", reconcileRoleEffort("", sonnet))

        // Blank query on a specific harness tab shows only that harness's models.
        val codexOnly = filterRoleCatalogModels(
            catalog = catalog,
            activeTab = ProtocolConstants.HARNESS_CODEX,
            starredModels = setOf("omp:claude-sonnet-4"),
            searchQuery = "",
        )
        assertEquals(listOf("gpt-5.3-codex"), codexOnly.map { it.model.id })

        // Blank query on Starred tab shows starred models across harnesses.
        val starredOnly = filterRoleCatalogModels(
            catalog = catalog,
            activeTab = ROLE_PICKER_TAB_STARRED,
            starredModels = setOf("omp:claude-sonnet-4", "agy:gemini-2.5-flash"),
            searchQuery = "",
        )
        assertEquals(
            listOf("omp:claude-sonnet-4", "agy:gemini-2.5-flash"),
            starredOnly.map { "${it.harnessKind}:${it.model.id}" },
        )

        // Non-empty query searches across ALL 5 structured harnesses regardless of active tab!
        val crossDeepSeek = filterRoleCatalogModels(
            catalog = catalog,
            activeTab = ProtocolConstants.HARNESS_CODEX,
            starredModels = emptySet(),
            searchQuery = "deepseek",
        )
        assertEquals(listOf("omp:deepseek-chat"), crossDeepSeek.map { "${it.harnessKind}:${it.model.id}" })

        val crossFlash = filterRoleCatalogModels(
            catalog = catalog,
            activeTab = ProtocolConstants.HARNESS_CODEX,
            starredModels = emptySet(),
            searchQuery = "flash",
        )
        assertEquals(listOf("agy:gemini-2.5-flash"), crossFlash.map { "${it.harnessKind}:${it.model.id}" })
        assertFalse(crossFlash.single().available)
    }

    @Test
    fun `LocalPresenterRules and Where worktrees filter hidden ephemeral sessions while preserving approval escalations`() {
        val regular = Session(
            id = "sess-regular",
            projectId = "proj-1",
            worktreeId = "wt-1",
            hostId = "host-1",
            title = "Regular feature",
            harness = ProtocolConstants.HARNESS_OMP,
            lastTurnHarness = ProtocolConstants.HARNESS_CODEX,
            status = ProtocolConstants.SESSION_RUNNING,
            updatedAt = "2026-12-03T10:00:00Z",
        )
        val ephemeralRunning = Session(
            id = "sess-eph-run",
            projectId = "proj-1",
            worktreeId = "wt-1",
            hostId = "host-1",
            title = "Hidden subagent running",
            harness = ProtocolConstants.HARNESS_CODEX,
            ephemeral = true,
            status = ProtocolConstants.SESSION_RUNNING,
            updatedAt = "2026-12-03T10:05:00Z",
        )
        val ephemeralError = Session(
            id = "sess-eph-err",
            projectId = "proj-1",
            worktreeId = "wt-1",
            hostId = "host-1",
            title = "Hidden subagent errored",
            harness = ProtocolConstants.HARNESS_CODEX,
            ephemeral = true,
            status = ProtocolConstants.SESSION_ERROR,
            updatedAt = "2026-12-03T10:04:00Z",
        )
        val ephemeralApproval = Session(
            id = "sess-eph-appr",
            projectId = "proj-1",
            worktreeId = "wt-1",
            hostId = "host-1",
            title = "Escalated subagent approval",
            harness = ProtocolConstants.HARNESS_OMP,
            lastTurnHarness = ProtocolConstants.HARNESS_AGY,
            ephemeral = true,
            status = ProtocolConstants.SESSION_WAITING_APPROVAL,
            unreadApprovals = 1,
            updatedAt = "2026-12-03T10:06:00Z",
        )
        val appr = ApprovalRequest(
            approvalId = "appr-eph-1",
            sessionId = ephemeralApproval.id,
            kind = ProtocolConstants.APPROVAL_COMMAND,
            command = "rm -rf /tmp/foo",
            createdAt = "2026-12-03T10:06:00Z",
        )
        val wt = WorktreeInfo(id = "wt-1", projectId = "proj-1", name = "main", branch = "main", isMain = true)
        val snap = StateSnapshot(
            hosts = listOf(HostState(host = HostInfo(id = "host-1", name = "devbox", connected = true))),
            projects = listOf(Project(id = "proj-1", hostId = "host-1", name = "skein")),
            worktrees = mapOf("proj-1" to listOf(wt)),
            sessions = mapOf(
                regular.id to regular,
                ephemeralRunning.id to ephemeralRunning,
                ephemeralError.id to ephemeralError,
                ephemeralApproval.id to ephemeralApproval,
            ),
            approvals = mapOf(ephemeralApproval.id to listOf(appr)),
        )

        val buckets = LocalPresenterRules.buildAttentionBuckets(snap)
        val allBucketIds = (buckets.needsYou + buckets.working + buckets.ready + buckets.settled).map { it.sessionId }
        assertFalse("Running ephemeral subagent must not appear in AttentionBuckets", ephemeralRunning.id in allBucketIds)
        assertFalse("Errored ephemeral subagent must not appear in AttentionBuckets", ephemeralError.id in allBucketIds)
        assertTrue("Approval-blocked ephemeral subagent must surface in NeedsYou", buckets.needsYou.any { it.sessionId == ephemeralApproval.id })
        assertEquals(ProtocolConstants.HARNESS_CODEX, buckets.working.single { it.sessionId == regular.id }.harness)
        assertEquals(ProtocolConstants.HARNESS_AGY, buckets.needsYou.single { it.sessionId == ephemeralApproval.id }.harness)

        val live = LocalPresenterRules.computeLiveActivityState(snap)
        val liveRowIds = live.rows.map { it.sessionId }
        assertFalse("Running ephemeral subagent must not appear in LiveActivity", ephemeralRunning.id in liveRowIds)
        assertFalse("Errored ephemeral subagent must not appear in LiveActivity", ephemeralError.id in liveRowIds)
        assertTrue("Approval-blocked ephemeral subagent must appear in LiveActivity", ephemeralApproval.id in liveRowIds)
        assertEquals(1, live.pendingApprovalCount)
        assertEquals(1, live.runningSessionCount)

        // M3: Where/Worktree sheet counts only non-archived, non-ephemeral sessions
        val whereRows = orderWhereWorktrees(
            worktrees = listOf(wt),
            currentWorktreeId = wt.id,
            isDraftCreateWorktree = false,
            sessionsInProject = listOf(regular, ephemeralRunning, ephemeralError, ephemeralApproval),
        )
        assertEquals(1, whereRows.single().sharedSessionCount)
    }

    @Test
    fun `ViewModel loads and saves Model Roles via DemoPreviewBridgeClient and bilingual keys resolve`() =
        runTest(UnconfinedTestDispatcher()) {
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences().apply { setDemoMode(true) },
                liveClientFactory = { DemoPreviewBridgeClient() },
                scope = this,
            )
            val actions = vm.toUiActions()

            actions.onOpenSettingsCategory(SettingsCategory.MODEL_ROLES)
            assertEquals(
                DetailRoute.SettingsCategoryDetail(SettingsCategory.MODEL_ROLES),
                vm.uiState.value.detailRoute,
            )

            val host = vm.uiState.value.hosts.first()
            assertTrue("Demo host should have pre-seeded model roles", host.roles.size >= 5)
            assertTrue(host.roles.any { it.name == ProtocolConstants.ROLE_BUILTIN_TASK && it.builtin && it.configured })
            assertTrue(host.roles.none { it.name == ProtocolConstants.ROLE_LEGACY_FAST })

            val nextMap = ModelRoleRules.toConfigMap(host.roles)
            nextMap["docs_helper"] = ModelRoleConfig(
                harness = ProtocolConstants.HARNESS_AGY,
                model = "gemini-2.5-flash",
                effort = "low",
                whenHint = "Summarize release docs",
                ephemeral = true,
            )
            actions.onSaveModelRoles(host.host.id, nextMap)

            val updatedHost = vm.uiState.value.hosts.first { it.host.id == host.host.id }
            assertTrue(updatedHost.roles.any { it.name == "docs_helper" && !it.builtin && it.configured })
            assertFalse(vm.uiState.value.modelRolesSaving)

            // Verify key bilingual i18n strings exist in both en-US and zh-CN
            listOf(
                SkeinStr.settings_category_model_roles,
                SkeinStr.settings_roles_builtin_section,
                SkeinStr.settings_roles_custom_section,
                SkeinStr.settings_roles_desc_task,
                SkeinStr.settings_roles_pick_model,
                SkeinStr.settings_roles_pick_fallback,
                SkeinStr.settings_roles_choose_model_placeholder,
                SkeinStr.settings_roles_search_all_placeholder,
                SkeinStr.settings_roles_no_matching_models,
                SkeinStr.settings_roles_reason_effort_unsupported,
                SkeinStr.sidebar_last_turn_harness_cd,
                SkeinStr.sidebar_harness_stack_cd,
                SkeinStr.collab_telemetry_ttft,
            ).forEach { key ->
                assertTrue(SkeinStringCatalog.resolve("en-US", key, "Antigravity", "Droid").isNotBlank())
                assertTrue(SkeinStringCatalog.resolve("zh-CN", key, "Antigravity", "Droid").isNotBlank())
            }

            vm.close()
        }

    @Test
    fun `buildInterleavedTimelineItems suppresses outgoing PeerMsgSpawn for ephemeral subagent while preserving activity card, non-ephemeral spawn, and incoming child spawn`() {
        val parentSessionId = "sess-parent"
        val ephemeralChildId = "sess-child-agy-eph"
        val keepOpenChildId = "sess-child-keep-open"

        val ephemeralWorkLog = WorkLogPayload(
            entryId = "wl-sub-eph-1",
            turnId = "turn-1",
            kind = "subagent",
            title = "Cross-harness AGY Worker",
            summary = "Inspecting mobile timeline parity",
            status = "done",
            subagent = SubagentRunMeta(
                childSessionId = ephemeralChildId,
                role = "",
                harness = ProtocolConstants.HARNESS_AGY,
                model = "gemini-4-neon",
                ephemeral = true,
                prompt = "Audit timeline peer spawn deduplication.",
                finalReply = "Confirmed ephemeral spawn suppression matches Go presenter.",
            ),
        )
        val keepOpenWorkLog = WorkLogPayload(
            entryId = "wl-sub-keep-1",
            turnId = "turn-1",
            kind = "subagent",
            title = "Persistent Worker",
            summary = "Running long-lived branch task",
            status = "running",
            subagent = SubagentRunMeta(
                childSessionId = keepOpenChildId,
                role = ProtocolConstants.ROLE_BUILTIN_PLAN,
                harness = ProtocolConstants.HARNESS_CODEX,
                model = "gpt-5.3-codex",
                ephemeral = false,
                prompt = "Keep session open for follow-up.",
            ),
        )

        val outgoingEphemeralSpawn = PeerMessage(
            id = "pm-spawn-eph",
            projectId = "proj-1",
            fromSessionId = parentSessionId,
            fromTitle = "Parent Session",
            fromHarness = ProtocolConstants.HARNESS_OMP,
            toSessionId = ephemeralChildId,
            toTitle = "Cross-harness AGY Worker",
            kind = ProtocolConstants.PEER_MSG_SPAWN,
            body = "Audit timeline peer spawn deduplication.",
            deliveredSeq = 20L,
            createdAt = "2026-12-16T04:00:01Z",
        )
        val outgoingKeepOpenSpawn = PeerMessage(
            id = "pm-spawn-keep",
            projectId = "proj-1",
            fromSessionId = parentSessionId,
            fromTitle = "Parent Session",
            fromHarness = ProtocolConstants.HARNESS_OMP,
            toSessionId = keepOpenChildId,
            toTitle = "Persistent Worker",
            kind = ProtocolConstants.PEER_MSG_SPAWN,
            body = "Keep session open for follow-up.",
            deliveredSeq = 21L,
            createdAt = "2026-12-16T04:00:02Z",
        )
        val replyToSuppressedSpawn = PeerMessage(
            id = "pm-reply-eph",
            projectId = "proj-1",
            fromSessionId = ephemeralChildId,
            fromTitle = "Cross-harness AGY Worker",
            fromHarness = ProtocolConstants.HARNESS_AGY,
            toSessionId = parentSessionId,
            toTitle = "Parent Session",
            kind = ProtocolConstants.PEER_MSG_ANSWER,
            replyToId = outgoingEphemeralSpawn.id,
            body = "Done auditing timeline parity.",
            deliveredSeq = 25L,
            createdAt = "2026-12-16T04:00:05Z",
        )

        val parentTimeline = SessionTimeline(
            sessionId = parentSessionId,
            messages = listOf(
                TimelineMessage(
                    id = "msg-u-1",
                    seq = 10L,
                    turnId = "turn-1",
                    role = ProtocolConstants.ROLE_USER,
                    content = "Delegate to AGY and persistent worker",
                    timestamp = "2026-12-16T04:00:00Z",
                    harness = ProtocolConstants.HARNESS_OMP,
                ),
                TimelineMessage(
                    id = "msg-a-1",
                    seq = 30L,
                    turnId = "turn-1",
                    role = ProtocolConstants.ROLE_ASSISTANT,
                    content = "Delegated both tasks.",
                    timestamp = "2026-12-16T04:00:10Z",
                    harness = ProtocolConstants.HARNESS_OMP,
                ),
            ),
            workLog = listOf(ephemeralWorkLog, keepOpenWorkLog),
            peerMessages = listOf(outgoingEphemeralSpawn, outgoingKeepOpenSpawn, replyToSuppressedSpawn),
        )

        val parentItems = buildInterleavedTimelineItems(
            timeline = parentTimeline,
            sessionHarness = ProtocolConstants.HARNESS_OMP,
        )
        val parentPeerItems = parentItems.filterIsInstance<TimelineDisplayItem.PeerMessageItem>()
        assertFalse(
            "Outgoing PeerMsgSpawn for ephemeral subagent covered by parent WorkLog must be suppressed",
            parentPeerItems.any { it.peerMessage.id == outgoingEphemeralSpawn.id },
        )
        assertTrue(
            "Outgoing PeerMsgSpawn for non-ephemeral (--keep-open) child must be preserved",
            parentPeerItems.any { it.peerMessage.id == outgoingKeepOpenSpawn.id },
        )
        val replyItem = parentPeerItems.singleOrNull { it.peerMessage.id == replyToSuppressedSpawn.id }
        assertNotNull("Reply peer message must remain visible", replyItem)
        assertTrue(
            "peerById lookup must remain intact for replies referencing a suppressed spawn message",
            replyItem!!.replyToPreview.contains("Audit timeline peer spawn deduplication"),
        )

        val assistantBlock = parentItems.filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>().single()
        assertTrue(
            "Parent turn must keep ephemeral subagent in pinnedSubagents",
            assistantBlock.pinnedSubagents.any { it.subagent?.childSessionId == ephemeralChildId },
        )
        val subagentCollabs = assistantBlock.activitySummary?.subagentItems().orEmpty().mapNotNull { it.collab }
        val agyCollab = subagentCollabs.singleOrNull { it.childSessionId == ephemeralChildId }
        assertNotNull("Cross-harness SubagentCollab activity card must stay on parent turn", agyCollab)
        assertEquals("", agyCollab!!.role)
        assertEquals(ProtocolConstants.HARNESS_AGY, agyCollab.harness)
        assertEquals("gemini-4-neon", agyCollab.modelDisplay)
        assertTrue(agyCollab.ephemeral)

        // Parity check against LocalPresenterRules (Layer 1 Kotlin mirror)
        val presenterParentItems = LocalPresenterRules.buildInterleavedTimeline(
            timeline = parentTimeline,
            sessionHarness = ProtocolConstants.HARNESS_OMP,
        )
        val presenterParentPeerIds = presenterParentItems
            .filter { it.kind == ProtocolConstants.TIMELINE_KIND_PEER }
            .mapNotNull { it.peerMessage?.id }
        assertFalse(outgoingEphemeralSpawn.id in presenterParentPeerIds)
        assertTrue(outgoingKeepOpenSpawn.id in presenterParentPeerIds)
        assertTrue(replyToSuppressedSpawn.id in presenterParentPeerIds)

        // Child session still sees incoming PeerMsgSpawn card
        val childTimeline = SessionTimeline(
            sessionId = ephemeralChildId,
            peerMessages = listOf(outgoingEphemeralSpawn),
        )
        val childUiPeerIds = buildInterleavedTimelineItems(
            timeline = childTimeline,
            sessionHarness = ProtocolConstants.HARNESS_AGY,
        ).filterIsInstance<TimelineDisplayItem.PeerMessageItem>().map { it.peerMessage.id }
        assertEquals(listOf(outgoingEphemeralSpawn.id), childUiPeerIds)

        val childPresenterPeerIds = LocalPresenterRules.buildInterleavedTimeline(
            timeline = childTimeline,
            sessionHarness = ProtocolConstants.HARNESS_AGY,
        ).filter { it.kind == ProtocolConstants.TIMELINE_KIND_PEER }.mapNotNull { it.peerMessage?.id }
        assertEquals(listOf(outgoingEphemeralSpawn.id), childPresenterPeerIds)
    }
}
