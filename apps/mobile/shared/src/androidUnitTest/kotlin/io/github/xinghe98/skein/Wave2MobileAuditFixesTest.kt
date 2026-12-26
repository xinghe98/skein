package io.github.xinghe98.skein

import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.ImageBitmapConfig
import androidx.compose.ui.graphics.colorspace.ColorSpace
import androidx.compose.ui.graphics.colorspace.ColorSpaces
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import io.github.xinghe98.skein.ui.components.MarkdownLinkTarget
import io.github.xinghe98.skein.bridge.LocalPresenterRules
import io.github.xinghe98.skein.bridge.applyPatchedSessionStateToSessions
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.platform.WorkspaceImageBitmapCache
import io.github.xinghe98.skein.platform.fnv1a64Hex
import io.github.xinghe98.skein.platform.inlineContentImageCacheKey
import io.github.xinghe98.skein.protocol.ActivityItem
import io.github.xinghe98.skein.protocol.ActivitySummary
import io.github.xinghe98.skein.protocol.ActivitySummaryFallback
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.SubagentCollab
import io.github.xinghe98.skein.protocol.SubagentRunMeta
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineLivePhase
import io.github.xinghe98.skein.protocol.TimelineLiveStatusFallback
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.TimelineRenderItemDto
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.protocol.TurnQueuedPayload
import io.github.xinghe98.skein.protocol.TurnSummary
import io.github.xinghe98.skein.protocol.WorkLogPayload
import io.github.xinghe98.skein.protocol.resolveActiveSubagentsForParent
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.MarkdownAlertKind
import io.github.xinghe98.skein.ui.components.MarkdownBlock
import io.github.xinghe98.skein.ui.components.MarkdownLinkContext
import io.github.xinghe98.skein.ui.components.MarkdownParser
import io.github.xinghe98.skein.ui.components.buildInlineMarkdownAnnotated
import io.github.xinghe98.skein.ui.components.extractMarkdownImageRefs
import io.github.xinghe98.skein.ui.components.highlightMarkdownCodeLines
import io.github.xinghe98.skein.ui.components.markdownAlertTint
import io.github.xinghe98.skein.ui.components.parsePeerTurnPrompt
import io.github.xinghe98.skein.ui.components.resolveActivityAccessLabelKey
import io.github.xinghe98.skein.ui.components.resolveInlineCodeFileLink
import io.github.xinghe98.skein.ui.components.stripMarkdownForPreview
import io.github.xinghe98.skein.ui.screens.TimelineDisplayItem
import io.github.xinghe98.skein.ui.screens.buildInterleavedTimelineItems
import io.github.xinghe98.skein.ui.screens.formatGroupedInt
import io.github.xinghe98.skein.ui.screens.normalizeTurnStopReason
import io.github.xinghe98.skein.ui.screens.resolveThoughtStatusLabel
import io.github.xinghe98.skein.ui.theme.markdownPaletteFor
import io.github.xinghe98.skein.ui.theme.skeinColorsFor
import kotlinx.serialization.json.Json
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

class Wave2MobileAuditFixesTest {

    private val json = Json { ignoreUnknownKeys = true }

    private fun fakeBitmap(w: Int, h: Int): ImageBitmap = object : ImageBitmap {
        override val width: Int = w
        override val height: Int = h
        override val config: ImageBitmapConfig = ImageBitmapConfig.Argb8888
        override val colorSpace: ColorSpace = ColorSpaces.Srgb
        override val hasAlpha: Boolean = true
        override fun readPixels(
            buffer: IntArray,
            startX: Int,
            startY: Int,
            width: Int,
            height: Int,
            bufferOffset: Int,
            stride: Int,
        ) = Unit

        override fun prepareToDraw() = Unit
    }

    @Before
    fun setUp() {
        WorkspaceImageBitmapCache.clearForTest()
    }

    @After
    fun tearDown() {
        WorkspaceImageBitmapCache.clearForTest()
    }

