package io.github.xinghe98.skein

import android.content.Intent
import android.os.Bundle
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.appcompat.app.AppCompatActivity
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import io.github.xinghe98.skein.ui.SkeinAppRoot
import io.github.xinghe98.skein.ui.theme.skeinColorsFor

class MainActivity : AppCompatActivity() {

    private var wasStopped = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()

        val viewModel = (application as SkeinApplication).appViewModel
        intent?.dataString?.let { viewModel.handleDeepLink(it) }

        setContent {
            val uiState by viewModel.uiState.collectAsState()
            val palette = skeinColorsFor(uiState.theme)

            LaunchedEffect(uiState.theme) {
                val barStyle = if (palette.isDark) {
                    SystemBarStyle.dark(android.graphics.Color.TRANSPARENT)
                } else {
                    SystemBarStyle.light(
                        android.graphics.Color.TRANSPARENT,
                        android.graphics.Color.TRANSPARENT,
                    )
                }
                enableEdgeToEdge(
                    statusBarStyle = barStyle,
                    navigationBarStyle = barStyle,
                )
            }

            SkeinAppRoot(viewModel = viewModel)
        }
    }

    override fun onStart() {
        super.onStart()
        if (wasStopped) {
            wasStopped = false
            (application as SkeinApplication).appViewModel.onAppForeground()
        }
    }

    override fun onStop() {
        wasStopped = true
        super.onStop()
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        val viewModel = (application as SkeinApplication).appViewModel
        intent.dataString?.let { viewModel.handleDeepLink(it) }
    }
}
