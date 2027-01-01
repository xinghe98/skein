package io.github.xinghe98.skein.ui.components

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Image
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.WorkspaceImageBitmapCache
import io.github.xinghe98.skein.platform.decodeImageBitmapDownsampled
import io.github.xinghe98.skein.platform.withImageDecodePermit
import io.github.xinghe98.skein.platform.decodeInlineAttachmentImageBytes
import io.github.xinghe98.skein.platform.inlineContentImageCacheKey
import io.github.xinghe98.skein.platform.optimisticImageCacheKey
import io.github.xinghe98.skein.protocol.ContextAttachment
import io.github.xinghe98.skein.ui.mobileUiCacheClearEpoch
import io.github.xinghe98.skein.ui.theme.LocalSkeinAnimationsActive
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

internal fun resolveUserBubbleImageFetchPath(
    att: ContextAttachment,
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
): String? {
    val rawPath = att.path.trim()
    if (rawPath.isEmpty()) return null
    return resolveWorkspaceImageFetchPath(rawPath, linkContext)
}

private const val USER_BUBBLE_SINGLE_THUMB_MAX_DIM_PX = 768
private const val USER_BUBBLE_STRIP_THUMB_MAX_DIM_PX = 512
private const val USER_BUBBLE_ZOOM_FULL_MAX_DIM_PX = 2048

private enum class UserBubbleImageLoadState {
    LOADING,
    READY,
    UNAVAILABLE,
}

private data class ZoomedUserBubbleTarget(
    val initialBitmap: ImageBitmap,
    val title: String,
    val attachment: ContextAttachment,
    val fetchPath: String?,
    val fullResKey: String,
)

/**
 * Renders inline image attachment thumbnails inside a sent or optimistic user message bubble.
 * Supports single-image preview, horizontal scrollable multi-image strip, progressive loading,
 * graceful fallback chip, and tap-to-zoom via [MarkdownZoomImageDialog].
 */
@Composable
internal fun UserBubbleImageAttachmentStrip(
    imageAttachments: List<ContextAttachment>,
    hostId: String = "",
    projectId: String = "",
    worktreeId: String = "",
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    modifier: Modifier = Modifier,
) {
    if (imageAttachments.isEmpty()) return

    val cacheEpoch by mobileUiCacheClearEpoch.collectAsState()
    var zoomedTarget by remember(cacheEpoch) { mutableStateOf<ZoomedUserBubbleTarget?>(null) }

    if (imageAttachments.size == 1) {
        UserBubbleImageTile(
            attachment = imageAttachments.first(),
            isSingle = true,
            hostId = hostId,
            projectId = projectId,
            worktreeId = worktreeId,
            linkContext = linkContext,
            onLoadWorkspaceImage = onLoadWorkspaceImage,
            onZoom = { target -> zoomedTarget = target },
            modifier = modifier,
        )
    } else {
        Row(
            modifier = modifier.horizontalScroll(rememberScrollState()),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            imageAttachments.forEach { att ->
                UserBubbleImageTile(
                    attachment = att,
                    isSingle = false,
                    hostId = hostId,
                    projectId = projectId,
                    worktreeId = worktreeId,
                    linkContext = linkContext,
                    onLoadWorkspaceImage = onLoadWorkspaceImage,
                    onZoom = { target -> zoomedTarget = target },
                )
            }
        }
    }

    zoomedTarget?.let { target ->
        var fullResBitmap by remember(target, cacheEpoch) {
            mutableStateOf<ImageBitmap?>(
                target.fullResKey.takeIf { it.isNotEmpty() }?.let(WorkspaceImageBitmapCache::get),
            )
        }
        LaunchedEffect(target, cacheEpoch, onLoadWorkspaceImage) {
            if (fullResBitmap != null) return@LaunchedEffect
            val cachedFull = target.fullResKey.takeIf { it.isNotEmpty() }?.let(WorkspaceImageBitmapCache::get)
            if (cachedFull != null) {
                fullResBitmap = cachedFull
                return@LaunchedEffect
            }
            if (target.attachment.content.isNotBlank()) {
                val decoded = try {
                    withContext(Dispatchers.Default) {
                        withImageDecodePermit {
                            val bytes = decodeInlineAttachmentImageBytes(target.attachment.content)
                            val bmp = if (bytes == null) {
                                null
                            } else {
                                decodeImageBitmapDownsampled(bytes, USER_BUBBLE_ZOOM_FULL_MAX_DIM_PX)
                            }
                            if (bmp != null && target.fullResKey.isNotEmpty()) {
                                WorkspaceImageBitmapCache.putDecoded(target.fullResKey, bmp)
                            }
                            bmp
                        }
                    }
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Throwable) {
                    null
                }
                if (decoded != null) {
                    fullResBitmap = decoded
                    return@LaunchedEffect
                }
            }
            if (!target.fetchPath.isNullOrBlank() && onLoadWorkspaceImage != null) {
                val fetched = try {
                    val bytes = onLoadWorkspaceImage(target.fetchPath)
                    if (bytes != null && bytes.isNotEmpty()) {
                        withContext(Dispatchers.Default) {
                            withImageDecodePermit {
                                if (target.fullResKey.isNotEmpty()) {
                                    WorkspaceImageBitmapCache.putAndDecode(
                                        target.fullResKey,
                                        bytes,
                                        maxDimensionPx = USER_BUBBLE_ZOOM_FULL_MAX_DIM_PX,
                                    )
                                } else {
                                    decodeImageBitmapDownsampled(bytes, USER_BUBBLE_ZOOM_FULL_MAX_DIM_PX)
                                }
                            }
                        }
                    } else {
                        null
                    }
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Throwable) {
                    null
                }
                if (fetched != null) {
                    fullResBitmap = fetched
                }
            }
        }
        MarkdownZoomImageDialog(
            bitmap = fullResBitmap ?: target.initialBitmap,
            title = target.title,
            onDismiss = { zoomedTarget = null },
        )
    }
}

