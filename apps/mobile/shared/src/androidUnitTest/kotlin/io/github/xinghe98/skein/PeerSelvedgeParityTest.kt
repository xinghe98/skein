package io.github.xinghe98.skein

import androidx.compose.ui.graphics.Color
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.PeerCoupling
import io.github.xinghe98.skein.ui.components.PeerDirection
import io.github.xinghe98.skein.ui.components.PeerSelvedgeMark
import io.github.xinghe98.skein.ui.components.PeerTurnTrigger
import io.github.xinghe98.skein.ui.components.formatPeerClockTime
import io.github.xinghe98.skein.ui.components.peerHopKnots
import io.github.xinghe98.skein.ui.components.peerKindTint
import io.github.xinghe98.skein.ui.components.resolvePeerCoupling
import io.github.xinghe98.skein.ui.components.resolvePeerSelvedgeMark
import io.github.xinghe98.skein.ui.theme.WcagNonTextMinContrast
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
}
