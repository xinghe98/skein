package io.github.xinghe98.skein.platform

import kotlin.math.abs
import kotlin.math.roundToLong

/**
 * Pure Kotlin RFC3339 / ISO-8601 timestamp utilities & Base64 helpers with zero java.* dependencies.
 */
object IsoTimeParser {
    private val isoRegex = Regex(
        """^(\d{4})-(\d{2})-(\d{2})[T ](\d{2}):(\d{2}):(\d{2})(?:\.(\d+))?(Z|[+-]\d{2}:\d{2})?$""",
    )

    fun parseEpochMillis(raw: String): Long? {
        val trimmed = raw.trim()
        if (trimmed.isEmpty()) return null
        val match = isoRegex.matchEntire(trimmed) ?: return null
        val year = match.groupValues[1].toIntOrNull() ?: return null
        val month = match.groupValues[2].toIntOrNull() ?: return null
        val day = match.groupValues[3].toIntOrNull() ?: return null
        val hour = match.groupValues[4].toIntOrNull() ?: return null
        val minute = match.groupValues[5].toIntOrNull() ?: return null
        val second = match.groupValues[6].toIntOrNull() ?: return null
        if (month !in 1..12 || day !in 1..31 || hour !in 0..23 || minute !in 0..59 || second !in 0..60) {
            return null
        }

        val fracStr = match.groupValues[7]
        val millis = if (fracStr.isEmpty()) {
            0L
        } else {
            val padded = fracStr.take(3).padEnd(3, '0')
            padded.toLongOrNull() ?: 0L
        }

        val tzStr = match.groupValues[8]
        val offsetSeconds = when {
            tzStr.isEmpty() || tzStr == "Z" -> 0L
            else -> {
                val sign = if (tzStr[0] == '-') -1L else 1L
                val tzH = tzStr.substring(1, 3).toLongOrNull() ?: return null
                val tzM = tzStr.substring(4, 6).toLongOrNull() ?: return null
                sign * (tzH * 3600L + tzM * 60L)
            }
        }

        val days = daysFromCivil(year.toLong(), month.toLong(), day.toLong())
        val totalSeconds = days * 86_400L + hour * 3600L + minute * 60L + second - offsetSeconds
        return totalSeconds * 1000L + millis
    }

    fun formatEpochMillis(epochMs: Long): String {
        val totalSeconds = if (epochMs >= 0L) epochMs / 1000L else (epochMs - 999L) / 1000L
        var days = totalSeconds / 86_400L
        var secOfDay = totalSeconds % 86_400L
        if (secOfDay < 0L) {
            secOfDay += 86_400L
            days -= 1L
        }
        val (year, month, day) = civilFromDays(days)
        val hour = secOfDay / 3600L
        val minute = (secOfDay % 3600L) / 60L
        val second = secOfDay % 60L
        return buildString(20) {
            append(year.toString().padStart(4, '0'))
            append('-')
            append(month.toString().padStart(2, '0'))
            append('-')
            append(day.toString().padStart(2, '0'))
            append('T')
            append(hour.toString().padStart(2, '0'))
            append(':')
            append(minute.toString().padStart(2, '0'))
            append(':')
            append(second.toString().padStart(2, '0'))
            append('Z')
        }
    }

    fun formatShortTime(iso: String): String {
        val tIdx = iso.indexOf('T')
        if (tIdx >= 0 && iso.length >= tIdx + 6) {
            return iso.substring(tIdx + 1, tIdx + 6)
        }
        return iso.take(5)
    }

    private const val MAX_ONE_DECIMAL_VALUE = 900_000_000_000_000_000.0

    fun formatOneDecimal(value: Double): String {
        if (!value.isFinite()) return "0.0"
        val clamped = value.coerceIn(-MAX_ONE_DECIMAL_VALUE, MAX_ONE_DECIMAL_VALUE)
        val scaled = (clamped * 10.0).roundToLong()
        if (scaled == 0L) return "0.0"
        val neg = scaled < 0L
        val absVal = if (scaled == Long.MIN_VALUE) Long.MAX_VALUE else abs(scaled)
        val whole = absVal / 10L
        val frac = absVal % 10L
        return if (neg) "-$whole.$frac" else "$whole.$frac"
    }

