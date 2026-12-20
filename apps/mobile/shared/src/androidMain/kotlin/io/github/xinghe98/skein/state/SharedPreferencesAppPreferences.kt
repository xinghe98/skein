package io.github.xinghe98.skein.state

import android.content.Context
import android.content.SharedPreferences
import io.github.xinghe98.skein.audio.NotificationSoundPrefs
import io.github.xinghe98.skein.bridge.MobileNotificationPrefs
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import java.util.UUID

class SharedPreferencesAppPreferences internal constructor(
    private val prefs: SharedPreferences,
) : AppPreferences {
    private val deviceIdLock = Any()

    @Volatile
    private var cachedDeviceId: String? = null

    constructor(context: Context) : this(
        context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE),
    )

    private fun readString(key: String, default: String? = null): String? =
        runCatching { prefs.getString(key, default) }.getOrDefault(default)

    private fun readBoolean(key: String, default: Boolean): Boolean =
        runCatching { prefs.getBoolean(key, default) }.getOrDefault(default)

    @Suppress("unused")
    private fun readInt(key: String, default: Int): Int =
        runCatching { prefs.getInt(key, default) }.getOrDefault(default)

    private fun readStringSet(key: String): Set<String> =
        runCatching {
            (prefs.getStringSet(key, emptySet()) as? Set<*>)
                ?.filterIsInstance<String>()
                ?.toSet()
                .orEmpty()
        }.getOrDefault(emptySet())

    private inline fun editSafely(block: SharedPreferences.Editor.() -> Unit) {
        runCatching {
            val editor = prefs.edit()
            editor.block()
            editor.apply()
        }
    }

    override fun getThemeId(): SkeinThemeId =
        SkeinThemeId.fromId(readString(KEY_THEME, null))

    override fun setThemeId(theme: SkeinThemeId) {
        editSafely { putString(KEY_THEME, theme.id) }
    }

    override fun getLanguage(): AppLanguage =
        AppLanguage.fromTag(readString(KEY_LANGUAGE, null))

    override fun setLanguage(language: AppLanguage) {
        editSafely { putString(KEY_LANGUAGE, language.tag) }
    }

    override fun isDemoMode(): Boolean =
        readBoolean(KEY_DEMO_MODE, false)

    override fun setDemoMode(enabled: Boolean) {
        editSafely { putBoolean(KEY_DEMO_MODE, enabled) }
    }

    override fun getSessionGroupMode(): SessionGroupMode =
        SessionGroupMode.fromWireValue(readString(KEY_SIDEBAR_VIEW, null))

    override fun setSessionGroupMode(mode: SessionGroupMode) {
        editSafely { putString(KEY_SIDEBAR_VIEW, mode.wireValue) }
    }

    override fun getSessionSortOrder(): SessionSortOrder =
        SessionSortOrder.fromWireValue(readString(KEY_SIDEBAR_SORT, null))

    override fun setSessionSortOrder(order: SessionSortOrder) {
        editSafely { putString(KEY_SIDEBAR_SORT, order.wireValue) }
    }

    override fun getSidebarView(): SidebarViewMode =
        SidebarViewMode.fromGroupMode(getSessionGroupMode())

    override fun setSidebarView(mode: SidebarViewMode) {
        setSessionGroupMode(if (mode == SidebarViewMode.ATTENTION) SessionGroupMode.ATTENTION else SessionGroupMode.PROJECTS)
    }

    override fun isInsetCards(): Boolean =
        readBoolean(KEY_INSET_CARDS, true)

    override fun setInsetCards(enabled: Boolean) {
        editSafely { putBoolean(KEY_INSET_CARDS, enabled) }
    }

    override fun getDiffOrder(): DiffOrderMode =
        DiffOrderMode.fromId(readString(KEY_DIFF_ORDER, null))

    override fun setDiffOrder(mode: DiffOrderMode) {
        editSafely { putString(KEY_DIFF_ORDER, mode.id) }
    }

    override fun getDefaultHarness(): String =
        readString(KEY_DEFAULT_HARNESS, ProtocolConstants.HARNESS_CODEX)
            ?.ifBlank { ProtocolConstants.HARNESS_CODEX }
            ?: ProtocolConstants.HARNESS_CODEX

    override fun setDefaultHarness(harness: String) {
        editSafely { putString(KEY_DEFAULT_HARNESS, harness) }
    }

    override fun getDefaultAccessMode(): String =
        readString(KEY_DEFAULT_ACCESS_MODE, ProtocolConstants.ACCESS_FULL_AUTO)
            ?.ifBlank { ProtocolConstants.ACCESS_FULL_AUTO }
            ?: ProtocolConstants.ACCESS_FULL_AUTO

    override fun setDefaultAccessMode(mode: String) {
        editSafely { putString(KEY_DEFAULT_ACCESS_MODE, mode) }
    }

    override fun getApprovalPolicy(): ApprovalPolicyMode =
        ApprovalPolicyMode.fromId(readString(KEY_APPROVAL_POLICY, null))

    override fun setApprovalPolicy(mode: ApprovalPolicyMode) {
        editSafely { putString(KEY_APPROVAL_POLICY, mode.id) }
    }

    override fun getStarredModels(): Set<String> =
        readStringSet(KEY_STARRED_MODELS)

    override fun setStarredModels(models: Set<String>) {
        editSafely { putStringSet(KEY_STARRED_MODELS, models.toSet()) }
    }

    override fun getSoundPrefs(): NotificationSoundPrefs =
        NotificationSoundPrefs(
            enabled = readBoolean(KEY_SOUND_ENABLED, true),
            onDone = readBoolean(KEY_SOUND_ON_DONE, true),
            onInput = readBoolean(KEY_SOUND_ON_INPUT, true),
            onAttention = readBoolean(KEY_SOUND_ON_ATTENTION, true),
        )

    override fun setSoundPrefs(prefs: NotificationSoundPrefs) {
        editSafely {
            putBoolean(KEY_SOUND_ENABLED, prefs.enabled)
            putBoolean(KEY_SOUND_ON_DONE, prefs.onDone)
            putBoolean(KEY_SOUND_ON_INPUT, prefs.onInput)
            putBoolean(KEY_SOUND_ON_ATTENTION, prefs.onAttention)
        }
    }

    override fun isLiveUpdatesEnabled(): Boolean =
        readBoolean(KEY_LIVE_UPDATES_ENABLED, true)

    override fun setLiveUpdatesEnabled(enabled: Boolean) {
        editSafely { putBoolean(KEY_LIVE_UPDATES_ENABLED, enabled) }
    }

    override fun getNotificationPrefs(): MobileNotificationPrefs =
        MobileNotificationPrefs(
            enabled = readBoolean(KEY_NOTIF_ENABLED, true),
            onApproval = readBoolean(KEY_NOTIF_ON_APPROVAL, true),
            onInput = readBoolean(KEY_NOTIF_ON_INPUT, true),
            onDone = readBoolean(KEY_NOTIF_ON_DONE, true),
            onError = readBoolean(KEY_NOTIF_ON_ERROR, true),
            onPeerAlert = readBoolean(KEY_NOTIF_ON_PEER_ALERT, true),
            onlyWhenBackground = readBoolean(KEY_NOTIF_ONLY_WHEN_BACKGROUND, true),
            vibrate = readBoolean(KEY_NOTIF_VIBRATE, true),
            remotePushEnabled = readBoolean(KEY_NOTIF_REMOTE_PUSH_ENABLED, true),
        )

    override fun setNotificationPrefs(prefs: MobileNotificationPrefs) {
        editSafely {
            putBoolean(KEY_NOTIF_ENABLED, prefs.enabled)
            putBoolean(KEY_NOTIF_ON_APPROVAL, prefs.onApproval)
            putBoolean(KEY_NOTIF_ON_INPUT, prefs.onInput)
            putBoolean(KEY_NOTIF_ON_DONE, prefs.onDone)
            putBoolean(KEY_NOTIF_ON_ERROR, prefs.onError)
            putBoolean(KEY_NOTIF_ON_PEER_ALERT, prefs.onPeerAlert)
            putBoolean(KEY_NOTIF_ONLY_WHEN_BACKGROUND, prefs.onlyWhenBackground)
            putBoolean(KEY_NOTIF_VIBRATE, prefs.vibrate)
            putBoolean(KEY_NOTIF_REMOTE_PUSH_ENABLED, prefs.remotePushEnabled)
        }
    }

    override fun isAutoSummonPeek(): Boolean =
        readBoolean(KEY_AUTO_SUMMON_PEEK, false)

    override fun setAutoSummonPeek(enabled: Boolean) {
        editSafely { putBoolean(KEY_AUTO_SUMMON_PEEK, enabled) }
    }

    override fun isDoneInSightQuiet(): Boolean =
        readBoolean(KEY_DONE_IN_SIGHT_QUIET, true)

    override fun setDoneInSightQuiet(enabled: Boolean) {
        editSafely { putBoolean(KEY_DONE_IN_SIGHT_QUIET, enabled) }
    }

    override fun isWaitingEscalationEnabled(): Boolean =
        readBoolean(KEY_WAITING_ESCALATION_ENABLED, true)

    override fun setWaitingEscalationEnabled(enabled: Boolean) {
        editSafely { putBoolean(KEY_WAITING_ESCALATION_ENABLED, enabled) }
    }

    override fun isChattyMuteSuggestionEnabled(): Boolean =
        readBoolean(KEY_CHATTY_MUTE_SUGGESTION_ENABLED, true)

    override fun setChattyMuteSuggestionEnabled(enabled: Boolean) {
        editSafely { putBoolean(KEY_CHATTY_MUTE_SUGGESTION_ENABLED, enabled) }
    }

    override fun getComposerDraftsJson(): String =
        readString(KEY_COMPOSER_DRAFTS_JSON, "").orEmpty()

    override fun setComposerDraftsJson(raw: String) {
        editSafely {
            if (raw.isBlank()) {
                remove(KEY_COMPOSER_DRAFTS_JSON)
            } else {
                putString(KEY_COMPOSER_DRAFTS_JSON, raw)
            }
        }
    }

    override fun getOrCreateDeviceId(): String {
        val persisted = readString(KEY_PUSH_DEVICE_ID, null)?.trim()
        if (!persisted.isNullOrEmpty()) {
            cachedDeviceId = persisted
            return persisted
        }
        return synchronized(deviceIdLock) {
            val rechecked = readString(KEY_PUSH_DEVICE_ID, null)?.trim()
            if (!rechecked.isNullOrEmpty()) {
                cachedDeviceId = rechecked
                return@synchronized rechecked
            }
            val existingCached = cachedDeviceId?.trim()
            if (!existingCached.isNullOrEmpty()) {
                return@synchronized existingCached
            }
            val generated = UUID.randomUUID().toString()
            cachedDeviceId = generated
            editSafely { putString(KEY_PUSH_DEVICE_ID, generated) }
            generated
        }
    }

    companion object {
        private const val PREFS_NAME = "skein_ui_prefs"
        private const val KEY_THEME = "theme_id"
        private const val KEY_LANGUAGE = "language_tag"
        private const val KEY_DEMO_MODE = "demo_mode"
        private const val KEY_SIDEBAR_VIEW = "sidebar_view"
        private const val KEY_SIDEBAR_SORT = "sidebar_sort"
        private const val KEY_INSET_CARDS = "inset_cards"
        private const val KEY_DIFF_ORDER = "diff_order"
        private const val KEY_DEFAULT_HARNESS = "default_harness"
        private const val KEY_DEFAULT_ACCESS_MODE = "default_access_mode"
        private const val KEY_APPROVAL_POLICY = "approval_policy"
        private const val KEY_STARRED_MODELS = "starred_models"
        private const val KEY_SOUND_ENABLED = "sound_enabled"
        private const val KEY_SOUND_ON_DONE = "sound_on_done"
        private const val KEY_SOUND_ON_INPUT = "sound_on_input"
        private const val KEY_SOUND_ON_ATTENTION = "sound_on_attention"
        private const val KEY_LIVE_UPDATES_ENABLED = "live_updates_enabled"
        private const val KEY_NOTIF_ENABLED = "notif_enabled"
        private const val KEY_NOTIF_ON_APPROVAL = "notif_on_approval"
        private const val KEY_NOTIF_ON_INPUT = "notif_on_input"
        private const val KEY_NOTIF_ON_DONE = "notif_on_done"
        private const val KEY_NOTIF_ON_ERROR = "notif_on_error"
        private const val KEY_NOTIF_ON_PEER_ALERT = "notif_on_peer_alert"
        private const val KEY_NOTIF_ONLY_WHEN_BACKGROUND = "notif_only_when_background"
        private const val KEY_NOTIF_VIBRATE = "notif_vibrate"
        private const val KEY_NOTIF_REMOTE_PUSH_ENABLED = "notif_remote_push_enabled"
        private const val KEY_AUTO_SUMMON_PEEK = "notif_auto_summon_peek"
        private const val KEY_DONE_IN_SIGHT_QUIET = "notif_done_in_sight_quiet"
        private const val KEY_WAITING_ESCALATION_ENABLED = "notif_waiting_escalation_enabled"
        private const val KEY_CHATTY_MUTE_SUGGESTION_ENABLED = "notif_chatty_mute_suggestion_enabled"
        private const val KEY_PUSH_DEVICE_ID = "push_device_id"
        private const val KEY_COMPOSER_DRAFTS_JSON = "composer_drafts_json"
    }
}
