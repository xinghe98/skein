package io.github.xinghe98.skein

import io.github.xinghe98.skein.resources.Res
import io.github.xinghe98.skein.resources.mascot_empty
import io.github.xinghe98.skein.resources.mascot_welcome
import io.github.xinghe98.skein.ui.components.MASCOT_COMPACT_WINDOW_HEIGHT_DP
import io.github.xinghe98.skein.ui.components.MASCOT_EMPTY_HEIGHT_DP
import io.github.xinghe98.skein.ui.components.MASCOT_EMPTY_MIN_HEIGHT_DP
import io.github.xinghe98.skein.ui.components.MASCOT_TIMELINE_HEIGHT_DP
import io.github.xinghe98.skein.ui.components.MASCOT_WELCOME_HEIGHT_DP
import io.github.xinghe98.skein.ui.components.MASCOT_WELCOME_MIN_HEIGHT_DP
import io.github.xinghe98.skein.ui.components.SkeinMascot
import io.github.xinghe98.skein.ui.components.drawableResource
import io.github.xinghe98.skein.ui.components.shouldShowMascot
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

class MascotParityTest {

    private fun locateRepoPath(relativePath: String): File {
        return generateSequence(File(".").absoluteFile) { it.parentFile }
            .map { File(it, relativePath) }
            .firstOrNull { it.exists() }
            ?: error("Could not locate $relativePath from ${File(".").absolutePath}")
    }

    /** Extracts every `SkeinEmptyState(...)` call invocation block from a Kotlin source file. */
    private fun extractSkeinEmptyStateCalls(source: String): List<String> {
        val calls = mutableListOf<String>()
        val needle = "SkeinEmptyState("
        var searchFrom = 0
        while (true) {
            val start = source.indexOf(needle, searchFrom)
            if (start < 0) break
            // Skip function declaration itself (`fun SkeinEmptyState(`)
            val prefix = source.substring((start - 8).coerceAtLeast(0), start)
            if (prefix.trimEnd().endsWith("fun")) {
                searchFrom = start + needle.length
                continue
            }
            var depth = 0
            var i = start + needle.length - 1
            while (i < source.length) {
                when (source[i]) {
                    '(' -> depth += 1
                    ')' -> {
                        depth -= 1
                        if (depth == 0) {
                            calls += source.substring(start, i + 1)
                            searchFrom = i + 1
                            break
                        }
                    }
                }
                i += 1
            }
            if (depth != 0) break
        }
        return calls
    }

    @Test
    fun `mascot enum constants and drawable resource mappings match design spec`() {
        assertEquals(2, SkeinMascot.entries.size)

        assertEquals("mascot_welcome", SkeinMascot.Welcome.resourceName)
        assertEquals(180, MASCOT_WELCOME_HEIGHT_DP)
        assertEquals(180, SkeinMascot.Welcome.defaultHeightDp)
        assertEquals(160, MASCOT_TIMELINE_HEIGHT_DP)
        assertEquals(420, MASCOT_WELCOME_MIN_HEIGHT_DP)
        assertEquals(420, SkeinMascot.Welcome.minContainerHeightDp)

        assertEquals("mascot_empty", SkeinMascot.Empty.resourceName)
        assertEquals(112, MASCOT_EMPTY_HEIGHT_DP)
        assertEquals(112, SkeinMascot.Empty.defaultHeightDp)
        assertEquals(260, MASCOT_EMPTY_MIN_HEIGHT_DP)
        assertEquals(260, SkeinMascot.Empty.minContainerHeightDp)

        assertEquals(480, MASCOT_COMPACT_WINDOW_HEIGHT_DP)

        val welcomeRes = SkeinMascot.Welcome.drawableResource()
        val emptyRes = SkeinMascot.Empty.drawableResource()
        assertNotNull(welcomeRes)
        assertNotNull(emptyRes)
        assertEquals(Res.drawable.mascot_welcome, welcomeRes)
        assertEquals(Res.drawable.mascot_empty, emptyRes)
        assertNotEquals(welcomeRes, emptyRes)
    }

