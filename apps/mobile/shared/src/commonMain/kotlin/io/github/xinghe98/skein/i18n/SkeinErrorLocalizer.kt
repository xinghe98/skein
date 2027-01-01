package io.github.xinghe98.skein.i18n

import androidx.compose.runtime.Composable
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.RPCError
import io.github.xinghe98.skein.protocol.isQuotaExhaustedMessage
import io.github.xinghe98.skein.protocol.isQuotaExhaustedRpcError

/**
 * Pure multiplatform UI message descriptor backed by single-source [SkeinStringCatalog].
 * Zero Android Context or R.string dependencies.
 */
sealed class UiMessageSpec {
    data class StringKeySpec(
        val key: String,
        val formatArgs: List<Any> = emptyList(),
    ) : UiMessageSpec()

    data class PlainText(val text: String) : UiMessageSpec()

    fun resolve(localeTag: String): String =
        when (this) {
            is StringKeySpec -> if (formatArgs.isEmpty()) {
                SkeinStringCatalog.resolve(localeTag, key)
            } else {
                SkeinStringCatalog.resolve(localeTag, key, *formatArgs.toTypedArray())
            }
            is PlainText -> text
        }
}

@Composable
fun UiMessageSpec.resolve(): String = resolve(LocalSkeinLocale.current)

object SkeinErrorLocalizer {
    private val shortCodeRegex = Regex("^SKN-[A-Z0-9]{4}(-[A-Z0-9]{4})?$", RegexOption.IGNORE_CASE)

    fun isPairingShortCode(input: String): Boolean {
        val trimmed = input.trim()
        return trimmed.startsWith("SKN-", ignoreCase = true) &&
            !trimmed.startsWith("{") &&
            (shortCodeRegex.matches(trimmed) || trimmed.length <= 24)
    }

    fun fromRpcError(error: RPCError): UiMessageSpec {
        if (isQuotaExhaustedRpcError(error)) {
            return UiMessageSpec.StringKeySpec(SkeinStr.err_quota_exhausted)
        }
        return fromErrorCode(
            errorCode = error.errorCode,
            args = mapOf(
                "host" to error.argString("host").ifBlank { error.argString("host_id") },
                "expected" to error.argString("expected"),
                "actual" to error.argString("actual"),
                "attemptsLeft" to error.argString("attemptsLeft").ifBlank { error.argString("attempts_left") },
                "relayUrl" to error.argString("relayUrl").ifBlank { error.argString("relay_url") },
                "routeId" to error.argString("routeId").ifBlank { error.argString("route_id") },
                "sessionId" to error.argString("sessionId").ifBlank { error.argString("session_id") },
                "projectId" to error.argString("projectId").ifBlank { error.argString("project_id") },
                "url" to error.argString("url"),
                "reason" to error.argString("reason"),
                "worktreeId" to error.argString("worktreeId").ifBlank { error.argString("worktree_id") },
                "branch" to error.argString("branch").ifBlank { error.argString("source_branch") },
                "path" to error.argString("path"),
                "harness" to error.argString("harness"),
                "capability" to error.argString("capability"),
                "hopDepth" to error.argString("hopDepth").ifBlank { error.argString("hop_depth") },
                "maxHopDepth" to error.argString("maxHopDepth").ifBlank { error.argString("max_hop_depth") },
                "retryAfterSec" to error.argString("retryAfterSec").ifBlank { error.argString("retry_after_sec") },
                "status" to error.argString("status"),
            ),
            fallbackMessage = error.message,
        )
    }

