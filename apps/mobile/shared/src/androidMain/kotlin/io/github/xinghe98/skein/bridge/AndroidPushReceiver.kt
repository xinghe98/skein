package io.github.xinghe98.skein.bridge

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.SharedPreferences
import io.github.xinghe98.skein.i18n.resolveEffectiveLocaleTag
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.state.SharedPreferencesAppPreferences
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull

private const val MAX_PUSH_TITLE_CHARS = 120
private const val MAX_PUSH_BODY_CHARS = 240
private const val MAX_PUSH_ID_CHARS = 128

/**
 * Local SharedPreferences backing store for Android remote push tokens (FCM bridge or UnifiedPush
 * endpoint) with zero proprietary GMS / Firebase SDK lock-in.
 */
class AndroidPushTokenStore internal constructor(
    private val prefs: SharedPreferences,
) {
    constructor(context: Context) : this(
        context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE),
    )

    fun load(): PlatformPushTokens {
        val alertToken = readString(KEY_ALERT_TOKEN).trim()
        if (alertToken.isEmpty()) {
            return PlatformPushTokens()
        }
        val platform = readString(KEY_PLATFORM).trim().lowercase()
            .ifEmpty { ProtocolConstants.PUSH_PLATFORM_FCM }
        val environment = readString(KEY_ENVIRONMENT).trim().lowercase()
            .ifEmpty { ProtocolConstants.PUSH_ENV_PRODUCTION }
        val topic = readString(KEY_TOPIC).trim()
        return PlatformPushTokens(
            platform = platform,
            alertToken = alertToken,
            environment = environment,
            topic = topic,
        )
    }

    fun save(tokens: PlatformPushTokens) {
        val trimmedToken = tokens.alertToken.trim()
        if (trimmedToken.isEmpty()) {
            clear()
            return
        }
        saveAlertToken(
            platform = tokens.platform.ifBlank { ProtocolConstants.PUSH_PLATFORM_FCM },
            token = trimmedToken,
            environment = tokens.environment.ifBlank { ProtocolConstants.PUSH_ENV_PRODUCTION },
            topic = tokens.topic,
        )
    }

    fun saveAlertToken(
        platform: String,
        token: String,
        environment: String = ProtocolConstants.PUSH_ENV_PRODUCTION,
        topic: String = "",
    ) {
        val trimmedToken = token.trim()
        if (trimmedToken.isEmpty()) {
            clear()
            return
        }
        val normalizedPlatform = platform.trim().lowercase()
            .ifEmpty { ProtocolConstants.PUSH_PLATFORM_FCM }
        val normalizedEnv = environment.trim().lowercase()
            .ifEmpty { ProtocolConstants.PUSH_ENV_PRODUCTION }
        runCatching {
            prefs.edit()
                .putString(KEY_PLATFORM, normalizedPlatform)
                .putString(KEY_ALERT_TOKEN, trimmedToken)
                .putString(KEY_ENVIRONMENT, normalizedEnv)
                .putString(KEY_TOPIC, topic.trim())
                .apply()
        }
    }

    fun clear() {
        runCatching {
            prefs.edit()
                .remove(KEY_PLATFORM)
                .remove(KEY_ALERT_TOKEN)
                .remove(KEY_ENVIRONMENT)
                .remove(KEY_TOPIC)
                .apply()
        }
    }

    private fun readString(key: String): String =
        runCatching { prefs.getString(key, "") }.getOrNull().orEmpty()

    companion object {
        private const val PREFS_NAME = "skein_push_token_prefs"
        private const val KEY_PLATFORM = "platform"
        private const val KEY_ALERT_TOKEN = "alert_token"
        private const val KEY_ENVIRONMENT = "environment"
        private const val KEY_TOPIC = "topic"
    }
}

/**
 * Pure, testable parser for sanitized remote push payloads delivered via FCM bridge or
 * UnifiedPush distributor. Accepts both flat JSON payloads and nested `data` / `notification`
 * envelopes emitted by `skeind`'s PushDispatcher.
 */