    // -------------------------------------------------------------------------
    // Part 1 — Image Cache True LRU, No Null Poisoning, Alias Byte Deduplication
    // -------------------------------------------------------------------------

    @Test
    fun `WorkspaceImageBitmapCache uses true LRU and never poisons cache on null decode`() {
        // Failed decode (JVM BitmapFactory stub returns null) must NEVER poison the cache key.
        val failed = WorkspaceImageBitmapCache.putAndDecode("retry-key", byteArrayOf(1, 2, 3))
        assertNull(failed)
        assertFalse("Null decode must not poison cache", WorkspaceImageBitmapCache.contains("retry-key"))

        // Subsequent putDecoded succeeds cleanly.
        val bmp = fakeBitmap(64, 64)
        WorkspaceImageBitmapCache.putDecoded("retry-key", bmp)
        assertSame(bmp, WorkspaceImageBitmapCache.get("retry-key"))
        assertTrue(WorkspaceImageBitmapCache.contains("retry-key"))

        WorkspaceImageBitmapCache.clearForTest()

        // True LRU: touching key-a promotes it above key-b before trimming.
        val bmpA = fakeBitmap(2048, 2048) // 16 MiB
        val bmpB = fakeBitmap(2048, 2048) // 16 MiB
        WorkspaceImageBitmapCache.putDecoded("key-a", bmpA)
        WorkspaceImageBitmapCache.putDecoded("key-b", bmpB)
        assertSame(bmpA, WorkspaceImageBitmapCache.get("key-a"))

        WorkspaceImageBitmapCache.trimToMaxBytes(16L * 1024L * 1024L)
        assertTrue("Recently accessed key-a must survive LRU trim", WorkspaceImageBitmapCache.contains("key-a"))
        assertFalse("Least recently used key-b must be evicted", WorkspaceImageBitmapCache.contains("key-b"))
    }

    @Test
    fun `WorkspaceImageBitmapCache putDecoded deduplicates alias byte accounting and fnv1a64Hex distinguishes inputs`() {
        val shared = fakeBitmap(256, 256) // 256 * 256 * 4 = 262,144 bytes
        WorkspaceImageBitmapCache.putDecoded("alias-1", shared)
        WorkspaceImageBitmapCache.putDecoded("alias-2", shared)
        WorkspaceImageBitmapCache.putDecoded("alias-3", shared)

        assertEquals(256L * 256L * 4L, WorkspaceImageBitmapCache.totalBytesForTest())
        assertSame(shared, WorkspaceImageBitmapCache.get("alias-1"))
        assertSame(shared, WorkspaceImageBitmapCache.get("alias-2"))
        assertSame(shared, WorkspaceImageBitmapCache.get("alias-3"))

        val k1 = inlineContentImageCacheKey("inline", "data:image/png;base64,AAAA")
        val k2 = inlineContentImageCacheKey("inline", "data:image/png;base64,AAAB")
        assertNotEquals(k1, k2)
        assertEquals(16, fnv1a64Hex("skein").length)
    }

    // -------------------------------------------------------------------------
    // Part 2 — Markdown Parser, Inline Emphasis, HTML, Math, Footnotes & Links
    // -------------------------------------------------------------------------

    private fun collectClickedWebUrls(
        input: String,
        themeId: SkeinThemeId = SkeinThemeId.SKEIN_LIGHT,
    ): Pair<AnnotatedString, List<String>> {
        val clicked = mutableListOf<String>()
        val ann = buildInlineMarkdownAnnotated(
            input = input,
            colors = skeinColorsFor(themeId),
            onLinkClick = { target ->
                if (target is MarkdownLinkTarget.WebUrl) clicked.add(target.url)
            },
        )
        ann.getLinkAnnotations(0, ann.length).forEach { range ->
            val clickable = range.item as? LinkAnnotation.Clickable
            clickable?.linkInteractionListener?.onClick(clickable)
        }
        return ann to clicked
    }

