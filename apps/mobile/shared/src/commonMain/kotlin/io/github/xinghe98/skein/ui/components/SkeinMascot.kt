package io.github.xinghe98.skein.ui.components

import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.height
import androidx.compose.runtime.Composable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.resources.Res
import io.github.xinghe98.skein.resources.mascot_empty
import io.github.xinghe98.skein.resources.mascot_welcome
import org.jetbrains.compose.resources.DrawableResource
import org.jetbrains.compose.resources.painterResource

const val MASCOT_WELCOME_HEIGHT_DP = 180
const val MASCOT_TIMELINE_HEIGHT_DP = 160
const val MASCOT_EMPTY_HEIGHT_DP = 112
const val MASCOT_WELCOME_MIN_HEIGHT_DP = 420
const val MASCOT_EMPTY_MIN_HEIGHT_DP = 260
const val MASCOT_COMPACT_WINDOW_HEIGHT_DP = 480

enum class SkeinMascot(
    val resourceName: String,
    val defaultHeightDp: Int,
    val minContainerHeightDp: Int,
) {
    Welcome(
        resourceName = "mascot_welcome",
        defaultHeightDp = MASCOT_WELCOME_HEIGHT_DP,
        minContainerHeightDp = MASCOT_WELCOME_MIN_HEIGHT_DP,
    ),
    Empty(
        resourceName = "mascot_empty",
        defaultHeightDp = MASCOT_EMPTY_HEIGHT_DP,
        minContainerHeightDp = MASCOT_EMPTY_MIN_HEIGHT_DP,
    ),
}

fun SkeinMascot.drawableResource(): DrawableResource = when (this) {
    SkeinMascot.Welcome -> Res.drawable.mascot_welcome
    SkeinMascot.Empty -> Res.drawable.mascot_empty
}

/**
 * Ambient viewport height in dp supplied by the root scaffold so empty states rendered inside
 * unbounded scroll containers (e.g. `LazyColumn` items) can suppress tall mascots on compact
 * landscape windows.
 */
val LocalSkeinWindowHeightDp = compositionLocalOf<Float?> { null }

/**
 * Pure layout predicate controlling whether a decorative mascot illustration should render
 * above an empty state instead of falling back to the compact icon badge.
 */
fun shouldShowMascot(
    mascot: SkeinMascot?,
    availableHeightDp: Float? = null,
    windowHeightDp: Float? = null,
): Boolean {
    if (mascot == null) return false
    if (windowHeightDp != null &&
        windowHeightDp.isFinite() &&
        windowHeightDp > 0f &&
        windowHeightDp < MASCOT_COMPACT_WINDOW_HEIGHT_DP
    ) {
        return false
    }
    if (availableHeightDp != null &&
        availableHeightDp.isFinite() &&
        availableHeightDp > 0f &&
        availableHeightDp < mascot.minContainerHeightDp
    ) {
        return false
    }
    return true
}

@Composable
fun SkeinMascotImage(
    mascot: SkeinMascot,
    modifier: Modifier = Modifier,
    height: Dp = mascot.defaultHeightDp.dp,
) {
    Image(
        painter = painterResource(mascot.drawableResource()),
        contentDescription = null,
        contentScale = ContentScale.Fit,
        modifier = modifier.height(height),
    )
}
