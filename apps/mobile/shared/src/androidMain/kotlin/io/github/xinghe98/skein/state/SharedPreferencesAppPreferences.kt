package io.github.xinghe98.skein.state

import android.content.Context
import android.content.SharedPreferences
import io.github.xinghe98.skein.audio.NotificationSoundPrefs
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder

class SharedPreferencesAppPreferences(
    context: Context,
) : AppPreferences {
    private val prefs: SharedPreferences =
        context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)

    override fun getThemeId(): SkeinThemeId =
        SkeinThemeId.fromId(prefs.getString(KEY_THEME, null))

    override fun setThemeId(theme: SkeinThemeId) {
        prefs.edit().putString(KEY_THEME, theme.id).apply()
    }

    override fun getLanguage(): AppLanguage =
        AppLanguage.fromTag(prefs.getString(KEY_LANGUAGE, null))

    override fun setLanguage(language: AppLanguage) {
        prefs.edit().putString(KEY_LANGUAGE, language.tag).apply()
    }

    override fun isDemoMode(): Boolean =
        prefs.getBoolean(KEY_DEMO_MODE, false)

    override fun setDemoMode(enabled: Boolean) {
        prefs.edit().putBoolean(KEY_DEMO_MODE, enabled).apply()
    }

    override fun getSessionGroupMode(): SessionGroupMode =
        SessionGroupMode.fromWireValue(prefs.getString(KEY_SIDEBAR_VIEW, null))

    override fun setSessionGroupMode(mode: SessionGroupMode) {
        prefs.edit().putString(KEY_SIDEBAR_VIEW, mode.wireValue).apply()
    }

    override fun getSessionSortOrder(): SessionSortOrder =
        SessionSortOrder.fromWireValue(prefs.getString(KEY_SIDEBAR_SORT, null))

    override fun setSessionSortOrder(order: SessionSortOrder) {
        prefs.edit().putString(KEY_SIDEBAR_SORT, order.wireValue).apply()
    }

    override fun getSidebarView(): SidebarViewMode =
        SidebarViewMode.fromGroupMode(getSessionGroupMode())

    override fun setSidebarView(mode: SidebarViewMode) {
        setSessionGroupMode(if (mode == SidebarViewMode.ATTENTION) SessionGroupMode.ATTENTION else SessionGroupMode.PROJECTS)
    }

    override fun isInsetCards(): Boolean =
        prefs.getBoolean(KEY_INSET_CARDS, true)

    override fun setInsetCards(enabled: Boolean) {
        prefs.edit().putBoolean(KEY_INSET_CARDS, enabled).apply()
    }

    override fun getDiffOrder(): DiffOrderMode =
        DiffOrderMode.fromId(prefs.getString(KEY_DIFF_ORDER, null))

    override fun setDiffOrder(mode: DiffOrderMode) {
        prefs.edit().putString(KEY_DIFF_ORDER, mode.id).apply()
    }

    override fun getDefaultHarness(): String =
        prefs.getString(KEY_DEFAULT_HARNESS, ProtocolConstants.HARNESS_CODEX)
            ?.ifBlank { ProtocolConstants.HARNESS_CODEX }
            ?: ProtocolConstants.HARNESS_CODEX

    override fun setDefaultHarness(harness: String) {
        prefs.edit().putString(KEY_DEFAULT_HARNESS, harness).apply()
    }

    override fun getDefaultAccessMode(): String =
        prefs.getString(KEY_DEFAULT_ACCESS_MODE, ProtocolConstants.ACCESS_FULL_AUTO)
            ?.ifBlank { ProtocolConstants.ACCESS_FULL_AUTO }
            ?: ProtocolConstants.ACCESS_FULL_AUTO

    override fun setDefaultAccessMode(mode: String) {
        prefs.edit().putString(KEY_DEFAULT_ACCESS_MODE, mode).apply()
    }

    override fun getApprovalPolicy(): ApprovalPolicyMode =
        ApprovalPolicyMode.fromId(prefs.getString(KEY_APPROVAL_POLICY, null))

    override fun setApprovalPolicy(mode: ApprovalPolicyMode) {
        prefs.edit().putString(KEY_APPROVAL_POLICY, mode.id).apply()
    }

    override fun getStarredModels(): Set<String> =
        prefs.getStringSet(KEY_STARRED_MODELS, emptySet())?.toSet().orEmpty()

    override fun setStarredModels(models: Set<String>) {
        prefs.edit().putStringSet(KEY_STARRED_MODELS, models.toSet()).apply()
    }

    override fun getSoundPrefs(): NotificationSoundPrefs =
        NotificationSoundPrefs(
            enabled = prefs.getBoolean(KEY_SOUND_ENABLED, true),
            onDone = prefs.getBoolean(KEY_SOUND_ON_DONE, true),
            onInput = prefs.getBoolean(KEY_SOUND_ON_INPUT, true),
            onAttention = prefs.getBoolean(KEY_SOUND_ON_ATTENTION, true),
        )

    override fun setSoundPrefs(prefs: NotificationSoundPrefs) {
        this.prefs.edit()
            .putBoolean(KEY_SOUND_ENABLED, prefs.enabled)
            .putBoolean(KEY_SOUND_ON_DONE, prefs.onDone)
            .putBoolean(KEY_SOUND_ON_INPUT, prefs.onInput)
            .putBoolean(KEY_SOUND_ON_ATTENTION, prefs.onAttention)
            .apply()
    }

    override fun isLiveUpdatesEnabled(): Boolean =
        prefs.getBoolean(KEY_LIVE_UPDATES_ENABLED, true)

    override fun setLiveUpdatesEnabled(enabled: Boolean) {
        prefs.edit().putBoolean(KEY_LIVE_UPDATES_ENABLED, enabled).apply()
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