    @Test
    fun `emphasis handles nested bold italic, links with underscores, and unicode word flanking`() {
        val colors = skeinColorsFor(SkeinThemeId.SKEIN_LIGHT)

        // Nested *italic **bold***
        val nested1 = buildInlineMarkdownAnnotated("*italic **bold***", colors)
        assertEquals("italic bold", nested1.text)
        assertTrue(nested1.spanStyles.any { it.item.fontStyle == FontStyle.Italic && it.start == 0 && it.end == 11 })
        assertTrue(nested1.spanStyles.any { it.item.fontWeight == FontWeight.Bold && it.start == 7 && it.end == 11 })

        // Nested ***bold** italic*
        val nested2 = buildInlineMarkdownAnnotated("***bold** italic*", colors)
        assertEquals("bold italic", nested2.text)
        assertTrue(nested2.spanStyles.any { it.item.fontWeight == FontWeight.Bold && it.start == 0 && it.end == 4 })
        assertTrue(nested2.spanStyles.any { it.item.fontStyle == FontStyle.Italic && it.start == 0 && it.end == 11 })

        // Underscore inside link URL must not close outer italic span
        val (withLink, linkUrls) = collectClickedWebUrls("_see [docs](https://a.com/foo_bar)_")
        assertEquals("see docs", withLink.text)
        assertEquals(listOf("https://a.com/foo_bar"), linkUrls)

        // Unicode intraword underscores must NOT italicize
        val unicodeWords = buildInlineMarkdownAnnotated("café_foo_bar_café", colors)
        assertEquals("café_foo_bar_café", unicodeWords.text)
        assertTrue(unicodeWords.spanStyles.none { it.item.fontStyle == FontStyle.Italic })
    }

    @Test
    fun `block parser supports 4-space code, paren ordered lists, reference links, setext, details, math, footnotes`() {
        val colors = skeinColorsFor(SkeinThemeId.SKEIN_DARK)

        // 4-space indented code block
        val indented = MarkdownParser.parse("Intro\n\n    val x = 1\n    val y = 2")
        val codeBlock = indented.filterIsInstance<MarkdownBlock.CodeBlock>().single()
        assertEquals(listOf("val x = 1", "val y = 2"), codeBlock.lines)

        // Ordered list with ')' marker and 4-space nested list mapping cleanly to level 1 (not 2)
        val listBlocks = MarkdownParser.parse("1) First\n    1) Nested\n2) Second")
        val bullets = listBlocks.filterIsInstance<MarkdownBlock.BulletItem>()
        assertEquals(3, bullets.size)
        assertEquals(0, bullets[0].indentLevel)
        assertEquals(1, bullets[1].indentLevel)
        assertEquals(0, bullets[2].indentLevel)

        // Reference-style links omit definitions and resolve target
        val refBlocks = MarkdownParser.parse("Read [Skein docs][skein] and [Shortcut].\n\n[skein]: https://skein.dev\n[shortcut]: https://example.org")
        val refPara = refBlocks.filterIsInstance<MarkdownBlock.Paragraph>().single()
        val (_, urls) = collectClickedWebUrls(refPara.text, SkeinThemeId.SKEIN_DARK)
        assertEquals(listOf("https://skein.dev", "https://example.org"), urls)

        // Setext headings
        val setext = MarkdownParser.parse("Title One\n===\n\nTitle Two\n---")
        val headings = setext.filterIsInstance<MarkdownBlock.Heading>()
        assertEquals(2, headings.size)
        assertEquals(1, headings[0].level)
        assertEquals("Title One", headings[0].text)
        assertEquals(2, headings[1].level)
        assertEquals("Title Two", headings[1].text)

        // <details><summary> + HTML comment stripping
        val detailsBlocks = MarkdownParser.parse("<!-- secret comment -->\n<details><summary>More info</summary>\nHidden body\n</details>")
        val details = detailsBlocks.filterIsInstance<MarkdownBlock.Details>().single()
        assertEquals("More info", details.summary)
        assertTrue(details.blocks.filterIsInstance<MarkdownBlock.Paragraph>().any { it.text.contains("Hidden body") })

        // Math block + inline math + footnotes
        val mathAndFoot = MarkdownParser.parse(
            "Inline \$a_b + c_d\$ costs \$5 and \$10.[^1]\n\n$$\nx^2 + y^2 = z^2\n$$\n\n[^1]: Footnote detail",
        )
        val para = mathAndFoot.filterIsInstance<MarkdownBlock.Paragraph>().single()
        val paraAnn = buildInlineMarkdownAnnotated(para.text, colors)
        assertTrue("Inline math underscore must not italicize", paraAnn.spanStyles.none { it.item.fontStyle == FontStyle.Italic })
        assertTrue(paraAnn.text.contains("a_b + c_d"))
        assertTrue(paraAnn.text.contains("$5 and $10"))
        val mathBlk = mathAndFoot.filterIsInstance<MarkdownBlock.MathBlock>().single()
        assertEquals("x^2 + y^2 = z^2", mathBlk.expression)
        val footnotes = mathAndFoot.filterIsInstance<MarkdownBlock.Footnotes>().single()
        assertEquals(1, footnotes.items.size)
        assertEquals("1", footnotes.items.first().first)
        assertEquals("Footnote detail", footnotes.items.first().second)
    }

