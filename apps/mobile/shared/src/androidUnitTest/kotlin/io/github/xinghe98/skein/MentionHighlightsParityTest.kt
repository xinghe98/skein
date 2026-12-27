package io.github.xinghe98.skein

import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.OffsetMapping
import androidx.compose.ui.text.input.TextFieldValue
import io.github.xinghe98.skein.platform.mergeComposerUploadedAttachmentsWithOrdinals
import io.github.xinghe98.skein.protocol.ContextAttachment
import io.github.xinghe98.skein.protocol.InlineAnnotation
import io.github.xinghe98.skein.protocol.ModelRoleTarget
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ResolvedModelRole
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.IMAGE_MENTION_PREFIX
import io.github.xinghe98.skein.ui.components.MentionHighlightOutputTransformation
import io.github.xinghe98.skein.ui.components.MentionHighlightVisualTransformation
import io.github.xinghe98.skein.ui.components.MentionLookup
import io.github.xinghe98.skein.ui.components.MentionRoleRef
import io.github.xinghe98.skein.ui.components.MentionSessionRef
import io.github.xinghe98.skein.ui.components.MentionSpanKind
import io.github.xinghe98.skein.ui.components.buildBubbleMentionLookup
import io.github.xinghe98.skein.ui.components.buildComposerMentionLookup
import io.github.xinghe98.skein.ui.components.buildMentionImagesMap
import io.github.xinghe98.skein.ui.components.buildUserBubbleAnnotatedText
import io.github.xinghe98.skein.ui.components.extractFileMentions
import io.github.xinghe98.skein.ui.components.extractWorkspaceDirectories
import io.github.xinghe98.skein.ui.components.findMentionSpans
import io.github.xinghe98.skein.ui.components.formatFileMentionToken
import io.github.xinghe98.skein.ui.components.formatImageMentionToken
import io.github.xinghe98.skein.ui.components.imageAttachmentOrdinal
import io.github.xinghe98.skein.ui.components.imageAttachmentOrdinals
import io.github.xinghe98.skein.ui.components.insertImageMentionsAtSelection
import io.github.xinghe98.skein.ui.components.mentionPathDisplayBase
import io.github.xinghe98.skein.ui.components.rankFileAutocompleteCandidates
import io.github.xinghe98.skein.ui.components.removeImageMentionAndRenumber
import io.github.xinghe98.skein.ui.components.isCjkWordChar
import io.github.xinghe98.skein.ui.components.isMentionPrefixBoundary
import io.github.xinghe98.skein.ui.components.isRoleMentionSuffixBoundary
import io.github.xinghe98.skein.ui.components.mentionSpanColor
import io.github.xinghe98.skein.ui.components.textMayContainMention
import io.github.xinghe98.skein.ui.screens.extractRoleMentionAttachments
import io.github.xinghe98.skein.ui.screens.mergeComposerMentionAttachments
import io.github.xinghe98.skein.ui.theme.skeinColorsFor
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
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

    @Test
    fun `imageAttachmentOrdinals imageAttachmentOrdinal and buildMentionImagesMap mirror Go Layer 1 rules`() {
        assertEquals("[Image #", IMAGE_MENTION_PREFIX)
        assertEquals("", formatImageMentionToken(0))
        assertEquals("", formatImageMentionToken(-3))
        assertEquals("[Image #1]", formatImageMentionToken(1))
        assertEquals("[Image #12]", formatImageMentionToken(12))
        assertTrue(textMayContainMention("see @task"))
        assertTrue(textMayContainMention("see [Image #1]"))
        assertFalse(textMayContainMention("plain text without mentions"))

        val goFile = ContextAttachment(kind = ProtocolConstants.ATTACHMENT_FILE, path = "cmd/skeind/main.go")
        val pngImg = ContextAttachment(
            kind = ProtocolConstants.ATTACHMENT_FILE,
            path = "screenshot-150405.png",
            content = "data:image/png;base64,iVBORw0KGgo=",
        )
        val sessPng = ContextAttachment(
            kind = ProtocolConstants.ATTACHMENT_SESSION,
            path = "sess-1.png",
            content = "Should never be image",
        )
        val roleImg = ContextAttachment(
            kind = ProtocolConstants.CONTEXT_ATTACHMENT_ROLE,
            path = "review",
            content = "data:image/png;base64,ignored",
        )
        val webpImg = ContextAttachment(
            kind = ProtocolConstants.ATTACHMENT_FILE,
            path = ".skein/inbox/20261227-150410_diagram.webp",
        )
        val kindImg = ContextAttachment(kind = "image", path = "blob-without-ext")
        val svgImg = ContextAttachment(kind = ProtocolConstants.ATTACHMENT_FILE, path = "assets/icon.svg")

        val atts = listOf(goFile, pngImg, sessPng, roleImg, webpImg, kindImg, svgImg)
        assertEquals(listOf(0, 1, 0, 0, 2, 3, 4), imageAttachmentOrdinals(atts))
        assertEquals(emptyList<Int>(), imageAttachmentOrdinals(emptyList()))

        // Reference equality and value equality both resolve exact 1-based image ordinals.
        assertEquals(1, imageAttachmentOrdinal(atts, pngImg))
        assertEquals(1, imageAttachmentOrdinal(atts, pngImg.copy(kind = "FILE")))
        assertEquals(2, imageAttachmentOrdinal(atts, webpImg))
        assertEquals(3, imageAttachmentOrdinal(atts, kindImg))
        assertEquals(4, imageAttachmentOrdinal(atts, svgImg))
        assertEquals(0, imageAttachmentOrdinal(atts, goFile))
        assertEquals(0, imageAttachmentOrdinal(atts, sessPng))
        assertEquals(0, imageAttachmentOrdinal(atts, roleImg))
        assertEquals(
            0,
            imageAttachmentOrdinal(atts, ContextAttachment(kind = "file", path = "missing.png")),
        )

        // When two equal copies exist in the list, reference equality picks the exact instance.
        val dupA = ContextAttachment(kind = "file", path = "same.png", content = "SAME")
        val dupB = ContextAttachment(kind = "file", path = "same.png", content = "SAME")
        assertEquals(1, imageAttachmentOrdinal(listOf(dupA, dupB), dupA))
        assertEquals(2, imageAttachmentOrdinal(listOf(dupA, dupB), dupB))

        val imgMap = buildMentionImagesMap(atts)
        assertEquals(4, imgMap.size)
        assertEquals("screenshot-150405.png", imgMap[1]?.path)
        assertEquals("screenshot-150405.png", imgMap[1]?.label)
        assertEquals(".skein/inbox/20261227-150410_diagram.webp", imgMap[2]?.path)
        assertEquals("20261227-150410_diagram.webp", imgMap[2]?.label)
        assertEquals("blob-without-ext", imgMap[3]?.path)
        assertEquals("assets/icon.svg", imgMap[4]?.path)
        assertEquals("icon.svg", imgMap[4]?.label)
    }

    @Test
    fun `insertImageMentionsAtSelection mirrors Go InsertImageMentionsAtRange across spacing and selection cases`() {
        data class Case(
            val name: String,
            val text: String,
            val selection: TextRange,
            val ordinals: List<Int>,
            val wantText: String,
            val wantCursor: Int,
        )

        val cases = listOf(
            Case(
                name = "empty input single image adds trailing space",
                text = "",
                selection = TextRange(0),
                ordinals = listOf(1),
                wantText = "[Image #1] ",
                wantCursor = "[Image #1] ".length,
            ),
            Case(
                name = "after CJK prose inserts leading and trailing spaces",
                text = "请看这个报错",
                selection = TextRange("请看这个报错".length),
                ordinals = listOf(1),
                wantText = "请看这个报错 [Image #1] ",
                wantCursor = "请看这个报错 [Image #1] ".length,
            ),
            Case(
                name = "consecutive paste after trailing space avoids double space",
                text = "[Image #1] ",
                selection = TextRange("[Image #1] ".length),
                ordinals = listOf(2),
                wantText = "[Image #1] [Image #2] ",
                wantCursor = "[Image #1] [Image #2] ".length,
            ),
            Case(
                name = "middle of CJK prose inserts spaces on both sides",
                text = "对比和这个",
                selection = TextRange("对比".length),
                ordinals = listOf(1),
                wantText = "对比 [Image #1] 和这个",
                wantCursor = "对比 [Image #1] ".length,
            ),
            Case(
                name = "before existing space omits extra trailing space",
                text = "compare and that",
                selection = TextRange("compare".length),
                ordinals = listOf(1),
                wantText = "compare [Image #1] and that",
                wantCursor = "compare [Image #1]".length,
            ),
            Case(
                name = "inside parentheses omits outer spaces",
                text = "check()",
                selection = TextRange("check(".length),
                ordinals = listOf(1),
                wantText = "check([Image #1])",
                wantCursor = "check([Image #1]".length,
            ),
            Case(
                name = "before CJK punctuation omits trailing space",
                text = "看看，谢谢",
                selection = TextRange("看看".length),
                ordinals = listOf(1),
                wantText = "看看 [Image #1]，谢谢",
                wantCursor = "看看 [Image #1]".length,
            ),
            Case(
                name = "replaces selected range cleanly",
                text = "看看旧图的问题",
                selection = TextRange("看看".length, "看看旧图".length),
                ordinals = listOf(1),
                wantText = "看看 [Image #1] 的问题",
                wantCursor = "看看 [Image #1] ".length,
            ),
            Case(
                name = "batch multi-image paste separates tokens with single space",
                text = "对比",
                selection = TextRange("对比".length),
                ordinals = listOf(1, 2),
                wantText = "对比 [Image #1] [Image #2] ",
                wantCursor = "对比 [Image #1] [Image #2] ".length,
            ),
            Case(
                name = "reversed selection bounds are normalized",
                text = "hello world",
                selection = TextRange("hello world".length, "hello ".length),
                ordinals = listOf(1),
                wantText = "hello [Image #1] ",
                wantCursor = "hello [Image #1] ".length,
            ),
        )

        cases.forEach { tc ->
            val input = TextFieldValue(
                text = tc.text,
                selection = tc.selection,
                composition = TextRange(0, tc.text.length),
            )
            val got = insertImageMentionsAtSelection(input, tc.ordinals)
            assertEquals(tc.name, tc.wantText, got.text)
            assertEquals(tc.name, TextRange(tc.wantCursor), got.selection)
            assertNull("${tc.name}: composition must be cleared", got.composition)
        }

        // Empty or non-positive ordinals are a no-op
        val noopInput = TextFieldValue(text = "keep me", selection = TextRange(2, 4))
        assertEquals(noopInput, insertImageMentionsAtSelection(noopInput, listOf(0, -1)))
        assertEquals(noopInput, insertImageMentionsAtSelection(noopInput, emptyList()))
    }

    @Test
    fun `removeImageMentionAndRenumber mirrors Go RemoveImageMentionAndRenumber including code protection`() {
        data class Case(
            val name: String,
            val text: String,
            val cursor: Int,
            val removedOrdinal: Int,
            val wantText: String,
            val wantCursor: Int,
        )

        val cases = listOf(
            Case(
                name = "sole token with trailing space becomes empty",
                text = "[Image #1] ",
                cursor = "[Image #1] ".length,
                removedOrdinal = 1,
                wantText = "",
                wantCursor = 0,
            ),
            Case(
                name = "remove first of two renumbers second and keeps clean spacing",
                text = "[Image #1] [Image #2] ",
                cursor = "[Image #1] [Image #2] ".length,
                removedOrdinal = 1,
                wantText = "[Image #1] ",
                wantCursor = "[Image #1] ".length,
            ),
            Case(
                name = "remove second of two preserves trailing space after first",
                text = "[Image #1] [Image #2] ",
                cursor = "[Image #1] [Image #2] ".length,
                removedOrdinal = 2,
                wantText = "[Image #1] ",
                wantCursor = "[Image #1] ".length,
            ),
            Case(
                name = "remove middle token in CJK prose with enumeration comma shifts #3 to #2",
                text = "对比 [Image #1]、[Image #2] 和 [Image #3] 的差异",
                cursor = "对比 [Image #1]、[Image #2] 和 [Image #3] 的差异".length,
                removedOrdinal = 2,
                wantText = "对比 [Image #1]、和 [Image #2] 的差异",
                wantCursor = "对比 [Image #1]、和 [Image #2] 的差异".length,
            ),
            Case(
                name = "remove first in prose shifts #2 to #1 and preserves cursor before later text",
                text = "请看 [Image #1] 和 [Image #2] 哪里不同",
                cursor = "请看 [Image #1] ".length,
                removedOrdinal = 1,
                wantText = "请看 和 [Image #1] 哪里不同",
                wantCursor = "请看 ".length,
            ),
            Case(
                name = "trailing token at end trims preceding space",
                text = "请看 [Image #1]",
                cursor = "请看 [Image #1]".length,
                removedOrdinal = 1,
                wantText = "请看",
                wantCursor = "请看".length,
            ),
            Case(
                name = "token before CJK comma trims preceding space",
                text = "看看 [Image #1]，谢谢",
                cursor = "看看 [Image #1]".length,
                removedOrdinal = 1,
                wantText = "看看，谢谢",
                wantCursor = "看看".length,
            ),
            Case(
                name = "duplicate occurrences of removed ordinal all removed cleanly",
                text = "[Image #1] [Image #1] ",
                cursor = "[Image #1] [Image #1] ".length,
                removedOrdinal = 1,
                wantText = "",
                wantCursor = 0,
            ),
            Case(
                name = "inline-backtick mentions are untouched while real mentions update",
                text = "说明 `[Image #1]` 和 `[Image #2]`，真实引用 [Image #1] 与 [Image #2] ",
                cursor = "说明 `[Image #1]` 和 `[Image #2]`，真实引用 [Image #1] 与 [Image #2] ".length,
                removedOrdinal = 1,
                wantText = "说明 `[Image #1]` 和 `[Image #2]`，真实引用 与 [Image #1] ",
                wantCursor = "说明 `[Image #1]` 和 `[Image #2]`，真实引用 与 [Image #1] ".length,
            ),
            Case(
                name = "fenced code-block mentions are untouched while real mentions update",
                text = "```text\n[Image #1] [Image #2]\n```\n看 [Image #1] 和 [Image #2]",
                cursor = "```text\n[Image #1] [Image #2]\n```\n看 [Image #1] 和 [Image #2]".length,
                removedOrdinal = 1,
                wantText = "```text\n[Image #1] [Image #2]\n```\n看 和 [Image #1]",
                wantCursor = "```text\n[Image #1] [Image #2]\n```\n看 和 [Image #1]".length,
            ),
        )

        cases.forEach { tc ->
            val input = TextFieldValue(text = tc.text, selection = TextRange(tc.cursor))
            val got = removeImageMentionAndRenumber(input, tc.removedOrdinal)
            assertEquals(tc.name, tc.wantText, got.text)
            assertEquals(tc.name, TextRange(tc.wantCursor), got.selection)
            assertNull("${tc.name}: composition must be cleared", got.composition)
        }

        // Only code-protected token => no-op preserving original TextFieldValue
        val onlyCode = TextFieldValue("`[Image #1]`", selection = TextRange(4))
        assertEquals(onlyCode, removeImageMentionAndRenumber(onlyCode, 1))
    }

    @Test
    fun `mergeComposerUploadedAttachmentsWithOrdinals tracks new batch disambiguated duplicate and mixed ordinals`() {
        val imgA = ContextAttachment(kind = "file", path = "shot.png", content = "AAA")
        val imgB = ContextAttachment(kind = "file", path = "chart.webp", content = "BBB")
        val docFile = ContextAttachment(kind = "file", path = "notes.txt", content = "hello")

        // 1. Single new image
        val single = mergeComposerUploadedAttachmentsWithOrdinals(emptyList(), listOf(imgA))
        assertEquals(listOf(imgA), single.merged)
        assertEquals(listOf(1), single.insertedImageOrdinals)

        // 2. Batch with mixed non-image + image
        val mixed = mergeComposerUploadedAttachmentsWithOrdinals(
            existing = single.merged,
            incoming = listOf(docFile, imgB),
        )
        assertEquals(listOf("shot.png", "notes.txt", "chart.webp"), mixed.merged.map { it.path })
        assertEquals(listOf(2), mixed.insertedImageOrdinals)

        // 3. Exact duplicate image reuses existing ordinal without duplicating attachment
        val dupReuse = mergeComposerUploadedAttachmentsWithOrdinals(
            existing = mixed.merged,
            incoming = listOf(imgA.copy(kind = "FILE"), docFile, imgB),
        )
        assertEquals(mixed.merged, dupReuse.merged)
        assertEquals(listOf(1, 2), dupReuse.insertedImageOrdinals)

        // 4. Same filename with different bytes disambiguates and increments ordinal
        val sameNameNew = ContextAttachment(kind = "file", path = "shot.png", content = "CCC")
        val sameNameNew2 = ContextAttachment(kind = "file", path = "shot.png", content = "DDD")
        val disambig = mergeComposerUploadedAttachmentsWithOrdinals(
            existing = mixed.merged,
            incoming = listOf(sameNameNew, sameNameNew2),
        )
        assertEquals(
            listOf("shot.png", "notes.txt", "chart.webp", "shot-2.png", "shot-3.png"),
            disambig.merged.map { it.path },
        )
        assertEquals(listOf(3, 4), disambig.insertedImageOrdinals)
    }

    @Test
    fun `findMentionSpans visual output transformations and user bubble highlight image mentions with colleague4`() {
        val colors = skeinColorsFor(SkeinThemeId.SKEIN_DARK)
        val tokens = colors.tokens
        val sessionColor = mentionSpanColor(MentionSpanKind.SESSION, colors, tokens)
        val roleColor = mentionSpanColor(MentionSpanKind.ROLE, colors, tokens)
        val fileColor = mentionSpanColor(MentionSpanKind.FILE, colors, tokens)
        val imageColor = mentionSpanColor(MentionSpanKind.IMAGE, colors, tokens)

        assertEquals(tokens.colleague4, imageColor)
        assertNotEquals(imageColor, fileColor)
        assertNotEquals(imageColor, roleColor)
        assertNotEquals(imageColor, sessionColor)

        val atts = listOf(
            ContextAttachment(
                kind = ProtocolConstants.CONTEXT_ATTACHMENT_ROLE,
                path = "review",
                content = "codex/gpt-5.3",
            ),
            ContextAttachment(
                kind = ProtocolConstants.ATTACHMENT_FILE,
                path = "apps/desktop/internal/gui/app.go",
            ),
            ContextAttachment(
                kind = ProtocolConstants.ATTACHMENT_FILE,
                path = ".skein/inbox/20261227-150405_screenshot-150405.png",
            ),
            ContextAttachment(
                kind = ProtocolConstants.ATTACHMENT_FILE,
                path = "diagram.webp",
                content = "data:image/webp;base64,UklGRg==",
            ),
        )

        val bubbleLookup = buildBubbleMentionLookup(attachments = atts)
        val mixedText =
            "请 @review 对照 [Image #1] 和 [Image #2] 检查 @app.go，忽略 [Image #3]、[Image #0]、[Image #01] 以及 `[Image #1]`"
        val spans = findMentionSpans(mixedText, bubbleLookup)
        assertEquals(4, spans.size)
        assertEquals(
            listOf("@review", "[Image #1]", "[Image #2]", "@app.go"),
            spans.map { mixedText.substring(it.start, it.end) },
        )
        assertEquals(
            listOf(
                MentionSpanKind.ROLE,
                MentionSpanKind.IMAGE,
                MentionSpanKind.IMAGE,
                MentionSpanKind.FILE,
            ),
            spans.map { it.kind },
        )
        assertEquals(".skein/inbox/20261227-150405_screenshot-150405.png", spans[1].target)
        assertEquals("20261227-150405_screenshot-150405.png", spans[1].label)
        assertEquals("diagram.webp", spans[2].target)

        // Fenced code block also protects [Image #1] from false highlighting
        val fencedText = "```\n[Image #1]\n```\n对照 [Image #1]"
        val fencedSpans = findMentionSpans(fencedText, bubbleLookup)
        assertEquals(1, fencedSpans.size)
        assertEquals(fencedText.lastIndexOf("[Image #1]"), fencedSpans[0].start)

        // Zero image attachments => zero false positives for [Image #1]
        val noImgLookup = buildBubbleMentionLookup(
            attachments = listOf(
                ContextAttachment(kind = ProtocolConstants.ATTACHMENT_FILE, path = "cmd/skeind/main.go"),
            ),
        )
        assertTrue(findMentionSpans("See [Image #1] here", noImgLookup).isEmpty())

        // Composer lookup with attachments highlights image-only prompt (no '@' anywhere)
        val composerLookup = buildComposerMentionLookup(attachments = atts)
        val imageOnlyPrompt = "看看 [Image #1] 和 [Image #2]，忽略 [Image #3] 与 `[Image #1]`"
        val vt = MentionHighlightVisualTransformation(
            lookup = composerLookup,
            sessionColor = sessionColor,
            roleColor = roleColor,
            fileColor = fileColor,
            surfaceBg = colors.composerBg,
            imageColor = imageColor,
        )
        val vtResult = vt.filter(AnnotatedString(imageOnlyPrompt))
        assertEquals(imageOnlyPrompt, vtResult.text.text)
        assertEquals(OffsetMapping.Identity, vtResult.offsetMapping)
        assertEquals(2, vtResult.text.spanStyles.size)
        vtResult.text.spanStyles.forEachIndexed { idx, styled ->
            val expectedTok = if (idx == 0) "[Image #1]" else "[Image #2]"
            assertEquals(expectedTok, imageOnlyPrompt.substring(styled.start, styled.end))
            assertEquals(imageColor, styled.item.color)
            assertEquals(lerp(colors.composerBg, imageColor, 0.14f), styled.item.background)
            assertEquals(FontWeight.SemiBold, styled.item.fontWeight)
            assertNull(styled.item.fontFamily)
        }

        // MentionHighlightOutputTransformation computes identical image span styles without '@'
        val ot = MentionHighlightOutputTransformation(
            lookup = composerLookup,
            sessionColor = sessionColor,
            roleColor = roleColor,
            fileColor = fileColor,
            surfaceBg = colors.composerBg,
            imageColor = imageColor,
        )
        val otStyles = ot.computeSpanStyles(imageOnlyPrompt)
        assertEquals(vtResult.text.spanStyles, otStyles)

        // User bubble annotated text highlights [Image #1] & [Image #2] with colleague4
        val bubbleBg = colors.surfaceHover
        val annotated = buildUserBubbleAnnotatedText(
            text = imageOnlyPrompt,
            attachments = atts,
            annotations = emptyList(),
            searchQuery = "",
            sessionColor = sessionColor,
            roleColor = roleColor,
            fileColor = fileColor,
            bubbleBg = bubbleBg,
            searchHighlightBg = colors.badgeWarning,
            searchHighlightFg = colors.text,
            imageColor = imageColor,
        )
        assertEquals(2, annotated.spanStyles.size)
        assertEquals("[Image #1]", imageOnlyPrompt.substring(annotated.spanStyles[0].start, annotated.spanStyles[0].end))
        assertEquals(imageColor, annotated.spanStyles[0].item.color)
        assertEquals(lerp(bubbleBg, imageColor, 0.14f), annotated.spanStyles[0].item.background)
        assertEquals(FontWeight.SemiBold, annotated.spanStyles[0].item.fontWeight)
        assertEquals("[Image #2]", imageOnlyPrompt.substring(annotated.spanStyles[1].start, annotated.spanStyles[1].end))
        assertEquals(imageColor, annotated.spanStyles[1].item.color)
    }
}
