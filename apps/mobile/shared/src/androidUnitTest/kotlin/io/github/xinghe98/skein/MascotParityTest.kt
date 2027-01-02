package io.github.xinghe98.skein

import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.protocol.SessionCardMascotMotion
import io.github.xinghe98.skein.protocol.SessionCardStatusDot
import io.github.xinghe98.skein.resources.Res
import io.github.xinghe98.skein.resources.mascot_empty
import io.github.xinghe98.skein.resources.mascot_sidebar_needs_input
import io.github.xinghe98.skein.resources.mascot_sidebar_typing
import io.github.xinghe98.skein.resources.mascot_sidebar_working
import io.github.xinghe98.skein.resources.mascot_welcome
import io.github.xinghe98.skein.ui.components.MASCOT_COMPACT_WINDOW_HEIGHT_DP
import io.github.xinghe98.skein.ui.components.MASCOT_EMPTY_HEIGHT_DP
import io.github.xinghe98.skein.ui.components.MASCOT_EMPTY_MIN_HEIGHT_DP
import io.github.xinghe98.skein.ui.components.MASCOT_TIMELINE_HEIGHT_DP
import io.github.xinghe98.skein.ui.components.MASCOT_WELCOME_HEIGHT_DP
import io.github.xinghe98.skein.ui.components.MASCOT_WELCOME_MIN_HEIGHT_DP
import io.github.xinghe98.skein.ui.components.MASCOT_WORKING_STAGE_BOB_PERIOD_MS
import io.github.xinghe98.skein.ui.components.MascotStartingButtonSize
import io.github.xinghe98.skein.ui.components.MascotStartingChipSize
import io.github.xinghe98.skein.ui.components.MascotStartingInlineSize
import io.github.xinghe98.skein.ui.components.MascotStartingStageCompactSize
import io.github.xinghe98.skein.ui.components.MascotStartingStageSize
import io.github.xinghe98.skein.ui.components.SIDEBAR_MASCOT_FRAME_COUNT
import io.github.xinghe98.skein.ui.components.SIDEBAR_NEEDS_INPUT_FRAME_MS
import io.github.xinghe98.skein.ui.components.SIDEBAR_WORKING_FRAME_MS
import io.github.xinghe98.skein.ui.components.SidebarMascotNestedSize
import io.github.xinghe98.skein.ui.components.SidebarMascotOverlayMetrics
import io.github.xinghe98.skein.ui.components.SidebarMascotSize
import io.github.xinghe98.skein.ui.components.SidebarUnreadBadgeCompactSize
import io.github.xinghe98.skein.ui.components.SidebarUnreadBadgeSize
import io.github.xinghe98.skein.ui.components.SkeinMascot
import io.github.xinghe98.skein.ui.components.drawableResource
import io.github.xinghe98.skein.ui.components.mascotWorkingLoaderFrameIndex
import io.github.xinghe98.skein.ui.components.mascotWorkingLoaderVerticalBobDp
import io.github.xinghe98.skein.ui.components.shouldShowMascot
import io.github.xinghe98.skein.ui.components.sidebarMascotCompositeWidth
import io.github.xinghe98.skein.ui.components.sidebarMascotFrameIndex
import io.github.xinghe98.skein.ui.components.sidebarMascotOverlayMetrics
import io.github.xinghe98.skein.ui.components.sidebarMascotPhaseOffset
import io.github.xinghe98.skein.ui.components.sidebarMascotVerticalBobDp
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File
import kotlin.math.PI
import kotlin.math.sin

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

    private fun readPngDimensions(bytes: ByteArray): Pair<Int, Int> {
        assertTrue("PNG payload too short for IHDR header", bytes.size >= 24)
        val chunkType = bytes.copyOfRange(12, 16).decodeToString()
        assertEquals("Expected IHDR chunk immediately after PNG signature", "IHDR", chunkType)
        fun readIntBE(offset: Int): Int =
            ((bytes[offset].toInt() and 0xFF) shl 24) or
                ((bytes[offset + 1].toInt() and 0xFF) shl 16) or
                ((bytes[offset + 2].toInt() and 0xFF) shl 8) or
                (bytes[offset + 3].toInt() and 0xFF)
        return readIntBE(16) to readIntBE(20)
    }

    @Test
    fun `sidebar animated mascot sprite sheets exist match canonical assets byte-for-byte and have 4x1 512x128 geometry`() {
        val pairs = listOf(
            "design/mascot/sidebar_working.png" to "apps/mobile/shared/src/commonMain/composeResources/drawable/mascot_sidebar_working.png",
            "design/mascot/sidebar_typing.png" to "apps/mobile/shared/src/commonMain/composeResources/drawable/mascot_sidebar_typing.png",
            "design/mascot/sidebar_needs_input.png" to "apps/mobile/shared/src/commonMain/composeResources/drawable/mascot_sidebar_needs_input.png",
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
            assertTrue("Expected canonical sidebar mascot sprite at $canonicalPath", canonicalFile.isFile)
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

            val (width, height) = readPngDimensions(mobileBytes)
            assertEquals("Expected 512px width for 4-frame sprite sheet $mobilePath", 512, width)
            assertEquals("Expected 128px height for 4-frame sprite sheet $mobilePath", 128, height)
            assertEquals(
                "Expected exact ${SIDEBAR_MASCOT_FRAME_COUNT}:1 aspect ratio for $mobilePath",
                height * SIDEBAR_MASCOT_FRAME_COUNT,
                width,
            )
        }

        val workingRes = Res.drawable.mascot_sidebar_working
        val typingRes = Res.drawable.mascot_sidebar_typing
        val needsInputRes = Res.drawable.mascot_sidebar_needs_input
        assertNotNull(workingRes)
        assertNotNull(typingRes)
        assertNotNull(needsInputRes)
        assertNotEquals(workingRes, needsInputRes)
        assertNotEquals(typingRes, workingRes)
        assertNotEquals(typingRes, needsInputRes)
        assertNotEquals(workingRes, Res.drawable.mascot_welcome)
        assertNotEquals(needsInputRes, Res.drawable.mascot_empty)
    }

    @Test
    fun `typing motion keeps the body still while bounce motion keeps the tool-run bob`() {
        val sid = "s-work"
        val phase = sidebarMascotPhaseOffset(sid)
        for (ms in listOf(0L, 70L, 120L, 140L, 210L, 280L, 420L, 560L, 12345L)) {
            // Typing still cycles the hands at the WORKING cadence...
            assertEquals(
                "TYPING frame @ ${ms}ms follows the WORKING cadence",
                ((ms / SIDEBAR_WORKING_FRAME_MS) % SIDEBAR_MASCOT_FRAME_COUNT + phase).toInt() % SIDEBAR_MASCOT_FRAME_COUNT,
                sidebarMascotFrameIndex(SessionCardStatusDot.WORKING, sid, ms, reducedMotion = false),
            )
            // ...but never applies the vertical bob.
            assertEquals(
                "TYPING bob @ ${ms}ms must be 0f",
                0f,
                sidebarMascotVerticalBobDp(SessionCardStatusDot.WORKING, sid, ms, false, SessionCardMascotMotion.TYPING),
                1e-6f,
            )
            // Bounce (tools running) matches the default working bob exactly.
            assertEquals(
                sidebarMascotVerticalBobDp(SessionCardStatusDot.WORKING, sid, ms, false),
                sidebarMascotVerticalBobDp(SessionCardStatusDot.WORKING, sid, ms, false, SessionCardMascotMotion.BOUNCE),
                1e-6f,
            )
            // Needs-input keeps its waving bob regardless of motion.
            assertEquals(
                sidebarMascotVerticalBobDp(SessionCardStatusDot.NEEDS_INPUT, sid, ms, false),
                sidebarMascotVerticalBobDp(SessionCardStatusDot.NEEDS_INPUT, sid, ms, false, SessionCardMascotMotion.TYPING),
                1e-6f,
            )
        }
        assertEquals(0.55f, sidebarMascotVerticalBobDp(SessionCardStatusDot.WORKING, "", 70L, false, SessionCardMascotMotion.BOUNCE), 1e-5f)

        // Desktop parity: the typing variant must zero the bob in sidebar_mascot_anim.go too.
        val desktopAnim = generateSequence(File(".").absoluteFile) { it.parentFile }
            .map { File(it, "apps/desktop/internal/gui/sidebar_mascot_anim.go") }
            .firstOrNull { it.exists() }
        if (desktopAnim != null) {
            val goSrc = desktopAnim.readText(Charsets.UTF_8)
            assertTrue(
                "Desktop must embed the typing sprite sheet",
                goSrc.contains("mascot/sidebar_typing.png"),
            )
            assertTrue(
                "Desktop must skip the vertical bob for the typing motion",
                goSrc.contains("motion != client.SessionCardMascotMotionTyping"),
            )
        }
    }

    @Test
    fun `sidebar mascot animation constants phase hash frame cycling and vertical bob match desktop spec`() {
        // 1. Constants match desktop Go parity contract
        assertEquals(4, SIDEBAR_MASCOT_FRAME_COUNT)
        assertEquals(140L, SIDEBAR_WORKING_FRAME_MS)
        assertEquals(190L, SIDEBAR_NEEDS_INPUT_FRAME_MS)
        assertEquals(24.dp, SidebarMascotSize)
        assertEquals(20.dp, SidebarMascotNestedSize)
        assertEquals(9.dp, SidebarUnreadBadgeSize)
        assertEquals(8.dp, SidebarUnreadBadgeCompactSize)

        // Overlay metrics & composite width parity for standard and compact cards
        val standardMetrics = sidebarMascotOverlayMetrics(compact = false)
        assertEquals(
            SidebarMascotOverlayMetrics(
                mascotSize = 24.dp,
                chipSize = 15.dp,
                logoSize = 10.dp,
                firstLeft = 15.dp,
                topOffset = 9.dp,
                stride = 9.dp,
            ),
            standardMetrics,
        )
        val compactMetrics = sidebarMascotOverlayMetrics(compact = true)
        assertEquals(
            SidebarMascotOverlayMetrics(
                mascotSize = 20.dp,
                chipSize = 13.dp,
                logoSize = 8.5.dp,
                firstLeft = 12.dp,
                topOffset = 7.dp,
                stride = 8.dp,
            ),
            compactMetrics,
        )

        listOf("standard" to standardMetrics, "compact" to compactMetrics).forEach { (label, m) ->
            assertTrue(
                "$label overlay must genuinely overlap the mascot (firstLeft=${m.firstLeft} < mascotSize=${m.mascotSize})",
                m.firstLeft < m.mascotSize,
            )
            assertTrue(
                "$label overlay must extend past mascot right edge (firstLeft+chipSize=${m.firstLeft + m.chipSize} > mascotSize=${m.mascotSize})",
                m.firstLeft + m.chipSize > m.mascotSize,
            )
            assertEquals(
                "$label overlay chip must align cleanly to mascot bottom edge",
                m.mascotSize,
                m.topOffset + m.chipSize,
            )
        }

        // Composite width across 0/1/2/3/5 harnesses (standard & compact)
        assertEquals(24.dp, sidebarMascotCompositeWidth(0, compact = false))
        assertEquals(30.dp, sidebarMascotCompositeWidth(1, compact = false))
        assertEquals(39.dp, sidebarMascotCompositeWidth(2, compact = false))
        assertEquals(48.dp, sidebarMascotCompositeWidth(3, compact = false))
        assertEquals(48.dp, sidebarMascotCompositeWidth(5, compact = false))

        assertEquals(20.dp, sidebarMascotCompositeWidth(0, compact = true))
        assertEquals(25.dp, sidebarMascotCompositeWidth(1, compact = true))
        assertEquals(33.dp, sidebarMascotCompositeWidth(2, compact = true))
        assertEquals(41.dp, sidebarMascotCompositeWidth(3, compact = true))
        assertEquals(41.dp, sidebarMascotCompositeWidth(5, compact = true))

        // Live cross-check against desktop sidebar_mascot_anim.go when present in repo
        val desktopAnim = generateSequence(File(".").absoluteFile) { it.parentFile }
            .map { File(it, "apps/desktop/internal/gui/sidebar_mascot_anim.go") }
            .firstOrNull { it.exists() }
        if (desktopAnim != null) {
            val goSrc = desktopAnim.readText(Charsets.UTF_8)
            val frameCountMatch = Regex("""sidebarMascotFrameCount\s*(?:\w+\s*)?=\s*(\d+)""").find(goSrc)
            assertNotNull("Expected sidebarMascotFrameCount in sidebar_mascot_anim.go", frameCountMatch)
            assertEquals(
                "Desktop and mobile sidebar mascot frame count must match",
                frameCountMatch!!.groupValues[1].toInt(),
                SIDEBAR_MASCOT_FRAME_COUNT,
            )

            val workingMsMatch = Regex("""sidebarWorkingFrameDuration\s*(?:\w+\s*)?=\s*(\d+)""").find(goSrc)
            assertNotNull("Expected sidebarWorkingFrameDuration in sidebar_mascot_anim.go", workingMsMatch)
            assertEquals(
                "Desktop and mobile sidebar working frame ms must match",
                workingMsMatch!!.groupValues[1].toLong(),
                SIDEBAR_WORKING_FRAME_MS,
            )

            val needsInputMsMatch = Regex("""sidebarNeedsInputFrameDuration\s*(?:\w+\s*)?=\s*(\d+)""").find(goSrc)
            assertNotNull("Expected sidebarNeedsInputFrameDuration in sidebar_mascot_anim.go", needsInputMsMatch)
            assertEquals(
                "Desktop and mobile sidebar needs-input frame ms must match",
                needsInputMsMatch!!.groupValues[1].toLong(),
                SIDEBAR_NEEDS_INPUT_FRAME_MS,
            )

            val badgeSizeMatch = Regex("""sidebarUnreadBadgeSize\s*(?:\w+\s*)?=\s*(\d+(?:\.\d+)?)""").find(goSrc)
            assertNotNull("Expected sidebarUnreadBadgeSize in sidebar_mascot_anim.go", badgeSizeMatch)
            assertEquals(
                "Desktop and mobile sidebar unread badge size must match",
                badgeSizeMatch!!.groupValues[1].toFloat(),
                SidebarUnreadBadgeSize.value,
                1e-4f,
            )

            val badgeCompactMatch = Regex("""sidebarUnreadBadgeCompactSize\s*(?:\w+\s*)?=\s*(\d+(?:\.\d+)?)""").find(goSrc)
            assertNotNull("Expected sidebarUnreadBadgeCompactSize in sidebar_mascot_anim.go", badgeCompactMatch)
            assertEquals(
                "Desktop and mobile sidebar compact unread badge size must match",
                badgeCompactMatch!!.groupValues[1].toFloat(),
                SidebarUnreadBadgeCompactSize.value,
                1e-4f,
            )
        }

        // 2. Deterministic FNV-1a 32-bit phase offset over UTF-8 bytes
        assertEquals(0, sidebarMascotPhaseOffset(""))
        assertEquals(0, sidebarMascotPhaseOffset("   \t\n "))

        fun referenceFnv1aMod4(input: String): Int {
            var h = 0x811c9dc5u
            for (b in input.toByteArray(Charsets.UTF_8)) {
                h = h xor (b.toInt() and 0xFF).toUInt()
                h *= 0x01000193u
            }
            return (h % 4u).toInt()
        }

        val sampleIds = listOf("s-1", "s-2", "s-3", "s-work", "s-appr", "session-alpha", "session-beta", "会话-42")
        sampleIds.forEach { sid ->
            val phase = sidebarMascotPhaseOffset(sid)
            assertTrue("Phase offset for '$sid' must be in 0..3, got $phase", phase in 0 until SIDEBAR_MASCOT_FRAME_COUNT)
            assertEquals("FNV-1a 32-bit mismatch for '$sid'", referenceFnv1aMod4(sid), phase)
            assertEquals("Phase offset must be deterministic for '$sid'", phase, sidebarMascotPhaseOffset(sid))
        }
        val observedPhases = (0 until 32).map { sidebarMascotPhaseOffset("session-$it") }.toSet()
        assertEquals("Diverse session IDs must span all 4 phase slots", setOf(0, 1, 2, 3), observedPhases)

        // 3. Reduced motion & non-animated states lock frame to 0 and bob to 0f
        for (dot in SessionCardStatusDot.entries) {
            for (ms in listOf(-50L, 0L, 70L, 140L, 190L, 380L, 560L, 760L, 12345L)) {
                assertEquals(
                    "reducedMotion must lock frame to 0 for $dot @ ${ms}ms",
                    0,
                    sidebarMascotFrameIndex(dot, "s-work", ms, reducedMotion = true),
                )
                assertEquals(
                    "reducedMotion must lock vertical bob to 0f for $dot @ ${ms}ms",
                    0f,
                    sidebarMascotVerticalBobDp(dot, "s-work", ms, reducedMotion = true),
                    1e-6f,
                )
            }
        }
        for (nonAnimated in listOf(SessionCardStatusDot.NONE, SessionCardStatusDot.COMPLETED_UNREAD)) {
            assertEquals(0, sidebarMascotFrameIndex(nonAnimated, "s-work", 350L, reducedMotion = false))
            assertEquals(0f, sidebarMascotVerticalBobDp(nonAnimated, "s-work", 350L, reducedMotion = false), 1e-6f)
        }

        // 4. Exact 140ms (WORKING) and 190ms (NEEDS_INPUT) frame cycling + session phase shift
        val workingExpectedSteps = listOf(
            -100L to 0,
            0L to 0,
            139L to 0,
            140L to 1,
            279L to 1,
            280L to 2,
            419L to 2,
            420L to 3,
            559L to 3,
            560L to 0,
            700L to 1,
        )
        workingExpectedSteps.forEach { (ms, step) ->
            assertEquals(
                "WORKING blank-session frame @ ${ms}ms",
                step,
                sidebarMascotFrameIndex(SessionCardStatusDot.WORKING, "", ms, reducedMotion = false),
            )
            val sid = "s-work"
            val phase = sidebarMascotPhaseOffset(sid)
            assertEquals(
                "WORKING phased frame @ ${ms}ms",
                (step + phase) % SIDEBAR_MASCOT_FRAME_COUNT,
                sidebarMascotFrameIndex(SessionCardStatusDot.WORKING, sid, ms, reducedMotion = false),
            )
        }

        val needsInputExpectedSteps = listOf(
            -50L to 0,
            0L to 0,
            189L to 0,
            190L to 1,
            379L to 1,
            380L to 2,
            569L to 2,
            570L to 3,
            759L to 3,
            760L to 0,
            950L to 1,
        )
        needsInputExpectedSteps.forEach { (ms, step) ->
            assertEquals(
                "NEEDS_INPUT blank-session frame @ ${ms}ms",
                step,
                sidebarMascotFrameIndex(SessionCardStatusDot.NEEDS_INPUT, "", ms, reducedMotion = false),
            )
            val sid = "s-appr"
            val phase = sidebarMascotPhaseOffset(sid)
            assertEquals(
                "NEEDS_INPUT phased frame @ ${ms}ms",
                (step + phase) % SIDEBAR_MASCOT_FRAME_COUNT,
                sidebarMascotFrameIndex(SessionCardStatusDot.NEEDS_INPUT, sid, ms, reducedMotion = false),
            )
        }

        // 5. Vertical bob wave amplitudes, continuity at loop boundary, and phase shift
        assertEquals(0f, sidebarMascotVerticalBobDp(SessionCardStatusDot.WORKING, "", 0L, false), 1e-5f)
        assertEquals(0.55f, sidebarMascotVerticalBobDp(SessionCardStatusDot.WORKING, "", 70L, false), 1e-5f)
        assertEquals(-0.55f, sidebarMascotVerticalBobDp(SessionCardStatusDot.WORKING, "", 210L, false), 1e-5f)
        assertEquals(0f, sidebarMascotVerticalBobDp(SessionCardStatusDot.WORKING, "", 560L, false), 1e-5f)

        assertEquals(0f, sidebarMascotVerticalBobDp(SessionCardStatusDot.NEEDS_INPUT, "", 0L, false), 1e-5f)
        assertEquals(0.75f, sidebarMascotVerticalBobDp(SessionCardStatusDot.NEEDS_INPUT, "", 190L, false), 1e-5f)
        assertEquals(-0.75f, sidebarMascotVerticalBobDp(SessionCardStatusDot.NEEDS_INPUT, "", 570L, false), 1e-5f)
        assertEquals(0f, sidebarMascotVerticalBobDp(SessionCardStatusDot.NEEDS_INPUT, "", 760L, false), 1e-5f)

        val phasedId = "s-work"
        val phasedOffset = sidebarMascotPhaseOffset(phasedId)
        val wantWorkingBob = (0.55 * sin((0.12 / 0.28) * 2.0 * PI + phasedOffset * PI / 2.0)).toFloat()
        assertEquals(
            wantWorkingBob,
            sidebarMascotVerticalBobDp(SessionCardStatusDot.WORKING, phasedId, 120L, false),
            1e-5f,
        )
        val wantNeedsBob = (0.75 * sin((0.25 / 0.76) * 2.0 * PI + phasedOffset * PI / 2.0)).toFloat()
        assertEquals(
            wantNeedsBob,
            sidebarMascotVerticalBobDp(SessionCardStatusDot.NEEDS_INPUT, phasedId, 250L, false),
            1e-5f,
        )
    }

    @Test
    fun `session launch loading surfaces use MascotWorkingLoadingIndicator exclusively with desktop parity`() {
        // 1. Reusable MascotWorkingLoadingIndicator constants & pure helpers match Desktop 1:1
        assertEquals(1120L, MASCOT_WORKING_STAGE_BOB_PERIOD_MS)
        assertEquals(76.dp, MascotStartingStageSize)
        assertEquals(48.dp, MascotStartingStageCompactSize)
        assertEquals(20.dp, MascotStartingInlineSize)
        assertEquals(18.dp, MascotStartingChipSize)
        assertEquals(22.dp, MascotStartingButtonSize)
        assertEquals(0, mascotWorkingLoaderFrameIndex(280L, reducedMotion = true))
        assertEquals(2, mascotWorkingLoaderFrameIndex(280L, reducedMotion = false))
        assertEquals(0f, mascotWorkingLoaderVerticalBobDp(76f, 280L, reducedMotion = true), 1e-5f)
        assertEquals((76.0 * 0.028).toFloat(), mascotWorkingLoaderVerticalBobDp(76f, 280L, reducedMotion = false), 1e-4f)
        assertEquals(0.55f, mascotWorkingLoaderVerticalBobDp(22f, 70L, reducedMotion = false), 1e-4f)

        val mascotIndicatorSrc = locateRepoPath(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/components/SidebarMascotIndicator.kt",
        ).readText(Charsets.UTF_8)
        val loaderFnStart = mascotIndicatorSrc.indexOf("fun MascotWorkingLoadingIndicator(")
        assertTrue("Expected MascotWorkingLoadingIndicator in SidebarMascotIndicator.kt", loaderFnStart >= 0)
        val loaderFnBody = mascotIndicatorSrc.substring(loaderFnStart)
        assertTrue(
            "MascotWorkingLoadingIndicator must reuse Res.drawable.mascot_sidebar_working",
            loaderFnBody.contains("Res.drawable.mascot_sidebar_working"),
        )
        assertTrue(
            "MascotWorkingLoadingIndicator must honor sidebarMascotSpriteAnimationEnabled",
            loaderFnBody.contains("sidebarMascotSpriteAnimationEnabled(reducedMotion, animationsActive)"),
        )
        assertTrue(
            "MascotWorkingLoadingIndicator must only attach contentDescription semantics when non-null",
            loaderFnBody.contains("if (contentDescription != null)"),
        )

        val timelineSrc = locateRepoPath(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/ThreadTimelineScreen.kt",
        ).readText(Charsets.UTF_8)

        // 2. DraftWorkspaceContent promptless starting stage uses borderless mascot stage and removes LinearProgressIndicator
        assertFalse(
            "ThreadTimelineScreen.kt must remove unused LinearProgressIndicator",
            timelineSrc.contains("LinearProgressIndicator"),
        )
        val draftStart = timelineSrc.indexOf("private fun DraftWorkspaceContent(")
        val draftScrimEnd = timelineSrc.indexOf("SkeinBottomGradientScrim(", draftStart)
        assertTrue("Expected DraftWorkspaceContent body", draftStart in 0 until draftScrimEnd)
        val draftBody = timelineSrc.substring(draftStart, draftScrimEnd)
        assertTrue(
            "DraftWorkspaceContent must render MascotWorkingLoadingIndicator when submitting",
            draftBody.contains("MascotWorkingLoadingIndicator(") &&
                draftBody.contains("MascotStartingStageSize") &&
                draftBody.contains("MascotStartingStageCompactSize") &&
                draftBody.contains("MASCOT_COMPACT_WINDOW_HEIGHT_DP") &&
                draftBody.contains("MASCOT_EMPTY_MIN_HEIGHT_DP"),
        )

        // 3. DraftCreatingWorktreePill uses MascotWorkingLoadingIndicator(MascotStartingChipSize) without CircularProgressIndicator
        val pillStart = timelineSrc.indexOf("private fun DraftCreatingWorktreePill(")
        val pillEnd = timelineSrc.indexOf("private fun ExplicitFourVerbComposer(", pillStart)
        assertTrue("Expected DraftCreatingWorktreePill body", pillStart in 0 until pillEnd)
        val pillBody = timelineSrc.substring(pillStart, pillEnd)
        assertTrue(
            "DraftCreatingWorktreePill must use MascotWorkingLoadingIndicator at MascotStartingChipSize",
            pillBody.contains("MascotWorkingLoadingIndicator(") && pillBody.contains("MascotStartingChipSize"),
        )
        assertFalse(
            "DraftCreatingWorktreePill must not use CircularProgressIndicator",
            pillBody.contains("CircularProgressIndicator"),
        )

        // 4. ExplicitFourVerbComposer: no composer-inline starting hint banner, mascot button for STARTING, starting worktree flag wired
        val composerStart = timelineSrc.indexOf("private fun ExplicitFourVerbComposer(")
        val composerEnd = timelineSrc.indexOf("private fun SkeinContextChip(", composerStart)
        assertTrue("Expected ExplicitFourVerbComposer body", composerStart in 0 until composerEnd)
        val composerBody = timelineSrc.substring(composerStart, composerEnd)
        assertTrue(
            "ExplicitFourVerbComposer must suppress auto-steer hint banner during draft submission",
            composerBody.contains("visible = presentation.showAutoSteerHint && hasPayload && !isSubmittingDraft"),
        )
        assertFalse(
            "ExplicitFourVerbComposer must not show draft_starting_session inside the composer hint banner",
            composerBody.contains("visible = (presentation.showAutoSteerHint && hasPayload) || isSubmittingDraft"),
        )
        assertTrue(
            "ExplicitFourVerbComposer must pass isStartingSessionWorktree to ComposerTopMetaRow",
            composerBody.contains("isStartingSessionWorktree = isDraftMode && isSubmittingDraft && isCreatingWorktree"),
        )
        assertTrue(
            "ExplicitFourVerbComposer STARTING button must use neutral secondaryBtnBg + hairlineBorder + full opacity",
            composerBody.contains("ComposerButtonVisual.STARTING -> tokens.secondaryBtnBg") &&
                composerBody.contains("actionEnabled || buttonVisual == ComposerButtonVisual.STARTING") &&
                composerBody.contains("Modifier.border(0.5.dp, tokens.hairlineBorder, CircleShape)"),
        )
        val actionBtnSwitchStart = composerBody.indexOf("label = \"composer-action-btn\"")
        assertTrue("Expected composer-action-btn AnimatedContent", actionBtnSwitchStart >= 0)
        val actionBtnSwitchBody = composerBody.substring(actionBtnSwitchStart)
        assertTrue(
            "ComposerButtonVisual.STARTING must render MascotWorkingLoadingIndicator at MascotStartingButtonSize",
            actionBtnSwitchBody.contains("MascotWorkingLoadingIndicator(") &&
                actionBtnSwitchBody.contains("MascotStartingButtonSize"),
        )
        assertFalse(
            "ComposerButtonVisual.STARTING must not use BraidedThinkingIndicator",
            actionBtnSwitchBody.contains("BraidedThinkingIndicator"),
        )

        // 5. ComposerTopMetaRow (ComposerContextBar.kt) uses MascotWorkingLoadingIndicator ONLY during session startup
        val contextBarSrc = locateRepoPath(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/components/ComposerContextBar.kt",
        ).readText(Charsets.UTF_8)
        assertTrue(
            "ComposerTopMetaRow must accept isStartingSessionWorktree defaulting to false",
            contextBarSrc.contains("isStartingSessionWorktree: Boolean = false"),
        )
        val movingIdx = contextBarSrc.indexOf("if (isMovingWorktree) {")
        assertTrue("Expected isMovingWorktree branch in ComposerContextBar.kt", movingIdx >= 0)
        val movingBranch = contextBarSrc.substring(movingIdx, (movingIdx + 650).coerceAtMost(contextBarSrc.length))
        assertTrue(
            "ComposerTopMetaRow must render MascotWorkingLoadingIndicator(16.dp) only when isStartingSessionWorktree",
            movingBranch.contains("if (isStartingSessionWorktree)") &&
                movingBranch.contains("MascotWorkingLoadingIndicator(") &&
                movingBranch.contains("size = 16.dp") &&
                movingBranch.contains("CircularProgressIndicator("),
        )

        // 6. TimelineLiveStatusBar uses MascotWorkingLoadingIndicator for STARTING and keeps BraidedThinkingIndicator for THINKING/STREAMING/WORKING
        val liveStatusSrc = locateRepoPath(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/components/TimelineLiveStatusBar.kt",
        ).readText(Charsets.UTF_8)
        assertTrue(
            "TimelineLiveStatusBar must size leading Box to MascotStartingInlineSize for STARTING",
            liveStatusSrc.contains("phase == TimelineLivePhase.STARTING") &&
                liveStatusSrc.contains("Modifier.size(MascotStartingInlineSize)"),
        )
        val startingCaseIdx = liveStatusSrc.indexOf("TimelineLivePhase.STARTING -> {")
        val thinkingCaseIdx = liveStatusSrc.indexOf("TimelineLivePhase.THINKING,", startingCaseIdx)
        assertTrue("Expected separated STARTING and THINKING cases in TimelineLiveStatusBar.kt", startingCaseIdx in 0 until thinkingCaseIdx)
        val startingCaseBody = liveStatusSrc.substring(startingCaseIdx, thinkingCaseIdx)
        assertTrue(
            "TimelineLivePhase.STARTING must render MascotWorkingLoadingIndicator at MascotStartingInlineSize",
            startingCaseBody.contains("MascotWorkingLoadingIndicator(") &&
                startingCaseBody.contains("MascotStartingInlineSize"),
        )
        assertFalse(
            "TimelineLivePhase.STARTING must not use BraidedThinkingIndicator",
            startingCaseBody.contains("BraidedThinkingIndicator"),
        )
        val thinkingTailBody = liveStatusSrc.substring(thinkingCaseIdx, (thinkingCaseIdx + 450).coerceAtMost(liveStatusSrc.length))
        assertTrue(
            "TimelineLiveStatusBar must keep BraidedThinkingIndicator for THINKING/STREAMING/WORKING",
            thinkingTailBody.contains("TimelineLivePhase.STREAMING,") &&
                thinkingTailBody.contains("TimelineLivePhase.WORKING,") &&
                thinkingTailBody.contains("BraidedThinkingIndicator("),
        )
    }
}