    @Test
    fun `HTML entities, table br, escaped table pipes, Unicode IRI, www links, email autolinks, and escapes work`() {
        val colors = skeinColorsFor(SkeinThemeId.DUSK_LIGHT)

        // HTML entities + escapes
        val entityAnn = buildInlineMarkdownAnnotated("A &amp; B &mdash; &#65; &#x42; \\!\\~", colors)
        assertEquals("A & B — A B !~", entityAnn.text)

        // Unicode bare IRI + CJK trailing punctuation trimming + www. + email autolink
        val (_, urls) = collectClickedWebUrls(
            "见 https://zh.wikipedia.org/wiki/量子计算。 以及 www.example.com 和 <dev@example.com>",
            SkeinThemeId.DUSK_LIGHT,
        )
        assertEquals(
            listOf(
                "https://zh.wikipedia.org/wiki/量子计算",
                "https://www.example.com",
                "mailto:dev@example.com",
            ),
            urls,
        )

        // GFM table with <br/>, row starting with '-' containing '|', and '\\|' column split
        val tableMd = """
            | Col A | Col B |
            | --- | --- |
            | line1<br/>line2 | path\\|next |
            - bullet-like | cell2
        """.trimIndent()
        val table = MarkdownParser.parse(tableMd).filterIsInstance<MarkdownBlock.Table>().single()
        assertEquals(2, table.rows.size)
        assertEquals("line1\nline2", buildInlineMarkdownAnnotated(table.rows[0][0], colors).text)
        assertEquals("path\\", buildInlineMarkdownAnnotated(table.rows[0][1], colors).text)
        assertEquals("- bullet-like", table.rows[1][0])
        assertEquals("cell2", table.rows[1][1])

        // Stateful multiline syntax highlighting
        val palette = markdownPaletteFor(colors)
        val highlighted = highlightMarkdownCodeLines(
            lines = listOf("/* start comment", "still comment */ val x = 1"),
            language = "kotlin",
            palette = palette,
        )
        assertEquals(2, highlighted.size)
        assertTrue(highlighted[1].spanStyles.any { it.item.color == palette.syntaxComment && it.start == 0 })

        // Alert NOTE tint aligns with Desktop Tokens.StatusPlan
        assertEquals(colors.tokens.statusPlan, markdownAlertTint(MarkdownAlertKind.NOTE, colors))

        // stripMarkdownForPreview protects inline code spans and prose pipes
        val preview = stripMarkdownForPreview("Use `*literal*` and a | b")
        assertTrue(preview.contains("*literal*"))
        assertTrue(preview.contains("a | b"))
    }

