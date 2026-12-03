package io.github.xinghe98.skein

import android.app.Application
import android.content.Context
import android.content.SharedPreferences
import androidx.appcompat.app.AppCompatDelegate
import androidx.core.os.LocaleListCompat
import io.github.xinghe98.skein.security.KeystoreTokenStore
import io.github.xinghe98.skein.security.TokenStore
import io.github.xinghe98.skein.state.AppLanguage
import io.github.xinghe98.skein.state.AppPreferences
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.SkeinThemeId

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

    companion object {
        private const val PREFS_NAME = "skein_ui_prefs"
        private const val KEY_THEME = "theme_id"
        private const val KEY_LANGUAGE = "language_tag"
        private const val KEY_DEMO_MODE = "demo_mode"
    }
}

class SkeinApplication : Application() {
    lateinit var tokenStore: TokenStore
        private set

    lateinit var appPreferences: AppPreferences
        private set

    lateinit var appViewModel: SkeinAppViewModel
        private set

    override fun onCreate() {
        super.onCreate()
        tokenStore = KeystoreTokenStore(this)
        appPreferences = SharedPreferencesAppPreferences(this)
        applyAppLocale(appPreferences.getLanguage())
        appViewModel = SkeinAppViewModel(
            tokenStore = tokenStore,
            preferences = appPreferences,
            onLocaleApplied = { lang -> applyAppLocale(lang) },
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