@Composable
private fun UserBubbleImageTile(
    attachment: ContextAttachment,
    isSingle: Boolean,
    hostId: String,
    projectId: String,
    worktreeId: String,
    linkContext: MarkdownLinkContext,
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)?,
    onZoom: (ZoomedUserBubbleTarget) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val cacheEpoch by mobileUiCacheClearEpoch.collectAsState()
    val isUiActive = LocalSkeinAnimationsActive.current
    val thumbMaxDim = if (isSingle) USER_BUBBLE_SINGLE_THUMB_MAX_DIM_PX else USER_BUBBLE_STRIP_THUMB_MAX_DIM_PX
    val thumbSuffix = if (isSingle) "|thumb768" else "|thumb512"
    val rawPath = attachment.path.trim()
    val displayName = remember(rawPath) {
        rawPath.substringAfterLast('/').substringAfterLast('\\').ifBlank { rawPath }
    }
    val resolvedTitle = displayName.ifBlank { skeinString(SkeinStr.image_preview_title) }
    val fetchPath = remember(rawPath, linkContext) {
        resolveUserBubbleImageFetchPath(attachment, linkContext)
    }
    val wsKey = remember(hostId, projectId, worktreeId, fetchPath) {
        if (!fetchPath.isNullOrBlank()) {
            WorkspaceImageBitmapCache.cacheKey(hostId, projectId, worktreeId, fetchPath)
        } else {
            ""
        }
    }
    val rawWsKey = remember(hostId, projectId, worktreeId, rawPath) {
        if (rawPath.isNotBlank() && rawPath != fetchPath) {
            WorkspaceImageBitmapCache.cacheKey(hostId, projectId, worktreeId, rawPath)
        } else {
            ""
        }
    }
    val optKey = remember(rawPath, attachment.content) {
        if (rawPath.isNotBlank()) {
            optimisticImageCacheKey(rawPath)
        } else if (attachment.content.isNotBlank()) {
            inlineContentImageCacheKey("optimistic", attachment.content)
        } else {
            ""
        }
    }
    val fetchOptKey = remember(fetchPath, rawPath) {
        if (!fetchPath.isNullOrBlank() && fetchPath != rawPath) {
            optimisticImageCacheKey(fetchPath)
        } else {
            ""
        }
    }
    val inlineKey = remember(attachment.content) {
        if (attachment.content.isNotBlank()) {
            inlineContentImageCacheKey("inline", attachment.content)
        } else {
            ""
        }
    }
    val wsThumbKey = remember(wsKey, thumbSuffix) { if (wsKey.isNotEmpty()) "$wsKey$thumbSuffix" else "" }
    val rawWsThumbKey = remember(rawWsKey, thumbSuffix) { if (rawWsKey.isNotEmpty()) "$rawWsKey$thumbSuffix" else "" }
    val optThumbKey = remember(optKey, thumbSuffix) { if (optKey.isNotEmpty()) "$optKey$thumbSuffix" else "" }
    val fetchOptThumbKey = remember(fetchOptKey, thumbSuffix) { if (fetchOptKey.isNotEmpty()) "$fetchOptKey$thumbSuffix" else "" }
    val inlineThumbKey = remember(inlineKey, thumbSuffix) { if (inlineKey.isNotEmpty()) "$inlineKey$thumbSuffix" else "" }
    val fullResKey = wsKey.ifEmpty { rawWsKey.ifEmpty { optKey.ifEmpty { inlineKey } } }

    fun lookupCachedThumbnail(): ImageBitmap? =
        wsThumbKey.takeIf { it.isNotEmpty() }?.let(WorkspaceImageBitmapCache::get)
            ?: rawWsThumbKey.takeIf { it.isNotEmpty() }?.let(WorkspaceImageBitmapCache::get)
            ?: optThumbKey.takeIf { it.isNotEmpty() }?.let(WorkspaceImageBitmapCache::get)
            ?: fetchOptThumbKey.takeIf { it.isNotEmpty() }?.let(WorkspaceImageBitmapCache::get)
            ?: inlineThumbKey.takeIf { it.isNotEmpty() }?.let(WorkspaceImageBitmapCache::get)
            ?: wsKey.takeIf { it.isNotEmpty() }?.let(WorkspaceImageBitmapCache::get)
            ?: rawWsKey.takeIf { it.isNotEmpty() }?.let(WorkspaceImageBitmapCache::get)
            ?: optKey.takeIf { it.isNotEmpty() }?.let(WorkspaceImageBitmapCache::get)
            ?: fetchOptKey.takeIf { it.isNotEmpty() }?.let(WorkspaceImageBitmapCache::get)
            ?: inlineKey.takeIf { it.isNotEmpty() }?.let(WorkspaceImageBitmapCache::get)

    val initialCached = remember(wsThumbKey, rawWsThumbKey, optThumbKey, fetchOptThumbKey, inlineThumbKey, cacheEpoch) {
        lookupCachedThumbnail()
    }

    var bitmap by remember(wsThumbKey, rawWsThumbKey, optThumbKey, fetchOptThumbKey, inlineThumbKey, cacheEpoch) {
        mutableStateOf(initialCached)
    }
    var loadState by remember(wsThumbKey, rawWsThumbKey, optThumbKey, fetchOptThumbKey, inlineThumbKey, cacheEpoch) {
        mutableStateOf(
            when {
                initialCached != null -> UserBubbleImageLoadState.READY
                attachment.content.isNotBlank() -> UserBubbleImageLoadState.LOADING
                !fetchPath.isNullOrBlank() && onLoadWorkspaceImage != null -> UserBubbleImageLoadState.LOADING
                else -> UserBubbleImageLoadState.UNAVAILABLE
            },
        )
    }

    LaunchedEffect(
        wsThumbKey,
        rawWsThumbKey,
        optThumbKey,
        fetchOptThumbKey,
        inlineThumbKey,
        attachment.content,
        fetchPath,
        onLoadWorkspaceImage,
        cacheEpoch,
        isUiActive,
    ) {
        if (bitmap != null) {
            loadState = UserBubbleImageLoadState.READY
            return@LaunchedEffect
        }
        if (!isUiActive) {
            return@LaunchedEffect
        }

        val fromCache = lookupCachedThumbnail()
        if (fromCache != null) {
            bitmap = fromCache
            loadState = UserBubbleImageLoadState.READY
            return@LaunchedEffect
        }

        if (attachment.content.isNotBlank()) {
            val inlineDecoded = try {
                withContext(Dispatchers.Default) {
                    withImageDecodePermit {
                        val bytes = decodeInlineAttachmentImageBytes(attachment.content)
                        val decoded = if (bytes == null) {
                            null
                        } else {
                            decodeImageBitmapDownsampled(bytes, thumbMaxDim)
                        }
                        if (decoded != null) {
                            val primaryKey = wsThumbKey.ifEmpty { optThumbKey.ifEmpty { inlineThumbKey } }
                            if (primaryKey.isNotEmpty()) {
                                WorkspaceImageBitmapCache.putDecoded(primaryKey, decoded)
                            }
                            if (optThumbKey.isNotEmpty() && optThumbKey != primaryKey) {
                                WorkspaceImageBitmapCache.putDecoded(optThumbKey, decoded)
                            }
                            if (inlineThumbKey.isNotEmpty() && inlineThumbKey != primaryKey && inlineThumbKey != optThumbKey) {
                                WorkspaceImageBitmapCache.putDecoded(inlineThumbKey, decoded)
                            }
                        }
                        decoded
                    }
                }
            } catch (e: CancellationException) {
                throw e
            } catch (_: Throwable) {
                null
            }
            if (inlineDecoded != null) {
                bitmap = inlineDecoded
                loadState = UserBubbleImageLoadState.READY
                return@LaunchedEffect
            }
        }

        if (!fetchPath.isNullOrBlank() && onLoadWorkspaceImage != null) {
            loadState = UserBubbleImageLoadState.LOADING
            val fetched = try {
                val bytes = onLoadWorkspaceImage(fetchPath)
                if (bytes != null && bytes.isNotEmpty()) {
                    withContext(Dispatchers.Default) {
                        withImageDecodePermit {
                            WorkspaceImageBitmapCache.putAndDecode(
                                wsThumbKey,
                                bytes,
                                maxDimensionPx = thumbMaxDim,
                            )
                        }
                    }
                } else {
                    null
                }
            } catch (e: CancellationException) {
                throw e
            } catch (_: Throwable) {
                null
            }
            if (fetched != null) {
                bitmap = fetched
                loadState = UserBubbleImageLoadState.READY
            } else {
                loadState = UserBubbleImageLoadState.UNAVAILABLE
            }
        } else {
            loadState = UserBubbleImageLoadState.UNAVAILABLE
        }
    }

    val tileShape = RoundedCornerShape(if (isSingle) 10.dp else 8.dp)
    val loadedBmp = bitmap

    when {
        loadState == UserBubbleImageLoadState.READY && loadedBmp != null -> {
            val rawRatio = remember(loadedBmp) {
                if (loadedBmp.width > 0 && loadedBmp.height > 0) {
                    loadedBmp.width.toFloat() / loadedBmp.height.toFloat()
                } else {
                    4f / 3f
                }
            }
            val isExtremeAspect = isSingle && (rawRatio < 0.45f || rawRatio > 2.2f)
            val aspectRatio = remember(rawRatio) {
                rawRatio.coerceIn(0.45f, 2.2f)
            }
            val sizeMod = if (isSingle) {
                Modifier
                    .widthIn(min = 96.dp, max = 236.dp)
                    .heightIn(min = 76.dp, max = 260.dp)
                    .aspectRatio(aspectRatio, matchHeightConstraintsFirst = false)
            } else {
                Modifier
                    .width(96.dp)
                    .height(84.dp)
            }
            Surface(
                modifier = modifier
                    .then(sizeMod)
                    .clip(tileShape)
                    .clickable(role = Role.Button) {
                        onZoom(
                            ZoomedUserBubbleTarget(
                                initialBitmap = loadedBmp,
                                title = resolvedTitle,
                                attachment = attachment,
                                fetchPath = fetchPath,
                                fullResKey = fullResKey,
                            ),
                        )
                    },
                shape = tileShape,
                color = tokens.trayBg,
                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
            ) {
                Image(
                    bitmap = loadedBmp,
                    contentDescription = resolvedTitle,
                    contentScale = if (isExtremeAspect) ContentScale.Fit else ContentScale.Crop,
                    modifier = Modifier.fillMaxSize(),
                )
            }
        }

        loadState == UserBubbleImageLoadState.LOADING -> {
            val sizeMod = if (isSingle) {
                Modifier
                    .widthIn(min = 96.dp, max = 236.dp)
                    .heightIn(min = 76.dp, max = 196.dp)
                    .width(148.dp)
                    .height(104.dp)
            } else {
                Modifier
                    .width(96.dp)
                    .height(84.dp)
            }
            Surface(
                modifier = modifier.then(sizeMod),
                shape = tileShape,
                color = tokens.trayBg,
                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
            ) {
                Box(
                    modifier = Modifier.fillMaxSize(),
                    contentAlignment = Alignment.Center,
                ) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(18.dp),
                        strokeWidth = 2.dp,
                        color = colors.activeControlTint,
                    )
                }
            }
        }

        else -> {
            Surface(
                modifier = modifier.widthIn(max = 220.dp),
                shape = RoundedCornerShape(8.dp),
                color = tokens.trayBg,
                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
            ) {
                Row(
                    modifier = Modifier.padding(horizontal = 9.dp, vertical = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Image,
                        contentDescription = null,
                        tint = colors.textMuted,
                        modifier = Modifier.size(15.dp),
                    )
                    Text(
                        text = resolvedTitle,
                        color = colors.textMuted,
                        style = MaterialTheme.typography.labelMedium,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }
    }
}