    @Test
    fun `MarkdownLinks rejects bare domain paths and aligns extractMarkdownImageRefs with Wave 1 Go`() {
        val ctx = MarkdownLinkContext(worktreeFiles = listOf("docs/chart#1.png", "assets/local.png"))
        assertNull(
            "Bare domain URL must not be treated as a workspace file link",
            resolveInlineCodeFileLink("api.example.com/v1/schema.json", ctx),
        )
        assertNotNull(resolveInlineCodeFileLink("docs/chart#1.png", ctx))

        val md = """
            [![alt](assets/local.png)](https://example.com)

            ![hash](docs/chart#1.png)

                ![indented-code](ignored.png)
        """.trimIndent()
        val refs = extractMarkdownImageRefs(md)
        assertEquals(listOf("assets/local.png", "docs/chart#1.png"), refs.map { it.normalizedPath })
    }

    // -------------------------------------------------------------------------
    // Part 3 — Bridge, Fallbacks & Timeline Parity
    // -------------------------------------------------------------------------

    @Test
    fun `ProtocolModels decodes Wave 1 stop_reason, last_seq, peer fields, TurnQueuedPayload and boundary question`() {
        val msg = json.decodeFromString<TimelineMessage>(
            """{"id":"m1","seq":10,"role":"assistant","content":"hi","stop_reason":"max_tokens"}""",
        )
        assertEquals("max_tokens", msg.stopReason)

        val tb = json.decodeFromString<ThoughtBlock>("""{"thought_id":"t1","seq":5,"last_seq":9,"content":"hmm"}""")
        assertEquals(9L, tb.lastSeq)

        val tc = json.decodeFromString<ToolCallState>("""{"tool_call_id":"tc1","seq":6,"last_seq":11,"name":"bash"}""")
        assertEquals(11L, tc.lastSeq)

        val item = json.decodeFromString<TimelineRenderItemDto>(
            """{"key":"k1","kind":"peer","stop_reason":"cancelled","peer_direction":"incoming","peer_woke_turn":true,"peer_reply_sender":"[codex]"}""",
        )
        assertEquals("cancelled", item.stopReason)
        assertEquals("incoming", item.peerDirection)
        assertTrue(item.peerWokeTurn)
        assertEquals("[codex]", item.peerReplySender)

        val queued = json.decodeFromString<TurnQueuedPayload>(
            """{"session_id":"s1","queue_id":"q1","client_msg_id":"cm1","interrupt":true}""",
        )
        assertEquals("cm1", queued.clientMsgId)
        assertTrue(queued.interrupt)

        val questionApproval = ApprovalRequest(approvalId = "a1", boundary = ProtocolConstants.BOUNDARY_QUESTION)
        assertTrue(questionApproval.isQuestion)
    }

    @Test
    fun `applyPatchedSessionStateToSessions guards against stale lastSeq and preserves hydrated diff stats`() {
        val existing = mapOf(
            "s1" to Session(
                id = "s1",
                status = ProtocolConstants.SESSION_RUNNING,
                lastSeq = 42L,
                additions = 120,
                deletions = 35,
                unreadApprovals = 2,
            ),
        )
        val staleDecoded = Session(
            id = "s1",
            status = ProtocolConstants.SESSION_IDLE,
            lastSeq = 10L,
            additions = 0,
            deletions = 0,
            unreadApprovals = 0,
        )
        val patched = applyPatchedSessionStateToSessions(
            currentSessions = existing,
            resolvedId = "s1",
            decodedSession = staleDecoded,
            unread = null,
            muted = null,
            pinned = null,
        )
        val merged = patched["s1"]!!
        assertEquals(42L, merged.lastSeq)
        assertEquals(ProtocolConstants.SESSION_RUNNING, merged.status)
        assertEquals(120, merged.additions)
        assertEquals(35, merged.deletions)
        assertEquals(2, merged.unreadApprovals)
    }

