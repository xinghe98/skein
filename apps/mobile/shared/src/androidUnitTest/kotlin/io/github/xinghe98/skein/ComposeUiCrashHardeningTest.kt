package io.github.xinghe98.skein

import androidx.compose.runtime.saveable.SaverScope
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.input.TextFieldValue
import io.github.xinghe98.skein.platform.WorkspaceImageBitmapCache
import io.github.xinghe98.skein.protocol.DiffFileStat
import io.github.xinghe98.skein.protocol.OptimisticMessage
import io.github.xinghe98.skein.protocol.PeerMessage
import io.github.xinghe98.skein.protocol.PlanStep
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.clearAllMobileUiCaches
import io.github.xinghe98.skein.ui.components.AutocompleteKind
import io.github.xinghe98.skein.ui.components.AutocompleteTrigger
import io.github.xinghe98.skein.ui.components.CODE_LINE_HIGHLIGHT_CACHE_MAX_LINE_CHARS
import io.github.xinghe98.skein.ui.components.INLINE_MARKDOWN_CACHE_MAX_INPUT_CHARS
import io.github.xinghe98.skein.ui.components.MarkdownLinkContext
import io.github.xinghe98.skein.ui.components.MarkdownLinkTarget
import io.github.xinghe98.skein.ui.components.MarkdownParser
import io.github.xinghe98.skein.ui.components.MentionHighlightOutputTransformation
import io.github.xinghe98.skein.ui.components.MentionLookup
import io.github.xinghe98.skein.ui.components.MentionRoleRef
import io.github.xinghe98.skein.ui.components.QuestionDraftState
import io.github.xinghe98.skein.ui.components.buildInlineMarkdownAnnotated
import io.github.xinghe98.skein.ui.components.buildUniqueLazyKeys
import io.github.xinghe98.skein.ui.components.clearCodeHighlightCache
import io.github.xinghe98.skein.ui.components.clearInlineMarkdownCache
import io.github.xinghe98.skein.ui.components.codeHighlightCacheSize
import io.github.xinghe98.skein.ui.components.extractWorkspaceDirectories
import io.github.xinghe98.skein.ui.components.highlightMarkdownCodeLine
import io.github.xinghe98.skein.ui.components.inlineMarkdownCacheSize
import io.github.xinghe98.skein.ui.components.rankFileAutocompleteCandidates
import io.github.xinghe98.skein.ui.mobileUiCacheClearEpoch
import io.github.xinghe98.skein.ui.screens.MAX_SAVEABLE_COMPOSER_CHARS
import io.github.xinghe98.skein.ui.screens.TIMELINE_BOTTOM_ANCHOR_KEY
import io.github.xinghe98.skein.ui.screens.ThreadSessionUiState
import io.github.xinghe98.skein.ui.screens.TimelineDisplayItem
import io.github.xinghe98.skein.ui.screens.boundedTextFieldValueSaver
import io.github.xinghe98.skein.ui.screens.buildInterleavedTimelineItems
import io.github.xinghe98.skein.ui.screens.buildVirtualizedTimelineProjection
import io.github.xinghe98.skein.ui.screens.clearThreadTimelineUiCaches
import io.github.xinghe98.skein.ui.screens.computeCacheHitPercent
import io.github.xinghe98.skein.ui.screens.ensureUniqueTimelineDisplayKeys
import io.github.xinghe98.skein.ui.screens.getCachedUnifiedPatchStats
import io.github.xinghe98.skein.ui.screens.isComposerCollapsedPill
import io.github.xinghe98.skein.ui.screens.patchStatsCacheKeyOf
import io.github.xinghe98.skein.ui.screens.pty.AnsiScreenBuffer
import io.github.xinghe98.skein.ui.screens.putCachedUnifiedPatchStats
import io.github.xinghe98.skein.ui.screens.replaceAutocompleteToken
import io.github.xinghe98.skein.ui.screens.review.EditablePlanRowsState
import io.github.xinghe98.skein.ui.screens.shouldAutoCollapseComposer
import io.github.xinghe98.skein.ui.screens.unifiedPatchStatsCacheSize
import io.github.xinghe98.skein.ui.theme.markdownPaletteFor
import io.github.xinghe98.skein.ui.theme.skeinColorsFor
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertSame
import kotlin.test.assertTrue

