package io.github.xinghe98.skein.state

import android.content.Context
import android.content.SharedPreferences
import io.github.xinghe98.skein.audio.NotificationSoundPrefs
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder

class SharedPreferencesAppPreferences internal constructor(
    private val prefs: SharedPreferences,
) : AppPreferences {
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
    }
}
