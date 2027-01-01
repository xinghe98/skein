package io.github.xinghe98.skein.ui

import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import io.github.xinghe98.skein.i18n.LocalSkeinLocale
import io.github.xinghe98.skein.i18n.resolveEffectiveLocaleTag
import io.github.xinghe98.skein.platform.PlatformInstallResult
import io.github.xinghe98.skein.platform.rememberPlatformAppUpdater
import io.github.xinghe98.skein.platform.rememberPlatformReduceMotion
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.toUiActions
import io.github.xinghe98.skein.ui.screens.SkeinAppScaffold
import io.github.xinghe98.skein.ui.theme.LocalSkeinReducedMotion
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider

/**
 * Shared root Compose Multiplatform entry point mounted by both Android `MainActivity`
 * and iOS `SkeinRootViewController`.
 */
@Composable
fun SkeinAppRoot(viewModel: SkeinAppViewModel) {
    val uiState by viewModel.uiState.collectAsStateWithLifecycle()
    val appUpdater = rememberPlatformAppUpdater(
        onInstallPermissionRefreshed = viewModel::onInstallPermissionRefreshed,
    )
    LaunchedEffect(appUpdater, viewModel) {
        viewModel.setInstalledSigningCertSha256(appUpdater.installedSigningCertSha256())
    }

    val actions = remember(viewModel, appUpdater) {
        viewModel.toUiActions().copy(
            onCheckAppUpdate = { viewModel.checkAppUpdate(manual = true) },
            onStartAppUpdateDownload = {
                val release = viewModel.uiState.value.appUpdate.availableRelease
                if (!appUpdater.canSelfInstall) {
                    val extUrl = release?.externalUrl?.trim().orEmpty()
                    if (extUrl.isNotEmpty()) {
                        appUpdater.openExternalUpdateUrl(extUrl).onFailure { err ->
                            viewModel.onInstallOutcome(
                                PlatformInstallResult.Failed(err.message ?: "Unable to open update URL"),
                            )
                        }
                    }
                } else {
                    val destDir = appUpdater.updatesCacheDirPath()
                    viewModel.startAppUpdateDownload(destDir) { localPath ->
                        val outcome = appUpdater.installApk(localPath)
                        viewModel.onInstallOutcome(outcome)
                    }
                }
            },
            onCancelAppUpdateDownload = { viewModel.cancelAppUpdateDownload() },
            onInstallDownloadedAppUpdate = {
                val localPath = viewModel.uiState.value.appUpdate.download.localPath
                if (localPath.isNotBlank()) {
                    val outcome = appUpdater.installApk(localPath)
                    viewModel.onInstallOutcome(outcome)
                }
            },
            onAllowUnknownAppInstalls = {
                appUpdater.openUnknownSourcesSettings().onFailure { err ->
                    viewModel.onInstallOutcome(
                        PlatformInstallResult.Failed(err.message ?: "Unable to open install settings"),
                    )
                }
            },
            onOpenExternalAppUpdateUrl = { url ->
                appUpdater.openExternalUpdateUrl(url).onFailure { err ->
                    viewModel.onInstallOutcome(
                        PlatformInstallResult.Failed(err.message ?: "Unable to open update URL"),
                    )
                }
            },
            onDismissAppUpdateBanner = { viewModel.dismissAppUpdateBanner() },
        )
    }
    val effectiveLocale = remember(uiState.language) {
        resolveEffectiveLocaleTag(uiState.language.tag)
    }
    val reducedMotion = rememberPlatformReduceMotion()

    CompositionLocalProvider(
        LocalSkeinLocale provides effectiveLocale,
        LocalSkeinReducedMotion provides reducedMotion,
    ) {
        SkeinThemeProvider(themeId = uiState.theme) {
            SkeinAppScaffold(
                uiState = uiState,
                actions = actions,
                ptyOutputEvents = viewModel.ptyOutputEvents,
            )
        }
    }
}
