package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.i18n.SkeinErrorLocalizer
import io.github.xinghe98.skein.protocol.GitUrlSupport
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.RPCError
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.ui.components.AutocompleteKind
import io.github.xinghe98.skein.ui.components.detectAutocompleteTrigger
import io.github.xinghe98.skein.ui.screens.replaceAutocompleteToken
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.serialization.json.JsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class UxParityRegressionTest {

    @Test
    fun `detectAutocompleteTrigger fires after CJK and punctuation and preserves prefix on replace`() {
        val cjkText = "使用rea对@百福"
        val cjkTrigger = detectAutocompleteTrigger(cjkText)
        assertEquals(AutocompleteKind.FILES, cjkTrigger.kind)
        assertEquals("百福", cjkTrigger.query)
        assertEquals(cjkText.indexOf('@'), cjkTrigger.tokenStart)
        assertEquals(cjkText.length, cjkTrigger.tokenEnd)
        assertEquals(
            "使用rea对@新百福钉.apk ",
            replaceAutocompleteToken(cjkText, cjkTrigger, "@新百福钉.apk "),
        )

        val parenTrigger = detectAutocompleteTrigger("请看(@app")
        assertEquals(AutocompleteKind.FILES, parenTrigger.kind)
        assertEquals("app", parenTrigger.query)
        assertEquals("请看(".length, parenTrigger.tokenStart)

        val fullWidthTrigger = detectAutocompleteTrigger("（@新百福钉")
        assertEquals(AutocompleteKind.FILES, fullWidthTrigger.kind)
        assertEquals("新百福钉", fullWidthTrigger.query)
    }

    @Test
    fun `detectAutocompleteTrigger handles unclosed quoted paths with spaces and boundaries`() {
        val quoted = detectAutocompleteTrigger("请看@\"file with spaces")
        assertEquals(AutocompleteKind.FILES, quoted.kind)
        assertEquals("file with spaces", quoted.query)
        assertEquals("请看".length, quoted.tokenStart)

        val parenQuoted = detectAutocompleteTrigger("(@\"Q4 Budget")
        assertEquals(AutocompleteKind.FILES, parenQuoted.kind)
        assertEquals("Q4 Budget", parenQuoted.query)
        assertEquals(1, parenQuoted.tokenStart)

        // Closed quote before caret does not trigger.
        assertEquals(AutocompleteKind.NONE, detectAutocompleteTrigger("@\"file name\"").kind)
        // Newline closes quoted trigger.
        assertEquals(AutocompleteKind.NONE, detectAutocompleteTrigger("@\"file\nnext").kind)
        // Letter before @" is not a bracket boundary.
        assertEquals(AutocompleteKind.NONE, detectAutocompleteTrigger("a@\"foo").kind)
    }

    @Test
    fun `detectAutocompleteTrigger rejects email path and whitespace-closed at tokens`() {
        assertEquals(AutocompleteKind.NONE, detectAutocompleteTrigger("a@b.com").kind)
        assertEquals(AutocompleteKind.NONE, detectAutocompleteTrigger("dir/@foo").kind)
        assertEquals(AutocompleteKind.NONE, detectAutocompleteTrigger("foo@bar@baz").kind)
        assertEquals(AutocompleteKind.NONE, detectAutocompleteTrigger("@foo bar").kind)
        assertEquals(AutocompleteKind.NONE, detectAutocompleteTrigger("@新百福钉 对话").kind)

        // Mid-sentence after space still triggers, and slash behavior is preserved.
        assertEquals(AutocompleteKind.FILES, detectAutocompleteTrigger("使用 @").kind)
        assertEquals(AutocompleteKind.COMMANDS, detectAutocompleteTrigger("/review").kind)
    }

    @Test
    fun `openProject aligns selectedHostFilterId to opened project host`() =
        runTest(UnconfinedTestDispatcher()) {
            val demoClient = DemoPreviewBridgeClient()
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(demoMode = true),
                demoClientFactory = { demoClient },
                scope = this,
            )
            advanceUntilIdle()

            val hostIds = vm.uiState.value.hosts.map { it.host.id }.distinct()
            assertTrue("Demo snapshot must expose at least 2 hosts, got $hostIds", hostIds.size >= 2)
            val openedHost = hostIds.first()
            val otherHost = hostIds.first { it != openedHost }

            vm.setSelectedHostFilter(otherHost)
            assertEquals(otherHost, vm.uiState.value.selectedHostFilterId)

            vm.openProject(openedHost, "/srv/repos/ux-cross-host-new", "ux-cross-host-new")
            advanceUntilIdle()

            val state = vm.uiState.value
            assertEquals(openedHost, state.selectedHostFilterId)
            assertTrue(state.projects.any { it.rootPath == "/srv/repos/ux-cross-host-new" && it.hostId == openedHost })
            vm.close()
        }

    @Test
    fun `GitUrlSupport matches Go protocol git_url parsing and rejects local paths`() {
        val valid = listOf(
            "https://github.com/xinghe98/skein.git" to "skein",
            "https://github.com/xinghe98/skein/#readme" to "skein",
            "http://127.0.0.1:8080/team/demo-repo.git" to "demo-repo",
            "git@github.com:xinghe98/skein.git" to "skein",
            "ssh://git@gitlab.example.com:2222/group/sub/my-app" to "my-app",
            "git://git.example.org/pub/core.git" to "core",
        )
        for ((url, wantName) in valid) {
            assertTrue("expected valid git URL: $url", GitUrlSupport.isGitCloneUrl(url))
            assertEquals(wantName, GitUrlSupport.extractGitRepoName(url))
        }

        val withCreds = GitUrlSupport.parseGitCloneUrl("https://oauth2:ghp_secret@github.com/org/private.git")
        assertNotNull(withCreds)
        assertFalse(withCreds!!.displayUrl.contains("ghp_secret"))
        assertEquals("https://github.com/org/private.git", withCreds.displayUrl)

        val rejected = listOf(
            "",
            "/Users/dev/skein",
            "~/projects/skein",
            "./skein",
            "../skein",
            "C:\\Users\\dev\\skein",
            "C:/Users/dev/skein",
            "D:repo",
            "\\\\server\\share\\repo",
            "file:///tmp/repo.git",
            "ext::sh -c id",
            "--upload-pack=evil",
            "https://github.com/",
            "https://github.com/.git",
            "user@example.com",
            "localhost:8080",
        )
        for (raw in rejected) {
            assertFalse("expected rejected path/input: $raw", GitUrlSupport.isGitCloneUrl(raw))
        }
    }

    @Test
    fun `openProject tracks loading and cloning state, blocks double submit, cancels cleanly, and shows inline error`() =
        runTest(UnconfinedTestDispatcher()) {
            val baseClient = DemoPreviewBridgeClient()
            var pendingGate: CompletableDeferred<Result<Project>>? = null
            var openCalls = 0
            val gatedClient = object : SkeinMobileClient by baseClient {
                override suspend fun openProjectWithName(
                    hostId: String,
                    rootPath: String,
                    name: String,
                ): Result<Project> {
                    openCalls += 1
                    val gate = pendingGate
                    return if (gate != null) gate.await() else baseClient.openProjectWithName(hostId, rootPath, name)
                }
            }

            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(demoMode = true),
                demoClientFactory = { gatedClient },
                scope = this,
            )
            advanceUntilIdle()
            val hostId = vm.uiState.value.hosts.first().host.id

            // 1. Opening a Git URL sets projectOpenInFlight=true and projectOpenCloning=true, and ignores duplicate clicks.
            val gate1 = CompletableDeferred<Result<Project>>()
            pendingGate = gate1
            vm.openProjectModal()
            vm.openProject(hostId, "https://github.com/xinghe98/skein.git", "")
            assertTrue(vm.uiState.value.projectOpenInFlight)
            assertTrue(vm.uiState.value.projectOpenCloning)
            assertNull(vm.uiState.value.projectOpenError)

            vm.openProject(hostId, "https://github.com/xinghe98/skein.git", "")
            assertEquals("duplicate submit while in-flight must be ignored", 1, openCalls)

            // 2. Closing the modal while cloning cancels in-flight state and ignores late completion.
            vm.closeProjectModal(dismissedEmpty = false)
            assertFalse(vm.uiState.value.projectOpenModalVisible)
            assertFalse(vm.uiState.value.projectOpenInFlight)
            assertFalse(vm.uiState.value.projectOpenCloning)
            gate1.complete(
                Result.success(
                    Project(
                        id = "proj-late-ignored",
                        hostId = hostId,
                        name = "skein",
                        rootPath = "/Users/demo/.skein/repos/skein",
                        workspaceKind = ProtocolConstants.WORKSPACE_KIND_GIT,
                    ),
                ),
            )
            advanceUntilIdle()
            assertFalse(vm.uiState.value.projects.any { it.id == "proj-late-ignored" })

            // 3. Clone failure clears loading state and sets inline projectOpenError while keeping modal open.
            val gate2 = CompletableDeferred<Result<Project>>()
            pendingGate = gate2
            vm.openProjectModal()
            vm.openProject(hostId, "git@github.com:org/missing.git", "")
            assertTrue(vm.uiState.value.projectOpenInFlight)
            assertTrue(vm.uiState.value.projectOpenCloning)
            gate2.complete(
                Result.failure(
                    IllegalStateException("[ERR_GIT_CLONE_FAILED:-32603] git clone failed: repository not found"),
                ),
            )
            advanceUntilIdle()

            assertTrue(vm.uiState.value.projectOpenModalVisible)
            assertFalse(vm.uiState.value.projectOpenInFlight)
            assertFalse(vm.uiState.value.projectOpenCloning)
            val errMsg = vm.uiState.value.projectOpenError?.resolve("zh-CN").orEmpty()
            assertTrue("expected localized zh-CN git clone error, got: $errMsg", errMsg.contains("克隆 Git 仓库失败"))
            assertTrue("expected sanitized URL in error, got: $errMsg", errMsg.contains("git@github.com:org/missing.git"))
            assertTrue("expected reason in error, got: $errMsg", errMsg.contains("repository not found"))

            vm.clearProjectOpenError()
            assertNull(vm.uiState.value.projectOpenError)

            // 4. Local folder open sets projectOpenCloning=false while in-flight and succeeds cleanly.
            val gate3 = CompletableDeferred<Result<Project>>()
            pendingGate = gate3
            vm.openProject(hostId, "/srv/docs/handbook", "handbook")
            assertTrue(vm.uiState.value.projectOpenInFlight)
            assertFalse(vm.uiState.value.projectOpenCloning)
            gate3.complete(baseClient.openProjectWithName(hostId, "/srv/docs/handbook", "handbook"))
            advanceUntilIdle()
            assertFalse(vm.uiState.value.projectOpenModalVisible)
            assertFalse(vm.uiState.value.projectOpenInFlight)
            assertTrue(vm.uiState.value.projects.any { it.rootPath == "/srv/docs/handbook" })

            // 5. Structured RPCError localization for ERR_GIT_CLONE_FAILED in both en-US and zh-CN.
            val rpcErr = RPCError(
                code = -32603,
                errorCode = ProtocolConstants.ERR_GIT_CLONE_FAILED,
                message = "git clone failed: permission denied",
                args = mapOf(
                    "url" to JsonPrimitive("https://github.com/org/private.git"),
                    "reason" to JsonPrimitive("permission denied"),
                ),
            )
            val en = SkeinErrorLocalizer.fromRpcError(rpcErr).resolve("en-US")
            val zh = SkeinErrorLocalizer.fromRpcError(rpcErr).resolve("zh-CN")
            assertTrue("en=$en", en.contains("Failed to clone Git repository") && en.contains("permission denied"))
            assertTrue("zh=$zh", zh.contains("克隆 Git 仓库失败") && zh.contains("permission denied"))

            vm.close()
        }
}