    fun fromErrorCode(
        errorCode: String,
        args: Map<String, String> = emptyMap(),
        fallbackMessage: String = "",
    ): UiMessageSpec {
        return when (errorCode) {
            ProtocolConstants.ERR_UNAUTHORIZED ->
                UiMessageSpec.StringKeySpec(SkeinStr.err_unauthorized)
            ProtocolConstants.ERR_PAIRING_EXPIRED ->
                UiMessageSpec.StringKeySpec(SkeinStr.err_pairing_expired)
            ProtocolConstants.ERR_PAIRING_INVALID_CODE ->
                UiMessageSpec.StringKeySpec(
                    SkeinStr.err_pairing_invalid_code,
                    listOf(args["attemptsLeft"].orEmpty().ifBlank { "?" }),
                )
            ProtocolConstants.ERR_CERT_FINGERPRINT_MISMATCH ->
                UiMessageSpec.StringKeySpec(
                    SkeinStr.err_cert_fingerprint_mismatch,
                    listOf(
                        args["host"].orEmpty(),
                        args["expected"].orEmpty(),
                        args["actual"].orEmpty(),
                    ),
                )
            ProtocolConstants.ERR_RELAY_UNREACHABLE ->
                UiMessageSpec.StringKeySpec(
                    SkeinStr.err_relay_unreachable,
                    listOf(args["relayUrl"].orEmpty()),
                )
            ProtocolConstants.ERR_RELAY_ROUTE_NOT_FOUND ->
                UiMessageSpec.StringKeySpec(
                    SkeinStr.err_relay_route_not_found,
                    listOf(args["routeId"].orEmpty()),
                )
            ProtocolConstants.ERR_RELAY_E2EE_AUTH_FAILED ->
                UiMessageSpec.StringKeySpec(
                    SkeinStr.err_relay_e2ee_auth_failed,
                    listOf(
                        args["host"].orEmpty(),
                        args["expected"].orEmpty(),
                        args["actual"].orEmpty(),
                    ),
                )
            ProtocolConstants.ERR_PROJECT_NOT_FOUND ->
                UiMessageSpec.StringKeySpec(
                    SkeinStr.err_project_not_found,
                    listOf(args["projectId"].orEmpty().ifBlank { args["path"].orEmpty().ifBlank { "?" } }),
                )
            ProtocolConstants.ERR_GIT_CLONE_FAILED -> {
                val url = args["url"].orEmpty().trim()
                val reason = args["reason"].orEmpty().trim().ifEmpty {
                    extractGitCloneDetail(fallbackMessage)
                }
                if (url.isNotEmpty() && reason.isNotEmpty()) {
                    UiMessageSpec.StringKeySpec(SkeinStr.err_git_clone_failed, listOf(url, reason))
                } else if (reason.isNotEmpty() && url.isEmpty()) {
                    UiMessageSpec.StringKeySpec(
                        SkeinStr.err_git_clone_failed,
                        listOf("Git", reason),
                    )
                } else {
                    UiMessageSpec.StringKeySpec(SkeinStr.err_git_clone_failed_generic)
                }
            }
            ProtocolConstants.ERR_WORKTREE_NOT_FOUND ->
                UiMessageSpec.StringKeySpec(
                    SkeinStr.err_worktree_not_found,
                    listOf(args["worktreeId"].orEmpty().ifBlank { "?" }),
                )
            ProtocolConstants.ERR_WORKTREE_CONFLICT ->
                UiMessageSpec.StringKeySpec(
                    SkeinStr.err_worktree_conflict,
                    listOf(args["branch"].orEmpty().ifBlank { "?" }),
                )
            ProtocolConstants.ERR_WORKTREE_DIRTY ->
                UiMessageSpec.StringKeySpec(
                    SkeinStr.err_worktree_dirty,
                    listOf(args["path"].orEmpty().ifBlank { "?" }),
                )
            ProtocolConstants.ERR_SESSION_NOT_FOUND ->
                UiMessageSpec.StringKeySpec(
                    SkeinStr.err_session_not_found,
                    listOf(args["sessionId"].orEmpty()),
                )
            ProtocolConstants.ERR_SESSION_BUSY ->
                UiMessageSpec.StringKeySpec(SkeinStr.err_session_busy)
            ProtocolConstants.ERR_HARNESS_UNAVAILABLE -> {
                val harness = args["harness"].orEmpty().trim().ifBlank { "?" }
                val reason = args["reason"].orEmpty().trim().ifEmpty {
                    extractBracketErrorDetail(fallbackMessage)
                }
                if (reason.isNotEmpty()) {
                    UiMessageSpec.StringKeySpec(
                        SkeinStr.err_harness_unavailable_detail,
                        listOf(harness, reason),
                    )
                } else {
                    UiMessageSpec.StringKeySpec(
                        SkeinStr.err_harness_unavailable,
                        listOf(harness),
                    )
                }
            }
            ProtocolConstants.ERR_CAPABILITY_UNSUPPORTED ->
                UiMessageSpec.StringKeySpec(SkeinStr.err_capability_unsupported)
            ProtocolConstants.ERR_APPROVAL_EXPIRED ->
                UiMessageSpec.StringKeySpec(SkeinStr.err_approval_expired)
            ProtocolConstants.ERR_APPROVAL_NOT_FOUND ->
                UiMessageSpec.StringKeySpec(SkeinStr.err_approval_not_found)
            ProtocolConstants.ERR_ANTIGRAVITY_PRINT_BLOCKED ->
                UiMessageSpec.StringKeySpec(SkeinStr.err_antigravity_print_blocked)
            ProtocolConstants.ERR_PEER_DISABLED ->
                UiMessageSpec.StringKeySpec(SkeinStr.err_peer_disabled)
            ProtocolConstants.ERR_PEER_HOP_LIMIT_EXCEEDED ->
                UiMessageSpec.StringKeySpec(
                    SkeinStr.err_peer_hop_limit_exceeded,
                    listOf(
                        args["hopDepth"].orEmpty().ifBlank { "?" },
                        args["maxHopDepth"].orEmpty().ifBlank { "?" },
                    ),
                )
            ProtocolConstants.ERR_PEER_RATE_LIMITED ->
                UiMessageSpec.StringKeySpec(
                    SkeinStr.err_peer_rate_limited,
                    listOf(args["retryAfterSec"].orEmpty().ifBlank { "?" }),
                )
            ProtocolConstants.ERR_PEER_SCOPE_DENIED ->
                UiMessageSpec.StringKeySpec(SkeinStr.err_peer_scope_denied)
            ProtocolConstants.ERR_PEER_TARGET_NOT_WORKING ->
                UiMessageSpec.StringKeySpec(
                    SkeinStr.err_peer_target_not_working,
                    listOf(args["status"].orEmpty().ifBlank { "?" }),
                )
            ProtocolConstants.ERR_QUOTA_EXHAUSTED ->
                UiMessageSpec.StringKeySpec(SkeinStr.err_quota_exhausted)
            ProtocolConstants.ERR_UPDATE_NOT_AVAILABLE ->
                UiMessageSpec.StringKeySpec(SkeinStr.err_update_not_available)
            ProtocolConstants.ERR_UPDATE_CHECKSUM_MISMATCH ->
                UiMessageSpec.StringKeySpec(SkeinStr.err_update_checksum_mismatch)
            ProtocolConstants.ERR_UPDATE_INVALID_MANIFEST ->
                UiMessageSpec.StringKeySpec(SkeinStr.err_update_invalid_manifest)
            ProtocolConstants.ERR_HARNESS_UPGRADE_IN_PROGRESS ->
                UiMessageSpec.StringKeySpec(SkeinStr.err_harness_upgrade_in_progress)
            ProtocolConstants.ERR_HARNESS_UPGRADE_BUSY_SESSIONS ->
                UiMessageSpec.StringKeySpec(SkeinStr.err_harness_upgrade_busy_sessions)
            ProtocolConstants.ERR_HARNESS_UPGRADE_UNSUPPORTED ->
                UiMessageSpec.StringKeySpec(SkeinStr.err_harness_upgrade_unsupported)
            ProtocolConstants.ERR_HARNESS_UPGRADE_FAILED ->
                UiMessageSpec.StringKeySpec(SkeinStr.err_harness_upgrade_failed)
            ProtocolConstants.ERR_METHOD_NOT_FOUND ->
                UiMessageSpec.StringKeySpec(SkeinStr.err_method_not_found)
            else -> {
                if (isQuotaExhaustedMessage(fallbackMessage)) {
                    UiMessageSpec.StringKeySpec(SkeinStr.err_quota_exhausted)
                } else if (errorCode.isNotBlank()) {
                    UiMessageSpec.StringKeySpec(
                        SkeinStr.err_generic,
                        listOf(errorCode, fallbackMessage.ifBlank { errorCode }),
                    )
                } else {
                    UiMessageSpec.PlainText(fallbackMessage.ifBlank { "Unexpected error" })
                }
            }
        }
    }

