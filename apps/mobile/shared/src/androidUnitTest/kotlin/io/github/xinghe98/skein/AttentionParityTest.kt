package io.github.xinghe98.skein

import io.github.xinghe98.skein.audio.NotificationSoundPrefs
import io.github.xinghe98.skein.audio.SkeinSoundCue
import io.github.xinghe98.skein.audio.SkeinSoundPlayer
import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.IssuedTokenEvent
import io.github.xinghe98.skein.bridge.MobileNotificationEvent
import io.github.xinghe98.skein.bridge.MobileNotificationKind
import io.github.xinghe98.skein.bridge.MobileNotificationPrefs
import io.github.xinghe98.skein.bridge.NotificationBridge
import io.github.xinghe98.skein.bridge.SecurityAlertEvent
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.i18n.UiMessageSpec
import io.github.xinghe98.skein.platform.IsoTimeParser
import io.github.xinghe98.skein.protocol.ATTENTION_CHATTY_THRESHOLD
import io.github.xinghe98.skein.protocol.ATTENTION_CHATTY_WINDOW_MS
import io.github.xinghe98.skein.protocol.ATTENTION_ESCALATE_NUDGE_MS
import io.github.xinghe98.skein.protocol.ATTENTION_ESCALATE_RING_MS
import io.github.xinghe98.skein.protocol.ATTENTION_QUIET_WINDOW_MS
import io.github.xinghe98.skein.protocol.ATTENTION_READ_DWELL_MS
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.EscalationTier
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.evaluateEscalationTier
import io.github.xinghe98.skein.protocol.formatElapsedCompact
import io.github.xinghe98.skein.protocol.recordAttentionPing
import io.github.xinghe98.skein.protocol.shouldSuppressDoneInSight
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.security.StoredHostRecord
import io.github.xinghe98.skein.state.DetailRoute
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.SkeinToastTone
import io.github.xinghe98.skein.state.toUiActions
import io.github.xinghe98.skein.ui.screens.isComposerCollapsedPill
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class AttentionParityTest {

    private class RecordingNotificationBridge : NotificationBridge {
        val events = mutableListOf<MobileNotificationEvent>()
        override fun notify(event: MobileNotificationEvent) {
            events += event
        }
    }

    private class AttentionFakeClient(
        initialSnapshot: StateSnapshot,
        private val delegate: DemoPreviewBridgeClient = DemoPreviewBridgeClient(),
    ) : SkeinMobileClient by delegate {
        private val _state = MutableStateFlow(ClientBridgeState(snapshot = initialSnapshot))
        override val state: StateFlow<ClientBridgeState> = _state.asStateFlow()

        private val _tokens = MutableSharedFlow<IssuedTokenEvent>(extraBufferCapacity = 8)
        override val issuedTokens: Flow<IssuedTokenEvent> = _tokens.asSharedFlow()

        private val _alerts = MutableSharedFlow<SecurityAlertEvent>(extraBufferCapacity = 8)
        override val securityAlerts: Flow<SecurityAlertEvent> = _alerts.asSharedFlow()

        var failSetSessionState: Throwable? = null
        val setSessionStateCalls = mutableListOf<Triple<String, Boolean?, Boolean?>>()

        fun mutateSnapshot(transform: (StateSnapshot) -> StateSnapshot) {
            _state.update { cur -> cur.copy(snapshot = transform(cur.snapshot)) }
        }

        override suspend fun restoreHosts(records: List<StoredHostRecord>) = Unit

        override suspend fun setSessionState(
            hostId: String,
            sessionId: String,
            unread: Boolean?,
            muted: Boolean?,
            pinned: Boolean?,
        ): Result<Session> {
            setSessionStateCalls += Triple(sessionId, unread, muted)
            failSetSessionState?.let { return Result.failure(it) }
            var updatedSession: Session? = null
            mutateSnapshot { snap ->
                val cur = snap.sessions[sessionId] ?: return@mutateSnapshot snap
                val next = cur.copy(
                    unread = unread ?: cur.unread,
                    muted = muted ?: cur.muted,
                    pinned = pinned ?: cur.pinned,
                )
                updatedSession = next
                snap.copy(sessions = snap.sessions + (sessionId to next))
            }
            return updatedSession?.let { Result.success(it) }
                ?: Result.failure(IllegalArgumentException("missing session $sessionId"))
        }
    }

    private fun baseHost(): HostState = HostState(
        host = HostInfo(id = "host-1", name = "devbox", connected = true),
        phase = ProtocolConstants.PHASE_LIVE,
    )

    private fun baseProject(): Project = Project(
        id = "proj-1",
        hostId = "host-1",
        name = "skein",
        rootPath = "/srv/skein",
    )

    @Test
    fun `attention policy constants, escalation tiers, done-in-sight, chatty pings, and elapsed formatting mirror Go Layer 1`() {
        assertEquals(1_000L, ATTENTION_QUIET_WINDOW_MS)
        assertEquals(1_000L, ATTENTION_READ_DWELL_MS)
        assertEquals(30_000L, ATTENTION_ESCALATE_RING_MS)
        assertEquals(120_000L, ATTENTION_ESCALATE_NUDGE_MS)
        assertEquals(300_000L, ATTENTION_CHATTY_WINDOW_MS)
        assertEquals(3, ATTENTION_CHATTY_THRESHOLD)

        // Escalation tiers
        assertEquals(EscalationTier.NONE, evaluateEscalationTier(-500L))
        assertEquals(EscalationTier.NONE, evaluateEscalationTier(0L))
        assertEquals(EscalationTier.NONE, evaluateEscalationTier(29_999L))
        assertEquals(EscalationTier.RING, evaluateEscalationTier(30_000L))
        assertEquals(EscalationTier.RING, evaluateEscalationTier(119_999L))
        assertEquals(EscalationTier.NUDGE, evaluateEscalationTier(120_000L))

        // Done-in-sight suppression truth table
        assertTrue(shouldSuppressDoneInSight(viewingThread = true, appFocused = true, doneInSightQuiet = true))
        assertFalse(shouldSuppressDoneInSight(viewingThread = false, appFocused = true, doneInSightQuiet = true))
        assertFalse(shouldSuppressDoneInSight(viewingThread = true, appFocused = false, doneInSightQuiet = true))
        assertFalse(shouldSuppressDoneInSight(viewingThread = true, appFocused = true, doneInSightQuiet = false))

        // Chatty ping sliding 5m window
        val (h1, c1) = recordAttentionPing(emptyList(), 10_000L)
        assertEquals(1, h1.size)
        assertFalse(c1)

        val (h2, c2) = recordAttentionPing(h1, 20_000L)
        assertEquals(2, h2.size)
        assertFalse(c2)

        val (h3, c3) = recordAttentionPing(h2, 30_000L)
        assertEquals(3, h3.size)
        assertTrue(c3)

        // Old pings outside 5-minute window drop cleanly
        val (h4, c4) = recordAttentionPing(h3, 10_000L + ATTENTION_CHATTY_WINDOW_MS + 1L)
        assertEquals(3, h4.size) // 20s, 30s, and new ping remain
        assertTrue(c4)

        val (h5, c5) = recordAttentionPing(h4, 30_000L + ATTENTION_CHATTY_WINDOW_MS + 5_000L)
        assertEquals(2, h5.size) // 20s and 30s expired
        assertFalse(c5)

        // Compact active elapsed formatting (strictly no "ago" / "前")
        assertEquals("<1m", formatElapsedCompact(0L, SkeinStringCatalog, "en-US"))
        assertEquals("45s", formatElapsedCompact(45_000L, SkeinStringCatalog, "en-US"))
        assertEquals("4m", formatElapsedCompact(4 * 60_000L, SkeinStringCatalog, "en-US"))
        assertEquals("2h", formatElapsedCompact(2 * 3_600_000L, SkeinStringCatalog, "en-US"))
        assertEquals("1d", formatElapsedCompact(86_400_000L, SkeinStringCatalog, "en-US"))

        listOf(0L, 45_000L, 4 * 60_000L, 2 * 3_600_000L, 86_400_000L).forEach { ms ->
            val en = formatElapsedCompact(ms, SkeinStringCatalog, "en-US")
            val zh = formatElapsedCompact(ms, SkeinStringCatalog, "zh-CN")
            assertFalse("Active elapsed must not include 'ago': $en", en.contains("ago", ignoreCase = true))
            assertFalse("Active elapsed must not include '前': $zh", zh.contains("前"))
        }
    }

    @Test
    fun `setSessionUnread and setSessionMuted apply optimistically and roll back with toast on RPC failure`() =
        runTest(UnconfinedTestDispatcher()) {
            val sess = Session(
                id = "sess-opt",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Optimistic",
                status = ProtocolConstants.SESSION_IDLE,
                unread = false,
                muted = false,
            )
            val client = AttentionFakeClient(
                StateSnapshot(
                    hosts = listOf(baseHost()),
                    projects = listOf(baseProject()),
                    sessions = mapOf(sess.id to sess),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
            )

            // 1. Failing setSessionUnread rolls back to original false and shows danger toast
            client.failSetSessionState = IllegalStateException("ERR_NETWORK")
            vm.setSessionUnread(sess.id, true)
            assertFalse(vm.uiState.value.sessions.first { it.id == sess.id }.unread)
            assertTrue(vm.uiState.value.toasts.any { it.tone == SkeinToastTone.DANGER })

            // 2. Failing setSessionMuted rolls back to original false
            vm.setSessionMuted(sess.id, true)
            assertFalse(vm.uiState.value.sessions.first { it.id == sess.id }.muted)

            // 3. Succeeding calls persist cleanly
            client.failSetSessionState = null
            vm.setSessionUnread(sess.id, true)
            assertTrue(vm.uiState.value.sessions.first { it.id == sess.id }.unread)
            vm.setSessionMuted(sess.id, true)
            assertTrue(vm.uiState.value.sessions.first { it.id == sess.id }.muted)

            vm.close()
        }

    @Test
    fun `1s dwell read-clear cancels on early exit or background and resumes on setAppInForeground(true)`() =
        runTest(StandardTestDispatcher()) {
            val sessA = Session(
                id = "sess-a",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Unread A",
                status = ProtocolConstants.SESSION_IDLE,
                unread = true,
            )
            val sessB = Session(
                id = "sess-b",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Unread B",
                status = ProtocolConstants.SESSION_IDLE,
                unread = true,
            )
            val client = AttentionFakeClient(
                StateSnapshot(
                    hosts = listOf(baseHost()),
                    projects = listOf(baseProject()),
                    sessions = linkedMapOf(sessA.id to sessA, sessB.id to sessB),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(),
                liveClientFactory = { client },
                scope = this,
                unreadDwellMs = ATTENTION_READ_DWELL_MS,
            )
            runCurrent()

            // 1. Open sessA, wait 500ms -> still unread; close detail before 1s -> cancelled, stays unread!
            vm.openThread(sessA.id)
            runCurrent()
            advanceTimeBy(500L)
            runCurrent()
            assertTrue(vm.uiState.value.sessions.first { it.id == sessA.id }.unread)
            assertTrue(client.setSessionStateCalls.isEmpty())

            vm.closeDetail()
            advanceTimeBy(1_500L)
            runCurrent()
            assertTrue(vm.uiState.value.sessions.first { it.id == sessA.id }.unread)
            assertTrue(client.setSessionStateCalls.isEmpty())

            // 2. Open sessA, background app at 500ms -> cancelled, stays unread while backgrounded!
            vm.openThread(sessA.id)
            runCurrent()
            advanceTimeBy(500L)
            runCurrent()
            vm.setAppInForeground(false)
            advanceTimeBy(2_000L)
            runCurrent()
            assertTrue(vm.uiState.value.sessions.first { it.id == sessA.id }.unread)
            assertTrue(client.setSessionStateCalls.isEmpty())

            // 3. Return to foreground while still viewing sessA -> fresh 1s dwell clears unread!
            vm.setAppInForeground(true)
            runCurrent()
            advanceTimeBy(900L)
            runCurrent()
            assertTrue(vm.uiState.value.sessions.first { it.id == sessA.id }.unread)

            advanceTimeBy(150L)
            runCurrent()
            assertFalse(vm.uiState.value.sessions.first { it.id == sessA.id }.unread)
            assertEquals(listOf(Triple(sessA.id, false, null)), client.setSessionStateCalls)

            // 4. Open sessB in foreground and dwell full 1s -> clears unread
            vm.openThread(sessB.id)
            runCurrent()
            advanceTimeBy(1_000L)
            runCurrent()
            assertFalse(vm.uiState.value.sessions.first { it.id == sessB.id }.unread)

            vm.close()
        }

    @Test
    fun `done-in-sight quiet feedback suppresses sound chime and OS notification only when viewing active thread in foreground`() =
        runTest(UnconfinedTestDispatcher()) {
            val sess = Session(
                id = "sess-quiet",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Quiet Thread",
                status = ProtocolConstants.SESSION_RUNNING,
                unread = false,
            )
            val client = AttentionFakeClient(
                StateSnapshot(
                    hosts = listOf(baseHost()),
                    projects = listOf(baseProject()),
                    sessions = mapOf(sess.id to sess),
                ),
            )
            val soundPlayer = SkeinSoundPlayer(
                initialPrefs = NotificationSoundPrefs(enabled = true, onDone = true),
                headlessMode = true,
            )
            val notifBridge = RecordingNotificationBridge()
            val prefs = InMemoryAppPreferences(
                doneInSightQuiet = true,
                notificationPrefs = MobileNotificationPrefs(
                    enabled = true,
                    onDone = true,
                    onlyWhenBackground = false,
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = prefs,
                liveClientFactory = { client },
                soundPlayer = soundPlayer,
                notificationBridge = notifBridge,
                scope = this,
                unreadDwellMs = 0L,
            )

            // 1. Viewing thread in foreground with doneInSightQuiet=true -> DONE cue and notification suppressed!
            vm.openThread(sess.id)
            vm.setAppInForeground(true)
            soundPlayer.clearRecentCues()
            notifBridge.events.clear()

            client.mutateSnapshot { snap ->
                snap.copy(
                    sessions = snap.sessions + (
                        sess.id to sess.copy(status = ProtocolConstants.SESSION_IDLE, unread = true)
                        ),
                )
            }
            assertTrue("Expected DONE chime suppressed in sight", soundPlayer.recentCues().isEmpty())
            assertTrue("Expected DONE notification suppressed in sight", notifBridge.events.none { it.kind == MobileNotificationKind.DONE })

            // 2. Disable doneInSightQuiet -> next completion in foreground plays DONE chime
            //    (while OS banner stays suppressed for the actively viewed thread)
            vm.setDoneInSightQuiet(false)
            assertFalse(prefs.isDoneInSightQuiet())
            client.mutateSnapshot { snap ->
                snap.copy(sessions = snap.sessions + (sess.id to sess.copy(status = ProtocolConstants.SESSION_RUNNING)))
            }
            soundPlayer.clearRecentCues()
            notifBridge.events.clear()
            client.mutateSnapshot { snap ->
                snap.copy(
                    sessions = snap.sessions + (
                        sess.id to sess.copy(status = ProtocolConstants.SESSION_IDLE, unread = true)
                        ),
                )
            }
            assertTrue(SkeinSoundCue.DONE in soundPlayer.recentCues())
            assertTrue(notifBridge.events.none { it.kind == MobileNotificationKind.DONE })

            // 3. Re-enable doneInSightQuiet and background app -> DONE chime & OS notification BOTH fire
            vm.setDoneInSightQuiet(true)
            vm.setAppInForeground(false)
            client.mutateSnapshot { snap ->
                snap.copy(sessions = snap.sessions + (sess.id to sess.copy(status = ProtocolConstants.SESSION_RUNNING)))
            }
            soundPlayer.clearRecentCues()
            notifBridge.events.clear()
            client.mutateSnapshot { snap ->
                snap.copy(
                    sessions = snap.sessions + (
                        sess.id to sess.copy(status = ProtocolConstants.SESSION_IDLE, unread = true)
                        ),
                )
            }
            assertTrue(SkeinSoundCue.DONE in soundPlayer.recentCues())
            assertTrue(notifBridge.events.any { it.kind == MobileNotificationKind.DONE })

            vm.close()
        }

    @Test
    fun `cross-session Peek queue, defer, open session, and auto-summon with 1s typing quiet guard`() =
        runTest(StandardTestDispatcher()) {
            var nowMs = 1_700_000_000_000L
            val sessCur = Session(
                id = "sess-cur",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Current Thread",
                status = ProtocolConstants.SESSION_IDLE,
            )
            val sessOther1 = Session(
                id = "sess-other-1",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Other 1",
                status = ProtocolConstants.SESSION_WAITING_APPROVAL,
            )
            val sessOther2 = Session(
                id = "sess-other-2",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Other 2",
                status = ProtocolConstants.SESSION_WAITING_APPROVAL,
            )
            val apCur = ApprovalRequest(
                approvalId = "ap-cur",
                sessionId = sessCur.id,
                createdAt = IsoTimeParser.formatEpochMillis(nowMs),
            )
            val ap1 = ApprovalRequest(
                approvalId = "ap-1",
                sessionId = sessOther1.id,
                createdAt = IsoTimeParser.formatEpochMillis(nowMs),
            )
            val ap2 = ApprovalRequest(
                approvalId = "ap-2",
                sessionId = sessOther2.id,
                createdAt = IsoTimeParser.formatEpochMillis(nowMs + 1_000L),
            )
            val client = AttentionFakeClient(
                StateSnapshot(
                    hosts = listOf(baseHost()),
                    projects = listOf(baseProject()),
                    sessions = linkedMapOf(
                        sessCur.id to sessCur,
                        sessOther1.id to sessOther1,
                        sessOther2.id to sessOther2,
                    ),
                    approvals = mapOf(
                        sessCur.id to listOf(apCur),
                        sessOther1.id to listOf(ap1),
                    ),
                ),
            )
            val prefs = InMemoryAppPreferences(autoSummonPeek = false)
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = prefs,
                liveClientFactory = { client },
                nowMsProvider = { nowMs },
                scope = this,
                unreadDwellMs = 0L,
            )
            val actions = vm.toUiActions()
            runCurrent()

            actions.onOpenThread(sessCur.id)
            runCurrent()

            // otherSessionPendingApprovals excludes sessCur's own approval
            assertEquals(listOf("ap-1"), vm.uiState.value.otherSessionPendingApprovals.map { it.approvalId })
            // peekApprovalQueue prioritizes other sessions first, then current session
            assertEquals(listOf("ap-1", "ap-cur"), vm.uiState.value.peekApprovalQueue.map { it.approvalId })
            assertFalse(vm.uiState.value.peekSheetOpen)

            // Open Peek sheet, step next/prev, defer ap-1, then open session
            actions.onOpenApprovalPeek()
            assertTrue(vm.uiState.value.peekSheetOpen)
            assertEquals(0, vm.uiState.value.peekIndex)
            actions.onNextPeekApproval()
            assertEquals(1, vm.uiState.value.peekIndex)
            actions.onPrevPeekApproval()
            assertEquals(0, vm.uiState.value.peekIndex)

            actions.onDeferCurrentPeekApproval()
            assertTrue("ap-1" in vm.uiState.value.deferredApprovalIds)
            assertEquals(listOf("ap-cur"), vm.uiState.value.peekApprovalQueue.map { it.approvalId })
            actions.onCloseApprovalPeek()
            assertFalse(vm.uiState.value.peekSheetOpen)

            // Enable autoSummonPeek, record active typing, then inject ap2 -> waits 1s quiet window!
            actions.onSetAutoSummonPeek(true)
            assertTrue(prefs.isAutoSummonPeek())
            actions.onRecordComposerTyping()

            client.mutateSnapshot { snap ->
                snap.copy(approvals = snap.approvals + (sessOther2.id to listOf(ap2)))
            }
            runCurrent()
            // Still within 1s typing quiet guard -> not yet summoned
            assertFalse(vm.uiState.value.peekSheetOpen)

            nowMs += ATTENTION_QUIET_WINDOW_MS
            advanceTimeBy(ATTENTION_QUIET_WINDOW_MS)
            runCurrent()
            assertTrue(vm.uiState.value.peekSheetOpen)

            // Open peeked session jumps to sessOther2 and closes Peek sheet
            actions.onOpenPeekedSession()
            assertFalse(vm.uiState.value.peekSheetOpen)
            assertEquals(DetailRoute.ThreadTimeline(sessOther2.id), vm.uiState.value.detailRoute)

            vm.close()
        }

    @Test
    fun `waiting escalation tiers at 30s and 120s plus chatty-session mute offer after 3 pings`() =
        runTest(StandardTestDispatcher()) {
            var nowMs = 1_700_000_000_000L
            val sessChatty = Session(
                id = "sess-chatty",
                hostId = "host-1",
                projectId = "proj-1",
                title = "Chatty Worker",
                status = ProtocolConstants.SESSION_RUNNING,
                muted = false,
            )
            val ap = ApprovalRequest(
                approvalId = "ap-wait",
                sessionId = sessChatty.id,
                createdAt = IsoTimeParser.formatEpochMillis(nowMs),
            )
            val client = AttentionFakeClient(
                StateSnapshot(
                    hosts = listOf(baseHost()),
                    projects = listOf(baseProject()),
                    sessions = mapOf(sessChatty.id to sessChatty),
                ),
            )
            val vm = SkeinAppViewModel(
                tokenStore = InMemoryTokenStore(),
                preferences = InMemoryAppPreferences(
                    waitingEscalationEnabled = true,
                    chattyMuteSuggestionEnabled = true,
                ),
                liveClientFactory = { client },
                nowMsProvider = { nowMs },
                scope = this,
                unreadDwellMs = 0L,
            )
            runCurrent()

            // 1. Add pending approval -> starts at NONE, escalates to RING at 30s, NUDGE at 120s
            client.mutateSnapshot { snap ->
                snap.copy(
                    sessions = mapOf(sessChatty.id to sessChatty.copy(status = ProtocolConstants.SESSION_WAITING_APPROVAL)),
                    approvals = mapOf(sessChatty.id to listOf(ap)),
                )
            }
            runCurrent()
            assertNull(vm.uiState.value.escalatedApprovalTiers[ap.approvalId])

            nowMs += ATTENTION_ESCALATE_RING_MS
            advanceTimeBy(ATTENTION_ESCALATE_RING_MS)
            runCurrent()
            assertEquals(EscalationTier.RING, vm.uiState.value.escalatedApprovalTiers[ap.approvalId])

            nowMs += (ATTENTION_ESCALATE_NUDGE_MS - ATTENTION_ESCALATE_RING_MS)
            advanceTimeBy(ATTENTION_ESCALATE_NUDGE_MS - ATTENTION_ESCALATE_RING_MS)
            runCurrent()
            assertEquals(EscalationTier.NUDGE, vm.uiState.value.escalatedApprovalTiers[ap.approvalId])

            // 2. Trigger two more pings on the same background session -> hits threshold 3 -> chatty mute toast offered!
            nowMs += 5_000L
            client.mutateSnapshot { snap ->
                snap.copy(
                    sessions = mapOf(sessChatty.id to sessChatty.copy(status = ProtocolConstants.SESSION_RUNNING)),
                    approvals = emptyMap(),
                )
            }
            runCurrent()
            client.mutateSnapshot { snap ->
                snap.copy(
                    sessions = mapOf(sessChatty.id to sessChatty.copy(status = ProtocolConstants.SESSION_IDLE, unread = true)),
                )
            }
            runCurrent()

            nowMs += 5_000L
            client.mutateSnapshot { snap ->
                snap.copy(sessions = mapOf(sessChatty.id to sessChatty.copy(status = ProtocolConstants.SESSION_RUNNING)))
            }
            runCurrent()
            client.mutateSnapshot { snap ->
                snap.copy(
                    sessions = mapOf(sessChatty.id to sessChatty.copy(status = ProtocolConstants.SESSION_IDLE, unread = true)),
                )
            }
            runCurrent()

            val chattyToast = vm.uiState.value.toasts.firstOrNull { toast ->
                val spec = toast.title as? UiMessageSpec.StringKeySpec
                spec?.key == SkeinStr.notify_chatty_title
            }
            assertNotNull("Expected chatty mute suggestion toast after 3 pings in 5m", chattyToast)
            assertNotNull("Expected 1-tap Mute session action on chatty toast", chattyToast!!.action)

            // 1-tap mute action marks the session muted via ViewModel
            chattyToast.action!!.onClick.invoke()
            runCurrent()
            assertTrue(vm.uiState.value.sessions.first { it.id == sessChatty.id }.muted)

            vm.close()
        }

    @Test
    fun `foldable 48dp concentric pill composer predicate collapses by default and expands on intent`() {
        // Default thread open: collapsed pill (no auto-focus, no draft, no sheet)
        assertTrue(
            isComposerCollapsedPill(
                composerExpanded = false,
                inputFocused = false,
                text = "",
                hasAttachments = false,
                hasActiveSheet = false,
            ),
        )
        assertTrue(
            isComposerCollapsedPill(
                composerExpanded = false,
                inputFocused = false,
                text = "   ",
                hasAttachments = false,
                hasActiveSheet = false,
            ),
        )

        // Any active user intent or payload expands cleanly
        assertFalse(
            isComposerCollapsedPill(
                composerExpanded = true,
                inputFocused = false,
                text = "",
                hasAttachments = false,
                hasActiveSheet = false,
            ),
        )
        assertFalse(
            isComposerCollapsedPill(
                composerExpanded = false,
                inputFocused = true,
                text = "",
                hasAttachments = false,
                hasActiveSheet = false,
            ),
        )
        assertFalse(
            isComposerCollapsedPill(
                composerExpanded = false,
                inputFocused = false,
                text = "hello",
                hasAttachments = false,
                hasActiveSheet = false,
            ),
        )
        assertFalse(
            isComposerCollapsedPill(
                composerExpanded = false,
                inputFocused = false,
                text = "",
                hasAttachments = true,
                hasActiveSheet = false,
            ),
        )
        assertFalse(
            isComposerCollapsedPill(
                composerExpanded = false,
                inputFocused = false,
                text = "",
                hasAttachments = false,
                hasActiveSheet = true,
            ),
        )
        assertFalse(
            isComposerCollapsedPill(
                composerExpanded = false,
                inputFocused = false,
                text = "",
                hasAttachments = false,
                hasActiveSheet = false,
                isSubmittingDraft = true,
            ),
        )
        assertFalse(
            isComposerCollapsedPill(
                composerExpanded = false,
                inputFocused = false,
                text = "",
                hasAttachments = false,
                hasActiveSheet = false,
                hasAttachmentError = true,
            ),
        )
    }
}