class ComposeUiCrashHardeningTest {

    @Test
    fun ansiScreenBufferClampsMaxIntCursorMovementWithoutOverflow() {
        val bufRight = AnsiScreenBuffer(initialCols = 80, initialRows = 24)
        bufRight.feed("\u001b[1;2H\u001b[2147483647CX")
        assertEquals(0, bufRight.cursorRow)
        assertEquals(79, bufRight.cursorCol)
        val rightLines = bufRight.snapshotLines()
        assertEquals(1, rightLines.size)
        assertTrue(rightLines[0].plainText.endsWith("X"))

        val bufDown = AnsiScreenBuffer(initialCols = 80, initialRows = 24)
        bufDown.feed("\u001b[2;1H\u001b[2147483647BY")
        assertEquals(23, bufDown.cursorRow)
        val downLines = bufDown.snapshotLines()
        assertEquals(24, downLines.size)
        assertEquals("Y", downLines[23].plainText)

        val bufHugeDigits = AnsiScreenBuffer(initialCols = 40, initialRows = 12)
        bufHugeDigits.feed("\u001b[6;6H\u001b[999999999999999999A\u001b[999999999999999999DZ")
        assertEquals(0, bufHugeDigits.cursorRow)
        assertEquals(1, bufHugeDigits.cursorCol)
        assertEquals("Z", bufHugeDigits.snapshotLines().first().plainText)
    }

    @Test
    fun buildInterleavedTimelineItemsProducesUniqueKeysForDuplicateTurnIdsAndPeerMessages() {
        val timeline = SessionTimeline(
            sessionId = "sess-1",
            messages = listOf(
                TimelineMessage(
                    id = "msg-u1",
                    seq = 1L,
                    turnId = "turn-running",
                    role = ProtocolConstants.ROLE_USER,
                    content = "First prompt",
                ),
                TimelineMessage(
                    id = "msg-u1",
                    seq = 1L,
                    turnId = "turn-running",
                    role = ProtocolConstants.ROLE_USER,
                    content = "Duplicate ID & running turn prompt",
                ),
            ),
            thoughts = listOf(
                ThoughtBlock(
                    thoughtId = "th-1",
                    seq = 2L,
                    turnId = "turn-running",
                    content = "Thinking...",
                    completed = false,
                ),
            ),
            peerMessages = listOf(
                PeerMessage(
                    id = "peer-dup",
                    fromSessionId = "sess-2",
                    toSessionId = "sess-1",
                    body = "First peer ping",
                    deliveredSeq = 3L,
                ),
                PeerMessage(
                    id = "peer-dup",
                    fromSessionId = "sess-3",
                    toSessionId = "sess-1",
                    body = "Colliding peer ping ID",
                    deliveredSeq = 4L,
                ),
            ),
            optimistic = listOf(
                OptimisticMessage(clientMsgId = "opt-same", text = "A"),
                OptimisticMessage(clientMsgId = "opt-same", text = "B"),
            ),
        )

        val items = buildInterleavedTimelineItems(
            timeline = timeline,
            sessionHarness = ProtocolConstants.HARNESS_CODEX,
            isSessionRunning = true,
        )

        val keys = items.map { it.key }
        assertTrue(keys.isNotEmpty())
        assertTrue(keys.all { it.isNotBlank() })
        assertEquals(keys.size, keys.toSet().size, "Expected all timeline LazyColumn keys to be unique: $keys")
        assertFalse(TIMELINE_BOTTOM_ANCHOR_KEY in keys)
    }

    @Test
    fun ensureUniqueTimelineDisplayKeysRewritesBlankReservedAndDuplicateKeys() {
        val msg = TimelineMessage(id = "m1", role = ProtocolConstants.ROLE_USER, content = "hi")
        val raw = listOf(
            TimelineDisplayItem.UserTurnItem(key = "", message = msg),
            TimelineDisplayItem.UserTurnItem(key = "u-m1-1", message = msg),
            TimelineDisplayItem.UserTurnItem(key = "u-m1-1", message = msg),
            TimelineDisplayItem.UserTurnItem(key = "u-m1-1#dup1", message = msg),
            TimelineDisplayItem.UserTurnItem(key = TIMELINE_BOTTOM_ANCHOR_KEY, message = msg),
        )

        val sanitized = ensureUniqueTimelineDisplayKeys(raw)
        val keys = sanitized.map { it.key }
        assertEquals(5, keys.size)
        assertTrue(keys.all { it.isNotBlank() })
        assertEquals(5, keys.toSet().size, "Expected unique sanitized keys: $keys")
        assertFalse(TIMELINE_BOTTOM_ANCHOR_KEY in keys)
    }

