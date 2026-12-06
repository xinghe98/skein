package io.github.xinghe98.skein.audio

import io.github.xinghe98.skein.platform.PlatformLock
import io.github.xinghe98.skein.platform.playPcm16MonoAsync
import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.max
import kotlin.math.roundToInt
import kotlin.math.sin

const val CUE_SAMPLE_RATE: Int = 22050
const val CUE_BITS_PER_SAMPLE: Int = 16
const val CUE_NUM_CHANNELS: Int = 1
const val MAX_RECENT_CUES: Int = 64

/**
 * Restrained synthesized notification cue identifiers aligned with desktop `sound.go`.
 */
enum class SkeinSoundCue(val id: String) {
    DONE("done"),
    NEEDS_INPUT("needs_input"),
    ATTENTION("attention"),
}

/**
 * User preferences controlling synthesized notification audio cues independently per event kind.
 */
data class NotificationSoundPrefs(
    val enabled: Boolean = true,
    val onDone: Boolean = true,
    val onInput: Boolean = true,
    val onAttention: Boolean = true,
) {
    fun isEnabledFor(cue: SkeinSoundCue): Boolean {
        if (!enabled) return false
        return when (cue) {
            SkeinSoundCue.DONE -> onDone
            SkeinSoundCue.NEEDS_INPUT -> onInput
            SkeinSoundCue.ATTENTION -> onAttention
        }
    }
}

private data class PulseSpec(
    val freqHz: Double,
    val durationMs: Int,
    val amplitude: Double,
)

private data class CueSynthSpec(
    val first: PulseSpec,
    val gapMs: Int,
    val second: PulseSpec,
)

/**
 * Pure Kotlin multiplatform 22050Hz 16-bit mono PCM & RIFF/WAVE synthesizer using smooth
 * raised-cosine attack/release envelopes (zero audio asset files, zero click/pop, zero java.nio).
 */
object SkeinSoundSynthesizer {
    private val pcmCache: Map<SkeinSoundCue, ShortArray> by lazy {
        SkeinSoundCue.entries.associateWith { cue -> renderCuePcm(cue) }
    }

    private fun specFor(cue: SkeinSoundCue): CueSynthSpec =
        when (cue) {
            SkeinSoundCue.DONE -> CueSynthSpec(
                // Gentle settling downward fourth (~523 Hz -> 392 Hz, 180ms total).
                first = PulseSpec(freqHz = 523.25, durationMs = 78, amplitude = 0.24),
                gapMs = 14,
                second = PulseSpec(freqHz = 392.00, durationMs = 88, amplitude = 0.22),
            )
            SkeinSoundCue.NEEDS_INPUT -> CueSynthSpec(
                // Attentive rising fourth (~440 Hz -> 587 Hz, 190ms total).
                first = PulseSpec(freqHz = 440.00, durationMs = 82, amplitude = 0.24),
                gapMs = 16,
                second = PulseSpec(freqHz = 587.33, durationMs = 92, amplitude = 0.25),
            )
            SkeinSoundCue.ATTENTION -> CueSynthSpec(
                // Restrained low downward pair (~349 Hz -> 277 Hz, 210ms total).
                first = PulseSpec(freqHz = 349.23, durationMs = 92, amplitude = 0.26),
                gapMs = 18,
                second = PulseSpec(freqHz = 277.18, durationMs = 100, amplitude = 0.24),
            )
        }

    fun synthesizePcm(cue: SkeinSoundCue): ShortArray =
        pcmCache.getValue(cue).copyOf()

    fun synthesizeWav(cue: SkeinSoundCue): ByteArray =
        encodePcm16MonoWav(pcmCache.getValue(cue), CUE_SAMPLE_RATE)

    internal fun cachedPcmRef(cue: SkeinSoundCue): ShortArray =
        pcmCache.getValue(cue)

    private fun renderCuePcm(cue: SkeinSoundCue): ShortArray {
        val spec = specFor(cue)
        val nFirst = (CUE_SAMPLE_RATE * spec.first.durationMs) / 1000
        val nGap = (CUE_SAMPLE_RATE * spec.gapMs) / 1000
        val nSecond = (CUE_SAMPLE_RATE * spec.second.durationMs) / 1000
        val totalSamples = nFirst + nGap + nSecond
        if (totalSamples <= 0) return ShortArray(0)

        val samples = ShortArray(totalSamples)
        renderRoundedPulse(samples, offset = 0, count = nFirst, pulse = spec.first)
        renderRoundedPulse(samples, offset = nFirst + nGap, count = nSecond, pulse = spec.second)
        return samples
    }

