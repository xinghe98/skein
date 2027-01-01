package io.github.xinghe98.skein.bridge

import android.content.Context
import android.graphics.Typeface
import android.text.SpannableStringBuilder
import android.text.Spanned
import android.text.style.ForegroundColorSpan
import android.text.style.StyleSpan
import androidx.annotation.ColorRes
import androidx.core.app.NotificationCompat
import androidx.core.content.ContextCompat
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.shared.R

private const val MAX_DISPLAY_ROWS = 5
private const val MAX_TITLE_CHARS = 120
private const val ACTIVE_TIMEOUT_MS = 0L
private const val TERMINAL_TIMEOUT_MS = 15L * 60L * 1000L

enum class AndroidLiveActivityPhase(
    val statusLabelEn: String,
    val statusLabelZh: String,
    val chipEn: String,
    val chipZh: String,
    val actionLabelEn: String,
    val actionLabelZh: String,
    @get:ColorRes val colorRes: Int,
    val priority: Int,
) {
    STARTING(
        statusLabelEn = "Connecting",
        statusLabelZh = "连接中",
        chipEn = "Working",
        chipZh = "运行中",
        actionLabelEn = "Open",
        actionLabelZh = "打开",
        colorRes = R.color.live_activity_working,
        priority = 2,
    ),
    RUNNING(
        statusLabelEn = "Working",
        statusLabelZh = "运行中",
        chipEn = "Working",
        chipZh = "运行中",
        actionLabelEn = "Open",
        actionLabelZh = "打开",
        colorRes = R.color.live_activity_working,
        priority = 3,
    ),
    APPROVAL(
        statusLabelEn = "Approval",
        statusLabelZh = "待审批",
        chipEn = "Approve",
        chipZh = "待审批",
        actionLabelEn = "Approve",
        actionLabelZh = "审批",
        colorRes = R.color.live_activity_attention,
        priority = 0,
    ),
    INPUT(
        statusLabelEn = "Input",
        statusLabelZh = "待回复",
        chipEn = "Answer",
        chipZh = "待回复",
        actionLabelEn = "Answer",
        actionLabelZh = "回复",
        colorRes = R.color.live_activity_input,
        priority = 1,
    ),
    STALE(
        statusLabelEn = "Waiting",
        statusLabelZh = "等待中",
        chipEn = "Waiting",
        chipZh = "等待中",
        actionLabelEn = "Open",
        actionLabelZh = "打开",
        colorRes = R.color.live_activity_waiting,
        priority = 4,
    ),
    COMPLETED(
        statusLabelEn = "Done",
        statusLabelZh = "已完成",
        chipEn = "Done",
        chipZh = "已完成",
        actionLabelEn = "Open",
        actionLabelZh = "打开",
        colorRes = R.color.live_activity_done,
        priority = 6,
    ),
    FAILED(
        statusLabelEn = "Failed",
        statusLabelZh = "失败",
        chipEn = "Failed",
        chipZh = "失败",
        actionLabelEn = "Open",
        actionLabelZh = "打开",
        colorRes = R.color.live_activity_failed,
        priority = 5,
    );

    val needsUser: Boolean
        get() = this == APPROVAL || this == INPUT

    val finished: Boolean
        get() = this == COMPLETED || this == FAILED

    fun statusLabel(isZh: Boolean): String = if (isZh) statusLabelZh else statusLabelEn

    fun chip(isZh: Boolean): String = if (isZh) chipZh else chipEn

    fun actionLabel(isZh: Boolean): String = if (isZh) actionLabelZh else actionLabelEn

    companion object {
        fun fromWirePhase(phase: String, status: String = ""): AndroidLiveActivityPhase {
            when (phase.trim().lowercase()) {
                ProtocolConstants.LIVE_PHASE_WAITING_APPROVAL,
                "waiting_approval",
                "approval",
                -> return APPROVAL

                ProtocolConstants.LIVE_PHASE_WAITING_INPUT,
                "waiting_input",
                "input",
                "question",
                -> return INPUT

                "starting",
                "connecting",
                -> return STARTING

                ProtocolConstants.LIVE_PHASE_RUNNING,
                "working",
                -> return RUNNING

                ProtocolConstants.LIVE_PHASE_WAITING_BACKGROUND,
                "stale",
                "waiting",
                "background",
                -> return STALE

                ProtocolConstants.LIVE_PHASE_FAILED,
                "error",
                -> return FAILED

                ProtocolConstants.LIVE_PHASE_COMPLETED,
                "done",
                "idle",
                -> return COMPLETED
            }
            return when (status.trim().lowercase()) {
                ProtocolConstants.LIVE_STATUS_WAITING_APPROVAL -> APPROVAL
                ProtocolConstants.LIVE_STATUS_RUNNING -> RUNNING
                ProtocolConstants.LIVE_STATUS_WAITING_BACKGROUND -> STALE
                ProtocolConstants.LIVE_STATUS_ERROR -> FAILED
                ProtocolConstants.LIVE_STATUS_IDLE -> COMPLETED
                else -> RUNNING
            }
        }
    }
}

