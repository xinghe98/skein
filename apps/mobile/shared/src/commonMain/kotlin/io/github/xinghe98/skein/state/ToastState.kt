package io.github.xinghe98.skein.state

import androidx.compose.runtime.Immutable
import io.github.xinghe98.skein.i18n.UiMessageSpec
import io.github.xinghe98.skein.ui.theme.SkeinGeneratedTokens

enum class SkeinToastTone {
    NEUTRAL,
    INFO,
    SUCCESS,
    WARNING,
    DANGER,
}

@Immutable
data class SkeinToastAction(
    val label: UiMessageSpec,
    val keep: Boolean = false,
    val onClick: () -> Unit,
)

@Immutable
data class SkeinToastItem(
    val id: Long,
    val title: UiMessageSpec,
    val body: UiMessageSpec? = null,
    val tone: SkeinToastTone = SkeinToastTone.NEUTRAL,
    val action: SkeinToastAction? = null,
    val durationMs: Long = defaultToastDurationMs(tone),
    val key: String? = null,
    val seq: Long = 0L,
)

fun defaultToastDurationMs(tone: SkeinToastTone): Long = when (tone) {
    SkeinToastTone.NEUTRAL -> SkeinGeneratedTokens.ToastDurationNeutralMs
    SkeinToastTone.INFO -> SkeinGeneratedTokens.ToastDurationInfoMs
    SkeinToastTone.SUCCESS -> SkeinGeneratedTokens.ToastDurationSuccessMs
    SkeinToastTone.WARNING -> SkeinGeneratedTokens.ToastDurationWarningMs
    SkeinToastTone.DANGER -> SkeinGeneratedTokens.ToastDurationDangerMs
}

/**
 * Pure Zeron-aligned toast queue reducer:
 * - Deduplicates in-place when [next.key] matches an existing toast's key, OR when both keys
 *   are null and `(title, body, tone)` match, keeping the existing `id` and incrementing `seq`
 *   so auto-dismiss timers restart cleanly without card jitter.
 * - Otherwise appends [next] and caps the visible stack to the latest [maxVisible] items.
 */
fun enqueueToast(
    current: List<SkeinToastItem>,
    next: SkeinToastItem,
    maxVisible: Int = SkeinGeneratedTokens.ToastMaxVisible,
): Pair<List<SkeinToastItem>, SkeinToastItem> {
    val limit = maxVisible.coerceAtLeast(1)
    val matchIndex = current.indexOfFirst { existing ->
        if (next.key != null) {
            existing.key == next.key
        } else {
            existing.key == null &&
                existing.title == next.title &&
                existing.body == next.body &&
                existing.tone == next.tone
        }
    }
    if (matchIndex >= 0) {
        val existing = current[matchIndex]
        val refreshed = existing.copy(
            title = next.title,
            body = next.body,
            tone = next.tone,
            action = next.action,
            durationMs = next.durationMs,
            key = next.key,
            seq = existing.seq + 1L,
        )
        val replaced = current.toMutableList().apply {
            this[matchIndex] = refreshed
        }
        val capped = if (replaced.size > limit) replaced.takeLast(limit) else replaced
        return capped to refreshed
    }
    val appended = (current + next).let { list ->
        if (list.size > limit) list.takeLast(limit) else list
    }
    return appended to next
}

fun dismissToastById(
    current: List<SkeinToastItem>,
    id: Long,
): List<SkeinToastItem> = current.filterNot { it.id == id }
