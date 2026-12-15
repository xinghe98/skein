package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.protocol.HarnessInfo
import io.github.xinghe98.skein.protocol.ModelInfo
import io.github.xinghe98.skein.protocol.ModelRoleRules
import io.github.xinghe98.skein.protocol.ModelRoleTarget
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ResolvedModelRole
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.toUiActions
import io.github.xinghe98.skein.ui.components.formatQuickRoleTargetLabel
import io.github.xinghe98.skein.ui.screens.formatComposerModelChipLabel
import io.github.xinghe98.skein.ui.screens.resolveNonDefaultRoleBadge
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class ComposerRoleSwitchTest {

    @Test
    fun `quickSelectableRoles filters unconfigured, unavailable, and non-structured roles while preserving order and canonicalizing`() {
        assertTrue(ModelRoleRules.quickSelectableRoles(emptyList()).isEmpty())

        val roles = listOf(
            ResolvedModelRole(
                name = "  DEFAULT ",
                builtin = true,
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(
                    harness = " AGY ",
                    model = "  gemini-4-neon  ",
                    effort = " XHIGH ",
                ),
            ),
            ResolvedModelRole(
                name = "fast",
                builtin = true,
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(
                    harness = ProtocolConstants.HARNESS_DROID,
                    model = "deepseek-v4.1-flash-1017",
                ),
            ),
            ResolvedModelRole(
                name = ProtocolConstants.ROLE_BUILTIN_REVIEW,
                builtin = true,
                configured = true,
                available = false,
                effectiveTarget = ModelRoleTarget(
                    harness = ProtocolConstants.HARNESS_CODEX,
                    model = "gpt-5.3-codex",
                    effort = "medium",
                ),
            ),
            ResolvedModelRole(
                name = ProtocolConstants.ROLE_BUILTIN_PLAN,
                builtin = true,
                configured = false,
                available = true,
                effectiveTarget = ModelRoleTarget(
                    harness = ProtocolConstants.HARNESS_OMP,
                    model = "claude-sonnet-4",
                ),
            ),
            ResolvedModelRole(
                name = "shell_runner",
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(
                    harness = ProtocolConstants.HARNESS_PTY,
                    model = "bash",
                ),
            ),
            ResolvedModelRole(
                name = "empty_harness",
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(harness = "", model = "gpt-5.3-codex"),
            ),
            ResolvedModelRole(
                name = "fast_check",
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(
                    harness = ProtocolConstants.HARNESS_DROID,
                    model = "deepseek-v4.1-flash-1017",
                    effort = "low",
                ),
            ),
        )

        val got = ModelRoleRules.quickSelectableRoles(roles)
        assertEquals(listOf("default", "task", "fast_check"), got.map { it.name })
        assertEquals(ProtocolConstants.HARNESS_AGY, got[0].effectiveTarget.harness)
        assertEquals("gemini-4-neon", got[0].effectiveTarget.model)
        assertEquals("xhigh", got[0].effectiveTarget.effort)
    }

    @Test
    fun `matchActiveRole mirrors Go pkg protocol MatchActiveRole scoring and boundary rules`() {
        val roles = listOf(
            ResolvedModelRole(
                name = ProtocolConstants.ROLE_BUILTIN_DEFAULT,
                builtin = true,
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(
                    harness = ProtocolConstants.HARNESS_AGY,
                    model = "gemini-4-neon",
                    effort = "xhigh",
                ),
            ),
            ResolvedModelRole(
                name = ProtocolConstants.ROLE_BUILTIN_TASK,
                builtin = true,
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(
                    harness = ProtocolConstants.HARNESS_DROID,
                    model = "deepseek-v4.1-flash-1017",
                ),
            ),
            ResolvedModelRole(
                name = ProtocolConstants.ROLE_BUILTIN_REVIEW,
                builtin = true,
                configured = true,
                available = false,
                effectiveTarget = ModelRoleTarget(
                    harness = ProtocolConstants.HARNESS_CODEX,
                    model = "gpt-5.3-codex",
                    effort = "medium",
                ),
            ),
            ResolvedModelRole(
                name = "fast_check",
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(
                    harness = ProtocolConstants.HARNESS_DROID,
                    model = "deepseek-v4.1-flash-1017",
                    effort = "low",
                ),
            ),
        )

        // Exact effort match wins over effort-agnostic role.
        val exactEffort = ModelRoleRules.matchActiveRole(
            roles = roles,
            harness = ProtocolConstants.HARNESS_DROID,
            model = "deepseek-v4.1-flash-1017",
            effort = "low",
        )
        assertEquals("fast_check", exactEffort?.name)

        // Non-matching pinned effort falls back to effort-agnostic task role.
        val fallbackAgnostic = ModelRoleRules.matchActiveRole(
            roles = roles,
            harness = ProtocolConstants.HARNESS_DROID,
            model = "deepseek-v4.1-flash-1017",
            effort = "high",
        )
        assertEquals(ProtocolConstants.ROLE_BUILTIN_TASK, fallbackAgnostic?.name)

        // Exact default match (case-insensitive & trimmed).
        val exactDefault = ModelRoleRules.matchActiveRole(
            roles = roles,
            harness = "  AGY ",
            model = "GEMINI-4-NEON",
            effort = " XHIGH ",
        )
        assertEquals(ProtocolConstants.ROLE_BUILTIN_DEFAULT, exactDefault?.name)

        // Conflicting effort on pinned default -> no match.
        val conflictEffort = ModelRoleRules.matchActiveRole(
            roles = roles,
            harness = ProtocolConstants.HARNESS_AGY,
            model = "gemini-4-neon",
            effort = "low",
        )
        assertNull(conflictEffort)

        // Empty current effort matches pinned-effort (+5) over effort-agnostic (+4).
        val emptyEffort = ModelRoleRules.matchActiveRole(
            roles = roles,
            harness = ProtocolConstants.HARNESS_DROID,
            model = "deepseek-v4.1-flash-1017",
            effort = "",
        )
        assertEquals("fast_check", emptyEffort?.name)

        // Blank harness never matches.
        assertNull(ModelRoleRules.matchActiveRole(roles, "", "gemini-4-neon", "xhigh"))
    }

    @Test
    fun `matchActiveRole prefers specialist over default, preserves list order on ties, and guards empty-model roles`() {
        val tieRoles = listOf(
            ResolvedModelRole(
                name = ProtocolConstants.ROLE_BUILTIN_DEFAULT,
                builtin = true,
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(
                    harness = ProtocolConstants.HARNESS_CODEX,
                    model = "gpt-5.3-codex",
                    effort = "high",
                ),
            ),
            ResolvedModelRole(
                name = ProtocolConstants.ROLE_BUILTIN_REVIEW,
                builtin = true,
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(
                    harness = ProtocolConstants.HARNESS_CODEX,
                    model = "gpt-5.3-codex",
                    effort = "high",
                ),
            ),
            ResolvedModelRole(
                name = "second_specialist",
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(
                    harness = ProtocolConstants.HARNESS_CODEX,
                    model = "gpt-5.3-codex",
                    effort = "high",
                ),
            ),
            ResolvedModelRole(
                name = "harness_only",
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(
                    harness = ProtocolConstants.HARNESS_OMP,
                    model = "",
                    effort = "",
                ),
            ),
        )

        // Specialist ("review") beats "default" (+2), and beats later tied "second_specialist" by list order.
        val winner = ModelRoleRules.matchActiveRole(
            roles = tieRoles,
            harness = ProtocolConstants.HARNESS_CODEX,
            model = "gpt-5.3-codex",
            effort = "high",
        )
        assertEquals(ProtocolConstants.ROLE_BUILTIN_REVIEW, winner?.name)

        // Role without pinned model does NOT claim a concrete chosen model...
        assertNull(
            ModelRoleRules.matchActiveRole(
                roles = tieRoles,
                harness = ProtocolConstants.HARNESS_OMP,
                model = "claude-sonnet-4",
                effort = "",
            ),
        )
        // ...but DOES match when active model is also empty.
        assertEquals(
            "harness_only",
            ModelRoleRules.matchActiveRole(
                roles = tieRoles,
                harness = ProtocolConstants.HARNESS_OMP,
                model = "",
                effort = "",
            )?.name,
        )

        // Legacy "fast" canonicalizes to "task" and beats "default" as a specialist.
        val legacyRoles = listOf(
            ResolvedModelRole(
                name = ProtocolConstants.ROLE_BUILTIN_DEFAULT,
                builtin = true,
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(harness = ProtocolConstants.HARNESS_OMP, model = "claude-haiku-4-5"),
            ),
            ResolvedModelRole(
                name = ProtocolConstants.ROLE_LEGACY_FAST,
                builtin = true,
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(harness = ProtocolConstants.HARNESS_OMP, model = "claude-haiku-4-5"),
            ),
        )
        assertEquals(
            ProtocolConstants.ROLE_BUILTIN_TASK,
            ModelRoleRules.matchActiveRole(legacyRoles, ProtocolConstants.HARNESS_OMP, "claude-haiku-4-5", "")?.name,
        )
    }

    @Test
    fun `composer quick role target label and model pill formatting handle default vs specialist roles`() {
        val harnesses = listOf(
            HarnessInfo(
                kind = ProtocolConstants.HARNESS_CODEX,
                displayName = "Codex",
                available = true,
                models = listOf(
                    ModelInfo(id = "gpt-5.3-codex", displayName = "GPT-5.3 Codex"),
                ),
            ),
        )
        val reviewRole = ResolvedModelRole(
            name = ProtocolConstants.ROLE_BUILTIN_REVIEW,
            builtin = true,
            configured = true,
            available = true,
            effectiveTarget = ModelRoleTarget(
                harness = ProtocolConstants.HARNESS_CODEX,
                model = "gpt-5.3-codex",
                effort = "high",
            ),
        )
        val defaultRole = ResolvedModelRole(
            name = ProtocolConstants.ROLE_BUILTIN_DEFAULT,
            builtin = true,
            configured = true,
            available = true,
            effectiveTarget = ModelRoleTarget(
                harness = ProtocolConstants.HARNESS_AGY,
                model = "google/gemini-2.5-pro",
            ),
        )
        val harnessOnlyRole = ResolvedModelRole(
            name = ProtocolConstants.ROLE_BUILTIN_TASK,
            builtin = true,
            configured = true,
            available = true,
            effectiveTarget = ModelRoleTarget(harness = ProtocolConstants.HARNESS_DROID),
        )

        // Quick role target sub-label resolves displayName -> stripped model basename -> harness short name.
        assertEquals("GPT-5.3 Codex", formatQuickRoleTargetLabel(reviewRole, harnesses))
        assertEquals("gemini-2.5-pro", formatQuickRoleTargetLabel(defaultRole, harnesses))
        assertEquals("Droid", formatQuickRoleTargetLabel(harnessOnlyRole, harnesses))

        // resolveNonDefaultRoleBadge suppresses "default" and exposes non-default roles.
        val allRoles = listOf(defaultRole, reviewRole, harnessOnlyRole)
        assertEquals(
            "",
            resolveNonDefaultRoleBadge(allRoles, ProtocolConstants.HARNESS_AGY, "google/gemini-2.5-pro", ""),
        )
        assertEquals(
            ProtocolConstants.ROLE_BUILTIN_REVIEW,
            resolveNonDefaultRoleBadge(allRoles, ProtocolConstants.HARNESS_CODEX, "gpt-5.3-codex", "high"),
        )

        // formatComposerModelChipLabel omits default/blank roles and prefixes specialist roles cleanly.
        assertEquals(
            "gpt-5.3-codex · High",
            formatComposerModelChipLabel(ProtocolConstants.HARNESS_CODEX, "gpt-5.3-codex", "High", ""),
        )
        assertEquals(
            "gpt-5.3-codex · High",
            formatComposerModelChipLabel(ProtocolConstants.HARNESS_CODEX, "gpt-5.3-codex", "High", "default"),
        )
        assertEquals(
            "review · gpt-5.3-codex · High",
            formatComposerModelChipLabel(ProtocolConstants.HARNESS_CODEX, "gpt-5.3-codex", "High", "review"),
        )
        assertEquals(
            "task · deepseek-v4.1-flash",
            formatComposerModelChipLabel(ProtocolConstants.HARNESS_DROID, "deepseek-v4.1-flash", "", "task"),
        )
        assertEquals(
            "task · Droid",
            formatComposerModelChipLabel(ProtocolConstants.HARNESS_DROID, "", "", "task"),
        )
    }

    @Test
    fun `composer_quick_roles resolves cleanly in both en-US and zh-CN`() {
        assertEquals("Roles", SkeinStringCatalog.raw("en-US", SkeinStr.composer_quick_roles))
        assertEquals("角色", SkeinStringCatalog.raw("zh-CN", SkeinStr.composer_quick_roles))
    }

    @Test
    fun `applying quick role in draft mode updates harness, model, effort, and access mode coherently`() =
        runTest(UnconfinedTestDispatcher()) {
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences().apply { setDemoMode(true) },
                liveClientFactory = { DemoPreviewBridgeClient() },
                scope = this,
            )
            val actions = vm.toUiActions()
            val host = vm.uiState.value.hosts.first()
            val project = vm.uiState.value.projects.first()
            actions.onStartDraftSession(host.host.id, project.id, "")

            val quickRoles = ModelRoleRules.quickSelectableRoles(host.roles)
            assertTrue("Demo host should expose quick-selectable roles", quickRoles.isNotEmpty())

            val reviewRole = quickRoles.firstOrNull { it.name == ProtocolConstants.ROLE_BUILTIN_REVIEW }
                ?: quickRoles.first()
            val target = reviewRole.effectiveTarget.normalized()

            actions.onUpdateDraftSession { d ->
                val nextAccessMode = reviewRole.accessMode.trim().lowercase().ifBlank { d.accessMode }
                d.copy(
                    harness = target.harness.ifBlank { d.harness },
                    model = target.model,
                    reasoningEffort = target.effort,
                    accessMode = nextAccessMode,
                )
            }

            val updatedDraft = vm.uiState.value.draftSession
            assertNotNull(updatedDraft)
            assertEquals(target.harness, updatedDraft!!.harness)
            assertEquals(target.model, updatedDraft.model)
            assertEquals(target.effort, updatedDraft.reasoningEffort)
            if (reviewRole.accessMode.isNotBlank()) {
                assertEquals(reviewRole.accessMode.trim().lowercase(), updatedDraft.accessMode)
            }
            val matched = ModelRoleRules.matchActiveRole(
                roles = host.roles,
                harness = updatedDraft.harness,
                model = updatedDraft.model,
                effort = updatedDraft.reasoningEffort,
            )
            assertEquals(reviewRole.name, matched?.name)

            vm.close()
        }
}
