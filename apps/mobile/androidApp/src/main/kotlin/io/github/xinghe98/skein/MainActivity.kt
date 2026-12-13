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
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.core.content.ContextCompat
import io.github.xinghe98.skein.platform.markAndroidNotificationPermissionRequested
import io.github.xinghe98.skein.ui.SkeinAppRoot
import io.github.xinghe98.skein.ui.theme.skeinColorsFor

class MainActivity : AppCompatActivity() {

    private var wasStopped = false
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
            val uiState by viewModel.uiState.collectAsState()
            val palette = skeinColorsFor(uiState.theme)

            LaunchedEffect(uiState.liveUpdatesEnabled, uiState.notificationPrefs.enabled) {
                if (uiState.liveUpdatesEnabled || uiState.notificationPrefs.enabled) {
                    maybeRequestNotificationPermission(true)
                }
            }

            LaunchedEffect(uiState.theme) {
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
        val app = application as SkeinApplication
        app.appViewModel.setAppInForeground(true)
        app.liveActivityBridge.onNotificationTapped()
        app.liveActivityBridge.resyncIfActive()
        if (wasStopped) {
            wasStopped = false
            app.appViewModel.onAppForeground()
        }
    }

    override fun onStop() {
        wasStopped = true
        (application as SkeinApplication).appViewModel.setAppInForeground(false)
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