    @Test
    fun `ActivitySummaryFallback, ActiveSubagentsFallback, TimelineLiveStatusFallback and LocalPresenterRules parity`() {
        // ActivitySummaryFallback: wl.subagent != null category override + surrogate-safe truncation
        val emojiTitle = "\uD83D\uDE80".repeat(300)
        val summary = ActivitySummaryFallback.summarize(
            toolCalls = emptyList(),
            workLog = listOf(
                WorkLogPayload(
                    entryId = "w1",
                    turnId = "t1",
                    seq = 3,
                    kind = "tool",
                    title = emojiTitle,
                    status = "done",
                    subagent = SubagentRunMeta(role = "Researcher"),
                ),
            ),
        )
        assertEquals(1, summary.subagentCount)
        assertEquals(ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT, summary.items.single().category)
        // Must never leave an unpaired high surrogate at the end before ellipsis
        val titleOut = summary.items.single().title
        assertFalse(titleOut.dropLast(1).last().isHighSurrogate())

        // ActiveSubagentsFallback: pending in-harness subagent is active ONLY when parent turn is active
        val pendingSubagentSummary = ActivitySummary(
            subagentCount = 1,
            totalCount = 1,
            activeCount = 1,
            items = listOf(
                ActivityItem(
                    id = "sub-1",
                    turnId = "t1",
                    category = ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT,
                    title = "Researcher",
                    status = "pending",
                    active = true,
                    collab = SubagentCollab(phase = ProtocolConstants.COLLAB_PHASE_PENDING, displayName = "Researcher"),
                ),
            ),
        )
        val activeParentTl = SessionTimeline(
            sessionId = "parent-1",
            messages = listOf(TimelineMessage(id = "u1", seq = 1, turnId = "t1", role = ProtocolConstants.ROLE_USER, content = "go")),
            activitySummary = pendingSubagentSummary,
        )
        val whenRunning = resolveActiveSubagentsForParent(
            parentId = "parent-1",
            sessions = listOf(Session(id = "parent-1", status = ProtocolConstants.SESSION_RUNNING)),
            timelines = mapOf("parent-1" to activeParentTl),
            approvals = emptyList(),
            peerPresences = emptyMap(),
        )
        assertEquals(1, whenRunning.size)
        val whenIdle = resolveActiveSubagentsForParent(
            parentId = "parent-1",
            sessions = listOf(Session(id = "parent-1", status = ProtocolConstants.SESSION_IDLE)),
            timelines = mapOf("parent-1" to activeParentTl.copy(turns = mapOf("t1" to TurnSummary(turnId = "t1", completed = true)))),
            approvals = emptyList(),
            peerPresences = emptyMap(),
        )
        assertTrue("Stale pending subagent must clear once parent turn is settled", whenIdle.isEmpty())

        // TimelineLiveStatusFallback: turn boundary & lastSeq comparison
        val tl = SessionTimeline(
            sessionId = "s1",
            messages = listOf(
                TimelineMessage(id = "u1", seq = 1, turnId = "t1", role = ProtocolConstants.ROLE_USER, content = "hi"),
                TimelineMessage(id = "a1", seq = 2, lastSeq = 2, turnId = "t1", role = ProtocolConstants.ROLE_ASSISTANT, content = "done", streaming = false),
                TimelineMessage(id = "u2", seq = 3, turnId = "t2", role = ProtocolConstants.ROLE_USER, content = "next"),
            ),
            thoughts = listOf(
                ThoughtBlock(thoughtId = "th2", seq = 4, lastSeq = 8, turnId = "t2", content = "thinking", completed = false),
            ),
        )
        val live = TimelineLiveStatusFallback.resolveFromSnapshot(
            session = Session(id = "s1", status = ProtocolConstants.SESSION_RUNNING),
            timeline = tl,
        )
        assertTrue(live.active)
        assertEquals(TimelineLivePhase.THINKING, live.phase)

        // buildInterleavedTimelineItems: splits post-prose tools cleanly & propagates stopReason
        val tl2 = SessionTimeline(
            sessionId = "s2",
            messages = listOf(
                TimelineMessage(id = "u1", seq = 1, turnId = "t1", role = ProtocolConstants.ROLE_USER, content = "do it"),
                TimelineMessage(id = "a1", seq = 2, lastSeq = 3, turnId = "t1", role = ProtocolConstants.ROLE_ASSISTANT, content = "Step 1 done", streaming = false, stopReason = "max_tokens"),
            ),
            toolCalls = listOf(
                ToolCallState(toolCallId = "tc-post", seq = 5, turnId = "t1", name = "bash", kind = "execute", status = "done"),
            ),
            turns = mapOf("t1" to TurnSummary(turnId = "t1", completed = true, stopReason = "max_tokens")),
        )
        val items = buildInterleavedTimelineItems(tl2, sessionHarness = "codex")
        val asstBlocks = items.filterIsInstance<TimelineDisplayItem.AssistantTurnBlock>()
        assertEquals("Post-prose completed tool must split into its own follow-up block", 2, asstBlocks.size)
        assertEquals("max_tokens", asstBlocks[0].stopReason)

        // LocalPresenterRules.rankWorktreeFiles includes modified files missing from files list
        val ranked = LocalPresenterRules.rankWorktreeFiles(
            files = listOf("a.kt"),
            modified = listOf("new_untracked.kt"),
            query = "new_untracked",
        )
        assertEquals(listOf("new_untracked.kt"), ranked.map { it.path })
    }