    fun resolve(localeTag: String, errorCode: String, fallbackMessage: String = ""): String =
        fromErrorCode(errorCode = errorCode, fallbackMessage = fallbackMessage).resolve(localeTag)

    fun fromThrowable(throwable: Throwable): UiMessageSpec {
        val msg = throwable.message.orEmpty()
        val matchedCode = KNOWN_CODES.firstOrNull { msg.contains(it) }
        return if (matchedCode != null) {
            fromErrorCode(matchedCode, fallbackMessage = msg)
        } else if (msg.contains("-32601") || msg.contains("unknown RPC method", ignoreCase = true)) {
            UiMessageSpec.StringKeySpec(SkeinStr.err_method_not_found)
        } else if (isQuotaExhaustedMessage(msg)) {
            UiMessageSpec.StringKeySpec(SkeinStr.err_quota_exhausted)
        } else {
            UiMessageSpec.PlainText(msg.ifBlank { throwable::class.simpleName ?: "Error" })
        }
    }

    private fun extractGitCloneDetail(raw: String): String {
        val trimmed = raw.trim()
        if (trimmed.isEmpty()) return ""
        val marker = "git clone failed:"
        val idx = trimmed.indexOf(marker, ignoreCase = true)
        if (idx >= 0) {
            return trimmed.substring(idx + marker.length).trim()
        }
        return extractBracketErrorDetail(trimmed)
    }

