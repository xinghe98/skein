package io.github.xinghe98.skein.protocol

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.decodeFromString
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json

private const val DEFAULT_DRAFT_SNIPPET_MAX_CODE_POINTS = 120
private const val DEFAULT_DRAFT_ATTACHMENT_MAX_CODE_POINTS = 48
internal const val MAX_PERSISTED_DRAFT_ATTACHMENT_CONTENT_CHARS = 16_384
internal const val MAX_PERSISTED_SESSION_DRAFTS = 24
internal const val MAX_PERSISTED_NEW_SESSION_DRAFTS = 16

private val DRAFT_IMAGE_EXTENSIONS = setOf(
    ".png",
    ".jpg",
    ".jpeg",
    ".gif",
    ".webp",
    ".bmp",
    ".svg",
    ".heic",
    ".heif",
    ".avif",
)

private val ComposerDraftJson: Json = Json {
    ignoreUnknownKeys = true
    coerceInputValues = true
    encodeDefaults = false
    explicitNulls = false
}

/**
 * Unsent local composer draft (text and/or staged attachments) retained per session.
 * Mirrors Go `internal/client.ComposerDraft`.
 */
@Serializable
data class ComposerDraft(
    val text: String = "",
    val attachments: List<ContextAttachment> = emptyList(),
    @SerialName("updated_at_ms") val updatedAtMs: Long = 0L,
)

/**
 * Lightweight persisted representation of an unsent new-session draft (`DraftSessionState`).
 */
@Serializable
data class PersistedNewSessionDraft(
    @SerialName("host_id") val hostId: String = "",
    @SerialName("project_id") val projectId: String = "",
    @SerialName("worktree_id") val worktreeId: String = "",
    val branch: String = "",
    @SerialName("base_branch") val baseBranch: String = "",
    @SerialName("create_worktree") val createWorktree: Boolean = false,
    val harness: String = ProtocolConstants.HARNESS_CODEX,
    val model: String = "",
    @SerialName("reasoning_effort") val reasoningEffort: String = "",
    @SerialName("access_mode") val accessMode: String = ProtocolConstants.ACCESS_FULL_AUTO,
    @SerialName("non_plan_access_mode") val nonPlanAccessMode: String = ProtocolConstants.ACCESS_FULL_AUTO,
    val prompt: String = "",
    val attachments: List<ContextAttachment> = emptyList(),
    @SerialName("updated_at_ms") val updatedAtMs: Long = 0L,
)

@Serializable
data class PersistedComposerDrafts(
    @SerialName("session_drafts") val sessionDrafts: Map<String, ComposerDraft> = emptyMap(),
    @SerialName("new_session_drafts") val newSessionDrafts: Map<String, PersistedNewSessionDraft> = emptyMap(),
)

/**
 * Stable map key for per-project unsent new-session drafts.
 */
fun draftProjectStorageKey(projectId: String): String =
    projectId.trim().ifEmpty { "__default__" }

/**
 * Reports whether the composer holds meaningful unsent content (non-whitespace text or >=1 attachment).
 */
fun hasComposerDraftContent(text: String, attachments: List<ContextAttachment>): Boolean =
    text.trim().isNotEmpty() || attachments.isNotEmpty()

/**
 * Collapses whitespace (including CR/LF/tabs) into single spaces, trims outer whitespace,
 * and truncates cleanly at [maxCodePoints] with `"…"`, matching Go `client.NormalizeComposerDraftText`.
 */