    private fun renderRoundedPulse(
        dst: ShortArray,
        offset: Int,
        count: Int,
        pulse: PulseSpec,
    ) {
        if (count <= 0) return
        val attackN = max(1, (count * 0.18).toInt())
        var releaseN = max(1, (count * 0.55).toInt())
        if (attackN + releaseN > count) {
            releaseN = count - attackN
        }
        val releaseStart = count - releaseN
        val releaseDenom = max(1, count - 1 - releaseStart)

        for (i in 0 until count) {
            val env = when {
                i == 0 || i == count - 1 -> 0.0
                i < attackN -> {
                    val u = i.toDouble() / attackN.toDouble()
                    0.5 * (1.0 - cos(PI * u))
                }
                i >= releaseStart -> {
                    val u = (i - releaseStart).toDouble() / releaseDenom.toDouble()
                    0.5 * (1.0 + cos(PI * u))
                }
                else -> 1.0
            }

            val t = i.toDouble() / CUE_SAMPLE_RATE.toDouble()
            val phase = 2.0 * PI * pulse.freqHz * t
            val progress = i.toDouble() / count.toDouble()
            val harm2 = 0.12 * (1.0 - 0.7 * progress) * sin(2.0 * phase)
            val sampleVal = (sin(phase) + harm2) / 1.12
            val scaled = (sampleVal * env * pulse.amplitude * 32767.0).coerceIn(-32768.0, 32767.0)
            dst[offset + i] = scaled.roundToInt().toShort()
        }
    }

    private fun encodePcm16MonoWav(samples: ShortArray, sampleRate: Int): ByteArray {
        val bytesPerSample = CUE_BITS_PER_SAMPLE / 8
        val dataSize = samples.size * bytesPerSample * CUE_NUM_CHANNELS
        val out = ByteArray(44 + dataSize)
        var pos = 0

        fun putAscii(text: String) {
            for (ch in text) {
                out[pos++] = ch.code.toByte()
            }
        }

        fun putShortLe(v: Int) {
            out[pos++] = (v and 0xFF).toByte()
            out[pos++] = ((v ushr 8) and 0xFF).toByte()
        }

        fun putIntLe(v: Int) {
            out[pos++] = (v and 0xFF).toByte()
            out[pos++] = ((v ushr 8) and 0xFF).toByte()
            out[pos++] = ((v ushr 16) and 0xFF).toByte()
            out[pos++] = ((v ushr 24) and 0xFF).toByte()
        }

        putAscii("RIFF")
        putIntLe(36 + dataSize)
        putAscii("WAVE")

        putAscii("fmt ")
        putIntLe(16) // PCM fmt chunk size
        putShortLe(1) // AudioFormat = PCM
        putShortLe(CUE_NUM_CHANNELS)
        putIntLe(sampleRate)
        putIntLe(sampleRate * CUE_NUM_CHANNELS * bytesPerSample) // ByteRate
        putShortLe(CUE_NUM_CHANNELS * bytesPerSample) // BlockAlign
        putShortLe(CUE_BITS_PER_SAMPLE)

        putAscii("data")
        putIntLe(dataSize)
        for (sample in samples) {
            putShortLe(sample.toInt())
        }
        return out
    }
}

/**
 * Non-blocking multiplatform notification audio cue player.
 */
class SkeinSoundPlayer(
    initialPrefs: NotificationSoundPrefs = NotificationSoundPrefs(),
    headlessMode: Boolean = false,
    private val playbackSink: (ShortArray, Int) -> Unit = ::playPcm16MonoAsync,
) {
    private val lock = PlatformLock()
    private var prefs: NotificationSoundPrefs = initialPrefs
    private var headless: Boolean = headlessMode
    private val recent: ArrayDeque<SkeinSoundCue> = ArrayDeque(MAX_RECENT_CUES)

    fun setPrefs(newPrefs: NotificationSoundPrefs) {
        lock.withLock {
            prefs = newPrefs
        }
    }

    fun getPrefs(): NotificationSoundPrefs = lock.withLock { prefs }

    fun setHeadlessMode(enabled: Boolean) {
        lock.withLock {
            headless = enabled
        }
    }

    fun isHeadlessMode(): Boolean = lock.withLock { headless }

    fun shouldPlay(cue: SkeinSoundCue): Boolean =
        lock.withLock { prefs.isEnabledFor(cue) }

    fun play(cue: SkeinSoundCue) {
        val runHeadless = lock.withLock {
            if (!prefs.isEnabledFor(cue)) return@withLock null
            if (recent.size >= MAX_RECENT_CUES) {
                recent.removeFirst()
            }
            recent.addLast(cue)
            headless
        } ?: return
        if (runHeadless) return

        val pcm = SkeinSoundSynthesizer.cachedPcmRef(cue)
        if (pcm.isEmpty()) return

        runCatching {
            playbackSink(pcm, CUE_SAMPLE_RATE)
        }
    }

    fun recentCues(): List<SkeinSoundCue> = lock.withLock { recent.toList() }

    fun clearRecentCues() {
        lock.withLock {
            recent.clear()
        }
    }
}
