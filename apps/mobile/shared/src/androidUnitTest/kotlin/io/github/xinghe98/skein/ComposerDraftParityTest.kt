package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.protocol.ComposerDraft
import io.github.xinghe98.skein.protocol.ContextAttachment
import io.github.xinghe98.skein.protocol.PersistedComposerDrafts
import io.github.xinghe98.skein.protocol.PersistedNewSessionDraft
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.decodeComposerDrafts
import io.github.xinghe98.skein.protocol.draftProjectStorageKey
import io.github.xinghe98.skein.protocol.encodeComposerDrafts
import io.github.xinghe98.skein.protocol.formatComposerDraftSnippet
import io.github.xinghe98.skein.protocol.hasComposerDraftContent
import io.github.xinghe98.skein.protocol.normalizeComposerDraftText
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.state.DetailRoute
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.MainTab
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.toUiActions
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class ComposerDraftParityTest {

    private class FailingCreateSessionClient(
        private val delegate: DemoPreviewBridgeClient = DemoPreviewBridgeClient(),
    ) : SkeinMobileClient by delegate {
        var failCreateSession: Boolean = true

        override suspend fun createSessionAdvanced(
            hostId: String,
            projectId: String,
            worktreeId: String,
            worktreeBranch: String,
            baseBranch: String,
            title: String,
            harness: String,
            model: String,
            reasoningEffort: String,
            accessMode: String,
            createWorktree: Boolean,
            locale: String,
        ): Result<Session> {
            if (failCreateSession) {
                return Result.failure(IllegalStateException("create session failed"))
            }
            return delegate.createSessionAdvanced(
                hostId = hostId,
                projectId = projectId,
                worktreeId = worktreeId,
                worktreeBranch = worktreeBranch,
                baseBranch = baseBranch,
                title = title,
                harness = harness,
                model = model,
                reasoningEffort = reasoningEffort,
                accessMode = accessMode,
                createWorktree = createWorktree,
                locale = locale,
            )
        }
    }

    private fun newDemoViewModel(
        prefs: InMemoryAppPreferences = InMemoryAppPreferences(demoMode = true),
        clientFactory: () -> SkeinMobileClient = { DemoPreviewBridgeClient() },
        nowMs: () -> Long = { 1_700_000_000_000L },
        scope: CoroutineScope,
    ): SkeinAppViewModel =
        SkeinAppViewModel(
            tokenStore = InMemoryTokenStore(),
            preferences = prefs,
            liveClientFactory = clientFactory,
            demoClientFactory = clientFactory,
            nowMsProvider = nowMs,
            scope = scope,
        )

    @Test
    fun `historical session draft preserved across navigation and cleared on send queue discard delete`() = runTest {
        val vmScope = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher(testScheduler))
        val prefs = InMemoryAppPreferences(demoMode = true)
        val vm = newDemoViewModel(prefs = prefs, scope = vmScope)
        advanceUntilIdle()

        val sessions = vm.uiState.value.sessions
        assertTrue("Demo mode must populate sessions", sessions.size >= 3)
        val s1 = sessions[0].id
        val s2 = sessions[1].id
        val s3 = sessions[2].id
        val att = ContextAttachment(kind = ProtocolConstants.ATTACHMENT_FILE, path = "src/Main.kt")

        // Open s1, type draft, go back, reopen -> draft stays intact
        vm.openThread(s1)
        vm.updateSessionDraft(s1, "unsent reply to s1", listOf(att))
        vm.closeDetail()
        assertNull(vm.uiState.value.detailRoute)
        assertEquals("unsent reply to s1", vm.uiState.value.sessionDrafts[s1]?.text)
        assertEquals(listOf(att), vm.uiState.value.sessionDrafts[s1]?.attachments)

        // Switching to another thread preserves s1 draft
        vm.openThread(s2)
        assertEquals("unsent reply to s1", vm.uiState.value.sessionDrafts[s1]?.text)

        // Sending on s1 clears s1 draft
        vm.openThread(s1)
        vm.submitComposerMessage(s1, "unsent reply to s1", listOf(att))
        advanceUntilIdle()
        assertNull(vm.uiState.value.sessionDrafts[s1])

        // Queueing a turn on s2 clears s2 draft
        vm.updateSessionDraft(s2, "queued follow-up")
        assertNotNull(vm.uiState.value.sessionDrafts[s2])
        vm.queueTurn(s2, "queued follow-up")
        advanceUntilIdle()
        assertNull(vm.uiState.value.sessionDrafts[s2])

        // Interrupt-and-send clears draft
        vm.updateSessionDraft(s2, "interrupt msg")
        assertNotNull(vm.uiState.value.sessionDrafts[s2])
        vm.interruptAndSendMessage(s2, "interrupt msg")
        advanceUntilIdle()
        assertNull(vm.uiState.value.sessionDrafts[s2])

        // Explicit discardSessionDraft clears draft
        vm.updateSessionDraft(s2, "discard me")
        assertNotNull(vm.uiState.value.sessionDrafts[s2])
        vm.discardSessionDraft(s2)
        assertNull(vm.uiState.value.sessionDrafts[s2])

        // Clearing text & attachments removes draft automatically
        vm.updateSessionDraft(s2, "   \n\t  ", emptyList())
        assertNull(vm.uiState.value.sessionDrafts[s2])

        // deleteSession removes draft
        vm.updateSessionDraft(s3, "draft before delete")
        assertNotNull(vm.uiState.value.sessionDrafts[s3])
        vm.deleteSession(s3)
        advanceUntilIdle()
        assertNull(vm.uiState.value.sessionDrafts[s3])

        vm.close()
    }

    @Test
    fun `new session draft preserved across closeDetail openThread selectTab and restored via resume or startDraftSession`() = runTest {
        val vmScope = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher(testScheduler))
        val prefs = InMemoryAppPreferences(demoMode = true)
        val vm = newDemoViewModel(prefs = prefs, scope = vmScope)
        advanceUntilIdle()

        val project = vm.uiState.value.projects.first()
        val projectKey = draftProjectStorageKey(project.id)
        val sessionId = vm.uiState.value.sessions.first().id
        val fileAtt = ContextAttachment(kind = ProtocolConstants.ATTACHMENT_FILE, path = "README.md")

        // Start draft, enter text + attachment, then closeDetail() -> archived into newSessionDrafts
        vm.startDraftSession(hostId = project.hostId, projectId = project.id)
        vm.updateDraftSession { it.copy(prompt = "Draft new thread prompt", attachments = listOf(fileAtt)) }
        vm.closeDetail()
        assertNull(vm.uiState.value.draftSession)
        val savedAfterClose = vm.uiState.value.newSessionDrafts[projectKey]
        assertNotNull(savedAfterClose)
        assertEquals("Draft new thread prompt", savedAfterClose?.prompt)
        assertEquals(listOf(fileAtt), savedAfterClose?.attachments)

        // Resume via resumeNewSessionDraft
        vm.resumeNewSessionDraft(projectKey)
        assertNotNull(vm.uiState.value.draftSession)
        assertEquals("Draft new thread prompt", vm.uiState.value.draftSession?.prompt)
        assertEquals(listOf(fileAtt), vm.uiState.value.draftSession?.attachments)

        // Navigating to an existing thread archives updated draft
        vm.updateDraftSession { it.copy(prompt = "Updated before openThread") }
        vm.openThread(sessionId)
        assertNull(vm.uiState.value.draftSession)
        assertEquals(DetailRoute.ThreadTimeline(sessionId), vm.uiState.value.detailRoute)
        assertEquals("Updated before openThread", vm.uiState.value.newSessionDrafts[projectKey]?.prompt)

        // Re-opening new session for the same project via startDraftSession resumes saved draft
        vm.startDraftSession(hostId = project.hostId, projectId = project.id)
        assertEquals("Updated before openThread", vm.uiState.value.draftSession?.prompt)
        assertEquals(listOf(fileAtt), vm.uiState.value.draftSession?.attachments)

        // Switching tabs via selectTab preserves draft
        vm.updateDraftSession { it.copy(prompt = "Preserved across tab switch") }
        vm.selectTab(MainTab.SETTINGS)
        assertNull(vm.uiState.value.draftSession)
        assertEquals("Preserved across tab switch", vm.uiState.value.newSessionDrafts[projectKey]?.prompt)

        // Submitting clears newSessionDrafts entry
        vm.resumeNewSessionDraft(projectKey)
        vm.submitDraftSession()
        advanceUntilIdle()
        assertNull(vm.uiState.value.draftSession)
        assertNull(vm.uiState.value.newSessionDrafts[projectKey])
        assertTrue(vm.uiState.value.detailRoute is DetailRoute.ThreadTimeline)

        // Explicit discardNewSessionDraft clears both active and archived draft
        vm.startDraftSession(hostId = project.hostId, projectId = project.id)
        vm.updateDraftSession { it.copy(prompt = "Discard this new draft") }
        assertNotNull(vm.uiState.value.newSessionDrafts[projectKey])
        vm.discardNewSessionDraft(projectKey)
        assertNull(vm.uiState.value.draftSession)
        assertNull(vm.uiState.value.newSessionDrafts[projectKey])

        vm.close()
    }

    @Test
    fun `failed submitDraftSession restores draft prompt and attachments`() = runTest {
        val vmScope = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher(testScheduler))
        val failingClient = FailingCreateSessionClient()
        val vm = newDemoViewModel(
            clientFactory = { failingClient },
            scope = vmScope,
        )
        advanceUntilIdle()

        val project = vm.uiState.value.projects.first()
        val projectKey = draftProjectStorageKey(project.id)
        val att = ContextAttachment(kind = ProtocolConstants.ATTACHMENT_FILE, path = "app/build.gradle.kts")

        vm.startDraftSession(hostId = project.hostId, projectId = project.id)
        vm.updateDraftSession { it.copy(prompt = "Must survive submit failure", attachments = listOf(att)) }
        vm.submitDraftSession()
        advanceUntilIdle()

        val activeDraft = vm.uiState.value.draftSession
        assertNotNull("Draft should remain active on submit failure", activeDraft)
        assertFalse(activeDraft!!.isSubmitting)
        assertEquals("Must survive submit failure", activeDraft.prompt)
        assertEquals(listOf(att), activeDraft.attachments)
        assertEquals("Must survive submit failure", vm.uiState.value.newSessionDrafts[projectKey]?.prompt)

        vm.close()
    }

    @Test
    fun `empty or whitespace-only new session does not create phantom draft`() = runTest {
        val vmScope = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher(testScheduler))
        val vm = newDemoViewModel(scope = vmScope)
        advanceUntilIdle()

        val project = vm.uiState.value.projects.first()
        val projectKey = draftProjectStorageKey(project.id)

        vm.startDraftSession(hostId = project.hostId, projectId = project.id)
        vm.updateDraftSession { it.copy(prompt = "   \n\t  ", attachments = emptyList()) }
        vm.closeDetail()

        assertNull(vm.uiState.value.draftSession)
        assertNull(vm.uiState.value.newSessionDrafts[projectKey])
        assertTrue(vm.uiState.value.newSessionDrafts.isEmpty())

        vm.close()
    }

    @Test
    fun `persistence round-trip hydrates drafts and strips data URI blobs`() = runTest {
        val vmScope1 = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher(testScheduler))
        val sharedPrefs = InMemoryAppPreferences(demoMode = true)
        val vm1 = newDemoViewModel(prefs = sharedPrefs, scope = vmScope1)
        advanceUntilIdle()

        val sessionId = vm1.uiState.value.sessions.first().id
        val project = vm1.uiState.value.projects.first()
        val projectKey = draftProjectStorageKey(project.id)

        val inlineImage = ContextAttachment(
            kind = "image",
            path = "screenshots/capture.png",
            content = "data:image/png;base64,AAAAABBBBBCCCCC1234567890",
        )
        val fileRef = ContextAttachment(
            kind = ProtocolConstants.ATTACHMENT_FILE,
            path = "src/App.kt",
            content = "lightweight snippet",
        )

        vm1.updateSessionDraft(sessionId, "Persist me", listOf(inlineImage, fileRef))
        vm1.startDraftSession(hostId = project.hostId, projectId = project.id)
        vm1.updateDraftSession { it.copy(prompt = "Persist new thread", attachments = listOf(inlineImage)) }
        vm1.closeDetail()
        vm1.awaitDraftPersistForTest()

        val rawJson = sharedPrefs.getComposerDraftsJson()
        assertTrue("Persisted JSON must be non-empty", rawJson.isNotBlank())
        assertFalse("Base64 data: blobs must be stripped from preferences", rawJson.contains("data:image/png"))
        assertTrue("File path metadata should remain persisted", rawJson.contains("capture.png"))
        assertTrue("Non-data content should remain persisted", rawJson.contains("lightweight snippet"))

        vm1.close()

        // Boot a brand-new ViewModel against the same preferences
        val vmScope2 = CoroutineScope(SupervisorJob() + UnconfinedTestDispatcher(testScheduler))
        val vm2 = newDemoViewModel(prefs = sharedPrefs, scope = vmScope2)
        advanceUntilIdle()

        val restoredSessionDraft = vm2.uiState.value.sessionDrafts[sessionId]
        assertNotNull(restoredSessionDraft)
        assertEquals("Persist me", restoredSessionDraft?.text)
        assertEquals(2, restoredSessionDraft?.attachments?.size)
        assertEquals("", restoredSessionDraft?.attachments?.get(0)?.content)
        assertEquals("lightweight snippet", restoredSessionDraft?.attachments?.get(1)?.content)

        val restoredNewDraft = vm2.uiState.value.newSessionDrafts[projectKey]
        assertNotNull(restoredNewDraft)
        assertEquals("Persist new thread", restoredNewDraft?.prompt)
        assertEquals(1, restoredNewDraft?.attachments?.size)
        assertEquals("", restoredNewDraft?.attachments?.get(0)?.content)

        // Verify UiActions wiring exposes all 4 draft callbacks cleanly
        val actions = vm2.toUiActions()
        actions.onDiscardSessionDraft(sessionId)
        actions.onDiscardNewSessionDraft(projectKey)
        vm2.awaitDraftPersistForTest()
        assertTrue(vm2.uiState.value.sessionDrafts.isEmpty())
        assertTrue(vm2.uiState.value.newSessionDrafts.isEmpty())
        assertEquals("", sharedPrefs.getComposerDraftsJson())

        vm2.close()
    }

    @Test
    fun `formatComposerDraftSnippet handles whitespace truncation attachments and locales`() {
        val enImage = SkeinStringCatalog.resolve("en-US", SkeinStr.sidebar_draft_image)
        val enAttachment = SkeinStringCatalog.resolve("en-US", SkeinStr.sidebar_draft_attachment)
        val enCount: (Int) -> String = { n -> SkeinStringCatalog.resolve("en-US", SkeinStr.sidebar_draft_attachments_count, n) }

        val zhImage = SkeinStringCatalog.resolve("zh-CN", SkeinStr.sidebar_draft_image)
        val zhAttachment = SkeinStringCatalog.resolve("zh-CN", SkeinStr.sidebar_draft_attachment)
        val zhCount: (Int) -> String = { n -> SkeinStringCatalog.resolve("zh-CN", SkeinStr.sidebar_draft_attachments_count, n) }

        // Empty / whitespace
        assertFalse(hasComposerDraftContent("  \r\n\t ", emptyList()))
        assertEquals("", formatComposerDraftSnippet("  \r\n\t ", emptyList(), enImage, enAttachment, enCount))

        // Whitespace collapse
        assertEquals(
            "line 1 line 2 line 3",
            formatComposerDraftSnippet("  line 1\r\n\tline 2   \n  line 3  ", emptyList(), enImage, enAttachment, enCount),
        )

        // Truncation with ellipsis (including surrogate-pair emoji)
        val longText = "a".repeat(125)
        val normalizedLong = normalizeComposerDraftText(longText, 120)
        assertEquals("${"a".repeat(120)}…", normalizedLong)

        val emojiText = "😀".repeat(10)
        assertEquals("${"😀".repeat(4)}…", normalizeComposerDraftText(emojiText, 4))

        // Single session / role attachment uses content label
        assertEquals(
            "[Refactor auth flow]",
            formatComposerDraftSnippet(
                "",
                listOf(ContextAttachment(kind = ProtocolConstants.ATTACHMENT_SESSION, path = "sess-1", content = "Refactor   auth\nflow")),
                enImage,
                enAttachment,
                enCount,
            ),
        )
        assertEquals(
            "[reviewer]",
            formatComposerDraftSnippet(
                "",
                listOf(ContextAttachment(kind = ProtocolConstants.CONTEXT_ATTACHMENT_ROLE, path = "reviewer", content = "reviewer")),
                enImage,
                enAttachment,
                enCount,
            ),
        )

        // Single file attachment uses basename (Unix & Windows)
        assertEquals(
            "[MainActivity.kt]",
            formatComposerDraftSnippet(
                "",
                listOf(ContextAttachment(kind = ProtocolConstants.ATTACHMENT_FILE, path = "C:\\repo\\app\\MainActivity.kt")),
                enImage,
                enAttachment,
                enCount,
            ),
        )

        // Single image attachment without path -> localized [Image] / [图片]
        assertEquals(
            "[Image]",
            formatComposerDraftSnippet(
                "",
                listOf(ContextAttachment(kind = "image", content = "data:image/png;base64,abc")),
                enImage,
                enAttachment,
                enCount,
            ),
        )
        assertEquals(
            "[图片]",
            formatComposerDraftSnippet(
                "",
                listOf(ContextAttachment(kind = "image", content = "data:image/png;base64,abc")),
                zhImage,
                zhAttachment,
                zhCount,
            ),
        )

        // Single generic attachment without path -> localized [Attachment] / [附件]
        assertEquals(
            "[Attachment]",
            formatComposerDraftSnippet(
                "",
                listOf(ContextAttachment(kind = "binary")),
                enImage,
                enAttachment,
                enCount,
            ),
        )
        assertEquals(
            "[附件]",
            formatComposerDraftSnippet(
                "",
                listOf(ContextAttachment(kind = "binary")),
                zhImage,
                zhAttachment,
                zhCount,
            ),
        )

        // Multiple attachments -> localized count
        val twoAtts = listOf(
            ContextAttachment(kind = ProtocolConstants.ATTACHMENT_FILE, path = "a.kt"),
            ContextAttachment(kind = ProtocolConstants.ATTACHMENT_FILE, path = "b.kt"),
        )
        assertEquals("[2 attachments]", formatComposerDraftSnippet("", twoAtts, enImage, enAttachment, enCount))
        assertEquals("[2 个附件]", formatComposerDraftSnippet("", twoAtts, zhImage, zhAttachment, zhCount))

        // Encode/decode empty & corrupted JSON safety
        assertEquals("", encodeComposerDrafts(PersistedComposerDrafts()))
        assertEquals(PersistedComposerDrafts(), decodeComposerDrafts("{invalid json"))
        val roundTrip = decodeComposerDrafts(
            encodeComposerDrafts(
                PersistedComposerDrafts(
                    sessionDrafts = mapOf(
                        "s-valid" to ComposerDraft(text = "hi"),
                        "s-empty" to ComposerDraft(text = "   "),
                    ),
                    newSessionDrafts = mapOf(
                        "p1" to PersistedNewSessionDraft(projectId = "p1", prompt = "draft"),
                        "p2" to PersistedNewSessionDraft(projectId = "p2", prompt = "  "),
                    ),
                ),
            ),
        )
        assertEquals(setOf("s-valid"), roundTrip.sessionDrafts.keys)
        assertEquals(setOf("p1"), roundTrip.newSessionDrafts.keys)
    }
}
