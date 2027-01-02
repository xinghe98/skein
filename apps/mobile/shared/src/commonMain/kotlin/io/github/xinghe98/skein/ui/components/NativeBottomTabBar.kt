package io.github.xinghe98.skein.ui.components

import androidx.compose.runtime.Immutable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.state.MainTab

/**
 * Canonical tab order shared by Compose [SkeinFloatingNavBar] and platform-native bottom
 * tab bars (such as the iOS 26 Liquid Glass `UITabBarController` host).
 */
val SkeinMainTabOrder: List<MainTab> = listOf(
    MainTab.SESSIONS,
    MainTab.HOSTS,
    MainTab.USAGE,
    MainTab.SETTINGS,
)

internal fun mainTabToNativeIndex(tab: MainTab): Int =
    SkeinMainTabOrder.indexOf(tab).takeIf { it >= 0 } ?: 0

internal fun nativeIndexToMainTab(index: Int): MainTab =
    SkeinMainTabOrder.getOrElse(index) { MainTab.SESSIONS }

internal const val MIN_NATIVE_TAB_BAR_FOOTPRINT_DP: Float = 48f
internal const val MAX_NATIVE_TAB_BAR_FOOTPRINT_DP: Float = 110f
private const val FLOATING_CHROME_EXTRA_PADDING_DP: Float = 14f

internal fun clampNativeTabBarFootprintDp(rawDp: Float): Dp {
    if (!rawDp.isFinite() || rawDp <= 0f) return SkeinBottomNavBarFootprint
    return rawDp.coerceIn(MIN_NATIVE_TAB_BAR_FOOTPRINT_DP, MAX_NATIVE_TAB_BAR_FOOTPRINT_DP).dp
}

internal fun computeFloatingChromeBottomPadding(footprint: Dp): Dp =
    footprint + FLOATING_CHROME_EXTRA_PADDING_DP.dp

/**
 * Pure visibility gate deciding whether a platform-native bottom tab bar overlay (e.g., iOS 26
 * Liquid Glass `UITabBarController`) should be shown on top of the root Compose canvas.
 */
internal fun shouldShowNativeBottomTabBar(
    isExpandedLayout: Boolean,
    inDetail: Boolean,
    hasMountedDetailRoute: Boolean,
    detailTransitionActive: Boolean,
    interactivePopDragging: Boolean,
    quickPickerOpen: Boolean,
    hasSecurityAlert: Boolean,
): Boolean = !isExpandedLayout &&
    !inDetail &&
    !hasMountedDetailRoute &&
    !detailTransitionActive &&
    !interactivePopDragging &&
    !quickPickerOpen &&
    !hasSecurityAlert

@Immutable
data class NativeBottomTabBarState(
    val visible: Boolean,
    val selectedTab: MainTab,
    val sessionsTitle: String,
    val hostsTitle: String,
    val usageTitle: String,
    val settingsTitle: String,
    val sessionsBadgeCount: Int,
    val isDark: Boolean,
    val focusedInkArgb: Long,
    val badgeColorArgb: Long,
    val reducedMotion: Boolean,
)

@Stable
interface NativeBottomTabBarHost {
    val isActive: Boolean
    val footprintAboveSafeAreaDp: Dp
    fun sync(state: NativeBottomTabBarState)
    fun bindTabSelected(onSelectTab: (MainTab) -> Unit)
    fun unbind()
}

/**
 * Optional platform-native bottom tab bar host. Remains `null` on Android and iOS < 26 so those
 * targets continue rendering [SkeinFloatingNavBar] identically; provided on iOS 26+ to drive the
 * native Liquid Glass `UITabBarController`.
 */
val LocalNativeBottomTabBarHost = compositionLocalOf<NativeBottomTabBarHost?> { null }

/**
 * Effective vertical footprint reserved above system navigation bar insets for the floating
 * bottom tab bar. Defaults to [SkeinBottomNavBarFootprint] (`66.dp`) on Android and iOS < 26.
 */
val LocalSkeinBottomNavBarFootprint = compositionLocalOf<Dp> { SkeinBottomNavBarFootprint }

/**
 * Effective bottom content padding reserved for scrollable main-tab lists so content glides
 * behind the bottom tab bar while the last item still scrolls cleanly into view above it.
 * Defaults to [SkeinFloatingChromeBottomPadding] (`80.dp`) on Android and iOS < 26.
 */
val LocalSkeinFloatingChromeBottomPadding = compositionLocalOf<Dp> { SkeinFloatingChromeBottomPadding }
