package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.i18n.UiMessageSpec
import io.github.xinghe98.skein.protocol.BrowseProjectDirsResult
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.ProjectBrowseRoot
import io.github.xinghe98.skein.protocol.ProjectDirEntry
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.ProjectDirBrowserState
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.toUiActions
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class ProjectDirBrowserParityTest {

    private data class BrowseCall(
        val hostId: String,
        val path: String,
        val includeHidden: Boolean,
        val query: String,
        val limit: Int,
    )

    private class FakeBrowseClient(
        initialSnapshot: StateSnapshot = StateSnapshot(
            hosts = listOf(
                HostState(
                    host = HostInfo(
                        id = "host-1",
                        name = "Workstation",
                        mode = ProtocolConstants.TRANSPORT_WSS,
                        connected = true,
                    ),
                    phase = ProtocolConstants.PHASE_LIVE,
                ),
                HostState(
                    host = HostInfo(
                        id = "host-2",
                        name = "Lab GPU",
                        mode = ProtocolConstants.TRANSPORT_WSS,
                        connected = true,
                    ),
                    phase = ProtocolConstants.PHASE_LIVE,
                ),
            ),
        ),
        private val browseHandler: suspend (BrowseCall) -> Result<BrowseProjectDirsResult>,
    ) : SkeinMobileClient {
        private val _state = MutableStateFlow(ClientBridgeState(snapshot = initialSnapshot))
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()

        private val _tokens = MutableSharedFlow<IssuedTokenEvent>(extraBufferCapacity = 4)
        override val issuedTokens: Flow<IssuedTokenEvent> = _tokens.asSharedFlow()

        private val _alerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 4)
        override val securityAlerts: Flow<SecurityAlertEvent> = _alerts.asSharedFlow()

        val calls = mutableListOf<BrowseCall>()

        override suspend fun browseProjectDirs(
            hostId: String,
            path: String,
            includeHidden: Boolean,
            query: String,
            limit: Int,
        ): Result<BrowseProjectDirsResult> {
            val call = BrowseCall(
                hostId = hostId,
                path = path,
                includeHidden = includeHidden,
                query = query,
                limit = limit,
            )
            calls += call
            return browseHandler(call)
        }

        override suspend fun restoreHosts(records: List<StoredHostRecord>) = Unit
        override suspend fun registerAndConnectPairing(bundleJson: String): Result<HostInfo> =
            Result.failure(UnsupportedOperationException())
        override suspend fun connectHost(hostId: String): Result<Unit> = Result.success(Unit)
        override suspend fun disconnectHost(hostId: String): Result<Unit> = Result.success(Unit)
        override suspend fun removeHost(hostId: String): Result<Unit> = Result.success(Unit)
        override suspend fun refreshSnapshot(): Result<Unit> = Result.success(Unit)
        override suspend fun fetchSessionDigest(hostId: String, sessionId: String): Result<SessionDigest> =
            Result.success(SessionDigest(sessionId = sessionId))
        override suspend fun startTurn(
            hostId: String,
            sessionId: String,
            prompt: String,
            clientMsgId: String,
        ): Result<String> = Result.success("cmsg-1")
        override suspend fun steerTurn(
            hostId: String,
            sessionId: String,
            turnId: String,
            instruction: String,
            clientMsgId: String,
        ): Result<String> = Result.success("cmsg-1")
        override suspend fun retryOptimistic(clientMsgId: String): Result<Unit> = Result.success(Unit)
        override suspend fun dismissOptimistic(clientMsgId: String): Boolean = false
        override suspend fun cancelTurn(hostId: String, sessionId: String, turnId: String): Result<Unit> =
            Result.success(Unit)
        override suspend fun respondApproval(
            hostId: String,
            sessionId: String,
            approvalId: String,
            decision: String,
            note: String,
        ): Result<Unit> = Result.success(Unit)
        override fun setLocale(localeTag: String) = Unit
        override fun parsePairingPreview(rawJson: String): Result<PairingBundle> =
            Result.failure(UnsupportedOperationException())
        override fun close() = Unit
    }

    private fun sampleRoots(): List<ProjectBrowseRoot> = listOf(
        ProjectBrowseRoot(label = "Home", path = "/Users/demo", kind = "home"),
        ProjectBrowseRoot(label = "Projects", path = "/Users/demo/Projects", kind = "shortcut"),
        ProjectBrowseRoot(label = "/", path = "/", kind = "root"),
    )

    @Test
    fun `opening browser loads default home directory and quick navigation roots`() =
        runTest(UnconfinedTestDispatcher()) {
            val demo = DemoPreviewBridgeClient()
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { demo },
                scope = this,
            )
            val actions = vm.toUiActions()

            actions.onOpenProjectDirBrowser("host-devbox", "")

            val browser = vm.uiState.value.projectDirBrowser
            assertTrue(browser.visible)
            assertEquals("host-devbox", browser.hostId)
            assertFalse(browser.isLoading)
            assertFalse(browser.isUnsupported)
            assertEquals("", browser.errorMessage)
            assertEquals("/Users/demo", browser.currentPath)
            assertEquals("/Users", browser.parentPath)
            assertEquals("/Users/demo", browser.homePath)
            assertEquals("/", browser.pathSep)
            assertTrue(browser.roots.any { it.kind == "home" && it.path == "/Users/demo" })
            assertTrue(browser.roots.any { it.kind == "root" && it.path == "/" })
            assertEquals(listOf("Desktop", "Documents", "Projects"), browser.entries.map { it.name })
            vm.close()
        }

    @Test
    fun `entering subdirectory updates currentPath and parentPath and navigating up returns to parent`() =
        runTest(UnconfinedTestDispatcher()) {
            val demo = DemoPreviewBridgeClient()
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { demo },
                scope = this,
            )
            val actions = vm.toUiActions()

            actions.onOpenProjectDirBrowser("host-devbox", "")
            assertEquals("/Users/demo", vm.uiState.value.projectDirBrowser.currentPath)
            assertEquals("/Users", vm.uiState.value.projectDirBrowser.parentPath)

            // Enter subdirectory /Users/demo/Projects
            actions.onBrowseProjectDirs("host-devbox", "/Users/demo/Projects", null, "")
            val inProjects = vm.uiState.value.projectDirBrowser
            assertEquals("/Users/demo/Projects", inProjects.currentPath)
            assertEquals("/Users/demo", inProjects.parentPath)
            assertTrue(inProjects.entries.any { it.name == "skein" && it.isGit })

            // Navigate Up back to parent
            actions.onBrowseProjectDirs("host-devbox", inProjects.parentPath, null, "")
            val backHome = vm.uiState.value.projectDirBrowser
            assertEquals("/Users/demo", backHome.currentPath)
            assertEquals("/Users", backHome.parentPath)

            // Navigate to root "/" has empty parentPath
            actions.onBrowseProjectDirs("host-devbox", "/", null, "")
            val atRoot = vm.uiState.value.projectDirBrowser
            assertEquals("/", atRoot.currentPath)
            assertEquals("", atRoot.parentPath)

            vm.close()
        }

    @Test
    fun `opening browser with nonexistent initialPath gracefully falls back to default home directory`() =
        runTest(UnconfinedTestDispatcher()) {
            val client = FakeBrowseClient { call ->
                when (call.path) {
                    "/does/not/exist" -> Result.failure(
                        IllegalArgumentException("ERR_PROJECT_NOT_FOUND: directory not found: /does/not/exist"),
                    )
                    "" -> Result.success(
                        BrowseProjectDirsResult(
                            path = "/Users/demo",
                            parentPath = "/Users",
                            pathSep = "/",
                            homePath = "/Users/demo",
                            roots = sampleRoots(),
                            entries = listOf(
                                ProjectDirEntry(name = "Projects", path = "/Users/demo/Projects"),
                            ),
                        ),
                    )
                    else -> Result.failure(IllegalArgumentException("unexpected path ${call.path}"))
                }
            }
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            vm.openProjectDirBrowser("host-1", "/does/not/exist")

            assertEquals(listOf("/does/not/exist", ""), client.calls.map { it.path })
            val browser = vm.uiState.value.projectDirBrowser
            assertTrue(browser.visible)
            assertFalse(browser.isLoading)
            assertFalse(browser.isUnsupported)
            assertEquals("", browser.errorMessage)
            assertEquals("/Users/demo", browser.currentPath)
            assertEquals("/Users", browser.parentPath)
            assertEquals(listOf("Projects"), browser.entries.map { it.name })
            vm.close()
        }

    @Test
    fun `fallback home failure resets stale nonexistent currentPath cleanly`() =
        runTest(UnconfinedTestDispatcher()) {
            val client = FakeBrowseClient { call ->
                when (call.path) {
                    "/missing/dir" -> Result.failure(IllegalArgumentException("ERR_PROJECT_NOT_FOUND: directory not found"))
                    "" -> Result.failure(IllegalStateException("connection timed out"))
                    else -> Result.failure(IllegalStateException("unexpected"))
                }
            }
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            vm.openProjectDirBrowser("host-1", "/missing/dir")

            assertEquals(listOf("/missing/dir", ""), client.calls.map { it.path })
            val browser = vm.uiState.value.projectDirBrowser
            assertTrue(browser.visible)
            assertFalse(browser.isLoading)
            assertFalse(browser.isUnsupported)
            assertEquals("", browser.currentPath)
            assertEquals("connection timed out", browser.errorMessage)
            vm.close()
        }

    @Test
    fun `stale out-of-order concurrent requests cannot overwrite newer browser state`() =
        runTest(UnconfinedTestDispatcher()) {
            val slowDeferred = CompletableDeferred<Result<BrowseProjectDirsResult>>()
            val fastDeferred = CompletableDeferred<Result<BrowseProjectDirsResult>>()
            val client = FakeBrowseClient { call ->
                when (call.path) {
                    "/slow" -> slowDeferred.await()
                    "/fast" -> fastDeferred.await()
                    else -> Result.success(BrowseProjectDirsResult(path = call.path))
                }
            }
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            vm.openProjectDirBrowser("host-1", "/slow")
            assertTrue(vm.uiState.value.projectDirBrowser.isLoading)

            // Issue newer navigation while /slow is still in flight
            vm.browseProjectDirs("host-1", "/fast", includeHidden = true, query = "api")

            // Newer request completes first
            fastDeferred.complete(
                Result.success(
                    BrowseProjectDirsResult(
                        path = "/fast",
                        parentPath = "/",
                        pathSep = "/",
                        homePath = "/Users/demo",
                        roots = sampleRoots(),
                        entries = listOf(ProjectDirEntry(name = "api-service", path = "/fast/api-service", isGit = true)),
                    ),
                ),
            )
            val afterFast = vm.uiState.value.projectDirBrowser
            assertFalse(afterFast.isLoading)
            assertEquals("/fast", afterFast.currentPath)
            assertTrue(afterFast.includeHidden)
            assertEquals("api", afterFast.filterQuery)
            assertEquals(listOf("api-service"), afterFast.entries.map { it.name })

            // Stale older request resolves late — must NOT overwrite newer state
            slowDeferred.complete(
                Result.success(
                    BrowseProjectDirsResult(
                        path = "/slow",
                        parentPath = "/",
                        pathSep = "/",
                        homePath = "/Users/demo",
                        roots = sampleRoots(),
                        entries = listOf(ProjectDirEntry(name = "stale-entry", path = "/slow/stale-entry")),
                    ),
                ),
            )
            val afterLateSlow = vm.uiState.value.projectDirBrowser
            assertEquals("/fast", afterLateSlow.currentPath)
            assertEquals(listOf("api-service"), afterLateSlow.entries.map { it.name })
            assertEquals("", afterLateSlow.errorMessage)
            assertFalse(afterLateSlow.isUnsupported)

            // Stale older failure also cannot clobber newer state
            val staleFailDeferred = CompletableDeferred<Result<BrowseProjectDirsResult>>()
            val freshOkDeferred = CompletableDeferred<Result<BrowseProjectDirsResult>>()
            val client2 = FakeBrowseClient { call ->
                when (call.path) {
                    "/old-fail" -> staleFailDeferred.await()
                    "/new-ok" -> freshOkDeferred.await()
                    else -> Result.success(BrowseProjectDirsResult(path = call.path))
                }
            }
            val vm2 = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client2 },
                scope = this,
            )
            vm2.openProjectDirBrowser("host-1", "/old-fail")
            vm2.browseProjectDirs("host-1", "/new-ok", null, "")
            freshOkDeferred.complete(
                Result.success(BrowseProjectDirsResult(path = "/new-ok", parentPath = "/")),
            )
            staleFailDeferred.complete(
                Result.failure(IllegalStateException("ERR_METHOD_NOT_FOUND: stale failure")),
            )
            val state2 = vm2.uiState.value.projectDirBrowser
            assertEquals("/new-ok", state2.currentPath)
            assertEquals("", state2.errorMessage)
            assertFalse(state2.isUnsupported)

            vm.close()
            vm2.close()
        }

    @Test
    fun `includeHidden toggle and query filter propagate cleanly and reset on host switch`() =
        runTest(UnconfinedTestDispatcher()) {
            val client = FakeBrowseClient { call ->
                val resolved = call.path.ifEmpty { "/Users/demo" }
                Result.success(
                    BrowseProjectDirsResult(
                        path = resolved,
                        parentPath = if (resolved == "/") "" else "/Users",
                        pathSep = "/",
                        homePath = "/Users/demo",
                        roots = sampleRoots(),
                        entries = emptyList(),
                    ),
                )
            }
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            vm.openProjectDirBrowser("host-1", "")
            assertFalse(vm.uiState.value.projectDirBrowser.includeHidden)
            assertEquals("", vm.uiState.value.projectDirBrowser.filterQuery)

            // Toggle includeHidden -> preserves query ("")
            vm.browseProjectDirs("host-1", "/Users/demo", includeHidden = true, query = null)
            assertTrue(vm.uiState.value.projectDirBrowser.includeHidden)
            assertEquals("", vm.uiState.value.projectDirBrowser.filterQuery)

            // Apply filter query -> preserves includeHidden (true)
            vm.browseProjectDirs("host-1", "/Users/demo", includeHidden = null, query = "conf")
            assertTrue(vm.uiState.value.projectDirBrowser.includeHidden)
            assertEquals("conf", vm.uiState.value.projectDirBrowser.filterQuery)

            // Switch host with null flags -> resets includeHidden & filterQuery cleanly
            vm.browseProjectDirs("host-2", "/srv", includeHidden = null, query = null)
            val switched = vm.uiState.value.projectDirBrowser
            assertEquals("host-2", switched.hostId)
            assertEquals("/srv", switched.currentPath)
            assertFalse(switched.includeHidden)
            assertEquals("", switched.filterQuery)

            assertEquals(
                listOf(
                    BrowseCall("host-1", "", false, "", 300),
                    BrowseCall("host-1", "/Users/demo", true, "", 300),
                    BrowseCall("host-1", "/Users/demo", true, "conf", 300),
                    BrowseCall("host-2", "/srv", false, "", 300),
                ),
                client.calls,
            )
            vm.close()
        }

    @Test
    fun `ERR_METHOD_NOT_FOUND and equivalent unsupported errors set isUnsupported without fallback retry`() =
        runTest(UnconfinedTestDispatcher()) {
            val unsupportedErrors = listOf(
                IllegalStateException("${ProtocolConstants.ERR_METHOD_NOT_FOUND}: project.browse_dirs"),
                IllegalStateException("JSON-RPC error -32601"),
                IllegalStateException("unknown RPC method: project.browse_dirs"),
                UnsupportedOperationException("browseProjectDirs is not implemented"),
                RuntimeException("wrapped", IllegalStateException("ERR_METHOD_NOT_FOUND")),
            )

            unsupportedErrors.forEach { failure ->
                val client = FakeBrowseClient { Result.failure(failure) }
                val vm = SkeinAppViewModel(
                    tokenStore = InMemoryTokenStore(),
                    preferences = InMemoryAppPreferences(),
                    liveClientFactory = { client },
                    scope = this,
                )

                vm.openProjectDirBrowser("host-1", "/Users/demo/Projects")

                assertEquals(
                    "Unsupported error must NOT trigger fallback retry for $failure",
                    1,
                    client.calls.size,
                )
                val browser = vm.uiState.value.projectDirBrowser
                assertTrue(browser.visible)
                assertFalse(browser.isLoading)
                assertTrue("Expected isUnsupported=true for $failure", browser.isUnsupported)
                assertEquals("", browser.errorMessage)
                vm.close()
            }
        }

    @Test
    fun `closeProjectModal closeProjectDirBrowser disconnectHost and removeHost clear browser state and drop late responses`() =
        runTest(UnconfinedTestDispatcher()) {
            val pending = CompletableDeferred<Result<BrowseProjectDirsResult>>()
            val client = FakeBrowseClient { pending.await() }
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            vm.openProjectModal()
            assertTrue(vm.uiState.value.projectOpenModalVisible)

            vm.openProjectDirBrowser("host-1", "/Users/demo")
            assertTrue(vm.uiState.value.projectDirBrowser.visible)
            assertTrue(vm.uiState.value.projectDirBrowser.isLoading)

            // Closing the project modal clears browser state & bumps requestSeq
            vm.closeProjectModal(dismissedEmpty = true)
            assertFalse(vm.uiState.value.projectOpenModalVisible)
            assertTrue(vm.uiState.value.projectModalDismissedEmpty)
            assertEquals(ProjectDirBrowserState(), vm.uiState.value.projectDirBrowser)

            // Late response arriving after close must be ignored
            pending.complete(
                Result.success(
                    BrowseProjectDirsResult(
                        path = "/Users/demo",
                        entries = listOf(ProjectDirEntry(name = "Projects", path = "/Users/demo/Projects")),
                    ),
                ),
            )
            assertEquals(ProjectDirBrowserState(), vm.uiState.value.projectDirBrowser)

            // Open with immediate client and verify closeProjectDirBrowser, disconnectHost, removeHost
            val fastClient = FakeBrowseClient {
                Result.success(BrowseProjectDirsResult(path = "/Users/demo", parentPath = "/Users"))
            }
            val vm2 = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { fastClient },
                scope = this,
            )

            vm2.openProjectDirBrowser("host-1", "")
            assertTrue(vm2.uiState.value.projectDirBrowser.visible)
            vm2.closeProjectDirBrowser()
            assertEquals(ProjectDirBrowserState(), vm2.uiState.value.projectDirBrowser)

            vm2.openProjectDirBrowser("host-1", "")
            assertTrue(vm2.uiState.value.projectDirBrowser.visible)
            vm2.disconnectHost("host-1")
            assertEquals(ProjectDirBrowserState(), vm2.uiState.value.projectDirBrowser)

            vm2.openProjectDirBrowser("host-2", "")
            assertTrue(vm2.uiState.value.projectDirBrowser.visible)
            vm2.removeHost("host-2")
            assertEquals(ProjectDirBrowserState(), vm2.uiState.value.projectDirBrowser)

            // Blank hostId warns without opening browser
            vm2.openProjectDirBrowser("   ", "")
            assertFalse(vm2.uiState.value.projectDirBrowser.visible)
            val toastSpec = vm2.uiState.value.toasts.lastOrNull()?.title as? UiMessageSpec.StringKeySpec
            assertEquals(SkeinStr.project_browse_no_host, toastSpec?.key)

            vm.close()
            vm2.close()
        }

    @Test
    fun `DemoPreviewBridgeClient browseProjectDirs handles git badge hidden toggle case-insensitive query missing path and limit truncation`() =
        runTest(UnconfinedTestDispatcher()) {
            val demo = DemoPreviewBridgeClient()

            // 1. Default home excludes hidden dirs and exposes roots
            val home = demo.browseProjectDirs("host-devbox").getOrThrow()
            assertEquals("/Users/demo", home.path)
            assertEquals("/Users", home.parentPath)
            assertEquals("/Users/demo", home.homePath)
            assertEquals("/", home.pathSep)
            assertEquals(listOf("Desktop", "Documents", "Projects"), home.entries.map { it.name })
            assertFalse(home.truncated)
            assertTrue(home.roots.any { it.kind == "home" && it.path == "/Users/demo" })

            // 2. Tilde normalization & trailing slashes
            val tildeHome = demo.browseProjectDirs("host-devbox", path = "~").getOrThrow()
            assertEquals("/Users/demo", tildeHome.path)
            val tildeProjects = demo.browseProjectDirs("host-devbox", path = "~\\Projects\\").getOrThrow()
            assertEquals("/Users/demo/Projects", tildeProjects.path)
            assertEquals("/Users/demo", tildeProjects.parentPath)

            // 3. Git badge detection (skein & relay-ops are git repos; docs-q4 & sandbox-notes are plain folders)
            val gitByName = tildeProjects.entries.associate { it.name to it.isGit }
            assertEquals(
                mapOf(
                    "docs-q4" to false,
                    "relay-ops" to true,
                    "sandbox-notes" to false,
                    "skein" to true,
                ),
                gitByName,
            )
            assertTrue(tildeProjects.entries.none { it.isHidden })

            // 4. Hidden dir toggle includes dotfolders sorted AFTER visible folders
            val withHidden = demo.browseProjectDirs(
                hostId = "host-devbox",
                path = "/Users/demo/Projects",
                includeHidden = true,
            ).getOrThrow()
            assertEquals(
                listOf("docs-q4", "relay-ops", "sandbox-notes", "skein", ".templates"),
                withHidden.entries.map { it.name },
            )
            assertTrue(withHidden.entries.last().isHidden)
            assertFalse(withHidden.entries.first().isHidden)

            // 5. Case-insensitive query filter
            val queryRes = demo.browseProjectDirs(
                hostId = "host-devbox",
                path = "/Users/demo/Projects",
                includeHidden = true,
                query = "  SKE  ",
            ).getOrThrow()
            assertEquals(listOf("skein"), queryRes.entries.map { it.name })
            assertTrue(queryRes.entries.single().isGit)

            val queryHidden = demo.browseProjectDirs(
                hostId = "host-devbox",
                path = "/Users/demo/Projects",
                includeHidden = true,
                query = "TEMP",
            ).getOrThrow()
            assertEquals(listOf(".templates"), queryHidden.entries.map { it.name })

            // 6. Limit & truncated flag
            val limited = demo.browseProjectDirs(
                hostId = "host-devbox",
                path = "/Users/demo/Projects",
                includeHidden = false,
                limit = 2,
            ).getOrThrow()
            assertEquals(2, limited.entries.size)
            assertEquals(listOf("docs-q4", "relay-ops"), limited.entries.map { it.name })
            assertTrue(limited.truncated)

            val exactLimit = demo.browseProjectDirs(
                hostId = "host-devbox",
                path = "/Users/demo/Projects",
                includeHidden = false,
                limit = 4,
            ).getOrThrow()
            assertEquals(4, exactLimit.entries.size)
            assertFalse(exactLimit.truncated)

            // 7. Root "/" has empty parentPath
            val root = demo.browseProjectDirs("host-devbox", path = "/").getOrThrow()
            assertEquals("/", root.path)
            assertEquals("", root.parentPath)
            assertEquals(listOf("opt", "srv", "Users"), root.entries.map { it.name })

            // 8. Missing path returns ERR_PROJECT_NOT_FOUND failure
            val missing = demo.browseProjectDirs("host-devbox", path = "/nonexistent/folder")
            assertTrue(missing.isFailure)
            assertTrue(
                missing.exceptionOrNull()?.message.orEmpty().contains(ProtocolConstants.ERR_PROJECT_NOT_FOUND),
            )

            demo.close()
        }

    @Test
    fun `BrowseProjectDirsResult tolerates Go null slices and all project_browse i18n keys resolve in en-US and zh-CN`() {
        val decodedNulls = ProtocolJson.decodeFromString<BrowseProjectDirsResult>(
            """
            {
              "path": "/Users/demo",
              "parent_path": "/Users",
              "path_sep": "/",
              "home_path": "/Users/demo",
              "roots": null,
              "entries": null,
              "truncated": false
            }
            """.trimIndent(),
        )
        assertEquals("/Users/demo", decodedNulls.path)
        assertTrue(decodedNulls.roots.isEmpty())
        assertTrue(decodedNulls.entries.isEmpty())

        val plainKeys = listOf(
            SkeinStr.project_browse_btn,
            SkeinStr.project_browse_empty,
            SkeinStr.project_browse_empty_filtered,
            SkeinStr.project_browse_git_badge,
            SkeinStr.project_browse_load_failed,
            SkeinStr.project_browse_loading,
            SkeinStr.project_browse_no_host,
            SkeinStr.project_browse_parent_dir,
            SkeinStr.project_browse_retry,
            SkeinStr.project_browse_root_home,
            SkeinStr.project_browse_search_placeholder,
            SkeinStr.project_browse_select_current,
            SkeinStr.project_browse_show_hidden,
            SkeinStr.project_browse_title,
            SkeinStr.project_browse_unsupported,
        )
        plainKeys.forEach { key ->
            val en = SkeinStringCatalog.raw("en-US", key)
            val zh = SkeinStringCatalog.raw("zh-CN", key)
            assertTrue("Expected non-blank en-US for $key", en.isNotBlank() && en != key)
            assertTrue("Expected non-blank zh-CN for $key", zh.isNotBlank() && zh != key)
        }

        assertTrue(
            SkeinStringCatalog.resolve("en-US", SkeinStr.project_browse_error_with_reason, "permission denied")
                .contains("permission denied"),
        )
        assertTrue(
            SkeinStringCatalog.resolve("zh-CN", SkeinStr.project_browse_error_with_reason, "无权限")
                .contains("无权限"),
        )
        assertTrue(
            SkeinStringCatalog.resolve("en-US", SkeinStr.project_browse_truncated, 300).contains("300"),
        )
        assertTrue(
            SkeinStringCatalog.resolve("zh-CN", SkeinStr.project_browse_truncated, 300).contains("300"),
        )
    }
}
