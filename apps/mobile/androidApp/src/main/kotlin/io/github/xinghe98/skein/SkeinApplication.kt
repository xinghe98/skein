package io.github.xinghe98.skein

import android.app.Application
import androidx.appcompat.app.AppCompatDelegate
import androidx.core.os.LocaleListCompat
import io.github.xinghe98.skein.audio.SkeinSoundPlayer
import io.github.xinghe98.skein.bridge.AndroidFluidCloudNotifier
import io.github.xinghe98.skein.bridge.AndroidLiveActivityBridge
import io.github.xinghe98.skein.security.KeystoreTokenStore
import io.github.xinghe98.skein.security.TokenStore
import io.github.xinghe98.skein.state.AppLanguage
import io.github.xinghe98.skein.state.AppPreferences
import io.github.xinghe98.skein.state.SharedPreferencesAppPreferences
import io.github.xinghe98.skein.state.SkeinAppViewModel

class SkeinApplication : Application() {
    lateinit var tokenStore: TokenStore
        private set

    lateinit var appPreferences: AppPreferences
        private set

    lateinit var liveActivityBridge: AndroidLiveActivityBridge
        private set

    lateinit var appViewModel: SkeinAppViewModel
        private set

    override fun onCreate() {
        super.onCreate()
        tokenStore = KeystoreTokenStore(this)
        appPreferences = SharedPreferencesAppPreferences(this)
        liveActivityBridge = AndroidLiveActivityBridge(
            renderer = AndroidFluidCloudNotifier(this),
        )
        AndroidLiveActivityBridge.setActiveInstance(liveActivityBridge)
        liveActivityBridge.setEnabled(appPreferences.isLiveUpdatesEnabled())
        applyAppLocale(appPreferences.getLanguage())
        appViewModel = SkeinAppViewModel(
            tokenStore = tokenStore,
            preferences = appPreferences,
            onLocaleApplied = { lang -> applyAppLocale(lang) },
            soundPlayer = SkeinSoundPlayer(
                initialPrefs = appPreferences.getSoundPrefs(),
                headlessMode = false,
            ),
            liveActivityBridge = liveActivityBridge,
        )
    }

    companion object {
        fun applyAppLocale(language: AppLanguage) {
            val locales = when (language) {
                AppLanguage.AUTO -> LocaleListCompat.getEmptyLocaleList()
                AppLanguage.EN_US -> LocaleListCompat.forLanguageTags("en-US")
                AppLanguage.ZH_CN -> LocaleListCompat.forLanguageTags("zh-CN")
            }
            AppCompatDelegate.setApplicationLocales(locales)
        }
    }
}