    @Test
    fun replaceAutocompleteTokenGuardsStaleExitTapAndConcurrentImeEdits() {
        val staleNoneTrigger = AutocompleteTrigger(
            kind = AutocompleteKind.NONE,
            query = "",
            tokenStart = 0,
            tokenEnd = 0,
        )
        assertNull(
            replaceAutocompleteToken(
                composerText = "Keep my whole prompt intact ",
                activeTrigger = staleNoneTrigger,
                replacement = "",
            ),
        )

        val staleLongBounds = AutocompleteTrigger(
            kind = AutocompleteKind.FILES,
            query = "readme",
            tokenStart = 25,
            tokenEnd = 32,
        )
        assertEquals(
            "Hi",
            replaceAutocompleteToken(
                composerText = "Hi",
                activeTrigger = staleLongBounds,
                replacement = "",
            ),
        )

        val midTextTrigger = AutocompleteTrigger(
            kind = AutocompleteKind.FILES,
            query = "q3",
            tokenStart = 6,
            tokenEnd = 9,
        )
        assertEquals(
            "Check @\"docs/Q3 Report.xlsx\"  please",
            replaceAutocompleteToken(
                composerText = "Check @q3 please",
                activeTrigger = midTextTrigger,
                replacement = "@\"docs/Q3 Report.xlsx\" ",
            ),
        )
    }

    @Test
    fun editablePlanRowsStateAssignsUniqueKeysAndIgnoresLateImeFlushAfterDelete() {
        val duplicateIdSteps = listOf(
            PlanStep(id = "dup-id", title = "First", status = ProtocolConstants.PLAN_PENDING),
            PlanStep(id = "dup-id", title = "Second", status = ProtocolConstants.PLAN_PENDING),
            PlanStep(id = "", title = "Third (blank id)", status = ProtocolConstants.PLAN_PENDING),
        )

        var state = EditablePlanRowsState().resetFrom(duplicateIdSteps)
        val uids = state.rows.map { it.uid }
        assertEquals(3, uids.toSet().size, "Expected distinct row UIDs despite duplicate/blank PlanStep.id")

        val deletedLastUid = state.rows.last().uid
        state = state.delete(deletedLastUid)
        assertEquals(2, state.rows.size)

        // Late Android IME finishComposingText / rapid double-tap callbacks on the deleted row must be safe no-ops
        state = state.updateTitle(deletedLastUid, "Late IME composing flush")
        state = state.cycleStatus(deletedLastUid)
        state = state.moveUp(deletedLastUid)
        state = state.moveDown(deletedLastUid)
        state = state.delete(deletedLastUid)

        assertEquals(listOf("First", "Second"), state.steps.map { it.title })
    }

    @Test
    fun buildUniqueLazyKeysAndUsageCachePercentHandleCollisionsAndNaN() {
        val diffPaths = listOf("src/Link.kt", "src/Link.kt", "", "all-files")
        val keys = buildUniqueLazyKeys(diffPaths, reservedKeys = setOf("all-files")) { idx, path ->
            path.ifBlank { "diff-file-$idx" }
        }
        assertEquals("src/Link.kt", keys[0])
        assertEquals(4, keys.toSet().size)
        assertFalse("all-files" in keys)

        assertEquals(0, computeCacheHitPercent(Double.NaN))
        assertEquals(0, computeCacheHitPercent(Double.NEGATIVE_INFINITY))
        assertEquals(0, computeCacheHitPercent(Double.POSITIVE_INFINITY))
        assertEquals(42, computeCacheHitPercent(0.424))
    }

