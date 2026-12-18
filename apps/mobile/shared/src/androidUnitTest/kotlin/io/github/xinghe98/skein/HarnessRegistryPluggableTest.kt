package io.github.xinghe98.skein

import io.github.xinghe98.skein.protocol.HarnessInfo
import io.github.xinghe98.skein.protocol.HarnessRegistry
import io.github.xinghe98.skein.protocol.HarnessUpgradeState
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.ModelRoleRules
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import io.github.xinghe98.skein.protocol.SidebarGroupingFallback
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.UsageHarnessBreakdown
import io.github.xinghe98.skein.protocol.UsageQuotaEntry
import io.github.xinghe98.skein.protocol.UsageQuotasResult
import io.github.xinghe98.skein.protocol.UsageSummaryResult
import io.github.xinghe98.skein.ui.components.SkeinBrandId
import io.github.xinghe98.skein.ui.components.harnessFallbackMonogram
import io.github.xinghe98.skein.ui.components.harnessShortName
import io.github.xinghe98.skein.ui.components.resolveHarnessBrand
import io.github.xinghe98.skein.ui.components.resolveHarnessBrandOrNull
import io.github.xinghe98.skein.ui.screens.buildStructuredRoleCatalog
import io.github.xinghe98.skein.ui.screens.buildUsageHarnessFilterOptions
import io.github.xinghe98.skein.ui.screens.countInstalledCanonicalHarnesses
import io.github.xinghe98.skein.ui.screens.filterUsageQuotaEntries
import io.github.xinghe98.skein.ui.screens.harnessDisplayName
import io.github.xinghe98.skein.ui.screens.summarizeEffectiveHarnesses
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class HarnessRegistryPluggableTest {

    @Test
    fun `HarnessInfo JSON deserializes new wire metadata fields and remains backwards-compatible when omitted`() {
        val fullJson = """
            {
              "kind": "claude",
              "display_name": "Claude Code",
              "short_label": "Claude",
              "brand": "anthropic",
              "order": 60,
              "available": true,
              "version": "1.4.2",
              "binary_path": "/usr/local/bin/claude",
              "supports_quotas": true,
              "supports_upgrade": true,
              "supports_upgrade_check": true,
              "catalog_status": "ready"
            }
        """.trimIndent()

        val decoded = ProtocolJson.decodeFromString<HarnessInfo>(fullJson)
        assertEquals("claude", decoded.kind)
        assertEquals("Claude Code", decoded.displayName)
        assertEquals("Claude", decoded.shortLabel)
        assertEquals("anthropic", decoded.brand)
        assertEquals(60, decoded.order)
        assertTrue(decoded.available)
        assertEquals("1.4.2", decoded.version)
        assertEquals("/usr/local/bin/claude", decoded.binaryPath)
        assertTrue(decoded.supportsQuotas)
        assertTrue(decoded.supportsUpgrade)
        assertTrue(decoded.supportsUpgradeCheck)

        // Legacy daemon payload omitting all 6 optional descriptor metadata fields
        val legacyJson = """
            {
              "kind": "codex",
              "display_name": "Codex CLI",
              "available": true,
              "version": "0.24.0"
            }
        """.trimIndent()

        val legacy = ProtocolJson.decodeFromString<HarnessInfo>(legacyJson)
        assertEquals(ProtocolConstants.HARNESS_CODEX, legacy.kind)
        assertEquals("Codex CLI", legacy.displayName)
        assertEquals("", legacy.shortLabel)
        assertEquals("", legacy.brand)
        assertEquals(0, legacy.order)
        assertFalse(legacy.supportsQuotas)
        assertFalse(legacy.supportsUpgrade)
        assertFalse(legacy.supportsUpgradeCheck)
    }

    @Test
    fun `injecting a 6th dynamic harness surfaces it across registry, hosts, summary, brand, roles, usage, and sidebar`() {
        val claudeInfo = HarnessInfo(
            kind = "claude",
            displayName = "Claude Code",
            shortLabel = "Claude",
            brand = "anthropic",
            order = 60,
            available = true,
            version = "1.4.2",
            supportsQuotas = false,
            supportsUpgrade = true,
            supportsUpgradeCheck = true,
        )
        val aiderInfo = HarnessInfo(
            kind = "aider",
            displayName = "Aider",
            shortLabel = "Aider",
            brand = "",
            order = 0,
            available = true,
        )

        val hostAlpha = HostState(
            host = HostInfo(id = "host-alpha", name = "alpha", connected = true),
            phase = ProtocolConstants.PHASE_LIVE,
            harnesses = listOf(
                HarnessInfo(kind = ProtocolConstants.HARNESS_CODEX, available = true, version = "0.24.0"),
                HarnessInfo(kind = ProtocolConstants.HARNESS_OMP, available = true, version = "19.2.0"),
                HarnessInfo(kind = ProtocolConstants.HARNESS_PTY, available = true),
                claudeInfo,
            ),
        )
        val hostBeta = HostState(
            host = HostInfo(id = "host-beta", name = "beta", connected = true),
            phase = ProtocolConstants.PHASE_LIVE,
            harnesses = listOf(
                HarnessInfo(kind = "claude", available = false),
                HarnessInfo(kind = ProtocolConstants.HARNESS_DROID, available = true),
            ),
            harnessUpgrades = listOf(
                HarnessUpgradeState(
                    kind = "goose",
                    currentVersion = "0.9.0",
                    supportsUpgrade = true,
                    supportsCheck = true,
                ),
            ),
        )

        // 1. Registry helpers & alias normalization
        assertEquals(ProtocolConstants.HARNESS_AGY, HarnessRegistry.normalizeKind("antigravity"))
        assertEquals(ProtocolConstants.HARNESS_DROID, HarnessRegistry.normalizeKind("factory"))
        assertEquals("claude", HarnessRegistry.normalizeKind("  Claude  "))
        assertTrue(HarnessRegistry.isStructuredKind("claude"))
        assertFalse(HarnessRegistry.isStructuredKind(ProtocolConstants.HARNESS_PTY))
        assertFalse(HarnessRegistry.isStructuredKind("   "))

        assertEquals("Claude Code", HarnessRegistry.displayName("claude", claudeInfo))
        assertEquals("Claude", HarnessRegistry.shortLabel("claude", claudeInfo))
        assertEquals("Claude Code", HarnessRegistry.quotaDisplayName("claude", claudeInfo))
        assertEquals("anthropic", HarnessRegistry.brandId("claude", claudeInfo))
        assertEquals(60, HarnessRegistry.order("claude", claudeInfo))
        assertEquals(HarnessRegistry.DEFAULT_DYNAMIC_ORDER, HarnessRegistry.order("aider", aiderInfo))
        assertEquals("Aider", HarnessRegistry.displayName("aider", null))
        assertEquals("Claude Code", harnessDisplayName("claude", claudeInfo))
        assertEquals("Claude", harnessShortName("claude", claudeInfo))

        // 2. Brand resolution & token-styled fallback monogram for unknown brand
        assertEquals(SkeinBrandId.ANTHROPIC, resolveHarnessBrand("claude", claudeInfo))
        assertNotNull(resolveHarnessBrandOrNull("claude", claudeInfo))
        assertNull(resolveHarnessBrandOrNull("aider", aiderInfo))
        assertEquals("AI", harnessFallbackMonogram("Aider"))
        assertEquals("CC", harnessFallbackMonogram("Claude Code"))
        assertEquals("?", harnessFallbackMonogram("   "))

        // 3. Per-host effectiveStructuredHarnesses includes 5 built-ins + claude (excludes pty) in (order, kind) order
        val alphaEffective = HarnessRegistry.effectiveStructuredHarnesses(hostAlpha)
        assertEquals(
            listOf(
                ProtocolConstants.HARNESS_CODEX,
                ProtocolConstants.HARNESS_OMP,
                ProtocolConstants.HARNESS_OPENCODE,
                ProtocolConstants.HARNESS_AGY,
                ProtocolConstants.HARNESS_DROID,
                "claude",
            ),
            alphaEffective.map { it.kind },
        )
        assertTrue(alphaEffective.none { it.kind == ProtocolConstants.HARNESS_PTY })

        // 4. Dynamic Harnesses summary reflects 3/6 instead of hardcoded /5
        val (installedAlpha, totalAlpha) = summarizeEffectiveHarnesses(hostAlpha)
        assertEquals(3, installedAlpha)
        assertEquals(6, totalAlpha)
        assertEquals(3, countInstalledCanonicalHarnesses(hostAlpha))

        // 5. Across-hosts union merges claude availability/metadata AND upgrade-only harness "goose"
        val across = HarnessRegistry.effectiveStructuredHarnessesAcrossHosts(listOf(hostBeta, hostAlpha))
        assertEquals(
            listOf(
                ProtocolConstants.HARNESS_CODEX,
                ProtocolConstants.HARNESS_OMP,
                ProtocolConstants.HARNESS_OPENCODE,
                ProtocolConstants.HARNESS_AGY,
                ProtocolConstants.HARNESS_DROID,
                "claude",
                "goose",
            ),
            across.map { it.kind },
        )
        val mergedClaude = across.first { it.kind == "claude" }
        assertTrue(mergedClaude.available)
        assertEquals("Claude Code", mergedClaude.displayName)
        assertEquals("anthropic", mergedClaude.brand)
        assertEquals(60, mergedClaude.order)

        // 6. Model Roles catalog & validation accept the 6th structured harness while rejecting PTY
        assertTrue(ModelRoleRules.isStructuredHarness("claude"))
        assertFalse(ModelRoleRules.isStructuredHarness(ProtocolConstants.HARNESS_PTY))
        val roleCatalog = buildStructuredRoleCatalog(hostAlpha.harnesses)
        assertTrue(roleCatalog.any { it.kind == "claude" && it.available })
        assertTrue(roleCatalog.none { it.kind == ProtocolConstants.HARNESS_PTY })

        // 7. Usage harness filter pills union host harnesses + usage/quota harnesses
        val usageOptions = buildUsageHarnessFilterOptions(
            hosts = listOf(hostAlpha),
            summary = UsageSummaryResult(
                byHarness = listOf(
                    UsageHarnessBreakdown(harness = "aider", brand = "", turns = 3, totalTokens = 1200L),
                ),
            ),
            quotas = UsageQuotasResult(
                entries = listOf(
                    UsageQuotaEntry(
                        id = "q-claude",
                        harness = "claude",
                        displayName = "Claude Code",
                        brand = "anthropic",
                        status = ProtocolConstants.QUOTA_STATUS_UNSUPPORTED,
                    ),
                ),
            ),
        )
        assertEquals(
            listOf(
                ProtocolConstants.HARNESS_CODEX,
                ProtocolConstants.HARNESS_OMP,
                ProtocolConstants.HARNESS_OPENCODE,
                ProtocolConstants.HARNESS_AGY,
                ProtocolConstants.HARNESS_DROID,
                "claude",
                "aider",
            ),
            usageOptions.map { it.kind },
        )

        // Dynamic unsupported quota entry with 0 windows folds into unsupported footnote cleanly
        val (visibleQuotas, unsupportedQuotas) = filterUsageQuotaEntries(
            entries = listOf(
                UsageQuotaEntry(
                    id = "q-claude",
                    harness = "claude",
                    status = ProtocolConstants.QUOTA_STATUS_UNSUPPORTED,
                ),
            ),
            harnessFilter = "",
        )
        assertTrue(visibleQuotas.isEmpty())
        assertEquals(listOf("claude"), unsupportedQuotas)

        // 8. Sidebar grouping places 6th harness deterministically by wire order metadata
        val snap = StateSnapshot(
            hosts = listOf(hostAlpha),
            sessions = mapOf(
                "s-aider" to Session(id = "s-aider", harness = "aider", title = "Aider run"),
                "s-claude" to Session(id = "s-claude", harness = "claude", title = "Claude run"),
                "s-codex" to Session(id = "s-codex", harness = ProtocolConstants.HARNESS_CODEX, title = "Codex run"),
            ),
        )
        val groups = SidebarGroupingFallback.groupSessions(
            snap = snap,
            mode = SessionGroupMode.HARNESS,
            sortOrder = SessionSortOrder.UPDATED,
        )
        assertEquals(
            listOf("harness:codex", "harness:claude", "harness:aider"),
            groups.map { it.key },
        )
    }
}