    @Test
    fun `PeerCard trailing tag stripping, subagent access label, thought bare label, and diff formatting`() {
        // Trailing-only stripping leaves literal <artifacts> in body prose intact
        val rawPrompt = """
            <skein_peer_message id="pm1" from="s-peer" kind="info">
            Please inspect <artifacts>example</artifacts> in the doc.
            <artifacts>a.go, b.go</artifacts>
            <reply_hint>Use send_message</reply_hint>
            </skein_peer_message>
        """.trimIndent()
        val parsed = parsePeerTurnPrompt(rawPrompt)
        assertNotNull(parsed)
        assertEquals(listOf("a.go", "b.go"), parsed!!.artifacts)
        assertTrue(parsed.body.contains("<artifacts>example</artifacts>"))

        // Subagent access label key
        assertEquals(SkeinStr.tool_access_subagent, resolveActivityAccessLabelKey(ProtocolConstants.ACTIVITY_ACCESS_SUBAGENT))

        // Bare thought label when durationMs == 0L (never fabricates 0.1s)
        assertEquals(
            SkeinStringCatalog.resolve("en-US", SkeinStr.timeline_thought_bare),
            resolveThoughtStatusLabel(isThinkingActive = false, liveElapsedMs = 0L, totalThoughtMs = 0L, localeTag = "en-US"),
        )
        assertEquals(
            SkeinStringCatalog.resolve("zh-CN", SkeinStr.timeline_thought_bare),
            resolveThoughtStatusLabel(isThinkingActive = false, liveElapsedMs = 0L, totalThoughtMs = 0L, localeTag = "zh-CN"),
        )

        // Comma-grouped diff counts & stopReason normalization
        assertEquals("12,345", formatGroupedInt(12345))
        assertEquals("999", formatGroupedInt(999))
        assertEquals("cancelled", normalizeTurnStopReason("user_canceled"))
        assertEquals("max_tokens", normalizeTurnStopReason("length"))
        assertEquals("error", normalizeTurnStopReason("failed"))
        assertEquals("", normalizeTurnStopReason("end_turn", "stop"))
    }
}