    @Test
    fun inlineLinkedMarkdownCacheSharesPureDataEntryWithoutPinningCallersAndRespectsInputCaps() {
        clearInlineMarkdownCache()
        MarkdownParser.clearParseCache()
        clearCodeHighlightCache()
        val colors = skeinColorsFor(SkeinThemeId.SKEIN_DARK)
        val palette = markdownPaletteFor(colors)

        val linkedText = "Inspect [Skein](https://example.com/skein) and `src/App.kt:12`"
        val ctx1 = MarkdownLinkContext(
            worktreeRootPath = "/repo",
            worktreeFiles = listOf("src/App.kt", "src/Other.kt"),
        )
        val clickedFirst = mutableListOf<MarkdownLinkTarget>()
        val clickedSecond = mutableListOf<MarkdownLinkTarget>()

        val firstAnn = buildInlineMarkdownAnnotated(linkedText, colors, ctx1, clickedFirst::add)
        assertEquals(1, inlineMarkdownCacheSize())

        // Second caller with distinct lambda MUST hit the same closure-free cache entry (size stays 1)
        val secondAnn = buildInlineMarkdownAnnotated(linkedText, colors, ctx1, clickedSecond::add)
        assertEquals(
            1,
            inlineMarkdownCacheSize(),
            "inlineLinkedMarkdownCache must not key by or retain onLinkClick closures",
        )

        firstAnn.getLinkAnnotations(0, firstAnn.length).forEach { range ->
            val clickable = range.item as LinkAnnotation.Clickable
            clickable.linkInteractionListener?.onClick(clickable)
        }
        secondAnn.getLinkAnnotations(0, secondAnn.length).forEach { range ->
            val clickable = range.item as LinkAnnotation.Clickable
            clickable.linkInteractionListener?.onClick(clickable)
        }
        assertEquals(2, clickedFirst.size)
        assertEquals(2, clickedSecond.size)
        assertEquals(clickedFirst, clickedSecond)

        // Changing worktreeFiles content produces a distinct InlineLinkContextKey fingerprint
        val ctx2 = MarkdownLinkContext(
            worktreeRootPath = "/repo",
            worktreeFiles = listOf("src/App.kt", "src/Changed.kt"),
        )
        buildInlineMarkdownAnnotated(linkedText, colors, ctx2, clickedSecond::add)
        assertEquals(2, inlineMarkdownCacheSize())

        // Oversized inputs (>64 KiB markdown, >4096-char code line) bypass global caches
        clearInlineMarkdownCache()
        MarkdownParser.clearParseCache()
        clearCodeHighlightCache()
        val hugeMarkdown = "word ".repeat((INLINE_MARKDOWN_CACHE_MAX_INPUT_CHARS / 5) + 10)
        assertTrue(hugeMarkdown.length > INLINE_MARKDOWN_CACHE_MAX_INPUT_CHARS)
        val parsedHuge = MarkdownParser.parse(hugeMarkdown)
        assertTrue(parsedHuge.isNotEmpty())
        assertEquals(0, MarkdownParser.parseCacheSize(), "Oversized markdown must bypass MarkdownParser.parseCache")

        val hugeInline = buildInlineMarkdownAnnotated(hugeMarkdown, colors)
        assertEquals(hugeMarkdown.length, hugeInline.length)
        assertEquals(0, inlineMarkdownCacheSize(), "Oversized inline markdown must bypass inline cache")

        val hugeCodeLine = "val x = " + "a".repeat(CODE_LINE_HIGHLIGHT_CACHE_MAX_LINE_CHARS + 32)
        val highlightedHuge = highlightMarkdownCodeLine(hugeCodeLine, "kotlin", palette)
        assertEquals(hugeCodeLine, highlightedHuge.text)
        assertEquals(0, codeHighlightCacheSize(), "Oversized code line must bypass codeLineHighlightCache")
    }

