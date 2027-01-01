package io.github.xinghe98.skein

import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.input.TextFieldValue
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.platform.isImageContextAttachment
import io.github.xinghe98.skein.platform.partitionUserBubbleAttachments
import io.github.xinghe98.skein.protocol.ContextAttachment
import io.github.xinghe98.skein.protocol.ModelRoleRules
import io.github.xinghe98.skein.protocol.ModelRoleTarget
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ResolvedModelRole
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.ui.components.AutocompleteKind
import io.github.xinghe98.skein.ui.components.MentionAutocompleteSectionKind
import io.github.xinghe98.skein.ui.components.buildMentionAutocompletePlan
import io.github.xinghe98.skein.ui.components.detectAutocompleteTrigger
import io.github.xinghe98.skein.ui.components.rankRoleAutocompleteCandidates
import io.github.xinghe98.skein.ui.components.resolveAutocompleteCursor
import io.github.xinghe98.skein.ui.screens.applyAutocompleteSelectionToTextFieldState
import io.github.xinghe98.skein.ui.screens.extractRoleMentionAttachments
import io.github.xinghe98.skein.ui.screens.insertAtMentionTokenValue
import io.github.xinghe98.skein.ui.screens.insertSlashCommandTokenValue
import io.github.xinghe98.skein.ui.screens.mergeComposerMentionAttachments
import io.github.xinghe98.skein.ui.screens.replaceAutocompleteToken
import io.github.xinghe98.skein.ui.screens.replaceAutocompleteTokenValue
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

class ComposerRoleMentionTest {

    private fun locateRepoFile(relativePath: String): File {
        return generateSequence(File(".").absoluteFile) { it.parentFile }
            .map { File(it, relativePath) }
            .firstOrNull { it.exists() }
            ?: error("Could not locate $relativePath from ${File(".").absolutePath}")
    }