    // Howard Hinnant's civil-date algorithm (exact across Gregorian calendar).
    private fun daysFromCivil(year: Long, month: Long, day: Long): Long {
        val y = if (month <= 2L) year - 1L else year
        val era = if (y >= 0L) y / 400L else (y - 399L) / 400L
        val yoe = y - era * 400L
        val mp = month + if (month > 2L) -3L else 9L
        val doy = (153L * mp + 2L) / 5L + day - 1L
        val doe = yoe * 365L + yoe / 4L - yoe / 100L + doy
        return era * 146_097L + doe - 719_468L
    }

    private fun civilFromDays(zIn: Long): Triple<Long, Long, Long> {
        val z = zIn + 719_468L
        val era = if (z >= 0L) z / 146_097L else (z - 146_096L) / 146_097L
        val doe = z - era * 146_097L
        val yoe = (doe - doe / 1460L + doe / 36_524L - doe / 146_096L) / 365L
        val y = yoe + era * 400L
        val doy = doe - (365L * yoe + yoe / 4L - yoe / 100L)
        val mp = (5L * doy + 2L) / 153L
        val d = doy - (153L * mp + 2L) / 5L + 1L
        val m = mp + if (mp < 10L) 3L else -9L
        val year = y + if (m <= 2L) 1L else 0L
        return Triple(year, m, d)
    }
}

/**
 * Pure Kotlin RFC 4648 Base64 codec without java.util.Base64 or experimental stdlib warnings.
 */
object PureBase64 {
    private const val ALPHABET = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
    private val decodeTable = IntArray(128) { -1 }.apply {
        for (i in ALPHABET.indices) {
            this[ALPHABET[i].code] = i
        }
    }

    fun encode(input: ByteArray): String {
        if (input.isEmpty()) return ""
        val out = StringBuilder(((input.size + 2) / 3) * 4)
        var i = 0
        while (i < input.size) {
            val b0 = input[i].toInt() and 0xFF
            val hasB1 = i + 1 < input.size
            val hasB2 = i + 2 < input.size
            val b1 = if (hasB1) input[i + 1].toInt() and 0xFF else 0
            val b2 = if (hasB2) input[i + 2].toInt() and 0xFF else 0

            out.append(ALPHABET[(b0 ushr 2) and 0x3F])
            out.append(ALPHABET[((b0 shl 4) or (b1 ushr 4)) and 0x3F])
            out.append(if (hasB1) ALPHABET[((b1 shl 2) or (b2 ushr 6)) and 0x3F] else '=')
            out.append(if (hasB2) ALPHABET[b2 and 0x3F] else '=')
            i += 3
        }
        return out.toString()
    }

    fun decode(encoded: String): ByteArray {
        val clean = buildString(encoded.length) {
            for (ch in encoded) {
                if (ch == '=' || (ch.code < 128 && decodeTable[ch.code] >= 0)) {
                    append(ch)
                }
            }
        }
        if (clean.isEmpty()) return ByteArray(0)
        val out = ArrayList<Byte>((clean.length * 3) / 4)
        var i = 0
        while (i + 3 < clean.length) {
            val c0 = decodeChar(clean[i])
            val c1 = decodeChar(clean[i + 1])
            val p2 = clean[i + 2]
            val p3 = clean[i + 3]
            val c2 = if (p2 == '=') 0 else decodeChar(p2)
            val c3 = if (p3 == '=') 0 else decodeChar(p3)

            out.add(((c0 shl 2) or (c1 ushr 4)).toByte())
            if (p2 != '=') {
                out.add((((c1 and 0x0F) shl 4) or (c2 ushr 2)).toByte())
            }
            if (p3 != '=') {
                out.add((((c2 and 0x03) shl 6) or c3).toByte())
            }
            i += 4
        }
        return ByteArray(out.size) { out[it] }
    }

    private fun decodeChar(ch: Char): Int =
        if (ch.code in 0..127) decodeTable[ch.code].coerceAtLeast(0) else 0
}
