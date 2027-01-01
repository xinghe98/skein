package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.i18n.SkeinErrorLocalizer
import io.github.xinghe98.skein.protocol.GitUrlSupport
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.RPCError
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SkeinAppViewModel
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class ProjectOpenGitUrlParityTest {

    @Test
    fun gitUrlSupportMatchesGoProtocolAndRejectsLocalPaths() {
        val valid = listOf(
            "https://github.com/xinghe98/skein.git" to "skein",
            "https://github.com/xinghe98/skein/#readme" to "skein",
            "http://127.0.0.1:8080/team/demo-repo.git" to "demo-repo",
            "git@github.com:xinghe98/skein.git" to "skein",
            "ssh://git@gitlab.example.com:2222/group/sub/my-app" to "my-app",
            "git://git.example.org/pub/core.git" to "core",
        )
        for ((url, wantName) in valid) {
            assertTrue(GitUrlSupport.isGitCloneUrl(url), "expected valid git URL: $url")
            assertEquals(wantName, GitUrlSupport.extractGitRepoName(url))
        }

        val withCreds = GitUrlSupport.parseGitCloneUrl("https://oauth2:ghp_secret@github.com/org/private.git")
        assertNotNull(withCreds)
        assertFalse(withCreds.displayUrl.contains("ghp_secret"))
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
            assertFalse(GitUrlSupport.isGitCloneUrl(raw), "expected rejected path/input: $raw")
        }
    }

    @Test
    fun openProjectTracksLoadingCloningCancelAndInlineErrors() =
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

            // 1. Opening a Git URL sets projectOpenInFlight=true and projectOpenCloning=true, blocking duplicates.
            val gate1 = CompletableDeferred<Result<Project>>()
            pendingGate = gate1
            vm.openProjectModal()
            vm.openProject(hostId, "https://github.com/xinghe98/skein.git", "")
            assertTrue(vm.uiState.value.projectOpenInFlight)
            assertTrue(vm.uiState.value.projectOpenCloning)
            assertNull(vm.uiState.value.projectOpenError)

            vm.openProject(hostId, "https://github.com/xinghe98/skein.git", "")
            assertEquals(1, openCalls, "duplicate submit while in-flight must be ignored")

            // 2. Closing modal while cloning resets loading state and drops late completion.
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

            // 3. Clone failure clears loading and surfaces localized inline error while keeping modal open.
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
            assertTrue(errMsg.contains("克隆 Git 仓库失败"), "expected zh-CN git clone error, got: $errMsg")
            assertTrue(errMsg.contains("git@github.com:org/missing.git"), "expected URL in error, got: $errMsg")
            assertTrue(errMsg.contains("repository not found"), "expected reason in error, got: $errMsg")

            vm.clearProjectOpenError()
            assertNull(vm.uiState.value.projectOpenError)

            // 4. Local folder open sets projectOpenCloning=false while in-flight and succeeds.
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
            assertTrue(en.contains("Failed to clone Git repository") && en.contains("permission denied"), "en=$en")
            assertTrue(zh.contains("克隆 Git 仓库失败") && zh.contains("permission denied"), "zh=$zh")

            vm.close()
        }
}