fun parseRemotePushPayload(
    rawJson: String,
    defaultLocale: String = "en-US",
): MobileNotificationEvent? {
    val trimmed = rawJson.trim()
    if (trimmed.isEmpty()) return null

    val rootObj = runCatching { ProtocolJson.parseToJsonElement(trimmed) as? JsonObject }
        .getOrNull() ?: return null
    val dataObj = rootObj["data"] as? JsonObject
    val notifObj = rootObj["notification"] as? JsonObject

    fun readStringField(vararg keys: String): String {
        for (key in keys) {
            val fromData = (dataObj?.get(key) as? JsonPrimitive)?.contentOrNull?.trim()
            if (!fromData.isNullOrEmpty()) return fromData
            val fromRoot = (rootObj[key] as? JsonPrimitive)?.contentOrNull?.trim()
            if (!fromRoot.isNullOrEmpty()) return fromRoot
            val fromNotif = (notifObj?.get(key) as? JsonPrimitive)?.contentOrNull?.trim()
            if (!fromNotif.isNullOrEmpty()) return fromNotif
        }
        return ""
    }

    fun readBooleanField(key: String, default: Boolean): Boolean {
        val fromData = (dataObj?.get(key) as? JsonPrimitive)?.let { it.booleanOrNull ?: it.contentOrNull?.toBooleanStrictOrNull() }
        if (fromData != null) return fromData
        val fromRoot = (rootObj[key] as? JsonPrimitive)?.let { it.booleanOrNull ?: it.contentOrNull?.toBooleanStrictOrNull() }
        if (fromRoot != null) return fromRoot
        return default
    }

    fun readIntField(key: String, default: Int): Int {
        val fromData = (dataObj?.get(key) as? JsonPrimitive)?.let { it.intOrNull ?: it.contentOrNull?.toIntOrNull() }
        if (fromData != null) return fromData
        val fromRoot = (rootObj[key] as? JsonPrimitive)?.let { it.intOrNull ?: it.contentOrNull?.toIntOrNull() }
        if (fromRoot != null) return fromRoot
        return default
    }

    val rawEvent = readStringField("skein_event", "event").lowercase()
    val mappedKind = when (rawEvent) {
        ProtocolConstants.PUSH_EVENT_APPROVAL,
        "waiting_approval",
        "waiting_for_approval",
        -> MobileNotificationKind.APPROVAL

        ProtocolConstants.PUSH_EVENT_INPUT,
        "question",
        "waiting_input",
        "waiting_for_input",
        -> MobileNotificationKind.INPUT

        ProtocolConstants.PUSH_EVENT_DONE,
        "completed",
        -> MobileNotificationKind.DONE

        ProtocolConstants.PUSH_EVENT_ERROR,
        "failed",
        -> MobileNotificationKind.ERROR

        ProtocolConstants.PUSH_EVENT_PEER_ALERT -> MobileNotificationKind.PEER_ALERT

        "security_alert",
        "security",
        -> MobileNotificationKind.SECURITY_ALERT

        else -> null
    }

    val locale = sanitizePushText(readStringField("locale"), 32).ifBlank { defaultLocale }
    val rawTitle = sanitizePushText(readStringField("title"), MAX_PUSH_TITLE_CHARS)
    val rawBody = sanitizePushText(readStringField("body"), MAX_PUSH_BODY_CHARS)
    val sessionId = sanitizePushIdentifier(readStringField("session_id"))
    val hostId = sanitizePushIdentifier(readStringField("host_id"))
    val hostName = sanitizePushText(readStringField("host_name"), MAX_PUSH_ID_CHARS)
    val projectName = sanitizePushText(readStringField("project_name"), MAX_PUSH_ID_CHARS)
    val boundary = sanitizePushIdentifier(readStringField("boundary"))
    val seq = sanitizePushIdentifier(readStringField("seq"))
    val explicitId = sanitizePushIdentifier(readStringField("id", "event_id"))
    val rawDeepLink = readStringField("deep_link")

    if (mappedKind == null && rawTitle.isEmpty() && rawBody.isEmpty()) {
        return null
    }

    val kind = mappedKind ?: MobileNotificationKind.DONE
    val title = rawTitle.ifBlank { AndroidNotificationBridge.fallbackTitleForKind(kind, locale) }
    val body = rawBody.ifBlank { fallbackRemotePushBody(kind, locale) }
    val deepLinkUri = AndroidNotificationBridge.sanitizeDeepLink(rawDeepLink, kind, sessionId)
    val eventId = explicitId.ifBlank {
        val target = sessionId.ifBlank { hostId.ifBlank { "global" } }
        val suffix = seq.ifBlank { "${title.hashCode()}:${body.hashCode()}" }
        "push:${kind.name.lowercase()}:$target:$suffix"
    }

    return MobileNotificationEvent(
        id = eventId,
        kind = kind,
        title = title,
        body = body,
        sessionId = sessionId,
        hostId = hostId,
        hostName = hostName,
        projectName = projectName,
        boundary = boundary,
        deepLinkUri = deepLinkUri,
        vibrate = readBooleanField("vibrate", default = true),
        badgeCount = readIntField("badge_count", default = 0).coerceAtLeast(0),
        locale = locale,
    )
}

