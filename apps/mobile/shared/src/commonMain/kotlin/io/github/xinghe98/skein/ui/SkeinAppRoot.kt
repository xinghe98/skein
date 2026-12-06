package io.github.xinghe98.skein.ui

import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import io.github.xinghe98.skein.i18n.LocalSkeinLocale
import io.github.xinghe98.skein.i18n.resolveEffectiveLocaleTag
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.toUiActions
import io.github.xinghe98.skein.ui.screens.SkeinAppScaffold
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider

/**
 * Shared root Compose Multiplatform entry point mounted by both Android `MainActivity`
 * and iOS `SkeinRootViewController`.
 */
@Composable
fun SkeinAppRoot(viewModel: SkeinAppViewModel) {
    val uiState by viewModel.uiState.collectAsState()
    val actions = remember(viewModel) { viewModel.toUiActions() }
    val effectiveLocale = remember(uiState.language) {
        resolveEffectiveLocaleTag(uiState.language.tag)
    }

    CompositionLocalProvider(LocalSkeinLocale provides effectiveLocale) {
        SkeinThemeProvider(themeId = uiState.theme) {
            SkeinAppScaffold(
                uiState = uiState,
                actions = actions,
            )
        }
    }
}
