package io.github.xinghe98.skein.ui

import io.github.xinghe98.skein.platform.ProjectIconBitmapCache
import io.github.xinghe98.skein.platform.WorkspaceImageBitmapCache
import io.github.xinghe98.skein.ui.components.MarkdownParser
import io.github.xinghe98.skein.ui.components.clearCodeHighlightCache
import io.github.xinghe98.skein.ui.components.clearInlineMarkdownCache
import io.github.xinghe98.skein.ui.screens.clearThreadTimelineUiCaches
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update

private val _mobileUiCacheClearEpoch = MutableStateFlow(0L)
internal val mobileUiCacheClearEpoch: StateFlow<Long> = _mobileUiCacheClearEpoch.asStateFlow()

fun clearAllMobileUiCaches() {
    MarkdownParser.clearParseCache()
    clearInlineMarkdownCache()
    clearCodeHighlightCache()
    clearThreadTimelineUiCaches()
    WorkspaceImageBitmapCache.clear()
    ProjectIconBitmapCache.clear()
    _mobileUiCacheClearEpoch.update { it + 1L }
}