    private fun extractBracketErrorDetail(raw: String): String {
        val trimmed = raw.trim()
        if (!trimmed.startsWith("[")) return ""
        val bracketIdx = trimmed.indexOf(']')
        if (bracketIdx in 1 until trimmed.length - 1) {
            return trimmed.substring(bracketIdx + 1).trim()
        }
        return ""
    }

    private val KNOWN_CODES = listOf(
        ProtocolConstants.ERR_CERT_FINGERPRINT_MISMATCH,
        ProtocolConstants.ERR_RELAY_E2EE_AUTH_FAILED,
        ProtocolConstants.ERR_PAIRING_EXPIRED,
        ProtocolConstants.ERR_PAIRING_INVALID_CODE,
        ProtocolConstants.ERR_UNAUTHORIZED,
        ProtocolConstants.ERR_RELAY_UNREACHABLE,
        ProtocolConstants.ERR_RELAY_ROUTE_NOT_FOUND,
        ProtocolConstants.ERR_PROJECT_NOT_FOUND,
        ProtocolConstants.ERR_GIT_CLONE_FAILED,
        ProtocolConstants.ERR_WORKTREE_NOT_FOUND,
        ProtocolConstants.ERR_WORKTREE_CONFLICT,
        ProtocolConstants.ERR_WORKTREE_DIRTY,
        ProtocolConstants.ERR_SESSION_NOT_FOUND,
        ProtocolConstants.ERR_SESSION_BUSY,
        ProtocolConstants.ERR_HARNESS_UNAVAILABLE,
        ProtocolConstants.ERR_CAPABILITY_UNSUPPORTED,
        ProtocolConstants.ERR_APPROVAL_EXPIRED,
        ProtocolConstants.ERR_APPROVAL_NOT_FOUND,
        ProtocolConstants.ERR_ANTIGRAVITY_PRINT_BLOCKED,
        ProtocolConstants.ERR_PEER_DISABLED,
        ProtocolConstants.ERR_PEER_HOP_LIMIT_EXCEEDED,
        ProtocolConstants.ERR_PEER_RATE_LIMITED,
        ProtocolConstants.ERR_PEER_SCOPE_DENIED,
        ProtocolConstants.ERR_PEER_TARGET_NOT_WORKING,
        ProtocolConstants.ERR_QUOTA_EXHAUSTED,
        ProtocolConstants.ERR_UPDATE_NOT_AVAILABLE,
        ProtocolConstants.ERR_UPDATE_CHECKSUM_MISMATCH,
        ProtocolConstants.ERR_UPDATE_INVALID_MANIFEST,
        ProtocolConstants.ERR_HARNESS_UPGRADE_IN_PROGRESS,
        ProtocolConstants.ERR_HARNESS_UPGRADE_BUSY_SESSIONS,
        ProtocolConstants.ERR_HARNESS_UPGRADE_UNSUPPORTED,
        ProtocolConstants.ERR_HARNESS_UPGRADE_FAILED,
        ProtocolConstants.ERR_METHOD_NOT_FOUND,
    )
}
