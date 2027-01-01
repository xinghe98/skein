package io.github.xinghe98.skein

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.appcompat.app.AppCompatActivity
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import androidx.core.content.ContextCompat
import io.github.xinghe98.skein.platform.markAndroidNotificationPermissionRequested
import io.github.xinghe98.skein.ui.SkeinAppRoot
import io.github.xinghe98.skein.ui.theme.skeinColorsFor

class MainActivity : AppCompatActivity() {

    private var notificationPermissionPrompted = false

    private val requestNotificationPermissionLauncher = registerForActivityResult(
        ActivityResultContracts.RequestPermission(),
    ) { granted ->
        if (granted) {
            val app = application as SkeinApplication
            app.liveActivityBridge.resyncIfActive()
            app.appViewModel.refreshPushStatus()
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        runCatching { enableEdgeToEdge() }

        notificationPermissionPrompted = runCatching {
            savedInstanceState?.getBoolean(
                STATE_NOTIFICATION_PERMISSION_PROMPTED,
                false,
            )
        }.getOrNull() ?: false

        val app = application as SkeinApplication
        val viewModel = app.appViewModel
        runCatching { intent?.dataString }.getOrNull()?.let { viewModel.handleDeepLink(it) }

        maybeRequestNotificationPermission(
            app.appPreferences.isLiveUpdatesEnabled() ||
                app.appPreferences.getNotificationPrefs().enabled,
        )

        setContent {
            // Subscribe only to the fields this root actually paints. Collecting the full
            // uiState recomposes MainActivity on every token/PTY chunk.
            val themeFlow = remember(viewModel) {
                viewModel.uiState.map { it.theme }.distinctUntilChanged()
            }
            val theme by themeFlow.collectAsStateWithLifecycle(
                initialValue = viewModel.uiState.value.theme,
            )
            val notificationGateFlow = remember(viewModel) {
                viewModel.uiState
                    .map { it.liveUpdatesEnabled to it.notificationPrefs.enabled }
                    .distinctUntilChanged()
            }
            val notificationGate by notificationGateFlow.collectAsStateWithLifecycle(
                initialValue = viewModel.uiState.value.let { state ->
                    state.liveUpdatesEnabled to state.notificationPrefs.enabled
                },
            )
            val (liveUpdatesEnabled, notificationsEnabled) = notificationGate
            val palette = skeinColorsFor(theme)

            LaunchedEffect(liveUpdatesEnabled, notificationsEnabled) {
                if (liveUpdatesEnabled || notificationsEnabled) {
                    maybeRequestNotificationPermission(true)
                }
            }

            LaunchedEffect(theme) {
                val barStyle = if (palette.isDark) {
                    SystemBarStyle.dark(android.graphics.Color.TRANSPARENT)
                } else {
                    SystemBarStyle.light(
                        android.graphics.Color.TRANSPARENT,
                        android.graphics.Color.TRANSPARENT,
                    )
                }
                runCatching {
                    enableEdgeToEdge(
                        statusBarStyle = barStyle,
                        navigationBarStyle = barStyle,
                    )
                }
            }

            SkeinAppRoot(viewModel = viewModel)
        }
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        outState.putBoolean(STATE_NOTIFICATION_PERMISSION_PROMPTED, notificationPermissionPrompted)
    }

    override fun onStart() {
        super.onStart()
        (application as SkeinApplication).onMainActivityStarted()
    }

    override fun onResume() {
        super.onResume()
        (application as SkeinApplication).onMainActivityResumed()
    }

    override fun onStop() {
        (application as SkeinApplication).onMainActivityStopped()
        super.onStop()
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        val app = application as SkeinApplication
        app.liveActivityBridge.onNotificationTapped()
        runCatching { intent.dataString }.getOrNull()?.let { app.appViewModel.handleDeepLink(it) }
    }

    private fun maybeRequestNotificationPermission(notificationsOrLiveUpdatesEnabled: Boolean) {
        if (!notificationsOrLiveUpdatesEnabled || notificationPermissionPrompted) {
            return
        }
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) {
            return
        }
        if (ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS) ==
            PackageManager.PERMISSION_GRANTED
        ) {
            return
        }
        notificationPermissionPrompted = true
        markAndroidNotificationPermissionRequested(this)
        runCatching {
            requestNotificationPermissionLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
        }.onFailure {
            notificationPermissionPrompted = false
        }
    }

    companion object {
        private const val STATE_NOTIFICATION_PERMISSION_PROMPTED =
            "skein_notification_permission_prompted"
    }
}
