package io.github.xinghe98.skein.state

import io.github.xinghe98.skein.audio.NotificationSoundPrefs
import io.github.xinghe98.skein.audio.SkeinSoundCue
import io.github.xinghe98.skein.audio.SkeinSoundPlayer
import io.github.xinghe98.skein.bridge.BackgroundKeepAliveBridge
import io.github.xinghe98.skein.bridge.BackgroundKeepAliveState
import io.github.xinghe98.skein.bridge.ClientBridgeState
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.LiveActivityBridge
import io.github.xinghe98.skein.bridge.LocalPresenterRules
import io.github.xinghe98.skein.bridge.LocalProtocolRules
import io.github.xinghe98.skein.bridge.MobileNotificationEvent
import io.github.xinghe98.skein.bridge.MobileNotificationKind
import io.github.xinghe98.skein.bridge.MobileNotificationPrefs
import io.github.xinghe98.skein.bridge.NoOpBackgroundKeepAliveBridge
import io.github.xinghe98.skein.bridge.NoOpLiveActivityBridge
import io.github.xinghe98.skein.bridge.NoOpNotificationBridge
import io.github.xinghe98.skein.bridge.NoOpPushTokenSource
import io.github.xinghe98.skein.bridge.NotificationBridge
import io.github.xinghe98.skein.bridge.PlatformPushTokens
import io.github.xinghe98.skein.bridge.PushTokenSource
import io.github.xinghe98.skein.bridge.SkeinMobileClient
import io.github.xinghe98.skein.bridge.mergePartialDigests
import io.github.xinghe98.skein.i18n.SkeinErrorLocalizer
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.i18n.UiMessageSpec
import io.github.xinghe98.skein.i18n.resolveEffectiveLocaleTag
import io.github.xinghe98.skein.platform.IsoTimeParser
import io.github.xinghe98.skein.platform.PlatformBuildInfo
import io.github.xinghe98.skein.platform.PlatformInstallResult
import io.github.xinghe98.skein.platform.PlatformLock
import io.github.xinghe98.skein.platform.ProjectIconBitmapCache
import io.github.xinghe98.skein.platform.WorkspaceImageBitmapCache
import io.github.xinghe98.skein.platform.createPlatformLiveClient
import io.github.xinghe98.skein.platform.currentEpochMillis
import io.github.xinghe98.skein.platform.currentIsoTimestamp
import io.github.xinghe98.skein.platform.currentTimezoneOffsetMinutes
import io.github.xinghe98.skein.platform.isImageContextAttachment
import io.github.xinghe98.skein.platform.platformIoDispatcher
import io.github.xinghe98.skein.platform.preCacheOptimisticImageAttachments
import io.github.xinghe98.skein.platform.randomUuidString
import io.github.xinghe98.skein.ui.clearAllMobileUiCaches
import io.github.xinghe98.skein.protocol.ATTENTION_CHATTY_WINDOW_MS
import io.github.xinghe98.skein.protocol.ATTENTION_ESCALATE_NUDGE_MS
import io.github.xinghe98.skein.protocol.ATTENTION_ESCALATE_RING_MS
import io.github.xinghe98.skein.protocol.ATTENTION_QUIET_WINDOW_MS
import io.github.xinghe98.skein.protocol.ATTENTION_READ_DWELL_MS
import io.github.xinghe98.skein.protocol.ActiveSubagentItem
import io.github.xinghe98.skein.protocol.ActivityItem
import io.github.xinghe98.skein.protocol.ActivitySummary
import io.github.xinghe98.skein.protocol.ActivitySummaryFallback
import io.github.xinghe98.skein.protocol.AppUpdateCheckResult
import io.github.xinghe98.skein.protocol.AppUpdateDownloadState
import io.github.xinghe98.skein.protocol.AppUpdateRelease
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.AttentionBucketsDto
import io.github.xinghe98.skein.protocol.BranchRef
import io.github.xinghe98.skein.protocol.BrowseProjectDirsResult
import io.github.xinghe98.skein.protocol.ComposerDraft
import io.github.xinghe98.skein.protocol.ContextAttachment
import io.github.xinghe98.skein.protocol.EscalationTier
import io.github.xinghe98.skein.protocol.GitUrlSupport
import io.github.xinghe98.skein.protocol.PersistedComposerDrafts
import io.github.xinghe98.skein.protocol.PersistedNewSessionDraft
import io.github.xinghe98.skein.protocol.decodeComposerDrafts
import io.github.xinghe98.skein.protocol.draftProjectStorageKey
import io.github.xinghe98.skein.protocol.encodeComposerDrafts
import io.github.xinghe98.skein.protocol.evaluateEscalationTier
import io.github.xinghe98.skein.protocol.formatElapsedCompact
import io.github.xinghe98.skein.protocol.hasComposerDraftContent
import io.github.xinghe98.skein.protocol.recordAttentionPing
import io.github.xinghe98.skein.protocol.shouldSuppressDoneInSight
import io.github.xinghe98.skein.protocol.ContextHandoffPacket
import io.github.xinghe98.skein.protocol.DiffFileStat
import io.github.xinghe98.skein.protocol.DiffUpdatedPayload
import io.github.xinghe98.skein.protocol.FileOverlap
import io.github.xinghe98.skein.protocol.HarnessUpgradeResult
import io.github.xinghe98.skein.protocol.HarnessUpgradeState
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.HostState
import io.github.xinghe98.skein.protocol.InlineAnnotation
import io.github.xinghe98.skein.protocol.LiveActivitySnapshotDto
import io.github.xinghe98.skein.protocol.MarkdownTableDto
import io.github.xinghe98.skein.protocol.MemoryRecord
import io.github.xinghe98.skein.protocol.MergeValidationResultDto
import io.github.xinghe98.skein.protocol.ModelRoleConfig
import io.github.xinghe98.skein.protocol.OfficeToolchainReport
import io.github.xinghe98.skein.protocol.OrderedDiffFile
import io.github.xinghe98.skein.protocol.OutlineHeadingDto
import io.github.xinghe98.skein.protocol.PairedClient
import io.github.xinghe98.skein.protocol.PairingBundle
import io.github.xinghe98.skein.protocol.ParentActiveSubagentRollup
import io.github.xinghe98.skein.protocol.ParsedDiffFile
import io.github.xinghe98.skein.protocol.PeerMessage
import io.github.xinghe98.skein.protocol.PeerPolicy
import io.github.xinghe98.skein.protocol.PeerPresence
import io.github.xinghe98.skein.protocol.PlanStep
import io.github.xinghe98.skein.protocol.Project
import io.github.xinghe98.skein.protocol.ProjectBrowseRoot
import io.github.xinghe98.skein.protocol.ProjectDirEntry
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.PtyOutputEvent
import io.github.xinghe98.skein.protocol.PushStatusResultDto
import io.github.xinghe98.skein.protocol.QuestionAnswer
import io.github.xinghe98.skein.protocol.RPCError
import io.github.xinghe98.skein.protocol.RankedFileCandidateDto
import io.github.xinghe98.skein.protocol.RegisterPushDeviceParamsDto
import io.github.xinghe98.skein.protocol.ResolvedModelRole
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.SessionErrorPayload
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.SidebarGroup
import io.github.xinghe98.skein.protocol.SidebarGroupingFallback
import io.github.xinghe98.skein.protocol.SlashCommand
import io.github.xinghe98.skein.protocol.StateSnapshot
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.TimelineRenderItemDto
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.protocol.UsageQuotasParams
import io.github.xinghe98.skein.protocol.UsageQuotasResult
import io.github.xinghe98.skein.protocol.UsageSummaryParams
import io.github.xinghe98.skein.protocol.UsageSummaryResult
import io.github.xinghe98.skein.protocol.WorkLogPayload
import io.github.xinghe98.skein.protocol.WorkspaceArtifactsResult
import io.github.xinghe98.skein.protocol.WorkspaceBackupEntry
import io.github.xinghe98.skein.protocol.WorkspaceReadFileResult
import io.github.xinghe98.skein.protocol.WorkspaceTablePreview
import io.github.xinghe98.skein.protocol.WorktreeInfo
import io.github.xinghe98.skein.protocol.buildActiveSubagentsByParent
import io.github.xinghe98.skein.protocol.compareAppSemverStrings
import io.github.xinghe98.skein.protocol.isNewerAppUpdate
import io.github.xinghe98.skein.protocol.isSessionEffectivelyRunning
import io.github.xinghe98.skein.protocol.mergeUsageQuotas
import io.github.xinghe98.skein.protocol.normalizeSha256Hex
import io.github.xinghe98.skein.protocol.rollupParentActiveSubagents
import io.github.xinghe98.skein.security.TokenStore
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineExceptionHandler
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.encodeToJsonElement

enum class MainTab {
    SESSIONS,
    HOSTS,
    USAGE,
    SETTINGS,
}

enum class SettingsCategory(val slug: String) {
    APPEARANCE("appearance"),
    NOTIFICATIONS("notifications"),
    GENERAL("general"),
    MODEL_ROLES("roles"),
    HARNESSES("harnesses"),
    COLLABORATION("collaboration"),
    PROJECTS("projects"),
    HOSTS("hosts"),
    TROUBLESHOOTING("troubleshooting"),
    ABOUT("about"),
    ;

    companion object {
        fun fromSlug(raw: String): SettingsCategory? =
            entries.firstOrNull { it.slug.equals(raw.trim(), ignoreCase = true) }
    }
}

sealed class DetailRoute {
    data class ThreadTimeline(val sessionId: String) : DetailRoute()
    data object QrPairing : DetailRoute()
    data object Approvals : DetailRoute()
    data object ArchivedSessions : DetailRoute()
    data class SettingsCategoryDetail(val category: SettingsCategory) : DetailRoute()
}

enum class SessionFilter {
    ALL,
    NEEDS_APPROVAL,
    RUNNING,
    IDLE,
}

internal fun matchesSessionFilter(
    session: Session,
    filter: SessionFilter,
    timeline: SessionTimeline? = null,
    activeSubagentRollup: ParentActiveSubagentRollup = ParentActiveSubagentRollup(),
): Boolean {
    val hasSubagentApproval = !session.archived && activeSubagentRollup.waitingApproval
    val hasActiveSubagents = !session.archived && activeSubagentRollup.count > 0
    val ownRunning = isSessionEffectivelyRunning(session, timeline)
    val ownNeedsApproval = session.status == ProtocolConstants.SESSION_WAITING_APPROVAL ||
        session.unreadApprovals > 0 ||
        session.status == ProtocolConstants.SESSION_ERROR
    val effectiveNeedsApproval = ownNeedsApproval || hasSubagentApproval
    val effectiveRunning = !effectiveNeedsApproval &&
        session.status != ProtocolConstants.SESSION_STOPPED &&
        (ownRunning || hasActiveSubagents)
    return when (filter) {
        SessionFilter.ALL -> true
        SessionFilter.NEEDS_APPROVAL -> effectiveNeedsApproval
        SessionFilter.RUNNING -> effectiveRunning
        SessionFilter.IDLE ->
            !effectiveRunning &&
                !hasSubagentApproval &&
                (session.status == ProtocolConstants.SESSION_IDLE ||
                    session.status == ProtocolConstants.SESSION_STOPPED)
    }
}

private const val MAX_AUTO_TITLE_CJK_RUNES = 24
private const val MAX_AUTO_TITLE_LATIN_RUNES = 48

private val autoTitleXmlContextTags = listOf(
    "context_attachment",
    "skein_workspace_peers",
    "skein_mentioned_session",
)

private val autoTitleWhitespaceRegex = Regex("\\s+")

/**
 * Pure Layer 1 parity helper mirroring `pkg/protocol.DeriveSessionAutoTitle`.
 * Derives a clean, concise, locale-aware initial session title from the user prompt
 * and optional context attachments.
 */
internal fun deriveInitialSessionTitle(
    prompt: String,
    attachments: List<ContextAttachment>,
    localeTag: String,
): String {
    val isZh = isChineseAutoTitleLocale(localeTag)
    val cleaned = cleanPromptForAutoTitle(prompt)
    if (cleaned.isNotEmpty()) {
        return truncateAutoTitle(cleaned)
    }

    var firstFile = ""
    var hasSession = false
    for (att in attachments) {
        val kind = att.kind.trim().lowercase()
        if (kind == ProtocolConstants.ATTACHMENT_SESSION) {
            hasSession = true
            continue
        }
        if (kind == "peer_awareness") {
            continue
        }
        val path = att.path.trim()
        if (path.isNotEmpty() && firstFile.isEmpty()) {
            val normalizedPath = path.replace('\\', '/').trimEnd('/')
            val base = normalizedPath.substringAfterLast('/').trim()
            if (base.isNotEmpty() && base != "." && base != "/") {
                firstFile = base
            }
        }
    }

    if (firstFile.isNotEmpty()) {
        return truncateAutoTitle(if (isZh) "查看 $firstFile" else "Inspect $firstFile")
    }
    if (hasSession) {
        return if (isZh) "协同会话" else "Peer Session"
    }
    if (attachments.isNotEmpty()) {
        return if (isZh) "附件分析" else "Attachment Analysis"
    }
    return if (isZh) "新建会话" else "New Thread"
}

private fun isChineseAutoTitleLocale(raw: String): Boolean {
    val normalized = raw.trim()
        .substringBefore('.')
        .substringBefore('@')
        .trim()
        .replace('_', '-')
        .lowercase()
    return normalized == "zh" || normalized.startsWith("zh-")
}

private fun containsCjkHan(text: String): Boolean =
    text.any { ch ->
        ch in '\u4E00'..'\u9FFF' ||
            ch in '\u3400'..'\u4DBF' ||
            ch in '\uF900'..'\uFAFF'
    }

private fun cleanPromptForAutoTitle(raw: String): String {
    val normalized = stripAutoTitleXmlContextBlocks(
        raw.replace("\r\n", "\n").replace("\r", "\n"),
    )

    var firstLine = ""
    var inFence = false
    for (line in normalized.split('\n')) {
        val trimmed = line.trim()
        if (trimmed.startsWith("```") || trimmed.startsWith("~~~")) {
            inFence = !inFence
            continue
        }
        if (inFence || trimmed.isEmpty()) {
            continue
        }
        firstLine = trimmed
        break
    }
    if (firstLine.isEmpty()) return ""

    firstLine = stripAutoTitleMarkdownLinks(firstLine)
    while (true) {
        val trimmed = firstLine.trim()
        when {
            trimmed.startsWith("#") -> {
                val rest = trimmed.trimStart('#')
                if (rest.startsWith(" ") || rest.startsWith("\t")) {
                    firstLine = rest.trim()
                    continue
                }
            }
            trimmed.startsWith(">") -> {
                firstLine = trimmed.removePrefix(">").trim()
                continue
            }
            trimmed.startsWith("- ") || trimmed.startsWith("* ") || trimmed.startsWith("+ ") -> {
                firstLine = trimmed.substring(2).trim()
                continue
            }
        }
        firstLine = trimmed
        break
    }

    firstLine = firstLine
        .replace("`", "")
        .replace("**", "")
        .replace("__", "")
        .replace("~~", "")

    val collapsed = firstLine.trim().replace(autoTitleWhitespaceRegex, " ")
    if (collapsed.isEmpty()) return ""

    val sentence = firstMeaningfulAutoTitleSentence(collapsed)
    return sentence.ifEmpty { collapsed }.trim()
}

private fun stripAutoTitleXmlContextBlocks(raw: String): String {
    var s = raw
    for (tag in autoTitleXmlContextTags) {
        val openPrefix = "<$tag"
        val closeTag = "</$tag>"
        while (true) {
            val start = s.indexOf(openPrefix)
            if (start < 0) break
            val endPos = s.indexOf(closeTag, startIndex = start)
            if (endPos < 0) break
            s = s.substring(0, start) + " " + s.substring(endPos + closeTag.length)
        }
    }
    return s
}

private fun stripAutoTitleMarkdownLinks(s: String): String {
    if (!s.contains("](")) return s
    val out = StringBuilder(s.length)
    var i = 0
    while (i < s.length) {
        if (s[i] == '[') {
            val closeBr = s.indexOf(']', startIndex = i + 1)
            if (closeBr > i + 1 && closeBr + 1 < s.length && s[closeBr + 1] == '(') {
                val closeParen = findAutoTitleMatchingParen(s, closeBr + 1)
                if (closeParen > closeBr + 1) {
                    out.append(s, i + 1, closeBr)
                    i = closeParen + 1
                    continue
                }
            }
        }
        out.append(s[i])
        i++
    }
    return out.toString()
}

private fun findAutoTitleMatchingParen(s: String, openIdx: Int): Int {
    var depth = 0
    for (i in openIdx until s.length) {
        when (s[i]) {
            '(' -> depth++
            ')' -> {
                depth--
                if (depth == 0) return i
            }
        }
    }
    return -1
}

private fun firstMeaningfulAutoTitleSentence(s: String): String {
    val minRunes = if (containsCjkHan(s)) 8 else 16
    var runeCount = 0
    var i = 0
    while (i < s.length) {
        val ch = s[i]
        val step = if (ch.isHighSurrogate() && i + 1 < s.length && s[i + 1].isLowSurrogate()) 2 else 1
        runeCount++
        if (runeCount >= minRunes && step == 1) {
            when (ch) {
                '。', '！', '？', '；' -> return s.substring(0, i).trim()
                '.', '!', '?' -> {
                    if (i + 1 < s.length && s[i + 1] == ' ') {
                        return s.substring(0, i).trim()
                    }
                }
            }
        }
        i += step
    }
    return s
}

private fun takeAutoTitleCodePoints(s: String, limit: Int): Pair<String, Boolean> {
    var count = 0
    var i = 0
    while (i < s.length) {
        if (count == limit) {
            return s.substring(0, i) to true
        }
        val step = if (s[i].isHighSurrogate() && i + 1 < s.length && s[i + 1].isLowSurrogate()) 2 else 1
        i += step
        count++
    }
    return s to false
}

private fun truncateAutoTitle(raw: String): String {
    val s = raw.trim()
    if (s.isEmpty()) return ""
    val hasHan = containsCjkHan(s)
    val limit = if (hasHan) MAX_AUTO_TITLE_CJK_RUNES else MAX_AUTO_TITLE_LATIN_RUNES
    val (prefix, truncated) = takeAutoTitleCodePoints(s, limit)
    if (!truncated) return s

    var cut = prefix
    if (!hasHan) {
        val minBoundary = prefix.length / 2
        val lastSpace = prefix.lastIndexOf(' ')
        if (lastSpace >= minBoundary) {
            cut = prefix.substring(0, lastSpace)
        }
    }
    val trimmed = cut.trimEnd(' ', '\t', ',', '，', '、', ';', '；', ':', '：', '-', '—')
    val finalBase = trimmed.ifEmpty { prefix }
    return "$finalBase…"
}

enum class SkeinThemeId(val id: String) {
    SKEIN_DARK("skein_dark"),
    EVERFOREST("everforest"),
    GRUVBOX("gruvbox"),
    SKEIN_LIGHT("skein_light"),
    DUSK_DARK("dusk_dark"),
    DUSK_LIGHT("dusk_light");

    companion object {
        fun fromId(raw: String?): SkeinThemeId =
            entries.firstOrNull { it.id == raw } ?: DUSK_LIGHT
    }
}

enum class AppLanguage(val tag: String) {
    AUTO("auto"),
    EN_US("en-US"),
    ZH_CN("zh-CN");

    companion object {
        fun fromTag(raw: String?): AppLanguage =
            entries.firstOrNull { it.tag.equals(raw, ignoreCase = true) } ?: AUTO
    }
}

enum class SidebarViewMode(val id: String) {
    ATTENTION("attention"),
    PROJECTS("projects");

    companion object {
        fun fromId(raw: String?): SidebarViewMode =
            entries.firstOrNull { it.id.equals(raw, ignoreCase = true) } ?: PROJECTS

        fun fromGroupMode(mode: SessionGroupMode): SidebarViewMode =
            if (mode == SessionGroupMode.ATTENTION) ATTENTION else PROJECTS
    }
}

enum class DiffOrderMode(val id: String) {
    SMART("smart"),
    ALPHA("alpha");

    companion object {
        fun fromId(raw: String?): DiffOrderMode =
            entries.firstOrNull { it.id.equals(raw, ignoreCase = true) } ?: SMART
    }
}

enum class ApprovalPolicyMode(val id: String) {
    BOUNDARY("boundary"),
    ASK_ALL("ask_all");

    companion object {
        fun fromId(raw: String?): ApprovalPolicyMode =
            entries.firstOrNull { it.id.equals(raw, ignoreCase = true) } ?: BOUNDARY
    }
}

data class DraftSessionState(
    val hostId: String = "",
    val projectId: String = "",
    val worktreeId: String = "",
    val branch: String = "",
    val baseBranch: String = "",
    val createWorktree: Boolean = false,
    val harness: String = ProtocolConstants.HARNESS_CODEX,
    val model: String = "",
    val reasoningEffort: String = "",
    val accessMode: String = ProtocolConstants.ACCESS_FULL_AUTO,
    val nonPlanAccessMode: String = ProtocolConstants.ACCESS_FULL_AUTO,
    val prompt: String = "",
    val attachments: List<ContextAttachment> = emptyList(),
    val isSubmitting: Boolean = false,
    val submissionId: Long = 0L,
)

data class ActivePtyState(
    val ptyId: String,
    val hostId: String,
    val worktreeId: String = "",
    val cwd: String = "",
    val closed: Boolean = false,
    val closeError: String = "",
)

data class SecurityBlockingAlert(
    val hostId: String,
    val hostName: String,
    val errorCode: String,
    val expectedFingerprint: String,
    val actualFingerprint: String,
) {
    val isRelayAuthFailure: Boolean
        get() = errorCode == ProtocolConstants.ERR_RELAY_E2EE_AUTH_FAILED
}

data class PairingDraftState(
    val rawInput: String = "",
    val previewBundle: PairingBundle? = null,
    val isShortCodeHint: Boolean = false,
    val parseError: UiMessageSpec? = null,
    val expiresAtEpochMs: Long = 0L,
    val remainingSeconds: Long = 0L,
    val isExpired: Boolean = false,
    val isPairingInFlight: Boolean = false,
)

data class AppUpdateUiState(
    val availableHostId: String = "",
    val availableHostName: String = "",
    val availableRelease: AppUpdateRelease? = null,
    val hostedReleasesCount: Int = 0,
    val updatesDir: String = "",
    val updatesUrl: String = "",
    val checking: Boolean = false,
    val upToDateFeedback: Boolean = false,
    val dismissedReleaseId: String = "",
    val download: AppUpdateDownloadState = AppUpdateDownloadState(),
    val needsInstallPermission: Boolean = false,
    val signingCertMismatch: Boolean = false,
    val errorMessage: UiMessageSpec? = null,
) {
    val isUpdateAvailable: Boolean
        get() = availableRelease != null

    val isDownloadingOrVerifying: Boolean
        get() = download.phase == ProtocolConstants.UPDATE_PHASE_DOWNLOADING ||
            download.phase == ProtocolConstants.UPDATE_PHASE_VERIFYING

    val isDownloadReady: Boolean
        get() = download.phase == ProtocolConstants.UPDATE_PHASE_READY &&
            download.localPath.isNotBlank() &&
            (availableRelease == null || download.releaseId.isBlank() || download.releaseId == availableRelease.releaseId)

    val downloadProgressFraction: Float?
        get() = if (download.totalBytes > 0L) {
            (download.downloadedBytes.toFloat() / download.totalBytes.toFloat()).coerceIn(0f, 1f)
        } else {
            null
        }

    val shouldShowBanner: Boolean
        get() = availableRelease != null &&
            (availableRelease.releaseId != dismissedReleaseId ||
                download.phase in BANNER_PINNED_PHASES)

    companion object {
        private val BANNER_PINNED_PHASES = setOf(
            ProtocolConstants.UPDATE_PHASE_DOWNLOADING,
            ProtocolConstants.UPDATE_PHASE_VERIFYING,
            ProtocolConstants.UPDATE_PHASE_READY,
            ProtocolConstants.UPDATE_PHASE_FAILED,
        )
    }
}

private const val DEFAULT_PROJECT_BROWSE_LIMIT = 300

data class HarnessUpgradeBusyPrompt(
    val hostId: String,
    val harness: String = "",
    val activeSessions: Int = 1,
)

data class ProjectDirBrowserState(
    val visible: Boolean = false,
    val hostId: String = "",
    val currentPath: String = "",
    val parentPath: String = "",
    val pathSep: String = "/",
    val homePath: String = "",
    val roots: List<ProjectBrowseRoot> = emptyList(),
    val entries: List<ProjectDirEntry> = emptyList(),
    val truncated: Boolean = false,
    val includeHidden: Boolean = false,
    val filterQuery: String = "",
    val isLoading: Boolean = false,
    val errorMessage: String = "",
    val isUnsupported: Boolean = false,
)

data class SessionsScrollPosition(
    val firstVisibleItemIndex: Int = 0,
    val firstVisibleItemScrollOffset: Int = 0,
)

data class SkeinUiState(
    val currentTab: MainTab = MainTab.SESSIONS,
    val detailRoute: DetailRoute? = null,
    val lastSettingsCategory: SettingsCategory = SettingsCategory.APPEARANCE,
    val returnSettingsCategoryAfterPairing: SettingsCategory? = null,
    val hosts: List<HostState> = emptyList(),
    val projects: List<Project> = emptyList(),
    val sessions: List<Session> = emptyList(),
    val archivedSessions: List<Session> = emptyList(),
    val archivedSessionsLoading: Boolean = false,
    val timelines: Map<String, SessionTimeline> = emptyMap(),
    val dismissedSessionErrorKeys: Map<String, String> = emptyMap(),
    val digests: Map<String, SessionDigest> = emptyMap(),
    val approvals: List<ApprovalRequest> = emptyList(),
    val sessionFilter: SessionFilter = SessionFilter.ALL,
    val securityAlert: SecurityBlockingAlert? = null,
    val pairingDraft: PairingDraftState = PairingDraftState(),
    val theme: SkeinThemeId = SkeinThemeId.DUSK_LIGHT,
    val language: AppLanguage = AppLanguage.AUTO,
    val demoMode: Boolean = false,
    val schemaVersion: String = ProtocolConstants.SCHEMA_VERSION,
    val bannerMessage: UiMessageSpec? = null,
    val toasts: List<SkeinToastItem> = emptyList(),
    val groupMode: SessionGroupMode = SessionGroupMode.PROJECTS,
    val sortOrder: SessionSortOrder = SessionSortOrder.UPDATED,
    val selectedHostFilterId: String = "",
    val collapsedGroupKeys: Set<String> = emptySet(),
    val groupedSessions: List<SidebarGroup> = emptyList(),
    val sessionsScrollPosition: SessionsScrollPosition = SessionsScrollPosition(),
    val sidebarView: SidebarViewMode = SidebarViewMode.fromGroupMode(groupMode),
    val insetCards: Boolean = true,
    val diffOrder: DiffOrderMode = DiffOrderMode.SMART,
    val showArchivedSessions: Boolean = false,
    val worktrees: Map<String, List<WorktreeInfo>> = emptyMap(),
    val branches: Map<String, List<BranchRef>> = emptyMap(),
    val worktreeFiles: Map<String, List<String>> = emptyMap(),
    val sessionCommands: Map<String, List<SlashCommand>> = emptyMap(),
    val diffs: Map<String, DiffUpdatedPayload> = emptyMap(),
    val plans: Map<String, List<PlanStep>> = emptyMap(),
    val peerOverlaps: Map<String, List<FileOverlap>> = emptyMap(),
    val peerPresences: Map<String, PeerPresence> = emptyMap(),
    val peerPolicies: Map<String, PeerPolicy> = emptyMap(),
    val pairedClientsByHost: Map<String, List<PairedClient>> = emptyMap(),
    val activePairInvite: PairingBundle? = null,
    val pairInviteRemainingSec: Long = 0L,
    val draftSession: DraftSessionState? = null,
    val sessionDrafts: Map<String, ComposerDraft> = emptyMap(),
    val draftDiscardSeqBySession: Map<String, Long> = emptyMap(),
    val newSessionDrafts: Map<String, DraftSessionState> = emptyMap(),
    val pendingAnnotationsBySession: Map<String, List<InlineAnnotation>> = emptyMap(),
    val nonPlanAccessModeBySession: Map<String, String> = emptyMap(),
    val activePty: ActivePtyState? = null,
    val quickPickerOpen: Boolean = false,
    val newSessionProjectPickerOpen: Boolean = false,
    val projectOpenModalVisible: Boolean = false,
    val projectOpenInFlight: Boolean = false,
    val projectOpenCloning: Boolean = false,
    val projectOpenError: UiMessageSpec? = null,
    val preselectedProjectHostId: String = "",
    val projectModalDismissedEmpty: Boolean = false,
    val projectDirBrowser: ProjectDirBrowserState = ProjectDirBrowserState(),
    val defaultHarness: String = ProtocolConstants.HARNESS_CODEX,
    val defaultAccessMode: String = ProtocolConstants.ACCESS_FULL_AUTO,
    val approvalPolicy: ApprovalPolicyMode = ApprovalPolicyMode.BOUNDARY,
    val starredModels: Set<String> = emptySet(),
    val soundPrefs: NotificationSoundPrefs = NotificationSoundPrefs(),
    val liveUpdatesEnabled: Boolean = true,
    val notificationPrefs: MobileNotificationPrefs = MobileNotificationPrefs(),
    val autoSummonPeek: Boolean = false,
    val doneInSightQuiet: Boolean = true,
    val waitingEscalationEnabled: Boolean = true,
    val chattyMuteSuggestionEnabled: Boolean = true,
    val peekSheetOpen: Boolean = false,
    val peekIndex: Int = 0,
    val deferredApprovalIds: Set<String> = emptySet(),
    val escalatedApprovalTiers: Map<String, EscalationTier> = emptyMap(),
    val pushTokens: PlatformPushTokens = PlatformPushTokens(),
    val pushStatusByHost: Map<String, PushStatusResultDto> = emptyMap(),
    val commitConflictFiles: List<String> = emptyList(),
    val handoffPreview: ContextHandoffPacket? = null,
    val memoriesByProject: Map<String, List<MemoryRecord>> = emptyMap(),
    val liveActivitySnapshot: LiveActivitySnapshotDto = LiveActivitySnapshotDto(),
    val refreshingModelKeys: Set<String> = emptySet(),
    val modelRefreshError: UiMessageSpec? = null,
    val modelSwitchInFlight: Boolean = false,
    val modelSwitchError: UiMessageSpec? = null,
    val modelSwitchCompletedSeq: Long = 0L,
    val modelSwitchLastEffortsCount: Int = 0,
    val modelRolesLoadingHosts: Set<String> = emptySet(),
    val modelRolesSaving: Boolean = false,
    val modelRolesError: UiMessageSpec? = null,
    val selectedHarnessesHostId: String = "",
    val harnessesCheckBusy: Boolean = false,
    val harnessUpgradeError: String? = null,
    val harnessUpgradeBusyPrompt: HarnessUpgradeBusyPrompt? = null,
    val worktreeMoveInFlight: Boolean = false,
    val worktreeMoveCreating: Boolean = false,
    val worktreeMoveTargetBranch: String = "",
    val worktreeMoveError: UiMessageSpec? = null,
    val worktreeMoveCompletedSeq: Long = 0L,
    val usageSummary: UsageSummaryResult? = null,
    val usageRange: String = ProtocolConstants.USAGE_RANGE_30D,
    val usageHarnessFilter: String = "",
    val usageHostFilter: String = "",
    val usageChartMetric: String = "tokens",
    val usageLoading: Boolean = false,
    val usageError: String? = null,
    val usageQuotas: UsageQuotasResult? = null,
    val usageQuotasLoading: Boolean = false,
    val usageQuotasError: String? = null,
    val usageQuotasDrawerOpen: Boolean = false,
    val artifactsByWorkspace: Map<String, WorkspaceArtifactsResult> = emptyMap(),
    val artifactsLoading: Boolean = false,
    val activeTablePreview: WorkspaceTablePreview? = null,
    val tablePreviewLoading: Boolean = false,
    val tablePreviewError: String? = null,
    val backupsByWorkspace: Map<String, List<WorkspaceBackupEntry>> = emptyMap(),
    val officeToolchainByHost: Map<String, OfficeToolchainReport> = emptyMap(),
    val officeToolchainLoading: Boolean = false,
    val wideReadingMode: Boolean = false,
    val appUpdate: AppUpdateUiState = AppUpdateUiState(),
    val retryingHostAttempts: Map<String, Int> = emptyMap(),
    val connectionFailedHostIds: Set<String> = emptySet(),
) {
    val syncingHosts: List<HostState>
        get() = hosts.filter { it.isSyncing }

    val isAnyHostSyncing: Boolean
        get() = syncingHosts.isNotEmpty()

    val connectingHosts: List<HostState>
        get() = hosts.filter { it.isConnectingOrSyncing }

    val isAnyHostLive: Boolean
        get() = hosts.any { it.isLive }

    val failedConnectionHosts: List<HostState>
        get() = hosts.filter { !it.isLive && it.host.id in connectionFailedHostIds }

    /**
     * True while the app is actively attempting to connect/sync and has no live host yet.
     * Transport-level status only; UI surfaces remain visually unchanged during connect/retry
     * and only display disabled lockout styling once retries are exhausted ([isAppConnectionLocked]).
     */
    val isAppConnecting: Boolean
        get() = !demoMode && connectingHosts.isNotEmpty() && !isAnyHostLive

    /**
     * True only after host connection retries have been exhausted (5 failed retries) and no
     * live host is available. Controls the disabled/grayscale UI lockout surfaces while keeping
     * navigation tabs, host cards, and local app settings accessible for recovery.
     */
    val isAppConnectionLocked: Boolean
        get() = !demoMode && failedConnectionHosts.isNotEmpty() && !isAnyHostLive

    /**
     * True when the specific host [hostId] is currently dialing or catching up events.
     */
    fun isHostConnecting(hostId: String): Boolean {
        val trimmed = hostId.trim()
        if (trimmed.isEmpty()) return false
        return hosts.any { it.host.id == trimmed && it.isConnectingOrSyncing }
    }

    /**
     * True when the specific host [hostId] has exhausted connection retries and is not live.
     */
    fun isHostConnectionLocked(hostId: String): Boolean {
        val trimmed = hostId.trim()
        if (trimmed.isEmpty() || demoMode) return false
        return hosts.any { it.host.id == trimmed && !it.isLive && trimmed in connectionFailedHostIds }
    }

    /**
     * Host currently targeted by the Settings Peer Collaboration Policy rows.
     * Prefers a live/ready host so multi-host setups remain editable while another host is offline.
     */
    val settingsPeerTargetHost: HostState?
        get() = hosts.firstOrNull { it.isLive }
            ?: hosts.firstOrNull { it.host.connected && !it.isConnectingOrSyncing && it.host.id !in connectionFailedHostIds }
            ?: hosts.firstOrNull { !it.isConnectingOrSyncing && it.host.id !in connectionFailedHostIds }
            ?: hosts.firstOrNull()

    /**
     * True when Settings Peer Collaboration Policy rows are locked because their target host
     * failed all connection retries, or because connection retries are exhausted with no live host.
     */
    val isSettingsPeerPolicyLocked: Boolean
        get() = !demoMode && (
            settingsPeerTargetHost?.let { !it.isLive && it.host.id in connectionFailedHostIds } == true ||
                (failedConnectionHosts.isNotEmpty() && !isAnyHostLive)
            )

    /**
     * True when Settings "Add Project" is locked because connection retries are exhausted
     * and no live host is available.
     */
    val isSettingsAddProjectLocked: Boolean
        get() = isAppConnectionLocked

    /**
     * True when Usage refresh controls are visually locked because the targeted host scope
     * has exhausted connection retries.
     */
    val isUsageRefreshLocked: Boolean
        get() {
            val hid = usageHostFilter.trim()
            return if (hid.isNotEmpty()) {
                isHostConnectionLocked(hid)
            } else {
                isAppConnectionLocked
            }
        }

    /**
     * Internal guard pausing background silent usage polling ticks while the target host scope
     * is dialing/syncing or has exhausted connection retries.
     */
    internal val isUsageSilentTickPaused: Boolean
        get() {
            val hid = usageHostFilter.trim()
            return isUsageRefreshLocked || if (hid.isNotEmpty()) {
                isHostConnecting(hid)
            } else {
                isAppConnecting
            }
        }

    val syncProgressLabelArg: String
        get() {
            val host = syncingHosts.firstOrNull() ?: return ""
            return host.host.name.trim().ifBlank { host.host.id }
        }

    val visibleSessions: List<Session>
        get() = sessions.filterNot { it.ephemeral || (!showArchivedSessions && it.archived) }

    val activeThreadSessionId: String?
        get() = (detailRoute as? DetailRoute.ThreadTimeline)?.sessionId

    val peekApprovalQueue: List<ApprovalRequest>
        get() {
            val nonDeferred = approvals.filterNot { it.approvalId in deferredApprovalIds }
            val activeSid = activeThreadSessionId?.trim().orEmpty()
            if (activeSid.isEmpty()) return nonDeferred
            val otherSession = nonDeferred.filter { it.sessionId != activeSid }
            val sameSession = nonDeferred.filter { it.sessionId == activeSid }
            return otherSession + sameSession
        }

    val otherSessionPendingApprovals: List<ApprovalRequest>
        get() {
            val activeSid = activeThreadSessionId?.trim().orEmpty()
            if (activeSid.isEmpty()) return emptyList()
            return approvals.filter { it.sessionId != activeSid && it.approvalId !in deferredApprovalIds }
        }

    fun activeSubagentsByParent(): Map<String, List<ActiveSubagentItem>> =
        buildActiveSubagentsByParent(sessions, timelines, approvals, peerPresences)

    val filteredSessions: List<Session>
        get() {
            val activeSubs = activeSubagentsByParent()
            return visibleSessions.filter { s ->
                matchesSessionFilter(
                    session = s,
                    filter = sessionFilter,
                    timeline = timelines[s.id],
                    activeSubagentRollup = rollupParentActiveSubagents(activeSubs, s.id),
                )
            }
        }

    val needsYouSessions: List<Session>
        get() {
            val activeSubs = activeSubagentsByParent()
            return visibleSessions.filter { s ->
                val rollup = rollupParentActiveSubagents(activeSubs, s.id)
                s.status == ProtocolConstants.SESSION_WAITING_APPROVAL ||
                    s.unreadApprovals > 0 ||
                    s.status == ProtocolConstants.SESSION_ERROR ||
                    (!s.archived && rollup.waitingApproval)
            }
        }

    val workingSessions: List<Session>
        get() {
            val activeSubs = activeSubagentsByParent()
            return visibleSessions.filter { s ->
                val rollup = rollupParentActiveSubagents(activeSubs, s.id)
                val ownNeedsApproval = s.status == ProtocolConstants.SESSION_WAITING_APPROVAL ||
                    s.unreadApprovals > 0 ||
                    s.status == ProtocolConstants.SESSION_ERROR
                !ownNeedsApproval &&
                    !rollup.waitingApproval &&
                    s.status != ProtocolConstants.SESSION_STOPPED &&
                    (isSessionEffectivelyRunning(s, timelines[s.id]) || (!s.archived && rollup.count > 0))
            }
        }

    val settledSessions: List<Session>
        get() {
            val activeSubs = activeSubagentsByParent()
            return visibleSessions.filter { s ->
                val rollup = rollupParentActiveSubagents(activeSubs, s.id)
                !isSessionEffectivelyRunning(s, timelines[s.id]) &&
                    s.status != ProtocolConstants.SESSION_WAITING_APPROVAL &&
                    s.status != ProtocolConstants.SESSION_ERROR &&
                    s.unreadApprovals == 0 &&
                    rollup.count == 0
            }
        }

    fun findSession(sessionId: String): Session? =
        sessions.firstOrNull { it.id == sessionId }
            ?: archivedSessions.firstOrNull { it.id == sessionId }

    fun worktreeForSession(sessionId: String): WorktreeInfo? {
        val sess = findSession(sessionId) ?: return null
        if (sess.worktreeId.isBlank()) return null
        return worktrees[sess.projectId]?.firstOrNull { it.id == sess.worktreeId }
            ?: worktrees.values.flatten().firstOrNull { it.id == sess.worktreeId }
    }

    fun isGitProject(projectId: String): Boolean {
        if (projectId.isBlank()) return true
        return projects.firstOrNull { it.id == projectId }?.isGit != false
    }

    fun isGitSession(sessionId: String): Boolean {
        val sess = findSession(sessionId) ?: return true
        return isGitProject(sess.projectId)
    }

    fun isGitWorktree(worktreeId: String): Boolean {
        val trimmed = worktreeId.trim()
        if (trimmed.isEmpty()) return true
        worktrees.entries.firstOrNull { (_, list) -> list.any { it.id == trimmed } }
            ?.let { return isGitProject(it.key) }
        val sess = sessions.firstOrNull { it.worktreeId == trimmed }
            ?: archivedSessions.firstOrNull { it.worktreeId == trimmed }
            ?: findSession(trimmed)
        if (sess != null) return isGitProject(sess.projectId)
        return true
    }

    fun diffForSession(sessionId: String): DiffUpdatedPayload? {
        if (!isGitSession(sessionId)) return null
        val sess = findSession(sessionId) ?: return null
        if (sess.worktreeId.isNotBlank()) {
            diffs[sess.worktreeId]?.let { return it }
            diffs.values.firstOrNull { it.worktreeId == sess.worktreeId }?.let { return it }
        }
        return diffs[sessionId]
    }

    fun overlapsForSession(sessionId: String): List<FileOverlap> {
        val sess = findSession(sessionId)
        val candidates = if (sess != null && sess.projectId.isNotBlank()) {
            peerOverlaps[sess.projectId].orEmpty()
        } else {
            peerOverlaps.values.flatten()
        }
        return candidates.filter { sessionId in it.sessionIds }
    }

    fun effectivePeerPolicy(hostId: String, projectId: String = ""): PeerPolicy {
        if (projectId.isNotBlank()) {
            peerPolicies[projectId]?.let { return it }
        }
        if (hostId.isNotBlank()) {
            peerPolicies[hostId]?.let { return it }
        }
        return PeerPolicy()
    }

    fun resolveHostState(preferredHostId: String): HostState? {
        val trimmed = preferredHostId.trim()
        if (trimmed.isNotEmpty()) {
            hosts.firstOrNull { it.host.id == trimmed }?.let { return it }
        }
        if (hosts.size == 1) return hosts.first()
        return hosts.firstOrNull { it.isLive } ?: hosts.firstOrNull()
    }

    fun resolveHostId(preferredHostId: String): String =
        resolveHostState(preferredHostId)?.host?.id ?: preferredHostId.trim()

    fun isRefreshingModels(hostId: String, harness: String = ""): Boolean {
        val resolved = resolveHostId(hostId)
        if (resolved.isBlank()) return false
        val normalizedHarness = harness.trim().lowercase()
        return "$resolved:" in refreshingModelKeys ||
            (normalizedHarness.isNotEmpty() && "$resolved:$normalizedHarness" in refreshingModelKeys)
    }

    fun isHostSyncingForSession(sessionId: String): Boolean {
        if (!isAnyHostSyncing) return false
        val sessionHostId = findSession(sessionId)?.hostId.orEmpty()
        return if (sessionHostId.isBlank()) {
            true
        } else {
            syncingHosts.any { it.host.id == sessionHostId } || isAnyHostSyncing
        }
    }

    fun toGroupingSnapshot(): StateSnapshot =
        StateSnapshot(
            hosts = hosts,
            projects = projects,
            worktrees = worktrees,
            sessions = sessions.associateBy { it.id },
            timelines = timelines,
            approvals = approvals.groupBy { it.sessionId },
            peerPresences = peerPresences,
        )

    fun artifactsForWorkspace(hostId: String, projectId: String, worktreeId: String): WorkspaceArtifactsResult? =
        artifactsByWorkspace[workspaceCacheKey(hostId, projectId, worktreeId)]

    fun backupsForWorkspace(hostId: String, projectId: String, worktreeId: String): List<WorkspaceBackupEntry> =
        backupsByWorkspace[workspaceCacheKey(hostId, projectId, worktreeId)].orEmpty()
}

fun workspaceCacheKey(hostId: String, projectId: String, worktreeId: String): String =
    "${hostId.trim()}|${projectId.trim()}|${worktreeId.trim()}"

interface AppPreferences {
    fun getThemeId(): SkeinThemeId
    fun setThemeId(theme: SkeinThemeId)
    fun getLanguage(): AppLanguage
    fun setLanguage(language: AppLanguage)
    fun isDemoMode(): Boolean
    fun setDemoMode(enabled: Boolean)
    fun getSessionGroupMode(): SessionGroupMode = SessionGroupMode.PROJECTS
    fun setSessionGroupMode(mode: SessionGroupMode) = Unit
    fun getSessionSortOrder(): SessionSortOrder = SessionSortOrder.UPDATED
    fun setSessionSortOrder(order: SessionSortOrder) = Unit
    fun getSidebarView(): SidebarViewMode = SidebarViewMode.fromGroupMode(getSessionGroupMode())
    fun setSidebarView(mode: SidebarViewMode) {
        setSessionGroupMode(if (mode == SidebarViewMode.ATTENTION) SessionGroupMode.ATTENTION else SessionGroupMode.PROJECTS)
    }
    fun isInsetCards(): Boolean = true
    fun setInsetCards(enabled: Boolean) = Unit
    fun getDiffOrder(): DiffOrderMode = DiffOrderMode.SMART
    fun setDiffOrder(mode: DiffOrderMode) = Unit
    fun getDefaultHarness(): String = ProtocolConstants.HARNESS_CODEX
    fun setDefaultHarness(harness: String) = Unit
    fun getDefaultAccessMode(): String = ProtocolConstants.ACCESS_FULL_AUTO
    fun setDefaultAccessMode(mode: String) = Unit
    fun getApprovalPolicy(): ApprovalPolicyMode = ApprovalPolicyMode.BOUNDARY
    fun setApprovalPolicy(mode: ApprovalPolicyMode) = Unit
    fun getStarredModels(): Set<String> = emptySet()
    fun setStarredModels(models: Set<String>) = Unit
    fun getSoundPrefs(): NotificationSoundPrefs = NotificationSoundPrefs()
    fun setSoundPrefs(prefs: NotificationSoundPrefs) = Unit
    fun isLiveUpdatesEnabled(): Boolean = true
    fun setLiveUpdatesEnabled(enabled: Boolean) = Unit
    fun getNotificationPrefs(): MobileNotificationPrefs = MobileNotificationPrefs()
    fun setNotificationPrefs(prefs: MobileNotificationPrefs) = Unit
    fun isAutoSummonPeek(): Boolean = false
    fun setAutoSummonPeek(enabled: Boolean) = Unit
    fun isDoneInSightQuiet(): Boolean = true
    fun setDoneInSightQuiet(enabled: Boolean) = Unit
    fun isWaitingEscalationEnabled(): Boolean = true
    fun setWaitingEscalationEnabled(enabled: Boolean) = Unit
    fun isChattyMuteSuggestionEnabled(): Boolean = true
    fun setChattyMuteSuggestionEnabled(enabled: Boolean) = Unit
    fun getComposerDraftsJson(): String = ""
    fun setComposerDraftsJson(raw: String) = Unit
    fun getOrCreateDeviceId(): String = "skein-mobile-default"
}

class InMemoryAppPreferences(
    private var theme: SkeinThemeId = SkeinThemeId.DUSK_LIGHT,
    private var language: AppLanguage = AppLanguage.AUTO,
    private var demoMode: Boolean = false,
    private var groupMode: SessionGroupMode = SessionGroupMode.PROJECTS,
    private var sortOrder: SessionSortOrder = SessionSortOrder.UPDATED,
    private var sidebarView: SidebarViewMode = SidebarViewMode.fromGroupMode(groupMode),
    private var insetCards: Boolean = true,
    private var diffOrder: DiffOrderMode = DiffOrderMode.SMART,
    private var defaultHarness: String = ProtocolConstants.HARNESS_CODEX,
    private var defaultAccessMode: String = ProtocolConstants.ACCESS_FULL_AUTO,
    private var approvalPolicy: ApprovalPolicyMode = ApprovalPolicyMode.BOUNDARY,
    private var starredModels: Set<String> = emptySet(),
    private var soundPrefs: NotificationSoundPrefs = NotificationSoundPrefs(),
    private var liveUpdatesEnabled: Boolean = true,
    private var notificationPrefs: MobileNotificationPrefs = MobileNotificationPrefs(),
    private var autoSummonPeek: Boolean = false,
    private var doneInSightQuiet: Boolean = true,
    private var waitingEscalationEnabled: Boolean = true,
    private var chattyMuteSuggestionEnabled: Boolean = true,
    private var composerDraftsJson: String = "",
    private var deviceId: String = "",
) : AppPreferences {
    override fun getThemeId(): SkeinThemeId = theme
    override fun setThemeId(theme: SkeinThemeId) {
        this.theme = theme
    }

    override fun getLanguage(): AppLanguage = language
    override fun setLanguage(language: AppLanguage) {
        this.language = language
    }

    override fun isDemoMode(): Boolean = demoMode
    override fun setDemoMode(enabled: Boolean) {
        this.demoMode = enabled
    }

    override fun getSessionGroupMode(): SessionGroupMode = groupMode
    override fun setSessionGroupMode(mode: SessionGroupMode) {
        this.groupMode = mode
        this.sidebarView = SidebarViewMode.fromGroupMode(mode)
    }

    override fun getSessionSortOrder(): SessionSortOrder = sortOrder
    override fun setSessionSortOrder(order: SessionSortOrder) {
        this.sortOrder = order
    }

    override fun getSidebarView(): SidebarViewMode = sidebarView
    override fun setSidebarView(mode: SidebarViewMode) {
        this.sidebarView = mode
        this.groupMode = if (mode == SidebarViewMode.ATTENTION) SessionGroupMode.ATTENTION else SessionGroupMode.PROJECTS
    }

    override fun isInsetCards(): Boolean = insetCards
    override fun setInsetCards(enabled: Boolean) {
        this.insetCards = enabled
    }

    override fun getDiffOrder(): DiffOrderMode = diffOrder
    override fun setDiffOrder(mode: DiffOrderMode) {
        this.diffOrder = mode
    }

    override fun getDefaultHarness(): String = defaultHarness
    override fun setDefaultHarness(harness: String) {
        this.defaultHarness = harness
    }

    override fun getDefaultAccessMode(): String = defaultAccessMode
    override fun setDefaultAccessMode(mode: String) {
        this.defaultAccessMode = mode
    }

    override fun getApprovalPolicy(): ApprovalPolicyMode = approvalPolicy
    override fun setApprovalPolicy(mode: ApprovalPolicyMode) {
        this.approvalPolicy = mode
    }

    override fun getStarredModels(): Set<String> = starredModels
    override fun setStarredModels(models: Set<String>) {
        this.starredModels = models.toSet()
    }

    override fun getSoundPrefs(): NotificationSoundPrefs = soundPrefs
    override fun setSoundPrefs(prefs: NotificationSoundPrefs) {
        this.soundPrefs = prefs
    }

    override fun isLiveUpdatesEnabled(): Boolean = liveUpdatesEnabled
    override fun setLiveUpdatesEnabled(enabled: Boolean) {
        this.liveUpdatesEnabled = enabled
    }

    override fun getNotificationPrefs(): MobileNotificationPrefs = notificationPrefs
    override fun setNotificationPrefs(prefs: MobileNotificationPrefs) {
        this.notificationPrefs = prefs
    }

    override fun isAutoSummonPeek(): Boolean = autoSummonPeek
    override fun setAutoSummonPeek(enabled: Boolean) {
        this.autoSummonPeek = enabled
    }

    override fun isDoneInSightQuiet(): Boolean = doneInSightQuiet
    override fun setDoneInSightQuiet(enabled: Boolean) {
        this.doneInSightQuiet = enabled
    }

    override fun isWaitingEscalationEnabled(): Boolean = waitingEscalationEnabled
    override fun setWaitingEscalationEnabled(enabled: Boolean) {
        this.waitingEscalationEnabled = enabled
    }

    override fun isChattyMuteSuggestionEnabled(): Boolean = chattyMuteSuggestionEnabled
    override fun setChattyMuteSuggestionEnabled(enabled: Boolean) {
        this.chattyMuteSuggestionEnabled = enabled
    }

    override fun getComposerDraftsJson(): String = composerDraftsJson
    override fun setComposerDraftsJson(raw: String) {
        this.composerDraftsJson = raw
    }

    override fun getOrCreateDeviceId(): String {
        if (deviceId.isBlank()) {
            deviceId = "skein-dev-${randomUuidString()}"
        }
        return deviceId
    }
}

typealias SkeinAppStore = SkeinAppViewModel

/**
 * Pure multiplatform unidirectional state controller shared across Android and iOS.
 */
class SkeinAppViewModel(
    private val tokenStore: TokenStore,
    private val preferences: AppPreferences = InMemoryAppPreferences(),
    private val liveClientFactory: () -> SkeinMobileClient = { createPlatformLiveClient() },
    private val demoClientFactory: () -> SkeinMobileClient = { DemoPreviewBridgeClient() },
    private val nowMsProvider: () -> Long = { currentEpochMillis() },
    private val scope: CoroutineScope = CoroutineScope(
        SupervisorJob() + Dispatchers.Main.immediate + CoroutineExceptionHandler { _, _ -> },
    ),
    private val onLocaleApplied: (AppLanguage) -> Unit = {},
    private val soundPlayer: SkeinSoundPlayer = SkeinSoundPlayer(
        initialPrefs = preferences.getSoundPrefs(),
        headlessMode = true,
    ),
    private val liveActivityBridge: LiveActivityBridge = NoOpLiveActivityBridge,
    private val currentVersionCode: Long = PlatformBuildInfo.versionCode,
    private val currentVersionName: String = PlatformBuildInfo.versionName,
    private val targetPlatform: String = PlatformBuildInfo.targetPlatform,
    private val installedSigningCertSha256Provider: () -> String = { "" },
    private val updateDownloadPollIntervalMs: Long = APP_UPDATE_POLL_INTERVAL_MS,
    private val notificationBridge: NotificationBridge = NoOpNotificationBridge,
    private val pushTokenSource: PushTokenSource = NoOpPushTokenSource,
    private val usageAutoRefreshIntervalMs: Long = USAGE_AUTO_REFRESH_INTERVAL_MS,
    private val connectRetryDelaysMs: LongArray = DEFAULT_CONNECT_RETRY_DELAYS_MS,
    private val unreadDwellMs: Long = ATTENTION_READ_DWELL_MS,
    private val backgroundKeepAliveBridge: BackgroundKeepAliveBridge = NoOpBackgroundKeepAliveBridge,
    private val draftPersistDebounceMs: Long = DEFAULT_DRAFT_PERSIST_DEBOUNCE_MS,
) {
    private val initialGroupMode: SessionGroupMode =
        SidebarGroupingFallback.normalizeGroupMode(preferences.getSessionGroupMode())

    private val initialPersistedDrafts: PersistedComposerDrafts =
        decodeComposerDrafts(preferences.getComposerDraftsJson())

    private val _uiState = MutableStateFlow(
        SkeinUiState(
            theme = preferences.getThemeId(),
            language = preferences.getLanguage(),
            demoMode = preferences.isDemoMode(),
            groupMode = initialGroupMode,
            sortOrder = preferences.getSessionSortOrder(),
            sidebarView = SidebarViewMode.fromGroupMode(initialGroupMode),
            insetCards = preferences.isInsetCards(),
            diffOrder = preferences.getDiffOrder(),
            defaultHarness = preferences.getDefaultHarness(),
            defaultAccessMode = preferences.getDefaultAccessMode(),
            approvalPolicy = preferences.getApprovalPolicy(),
            starredModels = preferences.getStarredModels(),
            soundPrefs = preferences.getSoundPrefs(),
            liveUpdatesEnabled = preferences.isLiveUpdatesEnabled(),
            notificationPrefs = preferences.getNotificationPrefs(),
            autoSummonPeek = preferences.isAutoSummonPeek(),
            doneInSightQuiet = preferences.isDoneInSightQuiet(),
            waitingEscalationEnabled = preferences.isWaitingEscalationEnabled(),
            chattyMuteSuggestionEnabled = preferences.isChattyMuteSuggestionEnabled(),
            pushTokens = pushTokenSource.tokens.value,
            sessionDrafts = initialPersistedDrafts.sessionDrafts,
            newSessionDrafts = initialPersistedDrafts.newSessionDrafts.mapValues { (_, persisted) ->
                persisted.toDraftSessionState()
            },
        ),
    )
    val uiState: StateFlow<SkeinUiState> = _uiState.asStateFlow()

    private val _ptyOutputEvents = MutableSharedFlow<PtyOutputEvent>(
        replay = 64,
        extraBufferCapacity = 512,
        onBufferOverflow = BufferOverflow.SUSPEND,
    )
    val ptyOutputEvents: SharedFlow<PtyOutputEvent> = _ptyOutputEvents.asSharedFlow()

    private val vmJob = SupervisorJob(scope.coroutineContext[Job])
    private val vmScope = CoroutineScope(
        if (scope.coroutineContext[CoroutineExceptionHandler] != null) {
            scope.coroutineContext + vmJob
        } else {
            scope.coroutineContext + vmJob + CoroutineExceptionHandler { _, _ -> }
        },
    )

    @kotlin.concurrent.Volatile
    private var activeClient: SkeinMobileClient? = null
    private var collectorJobs: List<Job> = emptyList()
    private var countdownJob: Job? = null
    private var inviteCountdownJob: Job? = null
    private var updateDownloadJob: Job? = null
    private var usageAutoRefreshJob: Job? = null
    private var unreadDwellJob: Job? = null
    private var unreadDwellSessionId: String? = null
    private var autoSummonPeekJob: Job? = null
    private var escalationJob: Job? = null
    private var draftPersistJob: Job? = null
    private val draftWriteLock = PlatformLock()
    private var draftPersistGen: Long = 0L
    private var draftPersistDirty: Boolean = false
    @kotlin.concurrent.Volatile
    private var lastComposerTypingAtMs: Long = 0L
    private val approvalFirstSeenMsById = HashMap<String, Long>()
    private val escalationTierByApprovalId = HashMap<String, EscalationTier>()
    private val attentionPingHistoryBySession = HashMap<String, List<Long>>()
    private val chattyOfferShownAtBySession = HashMap<String, Long>()
    private val toastJobs = mutableMapOf<Long, Job>()
    private var nextToastId = 0L

    private val mapLock = PlatformLock()
    private val connectingHostIds = HashSet<String>()
    private val hostConnectJobs = HashMap<String, Job>()
    private val hostConnectGen = HashMap<String, Long>()
    private val hostDialStartedAtMs = HashMap<String, Long>()
    private val manualDisconnectHostIds = HashSet<String>()
    private val retryingHostAttemptsMap = HashMap<String, Int>()
    private val connectionFailedHostIdSet = HashSet<String>()
    private val hydratingTimelineSessionIds = HashSet<String>()
    private val inFlightReactivationCounts = HashMap<String, Int>()
    private val locallyPromotedReactivatingIds = HashSet<String>()
    private val peerPolicySeq = HashMap<String, Long>()
    private val optimisticPeerPolicyKeys = HashSet<String>()
    private val lastPersistedSeqByHost = HashMap<String, Long>()
    private val lastSeqFlushMsByHost = HashMap<String, Long>()
    private val lastPersistedCandidatesByHost = HashMap<String, List<String>>()
    @kotlin.concurrent.Volatile
    private var pairedHostByConsumedCode: Pair<String, String>? = null
    @kotlin.concurrent.Volatile
    private var activePairingAttemptCode: String? = null
    private var usageRequestSeq = 0L
    private var usageRefreshInFlight: Boolean = false
    private var usageQuotasRequestSeq = 0L
    private var usageQuotasRefreshInFlight: Boolean = false
    @kotlin.concurrent.Volatile
    private var lastUsageRefreshAtMs: Long = 0L
    private var archivedSessionsRequestSeq = 0L
    private var projectBrowseRequestSeq = 0L
    private var projectOpenRequestSeq = 0L
    private var projectOpenJob: Job? = null
    private var draftSubmissionSeq = 0L
    private var updateCheckSeq = 0L
    private var updateDownloadSeq = 0L
    private var lastSnapshotUpdatesKey = ""

    @kotlin.concurrent.Volatile
    private var runtimeInstalledSigningCertSha256: String = ""

    private var hasSeenInitialSnapshot = false
    private val hydratedBaselineHosts = HashSet<String>()
    private var prevApprovalIds: Set<String> = emptySet()
    private var prevSessionStatusById: Map<String, String> = emptyMap()
    private var prevSessionErrorKeyById: Map<String, String> = emptyMap()
    private var prevHostPhaseById: Map<String, String> = emptyMap()
    private var prevPeerAlertIds: Set<String> = emptySet()
    private var lastSessionActivitySignature: SessionActivitySignature? = null
    private var lastGroupedMode: SessionGroupMode? = null
    private var lastGroupedSort: SessionSortOrder? = null
    private var wasLiveActivityActive = false
    private var lastKeepAliveState: BackgroundKeepAliveState? = null
    private var lastBadgeCount: Int = -1

    @kotlin.concurrent.Volatile
    private var appInForeground: Boolean = true
    private val lastRegisteredPushSignatureByHost = HashMap<String, String>()
    private val inFlightPushSignatureByHost = HashMap<String, String>()
    private var pushTokenJob: Job? = null
    private var ptyWriteJob: Job? = null
    private var ptyWriteChannel: Channel<ByteArray>? = null
    private var ptyWritePtyId: String? = null
    private var ptyOpenGen: Long = 0L
    private var ptyOpenJob: Job? = null
    private var ptyResizeJob: Job? = null
    private var lastNetworkResumeHandledMs: Long = Long.MIN_VALUE
    private val sessionFlagMutationSeq = HashMap<String, Long>()
    private var refreshSessionsSeq: Long = 0L
    private var refreshListSeq: Long = 0L
    private val refreshBranchesSeqByProject = HashMap<String, Long>()
    private val refreshWorktreeFilesSeqByKey = HashMap<String, Long>()
    private val refreshPeersSeqByKey = HashMap<String, Long>()
    private val memoryTrimmedSessionIds = HashSet<String>()
    private var cachedPeerAlerts: Map<String, Pair<String, PeerMessage>> = emptyMap()
    private val cachedPeerAlertSessionIds = HashSet<String>()
    private var lastForwardedLiveSnapshot: LiveActivitySnapshotDto? = null
    private var lastForwardedLiveThemeId: String? = null
    private var lastForwardedLiveLocale: String? = null

    init {
        soundPlayer.setPrefs(preferences.getSoundPrefs())
        runCatching { liveActivityBridge.setEnabled(preferences.isLiveUpdatesEnabled()) }
        runCatching { liveActivityBridge.setAppInForeground(appInForeground) }
        runCatching { notificationBridge.setAppInForeground(appInForeground) }
        runCatching { backgroundKeepAliveBridge.setAppInForeground(appInForeground) }
        syncNotificationForegroundPolicy()
        attachClient(demoMode = preferences.isDemoMode(), restorePersisted = true)
        syncBackgroundKeepAlive()
        pushTokenJob = vmScope.launch {
            pushTokenSource.tokens.collect { tokens ->
                _uiState.update { it.copy(pushTokens = tokens) }
                syncPushRegistrationAllHosts()
            }
        }
    }

    private fun PersistedNewSessionDraft.toDraftSessionState(): DraftSessionState =
        DraftSessionState(
            hostId = hostId,
            projectId = projectId,
            worktreeId = worktreeId,
            branch = branch,
            baseBranch = baseBranch,
            createWorktree = createWorktree,
            harness = harness.ifBlank { ProtocolConstants.HARNESS_CODEX },
            model = model,
            reasoningEffort = reasoningEffort,
            accessMode = accessMode.ifBlank { ProtocolConstants.ACCESS_FULL_AUTO },
            nonPlanAccessMode = nonPlanAccessMode.ifBlank { ProtocolConstants.ACCESS_FULL_AUTO },
            prompt = prompt,
            attachments = attachments,
            isSubmitting = false,
            submissionId = 0L,
        )

    private fun DraftSessionState.toPersistedNewSessionDraft(updatedAtMs: Long): PersistedNewSessionDraft =
        PersistedNewSessionDraft(
            hostId = hostId,
            projectId = projectId,
            worktreeId = worktreeId,
            branch = branch,
            baseBranch = baseBranch,
            createWorktree = createWorktree,
            harness = harness,
            model = model,
            reasoningEffort = reasoningEffort,
            accessMode = accessMode,
            nonPlanAccessMode = nonPlanAccessMode,
            prompt = prompt,
            attachments = attachments,
            updatedAtMs = updatedAtMs,
        )

    private fun archiveActiveDraftSession(state: SkeinUiState): Map<String, DraftSessionState> {
        val draft = state.draftSession ?: return state.newSessionDrafts
        if (draft.isSubmitting) return state.newSessionDrafts
        val key = draftProjectStorageKey(draft.projectId)
        return if (hasComposerDraftContent(draft.prompt, draft.attachments)) {
            state.newSessionDrafts + (key to draft.copy(isSubmitting = false, submissionId = 0L))
        } else {
            state.newSessionDrafts - key
        }
    }

    private fun buildPersistedDraftsPayload(state: SkeinUiState): PersistedComposerDrafts {
        val now = nowMsProvider()
        return PersistedComposerDrafts(
            sessionDrafts = state.sessionDrafts,
            newSessionDrafts = state.newSessionDrafts.mapValues { (_, draft) ->
                draft.toPersistedNewSessionDraft(now)
            },
        )
    }

    private fun schedulePersistComposerDrafts(state: SkeinUiState = _uiState.value) {
        val gen = mapLock.withLock {
            draftPersistGen += 1L
            draftPersistDirty = true
            draftPersistGen
        }
        draftPersistJob?.cancel()
        if (draftPersistDebounceMs <= 0L) {
            flushComposerDraftsNow(state)
            return
        }
        draftPersistJob = vmScope.launch {
            delay(draftPersistDebounceMs)
            withContext(platformIoDispatcher()) {
                val stillLatestBeforeEncode = mapLock.withLock { gen == draftPersistGen }
                if (!stillLatestBeforeEncode) return@withContext
                val snapshotState = _uiState.value
                val payload = buildPersistedDraftsPayload(snapshotState)
                val encoded = encodeComposerDrafts(payload)
                draftWriteLock.withLock {
                    val stillLatest = mapLock.withLock {
                        if (gen == draftPersistGen) {
                            draftPersistDirty = false
                            true
                        } else {
                            false
                        }
                    }
                    if (stillLatest) {
                        preferences.setComposerDraftsJson(encoded)
                    }
                }
            }
        }
    }

    private fun flushComposerDraftsAsync() {
        if (draftPersistDebounceMs <= 0L) {
            flushComposerDraftsNow(_uiState.value)
            return
        }
        val gen = mapLock.withLock {
            draftPersistGen += 1L
            draftPersistDirty = true
            draftPersistGen
        }
        draftPersistJob?.cancel()
        draftPersistJob = vmScope.launch(platformIoDispatcher()) {
            val stillLatestBeforeEncode = mapLock.withLock { gen == draftPersistGen }
            if (!stillLatestBeforeEncode) return@launch
            val snapshotState = _uiState.value
            val payload = buildPersistedDraftsPayload(snapshotState)
            val encoded = runCatching { encodeComposerDrafts(payload) }.getOrElse { return@launch }
            draftWriteLock.withLock {
                val stillLatest = mapLock.withLock {
                    if (gen == draftPersistGen) {
                        draftPersistDirty = false
                        true
                    } else {
                        false
                    }
                }
                if (stillLatest) {
                    preferences.setComposerDraftsJson(encoded)
                }
            }
        }
    }

    internal suspend fun awaitDraftPersistForTest() {
        draftPersistJob?.join()
        draftWriteLock.withLock { }
    }

    private fun flushComposerDraftsNow(state: SkeinUiState = _uiState.value) {
        val payload = buildPersistedDraftsPayload(state)
        val encoded = runCatching { encodeComposerDrafts(payload) }.getOrElse { return }
        draftPersistJob?.cancel()
        draftPersistJob = null
        draftWriteLock.withLock {
            mapLock.withLock {
                draftPersistGen += 1L
                draftPersistDirty = false
            }
            preferences.setComposerDraftsJson(encoded)
        }
    }

    private inline fun updateArchivingActiveDraft(
        crossinline transform: (cur: SkeinUiState, archivedNewDrafts: Map<String, DraftSessionState>) -> SkeinUiState,
    ) {
        var changed = false
        _uiState.update { cur ->
            val archived = archiveActiveDraftSession(cur)
            val next = transform(cur, archived)
            changed = next.newSessionDrafts != cur.newSessionDrafts || next.sessionDrafts != cur.sessionDrafts
            next
        }
        val dirty = mapLock.withLock { draftPersistDirty }
        if (changed || dirty) {
            flushComposerDraftsAsync()
        }
    }

    private fun cancelPendingUnreadDwell() {
        unreadDwellJob?.cancel()
        unreadDwellJob = null
        unreadDwellSessionId = null
    }

    private fun scheduleUnreadReadDwell(sessionId: String) {
        cancelPendingUnreadDwell()
        if (!appInForeground) return
        val curRoute = _uiState.value.detailRoute as? DetailRoute.ThreadTimeline
        if (curRoute?.sessionId != sessionId) return
        val sess = _uiState.value.findSession(sessionId) ?: return
        if (!sess.unread) return
        if (unreadDwellMs <= 0L) {
            setSessionUnread(sessionId, false)
            return
        }
        unreadDwellSessionId = sessionId
        unreadDwellJob = vmScope.launch {
            delay(unreadDwellMs)
            val stillForeground = appInForeground
            val stillViewing = (_uiState.value.detailRoute as? DetailRoute.ThreadTimeline)?.sessionId == sessionId
            val stillUnread = _uiState.value.findSession(sessionId)?.unread == true
            if (stillForeground && stillViewing && stillUnread) {
                setSessionUnread(sessionId, false)
            }
            if (unreadDwellSessionId == sessionId) {
                unreadDwellJob = null
                unreadDwellSessionId = null
            }
        }
    }

    fun selectTab(tab: MainTab) {
        cancelPendingUnreadDwell()
        updateArchivingActiveDraft { cur, archivedNewDrafts ->
            cur.copy(
                currentTab = tab,
                detailRoute = null,
                returnSettingsCategoryAfterPairing = null,
                newSessionDrafts = archivedNewDrafts,
                draftSession = null,
                usageQuotasDrawerOpen = false,
            )
        }
        syncNotificationForegroundPolicy()
        if (tab == MainTab.USAGE) {
            refreshUsage()
            syncUsageAutoRefreshTicker(reset = true)
        } else {
            syncUsageAutoRefreshTicker()
        }
    }

    fun openThread(sessionId: String) {
        unmarkMemoryTrimmed(sessionId)
        cancelPendingUnreadDwell()
        updateArchivingActiveDraft { cur, archivedNewDrafts ->
            cur.copy(
                newSessionDrafts = archivedNewDrafts,
                draftSession = null,
                detailRoute = DetailRoute.ThreadTimeline(sessionId),
                returnSettingsCategoryAfterPairing = null,
                usageQuotasDrawerOpen = false,
                commitConflictFiles = emptyList(),
            )
        }
        syncNotificationForegroundPolicy()
        syncUsageAutoRefreshTicker()
        runCatching { notificationBridge.cancelForSession(sessionId) }
        val state = _uiState.value
        val sess = state.findSession(sessionId)
        if (sess != null && sess.unread) {
            scheduleUnreadReadDwell(sessionId)
        }
        val hostState = state.resolveHostState(sess?.hostId.orEmpty())
        if (hostState != null && hostState.host.id.isNotBlank()) {
            if (hostState.phase == ProtocolConstants.PHASE_DISCONNECTED) {
                connectHost(hostState.host.id)
            } else if (hostState.isLive) {
                val tl = state.timelines[sessionId]
                if (tl == null || !tl.hasConversationHistory() || tl.timelineIncomplete) {
                    hydrateSessionTimeline(hostState.host.id, sessionId)
                }
            }
        }
    }

    fun openPairing() {
        cancelPendingUnreadDwell()
        updateArchivingActiveDraft { cur, archivedNewDrafts ->
            val currentSettingsCat = (cur.detailRoute as? DetailRoute.SettingsCategoryDetail)?.category
            cur.copy(
                newSessionDrafts = archivedNewDrafts,
                draftSession = null,
                detailRoute = DetailRoute.QrPairing,
                returnSettingsCategoryAfterPairing = currentSettingsCat,
                usageQuotasDrawerOpen = false,
            )
        }
        syncNotificationForegroundPolicy()
        syncUsageAutoRefreshTicker()
    }

    fun openUsage() {
        selectTab(MainTab.USAGE)
    }

    fun openUsageQuotasDrawer() {
        _uiState.update { it.copy(usageQuotasDrawerOpen = true) }
        refreshUsageQuotas(forceRefresh = false)
    }

    fun closeUsageQuotasDrawer() {
        _uiState.update { it.copy(usageQuotasDrawerOpen = false) }
    }

    fun openApprovals() {
        cancelPendingUnreadDwell()
        updateArchivingActiveDraft { cur, archivedNewDrafts ->
            cur.copy(
                newSessionDrafts = archivedNewDrafts,
                draftSession = null,
                detailRoute = DetailRoute.Approvals,
                returnSettingsCategoryAfterPairing = null,
                usageQuotasDrawerOpen = false,
            )
        }
        syncNotificationForegroundPolicy()
        syncUsageAutoRefreshTicker()
        runCatching { notificationBridge.cancelApprovals() }
    }

    fun openArchivedSessions() {
        cancelPendingUnreadDwell()
        updateArchivingActiveDraft { cur, archivedNewDrafts ->
            cur.copy(
                newSessionDrafts = archivedNewDrafts,
                draftSession = null,
                detailRoute = DetailRoute.ArchivedSessions,
                returnSettingsCategoryAfterPairing = null,
                usageQuotasDrawerOpen = false,
            )
        }
        syncNotificationForegroundPolicy()
        syncUsageAutoRefreshTicker()
        refreshArchivedSessions()
    }

    fun openSettingsCategory(category: SettingsCategory) {
        cancelPendingUnreadDwell()
        updateArchivingActiveDraft { cur, archivedNewDrafts ->
            cur.copy(
                currentTab = MainTab.SETTINGS,
                lastSettingsCategory = category,
                returnSettingsCategoryAfterPairing = null,
                newSessionDrafts = archivedNewDrafts,
                draftSession = null,
                detailRoute = DetailRoute.SettingsCategoryDetail(category),
                usageQuotasDrawerOpen = false,
            )
        }
        syncNotificationForegroundPolicy()
        syncUsageAutoRefreshTicker()
        if (category == SettingsCategory.ABOUT) {
            checkAppUpdate(manual = false)
        } else if (category == SettingsCategory.MODEL_ROLES) {
            val targetHost = _uiState.value.resolveHostState("")
            if (targetHost != null &&
                targetHost.roles.isEmpty() &&
                (_uiState.value.demoMode || targetHost.isLive || targetHost.host.connected)
            ) {
                refreshModelRoles(targetHost.host.id, refresh = false)
            }
        } else if (category == SettingsCategory.HARNESSES) {
            val state = _uiState.value
            val targetHost = state.resolveHostState(state.selectedHarnessesHostId)
            if (targetHost != null &&
                (state.demoMode || targetHost.isLive || targetHost.host.connected)
            ) {
                refreshHarnessUpgradeStatus(targetHost.host.id)
            }
        }
    }

    fun refreshArchivedSessions() {
        val client = activeClient ?: return
        val state = _uiState.value
        val targetHostIds = if (state.demoMode) {
            state.hosts.map { it.host.id }.filter { it.isNotBlank() }.distinct()
        } else {
            state.hosts
                .filter { it.isLive || it.host.connected }
                .map { it.host.id }
                .filter { it.isNotBlank() }
                .distinct()
        }
        val reqSeq = mapLock.withLock {
            archivedSessionsRequestSeq += 1L
            archivedSessionsRequestSeq
        }
        if (targetHostIds.isEmpty()) {
            _uiState.update { it.copy(archivedSessionsLoading = false) }
            return
        }
        _uiState.update { it.copy(archivedSessionsLoading = true) }
        vmScope.launch {
            val collected = LinkedHashMap<String, Session>()
            var anySuccess = false
            for (hostId in targetHostIds) {
                val res = client.listSessions(hostId, "", includeArchived = true)
                if (activeClient !== client) return@launch
                res.onSuccess { list ->
                    anySuccess = true
                    list.forEach { s ->
                        if (s.archived) {
                            collected[s.id] = s
                        }
                    }
                }
            }
            val isLatest = mapLock.withLock { reqSeq == archivedSessionsRequestSeq }
            if (!isLatest || activeClient !== client) return@launch
            if (anySuccess) {
                val sorted = collected.values.sortedByDescending { it.updatedAt }
                val promotedIds = mapLock.withLock { locallyPromotedReactivatingIds.toSet() }
                _uiState.update { cur ->
                    val activeIds = cur.sessions.asSequence()
                        .filter { !it.archived }
                        .map { it.id }
                        .toHashSet()
                    cur.copy(
                        archivedSessions = sorted.filterNot { it.id in promotedIds || it.id in activeIds },
                        archivedSessionsLoading = false,
                    )
                }
            } else {
                _uiState.update { cur ->
                    cur.copy(archivedSessionsLoading = false)
                }
            }
        }
    }

    private fun isUsageScreenVisible(state: SkeinUiState = _uiState.value): Boolean =
        appInForeground &&
            state.currentTab == MainTab.USAGE &&
            state.detailRoute == null &&
            state.draftSession == null

    internal fun isUsageQuotasDrawerVisible(state: SkeinUiState = _uiState.value): Boolean =
        isUsageScreenVisible(state) && state.usageQuotasDrawerOpen

    private fun syncUsageAutoRefreshTicker(reset: Boolean = false) {
        if (!isUsageScreenVisible() || usageAutoRefreshIntervalMs <= 0L) {
            usageAutoRefreshJob?.cancel()
            usageAutoRefreshJob = null
            return
        }
        if (!reset && usageAutoRefreshJob?.isActive == true) {
            return
        }
        usageAutoRefreshJob?.cancel()
        usageAutoRefreshJob = vmScope.launch {
            while (isActive) {
                delay(usageAutoRefreshIntervalMs)
                if (!isUsageScreenVisible()) break
                refreshUsage(forcePricing = false, silent = true)
                if (isUsageQuotasDrawerVisible()) {
                    refreshUsageQuotas(forceRefresh = false, silent = true)
                }
            }
        }
    }

    fun refreshUsage(forcePricing: Boolean = false, silent: Boolean = false) {
        val client = activeClient ?: return
        val snapshot = _uiState.value
        val reqSeq = mapLock.withLock {
            if (silent && (usageRefreshInFlight || snapshot.usageLoading || snapshot.isUsageSilentTickPaused)) {
                null
            } else {
                usageRequestSeq += 1L
                usageRefreshInFlight = true
                usageRequestSeq
            }
        } ?: return
        val effectiveForcePricing = !silent && forcePricing
        val hostId = snapshot.usageHostFilter.trim()
        val params = UsageSummaryParams(
            range = snapshot.usageRange.ifBlank { ProtocolConstants.USAGE_RANGE_30D },
            harness = snapshot.usageHarnessFilter.trim(),
            projectId = "",
            tzOffsetMinutes = currentTimezoneOffsetMinutes(),
            refreshPricing = effectiveForcePricing,
        )
        if (!silent || snapshot.usageSummary == null) {
            _uiState.update { it.copy(usageLoading = true, usageError = null) }
        }
        if (!silent && isUsageScreenVisible()) {
            syncUsageAutoRefreshTicker(reset = true)
        }
        vmScope.launch {
            val result = try {
                client.getUsageSummary(hostId, params)
            } catch (ce: CancellationException) {
                mapLock.withLock {
                    if (reqSeq == usageRequestSeq && activeClient === client) {
                        usageRefreshInFlight = false
                    }
                }
                throw ce
            } catch (err: Throwable) {
                Result.failure(err)
            }
            val isLatest = mapLock.withLock {
                val latest = reqSeq == usageRequestSeq && activeClient === client
                if (latest) {
                    usageRefreshInFlight = false
                }
                latest
            }
            if (!isLatest || activeClient !== client) return@launch
            result.onSuccess { summary ->
                lastUsageRefreshAtMs = nowMsProvider()
                _uiState.update {
                    it.copy(
                        usageSummary = summary,
                        usageLoading = false,
                        usageError = null,
                    )
                }
            }.onFailure { err ->
                if (silent && _uiState.value.usageSummary != null) {
                    _uiState.update { it.copy(usageLoading = false) }
                } else {
                    _uiState.update {
                        it.copy(
                            usageLoading = false,
                            usageError = err.message?.takeIf { m -> m.isNotBlank() } ?: err.toString(),
                        )
                    }
                }
            }
        }
    }

    fun refreshUsageQuotas(forceRefresh: Boolean = false, silent: Boolean = false) {
        val client = activeClient ?: return
        val snapshot = _uiState.value
        val reqSeq = mapLock.withLock {
            if (silent && (usageQuotasRefreshInFlight || snapshot.usageQuotasLoading || snapshot.isUsageSilentTickPaused)) {
                null
            } else {
                usageQuotasRequestSeq += 1L
                usageQuotasRefreshInFlight = true
                usageQuotasRequestSeq
            }
        } ?: return
        val effectiveForceRefresh = !silent && forceRefresh
        val hostId = snapshot.usageHostFilter.trim()
        val params = UsageQuotasParams(
            harness = snapshot.usageHarnessFilter.trim(),
            forceRefresh = effectiveForceRefresh,
        )
        if (!silent || snapshot.usageQuotas == null) {
            _uiState.update { it.copy(usageQuotasLoading = true, usageQuotasError = null) }
        }
        vmScope.launch {
            val result = try {
                client.getUsageQuotas(hostId, params)
            } catch (ce: CancellationException) {
                mapLock.withLock {
                    if (reqSeq == usageQuotasRequestSeq && activeClient === client) {
                        usageQuotasRefreshInFlight = false
                    }
                }
                throw ce
            } catch (err: Throwable) {
                Result.failure(err)
            }
            val isLatest = mapLock.withLock {
                val latest = reqSeq == usageQuotasRequestSeq && activeClient === client
                if (latest) {
                    usageQuotasRefreshInFlight = false
                }
                latest
            }
            if (!isLatest || activeClient !== client) return@launch
            result.onSuccess { quotas ->
                _uiState.update { cur ->
                    val merged = if (params.harness.isNotEmpty() && cur.usageQuotas != null) {
                        mergeFilteredUsageQuotas(cur.usageQuotas, quotas, params.harness)
                    } else {
                        quotas
                    }
                    cur.copy(
                        usageQuotas = merged,
                        usageQuotasLoading = false,
                        usageQuotasError = null,
                    )
                }
            }.onFailure { err ->
                if (err is UnsupportedOperationException || (silent && _uiState.value.usageQuotas != null)) {
                    _uiState.update { it.copy(usageQuotasLoading = false) }
                } else {
                    _uiState.update {
                        it.copy(
                            usageQuotasLoading = false,
                            usageQuotasError = err.message?.takeIf { m -> m.isNotBlank() } ?: err.toString(),
                        )
                    }
                }
            }
        }
    }

    private fun projectUsageQuotasFromHosts(
        hosts: List<HostState>,
        hostFilter: String,
    ): UsageQuotasResult? {
        val trimmedHost = hostFilter.trim()
        val matchingHosts = if (trimmedHost.isNotEmpty()) {
            hosts.filter { it.host.id == trimmedHost }
        } else {
            hosts
        }
        val perHost = matchingHosts.mapNotNull { hs ->
            val q = hs.usageQuotas ?: return@mapNotNull null
            val hid = hs.host.id.trim()
            val hname = hs.host.name.trim().ifEmpty { hid }
            val normalizedEntries = q.entries.map { entry ->
                entry.copy(
                    hostId = entry.hostId.trim().ifEmpty { hid },
                    hostName = entry.hostName.trim().ifEmpty { hname },
                )
            }
            q.copy(
                hostId = q.hostId.trim().ifEmpty { hid },
                entries = normalizedEntries,
            )
        }
        if (perHost.isEmpty()) return null
        return mergeUsageQuotas(perHost)
    }

    private fun mergeFilteredUsageQuotas(
        existing: UsageQuotasResult,
        incoming: UsageQuotasResult,
        harness: String,
    ): UsageQuotasResult {
        val normalizedHarness = harness.trim().lowercase()
        val retained = existing.entries.filterNot {
            it.harness.trim().lowercase() == normalizedHarness
        }
        return mergeUsageQuotas(
            results = listOf(
                existing.copy(entries = retained),
                incoming,
            ),
            generatedAt = incoming.generatedAt.ifBlank { existing.generatedAt },
        ).copy(
            hostId = incoming.hostId.ifBlank { existing.hostId },
            refreshing = incoming.refreshing || retained.any { it.refreshing },
        )
    }

    fun selectUsageRange(range: String) {
        val normalized = range.trim().lowercase().ifEmpty { ProtocolConstants.USAGE_RANGE_30D }
        if (_uiState.value.usageRange == normalized && _uiState.value.usageSummary != null) return
        _uiState.update { it.copy(usageRange = normalized) }
        refreshUsage()
    }

    fun selectUsageHarness(harness: String) {
        val normalized = harness.trim().lowercase()
        if (_uiState.value.usageHarnessFilter == normalized && _uiState.value.usageSummary != null) return
        _uiState.update { it.copy(usageHarnessFilter = normalized) }
        refreshUsage()
        if (isUsageQuotasDrawerVisible()) {
            refreshUsageQuotas(forceRefresh = false)
        }
    }

    fun selectUsageHost(hostId: String) {
        val normalized = hostId.trim()
        if (_uiState.value.usageHostFilter == normalized && _uiState.value.usageSummary != null) return
        _uiState.update { cur ->
            val projected = projectUsageQuotasFromHosts(cur.hosts, normalized)
            cur.copy(
                usageHostFilter = normalized,
                usageQuotas = projected,
                usageQuotasError = null,
            )
        }
        refreshUsage()
        if (isUsageQuotasDrawerVisible()) {
            refreshUsageQuotas(forceRefresh = false)
        }
    }

    fun selectUsageChartMetric(metric: String) {
        val normalized = if (metric.trim().lowercase() == "cost") "cost" else "tokens"
        _uiState.update { it.copy(usageChartMetric = normalized) }
    }

    fun closeDetail() {
        cancelPendingUnreadDwell()
        val currentState = _uiState.value
        val prevRoute = currentState.detailRoute
        val restoredSettingsCategory = if (prevRoute is DetailRoute.QrPairing) {
            currentState.returnSettingsCategoryAfterPairing
        } else {
            null
        }
        val ephemeralParentRoute = if (prevRoute is DetailRoute.ThreadTimeline) {
            val closedSession = currentState.sessions.firstOrNull { it.id == prevRoute.sessionId }
            val parentId = closedSession?.parentSessionId?.trim().orEmpty()
            if (closedSession != null &&
                closedSession.ephemeral &&
                parentId.isNotEmpty() &&
                currentState.sessions.any { it.id == parentId }
            ) {
                DetailRoute.ThreadTimeline(parentId).also { unmarkMemoryTrimmed(parentId) }
            } else {
                null
            }
        } else {
            null
        }
        val nextRoute = restoredSettingsCategory?.let { DetailRoute.SettingsCategoryDetail(it) }
            ?: ephemeralParentRoute
        updateArchivingActiveDraft { cur, archivedNewDrafts ->
            cur.copy(
                detailRoute = nextRoute,
                returnSettingsCategoryAfterPairing = null,
                newSessionDrafts = archivedNewDrafts,
                draftSession = null,
            )
        }
        syncNotificationForegroundPolicy()
        if (isUsageScreenVisible()) {
            val elapsed = nowMsProvider() - lastUsageRefreshAtMs
            if (prevRoute is DetailRoute.ThreadTimeline ||
                lastUsageRefreshAtMs <= 0L ||
                (usageAutoRefreshIntervalMs > 0L && elapsed >= usageAutoRefreshIntervalMs)
            ) {
                refreshUsage(forcePricing = false, silent = _uiState.value.usageSummary != null)
                if (isUsageQuotasDrawerVisible()) {
                    refreshUsageQuotas(forceRefresh = false, silent = _uiState.value.usageQuotas != null)
                }
                syncUsageAutoRefreshTicker(reset = true)
            } else {
                syncUsageAutoRefreshTicker()
            }
        } else {
            syncUsageAutoRefreshTicker()
        }
    }

    /**
     * Parses cross-platform `skein://` deep links emitted by iOS Dynamic Island,
     * Lock Screen Live Activities, and Android Live Updates notifications:
     * - `skein://session/<sessionId>?host=<hostId>` -> navigates to that thread
     * - `skein://approvals` -> opens the global Approvals queue
     * - `skein://usage` -> opens the Usage statistics tab
     * - `skein://hosts` / `skein://sessions` / `skein://settings` / `skein://pairing`
     */
    fun handleDeepLink(url: String) {
        val raw = url.trim()
        if (!raw.startsWith("skein://", ignoreCase = true)) return
        val withoutScheme = raw.substring("skein://".length)
        val qIdx = withoutScheme.indexOf('?')
        val pathPart = (if (qIdx >= 0) withoutScheme.substring(0, qIdx) else withoutScheme).trim('/')
        val queryPart = if (qIdx >= 0) withoutScheme.substring(qIdx + 1) else ""
        val queryParams = parseQueryParams(queryPart)

        val segments = pathPart.split('/').filter { it.isNotEmpty() }
        if (segments.isEmpty()) return
        _uiState.update { cur ->
            if (cur.returnSettingsCategoryAfterPairing != null) {
                cur.copy(returnSettingsCategoryAfterPairing = null)
            } else {
                cur
            }
        }

        when (segments[0].lowercase()) {
            "session", "sessions", "thread" -> {
                val sid = segments.getOrNull(1)?.let(::percentDecode)?.trim().orEmpty()
                if (sid.isNotEmpty()) {
                    unmarkMemoryTrimmed(sid)
                    val hostId = queryParams["host"]?.trim().orEmpty()
                    updateArchivingActiveDraft { cur, archivedNewDrafts ->
                        cur.copy(
                            currentTab = MainTab.SESSIONS,
                            newSessionDrafts = archivedNewDrafts,
                            draftSession = null,
                            detailRoute = DetailRoute.ThreadTimeline(sid),
                            usageQuotasDrawerOpen = false,
                        )
                    }
                    syncNotificationForegroundPolicy()
                    syncUsageAutoRefreshTicker()
                    runCatching { notificationBridge.cancelForSession(sid) }
                    val state = _uiState.value
                    val sess = state.findSession(sid)
                    if (sess != null && sess.unread) {
                        setSessionUnread(sid, false)
                    }
                    val candidateHostId = hostId.ifEmpty {
                        sess?.hostId.orEmpty()
                    }
                    val hostState = state.resolveHostState(candidateHostId)
                    if (hostState != null && hostState.host.id.isNotBlank()) {
                        if (hostState.phase == ProtocolConstants.PHASE_DISCONNECTED) {
                            connectHost(hostState.host.id)
                        } else if (hostState.isLive) {
                            val tl = state.timelines[sid]
                            if (sess == null) {
                                hydrateHost(hostState.host.id)
                            } else if (tl == null || !tl.hasConversationHistory() || tl.timelineIncomplete) {
                                hydrateSessionTimeline(hostState.host.id, sid)
                            }
                        }
                    }
                } else {
                    selectTab(MainTab.SESSIONS)
                }
            }
            "approvals", "approval" -> openApprovals()
            "hosts", "host" -> selectTab(MainTab.HOSTS)
            "settings" -> {
                val categorySlug = segments.getOrNull(1)?.let(::percentDecode)?.trim().orEmpty()
                val category = SettingsCategory.fromSlug(categorySlug)
                if (category != null) {
                    openSettingsCategory(category)
                } else {
                    selectTab(MainTab.SETTINGS)
                }
            }
            "pair", "pairing" -> openPairing()
            "usage" -> openUsage()
        }
    }

    fun saveSessionsScrollPosition(position: SessionsScrollPosition) {
        val normalized = SessionsScrollPosition(
            firstVisibleItemIndex = position.firstVisibleItemIndex.coerceAtLeast(0),
            firstVisibleItemScrollOffset = position.firstVisibleItemScrollOffset.coerceAtLeast(0),
        )
        if (_uiState.value.sessionsScrollPosition == normalized) return
        _uiState.update { cur ->
            if (cur.sessionsScrollPosition == normalized) {
                cur
            } else {
                cur.copy(sessionsScrollPosition = normalized)
            }
        }
    }

    fun setSessionFilter(filter: SessionFilter) {
        _uiState.update { cur ->
            if (cur.sessionFilter == filter) {
                cur
            } else {
                cur.copy(
                    sessionFilter = filter,
                    sessionsScrollPosition = SessionsScrollPosition(),
                )
            }
        }
    }

    fun setTheme(theme: SkeinThemeId) {
        preferences.setThemeId(theme)
        _uiState.update { it.copy(theme = theme) }
        forwardLiveActivity(_uiState.value.liveActivitySnapshot)
    }

    fun setLanguage(language: AppLanguage) {
        preferences.setLanguage(language)
        val effectiveLocale = resolveEffectiveLocaleTag(language.tag)
        runCatching { activeClient?.setLocale(effectiveLocale) }
        _uiState.update { it.copy(language = language) }
        onLocaleApplied(language)
        forwardLiveActivity(_uiState.value.liveActivitySnapshot)
        syncBackgroundKeepAlive()
        syncPushRegistrationAllHosts()
    }

    fun setDemoMode(enabled: Boolean) {
        if (_uiState.value.demoMode == enabled) return
        preferences.setDemoMode(enabled)
        cancelAllToastJobs()
        updateArchivingActiveDraft { it, archivedNewDrafts ->
            it.copy(
                demoMode = enabled,
                securityAlert = null,
                bannerMessage = null,
                toasts = emptyList(),
                detailRoute = it.detailRoute as? DetailRoute.SettingsCategoryDetail,
                newSessionDrafts = archivedNewDrafts,
                draftSession = null,
                archivedSessions = emptyList(),
                archivedSessionsLoading = false,
                modelSwitchInFlight = false,
                modelSwitchError = null,
                worktreeMoveInFlight = false,
                worktreeMoveCreating = false,
                worktreeMoveTargetBranch = "",
                worktreeMoveError = null,
                usageSummary = null,
                usageHostFilter = "",
                selectedHostFilterId = "",
                sessionsScrollPosition = SessionsScrollPosition(),
                preselectedProjectHostId = "",
                usageLoading = false,
                usageError = null,
                usageQuotas = null,
                usageQuotasLoading = false,
                usageQuotasError = null,
                usageQuotasDrawerOpen = false,
                appUpdate = AppUpdateUiState(),
                retryingHostAttempts = emptyMap(),
                connectionFailedHostIds = emptySet(),
                peekSheetOpen = false,
                peekIndex = 0,
                deferredApprovalIds = emptySet(),
                escalatedApprovalTiers = emptyMap(),
                projectOpenInFlight = false,
                projectOpenCloning = false,
                projectOpenError = null,
                projectDirBrowser = ProjectDirBrowserState(),
            )
        }
        syncNotificationForegroundPolicy()
        attachClient(demoMode = enabled, restorePersisted = !enabled)
        if (isUsageScreenVisible()) {
            refreshUsage()
            if (isUsageQuotasDrawerVisible()) {
                refreshUsageQuotas(forceRefresh = false)
            }
            syncUsageAutoRefreshTicker(reset = true)
        }
    }

    fun showToast(
        title: UiMessageSpec,
        tone: SkeinToastTone = SkeinToastTone.NEUTRAL,
        body: UiMessageSpec? = null,
        action: SkeinToastAction? = null,
        durationMs: Long? = null,
        key: String? = null,
    ): Long = updateStateWithToast(
        title = title,
        tone = tone,
        body = body,
        action = action,
        durationMs = durationMs,
        key = key,
    ) { it }

    private fun updateStateWithToast(
        title: UiMessageSpec,
        tone: SkeinToastTone,
        body: UiMessageSpec? = null,
        action: SkeinToastAction? = null,
        durationMs: Long? = null,
        key: String? = null,
        transform: (SkeinUiState) -> SkeinUiState,
    ): Long {
        val effectiveDuration = (durationMs ?: defaultToastDurationMs(tone)).coerceAtLeast(0L)
        val allocatedId = mapLock.withLock {
            nextToastId += 1L
            nextToastId
        }
        val candidate = SkeinToastItem(
            id = allocatedId,
            title = title,
            body = body,
            tone = tone,
            action = action,
            durationMs = effectiveDuration,
            key = key,
        )
        var resolvedToast = candidate
        var evictedIds: List<Long> = emptyList()
        _uiState.update { cur ->
            val next = transform(cur)
            val (updatedToasts, effective) = enqueueToast(next.toasts, candidate)
            resolvedToast = effective
            val retainedIds = updatedToasts.mapTo(HashSet()) { it.id }
            evictedIds = next.toasts.mapNotNull { old -> old.id.takeIf { it !in retainedIds } }
            next.copy(
                toasts = updatedToasts,
                bannerMessage = updatedToasts.lastOrNull()?.title,
            )
        }
        scheduleToastTimer(resolvedToast, evictedIds)
        return resolvedToast.id
    }

    private fun scheduleToastTimer(toast: SkeinToastItem, evictedIds: List<Long>) {
        val toCancel = mapLock.withLock {
            val jobs = ArrayList<Job>()
            evictedIds.forEach { eid ->
                toastJobs.remove(eid)?.let { jobs.add(it) }
            }
            toastJobs.remove(toast.id)?.let { jobs.add(it) }
            jobs
        }
        toCancel.forEach { it.cancel() }

        if (toast.durationMs <= 0L) return
        val expectedSeq = toast.seq
        val job = vmScope.launch {
            delay(toast.durationMs)
            val stillMatching = _uiState.value.toasts.any { it.id == toast.id && it.seq == expectedSeq }
            if (stillMatching) {
                dismissToast(toast.id)
            }
        }
        val replaced = mapLock.withLock {
            if (job.isActive) {
                toastJobs.put(toast.id, job)
            } else {
                null
            }
        }
        replaced?.cancel()
    }

    private fun cancelAllToastJobs() {
        val jobs = mapLock.withLock {
            val snapshot = toastJobs.values.toList()
            toastJobs.clear()
            snapshot
        }
        jobs.forEach { it.cancel() }
    }

    fun dismissToast(id: Long) {
        val cancelled = mapLock.withLock { toastJobs.remove(id) }
        cancelled?.cancel()
        _uiState.update { cur ->
            val remaining = dismissToastById(cur.toasts, id)
            cur.copy(
                toasts = remaining,
                bannerMessage = remaining.lastOrNull()?.title,
            )
        }
    }

    private fun dismissToastByKey(key: String) {
        var removedIds: List<Long> = emptyList()
        _uiState.update { cur ->
            val ids = cur.toasts.filter { it.key == key }.map { it.id }
            removedIds = ids
            if (ids.isEmpty()) {
                cur
            } else {
                val remaining = cur.toasts.filterNot { it.key == key }
                cur.copy(
                    toasts = remaining,
                    bannerMessage = remaining.lastOrNull()?.title,
                )
            }
        }
        if (removedIds.isNotEmpty()) {
            val jobs = mapLock.withLock {
                removedIds.mapNotNull { toastJobs.remove(it) }
            }
            jobs.forEach { it.cancel() }
        }
    }

    fun clearToasts() {
        cancelAllToastJobs()
        _uiState.update { cur ->
            if (cur.toasts.isEmpty() && cur.bannerMessage == null) {
                cur
            } else {
                cur.copy(toasts = emptyList(), bannerMessage = null)
            }
        }
    }

    fun dismissBanner() {
        clearToasts()
    }

    // =========================================================================
    // App Self-Update Orchestration (Real-Time Detection, Download & Install)
    // =========================================================================

    fun setInstalledSigningCertSha256(certSha256: String) {
        val normalized = normalizeSha256Hex(certSha256)
        if (normalized == runtimeInstalledSigningCertSha256) return
        runtimeInstalledSigningCertSha256 = normalized
        _uiState.update { cur ->
            val rel = cur.appUpdate.availableRelease
            cur.copy(
                appUpdate = cur.appUpdate.copy(
                    signingCertMismatch = computeSigningCertMismatch(rel),
                ),
            )
        }
    }

    fun checkAppUpdate(manual: Boolean = true) {
        val client = activeClient ?: return
        val state = _uiState.value
        val activeSessionHostId = (state.detailRoute as? DetailRoute.ThreadTimeline)?.sessionId
            ?.let { sid -> state.findSession(sid)?.hostId }
            .orEmpty()
        val preferredHostId = activeSessionHostId.ifBlank {
            state.settingsPeerTargetHost?.host?.id.orEmpty()
        }
        val liveHosts = state.hosts
            .filter { it.isLive || it.host.connected }
            .ifEmpty { if (state.demoMode) state.hosts else emptyList() }
        val orderedHosts = if (preferredHostId.isNotBlank()) {
            val preferred = liveHosts.filter { it.host.id == preferredHostId }
            val others = liveHosts.filterNot { it.host.id == preferredHostId }
            preferred + others
        } else {
            liveHosts
        }.filter { it.host.id.isNotBlank() }

        val reqSeq = mapLock.withLock {
            updateCheckSeq += 1L
            updateCheckSeq
        }

        if (orderedHosts.isEmpty()) {
            _uiState.update { cur ->
                cur.copy(
                    appUpdate = cur.appUpdate.copy(
                        checking = false,
                        upToDateFeedback = false,
                        errorMessage = null,
                    ),
                )
            }
            return
        }

        _uiState.update { cur ->
            cur.copy(
                appUpdate = cur.appUpdate.copy(
                    checking = true,
                    upToDateFeedback = false,
                    errorMessage = null,
                ),
            )
        }

        vmScope.launch {
            val wantTarget = targetPlatform.trim().lowercase()
            var bestHost: HostState? = null
            var bestHostName = ""
            var bestRelease: AppUpdateRelease? = null
            var bestUpdatesDir = ""
            var bestUpdatesUrl = ""
            var anySuccess = false
            var totalHosted = 0
            var fallbackDir = ""
            var fallbackUrl = ""
            var lastErr: Throwable? = null

            for (hs in orderedHosts) {
                val res = client.checkAppUpdate(
                    hostId = hs.host.id,
                    target = targetPlatform,
                    currentVersionCode = currentVersionCode,
                    currentVersionName = currentVersionName,
                )
                if (activeClient !== client) return@launch
                res.onSuccess { checkResult ->
                    anySuccess = true
                    val hostedList = buildList {
                        addAll(checkResult.releases)
                        val primary = checkResult.release
                        if (primary != null && none { it.releaseId == primary.releaseId && it.target == primary.target }) {
                            add(primary)
                        }
                    }
                    totalHosted += hostedList.size
                    if (fallbackDir.isBlank() && checkResult.updatesDir.isNotBlank()) {
                        fallbackDir = checkResult.updatesDir
                    }
                    if (fallbackUrl.isBlank() && checkResult.updatesUrl.isNotBlank()) {
                        fallbackUrl = checkResult.updatesUrl
                    }
                    val candidates = buildList {
                        val primary = checkResult.release
                        if (checkResult.available && primary != null) {
                            add(primary)
                        }
                        addAll(checkResult.releases)
                    }
                    for (rel in candidates) {
                        if (rel.target.trim().lowercase() != wantTarget) continue
                        if (!isNewerAppUpdate(currentVersionCode, currentVersionName, rel)) continue
                        if (bestRelease == null || isCandidateReleaseBetter(hs, rel, bestHost!!, bestRelease)) {
                            bestHost = hs
                            bestHostName = checkResult.hostName.ifBlank { hs.host.name.ifBlank { hs.host.id } }
                            bestRelease = rel
                            bestUpdatesDir = checkResult.updatesDir.ifBlank { hs.updatesDir }
                            bestUpdatesUrl = checkResult.updatesUrl.ifBlank { hs.updatesUrl }
                        }
                    }
                }.onFailure { err ->
                    lastErr = err
                }
            }

            val isLatest = mapLock.withLock { reqSeq == updateCheckSeq }
            if (!isLatest || activeClient !== client) return@launch

            val winnerHost = bestHost
            val winnerRelease = bestRelease
            if (winnerHost != null && winnerRelease != null) {
                _uiState.update { cur ->
                    val prev = cur.appUpdate
                    val resetReady = prev.download.phase == ProtocolConstants.UPDATE_PHASE_READY &&
                        prev.download.releaseId.isNotBlank() &&
                        prev.download.releaseId != winnerRelease.releaseId
                    cur.copy(
                        appUpdate = prev.copy(
                            availableHostId = winnerHost.host.id,
                            availableHostName = bestHostName.ifBlank { winnerHost.host.name.ifBlank { winnerHost.host.id } },
                            availableRelease = winnerRelease,
                            hostedReleasesCount = totalHosted.coerceAtLeast(1),
                            updatesDir = bestUpdatesDir.ifBlank { fallbackDir.ifBlank { prev.updatesDir } },
                            updatesUrl = bestUpdatesUrl.ifBlank { fallbackUrl.ifBlank { prev.updatesUrl } },
                            checking = false,
                            upToDateFeedback = false,
                            download = if (resetReady) AppUpdateDownloadState() else prev.download,
                            needsInstallPermission = if (resetReady) false else prev.needsInstallPermission,
                            signingCertMismatch = computeSigningCertMismatch(winnerRelease),
                            errorMessage = null,
                        ),
                    )
                }
            } else if (anySuccess) {
                _uiState.update { cur ->
                    val prev = cur.appUpdate
                    val resetReady = prev.download.phase == ProtocolConstants.UPDATE_PHASE_READY
                    cur.copy(
                        appUpdate = prev.copy(
                            availableHostId = "",
                            availableHostName = "",
                            availableRelease = null,
                            hostedReleasesCount = totalHosted,
                            updatesDir = fallbackDir.ifBlank { prev.updatesDir },
                            updatesUrl = fallbackUrl.ifBlank { prev.updatesUrl },
                            checking = false,
                            upToDateFeedback = manual,
                            download = if (resetReady) AppUpdateDownloadState() else prev.download,
                            needsInstallPermission = if (resetReady) false else prev.needsInstallPermission,
                            signingCertMismatch = false,
                            errorMessage = null,
                        ),
                    )
                }
            } else if (lastErr != null) {
                _uiState.update { cur ->
                    cur.copy(
                        appUpdate = cur.appUpdate.copy(
                            checking = false,
                            upToDateFeedback = false,
                            errorMessage = SkeinErrorLocalizer.fromThrowable(lastErr!!),
                        ),
                    )
                }
            } else {
                _uiState.update { cur ->
                    cur.copy(
                        appUpdate = cur.appUpdate.copy(
                            checking = false,
                            upToDateFeedback = false,
                        ),
                    )
                }
            }
        }
    }

    fun startAppUpdateDownload(
        destDir: String,
        onReadyInstall: (String) -> Unit,
    ) {
        val client = activeClient ?: return
        val curState = _uiState.value
        val curUpdate = curState.appUpdate
        val release = curUpdate.availableRelease ?: return
        val hostId = curUpdate.availableHostId.ifBlank {
            curState.settingsPeerTargetHost?.host?.id.orEmpty()
        }
        val trimmedDest = destDir.trim()
        if (hostId.isBlank() || trimmedDest.isBlank()) {
            _uiState.update { cur ->
                cur.copy(
                    appUpdate = cur.appUpdate.copy(
                        errorMessage = UiMessageSpec.StringKeySpec(SkeinStr.err_update_not_available),
                    ),
                )
            }
            return
        }

        val resolvedTarget = release.target.trim().lowercase().ifBlank { targetPlatform }
        val dlSeq = mapLock.withLock {
            updateDownloadSeq += 1L
            updateDownloadSeq
        }
        updateDownloadJob?.cancel()

        val initialOptimistic = AppUpdateDownloadState(
            hostId = hostId,
            target = resolvedTarget,
            releaseId = release.releaseId,
            versionName = release.versionName,
            versionCode = release.versionCode,
            phase = ProtocolConstants.UPDATE_PHASE_DOWNLOADING,
            downloadedBytes = 0L,
            totalBytes = release.sizeBytes,
        )
        _uiState.update { cur ->
            cur.copy(
                appUpdate = cur.appUpdate.copy(
                    download = initialOptimistic,
                    needsInstallPermission = false,
                    errorMessage = null,
                ),
            )
        }

        updateDownloadJob = vmScope.launch {
            val startRes = client.startAppUpdateDownload(
                hostId = hostId,
                target = resolvedTarget,
                releaseId = release.releaseId,
                destDirOrPath = trimmedDest,
            )
            if (activeClient !== client || mapLock.withLock { dlSeq != updateDownloadSeq }) {
                return@launch
            }
            if (startRes.isFailure) {
                val err = startRes.exceptionOrNull() ?: IllegalStateException("Update download failed")
                if (err is CancellationException) throw err
                _uiState.update { cur ->
                    cur.copy(
                        appUpdate = cur.appUpdate.copy(
                            download = cur.appUpdate.download.copy(
                                phase = ProtocolConstants.UPDATE_PHASE_FAILED,
                                errorMessage = err.message.orEmpty(),
                            ),
                            errorMessage = SkeinErrorLocalizer.fromThrowable(err),
                        ),
                    )
                }
                return@launch
            }

            fun applyDownloadSnapshot(rawState: AppUpdateDownloadState): Boolean {
                val merged = mergeAppUpdateDownloadState(
                    base = initialOptimistic,
                    incoming = rawState,
                )
                return when (merged.phase) {
                    ProtocolConstants.UPDATE_PHASE_READY -> {
                        _uiState.update { cur ->
                            cur.copy(
                                appUpdate = cur.appUpdate.copy(
                                    download = merged,
                                    errorMessage = null,
                                ),
                            )
                        }
                        if (merged.localPath.isNotBlank()) {
                            onReadyInstall(merged.localPath)
                        }
                        true
                    }
                    ProtocolConstants.UPDATE_PHASE_CANCELLED -> {
                        _uiState.update { cur ->
                            cur.copy(
                                appUpdate = cur.appUpdate.copy(
                                    download = merged,
                                    needsInstallPermission = false,
                                    errorMessage = null,
                                ),
                            )
                        }
                        true
                    }
                    ProtocolConstants.UPDATE_PHASE_FAILED -> {
                        val errSpec = when {
                            merged.errorCode.isNotBlank() ->
                                SkeinErrorLocalizer.fromErrorCode(
                                    errorCode = merged.errorCode,
                                    fallbackMessage = merged.errorMessage,
                                )
                            merged.errorMessage.isNotBlank() ->
                                SkeinErrorLocalizer.fromThrowable(IllegalStateException(merged.errorMessage))
                            else ->
                                UiMessageSpec.StringKeySpec(SkeinStr.err_update_not_available)
                        }
                        _uiState.update { cur ->
                            cur.copy(
                                appUpdate = cur.appUpdate.copy(
                                    download = merged,
                                    errorMessage = errSpec,
                                ),
                            )
                        }
                        true
                    }
                    ProtocolConstants.UPDATE_PHASE_DOWNLOADING,
                    ProtocolConstants.UPDATE_PHASE_VERIFYING -> {
                        _uiState.update { cur ->
                            cur.copy(
                                appUpdate = cur.appUpdate.copy(
                                    download = merged,
                                    errorMessage = null,
                                ),
                            )
                        }
                        false
                    }
                    else -> {
                        // Treat UPDATE_PHASE_IDLE and any non-active phase as terminal to prevent infinite 150ms polling.
                        _uiState.update { cur ->
                            cur.copy(
                                appUpdate = cur.appUpdate.copy(
                                    download = merged,
                                    needsInstallPermission = false,
                                    errorMessage = null,
                                ),
                            )
                        }
                        true
                    }
                }
            }

            val initialState = startRes.getOrThrow()
            if (applyDownloadSnapshot(initialState)) {
                return@launch
            }

            val pollDelayMs = updateDownloadPollIntervalMs.coerceAtLeast(1L)
            var lastPhase = initialState.phase
            var lastDownloadedBytes = initialState.downloadedBytes
            var stalledPolls = 0
            var totalPolls = 0
            while (isActive && activeClient === client && mapLock.withLock { dlSeq == updateDownloadSeq }) {
                delay(pollDelayMs)
                if (!isActive || activeClient !== client || mapLock.withLock { dlSeq != updateDownloadSeq }) {
                    break
                }
                val pollRes = client.appUpdateDownloadState()
                if (activeClient !== client || mapLock.withLock { dlSeq != updateDownloadSeq }) {
                    break
                }
                if (pollRes.isFailure) {
                    val err = pollRes.exceptionOrNull() ?: IllegalStateException("Download poll failed")
                    if (err is CancellationException) throw err
                    _uiState.update { cur ->
                        cur.copy(
                            appUpdate = cur.appUpdate.copy(
                                download = cur.appUpdate.download.copy(
                                    phase = ProtocolConstants.UPDATE_PHASE_FAILED,
                                    errorMessage = err.message.orEmpty(),
                                ),
                                errorMessage = SkeinErrorLocalizer.fromThrowable(err),
                            ),
                        )
                    }
                    break
                }
                val polled = pollRes.getOrThrow()
                totalPolls += 1
                if (polled.phase == lastPhase && polled.downloadedBytes == lastDownloadedBytes) {
                    stalledPolls += 1
                } else {
                    stalledPolls = 0
                    lastPhase = polled.phase
                    lastDownloadedBytes = polled.downloadedBytes
                }
                if (applyDownloadSnapshot(polled)) {
                    break
                }
                if (stalledPolls >= MAX_UPDATE_DOWNLOAD_STALL_POLLS || totalPolls >= MAX_UPDATE_DOWNLOAD_TOTAL_POLLS) {
                    _uiState.update { cur ->
                        cur.copy(
                            appUpdate = cur.appUpdate.copy(
                                download = cur.appUpdate.download.copy(
                                    phase = ProtocolConstants.UPDATE_PHASE_FAILED,
                                    errorMessage = "Download progress timed out",
                                ),
                                errorMessage = UiMessageSpec.StringKeySpec(SkeinStr.err_update_not_available),
                            ),
                        )
                    }
                    break
                }
            }
        }
    }

    fun cancelAppUpdateDownload() {
        mapLock.withLock { updateDownloadSeq += 1L }
        updateDownloadJob?.cancel()
        updateDownloadJob = null
        val client = activeClient
        if (client != null) {
            vmScope.launch {
                runCatching { client.cancelAppUpdateDownload() }
            }
        }
        _uiState.update { cur ->
            val u = cur.appUpdate
            val nextDownload = if (
                u.download.phase == ProtocolConstants.UPDATE_PHASE_DOWNLOADING ||
                u.download.phase == ProtocolConstants.UPDATE_PHASE_VERIFYING
            ) {
                u.download.copy(
                    phase = ProtocolConstants.UPDATE_PHASE_CANCELLED,
                    errorCode = "",
                    errorMessage = "",
                )
            } else {
                u.download
            }
            cur.copy(
                appUpdate = u.copy(
                    download = nextDownload,
                    needsInstallPermission = false,
                    errorMessage = null,
                ),
            )
        }
    }

    fun dismissAppUpdateBanner() {
        _uiState.update { cur ->
            val u = cur.appUpdate
            val relId = u.availableRelease?.releaseId.orEmpty()
            val nextDownload = if (
                u.download.phase == ProtocolConstants.UPDATE_PHASE_FAILED ||
                u.download.phase == ProtocolConstants.UPDATE_PHASE_CANCELLED ||
                u.download.phase == ProtocolConstants.UPDATE_PHASE_READY
            ) {
                AppUpdateDownloadState()
            } else {
                u.download
            }
            cur.copy(
                appUpdate = u.copy(
                    dismissedReleaseId = relId.ifBlank { u.dismissedReleaseId },
                    download = nextDownload,
                    needsInstallPermission = false,
                    errorMessage = null,
                ),
            )
        }
    }

    fun onInstallOutcome(result: PlatformInstallResult) {
        when (result) {
            PlatformInstallResult.Launched -> {
                _uiState.update { cur ->
                    cur.copy(
                        appUpdate = cur.appUpdate.copy(
                            needsInstallPermission = false,
                            errorMessage = null,
                        ),
                    )
                }
            }
            PlatformInstallResult.PermissionRequired -> {
                _uiState.update { cur ->
                    cur.copy(
                        appUpdate = cur.appUpdate.copy(
                            needsInstallPermission = true,
                            errorMessage = null,
                        ),
                    )
                }
            }
            is PlatformInstallResult.Failed -> {
                _uiState.update { cur ->
                    cur.copy(
                        appUpdate = cur.appUpdate.copy(
                            needsInstallPermission = false,
                            errorMessage = UiMessageSpec.StringKeySpec(
                                SkeinStr.update_install_failed,
                                listOf(result.reason.ifBlank { "unknown error" }),
                            ),
                        ),
                    )
                }
            }
        }
    }

    fun onInstallPermissionRefreshed(canInstall: Boolean) {
        _uiState.update { cur ->
            val u = cur.appUpdate
            if (canInstall && u.needsInstallPermission) {
                cur.copy(
                    appUpdate = u.copy(
                        needsInstallPermission = false,
                        errorMessage = null,
                    ),
                )
            } else {
                cur
            }
        }
    }

    private fun effectiveInstalledSigningCertSha256(): String {
        val injected = normalizeSha256Hex(installedSigningCertSha256Provider())
        if (injected.isNotEmpty()) return injected
        return runtimeInstalledSigningCertSha256
    }

    private fun computeSigningCertMismatch(release: AppUpdateRelease?): Boolean {
        if (release == null) return false
        val releaseCert = normalizeSha256Hex(release.signingCertSha256)
        val installedCert = effectiveInstalledSigningCertSha256()
        return releaseCert.isNotEmpty() && installedCert.isNotEmpty() && releaseCert != installedCert
    }

    private fun isCandidateReleaseBetter(
        hostA: HostState,
        releaseA: AppUpdateRelease,
        hostB: HostState,
        releaseB: AppUpdateRelease,
    ): Boolean {
        if (releaseA.versionCode != releaseB.versionCode) {
            return releaseA.versionCode > releaseB.versionCode
        }
        val semverCmp = compareAppSemverStrings(releaseA.versionName, releaseB.versionName)
        if (semverCmp != 0) {
            return semverCmp > 0
        }
        val aLive = hostA.isLive || hostA.host.connected
        val bLive = hostB.isLive || hostB.host.connected
        if (aLive != bLive) {
            return aLive
        }
        return releaseA.builtAt > releaseB.builtAt
    }

    private fun selectBestUpdateCandidate(hosts: List<HostState>): Pair<HostState, AppUpdateRelease>? {
        val wantTarget = targetPlatform.trim().lowercase()
        var bestHost: HostState? = null
        var bestRelease: AppUpdateRelease? = null
        for (hs in hosts) {
            for (rel in hs.hostedUpdates) {
                if (rel.target.trim().lowercase() != wantTarget) continue
                if (!isNewerAppUpdate(currentVersionCode, currentVersionName, rel)) continue
                if (bestRelease == null || isCandidateReleaseBetter(hs, rel, bestHost!!, bestRelease)) {
                    bestHost = hs
                    bestRelease = rel
                }
            }
        }
        return if (bestHost != null && bestRelease != null) bestHost to bestRelease else null
    }

    private fun buildSnapshotUpdatesKey(hosts: List<HostState>): String =
        hosts.joinToString(separator = "|") { hs ->
            val rels = hs.hostedUpdates.joinToString(separator = ",") { r ->
                "${r.target}/${r.releaseId}/${r.versionCode}/${r.versionName}/${r.sha256}/${r.signingCertSha256}/${r.externalUrl}"
            }
            "${hs.host.id}:${hs.updatesDir}:$rels"
        }

    private fun mergeAppUpdateDownloadState(
        base: AppUpdateDownloadState,
        incoming: AppUpdateDownloadState,
    ): AppUpdateDownloadState {
        val phase = incoming.phase.trim().ifBlank { ProtocolConstants.UPDATE_PHASE_IDLE }
        return incoming.copy(
            hostId = incoming.hostId.ifBlank { base.hostId },
            target = incoming.target.ifBlank { base.target },
            releaseId = incoming.releaseId.ifBlank { base.releaseId },
            versionName = incoming.versionName.ifBlank { base.versionName },
            versionCode = if (incoming.versionCode > 0L) incoming.versionCode else base.versionCode,
            phase = phase,
            totalBytes = if (incoming.totalBytes > 0L) incoming.totalBytes else base.totalBytes,
        )
    }

    fun onPairingInputChanged(raw: String) {
        val trimmed = raw.trim()
        if (trimmed.isEmpty()) {
            countdownJob?.cancel()
            pairedHostByConsumedCode = null
            activePairingAttemptCode = null
            _uiState.update {
                it.copy(pairingDraft = PairingDraftState())
            }
            return
        }
        if (SkeinErrorLocalizer.isPairingShortCode(trimmed)) {
            countdownJob?.cancel()
            pairedHostByConsumedCode = null
            activePairingAttemptCode = null
            _uiState.update {
                it.copy(
                    pairingDraft = PairingDraftState(
                        rawInput = raw,
                        isShortCodeHint = true,
                        parseError = UiMessageSpec.StringKeySpec(SkeinStr.pairing_short_code_hint),
                    ),
                )
            }
            return
        }
        val currentDraft = _uiState.value.pairingDraft
        if (currentDraft.rawInput == raw && (currentDraft.previewBundle != null || currentDraft.parseError != null)) {
            return
        }
        val parsed = activeClient?.parsePairingPreview(trimmed)
        if (parsed != null && parsed.isSuccess) {
            val bundle = parsed.getOrThrow()
            val nextCode = bundle.oneTimeCode.trim()
            if (pairedHostByConsumedCode?.first != nextCode) {
                pairedHostByConsumedCode = null
            }
            if (activePairingAttemptCode != nextCode) {
                activePairingAttemptCode = null
            }
            val expMs = parseIsoEpochMs(bundle.expiresAt)
            val nowMs = nowMsProvider()
            val remSec = computeRemainingSeconds(expMs, nowMs)
            val expired = expMs > 0L && remSec <= 0L
            _uiState.update {
                it.copy(
                    pairingDraft = PairingDraftState(
                        rawInput = raw,
                        previewBundle = bundle,
                        expiresAtEpochMs = expMs,
                        remainingSeconds = remSec,
                        isExpired = expired,
                    ),
                )
            }
            if (expMs > 0L && !expired) {
                startCountdownTicker()
            } else {
                countdownJob?.cancel()
            }
        } else {
            countdownJob?.cancel()
            pairedHostByConsumedCode = null
            activePairingAttemptCode = null
            val errMsg = parsed?.exceptionOrNull()?.message.orEmpty()
            _uiState.update {
                it.copy(
                    pairingDraft = PairingDraftState(
                        rawInput = raw,
                        parseError = UiMessageSpec.StringKeySpec(SkeinStr.pairing_parse_error, listOf(errMsg)),
                    ),
                )
            }
        }
    }

    fun onQrPayloadScanned(rawPayload: String) {
        vmScope.launch {
            if (_uiState.value.pairingDraft.rawInput == rawPayload) return@launch
            onPairingInputChanged(rawPayload)
        }
    }

    fun clearPairingDraft() {
        countdownJob?.cancel()
        pairedHostByConsumedCode = null
        activePairingAttemptCode = null
        _uiState.update { it.copy(pairingDraft = PairingDraftState()) }
    }

    private fun HostInfo.hasEndpointMetadata(): Boolean =
        address.isNotBlank() || relayUrl.isNotBlank()

    private fun pairingBundleCandidateHostIds(bundle: PairingBundle): List<String> {
        val trimmedName = bundle.hostName.trim()
        if (trimmedName.isEmpty()) return emptyList()
        val exact = "host-$trimmedName"
        val slug = "host-${trimmedName.lowercase().replace(Regex("[^a-z0-9-]"), "-")}"
        return if (slug == exact) listOf(exact) else listOf(exact, slug)
    }

    private fun matchesPairingBundleHostId(bundle: PairingBundle, hostId: String): Boolean =
        hostId.trim() in pairingBundleCandidateHostIds(bundle)

    private fun buildHostInfoFromPairingBundle(hostId: String, bundle: PairingBundle): HostInfo {
        val trimmedName = bundle.hostName.trim()
        val mode = if (bundle.hasDirectWss) {
            ProtocolConstants.TRANSPORT_WSS
        } else {
            ProtocolConstants.TRANSPORT_RELAY
        }
        return HostInfo(
            id = hostId,
            name = trimmedName,
            mode = mode,
            address = bundle.wssUrl.ifBlank { bundle.relay?.relayUrl.orEmpty() },
            addressCandidates = bundle.wssCandidates,
            relayUrl = bundle.relay?.relayUrl.orEmpty(),
            relayRouteId = bundle.relay?.routeId.orEmpty(),
            certFingerprintSha256 = bundle.certFingerprintSha256,
            hostPublicKeyX25519 = bundle.relay?.hostPublicKeyX25519.orEmpty(),
        )
    }

    private fun resolveHostInfoForTokenSave(hostId: String): HostInfo? {
        val trimmedId = hostId.trim()
        if (trimmedId.isEmpty()) return null
        val draftBundle = _uiState.value.pairingDraft.previewBundle
            ?.takeIf { matchesPairingBundleHostId(it, trimmedId) }

        val snapHost = activeClient?.state?.value?.snapshot?.hosts
            ?.firstOrNull { it.host.id == trimmedId }
            ?.host
        if (snapHost != null && snapHost.hasEndpointMetadata()) {
            return if (snapHost.addressCandidates.isEmpty() && draftBundle != null && draftBundle.wssCandidates.isNotEmpty()) {
                snapHost.copy(addressCandidates = draftBundle.wssCandidates)
            } else {
                snapHost
            }
        }

        val uiHost = _uiState.value.hosts
            .firstOrNull { it.host.id == trimmedId }
            ?.host
        if (uiHost != null && uiHost.hasEndpointMetadata()) {
            return if (uiHost.addressCandidates.isEmpty() && draftBundle != null && draftBundle.wssCandidates.isNotEmpty()) {
                uiHost.copy(addressCandidates = draftBundle.wssCandidates)
            } else {
                uiHost
            }
        }

        if (draftBundle != null) {
            val fromBundle = buildHostInfoFromPairingBundle(trimmedId, draftBundle)
            if (fromBundle.hasEndpointMetadata()) {
                return fromBundle
            }
        }
        return null
    }

    private fun persistHostInfoIfLive(host: HostInfo, token: String = "") {
        if (_uiState.value.demoMode || host.id.isBlank()) return
        val saved = runCatching {
            if (token.isNotBlank()) {
                tokenStore.saveHost(host, token)
            } else {
                tokenStore.saveHost(host)
            }
        }.isSuccess
        if (saved) {
            mapLock.withLock {
                lastPersistedCandidatesByHost[host.id] = host.addressCandidates
            }
        }
    }

    fun submitPairingAndConnect() {
        val draft = _uiState.value.pairingDraft
        val bundle = draft.previewBundle ?: return
        if (draft.isPairingInFlight) return
        val client = activeClient ?: return

        val oneTimeCode = bundle.oneTimeCode.trim()
        val candidateHostIds = pairingBundleCandidateHostIds(bundle)
        val reuseHostId = pairedHostByConsumedCode
            ?.takeIf { oneTimeCode.isNotEmpty() && it.first == oneTimeCode }
            ?.second

        cancelAllToastJobs()
        _uiState.update {
            it.copy(
                pairingDraft = it.pairingDraft.copy(isPairingInFlight = true),
                bannerMessage = null,
                toasts = emptyList(),
            )
        }
        vmScope.launch {
            if (reuseHostId != null) {
                val result = client.connectHost(reuseHostId)
                if (activeClient !== client) return@launch
                result.onSuccess {
                    val updatedHost = resolveHostInfoForTokenSave(reuseHostId)
                    if (updatedHost != null) {
                        persistHostInfoIfLive(updatedHost)
                    }
                    pairedHostByConsumedCode = null
                    activePairingAttemptCode = null
                    countdownJob?.cancel()
                    _uiState.update {
                        it.copy(
                            pairingDraft = PairingDraftState(),
                            detailRoute = null,
                            currentTab = MainTab.HOSTS,
                            usageQuotasDrawerOpen = false,
                        )
                    }
                    syncNotificationForegroundPolicy()
                }.onFailure { err ->
                    updateStateWithToast(
                        title = SkeinErrorLocalizer.fromThrowable(err),
                        tone = SkeinToastTone.DANGER,
                    ) {
                        it.copy(pairingDraft = it.pairingDraft.copy(isPairingInFlight = false))
                    }
                }
                return@launch
            }

            val priorTokensByHostId = if (!_uiState.value.demoMode) {
                candidateHostIds.associateWith { hid ->
                    runCatching { tokenStore.getToken(hid) }.getOrNull()
                }
            } else {
                emptyMap()
            }

            if (oneTimeCode.isNotEmpty()) {
                activePairingAttemptCode = oneTimeCode
            }
            val result = client.registerAndConnectPairing(draft.rawInput.trim())
            if (activeClient !== client) return@launch
            result.onSuccess { host ->
                val hostToPersist = if (host.addressCandidates.isEmpty() && bundle.wssCandidates.isNotEmpty()) {
                    host.copy(addressCandidates = bundle.wssCandidates)
                } else {
                    host
                }
                persistHostInfoIfLive(hostToPersist)
                pairedHostByConsumedCode = null
                activePairingAttemptCode = null
                countdownJob?.cancel()
                _uiState.update {
                    it.copy(
                        pairingDraft = PairingDraftState(),
                        detailRoute = null,
                        currentTab = MainTab.HOSTS,
                        usageQuotasDrawerOpen = false,
                    )
                }
                syncNotificationForegroundPolicy()
            }.onFailure { err ->
                if (!_uiState.value.demoMode) {
                    val issuedMatch = candidateHostIds.firstNotNullOfOrNull { hid ->
                        val currentToken = runCatching { tokenStore.getToken(hid) }.getOrNull()
                        val priorToken = priorTokensByHostId[hid]
                        if (!currentToken.isNullOrBlank() && currentToken != priorToken) {
                            hid to currentToken
                        } else {
                            null
                        }
                    }
                    if (issuedMatch != null) {
                        val (issuedHostId, currentToken) = issuedMatch
                        val fullHost = resolveHostInfoForTokenSave(issuedHostId)
                            ?: buildHostInfoFromPairingBundle(issuedHostId, bundle)
                        persistHostInfoIfLive(fullHost, currentToken)
                        if (oneTimeCode.isNotEmpty()) {
                            pairedHostByConsumedCode = oneTimeCode to issuedHostId
                        }
                    }
                }
                updateStateWithToast(
                    title = SkeinErrorLocalizer.fromThrowable(err),
                    tone = SkeinToastTone.DANGER,
                ) {
                    it.copy(pairingDraft = it.pairingDraft.copy(isPairingInFlight = false))
                }
            }
        }
    }

    fun connectHost(hostId: String) {
        val client = activeClient ?: return
        val trimmed = hostId.trim()
        if (trimmed.isEmpty()) return
        launchHostConnectWithRetry(
            client = client,
            hostId = trimmed,
            isReconnect = false,
        )
    }

    fun disconnectHost(hostId: String) {
        val trimmed = hostId.trim()
        if (trimmed.isNotEmpty()) {
            val (prevJob, retrySnapshot, failedSnapshot) = mapLock.withLock {
                hostConnectGen[trimmed] = (hostConnectGen[trimmed] ?: 0L) + 1L
                val cancelled = hostConnectJobs.remove(trimmed)
                manualDisconnectHostIds.add(trimmed)
                connectingHostIds.remove(trimmed)
                hostDialStartedAtMs.remove(trimmed)
                retryingHostAttemptsMap.remove(trimmed)
                connectionFailedHostIdSet.remove(trimmed)
                if (_uiState.value.projectDirBrowser.hostId == trimmed) {
                    projectBrowseRequestSeq += 1L
                }
                Triple(cancelled, retryingHostAttemptsMap.toMap(), connectionFailedHostIdSet.toSet())
            }
            prevJob?.cancel()
            dismissToastByKey(hostFailedToastKey(trimmed))
            _uiState.update { cur ->
                val updatedHosts = cur.hosts.map { hs ->
                    if (hs.host.id == trimmed && (hs.isConnectingOrSyncing || hs.lastError != null)) {
                        hs.copy(
                            host = hs.host.copy(connected = false),
                            phase = ProtocolConstants.PHASE_DISCONNECTED,
                            lastError = null,
                        )
                    } else {
                        hs
                    }
                }
                cur.copy(
                    hosts = updatedHosts,
                    retryingHostAttempts = retrySnapshot,
                    connectionFailedHostIds = failedSnapshot,
                    projectDirBrowser = if (cur.projectDirBrowser.hostId == trimmed) {
                        ProjectDirBrowserState()
                    } else {
                        cur.projectDirBrowser
                    },
                )
            }
        }
        flushHostSeq(hostId, force = true)
        syncBackgroundKeepAlive()
        val client = activeClient ?: return
        vmScope.launch {
            client.disconnectHost(hostId).onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    /**
     * Called when the mobile app returns to the foreground (Android `onStart` / unlock,
     * iOS `scenePhase == .active` / protected data unlock). Wakes sleeping reconnect timers
     * and runs fast liveness pings so stale half-open sockets recover immediately without
     * waiting for backoff or aborting a freshly started dial.
     */
    fun onAppForeground() {
        setAppInForeground(true)
        if (isUsageScreenVisible()) {
            refreshUsage(forcePricing = false, silent = _uiState.value.usageSummary != null)
            if (isUsageQuotasDrawerVisible()) {
                refreshUsageQuotas(forceRefresh = false, silent = _uiState.value.usageQuotas != null)
            }
            syncUsageAutoRefreshTicker(reset = true)
        }
        vmScope.launch {
            if (_uiState.value.demoMode) return@launch
            val client = activeClient ?: return@launch
            if (!hasOnlyFreshInFlightDials(client)) {
                client.resumeConnections()
            }
            resumeDisconnectedHostsWithRetry(client)
            hydrateOpenIncompleteTimelineIfLive()
        }
    }

    fun setAppInForeground(inForeground: Boolean) {
        appInForeground = inForeground
        runCatching { liveActivityBridge.setAppInForeground(inForeground) }
        runCatching { notificationBridge.setAppInForeground(inForeground) }
        runCatching { backgroundKeepAliveBridge.setAppInForeground(inForeground) }
        if (inForeground) {
            when (val route = _uiState.value.detailRoute) {
                is DetailRoute.ThreadTimeline -> {
                    runCatching { notificationBridge.cancelForSession(route.sessionId) }
                    scheduleUnreadReadDwell(route.sessionId)
                }
                is DetailRoute.Approvals -> runCatching { notificationBridge.cancelApprovals() }
                else -> Unit
            }
        } else {
            cancelPendingUnreadDwell()
            if (mapLock.withLock { draftPersistDirty }) {
                flushComposerDraftsNow(_uiState.value)
            }
            runCatching { activeClient?.trimMemory() }
        }
        syncBackgroundKeepAlive()
        syncUsageAutoRefreshTicker()
    }

    /**
     * Responds to OS memory-pressure callbacks (Android `onTrimMemory` / `onLowMemory`,
     * iOS `UIApplicationDidReceiveMemoryWarningNotification`) by evicting non-essential
     * UI state caches, releasing bitmap / UI render caches, and requesting Go heap trimming.
     */
    fun onMemoryPressure(severe: Boolean) {
        val beforeTimelines = if (severe) _uiState.value.timelines else null
        val beforeActiveSid = if (severe) {
            (_uiState.value.detailRoute as? DetailRoute.ThreadTimeline)?.sessionId
        } else {
            null
        }
        _uiState.update { cur ->
            val activeSid = (cur.detailRoute as? DetailRoute.ThreadTimeline)?.sessionId
            val activeSession = activeSid?.let { cur.findSession(it) }
            val activeWorktreeId = activeSession?.worktreeId.orEmpty()
            val activeProjectKey = activeSession?.projectId
                ?.takeIf { it.isNotBlank() }
                ?.let { "project:$it" }
                .orEmpty()
            val trimmedDiffs = if (cur.diffs.isEmpty()) {
                cur.diffs
            } else {
                cur.diffs.mapValues { (key, diff) ->
                    val keepPatch = !severe &&
                        diff.patch.isNotEmpty() &&
                        ((activeWorktreeId.isNotBlank() && (key == activeWorktreeId || diff.worktreeId == activeWorktreeId)) ||
                            (!activeSid.isNullOrBlank() && key == activeSid))
                    if (keepPatch || diff.patch.isEmpty()) diff else diff.copy(patch = "")
                }
            }
            val trimmedWorktreeFiles = when {
                severe -> emptyMap()
                cur.worktreeFiles.isEmpty() -> cur.worktreeFiles
                else -> cur.worktreeFiles.filterKeys { key ->
                    (activeWorktreeId.isNotBlank() && key == activeWorktreeId) ||
                        (activeProjectKey.isNotBlank() && key == activeProjectKey)
                }
            }
            cur.copy(
                artifactsByWorkspace = emptyMap(),
                backupsByWorkspace = emptyMap(),
                memoriesByProject = emptyMap(),
                activeTablePreview = if (cur.detailRoute is DetailRoute.ThreadTimeline) {
                    cur.activeTablePreview
                } else {
                    null
                },
                archivedSessions = when (cur.detailRoute) {
                    is DetailRoute.ArchivedSessions -> cur.archivedSessions
                    is DetailRoute.ThreadTimeline -> if (activeSid.isNullOrBlank()) {
                        emptyList()
                    } else {
                        cur.archivedSessions.filter { it.id == activeSid }
                    }
                    else -> emptyList()
                },
                timelines = if (severe) trimNonVisibleTimelines(cur.timelines, activeSid) else cur.timelines,
                diffs = trimmedDiffs,
                worktreeFiles = trimmedWorktreeFiles,
            )
        }
        if (severe && beforeTimelines != null) {
            val afterHeavy = _uiState.value.timelines.filterValues { timelineHasHeavyContent(it) }.keys
            val stripped = beforeTimelines.keys.filter { sid ->
                sid != beforeActiveSid &&
                    timelineHasHeavyContent(beforeTimelines[sid] ?: return@filter false) &&
                    sid !in afterHeavy
            }
            if (stripped.isNotEmpty()) {
                mapLock.withLock { memoryTrimmedSessionIds.addAll(stripped) }
            }
        }
        if (severe) {
            runCatching { clearAllMobileUiCaches() }
        } else {
            runCatching { WorkspaceImageBitmapCache.trimToMaxBytes(16L * 1024L * 1024L) }
            runCatching { ProjectIconBitmapCache.trimToMaxBytes(4L * 1024L * 1024L) }
        }
        val keepSid = (_uiState.value.detailRoute as? DetailRoute.ThreadTimeline)?.sessionId
        runCatching { activeClient?.trimMemory(keepSid) }
    }

    /**
     * Called by platform network monitors (Android `ConnectivityManager.NetworkCallback`,
     * Doze exit, UID unblocked, iOS `NWPathMonitor`) when the active network interface changes
     * or connectivity returns so background WSS/Relay tunnels recover immediately without
     * waiting for backoff.
     */
    fun onNetworkAvailable() {
        val nowMs = nowMsProvider()
        val shouldRun = mapLock.withLock {
            val last = lastNetworkResumeHandledMs
            if (last != Long.MIN_VALUE && nowMs - last < NETWORK_RESUME_MIN_INTERVAL_MS) {
                false
            } else {
                lastNetworkResumeHandledMs = nowMs
                true
            }
        }
        if (!shouldRun) return
        vmScope.launch {
            if (_uiState.value.demoMode) return@launch
            val client = activeClient ?: return@launch
            // Network changes still always probe via Go. ResumeConnections no longer aborts a
            // fresh dial; skip only the Kotlin launcher when every host is already one.
            client.resumeConnections()
            if (!hasOnlyFreshInFlightDials(client)) {
                resumeDisconnectedHostsWithRetry(client)
            }
            hydrateOpenIncompleteTimelineIfLive()
        }
    }

    private fun hasOnlyFreshInFlightDials(client: SkeinMobileClient): Boolean {
        val hosts = client.state.value.snapshot.hosts.ifEmpty { _uiState.value.hosts }
        if (hosts.isEmpty()) return false
        val nowMs = nowMsProvider()
        val (manualIds, freshDialIds) = mapLock.withLock {
            val fresh = hostDialStartedAtMs.entries
                .filter { (_, startedAt) -> startedAt > 0L && nowMs - startedAt < FOREGROUND_DIAL_PROTECT_MS }
                .mapTo(HashSet()) { it.key }
            manualDisconnectHostIds.toSet() to fresh
        }
        if (freshDialIds.isEmpty()) return false
        var sawActiveTarget = false
        for (hs in hosts) {
            val hid = hs.host.id.trim()
            if (hid.isEmpty() || hid in manualIds) continue
            sawActiveTarget = true
            if (hs.isLive || hs.isSyncing || hs.phase == ProtocolConstants.PHASE_DISCONNECTED) {
                return false
            }
            if (hid !in freshDialIds) {
                return false
            }
        }
        return sawActiveTarget
    }

    private fun resumeDisconnectedHostsWithRetry(client: SkeinMobileClient) {
        if (activeClient !== client || _uiState.value.demoMode) return
        val hosts = client.state.value.snapshot.hosts.ifEmpty { _uiState.value.hosts }
        val securityHostId = _uiState.value.securityAlert?.hostId.orEmpty()
        val unlockedBridgeConnectingIds = mutableListOf<String>()
        var updatedFailedSnapshot: Set<String>? = null
        hosts.forEach { hs ->
            val hid = hs.host.id.trim()
            if (hid.isEmpty()) return@forEach
            if (hid == securityHostId || isSecurityErrorCode(hs.lastError?.errorCode)) return@forEach
            if (hs.autoReconnectActive) {
                val cleared = mapLock.withLock {
                    if (hid !in manualDisconnectHostIds && connectionFailedHostIdSet.remove(hid)) {
                        updatedFailedSnapshot = connectionFailedHostIdSet.toSet()
                        true
                    } else {
                        false
                    }
                }
                if (cleared) {
                    unlockedBridgeConnectingIds += hid
                }
                return@forEach
            }
            if (hs.isConnectingOrSyncing) {
                // Go Pool.ResumeConnections() already started reconnecting this host; do NOT
                // invoke connectHost() (which would cancel Go's in-flight dial). Just lift any
                // stale lockout so the UI reflects the active reconnection.
                val cleared = mapLock.withLock {
                    if (hid !in manualDisconnectHostIds && connectionFailedHostIdSet.remove(hid)) {
                        updatedFailedSnapshot = connectionFailedHostIdSet.toSet()
                        true
                    } else {
                        false
                    }
                }
                if (cleared) {
                    unlockedBridgeConnectingIds += hid
                }
                return@forEach
            }
            if (hs.phase != ProtocolConstants.PHASE_DISCONNECTED) return@forEach
            val shouldStart = mapLock.withLock {
                hid !in manualDisconnectHostIds && hid !in connectingHostIds
            }
            if (shouldStart) {
                launchHostConnectWithRetry(
                    client = client,
                    hostId = hid,
                    isReconnect = true,
                )
            }
        }
        if (unlockedBridgeConnectingIds.isNotEmpty()) {
            unlockedBridgeConnectingIds.forEach { hid ->
                dismissToastByKey(hostFailedToastKey(hid))
            }
            val failedSnap = updatedFailedSnapshot
            if (failedSnap != null) {
                _uiState.update { it.copy(connectionFailedHostIds = failedSnap) }
            }
        }
    }

    fun removeHost(hostId: String) {
        val trimmed = hostId.trim()
        if (trimmed.isNotEmpty()) {
            val (prevJob, retrySnapshot, failedSnapshot) = mapLock.withLock {
                hostConnectGen[trimmed] = (hostConnectGen[trimmed] ?: 0L) + 1L
                val cancelled = hostConnectJobs.remove(trimmed)
                manualDisconnectHostIds.remove(trimmed)
                connectingHostIds.remove(trimmed)
                hostDialStartedAtMs.remove(trimmed)
                retryingHostAttemptsMap.remove(trimmed)
                connectionFailedHostIdSet.remove(trimmed)
                if (_uiState.value.projectDirBrowser.hostId == trimmed) {
                    projectBrowseRequestSeq += 1L
                }
                Triple(cancelled, retryingHostAttemptsMap.toMap(), connectionFailedHostIdSet.toSet())
            }
            prevJob?.cancel()
            dismissToastByKey(hostFailedToastKey(trimmed))
            _uiState.update { cur ->
                cur.copy(
                    retryingHostAttempts = retrySnapshot,
                    connectionFailedHostIds = failedSnapshot,
                    projectDirBrowser = if (cur.projectDirBrowser.hostId == trimmed) {
                        ProjectDirBrowserState()
                    } else {
                        cur.projectDirBrowser
                    },
                )
            }
        }
        val client = activeClient ?: return
        val preState = _uiState.value
        val preRemovedProjectIds = preState.projects
            .filter { it.hostId == hostId || (trimmed.isNotEmpty() && it.hostId == trimmed) }
            .mapTo(HashSet()) { it.id }
        val preRemovedSessionIds = (preState.sessions + preState.archivedSessions)
            .filter { it.hostId == hostId || (trimmed.isNotEmpty() && it.hostId == trimmed) }
            .mapTo(HashSet()) { it.id }
        vmScope.launch {
            client.removeHost(hostId)
            if (!_uiState.value.demoMode) {
                runCatching { tokenStore.removeHost(hostId) }
            }
            val allRemovedProjectIds = HashSet(preRemovedProjectIds)
            val allRemovedSessionIds = HashSet(preRemovedSessionIds)
            var draftsChanged = false
            _uiState.update { cur ->
                cur.projects.forEach { p ->
                    if (p.hostId == hostId || (trimmed.isNotEmpty() && p.hostId == trimmed)) {
                        allRemovedProjectIds.add(p.id)
                    }
                }
                (cur.sessions + cur.archivedSessions).forEach { s ->
                    if (s.hostId == hostId || (trimmed.isNotEmpty() && s.hostId == trimmed)) {
                        allRemovedSessionIds.add(s.id)
                    }
                }
                val hostPrefix = "$hostId|"
                val trimmedPrefix = if (trimmed.isNotEmpty()) "$trimmed|" else hostPrefix
                val remainingEntries = SidebarGroupingFallback.buildSidebarHostScopeEntries(
                    hosts = cur.hosts.filterNot { it.host.id == trimmed || it.host.id == hostId },
                    projects = cur.projects.filterNot { it.hostId == hostId || it.hostId == trimmed },
                    sessions = cur.sessions.filterNot { it.hostId == hostId || it.hostId == trimmed },
                )
                val nextSelectedHostFilterId = SidebarGroupingFallback.normalizeSidebarHostFilter(
                    hostId = cur.selectedHostFilterId,
                    entries = remainingEntries,
                )
                val nextSessionDrafts = if (allRemovedSessionIds.isEmpty()) {
                    cur.sessionDrafts
                } else {
                    cur.sessionDrafts.filterKeys { it !in allRemovedSessionIds }
                }
                val nextNewSessionDrafts = cur.newSessionDrafts.filterValues { draft ->
                    draft.hostId != hostId &&
                        (trimmed.isEmpty() || draft.hostId != trimmed) &&
                        draft.projectId !in allRemovedProjectIds
                }
                draftsChanged = nextSessionDrafts != cur.sessionDrafts || nextNewSessionDrafts != cur.newSessionDrafts
                cur.copy(
                    selectedHostFilterId = nextSelectedHostFilterId,
                    preselectedProjectHostId = if (cur.preselectedProjectHostId == trimmed || cur.preselectedProjectHostId == hostId) "" else cur.preselectedProjectHostId,
                    archivedSessions = cur.archivedSessions.filterNot { it.hostId == hostId || it.hostId == trimmed },
                    artifactsByWorkspace = cur.artifactsByWorkspace.filterKeys { !it.startsWith(hostPrefix) && !it.startsWith(trimmedPrefix) },
                    backupsByWorkspace = cur.backupsByWorkspace.filterKeys { !it.startsWith(hostPrefix) && !it.startsWith(trimmedPrefix) },
                    memoriesByProject = cur.memoriesByProject.filterKeys { it !in allRemovedProjectIds },
                    pushStatusByHost = cur.pushStatusByHost - hostId - trimmed,
                    pairedClientsByHost = cur.pairedClientsByHost - hostId - trimmed,
                    officeToolchainByHost = cur.officeToolchainByHost - hostId - trimmed,
                    sessionDrafts = nextSessionDrafts,
                    draftDiscardSeqBySession = if (allRemovedSessionIds.isEmpty()) {
                        cur.draftDiscardSeqBySession
                    } else {
                        cur.draftDiscardSeqBySession.filterKeys { it !in allRemovedSessionIds }
                    },
                    newSessionDrafts = nextNewSessionDrafts,
                    nonPlanAccessModeBySession = cur.nonPlanAccessModeBySession.filterKeys { it !in allRemovedSessionIds },
                    pendingAnnotationsBySession = cur.pendingAnnotationsBySession.filterKeys { it !in allRemovedSessionIds },
                    dismissedSessionErrorKeys = cur.dismissedSessionErrorKeys.filterKeys { it !in allRemovedSessionIds },
                )
            }
            if (draftsChanged) {
                flushComposerDraftsNow(_uiState.value)
            }
            allRemovedSessionIds.forEach { sid ->
                attentionPingHistoryBySession.remove(sid)
                chattyOfferShownAtBySession.remove(sid)
            }
            hydratedBaselineHosts.remove(hostId)
            if (trimmed.isNotEmpty()) {
                hydratedBaselineHosts.remove(trimmed)
            }
            if (pairedHostByConsumedCode?.second == hostId || pairedHostByConsumedCode?.second == trimmed) {
                pairedHostByConsumedCode = null
            }
            mapLock.withLock {
                connectingHostIds.remove(hostId)
                if (trimmed.isNotEmpty()) connectingHostIds.remove(trimmed)
                if (hostId !in hostConnectJobs && (trimmed.isEmpty() || trimmed !in hostConnectJobs)) {
                    hostConnectGen.remove(hostId)
                    if (trimmed.isNotEmpty()) hostConnectGen.remove(trimmed)
                }
                lastPersistedSeqByHost.remove(hostId)
                lastSeqFlushMsByHost.remove(hostId)
                lastPersistedCandidatesByHost.remove(hostId)
                lastRegisteredPushSignatureByHost.remove(hostId)
                inFlightPushSignatureByHost.remove(hostId)
                if (trimmed.isNotEmpty()) {
                    lastPersistedSeqByHost.remove(trimmed)
                    lastSeqFlushMsByHost.remove(trimmed)
                    lastPersistedCandidatesByHost.remove(trimmed)
                    lastRegisteredPushSignatureByHost.remove(trimmed)
                    inFlightPushSignatureByHost.remove(trimmed)
                }
                val policyPrefix = "$hostId:"
                val trimmedPolicyPrefix = if (trimmed.isNotEmpty()) "$trimmed:" else policyPrefix
                peerPolicySeq.keys.removeAll { it.startsWith(policyPrefix) || it.startsWith(trimmedPolicyPrefix) }
                optimisticPeerPolicyKeys.remove(hostId)
                if (trimmed.isNotEmpty()) optimisticPeerPolicyKeys.remove(trimmed)
                optimisticPeerPolicyKeys.removeAll(allRemovedProjectIds)
            }
            syncBackgroundKeepAlive()
        }
    }

    fun hydrateHost(hostId: String) {
        val client = activeClient ?: return
        vmScope.launch {
            client.hydrateHostWorkspace(hostId).onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    fun hydrateSessionTimeline(hostId: String, sessionId: String) {
        val trimmedHost = hostId.trim()
        val trimmedSession = sessionId.trim()
        if (trimmedHost.isEmpty() || trimmedSession.isEmpty()) return
        val client = activeClient ?: return
        val added = mapLock.withLock { hydratingTimelineSessionIds.add(trimmedSession) }
        if (!added) return
        vmScope.launch {
            try {
                client.hydrateSessionTimeline(trimmedHost, trimmedSession)
            } finally {
                if (activeClient === client) {
                    mapLock.withLock { hydratingTimelineSessionIds.remove(trimmedSession) }
                }
            }
        }
    }

    private fun hydrateOpenIncompleteTimelineIfLive() {
        val state = _uiState.value
        if (state.demoMode) return
        val openSid = (state.detailRoute as? DetailRoute.ThreadTimeline)?.sessionId?.trim().orEmpty()
        if (openSid.isEmpty()) return
        val tl = state.timelines[openSid]
        if (tl != null && !tl.timelineIncomplete) return
        val sess = state.findSession(openSid)
        val hostState = state.resolveHostState(sess?.hostId.orEmpty())
        if (hostState != null && hostState.host.id.isNotBlank() && hostState.isLive) {
            hydrateSessionTimeline(hostState.host.id, openSid)
        }
    }

    fun addHostManually(
        name: String,
        mode: String,
        address: String,
        token: String = "",
        autoConnect: Boolean = true,
    ) {
        val trimmedAddress = address.trim()
        if (trimmedAddress.isEmpty()) return
        val resolvedName = name.trim().ifEmpty { trimmedAddress }
        val resolvedMode = mode.trim().ifEmpty {
            if (trimmedAddress.lowercase().startsWith("ssh://")) {
                ProtocolConstants.TRANSPORT_SSH
            } else {
                ProtocolConstants.TRANSPORT_LOCAL
            }
        }
        val hostId = "host-${resolvedName.lowercase().replace(Regex("[^a-z0-9-]"), "-")}-${randomUuidString().take(4)}"
        val host = HostInfo(
            id = hostId,
            name = resolvedName,
            mode = resolvedMode,
            address = trimmedAddress,
        )
        val client = activeClient ?: return
        vmScope.launch {
            client.addHostManually(host, token.trim(), 0L).onSuccess { registered ->
                persistHostInfoIfLive(registered, token.trim())
                if (autoConnect) {
                    connectHost(registered.id)
                }
            }.onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    fun createPairInvite(hostId: String) {
        val client = activeClient ?: return
        vmScope.launch {
            client.createPairInvite(hostId).onSuccess { bundle ->
                val expMs = parseIsoEpochMs(bundle.expiresAt)
                val remSec = computeRemainingSeconds(expMs, nowMsProvider())
                _uiState.update {
                    it.copy(
                        activePairInvite = bundle,
                        pairInviteRemainingSec = remSec,
                    )
                }
                if (expMs > 0L && remSec > 0L) {
                    startInviteCountdownTicker(expMs)
                } else {
                    inviteCountdownJob?.cancel()
                }
            }.onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    fun dismissPairInvite() {
        inviteCountdownJob?.cancel()
        _uiState.update { it.copy(activePairInvite = null, pairInviteRemainingSec = 0L) }
    }

    fun refreshPairedClients(hostId: String) {
        val client = activeClient ?: return
        vmScope.launch {
            client.listPairedClients(hostId).onSuccess { list ->
                _uiState.update { cur ->
                    cur.copy(pairedClientsByHost = cur.pairedClientsByHost + (hostId to list))
                }
            }.onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    fun revokePairedClient(hostId: String, clientId: String) {
        val client = activeClient ?: return
        vmScope.launch {
            client.revokePairedClient(hostId, clientId).onSuccess {
                refreshPairedClients(hostId)
            }.onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    // --- Sidebar, Preferences & Modals ---

    fun setGroupMode(mode: SessionGroupMode) {
        val normalized = SidebarGroupingFallback.normalizeGroupMode(mode)
        preferences.setSessionGroupMode(normalized)
        activeClient?.setPreferredSessionGrouping(normalized, _uiState.value.sortOrder)
        _uiState.update { cur ->
            val recomputed = computeGroupedSessions(normalized, cur.sortOrder, "", cur)
            val modeChanged = cur.groupMode != normalized
            cur.copy(
                groupMode = normalized,
                sidebarView = SidebarViewMode.fromGroupMode(normalized),
                groupedSessions = recomputed,
                sessionsScrollPosition = if (modeChanged) SessionsScrollPosition() else cur.sessionsScrollPosition,
            )
        }
    }

    fun setSelectedHostFilter(hostId: String) {
        _uiState.update { cur ->
            val entries = SidebarGroupingFallback.buildSidebarHostScopeEntries(
                hosts = cur.hosts,
                projects = cur.projects,
                sessions = cur.sessions,
            )
            val norm = SidebarGroupingFallback.normalizeSidebarHostFilter(hostId, entries)
            if (cur.selectedHostFilterId == norm) {
                cur
            } else {
                cur.copy(
                    selectedHostFilterId = norm,
                    sessionsScrollPosition = SessionsScrollPosition(),
                )
            }
        }
    }

    fun setSortOrder(order: SessionSortOrder) {
        preferences.setSessionSortOrder(order)
        activeClient?.setPreferredSessionGrouping(_uiState.value.groupMode, order)
        _uiState.update { cur ->
            val recomputed = computeGroupedSessions(cur.groupMode, order, "", cur)
            cur.copy(
                sortOrder = order,
                groupedSessions = recomputed,
            )
        }
    }

    fun toggleGroupCollapsed(groupKey: String) {
        val key = groupKey.trim()
        if (key.isEmpty()) return
        _uiState.update { cur ->
            val next = if (key in cur.collapsedGroupKeys) {
                cur.collapsedGroupKeys - key
            } else {
                cur.collapsedGroupKeys + key
            }
            cur.copy(collapsedGroupKeys = next)
        }
    }

    fun groupedSessions(
        groupMode: SessionGroupMode = _uiState.value.groupMode,
        sortOrder: SessionSortOrder = _uiState.value.sortOrder,
        query: String = "",
    ): List<SidebarGroup> = computeGroupedSessions(groupMode, sortOrder, query, _uiState.value)

    private fun computeGroupedSessions(
        groupMode: SessionGroupMode,
        sortOrder: SessionSortOrder,
        query: String,
        state: SkeinUiState,
    ): List<SidebarGroup> {
        val normalizedMode = SidebarGroupingFallback.normalizeGroupMode(groupMode)
        return SidebarGroupingFallback.sanitizeGroups(
            SidebarGroupingFallback.groupSessions(state.toGroupingSnapshot(), normalizedMode, sortOrder, query),
        )
    }

    fun setSidebarView(mode: SidebarViewMode) {
        setGroupMode(
            if (mode == SidebarViewMode.ATTENTION) {
                SessionGroupMode.ATTENTION
            } else {
                SessionGroupMode.PROJECTS
            },
        )
    }

    fun setInsetCards(enabled: Boolean) {
        preferences.setInsetCards(enabled)
        _uiState.update { it.copy(insetCards = enabled) }
    }

    fun setDiffOrder(mode: DiffOrderMode) {
        preferences.setDiffOrder(mode)
        _uiState.update { it.copy(diffOrder = mode) }
    }

    fun setShowArchivedSessions(show: Boolean) {
        _uiState.update { it.copy(showArchivedSessions = show) }
        if (show) {
            refreshArchivedSessions()
        }
    }

    fun setDefaultHarness(harness: String) {
        val trimmed = harness.trim().ifEmpty { ProtocolConstants.HARNESS_CODEX }
        preferences.setDefaultHarness(trimmed)
        _uiState.update { it.copy(defaultHarness = trimmed) }
    }

    fun setDefaultAccessMode(mode: String) {
        val trimmed = mode.trim().ifEmpty { ProtocolConstants.ACCESS_FULL_AUTO }
        preferences.setDefaultAccessMode(trimmed)
        _uiState.update { it.copy(defaultAccessMode = trimmed) }
    }

    fun setApprovalPolicy(mode: ApprovalPolicyMode) {
        preferences.setApprovalPolicy(mode)
        _uiState.update { it.copy(approvalPolicy = mode) }
    }

    fun toggleStarredModel(modelKey: String) {
        val key = modelKey.trim()
        if (key.isEmpty()) return
        val next = _uiState.value.starredModels.toMutableSet().apply {
            if (!add(key)) remove(key)
        }.toSet()
        preferences.setStarredModels(next)
        _uiState.update { it.copy(starredModels = next) }
    }

    fun setSoundPrefs(prefs: NotificationSoundPrefs) {
        preferences.setSoundPrefs(prefs)
        soundPlayer.setPrefs(prefs)
        _uiState.update { it.copy(soundPrefs = prefs) }
    }

    fun playTestSoundCue(cue: SkeinSoundCue) {
        soundPlayer.play(cue)
    }

    fun setLiveUpdatesEnabled(enabled: Boolean) {
        preferences.setLiveUpdatesEnabled(enabled)
        _uiState.update { it.copy(liveUpdatesEnabled = enabled) }
        runCatching { liveActivityBridge.setEnabled(enabled) }
        if (enabled) {
            forwardLiveActivity(_uiState.value.liveActivitySnapshot)
        } else {
            wasLiveActivityActive = false
        }
        syncBackgroundKeepAlive()
        syncPushRegistrationAllHosts()
    }

    fun setNotificationPrefs(prefs: MobileNotificationPrefs) {
        val prevRemote = _uiState.value.notificationPrefs.remotePushEnabled
        preferences.setNotificationPrefs(prefs)
        _uiState.update { it.copy(notificationPrefs = prefs) }
        syncNotificationForegroundPolicy()
        syncBackgroundKeepAlive()
        syncPushRegistrationAllHosts(unregisterWhenDisabled = prevRemote && !prefs.remotePushEnabled)
    }

    fun setAutoSummonPeek(enabled: Boolean) {
        preferences.setAutoSummonPeek(enabled)
        _uiState.update { it.copy(autoSummonPeek = enabled) }
        if (!enabled) {
            autoSummonPeekJob?.cancel()
            autoSummonPeekJob = null
        }
    }

    fun setDoneInSightQuiet(enabled: Boolean) {
        preferences.setDoneInSightQuiet(enabled)
        _uiState.update { it.copy(doneInSightQuiet = enabled) }
    }

    fun setWaitingEscalationEnabled(enabled: Boolean) {
        preferences.setWaitingEscalationEnabled(enabled)
        _uiState.update { it.copy(waitingEscalationEnabled = enabled) }
        if (!enabled) {
            escalationJob?.cancel()
            escalationJob = null
            escalationTierByApprovalId.clear()
            _uiState.update { it.copy(escalatedApprovalTiers = emptyMap()) }
        } else {
            evaluateWaitingEscalations(nowMs = nowMsProvider(), isBaseline = true)
        }
    }

    fun setChattyMuteSuggestionEnabled(enabled: Boolean) {
        preferences.setChattyMuteSuggestionEnabled(enabled)
        _uiState.update { it.copy(chattyMuteSuggestionEnabled = enabled) }
    }

    fun recordComposerTyping() {
        lastComposerTypingAtMs = nowMsProvider()
        if (autoSummonPeekJob?.isActive == true) {
            scheduleAutoSummonPeekIfEligible()
        }
    }

    fun openApprovalPeek() {
        autoSummonPeekJob?.cancel()
        autoSummonPeekJob = null
        _uiState.update { cur ->
            if (cur.approvals.isEmpty()) {
                cur.copy(peekSheetOpen = false, peekIndex = 0)
            } else {
                val effectiveDeferred = if (cur.peekApprovalQueue.isEmpty()) emptySet() else cur.deferredApprovalIds
                cur.copy(
                    deferredApprovalIds = effectiveDeferred,
                    peekSheetOpen = true,
                    peekIndex = 0,
                )
            }
        }
    }

    fun closeApprovalPeek() {
        autoSummonPeekJob?.cancel()
        autoSummonPeekJob = null
        _uiState.update { it.copy(peekSheetOpen = false) }
    }

    fun deferCurrentPeekApproval() {
        _uiState.update { cur ->
            val queue = cur.peekApprovalQueue
            if (queue.isEmpty()) {
                cur.copy(peekSheetOpen = false, peekIndex = 0)
            } else {
                val safeIdx = cur.peekIndex.coerceIn(0, queue.lastIndex)
                val target = queue[safeIdx]
                val nextDeferred = cur.deferredApprovalIds + target.approvalId
                val updated = cur.copy(deferredApprovalIds = nextDeferred)
                val remaining = updated.peekApprovalQueue
                if (remaining.isEmpty()) {
                    updated.copy(peekSheetOpen = false, peekIndex = 0)
                } else {
                    updated.copy(peekIndex = safeIdx.coerceIn(0, remaining.lastIndex))
                }
            }
        }
    }

    fun nextPeekApproval() {
        _uiState.update { cur ->
            val queue = cur.peekApprovalQueue
            if (queue.size <= 1) {
                cur.copy(peekIndex = 0)
            } else {
                val nextIdx = (cur.peekIndex.coerceIn(0, queue.lastIndex) + 1) % queue.size
                cur.copy(peekIndex = nextIdx)
            }
        }
    }

    fun prevPeekApproval() {
        _uiState.update { cur ->
            val queue = cur.peekApprovalQueue
            if (queue.size <= 1) {
                cur.copy(peekIndex = 0)
            } else {
                val curIdx = cur.peekIndex.coerceIn(0, queue.lastIndex)
                val prevIdx = (curIdx - 1 + queue.size) % queue.size
                cur.copy(peekIndex = prevIdx)
            }
        }
    }

    fun openPeekedSession() {
        val state = _uiState.value
        val queue = state.peekApprovalQueue
        val target = queue.getOrNull(state.peekIndex.coerceIn(0, (queue.size - 1).coerceAtLeast(0)))
        _uiState.update { it.copy(peekSheetOpen = false) }
        if (target != null && target.sessionId.isNotBlank()) {
            openThread(target.sessionId)
        }
    }

    private fun scheduleAutoSummonPeekIfEligible() {
        autoSummonPeekJob?.cancel()
        autoSummonPeekJob = null
        val state = _uiState.value
        if (!state.autoSummonPeek || !appInForeground || state.securityAlert != null) return
        if (state.detailRoute is DetailRoute.Approvals || state.peekSheetOpen) return
        val viewedSid = state.activeThreadSessionId
        val eligible = state.peekApprovalQueue.any { req ->
            val sess = state.findSession(req.sessionId)
            sess?.muted != true && sess?.archived != true && req.sessionId != viewedSid
        }
        if (!eligible) return
        val nowMs = nowMsProvider()
        val lastTyping = lastComposerTypingAtMs
        val elapsedSinceTyping = if (lastTyping > 0L) (nowMs - lastTyping).coerceAtLeast(0L) else ATTENTION_QUIET_WINDOW_MS
        if (elapsedSinceTyping >= ATTENTION_QUIET_WINDOW_MS) {
            _uiState.update { cur ->
                if (cur.autoSummonPeek && cur.peekApprovalQueue.isNotEmpty() && cur.detailRoute !is DetailRoute.Approvals) {
                    cur.copy(peekSheetOpen = true, peekIndex = 0)
                } else {
                    cur
                }
            }
            return
        }
        val waitMs = (ATTENTION_QUIET_WINDOW_MS - elapsedSinceTyping).coerceAtLeast(1L)
        autoSummonPeekJob = vmScope.launch {
            delay(waitMs)
            val cur = _uiState.value
            val latestElapsed = if (lastComposerTypingAtMs > 0L) {
                (nowMsProvider() - lastComposerTypingAtMs).coerceAtLeast(0L)
            } else {
                ATTENTION_QUIET_WINDOW_MS
            }
            val stillEligible = cur.autoSummonPeek &&
                appInForeground &&
                cur.securityAlert == null &&
                cur.detailRoute !is DetailRoute.Approvals &&
                !cur.peekSheetOpen &&
                cur.peekApprovalQueue.any { req ->
                    val sess = cur.findSession(req.sessionId)
                    sess?.muted != true && sess?.archived != true && req.sessionId != cur.activeThreadSessionId
                }
            if (stillEligible && latestElapsed >= ATTENTION_QUIET_WINDOW_MS) {
                _uiState.update { s -> s.copy(peekSheetOpen = true, peekIndex = 0) }
            }
            autoSummonPeekJob = null
        }
    }

    fun evaluateWaitingEscalations(
        nowMs: Long = nowMsProvider(),
        isBaseline: Boolean = false,
        baselinedHostIds: Set<String>? = null,
    ) {
        val state = _uiState.value
        if (!state.waitingEscalationEnabled) {
            escalationJob?.cancel()
            escalationJob = null
            if (escalationTierByApprovalId.isNotEmpty() || state.escalatedApprovalTiers.isNotEmpty()) {
                escalationTierByApprovalId.clear()
                _uiState.update { it.copy(escalatedApprovalTiers = emptyMap()) }
            }
            return
        }

        val currentIds = HashSet<String>(state.approvals.size)
        var minNextDelayMs: Long? = null
        var shouldNudgeSound = false
        val nudgeToasts = mutableListOf<Pair<ApprovalRequest, Long>>()

        for (req in state.approvals) {
            val id = req.approvalId
            if (id.isBlank()) continue
            currentIds.add(id)
            val sess = state.findSession(req.sessionId)
            if (sess?.muted == true || sess?.archived == true) continue

            val hostId = sess?.hostId?.trim().orEmpty()
            val approvalBaseline = isBaseline || (
                baselinedHostIds != null &&
                    !state.demoMode &&
                    if (hostId.isNotEmpty()) {
                        hostId !in baselinedHostIds
                    } else if (state.hosts.size == 1) {
                        state.hosts.first().host.id.trim() !in baselinedHostIds
                    } else {
                        "" !in baselinedHostIds
                    }
                )

            val createdMs = IsoTimeParser.parseEpochMillis(req.createdAt)
                ?: approvalFirstSeenMsById.getOrPut(id) { nowMs }
            val waitingMs = (nowMs - createdMs).coerceAtLeast(0L)
            val tier = evaluateEscalationTier(waitingMs)
            val prevTier = escalationTierByApprovalId[id] ?: EscalationTier.NONE
            if (tier.ordinal > prevTier.ordinal) {
                escalationTierByApprovalId[id] = tier
                if (!approvalBaseline && tier == EscalationTier.NUDGE) {
                    shouldNudgeSound = true
                    nudgeToasts += req to waitingMs
                }
            } else if (id !in escalationTierByApprovalId && tier != EscalationTier.NONE) {
                escalationTierByApprovalId[id] = tier
            }

            val nextDelay = when {
                waitingMs < ATTENTION_ESCALATE_RING_MS -> ATTENTION_ESCALATE_RING_MS - waitingMs
                waitingMs < ATTENTION_ESCALATE_NUDGE_MS -> ATTENTION_ESCALATE_NUDGE_MS - waitingMs
                else -> null
            }
            if (nextDelay != null && (minNextDelayMs == null || nextDelay < minNextDelayMs)) {
                minNextDelayMs = nextDelay
            }
        }

        approvalFirstSeenMsById.keys.retainAll(currentIds)
        escalationTierByApprovalId.keys.retainAll(currentIds)

        val nextTierMap = escalationTierByApprovalId.filterValues { it != EscalationTier.NONE }
        if (nextTierMap != _uiState.value.escalatedApprovalTiers) {
            _uiState.update { it.copy(escalatedApprovalTiers = nextTierMap) }
        }

        if (shouldNudgeSound) {
            soundPlayer.play(SkeinSoundCue.NEEDS_INPUT)
        }
        val localeTag = resolveEffectiveLocaleTag(_uiState.value.language.tag)
        nudgeToasts.forEach { (req, waitingMs) ->
            val elapsedText = formatElapsedCompact(waitingMs, SkeinStringCatalog, localeTag)
            showToast(
                title = UiMessageSpec.StringKeySpec(SkeinStr.approval_waiting_elapsed, listOf(elapsedText)),
                body = _uiState.value.findSession(req.sessionId)?.title?.takeIf { it.isNotBlank() }
                    ?.let { UiMessageSpec.PlainText(it) },
                tone = SkeinToastTone.WARNING,
                key = "approval-escalation:${req.approvalId}",
                action = SkeinToastAction(
                    label = UiMessageSpec.StringKeySpec(SkeinStr.approval_peek_open_session),
                    onClick = {
                        if (req.sessionId.isNotBlank()) openThread(req.sessionId) else openApprovalPeek()
                    },
                ),
            )
        }

        escalationJob?.cancel()
        escalationJob = null
        val delayMs = minNextDelayMs
        if (delayMs != null && delayMs > 0L) {
            val scheduledAt = nowMs
            escalationJob = vmScope.launch {
                delay(delayMs)
                val wokeMs = nowMsProvider()
                // Guard against unit tests advancing virtual time with a frozen/wall-clock nowMsProvider.
                if (wokeMs - scheduledAt >= delayMs) {
                    evaluateWaitingEscalations(nowMs = wokeMs, isBaseline = false)
                }
            }
        }
    }

    fun refreshPushStatus() {
        runCatching { pushTokenSource.requestRefresh() }
        syncPushRegistrationAllHosts(forceStatusRefresh = true)
    }

    fun openQuickPicker() {
        _uiState.update { it.copy(quickPickerOpen = true) }
    }

    fun closeQuickPicker() {
        _uiState.update { it.copy(quickPickerOpen = false) }
    }

    fun openNewSessionProjectPicker() {
        _uiState.update { cur ->
            if (cur.projects.isEmpty()) {
                cur.copy(
                    newSessionProjectPickerOpen = false,
                    projectOpenModalVisible = true,
                    preselectedProjectHostId = "",
                )
            } else {
                cur.copy(newSessionProjectPickerOpen = true)
            }
        }
    }

    fun closeNewSessionProjectPicker() {
        _uiState.update { it.copy(newSessionProjectPickerOpen = false) }
    }

    fun openProjectModal() {
        _uiState.update {
            it.copy(
                newSessionProjectPickerOpen = false,
                projectOpenModalVisible = true,
                projectOpenError = null,
                preselectedProjectHostId = "",
            )
        }
    }

    fun openProjectModalForHost(hostId: String) {
        _uiState.update {
            it.copy(
                newSessionProjectPickerOpen = false,
                projectOpenModalVisible = true,
                projectOpenError = null,
                preselectedProjectHostId = hostId.trim(),
            )
        }
    }

    fun clearProjectOpenError() {
        _uiState.update {
            if (it.projectOpenError == null) it else it.copy(projectOpenError = null)
        }
    }

    fun closeProjectModal(dismissedEmpty: Boolean = false) {
        val jobToCancel = mapLock.withLock {
            projectBrowseRequestSeq += 1L
            projectOpenRequestSeq += 1L
            val job = projectOpenJob
            projectOpenJob = null
            job
        }
        jobToCancel?.cancel()
        _uiState.update {
            it.copy(
                projectOpenModalVisible = false,
                projectOpenInFlight = false,
                projectOpenCloning = false,
                projectOpenError = null,
                preselectedProjectHostId = "",
                projectModalDismissedEmpty = dismissedEmpty || it.projectModalDismissedEmpty,
                projectDirBrowser = ProjectDirBrowserState(),
            )
        }
    }

    fun openProjectDirBrowser(hostId: String, initialPath: String = "") {
        val trimmedHost = hostId.trim()
        if (trimmedHost.isEmpty()) {
            showToast(UiMessageSpec.StringKeySpec(SkeinStr.project_browse_no_host), SkeinToastTone.WARNING)
            return
        }
        val trimmedPath = initialPath.trim()
        _uiState.update {
            it.copy(
                projectDirBrowser = ProjectDirBrowserState(
                    visible = true,
                    hostId = trimmedHost,
                    currentPath = trimmedPath,
                    isLoading = true,
                ),
            )
        }
        loadProjectDirs(
            hostId = trimmedHost,
            path = trimmedPath,
            includeHidden = false,
            query = "",
            fallbackToDefaultOnNotFound = trimmedPath.isNotEmpty(),
        )
    }

    fun browseProjectDirs(
        hostId: String,
        path: String,
        includeHidden: Boolean? = null,
        query: String? = null,
    ) {
        val trimmedHost = hostId.trim()
        if (trimmedHost.isEmpty()) {
            showToast(UiMessageSpec.StringKeySpec(SkeinStr.project_browse_no_host), SkeinToastTone.WARNING)
            return
        }
        val trimmedPath = path.trim()
        val existing = _uiState.value.projectDirBrowser
        val hostChanged = existing.hostId != trimmedHost
        val nextIncludeHidden = includeHidden ?: if (hostChanged) false else existing.includeHidden
        val nextQuery = query ?: if (hostChanged) "" else existing.filterQuery
        _uiState.update { cur ->
            val prev = cur.projectDirBrowser
            val base = if (prev.hostId != trimmedHost) {
                ProjectDirBrowserState(visible = true, hostId = trimmedHost)
            } else {
                prev.copy(visible = true, hostId = trimmedHost)
            }
            cur.copy(
                projectDirBrowser = base.copy(
                    currentPath = if (trimmedPath.isNotEmpty()) trimmedPath else base.currentPath,
                    includeHidden = nextIncludeHidden,
                    filterQuery = nextQuery,
                    isLoading = true,
                    errorMessage = "",
                    isUnsupported = false,
                ),
            )
        }
        loadProjectDirs(
            hostId = trimmedHost,
            path = trimmedPath,
            includeHidden = nextIncludeHidden,
            query = nextQuery,
            fallbackToDefaultOnNotFound = false,
        )
    }

    fun closeProjectDirBrowser() {
        mapLock.withLock {
            projectBrowseRequestSeq += 1L
        }
        _uiState.update { cur ->
            cur.copy(projectDirBrowser = ProjectDirBrowserState())
        }
    }

    private fun loadProjectDirs(
        hostId: String,
        path: String,
        includeHidden: Boolean,
        query: String,
        fallbackToDefaultOnNotFound: Boolean,
    ) {
        val client = activeClient ?: run {
            val fallbackMsg = SkeinStringCatalog.resolve(
                resolveEffectiveLocaleTag(_uiState.value.language.tag),
                SkeinStr.project_browse_load_failed,
            )
            _uiState.update { cur ->
                if (!cur.projectDirBrowser.visible || cur.projectDirBrowser.hostId != hostId) return@update cur
                cur.copy(
                    projectDirBrowser = cur.projectDirBrowser.copy(
                        isLoading = false,
                        errorMessage = fallbackMsg,
                    ),
                )
            }
            return
        }
        val reqSeq = mapLock.withLock {
            projectBrowseRequestSeq += 1L
            projectBrowseRequestSeq
        }
        vmScope.launch {
            val result = try {
                client.browseProjectDirs(
                    hostId = hostId,
                    path = path,
                    includeHidden = includeHidden,
                    query = query,
                    limit = DEFAULT_PROJECT_BROWSE_LIMIT,
                )
            } catch (ce: CancellationException) {
                throw ce
            } catch (err: Throwable) {
                Result.failure(err)
            }
            val isLatest = mapLock.withLock { reqSeq == projectBrowseRequestSeq && activeClient === client }
            if (!isLatest || activeClient !== client || !_uiState.value.projectDirBrowser.visible) return@launch
            result.onSuccess { res ->
                applyBrowseProjectDirsResult(hostId, includeHidden, query, res)
            }.onFailure { err ->
                val unsupported = isBrowseProjectDirsUnsupported(err)
                if (fallbackToDefaultOnNotFound && !unsupported && path.isNotEmpty() && isBrowsePathNotFound(err)) {
                    val curBrowser = _uiState.value.projectDirBrowser
                    if (!curBrowser.visible || curBrowser.hostId != hostId) return@launch
                    _uiState.update { cur ->
                        if (!cur.projectDirBrowser.visible || cur.projectDirBrowser.hostId != hostId) return@update cur
                        cur.copy(
                            projectDirBrowser = cur.projectDirBrowser.copy(
                                currentPath = "",
                                isLoading = true,
                                errorMessage = "",
                                isUnsupported = false,
                            ),
                        )
                    }
                    loadProjectDirs(
                        hostId = hostId,
                        path = "",
                        includeHidden = includeHidden,
                        query = query,
                        fallbackToDefaultOnNotFound = false,
                    )
                    return@launch
                }
                val fallbackMsg = SkeinStringCatalog.resolve(
                    resolveEffectiveLocaleTag(_uiState.value.language.tag),
                    SkeinStr.project_browse_load_failed,
                )
                val reason = if (unsupported) "" else err.message?.trim().orEmpty().ifBlank { fallbackMsg }
                _uiState.update { cur ->
                    if (!cur.projectDirBrowser.visible || cur.projectDirBrowser.hostId != hostId) return@update cur
                    cur.copy(
                        projectDirBrowser = cur.projectDirBrowser.copy(
                            isLoading = false,
                            errorMessage = reason,
                            isUnsupported = unsupported,
                        ),
                    )
                }
            }
        }
    }

    private fun applyBrowseProjectDirsResult(
        hostId: String,
        includeHidden: Boolean,
        query: String,
        res: BrowseProjectDirsResult,
    ) {
        _uiState.update { cur ->
            if (!cur.projectDirBrowser.visible || cur.projectDirBrowser.hostId != hostId) return@update cur
            cur.copy(
                projectDirBrowser = cur.projectDirBrowser.copy(
                    currentPath = res.path,
                    parentPath = res.parentPath,
                    pathSep = res.pathSep.ifBlank { "/" },
                    homePath = res.homePath,
                    roots = res.roots,
                    entries = res.entries,
                    truncated = res.truncated,
                    includeHidden = includeHidden,
                    filterQuery = query,
                    isLoading = false,
                    errorMessage = "",
                    isUnsupported = false,
                ),
            )
        }
    }

    private fun isBrowseProjectDirsUnsupported(err: Throwable): Boolean {
        var cur: Throwable? = err
        var depth = 0
        while (cur != null && depth < 6) {
            if (cur is UnsupportedOperationException) return true
            val lower = cur.message.orEmpty().lowercase()
            if (lower.contains(ProtocolConstants.ERR_METHOD_NOT_FOUND.lowercase()) ||
                lower.contains("-32601") ||
                lower.contains("unknown rpc method") ||
                lower.contains("method not found")
            ) {
                return true
            }
            cur = cur.cause
            depth++
        }
        return false
    }

    private fun isBrowsePathNotFound(err: Throwable): Boolean {
        var cur: Throwable? = err
        var depth = 0
        while (cur != null && depth < 6) {
            val lower = cur.message.orEmpty().lowercase()
            if (lower.contains(ProtocolConstants.ERR_PROJECT_NOT_FOUND.lowercase()) ||
                lower.contains("directory not found") ||
                lower.contains("path is not a directory") ||
                lower.contains("no such file") ||
                lower.contains("cannot find the path") ||
                lower.contains("cannot find the file") ||
                lower.contains("does not exist")
            ) {
                return true
            }
            cur = cur.cause
            depth++
        }
        return false
    }

    // --- Projects, Worktrees, Branches, Files, Diff & Linear Merge ---

    fun openProject(
        hostId: String,
        rootPath: String,
        name: String = "",
    ) {
        val trimmedPath = rootPath.trim()
        if (trimmedPath.isEmpty()) {
            val emptyErr = UiMessageSpec.StringKeySpec(SkeinStr.project_err_empty_path)
            _uiState.update { it.copy(projectOpenError = emptyErr) }
            if (!_uiState.value.projectOpenModalVisible) {
                showToast(emptyErr, SkeinToastTone.WARNING)
            }
            return
        }
        if (_uiState.value.projectOpenInFlight) {
            return
        }
        val client = activeClient ?: return
        val parsedGit = GitUrlSupport.parseGitCloneUrl(trimmedPath)
        val submitPath = parsedGit?.cloneUrl ?: trimmedPath
        val isGitUrl = parsedGit != null
        val reqSeq = mapLock.withLock {
            projectOpenRequestSeq += 1L
            projectOpenRequestSeq
        }
        _uiState.update {
            it.copy(
                projectOpenInFlight = true,
                projectOpenCloning = isGitUrl,
                projectOpenError = null,
            )
        }
        val job = vmScope.launch {
            val result = try {
                client.openProjectWithName(hostId, submitPath, name.trim())
            } catch (ce: CancellationException) {
                throw ce
            } catch (err: Throwable) {
                Result.failure(err)
            }
            val isLatest = mapLock.withLock {
                val latest = reqSeq == projectOpenRequestSeq && activeClient === client
                if (latest) {
                    projectOpenJob = null
                }
                latest
            }
            if (!isLatest) return@launch
            result.onSuccess { proj ->
                mapLock.withLock {
                    projectBrowseRequestSeq += 1L
                }
                _uiState.update { cur ->
                    val mergedProjects = SidebarGroupingFallback.mergeOpenedProjectForDisplay(
                        existing = cur.projects,
                        opened = proj,
                    )
                    val openedHost = proj.hostId.trim().ifEmpty {
                        hostId.trim().ifEmpty { "host-local" }
                    }
                    val scopeEntries = SidebarGroupingFallback.buildSidebarHostScopeEntries(
                        hosts = cur.hosts,
                        projects = mergedProjects,
                        sessions = cur.sessions,
                    )
                    val nextHostFilter = if (cur.selectedHostFilterId.isNotBlank() && cur.selectedHostFilterId.trim() != openedHost) {
                        SidebarGroupingFallback.normalizeSidebarHostFilter(openedHost, scopeEntries)
                    } else {
                        cur.selectedHostFilterId
                    }
                    val updatedState = cur.copy(
                        projects = mergedProjects,
                        projectOpenModalVisible = false,
                        projectOpenInFlight = false,
                        projectOpenCloning = false,
                        projectOpenError = null,
                        preselectedProjectHostId = "",
                        projectModalDismissedEmpty = false,
                        projectDirBrowser = ProjectDirBrowserState(),
                        selectedHostFilterId = nextHostFilter,
                    )
                    if (updatedState.groupMode == SessionGroupMode.PROJECTS) {
                        updatedState.copy(
                            groupedSessions = SidebarGroupingFallback.groupSessions(
                                snap = updatedState.toGroupingSnapshot(),
                                mode = updatedState.groupMode,
                                sortOrder = updatedState.sortOrder,
                                query = "",
                            ),
                        )
                    } else {
                        updatedState
                    }
                }
                val currentState = _uiState.value
                val bridgeSnap = client.state.value.snapshot
                val hasWorktrees = !currentState.worktrees[proj.id].isNullOrEmpty() ||
                    !bridgeSnap.worktrees[proj.id].isNullOrEmpty()
                val hasBranches = !currentState.branches[proj.id].isNullOrEmpty() ||
                    !bridgeSnap.branches[proj.id].isNullOrEmpty()
                if (!hasWorktrees) {
                    refreshWorktrees(hostId, proj.id)
                }
                if (proj.isGit && !hasBranches) {
                    refreshBranches(hostId, proj.id)
                }
                if (!proj.isGit) {
                    loadWorkspaceArtifacts(hostId, proj.id, "")
                }
            }.onFailure { err ->
                val localizedErr = localizeOpenProjectError(err, parsedGit?.displayUrl ?: trimmedPath)
                var modalStillOpen = false
                _uiState.update { cur ->
                    modalStillOpen = cur.projectOpenModalVisible
                    cur.copy(
                        projectOpenInFlight = false,
                        projectOpenCloning = false,
                        projectOpenError = localizedErr,
                    )
                }
                if (!modalStillOpen) {
                    showToast(localizedErr, SkeinToastTone.DANGER)
                }
            }
        }
        mapLock.withLock {
            if (reqSeq == projectOpenRequestSeq) {
                projectOpenJob = job
            }
        }
    }

    private fun localizeOpenProjectError(err: Throwable, displayTarget: String): UiMessageSpec {
        val raw = err.message.orEmpty()
        if (raw.contains(ProtocolConstants.ERR_GIT_CLONE_FAILED)) {
            val detail = raw.substringAfter("git clone failed:", missingDelimiterValue = "")
                .trim()
                .ifEmpty {
                    val closeBracket = raw.indexOf(']')
                    if (raw.startsWith("[") && closeBracket in 1 until raw.length - 1) {
                        raw.substring(closeBracket + 1).trim()
                    } else {
                        ""
                    }
                }
            return if (displayTarget.isNotBlank() && detail.isNotEmpty()) {
                UiMessageSpec.StringKeySpec(SkeinStr.err_git_clone_failed, listOf(displayTarget, detail))
            } else {
                UiMessageSpec.StringKeySpec(SkeinStr.err_git_clone_failed_generic)
            }
        }
        if (raw.contains(ProtocolConstants.ERR_PROJECT_NOT_FOUND) && displayTarget.isNotBlank()) {
            return UiMessageSpec.StringKeySpec(SkeinStr.err_project_not_found, listOf(displayTarget))
        }
        return SkeinErrorLocalizer.fromThrowable(err)
    }

    fun loadWorkspaceArtifacts(
        hostId: String,
        projectId: String,
        worktreeId: String = "",
        query: String = "",
        category: String = "",
    ) {
        val client = activeClient ?: return
        val resolvedHostId = _uiState.value.resolveHostId(hostId)
        val cacheKey = workspaceCacheKey(resolvedHostId, projectId, worktreeId)
        _uiState.update { it.copy(artifactsLoading = true) }
        vmScope.launch {
            client.listWorkspaceArtifacts(
                hostId = resolvedHostId,
                projectId = projectId,
                worktreeId = worktreeId,
                query = query.trim(),
                category = category.trim(),
            ).onSuccess { result ->
                _uiState.update { cur ->
                    cur.copy(
                        artifactsByWorkspace = putBoundedMapEntry(cur.artifactsByWorkspace, cacheKey, result, MAX_CACHED_WORKSPACE_MAPS),
                        artifactsLoading = false,
                    )
                }
            }.onFailure { err ->
                updateStateWithToast(
                    title = SkeinErrorLocalizer.fromThrowable(err),
                    tone = SkeinToastTone.DANGER,
                ) {
                    it.copy(artifactsLoading = false)
                }
            }
        }
    }

    fun previewWorkspaceTable(
        hostId: String,
        projectId: String,
        worktreeId: String = "",
        path: String,
        sheet: String = "",
        offsetRow: Int = 0,
    ) {
        val trimmedPath = path.trim()
        if (trimmedPath.isEmpty()) return
        val client = activeClient ?: return
        val resolvedHostId = _uiState.value.resolveHostId(hostId)
        _uiState.update {
            it.copy(
                tablePreviewLoading = true,
                tablePreviewError = null,
            )
        }
        vmScope.launch {
            client.previewWorkspaceTable(
                hostId = resolvedHostId,
                projectId = projectId,
                worktreeId = worktreeId,
                filePath = trimmedPath,
                sheet = sheet.trim(),
                offsetRow = offsetRow.coerceAtLeast(0),
            ).onSuccess { preview ->
                _uiState.update { cur ->
                    val merged = if (offsetRow > 0 &&
                        cur.activeTablePreview != null &&
                        cur.activeTablePreview.path == preview.path &&
                        cur.activeTablePreview.activeSheet == preview.activeSheet
                    ) {
                        val combinedRows = cur.activeTablePreview.rows + preview.rows
                        if (combinedRows.size > MAX_TABLE_PREVIEW_ROWS) {
                            preview.copy(
                                rows = combinedRows.take(MAX_TABLE_PREVIEW_ROWS),
                                truncated = true,
                            )
                        } else {
                            preview.copy(rows = combinedRows)
                        }
                    } else if (preview.rows.size > MAX_TABLE_PREVIEW_ROWS) {
                        preview.copy(
                            rows = preview.rows.take(MAX_TABLE_PREVIEW_ROWS),
                            truncated = true,
                        )
                    } else {
                        preview
                    }
                    cur.copy(
                        activeTablePreview = merged,
                        tablePreviewLoading = false,
                        tablePreviewError = null,
                    )
                }
            }.onFailure { err ->
                _uiState.update {
                    it.copy(
                        tablePreviewLoading = false,
                        tablePreviewError = err.message?.takeIf { m -> m.isNotBlank() } ?: err.toString(),
                    )
                }
            }
        }
    }

    fun clearTablePreview() {
        _uiState.update {
            it.copy(
                activeTablePreview = null,
                tablePreviewLoading = false,
                tablePreviewError = null,
            )
        }
    }

    fun downloadWorkspaceFile(
        hostId: String,
        projectId: String,
        worktreeId: String = "",
        path: String,
        onResult: (Result<Pair<WorkspaceReadFileResult, ByteArray>>) -> Unit,
    ) {
        fun deliverResult(res: Result<Pair<WorkspaceReadFileResult, ByteArray>>) {
            try {
                onResult(res)
            } catch (ce: CancellationException) {
                throw ce
            } catch (_: Throwable) {
            }
        }
        val trimmedPath = path.trim()
        if (trimmedPath.isEmpty()) {
            deliverResult(Result.failure(IllegalArgumentException("empty file path")))
            return
        }
        val client = activeClient
        if (client == null) {
            deliverResult(Result.failure(IllegalStateException("no active client")))
            return
        }
        val resolvedHostId = _uiState.value.resolveHostId(hostId)
        vmScope.launch {
            val res = try {
                client.readWorkspaceFileAll(
                    hostId = resolvedHostId,
                    projectId = projectId,
                    worktreeId = worktreeId,
                    filePath = trimmedPath,
                ).map { (bytes, meta) -> meta to bytes }
            } catch (ce: CancellationException) {
                throw ce
            } catch (t: Throwable) {
                Result.failure(t)
            }
            deliverResult(res)
        }
    }

    suspend fun readWorkspaceFileBytes(
        hostId: String,
        projectId: String,
        worktreeId: String = "",
        path: String,
    ): ByteArray? {
        val trimmedPath = path.trim()
        if (trimmedPath.isEmpty()) return null
        val client = activeClient ?: return null
        val resolvedHostId = _uiState.value.resolveHostId(hostId)
        return client.readWorkspaceFileAll(
            hostId = resolvedHostId,
            projectId = projectId,
            worktreeId = worktreeId,
            filePath = trimmedPath,
            maxTotalBytes = 8L * 1024L * 1024L,
        ).getOrNull()?.first
    }

    fun loadWorkspaceBackups(
        hostId: String,
        projectId: String,
        worktreeId: String = "",
        path: String = "",
    ) {
        val client = activeClient ?: return
        val resolvedHostId = _uiState.value.resolveHostId(hostId)
        val cacheKey = workspaceCacheKey(resolvedHostId, projectId, worktreeId)
        vmScope.launch {
            client.listWorkspaceBackups(
                hostId = resolvedHostId,
                projectId = projectId,
                worktreeId = worktreeId,
                filePath = path.trim(),
            ).onSuccess { res ->
                _uiState.update { cur ->
                    cur.copy(
                        backupsByWorkspace = putBoundedMapEntry(cur.backupsByWorkspace, cacheKey, res.backups, MAX_CACHED_WORKSPACE_MAPS),
                    )
                }
            }.onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    fun restoreWorkspaceBackup(
        hostId: String,
        projectId: String,
        worktreeId: String = "",
        backupId: String,
    ) {
        val trimmedId = backupId.trim()
        if (trimmedId.isEmpty()) return
        val client = activeClient ?: return
        val resolvedHostId = _uiState.value.resolveHostId(hostId)
        vmScope.launch {
            client.restoreWorkspaceBackup(
                hostId = resolvedHostId,
                projectId = projectId,
                worktreeId = worktreeId,
                backupId = trimmedId,
            ).onSuccess {
                loadWorkspaceBackups(resolvedHostId, projectId, worktreeId)
                loadWorkspaceArtifacts(resolvedHostId, projectId, worktreeId)
                if (worktreeId.isNotBlank()) {
                    refreshDiff(resolvedHostId, worktreeId)
                }
            }.onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    fun probeOfficeToolchain(hostId: String, force: Boolean = false) {
        val client = activeClient ?: return
        val resolvedHostId = _uiState.value.resolveHostId(hostId)
        if (resolvedHostId.isBlank()) return
        _uiState.update { it.copy(officeToolchainLoading = true) }
        vmScope.launch {
            client.probeOfficeToolchain(resolvedHostId, force).onSuccess { report ->
                _uiState.update { cur ->
                    cur.copy(
                        officeToolchainByHost = cur.officeToolchainByHost + (resolvedHostId to report),
                        officeToolchainLoading = false,
                    )
                }
            }.onFailure { err ->
                updateStateWithToast(
                    title = SkeinErrorLocalizer.fromThrowable(err),
                    tone = SkeinToastTone.DANGER,
                ) {
                    it.copy(officeToolchainLoading = false)
                }
            }
        }
    }

    fun toggleWideReading() {
        _uiState.update { it.copy(wideReadingMode = !it.wideReadingMode) }
    }

    fun removeProject(hostId: String, projectId: String) {
        val client = activeClient ?: return
        vmScope.launch {
            client.removeProject(hostId, projectId).onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    fun reorderProjects(hostId: String, orderedProjectIds: List<String>) {
        val cleanIds = ArrayList<String>(orderedProjectIds.size)
        val seen = HashSet<String>(orderedProjectIds.size)
        for (raw in orderedProjectIds) {
            val id = raw.trim()
            if (id.isNotEmpty() && seen.add(id)) {
                cleanIds.add(id)
            }
        }
        if (cleanIds.size < 2) return
        val client = activeClient ?: return
        val curState = _uiState.value
        val targetHostId = hostId.trim().ifEmpty { curState.resolveHostId("") }
        val normalizedHostId = targetHostId.ifEmpty { "host-local" }
        val previousProjects = curState.projects
        val previousGrouped = curState.groupedSessions
        val previousSortOrder = curState.sortOrder
        val switchedToManual = previousSortOrder != SessionSortOrder.MANUAL

        fun normalizeProjectHost(raw: String): String = raw.trim().ifEmpty { "host-local" }

        fun applyOptimisticOrder(projects: List<Project>): List<Project> {
            val hostProjects = projects.filter { normalizeProjectHost(it.hostId) == normalizedHostId }
            if (hostProjects.size < 2) return projects
            val otherProjects = projects.filterNot { normalizeProjectHost(it.hostId) == normalizedHostId }
            val byId = hostProjects.associateBy { it.id }
            val reordered = ArrayList<Project>(hostProjects.size)
            val placed = HashSet<String>(hostProjects.size)
            for (id in cleanIds) {
                val p = byId[id] ?: continue
                if (placed.add(p.id)) {
                    reordered.add(p)
                }
            }
            for (p in hostProjects) {
                if (placed.add(p.id)) {
                    reordered.add(p)
                }
            }
            val numbered = reordered.mapIndexed { idx, p -> p.copy(sortOrder = idx + 1) }
            return SidebarGroupingFallback.sortProjectsForDisplay(otherProjects + numbered)
        }

        val optimisticProjects = applyOptimisticOrder(previousProjects)
        if (!switchedToManual && optimisticProjects == previousProjects) return

        if (switchedToManual) {
            preferences.setSessionSortOrder(SessionSortOrder.MANUAL)
            activeClient?.setPreferredSessionGrouping(curState.groupMode, SessionSortOrder.MANUAL)
        }

        _uiState.update { cur ->
            val nextProjects = applyOptimisticOrder(cur.projects)
            val updatedState = cur.copy(
                projects = nextProjects,
                sortOrder = SessionSortOrder.MANUAL,
            )
            updatedState.copy(
                groupedSessions = SidebarGroupingFallback.sanitizeGroups(
                    SidebarGroupingFallback.groupSessions(
                        snap = updatedState.toGroupingSnapshot(),
                        mode = updatedState.groupMode,
                        sortOrder = updatedState.sortOrder,
                        query = "",
                    ),
                ),
            )
        }

        vmScope.launch {
            client.reorderProjects(targetHostId, cleanIds)
                .onSuccess { authoritative ->
                    if (activeClient !== client) return@onSuccess
                    _uiState.update { cur ->
                        val nextProjects = if (authoritative.isNotEmpty()) {
                            val others = cur.projects.filterNot {
                                normalizeProjectHost(it.hostId) == normalizedHostId
                            }
                            SidebarGroupingFallback.sortProjectsForDisplay(others + authoritative)
                        } else {
                            cur.projects
                        }
                        val updatedState = cur.copy(projects = nextProjects)
                        updatedState.copy(
                            groupedSessions = SidebarGroupingFallback.sanitizeGroups(
                                SidebarGroupingFallback.groupSessions(
                                    snap = updatedState.toGroupingSnapshot(),
                                    mode = updatedState.groupMode,
                                    sortOrder = updatedState.sortOrder,
                                    query = "",
                                ),
                            ),
                        )
                    }
                }
                .onFailure { err ->
                    if (activeClient !== client) return@onFailure
                    var restorePrevSort = false
                    updateStateWithToast(
                        title = SkeinErrorLocalizer.fromThrowable(err),
                        tone = SkeinToastTone.DANGER,
                    ) { cur ->
                        val nextSortOrder = if (switchedToManual && cur.sortOrder == SessionSortOrder.MANUAL) {
                            restorePrevSort = true
                            previousSortOrder
                        } else {
                            cur.sortOrder
                        }
                        val rolledBackState = cur.copy(
                            projects = previousProjects,
                            sortOrder = nextSortOrder,
                        )
                        val recomputed = SidebarGroupingFallback.sanitizeGroups(
                            SidebarGroupingFallback.groupSessions(
                                snap = rolledBackState.toGroupingSnapshot(),
                                mode = rolledBackState.groupMode,
                                sortOrder = rolledBackState.sortOrder,
                                query = "",
                            ),
                        ).ifEmpty { previousGrouped }
                        rolledBackState.copy(groupedSessions = recomputed)
                    }
                    if (restorePrevSort) {
                        preferences.setSessionSortOrder(previousSortOrder)
                        activeClient?.setPreferredSessionGrouping(_uiState.value.groupMode, previousSortOrder)
                    }
                }
        }
    }

    fun refreshWorktrees(hostId: String, projectId: String) {
        val client = activeClient ?: return
        val seq = bumpRefreshListSeq()
        vmScope.launch {
            client.listWorktrees(hostId, projectId).onSuccess { list ->
                if (!isRefreshListCurrent(client, seq)) return@onSuccess
                _uiState.update { cur ->
                    cur.copy(worktrees = cur.worktrees + (projectId to list))
                }
            }
        }
    }

    fun createWorktree(hostId: String, projectId: String, branch: String = "", baseBranch: String = "") {
        if (!_uiState.value.isGitProject(projectId)) return
        val client = activeClient ?: return
        vmScope.launch {
            client.createWorktree(hostId, projectId, branch, baseBranch).onSuccess {
                refreshWorktrees(hostId, projectId)
                refreshBranches(hostId, projectId)
            }.onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    fun removeWorktree(hostId: String, projectId: String, worktreeId: String, force: Boolean = false) {
        if (!_uiState.value.isGitProject(projectId)) return
        val client = activeClient ?: return
        vmScope.launch {
            client.removeWorktree(hostId, projectId, worktreeId, force).onSuccess {
                refreshWorktrees(hostId, projectId)
            }.onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    fun refreshBranches(hostId: String, projectId: String) {
        if (!_uiState.value.isGitProject(projectId)) return
        val client = activeClient ?: return
        val key = "$hostId\u0000$projectId"
        val seq = bumpKeyedSeq(refreshBranchesSeqByProject, key)
        vmScope.launch {
            client.listBranches(hostId, projectId).onSuccess { list ->
                if (!isKeyedSeqCurrent(refreshBranchesSeqByProject, key, seq, client)) return@onSuccess
                _uiState.update { cur ->
                    cur.copy(branches = cur.branches + (projectId to list))
                }
            }
        }
    }

    fun refreshWorktreeFiles(hostId: String, worktreeId: String, query: String = "", limit: Int = 1500) {
        val client = activeClient ?: return
        val key = "$hostId\u0000$worktreeId\u0000$query\u0000$limit"
        val seq = bumpKeyedSeq(refreshWorktreeFilesSeqByKey, key)
        vmScope.launch {
            client.listWorktreeFiles(hostId, worktreeId, query, limit).onSuccess { res ->
                if (!isKeyedSeqCurrent(refreshWorktreeFilesSeqByKey, key, seq, client)) return@onSuccess
                val fileKey = res.worktreeId.ifBlank { worktreeId }
                if (fileKey.isNotBlank()) {
                    _uiState.update { cur ->
                        cur.copy(
                            worktreeFiles = putBoundedMapEntry(
                                cur.worktreeFiles,
                                fileKey,
                                res.files,
                                MAX_CACHED_WORKTREE_FILES_MAPS,
                            ),
                        )
                    }
                }
            }
        }
    }
    fun refreshDiff(hostId: String, worktreeId: String) {
        if (!_uiState.value.isGitWorktree(worktreeId)) return
        val client = activeClient ?: return
        vmScope.launch {
            client.diffWorktree(hostId, worktreeId).onSuccess { diff ->
                if (activeClient !== client) return@onSuccess
                val key = diff.worktreeId.ifBlank { worktreeId }
                if (key.isBlank()) return@onSuccess
                val bounded = capDiffPatch(diff)
                _uiState.update { cur ->
                    val merged = mergeBoundedDiffs(
                        previousDiffs = cur.diffs,
                        incomingDiffs = mapOf(key to bounded),
                        priorityKeys = setOf(key),
                        maxCarriedPatchBytes = MAX_RETAINED_DIFF_PATCH_BYTES,
                    )
                    val resolved = capDiffPatch(merged[key] ?: bounded)
                    cur.copy(diffs = (cur.diffs - worktreeId - key) + (key to resolved))
                }
            }
        }
    }

    fun applyDiffHunk(hostId: String, worktreeId: String, file: ParsedDiffFile, hunkIndex: Int) {
        if (!_uiState.value.isGitWorktree(worktreeId)) return
        val client = activeClient ?: return
        val patchRes = client.formatSingleHunkPatch(file, hunkIndex)
        patchRes.onFailure { err ->
            showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            return
        }
        val patch = patchRes.getOrThrow()
        vmScope.launch {
            client.applyHunk(hostId, worktreeId, patch).onSuccess {
                refreshDiff(hostId, worktreeId)
            }.onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    fun revertDiffHunk(hostId: String, worktreeId: String, file: ParsedDiffFile, hunkIndex: Int) {
        if (!_uiState.value.isGitWorktree(worktreeId)) return
        val client = activeClient ?: return
        val patchRes = client.formatSingleHunkPatch(file, hunkIndex)
        patchRes.onFailure { err ->
            showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            return
        }
        val patch = patchRes.getOrThrow()
        vmScope.launch {
            client.revertHunk(hostId, worktreeId, patch).onSuccess {
                refreshDiff(hostId, worktreeId)
            }.onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    fun mergeWorktree(
        hostId: String,
        projectId: String,
        worktreeId: String,
        sourceBranch: String,
        targetBranch: String,
        strategy: String,
        commitMessage: String,
    ) {
        val state = _uiState.value
        if (!state.isGitProject(projectId) || !state.isGitWorktree(worktreeId)) return
        val resolvedStrategy = strategy.trim().lowercase().ifEmpty { ProtocolConstants.MERGE_STRATEGY_SQUASH }
        val trimmedMessage = commitMessage.trim()
        val validation = validateLinearMerge(resolvedStrategy, trimmedMessage)
        if (!validation.valid) {
            val key = when (validation.errorCode) {
                ProtocolConstants.MERGE_ERR_BARE_MERGE_TITLE -> SkeinStr.commit_validation_bare_merge
                else -> SkeinStr.commit_validation_empty
            }
            showToast(UiMessageSpec.StringKeySpec(key), SkeinToastTone.WARNING)
            return
        }
        val client = activeClient ?: return
        cancelAllToastJobs()
        _uiState.update { it.copy(commitConflictFiles = emptyList(), bannerMessage = null, toasts = emptyList()) }
        vmScope.launch {
            client.mergeWorktreeJSON(
                hostId = hostId,
                projectId = projectId,
                worktreeId = worktreeId,
                sourceBranch = sourceBranch,
                targetBranch = targetBranch,
                strategy = resolvedStrategy,
                commitMessage = trimmedMessage,
            ).onSuccess { raw ->
                val conflicts = extractConflictFilesFromJson(raw)
                if (conflicts.isNotEmpty()) {
                    updateStateWithToast(
                        title = SkeinErrorLocalizer.fromErrorCode(
                            ProtocolConstants.ERR_WORKTREE_CONFLICT,
                            mapOf("branch" to sourceBranch),
                        ),
                        tone = SkeinToastTone.DANGER,
                    ) {
                        it.copy(commitConflictFiles = conflicts)
                    }
                } else {
                    showToast(
                        title = UiMessageSpec.StringKeySpec(SkeinStr.commit_applied_toast, listOf(resolvedStrategy)),
                        tone = SkeinToastTone.SUCCESS,
                    )
                    refreshDiff(hostId, worktreeId)
                    refreshBranches(hostId, projectId)
                }
            }.onFailure { err ->
                val rawMsg = err.message.orEmpty()
                val conflicts = extractConflictFilesFromErrorMessage(rawMsg)
                if (rawMsg.contains(ProtocolConstants.ERR_WORKTREE_CONFLICT) || conflicts.isNotEmpty()) {
                    updateStateWithToast(
                        title = SkeinErrorLocalizer.fromErrorCode(
                            ProtocolConstants.ERR_WORKTREE_CONFLICT,
                            mapOf("branch" to sourceBranch),
                            fallbackMessage = rawMsg,
                        ),
                        tone = SkeinToastTone.DANGER,
                    ) {
                        it.copy(commitConflictFiles = conflicts)
                    }
                } else {
                    showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
                }
            }
        }
    }

    fun clearCommitConflicts() {
        _uiState.update { it.copy(commitConflictFiles = emptyList()) }
    }

    fun askAgentToResolveConflicts(sessionId: String, conflicts: List<String>) {
        val cleaned = conflicts.map { it.trim() }.filter { it.isNotEmpty() }.distinct()
        val prompt = if (cleaned.isEmpty()) {
            "Linear merge failed due to conflicts. Inspect git status in this worktree, resolve all merge conflicts cleanly, and run tests to verify."
        } else {
            val fileList = cleaned.joinToString("\n") { "- $it" }
            "Linear merge failed due to conflicts in the following files:\n$fileList\n\nPlease resolve these merge conflicts cleanly in this worktree without losing intended changes and verify with tests."
        }
        _uiState.update { it.copy(commitConflictFiles = emptyList()) }
        submitComposerMessage(sessionId, prompt)
    }

    // --- Draft Session Mode ---

    fun startDraftSession(
        hostId: String = "",
        projectId: String = "",
        worktreeId: String = "",
    ) {
        cancelPendingUnreadDwell()
        val state = _uiState.value
        val candidateHostId = hostId.ifBlank {
            state.projects.firstOrNull { it.id == projectId }?.hostId.orEmpty()
        }
        val resolvedHostId = state.resolveHostId(candidateHostId)
        val resolvedProject = state.projects.firstOrNull { it.id == projectId }
            ?: state.projects.firstOrNull { state.resolveHostId(it.hostId) == resolvedHostId }
            ?: state.projects.firstOrNull()
        val resolvedProjectId = resolvedProject?.id.orEmpty()
        val projectWts = state.worktrees[resolvedProjectId].orEmpty()
        val resolvedWt = projectWts.firstOrNull { it.id == worktreeId }
            ?: projectWts.firstOrNull { it.isMain }
            ?: projectWts.firstOrNull()
        val defaultHarness = state.defaultHarness.ifBlank { ProtocolConstants.HARNESS_CODEX }
        val hostHarnesses = state.hosts.firstOrNull { it.host.id == resolvedHostId }?.harnesses.orEmpty()
        val matchingHarness = hostHarnesses.firstOrNull { it.kind == defaultHarness }
            ?: hostHarnesses.firstOrNull { it.available }
        val defaultModel = matchingHarness?.models?.firstOrNull { it.default }
            ?: matchingHarness?.models?.firstOrNull()
        val baseAccess = state.defaultAccessMode.takeIf { it.isNotBlank() && it != ProtocolConstants.ACCESS_PLAN }
            ?: ProtocolConstants.ACCESS_FULL_AUTO

        val isGitProject = resolvedProject?.isGit != false
        val targetKey = draftProjectStorageKey(resolvedProjectId)
        val freshDraft = DraftSessionState(
            hostId = resolvedHostId,
            projectId = resolvedProjectId,
            worktreeId = resolvedWt?.id.orEmpty(),
            branch = if (isGitProject) resolvedWt?.branch ?: resolvedProject?.defaultBranch.orEmpty() else "",
            baseBranch = if (isGitProject) resolvedProject?.defaultBranch.orEmpty().ifBlank { "main" } else "",
            createWorktree = false,
            harness = matchingHarness?.kind ?: defaultHarness,
            model = defaultModel?.id.orEmpty(),
            reasoningEffort = defaultModel?.reasoningEffort.orEmpty(),
            accessMode = state.defaultAccessMode.ifBlank { ProtocolConstants.ACCESS_FULL_AUTO },
            nonPlanAccessMode = baseAccess,
        )
        var activatedDraft = freshDraft
        updateArchivingActiveDraft { cur, archivedNewDrafts ->
            val saved = archivedNewDrafts[targetKey]
                ?.takeIf { hasComposerDraftContent(it.prompt, it.attachments) }
            val nextDraft = if (saved != null) {
                saved.copy(
                    hostId = saved.hostId.ifBlank { resolvedHostId },
                    projectId = saved.projectId.ifBlank { resolvedProjectId },
                    worktreeId = if (worktreeId.isNotBlank() && resolvedWt != null) resolvedWt.id else saved.worktreeId,
                    branch = when {
                        !isGitProject -> ""
                        worktreeId.isNotBlank() && resolvedWt != null -> resolvedWt.branch.ifBlank { saved.branch }
                        else -> saved.branch
                    },
                    baseBranch = if (isGitProject) saved.baseBranch else "",
                    createWorktree = if (!isGitProject || (worktreeId.isNotBlank() && resolvedWt != null)) false else saved.createWorktree,
                    isSubmitting = false,
                    submissionId = 0L,
                )
            } else {
                freshDraft
            }
            activatedDraft = nextDraft
            cur.copy(
                currentTab = MainTab.SESSIONS,
                newSessionProjectPickerOpen = false,
                detailRoute = null,
                returnSettingsCategoryAfterPairing = null,
                usageQuotasDrawerOpen = false,
                newSessionDrafts = archivedNewDrafts,
                draftSession = nextDraft,
            )
        }
        syncNotificationForegroundPolicy()
        syncUsageAutoRefreshTicker()
        val refreshHostId = activatedDraft.hostId.ifBlank { resolvedHostId }
        val refreshProjectId = activatedDraft.projectId.ifBlank { resolvedProjectId }
        if (refreshHostId.isNotBlank() && refreshProjectId.isNotBlank()) {
            if (resolvedProject?.isGit != false) {
                refreshBranches(refreshHostId, refreshProjectId)
            }
            refreshWorktrees(refreshHostId, refreshProjectId)
        }
    }

    fun resumeNewSessionDraft(projectKey: String) {
        val key = projectKey.trim()
        if (key.isEmpty()) return
        var resumedDraft: DraftSessionState? = null
        var draftsChanged = false
        _uiState.update { cur ->
            val archived = archiveActiveDraftSession(cur)
            val saved = archived[key] ?: return@update cur
            val isGitProj = cur.isGitProject(saved.projectId)
            val nextDraft = saved.copy(
                branch = if (isGitProj) saved.branch else "",
                baseBranch = if (isGitProj) saved.baseBranch else "",
                createWorktree = isGitProj && saved.createWorktree,
                isSubmitting = false,
                submissionId = 0L,
            )
            resumedDraft = nextDraft
            draftsChanged = archived != cur.newSessionDrafts
            cur.copy(
                currentTab = MainTab.SESSIONS,
                newSessionProjectPickerOpen = false,
                detailRoute = null,
                returnSettingsCategoryAfterPairing = null,
                usageQuotasDrawerOpen = false,
                newSessionDrafts = archived,
                draftSession = nextDraft,
            )
        }
        if (draftsChanged || mapLock.withLock { draftPersistDirty }) {
            flushComposerDraftsNow(_uiState.value)
        }
        val resumed = resumedDraft ?: return
        syncNotificationForegroundPolicy()
        syncUsageAutoRefreshTicker()
        val resolvedProject = _uiState.value.projects.firstOrNull { it.id == resumed.projectId }
        val hostId = resumed.hostId.ifBlank { resolvedProject?.hostId.orEmpty() }
        if (hostId.isNotBlank() && resumed.projectId.isNotBlank()) {
            if (resolvedProject?.isGit != false) {
                refreshBranches(hostId, resumed.projectId)
            }
            refreshWorktrees(hostId, resumed.projectId)
        }
    }

    fun discardNewSessionDraft(projectKey: String) {
        val key = projectKey.trim()
        if (key.isEmpty()) return
        var draftsChanged = false
        _uiState.update { cur ->
            val nextNewDrafts = cur.newSessionDrafts - key
            val nextActive = if (cur.draftSession != null && draftProjectStorageKey(cur.draftSession.projectId) == key) {
                null
            } else {
                cur.draftSession
            }
            draftsChanged = nextNewDrafts != cur.newSessionDrafts
            cur.copy(
                newSessionDrafts = nextNewDrafts,
                draftSession = nextActive,
            )
        }
        if (draftsChanged || mapLock.withLock { draftPersistDirty }) {
            flushComposerDraftsNow(_uiState.value)
        }
        syncUsageAutoRefreshTicker()
    }

    fun updateSessionDraft(
        sessionId: String,
        text: String,
        attachments: List<ContextAttachment> = emptyList(),
    ) {
        val sid = sessionId.trim()
        if (sid.isEmpty()) return
        var draftsChanged = false
        _uiState.update { cur ->
            val nextDrafts = if (hasComposerDraftContent(text, attachments)) {
                val existing = cur.sessionDrafts[sid]
                if (existing != null && existing.text == text && existing.attachments == attachments) {
                    draftsChanged = false
                    return@update cur
                }
                cur.sessionDrafts + (
                    sid to ComposerDraft(
                        text = text,
                        attachments = attachments,
                        updatedAtMs = nowMsProvider(),
                    )
                    )
            } else {
                if (sid !in cur.sessionDrafts) {
                    draftsChanged = false
                    return@update cur
                }
                cur.sessionDrafts - sid
            }
            draftsChanged = nextDrafts != cur.sessionDrafts
            cur.copy(sessionDrafts = nextDrafts)
        }
        if (draftsChanged) {
            schedulePersistComposerDrafts(_uiState.value)
        }
    }

    fun discardSessionDraft(sessionId: String) {
        val sid = sessionId.trim()
        if (sid.isEmpty()) return
        var draftsChanged = false
        _uiState.update { cur ->
            val nextDiscardSeq = (cur.draftDiscardSeqBySession[sid] ?: 0L) + 1L
            val nextDiscardSeqMap = cur.draftDiscardSeqBySession + (sid to nextDiscardSeq)
            draftsChanged = sid in cur.sessionDrafts
            cur.copy(
                sessionDrafts = if (draftsChanged) cur.sessionDrafts - sid else cur.sessionDrafts,
                draftDiscardSeqBySession = nextDiscardSeqMap,
            )
        }
        if (draftsChanged || mapLock.withLock { draftPersistDirty }) {
            flushComposerDraftsAsync()
        }
    }

    fun updateDraftSession(transform: (DraftSessionState) -> DraftSessionState) {
        var draftsChanged = false
        _uiState.update { cur ->
            val currentDraft = cur.draftSession ?: return@update cur
            val updated = transform(currentDraft)
            val trackedBase = if (updated.accessMode != ProtocolConstants.ACCESS_PLAN) {
                updated.accessMode
            } else {
                updated.nonPlanAccessMode
            }
            val isGitProj = cur.isGitProject(updated.projectId)
            val nextDraft = updated.copy(
                branch = if (isGitProj) updated.branch else "",
                baseBranch = if (isGitProj) updated.baseBranch else "",
                createWorktree = isGitProj && updated.createWorktree,
                nonPlanAccessMode = trackedBase,
            )
            val prevKey = draftProjectStorageKey(currentDraft.projectId)
            val nextKey = draftProjectStorageKey(nextDraft.projectId)
            var nextNewDrafts = if (prevKey != nextKey) cur.newSessionDrafts - prevKey else cur.newSessionDrafts
            nextNewDrafts = if (hasComposerDraftContent(nextDraft.prompt, nextDraft.attachments)) {
                nextNewDrafts + (nextKey to nextDraft.copy(isSubmitting = false, submissionId = 0L))
            } else {
                nextNewDrafts - nextKey
            }
            draftsChanged = nextNewDrafts != cur.newSessionDrafts
            cur.copy(
                draftSession = nextDraft,
                newSessionDrafts = nextNewDrafts,
            )
        }
        if (draftsChanged) {
            schedulePersistComposerDrafts(_uiState.value)
        }
    }

    fun toggleDraftPlanMode() {
        var draftsChanged = false
        _uiState.update { cur ->
            val draft = cur.draftSession ?: return@update cur
            val nextDraft = if (draft.accessMode == ProtocolConstants.ACCESS_PLAN) {
                val restored = draft.nonPlanAccessMode
                    .takeIf { it.isNotBlank() && it != ProtocolConstants.ACCESS_PLAN }
                    ?: ProtocolConstants.ACCESS_FULL_AUTO
                draft.copy(accessMode = restored)
            } else {
                draft.copy(
                    nonPlanAccessMode = draft.accessMode.ifBlank { ProtocolConstants.ACCESS_FULL_AUTO },
                    accessMode = ProtocolConstants.ACCESS_PLAN,
                )
            }
            val key = draftProjectStorageKey(nextDraft.projectId)
            val nextNewDrafts = if (hasComposerDraftContent(nextDraft.prompt, nextDraft.attachments)) {
                cur.newSessionDrafts + (key to nextDraft.copy(isSubmitting = false, submissionId = 0L))
            } else {
                cur.newSessionDrafts
            }
            draftsChanged = nextNewDrafts != cur.newSessionDrafts
            cur.copy(
                draftSession = nextDraft,
                newSessionDrafts = nextNewDrafts,
            )
        }
        if (draftsChanged) {
            schedulePersistComposerDrafts(_uiState.value)
        }
    }

    fun cancelDraftSession() {
        updateArchivingActiveDraft { cur, archivedNewDrafts ->
            cur.copy(
                newSessionDrafts = archivedNewDrafts,
                draftSession = null,
            )
        }
        syncUsageAutoRefreshTicker()
    }

    fun submitDraftSession(
        promptOverride: String? = null,
        attachmentsOverride: List<ContextAttachment>? = null,
    ) {
        val draft = _uiState.value.draftSession ?: return
        if (draft.isSubmitting) return
        val prompt = (promptOverride ?: draft.prompt).trim()
        if (prompt.isEmpty()) return
        val attachments = attachmentsOverride ?: draft.attachments
        if (draft.projectId.isBlank()) {
            showToast(UiMessageSpec.StringKeySpec(SkeinStr.draft_no_project_err), SkeinToastTone.WARNING)
            return
        }
        val client = activeClient ?: return
        val submissionId = mapLock.withLock {
            draftSubmissionSeq += 1L
            draftSubmissionSeq
        }
        val effectiveLocale = resolveEffectiveLocaleTag(_uiState.value.language.tag)
        val initialTitle = deriveInitialSessionTitle(prompt, attachments, effectiveLocale)
        val draftSnapshot = draft.copy(
            prompt = prompt,
            attachments = attachments,
            isSubmitting = true,
            submissionId = submissionId,
        )
        if (attachments.any { isImageContextAttachment(it) && it.content.isNotBlank() }) {
            vmScope.launch(Dispatchers.Default) {
                preCacheOptimisticImageAttachments(
                    hostId = draftSnapshot.hostId,
                    projectId = draftSnapshot.projectId,
                    worktreeId = draftSnapshot.worktreeId,
                    attachments = attachments,
                )
            }
        }
        val draftKey = draftProjectStorageKey(draftSnapshot.projectId)
        cancelAllToastJobs()
        var removedOnSubmit = false
        _uiState.update { cur ->
            val nextNewDrafts = cur.newSessionDrafts - draftKey
            removedOnSubmit = nextNewDrafts != cur.newSessionDrafts
            cur.copy(
                draftSession = draftSnapshot,
                newSessionDrafts = nextNewDrafts,
                bannerMessage = null,
                toasts = emptyList(),
            )
        }
        if (removedOnSubmit || mapLock.withLock { draftPersistDirty }) {
            flushComposerDraftsNow(_uiState.value)
        }

        val isGitProject = _uiState.value.isGitProject(draftSnapshot.projectId)
        val effectiveCreateWorktree = isGitProject && draftSnapshot.createWorktree
        vmScope.launch {
            val createRes = client.createSessionAdvanced(
                hostId = draftSnapshot.hostId,
                projectId = draftSnapshot.projectId,
                worktreeId = if (effectiveCreateWorktree) "" else draftSnapshot.worktreeId,
                worktreeBranch = if (effectiveCreateWorktree) draftSnapshot.branch else "",
                baseBranch = if (isGitProject) draftSnapshot.baseBranch else "",
                title = initialTitle,
                harness = draftSnapshot.harness,
                model = draftSnapshot.model,
                reasoningEffort = draftSnapshot.reasoningEffort,
                accessMode = draftSnapshot.accessMode,
                createWorktree = effectiveCreateWorktree,
                locale = effectiveLocale,
            )
            if (activeClient !== client) return@launch
            if (createRes.isFailure) {
                val err = createRes.exceptionOrNull()!!
                val restoredDraft = draftSnapshot.copy(isSubmitting = false, submissionId = 0L)
                updateStateWithToast(
                    title = SkeinErrorLocalizer.fromThrowable(err),
                    tone = SkeinToastTone.DANGER,
                ) { cur ->
                    restoreFailedDraft(
                        cur = cur,
                        draftKey = draftKey,
                        restoredDraft = restoredDraft,
                        stillOnThisDraft = cur.isAwaitingDraftSubmission(submissionId),
                    )
                }
                flushComposerDraftsNow(_uiState.value)
                return@launch
            }
            val created = createRes.getOrThrow()
            val resolvedHostId = created.hostId.ifBlank { draftSnapshot.hostId }
            val resolvedProjectId = created.projectId.ifBlank { draftSnapshot.projectId }
            if (attachments.any { isImageContextAttachment(it) && it.content.isNotBlank() } &&
                (resolvedHostId != draftSnapshot.hostId ||
                    resolvedProjectId != draftSnapshot.projectId ||
                    created.worktreeId != draftSnapshot.worktreeId)
            ) {
                vmScope.launch(Dispatchers.Default) {
                    preCacheOptimisticImageAttachments(
                        hostId = resolvedHostId,
                        projectId = resolvedProjectId,
                        worktreeId = created.worktreeId,
                        attachments = attachments,
                    )
                }
            }
            val turnRes = client.startTurnWithAttachments(
                hostId = resolvedHostId,
                sessionId = created.id,
                prompt = prompt,
                attachments = attachments,
            )
            if (activeClient !== client) return@launch
            if (turnRes.isFailure) {
                val err = turnRes.exceptionOrNull()!!
                runCatching {
                    client.archiveSession(created.hostId.ifBlank { draftSnapshot.hostId }, created.id, true)
                }
                if (activeClient !== client) return@launch
                val restoredDraft = draftSnapshot.copy(isSubmitting = false, submissionId = 0L)
                updateStateWithToast(
                    title = SkeinErrorLocalizer.fromThrowable(err),
                    tone = SkeinToastTone.DANGER,
                ) { cur ->
                    restoreFailedDraft(
                        cur = cur,
                        draftKey = draftKey,
                        restoredDraft = restoredDraft,
                        stillOnThisDraft = cur.isAwaitingDraftSubmission(submissionId),
                    )
                }
                flushComposerDraftsNow(_uiState.value)
                return@launch
            }

            var removedAfterSuccess = false
            _uiState.update { cur ->
                val nextNonPlan = if (draftSnapshot.accessMode == ProtocolConstants.ACCESS_PLAN) {
                    cur.nonPlanAccessModeBySession + (created.id to draftSnapshot.nonPlanAccessMode)
                } else {
                    cur.nonPlanAccessModeBySession + (created.id to draftSnapshot.accessMode)
                }
                val stillOnThisDraft = cur.isAwaitingDraftSubmission(submissionId)
                val nextNewDrafts = cur.newSessionDrafts - draftKey
                removedAfterSuccess = nextNewDrafts != cur.newSessionDrafts
                cur.copy(
                    draftSession = if (stillOnThisDraft) null else cur.draftSession,
                    newSessionDrafts = nextNewDrafts,
                    detailRoute = if (stillOnThisDraft) DetailRoute.ThreadTimeline(created.id) else cur.detailRoute,
                    nonPlanAccessModeBySession = nextNonPlan,
                )
            }
            if (removedAfterSuccess) {
                flushComposerDraftsNow(_uiState.value)
            }
            syncNotificationForegroundPolicy()
            refreshSessionCommands(created.id)
            if (created.worktreeId.isNotBlank()) {
                refreshWorktreeFiles(created.hostId.ifBlank { draftSnapshot.hostId }, created.worktreeId)
            }
        }
    }

    private fun SkeinUiState.isAwaitingDraftSubmission(submissionId: Long): Boolean =
        detailRoute == null &&
            draftSession?.isSubmitting == true &&
            draftSession.submissionId == submissionId

    // --- Session Operations ---

    fun renameSession(sessionId: String, title: String) {
        val trimmed = title.trim()
        if (trimmed.isEmpty()) return
        val session = _uiState.value.findSession(sessionId) ?: return
        val client = activeClient ?: return
        vmScope.launch {
            client.renameSession(session.hostId, sessionId, trimmed).onSuccess { updated ->
                if (activeClient !== client) return@onSuccess
                val resolvedTitle = updated.title.ifBlank { trimmed }
                _uiState.update { cur ->
                    val nextArchived = if (cur.archivedSessions.any { it.id == sessionId }) {
                        cur.archivedSessions.map { s ->
                            if (s.id == sessionId) s.copy(title = resolvedTitle) else s
                        }
                    } else {
                        cur.archivedSessions
                    }
                    cur.copy(archivedSessions = nextArchived)
                }
            }.onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    private fun isSessionArchivedInState(state: SkeinUiState, session: Session): Boolean =
        session.archived || state.sessions.none { it.id == session.id }

    private fun beginPendingReactivation(sessionId: String) {
        if (sessionId.isBlank()) return
        mapLock.withLock {
            inFlightReactivationCounts[sessionId] = (inFlightReactivationCounts[sessionId] ?: 0) + 1
        }
    }

    private fun clearPendingReactivation(sessionId: String) {
        if (sessionId.isBlank()) return
        mapLock.withLock {
            inFlightReactivationCounts.remove(sessionId)
            locallyPromotedReactivatingIds.remove(sessionId)
        }
    }

    private fun completePendingReactivationFailure(sessionId: String) {
        if (sessionId.isBlank()) return
        mapLock.withLock {
            val rem = (inFlightReactivationCounts[sessionId] ?: 0) - 1
            if (rem > 0) {
                inFlightReactivationCounts[sessionId] = rem
            } else {
                inFlightReactivationCounts.remove(sessionId)
            }
        }
    }

    private fun promoteArchivedSessionToActiveLocally(session: Session) {
        val sessionId = session.id
        if (sessionId.isBlank()) return
        _uiState.update { cur ->
            val nextArchived = cur.archivedSessions.filterNot { it.id == sessionId }
            val existingActive = cur.sessions.firstOrNull { it.id == sessionId }
            val existingArchived = cur.archivedSessions.firstOrNull { it.id == sessionId }
            val reactivated = (existingActive ?: existingArchived ?: session).copy(
                archived = false,
                pinned = false,
            )
            val nextSessions = if (existingActive != null) {
                cur.sessions.map { if (it.id == sessionId) reactivated else it }
            } else {
                (cur.sessions + reactivated).sortedWith(
                    compareByDescending<Session> { it.unreadApprovals > 0 }
                        .thenByDescending { it.status == ProtocolConstants.SESSION_RUNNING }
                        .thenByDescending { it.updatedAt },
                )
            }
            val updatedState = cur.copy(
                archivedSessions = nextArchived,
                sessions = nextSessions,
            )
            updatedState.copy(
                groupedSessions = SidebarGroupingFallback.sanitizeGroups(
                    SidebarGroupingFallback.groupSessions(
                        snap = updatedState.toGroupingSnapshot(),
                        mode = updatedState.groupMode,
                        sortOrder = updatedState.sortOrder,
                        query = "",
                    ),
                ),
            )
        }
    }

    private fun completePendingReactivationSuccess(
        client: SkeinMobileClient,
        session: Session,
        hostId: String,
    ) {
        val sessionId = session.id
        if (sessionId.isBlank()) return
        val alreadyInBridgeSnap = client.state.value.snapshot.sessions.containsKey(sessionId)
        if (!alreadyInBridgeSnap) {
            mapLock.withLock {
                locallyPromotedReactivatingIds.add(sessionId)
            }
        }
        promoteArchivedSessionToActiveLocally(session)
        val needRefresh = mapLock.withLock {
            val rem = (inFlightReactivationCounts[sessionId] ?: 0) - 1
            if (rem > 0) {
                inFlightReactivationCounts[sessionId] = rem
            } else {
                inFlightReactivationCounts.remove(sessionId)
            }
            if (alreadyInBridgeSnap) {
                locallyPromotedReactivatingIds.remove(sessionId)
                false
            } else {
                locallyPromotedReactivatingIds.add(sessionId)
                true
            }
        }
        if (needRefresh && hostId.isNotBlank()) {
            refreshSessions(hostId, "", false)
        }
        val postState = _uiState.value
        if (!postState.demoMode) {
            val tl = postState.timelines[sessionId]
            val resolvedHostState = postState.resolveHostState(hostId.ifBlank { session.hostId })
            if (resolvedHostState != null &&
                resolvedHostState.host.id.isNotBlank() &&
                resolvedHostState.isLive &&
                (tl == null || !tl.hasConversationHistory() || tl.timelineIncomplete)
            ) {
                hydrateSessionTimeline(resolvedHostState.host.id, sessionId)
            }
        }
    }

    fun archiveSession(sessionId: String, archived: Boolean = true) {
        val session = _uiState.value.findSession(sessionId) ?: return
        val client = activeClient ?: return
        if (archived) {
            clearPendingReactivation(sessionId)
        } else {
            beginPendingReactivation(sessionId)
        }
        vmScope.launch {
            var settled = false
            try {
                client.archiveSession(session.hostId, sessionId, archived).onSuccess {
                    settled = true
                    if (activeClient !== client) return@onSuccess
                    if (archived) {
                        clearPendingReactivation(sessionId)
                        attentionPingHistoryBySession.remove(sessionId)
                        chattyOfferShownAtBySession.remove(sessionId)
                        var draftRemoved = false
                        _uiState.update { cur ->
                            val archivedEntry = session.copy(archived = true, pinned = false)
                            val nextArchived = (cur.archivedSessions.filterNot { it.id == sessionId } + archivedEntry)
                                .sortedByDescending { it.updatedAt }
                            val nextSessions = cur.sessions.filterNot { it.id == sessionId }
                            val nextRoute = if ((cur.detailRoute as? DetailRoute.ThreadTimeline)?.sessionId == sessionId) {
                                null
                            } else {
                                cur.detailRoute
                            }
                            val nextSessionDrafts = cur.sessionDrafts - sessionId
                            draftRemoved = nextSessionDrafts != cur.sessionDrafts
                            val updatedState = cur.copy(
                                sessions = nextSessions,
                                archivedSessions = nextArchived,
                                detailRoute = nextRoute,
                                sessionDrafts = nextSessionDrafts,
                                draftDiscardSeqBySession = cur.draftDiscardSeqBySession - sessionId,
                                nonPlanAccessModeBySession = cur.nonPlanAccessModeBySession - sessionId,
                                pendingAnnotationsBySession = cur.pendingAnnotationsBySession - sessionId,
                            )
                            updatedState.copy(
                                groupedSessions = SidebarGroupingFallback.sanitizeGroups(
                                    SidebarGroupingFallback.groupSessions(
                                        snap = updatedState.toGroupingSnapshot(),
                                        mode = updatedState.groupMode,
                                        sortOrder = updatedState.sortOrder,
                                        query = "",
                                    ),
                                ),
                            )
                        }
                        if (draftRemoved) {
                            flushComposerDraftsNow(_uiState.value)
                        }
                        syncNotificationForegroundPolicy()
                        syncUsageAutoRefreshTicker()
                    } else {
                        completePendingReactivationSuccess(
                            client = client,
                            session = session,
                            hostId = session.hostId,
                        )
                    }
                }.onFailure { err ->
                    settled = true
                    if (!archived && activeClient === client) {
                        completePendingReactivationFailure(sessionId)
                    }
                    showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
                }
            } finally {
                if (!archived && !settled && activeClient === client) {
                    completePendingReactivationFailure(sessionId)
                }
            }
        }
    }

    fun sleepSession(sessionId: String) {
        val session = _uiState.value.findSession(sessionId) ?: return
        val client = activeClient ?: return
        vmScope.launch {
            client.sleepSession(session.hostId, sessionId).onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    fun setSessionUnread(sessionId: String, unread: Boolean) {
        val session = _uiState.value.findSession(sessionId) ?: return
        val client = activeClient ?: return
        if (unread && unreadDwellSessionId == sessionId) {
            cancelPendingUnreadDwell()
        }
        val previousUnread = session.unread
        val flagSeq = bumpSessionFlagSeq(sessionId, "unread")
        _uiState.update { cur ->
            val nextSessions = if (cur.sessions.any { it.id == sessionId && it.unread != unread }) {
                cur.sessions.map { s ->
                    if (s.id == sessionId) s.copy(unread = unread) else s
                }
            } else {
                cur.sessions
            }
            val nextArchived = if (cur.archivedSessions.any { it.id == sessionId && it.unread != unread }) {
                cur.archivedSessions.map { s ->
                    if (s.id == sessionId) s.copy(unread = unread) else s
                }
            } else {
                cur.archivedSessions
            }
            if (nextSessions === cur.sessions && nextArchived === cur.archivedSessions) {
                cur
            } else {
                cur.copy(sessions = nextSessions, archivedSessions = nextArchived)
            }
        }
        vmScope.launch {
            client.setSessionState(session.hostId, sessionId, unread = unread).onSuccess { updated ->
                if (activeClient !== client) return@onSuccess
                if (!isSessionFlagCurrent(sessionId, "unread", flagSeq)) return@onSuccess
                val resolvedUnread = if (updated.id.isNotBlank()) updated.unread else unread
                _uiState.update { cur ->
                    val nextSessions = if (cur.sessions.any { it.id == sessionId && it.unread != resolvedUnread }) {
                        cur.sessions.map { s ->
                            if (s.id == sessionId) s.copy(unread = resolvedUnread) else s
                        }
                    } else {
                        cur.sessions
                    }
                    val nextArchived = if (cur.archivedSessions.any { it.id == sessionId && it.unread != resolvedUnread }) {
                        cur.archivedSessions.map { s ->
                            if (s.id == sessionId) s.copy(unread = resolvedUnread) else s
                        }
                    } else {
                        cur.archivedSessions
                    }
                    if (nextSessions === cur.sessions && nextArchived === cur.archivedSessions) {
                        cur
                    } else {
                        cur.copy(sessions = nextSessions, archivedSessions = nextArchived)
                    }
                }
            }.onFailure { err ->
                if (activeClient !== client) return@onFailure
                if (!isSessionFlagCurrent(sessionId, "unread", flagSeq)) return@onFailure
                updateStateWithToast(
                    title = SkeinErrorLocalizer.fromThrowable(err),
                    tone = SkeinToastTone.DANGER,
                ) { cur ->
                    val rolledSessions = if (cur.sessions.any { it.id == sessionId && it.unread != previousUnread }) {
                        cur.sessions.map { s ->
                            if (s.id == sessionId) s.copy(unread = previousUnread) else s
                        }
                    } else {
                        cur.sessions
                    }
                    val rolledArchived = if (cur.archivedSessions.any { it.id == sessionId && it.unread != previousUnread }) {
                        cur.archivedSessions.map { s ->
                            if (s.id == sessionId) s.copy(unread = previousUnread) else s
                        }
                    } else {
                        cur.archivedSessions
                    }
                    cur.copy(sessions = rolledSessions, archivedSessions = rolledArchived)
                }
            }
        }
    }

    fun setSessionMuted(sessionId: String, muted: Boolean) {
        val session = _uiState.value.findSession(sessionId) ?: return
        val client = activeClient ?: return
        val previousMuted = session.muted
        val flagSeq = bumpSessionFlagSeq(sessionId, "muted")
        if (muted) {
            attentionPingHistoryBySession.remove(sessionId)
            chattyOfferShownAtBySession.remove(sessionId)
        }
        _uiState.update { cur ->
            val nextSessions = if (cur.sessions.any { it.id == sessionId && it.muted != muted }) {
                cur.sessions.map { s ->
                    if (s.id == sessionId) s.copy(muted = muted) else s
                }
            } else {
                cur.sessions
            }
            val nextArchived = if (cur.archivedSessions.any { it.id == sessionId && it.muted != muted }) {
                cur.archivedSessions.map { s ->
                    if (s.id == sessionId) s.copy(muted = muted) else s
                }
            } else {
                cur.archivedSessions
            }
            if (nextSessions === cur.sessions && nextArchived === cur.archivedSessions) {
                cur
            } else {
                cur.copy(sessions = nextSessions, archivedSessions = nextArchived)
            }
        }
        vmScope.launch {
            client.setSessionState(session.hostId, sessionId, muted = muted).onSuccess { updated ->
                if (activeClient !== client) return@onSuccess
                if (!isSessionFlagCurrent(sessionId, "muted", flagSeq)) return@onSuccess
                val resolvedMuted = if (updated.id.isNotBlank()) updated.muted else muted
                _uiState.update { cur ->
                    val nextSessions = if (cur.sessions.any { it.id == sessionId && it.muted != resolvedMuted }) {
                        cur.sessions.map { s ->
                            if (s.id == sessionId) s.copy(muted = resolvedMuted) else s
                        }
                    } else {
                        cur.sessions
                    }
                    val nextArchived = if (cur.archivedSessions.any { it.id == sessionId && it.muted != resolvedMuted }) {
                        cur.archivedSessions.map { s ->
                            if (s.id == sessionId) s.copy(muted = resolvedMuted) else s
                        }
                    } else {
                        cur.archivedSessions
                    }
                    if (nextSessions === cur.sessions && nextArchived === cur.archivedSessions) {
                        cur
                    } else {
                        cur.copy(sessions = nextSessions, archivedSessions = nextArchived)
                    }
                }
            }.onFailure { err ->
                if (activeClient !== client) return@onFailure
                if (!isSessionFlagCurrent(sessionId, "muted", flagSeq)) return@onFailure
                updateStateWithToast(
                    title = SkeinErrorLocalizer.fromThrowable(err),
                    tone = SkeinToastTone.DANGER,
                ) { cur ->
                    val rolledSessions = if (cur.sessions.any { it.id == sessionId && it.muted != previousMuted }) {
                        cur.sessions.map { s ->
                            if (s.id == sessionId) s.copy(muted = previousMuted) else s
                        }
                    } else {
                        cur.sessions
                    }
                    val rolledArchived = if (cur.archivedSessions.any { it.id == sessionId && it.muted != previousMuted }) {
                        cur.archivedSessions.map { s ->
                            if (s.id == sessionId) s.copy(muted = previousMuted) else s
                        }
                    } else {
                        cur.archivedSessions
                    }
                    cur.copy(sessions = rolledSessions, archivedSessions = rolledArchived)
                }
            }
        }
    }

    fun setSessionPinned(sessionId: String, pinned: Boolean) {
        val session = _uiState.value.findSession(sessionId) ?: return
        if (session.archived && pinned) return
        val client = activeClient ?: return
        val previousPinned = session.pinned
        val flagSeq = bumpSessionFlagSeq(sessionId, "pinned")
        val targetPinned = if (session.archived) false else pinned
        _uiState.update { cur ->
            val nextSessions = cur.sessions.map { s ->
                if (s.id == sessionId) s.copy(pinned = targetPinned) else s
            }
            val updatedState = cur.copy(sessions = nextSessions)
            updatedState.copy(
                groupedSessions = SidebarGroupingFallback.groupSessions(
                    snap = updatedState.toGroupingSnapshot(),
                    mode = updatedState.groupMode,
                    sortOrder = updatedState.sortOrder,
                    query = "",
                ),
            )
        }
        vmScope.launch {
            client.setSessionState(session.hostId, sessionId, pinned = targetPinned)
                .onSuccess { updated ->
                    if (activeClient !== client) return@onSuccess
                    if (!isSessionFlagCurrent(sessionId, "pinned", flagSeq)) return@onSuccess
                    val resolvedPinned = if (updated.id.isNotBlank()) updated.pinned else targetPinned
                    _uiState.update { cur ->
                        val nextSessions = cur.sessions.map { s ->
                            if (s.id == sessionId) s.copy(pinned = resolvedPinned) else s
                        }
                        val updatedState = cur.copy(sessions = nextSessions)
                        updatedState.copy(
                            groupedSessions = SidebarGroupingFallback.groupSessions(
                                snap = updatedState.toGroupingSnapshot(),
                                mode = updatedState.groupMode,
                                sortOrder = updatedState.sortOrder,
                                query = "",
                            ),
                        )
                    }
                }
                .onFailure { err ->
                    if (activeClient !== client) return@onFailure
                    if (!isSessionFlagCurrent(sessionId, "pinned", flagSeq)) return@onFailure
                    updateStateWithToast(
                        title = SkeinErrorLocalizer.fromThrowable(err),
                        tone = SkeinToastTone.DANGER,
                    ) { cur ->
                        val rolledBackSessions = cur.sessions.map { s ->
                            if (s.id == sessionId) s.copy(pinned = previousPinned) else s
                        }
                        val updatedState = cur.copy(sessions = rolledBackSessions)
                        updatedState.copy(
                            groupedSessions = SidebarGroupingFallback.groupSessions(
                                snap = updatedState.toGroupingSnapshot(),
                                mode = updatedState.groupMode,
                                sortOrder = updatedState.sortOrder,
                                query = "",
                            ),
                        )
                    }
                }
        }
    }

    fun deleteSession(sessionId: String) {
        val session = _uiState.value.findSession(sessionId) ?: return
        val client = activeClient ?: return
        clearPendingReactivation(sessionId)
        attentionPingHistoryBySession.remove(sessionId)
        chattyOfferShownAtBySession.remove(sessionId)
        var draftRemoved = false
        _uiState.update { cur ->
            val nextRoute = if ((cur.detailRoute as? DetailRoute.ThreadTimeline)?.sessionId == sessionId) {
                null
            } else {
                cur.detailRoute
            }
            val nextSessionDrafts = cur.sessionDrafts - sessionId
            draftRemoved = nextSessionDrafts != cur.sessionDrafts
            cur.copy(
                detailRoute = nextRoute,
                archivedSessions = cur.archivedSessions.filterNot { it.id == sessionId },
                sessionDrafts = nextSessionDrafts,
                draftDiscardSeqBySession = cur.draftDiscardSeqBySession - sessionId,
                nonPlanAccessModeBySession = cur.nonPlanAccessModeBySession - sessionId,
                pendingAnnotationsBySession = cur.pendingAnnotationsBySession - sessionId,
                dismissedSessionErrorKeys = cur.dismissedSessionErrorKeys - sessionId,
            )
        }
        if (draftRemoved) {
            flushComposerDraftsNow(_uiState.value)
        }
        syncNotificationForegroundPolicy()
        syncUsageAutoRefreshTicker()
        vmScope.launch {
            client.deleteSession(session.hostId, sessionId).onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    fun dismissModelSwitchError() {
        _uiState.update { it.copy(modelSwitchError = null) }
    }

    fun dismissSessionError(sessionId: String) {
        val sid = sessionId.trim()
        if (sid.isEmpty()) return
        _uiState.update { cur ->
            val tl = cur.timelines[sid]
            val currentErr = tl?.lastError
            val nextDismissed = if (currentErr != null) {
                cur.dismissedSessionErrorKeys + (sid to sessionErrorKey(currentErr))
            } else {
                cur.dismissedSessionErrorKeys
            }
            val nextTimelines = if (tl != null && tl.lastError != null) {
                cur.timelines + (sid to tl.copy(lastError = null))
            } else {
                cur.timelines
            }
            cur.copy(
                timelines = nextTimelines,
                dismissedSessionErrorKeys = nextDismissed,
            )
        }
    }

    private fun clearSessionTimelineError(sessionId: String) {
        val sid = sessionId.trim()
        if (sid.isEmpty()) return
        _uiState.update { cur ->
            val tl = cur.timelines[sid]
            val hasDismissed = sid in cur.dismissedSessionErrorKeys
            if (tl?.lastError == null && !hasDismissed) {
                cur
            } else {
                cur.copy(
                    timelines = if (tl != null && tl.lastError != null) {
                        cur.timelines + (sid to tl.copy(lastError = null))
                    } else {
                        cur.timelines
                    },
                    dismissedSessionErrorKeys = if (hasDismissed) {
                        cur.dismissedSessionErrorKeys - sid
                    } else {
                        cur.dismissedSessionErrorKeys
                    },
                )
            }
        }
    }

    private fun settleTimelineAfterRecovery(timeline: SessionTimeline): SessionTimeline {
        val settledMessages = if (timeline.messages.any { it.streaming }) {
            timeline.messages.map { if (it.streaming) it.copy(streaming = false) else it }
        } else {
            timeline.messages
        }
        val settledThoughts = if (timeline.thoughts.any { !it.completed }) {
            timeline.thoughts.map { if (!it.completed) it.copy(completed = true) else it }
        } else {
            timeline.thoughts
        }
        val settledToolCalls = timeline.toolCalls.map { tc ->
            val isSubagent = ActivitySummaryFallback.classifyCategory(tc.kind, tc.name) ==
                ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT
            if (!isSubagent && LocalPresenterRules.isToolCallActive(tc.status)) {
                tc.copy(status = "done")
            } else {
                tc
            }
        }
        val settledWorkLog = timeline.workLog.map { wl ->
            val hasChildSession = wl.subagent != null && wl.subagent.childSessionId.isNotBlank()
            val isSubagent = hasChildSession ||
                ActivitySummaryFallback.classifyCategory(wl.kind, wl.title) ==
                ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT
            if (!isSubagent && LocalPresenterRules.isToolCallActive(wl.status)) {
                wl.copy(status = "done")
            } else {
                wl
            }
        }
        val settledActivitySummary = timeline.activitySummary?.let { summary ->
            if (summary.items.any { it.active && it.category != ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT }) {
                ActivitySummaryFallback.fromItems(
                    summary.items.map { item ->
                        if (item.active && item.category != ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT) {
                            item.copy(status = "done", active = false)
                        } else {
                            item
                        }
                    },
                )
            } else {
                summary
            }
        }
        return timeline.copy(
            messages = settledMessages,
            thoughts = settledThoughts,
            toolCalls = settledToolCalls,
            workLog = settledWorkLog,
            activitySummary = settledActivitySummary,
            lastError = null,
        )
    }

    private fun resolveModelEffortsCount(
        state: SkeinUiState,
        hostId: String,
        harness: String,
        modelId: String,
    ): Int {
        val hostState = state.resolveHostState(hostId) ?: return 0
        val normalizedHarness = harness.trim().lowercase()
        val harnessInfo = hostState.harnesses.firstOrNull {
            it.kind.equals(normalizedHarness, ignoreCase = true)
        } ?: return 0
        val trimmedModel = modelId.trim()
        val matched = if (trimmedModel.isNotEmpty()) {
            harnessInfo.models.firstOrNull {
                it.id == trimmedModel || it.displayName.equals(trimmedModel, ignoreCase = true)
            }
        } else {
            null
        } ?: harnessInfo.models.firstOrNull { it.default }
            ?: harnessInfo.models.firstOrNull()
        return matched?.efforts?.size ?: 0
    }

    fun setSessionHarness(
        sessionId: String,
        harness: String,
        model: String = "",
        reasoningEffort: String = "",
    ) {
        if (_uiState.value.modelSwitchInFlight) return
        val session = _uiState.value.findSession(sessionId) ?: return
        val client = activeClient ?: return
        _uiState.update { it.copy(modelSwitchInFlight = true, modelSwitchError = null) }
        vmScope.launch {
            try {
                client.setSessionHarnessWithEffort(
                    hostId = session.hostId,
                    sessionId = sessionId,
                    harness = harness,
                    model = model,
                    reasoningEffort = reasoningEffort,
                ).onSuccess { updatedSession ->
                    if (activeClient !== client) return@onSuccess
                    _uiState.update { cur ->
                        val resolvedHarness = updatedSession.harness.ifBlank { harness.trim() }
                        val resolvedModel = updatedSession.model.ifBlank { model.trim() }
                        val resolvedEffort = updatedSession.reasoningEffort.ifBlank { reasoningEffort.trim() }
                        val effortsCount = resolveModelEffortsCount(
                            state = cur,
                            hostId = session.hostId,
                            harness = resolvedHarness,
                            modelId = resolvedModel,
                        )
                        val returnedStatus = updatedSession.status.trim()
                        val resolvedStatus = when {
                            returnedStatus.isNotEmpty() &&
                                returnedStatus != ProtocolConstants.SESSION_ERROR &&
                                returnedStatus != ProtocolConstants.SESSION_RUNNING -> returnedStatus
                            else -> ProtocolConstants.SESSION_IDLE
                        }
                        fun patchSession(existing: Session): Session =
                            if (existing.id == sessionId) {
                                existing.copy(
                                    harness = resolvedHarness.ifBlank { existing.harness },
                                    model = resolvedModel.ifBlank { existing.model },
                                    reasoningEffort = resolvedEffort,
                                    status = resolvedStatus,
                                    unreadApprovals = if (resolvedStatus == ProtocolConstants.SESSION_IDLE) {
                                        0
                                    } else {
                                        existing.unreadApprovals
                                    },
                                    capabilities = if (updatedSession.id.isNotBlank()) {
                                        updatedSession.capabilities
                                    } else {
                                        existing.capabilities
                                    },
                                )
                            } else {
                                existing
                            }
                        val updatedSessions = cur.sessions.map(::patchSession)
                        val updatedArchived = if (cur.archivedSessions.any { it.id == sessionId }) {
                            cur.archivedSessions.map(::patchSession)
                        } else {
                            cur.archivedSessions
                        }
                        val updatedTimelines = cur.timelines[sessionId]?.let { existingTl ->
                            cur.timelines + (sessionId to settleTimelineAfterRecovery(existingTl))
                        } ?: cur.timelines
                        val updatedApprovals = if (cur.approvals.any { it.sessionId == sessionId }) {
                            cur.approvals.filterNot { it.sessionId == sessionId }
                        } else {
                            cur.approvals
                        }
                        cur.copy(
                            sessions = updatedSessions,
                            archivedSessions = updatedArchived,
                            timelines = updatedTimelines,
                            approvals = updatedApprovals,
                            dismissedSessionErrorKeys = cur.dismissedSessionErrorKeys - sessionId,
                            handoffPreview = null,
                            modelSwitchInFlight = false,
                            modelSwitchError = null,
                            modelSwitchCompletedSeq = cur.modelSwitchCompletedSeq + 1L,
                            modelSwitchLastEffortsCount = effortsCount,
                        )
                    }
                    refreshSessionCommands(sessionId)
                }.onFailure { err ->
                    if (activeClient !== client) return@onFailure
                    _uiState.update {
                        it.copy(
                            modelSwitchInFlight = false,
                            modelSwitchError = SkeinErrorLocalizer.fromThrowable(err),
                        )
                    }
                }
            } finally {
                if (activeClient === client && _uiState.value.modelSwitchInFlight) {
                    _uiState.update { it.copy(modelSwitchInFlight = false) }
                }
            }
        }
    }

    fun setSessionModel(sessionId: String, model: String, reasoningEffort: String = "") {
        if (_uiState.value.modelSwitchInFlight) return
        val session = _uiState.value.findSession(sessionId) ?: return
        val client = activeClient ?: return
        _uiState.update { it.copy(modelSwitchInFlight = true, modelSwitchError = null) }
        vmScope.launch {
            try {
                client.setSessionModelWithEffort(session.hostId, sessionId, model, reasoningEffort)
                    .onSuccess {
                        if (activeClient !== client) return@onSuccess
                        _uiState.update { cur ->
                            val curSession = cur.findSession(sessionId) ?: session
                            val resolvedModel = model.trim().ifBlank { curSession.model }
                            val resolvedEffort = reasoningEffort.trim()
                            val effortsCount = resolveModelEffortsCount(
                                state = cur,
                                hostId = curSession.hostId,
                                harness = curSession.harness,
                                modelId = resolvedModel,
                            )
                            fun patchSession(existing: Session): Session =
                                if (existing.id == sessionId) {
                                    val recoveredToIdle = existing.status == ProtocolConstants.SESSION_ERROR ||
                                        existing.status == ProtocolConstants.SESSION_RUNNING
                                    existing.copy(
                                        model = resolvedModel,
                                        reasoningEffort = resolvedEffort,
                                        status = if (recoveredToIdle) ProtocolConstants.SESSION_IDLE else existing.status,
                                        unreadApprovals = if (recoveredToIdle) 0 else existing.unreadApprovals,
                                    )
                                } else {
                                    existing
                                }
                            val updatedSessions = cur.sessions.map(::patchSession)
                            val updatedArchived = if (cur.archivedSessions.any { it.id == sessionId }) {
                                cur.archivedSessions.map(::patchSession)
                            } else {
                                cur.archivedSessions
                            }
                            val updatedTimelines = cur.timelines[sessionId]?.let { existingTl ->
                                cur.timelines + (sessionId to settleTimelineAfterRecovery(existingTl))
                            } ?: cur.timelines
                            cur.copy(
                                sessions = updatedSessions,
                                archivedSessions = updatedArchived,
                                timelines = updatedTimelines,
                                dismissedSessionErrorKeys = cur.dismissedSessionErrorKeys - sessionId,
                                modelSwitchInFlight = false,
                                modelSwitchError = null,
                                modelSwitchCompletedSeq = cur.modelSwitchCompletedSeq + 1L,
                                modelSwitchLastEffortsCount = effortsCount,
                            )
                        }
                    }
                    .onFailure { err ->
                        if (activeClient !== client) return@onFailure
                        _uiState.update {
                            it.copy(
                                modelSwitchInFlight = false,
                                modelSwitchError = SkeinErrorLocalizer.fromThrowable(err),
                            )
                        }
                    }
            } finally {
                if (activeClient === client && _uiState.value.modelSwitchInFlight) {
                    _uiState.update { it.copy(modelSwitchInFlight = false) }
                }
            }
        }
    }

    fun setSessionAccessMode(sessionId: String, mode: String) {
        val trimmed = mode.trim()
        if (trimmed.isEmpty()) return
        val session = _uiState.value.findSession(sessionId) ?: return
        if (trimmed != ProtocolConstants.ACCESS_PLAN) {
            _uiState.update { cur ->
                cur.copy(nonPlanAccessModeBySession = cur.nonPlanAccessModeBySession + (sessionId to trimmed))
            }
        }
        val client = activeClient ?: return
        vmScope.launch {
            client.setSessionAccessMode(session.hostId, sessionId, trimmed).onSuccess {
                if (activeClient !== client) return@onSuccess
                _uiState.update { cur ->
                    if (cur.archivedSessions.none { it.id == sessionId }) {
                        cur
                    } else {
                        cur.copy(
                            archivedSessions = cur.archivedSessions.map { existing ->
                                if (existing.id == sessionId) existing.copy(accessMode = trimmed) else existing
                            },
                        )
                    }
                }
            }.onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    fun togglePlanMode(sessionId: String) {
        val session = _uiState.value.findSession(sessionId) ?: return
        if (session.accessMode == ProtocolConstants.ACCESS_PLAN) {
            val restored = _uiState.value.nonPlanAccessModeBySession[sessionId]
                ?.takeIf { it.isNotBlank() && it != ProtocolConstants.ACCESS_PLAN }
                ?: _uiState.value.defaultAccessMode
                    .takeIf { it.isNotBlank() && it != ProtocolConstants.ACCESS_PLAN }
                ?: ProtocolConstants.ACCESS_FULL_AUTO
            setSessionAccessMode(sessionId, restored)
        } else {
            val prevMode = session.accessMode.ifBlank { ProtocolConstants.ACCESS_FULL_AUTO }
            _uiState.update { cur ->
                cur.copy(nonPlanAccessModeBySession = cur.nonPlanAccessModeBySession + (sessionId to prevMode))
            }
            setSessionAccessMode(sessionId, ProtocolConstants.ACCESS_PLAN)
        }
    }

    fun dismissWorktreeMoveError() {
        _uiState.update { it.copy(worktreeMoveError = null) }
    }

    fun moveSessionWorktree(
        sessionId: String,
        worktreeId: String = "",
        branch: String = "",
        baseBranch: String = "",
        createWorktree: Boolean = false,
    ) {
        if (_uiState.value.worktreeMoveInFlight) return
        val session = _uiState.value.findSession(sessionId) ?: return
        if (!_uiState.value.isGitProject(session.projectId)) return
        val client = activeClient ?: return
        val targetBranchHint = branch.trim().ifBlank {
            if (!createWorktree && worktreeId.isNotBlank()) {
                _uiState.value.worktrees[session.projectId]
                    .orEmpty()
                    .firstOrNull { it.id == worktreeId }
                    ?.let { wt -> wt.branch.trim().ifBlank { wt.name.trim() } }
                    .orEmpty()
            } else {
                ""
            }
        }
        _uiState.update {
            it.copy(
                worktreeMoveInFlight = true,
                worktreeMoveCreating = createWorktree,
                worktreeMoveTargetBranch = targetBranchHint,
                worktreeMoveError = null,
            )
        }
        vmScope.launch {
            try {
                client.moveSessionWorktree(
                    hostId = session.hostId,
                    sessionId = sessionId,
                    worktreeId = worktreeId,
                    branch = branch,
                    baseBranch = baseBranch,
                    createWorktree = createWorktree,
                ).onSuccess { updated ->
                    if (activeClient !== client) return@onSuccess
                    val refreshedWorktrees = client.listWorktrees(session.hostId, session.projectId).getOrNull()
                    if (activeClient !== client) return@onSuccess
                    val updatedWtId = updated.worktreeId.ifBlank { worktreeId }
                    val matchedWt = (refreshedWorktrees ?: _uiState.value.worktrees[session.projectId].orEmpty())
                        .firstOrNull { it.id == updatedWtId }
                    val resolvedBranch = matchedWt?.let { wt -> wt.branch.trim().ifBlank { wt.name.trim() } }
                        ?.ifBlank { null }
                        ?: targetBranchHint.ifBlank { null }
                        ?: updatedWtId.ifBlank { "main" }
                    val toastSpec = if (createWorktree) {
                        UiMessageSpec.StringKeySpec(SkeinStr.toast_worktree_created, listOf(resolvedBranch))
                    } else {
                        UiMessageSpec.StringKeySpec(SkeinStr.toast_worktree_moved, listOf(resolvedBranch))
                    }
                    updateStateWithToast(
                        title = toastSpec,
                        tone = SkeinToastTone.SUCCESS,
                    ) { cur ->
                        val nextWorktrees = if (refreshedWorktrees != null) {
                            cur.worktrees + (session.projectId to refreshedWorktrees)
                        } else {
                            cur.worktrees
                        }
                        val nextSessions = cur.sessions.map { existing ->
                            if (existing.id == sessionId && updatedWtId.isNotBlank()) {
                                existing.copy(worktreeId = updatedWtId)
                            } else {
                                existing
                            }
                        }
                        val nextArchived = if (updatedWtId.isNotBlank() && cur.archivedSessions.any { it.id == sessionId }) {
                            cur.archivedSessions.map { existing ->
                                if (existing.id == sessionId) existing.copy(worktreeId = updatedWtId) else existing
                            }
                        } else {
                            cur.archivedSessions
                        }
                        cur.copy(
                            sessions = nextSessions,
                            archivedSessions = nextArchived,
                            worktrees = nextWorktrees,
                            worktreeMoveInFlight = false,
                            worktreeMoveCreating = false,
                            worktreeMoveTargetBranch = "",
                            worktreeMoveError = null,
                            worktreeMoveCompletedSeq = cur.worktreeMoveCompletedSeq + 1L,
                        )
                    }
                    refreshBranches(session.hostId, session.projectId)
                    if (updatedWtId.isNotBlank()) {
                        refreshWorktreeFiles(session.hostId, updatedWtId)
                        refreshDiff(session.hostId, updatedWtId)
                    }
                }.onFailure { err ->
                    if (activeClient !== client) return@onFailure
                    _uiState.update {
                        it.copy(
                            worktreeMoveInFlight = false,
                            worktreeMoveCreating = false,
                            worktreeMoveTargetBranch = "",
                            worktreeMoveError = SkeinErrorLocalizer.fromThrowable(err),
                        )
                    }
                }
            } finally {
                if (activeClient === client && _uiState.value.worktreeMoveInFlight) {
                    _uiState.update {
                        it.copy(
                            worktreeMoveInFlight = false,
                            worktreeMoveCreating = false,
                            worktreeMoveTargetBranch = "",
                        )
                    }
                }
            }
        }
    }

    fun previewSessionHandoff(sessionId: String, targetHarness: String = "") {
        val session = _uiState.value.findSession(sessionId) ?: return
        val client = activeClient ?: return
        vmScope.launch {
            client.previewSessionHandoff(session.hostId, sessionId, targetHarness).onSuccess { pkt ->
                _uiState.update { it.copy(handoffPreview = pkt) }
            }.onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    fun clearHandoffPreview() {
        _uiState.update { it.copy(handoffPreview = null) }
    }

    fun refreshSessionCommands(sessionId: String) {
        val session = _uiState.value.findSession(sessionId) ?: return
        val client = activeClient ?: return
        vmScope.launch {
            client.listSessionCommands(session.hostId, sessionId).onSuccess { cmds ->
                _uiState.update { cur ->
                    cur.copy(sessionCommands = cur.sessionCommands + (sessionId to cmds))
                }
            }
        }
    }

    fun clearModelRefreshError() {
        _uiState.update { it.copy(modelRefreshError = null) }
    }

    fun clearModelRolesError() {
        _uiState.update { it.copy(modelRolesError = null) }
    }

    fun refreshModelRoles(hostId: String, refresh: Boolean = false) {
        val client = activeClient ?: return
        val state = _uiState.value
        val resolvedHost = state.resolveHostState(hostId)
        val targetHostId = resolvedHost?.host?.id ?: hostId.trim()
        if (targetHostId.isBlank()) return
        if (!state.demoMode && resolvedHost != null && !resolvedHost.isLive && !resolvedHost.host.connected) {
            if (refresh) {
                val errMsg = SkeinErrorLocalizer.fromErrorCode(ProtocolConstants.ERR_RELAY_UNREACHABLE)
                updateStateWithToast(title = errMsg, tone = SkeinToastTone.DANGER) {
                    it.copy(modelRolesError = errMsg)
                }
            }
            return
        }
        if (targetHostId in state.modelRolesLoadingHosts) return
        _uiState.update { cur ->
            cur.copy(
                modelRolesLoadingHosts = cur.modelRolesLoadingHosts + targetHostId,
                modelRolesError = if (refresh) null else cur.modelRolesError,
            )
        }
        vmScope.launch {
            try {
                client.listRoles(targetHostId, refresh).onSuccess { roles ->
                    if (activeClient !== client) return@onSuccess
                    _uiState.update { cur ->
                        val nextHosts = cur.hosts.map { hs ->
                            if (hs.host.id == targetHostId) hs.copy(roles = roles) else hs
                        }
                        cur.copy(
                            hosts = nextHosts,
                            modelRolesLoadingHosts = cur.modelRolesLoadingHosts - targetHostId,
                            modelRolesError = null,
                        )
                    }
                }.onFailure { err ->
                    if (activeClient !== client) return@onFailure
                    val errMsg = SkeinErrorLocalizer.fromThrowable(err)
                    if (refresh) {
                        updateStateWithToast(title = errMsg, tone = SkeinToastTone.DANGER) { cur ->
                            cur.copy(
                                modelRolesLoadingHosts = cur.modelRolesLoadingHosts - targetHostId,
                                modelRolesError = errMsg,
                            )
                        }
                    } else {
                        _uiState.update { cur ->
                            cur.copy(
                                modelRolesLoadingHosts = cur.modelRolesLoadingHosts - targetHostId,
                                modelRolesError = errMsg,
                            )
                        }
                    }
                }
            } finally {
                _uiState.update { cur ->
                    if (targetHostId in cur.modelRolesLoadingHosts) {
                        cur.copy(modelRolesLoadingHosts = cur.modelRolesLoadingHosts - targetHostId)
                    } else {
                        cur
                    }
                }
            }
        }
    }

    fun saveModelRoles(hostId: String, roles: Map<String, ModelRoleConfig>) {
        val client = activeClient ?: return
        val state = _uiState.value
        val resolvedHost = state.resolveHostState(hostId)
        val targetHostId = resolvedHost?.host?.id ?: hostId.trim()
        if (targetHostId.isBlank()) return
        if (!state.demoMode && resolvedHost != null && !resolvedHost.isLive && !resolvedHost.host.connected) {
            val errMsg = SkeinErrorLocalizer.fromErrorCode(ProtocolConstants.ERR_RELAY_UNREACHABLE)
            updateStateWithToast(title = errMsg, tone = SkeinToastTone.DANGER) {
                it.copy(modelRolesError = errMsg)
            }
            return
        }
        _uiState.update { it.copy(modelRolesSaving = true, modelRolesError = null) }
        vmScope.launch {
            try {
                client.setRoles(targetHostId, roles).onSuccess { updatedRoles ->
                    if (activeClient !== client) return@onSuccess
                    updateStateWithToast(
                        title = UiMessageSpec.StringKeySpec(SkeinStr.settings_roles_saved_toast),
                        tone = SkeinToastTone.SUCCESS,
                    ) { cur ->
                        val nextHosts = cur.hosts.map { hs ->
                            if (hs.host.id == targetHostId) hs.copy(roles = updatedRoles) else hs
                        }
                        cur.copy(
                            hosts = nextHosts,
                            modelRolesSaving = false,
                            modelRolesError = null,
                        )
                    }
                }.onFailure { err ->
                    if (activeClient !== client) return@onFailure
                    val errMsg = SkeinErrorLocalizer.fromThrowable(err)
                    updateStateWithToast(title = errMsg, tone = SkeinToastTone.DANGER) { cur ->
                        cur.copy(
                            modelRolesSaving = false,
                            modelRolesError = errMsg,
                        )
                    }
                }
            } finally {
                _uiState.update { cur ->
                    if (cur.modelRolesSaving) cur.copy(modelRolesSaving = false) else cur
                }
            }
        }
    }

    fun selectHarnessesHost(hostId: String) {
        val trimmed = hostId.trim()
        _uiState.update { cur ->
            cur.copy(
                selectedHarnessesHostId = trimmed,
                harnessUpgradeError = null,
                harnessUpgradeBusyPrompt = null,
            )
        }
        val state = _uiState.value
        val targetHost = state.resolveHostState(trimmed)
        if (targetHost != null && (state.demoMode || targetHost.isLive || targetHost.host.connected)) {
            refreshHarnessUpgradeStatus(targetHost.host.id)
        }
    }

    fun dismissHarnessUpgradeBusyPrompt() {
        _uiState.update { it.copy(harnessUpgradeBusyPrompt = null) }
    }

    fun clearHarnessUpgradeError() {
        _uiState.update { it.copy(harnessUpgradeError = null) }
    }

    fun refreshHarnessUpgradeStatus(hostId: String = "") {
        val client = activeClient ?: return
        val state = _uiState.value
        val requestedHostId = hostId.trim().ifEmpty { state.selectedHarnessesHostId }
        val resolvedHost = state.resolveHostState(requestedHostId)
        val targetHostId = resolvedHost?.host?.id ?: requestedHostId
        if (targetHostId.isBlank()) return
        if (!state.demoMode && resolvedHost != null && !resolvedHost.isLive && !resolvedHost.host.connected) {
            return
        }
        vmScope.launch {
            client.getHarnessUpgradeStatus(targetHostId, "").onSuccess { res ->
                if (activeClient !== client) return@onSuccess
                applyHarnessUpgradeResult(targetHostId, res)
            }.onFailure { err ->
                if (activeClient !== client) return@onFailure
                val msg = SkeinErrorLocalizer.fromThrowable(err)
                    .resolve(resolveEffectiveLocaleTag(_uiState.value.language.tag))
                _uiState.update { it.copy(harnessUpgradeError = msg) }
            }
        }
    }

    fun checkHarnessUpdates(hostId: String = "", harness: String = "", force: Boolean = true) {
        val client = activeClient ?: return
        val state = _uiState.value
        val requestedHostId = hostId.trim().ifEmpty { state.selectedHarnessesHostId }
        val resolvedHost = state.resolveHostState(requestedHostId)
        val targetHostId = resolvedHost?.host?.id ?: requestedHostId
        if (targetHostId.isBlank()) return
        if (!state.demoMode && resolvedHost != null && !resolvedHost.isLive && !resolvedHost.host.connected) {
            val errMsg = SkeinErrorLocalizer.fromErrorCode(ProtocolConstants.ERR_RELAY_UNREACHABLE)
                .resolve(resolveEffectiveLocaleTag(state.language.tag))
            _uiState.update { it.copy(harnessUpgradeError = errMsg) }
            return
        }
        _uiState.update { cur ->
            cur.copy(
                harnessesCheckBusy = true,
                harnessUpgradeError = null,
            )
        }
        val normalizedHarness = harness.trim().lowercase()
        vmScope.launch {
            try {
                client.checkHarnessUpdates(targetHostId, normalizedHarness, force).onSuccess { res ->
                    if (activeClient !== client) return@onSuccess
                    applyHarnessUpgradeResult(targetHostId, res)
                }.onFailure { err ->
                    if (activeClient !== client) return@onFailure
                    val msg = SkeinErrorLocalizer.fromThrowable(err)
                        .resolve(resolveEffectiveLocaleTag(_uiState.value.language.tag))
                    _uiState.update { it.copy(harnessUpgradeError = msg) }
                }
            } finally {
                _uiState.update { cur ->
                    if (cur.harnessesCheckBusy) cur.copy(harnessesCheckBusy = false) else cur
                }
            }
        }
    }

    fun upgradeHarness(hostId: String = "", harness: String = "", force: Boolean = false) {
        val client = activeClient ?: return
        val state = _uiState.value
        val requestedHostId = hostId.trim().ifEmpty { state.selectedHarnessesHostId }
        val resolvedHost = state.resolveHostState(requestedHostId)
        val targetHostId = resolvedHost?.host?.id ?: requestedHostId
        if (targetHostId.isBlank()) return
        if (!state.demoMode && resolvedHost != null && !resolvedHost.isLive && !resolvedHost.host.connected) {
            val errMsg = SkeinErrorLocalizer.fromErrorCode(ProtocolConstants.ERR_RELAY_UNREACHABLE)
                .resolve(resolveEffectiveLocaleTag(state.language.tag))
            _uiState.update { it.copy(harnessUpgradeError = errMsg) }
            return
        }
        val normalizedHarness = harness.trim().lowercase()
        _uiState.update { cur ->
            cur.copy(
                harnessUpgradeError = null,
                harnessUpgradeBusyPrompt = null,
            )
        }
        vmScope.launch {
            client.upgradeHarness(targetHostId, normalizedHarness, force).onSuccess { res ->
                if (activeClient !== client) return@onSuccess
                applyHarnessUpgradeResult(targetHostId, res)
            }.onFailure { err ->
                if (activeClient !== client) return@onFailure
                val rawMsg = err.message.orEmpty()
                if (rawMsg.contains(ProtocolConstants.ERR_HARNESS_UPGRADE_BUSY_SESSIONS)) {
                    val activeCount = extractBusyActiveSessionsCount(
                        rawMessage = rawMsg,
                        hostState = _uiState.value.hosts.firstOrNull { it.host.id == targetHostId },
                        harness = normalizedHarness,
                    )
                    _uiState.update { cur ->
                        cur.copy(
                            harnessUpgradeError = null,
                            harnessUpgradeBusyPrompt = HarnessUpgradeBusyPrompt(
                                hostId = targetHostId,
                                harness = normalizedHarness,
                                activeSessions = activeCount,
                            ),
                        )
                    }
                } else {
                    val msg = SkeinErrorLocalizer.fromThrowable(err)
                        .resolve(resolveEffectiveLocaleTag(_uiState.value.language.tag))
                    _uiState.update { it.copy(harnessUpgradeError = msg) }
                }
            }
        }
    }

    fun cancelHarnessUpgrade(hostId: String = "", harness: String = "") {
        val client = activeClient ?: return
        val state = _uiState.value
        val requestedHostId = hostId.trim().ifEmpty { state.selectedHarnessesHostId }
        val resolvedHost = state.resolveHostState(requestedHostId)
        val targetHostId = resolvedHost?.host?.id ?: requestedHostId
        if (targetHostId.isBlank()) return
        val normalizedHarness = harness.trim().lowercase()
        vmScope.launch {
            client.cancelHarnessUpgrade(targetHostId, normalizedHarness).onSuccess { res ->
                if (activeClient !== client) return@onSuccess
                applyHarnessUpgradeResult(targetHostId, res)
            }.onFailure { err ->
                if (activeClient !== client) return@onFailure
                val msg = SkeinErrorLocalizer.fromThrowable(err)
                    .resolve(resolveEffectiveLocaleTag(_uiState.value.language.tag))
                _uiState.update { it.copy(harnessUpgradeError = msg) }
            }
        }
    }

    private fun applyHarnessUpgradeResult(targetHostId: String, result: HarnessUpgradeResult) {
        val effectiveHostId = result.hostId.trim().ifEmpty { targetHostId }
        _uiState.update { cur ->
            val nextHosts = cur.hosts.map { hs ->
                if (hs.host.id == effectiveHostId) {
                    hs.copy(
                        harnessUpgrades = mergeHarnessUpgradeStates(
                            existing = hs.harnessUpgrades,
                            incoming = result.states,
                        ),
                    )
                } else {
                    hs
                }
            }
            cur.copy(
                hosts = nextHosts,
                harnessUpgradeError = null,
            )
        }
    }

    private fun mergeHarnessUpgradeStates(
        existing: List<HarnessUpgradeState>,
        incoming: List<HarnessUpgradeState>,
    ): List<HarnessUpgradeState> {
        if (incoming.isEmpty()) return existing
        val merged = LinkedHashMap<String, HarnessUpgradeState>()
        existing.forEach { st ->
            val key = st.kind.trim().lowercase()
            if (key.isNotEmpty()) merged[key] = st
        }
        incoming.forEach { st ->
            val key = st.kind.trim().lowercase()
            if (key.isNotEmpty()) merged[key] = st
        }
        return merged.values.toList()
    }

    private fun extractBusyActiveSessionsCount(
        rawMessage: String,
        hostState: HostState?,
        harness: String,
    ): Int {
        val fromMsg = Regex("""(\d+)\s+active\s+session""", RegexOption.IGNORE_CASE)
            .find(rawMessage)
            ?.groupValues
            ?.getOrNull(1)
            ?.toIntOrNull()
        if (fromMsg != null && fromMsg > 0) return fromMsg
        val states = hostState?.harnessUpgrades.orEmpty()
        if (harness.isNotEmpty()) {
            val fromState = states.firstOrNull { it.kind.equals(harness, ignoreCase = true) }?.activeSessions ?: 0
            if (fromState > 0) return fromState
        } else {
            val sum = states.sumOf { it.activeSessions.coerceAtLeast(0) }
            if (sum > 0) return sum
        }
        return 1
    }

    fun refreshHarnessModels(hostId: String, harness: String = "", force: Boolean = true) {
        val client = activeClient ?: return
        val state = _uiState.value
        val resolvedHost = state.resolveHostState(hostId)
        val targetHostId = resolvedHost?.host?.id ?: hostId.trim()
        val normalizedHarness = harness.trim().lowercase()
        if (targetHostId.isBlank() || (resolvedHost != null && !resolvedHost.isLive && !resolvedHost.host.connected)) {
            if (force) {
                val errMsg = SkeinErrorLocalizer.fromErrorCode(ProtocolConstants.ERR_RELAY_UNREACHABLE)
                updateStateWithToast(title = errMsg, tone = SkeinToastTone.DANGER) {
                    it.copy(modelRefreshError = errMsg)
                }
            }
            return
        }
        val refreshKey = "$targetHostId:$normalizedHarness"
        if (refreshKey in state.refreshingModelKeys || "$targetHostId:" in state.refreshingModelKeys) {
            return
        }
        _uiState.update { cur ->
            cur.copy(
                refreshingModelKeys = cur.refreshingModelKeys + refreshKey,
                modelRefreshError = if (force) null else cur.modelRefreshError,
            )
        }
        vmScope.launch {
            try {
                client.refreshHarnessModels(targetHostId, normalizedHarness, force).onSuccess { refreshedList ->
                    _uiState.update { cur ->
                        val updatedHosts = if (refreshedList.isEmpty()) {
                            cur.hosts
                        } else {
                            cur.hosts.map { hs ->
                                if (hs.host.id != targetHostId) {
                                    hs
                                } else {
                                    val merged = if (normalizedHarness.isEmpty()) {
                                        refreshedList
                                    } else {
                                        val byKind = hs.harnesses.associateBy { it.kind.lowercase() }.toMutableMap()
                                        refreshedList.forEach { hi -> byKind[hi.kind.lowercase()] = hi }
                                        byKind.values.toList()
                                    }
                                    hs.copy(harnesses = merged)
                                }
                            }
                        }
                        cur.copy(
                            hosts = updatedHosts,
                            modelRefreshError = null,
                        )
                    }
                }.onFailure { err ->
                    if (force) {
                        val localized = SkeinErrorLocalizer.fromThrowable(err)
                        updateStateWithToast(title = localized, tone = SkeinToastTone.DANGER) {
                            it.copy(modelRefreshError = localized)
                        }
                    }
                }
            } finally {
                _uiState.update { cur ->
                    cur.copy(refreshingModelKeys = cur.refreshingModelKeys - refreshKey)
                }
            }
        }
    }

    fun refreshSessions(hostId: String, projectId: String = "", includeArchived: Boolean = false) {
        val client = activeClient ?: return
        val seq = bumpRefreshSessionsSeq()
        vmScope.launch {
            client.listSessions(hostId, projectId, includeArchived).onSuccess { list ->
                if (!isRefreshSessionsCurrent(client, seq)) return@onSuccess
                if (list.isEmpty()) return@onSuccess
                _uiState.update { cur ->
                    val merged = cur.sessions.associateBy { it.id }.toMutableMap()
                    list.forEach { incoming ->
                        val existing = merged[incoming.id]
                        merged[incoming.id] = if (existing == null) {
                            incoming
                        } else {
                            existing.copy(
                                title = incoming.title.ifBlank { existing.title },
                                harness = incoming.harness.ifBlank { existing.harness },
                                model = incoming.model.ifBlank { existing.model },
                                reasoningEffort = incoming.reasoningEffort.ifBlank { existing.reasoningEffort },
                                accessMode = incoming.accessMode.ifBlank { existing.accessMode },
                                worktreeId = incoming.worktreeId.ifBlank { existing.worktreeId },
                                projectId = incoming.projectId.ifBlank { existing.projectId },
                                hostId = incoming.hostId.ifBlank { existing.hostId },
                                parentSessionId = incoming.parentSessionId.ifBlank { existing.parentSessionId },
                            )
                        }
                    }
                    val ordered = merged.values.sortedWith(
                        compareByDescending<Session> { it.unreadApprovals > 0 }
                            .thenByDescending { it.status == ProtocolConstants.SESSION_RUNNING }
                            .thenByDescending { it.updatedAt },
                    )
                    val updatedState = cur.copy(sessions = ordered)
                    updatedState.copy(
                        groupedSessions = SidebarGroupingFallback.groupSessions(
                            snap = updatedState.toGroupingSnapshot(),
                            mode = updatedState.groupMode,
                            sortOrder = updatedState.sortOrder,
                            query = "",
                        ),
                    )
                }
            }
        }
    }

    // --- Composer 4 Verbs (Send / Queue / Steer / Interrupt / Stop) & Plan / Annotations / Memories ---

    fun submitComposerMessage(
        sessionId: String,
        text: String,
        attachments: List<ContextAttachment> = emptyList(),
    ) {
        submitComposerMessageWithDelivery(
            sessionId = sessionId,
            text = text,
            attachments = attachments,
            delivery = ProtocolConstants.DELIVERY_AUTO,
        )
    }

    fun interruptAndSendMessage(
        sessionId: String,
        text: String,
        attachments: List<ContextAttachment> = emptyList(),
    ) {
        submitComposerMessageWithDelivery(
            sessionId = sessionId,
            text = text,
            attachments = attachments,
            delivery = ProtocolConstants.DELIVERY_INTERRUPT,
        )
    }

    private fun submitComposerMessageWithDelivery(
        sessionId: String,
        text: String,
        attachments: List<ContextAttachment> = emptyList(),
        delivery: String = ProtocolConstants.DELIVERY_AUTO,
    ) {
        val trimmed = text.trim()
        if (trimmed.isEmpty() && attachments.isEmpty()) return
        val state = _uiState.value
        val session = state.findSession(sessionId) ?: return
        val client = activeClient ?: return
        val hostId = session.hostId.ifBlank { state.hosts.firstOrNull()?.host?.id.orEmpty() }
        if (hostId.isBlank()) return
        discardSessionDraft(sessionId)
        clearSessionTimelineError(sessionId)
        if (attachments.any { isImageContextAttachment(it) && it.content.isNotBlank() }) {
            vmScope.launch(Dispatchers.Default) {
                preCacheOptimisticImageAttachments(
                    hostId = hostId,
                    projectId = session.projectId,
                    worktreeId = session.worktreeId,
                    attachments = attachments,
                )
            }
        }
        val wasArchived = isSessionArchivedInState(state, session)
        if (wasArchived) {
            beginPendingReactivation(sessionId)
        }

        vmScope.launch {
            var settled = false
            try {
                client.sendMessage(
                    hostId = hostId,
                    sessionId = sessionId,
                    prompt = trimmed,
                    attachments = attachments,
                    delivery = delivery,
                ).onSuccess {
                    settled = true
                    if (wasArchived && activeClient === client) {
                        completePendingReactivationSuccess(
                            client = client,
                            session = session,
                            hostId = hostId,
                        )
                    }
                }.onFailure { err ->
                    settled = true
                    if (wasArchived && activeClient === client) {
                        completePendingReactivationFailure(sessionId)
                    }
                    showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
                }
            } finally {
                if (wasArchived && !settled && activeClient === client) {
                    completePendingReactivationFailure(sessionId)
                }
            }
        }
    }

    fun queueTurn(
        sessionId: String,
        text: String,
        attachments: List<ContextAttachment> = emptyList(),
    ) {
        val trimmed = text.trim()
        if (trimmed.isEmpty() && attachments.isEmpty()) return
        val state = _uiState.value
        val session = state.findSession(sessionId) ?: return
        val client = activeClient ?: return
        val hostId = session.hostId.ifBlank { state.hosts.firstOrNull()?.host?.id.orEmpty() }
        if (hostId.isBlank()) return
        discardSessionDraft(sessionId)
        clearSessionTimelineError(sessionId)
        if (attachments.any { isImageContextAttachment(it) && it.content.isNotBlank() }) {
            vmScope.launch(Dispatchers.Default) {
                preCacheOptimisticImageAttachments(
                    hostId = hostId,
                    projectId = session.projectId,
                    worktreeId = session.worktreeId,
                    attachments = attachments,
                )
            }
        }
        val wasArchived = isSessionArchivedInState(state, session)
        if (wasArchived) {
            beginPendingReactivation(sessionId)
        }
        vmScope.launch {
            var settled = false
            try {
                client.sendMessage(
                    hostId = hostId,
                    sessionId = sessionId,
                    prompt = trimmed,
                    attachments = attachments,
                    delivery = ProtocolConstants.DELIVERY_QUEUE,
                ).onSuccess {
                    settled = true
                    if (wasArchived && activeClient === client) {
                        completePendingReactivationSuccess(
                            client = client,
                            session = session,
                            hostId = hostId,
                        )
                    }
                }.onFailure { err ->
                    settled = true
                    if (wasArchived && activeClient === client) {
                        completePendingReactivationFailure(sessionId)
                    }
                    showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
                }
            } finally {
                if (wasArchived && !settled && activeClient === client) {
                    completePendingReactivationFailure(sessionId)
                }
            }
        }
    }

    fun dequeueTurn(sessionId: String, queueId: String) {
        val trimmedQueueId = queueId.trim()
        if (trimmedQueueId.isEmpty()) return
        val state = _uiState.value
        val session = state.findSession(sessionId) ?: return
        val client = activeClient ?: return
        val hostId = session.hostId.ifBlank { state.hosts.firstOrNull()?.host?.id.orEmpty() }
        if (hostId.isBlank()) return
        vmScope.launch {
            client.dequeueTurn(hostId, sessionId, trimmedQueueId).onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    fun promoteQueuedTurn(sessionId: String, queueId: String) {
        val state = _uiState.value
        val session = state.findSession(sessionId) ?: return
        val client = activeClient ?: return
        val hostId = session.hostId.ifBlank { state.hosts.firstOrNull()?.host?.id.orEmpty() }
        if (hostId.isBlank()) return
        val isActive = session.status == ProtocolConstants.SESSION_RUNNING ||
            session.status == ProtocolConstants.SESSION_WAITING_APPROVAL
        val interrupt = isActive && !session.capabilities.canSteer
        val wasArchived = isSessionArchivedInState(state, session)
        if (wasArchived) {
            beginPendingReactivation(sessionId)
        }
        vmScope.launch {
            var settled = false
            try {
                client.promoteQueuedTurn(
                    hostId = hostId,
                    sessionId = sessionId,
                    queueId = queueId,
                    interrupt = interrupt,
                ).onSuccess {
                    settled = true
                    if (wasArchived && activeClient === client) {
                        completePendingReactivationSuccess(
                            client = client,
                            session = session,
                            hostId = hostId,
                        )
                    }
                }.onFailure { err ->
                    settled = true
                    if (wasArchived && activeClient === client) {
                        completePendingReactivationFailure(sessionId)
                    }
                    showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
                }
            } finally {
                if (wasArchived && !settled && activeClient === client) {
                    completePendingReactivationFailure(sessionId)
                }
            }
        }
    }

    fun addInlineAnnotation(
        sessionId: String,
        filePath: String,
        side: String,
        line: Int,
        hunkIndex: Int,
        comment: String,
    ) {
        if (!_uiState.value.isGitSession(sessionId)) return
        val trimmed = comment.trim()
        if (trimmed.isEmpty()) return
        val ann = InlineAnnotation(
            id = "ann-${randomUuidString().take(8)}",
            filePath = filePath,
            side = side.ifBlank { "new" },
            line = line,
            hunkIndex = hunkIndex,
            comment = trimmed,
            createdAt = currentIsoTimestamp(),
        )
        _uiState.update { cur ->
            val next = cur.pendingAnnotationsBySession[sessionId].orEmpty() + ann
            cur.copy(pendingAnnotationsBySession = cur.pendingAnnotationsBySession + (sessionId to next))
        }
    }

    fun removeInlineAnnotation(sessionId: String, annotationId: String) {
        _uiState.update { cur ->
            val next = cur.pendingAnnotationsBySession[sessionId].orEmpty()
                .filterNot { it.id == annotationId }
            val map = if (next.isEmpty()) {
                cur.pendingAnnotationsBySession - sessionId
            } else {
                cur.pendingAnnotationsBySession + (sessionId to next)
            }
            cur.copy(pendingAnnotationsBySession = map)
        }
    }

    fun sendAllAnnotations(sessionId: String, prompt: String = "") {
        val state = _uiState.value
        if (!state.isGitSession(sessionId)) return
        val session = state.findSession(sessionId) ?: return
        val annotations = state.pendingAnnotationsBySession[sessionId].orEmpty()
        if (annotations.isEmpty()) return
        val client = activeClient ?: return
        val hostId = session.hostId.ifBlank { state.hosts.firstOrNull()?.host?.id.orEmpty() }
        val paramsJson = buildJsonObject {
            put("session_id", JsonPrimitive(sessionId))
            if (prompt.isNotBlank()) put("prompt", JsonPrimitive(prompt.trim()))
            put("annotations", ProtocolJson.encodeToJsonElement(annotations))
        }.toString()
        val wasArchived = isSessionArchivedInState(state, session)
        if (wasArchived) {
            beginPendingReactivation(sessionId)
        }
        vmScope.launch {
            var settled = false
            try {
                client.submitAnnotationsJSON(hostId, paramsJson).onSuccess {
                    settled = true
                    if (activeClient !== client) return@onSuccess
                    _uiState.update { cur ->
                        cur.copy(pendingAnnotationsBySession = cur.pendingAnnotationsBySession - sessionId)
                    }
                    if (wasArchived) {
                        completePendingReactivationSuccess(
                            client = client,
                            session = session,
                            hostId = hostId,
                        )
                    }
                }.onFailure { err ->
                    settled = true
                    if (wasArchived && activeClient === client) {
                        completePendingReactivationFailure(sessionId)
                    }
                    showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
                }
            } finally {
                if (wasArchived && !settled && activeClient === client) {
                    completePendingReactivationFailure(sessionId)
                }
            }
        }
    }

    fun updatePlan(
        sessionId: String,
        steps: List<PlanStep>,
        sendToAgent: Boolean = true,
        note: String = "",
    ) {
        val state = _uiState.value
        val session = state.findSession(sessionId) ?: return
        val client = activeClient ?: return
        val hostId = session.hostId.ifBlank { state.hosts.firstOrNull()?.host?.id.orEmpty() }
        val shouldReactivate = sendToAgent && isSessionArchivedInState(state, session)
        if (shouldReactivate) {
            beginPendingReactivation(sessionId)
        }
        vmScope.launch {
            var settled = false
            try {
                client.updatePlan(hostId, sessionId, steps, sendToAgent, note).onSuccess {
                    settled = true
                    if (activeClient !== client) return@onSuccess
                    if (shouldReactivate) {
                        completePendingReactivationSuccess(
                            client = client,
                            session = session,
                            hostId = hostId,
                        )
                    }
                    if (sendToAgent) {
                        showToast(
                            title = UiMessageSpec.StringKeySpec(SkeinStr.plan_revised_toast),
                            tone = SkeinToastTone.SUCCESS,
                        )
                    }
                }.onFailure { err ->
                    settled = true
                    if (shouldReactivate && activeClient === client) {
                        completePendingReactivationFailure(sessionId)
                    }
                    showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
                }
            } finally {
                if (shouldReactivate && !settled && activeClient === client) {
                    completePendingReactivationFailure(sessionId)
                }
            }
        }
    }

    fun refreshMemories(hostId: String, projectId: String, sessionId: String = "", scope: String = "") {
        val client = activeClient ?: return
        vmScope.launch {
            client.listMemories(hostId, projectId, sessionId, scope).onSuccess { list ->
                _uiState.update { cur ->
                    cur.copy(
                        memoriesByProject = putBoundedMapEntry(cur.memoriesByProject, projectId, list, MAX_CACHED_WORKSPACE_MAPS),
                    )
                }
            }.onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    fun upsertMemory(
        hostId: String,
        projectId: String,
        sessionId: String = "",
        scope: String = "project",
        key: String,
        content: String,
        tags: List<String> = emptyList(),
    ) {
        val trimmedKey = key.trim()
        val trimmedContent = content.trim()
        if (trimmedKey.isEmpty() || trimmedContent.isEmpty()) return
        val client = activeClient ?: return
        val paramsJson = buildJsonObject {
            put("project_id", JsonPrimitive(projectId))
            if (sessionId.isNotBlank()) put("session_id", JsonPrimitive(sessionId))
            put("scope", JsonPrimitive(scope.ifBlank { "project" }))
            put("key", JsonPrimitive(trimmedKey))
            put("content", JsonPrimitive(trimmedContent))
            if (tags.isNotEmpty()) {
                put("tags", buildJsonArray { tags.forEach { add(JsonPrimitive(it)) } })
            }
        }.toString()
        vmScope.launch {
            client.upsertMemoryJSON(hostId, paramsJson).onSuccess {
                refreshMemories(hostId, projectId)
            }.onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    fun loadProjectMemories(hostId: String, projectId: String) {
        refreshMemories(hostId, projectId, sessionId = "", scope = "")
    }

    fun upsertProjectMemory(
        hostId: String,
        projectId: String,
        scope: String,
        key: String,
        content: String,
    ) {
        upsertMemory(
            hostId = hostId,
            projectId = projectId,
            sessionId = "",
            scope = scope,
            key = key,
            content = content,
            tags = emptyList(),
        )
    }

    fun deleteProjectMemory(hostId: String, projectId: String, scope: String, key: String) {
        val trimmedKey = key.trim()
        if (trimmedKey.isEmpty()) return
        val client = activeClient ?: return
        val resolvedHostId = _uiState.value.resolveHostId(hostId)
        vmScope.launch {
            client.deleteMemory(
                hostId = resolvedHostId,
                projectId = projectId,
                scope = scope.ifBlank { "project" },
                key = trimmedKey,
            ).onSuccess {
                showToast(
                    title = UiMessageSpec.StringKeySpec(SkeinStr.memories_deleted_toast, listOf(trimmedKey)),
                    tone = SkeinToastTone.SUCCESS,
                )
                refreshMemories(resolvedHostId, projectId)
            }.onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    // --- Peer Collaboration ---

    fun refreshPeers(hostId: String, projectId: String) {
        val client = activeClient ?: return
        val key = "$hostId\u0000$projectId"
        val seq = bumpKeyedSeq(refreshPeersSeqByKey, key)
        vmScope.launch {
            client.listPeers(hostId, projectId).onSuccess { res ->
                if (!isKeyedSeqCurrent(refreshPeersSeqByKey, key, seq, client)) return@onSuccess
                _uiState.update { cur ->
                    val nextPresences = cur.peerPresences.toMutableMap()
                    res.peers.forEach { p -> nextPresences[p.sessionId] = p }
                    val policyKey = projectId.ifBlank { hostId }
                    cur.copy(
                        peerPresences = nextPresences,
                        peerOverlaps = if (projectId.isNotBlank()) {
                            cur.peerOverlaps + (projectId to res.overlaps)
                        } else {
                            cur.peerOverlaps
                        },
                        peerPolicies = cur.peerPolicies + (policyKey to res.policy),
                    )
                }
            }
        }
    }

    fun refreshHostPeers(hostId: String) {
        val client = activeClient ?: return
        vmScope.launch {
            client.refreshHostPeers(hostId)
        }
    }

    fun refreshPeerMessages(
        hostId: String,
        projectId: String = "",
        sessionId: String = "",
        limit: Int = 50,
    ) {
        val client = activeClient ?: return
        vmScope.launch {
            client.listPeerMessages(hostId, projectId, sessionId, limit).onSuccess { res ->
                if (sessionId.isNotBlank()) {
                    _uiState.update { cur ->
                        val tl = cur.timelines[sessionId] ?: SessionTimeline(sessionId = sessionId)
                        val merged = LocalPresenterRules.mergePeerMessages(tl.peerMessages, res.messages)
                        cur.copy(timelines = cur.timelines + (sessionId to tl.copy(peerMessages = merged)))
                    }
                }
            }
        }
    }

    fun updatePeerPolicy(hostId: String, projectId: String, policy: PeerPolicy) {
        val client = activeClient ?: return
        val policyKey = projectId.trim().ifEmpty { hostId }
        val seqKey = "$hostId:$projectId"
        val previous = _uiState.value.peerPolicies[policyKey]
        val seq = mapLock.withLock {
            val next = (peerPolicySeq[seqKey] ?: 0L) + 1L
            peerPolicySeq[seqKey] = next
            optimisticPeerPolicyKeys.add(policyKey)
            next
        }

        _uiState.update { cur ->
            cur.copy(peerPolicies = cur.peerPolicies + (policyKey to policy))
        }

        vmScope.launch {
            val res = client.setPeerPolicy(hostId, projectId, policy)
            val isLatest = mapLock.withLock {
                val match = peerPolicySeq[seqKey] == seq
                if (match) {
                    optimisticPeerPolicyKeys.remove(policyKey)
                }
                match
            }
            res.onFailure { err ->
                if (isLatest) {
                    updateStateWithToast(
                        title = SkeinErrorLocalizer.fromThrowable(err),
                        tone = SkeinToastTone.DANGER,
                    ) { cur ->
                        val rolledBack = if (previous != null) {
                            cur.peerPolicies + (policyKey to previous)
                        } else {
                            cur.peerPolicies - policyKey
                        }
                        cur.copy(peerPolicies = rolledBack)
                    }
                }
            }
        }
    }

    // --- Pure Protocol & Layer 1 Presenter Rule Delegates ---

    fun classifyApprovalBoundary(req: ApprovalRequest, workspaceRoot: String): String =
        activeClient?.classifyApprovalBoundary(req, workspaceRoot)
            ?: req.boundary.ifBlank { ProtocolConstants.BOUNDARY_COMMAND }

    fun orderDiffFiles(
        files: List<DiffFileStat>,
        mode: DiffOrderMode = _uiState.value.diffOrder,
    ): List<OrderedDiffFile> =
        activeClient?.orderDiffFiles(files, mode.id) ?: LocalProtocolRules.orderDiffFiles(files, mode.id)

    fun orderDiffFilesForWorkspace(
        files: List<DiffFileStat>,
        mode: DiffOrderMode = _uiState.value.diffOrder,
        workspaceKind: String = ProtocolConstants.WORKSPACE_KIND_GIT,
    ): List<OrderedDiffFile> =
        activeClient?.orderDiffFilesForWorkspace(files, mode.id, workspaceKind)
            ?: LocalProtocolRules.orderDiffFilesForWorkspace(files, mode.id, workspaceKind)

    fun formatTableTSV(table: MarkdownTableDto): String =
        activeClient?.formatMarkdownTableTSV(table) ?: LocalProtocolRules.formatMarkdownTableTSV(table)

    fun formatTableCSV(table: MarkdownTableDto, withBOM: Boolean = true): String =
        activeClient?.formatMarkdownTableCSV(table, withBOM) ?: LocalProtocolRules.formatMarkdownTableCSV(table, withBOM)

    fun stripMarkdownToPlainText(markdown: String): String =
        activeClient?.stripMarkdownToPlainText(markdown) ?: LocalProtocolRules.stripMarkdownToPlainText(markdown)

    fun extractMarkdownOutline(markdown: String): List<OutlineHeadingDto> =
        activeClient?.extractMarkdownOutline(markdown) ?: LocalProtocolRules.extractMarkdownOutline(markdown)

    fun parseUnifiedPatch(patch: String): List<ParsedDiffFile> =
        activeClient?.parseUnifiedPatch(patch) ?: emptyList()

    fun buildInterleavedTimeline(sessionId: String): List<TimelineRenderItemDto> =
        LocalPresenterRules.ensureUniqueTimelineRenderKeys(
            activeClient?.buildInterleavedTimeline(sessionId) ?: emptyList(),
        )

    fun buildAttentionBuckets(): AttentionBucketsDto =
        activeClient?.buildAttentionBuckets() ?: AttentionBucketsDto()

    fun validateLinearMerge(
        strategy: String,
        commitMessage: String,
        projectName: String = "",
        sessionTitle: String = "",
    ): MergeValidationResultDto =
        activeClient?.validateLinearMerge(strategy, commitMessage, projectName, sessionTitle)
            ?: LocalPresenterRules.validateLinearMerge(strategy, commitMessage, projectName, sessionTitle)

    fun rankWorktreeFiles(
        files: List<String>,
        modified: List<String>,
        query: String,
        limit: Int = LocalPresenterRules.DEFAULT_RANKED_FILES_LIMIT,
    ): List<RankedFileCandidateDto> =
        activeClient?.rankWorktreeFiles(files, modified, query, limit)
            ?: LocalPresenterRules.rankWorktreeFiles(files, modified, query, limit)

    fun windowPlanSteps(
        steps: List<PlanStep>,
        maxUnwindowed: Int = LocalPresenterRules.DEFAULT_PLAN_MAX_UNWINDOWED,
        windowSize: Int = LocalPresenterRules.DEFAULT_PLAN_WINDOW_SIZE,
    ): List<PlanStep> =
        activeClient?.windowPlanSteps(steps, maxUnwindowed, windowSize)
            ?: LocalPresenterRules.windowPlanSteps(steps, maxUnwindowed, windowSize)

    fun computeLiveActivityState(): LiveActivitySnapshotDto =
        activeClient?.computeLiveActivityState() ?: _uiState.value.liveActivitySnapshot

    // --- Remote PTY Escape Hatch ---

    fun openPty(
        hostId: String,
        worktreeId: String = "",
        cwd: String = "",
        cols: Int = 80,
        rows: Int = 24,
    ) {
        val client = activeClient ?: return
        val previousPty = _uiState.value.activePty
        val gen = mapLock.withLock {
            ptyOpenJob?.cancel()
            ptyOpenGen += 1L
            ptyOpenGen
        }
        val job = vmScope.launch {
            withContext(NonCancellable) {
                if (previousPty != null && !previousPty.closed) {
                    runCatching { client.closePty(previousPty.ptyId) }
                    stopPtyWriteQueueIfMatches(previousPty.ptyId)
                }
                if (!isPtyOpenStale(gen, client)) {
                    client.openPty(hostId, worktreeId, cwd, cols, rows).onSuccess { ptyId ->
                        val publish = mapLock.withLock {
                            ptyOpenGen == gen && activeClient === client
                        }
                        if (!publish) {
                            runCatching { client.closePty(ptyId) }
                        } else {
                            _uiState.update {
                                it.copy(
                                    activePty = ActivePtyState(
                                        ptyId = ptyId,
                                        hostId = hostId,
                                        worktreeId = worktreeId,
                                        cwd = cwd,
                                    ),
                                )
                            }
                            startPtyWriteQueue(client, ptyId)
                        }
                    }.onFailure { err ->
                        if (!isPtyOpenStale(gen, client)) {
                            showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
                        }
                    }
                }
            }
        }
        mapLock.withLock {
            if (ptyOpenGen == gen) {
                ptyOpenJob = job
            }
        }
    }

    fun writePtyInput(text: String) {
        writePtyBytes(text.encodeToByteArray())
    }

    fun writePtyBytes(bytes: ByteArray) {
        if (bytes.isEmpty()) return
        val pty = _uiState.value.activePty ?: return
        if (pty.closed) return
        val channel = mapLock.withLock {
            if (ptyWritePtyId == pty.ptyId) ptyWriteChannel else null
        }
        if (channel == null) return
        val result = channel.trySend(bytes)
        if (result.isFailure) {
            val stillCurrent = _uiState.value.activePty?.ptyId == pty.ptyId
            if (stillCurrent) {
                showToast(
                    title = UiMessageSpec.StringKeySpec(SkeinStr.err_session_busy),
                    tone = SkeinToastTone.DANGER,
                )
            }
        }
    }

    fun resizePty(cols: Int, rows: Int) {
        val pty = _uiState.value.activePty ?: return
        if (pty.closed) return
        val client = activeClient ?: return
        val ptyId = pty.ptyId
        mapLock.withLock { ptyResizeJob?.cancel() }
        val job = vmScope.launch {
            if (activeClient !== client) return@launch
            val current = _uiState.value.activePty
            if (current == null || current.closed || current.ptyId != ptyId) return@launch
            client.resizePty(ptyId, cols, rows)
        }
        mapLock.withLock { ptyResizeJob = job }
    }

    fun clearPtyOutput() {
        // Terminal bytes live on ptyOutputEvents; nothing in SkeinUiState to clear.
    }

    fun closePty() {
        val pty = _uiState.value.activePty
        val client = activeClient
        mapLock.withLock {
            ptyOpenJob?.cancel()
            ptyOpenJob = null
            ptyOpenGen += 1L
            ptyResizeJob?.cancel()
            ptyResizeJob = null
        }
        stopPtyWriteQueue()
        _uiState.update { it.copy(activePty = null) }
        if (pty != null && !pty.closed && client != null) {
            vmScope.launch {
                runCatching { client.closePty(pty.ptyId) }
            }
        }
    }

    fun sendOrSteerMessage(sessionId: String, text: String) {
        submitComposerMessage(sessionId, text)
    }

    fun cancelActiveTurn(sessionId: String) {
        val session = _uiState.value.findSession(sessionId) ?: return
        if (!session.capabilities.supportsCancel) {
            showToast(
                title = SkeinErrorLocalizer.fromErrorCode(ProtocolConstants.ERR_CAPABILITY_UNSUPPORTED),
                tone = SkeinToastTone.DANGER,
            )
            return
        }
        val activeTurnId = _uiState.value.timelines[sessionId]
            ?.messages
            ?.lastOrNull { it.turnId.isNotBlank() }
            ?.turnId
            .orEmpty()
        val client = activeClient ?: return
        clearSessionTimelineError(sessionId)
        vmScope.launch {
            client.cancelTurn(session.hostId, sessionId, activeTurnId).onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    fun retryOptimisticMessage(clientMsgId: String) {
        val client = activeClient ?: return
        val matchedSid = _uiState.value.timelines.entries
            .firstOrNull { (_, tl) -> tl.optimistic.any { it.clientMsgId == clientMsgId } }
            ?.key
        if (!matchedSid.isNullOrBlank()) {
            clearSessionTimelineError(matchedSid)
        }
        vmScope.launch {
            client.retryOptimistic(clientMsgId).onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    fun dismissOptimisticMessage(clientMsgId: String) {
        val client = activeClient ?: return
        vmScope.launch {
            client.dismissOptimistic(clientMsgId)
        }
    }

    fun respondToApproval(approval: ApprovalRequest, decision: String) {
        val state = _uiState.value
        if (state.isHostSyncingForSession(approval.sessionId)) {
            return
        }
        val sessionHostId = state.findSession(approval.sessionId)?.hostId
            ?: state.hosts.firstOrNull()?.host?.id
            ?: ""
        val client = activeClient ?: return
        vmScope.launch {
            client.respondApproval(
                hostId = sessionHostId,
                sessionId = approval.sessionId,
                approvalId = approval.approvalId,
                decision = decision,
            ).onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    fun respondToQuestion(
        approval: ApprovalRequest,
        answers: List<QuestionAnswer>,
        cancelled: Boolean = false,
    ) {
        val state = _uiState.value
        if (state.isHostSyncingForSession(approval.sessionId)) {
            return
        }
        val sessionHostId = state.findSession(approval.sessionId)?.hostId
            ?: state.hosts.firstOrNull()?.host?.id
            ?: ""
        val client = activeClient ?: return
        vmScope.launch {
            client.respondQuestion(
                hostId = sessionHostId,
                sessionId = approval.sessionId,
                approvalId = approval.approvalId,
                answers = answers,
                cancelled = cancelled,
            ).onFailure { err ->
                showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
            }
        }
    }

    fun securityAlertRepinAndOpenPairing() {
        val alert = _uiState.value.securityAlert ?: return
        val client = activeClient
        vmScope.launch {
            client?.disconnectHost(alert.hostId)
        }
        updateArchivingActiveDraft { cur, archivedNewDrafts ->
            cur.copy(
                securityAlert = null,
                newSessionDrafts = archivedNewDrafts,
                draftSession = null,
                detailRoute = DetailRoute.QrPairing,
                usageQuotasDrawerOpen = false,
            )
        }
        syncNotificationForegroundPolicy()
        syncUsageAutoRefreshTicker()
    }

    fun securityAlertDisconnectAndClose() {
        val alert = _uiState.value.securityAlert ?: return
        val client = activeClient
        vmScope.launch {
            client?.disconnectHost(alert.hostId)
        }
        _uiState.update { it.copy(securityAlert = null) }
    }

    fun triggerDemoSecurityAlert() {
        (activeClient as? DemoPreviewBridgeClient)?.triggerSecurityAlertDemo()
    }

    fun toggleDemoSyncLockout(syncing: Boolean) {
        (activeClient as? DemoPreviewBridgeClient)?.setSyncLockoutDemo(syncing)
    }

    fun onCleared() = close()

    private fun bumpSessionFlagSeq(sessionId: String, field: String): Long = mapLock.withLock {
        val key = "$sessionId:$field"
        val next = (sessionFlagMutationSeq[key] ?: 0L) + 1L
        sessionFlagMutationSeq[key] = next
        next
    }

    private fun isSessionFlagCurrent(sessionId: String, field: String, seq: Long): Boolean = mapLock.withLock {
        sessionFlagMutationSeq["$sessionId:$field"] == seq
    }

    private fun bumpRefreshSessionsSeq(): Long = mapLock.withLock {
        refreshSessionsSeq += 1L
        refreshSessionsSeq
    }

    private fun isRefreshSessionsCurrent(client: SkeinMobileClient, seq: Long): Boolean =
        activeClient === client && mapLock.withLock { refreshSessionsSeq == seq }

    private fun bumpRefreshListSeq(): Long = mapLock.withLock {
        refreshListSeq += 1L
        refreshListSeq
    }

    private fun isRefreshListCurrent(client: SkeinMobileClient, seq: Long): Boolean =
        activeClient === client && mapLock.withLock { refreshListSeq == seq }

    private fun bumpKeyedSeq(seqs: HashMap<String, Long>, key: String): Long = mapLock.withLock {
        val next = (seqs[key] ?: 0L) + 1L
        seqs[key] = next
        next
    }

    private fun isKeyedSeqCurrent(
        seqs: HashMap<String, Long>,
        key: String,
        seq: Long,
        client: SkeinMobileClient,
    ): Boolean = activeClient === client && mapLock.withLock { seqs[key] == seq }

    private fun withFailedDraftRestored(
        cur: SkeinUiState,
        draftKey: String,
        restoredDraft: DraftSessionState,
    ): Map<String, DraftSessionState> {
        val current = cur.newSessionDrafts[draftKey]
        if (current != null && !sameComposerContent(current, restoredDraft)) {
            return cur.newSessionDrafts
        }
        if (current != null) return cur.newSessionDrafts
        return cur.newSessionDrafts + (draftKey to restoredDraft)
    }

    private fun restoreFailedDraft(
        cur: SkeinUiState,
        draftKey: String,
        restoredDraft: DraftSessionState,
        stillOnThisDraft: Boolean,
    ): SkeinUiState {
        val restoredNewDrafts = withFailedDraftRestored(cur, draftKey, restoredDraft)
        val keptUserDraft = restoredNewDrafts[draftKey]?.let { !sameComposerContent(it, restoredDraft) } == true
        return cur.copy(
            draftSession = when {
                keptUserDraft -> cur.draftSession
                stillOnThisDraft -> restoredDraft
                else -> cur.draftSession
            },
            newSessionDrafts = restoredNewDrafts,
        )
    }

    private fun sameComposerContent(a: DraftSessionState, b: DraftSessionState): Boolean =
        a.prompt == b.prompt && a.attachments == b.attachments

    private fun capDiffPatch(diff: DiffUpdatedPayload): DiffUpdatedPayload {
        if (diff.patch.isEmpty()) return diff
        if (utf8ByteLength(diff.patch) <= MAX_RETAINED_DIFF_PATCH_BYTES) return diff
        return diff.copy(patch = "")
    }

    private fun unmarkMemoryTrimmed(sessionId: String) {
        val sid = sessionId.trim()
        if (sid.isEmpty()) return
        mapLock.withLock { memoryTrimmedSessionIds.remove(sid) }
    }

    private fun timelineHasHeavyContent(tl: SessionTimeline): Boolean =
        tl.messages.isNotEmpty() ||
            tl.thoughts.isNotEmpty() ||
            tl.workLog.isNotEmpty() ||
            tl.toolCalls.isNotEmpty() ||
            tl.turns.isNotEmpty() ||
            tl.activitySummary != null

    private fun trimNonVisibleTimelines(
        timelines: Map<String, SessionTimeline>,
        activeSid: String?,
    ): Map<String, SessionTimeline> {
        if (timelines.isEmpty()) return timelines
        var changed = false
        val next = LinkedHashMap<String, SessionTimeline>(timelines.size)
        for ((sid, tl) in timelines) {
            if (sid == activeSid || !timelineHasHeavyContent(tl)) {
                next[sid] = tl
                continue
            }
            changed = true
            if (tl.optimistic.isNotEmpty() || tl.queuedTurns.isNotEmpty()) {
                next[sid] = tl.copy(
                    messages = emptyList(),
                    thoughts = emptyList(),
                    workLog = emptyList(),
                    toolCalls = emptyList(),
                    activitySummary = null,
                    turns = emptyMap(),
                )
            }
        }
        return if (changed) next else timelines
    }

    private fun collectPeerAlerts(
        sid: String,
        tl: SessionTimeline,
        into: MutableMap<String, Pair<String, PeerMessage>>,
    ) {
        for (pm in tl.peerMessages) {
            if (pm.kind != ProtocolConstants.PEER_MSG_ALERT) continue
            val key = pm.id.ifBlank { "$sid:${pm.deliveredSeq}:${pm.createdAt}" }
            into[key] = sid to pm
        }
    }

    private fun isPtyOpenStale(gen: Long, client: SkeinMobileClient): Boolean = mapLock.withLock {
        ptyOpenGen != gen || activeClient !== client
    }

    private fun cancelPtyTransport() {
        mapLock.withLock {
            ptyOpenJob?.cancel()
            ptyOpenJob = null
            ptyOpenGen += 1L
            ptyResizeJob?.cancel()
            ptyResizeJob = null
        }
        stopPtyWriteQueue()
    }

    private fun stopPtyWriteQueue() {
        val stopped = mapLock.withLock {
            val currentJob = ptyWriteJob
            val currentChannel = ptyWriteChannel
            ptyWriteJob = null
            ptyWriteChannel = null
            ptyWritePtyId = null
            currentJob to currentChannel
        }
        stopped.first?.cancel()
        stopped.second?.close()
    }

    private fun stopPtyWriteQueueIfMatches(ptyId: String) {
        val stopped = mapLock.withLock {
            if (ptyWritePtyId != ptyId) {
                null
            } else {
                val currentJob = ptyWriteJob
                val currentChannel = ptyWriteChannel
                ptyWriteJob = null
                ptyWriteChannel = null
                ptyWritePtyId = null
                currentJob to currentChannel
            }
        } ?: return
        stopped.first?.cancel()
        stopped.second?.close()
    }

    private fun startPtyWriteQueue(client: SkeinMobileClient, ptyId: String) {
        stopPtyWriteQueue()
        val channel = Channel<ByteArray>(MAX_PTY_CHUNKS)
        val job = vmScope.launch(Dispatchers.Default) {
            for (bytes in channel) {
                if (activeClient !== client) continue
                client.writePty(ptyId, bytes).onFailure { err ->
                    val stillCurrent = mapLock.withLock {
                        ptyWritePtyId == ptyId && activeClient === client
                    }
                    if (stillCurrent) {
                        vmScope.launch(Dispatchers.Main.immediate) {
                            showToast(SkeinErrorLocalizer.fromThrowable(err), SkeinToastTone.DANGER)
                        }
                    }
                }
            }
        }
        val published = mapLock.withLock {
            if (activeClient !== client || _uiState.value.activePty?.ptyId != ptyId) {
                false
            } else {
                ptyWriteChannel = channel
                ptyWriteJob = job
                ptyWritePtyId = ptyId
                true
            }
        }
        if (!published) {
            job.cancel()
            channel.close()
        }
    }

    fun close() {
        if (mapLock.withLock { draftPersistDirty }) {
            flushComposerDraftsNow(_uiState.value)
        }
        draftPersistJob?.cancel()
        draftPersistJob = null
        flushAllHostSeqs(force = true)
        countdownJob?.cancel()
        inviteCountdownJob?.cancel()
        updateDownloadJob?.cancel()
        usageAutoRefreshJob?.cancel()
        usageAutoRefreshJob = null
        cancelPendingUnreadDwell()
        autoSummonPeekJob?.cancel()
        autoSummonPeekJob = null
        escalationJob?.cancel()
        escalationJob = null
        cancelAllHostConnectJobs()
        cancelAllToastJobs()
        pushTokenJob?.cancel()
        cancelPtyTransport()
        collectorJobs.forEach { it.cancel() }
        runCatching { liveActivityBridge.end() }
        runCatching { backgroundKeepAliveBridge.stop() }
        lastKeepAliveState = null
        runCatching { activeClient?.close() }
        vmJob.cancel()
    }

    private fun attachClient(demoMode: Boolean, restorePersisted: Boolean) {
        updateDownloadJob?.cancel()
        updateDownloadJob = null
        inviteCountdownJob?.cancel()
        inviteCountdownJob = null
        usageAutoRefreshJob?.cancel()
        usageAutoRefreshJob = null
        cancelPendingUnreadDwell()
        autoSummonPeekJob?.cancel()
        autoSummonPeekJob = null
        escalationJob?.cancel()
        escalationJob = null
        approvalFirstSeenMsById.clear()
        escalationTierByApprovalId.clear()
        attentionPingHistoryBySession.clear()
        chattyOfferShownAtBySession.clear()
        lastComposerTypingAtMs = 0L
        cancelAllHostConnectJobs()
        lastUsageRefreshAtMs = 0L
        lastSnapshotUpdatesKey = ""
        cancelPtyTransport()
        collectorJobs.forEach { it.cancel() }
        runCatching { activeClient?.close() }
        hasSeenInitialSnapshot = false
        hydratedBaselineHosts.clear()
        prevApprovalIds = emptySet()
        prevSessionStatusById = emptyMap()
        prevSessionErrorKeyById = emptyMap()
        prevHostPhaseById = emptyMap()
        prevPeerAlertIds = emptySet()
        lastSessionActivitySignature = null
        lastGroupedMode = null
        lastGroupedSort = null
        lastBadgeCount = -1
        pairedHostByConsumedCode = null
        activePairingAttemptCode = null
        val prevProjectOpenJob = mapLock.withLock {
            usageRefreshInFlight = false
            usageQuotasRequestSeq += 1L
            usageQuotasRefreshInFlight = false
            projectBrowseRequestSeq += 1L
            projectOpenRequestSeq += 1L
            val openJob = projectOpenJob
            projectOpenJob = null
            connectingHostIds.clear()
            hostConnectGen.clear()
            hostDialStartedAtMs.clear()
            manualDisconnectHostIds.clear()
            retryingHostAttemptsMap.clear()
            connectionFailedHostIdSet.clear()
            hydratingTimelineSessionIds.clear()
            inFlightReactivationCounts.clear()
            locallyPromotedReactivatingIds.clear()
            peerPolicySeq.clear()
            sessionFlagMutationSeq.clear()
            refreshBranchesSeqByProject.clear()
            refreshWorktreeFilesSeqByKey.clear()
            refreshPeersSeqByKey.clear()
            refreshSessionsSeq += 1L
            refreshListSeq += 1L
            memoryTrimmedSessionIds.clear()
            cachedPeerAlerts = emptyMap()
            cachedPeerAlertSessionIds.clear()
            lastForwardedLiveSnapshot = null
            lastForwardedLiveThemeId = null
            lastForwardedLiveLocale = null
            optimisticPeerPolicyKeys.clear()
            lastPersistedSeqByHost.clear()
            lastSeqFlushMsByHost.clear()
            lastPersistedCandidatesByHost.clear()
            lastRegisteredPushSignatureByHost.clear()
            inFlightPushSignatureByHost.clear()
            openJob
        }
        prevProjectOpenJob?.cancel()
        _uiState.update {
            it.copy(
                pushStatusByHost = emptyMap(),
                pairedClientsByHost = emptyMap(),
                officeToolchainByHost = emptyMap(),
                nonPlanAccessModeBySession = emptyMap(),
                pendingAnnotationsBySession = emptyMap(),
                artifactsByWorkspace = emptyMap(),
                backupsByWorkspace = emptyMap(),
                memoriesByProject = emptyMap(),
                activePty = null,
                activeTablePreview = null,
                tablePreviewLoading = false,
                tablePreviewError = null,
                handoffPreview = null,
                commitConflictFiles = emptyList(),
                activePairInvite = null,
                pairInviteRemainingSec = 0L,
                dismissedSessionErrorKeys = emptyMap(),
                collapsedGroupKeys = emptySet(),
                worktreeFiles = emptyMap(),
                diffs = emptyMap(),
                usageLoading = false,
                usageQuotasLoading = false,
                worktreeMoveInFlight = false,
                worktreeMoveCreating = false,
                worktreeMoveTargetBranch = "",
                worktreeMoveError = null,
                retryingHostAttempts = emptyMap(),
                connectionFailedHostIds = emptySet(),
                peekSheetOpen = false,
                peekIndex = 0,
                deferredApprovalIds = emptySet(),
                escalatedApprovalTiers = emptyMap(),
                projectOpenInFlight = false,
                projectOpenCloning = false,
                projectOpenError = null,
                projectDirBrowser = ProjectDirBrowserState(),
            )
        }

        val client = if (demoMode) demoClientFactory() else liveClientFactory()
        activeClient = client

        runCatching { client.setLocale(resolveEffectiveLocaleTag(_uiState.value.language.tag)) }
        runCatching {
            val cur = _uiState.value
            client.setPreferredSessionGrouping(cur.groupMode, cur.sortOrder)
        }

        val savedRecords = if (restorePersisted && !demoMode) {
            runCatching { tokenStore.getAllHosts() }.getOrDefault(emptyList())
        } else {
            emptyList()
        }
        if (savedRecords.isNotEmpty()) {
            mapLock.withLock {
                savedRecords.forEach { rec ->
                    if (rec.host.id.isNotBlank()) {
                        connectingHostIds.add(rec.host.id)
                        lastPersistedCandidatesByHost[rec.host.id] = rec.host.addressCandidates
                    }
                    if (rec.lastSeq > 0L) {
                        lastPersistedSeqByHost[rec.host.id] = rec.lastSeq
                    }
                }
            }
            _uiState.update {
                it.copy(
                    hosts = savedRecords.map { rec ->
                        HostState(
                            host = rec.host,
                            activeMode = rec.host.mode,
                            phase = connectingPhaseForMode(rec.host.mode),
                            syncLocalSeq = rec.lastSeq,
                        )
                    },
                )
            }
        }

        val stateJob = vmScope.launch {
            client.state.collect { bridgeState ->
                applyBridgeState(bridgeState)
            }
        }
        val tokenJob = vmScope.launch {
            client.issuedTokens.collect { ev ->
                if (!_uiState.value.demoMode) {
                    val fullHost = resolveHostInfoForTokenSave(ev.hostId)
                    if (fullHost != null) {
                        persistHostInfoIfLive(fullHost, ev.accessToken)
                    } else {
                        runCatching { tokenStore.saveToken(ev.hostId, ev.accessToken) }
                    }
                    val draftBundle = _uiState.value.pairingDraft.previewBundle
                    val draftCode = draftBundle?.oneTimeCode?.trim().orEmpty()
                    if (draftBundle != null &&
                        draftCode.isNotEmpty() &&
                        activePairingAttemptCode == draftCode &&
                        matchesPairingBundleHostId(draftBundle, ev.hostId)
                    ) {
                        pairedHostByConsumedCode = draftCode to ev.hostId
                    }
                }
            }
        }
        val securityJob = vmScope.launch {
            client.securityAlerts.collect { alert ->
                soundPlayer.play(SkeinSoundCue.ATTENTION)
                _uiState.update {
                    it.copy(
                        securityAlert = SecurityBlockingAlert(
                            hostId = alert.hostId,
                            hostName = alert.hostName,
                            errorCode = alert.errorCode,
                            expectedFingerprint = alert.expected,
                            actualFingerprint = alert.actual,
                        ),
                    )
                }
                val curState = _uiState.value
                val effLocale = resolveEffectiveLocaleTag(curState.language.tag)
                val hostLabel = alert.hostName.ifBlank { alert.hostId }
                val title = SkeinStringCatalog.resolve(
                    effLocale,
                    SkeinStr.notif_title_security_alert,
                    hostLabel,
                )
                val body = SkeinErrorLocalizer.fromErrorCode(alert.errorCode).resolve(effLocale)
                val viewedSid = (curState.detailRoute as? DetailRoute.ThreadTimeline)?.sessionId
                dispatchSystemNotification(
                    event = MobileNotificationEvent(
                        id = "security:${alert.hostId}:${alert.errorCode}",
                        kind = MobileNotificationKind.SECURITY_ALERT,
                        title = title,
                        body = body,
                        hostId = alert.hostId,
                        hostName = hostLabel,
                        deepLinkUri = "skein://hosts",
                        vibrate = curState.notificationPrefs.vibrate,
                        badgeCount = lastBadgeCount.coerceAtLeast(1),
                        locale = effLocale,
                    ),
                    viewedSessionId = viewedSid,
                )
            }
        }
        val ptyOutJob = vmScope.launch(Dispatchers.Default) {
            client.ptyOutput.collect { ev ->
                _ptyOutputEvents.emit(ev)
            }
        }
        val ptyClosedJob = vmScope.launch {
            client.ptyClosed.collect { ev ->
                _uiState.update { cur ->
                    val active = cur.activePty ?: return@update cur
                    if (active.ptyId != ev.ptyId) return@update cur
                    cur.copy(
                        activePty = active.copy(
                            closed = true,
                            closeError = ev.errorMessage,
                        ),
                    )
                }
            }
        }
        collectorJobs = listOf(stateJob, tokenJob, securityJob, ptyOutJob, ptyClosedJob)

        if (demoMode) {
            syncBackgroundKeepAlive()
            refreshArchivedSessions()
        } else if (savedRecords.isNotEmpty()) {
            syncBackgroundKeepAlive()
            vmScope.launch {
                runCatching { client.restoreHosts(savedRecords) }
                if (activeClient !== client) return@launch
                savedRecords.forEach { rec ->
                    val hid = rec.host.id.trim()
                    if (hid.isNotBlank()) {
                        val skipped = mapLock.withLock { hid in manualDisconnectHostIds }
                        if (!skipped) {
                            launchHostConnectWithRetry(
                                client = client,
                                hostId = hid,
                                isReconnect = false,
                            )
                        }
                    }
                }
            }
        }
    }

    private fun cancelAllHostConnectJobs() {
        val jobs = mapLock.withLock {
            val snapshot = hostConnectJobs.values.toList()
            hostConnectJobs.clear()
            hostConnectGen.keys.toList().forEach { hid ->
                hostConnectGen[hid] = (hostConnectGen[hid] ?: 0L) + 1L
            }
            snapshot
        }
        jobs.forEach { it.cancel() }
    }

    private fun retryDelayMsForAttempt(attemptIndex1Based: Int): Long {
        if (connectRetryDelaysMs.isEmpty()) return 0L
        val idx = (attemptIndex1Based - 1).coerceIn(0, connectRetryDelaysMs.lastIndex)
        return connectRetryDelaysMs[idx].coerceAtLeast(0L)
    }

    private fun isSecurityBlockingFailure(hostId: String, err: Throwable?): Boolean {
        if (_uiState.value.securityAlert?.hostId == hostId) return true
        val snapErrCode = activeClient?.state?.value?.snapshot?.hosts
            ?.firstOrNull { it.host.id == hostId }
            ?.lastError?.errorCode
        if (isSecurityErrorCode(snapErrCode)) return true
        var cur: Throwable? = err
        var depth = 0
        while (cur != null && depth < 6) {
            val msg = cur.message.orEmpty()
            if (msg.contains(ProtocolConstants.ERR_CERT_FINGERPRINT_MISMATCH) ||
                msg.contains(ProtocolConstants.ERR_RELAY_E2EE_AUTH_FAILED)
            ) {
                return true
            }
            cur = cur.cause
            depth++
        }
        return false
    }

    private fun launchHostConnectWithRetry(
        client: SkeinMobileClient,
        hostId: String,
        isReconnect: Boolean,
        seedError: RPCError? = null,
    ) {
        if (hostId.isBlank() || activeClient !== client) return
        val (gen, prevJob, retrySnapshot, failedSnapshot) = mapLock.withLock {
            val nextGen = (hostConnectGen[hostId] ?: 0L) + 1L
            hostConnectGen[hostId] = nextGen
            val oldJob = hostConnectJobs.remove(hostId)
            manualDisconnectHostIds.remove(hostId)
            connectionFailedHostIdSet.remove(hostId)
            connectingHostIds.add(hostId)
            if (isReconnect) {
                retryingHostAttemptsMap[hostId] = 1
            } else {
                retryingHostAttemptsMap.remove(hostId)
            }
            Quad(nextGen, oldJob, retryingHostAttemptsMap.toMap(), connectionFailedHostIdSet.toSet())
        }
        prevJob?.cancel()
        dismissToastByKey(hostFailedToastKey(hostId))
        _uiState.update { cur ->
            val updatedHosts = cur.hosts.map { hs ->
                if (hs.host.id == hostId && !hs.isLive && !hs.isSyncing) {
                    hs.copy(
                        phase = connectingPhaseForMode(hs.activeMode.ifBlank { hs.host.mode }),
                        lastError = null,
                    )
                } else {
                    hs
                }
            }
            cur.copy(
                hosts = updatedHosts,
                retryingHostAttempts = retrySnapshot,
                connectionFailedHostIds = failedSnapshot,
            )
        }
        syncBackgroundKeepAlive()

        val job = vmScope.launch {
            fun stillCurrent(): Boolean =
                activeClient === client && mapLock.withLock {
                    hostConnectGen[hostId] == gen && hostId !in manualDisconnectHostIds
                }

            fun isHostLiveNow(): Boolean =
                client.state.value.snapshot.hosts.any { it.host.id == hostId && it.isLive }

            suspend fun invokeConnectHost(): Result<Unit> {
                mapLock.withLock {
                    if (hostConnectGen[hostId] == gen) {
                        hostDialStartedAtMs[hostId] = nowMsProvider()
                    }
                }
                return try {
                    client.connectHost(hostId)
                } catch (ce: CancellationException) {
                    throw ce
                } catch (err: Throwable) {
                    Result.failure(err)
                } finally {
                    mapLock.withLock {
                        if (hostConnectGen[hostId] == gen) {
                            hostDialStartedAtMs.remove(hostId)
                        }
                    }
                }
            }

            // When Go Pool.ResumeConnections() supersedes an in-flight dial on a network/VPN
            // transition, our connectHost() returns context.Canceled while Go's fresh
            // runAutoReconnect dial is already running on the new route. Await Go's replacement
            // dial cleanly instead of burning a retry and killing Go's fresh dial.
            suspend fun awaitBridgeReplacementDialIfActive(err: Throwable?): Boolean {
                if (!isSupersededDialCancellation(err) || !stillCurrent()) return false
                val currentHost = client.state.value.snapshot.hosts.firstOrNull { it.host.id == hostId }
                if (currentHost?.isLive == true) return true
                if (currentHost?.isConnectingOrSyncing != true) return false
                withTimeoutOrNull(SUPERSEDED_DIAL_WAIT_MS) {
                    client.state.first { st ->
                        if (!stillCurrent()) return@first true
                        val h = st.snapshot.hosts.firstOrNull { it.host.id == hostId }
                        h == null || h.isLive || !h.isConnectingOrSyncing
                    }
                }
                return stillCurrent() && isHostLiveNow()
            }

            var lastErr: Throwable? = seedError?.let { rpc ->
                IllegalStateException(rpc.errorCode.ifBlank { rpc.message })
            }
            var lastRpcErr: RPCError? = seedError

            if (!isReconnect) {
                val initialResult = invokeConnectHost()
                if (!stillCurrent()) return@launch
                if (initialResult.isSuccess || isHostLiveNow()) {
                    completeHostConnectSuccess(client, hostId, gen)
                    return@launch
                }
                val err = initialResult.exceptionOrNull()
                if (awaitBridgeReplacementDialIfActive(err)) {
                    completeHostConnectSuccess(client, hostId, gen)
                    return@launch
                }
                if (!stillCurrent()) return@launch
                lastErr = err ?: lastErr
                lastRpcErr = client.state.value.snapshot.hosts
                    .firstOrNull { it.host.id == hostId }?.lastError ?: lastRpcErr
                if (isSecurityBlockingFailure(hostId, err)) {
                    completeHostConnectAborted(client, hostId, gen)
                    return@launch
                }
            }

            for (retry in 1..MAX_CONNECT_RETRIES) {
                if (!stillCurrent()) return@launch
                if (isHostLiveNow()) {
                    completeHostConnectSuccess(client, hostId, gen)
                    return@launch
                }
                val nextRetryMap = mapLock.withLock {
                    if (hostConnectGen[hostId] != gen || hostId in manualDisconnectHostIds) {
                        null
                    } else {
                        connectingHostIds.add(hostId)
                        retryingHostAttemptsMap[hostId] = retry
                        retryingHostAttemptsMap.toMap()
                    }
                } ?: return@launch
                _uiState.update { it.copy(retryingHostAttempts = nextRetryMap) }

                val waitMs = if (isReconnect && retry == 1) {
                    0L
                } else {
                    retryDelayMsForAttempt(if (isReconnect) retry - 1 else retry)
                }
                if (waitMs > 0L) {
                    delay(waitMs)
                }
                if (!stillCurrent()) return@launch
                if (isHostLiveNow()) {
                    completeHostConnectSuccess(client, hostId, gen)
                    return@launch
                }

                val attemptResult = invokeConnectHost()
                if (!stillCurrent()) return@launch
                if (attemptResult.isSuccess || isHostLiveNow()) {
                    completeHostConnectSuccess(client, hostId, gen)
                    return@launch
                }
                val retryErr = attemptResult.exceptionOrNull()
                if (awaitBridgeReplacementDialIfActive(retryErr)) {
                    completeHostConnectSuccess(client, hostId, gen)
                    return@launch
                }
                if (!stillCurrent()) return@launch
                lastErr = retryErr ?: lastErr
                lastRpcErr = client.state.value.snapshot.hosts
                    .firstOrNull { it.host.id == hostId }?.lastError ?: lastRpcErr
                if (isSecurityBlockingFailure(hostId, retryErr)) {
                    completeHostConnectAborted(client, hostId, gen)
                    return@launch
                }
            }

            completeHostConnectExhausted(
                client = client,
                hostId = hostId,
                gen = gen,
                lastErr = lastErr,
                lastRpcErr = lastRpcErr,
                notifyDisconnected = isReconnect,
            )
        }

        val shouldCancel = mapLock.withLock {
            if (hostConnectGen[hostId] == gen && job.isActive) {
                hostConnectJobs[hostId] = job
                false
            } else {
                hostConnectGen[hostId] != gen
            }
        }
        if (shouldCancel) {
            job.cancel()
        }
    }

    private fun completeHostConnectSuccess(
        client: SkeinMobileClient,
        hostId: String,
        gen: Long,
    ) {
        if (activeClient !== client) return
        val (retrySnapshot, failedSnapshot) = mapLock.withLock {
            if (hostConnectGen[hostId] != gen) {
                null
            } else {
                hostConnectJobs.remove(hostId)
                connectingHostIds.remove(hostId)
                hostDialStartedAtMs.remove(hostId)
                retryingHostAttemptsMap.remove(hostId)
                connectionFailedHostIdSet.remove(hostId)
                retryingHostAttemptsMap.toMap() to connectionFailedHostIdSet.toSet()
            }
        } ?: return
        dismissToastByKey(hostFailedToastKey(hostId))
        val snapHost = client.state.value.snapshot.hosts.firstOrNull { it.host.id == hostId }
        _uiState.update { cur ->
            val reconciled = cur.hosts.map { hs ->
                if (hs.host.id != hostId) {
                    hs
                } else if (snapHost != null) {
                    if (snapHost.roles.isEmpty() && hs.roles.isNotEmpty()) {
                        snapHost.copy(roles = hs.roles)
                    } else {
                        snapHost
                    }
                } else if (isConnectingPhase(hs.phase)) {
                    hs.copy(phase = ProtocolConstants.PHASE_DISCONNECTED)
                } else {
                    hs
                }
            }
            cur.copy(
                hosts = reconciled,
                retryingHostAttempts = retrySnapshot,
                connectionFailedHostIds = failedSnapshot,
            )
        }
        syncBackgroundKeepAlive()
    }

    private fun completeHostConnectAborted(
        client: SkeinMobileClient,
        hostId: String,
        gen: Long,
    ) {
        if (activeClient !== client) return
        val (retrySnapshot, failedSnapshot) = mapLock.withLock {
            if (hostConnectGen[hostId] != gen) {
                null
            } else {
                hostConnectJobs.remove(hostId)
                connectingHostIds.remove(hostId)
                hostDialStartedAtMs.remove(hostId)
                retryingHostAttemptsMap.remove(hostId)
                retryingHostAttemptsMap.toMap() to connectionFailedHostIdSet.toSet()
            }
        } ?: return
        val snapHost = client.state.value.snapshot.hosts.firstOrNull { it.host.id == hostId }
        _uiState.update { cur ->
            val reconciled = cur.hosts.map { hs ->
                if (hs.host.id != hostId) {
                    hs
                } else if (snapHost != null) {
                    if (snapHost.roles.isEmpty() && hs.roles.isNotEmpty()) {
                        snapHost.copy(roles = hs.roles)
                    } else {
                        snapHost
                    }
                } else if (isConnectingPhase(hs.phase)) {
                    hs.copy(phase = ProtocolConstants.PHASE_DISCONNECTED)
                } else {
                    hs
                }
            }
            cur.copy(
                hosts = reconciled,
                retryingHostAttempts = retrySnapshot,
                connectionFailedHostIds = failedSnapshot,
            )
        }
    }

    private fun completeHostConnectExhausted(
        client: SkeinMobileClient,
        hostId: String,
        gen: Long,
        lastErr: Throwable?,
        lastRpcErr: RPCError?,
        notifyDisconnected: Boolean,
    ) {
        if (activeClient !== client) return
        val (retrySnapshot, failedSnapshot) = mapLock.withLock {
            if (hostConnectGen[hostId] != gen || hostId in manualDisconnectHostIds) {
                null
            } else {
                hostConnectJobs.remove(hostId)
                connectingHostIds.remove(hostId)
                hostDialStartedAtMs.remove(hostId)
                retryingHostAttemptsMap.remove(hostId)
                connectionFailedHostIdSet.add(hostId)
                retryingHostAttemptsMap.toMap() to connectionFailedHostIdSet.toSet()
            }
        } ?: return
        val snapHost = client.state.value.snapshot.hosts.firstOrNull { it.host.id == hostId }
        val resolvedRpcErr = snapHost?.lastError
            ?: lastRpcErr
            ?: lastErr?.let { err ->
                val rawMsg = err.message?.takeIf { it.isNotBlank() } ?: err.toString()
                RPCError(message = rawMsg)
            }
        val errBodySpec = when {
            resolvedRpcErr != null && resolvedRpcErr.errorCode.isNotBlank() ->
                SkeinErrorLocalizer.fromRpcError(resolvedRpcErr)
            lastErr != null ->
                SkeinErrorLocalizer.fromThrowable(lastErr)
            resolvedRpcErr != null ->
                SkeinErrorLocalizer.fromRpcError(resolvedRpcErr)
            else ->
                UiMessageSpec.StringKeySpec(SkeinStr.err_relay_unreachable)
        }
        var hostLabel = ""
        _uiState.update { cur ->
            hostLabel = cur.hosts.firstOrNull { it.host.id == hostId }?.host?.name?.trim().orEmpty()
            val reconciled = cur.hosts.map { hs ->
                if (hs.host.id != hostId) {
                    hs
                } else {
                    val base = if (snapHost != null) {
                        if (snapHost.roles.isEmpty() && hs.roles.isNotEmpty()) {
                            snapHost.copy(roles = hs.roles)
                        } else {
                            snapHost
                        }
                    } else {
                        hs
                    }
                    base.copy(
                        host = base.host.copy(connected = false),
                        phase = ProtocolConstants.PHASE_DISCONNECTED,
                        lastError = resolvedRpcErr ?: base.lastError,
                    )
                }
            }
            cur.copy(
                hosts = reconciled,
                retryingHostAttempts = retrySnapshot,
                connectionFailedHostIds = failedSnapshot,
            )
        }
        syncBackgroundKeepAlive()
        val failTitle = if (hostLabel.isNotBlank()) {
            UiMessageSpec.StringKeySpec(
                SkeinStr.host_connect_failed_retries_named,
                listOf(hostLabel, MAX_CONNECT_RETRIES),
            )
        } else {
            UiMessageSpec.StringKeySpec(
                SkeinStr.host_connect_failed_retries,
                listOf(MAX_CONNECT_RETRIES),
            )
        }
        showToast(
            title = failTitle,
            body = errBodySpec,
            tone = SkeinToastTone.DANGER,
            action = SkeinToastAction(
                label = UiMessageSpec.StringKeySpec(SkeinStr.common_retry),
                onClick = { connectHost(hostId) },
            ),
            key = hostFailedToastKey(hostId),
        )
        if (notifyDisconnected && hostId in hydratedBaselineHosts) {
            soundPlayer.play(SkeinSoundCue.ATTENTION)
            val curState = _uiState.value
            val effectiveLocale = resolveEffectiveLocaleTag(curState.language.tag)
            val label = hostLabel.ifBlank { hostId }
            val bodyText = errBodySpec.resolve(effectiveLocale).let(::summarizeTextSnippet)
            val viewedSessionId = (curState.detailRoute as? DetailRoute.ThreadTimeline)?.sessionId
            dispatchSystemNotification(
                event = MobileNotificationEvent(
                    id = "host-err:$hostId:${resolvedRpcErr?.errorCode.orEmpty().ifBlank { "disconnected" }}",
                    kind = MobileNotificationKind.ERROR,
                    title = SkeinStringCatalog.resolve(effectiveLocale, SkeinStr.notif_title_host_disconnected, label),
                    body = bodyText.ifBlank {
                        SkeinStringCatalog.resolve(effectiveLocale, SkeinStr.notif_body_error_fallback)
                    },
                    hostId = hostId,
                    hostName = label,
                    deepLinkUri = "skein://hosts",
                    vibrate = curState.notificationPrefs.vibrate,
                    badgeCount = lastBadgeCount.coerceAtLeast(1),
                    locale = effectiveLocale,
                ),
                viewedSessionId = viewedSessionId,
            )
        }
    }

    private fun applyBridgeState(bridgeState: ClientBridgeState) {
        val isPartial = bridgeState.partial
        val snap = bridgeState.snapshot
        val orderedSessions = snap.sessions.values
            .sortedWith(
                compareByDescending<Session> { it.unreadApprovals > 0 }
                    .thenByDescending { it.status == ProtocolConstants.SESSION_RUNNING }
                    .thenByDescending { it.updatedAt },
            )
        val allApprovals = snap.allApprovals()
        val currentApprovalIds = allApprovals.map { it.approvalId }.toSet()
        val currentSessionStatuses = snap.sessions.mapValues { (_, s) -> s.status }
        val currentSessionErrors = if (isPartial) {
            LinkedHashMap<String, String>(maxOf(prevSessionErrorKeyById.size, snap.timelines.size)).apply {
                for ((sid, errKey) in prevSessionErrorKeyById) {
                    if (sid in snap.sessions && sid !in snap.timelines) {
                        put(sid, errKey)
                    }
                }
                for ((sid, tl) in snap.timelines) {
                    val err = tl.lastError?.error
                    put(sid, if (err != null) "${err.errorCode}:${err.message}" else "")
                }
            }
        } else {
            snap.timelines.mapValues { (_, tl) ->
                val err = tl.lastError?.error
                if (err != null) "${err.errorCode}:${err.message}" else ""
            }
        }
        val currentHostPhases = snap.hosts.associate { it.host.id to it.phase }
        val currentPeerAlerts = if (isPartial && bridgeState.changedSessionIds.isEmpty()) {
            cachedPeerAlerts
        } else {
            val nextPeerAlerts = LinkedHashMap<String, Pair<String, PeerMessage>>()
            val changedSessions = if (isPartial) bridgeState.changedSessionIds else null
            if (changedSessions != null) {
                for ((key, pair) in cachedPeerAlerts) {
                    if (pair.first !in changedSessions) nextPeerAlerts[key] = pair
                }
                for (sid in changedSessions) {
                    val tl = snap.timelines[sid] ?: continue
                    collectPeerAlerts(sid, tl, nextPeerAlerts)
                }
            } else {
                snap.timelines.forEach { (sid, tl) ->
                    collectPeerAlerts(sid, tl, nextPeerAlerts)
                }
            }
            cachedPeerAlerts = nextPeerAlerts
            nextPeerAlerts
        }
        val currentPeerAlertIds = currentPeerAlerts.keys.toSet()

        val curUiState = _uiState.value
        val isDemo = curUiState.demoMode
        val viewedSessionId = (curUiState.detailRoute as? DetailRoute.ThreadTimeline)?.sessionId
        val memoryTrimmedSnapshot = mapLock.withLock {
            if (!viewedSessionId.isNullOrBlank()) memoryTrimmedSessionIds.remove(viewedSessionId)
            memoryTrimmedSessionIds.toSet()
        }
        val effectiveLocale = resolveEffectiveLocaleTag(curUiState.language.tag)
        val notifPrefs = curUiState.notificationPrefs
        val hostNameById = snap.hosts.associate { it.host.id to it.host.name.ifBlank { it.host.id } }
        val projectNameById = snap.projects.associate { it.id to it.name }

        val unmutedApprovalSessionIds = HashSet<String>()
        var unmutedApprovalCount = 0
        for (req in allApprovals) {
            val sess = snap.sessions[req.sessionId]
            if (sess?.muted == true || sess?.archived == true) continue
            unmutedApprovalCount++
            if (req.sessionId.isNotBlank()) unmutedApprovalSessionIds.add(req.sessionId)
        }
        var unmutedExtraBadgeCount = 0
        for (sess in snap.sessions.values) {
            if (sess.archived || sess.muted || sess.ephemeral) continue
            if (sess.id in unmutedApprovalSessionIds) continue
            if (sess.status == ProtocolConstants.SESSION_ERROR || sess.unread) {
                unmutedExtraBadgeCount++
            }
        }
        val badgeCount = unmutedApprovalCount + unmutedExtraBadgeCount
        if (badgeCount != lastBadgeCount) {
            lastBadgeCount = badgeCount
            runCatching { notificationBridge.updateBadgeCount(badgeCount) }
        }

        fun isHostBaselined(hostId: String): Boolean {
            val hid = hostId.trim()
            if (hid.isNotEmpty()) {
                return hid in hydratedBaselineHosts
            }
            if (snap.hosts.size == 1) {
                return snap.hosts.first().host.id.trim() in hydratedBaselineHosts
            }
            return "" in hydratedBaselineHosts || (isDemo && hydratedBaselineHosts.isNotEmpty())
        }

        val hostsWithTurnCompletion = mutableSetOf<String>()
        val autoClearUnreadSessionIds = mutableListOf<String>()
        val pendingNotifications = mutableListOf<MobileNotificationEvent>()
        val pingedBackgroundSessions = LinkedHashMap<String, String>()
        val newUnmutedApprovalsForPeek = mutableListOf<ApprovalRequest>()
        val wasSeenInitialSnapshot = hasSeenInitialSnapshot

        var unmutedApprovalAdded = false
        var sawDone = false
        var sawAttention = false

        for (req in allApprovals) {
            if (req.approvalId in prevApprovalIds) continue
            val sess = snap.sessions[req.sessionId]
            if (sess?.muted == true || sess?.archived == true) continue
            if (!isHostBaselined(sess?.hostId.orEmpty())) continue
            unmutedApprovalAdded = true
            newUnmutedApprovalsForPeek += req

            val isInput = req.isQuestion || req.boundary == ProtocolConstants.BOUNDARY_QUESTION
            val kind = if (isInput) MobileNotificationKind.INPUT else MobileNotificationKind.APPROVAL
            val hostId = sess?.hostId.orEmpty()
            val hostName = hostNameById[hostId].orEmpty()
            val projectName = sess?.projectId?.let { projectNameById[it] }.orEmpty()
            val sessionLabel = sess?.title?.trim().orEmpty()
                .ifBlank { projectName }
                .ifBlank { hostName }
                .ifBlank { "Skein" }
            if (req.sessionId.isNotBlank() && (req.sessionId != viewedSessionId || !appInForeground)) {
                pingedBackgroundSessions[req.sessionId] = sessionLabel
            }
            val boundary = req.boundary.ifBlank { LocalProtocolRules.classifyApprovalBoundary(req, "") }
            val summary = summarizeApprovalForNotification(req)
            val titleKey = if (isInput) SkeinStr.notif_title_input else SkeinStr.notif_title_approval
            val fallbackBodyKey = if (isInput) SkeinStr.notif_body_input_fallback else SkeinStr.notif_body_approval_fallback
            val deepLink = if (isInput && req.sessionId.isNotBlank()) {
                "skein://session/${req.sessionId}"
            } else {
                "skein://approvals"
            }
            pendingNotifications += MobileNotificationEvent(
                id = "approval:${req.approvalId}",
                kind = kind,
                title = SkeinStringCatalog.resolve(effectiveLocale, titleKey, sessionLabel),
                body = summary.ifBlank { SkeinStringCatalog.resolve(effectiveLocale, fallbackBodyKey) },
                sessionId = req.sessionId,
                hostId = hostId,
                hostName = hostName,
                projectName = projectName,
                boundary = boundary,
                deepLinkUri = deepLink,
                vibrate = notifPrefs.vibrate,
                badgeCount = badgeCount,
                locale = effectiveLocale,
            )
        }

        snap.sessions.forEach { (sid, sess) ->
            if (!isHostBaselined(sess.hostId)) return@forEach
            val prevStatus = prevSessionStatusById[sid]
            val hostName = hostNameById[sess.hostId].orEmpty()
            val projectName = projectNameById[sess.projectId].orEmpty()
            val sessionLabel = sess.title.trim()
                .ifBlank { projectName }
                .ifBlank { hostName }
                .ifBlank { sid }

            if (prevStatus == ProtocolConstants.SESSION_RUNNING &&
                sess.status == ProtocolConstants.SESSION_IDLE
            ) {
                hostsWithTurnCompletion += sess.hostId
                val currentlyViewingInForeground = viewedSessionId == sid && appInForeground
                if (sess.unread && currentlyViewingInForeground) {
                    autoClearUnreadSessionIds += sid
                }
                val suppressDone = shouldSuppressDoneInSight(
                    viewingThread = viewedSessionId == sid,
                    appFocused = appInForeground,
                    doneInSightQuiet = curUiState.doneInSightQuiet,
                )
                if (!sess.muted && !sess.archived && !sess.ephemeral && !suppressDone) {
                    sawDone = true
                    if (!currentlyViewingInForeground) {
                        pingedBackgroundSessions[sid] = sessionLabel
                    }
                    val lastAssistantSnippet = snap.timelines[sid]?.messages
                        ?.lastOrNull { it.role == ProtocolConstants.ROLE_ASSISTANT && it.content.isNotBlank() }
                        ?.content
                        ?.let(::summarizeTextSnippet)
                        .orEmpty()
                    pendingNotifications += MobileNotificationEvent(
                        id = "done:$sid:${sess.lastSeq}",
                        kind = MobileNotificationKind.DONE,
                        title = SkeinStringCatalog.resolve(effectiveLocale, SkeinStr.notif_title_done, sessionLabel),
                        body = lastAssistantSnippet.ifBlank {
                            SkeinStringCatalog.resolve(effectiveLocale, SkeinStr.notif_body_done_fallback)
                        },
                        sessionId = sid,
                        hostId = sess.hostId,
                        hostName = hostName,
                        projectName = projectName,
                        deepLinkUri = "skein://session/$sid",
                        vibrate = notifPrefs.vibrate,
                        badgeCount = badgeCount,
                        locale = effectiveLocale,
                    )
                }
            }

            val transitionedToError = prevStatus != ProtocolConstants.SESSION_ERROR &&
                sess.status == ProtocolConstants.SESSION_ERROR
            if (transitionedToError) {
                hostsWithTurnCompletion += sess.hostId
            }
            val newErr = currentSessionErrors[sid].orEmpty()
            val oldErr = prevSessionErrorKeyById[sid].orEmpty()
            val newErrorAdded = newErr.isNotEmpty() && newErr != oldErr
            if ((transitionedToError || newErrorAdded) && !sess.muted && !sess.archived && !sess.ephemeral) {
                sawAttention = true
                if (sid != viewedSessionId || !appInForeground) {
                    pingedBackgroundSessions[sid] = sessionLabel
                }
                val errBody = snap.timelines[sid]?.lastError?.error?.let { rpcErr ->
                    SkeinErrorLocalizer.fromRpcError(rpcErr).resolve(effectiveLocale)
                }?.let(::summarizeTextSnippet).orEmpty()
                pendingNotifications += MobileNotificationEvent(
                    id = "error:$sid:${newErr.ifBlank { sess.lastSeq.toString() }}",
                    kind = MobileNotificationKind.ERROR,
                    title = SkeinStringCatalog.resolve(effectiveLocale, SkeinStr.notif_title_error, sessionLabel),
                    body = errBody.ifBlank {
                        SkeinStringCatalog.resolve(effectiveLocale, SkeinStr.notif_body_error_fallback)
                    },
                    sessionId = sid,
                    hostId = sess.hostId,
                    hostName = hostName,
                    projectName = projectName,
                    deepLinkUri = "skein://session/$sid",
                    vibrate = notifPrefs.vibrate,
                    badgeCount = badgeCount,
                    locale = effectiveLocale,
                )
            }
        }

        val autoReconnectTargets = mutableListOf<Pair<String, RPCError?>>()
        snap.hosts.forEach { hs ->
            val hid = hs.host.id.trim()
            if (hid.isEmpty()) return@forEach
            val prevPhase = prevHostPhaseById[hid]
            val lastErr = hs.lastError
            val isUnexpectedDisconnect = !isDemo &&
                !hs.autoReconnectActive &&
                (prevPhase == ProtocolConstants.PHASE_LIVE || isConnectingPhase(prevPhase.orEmpty())) &&
                hs.phase == ProtocolConstants.PHASE_DISCONNECTED &&
                lastErr != null &&
                !isSecurityErrorCode(lastErr.errorCode)
            if (isUnexpectedDisconnect) {
                val shouldRetry = mapLock.withLock {
                    hid !in manualDisconnectHostIds && hid !in connectingHostIds
                }
                if (shouldRetry) {
                    mapLock.withLock {
                        connectingHostIds.add(hid)
                        retryingHostAttemptsMap[hid] = 1
                        connectionFailedHostIdSet.remove(hid)
                    }
                    autoReconnectTargets += hid to lastErr
                }
            } else if (hid in hydratedBaselineHosts &&
                prevPhase == ProtocolConstants.PHASE_LIVE &&
                hs.phase == ProtocolConstants.PHASE_DISCONNECTED &&
                lastErr != null &&
                isSecurityErrorCode(lastErr.errorCode)
            ) {
                sawAttention = true
                val hostLabel = hs.host.name.ifBlank { hid }
                val errBody = SkeinErrorLocalizer.fromRpcError(lastErr).resolve(effectiveLocale)
                    .let(::summarizeTextSnippet)
                pendingNotifications += MobileNotificationEvent(
                    id = "host-err:$hid:${lastErr.errorCode.ifBlank { "disconnected" }}",
                    kind = MobileNotificationKind.ERROR,
                    title = SkeinStringCatalog.resolve(effectiveLocale, SkeinStr.notif_title_host_disconnected, hostLabel),
                    body = errBody.ifBlank {
                        SkeinStringCatalog.resolve(effectiveLocale, SkeinStr.notif_body_error_fallback)
                    },
                    hostId = hid,
                    hostName = hostLabel,
                    deepLinkUri = "skein://hosts",
                    vibrate = notifPrefs.vibrate,
                    badgeCount = badgeCount,
                    locale = effectiveLocale,
                )
            }
        }

        currentPeerAlerts.forEach { (key, pair) ->
            if (key in prevPeerAlertIds) return@forEach
            val (sid, pm) = pair
            val sess = snap.sessions[sid]
            if (sess?.muted == true || sess?.archived == true) return@forEach
            if (!isHostBaselined(sess?.hostId.orEmpty())) return@forEach
            sawAttention = true
            val hostId = sess?.hostId.orEmpty()
            val hostName = hostNameById[hostId].orEmpty()
            val projectName = sess?.projectId?.let { projectNameById[it] }.orEmpty()
            val label = sess?.title?.trim().orEmpty()
                .ifBlank { pm.fromTitle.trim() }
                .ifBlank { projectName }
                .ifBlank { hostName }
                .ifBlank { "Skein" }
            if (sid.isNotBlank() && (sid != viewedSessionId || !appInForeground)) {
                pingedBackgroundSessions[sid] = label
            }
            val body = summarizeTextSnippet(pm.body).ifBlank {
                SkeinStringCatalog.resolve(effectiveLocale, SkeinStr.notif_body_peer_alert_fallback)
            }
            pendingNotifications += MobileNotificationEvent(
                id = "peer-alert:$key",
                kind = MobileNotificationKind.PEER_ALERT,
                title = SkeinStringCatalog.resolve(effectiveLocale, SkeinStr.notif_title_peer_alert, label),
                body = body,
                sessionId = sid,
                hostId = hostId,
                hostName = hostName,
                projectName = projectName,
                deepLinkUri = if (sid.isNotBlank()) "skein://session/$sid" else "skein://sessions",
                vibrate = notifPrefs.vibrate,
                badgeCount = badgeCount,
                locale = effectiveLocale,
            )
        }

        if (unmutedApprovalAdded) {
            soundPlayer.play(SkeinSoundCue.NEEDS_INPUT)
        }
        if (sawDone) {
            soundPlayer.play(SkeinSoundCue.DONE)
        }
        if (sawAttention) {
            soundPlayer.play(SkeinSoundCue.ATTENTION)
        }
        pendingNotifications.forEach { ev ->
            dispatchSystemNotification(ev, viewedSessionId)
        }

        val nowMs = nowMsProvider()
        if (!_uiState.value.demoMode) {
            snap.hosts.forEach { hs ->
                val hid = hs.host.id
                val seq = hs.syncLocalSeq
                if (hid.isNotBlank() && seq > 0L) {
                    val shouldFlush = mapLock.withLock {
                        val prevPersisted = lastPersistedSeqByHost[hid] ?: 0L
                        if (seq > prevPersisted) {
                            val lastFlush = lastSeqFlushMsByHost[hid] ?: 0L
                            val disconnectedNow = prevHostPhaseById[hid] != ProtocolConstants.PHASE_DISCONNECTED &&
                                hs.phase == ProtocolConstants.PHASE_DISCONNECTED
                            val turnFinishedOnHost = hid in hostsWithTurnCompletion
                            if (disconnectedNow || turnFinishedOnHost || nowMs - lastFlush >= SEQ_FLUSH_INTERVAL_MS) {
                                lastPersistedSeqByHost[hid] = seq
                                lastSeqFlushMsByHost[hid] = nowMs
                                true
                            } else {
                                false
                            }
                        } else {
                            false
                        }
                    }
                    if (shouldFlush) {
                        runCatching { tokenStore.updateHostSeq(hid, seq) }
                    }
                }
            }
            val hostsNeedingCandidateCheck = snap.hosts.filter { hs ->
                val hid = hs.host.id.trim()
                hid.isNotEmpty() &&
                    hs.host.addressCandidates.isNotEmpty() &&
                    mapLock.withLock { lastPersistedCandidatesByHost[hid] != hs.host.addressCandidates }
            }
            if (hostsNeedingCandidateCheck.isNotEmpty()) {
                val storedById = runCatching { tokenStore.getAllHosts() }
                    .getOrDefault(emptyList())
                    .associateBy { it.host.id }
                hostsNeedingCandidateCheck.forEach { hs ->
                    val hid = hs.host.id.trim()
                    val incomingCandidates = hs.host.addressCandidates
                    val existingRecord = storedById[hid] ?: return@forEach
                    val saved = if (existingRecord.host.addressCandidates != incomingCandidates) {
                        val updatedHost = existingRecord.host.copy(
                            address = hs.host.address.ifBlank { existingRecord.host.address },
                            addressCandidates = incomingCandidates,
                        )
                        runCatching { tokenStore.saveHost(updatedHost, existingRecord.token) }.isSuccess
                    } else {
                        true
                    }
                    if (saved) {
                        mapLock.withLock {
                            lastPersistedCandidatesByHost[hid] = incomingCandidates
                        }
                    }
                }
            }
        }

        val enteredLiveHostIds = snap.hosts
            .filter { hs ->
                hs.host.id.isNotBlank() &&
                    hs.phase == ProtocolConstants.PHASE_LIVE &&
                    prevHostPhaseById[hs.host.id] != ProtocolConstants.PHASE_LIVE
            }
            .map { it.host.id }
            .toSet()

        val newlyLiveHostIds = if (hasSeenInitialSnapshot) enteredLiveHostIds else emptySet()

        val baselinedHostsBefore = hydratedBaselineHosts.toSet()
        hasSeenInitialSnapshot = true
        snap.hosts.forEach { hs ->
            val hid = hs.host.id.trim()
            if (hid.isNotEmpty() && ((hs.phase == ProtocolConstants.PHASE_LIVE && !hs.hydrating) || isDemo)) {
                hydratedBaselineHosts.add(hid)
            }
        }
        if (snap.hosts.isEmpty() && snap.sessions.isNotEmpty()) {
            hydratedBaselineHosts.add("")
        }
        val prevSnapSessionIds = prevSessionStatusById.keys
        prevApprovalIds = currentApprovalIds
        prevSessionStatusById = currentSessionStatuses
        prevSessionErrorKeyById = currentSessionErrors
        prevHostPhaseById = currentHostPhases
        prevPeerAlertIds = if (isPartial) {
            prevPeerAlertIds + currentPeerAlertIds
        } else {
            currentPeerAlertIds
        }

        // Never call synchronous JNI (`computeLiveActivityState` / `groupedSessions`) here:
        // applyBridgeState runs on Main for every streaming snapshot. Reuse the previous
        // groups and live activity unless pin, mute, archive, project, host, harness,
        // parent, unread, title, status, or the approval set changed. updatedAt moves on
        // every streaming token and must not rebuild groups.
        val currentActivitySig = buildSessionActivitySignature(orderedSessions, currentApprovalIds)
        val activitySigUnchanged = lastSessionActivitySignature != null &&
            currentActivitySig == lastSessionActivitySignature
        val hostProjectMetaUnchanged = curUiState.projects == snap.projects &&
            curUiState.peerPresences == snap.peerPresences &&
            curUiState.hosts.size == snap.hosts.size &&
            curUiState.hosts.indices.all { idx ->
                val prevH = curUiState.hosts[idx]
                val nextH = snap.hosts[idx]
                prevH.host.id == nextH.host.id &&
                    prevH.host.name == nextH.host.name &&
                    prevH.phase == nextH.phase
            }
        val canReuseDerived = activitySigUnchanged && (isPartial || hostProjectMetaUnchanged)
        val liveSnap = bridgeState.liveActivitySnapshot
            ?: if (canReuseDerived) {
                curUiState.liveActivitySnapshot
            } else {
                LocalPresenterRules.computeLiveActivityState(snap)
            }

        val optKeys = mapLock.withLock { optimisticPeerPolicyKeys.toSet() }
        val curMode = _uiState.value.groupMode
        val curSort = _uiState.value.sortOrder
        val precomputedGroups = bridgeState.precomputedGroupedSessions[curMode to curSort]
        val computedGroups = precomputedGroups
            ?: if (
                canReuseDerived &&
                lastGroupedMode == curMode &&
                lastGroupedSort == curSort &&
                (curUiState.groupedSessions.isNotEmpty() || orderedSessions.isEmpty())
            ) {
                curUiState.groupedSessions
            } else {
                SidebarGroupingFallback.sanitizeGroups(
                    SidebarGroupingFallback.groupSessions(snap, curMode, curSort, ""),
                )
            }
        lastSessionActivitySignature = currentActivitySig
        lastGroupedMode = curMode
        lastGroupedSort = curSort

        val liveHostIdsNow = snap.hosts
            .filter { it.host.id.isNotBlank() && it.phase == ProtocolConstants.PHASE_LIVE }
            .map { it.host.id }
        val bridgeConnectingHostIdsNow = snap.hosts
            .filter { it.host.id.isNotBlank() && it.isConnectingOrSyncing }
            .map { it.host.id }
        val clearedLiveIds = mutableListOf<String>()
        val clearedFailedForConnectingIds = mutableListOf<String>()
        val (inFlightConnectingIds, retryAttemptsSnapshot, failedHostIdsSnapshot) = mapLock.withLock {
            liveHostIdsNow.forEach { hid ->
                val removedConnecting = connectingHostIds.remove(hid)
                hostDialStartedAtMs.remove(hid)
                val removedRetry = retryingHostAttemptsMap.remove(hid) != null
                val removedFailed = connectionFailedHostIdSet.remove(hid)
                manualDisconnectHostIds.remove(hid)
                if (removedConnecting || removedRetry || removedFailed) {
                    clearedLiveIds += hid
                }
            }
            bridgeConnectingHostIdsNow.forEach { hid ->
                if (hid !in manualDisconnectHostIds && connectionFailedHostIdSet.remove(hid)) {
                    clearedFailedForConnectingIds += hid
                }
            }
            Triple(
                connectingHostIds.toSet(),
                retryingHostAttemptsMap.toMap(),
                connectionFailedHostIdSet.toSet(),
            )
        }
        clearedLiveIds.forEach { hid ->
            dismissToastByKey(hostFailedToastKey(hid))
        }
        clearedFailedForConnectingIds.forEach { hid ->
            dismissToastByKey(hostFailedToastKey(hid))
        }
        val effectiveSnapHosts = snap.hosts.map { hs ->
            if (hs.host.id in inFlightConnectingIds) {
                if (hs.phase == ProtocolConstants.PHASE_DISCONNECTED) {
                    hs.copy(
                        phase = connectingPhaseForMode(hs.activeMode.ifBlank { hs.host.mode }),
                        lastError = null,
                    )
                } else if (hs.lastError != null && !isSecurityErrorCode(hs.lastError.errorCode)) {
                    hs.copy(lastError = null)
                } else {
                    hs
                }
            } else {
                hs
            }
        }

        val effectiveOrderedSessions = if (autoClearUnreadSessionIds.isEmpty()) {
            orderedSessions
        } else {
            val autoClearSet = autoClearUnreadSessionIds.toSet()
            orderedSessions.map { sess ->
                if (sess.id in autoClearSet && sess.unread) sess.copy(unread = false) else sess
            }
        }

        val (pendingReactivatingIds, locallyPromotedIds) = mapLock.withLock {
            snap.sessions.keys.forEach { sid ->
                locallyPromotedReactivatingIds.remove(sid)
            }
            val pending = HashSet<String>(inFlightReactivationCounts.size + locallyPromotedReactivatingIds.size)
            pending.addAll(inFlightReactivationCounts.keys)
            pending.addAll(locallyPromotedReactivatingIds)
            pending to locallyPromotedReactivatingIds.toSet()
        }

        val activeHostIds = snap.hosts.map { it.host.id }.filter { it.isNotBlank() }.toSet()
        val liveOrConnectedHostIds = effectiveSnapHosts
            .filter { it.isLive || it.host.connected }
            .map { it.host.id }
            .filter { it.isNotBlank() }
            .toSet()
        val uiBeforeSnapshotUpdate = _uiState.value
        var shouldRefreshArchived = false
        var detailRouteClearedByRemoval = false
        val prevTimelines: Map<String, SessionTimeline> = uiBeforeSnapshotUpdate.timelines
        val prevSnapshotUpdatesKey = lastSnapshotUpdatesKey
        var latestSnapshotUpdatesKey = prevSnapshotUpdatesKey
        _uiState.update { cur ->
            val prevRolesByHost = cur.hosts.associate { it.host.id to it.roles }
            val prevErrorByHost = cur.hosts.associate { it.host.id to it.lastError }
            val resolvedHosts = if (effectiveSnapHosts.isEmpty() && inFlightConnectingIds.isNotEmpty()) {
                cur.hosts
            } else {
                effectiveSnapHosts.map { hs ->
                    var nextHs = if (hs.roles.isEmpty()) {
                        val cached = prevRolesByHost[hs.host.id].orEmpty()
                        if (cached.isNotEmpty()) hs.copy(roles = cached) else hs
                    } else {
                        hs
                    }
                    if (nextHs.phase == ProtocolConstants.PHASE_DISCONNECTED &&
                        nextHs.lastError == null &&
                        nextHs.host.id in failedHostIdsSnapshot
                    ) {
                        val cachedErr = prevErrorByHost[nextHs.host.id]
                        if (cachedErr != null) {
                            nextHs = nextHs.copy(lastError = cachedErr)
                        }
                    }
                    nextHs
                }
            }
            latestSnapshotUpdatesKey = buildSnapshotUpdatesKey(resolvedHosts)
            val bestUpdate = selectBestUpdateCandidate(resolvedHosts)
            val totalHostedUpdates = resolvedHosts.sumOf { it.hostedUpdates.size }
            val fallbackUpdatesDir = resolvedHosts.firstOrNull { it.updatesDir.isNotBlank() }?.updatesDir.orEmpty()
            val fallbackUpdatesUrl = resolvedHosts.firstOrNull { it.updatesUrl.isNotBlank() }?.updatesUrl.orEmpty()
            val snapshotUpdatesChanged = latestSnapshotUpdatesKey != prevSnapshotUpdatesKey
            val prevUpdate = cur.appUpdate
            val nextAppUpdate = if (bestUpdate != null) {
                val (winnerHost, winnerRel) = bestUpdate
                val resetReady = prevUpdate.download.phase == ProtocolConstants.UPDATE_PHASE_READY &&
                    prevUpdate.download.releaseId.isNotBlank() &&
                    prevUpdate.download.releaseId != winnerRel.releaseId
                prevUpdate.copy(
                    availableHostId = winnerHost.host.id,
                    availableHostName = winnerHost.host.name.ifBlank { winnerHost.host.id },
                    availableRelease = winnerRel,
                    hostedReleasesCount = totalHostedUpdates,
                    updatesDir = winnerHost.updatesDir.ifBlank { fallbackUpdatesDir.ifBlank { prevUpdate.updatesDir } },
                    updatesUrl = winnerHost.updatesUrl.ifBlank { fallbackUpdatesUrl.ifBlank { prevUpdate.updatesUrl } },
                    upToDateFeedback = false,
                    download = if (resetReady) AppUpdateDownloadState() else prevUpdate.download,
                    needsInstallPermission = if (resetReady) false else prevUpdate.needsInstallPermission,
                    signingCertMismatch = computeSigningCertMismatch(winnerRel),
                )
            } else {
                val ownerStillPresent = prevUpdate.availableHostId.isBlank() ||
                    resolvedHosts.any { it.host.id == prevUpdate.availableHostId }
                val shouldClear = prevUpdate.availableRelease != null &&
                    (!ownerStillPresent || (snapshotUpdatesChanged && prevSnapshotUpdatesKey.isNotEmpty()))
                if (shouldClear) {
                    val resetReady = prevUpdate.download.phase == ProtocolConstants.UPDATE_PHASE_READY
                    prevUpdate.copy(
                        availableHostId = "",
                        availableHostName = "",
                        availableRelease = null,
                        hostedReleasesCount = totalHostedUpdates,
                        updatesDir = fallbackUpdatesDir.ifBlank { prevUpdate.updatesDir },
                        updatesUrl = fallbackUpdatesUrl.ifBlank { prevUpdate.updatesUrl },
                        download = if (resetReady) AppUpdateDownloadState() else prevUpdate.download,
                        needsInstallPermission = if (resetReady) false else prevUpdate.needsInstallPermission,
                        signingCertMismatch = false,
                    )
                } else {
                    prevUpdate.copy(
                        hostedReleasesCount = totalHostedUpdates,
                        updatesDir = fallbackUpdatesDir.ifBlank { prevUpdate.updatesDir },
                        updatesUrl = fallbackUpdatesUrl.ifBlank { prevUpdate.updatesUrl },
                        signingCertMismatch = computeSigningCertMismatch(prevUpdate.availableRelease),
                    )
                }
            }
            val mergedPeerPolicies = snap.peerPolicies.toMutableMap()
            optKeys.forEach { key ->
                cur.peerPolicies[key]?.let { mergedPeerPolicies[key] = it }
            }
            val preservedLocallyPromoted = if (locallyPromotedIds.isEmpty()) {
                emptyList()
            } else {
                cur.sessions
                    .filter { it.id in locallyPromotedIds && it.id !in snap.sessions }
                    .map { it.copy(archived = false, pinned = false) }
            }
            val finalOrderedSessions = if (preservedLocallyPromoted.isEmpty()) {
                effectiveOrderedSessions
            } else {
                (effectiveOrderedSessions + preservedLocallyPromoted).sortedWith(
                    compareByDescending<Session> { it.unreadApprovals > 0 }
                        .thenByDescending { it.status == ProtocolConstants.SESSION_RUNNING }
                        .thenByDescending { it.updatedAt },
                )
            }

            val prevActiveIds = cur.sessions.map { it.id }.filter { it.isNotBlank() }.toSet()
            val newActiveIds = finalOrderedSessions.map { it.id }.filter { it.isNotBlank() }.toSet()
            val activeSetChanged = prevActiveIds != newActiveIds

            val activeDetailSid = (cur.detailRoute as? DetailRoute.ThreadTimeline)?.sessionId
            val prevActiveDetailSession = if (!activeDetailSid.isNullOrBlank()) {
                cur.sessions.firstOrNull { it.id == activeDetailSid }
            } else {
                null
            }
            val detailSessionRemotelyRemoved = prevActiveDetailSession != null &&
                activeDetailSid !in snap.sessions &&
                activeDetailSid !in pendingReactivatingIds &&
                (prevActiveDetailSession.hostId.isBlank() ||
                    prevActiveDetailSession.hostId !in inFlightConnectingIds)
            detailRouteClearedByRemoval = detailSessionRemotelyRemoved
            val nextDetailRoute = if (detailSessionRemotelyRemoved) null else cur.detailRoute
            val effectiveDetailSid = (nextDetailRoute as? DetailRoute.ThreadTimeline)?.sessionId

            val nextArchivedSessions = if (cur.archivedSessions.isEmpty() || (newActiveIds.isEmpty() && locallyPromotedIds.isEmpty())) {
                cur.archivedSessions
            } else {
                cur.archivedSessions.filterNot { it.id in newActiveIds || it.id in locallyPromotedIds }
            }
            shouldRefreshArchived = activeSetChanged &&
                nextDetailRoute is DetailRoute.ArchivedSessions &&
                !cur.archivedSessionsLoading &&
                (cur.demoMode || liveOrConnectedHostIds.isNotEmpty())

            val mergedTimelines = snap.timelines.toMutableMap()
            val finalSessionById = finalOrderedSessions.associateBy { it.id }
            cur.timelines.forEach { (sid, prevTl) ->
                val snapTl = snap.timelines[sid]
                if (isPartial && sid in bridgeState.changedSessionIds && snapTl == null) {
                    return@forEach
                }
                if (isPartial && snapTl == null && (sid in snap.sessions || sid in pendingReactivatingIds)) {
                    mergedTimelines[sid] = prevTl
                    return@forEach
                }
                val keepOnDisconnectOrTransient = sid in snap.sessions ||
                    sid in pendingReactivatingIds ||
                    (sid == effectiveDetailSid && cur.findSession(sid)?.let { prevSess ->
                        prevSess.hostId in activeHostIds || (prevSess.hostId.isBlank() && activeHostIds.isNotEmpty())
                    } == true)
                if (keepOnDisconnectOrTransient && prevTl.hasConversationHistory()) {
                    val nextSession = snap.sessions[sid] ?: finalSessionById[sid]
                    val canPreserveError = nextSession?.status == ProtocolConstants.SESSION_ERROR
                    if (snapTl == null || snapTl.isTranscriptBlank()) {
                        mergedTimelines[sid] = if (snapTl == null) {
                            val preservedLastError = if (canPreserveError) prevTl.lastError else null
                            if (prevTl.lastError == preservedLastError) {
                                prevTl
                            } else {
                                prevTl.copy(lastError = preservedLastError)
                            }
                        } else {
                            val isEmptyPlaceholder = !snapTl.hasConversationHistory()
                            val preservedLastError = snapTl.lastError ?: if (isEmptyPlaceholder && canPreserveError) {
                                prevTl.lastError
                            } else {
                                null
                            }
                            prevTl.copy(
                                queuedTurns = snapTl.queuedTurns.ifEmpty { prevTl.queuedTurns },
                                lastError = preservedLastError,
                                peerMessages = snapTl.peerMessages.ifEmpty { prevTl.peerMessages },
                                timelineIncomplete = snapTl.timelineIncomplete || prevTl.timelineIncomplete,
                            )
                        }
                    } else if (snapTl.timelineIncomplete || (!prevTl.timelineIncomplete && sid in pendingReactivatingIds)) {
                        mergeOlderHydratedHistory(prevTl, snapTl)?.let { merged ->
                            mergedTimelines[sid] = merged
                        }
                    }
                }
            }
            if (memoryTrimmedSnapshot.isNotEmpty()) {
                val blocked = if (effectiveDetailSid.isNullOrBlank()) {
                    memoryTrimmedSnapshot
                } else {
                    memoryTrimmedSnapshot - effectiveDetailSid
                }
                for (sid in blocked) {
                    val kept = mergedTimelines[sid] ?: continue
                    if (!timelineHasHeavyContent(kept)) continue
                    if (kept.optimistic.isNotEmpty() || kept.queuedTurns.isNotEmpty()) {
                        mergedTimelines[sid] = kept.copy(
                            messages = emptyList(),
                            thoughts = emptyList(),
                            workLog = emptyList(),
                            toolCalls = emptyList(),
                            activitySummary = null,
                            turns = emptyMap(),
                        )
                    } else {
                        mergedTimelines.remove(sid)
                    }
                }
            }
            val nextDismissedSessionErrorKeys = cur.dismissedSessionErrorKeys.toMutableMap()
            if (nextDismissedSessionErrorKeys.isNotEmpty()) {
                val entries = nextDismissedSessionErrorKeys.entries.toList()
                for ((sid, dismissedKey) in entries) {
                    val tl = mergedTimelines[sid]
                    val err = tl?.lastError
                    val snapTl = snap.timelines[sid]
                    val sess = snap.sessions[sid] ?: finalSessionById[sid]
                    when {
                        err != null && sessionErrorKey(err) == dismissedKey -> {
                            mergedTimelines[sid] = tl.copy(lastError = null)
                        }
                        err != null -> {
                            nextDismissedSessionErrorKeys.remove(sid)
                        }
                        sess == null && tl == null -> {
                            nextDismissedSessionErrorKeys.remove(sid)
                        }
                        sess != null && sess.status != ProtocolConstants.SESSION_ERROR && snapTl != null -> {
                            nextDismissedSessionErrorKeys.remove(sid)
                        }
                        snapTl != null && !snapTl.isTranscriptBlank() && snapTl.lastError == null -> {
                            nextDismissedSessionErrorKeys.remove(sid)
                        }
                    }
                }
            }
            val groupsForState = if (preservedLocallyPromoted.isNotEmpty()) {
                val groupedSnap = snap.copy(
                    sessions = snap.sessions + preservedLocallyPromoted.associateBy { it.id },
                )
                SidebarGroupingFallback.sanitizeGroups(
                    SidebarGroupingFallback.groupSessions(groupedSnap, cur.groupMode, cur.sortOrder, ""),
                )
            } else if (cur.groupMode == curMode && cur.sortOrder == curSort) {
                computedGroups
            } else {
                bridgeState.precomputedGroupedSessions[cur.groupMode to cur.sortOrder]
                    ?: SidebarGroupingFallback.sanitizeGroups(
                        SidebarGroupingFallback.groupSessions(snap, cur.groupMode, cur.sortOrder, ""),
                    )
            }
            val hadSnapshotQuotas = cur.hosts.any { it.usageQuotas != null }
            val projectedQuotas = projectUsageQuotasFromHosts(resolvedHosts, cur.usageHostFilter)
            val nextUsageQuotas = when {
                projectedQuotas != null -> projectedQuotas
                hadSnapshotQuotas -> null
                else -> cur.usageQuotas
            }
            val nextUsageQuotasError = if (projectedQuotas != null) null else cur.usageQuotasError
            val nextHostScopeEntries = SidebarGroupingFallback.buildSidebarHostScopeEntries(
                hosts = resolvedHosts,
                projects = snap.projects,
                sessions = finalOrderedSessions,
                sortOrder = cur.sortOrder,
            )
            val nextSelectedHostFilterId = SidebarGroupingFallback.normalizeSidebarHostFilter(
                hostId = cur.selectedHostFilterId,
                entries = nextHostScopeEntries,
            )
            val prunedDeferredApprovalIds = if (cur.deferredApprovalIds.isEmpty()) {
                emptySet()
            } else {
                cur.deferredApprovalIds.intersect(currentApprovalIds)
            }
            val nextNonDeferredCount = allApprovals.count { it.approvalId !in prunedDeferredApprovalIds }
            val nextPeekOpen = cur.peekSheetOpen && nextNonDeferredCount > 0
            val nextPeekIndex = if (nextNonDeferredCount <= 0) {
                0
            } else {
                cur.peekIndex.coerceIn(0, nextNonDeferredCount - 1)
            }
            val activeDetailSession = effectiveDetailSid?.let { sid ->
                finalSessionById[sid] ?: nextArchivedSessions.firstOrNull { it.id == sid }
            }
            val activeDiffPriorityKeys = LinkedHashSet<String>().apply {
                activeDetailSession?.worktreeId?.takeIf { it.isNotBlank() }?.let(::add)
                effectiveDetailSid?.takeIf { it.isNotBlank() }?.let(::add)
            }
            val mergedDiffs = if (isPartial) {
                val knownWorktreeIds = HashSet<String>().apply {
                    snap.worktrees.values.forEach { wtList ->
                        wtList.forEach { wt -> if (wt.id.isNotBlank()) add(wt.id) }
                    }
                    finalOrderedSessions.forEach { s ->
                        if (s.worktreeId.isNotBlank()) add(s.worktreeId)
                    }
                    nextArchivedSessions.forEach { s ->
                        if (s.worktreeId.isNotBlank()) add(s.worktreeId)
                    }
                }
                val knownSessionIds = HashSet<String>(
                    finalSessionById.size + nextArchivedSessions.size + pendingReactivatingIds.size,
                ).apply {
                    addAll(finalSessionById.keys)
                    nextArchivedSessions.forEach { add(it.id) }
                    addAll(pendingReactivatingIds)
                }
                mergePartialDiffs(
                    previousDiffs = cur.diffs,
                    incomingDiffs = snap.diffs,
                    knownWorktreeIds = knownWorktreeIds,
                    knownSessionIds = knownSessionIds,
                    priorityKeys = activeDiffPriorityKeys,
                    maxCarriedPatchBytes = MAX_RETAINED_DIFF_PATCH_BYTES,
                    changedSessionIds = bridgeState.changedSessionIds,
                    sessionWorktreeById = buildSessionWorktreeById(finalOrderedSessions, nextArchivedSessions),
                )
            } else {
                mergeBoundedDiffs(
                    previousDiffs = cur.diffs,
                    incomingDiffs = snap.diffs,
                    priorityKeys = activeDiffPriorityKeys,
                    maxCarriedPatchBytes = MAX_RETAINED_DIFF_PATCH_BYTES,
                )
            }
            val activeWorktreeFileKeys = HashSet<String>().apply {
                snap.worktrees.values.forEach { wtList ->
                    wtList.forEach { wt ->
                        if (wt.id.isNotBlank()) add(wt.id)
                    }
                }
                finalOrderedSessions.forEach { s ->
                    if (s.worktreeId.isNotBlank()) add(s.worktreeId)
                    if (s.projectId.isNotBlank()) add("project:${s.projectId}")
                }
                snap.projects.forEach { p ->
                    if (p.id.isNotBlank()) add("project:${p.id}")
                }
            }
            val mergedWorktreeFiles = if (snap.worktreeFiles.isNotEmpty()) {
                snap.worktreeFiles
            } else if (cur.worktreeFiles.isEmpty()) {
                emptyMap()
            } else {
                var bounded: Map<String, List<String>> = emptyMap()
                for ((k, files) in cur.worktreeFiles) {
                    if (k in activeWorktreeFileKeys) {
                        bounded = putBoundedMapEntry(bounded, k, files, MAX_CACHED_WORKTREE_FILES_MAPS)
                    }
                }
                bounded
            }

            val allHostsLiveAndHydrated = resolvedHosts.isNotEmpty() &&
                inFlightConnectingIds.isEmpty() &&
                resolvedHosts.all { (it.isLive && !it.hydrating) || isDemo }
            val liveHydratedHostIds = resolvedHosts
                .filter { ((it.isLive && !it.hydrating) || isDemo) && it.host.id !in inFlightConnectingIds }
                .mapTo(HashSet()) { it.host.id }
            val archivedIds = nextArchivedSessions.mapTo(HashSet()) { it.id }
            val liveOrArchivedSessionIds = HashSet<String>(
                finalSessionById.size + archivedIds.size + pendingReactivatingIds.size,
            ).apply {
                addAll(finalSessionById.keys)
                addAll(archivedIds)
                addAll(pendingReactivatingIds)
            }
            val prevSessionsById = cur.sessions.associateBy { it.id }
            fun isSessionPrunable(sid: String): Boolean {
                if (sid == effectiveDetailSid) return false
                if (sid in liveOrArchivedSessionIds) return false
                val prevSess = prevSessionsById[sid]
                if (prevSess != null) {
                    return prevSess.hostId.isBlank() || prevSess.hostId in liveHydratedHostIds
                }
                return !isDemo && allHostsLiveAndHydrated
            }
            val nextNonPlanAccessModeBySession = if (cur.nonPlanAccessModeBySession.isEmpty()) {
                cur.nonPlanAccessModeBySession
            } else {
                cur.nonPlanAccessModeBySession.filterKeys { !isSessionPrunable(it) }
            }
            val nextPendingAnnotationsBySession = if (cur.pendingAnnotationsBySession.isEmpty()) {
                cur.pendingAnnotationsBySession
            } else {
                cur.pendingAnnotationsBySession.filterKeys { !isSessionPrunable(it) }
            }
            val nextSessionDrafts = if (cur.sessionDrafts.isEmpty()) {
                cur.sessionDrafts
            } else {
                cur.sessionDrafts.filterKeys { !isSessionPrunable(it) }
            }
            val nextDraftDiscardSeqBySession = if (cur.draftDiscardSeqBySession.isEmpty()) {
                cur.draftDiscardSeqBySession
            } else {
                cur.draftDiscardSeqBySession.filterKeys { !isSessionPrunable(it) }
            }

            cur.copy(
                hosts = resolvedHosts,
                projects = snap.projects,
                worktrees = snap.worktrees,
                branches = snap.branches,
                worktreeFiles = mergedWorktreeFiles,
                sessions = finalOrderedSessions,
                selectedHostFilterId = nextSelectedHostFilterId,
                archivedSessions = nextArchivedSessions,
                detailRoute = nextDetailRoute,
                groupedSessions = groupsForState,
                sessionCommands = if (isPartial) cur.sessionCommands else snap.sessionCommands,
                timelines = mergedTimelines,
                dismissedSessionErrorKeys = nextDismissedSessionErrorKeys,
                sessionDrafts = nextSessionDrafts,
                draftDiscardSeqBySession = nextDraftDiscardSeqBySession,
                nonPlanAccessModeBySession = nextNonPlanAccessModeBySession,
                pendingAnnotationsBySession = nextPendingAnnotationsBySession,
                diffs = mergedDiffs,
                plans = snap.plans,
                digests = if (isPartial) {
                    mergePartialDigests(
                        cur.digests,
                        bridgeState.digests,
                        snap,
                        bridgeState.changedSessionIds,
                    )
                } else {
                    bridgeState.digests
                },
                approvals = allApprovals,
                deferredApprovalIds = prunedDeferredApprovalIds,
                peekSheetOpen = nextPeekOpen,
                peekIndex = nextPeekIndex,
                peerOverlaps = snap.peerOverlaps,
                peerPresences = snap.peerPresences,
                peerPolicies = mergedPeerPolicies,
                schemaVersion = bridgeState.schemaVersion,
                liveActivitySnapshot = liveSnap,
                usageQuotas = nextUsageQuotas,
                usageQuotasError = nextUsageQuotasError,
                appUpdate = nextAppUpdate,
                retryingHostAttempts = retryAttemptsSnapshot,
                connectionFailedHostIds = failedHostIdsSnapshot,
            )
        }
        val postSnapshotUiState = _uiState.value
        run {
            val postHosts = postSnapshotUiState.hosts
            val postAllHostsLiveAndHydrated = postHosts.isNotEmpty() &&
                inFlightConnectingIds.isEmpty() &&
                postHosts.all { (it.isLive && !it.hydrating) || isDemo }
            val postLiveHydratedHostIds = postHosts
                .filter { ((it.isLive && !it.hydrating) || isDemo) && it.host.id !in inFlightConnectingIds }
                .mapTo(HashSet()) { it.host.id }
            val postLiveOrArchivedIds = HashSet<String>().apply {
                postSnapshotUiState.sessions.forEach { add(it.id) }
                postSnapshotUiState.archivedSessions.forEach { add(it.id) }
                addAll(pendingReactivatingIds)
            }
            val prevSessionsByIdBefore = uiBeforeSnapshotUpdate.sessions.associateBy { it.id }
            val prunableTransientIds = buildSet {
                val candidates = attentionPingHistoryBySession.keys + chattyOfferShownAtBySession.keys
                for (sid in candidates) {
                    if (sid in postLiveOrArchivedIds) continue
                    val prevSess = prevSessionsByIdBefore[sid]
                    val prunable = if (prevSess != null) {
                        prevSess.hostId.isBlank() || prevSess.hostId in postLiveHydratedHostIds
                    } else {
                        !isDemo && postAllHostsLiveAndHydrated
                    }
                    if (prunable) add(sid)
                }
            }
            prunableTransientIds.forEach { sid ->
                attentionPingHistoryBySession.remove(sid)
                chattyOfferShownAtBySession.remove(sid)
            }
        }
        val prunedDraftKeys = uiBeforeSnapshotUpdate.sessionDrafts.keys - postSnapshotUiState.sessionDrafts.keys
        if (prunedDraftKeys.isNotEmpty()) {
            schedulePersistComposerDrafts(postSnapshotUiState)
        }
        lastSnapshotUpdatesKey = latestSnapshotUpdatesKey
        if (autoReconnectTargets.isNotEmpty()) {
            val client = activeClient
            if (client != null) {
                autoReconnectTargets.forEach { (hid, seedErr) ->
                    launchHostConnectWithRetry(
                        client = client,
                        hostId = hid,
                        isReconnect = true,
                        seedError = seedErr,
                    )
                }
            }
        }
        autoClearUnreadSessionIds.forEach { sid ->
            setSessionUnread(sid, false)
        }
        if (pingedBackgroundSessions.isNotEmpty()) {
            val chattyEnabled = _uiState.value.chattyMuteSuggestionEnabled
            pingedBackgroundSessions.forEach { (sid, sessionLabel) ->
                val (pruned, shouldOfferMute) = recordAttentionPing(
                    historyMs = attentionPingHistoryBySession[sid].orEmpty(),
                    nowMs = nowMs,
                )
                attentionPingHistoryBySession[sid] = pruned
                if (shouldOfferMute && chattyEnabled) {
                    val lastOfferedAt = chattyOfferShownAtBySession[sid] ?: 0L
                    if (lastOfferedAt <= 0L || nowMs - lastOfferedAt >= ATTENTION_CHATTY_WINDOW_MS) {
                        chattyOfferShownAtBySession[sid] = nowMs
                        showToast(
                            title = UiMessageSpec.StringKeySpec(SkeinStr.notify_chatty_title, listOf(sessionLabel)),
                            body = UiMessageSpec.StringKeySpec(SkeinStr.notify_chatty_body),
                            tone = SkeinToastTone.INFO,
                            key = "chatty-mute:$sid",
                            action = SkeinToastAction(
                                label = UiMessageSpec.StringKeySpec(SkeinStr.notify_chatty_mute_action),
                                onClick = { setSessionMuted(sid, true) },
                            ),
                        )
                    }
                }
            }
        }
        if (newUnmutedApprovalsForPeek.isNotEmpty() && _uiState.value.autoSummonPeek) {
            scheduleAutoSummonPeekIfEligible()
        }
        evaluateWaitingEscalations(
            nowMs = nowMs,
            isBaseline = !wasSeenInitialSnapshot,
            baselinedHostIds = baselinedHostsBefore,
        )
        val postState = _uiState.value
        if (!postState.demoMode) {
            val openSid = (postState.detailRoute as? DetailRoute.ThreadTimeline)?.sessionId
            if (!openSid.isNullOrBlank()) {
                unmarkMemoryTrimmed(openSid)
                val openTl = postState.timelines[openSid]
                val openSess = postState.findSession(openSid)
                val openHostState = postState.resolveHostState(openSess?.hostId.orEmpty())
                if (openHostState != null && openHostState.host.id.isNotBlank() && openHostState.isLive) {
                    val hostEnteredLive = openHostState.host.id in enteredLiveHostIds
                    val timelineBecameIncomplete = openTl?.timelineIncomplete == true &&
                        prevTimelines[openSid]?.timelineIncomplete != true
                    val newlyEnteredActiveSessions = openSid in snap.sessions &&
                        openSid !in prevSnapSessionIds
                    val needsHydration = openTl == null || !openTl.hasConversationHistory() || openTl.timelineIncomplete
                    if (needsHydration && (hostEnteredLive || timelineBecameIncomplete || newlyEnteredActiveSessions)) {
                        hydrateSessionTimeline(openHostState.host.id, openSid)
                    }
                }
            }
        }
        if (newlyLiveHostIds.isNotEmpty()) {
            if (isUsageScreenVisible(postState)) {
                refreshUsage(forcePricing = false, silent = postState.usageSummary != null)
                if (isUsageQuotasDrawerVisible(postState)) {
                    refreshUsageQuotas(forceRefresh = false, silent = postState.usageQuotas != null)
                }
                syncUsageAutoRefreshTicker(reset = true)
            }
            refreshArchivedSessions()
        } else if (shouldRefreshArchived) {
            refreshArchivedSessions()
        }
        if (detailRouteClearedByRemoval) {
            syncNotificationForegroundPolicy()
            syncUsageAutoRefreshTicker()
        }
        if (enteredLiveHostIds.isNotEmpty()) {
            mapLock.withLock {
                enteredLiveHostIds.forEach { hid ->
                    lastRegisteredPushSignatureByHost.remove(hid)
                }
            }
            enteredLiveHostIds.forEach { hid ->
                syncPushRegistrationForHost(hid, forceStatusRefresh = true)
            }
        }
        forwardLiveActivity(liveSnap)
        syncBackgroundKeepAlive()
    }

    private fun syncBackgroundKeepAlive() {
        val state = _uiState.value
        val (manualIds, failedIds) = mapLock.withLock {
            manualDisconnectHostIds.toSet() to connectionFailedHostIdSet.toSet()
        }
        val targetHosts = state.hosts.filter { hs ->
            val hid = hs.host.id.trim()
            hid.isNotEmpty() && hid !in manualIds
        }
        val enabled = !state.demoMode &&
            targetHosts.isNotEmpty() &&
            (state.notificationPrefs.enabled || state.liveUpdatesEnabled)
        val next = BackgroundKeepAliveState(
            enabled = enabled,
            liveHostCount = targetHosts.count { it.isLive },
            totalHostCount = targetHosts.size,
            reconnecting = targetHosts.any { it.isConnectingOrSyncing || it.host.id in failedIds },
            liveActivityActive = state.liveUpdatesEnabled && state.liveActivitySnapshot.active,
            locale = resolveEffectiveLocaleTag(state.language.tag),
        )
        if (next != lastKeepAliveState) {
            lastKeepAliveState = next
            runCatching { backgroundKeepAliveBridge.sync(next) }
        }
    }

    private fun syncNotificationForegroundPolicy() {
        val state = _uiState.value
        val activeSid = (state.detailRoute as? DetailRoute.ThreadTimeline)?.sessionId.orEmpty()
        runCatching {
            notificationBridge.updateForegroundPolicy(
                onlyWhenBackground = state.notificationPrefs.onlyWhenBackground,
                activeSessionId = activeSid,
            )
        }
    }

    private fun dispatchSystemNotification(
        event: MobileNotificationEvent,
        viewedSessionId: String?,
    ) {
        val prefs = _uiState.value.notificationPrefs
        if (!prefs.isEnabledFor(event.kind)) return
        if (event.kind == MobileNotificationKind.DONE &&
            shouldSuppressDoneInSight(
                viewingThread = event.sessionId.isNotBlank() && viewedSessionId != null && viewedSessionId == event.sessionId,
                appFocused = appInForeground,
                doneInSightQuiet = _uiState.value.doneInSightQuiet,
            )
        ) {
            return
        }
        if (event.kind != MobileNotificationKind.SECURITY_ALERT) {
            if (appInForeground && prefs.onlyWhenBackground) return
            if (appInForeground &&
                event.sessionId.isNotBlank() &&
                viewedSessionId != null &&
                viewedSessionId == event.sessionId
            ) {
                return
            }
        }
        runCatching { notificationBridge.notify(event) }
    }

    private fun syncPushRegistrationAllHosts(
        unregisterWhenDisabled: Boolean = false,
        forceStatusRefresh: Boolean = false,
    ) {
        val liveHostIds = _uiState.value.hosts
            .filter { it.isLive && it.host.id.isNotBlank() }
            .map { it.host.id }
            .distinct()
        liveHostIds.forEach { hid ->
            syncPushRegistrationForHost(
                hostId = hid,
                unregisterWhenDisabled = unregisterWhenDisabled,
                forceStatusRefresh = forceStatusRefresh,
            )
        }
    }

    private fun syncPushRegistrationForHost(
        hostId: String,
        unregisterWhenDisabled: Boolean = false,
        forceStatusRefresh: Boolean = false,
    ) {
        val trimmedHostId = hostId.trim()
        if (trimmedHostId.isEmpty()) return
        val client = activeClient ?: return
        val state = _uiState.value
        val hostLive = state.hosts.any { it.host.id == trimmedHostId && it.isLive }
        if (!hostLive) return

        val prefs = state.notificationPrefs
        val tokens = state.pushTokens

        if (!prefs.remotePushEnabled) {
            val hadRegistration = mapLock.withLock {
                inFlightPushSignatureByHost.remove(trimmedHostId)
                lastRegisteredPushSignatureByHost.remove(trimmedHostId) != null
            }
            if (unregisterWhenDisabled || hadRegistration) {
                val deviceId = preferences.getOrCreateDeviceId()
                vmScope.launch {
                    runCatching { client.unregisterPushDevice(trimmedHostId, deviceId) }
                    if (activeClient === client) {
                        fetchPushStatusForHost(client, trimmedHostId)
                    }
                }
            } else if (forceStatusRefresh) {
                vmScope.launch {
                    fetchPushStatusForHost(client, trimmedHostId)
                }
            }
            return
        }

        val platform = tokens.platform.trim().lowercase()
        if (!tokens.hasAnyToken || platform.isEmpty()) {
            if (forceStatusRefresh) {
                vmScope.launch {
                    fetchPushStatusForHost(client, trimmedHostId)
                }
            }
            return
        }

        val effectiveLocale = resolveEffectiveLocaleTag(state.language.tag)
        val resolvedLiveActivityToken = when {
            tokens.liveActivityToken.isNotBlank() -> tokens.liveActivityToken.trim()
            platform == ProtocolConstants.PUSH_PLATFORM_APNS && tokens.liveActivityTokenCleared -> "-"
            else -> ""
        }
        val params = RegisterPushDeviceParamsDto(
            deviceId = preferences.getOrCreateDeviceId(),
            platform = platform,
            token = tokens.alertToken.trim(),
            liveActivityToken = resolvedLiveActivityToken,
            liveActivityStartToken = tokens.liveActivityStartToken.trim(),
            environment = tokens.environment.trim().lowercase().ifEmpty { ProtocolConstants.PUSH_ENV_PRODUCTION },
            topic = tokens.topic.trim(),
            locale = effectiveLocale,
            prefs = prefs.toPushPreferences(state.liveUpdatesEnabled),
        )
        val signature = ProtocolJson.encodeToString(RegisterPushDeviceParamsDto.serializer(), params)
        val shouldRegister = mapLock.withLock {
            if (lastRegisteredPushSignatureByHost[trimmedHostId] == signature ||
                inFlightPushSignatureByHost[trimmedHostId] == signature
            ) {
                false
            } else {
                inFlightPushSignatureByHost[trimmedHostId] = signature
                true
            }
        }
        if (!shouldRegister) {
            if (forceStatusRefresh) {
                vmScope.launch {
                    fetchPushStatusForHost(client, trimmedHostId)
                }
            }
            return
        }

        vmScope.launch {
            try {
                val res = client.registerPushDevice(trimmedHostId, params)
                if (activeClient !== client) return@launch
                res.onSuccess {
                    mapLock.withLock {
                        lastRegisteredPushSignatureByHost[trimmedHostId] = signature
                    }
                    fetchPushStatusForHost(client, trimmedHostId)
                }.onFailure {
                    if (forceStatusRefresh) {
                        fetchPushStatusForHost(client, trimmedHostId)
                    }
                }
            } finally {
                mapLock.withLock {
                    if (inFlightPushSignatureByHost[trimmedHostId] == signature) {
                        inFlightPushSignatureByHost.remove(trimmedHostId)
                    }
                }
            }
        }
    }

    private suspend fun fetchPushStatusForHost(client: SkeinMobileClient, hostId: String) {
        if (activeClient !== client || hostId.isBlank()) return
        client.getPushStatus(hostId).onSuccess { status ->
            if (activeClient !== client) return@onSuccess
            _uiState.update { cur ->
                cur.copy(pushStatusByHost = cur.pushStatusByHost + (hostId to status))
            }
        }
    }

    private fun summarizeApprovalForNotification(req: ApprovalRequest): String {
        val raw = req.questions.firstOrNull()?.question?.trim().orEmpty()
            .ifBlank { req.title.trim() }
            .ifBlank { req.command.trim() }
            .ifBlank { req.filePath.trim() }
            .ifBlank { req.message.trim() }
        return summarizeTextSnippet(raw, maxChars = 120)
    }

    private fun summarizeTextSnippet(raw: String, maxChars: Int = 140): String {
        val cleaned = raw.replace("\r\n", "\n")
            .lineSequence()
            .map { it.trim() }
            .firstOrNull { it.isNotEmpty() }
            ?.replace(autoTitleWhitespaceRegex, " ")
            .orEmpty()
        if (cleaned.length <= maxChars) return cleaned
        return cleaned.take((maxChars - 1).coerceAtLeast(1)).trimEnd() + "…"
    }

    private fun forwardLiveActivity(snapshot: LiveActivitySnapshotDto) {
        val state = _uiState.value
        if (!state.liveUpdatesEnabled) {
            if (wasLiveActivityActive) {
                wasLiveActivityActive = false
                runCatching { liveActivityBridge.end() }
            }
            lastForwardedLiveSnapshot = null
            lastForwardedLiveThemeId = null
            lastForwardedLiveLocale = null
            return
        }
        val effLocale = resolveEffectiveLocaleTag(state.language.tag)
        if (snapshot.active) {
            if (wasLiveActivityActive &&
                snapshot == lastForwardedLiveSnapshot &&
                state.theme.id == lastForwardedLiveThemeId &&
                effLocale == lastForwardedLiveLocale
            ) {
                return
            }
            wasLiveActivityActive = true
            lastForwardedLiveSnapshot = snapshot
            lastForwardedLiveThemeId = state.theme.id
            lastForwardedLiveLocale = effLocale
            runCatching { liveActivityBridge.sync(snapshot, state.theme.id, effLocale) }
        } else if (wasLiveActivityActive) {
            wasLiveActivityActive = false
            lastForwardedLiveSnapshot = null
            lastForwardedLiveThemeId = null
            lastForwardedLiveLocale = null
            runCatching { liveActivityBridge.end(snapshot, state.theme.id, effLocale) }
        }
    }

    private fun flushHostSeq(hostId: String, force: Boolean) {
        if (_uiState.value.demoMode || hostId.isBlank()) return
        val hs = _uiState.value.hosts.firstOrNull { it.host.id == hostId } ?: return
        val seq = hs.syncLocalSeq
        val shouldPersist = mapLock.withLock {
            val prev = lastPersistedSeqByHost[hostId] ?: 0L
            if (seq > prev || (force && seq > 0L && seq != prev)) {
                lastPersistedSeqByHost[hostId] = seq
                lastSeqFlushMsByHost[hostId] = nowMsProvider()
                true
            } else {
                false
            }
        }
        if (shouldPersist) {
            runCatching { tokenStore.updateHostSeq(hostId, seq) }
        }
    }

    private fun flushAllHostSeqs(force: Boolean) {
        if (_uiState.value.demoMode) return
        _uiState.value.hosts.forEach { hs ->
            flushHostSeq(hs.host.id, force)
        }
    }

    private fun startInviteCountdownTicker(expiresAtEpochMs: Long) {
        inviteCountdownJob?.cancel()
        inviteCountdownJob = vmScope.launch {
            while (isActive) {
                delay(1000L)
                if (_uiState.value.activePairInvite == null) break
                val rem = computeRemainingSeconds(expiresAtEpochMs, nowMsProvider())
                _uiState.update { it.copy(pairInviteRemainingSec = rem) }
                if (rem <= 0L) break
            }
        }
    }

    private fun extractConflictFilesFromJson(raw: String): List<String> {
        return runCatching {
            val obj = ProtocolJson.parseToJsonElement(raw) as? JsonObject
                ?: return@runCatching emptyList()
            val arr = obj["conflicts"] as? JsonArray
                ?: obj["conflict_files"] as? JsonArray
                ?: return@runCatching emptyList()
            arr.mapNotNull { (it as? JsonPrimitive)?.contentOrNull?.trim()?.takeIf { s -> s.isNotEmpty() } }
        }.getOrDefault(emptyList())
    }

    private fun extractConflictFilesFromErrorMessage(message: String): List<String> {
        if (message.isBlank()) return emptyList()
        val braceIdx = message.indexOf('{')
        if (braceIdx >= 0) {
            val jsonPart = message.substring(braceIdx)
            val fromJson = extractConflictFilesFromJson(jsonPart)
            if (fromJson.isNotEmpty()) return fromJson
        }
        val marker = Regex("""conflicts?\s*[:=]\s*\[?([^\]\n]+)]?""", RegexOption.IGNORE_CASE)
        val match = marker.find(message) ?: return emptyList()
        return match.groupValues[1]
            .split(',', ';')
            .map { it.trim().removeSurrounding("\"").removeSurrounding("'") }
            .filter { it.isNotEmpty() }
    }

    private fun startCountdownTicker() {
        countdownJob?.cancel()
        countdownJob = vmScope.launch {
            while (isActive) {
                delay(1000L)
                val draft = _uiState.value.pairingDraft
                if (draft.previewBundle == null || draft.expiresAtEpochMs <= 0L) {
                    break
                }
                val rem = computeRemainingSeconds(draft.expiresAtEpochMs, nowMsProvider())
                val expired = rem <= 0L
                _uiState.update {
                    it.copy(
                        pairingDraft = it.pairingDraft.copy(
                            remainingSeconds = rem,
                            isExpired = expired,
                        ),
                    )
                }
                if (expired) {
                    break
                }
            }
        }
    }

    companion object {
        private const val SEQ_FLUSH_INTERVAL_MS = 5_000L
        private const val MAX_PTY_CHUNKS = 512
        internal const val APP_UPDATE_POLL_INTERVAL_MS = 150L
        internal const val USAGE_AUTO_REFRESH_INTERVAL_MS = 120_000L
        internal const val MAX_CONNECT_RETRIES = 5
        internal const val FOREGROUND_DIAL_PROTECT_MS = 2_500L
        private const val NETWORK_RESUME_MIN_INTERVAL_MS = 500L
        internal const val SUPERSEDED_DIAL_WAIT_MS = 12_000L
        internal val DEFAULT_CONNECT_RETRY_DELAYS_MS: LongArray =
            longArrayOf(300L, 800L, 1_200L, 1_600L, 2_000L)

        internal fun hostFailedToastKey(hostId: String): String = "host-connect-failed:$hostId"

        internal fun isSupersededDialCancellation(err: Throwable?): Boolean {
            if (err == null) return false
            if (err is CancellationException) return true
            var cur: Throwable? = err
            var depth = 0
            while (cur != null && depth < 6) {
                val msg = cur.message?.lowercase().orEmpty()
                if (msg.contains("context canceled") || msg.contains("context cancelled")) {
                    return true
                }
                cur = cur.cause
                depth++
            }
            return false
        }

        internal fun isSecurityErrorCode(errorCode: String?): Boolean =
            errorCode == ProtocolConstants.ERR_CERT_FINGERPRINT_MISMATCH ||
                errorCode == ProtocolConstants.ERR_RELAY_E2EE_AUTH_FAILED

        private data class Quad<A, B, C, D>(val first: A, val second: B, val third: C, val fourth: D)

        internal fun connectingPhaseForMode(mode: String): String = when (mode.trim().lowercase()) {
            ProtocolConstants.TRANSPORT_WSS -> ProtocolConstants.PHASE_CONNECTING_WSS
            ProtocolConstants.TRANSPORT_SSH -> ProtocolConstants.PHASE_CONNECTING_SSH
            ProtocolConstants.TRANSPORT_RELAY -> ProtocolConstants.PHASE_FALLBACK_RELAY
            else -> ProtocolConstants.PHASE_CONNECTING_LOCAL
        }

        internal fun isConnectingPhase(phase: String): Boolean =
            phase == ProtocolConstants.PHASE_CONNECTING_LOCAL ||
                phase == ProtocolConstants.PHASE_CONNECTING_SSH ||
                phase == ProtocolConstants.PHASE_CONNECTING_WSS ||
                phase == ProtocolConstants.PHASE_FALLBACK_RELAY

        internal fun sessionErrorKey(payload: SessionErrorPayload): String =
            "${payload.error.errorCode.trim().ifBlank { payload.error.code.toString() }}|${payload.error.message.trim()}"

        private fun SessionTimeline.hasConversationHistory(): Boolean =
            messages.isNotEmpty() ||
                thoughts.isNotEmpty() ||
                toolCalls.isNotEmpty() ||
                workLog.isNotEmpty() ||
                activitySummary?.hasActivity == true

        private fun SessionTimeline.isTranscriptBlank(): Boolean =
            !hasConversationHistory() && optimistic.isEmpty()

        internal fun mergeOlderHydratedHistory(
            prevTl: SessionTimeline,
            snapTl: SessionTimeline,
        ): SessionTimeline? {
            val snapMsgIds = HashSet<String>(snapTl.messages.size)
            val snapClientMsgIds = HashSet<String>(snapTl.messages.size)
            var minSnapPositiveSeq: Long? = null
            for (m in snapTl.messages) {
                if (m.id.isNotBlank()) snapMsgIds.add(m.id)
                if (m.clientMsgId.isNotBlank()) snapClientMsgIds.add(m.clientMsgId)
                if (m.seq > 0L && (minSnapPositiveSeq == null || m.seq < minSnapPositiveSeq)) {
                    minSnapPositiveSeq = m.seq
                }
            }
            if (snapTl.messages.isEmpty() && snapTl.optimistic.isEmpty()) {
                return null
            }

            val seenMsgIds = HashSet<String>(prevTl.messages.size)
            val seenClientMsgIds = HashSet<String>(prevTl.messages.size)
            var snapMsgSet: HashSet<TimelineMessage>? = null
            var seenBlankMsgs: HashSet<TimelineMessage>? = null
            val olderMessages = ArrayList<TimelineMessage>()
            for (m in prevTl.messages) {
                if (m.id.isNotBlank() && (m.id in snapMsgIds || !seenMsgIds.add(m.id))) continue
                if (m.clientMsgId.isNotBlank() && (m.clientMsgId in snapClientMsgIds || !seenClientMsgIds.add(m.clientMsgId))) continue
                if (m.id.isBlank() && m.clientMsgId.isBlank()) {
                    val existing = snapMsgSet ?: snapTl.messages.toHashSet().also { snapMsgSet = it }
                    val seen = seenBlankMsgs ?: HashSet<TimelineMessage>().also { seenBlankMsgs = it }
                    if (m in existing || !seen.add(m)) continue
                }
                val isOlder = minSnapPositiveSeq == null || m.seq <= 0L || m.seq < minSnapPositiveSeq
                if (isOlder) {
                    olderMessages.add(m)
                }
            }
            if (olderMessages.isEmpty()) {
                return null
            }

            val snapThoughtIds = snapTl.thoughts.mapNotNullTo(HashSet()) { it.thoughtId.takeIf(String::isNotBlank) }
            val seenThoughtIds = HashSet<String>(prevTl.thoughts.size)
            var snapThoughtSet: HashSet<ThoughtBlock>? = null
            var seenBlankThoughts: HashSet<ThoughtBlock>? = null
            val olderThoughts = prevTl.thoughts.filter { t ->
                val notDuplicate = if (t.thoughtId.isNotBlank()) {
                    t.thoughtId !in snapThoughtIds && seenThoughtIds.add(t.thoughtId)
                } else {
                    val existing = snapThoughtSet ?: snapTl.thoughts.toHashSet().also { snapThoughtSet = it }
                    val seen = seenBlankThoughts ?: HashSet<ThoughtBlock>().also { seenBlankThoughts = it }
                    t !in existing && seen.add(t)
                }
                val isOlder = minSnapPositiveSeq == null || t.seq <= 0L || t.seq < minSnapPositiveSeq
                notDuplicate && isOlder
            }

            val snapToolIds = snapTl.toolCalls.mapNotNullTo(HashSet()) { it.toolCallId.takeIf(String::isNotBlank) }
            val seenToolIds = HashSet<String>(prevTl.toolCalls.size)
            var snapToolSet: HashSet<ToolCallState>? = null
            var seenBlankTools: HashSet<ToolCallState>? = null
            val olderToolCalls = prevTl.toolCalls.filter { tc ->
                val notDuplicate = if (tc.toolCallId.isNotBlank()) {
                    tc.toolCallId !in snapToolIds && seenToolIds.add(tc.toolCallId)
                } else {
                    val existing = snapToolSet ?: snapTl.toolCalls.toHashSet().also { snapToolSet = it }
                    val seen = seenBlankTools ?: HashSet<ToolCallState>().also { seenBlankTools = it }
                    tc !in existing && seen.add(tc)
                }
                val isOlder = minSnapPositiveSeq == null || tc.seq <= 0L || tc.seq < minSnapPositiveSeq
                notDuplicate && isOlder
            }

            val snapWorkLogIds = snapTl.workLog.mapNotNullTo(HashSet()) { it.entryId.takeIf(String::isNotBlank) }
            val olderTurnIds = olderMessages.mapNotNullTo(HashSet()) { it.turnId.trim().takeIf(String::isNotEmpty) }
            val snapTurnIds = snapTl.messages.mapNotNullTo(HashSet()) { it.turnId.trim().takeIf(String::isNotEmpty) }
            val seenWorkLogIds = HashSet<String>(prevTl.workLog.size)
            var snapWorkLogSet: HashSet<WorkLogPayload>? = null
            var seenBlankWorkLogs: HashSet<WorkLogPayload>? = null
            val olderWorkLogs = prevTl.workLog.filter { wl ->
                val notDuplicate = if (wl.entryId.isNotBlank()) {
                    wl.entryId !in snapWorkLogIds && seenWorkLogIds.add(wl.entryId)
                } else {
                    val existing = snapWorkLogSet ?: snapTl.workLog.toHashSet().also { snapWorkLogSet = it }
                    val seen = seenBlankWorkLogs ?: HashSet<WorkLogPayload>().also { seenBlankWorkLogs = it }
                    wl !in existing && seen.add(wl)
                }
                val tid = wl.turnId.trim()
                val belongsToOlderTurn = tid.isEmpty() || tid in olderTurnIds || tid !in snapTurnIds
                notDuplicate && belongsToOlderTurn
            }

            val mergedActivitySummary = mergeOlderActivitySummary(
                prevSummary = prevTl.activitySummary,
                snapTl = snapTl,
                minSnapMsgPositiveSeq = minSnapPositiveSeq,
                olderTurnIds = olderTurnIds,
                snapTurnIds = snapTurnIds,
                olderToolCalls = olderToolCalls,
                olderWorkLogs = olderWorkLogs,
            )

            return snapTl.copy(
                messages = olderMessages + snapTl.messages,
                thoughts = olderThoughts + snapTl.thoughts,
                toolCalls = olderToolCalls + snapTl.toolCalls,
                workLog = olderWorkLogs + snapTl.workLog,
                turns = if (prevTl.turns.isEmpty()) snapTl.turns else prevTl.turns + snapTl.turns,
                activitySummary = mergedActivitySummary,
                timelineIncomplete = snapTl.timelineIncomplete,
            )
        }

        private fun mergeOlderActivitySummary(
            prevSummary: ActivitySummary?,
            snapTl: SessionTimeline,
            minSnapMsgPositiveSeq: Long?,
            olderTurnIds: Set<String>,
            snapTurnIds: Set<String>,
            olderToolCalls: List<ToolCallState>,
            olderWorkLogs: List<WorkLogPayload>,
        ): ActivitySummary? {
            val hasPrevCanonical = prevSummary != null && prevSummary.items.isNotEmpty()
            val hasSnapCanonical = snapTl.activitySummary != null && snapTl.activitySummary.items.isNotEmpty()
            if (!hasPrevCanonical) {
                if (!hasSnapCanonical || (olderToolCalls.isEmpty() && olderWorkLogs.isEmpty())) {
                    return snapTl.activitySummary ?: prevSummary
                }
                val snapItems = snapTl.activitySummary!!.items
                val snapItemIds = snapItems.mapNotNullTo(HashSet(snapItems.size)) {
                    it.id.trim().takeIf(String::isNotEmpty)
                }
                var snapItemSet: HashSet<ActivityItem>? = null
                var seenBlankItems: HashSet<ActivityItem>? = null
                val synthesizedOlder = ActivitySummaryFallback.summarize(olderToolCalls, olderWorkLogs).items
                val seenOlderItemIds = HashSet<String>(synthesizedOlder.size)
                val olderItems = ArrayList<ActivityItem>(synthesizedOlder.size)
                for (item in synthesizedOlder) {
                    val cleanId = item.id.trim()
                    val notDuplicate = if (cleanId.isNotEmpty()) {
                        cleanId !in snapItemIds && seenOlderItemIds.add(cleanId)
                    } else {
                        val existing = snapItemSet ?: snapItems.toHashSet().also { snapItemSet = it }
                        val seen = seenBlankItems ?: HashSet<ActivityItem>().also { seenBlankItems = it }
                        item !in existing && seen.add(item)
                    }
                    if (notDuplicate) {
                        olderItems.add(item)
                    }
                }
                return if (olderItems.isEmpty()) {
                    snapTl.activitySummary
                } else {
                    ActivitySummaryFallback.fromItems(olderItems + snapItems)
                }
            }

            val prevItems = prevSummary!!.items
            val snapItems = when {
                hasSnapCanonical -> snapTl.activitySummary!!.items
                snapTl.toolCalls.isNotEmpty() || snapTl.workLog.isNotEmpty() ->
                    ActivitySummaryFallback.summarize(snapTl.toolCalls, snapTl.workLog).items
                else -> emptyList()
            }

            val snapItemIds = HashSet<String>(snapItems.size)
            val snapActivityTurnIds = HashSet<String>(snapItems.size)
            var minSnapSeq = minSnapMsgPositiveSeq ?: Long.MAX_VALUE
            for (item in snapItems) {
                val id = item.id.trim()
                if (id.isNotEmpty()) snapItemIds.add(id)
                val tid = item.turnId.trim()
                if (tid.isNotEmpty()) snapActivityTurnIds.add(tid)
                if (item.seq > 0L && item.seq < minSnapSeq) {
                    minSnapSeq = item.seq
                }
            }

            val olderRawIds = HashSet<String>(olderToolCalls.size + olderWorkLogs.size)
            for (tc in olderToolCalls) {
                val id = tc.toolCallId.trim()
                if (id.isNotEmpty()) olderRawIds.add(id)
            }
            for (wl in olderWorkLogs) {
                val id = wl.entryId.trim()
                if (id.isNotEmpty()) olderRawIds.add(id)
            }

            val seenOlderItemIds = HashSet<String>(prevItems.size)
            var snapItemSet: HashSet<ActivityItem>? = null
            var seenBlankItems: HashSet<ActivityItem>? = null
            val olderItems = ArrayList<ActivityItem>(prevItems.size)
            for (item in prevItems) {
                val cleanId = item.id.trim()
                val notDuplicate = if (cleanId.isNotEmpty()) {
                    cleanId !in snapItemIds && seenOlderItemIds.add(cleanId)
                } else {
                    val existing = snapItemSet ?: snapItems.toHashSet().also { snapItemSet = it }
                    val seen = seenBlankItems ?: HashSet<ActivityItem>().also { seenBlankItems = it }
                    item !in existing && seen.add(item)
                }
                if (!notDuplicate) continue

                val tid = item.turnId.trim()
                val linkedId = item.collab?.linkedItemId?.trim().orEmpty()
                val matchesOlderRaw = (cleanId.isNotEmpty() && cleanId in olderRawIds) ||
                    (linkedId.isNotEmpty() && linkedId in olderRawIds)
                val belongsToOlderHistory = when {
                    minSnapSeq < Long.MAX_VALUE && item.seq > 0L ->
                        item.seq < minSnapSeq ||
                            (tid.isNotEmpty() && tid in olderTurnIds && tid !in snapTurnIds && tid !in snapActivityTurnIds)
                    tid.isNotEmpty() ->
                        (tid !in snapTurnIds && tid !in snapActivityTurnIds && (olderTurnIds.isEmpty() || tid in olderTurnIds || matchesOlderRaw)) ||
                            (tid in olderTurnIds && (tid !in snapActivityTurnIds || matchesOlderRaw))
                    else ->
                        minSnapSeq == Long.MAX_VALUE || matchesOlderRaw
                }
                if (belongsToOlderHistory) {
                    olderItems.add(item)
                }
            }
            if (olderItems.isEmpty()) {
                return snapTl.activitySummary
            }
            return ActivitySummaryFallback.fromItems(olderItems + snapItems)
        }

        internal fun parseIsoEpochMs(iso: String): Long {
            if (iso.isBlank()) return 0L
            return IsoTimeParser.parseEpochMillis(iso) ?: 0L
        }

        internal const val MAX_CACHED_WORKSPACE_MAPS: Int = 16
        internal const val MAX_CACHED_WORKTREE_FILES_MAPS: Int = 8
        internal const val MAX_TABLE_PREVIEW_ROWS: Int = 2_000
        internal const val MAX_RETAINED_DIFF_PATCH_BYTES: Int = 512 * 1024
        internal const val DEFAULT_DRAFT_PERSIST_DEBOUNCE_MS: Long = 400L
        internal const val MAX_UPDATE_DOWNLOAD_STALL_POLLS: Int = 800
        internal const val MAX_UPDATE_DOWNLOAD_TOTAL_POLLS: Int = 12_000

        internal fun utf8ByteLength(s: String): Int {
            var bytes = 0
            var i = 0
            while (i < s.length) {
                val c = s[i].code
                when {
                    c < 0x80 -> bytes += 1
                    c < 0x800 -> bytes += 2
                    c in 0xD800..0xDBFF && i + 1 < s.length && s[i + 1].code in 0xDC00..0xDFFF -> {
                        bytes += 4
                        i += 1
                    }
                    else -> bytes += 3
                }
                i += 1
            }
            return bytes
        }

        /**
         * Exact UTF-8 byte length when the string fits within [maxBytes]; returns `maxBytes + 1`
         * and stops scanning as soon as bytes exceed [maxBytes] otherwise. Avoids full O(n)
         * scans over multi-hundred-KiB retained diff patches on Main-thread snapshot updates.
         */
        private fun utf8ByteLengthUpTo(s: String, maxBytes: Int): Int {
            if (maxBytes < 0) return 0
            var bytes = 0
            var i = 0
            while (i < s.length) {
                val c = s[i].code
                when {
                    c < 0x80 -> bytes += 1
                    c < 0x800 -> bytes += 2
                    c in 0xD800..0xDBFF && i + 1 < s.length && s[i + 1].code in 0xDC00..0xDFFF -> {
                        bytes += 4
                        i += 1
                    }
                    else -> bytes += 3
                }
                i += 1
                if (bytes > maxBytes) return maxBytes + 1
            }
            return bytes
        }

        internal data class SessionMetaKey(
            val id: String,
            val status: String,
            val unread: Boolean,
            val title: String,
            val pinned: Boolean,
            val muted: Boolean,
            val archived: Boolean,
            val ephemeral: Boolean,
            val projectId: String,
            val hostId: String,
            val harness: String,
            val parentSessionId: String,
            val unreadApprovals: Int,
        )

        internal data class SessionActivitySignature(
            val sessions: Map<String, SessionMetaKey>,
            val approvalIds: Set<String>,
        )

        private fun buildSessionActivitySignature(
            sessions: List<Session>,
            approvalIds: Set<String>,
        ): SessionActivitySignature {
            val sessionsById = HashMap<String, SessionMetaKey>(sessions.size)
            for (it in sessions) {
                sessionsById[it.id] = SessionMetaKey(
                    id = it.id,
                    status = it.status,
                    unread = it.unread,
                    title = it.title,
                    pinned = it.pinned,
                    muted = it.muted,
                    archived = it.archived,
                    ephemeral = it.ephemeral,
                    projectId = it.projectId,
                    hostId = it.hostId,
                    harness = it.harness,
                    parentSessionId = it.parentSessionId,
                    unreadApprovals = it.unreadApprovals,
                )
            }
            return SessionActivitySignature(
                sessions = sessionsById,
                approvalIds = approvalIds,
            )
        }

        private fun buildSessionWorktreeById(
            active: List<Session>,
            archived: List<Session>,
        ): Map<String, String> {
            if (active.isEmpty() && archived.isEmpty()) return emptyMap()
            val out = LinkedHashMap<String, String>(active.size + archived.size)
            for (sess in active) {
                if (sess.id.isNotBlank() && sess.worktreeId.isNotBlank()) out[sess.id] = sess.worktreeId
            }
            for (sess in archived) {
                if (sess.id.isNotBlank() && sess.worktreeId.isNotBlank() && sess.id !in out) {
                    out[sess.id] = sess.worktreeId
                }
            }
            return out
        }

        internal fun mergePartialDiffs(
            previousDiffs: Map<String, DiffUpdatedPayload>,
            incomingDiffs: Map<String, DiffUpdatedPayload>,
            knownWorktreeIds: Set<String>,
            knownSessionIds: Set<String>,
            priorityKeys: Set<String> = emptySet(),
            maxCarriedPatchBytes: Int = MAX_RETAINED_DIFF_PATCH_BYTES,
            changedSessionIds: Set<String> = emptySet(),
            sessionWorktreeById: Map<String, String> = emptyMap(),
        ): Map<String, DiffUpdatedPayload> {
            val changedWorktrees = HashSet<String>()
            for (sid in changedSessionIds) {
                val wt = sessionWorktreeById[sid]?.trim().orEmpty()
                if (wt.isNotEmpty()) changedWorktrees.add(wt)
            }
            val sessionWorktreeIds = HashSet<String>()
            for (wt in sessionWorktreeById.values) {
                val trimmed = wt.trim()
                if (trimmed.isNotEmpty()) sessionWorktreeIds.add(trimmed)
            }
            fun retainPrevious(key: String, diff: DiffUpdatedPayload): Boolean {
                if (key in changedSessionIds || key in changedWorktrees) return false
                val wtId = diff.worktreeId.trim()
                val sessionKeyed = key in knownSessionIds
                val sessionWorktreeKeyed = key in sessionWorktreeIds
                if (!sessionKeyed && !sessionWorktreeKeyed) return false
                return key in knownWorktreeIds || key in knownSessionIds ||
                    (wtId.isNotEmpty() && wtId in knownWorktreeIds)
            }
            val carriedIncoming = if (incomingDiffs.isEmpty()) {
                emptyMap()
            } else {
                mergeBoundedDiffs(
                    previousDiffs = previousDiffs,
                    incomingDiffs = incomingDiffs,
                    priorityKeys = priorityKeys,
                    maxCarriedPatchBytes = maxCarriedPatchBytes,
                )
            }
            val kept = LinkedHashMap<String, DiffUpdatedPayload>(previousDiffs.size + carriedIncoming.size)
            for ((key, diff) in previousDiffs) {
                if (retainPrevious(key, diff)) kept[key] = diff
            }
            if (kept.isEmpty() && carriedIncoming.isEmpty()) return emptyMap()
            if (carriedIncoming.isEmpty() && kept.size == previousDiffs.size) return previousDiffs
            kept.putAll(carriedIncoming)
            return kept
        }

        internal fun mergeBoundedDiffs(
            previousDiffs: Map<String, DiffUpdatedPayload>,
            incomingDiffs: Map<String, DiffUpdatedPayload>,
            priorityKeys: Set<String> = emptySet(),
            maxCarriedPatchBytes: Int = MAX_RETAINED_DIFF_PATCH_BYTES,
        ): Map<String, DiffUpdatedPayload> {
            if (incomingDiffs.isEmpty() || previousDiffs.isEmpty()) {
                return incomingDiffs
            }
            val budget = maxCarriedPatchBytes.coerceAtLeast(0)
            val eligibleKeys = LinkedHashMap<String, String>()
            for ((key, incoming) in incomingDiffs) {
                if (incoming.patch.isEmpty() && incoming.files.isNotEmpty()) {
                    val prev = previousDiffs[key]
                    if (prev != null &&
                        prev.patch.isNotEmpty() &&
                        prev.totalAdditions == incoming.totalAdditions &&
                        prev.totalDeletions == incoming.totalDeletions &&
                        prev.files == incoming.files
                    ) {
                        eligibleKeys[key] = prev.patch
                    }
                }
            }
            if (eligibleKeys.isEmpty() || budget <= 0) {
                return incomingDiffs
            }

            // Order carry-forward candidates: active open thread worktree first, then most-recently-updated entries.
            val orderedCandidates = ArrayList<String>(eligibleKeys.size)
            priorityKeys.forEach { pk ->
                if (pk in eligibleKeys) orderedCandidates.add(pk)
            }
            val prevKeysRecentFirst = previousDiffs.keys.toList().asReversed()
            prevKeysRecentFirst.forEach { k ->
                if (k in eligibleKeys && k !in priorityKeys) orderedCandidates.add(k)
            }

            val retainedPatches = HashMap<String, String>()
            var usedBytes = 0
            for (key in orderedCandidates) {
                val patch = eligibleKeys[key] ?: continue
                val patchBytes = utf8ByteLengthUpTo(patch, budget - usedBytes)
                if (usedBytes + patchBytes <= budget) {
                    retainedPatches[key] = patch
                    usedBytes += patchBytes
                }
            }
            if (retainedPatches.isEmpty()) {
                return incomingDiffs
            }
            return LinkedHashMap<String, DiffUpdatedPayload>(incomingDiffs.size).apply {
                for ((key, incoming) in incomingDiffs) {
                    val carried = retainedPatches[key]
                    put(key, if (carried != null) incoming.copy(patch = carried) else incoming)
                }
            }
        }

        internal fun <K, V> putBoundedMapEntry(
            existing: Map<K, V>,
            key: K,
            value: V,
            maxEntries: Int = MAX_CACHED_WORKSPACE_MAPS,
        ): Map<K, V> {
            val limit = maxEntries.coerceAtLeast(1)
            val next = LinkedHashMap<K, V>(minOf(existing.size + 1, limit + 1))
            existing.forEach { (k, v) ->
                if (k != key) {
                    next[k] = v
                }
            }
            next[key] = value
            while (next.size > limit) {
                val oldestKey = next.keys.firstOrNull() ?: break
                next.remove(oldestKey)
            }
            return next
        }

        internal fun computeRemainingSeconds(expiresAtEpochMs: Long, nowMs: Long): Long {
            if (expiresAtEpochMs <= 0L) return 0L
            return ((expiresAtEpochMs - nowMs) / 1000L).coerceAtLeast(0L)
        }

        private fun parseQueryParams(query: String): Map<String, String> {
            if (query.isBlank()) return emptyMap()
            val out = LinkedHashMap<String, String>()
            query.split('&').forEach { pair ->
                if (pair.isBlank()) return@forEach
                val eq = pair.indexOf('=')
                if (eq > 0) {
                    val k = percentDecode(pair.substring(0, eq))
                    val v = percentDecode(pair.substring(eq + 1))
                    out[k] = v
                }
            }
            return out
        }

        private fun percentDecode(input: String): String {
            if (!input.contains('%') && !input.contains('+')) return input
            val bytes = ArrayList<Byte>(input.length)
            var i = 0
            while (i < input.length) {
                val ch = input[i]
                if (ch == '%' && i + 2 < input.length) {
                    val hex = input.substring(i + 1, i + 3).toIntOrNull(16)
                    if (hex != null) {
                        bytes.add(hex.toByte())
                        i += 3
                        continue
                    }
                }
                if (ch == '+') {
                    bytes.add(' '.code.toByte())
                    i++
                } else {
                    ch.toString().encodeToByteArray().forEach { bytes.add(it) }
                    i++
                }
            }
            return ByteArray(bytes.size) { bytes[it] }.decodeToString()
        }
    }
}
