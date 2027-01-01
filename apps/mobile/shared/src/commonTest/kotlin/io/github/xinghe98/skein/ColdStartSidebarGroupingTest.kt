package io.github.xinghe98.skein

import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import io.github.xinghe98.skein.protocol.SidebarGroup
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.screens.resolvePrecomputedOrFallbackGroups
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class ColdStartSidebarGroupingTest {

    @Test
    fun emptyColdStartStateSkipsSynchronousBridgeProviderCall() {
        var providerCalls = 0
        val provider: (SessionGroupMode, SessionSortOrder, String) -> List<SidebarGroup> = { _, _, _ ->
            providerCalls++
            error("cold-start empty state must not invoke synchronous bridge provider on the UI thread")
        }

        val resolved = resolvePrecomputedOrFallbackGroups(SkeinUiState(), provider)
        assertTrue(resolved.isEmpty())
        assertEquals(0, providerCalls)
    }
}