    @Test
    fun clearAllMobileUiCachesEvictsAllCachesAndIncrementsEpoch() {
        val colors = skeinColorsFor(SkeinThemeId.SKEIN_DARK)
        val palette = markdownPaletteFor(colors)

        MarkdownParser.parse("## Heading\n\nParagraph")
        buildInlineMarkdownAnnotated("Plain **bold** text", colors)
        buildInlineMarkdownAnnotated("See [Docs](https://example.com)", colors)
        highlightMarkdownCodeLine("fun main() = Unit", "kotlin", palette)
        putCachedUnifiedPatchStats(
            "diff --git a/a.kt b/a.kt\n+hello\n",
            listOf(DiffFileStat(path = "a.kt", additions = 1)),
        )
        WorkspaceImageBitmapCache.putSizedEntryForTest("trim-key", width = 128, height = 128)

        assertTrue(MarkdownParser.parseCacheSize() > 0)
        assertTrue(inlineMarkdownCacheSize() > 0)
        assertTrue(codeHighlightCacheSize() > 0)
        assertTrue(unifiedPatchStatsCacheSize() > 0)
        assertTrue(WorkspaceImageBitmapCache.sizeForTest() > 0)

        val epochBefore = mobileUiCacheClearEpoch.value
        clearAllMobileUiCaches()

        assertEquals(0, MarkdownParser.parseCacheSize())
        assertEquals(0, inlineMarkdownCacheSize())
        assertEquals(0, codeHighlightCacheSize())
        assertEquals(0, unifiedPatchStatsCacheSize())
        assertEquals(0, WorkspaceImageBitmapCache.sizeForTest())
        assertEquals(epochBefore + 1L, mobileUiCacheClearEpoch.value)
    }

    @Test
    fun threadSessionUiStateSaverAndBoundedTextFieldValueSaverPreventBinderOverflow() {
        val saveScope = SaverScope { true }
        val uiState = ThreadSessionUiState()
        for (i in 0 until 120) {
            uiState.expandedThoughts["th-$i"] = true
            uiState.expandedTools["tool-$i"] = true
            uiState.expandedActivityItems["act-$i"] = true
            uiState.expandedPeerKeys["peer-$i"] = true
            uiState.expandedTurnMetrics["metrics-$i"] = true
            uiState.diffCollapsedFiles["file-$i.kt"] = true
        }
        val oversizedOther = "Z".repeat(ThreadSessionUiState.MAX_SAVED_QUESTION_OTHER_CHARS + 2_000)
        for (i in 0 until 25) {
            uiState.questionDrafts["appr-$i"] = QuestionDraftState(
                initialStepIndex = i,
                initialSelected = mapOf("q1" to setOf("opt-a")),
                initialOther = mapOf("q1" to oversizedOther),
            )
        }

        val savedState = with(ThreadSessionUiState.Saver) { saveScope.save(uiState) }
        assertNotNull(savedState)
        val restoredState = ThreadSessionUiState.Saver.restore(savedState)
        assertNotNull(restoredState)

        assertTrue(restoredState.expandedThoughts.size <= ThreadSessionUiState.MAX_SAVED_BOOL_MAP_KEYS)
        assertTrue(restoredState.expandedTools.size <= ThreadSessionUiState.MAX_SAVED_BOOL_MAP_KEYS)
        assertTrue(restoredState.expandedActivityItems.size <= ThreadSessionUiState.MAX_SAVED_BOOL_MAP_KEYS)
        assertTrue(restoredState.expandedPeerKeys.size <= ThreadSessionUiState.MAX_SAVED_BOOL_MAP_KEYS)
        assertTrue(restoredState.expandedTurnMetrics.size <= ThreadSessionUiState.MAX_SAVED_BOOL_MAP_KEYS)
        assertTrue(restoredState.diffCollapsedFiles.size <= ThreadSessionUiState.MAX_SAVED_BOOL_MAP_KEYS)
        assertEquals(ThreadSessionUiState.MAX_SAVED_QUESTION_DRAFTS, restoredState.questionDrafts.size)
        restoredState.questionDrafts.values.forEach { draft ->
            val savedOther = draft.otherByQuestion["q1"].orEmpty()
            assertEquals(ThreadSessionUiState.MAX_SAVED_QUESTION_OTHER_CHARS, savedOther.length)
        }

        // boundedTextFieldValueSaver preserves normal drafts and omits >32 KiB pastes safely
        val textSaver = boundedTextFieldValueSaver()
        val normalValue = TextFieldValue(text = "Check logs/build.txt", selection = TextRange(6, 10))
        val savedNormal = with(textSaver) { saveScope.save(normalValue) }
        assertNotNull(savedNormal)
        val restoredNormal = textSaver.restore(savedNormal)
        assertEquals(normalValue, restoredNormal)

        val hugePaste = "X".repeat(MAX_SAVEABLE_COMPOSER_CHARS + 10_000)
        val hugeValue = TextFieldValue(text = hugePaste, selection = TextRange(hugePaste.length))
        val savedHuge = with(textSaver) { saveScope.save(hugeValue) }
        assertNotNull(savedHuge)
        val restoredHuge = textSaver.restore(savedHuge)
        assertEquals(TextFieldValue(""), restoredHuge)
    }

