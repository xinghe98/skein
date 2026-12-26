package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.ui.components.AutocompleteKind
import io.github.xinghe98.skein.ui.components.detectAutocompleteTrigger
import io.github.xinghe98.skein.ui.screens.replaceAutocompleteToken
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import org.junit.Assert.assertEquals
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
}
