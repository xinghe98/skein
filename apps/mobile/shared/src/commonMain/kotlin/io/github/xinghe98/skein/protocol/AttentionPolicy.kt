package io.github.xinghe98.skein.protocol

import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog

// Canonical cross-platform timing and noise-suppression policy constants mirroring
// Go Layer 1 `internal/client/attention_policy.go` 1:1.
const val ATTENTION_QUIET_WINDOW_MS: Long = 1_000L
const val ATTENTION_READ_DWELL_MS: Long = 1_000L
const val ATTENTION_ESCALATE_RING_MS: Long = 30_000L
const val ATTENTION_ESCALATE_NUDGE_MS: Long = 120_000L
const val ATTENTION_CHATTY_WINDOW_MS: Long = 300_000L
const val ATTENTION_CHATTY_THRESHOLD: Int = 3

/**
 * Classifies how urgently an unresolved attention wait should be surfaced across
 * Desktop and Mobile badges/banners. Mirrors Go `client.EscalationTier`.
 */
enum class EscalationTier(val wireValue: String) {
    NONE("none"),
    RING("ring"),
    NUDGE("nudge"),
}

/**
 * Maps an elapsed waiting duration in milliseconds to its canonical escalation tier:
 *  - `< 30s`: `NONE`
 *  - `[30s, 120s)`: `RING`
 *  - `>= 120s`: `NUDGE`
 *
 * Mirrors Go `client.EvaluateEscalationTier`.
 */
fun evaluateEscalationTier(waitingMs: Long): EscalationTier = when {
    waitingMs >= ATTENTION_ESCALATE_NUDGE_MS -> EscalationTier.NUDGE
    waitingMs >= ATTENTION_ESCALATE_RING_MS -> EscalationTier.RING
    else -> EscalationTier.NONE
}

/**
 * Reports whether completion notifications/chimes should stay quiet because the user
 * is actively viewing the completed thread in a focused app window and done-in-sight
 * quiet mode is enabled. Mirrors Go `client.ShouldSuppressDoneInSight`.
 */
fun shouldSuppressDoneInSight(
    viewingThread: Boolean,
    appFocused: Boolean,
    doneInSightQuiet: Boolean,
): Boolean = doneInSightQuiet && viewingThread && appFocused

/**
 * Prunes timestamps older than [ATTENTION_CHATTY_WINDOW_MS] relative to [nowMs],
 * appends [nowMs], and reports whether the resulting ping count meets or exceeds
 * [ATTENTION_CHATTY_THRESHOLD] (indicating the UI may offer a one-tap mute shortcut).
 * Mirrors Go `client.RecordAttentionPing`.
 */
fun recordAttentionPing(
    historyMs: List<Long>,
    nowMs: Long,
): Pair<List<Long>, Boolean> {
    val cutoff = nowMs - ATTENTION_CHATTY_WINDOW_MS
    val pruned = ArrayList<Long>(historyMs.size + 1)
    for (ts in historyMs) {
        if (ts <= 0L || ts < cutoff) continue
        pruned.add(ts)
    }
    pruned.add(nowMs)
    return pruned to (pruned.size >= ATTENTION_CHATTY_THRESHOLD)
}

/**
 * Formats an active waiting/running elapsed duration compactly without `"ago"`
 * (`<1m` / `45s` / `4m` / `2h` / `1d`), mirroring Go `ComputeElapsedDurationBucket`.
 * Negative durations (remote clock skew) clamp to `<1m`.
 */
fun formatElapsedCompact(
    elapsedMs: Long,
    catalog: SkeinStringCatalog = SkeinStringCatalog,
    localeTag: String = "en-US",
): String {
    if (elapsedMs < 1_000L) {
        return catalog.resolve(localeTag, SkeinStr.elapsed_under_minute)
    }
    val secs = (elapsedMs / 1_000L).toInt()
    if (secs < 60) {
        return catalog.resolve(localeTag, SkeinStr.elapsed_seconds, secs)
    }
    val mins = secs / 60
    if (mins < 60) {
        return catalog.resolve(localeTag, SkeinStr.elapsed_minutes, mins)
    }
    val hours = mins / 60
    if (hours < 24) {
        return catalog.resolve(localeTag, SkeinStr.elapsed_hours, hours)
    }
    val days = hours / 24
    return catalog.resolve(localeTag, SkeinStr.elapsed_days, days)
}
