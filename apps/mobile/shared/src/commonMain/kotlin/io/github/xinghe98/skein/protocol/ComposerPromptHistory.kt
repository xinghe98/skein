package io.github.xinghe98.skein.protocol

/**
 * Normalizes one or more ordered prompt lists (oldest -> newest) into a
 * deduplicated session prompt history list. Outer whitespace is trimmed, blank
 * entries are dropped, and consecutive duplicates are collapsed while keeping
 * earlier occurrences when a prompt is reused later.
 *
 * Mirrors Go `internal/client.NormalizePromptHistory`.
 */
fun normalizePromptHistory(vararg groups: List<String>): List<String> {
    val total = groups.sumOf { it.size }
    if (total == 0) return emptyList()
    val out = ArrayList<String>(total)
    for (group in groups) {
        for (raw in group) {
            val trimmed = raw.trim()
            if (trimmed.isEmpty()) continue
            if (out.isNotEmpty() && out.last() == trimmed) continue
            out.add(trimmed)
        }
    }
    return out
}

/**
 * Extracts normalized (oldest -> newest) user prompt history from a
 * [SessionTimeline] plus any locally recorded optimistic submissions.
 */
fun collectSessionPromptHistory(
    timeline: SessionTimeline?,
    recentSent: List<String> = emptyList(),
): List<String> {
    if (timeline == null && recentSent.isEmpty()) return emptyList()
    val msgPrompts = timeline?.messages
        ?.asSequence()
        ?.filter { it.role.equals(ProtocolConstants.ROLE_USER, ignoreCase = true) }
        ?.map { it.content }
        ?.toList()
        .orEmpty()
    val optimisticPrompts = timeline?.optimistic
        ?.map { it.text }
        .orEmpty()
    val queuedPrompts = timeline?.queuedTurns
        ?.map { it.prompt }
        .orEmpty()
    return normalizePromptHistory(msgPrompts, optimisticPrompts, queuedPrompts, recentSent)
}

/**
 * Reports whether [cursorOffset] (clamped to `[0, text.length]`) lies on the
 * first line of [text]. Mirrors Go `internal/client.CursorOnFirstLine`.
 */
fun cursorOnFirstLine(text: String, cursorOffset: Int): Boolean {
    val clamped = cursorOffset.coerceIn(0, text.length)
    return text.indexOf('\n').let { nl -> nl < 0 || nl >= clamped }
}

/**
 * Reports whether [cursorOffset] (clamped to `[0, text.length]`) lies on the
 * last line of [text]. Mirrors Go `internal/client.CursorOnLastLine`.
 */
fun cursorOnLastLine(text: String, cursorOffset: Int): Boolean {
    val clamped = cursorOffset.coerceIn(0, text.length)
    return text.indexOf('\n', startIndex = clamped) < 0
}

/**
 * Result of stepping a [PromptHistoryNavigator] on a plain Up/Down arrow press.
 */
data class PromptHistoryStepResult(
    val text: String,
    val handled: Boolean,
)

/**
 * Stateful OMP/readline-style Up/Down prompt history navigator for a single
 * session composer. Mirrors Go `internal/client.PromptHistoryState`.
 */
class PromptHistoryNavigator {
    private var browsing: Boolean = false
    private var index: Int = 0
    private var savedDraft: String = ""
    private var cursorUntouched: Boolean = false
    private var snapshot: List<String> = emptyList()

    val isBrowsing: Boolean
        get() = browsing

    fun reset() {
        browsing = false
        index = 0
        savedDraft = ""
        cursorUntouched = false
        snapshot = emptyList()
    }

    fun markCursorMoved() {
        if (browsing) {
            cursorUntouched = false
        }
    }

    fun stepUp(
        entries: List<String>,
        currentText: String,
        selStart: Int,
        selEnd: Int,
    ): PromptHistoryStepResult {
        if (selStart != selEnd) {
            return PromptHistoryStepResult(currentText, handled = false)
        }
        if (browsing) {
            if (index !in snapshot.indices || currentText != snapshot[index]) {
                reset()
            }
        }

        val cursor = selEnd
        if (!browsing) {
            if (entries.isEmpty()) {
                return PromptHistoryStepResult(currentText, handled = false)
            }
            if (currentText.isNotEmpty() && !cursorOnFirstLine(currentText, cursor)) {
                return PromptHistoryStepResult(currentText, handled = false)
            }
            snapshot = entries.toList()
            savedDraft = currentText
            browsing = true
            index = snapshot.lastIndex
            cursorUntouched = true
            return PromptHistoryStepResult(snapshot[index], handled = true)
        }

        if (!cursorUntouched && !cursorOnFirstLine(currentText, cursor)) {
            return PromptHistoryStepResult(currentText, handled = false)
        }
        if (index > 0) {
            index--
            cursorUntouched = true
            return PromptHistoryStepResult(snapshot[index], handled = true)
        }
        return PromptHistoryStepResult(snapshot[0], handled = true)
    }

    fun stepDown(
        currentText: String,
        selStart: Int,
        selEnd: Int,
    ): PromptHistoryStepResult {
        if (!browsing || selStart != selEnd) {
            return PromptHistoryStepResult(currentText, handled = false)
        }
        if (index !in snapshot.indices || currentText != snapshot[index]) {
            reset()
            return PromptHistoryStepResult(currentText, handled = false)
        }
        val cursor = selEnd
        if (!cursorUntouched && !cursorOnLastLine(currentText, cursor)) {
            return PromptHistoryStepResult(currentText, handled = false)
        }
        if (index < snapshot.lastIndex) {
            index++
            cursorUntouched = true
            return PromptHistoryStepResult(snapshot[index], handled = true)
        }
        val restored = savedDraft
        reset()
        return PromptHistoryStepResult(restored, handled = true)
    }
}
