package io.github.xinghe98.skein

import io.github.xinghe98.skein.audio.CUE_BITS_PER_SAMPLE
import io.github.xinghe98.skein.audio.CUE_NUM_CHANNELS
import io.github.xinghe98.skein.audio.CUE_SAMPLE_RATE
import io.github.xinghe98.skein.audio.MAX_RECENT_CUES
import io.github.xinghe98.skein.audio.NotificationSoundPrefs
import io.github.xinghe98.skein.audio.SkeinSoundCue
import io.github.xinghe98.skein.audio.SkeinSoundPlayer
import io.github.xinghe98.skein.audio.SkeinSoundSynthesizer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.nio.ByteBuffer
import java.nio.ByteOrder
import kotlin.math.abs

class SkeinSoundTest {

    @Test
    fun `synthesizer produces click-free 22050Hz 16-bit mono PCM and valid WAV for all cues`() {
        assertEquals(22050, CUE_SAMPLE_RATE)
        assertEquals(16, CUE_BITS_PER_SAMPLE)
        assertEquals(1, CUE_NUM_CHANNELS)

        val expectedDurationRanges = mapOf(
            SkeinSoundCue.DONE to (160..210),
            SkeinSoundCue.NEEDS_INPUT to (170..220),
            SkeinSoundCue.ATTENTION to (190..240),
        )

        SkeinSoundCue.entries.forEach { cue ->
            val pcm = SkeinSoundSynthesizer.synthesizePcm(cue)
            assertTrue("Cue $cue PCM must be non-empty", pcm.isNotEmpty())

            val durationMs = (pcm.size * 1000) / CUE_SAMPLE_RATE
            val range = expectedDurationRanges.getValue(cue)
            assertTrue(
                "Cue $cue duration ${durationMs}ms outside $range",
                durationMs in range,
            )

            assertEquals("Cue $cue first sample must be 0", 0.toShort(), pcm.first())
            assertEquals("Cue $cue last sample must be 0", 0.toShort(), pcm.last())

            var peak = 0
            for (s in pcm) {
                val magnitude = abs(s.toInt())
                if (magnitude > peak) peak = magnitude
            }
            assertTrue(
                "Cue $cue peak amplitude $peak outside restrained non-clipping range [2000, 20000]",
                peak in 2000..20000,
            )

            pcm[0] = 12345
            val pcm2 = SkeinSoundSynthesizer.synthesizePcm(cue)
            assertEquals("Cue $cue synthesizer cache must be immutable", 0.toShort(), pcm2.first())

            val wav = SkeinSoundSynthesizer.synthesizeWav(cue)
            assertTrue("Cue $cue WAV too short", wav.size > 44)
            assertEquals("RIFF", String(wav, 0, 4, Charsets.US_ASCII))
            assertEquals("WAVE", String(wav, 8, 4, Charsets.US_ASCII))
            assertEquals("fmt ", String(wav, 12, 4, Charsets.US_ASCII))
            assertEquals("data", String(wav, 36, 4, Charsets.US_ASCII))

            val hdr = ByteBuffer.wrap(wav).order(ByteOrder.LITTLE_ENDIAN)
            assertEquals(wav.size - 8, hdr.getInt(4))
            assertEquals(1.toShort(), hdr.getShort(20))
            assertEquals(1.toShort(), hdr.getShort(22))
            assertEquals(22050, hdr.getInt(24))
            assertEquals(16.toShort(), hdr.getShort(34))
            assertEquals(pcm.size * 2, hdr.getInt(40))
        }
    }

    @Test
    fun `notification sound prefs four switches accurately gate cue playback`() {
        val player = SkeinSoundPlayer(
            initialPrefs = NotificationSoundPrefs(enabled = true, onDone = true, onInput = true, onAttention = true),
            headlessMode = true,
        )

        assertTrue(player.shouldPlay(SkeinSoundCue.DONE))
        assertTrue(player.shouldPlay(SkeinSoundCue.NEEDS_INPUT))
        assertTrue(player.shouldPlay(SkeinSoundCue.ATTENTION))
        player.play(SkeinSoundCue.DONE)
        player.play(SkeinSoundCue.NEEDS_INPUT)
        player.play(SkeinSoundCue.ATTENTION)
        assertEquals(
            listOf(SkeinSoundCue.DONE, SkeinSoundCue.NEEDS_INPUT, SkeinSoundCue.ATTENTION),
            player.recentCues(),
        )

        player.clearRecentCues()
        player.setPrefs(NotificationSoundPrefs(enabled = false, onDone = true, onInput = true, onAttention = true))
        assertFalse(player.shouldPlay(SkeinSoundCue.DONE))
        assertFalse(player.shouldPlay(SkeinSoundCue.NEEDS_INPUT))
        assertFalse(player.shouldPlay(SkeinSoundCue.ATTENTION))
        player.play(SkeinSoundCue.DONE)
        player.play(SkeinSoundCue.NEEDS_INPUT)
        player.play(SkeinSoundCue.ATTENTION)
        assertTrue(player.recentCues().isEmpty())

        player.setPrefs(NotificationSoundPrefs(enabled = true, onDone = true, onInput = false, onAttention = false))
        player.play(SkeinSoundCue.DONE)
        player.play(SkeinSoundCue.NEEDS_INPUT)
        player.play(SkeinSoundCue.ATTENTION)
        assertEquals(listOf(SkeinSoundCue.DONE), player.recentCues())

        player.clearRecentCues()
        player.setPrefs(NotificationSoundPrefs(enabled = true, onDone = false, onInput = true, onAttention = false))
        player.play(SkeinSoundCue.DONE)
        player.play(SkeinSoundCue.NEEDS_INPUT)
        player.play(SkeinSoundCue.ATTENTION)
        assertEquals(listOf(SkeinSoundCue.NEEDS_INPUT), player.recentCues())

        player.clearRecentCues()
        player.setPrefs(NotificationSoundPrefs(enabled = true, onDone = false, onInput = false, onAttention = true))
        player.play(SkeinSoundCue.DONE)
        player.play(SkeinSoundCue.NEEDS_INPUT)
        player.play(SkeinSoundCue.ATTENTION)
        assertEquals(listOf(SkeinSoundCue.ATTENTION), player.recentCues())
    }

    @Test
    fun `headless sound player maintains 64-entry ring history without blocking`() {
        assertEquals(64, MAX_RECENT_CUES)
        val player = SkeinSoundPlayer(
            initialPrefs = NotificationSoundPrefs(),
            headlessMode = true,
        )

        val pattern = listOf(SkeinSoundCue.DONE, SkeinSoundCue.NEEDS_INPUT, SkeinSoundCue.ATTENTION)
        val totalPlays = 80
        val startNs = System.nanoTime()
        for (i in 0 until totalPlays) {
            player.play(pattern[i % pattern.size])
        }
        val elapsedMs = (System.nanoTime() - startNs) / 1_000_000L
        assertTrue("Headless playback blocked unexpectedly for ${elapsedMs}ms", elapsedMs < 250L)

        val history = player.recentCues()
        assertEquals("Ring history must cap at 64 entries", 64, history.size)
        assertEquals(pattern[16 % pattern.size], history.first())
        assertEquals(pattern[79 % pattern.size], history.last())

        player.clearRecentCues()
        assertTrue(player.recentCues().isEmpty())
    }
}