    @Test
    fun `compose resource mascot PNGs exist and match canonical design assets byte-for-byte`() {
        val pairs = listOf(
            "design/mascot/welcome.png" to "apps/mobile/shared/src/commonMain/composeResources/drawable/mascot_welcome.png",
            "design/mascot/empty.png" to "apps/mobile/shared/src/commonMain/composeResources/drawable/mascot_empty.png",
        )
        val pngMagic = byteArrayOf(
            0x89.toByte(),
            0x50,
            0x4E,
            0x47,
            0x0D,
            0x0A,
            0x1A,
            0x0A,
        )

        for ((canonicalPath, mobilePath) in pairs) {
            val canonicalFile = locateRepoPath(canonicalPath)
            val mobileFile = locateRepoPath(mobilePath)
            assertTrue("Expected canonical mascot asset at $canonicalPath", canonicalFile.isFile)
            assertTrue("Expected mobile compose resource at $mobilePath", mobileFile.isFile)

            val canonicalBytes = canonicalFile.readBytes()
            val mobileBytes = mobileFile.readBytes()
            assertTrue("Expected non-empty PNG payload in $mobilePath", mobileBytes.size > pngMagic.size)
            assertArrayEquals(
                "Expected valid PNG signature in $mobilePath",
                pngMagic,
                mobileBytes.copyOfRange(0, pngMagic.size),
            )
            assertArrayEquals(
                "Mobile compose resource $mobilePath must match $canonicalPath byte-for-byte",
                canonicalBytes,
                mobileBytes,
            )
        }
    }

    @Test
    fun `shouldShowMascot respects null opt-out compact landscape heights and container thresholds`() {
        // Explicit opt-out always suppresses mascot
        assertFalse(shouldShowMascot(mascot = null))
        assertFalse(shouldShowMascot(mascot = null, availableHeightDp = 900f, windowHeightDp = 1024f))

        // Portrait phones and tablets show both Welcome and Empty mascots
        assertTrue(shouldShowMascot(SkeinMascot.Welcome, availableHeightDp = 600f, windowHeightDp = 844f))
        assertTrue(shouldShowMascot(SkeinMascot.Empty, availableHeightDp = 600f, windowHeightDp = 844f))
        assertTrue(shouldShowMascot(SkeinMascot.Welcome, availableHeightDp = null, windowHeightDp = 844f))
        assertTrue(shouldShowMascot(SkeinMascot.Empty, availableHeightDp = null, windowHeightDp = 844f))

        // Exact thresholds allow display
        assertTrue(shouldShowMascot(SkeinMascot.Welcome, availableHeightDp = 420f, windowHeightDp = 480f))
        assertTrue(shouldShowMascot(SkeinMascot.Empty, availableHeightDp = 260f, windowHeightDp = 480f))

        // Landscape phones (< 480dp window height) suppress mascots even inside unbounded LazyColumn items
        assertFalse(shouldShowMascot(SkeinMascot.Welcome, availableHeightDp = null, windowHeightDp = 390f))
        assertFalse(shouldShowMascot(SkeinMascot.Empty, availableHeightDp = null, windowHeightDp = 390f))
        assertFalse(shouldShowMascot(SkeinMascot.Empty, availableHeightDp = 600f, windowHeightDp = 390f))

        // Short containers suppress mascots below each variant's minContainerHeightDp
        assertFalse(shouldShowMascot(SkeinMascot.Empty, availableHeightDp = 240f, windowHeightDp = 844f))
        assertFalse(shouldShowMascot(SkeinMascot.Welcome, availableHeightDp = 380f, windowHeightDp = 844f))
        // 380dp is tall enough for Empty (>= 260dp) but too tight for Welcome (< 420dp)
        assertTrue(shouldShowMascot(SkeinMascot.Empty, availableHeightDp = 380f, windowHeightDp = 844f))

        // Unmeasured / non-finite / non-positive heights do not spuriously hide a requested mascot
        assertTrue(shouldShowMascot(SkeinMascot.Empty, availableHeightDp = Float.POSITIVE_INFINITY, windowHeightDp = 844f))
        assertTrue(shouldShowMascot(SkeinMascot.Empty, availableHeightDp = Float.NaN, windowHeightDp = Float.NaN))
        assertTrue(shouldShowMascot(SkeinMascot.Empty, availableHeightDp = 0f, windowHeightDp = 0f))
    }