data class AndroidLiveActivityRow(
    val sessionId: String,
    val phase: AndroidLiveActivityPhase,
    val title: String,
    val project: String,
    val hostName: String = "",
)

data class AndroidLiveActivityLine(
    val statusLabel: String,
    val statusPhase: AndroidLiveActivityPhase,
    val primaryText: String,
    val trailingProject: String,
) {
    fun formatPlain(): String = buildString {
        append(statusLabel)
        if (primaryText.isNotEmpty()) {
            append(' ')
            append(primaryText)
        }
        if (trailingProject.isNotEmpty()) {
            append(" · ")
            append(trailingProject)
        }
    }
}

data class AndroidLiveActivityCardModel(
    val active: Boolean,
    val ongoing: Boolean,
    val phase: AndroidLiveActivityPhase,
    val chip: String?,
    val summary: String,
    val tintSummary: Boolean,
    val subText: String?,
    val lines: List<AndroidLiveActivityLine>,
    val primaryActionLabel: String?,
    val dismissActionLabel: String?,
    val deepLinkUri: String,
    val timeoutMs: Long,
    val locale: String,
) {
    fun plainFirstLineText(): String =
        lines.firstOrNull()?.formatPlain().orEmpty()

    fun plainBodyText(): String =
        lines.joinToString("\n") { it.formatPlain() }
}

internal fun isChineseLiveLocale(locale: String): Boolean =
    locale.trim().lowercase().startsWith("zh")

internal fun percentEncodeUriSegment(raw: String): String {
    val bytes = raw.encodeToByteArray()
    val sb = StringBuilder(bytes.size)
    for (byte in bytes) {
        val c = byte.toInt() and 0xFF
        val unreserved = (c in 'A'.code..'Z'.code) ||
            (c in 'a'.code..'z'.code) ||
            (c in '0'.code..'9'.code) ||
            c == '-'.code ||
            c == '.'.code ||
            c == '_'.code ||
            c == '~'.code
        if (unreserved) {
            sb.append(c.toChar())
        } else {
            sb.append('%')
            sb.append(HEX_DIGITS[(c ushr 4) and 0x0F])
            sb.append(HEX_DIGITS[c and 0x0F])
        }
    }
    return sb.toString()
}

private val HEX_DIGITS = charArrayOf(
    '0', '1', '2', '3', '4', '5', '6', '7',
    '8', '9', 'A', 'B', 'C', 'D', 'E', 'F',
)