fun normalizeComposerDraftText(
    text: String,
    maxCodePoints: Int = DEFAULT_DRAFT_SNIPPET_MAX_CODE_POINTS,
): String {
    val trimmed = text.trim()
    if (trimmed.isEmpty()) return ""
    val limit = if (maxCodePoints > 0) maxCodePoints else DEFAULT_DRAFT_SNIPPET_MAX_CODE_POINTS
    val sb = StringBuilder(trimmed.length)
    var inSpace = false
    var codePointsWritten = 0
    var truncated = false
    var i = 0
    while (i < trimmed.length) {
        val ch = trimmed[i]
        val isSurrogatePair = ch.isHighSurrogate() && i + 1 < trimmed.length && trimmed[i + 1].isLowSurrogate()
        val step = if (isSurrogatePair) 2 else 1
        if (step == 1 && ch.isWhitespace()) {
            if (!inSpace && codePointsWritten > 0) {
                if (codePointsWritten >= limit) {
                    truncated = true
                    break
                }
                sb.append(' ')
                codePointsWritten++
                inSpace = true
            }
            i += step
            continue
        }
        inSpace = false
        if (codePointsWritten >= limit) {
            truncated = true
            break
        }
        sb.append(ch)
        if (isSurrogatePair) {
            sb.append(trimmed[i + 1])
        }
        codePointsWritten++
        i += step
    }
    val out = sb.toString().trimEnd(' ')
    return if (truncated) "$out…" else out
}

private fun isDraftImageAttachment(att: ContextAttachment): Boolean {
    val kind = att.kind.trim().lowercase()
    if (kind == ProtocolConstants.ATTACHMENT_SESSION || kind == ProtocolConstants.CONTEXT_ATTACHMENT_ROLE) {
        return false
    }
    if (kind == "image") return true
    if (att.content.trimStart().startsWith("data:image/", ignoreCase = true)) return true
    val normalizedPath = att.path.trim().replace('\\', '/')
    val base = normalizedPath.substringAfterLast('/')
    val dotIdx = base.lastIndexOf('.')
    if (dotIdx > 0) {
        val ext = base.substring(dotIdx).lowercase()
        if (ext in DRAFT_IMAGE_EXTENSIONS) return true
    }
    return false
}

/**
 * Builds a single-line preview snippet for sidebar / session-list display alongside
 * the localized `"[Draft]"` / `"[草稿]"` prefix.
 */
fun formatComposerDraftSnippet(
    text: String,
    attachments: List<ContextAttachment>,
    imageLabel: String,
    attachmentLabel: String,
    attachmentsCountLabel: (Int) -> String,
): String {
    if (!hasComposerDraftContent(text, attachments)) return ""
    val normalized = normalizeComposerDraftText(text, DEFAULT_DRAFT_SNIPPET_MAX_CODE_POINTS)
    if (normalized.isNotEmpty()) return normalized
    if (attachments.size == 1) {
        val att = attachments[0]
        val kind = att.kind.trim().lowercase()
        if ((kind == ProtocolConstants.ATTACHMENT_SESSION || kind == ProtocolConstants.CONTEXT_ATTACHMENT_ROLE) &&
            att.content.isNotBlank()
        ) {
            return "[${normalizeComposerDraftText(att.content, DEFAULT_DRAFT_ATTACHMENT_MAX_CODE_POINTS)}]"
        }
        val rawPath = att.path.trim().replace('\\', '/').trimEnd('/')
        val base = rawPath.substringAfterLast('/').trim()
        if (base.isNotEmpty() && base != "." && base != "/") {
            return "[${normalizeComposerDraftText(base, DEFAULT_DRAFT_ATTACHMENT_MAX_CODE_POINTS)}]"
        }
        return if (isDraftImageAttachment(att)) imageLabel else attachmentLabel
    }
    return attachmentsCountLabel(attachments.size)
}

/**
 * Strips large inline payloads before persisting drafts into lightweight key-value preferences:
 * - any `data:` URI blob,
 * - any image attachment (including raw Base64 blobs without a `data:` prefix), and
 * - any attachment content exceeding [MAX_PERSISTED_DRAFT_ATTACHMENT_CONTENT_CHARS].
 * Preserves lightweight text snippets and file-path metadata.
 */