private fun sanitizePushText(raw: String, maxChars: Int): String {
    if (raw.isBlank()) return ""
    val sb = StringBuilder(minOf(raw.length, maxChars))
    var prevSpace = false
    for (ch in raw) {
        val normalized = when {
            ch == '\r' || ch == '\n' || ch == '\t' -> ' '
            ch.code < 0x20 || ch.code == 0x7F -> continue
            else -> ch
        }
        if (normalized == ' ') {
            if (sb.isEmpty() || prevSpace) continue
            prevSpace = true
        } else {
            prevSpace = false
        }
        sb.append(normalized)
        if (sb.length >= maxChars) break
    }
    return sb.toString().trim()
}

private fun sanitizePushIdentifier(raw: String): String =
    sanitizePushText(raw, MAX_PUSH_ID_CHARS).filterNot { it.isWhitespace() }

private fun fallbackRemotePushBody(kind: MobileNotificationKind, locale: String): String {
    val isZh = isChineseLiveLocale(locale)
    return when (kind) {
        MobileNotificationKind.APPROVAL -> if (isZh) "打开 Skein 审批此请求。" else "Open Skein to review this approval."
        MobileNotificationKind.INPUT -> if (isZh) "打开 Skein 回复智能体提问。" else "Open Skein to answer the agent prompt."
        MobileNotificationKind.DONE -> if (isZh) "智能体会话已完成当前任务。" else "Agent session finished its task."
        MobileNotificationKind.ERROR -> if (isZh) "智能体会话遇到错误，请查看详情。" else "Agent session encountered an error."
        MobileNotificationKind.PEER_ALERT -> if (isZh) "收到一条新的协同告警消息。" else "New peer collaboration alert received."
        MobileNotificationKind.SECURITY_ALERT -> if (isZh) "检测到主机安全校验异常，请核查。" else "Host security verification failed. Review immediately."
    }
}

/**
 * Zero-GMS-lock-in remote push BroadcastReceiver supporting both UnifiedPush distributor intents
 * and internal Skein push relay intents (`android:exported="false"` in AndroidManifest.xml).
 */
class SkeinPushReceiver : BroadcastReceiver() {

    override fun onReceive(context: Context, intent: Intent?) {
        try {
            val action = intent?.action ?: return
            when (action) {
                ACTION_PUSH_TOKEN_UPDATED,
                ACTION_UNIFIEDPUSH_NEW_ENDPOINT,
                -> handleTokenUpdate(context, intent)

                ACTION_UNIFIEDPUSH_UNREGISTERED -> handleUnregistered(context)

                ACTION_PUSH_MESSAGE,
                ACTION_UNIFIEDPUSH_MESSAGE,
                -> handlePushMessage(context, intent)
            }
        } catch (_: Throwable) {
            // Never crash BroadcastReceiver delivery on malformed extras or OEM quirks.
        }
    }