    @Test
    fun `SkeinEmptyState defaults to SkeinMascot Empty and excluded call sites pass mascot null`() {
        val expressiveSrc = locateRepoPath(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/components/SkeinExpressive.kt",
        ).readText(Charsets.UTF_8)
        assertTrue(
            "SkeinEmptyState must default mascot parameter to SkeinMascot.Empty",
            expressiveSrc.contains("mascot: SkeinMascot? = SkeinMascot.Empty"),
        )
        assertTrue(
            "SkeinEmptyState must expose optional mascotHeight override defaulting to null",
            expressiveSrc.contains("mascotHeight: Dp? = null"),
        )

        // QuickPickerModal: picker_empty explicitly excludes mascot
        val quickPickerSrc = locateRepoPath(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/QuickPickerModal.kt",
        ).readText(Charsets.UTF_8)
        val quickPickerCalls = extractSkeinEmptyStateCalls(quickPickerSrc)
        assertEquals("Expected 1 SkeinEmptyState call in QuickPickerModal.kt", 1, quickPickerCalls.size)
        assertTrue(
            "QuickPickerModal picker_empty must explicitly pass mascot = null",
            quickPickerCalls.single().contains("mascot = null"),
        )

        // ThreadTimelineScreen: both timeline_empty sites pass Welcome at MASCOT_TIMELINE_HEIGHT_DP;
        // DraftWorkspaceContent !hasProjects passes Welcome and hasProjects renders Welcome above the draft card
        val timelineSrc = locateRepoPath(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/ThreadTimelineScreen.kt",
        ).readText(Charsets.UTF_8)
        val timelineCalls = extractSkeinEmptyStateCalls(timelineSrc)
        assertEquals("Expected 3 SkeinEmptyState calls in ThreadTimelineScreen.kt", 3, timelineCalls.size)
        val timelineEmptyCalls = timelineCalls.filter { it.contains("SkeinStr.timeline_empty") }
        assertEquals("Expected 2 timeline_empty calls in ThreadTimelineScreen.kt", 2, timelineEmptyCalls.size)
        timelineEmptyCalls.forEach { call ->
            assertFalse(
                "timeline_empty must not suppress mascot with mascot = null:\n$call",
                call.contains("mascot = null"),
            )
            assertTrue(
                "timeline_empty must pass mascot = SkeinMascot.Welcome:\n$call",
                call.contains("mascot = SkeinMascot.Welcome"),
            )
            assertTrue(
                "timeline_empty must pass mascotHeight = MASCOT_TIMELINE_HEIGHT_DP.dp:\n$call",
                call.contains("mascotHeight = MASCOT_TIMELINE_HEIGHT_DP.dp"),
            )
        }
        val draftNoProjectCall = timelineCalls.single { it.contains("SkeinStr.project_empty_landing_title") }
        assertTrue(
            "DraftWorkspaceContent no-project landing must pass mascot = SkeinMascot.Welcome",
            draftNoProjectCall.contains("mascot = SkeinMascot.Welcome"),
        )
        val draftStart = timelineSrc.indexOf("private fun DraftWorkspaceContent(")
        assertTrue("Expected DraftWorkspaceContent in ThreadTimelineScreen.kt", draftStart >= 0)
        val draftNoProjectIdx = timelineSrc.indexOf("SkeinStr.project_empty_landing_title", draftStart)
        assertTrue("Expected no-project branch in DraftWorkspaceContent", draftNoProjectIdx >= 0)
        val draftHasProjectsStart = timelineSrc.indexOf("} else {", draftNoProjectIdx)
        val draftHasProjectsEnd = timelineSrc.indexOf("SkeinBottomGradientScrim(", draftHasProjectsStart)
        assertTrue(
            "Expected hasProjects == true branch in DraftWorkspaceContent",
            draftHasProjectsStart in 0 until draftHasProjectsEnd,
        )
        val draftHasProjectsBranch = timelineSrc.substring(draftHasProjectsStart, draftHasProjectsEnd)
        assertTrue(
            "DraftWorkspaceContent hasProjects branch must contain draft_thread_title",
            draftHasProjectsBranch.contains("SkeinStr.draft_thread_title"),
        )
        assertTrue(
            "DraftWorkspaceContent hasProjects branch must read LocalSkeinWindowHeightDp",
            draftHasProjectsBranch.contains("LocalSkeinWindowHeightDp"),
        )
        assertTrue(
            "DraftWorkspaceContent hasProjects branch must gate mascot on draft?.isSubmitting != true",
            draftHasProjectsBranch.contains("draft?.isSubmitting != true"),
        )
        assertTrue(
            "DraftWorkspaceContent hasProjects branch must gate mascot via shouldShowMascot",
            draftHasProjectsBranch.contains("shouldShowMascot("),
        )
        assertTrue(
            "DraftWorkspaceContent hasProjects branch must render SkeinMascotImage",
            draftHasProjectsBranch.contains("SkeinMascotImage("),
        )
        assertTrue(
            "DraftWorkspaceContent hasProjects branch must use SkeinMascot.Welcome",
            draftHasProjectsBranch.contains("SkeinMascot.Welcome"),
        )
        assertTrue(
            "DraftWorkspaceContent hasProjects branch must size mascot to MASCOT_TIMELINE_HEIGHT_DP.dp",
            draftHasProjectsBranch.contains("MASCOT_TIMELINE_HEIGHT_DP.dp"),
        )

        // ArtifactsPane: empty deliverables list uses default Empty mascot; preview dialogs explicitly pass mascot = null
        val artifactsSrc = locateRepoPath(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/review/ArtifactsPane.kt",
        ).readText(Charsets.UTF_8)
        val artifactCalls = extractSkeinEmptyStateCalls(artifactsSrc)
        assertEquals("Expected 3 SkeinEmptyState calls in ArtifactsPane.kt", 3, artifactCalls.size)
        val imageUnavailableCall = artifactCalls.single { it.contains("SkeinStr.image_preview_unavailable") }
        assertTrue(
            "ArtifactsPane image_preview_unavailable must pass mascot = null",
            imageUnavailableCall.contains("mascot = null"),
        )
        val tableEmptyCall = artifactCalls.single { it.contains("SkeinStr.table_preview_empty") }
        assertTrue(
            "ArtifactsPane table_preview_empty must pass mascot = null",
            tableEmptyCall.contains("mascot = null"),
        )

        // SkeinAppScaffold: ExpandedEmptyWorkspace uses SkeinMascot.Welcome and supplies LocalSkeinWindowHeightDp
        val scaffoldSrc = locateRepoPath(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/SkeinAppScaffold.kt",
        ).readText(Charsets.UTF_8)
        assertTrue(
            "SkeinAppScaffold must provide LocalSkeinWindowHeightDp",
            scaffoldSrc.contains("LocalSkeinWindowHeightDp provides"),
        )
        val scaffoldCalls = extractSkeinEmptyStateCalls(scaffoldSrc)
        assertEquals("Expected 1 SkeinEmptyState call in SkeinAppScaffold.kt", 1, scaffoldCalls.size)
        assertTrue(
            "ExpandedEmptyWorkspace must pass mascot = SkeinMascot.Welcome",
            scaffoldCalls.single().contains("mascot = SkeinMascot.Welcome"),
        )

        // SessionsScreen: all 4 sidebar_all_clear calls conditionally suppress mascot when tablet shows ExpandedEmptyWorkspace
        val sessionsSrc = locateRepoPath(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/SessionsScreen.kt",
        ).readText(Charsets.UTF_8)
        val sessionEmptyCalls = extractSkeinEmptyStateCalls(sessionsSrc)
        assertEquals("Expected 4 SkeinEmptyState calls in SessionsScreen.kt", 4, sessionEmptyCalls.size)
        sessionEmptyCalls.forEach { call ->
            assertTrue(
                "SessionsScreen sidebar_all_clear must gate mascot on compactPane && selectedSessionId == null:\n$call",
                call.contains("if (compactPane && selectedSessionId == null) null else SkeinMascot.Empty"),
            )
        }
    }
}