fun buildAndroidLiveActivityCardModel(
    inputRows: List<AndroidLiveActivityRow>,
    active: Boolean,
    locale: String = "en-US",
    isApi36OrHigher: Boolean = false,
    activeCountOverride: Int? = null,
    attentionCountOverride: Int? = null,
    failedCountOverride: Int? = null,
    totalThreadCountOverride: Int? = null,
): AndroidLiveActivityCardModel {
    val isZh = isChineseLiveLocale(locale)
    val sortedRows = inputRows.sortedBy { it.phase.priority }
    val rows = sortedRows.take(MAX_DISPLAY_ROWS)
    val hero = rows.firstOrNull()

    val computedActiveCount = if (active) {
        maxOf(activeCountOverride ?: 0, sortedRows.count { !it.phase.finished })
    } else {
        0
    }
    val computedAttentionCount = if (active) {
        maxOf(attentionCountOverride ?: 0, sortedRows.count { it.phase.needsUser })
    } else {
        0
    }
    val computedFailedCount = maxOf(
        failedCountOverride ?: 0,
        sortedRows.count { it.phase == AndroidLiveActivityPhase.FAILED },
    )
    val threadCount = maxOf(
        totalThreadCountOverride ?: 0,
        sortedRows.size,
        computedActiveCount + computedFailedCount,
    )

    val phase = if (active) {
        hero?.phase ?: AndroidLiveActivityPhase.RUNNING
    } else {
        if (computedFailedCount > 0 || hero?.phase == AndroidLiveActivityPhase.FAILED) {
            AndroidLiveActivityPhase.FAILED
        } else {
            AndroidLiveActivityPhase.COMPLETED
        }
    }

    val fallbackSummary = if (isZh) "智能体动态" else "Agent activity"
    val summary = when {
        hero == null -> fallbackSummary
        rows.size == 1 -> hero.title.trim().take(MAX_TITLE_CHARS).ifBlank { fallbackSummary }
        computedAttentionCount == 1 -> if (isZh) "1 个需要你" else "1 needs you"
        computedAttentionCount > 1 -> if (isZh) "$computedAttentionCount 个需要你" else "$computedAttentionCount need you"
        computedActiveCount > 0 && computedFailedCount > 0 ->
            if (isZh) "$computedFailedCount 个失败" else "$computedFailedCount failed"
        computedActiveCount > 0 ->
            if (isZh) "$computedActiveCount 个运行中" else "$computedActiveCount working"
        computedFailedCount > 0 ->
            if (isZh) "已完成，$computedFailedCount 个失败" else "Finished, $computedFailedCount failed"
        else -> if (isZh) "全部完成" else "All finished"
    }

    val tintSummary = rows.size > 1 &&
        phase != AndroidLiveActivityPhase.RUNNING &&
        phase != AndroidLiveActivityPhase.STARTING

    val ongoing = active || isApi36OrHigher

    val chip: String? = if (!ongoing) {
        null
    } else if (!active) {
        if (phase == AndroidLiveActivityPhase.FAILED) {
            AndroidLiveActivityPhase.FAILED.chip(isZh)
        } else {
            AndroidLiveActivityPhase.COMPLETED.chip(isZh)
        }
    } else if (phase == AndroidLiveActivityPhase.RUNNING && computedActiveCount > 1) {
        val countBadge = if (computedActiveCount > 9) "9+" else computedActiveCount.toString()
        if (isZh) "$countBadge 运行" else "$countBadge live"
    } else {
        phase.chip(isZh)
    }

    val distinctProjects = rows.map { it.project.trim() }.filter { it.isNotEmpty() }.distinct()
    val singleProject = distinctProjects.size == 1 &&
        rows.all { it.project.trim() == distinctProjects[0] }

    val subText: String? = if (rows.size > 1) {
        val countLabel = if (computedActiveCount > 0) {
            if (isZh) "$computedActiveCount 运行中" else "$computedActiveCount active"
        } else {
            if (isZh) "$threadCount 个会话" else "$threadCount threads"
        }
        listOfNotNull(
            hero?.project?.trim()?.takeIf { singleProject && it.isNotBlank() },
            countLabel,
        ).joinToString(" · ")
    } else {
        null
    }

    val lines: List<AndroidLiveActivityLine> = when {
        rows.isEmpty() -> emptyList()
        rows.size == 1 -> {
            val single = rows[0]
            val workspaceFallback = if (isZh) "工作区" else "Workspace"
            listOf(
                AndroidLiveActivityLine(
                    statusLabel = single.phase.statusLabel(isZh),
                    statusPhase = single.phase,
                    primaryText = single.project.trim()
                        .ifBlank { single.hostName.trim().ifBlank { workspaceFallback } },
                    trailingProject = "",
                ),
            )
        }
        else -> {
            val untitledFallback = if (isZh) "未命名会话" else "Untitled thread"
            rows.map { row ->
                AndroidLiveActivityLine(
                    statusLabel = row.phase.statusLabel(isZh),
                    statusPhase = row.phase,
                    primaryText = row.title.trim().take(MAX_TITLE_CHARS).ifBlank { untitledFallback },
                    trailingProject = if (singleProject) "" else row.project.trim(),
                )
            }
        }
    }

    val primaryActionLabel = if (active) phase.actionLabel(isZh) else null
    val dismissActionLabel = if (ongoing) {
        if (isZh) "关闭" else "Dismiss"
    } else {
        null
    }

    val heroSessionId = hero?.sessionId?.trim().orEmpty()
    val deepLinkUri = when {
        phase == AndroidLiveActivityPhase.APPROVAL -> "skein://approvals"
        heroSessionId.isNotEmpty() -> "skein://session/${percentEncodeUriSegment(heroSessionId)}"
        else -> "skein://sessions"
    }

    val timeoutMs = if (active) ACTIVE_TIMEOUT_MS else TERMINAL_TIMEOUT_MS

    return AndroidLiveActivityCardModel(
        active = active,
        ongoing = ongoing,
        phase = phase,
        chip = chip,
        summary = summary,
        tintSummary = tintSummary,
        subText = subText,
        lines = lines,
        primaryActionLabel = primaryActionLabel,
        dismissActionLabel = dismissActionLabel,
        deepLinkUri = deepLinkUri,
        timeoutMs = timeoutMs,
        locale = locale,
    )
}