    private fun sampleHostRoles(): List<ResolvedModelRole> = listOf(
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
            whenHint = "Primary session model",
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
            whenHint = "Routine edits, unit tests, and quick scripts",
            ephemeral = true,
        ),
        ResolvedModelRole(
            name = ProtocolConstants.ROLE_BUILTIN_REVIEW,
            builtin = true,
            configured = true,
            available = true,
            effectiveTarget = ModelRoleTarget(
                harness = ProtocolConstants.HARNESS_CODEX,
                model = "gpt-5.3-codex",
                effort = "medium",
            ),
            accessMode = ProtocolConstants.ACCESS_PLAN,
            whenHint = "Read-only diff audit and security review",
            ephemeral = true,
        ),
        ResolvedModelRole(
            name = ProtocolConstants.ROLE_BUILTIN_PLAN,
            builtin = true,
            configured = true,
            available = true,
            effectiveTarget = ModelRoleTarget(
                harness = ProtocolConstants.HARNESS_OMP,
                model = "claude-opus-4",
                effort = "high",
            ),
            accessMode = ProtocolConstants.ACCESS_PLAN,
            whenHint = "Architecture design and step-by-step plans",
            ephemeral = false,
        ),
        ResolvedModelRole(
            name = "docs_writer",
            builtin = false,
            configured = true,
            available = true,
            effectiveTarget = ModelRoleTarget(
                harness = ProtocolConstants.HARNESS_AGY,
                model = "gemini-2.5-flash",
                effort = "low",
            ),
            whenHint = "Technical guides and release notes",
            ephemeral = true,
        ),
    )

    @Test
    fun `ModelRoleRules delegatableRoles filters default unavailable unconfigured non-structured and deduplicates canonical fast to task`() {
        assertTrue(ModelRoleRules.delegatableRoles(emptyList()).isEmpty())

        val roles = listOf(
            // Default role must be excluded from delegation
            ResolvedModelRole(
                name = "  DEFAULT ",
                builtin = true,
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(
                    harness = ProtocolConstants.HARNESS_AGY,
                    model = "gemini-4-neon",
                    effort = "xhigh",
                ),
            ),
            // Legacy "fast" with invalid PTY harness must be ignored without poisoning later valid "task"
            ResolvedModelRole(
                name = ProtocolConstants.ROLE_LEGACY_FAST,
                builtin = true,
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(harness = ProtocolConstants.HARNESS_PTY, model = "bash"),
            ),
            // Legacy "fast" canonicalizes to "task"
            ResolvedModelRole(
                name = " FAST ",
                builtin = true,
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(
                    harness = " DROID ",
                    model = "  deepseek-v4.1-flash-1017 ",
                ),
            ),
            // Duplicate "task" after canonicalized "fast" is deduplicated
            ResolvedModelRole(
                name = ProtocolConstants.ROLE_BUILTIN_TASK,
                builtin = true,
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(
                    harness = ProtocolConstants.HARNESS_CODEX,
                    model = "gpt-5.3-codex",
                ),
            ),
            // Unavailable role excluded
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
            // Unconfigured role excluded
            ResolvedModelRole(
                name = ProtocolConstants.ROLE_BUILTIN_PLAN,
                builtin = true,
                configured = false,
                available = true,
                effectiveTarget = ModelRoleTarget(
                    harness = ProtocolConstants.HARNESS_OMP,
                    model = "claude-opus-4",
                ),
            ),
            // Valid custom role preserved
            ResolvedModelRole(
                name = " Security_Audit ",
                builtin = false,
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(
                    harness = " CODEX ",
                    model = " gpt-5.3-codex ",
                    effort = " HIGH ",
                ),
            ),
        )

        val delegatable = ModelRoleRules.delegatableRoles(roles)
        assertEquals(listOf("task", "security_audit"), delegatable.map { it.name })
        assertEquals(
            ModelRoleTarget(harness = "droid", model = "deepseek-v4.1-flash-1017", effort = ""),
            delegatable[0].effectiveTarget,
        )
        assertEquals(
            ModelRoleTarget(harness = "codex", model = "gpt-5.3-codex", effort = "high"),
            delegatable[1].effectiveTarget,
        )

        // FormatRoleTargetSummary matches Go pkg/protocol.FormatRoleTargetSummary
        assertEquals(
            "droid/deepseek-v4.1-flash-1017",
            ModelRoleRules.formatRoleTargetSummary(delegatable[0].effectiveTarget),
        )
        assertEquals(
            "codex/gpt-5.3-codex · high",
            ModelRoleRules.formatRoleTargetSummary(delegatable[1].effectiveTarget),
        )
        assertEquals(
            "droid",
            ModelRoleRules.formatRoleTargetSummary(ModelRoleTarget(harness = " DROID ")),
        )
        assertEquals(
            "droid · low",
            ModelRoleRules.formatRoleTargetSummary(ModelRoleTarget(harness = "droid", effort = "LOW")),
        )
        assertEquals(
            "gpt-5.3-codex · medium",
            ModelRoleRules.formatRoleTargetSummary(ModelRoleTarget(model = "gpt-5.3-codex", effort = "medium")),
        )
        assertEquals(
            "",
            ModelRoleRules.formatRoleTargetSummary(ModelRoleTarget(effort = "high")),
        )
    }

    @Test
    fun `rankRoleAutocompleteCandidates preserves canonical order on empty query and ranks exact prefix contains subsequence`() {
        val roles = listOf(
            ResolvedModelRole(
                name = ProtocolConstants.ROLE_BUILTIN_DEFAULT,
                builtin = true,
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(harness = ProtocolConstants.HARNESS_CODEX, model = "gpt-5.3-codex"),
            ),
            ResolvedModelRole(
                name = "t_x_a_x_s_x_k",
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(harness = ProtocolConstants.HARNESS_OMP, model = "claude-haiku-4-5"),
                whenHint = "Subsequence only",
            ),
            ResolvedModelRole(
                name = "helper",
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(harness = ProtocolConstants.HARNESS_AGY, model = "gemini-2.5-flash"),
                whenHint = "Runs background task checklists",
            ),
            ResolvedModelRole(
                name = "subtask",
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(harness = ProtocolConstants.HARNESS_OMP, model = "claude-sonnet-4"),
                whenHint = "Nested batch work",
            ),
            ResolvedModelRole(
                name = "task_runner",
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(harness = ProtocolConstants.HARNESS_CODEX, model = "gpt-5.3-codex", effort = "low"),
                whenHint = "Long-running commands",
            ),
            ResolvedModelRole(
                name = ProtocolConstants.ROLE_BUILTIN_TASK,
                builtin = true,
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(harness = ProtocolConstants.HARNESS_DROID, model = "deepseek-v4.1-flash-1017"),
                whenHint = "Routine edits",
            ),
            ResolvedModelRole(
                name = "unrelated",
                configured = true,
                available = true,
                effectiveTarget = ModelRoleTarget(harness = ProtocolConstants.HARNESS_OPENCODE, model = "minimax-m2"),
                whenHint = "Unrelated domain",
            ),
        )

        // Empty query returns all delegatable (non-default) roles in original order
        val all = rankRoleAutocompleteCandidates(roles, query = "")
        assertEquals(
            listOf("t_x_a_x_s_x_k", "helper", "subtask", "task_runner", "task", "unrelated"),
            all.map { it.name },
        )
        assertTrue(all.none { it.name == ProtocolConstants.ROLE_BUILTIN_DEFAULT })

        // Non-empty query ranks: exact > prefix > contains (name) > contains (whenHint) > subsequence
        val ranked = rankRoleAutocompleteCandidates(roles, query = "task")
        assertEquals(
            listOf("task", "task_runner", "subtask", "helper", "t_x_a_x_s_x_k"),
            ranked.map { it.name },
        )

        // Matches harness kind, localized/short harness display name, and model id (case-insensitive)
        assertEquals(
            listOf("helper"),
            rankRoleAutocompleteCandidates(roles, query = "Antigrav").map { it.name },
        )
        assertEquals(
            listOf("task"),
            rankRoleAutocompleteCandidates(roles, query = "DEEPSEEK").map { it.name },
        )
        assertEquals(
            listOf("task_runner"),
            rankRoleAutocompleteCandidates(roles, query = "codex").map { it.name },
        )
        assertTrue(rankRoleAutocompleteCandidates(roles, query = "nomatchxyz").isEmpty())
    }

    @Test
    fun `mention autocomplete section ordering is strictly Sessions then Roles then Files`() {
        val sessions = listOf(
            Session(
                id = "sess-current",
                projectId = "proj-1",
                title = "Current work",
                harness = ProtocolConstants.HARNESS_CODEX,
                status = ProtocolConstants.SESSION_RUNNING,
                updatedAt = "2026-12-15T10:00:00Z",
            ),
            Session(
                id = "sess-sibling",
                projectId = "proj-1",
                title = "Task runner migration",
                harness = ProtocolConstants.HARNESS_OMP,
                status = ProtocolConstants.SESSION_IDLE,
                updatedAt = "2026-12-15T09:00:00Z",
            ),
        )
        val roles = sampleHostRoles()
        val files = listOf("docs/task_notes.md", "src/Main.kt")

        // All three sections populated -> strictly SESSIONS -> ROLES -> FILES
        val fullPlan = buildMentionAutocompletePlan(
            sessions = sessions,
            currentSessionId = "sess-current",
            projectId = "proj-1",
            roles = roles,
            worktreeFiles = files,
            query = "task",
        )
        assertEquals(
            listOf(
                MentionAutocompleteSectionKind.SESSIONS,
                MentionAutocompleteSectionKind.ROLES,
                MentionAutocompleteSectionKind.FILES,
            ),
            fullPlan.sectionOrder,
        )
        assertEquals(listOf("sess-sibling"), fullPlan.sessions.map { it.session.id })
        assertEquals(listOf("task"), fullPlan.roles.map { it.name })
        assertEquals(listOf("docs/task_notes.md"), fullPlan.files.map { it.path })

        // Empty query also preserves strict SESSIONS -> ROLES -> FILES order (and Draft mode includes all project sessions)
        val draftPlan = buildMentionAutocompletePlan(
            sessions = sessions,
            currentSessionId = null,
            projectId = "proj-1",
            roles = roles,
            worktreeFiles = files,
            query = "",
        )
        assertEquals(
            listOf(
                MentionAutocompleteSectionKind.SESSIONS,
                MentionAutocompleteSectionKind.ROLES,
                MentionAutocompleteSectionKind.FILES,
            ),
            draftPlan.sectionOrder,
        )
        assertEquals(2, draftPlan.sessions.size)
        assertEquals(listOf("task", "review", "plan", "docs_writer"), draftPlan.roles.map { it.name })

        // Without sessions -> ROLES -> FILES
        val rolesAndFiles = buildMentionAutocompletePlan(
            sessions = emptyList(),
            projectId = "proj-1",
            roles = roles,
            worktreeFiles = files,
            query = "",
        )
        assertEquals(
            listOf(MentionAutocompleteSectionKind.ROLES, MentionAutocompleteSectionKind.FILES),
            rolesAndFiles.sectionOrder,
        )

        // Selecting a role inserts "@<role> " and closes the @ autocomplete trigger
        val trigger = detectAutocompleteTrigger("Please @ta")
        assertEquals(AutocompleteKind.FILES, trigger.kind)
        val replaced = replaceAutocompleteToken("Please @ta", trigger, "@task ")
        assertEquals("Please @task ", replaced)
        assertEquals(AutocompleteKind.NONE, detectAutocompleteTrigger(replaced!!).kind)
    }

    @Test
    fun `extractRoleMentionAttachments extracts valid roles including fast alias and ignores emails paths brackets and quotes`() {
        val roles = sampleHostRoles()

        // Extracts @task, @review, @fast (-> task, deduplicated) with target summary content
        val extracted = extractRoleMentionAttachments(
            text = "@task 请写单测，再让 @review: 复核下，不要重复触发 @fast 和 @TASK，最后 (@plan) 总结。",
            roles = roles,
        )
        assertEquals(3, extracted.size)
        assertEquals(
            ContextAttachment(
                kind = ProtocolConstants.CONTEXT_ATTACHMENT_ROLE,
                path = "task",
                content = "droid/deepseek-v4.1-flash-1017",
            ),
            extracted[0],
        )
        assertEquals(
            ContextAttachment(
                kind = ProtocolConstants.CONTEXT_ATTACHMENT_ROLE,
                path = "review",
                content = "codex/gpt-5.3-codex · medium",
            ),
            extracted[1],
        )
        assertEquals(
            ContextAttachment(
                kind = ProtocolConstants.CONTEXT_ATTACHMENT_ROLE,
                path = "plan",
                content = "omp/claude-opus-4 · high",
            ),
            extracted[2],
        )

        // Legacy @fast alone resolves to canonical "task"
        val fastOnly = extractRoleMentionAttachments("@fast：检查一下构建脚本", roles)
        assertEquals(
            listOf(
                ContextAttachment(
                    kind = ProtocolConstants.CONTEXT_ATTACHMENT_ROLE,
                    path = "task",
                    content = "droid/deepseek-v4.1-flash-1017",
                ),
            ),
            fastOnly,
        )

        // Rejects email, path prefixes, dotted extensions, bracketed @[session], quoted @"...", [@role], default, and unknown roles
        val ignored = extractRoleMentionAttachments(
            text = """
                Contact a@task.com or dev@review.org,
                inspect @task/foo.go, @task\bar.go, @task.go, dir/@task, [@task],
                see @[Session mentioning @task and @review] and @"docs/@plan notes.md",
                and skip @default or @nonexistent_role.
            """.trimIndent(),
            roles = roles,
        )
        assertTrue("Expected no role mentions extracted, got: $ignored", ignored.isEmpty())

        // Valid @role outside masked @[...] and @"..." (including symbol delimiters like backticks) is still extracted cleanly
        val mixed = extractRoleMentionAttachments(
            text = """Check @[Thread about @task] and @"docs/@plan.md" then ask `@review` to audit.""",
            roles = roles,
        )
        assertEquals(listOf("review"), mixed.map { it.path })
    }

    @Test
    fun `mergeComposerMentionAttachments attaches roles without misclassifying role tokens as workspace files`() {
        val roles = sampleHostRoles()
        val worktreeFiles = listOf(
            "task",
            "scripts/plan",
            "task/foo.go",
            "docs/Q4 Budget 2026.xlsx",
        )

        val merged = mergeComposerMentionAttachments(
            text = """@task fix @task/foo.go and @"docs/Q4 Budget 2026.xlsx" after @plan""",
            existing = emptyList(),
            worktreeFiles = worktreeFiles,
            roles = roles,
        )

        val roleAtts = merged.filter { it.kind == ProtocolConstants.CONTEXT_ATTACHMENT_ROLE }
        val fileAtts = merged.filter { it.kind == ProtocolConstants.ATTACHMENT_FILE }

        assertEquals(listOf("task", "plan"), roleAtts.map { it.path })
        // "@task" and "@plan" must NOT match "task" or "scripts/plan" as files,
        // while "@task/foo.go" and quoted @"docs/Q4 Budget 2026.xlsx" MUST still attach as files!
        assertEquals(
            listOf("task/foo.go", "docs/Q4 Budget 2026.xlsx"),
            fileAtts.map { it.path },
        )
    }

    @Test
    fun `PlatformImageDecoder never classifies kind role attachments as images`() {
        val roleAtt = ContextAttachment(
            kind = ProtocolConstants.CONTEXT_ATTACHMENT_ROLE,
            path = "task",
            content = "droid/deepseek-v4.1-flash-1017",
        )
        val deceptiveRoleAtt = ContextAttachment(
            kind = ProtocolConstants.CONTEXT_ATTACHMENT_ROLE,
            path = "design.png",
            content = "data:image/png;base64,iVBORw0KGgo=",
        )
        val imageAtt = ContextAttachment(
            kind = ProtocolConstants.ATTACHMENT_FILE,
            path = "docs/diagram.png",
        )

        assertFalse(isImageContextAttachment(roleAtt))
        assertFalse(isImageContextAttachment(deceptiveRoleAtt))
        assertTrue(isImageContextAttachment(imageAtt))

        val (images, nonImages) = partitionUserBubbleAttachments(listOf(roleAtt, imageAtt, deceptiveRoleAtt))
        assertEquals(listOf(imageAtt), images)
        assertEquals(listOf(roleAtt, deceptiveRoleAtt), nonImages)
    }

    @Test
    fun `bilingual mobile locale entries exist for role autocomplete and quick roles entry is removed`() {
        assertEquals("Roles", SkeinStringCatalog.raw("en-US", SkeinStr.composer_autocomplete_section_roles))
        assertEquals("角色", SkeinStringCatalog.raw("zh-CN", SkeinStr.composer_autocomplete_section_roles))
        assertEquals("Role", SkeinStringCatalog.raw("en-US", SkeinStr.composer_autocomplete_badge_role))
        assertEquals("角色", SkeinStringCatalog.raw("zh-CN", SkeinStr.composer_autocomplete_badge_role))

        val enJson = locateRepoFile("locales/mobile/en-US.json").readText(Charsets.UTF_8)
        val zhJson = locateRepoFile("locales/mobile/zh-CN.json").readText(Charsets.UTF_8)
        assertFalse(enJson.contains("\"composer_quick_roles\""))
        assertFalse(zhJson.contains("\"composer_quick_roles\""))
        assertTrue(enJson.contains("\"composer_autocomplete_section_roles\""))
        assertTrue(zhJson.contains("\"composer_autocomplete_section_roles\""))
        assertTrue(enJson.contains("\"composer_autocomplete_badge_role\""))
        assertTrue(zhJson.contains("\"composer_autocomplete_badge_role\""))
    }

    @Test
    fun `quick roles symbols are removed and composer autocomplete plus timeline role chips are wired cleanly`() {
        val sheetsSrc = locateRepoFile(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/components/ComposerSheets.kt",
        ).readText(Charsets.UTF_8)
        assertFalse(sheetsSrc.contains("ModelSheetQuickRolesRow"))
        assertFalse(sheetsSrc.contains("formatQuickRoleTargetLabel"))
        assertTrue(sheetsSrc.contains("mentionPlan.sectionOrder"))
        assertTrue(sheetsSrc.contains("composer_autocomplete_section_roles"))
        assertTrue(sheetsSrc.contains("composer_autocomplete_badge_role"))

        val timelineSrc = locateRepoFile(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/ThreadTimelineScreen.kt",
        ).readText(Charsets.UTF_8)
        assertFalse(timelineSrc.contains("resolveNonDefaultRoleBadge"))
        assertFalse(timelineSrc.contains("formatComposerModelChipLabel"))
        assertFalse(timelineSrc.contains("activeRoleName"))
        assertTrue(timelineSrc.contains("ProtocolConstants.CONTEXT_ATTACHMENT_ROLE"))
        assertTrue(timelineSrc.contains("extractRoleMentionAttachments"))
        assertTrue(timelineSrc.contains("mergeComposerMentionAttachments"))
        assertTrue(timelineSrc.contains("replaceAutocompleteTokenValue"))
        assertTrue(
            timelineSrc.contains("stateSaver = boundedTextFieldValueSaver()") ||
                timelineSrc.contains("stateSaver = TextFieldValue.Saver"),
        )
    }

    @Test
    fun `role autocomplete advances TextFieldValue cursor past inserted mention and clears IME composition`() {
        // 1. Bare "@" (caret at 1, right after '@') -> "@task " must move caret to 6, NOT stay at 1 ("@|task ").
        val bareAt = TextFieldValue(text = "@", selection = TextRange(1))
        val bareTrigger = detectAutocompleteTrigger(bareAt.text, bareAt.selection.end)
        assertEquals(AutocompleteKind.FILES, bareTrigger.kind)
        val bareReplaced = replaceAutocompleteTokenValue(bareAt, bareTrigger, "@task ")!!
        assertEquals("@task ", bareReplaced.text)
        assertEquals(TextRange(6), bareReplaced.selection)
        assertNull(bareReplaced.composition)
        assertEquals(AutocompleteKind.NONE, detectAutocompleteTrigger(bareReplaced.text, bareReplaced.selection.end).kind)

        // 2. CJK prefix + partial role query with active IME composition -> caret at end of "@task ", composition cleared.
        val cjkPartial = TextFieldValue(
            text = "请让 @ta",
            selection = TextRange(6),
            composition = TextRange(4, 6),
        )
        val cjkTrigger = detectAutocompleteTrigger(cjkPartial.text, cjkPartial.selection.end)
        assertEquals(AutocompleteKind.FILES, cjkTrigger.kind)
        assertEquals("ta", cjkTrigger.query)
        val cjkReplaced = replaceAutocompleteTokenValue(cjkPartial, cjkTrigger, "@task ")!!
        assertEquals("请让 @task ", cjkReplaced.text)
        assertEquals(TextRange("请让 @task ".length), cjkReplaced.selection)
        assertNull(cjkReplaced.composition)

        // 3. Mid-sentence "@" before whitespace -> triggers at caret and places caret immediately after "@review ".
        val midSentence = TextFieldValue(text = "请让 @ 复核一下", selection = TextRange(4))
        val midTrigger = detectAutocompleteTrigger(midSentence.text, midSentence.selection.end)
        assertEquals(AutocompleteKind.FILES, midTrigger.kind)
        assertEquals(3, midTrigger.tokenStart)
        assertEquals(4, midTrigger.tokenEnd)
        val midReplaced = replaceAutocompleteTokenValue(midSentence, midTrigger, "@review ")!!
        assertEquals("请让 @review  复核一下", midReplaced.text)
        assertEquals(TextRange(3 + "@review ".length), midReplaced.selection)
        assertNull(midReplaced.composition)

        // 4. Cursor placed inside existing "@task " between '@' and 't' must NOT spuriously trigger mid-word autocomplete.
        assertEquals(
            AutocompleteKind.NONE,
            detectAutocompleteTrigger("@task ", cursor = 1).kind,
        )

        // 5. Slash command & spaced file autocomplete also place caret at the end of inserted token.
        val slash = TextFieldValue(text = "/", selection = TextRange(1))
        val slashTrigger = detectAutocompleteTrigger(slash.text, slash.selection.end)
        assertEquals(AutocompleteKind.COMMANDS, slashTrigger.kind)
        val slashReplaced = replaceAutocompleteTokenValue(slash, slashTrigger, "/plan ")!!
        assertEquals("/plan ", slashReplaced.text)
        assertEquals(TextRange(6), slashReplaced.selection)

        val quotedFile = TextFieldValue(text = """看 @"Q3""", selection = TextRange(6))
        val fileTrigger = detectAutocompleteTrigger(quotedFile.text, quotedFile.selection.end)
        assertEquals(AutocompleteKind.FILES, fileTrigger.kind)
        val fileReplaced = replaceAutocompleteTokenValue(quotedFile, fileTrigger, """@"Q3 Budget.xlsx" """)!!
        assertEquals("""看 @"Q3 Budget.xlsx" """, fileReplaced.text)
        assertEquals(TextRange(fileReplaced.text.length), fileReplaced.selection)

        // 6. Attach-sheet @ and / insertions place caret immediately after inserted trigger.
        val atInserted = insertAtMentionTokenValue(TextFieldValue(text = "你好", selection = TextRange(2)))
        assertEquals("你好 @", atInserted.text)
        assertEquals(TextRange(4), atInserted.selection)
        assertEquals(AutocompleteKind.FILES, detectAutocompleteTrigger(atInserted.text, atInserted.selection.end).kind)

        val slashInserted = insertSlashCommandTokenValue(TextFieldValue(text = "", selection = TextRange(0)))
        assertEquals("/", slashInserted.text)
        assertEquals(TextRange(1), slashInserted.selection)
        assertEquals(AutocompleteKind.COMMANDS, detectAutocompleteTrigger(slashInserted.text, slashInserted.selection.end).kind)
    }

    @Test
    fun `iOS Chinese Pinyin U+2006 composition separators fullwidth at and mid-CJK cursor keep role autocomplete working`() {
        val roles = sampleHostRoles() + ResolvedModelRole(
            name = "design",
            builtin = false,
            configured = true,
            available = true,
            effectiveTarget = ModelRoleTarget(
                harness = ProtocolConstants.HARNESS_OMP,
                model = "kimi-k3",
            ),
            whenHint = "UI/UX design review",
            ephemeral = true,
        )

        // 1. iOS Apple Pinyin inserts U+2006 (SIX-PER-EM SPACE) inside marked text when typing ASCII role slugs.
        val iosPinyinDesign = "请联合 @de\u2006si\u2006gn"
        val designComp = TextRange(5, iosPinyinDesign.length)
        val designTrigger = detectAutocompleteTrigger(iosPinyinDesign, iosPinyinDesign.length, designComp)
        assertEquals(AutocompleteKind.FILES, designTrigger.kind)
        assertEquals("design", designTrigger.query)
        assertEquals(4, designTrigger.tokenStart)
        assertEquals(iosPinyinDesign.length, designTrigger.tokenEnd)
        assertEquals(
            listOf("design", "plan"),
            rankRoleAutocompleteCandidates(roles, designTrigger.query).map { it.name },
        )

        // Even before composition metadata arrives (or after it clears), U+2006 stays transparent.
        val planTrigger = detectAutocompleteTrigger("@p\u2006lan")
        assertEquals(AutocompleteKind.FILES, planTrigger.kind)
        assertEquals("plan", planTrigger.query)
        assertEquals(listOf("plan"), rankRoleAutocompleteCandidates(roles, planTrigger.query).map { it.name })

        // 2. Third-party Pinyin apostrophe inside active composition stays part of the query,
        // while apostrophe outside composition remains a stop character.
        val thirdPartyPinyin = "@de'si"
        val inCompTrigger = detectAutocompleteTrigger(thirdPartyPinyin, thirdPartyPinyin.length, TextRange(1, thirdPartyPinyin.length))
        assertEquals(AutocompleteKind.FILES, inCompTrigger.kind)
        assertEquals("desi", inCompTrigger.query)
        assertEquals(AutocompleteKind.NONE, detectAutocompleteTrigger(thirdPartyPinyin, thirdPartyPinyin.length, null).kind)

        // 3. Fullwidth `＠` typed on Chinese keyboard triggers role autocomplete and replaces with ASCII `@role `.
        val fullwidthText = "请联合＠de\u2006s"
        val fwTrigger = detectAutocompleteTrigger(fullwidthText, fullwidthText.length, TextRange(4, fullwidthText.length))
        assertEquals(AutocompleteKind.FILES, fwTrigger.kind)
        assertEquals("des", fwTrigger.query)
        assertEquals(3, fwTrigger.tokenStart)
        assertEquals(fullwidthText.length, fwTrigger.tokenEnd)
        val fwReplaced = replaceAutocompleteTokenValue(
            TextFieldValue(fullwidthText, TextRange(fullwidthText.length), TextRange(4, fullwidthText.length)),
            fwTrigger,
            "@design ",
        )!!
        assertEquals("请联合@design ", fwReplaced.text)
        assertEquals(TextRange("请联合@design ".length), fwReplaced.selection)
        assertNull(fwReplaced.composition)
        // Fullwidth `＠` after ASCII letter (email-like) is still rejected.
        assertEquals(AutocompleteKind.NONE, detectAutocompleteTrigger("foo＠bar").kind)

        // 4. Cursor placed before CJK text or punctuation (`请联合@|角色`, `(@|)`) triggers autocomplete,
        // while mid-ASCII-word cursor (`@|task `) stays suppressed.
        val beforeCjk = "请联合@de角色"
        val beforeCjkTrigger = detectAutocompleteTrigger(beforeCjk, cursor = 6)
        assertEquals(AutocompleteKind.FILES, beforeCjkTrigger.kind)
        assertEquals("de", beforeCjkTrigger.query)
        assertEquals(3, beforeCjkTrigger.tokenStart)
        assertEquals(6, beforeCjkTrigger.tokenEnd)

        val insideParens = "(@)"
        val parenTrigger = detectAutocompleteTrigger(insideParens, cursor = 2)
        assertEquals(AutocompleteKind.FILES, parenTrigger.kind)
        assertEquals("", parenTrigger.query)

        assertEquals(AutocompleteKind.NONE, detectAutocompleteTrigger("@task ", cursor = 1).kind)

        // 5. resolveAutocompleteCursor honors IME marked-range selection while ignoring normal user selections.
        assertEquals(
            8,
            resolveAutocompleteCursor(
                TextFieldValue(text = "@de\u2006si\u2006g", selection = TextRange(1, 8), composition = TextRange(1, 8)),
            ),
        )
        assertEquals(
            0,
            resolveAutocompleteCursor(
                TextFieldValue(text = "@design", selection = TextRange(1, 7), composition = null),
            ),
        )

        // 6. applyAutocompleteSelectionToTextFieldState synchronously updates TextFieldState,
        // strips U+2006 / fullwidth ＠, and survives iOS Pinyin auto-committing Hanzi before click.
        val state1 = TextFieldState(initialText = "请联合＠de\u2006s", initialSelection = TextRange(8))
        val applied1 = applyAutocompleteSelectionToTextFieldState(
            textFieldState = state1,
            fallbackValue = TextFieldValue("请联合＠de\u2006s", TextRange(8)),
            fallbackTrigger = fwTrigger,
            replacement = "@design ",
        )!!
        assertEquals("请联合@design ", applied1.text)
        assertEquals("请联合@design ", state1.text.toString())
        assertEquals(TextRange("请联合@design ".length), state1.selection)
        assertNull(state1.composition)

        // Simulate UIKit committing marked text `@de` -> `@的` right as user taps `@design`:
        val state2 = TextFieldState(initialText = "请联合 @的", initialSelection = TextRange(6))
        val applied2 = applyAutocompleteSelectionToTextFieldState(
            textFieldState = state2,
            fallbackValue = TextFieldValue("请联合 @de", TextRange(7)),
            fallbackTrigger = detectAutocompleteTrigger("请联合 @de"),
            replacement = "@design ",
        )!!
        assertEquals("请联合 @design ", applied2.text)
        assertEquals("请联合 @design ", state2.text.toString())
        assertEquals(TextRange("请联合 @design ".length), state2.selection)
    }
}