    @Test
    fun unifiedPatchStatsCacheKeysByLightweightFingerprintInsteadOfRawPatchString() {
        clearThreadTimelineUiCaches()
        val prefix = "+line\n".repeat(12_000)
        val suffix = "-line\n".repeat(12_000)
        val patchA = "${prefix}MID_A\n$suffix"
        val patchB = "${prefix}MID_B\n$suffix"

        val keyA = patchStatsCacheKeyOf(patchA)
        val keyB = patchStatsCacheKeyOf(patchB)
        assertEquals(patchA.length, keyA.length)
        assertNotEquals(keyA, keyB, "Mid-patch byte difference must yield a distinct PatchStatsCacheKey")

        val statsA = listOf(DiffFileStat(path = "a.kt", additions = 12_000, deletions = 12_000))
        putCachedUnifiedPatchStats(patchA, statsA)
        assertEquals(1, unifiedPatchStatsCacheSize())
        assertEquals(statsA, getCachedUnifiedPatchStats(patchA))
        assertNull(getCachedUnifiedPatchStats(patchB))

        clearThreadTimelineUiCaches()
        assertEquals(0, unifiedPatchStatsCacheSize())
    }

    @Test
    fun buildVirtualizedTimelineProjectionDeduplicatesAllRowBranchesAndReservedKeys() {
        clearThreadTimelineUiCaches()
        val msg = TimelineMessage(id = "m-dup", role = ProtocolConstants.ROLE_USER, content = "hi")
        val largeSingleSliceMsg = TimelineMessage(
            id = "m-asst",
            role = ProtocolConstants.ROLE_ASSISTANT,
            content = "A".repeat(4_000),
        )
        val raw = listOf(
            TimelineDisplayItem.UserTurnItem(key = "hydrating-timeline", message = msg),
            TimelineDisplayItem.UserTurnItem(key = "empty-timeline", message = msg),
            TimelineDisplayItem.UserTurnItem(key = "hydrating-older-history", message = msg),
            TimelineDisplayItem.UserTurnItem(key = TIMELINE_BOTTOM_ANCHOR_KEY, message = msg),
            TimelineDisplayItem.UserTurnItem(key = "dup-row", message = msg),
            TimelineDisplayItem.UserTurnItem(key = "dup-row", message = msg),
            TimelineDisplayItem.AssistantTurnBlock(
                key = "dup-row",
                turnId = "turn-dup-1",
                harness = ProtocolConstants.HARNESS_CODEX,
                message = largeSingleSliceMsg,
                thoughts = emptyList(),
                toolCalls = emptyList(),
                pinnedSubagents = emptyList(),
                regularWorkLogs = emptyList(),
                isStreaming = false,
                isSyntheticPlaceholder = false,
                showDiffSummary = false,
                diffFilesCount = 0,
                diffAdditions = 0,
                diffDeletions = 0,
            ),
            TimelineDisplayItem.AssistantTurnBlock(
                key = "dup-row",
                turnId = "turn-dup-2",
                harness = ProtocolConstants.HARNESS_CODEX,
                message = largeSingleSliceMsg,
                thoughts = emptyList(),
                toolCalls = emptyList(),
                pinnedSubagents = emptyList(),
                regularWorkLogs = emptyList(),
                isStreaming = false,
                isSyntheticPlaceholder = false,
                showDiffSummary = false,
                diffFilesCount = 0,
                diffAdditions = 0,
                diffDeletions = 0,
            ),
        )

        val projection = buildVirtualizedTimelineProjection(items = raw, hasImageLoader = false)
        val keys = projection.rows.map { it.key }
        assertEquals(keys.size, keys.toSet().size, "Expected unique LazyColumn row keys: $keys")
        assertFalse("hydrating-timeline" in keys)
        assertFalse("empty-timeline" in keys)
        assertFalse("hydrating-older-history" in keys)
        assertFalse(TIMELINE_BOTTOM_ANCHOR_KEY in keys)
    }