fun applyModelToNotificationBuilder(
    builder: NotificationCompat.Builder,
    model: AndroidLiveActivityCardModel,
    context: Context,
) {
    val accentColor = ContextCompat.getColor(context, model.phase.colorRes)
    builder.setColor(accentColor)

    val titleText: CharSequence = if (model.tintSummary) {
        SpannableStringBuilder(model.summary).apply {
            setSpan(
                ForegroundColorSpan(accentColor),
                0,
                length,
                Spanned.SPAN_EXCLUSIVE_EXCLUSIVE,
            )
        }
    } else {
        model.summary
    }
    builder.setContentTitle(titleText)
    builder.setSubText(model.subText)

    if (model.lines.isNotEmpty()) {
        val mutedColor = ContextCompat.getColor(context, R.color.live_activity_waiting)
        val formattedLines = model.lines.map { line ->
            formatLiveActivityLine(line, context, mutedColor)
        }
        val firstLine = formattedLines.first()
        val fullBody = SpannableStringBuilder()
        formattedLines.forEachIndexed { idx, formatted ->
            if (idx > 0) {
                fullBody.append('\n')
            }
            fullBody.append(formatted)
        }
        builder.setContentText(firstLine)
        builder.setStyle(NotificationCompat.BigTextStyle().bigText(fullBody))
    } else {
        builder.setContentText(null)
        builder.setStyle(null)
    }

    builder.setShowWhen(false)
    builder.setUsesChronometer(false)
}

private fun formatLiveActivityLine(
    line: AndroidLiveActivityLine,
    context: Context,
    mutedColor: Int,
): SpannableStringBuilder {
    val sb = SpannableStringBuilder()
    val statusStart = sb.length
    sb.append(line.statusLabel)
    val statusEnd = sb.length
    val statusColor = ContextCompat.getColor(context, line.statusPhase.colorRes)
    sb.setSpan(
        StyleSpan(Typeface.BOLD),
        statusStart,
        statusEnd,
        Spanned.SPAN_EXCLUSIVE_EXCLUSIVE,
    )
    sb.setSpan(
        ForegroundColorSpan(statusColor),
        statusStart,
        statusEnd,
        Spanned.SPAN_EXCLUSIVE_EXCLUSIVE,
    )
    if (line.primaryText.isNotEmpty()) {
        sb.append(' ')
        sb.append(line.primaryText)
    }
    if (line.trailingProject.isNotEmpty()) {
        val trailingStart = sb.length
        sb.append(" · ")
        sb.append(line.trailingProject)
        sb.setSpan(
            ForegroundColorSpan(mutedColor),
            trailingStart,
            sb.length,
            Spanned.SPAN_EXCLUSIVE_EXCLUSIVE,
        )
    }
    return sb
}