fun sanitizeAttachmentsForDraftPersistence(attachments: List<ContextAttachment>): List<ContextAttachment> =
    attachments.map { att ->
        val shouldStripContent = att.content.isNotEmpty() && (
            att.content.trimStart().startsWith("data:", ignoreCase = true) ||
                isDraftImageAttachment(att) ||
                att.content.length > MAX_PERSISTED_DRAFT_ATTACHMENT_CONTENT_CHARS
            )
        if (shouldStripContent) {
            att.copy(content = "")
        } else {
            att
        }
    }

fun encodeComposerDrafts(drafts: PersistedComposerDrafts): String {
    val dedupSessionDrafts = LinkedHashMap<String, ComposerDraft>()
    drafts.sessionDrafts.forEach { (sid, draft) ->
        val key = sid.trim()
        if (key.isNotEmpty() && hasComposerDraftContent(draft.text, draft.attachments)) {
            dedupSessionDrafts[key] = draft.copy(
                attachments = sanitizeAttachmentsForDraftPersistence(draft.attachments),
            )
        }
    }
    val cleanSessionDrafts = if (dedupSessionDrafts.size > MAX_PERSISTED_SESSION_DRAFTS) {
        LinkedHashMap<String, ComposerDraft>(MAX_PERSISTED_SESSION_DRAFTS).apply {
            dedupSessionDrafts.entries
                .sortedByDescending { it.value.updatedAtMs }
                .take(MAX_PERSISTED_SESSION_DRAFTS)
                .forEach { (k, v) -> put(k, v) }
        }
    } else {
        dedupSessionDrafts
    }

    val dedupNewDrafts = LinkedHashMap<String, PersistedNewSessionDraft>()
    drafts.newSessionDrafts.forEach { (projectKey, draft) ->
        val key = projectKey.trim().ifEmpty { draftProjectStorageKey(draft.projectId) }
        if (hasComposerDraftContent(draft.prompt, draft.attachments)) {
            dedupNewDrafts[key] = draft.copy(
                attachments = sanitizeAttachmentsForDraftPersistence(draft.attachments),
            )
        }
    }
    val cleanNewDrafts = if (dedupNewDrafts.size > MAX_PERSISTED_NEW_SESSION_DRAFTS) {
        LinkedHashMap<String, PersistedNewSessionDraft>(MAX_PERSISTED_NEW_SESSION_DRAFTS).apply {
            dedupNewDrafts.entries
                .sortedByDescending { it.value.updatedAtMs }
                .take(MAX_PERSISTED_NEW_SESSION_DRAFTS)
                .forEach { (k, v) -> put(k, v) }
        }
    } else {
        dedupNewDrafts
    }

    if (cleanSessionDrafts.isEmpty() && cleanNewDrafts.isEmpty()) return ""
    return runCatching {
        ComposerDraftJson.encodeToString(
            PersistedComposerDrafts(
                sessionDrafts = cleanSessionDrafts,
                newSessionDrafts = cleanNewDrafts,
            ),
        )
    }.getOrDefault("")
}

fun decodeComposerDrafts(raw: String): PersistedComposerDrafts {
    if (raw.isBlank()) return PersistedComposerDrafts()
    val decoded = runCatching {
        ComposerDraftJson.decodeFromString<PersistedComposerDrafts>(raw)
    }.getOrDefault(PersistedComposerDrafts())
    val cleanSessionDrafts = decoded.sessionDrafts
        .filter { (sid, draft) -> sid.isNotBlank() && hasComposerDraftContent(draft.text, draft.attachments) }
        .mapValues { (_, draft) ->
            draft.copy(attachments = sanitizeAttachmentsForDraftPersistence(draft.attachments))
        }
    val cleanNewDrafts = decoded.newSessionDrafts
        .filter { (_, draft) -> hasComposerDraftContent(draft.prompt, draft.attachments) }
        .mapValues { (_, draft) ->
            draft.copy(attachments = sanitizeAttachmentsForDraftPersistence(draft.attachments))
        }
    return PersistedComposerDrafts(
        sessionDrafts = cleanSessionDrafts,
        newSessionDrafts = cleanNewDrafts,
    )
}
