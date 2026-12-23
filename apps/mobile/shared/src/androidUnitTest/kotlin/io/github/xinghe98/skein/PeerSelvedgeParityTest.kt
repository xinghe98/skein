package io.github.xinghe98.skein

import androidx.compose.ui.graphics.Color
import io.github.xinghe98.skein.protocol.PeerMessage
import io.github.xinghe98.skein.protocol.PeerPresence
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.PeerCoupling
import io.github.xinghe98.skein.ui.components.PeerDirection
import io.github.xinghe98.skein.ui.components.PeerSelvedgeMark
import io.github.xinghe98.skein.ui.components.PeerTurnTrigger
import io.github.xinghe98.skein.ui.components.formatPeerClockTime
import io.github.xinghe98.skein.ui.components.indexPeerRepliesByParentId
import io.github.xinghe98.skein.ui.components.isPeerDirectionBroadcast
import io.github.xinghe98.skein.ui.components.isPeerDirectionOutgoing
import io.github.xinghe98.skein.ui.components.peerHopKnots
import io.github.xinghe98.skein.ui.components.peerKindTint
import io.github.xinghe98.skein.ui.components.resolvePeerCounterpart
import io.github.xinghe98.skein.ui.components.resolvePeerCoupling
import io.github.xinghe98.skein.ui.components.resolvePeerSelvedgeMark
import io.github.xinghe98.skein.ui.components.summarizePeerPreview
import io.github.xinghe98.skein.ui.theme.WcagNonTextMinContrast
import io.github.xinghe98.skein.ui.theme.contrastInk
import io.github.xinghe98.skein.ui.theme.contrastRatio
import io.github.xinghe98.skein.ui.theme.ensureContrast
import io.github.xinghe98.skein.ui.theme.mixOklab
import io.github.xinghe98.skein.ui.theme.peerRelayStitchColor
import io.github.xinghe98.skein.ui.theme.skeinColorsFor
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class PeerSelvedgeParityTest {

    @Test
    fun `resolvePeerSelvedgeMark matches Go TestResolvePeerSelvedgeMark golden truth table`() {
        data class Case(
            val name: String,
            val dir: PeerDirection,
            val kind: String,
            val steered: Boolean,
            val want: PeerSelvedgeMark,
        )

        val cases = listOf(
            Case("incoming info", PeerDirection.INCOMING, ProtocolConstants.PEER_MSG_INFO, false, PeerSelvedgeMark.ARRIVE),
            Case("incoming question", PeerDirection.INCOMING, ProtocolConstants.PEER_MSG_QUESTION, false, PeerSelvedgeMark.ARRIVE),
            Case("incoming alert non-steered", PeerDirection.INCOMING, ProtocolConstants.PEER_MSG_ALERT, false, PeerSelvedgeMark.ARRIVE),
            Case("incoming alert steered snag", PeerDirection.INCOMING, ProtocolConstants.PEER_MSG_ALERT, true, PeerSelvedgeMark.SNAG),
            Case("outgoing alert steered snag", PeerDirection.OUTGOING, ProtocolConstants.PEER_MSG_ALERT, true, PeerSelvedgeMark.SNAG),
            Case("broadcast_in alert steered snag", PeerDirection.BROADCAST_IN, ProtocolConstants.PEER_MSG_ALERT, true, PeerSelvedgeMark.SNAG),
            Case("broadcast_out alert steered snag", PeerDirection.BROADCAST_OUT, ProtocolConstants.PEER_MSG_ALERT, true, PeerSelvedgeMark.SNAG),
            Case("outgoing question", PeerDirection.OUTGOING, ProtocolConstants.PEER_MSG_QUESTION, false, PeerSelvedgeMark.DEPART),
            Case("outgoing steered question", PeerDirection.OUTGOING, ProtocolConstants.PEER_MSG_QUESTION, true, PeerSelvedgeMark.DEPART),
            Case("broadcast_in info", PeerDirection.BROADCAST_IN, ProtocolConstants.PEER_MSG_INFO, false, PeerSelvedgeMark.SPAN_IN),
            Case("broadcast_out info", PeerDirection.BROADCAST_OUT, ProtocolConstants.PEER_MSG_INFO, false, PeerSelvedgeMark.SPAN_OUT),
            Case("trimmed alert steered snag", PeerDirection.INCOMING, " Alert ", true, PeerSelvedgeMark.SNAG),
        )

        cases.forEach { tc ->
            assertEquals(
                "case '${tc.name}' failed",
                tc.want,
                resolvePeerSelvedgeMark(tc.dir, tc.kind, tc.steered),
            )
        }
    }

    @Test
    fun `resolvePeerCoupling matches Go TestResolvePeerCoupling golden truth table`() {
        val trig1 = PeerTurnTrigger(messageId = "pmsg-1", fromSessionId = "sess-a", kind = ProtocolConstants.PEER_MSG_QUESTION)
        val trig2 = PeerTurnTrigger(messageId = "pmsg-2", fromSessionId = "sess-a", kind = ProtocolConstants.PEER_MSG_QUESTION)
        val trigEmpty = PeerTurnTrigger(fromSessionId = "sess-a", kind = ProtocolConstants.PEER_MSG_QUESTION)
        val trigOverlap = PeerTurnTrigger(messageId = "pmsg-1", overlapNotice = true, kind = ProtocolConstants.PEER_MSG_ALERT)

        data class Case(
            val name: String,
            val peerMsgId: String,
            val woke: Boolean,
            val nextIsAssistant: Boolean,
            val nextTrigger: PeerTurnTrigger?,
            val nextDone: Boolean,
            val want: PeerCoupling,
        )

        val cases = listOf(
            Case("not woke", "pmsg-1", false, true, trig1, false, PeerCoupling()),
            Case("next not assistant", "pmsg-1", true, false, trig1, false, PeerCoupling()),
            Case("null trigger", "pmsg-1", true, true, null, false, PeerCoupling()),
            Case("overlap trigger never couples", "pmsg-1", true, true, trigOverlap, false, PeerCoupling()),
            Case("id mismatch", "pmsg-1", true, true, trig2, false, PeerCoupling()),
            Case("exact id match live", "pmsg-1", true, true, trig1, false, PeerCoupling(coupled = true, live = true)),
            Case("exact id match settled", "pmsg-1", true, true, trig1, true, PeerCoupling(coupled = true, live = false)),
            Case("empty trigger id adjacency fallback", "pmsg-1", true, true, trigEmpty, false, PeerCoupling(coupled = true, live = true)),
            Case("empty card id adjacency fallback", "", true, true, trig1, true, PeerCoupling(coupled = true, live = false)),
            Case("whitespace padded id match live", " pmsg-1 ", true, true, trig1, false, PeerCoupling(coupled = true, live = true)),
        )

        cases.forEach { tc ->
            assertEquals(
                "case '${tc.name}' failed",
                tc.want,
                resolvePeerCoupling(
                    peerMsgId = tc.peerMsgId,
                    woke = tc.woke,
                    nextIsAssistant = tc.nextIsAssistant,
                    nextTrigger = tc.nextTrigger,
                    nextDone = tc.nextDone,
                ),
            )
        }
    }

    @Test
    fun `peerHopKnots matches Go TestPeerHopKnots golden clamping table`() {
        val cases = listOf(
            -1 to 0,
            0 to 0,
            1 to 0,
            2 to 1,
            3 to 2,
            4 to 2,
            8 to 2,
        )
        cases.forEach { (depth, want) ->
            assertEquals("peerHopKnots($depth)", want, peerHopKnots(depth))
        }
    }

    @Test
    fun `formatPeerClockTime extracts valid HH MM from ISO timestamps and ignores malformed input`() {
        assertEquals("21:04", formatPeerClockTime("2026-12-06T21:04:15Z"))
        assertEquals("09:30", formatPeerClockTime("2026-12-06 09:30:00+08:00"))
        assertEquals("00:05", formatPeerClockTime("00:05"))
        assertEquals("", formatPeerClockTime(""))
        assertEquals("", formatPeerClockTime("2026-12-06"))
        assertEquals("", formatPeerClockTime("not-a-timestamp"))
        assertEquals("", formatPeerClockTime("2026-12-06T25:99:00Z"))
    }

    @Test
    fun `peerRelayStitchColor meets SC 1_4_11 non-text contrast across all 6 themes and all peer kinds`() {
        val kinds = listOf(
            ProtocolConstants.PEER_MSG_QUESTION,
            ProtocolConstants.PEER_MSG_ANSWER,
            ProtocolConstants.PEER_MSG_ALERT,
            ProtocolConstants.PEER_MSG_HANDOFF,
            ProtocolConstants.PEER_MSG_INFO,
            ProtocolConstants.PEER_MSG_CLAIM,
        )

        SkeinThemeId.entries.forEach { themeId ->
            val colors = skeinColorsFor(themeId)
            val tokens = colors.tokens
            kinds.forEach { kind ->
                val kindFg = peerKindTint(kind, colors, tokens)
                val stitch = peerRelayStitchColor(kindFg, colors)
                val bgRatio = contrastRatio(stitch, colors.background)
                val surfRatio = contrastRatio(stitch, colors.surface)
                assertTrue(
                    "${themeId.name} $kind relay stitch on background: $bgRatio < 3.0",
                    bgRatio >= WcagNonTextMinContrast,
                )
                assertTrue(
                    "${themeId.name} $kind relay stitch on surface: $surfRatio < 3.0",
                    surfRatio >= WcagNonTextMinContrast,
                )
                // All 6 built-in themes naturally exceed 3.0:1 at alpha 0.70 without hardening.
                val expectedBase = mixOklab(kindFg, colors.textMuted, 0.35f).copy(alpha = 0.70f)
                assertEquals(
                    "${themeId.name} $kind built-in stitch should stay unhardened at resting 0.70 alpha",
                    expectedBase,
                    stitch,
                )
            }
        }
    }

    @Test
    fun `ensureContrast preserves passing colors and hardens low-alpha and custom low-contrast colors`() {
        val darkBg = Color(0xFF141417)
        val lightBg = Color(0xFFFFFFFF)

        // 1. Already-passing color returns unchanged
        val bright = Color(0xFF7FD0FF).copy(alpha = 0.70f)
        assertTrue(contrastRatio(bright, darkBg) >= 3.0)
        assertEquals(bright, ensureContrast(bright, darkBg, 3.0))

        // 2. Low-alpha color with high-contrast hue steps alpha up before mixing
        val lowAlpha = Color(0xFFB8B8C0).copy(alpha = 0.25f)
        assertTrue(contrastRatio(lowAlpha, darkBg) < 3.0)
        val raisedAlpha = ensureContrast(lowAlpha, darkBg, 3.0)
        assertTrue("Expected raised alpha contrast >= 3.0", contrastRatio(raisedAlpha, darkBg) >= 3.0)
        assertTrue("Expected alpha raised above 0.25f", raisedAlpha.alpha > 0.25f)
        assertTrue("Expected alpha step-up alone to suffice (< 1.0f)", raisedAlpha.alpha < 1.0f)

        // 3. Opaque low-contrast dark-on-dark hardens via Oklab toward contrastInk(darkBg)
        val muddyDark = Color(0xFF28282C)
        assertTrue(contrastRatio(muddyDark, darkBg) < 3.0)
        val hardenedDark = ensureContrast(muddyDark, darkBg, 3.0)
        assertEquals(1f, hardenedDark.alpha, 1e-4f)
        assertTrue("Expected hardened dark contrast >= 3.0", contrastRatio(hardenedDark, darkBg) >= 3.0)

        // 4. Opaque low-contrast light-on-light hardens via Oklab toward contrastInk(lightBg)
        val faintLight = Color(0xFFE0E0E4)
        assertTrue(contrastRatio(faintLight, lightBg) < 4.5)
        val hardenedLight = ensureContrast(faintLight, lightBg, 4.5)
        assertEquals(1f, hardenedLight.alpha, 1e-4f)
        assertTrue("Expected hardened light contrast >= 4.5", contrastRatio(hardenedLight, lightBg) >= 4.5)
    }

    @Test
    fun `summarizePeerPreview mirrors Go multi-line markdown stripping and 180 rune default`() {
        assertEquals("", summarizePeerPreview(" \n\t\r\n "))
        val body = "\n# Short title\n\n> quoted detail line\n  second   line  \n"
        assertEquals("Short title quoted detail line second line", summarizePeerPreview(body, 0))
        val longCjk = "跨端协作预览".repeat(60) // 420 chars
        val truncated = summarizePeerPreview(longCjk, 0)
        assertEquals(180, truncated.length)
        assertTrue(truncated.endsWith("…"))
        val custom = summarizePeerPreview("alpha beta gamma delta", 10)
        assertEquals(10, custom.length)
        assertTrue(custom.endsWith("…"))
    }

    @Test
    fun `indexPeerRepliesByParentId mirrors Go count latest sender direction and preview`() {
        val presences = mapOf(
            "sess-a" to PeerPresence(sessionId = "sess-a", harness = ProtocolConstants.HARNESS_OMP, branch = "feat/latest"),
        )
        val all = listOf(
            PeerMessage(
                id = "r1",
                fromSessionId = "sess-b",
                toSessionId = "sess-a",
                replyToId = "parent-1",
                body = "first reply",
                deliveredSeq = 1L,
                createdAt = "2026-12-20T10:00:00Z",
            ),
            PeerMessage(
                id = "r2",
                fromSessionId = "sess-a",
                toSessionId = "sess-b",
                replyToId = " parent-1 ",
                body = "# Latest\nsecond reply body",
                deliveredSeq = 2L,
                createdAt = "2026-12-20T10:01:00Z",
            ),
            PeerMessage(
                id = "r3",
                fromSessionId = "sess-b",
                toSessionId = "sess-a",
                replyToId = "parent-2",
                body = "only reply",
                deliveredSeq = 3L,
                createdAt = "2026-12-20T10:02:00Z",
            ),
        )
        val got = indexPeerRepliesByParentId("sess-a", all, presences)
        val p1 = got["parent-1"]!!
        assertEquals(2, p1.count)
        assertEquals("r2", p1.latestMessageId)
        assertEquals("sess-a", p1.latestSenderId)
        assertEquals("[OMP · feat/latest]", p1.latestSenderTag)
        assertEquals(PeerDirection.OUTGOING, p1.latestDirection)
        assertEquals("Latest second reply body", p1.latestPreview)
        val p2 = got["parent-2"]!!
        assertEquals(1, p2.count)
        assertEquals("r3", p2.latestMessageId)
        assertEquals(PeerDirection.INCOMING, p2.latestDirection)

        // Zero timestamps fall back to deliveredSeq, then original order.
        val seqOnly = listOf(
            PeerMessage(id = "a", replyToId = "p", body = "seq 5", deliveredSeq = 5L),
            PeerMessage(id = "b", replyToId = "p", body = "seq 8", deliveredSeq = 8L),
            PeerMessage(id = "c", replyToId = "p", body = "seq 8 later", deliveredSeq = 8L),
        )
        val pSeq = indexPeerRepliesByParentId("sess-a", seqOnly)["p"]!!
        assertEquals(3, pSeq.count)
        assertEquals("c", pSeq.latestMessageId)
        assertEquals("seq 8 later", pSeq.latestPreview)
    }

    @Test
    fun `direction helpers and outgoing counterpart prefer explicit toHarness and toBranch`() {
        assertTrue(isPeerDirectionOutgoing(PeerDirection.OUTGOING))
        assertTrue(isPeerDirectionOutgoing(PeerDirection.BROADCAST_OUT))
        assertTrue(!isPeerDirectionOutgoing(PeerDirection.INCOMING))
        assertTrue(isPeerDirectionBroadcast(PeerDirection.BROADCAST_IN))
        assertTrue(isPeerDirectionBroadcast(PeerDirection.BROADCAST_OUT))
        assertTrue(!isPeerDirectionBroadcast(PeerDirection.OUTGOING))

        val msg = PeerMessage(
            id = "pm-out",
            fromSessionId = "sess-a",
            toSessionId = "sess-b",
            toTitle = "Explicit Beta",
            toHarness = ProtocolConstants.HARNESS_OMP,
            toBranch = "feat/explicit",
            kind = ProtocolConstants.PEER_MSG_ANSWER,
        )
        val presences = mapOf(
            "sess-b" to PeerPresence(
                sessionId = "sess-b",
                title = "Presence Beta",
                harness = ProtocolConstants.HARNESS_OPENCODE,
                branch = "feat/presence",
            ),
        )
        val sessions = listOf(
            Session(
                id = "sess-b",
                title = "Session Beta",
                harness = ProtocolConstants.HARNESS_CODEX,
                sourceContext = io.github.xinghe98.skein.protocol.SessionSourceContext(branch = "feat/session"),
            ),
        )
        val cp = resolvePeerCounterpart("sess-a", msg, presences, sessions)
        assertEquals(PeerDirection.OUTGOING, cp.direction)
        assertEquals("Explicit Beta", cp.title)
        assertEquals(ProtocolConstants.HARNESS_OMP, cp.harness)
        assertEquals("feat/explicit", cp.branch)
    }

    @Test
    fun `peer card direction chrome borders and stitch meet WCAG across all 6 themes`() {
        SkeinThemeId.entries.forEach { themeId ->
            val colors = skeinColorsFor(themeId)
            val tok = colors.tokens
            val incomingBadge = contrastInk(tok.statusWorking)
            val outgoingBadge = contrastInk(colors.text)
            val thisThreadChip = contrastInk(colors.accent)
            val incomingBorder = ensureContrast(tok.statusWorking, colors.background, WcagNonTextMinContrast)
            val outgoingBorder = ensureContrast(colors.textMuted, tok.cardBg, WcagNonTextMinContrast)
            val gutterIn = ensureContrast(tok.statusWorking, colors.background, WcagNonTextMinContrast)
            val gutterOut = ensureContrast(colors.textMuted, colors.background, WcagNonTextMinContrast)
            val quoteStitch = ensureContrast(colors.textMuted, tok.trayBg, WcagNonTextMinContrast)
            val routeLine = ensureContrast(tok.statusWorking, tok.cardBg, WcagNonTextMinContrast)

            assertTrue("${themeId.name} received badge text < 4.5", contrastRatio(incomingBadge, tok.statusWorking) >= 4.5)
            assertTrue("${themeId.name} sent badge text < 4.5", contrastRatio(outgoingBadge, colors.text) >= 4.5)
            assertTrue("${themeId.name} this-thread chip < 4.5", contrastRatio(thisThreadChip, colors.accent) >= 4.5)
            assertTrue("${themeId.name} broadcast chip < 4.5", contrastRatio(colors.textMuted, tok.cardBg) >= 4.5)
            assertTrue("${themeId.name} incoming border < 3.0", contrastRatio(incomingBorder, colors.background) >= 3.0)
            assertTrue("${themeId.name} outgoing border < 3.0", contrastRatio(outgoingBorder, tok.cardBg) >= 3.0)
            assertTrue("${themeId.name} gutterIn < 3.0", contrastRatio(gutterIn, colors.background) >= 3.0)
            assertTrue("${themeId.name} gutterOut < 3.0", contrastRatio(gutterOut, colors.background) >= 3.0)
            assertTrue("${themeId.name} quote stitch < 3.0", contrastRatio(quoteStitch, tok.trayBg) >= 3.0)
            assertTrue("${themeId.name} route line < 3.0", contrastRatio(routeLine, tok.cardBg) >= 3.0)
        }
    }
}