    @Test
    fun buildVirtualizedTimelineProjectionCapsColdSyncParsingOfGiantTailTurn() {
        clearThreadTimelineUiCaches()
        val hugeTailContent = buildString {
            repeat(600) { idx ->
                append("## Section $idx\n\nParagraph content for section $idx with enough words to grow large.\n\n")
            }
        }
        assertTrue(hugeTailContent.length > 16_384)
        val hugeBlock = TimelineDisplayItem.AssistantTurnBlock(
            key = "tail-huge",
            turnId = "turn-tail-huge",
            harness = ProtocolConstants.HARNESS_CODEX,
            message = TimelineMessage(
                id = "m-tail",
                role = ProtocolConstants.ROLE_ASSISTANT,
                content = hugeTailContent,
            ),
            thoughts = emptyList(),
            toolCalls = emptyList(),
            pinnedSubagents = emptyList(),
            regularWorkLogs = emptyList(),
            isStreaming = false,
            isSyntheticPlaceholder = false,
            showDiffSummary = false,
            diffFilesCount = 0,
            diffAdditions = 0,
            diffDeletions = 0,
        )

        val projection = buildVirtualizedTimelineProjection(
            items = listOf(hugeBlock),
            hasImageLoader = false,
        )
        assertTrue(projection.hasPendingColdSegments, "Giant cold tail turn must defer full AST parse off Frame 1")
        assertTrue(projection.rows.isNotEmpty())
        assertTrue(
            projection.rows.all { it.segmentedDocument?.isComplete == false },
            "Giant cold tail turn must emit an incomplete fast preview window on Frame 1",
        )
    }

    @Test
    fun mentionHighlightOutputTransformationCachesRepeatedCallsAndShortCircuitsPlainText() {
        val colors = skeinColorsFor(SkeinThemeId.SKEIN_DARK)
        val lookup = MentionLookup(
            roles = mapOf("task" to MentionRoleRef(name = "task", targetSummary = "default")),
        )
        val ot = MentionHighlightOutputTransformation(
            lookup = lookup,
            sessionColor = colors.tokens.statusWorking,
            roleColor = colors.accent,
            fileColor = colors.tokens.colleague2,
            surfaceBg = colors.composerBg,
            imageColor = colors.tokens.colleague4,
        )

        val prompt = "Ask @task to review this diff"
        val first = ot.computeSpanStyles(prompt)
        val second = ot.computeSpanStyles(prompt)
        assertEquals(1, first.size)
        assertSame(first, second, "Repeated computeSpanStyles with identical text and lookup must hit single-entry cache")

        val plain = ot.computeSpanStyles("Plain message without any mention tokens")
        assertTrue(plain.isEmpty())
    }

    @Test
    fun rankFileAutocompleteCandidatesReusesPreExtractedDirectories() {
        val files = listOf("apps/mobile/shared/A.kt", "apps/mobile/shared/B.kt", "internal/client/pool.go")
        val modified = setOf("apps/mobile/shared/A.kt")
        val preDirs = extractWorkspaceDirectories(files + modified)
        val computed = rankFileAutocompleteCandidates(
            worktreeFiles = files,
            modifiedFiles = modified,
            query = "shared",
        )
        val cached = rankFileAutocompleteCandidates(
            worktreeFiles = files,
            modifiedFiles = modified,
            query = "shared",
            preExtractedDirs = preDirs,
        )
        assertEquals(computed, cached)
    }

    @Test
    fun composerCollapseGuardsPreventUnmountDuringCompositionOrWhitespace() {
        assertFalse(
            isComposerCollapsedPill(
                composerExpanded = false,
                inputFocused = false,
                text = "",
                hasAttachments = false,
                hasActiveSheet = false,
                hasComposition = true,
            ),
        )
        assertFalse(
            shouldAutoCollapseComposer(
                inputFocused = false,
                hadFocusSinceExpand = true,
                hasText = false,
                hasComposition = true,
                hasAttachments = false,
                hasActiveSheet = false,
            ),
        )
        assertFalse(
            shouldAutoCollapseComposer(
                inputFocused = false,
                hadFocusSinceExpand = true,
                hasText = true,
                hasComposition = false,
                hasAttachments = false,
                hasActiveSheet = false,
            ),
        )
        assertTrue(
            shouldAutoCollapseComposer(
                inputFocused = false,
                hadFocusSinceExpand = true,
                hasText = false,
                hasComposition = false,
                hasAttachments = false,
                hasActiveSheet = false,
            ),
        )
    }
}
