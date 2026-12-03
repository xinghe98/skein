package io.github.xinghe98.skein.i18n

import android.content.Context
import androidx.annotation.StringRes
import io.github.xinghe98.skein.R
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.RPCError

/**
 * Pure JVM-safe UI error descriptor mapped to bilingual Android string resources in the Compose layer.
 */
sealed class UiMessageSpec {
    data class StringResSpec(
        @StringRes val resId: Int,
        val formatArgs: List<Any> = emptyList(),
    ) : UiMessageSpec()

    data class PlainText(val text: String) : UiMessageSpec()

    fun resolve(context: Context): String =
        when (this) {
            is StringResSpec -> if (formatArgs.isEmpty()) {
                context.getString(resId)
            } else {
                context.getString(resId, *formatArgs.toTypedArray())
            }
            is PlainText -> text
        }
}

object SkeinErrorLocalizer {
    private val shortCodeRegex = Regex("^SKN-[A-Z0-9]{4}(-[A-Z0-9]{4})?$", RegexOption.IGNORE_CASE)

    fun isPairingShortCode(input: String): Boolean {
        val trimmed = input.trim()
        return trimmed.startsWith("SKN-", ignoreCase = true) &&
            !trimmed.startsWith("{") &&
            (shortCodeRegex.matches(trimmed) || trimmed.length <= 24)
    }

    fun fromRpcError(error: RPCError): UiMessageSpec =
        fromErrorCode(
            errorCode = error.errorCode,
            args = mapOf(
                "host" to error.argString("host").ifBlank { error.argString("host_id") },
                "expected" to error.argString("expected"),
                "actual" to error.argString("actual"),
                "attemptsLeft" to error.argString("attemptsLeft").ifBlank { error.argString("attempts_left") },
                "relayUrl" to error.argString("relayUrl").ifBlank { error.argString("relay_url") },
                "routeId" to error.argString("routeId").ifBlank { error.argString("route_id") },
                "sessionId" to error.argString("sessionId").ifBlank { error.argString("session_id") },
            ),
            fallbackMessage = error.message,
        )

    fun fromErrorCode(
        errorCode: String,
        args: Map<String, String> = emptyMap(),
        fallbackMessage: String = "",
    ): UiMessageSpec {
        return when (errorCode) {
            ProtocolConstants.ERR_UNAUTHORIZED ->
                UiMessageSpec.StringResSpec(R.string.err_unauthorized)
            ProtocolConstants.ERR_PAIRING_EXPIRED ->
                UiMessageSpec.StringResSpec(R.string.err_pairing_expired)
            ProtocolConstants.ERR_PAIRING_INVALID_CODE ->
                UiMessageSpec.StringResSpec(
                    R.string.err_pairing_invalid_code,
                    listOf(args["attemptsLeft"].orEmpty().ifBlank { "?" }),
                )
            ProtocolConstants.ERR_CERT_FINGERPRINT_MISMATCH ->
                UiMessageSpec.StringResSpec(
                    R.string.err_cert_fingerprint_mismatch,
                    listOf(
                        args["host"].orEmpty(),
                        args["expected"].orEmpty(),
                        args["actual"].orEmpty(),
                    ),
                )
            ProtocolConstants.ERR_RELAY_UNREACHABLE ->
                UiMessageSpec.StringResSpec(
                    R.string.err_relay_unreachable,
                    listOf(args["relayUrl"].orEmpty()),
                )
            ProtocolConstants.ERR_RELAY_ROUTE_NOT_FOUND ->
                UiMessageSpec.StringResSpec(
                    R.string.err_relay_route_not_found,
                    listOf(args["routeId"].orEmpty()),
                )
            ProtocolConstants.ERR_RELAY_E2EE_AUTH_FAILED ->
                UiMessageSpec.StringResSpec(
                    R.string.err_relay_e2ee_auth_failed,
                    listOf(
                        args["host"].orEmpty(),
                        args["expected"].orEmpty(),
                        args["actual"].orEmpty(),
                    ),
                )
            ProtocolConstants.ERR_SESSION_NOT_FOUND ->
                UiMessageSpec.StringResSpec(
                    R.string.err_session_not_found,
                    listOf(args["sessionId"].orEmpty()),
                )
            ProtocolConstants.ERR_SESSION_BUSY ->
                UiMessageSpec.StringResSpec(R.string.err_session_busy)
            ProtocolConstants.ERR_CAPABILITY_UNSUPPORTED ->
                UiMessageSpec.StringResSpec(R.string.err_capability_unsupported)
            ProtocolConstants.ERR_APPROVAL_EXPIRED ->
                UiMessageSpec.StringResSpec(R.string.err_approval_expired)
            ProtocolConstants.ERR_APPROVAL_NOT_FOUND ->
                UiMessageSpec.StringResSpec(R.string.err_approval_not_found)
            ProtocolConstants.ERR_ANTIGRAVITY_PRINT_BLOCKED ->
                UiMessageSpec.StringResSpec(R.string.err_antigravity_print_blocked)
            else -> {
                if (errorCode.isNotBlank()) {
                    UiMessageSpec.StringResSpec(
                        R.string.err_generic,
                        listOf(errorCode, fallbackMessage.ifBlank { errorCode }),
                    )
                } else {
                    UiMessageSpec.PlainText(fallbackMessage.ifBlank { "Unexpected error" })
                }
            }
        }
    }

    fun fromThrowable(throwable: Throwable): UiMessageSpec {
        val msg = throwable.message.orEmpty()
        val matchedCode = KNOWN_CODES.firstOrNull { msg.contains(it) }
        return if (matchedCode != null) {
            fromErrorCode(matchedCode, fallbackMessage = msg)
        } else {
            UiMessageSpec.PlainText(msg.ifBlank { throwable.javaClass.simpleName })
        }
    }

    private val KNOWN_CODES = listOf(
        ProtocolConstants.ERR_CERT_FINGERPRINT_MISMATCH,
        ProtocolConstants.ERR_RELAY_E2EE_AUTH_FAILED,
        ProtocolConstants.ERR_PAIRING_EXPIRED,
        ProtocolConstants.ERR_PAIRING_INVALID_CODE,
        ProtocolConstants.ERR_UNAUTHORIZED,
        ProtocolConstants.ERR_RELAY_UNREACHABLE,
        ProtocolConstants.ERR_RELAY_ROUTE_NOT_FOUND,
        ProtocolConstants.ERR_SESSION_NOT_FOUND,
        ProtocolConstants.ERR_SESSION_BUSY,
        ProtocolConstants.ERR_CAPABILITY_UNSUPPORTED,
        ProtocolConstants.ERR_APPROVAL_EXPIRED,
        ProtocolConstants.ERR_APPROVAL_NOT_FOUND,
        ProtocolConstants.ERR_ANTIGRAVITY_PRINT_BLOCKED,
    )
}
