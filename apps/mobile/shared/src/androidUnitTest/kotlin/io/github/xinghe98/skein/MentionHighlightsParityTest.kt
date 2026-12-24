package io.github.xinghe98.skein

import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.OffsetMapping
import io.github.xinghe98.skein.protocol.ContextAttachment
import io.github.xinghe98.skein.protocol.InlineAnnotation
import io.github.xinghe98.skein.protocol.ModelRoleTarget
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ResolvedModelRole
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.MentionHighlightVisualTransformation
import io.github.xinghe98.skein.ui.components.MentionLookup
import io.github.xinghe98.skein.ui.components.MentionRoleRef
import io.github.xinghe98.skein.ui.components.MentionSessionRef
import io.github.xinghe98.skein.ui.components.MentionSpanKind
import io.github.xinghe98.skein.ui.components.buildBubbleMentionLookup
import io.github.xinghe98.skein.ui.components.buildComposerMentionLookup
import io.github.xinghe98.skein.ui.components.buildUserBubbleAnnotatedText
import io.github.xinghe98.skein.ui.components.extractFileMentions
import io.github.xinghe98.skein.ui.components.extractWorkspaceDirectories
import io.github.xinghe98.skein.ui.components.findMentionSpans
import io.github.xinghe98.skein.ui.components.formatFileMentionToken
import io.github.xinghe98.skein.ui.components.mentionPathDisplayBase
import io.github.xinghe98.skein.ui.components.rankFileAutocompleteCandidates
import io.github.xinghe98.skein.ui.components.isCjkWordChar
import io.github.xinghe98.skein.ui.components.isMentionPrefixBoundary
import io.github.xinghe98.skein.ui.components.isRoleMentionSuffixBoundary
import io.github.xinghe98.skein.ui.components.mentionSpanColor
import io.github.xinghe98.skein.ui.screens.extractRoleMentionAttachments
import io.github.xinghe98.skein.ui.screens.mergeComposerMentionAttachments
import io.github.xinghe98.skein.ui.theme.skeinColorsFor
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class MentionHighlightsParityTest {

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
            available = true,
            effectiveTarget = ModelRoleTarget(
                harness = ProtocolConstants.HARNESS_CODEX,
                model = "gpt-5.3-codex",
                effort = "medium",
            ),
        ),
    )

    private fun sampleSessions(): List<Session> = listOf(
        Session(
            id = "sess_abc123",
            projectId = "proj-1",
            title = "Harness端订阅用量统计实现",
            harness = ProtocolConstants.HARNESS_CODEX,
            status = ProtocolConstants.SESSION_IDLE,
        ),
        Session(
            id = "sess_current",
            projectId = "proj-1",
            title = "Current Session",
            harness = ProtocolConstants.HARNESS_AGY,
            status = ProtocolConstants.SESSION_RUNNING,
        ),
    )

    private fun sampleFiles(): List<String> = listOf(
        "apps/desktop/internal/gui/app.go",
        "docs/方案.md",
        "docs/Q3 Budget 2026.xlsx",
        "task/foo.go",
        "task.go",
        "task",
    )

    @Test
    fun `boundary helpers mirror Go protocol mentions rules for CJK and ASCII`() {
        assertTrue(isCjkWordChar('邀'))
        assertTrue(isCjkWordChar('请'))
        assertTrue(isCjkWordChar('あ'))
        assertTrue(isCjkWordChar('ア'))
        assertTrue(isCjkWordChar('한'))
        assertFalse(isCjkWordChar('a'))
        assertFalse(isCjkWordChar('1'))
        assertFalse(isCjkWordChar('，'))

        // Prefix boundaries
        assertTrue(isMentionPrefixBoundary(' '))
        assertTrue(isMentionPrefixBoundary('请'))
        assertTrue(isMentionPrefixBoundary('('))
        assertTrue(isMentionPrefixBoundary('`'))
        assertTrue(isMentionPrefixBoundary('，'))
        assertFalse(isMentionPrefixBoundary('a'))
        assertFalse(isMentionPrefixBoundary('9'))
        assertFalse(isMentionPrefixBoundary('['))
        assertFalse(isMentionPrefixBoundary('/'))
        assertFalse(isMentionPrefixBoundary('\\'))
        assertFalse(isMentionPrefixBoundary('.'))
        assertFalse(isMentionPrefixBoundary('_'))
        assertFalse(isMentionPrefixBoundary('-'))
        assertFalse(isMentionPrefixBoundary('@'))

        // Role suffix boundaries
        assertTrue(isRoleMentionSuffixBoundary(' '))
        assertTrue(isRoleMentionSuffixBoundary('一'))
        assertTrue(isRoleMentionSuffixBoundary('，'))
        assertTrue(isRoleMentionSuffixBoundary(')'))
        assertTrue(isRoleMentionSuffixBoundary(':'))
        assertFalse(isRoleMentionSuffixBoundary('a'))
        assertFalse(isRoleMentionSuffixBoundary('0'))
        assertFalse(isRoleMentionSuffixBoundary('/'))
        assertFalse(isRoleMentionSuffixBoundary('\\'))
        assertFalse(isRoleMentionSuffixBoundary('.'))
        assertFalse(isRoleMentionSuffixBoundary('_'))
        assertFalse(isRoleMentionSuffixBoundary('-'))
        assertFalse(isRoleMentionSuffixBoundary('@'))
    }

    @Test
    fun `findMentionSpans resolves CJK glued roles files sessions and line numbers with Go parity`() {
        val lookup = buildComposerMentionLookup(
            sessions = sampleSessions(),
            roles = sampleHostRoles(),
            worktreeFiles = sampleFiles(),
            modifiedFiles = setOf("apps/desktop/internal/gui/app.go"),
            currentSessionId = "sess_current",
            projectId = "proj-1",
        )

        val prompt =
            "再审核一下ui审美，邀请@task一起做商议，请看@app.go这个文件，参考@docs/方案.md，并对照@[Harness端订阅用量统计实现]和@review！"
        val spans = findMentionSpans(prompt, lookup)
        assertEquals(5, spans.size)

        val expected = listOf(
            Triple("@task", MentionSpanKind.ROLE, "task"),
            Triple("@app.go", MentionSpanKind.FILE, "apps/desktop/internal/gui/app.go"),
            Triple("@docs/方案.md", MentionSpanKind.FILE, "docs/方案.md"),
            Triple("@[Harness端订阅用量统计实现]", MentionSpanKind.SESSION, "sess_abc123"),
            Triple("@review", MentionSpanKind.ROLE, "review"),
        )
        spans.forEachIndexed { idx, span ->
            val rawTok = prompt.substring(span.start, span.end)
            assertEquals("span[$idx] text", expected[idx].first, rawTok)
            assertEquals("span[$idx] kind", expected[idx].second, span.kind)
            assertEquals("span[$idx] target", expected[idx].third, span.target)
        }

        // Glued CJK punctuation after filename
        val commaPrompt = "@app.go，优化一下"
        val commaSpans = findMentionSpans(commaPrompt, lookup)
        assertEquals(1, commaSpans.size)
        assertEquals("@app.go", commaPrompt.substring(commaSpans[0].start, commaSpans[0].end))
        assertEquals("apps/desktop/internal/gui/app.go", commaSpans[0].target)

        // Legacy @fast resolves to canonical role "task"
        val fastPrompt = "请@fast快速处理"
        val fastSpans = findMentionSpans(fastPrompt, lookup)
        assertEquals(1, fastSpans.size)
        assertEquals("@fast", fastPrompt.substring(fastSpans[0].start, fastSpans[0].end))
        assertEquals(MentionSpanKind.ROLE, fastSpans[0].kind)
        assertEquals("task", fastSpans[0].target)

        // Line-numbered file mention & unbracketed session ID
        val linePrompt = "看看 @apps/desktop/internal/gui/app.go:L42 和 @sess_abc123"
        val lineSpans = findMentionSpans(linePrompt, lookup)
        assertEquals(2, lineSpans.size)
        assertEquals(
            "@apps/desktop/internal/gui/app.go:L42",
            linePrompt.substring(lineSpans[0].start, lineSpans[0].end),
        )
        assertEquals(MentionSpanKind.FILE, lineSpans[0].kind)
        assertEquals(42, lineSpans[0].startLine)
        assertEquals("@sess_abc123", linePrompt.substring(lineSpans[1].start, lineSpans[1].end))
        assertEquals(MentionSpanKind.SESSION, lineSpans[1].kind)
        assertEquals("sess_abc123", lineSpans[1].target)
    }

    @Test
    fun `findMentionSpans enforces airtight false-positive guards`() {
        val lookup = buildComposerMentionLookup(
            sessions = sampleSessions(),
            roles = sampleHostRoles(),
            worktreeFiles = sampleFiles(),
            currentSessionId = "sess_current",
            projectId = "proj-1",
        )

        val guard =
            """Mail a@task.com and dev@review, check @task/foo.go and @task.go, skip [@task], @[Unmatched @task title], and @"docs/Q3 Budget 2026.xlsx""""
        val spans = findMentionSpans(guard, lookup)

        assertTrue(
            "Expected zero false-positive role spans, got: $spans",
            spans.none { it.kind == MentionSpanKind.ROLE },
        )
        assertEquals(
            listOf("@task/foo.go", "@task.go", """@"docs/Q3 Budget 2026.xlsx""""),
            spans.map { guard.substring(it.start, it.end) },
        )
        assertTrue(spans.all { it.kind == MentionSpanKind.FILE })
    }

    @Test
    fun `buildBubbleMentionLookup produces zero false positives on unattached mentions`() {
        val atts = listOf(
            ContextAttachment(
                kind = ProtocolConstants.ATTACHMENT_SESSION,
                path = "sess-1",
                content = "Auth Rewrite",
            ),
            ContextAttachment(
                kind = ProtocolConstants.CONTEXT_ATTACHMENT_ROLE,
                path = "task",
                content = "droid/deepseek-v4.1-flash-1017",
            ),
            ContextAttachment(
                kind = ProtocolConstants.ATTACHMENT_FILE,
                path = "cmd/skeind/main.go",
            ),
        )
        val annotations = listOf(
            InlineAnnotation(
                filePath = "pkg/protocol/mentions.go",
                line = 95,
            ),
        )
        val lookup = buildBubbleMentionLookup(attachments = atts, annotations = annotations)
        val text =
            "Ask @task and @unattached_role to check @main.go, @mentions.go:L95, and @other.go with @[Auth Rewrite] and @foo"
        val spans = findMentionSpans(text, lookup)

        assertEquals(
            listOf("@task", "@main.go", "@mentions.go:L95", "@[Auth Rewrite]"),
            spans.map { text.substring(it.start, it.end) },
        )
        assertEquals(
            listOf(
                MentionSpanKind.ROLE,
                MentionSpanKind.FILE,
                MentionSpanKind.FILE,
                MentionSpanKind.SESSION,
            ),
            spans.map { it.kind },
        )
        assertEquals(95, spans[2].startLine)
    }

    @Test
    fun `MentionHighlightVisualTransformation preserves text length identity mapping and distinct kind colors`() {
        val colors = skeinColorsFor(SkeinThemeId.SKEIN_DARK)
        val tokens = colors.tokens
        val sessionColor = mentionSpanColor(MentionSpanKind.SESSION, colors, tokens)
        val roleColor = mentionSpanColor(MentionSpanKind.ROLE, colors, tokens)
        val fileColor = mentionSpanColor(MentionSpanKind.FILE, colors, tokens)

        assertEquals(tokens.statusWorking, sessionColor)
        assertEquals(colors.accent, roleColor)
        assertEquals(tokens.colleague2, fileColor)
        assertNotEquals(sessionColor, roleColor)
        assertNotEquals(roleColor, fileColor)

        val lookup = MentionLookup(
            sessionByTitle = mapOf("auth rewrite" to MentionSessionRef(id = "sess-1", title = "Auth Rewrite")),
            roles = mapOf("task" to MentionRoleRef(name = "task")),
            uniqueFileBase = mapOf("app.go" to "apps/desktop/internal/gui/app.go"),
        )
        val vt = MentionHighlightVisualTransformation(
            lookup = lookup,
            sessionColor = sessionColor,
            roleColor = roleColor,
            fileColor = fileColor,
            surfaceBg = colors.composerBg,
        )

        val raw = "邀请@task看@app.go并对照@[Auth Rewrite]"
        val transformed = vt.filter(AnnotatedString(raw))

        assertEquals(raw, transformed.text.text)
        assertEquals(raw.length, transformed.text.length)
        assertEquals(OffsetMapping.Identity, transformed.offsetMapping)

        val styled = transformed.text.spanStyles
        assertEquals(3, styled.size)

        // @task -> ROLE
        assertEquals("@task", raw.substring(styled[0].start, styled[0].end))
        assertEquals(roleColor, styled[0].item.color)
        assertEquals(FontWeight.SemiBold, styled[0].item.fontWeight)

        // @app.go -> FILE
        assertEquals("@app.go", raw.substring(styled[1].start, styled[1].end))
        assertEquals(fileColor, styled[1].item.color)
        assertEquals(FontWeight.Medium, styled[1].item.fontWeight)
        assertEquals(FontFamily.Monospace, styled[1].item.fontFamily)

        // @[Auth Rewrite] -> SESSION
        assertEquals("@[Auth Rewrite]", raw.substring(styled[2].start, styled[2].end))
        assertEquals(sessionColor, styled[2].item.color)
        assertEquals(FontWeight.SemiBold, styled[2].item.fontWeight)
    }

    @Test
    fun `buildUserBubbleAnnotatedText layers mention styles and search highlights cleanly`() {
        val colors = skeinColorsFor(SkeinThemeId.SKEIN_LIGHT)
        val tokens = colors.tokens
        val atts = listOf(
            ContextAttachment(
                kind = ProtocolConstants.ATTACHMENT_SESSION,
                path = "sess-1",
                content = "Harness端订阅用量统计实现",
            ),
            ContextAttachment(
                kind = ProtocolConstants.CONTEXT_ATTACHMENT_ROLE,
                path = "task",
                content = "droid/deepseek-v4.1-flash-1017",
            ),
            ContextAttachment(
                kind = ProtocolConstants.ATTACHMENT_FILE,
                path = "apps/desktop/internal/gui/app.go",
            ),
        )
        val raw = "邀请@task审查@app.go并对照@[Harness端订阅用量统计实现]，同时忽略@unattached"
        val annotated = buildUserBubbleAnnotatedText(
            text = raw,
            attachments = atts,
            annotations = emptyList(),
            searchQuery = "app.go",
            sessionColor = tokens.statusWorking,
            roleColor = colors.accent,
            fileColor = tokens.colleague2,
            bubbleBg = colors.surfaceInset,
            searchHighlightBg = colors.badgeWarning,
            searchHighlightFg = colors.text,
        )

        assertEquals(raw, annotated.text)
        // 3 mention styles + 1 search highlight layered after mentions
        assertEquals(4, annotated.spanStyles.size)

        assertEquals("@task", raw.substring(annotated.spanStyles[0].start, annotated.spanStyles[0].end))
        assertEquals(colors.accent, annotated.spanStyles[0].item.color)

        assertEquals("@app.go", raw.substring(annotated.spanStyles[1].start, annotated.spanStyles[1].end))
        assertEquals(tokens.colleague2, annotated.spanStyles[1].item.color)

        assertEquals(
            "@[Harness端订阅用量统计实现]",
            raw.substring(annotated.spanStyles[2].start, annotated.spanStyles[2].end),
        )
        assertEquals(tokens.statusWorking, annotated.spanStyles[2].item.color)

        // Search highlight layered last so it overrides on top
        val searchRange = annotated.spanStyles[3]
        assertEquals("app.go", raw.substring(searchRange.start, searchRange.end))
        assertEquals(colors.badgeWarning, searchRange.item.background)
        assertEquals(colors.text, searchRange.item.color)
        assertEquals(FontWeight.SemiBold, searchRange.item.fontWeight)
    }

    @Test
    fun `extractFileMentions extractRoleMentionAttachments and mergeComposerMentionAttachments handle CJK glued mentions`() {
        val roles = sampleHostRoles()
        val files = sampleFiles()

        // extractFileMentions handles CJK prefixes, CJK punctuation, and quoted spaces while skipping @[...]
        val extractedFiles = extractFileMentions(
            """请看@app.go，以及@"docs/Q3 Budget 2026.xlsx"和@docs/方案.md，对照@[Harness端订阅用量统计实现]""",
        )
        assertEquals(
            listOf("app.go", "docs/Q3 Budget 2026.xlsx", "docs/方案.md"),
            extractedFiles,
        )

        // extractRoleMentionAttachments handles CJK glued mentions like 邀请@task一起做商议
        val extractedRoles = extractRoleMentionAttachments(
            text = "邀请@task一起做商议，再让@review复核，不要重复触发@fast和a@task.com或[@review]",
            roles = roles,
        )
        assertEquals(listOf("task", "review"), extractedRoles.map { it.path })

        // mergeComposerMentionAttachments resolves CJK glued roles AND glued files (no punctuation or with punctuation)
        val merged = mergeComposerMentionAttachments(
            text = "邀请@task一起做商议，请看@app.go这个文件，@app.go，优化，还有@docs/方案.md",
            existing = emptyList(),
            worktreeFiles = files,
            roles = roles,
        )
        val roleAtts = merged.filter { it.kind == ProtocolConstants.CONTEXT_ATTACHMENT_ROLE }
        val fileAtts = merged.filter { it.kind == ProtocolConstants.ATTACHMENT_FILE }

        assertEquals(listOf("task"), roleAtts.map { it.path })
        assertEquals(
            listOf("apps/desktop/internal/gui/app.go", "docs/方案.md"),
            fileAtts.map { it.path },
        )
    }

    @Test
    fun `directory autocomplete ranking, display base, live highlight, and attachment extraction stay aligned with desktop`() {
        val files = listOf(
            "README.md",
            "apps/desktop/internal/gui/app.go",
            "apps/desktop/internal/gui/settings.go",
            "docs/design specs/v2.md",
            "internal/transport/tls.go",
        )
        val dirs = extractWorkspaceDirectories(files)
        assertEquals(
            listOf(
                "apps/",
                "apps/desktop/",
                "apps/desktop/internal/",
                "apps/desktop/internal/gui/",
                "docs/",
                "docs/design specs/",
                "internal/",
                "internal/transport/",
            ),
            dirs,
        )
        assertEquals("gui/", mentionPathDisplayBase("apps/desktop/internal/gui/"))
        assertEquals("app.go", mentionPathDisplayBase("apps/desktop/internal/gui/app.go"))
        assertEquals("""@"docs/design specs/"""", formatFileMentionToken("docs/design specs/"))

        // Exact folder basename match ranks first ahead of files inside it.
        val guiMatches = rankFileAutocompleteCandidates(
            worktreeFiles = files,
            modifiedFiles = emptySet(),
            query = "gui",
        )
        assertTrue(guiMatches.isNotEmpty())
        assertEquals("apps/desktop/internal/gui/", guiMatches.first().path)
        assertTrue(guiMatches.first().isDir)

        // Trailing-slash directory query ranks exact directory first, followed by direct children.
        val slashMatches = rankFileAutocompleteCandidates(
            worktreeFiles = files,
            modifiedFiles = emptySet(),
            query = "apps/desktop/internal/gui/",
        )
        assertEquals("apps/desktop/internal/gui/", slashMatches[0].path)
        assertTrue(slashMatches[0].isDir)
        assertTrue(slashMatches.drop(1).any { it.path == "apps/desktop/internal/gui/app.go" && !it.isDir })

        // Live composer highlighting & submission resolve both unquoted and spaced quoted folders.
        val lookup = buildComposerMentionLookup(
            roles = sampleHostRoles(),
            worktreeFiles = files,
        )
        val prompt = """请让@review检查@apps/desktop/internal/gui/和@"docs/design specs/"目录"""
        val spans = findMentionSpans(prompt, lookup)
        assertEquals(3, spans.size)
        assertEquals(MentionSpanKind.ROLE, spans[0].kind)
        assertEquals("apps/desktop/internal/gui/", spans[1].target)
        assertEquals("gui/", spans[1].label)
        assertEquals("docs/design specs/", spans[2].target)
        assertEquals("design specs/", spans[2].label)

        val merged = mergeComposerMentionAttachments(
            text = prompt,
            existing = emptyList(),
            worktreeFiles = files,
            roles = sampleHostRoles(),
        )
        val filePaths = merged
            .filter { it.kind == ProtocolConstants.ATTACHMENT_FILE }
            .map { it.path }
        assertEquals(
            listOf("apps/desktop/internal/gui/", "docs/design specs/"),
            filePaths,
        )
    }
}
