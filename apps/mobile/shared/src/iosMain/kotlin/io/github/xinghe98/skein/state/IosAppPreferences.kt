package io.github.xinghe98.skein.state

import io.github.xinghe98.skein.audio.NotificationSoundPrefs
import io.github.xinghe98.skein.bridge.MobileNotificationPrefs
import io.github.xinghe98.skein.platform.PlatformLock
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import platform.Foundation.NSUUID
import platform.Foundation.NSUserDefaults

/**
 * iOS NSUserDefaults-backed UI preferences matching Android [SharedPreferencesAppPreferences].
 */
class IosAppPreferences(
    private val defaults: NSUserDefaults = NSUserDefaults.standardUserDefaults,
) : AppPreferences {

    private val deviceIdLock = PlatformLock()

    private fun readBool(key: String, defaultValue: Boolean): Boolean =
        if (defaults.objectForKey(key) == null) defaultValue else defaults.boolForKey(key)

    override fun getThemeId(): SkeinThemeId =
        SkeinThemeId.fromId(defaults.stringForKey(KEY_THEME))

    override fun setThemeId(theme: SkeinThemeId) {
        defaults.setObject(theme.id, forKey = KEY_THEME)
    }

    override fun getLanguage(): AppLanguage =
        AppLanguage.fromTag(defaults.stringForKey(KEY_LANGUAGE))

    override fun setLanguage(language: AppLanguage) {
        defaults.setObject(language.tag, forKey = KEY_LANGUAGE)
    }

    override fun isDemoMode(): Boolean = readBool(KEY_DEMO_MODE, false)

    override fun setDemoMode(enabled: Boolean) {
        defaults.setBool(enabled, forKey = KEY_DEMO_MODE)
    }

    override fun getSessionGroupMode(): SessionGroupMode =
        SessionGroupMode.fromWireValue(defaults.stringForKey(KEY_SIDEBAR_VIEW))

    override fun setSessionGroupMode(mode: SessionGroupMode) {
        defaults.setObject(mode.wireValue, forKey = KEY_SIDEBAR_VIEW)
    }

    override fun getSessionSortOrder(): SessionSortOrder =
        SessionSortOrder.fromWireValue(defaults.stringForKey(KEY_SIDEBAR_SORT))

    override fun setSessionSortOrder(order: SessionSortOrder) {
        defaults.setObject(order.wireValue, forKey = KEY_SIDEBAR_SORT)
    }

    override fun getSidebarView(): SidebarViewMode =
        SidebarViewMode.fromGroupMode(getSessionGroupMode())

    override fun setSidebarView(mode: SidebarViewMode) {
        setSessionGroupMode(if (mode == SidebarViewMode.ATTENTION) SessionGroupMode.ATTENTION else SessionGroupMode.PROJECTS)
    }

    override fun isInsetCards(): Boolean = readBool(KEY_INSET_CARDS, true)

    override fun setInsetCards(enabled: Boolean) {
        defaults.setBool(enabled, forKey = KEY_INSET_CARDS)
    }

    override fun getDiffOrder(): DiffOrderMode =
        DiffOrderMode.fromId(defaults.stringForKey(KEY_DIFF_ORDER))

    override fun setDiffOrder(mode: DiffOrderMode) {
        defaults.setObject(mode.id, forKey = KEY_DIFF_ORDER)
    }

    override fun getDefaultHarness(): String =
        defaults.stringForKey(KEY_DEFAULT_HARNESS)?.ifBlank { ProtocolConstants.HARNESS_CODEX }
            ?: ProtocolConstants.HARNESS_CODEX

    override fun setDefaultHarness(harness: String) {
        defaults.setObject(harness, forKey = KEY_DEFAULT_HARNESS)
    }

    override fun getDefaultAccessMode(): String =
        defaults.stringForKey(KEY_DEFAULT_ACCESS_MODE)?.ifBlank { ProtocolConstants.ACCESS_FULL_AUTO }
            ?: ProtocolConstants.ACCESS_FULL_AUTO

    override fun setDefaultAccessMode(mode: String) {
        defaults.setObject(mode, forKey = KEY_DEFAULT_ACCESS_MODE)
    }

    override fun getApprovalPolicy(): ApprovalPolicyMode =
        ApprovalPolicyMode.fromId(defaults.stringForKey(KEY_APPROVAL_POLICY))

    override fun setApprovalPolicy(mode: ApprovalPolicyMode) {
        defaults.setObject(mode.id, forKey = KEY_APPROVAL_POLICY)
    }

    override fun getStarredModels(): Set<String> =
        defaults.stringForKey(KEY_STARRED_MODELS)
            ?.split('\n')
            ?.map { it.trim() }
            ?.filter { it.isNotEmpty() }
            ?.toSet()
            .orEmpty()

    override fun setStarredModels(models: Set<String>) {
        defaults.setObject(models.sorted().joinToString("\n"), forKey = KEY_STARRED_MODELS)
    }

    override fun getSoundPrefs(): NotificationSoundPrefs =
        NotificationSoundPrefs(
            enabled = readBool(KEY_SOUND_ENABLED, true),
            onDone = readBool(KEY_SOUND_ON_DONE, true),
            onInput = readBool(KEY_SOUND_ON_INPUT, true),
            onAttention = readBool(KEY_SOUND_ON_ATTENTION, true),
        )

    override fun setSoundPrefs(prefs: NotificationSoundPrefs) {
        defaults.setBool(prefs.enabled, forKey = KEY_SOUND_ENABLED)
        defaults.setBool(prefs.onDone, forKey = KEY_SOUND_ON_DONE)
        defaults.setBool(prefs.onInput, forKey = KEY_SOUND_ON_INPUT)
        defaults.setBool(prefs.onAttention, forKey = KEY_SOUND_ON_ATTENTION)
    }

    override fun isLiveUpdatesEnabled(): Boolean = readBool(KEY_LIVE_UPDATES_ENABLED, true)

    override fun setLiveUpdatesEnabled(enabled: Boolean) {
        defaults.setBool(enabled, forKey = KEY_LIVE_UPDATES_ENABLED)
    }

    override fun getNotificationPrefs(): MobileNotificationPrefs =
        MobileNotificationPrefs(
            enabled = readBool(KEY_NOTIF_ENABLED, true),
            onApproval = readBool(KEY_NOTIF_ON_APPROVAL, true),
            onInput = readBool(KEY_NOTIF_ON_INPUT, true),
            onDone = readBool(KEY_NOTIF_ON_DONE, true),
            onError = readBool(KEY_NOTIF_ON_ERROR, true),
            onPeerAlert = readBool(KEY_NOTIF_ON_PEER_ALERT, true),
            onlyWhenBackground = readBool(KEY_NOTIF_ONLY_WHEN_BG, true),
            vibrate = readBool(KEY_NOTIF_VIBRATE, true),
            remotePushEnabled = readBool(KEY_NOTIF_REMOTE_PUSH, true),
        )

    override fun setNotificationPrefs(prefs: MobileNotificationPrefs) {
        defaults.setBool(prefs.enabled, forKey = KEY_NOTIF_ENABLED)
        defaults.setBool(prefs.onApproval, forKey = KEY_NOTIF_ON_APPROVAL)
        defaults.setBool(prefs.onInput, forKey = KEY_NOTIF_ON_INPUT)
        defaults.setBool(prefs.onDone, forKey = KEY_NOTIF_ON_DONE)
        defaults.setBool(prefs.onError, forKey = KEY_NOTIF_ON_ERROR)
        defaults.setBool(prefs.onPeerAlert, forKey = KEY_NOTIF_ON_PEER_ALERT)
        defaults.setBool(prefs.onlyWhenBackground, forKey = KEY_NOTIF_ONLY_WHEN_BG)
        defaults.setBool(prefs.vibrate, forKey = KEY_NOTIF_VIBRATE)
        defaults.setBool(prefs.remotePushEnabled, forKey = KEY_NOTIF_REMOTE_PUSH)
    }

    override fun isAutoSummonPeek(): Boolean = readBool(KEY_AUTO_SUMMON_PEEK, false)

    override fun setAutoSummonPeek(enabled: Boolean) {
        defaults.setBool(enabled, forKey = KEY_AUTO_SUMMON_PEEK)
    }

    override fun isDoneInSightQuiet(): Boolean = readBool(KEY_DONE_IN_SIGHT_QUIET, true)

    override fun setDoneInSightQuiet(enabled: Boolean) {
        defaults.setBool(enabled, forKey = KEY_DONE_IN_SIGHT_QUIET)
    }

    override fun isWaitingEscalationEnabled(): Boolean = readBool(KEY_WAITING_ESCALATION_ENABLED, true)

    override fun setWaitingEscalationEnabled(enabled: Boolean) {
        defaults.setBool(enabled, forKey = KEY_WAITING_ESCALATION_ENABLED)
    }

    override fun isChattyMuteSuggestionEnabled(): Boolean = readBool(KEY_CHATTY_MUTE_SUGGESTION_ENABLED, true)

    override fun setChattyMuteSuggestionEnabled(enabled: Boolean) {
        defaults.setBool(enabled, forKey = KEY_CHATTY_MUTE_SUGGESTION_ENABLED)
    }

    override fun getComposerDraftsJson(): String =
        defaults.stringForKey(KEY_COMPOSER_DRAFTS_JSON).orEmpty()

    override fun setComposerDraftsJson(raw: String) {
        if (raw.isBlank()) {
            defaults.removeObjectForKey(KEY_COMPOSER_DRAFTS_JSON)
        } else {
            defaults.setObject(raw, forKey = KEY_COMPOSER_DRAFTS_JSON)
        }
    }

    override fun getOrCreateDeviceId(): String = deviceIdLock.withLock {
        val existing = defaults.stringForKey(KEY_PUSH_DEVICE_ID)?.trim().orEmpty()
        if (existing.isNotEmpty()) {
            return@withLock existing
        }
        val generated = NSUUID().UUIDString()
        defaults.setObject(generated, forKey = KEY_PUSH_DEVICE_ID)
        generated
    }

    companion object {
        private const val KEY_THEME = "skein.ui.theme_id"
        private const val KEY_LANGUAGE = "skein.ui.language_tag"
        private const val KEY_DEMO_MODE = "skein.ui.demo_mode"
        private const val KEY_SIDEBAR_VIEW = "skein.ui.sidebar_view"
        private const val KEY_SIDEBAR_SORT = "skein.ui.sidebar_sort"
        private const val KEY_INSET_CARDS = "skein.ui.inset_cards"
        private const val KEY_DIFF_ORDER = "skein.ui.diff_order"
        private const val KEY_DEFAULT_HARNESS = "skein.ui.default_harness"
        private const val KEY_DEFAULT_ACCESS_MODE = "skein.ui.default_access_mode"
        private const val KEY_APPROVAL_POLICY = "skein.ui.approval_policy"
        private const val KEY_STARRED_MODELS = "skein.ui.starred_models"
        private const val KEY_SOUND_ENABLED = "skein.ui.sound_enabled"
        private const val KEY_SOUND_ON_DONE = "skein.ui.sound_on_done"
        private const val KEY_SOUND_ON_INPUT = "skein.ui.sound_on_input"
        private const val KEY_SOUND_ON_ATTENTION = "skein.ui.sound_on_attention"
        private const val KEY_LIVE_UPDATES_ENABLED = "skein.ui.live_updates_enabled"
        private const val KEY_NOTIF_ENABLED = "skein.notif.enabled"
        private const val KEY_NOTIF_ON_APPROVAL = "skein.notif.on_approval"
        private const val KEY_NOTIF_ON_INPUT = "skein.notif.on_input"
        private const val KEY_NOTIF_ON_DONE = "skein.notif.on_done"
        private const val KEY_NOTIF_ON_ERROR = "skein.notif.on_error"
        private const val KEY_NOTIF_ON_PEER_ALERT = "skein.notif.on_peer_alert"
        private const val KEY_NOTIF_ONLY_WHEN_BG = "skein.notif.only_when_background"
        private const val KEY_NOTIF_VIBRATE = "skein.notif.vibrate"
        private const val KEY_NOTIF_REMOTE_PUSH = "skein.notif.remote_push_enabled"
        private const val KEY_AUTO_SUMMON_PEEK = "skein.notif.auto_summon_peek"
        private const val KEY_DONE_IN_SIGHT_QUIET = "skein.notif.done_in_sight_quiet"
        private const val KEY_WAITING_ESCALATION_ENABLED = "skein.notif.waiting_escalation_enabled"
        private const val KEY_CHATTY_MUTE_SUGGESTION_ENABLED = "skein.notif.chatty_mute_suggestion_enabled"
        private const val KEY_PUSH_DEVICE_ID = "skein.push.device_id"
        private const val KEY_COMPOSER_DRAFTS_JSON = "skein.composer.drafts_json"
    }
}