    private fun handleTokenUpdate(context: Context, intent: Intent) {
        val token = intent.getStringExtra(EXTRA_TOKEN)?.trim().orEmpty()
            .ifBlank { intent.getStringExtra(EXTRA_ENDPOINT)?.trim().orEmpty() }
        if (token.isEmpty()) return

        val platform = intent.getStringExtra(EXTRA_PLATFORM)?.trim()?.lowercase().orEmpty()
            .ifBlank { ProtocolConstants.PUSH_PLATFORM_FCM }
        val environment = intent.getStringExtra(EXTRA_ENVIRONMENT)?.trim()?.lowercase().orEmpty()
            .ifBlank { ProtocolConstants.PUSH_ENV_PRODUCTION }
        val topic = intent.getStringExtra(EXTRA_TOPIC)?.trim().orEmpty()

        AndroidPushTokenStore(context).saveAlertToken(
            platform = platform,
            token = token,
            environment = environment,
            topic = topic,
        )
        activePushTokenSource?.updateAlertToken(
            platform = platform,
            token = token,
            environment = environment,
            topic = topic,
        )
    }

    private fun handleUnregistered(context: Context) {
        AndroidPushTokenStore(context).clear()
        activePushTokenSource?.update { it.copy(alertToken = "") }
    }

    private fun handlePushMessage(context: Context, intent: Intent) {
        val rawJson = intent.getStringExtra(EXTRA_PAYLOAD)?.trim().orEmpty()
            .ifBlank { intent.getStringExtra(EXTRA_MESSAGE)?.trim().orEmpty() }
            .ifBlank {
                intent.getByteArrayExtra(EXTRA_BYTES_MESSAGE)
                    ?.toString(Charsets.UTF_8)
                    ?.trim()
                    .orEmpty()
            }
        if (rawJson.isEmpty()) return

        val appPrefs = SharedPreferencesAppPreferences(context)
        val notifPrefs = appPrefs.getNotificationPrefs()
        val effectiveLocale = resolveEffectiveLocaleTag(appPrefs.getLanguage().tag)
        val parsed = parseRemotePushPayload(rawJson, defaultLocale = effectiveLocale) ?: return

        val bridge = activeNotificationBridge
            ?: AndroidNotificationBridge.getActiveInstance()
            ?: AndroidNotificationBridge(context)

        val shouldSuppressForForeground = parsed.kind != MobileNotificationKind.SECURITY_ALERT &&
            (bridge as? AndroidNotificationBridge)?.isAppInForeground == true &&
            notifPrefs.onlyWhenBackground

        if (notifPrefs.isEnabledFor(parsed.kind) && !shouldSuppressForForeground) {
            bridge.notify(parsed.copy(vibrate = notifPrefs.vibrate && parsed.vibrate))
        }

        activeOnWakeNetwork?.invoke()
    }

    companion object {
        const val ACTION_PUSH_TOKEN_UPDATED = "io.github.xinghe98.skein.action.PUSH_TOKEN_UPDATED"
        const val ACTION_PUSH_MESSAGE = "io.github.xinghe98.skein.action.PUSH_MESSAGE"
        const val ACTION_UNIFIEDPUSH_NEW_ENDPOINT = "org.unifiedpush.android.connector.NEW_ENDPOINT"
        const val ACTION_UNIFIEDPUSH_MESSAGE = "org.unifiedpush.android.connector.MESSAGE"
        const val ACTION_UNIFIEDPUSH_UNREGISTERED = "org.unifiedpush.android.connector.UNREGISTERED"

        const val EXTRA_TOKEN = "token"
        const val EXTRA_ENDPOINT = "endpoint"
        const val EXTRA_PLATFORM = "platform"
        const val EXTRA_ENVIRONMENT = "environment"
        const val EXTRA_TOPIC = "topic"
        const val EXTRA_PAYLOAD = "payload"
        const val EXTRA_MESSAGE = "message"
        const val EXTRA_BYTES_MESSAGE = "bytesMessage"

        @Volatile
        private var activeNotificationBridge: NotificationBridge? = null

        @Volatile
        private var activePushTokenSource: MutablePushTokenSource? = null

        @Volatile
        private var activeOnWakeNetwork: (() -> Unit)? = null

        fun registerActiveRuntime(
            notificationBridge: NotificationBridge?,
            pushTokenSource: MutablePushTokenSource?,
            onWakeNetwork: (() -> Unit)? = null,
        ) {
            activeNotificationBridge = notificationBridge
            activePushTokenSource = pushTokenSource
            activeOnWakeNetwork = onWakeNetwork
        }

        fun clearActiveRuntime() {
            activeNotificationBridge = null
            activePushTokenSource = null
            activeOnWakeNetwork = null
        }
    }
}
