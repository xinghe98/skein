package io.github.xinghe98.skein

import android.os.Bundle
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.appcompat.app.AppCompatActivity
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.ui.graphics.toArgb
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import io.github.xinghe98.skein.ui.screens.SkeinAppScaffold
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.skeinColorsFor

class MainActivity : AppCompatActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()

        val viewModel = (application as SkeinApplication).appViewModel

        setContent {
            val uiState by viewModel.uiState.collectAsStateWithLifecycle()
            val palette = skeinColorsFor(uiState.theme)

            LaunchedEffect(uiState.theme) {
                val barStyle = if (palette.isDark) {
                    SystemBarStyle.dark(palette.headerBg.toArgb())
                } else {
                    SystemBarStyle.light(
                        palette.headerBg.toArgb(),
                        palette.headerBg.toArgb(),
                    )
                }
                enableEdgeToEdge(
                    statusBarStyle = barStyle,
                    navigationBarStyle = barStyle,
                )
            }

            SkeinThemeProvider(themeId = uiState.theme) {
                SkeinAppScaffold(
                    uiState = uiState,
                    onSelectTab = viewModel::selectTab,
                    onOpenThread = viewModel::openThread,
                    onOpenPairing = viewModel::openPairing,
                    onCloseDetail = viewModel::closeDetail,
                    onConnectHost = viewModel::connectHost,
                    onDisconnectHost = viewModel::disconnectHost,
                    onRemoveHost = viewModel::removeHost,
                    onPairingInputChanged = viewModel::onPairingInputChanged,
                    onQrScanned = viewModel::onQrPayloadScanned,
                    onClearPairing = viewModel::clearPairingDraft,
                    onSubmitPairing = viewModel::submitPairingAndConnect,
                    onSelectSessionFilter = viewModel::setSessionFilter,
                    onSendOrSteer = viewModel::sendOrSteerMessage,
                    onCancelTurn = viewModel::cancelActiveTurn,
                    onRetryOptimistic = viewModel::retryOptimisticMessage,
                    onDismissOptimistic = viewModel::dismissOptimisticMessage,
                    onRespondApproval = viewModel::respondToApproval,
                    onSelectLanguage = viewModel::setLanguage,
                    onSelectTheme = viewModel::setTheme,
                    onToggleDemoMode = viewModel::setDemoMode,
                    onTriggerDemoSecurityAlert = viewModel::triggerDemoSecurityAlert,
                    onToggleDemoSyncLockout = viewModel::toggleDemoSyncLockout,
                    onSecurityRepin = viewModel::securityAlertRepinAndOpenPairing,
                    onSecurityDisconnect = viewModel::securityAlertDisconnectAndClose,
                    onDismissBanner = viewModel::dismissBanner,
                )
            }
        }
    }
}
